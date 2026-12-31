package app

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"aicsiy/internal/i18n"
	"aicsiy/internal/platform"
)

// AccentMode selects whether UI accent tokens follow the OS accent color or a user-chosen custom color.
type AccentMode uint8

const (
	AccentSystem AccentMode = iota // Follow system accent color (falls back to DefaultAccentHex when OS reports none)
	AccentCustom                   // User-selected custom hex color
)

const DefaultAccentHex = "#38BDF8"

const (
	MinUIScale     = 75
	MaxUIScale     = 200
	DefaultUIScale = 100
)

var (
	UIScalePresets = []int{90, 100, 110, 125, 150}
	UIScaleLadder  = []int{75, 80, 90, 100, 110, 125, 150, 175, 200}
)

// ClampUIScale normalizes a UI scale percentage to [MinUIScale, MaxUIScale], defaulting <= 0 to DefaultUIScale.
func ClampUIScale(pct int) int {
	if pct <= 0 {
		return DefaultUIScale
	}
	if pct < MinUIScale {
		return MinUIScale
	}
	if pct > MaxUIScale {
		return MaxUIScale
	}
	return pct
}

// StepUIScale steps cur along UIScaleLadder in the direction of delta (+1 up, -1 down).
func StepUIScale(cur, delta int) int {
	cur = ClampUIScale(cur)
	if delta > 0 {
		for _, v := range UIScaleLadder {
			if v > cur {
				return v
			}
		}
		return MaxUIScale
	}
	if delta < 0 {
		for i := len(UIScaleLadder) - 1; i >= 0; i-- {
			if UIScaleLadder[i] < cur {
				return UIScaleLadder[i]
			}
		}
		return MinUIScale
	}
	return cur
}

// WheelBehavior controls plain mouse wheel notches over the canvas (Ctrl+Wheel always zooms).
type WheelBehavior uint8

const (
	WheelZoom     WheelBehavior = iota // Figma cursor-anchored zoom (default)
	WheelNavigate                      // Switch previous / next image in folder
	WheelPan                           // Pan the image within the viewport
)

const MaxPhotoRadius = 32

// PhotoShadowLevel selects the shadow drawn around a photo in the viewer.
type PhotoShadowLevel int

const (
	PhotoShadowOff PhotoShadowLevel = iota
	PhotoShadowSoft
	PhotoShadowStandard
	PhotoShadowStrong
)

// OpenTargetMode controls what happens when opening new image(s) while an image is already loaded.
type OpenTargetMode uint8

const (
	OpenAskEveryTime   OpenTargetMode = iota // Ask whether to open in a new window or replace current image (default)
	OpenReplaceCurrent                       // Replace the active image in the current window
	OpenInNewWindow                          // Launch an independent window and keep current image untouched
)

// OpenViewMode controls the initial viewing mode when opening an image.
type OpenViewMode uint8

const (
	OpenViewStandard   OpenViewMode = iota // Standard viewing mode with floating Liquid Glass chrome (default)
	OpenViewPureCanvas                     // Pure Canvas mode (zero-occlusion canvas, Tab to toggle)
)

// SettingsCat identifies a section in the dedicated Settings Center screen.
type SettingsCat uint8

const (
	SettingsGeneral SettingsCat = iota
	SettingsAppearance
	SettingsViewing
	SettingsExport
	SettingsShortcuts
	SettingsAbout
)

// Settings stores persistent user preferences saved to settings.json.
type Settings struct {
	Language           string        `json:"language"`           // "auto", "zh-Hans", "zh-Hant", "en", "ja"
	AlwaysOnTop        bool          `json:"always_on_top"`      // Persist window Always On Top across restarts
	LowResourceMode    bool          `json:"low_resource_mode"`  // Reduce resource usage while viewing images
	ThemeMode          ThemeMode     `json:"theme_mode"`         // 0=Follow System (default), 1=Dark, 2=Light
	AccentMode         AccentMode    `json:"accent_mode"`        // 0=Follow System (default), 1=Custom
	AccentColor        string        `json:"accent_color,omitempty"` // Custom #RRGGBB accent color when AccentMode==AccentCustom
	UIScale            int           `json:"ui_scale,omitempty"`     // In-app UI scale percentage [75..200] (default 100 = match system DPI)
	ReduceTransparency bool          `json:"reduce_transparency"`    // Accessibility: replaces translucent flyouts with solid surfaces
	IncreaseContrast   bool          `json:"increase_contrast"`      // Accessibility: sharpens borders & hairlines
	PhotoRadius        int              `json:"photo_radius"`        // Corner radius in DIPs [0..32]
	PhotoShadow        PhotoShadowLevel `json:"photo_shadow"`
	PhotoRim           bool             `json:"photo_rim"`           // Draw a subtle outline around the photo
	WheelMode          WheelBehavior  `json:"wheel_mode"`           // 0=Zoom, 1=Prev/Next Image, 2=Pan
	OpenTarget         OpenTargetMode `json:"open_target"`          // 0=Ask, 1=Replace Current, 2=New Window
	OpenView           OpenViewMode   `json:"open_view"`            // 0=Standard Viewing, 1=Pure Canvas
	DefaultActual          bool           `json:"default_actual"`                 // false=Fit Safe Stage, true=1:1 Actual Pixels
	DefaultFitWidth        bool           `json:"default_fit_width,omitempty"`    // When true (and !DefaultActual), open images in Fit-Width reading mode
	FitNoUpscale           bool           `json:"fit_no_upscale"`                 // When true, Fit mode never upscales small images past 100% physical pixels
	LockZoom            bool           `json:"lock_zoom"`             // Preserve zoom & pan across image switches (ideal for comparisons / manga)
	Pixelated           bool           `json:"pixelated"`             // Nearest-neighbor crisp pixel zoom
	ShowAlphaGrid       bool           `json:"show_alpha_grid"`       // Show subtle checkerboard strictly inside transparent image bounds
	AlphaGridLight      bool           `json:"alpha_grid_light"`      // false=Dark checkerboard (default), true=Light checkerboard (for dark icons/logos)
	AlphaGridCustomized bool           `json:"alpha_grid_customized"` // Distinguishes explicit false from legacy missing key
	ShowFilmstrip            bool              `json:"show_filmstrip"`             // Show bottom Liquid Glass thumbnail strip when folder > 1
	FilmstripCustomized      bool              `json:"filmstrip_customized"`       // Distinguishes explicit true from legacy default migration
	AutoHideChrome           bool              `json:"auto_hide_chrome"`           // Auto-fade floating viewer chrome when pointer is idle over canvas
	AutoHideChromeCustomized bool              `json:"auto_hide_chrome_customized"` // Distinguishes explicit false from legacy missing key
	ShowMinimap              bool              `json:"show_minimap"`               // Show corner navigator minimap when zoomed > Fit
	SortMode               SortMode          `json:"sort_mode"`                // 0=Name, 1=ModTime, 2=Size, 3=Type, 4=DateTaken, 5=Shuffle
	SortDesc               bool              `json:"sort_desc"`                // Reverse sort order (e.g. newest first)
	ColorManagement        bool              `json:"color_management"`         // Apply embedded ICC + monitor ICC color management
	ColorMgmtCustomized    bool              `json:"color_mgmt_customized"`    // Distinguishes explicit false from legacy missing key
	AutoDrafts             bool              `json:"auto_drafts"`
	PreserveMetadata       bool              `json:"preserve_metadata"`        // Keep EXIF/XMP/ICC metadata when saving edited copies
	PreserveMetaCustomized bool              `json:"preserve_meta_customized"` // Distinguishes explicit false from legacy missing key
	ConfirmDelete           bool              `json:"confirm_delete"`            // Ask before sending an image to the Recycle Bin (default true)
	ConfirmDeleteCustomized bool              `json:"confirm_delete_customized"` // Distinguishes explicit false from legacy missing key
	LoopNavigation          bool              `json:"loop_navigation"`           // Wrap from last image back to first (and vice versa)
	LoopNavCustomized       bool              `json:"loop_nav_customized"`       // Distinguishes explicit false from legacy missing key
	SlideshowInterval      int               `json:"slideshow_interval"`       // Slideshow seconds per image [2..30] (default 4)
	SlideshowShuffle       bool              `json:"slideshow_shuffle,omitempty"`     // Randomize slideshow playback order
	SlideshowPureCanvas    bool              `json:"slideshow_pure_canvas,omitempty"` // Automatically enter Pure Canvas during slideshow
	ExportFormat           string            `json:"export_format"`            // "auto", ".png", ".jpg", ".webp", ".tif", ".bmp", ".avif", ".jxl"
	JPEGQuality            int               `json:"jpeg_quality"`             // 60..100 (default 92, shared across lossy codecs)
	ArchiveCLIPath         string            `json:"archive_cli_path,omitempty"`   // Optional custom path to NanaZipC.exe or 7z.exe (empty = auto-detect)
	ArchiveSpillQuotaMB    int               `json:"archive_spill_quota_mb,omitempty"` // Temp disk cache budget for solid archives [32..2048] MiB (default 256)
	ArchiveEncoding        string            `json:"archive_encoding,omitempty"`   // Optional filename encoding override ("", "auto", "utf-8", "gb18030", "shift-jis", "big5", "euc-kr", "cp437")
	MapProvider            string            `json:"map_provider,omitempty"`       // GPS map jump provider: "osm" (default), "google", "amap"
	CropGrid               string            `json:"crop_grid,omitempty"`          // Persisted crop overlay grid: "thirds" (default), "golden", "spiral", "diag", "center", "none"
	CustomCropRatio        string            `json:"custom_crop_ratio,omitempty"`  // Persisted custom aspect ratio text (e.g. "2.39:1")
	AutoCheckUpdates       bool              `json:"auto_check_updates"`               // Opt-in automatic background update check (default false)
	IncludePrereleases     bool              `json:"include_prereleases"`              // Opt-in beta / prerelease update channel (default false)
	SkippedUpdateVersion   string            `json:"skipped_update_version,omitempty"` // User-skipped latest version tag/semver
	LastUpdateCheckUnix    int64             `json:"last_update_check_unix,omitempty"` // Unix timestamp of last successful update check
	Keybindings            map[string]string `json:"keybindings,omitempty"`              // Custom shortcut overrides ("none" = unbound)
	DisableShortcutAliases bool              `json:"disable_shortcut_aliases,omitempty"` // When true, disables built-in ergonomic secondary key aliases (F/A/D/PgUp/PgDn/Alt+Enter/Mod+Shift+Z)
	CustomColors           []string          `json:"custom_colors,omitempty"`
}

// NormalizeHexColor parses a #RGB / #RRGGBB hex string and returns uppercase #RRGGBB + RGB channels.
func NormalizeHexColor(raw string) (r, g, b uint8, norm string, ok bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return 0, 0, 0, "", false
	}
	rawBytes, err := hex.DecodeString(s)
	if err != nil || len(rawBytes) != 3 {
		return 0, 0, 0, "", false
	}
	return rawBytes[0], rawBytes[1], rawBytes[2], fmt.Sprintf("#%02X%02X%02X", rawBytes[0], rawBytes[1], rawBytes[2]), true
}

// EffectiveUIScale returns the active in-app UI zoom multiplier (e.g., 1.25 for 125%).
func (s Settings) EffectiveUIScale() float32 {
	return float32(ClampUIScale(s.UIScale)) / 100.0
}

// DefaultSettings returns factory default settings tuned for neutral Dark / Light / Follow System themes.
func DefaultSettings() Settings {
	return Settings{
		Language:            "auto",
		LowResourceMode:     false,
		ThemeMode:           ThemeSystem,
		AccentMode:          AccentSystem,
		AccentColor:         DefaultAccentHex,
		UIScale:             DefaultUIScale,
		ReduceTransparency:  false,
		IncreaseContrast:    false,
		PhotoRadius:         0,
		PhotoShadow:         PhotoShadowStandard,
		PhotoRim:            true,
		WheelMode:           WheelZoom,
		OpenTarget:          OpenAskEveryTime,
		OpenView:            OpenViewStandard,
		DefaultActual:       false,
		Pixelated:           false,
		ArchiveSpillQuotaMB: 256,
		ShowAlphaGrid:       true,
		AlphaGridCustomized: true,
		ShowFilmstrip:            false,
		FilmstripCustomized:      true,
		AutoHideChrome:           true,
		AutoHideChromeCustomized: true,
		ShowMinimap:              true,
		SortMode:               SortByName,
		SortDesc:               false,
		ColorManagement:        true,
		ColorMgmtCustomized:    true,
		AutoDrafts:             true,
		PreserveMetadata:       true,
		PreserveMetaCustomized: true,
		ConfirmDelete:           true,
		ConfirmDeleteCustomized: true,
		LoopNavigation:          true,
		LoopNavCustomized:       true,
		SlideshowInterval:      4,
		ExportFormat:           "auto",
		JPEGQuality:            92,
		MapProvider:            "osm",
		CropGrid:               "thirds",
	}
}

// Sanitize clamps all loaded settings fields to valid bounds.
func (s *Settings) Sanitize() {
	if strings.EqualFold(strings.TrimSpace(s.Language), "auto") || strings.TrimSpace(s.Language) == "" {
		s.Language = "auto"
	} else if lang, ok := i18n.ParseLangCode(s.Language); ok {
		s.Language = lang.Code()
	} else {
		s.Language = "auto"
	}
	if s.ThemeMode > ThemeLight {
		s.ThemeMode = ThemeSystem
	}
	if s.AccentMode > AccentCustom {
		s.AccentMode = AccentSystem
	}
	if _, _, _, norm, ok := NormalizeHexColor(s.AccentColor); ok {
		s.AccentColor = norm
	} else {
		s.AccentColor = DefaultAccentHex
	}
	s.UIScale = ClampUIScale(s.UIScale)
	s.PhotoRadius = min(max(s.PhotoRadius, 0), MaxPhotoRadius)
	if s.PhotoShadow < PhotoShadowOff || s.PhotoShadow > PhotoShadowStrong {
		s.PhotoShadow = PhotoShadowStandard
	}
	if !s.AlphaGridCustomized {
		s.ShowAlphaGrid = true
		s.AlphaGridCustomized = true
	}
	if !s.FilmstripCustomized {
		s.ShowFilmstrip = false
		s.FilmstripCustomized = true
	}
	if !s.AutoHideChromeCustomized {
		s.AutoHideChrome = true
		s.AutoHideChromeCustomized = true
	}
	if s.WheelMode > WheelPan {
		s.WheelMode = WheelZoom
	}
	if s.OpenTarget > OpenInNewWindow {
		s.OpenTarget = OpenAskEveryTime
	}
	if s.OpenView > OpenViewPureCanvas {
		s.OpenView = OpenViewStandard
	}
	if s.DefaultActual && s.DefaultFitWidth {
		s.DefaultFitWidth = false
	}
	s.SkippedUpdateVersion = strings.TrimSpace(s.SkippedUpdateVersion)
	if s.LastUpdateCheckUnix < 0 {
		s.LastUpdateCheckUnix = 0
	}
	if s.SortMode > SortByShuffle {
		s.SortMode = SortByName
	}
	if !s.ColorMgmtCustomized {
		s.ColorManagement = true
		s.ColorMgmtCustomized = true
	}
	if !s.PreserveMetaCustomized {
		s.PreserveMetadata = true
		s.PreserveMetaCustomized = true
	}
	if !s.ConfirmDeleteCustomized {
		s.ConfirmDelete = true
		s.ConfirmDeleteCustomized = true
	}
	if !s.LoopNavCustomized {
		s.LoopNavigation = true
		s.LoopNavCustomized = true
	}
	if s.SlideshowInterval < 2 || s.SlideshowInterval > 30 {
		s.SlideshowInterval = 4
	}
	switch s.ExportFormat {
	case "auto", ".png", ".jpg", ".webp", ".tif", ".bmp", ".avif", ".jxl", ".heic":
	default:
		s.ExportFormat = "auto"
	}
	if s.JPEGQuality < 60 || s.JPEGQuality > 100 {
		s.JPEGQuality = 92
	}
	if s.ArchiveSpillQuotaMB <= 0 {
		s.ArchiveSpillQuotaMB = 256
	} else if s.ArchiveSpillQuotaMB < 32 {
		s.ArchiveSpillQuotaMB = 32
	} else if s.ArchiveSpillQuotaMB > 2048 {
		s.ArchiveSpillQuotaMB = 2048
	}
	s.ArchiveCLIPath = strings.TrimSpace(s.ArchiveCLIPath)
	s.ArchiveEncoding = sanitizeArchiveEncoding(s.ArchiveEncoding)
	switch strings.ToLower(strings.TrimSpace(s.MapProvider)) {
	case "osm", "google", "amap":
		s.MapProvider = strings.ToLower(strings.TrimSpace(s.MapProvider))
	default:
		s.MapProvider = "osm"
	}
	switch strings.ToLower(strings.TrimSpace(s.CropGrid)) {
	case "thirds", "golden", "spiral", "diag", "center", "none":
		s.CropGrid = strings.ToLower(strings.TrimSpace(s.CropGrid))
	default:
		s.CropGrid = "thirds"
	}
	s.CustomCropRatio = strings.TrimSpace(s.CustomCropRatio)
	if len(s.CustomCropRatio) > 32 {
		s.CustomCropRatio = s.CustomCropRatio[:32]
	}
	if len(s.CustomColors) > 0 {
		seenCol := make(map[string]struct{}, len(s.CustomColors))
		cleanCol := make([]string, 0, min(len(s.CustomColors), 6))
		for _, c := range s.CustomColors {
			_, _, _, norm, ok := NormalizeHexColor(c)
			if !ok {
				continue
			}
			if _, exists := seenCol[norm]; exists {
				continue
			}
			seenCol[norm] = struct{}{}
			cleanCol = append(cleanCol, norm)
			if len(cleanCol) >= 6 {
				break
			}
		}
		s.CustomColors = cleanCol
	}
	if len(s.Keybindings) > 0 {
		cleanKB := make(map[string]string, len(s.Keybindings))
		for rawID, spec := range s.Keybindings {
			def, ok := LookupShortcutDef(ShortcutID(rawID))
			if !ok {
				continue
			}
			kc, unbound, valid := ParseKeySpec(spec)
			if !valid {
				continue
			}
			if unbound {
				cleanKB[rawID] = ShortcutUnboundSpec
				continue
			}
			defKC, _, _ := ParseKeySpec(def.DefaultSpec)
			if kc != defKC {
				cleanKB[rawID] = FormatKeySpec(kc)
			}
		}
		if len(cleanKB) == 0 {
			s.Keybindings = nil
		} else {
			s.Keybindings = cleanKB
		}
	}
}

// DefaultSettingsPath returns the persistent path for aicsiy settings.json.
// Automatically uses the executable directory when running in portable mode (portable.txt / local settings.json).
func DefaultSettingsPath() string {
	dir := platform.AppDataDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "settings.json")
}

type pendingSaveEntry struct {
	path string
	cfg  Settings
	gen  uint64
}

var (
	pendingSaveMu     sync.Mutex
	pendingSaves      = map[string]pendingSaveEntry{}
	pendingSaveGen    uint64
	pendingSaveSignal = make(chan struct{}, 1)
	pendingSaveOnce   sync.Once

	settingsWriteMu   sync.Mutex
	settingsPathLocks = map[string]*sync.Mutex{}
)

func lockSettingsPath(key string) *sync.Mutex {
	settingsWriteMu.Lock()
	m, ok := settingsPathLocks[key]
	if !ok {
		m = &sync.Mutex{}
		settingsPathLocks[key] = m
	}
	settingsWriteMu.Unlock()
	m.Lock()
	return m
}

func cloneSettings(cfg Settings) Settings {
	cfg.CustomColors = append([]string(nil), cfg.CustomColors...)
	if len(cfg.Keybindings) > 0 {
		kb := make(map[string]string, len(cfg.Keybindings))
		for k, v := range cfg.Keybindings {
			kb[k] = v
		}
		cfg.Keybindings = kb
	}
	return cfg
}

func sanitizeArchiveEncoding(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "", "auto":
		return ""
	case "utf-8", "utf8", "65001":
		return "utf-8"
	case "gb18030", "gbk", "gb2312", "cp936", "936":
		return "gb18030"
	case "shift-jis", "shift_jis", "shiftjis", "sjis", "cp932", "932":
		return "shift-jis"
	case "big5", "cp950", "950":
		return "big5"
	case "euc-kr", "euckr", "cp949", "949":
		return "euc-kr"
	case "cp437", "437":
		return "cp437"
	default:
		if n, err := strconv.Atoi(s); err == nil && n > 0 && n <= 65535 {
			return strconv.Itoa(n)
		}
		return ""
	}
}

func settingsMapKey(path string) string {
	return platform.PathKey(filepath.Clean(path))
}

func startAsyncSettingsWriter() {
	go func() {
		for range pendingSaveSignal {
			// Coalesce burst updates (e.g. 165Hz slider dragging or rapid wheel photo navigation)
			// so scrubbing never triggers repeated SSD fsync storms; OnBeforeQuit flushes synchronously.
			time.Sleep(350 * time.Millisecond)
			flushAllPendingSettings()
		}
	}()
}

func flushAllPendingSettings() {
	for {
		pendingSaveMu.Lock()
		if len(pendingSaves) == 0 {
			pendingSaveMu.Unlock()
			return
		}
		keys := make([]string, 0, len(pendingSaves))
		for k := range pendingSaves {
			keys = append(keys, k)
		}
		pendingSaveMu.Unlock()

		for _, key := range keys {
			pm := lockSettingsPath(key)
			pendingSaveMu.Lock()
			item, ok := pendingSaves[key]
			pendingSaveMu.Unlock()
			if !ok {
				pm.Unlock()
				continue
			}
			_ = writeSettingsToDisk(item.path, item.cfg)
			pendingSaveMu.Lock()
			if cur, ok := pendingSaves[key]; ok && cur.gen == item.gen {
				delete(pendingSaves, key)
			}
			pendingSaveMu.Unlock()
			pm.Unlock()
		}
	}
}

// SaveSettingsAsync enqueues a non-blocking, coalesced atomic settings write off the UI thread.
func SaveSettingsAsync(path string, cfg Settings) {
	if path == "" {
		return
	}
	cfg.Sanitize()
	snap := cloneSettings(cfg)
	key := settingsMapKey(path)

	pendingSaveOnce.Do(startAsyncSettingsWriter)
	pendingSaveMu.Lock()
	pendingSaveGen++
	pendingSaves[key] = pendingSaveEntry{path: path, cfg: snap, gen: pendingSaveGen}
	pendingSaveMu.Unlock()

	select {
	case pendingSaveSignal <- struct{}{}:
	default:
	}
}

// FlushPendingSettings synchronously writes all queued async settings updates (e.g. before app exit).
func FlushPendingSettings() {
	flushAllPendingSettings()
}

// LoadSettings reads settings from path, falling back cleanly to DefaultSettings on any error.
func LoadSettings(path string) Settings {
	cfg := DefaultSettings()
	if path == "" {
		return cfg
	}
	key := settingsMapKey(path)
	pendingSaveMu.Lock()
	if pend, ok := pendingSaves[key]; ok {
		out := cloneSettings(pend.cfg)
		pendingSaveMu.Unlock()
		return out
	}
	pendingSaveMu.Unlock()

	data, err := os.ReadFile(path)
	if err != nil {
		return cfg
	}
	cfg.AlphaGridCustomized = false
	cfg.FilmstripCustomized = false
	cfg.AutoHideChromeCustomized = false
	cfg.ColorMgmtCustomized = false
	cfg.PreserveMetaCustomized = false
	cfg.ConfirmDeleteCustomized = false
	cfg.LoopNavCustomized = false
	if err := json.Unmarshal(data, &cfg); err != nil {
		return DefaultSettings()
	}
	cfg.Sanitize()
	return cfg
}

// SaveSettings writes cfg atomically to path, serialized per path against async flushes.
func SaveSettings(path string, cfg Settings) error {
	if path == "" {
		return nil
	}
	cfg.Sanitize()
	snap := cloneSettings(cfg)
	key := settingsMapKey(path)

	pm := lockSettingsPath(key)
	defer pm.Unlock()

	pendingSaveMu.Lock()
	pendingSaveGen++
	gen := pendingSaveGen
	pendingSaves[key] = pendingSaveEntry{path: path, cfg: snap, gen: gen}
	pendingSaveMu.Unlock()

	err := writeSettingsToDisk(path, snap)

	pendingSaveMu.Lock()
	if cur, ok := pendingSaves[key]; ok && cur.gen == gen {
		delete(pendingSaves, key)
	}
	pendingSaveMu.Unlock()
	return err
}

func writeSettingsToDisk(path string, cfg Settings) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	_ = os.Chmod(tmpPath, 0o644)
	var renameErr error
	for attempt := 0; attempt < 6; attempt++ {
		if renameErr = os.Rename(tmpPath, path); renameErr == nil {
			return nil
		}
		if attempt+1 < 6 {
			time.Sleep(15 * time.Millisecond)
		}
	}
	_ = os.Remove(tmpPath)
	return renameErr
}
