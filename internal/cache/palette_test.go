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

func TestHistogram128BinsAndTonalTelemetry(t *testing.T) {
	if HistBins != 128 {
		t.Fatalf("expected HistBins == 128, got %d", HistBins)
	}
	// Construct a 128x64 image: left half dark shadows (RGB=20), right half bright highlights (RGB=235)
	img := image.NewNRGBA(image.Rect(0, 0, 128, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 128; x++ {
			if x < 64 {
				img.SetNRGBA(x, y, color.NRGBA{R: 20, G: 20, B: 20, A: 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 235, G: 235, B: 235, A: 255})
			}
		}
	}
	h := ComputeHistogram(img)
	if !h.Valid {
		t.Fatalf("expected Valid histogram")
	}
	if h.MeanLuma < 45 || h.MeanLuma > 55 {
		t.Fatalf("expected MeanLuma ~50%%, got %.1f%%", h.MeanLuma)
	}
	if h.ShadowsPct < 45 || h.ShadowsPct > 55 {
		t.Fatalf("expected ShadowsPct ~50%%, got %.1f%%", h.ShadowsPct)
	}
	if h.HighlightsPct < 45 || h.HighlightsPct > 55 {
		t.Fatalf("expected HighlightsPct ~50%%, got %.1f%%", h.HighlightsPct)
	}
	if h.Luma[9] < 0.8 || h.Luma[117] < 0.8 || h.Luma[64] > 0.05 {
		t.Fatalf("expected bimodal column peaks near bin 9 & 117 with empty midtone bin 64, got [9]=%.2f [64]=%.2f [117]=%.2f", h.Luma[9], h.Luma[64], h.Luma[117])
	}
}
