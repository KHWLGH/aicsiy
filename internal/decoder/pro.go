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
	"codeberg.org/rabenauge/picsetgo/formats/openexr"
	"codeberg.org/rabenauge/picsetgo/formats/qoi"
	"codeberg.org/rabenauge/picsetgo/formats/tga"
)

func init() {
	// L3 Professional Graphics & Game Texture Assets (selective pure-Go subpackages)
	registerPicset(FormatEXR, "OpenEXR", openexr.Decode)
	registerPicset(FormatDDS, "DDS", dds.Decode)
	registerPicset(FormatTGA, "TGA", tga.Decode)
	registerPicset(FormatICO, "ICO", ico.Decode)
	registerPicset(FormatQOI, "QOI", qoi.Decode)
	registerPicset(FormatKRA, "Krita", krita.Decode)
	registerPicset(FormatJXR, "JPEG XR", jpegxr.Decode)
}

func registerPicset(f Format, label string, fn func(io.Reader) (image.Image, error)) {
	Register(
		f,
		func(_ context.Context, path string, data []byte) (*Asset, error) {
			img, err := fn(bytes.NewReader(data))
			if err != nil {
				return nil, err
			}
			return AssetFromImage(path, f, label, int64(len(data)), img), nil
		},
		func(_ context.Context, _ string, data []byte) (image.Image, error) {
			return fn(bytes.NewReader(data))
		},
	)
}
