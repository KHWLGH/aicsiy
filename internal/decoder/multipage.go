package decoder

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"io"
	"sort"

	"aicsiy/internal/radiance"

	"codeberg.org/rabenauge/picsetgo/formats/ico"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/tiff"
)

// HasPages reports whether this asset contains multiple static pages/frames (e.g. multi-page TIFF or multi-size ICO).
func (a *Asset) HasPages() bool {
	if a == nil {
		return false
	}
	a.mu.RLock()
	ok := a.PageCount > 1 && a.loadPage != nil
	a.mu.RUnlock()
	return ok
}

// LoadPage decodes and returns page idx (0..PageCount-1) of a multi-page asset cleanly.
func (a *Asset) LoadPage(idx int) (*Asset, error) {
	if a == nil {
		return nil, fmt.Errorf("asset is not multi-page")
	}
	a.mu.RLock()
	fn := a.loadPage
	cnt := a.PageCount
	a.mu.RUnlock()
	if fn == nil {
		return nil, fmt.Errorf("asset is not multi-page")
	}
	if idx < 0 || idx >= cnt {
		return nil, fmt.Errorf("page index %d out of range [0..%d)", idx, cnt)
	}
	page, err := fn(idx)
	if page != nil {
		page.SourceModified = a.SourceModified
	}
	return page, err
}

// listTIFFIFDOffsets walks the IFD chain in a classic 32-bit TIFF file and returns every page's IFD offset.
func listTIFFIFDOffsets(data []byte) ([]uint32, binary.ByteOrder) {
	if len(data) < 8 {
		return nil, nil
	}
	var bo binary.ByteOrder
	switch {
	case data[0] == 'I' && data[1] == 'I' && data[2] == 0x2A && data[3] == 0x00:
		bo = binary.LittleEndian
	case data[0] == 'M' && data[1] == 'M' && data[2] == 0x00 && data[3] == 0x2A:
		bo = binary.BigEndian
	default:
		return nil, nil
	}
	var offsets []uint32
	seen := make(map[uint32]bool, 8)
	off := bo.Uint32(data[4:8])
	for off >= 8 && int(off)+2 <= len(data) && !seen[off] && len(offsets) < 256 {
		seen[off] = true
		offsets = append(offsets, off)
		cnt := int(bo.Uint16(data[off : off+2]))
		nextPos := int(off) + 2 + cnt*12
		if nextPos+4 > len(data) {
			break
		}
		off = bo.Uint32(data[nextPos : nextPos+4])
	}
	return offsets, bo
}

// patchedTIFFReader provides a zero-copy io.ReadSeeker/io.ReaderAt view over a multi-page TIFF
// buffer with bytes [4:8] patched to point directly at a target page's IFD offset (zero 100MB clone!).
type patchedTIFFReader struct {
	data  []byte
	hdr4  [4]byte
	pos   int64
}

func newPatchedTIFFReader(data []byte, bo binary.ByteOrder, ifdOff uint32) *patchedTIFFReader {
	r := &patchedTIFFReader{data: data}
	bo.PutUint32(r.hdr4[:], ifdOff)
	return r
}

func (r *patchedTIFFReader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, fmt.Errorf("tiff: negative offset")
	}
	if off >= int64(len(r.data)) {
		return 0, io.EOF
	}
	n := copy(p, r.data[off:])
	for i := 0; i < n; i++ {
		abs := off + int64(i)
		if abs >= 4 && abs < 8 {
			p[i] = r.hdr4[abs-4]
		}
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (r *patchedTIFFReader) Read(p []byte) (int, error) {
	n, err := r.ReadAt(p, r.pos)
	r.pos += int64(n)
	return n, err
}

func (r *patchedTIFFReader) Seek(offset int64, whence int) (int64, error) {
	var next int64
	switch whence {
	case io.SeekStart:
		next = offset
	case io.SeekCurrent:
		next = r.pos + offset
	case io.SeekEnd:
		next = int64(len(r.data)) + offset
	default:
		return 0, fmt.Errorf("tiff: invalid whence")
	}
	if next < 0 {
		return 0, fmt.Errorf("tiff: negative seek")
	}
	r.pos = next
	return next, nil
}

// readTIFFIFDMetadata reads EXIF Orientation (tag 274) and embedded ICC profile (tag 34675)
// directly from the target page IFD without copying the TIFF buffer.
func readTIFFIFDMetadata(data []byte, bo binary.ByteOrder, ifdOff uint32) (orient int, icc []byte) {
	if bo == nil || ifdOff < 8 || int(ifdOff)+2 > len(data) {
		return 1, nil
	}
	orient = 1
	count := int(bo.Uint16(data[ifdOff : ifdOff+2]))
	off := int(ifdOff) + 2
	for i := 0; i < count && off+12 <= len(data); i++ {
		tag := bo.Uint16(data[off : off+2])
		switch tag {
		case 274: // Orientation (SHORT or LONG)
			typ := bo.Uint16(data[off+2 : off+4])
			var v int
			if typ == 4 {
				v = int(bo.Uint32(data[off+8 : off+12]))
			} else if typ == 3 {
				v = int(bo.Uint16(data[off+8 : off+10]))
			}
			if v >= 1 && v <= 8 {
				orient = v
			}
		case 34675: // ICC Profile
			cnt := int(bo.Uint32(data[off+4 : off+8]))
			valOff := int(bo.Uint32(data[off+8 : off+12]))
			if cnt >= 128 && valOff >= 8 && valOff+cnt <= len(data) {
				icc = data[valOff : valOff+cnt]
			}
		}
		off += 12
	}
	return orient, icc
}

func checkTIFFConfigBounds(r io.ReadSeeker) error {
	cfg, err := tiff.DecodeConfig(r)
	_, _ = r.Seek(0, io.SeekStart)
	if err != nil {
		return nil // Let tiff.Decode report format-specific errors or fallbacks.
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxDecodeDim || cfg.Height > maxDecodeDim ||
		uint64(cfg.Width)*uint64(cfg.Height) > maxDecodePixels {
		return fmt.Errorf("image dimensions %dx%d exceed safe decode limit", cfg.Width, cfg.Height)
	}
	return nil
}

// wrapICCForRadiance wraps raw ICC bytes in a minimal WebP ICCP container when per-page TIFF ICC
// differs from IFD0 so radiance.ApplyCMYKICC can parse it cleanly without cloning the TIFF buffer.
func wrapICCForRadiance(icc []byte) []byte {
	if len(icc) < 132 {
		return nil
	}
	pad := len(icc) & 1
	out := make([]byte, 20+len(icc)+pad)
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(12+len(icc)+pad))
	copy(out[8:12], "WEBP")
	copy(out[12:16], "ICCP")
	binary.LittleEndian.PutUint32(out[16:20], uint32(len(icc)))
	copy(out[20:], icc)
	return out
}

func applyCMYKTIFFICC(cmyk *image.CMYK, rawTIFF, pageICC []byte) (*image.RGBA, string) {
	if len(pageICC) >= 132 {
		if converted, cp := radiance.ApplyCMYKICC(cmyk, wrapICCForRadiance(pageICC)); converted != nil {
			return converted, cp
		}
	}
	return radiance.ApplyCMYKICC(cmyk, rawTIFF)
}

func decodeTIFFPage(path string, data []byte, size int64, page int) (*Asset, error) {
	offsets, bo := listTIFFIFDOffsets(data)
	pageCount := max(len(offsets), 1)
	if page < 0 || page >= pageCount {
		page = 0
	}

	var pageOrient int = 1
	var pageICC []byte
	if len(offsets) > 0 && bo != nil {
		pageOrient, pageICC = readTIFFIFDMetadata(data, bo, offsets[page])
	} else {
		pageOrient = readEXIFOrientation(data)
		pageICC = radiance.ExtractICC(data)
	}

	skipWICForCMYK := radiance.ColorManagementEnabled() && len(pageICC) >= 40 && string(pageICC[16:20]) == "CMYK"

	buildFromWIC := func() *Asset {
		o := pageOrient
		nativeRGBA, hasAlpha, channels, wicPages, origW, origH, oriented := decodeFastNativePageRGBAOriented(data, page, o)
		if nativeRGBA == nil {
			return nil
		}
		if wicPages > pageCount {
			pageCount = wicPages
		}
		colorProf := radiance.ApplyICCBytes(nativeRGBA, pageICC)
		rgba := nativeRGBA
		if o > 1 && !oriented {
			rgba = orientToRGBA(nativeRGBA, o)
			if o >= 5 {
				origW, origH = origH, origW
			}
		}
		overview, fullRaster, w, h, oversized := attachTiledDisplayRGBA(rgba, origW, origH)
		bmp := ui.NewBitmap(overview)
		a := &Asset{
			Path:         path,
			Format:       FormatTIFF,
			FormatLabel:  "TIFF",
			FileSize:     size,
			Width:        w,
			Height:       h,
			OrigWidth:    origW,
			OrigHeight:   origH,
			Oversized:    oversized,
			BitDepth:     8,
			HasAlpha:     hasAlpha,
			Channels:     channels,
			ColorProfile: colorProf,
			Bitmap:       bmp,
			base:         overview,
			fullRaster:   fullRaster,
		}
		if oversized && fullRaster == nil {
			bw, bh := bmp.Size()
			a.Warnings = append(a.Warnings, fmt.Sprintf("GPU %dx%d", bw, bh))
		}
		return a
	}

	var rdr io.ReadSeeker = bytes.NewReader(data)
	if len(offsets) > 1 && page > 0 && bo != nil {
		rdr = newPatchedTIFFReader(data, bo, offsets[page])
	}
	if err := checkTIFFConfigBounds(rdr); err != nil {
		return nil, err
	}

	var asset *Asset
	if !skipWICForCMYK {
		asset = buildFromWIC()
	}
	if asset == nil {
		img, err := tiff.Decode(rdr)
		if err != nil {
			// Pure-Go x/image/tiff does not support Photometric=5 (CMYK); try raw WIC 32bppCMYK
			// so embedded 4D CMYK ICC profiles are applied accurately instead of failing.
			if cmyk, wicPages := decodeFastNativePageCMYK(data, page); cmyk != nil {
				if wicPages > pageCount {
					pageCount = wicPages
				}
				img = cmyk
				err = nil
			}
		}
		if err != nil {
			// Try 16-bit integer / 32-bit float multi-page TIFF fallback via WIC.
			if hiImg, wicPages := decodeFastNativePageHighDepth(data, page); hiImg != nil {
				if wicPages > pageCount {
					pageCount = wicPages
				}
				img = hiImg
				err = nil
			}
		}
		if err != nil {
			// If we skipped WIC for CMYK ICC and pure-Go tiff.Decode doesn't support the compression, fall back to WIC.
			if skipWICForCMYK {
				asset = buildFromWIC()
			}
			if asset == nil {
				return nil, err
			}
		} else if _, isHDR := img.(*radiance.Image); isHDR {
			if pageOrient > 1 {
				img = orientImage(img, pageOrient)
			}
			asset = buildAssetFromImage(path, FormatTIFF, "TIFF", size, img, false, true, data, pageICC, 0, 0)
		} else {
			o := pageOrient
			var rgba *image.RGBA
			var colorProf string
			if cmyk, isCMYK := img.(*image.CMYK); isCMYK {
				if converted, cp := applyCMYKTIFFICC(cmyk, data, pageICC); converted != nil {
					rgba = converted
					colorProf = cp
					if o > 1 {
						rgba = orientToRGBA(rgba, o)
					}
				}
			} else if is16BitSDRImage(img) {
				rgba, colorProf = convert16BitSDRForDisplay(img, FormatTIFF, data, pageICC, 0, 0, o)
			}
			if rgba == nil {
				rgba = orientToRGBA(img, o)
				colorProf = radiance.ApplyICCBytes(rgba, pageICC)
			}
			origW, origH := rgba.Rect.Dx(), rgba.Rect.Dy()
			overview, fullRaster, w, h, oversized := attachTiledDisplayRGBA(rgba, origW, origH)
			bitDepth, hasAlpha, channels := inspectImageChannels(img, FormatTIFF)
			bmp := ui.NewBitmap(overview)
			asset = &Asset{
				Path:         path,
				Format:       FormatTIFF,
				FormatLabel:  "TIFF",
				FileSize:     size,
				Width:        w,
				Height:       h,
				OrigWidth:    origW,
				OrigHeight:   origH,
				Oversized:    oversized,
				BitDepth:     bitDepth,
				HasAlpha:     hasAlpha,
				Channels:     channels,
				ColorProfile: colorProf,
				Bitmap:       bmp,
				base:         overview,
				fullRaster:   fullRaster,
			}
			if oversized && fullRaster == nil {
				bw, bh := bmp.Size()
				asset.Warnings = append(asset.Warnings, fmt.Sprintf("GPU %dx%d", bw, bh))
			}
		}
	}

	if asset.Preview == nil {
		previewSrc := asset.PrepareDisplayLevels()
		asset.Preview = MakePreview(previewSrc, PreviewMaxSide)
		asset.Thumb = MakePreview(asset.Preview, 128)
	}
	asset.PageIndex = page
	asset.PageCount = pageCount
	if pageCount > 1 {
		rawCopy := data
		asset.pageRawBytes = int64(len(rawCopy))
		asset.loadPage = func(p int) (*Asset, error) {
			return decodeTIFFPage(path, rawCopy, size, p)
		}
	}
	return asset, nil
}

type icoDirEntry struct {
	w, h   int
	bpp    int
	rawDir [16]byte
	payload []byte
}

func parseICOEntries(data []byte) []icoDirEntry {
	if len(data) < 6 || binary.LittleEndian.Uint16(data[0:2]) != 0 {
		return nil
	}
	resType := binary.LittleEndian.Uint16(data[2:4])
	if resType != 1 && resType != 2 { // 1=ICO, 2=CUR
		return nil
	}
	cnt := int(binary.LittleEndian.Uint16(data[4:6]))
	if cnt <= 0 || cnt > 64 || 6+cnt*16 > len(data) {
		return nil
	}
	entries := make([]icoDirEntry, 0, cnt)
	for i := 0; i < cnt; i++ {
		off := 6 + i*16
		w := int(data[off])
		if w == 0 {
			w = 256
		}
		h := int(data[off+1])
		if h == 0 {
			h = 256
		}
		bpp := int(binary.LittleEndian.Uint16(data[off+6 : off+8]))
		if resType == 2 {
			// In CUR files bytes [4:8] store cursor hotspot (X, Y) instead of planes/bpp.
			bpp = 32
		}
		sz := int(binary.LittleEndian.Uint32(data[off+8 : off+12]))
		imgOff := int(binary.LittleEndian.Uint32(data[off+12 : off+16]))
		if sz <= 0 || imgOff < 6+cnt*16 || imgOff+sz > len(data) {
			continue
		}
		var dir [16]byte
		copy(dir[:], data[off:off+16])
		if resType == 2 {
			// Normalize CUR hotspot fields to standard ICO planes=1, bpp=32 so ico.Decode accepts it cleanly.
			binary.LittleEndian.PutUint16(dir[4:6], 1)
			binary.LittleEndian.PutUint16(dir[6:8], 32)
		}
		entries = append(entries, icoDirEntry{
			w:       w,
			h:       h,
			bpp:     bpp,
			rawDir:  dir,
			payload: data[imgOff : imgOff+sz],
		})
	}
	// Sort largest resolution / highest bit depth first so Page 0 is always the crispest icon!
	sort.SliceStable(entries, func(i, j int) bool {
		ai, aj := entries[i].w*entries[i].h, entries[j].w*entries[j].h
		if ai != aj {
			return ai > aj
		}
		return entries[i].bpp > entries[j].bpp
	})
	return entries
}

func buildSingleEntryICO(e icoDirEntry) []byte {
	out := make([]byte, 6+16+len(e.payload))
	binary.LittleEndian.PutUint16(out[0:2], 0)
	binary.LittleEndian.PutUint16(out[2:4], 1)
	binary.LittleEndian.PutUint16(out[4:6], 1)
	copy(out[6:22], e.rawDir[:])
	binary.LittleEndian.PutUint32(out[6+8:6+12], uint32(len(e.payload)))
	binary.LittleEndian.PutUint32(out[6+12:6+16], 22)
	copy(out[22:], e.payload)
	return out
}

func decodeICOBytes(data []byte) (image.Image, error) {
	if entries := parseICOEntries(data); len(entries) > 0 {
		if img, err := ico.Decode(bytes.NewReader(buildSingleEntryICO(entries[0]))); err == nil {
			return unwrapPicsetImage(img), nil
		}
	}
	img, err := ico.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return unwrapPicsetImage(img), nil
}

func decodeICOPage(path string, data []byte, size int64, page int) (*Asset, error) {
	label := "ICO"
	if len(data) >= 4 && binary.LittleEndian.Uint16(data[2:4]) == 2 {
		label = "CUR"
	}
	entries := parseICOEntries(data)
	if len(entries) == 0 {
		img, err := ico.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		return assetFromOwnedImageColorManaged(path, FormatICO, label, size, unwrapPicsetImage(img), nil, nil, 0, 0), nil
	}
	if page < 0 || page >= len(entries) {
		page = 0
	}
	single := buildSingleEntryICO(entries[page])
	img, err := ico.Decode(bytes.NewReader(single))
	if err != nil {
		// Fallback to default multi-icon decode
		img, err = ico.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
	}
	asset := assetFromOwnedImageColorManaged(path, FormatICO, label, size, unwrapPicsetImage(img), nil, nil, 0, 0)
	asset.PageIndex = page
	if len(entries) > 1 {
		asset.PageCount = len(entries)
		rawCopy := data
		asset.pageRawBytes = int64(len(rawCopy))
		asset.loadPage = func(p int) (*Asset, error) {
			return decodeICOPage(path, rawCopy, size, p)
		}
	}
	return asset, nil
}
