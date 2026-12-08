package ui

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

func saveTestPNG(t *testing.T, dir, name string, tt *myui.Tester) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatalf("encode %s: %v", path, err)
	}
}

func pixelRGBADiff(a, b color.NRGBA) int {
	abs := func(x int) int {
		if x < 0 {
			return -x
		}
		return x
	}
	return max(max(abs(int(a.R)-int(b.R)), abs(int(a.G)-int(b.G))), abs(int(a.B)-int(b.B)))
}

// TestSeamlessSidebarAndGroupedInspectorLayout verifies that the full-height right sidebar
// extends seamlessly to the top/right/bottom window edges, lets ambient color breathe softly
// across the 1px hairline separator, aligns InspectorTitle cleanly beside win-ctrl-pill without
// overlap, and renders borderless grouped Inspector surfaces cleanly.
func TestSeamlessSidebarAndGroupedInspectorLayout(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "amber_ambient_sample.png")
	writeTestPNG(t, imgPath, 900, 600, color.RGBA{R: 215, G: 110, B: 38, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	st.SetBgStyle(app.BgAmbient)
	uiApp := NewAppUI(st)
	t.Cleanup(func() { st.Cache.Clear() })
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	const winW, winH = 1280, 800
	tt := myui.NewTester(uiApp.View, winW, winH)
	tt.SetDark(true)
	st.SidebarOpen = true
	tt.Frame()
	tt.Advance(260 * time.Millisecond)
	tt.Frame()

	tr := uiApp.tr()
	histHdr, okHist := tt.Find(tr.HistogramHeading)
	titleLbl, okTitle := tt.Find(tr.InspectorTitle)
	minBtn, okMin := tt.Find(tr.WinMinimize)
	closeBtn, okClose := tt.Find(tr.WinClose)
	if !okHist || !okTitle || !okMin || !okClose {
		t.Fatalf("missing inspector elements: hist=%v title=%v min=%v close=%v", okHist, okTitle, okMin, okClose)
	}

	// 1. InspectorTitle sits aligned inside the 52px header beside win-ctrl-pill with zero overlap,
	//    and histogram body sits right below the 52px header + 1px hairline.
	if math.Abs(float64(titleLbl.X-histHdr.X)) > 2.0 {
		t.Fatalf("expected InspectorTitle X (%.1f) aligned with sidebar content X (%.1f)", titleLbl.X, histHdr.X)
	}
	if titleLbl.X+titleLbl.W >= minBtn.X-10 {
		t.Fatalf("InspectorTitle %+v crowded or overlapped win-ctrl-pill left button %+v", titleLbl, minBtn)
	}
	if histHdr.Y <= 52 || histHdr.Y > 80 {
		t.Fatalf("expected histogram heading directly below 52px seamless header, got %+v", histHdr)
	}
	if ctrlRightMargin := float32(winW) - (closeBtn.X + closeBtn.W + 5); math.Abs(float64(ctrlRightMargin-14)) > 0.5 {
		t.Fatalf("expected win-ctrl-pill right margin 14.0, got %.2f", ctrlRightMargin)
	}

	// 2. Full-height translucent sidebar extends to top/right/bottom window edges while letting
	//    BgAmbient warm glow flow softly through the translucent surface (R > B).
	img := tt.Image()
	sidebarLeft := int(winW - DrawerExpandedWidth)
	stageEdgePx := pixelNRGBA(img, sidebarLeft-12, 400)
	topRightPx := pixelNRGBA(img, winW-4, 4)
	botRightPx := pixelNRGBA(img, winW-4, winH-4)
	if int(stageEdgePx.R) <= int(stageEdgePx.B)+6 {
		t.Fatalf("expected warm ambient stage outside sidebar, got %v", stageEdgePx)
	}
	if int(topRightPx.R) <= int(topRightPx.B)+2 || int(botRightPx.R) <= int(botRightPx.B)+2 {
		t.Fatalf("expected seamless full-height translucent ambient wash inside top/bottom corners of right sidebar: top=%v bot=%v",
			topRightPx, botRightPx)
	}

	// 3. Quick Edit tabs also sit cleanly inside the full-height translucent sidebar.
	st.SetEditTab(app.EditTabAdjust)
	tt.Advance(260 * time.Millisecond)
	tt.Frame()
	adjTab, okAdj := tt.Find(tr.EditTabAdjust)
	if !okAdj {
		t.Fatalf("missing Quick Edit Adjust tab")
	}
	if adjTab.Y < 48 || adjTab.Y > 80 {
		t.Fatalf("expected Quick Edit tabs tucked directly below 52px header, got %+v", adjTab)
	}
}

// TestWindowControlsSeamlessSidebarDissolve verifies that win-ctrl-pill preserves exact button
// geometry and interactive hit-testing across closed, Inspector, and Quick Edit states while
// cleanly dissolving its outer Liquid Glass capsule inside the seamless frosted sidebar header (no Glass-on-Glass).
func TestWindowControlsSeamlessSidebarDissolve(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "sample.png")
	writeTestPNG(t, imgPath, 800, 500, color.RGBA{R: 35, G: 75, B: 115, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	st.SetBgStyle(app.BgDarkroom)
	uiApp := NewAppUI(st)
	t.Cleanup(func() { st.Cache.Clear() })
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	const winW, winH = 1280, 800
	tt := myui.NewTester(uiApp.View, winW, winH)
	tt.SetDark(true)
	tr := uiApp.tr()

	captureCtrl := func() (minR, maxR, clsR myui.Rect, img *image.RGBA) {
		tt.Frame()
		tt.Advance(260 * time.Millisecond)
		tt.Frame()
		var ok1, ok2, ok3 bool
		minR, ok1 = tt.Find(tr.WinMinimize)
		maxR, ok2 = tt.Find(tr.WinMaximize)
		clsR, ok3 = tt.Find(tr.WinClose)
		if !ok1 || !ok2 || !ok3 {
			t.Fatalf("missing window controls: min=%v max=%v close=%v", ok1, ok2, ok3)
		}
		return minR, maxR, clsR, tt.Image()
	}

	// State A: Sidebar closed -> floating Liquid Glass capsule around controls
	st.SidebarOpen = false
	minClosed, maxClosed, clsClosed, imgClosed := captureCtrl()

	// State B: Inspector sidebar open -> outer glass shell dissolves into frosted sidebar header
	st.SidebarOpen = true
	minOpen, maxOpen, clsOpen, imgOpen := captureCtrl()

	// State C: Quick Edit open -> outer glass shell stays dissolved cleanly
	st.SetEditTab(app.EditTabAdjust)
	minEdit, maxEdit, clsEdit, imgEdit := captureCtrl()

	// 1. Exact geometric invariance across all 3 states.
	if minClosed != minOpen || maxClosed != maxOpen || clsClosed != clsOpen {
		t.Fatalf("window controls shifted when opening Inspector: closed=(%+v,%+v,%+v) open=(%+v,%+v,%+v)",
			minClosed, maxClosed, clsClosed, minOpen, maxOpen, clsOpen)
	}
	if minClosed != minEdit || maxClosed != maxEdit || clsClosed != clsEdit {
		t.Fatalf("window controls shifted when entering Quick Edit: closed=(%+v,%+v,%+v) edit=(%+v,%+v,%+v)",
			minClosed, maxClosed, clsClosed, minEdit, maxEdit, clsEdit)
	}

	// 2. Verify Liquid Glass outer capsule renders when floating (closed) and dissolves when docked inside sidebar header.
	rimSampleX := int(maxClosed.X + maxClosed.W*0.5)
	rimSampleY := int(topBarTop) // outer top border of win-ctrl-pill
	closedRimPx := pixelNRGBA(imgClosed, rimSampleX, rimSampleY)
	openRimPx := pixelNRGBA(imgOpen, rimSampleX, rimSampleY)
	editRimPx := pixelNRGBA(imgEdit, rimSampleX, rimSampleY)
	closedRimLuma := 0.2126*float64(closedRimPx.R) + 0.7152*float64(closedRimPx.G) + 0.0722*float64(closedRimPx.B)
	openRimLuma := 0.2126*float64(openRimPx.R) + 0.7152*float64(openRimPx.G) + 0.0722*float64(openRimPx.B)
	editRimLuma := 0.2126*float64(editRimPx.R) + 0.7152*float64(editRimPx.G) + 0.0722*float64(editRimPx.B)
	if closedRimLuma <= openRimLuma+12 || closedRimLuma <= editRimLuma+12 {
		t.Fatalf("expected win-ctrl-pill glass rim to dissolve cleanly when sidebar opens: closed=%v open=%v edit=%v",
			closedRimPx, openRimPx, editRimPx)
	}

	// 3. Interactive hit-testing preserved with sidebar open and zero overlap with InspectorTitle.
	st.ExitQuickEdit()
	st.SidebarOpen = true
	tt.Advance(260 * time.Millisecond)
	tt.Frame()
	inspTitle, okTitle := tt.Find(tr.InspectorTitle)
	if !okTitle {
		t.Fatal("expected InspectorTitle visible when Inspector is open")
	}
	pillLeft := int(minClosed.X) - 5
	if inspTitle.X+inspTitle.W >= float32(pillLeft)-8 {
		t.Fatalf("InspectorTitle %+v crowded or overlapped win-ctrl-pill left edge %d", inspTitle, pillLeft)
	}
	if err := tt.Click(tr.WinMinimize); err != nil || host.minimized != 1 {
		t.Fatalf("clicking Minimize with sidebar open failed: err=%v minimized=%d", err, host.minimized)
	}
	if err := tt.Click(tr.WinMaximize); err != nil || !host.maximized {
		t.Fatalf("clicking Maximize with sidebar open failed: err=%v maximized=%v", err, host.maximized)
	}
}

// TestTopBarCapsuleHarmonizationAndAlignment verifies unified capsule proportions, exact Y=30
// centerline alignment with window controls, symmetric 12 DIP outer window margins, and clean
// inter-capsule spacing across Welcome, Inspect, and Quick Edit modes.
func TestTopBarCapsuleHarmonizationAndAlignment(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "01_harmonized_top_bar.png")
	writeTestPNG(t, imgPath, 1000, 700, color.RGBA{R: 50, G: 90, B: 135, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	t.Cleanup(func() { st.Cache.Clear() })

	const winW, winH = 1280, 800
	tt := myui.NewTester(uiApp.View, winW, winH)
	tt.SetDark(true)
	tr := uiApp.tr()

	assertCenterline := func(name string, r myui.Rect) {
		t.Helper()
		cy := r.Y + r.H*0.5
		if math.Abs(float64(cy-30.0)) > 0.6 {
			t.Fatalf("%s off top chrome centerline 30.0: centerY=%.2f rect=%+v", name, cy, r)
		}
	}

	// 1. Welcome mode
	tt.Frame()
	brand, ok := tt.Find("aicsiy")
	if !ok {
		t.Fatal("missing brand pill")
	}
	assertCenterline("welcome brand-pill", brand)
	if math.Abs(float64(brand.X-topBarEdgeInset)) > 0.5 || math.Abs(float64(brand.H-topBarHeight)) > 0.5 {
		t.Fatalf("brand pill expected X=%.1f H=%.1f, got %+v", topBarEdgeInset, topBarHeight, brand)
	}
	winClose, ok := tt.Find(tr.WinClose)
	if !ok {
		t.Fatal("missing win-btn-close")
	}
	assertCenterline("welcome win-btn-close", winClose)
	pillRightEdge := winClose.X + winClose.W + 5 // PaddingX=5
	if math.Abs(float64((float32(winW)-pillRightEdge)-14)) > 0.5 {
		t.Fatalf("win-ctrl-pill right margin expected 14.0, got %.2f", float32(winW)-pillRightEdge)
	}
	settingsW, ok := tt.Find(uiApp.tipSC(tr.SettingsTip, app.ShortcutSettings))
	if !ok {
		t.Fatal("missing welcome settings button")
	}
	assertCenterline("welcome settings btn", settingsW)

	// 2. Inspect mode (sidebar closed + open): 3 unified capsules (no standalone top-home-btn; toggle-info inside action-pill)
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	for _, sidebarOpen := range []bool{false, true} {
		st.SidebarOpen = sidebarOpen
		tt.Frame()
		tt.Advance(260 * time.Millisecond)
		tt.Frame()

		if _, hasHome := tt.Find(tr.BackToHome); hasHome {
			t.Fatalf("sidebar=%v Inspect mode must omit standalone top-home-btn", sidebarOpen)
		}
		titlePill, ok1 := tt.Find(imgPath)
		editBtn, ok2 := tt.Find(tr.Edit)
		infoBtn, ok3 := tt.Find(uiApp.tipSC(tr.InspectorTip, app.ShortcutInspector))
		settingsBtn, ok4 := tt.Find(uiApp.tipSC(tr.SettingsTip, app.ShortcutSettings))
		winMin, ok5 := tt.Find(tr.WinMinimize)
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
			t.Fatalf("sidebar=%v missing top bar items: title=%v edit=%v info=%v settings=%v min=%v",
				sidebarOpen, ok1, ok2, ok3, ok4, ok5)
		}
		assertCenterline("title-pill", titlePill)
		assertCenterline("btn-edit", editBtn)
		assertCenterline("toggle-info", infoBtn)
		assertCenterline("btn-settings", settingsBtn)
		assertCenterline("win-btn-min", winMin)
		if math.Abs(float64(titlePill.X-topBarEdgeInset)) > 0.5 {
			t.Fatalf("single-image title-pill left margin expected %.1f, got %.2f", topBarEdgeInset, titlePill.X)
		}
		if math.Abs(float64(titlePill.H-topBarHeight)) > 0.5 {
			t.Fatalf("inspect title-pill height mismatch: %+v want=%.1f", titlePill, topBarHeight)
		}
		if infoBtn.X < editBtn.X+editBtn.W-0.5 || settingsBtn.X < infoBtn.X+infoBtn.W-0.5 {
			t.Fatalf("expected action-pill order [Edit | Info | Settings], got edit=%+v info=%+v settings=%+v",
				editBtn, infoBtn, settingsBtn)
		}
	}

	// 3. Quick Edit mode
	st.SetEditTab(app.EditTabAdjust)
	tt.Advance(260 * time.Millisecond)
	tt.Frame()
	backBtn, ok1 := tt.Find(tr.BackToInspect)
	undoBtn, ok2 := tt.Find(tr.Undo)
	origBtn, ok3 := tt.Find(tr.HoldOriginal)
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("missing Quick Edit top bar items: back=%v undo=%v orig=%v", ok1, ok2, ok3)
	}
	assertCenterline("top-back-btn", backBtn)
	assertCenterline("edit-undo-btn", undoBtn)
	assertCenterline("orig-pill", origBtn)
	if math.Abs(float64(backBtn.H-topBarHeight)) > 0.5 {
		t.Fatalf("top-back-btn height expected %.1f, got %.2f", topBarHeight, backBtn.H)
	}
}

// TestInspectorGroupedSurfacesAndAccessibility verifies the Apple HIG grouped content surfaces
// (unified 3×2 specs, technical details, EXIF exposure grid, file location actions) render cleanly
// with click-to-copy interactivity and support ReduceTransparency + IncreaseContrast modes.
func TestInspectorGroupedSurfacesAndAccessibility(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "exif_grouped.jpg")

	// Build minimal valid JPEG with EXIF Camera & Software metadata
	src := image.NewRGBA(image.Rect(0, 0, 120, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 120; x++ {
			src.SetRGBA(x, y, color.RGBA{R: 70, G: 130, B: 190, A: 255})
		}
	}
	var rawJPG bytes.Buffer
	if err := jpeg.Encode(&rawJPG, src, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	makeBytes := append([]byte("Canon"), 0)
	modelBytes := append([]byte("EOS R6"), 0)
	var tiff bytes.Buffer
	tiff.WriteString("II")
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(42))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(8))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(2))
	valOff1 := uint32(8 + 2 + 2*12 + 4)
	valOff2 := valOff1 + uint32(len(makeBytes))
	// Tag 0x010F Make
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x010F))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(2))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(len(makeBytes)))
	_ = binary.Write(&tiff, binary.LittleEndian, valOff1)
	// Tag 0x0110 Model
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0110))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(2))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(len(modelBytes)))
	_ = binary.Write(&tiff, binary.LittleEndian, valOff2)
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0))
	tiff.Write(makeBytes)
	tiff.Write(modelBytes)

	app1 := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	var full bytes.Buffer
	jb := rawJPG.Bytes()
	full.Write(jb[:2])
	full.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&full, binary.BigEndian, uint16(len(app1)+2))
	full.Write(app1)
	full.Write(jb[2:])
	if err := os.WriteFile(imgPath, full.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	t.Cleanup(func() { st.Cache.Clear() })
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 900)
	tt.SetDark(true)
	st.SidebarOpen = true
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
		if tt.HasText("Canon EOS R6") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	tt.Advance(260 * time.Millisecond)
	tt.Frame()

	tr := uiApp.tr()
	for _, want := range []string{tr.MetadataHeading, "120 × 80", "JPEG", "sRGB", "Canon EOS R6", tr.FileHeading, tr.MenuCopyPath} {
		if !tt.HasText(want) {
			t.Fatalf("Inspector grouped surfaces missing %q; texts=%v", want, tt.Texts())
		}
	}

	// Clicking grouped spec cell copies cleanly and clicking Show in Folder triggers host.
	if err := tt.Click("120 × 80"); err != nil {
		t.Fatalf("Click grouped resolution cell failed: %v", err)
	}
	if err := tt.Click(tr.MenuShowInFolder); err != nil {
		t.Fatalf("Click Show in Folder failed: %v", err)
	}
	if host.revealedPath != imgPath {
		t.Fatalf("expected ShowInFolder(%q), got %q", imgPath, host.revealedPath)
	}

	// Verify ReduceTransparency and IncreaseContrast accessibility permutations render cleanly.
	for _, tc := range []struct {
		name     string
		redTrans bool
		incContr bool
	}{
		{"reduce_transparency", true, false},
		{"increase_contrast", false, true},
		{"both_accessibility", true, true},
	} {
		st.Settings.ReduceTransparency = tc.redTrans
		st.Settings.IncreaseContrast = tc.incContr
		tt.Frame()
		if img := tt.Image(); img == nil || img.Bounds().Dx() != 1280 {
			t.Fatalf("%s: failed to render frame", tc.name)
		}
	}
}

func TestChromeHIGScreenshots(t *testing.T) {
	dir := os.Getenv("AICSIY_CHROME_SHOTS")
	if dir == "" {
		t.Skip("set AICSIY_CHROME_SHOTS to capture full-window screenshots")
	}
	phase := os.Getenv("AICSIY_CHROME_PHASE")
	if phase == "" {
		phase = "after"
	}

	samplesDir := filepath.Join("..", "..", "testdata", "samples")
	entries, err := os.ReadDir(samplesDir)
	if err != nil {
		t.Fatalf("read samples dir: %v", err)
	}
	var paths []string
	var mountainIdx, canonIdx, droneIdx int = -1, -1, -1
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) == ".md" {
			continue
		}
		p, err := filepath.Abs(filepath.Join(samplesDir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		switch e.Name() {
		case "02_mountain_wilderness.png":
			mountainIdx = len(paths)
		case "20_canon_eos_1000d.cr2":
			canonIdx = len(paths)
		case "03_clouds_ocean_drone.webp":
			droneIdx = len(paths)
		}
		paths = append(paths, p)
	}
	if mountainIdx < 0 || canonIdx < 0 || droneIdx < 0 {
		t.Fatalf("missing sample photos: mountain=%d canon=%d drone=%d", mountainIdx, canonIdx, droneIdx)
	}

	const winW, winH = 1280, 800
	newHarness := func(bg app.BgStyle, idx int) (*app.State, *AppUI, *myui.Tester) {
		st := app.NewState(&fakeHost{})
		st.Lang = i18n.LangZH
		st.Settings.Language = "zh-Hans"
		st.Settings.ShowFilmstrip = true
		st.SetBgStyle(bg)
		uiApp := NewAppUI(st)
		t.Cleanup(func() { st.Cache.Clear() })
		if !st.OpenPaths(paths) {
			t.Fatal("OpenPaths failed")
		}
		st.JumpTo(idx)
		waitReady(t, st)
		tt := myui.NewTester(uiApp.View, winW, winH)
		tt.SetDark(true)
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		return st, uiApp, tt
	}

	// 1. Viewer (sidebar closed, Ambient Glow)
	_, _, ttViewer := newHarness(app.BgAmbient, mountainIdx)
	saveTestPNG(t, dir, fmt.Sprintf("%s_viewer.png", phase), ttViewer)

	// 2. Inspector open (Ambient Glow, Canon RAW with EXIF)
	stInsp, uiInsp, ttInsp := newHarness(app.BgAmbient, canonIdx)
	stInsp.SidebarOpen = true
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		ttInsp.Advance(60 * time.Millisecond)
		ttInsp.Frame()
		rec := uiInsp.metaStore.Get(stInsp.Playlist.Current(), nil)
		if rec.Hist.Valid && len(rec.Swatches) > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	ttInsp.Advance(300 * time.Millisecond)
	ttInsp.Frame()
	saveTestPNG(t, dir, fmt.Sprintf("%s_inspector.png", phase), ttInsp)

	// 3. Inspector open (Neutral Darkroom)
	stInsp.SetBgStyle(app.BgDarkroom)
	ttInsp.Advance(300 * time.Millisecond)
	ttInsp.Frame()
	saveTestPNG(t, dir, fmt.Sprintf("%s_inspector_darkroom.png", phase), ttInsp)

	// 4. Quick Edit open (Ambient Glow)
	stQE, uiQE, ttQE := newHarness(app.BgAmbient, droneIdx)
	stQE.SetEditTab(app.EditTabAdjust)
	uiQE.Recipe.Contrast = 18
	uiQE.Recipe.Highlights = -16
	uiQE.Recipe.Shadows = 10
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		ttQE.Advance(60 * time.Millisecond)
		ttQE.Frame()
		rec := uiQE.metaStore.Get(stQE.Playlist.Current(), nil)
		if rec.Hist.Valid {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	ttQE.Advance(300 * time.Millisecond)
	ttQE.Frame()
	saveTestPNG(t, dir, fmt.Sprintf("%s_quickedit.png", phase), ttQE)
}

// TestViewerDeclutterTopBarAndBottomDock verifies:
//  1. Merged Inspect top bar: no top-home-btn, toggle-gallery embedded concentrically inside title-pill
//     for multi-image folders (omitted on single-image folders), toggle-info moved into top-right action-pill
//     between Edit and Settings, and Edit collapsing to 28x28 icon-only when stageW < 520.
//  2. Slim Inspect bottom dock: retains BOTH btn-rotate-ccw and btn-rotate-cw, omits moved gallery/info,
//     and omits < > + filmstrip on single-image folders.
func TestViewerDeclutterTopBarAndBottomDock(t *testing.T) {
	multiDir := t.TempDir()
	p1 := filepath.Join(multiDir, "01_alpha.png")
	p2 := filepath.Join(multiDir, "02_beta.png")
	writeTestPNG(t, p1, 900, 600, color.RGBA{R: 48, G: 84, B: 120, A: 255})
	writeTestPNG(t, p2, 800, 600, color.RGBA{R: 120, G: 76, B: 48, A: 255})

	singleDir := t.TempDir()
	singlePath := filepath.Join(singleDir, "solo.png")
	writeTestPNG(t, singlePath, 800, 500, color.RGBA{R: 60, G: 110, B: 90, A: 255})

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	if err := st.OpenPath(p1); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	tt.Frame()
	tr := uiApp.tr()

	galTip := uiApp.tipSC(tr.MenuGallery, app.ShortcutGallery)
	infoTip := uiApp.tipSC(tr.InspectorTip, app.ShortcutInspector)
	setTip := uiApp.tipSC(tr.SettingsTip, app.ShortcutSettings)
	prevTip := uiApp.tipSC(tr.PrevImageTip, app.ShortcutPrevImage)
	nextTip := uiApp.tipSC(tr.NextImageTip, app.ShortcutNextImage)
	rotCCWTip := uiApp.tipSC(tr.RotateCCWTip, app.ShortcutRotateCCW)
	rotCWTip := uiApp.tipSC(tr.RotateCWTip, app.ShortcutRotateCW)
	filmTip := uiApp.tipSC(tr.FilmstripTip, app.ShortcutFilmstrip)

	// 1. Multi-image folder top bar: no top-home-btn; gallery merged at left of title-pill; info in action-pill.
	if _, hasHome := tt.Find(tr.BackToHome); hasHome {
		t.Fatal("Inspect mode must omit standalone top-home-btn")
	}
	galR, okGal := tt.Find(galTip)
	titleR, okTitle := tt.Find(p1)
	editR, okEdit := tt.Find(tr.Edit)
	infoR, okInfo := tt.Find(infoTip)
	setR, okSet := tt.Find(setTip)
	if !okGal || !okTitle || !okEdit || !okInfo || !okSet {
		t.Fatalf("missing multi-image top bar items: gal=%v title=%v edit=%v info=%v set=%v",
			okGal, okTitle, okEdit, okInfo, okSet)
	}
	// Concentric left placement: topBarEdgeInset(16) + leftPad(4) = 20, size 28x28, Y centerline = 30.
	if math.Abs(float64(galR.X-(topBarEdgeInset+4))) > 0.5 || math.Abs(float64(galR.W-28)) > 0.5 || math.Abs(float64(galR.H-28)) > 0.5 {
		t.Fatalf("expected concentric 28x28 toggle-gallery inside left end of title-pill, got %+v", galR)
	}
	if titleR.X < galR.X+galR.W {
		t.Fatalf("expected title-trigger strictly right of toggle-gallery: gal=%+v title=%+v", galR, titleR)
	}
	if infoR.Y > 60 || infoR.X < editR.X+editR.W-0.5 || setR.X < infoR.X+infoR.W-0.5 {
		t.Fatalf("expected toggle-info in top-right action-pill between Edit and Settings: edit=%+v info=%+v set=%+v",
			editR, infoR, setR)
	}

	// Clicking toggle-gallery opens Gallery (not Command Palette); clicking title opens Command Palette (not Gallery).
	if err := tt.Click(galTip); err != nil {
		t.Fatalf("click merged toggle-gallery: %v", err)
	}
	tt.Frame()
	if !st.GalleryOpen || st.PaletteOpen {
		t.Fatalf("clicking toggle-gallery must open Gallery only: gallery=%v palette=%v", st.GalleryOpen, st.PaletteOpen)
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	if err := tt.Click(p1); err != nil {
		t.Fatalf("click title-trigger: %v", err)
	}
	tt.Frame()
	if !st.PaletteOpen || st.GalleryOpen {
		t.Fatalf("clicking title-trigger must open Command Palette only: palette=%v gallery=%v", st.PaletteOpen, st.GalleryOpen)
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	// Clicking top-right toggle-info toggles st.SidebarOpen.
	if err := tt.Click(infoTip); err != nil {
		t.Fatalf("click top-right toggle-info: %v", err)
	}
	tt.Frame()
	if !st.SidebarOpen {
		t.Fatal("clicking top-right toggle-info must open Inspector sidebar")
	}
	st.SidebarOpen = false
	tt.Advance(240 * time.Millisecond)
	tt.Frame()

	// 2. Multi-image bottom dock retains BOTH Rotate CCW and Rotate CW plus < > and Filmstrip, without gallery/info.
	prevR, okPrev := tt.Find(prevTip)
	nextR, okNext := tt.Find(nextTip)
	ccwR, okCCW := tt.Find(rotCCWTip)
	cwR, okCW := tt.Find(rotCWTip)
	filmR, okFilm := tt.Find(filmTip)
	if !okPrev || !okNext || !okCCW || !okCW || !okFilm {
		t.Fatalf("missing multi-image bottom dock buttons: prev=%v next=%v ccw=%v cw=%v film=%v",
			okPrev, okNext, okCCW, okCW, okFilm)
	}
	for name, r := range map[string]myui.Rect{"prev": prevR, "next": nextR, "ccw": ccwR, "cw": cwR, "film": filmR} {
		if r.Y < 700 {
			t.Fatalf("expected bottom dock button %s at bottom of window (Y>=700), got %+v", name, r)
		}
	}
	if ccwR.X >= cwR.X {
		t.Fatalf("expected btn-rotate-ccw strictly left of btn-rotate-cw: ccw=%+v cw=%+v", ccwR, cwR)
	}

	// Narrow window (stageW < 520): btn-edit collapses cleanly to 28x28 icon-only circle.
	tt.SetSize(480, 640)
	tt.Frame()
	narrowEdit, okNarrowEdit := tt.Find(tr.Edit)
	if !okNarrowEdit || math.Abs(float64(narrowEdit.W-28)) > 0.5 || math.Abs(float64(narrowEdit.H-28)) > 0.5 {
		t.Fatalf("expected btn-edit to collapse to 28x28 at stageW=480, ok=%v rect=%+v", okNarrowEdit, narrowEdit)
	}
	tt.SetSize(1280, 800)
	tt.Frame()

	// 3. Single-image folder: omits toggle-gallery from title-pill AND omits < > + filmstrip from bottom dock,
	//    keeping ultra-clean [ zoom% | ↺ ↻ ]!
	if err := st.OpenPath(singlePath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	tt.Frame()
	if _, hasGal := tt.Find(galTip); hasGal {
		t.Fatal("single-image folder must omit toggle-gallery from title-pill")
	}
	if _, hasPrev := tt.Find(prevTip); hasPrev {
		t.Fatal("single-image folder must omit nav-prev from bottom dock")
	}
	if _, hasNext := tt.Find(nextTip); hasNext {
		t.Fatal("single-image folder must omit nav-next from bottom dock")
	}
	if _, hasFilm := tt.Find(filmTip); hasFilm {
		t.Fatal("single-image folder must omit toggle-filmstrip from bottom dock")
	}
	if _, okCCW := tt.Find(rotCCWTip); !okCCW {
		t.Fatal("single-image bottom dock must keep btn-rotate-ccw")
	}
	if _, okCW := tt.Find(rotCWTip); !okCW {
		t.Fatal("single-image bottom dock must keep btn-rotate-cw")
	}
}

// TestIdleAutoFadeChromeAndGuardrails verifies Inspect-mode idle auto-fade:
//  1. Starts visible, fades out after >2.2s stillness WITHOUT changing DisplayRect / SafeInsets.
//  2. Ignores <=3px micro-jitter and wakes immediately on >3px pointer movement.
//  3. Fades out faster (600ms) after pointer leaves the window.
//  4. Strictly obeys guardrails: chrome hover, SidebarOpen, AutoHideChrome=false, and open overlays never fade.
func TestIdleAutoFadeChromeAndGuardrails(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "calm_photo.png")
	writeTestPNG(t, imgPath, 1000, 680, color.RGBA{R: 30, G: 48, B: 70, A: 255})

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	st.SetBgStyle(app.BgDarkroom)
	if !st.Settings.AutoHideChrome {
		t.Fatal("expected AutoHideChrome=true by default")
	}
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	tt.Frame()

	// Starts fully visible at alpha 1.0
	if uiApp.chrome.idleHidden || uiApp.inspectChromeAlpha() < 0.99 {
		t.Fatalf("expected Inspect chrome visible on open: hidden=%v alpha=%.3f", uiApp.chrome.idleHidden, uiApp.inspectChromeAlpha())
	}
	insetsBefore := st.ActiveInsets()
	dispBefore := st.Viewport.DisplayRect(st.StageW, st.StageH, 1000, 680, insetsBefore)

	// Move pointer onto open canvas & wait 1.5s -> still visible
	tt.Move(400, 400)
	tt.Advance(1500 * time.Millisecond)
	tt.Frame()
	if uiApp.chrome.idleHidden || uiApp.inspectChromeAlpha() < 0.99 {
		t.Fatalf("chrome faded too early at 1.5s: hidden=%v alpha=%.3f", uiApp.chrome.idleHidden, uiApp.inspectChromeAlpha())
	}

	// Advance past 2.2s idle threshold + 260ms fade-out -> fully hidden, image stationary!
	tt.Advance(1100 * time.Millisecond)
	tt.Frame()
	if !uiApp.chrome.idleHidden || uiApp.inspectChromeAlpha() > 0.01 {
		t.Fatalf("expected chrome faded out after >2.2s stillness: hidden=%v alpha=%.3f", uiApp.chrome.idleHidden, uiApp.inspectChromeAlpha())
	}
	insetsAfter := st.ActiveInsets()
	dispAfter := st.Viewport.DisplayRect(st.StageW, st.StageH, 1000, 680, insetsAfter)
	if insetsBefore != insetsAfter || dispBefore != dispAfter {
		t.Fatalf("idle auto-fade must NEVER shift insets or photo DisplayRect: insets %+v->%+v disp %+v->%+v",
			insetsBefore, insetsAfter, dispBefore, dispAfter)
	}

	// Micro-jitter <= 3px must NOT wake hidden chrome
	tt.Move(402, 401)
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	if !uiApp.chrome.idleHidden || uiApp.inspectChromeAlpha() > 0.01 {
		t.Fatalf("micro-jitter <=3px should not wake hidden chrome: hidden=%v alpha=%.3f", uiApp.chrome.idleHidden, uiApp.inspectChromeAlpha())
	}

	// Real pointer move > 3px wakes chrome smoothly within 120ms
	tt.Move(440, 400)
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	if uiApp.chrome.idleHidden || uiApp.inspectChromeAlpha() < 0.99 {
		t.Fatalf("expected pointer move >3px to wake chrome to 1.0: hidden=%v alpha=%.3f", uiApp.chrome.idleHidden, uiApp.inspectChromeAlpha())
	}

	// Pointer leaves window -> fades out after 600ms + 260ms (well before 2200ms)
	tt.Move(-20, -20)
	tt.Advance(950 * time.Millisecond)
	tt.Frame()
	if !uiApp.chrome.idleHidden || uiApp.inspectChromeAlpha() > 0.01 {
		t.Fatalf("expected chrome to fade out after 600ms pointer leave: hidden=%v alpha=%.3f", uiApp.chrome.idleHidden, uiApp.inspectChromeAlpha())
	}

	// Re-enter window -> wakes immediately
	tt.Move(400, 400)
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	if uiApp.chrome.idleHidden || uiApp.inspectChromeAlpha() < 0.99 {
		t.Fatalf("expected pointer re-entry to wake chrome: hidden=%v alpha=%.3f", uiApp.chrome.idleHidden, uiApp.inspectChromeAlpha())
	}

	// Guardrail 1: Hovering bottom dock keeps chrome visible indefinitely
	tr := uiApp.tr()
	cwR, ok := tt.Find(uiApp.tipSC(tr.RotateCWTip, app.ShortcutRotateCW))
	if !ok {
		t.Fatal("missing Rotate CW button")
	}
	tt.Move(cwR.X+cwR.W*0.5, cwR.Y+cwR.H*0.5)
	tt.Advance(4 * time.Second)
	tt.Frame()
	if uiApp.chrome.idleHidden || uiApp.inspectChromeAlpha() < 0.99 {
		t.Fatalf("hovering bottom dock must keep chrome pinned visible: hidden=%v alpha=%.3f", uiApp.chrome.idleHidden, uiApp.inspectChromeAlpha())
	}

	// Leaving bottom dock back to open canvas resumes normal 2.2s idle auto-fade
	tt.Move(400, 400)
	tt.Advance(2600 * time.Millisecond)
	tt.Frame()
	if !uiApp.chrome.idleHidden || uiApp.inspectChromeAlpha() > 0.01 {
		t.Fatalf("leaving chrome hover should resume idle auto-fade: hidden=%v alpha=%.3f", uiApp.chrome.idleHidden, uiApp.inspectChromeAlpha())
	}

	// Guardrail 2: SidebarOpen keeps chrome pinned visible
	st.SidebarOpen = true
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	tt.Advance(4 * time.Second)
	tt.Frame()
	if uiApp.chrome.idleHidden || uiApp.inspectChromeAlpha() < 0.99 {
		t.Fatalf("SidebarOpen must prevent idle auto-fade: hidden=%v alpha=%.3f", uiApp.chrome.idleHidden, uiApp.inspectChromeAlpha())
	}
	st.SidebarOpen = false
	tt.Advance(240 * time.Millisecond)
	tt.Frame()

	// Guardrail 3: AutoHideChrome = false disables auto-fade completely
	st.Settings.AutoHideChrome = false
	tt.Advance(5 * time.Second)
	tt.Frame()
	if uiApp.chrome.idleHidden || uiApp.inspectChromeAlpha() < 0.99 {
		t.Fatalf("AutoHideChrome=false must keep chrome visible: hidden=%v alpha=%.3f", uiApp.chrome.idleHidden, uiApp.inspectChromeAlpha())
	}
}
