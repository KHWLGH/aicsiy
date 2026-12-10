package ui

import (
	"fmt"
	"math"
	"time"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

const (
	zoomSliderMinScale = 0.05  // 5% (0.05×)
	zoomSliderMaxScale = 16.0  // 1600% (16×)
	zoomSliderLogSpan  = 320.0 // 16.0 / 0.05
	zoomTrackPad       = float32(8.0)
)

// ZoomUIState tracks the minimalist zoom pill, inline percentage scrubbing,
// and 1:1 direct-manipulation logarithmic zoom slider dragging.
type ZoomUIState struct {
	inspectOpen   bool
	quickEditOpen bool
	annotateOpen  bool

	scrubbing       bool
	scrubMoved      bool
	scrubStartX     float32
	scrubStartScale float32

	dialDragging   bool
	dialBoxW       float32
	wasAtFitOnDown bool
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

// buildZoomCluster renders a minimalist focal percentage pill (e.g. "46%")
// across Inspect (bottom dock), Quick Edit (top-right), and Annotate (top-right).
//   - Click: unfurls a pure Liquid Glass zoom popover with focal stops & 1:1 logarithmic zoom slider
//   - Horizontal drag: stepless continuous zoom directly on the pill
//   - Mouse wheel: ±1% micro-trim
//   - Double-click: quick toggle between Fit and 100% (1:1)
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

	pctMinW := float32(54)
	pctH := float32(30)
	pctFont := float32(12)
	if compact {
		pctMinW = 50
		pctH = 26
		pctFont = 11.5
	}

	zoomLbl := fmt.Sprintf("%d%%", pct)
	pctBtn := myui.Box(c.Key("zoom-pct-" + anchorID)).
		MinWidth(pctMinW).Height(pctH).Padding(0, 10).Radius(RadiusControl).Center().
		Cursor(myui.CursorResizeEW).
		Tooltip(tr.ZoomFineHeading).
		Label(zoomLbl)
	StyleMattePill(pctBtn, RadiusControl, *openPtr, pctBtn.Hovered())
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
				cx, cy := st.Viewport.AnchorCenter(stageW, stageH, imgW, imgH, insets)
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
			a.stepZoomPillByScroll(ev, stageW, stageH, imgW, imgH, insets)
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

	// Unfurled Liquid Glass Zoom Popover:
	//   1) Focal stops: 适应 · 0.5× · 1× · 2× · 4×
	//   2) 1:1 Direct-Manipulation Logarithmic Zoom Track with etched ticks & zero-offset thumb dot
	myui.PopoverBase(c, pctBtn, openPtr, func(panel myui.Element) {
		if anchorID == "inspect" {
			panel.AttachTo(pctBtn, myui.AnchorTop, myui.AnchorBottom).Margin(0, 0, 10, 0)
		} else {
			panel.AttachTo(pctBtn, myui.AnchorBottom, myui.AnchorTop).Margin(10, 0, 0, 0)
		}
		panel.Width(296).Padding(8, 12, 10, 12).Gap(6).
			Label(tr.ZoomFineHeading)
		a.styleAcrylicPopover(panel, RadiusModal)

		isFit := st.Viewport.IsAtFit(stageW, stageH, imgW, imgH, insets)
		curPct := st.Viewport.Percent(stageW, stageH, imgW, imgH, insets)
		ds := st.Viewport.DeviceRatio()

		// Row 1: Focal Stops (适应 · 适宽 · 0.5× · 1× · 2× · 4×)
		stops := []struct {
			key      string
			label    string
			fit      bool
			fitWidth bool
			scale    float32
		}{
			{"fit", tr.Fit, true, false, 0},
			{"fitw", tr.ZoomStopFitWidth, false, true, 0},
			{"0.5x", "0.5×", false, false, 0.5},
			{"1x", "1×", false, false, 1.0},
			{"2x", "2×", false, false, 2.0},
			{"4x", "4×", false, false, 4.0},
		}
		myui.Row(c.Key("zoom-cam-stops")).FillWidth().Justify(myui.SpaceBetween).AlignItems(myui.Center).Gap(3).Children(func() {
			for _, pr := range stops {
				pr := pr
				act := (pr.fit && isFit) ||
					(pr.fitWidth && st.Viewport.FitWidthMode) ||
					(!pr.fit && !pr.fitWidth && !isFit && !st.Viewport.FitWidthMode && curPct == int(math.Round(float64(pr.scale)*100)))
				stopBtn := myui.Box(c.Key("zf-pre-" + pr.key)).
					Grow(1).Height(24).Center().Radius(RadiusControl).
					Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
					Cursor(myui.CursorPointer).
					Label(pr.label)
				fg := myui.RGBA(226, 232, 240, 0.76)
				if act {
					stopBtn.Background(myui.RGBA(255, 255, 255, 0.16)).Border(1, myui.RGBA(255, 255, 255, 0.22))
					fg = ColorAccentBright
				} else if stopBtn.Hovered() {
					stopBtn.Background(myui.RGBA(255, 255, 255, 0.08))
					fg = ColorTextPrimary
				}
				stopBtn.Children(func() {
					tv := myui.Text(c, pr.label).FontSize(11).FontWeight(600).TextColor(fg).NoWrap().Shrink(0)
					if !pr.fit && !pr.fitWidth {
						tv.Font(FontMono).FontFeatures("tnum")
					}
				})
				if stopBtn.Clicked() && imgW > 0 {
					if pr.fit {
						st.Viewport.Fit()
					} else if pr.fitWidth {
						st.Viewport.FitWidth(stageW, stageH, imgW, imgH, insets)
					} else {
						st.Viewport.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, pr.scale/ds, false, insets)
					}
				}
			}
		})

		// Row 2: 1:1 Direct-Manipulation Logarithmic Zoom Track & Zero-Offset Thumb Dot
		fitScalePhys := st.Viewport.FitScale(stageW, stageH, imgW, imgH, insets) * ds
		fitLogT := scaleToLogSlider(fitScalePhys)
		oneLogT := scaleToLogSlider(1.0)

		applyTrackPointer := func(localX float32, mods myui.Modifiers) {
			boxW := a.zoom.dialBoxW
			if boxW <= 1 {
				boxW = 272 // Exact content width of panel (296 - 2*12)
			}
			tw := max(boxW-2*zoomTrackPad, 1)
			t := clampF64(float64(localX-zoomTrackPad)/float64(tw), 0, 1)
			gentleSnap := mods&(myui.Shift|myui.Alt) == 0
			if gentleSnap {
				if math.Abs(t-fitLogT) <= 0.014 {
					st.Viewport.Fit()
					return
				}
				if math.Abs(t-oneLogT) <= 0.014 {
					st.Viewport.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, st.Viewport.ActualScale(), false, insets)
					return
				}
			}
			nextPhysScale := logSliderToScale(t)
			st.Viewport.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, nextPhysScale/ds, false, insets)
		}

		vernier := myui.Box(c.Key("zoom-vernier-dial")).
			FillWidth().Height(24).
			Cursor(myui.CursorPointer).
			Label("Zoom Vernier Dial")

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
					cx, cy := st.Viewport.AnchorCenter(stageW, stageH, imgW, imgH, insets)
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
				a.stepZoomPillByScroll(ev, stageW, stageH, imgW, imgH, insets)
				return true
			}
			return false
		})

		curScalePhys := st.Viewport.EffectiveScale(stageW, stageH, imgW, imgH, insets) * ds
		curLogT := scaleToLogSlider(curScalePhys)
		hot := vernier.Hovered() || a.zoom.dialDragging

		vernier.Draw(func(p *myui.Painter, r myui.Rect) {
			a.zoom.dialBoxW = r.W
			midY := r.Y + r.H*0.5
			tx := r.X + zoomTrackPad
			tw := max(r.W-2*zoomTrackPad, 1)

			// 1. Etched logarithmic octave ticks centered cleanly along the track axis
			const subDiv = 4
			for step := -4 * subDiv; step <= 4*subDiv; step++ {
				oct := float64(step) / float64(subDiv)
				sc := float32(math.Pow(2.0, oct))
				if sc < zoomSliderMinScale || sc > zoomSliderMaxScale {
					continue
				}
				t := float32(scaleToLogSlider(sc))
				x := tx + t*tw
				isMajor := step%subDiv == 0
				isOne := step == 0
				tickH := float32(5.0)
				tickW := float32(1.0)
				tickCol := myui.RGBA(241, 245, 249, 0.16)
				if isOne {
					tickH = 11.0
					tickW = 1.3
					tickCol = myui.RGBA(248, 250, 252, 0.45)
				} else if isMajor {
					tickH = 8.5
					tickW = 1.1
					tickCol = myui.RGBA(248, 250, 252, 0.30)
				}
				p.Line(x, midY-tickH*0.5, x, midY+tickH*0.5, tickW, tickCol)
			}

			// 2. Base recessed track + Fit reference notch
			p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: tw, H: 3}, myui.RGBA(255, 255, 255, 0.18), 1.5)
			fitX := tx + float32(fitLogT)*tw
			p.Fill(myui.Rect{X: fitX - 0.75, Y: midY - 4.5, W: 1.5, H: 9}, ColorAccentBright.Alpha(0.58), 0.75)

			// 3. Active cyan zoom span from Fit to current thumb position
			kx := tx + float32(curLogT)*tw
			spanL := min(fitX, kx)
			spanR := max(fitX, kx)
			if spanR-spanL > 0.5 {
				p.Fill(myui.Rect{X: spanL, Y: midY - 1.5, W: spanR - spanL, H: 3}, ColorAccentCyan, 1.5)
			}

			// 4. Crisp zero-offset circular Zoom Thumb Dot centered at (kx, midY)
			knobR := float32(6.0)
			if hot {
				knobR = 7.0
				p.Fill(myui.Rect{X: kx - 10, Y: midY - 10, W: 20, H: 20}, ColorAccentSoft, 10)
			}
			knobRect := myui.Rect{X: kx - knobR, Y: midY - knobR, W: knobR * 2, H: knobR * 2}
			p.Fill(knobRect, ColorTextPrimary, knobR)
			p.Stroke(knobRect, myui.RGBA(0, 0, 0, 0.38), knobR, 1.0)
		})
	})
}
