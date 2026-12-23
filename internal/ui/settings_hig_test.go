package ui

import (
	"context"
	"errors"
	"fmt"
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
	"aicsiy/internal/decoder"
	"aicsiy/internal/i18n"
	"aicsiy/internal/platform"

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

	// Ensure cool blue-slate legacy hexes are completely purged from settings_view.go and shortcuts_ui.go.
	for _, fname := range []string{"settings_view.go", "shortcuts_ui.go"} {
		raw, err := os.ReadFile(fname)
		if err != nil {
			t.Fatalf("read %s: %v", fname, err)
		}
		src := strings.ToUpper(string(raw))
		for _, forbidden := range []string{"#DCE4F0", "#D8E0EC", "#A8B4C6", "#9AA5B6", "#EDF2F7", "#B8C4D4"} {
			if strings.Contains(src, forbidden) {
				t.Fatalf("cool blue-slate hex remnant %s still present in %s", forbidden, fname)
			}
		}
	}

	// Verify rendered Settings section label pixels are achromatic neutral grayscale (no blue cast).
	// Use English so headless Linux hosts without CJK fonts installed still render readable glyphs.
	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	st.ThemeMode = app.ThemeDark
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsGeneral
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()

	tr := uiApp.tr()
	secRect, ok := tt.Find(tr.SetSecAppWindow)
	if !ok {
		t.Fatalf("missing section label %q", tr.SetSecAppWindow)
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
	st.ThemeMode = app.ThemeDark
	st.Settings.ReduceTransparency = true
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsGeneral
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()

	tr := uiApp.tr()
	langRow, ok1 := tt.Find(tr.SetLangTitle)
	targetRow, ok2 := tt.Find(tr.SetOpenTargetTitle)
	if !ok1 || !ok2 {
		t.Fatalf("missing rows: lang=%v openTarget=%v", ok1, ok2)
	}
	// The grouped card outer left edge is settingsRowPadX + 1px border left of the label text.
	cardLeft := int(math.Round(float64(langRow.X - settingsRowPadX - 1)))
	// Scan rows between the bottom of the language row label and top of the open-target row label to locate the divider.
	img := tt.Image()
	var bestY int
	var bestDiff float64
	yStart := int(langRow.Y + langRow.H)
	yEnd := int(targetRow.Y)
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

func findControlOnRow(tt *myui.Tester, rowRef myui.Rect, name string) (myui.Rect, bool) {
	refCY := rowRef.Y + rowRef.H*0.5
	var best myui.Rect
	bestDist := float32(1e9)
	found := false
	for _, info := range tt.AccessAll() {
		if info.Name != name || info.Bounds.W <= 0 || info.Bounds.H <= 0 {
			continue
		}
		cy := info.Bounds.Y + info.Bounds.H*0.5
		d := cy - refCY
		if d < 0 {
			d = -d
		}
		if d < bestDist {
			bestDist = d
			best = info.Bounds
			found = true
		}
	}
	return best, found && bestDist < 24
}

func TestSettingsSegmentedBarSlidingThumbAnimation(t *testing.T) {
	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.ThemeMode = app.ThemeDark
	st.Settings.ShowAlphaGrid = true
	st.Settings.AlphaGridLight = false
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
	toneRow, okRow := tt.Find(tr.SetAlphaGridToneTitle)
	if !okRow {
		t.Fatalf("missing %q row", tr.SetAlphaGridToneTitle)
	}
	darkRect, ok1 := findControlOnRow(tt, toneRow, tr.AlphaToneDark)
	lightRect, ok2 := findControlOnRow(tt, toneRow, tr.AlphaToneLight)
	if !ok1 || !ok2 {
		t.Fatalf("missing segmented options on tone row: dark=%v light=%v", ok1, ok2)
	}

	// Sample the clear top strip of each segment (above text glyphs) so we measure the thumb surface cleanly.
	sampleThumbTop := func(img *image.RGBA, r myui.Rect) float64 {
		return meanRectLuma(img, int(r.X+10), int(r.Y+2), int(r.X+r.W-10), int(r.Y+6))
	}
	sampleMidGap := func(img *image.RGBA) float64 {
		midX := int((darkRect.X + darkRect.W + lightRect.X) * 0.5)
		return meanRectLuma(img, midX-6, int(darkRect.Y+2), midX+6, int(darkRect.Y+6))
	}

	beforeImg := tt.Image()
	lBeforeDark := sampleThumbTop(beforeImg, darkRect)
	lBeforeLight := sampleThumbTop(beforeImg, lightRect)
	if lBeforeDark <= lBeforeLight+8 {
		t.Fatalf("expected Dark segment thumb brighter before click: dark=%.1f light=%.1f", lBeforeDark, lBeforeLight)
	}

	// Click Light -> sliding thumb starts gliding smoothly across the center gap.
	tt.ClickAt(lightRect.X+lightRect.W*0.5, lightRect.Y+lightRect.H*0.5)
	if !st.Settings.AlphaGridLight {
		t.Fatalf("expected AlphaGridLight=true after click")
	}
	tt.Frame()
	tt.Advance(45 * time.Millisecond)
	tt.Frame()
	midImg := tt.Image()
	lMidGap := sampleMidGap(midImg)
	lMidLight := sampleThumbTop(midImg, lightRect)

	tt.Advance(320 * time.Millisecond)
	tt.Frame()
	afterImg := tt.Image()
	lAfterDark := sampleThumbTop(afterImg, darkRect)
	lAfterLight := sampleThumbTop(afterImg, lightRect)
	lAfterGap := sampleMidGap(afterImg)

	if lAfterLight <= lAfterDark+8 {
		t.Fatalf("expected Light segment thumb brighter after settling: dark=%.1f light=%.1f", lAfterDark, lAfterLight)
	}
	if lMidGap <= lAfterGap+3 {
		t.Fatalf("expected sliding thumb to illuminate center gap mid-flight (45ms): midGap=%.1f settledGap=%.1f midLight=%.1f",
			lMidGap, lAfterGap, lMidLight)
	}
}

func TestSettingsToggleSpringAndThumbDropShadow(t *testing.T) {
	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.ThemeMode = app.ThemeDark
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsGeneral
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
	// Authentic Windows 11 Fluent 2 ToggleSwitch (40x20): hollow dark track + light left knob when OFF,
	// solid accent track + dark adaptive-contrast right knob when ON.
	swRight := int(pinRow.X + pinRow.W - settingsRowPadX)
	swLeft := swRight - 40
	swTop := int(pinRow.Y + (pinRow.H-20)*0.5)

	beforeImg := tt.Image()
	lBeforeLeft := meanRectLuma(beforeImg, swLeft+4, swTop+4, swLeft+16, swTop+16)
	lBeforeRight := meanRectLuma(beforeImg, swRight-16, swTop+4, swRight-4, swTop+16)
	if lBeforeLeft <= lBeforeRight+20 {
		t.Fatalf("expected OFF Windows 11 toggle light thumb on left side: left=%.1f right=%.1f", lBeforeLeft, lBeforeRight)
	}

	// Click toggle row -> spring animates knob from left to right and fills track with solid accent.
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
	lMidLeft := meanRectLuma(midImg, swLeft+4, swTop+4, swLeft+16, swTop+16)

	tt.Advance(320 * time.Millisecond)
	tt.Frame()
	afterImg := tt.Image()
	lAfterLeft := meanRectLuma(afterImg, swLeft+4, swTop+4, swLeft+16, swTop+16)
	lAfterRight := meanRectLuma(afterImg, swRight-16, swTop+4, swRight-4, swTop+16)
	// On bright ice-cyan (#38BDF8), ON track on left is bright and adaptive-contrast dark thumb on right is distinctly darker.
	if lAfterLeft <= lAfterRight+30 {
		t.Fatalf("expected Windows 11 ON toggle dark thumb on right over bright accent track: left=%.1f right=%.1f", lAfterLeft, lAfterRight)
	}
	if lMidLeft <= lBeforeRight+20 {
		t.Fatalf("expected accent track illuminating as toggle animates at 35ms: midLeft=%.1f beforeRight=%.1f", lMidLeft, lBeforeRight)
	}
}

func TestSettingsSliderDetentTickAndDoubleClickReset(t *testing.T) {
	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.ThemeMode = app.ThemeDark
	st.Settings.JPEGQuality = 68 // Move away from default 92% detent so track detent notch is unobstructed
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsExport
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	for range 3 {
		tt.Advance(80 * time.Millisecond)
		tt.Frame()
	}

	tr := uiApp.tr()
	slInfo, ok := tt.AccessByRole(myui.RoleSlider, tr.SetJpegQualTitle)
	if !ok {
		t.Fatalf("missing slider role element %q", tr.SetJpegQualTitle)
	}
	slRect := slInfo.Bounds
	// Compute exact default 92% detent X coordinate within [60..100] (trackPad = 9).
	const trackPad = float32(9)
	tw := slRect.W - 2*trackPad
	detentX := int(math.Round(float64(slRect.X + trackPad + (92.0-60.0)/(100.0-60.0)*tw)))
	notchY := int(math.Round(float64(slRect.Y + slRect.H*0.5)))

	img := tt.Image()
	detentLuma := meanRectLuma(img, detentX-1, notchY-3, detentX+2, notchY+4)
	emptyLuma := meanRectLuma(img, detentX-18, notchY-3, detentX-10, notchY+4)
	if detentLuma <= emptyLuma+2.0 {
		t.Fatalf("expected default detent notch at 92%% (x=%d, y=%d) brighter than bare track: detent=%.2f empty=%.2f",
			detentX, notchY, detentLuma, emptyLuma)
	}

	// Double-click slider resets JPEGQuality cleanly back to 92%.
	cx, cy := slRect.X+slRect.W*0.5, slRect.Y+slRect.H*0.5
	tt.ClickAt(cx, cy)
	tt.ClickAt(cx, cy)
	tt.Frame()
	if st.Settings.JPEGQuality != 92 {
		t.Fatalf("expected double-clicking quality slider to reset to 92%%, got %d%%", st.Settings.JPEGQuality)
	}
}

func TestContextMenuPaletteAndSaveModalHIGLayout(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "sample.png")
	writeTestPNG(t, imgPath, 400, 300, color.RGBA{R: 50, G: 75, B: 95, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	st.ThemeMode = app.ThemeDark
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
	if math.Abs(float64(cancelRect.Y-overwriteRect.Y)) > 1.0 || math.Abs(float64(overwriteRect.Y-saveAsRect.Y)) > 1.0 {
		t.Fatalf("expected horizontal 3-band desktop dialog footer alignment: cancel=%.1f overwrite=%.1f saveAs=%.1f", cancelRect.Y, overwriteRect.Y, saveAsRect.Y)
	}
	if !(cancelRect.X+cancelRect.W < overwriteRect.X && overwriteRect.X+overwriteRect.W < saveAsRect.X) {
		t.Fatalf("expected dialog footer order [Cancel | Save to This Image | Save As...]: cancel=%+v overwrite=%+v saveAs=%+v", cancelRect, overwriteRect, saveAsRect)
	}
	if saveAsRect.X+saveAsRect.W > savePanel.X+savePanel.W {
		t.Fatalf("Save As button overflows dialog panel right edge: saveAs=%+v panel=%+v", saveAsRect, savePanel)
	}
	if err := tt.Click(tr.CancelBtn); err != nil {
		t.Fatalf("click Cancel: %v", err)
	}
	tt.Frame()
	if uiApp.savePrompt != savePromptNone {
		t.Fatalf("expected Cancel to dismiss save sheet, got %v", uiApp.savePrompt)
	}
}

func TestSettingsSixCategoriesAndCleanGrouping(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
		langName := "zh"
		if lang == i18n.LangEN {
			langName = "en"
		}
		t.Run(langName, func(t *testing.T) {
			st := app.NewState(&fakeHost{})
			st.Lang = lang
			st.ThemeMode = app.ThemeDark
			st.SettingsOpen = true
			uiApp := NewAppUI(st)
			tt := myui.NewTester(uiApp.View, 1280, 800)
			tt.SetDark(true)
			tt.Advance(180 * time.Millisecond)
			tt.Frame()

			tr := uiApp.tr()
			panel, ok := tt.Find(tr.SettingsTitle)
			if !ok {
				t.Fatalf("missing settings panel %q", tr.SettingsTitle)
			}

			// Default category must be General.
			if st.SettingsCat != app.SettingsGeneral {
				t.Fatalf("expected default SettingsCat=SettingsGeneral, got %v", st.SettingsCat)
			}

			// All 6 left-rail categories must exist inside panel bounds.
			cats := []struct {
				cat   app.SettingsCat
				label string
				wants []string
			}{
				{
					app.SettingsGeneral,
					tr.CatGeneral,
					[]string{tr.SetSecAppWindow, tr.SetLangTitle, tr.SetOpenTargetTitle, tr.SetPinTitle, tr.SetSecFileSafety, tr.SetConfirmDelTitle, tr.SetConfirmDelSub},
				},
				{
					app.SettingsAppearance,
					tr.CatAppearance,
					[]string{tr.SetSecBackdrop, tr.ThemeSystem, tr.ThemeDark, tr.ThemeLight, tr.SetSecAccent, tr.AccentOptSystem, tr.AccentOptCustom, tr.SetSecUIScale, tr.SetUIScaleTitle, "90%", "100%", "110%", "125%", "150%", tr.SetUIScaleCustomTitle, tr.SetSecAlphaBg, tr.SetAlphaGridTitle, tr.SetAlphaGridToneTitle, tr.AlphaToneDark, tr.AlphaToneLight, tr.SetSecAccessibility, tr.SetReduceTransTitle, tr.SetIncContrastTitle},
				},
				{
					app.SettingsViewing,
					tr.CatViewing,
					[]string{tr.SetSecUiChrome, tr.SetOpenViewTitle, tr.SetAutoHideChromeTitle, tr.SetAutoHideChromeSub, tr.SetFilmstripTitle, tr.SetMinimapTitle, tr.SetSecZoomRender, tr.SetDefZoomTitle, tr.SetFitNoUpscaleTitle, tr.SetFitNoUpscaleSub, tr.SetLockZoomTitle, tr.SetLockZoomSub, tr.SetPixelTitle, tr.SetColorMgmtTitle},
				},
				{
					app.SettingsExport,
					tr.CatExport,
					[]string{tr.SetSecExportPref, tr.SetExportFmtTitle, tr.ExportFmtAuto, "PNG", "JPEG", "WebP", "AVIF", "JXL", "HEIC", tr.SetJpegQualTitle, tr.SetSecMetadata, tr.SetPreserveMetaTitle},
				},
				{
					app.SettingsShortcuts,
					tr.CatShortcuts,
					[]string{tr.ScSearchHint, tr.ScResetAllBtn},
				},
				{
					app.SettingsAbout,
					tr.CatAbout,
					[]string{"aicsiy", app.VersionTag, tr.AboutDesc, tr.AboutUpdateIdle, tr.AboutCheckUpdateBtn},
				},
			}

			for _, item := range cats {
				r, ok := tt.Find(item.label)
				if !ok {
					t.Fatalf("missing sidebar category %q", item.label)
				}
				if r.X < panel.X || r.X+r.W > panel.X+panel.W || r.Y < panel.Y || r.Y+r.H > panel.Y+panel.H {
					t.Fatalf("sidebar category %q outside panel bounds: item=%+v panel=%+v", item.label, r, panel)
				}
			}

			for _, item := range cats {
				if err := tt.Click(item.label); err != nil {
					t.Fatalf("click category %q: %v", item.label, err)
				}
				tt.Frame()
				if st.SettingsCat != item.cat {
					t.Fatalf("expected SettingsCat=%v after clicking %q, got %v", item.cat, item.label, st.SettingsCat)
				}
				for _, want := range item.wants {
					if !tt.HasText(want) {
						t.Fatalf("category %q missing text %q; got: %v", item.label, want, tt.Texts())
					}
				}
			}

			// Verify Appearance alpha grid tone segmented bar toggles AlphaGridLight cleanly.
			if err := tt.Click(tr.CatAppearance); err != nil {
				t.Fatalf("click Appearance: %v", err)
			}
			tt.Frame()
			toneRow, okToneRow := tt.Find(tr.SetAlphaGridToneTitle)
			if !okToneRow {
				t.Fatalf("missing %q row", tr.SetAlphaGridToneTitle)
			}
			lightOptR, okL := findControlOnRow(tt, toneRow, tr.AlphaToneLight)
			darkOptR, okD := findControlOnRow(tt, toneRow, tr.AlphaToneDark)
			if !okL || !okD {
				t.Fatalf("missing alpha tone options: light=%v dark=%v", okL, okD)
			}
			tt.ClickAt(lightOptR.X+lightOptR.W*0.5, lightOptR.Y+lightOptR.H*0.5)
			tt.Frame()
			if !st.Settings.AlphaGridLight {
				t.Fatalf("expected AlphaGridLight=true after clicking %q", tr.AlphaToneLight)
			}
			tt.ClickAt(darkOptR.X+darkOptR.W*0.5, darkOptR.Y+darkOptR.H*0.5)
			tt.Frame()
			if st.Settings.AlphaGridLight {
				t.Fatalf("expected AlphaGridLight=false after clicking %q", tr.AlphaToneDark)
			}
		})
	}
}

func TestSettingsViewingCustomFlagsPersist(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	t.Cleanup(app.FlushPendingSettings)
	st := app.NewState(&fakeHost{})
	st.LoadUserSettings(cfgPath, []string{"zh-Hans"})
	// Start from explicit false customized flags to verify UI clicks set them to true before persisting.
	st.Settings.AutoHideChrome = true
	st.Settings.AutoHideChromeCustomized = false
	st.Settings.ShowFilmstrip = false
	st.Settings.FilmstripCustomized = false
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsViewing

	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	tt.Advance(180 * time.Millisecond)
	tt.Frame()

	tr := uiApp.tr()
	if err := tt.Click(tr.SetAutoHideChromeTitle); err != nil {
		t.Fatalf("click %q: %v", tr.SetAutoHideChromeTitle, err)
	}
	tt.Frame()
	if st.Settings.AutoHideChrome {
		t.Fatalf("expected AutoHideChrome=false after toggle")
	}
	if !st.Settings.AutoHideChromeCustomized {
		t.Fatalf("expected AutoHideChromeCustomized=true after toggle")
	}

	if err := tt.Click(tr.SetFilmstripTitle); err != nil {
		t.Fatalf("click %q: %v", tr.SetFilmstripTitle, err)
	}
	tt.Frame()
	if !st.Settings.ShowFilmstrip {
		t.Fatalf("expected ShowFilmstrip=true after toggle")
	}
	if !st.Settings.FilmstripCustomized {
		t.Fatalf("expected FilmstripCustomized=true after toggle")
	}

	app.FlushPendingSettings()
	reloaded := app.LoadSettings(cfgPath)
	if reloaded.AutoHideChrome || !reloaded.AutoHideChromeCustomized {
		t.Fatalf("reloaded AutoHideChrome mismatch: got (%v, customized=%v)", reloaded.AutoHideChrome, reloaded.AutoHideChromeCustomized)
	}
	if !reloaded.ShowFilmstrip || !reloaded.FilmstripCustomized {
		t.Fatalf("reloaded ShowFilmstrip mismatch: got (%v, customized=%v)", reloaded.ShowFilmstrip, reloaded.FilmstripCustomized)
	}
}

func TestSettingsExportTwoRowChipGrid(t *testing.T) {
	for _, tc := range []struct {
		name       string
		lang       i18n.Lang
		winW, winH int
	}{
		{"zh_1280x800", i18n.LangZH, 1280, 800},
		{"en_1280x800", i18n.LangEN, 1280, 800},
		{"zh_540x420", i18n.LangZH, 540, 420},
		{"en_540x420", i18n.LangEN, 540, 420},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := app.NewState(&fakeHost{})
			st.Lang = tc.lang
			st.ThemeMode = app.ThemeDark
			st.SettingsOpen = true
			st.SettingsCat = app.SettingsExport
			uiApp := NewAppUI(st)
			tt := myui.NewTester(uiApp.View, tc.winW, tc.winH)
			tt.SetDark(true)
			tt.Advance(180 * time.Millisecond)
			tt.Frame()

			tr := uiApp.tr()
			panel, ok := tt.Find(tr.SettingsTitle)
			if !ok {
				t.Fatalf("missing panel")
			}
			row1Labels := []string{tr.ExportFmtAuto, "PNG", "JPEG", "WebP"}
			row2Labels := []string{"AVIF", "JXL", "HEIC"}

			findRect := func(lbl string) myui.Rect {
				t.Helper()
				r, ok := tt.Find(lbl)
				if !ok {
					t.Fatalf("missing chip %q", lbl)
				}
				if r.W <= 0 || r.H <= 0 {
					t.Fatalf("degenerate chip %q: %+v", lbl, r)
				}
				if r.X < panel.X || r.X+r.W > panel.X+panel.W-12 {
					t.Fatalf("chip %q exceeds panel bounds: chip=%+v panel=%+v", lbl, r, panel)
				}
				return r
			}

			row1 := make([]myui.Rect, len(row1Labels))
			for i, lbl := range row1Labels {
				row1[i] = findRect(lbl)
				if i > 0 {
					if math.Abs(float64(row1[i].Y-row1[0].Y)) > 1.0 {
						t.Fatalf("row 1 chip %q Y misaligned: got %.1f want %.1f", lbl, row1[i].Y, row1[0].Y)
					}
					if row1[i].X < row1[i-1].X+row1[i-1].W {
						t.Fatalf("row 1 chip %q overlaps previous: prev=%+v cur=%+v", lbl, row1[i-1], row1[i])
					}
				}
			}
			row2 := make([]myui.Rect, len(row2Labels))
			for i, lbl := range row2Labels {
				row2[i] = findRect(lbl)
				if row2[i].Y < row1[0].Y+row1[0].H {
					t.Fatalf("row 2 chip %q does not sit below row 1: row1=%+v row2=%+v", lbl, row1[0], row2[i])
				}
				if i > 0 {
					if math.Abs(float64(row2[i].Y-row2[0].Y)) > 1.0 {
						t.Fatalf("row 2 chip %q Y misaligned: got %.1f want %.1f", lbl, row2[i].Y, row2[0].Y)
					}
					if row2[i].X < row2[i-1].X+row2[i-1].W {
						t.Fatalf("row 2 chip %q overlaps previous: prev=%+v cur=%+v", lbl, row2[i-1], row2[i])
					}
				}
				// Verify column alignment between row 2 and row 1.
				if math.Abs(float64(row2[i].X-row1[i].X)) > 1.5 || math.Abs(float64(row2[i].W-row1[i].W)) > 1.5 {
					t.Fatalf("row 2 col %d (%q) not aligned with row 1 col %d: r1=%+v r2=%+v", i, lbl, i, row1[i], row2[i])
				}
			}

			// Verify clicking chips updates ExportFormat and WebP lossless note visibility.
			if err := tt.Click("WebP"); err != nil {
				t.Fatalf("click WebP: %v", err)
			}
			tt.Frame()
			if st.Settings.ExportFormat != ".webp" {
				t.Fatalf("expected ExportFormat=.webp, got %q", st.Settings.ExportFormat)
			}
			if !tt.HasText(tr.SetWebPLosslessNote) {
				t.Fatalf("expected WebP lossless note when .webp selected")
			}

			if err := tt.Click("HEIC"); err != nil {
				t.Fatalf("click HEIC: %v", err)
			}
			tt.Frame()
			if st.Settings.ExportFormat != ".heic" {
				t.Fatalf("expected ExportFormat=.heic, got %q", st.Settings.ExportFormat)
			}
			if tt.HasText(tr.SetWebPLosslessNote) {
				t.Fatalf("expected WebP lossless note hidden when .heic selected")
			}
		})
	}
}

func TestAboutCompleteFormatsAndInlineDiagnostics(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.LangZH, i18n.LangEN} {
		langName := "zh"
		if lang == i18n.LangEN {
			langName = "en"
		}
		t.Run(langName, func(t *testing.T) {
			cfgPath := filepath.Join(t.TempDir(), "settings.json")
			host := &fakeHost{}
			st := app.NewState(host)
			st.SettingsPath = cfgPath
			st.Lang = lang
			st.ThemeMode = app.ThemeDark
			st.SettingsOpen = true
			st.SettingsCat = app.SettingsAbout
			uiApp := NewAppUI(st)
			tt := myui.NewTester(uiApp.View, 1280, 800)
			tt.SetDark(true)
			tt.Advance(180 * time.Millisecond)
			tt.Frame()

			tr := uiApp.tr()
			panel, ok := tt.Find(tr.SettingsTitle)
			if !ok {
				t.Fatalf("missing settings panel")
			}

			// Idle update row must display AboutUpdateIdle on the left and NOT duplicate AboutCheckUpdateBtn as status text.
			idleRect, okIdle := tt.Find(tr.AboutUpdateIdle)
			checkBtnRect, okBtn := tt.Find(tr.AboutCheckUpdateBtn)
			if !okIdle || !okBtn {
				t.Fatalf("missing idle update row elements: idle=%v btn=%v texts=%v", okIdle, okBtn, tt.Texts())
			}
			if idleRect.X+idleRect.W > checkBtnRect.X {
				t.Fatalf("expected idle status left of check button: idle=%+v btn=%+v", idleRect, checkBtnRect)
			}
			checkBtnCount := 0
			for _, txt := range tt.Texts() {
				if txt == tr.AboutCheckUpdateBtn {
					checkBtnCount++
				}
				if strings.Contains(txt, "等 37") || strings.Contains(txt, "...") {
					t.Fatalf("About page contains forbidden abbreviation text %q", txt)
				}
			}
			// The single button contributes at most 2 entries (Row accessible Label + child Text);
			// duplicating it as the left status text would produce 3+.
			if checkBtnCount < 1 || checkBtnCount > 2 {
				t.Fatalf("expected AboutCheckUpdateBtn (%q) only on the action button (1..2 entries), got %d", tr.AboutCheckUpdateBtn, checkBtnCount)
			}

			// Verify ALL 37 viewing extensions and ALL 11 export extensions are present and stay within panel bounds.
			groups := app.SupportedFormatGroups()
			totalView := 0
			for _, g := range groups {
				totalView += len(g.Exts)
			}
			if totalView != 37 {
				t.Fatalf("expected 37 viewing extensions in SupportedFormatGroups, got %d", totalView)
			}
			exportExts := app.SupportedExportExts()
			if len(exportExts) != 11 {
				t.Fatalf("expected 11 export extensions in SupportedExportExts, got %d", len(exportExts))
			}

			wantFormatsTitle := fmt.Sprintf(tr.AboutFormatsTitleFmt, totalView)
			if !tt.HasText(wantFormatsTitle) {
				t.Fatalf("missing formats header %q", wantFormatsTitle)
			}
			wantExportTitle := fmt.Sprintf(tr.AboutFmtExportFmt, len(exportExts))
			if !tt.HasText(wantExportTitle) {
				t.Fatalf("missing export formats header %q", wantExportTitle)
			}

			// Count exact text occurrences: extensions that are in both viewing & export must appear twice!
			textCounts := make(map[string]int)
			for _, txt := range tt.Texts() {
				textCounts[txt]++
			}
			exportSet := make(map[string]bool, len(exportExts))
			for _, ext := range exportExts {
				exportSet[ext] = true
			}
			for _, g := range groups {
				for _, ext := range g.Exts {
					wantCount := 1
					if exportSet[ext] {
						wantCount = 2
					}
					if textCounts[ext] < wantCount {
						t.Fatalf("extension %q appeared %d times in About pane, want >= %d", ext, textCounts[ext], wantCount)
					}
					if r, ok := tt.Find(ext); ok {
						if r.X < panel.X || r.X+r.W > panel.X+panel.W-12 {
							t.Fatalf("format badge %q overflows panel right edge: badge=%+v panel=%+v", ext, r, panel)
						}
					}
				}
			}
			for _, ext := range exportExts {
				if textCounts[ext] < 1 {
					t.Fatalf("export extension %q missing from About pane", ext)
				}
			}

			// Scroll down to Card 3 (Runtime & Diagnostics) and exercise all 3 inline actions.
			cx := panel.X + panel.W*0.65
			cy := panel.Y + panel.H*0.55
			for i := 0; i < 16; i++ {
				tt.Scroll(cx, cy, 0, 120)
				tt.Frame()
			}

			for _, want := range []string{tr.AboutSecRuntime, tr.AboutEngineLabel, tr.AboutEngineVal, tr.AboutArchLabel, tr.AboutConfigLabel, tr.AboutLogsLabel, tr.AboutCopyInfoShort, tr.AboutRevealShort, tr.AboutOpenDirShort} {
				if !tt.HasText(want) {
					t.Fatalf("About Runtime card missing %q; got: %v", want, tt.Texts())
				}
			}

			if err := tt.Click(tr.AboutCopyInfoShort); err != nil {
				t.Fatalf("click %q: %v", tr.AboutCopyInfoShort, err)
			}
			tt.Frame()
			wantToast := fmt.Sprintf(tr.ToastCopiedFmt, "aicsiy "+app.VersionTag)
			if !tt.HasText(wantToast) {
				t.Fatalf("expected copy toast %q after clicking %q; texts=%v", wantToast, tr.AboutCopyInfoShort, tt.Texts())
			}

			if err := tt.Click(tr.AboutRevealShort); err != nil {
				t.Fatalf("click %q: %v", tr.AboutRevealShort, err)
			}
			tt.Frame()
			if host.revealedPath != cfgPath {
				t.Fatalf("expected ShowInFolder(%q), got %q", cfgPath, host.revealedPath)
			}

			if err := tt.Click(tr.AboutOpenDirShort); err != nil {
				t.Fatalf("click %q: %v", tr.AboutOpenDirShort, err)
			}
			tt.Frame()
			if host.revealedPath == "" || host.revealedPath == cfgPath {
				t.Fatalf("expected ShowInFolder(crashLogDir), got %q", host.revealedPath)
			}

			// Verify narrow window (540x420) keeps every wrapped format badge strictly inside panel bounds.
			ttNarrow := myui.NewTester(uiApp.View, 540, 420)
			ttNarrow.SetDark(true)
			ttNarrow.Advance(180 * time.Millisecond)
			ttNarrow.Frame()
			narrowPanel, okNP := ttNarrow.Find(tr.SettingsTitle)
			if !okNP {
				t.Fatalf("missing narrow settings panel")
			}
			for _, g := range groups {
				for _, ext := range g.Exts {
					if r, ok := ttNarrow.Find(ext); ok {
						if r.X < narrowPanel.X || r.X+r.W > narrowPanel.X+narrowPanel.W-8 {
							t.Fatalf("narrow About badge %q overflows panel bounds: badge=%+v panel=%+v", ext, r, narrowPanel)
						}
					}
				}
			}
		})
	}
}

// TestSettingsHIGVisualDump captures deterministic full-window PNGs of all Settings panes
// (General, Appearance, Viewing, Export, About, About scrolled) when AICSIY_DUMP_SETTINGS_HIG_SHOTS is set.
func TestSettingsHIGVisualDump(t *testing.T) {
	dir := os.Getenv("AICSIY_DUMP_SETTINGS_HIG_SHOTS")
	if dir == "" {
		t.Skip("set AICSIY_DUMP_SETTINGS_HIG_SHOTS to capture visual verification PNGs")
	}
	prefix := os.Getenv("AICSIY_SHOT_PREFIX")
	shotName := func(base string) string {
		if prefix == "" {
			return base
		}
		return prefix + "_" + base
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
		st.ThemeMode = app.ThemeDark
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

	capturePane := func(cat app.SettingsCat, filename string, scrollDown bool) {
		st, _, tt := newScene()
		st.SettingsOpen = true
		st.SettingsCat = cat
		for range 4 {
			tt.Advance(60 * time.Millisecond)
			tt.Frame()
		}
		if scrollDown {
			for i := 0; i < 16; i++ {
				tt.Scroll(760, 440, 0, 120)
				tt.Frame()
			}
		}
		dumpSettingsHIGPNG(t, tt, dir, shotName(filename))
	}

	capturePane(app.SettingsGeneral, "settings_general.png", false)
	capturePane(app.SettingsAppearance, "settings_appearance.png", false)
	capturePane(app.SettingsViewing, "settings_viewing.png", false)
	capturePane(app.SettingsViewing, "settings_viewing_scrolled.png", true)
	capturePane(app.SettingsExport, "settings_export.png", false)
	capturePane(app.SettingsAbout, "settings_about.png", false)
	capturePane(app.SettingsAbout, "settings_about_scrolled.png", true)
}

type fakeUpdateHost struct {
	fakeHost
	relaunchCount int
	quitCount     int
}

func (h *fakeUpdateHost) RelaunchApp() { h.relaunchCount++ }
func (h *fakeUpdateHost) QuitApp()     { h.quitCount++ }

func TestAboutGitHubStarAndEnhancedUpdaterControls(t *testing.T) {
	// 1. Default auto-check is strictly OFF; Star button lives ONLY in Settings -> About (not Command Palette).
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	t.Cleanup(app.FlushPendingSettings)
	updHost := &fakeUpdateHost{}
	st := app.NewState(updHost)
	st.LoadUserSettings(cfgPath, []string{"zh-Hans"})
	if st.Settings.AutoCheckUpdates {
		t.Fatalf("expected AutoCheckUpdates to default to false")
	}
	if st.Settings.IncludePrereleases {
		t.Fatalf("expected IncludePrereleases to default to false")
	}

	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 860)
	tr := uiApp.tr()

	// Command Palette must NOT include the GitHub Star button.
	st.PaletteOpen = true
	tt.Frame()
	if tt.HasText(tr.AboutStarGitHubBtn) {
		t.Fatalf("expected %q ONLY in Settings -> About, not in Command Palette", tr.AboutStarGitHubBtn)
	}
	st.PaletteOpen = false

	// Settings -> About shows "去 GitHub 给个 Star" + update controls.
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsAbout
	tt.Frame()
	if _, ok := tt.Find(tr.AboutStarGitHubBtn); !ok {
		t.Fatalf("missing %q button in Settings -> About", tr.AboutStarGitHubBtn)
	}
	if !tt.HasText(tr.AboutAutoUpdateTitle) || !tt.HasText(tr.AboutPrereleaseTitle) {
		t.Fatalf("missing update toggle rows in Settings -> About; texts=%v", tt.Texts())
	}

	// Toggle opt-in auto check & prerelease channel -> persists into settings.
	if err := tt.Click(tr.AboutAutoUpdateTitle); err != nil {
		t.Fatalf("click auto-update toggle: %v", err)
	}
	tt.Frame()
	if !st.Settings.AutoCheckUpdates {
		t.Fatalf("expected AutoCheckUpdates=true after click")
	}
	if err := tt.Click(tr.AboutPrereleaseTitle); err != nil {
		t.Fatalf("click prerelease toggle: %v", err)
	}
	tt.Frame()
	if !st.Settings.IncludePrereleases {
		t.Fatalf("expected IncludePrereleases=true after click")
	}

	// 2. Simulate downloaded portable update with verified checksum -> MUST ask for explicit user consent before replacing;
	//    clicking "暂不替换" cancels cleanly without replacing or relaunching.
	uiApp.updateMu.Lock()
	uiApp.updateChecked = true
	uiApp.updateManualCheck = true
	uiApp.updateInfo = platform.UpdateInfo{
		CurrentVersion:    "1.1.0",
		LatestVersion:     "1.2.0",
		LatestTag:         "v1.2.0",
		ReleaseName:       "aicsiy v1.2.0",
		ReleaseNotes:      "- Sharper icons\n- Enhanced updater",
		PublishedAt:       "2026-12-14",
		ReleaseURL:        "https://github.com/KHWLGH/aicsiy/releases/tag/v1.2.0",
		HasUpdate:         true,
		AssetName:         "aicsiy.exe",
		AssetURL:          "https://github.com/KHWLGH/aicsiy/releases/download/v1.2.0/aicsiy.exe",
		AssetSize:         17 * 1024 * 1024,
		AssetIsPortable:   true,
		ChecksumAssetName: "SHA256SUMS.txt",
		ChecksumURL:       "https://github.com/KHWLGH/aicsiy/releases/download/v1.2.0/SHA256SUMS.txt",
	}
	uiApp.updateDownloadedPath = filepath.Join(t.TempDir(), "aicsiy.exe")
	uiApp.updateMu.Unlock()
	tt.Frame()

	if !tt.HasText(tr.AboutReplaceLaterBtn) {
		t.Fatalf("expected explicit user-consent prompt after portable download, texts=%v", tt.Texts())
	}

	// When unsaved edits exist, clicking Replace & Relaunch must guard via Save Prompt BEFORE swapping executable.
	uiApp.Recipe.Exposure = 0.5
	uiApp.applyConsentedPortableUpdate(nil, updHost, uiApp.updateDownloadedPath)
	if uiApp.savePrompt != savePromptSwitch {
		t.Fatalf("expected unsaved edits to trigger savePromptSwitch before portable replace, got %v", uiApp.savePrompt)
	}
	if updHost.relaunchCount != 0 {
		t.Fatalf("expected unsaved edits guard to block immediate relaunch, got %d", updHost.relaunchCount)
	}
	uiApp.dismissSavePrompt()
	uiApp.Recipe.Reset()
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsAbout
	tt.Frame()

	if err := tt.Click(tr.AboutReplaceLaterBtn); err != nil {
		t.Fatalf("click %q: %v", tr.AboutReplaceLaterBtn, err)
	}
	tt.Frame()
	if updHost.relaunchCount != 0 {
		t.Fatalf("expected declining replacement not to relaunch, got %d", updHost.relaunchCount)
	}
	if uiApp.updateDownloadedPath != "" {
		t.Fatalf("expected declining replacement to clear downloaded prompt path")
	}

	// 2b. Non-portable installer download shows "Open File" (not in-place Replace),
	//     guards unsaved edits, launches installer, and quits cleanly so the installer can replace aicsiy.exe.
	installerPath := filepath.Join(t.TempDir(), "aicsiy-v1.2.0-windows-amd64-setup.exe")
	uiApp.updateMu.Lock()
	uiApp.updateInfo.AssetName = "aicsiy-v1.2.0-windows-amd64-setup.exe"
	uiApp.updateInfo.AssetIsPortable = false
	uiApp.updateDownloadedPath = installerPath
	uiApp.updateMu.Unlock()
	tt.Frame()
	if !tt.HasText(tr.AboutOpenFileBtn) {
		t.Fatalf("expected %q button for installer download, texts=%v", tr.AboutOpenFileBtn, tt.Texts())
	}

	origOpenLocal := openLocalUpdateFile
	t.Cleanup(func() { openLocalUpdateFile = origOpenLocal })
	var launchedPaths []string
	openLocalUpdateFile = func(p string) error {
		launchedPaths = append(launchedPaths, p)
		return nil
	}

	// Unsaved edits must prompt before launching the installer or quitting.
	uiApp.Recipe.Exposure = 0.4
	uiApp.launchDownloadedUpdate(nil, updHost, installerPath, uiApp.updateInfo)
	if uiApp.savePrompt != savePromptSwitch {
		t.Fatalf("expected unsaved edits to trigger savePromptSwitch before installer launch, got %v", uiApp.savePrompt)
	}
	if len(launchedPaths) != 0 || updHost.quitCount != 0 {
		t.Fatalf("expected unsaved edits guard to block installer launch/quit, launched=%v quit=%d", launchedPaths, updHost.quitCount)
	}
	uiApp.dismissSavePrompt()
	uiApp.Recipe.Reset()

	// Clean launch starts installer, clears downloaded path, and quits aicsiy.
	uiApp.launchDownloadedUpdate(nil, updHost, installerPath, uiApp.updateInfo)
	if len(launchedPaths) != 1 || launchedPaths[0] != installerPath {
		t.Fatalf("expected installer %q to be launched, got %v", installerPath, launchedPaths)
	}
	if updHost.quitCount != 1 {
		t.Fatalf("expected installer launch to quit running app once, got %d", updHost.quitCount)
	}
	if uiApp.updateDownloadedPath != "" {
		t.Fatalf("expected downloaded path to be cleared after installer launch")
	}

	// Non-installer archive (.zip) opens without quitting the app.
	zipPath := filepath.Join(t.TempDir(), "aicsiy-v1.2.0-windows-amd64-portable.zip")
	uiApp.launchDownloadedUpdate(nil, updHost, zipPath, uiApp.updateInfo)
	if len(launchedPaths) != 2 || launchedPaths[1] != zipPath {
		t.Fatalf("expected archive %q to be opened, got %v", zipPath, launchedPaths)
	}
	if updHost.quitCount != 1 {
		t.Fatalf("expected non-installer open not to quit app, got quitCount=%d", updHost.quitCount)
	}
}

func TestFormatReleaseNotesPreviewBilingual(t *testing.T) {
	raw := `This release brings **native Dark / Light** themes ([User Guide](https://example.com/guide)).

## Fixed

- **OpenEXR**: Fix ` + "`Carrots.exr`" + ` unpopulated alpha.

Full notes: [English](https://example.com/en)

<details>
<summary>简体中文更新日志 (1.1.1)</summary>

本版本修复 **OpenEXR 零值透明通道** 并优化更新日志预览（[使用手册](https://example.com/zh)）。

## 修复

- **OpenEXR 兼容**：修复 ` + "`Carrots.exr`" + ` 缩略图与主图全透明问题。

完整说明：[简体中文](https://example.com/zh)

</details>`

	zh := formatReleaseNotesPreview(raw, i18n.LangZH)
	if !strings.Contains(zh, "本版本修复 OpenEXR 零值透明通道") || !strings.Contains(zh, "修复") || !strings.Contains(zh, "Carrots.exr") {
		t.Fatalf("expected localized Chinese release notes preview, got %q", zh)
	}
	if strings.Contains(zh, "**") || strings.Contains(zh, "https://") || strings.Contains(zh, "<details>") || strings.Contains(zh, "完整说明：") {
		t.Fatalf("expected cleaned Markdown/HTML in Chinese preview, got %q", zh)
	}

	en := formatReleaseNotesPreview(raw, i18n.LangEN)
	if !strings.Contains(en, "This release brings native Dark / Light themes (User Guide).") || !strings.Contains(en, "Fixed") {
		t.Fatalf("expected cleaned English release notes preview, got %q", en)
	}
	if strings.Contains(en, "简体中文") || strings.Contains(en, "**") || strings.Contains(en, "https://") || strings.Contains(en, "Full notes:") {
		t.Fatalf("expected English preview without Chinese details block or raw Markdown, got %q", en)
	}
}

func TestAboutGitHubMirrorAndConnectionTestButton(t *testing.T) {
	origTestFn := testGitHubMirrorFn
	t.Cleanup(func() { testGitHubMirrorFn = origTestFn })

	probeDone := make(chan string, 4)
	testGitHubMirrorFn = func(_ context.Context, mirrorURL, _ string) platform.MirrorTestResult {
		probeDone <- mirrorURL
		if mirrorURL == "" {
			return platform.MirrorTestResult{
				OK:      true,
				Kind:    platform.MirrorTestDirect,
				Latency: 42 * time.Millisecond,
			}
		}
		if strings.Contains(mirrorURL, "fail.example") {
			return platform.MirrorTestResult{
				OK:      false,
				Kind:    platform.MirrorTestMirror,
				Latency: 120 * time.Millisecond,
				Mirror:  mirrorURL,
				Err:     "HTTP 502",
			}
		}
		return platform.MirrorTestResult{
			OK:      true,
			Kind:    platform.MirrorTestMirror,
			Latency: 68 * time.Millisecond,
			Mirror:  mirrorURL,
		}
	}

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.ThemeMode = app.ThemeDark
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsAbout
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 900)
	tt.SetDark(true)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()

	tr := uiApp.tr()
	if !tt.HasText(tr.AboutMirrorTitle) {
		t.Fatalf("missing mirror row title %q", tr.AboutMirrorTitle)
	}
	if inpInfo, ok := tt.AccessByRole(myui.RoleTextField, tr.AboutMirrorTitle); !ok {
		t.Fatalf("missing mirror text field labeled %q", tr.AboutMirrorTitle)
	} else {
		if inpInfo.Bounds.H < 28 {
			t.Fatalf("mirror input height %.1f too short (causes glyph bottom clipping); want >= 28", inpInfo.Bounds.H)
		}
		if !strings.Contains(inpInfo.Placeholder, "{url}") || strings.Contains(strings.ToLower(inpInfo.Placeholder), "ghfast") {
			t.Fatalf("unexpected mirror placeholder %q: want format-only hint without third-party proxy domain", inpInfo.Placeholder)
		}
	}
	if _, ok := tt.Find(tr.AboutMirrorTestBtn); !ok {
		t.Fatalf("missing test connection button %q", tr.AboutMirrorTestBtn)
	}
	if dumpDir := os.Getenv("AICSIY_DUMP_SETTINGS_HIG_SHOTS"); dumpDir != "" {
		dumpSettingsHIGPNG(t, tt, dumpDir, "about_mirror_empty_zh.png")
	}

	// 1. Clicking Test Connection with blank mirror tests direct GitHub.
	if err := tt.Click(tr.AboutMirrorTestBtn); err != nil {
		t.Fatalf("click test button: %v", err)
	}
	select {
	case got := <-probeDone:
		if got != "" {
			t.Fatalf("expected direct probe with empty mirror, got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for direct connection test")
	}
	time.Sleep(15 * time.Millisecond)
	tt.Frame()
	wantDirect := fmt.Sprintf(tr.AboutMirrorDirectOKFmt, 42)
	if !tt.HasText(wantDirect) {
		t.Fatalf("expected direct OK status %q, got texts=%v", wantDirect, tt.Texts())
	}

	// 2. Typing a custom mirror and clicking Test Connection normalizes, persists, and reports latency.
	uiApp.updateMirrorDraft = "mirror.example.com"
	tt.Frame()
	if err := tt.Click(tr.AboutMirrorTestBtn); err != nil {
		t.Fatalf("click test button for custom mirror: %v", err)
	}
	select {
	case got := <-probeDone:
		if got != "https://mirror.example.com/" {
			t.Fatalf("expected normalized https://mirror.example.com/, got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for custom mirror probe")
	}
	time.Sleep(15 * time.Millisecond)
	tt.Frame()
	if st.Settings.GitHubMirrorURL != "https://mirror.example.com/" {
		t.Fatalf("expected persisted GitHubMirrorURL=https://mirror.example.com/, got %q", st.Settings.GitHubMirrorURL)
	}
	wantProxy := fmt.Sprintf(tr.AboutMirrorProxyOKFmt, 68)
	if !tt.HasText(wantProxy) {
		t.Fatalf("expected proxy OK status %q, got texts=%v", wantProxy, tt.Texts())
	}
	if dumpDir := os.Getenv("AICSIY_DUMP_SETTINGS_HIG_SHOTS"); dumpDir != "" {
		dumpSettingsHIGPNG(t, tt, dumpDir, "about_mirror_filled_zh.png")
	}

	// 3. Invalid plain http:// mirror shows inline validation error without firing network request.
	uiApp.updateMirrorDraft = "http://insecure.example/"
	tt.Frame()
	if err := tt.Click(tr.AboutMirrorTestBtn); err != nil {
		t.Fatalf("click test button for invalid mirror: %v", err)
	}
	tt.Frame()
	if !tt.HasText(tr.AboutMirrorInvalidErr) {
		t.Fatalf("expected inline validation error %q, got texts=%v", tr.AboutMirrorInvalidErr, tt.Texts())
	}
	select {
	case unexpected := <-probeDone:
		t.Fatalf("expected no network probe for invalid http mirror, got %q", unexpected)
	default:
	}

	// 4. Failing mirror probe shows failure reason.
	uiApp.updateMirrorDraft = "https://fail.example/"
	tt.Frame()
	if err := tt.Click(tr.AboutMirrorTestBtn); err != nil {
		t.Fatalf("click test button for failing mirror: %v", err)
	}
	select {
	case <-probeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for failing mirror probe")
	}
	time.Sleep(15 * time.Millisecond)
	tt.Frame()
	wantFail := fmt.Sprintf(tr.AboutMirrorTestFailFmt, "HTTP 502")
	if !tt.HasText(wantFail) {
		t.Fatalf("expected failure status %q, got texts=%v", wantFail, tt.Texts())
	}

	// 5. Clicking Clear resets draft, persisted setting, and test feedback cleanly.
	if err := tt.Click(tr.AboutMirrorClearBtn); err != nil {
		t.Fatalf("click clear button: %v", err)
	}
	tt.Frame()
	if uiApp.updateMirrorDraft != "" || st.Settings.GitHubMirrorURL != "" || tt.HasText(wantFail) {
		t.Fatalf("expected Clear to reset draft/setting/status, draft=%q setting=%q", uiApp.updateMirrorDraft, st.Settings.GitHubMirrorURL)
	}
}

func TestUIScaleSettingsPresetsCustomInputAndCanvasInvariance(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	t.Cleanup(app.FlushPendingSettings)
	st := app.NewState(&fakeHost{})
	st.LoadUserSettings(cfgPath, []string{"zh-Hans"})
	st.ThemeMode = app.ThemeDark
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsAppearance

	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	for range 3 {
		tt.Advance(60 * time.Millisecond)
		tt.Frame()
	}

	tr := uiApp.tr()
	baseNavRect, ok := tt.Find(tr.CatAppearance)
	if !ok {
		t.Fatalf("missing Appearance nav item %q", tr.CatAppearance)
	}

	// 1. Clicking presets updates setting, persists, and scales rendered chrome in window DIPs.
	for _, tc := range []struct {
		pct   int
		label string
	}{
		{90, "90%"},
		{110, "110%"},
		{125, "125%"},
		{150, "150%"},
		{100, "100%"},
	} {
		if err := tt.Click(tc.label); err != nil {
			t.Fatalf("click preset %q at target %d%%: %v", tc.label, tc.pct, err)
		}
		tt.Frame()
		tt.Advance(60 * time.Millisecond)
		tt.Frame()
		if st.Settings.UIScale != tc.pct {
			t.Fatalf("after clicking %s: UIScale=%d, want %d", tc.label, st.Settings.UIScale, tc.pct)
		}
		navRect, okNav := tt.Find(tr.CatAppearance)
		if !okNav {
			t.Fatalf("missing Appearance nav item after scaling to %d%%", tc.pct)
		}
		wantH := baseNavRect.H * float32(tc.pct) / 100.0
		if math.Abs(float64(navRect.H-wantH)) > 1.5 {
			t.Fatalf("at %d%% UI scale: nav item height=%.2f, want ~%.2f (base=%.2f)", tc.pct, navRect.H, wantH, baseNavRect.H)
		}
	}

	// Persist check after preset change to 125% and back via stepper.
	if err := tt.Click(tr.UIScaleIncreaseTip); err != nil {
		t.Fatalf("click increase stepper: %v", err)
	}
	tt.Frame()
	if st.Settings.UIScale != 105 {
		t.Fatalf("after +5 stepper from 100%%: got %d, want 105", st.Settings.UIScale)
	}
	if err := tt.Click(tr.UIScaleDecreaseTip); err != nil {
		t.Fatalf("click decrease stepper: %v", err)
	}
	tt.Frame()
	if st.Settings.UIScale != 100 {
		t.Fatalf("after -5 stepper from 105%%: got %d, want 100", st.Settings.UIScale)
	}

	findScaleInput := func() myui.Rect {
		t.Helper()
		var best myui.Rect
		found := false
		for _, info := range tt.AccessAll() {
			if info.Name != tr.SetUIScaleCustomTitle || info.Bounds.W <= 0 || info.Bounds.H <= 0 {
				continue
			}
			if !found || info.Bounds.X > best.X {
				best = info.Bounds
				found = true
			}
		}
		if !found {
			t.Fatalf("missing custom UI scale input %q", tr.SetUIScaleCustomTitle)
		}
		return best
	}

	replaceScaleInput := func(text string) {
		t.Helper()
		r := findScaleInput()
		tt.ClickAt(r.X+r.W*0.5, r.Y+r.H*0.5)
		tt.Frame()
		tt.Key(myui.Cmd, myui.KeyA)
		tt.Type(text)
		tt.Frame()
	}

	// 2. Typing mid-keystroke does NOT apply until Enter or blur.
	replaceScaleInput("115")
	if st.Settings.UIScale != 100 {
		t.Fatalf("custom scale must not apply mid-keystroke, got %d", st.Settings.UIScale)
	}
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if st.Settings.UIScale != 115 {
		t.Fatalf("after Enter on 115: got %d, want 115", st.Settings.UIScale)
	}

	// 3. Suffix '%' + blur commits cleanly.
	replaceScaleInput("135%")
	if st.Settings.UIScale != 115 {
		t.Fatalf("135%% must not apply before blur/Enter, got %d", st.Settings.UIScale)
	}
	if err := tt.Click(tr.SetUIScaleTitle); err != nil {
		t.Fatalf("blur click failed: %v", err)
	}
	tt.Frame()
	if st.Settings.UIScale != 135 {
		t.Fatalf("after blur on 135%%: got %d, want 135", st.Settings.UIScale)
	}

	// 4. Invalid text reverts cleanly without mutating scale.
	replaceScaleInput("abc")
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if st.Settings.UIScale != 135 || uiApp.uiScaleDraft != "135" {
		t.Fatalf("invalid input should revert to 135: UIScale=%d draft=%q", st.Settings.UIScale, uiApp.uiScaleDraft)
	}

	// 5. Out-of-bounds values clamp to [75, 200].
	replaceScaleInput("300")
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if st.Settings.UIScale != 200 {
		t.Fatalf("300 should clamp to 200, got %d", st.Settings.UIScale)
	}
	replaceScaleInput("40")
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if st.Settings.UIScale != 75 {
		t.Fatalf("40 should clamp to 75, got %d", st.Settings.UIScale)
	}

	// 6. Inline reset button restores 100%.
	if err := tt.Click(tr.UIScaleResetBtn); err != nil {
		t.Fatalf("click inline reset button: %v", err)
	}
	tt.Frame()
	if st.Settings.UIScale != 100 {
		t.Fatalf("after inline reset: got %d, want 100", st.Settings.UIScale)
	}

	// 7. Command Palette UI Scale commands work and persist.
	st.SettingsOpen = false
	uiApp.setPaletteOpen(true)
	tt.Frame()
	if err := tt.Click(tr.CmdUIScaleUp); err != nil {
		t.Fatalf("click palette %q: %v", tr.CmdUIScaleUp, err)
	}
	tt.Frame()
	if st.Settings.UIScale != 110 {
		t.Fatalf("after palette UI Scale Up from 100%%: got %d, want 110", st.Settings.UIScale)
	}
	app.FlushPendingSettings()
	if reloaded := app.LoadSettings(cfgPath); reloaded.UIScale != 110 {
		t.Fatalf("expected persisted UIScale=110, got %d", reloaded.UIScale)
	}

	uiApp.setPaletteOpen(true)
	tt.Frame()
	if err := tt.Click(tr.CmdUIScaleDown); err != nil {
		t.Fatalf("click palette %q: %v", tr.CmdUIScaleDown, err)
	}
	tt.Frame()
	if st.Settings.UIScale != 100 {
		t.Fatalf("after palette UI Scale Down from 110%%: got %d, want 100", st.Settings.UIScale)
	}

	uiApp.setPaletteOpen(true)
	tt.Frame()
	if err := tt.Click(tr.CmdUIScaleUp); err != nil {
		t.Fatalf("click palette %q second time: %v", tr.CmdUIScaleUp, err)
	}
	tt.Frame()
	uiApp.setPaletteOpen(true)
	uiApp.paletteQuery = "界面缩放"
	tt.Frame()
	if err := tt.Click(tr.CmdUIScaleReset); err != nil {
		t.Fatalf("click palette %q: %v", tr.CmdUIScaleReset, err)
	}
	tt.Frame()
	if st.Settings.UIScale != 100 {
		t.Fatalf("after palette UI Scale Reset: got %d, want 100", st.Settings.UIScale)
	}

	// 8. Settings "Reset to Defaults" resets UIScale to 100%.
	st.Settings.UIScale = 150
	st.SettingsOpen = true
	tt.Frame()
	if err := tt.Click(tr.SetResetDefaults); err != nil {
		t.Fatalf("click %q: %v", tr.SetResetDefaults, err)
	}
	tt.Frame()
	if st.Settings.UIScale != 100 {
		t.Fatalf("after Settings Reset Defaults: got %d, want 100", st.Settings.UIScale)
	}

	// 9. Main canvas physical pixel invariance across hostScale=1.0 (sub-1.0 effective scales 0.75 & 0.90)
	//    and hostScale=1.10 (the exact custom 110% Windows DPI reported in Issue #3).
	imgPath := filepath.Join(t.TempDir(), "canvas_invariance.png")
	const imgW, imgH = 1200, 800
	writeTestPNG(t, imgPath, imgW, imgH, color.RGBA{R: 60, G: 120, B: 180, A: 255})

	for _, hostScale := range []float32{1.0, 1.10} {
		t.Run(fmt.Sprintf("hostScale=%.2f", hostScale), func(t *testing.T) {
			cst := app.NewState(&fakeHost{})
			cst.SettingsPath = filepath.Join(t.TempDir(), "settings.json")
			cst.Lang = i18n.LangZH
			cst.ThemeMode = app.ThemeDark
			cst.SidebarOpen = false
			if err := cst.OpenPath(imgPath); err != nil {
				t.Fatalf("OpenPath: %v", err)
			}
			waitReady(t, cst)

			cui := NewAppUI(cst)
			var lastDst myui.Rect
			var lastPScale float32
			origHook := cui.drawImageHook
			cui.drawImageHook = func(p *myui.Painter, dst myui.Rect, asset *decoder.Asset) {
				lastDst = dst
				lastPScale = p.Scale()
				origHook(p, dst, asset)
			}
			ctt := myui.NewTester(cui.View, 1280, 800)
			ctt.SetScale(hostScale)
			ctt.SetDark(true)
			for range 3 {
				ctt.Advance(60 * time.Millisecond)
				ctt.Frame()
			}

			// 9a. 1:1 Actual Size stays physically 1200px wide & 100% across 75..150% UI scales.
			cst.Viewport.SetActualSize(-1, -1, cst.StageW, cst.StageH, imgW, imgH, cst.ActiveInsets())
			for _, pct := range []int{75, 90, 100, 110, 125, 150} {
				cst.Settings.UIScale = pct
				for range 3 {
					ctt.Frame()
				}
				wantPScale := hostScale * float32(pct) / 100.0
				if math.Abs(float64(lastPScale-wantPScale)) > 0.01 {
					t.Fatalf("1:1 at UI=%d%%: p.Scale()=%.3f, want %.3f", pct, lastPScale, wantPScale)
				}
				physW := lastDst.W * lastPScale
				if math.Abs(float64(physW-imgW)) > 1.5 {
					t.Fatalf("1:1 at UI=%d%%: physical width=%.2f, want %d (dst.W=%.2f pScale=%.3f)", pct, physW, imgW, lastDst.W, lastPScale)
				}
				if gotPct := cst.Viewport.Percent(cst.StageW, cst.StageH, imgW, imgH, cst.ActiveInsets()); gotPct != 100 {
					t.Fatalf("1:1 at UI=%d%%: viewport percent=%d, want 100", pct, gotPct)
				}
			}

			// 9b. Manual 200% zoom + non-zero pan preserves 200% and physical image width across 100 -> 125 -> 90.
			cst.Settings.UIScale = 100
			for range 3 {
				ctt.Frame()
			}
			insets := cst.ActiveInsets()
			cst.Viewport.SetScaleContinuous(-1, -1, cst.StageW, cst.StageH, imgW, imgH, 2.0*cst.Viewport.ActualScale(), false, insets)
			cst.Viewport.Pan(40, -20, cst.StageW, cst.StageH, imgW, imgH, insets)
			for _, pct := range []int{100, 125, 90} {
				cst.Settings.UIScale = pct
				for range 3 {
					ctt.Frame()
				}
				physW := lastDst.W * lastPScale
				if math.Abs(float64(physW-imgW*2)) > 1.5 {
					t.Fatalf("200%% at UI=%d%%: physical width=%.2f, want %d (dst.W=%.2f pScale=%.3f)", pct, physW, imgW*2, lastDst.W, lastPScale)
				}
				if gotPct := cst.Viewport.Percent(cst.StageW, cst.StageH, imgW, imgH, cst.ActiveInsets()); gotPct != 200 {
					t.Fatalf("200%% at UI=%d%%: viewport percent=%d, want 200", pct, gotPct)
				}
			}

			// 9c. Fit mode with sidebar open at 125% and 150% UI scale stays strictly inside safe area.
			cst.SidebarOpen = true
			cst.Viewport.Fit()
			for _, pct := range []int{125, 150} {
				cst.Settings.UIScale = pct
				for range 6 {
					ctt.Advance(60 * time.Millisecond)
					ctt.Frame()
				}
				z := float32(pct) / 100.0
				winDst := myui.Rect{X: lastDst.X * z, Y: lastDst.Y * z, W: lastDst.W * z, H: lastDst.H * z}
				if winDst.Y < topBarHeight*z-1.0 {
					t.Fatalf("Fit at UI=%d%%: image top %.2f overlaps top bar %.2f", pct, winDst.Y, topBarHeight*z)
				}
				if winDst.Y+winDst.H > 800-bottomBarHeight*z+1.0 {
					t.Fatalf("Fit at UI=%d%%: image bottom %.2f overlaps bottom bar %.2f", pct, winDst.Y+winDst.H, 800-bottomBarHeight*z)
				}
				wantRightEdge := 1280 - responsiveDrawerWidth(1280/z)*z
				if winDst.X+winDst.W > wantRightEdge+1.5 {
					t.Fatalf("Fit at UI=%d%%: image right %.2f overlaps right drawer %.2f", pct, winDst.X+winDst.W, wantRightEdge)
				}
			}
		})
	}
}

func TestAutoUpdateBackgroundFailureIsSilent(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	t.Cleanup(app.FlushPendingSettings)
	updHost := &fakeUpdateHost{}
	st := app.NewState(updHost)
	st.LoadUserSettings(cfgPath, []string{"zh-Hans"})

	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 860)
	tr := uiApp.tr()

	st.SettingsOpen = true
	st.SettingsCat = app.SettingsAbout
	tt.Frame()

	// Case 1: Background check failure from idle stays completely silent.
	const timeoutMsg = "context deadline exceeded"
	uiApp.updateChecking = true
	uiApp.finishUpdateCheck(false, platform.UpdateInfo{}, errors.New(timeoutMsg), time.Now().Unix())
	tt.Frame()
	if uiApp.updateErr != "" {
		t.Fatalf("expected background failure to leave updateErr empty, got %q", uiApp.updateErr)
	}
	if uiApp.updateChecked {
		t.Fatal("expected background failure to leave updateChecked false")
	}
	if st.Settings.LastUpdateCheckUnix != 0 {
		t.Fatalf("expected failed background check not to update LastUpdateCheckUnix, got %d", st.Settings.LastUpdateCheckUnix)
	}
	if !tt.HasText(tr.AboutUpdateIdle) {
		t.Fatalf("expected idle status %q after silent background failure, got texts=%v", tr.AboutUpdateIdle, tt.Texts())
	}
	if tt.HasText(fmt.Sprintf(tr.AboutUpdateErrFmt, timeoutMsg)) {
		t.Fatalf("expected no red error message after silent background failure, got texts=%v", tt.Texts())
	}

	// Case 2: Manual check failure surfaces the error message as expected.
	uiApp.updateChecking = true
	uiApp.finishUpdateCheck(true, platform.UpdateInfo{}, errors.New(timeoutMsg), time.Now().Unix())
	tt.Frame()
	if uiApp.updateErr != timeoutMsg {
		t.Fatalf("expected manual failure updateErr=%q, got %q", timeoutMsg, uiApp.updateErr)
	}
	if !uiApp.updateChecked {
		t.Fatal("expected manual failure to set updateChecked true")
	}
	if !tt.HasText(fmt.Sprintf(tr.AboutUpdateErrFmt, timeoutMsg)) {
		t.Fatalf("expected error text %q after manual failure, got texts=%v", fmt.Sprintf(tr.AboutUpdateErrFmt, timeoutMsg), tt.Texts())
	}

	// Case 3: Background failure after a prior successful check preserves the prior state & timestamp.
	uiApp.finishUpdateCheck(false, platform.UpdateInfo{LatestVersion: "9.9.9", LatestTag: "v9.9.9", HasUpdate: true}, nil, 1700000000)
	uiApp.finishUpdateCheck(false, platform.UpdateInfo{}, errors.New("offline"), 1700009999)
	tt.Frame()
	if uiApp.updateErr != "" {
		t.Fatalf("expected background failure not to set updateErr after prior success, got %q", uiApp.updateErr)
	}
	if !uiApp.updateChecked || !uiApp.updateInfo.HasUpdate {
		t.Fatalf("expected prior successful update state preserved, got checked=%v info=%+v", uiApp.updateChecked, uiApp.updateInfo)
	}
	if st.Settings.LastUpdateCheckUnix != 1700000000 {
		t.Fatalf("expected LastUpdateCheckUnix preserved at 1700000000, got %d", st.Settings.LastUpdateCheckUnix)
	}
}
