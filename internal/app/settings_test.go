package app

import (
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

func TestSettingsPersistenceAndSanitize(t *testing.T) {
	p := filepath.Join(t.TempDir(), "aicsiy", "settings.json")
	cfg := DefaultSettings()
	if cfg.ThemeMode != ThemeSystem {
		t.Fatalf("expected factory default ThemeSystem, got %v", cfg.ThemeMode)
	}
	cfg.Language = "zh-Hans"
	cfg.ThemeMode = ThemeLight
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

func TestPhotoAndWheelSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	for _, tc := range []struct {
		name   string
		json   string
		wheel  WheelBehavior
		radius int
		shadow PhotoShadowLevel
		rim    bool
	}{
		{"defaults", "{}", WheelZoom, 0, PhotoShadowStandard, true},
		{"legacy", `{"wheel_mode":1}`, WheelNavigate, 0, PhotoShadowStandard, true},
		{"explicit off", `{"wheel_mode":2,"photo_radius":32,"photo_shadow":0,"photo_rim":false}`, WheelPan, 32, PhotoShadowOff, false},
		{"soft", `{"photo_radius":8,"photo_shadow":1}`, WheelZoom, 8, PhotoShadowSoft, true},
		{"strong", `{"photo_radius":40,"photo_shadow":3}`, WheelZoom, 32, PhotoShadowStrong, true},
		{"out of range", `{"wheel_mode":3,"photo_radius":-1,"photo_shadow":4,"photo_rim":false}`, WheelZoom, 0, PhotoShadowStandard, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.json), 0o644); err != nil {
				t.Fatal(err)
			}
			got := LoadSettings(path)
			if got.WheelMode != tc.wheel || got.PhotoRadius != tc.radius || got.PhotoShadow != tc.shadow || got.PhotoRim != tc.rim {
				t.Fatalf("wheel/radius/shadow/rim = %d/%d/%d/%v, want %d/%d/%d/%v",
					got.WheelMode, got.PhotoRadius, got.PhotoShadow, got.PhotoRim, tc.wheel, tc.radius, tc.shadow, tc.rim)
			}
			if err := SaveSettings(path, got); err != nil {
				t.Fatal(err)
			}
			if saved := LoadSettings(path); !reflect.DeepEqual(saved, got) {
				t.Fatalf("settings changed on round trip: got %+v, want %+v", saved, got)
			}
		})
	}
}

func TestAccessibilitySettingsPersistenceAndLegacyJSON(t *testing.T) {
	def := DefaultSettings()
	if def.ReduceTransparency || def.IncreaseContrast {
		t.Fatalf("unexpected factory defaults for accessibility: %+v", def)
	}

	// Legacy JSON with removed glass_preset / glass_tint / bg_style keys loads cleanly without error.
	legacyPath := filepath.Join(t.TempDir(), "legacy_glass.json")
	if err := os.WriteFile(legacyPath, []byte(`{"bg_style":2,"glass_preset":1,"glass_tint":72,"reduce_transparency":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	gotLegacy := LoadSettings(legacyPath)
	if gotLegacy.ThemeMode != ThemeSystem || !gotLegacy.ReduceTransparency {
		t.Fatalf("expected legacy JSON to load cleanly, got %+v", gotLegacy)
	}

	// ReduceTransparency + IncreaseContrast round-trip cleanly.
	customPath := filepath.Join(t.TempDir(), "a11y_custom.json")
	cfg := DefaultSettings()
	cfg.ReduceTransparency = true
	cfg.IncreaseContrast = true
	if err := SaveSettings(customPath, cfg); err != nil {
		t.Fatal(err)
	}
	reloaded := LoadSettings(customPath)
	if !reflect.DeepEqual(reloaded, cfg) {
		t.Fatalf("expected exact round-trip for accessibility settings: got %+v, want %+v", reloaded, cfg)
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
				cfg.SlideshowInterval = 2 + ((id*5 + i) % 29)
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
	if loaded.Language != "en" || loaded.JPEGQuality != 97 || loaded.SlideshowInterval != 13 {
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

func TestLegacyRemovedMirrorSettingIgnoredGracefully(t *testing.T) {
	p := filepath.Join(t.TempDir(), "legacy_mirror.json")
	if err := os.WriteFile(p, []byte(`{"language":"zh-Hans","github_mirror_url":"https://mirror.example.com/","jpeg_quality":88}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got := LoadSettings(p)
	if got.Language != "zh-Hans" || got.JPEGQuality != 88 {
		t.Fatalf("expected legacy settings with removed github_mirror_url to load remaining fields cleanly, got lang=%q q=%d", got.Language, got.JPEGQuality)
	}
}

func TestSettingsLanguageNormalizationAndStateCycle(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"auto", "auto"},
		{"", "auto"},
		{"zh-Hans", "zh-Hans"},
		{"zh_CN.UTF-8", "zh-Hans"},
		{"zh-SG", "zh-Hans"},
		{"zh-Hant", "zh-Hant"},
		{"zh-TW", "zh-Hant"},
		{"zh-HK", "zh-Hant"},
		{"zh-MO", "zh-Hant"},
		{"en", "en"},
		{"en-US", "en"},
		{"ja", "ja"},
		{"ja-JP", "ja"},
		{"fr-FR", "auto"},
	}
	for _, tc := range cases {
		cfg := DefaultSettings()
		cfg.Language = tc.in
		cfg.Sanitize()
		if cfg.Language != tc.want {
			t.Errorf("Sanitize Language %q -> %q, want %q", tc.in, cfg.Language, tc.want)
		}
	}

	st := NewState(nil)
	defer st.Cache.Clear()
	var changed []i18n.Lang
	st.OnLanguageChanged = func(l i18n.Lang) { changed = append(changed, l) }
	st.SetLanguage("zh-TW")
	if st.Lang != i18n.LangZHTW || st.Settings.Language != "zh-Hant" {
		t.Fatalf("SetLanguage(zh-TW) -> (%v, %q)", st.Lang, st.Settings.Language)
	}
	st.SetLanguage("ja-JP")
	if st.Lang != i18n.LangJA || st.Settings.Language != "ja" {
		t.Fatalf("SetLanguage(ja-JP) -> (%v, %q)", st.Lang, st.Settings.Language)
	}
	st.ToggleLang()
	if st.Lang != i18n.LangZH || st.Settings.Language != "zh-Hans" {
		t.Fatalf("ToggleLang from ja -> (%v, %q), want (LangZH, zh-Hans)", st.Lang, st.Settings.Language)
	}
	if len(changed) != 3 {
		t.Fatalf("expected 3 OnLanguageChanged callbacks, got %v", changed)
	}
}

func TestUIScaleSettingSanitizeStepAndPersist(t *testing.T) {
	def := DefaultSettings()
	if def.UIScale != DefaultUIScale || DefaultUIScale != 100 {
		t.Fatalf("expected default UIScale=100, got %d", def.UIScale)
	}
	if def.EffectiveUIScale() != 1.0 {
		t.Fatalf("expected default EffectiveUIScale=1.0, got %v", def.EffectiveUIScale())
	}

	clampCases := []struct {
		in, want int
	}{
		{-25, 100},
		{0, 100},
		{1, 75},
		{50, 75},
		{75, 75},
		{90, 90},
		{110, 110},
		{115, 115},
		{200, 200},
		{250, 200},
	}
	for _, tc := range clampCases {
		if got := ClampUIScale(tc.in); got != tc.want {
			t.Fatalf("ClampUIScale(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}

	stepCases := []struct {
		cur, delta, want int
	}{
		{75, -1, 75},
		{75, +1, 80},
		{80, +1, 90},
		{90, +1, 100},
		{100, +1, 110},
		{110, +1, 125},
		{125, +1, 150},
		{150, +1, 175},
		{175, +1, 200},
		{200, +1, 200},
		{200, -1, 175},
		{115, +1, 125},
		{115, -1, 110},
		{115, 0, 115},
		{0, +1, 110},
		{0, -1, 90},
	}
	for _, tc := range stepCases {
		if got := StepUIScale(tc.cur, tc.delta); got != tc.want {
			t.Fatalf("StepUIScale(%d, %d) = %d, want %d", tc.cur, tc.delta, got, tc.want)
		}
	}

	// Legacy settings.json without ui_scale defaults cleanly to 100.
	legacyPath := filepath.Join(t.TempDir(), "legacy_no_uiscale.json")
	if err := os.WriteFile(legacyPath, []byte(`{"language":"zh-Hans"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if loaded := LoadSettings(legacyPath); loaded.UIScale != 100 {
		t.Fatalf("expected legacy JSON without ui_scale to default to 100, got %d", loaded.UIScale)
	}

	// Round-trip valid custom scale.
	cfgPath := filepath.Join(t.TempDir(), "uiscale.json")
	cfg := DefaultSettings()
	cfg.UIScale = 125
	if err := SaveSettings(cfgPath, cfg); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	reloaded := LoadSettings(cfgPath)
	if reloaded.UIScale != 125 || reloaded.EffectiveUIScale() != 1.25 {
		t.Fatalf("expected UIScale=125 (1.25) after reload, got %d (%v)", reloaded.UIScale, reloaded.EffectiveUIScale())
	}

	// Out-of-range JSON values sanitize cleanly on load.
	highPath := filepath.Join(t.TempDir(), "uiscale_high.json")
	if err := os.WriteFile(highPath, []byte(`{"ui_scale":350}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if loaded := LoadSettings(highPath); loaded.UIScale != 200 {
		t.Fatalf("expected ui_scale=350 to sanitize to 200, got %d", loaded.UIScale)
	}
	lowPath := filepath.Join(t.TempDir(), "uiscale_low.json")
	if err := os.WriteFile(lowPath, []byte(`{"ui_scale":40}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if loaded := LoadSettings(lowPath); loaded.UIScale != 75 {
		t.Fatalf("expected ui_scale=40 to sanitize to 75, got %d", loaded.UIScale)
	}
}

func TestDefaultFitWidthCompareShortcutsAndAliasConflicts(t *testing.T) {
	// 1. DefaultFitWidth persistence + mutual exclusion with DefaultActual.
	cfgPath := filepath.Join(t.TempDir(), "fitwidth_aliases.json")
	cfg := DefaultSettings()
	cfg.DefaultFitWidth = true
	cfg.DisableShortcutAliases = true
	if err := SaveSettings(cfgPath, cfg); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	loaded := LoadSettings(cfgPath)
	if !loaded.DefaultFitWidth || loaded.DefaultActual || !loaded.DisableShortcutAliases {
		t.Fatalf("expected DefaultFitWidth=true DefaultActual=false DisableShortcutAliases=true, got %+v", loaded)
	}
	loaded.DefaultActual = true
	loaded.Sanitize()
	if loaded.DefaultFitWidth {
		t.Fatal("expected Sanitize to enforce mutual exclusion between DefaultActual and DefaultFitWidth")
	}

	// 2. ScopeCompare defaults have zero conflicts with ScopeGlobal or ScopeInspect.
	s := DefaultSettings()
	wantCompare := map[ShortcutID]string{
		ShortcutCompareFocus:  "Q",
		ShortcutCompareSwap:   "X",
		ShortcutCompareLayout: "W",
		ShortcutCompareSync:   "K",
	}
	for id, wantLbl := range wantCompare {
		if got := s.ShortcutLabel(id); got != wantLbl {
			t.Fatalf("default %s = %q, want %q", id, got, wantLbl)
		}
		kc, ub, _ := s.ShortcutChord(id)
		if ub || kc.IsEmpty() {
			t.Fatalf("default %s should be bound", id)
		}
		if conflict := s.FindActiveAliasConflict(id, kc); conflict != "" {
			t.Fatalf("default compare shortcut %s (%s) conflicts with alias for %s", id, wantLbl, conflict)
		}
	}

	// 3. Secondary alias conflict detection & shadowing:
	//    Rebinding Fullscreen to F shadows FitStage's ergonomic alias F and marks that alias inactive.
	displaced, shadowed := s.SetShortcutWithAlias(ShortcutFullscreen, KeyChord{Key: myui.KeyF})
	if displaced != "" {
		t.Fatalf("expected no primary shortcut displaced by F, got %q", displaced)
	}
	if shadowed != ShortcutFitStage {
		t.Fatalf("expected binding Fullscreen to F to report shadowed alias ShortcutFitStage, got %q", shadowed)
	}
	fitAliases := ShortcutAliasesFor(ShortcutFitStage)
	if len(fitAliases) == 0 {
		t.Fatal("expected ergonomic alias F for ShortcutFitStage")
	}
	if s.IsAliasActive(fitAliases[0]) {
		t.Fatal("expected FitStage alias F to become inactive while Fullscreen is bound to F")
	}
	if by := s.AliasShadowedBy(fitAliases[0]); by != ShortcutFullscreen {
		t.Fatalf("expected AliasShadowedBy == ShortcutFullscreen, got %q", by)
	}

	// ResetAllShortcuts restores both keybindings and DisableShortcutAliases=false.
	s.DisableShortcutAliases = true
	if !s.HasCustomShortcuts() {
		t.Fatal("expected HasCustomShortcuts=true when aliases disabled")
	}
	s.ResetAllShortcuts()
	if s.HasCustomShortcuts() || s.DisableShortcutAliases || !s.IsAliasActive(fitAliases[0]) {
		t.Fatalf("expected ResetAllShortcuts to restore aliases cleanly: custom=%v dis=%v active=%v",
			s.HasCustomShortcuts(), s.DisableShortcutAliases, s.IsAliasActive(fitAliases[0]))
	}
}
