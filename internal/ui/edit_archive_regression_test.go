package ui

import (
	"archive/zip"
	"bytes"
	"context"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	myui "github.com/egoist/mygo/ui"
)

func writeRegressionArchive(test *testing.T, target string, names ...string) {
	test.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for index, name := range names {
		entry, err := writer.Create(name)
		if err != nil {
			test.Fatal(err)
		}
		if _, err := entry.Write(makePNGBytes(40+index*32, 30, color.RGBA{R: 60, A: 255})); err != nil {
			test.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(target, buffer.Bytes(), 0600); err != nil {
		test.Fatal(err)
	}
}

func TestRegressionLoadingTIFF(test *testing.T) {
	photo := filepath.Join(test.TempDir(), "pages.tif")
	content := buildCrossModuleTwoPageTIFF(64, 48, color.RGBA{R: 255, A: 255}, color.RGBA{G: 255, A: 255})
	if err := os.WriteFile(photo, content, 0600); err != nil {
		test.Fatal(err)
	}
	before, err := decoder.Decode(context.Background(), photo)
	if err != nil {
		test.Fatal(err)
	}
	defer before.Close()
	if before.PageCount != 2 {
		test.Fatal(before.PageCount)
	}
	host := &deferredUpdateHost{holdSave: true}
	state := app.NewState(host)
	defer state.CloseImage()
	state.Cache = cache.NewRingCache(0, 1, func(ctx context.Context, _ string) (*decoder.Asset, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}, nil)
	viewer := NewAppUI(state)
	if err := state.OpenPath(photo); err != nil {
		test.Fatal(err)
	}
	desktop := myui.NewTester(viewer.View, 1200, 780)
	desktop.Frame()
	desktop.Key(0, myui.KeyE)
	desktop.Frame()
	if state.Mode != app.ModeQuickEdit {
		test.Fatal("E did not enter editor")
	}
	status, _, _ := state.CurrentAsset()
	if status != cache.StateLoading {
		test.Fatal(status)
	}
	allowed, reason := viewer.canOverwriteCurrent()
	if allowed || reason == "" {
		test.Fatal("overwrite enabled before the TIFF page count is known")
	}
	desktop.Key(myui.Cmd|myui.Shift, myui.KeyS)
	desktop.Frame()
	if !viewer.WaitForPendingSaves(5 * time.Second) {
		test.Fatal("timeout")
	}
	host.drainUpdates()
	after, err := decoder.Decode(context.Background(), photo)
	if err != nil {
		test.Fatal(err)
	}
	defer after.Close()
	if !after.HasPages() {
		test.Fatalf("TIFF during loading: %d pages -> one image (PageCount=%d)", before.PageCount, after.PageCount)
	}
}

func TestRegressionOverwriteContinue(test *testing.T) {
	photo := filepath.Join(test.TempDir(), "sample.png")
	writeTestPNG(test, photo, 80, 48, color.RGBA{R: 110, G: 40, B: 20, A: 255})
	host := &deferredUpdateHost{holdSave: true}
	state := app.NewState(host)
	defer state.CloseImage()
	viewer := NewAppUI(state)
	if err := state.OpenPath(photo); err != nil {
		test.Fatal(err)
	}
	waitReady(test, state)
	state.EnterQuickEdit(false)
	viewer.rotateCW()
	viewer.saveOverwriteAndFinish(nil)
	if !viewer.WaitForPendingSaves(5 * time.Second) {
		test.Fatal("timeout")
	}
	desktop := myui.NewTester(viewer.View, 1200, 780)
	desktop.Frame()
	desktop.Key(myui.Cmd, myui.KeyZ)
	desktop.Frame()
	if !viewer.saveInFlight.Load() || viewer.RequestWindowClose(nil) || viewer.editRotation90 != 90 {
		test.Fatal("editing or close allowed before the save callback")
	}
	host.drainUpdates()
	waitReady(test, state)
	saved, _, err := decoder.DecodeSource(context.Background(), photo)
	if err != nil {
		test.Fatal(err)
	}
	if saved.Bounds().Dx() != 48 || viewer.editRotation90 != 0 || state.Mode != app.ModeInspect {
		test.Fatal("overwrite did not reset rotation and reload the image")
	}
	state.EnterQuickEdit(false)
	viewer.Recipe.Exposure = 0.35
	viewer.saveOverwriteAndFinish(nil)
	if !viewer.WaitForPendingSaves(5 * time.Second) {
		test.Fatal("timeout")
	}
	host.drainUpdates()
	final, _, err := decoder.DecodeSource(context.Background(), photo)
	if err != nil {
		test.Fatal(err)
	}
	if final.Bounds() != saved.Bounds() {
		test.Fatalf("exposure-only edit changed dimensions from %v to %v", saved.Bounds(), final.Bounds())
	}
}

func TestRegressionArchiveCase(test *testing.T) {
	container := filepath.Join(test.TempDir(), "case.cbz")
	writeRegressionArchive(test, container, "Photo.png", "photo.png")
	state := app.NewState(&fakeHost{})
	defer state.CloseImage()
	viewer := NewAppUI(state)
	if err := state.OpenPath(container); err != nil {
		test.Fatal(err)
	}
	waitReady(test, state)
	state.EnterQuickEdit(false)
	viewer.Recipe.Exposure = 0.5
	if state.NextImage() || !viewer.hasUnsavedEdits() {
		test.Fatal("editing lost the active archive entry")
	}
	viewer.discardCurrentEdits()
	state.ExitQuickEdit()
	if !state.NextImage() {
		test.Fatal("no second entry")
	}
	waitReady(test, state)
	_, cached, _ := state.CurrentAsset()
	actual, _, err := decoder.DecodeSource(context.Background(), state.Playlist.Current())
	if err != nil {
		test.Fatal(err)
	}
	if cached.Path != state.Playlist.Current() || cached.Width != actual.Bounds().Dx() {
		test.Errorf("screen width %d differs from export source %d", cached.Width, actual.Bounds().Dx())
	}
}

type archivePrintHost struct {
	asyncShellHost
	printed  chan string
	selected string
}

func (host *archivePrintHost) PrintFile(path string) error    { host.printed <- path; return nil }
func (host *archivePrintHost) ShowOpenWith(path string) error { host.selected = path; return nil }

func TestRegressionArchiveShell(test *testing.T) {
	container := filepath.Join(test.TempDir(), "photos.cbz")
	writeRegressionArchive(test, container, "Page1.png")
	host := &archivePrintHost{printed: make(chan string, 1)}
	state := app.NewState(host)
	defer state.CloseImage()
	viewer := NewAppUI(state)
	if err := state.OpenPath(container); err != nil {
		test.Fatal(err)
	}
	waitReady(test, state)
	viewer.openCurrentWithDialog(nil)
	viewer.printCurrentImage(nil)
	select {
	case path := <-host.printed:
		if _, err := os.Stat(path); err != nil {
			test.Errorf("print: %v", err)
		}
		if host.selected != "" {
			test.Errorf("Open With received virtual path %s", host.selected)
		}
		if filepath.Ext(path) == ".png" && filepath.Dir(path) == filepath.Clean(os.TempDir()) {
			_ = os.Remove(path)
		}
	case <-time.After(3 * time.Second):
		test.Fatal("timeout")
	}
}

func TestRegressionHydrationAfterFailedOpen(test *testing.T) {
	folder := test.TempDir()
	photo := filepath.Join(folder, "a.png")
	writeTestPNG(test, photo, 32, 24, color.RGBA{R: 180, A: 255})
	writeTestPNG(test, filepath.Join(folder, "b.png"), 40, 24, color.RGBA{G: 180, A: 255})
	empty := filepath.Join(folder, "empty.zip")
	writeRegressionArchive(test, empty)
	host := &deferredUpdateHost{holdSave: true}
	state := app.NewState(host)
	defer state.CloseImage()
	if !state.OpenPathsFast([]string{photo}) {
		test.Fatal("open photo")
	}
	waitReady(test, state)
	deadline := time.Now().Add(3 * time.Second)
	for {
		host.mu.Lock()
		queued := len(host.queued)
		host.mu.Unlock()
		if queued >= 2 {
			break
		}
		if time.Now().After(deadline) {
			test.Fatal("timeout waiting for folder scan")
		}
		time.Sleep(time.Millisecond)
	}
	if state.OpenPaths([]string{empty}) {
		test.Fatal("empty zip accepted")
	}
	host.drainUpdates()
	state.ApplyPendingHydration()
	if state.Playlist.Len() != 2 {
		test.Errorf("only %d of 2 siblings available after failed archive open", state.Playlist.Len())
	}
	if state.OpenPathsFast([]string{test.TempDir()}) {
		test.Errorf("opening empty folder returned success with previous photo")
	}
}

func TestRegressionArchiveRefresh(test *testing.T) {
	folder := test.TempDir()
	container := filepath.Join(folder, "pages.zip")
	writeRegressionArchive(test, container, "second.png")
	host := &deferredUpdateHost{holdSave: true}
	state := app.NewState(host)
	defer state.CloseImage()
	viewer := NewAppUI(state)
	if err := state.OpenPath(container); err != nil {
		test.Fatal(err)
	}
	waitReady(test, state)
	writeRegressionArchive(test, container, "first.png", "second.png")
	desktop := myui.NewTester(viewer.View, 1200, 780)
	desktop.Frame()
	desktop.Key(0, myui.KeyF5)
	desktop.Frame()
	deadline := time.Now().Add(3 * time.Second)
	for state.Playlist.Len() != 2 && time.Now().Before(deadline) {
		host.drainUpdates()
		time.Sleep(time.Millisecond)
	}
	waitReady(test, state)
	if state.Playlist.Len() != 2 || state.Playlist.Index() != 1 {
		test.Fatalf("F5 selected %s of %d entries", state.Playlist.Current(), state.Playlist.Len())
	}
}

func TestArchiveOpenCancellationIgnoresQueuedResult(test *testing.T) {
	container := filepath.Join(test.TempDir(), "pages.cbz")
	writeRegressionArchive(test, container, "first.png")
	host := &deferredUpdateHost{holdSave: true}
	state := app.NewState(host)
	defer state.CloseImage()
	viewer := NewAppUI(state)
	desktop := myui.NewTester(viewer.View, 1024, 720)
	if !state.OpenPathsFast([]string{container}) {
		test.Fatal("archive request rejected")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		host.mu.Lock()
		queued := len(host.queued)
		host.mu.Unlock()
		if queued != 0 {
			break
		}
		if time.Now().After(deadline) {
			test.Fatal("archive callback not queued")
		}
		time.Sleep(time.Millisecond)
	}
	desktop.Frame()
	if !desktop.HasText(state.Strings().ArchiveOpening) {
		test.Fatal("no archive cancellation hint")
	}
	desktop.Key(0, myui.KeyEscape)
	desktop.Frame()
	host.drainUpdates()
	if state.HasImage() || state.ArchiveOpening() {
		test.Fatal("canceled archive became active")
	}
}

func TestRegressionSaveAsExistingNeighbor(test *testing.T) {
	folder := test.TempDir()
	source := filepath.Join(folder, "1.png")
	target := filepath.Join(folder, "2.png")
	writeTestPNG(test, source, 80, 64, color.RGBA{R: 180, A: 255})
	writeTestPNG(test, target, 40, 30, color.RGBA{G: 180, A: 255})
	host := &deferredUpdateHost{holdSave: true, saveDst: target}
	state := app.NewState(host)
	defer state.CloseImage()
	viewer := NewAppUI(state)
	if err := state.OpenPath(source); err != nil {
		test.Fatal(err)
	}
	waitReady(test, state)
	state.NextImage()
	waitReady(test, state)
	state.PrevImage()
	waitReady(test, state)
	viewer.saveAsCopyAndFinish(nil)
	if !viewer.WaitForPendingSaves(5 * time.Second) {
		test.Fatal("timeout")
	}
	host.drainUpdates()
	state.RefreshFolder()
	state.NextImage()
	waitReady(test, state)
	_, cached, _ := state.CurrentAsset()
	actual, _, err := decoder.DecodeSource(context.Background(), target)
	if err != nil {
		test.Fatal(err)
	}
	if actual.Bounds().Dx() != 80 {
		test.Fatal("disk output not replaced")
	}
	if cached.Width != actual.Bounds().Dx() {
		test.Errorf("opened saved 2.png: display=%d, file=%d", cached.Width, actual.Bounds().Dx())
	}
}

func TestSaveAsFailureKeepsPendingSwitchForRetry(test *testing.T) {
	folder := test.TempDir()
	source := filepath.Join(folder, "source.png")
	writeTestPNG(test, source, 80, 64, color.RGBA{R: 180, A: 255})
	host := &deferredUpdateHost{holdSave: true, saveDst: filepath.Join(source, "unwritable.png")}
	state := app.NewState(host)
	defer state.CloseImage()
	viewer := NewAppUI(state)
	if err := state.OpenPath(source); err != nil {
		test.Fatal(err)
	}
	waitReady(test, state)
	viewer.ToggleQuickEdit()
	viewer.Recipe.Exposure = 0.5
	viewer.ToggleGallery()
	save := func() {
		test.Helper()
		viewer.saveAsCopyAndFinish(nil)
		if !viewer.WaitForPendingSaves(5 * time.Second) {
			test.Fatal("save timed out")
		}
		host.drainUpdates()
	}
	save()
	if state.GalleryOpen || viewer.Recipe.Exposure != 0.5 || viewer.savePrompt != savePromptSwitch || viewer.saveInFlight.Load() {
		test.Fatal("write failure lost edits or pending gallery action")
	}
	host.saveDst = filepath.Join(folder, "copy.png")
	save()
	if !state.GalleryOpen || viewer.hasUnsavedEdits() || state.Mode != app.ModeInspect {
		test.Fatal("successful retry did not resume the original action")
	}
}

func TestRegressionPageEdits(test *testing.T) {
	folder := test.TempDir()
	target := filepath.Join(folder, "0.tif")
	content := buildCrossModuleTwoPageTIFF(64, 48, color.RGBA{R: 255, A: 255}, color.RGBA{G: 255, A: 255})
	if err := os.WriteFile(target, content, 0600); err != nil {
		test.Fatal(err)
	}
	for _, name := range []string{"1.png", "2.png", "3.png", "4.png", "5.png", "6.png", "7.png", "8.png", "9.png"} {
		writeTestPNG(test, filepath.Join(folder, name), 48, 32, color.RGBA{G: 160, A: 255})
	}
	host := &deferredUpdateHost{holdSave: true, saveDst: filepath.Join(folder, "result.png")}
	state := app.NewState(host)
	defer state.CloseImage()
	viewer := NewAppUI(state)
	if err := state.OpenPath(target); err != nil {
		test.Fatal(err)
	}
	waitReady(test, state)
	if !viewer.stepAnimOrPage(1) {
		test.Fatal("cannot step page")
	}
	deadline := time.Now().Add(2 * time.Second)
	for viewer.currentPageIndex() != 1 && time.Now().Before(deadline) {
		host.drainUpdates()
		time.Sleep(time.Millisecond)
	}
	if viewer.currentPageIndex() != 1 {
		test.Fatal("page switch failed")
	}
	state.EnterQuickEdit(false)
	viewer.Recipe.Exposure = -0.4
	newPath, err := state.RenameCurrent("renamed.tif")
	if err != nil {
		test.Fatal(err)
	}
	waitReady(test, state)
	state.ReloadColorManagedImages()
	if state.NextImage() || state.PrevImage() || state.StepPage(1) || viewer.currentPageIndex() != 1 {
		test.Fatal("page changed during Quick Edit")
	}
	if state.Playlist.Current() != newPath || viewer.Recipe.Exposure != -0.4 {
		test.Fatal("wrong state")
	}
	currentPage := viewer.currentPageIndex()
	viewer.saveAsCopyAndFinish(nil)
	if !viewer.WaitForPendingSaves(5 * time.Second) {
		test.Fatal("timeout")
	}
	host.drainUpdates()
	result, _, err := decoder.DecodeSource(context.Background(), host.saveDst)
	if err != nil {
		test.Fatal(err)
	}
	red, green, _, _ := result.At(1, 1).RGBA()
	if red > green {
		test.Errorf("edited green page 2, returned to page %d and saved red page 1", currentPage+1)
	}
}

func TestOverwriteRejectsExternallyChangedFile(test *testing.T) {
	source := filepath.Join(test.TempDir(), "active.png")
	writeTestPNG(test, source, 80, 48, color.RGBA{R: 190, A: 255})
	host := &deferredUpdateHost{holdSave: true}
	state := app.NewState(host)
	defer state.CloseImage()
	viewer := NewAppUI(state)
	if err := state.OpenPath(source); err != nil {
		test.Fatal(err)
	}
	waitReady(test, state)
	viewer.ToggleQuickEdit()
	viewer.rotateCW()
	writeTestPNG(test, source, 240, 120, color.RGBA{G: 165, A: 255})
	before, err := os.ReadFile(source)
	if err != nil {
		test.Fatal(err)
	}
	viewer.saveOverwriteAndFinish(nil)
	if !viewer.WaitForPendingSaves(5 * time.Second) {
		test.Fatal("timeout")
	}
	host.drainUpdates()
	after, err := os.ReadFile(source)
	if err != nil || !bytes.Equal(before, after) || viewer.editRotation90 != 90 || !viewer.isEditingMode() {
		test.Fatal("overwrite changed the replacement image or lost live edits")
	}
}

func TestRegressionUnsavedButtons(test *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		test.Run(language, func(test *testing.T) { checkUnsavedButtons(test, language) })
	}
}

func checkUnsavedButtons(test *testing.T, language string) {
	folder := test.TempDir()
	source := filepath.Join(folder, "1.png")
	target := filepath.Join(folder, "2.png")
	writeTestPNG(test, source, 80, 64, color.RGBA{R: 180, A: 255})
	writeTestPNG(test, target, 40, 30, color.RGBA{G: 180, A: 255})
	state := app.NewState(&fakeHost{})
	defer state.CloseImage()
	state.LoadUserSettings("", []string{language})
	viewer := NewAppUI(state)
	if err := state.OpenPath(source); err != nil {
		test.Fatal(err)
	}
	waitReady(test, state)
	desktop := myui.NewTester(viewer.View, 640, 480)
	desktop.Frame()
	state.EnterQuickEdit(false)
	viewer.Recipe.Exposure = -0.2
	if viewer.RequestWindowClose(func() {}) {
		test.Fatal("missing unsaved prompt")
	}
	desktop.Frame()
	desktop.Advance(200 * time.Millisecond)
	desktop.Frame()
	labels := state.Strings()
	for _, label := range []string{labels.DontSaveBtn, labels.CancelBtn, labels.SaveToCurrentBtn, labels.SaveAsNewBtn} {
		rect, found := desktop.Find(label)
		if !found || rect.W < 32 || rect.X < 65 || rect.X+rect.W > 575 || rect.Y+rect.H > 480 {
			test.Errorf("button %s clipped", label)
		}
	}
}

func TestRegressionQuitFlushesCompletedSave(test *testing.T) {
	photo := filepath.Join(test.TempDir(), "quit_flush.png")
	writeTestPNG(test, photo, 80, 48, color.RGBA{R: 90, G: 130, B: 200, A: 255})
	host := &deferredUpdateHost{holdSave: true}
	state := app.NewState(host)
	defer state.CloseImage()
	viewer := NewAppUI(state)
	if err := state.OpenPath(photo); err != nil {
		test.Fatal(err)
	}
	waitReady(test, state)
	state.EnterQuickEdit(false)
	viewer.rotateCW()
	viewer.saveOverwriteAndFinish(nil)
	if !viewer.WaitForPendingSaves(5 * time.Second) {
		test.Fatal("timeout waiting for background save")
	}
	// Simulate OnBeforeQuit on the UI thread before async host.Update queue drains:
	viewer.FlushCompletedSaves()
	if viewer.saveInFlight.Load() {
		test.Fatal("FlushCompletedSaves did not clear saveInFlight")
	}
	if !viewer.RequestWindowClose(func() {}) {
		test.Fatal("RequestWindowClose blocked quit after FlushCompletedSaves")
	}
	// Draining the queued host.Update afterwards must be a safe no-op.
	host.drainUpdates()
}

func TestRegressionInFlightSaveBlocksModalDiscardAndRename(test *testing.T) {
	photo := filepath.Join(test.TempDir(), "inflight_lock.png")
	writeTestPNG(test, photo, 80, 48, color.RGBA{R: 150, G: 80, B: 40, A: 255})
	host := &deferredUpdateHost{holdSave: true}
	state := app.NewState(host)
	defer state.CloseImage()
	viewer := NewAppUI(state)
	if err := state.OpenPath(photo); err != nil {
		test.Fatal(err)
	}
	waitReady(test, state)
	state.EnterQuickEdit(false)
	viewer.Recipe.Exposure = 0.5
	viewer.saveOverwriteAndFinish(nil)
	if !viewer.WaitForPendingSaves(5 * time.Second) {
		test.Fatal("timeout")
	}
	viewer.requestFinishEditing()
	viewer.openSaveChoiceModal(nil)
	viewer.openRenameModal()
	viewer.discardAndFinish(nil)
	if viewer.savePrompt != savePromptNone || viewer.renameOpen || !viewer.isEditingMode() || viewer.Recipe.Exposure != 0.5 {
		test.Fatalf("in-flight save failed to block modal/rename/discard: prompt=%v rename=%v edit=%v exp=%v",
			viewer.savePrompt, viewer.renameOpen, viewer.isEditingMode(), viewer.Recipe.Exposure)
	}
	host.drainUpdates()
}

func TestRegressionCancelSavePromptPreservesDraftCrop(test *testing.T) {
	photo := filepath.Join(test.TempDir(), "draft_crop.png")
	writeTestPNG(test, photo, 120, 80, color.RGBA{R: 60, G: 180, B: 100, A: 255})
	state := app.NewState(&fakeHost{})
	defer state.CloseImage()
	viewer := NewAppUI(state)
	if err := state.OpenPath(photo); err != nil {
		test.Fatal(err)
	}
	waitReady(test, state)
	state.SetEditTab(app.EditTabCrop)
	viewer.cropUI.draftCrop = viewer.Recipe.Crop
	viewer.cropUI.draftCrop.Left = 0.2
	viewer.cropUI.draftCrop.Right = 0.8
	viewer.cropUI.draftValid = true
	if !viewer.hasPendingCrop() {
		test.Fatal("expected pending draft crop")
	}
	if viewer.RequestWindowClose(func() {}) {
		test.Fatal("expected unsaved prompt for pending draft crop")
	}
	viewer.dismissSavePrompt()
	if !viewer.hasPendingCrop() || viewer.Recipe.Crop.Left != 0 {
		test.Fatalf("cancelling save prompt eagerly committed draft crop: recipe=%+v pending=%v", viewer.Recipe.Crop, viewer.hasPendingCrop())
	}
}

func TestRegressionQueuedExternalOpenDuringSavePrompt(test *testing.T) {
	dir := test.TempDir()
	p1 := filepath.Join(dir, "a.png")
	p2 := filepath.Join(dir, "b.png")
	writeTestPNG(test, p1, 64, 48, color.RGBA{R: 180, A: 255})
	writeTestPNG(test, p2, 64, 48, color.RGBA{B: 180, A: 255})
	state := app.NewState(&fakeHost{})
	defer state.CloseImage()
	state.Settings.OpenTarget = app.OpenAskEveryTime
	viewer := NewAppUI(state)
	if err := state.OpenPath(p1); err != nil {
		test.Fatal(err)
	}
	waitReady(test, state)
	state.EnterQuickEdit(false)
	viewer.Recipe.Exposure = 0.4
	viewer.openSaveChoiceModal(nil)
	if viewer.savePrompt == savePromptNone {
		test.Fatal("expected save prompt open")
	}
	// External open arrives while savePrompt is visible -> must queue, not stack pendingOpenPaths.
	viewer.requestOpenTargets([]string{p2})
	if len(viewer.pendingOpenPaths) != 0 || len(viewer.queuedOpenPaths) != 1 {
		test.Fatalf("expected queued open without modal stacking: pending=%v queued=%v", viewer.pendingOpenPaths, viewer.queuedOpenPaths)
	}
	// Dismissing savePrompt drains the queued open request cleanly.
	viewer.dismissSavePrompt()
	if len(viewer.pendingOpenPaths) != 1 || viewer.pendingOpenPaths[0] != p2 {
		test.Fatalf("expected queued open drained into pendingOpenPaths, got %v", viewer.pendingOpenPaths)
	}
}

type limitedCapHost struct {
	fakeHost
	wallpaperCalls int
}

func (h *limitedCapHost) CopyFilesToClipboard([]string) error { return nil }
func (h *limitedCapHost) SetWallpaper(string) error           { h.wallpaperCalls++; return nil }
func (h *limitedCapHost) PrintFile(string) error              { return nil }
func (h *limitedCapHost) ShowOpenWith(string) error           { return nil }
func (h *limitedCapHost) OpenDefaultApps() error              { return nil }
func (h *limitedCapHost) SupportsOpenWith() bool              { return false }
func (h *limitedCapHost) SupportsPrint() bool                 { return false }
func (h *limitedCapHost) SupportsWallpaper() bool             { return false }
func (h *limitedCapHost) SupportsDefaultApps() bool           { return false }

func TestRegressionShellCapabilitiesHideUnsupportedActions(test *testing.T) {
	host := &limitedCapHost{}
	state := app.NewState(host)
	defer state.CloseImage()
	viewer := NewAppUI(state)
	if viewer.canOpenWith() || viewer.canPrintImage() || viewer.canSetWallpaper() || viewer.canOpenDefaultApps() {
		test.Fatal("expected unsupported platform shell capabilities to report false")
	}
	p := filepath.Join(test.TempDir(), "pic.png")
	writeTestPNG(test, p, 40, 40, color.RGBA{G: 160, A: 255})
	if err := state.OpenPath(p); err != nil {
		test.Fatal(err)
	}
	waitReady(test, state)
	viewer.setCurrentAsWallpaper(nil)
	if host.wallpaperCalls != 0 {
		test.Fatal("SetWallpaper should not be invoked when SupportsWallpaper is false")
	}
}
