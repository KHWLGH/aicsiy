package ui

import (
	"image"
	"image/color"
	"math/rand/v2"
	"sync"
	"time"

	"aicsiy/internal/app"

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

// paintFallback paints an approximate matte blur+tint+grain when running on CPU
// (headless software rasterizer / ui.Tester) or during the ~1ms before DXBC finishes loading on Frame 1.
func (m acrylicMaterial) paintFallback(p *myui.Painter, box myui.Rect, radii [4]float32, radius float32) {
	glass.Blur{Radius: m.Blur}.PaintMaterial(p, box, radii)
	fillA := clamp32F(0.76+m.TintOpacity*0.20, 0.78, 0.96)
	if m.HasOSMat > 0.5 && m.MicaAlpha > 0 {
		fillA = clamp32F(m.MicaAlpha, 0.76, 0.96)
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

// acrylic returns an ultra-restrained, glare-free Windows 11 Fluent 2 matte-translucent material
// strictly for transient menus, dropdown popovers, command palette, toasts, and Pure Canvas HUDs.
// Zero top-down glass sheen (SheenAmt=0) and zero directional specular bevel rims (RimMode=0):
// perimeter framing uses a clean, uniform 1px hairline border. Modal dialogs use pure solid matte.
func (a *AppUI) acrylic(kind acrylicKind, hovered, accent bool) acrylicMaterial {
	useOSMat := a.hasOSMaterial && !a.pureCanvasOpaque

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
		m.Blur = 18
		m.Tint = myui.RGB(38, 38, 41)
		m.LumTarget = 0.160
		m.LumOpacity = 0.84
		m.TintOpacity = 0.64
		m.SatBoost = 1.00
		m.Exclusion = 0.010
		m.NoiseAmt = 0.008
		m.SheenAmt = 0.0
		m.MicaAlpha = 0.88
		m.RimMode = 0.0
	case acrylicHUD:
		m.Blur = 16
		m.Tint = myui.RGB(34, 34, 37)
		m.LumTarget = 0.145
		if hovered {
			m.LumTarget = 0.165
		}
		m.LumOpacity = 0.84
		m.TintOpacity = 0.68
		m.SatBoost = 1.00
		m.Exclusion = 0.010
		m.NoiseAmt = 0.008
		m.SheenAmt = 0.0
		m.MicaAlpha = 0.88
		m.RimMode = 0.0
	case acrylicSheet:
		// Retained for unit-test coverage; live modal dialogs use solid matte ColorSheetBg below.
		m.Blur = 18
		m.Tint = myui.RGB(34, 34, 37)
		m.LumTarget = 0.145
		m.LumOpacity = 0.88
		m.TintOpacity = 0.78
		m.SatBoost = 1.00
		m.Exclusion = 0.008
		m.NoiseAmt = 0.006
		m.SheenAmt = 0.0
		m.MicaAlpha = 0.94
		m.RimMode = 0.0
	case acrylicChrome:
		// Retained for shader unit-test coverage; persistent chrome bars use clean Fluent layers below.
		m.Blur = 18
		m.Tint = myui.RGB(30, 30, 33)
		m.LumTarget = 0.140
		m.LumOpacity = 0.84
		m.TintOpacity = 0.72
		m.SatBoost = 1.00
		m.Exclusion = 0.010
		m.NoiseAmt = 0.008
		m.SheenAmt = 0.0
		m.MicaAlpha = 0.86
		m.RimMode = 0.0
	}
	return m
}

func (a *AppUI) activeRootVeil() float32 {
	if !a.hasOSMaterial || a.pureCanvasOpaque {
		return 0.0
	}
	return 0.08
}

// styleDockedChromeBar styles the seamless Windows 11 Photos top bar / bottom strip:
// completely borderless & transparent over the unified #171719 / Mica Alt / Ambient window floor so
// there are zero hard horizontal bar seams slicing the canvas.
func (a *AppUI) styleDockedChromeBar(elem myui.Element, _, _ bool) myui.Element {
	return elem
}

// styleScrollChromeBar provides a clean matching canvas backdrop for scrollable views (e.g. Gallery pager)
// so scrolled cards never bleed behind controls while preserving seamless color continuity.
func (a *AppUI) styleScrollChromeBar(elem myui.Element) myui.Element {
	if a.hasOSMaterial && !a.effectiveReduceTransparency() {
		return elem.Background(myui.RGBA(23, 23, 25, 0.88))
	}
	return elem.Background(ColorChromeShellBg)
}

// styleFloatingPanelCard styles the Windows 11 Photos floating inset rounded card used for both
// the right Info panel and the right Editor panel: deep charcoal elevation over Mica Alt / Darkroom
// with a whisper-thin hairline rim (zero chalky gray lift, zero heavy popup shadow).
func (a *AppUI) styleFloatingPanelCard(elem myui.Element) myui.Element {
	reduceTrans := a.effectiveReduceTransparency()
	incContrast := a.effectiveIncreaseContrast()

	rim := ColorFloatingCardBorder
	if incContrast {
		rim = myui.RGBA(255, 255, 255, 0.24)
	}
	isAmbientNonMica := !a.hasOSMaterial && a.State != nil && a.State.BgStyle == app.BgAmbient
	bg := ColorMicaCardBg
	if reduceTrans || isAmbientNonMica {
		bg = ColorFloatingCardBg
	}
	return elem.Radius(RadiusModal).
		Background(bg).
		Border(1, rim)
}

// styleDockedSidePane styles the seamless Settings left navigation rail directly on the window floor
// (no dark slab or hard T-junction seam, matching native Windows 11 Settings).
func (a *AppUI) styleDockedSidePane(elem myui.Element, _, _ bool) myui.Element {
	return elem
}

// styleAcrylicDock styles compact transient HUD bars that genuinely float over full-bleed canvas
// (Pure Canvas hover-reveal exit/window bar and Slideshow badge) with glare-free matte micro-translucency.
func (a *AppUI) styleAcrylicDock(elem myui.Element, radius float32, hovered, accent bool) myui.Element {
	elem.Radius(radius)
	reduceTrans := a.effectiveReduceTransparency()
	incContrast := a.effectiveIncreaseContrast()

	rimCol := ColorModalBorder
	switch {
	case accent:
		rimCol = ColorAccentBorder
	case incContrast:
		rimCol = myui.RGBA(255, 255, 255, 0.34)
	}

	if reduceTrans {
		bg := myui.Hex("#202023")
		if accent {
			bg = ColorAccentSolidBg
		} else if hovered {
			bg = myui.Hex("#28282C")
		}
		return elem.Background(bg).Border(1, rimCol)
	}

	a.telemetry.acrylicDrawCount++
	elem.Material(a.acrylic(acrylicHUD, hovered, accent)).
		Border(1, rimCol).
		Shadow(0, 6, 18, 0, myui.RGBA(0, 0, 0, 0.34))
	return elem
}

// styleAcrylicPopover attaches ultra-restrained glare-free Win11 matte micro-translucency
// to transient menus, dropdown popovers, command palette, and toasts (zero specular sheen/rim).
func (a *AppUI) styleAcrylicPopover(elem myui.Element, radius float32) myui.Element {
	reduceTrans := a.effectiveReduceTransparency()
	incContrast := a.effectiveIncreaseContrast()
	rim := ColorModalBorder
	if incContrast {
		rim = myui.RGBA(255, 255, 255, 0.34)
	}
	elem.Radius(radius).
		Border(1, rim).
		Shadow(0, 8, 22, 0, myui.RGBA(0, 0, 0, 0.36))

	if reduceTrans {
		return elem.Background(ColorPopoverSolidBg)
	}

	a.telemetry.acrylicDrawCount++
	elem.Material(a.acrylic(acrylicFlyout, false, false))
	return elem
}

// drawAcrylicBackdrop paints glare-free matte translucent backdrop inside custom Draw callbacks.
func (a *AppUI) drawAcrylicBackdrop(p *myui.Painter, r myui.Rect, radius float32) {
	rim := ColorModalBorder
	if a.effectiveIncreaseContrast() {
		rim = myui.RGBA(255, 255, 255, 0.34)
	}
	if a.effectiveReduceTransparency() {
		p.Fill(r, ColorPopoverSolidBg, radius)
		p.Stroke(r, rim, radius, 1)
		return
	}
	a.acrylic(acrylicHUD, false, false).PaintMaterial(p, r, [4]float32{radius, radius, radius, radius})
	p.Stroke(r, rim, radius, 1)
}

// styleAcrylicSheet styles interruptive modal dialogs (Save Confirm, Rename, Delete, Archive Password, Open Choice)
// as authentic solid matte WinUI 3 ContentDialogs (zero backdrop blur, zero glass sheen/bevel).
func (a *AppUI) styleAcrylicSheet(elem myui.Element, radius float32) myui.Element {
	rim := ColorModalBorder
	if a.effectiveIncreaseContrast() {
		rim = myui.RGBA(255, 255, 255, 0.34)
	}
	return elem.Radius(radius).
		Background(ColorSheetBg).
		Border(1, rim).
		Shadow(0, 14, 32, 0, myui.RGBA(0, 0, 0, 0.46))
}
