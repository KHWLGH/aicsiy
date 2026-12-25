package decoder

import (
	"image"
	"image/color"
	"sync/atomic"
	"testing"
	"time"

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

type stubMaxTexTarget struct{ dim int }

func (s stubMaxTexTarget) MaxTextureDim() int { return s.dim }

func TestGPUMaxTextureDimDynamicAndBoxFilterNoAliasing(t *testing.T) {
	defer SetGPUMaxTextureDim(0)

	// FL 10_0/10_1 GPU reports 8192 -> gpuSafeDims must clamp to 8192 instead of hardcoded 12288.
	if got := SyncGPUMaxTextureDim(stubMaxTexTarget{dim: 8192}); got != 8192 {
		t.Fatalf("SyncGPUMaxTextureDim(8192) = %d, want 8192", got)
	}
	dw, dh, clamped := gpuSafeDims(10000, 4000)
	if !clamped || dw != 8192 || dh != 3277 {
		t.Fatalf("gpuSafeDims(10000,4000) under FL10 = (%d,%d,%v), want (8192,3277,true)", dw, dh, clamped)
	}

	// FL 11_0+ GPU reports 16384 -> capped safely at defaultGPUSafeMaxDim (12288).
	if got := SyncGPUMaxTextureDim(stubMaxTexTarget{dim: 16384}); got != defaultGPUSafeMaxDim {
		t.Fatalf("SyncGPUMaxTextureDim(16384) = %d, want %d", got, defaultGPUSafeMaxDim)
	}

	// Verify full-support area-weighted box filter eliminates strided aliasing on high-frequency stripes:
	// Set cap to 4096 and downsample 16384x8 alternating 2px black / 2px white vertical stripes (4x shrink).
	// Old strided stepX would pick only one phase (0 or 255); full box filter must integrate to ~128.
	SetGPUMaxTextureDim(4096)
	src := image.NewRGBA(image.Rect(0, 0, 16384, 8))
	for y := range 8 {
		for x := range 16384 {
			v := uint8(0)
			if (x/2)%2 == 0 {
				v = 255
			}
			src.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}
	out, wasClamped := clampDisplayTextureRGBA(src)
	if !wasClamped || out.Rect.Dx() != 4096 || out.Rect.Dy() != 2 {
		t.Fatalf("clampDisplayTextureRGBA got %dx%d clamped=%v, want 4096x2 true", out.Rect.Dx(), out.Rect.Dy(), wasClamped)
	}
	for _, x := range []int{0, 100, 2048, 4095} {
		c := out.RGBAAt(x, 1)
		if c.R < 124 || c.R > 132 || c.G != c.R || c.B != c.R || c.A != 255 {
			t.Fatalf("box filter aliased at x=%d: got %+v, want ~(128,128,128,255)", x, c)
		}
	}
}

func TestRasterTilesTrueLRUAndGutter(t *testing.T) {
	defer SetGPUMaxTextureDim(0)
	SetGPUMaxTextureDim(4096)

	// 5120x32 exceeds 4096 -> fullRaster enabled with 5 horizontal 1024px tiles (tx=0..4).
	full := image.NewRGBA(image.Rect(0, 0, 5120, 32))
	for y := range 32 {
		for x := range 5120 {
			full.SetRGBA(x, y, color.RGBA{R: 200, G: 80, B: 40, A: 255})
		}
	}
	a := AssetFromImage("long.png", FormatPNG, "PNG", 0, full)
	defer a.Close()
	if !a.HasRasterTiles() {
		t.Fatal("expected HasRasterTiles() == true for 5120x32 when GPUSafeMaxDim=4096")
	}

	// Render across the x=1024 boundary (tiles 0 and 1) and verify 1px sampling gutter + seamless output.
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			dst := ui.Rect{X: -1000, Y: 0, W: 5120, H: 32}
			if !a.DrawRasterRegionTransformed(p, dst, r, 0, false, false) {
				t.Error("DrawRasterRegionTransformed failed")
			}
		})
	}, 64, 32)
	tt.Frame()

	im := tt.Image()
	for x := 0; x < 64; x++ {
		c := im.RGBAAt(x, 16)
		if c.R < 195 || c.G < 75 || c.B < 35 || c.A != 255 {
			t.Fatalf("tile seam artifact across x=1024 boundary at screen x=%d: %+v", x, c)
		}
	}

	a.mu.RLock()
	t0 := a.rasterTiles[[2]int{0, 0}]
	t1 := a.rasterTiles[[2]int{1, 0}]
	a.mu.RUnlock()
	if t0 == nil || t1 == nil {
		t.Fatalf("expected tiles (0,0) and (1,0) cached, got t0=%v t1=%v", t0, t1)
	}
	if w0, _ := t0.Size(); w0 != 1025 {
		t.Fatalf("tile (0,0) width = %d, want 1025 (1024 + 1px right gutter)", w0)
	}
	if w1, _ := t1.Size(); w1 != 1026 {
		t.Fatalf("tile (1,0) width = %d, want 1026 (1px left + 1024 + 1px right gutter)", w1)
	}

	// Touch tile (0,0) again and verify LRU puts (0,0) at MRU back (behind (1,0)).
	tt2 := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			dst := ui.Rect{X: 0, Y: 0, W: 5120, H: 32}
			a.DrawRasterRegionTransformed(p, dst, r, 0, false, false)
		})
	}, 64, 32)
	tt2.Frame()
	aux := getAssetTileAux(a)
	a.mu.RLock()
	backKey := aux.rasterLRU.Back().Value.([2]int)
	a.mu.RUnlock()
	if backKey != ([2]int{0, 0}) {
		t.Fatalf("expected LRU back to be recently hit tile (0,0), got %v", backKey)
	}
}

func TestSVGDrawVectorRegionTileGenAndSingleWorker(t *testing.T) {
	data := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="50" viewBox="0 0 2 1"><rect width="1" height="1" fill="red"/><rect x="1" width="1" height="1" fill="blue"/></svg>`)
	asset, err := decodeSVG("zoom.svg", data, int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	defer asset.Close()

	var notifies atomic.Int32
	done := make(chan struct{}, 8)
	onReady := func() {
		notifies.Add(1)
		select {
		case done <- struct{}{}:
		default:
		}
	}

	// Simulate rapid zoom changes across 3 distinct zoom levels; monotonic tileGen must cancel stale levels.
	widths := []float32{2048, 4096, 8192}
	for _, w := range widths {
		w := w
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
				asset.DrawVectorRegion(p, ui.Rect{X: -w / 2, Y: -w / 4, W: w, H: w / 2}, r, onReady)
			})
		}, 96, 48)
		tt.Frame()
	}

	aux := getAssetTileAux(asset)
	if gen := aux.svgGen.Load(); gen < 3 {
		t.Fatalf("expected monotonic svgGen >= 3 across 3 zoom levels, got %d", gen)
	}

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for final zoom-level SVG tile worker completion")
	}

	// Wait briefly for worker loop to drain and exit cleanly.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		asset.svgTileMu.Lock()
		running := aux.svgWorkerRunning
		asset.svgTileMu.Unlock()
		if !running {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	asset.svgTileMu.Lock()
	stillRunning := aux.svgWorkerRunning
	asset.svgTileMu.Unlock()
	if stillRunning {
		t.Fatal("SVG single worker did not exit after queue drained")
	}
}
