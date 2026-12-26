package ui

import (
	"context"
	"image"
	"image/color"
	"sync"
	"sync/atomic"
	"testing"

	"aicsiy/internal/app"
	"aicsiy/internal/radiance"

	myui "github.com/egoist/mygo/ui"
)

func TestDisposeLoupeBitmapSafe(t *testing.T) {
	st := app.NewState(&fakeHost{})
	uiApp := NewAppUI(st)

	// Nil bitmap must be a safe no-op.
	uiApp.pixelInsp.loupeDirty = true
	uiApp.disposeLoupeBitmap()
	if uiApp.pixelInsp.loupeBmp != nil || uiApp.pixelInsp.loupeRGBA != nil || uiApp.pixelInsp.loupeDirty {
		t.Fatalf("expected cleared loupe state after nil dispose, got bmp=%v rgba=%v dirty=%v",
			uiApp.pixelInsp.loupeBmp, uiApp.pixelInsp.loupeRGBA, uiApp.pixelInsp.loupeDirty)
	}

	// Non-nil bitmap must dispose safely across both unpatched and patched mygo builds.
	buf := image.NewRGBA(image.Rect(0, 0, loupeTexSize, loupeTexSize))
	uiApp.pixelInsp.loupeRGBA = buf
	uiApp.pixelInsp.loupeBmp = myui.NewBitmap(buf)
	uiApp.pixelInsp.loupeDirty = true
	uiApp.disposeLoupeBitmap()
	if uiApp.pixelInsp.loupeBmp != nil || uiApp.pixelInsp.loupeRGBA != nil || uiApp.pixelInsp.loupeDirty {
		t.Fatalf("expected cleared loupe state after non-nil dispose, got bmp=%v rgba=%v dirty=%v",
			uiApp.pixelInsp.loupeBmp, uiApp.pixelInsp.loupeRGBA, uiApp.pixelInsp.loupeDirty)
	}

	// Second call must remain idempotent.
	uiApp.disposeLoupeBitmap()
}

func TestPixelInspectorConcurrentSampleValidAndSrcImg(t *testing.T) {
	st := app.NewState(&fakeHost{})
	uiApp := NewAppUI(st)
	imgA := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	imgB := image.NewNRGBA(image.Rect(0, 0, 16, 16))

	const iters = 2000
	var wg sync.WaitGroup
	wg.Add(3)

	// Background decode writer (mirrors ensurePixelInspectorSource goroutine).
	go func() {
		defer wg.Done()
		for i := 0; i < iters; i++ {
			uiApp.pixelInsp.mu.Lock()
			if i%2 == 0 {
				uiApp.pixelInsp.srcImg = imgA
			} else {
				uiApp.pixelInsp.srcImg = imgB
			}
			uiApp.pixelInsp.sampleValid = false
			uiApp.pixelInsp.mu.Unlock()
		}
	}()

	// UI thread sampleValid toggle + read path.
	go func() {
		defer wg.Done()
		for i := 0; i < iters; i++ {
			uiApp.setPixelSampleValid(i%2 == 0)
			_ = uiApp.pixelSampleValid()
		}
	}()

	// UI thread srcImg reader + invalidation path.
	go func() {
		defer wg.Done()
		for i := 0; i < iters; i++ {
			if src := uiApp.pixelInspectorSrcImg(); src != nil {
				b := src.Bounds()
				if b.Dx() != 8 && b.Dx() != 16 {
					t.Errorf("unexpected srcImg bounds: %v", b)
				}
			}
			if i%17 == 0 {
				uiApp.pixelInsp.mu.Lock()
				uiApp.pixelInsp.srcImg = nil
				uiApp.pixelInsp.sampleValid = false
				uiApp.pixelInsp.mu.Unlock()
			}
		}
	}()

	wg.Wait()
}

func TestReadImagePixelFastRadianceBoundsGuard(t *testing.T) {
	cases := []struct {
		name string
		img  *radiance.Image
		x, y int
	}{
		{name: "zero dims", img: &radiance.Image{W: 0, H: 0}, x: 0, y: 0},
		{name: "negative width", img: &radiance.Image{W: -2, H: 3}, x: 0, y: 0},
		{name: "zero height", img: &radiance.Image{W: 4, H: 0}, x: 1, y: 0},
		{name: "nil planes", img: &radiance.Image{W: 4, H: 4}, x: 2, y: 2},
		{name: "truncated planes", img: &radiance.Image{W: 2, H: 2, R: make([]float32, 2), G: make([]float32, 2), B: make([]float32, 2)}, x: 1, y: 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			px, isHDR, nits := readImagePixelFast(tc.img, tc.x, tc.y)
			if px != (color.NRGBA{}) || !isHDR || nits != 0 {
				t.Fatalf("got (%+v, %v, %v), want (zero, true, 0)", px, isHDR, nits)
			}
		})
	}

	valid := radiance.New(2, 2)
	valid.Set(3, 1.0, 0.5, 0.25, 1.0)
	px, isHDR, nits := readImagePixelFast(valid, 1, 1)
	if !isHDR || nits <= 0 || px.A != 255 || px.R == 0 {
		t.Fatalf("valid radiance pixel unexpected: px=%+v isHDR=%v nits=%v", px, isHDR, nits)
	}
}

func TestClearPixelInspectorSourceBumpsGenAndCancels(t *testing.T) {
	st := app.NewState(&fakeHost{})
	uiApp := NewAppUI(st)

	var cancelled atomic.Bool
	_, cancel := context.WithCancel(context.Background())
	uiApp.pixelInsp.mu.Lock()
	uiApp.pixelInsp.active = true
	uiApp.pixelInsp.srcLoading = true
	uiApp.pixelInsp.srcLoadGen = 7
	uiApp.pixelInsp.srcLoadPath = "/tmp/a.png"
	uiApp.pixelInsp.srcLoadCancel = func() {
		cancelled.Store(true)
		cancel()
	}
	uiApp.pixelInsp.mu.Unlock()

	uiApp.clearPixelInspectorSource()

	if !cancelled.Load() {
		t.Fatal("expected clearPixelInspectorSource to cancel in-flight load context")
	}
	uiApp.pixelInsp.mu.Lock()
	defer uiApp.pixelInsp.mu.Unlock()
	if uiApp.pixelInsp.srcLoadGen != 8 || uiApp.pixelInsp.srcLoadCancel != nil || uiApp.pixelInsp.srcLoading {
		t.Fatalf("unexpected state after clear: gen=%d cancelNil=%v loading=%v",
			uiApp.pixelInsp.srcLoadGen, uiApp.pixelInsp.srcLoadCancel == nil, uiApp.pixelInsp.srcLoading)
	}
}
