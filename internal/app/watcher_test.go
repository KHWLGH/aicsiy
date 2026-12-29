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

func TestDirWatcherLateTrackKeepsSecondaryEdit(t *testing.T) {
	dir := t.TempDir()
	second := filepath.Join(dir, "b.png")
	if err := os.WriteFile(second, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	var reloaded string
	w := &DirWatcher{
		dir:           dir,
		secondaryFile: second,
		onFileEdited:  func(path string) { reloaded = path },
	}
	// A poll can initialize the baseline before a queued track event runs.
	w.pollOnce()
	if err := os.WriteFile(second, []byte("edited externally"), 0600); err != nil {
		t.Fatal(err)
	}
	w.captureBaseline()
	w.pollOnce()
	if reloaded != second {
		t.Fatalf("late track lost secondary edit: got %q, want %q", reloaded, second)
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

func TestDirWatcherSetBackgroundPausedResumePoll(t *testing.T) {
	dir := t.TempDir()
	pA := filepath.Join(dir, "a.png")
	if err := os.WriteFile(pA, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	editedCh := make(chan string, 4)
	w := NewDirWatcher(nil, func(p string) { editedCh <- p })
	defer w.Stop()

	w.Track(dir, pA)
	w.captureBaseline()
	w.SetBackgroundPaused(true)
	time.Sleep(30 * time.Millisecond)
	if err := os.WriteFile(pA, []byte("v2-edited-while-paused"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Resuming must trigger an immediate catch-up poll rather than waiting 30s.
	w.SetBackgroundPaused(false)
	select {
	case got := <-editedCh:
		if filepath.Base(got) != "a.png" {
			t.Fatalf("expected catch-up edit for a.png, got %q", got)
		}
	case <-time.After(1500 * time.Millisecond):
		t.Fatal("timed out waiting for catch-up edit notification after resuming watcher")
	}
}

func TestDirWatcherRapidPauseResumeStaleTokens(t *testing.T) {
	dir := t.TempDir()
	pA := filepath.Join(dir, "a.png")
	if err := os.WriteFile(pA, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Case 1: rapid pause(true) -> pause(false) leaves both pauseCh and resumeCh full with w.paused=false.
	// A stale pauseCh token must NOT disable polling or stretch the interval to 30s.
	{
		editedCh := make(chan string, 4)
		w := &DirWatcher{
			suppressed:   make(map[string]time.Time),
			trackCh:      make(chan struct{}, 1),
			pauseCh:      make(chan struct{}, 1),
			resumeCh:     make(chan struct{}, 1),
			pushDirCh:    make(chan struct{}, 1),
			pushEditCh:   make(chan string, 4),
			stopCh:       make(chan struct{}),
			onFileEdited: func(p string) { editedCh <- p },
		}
		w.Track(dir, pA)
		select {
		case <-w.trackCh:
		default:
		}
		w.captureBaseline()
		if err := os.WriteFile(pA, []byte("v2-stale-pause-check"), 0o644); err != nil {
			t.Fatal(err)
		}
		// Simulate true -> false before loop() wakes up.
		w.paused = false
		w.pauseCh <- struct{}{}
		w.resumeCh <- struct{}{}
		go w.loop()
		select {
		case got := <-editedCh:
			if filepath.Base(got) != "a.png" {
				w.Stop()
				t.Fatalf("unexpected edit target %q", got)
			}
		case <-time.After(1 * time.Second):
			w.Stop()
			t.Fatal("resumeCh catch-up poll did not run when w.paused=false")
		}
		// Verify polling remains active (1.2s), not stuck at 30s from a stale pauseCh token.
		if err := os.WriteFile(pA, []byte("v3-active-poll-check-longer"), 0o644); err != nil {
			w.Stop()
			t.Fatal(err)
		}
		select {
		case <-editedCh:
		case <-time.After(2200 * time.Millisecond):
			w.Stop()
			t.Fatal("watcher stayed stuck in paused polling after stale pauseCh token")
		}
		w.Stop()
		if err := os.WriteFile(pA, []byte("v1"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Case 2: rapid pause(false) -> pause(true) leaves both tokens full with w.paused=true.
	// A stale resumeCh token must NOT trigger an immediate catch-up poll while paused.
	for range 12 {
		editedCh := make(chan string, 4)
		w := &DirWatcher{
			suppressed:   make(map[string]time.Time),
			trackCh:      make(chan struct{}, 1),
			pauseCh:      make(chan struct{}, 1),
			resumeCh:     make(chan struct{}, 1),
			pushDirCh:    make(chan struct{}, 1),
			pushEditCh:   make(chan string, 4),
			stopCh:       make(chan struct{}),
			onFileEdited: func(p string) { editedCh <- p },
		}
		w.Track(dir, pA)
		select {
		case <-w.trackCh:
		default:
		}
		w.captureBaseline()
		if err := os.WriteFile(pA, []byte("v2-edited-while-paused-stale"), 0o644); err != nil {
			t.Fatal(err)
		}
		w.paused = true
		w.resumeCh <- struct{}{}
		w.pauseCh <- struct{}{}
		go w.loop()
		select {
		case got := <-editedCh:
			w.Stop()
			t.Fatalf("stale resumeCh token triggered poll while paused: %q", got)
		case <-time.After(40 * time.Millisecond):
		}
		w.Stop()
		if err := os.WriteFile(pA, []byte("v1"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
