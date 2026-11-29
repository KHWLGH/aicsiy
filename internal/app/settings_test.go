package app

import (
	"path/filepath"
	"testing"

	"aicsiy/internal/i18n"
)

func TestSettingsPersistenceAndSanitize(t *testing.T) {
	p := filepath.Join(t.TempDir(), "aicsiy", "settings.json")
	cfg := DefaultSettings()
	cfg.Language = "zh-Hans"
	cfg.BgStyle = BgPureBlack
	cfg.GlassPreset = GlassCrystal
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

	st := NewState(nil)
	st.LoadUserSettings(p, []string{"en-US"})
	if st.Lang != i18n.LangZH || st.BgStyle != BgPureBlack || !st.Viewport.Pixelated {
		t.Fatalf("ApplySettings did not propagate loaded settings: lang=%v bg=%v pix=%v", st.Lang, st.BgStyle, st.Viewport.Pixelated)
	}
}
