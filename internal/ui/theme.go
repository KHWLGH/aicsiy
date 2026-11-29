package ui

import (
	"github.com/egoist/mygo/plugins/glass"
	myui "github.com/egoist/mygo/ui"
)

// Neutral darkroom & Liquid Glass design tokens derived from the aicsiy blueprint.
var (
	ColorDarkroomBg    = myui.Hex("#161618") // Zero color-cast neutral charcoal
	ColorPureBlackBg   = myui.Hex("#0A0A0C")
	ColorCheckerDark   = myui.Hex("#1A1A1E")
	ColorCheckerLight  = myui.Hex("#242429")
	ColorTextPrimary   = myui.Hex("#F2F4F8")
	ColorTextSecondary = myui.Hex("#A2A8B4")
	ColorTextMuted     = myui.Hex("#6F7582")
	ColorAccentCyan    = myui.Hex("#38BDF8") // Ice-cyan backlight accent from icon
	ColorAccentSoft    = myui.RGBA(56, 189, 248, 0.22)
	ColorPillBg        = myui.RGBA(28, 30, 36, 0.62)
	ColorPillBorder    = myui.RGBA(255, 255, 255, 0.14)
	ColorPillBorderHi  = myui.RGBA(255, 255, 255, 0.24)
	ColorPillHover     = myui.RGBA(255, 255, 255, 0.11)
	ColorPillActive    = myui.RGBA(255, 255, 255, 0.18)
	ColorPillShadow    = myui.RGBA(0, 0, 0, 0.42)
	ColorCardBg        = myui.RGBA(255, 255, 255, 0.05)
	ColorCardBorder    = myui.RGBA(255, 255, 255, 0.09)
	ColorHairline      = myui.RGBA(255, 255, 255, 0.10)
	ColorDrawerBg      = myui.RGBA(22, 23, 27, 0.86)
	ColorDrawerBorder  = myui.RGBA(255, 255, 255, 0.09)
	ColorKeyCapBg      = myui.RGBA(255, 255, 255, 0.07)
	ColorKeyCapBorder  = myui.RGBA(255, 255, 255, 0.12)
	ColorDangerHover   = myui.RGBA(239, 68, 68, 0.38)
	ColorDangerText    = myui.Hex("#FCA5A5")
	ColorCropBorder    = myui.RGBA(255, 255, 255, 0.90)
	ColorCropMask      = myui.RGBA(10, 10, 12, 0.56)
)

// PillGlass returns the standard Liquid Glass material for floating pills.
func PillGlass(interactive bool) glass.Glass {
	return glass.Glass{
		Style:       glass.Regular,
		Tint:        myui.RGBA(24, 26, 32, 0.42),
		Clarity:     0.35,
		Interactive: interactive,
	}
}

// DrawerGlass returns a calmer frosted glass material for the right side drawer.
func DrawerGlass() glass.Glass {
	return glass.Glass{
		Style:   glass.Regular,
		Tint:    myui.RGBA(20, 21, 26, 0.68),
		Clarity: 0.45,
	}
}

// AccentGlass returns an ice-cyan tinted interactive Liquid Glass material for primary actions (Save Copy, etc.).
func AccentGlass() glass.Glass {
	return glass.Glass{
		Style:       glass.Regular,
		Tint:        myui.RGBA(56, 189, 248, 0.30),
		Clarity:     0.20,
		Interactive: true,
	}
}

// ModalGlass returns the Liquid Glass material for overlays (Command Palette & Context Menu).
func ModalGlass() glass.Glass {
	return glass.Glass{
		Style:   glass.Regular,
		Tint:    myui.RGBA(20, 22, 28, 0.72),
		Clarity: 0.30,
	}
}

// DarkroomTheme builds the custom MyGo ui.Theme tailored for aicsiy.
func DarkroomTheme() *myui.Theme {
	t := myui.DarkTheme()
	t.Dark = true
	t.Background = ColorDarkroomBg
	t.Surface = myui.Hex("#1E2025")
	t.SurfaceHover = myui.Hex("#282B33")
	t.SurfacePressed = myui.Hex("#323640")
	t.Border = ColorPillBorder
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
