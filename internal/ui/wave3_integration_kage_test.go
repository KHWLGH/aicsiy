//go:build !aicsiy_precompiled_shaders

package ui

import (
	"image"
	"image/color"
	"math"
	"path/filepath"
	"testing"

	"aicsiy/internal/app"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/radiance"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

func TestWave3IntegrationDisplayICCLUTShaderPixelParity(t *testing.T) {
	prevColor := radiance.ColorManagementEnabled()
	prevFloat := radiance.SetFloatSwapChainActive(false)
	prevDisp := radiance.DisplayICCProfile()
	t.Cleanup(func() {
		radiance.SetColorManagementEnabled(prevColor)
		radiance.SetFloatSwapChainActive(prevFloat)
		if prevDisp != nil {
			radiance.SetDisplayICCProfile(prevDisp.Raw)
		} else {
			radiance.SetDisplayICCProfile(nil)
		}
	})

	radiance.SetColorManagementEnabled(true)
	radiance.SetFloatSwapChainActive(false)
	if !radiance.SetDisplayICCProfile(buildTestWideGamutDisplayICC()) {
		t.Fatal("failed to activate synthetic wide-gamut Display ICC profile")
	}

	host := &fakeHost{}
	st := app.NewState(host)
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		uiApp.clearAllGraderDisplayICCLUTs()
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})

	applyOnce := func(r, g, b uint8) (uint8, uint8, uint8) {
		im := image.NewRGBA(image.Rect(0, 0, 1, 1))
		im.SetRGBA(0, 0, color.RGBA{R: r, G: g, B: b, A: 255})
		radiance.ApplyICCBytes(im, nil)
		c := im.RGBAAt(0, 0)
		return c.R, c.G, c.B
	}
	onceR, onceG, onceB := applyOnce(235, 80, 40)
	twiceR, twiceG, twiceB := applyOnce(onceR, onceG, onceB)

	renderViaPresent := func(g *editor.GPUGrader, bmp *myui.Bitmap) color.RGBA {
		sh, vals, imgs := g.PopulatePresentInputs(bmp, 0, false, false, false, false, editor.FullCrop())
		tt := myui.NewTester(func(c *myui.Context) {
			myui.Box(c).Fill().Draw(func(p *myui.Painter, r myui.Rect) {
				sh.Draw(p, r, shader.Options{Values: vals, Images: imgs})
			})
		}, 16, 16)
		tt.Frame()
		return tt.Image().RGBAAt(8, 8)
	}

	// 1. CPU-baked SDR PNG -> shader receives HasDisplayLUT=0 -> rendered output matches single-applied ICC (never double!).
	dir := t.TempDir()
	sdrPath := filepath.Join(dir, "solid_sdr_shader.png")
	writeTestPNG(t, sdrPath, 16, 16, color.RGBA{R: 235, G: 80, B: 40, A: 255})
	sdrAsset, err := decoder.Decode(t.Context(), sdrPath)
	if err != nil {
		t.Fatalf("decode SDR PNG: %v", err)
	}
	defer sdrAsset.Close()

	sdrSel := selectGraderInput(sdrAsset, editor.NewRecipe(), true, false, false, false, 1.0, 1.0)
	uiApp.syncGraderDisplayICCLUT(uiApp.grader, sdrAsset, sdrSel)
	gotSDR := renderViaPresent(uiApp.grader, sdrSel.bmp)
	if math.Abs(float64(gotSDR.R)-float64(onceR)) > 2 ||
		math.Abs(float64(gotSDR.G)-float64(onceG)) > 2 ||
		math.Abs(float64(gotSDR.B)-float64(onceB)) > 2 {
		t.Fatalf("SDR shader output drifted (double ICC risk!): got=%+v want single=(%d,%d,%d) double=(%d,%d,%d)",
			gotSDR, onceR, onceG, onceB, twiceR, twiceG, twiceB)
	}

	// 2. Un-baked Linear HDR EXR on wide-gamut SDR monitor -> shader enables 33^3 Display ICC LUT ->
	//    rendered output matches single-applied Display ICC instead of raw unmanaged sRGB!
	linImg := radiance.New(16, 16)
	for i := range linImg.R {
		linImg.Set(i, 2.0, 0.25, 0.08, 1.0)
	}
	hdrToneMappedSRGB := radiance.ToSDRRGBA(linImg).RGBAAt(8, 8)
	wantHDRR, wantHDRG, wantHDRB := applyOnce(hdrToneMappedSRGB.R, hdrToneMappedSRGB.G, hdrToneMappedSRGB.B)
	if math.Abs(float64(wantHDRR)-float64(hdrToneMappedSRGB.R)) < 8 {
		t.Fatalf("expected wide-gamut Display ICC to measurably transform HDR tonemapped sRGB %+v -> (%d,%d,%d)",
			hdrToneMappedSRGB, wantHDRR, wantHDRG, wantHDRB)
	}

	hdrAsset := decoder.AssetFromImage("test_shader.exr", decoder.FormatEXR, "OpenEXR", 1024, linImg)
	defer hdrAsset.Close()

	hdrSDRSel := selectGraderInput(hdrAsset, editor.NewRecipe(), true, false, false, false, 1.0, 1.0)
	uiApp.syncGraderDisplayICCLUT(uiApp.grader, hdrAsset, hdrSDRSel)
	gotHDR := renderViaPresent(uiApp.grader, hdrSDRSel.bmp)
	if math.Abs(float64(gotHDR.R)-float64(wantHDRR)) > 3 ||
		math.Abs(float64(gotHDR.G)-float64(wantHDRG)) > 3 ||
		math.Abs(float64(gotHDR.B)-float64(wantHDRB)) > 3 {
		t.Fatalf("HDR-on-SDR GPU DisplayICCLUT pixel parity mismatch: got=%+v want=(%d,%d,%d) rawSRGB=%+v",
			gotHDR, wantHDRR, wantHDRG, wantHDRB, hdrToneMappedSRGB)
	}
}
