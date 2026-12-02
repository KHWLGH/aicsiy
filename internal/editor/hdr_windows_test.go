//go:build windows && aicsiy_hdrtest

package editor_test

import (
	"testing"

	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

func TestNativeHDRLiveEdit(t *testing.T) {
	const side = 24
	src := radiance.New(side, side)
	for i := range src.R {
		src.Set(i, 4, 4, 4, 1)
	}
	asset := decoder.AssetFromImage("", decoder.FormatEXR, "EXR", 0, src)
	g := editor.NewGPUGrader()
	g.FloatMode = 2
	rec := editor.NewRecipe()
	rec.SplitCompare = true
	rec.Exposure = -2
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			sh, values, imgs := g.PopulateShaderInputs(asset.FloatBitmap(1), side, side, rec, 0, false, false, rec.Crop)
			sh.Draw(p, r, shader.Options{Values: values, Images: imgs})
			p.Fill(ui.Rect{W: 2, H: 4}, ui.RGB(128, 128, 128), 0)
		})
	}, side, side)
	capTester, ok := any(tt).(interface{ CaptureFloat() ([]uint16, error) })
	if !ok {
		t.Skip("run with -modfile build/go.hdr.mod to test D3D11 FP16 swapchain readback")
	}
	for _, exposure := range []float64{-2, -1} {
		rec.Exposure = exposure
		tt.Frame()
		row, err := capTester.CaptureFloat()
		if err != nil {
			t.Fatal(err)
		}
		edited := 1.
		if exposure == -1 {
			edited = 2
		}
		for x, want := range map[int]float64{0: .21586, 6: 4 * 203. / 80, 18: edited * 203 / 80} {
			got := int(row[x*4])
			exp := int(radiance.Half(float32(want)))
			if got < exp-8 || got > exp+8 {
				t.Fatalf("EV=%v x=%d expected FP16 %#x got %#x", exposure, x, exp, got)
			}
		}
	}
}
