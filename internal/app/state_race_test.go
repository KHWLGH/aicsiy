package app

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func writeTestPNG(t *testing.T, path string, w, h int, c color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestApplyPendingHydrationPreservesConcurrentSortChange(t *testing.T) {
	dir := t.TempDir()
	small := filepath.Join(dir, "a_small.png")
	large := filepath.Join(dir, "b_large.png")
	writeTestPNG(t, small, 16, 16, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	// Larger noisy image guarantees larger PNG file size
	img := image.NewRGBA(image.Rect(0, 0, 128, 128))
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x * 7), G: uint8(y * 11), B: uint8((x ^ y) * 5), A: 255})
		}
	}
	f, err := os.Create(large)
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, img)
	f.Close()

	st := NewState(nil)
	defer st.Cache.Clear()
	st.Settings.SortMode = SortByName
	st.Settings.SortDesc = false

	// Simulate OpenPathsFast initial single-file load + stale scanned snapshot from Name ASC
	gen := st.openGen.Add(1)
	st.Playlist.OpenSingle(small)
	scanned := NewPlaylist()
	scanned.SetSort(SortByName, false)
	if _, err := scanned.Open(small); err != nil {
		t.Fatal(err)
	}
	st.hydrateMu.Lock()
	st.pendingHydrate = scanned
	st.pendingHydrateGen = gen
	st.hasPendingHydrate.Store(true)
	st.hydrateMu.Unlock()

	// User changes sort to Size DESC before ApplyPendingHydration runs
	st.Settings.SortMode = SortBySize
	st.Settings.SortDesc = true
	st.Playlist.SetSort(SortBySize, true)

	st.ApplyPendingHydration()

	if st.Playlist.SortMode() != SortBySize || !st.Playlist.SortDesc() {
		t.Fatalf("hydration clobbered concurrent sort: got mode=%v desc=%v", st.Playlist.SortMode(), st.Playlist.SortDesc())
	}
	files := st.Playlist.Files()
	if len(files) != 2 || filepath.Base(files[0]) != "b_large.png" {
		t.Fatalf("expected largest file first after hydration re-sort, got %v", files)
	}
	if filepath.Base(st.Playlist.Current()) != "a_small.png" {
		t.Fatalf("expected active image preserved as a_small.png, got %s", st.Playlist.Current())
	}
}

func TestSetEditTabAndOpenPathStopSlideshowAndCloseGallery(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "1.png")
	p2 := filepath.Join(dir, "2.png")
	writeTestPNG(t, p1, 32, 32, color.RGBA{R: 200, G: 50, B: 50, A: 255})
	writeTestPNG(t, p2, 32, 32, color.RGBA{R: 50, G: 200, B: 50, A: 255})

	st := NewState(nil)
	defer st.Cache.Clear()
	if err := st.OpenPath(p1); err != nil {
		t.Fatal(err)
	}

	st.SlideshowActive = true
	st.SlideshowPaused = true
	st.GalleryOpen = true
	st.PaletteOpen = true
	st.SetEditTab(EditTabAdjust)
	if st.SlideshowActive || st.SlideshowPaused || st.GalleryOpen || st.PaletteOpen {
		t.Fatalf("SetEditTab leaked inspect overlays: ss=%v paused=%v gallery=%v palette=%v",
			st.SlideshowActive, st.SlideshowPaused, st.GalleryOpen, st.PaletteOpen)
	}

	st.ExitQuickEdit()
	st.SlideshowActive = true
	st.GalleryOpen = true
	if err := st.OpenPath(p2); err != nil {
		t.Fatal(err)
	}
	if st.SlideshowActive || st.GalleryOpen {
		t.Fatalf("OpenPath leaked slideshow/gallery state: ss=%v gallery=%v", st.SlideshowActive, st.GalleryOpen)
	}
}

func TestCloseImageSyncsNoUpscaleFit(t *testing.T) {
	st := NewState(nil)
	defer st.Cache.Clear()
	st.Settings.FitNoUpscale = true
	st.ApplySettings()
	st.CloseImage()
	if !st.Viewport.NoUpscaleFit {
		t.Fatal("CloseImage dropped Settings.FitNoUpscale on Viewport")
	}
}

func TestClampPanFitWidthPreservesTopAndBounds(t *testing.T) {
	vp := NewViewport()
	insets := DefaultInspectInsets()
	// Tall image in FitWidth mode
	vp.FitWidth(1200, 800, 1000, 4000, insets)
	topY := vp.OffsetY
	if topY <= 0 {
		t.Fatalf("expected positive top-align OffsetY in FitWidth, got %v", topY)
	}
	// Clamping at same size must preserve top alignment exactly
	vp.ClampPan(1200, 800, 1000, 4000, insets)
	if vp.OffsetX != 0 || vp.OffsetY != topY {
		t.Fatalf("ClampPan disturbed FitWidth top alignment: got (%v,%v) want (0,%v)", vp.OffsetX, vp.OffsetY, topY)
	}
	// Switching to a short image (now fits vertically) must reset stray OffsetY to 0
	vp.ClampPan(1200, 800, 1000, 300, insets)
	if vp.OffsetX != 0 || vp.OffsetY != 0 {
		t.Fatalf("ClampPan failed to clear stray FitWidth OffsetY for short image: got (%v,%v)", vp.OffsetX, vp.OffsetY)
	}
}

func TestReloadCurrentFileInvalidatesInFlightStepPage(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "photo.png")
	writeTestPNG(t, p, 16, 16, color.RGBA{R: 120, G: 80, B: 200, A: 255})

	st := NewState(nil)
	defer st.Cache.Clear()
	if err := st.OpenPath(p); err != nil {
		t.Fatal(err)
	}
	before := st.pageGen.Load()
	st.ReloadCurrentFile()
	if st.pageGen.Load() == before {
		t.Fatal("ReloadCurrentFile must increment pageGen so in-flight StepPage cannot overwrite reloaded asset")
	}
}

func TestRenameCurrentInvalidatesHydrationAndRestoresCacheOnFailure(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "a.png")
	p2 := filepath.Join(dir, "b.png")
	writeTestPNG(t, p1, 16, 16, color.RGBA{R: 200, G: 40, B: 40, A: 255})
	writeTestPNG(t, p2, 16, 16, color.RGBA{R: 40, G: 200, B: 40, A: 255})

	st := NewState(nil)
	defer st.Cache.Clear()

	// 1. Pending pre-rename hydration snapshot must NOT overwrite a completed RenameCurrent.
	gen := st.openGen.Add(1)
	st.Playlist.OpenSingle(p1)
	staleScan := NewPlaylist()
	if _, err := staleScan.Open(p1); err != nil {
		t.Fatal(err)
	}
	st.hydrateMu.Lock()
	st.pendingHydrate = staleScan
	st.pendingHydrateGen = gen
	st.hasPendingHydrate.Store(true)
	st.hydrateMu.Unlock()

	renamed, err := st.RenameCurrent("renamed")
	if err != nil {
		t.Fatalf("RenameCurrent failed: %v", err)
	}
	st.ApplyPendingHydration()
	if filepath.Base(st.Playlist.Current()) != "renamed.png" || st.Playlist.Current() != renamed {
		t.Fatalf("stale hydration clobbered RenameCurrent: got %q, want %q", st.Playlist.Current(), renamed)
	}

	// 2. If os.Rename fails after Cache.Invalidate, syncPrefetch MUST restore the active cache entry.
	// Hold an open handle on Windows (or force rename failure by deleting source right after checking?
	// Even better: rename into a directory path that is NOT caught by os.Stat because case-only/locked,
	// or open the file exclusively via os.Open on Windows so os.Rename returns sharing violation!).
	lockFile, err := os.Open(renamed)
	if err != nil {
		t.Fatal(err)
	}
	defer lockFile.Close()
	if _, err := st.RenameCurrent("blocked_target"); err == nil {
		if runtime.GOOS == "windows" {
			t.Fatal("expected RenameCurrent to fail on Windows while source file is held open")
		}
		// On non-Windows POSIX filesystems, open handles do not block rename.
		return
	}
	state, _, _ := st.CurrentAsset()
	if state == 0 {
		t.Fatalf("RenameCurrent failure left active image uncached (StateEmpty) instead of restoring prefetch")
	}
}
