package ui

import (
	"fmt"
	"math"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

const (
	zoomSliderMinScale = 0.05  // 5% (0.05×)
	zoomSliderMaxScale = 16.0  // 1600% (16×)
	zoomSliderLogSpan  = 320.0 // 16.0 / 0.05
	zoomTrackPad       = float32(7.0)
)

// ZoomUIState tracks zoom percentage scrubbing, menu popover state, and inline logarithmic slider dragging.
type ZoomUIState struct {
	inspectOpen   bool
	quickEditOpen bool
	annotateOpen  bool

	scrubbing       bool
	scrubMoved      bool
	scrubStartX     float32
	scrubStartScale float32

	dialDragging   bool
	wasAtFitOnDown bool

	lastPctValid bool
	lastPct      int
	lastPctStr   string
}

func zoomPctKey(anchorID string) string {
	switch anchorID {
	case "inspect":
		return "zoom-pct-inspect"
	case "quickedit":
		return "zoom-pct-quickedit"
	case "annotate":
		return "zoom-pct-annotate"
	default:
		return "zoom-pct-" + anchorID
	}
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
	z.dialDragging = false
	return was
}

func (z *ZoomUIState) anyOpen() bool {
	return z.inspectOpen || z.quickEditOpen || z.annotateOpen
}

// handleCanvasWheelZoom applies cursor-anchored zoom for mouse wheel & trackpad scroll events.
func (a *AppUI) handleCanvasWheelZoom(ev myui.InputEvent, stageW, stageH, imgW, imgH float32, insets app.SafeInsets) {
	st := a.State
	if ev.DY == 0 || imgW <= 0 || imgH <= 0 {
		return
	}
	a.noteInteractiveGesture(ev.Time)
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

func (a *AppUI) buildLogZoomTrack(
	c *myui.Context,
	key string,
	width float32,
	stageW, stageH, imgW, imgH float32,
	insets app.SafeInsets,
) {
	st := a.State
	ds := st.Viewport.DeviceRatio()
	fitScalePhys := st.Viewport.FitScale(stageW, stageH, imgW, imgH, insets) * ds
	fitLogT := scaleToLogSlider(fitScalePhys)
	oneLogT := scaleToLogSlider(1.0)

	vernier := myui.Box(c.Key(key)).
		Height(24).
		Cursor(myui.CursorPointer).
		Label("Zoom Vernier Dial")
	if width > 0 {
		vernier.Width(width).Shrink(0)
	} else {
		vernier.FillWidth()
	}

	resolvedW := vernier.LayoutBounds().W
	if resolvedW <= 1 {
		if width > 1 {
			resolvedW = width
		} else {
			resolvedW = 148
		}
	}

	applyTrackPointer := func(localX float32, mods myui.Modifiers) {
		tw := max(resolvedW-2*zoomTrackPad, 1)
		t := clampF64(float64(localX-zoomTrackPad)/float64(tw), 0, 1)
		gentleSnap := mods&(myui.Shift|myui.Alt) == 0
		if gentleSnap {
			if math.Abs(t-fitLogT) <= 0.016 {
				st.Viewport.Fit()
				return
			}
			if math.Abs(t-oneLogT) <= 0.016 {
				st.Viewport.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, st.Viewport.ActualScale(), false, insets)
				return
			}
		}
		nextPhysScale := logSliderToScale(t)
		st.Viewport.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, nextPhysScale/ds, false, insets)
	}

	vernier.HandleInput(func(ev myui.InputEvent) bool {
		if imgW <= 0 || imgH <= 0 {
			return false
		}
		switch ev.Kind {
		case myui.InputPointerDown:
			if ev.Button != 0 {
				return false
			}
			if ev.Clicks >= 2 {
				a.zoom.dialDragging = false
				cx, cy := app.AnchorCenter(stageW, stageH, insets)
				if a.zoom.wasAtFitOnDown {
					st.Viewport.Fit()
				}
				st.Viewport.ToggleFitOrActual(cx, cy, stageW, stageH, imgW, imgH, insets)
				return true
			}
			a.zoom.wasAtFitOnDown = st.Viewport.IsAtFit(stageW, stageH, imgW, imgH, insets)
			a.zoom.dialDragging = true
			applyTrackPointer(ev.X, ev.Mods)
			return true
		case myui.InputPointerMove:
			if !a.zoom.dialDragging {
				return false
			}
			if ev.Button < 0 {
				a.zoom.dialDragging = false
				return false
			}
			applyTrackPointer(ev.X, ev.Mods)
			return true
		case myui.InputPointerUp:
			if a.zoom.dialDragging {
				a.zoom.dialDragging = false
				return true
			}
		case myui.InputScroll:
			a.noteInteractiveGesture(ev.Time)
			a.stepZoomPillByScroll(ev, stageW, stageH, imgW, imgH, insets)
			return true
		}
		return false
	})

	curScalePhys := st.Viewport.EffectiveScale(stageW, stageH, imgW, imgH, insets) * ds
	curLogT := scaleToLogSlider(curScalePhys)
	hot := vernier.Hovered() || a.zoom.dialDragging

	vernier.Draw(func(p *myui.Painter, r myui.Rect) {
		midY := r.Y + r.H*0.5
		tx := r.X + zoomTrackPad
		tw := max(r.W-2*zoomTrackPad, 1)
		const trackH = float32(3.0)

		// Authentic Windows 11 Photos zoom track + luminous accent fill + Fit detent notch
		p.Fill(myui.Rect{X: tx, Y: midY - trackH*0.5, W: tw, H: trackH}, ColorSliderTrack, trackH*0.5)
		kx := tx + float32(curLogT)*tw
		if kx-tx > 0.5 {
			p.Fill(myui.Rect{X: tx, Y: midY - trackH*0.5, W: kx - tx, H: trackH}, ColorAccentCyan, trackH*0.5)
		}
		fitX := tx + float32(fitLogT)*tw
		p.Fill(myui.Rect{X: fitX - 0.65, Y: midY - 3.6, W: 1.3, H: 7.2}, ColorSliderTick, 0.65)

		drawFluentSliderThumb(p, kx, midY, 6.2, hot, a.zoom.dialDragging)
	})
}

// buildInlineZoomBar renders a quiet, minimal inline zoom control in the 36px bottom bar:
// ━━●━━  37%  (omitting noisy +/- buttons; dragging/scrolling zooms smoothly, click opens preset menu).
func (a *AppUI) buildInlineZoomBar(
	c *myui.Context,
	stageW, stageH, imgW, imgH float32,
	insets app.SafeInsets,
) {
	layoutW := a.effectiveLayoutStageW(stageW)
	showSlider := layoutW >= 680

	myui.Row(c.Key("inline-zoom-bar")).Gap(4).AlignItems(myui.Center).Shrink(0).Children(func() {
		if showSlider {
			sliderW := float32(92)
			if layoutW >= 960 {
				sliderW = 108
			}
			a.buildLogZoomTrack(c, "zoom-vernier-dial", sliderW, stageW, stageH, imgW, imgH, insets)
		}

		a.buildZoomCluster(c, "inspect", stageW, stageH, imgW, imgH, insets, !showSlider)
	})
}

// buildZoomCluster renders the compact clickable/scrubbable percentage trigger (e.g. "36%")
// paired with a crisp vertical Studio Dropdown Menu (replacing the legacy bulky 296px floating pill popover).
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
	openPtr := a.zoom.openPtr(anchorID)

	pctMinW := float32(48)
	pctH := float32(26)
	pctFont := float32(11.5)
	if !compact {
		pctMinW = 52
		pctH = 28
		pctFont = 11.5
	}

	if !a.zoom.lastPctValid || a.zoom.lastPct != pct {
		a.zoom.lastPct = pct
		a.zoom.lastPctStr = fmt.Sprintf("%d%%", pct)
		a.zoom.lastPctValid = true
	}
	zoomLbl := a.zoom.lastPctStr
	pctBtn := myui.Row(c.Key(zoomPctKey(anchorID))).
		MinWidth(pctMinW).Height(pctH).Padding(0, 8).Gap(4).Radius(RadiusControl).
		AlignItems(myui.Center).Justify(myui.Center).Shrink(0).
		Cursor(myui.CursorResizeEW).
		Tooltip(tr.ZoomFineHeading).
		Label(zoomLbl)
	if *openPtr {
		pctBtn.Background(ColorActiveNeutralBg).Border(1, ColorActiveNeutralBorder)
	} else if pctBtn.Hovered() {
		pctBtn.Background(ColorControlHoverBg).Border(1, ColorControlHoverBorder)
	} else {
		pctBtn.Background(ColorControlFillBg).Border(1, ColorControlBorder)
	}
	pctBtn.HandleInput(func(ev myui.InputEvent) bool {
		if imgW <= 0 || imgH <= 0 {
			return false
		}
		switch ev.Kind {
		case myui.InputPointerDown:
			if ev.Button != 0 {
				return false
			}
			if ev.Clicks >= 2 {
				a.zoom.scrubbing = false
				a.zoom.scrubMoved = false
				a.zoom.closeAll()
				cx, cy := app.AnchorCenter(stageW, stageH, insets)
				st.Viewport.ToggleFitOrActual(cx, cy, stageW, stageH, imgW, imgH, insets)
				return true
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
			if ev.Button < 0 {
				a.zoom.scrubbing = false
				a.zoom.scrubMoved = false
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
				if want {
					a.historyPopoverOpen = false
				}
				*openPtr = want
			}
			return true
		case myui.InputScroll:
			a.noteInteractiveGesture(ev.Time)
			a.stepZoomPillByScroll(ev, stageW, stageH, imgW, imgH, insets)
			return true
		}
		return false
	})
	pctBtn.Children(func() {
		fg := ColorTextSecondary
		if *openPtr || pctBtn.Hovered() {
			fg = ColorTextPrimary
		}
		myui.Text(c, zoomLbl).FontSize(pctFont).FontWeight(500).Font(FontMono).FontFeatures("tnum").TextColor(fg).NoWrap().Shrink(0)
		myui.Icon(c, IconChevronDown).Size(9, 9).TextColor(ColorTextMuted).Shrink(0)
	})

	// Sleek vertical Studio Zoom Dropdown Menu (156px wide, compact rows with active checkmarks)
	myui.PopoverBase(c, pctBtn, openPtr, func(panel myui.Element) {
		if anchorID == "inspect" {
			panel.AttachTo(pctBtn, myui.AnchorTop, myui.AnchorBottom).Margin(0, 0, 8, 0)
		} else {
			panel.AttachTo(pctBtn, myui.AnchorBottom, myui.AnchorTop).Margin(8, 0, 0, 0)
		}
		panel.Width(164).Padding(4).Gap(2).Label(tr.ZoomFineHeading)
		a.styleAcrylicPopover(panel, RadiusContainer)

		isFit := st.Viewport.IsAtFit(stageW, stageH, imgW, imgH, insets)
		curPct := st.Viewport.Percent(stageW, stageH, imgW, imgH, insets)
		ds := st.Viewport.DeviceRatio()

		stops := []struct {
			key      string
			label    string
			shortcut string
			fit      bool
			fitWidth bool
			scale    float32
		}{
			{"fit", tr.Fit, "0", true, false, 0},
			{"fitw", tr.ZoomStopFitWidth, "W", false, true, 0},
			{"0.5x", "50%", "", false, false, 0.5},
			{"1x", "100%", "1", false, false, 1.0},
			{"2x", "200%", "", false, false, 2.0},
			{"4x", "400%", "", false, false, 4.0},
		}

		for idx, pr := range stops {
			pr := pr
			if idx == 2 {
				myui.Box(c).FillWidth().Height(1).Margin(2, 6).Background(ColorHairline)
			}
			act := (pr.fit && isFit) ||
				(pr.fitWidth && st.Viewport.FitWidthMode) ||
				(!pr.fit && !pr.fitWidth && !isFit && !st.Viewport.FitWidthMode && curPct == int(math.Round(float64(pr.scale)*100)))

			row := myui.Row(c.Key("zf-pre-"+pr.key)).
				FillWidth().Height(26).Padding(0, 8).Gap(6).
				AlignItems(myui.Center).Radius(RadiusControl).
				Cursor(myui.CursorPointer).
				Label(pr.label)
			if act {
				row.Background(ColorActiveNeutralBg)
			} else if row.Hovered() {
				row.Background(ColorChromeHoverBg)
			}
			row.Children(func() {
				myui.Box(c).Size(12, 12).Center().Shrink(0).Children(func() {
					if act {
						myui.Icon(c, IconCheck).Size(11, 11).TextColor(ColorAccentCyan)
					}
				})
				tv := myui.Text(c, pr.label).Grow(1).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()
				if !pr.fit && !pr.fitWidth {
					tv.Font(FontMono).FontFeatures("tnum")
				}
				if pr.shortcut != "" {
					myui.Text(c, pr.shortcut).FontSize(10.5).Font(FontMono).TextColor(ColorTextMuted).NoWrap().Shrink(0)
				}
			})
			if row.Clicked() && imgW > 0 {
				if pr.fit {
					st.Viewport.Fit()
				} else if pr.fitWidth {
					st.Viewport.FitWidth(stageW, stageH, imgW, imgH, insets)
				} else {
					st.Viewport.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, pr.scale/ds, false, insets)
				}
				*openPtr = false
			}
		}

		// When inline slider isn't visible (narrow inspect or top-right edit trigger), include compact slider row at bottom
		if anchorID != "inspect" || compact {
			myui.Box(c).FillWidth().Height(1).Margin(2, 6).Background(ColorHairline)
			myui.Box(c).FillWidth().Padding(2, 4).Children(func() {
				a.buildLogZoomTrack(c, "zoom-vernier-dial", 0, stageW, stageH, imgW, imgH, insets)
			})
		}
	})
}
