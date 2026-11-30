package app

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"aicsiy/internal/i18n"
)

func TestSettingsPersistenceAndSanitize(t *testing.T) {
	p := filepath.Join(t.TempDir(), "aicsiy", "settings.json")
	cfg := DefaultSettings()
	if cfg.BgStyle != BgDarkAcrylic {
		t.Fatalf("expected factory default BgDarkAcrylic, got %v", cfg.BgStyle)
	}
	cfg.Language = "zh-Hans"
	cfg.BgStyle = BgAmbient
	cfg.GlassPreset = GlassFrosted
	cfg.GlassTint = 72
	cfg.ReduceTransparency = true
	cfg.IncreaseContrast = true
	cfg.WheelMode = WheelNavigate
	cfg.Pixelated = true
	cfg.ShowFilmstrip = false
	cfg.ExportFormat = ".avif"
	cfg.JPEGQuality = 88

	if err := SaveSettings(p, cfg); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	got := LoadSettings(p)
	if !reflect.DeepEqual(got, cfg) {
		t.Fatalf("LoadSettings mismatch: got %+v, want %+v", got, cfg)
	}

	// Out-of-range BgStyle values (e.g. removed styles >= 3) must sanitize cleanly to BgDarkAcrylic (0)
	for _, valid := range []BgStyle{BgDarkAcrylic, BgAmbient, BgDarkroom} {
		check := DefaultSettings()
		check.BgStyle = valid
		check.Sanitize()
		if check.BgStyle != valid {
			t.Fatalf("expected valid BgStyle(%v) to survive Sanitize, got %v", valid, check.BgStyle)
		}
	}
	legacy := Settings{BgStyle: BgStyle(3)}
	legacy.Sanitize()
	if legacy.BgStyle != BgDarkAcrylic {
		t.Fatalf("expected out-of-range BgStyle(3) to sanitize to BgDarkAcrylic, got %v", legacy.BgStyle)
	}

	st := NewState(nil)
	st.LoadUserSettings(p, []string{"en-US"})
	if st.Lang != i18n.LangZH || st.BgStyle != BgAmbient || !st.Viewport.Pixelated {
		t.Fatalf("ApplySettings did not propagate loaded settings: lang=%v bg=%v pix=%v", st.Lang, st.BgStyle, st.Viewport.Pixelated)
	}
}

func TestAcrylicOpacityMigrationPersistenceAndClamp(t *testing.T) {
	def := DefaultSettings()
	if def.AcrylicOpacity != 22 {
		t.Fatalf("expected DefaultSettings().AcrylicOpacity == 22, got %d", def.AcrylicOpacity)
	}

	// Legacy JSON without acrylic_opacity / acrylic_customized must migrate cleanly to 22
	legacyPath := filepath.Join(t.TempDir(), "legacy.json")
	if err := os.WriteFile(legacyPath, []byte(`{"language":"zh-Hans","bg_style":0}`), 0o644); err != nil {
		t.Fatal(err)
	}
	migrated := LoadSettings(legacyPath)
	if migrated.AcrylicOpacity != 22 {
		t.Fatalf("expected legacy JSON to migrate AcrylicOpacity to 22, got %d", migrated.AcrylicOpacity)
	}

	// Explicit 0% with AcrylicCustomized=true must persist and reload as 0%
	zeroPath := filepath.Join(t.TempDir(), "zero.json")
	cfg := DefaultSettings()
	cfg.AcrylicOpacity = 0
	cfg.AcrylicCustomized = true
	if err := SaveSettings(zeroPath, cfg); err != nil {
		t.Fatal(err)
	}
	gotZero := LoadSettings(zeroPath)
	if gotZero.AcrylicOpacity != 0 || !gotZero.AcrylicCustomized {
		t.Fatalf("expected explicit 0%% AcrylicOpacity to persist, got %+v", gotZero)
	}

	// Out-of-range values clamp cleanly to 0..85
	hi := Settings{AcrylicOpacity: 120, AcrylicCustomized: true}
	hi.Sanitize()
	if hi.AcrylicOpacity != 85 {
		t.Fatalf("expected high AcrylicOpacity clamped to 85, got %d", hi.AcrylicOpacity)
	}
	lo := Settings{AcrylicOpacity: -10, AcrylicCustomized: true}
	lo.Sanitize()
	if lo.AcrylicOpacity != 0 {
		t.Fatalf("expected negative AcrylicOpacity clamped to 0, got %d", lo.AcrylicOpacity)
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

func TestThreeCanvasFormsCycleAndAlphaGridMigration(t *testing.T) {
	st := NewState(nil)
	if st.BgStyle != BgDarkAcrylic {
		t.Fatalf("expected initial BgDarkAcrylic, got %v", st.BgStyle)
	}
	wantCycle := []BgStyle{BgAmbient, BgDarkroom, BgDarkAcrylic}
	for i, want := range wantCycle {
		st.CycleBgStyle()
		if st.BgStyle != want {
			t.Fatalf("CycleBgStyle step %d: got %v, want %v", i, st.BgStyle, want)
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
