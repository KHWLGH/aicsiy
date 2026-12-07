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
	return a != nil && a.PageCount > 1 && a.loadPage != nil
}

// LoadPage decodes and returns page idx (0..PageCount-1) of a multi-page asset cleanly.
func (a *Asset) LoadPage(idx int) (*Asset, error) {
	if a == nil || a.loadPage == nil {
		return nil, fmt.Errorf("asset is not multi-page")
	}
	if idx < 0 || idx >= a.PageCount {
		return nil, fmt.Errorf("page index %d out of range [0..%d)", idx, a.PageCount)
	}
	return a.loadPage(idx)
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
		case 274: // Orientation (SHORT)
			v := int(bo.Uint16(data[off+8 : off+10]))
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

	var asset *Asset
	if nativeRGBA, hasAlpha, channels, wicPages, origW, origH := decodeFastNativePageRGBA(data, page); nativeRGBA != nil {
		if wicPages > pageCount {
			pageCount = wicPages
		}
		colorProf := radiance.ApplyICCBytes(nativeRGBA, pageICC)
		o := pageOrient
		rgba := nativeRGBA
		if o > 1 {
			rgba = orientToRGBA(nativeRGBA, o)
			if o >= 5 {
				origW, origH = origH, origW
			}
		}
		overview, fullRaster, w, h, oversized := attachTiledDisplayRGBA(rgba, origW, origH)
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
			asset.Warnings = append(asset.Warnings, fmt.Sprintf("GPU %dx%d", bw, bh))
		}
	} else {
		var rdr io.Reader = bytes.NewReader(data)
		if len(offsets) > 1 && page > 0 && bo != nil {
			rdr = newPatchedTIFFReader(data, bo, offsets[page])
		}
		img, err := tiff.Decode(rdr)
		if err != nil {
			return nil, err
		}
		o := pageOrient
		rgba := orientToRGBA(img, o)
		colorProf := radiance.ApplyICCBytes(rgba, pageICC)
		origW, origH := rgba.Rect.Dx(), rgba.Rect.Dy()
		rgba, oversized := clampDisplayTextureRGBA(rgba)
		bitDepth, hasAlpha, channels := inspectImageChannels(img, FormatTIFF)
		bmp := ui.NewBitmap(rgba)
		w, h := bmp.Size()
		var precision image.Image
		if bitDepth > 8 {
			precision = orientImage(img, o)
		}
		asset = &Asset{
			wideSource:   precision,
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
			base:         rgba,
		}
		if oversized {
			asset.Warnings = append(asset.Warnings, fmt.Sprintf("GPU %dx%d", w, h))
		}
	}

	previewSrc := asset.PrepareDisplayLevels()
	asset.Preview = MakePreview(previewSrc, PreviewMaxSide)
	asset.Thumb = MakePreview(asset.Preview, 128)
	asset.PageIndex = page
	asset.PageCount = pageCount
	if pageCount > 1 {
		rawCopy := data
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
			return img, nil
		}
	}
	return ico.Decode(bytes.NewReader(data))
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
		asset := AssetFromImage(path, FormatICO, label, size, img)
		applyAssetICC(asset, nil)
		return asset, nil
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
	asset := AssetFromImage(path, FormatICO, label, size, img)
	applyAssetICC(asset, nil)
	asset.PageIndex = page
	if len(entries) > 1 {
		asset.PageCount = len(entries)
		rawCopy := data
		asset.loadPage = func(p int) (*Asset, error) {
			return decodeICOPage(path, rawCopy, size, p)
		}
	}
	return asset, nil
}
