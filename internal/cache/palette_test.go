package cache

import (
	"image"
	"image/color"
	"testing"
)

func TestExtractPaletteFiveDistinctColors(t *testing.T) {
	// Create a 100x50 image with 5 clean vertical color bands echoing Blueprint Fig. 1.
	bands := []color.NRGBA{
		{R: 0x0B, G: 0x0E, B: 0x14, A: 255},
		{R: 0x1E, G: 0x29, B: 0x3B, A: 255},
		{R: 0x38, G: 0xBD, B: 0xF8, A: 255},
		{R: 0xFB, G: 0xBF, B: 0x24, A: 255},
		{R: 0xFF, G: 0xFF, B: 0xFF, A: 255},
	}
	img := image.NewNRGBA(image.Rect(0, 0, 100, 50))
	for x := 0; x < 100; x++ {
		c := bands[x/20]
		for y := 0; y < 50; y++ {
			img.SetNRGBA(x, y, c)
		}
	}

	swatches := ExtractPalette(img, 5)
	if len(swatches) != 5 {
		t.Fatalf("ExtractPalette returned %d swatches, want 5: %+v", len(swatches), swatches)
	}
	// Verify ascending perceptual lightness ordering
	for i := 1; i < len(swatches); i++ {
		if swatches[i].L < swatches[i-1].L-0.01 {
			t.Errorf("Swatches not sorted dark->light: %+v", swatches)
		}
	}
	if swatches[0].Hex != "#0B0E14" {
		t.Errorf("Darkest swatch = %s, want #0B0E14", swatches[0].Hex)
	}
	if swatches[4].Hex != "#FFFFFF" {
		t.Errorf("Brightest swatch = %s, want #FFFFFF", swatches[4].Hex)
	}
}

func TestFormatHelpers(t *testing.T) {
	if got := FormatAperture(1.8); got != "f/1.8" {
		t.Errorf("FormatAperture(1.8) = %s, want f/1.8", got)
	}
	if got := FormatAperture(8.0); got != "f/8" {
		t.Errorf("FormatAperture(8.0) = %s, want f/8", got)
	}
	if got := FormatAspectRatio(3840, 2160); got != "16:9" {
		t.Errorf("FormatAspectRatio(3840,2160) = %s, want 16:9", got)
	}
	if got := FormatAspectRatio(1080, 1080); got != "1:1" {
		t.Errorf("FormatAspectRatio(1080,1080) = %s, want 1:1", got)
	}
}
