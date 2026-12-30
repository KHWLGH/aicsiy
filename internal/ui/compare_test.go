package ui

import (
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

func waitCompareReady(t *testing.T, st *app.State, slot app.CompareSlot) *decoder.Asset {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		state, ast, _ := st.CompareAsset(slot)
		if state == 2 && ast != nil { // cache.StateReady == 2
			return ast
		}
		time.Sleep(10 * time.Millisecond)
	}
	state, ast, err := st.CompareAsset(slot)
	t.Fatalf("slot %d did not become ready: state=%v ast=%v err=%v path=%q", slot, state, ast, err, st.CompareSlotRef(slot).Path)
	return nil
}

func TestCompareExternalSlotSurvivesRefresh(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "1.png")
	second := filepath.Join(dir, "2.png")
	external := filepath.Join(t.TempDir(), "chosen.png")
	writeTestPNG(t, first, 120, 70, color.RGBA{G: 80, A: 255})
	writeTestPNG(t, external, 150, 70, color.RGBA{B: 100, A: 255})
	host, st, a := newWave2BApp(t, first)
	defer a.ReleaseResources()
	defer st.CloseImage()
	st.EnterCompare()
	host.openPaths = []string{external}
	a.openCompareFilePicker(app.CompareSlotB)
	waitCompareReady(t, st, app.CompareSlotB)
	writeTestPNG(t, second, 60, 100, color.RGBA{R: 100, A: 255})
	a.refreshFolderAndCurrent(nil)
	if st.Playlist.Len() != 2 || st.Compare.SlotB.Path != external {
		t.Fatalf("refresh replaced the external slot with %q", st.Compare.SlotB.Path)
	}
	st.SwapCompareSlots()
	st.RemovePathFromPlaylist(first)
	if st.Compare.SlotA.Path != external || st.Compare.SlotB.Path != second {
		t.Fatalf("unexpected slots after removing the local image: %q, %q", st.Compare.SlotA.Path, st.Compare.SlotB.Path)
	}
}

type trashCountingHost struct {
	fakeHost
	trashCalls int
}

func (h *trashCountingHost) TrashFile(string) error {
	h.trashCalls++
	return nil
}

func TestDualImageCompareFullFlow(t *testing.T) {
	dir := t.TempDir()
	p0 := filepath.Join(dir, "00_base.png")
	p1 := filepath.Join(dir, "01_alt.png")
	p2 := filepath.Join(dir, "02_third.png")
	extDir := t.TempDir()
	pExt := filepath.Join(extDir, "external.png")

	writeTestPNG(t, p0, 800, 600, color.RGBA{R: 200, G: 40, B: 40, A: 255})
	writeTestPNG(t, p1, 400, 300, color.RGBA{R: 40, G: 200, B: 40, A: 255})
	writeTestPNG(t, p2, 800, 600, color.RGBA{R: 40, G: 40, B: 200, A: 255})
	writeTestPNG(t, pExt, 640, 480, color.RGBA{R: 200, G: 200, B: 40, A: 255})

	host := &trashCountingHost{}
	st := app.NewState(host)
	st.SettingsPath = filepath.Join(t.TempDir(), "settings.json")
	st.Lang = i18n.LangZH
	st.Settings.ShowFilmstrip = true
	st.ThemeMode = app.ThemeDark

	if !st.OpenPaths([]string{p0, p1, p2}) {
		t.Fatal("OpenPaths failed")
	}
	waitReady(t, st)

	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})

	drawn := map[app.CompareSlot]*decoder.Asset{}
	uiApp.compareUI.drawSlotHook = func(slot app.CompareSlot, _ *myui.Painter, _ myui.Rect, asset *decoder.Asset) {
		drawn[slot] = asset
	}

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	for range 3 {
		tt.Advance(60 * time.Millisecond)
		tt.Frame()
	}

	tr := uiApp.tr()

	// 0b. Inspect right-click menu exposes Dual Compare at Level 1 and omits PermDelete/Close from Level 1.
	tt.RightClickAt(500, 320)
	tt.Frame()
	if !tt.HasText(tr.MenuDualCompare) {
		t.Fatalf("expected %q at Level 1 of Inspect context menu, got texts=%v", tr.MenuDualCompare, tt.Texts())
	}
	if tt.HasText(tr.MenuPermDelete) || tt.HasText(tr.MenuCloseImage) {
		t.Fatalf("expected PermDelete and CloseImage moved into More submenu, got texts=%v", tt.Texts())
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	// 0c. Ctrl+Click on filmstrip thumbnail enters Compare directly with current image (A) + clicked image (B).
	if err := tt.ClickWith(myui.Ctrl, "Thumb 2"); err != nil {
		t.Fatalf("Ctrl+Click Thumb 2 failed: %v", err)
	}
	waitCompareReady(t, st, app.CompareSlotA)
	waitCompareReady(t, st, app.CompareSlotB)
	tt.Frame()
	if !st.Compare.Active || st.Compare.SlotA.Path != p0 || st.Compare.SlotB.Path != p1 {
		t.Fatalf("expected Ctrl+Click to enter Compare with A=p0 B=p1, got %+v", st.Compare)
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if st.Compare.Active {
		t.Fatal("expected Esc to exit Compare mode entered via Ctrl+Click")
	}
	// Reset playlist selection back to p0 before testing top-bar Compare entry (Esc committed focused Slot B = p1).
	st.JumpTo(0)
	waitReady(t, st)
	tt.Frame()

	// 1. Enter Compare via top-bar button (left of Info icon).
	cmpTip := uiApp.tipSC(tr.DualCompareTip, app.ShortcutDualCompare)
	infoTip := uiApp.tipSC(tr.InspectorTip, app.ShortcutInspector)
	cmpR, okC := tt.Find(cmpTip)
	infoR, okI := tt.Find(infoTip)
	if !okC || !okI {
		t.Fatalf("missing top-bar compare/info buttons: cmp=%v info=%v", okC, okI)
	}
	if cmpR.X+cmpR.W > infoR.X+0.5 {
		t.Fatalf("expected Compare button strictly left of Info button: cmp=%+v info=%+v", cmpR, infoR)
	}
	if err := tt.Click(cmpTip); err != nil {
		t.Fatalf("click Compare button: %v", err)
	}
	waitCompareReady(t, st, app.CompareSlotA)
	waitCompareReady(t, st, app.CompareSlotB)
	tt.Frame()
	if !st.Compare.Active || st.Compare.SlotA.Path != p0 || st.Compare.SlotB.Path != p1 {
		t.Fatalf("unexpected Compare entry state: %+v", st.Compare)
	}

	// 1b. Filmstrip A/B badges render cleanly and divider stops cleanly above filmstrip (including Light mode).
	st.ThemeMode = app.ThemeLight
	tt.SetDark(false)
	for range 4 {
		tt.Advance(80 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("A") || !tt.HasText("B") {
		t.Fatalf("expected filmstrip A and B badges, got texts=%v", tt.Texts())
	}
	thumb1R, okT1 := tt.Find("Thumb 1")
	if !okT1 {
		t.Fatal("missing filmstrip Thumb 1")
	}
	lightImg := tt.Image()
	hasDividerPixel := func(y int) bool {
		if y < 0 || y >= lightImg.Bounds().Dy() {
			return false
		}
		bg := pixelNRGBA(lightImg, 632, y)
		for x := 636; x <= 644; x++ {
			px := pixelNRGBA(lightImg, x, y)
			dr := int(bg.R) - int(px.R)
			dg := int(bg.G) - int(px.G)
			db := int(bg.B) - int(px.B)
			if dr >= 8 && dg >= 8 && db >= 8 {
				return true
			}
		}
		return false
	}
	if !hasDividerPixel(400) {
		t.Fatal("expected visible Side-by-Side divider pixel at y=400 in Light mode")
	}
	gapY := int(thumb1R.Y) - 6
	if hasDividerPixel(gapY) {
		t.Fatalf("expected divider line to stop cleanly above filmstrip (no divider pixel at y=%d, thumb1.Y=%.1f)", gapY, thumb1R.Y)
	}
	st.ThemeMode = app.ThemeDark
	tt.SetDark(true)
	tt.Frame()

	// 2. Clicking Pane B switches focus to B; Right arrow steps ONLY B while A stays locked.
	tt.ClickAt(960, 400)
	tt.Frame()
	if st.Compare.Focus != app.CompareSlotB {
		t.Fatalf("expected clicking right pane to focus Slot B, got %v", st.Compare.Focus)
	}
	tt.Key(0, myui.KeyRight)
	waitCompareReady(t, st, app.CompareSlotB)
	tt.Frame()
	if st.Compare.SlotA.Path != p0 || st.Compare.SlotB.Path != p2 {
		t.Fatalf("expected Right arrow to step ONLY Slot B to p2, got A=%q B=%q", st.Compare.SlotA.Path, st.Compare.SlotB.Path)
	}

	// 3. Swap A <-> B exchanges both slots.
	if err := tt.Click(tr.CompareSwapTip); err != nil {
		t.Fatalf("click Swap: %v", err)
	}
	tt.Frame()
	if st.Compare.SlotA.Path != p2 || st.Compare.SlotB.Path != p0 {
		t.Fatalf("after Swap expected A=p2 B=p0, got A=%q B=%q", st.Compare.SlotA.Path, st.Compare.SlotB.Path)
	}

	// 4. Read-only protection: Delete and Shift+Delete MUST NOT open confirm modal or trash files.
	tt.Key(0, myui.KeyDelete)
	tt.Frame()
	tt.Key(myui.Shift, myui.KeyDelete)
	tt.Frame()
	if uiApp.confirmDeleteOpen || host.trashCalls != 0 {
		t.Fatalf("Delete must be disabled in Compare mode: confirmOpen=%v trashCalls=%d", uiApp.confirmDeleteOpen, host.trashCalls)
	}

	// 4b. Right-click opens streamlined Compare context menu (focusing right pane) and omits destructive actions.
	tt.RightClickAt(960, 400)
	tt.Frame()
	wantCmpMenu := []string{
		tr.CompareReplaceB,
		fmt.Sprintf(tr.CompareCopySlotFmt, "B"),
		fmt.Sprintf(tr.CompareShowInFolderFmt, "B"),
		tr.CompareSwitchToSplit,
		tr.CompareSwapShort,
		tr.CompareSyncShort,
		tr.CompareExitShort,
	}
	for _, want := range wantCmpMenu {
		if !tt.HasText(want) {
			t.Fatalf("expected Compare context menu with %q, got texts=%v", want, tt.Texts())
		}
	}
	if tt.HasText(tr.MenuMoveToTrash) || tt.HasText(tr.MenuPermDelete) || tt.HasText(tr.MenuRenameFile) {
		t.Fatalf("Compare context menu must omit destructive actions, got texts=%v", tt.Texts())
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if !st.Compare.Active {
		t.Fatal("expected Escape to dismiss Compare context menu without exiting Compare mode")
	}

	// 5. Hold-`\` Flicker peek draws the opposite slot's asset in-place while held, reverts on release.
	clear(drawn)
	tt.Frame()
	if drawn[app.CompareSlotA] == nil || drawn[app.CompareSlotA].Path != p2 || drawn[app.CompareSlotB] == nil || drawn[app.CompareSlotB].Path != p0 {
		t.Fatalf("before flicker expected A=p2 B=p0, got A=%v B=%v", drawn[app.CompareSlotA], drawn[app.CompareSlotB])
	}
	st.SetCompareFocus(app.CompareSlotA)
	clear(drawn)
	tt.KeyDown(myui.KeyBackslash)
	tt.Frame()
	if !uiApp.CompareFlickerActive {
		t.Fatal("expected CompareFlickerActive=true while holding Backslash")
	}
	if drawn[app.CompareSlotB] == nil || drawn[app.CompareSlotB].Path != p0 {
		t.Fatalf("expected flicker on focused Slot A to draw Slot B asset p0, got %v", drawn[app.CompareSlotB])
	}
	tt.KeyUp(myui.KeyBackslash)
	tt.Frame()
	if uiApp.CompareFlickerActive {
		t.Fatal("expected CompareFlickerActive=false after releasing Backslash")
	}

	// 6. Toggle Split Curtain layout and drag curtain to update SplitPos.
	if err := tt.Click(tr.CompareSplitTip); err != nil {
		t.Fatalf("click Split layout: %v", err)
	}
	tt.Frame()
	if st.Compare.Layout != app.CompareSplit {
		t.Fatalf("expected CompareSplit layout, got %v", st.Compare.Layout)
	}
	// Drag curtain from center (640, 400) right to (800, 400).
	tt.Press(640, 400)
	tt.Move(800, 400)
	tt.Release(800, 400)
	tt.Frame()
	if st.Compare.SplitPos <= 0.55 {
		t.Fatalf("expected dragging split curtain right to raise SplitPos > 0.55, got %.3f", st.Compare.SplitPos)
	}

	// Return to Side-by-Side and verify per-pane file drop replaces left (A) / right (B).
	if err := tt.Click(tr.CompareSideBySideTip); err != nil {
		t.Fatalf("click SideBySide layout: %v", err)
	}
	tt.Frame()
	if !tt.DropFiles(200, 400, pExt) {
		t.Fatal("DropFiles on left pane was not accepted")
	}
	tt.Frame()
	waitCompareReady(t, st, app.CompareSlotA)
	if st.Compare.SlotA.Path != pExt {
		t.Fatalf("expected left pane drop to load pExt into Slot A, got %q", st.Compare.SlotA.Path)
	}
	if !tt.DropFiles(1000, 400, p1) {
		t.Fatal("DropFiles on right pane was not accepted")
	}
	tt.Frame()
	waitCompareReady(t, st, app.CompareSlotB)
	if st.Compare.SlotB.Path != p1 {
		t.Fatalf("expected right pane drop to load p1 into Slot B, got %q", st.Compare.SlotB.Path)
	}

	// 7. Inspector A/B switcher & specs diff card.
	st.SidebarOpen = true
	for range 4 {
		tt.Advance(60 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText(tr.CompareDiffHeading) {
		t.Fatalf("expected Inspector A/B diff heading %q, got texts=%v", tr.CompareDiffHeading, tt.Texts())
	}
	if st.Compare.Focus != app.CompareSlotB {
		t.Fatalf("expected Slot B focused after dropping into right pane, got %v", st.Compare.Focus)
	}
	// Click tab A in Inspector to switch focus back to Slot A.
	tabALabel := "A · " + filepath.Base(pExt)
	if err := tt.Click(tabALabel); err != nil {
		t.Fatalf("click Inspector tab %q: %v", tabALabel, err)
	}
	tt.Frame()
	if st.Compare.Focus != app.CompareSlotA {
		t.Fatalf("expected Inspector tab A to switch focus to Slot A, got %v", st.Compare.Focus)
	}

	// 8. Esc exits Compare and commits focused Slot A (pExt).
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if st.Compare.Active {
		t.Fatal("expected Esc to exit Compare mode")
	}
	if st.Playlist.Current() != pExt {
		t.Fatalf("expected Esc exit to keep focused external image pExt, got %q", st.Playlist.Current())
	}

	// 9. Re-enter via `C` shortcut and exit via `C` shortcut; also check single-image placeholder.
	tt.Key(0, myui.KeyC)
	tt.Frame()
	if !st.Compare.Active {
		t.Fatal("expected C shortcut to enter Compare mode")
	}
	tt.Key(0, myui.KeyC)
	tt.Frame()
	if st.Compare.Active {
		t.Fatal("expected second C shortcut to exit Compare mode")
	}

	// Single-image folder shows empty Slot B placeholder.
	soloDir := t.TempDir()
	soloImg := filepath.Join(soloDir, "only.png")
	writeTestPNG(t, soloImg, 640, 480, color.RGBA{R: 120, G: 120, B: 120, A: 255})
	if err := st.OpenPath(soloImg); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	st.EnterCompare()
	tt.Frame()
	if !tt.HasText(tr.CompareEmptyTitle) || !tt.HasText(tr.ComparePickBtn) {
		t.Fatalf("expected single-image Compare placeholder text %q and %q", tr.CompareEmptyTitle, tr.ComparePickBtn)
	}
	_ = os.Remove(soloImg)
}

func writeTestAnimGIF(t *testing.T, path string, w, h int, colors []color.RGBA) {
	t.Helper()
	g := &gif.GIF{LoopCount: 0}
	for _, c := range colors {
		pal := color.Palette{c, color.RGBA{R: 0, G: 0, B: 0, A: 255}}
		fr := image.NewPaletted(image.Rect(0, 0, w, h), pal)
		g.Image = append(g.Image, fr)
		g.Delay = append(g.Delay, 20)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := gif.EncodeAll(f, g); err != nil {
		t.Fatal(err)
	}
}

func TestDualImageCompareAnimatedPlaybackAndSplit(t *testing.T) {
	dir := t.TempDir()
	gifA := filepath.Join(dir, "01_anim_red.gif")
	gifB := filepath.Join(dir, "02_anim_blue.gif")
	writeTestAnimGIF(t, gifA, 240, 180, []color.RGBA{
		{R: 220, G: 30, B: 30, A: 255},
		{R: 200, G: 90, B: 20, A: 255},
	})
	writeTestAnimGIF(t, gifB, 240, 180, []color.RGBA{
		{R: 20, G: 60, B: 230, A: 255},
		{R: 20, G: 180, B: 220, A: 255},
	})

	host := &fakeHost{}
	st := app.NewState(host)
	st.SettingsPath = filepath.Join(t.TempDir(), "settings.json")
	st.Lang = i18n.LangZH
	st.ThemeMode = app.ThemeDark
	if !st.OpenPaths([]string{gifA, gifB}) {
		t.Fatal("OpenPaths failed")
	}
	waitReady(t, st)

	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	st.EnterCompare()
	aA := waitCompareReady(t, st, app.CompareSlotA)
	aB := waitCompareReady(t, st, app.CompareSlotB)
	if aA.AnimDecoder == nil || aB.AnimDecoder == nil {
		t.Fatalf("expected animated decoders for both compare slots, got A=%v B=%v", aA.AnimDecoder, aB.AnimDecoder)
	}

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	for range 3 {
		tt.Frame()
	}

	// Side-by-side: left pane renders vivid red GIF A, right pane renders vivid blue GIF B.
	imgSBS := tt.Image()
	pxL := pixelNRGBA(imgSBS, 320, 400)
	pxR := pixelNRGBA(imgSBS, 960, 400)
	if pxL.R < 150 || pxL.B > 80 {
		t.Fatalf("expected Side-by-Side Pane A animated GIF red pixel, got %+v", pxL)
	}
	if pxR.B < 150 || pxR.R > 80 {
		t.Fatalf("expected Side-by-Side Pane B animated GIF blue pixel, got %+v", pxR)
	}

	// Space pauses both animated players when SyncLock is ON.
	pA := aA.EnsurePlayer()
	pB := aB.EnsurePlayer()
	if !pA.Playing() || !pB.Playing() {
		t.Fatalf("expected both animated compare players initially playing: A=%v B=%v", pA.Playing(), pB.Playing())
	}
	tt.Key(0, myui.KeySpace)
	tt.Frame()
	if pA.Playing() || pB.Playing() {
		t.Fatalf("expected Space to pause both synced animated players: A=%v B=%v", pA.Playing(), pB.Playing())
	}
	// Period (.) steps frame forward on both synced animated players.
	tt.Key(0, myui.KeyPeriod)
	tt.Frame()
	posA := pA.Position()
	posB := pB.Position()
	if posA < 150*time.Millisecond || posB < 150*time.Millisecond {
		t.Fatalf("expected '.' to step both synced animated players to frame 2, got posA=%v posB=%v", posA, posB)
	}
	// Space resumes both.
	tt.Key(0, myui.KeySpace)
	tt.Frame()
	if !pA.Playing() || !pB.Playing() {
		t.Fatalf("expected second Space to resume both synced animated players: A=%v B=%v", pA.Playing(), pB.Playing())
	}
	// Seek back to frame 0 (vivid red / vivid blue) and pause for deterministic pixel checks.
	pA.Pause()
	pB.Pause()
	pA.Seek(0)
	pB.Seek(0)
	tt.Frame()

	// Hold-`\` flicker peek on focused Slot A swaps animated GIF B (blue) into Pane A.
	tt.KeyDown(myui.KeyBackslash)
	tt.Frame()
	imgFlick := tt.Image()
	pxFlick := pixelNRGBA(imgFlick, 320, 400)
	if pxFlick.B < 150 || pxFlick.R > 80 {
		t.Fatalf("expected flicker peek on Slot A to show animated GIF B (blue), got %+v", pxFlick)
	}
	tt.KeyUp(myui.KeyBackslash)
	tt.Frame()

	// Split Curtain: left of splitX renders red GIF A, right of splitX renders blue GIF B.
	tr := uiApp.tr()
	if err := tt.Click(tr.CompareSplitTip); err != nil {
		t.Fatalf("click Split layout: %v", err)
	}
	for range 3 {
		tt.Frame()
	}
	imgSplit := tt.Image()
	pxSplitL := pixelNRGBA(imgSplit, 450, 400)
	pxSplitR := pixelNRGBA(imgSplit, 830, 400)
	if pxSplitL.R < 150 || pxSplitL.B > 80 {
		t.Fatalf("expected Split Curtain left half to show animated GIF A (red), got %+v", pxSplitL)
	}
	if pxSplitR.B < 150 || pxSplitR.R > 80 {
		t.Fatalf("expected Split Curtain right half to show animated GIF B (blue), got %+v", pxSplitR)
	}

	// Flicker peek in Split Curtain shows opposite animated GIF B across the full stage.
	tt.KeyDown(myui.KeyBackslash)
	tt.Frame()
	imgSplitFlick := tt.Image()
	pxSplitFlickL := pixelNRGBA(imgSplitFlick, 450, 400)
	if pxSplitFlickL.B < 150 || pxSplitFlickL.R > 80 {
		t.Fatalf("expected Split Curtain flicker peek to show GIF B (blue) full-frame, got %+v", pxSplitFlickL)
	}
	tt.KeyUp(myui.KeyBackslash)
	tt.Frame()
}

func TestDualImageCompareBadgeAlignment(t *testing.T) {
	dir := t.TempDir()
	p0 := filepath.Join(dir, "02_mountain_wilderness.png")
	p1 := filepath.Join(dir, "03_clouds_ocean_drone.webp")
	writeTestPNG(t, p0, 800, 600, color.RGBA{R: 230, G: 230, B: 235, A: 255})
	writeTestPNG(t, p1, 800, 600, color.RGBA{R: 230, G: 230, B: 235, A: 255})

	for _, tc := range []struct {
		name string
		mode app.ThemeMode
		dark bool
	}{
		{name: "Light", mode: app.ThemeLight, dark: false},
		{name: "Dark", mode: app.ThemeDark, dark: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := app.NewState(&fakeHost{})
			st.SettingsPath = filepath.Join(t.TempDir(), "settings.json")
			st.Lang = i18n.LangZH
			st.ThemeMode = tc.mode
			st.Settings.ThemeMode = tc.mode
			if !st.OpenPaths([]string{p0, p1}) {
				t.Fatal("OpenPaths failed")
			}
			waitReady(t, st)
			uiApp := NewAppUI(st)
			t.Cleanup(func() {
				st.Cache.Clear()
				uiApp.thumbStore.Clear()
			})
			st.EnterCompare()
			waitCompareReady(t, st, app.CompareSlotA)
			waitCompareReady(t, st, app.CompareSlotB)

			tt := myui.NewTester(uiApp.View, 1280, 800)
			tt.SetDark(tc.dark)
			for range 3 {
				tt.Frame()
			}
			img := tt.Image()

			// Badge A is anchored at Left=12, Top=topBarHeight(40)+10=50, Height=24 (y in [50..73]).
			const badgeY0 = 50
			const badgeY1 = 73
			bgSample := pixelNRGBA(img, 17, 62)

			// Locate cyan focus dot x-range around Left=12+padding(8)=20..27.
			dotMinY, dotMaxY := badgeY1, badgeY0
			dotSumY, dotCnt := 0.0, 0
			for y := badgeY0 + 2; y <= badgeY1-2; y++ {
				for x := 16; x <= 32; x++ {
					px := pixelNRGBA(img, x, y)
					// Accent cyan/blue dot stands out sharply in saturation/channel difference from neutral pill fill.
					if int(px.B)-int(px.R) > 35 || int(px.G)-int(px.R) > 25 {
						if y < dotMinY {
							dotMinY = y
						}
						if y > dotMaxY {
							dotMaxY = y
						}
						dotSumY += float64(y)
						dotCnt++
					}
				}
			}
			if dotCnt == 0 {
				t.Fatalf("did not find focus dot pixels inside Badge A (%s)", tc.name)
			}
			dotCenterY := dotSumY / float64(dotCnt)

			// Locate text glyph rows (x in [33..185]) contrasting with the badge interior background.
			// Use the main glyph body (cap-to-baseline rows excluding sparse descenders like 'g' in ".png")
			// for optical dot/text alignment, while also logging the full row bounds including descenders.
			txtMinY, txtMaxY := badgeY1, badgeY0
			bodyMinY, bodyMaxY := badgeY1, badgeY0
			var rowCounts [badgeY1 - badgeY0 + 1]int
			maxRowCnt := 0
			txtCnt := 0
			for y := badgeY0 + 2; y <= badgeY1-2; y++ {
				cnt := 0
				for x := 33; x <= 185; x++ {
					px := pixelNRGBA(img, x, y)
					dist := math.Abs(float64(px.R)-float64(bgSample.R)) +
						math.Abs(float64(px.G)-float64(bgSample.G)) +
						math.Abs(float64(px.B)-float64(bgSample.B))
					if dist > 90 {
						cnt++
						txtCnt++
					}
				}
				rowCounts[y-badgeY0] = cnt
				if cnt > 0 {
					if y < txtMinY {
						txtMinY = y
					}
					if y > txtMaxY {
						txtMaxY = y
					}
					if cnt > maxRowCnt {
						maxRowCnt = cnt
					}
				}
			}
			if txtCnt == 0 {
				t.Fatalf("did not find text glyph pixels inside Badge A (%s)", tc.name)
			}
			bodyThresh := max(maxRowCnt/5, 2)
			for y := badgeY0 + 2; y <= badgeY1-2; y++ {
				if rowCounts[y-badgeY0] >= bodyThresh {
					if y < bodyMinY {
						bodyMinY = y
					}
					if y > bodyMaxY {
						bodyMaxY = y
					}
				}
			}
			txtCenterY := float64(bodyMinY+bodyMaxY) * 0.5
			pillCenterY := float64(badgeY0+badgeY1) * 0.5
			topMargin := float64(bodyMinY - badgeY0)
			botMargin := float64(badgeY1 - bodyMaxY)
			t.Logf("%s badge metrics: dot=%d..%d(%.2f) body=%d..%d(%.2f) full=%d..%d pill=%.2f counts=%v",
				tc.name, dotMinY, dotMaxY, dotCenterY, bodyMinY, bodyMaxY, txtCenterY, txtMinY, txtMaxY, pillCenterY, rowCounts)

			maxOffset := 1.0
			maxMarginDiff := 2.5
			if runtime.GOOS != "windows" {
				maxOffset = 2.0
				maxMarginDiff = 4.0
			}
			if math.Abs(dotCenterY-txtCenterY) > maxOffset {
				t.Fatalf("%s badge dot/text misaligned: dotCenterY=%.2f (rows %d..%d), bodyCenterY=%.2f (rows %d..%d, full %d..%d)",
					tc.name, dotCenterY, dotMinY, dotMaxY, txtCenterY, bodyMinY, bodyMaxY, txtMinY, txtMaxY)
			}
			if math.Abs(txtCenterY-pillCenterY) > maxOffset || math.Abs(topMargin-botMargin) > maxMarginDiff {
				t.Fatalf("%s badge text not vertically centered: bodyRows=%d..%d (top=%.1f bot=%.1f), pillCenterY=%.2f",
					tc.name, bodyMinY, bodyMaxY, topMargin, botMargin, pillCenterY)
			}
		})
	}
}

func TestDualImageCompareSurvivesBackgroundSwitchAndSDRReload(t *testing.T) {
	dir := t.TempDir()
	p0 := filepath.Join(dir, "00_red.png")
	p1 := filepath.Join(dir, "01_green.png")
	p2 := filepath.Join(dir, "02_blue.png")
	writeTestPNG(t, p0, 800, 600, color.RGBA{R: 220, G: 30, B: 30, A: 255})
	writeTestPNG(t, p1, 800, 600, color.RGBA{R: 30, G: 210, B: 30, A: 255})
	writeTestPNG(t, p2, 800, 600, color.RGBA{R: 30, G: 60, B: 230, A: 255})

	st := app.NewState(&fakeHost{})
	st.SettingsPath = filepath.Join(t.TempDir(), "settings.json")
	st.Lang = i18n.LangZH
	st.ThemeMode = app.ThemeDark
	if !st.OpenPaths([]string{p0, p1, p2}) {
		t.Fatal("OpenPaths failed")
	}
	waitReady(t, st)

	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	st.EnterCompare()
	waitCompareReady(t, st, app.CompareSlotA)
	waitCompareReady(t, st, app.CompareSlotB)

	// Focus Slot B and select p2 (distinct from Playlist.Current() == p0).
	st.SetCompareFocus(app.CompareSlotB)
	if !st.StepCompareFocused(+1) || st.Compare.SlotB.Path != p2 {
		t.Fatalf("expected Slot B stepped to p2, got %q", st.Compare.SlotB.Path)
	}
	waitCompareReady(t, st, app.CompareSlotB)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	tt.Frame()

	// Simulate switching app to background (hidden/minimized).
	tt.SetWindowHidden(true)
	tt.Frame()

	sA, aA, _ := st.CompareAsset(app.CompareSlotA)
	sB, aB, _ := st.CompareAsset(app.CompareSlotB)
	if sA != cache.StateReady || aA == nil {
		t.Fatalf("expected Slot A (%q) preserved across SetWindowHidden(true), got state=%v asset=%v", p0, sA, aA)
	}
	if sB != cache.StateReady || aB == nil {
		t.Fatalf("expected Slot B (%q) preserved across SetWindowHidden(true), got state=%v asset=%v", p2, sB, aB)
	}

	// Simulate returning app to foreground.
	tt.SetWindowHidden(false)
	tt.Frame()
	img := tt.Image()
	pxL := pixelNRGBA(img, 320, 400)
	pxR := pixelNRGBA(img, 960, 400)
	if pxL.R < 150 || pxL.B > 80 {
		t.Fatalf("expected Slot A red image visible after foreground return, got %+v", pxL)
	}
	if pxR.B < 150 || pxR.R > 80 {
		t.Fatalf("expected Slot B blue image visible after foreground return, got %+v", pxR)
	}

	// Verify ReloadSDRCache reloads SDR compare slots instead of leaving them StateEmpty.
	st.ReloadSDRCache()
	waitCompareReady(t, st, app.CompareSlotA)
	waitCompareReady(t, st, app.CompareSlotB)

	// Single-image folder with Focus on empty Slot B + SetWindowHidden(true) must preserve Slot A.
	soloDir := t.TempDir()
	soloPath := filepath.Join(soloDir, "only_red.png")
	writeTestPNG(t, soloPath, 640, 480, color.RGBA{R: 220, G: 30, B: 30, A: 255})
	if err := st.OpenPath(soloPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	st.EnterCompare()
	waitCompareReady(t, st, app.CompareSlotA)
	st.SetCompareFocus(app.CompareSlotB)
	tt.SetWindowHidden(true)
	tt.Frame()
	sSolo, aSolo, _ := st.CompareAsset(app.CompareSlotA)
	if sSolo != cache.StateReady || aSolo == nil {
		t.Fatalf("expected solo Slot A preserved when focusing empty Slot B on hide, got state=%v asset=%v", sSolo, aSolo)
	}
	tt.SetWindowHidden(false)
	tt.Frame()
}
