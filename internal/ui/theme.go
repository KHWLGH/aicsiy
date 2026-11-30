package ui

import (
	"time"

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
	ColorDarkroomBg          = myui.Hex("#22252C")              // Studio Matte neutral mid-dark gray
	ColorAcrylicVeil         = myui.RGBA(10, 12, 18, 0.03)      // Near-zero 3% veil so 97% genuine Windows 11 Dark Acrylic shines through
	ColorAcrylicVeilInactive = myui.RGBA(16, 18, 24, 0.74)      // Harmonized unfocused darkroom slate masking DWM's flat #2B2B2B inactive fallback
	ColorPureBlackBg         = myui.Hex("#060608")              // Zero-glow OLED pure black
	ColorAmbientBaseBg       = myui.Hex("#141720")              // Base studio slate under Ambient Glow aura
	ColorGalleryLightBg      = myui.Hex("#ECEEF2")              // Soft warm-neutral Gallery Light mat
	ColorTextPrimary       = myui.Hex("#F8FAFC")              // High-contrast crisp white primary label
	ColorTextSecondary     = myui.Hex("#CBD5E1")              // Clear readable secondary label
	ColorTextMuted         = myui.Hex("#8B95A5")              // Legible quiet metadata / hint label
	ColorAccentCyan        = myui.Hex("#38BDF8")              // Signature subtle ice-cyan accent
	ColorAccentBright      = myui.Hex("#7DD3FC")              // Highlighted accent text/icon
	ColorAccentSoft        = myui.RGBA(56, 189, 248, 0.20)    // Subtle luminous active tint
	ColorAccentBorder      = myui.RGBA(56, 189, 248, 0.50)    // Crisp active border
	ColorPillBorder        = myui.RGBA(255, 255, 255, 0.18)   // Luminous hairline rim
	ColorPillHover         = myui.RGBA(255, 255, 255, 0.12)   // Frosted hover fill
	ColorPillActive        = myui.RGBA(255, 255, 255, 0.20)   // Luminous active glass thumb fill
	ColorMatteCardBg       = myui.RGBA(255, 255, 255, 0.065)  // Translucent frosted card surface
	ColorMatteCardHover    = myui.RGBA(255, 255, 255, 0.12)   // Frosted card hover
	ColorMatteTrackBg      = myui.RGBA(0, 0, 0, 0.34)         // Recessed segmented control track
	ColorMatteBorder       = myui.RGBA(255, 255, 255, 0.10)   // Crisp frosted card hairline
	ColorHairline          = myui.RGBA(255, 255, 255, 0.09)   // Section divider
	ColorDrawerSep         = myui.RGBA(255, 255, 255, 0.12)   // Vertical sidebar separator
	ColorPhotoShadow       = myui.RGBA(0, 0, 0, 0.48)         // Gallery print shadow behind photo
	ColorModalShadow       = myui.RGBA(0, 0, 0, 0.66)         // Elevation shadow strictly for modal windows
	ColorModalBorder       = myui.RGBA(255, 255, 255, 0.16)   // Crisp frosted window perimeter hairline
	ColorSettingsSidebarBg  = myui.RGBA(14, 16, 22, 0.44)      // Translucent smoked glass tint for Settings
	ColorSettingsContentBg  = myui.Hex("#18191E")              // Calm darkroom fallback
	ColorSettingsCardBg     = myui.RGBA(255, 255, 255, 0.055)  // Calm elevated card inside grounded Settings sheet
	ColorSettingsCardBorder = myui.RGBA(255, 255, 255, 0.10)   // Crisp card hairline inside Settings
	ColorSettingsDivider    = myui.RGBA(255, 255, 255, 0.065)  // Soft inset row divider inside Settings
	ColorSettingsSplitSep   = myui.RGBA(255, 255, 255, 0.04)   // Subtle seam between left glass sidebar & right solid pane
	ColorKeyCapBg          = myui.RGBA(255, 255, 255, 0.10)   // Keyboard shortcut badge fill
	ColorKeyCapBorder      = myui.RGBA(255, 255, 255, 0.18)   // Keyboard shortcut badge border
	ColorDangerHover    = myui.RGBA(239, 68, 68, 0.82)     // Window close button hover fill
	ColorDangerSoft     = myui.RGBA(239, 68, 68, 0.16)     // Destructive action subtle fill
	ColorDangerText     = myui.Hex("#FCA5A5")              // Destructive action text
	ColorCropBorder     = myui.RGBA(255, 255, 255, 0.96)   // Crisp white crop bracket
	ColorCropMask       = myui.RGBA(10, 11, 14, 0.58)      // Dimmed area outside crop frame
)

// PillGlassFor returns Apple iOS 26.1 / macOS 26 Liquid Glass (Clear vs Tinted) for floating bars & pills.
func PillGlassFor(preset app.GlassPreset, interactive bool) glass.Glass {
	if preset == app.GlassTinted {
		return glass.Glass{
			Style:       glass.Regular,
			Tint:        myui.RGBA(12, 14, 20, 0.62),
			Clarity:     0.26,
			Interactive: interactive,
		}
	}
	return glass.Glass{
		Style:       glass.Regular,
		Tint:        myui.RGBA(12, 14, 20, 0.36),
		Clarity:     0.64,
		Interactive: interactive,
	}
}

// ClearStageGlassFor returns high-clarity refracting optical lens glass used when a zoomed photo
// glides directly underneath floating navigation pills, preserving crisp white button contrast over bright skies.
func ClearStageGlassFor(preset app.GlassPreset, interactive bool) glass.Glass {
	clarity := float32(0.74)
	tintA := float32(0.38)
	if preset == app.GlassTinted {
		clarity = 0.42
		tintA = 0.60
	}
	return glass.Glass{
		Style:       glass.Regular,
		Tint:        myui.RGBA(10, 12, 18, tintA),
		Clarity:     clarity,
		Interactive: interactive,
	}
}

// DrawerGlassFor returns the outer frosted sidebar material (used once on the drawer container;
// inner children use translucent acrylic surfaces without nested Glass-on-Glass glare).
func DrawerGlassFor(preset app.GlassPreset) glass.Glass {
	if preset == app.GlassTinted {
		return glass.Glass{Style: glass.Regular, Tint: myui.RGBA(14, 16, 22, 0.80), Clarity: 0.24}
	}
	return glass.Glass{Style: glass.Regular, Tint: myui.RGBA(14, 16, 22, 0.62), Clarity: 0.48}
}

// ModalGlassFor returns the outer floating sheet material for Settings, Command Palette & Context Menus.
func ModalGlassFor(preset app.GlassPreset) glass.Glass {
	if preset == app.GlassTinted {
		return glass.Glass{Style: glass.Regular, Tint: myui.RGBA(18, 20, 26, 0.56), Clarity: 0.18}
	}
	return glass.Glass{Style: glass.Regular, Tint: myui.RGBA(18, 20, 26, 0.32), Clarity: 0.42}
}

func PillGlass(interactive bool) glass.Glass       { return PillGlassFor(app.GlassClear, interactive) }
func ClearStageGlass(interactive bool) glass.Glass { return ClearStageGlassFor(app.GlassClear, interactive) }
func DrawerGlass() glass.Glass                     { return DrawerGlassFor(app.GlassClear) }
func ModalGlass() glass.Glass                      { return ModalGlassFor(app.GlassClear) }

// StyleMatteCard styles a Content-Layer grouped card with calm, non-reflective Apple HIG dark surface.
func StyleMatteCard(elem myui.Element, radius float32) myui.Element {
	return elem.Radius(radius).Background(ColorMatteCardBg).Border(1, ColorMatteBorder)
}

// StyleSettingsCard styles a calm elevated matte group card on the solid Settings content pane.
func StyleSettingsCard(elem myui.Element, radius float32) myui.Element {
	return elem.Radius(radius).Background(ColorSettingsCardBg).Border(1, ColorSettingsCardBorder)
}

// StyleSegmentedTrack styles a recessed segmented control container inside a sidebar or modal.
func StyleSegmentedTrack(elem myui.Element, radius float32) myui.Element {
	return elem.Radius(radius).Background(ColorMatteTrackBg).Border(1, ColorMatteBorder)
}

// StyleMattePill styles an interactive button or segmented item inside a Liquid Glass capsule or panel
// with crisp luminous frosted feedback on hover and selection.
func StyleMattePill(elem myui.Element, radius float32, active, hovered bool) myui.Element {
	elem.Radius(radius).Transition(myui.ElementTransition{Duration: 120 * time.Millisecond, Colors: true})
	if active {
		return elem.Background(ColorPillActive).Border(1, myui.RGBA(255, 255, 255, 0.28))
	}
	if hovered {
		return elem.Background(ColorPillHover).Border(1, myui.RGBA(255, 255, 255, 0.16))
	}
	return elem
}

// StyleSubtleBtn styles a standalone frosted acrylic/glass button inside a panel or modal.
func StyleSubtleBtn(elem myui.Element, radius float32, active, hovered bool) myui.Element {
	elem.Radius(radius).Transition(myui.ElementTransition{Duration: 120 * time.Millisecond, Colors: true})
	if active {
		return elem.Background(ColorAccentSoft).Border(1, ColorAccentBorder)
	}
	if hovered {
		return elem.Background(myui.RGBA(255, 255, 255, 0.15)).Border(1, myui.RGBA(255, 255, 255, 0.24))
	}
	return elem.Background(myui.RGBA(255, 255, 255, 0.085)).Border(1, myui.RGBA(255, 255, 255, 0.14))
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
