package ui

import (
	"fmt"
	"math"

	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

const dialDegToWheelDeg = 2.55

// dialMechShader renders a flush bottom-mounted CNC-machined mechanical camera dial:
//   - Outer micro-serrated knurled metal grip ring (180 teeth) that physically rotates with WheelRad
//   - Recessed dark-anodized vernier scale track + brushed titanium/gunmetal cylindrical rotor
//   - Rotating radial flutes & lathe rings under stationary overhead studio cylindrical lighting
//   - Hard-connected bottom housing skirt bolted flush to y = rectSize().y (Bottom(0))
var dialMechShader = shader.MustCompile(`package main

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

	// Polar angle from 12 o'clock (0 at top dead center, negative left, positive right)
	sinT := clamp(dx/max(dist, 1.0), -1.0, 1.0)
	theta := asin(sinT)

	// Angle in the rigid rotating wheel's own coordinate frame!
	wheelTheta := theta - WheelRad

	// 180-tooth CNC knurled outer rim serrations (rotates 1:1 with the wheel!)
	toothWave := sin(wheelTheta * 180.0)
	toothCrest := smoothstep(-0.35, 0.65, toothWave)
	rKnurlOuter := OuterR - 0.85 + 0.85*toothCrest

	// Wheel drum coverage (clipped cleanly at bottom edge y <= botY)
	drumEdge := rKnurlOuter - dist
	drumCov := smoothstep(-0.85, 0.85, drumEdge) * step(pos.y, botY+0.5)

	// Hard-connected bottom chassis collar (y in [botY-7 .. botY], full width with 5px top shoulder chamfer)
	collarH := 7.0
	collarTop := botY - collarH
	qx := abs(pos.x-cx) - (rs.x*0.5 - 5.0)
	qy := (collarTop + 5.0) - pos.y
	dCollarTop := min(max(qx, -qy), 0.0) + length(max(vec2(qx, -qy), vec2(0.0))) - 5.0
	collarCov := smoothstep(0.8, -0.8, dCollarTop) * smoothstep(-0.5, 0.5, pos.y-collarTop)

	// Cylindrical 3D studio lighting across the curved drum (bright crown at 12 o'clock, shadowed flanks)
	cylLight := pow(clamp(cos(theta*1.32), 0.0, 1.0), 1.35)

	// Zone 1: Outer CNC Knurled Metal Grip Ring (dist in [OuterR-7.2 .. rKnurlOuter])
	knurlBand := smoothstep(OuterR-7.8, OuterR-6.6, dist)
	toothSlope := cos(wheelTheta * 180.0)
	knurlLit := 0.20 + 0.34*cylLight + 0.22*toothCrest + 0.12*toothSlope
	knurlRGB := vec3(0.92, 0.95, 1.0) * knurlLit
	// Subtle ice-cyan anodized highlight on knurl crown when active
	knurlRGB = mix(knurlRGB, knurlRGB+vec3(0.06, 0.22, 0.34)*cylLight, Active*0.55)

	// Zone 2: Recessed Precision Anodized Scale Track (dist in [OuterR-27.5 .. OuterR-7.2])
	scaleInner := OuterR - 27.5
	inScaleTrack := smoothstep(scaleInner-0.8, scaleInner+0.8, dist) * (1.0 - knurlBand)
	latheFine := sin(dist*3.2) * 0.008
	trackRGB := vec3(0.082, 0.088, 0.106) + vec3(0.045, 0.050, 0.062)*cylLight + vec3(latheFine)

	// Zone 3: Inner Rotating Brushed Gunmetal Rotor Disc (dist < OuterR-27.5)
	// Radial brushed micro-grain + 18 machined sector flutes that physically rotate with wheelTheta!
	radialBrush := (sin(wheelTheta*240.0)*0.5 + sin(wheelTheta*397.0)*0.5) * 0.014
	sectorFlute := sin(wheelTheta*28.0) * 0.022
	concentricTurn := sin(dist*1.9) * 0.010
	rotorBase := vec3(0.135, 0.144, 0.168) + vec3(0.095, 0.102, 0.118)*cylLight
	rotorRGB := rotorBase + vec3(radialBrush+sectorFlute+concentricTurn)*(0.45+0.55*cylLight)

	// Crisp machined step bevels between concentric rings
	stepBevel1 := smoothstep(1.2, 0.0, abs(dist-(OuterR-7.2))) * (0.22 + 0.25*cylLight)
	stepBevel2 := smoothstep(1.2, 0.0, abs(dist-scaleInner)) * (0.18 + 0.22*cylLight)

	drumRGB := rotorRGB
	drumRGB = mix(drumRGB, trackRGB, inScaleTrack)
	drumRGB = mix(drumRGB, knurlRGB, knurlBand)
	drumRGB = drumRGB + vec3(0.85, 0.90, 0.98)*(stepBevel1+stepBevel2)

	// Ambient occlusion shadow where the rotating drum tucks into the bottom mount collar
	slotAO := smoothstep(botY, botY-11.0, pos.y)
	drumRGB = drumRGB * (0.68 + 0.32*slotAO)

	// Hard-mounted bottom anodized chassis flange shading
	collarGrad := clamp((pos.y-collarTop)/max(collarH, 1.0), 0.0, 1.0)
	collarRGB := mix(vec3(0.16, 0.17, 0.20), vec3(0.075, 0.080, 0.095), collarGrad)
	collarChamfer := smoothstep(1.3, 0.0, abs(pos.y-(collarTop+0.8))) * (0.22 + 0.16*cylLight)
	collarRGB = collarRGB + vec3(0.85, 0.90, 1.0)*collarChamfer

	// Composite hard bottom collar in front of the bottom 7px of the rotating drum
	outCov := max(drumCov, collarCov)
	outRGB := mix(drumRGB, collarRGB, collarCov)
	outRGB = clamp(outRGB, vec3(0.0), vec3(1.0))
	return vec4(outRGB*outCov, outCov)
}
`)

var (
	uDialWheelRad = dialMechShader.Uniform("WheelRad")
	uDialActive   = dialMechShader.Uniform("Active")
	uDialOuterR   = dialMechShader.Uniform("OuterR")
	uDialCenterY  = dialMechShader.Uniform("CenterY")
)

// DialState tracks pointer scrubbing interaction on the bottom-mounted mechanical straighten wheel.
type DialState struct {
	dragging   bool
	startX     float32
	startAngle float64
	vals       *shader.Values
}

// responsiveDialMetrics computes proportional width, height, drum radius, and local center Y
// for the bottom-mounted mechanical wheel (hard-connected at Bottom(0) with zero gap).
func responsiveDialMetrics(stageW float32) (dialW, dialH, outerR, localCY float32) {
	dialW = clamp32F(stageW*0.38, 332, 412)
	dialH = 86
	topPad := float32(5)
	a := (dialW - 22) * 0.5
	h := dialH - topPad
	outerR = (a*a + h*h) / (2 * h)
	localCY = topPad + outerR
	return
}

// buildStraightenDial renders the bottom-anchored CNC-machined mechanical straighten wheel (-15° ~ +15°):
// bolted flush to the bottom edge of the stage, where dragging or scrolling rotates the ENTIRE physical
// knurled wheel, rotor rivets, vernier ticks, and curved degree numerals together.
func (a *AppUI) buildStraightenDial(c *myui.Context, stageW float32) {
	angle := a.Recipe.StraightenDeg
	if a.dial.vals == nil {
		a.dial.vals = dialMechShader.NewValues()
	}

	dialW, dialH, outerR, localCY := responsiveDialMetrics(stageW)

	dial := myui.Box(c.Key("straighten-dial")).
		Size(dialW, dialH).
		Cursor(myui.CursorResizeEW).
		Tooltip(a.tr().StraightenDialTip).
		Label("Straighten Dial")

	// Hit-test inside the mechanical drum + bottom mount collar.
	dial.HitTest(func(x, y float32, r myui.Rect) bool {
		if a.dial.dragging {
			return true
		}
		cx := r.X + r.W*0.5
		cy := r.Y + localCY
		dist := float32(math.Hypot(float64(x-cx), float64(y-cy)))
		inCollar := y >= r.Y+r.H-8 && y <= r.Y+r.H && x >= r.X && x <= r.X+r.W
		return inCollar || (dist <= outerR+3 && y >= r.Y && y <= r.Y+r.H)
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
				// Exact 1:1 rigid-body wheel kinematics: grabbing any tooth on the wheel moves it
				// pixel-for-pixel in the exact direction of the mouse cursor!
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

		halfChord := (r.W - 22) * 0.5
		maxArcDeg := float32(math.Asin(math.Min(1.0, float64(halfChord/outerR))) * 180.0 / math.Pi)
		wheelRad := float32(-angle * dialDegToWheelDeg * math.Pi / 180.0)

		// 1. GPU CNC-machined rotating knurled drum + flush bottom chassis collar (with CPU fallback)
		innerClip := buildClosedDomePath(cx, cy, outerR-7.2, botY-7, -maxArcDeg, maxArcDeg)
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
			dialMechShader.Draw(p, r, shader.Options{
				Values: a.dial.vals,
			})
		} else {
			outerDome := buildClosedDomePath(cx, cy, outerR, botY, -maxArcDeg, maxArcDeg)
			p.FillPath(outerDome, myui.Hex("#23252C"))
			p.StrokePath(outerDome, 2.0, myui.RGBA(255, 255, 255, 0.28))
			p.Fill(myui.Rect{X: r.X, Y: botY - 7, W: r.W, H: 7}, myui.Hex("#141519"), 2)
		}

		// 2. Rotating Scale Ticks, Rotating Rotor Detent Rivets & Rotating Curved Degree Numerals!
		p.ClipPath(innerClip, func() {
			tickVisLimit := float64(maxArcDeg) - 2.0

			// 2a. Rotating machined radial spokes & hex detent rivets on the inner rotor disc
			for degMark := -25; degMark <= 25; degMark += 5 {
				visDeg := (float64(degMark) - angle) * dialDegToWheelDeg
				if math.Abs(visDeg) > tickVisLimit {
					continue
				}
				rad := (visDeg - 90.0) * math.Pi / 180.0
				cosA := float32(math.Cos(rad))
				sinA := float32(math.Sin(rad))

				// Subtle radial machined groove line on the inner rotor
				rSpoke0 := outerR - 29
				rSpoke1 := outerR - 64
				p.Line(cx+rSpoke0*cosA, cy+rSpoke0*sinA, cx+rSpoke1*cosA, cy+rSpoke1*sinA, 1.0, myui.RGBA(0, 0, 0, 0.28))

				// Machined metallic rivet dimple at every 5° mark that physically orbits with the wheel!
				rRivet := outerR - 50
				rx, ry := cx+rRivet*cosA, cy+rRivet*sinA
				if ry < botY-12 {
					p.Fill(myui.Rect{X: rx - 2.2, Y: ry - 2.2, W: 4.4, H: 4.4}, myui.RGBA(12, 13, 16, 0.72), 2.2)
					p.Stroke(myui.Rect{X: rx - 2.2, Y: ry - 2.2, W: 4.4, H: 4.4}, myui.RGBA(255, 255, 255, 0.22), 2.2, 0.9)
				}
			}

			// 2b. Continuous rotating vernier scale (-24° .. +24° so ticks continuously emerge from bottom slot!)
			for tick := -24; tick <= 24; tick++ {
				visDeg := (float64(tick) - angle) * dialDegToWheelDeg
				if math.Abs(visDeg) > tickVisLimit {
					continue
				}
				rad := (visDeg - 90.0) * math.Pi / 180.0
				cosA := float32(math.Cos(rad))
				sinA := float32(math.Sin(rad))

				// Fade ticks smoothly near extreme left/right cylindrical horizon
				edgeFade := float32(math.Cos(math.Abs(visDeg) * math.Pi / 180.0 * 1.15))
				if edgeFade < 0.15 {
					edgeFade = 0.15
				}

				rOuter := outerR - 9.0
				tickLen := float32(6.5)
				tickW := float32(1.0)
				alpha := 0.36 * edgeFade
				tickColor := myui.RGBA(235, 240, 248, alpha)

				if tick == 0 {
					tickLen = 14.5
					tickW = 1.8
					tickColor = ColorAccentCyan
				} else if tick%5 == 0 {
					tickLen = 11.5
					tickW = 1.4
					tickColor = myui.RGBA(244, 246, 250, 0.78*edgeFade)
				}

				rInner := rOuter - tickLen
				x0, y0 := cx+rOuter*cosA, cy+rOuter*sinA
				x1, y1 := cx+rInner*cosA, cy+rInner*sinA
				if y1 > botY-7 {
					continue
				}
				tickPath := (&myui.Path{}).MoveTo(x0, y0).LineTo(x1, y1).Cap(myui.RoundCap)
				p.StrokePath(tickPath, tickW, tickColor)

				// 2c. Rotating degree numerals engraved directly onto the wheel (-20°, -15°, -10°, -5°, 0°, +5°, +10°, +15°, +20°)
				if tick%5 == 0 && tick >= -20 && tick <= 20 {
					rLbl := outerR - 36.5
					lx, ly := cx+rLbl*cosA, cy+rLbl*sinA
					if ly < botY-14 {
						var lbl string
						switch {
						case tick > 0:
							lbl = fmt.Sprintf("+%d°", tick)
						case tick < 0:
							lbl = fmt.Sprintf("%d°", tick)
						default:
							lbl = "0°"
						}
						lblCol := myui.RGBA(180, 188, 202, 0.78*edgeFade)
						if tick == 0 {
							lblCol = ColorAccentBright
						}
						sp := myui.Span{Text: lbl, Size: 9.5, Weight: 600, Color: lblCol, Font: "monospace"}
						tw, th := p.MeasureText(0, sp)
						p.Transform(myui.Rotation(float32(visDeg)), lx, ly, func() {
							p.RichText(lx-tw*0.5, ly-th*0.5, 0, sp)
						})
					}
				}
			}
		})

		// 3. Stationary Precision Hardware Details:
		// 3a. Two hex socket screws on the left & right bottom mounting flange shoulders
		for _, sx := range []float32{r.X + 11, r.X + r.W - 11} {
			sy := botY - 3.5
			p.Fill(myui.Rect{X: sx - 2.2, Y: sy - 2.2, W: 4.4, H: 4.4}, myui.Hex("#0D0E11"), 2.2)
			p.Stroke(myui.Rect{X: sx - 2.2, Y: sy - 2.2, W: 4.4, H: 4.4}, myui.RGBA(255, 255, 255, 0.22), 2.2, 0.8)
		}

		// 3b. Fixed 12 o'clock CNC triangular index fiducial pointer at top dead-center
		apexY := cy - outerR
		tri := (&myui.Path{}).
			MoveTo(cx-5.0, apexY-1.0).
			LineTo(cx+5.0, apexY-1.0).
			LineTo(cx, apexY+6.5).
			Close()
		fidCol := ColorTextPrimary
		if math.Abs(angle) > 0.05 || a.dial.dragging {
			fidCol = ColorAccentCyan
		}
		p.FillPath(tri, fidCol)

		// 3c. Bottom-anchored recessed digital angle readout window (bolted flush to botY)
		curText := fmt.Sprintf("%.1f°", angle)
		if angle > 0.05 {
			curText = fmt.Sprintf("+%.1f°", angle)
		}
		curColor := ColorTextPrimary
		if math.Abs(angle) > 0.05 {
			curColor = ColorAccentBright
		}
		curSpan := myui.Span{Text: curText, Size: 11.5, Weight: 700, Color: curColor, Font: "monospace"}
		cw, ch := p.MeasureText(0, curSpan)
		winW := max(cw+20, 62)
		winH := ch + 7
		winRect := myui.Rect{X: cx - winW*0.5, Y: botY - winH - 3, W: winW, H: winH}
		p.Fill(winRect, myui.RGBA(12, 13, 17, 0.92), 6)
		p.Stroke(winRect, myui.RGBA(255, 255, 255, 0.16), 6, 1)
		p.RichText(cx-cw*0.5, winRect.Y+3.5, 0, curSpan)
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
