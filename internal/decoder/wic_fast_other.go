//go:build !windows

package decoder

import "image"

func decodeFastNativeRGBA(_ []byte, _ Format) (*image.RGBA, bool, int) {
	return nil, false, 0
}

func decodeFastNativeRGBACapped(_ []byte, _ Format) (*image.RGBA, bool, int, int, int) {
	return nil, false, 0, 0, 0
}

func decodeFastNativePageRGBA(_ []byte, _ int) (*image.RGBA, bool, int, int, int, int) {
	return nil, false, 0, 0, 0, 0
}

func decodeFastNativePageNRGBA(_ []byte, _ int) *image.NRGBA {
	return nil
}

func decodeFastNativePageCMYK(_ []byte, _ int) (*image.CMYK, int) {
	return nil, 0
}

func decodeFastNativeNRGBA(_ []byte, _ Format) *image.NRGBA {
	return nil
}

func decodeThumbFastNative(_ []byte, _ Format, _, _ int) *image.NRGBA {
	return nil
}
