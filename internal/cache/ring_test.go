package cache

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aicsiy/internal/decoder"
)

func TestRingCachePrefetchAndEviction(t *testing.T) {
	var readyCount atomic.Int32
	doneCh := make(chan string, 16)

	mockDecode := func(ctx context.Context, path string) (*decoder.Asset, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Millisecond):
			return &decoder.Asset{Path: path, Width: 100, Height: 100}, nil
		}
	}

	rc := NewRingCache(2, 2, mockDecode, func(path string) {
		readyCount.Add(1)
		doneCh <- path
	})

	window1 := []string{"img2.png", "img3.png", "img1.png", "img4.png", "img0.png"}
	rc.SyncWindow(window1)

	for i := 0; i < 5; i++ {
		select {
		case <-doneCh:
		case <-time.After(2 * time.Second):
			t.Fatalf("Timed out waiting for prefetch %d/5", i+1)
		}
	}

	if rc.Len() != 5 {
		t.Fatalf("Len() = %d, want 5", rc.Len())
	}
	if st, asset, err := rc.Get("img2.png"); st != StateReady || asset == nil || err != nil {
		t.Fatalf("Get(img2.png) = (%v, %v, %v), want ready", st, asset, err)
	}

	// Slide window forward to [img5..img9]: old entries must be evicted cleanly.
	window2 := []string{"img7.png", "img8.png", "img6.png", "img9.png", "img5.png"}
	rc.SyncWindow(window2)

	if st, _, _ := rc.Get("img0.png"); st != StateEmpty {
		t.Fatalf("Expected img0.png evicted, got state=%v", st)
	}
	rc.DrainEvicted()

	for i := 0; i < 5; i++ {
		select {
		case <-doneCh:
		case <-time.After(2 * time.Second):
			t.Fatalf("Timed out waiting for second window prefetch %d/5", i+1)
		}
	}
	if rc.Len() != 5 {
		t.Fatalf("Len() after slide = %d, want 5", rc.Len())
	}
}

func TestProgressiveRAWOpen(t *testing.T) {
	preview, full := &decoder.Asset{PreviewOnly: true, Width: 852}, &decoder.Asset{Width: 4032}
	release := make(chan struct{})
	events := make(chan string, 4)
	rc := NewRingCache(0, 1, func(ctx context.Context, _ string) (*decoder.Asset, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-release:
			return full, nil
		}
	}, func(p string) { events <- p }, func(context.Context, string) (*decoder.Asset, error) { return preview, nil })

	rc.SyncWindow([]string{"photo.dng"})
	wait := func() {
		t.Helper()
		select {
		case <-events:
		case <-time.After(time.Second):
			t.Fatal("timeout waiting for image")
		}
	}
	wait()
	if st, img, _ := rc.Get("photo.dng"); st != StateLoading || img != preview {
		t.Fatal("first frame not available while developing")
	}
	close(release)
	wait()
	if st, img, _ := rc.Get("photo.dng"); st != StateReady || img != full {
		t.Fatal("final full-sensor image not published")
	}
}

func TestRingCacheSkipBackgroundCloudPlaceholders(t *testing.T) {
	decoded := make(chan string, 8)
	rc := NewRingCache(2, 2, func(ctx context.Context, path string) (*decoder.Asset, error) {
		decoded <- path
		return &decoder.Asset{Path: path, Width: 32, Height: 32}, nil
	}, nil)
	rc.SkipBackground = func(path string) bool {
		return path == "cloud_next.png"
	}

	// SyncWindow with cloud_next.png as a background neighbor: must NOT trigger download/decode.
	rc.SyncWindow([]string{"local.png", "cloud_next.png", "local_next.png"})
	got := map[string]bool{}
	for i := 0; i < 2; i++ {
		select {
		case p := <-decoded:
			got[p] = true
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for local decodes, got=%v", got)
		}
	}
	select {
	case unexpected := <-decoded:
		t.Fatalf("background cloud placeholder should have been skipped, but decoded %q", unexpected)
	case <-time.After(80 * time.Millisecond):
	}
	if !got["local.png"] || !got["local_next.png"] {
		t.Fatalf("expected local.png and local_next.png decoded, got=%v", got)
	}

	// Explicitly navigating to cloud_next.png (index 0 primary slot) MUST still decode it.
	rc.SyncWindow([]string{"cloud_next.png", "local.png"})
	select {
	case p := <-decoded:
		if p != "cloud_next.png" {
			t.Fatalf("expected primary cloud_next.png to decode, got %q", p)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for primary cloud placeholder decode")
	}
}

func TestRingCacheByteBudgetAndPrimaryThrottle(t *testing.T) {
	// 1. Byte budget evicts lowest-priority neighbors while always retaining primary slot [0].
	done := make(chan string, 8)
	rc := NewRingCache(2, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		// 1000x1000 * 4 = 4MB per asset
		return &decoder.Asset{Path: path, Width: 1000, Height: 1000}, nil
	}, func(p string) { done <- p })
	rc.SetMaxBytes(9 << 20) // Budget fits at most 2 assets (~8MB)

	rc.SyncWindow([]string{"a0.png", "a1.png", "a2.png", "a3.png"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if st0, _, _ := rc.Get("a0.png"); st0 == StateReady {
			if st1, _, _ := rc.Get("a1.png"); st1 == StateReady {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(60 * time.Millisecond)
	if rc.TotalBytes() > 9<<20 {
		t.Fatalf("RingCache exceeded 9MB byte budget: %d bytes", rc.TotalBytes())
	}
	if st0, _, _ := rc.Get("a0.png"); st0 != StateReady {
		t.Fatalf("primary a0.png must stay cached under byte budget, got state=%v", st0)
	}

	// 2. Rapid primary scrubbing must be bounded to cap(rc2.primarySem) concurrent primary decodes.
	var active, peak atomic.Int32
	rc2 := NewRingCache(0, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		cur := active.Add(1)
		for {
			old := peak.Load()
			if cur <= old || peak.CompareAndSwap(old, cur) {
				break
			}
		}
		defer active.Add(-1)
		time.Sleep(30 * time.Millisecond)
		return &decoder.Asset{Path: path, Width: 32, Height: 32}, nil
	}, nil)
	for i := 0; i < 16; i++ {
		rc2.SyncWindow([]string{fmt.Sprintf("scrub_%d.png", i)})
	}
	time.Sleep(150 * time.Millisecond)
	if p := int(peak.Load()); p > cap(rc2.primarySem) {
		t.Fatalf("expected bounded primary scrubbing concurrency <= %d, got peak=%d", cap(rc2.primarySem), p)
	}
}

func TestThumbStoreLRUAndCloudPlaceholderRecovery(t *testing.T) {
	ts := NewThumbStore(12, nil)
	mk := func() *image.NRGBA { return image.NewNRGBA(image.Rect(0, 0, 8, 8)) }
	for i := 0; i < 12; i++ {
		ts.Seed(fmt.Sprintf("t%02d.png", i), mk())
	}
	// Touch t00 so it moves to MRU tail; inserting t12 must evict t01 (LRU), NOT t00!
	if ts.Image("t00.png") == nil {
		t.Fatal("expected t00.png in ThumbStore")
	}
	ts.Seed("t12.png", mk())
	if ts.Image("t00.png") == nil {
		t.Fatal("LRU touch should have preserved hot entry t00.png")
	}
	if ts.Image("t01.png") != nil {
		t.Fatal("expected cold LRU entry t01.png to be evicted")
	}

	// Cloud placeholder TTL recovery: once SkipBackground flips false after cooldown, Bitmap re-attempts!
	var isCloud atomic.Bool
	isCloud.Store(true)
	ts2 := NewThumbStore(12, nil)
	ts2.SkipBackground = func(string) bool { return isCloud.Load() }
	if bmp := ts2.Bitmap("cloud.png"); bmp != nil {
		t.Fatal("expected nil for cloud placeholder")
	}
	waitUntil := time.Now().Add(time.Second)
	for time.Now().Before(waitUntil) {
		ts2.mu.Lock()
		ent := ts2.entries["cloud.png"]
		ready := ent != nil && !ent.cloudSkippedAt.IsZero() && !ent.loading
		ts2.mu.Unlock()
		if ready {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	ts2.mu.Lock()
	if ent := ts2.entries["cloud.png"]; ent == nil || ent.cloudSkippedAt.IsZero() {
		ts2.mu.Unlock()
		t.Fatalf("expected async cloud placeholder mark, got %+v", ent)
	} else {
		ent.cloudSkippedAt = time.Now().Add(-cloudSkipRecheckInterval - time.Second)
	}
	ts2.mu.Unlock()
	isCloud.Store(false)
	_ = ts2.Bitmap("cloud.png")
	ts2.mu.Lock()
	ent := ts2.entries["cloud.png"]
	ts2.mu.Unlock()
	if ent == nil || (!ent.loading && !ent.failed && ent.img == nil) {
		t.Fatalf("expected hydrated cloud file to leave placeholder state and start decoding, got %+v", ent)
	}
}

func TestRingCacheInvalidateSDRPreservesHDR(t *testing.T) {
	rc := NewRingCache(2, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		a := &decoder.Asset{Path: path, Width: 32, Height: 32}
		if path == "hdr.avif" {
			a.CICPTransfer = 16
		}
		return a, nil
	}, nil)
	rc.SyncWindow([]string{"hdr.avif", "sdr.jpg"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s0, _, _ := rc.Get("hdr.avif")
		s1, _, _ := rc.Get("sdr.jpg")
		if s0 == StateReady && s1 == StateReady {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	rc.InvalidateSDR()
	if s0, _, _ := rc.Get("hdr.avif"); s0 != StateReady {
		t.Fatalf("InvalidateSDR must preserve cached HDR asset, got state=%v", s0)
	}
	if s1, _, _ := rc.Get("sdr.jpg"); s1 != StateEmpty {
		t.Fatalf("InvalidateSDR must evict cached SDR asset, got state=%v", s1)
	}
}

func TestRingCacheReplaceAssetMissingCancelAndBudget(t *testing.T) {
	// 1. ReplaceAsset on missing key must close asset cleanly and NOT fire onReady.
	var notifyCount atomic.Int32
	rc := NewRingCache(2, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		return &decoder.Asset{Path: path, Width: 32, Height: 32}, nil
	}, func(_ string) {
		notifyCount.Add(1)
	})
	orphan := &decoder.Asset{Path: "missing.tif", Width: 64, Height: 64, PageDatas: [][]byte{{1, 2, 3}}}
	rc.ReplaceAsset("missing.tif", orphan)
	if notifyCount.Load() != 0 {
		t.Fatalf("ReplaceAsset on missing key spuriously fired onReady %d times", notifyCount.Load())
	}
	if orphan.PageDatas != nil {
		t.Fatal("ReplaceAsset on missing key leaked asset instead of closing it")
	}

	// 2. ReplaceAsset while StateLoading must cancel in-flight decode and prevent stale overwrite.
	decodeStarted := make(chan struct{}, 1)
	decodeCanceled := make(chan struct{}, 1)
	releaseDecode := make(chan struct{})
	rc2 := NewRingCache(0, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		decodeStarted <- struct{}{}
		select {
		case <-ctx.Done():
			decodeCanceled <- struct{}{}
			return nil, ctx.Err()
		case <-releaseDecode:
			return &decoder.Asset{Path: path, Width: 100, Height: 100, PageIndex: 0}, nil
		}
	}, nil)
	rc2.SyncWindow([]string{"multi.tif"})
	<-decodeStarted
	page1 := &decoder.Asset{Path: "multi.tif", Width: 100, Height: 100, PageIndex: 1}
	rc2.ReplaceAsset("multi.tif", page1)
	select {
	case <-decodeCanceled:
	case <-time.After(time.Second):
		t.Fatal("ReplaceAsset on StateLoading did not cancel in-flight decode")
	}
	close(releaseDecode)
	if st, ast, _ := rc2.Get("multi.tif"); st != StateReady || ast != page1 {
		t.Fatalf("expected replaced page1 to remain active, got state=%v asset=%v", st, ast)
	}

	// 3. ReplaceAsset enforces maxBytes budget.
	rc3 := NewRingCache(2, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		return &decoder.Asset{Path: path, Width: 500, Height: 500}, nil // 1MB each
	}, nil)
	rc3.SetMaxBytes(5 << 20)
	rc3.SyncWindow([]string{"p0.tif", "p1.tif"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s0, _, _ := rc3.Get("p0.tif")
		s1, _, _ := rc3.Get("p1.tif")
		if s0 == StateReady && s1 == StateReady {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	hugePage := &decoder.Asset{Path: "p0.tif", Width: 1200, Height: 1200} // ~5.76MB > 5MB budget
	rc3.ReplaceAsset("p0.tif", hugePage)
	if s1, _, _ := rc3.Get("p1.tif"); s1 != StateEmpty {
		t.Fatalf("ReplaceAsset should have enforced byte budget and evicted neighbor p1.tif, got state=%v", s1)
	}
}

func TestRingCacheWindowsCaseInsensitiveKeys(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("case-insensitive path keys apply on Windows")
	}
	var decodeCount atomic.Int32
	done := make(chan string, 4)
	rc := NewRingCache(2, 2, func(ctx context.Context, path string) (*decoder.Asset, error) {
		decodeCount.Add(1)
		return &decoder.Asset{Path: path, Width: 32, Height: 32}, nil
	}, func(p string) {
		done <- p
	})

	// OpenPathsFast starts with lowercase path; NTFS directory hydration returns uppercase basename.
	rc.SyncWindow([]string{`C:\Photos\img_01.jpg`})
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for initial decode")
	}
	rc.SyncWindow([]string{`C:\Photos\IMG_01.JPG`, `C:\Photos\IMG_02.JPG`})
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for neighbor decode")
	}
	time.Sleep(30 * time.Millisecond)
	if got := decodeCount.Load(); got != 2 {
		t.Fatalf("expected exactly 2 decodes (primary NOT evicted on casing change), got %d", got)
	}
	if st, ast, _ := rc.Get(`c:\photos\img_01.jpg`); st != StateReady || ast == nil {
		t.Fatalf("expected case-insensitive Get hit, got state=%v ast=%v", st, ast)
	}
	rc.Invalidate(`C:\PHOTOS\IMG_01.JPG`)
	if st, _, _ := rc.Get(`C:\Photos\img_01.jpg`); st != StateEmpty {
		t.Fatalf("expected case-insensitive Invalidate to evict entry, got state=%v", st)
	}
}

func TestRingCacheNoOversizedNeighborThrashAndImmediateCancelClose(t *testing.T) {
	// 1. Oversized neighbor exceeding budget must NOT fire onReady and must NOT re-decode on repeated SyncWindow.
	var mu sync.Mutex
	counts := map[string]int{}
	readyPaths := map[string]int{}
	rc := NewRingCache(2, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		mu.Lock()
		counts[path]++
		mu.Unlock()
		// 1500x1000 * 4 = 6MB each; with 9MB budget, primary (6MB) + neighbor (6MB) = 12MB > 9MB!
		return &decoder.Asset{Path: path, Width: 1500, Height: 1000}, nil
	}, func(p string) {
		mu.Lock()
		readyPaths[p]++
		mu.Unlock()
	})
	rc.SetMaxBytes(9 << 20)
	rc.SyncWindow([]string{"big0.png", "big1.png"})
	time.Sleep(80 * time.Millisecond)

	mu.Lock()
	if readyPaths["big1.png"] != 0 {
		mu.Unlock()
		t.Fatalf("onReady should not fire for immediately budget-evicted neighbor big1.png (got %d)", readyPaths["big1.png"])
	}
	firstCount := counts["big1.png"]
	mu.Unlock()

	// Calling SyncWindow again with the same primary MUST NOT thrash re-decoding big1.png!
	rc.SyncWindow([]string{"big0.png", "big1.png"})
	time.Sleep(60 * time.Millisecond)
	mu.Lock()
	secondCount := counts["big1.png"]
	mu.Unlock()
	if secondCount != firstCount {
		t.Fatalf("oversized neighbor big1.png thrashed: decode count rose %d -> %d", firstCount, secondCount)
	}

	// Navigating directly to big1.png as primary MUST decode it cleanly.
	rc.SyncWindow([]string{"big1.png", "big0.png"})
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if st, _, _ := rc.Get("big1.png"); st == StateReady {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st, _, _ := rc.Get("big1.png"); st != StateReady {
		t.Fatalf("navigating to previously budget-skipped big1.png failed to decode as primary, got state=%v", st)
	}

	// 2. Cancelled non-Player decode finishing after eviction closes asset immediately instead of pinning rc.evicted.
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	returnedAsset := &decoder.Asset{Path: "canceled.png", Width: 64, Height: 64, PageDatas: [][]byte{{9, 8, 7}}}
	rc2 := NewRingCache(0, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		started <- struct{}{}
		<-release
		return returnedAsset, nil
	}, nil)
	rc2.SyncWindow([]string{"canceled.png"})
	<-started
	rc2.Clear() // cancels in-flight decode
	close(release)
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if returnedAsset.PageDatas == nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if returnedAsset.PageDatas != nil {
		t.Fatal("cancelled non-Player asset was not closed immediately off UI thread")
	}
	rc2.mu.Lock()
	evictedLen := len(rc2.evicted)
	rc2.mu.Unlock()
	if evictedLen != 0 {
		t.Fatalf("cancelled non-Player asset pinned in rc.evicted (len=%d)", evictedLen)
	}
}

func TestMetaStorePrioritizesLatestActivePath(t *testing.T) {
	updates := make(chan struct{}, 64)
	ms := NewMetaStore(func() {
		select {
		case updates <- struct{}{}:
		default:
		}
	})
	mkThumb := func(r uint8) *image.NRGBA {
		im := image.NewNRGBA(image.Rect(0, 0, 32, 32))
		for y := 0; y < 32; y++ {
			for x := 0; x < 32; x++ {
				im.SetNRGBA(x, y, color.NRGBA{R: r, G: 40, B: 60, A: 255})
			}
		}
		return im
	}

	// Simulate rapid scrubbing across 60 photos: latest path #59 must finish promptly without 60-job FIFO backlog.
	lastPath := fmt.Sprintf("nonexistent-scrub-%03d.png", 59)
	for i := 0; i < 60; i++ {
		p := fmt.Sprintf("nonexistent-scrub-%03d.png", i)
		ms.Get(p, mkThumb(uint8(50+i*3)))
	}

	deadline := time.Now().Add(2 * time.Second)
	var got MetaRecord
	for time.Now().Before(deadline) {
		got = ms.Get(lastPath, nil)
		if got.Hist.Valid && len(got.Swatches) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !got.Hist.Valid || len(got.Swatches) == 0 {
		t.Fatalf("latest active path %q did not complete promptly: %+v", lastPath, got)
	}

	// Revisiting an earlier superseded path must cleanly recompute its palette/histogram on demand.
	revisitPath := "nonexistent-scrub-010.png"
	ms.Get(revisitPath, mkThumb(220))
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		got = ms.Get(revisitPath, nil)
		if got.Hist.Valid && len(got.Swatches) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !got.Hist.Valid || len(got.Swatches) == 0 {
		t.Fatalf("revisited superseded path %q failed to compute: %+v", revisitPath, got)
	}
}

func TestRenameReadyReplacesStaleEntry(t *testing.T) {
	rc := NewRingCache(2, 1, func(_ context.Context, path string) (*decoder.Asset, error) {
		if path == "old.png" {
			return &decoder.Asset{Path: path, Width: 100, Height: 60}, nil
		}
		return nil, context.DeadlineExceeded
	}, nil)
	rc.SyncWindow([]string{"old.png", "target.png"})
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		st1, _, _ := rc.Get("old.png")
		st2, _, _ := rc.Get("target.png")
		if st1 == StateReady && st2 == StateError {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	rc.RenameReady("old.png", "target.png")
	st, ast, err := rc.Get("target.png")
	if st != StateReady || ast == nil || ast.Width != 100 || err != nil {
		t.Fatalf("RenameReady failed to replace stale/error target entry: st=%v ast=%v err=%v", st, ast, err)
	}
	if stOld, _, _ := rc.Get("old.png"); stOld != StateEmpty {
		t.Fatalf("expected old.png removed after RenameReady, got %v", stOld)
	}
}
