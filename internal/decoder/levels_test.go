package decoder

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"aicsiy/internal/radiance"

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

func TestFitProxyDeferredSubMipsBuildOnDemand(t *testing.T) {
	dir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 3200, 2400))
	for y := 0; y < 2400; y += 4 {
		for x := 0; x < 3200; x += 4 {
			img.SetRGBA(x, y, color.RGBA{R: 180, G: 110, B: 60, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "proxy_mips.jpg")
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	a, err := DecodeFitProxy(context.Background(), p, 1600)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	if !a.IsFitProxy() {
		t.Fatal("expected DecodeFitProxy to return a FitProxy asset")
	}
	if !a.HasDeferredSubMips() {
		t.Fatal("expected FitProxy asset to defer sub-mip pyramid construction by default")
	}
	a.mu.RLock()
	deferredLevels := len(a.levelBitmaps)
	a.mu.RUnlock()
	if deferredLevels != 0 {
		t.Fatalf("expected 0 prebuilt sub-mips for FitProxy, got %d", deferredLevels)
	}
	estBefore := a.EstimatedBytes()

	// shrink < 2 must keep sub-mips deferred.
	if b1 := a.DisplayBitmap(1.0); b1 != a.Bitmap {
		t.Fatal("DisplayBitmap(1.0) should return base proxy bitmap")
	}
	if !a.HasDeferredSubMips() {
		t.Fatal("DisplayBitmap(1.0) should not trigger sub-mip build")
	}

	// shrink >= 2 builds sub-mips lazily on demand.
	b2 := a.DisplayBitmap(2.0)
	if b2 == nil || b2 == a.Bitmap {
		t.Fatal("DisplayBitmap(2.0) should return lazily built half-res sub-mip bitmap")
	}
	if a.HasDeferredSubMips() {
		t.Fatal("expected HasDeferredSubMips() == false after DisplayBitmap(2.0)")
	}
	if w, h := b2.Size(); w != 800 || h != 600 {
		t.Fatalf("DisplayBitmap(2.0) size = %dx%d, want 800x600", w, h)
	}
	if estAfter := a.EstimatedBytes(); estAfter <= estBefore {
		t.Fatalf("expected EstimatedBytes to reflect saved sub-mip memory (%d -> %d)", estBefore, estAfter)
	}

	// Verify explicit SetDeferSubMips(false) + PrepareDisplayLevels() eager build path.
	a2, err := DecodeFitProxy(context.Background(), p, 1600)
	if err != nil {
		t.Fatal(err)
	}
	defer a2.Close()
	a2.SetDeferSubMips(false)
	a2.PrepareDisplayLevels()
	if a2.HasDeferredSubMips() {
		t.Fatal("SetDeferSubMips(false) + PrepareDisplayLevels() should clear deferred flag")
	}
	a2.mu.RLock()
	builtLevels := len(a2.levelBitmaps)
	a2.mu.RUnlock()
	if builtLevels == 0 {
		t.Fatal("expected sub-mip bitmaps built when SetDeferSubMips(false)")
	}

	// Verify MarkDisplayed releases deferred FitProxy a.base when DropOnUpload is supported,
	// preventing ~11-17 MiB CPU RGBA pinning on displayed/minimized FitProxy assets while
	// still serving PreviewBitmap on deep zoom-out.
	a3, err := DecodeFitProxy(context.Background(), p, 1600)
	if err != nil {
		t.Fatal(err)
	}
	defer a3.Close()
	a3.MarkDisplayed()
	if supportsDropOnUpload(a3.Bitmap) {
		a3.mu.RLock()
		baseAfter := a3.base
		a3.mu.RUnlock()
		if baseAfter != nil {
			t.Fatal("expected MarkDisplayed on DropOnUpload FitProxy to release a.base")
		}
		if a3.HasDeferredSubMips() {
			t.Fatal("expected HasDeferredSubMips() == false after MarkDisplayed releases a.base")
		}
		if deep := a3.DisplayBitmap(8.0); deep == nil {
			t.Fatal("expected DisplayBitmap(8.0) to return non-nil bitmap after a.base release")
		}
	}
}

func TestRasterTilesAsyncWorkerAndShaderHook(t *testing.T) {
	defer SetGPUMaxTextureDim(0)
	SetGPUMaxTextureDim(4096)

	full := image.NewRGBA(image.Rect(0, 0, 5120, 32))
	for y := range 32 {
		for x := range 5120 {
			full.SetRGBA(x, y, color.RGBA{R: 40, G: 180, B: 220, A: 255})
		}
	}
	a := AssetFromImage("async_long.png", FormatPNG, "PNG", 0, full)
	defer a.Close()

	readyCh := make(chan struct{}, 8)
	onReady := func() {
		select {
		case readyCh <- struct{}{}:
		default:
		}
	}

	var frame1HookCalls, frame2HookCalls atomic.Int32
	var frame1SawOverview atomic.Bool
	var frame2SawGutterTile atomic.Bool

	// Frame 1 with OnReady: async worker starts off UI thread, overview renders immediately via DrawTile hook.
	tt1 := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			dst := ui.Rect{X: -1000, Y: 0, W: 5120, H: 32}
			ok := a.DrawRasterRegionTransformed(p, dst, r, 0, false, false, RasterRegionOptions{
				OnReady: onReady,
				DrawTile: func(p *ui.Painter, bmp *ui.Bitmap, tileRect, expandedRect ui.Rect) {
					frame1HookCalls.Add(1)
					if bmp == a.Bitmap {
						frame1SawOverview.Store(true)
					}
					p.Image(bmp, expandedRect, ui.FillBox)
				},
			})
			if !ok {
				t.Error("Frame 1 DrawRasterRegionTransformed returned false")
			}
		})
	}, 64, 32)
	tt1.Frame()

	if !frame1SawOverview.Load() || frame1HookCalls.Load() == 0 {
		t.Fatalf("Frame 1 should fall back smoothly to overview via DrawTile hook (overview=%v calls=%d)",
			frame1SawOverview.Load(), frame1HookCalls.Load())
	}

	// Wait for background raster tile worker to finish slicing tiles (0,0) and (1,0).
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		a.mu.RLock()
		ready := a.rasterTiles[[2]int{0, 0}] != nil && a.rasterTiles[[2]int{1, 0}] != nil
		a.mu.RUnlock()
		if ready {
			break
		}
		select {
		case <-readyCh:
		case <-time.After(10 * time.Millisecond):
		}
	}

	// Frame 2: tiles are cached; DrawTile hook receives tile bitmaps with 1px gutter expansion.
	tt2 := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			dst := ui.Rect{X: -1000, Y: 0, W: 5120, H: 32}
			a.DrawRasterRegionTransformed(p, dst, r, 0, false, false, RasterRegionOptions{
				OnReady: onReady,
				DrawTile: func(p *ui.Painter, bmp *ui.Bitmap, tileRect, expandedRect ui.Rect) {
					frame2HookCalls.Add(1)
					if expandedRect.W > tileRect.W {
						frame2SawGutterTile.Store(true)
					}
					p.Image(bmp, expandedRect, ui.FillBox)
				},
			})
		})
	}, 64, 32)
	tt2.Frame()

	if !frame2SawGutterTile.Load() || frame2HookCalls.Load() < 2 {
		t.Fatalf("Frame 2 should draw ready gutter tiles via DrawTile hook (gutter=%v calls=%d)",
			frame2SawGutterTile.Load(), frame2HookCalls.Load())
	}
	im := tt2.Image()
	if c := im.RGBAAt(24, 16); c.R < 35 || c.G < 175 || c.B < 215 || c.A != 255 {
		t.Fatalf("Frame 2 async tile pixel mismatch across x=1024 boundary: %+v", c)
	}
}

func TestSVGDrawVectorRegionDOMCacheReusesParsedDoc(t *testing.T) {
	data := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="50" viewBox="0 0 2 1"><rect width="1" height="1" fill="red"/><rect x="1" width="1" height="1" fill="blue"/></svg>`)
	asset, err := decodeSVG("dom_cache.svg", data, int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	defer asset.Close()

	var fallbackParses atomic.Int32
	prevHook := testOnSVGTileFallbackParse
	testOnSVGTileFallbackParse = func() { fallbackParses.Add(1) }
	defer func() { testOnSVGTileFallbackParse = prevHook }()

	var drawTileCalls atomic.Int32
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			ok := asset.DrawVectorRegionWith(p, ui.Rect{X: -4050, Y: -1000, W: 8192, H: 4096}, r, RasterRegionOptions{
				DrawTile: func(p *ui.Painter, bmp *ui.Bitmap, tileRect, expandedRect ui.Rect) {
					drawTileCalls.Add(1)
					p.Image(bmp, expandedRect, ui.FillBox)
				},
			})
			if !ok {
				t.Error("DrawVectorRegionWith failed")
			}
		})
	}, 96, 48)
	tt.Frame()

	im := tt.Image()
	if l, r := im.RGBAAt(10, 20), im.RGBAAt(80, 20); l.R != 255 || r.B != 255 {
		t.Fatalf("unexpected DOM-cached SVG tile colors: left=%+v right=%+v", l, r)
	}
	if drawTileCalls.Load() == 0 {
		t.Fatal("expected DrawVectorRegionWith to invoke TileDrawFunc hook")
	}
	if _, hasPatchedRegion := any(asset.SVG).(regionSVGRenderer); hasPatchedRegion {
		if got := fallbackParses.Load(); got != 0 {
			t.Fatalf("expected 0 fallback XML re-parses when patched ui.SVG.ImageRegion is available, got %d", got)
		}
	}
}

func TestHalveRGBA16ULinearLightPQAndHLG(t *testing.T) {
	// 1. Round-trip accuracy across all 65536 PQ and HLG uint16 codes (must stay within <= 1 LSB).
	pqEOTF := pq16ToLin01LUT()
	hlgEOTF := hlg16ToLin01LUT()
	pqOETF := pqOETFRoot8LUT()
	hlgOETF := hlgOETFRoot2LUT()
	maxPQErr, maxHLGErr := 0, 0
	for code := 0; code < 65536; code++ {
		if d := int(lin01ToPQ16(pqEOTF[code], pqOETF)) - code; d < 0 && -d > maxPQErr {
			maxPQErr = -d
		} else if d > maxPQErr {
			maxPQErr = d
		}
		if d := int(lin01ToHLG16(hlgEOTF[code], hlgOETF)) - code; d < 0 && -d > maxHLGErr {
			maxHLGErr = -d
		} else if d > maxHLGErr {
			maxHLGErr = d
		}
	}
	if maxPQErr > 1 {
		t.Fatalf("PQ EOTF->OETF max round-trip error = %d LSB, want <= 1", maxPQErr)
	}
	if maxHLGErr > 1 {
		t.Fatalf("HLG EOTF->OETF max round-trip error = %d LSB, want <= 1", maxHLGErr)
	}

	putPx := func(buf []byte, w, x, y int, r, g, b, a uint16) {
		off := (y*w + x) * 8
		binary.LittleEndian.PutUint16(buf[off:], r)
		binary.LittleEndian.PutUint16(buf[off+2:], g)
		binary.LittleEndian.PutUint16(buf[off+4:], b)
		binary.LittleEndian.PutUint16(buf[off+6:], a)
	}
	getPx := func(buf []byte, w, x, y int) (r, g, b, a uint16) {
		off := (y*w + x) * 8
		return binary.LittleEndian.Uint16(buf[off:]),
			binary.LittleEndian.Uint16(buf[off+2:]),
			binary.LittleEndian.Uint16(buf[off+4:]),
			binary.LittleEndian.Uint16(buf[off+6:])
	}

	// 2. PQ (CICP=16) 50/50 0-nit + 1000-nit checkerboard must average in linear light to ~500 nits
	//    (PQ code ~44365), NOT nonlinear code ~24640 (~19 nits).
	pq1000 := uint16(math.Round(radiance.ToPQ(1000.0/radiance.White) * 65535.0))
	pqSrc := make([]byte, 32*32*8)
	for y := range 32 {
		for x := range 32 {
			v := uint16(0)
			if (x+y)%2 == 0 {
				v = pq1000
			}
			putPx(pqSrc, 32, x, y, v, v, v, 65535)
		}
	}
	pqMid, mw, mh := halveRGBA16UWithTransfer(pqSrc, 32, 32, 16)
	pqOut, ow, oh := halveRGBA16UWithTransfer(pqMid, mw, mh, 16)
	r16, g16, b16, a16 := getPx(pqOut, ow, ow/2, oh/2)
	gotNits := radiance.PQToLinear(float64(r16)/65535.0) * radiance.White
	if math.Abs(gotNits-500.0) > 25.0 || r16 != g16 || g16 != b16 || a16 != 65535 {
		t.Fatalf("PQ linear downsample 0/1000-nit checkerboard = %.1f nits (code %d), want ~500 nits", gotNits, r16)
	}

	// 3. HLG (CICP=18) 50/50 0 + 1.0 checkerboard must average in linear light to 0.5
	//    (HLG code ~57670), NOT nonlinear code ~32768.
	hlgSrc := make([]byte, 32*32*8)
	for y := range 32 {
		for x := range 32 {
			v := uint16(0)
			if (x+y)%2 == 0 {
				v = 65535
			}
			putPx(hlgSrc, 32, x, y, v, v, v, 65535)
		}
	}
	hlgMid, hmw, hmh := halveRGBA16UWithTransfer(hlgSrc, 32, 32, 18)
	hlgOut, how, hoh := halveRGBA16UWithTransfer(hlgMid, hmw, hmh, 18)
	hr16, _, _, ha16 := getPx(hlgOut, how, how/2, hoh/2)
	gotHLGLin := hlgInvOETF01(float64(hr16) / 65535.0)
	if math.Abs(gotHLGLin-0.5) > 0.03 || ha16 != 65535 {
		t.Fatalf("HLG linear downsample 0/1 checkerboard = %.4f linear (code %d), want ~0.5000", gotHLGLin, hr16)
	}

	// 4. Premultiplied alpha invariant + odd dimensions + backward-compatible halveRGBA16U.
	oddW, oddH := 17, 13
	odd := make([]byte, oddW*oddH*8)
	for y := range oddH {
		for x := range oddW {
			if x >= oddW/2 && y >= oddH/2 {
				putPx(odd, oddW, x, y, 40000, 20000, 45000, 50000)
			}
		}
	}
	for _, tr := range []uint16{0, 16, 18} {
		dst, dw, dh := halveRGBA16UWithTransfer(odd, oddW, oddH, tr)
		if dw != (oddW+1)/2 || dh != (oddH+1)/2 {
			t.Fatalf("transfer=%d odd dim %dx%d -> %dx%d", tr, oddW, oddH, dw, dh)
		}
		for y := range dh {
			for x := range dw {
				r, g, b, a := getPx(dst, dw, x, y)
				if r > a || g > a || b > a {
					t.Fatalf("transfer=%d premul invariant violated at (%d,%d): rgba=(%d,%d,%d,%d)", tr, x, y, r, g, b, a)
				}
			}
		}
	}
	compat, cw, ch := halveRGBA16U(odd, oddW, oddH)
	if cw != 9 || ch != 7 || len(compat) != cw*ch*8 {
		t.Fatalf("halveRGBA16U backward-compat failed: %dx%d len=%d", cw, ch, len(compat))
	}
}
