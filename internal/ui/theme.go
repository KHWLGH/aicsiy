package ui

import (
	"aicsiy/internal/cache"

	"github.com/egoist/mygo/plugins/glass"
	myui "github.com/egoist/mygo/ui"
)

// Unified aicsiy Liquid Glass & Darkroom design tokens.
var (
	ColorDarkroomBg    = myui.Hex("#161618") // Zero color-cast neutral charcoal
	ColorPureBlackBg   = myui.Hex("#0A0A0C")
	ColorCheckerDark   = myui.Hex("#1A1A1E")
	ColorCheckerLight  = myui.Hex("#242429")
	ColorTextPrimary   = myui.Hex("#F4F6FA")
	ColorTextSecondary = myui.Hex("#A8AFBC")
	ColorTextMuted     = myui.Hex("#757C8A")
	ColorAccentCyan    = myui.Hex("#38BDF8") // Ice-cyan backlight accent from icon
	ColorAccentSoft    = myui.RGBA(56, 189, 248, 0.24)
	ColorPillBorder    = myui.RGBA(255, 255, 255, 0.16)
	ColorPillBorderHi  = myui.RGBA(255, 255, 255, 0.28)
	ColorPillHover     = myui.RGBA(255, 255, 255, 0.12)
	ColorPillActive    = myui.RGBA(255, 255, 255, 0.20)
	ColorPillShadow    = myui.RGBA(0, 0, 0, 0.46)
	ColorModalShadow   = myui.RGBA(0, 0, 0, 0.62)
	ColorPhotoShadow   = myui.RGBA(0, 0, 0, 0.56)
	ColorCardBg        = myui.RGBA(255, 255, 255, 0.055)
	ColorCardBorder    = myui.RGBA(255, 255, 255, 0.10)
	ColorHairline      = myui.RGBA(255, 255, 255, 0.10)
	ColorDrawerSep     = myui.RGBA(255, 255, 255, 0.11)
	ColorKeyCapBg      = myui.RGBA(255, 255, 255, 0.08)
	ColorKeyCapBorder  = myui.RGBA(255, 255, 255, 0.14)
	ColorDangerHover   = myui.RGBA(239, 68, 68, 0.42)
	ColorDangerText    = myui.Hex("#FCA5A5")
	ColorCropBorder    = myui.RGBA(255, 255, 255, 0.94)
	ColorCropMask      = myui.RGBA(10, 10, 12, 0.54)
)

// PillGlass returns genuine Apple-style Liquid Glass (Regular) without muddying the optical
// backdrop refraction or directional hairline specular rim drawn by plugins/glass.
func PillGlass(interactive bool) glass.Glass {
	return glass.Glass{
		Style:       glass.Regular,
		Tint:        myui.RGBA(255, 255, 255, 0.03),
		Clarity:     0.25,
		Interactive: interactive,
	}
}

// ClearStageGlass returns ultra-clear optical lens glass for roaming controls floating directly
// over vivid imagery (Zoom > Fit).
func ClearStageGlass(interactive bool) glass.Glass {
	return glass.Glass{
		Style:       glass.Clear,
		Tint:        myui.RGBA(255, 255, 255, 0.04),
		Clarity:     0.45,
		Interactive: interactive,
	}
}

// DrawerGlass returns genuine frosted Liquid Glass for the right collapsible Inspector & Quick Edit drawer.
func DrawerGlass() glass.Glass {
	return glass.Glass{
		Style:   glass.Regular,
		Tint:    myui.RGBA(20, 22, 28, 0.24),
		Clarity: 0.52,
	}
}

// AccentGlass returns an ice-cyan tinted interactive Liquid Glass material for primary actions (Save Copy).
func AccentGlass() glass.Glass {
	return glass.Glass{
		Style:       glass.Regular,
		Tint:        myui.RGBA(56, 189, 248, 0.36),
		Clarity:     0.20,
		Interactive: true,
	}
}

// ModalGlass returns high-contrast Liquid Glass for floating overlays (Command Palette & Context Menu).
func ModalGlass() glass.Glass {
	return glass.Glass{
		Style:   glass.Regular,
		Tint:    myui.RGBA(18, 20, 26, 0.36),
		Clarity: 0.38,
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
	t.Radius = 12
	t.FontSize = 13
	return t
}

// paintAmbientDarkroomAura renders an ultra-subtle atmospheric chromatic gradient across
// the #161618 darkroom canvas derived from the active image's extracted Oklab palette
// (or a calm ice-cyan halo on the Welcome screen). This gives all Liquid Glass surfaces
// (top/bottom pills, semicircular dome, right glass drawer) real luminous depth to refract.
func paintAmbientDarkroomAura(p *myui.Painter, r myui.Rect, swatches []cache.Swatch) {
	// Primary ambient accent (mid-bright chromatic swatch) & secondary deep halo
	primary := myui.RGBA(56, 189, 248, 0.14)
	secondary := myui.RGBA(30, 58, 138, 0.18)
	warm := myui.RGBA(96, 165, 250, 0.10)

	if len(swatches) >= 4 {
		sMid := swatches[len(swatches)/2]
		sHi := swatches[len(swatches)-2]
		sLo := swatches[1]
		primary = myui.RGBA(sHi.R, sHi.G, sHi.B, 0.18)
		secondary = myui.RGBA(sMid.R, sMid.G, sMid.B, 0.22)
		warm = myui.RGBA(sLo.R, sLo.G, sLo.B, 0.18)
	} else if len(swatches) > 0 {
		s := swatches[len(swatches)/2]
		primary = myui.RGBA(s.R, s.G, s.B, 0.18)
		secondary = myui.RGBA(s.R, s.G, s.B, 0.14)
	}

	// Top-center / upper-right luminous radial wash (illuminates top pills, window controls & right drawer)
	p.FillRadialGradient(r, myui.RadialGradient{
		Center: myui.Point{X: 0.72, Y: 0.16},
		Radius: max(r.W, r.H) * 0.62,
		Stops: []myui.GradientStop{
			{Color: primary, At: 0},
			{Color: myui.Transparent, At: 1},
		},
		Oklab: true,
	}, 0)

	// Bottom-center subtle glow (illuminates bottom Liquid Glass dock & semicircular dial)
	p.FillRadialGradient(r, myui.RadialGradient{
		Center: myui.Point{X: 0.42, Y: 0.88},
		Radius: max(r.W, r.H) * 0.56,
		Stops: []myui.GradientStop{
			{Color: secondary, At: 0},
			{Color: myui.Transparent, At: 1},
		},
		Oklab: true,
	}, 0)

	// Upper-left quiet atmospheric counterweight (illuminates top-left title pill)
	p.FillRadialGradient(r, myui.RadialGradient{
		Center: myui.Point{X: 0.12, Y: 0.10},
		Radius: max(r.W, r.H) * 0.42,
		Stops: []myui.GradientStop{
			{Color: warm, At: 0},
			{Color: myui.Transparent, At: 1},
		},
		Oklab: true,
	}, 0)
}
