package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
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

func TestWave3CullingShortcutsGalleryCapsulesSyntaxAndTriage(t *testing.T) {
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
	// Assign cached natural dims to test resolution syntax cleanly without huge test allocations.
	st.SetPageDims(p1, 3840, 2160)
	st.SetPageDims(p2, 2560, 1440)
	st.SetPageDims(p3, 1920, 1080)
	st.SetPageDims(p4, 1280, 720)
	st.Settings.ShowFilmstrip = true

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()
	tr := uiApp.tr()

	// 1. Inspect mode shortcuts: Shift+P (Pick), Ctrl+4 (4 stars), U (Unflag), U again (clear rating).
	tt.Key(myui.Shift, myui.KeyP)
	tt.Frame()
	if got := st.CullingMark(p1); got.Flag != app.MarkPick {
		t.Fatalf("expected Shift+P to mark p1 as Pick, got %+v", got)
	}
	tt.Key(myui.Cmd, myui.Key4)
	tt.Frame()
	if got := st.CullingMark(p1); got.Rating != 4 || got.Flag != app.MarkPick {
		t.Fatalf("expected Mod+4 to rate p1=4 while keeping Pick, got %+v", got)
	}
	if !tt.HasText("★4") {
		t.Fatalf("expected active culling star badge '★4' in Inspect topbar/filmstrip, texts=%v", tt.Texts())
	}
	// Single-key 1 in Inspect mode still triggers 1:1 Actual Size (zero conflict with culling!).
	tt.Key(0, myui.Key1)
	tt.Frame()
	if st.Viewport.FitMode {
		t.Fatal("expected bare key 1 in Inspect mode to stay bound to Actual Size (not rating)")
	}
	tt.Key(0, myui.Key0)
	tt.Frame()
	if !st.Viewport.FitMode {
		t.Fatal("expected bare key 0 in Inspect mode to stay bound to Fit Stage")
	}

	// Switch to Gallery (G) and test single-key P / X / U / 0-5 ergonomics.
	uiApp.toggleGallery()
	tt.Frame()
	if !st.GalleryOpen {
		t.Fatal("expected GalleryOpen=true")
	}
	// Move focus to p2 (index 1) and mark Pick + 5 stars with single keys.
	tt.Key(0, myui.KeyRight)
	tt.Frame()
	tt.Key(0, myui.KeyP)
	tt.Frame()
	tt.Key(0, myui.Key5)
	tt.Frame()
	if got := st.CullingMark(p2); got.Flag != app.MarkPick || got.Rating != 5 {
		t.Fatalf("expected Gallery single-key P and 5 on p2, got %+v", got)
	}
	// Move focus to p3 (index 2) and mark Reject with X, then clear with U, then Reject again.
	tt.Key(0, myui.KeyRight)
	tt.Frame()
	tt.Key(0, myui.KeyX)
	tt.Frame()
	if got := st.CullingMark(p3); got.Flag != app.MarkReject {
		t.Fatalf("expected Gallery single-key X to Reject p3, got %+v", got)
	}
	tt.Key(0, myui.KeyU)
	tt.Frame()
	if got := st.CullingMark(p3); got.Flag != app.MarkNone {
		t.Fatalf("expected Gallery single-key U to clear Reject on p3, got %+v", got)
	}
	tt.Key(0, myui.KeyX)
	tt.Frame()

	// 2. Gallery culling filter capsules: Picked (2 items) and Rated (2 items).
	if err := tt.Click(tr.FilterPicked); err != nil {
		t.Fatalf("click FilterPicked capsule: %v", err)
	}
	tt.Frame()
	if st.Playlist.FilterKind() != app.FilterPicked || len(st.Playlist.Filter("")) != 2 {
		t.Fatalf("FilterPicked mismatch: kind=%v matches=%d", st.Playlist.FilterKind(), len(st.Playlist.Filter("")))
	}
	if err := tt.Click(tr.FilterRated); err != nil {
		t.Fatalf("click FilterRated capsule: %v", err)
	}
	tt.Frame()
	if st.Playlist.FilterKind() != app.FilterRated || len(st.Playlist.Filter("")) != 2 {
		t.Fatalf("FilterRated mismatch: kind=%v matches=%d", st.Playlist.FilterKind(), len(st.Playlist.Filter("")))
	}
	// Click active FilterRated capsule again toggles back to FilterAll.
	if err := tt.Click(tr.FilterRated); err != nil {
		t.Fatalf("toggle off FilterRated capsule: %v", err)
	}
	tt.Frame()
	if st.Playlist.FilterKind() != app.FilterAll {
		t.Fatalf("expected second click on FilterRated to return to FilterAll, got %v", st.Playlist.FilterKind())
	}

	// 3. One-click "Triage Picks" sends all 2 picked images into Quick Triage modal; "Select Picks" selects them for batch bar.
	triagePicksLbl := fmt.Sprintf("%s (%d)", tr.GalleryTriagePicksBtn, 2)
	if err := tt.Click(triagePicksLbl); err != nil {
		t.Fatalf("click %q: %v", triagePicksLbl, err)
	}
	tt.Frame()
	if !uiApp.triageModalOpen() {
		t.Fatal("expected Triage Picks button to open Quick Triage modal")
	}
	if targets := uiApp.triageTargets(); len(targets) != 2 || !platform.EqualPath(targets[0], p1) || !platform.EqualPath(targets[1], p2) {
		t.Fatalf("expected triage targets=[p1, p2], got %v", targets)
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if uiApp.triageModalOpen() {
		t.Fatal("expected Escape to dismiss Quick Triage modal")
	}

	if err := tt.Click(tr.GallerySelectPicksBtn); err != nil {
		t.Fatalf("click %q: %v", tr.GallerySelectPicksBtn, err)
	}
	tt.Frame()
	if got := uiApp.gallerySelectedCount(); got != 2 {
		t.Fatalf("expected Select Picks to select 2 picked items, got %d", got)
	}
	uiApp.galleryClearSelection()

	// 4. Resolution & culling search query syntax inside Gallery.
	// Re-apply synthetic natural dimensions after Gallery trim so background prefetch of 120x80 fixtures never races.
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
	uiApp.galleryQuery = "flag:pick star>=5"
	tt.Frame()
	if m := st.Playlist.Filter(uiApp.galleryQuery); len(m) != 1 || !platform.EqualPath(m[0].Path, p2) {
		t.Fatalf("gallery query 'flag:pick star>=5' got %+v, want [p2]", m)
	}
}

func TestWave3CompareQuadGridSyncFocusAndQuadrantContextMenu(t *testing.T) {
	dir := t.TempDir()
	p0 := filepath.Join(dir, "01_red.png")
	p1 := filepath.Join(dir, "02_green.png")
	p2 := filepath.Join(dir, "03_blue.png")
	p3 := filepath.Join(dir, "04_yellow.png")
	writeTestPNG(t, p0, 400, 300, color.RGBA{R: 220, G: 40, B: 40, A: 255})
	writeTestPNG(t, p1, 200, 150, color.RGBA{R: 40, G: 210, B: 60, A: 255})
	writeTestPNG(t, p2, 400, 300, color.RGBA{R: 40, G: 80, B: 220, A: 255})
	writeTestPNG(t, p3, 200, 150, color.RGBA{R: 230, G: 210, B: 40, A: 255})

	_, st, uiApp := newWave2BApp(t, p0)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	st.Settings.ShowFilmstrip = true

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()
	tr := uiApp.tr()

	// 1. Gallery multi-select 3 and 4 images reveals "Quad Compare" button in floating batch bar.
	uiApp.toggleGallery()
	tt.Frame()
	uiApp.gallerySelectPaths([]string{p0, p1, p2})
	tt.Frame()
	if _, ok := tt.Find(tr.GalleryBatchCompareQuad); !ok {
		t.Fatalf("expected batch bar %q for 3 selected images, texts=%v", tr.GalleryBatchCompareQuad, tt.Texts())
	}
	uiApp.gallerySelectPaths([]string{p0, p1, p2, p3})
	tt.Frame()
	if err := tt.Click(tr.GalleryBatchCompareQuad); err != nil {
		t.Fatalf("click Quad Compare batch button: %v", err)
	}
	for _, sl := range []app.CompareSlot{app.CompareSlotA, app.CompareSlotB, app.CompareSlotC, app.CompareSlotD} {
		waitCompareReady(t, st, sl)
	}
	tt.Frame()

	if !st.Compare.Active || st.Compare.Layout != app.CompareQuad {
		t.Fatalf("expected active CompareQuad layout, got active=%v layout=%v", st.Compare.Active, st.Compare.Layout)
	}
	if st.Compare.SlotA.Path != p0 || st.Compare.SlotB.Path != p1 || st.Compare.SlotC.Path != p2 || st.Compare.SlotD.Path != p3 {
		t.Fatalf("unexpected Quad slot paths: A=%q B=%q C=%q D=%q",
			st.Compare.SlotA.Path, st.Compare.SlotB.Path, st.Compare.SlotC.Path, st.Compare.SlotD.Path)
	}

	// 2. Compare bottom bar renders the 2x2 Quad toggle button.
	if _, ok := tt.Find(tr.CompareQuadTip); !ok {
		t.Fatalf("expected Compare bottom bar 2x2 toggle %q", tr.CompareQuadTip)
	}

	// 3. Clicking any quadrant switches focus, and Q cycles A -> B -> C -> D -> A.
	quadC, okC := tt.Find("Compare Slot C")
	if !okC {
		t.Fatal("missing Compare Slot C quadrant")
	}
	tt.ClickAt(quadC.X+quadC.W*0.5, quadC.Y+quadC.H*0.5)
	tt.Frame()
	if st.Compare.Focus != app.CompareSlotC {
		t.Fatalf("expected clicking Slot C quadrant to focus C, got %v", st.Compare.Focus)
	}
	tt.Key(0, myui.KeyQ)
	tt.Frame()
	if st.Compare.Focus != app.CompareSlotD {
		t.Fatalf("expected Q from Slot C to focus Slot D, got %v", st.Compare.Focus)
	}
	tt.Key(0, myui.KeyQ)
	tt.Frame()
	if st.Compare.Focus != app.CompareSlotA {
		t.Fatalf("expected Q from Slot D to wrap to Slot A, got %v", st.Compare.Focus)
	}

	// 4. Normalized Fit sync zoom propagates across ALL 4 slots (including 400x300 vs 200x150).
	tt.Key(0, myui.KeyEqual) // Zoom In (+25%) on focused Slot A
	tt.Frame()
	pW, pH, pIns := uiApp.currentComparePaneMetrics(st.StageW, st.StageH, st.ActiveInsets())
	fitA := st.Compare.SlotA.Viewport.FitScale(pW, pH, 400, 300, pIns)
	relA := st.Compare.SlotA.Viewport.EffectiveScale(pW, pH, 400, 300, pIns) / max(fitA, 1e-6)
	if st.Compare.SlotA.Viewport.FitMode || relA <= 1.1 {
		t.Fatalf("expected Slot A zoomed past Fit, FitMode=%v relA=%.3f", st.Compare.SlotA.Viewport.FitMode, relA)
	}
	for _, tc := range []struct {
		slot app.CompareSlot
		w, h float32
	}{
		{app.CompareSlotB, 200, 150},
		{app.CompareSlotC, 400, 300},
		{app.CompareSlotD, 200, 150},
	} {
		vp := st.CompareSlotRef(tc.slot).Viewport
		if vp.FitMode {
			t.Fatalf("expected synced slot %v to leave FitMode", tc.slot)
		}
		fitS := vp.FitScale(pW, pH, tc.w, tc.h, pIns)
		relS := vp.EffectiveScale(pW, pH, tc.w, tc.h, pIns) / max(fitS, 1e-6)
		if math.Abs(float64(relS-relA)) > 0.05 {
			t.Fatalf("slot %v normalized Fit zoom mismatch: got %.3f, want ~%.3f", tc.slot, relS, relA)
		}
	}

	// 5. Independent quadrant right-click menu: Replace / Remove / Culling / View in Inspector.
	tt.RightClickAt(quadC.X+quadC.W*0.5, quadC.Y+quadC.H*0.5)
	tt.Frame()
	if st.Compare.Focus != app.CompareSlotC {
		t.Fatalf("expected right-click on Slot C to focus C, got %v", st.Compare.Focus)
	}
	for _, want := range []string{
		fmt.Sprintf(tr.CompareReplaceSlotFmt, "C"),
		fmt.Sprintf(tr.CompareRemoveSlotFmt, "C"),
		tr.CompareInspectSlot,
		tr.CullingSubmenu,
	} {
		if !tt.HasText(want) {
			t.Fatalf("quadrant C context menu missing %q; texts=%v", want, tt.Texts())
		}
	}
	// Click "View in Inspector" -> opens right Inspector sidebar focused on Slot C.
	if err := tt.Click(tr.CompareInspectSlot); err != nil {
		t.Fatalf("click View in Inspector: %v", err)
	}
	tt.Frame()
	if !st.SidebarOpen || st.Compare.Focus != app.CompareSlotC {
		t.Fatalf("expected SidebarOpen=true & Focus=C, got sidebar=%v focus=%v", st.SidebarOpen, st.Compare.Focus)
	}
	st.SidebarOpen = false
	tt.Frame()

	// Right-click Slot D and Escape dismisses ONLY the quadrant context menu (staying in CompareQuad).
	quadD, okD := tt.Find("Compare Slot D")
	if !okD {
		t.Fatal("missing Compare Slot D quadrant")
	}
	tt.RightClickAt(quadD.X+quadD.W*0.5, quadD.Y+quadD.H*0.5)
	tt.Frame()
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if !st.Compare.Active || st.Compare.Layout != app.CompareQuad {
		t.Fatal("expected Escape to dismiss quadrant context menu without leaving CompareQuad")
	}

	// Right-click Slot D and click "Remove Image D" -> clears only Slot D.
	tt.RightClickAt(quadD.X+quadD.W*0.5, quadD.Y+quadD.H*0.5)
	tt.Frame()
	if err := tt.Click(fmt.Sprintf(tr.CompareRemoveSlotFmt, "D")); err != nil {
		t.Fatalf("click Remove Image D: %v", err)
	}
	tt.Frame()
	if st.Compare.SlotD.Path != "" || st.Compare.SlotA.Path != p0 || st.Compare.SlotC.Path != p2 {
		t.Fatalf("expected only Slot D cleared, got A=%q C=%q D=%q", st.Compare.SlotA.Path, st.Compare.SlotC.Path, st.Compare.SlotD.Path)
	}
}

func TestWave3EXIFEditModalHookFallbackAndCacheRefresh(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "exif_target.jpg")
	jpgBytes, _ := buildTestJPEGWithEXIFGPSAndICC(t, 160, 120, 35.6895, 139.6917, 42.0)
	if err := os.WriteFile(imgPath, jpgBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	_, st, uiApp := newWave2BApp(t, imgPath)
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
	t.Cleanup(func() { updateEditableEXIFFn = origFn })
	updateEditableEXIFFn = defaultUpdateEditableEXIF

	if err := tt.Click(tr.ExifEditSaveBtn); err != nil {
		t.Fatalf("click Save with default fallback hook: %v", err)
	}
	tt.Frame()
	if !uiApp.exifEditModalOpen() {
		t.Fatal("expected modal to remain open when EXIF writer hook is unavailable")
	}
	if !tt.HasText(tr.ExifEditUnavailable) {
		t.Fatalf("expected fallback notice %q, texts=%v", tr.ExifEditUnavailable, tt.Texts())
	}

	// 4. Wire custom hook, edit all 4 fields, save -> hook invoked, caches invalidated, Inspector refreshed.
	var gotPath, gotDT, gotDesc, gotArtist, gotCopy string
	reloaded := false
	prevReload := st.OnFileReloaded
	st.OnFileReloaded = func(p string) {
		if platform.EqualPath(p, imgPath) {
			reloaded = true
		}
		if prevReload != nil {
			prevReload(p)
		}
	}
	updateEditableEXIFFn = func(path, dateTime, desc, artist, copyright string) error {
		gotPath, gotDT, gotDesc, gotArtist, gotCopy = path, dateTime, desc, artist, copyright
		return nil
	}

	uiApp.exifEdit.dateTime = "2026-06-18 09:45:00"
	uiApp.exifEdit.desc = "Golden hour skyline"
	uiApp.exifEdit.artist = "Ada Lovelace"
	uiApp.exifEdit.copyright = "© 2026 Ada Studio"
	tt.Frame()

	if err := tt.Click(tr.ExifEditSaveBtn); err != nil {
		t.Fatalf("click Save with wired hook: %v", err)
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
