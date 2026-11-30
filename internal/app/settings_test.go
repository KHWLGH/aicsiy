package app

import (
	"os"
	"path/filepath"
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
	if got != cfg {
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
