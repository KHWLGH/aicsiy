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

func TestRingRawMultiplePreviewOnlyNeighborsNoLivelock(t *testing.T) {
	primary := "cur.jpg"
	raw1 := "n1.arw"
	raw2 := "n2.nef"
	raw3 := "n3.cr2"
	local := "n4.jpg"

	var rawFullCalls atomic.Int32
	var localDecoded atomic.Int32
	localDone := make(chan struct{})

	mkAsset := func(path string, previewOnly bool) *decoder.Asset {
		a := decoder.AssetFromImage(path, decoder.FormatRAW, "RAW", 1024, image.NewNRGBA(image.Rect(0, 0, 16, 16)))
		a.PreviewOnly = previewOnly
		return a
	}

	rc := NewRingCache(4, 2,
		func(ctx context.Context, path string) (*decoder.Asset, error) {
			switch path {
			case raw1, raw2, raw3:
				rawFullCalls.Add(1)
				return mkAsset(path, false), nil
			case local:
				if localDecoded.Add(1) == 1 {
					close(localDone)
				}
				return decoder.AssetFromImage(path, decoder.FormatJPEG, "JPEG", 512, image.NewNRGBA(image.Rect(0, 0, 16, 16))), nil
			default:
				return decoder.AssetFromImage(path, decoder.FormatJPEG, "JPEG", 512, image.NewNRGBA(image.Rect(0, 0, 16, 16))), nil
			}
		},
		nil,
		func(ctx context.Context, path string) (*decoder.Asset, error) {
			switch path {
			case raw1, raw2, raw3:
				return mkAsset(path, true), nil
			default:
				return nil, nil
			}
		},
	)
	defer rc.Clear()

	// Primary + 3 PreviewOnly RAW neighbors + 1 local JPEG behind them.
	// Previously >=2 PreviewOnly RAW neighbors livelocked rc.cond.Broadcast()+Wait() at 100% CPU.
	rc.SyncWindow([]string{primary, raw1, raw2, raw3, local})

	// Local neighbor behind the 3 yielding RAWs must still decode promptly (no head-of-line block).
	select {
	case <-localDone:
	case <-time.After(2 * time.Second):
		t.Fatal("local neighbor behind 3 PreviewOnly RAW neighbors stalled")
	}

	// Wait until all 3 RAW neighbors are yielding with PreviewOnly assets attached.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		rc.mu.RLock()
		allYielding := true
		for _, p := range []string{raw1, raw2, raw3} {
			ent := rc.entries[cachePathKey(p)]
			if ent == nil || !ent.yielding || ent.Asset == nil || !ent.Asset.PreviewOnly {
				allYielding = false
				break
			}
		}
		rc.mu.RUnlock()
		if allYielding {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	// Burst 1000 Get() calls while 3 RAW neighbors are yielding: rc.mu must stay uncontended.
	t0 := time.Now()
	for range 1000 {
		if _, a, _ := rc.Get(raw1); a == nil || !a.PreviewOnly {
			t.Fatal("expected yielding PreviewOnly asset for raw1")
		}
	}
	if elapsed := time.Since(t0); elapsed > 100*time.Millisecond {
		t.Fatalf("rc.Get() starved by yielding RAW neighbors: 1000 calls took %v", elapsed)
	}
	if got := rawFullCalls.Load(); got != 0 {
		t.Fatalf("yielding RAW neighbors must not full-decode before promotion, got %d calls", got)
	}

	// Promoting raw2 to primary must wake it off-lock immediately and run full decode.
	rc.SyncWindow([]string{raw2, raw1, raw3})
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if st, a, _ := rc.Get(raw2); st == StateReady && a != nil && !a.PreviewOnly {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("promoted RAW neighbor raw2 did not wake from yielding wait")
}

func TestRingUpgradeFitProxyAccountingAndOffLockClose(t *testing.T) {
	p1 := "primary.cr2"
	p2 := "neighbor.jpg"

	upgradeStarted := make(chan struct{})
	releaseUpgrade := make(chan struct{})
	var neighborDecoded atomic.Int32

	mkFit := func(path string) *decoder.Asset {
		a := decoder.AssetFromImage(path, decoder.FormatRAW, "CR2 RAW", 2048, image.NewNRGBA(image.Rect(0, 0, 2400, 2000)))
		a.DemoteToFitProxy(1200)
		return a
	}

	rc := NewRingCache(1, 1,
		func(ctx context.Context, path string) (*decoder.Asset, error) {
			if path == p1 {
				close(upgradeStarted)
				<-releaseUpgrade
				return decoder.AssetFromImage(path, decoder.FormatRAW, "CR2 RAW", 4096, image.NewNRGBA(image.Rect(0, 0, 2400, 2000))), nil
			}
			neighborDecoded.Add(1)
			return decoder.AssetFromImage(path, decoder.FormatJPEG, "JPEG", 512, image.NewNRGBA(image.Rect(0, 0, 16, 16))), nil
		},
		nil,
	)
	defer rc.Clear()
	rc.FitProxyMaxSide = func() int { return 1200 }
	rc.PrimaryFitDecode = func(ctx context.Context, path string, maxSide int) (*decoder.Asset, error) {
		if path == p1 {
			return mkFit(path), nil
		}
		return nil, nil
	}

	rc.SyncWindow([]string{p1})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if st, a, _ := rc.Get(p1); st == StateReady && a != nil && a.IsFitProxy() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	rc.EnsureFullRes(p1)

	select {
	case <-upgradeStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("upgradeFitProxy did not start")
	}

	// While primary upgrade is decoding, InFlightBytes must be non-zero and isPrimaryLoadingLocked must gate neighbors.
	if inflight := rc.InFlightBytes(); inflight <= 0 {
		t.Fatalf("expected InFlightBytes > 0 during upgradeFitProxy, got %d", inflight)
	}
	rc.mu.RLock()
	primLoading := rc.isPrimaryLoadingLocked()
	rc.mu.RUnlock()
	if !primLoading {
		t.Fatal("expected isPrimaryLoadingLocked() == true while primary upgradeFitProxy is decoding")
	}

	// Add neighbor while upgrade is in flight: must yield until upgrade finishes.
	rc.SyncWindow([]string{p1, p2})
	time.Sleep(40 * time.Millisecond)
	if n := neighborDecoded.Load(); n != 0 {
		t.Fatalf("neighbor decoded while primary upgradeFitProxy was active (n=%d)", n)
	}

	close(releaseUpgrade)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st1, a1, _ := rc.Get(p1)
		st2, a2, _ := rc.Get(p2)
		if st1 == StateReady && a1 != nil && !a1.IsFitProxy() && st2 == StateReady && a2 != nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if inflight := rc.InFlightBytes(); inflight != 0 {
		t.Fatalf("expected InFlightBytes == 0 after upgrade completes, got %d", inflight)
	}

	// Evicting non-Player assets must close them off-lock without pinning rc.evicted.
	rc.Clear()
	rc.mu.RLock()
	evLen := len(rc.evicted)
	rc.mu.RUnlock()
	if evLen != 0 {
		t.Fatalf("expected non-Player evicted assets closed off-lock (rc.evicted len=%d)", evLen)
	}
}
