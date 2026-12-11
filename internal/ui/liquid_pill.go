package ui

import (
	"aicsiy/internal/app"

	"github.com/egoist/mygo/plugins/glass"
	myui "github.com/egoist/mygo/ui"
)

// glassTintFactor returns normalized [0..1] frost opacity ("磨砂浓度").
func (a *AppUI) glassTintFactor() float32 {
	return clamp32F(float32(a.State.Settings.GlassTint)/100.0, 0.0, 1.0)
}

// glassClarityFactor maps continuous GlassTint (0% airy translucent <-> 100% deeply smoked) to clarity.
func (a *AppUI) glassClarityFactor() float32 {
	tint := a.glassTintFactor()
	return clamp32F(0.92-tint*0.87, 0.05, 0.92)
}

// glassFrostFactor retains compatibility with settings migration and tests.
func (a *AppUI) glassFrostFactor() float32 {
	if a.State.Settings.GlassPreset == app.GlassFrosted {
		return 1.0
	}
	tint := a.glassTintFactor()
	if tint <= 0.35 {
		return 0.0
	}
	return clamp32F((tint-0.35)/0.50, 0.0, 1.0)
}

func (a *AppUI) activeRootVeil() float32 {
	if !a.hasOSMaterial || a.pureCanvasOpaque {
		return 0.0
	}
	return 0.06
}

// styleDockedChromeBar styles a full-width architectural docked bar (44px top bar, 40/48px bottom console,
// or 54px filmstrip drawer). Uses calm frosted translucency over Ambient Glow / Mica / zoomed imagery
// with crisp 1px architectural hairlines — NEVER jumps, NEVER draws floating pill boxes.
func (a *AppUI) styleDockedChromeBar(elem myui.Element, borderTop, borderBottom bool) myui.Element {
	reduceTrans := a.effectiveReduceTransparency()
	incContrast := a.effectiveIncreaseContrast()
	useOSMat := a.hasOSMaterial && !a.pureCanvasOpaque

	hairline := ColorHairline
	if incContrast {
		hairline = myui.RGBA(255, 255, 255, 0.24)
	}
	var topW, botW float32
	if borderTop {
		topW = 1
	}
	if borderBottom {
		botW = 1
	}
	if topW > 0 || botW > 0 {
		elem.BorderWidth(topW, 0, botW, 0).BorderColor(hairline)
	}

	if reduceTrans {
		return elem.Background(ColorChromeShellBg)
	}

	a.telemetry.acrylicDrawCount++
	tint := a.glassTintFactor()
	fillA := clamp32F(0.68+tint*0.22, 0.64, 0.94)
	if useOSMat {
		fillA = clamp32F(0.38+tint*0.32, 0.34, 0.84)
	}
	elem.Material(glass.Blur{Radius: 20 + tint*8.0})
	elem.Draw(func(p *myui.Painter, r myui.Rect) {
		p.Fill(r, myui.RGBA(28, 28, 28, fillA), 0)
	})
	return elem
}

// styleDockedSidePane styles a full-height edge-docked panel (Right Inspector/QuickEdit pane or Settings Left Rail)
// in Windows 11 Fluent 2 LayerFill dark tone with a crisp 1px shared seam.
func (a *AppUI) styleDockedSidePane(elem myui.Element, seamLeft, seamRight bool) myui.Element {
	reduceTrans := a.effectiveReduceTransparency()
	incContrast := a.effectiveIncreaseContrast()
	useOSMat := a.hasOSMaterial && !a.pureCanvasOpaque

	seam := ColorDrawerSep
	if incContrast {
		seam = myui.RGBA(255, 255, 255, 0.24)
	}
	var leftW, rightW float32
	if seamLeft {
		leftW = 1
	}
	if seamRight {
		rightW = 1
	}
	if leftW > 0 || rightW > 0 {
		elem.BorderWidth(0, rightW, 0, leftW).BorderColor(seam)
	}

	if reduceTrans {
		return elem.Background(ColorChromeShellBg)
	}

	a.telemetry.acrylicDrawCount++
	tint := a.glassTintFactor()
	fillA := clamp32F(0.70+tint*0.22, 0.66, 0.94)
	if useOSMat {
		fillA = clamp32F(0.42+tint*0.30, 0.38, 0.86)
	}
	elem.Material(glass.Blur{Radius: 22 + tint*8.0})
	elem.Draw(func(p *myui.Painter, r myui.Rect) {
		p.Fill(r, myui.RGBA(31, 31, 31, fillA), 0)
	})
	return elem
}

// styleAcrylicDock styles compact transient HUD bars that genuinely float over full-bleed canvas
// (Pure Canvas hover-reveal exit/window bar, Slideshow HUD, and active tool stage hint).
func (a *AppUI) styleAcrylicDock(elem myui.Element, radius float32, hovered, accent bool) myui.Element {
	elem.Radius(radius)
	reduceTrans := a.effectiveReduceTransparency()
	incContrast := a.effectiveIncreaseContrast()

	rimCol := myui.RGBA(255, 255, 255, 0.12)
	switch {
	case accent:
		rimCol = ColorAccentBorder
	case incContrast:
		rimCol = myui.RGBA(255, 255, 255, 0.36)
	case hovered:
		rimCol = myui.RGBA(255, 255, 255, 0.18)
	}

	if reduceTrans {
		bg := myui.Hex("#1E1E22")
		if accent {
			bg = ColorAccentSolidBg
		} else if hovered {
			bg = myui.Hex("#28282D")
		}
		return elem.Background(bg).Border(1, rimCol)
	}

	a.telemetry.acrylicDrawCount++
	tint := a.glassTintFactor()
	fillA := clamp32F(0.68+tint*0.24, 0.64, 0.94)
	elem.Material(glass.Blur{Radius: 18 + tint*6.0}).
		Shadow(0, 8, 22, 0, myui.RGBA(0, 0, 0, 0.34)).
		InsetShadow(0, 1, 0, 0, myui.RGBA(255, 255, 255, 0.08))
	elem.Draw(func(p *myui.Painter, r myui.Rect) {
		p.Fill(r, myui.RGBA(24, 24, 28, fillA), radius)
		p.Stroke(r, rimCol, radius, 1)
	})
	return elem
}

// styleAcrylicPopover attaches crisp frosted acrylic to transient menus, popovers, command palette, and toasts.
func (a *AppUI) styleAcrylicPopover(elem myui.Element, radius float32) myui.Element {
	reduceTrans := a.effectiveReduceTransparency()
	incContrast := a.effectiveIncreaseContrast()
	elem.Radius(radius).Shadow(0, 12, 28, 0, myui.RGBA(0, 0, 0, 0.42))

	rim := myui.RGBA(255, 255, 255, 0.12)
	if incContrast {
		rim = myui.RGBA(255, 255, 255, 0.36)
	}
	if reduceTrans {
		return elem.Background(ColorPopoverSolidBg).Border(1, rim)
	}

	a.telemetry.acrylicDrawCount++
	tint := a.glassTintFactor()
	fillA := clamp32F(0.76+tint*0.18, 0.72, 0.95)
	elem.Material(glass.Blur{Radius: 20 + tint*6.0}).
		InsetShadow(0, 1, 0, 0, myui.RGBA(255, 255, 255, 0.07))
	elem.Draw(func(p *myui.Painter, r myui.Rect) {
		p.Fill(r, myui.RGBA(25, 25, 30, fillA), radius)
		p.Stroke(r, rim, radius, 1)
	})
	return elem
}

// drawAcrylicBackdrop paints a smoked backdrop inside custom Draw callbacks (e.g. corner minimap).
func (a *AppUI) drawAcrylicBackdrop(p *myui.Painter, r myui.Rect, radius float32) {
	reduceTrans := a.effectiveReduceTransparency()
	incContrast := a.effectiveIncreaseContrast()
	rim := myui.RGBA(255, 255, 255, 0.14)
	if incContrast {
		rim = myui.RGBA(255, 255, 255, 0.36)
	}
	if reduceTrans {
		p.Fill(r, ColorPopoverSolidBg, radius)
		p.Stroke(r, rim, radius, 1)
		return
	}
	tint := a.glassTintFactor()
	fillA := clamp32F(0.74+tint*0.18, 0.70, 0.94)
	p.Fill(r, myui.RGBA(22, 22, 26, fillA), radius)
	p.Stroke(r, rim, radius, 1)
}

// styleAcrylicSheet styles compact interruptive modal dialogs (Save Confirm, Rename, Delete, Open Choice).
func (a *AppUI) styleAcrylicSheet(elem myui.Element, radius float32) myui.Element {
	reduceTrans := a.effectiveReduceTransparency()
	incContrast := a.effectiveIncreaseContrast()
	rim := ColorModalBorder
	if incContrast {
		rim = myui.RGBA(255, 255, 255, 0.36)
	}
	elem.Radius(radius).Shadow(0, 18, 44, 0, ColorModalShadow)
	if reduceTrans {
		return elem.Background(ColorSheetBg).Border(1, rim)
	}

	a.telemetry.acrylicDrawCount++
	tint := a.glassTintFactor()
	fillA := clamp32F(0.84+tint*0.12, 0.80, 0.96)
	elem.Material(glass.Blur{Radius: 24 + tint*4.0}).
		InsetShadow(0, 1, 0, 0, myui.RGBA(255, 255, 255, 0.07))
	elem.Draw(func(p *myui.Painter, r myui.Rect) {
		p.Fill(r, myui.RGBA(24, 24, 28, fillA), radius)
		p.Stroke(r, rim, radius, 1)
	})
	return elem
}
