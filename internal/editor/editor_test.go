package editor

import (
	"math"
	"testing"
)

func TestSnapStraightenMagneticZero(t *testing.T) {
	if got := SnapStraighten(0.25); got != 0 {
		t.Errorf("SnapStraighten(0.25) = %v, want 0 (magnetic snap)", got)
	}
	if got := SnapStraighten(-0.29); got != 0 {
		t.Errorf("SnapStraighten(-0.29) = %v, want 0 (magnetic snap)", got)
	}
	if got := SnapStraighten(3.44); got != 3.4 {
		t.Errorf("SnapStraighten(3.44) = %v, want 3.4", got)
	}
	if got := SnapStraighten(22.0); got != 15.0 {
		t.Errorf("SnapStraighten(22.0) = %v, want 15.0 clamp", got)
	}
}

func TestStraightenZoomNoBlackCorners(t *testing.T) {
	// Verify all 4 corners of rotated unit aspect box remain inside [-aspect/2..aspect/2] x [-0.5..0.5]
	aspect := 16.0 / 9.0
	angle := 10.0
	k := StraightenZoom(angle, aspect)
	if k <= 1.0 {
		t.Fatalf("Expected zoom > 1.0 for 10 deg straighten, got %v", k)
	}
	rad := angle * math.Pi / 180.0
	cs, sn := math.Cos(rad), math.Sin(rad)
	corners := [][2]float64{{-aspect / 2, -0.5}, {aspect / 2, -0.5}, {-aspect / 2, 0.5}, {aspect / 2, 0.5}}
	for _, pt := range corners {
		dx := pt[0] / k
		dy := pt[1] / k
		rx := dx*cs - dy*sn
		ry := dx*sn + dy*cs
		if math.Abs(rx) > aspect/2+1e-6 || math.Abs(ry) > 0.5+1e-6 {
			t.Fatalf("Corner %v escaped source bounds after AutoZoom=%v -> (%v,%v)", pt, k, rx, ry)
		}
	}
}

func TestFitCropToAspect(t *testing.T) {
	// 16:9 image cropped to 1:1 should leave centered square
	c := FitCropToAspect(1600, 900, 1.0)
	if math.Abs(c.Top) > 1e-6 || math.Abs(c.Bottom-1.0) > 1e-6 {
		t.Fatalf("Expected full height for 1:1 inside 16:9, got %+v", c)
	}
	gotRatio := (c.Width() * 1600) / (c.Height() * 900)
	if math.Abs(gotRatio-1.0) > 0.001 {
		t.Fatalf("Cropped pixel ratio = %v, want 1.0", gotRatio)
	}
}

func TestEvalPixelSRGBIdentityAndExposure(t *testing.T) {
	r, g, b := EvalPixelSRGB(0.5, 0.25, 0.75, 0, 0, 0)
	if math.Abs(r-0.5) > 1e-4 || math.Abs(g-0.25) > 1e-4 || math.Abs(b-0.75) > 1e-4 {
		t.Fatalf("Identity grading drifted: (%v,%v,%v)", r, g, b)
	}
	r2, _, _ := EvalPixelSRGB(0.4, 0.4, 0.4, +1.0, 0, 0)
	if !(r2 > 0.5) {
		t.Fatalf("+1 EV should brighten midtone 0.4 -> %v", r2)
	}
	rWarm, _, bWarm := EvalPixelSRGB(0.5, 0.5, 0.5, 0, 0, +25)
	if !(rWarm > bWarm) {
		t.Fatalf("Positive warmth should boost red over blue: r=%v b=%v", rWarm, bWarm)
	}
}
