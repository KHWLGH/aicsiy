package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/editor"
	"aicsiy/internal/platform"

	myui "github.com/egoist/mygo/ui"
)

func TestWave3ColorProfileReloadClearsThumbStore(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "01_icc.png")
	p2 := filepath.Join(dir, "02_icc.png")
	writeTestPNG(t, p1, 120, 90, color.RGBA{R: 200, G: 60, B: 40, A: 255})
	writeTestPNG(t, p2, 120, 90, color.RGBA{R: 40, G: 160, B: 220, A: 255})

	_, st, uiApp := newWave2BApp(t, p1)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})

	// Seed thumbnails into ThumbStore (simulating filmstrip / gallery thumbs cached under previous monitor ICC).
	thumb1 := image.NewNRGBA(image.Rect(0, 0, 64, 48))
	thumb2 := image.NewNRGBA(image.Rect(0, 0, 64, 48))
	uiApp.thumbStore.Seed(p1, thumb1)
	uiApp.thumbStore.Seed(p2, thumb2)
	if uiApp.thumbStore.Len() != 2 || uiApp.thumbStore.PeekBitmap(p1) == nil {
		t.Fatalf("expected 2 seeded thumbs before ICC switch, got len=%d", uiApp.thumbStore.Len())
	}

	genBefore := st.ColorProfileGen()
	st.ReloadColorManagedImages()
	if st.ColorProfileGen() != genBefore+1 {
		t.Fatalf("expected ColorProfileGen increment %d -> %d", genBefore, st.ColorProfileGen())
	}
	if uiApp.thumbStore.Len() != 0 || uiApp.thumbStore.PeekBitmap(p1) != nil || uiApp.thumbStore.PeekBitmap(p2) != nil {
		t.Fatalf("expected ReloadColorManagedImages to flush ThumbStore, got len=%d", uiApp.thumbStore.Len())
	}

	// Deferred color reload during Quick Edit flushes ThumbStore cleanly on ExitQuickEdit.
	uiApp.thumbStore.Seed(p1, thumb1)
	st.EnterQuickEdit(false)
	st.ReloadColorManagedImages()
	if uiApp.thumbStore.Len() != 1 {
		t.Fatalf("expected ThumbStore preserved while in QuickEdit, got len=%d", uiApp.thumbStore.Len())
	}
	st.ExitQuickEdit()
	if uiApp.thumbStore.Len() != 0 {
		t.Fatalf("expected deferred ICC reload on ExitQuickEdit to flush ThumbStore, got len=%d", uiApp.thumbStore.Len())
	}
}

func TestWave3Frame1StartupShaderChannelWakeupNoPoll(t *testing.T) {
	PrecompileStartupShaders()
	select {
	case <-startupShadersDone:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for startupShadersDone signal")
	}

	t0 := time.Now()
	if !waitForStartupShaders(2 * time.Second) {
		t.Fatal("expected waitForStartupShaders to report compiled=true")
	}
	if elapsed := time.Since(t0); elapsed >= 50*time.Millisecond {
		t.Fatalf("expected zero-sleep instant wakeup once startupShadersDone closed, took %v", elapsed)
	}

	dir := t.TempDir()
	p := filepath.Join(dir, "frame1.png")
	writeTestPNG(t, p, 96, 64, color.RGBA{R: 80, G: 120, B: 200, A: 255})
	_, st, uiApp := newWave2BApp(t, p)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()
	if got := uiApp.gpuWarmState.Load(); got != 3 {
		t.Fatalf("expected Frame 1 fast-path to advance gpuWarmState directly to 3, got %d", got)
	}
}

func TestSimplifiedGalleryPopoversNoCardTooltipAndResolutionSyntax(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "01_uhd.png")
	p2 := filepath.Join(dir, "02_qhd.png")
	p3 := filepath.Join(dir, "03_fhd.png")
	p4 := filepath.Join(dir, "04_small.png")
	writeTestPNG(t, p1, 120, 80, color.RGBA{R: 210, G: 50, B: 50, A: 255})
	writeTestPNG(t, p2, 120, 80, color.RGBA{R: 50, G: 210, B: 50, A: 255})
	writeTestPNG(t, p3, 120, 80, color.RGBA{R: 50, G: 50, B: 210, A: 255})
	writeTestPNG(t, p4, 120, 80, color.RGBA{R: 210, G: 210, B: 50, A: 255})

	_, st, uiApp := newWave2BApp(t, p1)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	st.SetPageDims(p1, 3840, 2160)
	st.SetPageDims(p2, 2560, 1440)
	st.SetPageDims(p3, 1920, 1080)
	st.SetPageDims(p4, 1280, 720)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()
	tr := uiApp.tr()

	uiApp.toggleGallery()
	tt.Frame()
	if !st.GalleryOpen {
		t.Fatal("expected GalleryOpen=true")
	}

	// Hovering a card must NOT show the old overlapping "#1 · 01_uhd.png" tooltip.
	cardRect, okCard := tt.Find("01_uhd.png")
	if !okCard {
		t.Fatalf("missing gallery card 01_uhd.png; texts=%v", tt.Texts())
	}
	tt.Move(cardRect.X+cardRect.W*0.5, cardRect.Y+cardRect.H*0.5)
	tt.Advance(800 * time.Millisecond)
	tt.Frame()
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "#1 ·") {
			t.Fatalf("gallery card still rendered overlapping tooltip %q", txt)
		}
	}

	// Filter & Sort popovers are mutually exclusive and dismiss on Escape.
	if err := tt.Click(tr.GalleryFilterBtn); err != nil {
		t.Fatalf("click %q: %v", tr.GalleryFilterBtn, err)
	}
	tt.Frame()
	if !uiApp.w2b().filterPopoverOpen || uiApp.w2b().sortPopoverOpen {
		t.Fatalf("expected filter popover open alone, got filter=%v sort=%v", uiApp.w2b().filterPopoverOpen, uiApp.w2b().sortPopoverOpen)
	}
	sortBtn := gallerySortLabel(tr, st.Settings.SortMode) + " ↑"
	if st.Settings.SortDesc {
		sortBtn = gallerySortLabel(tr, st.Settings.SortMode) + " ↓"
	}
	if err := tt.Click(sortBtn); err != nil {
		t.Fatalf("click %q: %v", sortBtn, err)
	}
	tt.Frame()
	if uiApp.w2b().filterPopoverOpen || !uiApp.w2b().sortPopoverOpen {
		t.Fatalf("expected sort popover open alone, got filter=%v sort=%v", uiApp.w2b().filterPopoverOpen, uiApp.w2b().sortPopoverOpen)
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if uiApp.w2b().sortPopoverOpen || !st.GalleryOpen {
		t.Fatalf("expected Escape to close sort popover while keeping Gallery open: sort=%v gallery=%v", uiApp.w2b().sortPopoverOpen, st.GalleryOpen)
	}

	// Resolution search query syntax stays intact inside Gallery.
	st.SetPageDims(p1, 3840, 2160)
	st.SetPageDims(p2, 2560, 1440)
	st.SetPageDims(p3, 1920, 1080)
	st.SetPageDims(p4, 1280, 720)
	uiApp.galleryQuery = ">4k"
	tt.Frame()
	if m := st.Playlist.Filter(uiApp.galleryQuery); len(m) != 1 || !platform.EqualPath(m[0].Path, p1) {
		t.Fatalf("gallery query '>4k' got %+v, want [p1]", m)
	}
	uiApp.galleryQuery = "<1080p"
	tt.Frame()
	if m := st.Playlist.Filter(uiApp.galleryQuery); len(m) != 1 || !platform.EqualPath(m[0].Path, p4) {
		t.Fatalf("gallery query '<1080p' got %+v, want [p4]", m)
	}
}

func TestDualCompareSlotContextMenuWithoutCullingOrQuad(t *testing.T) {
	dir := t.TempDir()
	p0 := filepath.Join(dir, "01_red.png")
	p1 := filepath.Join(dir, "02_green.png")
	writeTestPNG(t, p0, 400, 300, color.RGBA{R: 220, G: 40, B: 40, A: 255})
	writeTestPNG(t, p1, 200, 150, color.RGBA{R: 40, G: 210, B: 60, A: 255})

	_, st, uiApp := newWave2BApp(t, p0)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()
	tr := uiApp.tr()

	if !st.EnterCompareWith(p1) {
		t.Fatal("EnterCompareWith failed")
	}
	waitCompareReady(t, st, app.CompareSlotA)
	waitCompareReady(t, st, app.CompareSlotB)
	tt.Frame()

	// Right-click Slot B -> shows Dual Compare actions without Culling submenu or Quad controls.
	tt.RightClickAt(960, 400)
	tt.Frame()
	if st.Compare.Focus != app.CompareSlotB {
		t.Fatalf("expected right-click on right pane to focus Slot B, got %v", st.Compare.Focus)
	}
	for _, want := range []string{
		tr.CompareReplaceB,
		fmt.Sprintf(tr.CompareShowInFolderFmt, "B"),
		tr.CompareSwapShort,
		tr.CompareSyncShort,
		tr.CompareExitShort,
	} {
		if !tt.HasText(want) {
			t.Fatalf("compare slot B context menu missing %q; texts=%v", want, tt.Texts())
		}
	}
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, t.Name()) {
			continue
		}
		if strings.Contains(txt, "2×2") || strings.Contains(strings.ToLower(txt), "quad") || strings.Contains(strings.ToLower(txt), "cull") {
			t.Fatalf("unexpected removed Quad/Culling text in Dual Compare UI: %q", txt)
		}
	}

	// Escape dismisses only the context menu while keeping Dual Compare active.
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if !st.Compare.Active {
		t.Fatal("expected Escape to dismiss slot context menu without exiting Dual Compare")
	}

	// Swap A / B exchanges slot paths cleanly.
	tt.RightClickAt(960, 400)
	tt.Frame()
	if err := tt.Click(tr.CompareSwapShort); err != nil {
		t.Fatalf("click Swap A / B: %v", err)
	}
	tt.Frame()
	if st.Compare.SlotA.Path != p1 || st.Compare.SlotB.Path != p0 {
		t.Fatalf("expected swapped slots A=%q B=%q, got A=%q B=%q", p1, p0, st.Compare.SlotA.Path, st.Compare.SlotB.Path)
	}
}

func TestQuietSingleSlotHUDNotifications(t *testing.T) {
	dir := t.TempDir()
	p0 := filepath.Join(dir, "01_a.png")
	p1 := filepath.Join(dir, "02_b.png")
	writeTestPNG(t, p0, 200, 150, color.RGBA{R: 180, G: 80, B: 60, A: 255})
	writeTestPNG(t, p1, 200, 150, color.RGBA{R: 60, G: 120, B: 200, A: 255})

	_, st, uiApp := newWave2BApp(t, p0)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()
	tr := uiApp.tr()

	// 1. Normal notices share hudToastSlotID, use 1600ms timeout, and never stack.
	uiApp.pushToast("Notice One")
	uiApp.pushToast("Notice Two")
	uiApp.toastMu.Lock()
	if len(uiApp.pendingToasts) != 1 || uiApp.pendingToasts[0].ID != hudToastSlotID || uiApp.pendingToasts[0].Timeout != hudToastNormalTimeout || uiApp.pendingToasts[0].Title != "Notice Two" {
		uiApp.toastMu.Unlock()
		t.Fatalf("unexpected queued single-slot toast: %+v", uiApp.pendingToasts)
	}
	uiApp.toastMu.Unlock()
	tt.Frame()
	if tt.HasText("Notice One") || !tt.HasText("Notice Two") {
		t.Fatalf("expected only latest notice rendered (no stacking), texts=%v", tt.Texts())
	}
	if tt.HasText(tr.ToastDismissTip + ": Notice Two") {
		t.Fatal("normal quiet notice must not render a close button")
	}

	// Advance past 1600ms timeout -> notice auto-dismisses.
	tt.Advance(1700 * time.Millisecond)
	tt.Frame()
	if tt.HasText("Notice Two") {
		t.Fatal("expected normal notice to auto-dismiss after 1600ms")
	}

	// 2. Error toast uses 5s timeout, supports click-to-copy + close, and clears copiedToastID on replacement.
	err1 := "Save failed: ENOSPC"
	err2 := "Save failed: EACCES"
	uiApp.pushToastError(err1)
	uiApp.toastMu.Lock()
	if len(uiApp.pendingToasts) != 1 || uiApp.pendingToasts[0].ID != hudToastSlotID || uiApp.pendingToasts[0].Timeout != hudToastErrorTimeout {
		uiApp.toastMu.Unlock()
		t.Fatalf("unexpected queued error toast: %+v", uiApp.pendingToasts)
	}
	uiApp.toastMu.Unlock()
	tt.Frame()
	if err := tt.Click(err1); err != nil {
		t.Fatalf("click error toast to copy: %v", err)
	}
	tt.Frame()
	if uiApp.copiedToastID == "" {
		t.Fatal("expected clicking error toast to set copiedToastID")
	}
	uiApp.pushToastError(err2)
	tt.Frame()
	if uiApp.copiedToastID != "" || tt.HasText(err1) || !tt.HasText(err2) {
		t.Fatalf("expected replacement error toast to clear copiedToastID and overwrite err1: copiedID=%q texts=%v", uiApp.copiedToastID, tt.Texts())
	}
	if err := tt.Click(tr.ToastDismissTip + ": " + err2); err != nil {
		t.Fatalf("click error toast close button: %v", err)
	}
	tt.Frame()
	if tt.HasText(err2) {
		t.Fatal("expected error toast dismissed after clicking close")
	}

	// 3. Visually self-evident canvas toggles emit zero toasts.
	tt.Key(myui.Shift, myui.KeyI) // Pixel Inspector ON
	tt.Key(myui.Shift, myui.KeyI) // Pixel Inspector OFF
	tt.Key(0, myui.KeyC)          // Dual Compare ON
	tt.Key(0, myui.KeyC)          // Dual Compare OFF
	tt.Key(0, myui.KeyZ)          // Pixel Zoom toggle
	tt.Key(0, myui.KeyB)          // Cycle Backdrop
	tt.Key(0, myui.Key2)          // Fit Width
	tt.Key(0, myui.KeyL)          // Lock Zoom
	tt.Key(myui.Ctrl, myui.KeyZ)  // Undo when empty
	tt.Key(myui.Ctrl, myui.KeyY)  // Redo when empty
	tt.Frame()
	uiApp.toastMu.Lock()
	pending := len(uiApp.pendingToasts)
	uiApp.toastMu.Unlock()
	if pending != 0 {
		t.Fatalf("expected zero queued toasts from silent toggles, got %d", pending)
	}
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "Compare") && strings.Contains(txt, "Mode") {
			t.Fatalf("unexpected noisy compare toggle toast: %q", txt)
		}
	}
}

func TestWave3EXIFEditModalHookFallbackAndCacheRefresh(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "exif_target.jpg")
	jpgBytes, _ := buildTestJPEGWithEXIFGPSAndICC(t, 160, 120, 35.6895, 139.6917, 42.0)
	if err := os.WriteFile(imgPath, jpgBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	host, st, uiApp := newWave2BApp(t, imgPath)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	st.SidebarOpen = true

	// Ensure metadata finished loading in MetaStore before rendering Inspector.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if rec := uiApp.metaStore.Get(imgPath, nil); rec.Meta.HasEXIF {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	tt := myui.NewTester(uiApp.View, 1280, 800)
	for range 4 {
		tt.Advance(60 * time.Millisecond)
		tt.Frame()
	}
	tr := uiApp.tr()

	// 1. Inspector EXIF header exposes the minimal Edit EXIF icon button beside Strip EXIF.
	editRect, okEdit := tt.Find(tr.ExifEditTitle)
	stripRect, okStrip := tt.Find(tr.MenuStripMetadata)
	if !okEdit || !okStrip {
		t.Fatalf("missing EXIF header action buttons: edit=%v strip=%v texts=%v", okEdit, okStrip, tt.Texts())
	}
	if math.Abs(float64(editRect.Y-stripRect.Y)) > 4 {
		t.Fatalf("expected Edit EXIF button aligned on same row as Strip EXIF: edit=%+v strip=%+v", editRect, stripRect)
	}

	// 2. Click Edit EXIF icon -> modal opens cleanly.
	if err := tt.Click(tr.ExifEditTitle); err != nil {
		t.Fatalf("click Edit EXIF button: %v", err)
	}
	tt.Frame()
	if !uiApp.exifEditModalOpen() {
		t.Fatal("expected EXIF edit modal to open")
	}

	// 3. Default package hook (before integrator wiring) returns graceful fallback message without closing modal.
	origFn := updateEditableEXIFFn
	origCopyFn := updateEditableEXIFCopyFn
	t.Cleanup(func() {
		updateEditableEXIFFn = origFn
		updateEditableEXIFCopyFn = origCopyFn
	})
	updateEditableEXIFFn = defaultUpdateEditableEXIF

	if err := tt.Click(tr.SaveToCurrentBtn); err != nil {
		t.Fatalf("click Save to This Image with default fallback hook: %v", err)
	}
	tt.Frame()
	if !uiApp.exifEditModalOpen() {
		t.Fatal("expected modal to remain open when EXIF writer hook is unavailable")
	}
	if !tt.HasText(tr.ExifEditUnavailable) {
		t.Fatalf("expected fallback notice %q, texts=%v", tr.ExifEditUnavailable, tt.Texts())
	}

	// 4. Test Save As... cancellation preserves draft fields and leaves modal open.
	var copySrc, copyDst, copyDT, copyDesc, copyArtist, copyCopy string
	copyReloaded := false
	reloaded := false
	prevReload := st.OnFileReloaded
	st.OnFileReloaded = func(p string) {
		if platform.EqualPath(p, imgPath) {
			reloaded = true
		}
		if strings.HasSuffix(strings.ToLower(p), "_exif.jpg") {
			copyReloaded = true
		}
		if prevReload != nil {
			prevReload(p)
		}
	}
	updateEditableEXIFCopyFn = func(_ editor.SourceVersion, srcPath, dstPath, dateTime, desc, artist, copyright string) (string, error) {
		copySrc, copyDst, copyDT, copyDesc, copyArtist, copyCopy = srcPath, dstPath, dateTime, desc, artist, copyright
		return dstPath, nil
	}

	uiApp.exifEdit.dateTime = "2026-06-18 09:45:00"
	uiApp.exifEdit.desc = "Golden hour skyline"
	uiApp.exifEdit.artist = "Ada Lovelace"
	uiApp.exifEdit.copyright = "© 2026 Ada Studio"
	tt.Frame()

	host.cancelSaveDialog = true
	if err := tt.Click(tr.SaveAsNewBtn); err != nil {
		t.Fatalf("click Save As with canceled dialog: %v", err)
	}
	tt.Frame()
	if !uiApp.exifEditModalOpen() || uiApp.exifEdit.saving {
		t.Fatalf("expected EXIF modal open and saving=false after canceling Save dialog (open=%v saving=%v)",
			uiApp.exifEditModalOpen(), uiApp.exifEdit.saving)
	}
	if uiApp.exifEdit.desc != "Golden hour skyline" || uiApp.exifEdit.artist != "Ada Lovelace" {
		t.Fatalf("expected draft fields preserved after cancel, got %+v", uiApp.exifEdit)
	}
	if copySrc != "" {
		t.Fatalf("copy hook must not run when Save dialog is canceled, got %q", copySrc)
	}

	// 5. Confirm Save As... -> copy hook invoked with suggested *_exif.jpg path, modal closes.
	host.cancelSaveDialog = false
	if err := tt.Click(tr.SaveAsNewBtn); err != nil {
		t.Fatalf("click Save As with wired copy hook: %v", err)
	}
	tt.Frame()
	if uiApp.exifEditModalOpen() {
		t.Fatalf("expected EXIF edit modal to close after Save As, err=%q", uiApp.exifEdit.errMsg)
	}
	wantCopyDst := filepath.Join(dir, "exif_target_exif.jpg")
	if !platform.EqualPath(copySrc, imgPath) ||
		!platform.EqualPath(copyDst, wantCopyDst) ||
		copyDT != "2026-06-18 09:45:00" ||
		copyDesc != "Golden hour skyline" ||
		copyArtist != "Ada Lovelace" ||
		copyCopy != "© 2026 Ada Studio" {
		t.Fatalf("updateEditableEXIFCopyFn args mismatch: src=%q dst=%q dt=%q desc=%q artist=%q copy=%q",
			copySrc, copyDst, copyDT, copyDesc, copyArtist, copyCopy)
	}
	if !copyReloaded {
		t.Fatal("expected Save As EXIF edit to notify OnFileReloaded for copy path")
	}

	// 6. Re-open and test Save to This Image -> overwrite hook invoked, caches invalidated, Inspector refreshed.
	var gotPath, gotDT, gotDesc, gotArtist, gotCopy string
	updateEditableEXIFFn = func(version editor.SourceVersion, path, dateTime, desc, artist, copyright string) error {
		if !version.Matches(path) {
			t.Error("overwrite lost the version captured by the EXIF dialog")
		}
		gotPath, gotDT, gotDesc, gotArtist, gotCopy = path, dateTime, desc, artist, copyright
		return nil
	}
	if !uiApp.openEXIFEditModal(imgPath) {
		t.Fatal("expected openEXIFEditModal to re-open")
	}
	uiApp.exifEdit.dateTime = "2026-06-18 09:45:00"
	uiApp.exifEdit.desc = "Golden hour skyline"
	uiApp.exifEdit.artist = "Ada Lovelace"
	uiApp.exifEdit.copyright = "© 2026 Ada Studio"
	tt.Frame()

	if err := tt.Click(tr.SaveToCurrentBtn); err != nil {
		t.Fatalf("click Save to This Image with wired hook: %v", err)
	}
	tt.Frame()

	if uiApp.exifEditModalOpen() {
		t.Fatalf("expected EXIF edit modal to close on successful save, err=%q", uiApp.exifEdit.errMsg)
	}
	if !platform.EqualPath(gotPath, imgPath) ||
		gotDT != "2026-06-18 09:45:00" ||
		gotDesc != "Golden hour skyline" ||
		gotArtist != "Ada Lovelace" ||
		gotCopy != "© 2026 Ada Studio" {
		t.Fatalf("updateEditableEXIFFn args mismatch: path=%q dt=%q desc=%q artist=%q copy=%q",
			gotPath, gotDT, gotDesc, gotArtist, gotCopy)
	}
	if !reloaded {
		t.Fatal("expected successful EXIF save to invalidate caches and trigger OnFileReloaded")
	}

	// Wait for asset/meta reload and verify Inspector renders the updated metadata!
	waitReady(t, st)
	for range 3 {
		tt.Frame()
	}
	for _, want := range []string{"Golden hour skyline", "Ada Lovelace", "© 2026 Ada Studio", "2026-06-18 09:45:00"} {
		if !tt.HasText(want) {
			t.Fatalf("expected refreshed Inspector to display %q, texts=%v", want, tt.Texts())
		}
	}
	_ = cache.StateReady
}
