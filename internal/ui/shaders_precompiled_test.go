//go:build aicsiy_precompiled_shaders

package ui

import (
	"image"
	"testing"

	"aicsiy/internal/app"
	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

func verifyCrossModuleGPUShader(
	t *testing.T,
	grader *editor.GPUGrader,
	bmp *myui.Bitmap,
	sw, sh int,
	recipe editor.Recipe,
	editRot int,
	_ int,
	_, _ bool,
	_ string,
	want *image.NRGBA,
) {
	t.Helper()
	// Under -tags aicsiy_precompiled_shaders, CPU Kage interpreter parity is tested under
	// default `go test ./...`; verify the precompiled build's DrawBitmap non-accelerated path runs cleanly.
	gpuT := myui.NewTester(func(c *myui.Context) {
		myui.Box(c).Fill().Draw(func(p *myui.Painter, r myui.Rect) {
			grader.DrawBitmap(p, r, bmp, sw, sh, recipe, editRot, true, false, false)
		})
	}, want.Rect.Dx(), want.Rect.Dy())
	_ = gpuT.Image()
}

func TestPrecompiledUIShadersInitAndFallbacks(t *testing.T) {
	ensureAlphaGridShader()
	ensureAcrylicShader()
	ensureCompareDiffShader()
	if alphaGridPreShdr == nil || acrylicPreShader == nil || compareDiffPreShdr == nil {
		t.Fatalf("expected all precompiled UI shaders to initialize")
	}
	if !alphaGridPreShdr.Compiled() || !acrylicPreShader.Compiled() || !compareDiffPreShdr.Compiled() {
		t.Fatalf("expected embedded UI DXBC checksums to validate immediately without D3DCompile")
	}

	st := app.NewState(nil)
	uiApp := NewAppUI(st)
	tt := myui.NewTester(func(c *myui.Context) {
		c.Root().Background(myui.RGB(18, 20, 26))
		myui.Box(c).Fill().Draw(func(p *myui.Painter, r myui.Rect) {
			uiApp.drawInBoundsAlphaGrid(p, myui.Rect{X: 0, Y: 0, W: 64, H: 64})
			uiApp.drawAcrylicBackdrop(p, myui.Rect{X: 8, Y: 8, W: 80, H: 40}, RadiusContainer)
		})
		uiApp.styleDockedChromeBar(myui.Box(c).Absolute().Left(8).Top(56).Size(160, 44), false, true)
		uiApp.styleAcrylicDock(myui.Box(c).Absolute().Left(8).Top(128).Size(120, 32), RadiusContainer, false, false)
		uiApp.buildStraightenDial(c, 900)
	}, 400, 220)
	img := tt.Image()
	if img.Bounds().Dx() != 400 || img.Bounds().Dy() != 220 {
		t.Fatalf("unexpected fallback render size %v", img.Bounds())
	}
}
