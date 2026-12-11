package ui

import (
	"fmt"
	"math"
	"time"

	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

const (
	wheelDegPerUnitStraighten = 3.5 // Cylindrical projection angular step per 1° straighten
	wheelDegPerUnitPersp      = 3.8 // Cylindrical projection angular step per 1 perspective unit
)

// DialMode selects which geometric axis the cylindrical tick wheel drives.
type DialMode uint8

const (
	DialModeStraighten DialMode = iota // Horizon roll (-45° .. +45°)
	DialModePerspV                     // Vertical keystone (-30 .. +30)
	DialModePerspH                     // Horizontal keystone (-30 .. +30)
)

// DialState tracks pointer scrubbing & active axis mode on the rotary cylindrical tick wheel.
type DialState struct {
	mode       DialMode
	dragging   bool
	startX     float32
	startValue float64
	vals       *uiShaderValues // retained for precompiled shader test parity
}

// responsiveRulerWidth sizes the borderless cylindrical tick wheel cleanly inside the docked Crop bar.
func responsiveRulerWidth(stageW float32) float32 {
	if stageW < 660 {
		return clamp32F(stageW-32, 196, 320)
	}
	return clamp32F(stageW*0.33, 210, 310)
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

// buildStraightenDial renders a borderless horizontal 3D cylindrical perspective tick wheel
// (iOS Camera / physical knurled exposure drum viewed edge-on: ticks compress and fade smoothly
// along sin(theta) toward both limbs with a precision top pointer and live readout).
func (a *AppUI) buildStraightenDial(c *myui.Context, stageW float32, _ bool) {
	dMode := a.dial.mode
	targetVal := a.activeDialValue()
	wheelW := responsiveRulerWidth(stageW)
	const wheelH = float32(48)

	maxTick := 45
	degPerUnit := wheelDegPerUnitStraighten
	if dMode != DialModeStraighten {
		maxTick = 30
		degPerUnit = wheelDegPerUnitPersp
	}
	radPerUnit := degPerUnit * math.Pi / 180.0
	cylR := wheelW * 0.49

	dial := myui.Box(c.Key("straighten-dial")).
		Size(wheelW, wheelH).
		Shrink(0).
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
				// Match cylinder arc tangent velocity at center for 1:1 physical drum rotation
				sens := 1.0 / (float64(max(cylR, 90)) * radPerUnit)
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

	hovered := dial.Hovered()

	dial.Draw(func(p *myui.Painter, r myui.Rect) {
		cx := r.X + r.W*0.5
		active := math.Abs(targetVal) > 0.05 || a.dial.dragging

		// 1. Live tabular numeric readout centered cleanly at top of wheel
		valText := fmt.Sprintf("%+.1f°", targetVal)
		if dMode == DialModeStraighten {
			if math.Abs(targetVal) < 0.05 {
				valText = "0.0°"
			}
		} else {
			if math.Abs(targetVal) < 0.05 {
				valText = "0"
			} else {
				valText = fmt.Sprintf("%+.0f", targetVal)
			}
		}
		readoutCol := ColorTextSecondary
		if active {
			readoutCol = ColorAccentBright
		} else if hovered {
			readoutCol = ColorTextPrimary
		}
		readoutSpan := myui.Span{
			Text:     valText,
			Size:     10.5,
			Weight:   600,
			Font:     FontMono,
			Features: "tnum",
			Color:    readoutCol,
		}
		rw, _ := p.MeasureText(0, readoutSpan)
		p.RichText(cx-rw*0.5, r.Y+0.5, 0, readoutSpan)

		// 2. Subtle borderless cylindrical drum horizon (fades smoothly to transparent at limbs)
		drumTop := r.Y + 20.5
		drumH := float32(12.5)
		p.FillGradient(myui.Rect{X: r.X, Y: drumTop, W: r.W, H: 1}, myui.LinearGradient{
			Angle: 90,
			Stops: []myui.GradientStop{
				{Color: myui.Transparent, At: 0.0},
				{Color: myui.RGBA(255, 255, 255, 0.07), At: 0.25},
				{Color: myui.RGBA(255, 255, 255, 0.14), At: 0.50},
				{Color: myui.RGBA(255, 255, 255, 0.07), At: 0.75},
				{Color: myui.Transparent, At: 1.0},
			},
		}, 0)

		// 3. True 3D cylindrical perspective ticks: x = cx + R * sin(theta), foreshortened by cos(theta)
		maxVisTheta := 82.0 * math.Pi / 180.0
		visSpanUnits := int(math.Ceil(maxVisTheta/radPerUnit)) + 1
		centerUnit := int(math.Round(visVal))
		minTick := centerUnit - visSpanUnits
		maxTickVis := centerUnit + visSpanUnits

		p.Clip(r, 0, func() {
			for tick := minTick; tick <= maxTickVis; tick++ {
				theta := (float64(tick) - visVal) * radPerUnit
				if math.Abs(theta) >= maxVisTheta {
					continue
				}
				sinT, cosT := math.Sin(theta), math.Cos(theta)
				tx := cx + cylR*float32(sinT)
				if tx < r.X+2 || tx > r.X+r.W-2 {
					continue
				}

				// Cylindrical limb darkening + subtle height foreshortening
				limbFade := float32(math.Pow(max(cosT, 0), 1.45))
				if limbFade < 0.05 {
					continue
				}
				heightScale := float32(0.58 + 0.42*cosT)

				inRange := tick >= -maxTick && tick <= maxTick
				var baseH, tickW float32
				var col myui.Color
				switch {
				case tick == 0:
					baseH = 12.0
					tickW = 1.6
					if active {
						col = ColorAccentBright.Alpha(0.95 * limbFade)
					} else {
						col = myui.RGBA(245, 245, 246, 0.92*limbFade)
					}
				case !inRange:
					baseH = 4.0
					tickW = 0.85
					col = myui.RGBA(245, 245, 246, 0.10*limbFade)
				case tick%5 == 0:
					baseH = 10.5
					tickW = 1.25
					col = myui.RGBA(245, 245, 246, 0.84*limbFade)
				default:
					baseH = 6.0
					tickW = 1.0
					col = myui.RGBA(245, 245, 246, 0.34*limbFade)
				}
				th := baseH * heightScale
				p.Fill(myui.Rect{X: tx - tickW*0.5, Y: drumTop + (drumH-th)*0.25, W: tickW, H: th}, col, tickW*0.5)

				// Subtle perspective-projected degree numerals cleanly below major 10-unit ticks
				if inRange && tick%10 == 0 && cosT > 0.42 {
					lbl := fmt.Sprintf("%d", tick)
					if tick > 0 {
						lbl = "+" + lbl
					}
					lblAlpha := float32(math.Pow((cosT-0.42)/0.58, 0.9)) * 0.56
					if lblAlpha > 0.06 {
						sp := myui.Span{
							Text:     lbl,
							Size:     8.5,
							Weight:   500,
							Font:     FontMono,
							Features: "tnum",
							Color:    myui.RGBA(225, 225, 232, lblAlpha),
						}
						lw, _ := p.MeasureText(0, sp)
						p.RichText(tx-lw*0.5, drumTop+drumH+1.0, 0, sp)
					}
				}
			}

			// 4. Precision center downward index triangle + crisp center reference needle
			triCol := ColorTextPrimary
			if active {
				triCol = ColorAccentCyan
			}
			var tri myui.Path
			tri.MoveTo(cx-2.8, drumTop-3.2).LineTo(cx+2.8, drumTop-3.2).LineTo(cx, drumTop-0.4).Close()
			p.FillPath(&tri, triCol)

			if a.dial.dragging {
				p.Fill(myui.Rect{X: cx - 2.5, Y: drumTop, W: 5, H: drumH}, ColorAccentSoft, 2.5)
			}
			p.Fill(myui.Rect{X: cx - 0.9, Y: drumTop, W: 1.8, H: drumH}, triCol, 0.9)
		})
	})
}
