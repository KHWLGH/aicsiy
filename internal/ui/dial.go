package ui

import (
	"fmt"
	"math"

	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

const dialDegToWheelDeg = 2.45

// dialFig2Shader renders the signature Blueprint Fig. 2 semicircular smoked Liquid Glass dial:
//   - One unified, open, deep smoked translucent Liquid Glass semicircle seamlessly flush with Bottom(0)
//   - Curved n=1.5 optical bezel refraction + subtle rotating radial prism sheen locked to WheelRad
//   - 1px top-lit ice-white/cyan specular rim arc + soft ice-cyan optical glow around the 12 o'clock needle
var dialFig2Shader = shader.MustCompile(`package main

var WheelRad float
var Active float
var OuterR float
var CenterY float

func Fragment(dst vec4, pos vec2) vec4 {
	rs := rectSize()
	cx := rs.x * 0.5
	botY := rs.y

	dx := pos.x - cx
	dy := pos.y - CenterY
	dist := length(vec2(dx, dy))

	// Seamless semicircular silhouette meeting y = botY (Bottom(0)) with zero bottom gap
	outerEdge := OuterR - dist
	cov := smoothstep(-0.85, 0.85, outerEdge) * step(pos.y, botY+0.5)

	// Polar angle from 12 o'clock & rigid rotating wheel angle
	sinT := clamp(dx/max(dist, 1.0), -1.0, 1.0)
	theta := asin(sinT)
	wheelTheta := theta - WheelRad

	// Directional overhead studio light along curved crown
	cylLight := pow(clamp(cos(theta*1.25), 0.0, 1.0), 1.35)

	// Curved n=1.5 optical glass bezel refraction along outer 26 DIPs
	nrm := vec2(dx, dy) / max(dist, 0.001)
	bezel := clamp(1.0-outerEdge/26.0, 0.0, 1.0)
	refractPos := pos - nrm*(bezel*bezel*14.0)
	bg := backdropSample(refractPos)

	// Deep smoked darkroom Liquid Glass tone + natural vibrancy
	luma := dot(bg.rgb, vec3(0.2126, 0.7152, 0.0722))
	vib := mix(vec3(luma), bg.rgb, 1.35)
	glassBase := mix(vec3(0.085, 0.098, 0.125), clamp(vib*0.48+vec3(0.06, 0.07, 0.095), vec3(0.0), vec3(1.0)), 0.62)

	// Subtle rotating radial glass prism sheen so turning the wheel feels tactile & alive
	radialSheen := (sin(wheelTheta*32.0)*0.5 + sin(wheelTheta*76.0)*0.5) * 0.015 * (0.4 + 0.6*cylLight)
	innerDepth := smoothstep(0.0, 62.0, outerEdge) * 0.035
	glassRGB := glassBase + vec3(0.84, 0.92, 1.0)*radialSheen - vec3(innerDepth)

	// Crisp 1px top-lit specular glass rim arc (brightest at 12 o'clock, tapering smoothly down flanks)
	outerRim := smoothstep(1.8, 0.0, abs(outerEdge-0.8)) * (0.24 + 0.60*cylLight)
	crownSheen := smoothstep(18.0, 0.0, outerEdge) * 0.085 * cylLight
	glassRGB = glassRGB + vec3(0.86, 0.94, 1.0)*(outerRim+crownSheen)

	// Signature Blueprint Fig. 2 soft ice-cyan ambient glow beneath the 12 o'clock index needle
	apexGlow := exp(-abs(dx)/46.0) * exp(-max(outerEdge, 0.0)/36.0)
	glassRGB = glassRGB + vec3(0.16, 0.60, 0.88)*(apexGlow*(0.16+0.24*Active))

	alpha := clamp(0.80+0.14*bezel+outerRim*0.20, 0.0, 0.96) * cov
	glassRGB = clamp(glassRGB, vec3(0.0), vec3(1.0))
	return vec4(glassRGB*alpha, alpha)
}
`)

var (
	uDialWheelRad = dialFig2Shader.Uniform("WheelRad")
	uDialActive   = dialFig2Shader.Uniform("Active")
	uDialOuterR   = dialFig2Shader.Uniform("OuterR")
	uDialCenterY  = dialFig2Shader.Uniform("CenterY")
)

// DialState tracks pointer scrubbing interaction on the Blueprint Fig. 2 semicircular Liquid Glass dial.
type DialState struct {
	dragging   bool
	startX     float32
	startAngle float64
	vals       *shader.Values
}

// responsiveDialMetrics computes proportional width, height, radius, and local center Y
// for the seamless bottom-connected Blueprint Fig. 2 semicircular Liquid Glass dial.
func responsiveDialMetrics(stageW float32) (dialW, dialH, outerR, localCY float32) {
	dialW = clamp32F(stageW*0.36, 320, 396)
	dialH = 82
	topPad := float32(6)
	a := (dialW - 8) * 0.5
	h := dialH - topPad
	outerR = (a*a + h*h) / (2 * h)
	localCY = topPad + outerR
	return
}

// buildStraightenDial renders the faithful Blueprint Fig. 2 seamless bottom-connected semicircular
// Liquid Glass straighten dial (-15° ~ +15°), with 12 o'clock circular pivot pin + glowing cyan needle.
func (a *AppUI) buildStraightenDial(c *myui.Context, stageW float32) {
	angle := a.Recipe.StraightenDeg
	if a.dial.vals == nil {
		a.dial.vals = dialFig2Shader.NewValues()
	}

	dialW, dialH, outerR, localCY := responsiveDialMetrics(stageW)

	dial := myui.Box(c.Key("straighten-dial")).
		Size(dialW, dialH).
		Cursor(myui.CursorResizeEW).
		Tooltip(a.tr().StraightenDialTip).
		Label("Straighten Dial")

	// Hit-test inside the seamless semicircular dome.
	dial.HitTest(func(x, y float32, r myui.Rect) bool {
		if a.dial.dragging {
			return true
		}
		cx := r.X + r.W*0.5
		cy := r.Y + localCY
		dist := float32(math.Hypot(float64(x-cx), float64(y-cy)))
		return dist <= outerR+4 && y >= r.Y && y <= r.Y+r.H
	})

	dial.HandleInput(func(ev myui.InputEvent) bool {
		switch ev.Kind {
		case myui.InputPointerDown:
			if ev.Button == 0 {
				if ev.Clicks >= 2 {
					a.Recipe.StraightenDeg = 0
					a.dial.dragging = false
					return true
				}
				a.dial.dragging = true
				a.dial.startX = ev.X
				a.dial.startAngle = a.Recipe.StraightenDeg
				return true
			}
		case myui.InputPointerMove:
			if a.dial.dragging {
				dx := float64(ev.X - a.dial.startX)
				radPerDeg := dialDegToWheelDeg * math.Pi / 180.0
				sens := 1.0 / (float64(max(outerR, 180)) * radPerDeg)
				raw := a.dial.startAngle - dx*sens
				a.Recipe.StraightenDeg = editor.SnapStraighten(raw)
				return true
			}
		case myui.InputPointerUp:
			if a.dial.dragging {
				a.dial.dragging = false
				return true
			}
		case myui.InputScroll:
			step := 0.5
			if ev.DY > 0 || ev.DX < 0 {
				step = -0.5
			}
			a.Recipe.StraightenDeg = editor.SnapStraighten(a.Recipe.StraightenDeg + step)
			return true
		}
		return false
	})

	dial.Draw(func(p *myui.Painter, r myui.Rect) {
		cx := r.X + r.W*0.5
		cy := r.Y + localCY
		botY := r.Y + r.H

		halfChord := (r.W - 8) * 0.5
		maxArcDeg := float32(math.Asin(math.Min(1.0, float64(halfChord/outerR))) * 180.0 / math.Pi)
		wheelRad := float32(-angle * dialDegToWheelDeg * math.Pi / 180.0)
		wheelDome := buildClosedDomePath(cx, cy, outerR, botY, -maxArcDeg, maxArcDeg)

		// 1. Unified Open Smoked Liquid Glass Semicircular Dome (GPU shader + clean CPU fallback)
		if p.Accelerated() {
			var active float32
			if math.Abs(angle) > 0.05 || a.dial.dragging {
				active = 1.0
			}
			a.dial.vals.
				Float(uDialWheelRad, wheelRad).
				Float(uDialActive, active).
				Float(uDialOuterR, outerR).
				Float(uDialCenterY, localCY)
			dialFig2Shader.Draw(p, r, shader.Options{
				BackdropBlur: 16,
				Values:       a.dial.vals,
			})
		} else {
			p.FillPath(wheelDome, myui.RGBA(22, 26, 34, 0.86))
			p.StrokePath(wheelDome, 1.2, myui.RGBA(255, 255, 255, 0.28))
		}

		// 2. Rotating Radial Vernier Ticks & Clean Blueprint Fig. 2 Scale Markings inside the Glass Dome
		p.ClipPath(wheelDome, func() {
			tickVisLimit := float64(maxArcDeg) - 1.5
			for tick := -22; tick <= 22; tick++ {
				visDeg := (float64(tick) - angle) * dialDegToWheelDeg
				if math.Abs(visDeg) > tickVisLimit {
					continue
				}
				rad := (visDeg - 90.0) * math.Pi / 180.0
				cosA := float32(math.Cos(rad))
				sinA := float32(math.Sin(rad))

				edgeFade := float32(math.Cos(math.Abs(visDeg) * math.Pi / 180.0 * 1.08))
				if edgeFade < 0.22 {
					edgeFade = 0.22
				}

				rOuter := outerR - 5.5
				tickLen := float32(7.0)
				tickW := float32(1.0)
				tickColor := myui.RGBA(236, 244, 255, 0.36*edgeFade)

				if tick == 0 {
					tickLen = 14.0
					tickW = 1.7
					tickColor = ColorAccentCyan
				} else if tick%5 == 0 {
					tickLen = 11.5
					tickW = 1.35
					tickColor = myui.RGBA(248, 250, 255, 0.84*edgeFade)
				}

				rInner := rOuter - tickLen
				x0, y0 := cx+rOuter*cosA, cy+rOuter*sinA
				x1, y1 := cx+rInner*cosA, cy+rInner*sinA
				if y1 > botY-2 {
					continue
				}
				tickPath := (&myui.Path{}).MoveTo(x0, y0).LineTo(x1, y1).Cap(myui.RoundCap)
				p.StrokePath(tickPath, tickW, tickColor)
			}

			// Clean open Blueprint Fig. 2 typography inside the smoked glass dome: (-15° · 0.0° · +15°)
			curText := fmt.Sprintf("%.1f°", angle)
			if angle > 0.05 {
				curText = fmt.Sprintf("+%.1f°", angle)
			}
			curColor := ColorTextPrimary
			if math.Abs(angle) > 0.05 {
				curColor = ColorAccentBright
			}
			curSpan := myui.Span{Text: curText, Size: 13.0, Weight: 600, Color: curColor, Font: "monospace"}
			cw, _ := p.MeasureText(0, curSpan)
			p.RichText(cx-cw*0.5, r.Y+r.H*0.52, 0, curSpan)

			// Flanking -15° and +15° tilted gently along the lower arc matching Blueprint Fig. 2
			sideR := outerR - 36.0
			for _, mark := range []struct {
				deg  float64
				text string
			}{{-15, "-15°"}, {15, "+15°"}} {
				visDeg := clampF64((mark.deg-angle)*0.95, -float64(maxArcDeg)+10, float64(maxArcDeg)-10)
				rad := (visDeg - 90.0) * math.Pi / 180.0
				lx := cx + sideR*float32(math.Cos(rad))
				ly := cy + sideR*float32(math.Sin(rad))
				if ly < botY-6 {
					sp := myui.Span{Text: mark.text, Size: 11.0, Weight: 500, Color: ColorTextSecondary, Font: "monospace"}
					tw, th := p.MeasureText(0, sp)
					p.Transform(myui.Rotation(float32(visDeg*0.55)), lx, ly, func() {
						p.RichText(lx-tw*0.5, ly-th*0.5, 0, sp)
					})
				}
			}

			// Low-profile metallic bottom-center anchor mark seamlessly flush with Bottom(0)
			p.Fill(myui.Rect{X: cx - 15, Y: botY - 2.5, W: 30, H: 2.5}, myui.RGBA(255, 255, 255, 0.22), 1.2)
		})

		// 3. Signature Blueprint Fig. 2 12 o'clock Mechanical Pivot Pin & Vertical Glowing Cyan Index Needle
		apexY := cy - outerR
		needleCol := ColorAccentCyan
		if math.Abs(angle) <= 0.05 && !a.dial.dragging {
			needleCol = myui.Hex("#BAE6FD")
		}
		needle := (&myui.Path{}).MoveTo(cx, apexY+3.0).LineTo(cx, apexY+20.0).Cap(myui.RoundCap)
		p.StrokePath(needle, 2.0, needleCol)

		// Crisp circular pivot pin cap sitting right on the 12 o'clock glass crown
		p.Fill(myui.Rect{X: cx - 4.0, Y: apexY - 4.0, W: 8.0, H: 8.0}, myui.Hex("#141820"), 4.0)
		p.Stroke(myui.Rect{X: cx - 4.0, Y: apexY - 4.0, W: 8.0, H: 8.0}, needleCol, 4.0, 1.6)
	})
}

func buildClosedDomePath(cx, cy, radius, bottomY, startDeg, endDeg float32) *myui.Path {
	p := &myui.Path{}
	steps := 64
	for i := 0; i <= steps; i++ {
		t := float32(i) / float32(steps)
		deg := startDeg + (endDeg-startDeg)*t
		rad := (float64(deg) - 90.0) * math.Pi / 180.0
		x := cx + radius*float32(math.Cos(rad))
		y := min(cy+radius*float32(math.Sin(rad)), bottomY)
		if i == 0 {
			p.MoveTo(x, bottomY)
			p.LineTo(x, y)
		} else {
			p.LineTo(x, y)
		}
	}
	radEnd := (float64(endDeg) - 90.0) * math.Pi / 180.0
	p.LineTo(cx+radius*float32(math.Cos(radEnd)), bottomY)
	p.Close()
	return p
}
