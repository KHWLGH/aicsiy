//go:build linux

package platform

import (
	"context"
	"errors"
	"image"
)

// OCRAvailable reports whether Tesseract OCR is installed on this Linux system.
func OCRAvailable() bool {
	_, ok := tesseractAvailable()
	return ok
}

// RecognizeImage runs Tesseract OCR on img, auto-selecting installed language packs
// (preferring chi_sim+eng, chi_tra+eng, or eng) and honoring ctx cancellation.
func RecognizeImage(ctx context.Context, img image.Image) (OCRResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return OCRResult{}, err
	}
	if img == nil {
		return OCRResult{}, errors.New("OCR input image is nil")
	}
	return recognizeImageTesseract(ctx, img)
}
