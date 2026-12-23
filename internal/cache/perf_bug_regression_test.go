package cache

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"aicsiy/internal/decoder"
)

func TestRingRenameReadyUpdatesPrimaryPinnedAndWindow(t *testing.T) {
	rc := NewRingCache(1, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		return decoder.AssetFromImage(path, decoder.FormatPNG, "PNG", 100, image.NewNRGBA(image.Rect(0, 0, 8, 8))), nil
	}, nil)
	defer rc.Clear()

	oldP := filepath.Join(t.TempDir(), "old.png")
	newP := filepath.Join(filepath.Dir(oldP), "new.png")
	rc.SyncWindow([]string{oldP})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if st, a, _ := rc.Get(oldP); st == StateReady && a != nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	rc.SetPinnedPath(oldP)
	rc.RenameReady(oldP, newP)

	newKey := cachePathKey(newP)
	rc.mu.RLock()
	lastPrim := rc.lastPrimaryKey
	pinned := rc.pinnedKey
	win0 := ""
	if len(rc.windowOrder) > 0 {
		win0 = rc.windowOrder[0]
	}
	rc.mu.RUnlock()
	if lastPrim != newKey || pinned != newKey || win0 != newKey {
		t.Fatalf("RenameReady did not update keys: lastPrim=%q pinned=%q win0=%q want=%q", lastPrim, pinned, win0, newKey)
	}
	if st, a, _ := rc.Get(newP); st != StateReady || a == nil || a.Path != newP {
		t.Fatalf("expected renamed ready entry at %q, got state=%v asset=%v", newP, st, a)
	}
}

func TestRingUpgradeFitProxyRestartRace(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "big.cr2")
	var fullCalls atomic.Int32
	gate := make(chan struct{})
	mkFit := func(path string) *decoder.Asset {
		a := decoder.AssetFromImage(path, decoder.FormatRAW, "CR2 RAW", 1024, image.NewNRGBA(image.Rect(0, 0, 2400, 2000)))
		a.DemoteToFitProxy(1200)
		return a
	}
	rc := NewRingCache(1, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		n := fullCalls.Add(1)
		if n == 1 {
			<-gate
			return nil, context.Canceled
		}
		return decoder.AssetFromImage(path, decoder.FormatRAW, "CR2 RAW", 2048, image.NewNRGBA(image.Rect(0, 0, 2400, 2000))), nil
	}, nil)
	defer rc.Clear()
	rc.FitProxyMaxSide = func() int { return 1200 }
	rc.PrimaryFitDecode = func(ctx context.Context, path string, maxSide int) (*decoder.Asset, error) {
		return mkFit(path), nil
	}
	rc.SyncWindow([]string{p})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if st, a, _ := rc.Get(p); st == StateReady && a != nil && a.IsFitProxy() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	rc.EnsureFullRes(p)
	time.Sleep(25 * time.Millisecond)

	// Cancel gen-1 upgrade and immediately restart gen-2 on the same Entry.
	rc.mu.Lock()
	ent := rc.entries[cachePathKey(p)]
	ent.cancelUpgradeLocked()
	upCtx, upCancel := context.WithCancel(context.Background())
	urg := make(chan struct{})
	ent.upgradeGen++
	ent.upgrading = true
	ent.upgradeCancel = upCancel
	ent.upgradeUrgent = urg
	ent.upgradeUrgentClosed = false
	ent.markUpgradeUrgentLocked()
	gen2 := ent.upgradeGen
	rc.mu.Unlock()
	go rc.upgradeFitProxy(upCtx, ent, urg, gen2)

	// Release gen-1 so it finishes failing AFTER gen-2 is active.
	close(gate)

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st, a, _ := rc.Get(p)
		if st == StateReady && a != nil && !a.IsFitProxy() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("expected gen-2 upgrade to finish cleanly despite stale gen-1 exit (calls=%d)", fullCalls.Load())
}

func TestThumbStoreCanceledHiDPIUpgradeAndDrainDisposed(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "photo.png")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 320, 240))
	for y := 0; y < 240; y++ {
		for x := 0; x < 320; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 120, A: 255})
		}
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	ts := NewThumbStore(16, nil)
	defer ts.Clear()
	ts.SetTargetSide(128)
	_ = ts.Bitmap(p)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if b := ts.PeekBitmap(p); b != nil {
			bw, _ := b.Size()
			if bw == 128 {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Request HiDPI upgrade to 256, then immediately cancel it before completion.
	ts.SetTargetSide(256)
	_ = ts.Bitmap(p)
	ts.CancelOutside(map[string]bool{})

	ts.mu.RLock()
	ent := ts.entries[cachePathKey(p)]
	gotReqSide, gotPending := ent.reqSide, ent.pendingSide
	ts.mu.RUnlock()
	if gotReqSide != 128 || gotPending != 0 {
		t.Fatalf("canceled HiDPI upgrade corrupted sides: reqSide=%d pendingSide=%d", gotReqSide, gotPending)
	}

	// Re-requesting at 256 must trigger a real upgrade and retire old 128px bitmap via DrainDisposed.
	_ = ts.Bitmap(p)
	deadline = time.Now().Add(2 * time.Second)
	var upgraded bool
	for time.Now().Before(deadline) {
		if b := ts.PeekBitmap(p); b != nil {
			if bw, _ := b.Size(); bw == 256 {
				upgraded = true
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !upgraded {
		t.Fatal("expected HiDPI thumbnail to upgrade to 256px after prior cancel")
	}
	ts.mu.RLock()
	nDisposed := len(ts.disposed)
	ts.mu.RUnlock()
	if nDisposed == 0 {
		t.Fatal("expected replaced 128px bitmap queued in ts.disposed for UI-thread disposal")
	}
	ts.DrainDisposed()
	ts.mu.RLock()
	nAfter := len(ts.disposed)
	ts.mu.RUnlock()
	if nAfter != 0 {
		t.Fatalf("DrainDisposed left %d bitmaps queued", nAfter)
	}
}

func TestMetaStoreCancelReopenNotStuck(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "a.png")
	p2 := filepath.Join(dir, "b.png")
	for _, p := range []string{p1, p2} {
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		_ = png.Encode(f, image.NewNRGBA(image.Rect(0, 0, 8, 8)))
		_ = f.Close()
	}

	ms := NewMetaStore(nil)
	_ = ms.Get(p1, nil)
	_ = ms.Get(p2, nil) // cancels p1 and resets MetaDone=false with bumped metaGen
	_ = ms.Get(p1, nil) // re-requests p1 cleanly

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		rec := ms.Get(p1, nil)
		if rec.Meta.ModTime != "" {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("p1 metadata stayed stuck after cancel and reopen")
}

func TestFastCbrtF32AndPaletteParity(t *testing.T) {
	maxErr := 0.0
	for i := 0; i <= 4096; i++ {
		v := float32(i) / 4096.0
		got := float64(fastCbrtF32(v))
		want := math.Cbrt(float64(v))
		if d := math.Abs(got - want); d > maxErr {
			maxErr = d
		}
	}
	for i := 1; i <= 512; i++ {
		v := float32(i) / (64.0 * 512.0)
		got := float64(fastCbrtF32(v))
		want := math.Cbrt(float64(v))
		if d := math.Abs(got - want); d > maxErr {
			maxErr = d
		}
	}
	for _, v := range []float32{
		-0.5, -1e-4, 0,
		math.Nextafter32(1.0/256.0, 0), 1.0 / 256.0,
		math.Nextafter32(1.0/16.0, 0), 1.0 / 16.0,
		math.Nextafter32(1.0, 0), 1.0,
	} {
		got := float64(fastCbrtF32(v))
		want := math.Cbrt(float64(v))
		if d := math.Abs(got - want); d > maxErr {
			maxErr = d
		}
	}
	if maxErr > 1e-5 {
		t.Fatalf("fastCbrtF32 max error = %g > 1e-5", maxErr)
	}
	// Verify ExtractPalette deterministic 5-swatch parity across repeated runs (exercises scratch pool).
	img := image.NewNRGBA(image.Rect(0, 0, 128, 96))
	for y := range 96 {
		for x := range 128 {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x * 2), uint8(y * 2), uint8(x + y), 255})
		}
	}
	first := ExtractPalette(img, 5)
	if len(first) != 5 {
		t.Fatalf("expected 5 swatches, got %d", len(first))
	}
	for range 4 {
		got := ExtractPalette(img, 5)
		if len(got) != len(first) {
			t.Fatalf("len mismatch: %d vs %d", len(got), len(first))
		}
		for i := range first {
			if got[i] != first[i] {
				t.Fatalf("swatch %d mismatch: got %+v want %+v", i, got[i], first[i])
			}
		}
	}
}
