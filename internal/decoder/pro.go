package decoder

import (
	"context"
	"image"

	"codeberg.org/rabenauge/picsetgo"
	"codeberg.org/rabenauge/picsetgo/formats/dds"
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
	registerPicsetBytes(FormatDDS, "DDS", func(data []byte) (*picsetgo.Image, error) { return dds.Decoder{}.Decode(data) })
	registerPicsetBytes(FormatTGA, "TGA", func(data []byte) (*picsetgo.Image, error) { return tga.Decoder{}.Decode(data) })
	Register(
		FormatICO,
		func(_ context.Context, path string, data []byte) (*Asset, error) {
			return decodeICOPage(path, data, int64(len(data)), 0)
		},
		func(_ context.Context, _ string, data []byte) (image.Image, error) {
			return decodeICOBytes(data)
		},
	)
	registerPicsetBytes(FormatQOI, "QOI", func(data []byte) (*picsetgo.Image, error) { return qoi.Decoder{}.Decode(data) })
	registerPicsetBytes(FormatKRA, "Krita", func(data []byte) (*picsetgo.Image, error) { return krita.Decoder{}.Decode(data) })
	Register(FormatJXR, decodeJXRAsset, decodeJXRSource)
}

func unwrapPicsetImage(img image.Image) image.Image {
	if pi, ok := img.(*picsetgo.Image); ok && pi != nil && pi.Image != nil {
		return pi.Image
	}
	return img
}

func registerPicsetBytes(f Format, label string, fn func([]byte) (*picsetgo.Image, error)) {
	Register(
		f,
		func(_ context.Context, path string, data []byte) (*Asset, error) {
			pi, err := fn(data)
			if err != nil {
				return nil, err
			}
			return assetFromOwnedImageColorManaged(path, f, label, int64(len(data)), unwrapPicsetImage(pi), data, nil, 0, 0), nil
		},
		func(_ context.Context, _ string, data []byte) (image.Image, error) {
			pi, err := fn(data)
			if err != nil {
				return nil, err
			}
			return unwrapPicsetImage(pi), nil
		},
	)
}
