package ui

import (
	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

// glassTintFactor returns normalized [0..1] tint concentration ("着色浓度"), independent of Clear/Frosted mode.
func (a *AppUI) glassTintFactor() float32 {
	return clamp32F(float32(a.State.Settings.GlassTint)/100.0, 0.0, 1.0)
}

// glassClarityFactor maps continuous GlassTint (0% untinted <-> 100% deeply tinted) to optical clarity.
func (a *AppUI) glassClarityFactor() float32 {
	tint := a.glassTintFactor()
	return clamp32F(0.92-tint*0.87, 0.05, 0.92)
}

// glassFrostFactor returns 0.0 for "透明" (GlassClear) and 1.0 for "磨砂" (GlassFrosted).
func (a *AppUI) glassFrostFactor() float32 {
	if a.State.Settings.GlassPreset == app.GlassFrosted {
		return 1.0
	}
	return 0.0
}

func (a *AppUI) activeRootVeil() float32 {
	if !a.hasOSMaterial || a.pureCanvasOpaque {
		return 0.0
	}
	return 0.06
}

// styleStagePill applies aicsiy's 3D Liquid Glass ("透明") or Frosted Glass ("磨砂") capsule renderer.
func (a *AppUI) styleStagePill(elem myui.Element, radius float32, roaming, hovered, accent bool) myui.Element {
	elem.Radius(radius)

	st := a.State
	reduceTrans := st.Settings.ReduceTransparency
	incContrast := st.Settings.IncreaseContrast

	if reduceTrans {
		elem.Draw(func(p *myui.Painter, r myui.Rect) {
			bg := myui.Hex("#242426")
			if hovered {
				bg = myui.Hex("#2E2E31")
			}
			if accent {
				bg = myui.Hex("#1C2E3A")
			}
			p.Fill(r, bg, radius)
			borderCol := myui.RGBA(255, 255, 255, 0.11)
			switch {
			case accent:
				borderCol = ColorAccentBorder
			case incContrast:
				borderCol = myui.RGBA(255, 255, 255, 0.38)
			case hovered:
				borderCol = myui.RGBA(255, 255, 255, 0.17)
			}
			p.Stroke(r, borderCol, radius, 1)
		})
		return elem
	}

	useOSMat := a.hasOSMaterial && !a.pureCanvasOpaque
	var mode float32
	switch {
	case roaming:
		mode = 2.0
	case useOSMat:
		mode = 0.0
	default:
		mode = 1.0
	}
	tint := a.glassTintFactor()
	frost := a.glassFrostFactor()
	rootVeil := a.activeRootVeil()
	var hoverF, winActF, accentF, contrastF, hasAcrF float32
	if hovered {
		hoverF = 1.0
	}
	if a.winActive {
		winActF = 1.0
	}
	if accent {
		accentF = 1.0
	}
	if incContrast {
		contrastF = 1.0
	}
	if useOSMat {
		hasAcrF = 1.0
	}
	// "透明" (frost=0): direct 1:1 crystal backdrop clarity (0 blur -> skips 2 redundant blur RT passes per pill).
	// "磨砂" (frost=1): lush 16.0 DIP Gaussian matte frost.
	blur := float32(0)
	if frost > 0.5 {
		blur = 16.0
	}

	elem.Draw(func(p *myui.Painter, r myui.Rect) {
		if p.Accelerated() {
			a.drawStagePillGlass(p, r, blur, radius, mode, tint, frost, hoverF, winActF, accentF, contrastF, rootVeil, 0, hasAcrF)
			return
		}

		// Clean crystalline neutral-graphite CPU fallback for headless tests / non-accelerated surfaces
		baseA := clamp32F(0.32+frost*0.22+tint*0.40, 0.26, 0.90)
		topCol := myui.RGBA(50, 50, 54, baseA)
		botCol := myui.RGBA(26, 26, 29, min(baseA+0.08, 0.94))
		p.FillGradient(r, myui.LinearGradient{Angle: 180, From: topCol, To: botCol}, radius)
		rimCol := myui.RGBA(255, 255, 255, 0.20)
		switch {
		case accent:
			rimCol = ColorAccentBorder
		case incContrast:
			rimCol = myui.RGBA(255, 255, 255, 0.44)
		case hovered:
			rimCol = myui.RGBA(255, 255, 255, 0.34)
		}
		p.Stroke(r, rimCol, radius, 1)
	})
	return elem
}

// drawFloatingGlassPanel paints an alpha-aware Liquid Glass ("透明") or Frosted ("磨砂") surface for
// context menus, zoom popovers, command palette, and minimap frames.
func (a *AppUI) drawFloatingGlassPanel(p *myui.Painter, r myui.Rect, radius float32) {
	st := a.State
	if st.Settings.ReduceTransparency {
		p.Fill(r, myui.RGBA(28, 28, 30, 0.99), radius)
		rim := myui.RGBA(255, 255, 255, 0.12)
		if st.Settings.IncreaseContrast {
			rim = myui.RGBA(255, 255, 255, 0.38)
		}
		p.Stroke(r, rim, radius, 1)
		return
	}

	useOSMat := a.hasOSMaterial && !a.pureCanvasOpaque
	mode := float32(4.0)
	if useOSMat {
		mode = 3.0
	}
	tint := a.glassTintFactor()
	frost := a.glassFrostFactor()
	var winActF, contrastF, hasAcrF float32
	if a.winActive {
		winActF = 1.0
	}
	if st.Settings.IncreaseContrast {
		contrastF = 1.0
	}
	if useOSMat {
		hasAcrF = 1.0
	}
	blur := float32(2.0)
	if frost > 0.5 {
		blur = 20.0
	}
	if p.Accelerated() {
		a.drawStagePillGlass(p, r, blur, radius, mode, tint, frost, 0, winActF, 0, contrastF, a.activeRootVeil(), 0, hasAcrF)
		return
	}
	topCol := myui.RGBA(36, 36, 38, 0.92)
	botCol := myui.RGBA(26, 26, 28, 0.95)
	if useOSMat {
		topCol = myui.RGBA(34, 34, 36, 0.80)
		botCol = myui.RGBA(24, 24, 26, 0.84)
	}
	p.FillGradient(r, myui.LinearGradient{Angle: 180, From: topCol, To: botCol}, radius)
	rim := myui.RGBA(255, 255, 255, 0.16)
	if st.Settings.IncreaseContrast {
		rim = myui.RGBA(255, 255, 255, 0.36)
	}
	p.Stroke(r, rim, radius, 1)
}

// styleFloatingMenuPanel attaches alpha-aware Liquid Glass + soft elevation shadow to floating menus & popovers.
func (a *AppUI) styleFloatingMenuPanel(elem myui.Element, radius float32) myui.Element {
	elem.Radius(radius).Shadow(0, 12, 28, 0, myui.RGBA(0, 0, 0, 0.34))
	if a.State != nil && a.State.Settings.ReduceTransparency {
		elem.Background(myui.RGB(26, 26, 29))
	}
	elem.Draw(func(p *myui.Painter, r myui.Rect) {
		a.drawFloatingGlassPanel(p, r, radius)
	})
	return elem
}

// drawSettingsGlassPanel paints the GNOME-split dual-material surface for Settings:
//   - Left Sidebar (0..railW): live Clear/Frosted Liquid Glass with Snell's-law edge refraction
//   - Right Content (railW..W): luminance-clamped dark velvet guaranteeing >=9:1 WCAG text legibility
func (a *AppUI) drawSettingsGlassPanel(p *myui.Painter, r myui.Rect, radius, railW float32) {
	st := a.State
	if st.Settings.ReduceTransparency {
		p.Fill(r, myui.Hex("#1C1C1E"), radius)
		p.Clip(r, radius, func() {
			p.Fill(myui.Rect{X: r.X, Y: r.Y, W: railW, H: r.H}, myui.Hex("#252527"), 0)
			p.Fill(myui.Rect{X: r.X + railW, Y: r.Y, W: 1, H: r.H}, myui.RGBA(255, 255, 255, 0.07), 0)
		})
		rim := myui.RGBA(255, 255, 255, 0.12)
		if st.Settings.IncreaseContrast {
			rim = myui.RGBA(255, 255, 255, 0.36)
		}
		p.Stroke(r, rim, radius, 1)
		return
	}

	useOSMat := a.hasOSMaterial && !a.pureCanvasOpaque
	mode := float32(6.0)
	if useOSMat {
		mode = 5.0
	}
	tint := a.glassTintFactor()
	frost := a.glassFrostFactor()
	var winActF, contrastF, hasAcrF float32
	if a.winActive {
		winActF = 1.0
	}
	if st.Settings.IncreaseContrast {
		contrastF = 1.0
	}
	if useOSMat {
		hasAcrF = 1.0
	}
	blur := float32(4.0)
	if frost > 0.5 {
		blur = 20.0
	}
	if p.Accelerated() {
		a.drawStagePillGlass(p, r, blur, radius, mode, tint, frost, 0, winActF, 0, contrastF, a.activeRootVeil(), railW, hasAcrF)
		return
	}

	p.Clip(r, radius, func() {
		railAlpha := clamp32F(0.44+frost*0.18+tint*0.26, 0.42, 0.88)
		p.Fill(myui.Rect{X: r.X, Y: r.Y, W: railW, H: r.H}, myui.RGBA(38, 38, 40, railAlpha), 0)
		p.Fill(myui.Rect{X: r.X + railW, Y: r.Y, W: max(r.W-railW, 0), H: r.H}, myui.RGBA(28, 28, 30, 0.96), 0)
		p.Fill(myui.Rect{X: r.X + railW, Y: r.Y, W: 1, H: r.H}, myui.RGBA(255, 255, 255, 0.07), 0)
	})
	rim := myui.RGBA(255, 255, 255, 0.15)
	if st.Settings.IncreaseContrast {
		rim = myui.RGBA(255, 255, 255, 0.36)
	}
	p.Stroke(r, rim, radius, 1)
}
