package cache

import (
	"context"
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
