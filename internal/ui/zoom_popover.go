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
	zoomVernierPixels  = 220.0 // Horizontal pixels across the full logarithmic dial span
)

// ZoomUIState tracks the minimalist iOS Camera-style zoom pill, inline percentage
// scrubbing, and etched Liquid Glass tick scrubber dragging.
type ZoomUIState struct {
	inspectOpen   bool
	quickEditOpen bool
	annotateOpen  bool

	scrubbing       bool
	scrubMoved      bool
	scrubStartX     float32
	scrubStartScale float32

	dialDragging  bool
	dialStartX    float32
	dialStartLogT float64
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

// buildZoomCluster renders a minimalist iOS Camera-style focal pill (e.g. "46%")
// across Inspect (bottom dock), Quick Edit (top-right), and Annotate (top-right).
//   - Click: unfurls a pure Liquid Glass iOS Camera zoom scrubber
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
	curScale := st.Viewport.EffectiveScale(stageW, stageH, imgW, imgH, insets)
	openPtr := a.zoom.openPtr(anchorID)

	pctMinW := float32(50)
	pctH := float32(30)
	pctFont := float32(12)
	if compact {
		pctMinW = 46
		pctH = 26
		pctFont = 11.5
	}

	zoomLbl := fmt.Sprintf("%d%%", pct)
	pctBtn := myui.Box(c.Key("zoom-pct-" + anchorID)).
		MinWidth(pctMinW).Height(pctH).Padding(0, 10).Radius(pctH * 0.5).Center().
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
			if ev.Clicks >= 2 {
				a.zoom.scrubbing = false
				a.zoom.scrubMoved = false
				a.zoom.closeAll()
				st.Viewport.ToggleFitOrActual(-1, -1, stageW, stageH, imgW, imgH, insets)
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

	// Unfurled Minimalist iOS Camera Zoom Scrubber:
	// One compact pure Liquid Glass pill (256 × ~62) containing ONLY:
	//   1) Borderless iOS Camera focal stops: 适应 · 0.5× · 1× · 2× · 4×
	//   2) Fine vertical ticks etched directly onto the glass + luminous cyan center line
	myui.PopoverBase(c, pctBtn, openPtr, func(panel myui.Element) {
		if anchorID == "inspect" {
			panel.AttachTo(pctBtn, myui.AnchorTop, myui.AnchorBottom).Margin(0, 0, 10, 0)
		} else {
			panel.AttachTo(pctBtn, myui.AnchorBottom, myui.AnchorTop).Margin(10, 0, 0, 0)
		}
		panel.Width(256).Padding(7, 12, 7, 12).Gap(4).
			Label(tr.ZoomFineHeading)
		a.styleFloatingMenuPanel(panel, 26)

		isFit := st.Viewport.IsAtFit(stageW, stageH, imgW, imgH, insets)

		// Row 1: Borderless iOS Camera Focal Stops (适应 · 0.5× · 1× · 2× · 4×)
		stops := []struct {
			key   string
			label string
			fit   bool
			scale float32
		}{
			{"fit", tr.Fit, true, 0},
			{"0.5x", "0.5×", false, 0.5},
			{"1x", "1×", false, 1.0},
			{"2x", "2×", false, 2.0},
			{"4x", "4×", false, 4.0},
		}
		myui.Row(c.Key("zoom-cam-stops")).FillWidth().Justify(myui.SpaceBetween).AlignItems(myui.Center).Gap(2).Children(func() {
			for _, pr := range stops {
				pr := pr
				act := (pr.fit && isFit) || (!pr.fit && !isFit && pct == int(math.Round(float64(pr.scale)*100)))
				stopBtn := myui.Box(c.Key("zf-pre-" + pr.key)).
					Grow(1).Height(22).Center().Radius(11).
					Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
					Cursor(myui.CursorPointer).
					Label(pr.label)
				fg := myui.RGBA(226, 232, 240, 0.72)
				if act {
					stopBtn.Background(myui.RGBA(255, 255, 255, 0.16))
					fg = ColorAccentBright
				} else if stopBtn.Hovered() {
					stopBtn.Background(myui.RGBA(255, 255, 255, 0.08))
					fg = ColorTextPrimary
				}
				stopBtn.Children(func() {
					tv := myui.Text(c, pr.label).FontSize(11).FontWeight(600).TextColor(fg).NoWrap().Shrink(0)
					if !pr.fit {
						tv.Font("monospace").FontFeatures("tnum")
					}
				})
				if stopBtn.Clicked() && imgW > 0 {
					if pr.fit {
						st.Viewport.Fit()
					} else {
						st.Viewport.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, pr.scale, false, insets)
					}
				}
			}
		})

		// Row 2: Pure Etched Vertical Tick Scrubber (directly on the Liquid Glass surface)
		fitScale := st.Viewport.FitScale(stageW, stageH, imgW, imgH, insets)
		curLogT := scaleToLogSlider(curScale)
		fitLogT := scaleToLogSlider(fitScale)

		vernier := myui.Box(c.Key("zoom-vernier-dial")).
			FillWidth().Height(26).
			Cursor(myui.CursorResizeEW).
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
					st.Viewport.ToggleFitOrActual(-1, -1, stageW, stageH, imgW, imgH, insets)
					return true
				}
				a.zoom.dialDragging = true
				a.zoom.dialStartX = ev.X
				a.zoom.dialStartLogT = scaleToLogSlider(st.Viewport.EffectiveScale(stageW, stageH, imgW, imgH, insets))
				return true
			case myui.InputPointerMove:
				if !a.zoom.dialDragging {
					return false
				}
				// Dragging left scrubs toward higher magnification (zoom in); right zooms out.
				dx := float64(ev.X - a.zoom.dialStartX)
				nextT := clampF64(a.zoom.dialStartLogT-dx/zoomVernierPixels, 0, 1)
				nextScale := logSliderToScale(nextT)
				gentleSnap := ev.Mods&(myui.Shift|myui.Alt) == 0
				if gentleSnap && math.Abs(float64(nextScale-1.0)) <= 0.028 {
					nextScale = 1.0
				}
				st.Viewport.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, nextScale, gentleSnap, insets)
				return true
			case myui.InputPointerUp:
				if a.zoom.dialDragging {
					a.zoom.dialDragging = false
					return true
				}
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

		vernier.Draw(func(p *myui.Painter, r myui.Rect) {
			cx := r.X + r.W*0.5
			halfW := max(r.W*0.5-6, 1)
			baseY := r.Y + r.H - 3

			p.Clip(r, 8, func() {
				// Logarithmic octave ticks: 2^-4 (6.25%) to 2^4 (1600%), 5 subdivisions per octave
				const subDiv = 5
				for step := -4 * subDiv; step <= 4*subDiv; step++ {
					oct := float64(step) / float64(subDiv)
					sc := float32(math.Pow(2.0, oct))
					if sc < zoomSliderMinScale || sc > zoomSliderMaxScale {
						continue
					}
					t := scaleToLogSlider(sc)
					x := cx + float32((t-curLogT)*zoomVernierPixels)
					if x < r.X+2 || x > r.X+r.W-2 {
						continue
					}
					edgeNorm := math.Abs(float64(x-cx)) / float64(halfW)
					fade := float32(math.Cos(clampF64(edgeNorm, 0, 1) * math.Pi * 0.48))
					if fade <= 0.06 {
						continue
					}

					isMajor := step%subDiv == 0
					isOne := step == 0
					tickH := float32(7)
					tickW := float32(1.0)
					tickCol := myui.RGBA(241, 245, 249, 0.30*fade)
					if isOne {
						tickH = 14
						tickW = 1.5
						tickCol = myui.RGBA(125, 211, 252, 0.90*fade)
					} else if isMajor {
						tickH = 11.5
						tickW = 1.25
						tickCol = myui.RGBA(248, 250, 252, 0.78*fade)
					}
					tickPath := (&myui.Path{}).MoveTo(x, baseY-tickH).LineTo(x, baseY).Cap(myui.RoundCap)
					p.StrokePath(tickPath, tickW, tickCol)
				}

				// Subtle cyan dot marking Fit position on the scale
				fitX := cx + float32((fitLogT-curLogT)*zoomVernierPixels)
				if fitX >= r.X+6 && fitX <= r.X+r.W-6 {
					p.Fill(myui.Rect{X: fitX - 2, Y: r.Y + 2, W: 4, H: 4}, myui.RGBA(56, 189, 248, 0.72), 2)
				}

				// Crisp center indicator needle
				needle := (&myui.Path{}).MoveTo(cx, r.Y+3).LineTo(cx, baseY+1).Cap(myui.RoundCap)
				p.StrokePath(needle, 4.2, myui.RGBA(56, 189, 248, 0.22))
				p.StrokePath(needle, 1.8, ColorAccentCyan)
			})
		})
	})
}
