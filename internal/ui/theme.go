package ui

import (
	"aicsiy/internal/app"

	"github.com/egoist/mygo/plugins/glass"
	myui "github.com/egoist/mygo/ui"
)

// Unified aicsiy Apple HIG Liquid Glass & Darkroom design tokens.
//
// Layering Principle (Apple Human Interface Guidelines):
//   1. Navigation & Transient Floating Layer -> glass.Glass (Regular / Clear, zero muddy drop shadows)
//   2. Content & Panel Interior Layer        -> Calm standard matte grouped surfaces (zero Glass-on-Glass)
var (
	ColorDarkroomBg     = myui.Hex("#161618")              // Reference neutral darkroom charcoal
	ColorAcrylicVeil    = myui.RGBA(12, 13, 16, 0.14)      // Whisper-light 14% stabilizer so 86% native OS Dark Acrylic shines through!
	ColorPureBlackBg    = myui.Hex("#0A0A0C")              // OLED pure black
	ColorTextPrimary    = myui.Hex("#F4F6FA")              // Crisp primary label
	ColorTextSecondary  = myui.Hex("#A8B0BE")              // Balanced secondary label
	ColorTextMuted      = myui.Hex("#6E7685")              // Quiet metadata / hint label
	ColorAccentCyan     = myui.Hex("#38BDF8")              // Signature subtle ice-cyan accent
	ColorAccentBright   = myui.Hex("#7DD3FC")              // Highlighted accent text/icon
	ColorAccentSoft     = myui.RGBA(56, 189, 248, 0.16)    // Subtle active tint
	ColorAccentBorder   = myui.RGBA(56, 189, 248, 0.42)    // Subtle active border
	ColorPillBorder     = myui.RGBA(255, 255, 255, 0.14)   // Hairline rim fallback
	ColorPillHover      = myui.RGBA(255, 255, 255, 0.09)   // Standard subtle hover fill
	ColorPillActive     = myui.RGBA(255, 255, 255, 0.15)   // Standard active segmented thumb fill
	ColorMatteCardBg    = myui.RGBA(255, 255, 255, 0.045)  // Calm matte inner card surface (non-glass)
	ColorMatteCardHover = myui.RGBA(255, 255, 255, 0.075)  // Calm matte card hover
	ColorMatteTrackBg   = myui.RGBA(0, 0, 0, 0.24)         // Segmented control recessed track
	ColorMatteBorder    = myui.RGBA(255, 255, 255, 0.065)  // Quiet hairline on matte cards
	ColorHairline       = myui.RGBA(255, 255, 255, 0.075)  // Section divider
	ColorDrawerSep      = myui.RGBA(255, 255, 255, 0.10)   // Vertical sidebar separator
	ColorPhotoShadow       = myui.RGBA(0, 0, 0, 0.48)         // Gallery print shadow behind photo
	ColorModalShadow       = myui.RGBA(0, 0, 0, 0.66)         // Elevation shadow strictly for modal windows
	ColorModalBorder       = myui.RGBA(255, 255, 255, 0.13)   // Crisp macOS dark window perimeter hairline
	ColorSettingsSidebarBg = myui.RGBA(37, 38, 43, 0.94)      // macOS System Settings dark sidebar vibrancy
	ColorSettingsContentBg = myui.Hex("#1E1E22")              // 100% opaque macOS dark windowBackgroundColor (zero photo bleed)
	ColorSettingsHeaderBg  = myui.Hex("#222328")              // Subtle macOS dark toolbar strip
	ColorKeyCapBg       = myui.RGBA(255, 255, 255, 0.07)   // Keyboard shortcut badge fill
	ColorKeyCapBorder   = myui.RGBA(255, 255, 255, 0.12)   // Keyboard shortcut badge border
	ColorDangerHover    = myui.RGBA(239, 68, 68, 0.82)     // Window close button hover fill
	ColorDangerSoft     = myui.RGBA(239, 68, 68, 0.16)     // Destructive action subtle fill
	ColorDangerText     = myui.Hex("#FCA5A5")              // Destructive action text
	ColorCropBorder     = myui.RGBA(255, 255, 255, 0.96)   // Crisp white crop bracket
	ColorCropMask       = myui.RGBA(10, 11, 14, 0.58)      // Dimmed area outside crop frame
)

// PillGlassFor returns authentic Apple NSGlassEffectView Liquid Glass for floating navigation bars & pills.
func PillGlassFor(preset app.GlassPreset, interactive bool) glass.Glass {
	switch preset {
	case app.GlassVivid:
		return glass.Glass{
			Style:       glass.Regular,
			Clarity:     0.28,
			Interactive: interactive,
		}
	case app.GlassCrystal:
		return glass.Glass{
			Style:       glass.Clear,
			Tint:        myui.RGBA(18, 20, 26, 0.16),
			Clarity:     0.52,
			Interactive: interactive,
		}
	default: // GlassStandard — exact macOS 26/27 NSGlassEffectView Regular calibration
		return glass.Glass{
			Style:       glass.Regular,
			Clarity:     0.0,
			Interactive: interactive,
		}
	}
}

// ClearStageGlassFor returns high-clarity optical lens glass used ONLY when a zoomed photo
// glides directly underneath floating navigation pills.
func ClearStageGlassFor(preset app.GlassPreset, interactive bool) glass.Glass {
	clarity := float32(0.42)
	if preset == app.GlassVivid {
		clarity = 0.56
	} else if preset == app.GlassCrystal {
		clarity = 0.72
	}
	return glass.Glass{
		Style:       glass.Clear,
		Tint:        myui.RGBA(14, 16, 22, 0.38),
		Clarity:     clarity,
		Interactive: interactive,
	}
}

// DrawerGlassFor returns the outer frosted sidebar material (used once on the drawer container;
// inner children strictly use matte standard surfaces to avoid Glass-on-Glass).
func DrawerGlassFor(preset app.GlassPreset) glass.Glass {
	switch preset {
	case app.GlassVivid:
		return glass.Glass{Style: glass.Regular, Tint: myui.RGBA(20, 22, 28, 0.24), Clarity: 0.42}
	case app.GlassCrystal:
		return glass.Glass{Style: glass.Regular, Tint: myui.RGBA(20, 22, 28, 0.16), Clarity: 0.58}
	default:
		return glass.Glass{Style: glass.Regular, Tint: myui.RGBA(20, 22, 28, 0.32), Clarity: 0.24}
	}
}

// ModalGlassFor returns the outer floating sheet material for Settings, Command Palette & Context Menus.
func ModalGlassFor(preset app.GlassPreset) glass.Glass {
	switch preset {
	case app.GlassVivid:
		return glass.Glass{Style: glass.Regular, Tint: myui.RGBA(18, 20, 26, 0.38), Clarity: 0.32}
	case app.GlassCrystal:
		return glass.Glass{Style: glass.Regular, Tint: myui.RGBA(18, 20, 26, 0.28), Clarity: 0.46}
	default:
		return glass.Glass{Style: glass.Regular, Tint: myui.RGBA(18, 20, 26, 0.48), Clarity: 0.20}
	}
}

func PillGlass(interactive bool) glass.Glass       { return PillGlassFor(app.GlassStandard, interactive) }
func ClearStageGlass(interactive bool) glass.Glass { return ClearStageGlassFor(app.GlassStandard, interactive) }
func DrawerGlass() glass.Glass                     { return DrawerGlassFor(app.GlassStandard) }
func ModalGlass() glass.Glass                      { return ModalGlassFor(app.GlassStandard) }

// StyleMatteCard styles a Content-Layer grouped card with calm, non-reflective Apple HIG dark surface.
func StyleMatteCard(elem myui.Element, radius float32) myui.Element {
	return elem.Radius(radius).Background(ColorMatteCardBg).Border(1, ColorMatteBorder)
}

// StyleSegmentedTrack styles a recessed segmented control container inside a sidebar or modal.
func StyleSegmentedTrack(elem myui.Element, radius float32) myui.Element {
	return elem.Radius(radius).Background(ColorMatteTrackBg).Border(1, ColorMatteBorder)
}

// StyleMattePill styles an interactive button or segmented item inside a panel or toolbar WITHOUT
// stacking nested Liquid Glass or specular lines ("Avoid Glass-on-Glass").
func StyleMattePill(elem myui.Element, radius float32, active, hovered bool) myui.Element {
	elem.Radius(radius)
	if active {
		return elem.Background(ColorPillActive).Border(1, myui.RGBA(255, 255, 255, 0.14))
	}
	if hovered {
		return elem.Background(ColorPillHover)
	}
	return elem
}

// StyleSubtleBtn styles a standalone secondary button inside a panel (quiet matte fill + subtle border).
func StyleSubtleBtn(elem myui.Element, radius float32, active, hovered bool) myui.Element {
	elem.Radius(radius)
	if active {
		return elem.Background(ColorAccentSoft).Border(1, ColorAccentBorder)
	}
	if hovered {
		return elem.Background(ColorMatteCardHover).Border(1, myui.RGBA(255, 255, 255, 0.12))
	}
	return elem.Background(ColorMatteCardBg).Border(1, ColorMatteBorder)
}

// StyleGlassCard aliases to StyleSubtleBtn so legacy callers never produce Glass-on-Glass glare.
func StyleGlassCard(elem myui.Element, radius float32, active, hovered bool) myui.Element {
	return StyleSubtleBtn(elem, radius, active, hovered)
}

// DarkroomTheme builds the custom MyGo ui.Theme tailored for aicsiy.
func DarkroomTheme() *myui.Theme {
	t := myui.DarkTheme()
	t.Dark = true
	t.Background = ColorDarkroomBg
	t.Surface = myui.Hex("#1E2026")
	t.SurfaceHover = myui.Hex("#282B33")
	t.SurfacePressed = myui.Hex("#323640")
	t.Border = ColorMatteBorder
	t.Text = ColorTextPrimary
	t.TextMuted = ColorTextSecondary
	t.Accent = ColorAccentCyan
	t.AccentHover = myui.Hex("#56CCF9")
	t.AccentPressed = myui.Hex("#0EA5E9")
	t.AccentText = myui.Hex("#0B1117")
	t.InactiveAccent = ColorAccentCyan
	t.Radius = 10
	t.FontSize = 13
	return t
}
