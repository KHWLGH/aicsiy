package ui

import (
	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// stagePillGlassShader renders calibrated Apple-style 3D Liquid Glass capsules, menus, and
// GNOME-split Settings sheets with:
//   - Physical Snell's-law (n = 1.5) curved bezel refraction & subtle chromatic dispersion
//   - Low-radius optical micro-frost so crisp background edges visibly bend & magnify at the rim
//   - Per-pixel alpha-aware blending so OS Dark Acrylic breathes through empty regions while any
//     stage content (photos, ambient aura, thumbnails, typography) refracts in every mode
//   - Split-material luminance-clamped velvet on Settings right content pane (>=9:1 text contrast)
var stagePillGlassShader = shader.MustCompile(`package main

var Radius float
var Mode float
var Clarity float
var Hover float
var WinActive float
var Accent float
var Contrast float
var RootVeil float
var LightStage float
var RailW float

func glassLens(t float, bezel float) float {
	if bezel <= 0.0 || t >= bezel {
		return 0.0
	}
	u := 1.0 - max(t, 0.0)/bezel
	v := 1.0 - u*u*u*u
	a := sqrt(v * sqrt(v))
	b := u * u * u
	n := sqrt(a*a + b*b)
	s := b / n
	c := a / n
	st := s / 1.5
	ct := sqrt(1.0 - st*st)
	return (s*ct - c*st) / (c*ct + s*st) / 1.1180340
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

	// Analytical unit outward normal for rounded-capsule SDF
	sx := 1.0
	if pRel.x < 0.0 {
		sx = -1.0
	}
	sy := 1.0
	if pRel.y < 0.0 {
		sy = -1.0
	}
	var grad vec2
	if outLen > 0.001 {
		grad = vec2(sx, sy) * (outside / outLen)
	} else if q.x > q.y {
		grad = vec2(sx, 0.0)
	} else {
		grad = vec2(0.0, sy)
	}

	// Calibrated n=1.5 Snell's-law curved optical meniscus + subtle R/B prismatic dispersion
	maxBezel := 22.0
	if Mode >= 3.5 {
		maxBezel = 30.0
	}
	bezelW := min(maxBezel, min(rs.x, rs.y)*0.48)
	bezelCurve := clamp(1.0-inDist/max(bezelW, 1.0), 0.0, 1.0)
	lens := glassLens(inDist, bezelW)
	disp := grad * (1.62 * bezelW * lens)

	bgR := backdropSample(pos - disp*1.06)
	bg := backdropSample(pos - disp)
	bgB := backdropSample(pos - disp*0.94)

	rCh := bgR.r / max(bgR.a, 0.001)
	gCh := bg.g / max(bg.a, 0.001)
	bCh := bgB.b / max(bgB.a, 0.001)
	photoRGB := clamp(vec3(rCh, gCh, bCh), vec3(0.0), vec3(1.0))

	// Overhead studio directional light + bottom caustic bounce + crisp Fresnel specular rim
	rimDot := clamp(dot(grad, vec2(-0.249, -0.968)), 0.0, 1.0)
	bounceDot := clamp(dot(grad, vec2(0.200, 0.980)), 0.0, 1.0)
	activeMod := 0.74 + 0.26*WinActive

	domeSheen := pow(clamp(1.0-pos.y/max(rs.y, 1.0), 0.0, 1.0), 1.5) * (0.058 + 0.025*Hover) * activeMod
	meniscus := pow(bezelCurve, 1.75) * (0.072 + 0.165*rimDot + 0.065*bounceDot + 0.03*Hover) * activeMod
	rim := smoothstep(1.30+0.55*Contrast, 0.0, abs(inDist-0.62)) * (0.20 + 0.24*Contrast + 0.46*rimDot + 0.16*bounceDot + 0.12*Hover) * activeMod

	// Detect painted stage content vs bare translucent OS Dark Acrylic veil
	veilCeil := min(RootVeil+0.42, 0.90)
	contentCov := smoothstep(RootVeil+0.03, max(veilCeil, RootVeil+0.08), bg.a)
	luma := dot(photoRGB, vec3(0.2126, 0.7152, 0.0722))

	var glassRGB vec3
	var alpha float
	if Mode < 2.5 {
		// Floating Stage Capsules (Welcome, TopBar, BottomDock, Filmstrip):
		// Refracts any underlying photo, ambient glow, or stage UI via Snell's lens while keeping
		// translucent alpha over bare OS Dark Acrylic so desktop blur shines through.
		vib := mix(vec3(luma), photoRGB, 1.42)
		var refractedBase vec3
		var refractedAlpha float
		if LightStage > 0.5 {
			// Over bright Gallery Light stage: smoked optical crystal keeps white icons/text crisp
			refractedBase = mix(vec3(0.125, 0.140, 0.178), clamp(vib*0.48+vec3(0.05, 0.06, 0.08), vec3(0.0), vec3(1.0)), mix(0.32, 0.52, Clarity))
			refractedAlpha = clamp(mix(0.86, 0.74, Clarity)+0.04*Hover+rim*0.20, 0.0, 0.96)
		} else {
			refractedBase = mix(vec3(0.082, 0.096, 0.130), clamp(vib*0.72+vec3(0.045, 0.056, 0.080), vec3(0.0), vec3(1.0)), mix(0.58, 0.84, Clarity))
			refractedAlpha = clamp(mix(0.78, 0.56, Clarity)+0.05*Hover+meniscus*0.26+rim*0.28, 0.0, 0.95)
		}
		roamRGB := refractedBase + vec3(0.028)*Hover + vec3(0.92, 0.96, 1.0)*(domeSheen+meniscus)

		if Mode < 0.5 || (Mode > 1.5 && RootVeil > 0.001) {
			acrRGB := vec3(0.138, 0.160, 0.210) + vec3(0.030)*Hover + vec3(0.90, 0.95, 1.0)*(domeSheen+meniscus)
			acrAlpha := clamp(mix(0.44, 0.26, Clarity)+0.06*Hover+meniscus*0.46+rim*0.54, 0.0, 0.92)
			glassRGB = mix(acrRGB, roamRGB, contentCov)
			alpha = mix(acrAlpha, refractedAlpha, contentCov)
		} else {
			glassRGB = roamRGB
			alpha = refractedAlpha
		}
	} else if Mode < 4.5 {
		// Floating Context Menus, Zoom Popover, Command Palette & Minimap:
		// Richer legibility frost while keeping crisp curved-bezel lens refraction along the perimeter
		vib := mix(vec3(luma), photoRGB, 1.24)
		smoked := mix(vec3(0.092, 0.106, 0.140), clamp(vib*0.56+vec3(0.052, 0.060, 0.084), vec3(0.0), vec3(1.0)), mix(0.38, 0.62, Clarity))
		if LightStage > 0.5 {
			smoked = mix(vec3(0.115, 0.128, 0.162), smoked, 0.45)
		}
		overPhotoRGB := smoked + vec3(0.92, 0.96, 1.0)*(domeSheen*0.68+meniscus*0.55)
		overPhotoA := clamp(mix(0.88, 0.74, Clarity)+rim*0.18, 0.0, 0.96)

		if Mode < 3.5 {
			overAcrRGB := vec3(0.122, 0.138, 0.178) + vec3(0.90, 0.95, 1.0)*(domeSheen*0.76+meniscus*0.62)
			overAcrA := clamp(mix(0.76, 0.58, Clarity)+meniscus*0.22+rim*0.34, 0.0, 0.92)
			glassRGB = mix(overAcrRGB, overPhotoRGB, contentCov)
			alpha = mix(overAcrA, overPhotoA, contentCov)
		} else {
			glassRGB = overPhotoRGB
			alpha = clamp(mix(0.91, 0.80, Clarity)+rim*0.16, 0.0, 0.97)
		}
	} else {
		// GNOME-Inspired Split Settings Sheet:
		//   - Left Navigation Sidebar (pos.x < RailW): luminous translucent Liquid Glass with lens refraction
		//   - Right Content Pane (pos.x >= RailW): luminance-clamped dark velvet (maps any bright photo into
		//     L in [0.105..0.152] while keeping 16% ambient color warmth, guaranteeing >=9:1 text contrast!)
		splitT := smoothstep(RailW-0.6, RailW+0.6, pos.x)

		// 1. Left Rail Material (lively translucent glass)
		vibRail := mix(vec3(luma), photoRGB, 1.22)
		railPhotoRGB := mix(vec3(0.105, 0.120, 0.156), clamp(vibRail*0.56+vec3(0.048, 0.056, 0.078), vec3(0.0), vec3(1.0)), mix(0.38, 0.64, Clarity))
		if LightStage > 0.5 {
			railPhotoRGB = mix(vec3(0.135, 0.150, 0.188), railPhotoRGB, 0.42)
		}
		railPhotoRGB = railPhotoRGB + vec3(0.92, 0.96, 1.0)*(domeSheen*0.64+meniscus*0.52)
		railPhotoA := clamp(mix(0.76, 0.52, Clarity)+rim*0.18, 0.0, 0.90)
		if LightStage > 0.5 {
			railPhotoA = max(railPhotoA, 0.82)
		}
		railAcrRGB := vec3(0.125, 0.142, 0.182) + vec3(0.90, 0.95, 1.0)*(domeSheen*0.72+meniscus*0.58)
		railAcrA := clamp(mix(0.62, 0.36, Clarity)+meniscus*0.20+rim*0.30, 0.0, 0.86)
		railRGB := mix(railAcrRGB, railPhotoRGB, contentCov)
		railA := mix(railAcrA, railPhotoA, contentCov)
		if RootVeil <= 0.001 && Mode > 5.5 {
			railRGB = railPhotoRGB
			railA = railPhotoA
		}

		// 2. Right Content Velvet Material (tone-mapped luminance clamp + subtle ambient color)
		targetL := 0.112 + 0.042*(1.0-pow(max(1.0-luma, 0.0), 1.8))
		chroma := clamp(photoRGB-vec3(luma), vec3(-0.35), vec3(0.35))
		velvetRGB := clamp(vec3(targetL)+chroma*mix(0.10, 0.18, Clarity)+vec3(0.006, 0.010, 0.018), vec3(0.095), vec3(0.195))
		velvetRGB = velvetRGB + vec3(0.90, 0.95, 1.0)*(domeSheen*0.26+meniscus*0.28)
		velvetA := clamp(mix(0.96, 0.91, Clarity)+rim*0.10, 0.90, 0.98)
		if RootVeil > 0.001 {
			velvetA = mix(clamp(mix(0.91, 0.84, Clarity), 0.82, 0.94), velvetA, contentCov)
		}

		glassRGB = mix(railRGB, velvetRGB, splitT)
		alpha = mix(railA, velvetA, splitT)

		// Crisp 1px tonal seam at x == RailW separating GNOME sidebar from content page
		seam := smoothstep(0.9, 0.0, abs(pos.x-RailW))
		glassRGB = mix(glassRGB, glassRGB+vec3(0.065), seam*0.65)
	}

	rimCol := mix(vec3(0.92, 0.96, 1.0), vec3(0.32, 0.78, 0.99), Accent)
	glassRGB = glassRGB + rimCol*(rim*(1.0+0.35*Accent))
	if Accent > 0.5 {
		glassRGB = glassRGB + vec3(0.06, 0.24, 0.36)*(0.20+0.24*bezelCurve)
	}
	glassRGB = clamp(glassRGB, vec3(0.0), vec3(1.0))
	finalA := alpha * cov
	return vec4(glassRGB*finalA, finalA)
}
`)

var (
	uPillRadius     = stagePillGlassShader.Uniform("Radius")
	uPillMode       = stagePillGlassShader.Uniform("Mode")
	uPillClarity    = stagePillGlassShader.Uniform("Clarity")
	uPillHover      = stagePillGlassShader.Uniform("Hover")
	uPillWinActive  = stagePillGlassShader.Uniform("WinActive")
	uPillAccent     = stagePillGlassShader.Uniform("Accent")
	uPillContrast   = stagePillGlassShader.Uniform("Contrast")
	uPillRootVeil   = stagePillGlassShader.Uniform("RootVeil")
	uPillLightStage = stagePillGlassShader.Uniform("LightStage")
	uPillRailW      = stagePillGlassShader.Uniform("RailW")
)

func (a *AppUI) nextPillValues() *shader.Values {
	if a.pillValsIdx >= len(a.pillValsPool) {
		a.pillValsPool = append(a.pillValsPool, stagePillGlassShader.NewValues())
	}
	v := a.pillValsPool[a.pillValsIdx]
	a.pillValsIdx++
	return v
}

// glassClarityFactor maps Apple-style continuous GlassTint (0% Clear <-> 100% Tinted) to shader Clarity.
func (a *AppUI) glassClarityFactor() float32 {
	tint := clamp32F(float32(a.State.Settings.GlassTint)/100.0, 0.0, 1.0)
	return clamp32F(0.92-tint*0.87, 0.05, 0.92)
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

func (a *AppUI) lightStageFlag() float32 {
	if a.State.BgStyle == app.BgGalleryLight {
		return 1.0
	}
	return 0.0
}

// styleStagePill applies aicsiy's calibrated 3D Liquid Glass capsule/button renderer:
//   - ReduceTransparency: clean solid darkroom capsule with crisp border
//   - Low-radius optical micro-frost (1.1..4.2 DIP) + n=1.5 Snell's-law edge refraction so underlying
//     imagery, ambient aura, and stage elements visibly bend & magnify along the curved capsule wall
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
	clarity := a.glassClarityFactor()
	rootVeil := a.activeRootVeil()
	lightStage := a.lightStageFlag()
	var hoverF, winActF, accentF, contrastF float32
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
	vals := a.nextPillValues()
	// Keep optical frost crisp (1.1..4.2 DIP) so Snell's-law bezel bending stays unmistakably visible!
	blur := clamp32F(4.2-clarity*3.3, 1.1, 4.2)

	elem.Draw(func(p *myui.Painter, r myui.Rect) {
		if p.Accelerated() {
			vals.
				Float(uPillRadius, radius).
				Float(uPillMode, mode).
				Float(uPillClarity, clarity).
				Float(uPillHover, hoverF).
				Float(uPillWinActive, winActF).
				Float(uPillAccent, accentF).
				Float(uPillContrast, contrastF).
				Float(uPillRootVeil, rootVeil).
				Float(uPillLightStage, lightStage).
				Float(uPillRailW, 0)
			stagePillGlassShader.Draw(p, r, shader.Options{
				BackdropBlur: blur,
				Values:       vals,
			})
			return
		}

		// Clean CPU fallback for headless tests / non-accelerated surfaces
		topCol := myui.RGBA(42, 48, 62, 0.76)
		botCol := myui.RGBA(24, 28, 38, 0.82)
		if mode < 0.5 && lightStage < 0.5 {
			topCol = myui.RGBA(40, 46, 60, 0.44)
			botCol = myui.RGBA(22, 26, 36, 0.36)
		}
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

// drawFloatingGlassPanel paints an alpha-aware refractive Liquid Glass surface for context menus,
// zoom popovers, command palette, and minimap frames.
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
	clarity := a.glassClarityFactor()
	var winActF, contrastF float32
	if a.winActive {
		winActF = 1.0
	}
	if st.Settings.IncreaseContrast {
		contrastF = 1.0
	}
	if p.Accelerated() {
		vals := a.nextPillValues()
		vals.
			Float(uPillRadius, radius).
			Float(uPillMode, mode).
			Float(uPillClarity, clarity).
			Float(uPillHover, 0).
			Float(uPillWinActive, winActF).
			Float(uPillAccent, 0).
			Float(uPillContrast, contrastF).
			Float(uPillRootVeil, a.activeRootVeil()).
			Float(uPillLightStage, a.lightStageFlag()).
			Float(uPillRailW, 0)
		stagePillGlassShader.Draw(p, r, shader.Options{
			BackdropBlur: clamp32F(8.5-clarity*5.5, 2.6, 8.5),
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
//   - Left Sidebar (0..railW): translucent refractive Liquid Glass for spatial depth & beauty
//   - Right Content (railW..W): luminance-clamped frosted dark velvet guaranteeing >=9:1 WCAG text legibility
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
	clarity := a.glassClarityFactor()
	var winActF, contrastF float32
	if a.winActive {
		winActF = 1.0
	}
	if st.Settings.IncreaseContrast {
		contrastF = 1.0
	}
	if p.Accelerated() {
		vals := a.nextPillValues()
		vals.
			Float(uPillRadius, radius).
			Float(uPillMode, mode).
			Float(uPillClarity, clarity).
			Float(uPillHover, 0).
			Float(uPillWinActive, winActF).
			Float(uPillAccent, 0).
			Float(uPillContrast, contrastF).
			Float(uPillRootVeil, a.activeRootVeil()).
			Float(uPillLightStage, a.lightStageFlag()).
			Float(uPillRailW, railW)
		stagePillGlassShader.Draw(p, r, shader.Options{
			BackdropBlur: clamp32F(11.0-clarity*5.5, 4.5, 11.0),
			Values:       vals,
		})
		return
	}

	p.Clip(r, radius, func() {
		railAlpha := clamp32F(0.76-clarity*0.20, 0.50, 0.80)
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
