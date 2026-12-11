package ui

import (
	"image"
	"image/color"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	myui "github.com/egoist/mygo/ui"
)

// acrylicMaterial implements genuine Windows 11 Fluent 2 Acrylic (WinUI AcrylicBrush)
// in a single GPU shader pass (fluentAcrylicShaderSrc):
//
//  1. Hardware Gaussian-blurred backdrop (BackdropBlur)
//  2. Saturation boost to counteract Gaussian color averaging
//  3. WinUI Exclusion lift (softens darkroom shadows & pure-white highlights)
//  4. Authentic W3C Luminosity blend (SetLum preserving backdrop hue & chroma while pinning luminance)
//  5. Low-opacity Surface Tint + subtle vertical ambient catchlight sheen
//  6. Crisp 1:1 physical-pixel monochrome micro-grain noise
//  7. Fluent 2 directional 1px specular catchlight bevel rim (floating overlays)
//  8. Halo-free alpha separation over Windows 11 Mica / macOS Vibrancy
//
// When Reduce Transparency is enabled, it falls back cleanly to Fluent's opaque FallbackColor.
// When running without GPU shaders (software fallback or Frame-1 pre-DXBC warmup in precompiled
// builds), it falls back to glass.Blur + tint + tiled grain so nothing ever flashes blank.
type acrylicMaterial struct {
	app         *AppUI
	Blur        float32    // Gaussian blur standard deviation in DIPs
	Tint        myui.Color // Surface tint color
	LumTarget   float32    // Target luminance for W3C Luminosity blend [0..1]
	LumOpacity  float32    // W3C Luminosity blend weight (TintLuminosityOpacity)
	TintOpacity float32    // Surface tint opacity (TintOpacity)
	SatBoost    float32    // Backdrop saturation multiplier before Luminosity blend
	Exclusion   float32    // WinUI Exclusion lift
	NoiseAmt    float32    // 1:1 physical-pixel monochrome grain amplitude
	SheenAmt    float32    // Vertical overhead ambient frosted sheen
	RimMode     float32    // 0=none (docked chrome), 1=normal, 2=high-contrast, 3=accent
	HasOSMat    float32    // 1 when BgMica + OS vibrancy is active (and not Pure Canvas)
	RootVeil    float32    // Translucent root veil alpha in BgMica
	MicaAlpha   float32    // Translucent surface alpha over bare OS Mica margins
	Accent      myui.Color // Accent rim color when RimMode == 3
	ForceShader bool       // Test-only: force Kage CPU shader execution under ui.Tester
}

// PaintMaterial paints genuine Fluent Acrylic over box, rounded by radii.
func (m acrylicMaterial) PaintMaterial(p *myui.Painter, box myui.Rect, radii [4]float32) {
	if box.W <= 0 || box.H <= 0 {
		return
	}
	radius := max(radii[0], radii[1], radii[2], radii[3])
	if p.Preferences().ReduceTransparency || (m.app != nil && m.app.effectiveReduceTransparency()) {
		c := m.Tint
		c.A = 255
		p.FillRadii(box, radii, c)
		if m.RimMode > 0.5 {
			p.Stroke(box, m.fallbackRimColor(), radius, 1)
		}
		return
	}
	if m.app != nil && (acrylicShaderReady(p) || (m.ForceShader && !precompiledAcrylicBuild)) {
		m.app.drawFluentAcrylic(p, box, radius, m)
		return
	}
	if m.app != nil && p.Accelerated() {
		m.app.acrylicFallback.Store(true)
		p.After(16 * time.Millisecond)
	}
	m.paintFallback(p, box, radii, radius)
}

func (m acrylicMaterial) fallbackRimColor() myui.Color {
	switch {
	case m.RimMode > 2.5:
		return m.Accent
	case m.RimMode > 1.5:
		return myui.RGBA(255, 255, 255, 0.36)
	default:
		return myui.RGBA(255, 255, 255, 0.14)
	}
}

// paintFallback paints an approximate blur+tint+grain acrylic when running on CPU
// (headless software rasterizer / ui.Tester) or during the ~1ms before DXBC finishes loading on Frame 1.
func (m acrylicMaterial) paintFallback(p *myui.Painter, box myui.Rect, radii [4]float32, radius float32) {
	glass.Blur{Radius: m.Blur}.PaintMaterial(p, box, radii)
	fillA := clamp32F(0.54+m.TintOpacity*0.46, 0.50, 0.92)
	if m.RimMode > 0.5 {
		// Floating overlays must preserve WCAG AA (>= 4.5:1) legibility even over pure white in fallback mode.
		fillA = clamp32F(0.68+m.TintOpacity*0.28, 0.68, 0.94)
	} else if m.HasOSMat > 0.5 {
		fillA = clamp32F(m.MicaAlpha*0.84, 0.34, 0.86)
	}
	p.FillRadii(box, radii, myui.RGBA(m.Tint.R, m.Tint.G, m.Tint.B, fillA))
	if m.SheenAmt > 0 {
		p.FillGradient(box, myui.LinearGradient{
			Angle: 180,
			From:  myui.RGBA(255, 255, 255, m.SheenAmt*1.6),
			To:    myui.Transparent,
		}, radius)
	}
	if m.NoiseAmt > 0 {
		paintAcrylicNoise(p, box, radius, m.NoiseAmt*0.65)
	}
	if m.RimMode > 0.5 {
		p.Stroke(box, m.fallbackRimColor(), radius, 1)
	}
}

// String describes the material, as the inspector shows it.
func (m acrylicMaterial) String() string { return "fluent-acrylic" }

const acrylicNoiseTile = 128 // device pixels (used only by CPU fallback)

var getAcrylicNoiseBitmap = sync.OnceValue(func() *myui.Bitmap {
	const n = acrylicNoiseTile
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	rng := rand.New(rand.NewPCG(0xAC21, 0x1C))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			v := uint8(rng.IntN(256))
			d := int(v) - 128
			if d < 0 {
				d = -d
			}
			col := uint8(255)
			if v < 128 {
				col = 0
			}
			img.SetNRGBA(x, y, color.NRGBA{R: col, G: col, B: col, A: uint8(min(255, d*2))})
		}
	}
	return myui.NewBitmap(img)
})

func paintAcrylicNoise(p *myui.Painter, box myui.Rect, radius, alpha float32) {
	bmp := getAcrylicNoiseBitmap()
	if bmp == nil {
		return
	}
	s := max(p.Scale(), 1)
	tile := float32(acrylicNoiseTile) / s
	opt := myui.ImageOptions{Tint: myui.RGBA(255, 255, 255, alpha)}
	p.Clip(box, radius, func() {
		for y := box.Y; y < box.Y+box.H; y += tile {
			for x := box.X; x < box.X+box.W; x += tile {
				p.ImageRegion(bmp, myui.Rect{}, myui.Rect{X: x, Y: y, W: tile, H: tile}, opt)
			}
		}
	})
}

// acrylicKind selects one of the Fluent 2 dark-theme acrylic material tiers.
type acrylicKind uint8

const (
	acrylicFlyout acrylicKind = iota // menus, popovers, command palette, toasts
	acrylicHUD                       // floating transient HUD bars, filmstrip tray, zoom minimap
	acrylicSheet                     // modal confirmation dialogs (Save, Rename, Delete, Open Choice)
	acrylicChrome                    // docked bars & edge-docked side panes
)

// acrylic returns the Fluent 2 acrylic material for kind, modulated by the user's "磨砂浓度" (GlassTint)
// setting and adapted cleanly across all 3 canvas styles (BgMica, BgAmbient, BgDarkroom).
func (a *AppUI) acrylic(kind acrylicKind, hovered, accent bool) acrylicMaterial {
	t := a.glassTintFactor()
	useOSMat := a.hasOSMaterial && !a.pureCanvasOpaque
	incContrast := a.effectiveIncreaseContrast()

	m := acrylicMaterial{
		app:    a,
		Accent: ColorAccentCyan,
	}
	if useOSMat {
		m.HasOSMat = 1.0
		m.RootVeil = a.activeRootVeil()
	}

	switch kind {
	case acrylicFlyout:
		m.Blur = 28 + 8*t
		m.Tint = myui.RGB(44, 44, 48)
		m.LumTarget = 0.205
		m.LumOpacity = clamp32F(0.64+0.29*t, 0.62, 0.94)
		m.TintOpacity = clamp32F(0.06+0.52*t, 0.06, 0.66)
		m.SatBoost = 1.60
		m.Exclusion = 0.056
		m.NoiseAmt = 0.038
		m.SheenAmt = 0.034
		m.MicaAlpha = clamp32F(0.52+0.34*t, 0.48, 0.88)
		m.RimMode = 1.0
	case acrylicHUD:
		m.Blur = 26 + 8*t
		m.Tint = myui.RGB(42, 42, 46)
		m.LumTarget = 0.198
		if hovered {
			m.LumTarget = 0.220
		}
		m.LumOpacity = clamp32F(0.56+0.34*t, 0.54, 0.92)
		m.TintOpacity = clamp32F(0.05+0.50*t, 0.05, 0.64)
		m.SatBoost = 1.64
		m.Exclusion = 0.054
		m.NoiseAmt = 0.036
		m.SheenAmt = 0.034
		m.MicaAlpha = clamp32F(0.46+0.36*t, 0.42, 0.86)
		m.RimMode = 1.0
	case acrylicSheet:
		m.Blur = 32 + 8*t
		m.Tint = myui.RGB(38, 38, 42)
		m.LumTarget = 0.188
		m.LumOpacity = clamp32F(0.68+0.25*t, 0.66, 0.95)
		m.TintOpacity = clamp32F(0.10+0.52*t, 0.10, 0.70)
		m.SatBoost = 1.50
		m.Exclusion = 0.050
		m.NoiseAmt = 0.034
		m.SheenAmt = 0.028
		m.MicaAlpha = clamp32F(0.62+0.28*t, 0.58, 0.92)
		m.RimMode = 1.0
	case acrylicChrome:
		m.Blur = 26 + 8*t
		m.Tint = myui.RGB(36, 36, 40)
		m.LumTarget = 0.164
		m.LumOpacity = clamp32F(0.52+0.36*t, 0.50, 0.90)
		m.TintOpacity = clamp32F(0.06+0.50*t, 0.06, 0.64)
		m.SatBoost = 1.62
		m.Exclusion = 0.046
		m.NoiseAmt = 0.030
		m.SheenAmt = 0.022
		m.MicaAlpha = clamp32F(0.34+0.38*t, 0.30, 0.80)
		m.RimMode = 0.0 // Docked bars use architectural 1px BorderWidth seams
	}

	if m.RimMode > 0.5 {
		switch {
		case accent:
			m.RimMode = 3.0
		case incContrast:
			m.RimMode = 2.0
		}
	}
	return m
}

// glassTintFactor returns normalized [0..1] acrylic opacity ("亚克力浓度").
func (a *AppUI) glassTintFactor() float32 {
	return clamp32F(float32(a.State.Settings.GlassTint)/100.0, 0.0, 1.0)
}

func (a *AppUI) activeRootVeil() float32 {
	if !a.hasOSMaterial || a.pureCanvasOpaque {
		return 0.0
	}
	return 0.06
}

// styleDockedChromeBar styles a full-width architectural docked bar (40px top bar, 40/48px bottom console)
// with Fluent 2 acrylic translucency over Ambient Glow / Mica / zoomed imagery and crisp 1px hairlines.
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
// (Pure Canvas hover-reveal exit/window bar, Slideshow HUD, and filmstrip tray).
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
