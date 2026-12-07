package decoder

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"io"

	"aicsiy/internal/radiance"

	"codeberg.org/rabenauge/picsetgo/formats/dds"
	"codeberg.org/rabenauge/picsetgo/formats/jpegxr"
	"codeberg.org/rabenauge/picsetgo/formats/krita"
	"codeberg.org/rabenauge/picsetgo/formats/qoi"
	"codeberg.org/rabenauge/picsetgo/formats/tga"
	"github.com/egoist/mygo/ui"
)

func init() {
	// L3 Professional Graphics & Game Texture Assets (pure-Go zero-CGo codecs)
	exrSource := func(ctx context.Context, _ string, data []byte) (image.Image, error) {
		return decodeEXRBytes(ctx, data)
	}
	Register(FormatEXR, func(ctx context.Context, path string, data []byte) (*Asset, error) {
		img, err := exrSource(ctx, path, data)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return AssetFromImage(path, FormatEXR, "OpenEXR", int64(len(data)), img), nil
	}, exrSource)
	registerPicset(FormatDDS, "DDS", dds.Decode)
	registerPicset(FormatTGA, "TGA", tga.Decode)
	Register(
		FormatICO,
		func(_ context.Context, path string, data []byte) (*Asset, error) {
			return decodeICOPage(path, data, int64(len(data)), 0)
		},
		func(_ context.Context, _ string, data []byte) (image.Image, error) {
			return decodeICOBytes(data)
		},
	)
	registerPicset(FormatQOI, "QOI", qoi.Decode)
	registerPicset(FormatKRA, "Krita", krita.Decode)
	Register(
		FormatJXR,
		func(_ context.Context, path string, data []byte) (*Asset, error) {
			if nativeRGBA, hasAlpha, channels, origW, origH := decodeFastNativeRGBACapped(data, FormatJXR); nativeRGBA != nil {
				colorProf := radiance.ApplyImageICC(nativeRGBA, data)
				overview, fullRaster, w, h, oversized := attachTiledDisplayRGBA(nativeRGBA, origW, origH)
				bmp := ui.NewBitmap(overview)
				asset := &Asset{
					Path:         path,
					Format:       FormatJXR,
					FormatLabel:  "JPEG XR",
					FileSize:     int64(len(data)),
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
				previewSrc := asset.PrepareDisplayLevels()
				asset.Preview = MakePreview(previewSrc, PreviewMaxSide)
				asset.Thumb = MakePreview(asset.Preview, 128)
				return asset, nil
			}
			img, err := jpegxr.Decode(bytes.NewReader(data))
			if err != nil {
				return nil, err
			}
			return assetFromImageColorManaged(path, FormatJXR, "JPEG XR", int64(len(data)), img, data, nil, 0, 0), nil
		},
		func(_ context.Context, _ string, data []byte) (image.Image, error) {
			if nativeNRGBA := decodeFastNativeNRGBA(data, FormatJXR); nativeNRGBA != nil {
				return nativeNRGBA, nil
			}
			return jpegxr.Decode(bytes.NewReader(data))
		},
	)
}

func registerPicset(f Format, label string, fn func(io.Reader) (image.Image, error)) {
	Register(
		f,
		func(_ context.Context, path string, data []byte) (*Asset, error) {
			img, err := fn(bytes.NewReader(data))
			if err != nil {
				return nil, err
			}
			return assetFromImageColorManaged(path, f, label, int64(len(data)), img, data, nil, 0, 0), nil
		},
		func(_ context.Context, _ string, data []byte) (image.Image, error) {
			return fn(bytes.NewReader(data))
		},
	)
}
