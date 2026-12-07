package ui

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

func writeRaceTestPNG(t *testing.T, path string, w, h int, c color.RGBA) {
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

func newRaceTestHarness(t *testing.T) (*app.State, *AppUI, *myui.Tester, string, string) {
	t.Helper()
	dir := t.TempDir()
	p1 := filepath.Join(dir, "01.png")
	p2 := filepath.Join(dir, "02.png")
	writeRaceTestPNG(t, p1, 320, 240, color.RGBA{R: 220, G: 80, B: 60, A: 255})
	writeRaceTestPNG(t, p2, 320, 240, color.RGBA{R: 60, G: 180, B: 220, A: 255})

	st := app.NewState(&fakeHost{})
	t.Cleanup(func() { st.Cache.Clear() })
	if err := st.OpenPath(p1); err != nil {
		t.Fatal(err)
	}
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 820)
	// Let background decode finish
	for i := 0; i < 40; i++ {
		tt.Frame()
		if _, ast, _ := st.CurrentAsset(); ast != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	return st, uiApp, tt, p1, p2
}

func TestShowClipClearedOutsideQuickEdit(t *testing.T) {
	st, uiApp, tt, _, _ := newRaceTestHarness(t)
	st.SetEditTab(app.EditTabAdjust)
	tt.Frame()
	uiApp.grader.ShowClip = true
	tt.Frame()
	if !uiApp.grader.ShowClip {
		t.Fatal("expected ShowClip to remain enabled inside QuickEdit")
	}

	// Switching to Annotate must clear ShowClip
	st.SetEditTab(app.EditTabAnnotate)
	tt.Frame()
	if uiApp.grader.ShowClip {
		t.Fatal("ShowClip leaked into Annotate mode")
	}

	// Re-enable in Quick Edit then exit back to Inspect -> must clear ShowClip
	st.SetEditTab(app.EditTabAdjust)
	tt.Frame()
	uiApp.grader.ShowClip = true
	st.ExitQuickEdit()
	tt.Frame()
	if uiApp.grader.ShowClip {
		t.Fatal("ShowClip leaked out of QuickEdit into Inspect mode")
	}
}

func TestEscapeDismissesModalsBeforeSlideshow(t *testing.T) {
	st, uiApp, tt, _, _ := newRaceTestHarness(t)
	uiApp.toggleSlideshow(nil)
	tt.Frame()
	if !st.SlideshowActive {
		t.Fatal("expected active slideshow")
	}

	// Open Settings while Slideshow is active; first Esc closes Settings, slideshow stays active
	uiApp.setSettingsOpen(true)
	tt.Frame()
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if st.SettingsOpen {
		t.Fatal("expected first Esc to close Settings")
	}
	if !st.SlideshowActive {
		t.Fatal("first Esc must NOT stop Slideshow while Settings was open")
	}

	// Second Esc stops Slideshow
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if st.SlideshowActive {
		t.Fatal("expected second Esc to stop Slideshow")
	}
}

func TestSlideshowPausesAndRefreshesTimerAcrossModals(t *testing.T) {
	st, uiApp, tt, p1, _ := newRaceTestHarness(t)
	st.Settings.SlideshowInterval = 2
	uiApp.toggleSlideshow(nil)
	tt.Frame()

	// Backdate tick past interval while rename modal is open -> must NOT advance and must refresh anchor
	uiApp.renameOpen = true
	uiApp.slideshowLastTick = time.Now().Add(-10 * time.Second)
	tt.Frame()
	if st.Playlist.Current() != p1 {
		t.Fatalf("slideshow advanced while rename modal was open: %s", st.Playlist.Current())
	}

	// Closing rename modal immediately must NOT jump to next image on frame 0
	uiApp.renameOpen = false
	tt.Frame()
	if st.Playlist.Current() != p1 {
		t.Fatalf("slideshow immediately skipped image right after closing modal: %s", st.Playlist.Current())
	}
}

func TestModalMutualExclusion(t *testing.T) {
	st, uiApp, _, _, _ := newRaceTestHarness(t)
	uiApp.ctxMenuOpen = true
	uiApp.historyPopoverOpen = true

	uiApp.setSettingsOpen(true)
	if !st.SettingsOpen || st.PaletteOpen || st.GalleryOpen || uiApp.ctxMenuOpen || uiApp.historyPopoverOpen {
		t.Fatal("setSettingsOpen(true) failed to dismiss competing overlays/popovers")
	}

	uiApp.setPaletteOpen(true)
	if !st.PaletteOpen || st.SettingsOpen || st.GalleryOpen {
		t.Fatal("setPaletteOpen(true) failed to dismiss Settings/Gallery")
	}

	uiApp.openGallery()
	if !st.GalleryOpen || st.SettingsOpen || st.PaletteOpen {
		t.Fatal("openGallery() failed to dismiss Settings/Palette")
	}
}

func TestSessionEditsRestoreRespectsActiveCropTab(t *testing.T) {
	st, uiApp, tt, p1, p2 := newRaceTestHarness(t)
	st.SetEditTab(app.EditTabAdjust)
	tt.Frame()

	// Modify p1 with SplitCompare enabled, then switch to p2 and enter Crop tab
	uiApp.Recipe.Exposure = 0.5
	uiApp.Recipe.SplitCompare = true
	st.NextImage()
	tt.Frame()
	if st.Playlist.Current() != p2 {
		t.Fatalf("expected p2, got %s", st.Playlist.Current())
	}
	st.SetEditTab(app.EditTabCrop)
	tt.Frame()

	// Navigate back to p1 while actively in Crop tab: CropActive must stay true and SplitCompare must be cleared
	st.PrevImage()
	tt.Frame()
	if st.Playlist.Current() != p1 {
		t.Fatalf("expected p1, got %s", st.Playlist.Current())
	}
	if !st.CropActive {
		t.Fatal("restoring sessionEdits with SplitCompare unexpectedly exited Crop tab")
	}
	if uiApp.Recipe.SplitCompare {
		t.Fatal("SplitCompare must be cleared when restoring sessionEdits inside active Crop tab")
	}
}

func TestGalleryStaysOpenUnderConfirmDeleteEscape(t *testing.T) {
	st, uiApp, tt, _, _ := newRaceTestHarness(t)
	uiApp.openGallery()
	tt.Frame()
	if !st.GalleryOpen {
		t.Fatal("expected GalleryOpen")
	}

	// Open delete confirmation stacked on top of Gallery
	uiApp.confirmDeleteOpen = true
	tt.Frame()

	// Esc dismisses confirmDeleteOpen without closing Gallery underneath
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if uiApp.confirmDeleteOpen {
		t.Fatal("expected Esc to close confirmDeleteOpen")
	}
	if !st.GalleryOpen {
		t.Fatal("Esc dismissed Gallery underneath confirmDeleteOpen")
	}
}
