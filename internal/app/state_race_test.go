package app

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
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
