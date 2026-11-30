package editor

import (
	"image"
	"image/color"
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

func TestTintVibranceVignetteAspectSwapAndTextStyles(t *testing.T) {
	// 1. Tint & Vibrance & Vignette math
	recTint := NewRecipe()
	recTint.Tint = +30
	rT, gT, bT := EvalGradeSRGB(0.5, 0.5, 0.5, recTint)
	if !(rT > gT && bT > gT) {
		t.Fatalf("Positive magenta tint should boost R/B over G: (%v,%v,%v)", rT, gT, bT)
	}

	recVib := NewRecipe()
	recVib.Vibrance = +40
	rV, gV, bV := EvalGradeSRGB(0.60, 0.50, 0.48, recVib)
	if !((rV - bV) > (0.60 - 0.48)) {
		t.Fatalf("Positive vibrance should increase chroma of muted tones: (%v,%v,%v)", rV, gV, bV)
	}

	vrCenter, _, _ := ApplyVignetteSRGB(0.6, 0.6, 0.6, 0.5, 0.5, -40)
	vrCorner, _, _ := ApplyVignetteSRGB(0.6, 0.6, 0.6, 0.0, 0.0, -40)
	if !(vrCorner < vrCenter-0.1) {
		t.Fatalf("Negative vignette should darken corners relative to center: center=%v corner=%v", vrCenter, vrCorner)
	}

	// 2. Aspect SwapOrientation
	if Aspect16x9.SwapOrientation() != Aspect9x16 || Aspect4x3.SwapOrientation() != Aspect3x4 || Aspect3x2.SwapOrientation() != Aspect2x3 {
		t.Fatalf("AspectPreset.SwapOrientation failed")
	}

	// 3. AnnotationStack layer ops + all 4 TextStyle & ShapeFill rasterization
	var stack AnnotationStack
	stack.Push(Annotation{
		Kind: AnnotateRect, X0: 0.1, Y0: 0.1, X1: 0.4, Y1: 0.3,
		Color: color.NRGBA{R: 56, G: 189, B: 248, A: 255}, Width: 0.008, FillMode: ShapeFillSoft, Opacity: 0.85,
	})
	for i, st := range []TextStyle{TextStyleBadge, TextStyleSolid, TextStyleOutline, TextStyleHighlight} {
		stack.Push(Annotation{
			Kind: AnnotateText, X0: 0.15, Y0: 0.2 + float64(i)*0.16,
			Color: color.NRGBA{R: 248, G: 113, B: 113, A: 255}, Text: "Style Test 中文",
			TextStyle: st, TextFont: TextFont(i % 3), TextScale: 0.04, Bold: i%2 == 0, Italic: i%2 == 1,
		})
	}
	if ni := stack.DuplicateAt(1); ni != len(stack.Items)-1 {
		t.Fatalf("expected DuplicateAt to append item, got idx=%d len=%d", ni, len(stack.Items))
	}
	if ni := stack.SendToBack(len(stack.Items) - 1); ni != 0 {
		t.Fatalf("expected SendToBack -> 0, got %d", ni)
	}
	if ni := stack.BringToFront(0); ni != len(stack.Items)-1 {
		t.Fatalf("expected BringToFront -> %d, got %d", len(stack.Items)-1, ni)
	}

	src := image.NewNRGBA(image.Rect(0, 0, 400, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 400; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 30, G: 40, B: 60, A: 255})
		}
	}
	rec := NewRecipe()
	rec.Vignette = -25
	out := RenderEdited(src, rec, 0, stack.Items)
	if out.Bounds().Dx() != 400 || out.Bounds().Dy() != 300 {
		t.Fatalf("unexpected exported bounds %v", out.Bounds())
	}
	changed := 0
	for y := 0; y < 300; y += 2 {
		for x := 0; x < 400; x += 2 {
			c := out.NRGBAAt(x, y)
			if c.R != 30 || c.G != 40 || c.B != 60 {
				changed++
			}
		}
	}
	if changed < 200 {
		t.Fatalf("expected styled text/shapes & vignette to visibly rasterize onto export, changed=%d", changed)
	}
}
