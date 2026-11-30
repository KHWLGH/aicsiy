package ui

import (
	"fmt"
	"math"
	"time"

	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

const (
	dialDegToWheelDeg = 4.2
	dialHubRadius     = float32(44.0)
)

// dialFig2Shader renders a true circular CNC-machined optical glass mechanical straighten wheel:
//   - Outer curved n=1.52 optical glass bezel with rotating radial CNC micro-knurling locked to WheelRad
//   - Translucent smoked Liquid Glass vernier scale track framed by concentric machined grooves
//   - Stationary recessed inner glass hub separating the live digital readout from rotating numerals
//   - Top-lit 12 o'clock specular rim highlight + ice-cyan optical glow beneath the vernier needle
var dialFig2Shader = shader.MustCompile(`package main

var WheelRad float
var Active float
var OuterR float
var CenterY float
var HubR float

func Fragment(dst vec4, pos vec2) vec4 {
	rs := rectSize()
	cx := rs.x * 0.5
	botY := rs.y

	dx := pos.x - cx
	dy := pos.y - CenterY
	dist := length(vec2(dx, dy))

	// Seamless true circular wheel rising from Bottom(0)
	outerEdge := OuterR - dist
	cov := smoothstep(-0.85, 0.85, outerEdge) * step(pos.y, botY+0.5)

	// Exact polar angle from 12 o'clock (-pi/2..+pi/2) & rotating wheel angle
	theta := atan2(dx, max(-dy, 0.001))
	wheelTheta := theta - WheelRad

	// Overhead directional studio light along the circular crown
	cylLight := pow(clamp(cos(theta*0.92), 0.0, 1.0), 1.35)

	// Curved n=1.52 optical glass lens refraction along outer 24 DIPs
	nrm := vec2(dx, dy) / max(dist, 0.001)
	bezelCurve := clamp(1.0-outerEdge/24.0, 0.0, 1.0)
	refractPos := pos - nrm*(bezelCurve*bezelCurve*16.0)
	bg := backdropSample(refractPos)

	// Deep smoked darkroom Liquid Glass tone + optical vibrancy
	luma := dot(bg.rgb, vec3(0.2126, 0.7152, 0.0722))
	vib := mix(vec3(luma), bg.rgb, 1.38)
	glassBase := mix(vec3(0.078, 0.090, 0.118), clamp(vib*0.46+vec3(0.055, 0.068, 0.092), vec3(0.0), vec3(1.0)), 0.58)

	// 1. Outer CNC knurled glass bezel (outer 7.5 DIPs) with rotating micro-flutes
	inBezel := smoothstep(8.2, 6.6, outerEdge)
	knurl := sin(wheelTheta*96.0)*0.5 + sin(wheelTheta*192.0)*0.18
	knurlShade := knurl * 0.075 * (0.35 + 0.65*cylLight) * inBezel
	bezelLift := inBezel * (0.04 + 0.05*cylLight)

	// 2. Subtle rotating glass prism sheen across the vernier scale ring
	inTrack := smoothstep(6.5, 8.5, outerEdge) * smoothstep(HubR-1.0, HubR+2.0, dist)
	radialSheen := (sin(wheelTheta*28.0)*0.5 + sin(wheelTheta*64.0)*0.5) * 0.016 * (0.4 + 0.6*cylLight) * inTrack

	// 3. Concentric machined ring grooves (between knurled bezel / tick ring / numeral band)
	grooveBezel := smoothstep(1.3, 0.0, abs(outerEdge-7.5))
	grooveTrack := smoothstep(1.2, 0.0, abs(outerEdge-38.0))

	// 4. Stationary recessed central smoked glass hub for crisp angle readout
	inHub := smoothstep(HubR+1.0, HubR-1.0, dist)
	hubRim := smoothstep(1.5, 0.0, abs(dist-HubR)) * (0.20 + 0.34*cylLight)

	glassRGB := glassBase + vec3(0.86, 0.94, 1.0)*(bezelLift+knurlShade+radialSheen)
	glassRGB = glassRGB - vec3(0.045)*(grooveBezel*0.85+grooveTrack*0.55)
	glassRGB = mix(glassRGB, glassBase*0.64+vec3(0.02, 0.025, 0.038), inHub*0.72)
	glassRGB = glassRGB + vec3(0.85, 0.93, 1.0)*hubRim

	// 5. Crisp 1.2px top-lit specular glass crown rim arc
	outerRim := smoothstep(1.7, 0.0, abs(outerEdge-0.8)) * (0.28 + 0.66*cylLight)
	crownSheen := smoothstep(16.0, 0.0, outerEdge) * 0.08 * cylLight
	glassRGB = glassRGB + vec3(0.88, 0.95, 1.0)*(outerRim+crownSheen)

	// 6. Luminous ice-cyan optical glow beneath the 12 o'clock vernier index needle
	apexGlow := exp(-abs(dx)/34.0) * exp(-max(outerEdge, 0.0)/32.0)
	glassRGB = glassRGB + vec3(0.16, 0.62, 0.92)*(apexGlow*(0.16+0.28*Active))

	alpha := clamp(0.82+0.12*bezelCurve+inHub*0.09+outerRim*0.18, 0.0, 0.97) * cov
	glassRGB = clamp(glassRGB, vec3(0.0), vec3(1.0))
	return vec4(glassRGB*alpha, alpha)
}
`)

var (
	uDialWheelRad = dialFig2Shader.Uniform("WheelRad")
	uDialActive   = dialFig2Shader.Uniform("Active")
	uDialOuterR   = dialFig2Shader.Uniform("OuterR")
	uDialCenterY  = dialFig2Shader.Uniform("CenterY")
	uDialHubR     = dialFig2Shader.Uniform("HubR")
)

// DialState tracks pointer scrubbing interaction on the circular glass mechanical dial.
type DialState struct {
	dragging   bool
	startX     float32
	startAngle float64
	vals       *shader.Values
}

// responsiveDialMetrics computes true circular geometry for the bottom-mounted
// glass mechanical straighten wheel (center just 4 DIP below Bottom(0), exposing ~172° of a circle).
func responsiveDialMetrics(stageW float32) (dialW, dialH, outerR, localCY float32) {
	outerR = clamp32F(stageW*0.105, 98, 112)
	dialW = outerR*2 + 12
	dialH = outerR + 6
	localCY = dialH + 4
	return
}

// buildStraightenDial renders the circular optical-glass CNC mechanical straighten wheel (-15° ~ +15°),
// with rigidly locked radial vernier ticks + tangential scale numerals and a stationary inner digital hub.
func (a *AppUI) buildStraightenDial(c *myui.Context, stageW float32) {
	targetAngle := a.Recipe.StraightenDeg
	if a.dial.vals == nil {
		a.dial.vals = dialFig2Shader.NewValues()
	}

	dialW, dialH, outerR, localCY := responsiveDialMetrics(stageW)

	dial := myui.Box(c.Key("straighten-dial")).
		Size(dialW, dialH).
		Cursor(myui.CursorResizeEW).
		Tooltip(a.tr().StraightenDialTip).
		Label("Straighten Dial")

	// Smoothly animate visual wheel angle only on discrete actions (e.g. double-click reset / wheel step);
	// keep active pointer dragging 1:1 instantaneous with zero lag!
	visAngle := targetAngle
	animDur := 130 * time.Millisecond
	if a.dial.dragging {
		animDur = 0
	}
	visAngle = float64(dial.Animate("dial-angle", float32(targetAngle), animDur))
	if a.dial.dragging {
		visAngle = targetAngle
	}

	// Hit-test inside the circular wheel dome.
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
				sens := 1.0 / (float64(max(outerR, 96)) * radPerDeg)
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

		dyBot := max(cy-botY, 0)
		halfChord := float32(math.Sqrt(math.Max(0, float64(outerR*outerR-dyBot*dyBot))))
		maxArcDeg := float32(math.Asin(math.Min(1.0, float64(halfChord/max(outerR, 1)))) * 180.0 / math.Pi)
		wheelRad := float32(-visAngle * dialDegToWheelDeg * math.Pi / 180.0)
		wheelDome := buildClosedDomePath(cx, cy, outerR, botY, -maxArcDeg, maxArcDeg)

		// 1. Circular CNC Optical Glass Mechanical Wheel (GPU shader + clean CPU fallback)
		if p.Accelerated() {
			var active float32
			if math.Abs(targetAngle) > 0.05 || a.dial.dragging {
				active = 1.0
			}
			a.dial.vals.
				Float(uDialWheelRad, wheelRad).
				Float(uDialActive, active).
				Float(uDialOuterR, outerR).
				Float(uDialCenterY, localCY).
				Float(uDialHubR, dialHubRadius)
			dialFig2Shader.Draw(p, r, shader.Options{
				BackdropBlur: 20,
				Values:       a.dial.vals,
			})
		} else {
			p.FillPath(wheelDome, myui.RGBA(20, 24, 32, 0.88))
			p.StrokePath(wheelDome, 1.3, myui.RGBA(255, 255, 255, 0.28))
			hubDome := buildClosedDomePath(cx, cy, dialHubRadius, botY, -86, 86)
			p.FillPath(hubDome, myui.RGBA(14, 17, 23, 0.92))
			p.StrokePath(hubDome, 1.0, myui.RGBA(255, 255, 255, 0.18))
		}

		// 2. Rigidly Coupled Radial Vernier Ticks, Tangential Scale Numerals & Stationary Hub Readout
		p.ClipPath(wheelDome, func() {
			tickVisLimit := float64(maxArcDeg) - 2.0
			for tick := -20; tick <= 20; tick++ {
				visDeg := (float64(tick) - visAngle) * dialDegToWheelDeg
				if math.Abs(visDeg) > tickVisLimit {
					continue
				}
				rad := (visDeg - 90.0) * math.Pi / 180.0
				cosA := float32(math.Cos(rad))
				sinA := float32(math.Sin(rad))

				edgeFade := float32(math.Cos(math.Abs(visDeg) * math.Pi / 180.0 * 0.95))
				if edgeFade < 0.18 {
					edgeFade = 0.18
				}

				rOuter := outerR - 8.5
				tickLen := float32(6.5)
				tickW := float32(1.0)
				tickColor := myui.RGBA(236, 244, 255, 0.38*edgeFade)

				switch {
				case tick == 0:
					rOuter = outerR - 7.5
					tickLen = 13.5
					tickW = 1.85
					tickColor = ColorAccentCyan
				case tick < -15 || tick > 15:
					tickLen = 5.0
					tickW = 0.9
					tickColor = myui.RGBA(220, 232, 248, 0.16*edgeFade)
				case tick%5 == 0:
					rOuter = outerR - 8.0
					tickLen = 11.5
					tickW = 1.45
					tickColor = myui.RGBA(248, 250, 255, 0.88*edgeFade)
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

			// Locked tangential scale numerals (-15, -10, -5, +5, +10, +15) rotating at EXACT dialDegToWheelDeg!
			// Placed cleanly in the ring between major tick tips (outerR-19.5) and the stationary hub (dialHubRadius=44).
			labelR := outerR - 29.0
			for _, mark := range []struct {
				deg  int
				text string
			}{
				{-15, "-15"}, {-10, "-10"}, {-5, "-5"},
				{5, "+5"}, {10, "+10"}, {15, "+15"},
			} {
				visDeg := (float64(mark.deg) - visAngle) * dialDegToWheelDeg
				if math.Abs(visDeg) > 74.0 {
					continue
				}
				rad := (visDeg - 90.0) * math.Pi / 180.0
				lx := cx + labelR*float32(math.Cos(rad))
				ly := cy + labelR*float32(math.Sin(rad))
				if ly > botY-8 {
					continue
				}
				fade := float32(math.Cos(math.Abs(visDeg) * math.Pi / 180.0 * 1.05))
				if fade < 0.20 {
					fade = 0.20
				}
				sp := myui.Span{
					Text:     mark.text,
					Size:     9.5,
					Weight:   600,
					Color:    myui.RGBA(215, 226, 240, 0.86*fade),
					Font:     "monospace",
					Features: "tnum",
					Lang:     "en",
				}
				tw, th := p.MeasureText(0, sp)
				p.Transform(myui.Rotation(float32(visDeg)), lx, ly, func() {
					p.RichText(lx-tw*0.5, ly-th*0.5, 0, sp)
				})
			}

			// Stationary central hub live digital readout (Lang: "en" prevents fullwidth CJK '°' misalignment!)
			curText := fmt.Sprintf("%.1f°", targetAngle)
			if targetAngle > 0.05 {
				curText = fmt.Sprintf("+%.1f°", targetAngle)
			}
			curColor := ColorTextPrimary
			if math.Abs(targetAngle) > 0.05 {
				curColor = ColorAccentBright
			}
			curSpan := myui.Span{
				Text:     curText,
				Size:     13.0,
				Weight:   700,
				Color:    curColor,
				Font:     "monospace",
				Features: "tnum",
				Lang:     "en",
			}
			cw, ch := p.MeasureText(0, curSpan)
			p.RichText(cx-cw*0.5, botY-19.0-ch*0.5, 0, curSpan)

			// Low-profile metallic bottom-center anchor mark seamlessly flush with Bottom(0)
			p.Fill(myui.Rect{X: cx - 14, Y: botY - 2.5, W: 28, H: 2.5}, myui.RGBA(255, 255, 255, 0.24), 1.2)
		})

		// 3. Fixed 12 o'clock Anodized Mechanical Jewel Pivot & Precision Glowing Vernier Needle
		apexY := cy - outerR
		needleCol := ColorAccentCyan
		if math.Abs(targetAngle) <= 0.05 && !a.dial.dragging {
			needleCol = myui.Hex("#BAE6FD")
		}
		needle := (&myui.Path{}).MoveTo(cx, apexY+3.5).LineTo(cx, apexY+20.5).Cap(myui.RoundCap)
		p.StrokePath(needle, 2.0, needleCol)

		// Crisp circular mechanical pivot cap on the 12 o'clock glass crown
		p.Fill(myui.Rect{X: cx - 4.2, Y: apexY - 4.2, W: 8.4, H: 8.4}, myui.Hex("#141820"), 4.2)
		p.Stroke(myui.Rect{X: cx - 4.2, Y: apexY - 4.2, W: 8.4, H: 8.4}, needleCol, 4.2, 1.6)
	})
}

func buildClosedDomePath(cx, cy, radius, bottomY, startDeg, endDeg float32) *myui.Path {
	p := &myui.Path{}
	steps := 72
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
