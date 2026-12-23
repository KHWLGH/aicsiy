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
		if c := a.levels[2].RGBAAt(8, 2); c.R != 188 {
			t.Fatalf("phase %d -> %v (want linear-light 188)", phase, c)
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

func TestHalveSharpRGBAPremulAndOddDims(t *testing.T) {
	// Verify premultiplied invariant (rgb <= a) on high-contrast semi-transparent edges
	// and exact DC / odd dimension handling across tiny & odd image sizes.
	dims := [][2]int{{1, 1}, {2, 2}, {3, 5}, {17, 13}, {64, 64}}
	for _, d := range dims {
		w, h := d[0], d[1]
		src := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				if x >= w/2 && y >= h/2 {
					src.SetRGBA(x, y, color.RGBA{R: 180, G: 90, B: 200, A: 200})
				} else {
					src.SetRGBA(x, y, color.RGBA{R: 0, G: 0, B: 0, A: 0})
				}
			}
		}
		dst := halveSharpRGBA(src)
		if dst.Rect.Dx() != (w+1)/2 || dst.Rect.Dy() != (h+1)/2 {
			t.Fatalf("dim %dx%d -> got %dx%d", w, h, dst.Rect.Dx(), dst.Rect.Dy())
		}
		for y := 0; y < dst.Rect.Dy(); y++ {
			for x := 0; x < dst.Rect.Dx(); x++ {
				c := dst.RGBAAt(x, y)
				if c.R > c.A || c.G > c.A || c.B > c.A {
					t.Fatalf("premul invariant violated at %dx%d (%d,%d): %+v", w, h, x, y, c)
				}
			}
		}
	}

	// Constant field preservation
	flat := image.NewRGBA(image.Rect(0, 0, 33, 27))
	want := color.RGBA{R: 77, G: 131, B: 199, A: 255}
	for y := 0; y < 27; y++ {
		for x := 0; x < 33; x++ {
			flat.SetRGBA(x, y, want)
		}
	}
	out := halveSharpRGBA(flat)
	for y := 0; y < out.Rect.Dy(); y++ {
		for x := 0; x < out.Rect.Dx(); x++ {
			if got := out.RGBAAt(x, y); got != want {
				t.Fatalf("constant field drifted at (%d,%d): got %+v want %+v", x, y, got, want)
			}
		}
	}
}

func TestHalveSharpRGBALinearLightEnergyConservation(t *testing.T) {
	// 50/50 black+white and red+green checkerboards must average near linear 0.5 (sRGB ~188),
	// not gamma-space ~128.
	bw := image.NewRGBA(image.Rect(0, 0, 64, 64))
	rg := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			if (x+y)%2 == 0 {
				bw.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
				rg.SetRGBA(x, y, color.RGBA{R: 255, G: 0, B: 0, A: 255})
			} else {
				bw.SetRGBA(x, y, color.RGBA{R: 0, G: 0, B: 0, A: 255})
				rg.SetRGBA(x, y, color.RGBA{R: 0, G: 255, B: 0, A: 255})
			}
		}
	}
	// Two halvings smear any 1px phase cleanly to DC linear 0.5.
	bwOut := halveSharpRGBAWithMode(halveSharpRGBAWithMode(bw, true), true)
	rgOut := halveSharpRGBAWithMode(halveSharpRGBAWithMode(rg, true), true)
	cBW := bwOut.RGBAAt(bwOut.Rect.Dx()/2, bwOut.Rect.Dy()/2)
	cRG := rgOut.RGBAAt(rgOut.Rect.Dx()/2, rgOut.Rect.Dy()/2)
	if cBW.R < 182 || cBW.R > 194 || cBW.R != cBW.G || cBW.G != cBW.B {
		t.Fatalf("linear B/W checkerboard avg = %+v, want ~188", cBW)
	}
	if cRG.R < 182 || cRG.R > 194 || cRG.G < 182 || cRG.G > 194 || cRG.B != 0 {
		t.Fatalf("linear R/G checkerboard avg = %+v, want ~(188,188,0)", cRG)
	}

	// Verify all 256 flat opaque sRGB values round-trip bit-exactly through srgbToLin14/lin14ToSrgb.
	for v := range 256 {
		want := color.RGBA{R: byte(v), G: byte(v), B: byte(v), A: 255}
		if got := lin14ToSrgb[srgbToLin14[v]]; got != want.R {
			t.Fatalf("sRGB round-trip drift for %d: got %d", v, got)
		}
	}
}
