package ui

import (
	"aicsiy/internal/app"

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
	rim := smoothstep(1.35, 0.0, abs(inDist-0.65)) * (0.17 + 0.42*rimDot + 0.13*bounceDot + 0.12*Hover) * activeMod

	// Base optical glass color & alpha across 3 backdrop regimes:
	//   Mode < 0.5: OS Dark Acrylic (!roaming) -> translucent alpha (< 1.0) so desktop Acrylic blurs through!
	//   Mode < 1.5: Opaque Darkroom (!roaming) -> luminous sculpted frosted crystal slate over flat stage
	//   Mode >= 1.5: Roaming over photo        -> vibrant refracted optical lens with crisp smoked contrast
	var glassRGB vec3
	var alpha float
	if Mode < 0.5 {
		baseRGB := vec3(0.145, 0.168, 0.220) + vec3(0.032)*Hover
		glassRGB = baseRGB + vec3(0.90, 0.95, 1.0)*(domeSheen+meniscus)
		baseAlpha := mix(0.42, 0.26, Clarity) + 0.07*Hover
		alpha = clamp(baseAlpha+meniscus*0.48+rim*0.56, 0.0, 0.94)
	} else if Mode < 1.5 {
		luma := dot(bg.rgb, vec3(0.2126, 0.7152, 0.0722))
		lifted := mix(bg.rgb, vec3(luma), 0.20) + vec3(0.072, 0.084, 0.112) + vec3(0.030)*Hover
		glassRGB = lifted + vec3(0.90, 0.95, 1.0)*(domeSheen+meniscus)
		baseAlpha := mix(0.88, 0.76, Clarity) + 0.05*Hover
		alpha = clamp(baseAlpha+rim*0.20, 0.0, 0.98)
	} else {
		luma := dot(bg.rgb, vec3(0.2126, 0.7152, 0.0722))
		vib := mix(vec3(luma), bg.rgb, 1.35)
		smoked := mix(vec3(0.085, 0.100, 0.135), clamp(vib*0.62+vec3(0.055, 0.068, 0.095), vec3(0.0), vec3(1.0)), mix(0.56, 0.78, Clarity))
		glassRGB = smoked + vec3(0.030)*Hover + vec3(0.92, 0.96, 1.0)*(domeSheen+meniscus)
		baseAlpha := mix(0.82, 0.68, Clarity) + 0.05*Hover
		alpha = clamp(baseAlpha+rim*0.24, 0.0, 0.97)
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
)

func (a *AppUI) nextPillValues() *shader.Values {
	if a.pillValsIdx >= len(a.pillValsPool) {
		a.pillValsPool = append(a.pillValsPool, stagePillGlassShader.NewValues())
	}
	v := a.pillValsPool[a.pillValsIdx]
	a.pillValsIdx++
	return v
}

func (a *AppUI) glassClarityFactor() float32 {
	switch a.State.Settings.GlassPreset {
	case app.GlassVivid:
		return 0.50
	case app.GlassCrystal:
		return 0.85
	default:
		return 0.18
	}
}

// styleStagePill applies aicsiy's true translucent 3D Liquid Glass capsule/button renderer:
//   - Over OS Dark Acrylic (!roaming): translucent alpha so real desktop blur breathes through with 3D meniscus rim
//   - Over Opaque Darkroom (!roaming): luminous sculpted frosted crystal glass (zero flat dark slab!)
//   - Over Photo (roaming): curved optical lens refraction + crisp smoked legibility
func (a *AppUI) styleStagePill(elem myui.Element, radius float32, roaming, hovered, accent bool) myui.Element {
	elem.Radius(radius)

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
	var hoverF, winActF, accentF float32
	if hovered {
		hoverF = 1.0
	}
	if a.winActive {
		winActF = 1.0
	}
	if accent {
		accentF = 1.0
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
				Float(uPillAccent, accentF)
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
		if accent {
			rimCol = ColorAccentBorder
		} else if hovered {
			rimCol = myui.RGBA(255, 255, 255, 0.34)
		}
		p.Stroke(r, rimCol, radius, 1)
	})
	return elem
}
