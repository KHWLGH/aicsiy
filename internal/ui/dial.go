package ui

import (
	"fmt"
	"math"

	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

const (
	dialWidth  = float32(296)
	dialHeight = float32(78)
)

// dialGlassShader renders the semicircular straighten dome with real GPU backdrop blur,
// curved lens rim refraction (n=1.5 bezel curve), luminous top specular glass highlight,
// and subtle active cyan glow.
var dialGlassShader = shader.MustCompile(`package main

var Active float

func Fragment(dst vec4, pos vec2) vec4 {
	rs := rectSize()
	cx := rs.x * 0.5
	cy := rs.y + 62.0
	outerR := 136.0

	d := pos - vec2(cx, cy)
	dist := length(d)

	// Smooth anti-aliased semicircular dome mask (discard outside dome)
	edgeDist := outerR - dist
	if edgeDist < -1.5 || pos.y > rs.y {
		discard()
	}
	cov := smoothstep(-1.0, 1.0, edgeDist)
	// Soft bottom feathering inside bottom 3px
	botCov := smoothstep(0.0, 2.0, rs.y-pos.y)
	cov = cov * botCov

	// Lens bezel refraction near the curved outer arc rim (last 24 DIPs)
	bezel := clamp(1.0-edgeDist/24.0, 0.0, 1.0)
	dir := d / max(dist, 0.001)
	refractPos := pos - dir*(bezel*bezel*14.0)
	bg := backdropSample(refractPos)

	// Dark-mode Apple Liquid Glass luminance compression + chroma vibrancy
	luma := dot(bg.rgb, vec3(0.2126, 0.7152, 0.0722))
	vib := mix(vec3(luma), bg.rgb, 1.65)
	glassRGB := mix(vec3(0.11, 0.125, 0.16), clamp(vib*0.58+vec3(0.09, 0.105, 0.13), vec3(0.0), vec3(1.0)), 0.72)

	// Top directional specular rim light (brightest at 12 o'clock apex of the dome)
	upFactor := clamp(-dir.y, 0.0, 1.0)
	rimLine := smoothstep(2.4, 0.0, abs(edgeDist-0.9)) * (0.28 + 0.55*upFactor*upFactor)
	innerSheen := smoothstep(18.0, 0.0, edgeDist) * 0.10 * upFactor

	glassRGB = glassRGB + vec3(0.82, 0.91, 1.0)*(rimLine+innerSheen)

	// Subtle luminous ice-cyan glow near the top center index needle when straightening
	centerProx := exp(-abs(pos.x-cx)/44.0) * exp(-max(edgeDist, 0.0)/28.0)
	glassRGB = glassRGB + vec3(0.14, 0.54, 0.80)*(centerProx*(0.16+0.26*Active))

	glassRGB = clamp(glassRGB, vec3(0.0), vec3(1.0))
	return vec4(glassRGB*cov, cov)
}
`)

var (
	uDialActive = dialGlassShader.Uniform("Active")
)

// DialState tracks pointer scrubbing interaction on the semicircular straighten dial.
type DialState struct {
	dragging   bool
	startX     float32
	startAngle float64
	vals       *shader.Values
}

// buildStraightenDial renders the signature Liquid Glass semicircular magnetic straighten dial
// (-15° ~ +15°) matching Blueprint Fig. 2, with ±0.3° magnetic snap-to-zero and double-click reset.
func (a *AppUI) buildStraightenDial(c *myui.Context) {
	angle := a.Recipe.StraightenDeg
	if a.dial.vals == nil {
		a.dial.vals = dialGlassShader.NewValues()
	}

	dial := myui.Box(c.Key("straighten-dial")).
		Size(dialWidth, dialHeight).
		Cursor(myui.CursorResizeEW).
		Tooltip(a.tr().StraightenDialTip).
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

	dial.Draw(func(p *myui.Painter, r myui.Rect) {
		cx := r.X + r.W/2
		cy := r.Y + r.H + 62
		outerR := float32(136)

		dome := buildArcDomePath(cx, cy, outerR, r.Y+r.H, -62, 62)

		// 1. Real GPU Liquid Glass dome with backdrop blur & curved lens refraction
		if p.Accelerated() {
			var active float32
			if math.Abs(angle) > 0.05 || a.dial.dragging {
				active = 1.0
			}
			a.dial.vals.Float(uDialActive, active)
			dialGlassShader.Draw(p, r, shader.Options{
				BackdropBlur: 14,
				Values:       a.dial.vals,
			})
		} else {
			p.FillPath(dome, myui.RGBA(28, 32, 42, 0.82))
			rim := buildArcStrokePath(cx, cy, outerR-0.5, -60, 60)
			p.StrokePath(rim, 1.3, myui.RGBA(255, 255, 255, 0.28))
		}

		// 2. Clip precision curved mechanical ticks & degree labels inside the dome
		p.ClipPath(dome, func() {
			const degToArc = 2.75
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
				tickColor := myui.RGBA(255, 255, 255, 0.32)

				if tick == 0 {
					tickLen = 15
					tickW = 1.7
					tickColor = ColorAccentCyan
				} else if tick%5 == 0 {
					tickLen = 13
					tickW = 1.35
					tickColor = myui.RGBA(255, 255, 255, 0.65)
				}

				rInner := rOuter - tickLen
				x0, y0 := cx+rOuter*cosA, cy+rOuter*sinA
				x1, y1 := cx+rInner*cosA, cy+rInner*sinA
				tickPath := (&myui.Path{}).MoveTo(x0, y0).LineTo(x1, y1).Cap(myui.RoundCap)
				p.StrokePath(tickPath, tickW, tickColor)
			}

			// Fixed top-center glowing index needle + micro anchor dot
			needleTop := cy - outerR + 2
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
			curSpan := myui.Span{Text: curText, Size: 13, Weight: 600, Color: curColor, Font: "monospace"}
			cw, _ := p.MeasureText(0, curSpan)
			p.RichText(cx-cw/2, r.Y+38, 0, curSpan)

			leftSpan := myui.Span{Text: "-15°", Size: 10.5, Color: ColorTextSecondary, Font: "monospace"}
			lw, _ := p.MeasureText(0, leftSpan)
			p.RichText(cx-74-lw/2, r.Y+50, 0, leftSpan)

			rightSpan := myui.Span{Text: "+15°", Size: 10.5, Color: ColorTextSecondary, Font: "monospace"}
			rw, _ := p.MeasureText(0, rightSpan)
			p.RichText(cx+74-rw/2, r.Y+50, 0, rightSpan)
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
