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
	zoomSliderMinScale = 0.05  // 5% (0.05×)
	zoomSliderMaxScale = 16.0  // 1600% (16×)
	zoomSliderLogSpan  = 320.0 // 16.0 / 0.05
	zoomTrackPad       = float32(7.0)
)

// ZoomUIState tracks zoom percentage scrubbing, menu popover state, and inline logarithmic slider dragging.
type ZoomUIState struct {
	inspectOpen   bool
	compareOpen   bool
	quickEditOpen bool
	annotateOpen  bool

	customDraft string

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
	case "compare":
		return "compare-zoom-pct"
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
	case "compare":
		return &z.compareOpen
	case "quickedit":
		return &z.quickEditOpen
	case "annotate":
		return &z.annotateOpen
	default:
		return &z.inspectOpen
	}
}

func (z *ZoomUIState) closeAll() bool {
	was := z.inspectOpen || z.compareOpen || z.quickEditOpen || z.annotateOpen
	z.inspectOpen = false
	z.compareOpen = false
	z.quickEditOpen = false
	z.annotateOpen = false
	z.customDraft = ""
	z.dialDragging = false
	return was
}

func (z *ZoomUIState) anyOpen() bool {
	return z.inspectOpen || z.compareOpen || z.quickEditOpen || z.annotateOpen
}

func parseZoomPercentInput(raw string) (float64, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimSpace(strings.TrimSuffix(s, "%"))
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0, false
	}
	return clampF64(v, float64(app.MinZoomScale)*100.0, float64(app.MaxZoomScale)*100.0), true
}

// Tool overlays that handle their own scroll gestures can request just the zoom step.
func (a *AppUI) handleCanvasWheelZoom(ev myui.InputEvent, stageW, stageH, imgW, imgH float32, insets app.SafeInsets) {
	a.zoomViewportByWheel(ev, wheelPane{
		vp: &a.State.Viewport, width: stageW, height: stageH,
		imgW: imgW, imgH: imgH, insets: insets,
	})
}

func (a *AppUI) zoomViewportByWheel(ev myui.InputEvent, pane wheelPane) bool {
	vp, insets := pane.vp, pane.insets
	stageW, stageH := pane.width, pane.height
	imgW, imgH := pane.imgW, pane.imgH
	if ev.DY == 0 || imgW <= 0 || imgH <= 0 {
		return false
	}
	a.wheelPan = wheelPanAnimation{}
	a.noteInteractiveGesture(ev.Time)
	fine := ev.Mods&myui.Alt != 0
	if fine {
		cur := vp.EffectiveScale(stageW, stageH, imgW, imgH, insets)
		steps := math.Copysign(1, float64(ev.DY))
		if ev.Precise {
			steps = clampF64(float64(ev.DY)/12, -4, 4)
		}
		target := cur * float32(math.Pow(1.015, -steps))
		vp.SetScaleContinuous(ev.X, ev.Y, stageW, stageH, imgW, imgH, target, false, insets)
	} else if ev.Precise {
		cur := vp.EffectiveScale(stageW, stageH, imgW, imgH, insets)
		target := cur * float32(math.Pow(1.012, clampF64(float64(-ev.DY), -40, 40)))
		vp.SetScaleContinuous(ev.X, ev.Y, stageW, stageH, imgW, imgH, target, true, insets)
	} else {
		factor := float32(1.14)
		if ev.DY > 0 {
			factor = 1.0 / 1.14
		}
		vp.ZoomAt(ev.X, ev.Y, stageW, stageH, imgW, imgH, factor, insets)
	}

	if vp != &a.State.Viewport {
		a.syncComparePartner(pane.slot, stageW, stageH, insets)
	} else if !fine {
		a.requestFullResIfNeeded(a.State.Playlist.Current(), *vp, false)
	}
	return true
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
	a.buildLogZoomTrackForViewport(c, key, width, &a.State.Viewport, stageW, stageH, imgW, imgH, insets, nil)
}

func (a *AppUI) buildLogZoomTrackForViewport(
	c *myui.Context,
	key string,
	width float32,
	vp *app.Viewport,
	stageW, stageH, imgW, imgH float32,
	insets app.SafeInsets,
	onChanged func(),
) {
	if vp == nil {
		return
	}
	ds := vp.DeviceRatio()
	fitScalePhys := vp.FitScale(stageW, stageH, imgW, imgH, insets) * ds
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
				vp.Fit()
				if onChanged != nil {
					onChanged()
				}
				return
			}
			if math.Abs(t-oneLogT) <= 0.016 {
				vp.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, vp.ActualScale(), false, insets)
				if onChanged != nil {
					onChanged()
				}
				return
			}
		}
		nextPhysScale := logSliderToScale(t)
		vp.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, nextPhysScale/ds, false, insets)
		if onChanged != nil {
			onChanged()
		}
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
					vp.Fit()
				}
				vp.ToggleFitOrActual(cx, cy, stageW, stageH, imgW, imgH, insets)
				if onChanged != nil {
					onChanged()
				}
				return true
			}
			a.zoom.wasAtFitOnDown = vp.IsAtFit(stageW, stageH, imgW, imgH, insets)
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
			if a.stepViewportZoomByScroll(ev, vp, stageW, stageH, imgW, imgH, insets) && onChanged != nil {
				onChanged()
			}
			return true
		}
		return false
	})

	curScalePhys := vp.EffectiveScale(stageW, stageH, imgW, imgH, insets) * ds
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
// paired with a crisp vertical Studio Dropdown Menu for the primary viewport.
func (a *AppUI) buildZoomCluster(
	c *myui.Context,
	anchorID string,
	stageW, stageH, imgW, imgH float32,
	insets app.SafeInsets,
	compact bool,
) {
	a.buildZoomClusterForViewport(c, anchorID, &a.State.Viewport, stageW, stageH, imgW, imgH, insets, compact, nil)
}

func (a *AppUI) buildZoomClusterForViewport(
	c *myui.Context,
	anchorID string,
	vp *app.Viewport,
	stageW, stageH, imgW, imgH float32,
	insets app.SafeInsets,
	compact bool,
	onChanged func(),
) {
	if vp == nil {
		return
	}
	tr := a.tr()

	pct := 100
	if imgW > 0 && imgH > 0 {
		pct = vp.Percent(stageW, stageH, imgW, imgH, insets)
	}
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
				vp.ToggleFitOrActual(cx, cy, stageW, stageH, imgW, imgH, insets)
				if onChanged != nil {
					onChanged()
				}
				return true
			}
			a.zoom.scrubbing = true
			a.zoom.scrubMoved = false
			a.zoom.scrubStartX = ev.X
			a.zoom.scrubStartScale = vp.EffectiveScale(stageW, stageH, imgW, imgH, insets)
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
				vp.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, target, false, insets)
				if onChanged != nil {
					onChanged()
				}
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
					a.zoom.customDraft = ""
				}
				*openPtr = want
			}
			return true
		case myui.InputScroll:
			a.noteInteractiveGesture(ev.Time)
			if a.stepViewportZoomByScroll(ev, vp, stageW, stageH, imgW, imgH, insets) && onChanged != nil {
				onChanged()
			}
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

	// Sleek vertical Studio Zoom Dropdown Menu (172px wide, compact rows with active checkmarks & exact % entry)
	myui.PopoverBase(c, pctBtn, openPtr, func(panel myui.Element) {
		if anchorID == "inspect" || anchorID == "compare" {
			panel.AttachTo(pctBtn, myui.AnchorTop, myui.AnchorBottom).Margin(0, 0, 8, 0)
		} else {
			panel.AttachTo(pctBtn, myui.AnchorBottom, myui.AnchorTop).Margin(8, 0, 0, 0)
		}
		panel.Width(172).Padding(4).Gap(2).Label(tr.ZoomFineHeading)
		a.styleAcrylicPopover(panel, RadiusContainer)

		isFit := vp.IsAtFit(stageW, stageH, imgW, imgH, insets)
		curPct := pct
		ds := vp.DeviceRatio()

		stops := []struct {
			key       string
			label     string
			shortcut  string
			fit       bool
			fitWidth  bool
			fitHeight bool
			scale     float32
		}{
			{"fit", tr.Fit, a.scLabel(app.ShortcutFitStage), true, false, false, 0},
			{"fitw", tr.ZoomStopFitWidth, a.scLabel(app.ShortcutFitWidth), false, true, false, 0},
			{"fith", tr.ZoomStopFitHeight, "", false, false, true, 0},
			{"0.5x", "50%", "", false, false, false, 0.5},
			{"1x", "100%", a.scLabel(app.ShortcutActualSize), false, false, false, 1.0},
			{"2x", "200%", "", false, false, false, 2.0},
			{"4x", "400%", "", false, false, false, 4.0},
		}

		for idx, pr := range stops {
			pr := pr
			if idx == 3 {
				myui.Box(c).FillWidth().Height(1).Margin(2, 6).Background(ColorHairline)
			}
			act := (pr.fit && isFit) ||
				(pr.fitWidth && vp.FitWidthMode) ||
				(pr.fitHeight && vp.FitHeightMode) ||
				(!pr.fit && !pr.fitWidth && !pr.fitHeight && !isFit && !vp.FitWidthMode && !vp.FitHeightMode && curPct == int(math.Round(float64(pr.scale)*100)))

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
				if !pr.fit && !pr.fitWidth && !pr.fitHeight {
					tv.Font(FontMono).FontFeatures("tnum")
				}
				if pr.shortcut != "" {
					myui.Text(c, pr.shortcut).FontSize(10.5).Font(FontMono).TextColor(ColorTextMuted).NoWrap().Shrink(0)
				}
			})
			if row.Clicked() && imgW > 0 {
				if pr.fit {
					vp.Fit()
				} else if pr.fitWidth {
					vp.FitWidth(stageW, stageH, imgW, imgH, insets)
				} else if pr.fitHeight {
					vp.FitHeight(stageW, stageH, imgW, imgH, insets)
				} else {
					vp.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, pr.scale/ds, false, insets)
				}
				if onChanged != nil {
					onChanged()
				}
				*openPtr = false
				a.zoom.customDraft = ""
			}
		}

		// Compact single-line exact zoom percentage entry (Enter applies, Esc cancels)
		myui.Box(c).FillWidth().Height(1).Margin(2, 6).Background(ColorHairline)
		myui.Box(c).FillWidth().Padding(1, 4).Children(func() {
			inpWrap := myui.Row(c.Key("zf-custom-row-"+anchorID)).
				FillWidth().Height(26).Padding(0, 7).Gap(4).
				AlignItems(myui.Center).Radius(RadiusControl).
				Background(ColorMatteTrackBg).Border(1, ColorMatteBorder)
			inpWrap.Children(func() {
				inp := myui.TextInputBase(c.Key("zf-custom-pct-"+anchorID), &a.zoom.customDraft).
					Grow(1).MinWidth(0).Height(22).Padding(0).
					FontSize(11.5).Font(FontMono).FontFeatures("tnum").
					Background(myui.Transparent).Border(0, myui.Transparent).
					FocusRingColor(myui.Transparent).TextColor(ColorTextPrimary).
					Placeholder(tr.ZoomCustomPlaceholder).
					Label(tr.ZoomCustomPlaceholder)
				if inp.Focused() {
					inpWrap.Border(1, ColorAccentBorder)
				}
				myui.Text(c, "%").FontSize(11).Font(FontMono).TextColor(ColorTextMuted).NoWrap().Shrink(0)
				if inp.Submitted() {
					if targetPct, ok := parseZoomPercentInput(a.zoom.customDraft); ok && imgW > 0 {
						vp.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, (float32(targetPct)/100.0)/ds, false, insets)
						if onChanged != nil {
							onChanged()
						}
					}
					*openPtr = false
					a.zoom.customDraft = ""
				}
			})
		})

		// When inline slider isn't visible (narrow inspect/compare or top-right edit trigger), include compact slider row at bottom
		if (anchorID != "inspect" && anchorID != "compare") || compact {
			myui.Box(c).FillWidth().Height(1).Margin(2, 6).Background(ColorHairline)
			myui.Box(c).FillWidth().Padding(2, 4).Children(func() {
				a.buildLogZoomTrackForViewport(c, "zoom-vernier-dial", 0, vp, stageW, stageH, imgW, imgH, insets, onChanged)
			})
		}
	})
}
