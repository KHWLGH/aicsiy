package radiance

import (
	"math"
	"testing"
)

func TestConvertChromaticitiesParallelParity(t *testing.T) {
	// >65536 pixels ensures the parallel worker path executes.
	const w, h = 512, 256
	im := New(w, h)
	for i := range im.R {
		im.R[i] = float32(i%257) / 255.0
		im.G[i] = float32((i*3)%251) / 255.0
		im.B[i] = float32((i*7)%241) / 255.0
	}
	// ACES AP0 primaries with D60 white point (exercises Bradford chromatic adaptation).
	ap0 := [8]float64{0.7347, 0.2653, 0.0, 1.0, 0.0001, -0.0770, 0.32168, 0.33767}

	// Compare parallel large image against single-pixel reference transform.
	ref := New(1, 1)
	refSamples := []int{0, 1, 65535, 65536, w*h/2 + 13, w*h - 1}
	origR := make([]float32, len(refSamples))
	origG := make([]float32, len(refSamples))
	origB := make([]float32, len(refSamples))
	for j, idx := range refSamples {
		origR[j], origG[j], origB[j] = im.R[idx], im.G[idx], im.B[idx]
	}

	if !im.ConvertChromaticities(ap0) {
		t.Fatal("ConvertChromaticities failed on valid ACES AP0 primaries")
	}

	for j, idx := range refSamples {
		ref.R[0], ref.G[0], ref.B[0] = origR[j], origG[j], origB[j]
		if !ref.ConvertChromaticities(ap0) {
			t.Fatal("single-pixel ConvertChromaticities failed")
		}
		if math.Abs(float64(im.R[idx]-ref.R[0])) > 1e-6 ||
			math.Abs(float64(im.G[idx]-ref.G[0])) > 1e-6 ||
			math.Abs(float64(im.B[idx]-ref.B[0])) > 1e-6 {
			t.Fatalf("pixel %d mismatch: parallel=(%v,%v,%v) serial=(%v,%v,%v)",
				idx, im.R[idx], im.G[idx], im.B[idx], ref.R[0], ref.G[0], ref.B[0])
		}
	}
}
