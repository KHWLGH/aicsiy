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

// TestFloatingInsetSidebarGeometryAndCanvasBreathing verifies that the right sidebar floats
// inset below the unified top chrome band with clean outer margins, rounded corners, and
// visible canvas breathing room around all outer edges.
func TestFloatingInsetSidebarGeometryAndCanvasBreathing(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "darkroom_sample.png")
	writeTestPNG(t, imgPath, 900, 600, color.RGBA{R: 42, G: 84, B: 128, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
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
	st.SidebarOpen = true
	tt.Frame()
	tt.Advance(260 * time.Millisecond)
	tt.Frame()

	tr := uiApp.tr()
	histHdr, okHist := tt.Find(tr.HistogramHeading)
	titleLbl, okTitle := tt.Find(tr.InspectorTitle)
	closeBtn, okClose := tt.Find(tr.WinClose)
	if !okHist || !okTitle || !okClose {
		t.Fatalf("missing inspector elements: hist=%v title=%v close=%v", okHist, okTitle, okClose)
	}

	// 1. Inspector body sits cleanly inside the floating card below topStripHeight (56 DIP).
	if histHdr.Y <= topStripHeight+4 {
		t.Fatalf("expected histogram heading below floating card top horizon %.1f, got %+v", topStripHeight, histHdr)
	}
	// InspectorTitle aligns horizontally with the floating card's inner content leading edge.
	if math.Abs(float64(titleLbl.X-histHdr.X)) > 2.0 {
		t.Fatalf("expected InspectorTitle X (%.1f) aligned with card content X (%.1f)", titleLbl.X, histHdr.X)
	}
	// win-ctrl-pill right edge aligns flush with floating sidebar card right inset.
	if ctrlRightMargin := float32(winW) - (closeBtn.X + closeBtn.W + 5); math.Abs(float64(ctrlRightMargin-drawerCardRightInset)) > 0.5 {
		t.Fatalf("expected win-ctrl-pill right margin %.1f to align flush with sidebar right inset %.1f", ctrlRightMargin, drawerCardRightInset)
	}

	// 2. Render full frame and verify outer margins breathe with the Darkroom canvas rather than a flush slab.
	img := tt.Image()
	bgRef := pixelNRGBA(img, 4, 400) // Pure outer darkroom canvas at far-left edge

	// Right outer margin (x = winW - 3), bottom outer margin (y = winH - 3), and top breathing gutter
	// between win-ctrl-pill (bottom = 47) and floating card top (56) must remain open backdrop (not slab!).
	for _, pt := range []struct {
		name string
		x, y int
	}{
		{"right-outer-margin", winW - 3, 320},
		{"bottom-outer-margin", winW - 140, winH - 3},
		{"top-breathing-gutter", winW - 210, int(topStripHeight) - 5},
		{"top-right-corner-outside-radius", winW - int(drawerCardRightInset) - 1, int(topStripHeight) + 1},
		{"bottom-right-corner-outside-radius", winW - int(drawerCardRightInset) - 1, winH - int(drawerCardBottomInset) - 1},
	} {
		px := pixelNRGBA(img, pt.x, pt.y)
		if d := pixelRGBADiff(px, bgRef); d > 12 {
			t.Fatalf("%s at (%d,%d) should show breathing darkroom canvas (ref=%v), got %v (diff=%d)",
				pt.name, pt.x, pt.y, bgRef, px, d)
		}
	}

	// 3. Card interior surface should be visibly elevated above the darkroom backdrop.
	cardInterior := pixelNRGBA(img, winW-140, int(topStripHeight)+16)
	if int(cardInterior.R) <= int(bgRef.R)+5 || int(cardInterior.G) <= int(bgRef.G)+5 || int(cardInterior.B) <= int(bgRef.B)+5 {
		t.Fatalf("expected floating sidebar surface elevated above darkroom bg %v, got %v", bgRef, cardInterior)
	}

	// 4. Quick Edit tabs also sit cleanly inside the floating card below topStripHeight.
	st.SetEditTab(app.EditTabAdjust)
	tt.Advance(260 * time.Millisecond)
	tt.Frame()
	adjTab, okAdj := tt.Find(tr.EditTabAdjust)
	if !okAdj {
		t.Fatalf("missing Quick Edit Adjust tab")
	}
	if adjTab.Y <= topStripHeight+4 {
		t.Fatalf("expected Quick Edit tabs inside floating card below %.1f, got %+v", topStripHeight, adjTab)
	}
}

// TestWindowControlsCoherentAcrossSidebarStates verifies that win-ctrl-pill maintains identical
// position, floating Liquid Glass material, and interactive hit-testing across sidebar-closed,
// Inspector-open, and Quick Edit states without overlapping the Inspector header.
func TestWindowControlsCoherentAcrossSidebarStates(t *testing.T) {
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

	// State A: Sidebar closed
	st.SidebarOpen = false
	minClosed, maxClosed, clsClosed, imgClosed := captureCtrl()

	// State B: Inspector sidebar open
	st.SidebarOpen = true
	minOpen, maxOpen, clsOpen, imgOpen := captureCtrl()

	// State C: Quick Edit open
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

	// 2. Optical/material invariance: pill bounding region renders identically whether sidebar is closed or open!
	pillLeft := int(minClosed.X) - 5
	pillRight := int(clsClosed.X+clsClosed.W) + 5
	pillTop := int(topBarTop)
	pillBottom := int(topBarTop + topBarHeight)
	var maxDiffOpen, maxDiffEdit int
	for y := pillTop; y < pillBottom; y++ {
		for x := pillLeft; x < pillRight; x++ {
			ref := pixelNRGBA(imgClosed, x, y)
			if d := pixelRGBADiff(ref, pixelNRGBA(imgOpen, x, y)); d > maxDiffOpen {
				maxDiffOpen = d
			}
			if d := pixelRGBADiff(ref, pixelNRGBA(imgEdit, x, y)); d > maxDiffEdit {
				maxDiffEdit = d
			}
		}
	}
	if maxDiffOpen > 2 || maxDiffEdit > 2 {
		t.Fatalf("win-ctrl-pill material changed abruptly across sidebar states: maxDiffOpen=%d maxDiffEdit=%d (want <= 2)",
			maxDiffOpen, maxDiffEdit)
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
	if math.Abs(float64((float32(winW)-pillRightEdge)-topBarEdgeInset)) > 0.5 {
		t.Fatalf("win-ctrl-pill right margin expected %.1f, got %.2f", topBarEdgeInset, float32(winW)-pillRightEdge)
	}
	settingsW, ok := tt.Find(uiApp.tipSC(tr.SettingsTip, app.ShortcutSettings))
	if !ok {
		t.Fatal("missing welcome settings button")
	}
	assertCenterline("welcome settings btn", settingsW)

	// 2. Inspect mode (sidebar closed + open)
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	for _, sidebarOpen := range []bool{false, true} {
		st.SidebarOpen = sidebarOpen
		tt.Frame()
		tt.Advance(260 * time.Millisecond)
		tt.Frame()

		homeBtn, ok1 := tt.Find(tr.BackToHome)
		titlePill, ok2 := tt.Find(imgPath)
		editBtn, ok3 := tt.Find(tr.Edit)
		winMin, ok4 := tt.Find(tr.WinMinimize)
		if !ok1 || !ok2 || !ok3 || !ok4 {
			t.Fatalf("sidebar=%v missing top bar items: home=%v title=%v edit=%v min=%v", sidebarOpen, ok1, ok2, ok3, ok4)
		}
		assertCenterline("top-home-btn", homeBtn)
		assertCenterline("title-pill", titlePill)
		assertCenterline("btn-edit", editBtn)
		assertCenterline("win-btn-min", winMin)
		if math.Abs(float64(homeBtn.X-topBarEdgeInset)) > 0.5 {
			t.Fatalf("top-home-btn left margin expected %.1f, got %.2f", topBarEdgeInset, homeBtn.X)
		}
		if math.Abs(float64(homeBtn.H-topBarHeight)) > 0.5 || math.Abs(float64(titlePill.H-topBarHeight)) > 0.5 {
			t.Fatalf("inspect top capsules height mismatch: home=%+v title=%+v want=%.1f", homeBtn, titlePill, topBarHeight)
		}
		if titlePill.X-(homeBtn.X+homeBtn.W) < 6 || titlePill.X-(homeBtn.X+homeBtn.W) > 8 {
			t.Fatalf("unexpected gap between home-btn and title-pill: %.2f", titlePill.X-(homeBtn.X+homeBtn.W))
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
