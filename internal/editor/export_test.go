package editor

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

func TestRenderEditedAlignedParity(t *testing.T) {
	parent := image.NewNRGBA(image.Rect(0, 0, 37, 29))
	src := parent.SubImage(image.Rect(0, 0, 31, 23)).(*image.NRGBA)
	for y := 0; y < src.Rect.Dy(); y++ {
		for x := 0; x < src.Rect.Dx(); x++ {
			a := uint8(255)
			if (x/5+y/4)%3 == 0 {
				a = uint8(1 + (29*x+13*y)%254)
			}
			src.SetNRGBA(x, y, color.NRGBA{R: uint8(19*x + 7*y), G: uint8(9*x + 23*y), B: uint8(31*x + 33*y), A: a})
		}
	}
	src.SetNRGBA(8, 11, color.NRGBA{})
	// A selection item draws nothing and also exercises the zero-rotation identity mapping.
	annotations := []Annotation{{Kind: AnnotateSelect}}

	for _, rotation := range []int{0, 90, 180, 270} {
		for _, flipH := range []bool{false, true} {
			for _, flipV := range []bool{false, true} {
				for _, graded := range []bool{false, true} {
					t.Run(fmt.Sprintf("rot%d/flipH=%t/flipV=%t/graded=%t", rotation, flipH, flipV, graded), func(t *testing.T) {
						recipe := NewRecipe()
						recipe.FlipH, recipe.FlipV = flipH, flipV
						if graded {
							recipe.Exposure = 0.35
							recipe.Warmth = -12
							recipe.Clarity = 18
							recipe.Sharpness = 28
							recipe.Vignette = -16
						}
						aligned := RenderEdited(src, recipe, rotation, annotations)
						// A tiny inset selects bilinear resampling while preserving the rounded dimensions.
						recipe.Crop.Left = 1e-12
						general := RenderEdited(src, recipe, rotation, annotations)
						if aligned.Bounds() != general.Bounds() {
							t.Fatalf("aligned bounds %v differ from general bounds %v", aligned.Bounds(), general.Bounds())
						}
						for y := 0; y < aligned.Rect.Dy(); y++ {
							a := aligned.Pix[y*aligned.Stride:][:aligned.Rect.Dx()*4]
							g := general.Pix[y*general.Stride:][:general.Rect.Dx()*4]
							for i, v := range a {
								if diff := int(v) - int(g[i]); diff != 0 {
									t.Fatalf("pixel (%d,%d), channel %d differs by %d/255", i/4, y, i%4, diff)
								}
							}
						}
					})
				}
			}
		}
	}

	t.Run("near-full crop still resamples", func(t *testing.T) {
		recipe := NewRecipe()
		aligned := RenderEdited(src, recipe, 0, annotations)
		recipe.Crop.Left = 0.001
		cropped := RenderEdited(src, recipe, 0, annotations)
		if cropped.Bounds() != aligned.Bounds() || bytes.Equal(cropped.Pix, aligned.Pix) {
			t.Fatal("expected the near-full crop to resample at the original dimensions")
		}
	})

	t.Run("opaque aligned spatial fast path parity", func(t *testing.T) {
		opSrc := image.NewNRGBA(image.Rect(0, 0, 48, 36))
		for y := 0; y < 36; y++ {
			for x := 0; x < 48; x++ {
				opSrc.SetNRGBA(x, y, color.NRGBA{
					R: uint8((x*17 + y*5) & 255),
					G: uint8((x*7 + y*23) & 255),
					B: uint8((x*29 + y*11) & 255),
					A: 255,
				})
			}
		}
		for _, rot := range []int{0, 90, 180, 270} {
			for _, flipH := range []bool{false, true} {
				recipe := NewRecipe()
				recipe.FlipH = flipH
				recipe.Exposure = 0.25
				recipe.Clarity = 20
				recipe.Sharpness = 30
				recipe.Vignette = -18
				aligned := RenderEdited(opSrc, recipe, rot, nil)
				recipe.Crop.Left = 1e-12
				general := RenderEdited(opSrc, recipe, rot, nil)
				for y := 0; y < aligned.Rect.Dy(); y++ {
					a := aligned.Pix[y*aligned.Stride:][:aligned.Rect.Dx()*4]
					g := general.Pix[y*general.Stride:][:general.Rect.Dx()*4]
					for i, v := range a {
						if diff := int(v) - int(g[i]); diff != 0 {
							t.Fatalf("opaque rot=%d flipH=%v (%d,%d) ch=%d diff=%d", rot, flipH, i/4, y, i%4, diff)
						}
					}
				}
			}
		}
	})
}

func TestColorMathLUTParity(t *testing.T) {
	for i := 0; i <= 1000; i++ {
		v := float64(i) / 1000.0
		if d := math.Abs(fastSRGBToLin(v) - math.Pow(v, 2.2)); d > 1e-5 {
			t.Fatalf("fastSRGBToLin(%v) diff=%g > 1e-5", v, d)
		}
		if d := math.Abs(fastLinToSRGB(v) - math.Pow(v, 1.0/2.2)); d > 1e-5 {
			t.Fatalf("fastLinToSRGB(%v) diff=%g > 1e-5", v, d)
		}
	}
	for i := 0; i <= 200; i++ {
		v := float64(i) / 1000.0 * (4.0 / 1024.0)
		if d := math.Abs(fastLinToSRGB(v) - math.Pow(v, 1.0/2.2)); d > 1e-5 {
			t.Fatalf("fastLinToSRGB shadow(%v) diff=%g > 1e-5", v, d)
		}
	}
	for i := 0; i <= 1000; i++ {
		v := 1.0 + float64(i)*(16.0/1000.0)
		if d := math.Abs(extendedLinToSRGB(v) - math.Pow(v, 1.0/2.2)); d > 1e-5 {
			t.Fatalf("extendedLinToSRGB(%v) diff=%g > 1e-5", v, d)
		}
	}
	// Center pixel inside radius 0.42 must be untouched by Vignette.
	r, g, b := ApplyVignetteSRGB(0.3, 0.5, 0.7, 0.5, 0.5, -35)
	if r != 0.3 || g != 0.5 || b != 0.7 {
		t.Fatalf("vignette modified center pixel: %v %v %v", r, g, b)
	}
}

func TestEncodeClipboardPNGLossless(t *testing.T) {
	sdr := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	sdr.SetNRGBA(0, 0, color.NRGBA{R: 213, G: 76, B: 18, A: 255})
	sdr.SetNRGBA(1, 0, color.NRGBA{R: 8, G: 129, B: 244, A: 113})
	sdr.SetNRGBA(2, 0, color.NRGBA{R: 19, G: 37, B: 211, A: 0})
	opParent := image.NewNRGBA(image.Rect(-2, -1, 10, 7))
	for y := -1; y < 7; y++ {
		for x := -2; x < 10; x++ {
			opParent.SetNRGBA(x, y, color.NRGBA{R: uint8(x*19 + 40), G: uint8(y*31 + 50), B: uint8((x + y) * 17), A: 255})
		}
	}
	opSub := opParent.SubImage(image.Rect(1, 1, 7, 5)).(*image.NRGBA)
	rgbaParent := image.NewRGBA(image.Rect(0, 0, 8, 6))
	rgbaParent.SetRGBA(2, 2, color.RGBA{R: 100, G: 50, B: 25, A: 128})
	rgbaParent.SetRGBA(3, 2, color.RGBA{R: 20, G: 200, B: 80, A: 255})
	rgbaSub := rgbaParent.SubImage(image.Rect(2, 2, 6, 5)).(*image.RGBA)
	hdr := radiance.New(3, 1)
	hdr.Set(0, 1.5, 0.4, 0.25, 1)
	hdr.Set(1, 0.65, 2, 0.75, 0.35)

	for _, tc := range []struct {
		name string
		img  image.Image
		want image.Image
	}{
		{"SDR", sdr, sdr},
		{"OpaqueSubimage", opSub, opSub},
		{"RGBASubimage", rgbaSub, rgbaSub},
		{"HDR", hdr, hdr.PQImage()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := EncodeClipboardPNG(tc.img)
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "HDR" {
				if primaries, transfer := radiance.PNGColor(data); primaries != 9 || transfer != 16 {
					t.Fatalf("PNG color tag = (%d, %d), want BT.2020/PQ (9, 16)", primaries, transfer)
				}
			}
			got, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			wb := tc.want.Bounds()
			if got.Bounds().Size() != wb.Size() {
				t.Fatalf("decoded bounds %v, want size %v", got.Bounds(), wb.Size())
			}
			for y := 0; y < wb.Dy(); y++ {
				for x := 0; x < wb.Dx(); x++ {
					p := color.NRGBAModel.Convert(got.At(got.Bounds().Min.X+x, got.Bounds().Min.Y+y))
					want := color.NRGBAModel.Convert(tc.want.At(wb.Min.X+x, wb.Min.Y+y))
					if p != want {
						t.Fatalf("decoded pixel (%d,%d) = %v, want %v", x, y, p, want)
					}
				}
			}
		})
	}
}

func BenchmarkRenderEdited5K(b *testing.B) {
	src := exportBenchmarkImage()
	for _, graded := range []bool{false, true} {
		name := "ungraded"
		recipe := NewRecipe()
		if graded {
			name = "graded"
			recipe.Exposure = 0.35
			recipe.Warmth = -12
			recipe.Clarity = 18
			recipe.Sharpness = 28
			recipe.Vignette = -16
		}
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				RenderEdited(src, recipe, 90, nil)
			}
		})
	}
}

func BenchmarkEncodeClipboardPNG(b *testing.B) {
	img := exportBenchmarkImage()
	for b.Loop() {
		if _, err := EncodeClipboardPNG(img); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkOpaqueExportMatte(b *testing.B) {
	img := exportBenchmarkImage()
	for b.Loop() {
		flattenForJPEG(img, color.RGBA{255, 255, 255, 255})
	}
}

func TestExportMatteSubimage(t *testing.T) {
	parent := image.NewNRGBA(image.Rect(-4, -2, 26, 11))
	for y := parent.Rect.Min.Y; y < parent.Rect.Max.Y; y++ {
		for x := parent.Rect.Min.X; x < parent.Rect.Max.X; x++ {
			parent.SetNRGBA(x, y, color.NRGBA{uint8(x * 9), uint8(y * 7), 137, 255})
		}
	}
	src := parent.SubImage(image.Rect(2, 3, 19, 8)).(*image.NRGBA)
	matte := color.RGBA{27, 93, 161, 255}
	for _, alpha := range []uint8{255, 127, 0} {
		src.SetNRGBA(4, 5, color.NRGBA{17, 41, 231, alpha})
		got := flattenForJPEG(src, matte)
		for y := range src.Rect.Dy() {
			for x := range src.Rect.Dx() {
				p := src.NRGBAAt(src.Rect.Min.X+x, src.Rect.Min.Y+y)
				blend := func(v, bg uint8) uint8 { return uint8((int(v)*int(p.A) + int(bg)*(255-int(p.A)) + 127) / 255) }
				want := color.RGBA{blend(p.R, matte.R), blend(p.G, matte.G), blend(p.B, matte.B), 255}
				if got.RGBAAt(got.Rect.Min.X+x, got.Rect.Min.Y+y) != want {
					t.Fatalf("alpha %d, pixel (%d,%d) differs", alpha, x, y)
				}
			}
		}
	}
}

func BenchmarkLosslessWebPExport(b *testing.B) {
	img := exportBenchmarkImage().SubImage(image.Rect(0, 0, 640, 480))
	for b.Loop() {
		if _, err := EncodeBytes(img, ".webp"); err != nil {
			b.Fatal(err)
		}
	}
}

func exportBenchmarkImage() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 2560, 1700))
	for y := 0; y < img.Rect.Dy(); y++ {
		for x := 0; x < img.Rect.Dx(); x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x / 9), G: uint8(y / 7), B: uint8((x + y) / 8), A: 255})
		}
	}
	return img
}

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
	grader := NewGPUGrader()
	bmp := ui.NewBitmap(src)
	sh, vals, imgs := grader.PopulateShaderInputs(bmp, sz, sz, recipe, 0, false, false, recipe.Crop)

	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			sh.Draw(p, r, shader.Options{
				Values: vals,
				Images: imgs,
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

func TestWYSIWYGFullProPipelineParity(t *testing.T) {
	const w, h = 40, 30
	src := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			src.SetNRGBA(x, y, color.NRGBA{
				R: uint8(40 + (x*5)%190),
				G: uint8(55 + (y*6)%175),
				B: uint8(215 - (x*4)%170),
				A: 255,
			})
		}
	}

	recipe := NewRecipe()
	recipe.Exposure = 0.45
	recipe.Contrast = 18
	recipe.Highlights = -24
	recipe.Shadows = 16
	recipe.Whites = 10
	recipe.Blacks = 8
	recipe.Warmth = 10
	recipe.Tint = -6
	recipe.Dehaze = 14
	recipe.Clarity = 18
	recipe.Sharpness = 28
	recipe.Vibrance = 12
	recipe.Saturation = 8
	recipe.Vignette = -16
	recipe.CurveMaster.AddOrSelectKnot(0.25, 0.20)
	recipe.CurveMaster.AddOrSelectKnot(0.75, 0.82)
	recipe.CurveB.AddOrSelectKnot(0.50, 0.56)
	recipe.HSL[HSLBlue] = HSLShift{Hue: -10, Sat: 16, Lum: -12}
	recipe.HSL[HSLOrange] = HSLShift{Hue: 4, Sat: 10, Lum: 8}
	recipe.StraightenDeg = 18.5
	recipe.PerspectiveV = 14.0
	recipe.PerspectiveH = -10.0
	recipe.Crop = CropRect{Left: 0.1, Top: 0.1, Right: 0.9, Bottom: 0.9}

	exported := RenderEdited(src, recipe, 0, nil)
	outW, outH := exported.Bounds().Dx(), exported.Bounds().Dy()

	grader := NewGPUGrader()
	bmp := ui.NewBitmap(src)
	sh, vals, imgs := grader.PopulateShaderInputs(bmp, w, h, recipe, 0, false, false, recipe.Crop)

	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			sh.Draw(p, r, shader.Options{
				Values: vals,
				Images: imgs,
			})
		})
	}, outW, outH)
	tt.Frame()
	shaderImg := tt.Image()

	maxDiff := 0
	for y := 2; y < outH-2; y++ {
		for x := 2; x < outW-2; x++ {
			e := exported.NRGBAAt(x, y)
			s := shaderImg.RGBAAt(x, y)
			if e.A != 255 || s.A != 255 {
				t.Fatalf("unexpected transparent corner pixel at (%d,%d): export=%+v shader=%+v", x, y, e, s)
			}
			dr := int(math.Abs(float64(e.R) - float64(s.R)))
			dg := int(math.Abs(float64(e.G) - float64(s.G)))
			db := int(math.Abs(float64(e.B) - float64(s.B)))
			if d := max(dr, max(dg, db)); d > maxDiff {
				maxDiff = d
			}
		}
	}
	if maxDiff > 2 {
		t.Fatalf("Full Pro Pipeline WYSIWYG drift = %d/255 (want <= 2)", maxDiff)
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

func TestSaveCopyThroughDirectoryAlias(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "photo.png")
	if err := os.WriteFile(source, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Skipf("directory symlink unavailable: %v", err)
	}
	saved, err := SaveCopyAtomic(source, filepath.Join(alias, "photo.png"), []byte("copy"))
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(source); err != nil || string(data) != "original" {
		t.Fatalf("source changed through directory alias: %q, %v", data, err)
	}
	if data, err := os.ReadFile(saved); err != nil || string(data) != "copy" {
		t.Fatalf("copy missing: %q, %v", data, err)
	}
}

func TestEncodeBytesRejectsUnsupportedAndCompositeNonZeroMinBounds(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 12, 12))
	for _, badExt := range []string{".dng", ".psd", ".foo"} {
		if _, err := EncodeBytesWithQuality(img, badExt, 90); err == nil {
			t.Fatalf("expected EncodeBytesWithQuality(%q) to return an error", badExt)
		}
	}
	for _, goodExt := range []string{"", ".png", ".jpg", ".webp", ".tif", ".bmp", ".avif"} {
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

func TestHQResampleCatmullRomAndAreaDownscaleSharpness(t *testing.T) {
	// 1. Sub-pixel step edge upscaled 4x (20 -> 80): Catmull-Rom (HQResample=1) must produce
	// a noticeably steeper transition slope than plain bilinear (HQResample=0) without wild ringing.
	const srcW, srcH = 20, 12
	stepSrc := image.NewNRGBA(image.Rect(0, 0, srcW, srcH))
	for y := 0; y < srcH; y++ {
		for x := 0; x < srcW; x++ {
			v := uint8(32)
			if x >= srcW/2 {
				v = 224
			}
			stepSrc.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}

	renderWithHQ := func(img *image.NRGBA, outW, outH int, hq bool) *image.RGBA {
		grader := NewGPUGrader()
		bmp := ui.NewBitmap(img)
		rec := NewRecipe()
		sh, vals, imgs := grader.PopulateShaderInputs(bmp, img.Bounds().Dx(), img.Bounds().Dy(), rec, 0, false, false, rec.Crop)
		SetHQResample(vals, hq)
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
				sh.Draw(p, r, shader.Options{Values: vals, Images: imgs})
			})
		}, outW, outH)
		tt.Frame()
		return tt.Image()
	}

	const upW, upH = 80, 24
	bilinUp := renderWithHQ(stepSrc, upW, upH, false)
	hqUp := renderWithHQ(stepSrc, upW, upH, true)

	midY := upH / 2
	// Directly adjacent to the step center (x=39 vs x=40), Catmull-Rom has steeper gradient than bilinear
	bilinJump := int(bilinUp.RGBAAt(41, midY).R) - int(bilinUp.RGBAAt(38, midY).R)
	hqJump := int(hqUp.RGBAAt(41, midY).R) - int(hqUp.RGBAAt(38, midY).R)
	if hqJump <= bilinJump {
		t.Fatalf("expected HQ Catmull-Rom upscale edge jump (%d) > bilinear jump (%d)", hqJump, bilinJump)
	}
	for x := 0; x < upW; x++ {
		px := hqUp.RGBAAt(x, midY)
		if px.A != 255 || px.R < 26 || px.R > 230 {
			t.Fatalf("unexpected halo/alpha out of anti-ringing bounds at x=%d: %+v", x, px)
		}
	}

	// 2. 3x downscale (48x24 -> 16x8) of a 1px bright vertical line at x=25 (which single-tap bilinear
	// completely misses or attenuates unevenly): 16-tap footprint filter must capture energy cleanly.
	fineSrc := image.NewNRGBA(image.Rect(0, 0, 48, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 48; x++ {
			v := uint8(20)
			if x == 25 {
				v = 250
			}
			fineSrc.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}
	hqDown := renderWithHQ(fineSrc, 16, 8, true)
	maxLineR := uint8(0)
	for x := 0; x < 16; x++ {
		if r := hqDown.RGBAAt(x, 4).R; r > maxLineR {
			maxLineR = r
		}
	}
	if maxLineR <= 40 {
		t.Fatalf("expected 16-tap area downscale to preserve 1px bright feature energy (got max R=%d)", maxLineR)
	}

	// 3. Typical Fit-mode ~1.8x downscale (72x24 -> 40x14) of a high-contrast step edge through
	// the lightweight viewer presentation shader (present.kage): 16-tap Lanczos-2 / Catmull-Rom
	// downscaling (HQResample=1) must keep a crisper edge transition than plain bilinear (HQResample=0)
	// with zero ringing outside anti-ringing bounds.
	renderPresent := func(img *image.NRGBA, outW, outH int, hq bool) *image.RGBA {
		grader := NewGPUGrader()
		bmp := ui.NewBitmap(img)
		sh, vals, imgs := grader.PopulatePresentInputs(bmp, 0, false, false, false, hq, FullCrop())
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
				sh.Draw(p, r, shader.Options{Values: vals, Images: imgs})
			})
		}, outW, outH)
		tt.Frame()
		return tt.Image()
	}
	fitSrc := image.NewNRGBA(image.Rect(0, 0, 72, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 72; x++ {
			v := uint8(28)
			if x >= 36 {
				v = 228
			}
			fitSrc.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}
	bilinFit := renderPresent(fitSrc, 40, 14, false)
	hqFit := renderPresent(fitSrc, 40, 14, true)
	bilinEdge := int(bilinFit.RGBAAt(20, 7).R) - int(bilinFit.RGBAAt(19, 7).R)
	hqEdge := int(hqFit.RGBAAt(20, 7).R) - int(hqFit.RGBAAt(19, 7).R)
	if hqEdge <= bilinEdge {
		t.Fatalf("expected 1.8x HQ present downscale edge contrast (%d) > bilinear (%d)", hqEdge, bilinEdge)
	}
	for x := 0; x < 40; x++ {
		px := hqFit.RGBAAt(x, 7)
		if px.A != 255 || px.R < 18 || px.R > 238 {
			t.Fatalf("unexpected 1.8x present downscale halo/alpha out of bounds at x=%d: %+v", x, px)
		}
	}
}

func TestHDRPresentShaderMatchesGradeShader(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: uint8(100 + x*3), G: uint8(110 + y*2), B: 140, A: 255})
		}
	}
	bmp := ui.NewBitmap(src)
	renderWith := func(useHDRPresent bool) *image.RGBA {
		g := NewGPUGrader()
		g.FloatMode = 3
		g.CICPPrimaries = 9
		g.CICPTransfer = 16
		var sh *shader.Shader
		var vals *shader.Values
		var imgs [4]*ui.Bitmap
		if useHDRPresent {
			sh, vals, imgs = g.PopulateHDRPresentInputs(bmp, 0, false, false, false, true, FullCrop())
		} else {
			rec := NewRecipe()
			sh, vals, imgs = g.PopulateShaderInputs(bmp, 32, 32, rec, 0, false, false, FullCrop())
			SetHQResample(vals, true)
		}
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
				sh.Draw(p, r, shader.Options{Values: vals, Images: imgs})
			})
		}, 20, 20)
		tt.Frame()
		return tt.Image()
	}
	got := renderWith(true)
	want := renderWith(false)
	for y := 0; y < 20; y++ {
		for x := 0; x < 20; x++ {
			a, b := got.RGBAAt(x, y), want.RGBAAt(x, y)
			dr := int(a.R) - int(b.R)
			dg := int(a.G) - int(b.G)
			db := int(a.B) - int(b.B)
			if dr < -1 || dr > 1 || dg < -1 || dg > 1 || db < -1 || db > 1 || a.A != b.A {
				t.Fatalf("hdr_present vs grade mismatch at (%d,%d): got=%+v want=%+v", x, y, a, b)
			}
		}
	}
}

func TestEncodeClipboardPNGMultiStripBitExact(t *testing.T) {
	const w, h = 360, 220
	parentNRGBA := image.NewNRGBA(image.Rect(-5, -3, w+7, h+5))
	parentRGBA := image.NewRGBA(image.Rect(-5, -3, w+7, h+5))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			a := uint8(255)
			if (x+y)%17 == 0 {
				a = 0
			} else if (x*3+y)%13 == 0 {
				a = uint8(1 + (x*11+y*7)%254)
			}
			nr := color.NRGBA{R: uint8((x*3 + y) % 256), G: uint8((x + y*5) % 256), B: uint8((x*7 + y*2) % 256), A: a}
			parentNRGBA.SetNRGBA(x, y, nr)
			parentRGBA.SetRGBA(x, y, color.RGBAModel.Convert(nr).(color.RGBA))
		}
	}
	subNRGBA := parentNRGBA.SubImage(image.Rect(0, 0, w, h)).(*image.NRGBA)
	subRGBA := parentRGBA.SubImage(image.Rect(0, 0, w, h)).(*image.RGBA)
	opaqueNRGBA := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			opaqueNRGBA.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: uint8(x + y), A: 255})
		}
	}
	for _, tc := range []struct {
		name string
		img  image.Image
	}{
		{"nrgba_opaque_multistrip", opaqueNRGBA},
		{"nrgba_alpha_subimage_multistrip", subNRGBA},
		{"rgba_alpha_subimage_multistrip", subRGBA},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fastData, err := EncodeClipboardPNG(tc.img)
			if err != nil {
				t.Fatalf("EncodeClipboardPNG failed: %v", err)
			}
			var stdBuf bytes.Buffer
			if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&stdBuf, tc.img); err != nil {
				t.Fatalf("stdlib png encode failed: %v", err)
			}
			gotImg, err := png.Decode(bytes.NewReader(fastData))
			if err != nil {
				t.Fatalf("decode fast PNG failed: %v", err)
			}
			wantImg, err := png.Decode(bytes.NewReader(stdBuf.Bytes()))
			if err != nil {
				t.Fatalf("decode std PNG failed: %v", err)
			}
			if gotImg.Bounds() != wantImg.Bounds() {
				t.Fatalf("bounds mismatch: %v vs %v", gotImg.Bounds(), wantImg.Bounds())
			}
			b := wantImg.Bounds()
			for y := b.Min.Y; y < b.Max.Y; y++ {
				for x := b.Min.X; x < b.Max.X; x++ {
					gc := color.NRGBAModel.Convert(gotImg.At(x, y)).(color.NRGBA)
					wc := color.NRGBAModel.Convert(wantImg.At(x, y)).(color.NRGBA)
					if gc != wc {
						t.Fatalf("pixel (%d,%d) mismatch: got %+v want %+v", x, y, gc, wc)
					}
				}
			}
		})
	}
}
