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
	}
	for _, tc := range checks {
		if tc.in != tc.outer-tc.pad {
			t.Errorf("%s breaks concentricity: inner=%.1f != outer(%.1f)-pad(%.1f)", tc.name, tc.in, tc.outer, tc.pad)
		}
		if tc.outer > RadiusModal {
			t.Errorf("%s outer radius %.1f exceeds desktop modal ceiling %.1f", tc.name, tc.outer, RadiusModal)
		}
	}
	if palettePanelRadius != RadiusModal || saveSheetRadius != RadiusModal {
		t.Fatalf("modal radii must unify at RadiusModal(%.0f): palette=%.0f save=%.0f",
			RadiusModal, palettePanelRadius, saveSheetRadius)
	}
	if topBarBtnRadius != RadiusControl || bottomDockBtnRadius != RadiusControl || filmstripThumbRadius != RadiusControl {
		t.Fatalf("control radii must unify at RadiusControl(%.0f): topBtn=%.0f dockBtn=%.0f thumb=%.0f",
			RadiusControl, topBarBtnRadius, bottomDockBtnRadius, filmstripThumbRadius)
	}
}

// TestZeroJumpDesktopAcrylic verifies the Fluent 2 material architecture:
//   - Persistent docked chrome (top bar, bottom bar, docked filmstrip, side panes, Settings, Gallery, Quick Edit)
//     uses clean solid / native OS Mica layers with ZERO in-app acrylic passes (and zero Fit/Zoom jumping).
//   - Transient overlays (Command Palette, Context Menu, Popovers, Pure Canvas HUD) use calibrated Fluent 2 Acrylic.
//   - ReduceTransparency cleanly suppresses all transient acrylic passes as well.
func TestZeroJumpDesktopAcrylic(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for i := 0; i < 3; i++ {
		p := filepath.Join(dir, fmt.Sprintf("%02d_scene.png", i+1))
		writeTestPNG(t, p, 900, 600, color.RGBA{R: 70 + uint8(i*40), G: 130, B: 195, A: 255})
		paths = append(paths, p)
	}

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.SetThemeMode(app.ThemeDark)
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

	// 1. Welcome screen -> 0 acrylic surfaces on persistent top bar
	settle()
	if uiApp.LastFrameAcrylicCount() != 0 {
		t.Fatalf("Welcome persistent chrome expected 0 acrylic surfaces, got %d", uiApp.LastFrameAcrylicCount())
	}

	// 2. Fit Inspect vs 300% Zoomed Inspect -> both 0 persistent acrylic surfaces (zero material jumping!)
	if !st.OpenPaths(paths) {
		t.Fatal("OpenPaths failed")
	}
	waitReady(t, st)
	settle()
	fitAcrylic := uiApp.LastFrameAcrylicCount()
	if fitAcrylic != 0 {
		t.Fatalf("Fit Inspect docked chrome & filmstrip expected 0 acrylic surfaces, got %d", fitAcrylic)
	}

	st.Viewport.SetScaleContinuous(-1, -1, winW, winH, 900, 600, 3.0, false, st.ActiveInsets())
	settle()
	zoomAcrylic := uiApp.LastFrameAcrylicCount()
	if zoomAcrylic != fitAcrylic {
		t.Fatalf("Zoomed Inspect must stay consistent without material jumping: fitAcrylic=%d zoomAcrylic=%d",
			fitAcrylic, zoomAcrylic)
	}
	st.Viewport.Fit()
	settle()

	// 3. Persistent Settings & Gallery -> 0 acrylic; transient Command Palette -> >=1 acrylic
	for _, tc := range []struct {
		name  string
		set   func(bool)
		wantA int
	}{
		{"Settings", func(v bool) { st.SettingsOpen = v }, 0},
		{"Gallery", func(v bool) { st.GalleryOpen = v }, 0},
		{"Palette", func(v bool) { st.PaletteOpen = v }, 1},
	} {
		tc.set(true)
		settle()
		if uiApp.LastFrameAcrylicCount() != tc.wantA {
			t.Fatalf("%s expected %d acrylic surfaces, got %d", tc.name, tc.wantA, uiApp.LastFrameAcrylicCount())
		}
		tc.set(false)
	}

	// 4. Quick Edit Adjust / Crop / Annotate docked bars -> 0 acrylic
	for _, tab := range []app.EditTab{app.EditTabAdjust, app.EditTabCrop, app.EditTabAnnotate} {
		st.SetEditTab(tab)
		settle()
		if uiApp.LastFrameAcrylicCount() != 0 {
			t.Fatalf("EditTab(%v) persistent chrome expected 0 acrylic surfaces, got %d", tab, uiApp.LastFrameAcrylicCount())
		}
	}
	st.ExitQuickEdit()
	settle()

	// 5. ReduceTransparency cleanly suppresses transient acrylic passes (Command Palette)
	st.Settings.ReduceTransparency = true
	st.PaletteOpen = true
	settle()
	if uiApp.LastFrameAcrylicCount() != 0 {
		t.Fatalf("ReduceTransparency must suppress all acrylic passes, got %d", uiApp.LastFrameAcrylicCount())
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

	// Switch back to Follow System (in the Accent row, below Theme cards) -> falls back cleanly to default ice-cyan
	accentRow, okRow := tt.Find(tr.SetAccentModeTitle)
	if !okRow {
		t.Fatalf("missing %q row", tr.SetAccentModeTitle)
	}
	accentSysR, okSys := findControlOnRow(tt, accentRow, tr.AccentOptSystem)
	if !okSys {
		t.Fatalf("missing %q on accent row", tr.AccentOptSystem)
	}
	tt.ClickAt(accentSysR.X+accentSysR.W*0.5, accentSysR.Y+accentSysR.H*0.5)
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
	if !strings.Contains(FontMono, "SF Mono") {
		t.Fatalf("expected macOS SF Mono font stack, got %q", FontMono)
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
