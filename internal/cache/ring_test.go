package cache

import (
	"context"
	"fmt"
	"image"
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
