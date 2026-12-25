package app

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestDirWatcherZeroHandleLockAndEvents(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "watched")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	pA := filepath.Join(dir, "a.png")
	pB := filepath.Join(dir, "b.png")
	if err := os.WriteFile(pA, []byte("initial-a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pB, []byte("initial-b"), 0o644); err != nil {
		t.Fatal(err)
	}

	var dirChanges atomic.Int32
	editedCh := make(chan string, 8)
	w := NewDirWatcher(
		func() { dirChanges.Add(1) },
		func(p string) { editedCh <- p },
	)
	defer w.Stop()

	w.Track(dir, pA)
	w.SetSecondaryPath(pB)
	// Wait for async baseline capture.
	time.Sleep(150 * time.Millisecond)

	// 1. Editing secondary file (Compare Slot B) must trigger onFileEdited(pB)!
	time.Sleep(30 * time.Millisecond)
	if err := os.WriteFile(pB, []byte("edited-secondary-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Trigger pollOnce directly in addition to background loop so test runs fast & deterministically.
	w.pollOnce()
	select {
	case got := <-editedCh:
		if filepath.Base(got) != "b.png" {
			t.Fatalf("expected secondary edit for b.png, got %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for secondary path (Slot B) edit notification")
	}

	// 2. Self-suppressed path + dir update must NOT spuriously fire onDirChanged / onFileEdited.
	beforeDir := dirChanges.Load()
	w.SuppressPath(pA, 2*time.Second)
	if err := os.WriteFile(pA, []byte("self-written-payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.pollOnce()
	select {
	case got := <-editedCh:
		t.Fatalf("suppressed file edit unexpectedly fired: %q", got)
	case <-time.After(100 * time.Millisecond):
	}
	if dirChanges.Load() != beforeDir {
		t.Fatalf("suppressed directory change unexpectedly incremented dirChanges (%d -> %d)", beforeDir, dirChanges.Load())
	}

	// 3. Zero directory handle locking: renaming or removing the watched folder MUST succeed while watcher is active!
	renamed := filepath.Join(parent, "watched-renamed")
	if err := os.Rename(dir, renamed); err != nil {
		t.Fatalf("watched directory is locked against rename (must hold zero directory handles): %v", err)
	}
	if err := os.RemoveAll(renamed); err != nil {
		t.Fatalf("watched directory is locked against RemoveAll: %v", err)
	}
}

func TestDirWatcherRecoversFromZeroBaselineMod(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "late.png")

	editedCh := make(chan string, 4)
	w := NewDirWatcher(nil, func(p string) { editedCh <- p })
	defer w.Stop()

	// Track a file before it exists -> initial captureBaseline records fileModNano == 0.
	w.Track(dir, missing)
	w.captureBaseline()

	// File appears later -> first poll adopts baseline (no spurious edit yet).
	if err := os.WriteFile(missing, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.pollOnce()

	// Subsequent external edit MUST now be detected (regression test for prevFileMod != 0 permanent miss).
	time.Sleep(30 * time.Millisecond)
	if err := os.WriteFile(missing, []byte("v2-longer-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.pollOnce()
	select {
	case got := <-editedCh:
		if filepath.Base(got) != "late.png" {
			t.Fatalf("expected edit for late.png, got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("failed to detect edit after recovering from zero baseline")
	}
}
