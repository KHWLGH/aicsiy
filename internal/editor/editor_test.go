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
	if got := SnapStraighten(22.0); got != 22.0 {
		t.Errorf("SnapStraighten(22.0) = %v, want 22.0", got)
	}
	if got := SnapStraighten(52.0); got != 45.0 {
		t.Errorf("SnapStraighten(52.0) = %v, want 45.0 clamp", got)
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

func TestAnnotationStackReorderAndUndoRedo(t *testing.T) {
	var st AnnotationStack
	st.Push(Annotation{Kind: AnnotateRect, Text: "A"})
	st.Push(Annotation{Kind: AnnotateArrow, Text: "B"})
	st.Push(Annotation{Kind: AnnotateText, Text: "C"})

	order := func() string {
		s := ""
		for _, it := range st.Items {
			s += it.Text
		}
		return s
	}

	if got := st.MoveUp(0); got != 1 || order() != "BAC" {
		t.Fatalf("MoveUp(0) => idx=%d order=%s, want 1 BAC", got, order())
	}
	if got := st.MoveUp(2); got != 2 || order() != "BAC" {
		t.Fatalf("MoveUp(top) should be no-op, got idx=%d order=%s", got, order())
	}
	if got := st.MoveDown(2); got != 1 || order() != "BCA" {
		t.Fatalf("MoveDown(2) => idx=%d order=%s, want 1 BCA", got, order())
	}
	if got := st.MoveTo(2, 0); got != 0 || order() != "ABC" {
		t.Fatalf("MoveTo(2,0) => idx=%d order=%s, want 0 ABC", got, order())
	}
	if !st.Undo() || order() != "BCA" {
		t.Fatalf("Undo MoveTo failed, order=%s", order())
	}
	if !st.Redo() || order() != "ABC" {
		t.Fatalf("Redo MoveTo failed, order=%s", order())
	}
}

func TestPlainTextStyleAndMultiShapeModeMosaicZOrder(t *testing.T) {
	// 1. Plain text style renders pure glyphs with zero background fill
	plainBg := image.NewNRGBA(image.Rect(0, 0, 240, 120))
	for i := 0; i < len(plainBg.Pix); i += 4 {
		plainBg.Pix[i+0], plainBg.Pix[i+1], plainBg.Pix[i+2], plainBg.Pix[i+3] = 20, 30, 40, 255
	}
	RasterizeAnnotations(plainBg, FullCrop(), []Annotation{
		{
			Kind:      AnnotateText,
			X0:        0.15,
			Y0:        0.25,
			Color:     color.NRGBA{R: 255, G: 220, B: 80, A: 255},
			Text:      "PLAIN",
			TextStyle: TextStylePlain,
			TextScale: 0.16,
		},
	})
	glyphPixels := 0
	for y := 0; y < 120; y++ {
		for x := 0; x < 240; x++ {
			c := plainBg.NRGBAAt(x, y)
			if c.R > 120 && c.G > 100 {
				glyphPixels++
			}
		}
	}
	if glyphPixels < 30 {
		t.Fatalf("expected TextStylePlain to render visible glyphs, got %d pixels", glyphPixels)
	}
	// Verify corner of plain text bounding region has NO dark card fill (remains exact background 20,30,40)
	if c := plainBg.NRGBAAt(2, 2); c.R != 20 || c.G != 30 || c.B != 40 {
		t.Fatalf("expected background outside plain text untouched, got %+v", c)
	}

	// 2. Build a crisp 200x200 checkerboard source image for 3 shapes x 3 mosaic modes
	makeChecker := func() *image.NRGBA {
		img := image.NewNRGBA(image.Rect(0, 0, 200, 200))
		for y := 0; y < 200; y++ {
			for x := 0; x < 200; x++ {
				if ((x/4)+(y/4))%2 == 0 {
					img.SetNRGBA(x, y, color.NRGBA{R: 240, G: 60, B: 60, A: 255})
				} else {
					img.SetNRGBA(x, y, color.NRGBA{R: 30, G: 80, B: 230, A: 255})
				}
			}
		}
		return img
	}

	baseImg := makeChecker()
	results := make(map[MosaicMode]*image.NRGBA)
	for _, mode := range []MosaicMode{MosaicPixelate, MosaicBlur, MosaicCrystal} {
		// Ellipse centered at [0.20..0.80] x [0.20..0.80]
		dst := makeChecker()
		ApplyMosaicAnnotation(dst, FullCrop(), Annotation{
			Kind:        AnnotateMosaic,
			X0:          0.20,
			Y0:          0.20,
			X1:          0.80,
			Y1:          0.80,
			Width:       0.012,
			MosaicShape: MosaicShapeEllipse,
			MosaicMode:  mode,
		})
		results[mode] = dst
		// Corner of ellipse's bounding box (42, 42) is outside the ellipse and MUST remain untouched!
		if got, want := dst.NRGBAAt(42, 42), baseImg.NRGBAAt(42, 42); got != want {
			t.Fatalf("mode %d ellipse leaked outside perimeter at (42,42): got %+v want %+v", mode, got, want)
		}
		// Center of ellipse must change from the raw 4px checkerboard
		diffCenter := 0
		for y := 70; y < 130; y++ {
			for x := 70; x < 130; x++ {
				if dst.NRGBAAt(x, y) != baseImg.NRGBAAt(x, y) {
					diffCenter++
				}
			}
		}
		if diffCenter < 500 {
			t.Fatalf("mode %d ellipse barely modified center pixels (%d)", mode, diffCenter)
		}
	}

	// Verify Pixelate, Blur, and Crystal produce distinct pixel outputs from each other
	diffImgs := func(a, b *image.NRGBA) int {
		d := 0
		for y := 60; y < 140; y++ {
			for x := 60; x < 140; x++ {
				ca, cb := a.NRGBAAt(x, y), b.NRGBAAt(x, y)
				if absInt(int(ca.R)-int(cb.R))+absInt(int(ca.G)-int(cb.G))+absInt(int(ca.B)-int(cb.B)) > 6 {
					d++
				}
			}
		}
		return d
	}
	if d := diffImgs(results[MosaicPixelate], results[MosaicBlur]); d < 100 {
		t.Fatalf("expected Pixelate and Blur outputs to differ visibly, diff=%d", d)
	}
	if d := diffImgs(results[MosaicPixelate], results[MosaicCrystal]); d < 100 {
		t.Fatalf("expected Pixelate and Crystal outputs to differ visibly, diff=%d", d)
	}
	if d := diffImgs(results[MosaicBlur], results[MosaicCrystal]); d < 100 {
		t.Fatalf("expected Blur and Crystal outputs to differ visibly, diff=%d", d)
	}

	// 3. Brush mosaic modifies pixels along stroke path and leaves distant pixels untouched
	brushDst := makeChecker()
	ApplyMosaicAnnotation(brushDst, FullCrop(), Annotation{
		Kind:        AnnotateMosaic,
		Width:       0.012,
		MosaicShape: MosaicShapeBrush,
		MosaicMode:  MosaicCrystal,
		Points:      [][2]float64{{0.25, 0.50}, {0.75, 0.50}},
	})
	if got, want := brushDst.NRGBAAt(10, 10), baseImg.NRGBAAt(10, 10); got != want {
		t.Fatalf("brush mosaic modified distant pixel (10,10): got %+v want %+v", got, want)
	}
	brushChanged := 0
	for x := 55; x < 145; x++ {
		if brushDst.NRGBAAt(x, 100) != baseImg.NRGBAAt(x, 100) {
			brushChanged++
		}
	}
	if brushChanged < 40 {
		t.Fatalf("expected brush mosaic to transform pixels along stroke, changed=%d", brushChanged)
	}

	// 4. True Z-Order: z=0 red rect (under mosaic) gets mosaiced, z=2 green rect (above mosaic) stays pure green!
	zDst := image.NewNRGBA(image.Rect(0, 0, 200, 200))
	for i := 0; i < len(zDst.Pix); i += 4 {
		zDst.Pix[i+0], zDst.Pix[i+1], zDst.Pix[i+2], zDst.Pix[i+3] = 10, 10, 10, 255
	}
	RasterizeAnnotations(zDst, FullCrop(), []Annotation{
		{
			Kind:     AnnotateRect,
			X0:       0.10,
			Y0:       0.10,
			X1:       0.50,
			Y1:       0.50,
			Color:    color.NRGBA{R: 240, G: 20, B: 20, A: 255},
			Width:    0.008,
			FillMode: ShapeFillSolid,
		},
		{
			Kind:        AnnotateMosaic,
			X0:          0.05,
			Y0:          0.05,
			X1:          0.95,
			Y1:          0.95,
			Width:       0.013,
			MosaicShape: MosaicShapeRect,
			MosaicMode:  MosaicBlur,
		},
		{
			Kind:     AnnotateRect,
			X0:       0.55,
			Y0:       0.55,
			X1:       0.85,
			Y1:       0.85,
			Color:    color.NRGBA{R: 20, G: 235, B: 60, A: 255},
			Width:    0.008,
			FillMode: ShapeFillSolid,
		},
	})
	// Above-mosaic green rect center (140, 140) stays crisp unblurred green
	topCol := zDst.NRGBAAt(140, 140)
	if topCol.G < 220 || topCol.R > 40 {
		t.Fatalf("expected z=2 green rect above mosaic to stay crisp green, got %+v", topCol)
	}
	// Under-mosaic red rect edge (101, 60) outside rect gets blurred red halo from z=1 blur mosaic!
	edgeCol := zDst.NRGBAAt(102, 60)
	if edgeCol.R <= 25 {
		t.Fatalf("expected z=1 blur mosaic to blur z=0 red rect across its boundary, got %+v", edgeCol)
	}
}

func TestIsotropicStrokeSplitAndTwoStageMosaicErase(t *testing.T) {
	// 1. Wide 2:1 image (scaleX=2.0, scaleY=1.0): circular radius=0.05 cuts +-0.025 in X (not +-0.05)
	//    and leaves distant untouched segments completely un-subdivided.
	pen := Annotation{
		Kind:  AnnotatePen,
		Width: 0.004,
		Points: [][2]float64{
			{0.05, 0.50}, // far left segment (untouched)
			{0.25, 0.50}, // far left end
			{0.40, 0.50}, // middle segment overlapping eraser
			{0.60, 0.50},
			{0.95, 0.50}, // far right segment (untouched)
		},
	}
	pieces, changed := SplitStrokeBySegment(pen, 0.50, 0.48, 0.50, 0.52, 0.05, 2.0, 1.0)
	// Ink layers stay ONE layer: the cut leaves 2 strokes inside the same annotation.
	if !changed || len(pieces) != 1 || len(pieces[0].Strokes) != 2 || len(pieces[0].Points) != 0 {
		t.Fatalf("expected isotropic split into 1 ink layer with 2 strokes, changed=%v len=%d", changed, len(pieces))
	}
	left, right := pieces[0].Strokes[0], pieces[0].Strokes[1]
	// Left piece must still start at {0.05,0.50} followed directly by {0.25,0.50} (zero global vertex bloat!)
	if len(left) < 2 || left[0][0] != 0.05 || left[1][0] != 0.25 {
		t.Fatalf("expected untouched left segment to keep original vertices, got %+v", left[:min(4, len(left))])
	}
	// Gap around x=0.50 should be ~(hitR / scaleX) = 0.026 on each side (x in [0.474..0.526]), NOT [0.448..0.552]
	leftEnd := left[len(left)-1][0]
	rightStart := right[0][0]
	if leftEnd < 0.46 || leftEnd > 0.485 || rightStart < 0.515 || rightStart > 0.54 {
		t.Fatalf("expected isotropic 2:1 cut gap around 0.474..0.526, got leftEnd=%.4f rightStart=%.4f", leftEnd, rightStart)
	}

	// 2. 2-Stage Mosaic RenderMosaicBase + ApplyMosaicErasePaths preserves immutable basePatch
	src := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	for i := 0; i < len(src.Pix); i += 4 {
		src.Pix[i], src.Pix[i+1], src.Pix[i+2], src.Pix[i+3] = 80, 150, 220, 255
	}
	ann := Annotation{
		Kind:        AnnotateMosaic,
		X0:          0.20,
		Y0:          0.20,
		X1:          0.80,
		Y1:          0.80,
		Width:       0.010,
		MosaicShape: MosaicShapeRect,
		MosaicMode:  MosaicBlur,
	}
	basePatch, bounds := RenderMosaicBase(src, FullCrop(), ann)
	if basePatch == nil || bounds.Empty() {
		t.Fatalf("expected non-empty RenderMosaicBase patch")
	}
	cx, cy := bounds.Dx()/2, bounds.Dy()/2
	if a := basePatch.NRGBAAt(cx, cy).A; a != 255 {
		t.Fatalf("expected basePatch center opaque (255), got %d", a)
	}

	erased := ApplyMosaicErasePaths(basePatch, src.Bounds(), bounds, FullCrop(), []EraserStroke{
		{Radius: 0.08, Points: [][2]float64{{0.45, 0.50}, {0.55, 0.50}}},
	})
	if a := erased.NRGBAAt(cx, cy).A; a != 0 {
		t.Fatalf("expected erased mosaic center alpha=0, got %d", a)
	}
	if a := erased.NRGBAAt(4, 4).A; a == 0 {
		t.Fatalf("expected untouched mosaic corner alpha>0, got 0")
	}
	// Cached basePatch MUST remain untouched so Undo & subsequent drags never corrupt it!
	if a := basePatch.NRGBAAt(cx, cy).A; a != 255 {
		t.Fatalf("ApplyMosaicErasePaths mutated cached basePatch! alpha=%d", a)
	}

	// 3. Explicit FontFamily overrides legacy TextFont enum
	txt := Annotation{Kind: AnnotateText, TextFont: TextFontSerif, FontFamily: "KaiTi"}
	if got := txt.TextFontFamily(); got != "KaiTi" {
		t.Fatalf("expected explicit FontFamily KaiTi to take precedence, got %q", got)
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func TestCropAnchorAspectMosaicEraserAndColorMathRegression(t *testing.T) {
	// 1. ConstrainCropResize keeps opposite anchor fixed and enforces locked aspect at minSpan
	initCrop := CropRect{Left: 0.2, Top: 0.2, Right: 0.8, Bottom: 0.8}
	shrunk := ConstrainCropResize(CropRect{Left: 0.79, Top: 0.79, Right: 0.8, Bottom: 0.8}, "tl", 1000, 1000, 1.0)
	if math.Abs(shrunk.Right-initCrop.Right) > 1e-6 || math.Abs(shrunk.Bottom-initCrop.Bottom) > 1e-6 {
		t.Fatalf("ConstrainCropResize(tl) moved opposite anchor: %+v", shrunk)
	}
	if shrunk.Width() < 0.049 || math.Abs(shrunk.Width()-shrunk.Height()) > 1e-5 {
		t.Fatalf("ConstrainCropResize(tl) violated minSpan/aspect: %+v", shrunk)
	}

	// 2. ErasePartialAtSegment diagonal slash across Rect/Ellipse mosaic erases entry, center & exit
	st := AnnotationStack{Items: []Annotation{
		{
			Kind:        AnnotateMosaic,
			MosaicShape: MosaicShapeRect,
			MosaicMode:  MosaicPixelate,
			X0:          0.2,
			Y0:          0.2,
			X1:          0.8,
			Y1:          0.8,
			Width:       0.02,
			Opacity:     1,
		},
	}}
	recorded := 0
	hit := st.ErasePartialAtSegment(0.15, 0.15, 0.85, 0.85, 0.04, 1, 1, true, func() { recorded++ })
	if !hit || recorded != 1 || len(st.Items[0].ErasePaths) == 0 {
		t.Fatalf("ErasePartialAtSegment failed on diagonal mosaic slash: hit=%v recorded=%d eps=%d", hit, recorded, len(st.Items[0].ErasePaths))
	}
	basePatch := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	for i := 0; i < len(basePatch.Pix); i += 4 {
		basePatch.Pix[i], basePatch.Pix[i+1], basePatch.Pix[i+2], basePatch.Pix[i+3] = 90, 140, 210, 255
	}
	erased := ApplyMosaicErasePaths(basePatch, basePatch.Bounds(), basePatch.Bounds(), FullCrop(), st.Items[0].ErasePaths)
	for _, pt := range [][2]int{{25, 25}, {50, 50}, {75, 75}} {
		if a := erased.NRGBAAt(pt[0], pt[1]).A; a != 0 {
			t.Fatalf("expected diagonal point (%d,%d) erased to alpha=0, got %d", pt[0], pt[1], a)
		}
	}
	if a := erased.NRGBAAt(25, 75).A; a == 0 {
		t.Fatalf("expected off-diagonal corner (25,75) untouched, got alpha=0")
	}

	// 3. SplitStrokeBySegment uses brush mosaic radius (2.60*Width) and handles 1-pt stroke fallback
	brushAnn := Annotation{
		Kind:        AnnotateMosaic,
		MosaicShape: MosaicShapeBrush,
		X0:          0.1,
		Y0:          0.5,
		X1:          0.9,
		Y1:          0.5,
		Width:       0.02,
		Points:      [][2]float64{{0.1, 0.5}, {0.9, 0.5}},
	}
	// Y = 0.5 + 0.02*2.60 - epsilon = 0.55 - within 2.60*Width=0.052 + eraserRadius=0.005
	splits, changed := SplitStrokeBySegment(brushAnn, 0.5, 0.55, 0.5, 0.55, 0.005, 1, 1)
	if !changed || len(splits) != 2 {
		t.Fatalf("expected brush mosaic split within 2.60*Width, got changed=%v len=%d", changed, len(splits))
	}
	onePt := Annotation{Kind: AnnotatePen, X0: 0.2, Y0: 0.5, X1: 0.2, Y1: 0.5, Width: 0.01, Points: [][2]float64{{0.2, 0.5}}}
	oneSplits, oneChanged := SplitStrokeBySegment(onePt, 0.19, 0.49, 0.21, 0.51, 0.02, 1, 1)
	if !oneChanged || len(oneSplits) != 0 {
		t.Fatalf("expected 1-pt fallback stroke near eraser to be removed cleanly, got changed=%v len=%d", oneChanged, len(oneSplits))
	}
	zeroPt := Annotation{Kind: AnnotatePen, X0: 0.2, Y0: 0.5, X1: 0.6, Y1: 0.5, Width: 0.01}
	zeroSplits, zeroChanged := SplitStrokeBySegment(zeroPt, 0.4, 0.45, 0.4, 0.55, 0.02, 1, 1)
	if !zeroChanged || len(zeroSplits) != 0 {
		t.Fatalf("expected 0-pt endpoint fallback stroke to be removed cleanly, got changed=%v len=%d", zeroChanged, len(zeroSplits))
	}

	// 4. fastLinToSRGB shadow accuracy (< 4/1024 matches gamma 1/2.2 curve) & NaN guards in EvalGradeSRGB/clamp01
	v := 0.0005
	wantSRGB := math.Pow(v, 1.0/2.2)
	if got := fastLinToSRGB(v); math.Abs(got-wantSRGB) > 1e-9 {
		t.Fatalf("fastLinToSRGB(%v) = %v, want %v", v, got, wantSRGB)
	}
	if got := clamp01(math.NaN()); got != 0 || math.IsNaN(got) {
		t.Fatalf("clamp01(NaN) = %v, want 0", got)
	}
	r, g, b := EvalGradeSRGB(math.NaN(), 0.5, 0.5, Recipe{Exposure: 0.5, Contrast: math.NaN(), Saturation: 0.2})
	if math.IsNaN(r) || math.IsNaN(g) || math.IsNaN(b) {
		t.Fatalf("EvalGradeSRGB returned NaN: (%v, %v, %v)", r, g, b)
	}
}

func TestMultiPassCropSubCropRelativizeAndRotateSync(t *testing.T) {
	// 1. SubCrop and Relativize compose and invert across nested passes, supporting <5% spans
	pass1 := CropRect{Left: 0.2, Top: 0.25, Right: 0.8, Bottom: 0.75}
	localPass2 := CropRect{Left: 0.25, Top: 0.2, Right: 0.75, Bottom: 0.8}
	pass2 := pass1.SubCrop(localPass2)
	if !pass2.EqualApprox(CropRect{Left: 0.35, Top: 0.35, Right: 0.65, Bottom: 0.65}) {
		t.Fatalf("SubCrop mismatch: got %+v", pass2)
	}
	back := pass1.Relativize(pass2)
	if !back.EqualApprox(localPass2) {
		t.Fatalf("Relativize round-trip mismatch: got %+v want %+v", back, localPass2)
	}

	tiny := CropRect{Left: 0.4, Top: 0.4, Right: 0.42, Bottom: 0.42}
	tiny.Clamp()
	if math.Abs(tiny.Width()-0.02) > 1e-6 || math.Abs(tiny.Height()-0.02) > 1e-6 {
		t.Fatalf("expected Clamp to allow multi-pass tiny crop 0.02, got %+v", tiny)
	}

	// 2. Multi-pass CommitCropPass -> RotateCW90 -> ToggleFlipH -> ExpandCropBaseToFull
	rec := NewRecipe()
	rec.Crop = CropRect{Left: 0.2, Top: 0.2, Right: 0.8, Bottom: 0.8}
	if !rec.CommitCropPass() {
		t.Fatalf("expected CommitCropPass to report changed base")
	}
	if !rec.EffectiveCropBase().EqualApprox(rec.Crop) || rec.Aspect != AspectFree {
		t.Fatalf("CommitCropPass did not lock CropBase and reset AspectFree: base=%+v crop=%+v aspect=%v", rec.CropBase, rec.Crop, rec.Aspect)
	}

	rec.Crop = rec.EffectiveCropBase().SubCrop(CropRect{Left: 0.25, Top: 0.25, Right: 0.75, Bottom: 0.75})
	if !rec.CommitCropPass() {
		t.Fatalf("expected second CommitCropPass to report change")
	}
	wantPass2 := CropRect{Left: 0.35, Top: 0.35, Right: 0.65, Bottom: 0.65}
	if !rec.Crop.EqualApprox(wantPass2) || !rec.EffectiveCropBase().EqualApprox(wantPass2) {
		t.Fatalf("expected second pass crop 0.35..0.65, got crop=%+v base=%+v", rec.Crop, rec.CropBase)
	}

	// RotateCW90 & ToggleFlipH keep CropBase & Crop synchronized
	rec.RotateCW90()
	rec.ToggleFlipH()
	if !rec.EffectiveCropBase().EqualApprox(rec.Crop) || !rec.FlipH {
		t.Fatalf("RotateCW90/ToggleFlipH desynchronized CropBase (%+v) from Crop (%+v)", rec.CropBase, rec.Crop)
	}

	// ExpandCropBaseToFull reveals full image while keeping Crop intact
	if !rec.ExpandCropBaseToFull() {
		t.Fatalf("expected ExpandCropBaseToFull to return true")
	}
	if !rec.EffectiveCropBase().IsFull() || rec.Crop.IsFull() {
		t.Fatalf("ExpandCropBaseToFull mismatch: base=%+v crop=%+v", rec.CropBase, rec.Crop)
	}
}

func TestSoftKneeHighlightRecoveryAutoEnhanceWBAndHomography(t *testing.T) {
	// 1. Overexposed blue sky (+1.0 EV) recovered via Highlights = -40 must preserve sky blue chroma instead of dead gray
	rec := NewRecipe()
	rec.Exposure = 1.0
	rec.Highlights = -40
	r, g, b := EvalGradeSRGB(0.65, 0.78, 0.94, rec)
	if !(b > g && g > r && (b-r) > 0.20 && b < 0.99) {
		t.Fatalf("expected Highlight recovery after +1 EV to preserve sky blue chroma, got (%v, %v, %v)", r, g, b)
	}

	// 2. Fujifilm matte Blacks lift (+25) lifts pure black smoothly; Whites & Dehaze behave monotonically
	recMatte := NewRecipe()
	recMatte.Blacks = 25
	mr, mg, mb := EvalGradeSRGB(0, 0, 0, recMatte)
	if mr < 0.06 || math.Abs(mr-mg) > 1e-5 || math.Abs(mg-mb) > 1e-5 {
		t.Fatalf("expected Blacks=+25 to lift (0,0,0) into neutral matte charcoal >0.06, got (%v,%v,%v)", mr, mg, mb)
	}

	// 3. Closed-form White Balance Eyedropper neutralizes indoor warm/green cast accurately
	wSolve, tSolve := SolveWhiteBalanceEyedropper(0.70, 0.64, 0.56)
	recWB := NewRecipe()
	recWB.Warmth = wSolve
	recWB.Tint = tSolve
	wr, wg, wb := EvalGradeSRGB(0.70, 0.64, 0.56, recWB)
	if math.Abs(wr-wg) > 0.012 || math.Abs(wb-wg) > 0.012 {
		t.Fatalf("WB Eyedropper failed to neutralize (0.70,0.64,0.56) with w=%.1f t=%.1f -> (%v,%v,%v)", wSolve, tSolve, wr, wg, wb)
	}

	// 4. AnalyzeAutoEnhance on a dark, hazy, warm-tinted image produces balanced corrective sliders
	dimWarm := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			v := uint8(28 + (x+y)/2)
			dimWarm.SetNRGBA(x, y, color.NRGBA{R: v + 18, G: v + 6, B: v, A: 255})
		}
	}
	autoRec := AnalyzeAutoEnhance(dimWarm, NewRecipe())
	if autoRec.Exposure <= 0.1 || autoRec.Blacks >= 0 || autoRec.Warmth >= 0 || autoRec.Vibrance <= 0 {
		t.Fatalf("unexpected AnalyzeAutoEnhance result on dim hazy warm image: %+v", autoRec)
	}

	// 5. Monotone cubic Tone Curve & 6-Band selective HSL isolation
	var cc CurveChannel
	cc.AddOrSelectKnot(0.25, 0.16)
	cc.AddOrSelectKnot(0.75, 0.84)
	prevY := 0.0
	for i := 0; i <= 100; i++ {
		y := EvalCurveChannel(cc, float64(i)/100.0)
		if y < prevY-1e-6 || y < 0 || y > 1 {
			t.Fatalf("EvalCurveChannel non-monotonic at step %d: prev=%v cur=%v", i, prevY, y)
		}
		prevY = y
	}

	// Endpoints can move both horizontally and vertically while staying clamped against neighbors
	var ep CurveChannel
	if idx := ep.UpdateKnot(0, 0.25, 0.05); idx != 0 {
		t.Fatalf("expected UpdateKnot(0) to return 0, got %d", idx)
	}
	if ep.IsIdentity() {
		t.Fatal("expected horizontally shifted black-point endpoint to be non-identity")
	}
	knots := ep.NormalizedKnots()
	if math.Abs(float64(knots[0].X)-0.25) > 0.002 || math.Abs(float64(knots[0].Y)-0.05) > 0.002 {
		t.Fatalf("unexpected moved black endpoint: %+v", knots[0])
	}
	if got := EvalCurveChannel(ep, 0.10); math.Abs(got-0.05) > 0.002 {
		t.Fatalf("expected flat clipped black region at x=0.10 -> 0.05, got %.4f", got)
	}
	if idx := ep.UpdateKnot(len(knots)-1, 0.75, 0.95); idx != len(knots)-1 {
		t.Fatalf("expected UpdateKnot(last) to return %d, got %d", len(knots)-1, idx)
	}
	knots = ep.NormalizedKnots()
	if math.Abs(float64(knots[len(knots)-1].X)-0.75) > 0.002 || math.Abs(float64(knots[len(knots)-1].Y)-0.95) > 0.002 {
		t.Fatalf("unexpected moved white endpoint: %+v", knots[len(knots)-1])
	}
	if got := EvalCurveChannel(ep, 0.90); math.Abs(got-0.95) > 0.002 {
		t.Fatalf("expected flat clipped white region at x=0.90 -> 0.95, got %.4f", got)
	}
	// Add interior knot and verify clamping keeps >= 0.02 spacing on both endpoints and interior knot
	midIdx := ep.AddOrSelectKnot(0.50, 0.45)
	if midIdx != 1 {
		t.Fatalf("expected interior knot index 1, got %d", midIdx)
	}
	ep.UpdateKnot(0, 0.90, 0.10)
	ep.UpdateKnot(2, 0.10, 0.90)
	ep.UpdateKnot(1, 0.55, 0.60)
	knots = ep.NormalizedKnots()
	if knots[1].X-knots[0].X < 0.019 || knots[2].X-knots[1].X < 0.019 {
		t.Fatalf("expected >= 0.02 knot spacing after clamping, got %+v", knots)
	}
	if math.Abs(float64(knots[1].X)-0.52) > 0.02 && math.Abs(float64(knots[1].Y)-0.60) > 0.002 {
		t.Fatalf("expected interior knot to adjust horizontally and vertically, got %+v", knots[1])
	}
	ep.RemoveKnot(0)
	ep.RemoveKnot(len(ep.NormalizedKnots()) - 1)
	knots = ep.NormalizedKnots()
	if knots[0].X != 0 || knots[0].Y != 0 || knots[len(knots)-1].X != 1 || knots[len(knots)-1].Y != 1 {
		t.Fatalf("expected RemoveKnot on endpoints to reset to (0,0)/(1,1), got %+v", knots)
	}

	var hsl [HSLBandCount]HSLShift
	hsl[HSLBlue] = HSLShift{Hue: -15, Sat: 30, Lum: -25}
	// Pure skin/orange tone should remain untouched when only Blue band is shifted
	orR, orG, orB := EvalHSL6SRGB(0.85, 0.52, 0.34, hsl)
	if math.Abs(orR-0.85) > 0.005 || math.Abs(orG-0.52) > 0.005 || math.Abs(orB-0.34) > 0.005 {
		t.Fatalf("Blue HSL shift leaked into orange skin tone: (%v,%v,%v)", orR, orG, orB)
	}
	blR, blG, blB := EvalHSL6SRGB(0.20, 0.45, 0.88, hsl)
	origLum := 0.2126*0.20 + 0.7152*0.45 + 0.0722*0.88
	newLum := 0.2126*blR + 0.7152*blG + 0.0722*blB
	if !(newLum < origLum-0.04 && blB < 0.88) {
		t.Fatalf("expected negative Blue HSL Luminance to darken sky blue (origLum=%.3f newLum=%.3f), got (%v,%v,%v)", origLum, newLum, blR, blG, blB)
	}

	// 6. 3D Homography (45° Straighten + Vertical & Horizontal Perspective) pins center & guarantees zero black corners
	h0, h1, h2, zoom := BuildUVHomography(32.0, 24.0, -18.0, 16.0/9.0)
	if zoom <= 1.1 {
		t.Fatalf("expected AutoZoom > 1.1 under 32° roll + keystone, got %v", zoom)
	}
	cu, cv := EvalUVHomography(h0, h1, h2, 0.5, 0.5)
	if math.Abs(cu-0.5) > 1e-6 || math.Abs(cv-0.5) > 1e-6 {
		t.Fatalf("expected homography center fixed point (0.5,0.5), got (%v,%v)", cu, cv)
	}
	for _, corner := range [][2]float64{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
		su, sv := EvalUVHomography(h0, h1, h2, corner[0], corner[1])
		if su < -1e-5 || su > 1+1e-5 || sv < -1e-5 || sv > 1+1e-5 {
			t.Fatalf("homography corner %v escaped [0..1]^2 -> (%v,%v)", corner, su, sv)
		}
	}

	// 7. Straighten Ruler auto-detects horizontal vs vertical reference lines
	if gotH := AngleFromRulerLine(100, 10); math.Abs(gotH - (-5.71)) > 0.1 {
		t.Fatalf("AngleFromRulerLine horizontal got %.2f°, want ~-5.71°", gotH)
	}
	if gotV := AngleFromRulerLine(10, 100); math.Abs(gotV - 5.71) > 0.1 {
		t.Fatalf("AngleFromRulerLine vertical got %.2f°, want ~+5.71°", gotV)
	}
}

func TestGradeEvaluatorParity(t *testing.T) {
	recipes := []Recipe{
		NewRecipe(),
		func() Recipe {
			r := NewRecipe()
			r.Contrast = 24
			r.Shadows = 30
			r.Highlights = -20
			r.Vibrance = 18
			return r
		}(),
		func() Recipe {
			r := NewRecipe()
			r.Exposure = 0.65
			r.Warmth = 16
			r.Tint = -10
			r.Dehaze = 22
			r.Saturation = -15
			r.CurveMaster.AddOrSelectKnot(0.3, 0.22)
			r.CurveMaster.AddOrSelectKnot(0.7, 0.80)
			r.HSL[HSLBlue] = HSLShift{Hue: -12, Sat: 20, Lum: -18}
			return r
		}(),
	}
	samples := [][3]float64{
		{0, 0, 0},
		{1, 1, 1},
		{0.002, 0.001, 0.003},
		{0.18, 0.42, 0.85},
		{0.82, 0.56, 0.24},
		{0.97, 0.94, 0.92},
	}
	for ri, rec := range recipes {
		var lutPtr *CurveLUT256
		if rec.HasCurveEdits() {
			lut := BuildCurveLUT256(rec)
			lutPtr = &lut
		}
		ev := NewGradeEvaluator(rec, lutPtr)
		for _, s := range samples {
			r1, g1, b1 := EvalGradeSRGBWithLUT(s[0], s[1], s[2], rec, lutPtr)
			r2, g2, b2 := ev.Eval(s[0], s[1], s[2])
			if math.Abs(r1-r2) > 1e-12 || math.Abs(g1-g2) > 1e-12 || math.Abs(b1-b2) > 1e-12 {
				t.Fatalf("recipe %d sample %v mismatch: EvalGradeSRGB=(%v,%v,%v) GradeEvaluator=(%v,%v,%v)",
					ri, s, r1, g1, b1, r2, g2, b2)
			}
		}
	}
}
