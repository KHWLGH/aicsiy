package ui

import (
	"image"
	"image/color"
	"path/filepath"
	"testing"

	"aicsiy/internal/app"
	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

func TestGalleryCapAndEnterExitTrim(t *testing.T) {
	if thumbCapGallery <= galleryPageSize {
		t.Fatalf("thumbCapGallery (%d) must stay > galleryPageSize (%d)", thumbCapGallery, galleryPageSize)
	}
	if thumbCapGallery >= 320 {
		t.Fatalf("expected thumbCapGallery to be right-sized below 320, got %d", thumbCapGallery)
	}

	dir := t.TempDir()
	p := filepath.Join(dir, "a.png")
	writeTestPNG(t, p, 64, 64, color.RGBA{R: 120, G: 180, B: 220, A: 255})
	st := app.NewState(&fakeHost{})
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		uiApp.ReleaseResources()
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	st.OpenPaths([]string{p})
	waitReady(t, st)

	uiApp.toggleGallery()
	if !st.GalleryOpen {
		t.Fatal("expected gallery to open")
	}
	if !uiApp.wantGalleryEnterTrim.Load() {
		t.Fatal("expected gallery entry to schedule deferred stage trim with live Context")
	}
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()
	if uiApp.wantGalleryEnterTrim.Load() {
		t.Fatal("expected View frame to consume wantGalleryEnterTrim")
	}
	if uiApp.lastThumbCap != thumbCapGallery {
		t.Fatalf("gallery entry should keep thumbCapGallery=%d, got %d", thumbCapGallery, uiApp.lastThumbCap)
	}
	if uiApp.lastThumbBytes != thumbBytesGallery {
		t.Fatalf("gallery entry should apply thumbBytesGallery=%d, got %d", thumbBytesGallery, uiApp.lastThumbBytes)
	}

	uiApp.toggleGallery()
	if st.GalleryOpen {
		t.Fatal("expected gallery to close")
	}
	tt.Frame()
	if uiApp.wantGPUTrim.Load() {
		t.Fatal("expected View frame to consume wantGPUTrim after closing gallery")
	}
	if uiApp.lastThumbCap != thumbCapDefault {
		t.Fatalf("after closing gallery expected thumbCapDefault=%d, got %d", thumbCapDefault, uiApp.lastThumbCap)
	}
	if uiApp.lastThumbBytes != thumbBytesDefault {
		t.Fatalf("after closing gallery expected thumbBytesDefault=%d, got %d", thumbBytesDefault, uiApp.lastThumbBytes)
	}

	// Direct GalleryOpen mutation (bypassing toggleGallery) must also trigger stage trim and byte caps.
	uiApp.adjustUI.presetCache.valid = true
	uiApp.adjustUI.presetCache.thumb = image.NewNRGBA(image.Rect(0, 0, 8, 8))
	st.Settings.LowResourceMode = true
	st.GalleryOpen = true
	tt.Frame()
	if uiApp.adjustUI.presetCache.valid || uiApp.adjustUI.presetCache.thumb != nil {
		t.Fatal("direct GalleryOpen=true edge did not trim stage caches")
	}
	if uiApp.lastThumbCap != thumbCapGalleryLow || uiApp.lastThumbBytes != thumbBytesGalleryLow {
		t.Fatalf("direct Low-Res gallery caps = (%d, %d), want (%d, %d)",
			uiApp.lastThumbCap, uiApp.lastThumbBytes, thumbCapGalleryLow, thumbBytesGalleryLow)
	}
	st.GalleryOpen = false
	tt.Frame()
	if uiApp.wantGPUTrim.Load() {
		t.Fatal("direct GalleryOpen=false edge did not schedule and consume GPU trim")
	}
	if uiApp.lastThumbCap != thumbCapDefaultLow || uiApp.lastThumbBytes != thumbBytesDefaultLow {
		t.Fatalf("direct Low-Res exit gallery caps = (%d, %d), want (%d, %d)",
			uiApp.lastThumbCap, uiApp.lastThumbBytes, thumbCapDefaultLow, thumbBytesDefaultLow)
	}
}

func TestSetWindowHiddenAndReleaseResources(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "h.png")
	writeTestPNG(t, p, 64, 64, color.RGBA{R: 50, G: 90, B: 140, A: 255})
	st := app.NewState(&fakeHost{})
	st.Settings.LowResourceMode = true
	st.ApplySettings()
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	st.OpenPaths([]string{p})
	waitReady(t, st)

	// Touch editExtra and presetCache so ReleaseResources proves cleanup.
	thumb := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	_ = uiApp.ensurePresetThumbs(p, thumb)
	ex := uiApp.editExtra()
	ex.customPresetThumbSrc = thumb
	ex.customPresetThumbPath = p

	// Active ruler endpoints must survive minimize buffer release.
	uiApp.pixelInsp.active = true
	uiApp.pixelInsp.tool = PixelToolRuler
	uiApp.pixelInsp.rulerActive = true
	uiApp.pixelInsp.startImgX, uiApp.pixelInsp.startImgY = 2, 3
	uiApp.pixelInsp.endImgX, uiApp.pixelInsp.endImgY = 20, 30
	uiApp.pixelInsp.srcImg = thumb

	uiApp.SetWindowHidden(true)
	if !st.BackgroundPaused() {
		t.Fatal("expected SetWindowHidden(true) to pause background work")
	}
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()
	if uiApp.pixelInsp.srcImg != nil {
		t.Fatal("expected minimize trim to release pixel inspector source image")
	}
	if !uiApp.pixelInsp.rulerActive || uiApp.pixelInsp.endImgX != 20 {
		t.Fatal("expected minimize buffer release to preserve active ruler endpoints")
	}
	if uiApp.adjustUI.presetCache.valid || uiApp.adjustUI.presetCache.thumb != nil {
		t.Fatal("expected minimize trim to clear presetCache")
	}
	if ex.customPresetThumbSrc != nil {
		t.Fatal("expected minimize trim to clear customPresetThumbSrc")
	}
	if uiApp.lastThumbCap != thumbCapHiddenLow || uiApp.lastThumbBytes != thumbBytesHiddenLow {
		t.Fatalf("hidden Low-Res thumb caps = (%d, %d), want (%d, %d)",
			uiApp.lastThumbCap, uiApp.lastThumbBytes, thumbCapHiddenLow, thumbBytesHiddenLow)
	}

	uiApp.SetWindowHidden(false)
	if st.BackgroundPaused() {
		t.Fatal("expected SetWindowHidden(false) to resume background work")
	}

	uiApp.annExtra()
	uiApp.saveExtra()
	uiApp.ReleaseResources()
	uiApp.ReleaseResources()
	if _, present := annotateExtraMap.Load(uiApp); present {
		t.Fatal("annotation state still retains released window")
	}
	if _, present := saveModalExtraMap.Load(uiApp); present {
		t.Fatal("save dialog still retains released window")
	}
	if _, stillPresent := editExtraMap.Load(uiApp); stillPresent {
		t.Fatal("expected ReleaseResources to delete editExtraMap entry")
	}
	if _, stillPresent := wave2bStates.Load(uiApp); stillPresent {
		t.Fatal("expected ReleaseResources to delete wave2bStates entry")
	}
}

func TestExitCompareCleanupAndHistoryEditCount(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "1.png")
	p2 := filepath.Join(dir, "2.png")
	writeTestPNG(t, p1, 32, 32, color.RGBA{R: 255, A: 255})
	writeTestPNG(t, p2, 32, 32, color.RGBA{G: 255, A: 255})
	st := app.NewState(&fakeHost{})
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		uiApp.ReleaseResources()
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	st.OpenPaths([]string{p1, p2})
	waitReady(t, st)
	st.EnterCompareWith(p2)
	_, a1, _ := st.CompareAsset(app.CompareSlotA)
	if a1 != nil {
		uiApp.compareGrader.SDRFallbackBmp = a1.Bitmap
	}
	uiApp.exitCompareCleanup(true)
	if st.Compare.Active {
		t.Fatal("expected compare mode to exit")
	}
	if uiApp.compareGrader.SDRFallbackBmp != nil {
		t.Fatal("expected exitCompareCleanup to clear compareGrader asset refs")
	}
	if !uiApp.wantGPUTrim.Load() {
		t.Fatal("expected exitCompareCleanup to schedule GPU trim")
	}

	checkCount := func(tag string) {
		t.Helper()
		tl, _ := uiApp.buildHistoryTimeline()
		want := max(len(tl)-1, 0)
		if got := uiApp.historyEditCount(); got != want {
			t.Fatalf("%s: historyEditCount()=%d, want %d", tag, got, want)
		}
	}
	checkCount("empty")
	uiApp.recordEditSnapshot()
	checkCount("dup-top")
	uiApp.Recipe.Exposure = 0.5
	checkCount("modified")
	uiApp.recordEditSnapshot()
	uiApp.Recipe.Exposure = 1.0
	checkCount("two-edits")
	_ = uiApp.performUndo(nil)
	checkCount("after-undo")
	uiApp.Recipe.Contrast = 12
	uiApp.Annotations.Items = append(uiApp.Annotations.Items, editor.Annotation{})
	checkCount("after-branch")
}
