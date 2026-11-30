package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

const (
	zoomSliderMinScale = 0.05  // 5%
	zoomSliderMaxScale = 16.0  // 1600%
	zoomSliderLogSpan  = 320.0 // 16.0 / 0.05
)

// ZoomUIState tracks the anchored Fine-Zoom Popover, editable % input, and percentage scrubbing.
type ZoomUIState struct {
	inspectOpen   bool
	quickEditOpen bool
	annotateOpen  bool
	pctDraft      string
	lastSyncedPct int

	scrubbing       bool
	scrubMoved      bool
	scrubStartX     float32
	scrubStartScale float32
}

func (z *ZoomUIState) openPtr(anchorID string) *bool {
	switch anchorID {
	case "quickedit":
		return &z.quickEditOpen
	case "annotate":
		return &z.annotateOpen
	default:
		return &z.inspectOpen
	}
}

func (z *ZoomUIState) closeAll() bool {
	was := z.inspectOpen || z.quickEditOpen || z.annotateOpen
	z.inspectOpen = false
	z.quickEditOpen = false
	z.annotateOpen = false
	return was
}

func (z *ZoomUIState) anyOpen() bool {
	return z.inspectOpen || z.quickEditOpen || z.annotateOpen
}

// handleCanvasWheelZoom applies cursor-anchored zoom for mouse wheel & trackpad scroll events:
//   - Alt + Scroll: 1% ultra-fine stepless zoom (zero Fit snap deadzone)
//   - Precise Ctrl+Scroll (trackpad): continuous proportional exponential zoom
//   - Standard mouse wheel: smooth exponential step with Fit detent
func (a *AppUI) handleCanvasWheelZoom(ev myui.InputEvent, stageW, stageH, imgW, imgH float32, insets app.SafeInsets) {
	st := a.State
	if ev.DY == 0 || imgW <= 0 || imgH <= 0 {
		return
	}
	if ev.Mods&myui.Alt != 0 {
		cur := st.Viewport.EffectiveScale(stageW, stageH, imgW, imgH, insets)
		steps := float64(ev.DY)
		if !ev.Precise {
			if ev.DY < 0 {
				steps = -1
			} else {
				steps = 1
			}
		} else {
			steps = clampF64(steps/12.0, -4, 4)
		}
		target := cur * float32(math.Pow(1.015, -steps))
		st.Viewport.SetScaleContinuous(ev.X, ev.Y, stageW, stageH, imgW, imgH, target, false, insets)
		return
	}
	if ev.Precise {
		cur := st.Viewport.EffectiveScale(stageW, stageH, imgW, imgH, insets)
		target := cur * float32(math.Pow(1.012, clampF64(float64(-ev.DY), -40, 40)))
		st.Viewport.SetScaleContinuous(ev.X, ev.Y, stageW, stageH, imgW, imgH, target, true, insets)
		return
	}
	var factor float32 = 1.0
	if ev.DY < 0 {
		factor = 1.14
	} else if ev.DY > 0 {
		factor = 1.0 / 1.14
	}
	if factor != 1.0 {
		st.Viewport.ZoomAt(ev.X, ev.Y, stageW, stageH, imgW, imgH, factor, insets)
	}
}

func scaleToLogSlider(scale float32) float64 {
	s := clampF64(float64(scale), zoomSliderMinScale, zoomSliderMaxScale)
	return clampF64(math.Log(s/zoomSliderMinScale)/math.Log(zoomSliderLogSpan), 0, 1)
}

func logSliderToScale(t float64) float32 {
	t = clampF64(t, 0, 1)
	return float32(zoomSliderMinScale * math.Pow(zoomSliderLogSpan, t))
}

// buildZoomCluster renders the clean inline [ - | 46% | + ] zoom controls used across Inspect (bottom dock),
// Quick Edit (top-right bar), and Annotate (top-right bar).
// Clicking the percentage opens a Liquid Glass Fine-Zoom Popover with a stepless logarithmic slider,
// ±1% micro-steppers, direct % numeric input, and preset stops; dragging horizontally on the percentage scrubs live!
func (a *AppUI) buildZoomCluster(
	c *myui.Context,
	anchorID string,
	stageW, stageH, imgW, imgH float32,
	insets app.SafeInsets,
	compact bool,
) {
	st := a.State
	tr := a.tr()

	pct := st.Viewport.Percent(stageW, stageH, imgW, imgH, insets)
	curScale := st.Viewport.EffectiveScale(stageW, stageH, imgW, imgH, insets)
	openPtr := a.zoom.openPtr(anchorID)

	btnSz := float32(30)
	pctMinW := float32(54)
	pctH := float32(28)
	pctFont := float32(12.5)
	if compact {
		btnSz = 28
		pctMinW = 48
		pctH = 26
		pctFont = 11.5
	}

	// Zoom Out (-)
	minusBtn := myui.Box(c.Key("zoom-out-" + anchorID)).
		Size(btnSz, btnSz).Center().
		Cursor(myui.CursorPointer).
		Tooltip(tr.ZoomOutTip).
		Label(tr.ZoomOutTip)
	StyleMattePill(minusBtn, btnSz*0.5, false, minusBtn.Hovered())
	minusCol := ColorTextSecondary
	if minusBtn.Hovered() {
		minusCol = ColorTextPrimary
	}
	minusBtn.Children(func() {
		myui.Icon(c, IconMinus).Size(14, 14).TextColor(minusCol)
	})
	if minusBtn.Clicked() && imgW > 0 {
		if c.Modifiers()&(myui.Alt|myui.Shift) != 0 {
			st.Viewport.StepPercent(stageW, stageH, imgW, imgH, -1, insets)
		} else {
			cx, cy := st.Viewport.AnchorCenter(stageW, stageH, imgW, imgH, insets)
			st.Viewport.ZoomAt(cx, cy, stageW, stageH, imgW, imgH, 1.0/1.15, insets)
		}
	}

	// Percentage Readout Button (Click -> Fine-Zoom Popover | Drag -> Stepless Scrub | Wheel -> ±1%)
	zoomLbl := fmt.Sprintf("%d%%", pct)
	pctBtn := myui.Box(c.Key("zoom-pct-" + anchorID)).
		MinWidth(pctMinW).Height(pctH).Padding(0, 7).Radius(pctH * 0.5).Center().
		Cursor(myui.CursorResizeEW).
		Tooltip(tr.ZoomFineHeading).
		Label(zoomLbl)
	StyleMattePill(pctBtn, pctH*0.5, *openPtr, pctBtn.Hovered())
	pctBtn.HandleInput(func(ev myui.InputEvent) bool {
		if imgW <= 0 || imgH <= 0 {
			return false
		}
		switch ev.Kind {
		case myui.InputPointerDown:
			if ev.Button != 0 {
				return false
			}
			a.zoom.scrubbing = true
			a.zoom.scrubMoved = false
			a.zoom.scrubStartX = ev.X
			a.zoom.scrubStartScale = st.Viewport.EffectiveScale(stageW, stageH, imgW, imgH, insets)
			return true
		case myui.InputPointerMove:
			if !a.zoom.scrubbing {
				return false
			}
			dx := ev.X - a.zoom.scrubStartX
			if math.Abs(float64(dx)) > 3.5 {
				a.zoom.scrubMoved = true
			}
			if a.zoom.scrubMoved {
				target := a.zoom.scrubStartScale * float32(math.Exp(float64(dx)*0.0045))
				st.Viewport.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, target, false, insets)
			}
			return true
		case myui.InputPointerUp:
			if !a.zoom.scrubbing {
				return false
			}
			moved := a.zoom.scrubMoved
			a.zoom.scrubbing = false
			a.zoom.scrubMoved = false
			if !moved && !ev.Canceled {
				want := !*openPtr
				a.zoom.closeAll()
				*openPtr = want
				if want {
					a.zoom.pctDraft = fmt.Sprintf("%d", pct)
					a.zoom.lastSyncedPct = pct
				}
			}
			return true
		case myui.InputScroll:
			if ev.DY < 0 || ev.DX > 0 {
				st.Viewport.StepPercent(stageW, stageH, imgW, imgH, +1, insets)
			} else if ev.DY > 0 || ev.DX < 0 {
				st.Viewport.StepPercent(stageW, stageH, imgW, imgH, -1, insets)
			}
			return true
		}
		return false
	})
	pctBtn.Children(func() {
		fg := ColorTextPrimary
		if *openPtr {
			fg = ColorAccentBright
		}
		myui.Text(c, zoomLbl).FontSize(pctFont).FontWeight(600).FontFeatures("tnum").TextColor(fg).NoWrap().Shrink(0)
	})

	// Zoom In (+)
	plusBtn := myui.Box(c.Key("zoom-in-" + anchorID)).
		Size(btnSz, btnSz).Center().
		Cursor(myui.CursorPointer).
		Tooltip(tr.ZoomInTip).
		Label(tr.ZoomInTip)
	StyleMattePill(plusBtn, btnSz*0.5, false, plusBtn.Hovered())
	plusCol := ColorTextSecondary
	if plusBtn.Hovered() {
		plusCol = ColorTextPrimary
	}
	plusBtn.Children(func() {
		myui.Icon(c, IconPlus).Size(14, 14).TextColor(plusCol)
	})
	if plusBtn.Clicked() && imgW > 0 {
		if c.Modifiers()&(myui.Alt|myui.Shift) != 0 {
			st.Viewport.StepPercent(stageW, stageH, imgW, imgH, +1, insets)
		} else {
			cx, cy := st.Viewport.AnchorCenter(stageW, stageH, imgW, imgH, insets)
			st.Viewport.ZoomAt(cx, cy, stageW, stageH, imgW, imgH, 1.15, insets)
		}
	}

	// Anchored Liquid Glass Fine-Zoom Popover (flips above bottom dock in Inspect, below top-bar in Editors!)
	myui.PopoverBase(c, pctBtn, openPtr, func(panel myui.Element) {
		panel.AttachTo(pctBtn, myui.AnchorBottom, myui.AnchorTop).
			Margin(8, 0, 0, 0).
			Width(262).Padding(12).Gap(10).
			Label(tr.ZoomFineHeading)
		a.styleFloatingMenuPanel(panel, 14)

		if pct != a.zoom.lastSyncedPct && !c.FocusTakesText() {
			a.zoom.pctDraft = fmt.Sprintf("%d", pct)
			a.zoom.lastSyncedPct = pct
		}
		if a.zoom.pctDraft == "" && !c.FocusTakesText() {
			a.zoom.pctDraft = fmt.Sprintf("%d", pct)
			a.zoom.lastSyncedPct = pct
		}

		// 1. Header + [-1%] [Exact % Input] [+1%]
		myui.Row(c.Key("zoom-fine-hdr")).FillWidth().AlignItems(myui.Center).Gap(6).Children(func() {
			myui.Text(c, tr.ZoomFineHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
			myui.Spacer(c)

			decBtn := myui.Box(c.Key("zoom-fine-dec")).
				Size(24, 24).Center().Shrink(0).
				Cursor(myui.CursorPointer).
				Tooltip("-1%").Label("-1%")
			StyleSubtleBtn(decBtn, 6, false, decBtn.Hovered())
			decBtn.Children(func() {
				myui.Icon(c, IconMinus).Size(11, 11).TextColor(ColorTextPrimary)
			})
			if decBtn.Clicked() && imgW > 0 {
				st.Viewport.StepPercent(stageW, stageH, imgW, imgH, -1, insets)
				np := st.Viewport.Percent(stageW, stageH, imgW, imgH, insets)
				a.zoom.pctDraft = fmt.Sprintf("%d", np)
				a.zoom.lastSyncedPct = np
			}

			inpWrap := myui.Row(c).Width(62).Height(24).Padding(0, 6).Gap(2).AlignItems(myui.Center).Shrink(0)
			StyleSegmentedTrack(inpWrap, 6)
			inpWrap.Children(func() {
				prevDraft := a.zoom.pctDraft
				inp := myui.TextInputBase(c.Key("zoom-fine-input"), &a.zoom.pctDraft).
					Grow(1).FontSize(11.5).Font("monospace").FontFeatures("tnum").
					Padding(0).Background(myui.Transparent).Border(0, myui.Transparent).
					FocusRingColor(myui.Transparent).TextColor(ColorTextPrimary).
					Label(tr.ZoomCustomLabel)
				myui.Text(c, "%").FontSize(10.5).Font("monospace").TextColor(ColorTextMuted).NoWrap().Shrink(0)
				if inp.Submitted() && imgW > 0 {
					clean := strings.TrimSpace(strings.TrimSuffix(a.zoom.pctDraft, "%"))
					if parsed, err := strconv.ParseFloat(clean, 64); err == nil && parsed > 0 {
						clamped := clampF64(parsed, 5, 6400)
						st.Viewport.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, float32(clamped/100.0), false, insets)
						np := st.Viewport.Percent(stageW, stageH, imgW, imgH, insets)
						a.zoom.pctDraft = fmt.Sprintf("%d", np)
						a.zoom.lastSyncedPct = np
					} else {
						a.zoom.pctDraft = fmt.Sprintf("%d", pct)
					}
				} else if a.zoom.pctDraft != prevDraft {
					a.zoom.lastSyncedPct = pct
				}
			})

			incBtn := myui.Box(c.Key("zoom-fine-inc")).
				Size(24, 24).Center().Shrink(0).
				Cursor(myui.CursorPointer).
				Tooltip("+1%").Label("+1%")
			StyleSubtleBtn(incBtn, 6, false, incBtn.Hovered())
			incBtn.Children(func() {
				myui.Icon(c, IconPlus).Size(11, 11).TextColor(ColorTextPrimary)
			})
			if incBtn.Clicked() && imgW > 0 {
				st.Viewport.StepPercent(stageW, stageH, imgW, imgH, +1, insets)
				np := st.Viewport.Percent(stageW, stageH, imgW, imgH, insets)
				a.zoom.pctDraft = fmt.Sprintf("%d", np)
				a.zoom.lastSyncedPct = np
			}
		})

		// 2. Stepless Logarithmic Slider (5%..1600%) with subtle Fit & 100% reference ticks
		tVal := scaleToLogSlider(curScale)
		prevT := tVal
		fitScale := st.Viewport.FitScale(stageW, stageH, imgW, imgH, insets)
		fitTick := float32(scaleToLogSlider(fitScale))
		oneTick := float32(scaleToLogSlider(1.0))

		sl := myui.SliderBase(c.Key("zoom-fine-slider"), &tVal, 0, 1).
			FillWidth().Height(22).Padding(0, 7).
			Cursor(myui.CursorPointer).
			Label(tr.ZoomFineHeading)
		sl.HandleInput(func(ev myui.InputEvent) bool {
			if ev.Kind == myui.InputScroll && imgW > 0 {
				if ev.DY < 0 || ev.DX > 0 {
					st.Viewport.StepPercent(stageW, stageH, imgW, imgH, +1, insets)
				} else if ev.DY > 0 || ev.DX < 0 {
					st.Viewport.StepPercent(stageW, stageH, imgW, imgH, -1, insets)
				}
				return true
			}
			return false
		})
		sl.Draw(func(p *myui.Painter, r myui.Rect) {
			midY := r.Y + r.H*0.5
			pad := float32(7)
			tw := max(r.W-2*pad, 1)
			tx := r.X + pad
			p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: tw, H: 3}, myui.RGBA(255, 255, 255, 0.16), 1.5)
			// Subtle ticks for Fit and 100%
			fx := tx + fitTick*tw
			ox := tx + oneTick*tw
			p.Fill(myui.Rect{X: fx - 0.75, Y: midY - 4.5, W: 1.5, H: 9}, myui.RGBA(125, 211, 252, 0.55), 0.75)
			p.Fill(myui.Rect{X: ox - 0.75, Y: midY - 4.5, W: 1.5, H: 9}, myui.RGBA(255, 255, 255, 0.34), 0.75)

			kx := tx + float32(tVal)*tw
			p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: max(kx-tx, 0), H: 3}, ColorAccentCyan, 1.5)
			p.Fill(myui.Rect{X: kx - 6, Y: midY - 6, W: 12, H: 12}, ColorTextPrimary, 6)
			p.Stroke(myui.Rect{X: kx - 6, Y: midY - 6, W: 12, H: 12}, myui.RGBA(0, 0, 0, 0.35), 6, 1)
		})
		if math.Abs(tVal-prevT) > 1e-4 && imgW > 0 {
			nextScale := logSliderToScale(tVal)
			gentleSnap := c.Modifiers()&myui.Shift == 0
			st.Viewport.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, nextScale, gentleSnap, insets)
			np := st.Viewport.Percent(stageW, stageH, imgW, imgH, insets)
			a.zoom.pctDraft = fmt.Sprintf("%d", np)
			a.zoom.lastSyncedPct = np
		}

		// 3. One-Click Precision Stops: [Fit | 50% | 100% | 200% | 400%]
		isFit := st.Viewport.IsAtFit(stageW, stageH, imgW, imgH, insets)
		pTrack := myui.Row(c.Key("zoom-fine-presets")).FillWidth().Padding(3).Gap(2)
		StyleSegmentedTrack(pTrack, 8)
		presets := []struct {
			key   string
			label string
			fit   bool
			scale float32
		}{
			{"fit", tr.Fit, true, 0},
			{"50", "50%", false, 0.5},
			{"100", "100%", false, 1.0},
			{"200", "200%", false, 2.0},
			{"400", "400%", false, 4.0},
		}
		pTrack.Children(func() {
			for _, pr := range presets {
				pr := pr
				act := (pr.fit && isFit) || (!pr.fit && !isFit && pct == int(pr.scale*100))
				b := myui.Box(c.Key("zf-pre-" + pr.key)).Grow(1).Height(24).Center().Cursor(myui.CursorPointer).Label(pr.label)
				StyleMattePill(b, 6, act, b.Hovered())
				fg := ColorTextSecondary
				if act {
					fg = ColorTextPrimary
				}
				b.Children(func() {
					myui.Text(c, pr.label).FontSize(10.5).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
				})
				if b.Clicked() && imgW > 0 {
					if pr.fit {
						st.Viewport.Fit()
					} else {
						st.Viewport.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, pr.scale, false, insets)
					}
					np := st.Viewport.Percent(stageW, stageH, imgW, imgH, insets)
					a.zoom.pctDraft = fmt.Sprintf("%d", np)
					a.zoom.lastSyncedPct = np
				}
			}
		})
	})
}
