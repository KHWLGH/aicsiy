package ui

import (
	"os"
	"runtime"
	"strings"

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
	Look               PlatformLook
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

// ActiveLook resolves the current desktop look, honoring AICSIY_LOOK=macos|windows|linux
// for cross-platform visual testing and headless screenshot verification.
func ActiveLook() PlatformLook {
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

// CurrentLookProfile returns the active platform chrome & typography profile.
func CurrentLookProfile() LookProfile {
	switch ActiveLook() {
	case LookMacOS:
		return LookProfile{
			Look:               LookMacOS,
			NativeWindowChrome: true,
			FontUI:             FontUIMacOS,
			FontMono:           FontMonoMacOS,
			CmdSymbol:          "⌘",
		}
	case LookLinux:
		return LookProfile{
			Look:               LookLinux,
			NativeWindowChrome: false,
			FontUI:             FontUILinux,
			FontMono:           FontMonoLinux,
			CmdSymbol:          "Ctrl+",
		}
	default:
		return LookProfile{
			Look:               LookWindows,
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

// formatPlatformShortcutText rewrites factory Ctrl+ shortcut labels into macOS ⌘ glyphs
// when running under LookMacOS, leaving Windows/Linux labels untouched.
func formatPlatformShortcutText(s string) string {
	if ActiveLook() != LookMacOS || !strings.Contains(s, "Ctrl+") {
		return s
	}
	s = strings.ReplaceAll(s, "Ctrl+Shift+", "⇧⌘")
	s = strings.ReplaceAll(s, "Ctrl+Alt+", "⌥⌘")
	s = strings.ReplaceAll(s, "Ctrl+", "⌘")
	return s
}

func ensureDarkroomAccentContrast(base myui.Color) myui.Color {
	luma := 0.2126*float32(base.R) + 0.7152*float32(base.G) + 0.0722*float32(base.B)
	if luma < 112 {
		t := clamp32F((112-luma)/145.0, 0.16, 0.56)
		base = base.Mix(myui.RGB(255, 255, 255), t)
	}
	return base
}

// syncActiveAccent resolves the active accent color from Settings (Follow System vs Custom)
// and synchronizes UI tokens + theme colors every frame without allocation overhead.
func (a *AppUI) syncActiveAccent(c *myui.Context) {
	base := myui.Hex(app.DefaultAccentHex)
	if a.State != nil && a.State.Settings.AccentMode == app.AccentCustom {
		if r, g, b, _, ok := app.NormalizeHexColor(a.State.Settings.AccentColor); ok {
			base = myui.RGB(r, g, b)
		}
	} else if c != nil {
		if sys := c.Preferences().Accent; sys.A > 0 {
			base = myui.RGB(sys.R, sys.G, sys.B)
		}
	}
	base = ensureDarkroomAccentContrast(base)

	bright := base.Mix(myui.RGB(255, 255, 255), 0.34)
	// Calibrated velvety Fluent 2 dark-mode button fill: tones down overly bright neon accents
	// so primary CTAs (Save / Open Image / Save As) stay rich, calm, and legible with crisp white text.
	luma := (0.2126*float32(base.R) + 0.7152*float32(base.G) + 0.0722*float32(base.B)) / 255.0
	btnBg := base
	if luma > 0.48 {
		t := clamp32F((luma-0.36)/0.64, 0.24, 0.46)
		btnBg = base.Mix(myui.RGB(10, 22, 34), t)
	}
	btnHover := btnBg.Mix(myui.RGB(255, 255, 255), 0.12)
	btnPressed := btnBg.Mix(myui.RGB(0, 0, 0), 0.14)
	toggleKnob := myui.Hex("#FFFFFF")
	if luma >= 0.44 {
		toggleKnob = myui.Hex("#0B1117")
	}

	ColorAccentCyan = base
	ColorAccentBright = bright
	ColorAccentBtnBg = btnBg
	ColorAccentBtnHover = btnHover
	ColorAccentBtnPressed = btnPressed
	ColorAccentText = toggleKnob
	ColorAccentSoft = base.Alpha(0.18)
	ColorAccentHover = btnHover
	ColorAccentPressed = btnPressed
	ColorAccentBorder = base.Mix(myui.RGB(255, 255, 255), 0.22).Alpha(0.46)
	ColorAccentBorderStrong = base.Mix(myui.RGB(255, 255, 255), 0.36).Alpha(0.76)
	ColorAccentSolidBg = base.Mix(myui.RGB(24, 24, 26), 0.72)
	ColorAccentSolidHover = base.Mix(myui.RGB(24, 24, 26), 0.58)

	if a.theme != nil {
		a.theme.Accent = base
		a.theme.AccentHover = btnHover
		a.theme.AccentPressed = btnPressed
		a.theme.AccentText = myui.Hex("#FFFFFF")
		a.theme.InactiveAccent = base
		a.theme.Selection = base.Alpha(0.34)
		a.theme.Focus = bright.Alpha(0.55)
		a.theme.Font = CurrentLookProfile().FontUI
	}
}

// MaterialTelemetry tracks per-frame desktop surface usage so tests can assert
// zero square-box Liquid Glass lensing abuse and zero dynamic material jumping.
type MaterialTelemetry struct {
	refractionDrawCount int // Optical lens shaders on square boxes (must stay 0!)
	acrylicDrawCount    int // Consistent Desktop Frosted Acrylic surfaces
}

// LastFrameGlassCount reports how many square-box Liquid Glass lens shaders ran in the last frame.
// Under the Desktop Frosted Acrylic architecture this stays strictly 0.
func (a *AppUI) LastFrameGlassCount() int {
	return a.telemetry.refractionDrawCount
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
