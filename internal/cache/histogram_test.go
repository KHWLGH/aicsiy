package cache

import (
	"image"
	"image/color"
	"math"
	"testing"
)

func TestHistogramHoverLevelQueryAndRGBParade(t *testing.T) {
	// Left half pure red (255,0,0), right half pure blue (0,0,255).
	img := image.NewNRGBA(image.Rect(0, 0, 64, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 64; x++ {
			if x < 32 {
				img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 0, G: 0, B: 255, A: 255})
			}
		}
	}

	h := ComputeHistogram(img)
	if !h.Valid || h.Samples == 0 {
		t.Fatalf("expected valid histogram with samples, got valid=%v samples=%d", h.Valid, h.Samples)
	}

	// Sum of LumaPct across all 128 bins must equal 100%.
	var totalLumaPct float64
	for _, pct := range h.LumaPct {
		totalLumaPct += float64(pct)
	}
	if math.Abs(totalLumaPct-100.0) > 0.05 {
		t.Fatalf("sum(LumaPct) = %.3f, want 100.0", totalLumaPct)
	}

	// QueryLevel at 255 -> 50% Red, 50% Blue, 0% Green, cumulative Luma 100%.
	top := h.QueryLevel(255)
	if math.Abs(float64(top.RPct)-50.0) > 1.0 || math.Abs(float64(top.BPct)-50.0) > 1.0 || top.GPct > 0.01 {
		t.Fatalf("QueryLevel(255) RGB pcts mismatch: %+v", top)
	}
	if math.Abs(float64(top.CumLumaPct)-100.0) > 0.1 {
		t.Fatalf("QueryLevel(255) CumLumaPct = %.2f, want 100.0", top.CumLumaPct)
	}
	// Clamping out-of-range gray levels.
	if h.QueryLevel(-10).Level != 0 || h.QueryLevel(999).Level != 255 {
		t.Fatalf("QueryLevel failed to clamp input levels")
	}
	// LevelPct matches QueryLevel.LumaPct.
	// Red luma ~0.2126 -> ~54/255, Blue luma ~0.0722 -> ~18/255.
	if got := h.LevelPct(54); math.Abs(float64(got)-50.0) > 1.0 {
		t.Fatalf("LevelPct(54) for half-red image = %.2f%%, want ~50%%", got)
	}
	if got := h.LevelPct(18); math.Abs(float64(got)-50.0) > 1.0 {
		t.Fatalf("LevelPct(18) for half-blue image = %.2f%%, want ~50%%", got)
	}

	// RGB Parade: left columns should have high Red at top bin and 0 Blue; right columns vice versa.
	parade := ComputeRGBParade(img, 32, 32)
	if !parade.Valid || parade.Cols != 32 || parade.Bins != 32 {
		t.Fatalf("ComputeRGBParade invalid: %+v", parade)
	}
	lr, lg, lb := parade.At(4, 31)
	if lr < 0.9 || lg > 0.01 || lb > 0.01 {
		t.Fatalf("parade left-top expected high Red only, got (%.2f, %.2f, %.2f)", lr, lg, lb)
	}
	rr, rg, rb := parade.At(27, 31)
	if rr > 0.01 || rg > 0.01 || rb < 0.9 {
		t.Fatalf("parade right-top expected high Blue only, got (%.2f, %.2f, %.2f)", rr, rg, rb)
	}
	if r, g, b := parade.At(-1, 0); r != 0 || g != 0 || b != 0 {
		t.Fatalf("parade out-of-bounds should return 0,0,0")
	}
}
