package ui

import (
	"fmt"
	"math"
	"time"

	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

const (
	dialDegToWheelDeg = 2.8
	dialKeyToWheelDeg = 2.6
)

// DialMode selects which geometric axis the centered Liquid Glass arc dial drives.
type DialMode uint8

const (
	DialModeStraighten DialMode = iota // Horizon roll (-45° .. +45°)
	DialModePerspV                     // Vertical keystone (-30 .. +30)
	DialModePerspH                     // Horizontal keystone (-30 .. +30)
)

var dialStraightenMarks = [...]struct {
	val  int
	text string
}{
	{-45, "-45"}, {-35, "-35"}, {-25, "-25"}, {-15, "-15"}, {-10, "-10"}, {-5, "-5"},
	{5, "+5"}, {10, "+10"}, {15, "+15"}, {25, "+25"}, {35, "+35"}, {45, "+45"},
}

var dialKeystoneMarks = [...]struct {
	val  int
	text string
}{
	{-30, "-30"}, {-20, "-20"}, {-10, "-10"}, {-5, "-5"},
	{5, "+5"}, {10, "+10"}, {20, "+20"}, {30, "+30"},
}

// DialState tracks pointer scrubbing & active axis mode on the Liquid Glass arc dial.
type DialState struct {
	mode       DialMode
	dragging   bool
	startX     float32
	startValue float64
	vals       *uiShaderValues
}

// responsiveDialMetrics computes a generous, coordinated Liquid Glass circular lens arc
// (width 316..368 DIP, height 88 DIP, chord radius ~208 DIP — zero extra vertical intrusion).
func responsiveDialMetrics(stageW float32) (dialW, dialH, outerR, localCY float32) {
	dialW = clamp32F(stageW*0.345, 316, 368)
	dialH = 88
	if stageW < 660 {
		dialW = clamp32F(stageW*0.44, 176, 248)
		dialH = 68
	} else if stageW < 820 {
		dialW = clamp32F(stageW*0.34, 176, 316)
		dialH = clamp32F(68+(stageW-480)/340*20, 68, 88)
	}
	topPad := float32(4.0)
	archH := dialH - topPad
	halfW := dialW*0.5 - 4.0
	outerR = (halfW*halfW + archH*archH) / (2.0 * archH)
	localCY = topPad + outerR
	return
}

func (a *AppUI) activeDialValue() float64 {
	switch a.dial.mode {
	case DialModePerspV:
		return a.Recipe.PerspectiveV
	case DialModePerspH:
		return a.Recipe.PerspectiveH
	default:
		return a.Recipe.StraightenDeg
	}
}

func (a *AppUI) setActiveDialValue(raw float64) {
	switch a.dial.mode {
	case DialModePerspV:
		a.Recipe.PerspectiveV = editor.SnapPerspective(raw)
	case DialModePerspH:
		a.Recipe.PerspectiveH = editor.SnapPerspective(raw)
	default:
		a.Recipe.StraightenDeg = editor.SnapStraighten(raw)
	}
}

// buildStraightenDial renders the sleek translucent Liquid Glass arc dial (-45° ~ +45° Straighten,
// or ±30 Vertical / Horizontal Perspective), aligned strictly on the image horizontal centerline.
func (a *AppUI) buildStraightenDial(c *myui.Context, stageW float32, roaming bool) {
	dMode := a.dial.mode
	targetVal := a.activeDialValue()
	dialW, dialH, outerR, localCY := responsiveDialMetrics(stageW)

	unitToWheelDeg := dialDegToWheelDeg
	maxTick := 45
	if dMode != DialModeStraighten {
		unitToWheelDeg = dialKeyToWheelDeg
		maxTick = 30
	}

	dial := myui.Box(c.Key("straighten-dial")).
		Size(dialW, dialH).
		Cursor(myui.CursorResizeEW).
		Tooltip(a.tr().StraightenDialTip).
		Label("Straighten Dial")

	animDur := 130 * time.Millisecond
	if a.dial.dragging {
		animDur = 0
	}
	animKey := fmt.Sprintf("dial-angle-%d", dMode)
	visVal := float64(dial.Animate(animKey, float32(targetVal), animDur))
	if a.dial.dragging {
		visVal = targetVal
	}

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
					if math.Abs(a.activeDialValue()) > 0.001 {
						a.recordEditSnapshot()
					}
					a.setActiveDialValue(0)
					a.dial.dragging = false
					return true
				}
				a.recordEditSnapshot()
				a.dial.dragging = true
				a.dial.startX = ev.X
				a.dial.startValue = a.activeDialValue()
				return true
			}
		case myui.InputPointerMove:
			if a.dial.dragging {
				if ev.Button < 0 {
					a.dial.dragging = false
					return false
				}
				dx := float64(ev.X - a.dial.startX)
				radPerUnit := unitToWheelDeg * math.Pi / 180.0
				sens := 1.0 / (float64(max(outerR, 140)) * radPerUnit)
				raw := a.dial.startValue - dx*sens
				a.setActiveDialValue(raw)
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
			steps := a.touchpad.dial.Steps(ev, dominantScroll(ev, -1), 12)
			if steps == 0 {
				return true
			}
			a.recordEditSnapshot()
			a.setActiveDialValue(a.activeDialValue() - 0.5*float64(steps))
			return true
		}
		return false
	})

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
	reduceTrans := a.State.Settings.ReduceTransparency
	incContrast := a.State.Settings.IncreaseContrast
	var winAct, contrastF, hasAcrF float32
	if a.winActive {
		winAct = 1.0
	}
	if incContrast {
		contrastF = 1.0
	}
	if useOSMat {
		hasAcrF = 1.0
	}
	dialBlur := float32(0)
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
		wheelRad := float32(-visVal * unitToWheelDeg * math.Pi / 180.0)

		// 1. Pure Translucent Liquid Glass Optical Lens Arc
		if !reduceTrans && p.Accelerated() {
			var active float32
			if math.Abs(targetVal) > 0.05 || a.dial.dragging {
				active = 1.0
			}
			a.dial.drawGlass(p, r, dialBlur, wheelRad, active, outerR, localCY, mode, tint, frost, winAct, contrastF, a.activeRootVeil(), hasAcrF)
		} else {
			wheelDome := buildClosedDomePath(cx, cy, outerR, botY, -maxArcDeg, maxArcDeg)
			if reduceTrans {
				p.FillPath(wheelDome, myui.Hex("#202022"))
				rimCol := myui.RGBA(255, 255, 255, 0.22)
				if incContrast {
					rimCol = myui.RGBA(255, 255, 255, 0.42)
				}
				p.StrokePath(wheelDome, 1.25, rimCol)
			} else {
				p.FillPath(wheelDome, myui.RGBA(32, 32, 36, 0.72))
				rimCol := myui.RGBA(255, 255, 255, 0.28)
				if incContrast {
					rimCol = myui.RGBA(255, 255, 255, 0.45)
				}
				p.StrokePath(wheelDome, 1.15, rimCol)
			}
		}

		// 2. Analytic hardware scissor clip for scale ticks & digital readout
		p.Clip(r, 0, func() {
			tickVisLimit := float64(maxArcDeg) - 2.5
			var tickPath myui.Path
			tickRange := maxTick + 5
			for tick := -tickRange; tick <= tickRange; tick++ {
				visDeg := (float64(tick) - visVal) * unitToWheelDeg
				if math.Abs(visDeg) > tickVisLimit {
					continue
				}
				rad := (visDeg - 90.0) * math.Pi / 180.0
				sinA, cosA := math.Sincos(rad)
				cs, sn := float32(cosA), float32(sinA)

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
				case tick < -maxTick || tick > maxTick:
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
				x0, y0 := cx+rOuter*cs, cy+rOuter*sn
				x1, y1 := cx+rInner*cs, cy+rInner*sn
				if y1 > botY-2 {
					continue
				}
				tickPath.Reset()
				tickPath.MoveTo(x0, y0).LineTo(x1, y1).Cap(myui.RoundCap)
				p.StrokePath(&tickPath, tickW, tickColor)
			}

			// Scale numerals riding along the arc
			labelR := outerR - 25.5
			labelLimit := float64(maxArcDeg) - 6.5
			drawMark := func(mVal int, mText string) {
				visDeg := (float64(mVal) - visVal) * unitToWheelDeg
				if math.Abs(visDeg) > labelLimit {
					return
				}
				rad := (visDeg - 90.0) * math.Pi / 180.0
				sinA, cosA := math.Sincos(rad)
				lx := cx + labelR*float32(cosA)
				ly := cy + labelR*float32(sinA)
				if ly > botY-12 {
					return
				}
				edgeNorm := math.Abs(visDeg) / max(labelLimit, 1.0)
				fade := float32(math.Cos(edgeNorm * math.Pi * 0.45))
				if fade < 0.18 {
					fade = 0.18
				}
				sp := myui.Span{
					Text:     mText,
					Size:     9.5,
					Weight:   500,
					Color:    myui.RGBA(226, 236, 248, 0.64*fade),
					Font:     FontMono,
					Features: "tnum",
					Lang:     "en",
				}
				tw, th := p.MeasureText(0, sp)
				p.RichText(lx-tw*0.5, ly-th*0.5, 0, sp)
			}
			if dMode == DialModeStraighten {
				for _, mark := range dialStraightenMarks {
					drawMark(mark.val, mark.text)
				}
			} else {
				for _, mark := range dialKeystoneMarks {
					drawMark(mark.val, mark.text)
				}
			}

			// Floating crisp digital readout centered cleanly in the lower glass arc
			var curText string
			switch dMode {
			case DialModePerspV:
				curText = "V 0.0"
				if targetVal > 0.05 {
					curText = fmt.Sprintf("V +%.1f", targetVal)
				} else if targetVal < -0.05 {
					curText = fmt.Sprintf("V %.1f", targetVal)
				}
			case DialModePerspH:
				curText = "H 0.0"
				if targetVal > 0.05 {
					curText = fmt.Sprintf("H +%.1f", targetVal)
				} else if targetVal < -0.05 {
					curText = fmt.Sprintf("H %.1f", targetVal)
				}
			default:
				curText = "0.0°"
				if targetVal > 0.05 {
					curText = fmt.Sprintf("+%.1f°", targetVal)
				} else if targetVal < -0.05 {
					curText = fmt.Sprintf("%.1f°", targetVal)
				}
			}
			curColor := ColorTextPrimary
			if math.Abs(targetVal) > 0.05 {
				curColor = ColorAccentBright
			}
			curSpan := myui.Span{
				Text:     curText,
				Size:     13.5,
				Weight:   600,
				Color:    curColor,
				Font:     FontMono,
				Features: "tnum",
				Lang:     "en",
			}
			cw, ch := p.MeasureText(0, curSpan)
			p.RichText(cx-cw*0.5, botY-19.5-ch*0.5, 0, curSpan)

			// Whisper-soft bottom glass anchor glow flush with Bottom(0)
			p.Fill(myui.Rect{X: cx - 14, Y: botY - 2.0, W: 28, H: 1.5}, myui.RGBA(255, 255, 255, 0.16), 0.75)
		})

		// 3. Pure Luminous Liquid Glass Cyan Light-Index at 12 o'clock
		apexY := cy - outerR
		needleCol := ColorAccentCyan
		if math.Abs(targetVal) <= 0.05 && !a.dial.dragging {
			needleCol = myui.Hex("#BAE6FD")
		}
		var needle myui.Path
		needle.MoveTo(cx, apexY+1.5).LineTo(cx, apexY+17.5).Cap(myui.RoundCap)
		p.StrokePath(&needle, 5.2, myui.RGBA(56, 189, 248, 0.22))
		p.StrokePath(&needle, 1.9, needleCol)
	})
}

func buildClosedDomePath(cx, cy, radius, bottomY, startDeg, endDeg float32) *myui.Path {
	p := &myui.Path{}
	steps := 72
	for i := 0; i <= steps; i++ {
		t := float32(i) / float32(steps)
		deg := startDeg + (endDeg-startDeg)*t
		rad := (float64(deg) - 90.0) * math.Pi / 180.0
		sinA, cosA := math.Sincos(rad)
		x := cx + radius*float32(cosA)
		y := min(cy+radius*float32(sinA), bottomY)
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
