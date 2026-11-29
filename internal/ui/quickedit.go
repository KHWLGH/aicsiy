package ui

import (
	"fmt"
	"math"

	"aicsiy/internal/app"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"

	"github.com/egoist/mygo/plugins/glass"
	myui "github.com/egoist/mygo/ui"
)

// CropDragState tracks active dragging of a crop handle or the split-compare curtain.
type CropDragState struct {
	handle     string // "", "tl", "tr", "bl", "br", "move", "split"
	startX     float32
	startY     float32
	startCrop  editor.CropRect
	startSplit float64
}

// buildQuickEditDockView renders the bottom Quick Edit dock (Fig. 2):
// [Crop] [Rotate 90°]   [ Semicircular Straighten Dial ]   [Annotate] [Compare]
func (a *AppUI) buildQuickEditDockView(c *myui.Context, stageW, stageH, imgW, imgH float32, insets app.SafeInsets) {
	st := a.State
	tr := a.tr()

	wrap := myui.Row(c.Key("quickedit-dock-wrap")).
		Absolute().Bottom(12).Left(0).Right(0).
		Justify(myui.Center).AlignItems(myui.End).
		Gap(18).
		PassThrough()

	wrap.Children(func() {
		// Left circular tool pair (Crop + Rotate 90°)
		leftGroup := glass.NewGroup(c.Key("qe-left-group"))
		leftGroup.Radius = 21
		leftGroup.Style = glass.Regular
		leftGroup.Clarity = 0.25
		leftGroup.Gap(12).AlignItems(myui.End).Children(func() {
			if quickToolCircle(c, "qe-crop", IconCrop, tr.CropTool, a.Recipe.CropActive).Clicked() {
				a.Recipe.CropActive = !a.Recipe.CropActive
				if a.Recipe.CropActive {
					a.Recipe.AnnotateActive = false
				}
			}
			if quickToolCircle(c, "qe-rot90", IconRotate, tr.Rotate90Tool, st.Viewport.Rotation90 != 0).Clicked() {
				st.Viewport.RotateCW()
				a.Recipe.Crop = a.Recipe.Crop.RotateCW()
			}
		})

		// Center semicircular magnetic straighten dial (-15° ~ +15°)
		a.buildStraightenDial(c)

		// Right circular tool pair (Annotate + Compare)
		rightGroup := glass.NewGroup(c.Key("qe-right-group"))
		rightGroup.Radius = 21
		rightGroup.Style = glass.Regular
		rightGroup.Clarity = 0.25
		rightGroup.Gap(12).AlignItems(myui.End).Children(func() {
			if quickToolCircle(c, "qe-annotate", IconAnnotate, tr.AnnotateTool, a.Recipe.AnnotateActive).Clicked() {
				a.Recipe.AnnotateActive = !a.Recipe.AnnotateActive
				if a.Recipe.AnnotateActive {
					a.Recipe.CropActive = false
				}
			}
			if quickToolCircle(c, "qe-compare", IconCompare, tr.CompareTool, a.Recipe.SplitCompare).Clicked() {
				a.Recipe.SplitCompare = !a.Recipe.SplitCompare
			}
		})
	})
}

func quickToolCircle(c *myui.Context, key string, ico *myui.SVG, caption string, active bool) myui.Element {
	col := myui.Column(c.Key(key)).
		Gap(5).AlignItems(myui.Center).
		Cursor(myui.CursorPointer).
		Label(caption)
	hovered := col.Hovered()

	col.Children(func() {
		mat := PillGlass(true)
		fg := ColorTextPrimary
		if active {
			mat = AccentGlass()
			fg = ColorAccentCyan
		}
		circle := myui.Box(c).
			Size(42, 42).Radius(21).Center().
			Material(mat).
			Shadow(0, 8, 22, 0, ColorPillShadow)
		if active {
			circle.Border(1.2, myui.RGBA(56, 189, 248, 0.65))
		} else if hovered {
			circle.Background(ColorPillHover)
		}
		circle.Children(func() {
			myui.Icon(c, ico).Size(17, 17).TextColor(fg)
		})
		capColor := ColorTextSecondary
		if active {
			capColor = ColorAccentCyan
		}
		myui.Text(c, caption).FontSize(10.5).TextColor(capColor).SingleLine()
	})
	return col
}

// buildQuickEditDrawerView renders the right Quick Edit drawer matching Blueprint Fig. 2:
// Aspect (Free / 16:9 / 1:1 / 4:3) + Adjustments (Exposure, Contrast, Warmth) + Reset / Save Copy.
func (a *AppUI) buildQuickEditDrawerView(c *myui.Context, _ float32) {
	st := a.State
	tr := a.tr()
	_, asset, _ := st.CurrentAsset()
	var imgW, imgH float64 = 1600, 900
	if asset != nil {
		ew, eh := st.Viewport.EffectiveSize(float32(asset.Width), float32(asset.Height))
		imgW, imgH = float64(ew), float64(eh)
	}

	myui.Column(c.Key("qe-drawer-col")).Grow(1).FillWidth().Padding(4, 16, 16, 16).Gap(16).Children(func() {
		// 1. Aspect Ratio Segmented Capsules
		myui.Column(c).FillWidth().Gap(8).Children(func() {
			myui.Text(c, tr.AspectHeading).FontSize(12).FontWeight(600).TextColor(ColorTextSecondary)

			segRow := myui.Row(c.Key("aspect-seg")).
				FillWidth().Height(36).Padding(3).Gap(3).
				Radius(18).
				Background(ColorCardBg).
				Border(1, ColorCardBorder)

			presets := []struct {
				preset editor.AspectPreset
				key    string
				label  string
			}{
				{editor.AspectFree, "free", tr.AspectFree},
				{editor.Aspect16x9, "16x9", "16:9"},
				{editor.Aspect1x1, "1x1", "1:1"},
				{editor.Aspect4x3, "4x3", "4:3"},
			}

			segRow.Children(func() {
				for _, item := range presets {
					item := item
					active := a.Recipe.Aspect == item.preset
					seg := myui.Box(c.Key("asp-"+item.key)).
						Grow(1).FillHeight().Radius(15).Center().
						Cursor(myui.CursorPointer).
						Label(item.label)
					fg := ColorTextSecondary
					if active {
						seg.Background(ColorPillActive).Border(1, ColorPillBorder)
						fg = ColorTextPrimary
					} else if seg.Hovered() {
						seg.Background(ColorPillHover)
						fg = ColorTextPrimary
					}
					seg.Children(func() {
						t := myui.Text(c, item.label).FontSize(11.5).TextColor(fg).SingleLine()
						if active {
							t.FontWeight(600)
						}
					})
					if seg.Clicked() {
						a.Recipe.Aspect = item.preset
						a.Recipe.CropActive = true
						a.Recipe.AnnotateActive = false
						a.Recipe.Crop = editor.FitCropToAspect(imgW, imgH, item.preset.Ratio())
					}
				}
			})
		})

		myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

		// 2. Adjustments (Exposure, Contrast, Warmth)
		myui.Column(c).FillWidth().Gap(16).Children(func() {
			myui.Text(c, tr.AdjustHeading).FontSize(12).FontWeight(600).TextColor(ColorTextSecondary)

			darkroomSlider(c, "sl-exposure", tr.Exposure, tr.SliderResetTip, &a.Recipe.Exposure, -2.0, 2.0, func(v float64) string {
				if math.Abs(v) < 0.05 {
					return "0.0"
				}
				if v > 0 {
					return fmt.Sprintf("+%.1f", v)
				}
				return fmt.Sprintf("%.1f", v)
			})

			darkroomSlider(c, "sl-contrast", tr.Contrast, tr.SliderResetTip, &a.Recipe.Contrast, -50, 50, func(v float64) string {
				iv := int(math.Round(v))
				if iv > 0 {
					return fmt.Sprintf("+%d", iv)
				}
				return fmt.Sprintf("%d", iv)
			})

			darkroomSlider(c, "sl-warmth", tr.Warmth, tr.SliderResetTip, &a.Recipe.Warmth, -50, 50, func(v float64) string {
				iv := int(math.Round(v))
				if iv > 0 {
					return fmt.Sprintf("+%d", iv)
				}
				return fmt.Sprintf("%d", iv)
			})
		})

		// Optional Annotation sub-controls when Annotate mode is active
		if a.Recipe.AnnotateActive && a.buildAnnotatePanel != nil {
			myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
			a.buildAnnotatePanel(c)
		}

		// Push Reset / Save Copy cleanly to bottom of drawer (matches Fig. 2)
		myui.Spacer(c)

		// 3. Bottom Footer: [Reset]  [Save Copy ⌘S] — unified full pill radii
		modified := a.Recipe.IsModified() || st.Viewport.Rotation90 != 0 || a.hasAnnotations()
		myui.Row(c.Key("qe-footer")).FillWidth().Gap(8).AlignItems(myui.Center).Children(func() {
			resetBtn := myui.Box(c.Key("qe-reset")).
				Height(36).Padding(0, 14).Radius(18).Center().
				Background(ColorCardBg).
				Border(1, ColorCardBorder).
				Cursor(myui.CursorPointer).
				Label(tr.Reset)
			resetColor := ColorTextMuted
			if modified {
				resetColor = ColorTextPrimary
				if resetBtn.Hovered() {
					resetBtn.Background(ColorPillHover).Border(1, ColorPillBorder)
				}
			}
			resetBtn.Children(func() {
				myui.Text(c, tr.Reset).FontSize(12.5).FontWeight(500).TextColor(resetColor).SingleLine()
			})
			if resetBtn.Clicked() && modified {
				a.Recipe.Reset()
				st.Viewport.Rotation90 = 0
				a.clearAnnotations()
				c.Toast(tr.ToastResetEdits)
			}

			saveBtn := myui.Row(c.Key("qe-save-copy")).
				Grow(1).Height(36).Padding(0, 14).Gap(6).
				Center().Radius(18).
				Material(AccentGlass()).
				Cursor(myui.CursorPointer).
				Label(tr.SaveCopy)
			saveBtn.Children(func() {
				myui.Text(c, tr.SaveCopy).FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).SingleLine()
				myui.Text(c, cmdKeySymbol()+"S").FontSize(11).Font("monospace").TextColor(ColorAccentCyan).SingleLine()
			})
			if saveBtn.Clicked() && a.onSaveShortcut != nil {
				a.onSaveShortcut(c)
			}
		})
	})
}

func darkroomSlider(c *myui.Context, key, label, resetTip string, value *float64, lo, hi float64, format func(float64) string) {
	col := myui.Column(c.Key(key)).FillWidth().Gap(7)
	col.Children(func() {
		// Header row: Label + tabular numeric readout (double-click resets to 0)
		hdr := myui.Row(c.Key(key + "-hdr")).FillWidth().AlignItems(myui.Center).Cursor(myui.CursorPointer).
			Tooltip(resetTip)
		hdr.Children(func() {
			myui.Text(c, label).FontSize(12.5).TextColor(ColorTextPrimary).SingleLine()
			myui.Spacer(c)
			valColor := ColorTextSecondary
			if math.Abs(*value) > 0.01 {
				valColor = ColorAccentCyan
			}
			myui.Text(c, format(*value)).FontSize(12).Font("monospace").FontFeatures("tnum").TextColor(valColor).SingleLine()
		})
		if hdr.DoubleClicked() {
			*value = 0
		}

		// Custom tactile zero-centered darkroom track using MyGo SliderBase (Padding aligns hit range to thumb track)
		sl := myui.SliderBase(c.Key(key+"-base"), value, lo, hi).
			FillWidth().Height(22).Padding(0, 7).
			Cursor(myui.CursorPointer).
			Label(label)
		if sl.DoubleClicked() {
			*value = 0
		}
		hovered := sl.Hovered() || sl.Pressed()
		sl.Draw(func(p *myui.Painter, r myui.Rect) {
			midY := r.Y + r.H/2
			trackH := float32(3.5)
			pad := float32(7)
			trackW := max(r.W-2*pad, 1)
			trackX := r.X + pad

			// Base dark track
			p.Fill(myui.Rect{X: trackX, Y: midY - trackH/2, W: trackW, H: trackH}, myui.RGBA(255, 255, 255, 0.14), trackH/2)

			// Zero center notch
			zeroT := float32((0 - lo) / (hi - lo))
			zeroX := trackX + zeroT*trackW
			p.Fill(myui.Rect{X: zeroX - 0.75, Y: midY - 4.5, W: 1.5, H: 9}, myui.RGBA(255, 255, 255, 0.28), 0.75)

			// Active cyan fill from zero to thumb
			valT := float32((*value - lo) / (hi - lo))
			thumbX := trackX + valT*trackW
			fillLeft := min(zeroX, thumbX)
			fillRight := max(zeroX, thumbX)
			if fillRight-fillLeft > 0.5 {
				p.Fill(myui.Rect{X: fillLeft, Y: midY - trackH/2, W: fillRight - fillLeft, H: trackH}, ColorAccentCyan, trackH/2)
			}

			// Crisp luminous thumb knob
			knobR := float32(6.5)
			if hovered {
				knobR = 7.5
				p.Fill(myui.Rect{X: thumbX - knobR - 3, Y: midY - knobR - 3, W: (knobR + 3) * 2, H: (knobR + 3) * 2}, ColorAccentSoft, knobR+3)
			}
			p.Fill(myui.Rect{X: thumbX - knobR, Y: midY - knobR, W: knobR * 2, H: knobR * 2}, ColorTextPrimary, knobR)
			p.Stroke(myui.Rect{X: thumbX - knobR, Y: midY - knobR, W: knobR * 2, H: knobR * 2}, myui.RGBA(0, 0, 0, 0.35), knobR, 1)
		})
	})
}

// buildQuickEditStageOverlay renders the crisp white corner-bracket Crop frame (Fig. 2)
// and draggable vertical Split Compare curtain directly over the displayed image.
func (a *AppUI) buildQuickEditStageOverlay(c *myui.Context, stageW, stageH float32, dst myui.Rect, asset *decoder.Asset) {
	if asset == nil || dst.W <= 2 || dst.H <= 2 {
		return
	}
	if a.State.Mode != app.ModeQuickEdit {
		if a.buildAnnotateStage != nil && len(a.Annotations.Items) > 0 {
			a.buildAnnotateStage(c, dst, asset)
		}
		return
	}

	// 1. Interactive Crop Frame with iconic white L-brackets + 4 corners + 4 edges + interior drag
	if a.Recipe.CropActive && !a.Recipe.AnnotateActive && !a.CompareHoldActive {
		cr := a.Recipe.Crop
		cx0 := dst.X + float32(cr.Left)*dst.W
		cy0 := dst.Y + float32(cr.Top)*dst.H
		cx1 := dst.X + float32(cr.Right)*dst.W
		cy1 := dst.Y + float32(cr.Bottom)*dst.H

		cropLayer := myui.Box(c.Key("crop-overlay")).Absolute().Fill()
		cropLayer.HitTest(func(x, y float32, r myui.Rect) bool {
			if a.cropDrag.handle != "" && a.cropDrag.handle != "split" {
				return true
			}
			// Translate window coordinates to stage-local coordinates
			lx, ly := x-r.X, y-r.Y
			const hitR = float32(20)
			const edgePad = float32(12)
			if dist2D(lx, ly, cx0, cy0) <= hitR ||
				dist2D(lx, ly, cx1, cy0) <= hitR ||
				dist2D(lx, ly, cx0, cy1) <= hitR ||
				dist2D(lx, ly, cx1, cy1) <= hitR {
				return true
			}
			if (math.Abs(float64(lx-cx0)) <= float64(edgePad) || math.Abs(float64(lx-cx1)) <= float64(edgePad)) && ly >= cy0 && ly <= cy1 {
				return true
			}
			if (math.Abs(float64(ly-cy0)) <= float64(edgePad) || math.Abs(float64(ly-cy1)) <= float64(edgePad)) && lx >= cx0 && lx <= cx1 {
				return true
			}
			// Interior moves the crop window only when actually cropped
			if !cr.IsFull() && lx >= cx0 && lx <= cx1 && ly >= cy0 && ly <= cy1 {
				return true
			}
			return false
		})

		cropLayer.HandleInput(func(ev myui.InputEvent) bool {
			switch ev.Kind {
			case myui.InputPointerDown:
				if ev.Button != 0 {
					return false
				}
				const hitR = float32(20)
				const edgePad = float32(12)
				switch {
				case dist2D(ev.X, ev.Y, cx0, cy0) <= hitR:
					a.cropDrag.handle = "tl"
				case dist2D(ev.X, ev.Y, cx1, cy0) <= hitR:
					a.cropDrag.handle = "tr"
				case dist2D(ev.X, ev.Y, cx0, cy1) <= hitR:
					a.cropDrag.handle = "bl"
				case dist2D(ev.X, ev.Y, cx1, cy1) <= hitR:
					a.cropDrag.handle = "br"
				case math.Abs(float64(ev.X-cx0)) <= float64(edgePad) && ev.Y >= cy0 && ev.Y <= cy1:
					a.cropDrag.handle = "l"
				case math.Abs(float64(ev.X-cx1)) <= float64(edgePad) && ev.Y >= cy0 && ev.Y <= cy1:
					a.cropDrag.handle = "r"
				case math.Abs(float64(ev.Y-cy0)) <= float64(edgePad) && ev.X >= cx0 && ev.X <= cx1:
					a.cropDrag.handle = "t"
				case math.Abs(float64(ev.Y-cy1)) <= float64(edgePad) && ev.X >= cx0 && ev.X <= cx1:
					a.cropDrag.handle = "b"
				case !cr.IsFull() && ev.X >= cx0 && ev.X <= cx1 && ev.Y >= cy0 && ev.Y <= cy1:
					a.cropDrag.handle = "move"
				default:
					return false
				}
				a.cropDrag.startX = ev.X
				a.cropDrag.startY = ev.Y
				a.cropDrag.startCrop = a.Recipe.Crop
				return true

			case myui.InputPointerMove:
				if a.cropDrag.handle == "" || a.cropDrag.handle == "split" {
					return false
				}
				dx := float64(ev.X-a.cropDrag.startX) / float64(dst.W)
				dy := float64(ev.Y-a.cropDrag.startY) / float64(dst.H)
				next := a.cropDrag.startCrop
				switch a.cropDrag.handle {
				case "tl":
					next.Left += dx
					next.Top += dy
				case "tr":
					next.Right += dx
					next.Top += dy
				case "bl":
					next.Left += dx
					next.Bottom += dy
				case "br":
					next.Right += dx
					next.Bottom += dy
				case "l":
					next.Left += dx
				case "r":
					next.Right += dx
				case "t":
					next.Top += dy
				case "b":
					next.Bottom += dy
				case "move":
					w, h := next.Width(), next.Height()
					nl := next.Left + dx
					nt := next.Top + dy
					if nl < 0 {
						nl = 0
					}
					if nl+w > 1 {
						nl = 1 - w
					}
					if nt < 0 {
						nt = 0
					}
					if nt+h > 1 {
						nt = 1 - h
					}
					next = editor.CropRect{Left: nl, Top: nt, Right: nl + w, Bottom: nt + h}
					a.Recipe.Crop = next
					return true
				}
				a.Recipe.Crop = editor.ConstrainCropResize(next, a.cropDrag.handle, float64(dst.W), float64(dst.H), a.Recipe.Aspect.Ratio())
				return true

			case myui.InputPointerUp:
				if a.cropDrag.handle != "" && a.cropDrag.handle != "split" {
					a.cropDrag.handle = ""
					return true
				}
			}
			return false
		})

		cropLayer.Draw(func(p *myui.Painter, r myui.Rect) {
			x0, y0 := r.X+cx0, r.Y+cy0
			x1, y1 := r.X+cx1, r.Y+cy1
			dx0, dy0 := r.X+dst.X, r.Y+dst.Y
			dx1, dy1 := dx0+dst.W, dy0+dst.H

			// Dimmed outer crop mask over the cropped-out bands of the image
			if y0 > dy0 {
				p.Fill(myui.Rect{X: dx0, Y: dy0, W: dst.W, H: y0 - dy0}, ColorCropMask, 0)
			}
			if dy1 > y1 {
				p.Fill(myui.Rect{X: dx0, Y: y1, W: dst.W, H: dy1 - y1}, ColorCropMask, 0)
			}
			if x0 > dx0 {
				p.Fill(myui.Rect{X: dx0, Y: y0, W: x0 - dx0, H: y1 - y0}, ColorCropMask, 0)
			}
			if dx1 > x1 {
				p.Fill(myui.Rect{X: x1, Y: y0, W: dx1 - x1, H: y1 - y0}, ColorCropMask, 0)
			}

			// Crisp 1px crop perimeter
			p.Stroke(myui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, myui.RGBA(255, 255, 255, 0.42), 0, 1)

			// Subtle rule-of-thirds grid while dragging crop or straightening
			if (a.cropDrag.handle != "" && a.cropDrag.handle != "split") || a.dial.dragging {
				cw, ch := x1-x0, y1-y0
				gridCol := myui.RGBA(255, 255, 255, 0.22)
				p.Line(x0+cw/3, y0, x0+cw/3, y1, 1, gridCol)
				p.Line(x0+2*cw/3, y0, x0+2*cw/3, y1, 1, gridCol)
				p.Line(x0, y0+ch/3, x1, y0+ch/3, 1, gridCol)
				p.Line(x0, y0+2*ch/3, x1, y0+2*ch/3, 1, gridCol)
			}

			// Signature white L-shaped corner brackets using joined paths (zero corner notch!)
			arm := min(float32(20), min((x1-x0)/3, (y1-y0)/3))
			bw := float32(2.8)
			tl := (&myui.Path{}).MoveTo(x0, y0+arm).LineTo(x0, y0).LineTo(x0+arm, y0).Cap(myui.SquareCap).Join(myui.MiterJoin)
			tr := (&myui.Path{}).MoveTo(x1-arm, y0).LineTo(x1, y0).LineTo(x1, y0+arm).Cap(myui.SquareCap).Join(myui.MiterJoin)
			bl := (&myui.Path{}).MoveTo(x0, y1-arm).LineTo(x0, y1).LineTo(x0+arm, y1).Cap(myui.SquareCap).Join(myui.MiterJoin)
			br := (&myui.Path{}).MoveTo(x1-arm, y1).LineTo(x1, y1).LineTo(x1, y1-arm).Cap(myui.SquareCap).Join(myui.MiterJoin)
			p.StrokePath(tl, bw, ColorCropBorder)
			p.StrokePath(tr, bw, ColorCropBorder)
			p.StrokePath(bl, bw, ColorCropBorder)
			p.StrokePath(br, bw, ColorCropBorder)
		})
	}

	// 2. Split Compare draggable curtain overlay (above crop so center divider is always easy to grab)
	if a.Recipe.SplitCompare && !a.CompareHoldActive {
		splitX := dst.X + dst.W*float32(a.Recipe.SplitPos)
		overlay := myui.Box(c.Key("split-overlay")).Absolute().Fill().Cursor(myui.CursorResizeEW)
		overlay.HitTest(func(x, y float32, r myui.Rect) bool {
			if a.cropDrag.handle == "split" {
				return true
			}
			return math.Abs(float64(x-(r.X+splitX))) <= 22 && y >= r.Y+dst.Y && y <= r.Y+dst.Y+dst.H
		})
		overlay.HandleInput(func(ev myui.InputEvent) bool {
			switch ev.Kind {
			case myui.InputPointerDown:
				if ev.Button == 0 {
					a.cropDrag.handle = "split"
					return true
				}
			case myui.InputPointerMove:
				if a.cropDrag.handle == "split" {
					ratio := float64((ev.X - dst.X) / dst.W)
					a.Recipe.SplitPos = clampF64(ratio, 0.05, 0.95)
					return true
				}
			case myui.InputPointerUp:
				if a.cropDrag.handle == "split" {
					a.cropDrag.handle = ""
					return true
				}
			}
			return false
		})
		overlay.Draw(func(p *myui.Painter, r myui.Rect) {
			x := r.X + splitX
			p.Line(x, r.Y+dst.Y, x, r.Y+dst.Y+dst.H, 1.5, myui.RGBA(255, 255, 255, 0.85))
			// Center glass pill handle with crisp vector chevrons (< >)
			hy := r.Y + dst.Y + dst.H/2
			p.Fill(myui.Rect{X: x - 15, Y: hy - 15, W: 30, H: 30}, myui.RGBA(22, 24, 30, 0.88), 15)
			p.Stroke(myui.Rect{X: x - 15, Y: hy - 15, W: 30, H: 30}, myui.RGBA(255, 255, 255, 0.48), 15, 1.2)
			leftChev := (&myui.Path{}).MoveTo(x-3, hy-4).LineTo(x-7, hy).LineTo(x-3, hy+4).Cap(myui.RoundCap).Join(myui.RoundJoin)
			rightChev := (&myui.Path{}).MoveTo(x+3, hy-4).LineTo(x+7, hy).LineTo(x+3, hy+4).Cap(myui.RoundCap).Join(myui.RoundJoin)
			p.StrokePath(leftChev, 1.6, ColorTextPrimary)
			p.StrokePath(rightChev, 1.6, ColorTextPrimary)

			// Crisp micro-badges for Original (left) and Edited (right)
			drawBadge := func(bx, by float32, text string, accent bool) {
				fg := ColorTextPrimary
				if accent {
					fg = ColorAccentCyan
				}
				sp := myui.Span{Text: text, Size: 10.5, Weight: 600, Color: fg}
				tw, th := p.MeasureText(0, sp)
				rect := myui.Rect{X: bx, Y: by, W: tw + 14, H: th + 8}
				p.Fill(rect, myui.RGBA(18, 20, 26, 0.78), rect.H/2)
				p.Stroke(rect, ColorPillBorder, rect.H/2, 1)
				p.RichText(bx+7, by+4, 0, sp)
			}
			tr := a.tr()
			if splitX-dst.X > 76 {
				drawBadge(r.X+dst.X+10, r.Y+dst.Y+10, tr.OriginalBadge, false)
			}
			if (dst.X+dst.W)-splitX > 76 {
				sp := myui.Span{Text: tr.EditedBadgeShort, Size: 10.5, Weight: 600, Color: ColorAccentCyan}
				tw, _ := p.MeasureText(0, sp)
				drawBadge(r.X+dst.X+dst.W-tw-24, r.Y+dst.Y+10, tr.EditedBadgeShort, true)
			}
		})
	}

	// 3. Optional Vector Annotation overlay (Step 8 plugs in here)
	if a.buildAnnotateStage != nil {
		a.buildAnnotateStage(c, dst, asset)
	}
}

func dist2D(x0, y0, x1, y1 float32) float32 {
	return float32(math.Hypot(float64(x0-x1), float64(y0-y1)))
}
