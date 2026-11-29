package ui

import (
	"fmt"
	"image/color"
	"math"

	"aicsiy/internal/app"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

var annotateSwatches = []color.NRGBA{
	{R: 0xF8, G: 0x71, B: 0x71, A: 255}, // Coral Red
	{R: 0x38, G: 0xBD, B: 0xF8, A: 255}, // Ice Cyan
	{R: 0xFB, G: 0xBF, B: 0x24, A: 255}, // Amber Gold
	{R: 0x34, G: 0xD3, B: 0x99, A: 255}, // Emerald
	{R: 0xFF, G: 0xFF, B: 0xFF, A: 255}, // Pure White
}

// AnnotateUIState tracks active tool, ink color, stroke size, selection, and pointer drag draft.
type AnnotateUIState struct {
	Tool        editor.AnnotateKind
	ColorIdx    int
	StrokeStep  int // 0=S, 1=M, 2=L
	SelectedIdx int // -1 when none selected

	drawing      bool
	moving       bool
	moveRecorded bool
	moveLastNX   float64
	moveLastNY   float64
	draft        editor.Annotation
}

func (s *AnnotateUIState) strokeWidthNorm() float64 {
	switch s.StrokeStep {
	case 0:
		return 0.0045
	case 2:
		return 0.013
	default:
		return 0.008
	}
}

func (s *AnnotateUIState) currentColor() color.NRGBA {
	if s.ColorIdx < 0 || s.ColorIdx >= len(annotateSwatches) {
		return annotateSwatches[0]
	}
	return annotateSwatches[s.ColorIdx]
}

// buildAnnotatePanelView renders the annotation sub-toolbar inside the Quick Edit drawer
// whenever Annotate mode is active.
func (a *AppUI) buildAnnotatePanelView(c *myui.Context) {
	tr := a.tr()
	myui.Column(c.Key("annotate-panel")).FillWidth().Gap(10).Children(func() {
		myui.Row(c).FillWidth().AlignItems(myui.Center).Children(func() {
			myui.Text(c, tr.AnnotateHeading).FontSize(12).FontWeight(600).TextColor(ColorTextSecondary)
			myui.Spacer(c)
			if n := len(a.Annotations.Items); n > 0 {
				myui.Text(c, fmt.Sprintf(tr.MarksCountFmt, n)).FontSize(11).Font("monospace").TextColor(ColorAccentCyan)
			}
		})

		// Tool selector segmented strip (unified pill capsule)
		tools := []struct {
			kind  editor.AnnotateKind
			key   string
			label string
		}{
			{editor.AnnotateArrow, "arrow", tr.ToolArrow},
			{editor.AnnotateRect, "box", tr.ToolBox},
			{editor.AnnotateHighlighter, "marker", tr.ToolMarker},
			{editor.AnnotateMosaic, "mosaic", tr.ToolMosaic},
		}
		myui.Row(c.Key("ann-tool-seg")).
			FillWidth().Height(34).Padding(3).Gap(3).Radius(17).
			Background(ColorCardBg).
			Border(1, ColorCardBorder).
			Children(func() {
				for _, t := range tools {
					t := t
					active := a.annotateUI.Tool == t.kind
					btn := myui.Box(c.Key("anntool-"+t.key)).
						Grow(1).FillHeight().Radius(14).Center().
						Cursor(myui.CursorPointer).
						Label(t.label)
					fg := ColorTextSecondary
					if active {
						btn.Background(ColorPillActive).Border(1, ColorPillBorder)
						fg = ColorTextPrimary
					} else if btn.Hovered() {
						btn.Background(ColorPillHover)
						fg = ColorTextPrimary
					}
					btn.Children(func() {
						myui.Text(c, t.label).FontSize(11).TextColor(fg).SingleLine()
					})
					if btn.Clicked() {
						a.annotateUI.Tool = t.kind
					}
				}
			})

		// Color ink chips + stroke size + Undo/Clear actions
		myui.Row(c).FillWidth().AlignItems(myui.Center).Gap(8).Children(func() {
			for i, sw := range annotateSwatches {
				i, sw := i, sw
				sel := a.annotateUI.ColorIdx == i
				dot := myui.Box(c.Key(fmt.Sprintf("ann-col-%d", i))).
					Size(20, 20).Radius(10).
					Background(myui.RGB(sw.R, sw.G, sw.B)).
					Cursor(myui.CursorPointer)
				if sel {
					dot.Border(2, ColorAccentCyan)
				} else {
					dot.Border(1, ColorPillBorder)
				}
				if dot.Clicked() {
					a.annotateUI.ColorIdx = i
				}
			}

			myui.Spacer(c)

			// S / M / L stroke toggle
			for i, lbl := range []string{"S", "M", "L"} {
				i, lbl := i, lbl
				sel := a.annotateUI.StrokeStep == i
				sb := myui.Box(c.Key("ann-sz-"+lbl)).
					Size(22, 22).Radius(11).Center().
					Cursor(myui.CursorPointer)
				fg := ColorTextMuted
				if sel {
					sb.Background(ColorPillActive).Border(1, ColorPillBorder)
					fg = ColorTextPrimary
				} else if sb.Hovered() {
					sb.Background(ColorPillHover)
				}
				sb.Children(func() {
					myui.Text(c, lbl).FontSize(10.5).Font("monospace").TextColor(fg).SingleLine()
				})
				if sb.Clicked() {
					a.annotateUI.StrokeStep = i
				}
			}
		})

		// Undo / Redo / Clear / Done micro-bar
		myui.Row(c).FillWidth().Gap(6).Children(func() {
			if microBtn(c, "ann-undo", tr.Undo).Clicked() {
				a.Annotations.Undo()
			}
			if microBtn(c, "ann-redo", tr.Redo).Clicked() {
				a.Annotations.Redo()
			}
			if microBtn(c, "ann-clear", tr.Clear).Clicked() {
				a.Annotations.Clear()
			}
		})
	})
}

func microBtn(c *myui.Context, key, label string) myui.Element {
	b := myui.Box(c.Key(key)).
		Grow(1).Height(28).Radius(14).Center().
		Background(ColorCardBg).
		Border(1, ColorCardBorder).
		Cursor(myui.CursorPointer).
		Label(label)
	if b.Hovered() {
		b.Background(ColorPillHover).Border(1, ColorPillBorder)
	}
	b.Children(func() {
		myui.Text(c, label).FontSize(11).TextColor(ColorTextSecondary).SingleLine()
	})
	return b
}

// buildAnnotateStageView paints existing annotations over the image (and captures pointer strokes
// when Recipe.AnnotateActive is true). Hidden cleanly while holding `\` Original compare.
func (a *AppUI) buildAnnotateStageView(c *myui.Context, dst myui.Rect, asset *decoder.Asset) {
	if asset == nil || dst.W <= 2 || dst.H <= 2 || a.CompareHoldActive {
		return
	}
	interactive := a.State.Mode == app.ModeQuickEdit && a.Recipe.AnnotateActive
	if !interactive && len(a.Annotations.Items) == 0 {
		return
	}

	layer := myui.Box(c.Key("annotate-stage-layer")).Absolute().Fill()
	if !interactive {
		layer.PassThrough()
	} else {
		layer.Cursor(myui.CursorCrosshair)
		layer.HitTest(func(x, y float32, r myui.Rect) bool {
			if a.annotateUI.drawing {
				return true
			}
			return x >= r.X+dst.X && x <= r.X+dst.X+dst.W && y >= r.Y+dst.Y && y <= r.Y+dst.Y+dst.H
		})

		toNorm := func(x, y float32) (float64, float64) {
			nx := clampF64(float64((x-dst.X)/dst.W), 0, 1)
			ny := clampF64(float64((y-dst.Y)/dst.H), 0, 1)
			return nx, ny
		}

		layer.HandleInput(func(ev myui.InputEvent) bool {
			switch ev.Kind {
			case myui.InputPointerDown:
				if ev.Button != 0 {
					return false
				}
				nx, ny := toNorm(ev.X, ev.Y)
				a.annotateUI.drawing = true
				a.annotateUI.draft = editor.Annotation{
					Kind:  a.annotateUI.Tool,
					X0:    nx,
					Y0:    ny,
					X1:    nx,
					Y1:    ny,
					Color: a.annotateUI.currentColor(),
					Width: a.annotateUI.strokeWidthNorm(),
				}
				if a.annotateUI.Tool == editor.AnnotateHighlighter {
					a.annotateUI.draft.Points = [][2]float64{{nx, ny}}
				}
				return true

			case myui.InputPointerMove:
				if !a.annotateUI.drawing {
					return false
				}
				nx, ny := toNorm(ev.X, ev.Y)
				a.annotateUI.draft.X1 = nx
				a.annotateUI.draft.Y1 = ny
				if a.annotateUI.draft.Kind == editor.AnnotateHighlighter {
					pts := a.annotateUI.draft.Points
					if len(pts) == 0 || math.Hypot(nx-pts[len(pts)-1][0], ny-pts[len(pts)-1][1]) > 0.004 {
						a.annotateUI.draft.Points = append(pts, [2]float64{nx, ny})
					}
				}
				return true

			case myui.InputPointerUp:
				if !a.annotateUI.drawing {
					return false
				}
				a.annotateUI.drawing = false
				if !ev.Canceled {
					d := a.annotateUI.draft
					span := math.Hypot((d.X1-d.X0)*float64(dst.W), (d.Y1-d.Y0)*float64(dst.H))
					if span >= 4 || len(d.Points) >= 3 {
						a.Annotations.Push(d)
					}
				}
				return true
			}
			return false
		})
	}

	layer.Draw(func(p *myui.Painter, r myui.Rect) {
		clipBox := myui.Rect{X: r.X + dst.X, Y: r.Y + dst.Y, W: dst.W, H: dst.H}
		p.Clip(clipBox, 0, func() {
			for _, item := range a.Annotations.Items {
				paintAnnotationPreview(p, clipBox, item)
			}
			if a.annotateUI.drawing {
				paintAnnotationPreview(p, clipBox, a.annotateUI.draft)
			}
		})
	})
}

func paintAnnotationPreview(p *myui.Painter, box myui.Rect, a editor.Annotation) {
	toScr := func(nx, ny float64) (float32, float32) {
		return box.X + float32(nx)*box.W, box.Y + float32(ny)*box.H
	}
	base := float32(math.Min(float64(box.W), float64(box.H)))
	strokeW := max(float32(a.Width)*base, 2.0)
	col := myui.RGBA(a.Color.R, a.Color.G, a.Color.B, float32(a.Color.A)/255.0)

	switch a.Kind {
	case editor.AnnotateMosaic:
		x0, y0 := toScr(math.Min(a.X0, a.X1), math.Min(a.Y0, a.Y1))
		x1, y1 := toScr(math.Max(a.X0, a.X1), math.Max(a.Y0, a.Y1))
		rect := myui.Rect{X: x0, Y: y0, W: max(x1-x0, 1), H: max(y1-y0, 1)}
		// Render clean live mosaic grid indicator (exact pixelation baked on export)
		p.Fill(rect, myui.RGBA(20, 22, 28, 0.72), 4)
		cell := float32(10)
		for py := rect.Y; py < rect.Y+rect.H; py += cell {
			for px := rect.X; px < rect.X+rect.W; px += cell {
				if (int((px-rect.X)/cell)+int((py-rect.Y)/cell))%2 == 0 {
					w := min(cell, rect.X+rect.W-px)
					h := min(cell, rect.Y+rect.H-py)
					p.Fill(myui.Rect{X: px, Y: py, W: w, H: h}, myui.RGBA(255, 255, 255, 0.14), 0)
				}
			}
		}
		p.Stroke(rect, myui.RGBA(255, 255, 255, 0.45), 4, 1)

	case editor.AnnotateRect:
		x0, y0 := toScr(math.Min(a.X0, a.X1), math.Min(a.Y0, a.Y1))
		x1, y1 := toScr(math.Max(a.X0, a.X1), math.Max(a.Y0, a.Y1))
		p.Stroke(myui.Rect{X: x0, Y: y0, W: max(x1-x0, 1), H: max(y1-y0, 1)}, col, 6, strokeW)

	case editor.AnnotateArrow:
		x0, y0 := toScr(a.X0, a.Y0)
		x1, y1 := toScr(a.X1, a.Y1)
		shaft := (&myui.Path{}).MoveTo(x0, y0).LineTo(x1, y1).Cap(myui.RoundCap)
		p.StrokePath(shaft, strokeW, col)
		ang := math.Atan2(float64(y1-y0), float64(x1-x0))
		headLen := math.Max(14.0, float64(strokeW)*4.0)
		hx0 := x1 + float32(headLen*math.Cos(ang+2.62))
		hy0 := y1 + float32(headLen*math.Sin(ang+2.62))
		hx1 := x1 + float32(headLen*math.Cos(ang-2.62))
		hy1 := y1 + float32(headLen*math.Sin(ang-2.62))
		head := (&myui.Path{}).MoveTo(hx0, hy0).LineTo(x1, y1).LineTo(hx1, hy1).Cap(myui.RoundCap).Join(myui.RoundJoin)
		p.StrokePath(head, strokeW, col)

	case editor.AnnotateHighlighter:
		hlCol := myui.RGBA(a.Color.R, a.Color.G, a.Color.B, 0.42)
		hlW := max(strokeW*2.6, 10)
		if len(a.Points) >= 2 {
			path := (&myui.Path{}).Cap(myui.RoundCap).Join(myui.RoundJoin)
			for i, pt := range a.Points {
				px, py := toScr(pt[0], pt[1])
				if i == 0 {
					path.MoveTo(px, py)
				} else {
					path.LineTo(px, py)
				}
			}
			p.StrokePath(path, hlW, hlCol)
		} else {
			x0, y0 := toScr(a.X0, a.Y0)
			x1, y1 := toScr(a.X1, a.Y1)
			seg := (&myui.Path{}).MoveTo(x0, y0).LineTo(x1, y1).Cap(myui.RoundCap)
			p.StrokePath(seg, hlW, hlCol)
		}
	}
}

func clampF64(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
