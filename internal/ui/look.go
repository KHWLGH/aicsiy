package ui

import (
	"os"
	"runtime"
	"strings"
	"sync"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

// PlatformLook identifies the active desktop chrome & typography adaptation.
type PlatformLook uint8

const (
	LookWindows PlatformLook = iota
	LookMacOS
	LookLinux
)

// LookProfile captures platform-idiomatic desktop details while keeping a unified
// cross-platform desktop frosted visual grammar across all operating systems.
type LookProfile struct {
	NativeWindowChrome bool // OS renders window buttons (macOS traffic lights / Linux CSD)
	FontUI             string
	FontMono           string
	CmdSymbol          string
}

const (
	FontUIMacOS   = "SF Pro Text, -apple-system, BlinkMacSystemFont, PingFang SC, sans-serif"
	FontUIWindows = "Segoe UI Variable Text, Segoe UI, -apple-system, BlinkMacSystemFont, PingFang SC, Microsoft YaHei UI, Noto Sans CJK SC, sans-serif"
	FontUILinux   = "Inter, Cantarell, Noto Sans, Noto Sans CJK SC, sans-serif"

	FontMonoMacOS   = "SF Mono, Menlo, PingFang SC, monospace"
	FontMonoWindows = "Cascadia Mono, SF Mono, Consolas, Menlo, PingFang SC, Microsoft YaHei UI, Noto Sans CJK SC, monospace"
	FontMonoLinux   = "JetBrains Mono, DejaVu Sans Mono, Noto Sans CJK SC, monospace"
)

// Curated darkroom-tuned accent swatches for Settings -> Appearance -> Custom Accent.
var AccentSwatches = []struct {
	Hex   string
	NameZ string
	NameE string
}{
	{"#38BDF8", "冰青", "Ice Cyan"},
	{"#3B82F6", "蔚蓝", "Blue"},
	{"#8B5CF6", "暮紫", "Violet"},
	{"#EC4899", "绯粉", "Rose"},
	{"#F97316", "暖橙", "Orange"},
	{"#EAB308", "琥珀", "Amber"},
	{"#10B981", "翠绿", "Emerald"},
	{"#94A3B8", "曜银", "Silver"},
}

var (
	activeLookOnce   sync.Once
	activeLookCached PlatformLook
	// activeLookLive is false in production (caching AICSIY_LOOK once via sync.Once) and set to
	// true only in test init() so t.Setenv("AICSIY_LOOK", ...) works dynamically across unit tests.
	activeLookLive bool
)

func resolveActiveLook() PlatformLook {
	if env := strings.TrimSpace(strings.ToLower(os.Getenv("AICSIY_LOOK"))); env != "" {
		switch env {
		case "mac", "macos", "darwin":
			return LookMacOS
		case "win", "windows":
			return LookWindows
		case "linux", "gtk", "gnome":
			return LookLinux
		}
	}
	switch runtime.GOOS {
	case "darwin":
		return LookMacOS
	case "linux":
		return LookLinux
	default:
		return LookWindows
	}
}

// ActiveLook resolves the current desktop look, honoring AICSIY_LOOK=macos|windows|linux
// for cross-platform visual testing and headless screenshot verification.
func ActiveLook() PlatformLook {
	if activeLookLive {
		return resolveActiveLook()
	}
	activeLookOnce.Do(func() {
		activeLookCached = resolveActiveLook()
	})
	return activeLookCached
}

// CurrentLookProfile returns the active platform chrome & typography profile.
func CurrentLookProfile() LookProfile {
	switch ActiveLook() {
	case LookMacOS:
		return LookProfile{
			NativeWindowChrome: true,
			FontUI:             FontUIMacOS,
			FontMono:           FontMonoMacOS,
			CmdSymbol:          "⌘",
		}
	case LookLinux:
		return LookProfile{
			NativeWindowChrome: false,
			FontUI:             FontUILinux,
			FontMono:           FontMonoLinux,
			CmdSymbol:          "Ctrl+",
		}
	default:
		return LookProfile{
			NativeWindowChrome: false,
			FontUI:             FontUIWindows,
			FontMono:           FontMonoWindows,
			CmdSymbol:          "Ctrl+",
		}
	}
}

func cmdKeySymbol() string {
	return CurrentLookProfile().CmdSymbol
}

// formatPlatformShortcutText rewrites factory Ctrl+/Alt+ shortcut labels into macOS ⌘/⌥ glyphs
// when running under LookMacOS, leaving Windows/Linux labels untouched.
func formatPlatformShortcutText(s string) string {
	if ActiveLook() != LookMacOS || (!strings.Contains(s, "Ctrl+") && !strings.Contains(s, "Alt+")) {
		return s
	}
	s = strings.ReplaceAll(s, "Ctrl+Shift+", "⇧⌘")
	s = strings.ReplaceAll(s, "Ctrl+Alt+", "⌥⌘")
	s = strings.ReplaceAll(s, "Ctrl+", "⌘")
	s = strings.ReplaceAll(s, "Alt+", "⌥")
	return s
}

func ensureAccentContrast(base myui.Color, dark bool) myui.Color {
	luma := 0.2126*float32(base.R) + 0.7152*float32(base.G) + 0.0722*float32(base.B)
	if dark {
		if luma < 112 {
			t := clamp32F((112-luma)/145.0, 0.16, 0.56)
			base = base.Mix(myui.RGB(255, 255, 255), t)
		}
		return base
	}
	// Light theme: ensure accents have crisp WCAG contrast on white (#FFFFFF) & soft gray (#F3F3F5).
	if luma > 124 {
		t := clamp32F((luma-110)/145.0, 0.22, 0.54)
		base = base.Mix(myui.RGB(0, 12, 24), t)
	}
	return base
}

type themeSyncKey struct {
	dark        bool
	accentMode  app.AccentMode
	accentColor string
	sysAccent   myui.Color
	look        PlatformLook
}

var (
	globalThemeSyncValid bool
	globalThemeSyncKey   themeSyncKey
)

// syncActiveAccent resolves the active theme polarity (Dark/Light) and accent color from Settings
// (Follow System vs Custom), memoizing package palette tokens + MyGo ui.Theme so steady frames
// perform zero color-table writes, hex parses, or Theme allocations.
func (a *AppUI) syncActiveAccent(c *myui.Context) {
	dark := true
	accentMode := app.AccentSystem
	accentColor := ""
	if a.State != nil {
		dark = a.State.EffectiveDark()
		accentMode = a.State.Settings.AccentMode
		accentColor = a.State.Settings.AccentColor
	}
	var sysAccent myui.Color
	if accentMode != app.AccentCustom && c != nil {
		sysAccent = c.Preferences().Accent
	}
	look := ActiveLook()
	key := themeSyncKey{
		dark:        dark,
		accentMode:  accentMode,
		accentColor: accentColor,
		sysAccent:   sysAccent,
		look:        look,
	}
	if a.themeSyncValid && a.themeSyncKey == key && a.theme != nil &&
		globalThemeSyncValid && globalThemeSyncKey == key {
		return
	}

	applyThemePalette(dark)

	base := myui.Hex(app.DefaultAccentHex)
	if accentMode == app.AccentCustom {
		if r, g, b, _, ok := app.NormalizeHexColor(accentColor); ok {
			base = myui.RGB(r, g, b)
		}
	} else if sysAccent.A > 0 {
		base = myui.RGB(sysAccent.R, sysAccent.G, sysAccent.B)
	}
	base = ensureAccentContrast(base, dark)

	var bright, btnBg, btnHover, btnPressed, accentFg myui.Color
	if dark {
		bright = base.Mix(myui.RGB(255, 255, 255), 0.28)
		luma := (0.2126*float32(base.R) + 0.7152*float32(base.G) + 0.0722*float32(base.B)) / 255.0
		btnBg = base
		if luma >= 0.44 && luma < 0.72 {
			btnBg = base.Mix(myui.RGB(255, 255, 255), 0.14)
		}
		btnLuma := (0.2126*float32(btnBg.R) + 0.7152*float32(btnBg.G) + 0.0722*float32(btnBg.B)) / 255.0
		btnHover = btnBg.Mix(myui.RGB(255, 255, 255), 0.14)
		btnPressed = btnBg.Mix(myui.RGB(0, 0, 0), 0.12)
		accentFg = myui.Hex("#FFFFFF")
		if btnLuma >= 0.44 {
			accentFg = myui.Hex("#0A0D10")
		}
		ColorAccentSoft = base.Alpha(0.12)
		ColorAccentBorder = base.Alpha(0.78)
		ColorAccentBorderStrong = bright.Alpha(0.92)
		ColorAccentSolidBg = base.Mix(myui.RGB(28, 28, 28), 0.72)
		ColorAccentSolidHover = base.Mix(myui.RGB(28, 28, 28), 0.58)
	} else {
		bright = base.Mix(myui.RGB(0, 0, 0), 0.12)
		btnBg = base
		btnHover = btnBg.Mix(myui.RGB(0, 0, 0), 0.10)
		btnPressed = btnBg.Mix(myui.RGB(0, 0, 0), 0.20)
		accentFg = myui.Hex("#FFFFFF")
		ColorAccentSoft = base.Alpha(0.11)
		ColorAccentBorder = base.Alpha(0.84)
		ColorAccentBorderStrong = bright.Alpha(0.95)
		ColorAccentSolidBg = base.Mix(myui.RGB(255, 255, 255), 0.84)
		ColorAccentSolidHover = base.Mix(myui.RGB(255, 255, 255), 0.76)
	}

	ColorAccentCyan = base
	ColorAccentBright = bright
	ColorAccentBtnBg = btnBg
	ColorAccentBtnHover = btnHover
	ColorAccentBtnPressed = btnPressed
	ColorAccentText = accentFg
	ColorAccentHover = btnHover
	ColorAccentPressed = btnPressed

	syncMyGoTheme(a.theme, dark)
	a.themeSyncKey = key
	a.themeSyncValid = true
	a.themeSyncCount++
	globalThemeSyncKey = key
	globalThemeSyncValid = true
}

// MaterialTelemetry tracks per-frame desktop surface usage so tests can assert
// consistent Fluent 2 Acrylic usage without dynamic material jumping.
type MaterialTelemetry struct {
	acrylicDrawCount int // Consistent Desktop Frosted Acrylic surfaces
}

// LastFrameAcrylicCount reports how many Desktop Frosted Acrylic surfaces were mounted in the last frame.
func (a *AppUI) LastFrameAcrylicCount() int {
	return a.telemetry.acrylicDrawCount
}

func (a *AppUI) effectiveReduceTransparency() bool {
	if a.State != nil && a.State.Settings.ReduceTransparency {
		return true
	}
	return a.sysReduceTrans
}

func (a *AppUI) effectiveIncreaseContrast() bool {
	if a.State != nil && a.State.Settings.IncreaseContrast {
		return true
	}
	return a.sysIncContrast
}
