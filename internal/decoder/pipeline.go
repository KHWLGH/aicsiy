package decoder

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"sync"

	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// Handler decodes a specific Format into an Asset (or source image.Image).
type Handler func(ctx context.Context, path string, data []byte) (*Asset, error)

// SourceHandler decodes a specific Format into a standard Go image.Image for export.
type SourceHandler func(ctx context.Context, path string, data []byte) (image.Image, error)

var (
	registryMu     sync.RWMutex
	extraDecoders  = map[Format]Handler{}
	sourceDecoders = map[Format]SourceHandler{}
)

// Register registers a pluggable decoder for L2/L3/L4 formats.
func Register(f Format, h Handler, src SourceHandler) {
	registryMu.Lock()
	defer registryMu.Unlock()
	if h != nil {
		extraDecoders[f] = h
	}
	if src != nil {
		sourceDecoders[f] = src
	}
}

// Decode loads and decodes an image file at path into an Asset ready for GPU display.
// It is safe to call from background goroutines.
func Decode(ctx context.Context, path string) (*Asset, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	format := Sniff(data, path)

	// Check registered L2/L3/L4 decoders first.
	registryMu.RLock()
	extHandler := extraDecoders[format]
	registryMu.RUnlock()
	if extHandler != nil {
		asset, err := extHandler(ctx, path, data)
		if err == nil && asset != nil {
			asset.Path = path
			asset.FileSize = info.Size()
			if asset.Format == "" {
				asset.Format = format
			}
			if asset.FormatLabel == "" {
				asset.FormatLabel = string(asset.Format)
			}
			return asset, nil
		}
		if format != FormatUnknown {
			return nil, fmt.Errorf("decode %s (%s): %w", format, path, err)
		}
	}

	switch format {
	case FormatSVG:
		return decodeSVG(path, data, info.Size())
	case FormatGIFAnimated:
		return decodeAnimatedGIF(path, data, info.Size())
	case FormatAPNG:
		return decodeAnimatedPNG(path, data, info.Size())
	case FormatTIFF:
		return decodeTIFF(path, data, info.Size())
	case FormatPNG, FormatJPEG, FormatWebP, FormatBMP, FormatGIF:
		return decodeStandardBitmap(path, format, data, info.Size())
	default:
		// Best-effort fallback through MyGo DecodeBitmap / Go image.Decode
		if asset, err := decodeStandardBitmap(path, format, data, info.Size()); err == nil {
			return asset, nil
		}
		return nil, fmt.Errorf("unsupported image format %q: %s", format, path)
	}
}

// DecodeSource decodes an image file into a standard Go image.Image for high-fidelity
// non-destructive export or clipboard synthesis.
func DecodeSource(ctx context.Context, path string) (image.Image, Format, error) {
	if err := ctx.Err(); err != nil {
		return nil, FormatUnknown, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, FormatUnknown, err
	}
	format := Sniff(data, path)

	registryMu.RLock()
	sh := sourceDecoders[format]
	registryMu.RUnlock()
	if sh != nil {
		img, err := sh(ctx, path, data)
		if err == nil && img != nil {
			return img, format, nil
		}
		if format != FormatUnknown {
			return nil, format, fmt.Errorf("decode %s (%s): %w", format, path, err)
		}
	}

	switch format {
	case FormatSVG:
		svg, err := ui.ParseSVG(data)
		if err != nil {
			return nil, format, err
		}
		w, h := ui.ImageSize(svg)
		if w <= 0 || h <= 0 {
			w, h = 1024, 1024
		}
		const maxSVGSide = 8192.0
		fw, fh := float64(w), float64(h)
		if fw > maxSVGSide || fh > maxSVGSide {
			scale := maxSVGSide / max(fw, fh)
			fw *= scale
			fh *= scale
		}
		iw := max(int(math.Ceil(fw)), 1)
		ih := max(int(math.Ceil(fh)), 1)
		img := svg.WithDark(true).Image(iw, ih, color.White)
		return img, format, nil
	case FormatTIFF:
		img, err := tiff.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, format, err
		}
		return applyEXIFOrientation(img, data), format, nil
	default:
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, format, err
		}
		return applyEXIFOrientation(img, data), format, nil
	}
}

func decodeStandardBitmap(path string, format Format, data []byte, size int64) (*Asset, error) {
	bmp, err := ui.DecodeBitmap(data)
	if err != nil {
		return nil, err
	}
	w, h := bmp.Size()
	if format == FormatUnknown {
		format = FormatPNG
	}

	// Build a tiny <=128px thumbnail for fast palette extraction without pinning full RGBA pixels,
	// plus an antialiased <=512px Preview for the crisp corner minimap.
	var thumb, preview *image.NRGBA
	bitDepth, hasAlpha, channels := 8, false, 3
	if src, _, err := image.Decode(bytes.NewReader(data)); err == nil {
		src = applyEXIFOrientation(src, data)
		thumb = MakeThumbnail(src, 128)
		preview = MakePreview(src, PreviewMaxSide)
		bitDepth, hasAlpha, channels = inspectImageChannels(src, format)
	}

	return &Asset{
		Path:        path,
		Format:      format,
		FormatLabel: string(format),
		FileSize:    size,
		Width:       w,
		Height:      h,
		BitDepth:    bitDepth,
		HasAlpha:    hasAlpha,
		Channels:    channels,
		Bitmap:      bmp,
		Thumb:       thumb,
		Preview:     preview,
	}, nil
}

func decodeTIFF(path string, data []byte, size int64) (*Asset, error) {
	img, err := tiff.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	img = applyEXIFOrientation(img, data)
	return AssetFromImage(path, FormatTIFF, "TIFF", size, img), nil
}

func decodeSVG(path string, data []byte, size int64) (*Asset, error) {
	svg, err := ui.ParseSVG(data)
	if err != nil {
		return nil, err
	}
	darkSVG := svg.WithDark(true)
	w, h := ui.ImageSize(darkSVG)
	if w <= 0 || h <= 0 {
		w, h = 512, 512
	}
	tw, th := 128, 128
	if w >= h {
		th = max(int(math.Round(128*float64(h)/float64(w))), 1)
	} else {
		tw = max(int(math.Round(128*float64(w)/float64(h))), 1)
	}
	var thumb, preview *image.NRGBA
	if rendered := darkSVG.Image(tw, th, color.White); rendered != nil {
		thumb = MakeThumbnail(rendered, 128)
	}
	// Crisp antialiased minimap overview rendered straight from the vector source
	pw, ph := PreviewMaxSide, PreviewMaxSide
	if w >= h {
		ph = max(int(math.Round(float64(PreviewMaxSide)*float64(h)/float64(w))), 1)
	} else {
		pw = max(int(math.Round(float64(PreviewMaxSide)*float64(w)/float64(h))), 1)
	}
	if rendered := darkSVG.Image(pw, ph, color.White); rendered != nil {
		preview = MakePreview(rendered, PreviewMaxSide)
	}
	return &Asset{
		Path:           path,
		Format:         FormatSVG,
		FormatLabel:    "SVG",
		FileSize:       size,
		Width:          max(int(math.Ceil(float64(w))), 1),
		Height:         max(int(math.Ceil(float64(h))), 1),
		BitDepth:       8,
		HasAlpha:       true,
		Channels:       4,
		SVG:            darkSVG,
		SVGUnsupported: svg.Unsupported(),
		Thumb:          thumb,
		Preview:        preview,
	}, nil
}

func decodeAnimatedGIF(path string, data []byte, size int64) (*Asset, error) {
	dec, err := ui.NewGIFDecoder(data)
	if err != nil {
		// Fall back to static first frame
		return decodeStandardBitmap(path, FormatGIF, data, size)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var thumb, preview *image.NRGBA
	bitDepth, hasAlpha, channels := 8, true, 4
	if first, _, err := image.Decode(bytes.NewReader(data)); err == nil {
		thumb = MakeThumbnail(first, 128)
		preview = MakePreview(first, PreviewMaxSide)
		bitDepth, hasAlpha, channels = inspectImageChannels(first, FormatGIFAnimated)
	}
	return &Asset{
		Path:        path,
		Format:      FormatGIFAnimated,
		FormatLabel: "GIF",
		FileSize:    size,
		Width:       cfg.Width,
		Height:      cfg.Height,
		BitDepth:    bitDepth,
		HasAlpha:    hasAlpha,
		Channels:    channels,
		AnimDecoder: dec,
		Thumb:       thumb,
		Preview:     preview,
	}, nil
}

func decodeAnimatedPNG(path string, data []byte, size int64) (*Asset, error) {
	dec, err := ui.NewAPNGDecoder(data)
	if err != nil {
		return decodeStandardBitmap(path, FormatPNG, data, size)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var thumb, preview *image.NRGBA
	bitDepth, hasAlpha, channels := 8, true, 4
	if first, _, err := image.Decode(bytes.NewReader(data)); err == nil {
		thumb = MakeThumbnail(first, 128)
		preview = MakePreview(first, PreviewMaxSide)
		bitDepth, hasAlpha, channels = inspectImageChannels(first, FormatAPNG)
	}
	return &Asset{
		Path:        path,
		Format:      FormatAPNG,
		FormatLabel: "APNG",
		FileSize:    size,
		Width:       cfg.Width,
		Height:      cfg.Height,
		BitDepth:    bitDepth,
		HasAlpha:    hasAlpha,
		Channels:    channels,
		AnimDecoder: dec,
		Thumb:       thumb,
		Preview:     preview,
	}, nil
}

// AssetFromImage wraps any decoded image.Image into an Asset with a GPU bitmap and thumbnail.
func AssetFromImage(path string, format Format, label string, size int64, img image.Image) *Asset {
	bmp := ui.NewBitmap(img)
	w, h := bmp.Size()
	bitDepth, hasAlpha, channels := inspectImageChannels(img, format)
	return &Asset{
		Path:        path,
		Format:      format,
		FormatLabel: label,
		FileSize:    size,
		Width:       w,
		Height:      h,
		BitDepth:    bitDepth,
		HasAlpha:    hasAlpha,
		Channels:    channels,
		Bitmap:      bmp,
		Thumb:       MakeThumbnail(img, 128),
		Preview:     MakePreview(img, PreviewMaxSide),
	}
}

func inspectImageChannels(src image.Image, format Format) (bitDepth int, hasAlpha bool, channels int) {
	bitDepth = 8
	channels = 3
	if format == FormatEXR {
		bitDepth = 32
	}
	if src == nil {
		return bitDepth, false, channels
	}
	switch src.ColorModel() {
	case color.RGBA64Model, color.NRGBA64Model:
		if bitDepth < 16 {
			bitDepth = 16
		}
	case color.Gray16Model:
		if bitDepth < 16 {
			bitDepth = 16
		}
		channels = 1
	case color.GrayModel:
		channels = 1
	}
	if op, ok := src.(interface{ Opaque() bool }); ok {
		hasAlpha = !op.Opaque()
	} else if format == FormatPNG || format == FormatAPNG || format == FormatWebP || format == FormatGIF || format == FormatGIFAnimated || format == FormatICO || format == FormatSVG {
		b := src.Bounds()
		stepX := max(b.Dx()/48, 1)
		stepY := max(b.Dy()/48, 1)
	scan:
		for y := b.Min.Y; y < b.Max.Y; y += stepY {
			for x := b.Min.X; x < b.Max.X; x += stepX {
				if _, _, _, a := src.At(x, y).RGBA(); a < 0xFFFF {
					hasAlpha = true
					break scan
				}
			}
		}
	}
	if hasAlpha && channels == 3 {
		channels = 4
	}
	return bitDepth, hasAlpha, channels
}

// MakeThumbnail creates a compact <= maxSide NRGBA thumbnail using area/box sampling.
func MakeThumbnail(src image.Image, maxSide int) *image.NRGBA {
	if src == nil || maxSide <= 0 {
		return nil
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return nil
	}
	dw, dh := sw, sh
	if sw > maxSide || sh > maxSide {
		if sw >= sh {
			dw = maxSide
			dh = max(sh*maxSide/sw, 1)
		} else {
			dh = maxSide
			dw = max(sw*maxSide/sh, 1)
		}
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		sy := b.Min.Y + (y*sh)/dh
		for x := 0; x < dw; x++ {
			sx := b.Min.X + (x*sw)/dw
			c := color.NRGBAModel.Convert(src.At(sx, sy)).(color.NRGBA)
			dst.SetNRGBA(x, y, c)
		}
	}
	return dst
}
