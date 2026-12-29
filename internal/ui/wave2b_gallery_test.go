package ui

import (
	"context"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/i18n"
	"aicsiy/internal/platform"

	myui "github.com/egoist/mygo/ui"
)

// wave2bView renders the root view (which wires gallery popovers and batch modals into root.go).
func wave2bView(a *AppUI) func(c *myui.Context) {
	return a.View
}

func wave2bToasts(a *AppUI) []string {
	a.toastMu.Lock()
	defer a.toastMu.Unlock()
	out := make([]string, 0, len(a.pendingToasts))
	for _, t := range a.pendingToasts {
		out = append(out, t.Title)
	}
	return out
}

func wave2bHasToast(tt *myui.Tester, a *AppUI, want string) bool {
	if tt != nil && tt.HasText(want) {
		return true
	}
	for _, t := range wave2bToasts(a) {
		if t == want {
			return true
		}
	}
	return false
}

func newWave2BApp(t *testing.T, open string) (*fakeHost, *app.State, *AppUI) {
	t.Helper()
	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	ui := NewAppUI(st)
	t.Cleanup(ui.releaseWave2BState)
	if open != "" {
		if err := st.OpenPath(open); err != nil {
			t.Fatal(err)
		}
		waitReady(t, st)
	}
	return host, st, ui
}

func wave2bFileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func waitGalleryResults(t *testing.T, st *app.State, query string) []app.FilterMatch {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		pending, invalid := st.GalleryFilterStatus(query)
		if invalid != "" || time.Now().After(deadline) {
			t.Fatalf("filter %q: invalid=%q pending=%d", query, invalid, pending)
		}
		if pending == 0 {
			return st.Playlist.Filter(query)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestGalleryFiltersAfterAsyncOpen(t *testing.T) {
	dir := t.TempDir()
	paths := make([]string, 50)
	for i := range paths {
		paths[i] = filepath.Join(dir, fmt.Sprintf("pic_%02d.png", i))
		writeTestPNG(t, paths[i], 120+i, 80, color.RGBA{A: 255})
	}
	_, st, view := newWave2BApp(t, "")
	defer view.ReleaseResources()
	defer st.CloseImage()
	done := make(chan bool, 1)
	onDone := func(ok bool) { done <- ok }
	for _, n := range []int{50, 2} {
		var started bool
		if n == 50 {
			started = st.OpenAsyncPath(dir, onDone)
		} else {
			started = st.OpenListAsyncPaths(paths[:n], onDone)
		}
		if !started {
			t.Fatal("open did not start")
		}
		select {
		case ok := <-done:
			if !ok {
				t.Fatal("open failed")
			}
		case <-time.After(4 * time.Second):
			t.Fatal("open timed out")
		}
		view.toggleGallery()
		view.galleryQuery = "w>100"
		if matches := waitGalleryResults(t, st, view.galleryQuery); len(matches) != n {
			t.Fatalf("got %d/%d matches", len(matches), n)
		}
		view.openGalleryItem(n - 1)
		view.toggleGallery()
		if view.galleryQuery != "w>100" || view.gallerySelected != n-1 {
			t.Fatalf("lost query or focus: %q %d", view.galleryQuery, view.gallerySelected)
		}
		for _, token := range []string{"type:typo", "w>oops", "ext:"} {
			if _, invalid := st.GalleryFilterStatus(token); invalid != token || len(st.Playlist.Filter(token)) != 0 {
				t.Fatalf("unreported invalid filter: %s", token)
			}
		}
		view.toggleGallery()
		st.CloseImage()
	}
	book := filepath.Join(t.TempDir(), "pages.zip")
	writeRegressionArchive(t, book, "a.png", "b.png", "c.png", "d.png")
	if err := st.OpenPath(book); err != nil {
		t.Fatal(err)
	}
	if matches := waitGalleryResults(t, st, "w>100"); len(matches) != 2 {
		t.Fatalf("archive dimensions: %v", matches)
	}
}

func TestGalleryHiddenSelectionAndRenameChain(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for i := 1; i <= 3; i++ {
		p := filepath.Join(dir, fmt.Sprintf("pic_%02d.png", i))
		writeTestPNG(t, p, 100+i, 45, color.RGBA{A: 255})
		paths = append(paths, p)
	}
	_, st, view := newWave2BApp(t, paths[1])
	defer view.ReleaseResources()
	defer st.CloseImage()
	view.toggleGallery()
	view.gallerySelectAll(st.Playlist.Filter(""))
	view.galleryQuery = "pic_03"
	st.Settings.ConfirmDelete = false
	s := &view.w2b().batch
	for _, open := range []func([]string) bool{view.openBatchTrash, view.openBatchRename, view.openBatchConvert} {
		if !open(view.gallerySelectionPaths()) || !view.batchModalOpen() || len(s.paths) != 1 || s.paths[0] != paths[2] || len(s.allPaths) != 3 {
			t.Fatalf("unexpected scope: %v of %v", s.paths, s.allPaths)
		}
		view.closeBatchModal()
	}
	view.galleryQuery = ""
	view.openBatchRename(view.gallerySelectionPaths())
	s.renamePattern, s.renameStart = "pic_", "2"
	if plan := view.previewRename(); len(plan) != 3 || batchRenameConflicts(plan) != 0 {
		t.Fatalf("unexpected initial plan: %+v", plan)
	}
	last := filepath.Join(dir, "pic_04.png")
	writeTestPNG(t, last, 42, 24, color.RGBA{A: 255})
	if view.applyBatchRename() || !wave2bFileExists(paths[0]) {
		t.Fatal("a file created after preview should block the rename")
	}
	if err := os.Remove(last); err != nil {
		t.Fatal(err)
	}
	if !view.applyBatchRename() {
		t.Fatal(s.renameErr)
	}
	if st.Playlist.Current() != paths[2] || len(view.gallerySelectionPaths()) != 3 || !view.galleryIsSelected(last) {
		t.Fatalf("lost active or selected paths: %s %v", st.Playlist.Current(), view.gallerySelectionPaths())
	}
	if m := waitGalleryResults(t, st, "w=102"); len(m) != 1 || m[0].Path != paths[2] {
		t.Fatalf("wrong dimensions after rename: %+v", m)
	}
}

func TestGalleryDetectsAnimatedWebP(t *testing.T) {
	dir := t.TempDir()
	webp := filepath.Join(dir, "movie.webp")
	if err := os.WriteFile(webp, readTestFile(t, "../../testdata/compat/11_animated_vp8x.webp"), 0600); err != nil {
		t.Fatal(err)
	}
	single := filepath.Join(dir, "single.gif")
	writeTestAnimGIF(t, single, 30, 20, []color.RGBA{{G: 100, A: 255}})
	_, st, view := newWave2BApp(t, single)
	defer view.ReleaseResources()
	defer st.CloseImage()
	if m := waitGalleryResults(t, st, "type:animated"); len(m) != 1 || m[0].Path != webp {
		t.Fatalf("animated results: %+v", m)
	}
	if m := waitGalleryResults(t, st, "type:static"); len(m) != 1 || m[0].Path != single {
		t.Fatalf("static results: %+v", m)
	}
}

func TestWave2BGalleryFilterSortSelectionDensity(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "01_red.png")
	p2 := filepath.Join(dir, "02_green.png")
	p3 := filepath.Join(dir, "03_anim.gif")
	p4 := filepath.Join(dir, "04_raw.dng")
	writeTestPNG(t, p1, 120, 80, color.RGBA{R: 220, A: 255})
	writeTestPNG(t, p2, 120, 80, color.RGBA{G: 200, A: 255})
	writeTestAnimGIF(t, p3, 60, 40, []color.RGBA{{R: 255, A: 255}, {B: 255, A: 255}})
	if err := os.WriteFile(p4, []byte("not-a-real-raw"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, st, ui := newWave2BApp(t, p1)
	tr := i18n.Get(i18n.LangEN)
	if st.Playlist.Len() != 4 {
		t.Fatalf("expected 4 playlist entries, got %d", st.Playlist.Len())
	}
	ui.toggleGallery()
	tt := myui.NewTester(wave2bView(ui), 1280, 800)
	tt.Frame()

	// Filter dropdown button opens the popover with type filters, density & select actions.
	if err := tt.Click(tr.GalleryFilterBtn); err != nil {
		t.Fatalf("click Filter dropdown: %v", err)
	}
	tt.Frame()
	if !ui.w2b().filterPopoverOpen {
		t.Fatal("expected filter popover to open")
	}
	if err := tt.Click(tr.FilterRAW); err != nil {
		t.Fatalf("click RAW filter option: %v", err)
	}
	tt.Frame()
	if st.Playlist.FilterKind() != app.FilterRAW || len(st.Playlist.Filter("")) != 1 {
		t.Fatalf("RAW filter not applied: kind=%v matches=%d", st.Playlist.FilterKind(), len(st.Playlist.Filter("")))
	}
	ui.setGalleryFilterKind(app.FilterAnimated)
	if m := waitGalleryResults(t, st, ""); len(m) != 1 || !strings.HasSuffix(m[0].Path, ".gif") {
		t.Fatalf("animated filter mismatch: %+v", m)
	}
	ui.setGalleryFilterKind(app.FilterStatic)
	if m := waitGalleryResults(t, st, ""); len(m) != 2 {
		t.Fatalf("static filter expected 2 PNGs, got %d", len(m))
	}
	ui.setGalleryFilterKind(app.FilterAll)
	if m := st.Playlist.Filter("ext:gif"); len(m) != 1 {
		t.Fatalf("ext:gif search syntax expected 1 match, got %d", len(m))
	}
	tt.Frame()

	// Mutual exclusion: opening Sort popover closes Filter popover.
	sortWideLabel := gallerySortLabel(tr, st.Settings.SortMode) + " ↑"
	if st.Settings.SortDesc {
		sortWideLabel = gallerySortLabel(tr, st.Settings.SortMode) + " ↓"
	}
	if err := tt.Click(sortWideLabel); err != nil {
		t.Fatalf("click Sort dropdown %q: %v", sortWideLabel, err)
	}
	tt.Frame()
	if ui.w2b().filterPopoverOpen || !ui.w2b().sortPopoverOpen {
		t.Fatalf("expected mutual exclusion: filter=%v sort=%v", ui.w2b().filterPopoverOpen, ui.w2b().sortPopoverOpen)
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if ui.w2b().sortPopoverOpen {
		t.Fatal("expected Escape to close Sort popover")
	}

	// Narrow windows keep a single-row top bar with compact Filter & Sort dropdowns (no second-row toolbar).
	for _, nw := range []int{1000, 800} {
		tt.SetSize(nw, 800)
		tt.Frame()
		if _, ok := tt.Find(tr.GalleryFilterBtn); !ok {
			t.Fatalf("winW=%d missing compact Filter button", nw)
		}
		sortCompact := tr.GallerySortBtn + " ↑"
		if st.Settings.SortDesc {
			sortCompact = tr.GallerySortBtn + " ↓"
		}
		if _, ok := tt.Find(sortCompact); !ok {
			t.Fatalf("winW=%d missing compact Sort button %q", nw, sortCompact)
		}
	}
	tt.SetSize(1280, 800)
	tt.Frame()

	// Extended sort modes inside Sort dropdown: Date Taken + Shuffle with Reshuffle.
	if err := tt.Click(sortWideLabel); err != nil {
		t.Fatalf("open Sort dropdown: %v", err)
	}
	tt.Frame()
	if err := tt.Click(tr.SortByDateTaken); err != nil {
		t.Fatalf("click Date Taken sort: %v", err)
	}
	tt.Frame()
	if st.Settings.SortMode != app.SortByDateTaken || !st.Settings.SortDesc {
		t.Fatalf("expected SortByDateTaken desc, got mode=%v desc=%v", st.Settings.SortMode, st.Settings.SortDesc)
	}
	if err := tt.Click(tr.SortByDateTaken + " ↓"); err != nil {
		t.Fatalf("reopen Sort dropdown: %v", err)
	}
	tt.Frame()
	if err := tt.Click(tr.SortByShuffle); err != nil {
		t.Fatalf("click Shuffle sort: %v", err)
	}
	tt.Frame()
	if st.Settings.SortMode != app.SortByShuffle {
		t.Fatalf("expected SortByShuffle, got %v", st.Settings.SortMode)
	}
	seed := st.Playlist.ShuffleSeed()
	if err := tt.Click(tr.SortByShuffle); err != nil {
		t.Fatalf("reopen Sort dropdown in shuffle mode: %v", err)
	}
	tt.Frame()
	if err := tt.Click(tr.ReshuffleBtn); err != nil {
		t.Fatalf("click Reshuffle: %v", err)
	}
	tt.Frame()
	if st.Playlist.ShuffleSeed() == seed {
		t.Fatalf("expected reshuffle to change the seed")
	}
	st.SetSort(app.SortByName, false)
	tt.Frame()

	// Ctrl / Shift click multi-select semantics.
	matches := st.Playlist.Filter("")
	if ui.galleryClickItem(matches, 0, myui.Ctrl) {
		t.Fatalf("Ctrl+click must not open the image")
	}
	ui.galleryClickItem(matches, 2, myui.Ctrl)
	if n := ui.gallerySelectedCount(); n != 2 {
		t.Fatalf("expected 2 selected after Ctrl clicks, got %d", n)
	}
	ui.galleryClickItem(matches, 3, myui.Shift)
	if n := ui.gallerySelectedCount(); n != 2 || !ui.galleryIsSelected(matches[2].Path) || !ui.galleryIsSelected(matches[3].Path) {
		t.Fatalf("Shift range from anchor 2..3 expected, got %v", ui.gallerySelectionPaths())
	}
	ui.galleryClickItem(matches, 0, myui.Ctrl|myui.Shift)
	if n := ui.gallerySelectedCount(); n != 4 {
		t.Fatalf("Ctrl+Shift additive range expected 4, got %d", n)
	}
	if !ui.galleryClickItem(matches, 1, 0) || ui.gallerySelectedCount() != 0 {
		t.Fatalf("plain click must open and clear the selection")
	}

	// Ctrl+A selects all filtered tiles and reveals the floating batch bar.
	tt.Key(myui.Cmd, myui.KeyA)
	tt.Frame()
	if n := ui.gallerySelectedCount(); n != 4 {
		t.Fatalf("Ctrl+A expected 4 selected, got %d", n)
	}
	for _, lbl := range []string{tr.GalleryBatchTrash, tr.GalleryBatchRename, tr.GalleryBatchConvert} {
		if _, ok := tt.Find(lbl); !ok {
			t.Fatalf("batch bar missing %q", lbl)
		}
	}
	if err := tt.Click(tr.GalleryClearSelection); err != nil {
		t.Fatalf("clear selection: %v", err)
	}
	tt.Frame()
	if ui.gallerySelectedCount() != 0 {
		t.Fatalf("expected selection cleared")
	}

	// Density: segmented control inside Filter dropdown + Ctrl+wheel.
	if ui.galleryTileWidth() != 164 {
		t.Fatalf("default density should be 164, got %v", ui.galleryTileWidth())
	}
	if err := tt.Click(tr.GalleryFilterBtn); err != nil {
		t.Fatalf("open Filter dropdown for density: %v", err)
	}
	tt.Frame()
	if err := tt.Click(tr.GalleryDensityLarge); err != nil {
		t.Fatalf("click large density: %v", err)
	}
	tt.Frame()
	if ui.galleryTileWidth() != 228 {
		t.Fatalf("expected large density 228, got %v", ui.galleryTileWidth())
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	g := galleryGeom{padX: 20, topPad: 10, gap: 10, cardH: 100, rowStride: 110, cols: 4, startIdx: 0, count: 4}
	ui.galleryContentInput(myui.InputEvent{Kind: myui.InputScroll, DY: 3, Mods: myui.Ctrl}, g, 1000, matches)
	ui.galleryContentInput(myui.InputEvent{Kind: myui.InputScroll, DY: 3, Mods: myui.Ctrl}, g, 1000, matches)
	if ui.galleryTileWidth() != 120 {
		t.Fatalf("Ctrl+wheel down twice expected compact 120, got %v", ui.galleryTileWidth())
	}
	if ui.galleryContentInput(myui.InputEvent{Kind: myui.InputScroll, DY: 3}, g, 1000, matches) {
		t.Fatalf("plain wheel must keep scrolling the grid")
	}
	ui.setGalleryDensity(galleryDensityStandard)

	// Rubber-band marquee selection starting in the gutter.
	if ui.galleryContentInput(myui.InputEvent{Kind: myui.InputPointerDown, X: 100, Y: 50}, g, 1000, matches) {
		t.Fatalf("press on a card must stay a click, not start a marquee")
	}
	if !ui.galleryContentInput(myui.InputEvent{Kind: myui.InputPointerDown, X: 5, Y: 5}, g, 1000, matches) {
		t.Fatalf("press in the gutter should start a marquee")
	}
	ui.galleryContentInput(myui.InputEvent{Kind: myui.InputPointerMove, X: 600, Y: 60, Button: 0}, g, 1000, matches)
	ui.galleryContentInput(myui.InputEvent{Kind: myui.InputPointerUp, X: 600, Y: 60}, g, 1000, matches)
	if n := ui.gallerySelectedCount(); n != 3 {
		t.Fatalf("marquee over first three cards expected 3 selected, got %d (%v)", n, ui.gallerySelectionPaths())
	}
	tt.Frame()
	if _, ok := tt.Find(fmt.Sprintf(tr.GallerySelectedFmt, 3)); !ok {
		t.Fatalf("expected selection summary for 3 items")
	}
}

func TestWave2BGalleryItemQuickMenu(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "01_a.png")
	p2 := filepath.Join(dir, "02_b.png")
	writeTestPNG(t, p1, 100, 80, color.RGBA{R: 200, A: 255})
	writeTestPNG(t, p2, 100, 80, color.RGBA{B: 200, A: 255})
	host, st, ui := newWave2BApp(t, p1)
	tr := i18n.Get(i18n.LangEN)
	ui.toggleGallery()
	tt := myui.NewTester(wave2bView(ui), 1280, 800)
	tt.Frame()

	if err := tt.RightClick("02_b.png"); err != nil {
		t.Fatalf("right-click gallery tile: %v", err)
	}
	tt.Frame()
	for _, lbl := range []string{tr.OpenImageAction, tr.MenuCompareWithCur, tr.MenuCopyFile, tr.MenuRenameFile, tr.MenuShowInFolder, tr.MenuMoveToTrash} {
		if _, ok := tt.Find(lbl); !ok {
			t.Fatalf("gallery quick menu missing %q (texts=%v)", lbl, tt.Texts())
		}
	}
	if err := tt.Click(tr.MenuShowInFolder); err != nil {
		t.Fatalf("click show in folder: %v", err)
	}
	tt.Frame()
	if !platform.EqualPath(host.revealedPath, p2) {
		t.Fatalf("expected reveal of %s, got %s", p2, host.revealedPath)
	}

	// Filmstrip item right-click exposes the same complete 6-action quick menu.
	st.GalleryOpen = false
	st.Settings.ShowFilmstrip = true
	tt.Frame()
	if err := tt.RightClick("Thumb 2"); err != nil {
		t.Fatalf("right-click filmstrip item: %v", err)
	}
	tt.Frame()
	for _, lbl := range []string{tr.OpenImageAction, tr.MenuCompareWithCur, tr.MenuCopyFile, tr.MenuRenameFile, tr.MenuShowInFolder, tr.MenuMoveToTrash} {
		if _, ok := tt.Find(lbl); !ok {
			t.Fatalf("filmstrip quick menu missing %q (texts=%v)", lbl, tt.Texts())
		}
	}
}

func TestWave2BBatchRenamePreviewConflictsAndAtomicApply(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for i, c := range []color.RGBA{{R: 200, A: 255}, {G: 200, A: 255}, {B: 200, A: 255}} {
		p := filepath.Join(dir, fmt.Sprintf("img_%d.png", i))
		writeTestPNG(t, p, 64, 48, c)
		paths = append(paths, p)
	}

	plan := planBatchRename(paths, "trip_", 1)
	if len(plan) != 3 || filepath.Base(plan[0].Dst) != "trip_01.png" || filepath.Base(plan[2].Dst) != "trip_03.png" {
		t.Fatalf("unexpected prefix plan: %+v", plan)
	}
	if batchRenameConflicts(plan) != 0 {
		t.Fatalf("unexpected conflicts: %+v", plan)
	}
	if got := filepath.Base(planBatchRename(paths, "{name}-{n:03}", 9)[0].Dst); got != "img_0-009.png" {
		t.Fatalf("template expansion mismatch: %s", got)
	}
	blocker := filepath.Join(dir, "trip_02.png")
	writeTestPNG(t, blocker, 8, 8, color.RGBA{A: 255})
	plan = planBatchRename(paths, "trip_", 1)
	if plan[1].Conflict != batchConflictExists {
		t.Fatalf("expected existing-file conflict, got %+v", plan[1])
	}
	if planBatchRename(paths, "bad:name", 1)[0].Conflict != batchConflictInvalid {
		t.Fatalf("expected invalid-name conflict")
	}
	if p := planBatchRename(paths, "same{}", 1); p[0].Conflict != batchConflictDuplicate || p[1].Conflict != batchConflictDuplicate {
		t.Fatalf("expected duplicate conflicts, got %+v", p)
	}
	if _, err := executeBatchRename(plan); err == nil {
		t.Fatalf("executing a conflicting plan must fail")
	}
	_ = os.Remove(blocker)

	// Two-phase rename handles swaps inside the batch.
	swap := []batchRenameItem{{Src: paths[0], Dst: paths[1]}, {Src: paths[1], Dst: paths[0]}}
	before0, _ := os.ReadFile(paths[0])
	if _, err := executeBatchRename(swap); err != nil {
		t.Fatalf("swap rename failed: %v", err)
	}
	after1, _ := os.ReadFile(paths[1])
	if string(before0) != string(after1) {
		t.Fatalf("swap rename did not exchange contents")
	}

	// UI flow: dialog preview + apply re-keys the playlist and selection.
	_, st, ui := newWave2BApp(t, paths[0])
	tr := i18n.Get(i18n.LangEN)
	ui.toggleGallery()
	for _, p := range paths {
		ui.gallerySetSelected(p, true)
	}
	if !ui.openBatchRename(ui.gallerySelectionPaths()) {
		t.Fatalf("openBatchRename failed")
	}
	ui.w2b().batch.renamePattern = "trip_"
	ui.w2b().batch.renameStart = "7"
	tt := myui.NewTester(wave2bView(ui), 1280, 800)
	tt.Frame()
	if _, ok := tt.Find(tr.BatchRenameApplyBtn); !ok {
		t.Fatalf("batch rename dialog not rendered")
	}
	if !tt.HasText("trip_07.png") {
		t.Fatalf("live preview missing trip_07.png: %v", tt.Texts())
	}
	if err := tt.Click(tr.BatchRenameApplyBtn); err != nil {
		t.Fatalf("click apply: %v", err)
	}
	tt.Frame()
	for _, name := range []string{"trip_07.png", "trip_08.png", "trip_09.png"} {
		p := filepath.Join(dir, name)
		if !wave2bFileExists(p) {
			t.Fatalf("expected %s on disk", name)
		}
		if st.Playlist.IndexOf(p) < 0 {
			t.Fatalf("playlist missing renamed %s", name)
		}
		if !ui.galleryIsSelected(p) {
			t.Fatalf("selection not re-keyed for %s", name)
		}
	}
	if ui.batchModalOpen() {
		t.Fatalf("dialog should close after a successful rename")
	}
	if !wave2bHasToast(tt, ui, fmt.Sprintf(tr.ToastBatchRenamedFmt, 3)) {
		t.Fatalf("missing rename toast: pending=%v texts=%v", wave2bToasts(ui), tt.Texts())
	}
}

func TestWave2BBatchConvertResizeRecipeAndCancel(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "wide.png")
	p2 := filepath.Join(dir, "tall.png")
	writeTestPNG(t, p1, 400, 200, color.RGBA{R: 120, G: 60, B: 30, A: 255})
	writeTestPNG(t, p2, 150, 300, color.RGBA{R: 30, G: 60, B: 120, A: 255})
	out := filepath.Join(t.TempDir(), "export")

	written, errs := runBatchConvert(context.Background(), batchConvertJob{
		Paths: []string{p1, p2}, OutDir: out, Ext: ".jpg", Quality: 85, LongEdge: 100, StripMeta: true,
	}, nil)
	if len(errs) != 0 || len(written) != 2 {
		t.Fatalf("convert failed: written=%v errs=%v", written, errs)
	}
	for _, w := range written {
		f, err := os.Open(w)
		if err != nil {
			t.Fatal(err)
		}
		cfg, _, err := image.DecodeConfig(f)
		f.Close()
		if err != nil {
			t.Fatalf("decode %s: %v", w, err)
		}
		if max(cfg.Width, cfg.Height) != 100 {
			t.Fatalf("expected long edge 100 for %s, got %dx%d", w, cfg.Width, cfg.Height)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if w, errs := runBatchConvert(ctx, batchConvertJob{Paths: []string{p1}, OutDir: out, Ext: ".png"}, nil); len(w) != 0 || len(errs) == 0 {
		t.Fatalf("cancelled convert must write nothing: %v %v", w, errs)
	}

	// UI flow with the copied grading recipe applied.
	_, _, ui := newWave2BApp(t, p1)
	tr := i18n.Get(i18n.LangEN)
	ui.copiedRecipe.Exposure = 1.0
	ui.hasCopiedRecipe = true
	if !ui.openBatchConvert([]string{p1, p2}) {
		t.Fatalf("openBatchConvert failed")
	}
	s := &ui.w2b().batch
	s.convOutDir = filepath.Join(t.TempDir(), "graded")
	s.convFormat = ".png"
	s.convRecipe = true
	tt := myui.NewTester(wave2bView(ui), 1280, 800)
	tt.Frame()
	if _, ok := tt.Find(tr.BatchConvertStartBtn); !ok {
		t.Fatalf("batch convert dialog not rendered")
	}
	job := ui.batchConvertJobFromState()
	if job.Recipe == nil || job.Recipe.Exposure != 1.0 {
		t.Fatalf("expected copied recipe in job, got %+v", job.Recipe)
	}
	if err := tt.Click(tr.BatchConvertStartBtn); err != nil {
		t.Fatalf("click start: %v", err)
	}
	tt.Frame()
	entries, _ := os.ReadDir(s.convOutDir)
	if len(entries) != 2 {
		t.Fatalf("expected 2 graded outputs, got %d", len(entries))
	}
	if !wave2bHasToast(tt, ui, fmt.Sprintf(tr.ToastBatchConvertedFmt, 2)) {
		t.Fatalf("missing convert toast: pending=%v texts=%v", wave2bToasts(ui), tt.Texts())
	}
	if ui.batchModalOpen() {
		t.Fatalf("dialog should close after a clean batch convert")
	}
}

func TestWave2BAnimSpeedCapsuleAndFrameExport(t *testing.T) {
	dir := t.TempDir()
	gifPath := filepath.Join(dir, "loop.gif")
	writeTestAnimGIF(t, gifPath, 80, 60, []color.RGBA{
		{R: 255, A: 255}, {G: 255, A: 255}, {B: 255, A: 255},
	})
	_, st, ui := newWave2BApp(t, gifPath)
	tr := i18n.Get(i18n.LangEN)
	tt := myui.NewTester(wave2bView(ui), 1280, 800)
	tt.Frame()

	if _, ok := tt.Find(tr.AnimSpeedLabel + " 1×"); !ok {
		t.Fatalf("speed capsule missing from animation controls")
	}
	if err := tt.Click(tr.AnimSpeedLabel + " 1×"); err != nil {
		t.Fatalf("click speed capsule: %v", err)
	}
	tt.Frame()
	if st.EffectiveAnimSpeed() != 1.5 {
		t.Fatalf("expected 1.5x after one cycle, got %v", st.EffectiveAnimSpeed())
	}
	_, asset, _ := st.CurrentAsset()
	if asset == nil || asset.Player == nil || asset.Player.Rate() != 1.5 {
		t.Fatalf("player rate should follow AnimSpeed")
	}
	for _, want := range []float64{2.0, 0.25, 0.5, 1.0} {
		if got := ui.cycleAnimSpeed(nil); got != want {
			t.Fatalf("cycle expected %v, got %v", want, got)
		}
	}
	if formatAnimSpeed(0.25) != "0.25×" || formatAnimSpeed(2) != "2×" {
		t.Fatalf("speed label formatting mismatch")
	}

	out := t.TempDir()
	if !ui.exportAnimFramesToDir(out, true) {
		t.Fatalf("export all frames failed to start")
	}
	frames, _ := os.ReadDir(filepath.Join(out, "loop_frames"))
	if len(frames) != 3 {
		t.Fatalf("expected 3 exported frames, got %d", len(frames))
	}
	if !wave2bHasToast(nil, ui, fmt.Sprintf(tr.ToastAnimFramesExportedFmt, 3, "loop_frames")) {
		t.Fatalf("missing frames toast: %v", wave2bToasts(ui))
	}
	// Hover the anim controls to verify export-current / export-all buttons expand cleanly on desktop width.
	if playR, ok := tt.Find(tr.AnimPauseTip); ok {
		tt.Move(playR.X+playR.W*0.5, playR.Y+playR.H*0.5)
		tt.Advance(250 * time.Millisecond)
		if _, ok := tt.Find(tr.AnimExportFramesTip); !ok {
			t.Fatalf("expected export-all-frames button in expanded anim controls")
		}
	}
	if !ui.exportAnimFramesToDir(out, false) {
		t.Fatalf("export current frame failed to start")
	}
	matches, _ := filepath.Glob(filepath.Join(out, "loop_frame_*.png"))
	if len(matches) != 1 {
		t.Fatalf("expected one current-frame PNG, got %v", matches)
	}
	f, err := os.Open(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := image.DecodeConfig(f)
	f.Close()
	if err != nil || cfg.Width != 80 || cfg.Height != 60 {
		t.Fatalf("exported frame decode mismatch: %v %+v", err, cfg)
	}
}

func TestWave2BSlideshowInlineIntervalShuffleAndPureCanvas(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for i := 0; i < 5; i++ {
		p := filepath.Join(dir, fmt.Sprintf("s%d.png", i))
		writeTestPNG(t, p, 50, 40, color.RGBA{R: uint8(40 * i), A: 255})
		paths = append(paths, p)
	}
	_, st, ui := newWave2BApp(t, paths[0])
	tr := i18n.Get(i18n.LangEN)
	st.Settings.SlideshowInterval = 4
	tt := myui.NewTester(wave2bView(ui), 1280, 800)
	tt.Frame()

	ui.toggleSlideshow(nil)
	tt.Frame()
	if !st.SlideshowActive {
		t.Fatalf("slideshow should be active")
	}
	if err := tt.Click(tr.SetSlideshowSecTitle + " +"); err != nil {
		t.Fatalf("click interval +: %v", err)
	}
	tt.Frame()
	if st.Settings.SlideshowInterval != 5 {
		t.Fatalf("expected 5s after +, got %d", st.Settings.SlideshowInterval)
	}
	if ui.adjustSlideshowInterval(-10) != 2 || ui.adjustSlideshowInterval(+100) != 30 {
		t.Fatalf("interval must clamp to [2, 30]")
	}
	if err := tt.Click(tr.SetSlideshowShuffleTitle); err != nil {
		t.Fatalf("click shuffle toggle: %v", err)
	}
	tt.Frame()
	if !st.Settings.SlideshowShuffle {
		t.Fatalf("shuffle should be enabled")
	}
	cur := st.Playlist.Index()
	seen := map[int]bool{}
	for i := 0; i < st.Playlist.Len()-1; i++ {
		idx := ui.nextSlideshowShuffleIndex()
		if idx < 0 || idx == cur || seen[idx] {
			t.Fatalf("shuffle bag must draw distinct non-current indices, got %d (seen %v)", idx, seen)
		}
		seen[idx] = true
	}
	if !ui.advanceSlideshow() {
		t.Fatalf("shuffle advance should jump")
	}
	ui.stopSlideshow()
	if st.SlideshowActive {
		t.Fatalf("slideshow should stop")
	}

	// SlideshowPureCanvas auto-enters and restores Pure Canvas.
	st.Settings.SlideshowPureCanvas = true
	ui.toggleSlideshow(nil)
	if !st.PureCanvas {
		t.Fatalf("slideshow should auto-enter Pure Canvas")
	}
	st.SlideshowActive = false // e.g. stopped by Esc elsewhere
	ui.tickSlideshow(nil)
	if st.PureCanvas {
		t.Fatalf("Pure Canvas should be restored when the slideshow ends")
	}

	// Ticking with shuffle on advances without finishing.
	st.Settings.SlideshowPureCanvas = false
	ui.toggleSlideshow(nil)
	before := st.Playlist.Index()
	ui.slideshowLastTick = time.Now().Add(-time.Minute)
	tt.Frame()
	if st.Playlist.Index() == before {
		t.Fatalf("expected the slideshow tick to advance")
	}
	ui.stopSlideshow()
}
