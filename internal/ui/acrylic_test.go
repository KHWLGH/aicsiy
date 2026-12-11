package ui

import (
	"image/color"
	"testing"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

// TestFluentAcrylicAllModesAndLegibility verifies the core optical invariants of the
// Fluent 2 Acrylic overlay material across BgMica, BgAmbient, and BgDarkroom:
//   - WCAG AA (>= 4.5:1) white-text legibility even over a 100% pure white photo
//   - Hue-preserving W3C Luminosity blend over vivid colors (green / blue / warm amber)
//   - Visible frosted elevation + subtle micro-grain over darkroom charcoal (BgDarkroom)
//   - Clean degradation when ReduceTransparency is active
func TestFluentAcrylicAllModesAndLegibility(t *testing.T) {
	renderOver := func(bg app.BgStyle, vib bool, backdrop myui.Color, kind acrylicKind) (*AppUI, color.NRGBA, float64) {
		st := app.NewState(&fakeHost{})
		st.SetBgStyle(bg)
		uiApp := NewAppUI(st)
		uiApp.hasOSMaterial = vib && bg == app.BgMica

		var usedShader bool
		tt := myui.NewTester(func(c *myui.Context) {
			c.Root().Background(backdrop)
			panel := myui.Box(c.Key("acrylic-sample")).Absolute().Left(20).Top(20).Size(100, 70).Radius(RadiusModal)
			m := uiApp.acrylic(kind, false, false)
			m.ForceShader = true
			panel.Material(acrylicProbeMaterial{inner: m, onPaint: func(p *myui.Painter) {
				usedShader = acrylicShaderReady(p) || !precompiledAcrylicBuild
			}})
		}, 140, 110)
		tt.SetVibrancy(vib)
		tt.Frame()

		img := tt.Image()
		// Average center patch (excluding edges/rim) & compute pixel-to-pixel luma variance for grain check.
		var sumR, sumG, sumB, sumL, sumL2 float64
		var n int
		for y := 36; y < 74; y++ {
			for x := 36; x < 104; x++ {
				px := pixelNRGBA(img, x, y)
				sumR += float64(px.R)
				sumG += float64(px.G)
				sumB += float64(px.B)
				l := (0.2126*float64(px.R) + 0.7152*float64(px.G) + 0.0722*float64(px.B)) / 255.0
				sumL += l
				sumL2 += l * l
				n++
			}
		}
		mean := color.NRGBA{
			R: uint8(sumR / float64(n)),
			G: uint8(sumG / float64(n)),
			B: uint8(sumB / float64(n)),
			A: 255,
		}
		meanL := sumL / float64(n)
		variance := max(sumL2/float64(n)-meanL*meanL, 0)
		if !usedShader {
			variance = -1
		}
		return uiApp, mean, variance
	}

	whiteText := color.NRGBA{R: 243, G: 243, B: 245, A: 255}

	// 1. Pure white backdrop -> white text contrast MUST remain >= 4.5:1 (WCAG AA) in every mode
	for _, tc := range []struct {
		name string
		bg   app.BgStyle
		vib  bool
	}{
		{"BgMica", app.BgMica, true},
		{"BgAmbient", app.BgAmbient, false},
		{"BgDarkroom", app.BgDarkroom, false},
	} {
		_, mean, _ := renderOver(tc.bg, tc.vib, myui.RGB(255, 255, 255), acrylicFlyout)
		cr := wcagContrast(whiteText, mean)
		if cr < 4.5 {
			t.Fatalf("%s over pure white: contrast %.2f < 4.5 (mean=%v)", tc.name, cr, mean)
		}
	}

	// 2. Hue preservation over vivid green, blue, and warm sunset orange in BgAmbient & BgDarkroom
	for _, bg := range []app.BgStyle{app.BgAmbient, app.BgDarkroom} {
		_, greenMean, greenVar := renderOver(bg, false, myui.RGB(60, 175, 50), acrylicFlyout)
		if greenVar >= 0 && int(greenMean.G) <= int(greenMean.R)+12 {
			t.Fatalf("bg=%v over green failed to preserve emerald hue: mean=%v", bg, greenMean)
		}
		_, blueMean, blueVar := renderOver(bg, false, myui.RGB(45, 115, 225), acrylicFlyout)
		if blueVar >= 0 && int(blueMean.B) <= int(blueMean.R)+12 {
			t.Fatalf("bg=%v over blue failed to preserve sapphire hue: mean=%v", bg, blueMean)
		}
		_, warmMean, warmVar := renderOver(bg, false, myui.RGB(235, 130, 35), acrylicFlyout)
		if warmVar >= 0 && int(warmMean.R) <= int(warmMean.B)+14 {
			t.Fatalf("bg=%v over sunset orange failed to preserve warm hue: mean=%v", bg, warmMean)
		}
	}

	// 3. Darkroom elevation + micro-grain: floating flyout over #18181A visibly lifts above background
	darkBg := myui.RGB(24, 24, 26)
	_, darkMean, darkVar := renderOver(app.BgDarkroom, false, darkBg, acrylicFlyout)
	if darkVar >= 0 {
		if darkMean.R <= 34 || darkMean.G <= 34 || darkMean.B <= 36 {
			t.Fatalf("BgDarkroom flyout did not elevate cleanly above darkroom #18181A: mean=%v", darkMean)
		}
		if darkVar < 1e-6 {
			t.Fatalf("expected non-zero acrylic micro-grain variance over BgDarkroom, got %g", darkVar)
		}
	}
}

type acrylicProbeMaterial struct {
	inner   acrylicMaterial
	onPaint func(*myui.Painter)
}

func (m acrylicProbeMaterial) PaintMaterial(p *myui.Painter, box myui.Rect, radii [4]float32) {
	if m.onPaint != nil {
		m.onPaint(p)
	}
	m.inner.PaintMaterial(p, box, radii)
}
