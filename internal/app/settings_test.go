package app

import (
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"aicsiy/internal/i18n"
)

func TestSettingsPersistenceAndSanitize(t *testing.T) {
	p := filepath.Join(t.TempDir(), "aicsiy", "settings.json")
	cfg := DefaultSettings()
	if cfg.ThemeMode != ThemeSystem {
		t.Fatalf("expected factory default ThemeSystem, got %v", cfg.ThemeMode)
	}
	cfg.Language = "zh-Hans"
	cfg.ThemeMode = ThemeLight
	cfg.GlassPreset = GlassFrosted
	cfg.GlassTint = 72
	cfg.ReduceTransparency = true
	cfg.IncreaseContrast = true
	cfg.WheelMode = WheelNavigate
	cfg.Pixelated = true
	cfg.ShowFilmstrip = true
	cfg.AutoHideChrome = false
	cfg.ExportFormat = ".avif"
	cfg.JPEGQuality = 88

	if err := SaveSettings(p, cfg); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	got := LoadSettings(p)
	if !reflect.DeepEqual(got, cfg) {
		t.Fatalf("LoadSettings mismatch: got %+v, want %+v", got, cfg)
	}

	// All 3 valid ThemeMode values survive Sanitize, and out-of-range values (>= 3) sanitize cleanly to ThemeSystem.
	for _, valid := range []ThemeMode{ThemeSystem, ThemeDark, ThemeLight} {
		check := DefaultSettings()
		check.ThemeMode = valid
		check.Sanitize()
		if check.ThemeMode != valid {
			t.Fatalf("expected valid ThemeMode(%v) to survive Sanitize, got %v", valid, check.ThemeMode)
		}
	}
	legacy := Settings{ThemeMode: ThemeMode(3)}
	legacy.Sanitize()
	if legacy.ThemeMode != ThemeSystem {
		t.Fatalf("expected out-of-range ThemeMode(3) to sanitize to ThemeSystem, got %v", legacy.ThemeMode)
	}

	// Legacy settings.json with removed bg_style migrates cleanly to ThemeSystem.
	legacyZeroPath := filepath.Join(t.TempDir(), "legacy_zero.json")
	if err := os.WriteFile(legacyZeroPath, []byte(`{"bg_style":2}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if loaded := LoadSettings(legacyZeroPath); loaded.ThemeMode != ThemeSystem {
		t.Fatalf("expected legacy bg_style JSON to default cleanly to ThemeSystem, got %v", loaded.ThemeMode)
	}

	st := NewState(nil)
	st.LoadUserSettings(p, []string{"en-US"})
	if st.Lang != i18n.LangZH || st.ThemeMode != ThemeLight || !st.Viewport.Pixelated {
		t.Fatalf("ApplySettings did not propagate loaded settings: lang=%v theme=%v pix=%v", st.Lang, st.ThemeMode, st.Viewport.Pixelated)
	}
}

func TestAppleLiquidGlassSettingsPersistenceAndMigration(t *testing.T) {
	def := DefaultSettings()
	if def.GlassPreset != GlassClear || def.GlassTint != 24 || !def.GlassTintCustomized || def.ReduceTransparency || def.IncreaseContrast {
		t.Fatalf("unexpected factory defaults for Apple Liquid Glass: %+v", def)
	}

	// Legacy JSON with old 3-stop GlassCrystal (2) migrates cleanly to GlassClear + GlassTint=12
	legacyCrystal := filepath.Join(t.TempDir(), "legacy_crystal.json")
	if err := os.WriteFile(legacyCrystal, []byte(`{"glass_preset":2}`), 0o644); err != nil {
		t.Fatal(err)
	}
	gotCrystal := LoadSettings(legacyCrystal)
	if gotCrystal.GlassPreset != GlassClear || gotCrystal.GlassTint != 12 || !gotCrystal.GlassTintCustomized {
		t.Fatalf("expected legacy GlassPreset(2) to migrate to GlassClear/12, got %+v", gotCrystal)
	}

	// Legacy JSON with old GlassVivid (1) migrates cleanly to GlassFrosted + GlassTint=72
	legacyVivid := filepath.Join(t.TempDir(), "legacy_vivid.json")
	if err := os.WriteFile(legacyVivid, []byte(`{"glass_preset":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	gotVivid := LoadSettings(legacyVivid)
	if gotVivid.GlassPreset != GlassFrosted || gotVivid.GlassTint != 72 || !gotVivid.GlassTintCustomized {
		t.Fatalf("expected legacy GlassPreset(1) to migrate to GlassFrosted/72, got %+v", gotVivid)
	}

	// Explicit 0% GlassTint + ReduceTransparency + IncreaseContrast round-trips cleanly
	customPath := filepath.Join(t.TempDir(), "glass_custom.json")
	cfg := DefaultSettings()
	cfg.GlassPreset = GlassClear
	cfg.GlassTint = 0
	cfg.GlassTintCustomized = true
	cfg.ReduceTransparency = true
	cfg.IncreaseContrast = true
	if err := SaveSettings(customPath, cfg); err != nil {
		t.Fatal(err)
	}
	reloaded := LoadSettings(customPath)
	if !reflect.DeepEqual(reloaded, cfg) {
		t.Fatalf("expected exact round-trip for Apple Liquid Glass settings: got %+v, want %+v", reloaded, cfg)
	}

	// Out-of-range GlassTint clamps cleanly to 0..100
	hi := Settings{GlassTint: 150, GlassTintCustomized: true}
	hi.Sanitize()
	if hi.GlassTint != 100 {
		t.Fatalf("expected GlassTint clamped to 100, got %d", hi.GlassTint)
	}
	lo := Settings{GlassTint: -20, GlassTintCustomized: true}
	lo.Sanitize()
	if lo.GlassTint != 0 {
		t.Fatalf("expected GlassTint clamped to 0, got %d", lo.GlassTint)
	}
}

func TestAccentSettingsSanitizeAndPersist(t *testing.T) {
	def := DefaultSettings()
	if def.AccentMode != AccentSystem || def.AccentColor != DefaultAccentHex {
		t.Fatalf("unexpected default accent settings: mode=%v color=%q", def.AccentMode, def.AccentColor)
	}

	p := filepath.Join(t.TempDir(), "accent.json")
	cfg := DefaultSettings()
	cfg.AccentMode = AccentCustom
	cfg.AccentColor = "8b5cf6"
	cfg.Sanitize()
	if cfg.AccentColor != "#8B5CF6" {
		t.Fatalf("expected normalized #8B5CF6, got %q", cfg.AccentColor)
	}
	if err := SaveSettings(p, cfg); err != nil {
		t.Fatal(err)
	}
	got := LoadSettings(p)
	if got.AccentMode != AccentCustom || got.AccentColor != "#8B5CF6" {
		t.Fatalf("accent round-trip failed: %+v", got)
	}

	bad := Settings{AccentMode: 99, AccentColor: "not-a-hex"}
	bad.Sanitize()
	if bad.AccentMode != AccentSystem || bad.AccentColor != DefaultAccentHex {
		t.Fatalf("expected invalid accent sanitized to system/default, got %+v", bad)
	}
}

func TestCustomColorsSanitizeAndPersist(t *testing.T) {
	p := filepath.Join(t.TempDir(), "custom_colors.json")
	cfg := DefaultSettings()
	cfg.CustomColors = []string{"#f59", "badhex", "#FF5599", "00aabb", "#112233", "#445566", "#778899", "#AABBCC", "#DDEEFF"}
	cfg.Sanitize()
	want := []string{"#FF5599", "#00AABB", "#112233", "#445566", "#778899", "#AABBCC"}
	if !reflect.DeepEqual(cfg.CustomColors, want) {
		t.Fatalf("CustomColors Sanitize mismatch: got %v, want %v", cfg.CustomColors, want)
	}
	if err := SaveSettings(p, cfg); err != nil {
		t.Fatal(err)
	}
	reloaded := LoadSettings(p)
	if !reflect.DeepEqual(reloaded.CustomColors, want) {
		t.Fatalf("CustomColors persistence mismatch: got %v, want %v", reloaded.CustomColors, want)
	}
}

func TestThreeThemeModesCycleAndAlphaGridMigration(t *testing.T) {
	st := NewState(nil)
	if st.ThemeMode != ThemeSystem || !st.EffectiveDark() {
		t.Fatalf("expected initial ThemeSystem (SystemDark=true), got mode=%v dark=%v", st.ThemeMode, st.EffectiveDark())
	}
	st.SetSystemDark(false)
	if st.EffectiveDark() {
		t.Fatal("expected ThemeSystem to reflect SystemDark=false")
	}
	wantCycle := []ThemeMode{ThemeDark, ThemeLight, ThemeSystem}
	for i, want := range wantCycle {
		st.CycleThemeMode()
		if st.ThemeMode != want {
			t.Fatalf("CycleThemeMode step %d: got %v, want %v", i, st.ThemeMode, want)
		}
	}

	def := DefaultSettings()
	if !def.ShowAlphaGrid || !def.AlphaGridCustomized {
		t.Fatalf("expected ShowAlphaGrid=true by default, got %+v", def)
	}

	// Legacy JSON without alpha_grid_customized must migrate cleanly to ShowAlphaGrid=true
	legacyPath := filepath.Join(t.TempDir(), "legacy_alpha.json")
	if err := os.WriteFile(legacyPath, []byte(`{"language":"zh-Hans","bg_style":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	migrated := LoadSettings(legacyPath)
	if !migrated.ShowAlphaGrid || !migrated.AlphaGridCustomized {
		t.Fatalf("expected legacy JSON to migrate ShowAlphaGrid=true, got %+v", migrated)
	}

	// Explicit ShowAlphaGrid=false with AlphaGridCustomized=true must persist as false
	offPath := filepath.Join(t.TempDir(), "alpha_off.json")
	cfg := DefaultSettings()
	cfg.ShowAlphaGrid = false
	cfg.AlphaGridCustomized = true
	if err := SaveSettings(offPath, cfg); err != nil {
		t.Fatal(err)
	}
	reloaded := LoadSettings(offPath)
	if reloaded.ShowAlphaGrid || !reloaded.AlphaGridCustomized {
		t.Fatalf("expected explicit ShowAlphaGrid=false to persist, got %+v", reloaded)
	}
}

func TestNormalizeHexColorValidation(t *testing.T) {
	for _, bad := range []string{"", "#12", "#12345", "#ABCDEZ", "#12 3 4", "12345G", "#+12345"} {
		if _, _, _, norm, ok := NormalizeHexColor(bad); ok {
			t.Fatalf("NormalizeHexColor(%q) unexpectedly succeeded (%q)", bad, norm)
		}
	}
	if r, g, b, norm, ok := NormalizeHexColor("#f8a"); !ok || norm != "#FF88AA" || r != 0xFF || g != 0x88 || b != 0xAA {
		t.Fatalf("NormalizeHexColor(#f8a) = (%d,%d,%d,%q,%v)", r, g, b, norm, ok)
	}
	if r, g, b, norm, ok := NormalizeHexColor("  38bdf8 "); !ok || norm != "#38BDF8" || r != 0x38 || g != 0xBD || b != 0xF8 {
		t.Fatalf("NormalizeHexColor(38bdf8) = (%d,%d,%d,%q,%v)", r, g, b, norm, ok)
	}
}

func TestOpenViewModePersistenceSanitizeAndOpenBehavior(t *testing.T) {
	def := DefaultSettings()
	if def.OpenView != OpenViewStandard {
		t.Fatalf("expected default OpenViewStandard, got %v", def.OpenView)
	}

	// Persistence round-trip
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	cfg := DefaultSettings()
	cfg.OpenView = OpenViewPureCanvas
	if err := SaveSettings(cfgPath, cfg); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	reloaded := LoadSettings(cfgPath)
	if reloaded.OpenView != OpenViewPureCanvas {
		t.Fatalf("expected OpenViewPureCanvas after reload, got %v", reloaded.OpenView)
	}

	// Sanitize clamps out-of-range values cleanly
	bad := Settings{OpenView: OpenViewMode(99)}
	bad.Sanitize()
	if bad.OpenView != OpenViewStandard {
		t.Fatalf("expected invalid OpenView(99) to sanitize to OpenViewStandard, got %v", bad.OpenView)
	}

	// Create two dummy images in a temp folder
	dir := t.TempDir()
	img1 := filepath.Join(dir, "01.png")
	img2 := filepath.Join(dir, "02.png")
	for _, p := range []string{img1, img2} {
		if err := os.WriteFile(p, []byte{0x89, 'P', 'N', 'G'}, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	st := NewState(nil)
	st.LoadUserSettings(cfgPath, nil)

	// 1. OpenPath with OpenViewPureCanvas enters Pure Canvas
	if err := st.OpenPath(img1); err != nil {
		t.Fatalf("OpenPath failed: %v", err)
	}
	if !st.PureCanvas {
		t.Fatalf("expected OpenPath with OpenViewPureCanvas to enter PureCanvas")
	}

	// 2. Folder navigation preserves current PureCanvas state (both on and after manual Tab toggle)
	if !st.NextImage() || !st.PureCanvas {
		t.Fatalf("expected NextImage to keep PureCanvas=true, got %v", st.PureCanvas)
	}
	st.TogglePureCanvas()
	if st.PureCanvas {
		t.Fatalf("expected TogglePureCanvas to exit PureCanvas")
	}
	if !st.PrevImage() || st.PureCanvas {
		t.Fatalf("expected PrevImage to preserve manual PureCanvas=false, got %v", st.PureCanvas)
	}

	// 3. OpenPathsFast & multi-path OpenPaths also honor OpenViewPureCanvas
	st.CloseImage()
	if st.PureCanvas {
		t.Fatalf("expected CloseImage to reset PureCanvas=false")
	}
	if !st.OpenPathsFast([]string{img1}) || !st.PureCanvas {
		t.Fatalf("expected OpenPathsFast with OpenViewPureCanvas to enter PureCanvas")
	}
	st.TogglePureCanvas()
	if !st.OpenPaths([]string{img1, img2}) || !st.PureCanvas {
		t.Fatalf("expected multi-path OpenPaths with OpenViewPureCanvas to enter PureCanvas")
	}

	// 4. Reloading via OpenPath while in Quick Edit must NOT force PureCanvas
	st.EnterQuickEdit(false)
	if st.PureCanvas {
		t.Fatalf("expected EnterQuickEdit to clear PureCanvas")
	}
	if err := st.OpenPath(img1); err != nil {
		t.Fatalf("OpenPath in QuickEdit failed: %v", err)
	}
	if st.PureCanvas {
		t.Fatalf("expected OpenPath during QuickEdit not to force PureCanvas")
	}
	st.ExitQuickEdit()

	// 5. Switching back to OpenViewStandard enters Standard mode on new open even if PureCanvas was active
	st.Settings.OpenView = OpenViewStandard
	st.PureCanvas = true
	if err := st.OpenPath(img2); err != nil {
		t.Fatalf("OpenPath(Standard) failed: %v", err)
	}
	if st.PureCanvas {
		t.Fatalf("expected OpenPath with OpenViewStandard to open in Standard mode (PureCanvas=false)")
	}
}

func TestSettingsConcurrentAsyncFlushAndSaveSerialization(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "concurrent_settings.json")

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 15; i++ {
				cfg := DefaultSettings()
				cfg.JPEGQuality = 60 + ((id*7 + i) % 41)
				cfg.GlassTint = (id*11 + i*3) % 101
				if (id+i)%3 == 0 {
					_ = SaveSettings(cfgPath, cfg)
				} else {
					SaveSettingsAsync(cfgPath, cfg)
					if i%2 == 0 {
						FlushPendingSettings()
					}
				}
			}
		}(g)
	}
	wg.Wait()

	// Final write + flush MUST survive on disk without any older async flush clobbering it.
	finalCfg := DefaultSettings()
	finalCfg.Language = "en"
	finalCfg.JPEGQuality = 97
	finalCfg.GlassTint = 41
	finalCfg.SlideshowInterval = 13
	SaveSettingsAsync(cfgPath, finalCfg)
	FlushPendingSettings()

	// Verify on-disk contents directly (bypassing any in-memory pending cache).
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("settings file missing after FlushPendingSettings: %v", err)
	}
	if len(raw) == 0 {
		t.Fatal("settings file empty after FlushPendingSettings")
	}
	loaded := LoadSettings(cfgPath)
	if loaded.Language != "en" || loaded.JPEGQuality != 97 || loaded.GlassTint != 41 || loaded.SlideshowInterval != 13 {
		t.Fatalf("older concurrent flush clobbered final settings: got %+v, want %+v", loaded, finalCfg)
	}
}

func TestAutoHideChromeFilmstripDefaultsAndSettingsCatOrder(t *testing.T) {
	// SettingsGeneral must be the first category (index 0) ahead of SettingsAppearance.
	cats := []SettingsCat{
		SettingsGeneral,
		SettingsAppearance,
		SettingsViewing,
		SettingsExport,
		SettingsShortcuts,
		SettingsAbout,
	}
	for i, cat := range cats {
		if int(cat) != i {
			t.Fatalf("SettingsCat order mismatch at index %d: got %d", i, cat)
		}
	}
	st := NewState(nil)
	defer st.Cache.Clear()
	if st.SettingsCat != SettingsGeneral {
		t.Fatalf("expected NewState default SettingsCat=SettingsGeneral, got %v", st.SettingsCat)
	}

	def := DefaultSettings()
	if !def.AutoHideChrome || !def.AutoHideChromeCustomized {
		t.Fatalf("expected AutoHideChrome=true, AutoHideChromeCustomized=true by default, got %+v", def)
	}
	if def.ShowFilmstrip || !def.FilmstripCustomized {
		t.Fatalf("expected ShowFilmstrip=false, FilmstripCustomized=true by default, got %+v", def)
	}

	// Zero-value Settings sanitizes to AutoHideChrome=true & ShowFilmstrip=false with customized flags set.
	var zero Settings
	zero.Sanitize()
	if !zero.AutoHideChrome || !zero.AutoHideChromeCustomized || zero.ShowFilmstrip || !zero.FilmstripCustomized {
		t.Fatalf("zero Settings.Sanitize mismatch: autoHide=(%v,%v) filmstrip=(%v,%v)",
			zero.AutoHideChrome, zero.AutoHideChromeCustomized, zero.ShowFilmstrip, zero.FilmstripCustomized)
	}

	// Legacy JSON with old default show_filmstrip=true (no *_customized flags) migrates cleanly.
	legacyPath := filepath.Join(t.TempDir(), "legacy_chrome_filmstrip.json")
	if err := os.WriteFile(legacyPath, []byte(`{"show_filmstrip":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	migrated := LoadSettings(legacyPath)
	if !migrated.AutoHideChrome || !migrated.AutoHideChromeCustomized {
		t.Fatalf("expected legacy JSON to migrate AutoHideChrome=true, got %+v", migrated)
	}
	if migrated.ShowFilmstrip || !migrated.FilmstripCustomized {
		t.Fatalf("expected legacy JSON without filmstrip_customized to migrate ShowFilmstrip=false, got %+v", migrated)
	}

	// Explicit overrides round-trip faithfully.
	customPath := filepath.Join(t.TempDir(), "custom_chrome_filmstrip.json")
	cfg := DefaultSettings()
	cfg.AutoHideChrome = false
	cfg.AutoHideChromeCustomized = true
	cfg.ShowFilmstrip = true
	cfg.FilmstripCustomized = true
	if err := SaveSettings(customPath, cfg); err != nil {
		t.Fatal(err)
	}
	reloaded := LoadSettings(customPath)
	if reloaded.AutoHideChrome || !reloaded.AutoHideChromeCustomized {
		t.Fatalf("expected explicit AutoHideChrome=false to persist, got %+v", reloaded)
	}
	if !reloaded.ShowFilmstrip || !reloaded.FilmstripCustomized {
		t.Fatalf("expected explicit ShowFilmstrip=true to persist, got %+v", reloaded)
	}
}

func TestParseKeySpecPlusTokens(t *testing.T) {
	kc, unbound, valid := ParseKeySpec("Mod++")
	if !valid || unbound || kc.Key == 0 || kc.Mods == 0 {
		t.Fatalf("ParseKeySpec(%q) failed: kc=%+v unbound=%v valid=%v", "Mod++", kc, unbound, valid)
	}
	kc2, unbound2, valid2 := ParseKeySpec("+")
	if !valid2 || unbound2 || kc2.Key != kc.Key || kc2.Mods != 0 {
		t.Fatalf("ParseKeySpec(%q) failed: kc=%+v unbound=%v valid=%v", "+", kc2, unbound2, valid2)
	}
}
