package cache

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func BenchmarkInspectorPalette(b *testing.B) {
	src := image.NewNRGBA(image.Rect(0, 0, 128, 96))
	for y := range 96 {
		for x := range 128 {
			src.SetNRGBA(x, y, color.NRGBA{uint8(x * 2), uint8(y * 2), uint8(x + y), 255})
		}
	}
	for b.Loop() {
		ExtractPalette(src, 5)
	}
}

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
	if h.Luma[10] < 0.8 || h.Luma[117] < 0.8 || h.Luma[64] > 0.05 {
		t.Fatalf("expected bimodal column peaks near bin 10 & 117 with empty midtone bin 64, got [10]=%.2f [64]=%.2f [117]=%.2f", h.Luma[10], h.Luma[64], h.Luma[117])
	}
}

func TestExtractPaletteDeterministicAndThumbStoreInvalidate(t *testing.T) {
	// 1. Equal-lightness buckets must sort deterministically across repeated ExtractPalette calls
	img := image.NewNRGBA(image.Rect(0, 0, 60, 20))
	cols := []color.NRGBA{
		{R: 220, G: 60, B: 60, A: 255},
		{R: 60, G: 220, B: 60, A: 255},
		{R: 60, G: 60, B: 220, A: 255},
	}
	for x := 0; x < 60; x++ {
		c := cols[x/20]
		for y := 0; y < 20; y++ {
			img.SetNRGBA(x, y, c)
		}
	}
	first := ExtractPalette(img, 3)
	for run := 0; run < 5; run++ {
		got := ExtractPalette(img, 3)
		if len(got) != len(first) {
			t.Fatalf("run %d len mismatch: got %d want %d", run, len(got), len(first))
		}
		for i := range first {
			if got[i] != first[i] {
				t.Fatalf("ExtractPalette nondeterministic at run %d[%d]: got %+v want %+v", run, i, got[i], first[i])
			}
		}
	}

	// 2. ThumbStore.Invalidate evicts cached entry so updated file re-decodes
	dir := t.TempDir()
	p := filepath.Join(dir, "thumb.png")
	writePNG := func(col color.NRGBA) {
		im := image.NewNRGBA(image.Rect(0, 0, 16, 16))
		for y := 0; y < 16; y++ {
			for x := 0; x < 16; x++ {
				im.SetNRGBA(x, y, col)
			}
		}
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, im); err != nil {
			t.Fatal(err)
		}
	}
	writePNG(color.NRGBA{R: 250, G: 10, B: 10, A: 255})
	ts := NewThumbStore(16, nil)
	waitBmp := func() {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if bmp := ts.Bitmap(p); bmp != nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for ThumbStore bitmap for %s", p)
	}
	waitBmp()
	writePNG(color.NRGBA{R: 10, G: 10, B: 250, A: 255})
	key := cachePathKey(p)
	invPath := p
	if runtime.GOOS == "windows" {
		invPath = strings.ToUpper(p)
	}
	ts.Invalidate(invPath)
	ts.mu.Lock()
	_, stillCached := ts.entries[key]
	ts.mu.Unlock()
	if stillCached {
		t.Fatalf("ThumbStore.Invalidate(%s) left stale entry in cache", invPath)
	}
	waitBmp()
	ts.mu.RLock()
	ent := ts.entries[key]
	ts.mu.RUnlock()
	redecoded := ts.Image(p)
	if ent == nil || ent.bmp == nil || redecoded == nil || redecoded.NRGBAAt(8, 8).B < 200 {
		t.Fatalf("expected re-decoded blue thumb after Invalidate, got ent=%+v img=%v", ent, redecoded)
	}
}

func TestHistogramUniformBinDistributionAndUV(t *testing.T) {
	// 1. Every bin 0..127 must receive exactly 2 of the 256 8-bit levels (zero +50% bin 0 / -50% bin 127 bias).
	var rCnt, gCnt, bCnt, lCnt [HistBins]float64
	for level := 0; level < 256; level++ {
		v := histU8ToF64[level]
		accumulateHist(&rCnt, &gCnt, &bCnt, &lCnt, v, v, v)
	}
	for bin := 0; bin < HistBins; bin++ {
		if rCnt[bin] != 2 || gCnt[bin] != 2 || bCnt[bin] != 2 || lCnt[bin] != 2 {
			t.Fatalf("bin %d count mismatch: R=%v G=%v B=%v L=%v (want exact 2 per bin)", bin, rCnt[bin], gCnt[bin], bCnt[bin], lCnt[bin])
		}
	}

	// Verify end-to-end ComputeHistogram symmetry on uniform 0..255 gradient image (no step subsampling: 64x4 = 256 px).
	grad := image.NewNRGBA(image.Rect(0, 0, 64, 4))
	for i := 0; i < 256; i++ {
		v := uint8(i)
		grad.SetNRGBA(i%64, i/64, color.NRGBA{R: v, G: v, B: v, A: 255})
	}
	h := ComputeHistogram(grad)
	if !h.Valid {
		t.Fatal("expected valid histogram on uniform gradient")
	}
	if h.Luma[0] != h.Luma[HistBins-1] {
		t.Fatalf("expected exact bin symmetry Luma[0]==Luma[127], got [0]=%.6f [127]=%.6f", h.Luma[0], h.Luma[HistBins-1])
	}

	// 2. ComputeTransformedHistogramUV must pass exact pixel-center (u,v) even when top half is transparent.
	halfTrans := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := 16; y < 32; y++ {
		for x := 0; x < 32; x++ {
			halfTrans.SetNRGBA(x, y, color.NRGBA{R: 200, G: 200, B: 200, A: 255})
		}
	}
	uvCount := 0
	hUV := ComputeTransformedHistogramUV(halfTrans, func(u, v, r, g, b float64) (float64, float64, float64) {
		uvCount++
		if u <= 0 || u >= 1 {
			t.Errorf("out-of-range u=%v", u)
		}
		if v < 0.5 || v >= 1 {
			t.Errorf("drifted v=%v for opaque pixel in bottom half [0.5, 1.0)", v)
		}
		return r, g, b
	})
	if !hUV.Valid || uvCount != 32*16 {
		t.Fatalf("expected 512 opaque UV samples, got valid=%v count=%d", hUV.Valid, uvCount)
	}
}
