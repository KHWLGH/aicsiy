package decoder

import (
	"bytes"
	"context"
	"image"
	"io"

	"codeberg.org/rabenauge/picsetgo/formats/dds"
	"codeberg.org/rabenauge/picsetgo/formats/ico"
	"codeberg.org/rabenauge/picsetgo/formats/jpegxr"
	"codeberg.org/rabenauge/picsetgo/formats/krita"
	"codeberg.org/rabenauge/picsetgo/formats/qoi"
	"codeberg.org/rabenauge/picsetgo/formats/tga"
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
			return ico.Decode(bytes.NewReader(data))
		},
	)
	registerPicset(FormatQOI, "QOI", qoi.Decode)
	registerPicset(FormatKRA, "Krita", krita.Decode)
	Register(
		FormatJXR,
		func(_ context.Context, path string, data []byte) (*Asset, error) {
			if nativeRGBA, hasAlpha, channels := decodeFastNativeRGBA(data, FormatJXR); nativeRGBA != nil {
				asset := AssetFromImage(path, FormatJXR, "JPEG XR", int64(len(data)), nativeRGBA)
				asset.HasAlpha = hasAlpha
				asset.Channels = channels
				applyAssetICC(asset, data)
				return asset, nil
			}
			img, err := jpegxr.Decode(bytes.NewReader(data))
			if err != nil {
				return nil, err
			}
			asset := AssetFromImage(path, FormatJXR, "JPEG XR", int64(len(data)), img)
			applyAssetICC(asset, data)
			return asset, nil
		},
		func(_ context.Context, _ string, data []byte) (image.Image, error) {
			if nativeRGBA, _, _ := decodeFastNativeRGBA(data, FormatJXR); nativeRGBA != nil {
				return nativeRGBA, nil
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
			asset := AssetFromImage(path, f, label, int64(len(data)), img)
			applyAssetICC(asset, data)
			return asset, nil
		},
		func(_ context.Context, _ string, data []byte) (image.Image, error) {
			return fn(bytes.NewReader(data))
		},
	)
}
