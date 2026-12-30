package decoder

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	"aicsiy/internal/archive"
	"aicsiy/internal/imgmeta"
	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
)

const maxRawPreviewBytes = 64 * 1024 * 1024

func init() {
	Register(FormatRAW, decodeRAW, decodeRAWSource)
}

// OpenRAWPreview extracts only the embedded JPEG preview from a Camera RAW file (<10ms)
// so the active canvas displays an immediate image while full sensor demosaicing runs in
// the background. Non-RAW files return (nil, nil) immediately with zero I/O.
func OpenRAWPreview(ctx context.Context, path string) (*Asset, error) {
	if archive.IsVirtualPath(path) || !isRAWCandidateExt(path) || ctx.Err() != nil {
		return nil, nil
	}
	f, st, err := openImageSource(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	jpg, err := imgmeta.ExtractRAWPreviewReader(f, st.Size(), maxRawPreviewBytes)
	if err != nil || len(jpg) == 0 || ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var orient int
	if meta, ok := imgmeta.Read(f, st.Size()); ok {
		orient = meta.Orientation
	}
	asset, err := buildRAWAssetWithOrient(ctx, path, jpg, orient, st.Size())
	if asset != nil {
		asset.SourceInfo = st
		asset.SourceModified = st.ModTime()
	}
	return asset, err
}

func decodeRAW(ctx context.Context, path string, data []byte) (*Asset, error) {
	if len(data) > 0 && HasFastRAWBackend() {
		if rgba, _, _, usedGamut, ok := decodeFastRAW(ctx, data, false); ok && rgba != nil {
			return nativeRAWAssetWithGamut(path, int64(len(data)), rgba, data, usedGamut), nil
		}
	}
	if img, err := developBufferOrFile(ctx, path, data); err != nil {
		return nil, err
	} else if img != nil {
		return nativeRAWAsset(path, int64(len(data)), img, data), nil
	}
	jpegBytes, err := ExtractRAWPreview(data, path)
	if err != nil {
		return nil, err
	}
	return buildRAWAsset(ctx, path, jpegBytes, data, int64(len(data)))
}

func decodeRAWFile(ctx context.Context, path string, fileSize int64) (*Asset, error) {
	if HasFastRAWBackend() {
		if rgba, _, _, usedGamut, ok := decodeFastRAWFile(ctx, path, false); ok && rgba != nil {
			return nativeRAWAssetWithGamut(path, fileSize, rgba, nil, usedGamut), nil
		}
	}
	img, data, err := developFileWithData(ctx, path)
	if err != nil {
		return nil, err
	}
	if img != nil {
		return nativeRAWAsset(path, fileSize, img, data), nil
	}
	if len(data) > 0 {
		// Already read into memory during the single WIC attempt; extract embedded JPEG directly without re-reading disk.
		jpegBytes, err := ExtractRAWPreview(data, path)
		if err != nil {
			return nil, err
		}
		return buildRAWAsset(ctx, path, jpegBytes, data, fileSize)
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	if jpegBytes, err := imgmeta.ExtractRAWPreviewReader(f, fileSize, maxRawPreviewBytes); err == nil && len(jpegBytes) > 0 {
		var rawOrient int
		if meta, ok := imgmeta.Read(f, fileSize); ok {
			rawOrient = meta.Orientation
		}
		return buildRAWAssetWithOrient(ctx, path, jpegBytes, rawOrient, fileSize)
	}
	if fileSize > maxDecodeFileBytes {
		return nil, fmt.Errorf("image file size %d MB exceeds safe limit (%d MB)", fileSize>>20, maxDecodeFileBytes>>20)
	}

	data, err = os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	jpegBytes, err := ExtractRAWPreview(data, path)
	if err != nil {
		return nil, err
	}
	return buildRAWAsset(ctx, path, jpegBytes, data, fileSize)
}

func buildRAWAsset(ctx context.Context, path string, jpegBytes, rawData []byte, fileSize int64) (*Asset, error) {
	var rawOrient int
	if len(rawData) > 0 {
		rawOrient = readEXIFOrientation(rawData)
	}
	return buildRAWAssetWithOrient(ctx, path, jpegBytes, rawOrient, fileSize)
}

func nativeRAWAsset(path string, size int64, img image.Image, data []byte) *Asset {
	return nativeRAWAssetWithGamut(path, size, img, data, 0)
}

func nativeRAWAssetWithGamut(path string, size int64, img image.Image, data []byte, usedGamut uint32) *Asset {
	var prim, tr uint16
	switch usedGamut {
	case 1:
		prim, tr = 12, 13
	case 2:
		if rgba, ok := img.(*image.RGBA); ok && radiance.ColorManagementEnabled() {
			xf := radiance.BuildColorTransform(radiance.AdobeRGBProfile(), radiance.EffectiveDisplayICCProfile())
			if !xf.IsNoop() {
				xf.TransformRGBA(rgba)
			}
			a := buildAssetFromImage(path, FormatRAW, rawFormatLabel(path), size, rgba, false, true, nil, nil, 0, 0)
			a.ColorProfile = "Adobe RGB (RAW)"
			if len(data) > 0 && strings.EqualFold(filepath.Ext(path), ".dng") {
				w, h := imgmeta.ReducedTIFFDimensions(data)
				a.PreviewOnly = w > 0 && h > 0 && ((w == a.Width && h == a.Height) || (w == a.Height && h == a.Width))
			}
			return a
		}
	}
	a := assetFromOwnedImageColorManaged(path, FormatRAW, rawFormatLabel(path), size, img, nil, nil, prim, tr)
	if usedGamut == 1 {
		a.ColorProfile = "Display P3 (RAW)"
	} else if usedGamut == 2 {
		a.ColorProfile = "Adobe RGB (RAW)"
	}
	// Some system codecs expose the DNG's reduced IFD0 as their decoded frame.
	if len(data) > 0 && strings.EqualFold(filepath.Ext(path), ".dng") {
		w, h := imgmeta.ReducedTIFFDimensions(data)
		a.PreviewOnly = w > 0 && h > 0 && ((w == a.Width && h == a.Height) || (w == a.Height && h == a.Width))
	}
	return a
}

func buildRAWAssetWithOrient(ctx context.Context, path string, jpegBytes []byte, fallbackOrient int, fileSize int64) (*Asset, error) {
	label := rawFormatLabel(path)
	asset, err := decodeStandardBitmapWithFallbackOrient(ctx, path, FormatJPEG, jpegBytes, fileSize, fallbackOrient)
	if err != nil {
		return nil, fmt.Errorf("decode embedded %s preview: %w", label, err)
	}
	asset.Format = FormatRAW
	asset.FormatLabel = label
	asset.PreviewOnly = true
	return asset, nil
}

func decodeRAWPreviewSource(data []byte, path string) (image.Image, error) {
	jpegBytes, err := ExtractRAWPreview(data, path)
	if err != nil {
		return nil, err
	}
	if err := checkImageConfigBounds(jpegBytes); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(jpegBytes))
	if err != nil {
		return nil, err
	}
	if o := readEXIFOrientation(jpegBytes); o > 1 {
		return orientImage(img, o), nil
	}
	if o := readEXIFOrientation(data); o > 1 {
		return orientImage(img, o), nil
	}
	return img, nil
}

func decodeRAWSource(ctx context.Context, path string, data []byte) (image.Image, error) {
	if HasFastRAWBackend() {
		if len(data) > 0 {
			if img16, ok := decodeFastRAW16(ctx, data); ok && img16 != nil {
				return img16, ctx.Err()
			}
		} else if path != "" && !archive.IsVirtualPath(path) {
			if img16, ok := decodeFastRAWFile16(ctx, path); ok && img16 != nil {
				return img16, ctx.Err()
			}
		}
	}
	if img, err := developBufferOrFile(ctx, path, data); err != nil {
		return nil, err
	} else if img != nil {
		return img, nil
	}
	return decodeRAWPreviewSource(data, path)
}

// developFileWithData reads path into memory once (closing the OS file handle immediately so Windows
// never locks RAW files) and attempts OS-native sensor development. On codec miss (img == nil), it
// returns the already-read buffer so callers can fall back to embedded JPEG extraction without a
// second disk read or a second WIC attempt.
func developFileWithData(ctx context.Context, path string) (image.Image, []byte, error) {
	if err := ctx.Err(); err != nil || developRAW == nil {
		return nil, nil, err
	}
	var data []byte
	if path != "" {
		if st, err := os.Stat(path); err == nil && st.Size() <= maxDecodeFileBytes {
			if b, rerr := os.ReadFile(path); rerr == nil && len(b) > 0 {
				data = b
			}
		}
	}
	img, err := developBufferOrFile(ctx, path, data)
	return img, data, err
}

// DecodeRAWFitProxy decodes a fast half-size true-RAW asset sharing the exact same color
// pipeline as full-resolution Rust RAW development (zero color shift, zero embedded JPEG flash).
// Returns (nil, nil) when the companion DLL is unavailable, path is not RAW, or decoding misses.
func DecodeRAWFitProxy(ctx context.Context, path string) (*Asset, error) {
	if !IsRAWFastProxyCandidate(path) || ctx.Err() != nil {
		return nil, nil
	}
	f, st, err := openImageSource(path)
	if err != nil {
		return nil, err
	}
	f.Close()
	return decodeRAWFitProxy(ctx, path, st, false)
}

func decodeRAWFitProxy(ctx context.Context, path string, st os.FileInfo, fileOnly bool) (*Asset, error) {
	if st.Size() <= 0 || st.Size() > maxDecodeFileBytes {
		return nil, nil
	}
	rgba, origW, origH, usedGamut, ok := decodeFastRAWFile(ctx, path, true)
	if !ok || rgba == nil {
		if err := ctx.Err(); fileOnly || err != nil {
			return nil, err
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil, rerr
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		rgba, origW, origH, usedGamut, ok = decodeFastRAW(ctx, data, true)
	}
	if err := ctx.Err(); !ok || rgba == nil || err != nil {
		return nil, err
	}
	var colorProf string
	switch usedGamut {
	case 1:
		_, _ = radiance.ApplySDRCICP(rgba, 12, 13)
		colorProf = "Display P3 (RAW)"
	case 2:
		if radiance.ColorManagementEnabled() {
			xf := radiance.BuildColorTransform(radiance.AdobeRGBProfile(), radiance.EffectiveDisplayICCProfile())
			if !xf.IsNoop() {
				xf.TransformRGBA(rgba)
			}
		}
		colorProf = "Adobe RGB (RAW)"
	default:
		colorProf = applyRGBAImageColorWithICC(rgba, FormatRAW, nil, nil)
	}
	overview, fullRaster, w, h, oversized := attachTiledDisplayRGBA(rgba, rgba.Rect.Dx(), rgba.Rect.Dy())
	if origW <= 0 || origH <= 0 {
		origW, origH = w, h
	}
	bmp := ui.NewBitmap(overview)
	asset := &Asset{
		Path:           path,
		Format:         FormatRAW,
		FormatLabel:    rawFormatLabel(path),
		FileSize:       st.Size(),
		SourceInfo:     st,
		SourceModified: st.ModTime(),
		Width:          origW,
		Height:         origH,
		OrigWidth:      origW,
		OrigHeight:     origH,
		Oversized:      oversized,
		BitDepth:       8,
		HasAlpha:       false,
		Channels:       3,
		ColorProfile:   colorProf,
		PreviewOnly:    false,
		Bitmap:         bmp,
		base:           overview,
		fullRaster:     fullRaster,
	}
	asset.fitProxy.Store(true)
	previewSrc := asset.PrepareDisplayLevels()
	asset.Preview = MakePreview(previewSrc, PreviewMaxSide)
	asset.Thumb = MakePreview(asset.Preview, 128)
	return asset, nil
}

func developBufferOrFile(ctx context.Context, path string, data []byte) (image.Image, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(data) == 0 && path != "" {
		if st, err := os.Stat(path); err == nil && st.Size() <= maxDecodeFileBytes {
			if b, rerr := os.ReadFile(path); rerr == nil && len(b) > 0 {
				data = b
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(data) > 0 && HasFastRAWBackend() {
		// Always develop into sRGB (gamut=0) on the export/source fallback path so
		// wide-gamut display ICC never contaminates untagged exported pixels.
		if rgba, _, _, _, ok := decodeFastRAWWithGamut(ctx, data, false, 0); ok && rgba != nil {
			return rgba, ctx.Err()
		}
	}
	if developRAW == nil {
		return nil, ctx.Err()
	}
	var orient int
	if len(data) > 0 {
		if meta, ok := imgmeta.Read(bytes.NewReader(data), int64(len(data))); ok {
			orient = meta.Orientation
		}
		if orient <= 1 {
			orient = readEXIFOrientation(data)
		}
	} else if path != "" {
		if f, err := os.Open(path); err == nil {
			if st, serr := f.Stat(); serr == nil {
				if meta, ok := imgmeta.Read(f, st.Size()); ok {
					orient = meta.Orientation
				}
			}
			_ = f.Close()
		}
	}
	img, alreadyOriented := developRAW(ctx, path, data, orient)
	if img == nil {
		return nil, ctx.Err()
	}
	if orient > 1 && !alreadyOriented {
		img = orientImage(img, orient)
	}
	return img, ctx.Err()
}

func rawFormatLabel(path string) string {
	ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(path), "."))
	if ext == "" {
		return "RAW"
	}
	return ext + " RAW"
}

// ExtractRAWPreview extracts the largest embedded full-size JPEG preview from camera RAW files
// (Canon CR3/CR2, Nikon NEF, Sony ARW, Adobe DNG, Pentax PEF, Panasonic RW2, Fujifilm RAF, Olympus ORF).
func ExtractRAWPreview(data []byte, path string) ([]byte, error) {
	if len(data) < 16 {
		return nil, errors.New("raw file too short")
	}

	if b, err := imgmeta.ExtractRAWPreviewReader(bytes.NewReader(data), int64(len(data)), maxRawPreviewBytes); err == nil && len(b) > 0 {
		return b, nil
	}

	// Olympus ORF ("IIRO"/"IIRS") or fallback JPEG SOI..EOI stream scan for largest baseline/progressive JPEG
	if b, ok := scanLargestJPEG(data); ok {
		return b, nil
	}

	return nil, fmt.Errorf("no embedded JPEG preview found in %s", filepath.Base(path))
}

// scanLargestJPEG scans for embedded JPEG streams (e.g., Olympus ORF) and selects the largest valid one.
func scanLargestJPEG(data []byte) ([]byte, bool) {
	var best []byte
	for i := 0; i < len(data)-4; i++ {
		if data[i] != 0xFF || data[i+1] != 0xD8 || data[i+2] != 0xFF {
			continue
		}
		m := data[i+3]
		if m != 0xE0 && m != 0xE1 && m != 0xDB && m != 0xC0 && m != 0xC2 {
			continue
		}
		endPos := findJPEGEnd(data, i)
		if endPos <= i+4 {
			continue
		}
		cand := data[i:endPos]
		if len(cand) <= maxRawPreviewBytes && len(cand) > len(best) {
			if cfg, _, err := image.DecodeConfig(bytes.NewReader(cand)); err == nil && cfg.Width >= 160 {
				best = cand
			}
		}
		i = endPos - 1
	}
	if len(best) == 0 {
		return nil, false
	}
	return bytes.Clone(best), true
}

func findJPEGEnd(data []byte, start int) int {
	pos := start + 2
	for pos+1 < len(data) {
		if pos-start > maxRawPreviewBytes {
			return -1
		}
		if data[pos] != 0xFF {
			return -1
		}
		for pos < len(data) && data[pos] == 0xFF {
			pos++
		}
		if pos >= len(data) {
			return -1
		}
		marker := data[pos]
		pos++
		if marker == 0xD9 { // EOI
			return pos
		}
		if marker == 0x00 || marker == 0xD8 {
			return -1
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if pos+2 > len(data) {
			return -1
		}
		segLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		if segLen < 2 || pos+segLen > len(data) {
			return -1
		}
		pos += segLen
		if marker == 0xDA { // SOS
			for pos+1 < len(data) {
				if pos-start > maxRawPreviewBytes {
					return -1
				}
				if data[pos] != 0xFF {
					pos++
					continue
				}
				next := pos + 1
				for next < len(data) && data[next] == 0xFF {
					next++
				}
				if next >= len(data) {
					return -1
				}
				m := data[next]
				if m == 0x00 || (m >= 0xD0 && m <= 0xD7) {
					pos = next + 1
					continue
				}
				pos = next - 1
				break
			}
		}
	}
	return -1
}
