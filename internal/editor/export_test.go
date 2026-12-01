package editor

import (
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// TestWYSIWYGShaderVsExportParity verifies that our Kage GPU fragment shader and our
// CPU RenderEdited exporter produce identical RGB pixels (within <= 2/255) under
// simultaneous Exposure, Contrast, and Warmth adjustments.
func TestWYSIWYGShaderVsExportParity(t *testing.T) {
	const sz = 24
	src := image.NewNRGBA(image.Rect(0, 0, sz, sz))
	for y := 0; y < sz; y++ {
		for x := 0; x < sz; x++ {
			src.SetNRGBA(x, y, color.NRGBA{
				R: uint8(30 + x*8),
				G: uint8(40 + y*7),
				B: uint8(200 - x*5),
				A: 255,
			})
		}
	}

	recipe := NewRecipe()
	recipe.Exposure = 0.35
	recipe.Contrast = 14
	recipe.Highlights = -12
	recipe.Shadows = 16
	recipe.Warmth = -12
	recipe.Saturation = 18
	recipe.FlipH = true
	recipe.Crop = CropRect{Left: 0.125, Top: 0.125, Right: 0.875, Bottom: 0.875}

	// 1. Export via RenderEdited (multi-core WYSIWYG pipeline)
	exported := RenderEdited(src, recipe, 0, nil)
	outW, outH := exported.Bounds().Dx(), exported.Bounds().Dy()

	// 2. Render via the actual Kage GPU shader inside a matching outW x outH ui.Tester
	ensureGradeShader()
	bmp := ui.NewBitmap(src)
	vals := gradeShader.NewValues().
		Float(uExposure, float32(recipe.Exposure)).
		Float(uContrast, float32(recipe.Contrast)).
		Float(uHighlights, float32(recipe.Highlights)).
		Float(uShadows, float32(recipe.Shadows)).
		Float(uWarmth, float32(recipe.Warmth)).
		Float(uSaturation, float32(recipe.Saturation)).
		Float(uStraightenRad, 0).
		Float(uAutoZoom, 1).
		Float(uFullAspect, 1.0).
		Float(uRotSteps, 0).
		Float(uFlipH, 1).
		Float(uFlipV, 0).
		Vec2(uCropOrigin, float32(recipe.Crop.Left), float32(recipe.Crop.Top)).
		Vec2(uCropSize, float32(recipe.Crop.Width()), float32(recipe.Crop.Height())).
		Float(uPixelated, 0).
		Float(uShowOriginal, 0).
		Float(uSplitCompare, 0).
		Float(uSplitPos, 0.5)

	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			gradeShader.Draw(p, r, shader.Options{
				Values: vals,
				Images: [4]*ui.Bitmap{bmp},
			})
		})
	}, outW, outH)
	tt.Frame()
	shaderImg := tt.Image()

	// Compare every interior pixel: max channel drift must be <= 2 / 255
	maxDiff := 0
	for y := 2; y < outH-2; y++ {
		for x := 2; x < outW-2; x++ {
			e := exported.NRGBAAt(x, y)
			s := shaderImg.RGBAAt(x, y)
			dr := int(math.Abs(float64(e.R) - float64(s.R)))
			dg := int(math.Abs(float64(e.G) - float64(s.G)))
			db := int(math.Abs(float64(e.B) - float64(s.B)))
			if d := max(dr, max(dg, db)); d > maxDiff {
				maxDiff = d
			}
		}
	}
	if maxDiff > 2 {
		t.Fatalf("WYSIWYG mismatch between Kage shader and RenderEdited: max channel diff = %d/255 (want <= 2)", maxDiff)
	}
}

func TestExportStraightenCropAnnotateAndSaveAtomic(t *testing.T) {
	dir := t.TempDir()
	origPath := filepath.Join(dir, "moon.png")
	if err := os.WriteFile(origPath, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Solid bright sky image: rotating by 8° with AutoZoom must produce ZERO transparent/black corners.
	src := image.NewNRGBA(image.Rect(0, 0, 160, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 160; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 50, G: 110, B: 210, A: 255})
		}
	}

	recipe := NewRecipe()
	recipe.StraightenDeg = 8.0
	recipe.Crop = FitCropToAspect(160, 100, 1.0) // 100x100 square

	ann := []Annotation{
		{Kind: AnnotateArrow, X0: 0.25, Y0: 0.25, X1: 0.75, Y1: 0.75, Color: color.NRGBA{R: 255, G: 80, B: 80, A: 255}, Width: 0.02},
		{Kind: AnnotateLine, X0: 0.22, Y0: 0.75, X1: 0.78, Y1: 0.22, Color: color.NRGBA{R: 56, G: 189, B: 248, A: 255}, Width: 0.015},
		{Kind: AnnotateRect, X0: 0.22, Y0: 0.22, X1: 0.45, Y1: 0.45, Color: color.NRGBA{R: 251, G: 191, B: 36, A: 255}, Width: 0.015},
		{Kind: AnnotateEllipse, X0: 0.52, Y0: 0.22, X1: 0.76, Y1: 0.45, Color: color.NRGBA{R: 52, G: 211, B: 153, A: 255}, Width: 0.015},
		{Kind: AnnotatePen, Points: [][2]float64{{0.25, 0.80}, {0.40, 0.84}, {0.55, 0.78}}, Color: color.NRGBA{R: 255, G: 255, B: 255, A: 255}, Width: 0.014},
		{Kind: AnnotateStep, X0: 0.50, Y0: 0.50, StepNum: 1, Color: color.NRGBA{R: 248, G: 113, B: 113, A: 255}, Width: 0.012},
		{Kind: AnnotateText, X0: 0.24, Y0: 0.58, Text: "重点细节", Color: color.NRGBA{R: 56, G: 189, B: 248, A: 255}, Width: 0.012},
		{Kind: AnnotateMosaic, X0: 0.4, Y0: 0.4, X1: 0.6, Y1: 0.6},
	}

	out := RenderEdited(src, recipe, 0, ann)
	if out.Bounds().Dx() != 100 || out.Bounds().Dy() != 100 {
		t.Fatalf("Expected 100x100 cropped output, got %dx%d", out.Bounds().Dx(), out.Bounds().Dy())
	}
	// Verify Step badge at center (50, 50) actually painted coral red / white glyph pixels over sky blue!
	centerPix := out.NRGBAAt(50, 50)
	if centerPix.R < 180 {
		t.Fatalf("Expected Step badge red/white pixels at center (50,50), got %+v", centerPix)
	}
	// Corners must be opaque (no black/transparent triangles after straighten)
	for _, pt := range [][2]int{{0, 0}, {99, 0}, {0, 99}, {99, 99}} {
		c := out.NRGBAAt(pt[0], pt[1])
		if c.A != 255 || c.B < 150 {
			t.Fatalf("Corner %v leaked background after 8° straighten: %+v", pt, c)
		}
	}

	// Verify multi-format encode (PNG, JPEG, AVIF)
	for _, ext := range []string{".png", ".jpg", ".avif"} {
		data, err := EncodeBytes(out, ext)
		if err != nil || len(data) < 64 {
			t.Fatalf("EncodeBytes(%s) failed: len=%d err=%v", ext, len(data), err)
		}
	}

	// Verify SaveCopyAtomic refuses to overwrite origPath
	pngBytes, _ := EncodeBytes(out, ".png")
	saved, err := SaveCopyAtomic(origPath, origPath, pngBytes)
	if err != nil {
		t.Fatalf("SaveCopyAtomic failed: %v", err)
	}
	if saved == origPath {
		t.Fatalf("SaveCopyAtomic must never overwrite original file!")
	}
	origBytes, _ := os.ReadFile(origPath)
	if string(origBytes) != "original" {
		t.Fatalf("Original file was mutated!")
	}
}

func TestEncodeBytesRejectsUnsupportedAndCompositeNonZeroMinBounds(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 12, 12))
	for _, badExt := range []string{".webp", ".dng", ".bmp"} {
		if _, err := EncodeBytesWithQuality(img, badExt, 90); err == nil {
			t.Fatalf("expected EncodeBytesWithQuality(%q) to return an error", badExt)
		}
	}
	for _, goodExt := range []string{"", ".png", ".jpg", ".avif"} {
		if b, err := EncodeBytesWithQuality(img, goodExt, 90); err != nil || len(b) == 0 {
			t.Fatalf("EncodeBytesWithQuality(%q) failed: len=%d err=%v", goodExt, len(b), err)
		}
	}

	// Non-zero Bounds().Min must composite safely without panicking or out-of-bounds indexing
	dst := image.NewNRGBA(image.Rect(10, 20, 26, 36))
	for y := 20; y < 36; y++ {
		for x := 10; x < 26; x++ {
			dst.SetNRGBA(x, y, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
		}
	}
	ov := image.NewRGBA(image.Rect(10, 20, 26, 36))
	ov.SetRGBA(15, 25, color.RGBA{R: 200, G: 100, B: 50, A: 255})
	compositePremulOverNRGBA(dst, ov)
	got := dst.NRGBAAt(15, 25)
	if got.R != 200 || got.G != 100 || got.B != 50 || got.A != 255 {
		t.Fatalf("compositePremulOverNRGBA non-zero Min got %+v, want {200 100 50 255}", got)
	}
}
