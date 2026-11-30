package ui

import (
	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// stagePillGlassShader renders physical iOS-style 3D Liquid Glass ("透明") and domestic-Android-inspired
// matte Frosted Glass ("磨砂"), with independent Tint Concentration ("着色浓度"):
//   - "透明" (Frost = 0): Razor-sharp backdrop (0.45 DIP), plump circular-meniscus Snell's-law refraction
//     (IOR 1.62), interior convex droplet magnification, wavelength-dependent R/G/B chromatic dispersion,
//     mirror-folded total internal reflection at grazing rims, and dual-corner Schlick Fresnel specular glints.
//   - "磨砂" (Frost = 1): Lush Gaussian frosted backdrop (16..20 DIP), calm bevel depth, zero rainbow dispersion,
//     and silky satin rim diffusion.
//   - Over painted content (photos, ambient glow, darkroom backdrop), alpha reaches 1.0 so 100% of rays pass
//     through the refracted lens without unrefracted double-exposure ghosting.
var stagePillGlassShader = shader.MustCompile(`package main

var Radius float
var Mode float
var Tint float
var Frost float
var Hover float
var WinActive float
var Accent float
var Contrast float
var RootVeil float
var RailW float
var HasAcrylic float

func mirrorBox(q vec2, rs vec2) vec2 {
	hi := max(rs-vec2(1.0), vec2(1.0))
	p := abs(q - vec2(0.5))
	over := max(p-(hi-vec2(0.5)), vec2(0.0))
	return clamp(p-2.0*over+vec2(0.5), vec2(0.5), hi)
}

func iosLensShift(inDist float, bezel float, ior float, frost float) float {
	if bezel <= 0.0 || inDist >= bezel {
		return 0.0
	}
	u := clamp(1.0-max(inDist, 0.0)/bezel, 0.0, 0.992)
	// Plump circular/liquid-droplet meniscus in Clear mode (exp ~2.05) vs gentler bevel in Frosted mode
	expK := mix(2.05, 3.10, frost)
	uPow := pow(u, expK)
	denom := max(sqrt(max(1.0-uPow, 0.0008)), 0.065)
	slope := pow(u, expK-1.0) / denom
	invLen := 1.0 / sqrt(1.0+slope*slope)
	sinA := slope * invLen
	cosA := invLen
	sinB := clamp(sinA/ior, 0.0, 0.995)
	cosB := sqrt(max(1.0-sinB*sinB, 0.001))
	tanDelta := (sinA*cosB - cosA*sinB) / max(cosA*cosB+sinA*sinB, 0.06)
	strength := mix(2.55, 0.95, frost)
	return bezel * strength * tanDelta
}

func Fragment(dst vec4, pos vec2) vec4 {
	rs := rectSize()
	half := rs * 0.5
	rad := min(Radius, min(half.x, half.y))
	pRel := pos - half
	inner := max(half-vec2(rad), vec2(0.0))
	q := abs(pRel) - inner
	outside := max(q, vec2(0.0))
	outLen := length(outside)
	sd := outLen + min(max(q.x, q.y), 0.0) - rad

	cov := smoothstep(0.75, -0.75, sd)
	inDist := max(-sd, 0.0)

	// Smooth squircle-biased outward normal field (continuous across straight-to-corner joins)
	sx := 1.0
	if pRel.x < 0.0 {
		sx = -1.0
	}
	sy := 1.0
	if pRel.y < 0.0 {
		sy = -1.0
	}
	normRad := min(rad*1.45, min(half.x, half.y))
	normInner := max(half-vec2(normRad), vec2(0.0))
	nq := abs(pRel) - normInner
	nout := max(nq, vec2(0.0))
	noutLen := length(nout)
	var grad vec2
	if noutLen > 0.001 {
		grad = vec2(sx, sy) * (nout / noutLen)
	} else if nq.x > nq.y {
		grad = vec2(sx, 0.0)
	} else {
		grad = vec2(0.0, sy)
	}

	// Generous iOS curved liquid bezel + convex droplet center magnification in Clear ("透明") mode
	maxBezel := 28.0
	if Mode >= 2.5 && Mode < 4.5 {
		maxBezel = 32.0
	} else if Mode >= 4.5 {
		maxBezel = 26.0
	}
	bezelW := min(maxBezel, min(rs.x, rs.y)*0.50)
	bezelCurve := clamp(1.0-inDist/max(bezelW, 1.0), 0.0, 1.0)

	// Plano-convex liquid droplet magnification across the interior in Clear mode
	magScale := 0.145 * (1.0 - Frost)
	if Mode >= 2.5 {
		magScale = 0.045 * (1.0 - Frost)
	}
	domePull := (pRel / max(half, vec2(1.0))) * min(half, vec2(26.0)) * magScale

	// Per-channel Cauchy/Khronos wavelength dispersion in Clear mode (collapses cleanly in Frosted mode)
	baseIOR := mix(1.62, 1.48, Frost)
	spread := 0.095 * (1.0 - Frost)
	shiftR := iosLensShift(inDist, bezelW, baseIOR-spread, Frost)
	shiftG := iosLensShift(inDist, bezelW, baseIOR, Frost)
	shiftB := iosLensShift(inDist, bezelW, baseIOR+spread*1.08, Frost)

	uvR := mirrorBox(pos-domePull-grad*shiftR, rs)
	uvG := mirrorBox(pos-domePull-grad*shiftG, rs)
	uvB := mirrorBox(pos-domePull-grad*shiftB, rs)

	bgR := backdropSample(uvR)
	bg := backdropSample(uvG)
	bgB := backdropSample(uvB)

	rCh := bgR.r / max(bgR.a, 0.001)
	gCh := bg.g / max(bg.a, 0.001)
	bCh := bgB.b / max(bgB.a, 0.001)
	photoRGB := clamp(vec3(rCh, gCh, bCh), vec3(0.0), vec3(1.0))

	// 3D surface normal tilt & Schlick Fresnel + iOS dual-corner wet specular highlights
	uRim := clamp(1.0-inDist/max(bezelW, 1.0), 0.0, 0.99)
	slope3D := (uRim / max(sqrt(1.0-uRim*uRim), 0.09)) * mix(1.35, 0.65, Frost)
	n3 := normalize(vec3(grad*slope3D, 1.0))
	cosI := clamp(n3.z, 0.0, 1.0)
	fresnel := 0.055 + 0.945*pow(1.0-cosI, 4.0)

	keyDot := clamp(dot(grad, vec2(-0.38, -0.925)), 0.0, 1.0)
	causticDot := clamp(dot(grad, vec2(0.36, 0.933)), 0.0, 1.0)
	activeMod := 0.76 + 0.24*WinActive

	wetGloss := mix(1.0, 0.42, Frost)
	domeSheen := pow(clamp(1.0-pos.y/max(rs.y, 1.0), 0.0, 1.0), 1.65) * (0.048 + 0.026*Hover) * activeMod
	meniscus := fresnel * (0.09 + 0.28*pow(keyDot, 1.6)*wetGloss + 0.14*pow(causticDot, 2.0)*wetGloss + 0.04*Hover) * activeMod
	rim := smoothstep(1.35+0.55*Contrast, 0.0, abs(inDist-0.60)) * (0.24 + 0.26*Contrast + 0.56*keyDot*wetGloss + 0.26*causticDot*wetGloss + 0.14*Hover) * activeMod

	// Subtle internal thickness shadow just inside the bevel to anchor 3D physical volume
	innerDepth := smoothstep(0.0, bezelW*0.45, inDist) * (1.0 - smoothstep(bezelW*0.45, bezelW, inDist)) * 0.085 * (1.0 - Frost*0.5)

	// Detect painted stage content vs bare translucent OS Dark Acrylic veil
	veilCeil := min(RootVeil+0.38, 0.88)
	contentCov := smoothstep(RootVeil+0.025, max(veilCeil, RootVeil+0.075), bg.a)
	luma := dot(photoRGB, vec3(0.2126, 0.7152, 0.0722))

	var glassRGB vec3
	var alpha float
	if Mode < 2.5 {
		// Floating Stage Capsules (TopBar, BottomDock, Filmstrip, Welcome Pill):
		// Over painted content, alpha is 1.0 so 100% of background light refracts cleanly through the lens!
		vib := clamp(mix(vec3(luma), photoRGB, mix(1.22, 1.38, Frost)), vec3(0.0), vec3(1.0))

		// Gentle highlight guard over blazing white clouds so crisp white icons stay readable even at 0% Tint
		brightGuard := smoothstep(0.66, 0.98, luma) * (0.20 * (1.0 - Tint*0.65) * (1.0 - Frost*0.4))
		clearTrans := clamp(vib*(0.97-brightGuard)+vec3(0.014, 0.018, 0.026), vec3(0.0), vec3(1.0)) * (1.0 - innerDepth)
		frostTrans := clamp(vib*0.76+vec3(0.095, 0.108, 0.138), vec3(0.0), vec3(1.0))
		baseTrans := mix(clearTrans, frostTrans, Frost)

		smokedTint := vec3(0.068, 0.080, 0.110)
		tintWeight := clamp(mix(0.04, 0.16, Frost)+Tint*mix(0.84, 0.76, Frost), 0.04, 0.92)
		overPhotoRGB := mix(baseTrans, smokedTint, tintWeight) + vec3(0.026)*Hover + vec3(0.93, 0.97, 1.0)*(domeSheen+meniscus)
		overPhotoA := 1.0

		if Mode < 0.5 || (Mode > 1.5 && HasAcrylic > 0.5) {
			acrBase := mix(vec3(0.145, 0.168, 0.220), vec3(0.125, 0.144, 0.188), Frost)
			acrRGB := mix(acrBase, smokedTint, Tint*0.65) + vec3(0.028)*Hover + vec3(0.92, 0.96, 1.0)*(domeSheen+meniscus)
			acrAlpha := clamp(mix(0.16, 0.42, Frost)+Tint*mix(0.66, 0.48, Frost)+0.05*Hover+meniscus*0.58+rim*0.62, 0.0, 0.95)
			glassRGB = mix(acrRGB, overPhotoRGB, contentCov)
			alpha = mix(acrAlpha, overPhotoA, contentCov)
		} else {
			glassRGB = overPhotoRGB
			alpha = overPhotoA
		}
	} else if Mode < 4.5 {
		// Floating Context Menus, Zoom Popover, Command Palette & Minimap:
		vib := clamp(mix(vec3(luma), photoRGB, 1.24), vec3(0.0), vec3(1.0))
		clearMenu := clamp(vib*0.78+vec3(0.032, 0.038, 0.054), vec3(0.0), vec3(1.0))
		frostMenu := clamp(vib*0.64+vec3(0.082, 0.094, 0.122), vec3(0.0), vec3(1.0))
		menuBase := mix(clearMenu, frostMenu, Frost)
		menuTint := clamp(mix(0.34, 0.46, Frost)+Tint*0.50, 0.30, 0.94)
		overPhotoRGB := mix(menuBase, vec3(0.072, 0.084, 0.114), menuTint) + vec3(0.92, 0.96, 1.0)*(domeSheen*0.72+meniscus*0.65)
		overPhotoA := 1.0

		if Mode < 3.5 {
			overAcrRGB := mix(vec3(0.125, 0.142, 0.184), vec3(0.075, 0.086, 0.116), Tint*0.60) + vec3(0.90, 0.95, 1.0)*(domeSheen*0.76+meniscus*0.65)
			overAcrA := clamp(mix(0.52, 0.72, Frost)+Tint*0.32+meniscus*0.28+rim*0.38, 0.0, 0.95)
			glassRGB = mix(overAcrRGB, overPhotoRGB, contentCov)
			alpha = mix(overAcrA, overPhotoA, contentCov)
		} else {
			glassRGB = overPhotoRGB
			alpha = 1.0
		}
	} else {
		// GNOME-Inspired Split Settings Sheet:
		//   - Left Navigation Sidebar (pos.x < RailW): live Clear/Frosted Liquid Glass with Snell's-law refraction
		//   - Right Content Pane (pos.x >= RailW): luminance-clamped dark velvet (>=9:1 WCAG text contrast)
		splitT := smoothstep(RailW-0.6, RailW+0.6, pos.x)

		// 1. Left Rail Material
		vibRail := clamp(mix(vec3(luma), photoRGB, 1.24), vec3(0.0), vec3(1.0))
		railClear := clamp(vibRail*0.84+vec3(0.028, 0.034, 0.048), vec3(0.0), vec3(1.0))
		railFrost := clamp(vibRail*0.68+vec3(0.088, 0.100, 0.130), vec3(0.0), vec3(1.0))
		railTintW := clamp(mix(0.24, 0.40, Frost)+Tint*0.56, 0.20, 0.92)
		railPhotoRGB := mix(mix(railClear, railFrost, Frost), vec3(0.075, 0.088, 0.118), railTintW) + vec3(0.92, 0.96, 1.0)*(domeSheen*0.68+meniscus*0.60)
		railPhotoA := 1.0

		railAcrRGB := mix(vec3(0.128, 0.146, 0.188), vec3(0.078, 0.090, 0.120), Tint*0.58) + vec3(0.90, 0.95, 1.0)*(domeSheen*0.72+meniscus*0.60)
		railAcrA := clamp(mix(0.34, 0.58, Frost)+Tint*0.42+meniscus*0.26+rim*0.34, 0.0, 0.92)
		railRGB := mix(railAcrRGB, railPhotoRGB, contentCov)
		railA := mix(railAcrA, railPhotoA, contentCov)
		if HasAcrylic <= 0.5 && Mode > 5.5 {
			railRGB = railPhotoRGB
			railA = railPhotoA
		}

		// 2. Right Content Velvet Material (tone-mapped luminance clamp + subtle ambient color)
		targetL := 0.112 + 0.042*(1.0-pow(max(1.0-luma, 0.0), 1.8))
		chroma := clamp(photoRGB-vec3(luma), vec3(-0.35), vec3(0.35))
		velvetRGB := clamp(vec3(targetL)+chroma*mix(0.18, 0.09, Tint)+vec3(0.006, 0.010, 0.018), vec3(0.095), vec3(0.195))
		velvetRGB = velvetRGB + vec3(0.90, 0.95, 1.0)*(domeSheen*0.24+meniscus*0.26)
		velvetA := 0.97
		if HasAcrylic > 0.5 {
			velvetA = mix(clamp(mix(0.84, 0.93, Frost)+Tint*0.08, 0.84, 0.96), 0.97, contentCov)
		}

		glassRGB = mix(railRGB, velvetRGB, splitT)
		alpha = mix(railA, velvetA, splitT)

		seam := smoothstep(0.9, 0.0, abs(pos.x-RailW))
		glassRGB = mix(glassRGB, glassRGB+vec3(0.065), seam*0.65)
	}

	rimCol := mix(vec3(0.93, 0.97, 1.0), vec3(0.32, 0.78, 0.99), Accent)
	glassRGB = glassRGB + rimCol*(rim*(1.0+0.35*Accent))
	if Accent > 0.5 {
		glassRGB = glassRGB + vec3(0.06, 0.24, 0.36)*(0.18+0.24*bezelCurve)
	}
	glassRGB = clamp(glassRGB, vec3(0.0), vec3(1.0))
	finalA := alpha * cov
	return vec4(glassRGB*finalA, finalA)
}
`)

var (
	uPillRadius    = stagePillGlassShader.Uniform("Radius")
	uPillMode      = stagePillGlassShader.Uniform("Mode")
	uPillTint      = stagePillGlassShader.Uniform("Tint")
	uPillFrost     = stagePillGlassShader.Uniform("Frost")
	uPillHover     = stagePillGlassShader.Uniform("Hover")
	uPillWinActive = stagePillGlassShader.Uniform("WinActive")
	uPillAccent    = stagePillGlassShader.Uniform("Accent")
	uPillContrast   = stagePillGlassShader.Uniform("Contrast")
	uPillRootVeil   = stagePillGlassShader.Uniform("RootVeil")
	uPillRailW      = stagePillGlassShader.Uniform("RailW")
	uPillHasAcrylic = stagePillGlassShader.Uniform("HasAcrylic")
)

func (a *AppUI) scratchPillValues() *shader.Values {
	if a.pillVals == nil {
		a.pillVals = stagePillGlassShader.NewValues()
	}
	return a.pillVals
}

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
	if !a.hasOSAcrylic {
		return 0.0
	}
	veil := clamp32F(float32(a.State.Settings.AcrylicOpacity)/100.0, 0.0, 0.85)
	if !a.State.HasImage() && veil < 0.34 {
		veil = 0.34
	}
	return veil
}

// styleStagePill applies aicsiy's 3D Liquid Glass ("透明") or Frosted Glass ("磨砂") capsule renderer.
func (a *AppUI) styleStagePill(elem myui.Element, radius float32, roaming, hovered, accent bool) myui.Element {
	elem.Radius(radius)

	st := a.State
	reduceTrans := st.Settings.ReduceTransparency
	incContrast := st.Settings.IncreaseContrast

	if reduceTrans {
		elem.Draw(func(p *myui.Painter, r myui.Rect) {
			bg := myui.Hex("#1E212B")
			if hovered {
				bg = myui.Hex("#292D3A")
			}
			if accent {
				bg = myui.Hex("#1A2D3C")
			}
			p.Fill(r, bg, radius)
			borderCol := myui.RGBA(255, 255, 255, 0.18)
			if incContrast {
				borderCol = myui.RGBA(255, 255, 255, 0.42)
			}
			if accent {
				borderCol = ColorAccentBorder
			}
			p.Stroke(r, borderCol, radius, 1)
		})
		return elem
	}

	var mode float32
	switch {
	case roaming:
		mode = 2.0
	case a.hasOSAcrylic:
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
	if a.hasOSAcrylic {
		hasAcrF = 1.0
	}
	// "透明" (frost=0): razor-sharp 0.45 DIP crystal lens so strong Snell's-law refraction & dispersion shine!
	// "磨砂" (frost=1): lush 16.0 DIP Gaussian matte frost!
	blur := float32(0.45)
	if frost > 0.5 {
		blur = 16.0
	}

	elem.Draw(func(p *myui.Painter, r myui.Rect) {
		if p.Accelerated() {
			vals := a.scratchPillValues()
			vals.
				Float(uPillRadius, radius).
				Float(uPillMode, mode).
				Float(uPillTint, tint).
				Float(uPillFrost, frost).
				Float(uPillHover, hoverF).
				Float(uPillWinActive, winActF).
				Float(uPillAccent, accentF).
				Float(uPillContrast, contrastF).
				Float(uPillRootVeil, rootVeil).
				Float(uPillRailW, 0).
				Float(uPillHasAcrylic, hasAcrF)
			stagePillGlassShader.Draw(p, r, shader.Options{
				BackdropBlur: blur,
				Values:       vals,
			})
			return
		}

		// Clean CPU fallback for headless tests / non-accelerated surfaces
		baseA := clamp32F(0.32+frost*0.24+tint*0.42, 0.26, 0.90)
		topCol := myui.RGBA(42, 48, 62, baseA)
		botCol := myui.RGBA(24, 28, 38, min(baseA+0.08, 0.94))
		p.FillGradient(r, myui.LinearGradient{Angle: 180, From: topCol, To: botCol}, radius)
		rimCol := myui.RGBA(255, 255, 255, 0.24)
		if incContrast {
			rimCol = myui.RGBA(255, 255, 255, 0.44)
		}
		if accent {
			rimCol = ColorAccentBorder
		} else if hovered {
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
		p.Fill(r, myui.RGBA(24, 27, 35, 0.99), radius)
		rim := myui.RGBA(255, 255, 255, 0.18)
		if st.Settings.IncreaseContrast {
			rim = myui.RGBA(255, 255, 255, 0.40)
		}
		p.Stroke(r, rim, radius, 1)
		return
	}

	mode := float32(4.0)
	if a.hasOSAcrylic {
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
	if a.hasOSAcrylic {
		hasAcrF = 1.0
	}
	blur := float32(2.0)
	if frost > 0.5 {
		blur = 20.0
	}
	if p.Accelerated() {
		vals := a.scratchPillValues()
		vals.
			Float(uPillRadius, radius).
			Float(uPillMode, mode).
			Float(uPillTint, tint).
			Float(uPillFrost, frost).
			Float(uPillHover, 0).
			Float(uPillWinActive, winActF).
			Float(uPillAccent, 0).
			Float(uPillContrast, contrastF).
			Float(uPillRootVeil, a.activeRootVeil()).
			Float(uPillRailW, 0).
			Float(uPillHasAcrylic, hasAcrF)
		stagePillGlassShader.Draw(p, r, shader.Options{
			BackdropBlur: blur,
			Values:       vals,
		})
		return
	}
	topCol := myui.RGBA(34, 38, 48, 0.90)
	botCol := myui.RGBA(22, 25, 34, 0.94)
	if a.hasOSAcrylic {
		topCol = myui.RGBA(30, 34, 44, 0.78)
		botCol = myui.RGBA(20, 23, 32, 0.82)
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
		p.Fill(r, myui.Hex("#20222A"), radius)
		p.Clip(r, radius, func() {
			p.Fill(myui.Rect{X: r.X, Y: r.Y, W: railW, H: r.H}, myui.Hex("#282B34"), 0)
			p.Fill(myui.Rect{X: r.X + railW, Y: r.Y, W: 1, H: r.H}, myui.RGBA(255, 255, 255, 0.08), 0)
		})
		rim := myui.RGBA(255, 255, 255, 0.16)
		if st.Settings.IncreaseContrast {
			rim = myui.RGBA(255, 255, 255, 0.38)
		}
		p.Stroke(r, rim, radius, 1)
		return
	}

	mode := float32(6.0)
	if a.hasOSAcrylic {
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
	if a.hasOSAcrylic {
		hasAcrF = 1.0
	}
	blur := float32(2.2)
	if frost > 0.5 {
		blur = 18.0
	}
	if p.Accelerated() {
		vals := a.scratchPillValues()
		vals.
			Float(uPillRadius, radius).
			Float(uPillMode, mode).
			Float(uPillTint, tint).
			Float(uPillFrost, frost).
			Float(uPillHover, 0).
			Float(uPillWinActive, winActF).
			Float(uPillAccent, 0).
			Float(uPillContrast, contrastF).
			Float(uPillRootVeil, a.activeRootVeil()).
			Float(uPillRailW, railW).
			Float(uPillHasAcrylic, hasAcrF)
		stagePillGlassShader.Draw(p, r, shader.Options{
			BackdropBlur: blur,
			Values:       vals,
		})
		return
	}

	p.Clip(r, radius, func() {
		railAlpha := clamp32F(0.46+frost*0.18+tint*0.26, 0.44, 0.88)
		p.Fill(myui.Rect{X: r.X, Y: r.Y, W: railW, H: r.H}, myui.RGBA(34, 38, 48, railAlpha), 0)
		p.Fill(myui.Rect{X: r.X + railW, Y: r.Y, W: max(r.W-railW, 0), H: r.H}, myui.RGBA(26, 28, 36, 0.94), 0)
		p.Fill(myui.Rect{X: r.X + railW, Y: r.Y, W: 1, H: r.H}, myui.RGBA(255, 255, 255, 0.08), 0)
	})
	rim := myui.RGBA(255, 255, 255, 0.14)
	if st.Settings.IncreaseContrast {
		rim = myui.RGBA(255, 255, 255, 0.34)
	}
	p.Stroke(r, rim, radius, 1)
}
