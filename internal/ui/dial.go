package ui

import (
	"fmt"
	"math"
	"time"

	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

const dialDegToWheelDeg = 2.8

// dialFig2Shader renders an iOS-style 3D Liquid Glass ("透明") or matte Frosted Glass ("磨砂") optical lens arc:
//   - "透明" (Frost=0): 0.45 DIP crystal transmission, plump circular-meniscus Snell's-law refraction,
//     interior convex dome magnification, and per-channel R/G/B chromatic dispersion
//   - "磨砂" (Frost=1): 15.5 DIP silky matte frosting with calm bevel depth
//   - Full alpha=1.0 over stage imagery so 100% of background pixels refract through the lens without ghosting
var dialFig2Shader = shader.MustCompile(`package main

var WheelRad float
var Active float
var OuterR float
var CenterY float
var Mode float
var Tint float
var Frost float
var WinActive float
var Contrast float
var RootVeil float
var HasAcrylic float

func dialMirrorBox(q vec2, rs vec2) vec2 {
	hi := max(rs-vec2(1.0), vec2(1.0))
	p := abs(q - vec2(0.5))
	over := max(p-(hi-vec2(0.5)), vec2(0.0))
	return clamp(p-2.0*over+vec2(0.5), vec2(0.5), hi)
}

func dialLensShift(inDist float, bezel float, ior float, frost float) float {
	if bezel <= 0.0 || inDist >= bezel {
		return 0.0
	}
	u := clamp(1.0-max(inDist, 0.0)/bezel, 0.0, 0.992)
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
	return bezel * mix(2.50, 0.95, frost) * tanDelta
}

func Fragment(dst vec4, pos vec2) vec4 {
	rs := rectSize()
	cx := rs.x * 0.5
	botY := rs.y

	dx := pos.x - cx
	dy := pos.y - CenterY
	dist := length(vec2(dx, dy))

	// Sleek circular lens arc rising gently from Bottom(0)
	outerEdge := OuterR - dist
	cov := smoothstep(-0.85, 0.85, outerEdge) * step(pos.y, botY+0.5)
	inDist := max(outerEdge, 0.0)

	// Polar angle from 12 o'clock for smooth overhead studio lighting
	theta := atan2(dx, max(-dy, 0.001))
	cylLight := pow(clamp(cos(theta*1.12), 0.0, 1.0), 1.35)
	activeMod := 0.76 + 0.24*WinActive

	// Plump iOS circular-meniscus Snell's-law refraction + radial convex magnification + RGB dispersion
	nrm := vec2(dx, dy) / max(dist, 0.001)
	bezelW := 34.0
	bezelCurve := clamp(1.0-inDist/bezelW, 0.0, 1.0)
	domePull := vec2(dx/(max(rs.x*0.5, 1.0))*18.0, (pos.y-rs.y*0.55)*0.12) * (1.0 - Frost)

	baseIOR := mix(1.62, 1.48, Frost)
	spread := 0.092 * (1.0 - Frost)
	sR := dialLensShift(inDist, bezelW, baseIOR-spread, Frost)
	sG := dialLensShift(inDist, bezelW, baseIOR, Frost)
	sB := dialLensShift(inDist, bezelW, baseIOR+spread*1.08, Frost)

	bgR := backdropSample(dialMirrorBox(pos-domePull-nrm*sR, rs))
	bg := backdropSample(dialMirrorBox(pos-domePull-nrm*sG, rs))
	bgB := backdropSample(dialMirrorBox(pos-domePull-nrm*sB, rs))
	photoRGB := clamp(vec3(bgR.r/max(bgR.a, 0.001), bg.g/max(bg.a, 0.001), bgB.b/max(bgB.a, 0.001)), vec3(0.0), vec3(1.0))

	wetGloss := mix(1.0, 0.42, Frost)
	domeSheen := smoothstep(rs.y, 0.0, pos.y) * (0.052 + 0.040*cylLight) * activeMod
	meniscus := pow(bezelCurve, 1.65) * (0.085 + 0.22*cylLight*wetGloss) * activeMod
	outerRim := smoothstep(1.5+0.55*Contrast, 0.0, abs(outerEdge-0.72)) * (0.24 + 0.26*Contrast + 0.62*cylLight*wetGloss) * activeMod

	// Subtle rotating caustic shimmer locked gently to wheel motion
	wheelTheta := theta - WheelRad
	caustic := (sin(wheelTheta*18.0)*0.5 + 0.5) * 0.015 * cylLight * bezelCurve * wetGloss * activeMod

	veilCeil := min(RootVeil+0.38, 0.88)
	contentCov := smoothstep(RootVeil+0.025, max(veilCeil, RootVeil+0.075), bg.a)
	luma := dot(photoRGB, vec3(0.2126, 0.7152, 0.0722))
	vib := clamp(mix(vec3(luma), photoRGB, mix(1.22, 1.38, Frost)), vec3(0.0), vec3(1.0))

	brightGuard := smoothstep(0.66, 0.98, luma) * (0.18 * (1.0 - Tint*0.65) * (1.0 - Frost*0.4))
	clearBase := clamp(vib*(0.96-brightGuard)+vec3(0.016, 0.020, 0.028), vec3(0.0), vec3(1.0))
	frostBase := clamp(vib*0.76+vec3(0.092, 0.105, 0.135), vec3(0.0), vec3(1.0))
	smokedTint := vec3(0.070, 0.082, 0.114)
	tintWeight := clamp(mix(0.05, 0.16, Frost)+Tint*mix(0.83, 0.75, Frost), 0.05, 0.92)

	roamRGB := mix(mix(clearBase, frostBase, Frost), smokedTint, tintWeight) + vec3(0.92, 0.96, 1.0)*(domeSheen+meniscus+caustic)
	roamA := 1.0

	var glassRGB vec3
	var alpha float
	if Mode < 0.5 || (Mode > 1.5 && HasAcrylic > 0.5) {
		acrBase := mix(vec3(0.145, 0.168, 0.220), vec3(0.125, 0.144, 0.188), Frost)
		acrRGB := mix(acrBase, smokedTint, Tint*0.65) + vec3(0.90, 0.96, 1.0)*(domeSheen+meniscus+caustic)
		acrA := clamp(mix(0.18, 0.44, Frost)+Tint*mix(0.64, 0.46, Frost)+meniscus*0.52+outerRim*0.58, 0.0, 0.94)
		glassRGB = mix(acrRGB, roamRGB, contentCov)
		alpha = mix(acrA, roamA, contentCov)
	} else {
		glassRGB = roamRGB
		alpha = roamA
	}

	// Luminous top-lit specular glass crown rim arc
	glassRGB = glassRGB + vec3(0.92, 0.97, 1.0)*outerRim

	// Soft ice-cyan optical bloom beneath the 12 o'clock vernier index blade
	apexGlow := exp(-abs(dx)/36.0) * exp(-inDist/28.0)
	glassRGB = glassRGB + vec3(0.18, 0.66, 0.96)*(apexGlow*(0.15+0.26*Active)*activeMod)

	finalA := alpha * cov
	glassRGB = clamp(glassRGB, vec3(0.0), vec3(1.0))
	return vec4(glassRGB*finalA, finalA)
}
`)

var (
	uDialWheelRad  = dialFig2Shader.Uniform("WheelRad")
	uDialActive    = dialFig2Shader.Uniform("Active")
	uDialOuterR    = dialFig2Shader.Uniform("OuterR")
	uDialCenterY   = dialFig2Shader.Uniform("CenterY")
	uDialMode      = dialFig2Shader.Uniform("Mode")
	uDialTint      = dialFig2Shader.Uniform("Tint")
	uDialFrost     = dialFig2Shader.Uniform("Frost")
	uDialWinActive = dialFig2Shader.Uniform("WinActive")
	uDialContrast   = dialFig2Shader.Uniform("Contrast")
	uDialRootVeil   = dialFig2Shader.Uniform("RootVeil")
	uDialHasAcrylic = dialFig2Shader.Uniform("HasAcrylic")
)

// DialState tracks pointer scrubbing interaction on the Liquid Glass arc dial.
type DialState struct {
	dragging   bool
	startX     float32
	startAngle float64
	vals       *shader.Values
}

// responsiveDialMetrics computes a generous, coordinated Liquid Glass circular lens arc
// (width 316..368 DIP, height 88 DIP, chord radius ~208 DIP).
func responsiveDialMetrics(stageW float32) (dialW, dialH, outerR, localCY float32) {
	dialW = clamp32F(stageW*0.345, 316, 368)
	dialH = 88
	topPad := float32(4.0)
	archH := dialH - topPad
	halfW := dialW*0.5 - 4.0
	outerR = (halfW*halfW + archH*archH) / (2.0 * archH)
	localCY = topPad + outerR
	return
}

// buildStraightenDial renders the sleek translucent Liquid Glass arc straighten dial (-15° ~ +15°),
// aligned strictly on the image horizontal centerline via symmetric dock wings.
func (a *AppUI) buildStraightenDial(c *myui.Context, stageW float32, roaming bool) {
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

	// Smoothly animate visual arc angle on discrete actions (double-click reset / wheel step);
	// keep active pointer dragging 1:1 instantaneous with zero lag.
	visAngle := targetAngle
	animDur := 130 * time.Millisecond
	if a.dial.dragging {
		animDur = 0
	}
	visAngle = float64(dial.Animate("dial-angle", float32(targetAngle), animDur))
	if a.dial.dragging {
		visAngle = targetAngle
	}

	// Hit-test inside the circular lens arc dome.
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
					if math.Abs(a.Recipe.StraightenDeg) > 0.001 {
						a.recordEditSnapshot()
					}
					a.Recipe.StraightenDeg = 0
					a.dial.dragging = false
					return true
				}
				a.recordEditSnapshot()
				a.dial.dragging = true
				a.dial.startX = ev.X
				a.dial.startAngle = a.Recipe.StraightenDeg
				return true
			}
		case myui.InputPointerMove:
			if a.dial.dragging {
				if ev.Button < 0 {
					a.dial.dragging = false
					return false
				}
				dx := float64(ev.X - a.dial.startX)
				radPerDeg := dialDegToWheelDeg * math.Pi / 180.0
				sens := 1.0 / (float64(max(outerR, 140)) * radPerDeg)
				raw := a.dial.startAngle - dx*sens
				a.Recipe.StraightenDeg = editor.SnapStraighten(raw)
				return true
			}
		case myui.InputPointerUp:
			if a.dial.dragging {
				a.dial.dragging = false
				a.pruneNoopTopSnapshot()
				return true
			}
		case myui.InputScroll:
			ev = a.normalizeScroll(ev)
			// 0.5° per wheel notch, or per 12 DIPs of touchpad travel (accumulated so tiny touchpad
			// deltas are not snapped back to 0 by SnapStraighten).
			steps := a.touchpad.dial.Steps(ev, dominantScroll(ev, -1), 12)
			if steps == 0 {
				return true
			}
			a.recordEditSnapshot()
			a.Recipe.StraightenDeg = editor.SnapStraighten(a.Recipe.StraightenDeg - 0.5*float64(steps))
			return true
		}
		return false
	})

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
	reduceTrans := a.State.Settings.ReduceTransparency
	incContrast := a.State.Settings.IncreaseContrast
	var winAct, contrastF, hasAcrF float32
	if a.winActive {
		winAct = 1.0
	}
	if incContrast {
		contrastF = 1.0
	}
	if a.hasOSAcrylic {
		hasAcrF = 1.0
	}
	dialBlur := float32(0.45)
	if frost > 0.5 {
		dialBlur = 15.5
	}

	dial.Draw(func(p *myui.Painter, r myui.Rect) {
		cx := r.X + r.W*0.5
		cy := r.Y + localCY
		botY := r.Y + r.H

		dyBot := max(cy-botY, 0)
		halfChord := float32(math.Sqrt(math.Max(0, float64(outerR*outerR-dyBot*dyBot))))
		maxArcDeg := float32(math.Asin(math.Min(1.0, float64(halfChord/max(outerR, 1)))) * 180.0 / math.Pi)
		wheelRad := float32(-visAngle * dialDegToWheelDeg * math.Pi / 180.0)
		wheelDome := buildClosedDomePath(cx, cy, outerR, botY, -maxArcDeg, maxArcDeg)

		// 1. Pure Translucent Liquid Glass Optical Lens Arc (or solid darkroom dome when Reduce Transparency is on)
		if reduceTrans {
			p.FillPath(wheelDome, myui.Hex("#1B1E27"))
			rimCol := myui.RGBA(255, 255, 255, 0.22)
			if incContrast {
				rimCol = myui.RGBA(255, 255, 255, 0.42)
			}
			p.StrokePath(wheelDome, 1.25, rimCol)
		} else if p.Accelerated() {
			var active float32
			if math.Abs(targetAngle) > 0.05 || a.dial.dragging {
				active = 1.0
			}
			a.dial.vals.
				Float(uDialWheelRad, wheelRad).
				Float(uDialActive, active).
				Float(uDialOuterR, outerR).
				Float(uDialCenterY, localCY).
				Float(uDialMode, mode).
				Float(uDialTint, tint).
				Float(uDialFrost, frost).
				Float(uDialWinActive, winAct).
				Float(uDialContrast, contrastF).
				Float(uDialRootVeil, a.activeRootVeil()).
				Float(uDialHasAcrylic, hasAcrF)
			dialFig2Shader.Draw(p, r, shader.Options{
				BackdropBlur: dialBlur,
				Values:       a.dial.vals,
			})
		} else {
			p.FillPath(wheelDome, myui.RGBA(28, 33, 44, 0.72))
			rimCol := myui.RGBA(255, 255, 255, 0.28)
			if incContrast {
				rimCol = myui.RGBA(255, 255, 255, 0.45)
			}
			p.StrokePath(wheelDome, 1.15, rimCol)
		}

		// 2. Clean Glass-Etched Vernier Ticks, Subtle Scale Marks & Floating Live Readout
		p.ClipPath(wheelDome, func() {
			tickVisLimit := float64(maxArcDeg) - 2.5
			for tick := -20; tick <= 20; tick++ {
				visDeg := (float64(tick) - visAngle) * dialDegToWheelDeg
				if math.Abs(visDeg) > tickVisLimit {
					continue
				}
				rad := (visDeg - 90.0) * math.Pi / 180.0
				cosA := float32(math.Cos(rad))
				sinA := float32(math.Sin(rad))

				edgeNorm := math.Abs(visDeg) / max(tickVisLimit, 1.0)
				edgeFade := float32(math.Cos(edgeNorm * math.Pi * 0.46))
				if edgeFade < 0.14 {
					edgeFade = 0.14
				}

				rOuter := outerR - 6.5
				tickLen := float32(6.5)
				tickW := float32(1.0)
				tickColor := myui.RGBA(236, 244, 255, 0.36*edgeFade)

				switch {
				case tick == 0:
					rOuter = outerR - 5.5
					tickLen = 13.0
					tickW = 1.75
					tickColor = ColorAccentCyan
				case tick < -15 || tick > 15:
					tickLen = 5.0
					tickW = 0.85
					tickColor = myui.RGBA(220, 232, 248, 0.14*edgeFade)
				case tick%5 == 0:
					rOuter = outerR - 6.0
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
			}

			// Whisper-light tangential scale numerals (-15, -10, -5, +5, +10, +15) riding along the glass arc
			labelR := outerR - 25.5
			labelLimit := float64(maxArcDeg) - 6.5
			for _, mark := range []struct {
				deg  int
				text string
			}{
				{-15, "-15"}, {-10, "-10"}, {-5, "-5"},
				{5, "+5"}, {10, "+10"}, {15, "+15"},
			} {
				visDeg := (float64(mark.deg) - visAngle) * dialDegToWheelDeg
				if math.Abs(visDeg) > labelLimit {
					continue
				}
				rad := (visDeg - 90.0) * math.Pi / 180.0
				lx := cx + labelR*float32(math.Cos(rad))
				ly := cy + labelR*float32(math.Sin(rad))
				if ly > botY-12 {
					continue
				}
				edgeNorm := math.Abs(visDeg) / max(labelLimit, 1.0)
				fade := float32(math.Cos(edgeNorm * math.Pi * 0.45))
				if fade < 0.18 {
					fade = 0.18
				}
				sp := myui.Span{
					Text:     mark.text,
					Size:     9.5,
					Weight:   500,
					Color:    myui.RGBA(226, 236, 248, 0.64*fade),
					Font:     "monospace",
					Features: "tnum",
					Lang:     "en",
				}
				tw, th := p.MeasureText(0, sp)
				p.Transform(myui.Rotation(float32(visDeg)), lx, ly, func() {
					p.RichText(lx-tw*0.5, ly-th*0.5, 0, sp)
				})
			}

			// Floating crisp digital angle readout centered cleanly in the lower glass arc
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
				Size:     13.5,
				Weight:   600,
				Color:    curColor,
				Font:     "monospace",
				Features: "tnum",
				Lang:     "en",
			}
			cw, ch := p.MeasureText(0, curSpan)
			p.RichText(cx-cw*0.5, botY-19.5-ch*0.5, 0, curSpan)

			// Whisper-soft bottom glass anchor glow flush with Bottom(0)
			p.Fill(myui.Rect{X: cx - 14, Y: botY - 2.0, W: 28, H: 1.5}, myui.RGBA(255, 255, 255, 0.16), 0.75)
		})

		// 3. Pure Luminous Liquid Glass Cyan Light-Index at 12 o'clock (zero mechanical bolt/screw cap!)
		apexY := cy - outerR
		needleCol := ColorAccentCyan
		if math.Abs(targetAngle) <= 0.05 && !a.dial.dragging {
			needleCol = myui.Hex("#BAE6FD")
		}
		needle := (&myui.Path{}).MoveTo(cx, apexY+1.5).LineTo(cx, apexY+17.5).Cap(myui.RoundCap)
		p.StrokePath(needle, 5.2, myui.RGBA(56, 189, 248, 0.22))
		p.StrokePath(needle, 1.9, needleCol)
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
