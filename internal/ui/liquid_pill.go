package ui

import (
	"aicsiy/internal/app"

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
	elem.Material(a.acrylic(acrylicChrome, false, false))
	return elem
}

// styleDockedSidePane styles a full-height edge-docked panel (Right Inspector/QuickEdit pane or Settings Left Rail)
// in Windows 11 Fluent 2 LayerFill dark tone with a crisp 1px shared seam.
func (a *AppUI) styleDockedSidePane(elem myui.Element, seamLeft, seamRight bool) myui.Element {
	reduceTrans := a.effectiveReduceTransparency()
	incContrast := a.effectiveIncreaseContrast()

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
	elem.Material(a.acrylic(acrylicChrome, false, false))
	return elem
}

// styleAcrylicDock styles compact transient HUD bars that genuinely float over full-bleed canvas
// (Pure Canvas hover-reveal exit/window bar, Slideshow HUD, filmstrip tray, and active tool stage hint).
func (a *AppUI) styleAcrylicDock(elem myui.Element, radius float32, hovered, accent bool) myui.Element {
	elem.Radius(radius)
	reduceTrans := a.effectiveReduceTransparency()
	incContrast := a.effectiveIncreaseContrast()

	if reduceTrans {
		rimCol := myui.RGBA(255, 255, 255, 0.12)
		bg := myui.Hex("#1E1E22")
		switch {
		case accent:
			rimCol = ColorAccentBorder
			bg = ColorAccentSolidBg
		case incContrast:
			rimCol = myui.RGBA(255, 255, 255, 0.36)
		case hovered:
			rimCol = myui.RGBA(255, 255, 255, 0.18)
			bg = myui.Hex("#28282D")
		}
		return elem.Background(bg).Border(1, rimCol)
	}

	a.telemetry.acrylicDrawCount++
	elem.Material(a.acrylic(acrylicHUD, hovered, accent)).
		Shadow(0, 10, 26, 0, myui.RGBA(0, 0, 0, 0.42))
	return elem
}

// styleAcrylicPopover attaches genuine Fluent 2 acrylic to transient menus, popovers, command palette, and toasts.
func (a *AppUI) styleAcrylicPopover(elem myui.Element, radius float32) myui.Element {
	reduceTrans := a.effectiveReduceTransparency()
	incContrast := a.effectiveIncreaseContrast()
	elem.Radius(radius).Shadow(0, 14, 34, 0, myui.RGBA(0, 0, 0, 0.48))

	if reduceTrans {
		rim := myui.RGBA(255, 255, 255, 0.12)
		if incContrast {
			rim = myui.RGBA(255, 255, 255, 0.36)
		}
		return elem.Background(ColorPopoverSolidBg).Border(1, rim)
	}

	a.telemetry.acrylicDrawCount++
	elem.Material(a.acrylic(acrylicFlyout, false, false))
	return elem
}

// drawAcrylicBackdrop paints genuine Fluent 2 acrylic inside custom Draw callbacks (e.g. corner zoom minimap).
func (a *AppUI) drawAcrylicBackdrop(p *myui.Painter, r myui.Rect, radius float32) {
	if a.effectiveReduceTransparency() {
		rim := myui.RGBA(255, 255, 255, 0.14)
		if a.effectiveIncreaseContrast() {
			rim = myui.RGBA(255, 255, 255, 0.36)
		}
		p.Fill(r, ColorPopoverSolidBg, radius)
		p.Stroke(r, rim, radius, 1)
		return
	}
	a.acrylic(acrylicHUD, false, false).PaintMaterial(p, r, [4]float32{radius, radius, radius, radius})
}

// styleAcrylicSheet styles compact interruptive modal dialogs (Save Confirm, Rename, Delete, Open Choice).
func (a *AppUI) styleAcrylicSheet(elem myui.Element, radius float32) myui.Element {
	reduceTrans := a.effectiveReduceTransparency()
	incContrast := a.effectiveIncreaseContrast()
	elem.Radius(radius).Shadow(0, 20, 48, 0, myui.RGBA(0, 0, 0, 0.56))
	if reduceTrans {
		rim := ColorModalBorder
		if incContrast {
			rim = myui.RGBA(255, 255, 255, 0.36)
		}
		return elem.Background(ColorSheetBg).Border(1, rim)
	}

	a.telemetry.acrylicDrawCount++
	elem.Material(a.acrylic(acrylicSheet, false, false))
	return elem
}
