//go:build !windows

package decoder

import (
	"bytes"
	"context"
	"image"

	"codeberg.org/rabenauge/picsetgo/formats/jpegxr"
)

func decodeJXRAsset(_ context.Context, path string, data []byte) (*Asset, error) {
	img, err := jpegxr.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return assetFromImageColorManaged(path, FormatJXR, "JPEG XR", int64(len(data)), img, data, nil, 0, 0), nil
}

func decodeJXRSource(_ context.Context, _ string, data []byte) (image.Image, error) {
	return jpegxr.Decode(bytes.NewReader(data))
}
