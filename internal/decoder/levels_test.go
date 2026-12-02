package decoder

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMinificationIntegratesAcrossAllStripePhases(t *testing.T) {
	for phase := 0; phase < 4; phase++ {
		img := image.NewRGBA(image.Rect(0, 0, 128, 32))
		for y := 0; y < 32; y++ {
			for x := 0; x < 128; x++ {
				var v uint8
				if (x+phase)%4 < 2 {
					v = 255
				}
				img.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
			}
		}
		a := AssetFromImage("", FormatPNG, "PNG", 0, img)
		b := a.DisplayBitmap(8)
		if w, h := b.Size(); w != 16 || h != 4 {
			t.Fatalf("level %dx%d", w, h)
		}
		if c := a.levels[2].RGBAAt(8, 2); c.R != 128 {
			t.Fatalf("phase %d -> %v", phase, c)
		}
		if a.DisplayBitmap(1) != a.Bitmap || a.DisplayBitmap(8) != b {
			t.Fatal("incorrect native size or mip cache")
		}
	}
}

func TestSVGDeepZoomTile(t *testing.T) {
	data := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="50" viewBox="0 0 2 1"><rect width="1" height="1" fill="red"/><rect x="1" width="1" height="1" fill="blue"/></svg>`)
	asset, err := decodeSVG("stripes.svg", data, int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			if !asset.DrawVectorRegion(p, ui.Rect{X: -4050, Y: -1000, W: 8192, H: 4096}, r) {
				t.Error("tile render failed")
			}
		})
	}, 96, 48)
	tt.Frame()
	im := tt.Image()
	if l, r := im.RGBAAt(10, 20), im.RGBAAt(80, 20); l.R != 255 || r.B != 255 {
		t.Fatalf("unexpected colors across zoomed boundary: %v %v", l, r)
	}
}
