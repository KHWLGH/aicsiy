package cache

import (
	"context"
	"fmt"
	"image"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

func TestThumbnailViewportPrecedesSpeculativeRows(t *testing.T) {
	ts := NewThumbStore(16, nil)
	defer ts.Clear()
	ts.SetForegroundBusy(true)
	ts.SetViewport(map[string]bool{"middle": true, "edge": true}, map[string]bool{"middle": true})
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.pending = []*thumbEntry{{key: "middle"}, {key: "edge"}}
	if first := ts.nextLocalLocked(); first == nil || first.key != "middle" {
		t.Fatalf("expected visible row first, got %v", first)
	}
	if second := ts.nextLocalLocked(); second == nil || second.key != "edge" {
		t.Fatalf("speculative row lost: %v", second)
	}
}

func TestThumbStoreBusyCloudQueueAndResume(t *testing.T) {
	local := filepath.Join(t.TempDir(), "local.jpg")
	synctest.Test(t, func(t *testing.T) {
		ts := NewThumbStore(32, nil)
		defer ts.Clear()
		ts.SetForegroundBusy(true)
		block := make(chan struct{})
		var checks, clouds atomic.Int32
		ts.SkipBackground = func(path string) bool {
			checks.Add(1)
			<-block
			return path != local
		}
		ts.CloudThumbnail = func(context.Context, string, int) (*image.NRGBA, error) {
			clouds.Add(1)
			return image.NewNRGBA(image.Rect(0, 0, 2, 2)), nil
		}
		for i := range maxThumbChecks + 5 {
			ts.Bitmap(fmt.Sprintf("old%d.jpg", i))
		}
		synctest.Wait()
		ts.Bitmap("cloud.jpg")
		ts.Bitmap(local)
		ts.CancelOutside(map[string]bool{"cloud.jpg": true, cachePathKey(local): true})
		close(block)
		synctest.Wait()
		if checks.Load() != maxThumbChecks+2 || clouds.Load() != 1 || !ts.IsCloudThumb("cloud.jpg") {
			t.Fatalf("checks=%d cloud callbacks=%d visible cloud ready=%v", checks.Load(), clouds.Load(), ts.IsCloudThumb("cloud.jpg"))
		}
		if len(ts.pending) != 1 || ts.activeWorkers != 0 || ts.Failed(local) {
			t.Fatal("local decode should remain queued while foreground is busy")
		}
		ts.SetForegroundBusy(false)
		synctest.Wait()
		if !ts.Failed(local) || len(ts.pending) != 0 {
			t.Fatal("resume should attempt the missing local file without another Bitmap call")
		}
	})
}

func TestThumbStoreCanceledCloudCheckPreservesNewUpgrade(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ts := NewThumbStore(16, nil)
		defer ts.Clear()
		const path = "photo.jpg"
		ts.Seed(path, image.NewNRGBA(image.Rect(0, 0, 128, 96)))
		ts.entries[path].reqSide = 128 // Simulate a completed local decode.
		ts.SetTargetSide(256)
		ts.SetForegroundBusy(true)
		release := make(chan struct{})
		var checks atomic.Int32
		ts.SkipBackground = func(string) bool {
			if checks.Add(1) == 1 {
				<-release
				return true
			}
			return false
		}
		ts.Bitmap(path)
		synctest.Wait()
		ts.CancelOutside(nil)
		ts.Bitmap(path)
		synctest.Wait()
		close(release)
		synctest.Wait()
		if len(ts.pending) != 1 || ts.pending[0].pendingSide != 256 || ts.PeekBitmap(path) == nil {
			t.Fatal("late cloud check disturbed the replacement local upgrade")
		}
		ts.SetTargetSide(384)
		if len(ts.pending) != 1 || ts.pending[0].pendingSide != 384 {
			t.Fatal("queued upgrade kept its obsolete resolution")
		}
		ts.SetTargetSide(128)
		if len(ts.pending) != 0 || ts.PeekBitmap(path) == nil {
			t.Fatal("returning to the cached resolution should drop the upgrade")
		}
	})
}

func TestThumbStoreLowResourceCostlyAdmission(t *testing.T) {
	dir := t.TempDir()
	jpg := filepath.Join(dir, "photo.jpg")
	raw := filepath.Join(dir, "camera.NEF")
	heic := filepath.Join(dir, "photo.heic")
	jxl := filepath.Join(dir, "photo.jxl")
	synctest.Test(t, func(t *testing.T) {
		// Hold one worker at its first completion while changing modes.
		release := make(chan struct{})
		ts := NewThumbStore(96, func() { <-release })
		defer ts.Clear()
		ts.Bitmap(raw)
		synctest.Wait()
		ts.SetLowResourceMode(true)
		ts.SetForegroundBusy(true)
		ts.Bitmap(jpg)
		ts.Bitmap(heic)
		ts.Bitmap(jxl)
		ts.SetForegroundBusy(false)
		synctest.Wait()
		if !ts.Failed(jpg) || ts.Failed(heic) || ts.Failed(jxl) {
			t.Error("only the missing JPEG should run alongside the RAW job in low mode")
		}
		ts.SetLowResourceMode(false)
		synctest.Wait()
		if !ts.Failed(heic) {
			t.Error("normal mode should immediately admit the queued HEIC job alongside RAW")
		}
		if ts.Failed(jxl) {
			t.Error("extreme-alloc JXL job should remain serialized alongside RAW even in normal mode")
		}
		close(release)
		synctest.Wait()
		if !ts.Failed(jxl) {
			t.Error("queued JXL job should run once the RAW job completes")
		}
	})
}

func TestThumbStoreByteBudgetAndLowResWorkerCap(t *testing.T) {
	ts := NewThumbStore(16, nil)
	defer ts.Clear()
	mk := func(side int) *image.NRGBA { return image.NewNRGBA(image.Rect(0, 0, side, side)) }
	// Each 16x16 RGBA bitmap accounts for 1024 bytes.
	ts.SetMaxBytes(2500)
	ts.Seed("a.png", mk(16))
	ts.Seed("b.png", mk(16))
	ts.Seed("c.png", mk(16))
	if got := ts.TotalBytes(); got > 2500 || got != 2048 {
		t.Fatalf("TotalBytes() = %d, want 2048 within 2500 cap", got)
	}
	if ts.PeekBitmap("a.png") != nil || ts.PeekBitmap("b.png") == nil || ts.PeekBitmap("c.png") == nil {
		t.Fatal("byte budget eviction should evict oldest entry a.png while keeping b.png and c.png")
	}
	ts.SetMaxBytes(1024)
	if got := ts.TotalBytes(); got != 1024 || ts.PeekBitmap("b.png") != nil || ts.PeekBitmap("c.png") == nil {
		t.Fatalf("shrinking SetMaxBytes failed: bytes=%d b=%v c=%v", got, ts.PeekBitmap("b.png"), ts.PeekBitmap("c.png"))
	}
	ts.Clear()
	if got := ts.TotalBytes(); got != 0 {
		t.Fatalf("Clear() left TotalBytes() = %d", got)
	}

	// Low Resource Mode must keep maxWorkers <= 2 even if visible grid raises maxItems >= 200.
	ts.SetLowResourceMode(true)
	ts.SetMaxItems(256)
	ts.mu.RLock()
	workers := ts.maxWorkers
	ts.mu.RUnlock()
	if workers > 2 {
		t.Fatalf("Low Resource maxWorkers = %d, want <= 2", workers)
	}
}
