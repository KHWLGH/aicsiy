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
