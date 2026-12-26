//go:build !windows && !darwin && !linux

package platform

import (
	"context"
	"errors"
	"image"
)

// ErrOCRUnsupported is returned when native OS OCR is unavailable on the current platform.
var ErrOCRUnsupported = errors.New("native OCR is not supported on this platform")

// ErrOCRNoLanguage is returned when no OCR language pack is installed.
var ErrOCRNoLanguage = errors.New("no OCR language pack installed")

// OCRResult holds recognized text and line structure returned by OS OCR.
type OCRResult struct {
	Text     string
	Lines    []string
	Language string
}

// OCRAvailable reports whether native OS OCR is available on this machine.
func OCRAvailable() bool {
	return false
}

// RecognizeImage performs native OS OCR on img. Unsupported builds return ErrOCRUnsupported gracefully.
func RecognizeImage(_ context.Context, _ image.Image) (OCRResult, error) {
	return OCRResult{}, ErrOCRUnsupported
}

// RecognizeText extracts plain text from img via native OS OCR.
func RecognizeText(ctx context.Context, img image.Image) (string, error) {
	res, err := RecognizeImage(ctx, img)
	if err != nil {
		return "", err
	}
	return res.Text, nil
}
