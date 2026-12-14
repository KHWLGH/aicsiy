package ui

import (
	"image/color"
	"testing"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

// TestFluentAcrylicAllModesAndLegibility verifies the optical invariants of the
// transient Fluent 2 matte-translucent overlay material across Dark and Light themes:
//   - WCAG AA (>= 4.5:1) text legibility even over extreme white (Dark) or black (Light) photos
//   - Hue-preserving W3C Luminosity blend over vivid colors in Dark mode
//   - Visible elevation + subtle micro-grain over neutral darkroom charcoal (#18181A)
func TestFluentAcrylicAllModesAndLegibility(t *testing.T) {
	renderOver := func(mode app.ThemeMode, backdrop myui.Color, kind acrylicKind) (*AppUI, color.NRGBA, float64) {
		st := app.NewState(&fakeHost{})
		st.SetThemeMode(mode)
		uiApp := NewAppUI(st)

		var usedShader bool
		tt := myui.NewTester(func(c *myui.Context) {
			uiApp.syncActiveAccent(c)
			c.Root().Background(backdrop)
			panel := myui.Box(c.Key("acrylic-sample")).Absolute().Left(20).Top(20).Size(100, 70).Radius(RadiusModal)
			m := uiApp.acrylic(kind, false, false)
			m.ForceShader = true
			panel.Material(acrylicProbeMaterial{inner: m, onPaint: func(p *myui.Painter) {
				usedShader = acrylicShaderReady(p) || !precompiledAcrylicBuild
			}})
		}, 140, 110)
		tt.Frame()

		img := tt.Image()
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
	darkText := color.NRGBA{R: 24, G: 24, B: 27, A: 255}

	// 1. Dark mode over pure white backdrop -> white text contrast MUST remain >= 4.5:1 (WCAG AA)
	_, darkOverWhite, _ := renderOver(app.ThemeDark, myui.RGB(255, 255, 255), acrylicFlyout)
	if cr := wcagContrast(whiteText, darkOverWhite); cr < 4.5 {
		t.Fatalf("ThemeDark flyout over pure white: contrast %.2f < 4.5 (mean=%v)", cr, darkOverWhite)
	}

	// 2. Light mode over pure black backdrop -> dark text contrast MUST remain >= 4.5:1 (WCAG AA)
	_, lightOverBlack, _ := renderOver(app.ThemeLight, myui.RGB(0, 0, 0), acrylicFlyout)
	if cr := wcagContrast(darkText, lightOverBlack); cr < 4.5 {
		t.Fatalf("ThemeLight flyout over pure black: contrast %.2f < 4.5 (mean=%v)", cr, lightOverBlack)
	}

	// 3. Hue preservation over vivid green, blue, and warm sunset orange in Dark mode
	_, greenMean, greenVar := renderOver(app.ThemeDark, myui.RGB(60, 175, 50), acrylicFlyout)
	if greenVar >= 0 && int(greenMean.G) <= int(greenMean.R)+12 {
		t.Fatalf("ThemeDark over green failed to preserve emerald hue: mean=%v", greenMean)
	}
	_, blueMean, blueVar := renderOver(app.ThemeDark, myui.RGB(45, 115, 225), acrylicFlyout)
	if blueVar >= 0 && int(blueMean.B) <= int(blueMean.R)+12 {
		t.Fatalf("ThemeDark over blue failed to preserve sapphire hue: mean=%v", blueMean)
	}
	_, warmMean, warmVar := renderOver(app.ThemeDark, myui.RGB(235, 130, 35), acrylicFlyout)
	if warmVar >= 0 && int(warmMean.R) <= int(warmMean.B)+14 {
		t.Fatalf("ThemeDark over sunset orange failed to preserve warm hue: mean=%v", warmMean)
	}

	// 4. Darkroom elevation + micro-grain: floating flyout over #18181A visibly lifts above background
	darkBg := myui.RGB(24, 24, 26)
	_, darkMean, darkVar := renderOver(app.ThemeDark, darkBg, acrylicFlyout)
	if darkVar >= 0 {
		if darkMean.R <= 34 || darkMean.G <= 34 || darkMean.B <= 36 {
			t.Fatalf("ThemeDark flyout did not elevate cleanly above #18181A: mean=%v", darkMean)
		}
		if darkVar < 1e-6 {
			t.Fatalf("expected non-zero acrylic micro-grain variance over #18181A, got %g", darkVar)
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
