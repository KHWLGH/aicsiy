package ui

import (
	"fmt"
	"image"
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
	{R: 0xC0, G: 0x84, B: 0xFC, A: 255}, // Violet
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

// buildAnnotatePanelView renders the dedicated Vector & Live Mosaic Annotation workspace panel.
func (a *AppUI) buildAnnotatePanelView(c *myui.Context) {
	tr := a.tr()
	if a.annotateUI.SelectedIdx >= len(a.Annotations.Items) {
		a.annotateUI.SelectedIdx = -1
	}

	myui.Column(c.Key("annotate-panel")).FillWidth().Gap(13).Children(func() {
		myui.Row(c).FillWidth().AlignItems(myui.Center).Children(func() {
			myui.Text(c, tr.AnnotateHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)
			myui.Spacer(c)
			if n := len(a.Annotations.Items); n > 0 {
				myui.Text(c, fmt.Sprintf(tr.MarksCountFmt, n)).FontSize(11).Font("monospace").TextColor(ColorAccentCyan)
			}
		})

		// 5-Tool Grid (Row 1: Arrow / Box / Ellipse; Row 2: Marker / Live Mosaic)
		row1 := []struct {
			kind  editor.AnnotateKind
			key   string
			label string
		}{
			{editor.AnnotateArrow, "arrow", tr.ToolArrow},
			{editor.AnnotateRect, "box", tr.ToolBox},
			{editor.AnnotateEllipse, "ellipse", tr.ToolEllipse},
		}
		row2 := []struct {
			kind  editor.AnnotateKind
			key   string
			label string
		}{
			{editor.AnnotateHighlighter, "marker", tr.ToolMarker},
			{editor.AnnotateMosaic, "mosaic", tr.ToolMosaic},
		}

		renderToolRow := func(items []struct {
			kind  editor.AnnotateKind
			key   string
			label string
		}) {
			myui.Row(c).FillWidth().Gap(5).Children(func() {
				for _, t := range items {
					t := t
					active := a.annotateUI.Tool == t.kind
					btn := myui.Box(c.Key("anntool-"+t.key)).
						Grow(1).Height(32).Center().
						Cursor(myui.CursorPointer).
						Label(t.label)
					StyleGlassCard(btn, 16, active, btn.Hovered())
					fg := ColorTextSecondary
					if active {
						fg = ColorTextPrimary
					}
					btn.Children(func() {
						txt := myui.Text(c, t.label).FontSize(11.5).TextColor(fg).SingleLine()
						if active {
							txt.FontWeight(600)
						}
					})
					if btn.Clicked() {
						a.annotateUI.Tool = t.kind
					}
				}
			})
		}
		renderToolRow(row1)
		renderToolRow(row2)

		// Ink color chips + S / M / L size selector
		myui.Row(c).FillWidth().AlignItems(myui.Center).Gap(6).Children(func() {
			for i, sw := range annotateSwatches {
				i, sw := i, sw
				sel := a.annotateUI.ColorIdx == i
				dot := myui.Box(c.Key(fmt.Sprintf("ann-col-%d", i))).
					Size(20, 20).Radius(10).
					Background(myui.RGB(sw.R, sw.G, sw.B)).
					Cursor(myui.CursorPointer)
				if sel {
					dot.Border(2.2, ColorAccentCyan)
				} else {
					dot.Border(1, ColorPillBorder)
				}
				if dot.Clicked() {
					a.annotateUI.ColorIdx = i
					if idx := a.annotateUI.SelectedIdx; idx >= 0 && idx < len(a.Annotations.Items) {
						a.Annotations.RecordSnapshot()
						a.Annotations.Items[idx].Color = sw
					}
				}
			}

			myui.Spacer(c)

			for i, lbl := range []string{"S", "M", "L"} {
				i, lbl := i, lbl
				sel := a.annotateUI.StrokeStep == i
				sb := myui.Box(c.Key("ann-sz-"+lbl)).
					Size(24, 24).Center().
					Cursor(myui.CursorPointer)
				StyleGlassCard(sb, 12, sel, sb.Hovered())
				fg := ColorTextSecondary
				if sel {
					fg = ColorTextPrimary
				}
				sb.Children(func() {
					myui.Text(c, lbl).FontSize(10.5).Font("monospace").TextColor(fg).SingleLine()
				})
				if sb.Clicked() {
					a.annotateUI.StrokeStep = i
					if idx := a.annotateUI.SelectedIdx; idx >= 0 && idx < len(a.Annotations.Items) {
						a.Annotations.RecordSnapshot()
						a.Annotations.Items[idx].Width = a.annotateUI.strokeWidthNorm()
					}
				}
			}
		})

		myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

		// Undo / Redo / Delete Selected / Clear
		myui.Row(c).FillWidth().Gap(6).Children(func() {
			if microBtn(c, "ann-undo", tr.Undo, false).Clicked() {
				a.Annotations.Undo()
				a.annotateUI.SelectedIdx = -1
			}
			if microBtn(c, "ann-redo", tr.Redo, false).Clicked() {
				a.Annotations.Redo()
				a.annotateUI.SelectedIdx = -1
			}
			if microBtn(c, "ann-clear", tr.Clear, false).Clicked() {
				a.Annotations.Clear()
				a.annotateUI.SelectedIdx = -1
			}
		})

		if a.annotateUI.SelectedIdx >= 0 && a.annotateUI.SelectedIdx < len(a.Annotations.Items) {
			delBtn := microBtn(c, "ann-del-sel", tr.DeleteSelected+" (Del)", true)
			if delBtn.Clicked() {
				a.Annotations.DeleteAt(a.annotateUI.SelectedIdx)
				a.annotateUI.SelectedIdx = -1
				c.Toast(tr.ToastDeletedAnn)
			}
		}

		myui.Text(c, tr.SelectAnnHint).FontSize(11).TextColor(ColorTextMuted)
	})
}

func microBtn(c *myui.Context, key, label string, danger bool) myui.Element {
	b := myui.Box(c.Key(key)).
		Grow(1).Height(30).Center().
		Cursor(myui.CursorPointer).
		Label(label)
	if danger {
		b.Radius(15).Background(myui.RGBA(239, 68, 68, 0.16)).Border(1, myui.RGBA(248, 113, 113, 0.42))
	} else {
		StyleGlassCard(b, 15, false, b.Hovered())
	}
	fg := ColorTextSecondary
	if danger {
		fg = ColorDangerText
	}
	b.Children(func() {
		myui.Text(c, label).FontSize(11).TextColor(fg).SingleLine()
	})
	return b
}

// buildAnnotateStageView renders all annotations (including genuine live block-sampled Mosaic!)
// aligned accurately to the active crop window, and handles drawing/selection/moving when in EditTabAnnotate.
func (a *AppUI) buildAnnotateStageView(c *myui.Context, dst myui.Rect, asset *decoder.Asset) {
	if asset == nil || dst.W <= 2 || dst.H <= 2 || a.CompareHoldActive {
		return
	}
	interactive := a.State.Mode == app.ModeQuickEdit && a.State.EditTab == app.EditTabAnnotate
	if !interactive && len(a.Annotations.Items) == 0 {
		return
	}

	// Active crop mapping: inside EditTabCrop dst is FullCrop; everywhere else dst frames a.Recipe.Crop!
	visCrop := editor.FullCrop()
	if a.isCropAppliedOnStage() {
		visCrop = a.Recipe.Crop
		visCrop.Clamp()
	}

	toNorm := func(x, y float32) (float64, float64) {
		tx := clampF64(float64((x-dst.X)/dst.W), 0, 1)
		ty := clampF64(float64((y-dst.Y)/dst.H), 0, 1)
		return visCrop.Left + tx*visCrop.Width(), visCrop.Top + ty*visCrop.Height()
	}
	toLocalScr := func(nx, ny float64) (float32, float32) {
		tx := (nx - visCrop.Left) / visCrop.Width()
		ty := (ny - visCrop.Top) / visCrop.Height()
		return dst.X + float32(tx)*dst.W, dst.Y + float32(ty)*dst.H
	}

	hitExisting := func(lx, ly float32) int {
		for i := len(a.Annotations.Items) - 1; i >= 0; i-- {
			it := a.Annotations.Items[i]
			x0, y0 := toLocalScr(it.X0, it.Y0)
			x1, y1 := toLocalScr(it.X1, it.Y1)
			minX, maxX := min(x0, x1), max(x0, x1)
			minY, maxY := min(y0, y1), max(y0, y1)
			switch it.Kind {
			case editor.AnnotateArrow:
				if segDist(lx, ly, x0, y0, x1, y1) <= 10 {
					return i
				}
			case editor.AnnotateRect, editor.AnnotateEllipse:
				// Near border
				if lx >= minX-8 && lx <= maxX+8 && ly >= minY-8 && ly <= maxY+8 {
					inInterior := lx > minX+8 && lx < maxX-8 && ly > minY+8 && ly < maxY-8
					if !inInterior {
						return i
					}
				}
			case editor.AnnotateMosaic:
				if lx >= minX-4 && lx <= maxX+4 && ly >= minY-4 && ly <= maxY+4 {
					return i
				}
			case editor.AnnotateHighlighter:
				for j := 1; j < len(it.Points); j++ {
					px0, py0 := toLocalScr(it.Points[j-1][0], it.Points[j-1][1])
					px1, py1 := toLocalScr(it.Points[j][0], it.Points[j][1])
					if segDist(lx, ly, px0, py0, px1, py1) <= 12 {
						return i
					}
				}
			}
		}
		return -1
	}

	layer := myui.Box(c.Key("annotate-stage-layer")).Absolute().Fill()
	if !interactive {
		layer.PassThrough()
	} else {
		if a.annotateUI.moving {
			layer.Cursor(myui.CursorMove)
		} else {
			layer.Cursor(myui.CursorCrosshair)
		}
		layer.HitTest(func(x, y float32, r myui.Rect) bool {
			if a.annotateUI.drawing || a.annotateUI.moving {
				return true
			}
			return x >= r.X+dst.X && x <= r.X+dst.X+dst.W && y >= r.Y+dst.Y && y <= r.Y+dst.Y+dst.H
		})

		layer.HandleInput(func(ev myui.InputEvent) bool {
			switch ev.Kind {
			case myui.InputPointerDown:
				if ev.Button != 0 {
					return false
				}
				nx, ny := toNorm(ev.X, ev.Y)
				// Clicking an existing annotation selects & starts moving it!
				if hitIdx := hitExisting(ev.X, ev.Y); hitIdx >= 0 {
					a.annotateUI.SelectedIdx = hitIdx
					a.annotateUI.moving = true
					a.annotateUI.moveRecorded = false
					a.annotateUI.moveLastNX = nx
					a.annotateUI.moveLastNY = ny
					return true
				}

				a.annotateUI.SelectedIdx = -1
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
				if a.annotateUI.moving {
					idx := a.annotateUI.SelectedIdx
					if idx < 0 || idx >= len(a.Annotations.Items) {
						a.annotateUI.moving = false
						return false
					}
					nx, ny := toNorm(ev.X, ev.Y)
					dx, dy := nx-a.annotateUI.moveLastNX, ny-a.annotateUI.moveLastNY
					if math.Hypot(dx, dy) > 0.001 {
						if !a.annotateUI.moveRecorded {
							a.Annotations.RecordSnapshot()
							a.annotateUI.moveRecorded = true
						}
						a.Annotations.Items[idx].MoveBy(dx, dy)
						a.annotateUI.moveLastNX = nx
						a.annotateUI.moveLastNY = ny
					}
					return true
				}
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
				if a.annotateUI.moving {
					a.annotateUI.moving = false
					return true
				}
				if !a.annotateUI.drawing {
					return false
				}
				a.annotateUI.drawing = false
				if !ev.Canceled {
					d := a.annotateUI.draft
					sx0, sy0 := toLocalScr(d.X0, d.Y0)
					sx1, sy1 := toLocalScr(d.X1, d.Y1)
					span := math.Hypot(float64(sx1-sx0), float64(sy1-sy0))
					if span >= 4 || len(d.Points) >= 3 {
						a.Annotations.Push(d)
						a.annotateUI.SelectedIdx = len(a.Annotations.Items) - 1
					}
				}
				return true
			}
			return false
		})
	}

	rot90 := a.State.Viewport.Rotation90
	rec := a.Recipe
	rawAspect := float64(max(asset.Width, 1)) / float64(max(asset.Height, 1))
	if rot90 == 90 || rot90 == 270 {
		rawAspect = 1.0 / rawAspect
	}

	layer.Draw(func(p *myui.Painter, r myui.Rect) {
		clipBox := myui.Rect{X: r.X + dst.X, Y: r.Y + dst.Y, W: dst.W, H: dst.H}
		p.Clip(clipBox, 0, func() {
			for i, item := range a.Annotations.Items {
				selected := interactive && i == a.annotateUI.SelectedIdx
				paintAnnotationLive(p, clipBox, visCrop, item, asset.Thumb, rec, rot90, rawAspect, selected)
			}
			if a.annotateUI.drawing {
				paintAnnotationLive(p, clipBox, visCrop, a.annotateUI.draft, asset.Thumb, rec, rot90, rawAspect, false)
			}
		})
	})
}

func paintAnnotationLive(
	p *myui.Painter,
	box myui.Rect,
	visCrop editor.CropRect,
	ann editor.Annotation,
	thumb *image.NRGBA,
	rec editor.Recipe,
	rot90 int,
	fullAspect float64,
	selected bool,
) {
	cw := visCrop.Width()
	ch := visCrop.Height()
	toScr := func(nx, ny float64) (float32, float32) {
		tx := (nx - visCrop.Left) / cw
		ty := (ny - visCrop.Top) / ch
		return box.X + float32(tx)*box.W, box.Y + float32(ty)*box.H
	}
	base := float32(math.Min(float64(box.W)/cw, float64(box.H)/ch))
	strokeW := max(float32(ann.Width)*base, 2.0)
	col := myui.RGBA(ann.Color.R, ann.Color.G, ann.Color.B, float32(ann.Color.A)/255.0)

	x0, y0 := toScr(math.Min(ann.X0, ann.X1), math.Min(ann.Y0, ann.Y1))
	x1, y1 := toScr(math.Max(ann.X0, ann.X1), math.Max(ann.Y0, ann.Y1))

	switch ann.Kind {
	case editor.AnnotateMosaic:
		rect := myui.Rect{X: x0, Y: y0, W: max(x1-x0, 1), H: max(y1-y0, 1)}
		mult := float32(2.2)
		if ann.Width > 0 {
			mult = float32(ann.Width * 250.0)
		}
		cell := clamp32F(base*0.008*mult, 8, 28)
		if thumb != nil && thumb.Bounds().Dx() > 0 && thumb.Bounds().Dy() > 0 {
			// Real live pixel-sampled Mosaic matching oriented + flipped + straightened + graded image!
			drawLiveSampledMosaic(p, box, visCrop, rect, cell, thumb, rec, rot90, fullAspect)
		} else {
			p.Fill(rect, myui.RGBA(24, 28, 36, 0.85), 4)
		}
		if selected {
			p.Stroke(rect, ColorAccentCyan, 4, 1.8)
		} else {
			p.Stroke(rect, myui.RGBA(255, 255, 255, 0.28), 4, 1)
		}

	case editor.AnnotateRect:
		rect := myui.Rect{X: x0, Y: y0, W: max(x1-x0, 1), H: max(y1-y0, 1)}
		p.Stroke(rect, col, 6, strokeW)

	case editor.AnnotateEllipse:
		cx := (x0 + x1) * 0.5
		cy := (y0 + y1) * 0.5
		rx := max((x1-x0)*0.5, 1)
		ry := max((y1-y0)*0.5, 1)
		ep := &myui.Path{}
		const segs = 56
		for i := 0; i <= segs; i++ {
			ang := (float64(i) / float64(segs)) * 2.0 * math.Pi
			px := cx + rx*float32(math.Cos(ang))
			py := cy + ry*float32(math.Sin(ang))
			if i == 0 {
				ep.MoveTo(px, py)
			} else {
				ep.LineTo(px, py)
			}
		}
		ep.Close()
		p.StrokePath(ep, strokeW, col)

	case editor.AnnotateArrow:
		ax0, ay0 := toScr(ann.X0, ann.Y0)
		ax1, ay1 := toScr(ann.X1, ann.Y1)
		shaft := (&myui.Path{}).MoveTo(ax0, ay0).LineTo(ax1, ay1).Cap(myui.RoundCap)
		p.StrokePath(shaft, strokeW, col)
		ang := math.Atan2(float64(ay1-ay0), float64(ax1-ax0))
		headLen := math.Max(14.0, float64(strokeW)*4.0)
		hx0 := ax1 + float32(headLen*math.Cos(ang+2.62))
		hy0 := ay1 + float32(headLen*math.Sin(ang+2.62))
		hx1 := ax1 + float32(headLen*math.Cos(ang-2.62))
		hy1 := ay1 + float32(headLen*math.Sin(ang-2.62))
		head := (&myui.Path{}).MoveTo(hx0, hy0).LineTo(ax1, ay1).LineTo(hx1, hy1).Cap(myui.RoundCap).Join(myui.RoundJoin)
		p.StrokePath(head, strokeW, col)

	case editor.AnnotateHighlighter:
		hlCol := myui.RGBA(ann.Color.R, ann.Color.G, ann.Color.B, 0.42)
		hlW := max(strokeW*2.6, 10)
		if len(ann.Points) >= 2 {
			path := (&myui.Path{}).Cap(myui.RoundCap).Join(myui.RoundJoin)
			for i, pt := range ann.Points {
				px, py := toScr(pt[0], pt[1])
				if i == 0 {
					path.MoveTo(px, py)
				} else {
					path.LineTo(px, py)
				}
			}
			p.StrokePath(path, hlW, hlCol)
		} else {
			ax0, ay0 := toScr(ann.X0, ann.Y0)
			ax1, ay1 := toScr(ann.X1, ann.Y1)
			seg := (&myui.Path{}).MoveTo(ax0, ay0).LineTo(ax1, ay1).Cap(myui.RoundCap)
			p.StrokePath(seg, hlW, hlCol)
		}
	}

	// Selection handles around active selected annotation
	if selected && ann.Kind != editor.AnnotateMosaic {
		pad := float32(6)
		selRect := myui.Rect{X: x0 - pad, Y: y0 - pad, W: max(x1-x0, 2) + pad*2, H: max(y1-y0, 2) + pad*2}
		p.Stroke(selRect, ColorAccentCyan, 6, 1.2)
		for _, pt := range [][2]float32{
			{selRect.X, selRect.Y},
			{selRect.X + selRect.W, selRect.Y},
			{selRect.X, selRect.Y + selRect.H},
			{selRect.X + selRect.W, selRect.Y + selRect.H},
		} {
			p.Fill(myui.Rect{X: pt[0] - 3.5, Y: pt[1] - 3.5, W: 7, H: 7}, ColorTextPrimary, 3.5)
			p.Stroke(myui.Rect{X: pt[0] - 3.5, Y: pt[1] - 3.5, W: 7, H: 7}, ColorAccentCyan, 3.5, 1.2)
		}
	}
}

func drawLiveSampledMosaic(
	p *myui.Painter,
	box myui.Rect,
	visCrop editor.CropRect,
	rect myui.Rect,
	cell float32,
	thumb *image.NRGBA,
	rec editor.Recipe,
	rot90 int,
	fullAspect float64,
) {
	tw := thumb.Bounds().Dx()
	th := thumb.Bounds().Dy()
	rotSteps := (((rot90 % 360) + 360) % 360) / 90
	autoZoom := editor.StraightenZoom(rec.StraightenDeg, fullAspect)
	invZoom := 1.0 / math.Max(autoZoom, 1.0)
	rad := -rec.StraightenDeg * math.Pi / 180.0
	hasStr := math.Abs(rec.StraightenDeg) > 0.005
	cs, sn := math.Cos(rad), math.Sin(rad)
	hasGrade := rec.HasColorEdits()

	p.Clip(rect, 4, func() {
		for py := rect.Y; py < rect.Y+rect.H; py += cell {
			h := min(cell, rect.Y+rect.H-py)
			cy := py + h*0.5
			ty := float64((cy - box.Y) / max(box.H, 1))
			v := visCrop.Top + ty*visCrop.Height()

			for px := rect.X; px < rect.X+rect.W; px += cell {
				w := min(cell, rect.X+rect.W-px)
				cx := px + w*0.5
				tx := float64((cx - box.X) / max(box.W, 1))
				u := visCrop.Left + tx*visCrop.Width()

				su, sv := u, v
				if hasStr {
					dx := (su - 0.5) * fullAspect * invZoom
					dy := (sv - 0.5) * invZoom
					rx := dx*cs - dy*sn
					ry := dx*sn + dy*cs
					su = rx/fullAspect + 0.5
					sv = ry + 0.5
				}
				if rec.FlipH {
					su = 1.0 - su
				}
				if rec.FlipV {
					sv = 1.0 - sv
				}
				var srcU, srcV float64
				switch rotSteps {
				case 1:
					srcU, srcV = sv, 1.0-su
				case 2:
					srcU, srcV = 1.0-su, 1.0-sv
				case 3:
					srcU, srcV = 1.0-sv, su
				default:
					srcU, srcV = su, sv
				}
				ix := clampIntUI(int(srcU*float64(tw)), 0, tw-1)
				iy := clampIntUI(int(srcV*float64(th)), 0, th-1)
				c := thumb.NRGBAAt(thumb.Bounds().Min.X+ix, thumb.Bounds().Min.Y+iy)
				r8, g8, b8 := c.R, c.G, c.B
				if hasGrade {
					rf, gf, bf := editor.EvalGradeSRGB(float64(r8)/255.0, float64(g8)/255.0, float64(b8)/255.0, rec)
					r8 = uint8(math.Round(clampF64(rf, 0, 1) * 255))
					g8 = uint8(math.Round(clampF64(gf, 0, 1) * 255))
					b8 = uint8(math.Round(clampF64(bf, 0, 1) * 255))
				}
				p.Fill(myui.Rect{X: px, Y: py, W: w + 0.4, H: h + 0.4}, myui.RGB(r8, g8, b8), 0)
			}
		}
	})
}

func segDist(px, py, x0, y0, x1, y1 float32) float32 {
	dx, dy := x1-x0, y1-y0
	l2 := dx*dx + dy*dy
	if l2 < 1e-4 {
		return dist2D(px, py, x0, y0)
	}
	t := clamp01F32(((px-x0)*dx + (py-y0)*dy) / l2)
	return dist2D(px, py, x0+t*dx, y0+t*dy)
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

func clamp32F(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampIntUI(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
