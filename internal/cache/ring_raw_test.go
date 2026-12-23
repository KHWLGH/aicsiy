package cache

import (
	"context"
	"image"
	"sync/atomic"
	"testing"
	"time"

	"aicsiy/internal/decoder"
)

func TestRingRawTwoTierFitProxyAndUpgrade(t *testing.T) {
	p1 := "shot1.cr2"
	p2 := "shot2.cr2"

	var fitCalls atomic.Int32
	var fullCallsP1 atomic.Int32
	var fullCallsP2 atomic.Int32
	ready := make(chan string, 16)

	mkLargeRAW := func(path string, isFit bool) *decoder.Asset {
		w, h := 2400, 2000 // 4.8MP > fitProxyMinPixels (4.5MP)
		if isFit {
			// Build a minimal real fit-proxy Asset via DemoteToFitProxy so fitProxy atomic flag is true.
			src := image.NewNRGBA(image.Rect(0, 0, 2400, 2000))
			a := decoder.AssetFromImage(path, decoder.FormatRAW, "CR2 RAW", 2048, src)
			a.PreviewOnly = false
			if !a.DemoteToFitProxy(1200) {
				t.Fatalf("expected DemoteToFitProxy(1200) to succeed for %dx%d", w, h)
			}
			return a
		}
		src := image.NewNRGBA(image.Rect(0, 0, w, h))
		a := decoder.AssetFromImage(path, decoder.FormatRAW, "CR2 RAW", 4096, src)
		a.PreviewOnly = false
		return a
	}

	rc := NewRingCache(1, 1,
		func(ctx context.Context, path string) (*decoder.Asset, error) {
			if path == p1 {
				fullCallsP1.Add(1)
			} else if path == p2 {
				fullCallsP2.Add(1)
			}
			return mkLargeRAW(path, false), nil
		},
		func(path string) { ready <- path },
	)
	defer rc.Clear()
	rc.FitProxyMaxSide = func() int { return 1200 }
	rc.PrimaryFitDecode = func(ctx context.Context, path string, maxSide int) (*decoder.Asset, error) {
		fitCalls.Add(1)
		return mkLargeRAW(path, true), nil
	}
	rc.NeighborFitDecode = func(ctx context.Context, path string, maxSide int) (*decoder.Asset, error) {
		fitCalls.Add(1)
		return mkLargeRAW(path, true), nil
	}

	// 1. Cold primary opens via PrimaryFitDecode (true-RAW half-size, PreviewOnly=false) then upgrades after ~150ms.
	rc.SyncWindow([]string{p1})
	deadline := time.Now().Add(2 * time.Second)
	var sawFit bool
	for time.Now().Before(deadline) {
		st, a, _ := rc.Get(p1)
		if st == StateReady && a != nil && a.IsFitProxy() {
			if a.PreviewOnly {
				t.Fatal("true-RAW FitProxy must not set PreviewOnly=true")
			}
			sawFit = true
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !sawFit {
		t.Fatal("expected cold primary RAW to land as FitProxy first")
	}

	// Immediately after FitProxy lands (within < 100ms), full-res upgrade must still be debouncing.
	time.Sleep(50 * time.Millisecond)
	if fullCallsP1.Load() != 0 {
		t.Fatalf("RAW full-res upgrade started too early (before 150ms debounce): fullCallsP1=%d", fullCallsP1.Load())
	}

	// Wait past 150ms debounce -> full-res upgrade completes.
	deadline = time.Now().Add(2 * time.Second)
	var sawFull bool
	for time.Now().Before(deadline) {
		st, a, _ := rc.Get(p1)
		if st == StateReady && a != nil && !a.IsFitProxy() {
			sawFull = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !sawFull || fullCallsP1.Load() != 1 {
		t.Fatalf("expected debounced RAW upgrade to full-res: sawFull=%v fullCallsP1=%d", sawFull, fullCallsP1.Load())
	}

	// 2. Rapid stepping cancels pending full-res upgrade for p2 before decode runs.
	rc.SyncWindow([]string{p2, p1})
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st, a, _ := rc.Get(p2)
		if st == StateReady && a != nil && a.IsFitProxy() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Step away before 150ms debounce expires (keeping p1 resident).
	rc.SyncWindow([]string{p1})
	time.Sleep(220 * time.Millisecond)
	if fullCallsP2.Load() != 0 {
		t.Fatalf("expected canceled rapid-step RAW upgrade for p2 to skip full decode, got %d", fullCallsP2.Load())
	}

	// 3. EnsureFullRes triggers immediate upgrade for p2 without waiting for 150ms debounce.
	rc.SyncWindow([]string{p2})
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st, a, _ := rc.Get(p2)
		if st == StateReady && a != nil && a.IsFitProxy() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	t0 := time.Now()
	rc.EnsureFullRes(p2)
	deadline = time.Now().Add(2 * time.Second)
	var promoted bool
	for time.Now().Before(deadline) {
		st, a, _ := rc.Get(p2)
		if st == StateReady && a != nil && !a.IsFitProxy() {
			promoted = true
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !promoted || fullCallsP2.Load() != 1 {
		t.Fatalf("EnsureFullRes failed: promoted=%v elapsed=%v fullCallsP2=%d", promoted, time.Since(t0), fullCallsP2.Load())
	}
}
