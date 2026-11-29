package ui

import (
	"fmt"
	"math"

	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

const (
	dialWidth  = float32(288)
	dialHeight = float32(74)
)

// DialState tracks pointer scrubbing interaction on the semicircular straighten dial.
type DialState struct {
	dragging   bool
	startX     float32
	startAngle float64
}

// buildStraightenDial renders the signature semicircular magnetic straighten dial (-15° ~ +15°)
// matching Blueprint Fig. 2, with ±0.3° magnetic snap-to-zero and double-click reset.
func (a *AppUI) buildStraightenDial(c *myui.Context) {
	angle := a.Recipe.StraightenDeg

	dial := myui.Box(c.Key("straighten-dial")).
		Size(dialWidth, dialHeight).
		Cursor(myui.CursorResizeEW).
		Tooltip("Drag to straighten (-15° to +15°) · ±0.3° magnetic zero · Double-click to reset").
		Label("Straighten Dial")

	// Limit pointer hit area cleanly to the semicircular dome (HitTest uses window coordinates like Draw).
	dial.HitTest(func(x, y float32, r myui.Rect) bool {
		if a.dial.dragging {
			return true
		}
		cx := r.X + r.W/2
		cy := r.Y + r.H + 62
		radius := float32(138)
		dx := x - cx
		dy := y - cy
		dist := float32(math.Hypot(float64(dx), float64(dy)))
		return dist <= radius+8 && y >= r.Y+2 && y <= r.Y+r.H+4
	})

	dial.HandleInput(func(ev myui.InputEvent) bool {
		switch ev.Kind {
		case myui.InputPointerDown:
			if ev.Button == 0 {
				a.dial.dragging = true
				a.dial.startX = ev.X
				a.dial.startAngle = a.Recipe.StraightenDeg
				return true
			}
		case myui.InputPointerMove:
			if a.dial.dragging {
				dx := float64(ev.X - a.dial.startX)
				// Smooth mechanical damping: ~0.095 degrees per DIP
				raw := a.dial.startAngle + dx*0.095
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

	if dial.DoubleClicked() {
		a.Recipe.StraightenDeg = 0
	}

	dial.Draw(func(p *myui.Painter, r myui.Rect) {
		cx := r.X + r.W/2
		cy := r.Y + r.H + 62
		outerR := float32(134)

		// Build frosted semicircular dome polygon
		dome := buildArcDomePath(cx, cy, outerR, r.Y+r.H, -62, 62)

		// Subtle radial smoked glass fill
		p.FillPath(dome, myui.RGBA(24, 26, 33, 0.78))
		// Inner luminous highlight rim along the top arc
		rim := buildArcStrokePath(cx, cy, outerR-0.5, -60, 60)
		p.StrokePath(rim, 1.2, myui.RGBA(255, 255, 255, 0.22))

		// Subtle ice-cyan glow halo under top center indicator when active or snapped
		if math.Abs(angle) > 0.05 || a.dial.dragging {
			p.FillRadialGradient(
				myui.Rect{X: cx - 56, Y: r.Y, W: 112, H: 46},
				myui.RadialGradient{
					Stops: []myui.GradientStop{
						{Color: myui.RGBA(56, 189, 248, 0.24), At: 0},
						{Color: myui.Transparent, At: 1},
					},
					Oklab: true,
				},
				20,
			)
		}

		// Clip mechanical tick marks strictly inside the dome
		p.ClipPath(dome, func() {
			// Draw curved tick marks from -15° to +15° (rotating with -angle so scale slides under needle)
			const degToArc = 2.75 // visual angular spacing per 1° of straighten
			for tick := -15; tick <= 15; tick++ {
				visDeg := (float64(tick) - angle) * degToArc
				if math.Abs(visDeg) > 56 {
					continue
				}
				rad := (visDeg - 90.0) * math.Pi / 180.0
				cosA := float32(math.Cos(rad))
				sinA := float32(math.Sin(rad))

				rOuter := outerR - 8
				tickLen := float32(8)
				tickW := float32(1.0)
				tickColor := myui.RGBA(255, 255, 255, 0.28)

				if tick == 0 {
					tickLen = 15
					tickW = 1.6
					tickColor = ColorAccentCyan
				} else if tick%5 == 0 {
					tickLen = 13
					tickW = 1.3
					tickColor = myui.RGBA(255, 255, 255, 0.58)
				}

				rInner := rOuter - tickLen
				x0, y0 := cx+rOuter*cosA, cy+rOuter*sinA
				x1, y1 := cx+rInner*cosA, cy+rInner*sinA
				tickPath := (&myui.Path{}).MoveTo(x0, y0).LineTo(x1, y1).Cap(myui.RoundCap)
				p.StrokePath(tickPath, tickW, tickColor)
			}

			// Fixed top-center glowing index needle
			needleTop := cy - outerR + 1
			needle := (&myui.Path{}).MoveTo(cx, needleTop).LineTo(cx, needleTop+19).Cap(myui.RoundCap)
			p.StrokePath(needle, 2.2, ColorAccentCyan)

			// Degree readouts inside the dial (-15°, current angle, +15°)
			curText := fmt.Sprintf("%.1f°", angle)
			if angle > 0.05 {
				curText = fmt.Sprintf("+%.1f°", angle)
			}
			curColor := ColorTextPrimary
			if math.Abs(angle) > 0.05 {
				curColor = ColorAccentCyan
			}
			curSpan := myui.Span{Text: curText, Size: 12.5, Weight: 600, Color: curColor, Font: "monospace"}
			cw, _ := p.MeasureText(0, curSpan)
			p.RichText(cx-cw/2, r.Y+37, 0, curSpan)

			leftSpan := myui.Span{Text: "-15°", Size: 10.5, Color: ColorTextMuted, Font: "monospace"}
			lw, _ := p.MeasureText(0, leftSpan)
			p.RichText(cx-72-lw/2, r.Y+48, 0, leftSpan)

			rightSpan := myui.Span{Text: "+15°", Size: 10.5, Color: ColorTextMuted, Font: "monospace"}
			rw, _ := p.MeasureText(0, rightSpan)
			p.RichText(cx+72-rw/2, r.Y+48, 0, rightSpan)
		})
	})
}

func buildArcDomePath(cx, cy, radius, bottomY, startDeg, endDeg float32) *myui.Path {
	p := &myui.Path{}
	steps := 48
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

func buildArcStrokePath(cx, cy, radius, startDeg, endDeg float32) *myui.Path {
	p := &myui.Path{}
	steps := 48
	for i := 0; i <= steps; i++ {
		t := float32(i) / float32(steps)
		deg := startDeg + (endDeg-startDeg)*t
		rad := (float64(deg) - 90.0) * math.Pi / 180.0
		x := cx + radius*float32(math.Cos(rad))
		y := cy + radius*float32(math.Sin(rad))
		if i == 0 {
			p.MoveTo(x, y)
		} else {
			p.LineTo(x, y)
		}
	}
	return p
}
