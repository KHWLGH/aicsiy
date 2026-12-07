package editor_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

func TestHDRPNGExposureAndRoundTrip(t *testing.T) {
	src := radiance.New(3, 1)
	for i, v := range []float64{.18, 1, 4} {
		src.Set(i, v, v, v, .75)
	}
	rec := editor.NewRecipe()
	rec.Exposure = -1
	out := editor.RenderOutput(src, rec, 0, nil)
	data, err := editor.EncodeBytes(out, ".png")
	if err != nil {
		t.Fatal(err)
	}
	if prim, tr := radiance.PNGColor(data); prim != 9 || tr != 16 || data[24] != 16 {
		t.Fatal("expected BT.2020/PQ at 16 bits")
	}
	path := filepath.Join(t.TempDir(), "export.png")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	img, _, err := decoder.DecodeSource(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []float64{.09, .5, 2} {
		r, g, b, a := img.(*radiance.Image).Straight(i)
		if math.Abs(r-want) > .001 || math.Abs(g-want) > .001 || math.Abs(b-want) > .001 || math.Abs(a-.75) > .0001 {
			t.Fatalf("pixel %d: %f %f %f %f", i, r, g, b, a)
		}
	}
	asset, err := decoder.Decode(context.Background(), path)
	if err != nil || !asset.IsHDR() || !asset.HasPrecision() {
		t.Fatalf("missing HDR display source: %v", err)
	}
	if asset.Linear != nil {
		t.Fatal("expected CICP PNG to stay integer-backed without CPU float32 planes")
	}
}

func TestHighDepthGeometryPNG(t *testing.T) {
	img := image.NewGray16(image.Rect(0, 0, 1024, 1))
	for x := 0; x < 1024; x++ {
		img.SetGray16(x, 0, color.Gray16{Y: uint16(x * 64)})
	}
	rec := editor.NewRecipe()
	rec.FlipH = true
	out := editor.RenderOutput(img, rec, 0, nil)
	data, err := editor.EncodeBytes(out, ".png")
	if err != nil {
		t.Fatal(err)
	}
	read, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for x := 0; x < 1024; x++ {
		r, _, _, _ := read.At(x, 0).RGBA()
		if r != uint32((1023-x)*64) {
			t.Fatalf("lost precision at sample %d: %d", x, r)
		}
	}
}

func TestHDRShaderSplitExposure(t *testing.T) {
	const side = 16
	src := radiance.New(side, side)
	for i := range src.R {
		src.Set(i, 4, 4, 4, 1)
	}
	asset := decoder.AssetFromImage("", decoder.FormatEXR, "EXR", 0, src)
	g := editor.NewGPUGrader()
	g.HDRInput = true
	rec := editor.NewRecipe()
	rec.SplitCompare = true
	rec.Exposure = -2
	sh, values, imgs := g.PopulateShaderInputs(asset.ProofBitmap(1), side, side, rec, 0, false, false, rec.Crop)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) { sh.Draw(p, r, shader.Options{Values: values, Images: imgs}) })
	}, side, side)
	tt.Frame()
	for x, light := range map[int]float64{3: 4, 12: 1} {
		want, _, _ := radiance.SDR(light, light, light)
		got := tt.Image().RGBAAt(x, 8)
		if math.Abs(float64(got.R)-want*255) > 3 {
			t.Fatalf("x=%d: shader returned %v, want %.1f", x, got, want*255)
		}
	}
}

func TestGPUShaderCICPPQDirectDecode(t *testing.T) {
	const side = 16
	pq16 := image.NewNRGBA64(image.Rect(0, 0, side, side))
	code := uint16(radiance.ToPQ(4.0)*65535 + 0.5)
	for y := 0; y < side; y++ {
		for x := 0; x < side; x++ {
			pq16.SetNRGBA64(x, y, color.NRGBA64{R: code, G: code, B: code, A: 65535})
		}
	}
	asset := decoder.AssetFromCICP("", decoder.FormatPNG, "PNG", 0, pq16, 9, 16)
	g := editor.NewGPUGrader()
	g.HDRInput = true
	g.CICPPrimaries = asset.CICPPrimaries
	g.CICPTransfer = asset.CICPTransfer
	rec := editor.NewRecipe()
	rec.SplitCompare = true
	rec.Exposure = -2
	sh, values, imgs := g.PopulateShaderInputs(asset.ProofBitmap(1), side, side, rec, 0, false, false, rec.Crop)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) { sh.Draw(p, r, shader.Options{Values: values, Images: imgs}) })
	}, side, side)
	tt.Frame()
	for x, light := range map[int]float64{3: 4, 12: 1} {
		want, _, _ := radiance.SDR(light, light, light)
		got := tt.Image().RGBAAt(x, 8)
		if math.Abs(float64(got.R)-want*255) > 4 {
			t.Fatalf("CICP PQ x=%d: shader returned %v, want %.1f", x, got, want*255)
		}
	}
}

func TestAnnotationTransformsAndHDRMosaicPreservation(t *testing.T) {
	// 1. AnnotationStack RotateCW / RotateCCW / FlipHoriz / FlipVert exact round-trips
	var stack editor.AnnotationStack
	stack.Items = []editor.Annotation{
		{
			Kind:   editor.AnnotateArrow,
			X0:     0.2,
			Y0:     0.3,
			X1:     0.7,
			Y1:     0.8,
			Points: [][2]float64{{0.1, 0.4}},
			Strokes: [][][2]float64{
				{{0.25, 0.75}, {0.6, 0.9}},
			},
			ErasePaths: []editor.EraserStroke{
				{Radius: 0.02, Points: [][2]float64{{0.4, 0.2}}},
			},
		},
	}
	orig := stack.Clone()
	stack.RotateCW()
	// (0.2, 0.3) -> (1-0.3, 0.2) = (0.7, 0.2)
	if math.Abs(stack.Items[0].X0-0.7) > 1e-9 || math.Abs(stack.Items[0].Y0-0.2) > 1e-9 {
		t.Fatalf("RotateCW anchor mismatch: got (%.3f, %.3f)", stack.Items[0].X0, stack.Items[0].Y0)
	}
	if math.Abs(stack.Items[0].ErasePaths[0].Points[0][0]-0.8) > 1e-9 || math.Abs(stack.Items[0].ErasePaths[0].Points[0][1]-0.4) > 1e-9 {
		t.Fatalf("RotateCW erasePath mismatch: got %+v", stack.Items[0].ErasePaths[0].Points[0])
	}
	stack.RotateCCW()
	if !editor.AnnotationsEqual(stack.Items, orig.Items) {
		t.Fatalf("RotateCW+RotateCCW must restore original annotations")
	}
	stack.FlipHoriz()
	if math.Abs(stack.Items[0].X0-0.8) > 1e-9 || math.Abs(stack.Items[0].Y0-0.3) > 1e-9 {
		t.Fatalf("FlipHoriz anchor mismatch: got (%.3f, %.3f)", stack.Items[0].X0, stack.Items[0].Y0)
	}
	stack.FlipHoriz()
	stack.FlipVert()
	if math.Abs(stack.Items[0].X0-0.2) > 1e-9 || math.Abs(stack.Items[0].Y0-0.7) > 1e-9 {
		t.Fatalf("FlipVert anchor mismatch: got (%.3f, %.3f)", stack.Items[0].X0, stack.Items[0].Y0)
	}
	stack.FlipVert()
	if !editor.AnnotationsEqual(stack.Items, orig.Items) {
		t.Fatalf("double FlipHoriz/FlipVert must restore original annotations")
	}

	// 2. HDR linear mosaic MUST preserve >1.0 scene-linear highlight headroom (never crush via Reinhard!)
	hdr := radiance.New(64, 64)
	for i := range hdr.R {
		hdr.Set(i, 4.0, 2.0, 0.5, 1.0)
	}
	mosaic := editor.Annotation{
		Kind:        editor.AnnotateMosaic,
		MosaicShape: editor.MosaicShapeRect,
		MosaicMode:  editor.MosaicBlur,
		X0:          0.1,
		Y0:          0.1,
		X1:          0.9,
		Y1:          0.9,
		Width:       0.015,
	}
	out := editor.RenderOutput(hdr, editor.NewRecipe(), 0, []editor.Annotation{mosaic})
	radOut, ok := out.(*radiance.Image)
	if !ok {
		t.Fatalf("expected *radiance.Image output for HDR mosaic, got %T", out)
	}
	r, g, b, a := radOut.Straight(32*64 + 32)
	if r < 3.5 || g < 1.8 || b < 0.4 || math.Abs(a-1.0) > 1e-4 {
		t.Fatalf("HDR mosaic crushed linear highlights: got (%.3f, %.3f, %.3f, %.3f), want ~(4, 2, 0.5, 1)", r, g, b, a)
	}
}
