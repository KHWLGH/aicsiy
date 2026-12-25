package cache

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestThumbStoreInPlacePremulZeroCopy(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	src.SetNRGBA(0, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
	src.SetNRGBA(1, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 128})
	src.SetNRGBA(2, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 0})
	origPtr := &src.Pix[0]

	rgba, hasAlpha := nrgbaToPremulRGBAInPlace(src)
	if !hasAlpha {
		t.Fatal("expected hasAlpha=true for semi-transparent image")
	}
	if &rgba.Pix[0] != origPtr {
		t.Fatal("expected nrgbaToPremulRGBAInPlace to reuse backing Pix slice zero-copy")
	}
	if c := rgba.RGBAAt(0, 0); c != (color.RGBA{R: 200, G: 100, B: 50, A: 255}) {
		t.Fatalf("opaque pixel mismatch: %+v", c)
	}
	if c := rgba.RGBAAt(1, 0); c.A != 128 || c.R != 100 || c.G != 50 || c.B != 25 {
		t.Fatalf("semi-transparent premul pixel mismatch: %+v", c)
	}
	if c := rgba.RGBAAt(2, 0); c != (color.RGBA{R: 0, G: 0, B: 0, A: 0}) {
		t.Fatalf("transparent pixel not zeroed: %+v", c)
	}
}

func TestThumbStoreDropOnUploadNoRGBAAndResetGPU(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "thumb.png")
	im := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := range 32 {
		for x := range 32 {
			im.SetNRGBA(x, y, color.NRGBA{R: 12, G: 210, B: 88, A: 255})
		}
	}
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, im); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	ts := NewThumbStore(16, nil)
	defer ts.Clear()
	_ = ts.Bitmap(p)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ts.Bitmap(p) != nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	ts.mu.RLock()
	ent := ts.entries[cachePathKey(p)]
	bmp := ent.bmp
	retainedRGBA := ent.rgba
	ts.mu.RUnlock()
	if bmp == nil {
		t.Fatal("expected decoded thumbnail bitmap")
	}
	// When mygo supports DropOnUpload, ThumbStore must not pin a strong e.rgba copy in production.
	if _, supportsDrop := any(bmp).(dropOnUploadBitmap); supportsDrop && retainedRGBA != nil {
		t.Fatal("expected ent.rgba == nil when DropOnUpload is supported and RetainCPU is false")
	}
	// Even with ent.rgba == nil, headless/test Image() still works via CPUPixels() before GPU upload.
	gotImg := ts.Image(p)
	if gotImg == nil || gotImg.NRGBAAt(8, 8).G < 200 {
		t.Fatalf("expected Image() fallback to read CPUPixels before GPU upload, got %v", gotImg)
	}

	// ResetGPU must clear cached GPU bitmaps so TDR recovery cleanly re-decodes thumbnails.
	ts.ResetGPU()
	if ts.Len() != 0 {
		t.Fatalf("expected ThumbStore empty after ResetGPU(), got len=%d", ts.Len())
	}

	// RetainCPU opt-in pins ent.rgba explicitly when requested.
	ts.RetainCPU = true
	ts.Seed(p, im)
	ts.mu.RLock()
	ent2 := ts.entries[cachePathKey(p)]
	hasRGBA := ent2 != nil && ent2.rgba != nil
	ts.mu.RUnlock()
	if !hasRGBA {
		t.Fatal("expected ent.rgba retained when RetainCPU=true")
	}
}

func TestThumbStoreLazyLRUExactOrderAndZeroAllocHit(t *testing.T) {
	ts := NewThumbStore(12, nil)
	defer ts.Clear()

	mk := func(v uint8) *image.NRGBA {
		im := image.NewNRGBA(image.Rect(0, 0, 8, 8))
		im.SetNRGBA(0, 0, color.NRGBA{R: v, G: v, B: v, A: 255})
		return im
	}
	for i := range 12 {
		ts.Seed(fmt.Sprintf("item_%02d.png", i), mk(uint8(i+1)))
	}

	// Touch out-of-order via read-only RLock paths (never taking write lock):
	// t02, t00, t05 become hotter than untouched t01, t03, t04.
	if ts.Bitmap("item_02.png") == nil {
		t.Fatal("expected item_02.png hit")
	}
	if ts.PeekBitmap("item_00.png") == nil {
		t.Fatal("expected item_00.png hit")
	}
	if ts.Image("item_05.png") == nil {
		t.Fatal("expected item_05.png hit")
	}

	// Steady-state Bitmap() hits on non-MRU entries must perform 0 allocations (RLock fast path).
	allocs := testing.AllocsPerRun(200, func() {
		if ts.Bitmap("item_00.png") == nil {
			t.Fatal("unexpected nil bitmap")
		}
		if ts.Bitmap("item_06.png") == nil {
			t.Fatal("unexpected nil bitmap")
		}
	})
	if allocs > 0 {
		t.Fatalf("expected 0 allocs/op on steady ThumbStore.Bitmap() hits, got %.2f", allocs)
	}

	// Insert 3 new items -> exact 3 coldest untouched items (01, 03, 04) must be evicted!
	ts.Seed("item_12.png", mk(13))
	ts.Seed("item_13.png", mk(14))
	ts.Seed("item_14.png", mk(15))

	for _, evicted := range []string{"item_01.png", "item_03.png", "item_04.png"} {
		if ts.PeekBitmap(evicted) != nil {
			t.Fatalf("expected cold LRU entry %s to be evicted", evicted)
		}
	}
	for _, kept := range []string{"item_00.png", "item_02.png", "item_05.png", "item_06.png", "item_12.png", "item_14.png"} {
		if ts.PeekBitmap(kept) == nil {
			t.Fatalf("expected hot entry %s to remain resident", kept)
		}
	}

	// Concurrent RLock readers + concurrent Seed/Invalidate writers must stay race-free.
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 200 {
				p := fmt.Sprintf("item_%02d.png", (id*7+i)%15)
				_ = ts.Bitmap(p)
				_ = ts.PeekBitmap(p)
			}
		}(g)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := range 50 {
			ts.Seed(fmt.Sprintf("dyn_%02d.png", i), mk(uint8(i)))
		}
	}()
	wg.Wait()
}
