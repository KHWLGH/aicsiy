package ui

import (
	"fmt"
	"math"

	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// dialGlassShader renders a closed, rounded-chord semicircular Liquid Glass lens
// that floats cleanly above the bottom edge of the window (never touching or clipped by y=winH),
// with real GPU backdrop blur, n=1.5 bezel refraction around the entire closed perimeter,
// and an authentic Apple NSGlassEffectView 1px directional specular rim.
var dialGlassShader = shader.MustCompile(`package main

var Active float
var OuterR float
var CenterY float
var BottomY float

func sdDome(p vec2, cx float, cy float, r float, botY float) float {
	// Intersection of circle(center=(cx,cy), radius=r) and halfspace(y <= botY),
	// smoothed at the two bottom chord corners with corner radius rc=7 DIPs.
	rc := 7.0
	dCirc := length(p-vec2(cx, cy)) - r
	dBot := p.y - botY
	w := max(vec2(dCirc+rc, dBot+rc), vec2(0.0))
	return min(max(dCirc+rc, dBot+rc), 0.0) + length(w) - rc
}

func Fragment(dst vec4, pos vec2) vec4 {
	rs := rectSize()
	cx := rs.x * 0.5
	sd := sdDome(pos, cx, CenterY, OuterR, BottomY)

	// Smooth branch-free anti-aliased coverage (zero HLSL fxc discard issues)
	edgeDist := -sd
	cov := smoothstep(-0.9, 0.9, edgeDist)

	// Numerical outward normal of the closed lens contour for realistic perimeter refraction
	eps := 1.0
	nx := sdDome(pos+vec2(eps, 0.0), cx, CenterY, OuterR, BottomY) - sdDome(pos-vec2(eps, 0.0), cx, CenterY, OuterR, BottomY)
	ny := sdDome(pos+vec2(0.0, eps), cx, CenterY, OuterR, BottomY) - sdDome(pos-vec2(0.0, eps), cx, CenterY, OuterR, BottomY)
	nrm := vec2(nx, ny) / max(length(vec2(nx, ny)), 0.001)

	// Curved glass bezel refraction along outer 22 DIPs of both arc and bottom chord
	bezel := clamp(1.0-edgeDist/22.0, 0.0, 1.0)
	refractPos := pos - nrm*(bezel*bezel*12.0)
	bg := backdropSample(refractPos)

	// Dark-mode NSGlassEffectView luminance compression + natural vibrancy
	luma := dot(bg.rgb, vec3(0.2126, 0.7152, 0.0722))
	vib := mix(vec3(luma), bg.rgb, 1.35)
	glassRGB := mix(vec3(0.115, 0.125, 0.15), clamp(vib*0.52+vec3(0.08, 0.09, 0.11), vec3(0.0), vec3(1.0)), 0.68)

	// 1px directional hairline rim around the ENTIRE closed dome & flat bottom chord:
	// brighter along top crown (-nrm.y) and softly lit along bottom chord (+nrm.y), darker on vertical flanks.
	vertLight := 0.22 + 0.52*clamp(-nrm.y, 0.0, 1.0) + 0.20*clamp(nrm.y, 0.0, 1.0)
	rimLine := smoothstep(1.8, 0.0, abs(edgeDist-0.8)) * vertLight
	innerSheen := smoothstep(14.0, 0.0, edgeDist) * 0.06 * clamp(-nrm.y, 0.0, 1.0)

	glassRGB = glassRGB + vec3(0.86, 0.92, 1.0)*(rimLine+innerSheen)

	// Restrained ice-cyan glow near the 12 o'clock index needle while actively straightening
	apexProx := exp(-abs(pos.x-cx)/38.0) * exp(-abs(pos.y-(CenterY-OuterR))/24.0)
	glassRGB = glassRGB + vec3(0.14, 0.52, 0.78)*(apexProx*(0.10+0.24*Active))

	glassRGB = clamp(glassRGB, vec3(0.0), vec3(1.0))
	return vec4(glassRGB*cov, cov)
}
`)

var (
	uDialActive  = dialGlassShader.Uniform("Active")
	uDialOuterR  = dialGlassShader.Uniform("OuterR")
	uDialCenterY = dialGlassShader.Uniform("CenterY")
	uDialBottomY = dialGlassShader.Uniform("BottomY")
)

// DialState tracks pointer scrubbing interaction on the semicircular straighten dial.
type DialState struct {
	dragging   bool
	startX     float32
	startAngle float64
	vals       *shader.Values
}

// responsiveDialMetrics computes proportional width, height, circle radius, and local center Y
// for the floating semicircular straighten dial based on current stage width.
func responsiveDialMetrics(stageW float32) (dialW, dialH, outerR, localCY, localBotY float32) {
	dialW = clamp32F(stageW*0.35, 308, 388)
	dialH = float32(math.Round(float64(dialW) * 0.23))
	if dialH < 74 {
		dialH = 74
	}
	// Chord half-width a and sagitta h inside a 2px anti-aliasing margin:
	topPad := float32(2)
	botPad := float32(2)
	a := (dialW - 8) * 0.5
	h := dialH - topPad - botPad
	outerR = (a*a + h*h) / (2 * h)
	localCY = topPad + outerR
	localBotY = dialH - botPad
	return
}

// buildStraightenDial renders the signature floating semicircular magnetic straighten dial
// (-15° ~ +15°) matching Blueprint Fig. 2, floating cleanly above the bottom window edge.
func (a *AppUI) buildStraightenDial(c *myui.Context, stageW float32) {
	angle := a.Recipe.StraightenDeg
	if a.dial.vals == nil {
		a.dial.vals = dialGlassShader.NewValues()
	}

	dialW, dialH, outerR, localCY, localBotY := responsiveDialMetrics(stageW)

	dial := myui.Box(c.Key("straighten-dial")).
		Size(dialW, dialH).
		Cursor(myui.CursorResizeEW).
		Tooltip(a.tr().StraightenDialTip).
		Label("Straighten Dial")

	// Hit-test strictly inside the closed semicircular dome.
	dial.HitTest(func(x, y float32, r myui.Rect) bool {
		if a.dial.dragging {
			return true
		}
		cx := r.X + r.W*0.5
		cy := r.Y + localCY
		botY := r.Y + localBotY
		dist := float32(math.Hypot(float64(x-cx), float64(y-cy)))
		return dist <= outerR+4 && y >= r.Y && y <= botY+2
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
				// Smooth mechanical damping scaled to dial width
				sens := 28.0 / float64(max(dialW, 300))
				raw := a.dial.startAngle + dx*sens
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
		botY := r.Y + localBotY

		halfChord := (r.W - 8) * 0.5
		maxArcDeg := float32(math.Asin(math.Min(1.0, float64(halfChord/outerR))) * 180.0 / math.Pi)
		dome := buildClosedDomePath(cx, cy, outerR, botY, -maxArcDeg, maxArcDeg)

		// 1. Real GPU closed semicircular Liquid Glass dome (or clean vector fallback on software rasterizer)
		if p.Accelerated() {
			var active float32
			if math.Abs(angle) > 0.05 || a.dial.dragging {
				active = 1.0
			}
			a.dial.vals.
				Float(uDialActive, active).
				Float(uDialOuterR, outerR).
				Float(uDialCenterY, localCY).
				Float(uDialBottomY, localBotY)
			dialGlassShader.Draw(p, r, shader.Options{
				BackdropBlur: 12,
				Values:       a.dial.vals,
			})
		} else {
			p.FillPath(dome, myui.RGBA(28, 31, 38, 0.84))
			p.StrokePath(dome, 1.1, myui.RGBA(255, 255, 255, 0.24))
		}

		// 2. Clip precision curved mechanical ticks & degree labels inside the closed dome
		p.ClipPath(dome, func() {
			const degToArc = 2.65
			tickVisLimit := float64(maxArcDeg) - 5.0
			for tick := -15; tick <= 15; tick++ {
				visDeg := (float64(tick) - angle) * degToArc
				if math.Abs(visDeg) > tickVisLimit {
					continue
				}
				rad := (visDeg - 90.0) * math.Pi / 180.0
				cosA := float32(math.Cos(rad))
				sinA := float32(math.Sin(rad))

				rOuter := outerR - 7
				tickLen := float32(7.5)
				tickW := float32(1.0)
				tickColor := myui.RGBA(255, 255, 255, 0.28)

				if tick == 0 {
					tickLen = 14
					tickW = 1.6
					tickColor = ColorAccentCyan
				} else if tick%5 == 0 {
					tickLen = 12
					tickW = 1.3
					tickColor = myui.RGBA(255, 255, 255, 0.62)
				}

				rInner := rOuter - tickLen
				x0, y0 := cx+rOuter*cosA, cy+rOuter*sinA
				x1, y1 := cx+rInner*cosA, cy+rInner*sinA
				if y1 > botY-4 {
					continue
				}
				tickPath := (&myui.Path{}).MoveTo(x0, y0).LineTo(x1, y1).Cap(myui.RoundCap)
				p.StrokePath(tickPath, tickW, tickColor)
			}

			// Fixed 12 o'clock glowing index needle
			needleTop := cy - outerR + 2
			needle := (&myui.Path{}).MoveTo(cx, needleTop).LineTo(cx, needleTop+17).Cap(myui.RoundCap)
			p.StrokePath(needle, 2.0, ColorAccentCyan)

			// Degree readouts arranged symmetrically inside the dome (-15° · 0.0° · +15°) matching Blueprint Fig. 2
			curText := fmt.Sprintf("%.1f°", angle)
			if angle > 0.05 {
				curText = fmt.Sprintf("+%.1f°", angle)
			}
			curColor := ColorTextPrimary
			if math.Abs(angle) > 0.05 {
				curColor = ColorAccentBright
			}
			curSpan := myui.Span{Text: curText, Size: 12.5, Weight: 600, Color: curColor, Font: "monospace"}
			cw, _ := p.MeasureText(0, curSpan)
			centerLabelY := r.Y + r.H*0.50
			p.RichText(cx-cw*0.5, centerLabelY, 0, curSpan)

			sideOffset := r.W * 0.205
			sideY := r.Y + r.H*0.64
			leftSpan := myui.Span{Text: "-15°", Size: 10.5, Color: ColorTextSecondary, Font: "monospace"}
			lw, _ := p.MeasureText(0, leftSpan)
			p.RichText(cx-sideOffset-lw*0.5, sideY, 0, leftSpan)

			rightSpan := myui.Span{Text: "+15°", Size: 10.5, Color: ColorTextSecondary, Font: "monospace"}
			rw, _ := p.MeasureText(0, rightSpan)
			p.RichText(cx+sideOffset-rw*0.5, sideY, 0, rightSpan)
		})
	})
}

func buildClosedDomePath(cx, cy, radius, bottomY, startDeg, endDeg float32) *myui.Path {
	p := &myui.Path{}
	steps := 56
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
