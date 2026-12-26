package ui

import (
	"bytes"
	"fmt"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

type wave1ShellHost struct {
	fakeHost
	mu           sync.Mutex
	copiedImages [][]byte
	copiedFiles  [][]string
	printedFiles []string
	wallpapers   []string
	openWith     []string
}

func (h *wave1ShellHost) WriteClipboardImage(data []byte) error {
	h.mu.Lock()
	h.copiedImages = append(h.copiedImages, append([]byte(nil), data...))
	h.mu.Unlock()
	return nil
}

func (h *wave1ShellHost) CopyFilesToClipboard(paths []string) error {
	h.mu.Lock()
	h.copiedFiles = append(h.copiedFiles, append([]string(nil), paths...))
	h.mu.Unlock()
	return nil
}

func (h *wave1ShellHost) ShowOpenWith(path string) error {
	h.mu.Lock()
	h.openWith = append(h.openWith, path)
	h.mu.Unlock()
	return nil
}

func (h *wave1ShellHost) PrintFile(path string) error {
	h.mu.Lock()
	h.printedFiles = append(h.printedFiles, path)
	h.mu.Unlock()
	return nil
}

func (h *wave1ShellHost) SetWallpaper(path string) error {
	h.mu.Lock()
	h.wallpapers = append(h.wallpapers, path)
	h.mu.Unlock()
	return nil
}

func (h *wave1ShellHost) OpenDefaultApps() error              { return nil }
func (h *wave1ShellHost) IsShellThumbnailRegistered() bool    { return false }
func (h *wave1ShellHost) RegisterShellThumbnail() error       { return nil }
func (h *wave1ShellHost) UnregisterShellThumbnail() error     { return nil }
func (h *wave1ShellHost) IsShellThumbnailAvailable() bool     { return false }
func (h *wave1ShellHost) SupportsOpenWith() bool              { return true }
func (h *wave1ShellHost) SupportsPrint() bool                 { return true }
func (h *wave1ShellHost) SupportsWallpaper() bool             { return true }
func (h *wave1ShellHost) SupportsDefaultApps() bool           { return false }

func TestWave1ZoomPopoverDynamicShortcutsFitHeightAndCustomPercent(t *testing.T) {
	dir := t.TempDir()
	panoPath := filepath.Join(dir, "panorama.png")
	writeTestPNG(t, panoPath, 3200, 400, color.RGBA{R: 70, G: 130, B: 210, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	st.OpenPaths([]string{panoPath})
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()
	tr := uiApp.tr()

	openZoomPopover := func() {
		pct := st.Viewport.Percent(st.StageW, st.StageH, 3200, 400, st.ActiveInsets())
		pctStr := fmt.Sprintf("%d%%", pct)
		r, ok := tt.Find(pctStr)
		if !ok {
			t.Fatalf("missing zoom pill %q; texts=%v", pctStr, tt.Texts())
		}
		tt.ClickAt(r.X+r.W*0.5, r.Y+r.H*0.5)
		tt.Frame()
	}

	// 1. Dynamic shortcut labels: Fit Width shows "2" (NOT legacy hardcoded "W"), and syncs live on rebind!
	openZoomPopover()
	for _, txt := range tt.Texts() {
		if txt == "W" {
			t.Fatalf("zoom popover must NOT hardcode 'W' for Fit Width; texts=%v", tt.Texts())
		}
	}
	if !tt.HasText("2") || !tt.HasText("0") || !tt.HasText("1") || !tt.HasText(tr.ZoomStopFitHeight) {
		t.Fatalf("expected dynamic shortcuts 0/2/1 and Fit Height stop; texts=%v", tt.Texts())
	}
	st.Settings.SetShortcut(app.ShortcutFitWidth, app.KeyChord{Key: myui.KeyF4})
	tt.Frame()
	if !tt.HasText("F4") {
		t.Fatalf("expected zoom popover Fit Width shortcut to sync dynamically to F4; texts=%v", tt.Texts())
	}

	// 2. Click Fit Height on ultra-wide 3200x400 panorama -> FitHeightMode=true, left-aligned!
	if err := tt.Click(tr.ZoomStopFitHeight); err != nil {
		t.Fatalf("click Fit Height failed: %v", err)
	}
	tt.Frame()
	if !st.Viewport.FitHeightMode || st.Viewport.FitMode {
		t.Fatalf("expected FitHeightMode=true after clicking Fit Height")
	}
	if st.Viewport.OffsetX <= 0 {
		t.Fatalf("expected ultra-wide panorama in Fit Height to align to left edge (OffsetX > 0), got %.1f", st.Viewport.OffsetX)
	}

	// 3. Exact % input: typing "137" + Enter applies 137% and closes popover; Escape cancels without changing zoom.
	openZoomPopover()
	rInp, ok := tt.Find(tr.ZoomCustomPlaceholder)
	if !ok {
		t.Fatalf("missing custom zoom percent input %q", tr.ZoomCustomPlaceholder)
	}
	tt.ClickAt(rInp.X+rInp.W*0.5, rInp.Y+rInp.H*0.5)
	tt.Frame()
	tt.Type("137")
	tt.Frame()
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if uiApp.zoom.anyOpen() {
		t.Fatal("expected Enter on custom zoom percent input to close popover")
	}
	if got := st.Viewport.Percent(st.StageW, st.StageH, 3200, 400, st.ActiveInsets()); got != 137 {
		t.Fatalf("expected custom percent Enter to set 137%%, got %d%%", got)
	}

	openZoomPopover()
	rInp, _ = tt.Find(tr.ZoomCustomPlaceholder)
	tt.ClickAt(rInp.X+rInp.W*0.5, rInp.Y+rInp.H*0.5)
	tt.Frame()
	tt.Type("250")
	tt.Frame()
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if uiApp.zoom.anyOpen() {
		t.Fatal("expected Escape on custom zoom percent input to close popover")
	}
	if got := st.Viewport.Percent(st.StageW, st.StageH, 3200, 400, st.ActiveInsets()); got != 137 {
		t.Fatalf("expected Escape to preserve 137%% zoom, got %d%%", got)
	}
}

func TestWave1CompareRoutingSplitRightClickZoomAndShortcuts(t *testing.T) {
	dir := t.TempDir()
	pA := filepath.Join(dir, "01_red_slot_a.png")
	pB := filepath.Join(dir, "02_green_slot_b.png")
	writeTestPNG(t, pA, 320, 200, color.RGBA{R: 220, G: 30, B: 30, A: 255})
	writeTestPNG(t, pB, 160, 120, color.RGBA{R: 30, G: 210, B: 50, A: 255})

	host := &wave1ShellHost{}
	st := app.NewState(host)
	st.Settings.Language = "en"
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	st.OpenPaths([]string{pA, pB})
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()
	tr := uiApp.tr()

	// Enter Compare mode: Slot A = pA (focused), Slot B = pB.
	st.EnterCompare()
	waitCompareReady(t, st, app.CompareSlotA)
	waitCompareReady(t, st, app.CompareSlotB)
	tt.Frame()

	// 1. ScopeCompare keyboard shortcuts: Q (focus), X (swap), W (layout), K (sync).
	tt.Key(0, myui.KeyQ)
	tt.Frame()
	if st.Compare.Focus != app.CompareSlotB {
		t.Fatalf("expected Q to switch Compare focus to Slot B, got %v", st.Compare.Focus)
	}
	tt.Key(0, myui.KeyX)
	tt.Frame()
	if st.Compare.SlotA.Path != pB || st.Compare.SlotB.Path != pA {
		t.Fatalf("expected X to swap A/B, got A=%q B=%q", st.Compare.SlotA.Path, st.Compare.SlotB.Path)
	}
	// Swap back so A=pA, B=pB with Slot B focused.
	tt.Key(0, myui.KeyX)
	tt.Frame()
	tt.Key(0, myui.KeyK)
	tt.Frame()
	if st.Compare.SyncLock {
		t.Fatal("expected K to toggle Compare SyncLock off")
	}
	tt.Key(0, myui.KeyK)
	tt.Frame()
	if !st.Compare.SyncLock {
		t.Fatal("expected second K to toggle Compare SyncLock on")
	}
	tt.Key(0, myui.KeyW)
	tt.Frame()
	if st.Compare.Layout != app.CompareSplit {
		t.Fatalf("expected W to switch Compare layout to Split, got %v", st.Compare.Layout)
	}

	// 2. Split View right-click on right half (x > splitX) auto-focuses Slot B; left half focuses Slot A.
	st.SetCompareFocus(app.CompareSlotA)
	tt.Frame()
	tt.RightClickAt(960, 400)
	tt.Frame()
	if st.Compare.Focus != app.CompareSlotB {
		t.Fatalf("expected right-clicking right half of Split View to switch focus to Slot B, got %v", st.Compare.Focus)
	}
	if !tt.HasText(tr.CompareReplaceB) {
		t.Fatalf("expected Split View right-half context menu to target Slot B (%q), texts=%v", tr.CompareReplaceB, tt.Texts())
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	tt.RightClickAt(260, 400)
	tt.Frame()
	if st.Compare.Focus != app.CompareSlotA {
		t.Fatalf("expected right-clicking left half of Split View to switch focus to Slot A, got %v", st.Compare.Focus)
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	// Switch focus to Slot B (pB) for routing tests.
	st.SetCompareFocus(app.CompareSlotB)
	tt.Frame()

	// 3. R / Shift+R / H / V in Compare mutate ONLY focused Slot B viewport and NEVER pollute hidden st.Viewport!
	tt.Key(0, myui.KeyR)
	tt.Key(0, myui.KeyH)
	tt.Frame()
	if st.Viewport.Rotation90 != 0 || st.Viewport.FlipH || st.Viewport.FlipV {
		t.Fatalf("Compare R/H must NEVER contaminate hidden main st.Viewport: got rot=%d flip=(%v,%v)",
			st.Viewport.Rotation90, st.Viewport.FlipH, st.Viewport.FlipV)
	}
	if st.Compare.SlotB.Viewport.Rotation90 != 90 || !st.Compare.SlotB.Viewport.FlipH {
		t.Fatalf("expected Compare R/H to transform focused Slot B, got rot=%d flipH=%v",
			st.Compare.SlotB.Viewport.Rotation90, st.Compare.SlotB.Viewport.FlipH)
	}
	// Reset Slot B orientation before pixel color check.
	tt.Key(0, myui.KeyH)
	tt.Key(myui.Shift, myui.KeyR)
	tt.Frame()

	// 4. Ctrl+Alt+C (Copy File), Ctrl+P (Print), Ctrl+C (Copy Image), Ctrl+S (Save As), and Command Palette target focused Slot B!
	tt.Key(myui.Cmd|myui.Alt, myui.KeyC)
	tt.Frame()
	host.mu.Lock()
	gotCopiedFiles := append([][]string(nil), host.copiedFiles...)
	host.mu.Unlock()
	if len(gotCopiedFiles) != 1 || len(gotCopiedFiles[0]) != 1 || gotCopiedFiles[0][0] != pB {
		t.Fatalf("expected Ctrl+Alt+C in Compare to copy focused Slot B (%q), got %v", pB, gotCopiedFiles)
	}

	tt.Key(myui.Cmd, myui.KeyP)
	tt.Frame()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		host.mu.Lock()
		n := len(host.printedFiles)
		host.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	host.mu.Lock()
	printed := append([]string(nil), host.printedFiles...)
	host.mu.Unlock()
	if len(printed) == 0 || printed[0] != pB {
		t.Fatalf("expected Ctrl+P in Compare to print focused Slot B (%q), got %v", pB, printed)
	}

	tt.Key(myui.Cmd, myui.KeyC)
	tt.Frame()
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		host.mu.Lock()
		n := len(host.copiedImages)
		host.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	host.mu.Lock()
	var clipBytes []byte
	if len(host.copiedImages) > 0 {
		clipBytes = host.copiedImages[0]
	}
	host.mu.Unlock()
	clipImg, err := png.Decode(bytes.NewReader(clipBytes))
	if err != nil {
		t.Fatalf("decode copied Compare image failed: %v", err)
	}
	if clipImg.Bounds().Dx() != 160 || clipImg.Bounds().Dy() != 120 {
		t.Fatalf("expected Ctrl+C in Compare to copy focused Slot B (160x120), got %dx%d", clipImg.Bounds().Dx(), clipImg.Bounds().Dy())
	}

	saveDst := filepath.Join(dir, "saved_slot_b.png")
	host.saveDst = saveDst
	tt.Key(myui.Cmd, myui.KeyS)
	tt.Frame()
	if !uiApp.WaitForPendingSaves(3 * time.Second) {
		t.Fatal("timed out waiting for Compare Save As")
	}
	f, err := os.Open(saveDst)
	if err != nil {
		t.Fatalf("Compare Save As output missing: %v", err)
	}
	cfg, err := png.DecodeConfig(f)
	_ = f.Close()
	if err != nil || cfg.Width != 160 || cfg.Height != 120 {
		t.Fatalf("expected Ctrl+S in Compare to save focused Slot B (160x120), got %dx%d err=%v", cfg.Width, cfg.Height, err)
	}

	// Command Palette: Reveal & Actual Size operate on focused Slot B!
	entries := uiApp.buildPaletteEntries()
	findEntry := func(id string) paletteEntry {
		for _, e := range entries {
			if e.id == id {
				return e
			}
		}
		t.Fatalf("missing palette entry %q", id)
		return paletteEntry{}
	}
	findEntry("cmd-reveal").run(nil)
	if host.revealedPath != pB {
		t.Fatalf("expected palette Reveal in Compare to reveal focused Slot B (%q), got %q", pB, host.revealedPath)
	}
	findEntry("cmd-actual").run(nil)
	tt.Frame()
	if st.Compare.SlotB.Viewport.FitMode {
		t.Fatal("expected palette Actual Size in Compare to zoom focused Slot B to 100%")
	}
	if !st.Viewport.FitMode {
		t.Fatal("palette Actual Size in Compare must NOT mutate hidden main st.Viewport")
	}

	// 5. Compare bottom bar zoom readout opens Zoom Popover menu & supports scroll fine-stepping!
	paneW, paneH := comparePaneSize(st.Compare.Layout, st.StageW, st.StageH)
	paneIns := comparePaneInsets(st.Compare.Layout, st.ActiveInsets(), st.PureCanvas)
	pctBefore := st.Compare.SlotB.Viewport.Percent(paneW, paneH, 160, 120, paneIns)
	pctStr := fmt.Sprintf("%d%%", pctBefore)
	rZoom, ok := tt.Find(pctStr)
	if !ok {
		t.Fatalf("missing Compare zoom pill %q; texts=%v", pctStr, tt.Texts())
	}
	tt.Scroll(rZoom.X+rZoom.W*0.5, rZoom.Y+rZoom.H*0.5, 0, -30)
	tt.Frame()
	pctAfterScroll := st.Compare.SlotB.Viewport.Percent(paneW, paneH, 160, 120, paneIns)
	if pctAfterScroll != pctBefore+1 {
		t.Fatalf("expected wheel-up on Compare zoom pill to step +1%% (%d -> %d), got %d", pctBefore, pctBefore+1, pctAfterScroll)
	}
	pctStr = fmt.Sprintf("%d%%", pctAfterScroll)
	rZoom, _ = tt.Find(pctStr)
	tt.ClickAt(rZoom.X+rZoom.W*0.5, rZoom.Y+rZoom.H*0.5)
	tt.Frame()
	if !uiApp.zoom.compareOpen || !tt.HasText(tr.ZoomStopFitHeight) || !tt.HasText("200%") {
		t.Fatalf("expected clicking Compare zoom pill to open full Zoom Popover; open=%v texts=%v", uiApp.zoom.compareOpen, tt.Texts())
	}
}

func TestWave1ScrollWheelUndoDebounceCoalescing(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "grade.png")
	writeTestPNG(t, imgPath, 200, 150, color.RGBA{R: 120, G: 140, B: 160, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	st.OpenPaths([]string{imgPath})
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	st.EnterQuickEdit(false)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	tr := uiApp.tr()

	// 1. Rapid 15 scroll nudges within 150ms on Exposure slider coalesce into ONE Undo snapshot!
	expRect, ok := tt.Find(tr.Exposure)
	if !ok {
		t.Fatalf("missing Exposure slider %q; texts=%v", tr.Exposure, tt.Texts())
	}
	sliderX := expRect.X + 80
	sliderY := expRect.Y + expRect.H + 12
	for i := 0; i < 15; i++ {
		tt.Advance(10 * time.Millisecond)
		tt.Scroll(sliderX, sliderY, 0, -24)
		tt.Frame()
	}
	if len(uiApp.editUndo) != 1 {
		t.Fatalf("expected 15 rapid slider wheel ticks within 400ms to coalesce into 1 Undo snapshot, got %d", len(uiApp.editUndo))
	}
	if uiApp.Recipe.Exposure <= 0.5 {
		t.Fatalf("expected 15 wheel-up ticks to raise Exposure > 0.5, got %.2f", uiApp.Recipe.Exposure)
	}

	// Pausing >400ms before scrolling again starts a SECOND distinct Undo snapshot.
	tt.Advance(500 * time.Millisecond)
	tt.Scroll(sliderX, sliderY, 0, -24)
	tt.Frame()
	if len(uiApp.editUndo) != 2 {
		t.Fatalf("expected scroll after >400ms pause to create a 2nd Undo snapshot, got %d", len(uiApp.editUndo))
	}

	// Undo twice restores Exposure all the way back to 0 cleanly.
	uiApp.performUndo(nil)
	uiApp.performUndo(nil)
	if math.Abs(uiApp.Recipe.Exposure) > 1e-6 {
		t.Fatalf("expected 2 Undos to restore Exposure=0, got %.3f", uiApp.Recipe.Exposure)
	}

	// 2. Same coalescing on Straighten cylindrical dial in Crop tab!
	st.SetEditTab(app.EditTabCrop)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	dialRect, ok := tt.Find("Straighten Dial")
	if !ok {
		t.Fatal("missing Straighten Dial in Crop tab")
	}
	for i := 0; i < 12; i++ {
		tt.Advance(15 * time.Millisecond)
		tt.Scroll(dialRect.X+dialRect.W*0.5, dialRect.Y+dialRect.H*0.5, 0, -24)
		tt.Frame()
	}
	if len(uiApp.editUndo) != 1 {
		t.Fatalf("expected 12 rapid dial scroll ticks to coalesce into 1 Undo snapshot, got %d", len(uiApp.editUndo))
	}
	if math.Abs(uiApp.Recipe.StraightenDeg) < 1.0 {
		t.Fatalf("expected dial scroll to change StraightenDeg, got %.2f", uiApp.Recipe.StraightenDeg)
	}
}

func TestWave1EdgeGlitchesAllCleared(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "01_first.png")
	p2 := filepath.Join(dir, "02_second.png")
	writeTestPNG(t, p1, 300, 200, color.RGBA{R: 180, G: 80, B: 60, A: 255})
	writeTestPNG(t, p2, 300, 200, color.RGBA{R: 60, G: 120, B: 200, A: 255})

	host := &wave1ShellHost{}
	st := app.NewState(host)
	st.Settings.Language = "en"
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	st.OpenPaths([]string{p1, p2})
	waitReady(t, st)

	// 1. Idle memory settle delay balanced at 3.5s (avoids firing mid-browsing while returning
	// transient decode heap to OS before 5-6s steady state).
	if idleMemorySettleDelay != 3500*time.Millisecond {
		t.Fatalf("expected idleMemorySettleDelay=3.5s, got %v", idleMemorySettleDelay)
	}

	// 2. Slideshow stops timer & auto-pauses at last image when LoopNavigation=false.
	tt := myui.NewTester(uiApp.View, 900, 640)
	tt.Frame()
	tr := uiApp.tr()

	st.Settings.LoopNavigation = false
	st.Settings.SlideshowInterval = 2
	st.LastImage()
	uiApp.toggleSlideshow(nil)
	uiApp.slideshowLastTick = time.Now().Add(-3 * time.Second)
	tt.Frame()
	if !st.SlideshowPaused {
		t.Fatal("expected slideshow to auto-pause when reaching last image with LoopNavigation=false")
	}
	if tt.HasText(tr.ToastSlideshowFinished) {
		t.Fatalf("expected no noisy slideshow finished toast %q; texts=%v", tr.ToastSlideshowFinished, tt.Texts())
	}
	st.SlideshowActive = false
	st.SlideshowPaused = false
	tt.Frame()

	// 3. Narrow Gallery (winW=900 < 1080) exposes compact Sort dropdown popover with Asc/Desc toggle!
	uiApp.ToggleGallery()
	tt.Frame()
	prevMode := st.Settings.SortMode
	prevDesc := st.Settings.SortDesc
	wantArrow := "↑"
	if prevDesc {
		wantArrow = "↓"
	}
	sortTrigger := tr.GallerySortBtn + " " + wantArrow
	if err := tt.Click(sortTrigger); err != nil {
		t.Fatalf("expected compact narrow-gallery sort button %q: %v", sortTrigger, err)
	}
	tt.Frame()
	targetOrder := tr.SortDesc
	if prevDesc {
		targetOrder = tr.SortAsc
	}
	if err := tt.Click(targetOrder); err != nil {
		t.Fatalf("expected sort popover order button %q: %v", targetOrder, err)
	}
	tt.Frame()
	if st.Settings.SortMode != prevMode || st.Settings.SortDesc == prevDesc {
		t.Fatalf("narrow gallery sort popover order toggle must flip SortDesc without changing SortMode: mode=%v->%v desc=%v->%v",
			prevMode, st.Settings.SortMode, prevDesc, st.Settings.SortDesc)
	}
	st.GalleryOpen = false
	tt.Frame()

	// 4. Narrow window (winW=900 < 1140) floats Straighten Ruler & WB Eyedropper Esc hints instead of hiding them!
	st.EnterQuickEdit(false)
	tt.Advance(220 * time.Millisecond)
	uiApp.adjustUI.wbPickerActive = true
	tt.Frame()
	if !tt.HasText(tr.WBEyedropperHint) {
		t.Fatalf("expected floating WB Eyedropper hint %q at winW=900; texts=%v", tr.WBEyedropperHint, tt.Texts())
	}
	uiApp.adjustUI.wbPickerActive = false
	st.SetEditTab(app.EditTabCrop)
	uiApp.cropUI.rulerActive = true
	tt.Frame()
	if !tt.HasText(tr.RulerStageHint) {
		t.Fatalf("expected floating Straighten Ruler hint %q at winW=900; texts=%v", tr.RulerStageHint, tt.Texts())
	}
	uiApp.cropUI.rulerActive = false

	// 5. Save Confirm modal Enter triggers Save As... primary CTA cleanly.
	saveDst := filepath.Join(dir, "enter_confirm.png")
	host.saveDst = saveDst
	uiApp.Recipe.Exposure = 0.5
	uiApp.openSaveChoiceModal(nil)
	tt.Frame()
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if uiApp.savePrompt != savePromptNone {
		t.Fatalf("expected Enter in Save modal to trigger Save As and close modal, got prompt=%v", uiApp.savePrompt)
	}
	if !uiApp.WaitForPendingSaves(3 * time.Second) {
		t.Fatal("Save modal Enter export timed out")
	}
	if _, err := os.Stat(saveDst); err != nil {
		t.Fatalf("expected Enter-confirmed Save As file to exist: %v", err)
	}
	uiApp.discardCurrentEdits()
	st.ExitQuickEdit()
	tt.Frame()

	// 6. Open Choice modal Enter triggers primary Open in New Window CTA cleanly.
	uiApp.pendingOpenPaths = []string{p2}
	tt.Frame()
	spawnBefore := host.spawnedWindows
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if len(uiApp.pendingOpenPaths) != 0 || host.spawnedWindows != spawnBefore+1 {
		t.Fatalf("expected Enter in Open Choice modal to spawn new window: pending=%d spawned=%d",
			len(uiApp.pendingOpenPaths), host.spawnedWindows-spawnBefore)
	}

	// 7. Command Palette resets selection to 0 when query changes & exposes all 4 sort commands.
	st.PaletteOpen = true
	uiApp.paletteQuery = ""
	uiApp.paletteSelected = 5
	tt.Frame()
	uiApp.paletteQuery = "sort"
	tt.Frame()
	if uiApp.paletteSelected != 0 {
		t.Fatalf("expected changing palette query to reset paletteSelected=0, got %d", uiApp.paletteSelected)
	}
	entries := uiApp.buildPaletteEntries()
	seenSort := map[string]bool{}
	for _, e := range entries {
		if strings.HasPrefix(e.id, "cmd-sort-") {
			seenSort[e.id] = true
		}
	}
	for _, need := range []string{"cmd-sort-name", "cmd-sort-time", "cmd-sort-size", "cmd-sort-type"} {
		if !seenSort[need] {
			t.Fatalf("missing sort command %q in Command Palette (seen=%v)", need, seenSort)
		}
	}
	st.PaletteOpen = false
	uiApp.paletteQuery = ""
	tt.Frame()

	// 8. Secondary alias conflict shadowing at runtime: binding Fullscreen to F disables FitStage's F alias.
	st.Settings.SetShortcutWithAlias(app.ShortcutFullscreen, app.KeyChord{Key: myui.KeyF})
	st.Viewport.FitMode = false
	st.Viewport.Scale = 2.0
	host.fullscreen = false
	tt.Key(0, myui.KeyF)
	tt.Frame()
	if !host.fullscreen {
		t.Fatal("expected rebound F shortcut to toggle Fullscreen")
	}
	if st.Viewport.FitMode {
		t.Fatal("shadowed secondary alias F for FitStage must NOT also fire when Fullscreen owns F")
	}
	st.Settings.ResetAllShortcuts()
	host.fullscreen = false

	// 9. Settings -> General -> ArchiveCLIPath custom path input & Clear + Settings -> Shortcuts collapsible aliases + Settings -> Viewing Fit Width.
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsGeneral
	tt.Frame()
	// Scroll Settings -> General pane down so the Archive Browsing card is comfortably inside the 640px viewport.
	tt.Scroll(600, 360, 0, 360)
	tt.Frame()
	fake7z := filepath.Join(dir, "7z.exe")
	if err := os.WriteFile(fake7z, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	host.openPaths = []string{fake7z}
	if err := tt.Click(tr.SetArchiveCLIBrowse); err != nil {
		t.Fatalf("click ArchiveCLI Browse failed: %v", err)
	}
	tt.Frame()
	if st.Settings.ArchiveCLIPath != fake7z {
		t.Fatalf("expected Browse to persist ArchiveCLIPath=%q, got %q", fake7z, st.Settings.ArchiveCLIPath)
	}
	if err := tt.Click(tr.SetArchiveCLIClear); err != nil {
		t.Fatalf("click ArchiveCLI Clear failed: %v (texts=%v)", err, tt.Texts())
	}
	tt.Frame()
	if st.Settings.ArchiveCLIPath != "" {
		t.Fatalf("expected Clear to reset ArchiveCLIPath, got %q", st.Settings.ArchiveCLIPath)
	}

	st.SettingsCat = app.SettingsViewing
	tt.Frame()
	if !tt.HasText(tr.DefZoomFitWidth) {
		t.Fatalf("expected Initial Zoom Fit Width option %q in Settings -> Viewing", tr.DefZoomFitWidth)
	}

	st.SettingsCat = app.SettingsShortcuts
	uiApp.shortcutFilter = tr.ScAliasesHeading
	tt.Frame()
	wantAlias := formatPlatformShortcutText("Alt+Enter")
	if !tt.HasText(wantAlias) {
		t.Fatalf("expected filtering Secondary Keys section to list built-in aliases (%q); texts=%v", wantAlias, tt.Texts())
	}
	uiApp.shortcutFilter = ""
	tt.Frame()
	// Scroll to the bottom of Settings -> Shortcuts to click the collapsible Secondary Keys header.
	for range 12 {
		tt.Scroll(600, 360, 0, 320)
		tt.Frame()
	}
	if err := tt.Click(tr.ScAliasesHeading); err != nil {
		t.Fatalf("click collapsible Secondary Keys header failed: %v", err)
	}
	tt.Frame()
	if !uiApp.shortcutAliasesExpanded {
		t.Fatal("expected clicking Secondary Keys header to toggle shortcutAliasesExpanded=true")
	}
	st.SettingsOpen = false
	tt.Frame()

	// 10. TDR handleGPUGeneration reloads BOTH SlotA and SlotB while in Dual-Image Compare mode!
	st.EnterCompare()
	waitCompareReady(t, st, app.CompareSlotA)
	waitCompareReady(t, st, app.CompareSlotB)
	reloadedPaths := map[string]int{}
	prevReloaded := st.OnFileReloaded
	st.OnFileReloaded = func(p string) {
		reloadedPaths[p]++
		if prevReloaded != nil {
			prevReloaded(p)
		}
	}
	uiApp.lastGPUGen = 1
	if !uiApp.handleGPUGeneration(2) {
		t.Fatal("expected handleGPUGeneration(2) to trigger TDR recovery")
	}
	if reloadedPaths[st.Compare.SlotA.Path] == 0 || reloadedPaths[st.Compare.SlotB.Path] == 0 {
		t.Fatalf("expected TDR in Compare mode to reload BOTH SlotA and SlotB, reloaded=%v", reloadedPaths)
	}
	waitCompareReady(t, st, app.CompareSlotA)
	waitCompareReady(t, st, app.CompareSlotB)
}
