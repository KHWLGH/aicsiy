package ui

import (
	"aicsiy/internal/app"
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
	ColorTextPrimary   = myui.Hex("#F5F7FB")
	ColorTextSecondary = myui.Hex("#B2BAC8")
	ColorTextMuted     = myui.Hex("#788090")
	ColorAccentCyan    = myui.Hex("#38BDF8") // Signature ice-cyan backlight accent
	ColorAccentBright  = myui.Hex("#7DD3FC")
	ColorAccentSoft    = myui.RGBA(56, 189, 248, 0.22)
	ColorAccentGlow    = myui.RGBA(56, 189, 248, 0.42)
	ColorPillBorder    = myui.RGBA(255, 255, 255, 0.17)
	ColorPillBorderHi  = myui.RGBA(255, 255, 255, 0.30)
	ColorPillHover     = myui.RGBA(255, 255, 255, 0.12)
	ColorPillActive    = myui.RGBA(255, 255, 255, 0.20)
	ColorPillShadow    = myui.RGBA(0, 0, 0, 0.48)
	ColorModalShadow   = myui.RGBA(0, 0, 0, 0.65)
	ColorPhotoShadow   = myui.RGBA(0, 0, 0, 0.58)
	ColorCardBg        = myui.RGBA(255, 255, 255, 0.058)
	ColorCardBorder    = myui.RGBA(255, 255, 255, 0.115)
	ColorHairline      = myui.RGBA(255, 255, 255, 0.095)
	ColorDrawerSep     = myui.RGBA(255, 255, 255, 0.13)
	ColorKeyCapBg      = myui.RGBA(255, 255, 255, 0.09)
	ColorKeyCapBorder  = myui.RGBA(255, 255, 255, 0.16)
	ColorDangerHover   = myui.RGBA(239, 68, 68, 0.44)
	ColorDangerText    = myui.Hex("#FCA5A5")
	ColorCropBorder    = myui.RGBA(255, 255, 255, 0.96)
	ColorCropMask      = myui.RGBA(8, 9, 12, 0.58)
)

// PillGlassFor returns Apple-style Liquid Glass tuned by the user's GlassPreset.
func PillGlassFor(preset app.GlassPreset, interactive bool) glass.Glass {
	switch preset {
	case app.GlassStandard:
		return glass.Glass{
			Style:       glass.Regular,
			Tint:        myui.RGBA(18, 20, 26, 0.22),
			Clarity:     0.18,
			Interactive: interactive,
		}
	case app.GlassCrystal:
		return glass.Glass{
			Style:       glass.Clear,
			Tint:        myui.RGBA(255, 255, 255, 0.045),
			Clarity:     0.50,
			Interactive: interactive,
		}
	default: // GlassVivid
		return glass.Glass{
			Style:       glass.Regular,
			Tint:        myui.RGBA(255, 255, 255, 0.035),
			Clarity:     0.28,
			Interactive: interactive,
		}
	}
}

// ClearStageGlassFor returns high-refraction optical lens glass for roaming controls over photos.
func ClearStageGlassFor(preset app.GlassPreset, interactive bool) glass.Glass {
	clarity := float32(0.46)
	if preset == app.GlassStandard {
		clarity = 0.30
	} else if preset == app.GlassCrystal {
		clarity = 0.62
	}
	return glass.Glass{
		Style:       glass.Clear,
		Tint:        myui.RGBA(255, 255, 255, 0.045),
		Clarity:     clarity,
		Interactive: interactive,
	}
}

// DrawerGlassFor returns frosted Liquid Glass for the right collapsible Inspector & Quick Edit drawer.
func DrawerGlassFor(preset app.GlassPreset) glass.Glass {
	switch preset {
	case app.GlassStandard:
		return glass.Glass{Style: glass.Regular, Tint: myui.RGBA(18, 20, 26, 0.36), Clarity: 0.34}
	case app.GlassCrystal:
		return glass.Glass{Style: glass.Regular, Tint: myui.RGBA(22, 25, 34, 0.16), Clarity: 0.62}
	default:
		return glass.Glass{Style: glass.Regular, Tint: myui.RGBA(18, 21, 28, 0.22), Clarity: 0.50}
	}
}

// ModalGlassFor returns high-legibility floating Liquid Glass for Settings, Command Palette & Context Menus.
func ModalGlassFor(preset app.GlassPreset) glass.Glass {
	switch preset {
	case app.GlassStandard:
		return glass.Glass{Style: glass.Regular, Tint: myui.RGBA(16, 18, 24, 0.48), Clarity: 0.28}
	case app.GlassCrystal:
		return glass.Glass{Style: glass.Regular, Tint: myui.RGBA(18, 20, 28, 0.28), Clarity: 0.48}
	default:
		return glass.Glass{Style: glass.Regular, Tint: myui.RGBA(16, 19, 26, 0.34), Clarity: 0.38}
	}
}

// Convenience wrappers defaulting to GlassVivid.
func PillGlass(interactive bool) glass.Glass       { return PillGlassFor(app.GlassVivid, interactive) }
func ClearStageGlass(interactive bool) glass.Glass { return ClearStageGlassFor(app.GlassVivid, interactive) }
func DrawerGlass() glass.Glass                     { return DrawerGlassFor(app.GlassVivid) }
func ModalGlass() glass.Glass                      { return ModalGlassFor(app.GlassVivid) }

// AccentGlass returns an ice-cyan backlit interactive Liquid Glass material for primary CTAs.
func AccentGlass() glass.Glass {
	return glass.Glass{
		Style:       glass.Regular,
		Tint:        myui.RGBA(56, 189, 248, 0.38),
		Clarity:     0.24,
		Interactive: true,
	}
}

// DrawOpticalGlassCard paints a precision-milled smoked glass card with vertical inner sheen
// and a directional 1px top specular catchlight so inner controls never look like flat plastic.
func DrawOpticalGlassCard(p *myui.Painter, r myui.Rect, radius float32, active, hovered bool) {
	if r.W <= 1 || r.H <= 1 {
		return
	}
	topFill := myui.RGBA(255, 255, 255, 0.088)
	botFill := myui.RGBA(255, 255, 255, 0.032)
	border := myui.RGBA(255, 255, 255, 0.12)
	specTop := myui.RGBA(255, 255, 255, 0.24)

	if active {
		topFill = myui.RGBA(56, 189, 248, 0.28)
		botFill = myui.RGBA(14, 116, 180, 0.14)
		border = myui.RGBA(96, 205, 252, 0.58)
		specTop = myui.RGBA(186, 230, 253, 0.50)
	} else if hovered {
		topFill = myui.RGBA(255, 255, 255, 0.135)
		botFill = myui.RGBA(255, 255, 255, 0.055)
		border = myui.RGBA(255, 255, 255, 0.20)
		specTop = myui.RGBA(255, 255, 255, 0.34)
	}

	p.FillGradient(r, myui.LinearGradient{
		Angle: 180,
		From:  topFill,
		To:    botFill,
	}, radius)
	p.Stroke(r, border, radius, 1)

	// Top directional specular rim strictly inside the flat crown (never overshooting pill corners)
	effR := min(radius, min(r.W, r.H)*0.5)
	inset := max(effR+1.5, 5)
	if r.W > inset*2+4 {
		p.Line(r.X+inset, r.Y+0.75, r.X+r.W-inset, r.Y+0.75, 1, specTop)
	}
}

// StyleGlassCard attaches DrawOpticalGlassCard to elem and returns elem for fluent chaining.
func StyleGlassCard(elem myui.Element, radius float32, active, hovered bool) myui.Element {
	return elem.Radius(radius).Draw(func(p *myui.Painter, r myui.Rect) {
		DrawOpticalGlassCard(p, r, radius, active, hovered)
	})
}

// DarkroomTheme builds the custom MyGo ui.Theme tailored for aicsiy.
func DarkroomTheme() *myui.Theme {
	t := myui.DarkTheme()
	t.Dark = true
	t.Background = ColorDarkroomBg
	t.Surface = myui.Hex("#1E2026")
	t.SurfaceHover = myui.Hex("#282C35")
	t.SurfacePressed = myui.Hex("#323742")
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

// paintAmbientDarkroomAura renders a multi-layered Oklab atmospheric chromatic aura across
// the #161618 darkroom canvas derived from the active image's dominant swatches (or a rich
// midnight cyan/indigo aurora on the Welcome screen), giving all Liquid Glass surfaces genuine
// light and chroma gradients to refract.
func paintAmbientDarkroomAura(p *myui.Painter, r myui.Rect, swatches []cache.Swatch, preset app.GlassPreset) {
	gain := float32(1.0)
	if preset == app.GlassStandard {
		gain = 0.65
	} else if preset == app.GlassCrystal {
		gain = 1.25
	}

	primary := myui.RGBA(56, 189, 248, 0.16*gain)
	secondary := myui.RGBA(37, 99, 235, 0.18*gain)
	accent := myui.RGBA(14, 165, 233, 0.12*gain)

	if len(swatches) >= 4 {
		sMid := swatches[len(swatches)/2]
		sHi := swatches[len(swatches)-2]
		sLo := swatches[1]
		primary = myui.RGBA(sHi.R, sHi.G, sHi.B, 0.20*gain)
		secondary = myui.RGBA(sMid.R, sMid.G, sMid.B, 0.24*gain)
		accent = myui.RGBA(sLo.R, sLo.G, sLo.B, 0.18*gain)
	} else if len(swatches) > 0 {
		s := swatches[len(swatches)/2]
		primary = myui.RGBA(s.R, s.G, s.B, 0.20*gain)
		secondary = myui.RGBA(s.R, s.G, s.B, 0.15*gain)
	}

	// Upper-right crown wash (illuminates top action capsules & right Liquid Glass drawer)
	p.FillRadialGradient(r, myui.RadialGradient{
		Center: myui.Point{X: 0.74, Y: 0.14},
		Radius: max(r.W, r.H) * 0.65,
		Stops: []myui.GradientStop{
			{Color: primary, At: 0},
			{Color: myui.Transparent, At: 1},
		},
		Oklab: true,
	}, 0)

	// Bottom-center stage glow (illuminates bottom Liquid Glass dock, filmstrip & semicircular dial)
	p.FillRadialGradient(r, myui.RadialGradient{
		Center: myui.Point{X: 0.44, Y: 0.90},
		Radius: max(r.W, r.H) * 0.58,
		Stops: []myui.GradientStop{
			{Color: secondary, At: 0},
			{Color: myui.Transparent, At: 1},
		},
		Oklab: true,
	}, 0)

	// Upper-left quiet atmospheric counterweight (illuminates top-left filename pill)
	p.FillRadialGradient(r, myui.RadialGradient{
		Center: myui.Point{X: 0.14, Y: 0.12},
		Radius: max(r.W, r.H) * 0.45,
		Stops: []myui.GradientStop{
			{Color: accent, At: 0},
			{Color: myui.Transparent, At: 1},
		},
		Oklab: true,
	}, 0)
}
