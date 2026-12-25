//go:build !windows

package platform

import "image"

func renderOCRTestTextImage(_ []string) *image.NRGBA {
	return image.NewNRGBA(image.Rect(0, 0, 64, 64))
}
