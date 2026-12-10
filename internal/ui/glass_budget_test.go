package ui

import (
	"fmt"
	"image/color"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

// TestDesktopRadiusScaleAndConcentricity enforces the unified Studio Desktop corner radius scale
// (6 / 8 / 10) and strict concentricity (innerR == outerR - pad) across all owned chrome surfaces.
func TestDesktopRadiusScaleAndConcentricity(t *testing.T) {
	if RadiusControl != 6 || RadiusInput != 6 || RadiusContainer != 8 || RadiusModal != 10 {
		t.Fatalf("unexpected desktop radius scale: control=%.0f input=%.0f container=%.0f modal=%.0f",
			RadiusControl, RadiusInput, RadiusContainer, RadiusModal)
	}

	checks := []struct {
		name           string
		outer, pad, in float32
	}{
		{"minimap", minimapOuterRadius, minimapPadding, minimapInnerRadius},
		{"contextMenu", ctxMenuPanelRadius, ctxMenuPanelPad, ctxMenuItemRadius},
		{"settingsSeg", settingsSegTrackRad, settingsSegTrackPad, settingsSegThumbRad},
		{"settingsSwatch", settingsSwatchCardRad, settingsSwatchCardPad, settingsSwatchPrevRad},
		{"palette", palettePanelRadius, paletteListPad, paletteRowRadius},
		{"saveSheet", saveSheetRadius, saveSheetPad, saveRowRadius},
	}
	for _, tc := range checks {
		if tc.in != tc.outer-tc.pad {
			t.Errorf("%s breaks concentricity: inner=%.1f != outer(%.1f)-pad(%.1f)", tc.name, tc.in, tc.outer, tc.pad)
		}
		if tc.outer > RadiusModal {
			t.Errorf("%s outer radius %.1f exceeds desktop modal ceiling %.1f", tc.name, tc.outer, RadiusModal)
		}
	}
	if settingsPanelRadius != RadiusModal || palettePanelRadius != RadiusModal || saveSheetRadius != RadiusModal {
		t.Fatalf("modal radii must unify at RadiusModal(%.0f): settings=%.0f palette=%.0f save=%.0f",
			RadiusModal, settingsPanelRadius, palettePanelRadius, saveSheetRadius)
	}
	if topBarBtnRadius != RadiusControl || bottomDockBtnRadius != RadiusControl || filmstripThumbRadius != RadiusControl {
		t.Fatalf("control radii must unify at RadiusControl(%.0f): topBtn=%.0f dockBtn=%.0f thumb=%.0f",
			RadiusControl, topBarBtnRadius, bottomDockBtnRadius, filmstripThumbRadius)
	}
}

// TestZeroJumpDesktopAcrylicAndNoSquareRefraction verifies:
//  1. Zero square-box Liquid Glass lens refraction shaders run in any workspace or zoom level.
//  2. Desktop Frosted Acrylic stays permanently active across docks, filmstrip, Welcome, Settings,
//     Gallery, and Command Palette (zero state jumping between Fit and Zoom), and cleanly degrades
//     to 0 acrylic blur surfaces when Reduce Transparency is enabled.
func TestZeroJumpDesktopAcrylicAndNoSquareRefraction(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for i := 0; i < 3; i++ {
		p := filepath.Join(dir, fmt.Sprintf("%02d_scene.png", i+1))
		writeTestPNG(t, p, 900, 600, color.RGBA{R: 70 + uint8(i*40), G: 130, B: 195, A: 255})
		paths = append(paths, p)
	}

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.SetBgStyle(app.BgDarkroom)
	st.Settings.ShowFilmstrip = true
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})

	const winW, winH = 1280, 800
	tt := myui.NewTester(uiApp.View, winW, winH)
	tt.SetDark(true)
	settle := func() {
		tt.Frame()
		tt.Advance(240 * time.Millisecond)
		tt.Frame()
	}

	// 1. Welcome screen -> 0 square refraction, >=1 frosted acrylic welcome console
	settle()
	if uiApp.LastFrameGlassCount() != 0 || uiApp.LastFrameAcrylicCount() == 0 {
		t.Fatalf("Welcome expected 0 refraction and >=1 acrylic: glass=%d acrylic=%d",
			uiApp.LastFrameGlassCount(), uiApp.LastFrameAcrylicCount())
	}

	// 2. Fit Inspect vs 300% Zoomed Inspect -> identical acrylic surface count (zero jumping!) and 0 square refraction
	if !st.OpenPaths(paths) {
		t.Fatal("OpenPaths failed")
	}
	waitReady(t, st)
	settle()
	fitAcrylic := uiApp.LastFrameAcrylicCount()
	if uiApp.LastFrameGlassCount() != 0 || fitAcrylic < 2 {
		t.Fatalf("Fit Inspect expected 0 refraction and >=2 acrylic (dock+filmstrip): glass=%d acrylic=%d",
			uiApp.LastFrameGlassCount(), fitAcrylic)
	}

	st.Viewport.SetScaleContinuous(-1, -1, winW, winH, 900, 600, 3.0, false, st.ActiveInsets())
	settle()
	zoomAcrylic := uiApp.LastFrameAcrylicCount()
	if uiApp.LastFrameGlassCount() != 0 || zoomAcrylic != fitAcrylic {
		t.Fatalf("Zoomed Inspect must stay consistent without material jumping: fitAcrylic=%d zoomAcrylic=%d glass=%d",
			fitAcrylic, zoomAcrylic, uiApp.LastFrameGlassCount())
	}
	st.Viewport.Fit()
	settle()

	// 3. Full-window Settings, full-window Gallery, and Command Palette -> 0 square refraction, consistent acrylic shell
	for _, tc := range []struct {
		name string
		set  func(bool)
		minA int
	}{
		{"Settings", func(v bool) { st.SettingsOpen = v }, 2}, // top bar + docked left rail
		{"Gallery", func(v bool) { st.GalleryOpen = v }, 1},   // top bar
		{"Palette", func(v bool) { st.PaletteOpen = v }, fitAcrylic + 1},
	} {
		tc.set(true)
		settle()
		if uiApp.LastFrameGlassCount() != 0 || uiApp.LastFrameAcrylicCount() < tc.minA {
			t.Fatalf("%s expected frosted acrylic (>=%d) and 0 refraction: glass=%d acrylic=%d",
				tc.name, tc.minA, uiApp.LastFrameGlassCount(), uiApp.LastFrameAcrylicCount())
		}
		tc.set(false)
	}

	// 4. Quick Edit Adjust / Crop / Annotate -> 0 square refraction, consistent acrylic consoles
	for _, tab := range []app.EditTab{app.EditTabAdjust, app.EditTabCrop, app.EditTabAnnotate} {
		st.SetEditTab(tab)
		settle()
		if uiApp.LastFrameGlassCount() != 0 || uiApp.LastFrameAcrylicCount() == 0 {
			t.Fatalf("EditTab(%v) expected 0 square refraction and >=1 acrylic: glass=%d acrylic=%d",
				tab, uiApp.LastFrameGlassCount(), uiApp.LastFrameAcrylicCount())
		}
	}
	st.ExitQuickEdit()
	settle()

	// 5. ReduceTransparency cleanly suppresses all frosted acrylic blur passes
	st.Settings.ReduceTransparency = true
	settle()
	if uiApp.LastFrameAcrylicCount() != 0 || uiApp.LastFrameGlassCount() != 0 {
		t.Fatalf("ReduceTransparency must suppress all acrylic & refraction passes: acrylic=%d glass=%d",
			uiApp.LastFrameAcrylicCount(), uiApp.LastFrameGlassCount())
	}
}

// TestSettingsAccentColorFollowSystemAndCustom verifies Settings -> Appearance Accent Color
// supports strictly Follow System and Custom (swatch & hex) and updates live theme tokens.
func TestSettingsAccentColorFollowSystemAndCustom(t *testing.T) {
	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsAppearance
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	tt.Frame()

	tr := uiApp.tr()
	if st.Settings.AccentMode != app.AccentSystem {
		t.Fatalf("expected default AccentSystem, got %v", st.Settings.AccentMode)
	}
	if !tt.HasText(tr.SetSecAccent) || !tt.HasText(tr.AccentOptSystem) || !tt.HasText(tr.AccentOptCustom) {
		t.Fatalf("Settings Appearance missing Accent Color controls: %v", tt.Texts())
	}

	// Switch to Custom and choose Violet (#8B5CF6)
	if err := tt.Click(tr.AccentOptCustom); err != nil {
		t.Fatalf("click %q: %v", tr.AccentOptCustom, err)
	}
	tt.Frame()
	if st.Settings.AccentMode != app.AccentCustom {
		t.Fatalf("expected AccentCustom after clicking %q", tr.AccentOptCustom)
	}
	if err := tt.Click("暮紫"); err != nil {
		t.Fatalf("click Violet swatch: %v", err)
	}
	tt.Frame()
	if st.Settings.AccentColor != "#8B5CF6" {
		t.Fatalf("expected AccentColor=#8B5CF6, got %q", st.Settings.AccentColor)
	}
	if ColorAccentCyan != myui.Hex("#8B5CF6") && uiApp.theme.Accent != ColorAccentCyan {
		t.Fatalf("expected live theme accent synced to Violet, got ColorAccentCyan=%v theme=%v", ColorAccentCyan, uiApp.theme.Accent)
	}
	if ColorAccentCyan.R < 130 || ColorAccentCyan.B < 230 {
		t.Fatalf("expected violet accent RGB, got %v", ColorAccentCyan)
	}

	// Switch back to Follow System -> falls back cleanly to default ice-cyan in headless tester
	if err := tt.Click(tr.AccentOptSystem); err != nil {
		t.Fatalf("click %q: %v", tr.AccentOptSystem, err)
	}
	tt.Frame()
	if st.Settings.AccentMode != app.AccentSystem {
		t.Fatalf("expected AccentSystem after switching back")
	}
	if ColorAccentCyan != myui.Hex(app.DefaultAccentHex) {
		t.Fatalf("expected default ice-cyan fallback under Follow System without OS accent, got %v", ColorAccentCyan)
	}
}

// TestCrossPlatformMacOSLookChromeAndShortcuts verifies AICSIY_LOOK=macos adapts window chrome,
// platform typography, and ⌘ shortcut tooltips cleanly without breaking Windows/Linux behavior.
func TestCrossPlatformMacOSLookChromeAndShortcuts(t *testing.T) {
	t.Setenv("AICSIY_LOOK", "macos")
	if ActiveLook() != LookMacOS {
		t.Fatalf("expected LookMacOS with AICSIY_LOOK=macos, got %v", ActiveLook())
	}
	if cmdKeySymbol() != "⌘" {
		t.Fatalf("expected ⌘ command symbol on macOS, got %q", cmdKeySymbol())
	}
	if th := DarkroomTheme(); !strings.Contains(th.Font, "SF Pro") {
		t.Fatalf("expected macOS SF Pro font stack, got %q", th.Font)
	}

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()

	tr := uiApp.tr()
	if _, found := tt.Find(tr.WinClose); found {
		t.Fatalf("LookMacOS must not render Windows-style right-side close button")
	}
	if got := uiApp.tipSC(tr.SettingsTip, app.ShortcutSettings); !strings.Contains(got, "⌘,") || strings.Contains(got, "Ctrl+") {
		t.Fatalf("LookMacOS tooltip must format ⌘ shortcuts instead of Ctrl+: got %q", got)
	}
	if got := uiApp.tipSC(tr.CopyRecipeTip, app.ShortcutCopyRecipe); !strings.Contains(got, "⇧⌘C") {
		t.Fatalf("LookMacOS Shift+Cmd tooltip expected ⇧⌘C, got %q", got)
	}
}
