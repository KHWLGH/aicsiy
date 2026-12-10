package ui

import (
	"fmt"
	"math"
	"time"

	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

const (
	rulerTickPitch = float32(6.5) // DIP per 1° / 1 perspective unit (1:1 tactile horizontal drag)
)

// DialMode selects which geometric axis the horizontal vernier ruler drives.
type DialMode uint8

const (
	DialModeStraighten DialMode = iota // Horizon roll (-45° .. +45°)
	DialModePerspV                     // Vertical keystone (-30 .. +30)
	DialModePerspH                     // Horizontal keystone (-30 .. +30)
)

// DialState tracks pointer scrubbing & active axis mode on the horizontal precision ruler.
type DialState struct {
	mode       DialMode
	dragging   bool
	startX     float32
	startValue float64
	vals       *uiShaderValues // retained for precompiled shader test parity
}

// responsiveRulerWidth sizes the iOS Camera-style linear scale bar cleanly inside the docked Crop bar.
func responsiveRulerWidth(stageW float32) float32 {
	if stageW < 660 {
		return clamp32F(stageW-32, 180, 320)
	}
	return clamp32F(stageW*0.30, 188, 284)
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

// buildStraightenDial renders the iOS Camera-style horizontal linear precision vernier ruler
// (-45° .. +45° Straighten, or ±30 Vertical / Horizontal Perspective) docked flush in the Crop bar.
func (a *AppUI) buildStraightenDial(c *myui.Context, stageW float32, _ bool) {
	dMode := a.dial.mode
	targetVal := a.activeDialValue()
	rulerW := responsiveRulerWidth(stageW)
	const rulerH = float32(40)

	maxTick := 45
	if dMode != DialModeStraighten {
		maxTick = 30
	}

	dial := myui.Box(c.Key("straighten-dial")).
		Size(rulerW, rulerH).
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
				// 1:1 tactile scroll locked to rulerTickPitch
				raw := a.dial.startValue - dx/float64(rulerTickPitch)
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
	incContrast := a.effectiveIncreaseContrast()

	dial.Draw(func(p *myui.Painter, r myui.Rect) {
		cx := r.X + r.W*0.5
		active := math.Abs(targetVal) > 0.05 || a.dial.dragging

		// 1. Crisp tabular numeric readout centered above the linear tick strip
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
			Size:     11,
			Weight:   600,
			Font:     FontMono,
			Features: "tnum",
			Color:    readoutCol,
		}
		rw, _ := p.MeasureText(0, readoutSpan)
		p.RichText(cx-rw*0.5, r.Y+1, 0, readoutSpan)

		// 2. Subtle recessed linear ruler trough (iOS Camera horizontal zoom/level aesthetic)
		trackY := r.Y + 17
		trackH := float32(20)
		trackRect := myui.Rect{X: r.X + 2, Y: trackY, W: max(r.W-4, 10), H: trackH}
		troughBg := myui.RGBA(0, 0, 0, 0.24)
		if hovered || a.dial.dragging {
			troughBg = myui.RGBA(0, 0, 0, 0.34)
		}
		p.Fill(trackRect, troughBg, 5)
		troughBorder := myui.RGBA(255, 255, 255, 0.07)
		if incContrast {
			troughBorder = myui.RGBA(255, 255, 255, 0.24)
		} else if a.dial.dragging {
			troughBorder = ColorAccentBorder
		}
		p.Stroke(trackRect, troughBorder, 5, 1)

		// 3. Hardware-clipped linear scrolling vernier ticks with smooth cosine edge fade
		halfTrack := trackRect.W * 0.5
		midY := trackY + trackH*0.5
		p.Clip(trackRect, 5, func() {
			// Active accent magnitude bar connecting origin 0 to center needle
			zeroX := cx - float32(visVal)*rulerTickPitch
			if math.Abs(visVal) > 0.05 {
				bx0 := min(cx, zeroX)
				bx1 := max(cx, zeroX)
				bx0 = max(bx0, trackRect.X)
				bx1 = min(bx1, trackRect.X+trackRect.W)
				if bx1 > bx0+0.5 {
					p.Fill(myui.Rect{X: bx0, Y: midY - 1, W: bx1 - bx0, H: 2}, ColorAccentCyan.Alpha(0.42), 1)
				}
			}

			minVis := int(math.Floor(visVal - float64(halfTrack)/float64(rulerTickPitch) - 1))
			maxVis := int(math.Ceil(visVal + float64(halfTrack)/float64(rulerTickPitch) + 1))
			for tick := minVis; tick <= maxVis; tick++ {
				dx := (float32(tick) - float32(visVal)) * rulerTickPitch
				tx := cx + dx
				if tx < trackRect.X+1 || tx > trackRect.X+trackRect.W-1 {
					continue
				}
				norm := math.Abs(float64(dx)) / math.Max(float64(halfTrack), 1.0)
				if norm >= 1.0 {
					continue
				}
				edgeFade := float32(math.Pow(math.Cos(norm*math.Pi*0.5), 0.85))
				if edgeFade < 0.06 {
					continue
				}

				inRange := tick >= -maxTick && tick <= maxTick
				var tickH, tickW float32
				var col myui.Color
				switch {
				case tick == 0:
					tickH = 12
					tickW = 1.6
					col = ColorAccentBright.Alpha(0.95 * edgeFade)
				case !inRange:
					tickH = 4.5
					tickW = 0.85
					col = myui.RGBA(244, 244, 246, 0.12*edgeFade)
				case tick%5 == 0:
					tickH = 10
					tickW = 1.25
					col = myui.RGBA(244, 244, 246, 0.82*edgeFade)
				default:
					tickH = 6
					tickW = 1.0
					col = myui.RGBA(244, 244, 246, 0.34*edgeFade)
				}
				p.Fill(myui.Rect{X: tx - tickW*0.5, Y: midY - tickH*0.5, W: tickW, H: tickH}, col, tickW*0.5)
			}

			// Fixed center precision pointer needle
			if a.dial.dragging {
				p.Fill(myui.Rect{X: cx - 3, Y: trackY + 2, W: 6, H: trackH - 4}, ColorAccentSoft, 3)
			}
			p.Fill(myui.Rect{X: cx - 1, Y: trackY + 2, W: 2, H: trackH - 4}, ColorAccentCyan, 1)
		})
	})
}
