package ui

import (
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// stagePillGlassShader renders a physically inspired 3D Liquid Glass rounded capsule or circular button
// with premultiplied translucent alpha (alpha < 1.0 over OS Dark Acrylic so real desktop blur shines right
// through!), curved SDF optical meniscus refraction, overhead studio dome sheen, bottom caustic bounce,
// and a crisp top-lit specular fresnel rim.
var stagePillGlassShader = shader.MustCompile(`package main

var Radius float
var Mode float
var Clarity float
var Hover float
var WinActive float
var Accent float
var Contrast float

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

	// Curved optical meniscus along the perimeter (n=1.52 Liquid Glass wall)
	bezelW := min(9.5, min(rs.x, rs.y)*0.42)
	bezelCurve := clamp(1.0-inDist/max(bezelW, 1.0), 0.0, 1.0)
	refractPos := pos - grad*(bezelCurve*bezelCurve*12.0)
	bg := backdropSample(refractPos)

	// Overhead studio directional light + subtle bottom caustic bounce
	rimDot := clamp(dot(grad, vec2(-0.249, -0.968)), 0.0, 1.0)
	bounceDot := clamp(dot(grad, vec2(0.200, 0.980)), 0.0, 1.0)
	activeMod := 0.72 + 0.28*WinActive

	domeSheen := pow(clamp(1.0-pos.y/max(rs.y, 1.0), 0.0, 1.0), 1.45) * (0.068 + 0.025*Hover) * activeMod
	meniscus := pow(bezelCurve, 1.85) * (0.065 + 0.145*rimDot + 0.055*bounceDot + 0.03*Hover) * activeMod
	rim := smoothstep(1.35+0.55*Contrast, 0.0, abs(inDist-0.65)) * (0.17 + 0.24*Contrast + 0.42*rimDot + 0.13*bounceDot + 0.12*Hover) * activeMod

	// Base optical glass color & alpha across backdrop regimes (strictly alpha-aware!):
	//   Mode < 0.5: OS Dark Acrylic pill (!roaming)  -> translucent alpha so desktop Acrylic blurs through
	//   Mode < 1.5: Opaque Darkroom pill (!roaming)  -> sculpted frosted crystal slate
	//   Mode < 2.5: Roaming pill over photo          -> per-pixel bg.a blend (photo refraction <-> translucent Acrylic)
	//   Mode < 3.5: Floating menu/popover on Acrylic -> per-pixel bg.a blend (frosted photo <-> translucent Acrylic, ZERO black!)
	//   Mode >=3.5: Floating menu/popover on Darkroom-> per-pixel bg.a blend over opaque darkroom slate
	photoCov := smoothstep(0.05, 0.85, bg.a)
	photoRGB := bg.rgb / max(bg.a, 0.001)

	var glassRGB vec3
	var alpha float
	if Mode < 0.5 {
		baseRGB := vec3(0.145, 0.168, 0.220) + vec3(0.032)*Hover
		glassRGB = baseRGB + vec3(0.90, 0.95, 1.0)*(domeSheen+meniscus)
		baseAlpha := mix(0.42, 0.26, Clarity) + 0.07*Hover
		alpha = clamp(baseAlpha+meniscus*0.48+rim*0.56, 0.0, 0.94)
	} else if Mode < 1.5 {
		luma := dot(photoRGB, vec3(0.2126, 0.7152, 0.0722))
		lifted := mix(photoRGB, vec3(luma), 0.20) + vec3(0.072, 0.084, 0.112) + vec3(0.030)*Hover
		glassRGB = lifted + vec3(0.90, 0.95, 1.0)*(domeSheen+meniscus)
		baseAlpha := mix(0.88, 0.76, Clarity) + 0.05*Hover
		alpha = clamp(baseAlpha+rim*0.20, 0.0, 0.98)
	} else if Mode < 2.5 {
		luma := dot(photoRGB, vec3(0.2126, 0.7152, 0.0722))
		vib := mix(vec3(luma), photoRGB, 1.35)
		smoked := mix(vec3(0.085, 0.100, 0.135), clamp(vib*0.62+vec3(0.055, 0.068, 0.095), vec3(0.0), vec3(1.0)), mix(0.56, 0.78, Clarity))
		roamRGB := smoked + vec3(0.030)*Hover + vec3(0.92, 0.96, 1.0)*(domeSheen+meniscus)
		roamAlpha := clamp(mix(0.82, 0.68, Clarity)+0.05*Hover+rim*0.24, 0.0, 0.97)

		acrRGB := vec3(0.145, 0.168, 0.220) + vec3(0.032)*Hover + vec3(0.90, 0.95, 1.0)*(domeSheen+meniscus)
		acrAlpha := clamp(mix(0.44, 0.28, Clarity)+0.07*Hover+meniscus*0.48+rim*0.56, 0.0, 0.94)

		glassRGB = mix(acrRGB, roamRGB, photoCov)
		alpha = mix(acrAlpha, roamAlpha, photoCov)
	} else if Mode < 3.5 {
		// Floating menus, popovers & minimap frame over OS Dark Acrylic:
		// seamless per-pixel transition where panel straddles photo (bg.a=1) & OS Acrylic (bg.a~0)
		luma := dot(photoRGB, vec3(0.2126, 0.7152, 0.0722))
		vib := mix(vec3(luma), photoRGB, 1.18)
		smoked := mix(vec3(0.095, 0.108, 0.142), clamp(vib*0.52+vec3(0.055, 0.064, 0.088), vec3(0.0), vec3(1.0)), mix(0.42, 0.62, Clarity))
		overPhotoRGB := smoked + vec3(0.92, 0.96, 1.0)*(domeSheen*0.72+meniscus*0.55)
		overPhotoA := clamp(mix(0.88, 0.76, Clarity)+rim*0.18, 0.0, 0.96)

		overAcrRGB := vec3(0.125, 0.142, 0.184) + vec3(0.90, 0.95, 1.0)*(domeSheen*0.80+meniscus*0.65)
		overAcrA := clamp(mix(0.76, 0.60, Clarity)+meniscus*0.22+rim*0.36, 0.0, 0.92)

		glassRGB = mix(overAcrRGB, overPhotoRGB, photoCov)
		alpha = mix(overAcrA, overPhotoA, photoCov)
	} else if Mode < 4.5 {
		luma := dot(photoRGB, vec3(0.2126, 0.7152, 0.0722))
		vib := mix(vec3(luma), photoRGB, 1.15)
		smoked := mix(vec3(0.105, 0.118, 0.152), clamp(vib*0.50+vec3(0.060, 0.068, 0.092), vec3(0.0), vec3(1.0)), mix(0.38, 0.56, Clarity))
		glassRGB = smoked + vec3(0.92, 0.96, 1.0)*(domeSheen*0.68+meniscus*0.50)
		alpha = clamp(mix(0.92, 0.84, Clarity)+rim*0.16, 0.0, 0.98)
	} else {
		// Translucent modal Liquid Glass sheet rendered over an already-dimmed window scrim:
		// keeps blurred image/desktop Acrylic gently visible behind crisp controls without heavy opacity.
		luma := dot(photoRGB, vec3(0.2126, 0.7152, 0.0722))
		vib := mix(vec3(luma), photoRGB, 1.12)
		smoked := mix(vec3(0.085, 0.098, 0.128), clamp(vib*0.54+vec3(0.050, 0.058, 0.080), vec3(0.0), vec3(1.0)), mix(0.42, 0.65, Clarity))
		overPhotoRGB := smoked + vec3(0.92, 0.96, 1.0)*(domeSheen*0.62+meniscus*0.48)
		overPhotoA := clamp(mix(0.68, 0.42, Clarity)+rim*0.16, 0.0, 0.84)

		overAcrRGB := vec3(0.115, 0.132, 0.172) + vec3(0.90, 0.95, 1.0)*(domeSheen*0.70+meniscus*0.56)
		overAcrA := clamp(mix(0.54, 0.28, Clarity)+meniscus*0.18+rim*0.28, 0.0, 0.78)

		glassRGB = mix(overAcrRGB, overPhotoRGB, photoCov)
		alpha = mix(overAcrA, overPhotoA, photoCov)
	}

	rimCol := mix(vec3(0.92, 0.96, 1.0), vec3(0.32, 0.78, 0.99), Accent)
	glassRGB = glassRGB + rimCol*(rim*(1.0+0.35*Accent))
	if Accent > 0.5 {
		glassRGB = glassRGB + vec3(0.06, 0.24, 0.36)*(0.22+0.25*bezelCurve)
	}
	glassRGB = clamp(glassRGB, vec3(0.0), vec3(1.0))
	finalA := alpha * cov
	return vec4(glassRGB*finalA, finalA)
}
`)

var (
	uPillRadius    = stagePillGlassShader.Uniform("Radius")
	uPillMode      = stagePillGlassShader.Uniform("Mode")
	uPillClarity   = stagePillGlassShader.Uniform("Clarity")
	uPillHover     = stagePillGlassShader.Uniform("Hover")
	uPillWinActive = stagePillGlassShader.Uniform("WinActive")
	uPillAccent    = stagePillGlassShader.Uniform("Accent")
	uPillContrast  = stagePillGlassShader.Uniform("Contrast")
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

// styleStagePill applies aicsiy's true translucent 3D Liquid Glass capsule/button renderer:
//   - ReduceTransparency: clean Apple Accessibility solid darkroom capsule with crisp border
//   - Over OS Dark Acrylic (!roaming): translucent alpha so real desktop blur breathes through with 3D meniscus rim
//   - Over Opaque Darkroom (!roaming): luminous sculpted frosted crystal glass (zero flat dark slab!)
//   - Over Photo (roaming): curved optical lens refraction + crisp smoked legibility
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
	blur := float32(18)
	if roaming {
		blur = 22
	}

	elem.Draw(func(p *myui.Painter, r myui.Rect) {
		if p.Accelerated() {
			vals.
				Float(uPillRadius, radius).
				Float(uPillMode, mode).
				Float(uPillClarity, clarity).
				Float(uPillHover, hoverF).
				Float(uPillWinActive, winActF).
				Float(uPillAccent, accentF).
				Float(uPillContrast, contrastF)
			stagePillGlassShader.Draw(p, r, shader.Options{
				BackdropBlur: blur,
				Values:       vals,
			})
			return
		}

		// Clean CPU fallback for headless tests / non-accelerated surfaces
		topCol := myui.RGBA(42, 48, 62, 0.72)
		botCol := myui.RGBA(24, 28, 38, 0.78)
		if mode < 0.5 {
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

// drawFloatingGlassPanel paints an alpha-aware Liquid Glass surface for context menus,
// zoom popovers, command palette, and minimap frames: seamlessly blends refracted photo glass
// over opaque image regions (bg.a=1) with translucent Acrylic-compatible glass over transparent
// OS Dark Acrylic regions (bg.a~0), eliminating black bands & black refracted borders!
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
			Float(uPillContrast, contrastF)
		stagePillGlassShader.Draw(p, r, shader.Options{
			BackdropBlur: 24,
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

// drawSettingsGlassPanel renders the translucent Liquid Glass surface for the Settings sheet
// over an already-dimmed modal scrim, letting blurred imagery / OS Dark Acrylic breathe through
// cleanly while preserving high legibility for controls (and solid fallback on ReduceTransparency).
func (a *AppUI) drawSettingsGlassPanel(p *myui.Painter, r myui.Rect, radius float32) {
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
			Float(uPillMode, 5.0).
			Float(uPillClarity, clarity).
			Float(uPillHover, 0).
			Float(uPillWinActive, winActF).
			Float(uPillAccent, 0).
			Float(uPillContrast, contrastF)
		stagePillGlassShader.Draw(p, r, shader.Options{
			BackdropBlur: 26,
			Values:       vals,
		})
		return
	}

	aTop := clamp32F(0.64-clarity*0.24, 0.36, 0.70)
	aBot := clamp32F(0.68-clarity*0.24, 0.40, 0.74)
	if a.hasOSAcrylic {
		aTop -= 0.08
		aBot -= 0.08
	}
	topCol := myui.RGBA(28, 32, 42, aTop)
	botCol := myui.RGBA(18, 21, 30, aBot)
	p.FillGradient(r, myui.LinearGradient{Angle: 180, From: topCol, To: botCol}, radius)
	rim := myui.RGBA(255, 255, 255, 0.16)
	if st.Settings.IncreaseContrast {
		rim = myui.RGBA(255, 255, 255, 0.36)
	}
	p.Stroke(r, rim, radius, 1)
}
