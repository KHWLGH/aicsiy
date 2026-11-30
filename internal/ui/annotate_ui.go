package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"aicsiy/internal/app"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

var annotateSwatches = []color.NRGBA{
	{R: 0xF8, G: 0x71, B: 0x71, A: 255}, // Coral Red
	{R: 0xFB, G: 0xBF, B: 0x24, A: 255}, // Amber Gold
	{R: 0x34, G: 0xD3, B: 0x99, A: 255}, // Emerald
	{R: 0x38, G: 0xBD, B: 0xF8, A: 255}, // Ice Cyan
	{R: 0x60, G: 0xA5, B: 0xFA, A: 255}, // Royal Blue
	{R: 0xC0, G: 0x84, B: 0xFC, A: 255}, // Violet
	{R: 0xFF, G: 0xFF, B: 0xFF, A: 255}, // Pure White
	{R: 0x1E, G: 0x20, B: 0x28, A: 255}, // Obsidian Dark
}

// AnnotateUIState tracks active tool, ink color, stroke size, selection, endpoint resizing, panning, and inline text entry.
type AnnotateUIState struct {
	Tool        editor.AnnotateKind
	ColorIdx    int
	StrokeStep  int // 0=S, 1=M, 2=L
	SelectedIdx int // -1 when none selected

	EditingText bool
	EditingIdx  int // -1 for new text, >=0 when editing existing text item
	TextAnchorX float64
	TextAnchorY float64
	TextDraft   string

	drawing       bool
	moving        bool
	panningCanvas bool
	panLastX      float32
	panLastY      float32
	resizing      string // "", "p0", "p1"
	moveRecorded  bool
	moveLastNX    float64
	moveLastNY    float64
	draft         editor.Annotation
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

// buildAnnotatePanelView renders the dedicated Bottom Dock of the Annotation Workspace (at Bottom(14),
// replacing the Quick Edit dial dock so there is NEVER a second stacked bar under the top bar!).
func (a *AppUI) buildAnnotatePanelView(c *myui.Context) {
	st := a.State
	tr := a.tr()
	if a.annotateUI.SelectedIdx >= len(a.Annotations.Items) {
		a.annotateUI.SelectedIdx = -1
	}

	_, asset, _ := st.CurrentAsset()
	var imgW, imgH float32
	if asset != nil {
		imgW, imgH = a.displayedBaseSize(float32(asset.Width), float32(asset.Height))
	}
	insets := st.ActiveInsets()
	roaming := imgW > 0 && st.Viewport.IsRoaming(st.StageW, st.StageH, imgW, imgH, insets)
	mat := a.pillGlass(false)
	if roaming {
		mat = a.clearStageGlass(false)
	}

	wrap := myui.Row(c.Key("ann-bottom-dock-wrap")).
		Absolute().Bottom(14).Left(14).Right(14).
		Justify(myui.Center).
		PassThrough()

	wrap.Children(func() {
		bar := myui.Row(c.Key("ann-bottom-dock")).
			Height(44).Padding(4, 10).Gap(3).
			AlignItems(myui.Center).
			Radius(22).
			Material(mat)

		tools := []struct {
			kind  editor.AnnotateKind
			key   string
			ico   *myui.SVG
			label string
		}{
			{editor.AnnotateSelect, "select", IconToolSelect, tr.ToolSelect},
			{editor.AnnotateArrow, "arrow", IconToolArrow, tr.ToolArrow},
			{editor.AnnotateLine, "line", IconToolLine, tr.ToolLine},
			{editor.AnnotateRect, "box", IconToolRect, tr.ToolBox},
			{editor.AnnotateEllipse, "ellipse", IconToolEllipse, tr.ToolEllipse},
			{editor.AnnotatePen, "pen", IconToolPen, tr.ToolPen},
			{editor.AnnotateHighlighter, "marker", IconToolMarker, tr.ToolMarker},
			{editor.AnnotateStep, "step", IconToolStep, tr.ToolStep},
			{editor.AnnotateText, "text", IconToolText, tr.ToolText},
			{editor.AnnotateMosaic, "mosaic", IconToolMosaic, tr.ToolMosaic},
		}

		bar.Children(func() {
			for _, item := range tools {
				item := item
				active := a.annotateUI.Tool == item.kind
				btn := myui.Box(c.Key("anntool-" + item.key)).
					Size(32, 32).Center().
					Cursor(myui.CursorPointer).
					Tooltip(item.label).
					Label(item.label)
				StyleMattePill(btn, 16, active, btn.Hovered())
				fg := ColorTextSecondary
				if active {
					fg = ColorAccentBright
				} else if btn.Hovered() {
					fg = ColorTextPrimary
				}
				btn.Children(func() {
					myui.Icon(c, item.ico).Size(15, 15).TextColor(fg)
				})
				if btn.Clicked() {
					a.commitPendingText()
					a.annotateUI.Tool = item.kind
				}
			}

			myui.Box(c).Width(1).Height(18).Margin(0, 5).Background(ColorHairline)

			hasSel := a.annotateUI.SelectedIdx >= 0 && a.annotateUI.SelectedIdx < len(a.Annotations.Items)
			delTip := tr.Clear
			if hasSel {
				delTip = tr.DeleteSelected + " (Del)"
			}
			if annActionIconBtn(c, "ann-clear", IconTrash, delTip, hasSel).Clicked() {
				a.commitPendingText()
				if hasSel {
					a.Annotations.DeleteAt(a.annotateUI.SelectedIdx)
					a.annotateUI.SelectedIdx = -1
				} else {
					a.Annotations.Clear()
				}
			}

			doneBtn := myui.Row(c.Key("ann-done-btn")).
				Height(32).Padding(0, 13).Gap(5).
				AlignItems(myui.Center).Radius(16).
				Background(ColorAccentSoft).
				Border(1, ColorAccentBorder).
				Cursor(myui.CursorPointer).
				Tooltip(tr.DoneAnnotate + " (Esc)").
				Label(tr.DoneAnnotate)
			if doneBtn.Hovered() {
				doneBtn.Background(myui.RGBA(56, 189, 248, 0.24))
			}
			doneBtn.Children(func() {
				myui.Icon(c, IconCheck).Size(13, 13).TextColor(ColorAccentBright)
				myui.Text(c, tr.DoneAnnotate).FontSize(12).FontWeight(600).TextColor(ColorTextPrimary).SingleLine()
			})
			if doneBtn.Clicked() {
				a.commitPendingText()
				st.ExitAnnotate()
			}
		})
	})
}

// buildAnnotateDrawerView renders the dedicated Right Sidebar of the Annotation Workspace:
//   - Canvas Zoom & Pan controls (Fit / 1:1 / - % + / Space+Drag & Wheel Zoom hint)
//   - 8 Curated Ink Color Swatches
//   - Stroke & Mosaic Size Segmented Control (Thin / Medium / Bold)
//   - Live Clickable Annotation Layer List + Export Footer
func (a *AppUI) buildAnnotateDrawerView(c *myui.Context) {
	st := a.State
	tr := a.tr()
	_, asset, _ := st.CurrentAsset()

	var imgW, imgH float32
	if asset != nil {
		imgW, imgH = a.displayedBaseSize(float32(asset.Width), float32(asset.Height))
	}
	insets := st.ActiveInsets()
	pct := 100
	if imgW > 0 && st.StageW > 0 && st.StageH > 0 {
		pct = st.Viewport.Percent(st.StageW, st.StageH, imgW, imgH, insets)
	}
	isActual := !st.Viewport.FitMode && pct == 100

	myui.Column(c.Key("ann-drawer-root")).Grow(1).Shrink(1).MinHeight(0).FillWidth().Children(func() {
		myui.Scroll(c.Key("ann-drawer-scroll")).Grow(1).Shrink(1).MinHeight(0).FillWidth().Children(func() {
			myui.Column(c).FillWidth().Padding(4, 16, 16, 16).Gap(16).Children(func() {
				// 1. Canvas Zoom & Pan Section
				myui.Column(c.Key("ann-sec-zoom")).FillWidth().Gap(8).Children(func() {
					myui.Row(c).FillWidth().AlignItems(myui.Center).Children(func() {
						myui.Text(c, tr.AnnZoomHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)
						myui.Spacer(c)
						myui.Text(c, fmt.Sprintf("%d%%", pct)).FontSize(11).Font("monospace").FontFeatures("tnum").TextColor(ColorAccentBright)
					})

					zTrack := myui.Row(c).FillWidth().Padding(3).Gap(3)
					StyleSegmentedTrack(zTrack, 10)
					zTrack.Children(func() {
						fitBtn := myui.Box(c.Key("ann-side-fit")).Grow(1).Height(26).Center().Cursor(myui.CursorPointer).Label(tr.Fit)
						StyleMattePill(fitBtn, 7, st.Viewport.FitMode, fitBtn.Hovered())
						fitBtn.Children(func() {
							myui.Text(c, tr.Fit).FontSize(11.5).TextColor(ColorTextPrimary).SingleLine()
						})
						if fitBtn.Clicked() {
							st.Viewport.Fit()
						}

						oneBtn := myui.Box(c.Key("ann-side-1x")).Grow(1).Height(26).Center().Cursor(myui.CursorPointer).Label(tr.ActualSize)
						StyleMattePill(oneBtn, 7, isActual, oneBtn.Hovered())
						oneBtn.Children(func() {
							myui.Text(c, tr.ActualSize).FontSize(11.5).TextColor(ColorTextPrimary).SingleLine()
						})
						if oneBtn.Clicked() && imgW > 0 {
							st.Viewport.SetActualSize(-1, -1, st.StageW, st.StageH, imgW, imgH, insets)
						}

						outBtn := myui.Box(c.Key("ann-side-zout")).Width(32).Height(26).Center().Cursor(myui.CursorPointer).Tooltip(tr.ZoomOutTip)
						StyleMattePill(outBtn, 7, false, outBtn.Hovered())
						outBtn.Children(func() { myui.Icon(c, IconMinus).Size(13, 13).TextColor(ColorTextSecondary) })
						if outBtn.Clicked() && imgW > 0 {
							cx, cy := st.Viewport.AnchorCenter(st.StageW, st.StageH, imgW, imgH, insets)
							st.Viewport.ZoomAt(cx, cy, st.StageW, st.StageH, imgW, imgH, 0.8, insets)
						}

						inBtn := myui.Box(c.Key("ann-side-zin")).Width(32).Height(26).Center().Cursor(myui.CursorPointer).Tooltip(tr.ZoomInTip)
						StyleMattePill(inBtn, 7, false, inBtn.Hovered())
						inBtn.Children(func() { myui.Icon(c, IconPlus).Size(13, 13).TextColor(ColorTextSecondary) })
						if inBtn.Clicked() && imgW > 0 {
							cx, cy := st.Viewport.AnchorCenter(st.StageW, st.StageH, imgW, imgH, insets)
							st.Viewport.ZoomAt(cx, cy, st.StageW, st.StageH, imgW, imgH, 1.25, insets)
						}
					})

					myui.Text(c, tr.AnnZoomHint).FontSize(10.5).TextColor(ColorTextMuted)
				})

				myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

				// 2. Ink Color Swatches (8 curated colors)
				myui.Column(c.Key("ann-sec-color")).FillWidth().Gap(8).Children(func() {
					curSw := a.annotateUI.currentColor()
					myui.Row(c).FillWidth().AlignItems(myui.Center).Children(func() {
						myui.Text(c, tr.AnnColorHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)
						myui.Spacer(c)
						myui.Text(c, fmt.Sprintf("#%02X%02X%02X", curSw.R, curSw.G, curSw.B)).FontSize(10.5).Font("monospace").TextColor(ColorTextMuted)
					})

					swatchCard := myui.Row(c).FillWidth().Padding(8, 10).Justify(myui.SpaceBetween).AlignItems(myui.Center)
					StyleMatteCard(swatchCard, 10)
					swatchCard.Children(func() {
						for i, sw := range annotateSwatches {
							i, sw := i, sw
							sel := a.annotateUI.ColorIdx == i
							dot := myui.Box(c.Key(fmt.Sprintf("ann-col-%d", i))).
								Size(22, 22).Radius(11).
								Background(myui.RGB(sw.R, sw.G, sw.B)).
								Cursor(myui.CursorPointer)
							if sel {
								dot.Border(2.4, ColorAccentCyan)
							} else {
								dot.Border(1, myui.RGBA(255, 255, 255, 0.28))
							}
							if dot.Clicked() {
								a.annotateUI.ColorIdx = i
								if idx := a.annotateUI.SelectedIdx; idx >= 0 && idx < len(a.Annotations.Items) {
									a.Annotations.RecordSnapshot()
									a.Annotations.Items[idx].Color = sw
								}
							}
						}
					})
				})

				// 3. Stroke & Mosaic Block Size Segmented Control
				myui.Column(c.Key("ann-sec-size")).FillWidth().Gap(8).Children(func() {
					myui.Text(c, tr.AnnSizeHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)
					szTrack := myui.Row(c).FillWidth().Padding(3).Gap(2)
					StyleSegmentedTrack(szTrack, 10)
					szLabels := []string{tr.SizeThin, tr.SizeMed, tr.SizeBold}
					szKeys := []string{"S", "M", "L"}
					dotRadii := []float32{2.0, 3.4, 4.8}
					szTrack.Children(func() {
						for i := 0; i < 3; i++ {
							i := i
							sel := a.annotateUI.StrokeStep == i
							sb := myui.Row(c.Key("ann-sz-"+szKeys[i])).
								Grow(1).Height(28).Gap(6).Center().
								Cursor(myui.CursorPointer).
								Label(szKeys[i])
							StyleMattePill(sb, 7, sel, sb.Hovered())
							fg := ColorTextSecondary
							if sel {
								fg = ColorTextPrimary
							}
							rDot := dotRadii[i]
							sb.Children(func() {
								myui.Box(c).Size(rDot*2, rDot*2).Radius(rDot).Background(fg)
								myui.Text(c, szLabels[i]).FontSize(11.5).TextColor(fg).SingleLine()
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
				})

				myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

				// 4. Placed Annotation Layers List
				myui.Column(c.Key("ann-sec-layers")).FillWidth().Gap(8).Children(func() {
					count := len(a.Annotations.Items)
					myui.Row(c).FillWidth().AlignItems(myui.Center).Gap(6).Children(func() {
						myui.Text(c, tr.AnnLayersHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)
						if count > 0 {
							myui.Box(c).Padding(1, 6).Radius(8).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Children(func() {
								myui.Text(c, fmt.Sprintf("%d", count)).FontSize(10).Font("monospace").FontFeatures("tnum").TextColor(ColorTextPrimary).SingleLine()
							})
						}
						myui.Spacer(c)
						if count > 0 {
							clrBtn := myui.Box(c.Key("ann-drawer-clear-all")).Height(22).Padding(0, 8).Center().Cursor(myui.CursorPointer).Label(tr.Clear)
							StyleMattePill(clrBtn, 6, false, clrBtn.Hovered())
							clrBtn.Children(func() {
								myui.Text(c, tr.Clear).FontSize(10.5).TextColor(ColorDangerText).SingleLine()
							})
							if clrBtn.Clicked() {
								a.commitPendingText()
								a.Annotations.Clear()
								a.annotateUI.SelectedIdx = -1
							}
						}
					})

					if count == 0 {
						emptyBox := myui.Box(c).FillWidth().Padding(14, 12)
						StyleMatteCard(emptyBox, 10)
						emptyBox.Children(func() {
							myui.Text(c, tr.AnnLayersEmpty).FontSize(11).TextColor(ColorTextMuted)
						})
					} else {
						myui.Column(c).FillWidth().Gap(5).Children(func() {
							for i := count - 1; i >= 0; i-- {
								idx := i
								it := a.Annotations.Items[idx]
								sel := a.annotateUI.SelectedIdx == idx
								kindBadge, detail := a.annotationItemParts(idx, it)
								row := myui.Row(c.Key(fmt.Sprintf("ann-layer-row-%d", idx))).
									FillWidth().Height(32).Padding(0, 9).Gap(7).
									AlignItems(myui.Center).
									Cursor(myui.CursorPointer)
								StyleSubtleBtn(row, 8, sel, row.Hovered())
								row.Children(func() {
									myui.Box(c).Size(9, 9).Radius(4.5).Background(myui.RGB(it.Color.R, it.Color.G, it.Color.B)).Border(1, myui.RGBA(255, 255, 255, 0.35)).Shrink(0)
									myui.Box(c).Padding(1, 5).Radius(4).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Shrink(0).Children(func() {
										myui.Text(c, kindBadge).FontSize(9.5).FontWeight(500).TextColor(ColorTextSecondary).SingleLine()
									})
									myui.Text(c, detail).FontSize(11.5).TextColor(ColorTextPrimary).SingleLine().TruncateMiddle().Grow(1)
									delIco := myui.Box(c.Key(fmt.Sprintf("ann-layer-del-%d", idx))).Size(20, 20).Center().Radius(10).Cursor(myui.CursorPointer)
									if delIco.Hovered() {
										delIco.Background(ColorDangerSoft)
									}
									delIco.Children(func() {
										myui.Icon(c, IconWinClose).Size(10, 10).TextColor(ColorTextSecondary)
									})
									if delIco.Clicked() {
										a.Annotations.DeleteAt(idx)
										if a.annotateUI.SelectedIdx == idx {
											a.annotateUI.SelectedIdx = -1
										} else if a.annotateUI.SelectedIdx > idx {
											a.annotateUI.SelectedIdx--
										}
									}
								})
								if row.Clicked() {
									a.annotateUI.SelectedIdx = idx
								}
							}
						})
					}
				})
			})
		})

		myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

		// Unified Export Footer: [Done] [❐] [Save Copy Ctrl+S]
		myui.Row(c.Key("ann-drawer-footer")).FillWidth().Padding(12, 12, 14, 12).Gap(6).AlignItems(myui.Center).Shrink(0).Children(func() {
			backQEBtn := myui.Row(c.Key("ann-footer-done")).
				Height(36).Padding(0, 10).Center().Shrink(0).
				Cursor(myui.CursorPointer).
				Label(tr.BackToQuickEdit)
			StyleSubtleBtn(backQEBtn, 18, false, backQEBtn.Hovered())
			backQEBtn.Children(func() {
				myui.Text(c, tr.BackToQuickEdit).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary).SingleLine()
			})
			if backQEBtn.Clicked() {
				a.commitPendingText()
				st.ExitAnnotate()
			}

			copyBtn := myui.Box(c.Key("ann-footer-copy")).
				Size(34, 36).Center().Shrink(0).
				Cursor(myui.CursorPointer).
				Tooltip(tr.MenuCopyImage + " (" + cmdKeySymbol() + "C)").
				Label(tr.MenuCopyImage)
			StyleSubtleBtn(copyBtn, 17, false, copyBtn.Hovered())
			copyBtn.Children(func() {
				myui.Icon(c, IconCopy).Size(14, 14).TextColor(ColorTextPrimary)
			})
			if copyBtn.Clicked() && a.onCopyShortcut != nil {
				a.commitPendingText()
				a.onCopyShortcut(c)
			}

			saveBtn := myui.Row(c.Key("ann-footer-save")).
				Grow(1).Height(36).Padding(0, 10).Gap(5).
				Center().Radius(18).
				Background(myui.RGBA(255, 255, 255, 0.16)).
				Border(1, myui.RGBA(255, 255, 255, 0.26)).
				Cursor(myui.CursorPointer).
				Tooltip(tr.SaveOverwriteTip).
				Label(tr.SaveCopy)
			if saveBtn.Hovered() {
				saveBtn.Background(myui.RGBA(255, 255, 255, 0.24)).Border(1, myui.RGBA(255, 255, 255, 0.36))
			}
			saveBtn.Children(func() {
				myui.Text(c, tr.SaveCopy).FontSize(12).FontWeight(600).TextColor(ColorTextPrimary).SingleLine()
				myui.Box(c).Padding(1, 5).Radius(4).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Shrink(0).Children(func() {
					myui.Text(c, cmdKeySymbol()+"S").FontSize(10).Font("monospace").TextColor(ColorTextSecondary).SingleLine()
				})
			})
			if saveBtn.Clicked() && a.onSaveShortcut != nil {
				a.commitPendingText()
				a.onSaveShortcut(c)
			}
		})
	})
}

func (a *AppUI) annotationItemParts(idx int, it editor.Annotation) (badge, detail string) {
	tr := a.tr()
	num := fmt.Sprintf("#%d", idx+1)
	switch it.Kind {
	case editor.AnnotateArrow:
		return tr.ToolArrow, num
	case editor.AnnotateLine:
		return tr.ToolLine, num
	case editor.AnnotateRect:
		return tr.ToolBox, num
	case editor.AnnotateEllipse:
		return tr.ToolEllipse, num
	case editor.AnnotatePen:
		return tr.ToolPen, num
	case editor.AnnotateHighlighter:
		return tr.ToolMarker, num
	case editor.AnnotateStep:
		return tr.ToolStep, fmt.Sprintf("%s (%d)", num, it.StepNum)
	case editor.AnnotateText:
		return tr.ToolText, it.Text
	case editor.AnnotateMosaic:
		return tr.ToolMosaic, num
	default:
		return tr.AnnotateHeading, num
	}
}

func annActionIconBtn(c *myui.Context, key string, ico *myui.SVG, tip string, danger bool) myui.Element {
	b := myui.Box(c.Key(key)).
		Size(30, 30).Center().
		Cursor(myui.CursorPointer).
		Tooltip(tip).
		Label(tip)
	hovered := b.Hovered()
	fg := ColorTextSecondary
	if danger {
		fg = ColorDangerText
		if hovered {
			b.Radius(15).Background(ColorDangerSoft)
		} else {
			b.Radius(15)
		}
	} else {
		StyleMattePill(b, 15, false, hovered)
		if hovered {
			fg = ColorTextPrimary
		}
	}
	b.Children(func() {
		myui.Icon(c, ico).Size(14, 14).TextColor(fg)
	})
	return b
}

func (a *AppUI) commitPendingText() {
	if !a.annotateUI.EditingText {
		return
	}
	txt := strings.TrimSpace(a.annotateUI.TextDraft)
	if txt != "" {
		if a.annotateUI.EditingIdx >= 0 && a.annotateUI.EditingIdx < len(a.Annotations.Items) {
			a.Annotations.RecordSnapshot()
			a.Annotations.Items[a.annotateUI.EditingIdx].Text = txt
			a.annotateUI.SelectedIdx = a.annotateUI.EditingIdx
		} else {
			a.Annotations.Push(editor.Annotation{
				Kind:  editor.AnnotateText,
				X0:    a.annotateUI.TextAnchorX,
				Y0:    a.annotateUI.TextAnchorY,
				X1:    a.annotateUI.TextAnchorX,
				Y1:    a.annotateUI.TextAnchorY,
				Color: a.annotateUI.currentColor(),
				Width: a.annotateUI.strokeWidthNorm(),
				Text:  txt,
			})
			a.annotateUI.SelectedIdx = len(a.Annotations.Items) - 1
		}
	}
	a.annotateUI.EditingText = false
	a.annotateUI.EditingIdx = -1
	a.annotateUI.TextDraft = ""
}

// buildAnnotateStageView renders all annotations (Vector, Step Counter, CJK Text & Live Mosaic)
// and handles interactive drawing, selection, endpoint resizing, inline text editing, AND full
// Figma-style Zoom & Pan (Wheel/Pinch zoom passes straight through; Space+Drag, Middle-Drag, or
// Select-tool empty-canvas drag pans around zoomed images seamlessly!).
func (a *AppUI) buildAnnotateStageView(c *myui.Context, dst myui.Rect, asset *decoder.Asset) {
	if asset == nil || dst.W <= 2 || dst.H <= 2 || a.CompareHoldActive {
		return
	}
	st := a.State
	interactive := st.Mode == app.ModeAnnotate
	if !interactive && len(a.Annotations.Items) == 0 {
		return
	}

	imgW, imgH := a.displayedBaseSize(float32(asset.Width), float32(asset.Height))
	insets := st.ActiveInsets()
	spaceHeld := c.KeyDown(myui.KeySpace) && !a.annotateUI.EditingText && !c.FocusTakesText()

	visCrop := editor.FullCrop()
	if a.isCropAppliedOnStage() {
		visCrop = a.Recipe.Crop
		visCrop.Clamp()
	}

	toNorm := func(x, y float32) (float64, float64) {
		tx := clampF64(float64((x-dst.X)/max(dst.W, 1)), 0, 1)
		ty := clampF64(float64((y-dst.Y)/max(dst.H, 1)), 0, 1)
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
			case editor.AnnotateArrow, editor.AnnotateLine:
				if segDist(lx, ly, x0, y0, x1, y1) <= 10 {
					return i
				}
			case editor.AnnotateRect, editor.AnnotateEllipse:
				if lx >= minX-8 && lx <= maxX+8 && ly >= minY-8 && ly <= maxY+8 {
					inInterior := lx > minX+8 && lx < maxX-8 && ly > minY+8 && ly < maxY-8
					if !inInterior || a.annotateUI.Tool == editor.AnnotateSelect {
						return i
					}
				}
			case editor.AnnotateMosaic:
				if lx >= minX-4 && lx <= maxX+4 && ly >= minY-4 && ly <= maxY+4 {
					return i
				}
			case editor.AnnotateStep:
				if dist2D(lx, ly, x0, y0) <= 20 {
					return i
				}
			case editor.AnnotateText:
				bMinX, bMinY, bMaxX, bMaxY := it.BoundsNorm()
				sx0, sy0 := toLocalScr(bMinX, bMinY)
				sx1, sy1 := toLocalScr(bMaxX, bMaxY)
				if lx >= sx0-6 && lx <= sx1+16 && ly >= sy0-6 && ly <= sy1+8 {
					return i
				}
			case editor.AnnotatePen, editor.AnnotateHighlighter:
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
		switch {
		case a.annotateUI.panningCanvas:
			layer.Cursor(myui.CursorGrabbing)
		case spaceHeld && !st.Viewport.FitMode:
			layer.Cursor(myui.CursorGrab)
		case a.annotateUI.moving:
			layer.Cursor(myui.CursorMove)
		case a.annotateUI.Tool == editor.AnnotateSelect:
			if !st.Viewport.FitMode {
				layer.Cursor(myui.CursorGrab)
			} else {
				layer.Cursor(myui.CursorDefault)
			}
		case a.annotateUI.Tool == editor.AnnotateText:
			layer.Cursor(myui.CursorText)
		default:
			layer.Cursor(myui.CursorCrosshair)
		}

		layer.HitTest(func(x, y float32, r myui.Rect) bool {
			if a.annotateUI.drawing || a.annotateUI.moving || a.annotateUI.panningCanvas || a.annotateUI.resizing != "" || a.annotateUI.EditingText {
				return true
			}
			return x >= r.X+dst.X && x <= r.X+dst.X+dst.W && y >= r.Y+dst.Y && y <= r.Y+dst.Y+dst.H
		})

		layer.HandleInput(func(ev myui.InputEvent) bool {
			switch ev.Kind {
			case myui.InputZoom:
				if ev.Scale > 0 && imgW > 0 {
					st.Viewport.ZoomAt(ev.X, ev.Y, st.StageW, st.StageH, imgW, imgH, ev.Scale, insets)
				}
				return true

			case myui.InputScroll:
				if imgW <= 0 || imgH <= 0 {
					return false
				}
				ctrlHeld := ev.Mods&myui.Cmd != 0 || ev.Mods&myui.Ctrl != 0
				if !ev.Precise || ctrlHeld || st.Viewport.FitMode {
					var factor float32 = 1.0
					if ev.DY < 0 {
						factor = 1.18
					} else if ev.DY > 0 {
						factor = 1.0 / 1.18
					}
					if factor != 1.0 {
						st.Viewport.ZoomAt(ev.X, ev.Y, st.StageW, st.StageH, imgW, imgH, factor, insets)
					}
					return true
				}
				st.Viewport.Pan(-ev.DX, -ev.DY, st.StageW, st.StageH, imgW, imgH, insets)
				return true

			case myui.InputPointerDown:
				// Middle-mouse OR Space+Left-Drag pans the zoomed canvas immediately!
				if ev.Button == 2 || (ev.Button == 0 && spaceHeld) {
					a.annotateUI.panningCanvas = true
					a.annotateUI.panLastX = ev.X
					a.annotateUI.panLastY = ev.Y
					return true
				}
				if ev.Button != 0 {
					return false
				}
				if a.annotateUI.EditingText {
					a.commitPendingText()
					return true
				}

				nx, ny := toNorm(ev.X, ev.Y)

				// Check endpoint/corner resize handles on currently selected annotation first!
				if selIdx := a.annotateUI.SelectedIdx; selIdx >= 0 && selIdx < len(a.Annotations.Items) {
					sel := a.Annotations.Items[selIdx]
					if sel.Kind == editor.AnnotateArrow || sel.Kind == editor.AnnotateLine ||
						sel.Kind == editor.AnnotateRect || sel.Kind == editor.AnnotateEllipse || sel.Kind == editor.AnnotateMosaic {
						p0x, p0y := toLocalScr(sel.X0, sel.Y0)
						p1x, p1y := toLocalScr(sel.X1, sel.Y1)
						if dist2D(ev.X, ev.Y, p0x, p0y) <= 11 {
							a.Annotations.RecordSnapshot()
							a.annotateUI.resizing = "p0"
							return true
						}
						if dist2D(ev.X, ev.Y, p1x, p1y) <= 11 {
							a.Annotations.RecordSnapshot()
							a.annotateUI.resizing = "p1"
							return true
						}
					}
				}

				// Hit existing annotation -> select & drag-move (or double-click text to edit!)
				if hitIdx := hitExisting(ev.X, ev.Y); hitIdx >= 0 {
					a.annotateUI.SelectedIdx = hitIdx
					if ev.Clicks >= 2 && a.Annotations.Items[hitIdx].Kind == editor.AnnotateText {
						it := a.Annotations.Items[hitIdx]
						a.annotateUI.EditingText = true
						a.annotateUI.EditingIdx = hitIdx
						a.annotateUI.TextAnchorX = it.X0
						a.annotateUI.TextAnchorY = it.Y0
						a.annotateUI.TextDraft = it.Text
						return true
					}
					a.annotateUI.moving = true
					a.annotateUI.moveRecorded = false
					a.annotateUI.moveLastNX = nx
					a.annotateUI.moveLastNY = ny
					return true
				}

				// Select / Pan tool on empty canvas: deselect, double-click toggles Fit↔1:1, drag pans when zoomed!
				if a.annotateUI.Tool == editor.AnnotateSelect {
					a.annotateUI.SelectedIdx = -1
					if ev.Clicks >= 2 && imgW > 0 {
						st.Viewport.ToggleFitOrActual(ev.X, ev.Y, st.StageW, st.StageH, imgW, imgH, insets)
						return true
					}
					if !st.Viewport.FitMode {
						a.annotateUI.panningCanvas = true
						a.annotateUI.panLastX = ev.X
						a.annotateUI.panLastY = ev.Y
					}
					return true
				}

				// 1-Click Step Counter Badge!
				if a.annotateUI.Tool == editor.AnnotateStep {
					step := a.Annotations.NextStepNumber()
					a.Annotations.Push(editor.Annotation{
						Kind:    editor.AnnotateStep,
						X0:      nx,
						Y0:      ny,
						X1:      nx,
						Y1:      ny,
						Color:   a.annotateUI.currentColor(),
						Width:   a.annotateUI.strokeWidthNorm(),
						StepNum: step,
					})
					a.annotateUI.SelectedIdx = len(a.Annotations.Items) - 1
					return true
				}

				// 1-Click Inline Text Callout!
				if a.annotateUI.Tool == editor.AnnotateText {
					a.annotateUI.EditingText = true
					a.annotateUI.EditingIdx = -1
					a.annotateUI.TextAnchorX = nx
					a.annotateUI.TextAnchorY = ny
					a.annotateUI.TextDraft = ""
					return true
				}

				// Drag-to-draw geometric shape / pen / highlighter / mosaic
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
				if a.annotateUI.Tool == editor.AnnotateHighlighter || a.annotateUI.Tool == editor.AnnotatePen {
					a.annotateUI.draft.Points = [][2]float64{{nx, ny}}
				}
				return true

			case myui.InputPointerMove:
				if a.annotateUI.panningCanvas {
					dx := ev.X - a.annotateUI.panLastX
					dy := ev.Y - a.annotateUI.panLastY
					a.annotateUI.panLastX = ev.X
					a.annotateUI.panLastY = ev.Y
					if imgW > 0 {
						st.Viewport.Pan(dx, dy, st.StageW, st.StageH, imgW, imgH, insets)
					}
					return true
				}
				if a.annotateUI.resizing != "" {
					idx := a.annotateUI.SelectedIdx
					if idx < 0 || idx >= len(a.Annotations.Items) {
						a.annotateUI.resizing = ""
						return false
					}
					nx, ny := toNorm(ev.X, ev.Y)
					if a.annotateUI.resizing == "p0" {
						a.Annotations.Items[idx].X0 = nx
						a.Annotations.Items[idx].Y0 = ny
					} else {
						a.Annotations.Items[idx].X1 = nx
						a.Annotations.Items[idx].Y1 = ny
					}
					return true
				}
				if a.annotateUI.moving {
					idx := a.annotateUI.SelectedIdx
					if idx < 0 || idx >= len(a.Annotations.Items) {
						a.annotateUI.moving = false
						return false
					}
					nx, ny := toNorm(ev.X, ev.Y)
					dx, dy := nx-a.annotateUI.moveLastNX, ny-a.annotateUI.moveLastNY
					if math.Hypot(dx, dy) > 0.0005 {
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

				sx1, sy1 := ev.X, ev.Y
				if ev.Mods&myui.Shift != 0 {
					sx0, sy0 := toLocalScr(a.annotateUI.draft.X0, a.annotateUI.draft.Y0)
					switch a.annotateUI.draft.Kind {
					case editor.AnnotateLine, editor.AnnotateArrow:
						sx1, sy1 = editor.SnapLine45(sx0, sy0, sx1, sy1)
					case editor.AnnotateRect, editor.AnnotateEllipse:
						sx1, sy1 = editor.SnapSquareBox(sx0, sy0, sx1, sy1)
					}
				}
				nx, ny := toNorm(sx1, sy1)
				a.annotateUI.draft.X1 = nx
				a.annotateUI.draft.Y1 = ny
				if a.annotateUI.draft.Kind == editor.AnnotateHighlighter || a.annotateUI.draft.Kind == editor.AnnotatePen {
					pts := a.annotateUI.draft.Points
					if len(pts) == 0 || math.Hypot(nx-pts[len(pts)-1][0], ny-pts[len(pts)-1][1]) > 0.002 {
						a.annotateUI.draft.Points = append(pts, [2]float64{nx, ny})
					}
				}
				return true

			case myui.InputPointerUp:
				if a.annotateUI.panningCanvas {
					a.annotateUI.panningCanvas = false
					return true
				}
				if a.annotateUI.resizing != "" {
					a.annotateUI.resizing = ""
					return true
				}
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
					if span >= 4 || len(d.Points) >= 2 {
						a.Annotations.Push(d)
						a.annotateUI.SelectedIdx = len(a.Annotations.Items) - 1
					}
				}
				return true
			}
			return false
		})
	}

	// Mount inline floating text editor pill when placing or editing an AnnotateText callout!
	if interactive && a.annotateUI.EditingText {
		layer.Children(func() {
			sx, sy := toLocalScr(a.annotateUI.TextAnchorX, a.annotateUI.TextAnchorY)
			bx := clamp32F(sx, max(dst.X+8, 12), max(min(dst.X+dst.W, st.StageW)-204, 12))
			by := clamp32F(sy, max(dst.Y+8, 56), max(min(dst.Y+dst.H, st.StageH)-68, 56))
			col := a.annotateUI.currentColor()

			editorBox := myui.Row(c.Key("ann-inline-text-box")).
				Absolute().Left(bx).Top(by).Width(196).Height(34).Padding(0, 10).
				AlignItems(myui.Center).Radius(8).
				Background(myui.RGBA(18, 20, 26, 0.92)).
				Border(1.4, myui.RGBA(col.R, col.G, col.B, 0.85))
			editorBox.Children(func() {
				inp := myui.TextInput(c.Key("ann-inline-text-input"), &a.annotateUI.TextDraft).
					Grow(1).AutoFocus().
					Background(myui.Transparent).
					Border(0, myui.Transparent).
					FocusRingColor(myui.Transparent).
					TextColor(myui.RGB(col.R, col.G, col.B)).
					Placeholder(a.tr().TextPlaceholder).
					Label(a.tr().ToolText)
				if inp.Submitted() {
					a.commitPendingText()
				}
			})
		})
	}

	rot90 := st.Viewport.Rotation90
	rec := a.Recipe
	rawAspect := float64(max(asset.Width, 1)) / float64(max(asset.Height, 1))
	if rot90 == 90 || rot90 == 270 {
		rawAspect = 1.0 / rawAspect
	}

	layer.Draw(func(p *myui.Painter, r myui.Rect) {
		fullBox := myui.Rect{X: r.X + dst.X, Y: r.Y + dst.Y, W: dst.W, H: dst.H}
		clipBox := intersectRectUI(fullBox, r)
		if st.Mode == app.ModeQuickEdit && a.Recipe.SplitCompare && !a.CompareHoldActive {
			splitOffset := dst.W * float32(clampF64(a.Recipe.SplitPos, 0, 1))
			rightHalf := myui.Rect{
				X: fullBox.X + splitOffset,
				Y: fullBox.Y,
				W: max(fullBox.W-splitOffset, 0),
				H: fullBox.H,
			}
			clipBox = intersectRectUI(rightHalf, r)
		}
		if clipBox.W <= 0 || clipBox.H <= 0 {
			return
		}
		p.Clip(clipBox, 0, func() {
			for i, item := range a.Annotations.Items {
				if interactive && a.annotateUI.EditingText && i == a.annotateUI.EditingIdx {
					continue
				}
				selected := interactive && i == a.annotateUI.SelectedIdx
				paintAnnotationLive(p, fullBox, visCrop, item, asset.Thumb, rec, rot90, rawAspect, selected)
			}
			if a.annotateUI.drawing {
				paintAnnotationLive(p, fullBox, visCrop, a.annotateUI.draft, asset.Thumb, rec, rot90, rawAspect, false)
			}
		})
	})
}

func intersectRectUI(a, b myui.Rect) myui.Rect {
	x0 := max(a.X, b.X)
	y0 := max(a.Y, b.Y)
	x1 := min(a.X+a.W, b.X+b.W)
	y1 := min(a.Y+a.H, b.Y+b.H)
	if x1 <= x0 || y1 <= y0 {
		return myui.Rect{}
	}
	return myui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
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

	if ann.Kind == editor.AnnotateMosaic {
		x0, y0 := toScr(math.Min(ann.X0, ann.X1), math.Min(ann.Y0, ann.Y1))
		x1, y1 := toScr(math.Max(ann.X0, ann.X1), math.Max(ann.Y0, ann.Y1))
		rect := myui.Rect{X: x0, Y: y0, W: max(x1-x0, 1), H: max(y1-y0, 1)}
		mult := float32(2.2)
		if ann.Width > 0 {
			mult = float32(ann.Width * 250.0)
		}
		cell := clamp32F(base*0.008*mult, 8, 28)
		if thumb != nil && thumb.Bounds().Dx() > 0 && thumb.Bounds().Dy() > 0 {
			drawLiveSampledMosaic(p, box, visCrop, rect, cell, thumb, rec, rot90, fullAspect)
		} else {
			p.Fill(rect, myui.RGBA(24, 28, 36, 0.85), 4)
		}
		if selected {
			p.Stroke(rect, ColorAccentCyan, 4, 1.6)
		} else {
			p.Stroke(rect, myui.RGBA(255, 255, 255, 0.26), 4, 1)
		}
	} else {
		editor.PaintVectorAnnotation(p, box, visCrop, ann)
	}

	if !selected {
		return
	}

	drawHandleDot := func(hx, hy float32) {
		p.Fill(myui.Rect{X: hx - 4, Y: hy - 4, W: 8, H: 8}, ColorTextPrimary, 4)
		p.Stroke(myui.Rect{X: hx - 4, Y: hy - 4, W: 8, H: 8}, ColorAccentCyan, 4, 1.4)
	}

	switch ann.Kind {
	case editor.AnnotateArrow, editor.AnnotateLine:
		ax0, ay0 := toScr(ann.X0, ann.Y0)
		ax1, ay1 := toScr(ann.X1, ann.Y1)
		drawHandleDot(ax0, ay0)
		drawHandleDot(ax1, ay1)
	case editor.AnnotateStep:
		cx, cy := toScr(ann.X0, ann.Y0)
		r := max(max(float32(ann.Width)*base, 2.0)*2.2, 13.0) + 4
		p.Stroke(myui.Rect{X: cx - r, Y: cy - r, W: r * 2, H: r * 2}, ColorAccentCyan, r, 1.4)
	default:
		bMinX, bMinY, bMaxX, bMaxY := ann.BoundsNorm()
		sx0, sy0 := toScr(bMinX, bMinY)
		sx1, sy1 := toScr(bMaxX, bMaxY)
		pad := float32(5)
		selRect := myui.Rect{X: sx0 - pad, Y: sy0 - pad, W: max(sx1-sx0, 4) + pad*2, H: max(sy1-sy0, 4) + pad*2}
		p.Stroke(selRect, ColorAccentCyan, 6, 1.2)
		if ann.Kind == editor.AnnotateRect || ann.Kind == editor.AnnotateEllipse || ann.Kind == editor.AnnotateMosaic {
			p0x, p0y := toScr(ann.X0, ann.Y0)
			p1x, p1y := toScr(ann.X1, ann.Y1)
			drawHandleDot(p0x, p0y)
			drawHandleDot(p1x, p1y)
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
