package ui

import (
	"fmt"
	"math"

	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

const dialDegToWheelDeg = 2.55

// dialHybridShader renders the signature bottom-seamless "Mechanical Hard-Connected Axle + Liquid Glass Wheel":
//   - Outer 44-DIP Annulus: Genuine translucent Liquid Glass wheel (BackdropBlur + n=1.5 curved bezel refraction +
//     specular rim + subtle rotating optical glass prism facets) meeting y = rectSize().y (Bottom(0)) 100% seamlessly.
//   - Inner Core (< OuterR - 44): Concentric CNC-machined dark-anodized titanium Mechanical Hard-Connected Axle
//     bolted seamlessly to the bottom edge, with a coupled rotating mechanical drive collar that turns 1:1 with the glass wheel.
var dialHybridShader = shader.MustCompile(`package main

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

	// Seamless circular outer silhouette meeting y = botY (Bottom(0)) with zero gap or protruding bar
	outerEdge := OuterR - dist
	cov := smoothstep(-0.85, 0.85, outerEdge) * step(pos.y, botY+0.5)

	// Polar angle from 12 o'clock & rigid rotating wheel angle
	sinT := clamp(dx/max(dist, 1.0), -1.0, 1.0)
	theta := asin(sinT)
	wheelTheta := theta - WheelRad

	// Cylindrical studio lighting across curved wheel & axle
	cylLight := pow(clamp(cos(theta*1.28), 0.0, 1.0), 1.3)

	// --- OUTER RING: Translucent Refracting Liquid Glass Wheel (dist in [axleR .. OuterR]) ---
	axleR := OuterR - 44.0
	inGlass := smoothstep(axleR-0.9, axleR+0.9, dist)

	// Outward radial normal & curved n=1.5 optical glass bezel refraction
	nrm := vec2(dx, dy) / max(dist, 0.001)
	bezel := clamp(1.0-outerEdge/24.0, 0.0, 1.0)
	// Subtle rotating diamond-cut optical glass facets inside the glass rim (rotates 1:1 with wheelTheta!)
	facetWave := sin(wheelTheta * 108.0)
	refractOffset := nrm*(bezel*bezel*13.0) + vec2(cos(theta), sin(theta))*(facetWave*bezel*1.6)
	bg := backdropSample(pos - refractOffset)

	// Apple NSGlassEffectView dark vibrancy + luminous frosted clarity
	luma := dot(bg.rgb, vec3(0.2126, 0.7152, 0.0722))
	vib := mix(vec3(luma), bg.rgb, 1.38)
	glassBase := mix(vec3(0.14, 0.16, 0.20), clamp(vib*0.62+vec3(0.09, 0.11, 0.14), vec3(0.0), vec3(1.0)), 0.74)

	// Rotating internal etched glass prism shimmer + outer glass facet sparkle
	prismShimmer := sin(wheelTheta*24.0)*0.018 + facetWave*bezel*0.028
	glassRGB := glassBase + vec3(0.82, 0.90, 1.0)*prismShimmer

	// Crisp 1.2px specular glass rim along the outer arc + inner glass-to-axle bevel highlight
	outerRim := smoothstep(1.7, 0.0, abs(outerEdge-0.8)) * (0.30 + 0.52*cylLight)
	innerGlassRim := smoothstep(1.5, 0.0, abs(dist-(axleR+0.9))) * (0.18 + 0.24*cylLight)
	crownSheen := smoothstep(16.0, 0.0, outerEdge) * 0.07 * cylLight
	glassRGB = glassRGB + vec3(0.88, 0.94, 1.0)*(outerRim+innerGlassRim+crownSheen)

	// Subtle ice-cyan optical refraction glow near 12 o'clock index when active
	apexGlow := exp(-abs(dx)/40.0) * exp(-abs(outerEdge)/22.0)
	glassRGB = glassRGB + vec3(0.14, 0.56, 0.84)*(apexGlow*(0.08+0.22*Active))

	// Translucent glass alpha (lets blurred refracted stage & photo breathe through the glass wheel!)
	glassAlpha := clamp(0.76+0.18*bezel+outerRim*0.25, 0.0, 0.96)

	// --- INNER CORE: Hard-Connected Machined Mechanical Axle Hub (dist < axleR, fused to Bottom(0)) ---
	// 1) Coupled rotating mechanical drive collar (dist in [axleR-6.5 .. axleR]) that turns 1:1 with the glass wheel!
	collarInner := axleR - 6.5
	inRotorCollar := smoothstep(collarInner-0.8, collarInner+0.8, dist) * (1.0 - inGlass)
	driveNotch := smoothstep(-0.2, 0.5, sin(wheelTheta*48.0))
	collarLit := 0.15 + 0.22*cylLight + 0.11*driveNotch
	collarRGB := vec3(0.86, 0.90, 0.96)*collarLit + vec3(0.05, 0.18, 0.28)*(driveNotch*Active*0.45)

	// 2) Stationary hard-mounted brushed titanium stator hub (dist < collarInner, anchored flush to y = botY)
	latheGrain := sin(dist*2.4)*0.009 + sin(pos.x*0.9)*0.005
	vertGrad := clamp((botY-pos.y)/42.0, 0.0, 1.0)
	statorRGB := mix(vec3(0.085, 0.090, 0.108), vec3(0.165, 0.176, 0.205), vertGrad*cylLight) + vec3(latheGrain)
	statorBevel := smoothstep(1.3, 0.0, abs(dist-collarInner)) * (0.24 + 0.24*cylLight)
	axleOuterChamfer := smoothstep(1.4, 0.0, abs(dist-axleR)) * (0.30 + 0.28*cylLight)

	axleRGB := mix(statorRGB, collarRGB, inRotorCollar) + vec3(0.86, 0.91, 1.0)*(statorBevel+axleOuterChamfer)

	// Composite solid mechanical axle (alpha = 0.98) with translucent Liquid Glass wheel (alpha = glassAlpha)
	finalRGB := mix(axleRGB, glassRGB, inGlass)
	finalAlpha := mix(0.98, glassAlpha, inGlass) * cov
	finalRGB = clamp(finalRGB, vec3(0.0), vec3(1.0))
	return vec4(finalRGB*finalAlpha, finalAlpha)
}
`)

var (
	uDialWheelRad = dialHybridShader.Uniform("WheelRad")
	uDialActive   = dialHybridShader.Uniform("Active")
	uDialOuterR   = dialHybridShader.Uniform("OuterR")
	uDialCenterY  = dialHybridShader.Uniform("CenterY")
)

// DialState tracks pointer scrubbing interaction on the bottom-seamless Glass Wheel + Mechanical Axle.
type DialState struct {
	dragging   bool
	startX     float32
	startAngle float64
	vals       *shader.Values
}

// responsiveDialMetrics computes proportional width, height, wheel radius, and local center Y
// for the seamless bottom-connected Glass Wheel + Mechanical Axle (flush at Bottom(0)).
func responsiveDialMetrics(stageW float32) (dialW, dialH, outerR, localCY float32) {
	dialW = clamp32F(stageW*0.38, 336, 416)
	dialH = 86
	topPad := float32(4)
	// Seamless chord right at y = dialH (zero bottom gap, zero protruding flange bar!)
	a := (dialW - 6) * 0.5
	h := dialH - topPad
	outerR = (a*a + h*h) / (2 * h)
	localCY = topPad + outerR
	return
}

// buildStraightenDial renders the seamless bottom-connected "Mechanical Hard-Connected Axle + Liquid Glass Wheel":
//   - Outer Liquid Glass wheel meets the bottom edge directly with zero gap and rotates as a whole
//   - Inner CNC mechanical axle hub is hard-mounted to the bottom center and coupled 1:1 to the glass wheel
func (a *AppUI) buildStraightenDial(c *myui.Context, stageW float32) {
	angle := a.Recipe.StraightenDeg
	if a.dial.vals == nil {
		a.dial.vals = dialHybridShader.NewValues()
	}

	dialW, dialH, outerR, localCY := responsiveDialMetrics(stageW)

	dial := myui.Box(c.Key("straighten-dial")).
		Size(dialW, dialH).
		Cursor(myui.CursorResizeEW).
		Tooltip(a.tr().StraightenDialTip).
		Label("Straighten Dial")

	// Hit-test strictly inside the seamless semicircular wheel emerging from Bottom(0).
	dial.HitTest(func(x, y float32, r myui.Rect) bool {
		if a.dial.dragging {
			return true
		}
		cx := r.X + r.W*0.5
		cy := r.Y + localCY
		dist := float32(math.Hypot(float64(x-cx), float64(y-cy)))
		return dist <= outerR+3 && y >= r.Y && y <= r.Y+r.H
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
				// 1:1 rigid wheel kinematics: grabbing any point on the glass wheel turns it in lockstep with cursor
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
		axleR := outerR - 44.0

		halfChord := (r.W - 6) * 0.5
		maxArcDeg := float32(math.Asin(math.Min(1.0, float64(halfChord/outerR))) * 180.0 / math.Pi)
		wheelRad := float32(-angle * dialDegToWheelDeg * math.Pi / 180.0)
		wheelDome := buildClosedDomePath(cx, cy, outerR, botY, -maxArcDeg, maxArcDeg)

		// 1. GPU Translucent Liquid Glass Wheel + Hard-Connected Mechanical Axle (with CPU fallback)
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
			dialHybridShader.Draw(p, r, shader.Options{
				BackdropBlur: 14,
				Values:       a.dial.vals,
			})
		} else {
			p.FillPath(wheelDome, myui.RGBA(30, 34, 44, 0.80))
			p.StrokePath(wheelDome, 1.2, myui.RGBA(255, 255, 255, 0.28))
			axleHalf := float32(math.Sqrt(math.Max(0, float64(axleR*axleR-(cy-botY)*(cy-botY)))))
			axleArc := float32(math.Asin(math.Min(1.0, float64(axleHalf/axleR))) * 180.0 / math.Pi)
			axleDome := buildClosedDomePath(cx, cy, axleR, botY, -axleArc, axleArc)
			p.FillPath(axleDome, myui.Hex("#181A20"))
			p.StrokePath(axleDome, 1.2, myui.RGBA(255, 255, 255, 0.22))
		}

		// 2. Rotating Etched Glass Prism Lines, Vernier Ticks, Curved Degree Numerals & Coupled Axle Pins!
		p.ClipPath(wheelDome, func() {
			tickVisLimit := float64(maxArcDeg) - 1.5

			// 2a. Subtle etched frosted-glass radial dividers & coupled mechanical axle pins every 5°
			for degMark := -25; degMark <= 25; degMark += 5 {
				visDeg := (float64(degMark) - angle) * dialDegToWheelDeg
				if math.Abs(visDeg) > tickVisLimit {
					continue
				}
				rad := (visDeg - 90.0) * math.Pi / 180.0
				cosA := float32(math.Cos(rad))
				sinA := float32(math.Sin(rad))

				// Delicate etched radial prism line spanning across the translucent glass annulus
				g0 := outerR - 2.5
				g1 := axleR + 1.5
				p.Line(cx+g0*cosA, cy+g0*sinA, cx+g1*cosA, cy+g1*sinA, 0.8, myui.RGBA(255, 255, 255, 0.09))

				// Coupled precision metallic pin on the outer rotor ring of the mechanical axle!
				rPin := axleR - 3.2
				px, py := cx+rPin*cosA, cy+rPin*sinA
				if py < botY-2 {
					pinCol := myui.RGBA(220, 230, 245, 0.55)
					if degMark == 0 {
						pinCol = ColorAccentCyan
					}
					p.Fill(myui.Rect{X: px - 1.5, Y: py - 1.5, W: 3.0, H: 3.0}, pinCol, 1.5)
				}
			}

			// 2b. Rotating etched glass vernier ticks (-24° .. +24°) & curved glass degree labels
			for tick := -24; tick <= 24; tick++ {
				visDeg := (float64(tick) - angle) * dialDegToWheelDeg
				if math.Abs(visDeg) > tickVisLimit {
					continue
				}
				rad := (visDeg - 90.0) * math.Pi / 180.0
				cosA := float32(math.Cos(rad))
				sinA := float32(math.Sin(rad))

				edgeFade := float32(math.Cos(math.Abs(visDeg) * math.Pi / 180.0 * 1.12))
				if edgeFade < 0.18 {
					edgeFade = 0.18
				}

				rOuter := outerR - 5.5
				tickLen := float32(7.0)
				tickW := float32(1.0)
				tickColor := myui.RGBA(240, 246, 255, 0.34*edgeFade)

				if tick == 0 {
					tickLen = 14.0
					tickW = 1.8
					tickColor = ColorAccentCyan
				} else if tick%5 == 0 {
					tickLen = 11.0
					tickW = 1.35
					tickColor = myui.RGBA(248, 250, 255, 0.82*edgeFade)
				}

				rInner := rOuter - tickLen
				x0, y0 := cx+rOuter*cosA, cy+rOuter*sinA
				x1, y1 := cx+rInner*cosA, cy+rInner*sinA
				if y1 > botY-2 {
					continue
				}
				tickPath := (&myui.Path{}).MoveTo(x0, y0).LineTo(x1, y1).Cap(myui.RoundCap)
				p.StrokePath(tickPath, tickW, tickColor)

				// Curved degree labels etched inside the glass wheel annulus (-20° .. +20°)
				if tick%5 == 0 && tick >= -20 && tick <= 20 {
					rLbl := outerR - 29.5
					lx, ly := cx+rLbl*cosA, cy+rLbl*sinA
					if ly < botY-6 {
						var lbl string
						switch {
						case tick > 0:
							lbl = fmt.Sprintf("+%d°", tick)
						case tick < 0:
							lbl = fmt.Sprintf("%d°", tick)
						default:
							lbl = "0°"
						}
						lblCol := myui.RGBA(226, 234, 248, 0.82*edgeFade)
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

		// 3. Hard-Connected Mechanical Axle Stator Details (bolted seamlessly at Bottom(0)):
		// 3a. Machined stator index bridge extending from the mechanical axle up to the 12 o'clock glass scale
		axleTopY := cy - axleR
		wheelTopY := cy - outerR
		fidCol := ColorTextPrimary
		if math.Abs(angle) > 0.05 || a.dial.dragging {
			fidCol = ColorAccentCyan
		}
		// Sleek mechanical index needle rising out of the axle crown across the glass ring
		p.Line(cx, axleTopY+4, cx, wheelTopY+2, 1.8, fidCol)
		tri := (&myui.Path{}).
			MoveTo(cx-4.5, wheelTopY-0.5).
			LineTo(cx+4.5, wheelTopY-0.5).
			LineTo(cx, wheelTopY+6.0).
			Close()
		p.FillPath(tri, fidCol)

		// 3b. Two subtle machined hex stator bolts anchoring the mechanical axle hub at the bottom
		for _, sx := range []float32{cx - 46, cx + 46} {
			sy := botY - 10
			p.Fill(myui.Rect{X: sx - 2.3, Y: sy - 2.3, W: 4.6, H: 4.6}, myui.Hex("#0D0F14"), 2.3)
			p.Stroke(myui.Rect{X: sx - 2.3, Y: sy - 2.3, W: 4.6, H: 4.6}, myui.RGBA(255, 255, 255, 0.24), 2.3, 0.9)
		}

		// 3c. Crisp digital angle readout engraved directly on the central hard-connected mechanical axle
		curText := fmt.Sprintf("%.1f°", angle)
		if angle > 0.05 {
			curText = fmt.Sprintf("+%.1f°", angle)
		}
		curColor := ColorTextPrimary
		if math.Abs(angle) > 0.05 {
			curColor = ColorAccentBright
		}
		curSpan := myui.Span{Text: curText, Size: 12.0, Weight: 700, Color: curColor, Font: "monospace"}
		cw, ch := p.MeasureText(0, curSpan)
		axleReadoutY := axleTopY + (botY-axleTopY)*0.52 - ch*0.5
		p.RichText(cx-cw*0.5, axleReadoutY, 0, curSpan)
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
