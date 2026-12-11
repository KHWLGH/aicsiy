package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/i18n"
	"aicsiy/internal/radiance"

	myui "github.com/egoist/mygo/ui"
)

// TestRenameWhileEditingPreservesEditsAndUndo verifies Item 2:
// renaming the actively edited image preserves live Recipe, orientation, Annotations, and Undo history.
func TestRenameWhileEditingPreservesEditsAndUndo(t *testing.T) {
	st, uiApp, tt, p1, p2 := newRaceTestHarness(t)
	st.SetEditTab(app.EditTabAdjust)
	tt.Frame()

	// Build real edits with undo history
	uiApp.recordEditSnapshot()
	uiApp.Recipe.Exposure = 1.25
	uiApp.recordEditSnapshot()
	uiApp.rotateCW()
	uiApp.recordEditSnapshot()
	uiApp.toggleFlipH()
	uiApp.Annotations.Push(editor.Annotation{
		Kind:  editor.AnnotateArrow,
		X0:    0.2,
		Y0:    0.3,
		X1:    0.7,
		Y1:    0.8,
		Color: color.NRGBA{R: 255, A: 255},
		Width: 0.008,
	})
	tt.Frame()

	undoBefore := len(uiApp.editUndo)
	if undoBefore < 3 {
		t.Fatalf("expected >=3 undo snapshots before rename, got %d", undoBefore)
	}

	newPath, err := st.RenameCurrent("01_renamed.png")
	if err != nil {
		t.Fatalf("RenameCurrent failed: %v", err)
	}
	tt.Frame()

	if st.Playlist.Current() != newPath {
		t.Fatalf("expected active path %s, got %s", newPath, st.Playlist.Current())
	}
	if math.Abs(uiApp.Recipe.Exposure-1.25) > 1e-6 {
		t.Fatalf("rename wiped Exposure: got %v, want 1.25", uiApp.Recipe.Exposure)
	}
	if uiApp.editRotation90 != 90 || st.Viewport.Rotation90 != 90 {
		t.Fatalf("rename lost rotation90: edit=%d vp=%d", uiApp.editRotation90, st.Viewport.Rotation90)
	}
	if !uiApp.Recipe.FlipH || !st.Viewport.FlipH {
		t.Fatalf("rename lost FlipH: rec=%v vp=%v", uiApp.Recipe.FlipH, st.Viewport.FlipH)
	}
	if len(uiApp.Annotations.Items) != 1 {
		t.Fatalf("rename wiped Annotations: got %d", len(uiApp.Annotations.Items))
	}
	if len(uiApp.editUndo) != undoBefore {
		t.Fatalf("rename wiped undo stack: got %d, want %d", len(uiApp.editUndo), undoBefore)
	}

	// Switch away to p2 and back to newPath -> edits must still persist under the renamed path
	st.NextImage()
	tt.Frame()
	if st.Playlist.Current() != p2 {
		t.Fatalf("expected p2, got %s", st.Playlist.Current())
	}
	st.PrevImage()
	tt.Frame()
	if st.Playlist.Current() != newPath {
		t.Fatalf("expected %s, got %s", newPath, st.Playlist.Current())
	}
	if math.Abs(uiApp.Recipe.Exposure-1.25) > 1e-6 || len(uiApp.Annotations.Items) != 1 || uiApp.editRotation90 != 90 || !uiApp.Recipe.FlipH {
		t.Fatalf("renamed session edits did not round-trip across image switch: exp=%v rot=%d flipH=%v anns=%d",
			uiApp.Recipe.Exposure, uiApp.editRotation90, uiApp.Recipe.FlipH, len(uiApp.Annotations.Items))
	}
	if _, _, staleOld := uiApp.findSessionEdit(p1); staleOld {
		t.Fatal("old pre-rename path leaked in sessionEdits")
	}
}

// TestDeleteEditedImageDoesNotResurrectZombieSessionEdits verifies Item 3:
// trashing/permanently deleting an edited image never resurrects a zombie sessionEdits entry,
// and externally deleted paths are pruned so unsaved-changes modals never trap the user.
func TestDeleteEditedImageDoesNotResurrectZombieSessionEdits(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "01.png")
	p2 := filepath.Join(dir, "02.png")
	p3 := filepath.Join(dir, "03.png")
	writeRaceTestPNG(t, p1, 160, 120, color.RGBA{200, 60, 60, 255})
	writeRaceTestPNG(t, p2, 160, 120, color.RGBA{60, 200, 60, 255})
	writeRaceTestPNG(t, p3, 160, 120, color.RGBA{60, 60, 200, 255})

	host := &fakeHost{}
	st := app.NewState(host)
	t.Cleanup(func() { st.Cache.Clear() })
	if err := st.OpenPath(p1); err != nil {
		t.Fatal(err)
	}
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1200, 760)
	waitReady(t, st)
	tt.Frame()

	// Edit p1, then Trash p1 -> must NOT resurrect sessionEdits[p1]
	st.SetEditTab(app.EditTabAdjust)
	uiApp.Recipe.Exposure = 0.8
	tt.Frame()
	if !uiApp.HasAnyUnsavedEdits() {
		t.Fatal("expected dirty edits on p1")
	}
	uiApp.trashImagePath(nil, st.Playlist.Current())
	tt.Frame()

	if st.Playlist.Current() != p2 {
		t.Fatalf("expected playlist to advance to p2, got %s", st.Playlist.Current())
	}
	if uiApp.HasAnyUnsavedEdits() || uiApp.UnsavedImageCount() != 0 {
		t.Fatalf("trashing edited p1 resurrected zombie sessionEdits: count=%d map=%v", uiApp.UnsavedImageCount(), uiApp.sessionEdits)
	}
	if !uiApp.RequestWindowClose(func() {}) {
		t.Fatal("RequestWindowClose trapped by zombie sessionEdits after Trash")
	}

	// Edit p2, then Permanently Delete p2 -> must NOT resurrect sessionEdits[p2]
	uiApp.Recipe.Contrast = 25
	tt.Frame()
	uiApp.permDeleteImagePath(nil, st.Playlist.Current())
	tt.Frame()
	if st.Playlist.Current() != p3 {
		t.Fatalf("expected playlist to advance to p3, got %s", st.Playlist.Current())
	}
	if uiApp.HasAnyUnsavedEdits() || uiApp.UnsavedImageCount() != 0 {
		t.Fatalf("perm-deleting edited p2 resurrected zombie sessionEdits: count=%d", uiApp.UnsavedImageCount())
	}

	// Simulate an externally deleted file still lingering in sessionEdits -> must be pruned cleanly
	ghost := filepath.Join(dir, "externally_deleted.png")
	uiApp.sessionEdits[ghost] = &imageSession{recipe: editor.Recipe{Exposure: 1.0}}
	if uiApp.HasAnyUnsavedEdits() || uiApp.UnsavedImageCount() != 0 {
		t.Fatalf("expected stale externally-deleted sessionEdit to be pruned, count=%d", uiApp.UnsavedImageCount())
	}
	if uiApp.JumpToNextUnsaved() {
		t.Fatal("JumpToNextUnsaved should return false after pruning stale entries")
	}
}

// TestDeleteAndRenameModalsSnapshotTargetPath verifies Item 4:
// delete confirmation and rename modals bind strictly to the snapshotted path and abort safely
// if the active image changes underneath them.
func TestDeleteAndRenameModalsSnapshotTargetPath(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "01_first.png")
	p2 := filepath.Join(dir, "02_second.png")
	writeRaceTestPNG(t, p1, 140, 100, color.RGBA{220, 90, 50, 255})
	writeRaceTestPNG(t, p2, 140, 100, color.RGBA{50, 140, 220, 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	st.Settings.ConfirmDelete = true
	t.Cleanup(func() { st.Cache.Clear() })
	if err := st.OpenPath(p1); err != nil {
		t.Fatal(err)
	}
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1200, 760)
	waitReady(t, st)
	tt.Frame()

	// 1. Open Trash confirmation on p1, then simulate p1 disappearing / shifting to p2
	uiApp.requestTrashCurrent(nil)
	if !uiApp.confirmDeleteOpen || uiApp.confirmDeletePath != p1 {
		t.Fatalf("expected confirmDeletePath=%s, got open=%v path=%s", p1, uiApp.confirmDeleteOpen, uiApp.confirmDeletePath)
	}
	st.NextImage()
	tt.Frame()
	if st.Playlist.Current() != p2 {
		t.Fatalf("expected current=p2, got %s", st.Playlist.Current())
	}
	// Modal must still show 01_first.png (the snapshotted target), NOT 02_second.png
	if !tt.HasText("01_first.png") {
		t.Fatal("confirm delete modal failed to display snapshotted filename 01_first.png")
	}
	// Confirming with Enter must abort safely and NEVER trash p2!
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if host.trashCount != 0 {
		t.Fatalf("confirm delete trashed wrong image after active path shifted: trashCount=%d", host.trashCount)
	}
	if _, err := os.Stat(p2); err != nil {
		t.Fatalf("innocent p2 was unexpectedly removed: %v", err)
	}

	// 2. Permanent delete confirmation on p2, then shift back to p1 -> confirming must NOT delete p1!
	uiApp.requestPermDeleteCurrent(nil)
	if !uiApp.confirmDeleteOpen || !uiApp.confirmPermDelete || uiApp.confirmDeletePath != p2 {
		t.Fatalf("expected perm delete snapshotted to p2, got %s", uiApp.confirmDeletePath)
	}
	st.PrevImage()
	tt.Frame()
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if _, err := os.Stat(p1); err != nil {
		t.Fatalf("permanent delete wiped wrong file p1: %v", err)
	}
	if _, err := os.Stat(p2); err != nil {
		t.Fatalf("permanent delete unexpectedly deleted non-active p2: %v", err)
	}

	// 3. Rename modal on p1, then shift to p2 -> submitting must abort safely and NEVER rename p2!
	uiApp.openRenameModal()
	if !uiApp.renameOpen || uiApp.renameTargetPath != p1 {
		t.Fatalf("expected renameTargetPath=%s, got open=%v path=%s", p1, uiApp.renameOpen, uiApp.renameTargetPath)
	}
	uiApp.renameDraft = "hijacked_name"
	st.NextImage()
	tt.Frame()
	uiApp.submitRename(nil)
	if uiApp.renameOpen {
		t.Fatal("expected stale rename modal to close on safe abort")
	}
	if st.Playlist.Current() != p2 {
		t.Fatalf("stale rename unexpectedly renamed p2 to %s", st.Playlist.Current())
	}
	if _, err := os.Stat(p2); err != nil {
		t.Fatalf("p2 disappeared after aborted stale rename: %v", err)
	}
}

type deferredUpdateHost struct {
	fakeHost
	mu       sync.Mutex
	queued   []func()
	holdSave bool
	saveDst  string
}

func (h *deferredUpdateHost) Update(fn func()) {
	if fn == nil {
		return
	}
	h.mu.Lock()
	if h.holdSave {
		h.queued = append(h.queued, fn)
		h.mu.Unlock()
		return
	}
	h.mu.Unlock()
	fn()
}

func (h *deferredUpdateHost) SaveFileDialog(defaultPath string, onPicked func(dstPath string)) {
	if onPicked != nil {
		if h.saveDst != "" {
			onPicked(h.saveDst)
		} else {
			onPicked(defaultPath)
		}
	}
}

func (h *deferredUpdateHost) drainUpdates() {
	for {
		h.mu.Lock()
		if len(h.queued) == 0 {
			h.mu.Unlock()
			return
		}
		batch := h.queued
		h.queued = nil
		h.mu.Unlock()
		for _, fn := range batch {
			fn()
		}
	}
}

// TestAsyncSaveOverwriteAndSaveAsPreservePostSaveEdits verifies Item 5:
// newer edits made while async Overwrite or Save As is running in the background are never wiped.
func TestAsyncSaveOverwriteAndSaveAsPreservePostSaveEdits(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "photo1.png")
	p2 := filepath.Join(dir, "photo2.png")
	writeRaceTestPNG(t, p1, 120, 90, color.RGBA{180, 120, 80, 255})
	writeRaceTestPNG(t, p2, 120, 90, color.RGBA{80, 120, 180, 255})

	host := &deferredUpdateHost{}
	st := app.NewState(host)
	t.Cleanup(func() { st.Cache.Clear() })
	if err := st.OpenPath(p1); err != nil {
		t.Fatal(err)
	}
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1200, 760)
	waitReady(t, st)
	tt.Frame()

	// 1. Async Overwrite while user makes a newer edit before finish() runs
	st.SetEditTab(app.EditTabAdjust)
	uiApp.Recipe.Exposure = 0.5
	tt.Frame()

	host.mu.Lock()
	host.holdSave = true
	host.mu.Unlock()

	onDoneFired := false
	uiApp.saveOverwriteCurrentWithOpts(nil, func() { onDoneFired = true }, false)
	if !uiApp.WaitForPendingSaves(5 * time.Second) {
		t.Fatal("timed out waiting for async overwrite goroutine")
	}

	// User makes NEW edits before finish() executes on the UI thread!
	uiApp.Recipe.Exposure = 1.75
	uiApp.Annotations.Push(editor.Annotation{Kind: editor.AnnotateRect, X0: 0.1, Y0: 0.1, X1: 0.5, Y1: 0.5})

	host.mu.Lock()
	host.holdSave = false
	host.mu.Unlock()
	host.drainUpdates()

	if math.Abs(uiApp.Recipe.Exposure-1.75) > 1e-6 {
		t.Fatalf("async overwrite wiped newer post-save Exposure: got %v, want 1.75", uiApp.Recipe.Exposure)
	}
	if len(uiApp.Annotations.Items) != 1 {
		t.Fatalf("async overwrite wiped newer post-save annotation: got %d", len(uiApp.Annotations.Items))
	}
	if onDoneFired {
		t.Fatal("onDone fired prematurely despite newer unsaved post-save edits")
	}

	// 2. Async Save As while user makes newer edits before finish() runs
	uiApp.clearSavePrompt()
	host.saveDst = filepath.Join(dir, "photo1_copy.png")
	host.mu.Lock()
	host.holdSave = true
	host.mu.Unlock()

	uiApp.saveAsCopyAndFinish(nil)
	if !uiApp.WaitForPendingSaves(5 * time.Second) {
		t.Fatal("timed out waiting for async Save As goroutine")
	}

	// Make another newer edit before Save As finish() runs
	uiApp.Recipe.Contrast = 42

	host.mu.Lock()
	host.holdSave = false
	host.mu.Unlock()
	host.drainUpdates()

	if math.Abs(uiApp.Recipe.Contrast-42) > 1e-6 || math.Abs(uiApp.Recipe.Exposure-1.75) > 1e-6 {
		t.Fatalf("async Save As wiped newer post-save edits: exp=%v con=%v", uiApp.Recipe.Exposure, uiApp.Recipe.Contrast)
	}
	if !uiApp.hasUnsavedEdits() {
		t.Fatal("expected newer edits to remain marked unsaved after Save As")
	}

	// 3. Async Overwrite when user makes newer edit and switches away to p2 before finish() runs
	st.SetEditTab(app.EditTabAdjust)
	uiApp.Recipe.Exposure = 0.4
	host.mu.Lock()
	host.holdSave = true
	host.mu.Unlock()
	uiApp.saveOverwriteCurrentWithOpts(nil, nil, false)
	if !uiApp.WaitForPendingSaves(5 * time.Second) {
		t.Fatal("timed out waiting for switched-away overwrite goroutine")
	}
	// Make newer edit on p1 and switch to p2 -> flushes Exposure=1.9 into sessionEdits[p1]
	uiApp.Recipe.Exposure = 1.9
	st.NextImage()
	tt.Frame()
	if st.Playlist.Current() != p2 {
		t.Fatalf("expected p2, got %s", st.Playlist.Current())
	}
	host.mu.Lock()
	host.holdSave = false
	host.mu.Unlock()
	host.drainUpdates()

	_, sess, hasSess := uiApp.findSessionEdit(p1)
	if !hasSess || math.Abs(sess.recipe.Exposure-1.9) > 1e-6 {
		t.Fatalf("async overwrite deleted newer switched-away sessionEdits[p1]: hasSess=%v sess=%+v", hasSess, sess)
	}
	st.PrevImage()
	tt.Frame()

	// 4. Async Save As when user makes NO further edits -> clears edits cleanly
	host.saveDst = filepath.Join(dir, "photo1_copy2.png")
	uiApp.saveAsCopyAndFinish(nil)
	if !uiApp.WaitForPendingSaves(5 * time.Second) {
		t.Fatal("timed out waiting for second Save As")
	}
	if uiApp.hasUnsavedEdits() {
		t.Fatal("expected unmodified Save As to clear edits on finish")
	}
}

// TestResetCropInverseTransformsAnnotationsAndClearsMosaicCache verifies Item 1:
// all 8 D4 states invert cleanly and clicking qe-reset-crop restores annotation coordinates
// back to unrotated/unflipped space while clearing the mosaic cache.
func TestResetCropInverseTransformsAnnotationsAndClearsMosaicCache(t *testing.T) {
	// Exhaustive 8-state D4 mathematical round-trip test (T = Flip o Rot, T^-1 = Rot^-1 o Flip^-1)
	const ox, oy = 0.2, 0.3
	rotCW := func(x, y float64) (float64, float64) { return 1.0 - y, x }
	for _, rot := range []int{0, 90, 180, 270} {
		for _, fh := range []bool{false, true} {
			for _, fv := range []bool{false, true} {
				px, py := ox, oy
				for k := 0; k < rot/90; k++ {
					px, py = rotCW(px, py)
				}
				if fh {
					px = 1.0 - px
				}
				if fv {
					py = 1.0 - py
				}
				a := &AppUI{}
				a.Annotations.Items = []editor.Annotation{{
					Kind:       editor.AnnotateMosaic,
					X0:         px,
					Y0:         py,
					X1:         px,
					Y1:         py,
					Points:     [][2]float64{{px, py}},
					Strokes:    [][][2]float64{{{px, py}}},
					ErasePaths: []editor.EraserStroke{{Radius: 0.02, Points: [][2]float64{{px, py}}}},
				}}
				a.inverseTransformAnnotations(rot, fh, fv)
				got := a.Annotations.Items[0]
				if math.Abs(got.X0-ox) > 1e-9 || math.Abs(got.Y0-oy) > 1e-9 ||
					math.Abs(got.Points[0][0]-ox) > 1e-9 || math.Abs(got.Points[0][1]-oy) > 1e-9 ||
					math.Abs(got.Strokes[0][0][0]-ox) > 1e-9 || math.Abs(got.Strokes[0][0][1]-oy) > 1e-9 ||
					math.Abs(got.ErasePaths[0].Points[0][0]-ox) > 1e-9 || math.Abs(got.ErasePaths[0].Points[0][1]-oy) > 1e-9 {
					t.Fatalf("D4 inverse mismatch for rot=%d flipH=%v flipV=%v: got (%.4f,%.4f), want (%.4f,%.4f)",
						rot, fh, fv, got.X0, got.Y0, ox, oy)
				}
			}
		}
	}

	// End-to-end qe-reset-crop button test in Quick Edit Crop tab
	st, uiApp, tt, _, _ := newRaceTestHarness(t)
	st.Lang = i18n.LangEN
	st.SetEditTab(app.EditTabCrop)
	tt.Frame()

	// Add mosaic covering original (0.2, 0.3) -> (0.4, 0.5)
	uiApp.Annotations.Push(editor.Annotation{
		Kind:        editor.AnnotateMosaic,
		MosaicShape: editor.MosaicShapeRect,
		MosaicMode:  editor.MosaicPixelate,
		X0:          0.2,
		Y0:          0.3,
		X1:          0.4,
		Y1:          0.5,
	})
	uiApp.rotateCW()
	uiApp.toggleFlipH()
	tt.Frame()
	if uiApp.annotateUI.gradedThumb == nil {
		t.Fatal("expected mosaic gradedThumb cache to be populated before reset")
	}

	// Click qe-reset-crop button
	if err := tt.Click(st.Strings().ResetCropBtn); err != nil {
		t.Fatalf("clicking ResetCropBtn failed: %v", err)
	}
	tt.Frame()

	if uiApp.editRotation90 != 0 || uiApp.Recipe.FlipH || uiApp.Recipe.FlipV || st.Viewport.Rotation90 != 0 || st.Viewport.FlipH {
		t.Fatalf("qe-reset-crop failed to reset geometry: rot=%d flipH=%v flipV=%v", uiApp.editRotation90, uiApp.Recipe.FlipH, uiApp.Recipe.FlipV)
	}
	got := uiApp.Annotations.Items[0]
	minX, maxX := math.Min(got.X0, got.X1), math.Max(got.X0, got.X1)
	minY, maxY := math.Min(got.Y0, got.Y1), math.Max(got.Y0, got.Y1)
	if math.Abs(minX-0.2) > 1e-6 || math.Abs(maxX-0.4) > 1e-6 || math.Abs(minY-0.3) > 1e-6 || math.Abs(maxY-0.5) > 1e-6 {
		t.Fatalf("qe-reset-crop desynced mosaic coords: got [%.4f..%.4f, %.4f..%.4f], want [0.2..0.4, 0.3..0.5]", minX, maxX, minY, maxY)
	}

	// Undo must restore rotated+flipped geometry & annotations cleanly
	if !uiApp.performUndo(nil) {
		t.Fatal("expected Undo after qe-reset-crop to succeed")
	}
	if uiApp.editRotation90 != 90 || !uiApp.Recipe.FlipH {
		t.Fatalf("Undo after qe-reset-crop failed to restore geometry: rot=%d flipH=%v", uiApp.editRotation90, uiApp.Recipe.FlipH)
	}
}

// TestHoldOriginalModifiersAndPointerDragGuards verifies Item 6:
// Hold-Original supports modifier chords via c.Modifiers(), HSV pads clear drag on Button < 0,
// and anim-scrubber ignores pointer-move hover/pan drags that did not begin on the scrubber.
func TestHoldOriginalModifiersAndPointerDragGuards(t *testing.T) {
	st, uiApp, tt, _, _ := newRaceTestHarness(t)
	st.SetEditTab(app.EditTabAdjust)
	tt.Frame()

	// 1. Default bare Backslash: works without modifiers, ignored with Ctrl held
	tt.KeyDown(myui.KeyBackslash)
	tt.Frame()
	if !uiApp.CompareHoldActive {
		t.Fatal("expected bare Backslash to activate CompareHoldActive")
	}
	tt.HoldModifiers(myui.Ctrl)
	tt.Frame()
	if uiApp.CompareHoldActive {
		t.Fatal("expected Ctrl+Backslash NOT to activate default bare Backslash Hold-Original")
	}
	tt.KeyUp(myui.KeyBackslash)
	tt.HoldModifiers(0)
	tt.Frame()

	// Rebind Hold-Original to Shift+Backslash -> requires Shift + Backslash
	st.Settings.SetShortcut(app.ShortcutHoldOriginal, app.KeyChord{Mods: myui.Shift, Key: myui.KeyBackslash})
	tt.KeyDown(myui.KeyBackslash)
	tt.Frame()
	if uiApp.CompareHoldActive {
		t.Fatal("expected bare Backslash NOT to activate Shift+Backslash Hold-Original")
	}
	tt.HoldModifiers(myui.Shift)
	tt.Frame()
	if !uiApp.CompareHoldActive {
		t.Fatal("expected Shift+Backslash to activate Hold-Original")
	}
	tt.HoldModifiers(0)
	tt.Frame()
	if uiApp.CompareHoldActive {
		t.Fatal("releasing Shift must deactivate Shift+Backslash Hold-Original")
	}
	tt.KeyUp(myui.KeyBackslash)

	// 2. HSV SV pad & Hue bar release guard when Button < 0
	st.SetEditTab(app.EditTabAnnotate)
	uiApp.annotateUI.ColorPickerOpen = true
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	hueBox, ok := tt.Find("Hue")
	if !ok {
		t.Fatal("expected Hue bar to render inside Annotate color picker")
	}
	// svPad (height 112) sits directly above hueBar with gap=8 inside pickerCard
	svX, svY := hueBox.X+hueBox.W*0.5, hueBox.Y-8-56
	tt.Press(svX, svY)
	tt.Frame()
	if !uiApp.annotateUI.draggingSV {
		t.Fatalf("expected draggingSV=true on pointer down at (%.1f, %.1f) above hueBox=%+v", svX, svY, hueBox)
	}
	tt.CancelPress()
	tt.Move(svX+10, svY+10)
	tt.Frame()
	if uiApp.annotateUI.draggingSV {
		t.Fatal("expected draggingSV to clear when PointerMove arrives with Button < 0")
	}

	hcx, hcy := hueBox.X+hueBox.W*0.5, hueBox.Y+hueBox.H*0.5
	tt.Press(hcx, hcy)
	tt.Frame()
	if !uiApp.annotateUI.draggingHue {
		t.Fatal("expected draggingHue=true on pointer down")
	}
	tt.CancelPress()
	tt.Move(hcx+10, hcy)
	tt.Frame()
	if uiApp.annotateUI.draggingHue {
		t.Fatal("expected draggingHue to clear when PointerMove arrives with Button < 0")
	}

	// 3. Scrubber drag guard: panning across scrubber must NOT hijack playback, while direct click DOES seek
	st.ExitQuickEdit()
	animPath := filepath.Join(t.TempDir(), "anim.gif")
	writeMinimalAnimGIF(t, animPath)
	if err := st.OpenPath(animPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	_, ast, _ := st.CurrentAsset()
	if ast == nil || ast.AnimDecoder == nil {
		t.Fatal("expected animated GIF asset")
	}
	player := ast.EnsurePlayer()
	player.Play()
	tt.Frame()
	if !player.Playing() {
		t.Fatal("expected animated GIF player to be playing")
	}
	playBtnBox, ok := tt.Find(st.Strings().AnimPauseTip)
	if !ok {
		t.Fatalf("expected compact anim playback capsule to render (%q)", st.Strings().AnimPauseTip)
	}
	// Hover the compact anim micro-capsule to expand step controls + scrubber horizontally
	tt.Move(playBtnBox.X+playBtnBox.W*0.5, playBtnBox.Y+playBtnBox.H*0.5)
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find(st.Strings().AnimNextFrameTip); !ok {
		t.Fatalf("expected expanded anim playback HUD to render (%q)", st.Strings().AnimNextFrameTip)
	}
	scrubBox, ok := tt.Find("Animation Scrubber")
	if !ok {
		t.Fatal("expected expanded anim playback HUD to render Animation Scrubber")
	}
	scrubX := scrubBox.X + scrubBox.W*0.5
	scrubY := scrubBox.Y + scrubBox.H*0.5

	// Panning from the open canvas across (scrubX, scrubY) must NOT hijack playback!
	tt.Press(120, 120)
	tt.Move(scrubX, scrubY)
	tt.Frame()
	if uiApp.scrubberDragging {
		t.Fatal("panning from outside must not set scrubberDragging")
	}
	if !player.Playing() {
		t.Fatal("panning across anim-scrubber hijacked playback and paused animation")
	}
	tt.Release(scrubX, scrubY)

	// Direct left-click on scrubber sets scrubberDragging, pauses+seeks, and releases cleanly!
	tt.Press(scrubX, scrubY)
	tt.Frame()
	if !uiApp.scrubberDragging {
		t.Fatalf("expected direct press at (%.1f, %.1f) on anim-scrubber to set scrubberDragging", scrubX, scrubY)
	}
	if player.Playing() {
		t.Fatal("expected direct scrubber click to pause playback for seeking")
	}
	tt.Release(scrubX, scrubY)
	tt.Frame()
	if uiApp.scrubberDragging {
		t.Fatal("expected release to clear scrubberDragging")
	}
}

// TestOversizedTiledMipShrinkNoDoubleCount verifies Item 7:
// oversized tiled raster images compute DisplayBitmap mipShrink from asset.Bitmap.Size(),
// while SVGs still compute shrink from logical asset.Width/Height.
func TestOversizedTiledMipShrinkNoDoubleCount(t *testing.T) {
	overview := image.NewRGBA(image.Rect(0, 0, 379, 12288))
	asset := &decoder.Asset{
		Width:      1080,
		Height:     35000,
		OrigWidth:  1080,
		OrigHeight: 35000,
		Oversized:  true,
		Bitmap:     myui.NewBitmap(overview),
	}
	// Viewing at 1:1 overview resolution (379x12288 physical px)
	dst := myui.Rect{X: 0, Y: 0, W: 379, H: 12288}
	dispShrink := computeDisplayMipShrink(asset, dst, 1.0, editor.FullCrop(), 0)
	logShrink := computeLogicalMipShrink(asset.Width, asset.Height, dst, 1.0, editor.FullCrop(), 0)

	if dispShrink >= 2.0 {
		t.Fatalf("oversized tiled overview double-counted shrink: displayMipShrink=%.3f (want < 2.0 to keep full overview)", dispShrink)
	}
	if math.Abs(dispShrink-0.8) > 0.02 {
		t.Fatalf("expected displayMipShrink ~0.8 (1.0/1.25), got %.3f", dispShrink)
	}
	if logShrink < 2.0 {
		t.Fatalf("expected logicalMipShrink > 2.0 for 35000->12288, got %.3f", logShrink)
	}

	// Verify 90-degree rotation swaps dimensions cleanly too
	dstRot := myui.Rect{X: 0, Y: 0, W: 12288, H: 379}
	dispShrinkRot := computeDisplayMipShrink(asset, dstRot, 1.0, editor.FullCrop(), 90)
	if math.Abs(dispShrinkRot-0.8) > 0.02 {
		t.Fatalf("expected rotated displayMipShrink ~0.8, got %.3f", dispShrinkRot)
	}

	// Verify SVG still uses logical Width/Height (not Bitmap.Size)
	svgAsset := &decoder.Asset{
		Width:  100,
		Height: 100,
		SVG:    &myui.SVG{},
		Bitmap: myui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1024, 1024))),
	}
	svgShrink := computeDisplayMipShrink(svgAsset, myui.Rect{W: 100, H: 100}, 1.0, editor.FullCrop(), 0)
	if math.Abs(svgShrink-0.8) > 0.02 {
		t.Fatalf("expected SVG shrink from logical 100x100 (~0.8), got %.3f", svgShrink)
	}
}

// TestGainMapSDREditPathAndCompareHold verifies Item 8:
// on SDR monitors (!hdrDisplay, both FP16 and non-FP16), GainMap AVIF editing stays on the
// camera-tonemapped SDR base (FloatMode=0, HDRInput=false, GainMap=nil), and only reconstructs
// HDR linear light via GainMap when hdrDisplay == true.
func TestGainMapSDREditPathAndCompareHold(t *testing.T) {
	base := image.NewRGBA(image.Rect(0, 0, 64, 64))
	gmImg := image.NewRGBA(image.Rect(0, 0, 32, 32))
	gmAsset := &decoder.Asset{
		Width:  64,
		Height: 64,
		Bitmap: myui.NewBitmap(base),
		GainMap: &decoder.GainMapSpec{
			Image: gmImg,
		},
	}
	editedRec := editor.NewRecipe()
	editedRec.Saturation = 15

	// 1. Non-FP16 SDR monitor: unedited, edited, and CompareHold must all stay on SDR base
	for _, tc := range []struct {
		name string
		rec  editor.Recipe
		hold bool
	}{
		{"SDR_unedited", editor.NewRecipe(), false},
		{"SDR_edited", editedRec, false},
		{"SDR_hold_orig", editedRec, true},
	} {
		sel := selectGraderInput(gmAsset, tc.rec, true, false, false, tc.hold, 1.0, 1.0)
		if sel.floatMode != 0 || sel.hdrInput || sel.gainMap != nil {
			t.Fatalf("%s: expected SDR base path (FloatMode=0, HDRInput=false, GainMap=nil), got %+v", tc.name, sel)
		}
	}

	// 2. FP16 swapchain on SDR monitor (fp=true, hdr=false): edited must ALSO stay on SDR base
	selFP16SDR := selectGraderInput(gmAsset, editedRec, true, true, false, false, 1.0, 1.0)
	if selFP16SDR.floatMode != 0 || selFP16SDR.hdrInput || selFP16SDR.gainMap != nil {
		t.Fatalf("FP16-on-SDR GainMap edited must stay on SDR base, got %+v", selFP16SDR)
	}

	// 3. True HDR monitor (fp=true, hdr=true): GainMap HDR reconstruction IS active
	selHDR := selectGraderInput(gmAsset, editedRec, true, true, true, false, 1.0, 1.0)
	if selHDR.floatMode != 2 || selHDR.gainMap != gmAsset.GainMap || gmAsset.GainMap.Bitmap == nil {
		t.Fatalf("HDR monitor GainMap expected FloatMode=2 + GainMap active, got %+v", selHDR)
	}

	// 4. Non-GainMap HDR (PQ CICP) on non-FP16 SDR monitor still uses HDRInput proof when edited
	pqAsset := &decoder.Asset{
		Width:         64,
		Height:        64,
		Bitmap:        myui.NewBitmap(base),
		CICPPrimaries: 9,
		CICPTransfer:  16,
	}
	selPQ := selectGraderInput(pqAsset, editedRec, true, false, false, false, 1.0, 1.0)
	if !selPQ.hdrInput || selPQ.cicpTransfer != 16 {
		t.Fatalf("PQ HDR asset on SDR monitor should still use HDRInput proof during edits, got %+v", selPQ)
	}
}

// TestRotated90And270Pan1to1Snap verifies Item 9:
// 90° and 270° rotated 1:1 panning snaps to physical pixels using Viewport.EffectiveSize.
func TestRotated90And270Pan1to1Snap(t *testing.T) {
	for _, rot := range []int{0, 90, 180, 270} {
		vp := app.NewViewport()
		vp.Rotation90 = rot
		imgW, imgH := float32(1920), float32(1080)
		ew, eh := vp.EffectiveSize(imgW, imgH)

		// 1:1 at 100% DPI while panning -> must snap!
		dst1x := myui.Rect{X: 10.3, Y: 20.7, W: ew, H: eh}
		if !shouldSnapStageDst(true, false, false, dst1x, 1.0, vp, imgW, imgH) {
			t.Fatalf("rot=%d: expected 1:1 pan snap at 1.0x DPI (dst=%vx%v)", rot, dst1x.W, dst1x.H)
		}

		// 1:1 at 200% HiDPI while panning -> must snap!
		dst2x := myui.Rect{X: 10.3, Y: 20.7, W: ew / 2, H: eh / 2}
		if !shouldSnapStageDst(true, false, false, dst2x, 2.0, vp, imgW, imgH) {
			t.Fatalf("rot=%d: expected 1:1 pan snap at 2.0x HiDPI (dst=%vx%v)", rot, dst2x.W, dst2x.H)
		}

		// Non-1:1 zoom while panning -> must NOT force snap (smooth pan)
		dstZoomed := myui.Rect{X: 10.3, Y: 20.7, W: ew * 0.65, H: eh * 0.65}
		if shouldSnapStageDst(true, false, false, dstZoomed, 1.0, vp, imgW, imgH) {
			t.Fatalf("rot=%d: non-1:1 zoom should not snap while panning", rot)
		}
	}
}

// TestOver64MPExactCropAndResizePresets verifies Item 10:
// >64MP display-capped assets compute Exact Crop dimensions and 50%/75% Resize presets from SourceDimensions().
func TestOver64MPExactCropAndResizePresets(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "huge.png")
	writeRaceTestPNG(t, p, 80, 60, color.RGBA{100, 150, 200, 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	t.Cleanup(func() { st.Cache.Clear() })
	if err := st.OpenPath(p); err != nil {
		t.Fatal(err)
	}
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 860)
	waitReady(t, st)

	// Simulate >64MP capped asset: display 4000x3000, true source 12000x9000 (108 MP)
	_, ast, _ := st.CurrentAsset()
	if ast == nil {
		t.Fatal("expected decoded asset")
	}
	ast.Width = 4000
	ast.Height = 3000
	ast.OrigWidth = 12000
	ast.OrigHeight = 9000
	ast.Oversized = true

	st.SetEditTab(app.EditTabCrop)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	if uiApp.cropUI.wDraft != "12000" || uiApp.cropUI.hDraft != "9000" {
		t.Fatalf("expected Exact Crop draft 12000x9000 from SourceDimensions, got %sx%s", uiApp.cropUI.wDraft, uiApp.cropUI.hDraft)
	}
	if uiApp.resizeWDraft != "12000" || uiApp.resizeHDraft != "9000" {
		t.Fatalf("expected Resize draft 12000x9000 from SourceDimensions, got %sx%s", uiApp.resizeWDraft, uiApp.resizeHDraft)
	}

	// Output Resize starts collapsed by default; expand it before picking 50% preset.
	if err := tt.Click(uiApp.tr().ResizeHeading); err != nil {
		t.Fatalf("clicking %q failed: %v", uiApp.tr().ResizeHeading, err)
	}
	tt.Frame()

	// Click 50% resize preset -> must resolve to 6000x4500 (not 2000x1500!)
	if err := tt.Click("50%"); err != nil {
		t.Fatalf("clicking 50%% resize preset failed: %v", err)
	}
	tt.Frame()
	if uiApp.Recipe.ResizeW != 6000 || uiApp.Recipe.ResizeH != 4500 {
		t.Fatalf("expected 50%% preset to produce 6000x4500, got %dx%d", uiApp.Recipe.ResizeW, uiApp.Recipe.ResizeH)
	}
}

// TestMosaicParityAndInteractiveDragProxy verifies Items 11A & 13A:
// cropped-space Vignette, Sharpness/Clarity spatial detail, FlipH/FlipV sync, and fast 160px interactive drag proxy.
func TestMosaicParityAndInteractiveDragProxy(t *testing.T) {
	// Build a 256x256 synthetic test preview with left half dark gray (60) and right half bright gray (200)
	src := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			v := uint8(60)
			if x >= 128 {
				v = 200
			}
			src.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}

	a := &AppUI{}

	// 0. FlipH / FlipV parity in mosaic preview
	recFlip := editor.NewRecipe()
	recFlip.FlipH = true
	outFlip := a.ensureGradedMosaicThumb(nil, "p", src, recFlip, 0, 1.0, editor.FullCrop(), mosaicFullMaxSide, false)
	// Original left half is dark (60), right half is bright (200); after FlipH, left half MUST be bright (200)!
	if outFlip.NRGBAAt(64, 128).R < 190 || outFlip.NRGBAAt(448, 128).R > 70 {
		t.Fatalf("expected FlipH to mirror graded mosaic thumb: left=%d right=%d", outFlip.NRGBAAt(64, 128).R, outFlip.NRGBAAt(448, 128).R)
	}

	// 1. Cropped-space Vignette: crop strictly to the right half [0.5..1.0, 0..1].
	// Point u=0.75, v=0.5 is the CENTER of the cropped frame (outU=0.5, outV=0.5 -> zero vignette darkening),
	// whereas in uncropped coords u=0.75 is halfway toward the edge.
	recVig := editor.NewRecipe()
	recVig.Vignette = -50
	cropRight := editor.CropRect{Left: 0.5, Top: 0.0, Right: 1.0, Bottom: 1.0}
	outCrop := a.ensureGradedMosaicThumb(nil, "p", src, recVig, 0, 1.0, cropRight, mosaicFullMaxSide, false)
	// Center of cropped frame in full-image coords is u=0.75 -> x=384, y=256
	cCenter := outCrop.NRGBAAt(384, 256)
	// Edge of cropped frame (u=0.505 -> outU=0.01, outV=0.01 -> corner of crop!)
	cCorner := outCrop.NRGBAAt(260, 4)
	if cCenter.R < 195 {
		t.Fatalf("expected center of cropped frame to have zero vignette darkening (~200), got %d", cCenter.R)
	}
	if cCorner.R >= cCenter.R-25 {
		t.Fatalf("expected cropped corner to be darkened by vignette: corner=%d center=%d", cCorner.R, cCenter.R)
	}

	// 2. Sharpness spatial detail enhances step edge at x=256/257 compared to unsharpened baseline
	recFlat := editor.NewRecipe()
	outFlat := a.ensureGradedMosaicThumb(nil, "p", src, recFlat, 0, 1.0, editor.FullCrop(), mosaicFullMaxSide, false)
	recSharp := editor.NewRecipe()
	recSharp.Sharpness = 100
	outSharp := a.ensureGradedMosaicThumb(nil, "p", src, recSharp, 0, 1.0, editor.FullCrop(), mosaicFullMaxSide, false)
	if outSharp.NRGBAAt(257, 128).R <= outFlat.NRGBAAt(257, 128).R {
		t.Fatalf("expected ApplySpatialDetailSRGB Sharpness to boost bright step edge: sharp=%d flat=%d",
			outSharp.NRGBAAt(257, 128).R, outFlat.NRGBAAt(257, 128).R)
	}
	if outSharp.NRGBAAt(255, 128).R >= outFlat.NRGBAAt(255, 128).R {
		t.Fatalf("expected ApplySpatialDetailSRGB Sharpness to deepen dark step edge: sharp=%d flat=%d",
			outSharp.NRGBAAt(255, 128).R, outFlat.NRGBAAt(255, 128).R)
	}

	// 3. Interactive drag uses fast 160px proxy and throttles immediate rebuilds; drag end restores 512px
	recDrag := editor.NewRecipe()
	recDrag.Exposure = 0.2
	a.annotateUI.clearMosaicCache()
	dragThumb := a.ensureGradedMosaicThumb(nil, "p", src, recDrag, 0, 1.0, editor.FullCrop(), mosaicDragMaxSide, true)
	if max(dragThumb.Bounds().Dx(), dragThumb.Bounds().Dy()) > mosaicDragMaxSide {
		t.Fatalf("expected interactive drag proxy <= %dpx, got %dx%d", mosaicDragMaxSide, dragThumb.Bounds().Dx(), dragThumb.Bounds().Dy())
	}
	// Immediate next drag frame within 33ms returns cached proxy (0ms stall)
	recDrag2 := editor.NewRecipe()
	recDrag2.Exposure = 0.4
	dragThumb2 := a.ensureGradedMosaicThumb(nil, "p", src, recDrag2, 0, 1.0, editor.FullCrop(), mosaicDragMaxSide, true)
	if dragThumb2 != dragThumb {
		t.Fatal("expected immediate back-to-back interactive drag frame to be throttled")
	}
	// Release drag -> immediately restores crisp 512px
	fullThumb := a.ensureGradedMosaicThumb(nil, "p", src, recDrag2, 0, 1.0, editor.FullCrop(), mosaicFullMaxSide, false)
	if max(fullThumb.Bounds().Dx(), fullThumb.Bounds().Dy()) != mosaicFullMaxSide {
		t.Fatalf("expected drag release to restore crisp %dpx thumb, got %dx%d", mosaicFullMaxSide, fullThumb.Bounds().Dx(), fullThumb.Bounds().Dy())
	}
}

// TestTransparentHistogramVignetteUVNoDrift verifies Item 11B:
// transparent pixels skipped before binning never drift Vignette UV coordinates.
func TestTransparentHistogramVignetteUVNoDrift(t *testing.T) {
	// 1. 64x64 image: ONLY the exact center 8x8 block (28..35, 28..35) is opaque mid-bright gray (200);
	// all surrounding pixels are fully transparent (alpha=0).
	centerThumb := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 28; y < 36; y++ {
		for x := 28; x < 36; x++ {
			centerThumb.SetNRGBA(x, y, color.NRGBA{R: 200, G: 200, B: 200, A: 255})
		}
	}
	recNoVig := editor.NewRecipe()
	recNoVig.Saturation = 1 // triggers graded path without vignette
	recVig := recNoVig
	recVig.Vignette = -50

	histBase := computeGradedHistogram(centerThumb, recNoVig)
	histVig := computeGradedHistogram(centerThumb, recVig)
	if !histBase.Valid || !histVig.Valid {
		t.Fatal("expected valid center histograms")
	}
	// Exact center has dist < 0.42 -> zero vignette darkening -> MeanLuma must match un-vignetted!
	// (Old idx++ bug shifted center pixels to row=0 top edge -> MeanLuma collapsed by >25%!)
	if math.Abs(float64(histVig.MeanLuma-histBase.MeanLuma)) > 1.0 {
		t.Fatalf("transparent histogram Vignette UV drifted off-center: vig=%.2f%% base=%.2f%%", histVig.MeanLuma, histBase.MeanLuma)
	}

	// 2. Corner-only opaque block (56..63, 56..63) MUST be strongly darkened by negative vignette
	cornerThumb := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 56; y < 64; y++ {
		for x := 56; x < 64; x++ {
			cornerThumb.SetNRGBA(x, y, color.NRGBA{R: 200, G: 200, B: 200, A: 255})
		}
	}
	cornerBase := computeGradedHistogram(cornerThumb, recNoVig)
	cornerVig := computeGradedHistogram(cornerThumb, recVig)
	if cornerVig.MeanLuma >= cornerBase.MeanLuma-25.0 {
		t.Fatalf("expected corner pixels to be strongly darkened by negative vignette: vig=%.2f%% base=%.2f%%", cornerVig.MeanLuma, cornerBase.MeanLuma)
	}
}

// TestGalleryAlphaGridSkipsOpaque verifies Item 13B:
// thumbHasAlpha skips opaque formats (JPEG/RAW) and opaque PNGs while detecting transparent PNGs.
func TestGalleryAlphaGridSkipsOpaque(t *testing.T) {
	a := &AppUI{thumbAlphaCache: make(map[string]thumbAlphaEntry)}
	opaqueImg := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for i := 3; i < len(opaqueImg.Pix); i += 4 {
		opaqueImg.Pix[i] = 255
	}
	transImg := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for i := 3; i < len(transImg.Pix); i += 4 {
		transImg.Pix[i] = 255
	}
	transImg.Pix[3] = 128

	if a.thumbHasAlpha("photo.jpg", transImg) {
		t.Fatal("JPEG must always be treated as opaque")
	}
	if a.thumbHasAlpha("raw.cr3", transImg) {
		t.Fatal("RAW must always be treated as opaque")
	}
	if a.thumbHasAlpha("opaque.png", opaqueImg) {
		t.Fatal("opaque PNG should not trigger alpha grid")
	}
	if !a.thumbHasAlpha("transparent.png", transImg) {
		t.Fatal("transparent PNG must trigger alpha grid")
	}
}

type asyncShellHost struct {
	fakeHost
	wallpaperDone chan string
	assocCalls    atomic.Int32
	updateCh      chan func()
}

func (h *asyncShellHost) Update(fn func()) {
	if h.updateCh != nil && fn != nil {
		h.updateCh <- fn
		return
	}
	if fn != nil {
		fn()
	}
}

func (h *asyncShellHost) CopyFilesToClipboard([]string) error { return nil }
func (h *asyncShellHost) SetWallpaper(path string) error {
	if h.wallpaperDone != nil {
		h.wallpaperDone <- path
	}
	return nil
}
func (h *asyncShellHost) PrintFile(string) error    { return nil }
func (h *asyncShellHost) ShowOpenWith(string) error { return nil }
func (h *asyncShellHost) OpenDefaultApps() error    { return nil }
func (h *asyncShellHost) RegisterFileAssociations() error {
	h.assocCalls.Add(1)
	h.associated = true
	return nil
}

// TestAsyncWallpaperAndRenderSafeSRGBPNG verifies Item 12:
// native SetWallpaper runs off the UI thread when ShellExtras is present, and
// renderDisplaySafeSRGBPNG cleanly tone-maps HDR *radiance.Image to an 8-bit sRGB PNG.
func TestAsyncWallpaperAndRenderSafeSRGBPNG(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "wall.png")
	writeRaceTestPNG(t, p, 32, 32, color.RGBA{90, 140, 210, 255})

	host := &asyncShellHost{wallpaperDone: make(chan string, 1)}
	st := app.NewState(host)
	t.Cleanup(func() { st.Cache.Clear() })
	if err := st.OpenPath(p); err != nil {
		t.Fatal(err)
	}
	uiApp := NewAppUI(st)
	waitReady(t, st)

	uiApp.setCurrentAsWallpaper(nil)
	select {
	case gotPath := <-host.wallpaperDone:
		if gotPath != p {
			t.Fatalf("expected native wallpaper path %s, got %s", p, gotPath)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for async native SetWallpaper")
	}

	// Verify HDR *radiance.Image encodes cleanly to an 8-bit sRGB PNG (not 16-bit PQ HDR!)
	hdr := radiance.New(8, 8)
	for i := 0; i < 64; i++ {
		hdr.Set(i, 2.0, 1.0, 0.5, 1.0)
	}
	pngBytes, err := renderDisplaySafeSRGBPNG(hdr, "", editor.NewRecipe(), 0, nil)
	if err != nil {
		t.Fatalf("renderDisplaySafeSRGBPNG(HDR) failed: %v", err)
	}
	dec, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("failed to decode output PNG: %v", err)
	}
	if dec.ColorModel() == color.NRGBA64Model || dec.ColorModel() == color.RGBA64Model {
		t.Fatalf("expected 8-bit sRGB PNG output for wallpaper/print, got 16-bit %T", dec)
	}

	// Verify F5 refreshFolderAndCurrent runs without blocking on ShellExtras host
	uiApp.refreshFolderAndCurrent(nil)
}

func TestAsyncWindowsAssociationRegistration(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows file association settings")
	}
	regStarted := make(chan struct{}, 1)
	regRelease := make(chan struct{})
	assocHost := &asyncAssocHost{
		started: regStarted,
		release: regRelease,
	}
	st2 := app.NewState(assocHost)
	st2.Lang = i18n.LangEN
	t.Cleanup(func() { st2.Cache.Clear() })
	ui2 := NewAppUI(st2)
	ui2.setSettingsOpen(true)
	st2.SettingsCat = app.SettingsGeneral
	tt2 := myui.NewTester(ui2.View, 1200, 900)
	tt2.Frame()
	// Scroll the settings General pane down so the bottom System / Register File Associations section is visible.
	for i := 0; i < 6; i++ {
		tt2.Scroll(700, 450, 0, 120)
		tt2.Frame()
	}
	if err := tt2.Click(st2.Strings().BtnRegisterAssoc); err != nil {
		// Try opposite wheel direction if scroll sign differs
		for i := 0; i < 12; i++ {
			tt2.Scroll(700, 450, 0, -120)
			tt2.Frame()
		}
		if err2 := tt2.Click(st2.Strings().BtnRegisterAssoc); err2 != nil {
			t.Fatalf("clicking RegisterFileAssociations failed: %v / %v", err, err2)
		}
	}
	tt2.Frame()
	select {
	case <-regStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("RegisterFileAssociations did not launch off the UI thread")
	}
	if !ui2.fileAssocBusy.Load() {
		t.Fatal("expected fileAssocBusy=true while async registration is in flight")
	}
	// Second click while busy must be ignored
	_ = tt2.Click(st2.Strings().BtnRegisterAssoc)
	tt2.Frame()
	close(regRelease)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && ui2.fileAssocBusy.Load() {
		time.Sleep(10 * time.Millisecond)
	}
	if ui2.fileAssocBusy.Load() || !ui2.fileAssocCached || assocHost.calls.Load() != 1 {
		t.Fatalf("async file association completion mismatch: busy=%v cached=%v calls=%d",
			ui2.fileAssocBusy.Load(), ui2.fileAssocCached, assocHost.calls.Load())
	}
}

type asyncAssocHost struct {
	asyncShellHost
	started chan struct{}
	release chan struct{}
	calls   atomic.Int32
}

func (h *asyncAssocHost) RegisterFileAssociations() error {
	h.calls.Add(1)
	select {
	case h.started <- struct{}{}:
	default:
	}
	<-h.release
	h.associated = true
	return nil
}

func writeMinimalAnimGIF(t *testing.T, path string) {
	t.Helper()
	// Minimal valid 2-frame 4x4 animated GIF with 100ms delay per frame
	pal := color.Palette{color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}}
	f0 := image.NewPaletted(image.Rect(0, 0, 4, 4), pal)
	f1 := image.NewPaletted(image.Rect(0, 0, 4, 4), pal)
	for i := range f1.Pix {
		f1.Pix[i] = 1
	}
	// Encode via standard library image/gif
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{
		Image: []*image.Paletted{f0, f1},
		Delay: []int{10, 10},
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}
