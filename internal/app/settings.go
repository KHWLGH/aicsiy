package app

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// GlassPreset controls the optical translucency & vibrancy of Liquid Glass chrome.
type GlassPreset uint8

const (
	GlassStandard GlassPreset = iota // Balanced darkroom translucency (default)
	GlassVivid                       // Richer chroma refraction & brighter rim highlights
	GlassCrystal                     // High-clarity optical crystal glass
)

// WheelBehavior controls plain mouse wheel notches over the canvas (Ctrl+Wheel always zooms).
type WheelBehavior uint8

const (
	WheelZoom     WheelBehavior = iota // Figma cursor-anchored zoom (default)
	WheelNavigate                      // Switch previous / next image in folder
)

// EditTab represents the active sub-workspace inside Quick Edit mode.
type EditTab uint8

const (
	EditTabCrop     EditTab = iota // Crop, Aspect, Rotate 90°, Flip H/V & Semicircular Straighten Dial
	EditTabAdjust                  // Live RGB Histogram, Film Presets & 6-Channel GPU Color Grading
	EditTabAnnotate                // Vector Arrow/Box/Ellipse/Marker + Real Live Mosaic & Selection
)

// SettingsCat identifies a section in the dedicated Settings Center screen.
type SettingsCat uint8

const (
	SettingsAppearance SettingsCat = iota
	SettingsViewing
	SettingsExport
	SettingsShortcuts
)

// Settings stores persistent user preferences saved to settings.json.
type Settings struct {
	Language      string        `json:"language"`       // "auto", "zh-Hans", "en"
	BgStyle       BgStyle       `json:"bg_style"`       // 0=Ambient, 1=Charcoal, 2=PureBlack, 3=Checker
	GlassPreset   GlassPreset   `json:"glass_preset"`   // 0=Standard, 1=Vivid, 2=Crystal
	WheelMode     WheelBehavior `json:"wheel_mode"`     // 0=Zoom, 1=Prev/Next Image
	DefaultActual bool          `json:"default_actual"` // false=Fit Safe Stage, true=1:1 Actual Pixels
	Pixelated     bool          `json:"pixelated"`      // Nearest-neighbor crisp pixel zoom
	ShowFilmstrip bool          `json:"show_filmstrip"` // Show bottom Liquid Glass thumbnail strip when folder > 1
	ShowMinimap   bool          `json:"show_minimap"`   // Show corner navigator minimap when zoomed > Fit
	ExportFormat  string        `json:"export_format"`  // "auto", ".png", ".jpg", ".avif", ".jxl"
	JPEGQuality   int           `json:"jpeg_quality"`   // 60..100 (default 92)
}

// DefaultSettings returns factory default settings tuned for zero-occlusion darkroom viewing.
func DefaultSettings() Settings {
	return Settings{
		Language:      "auto",
		BgStyle:       BgAmbientDarkroom,
		GlassPreset:   GlassVivid,
		WheelMode:     WheelZoom,
		DefaultActual: false,
		Pixelated:     false,
		ShowFilmstrip: true,
		ShowMinimap:   true,
		ExportFormat:  "auto",
		JPEGQuality:   92,
	}
}

// Sanitize clamps all loaded settings fields to valid bounds.
func (s *Settings) Sanitize() {
	switch s.Language {
	case "auto", "zh-Hans", "en":
	default:
		s.Language = "auto"
	}
	if s.BgStyle > BgChecker {
		s.BgStyle = BgAmbientDarkroom
	}
	if s.GlassPreset > GlassCrystal {
		s.GlassPreset = GlassVivid
	}
	if s.WheelMode > WheelNavigate {
		s.WheelMode = WheelZoom
	}
	switch s.ExportFormat {
	case "auto", ".png", ".jpg", ".avif", ".jxl":
	default:
		s.ExportFormat = "auto"
	}
	if s.JPEGQuality < 60 || s.JPEGQuality > 100 {
		s.JPEGQuality = 92
	}
}

// DefaultSettingsPath returns the OS user config path for aicsiy settings.json.
func DefaultSettingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "aicsiy", "settings.json")
}

// LoadSettings reads settings from path, falling back cleanly to DefaultSettings on any error.
func LoadSettings(path string) Settings {
	cfg := DefaultSettings()
	if path == "" {
		return cfg
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(data, &cfg)
	cfg.Sanitize()
	return cfg
}

// SaveSettings writes cfg atomically to path.
func SaveSettings(path string, cfg Settings) error {
	if path == "" {
		return nil
	}
	cfg.Sanitize()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(path)
		if err2 := os.Rename(tmp, path); err2 != nil {
			_ = os.Remove(tmp)
			return err2
		}
	}
	return nil
}
