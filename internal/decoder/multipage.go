package decoder

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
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

func decodeTIFFPage(path string, data []byte, size int64, page int) (*Asset, error) {
	offsets, bo := listTIFFIFDOffsets(data)
	pageCount := max(len(offsets), 1)
	if page < 0 || page >= pageCount {
		page = 0
	}

	// Build a single-page view of TIFF by pointing header IFD0 to offsets[page] (for orientation & pure-Go fallback).
	pageData := data
	if len(offsets) > 1 && page > 0 && bo != nil {
		pageData = bytes.Clone(data)
		bo.PutUint32(pageData[4:8], offsets[page])
	}

	var asset *Asset
	if nativeRGBA, hasAlpha, channels, wicPages, origW, origH := decodeFastNativePageRGBA(data, page); nativeRGBA != nil {
		if wicPages > pageCount {
			pageCount = wicPages
		}
		colorProf := radiance.ApplyImageICC(nativeRGBA, pageData)
		o := readEXIFOrientation(pageData)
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
		img, err := tiff.Decode(bytes.NewReader(pageData))
		if err != nil {
			return nil, err
		}
		o := readEXIFOrientation(pageData)
		rgba := orientToRGBA(img, o)
		colorProf := radiance.ApplyImageICC(rgba, pageData)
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
	if len(data) < 6 || binary.LittleEndian.Uint16(data[0:2]) != 0 || binary.LittleEndian.Uint16(data[2:4]) != 1 {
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
		sz := int(binary.LittleEndian.Uint32(data[off+8 : off+12]))
		imgOff := int(binary.LittleEndian.Uint32(data[off+12 : off+16]))
		if sz <= 0 || imgOff < 6+cnt*16 || imgOff+sz > len(data) {
			continue
		}
		var dir [16]byte
		copy(dir[:], data[off:off+16])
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
	return ico.Decode(bytes.NewReader(data))
}

func decodeICOPage(path string, data []byte, size int64, page int) (*Asset, error) {
	entries := parseICOEntries(data)
	if len(entries) <= 1 {
		img, err := ico.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		return AssetFromImage(path, FormatICO, "ICO", size, img), nil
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
	asset := AssetFromImage(path, FormatICO, "ICO", size, img)
	asset.PageIndex = page
	asset.PageCount = len(entries)
	rawCopy := data
	asset.loadPage = func(p int) (*Asset, error) {
		return decodeICOPage(path, rawCopy, size, p)
	}
	return asset, nil
}
