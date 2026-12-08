package ui

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

func dumpSettingsHIGPNG(t *testing.T, tt *myui.Tester, dir, name string) {
	t.Helper()
	img := tt.Image()
	if img == nil {
		t.Fatalf("nil rendered image for %s", name)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode %s: %v", path, err)
	}
}

func meanRectLuma(img *image.RGBA, x0, y0, x1, y1 int) float64 {
	b := img.Bounds()
	x0 = max(x0, b.Min.X)
	y0 = max(y0, b.Min.Y)
	x1 = min(x1, b.Max.X)
	y1 = min(y1, b.Max.Y)
	if x1 <= x0 || y1 <= y0 {
		return 0
	}
	var sum float64
	var n int
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			px := pixelNRGBA(img, x, y)
			sum += 0.2126*float64(px.R) + 0.7152*float64(px.G) + 0.0722*float64(px.B)
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}

func TestSettingsHIGConcentricRadiiAndNeutralTokens(t *testing.T) {
	// Strict Apple Concentricity: innerRadius == outerRadius - uniformPadding across all owned surfaces.
	if settingsSegThumbRad != settingsSegTrackRad-settingsSegTrackPad {
		t.Fatalf("settingsSegBar breaks concentricity: thumb=%.1f != track(%.1f)-pad(%.1f)", settingsSegThumbRad, settingsSegTrackRad, settingsSegTrackPad)
	}
	if settingsSwatchPrevRad != settingsSwatchCardRad-settingsSwatchCardPad {
		t.Fatalf("settings swatch breaks concentricity: prev=%.1f != card(%.1f)-pad(%.1f)", settingsSwatchPrevRad, settingsSwatchCardRad, settingsSwatchCardPad)
	}
	if settingsDividerInset != settingsRowPadX {
		t.Fatalf("settingsDivider inset (%.1f) must align with leading row text padding (%.1f)", settingsDividerInset, settingsRowPadX)
	}
	if ctxMenuItemRadius != ctxMenuPanelRadius-ctxMenuPanelPad {
		t.Fatalf("context menu breaks concentricity: item=%.1f != panel(%.1f)-pad(%.1f)", ctxMenuItemRadius, ctxMenuPanelRadius, ctxMenuPanelPad)
	}
	if paletteRowRadius != palettePanelRadius-paletteListPad {
		t.Fatalf("command palette breaks concentricity: row=%.1f != panel(%.1f)-pad(%.1f)", paletteRowRadius, palettePanelRadius, paletteListPad)
	}
	if saveRowRadius != saveSheetRadius-saveSheetPad {
		t.Fatalf("save modal breaks concentricity: row=%.1f != sheet(%.1f)-pad(%.1f)", saveRowRadius, saveSheetRadius, saveSheetPad)
	}

	// Ensure cool blue-slate legacy hexes are completely purged from settings_view.go.
	raw, err := os.ReadFile("settings_view.go")
	if err != nil {
		t.Fatalf("read settings_view.go: %v", err)
	}
	src := strings.ToUpper(string(raw))
	for _, forbidden := range []string{"#DCE4F0", "#D8E0EC", "#A8B4C6", "#9AA5B6", "#EDF2F7", "#B8C4D4"} {
		if strings.Contains(src, forbidden) {
			t.Fatalf("cool blue-slate hex remnant %s still present in settings_view.go", forbidden)
		}
	}

	// Verify rendered Settings section label pixels are achromatic neutral grayscale (no blue cast).
	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.BgStyle = app.BgDarkroom
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsAppearance
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()

	tr := uiApp.tr()
	secRect, ok := tt.Find(tr.SetSecGeneral)
	if !ok {
		t.Fatalf("missing section label %q", tr.SetSecGeneral)
	}
	img := tt.Image()
	var brightest color.NRGBA
	var bestLuma float64
	for y := int(secRect.Y); y < int(secRect.Y+secRect.H); y++ {
		for x := int(secRect.X); x < int(secRect.X+secRect.W); x++ {
			px := pixelNRGBA(img, x, y)
			luma := 0.2126*float64(px.R) + 0.7152*float64(px.G) + 0.0722*float64(px.B)
			if luma > bestLuma {
				bestLuma = luma
				brightest = px
			}
		}
	}
	if bestLuma < 120 {
		t.Fatalf("expected readable section label pixels, got brightest=%v (luma=%.1f)", brightest, bestLuma)
	}
	if absInt(int(brightest.R)-int(brightest.B)) > 6 {
		t.Fatalf("expected neutral grayscale section label (|R-B|<=6), got RGBA=%v", brightest)
	}
}

func TestSettingsInsetGroupedDividerAlignment(t *testing.T) {
	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.BgStyle = app.BgDarkroom
	st.Settings.ReduceTransparency = true
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsAppearance
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()

	tr := uiApp.tr()
	langRow, ok1 := tt.Find(tr.SetLangTitle)
	pinRow, ok2 := tt.Find(tr.SetPinTitle)
	if !ok1 || !ok2 {
		t.Fatalf("missing rows: lang=%v pin=%v", ok1, ok2)
	}
	// The grouped card outer left edge is settingsRowPadX + 1px border left of the label text.
	cardLeft := int(math.Round(float64(langRow.X - settingsRowPadX - 1)))
	// Scan rows between the bottom of the language row label and top of the pin row label to locate the divider.
	img := tt.Image()
	var bestY int
	var bestDiff float64
	yStart := int(langRow.Y + langRow.H)
	yEnd := int(pinRow.Y)
	for y := yStart; y < yEnd; y++ {
		edgeLuma := meanRectLuma(img, cardLeft+3, y, cardLeft+int(settingsDividerInset)-3, y+1)
		midLuma := meanRectLuma(img, cardLeft+int(settingsDividerInset)+8, y, cardLeft+int(settingsDividerInset)+120, y+1)
		if d := midLuma - edgeLuma; d > bestDiff {
			bestDiff = d
			bestY = y
		}
	}
	if bestDiff < 2.0 {
		t.Fatalf("expected inset grouped divider brighter inside leading text inset than near card edge (y=%d..%d): max diff=%.2f at y=%d",
			yStart, yEnd, bestDiff, bestY)
	}
}

func TestSettingsSegmentedBarSlidingThumbAnimation(t *testing.T) {
	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.BgStyle = app.BgDarkroom
	st.Settings.ReduceTransparency = false
	st.Settings.GlassPreset = app.GlassClear
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsAppearance
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	for range 3 {
		tt.Advance(80 * time.Millisecond)
		tt.Frame()
	}

	tr := uiApp.tr()
	clearRect, ok1 := tt.Find(tr.GlassClearOpt)
	frostRect, ok2 := tt.Find(tr.GlassFrostedOpt)
	if !ok1 || !ok2 {
		t.Fatalf("missing segmented options: clear=%v frost=%v", ok1, ok2)
	}

	// Sample the clear top strip of each segment (above text glyphs) so we measure the thumb surface cleanly.
	sampleThumbTop := func(img *image.RGBA, r myui.Rect) float64 {
		return meanRectLuma(img, int(r.X+10), int(r.Y+2), int(r.X+r.W-10), int(r.Y+6))
	}
	sampleMidGap := func(img *image.RGBA) float64 {
		midX := int((clearRect.X + clearRect.W + frostRect.X) * 0.5)
		return meanRectLuma(img, midX-6, int(clearRect.Y+2), midX+6, int(clearRect.Y+6))
	}

	beforeImg := tt.Image()
	lBeforeClear := sampleThumbTop(beforeImg, clearRect)
	lBeforeFrost := sampleThumbTop(beforeImg, frostRect)
	if lBeforeClear <= lBeforeFrost+8 {
		t.Fatalf("expected Clear segment thumb brighter before click: clear=%.1f frost=%.1f", lBeforeClear, lBeforeFrost)
	}

	// Click Frosted -> sliding thumb starts gliding smoothly across the center gap.
	if err := tt.Click(tr.GlassFrostedOpt); err != nil {
		t.Fatalf("click %q: %v", tr.GlassFrostedOpt, err)
	}
	if st.Settings.GlassPreset != app.GlassFrosted {
		t.Fatalf("expected GlassFrosted after click, got %v", st.Settings.GlassPreset)
	}
	tt.Frame()
	tt.Advance(45 * time.Millisecond)
	tt.Frame()
	midImg := tt.Image()
	lMidGap := sampleMidGap(midImg)
	lMidFrost := sampleThumbTop(midImg, frostRect)

	tt.Advance(320 * time.Millisecond)
	tt.Frame()
	afterImg := tt.Image()
	lAfterClear := sampleThumbTop(afterImg, clearRect)
	lAfterFrost := sampleThumbTop(afterImg, frostRect)
	lAfterGap := sampleMidGap(afterImg)

	if lAfterFrost <= lAfterClear+8 {
		t.Fatalf("expected Frosted segment thumb brighter after settling: clear=%.1f frost=%.1f", lAfterClear, lAfterFrost)
	}
	if lMidGap <= lAfterGap+3 {
		t.Fatalf("expected sliding thumb to illuminate center gap mid-flight (45ms): midGap=%.1f settledGap=%.1f midFrost=%.1f",
			lMidGap, lAfterGap, lMidFrost)
	}
}

func TestSettingsToggleSpringAndThumbDropShadow(t *testing.T) {
	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.BgStyle = app.BgDarkroom
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsAppearance
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	for range 3 {
		tt.Advance(80 * time.Millisecond)
		tt.Frame()
	}

	tr := uiApp.tr()
	pinRow, ok := tt.Find(tr.SetPinTitle)
	if !ok {
		t.Fatalf("missing toggle row %q", tr.SetPinTitle)
	}
	// Toggle switch sits flush right inside settingsToggleRow padding (38x22).
	swRight := int(pinRow.X + pinRow.W - settingsRowPadX)
	swLeft := swRight - 38
	swTop := int(pinRow.Y + (pinRow.H-22)*0.5)

	beforeImg := tt.Image()
	lBeforeLeft := meanRectLuma(beforeImg, swLeft+5, swTop+5, swLeft+16, swTop+17)
	lBeforeRight := meanRectLuma(beforeImg, swRight-16, swTop+5, swRight-5, swTop+17)
	if lBeforeLeft <= lBeforeRight+30 {
		t.Fatalf("expected OFF toggle thumb on left side: left=%.1f right=%.1f", lBeforeLeft, lBeforeRight)
	}

	// Click toggle row -> spring animates knob from left to right.
	if err := tt.Click(tr.SetPinTitle); err != nil {
		t.Fatalf("click toggle %q: %v", tr.SetPinTitle, err)
	}
	if !st.Pinned {
		t.Fatalf("expected Pinned=true after toggle click")
	}
	tt.Frame()
	tt.Advance(35 * time.Millisecond)
	tt.Frame()
	midImg := tt.Image()
	lMidCenter := meanRectLuma(midImg, swLeft+15, swTop+6, swLeft+23, swTop+16)

	tt.Advance(320 * time.Millisecond)
	tt.Frame()
	afterImg := tt.Image()
	lAfterLeft := meanRectLuma(afterImg, swLeft+5, swTop+5, swLeft+16, swTop+17)
	lAfterRight := meanRectLuma(afterImg, swRight-16, swTop+5, swRight-5, swTop+17)
	if lAfterRight <= lAfterLeft+25 {
		t.Fatalf("expected ON toggle thumb on right side after settling: left=%.1f right=%.1f", lAfterLeft, lAfterRight)
	}
	if lMidCenter <= lBeforeRight+20 {
		t.Fatalf("expected spring toggle thumb passing through center at 35ms: midCenter=%.1f beforeRight=%.1f", lMidCenter, lBeforeRight)
	}

	// Verify tactile drop-shadow directly under the settled ON thumb is darker than the open card background to the left of the switch.
	shadowBelow := meanRectLuma(afterImg, swRight-14, swTop+22, swRight-6, swTop+25)
	plainRowBg := meanRectLuma(afterImg, swLeft-26, swTop+22, swLeft-10, swTop+25)
	if shadowBelow >= plainRowBg-1.0 {
		t.Fatalf("expected visible tactile drop-shadow below toggle thumb: underThumb=%.2f rowBg=%.2f", shadowBelow, plainRowBg)
	}
}

func TestSettingsSliderDetentTickAndDoubleClickReset(t *testing.T) {
	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.BgStyle = app.BgDarkroom
	st.Settings.GlassTint = 75 // Move away from default 24% detent so both notch & pip are unobstructed
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsAppearance
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	for range 3 {
		tt.Advance(80 * time.Millisecond)
		tt.Frame()
	}

	tr := uiApp.tr()
	slInfo, ok := tt.AccessByRole(myui.RoleSlider, tr.SetGlassTintSlider)
	if !ok {
		t.Fatalf("missing slider role element %q", tr.SetGlassTintSlider)
	}
	slRect := slInfo.Bounds
	// Compute exact default 24% detent X coordinate (trackPad = 9).
	const trackPad = float32(9)
	tw := slRect.W - 2*trackPad
	detentX := int(math.Round(float64(slRect.X + trackPad + 0.24*tw)))
	pipY := int(math.Round(float64(slRect.Y + slRect.H*0.46 + 9.2)))

	img := tt.Image()
	detentLuma := meanRectLuma(img, detentX-1, pipY, detentX+2, pipY+4)
	emptyLuma := meanRectLuma(img, detentX+14, pipY, detentX+22, pipY+4)
	if detentLuma <= emptyLuma+3.0 {
		t.Fatalf("expected subtle default detent pip at 24%% (x=%d, y=%d) brighter than empty track margin: detent=%.2f empty=%.2f",
			detentX, pipY, detentLuma, emptyLuma)
	}

	// Double-click slider resets GlassTint cleanly back to 24%.
	cx, cy := slRect.X+slRect.W*0.5, slRect.Y+slRect.H*0.5
	tt.ClickAt(cx, cy)
	tt.ClickAt(cx, cy)
	tt.Frame()
	if st.Settings.GlassTint != 24 {
		t.Fatalf("expected double-clicking tint slider to reset to 24%%, got %d%%", st.Settings.GlassTint)
	}
}

func TestContextMenuPaletteAndSaveModalHIGLayout(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "sample.png")
	writeTestPNG(t, imgPath, 400, 300, color.RGBA{R: 50, G: 75, B: 95, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	st.BgStyle = app.BgDarkroom
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	tt.Frame()
	tr := uiApp.tr()

	// 1. Context menu: submenu row "视图与暗房" must NOT render the legacy cyan fallback dot.
	tt.RightClickAt(540, 260)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	viewSubRect, ok := tt.Find(tr.MenuViewDarkroom)
	if !ok {
		t.Fatalf("missing context menu submenu %q", tr.MenuViewDarkroom)
	}
	menuImg := tt.Image()
	for y := int(viewSubRect.Y + 4); y < int(viewSubRect.Y+viewSubRect.H-4); y++ {
		for x := int(viewSubRect.X + 4); x < int(viewSubRect.X+26); x++ {
			px := pixelNRGBA(menuImg, x, y)
			if int(px.B)-int(px.R) > 35 {
				t.Fatalf("context menu %q icon gutter still contains cyan fallback pixel at (%d,%d): %v", tr.MenuViewDarkroom, x, y, px)
			}
		}
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	// 2. Command Palette: verify concentric list padding (row inset matches paletteListPad).
	st.PaletteOpen = true
	tt.Advance(160 * time.Millisecond)
	tt.Frame()
	palPanel, okP := tt.Find(tr.PaletteTitle)
	palFirst, okF := tt.Find(tr.MenuSettings)
	if !okP || !okF {
		t.Fatalf("missing command palette elements: panel=%v first=%v", okP, okF)
	}
	if inset := palFirst.X - palPanel.X; math.Abs(float64(inset-paletteListPad)) > 1.5 {
		t.Fatalf("expected command palette row horizontal inset ~%.1f (concentric with R%.0f), got %.1f", paletteListPad, palettePanelRadius, inset)
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	// 3. Save Confirmation Sheet: verify concentric sheet padding and action hierarchy.
	st.EnterQuickEdit(false)
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	uiApp.Recipe.Exposure = 0.5
	uiApp.requestFinishEditing()
	tt.Advance(160 * time.Millisecond)
	tt.Frame()

	savePanel, okSP := tt.Find(tr.SavePromptExitTitle)
	saveAsRect, okSA := tt.Find(tr.SaveAsNewBtn)
	overwriteRect, okOV := tt.Find(tr.SaveToCurrentBtn)
	cancelRect, okCN := tt.Find(tr.CancelBtn)
	if !okSP || !okSA || !okOV || !okCN {
		t.Fatalf("missing save modal elements: panel=%v saveAs=%v overwrite=%v cancel=%v", okSP, okSA, okOV, okCN)
	}
	if inset := saveAsRect.X - savePanel.X; math.Abs(float64(inset-saveSheetPad)) > 1.5 {
		t.Fatalf("expected save sheet action row inset ~%.1f (concentric with R%.0f), got %.1f", saveSheetPad, saveSheetRadius, inset)
	}
	if saveAsRect.Y >= overwriteRect.Y || overwriteRect.Y >= cancelRect.Y {
		t.Fatalf("unexpected save sheet vertical hierarchy: saveAs=%.1f overwrite=%.1f cancel=%.1f", saveAsRect.Y, overwriteRect.Y, cancelRect.Y)
	}
	if err := tt.Click(tr.CancelBtn); err != nil {
		t.Fatalf("click Cancel: %v", err)
	}
	tt.Frame()
	if uiApp.savePrompt != savePromptNone {
		t.Fatalf("expected Cancel to dismiss save sheet, got %v", uiApp.savePrompt)
	}
}

// TestSettingsHIGVisualDump captures deterministic full-window PNGs of Settings,
// Command Palette, Context Menu, and Save Modal when AICSIY_DUMP_SETTINGS_HIG_SHOTS is set.
func TestSettingsHIGVisualDump(t *testing.T) {
	dir := os.Getenv("AICSIY_DUMP_SETTINGS_HIG_SHOTS")
	if dir == "" {
		t.Skip("set AICSIY_DUMP_SETTINGS_HIG_SHOTS to capture visual verification PNGs")
	}
	prefix := os.Getenv("AICSIY_SHOT_PREFIX")
	if prefix == "" {
		prefix = "shot"
	}

	samplePath := filepath.Join("..", "..", "testdata", "samples", "02_mountain_wilderness.png")
	absSample, err := filepath.Abs(samplePath)
	if err != nil {
		t.Fatalf("abs sample: %v", err)
	}
	if _, err := os.Stat(absSample); err != nil {
		t.Fatalf("sample missing %s: %v", absSample, err)
	}

	const winW, winH = 1280, 800
	newScene := func() (*app.State, *AppUI, *myui.Tester) {
		host := &fakeHost{}
		st := app.NewState(host)
		st.SettingsPath = filepath.Join(t.TempDir(), "settings.json")
		st.Lang = i18n.LangZH
		st.Settings.Language = "zh-Hans"
		st.BgStyle = app.BgAmbient
		st.Settings.GlassPreset = app.GlassFrosted
		st.Settings.GlassTint = 24
		if err := st.OpenPath(absSample); err != nil {
			t.Fatalf("OpenPath: %v", err)
		}
		waitReady(t, st)
		uiApp := NewAppUI(st)
		tt := myui.NewTester(uiApp.View, winW, winH)
		tt.SetDark(true)
		for range 4 {
			tt.Advance(60 * time.Millisecond)
			tt.Frame()
		}
		return st, uiApp, tt
	}

	// 1. Settings -> Appearance pane
	{
		st, _, tt := newScene()
		st.SettingsOpen = true
		st.SettingsCat = app.SettingsAppearance
		for range 4 {
			tt.Advance(60 * time.Millisecond)
			tt.Frame()
		}
		dumpSettingsHIGPNG(t, tt, dir, prefix+"_settings_appearance.png")

		// 2. Settings -> About pane
		st.SettingsCat = app.SettingsAbout
		for range 3 {
			tt.Advance(60 * time.Millisecond)
			tt.Frame()
		}
		dumpSettingsHIGPNG(t, tt, dir, prefix+"_settings_about.png")
	}

	// 3. Command Palette (Ctrl+K)
	{
		st, uiApp, tt := newScene()
		st.PaletteOpen = true
		uiApp.paletteSelected = 1
		for range 4 {
			tt.Advance(60 * time.Millisecond)
			tt.Frame()
		}
		dumpSettingsHIGPNG(t, tt, dir, prefix+"_command_palette.png")
	}

	// 4. Right-click Context Menu
	{
		_, uiApp, tt := newScene()
		tt.RightClickAt(540, 260)
		tt.Advance(100 * time.Millisecond)
		tt.Frame()
		if !uiApp.ctxMenuOpen {
			t.Fatalf("expected context menu open")
		}
		if r, ok := tt.Find("旋转与翻转"); ok {
			tt.Move(r.X+r.W*0.5, r.Y+r.H*0.5)
			tt.Advance(120 * time.Millisecond)
			tt.Frame()
		}
		dumpSettingsHIGPNG(t, tt, dir, prefix+"_context_menu.png")
	}

	// 5. Save Confirmation Modal
	{
		st, uiApp, tt := newScene()
		st.EnterQuickEdit(false)
		for range 4 {
			tt.Advance(80 * time.Millisecond)
			tt.Frame()
		}
		uiApp.Recipe.Exposure = 0.45
		uiApp.requestFinishEditing()
		for range 4 {
			tt.Advance(60 * time.Millisecond)
			tt.Frame()
		}
		dumpSettingsHIGPNG(t, tt, dir, prefix+"_save_modal.png")
	}
}
