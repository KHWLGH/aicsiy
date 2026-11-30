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
	cfg.BgStyle = BgPureBlack
	cfg.GlassPreset = GlassTinted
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

	// Legacy removed BgChecker (value 3) must sanitize cleanly to BgDarkAcrylic (0)
	legacy := Settings{BgStyle: BgStyle(3)}
	legacy.Sanitize()
	if legacy.BgStyle != BgDarkAcrylic {
		t.Fatalf("expected legacy BgStyle(3) to sanitize to BgDarkAcrylic, got %v", legacy.BgStyle)
	}

	st := NewState(nil)
	st.LoadUserSettings(p, []string{"en-US"})
	if st.Lang != i18n.LangZH || st.BgStyle != BgPureBlack || !st.Viewport.Pixelated {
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

	// Legacy JSON with old GlassVivid (1) migrates cleanly to GlassTinted + GlassTint=72
	legacyVivid := filepath.Join(t.TempDir(), "legacy_vivid.json")
	if err := os.WriteFile(legacyVivid, []byte(`{"glass_preset":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	gotVivid := LoadSettings(legacyVivid)
	if gotVivid.GlassPreset != GlassTinted || gotVivid.GlassTint != 72 || !gotVivid.GlassTintCustomized {
		t.Fatalf("expected legacy GlassPreset(1) to migrate to GlassTinted/72, got %+v", gotVivid)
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
