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
	zoomVernierPixels  = 240.0 // Horizontal pixels across the full logarithmic lens barrel span
)

// ZoomUIState tracks the Camera Optical Zoom Dial popover, inline percentage scrubbing,
// and lens-barrel vernier ring dragging.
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

func formatOpticalMag(scale float32, isFit bool) string {
	if isFit {
		return "FIT"
	}
	if scale >= 10 {
		return fmt.Sprintf("%.0f×", scale)
	}
	if math.Abs(float64(scale)-math.Round(float64(scale)*10)/10) < 0.04 {
		return fmt.Sprintf("%.1f×", scale)
	}
	return fmt.Sprintf("%.2f×", scale)
}

// buildZoomCluster renders a cohesive camera-style optical magnification capsule [ -  46%  + ]
// across Inspect (bottom dock), Quick Edit (top-right), and Annotate (top-right).
// Clicking the readout unfurls a Leica / iOS Camera inspired Optical Zoom Dial with circular focal stops
// (FIT · 0.5× · 1× · 2× · 4×) and a draggable/scrollable logarithmic vernier lens barrel scale.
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

	btnSz := float32(28)
	pctMinW := float32(52)
	pctH := float32(28)
	pctFont := float32(12)
	if compact {
		btnSz = 26
		pctMinW = 46
		pctH = 26
		pctFont = 11.5
	}

	var pctBtn myui.Element

	capsule := myui.Row(c.Key("zoom-capsule-" + anchorID)).
		Height(pctH+2).Padding(1, 2).Gap(1).
		AlignItems(myui.Center).
		Radius((pctH + 2) * 0.5).
		Background(myui.RGBA(0, 0, 0, 0.22))

	capsule.Children(func() {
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
			myui.Icon(c, IconMinus).Size(13, 13).TextColor(minusCol)
		})
		if minusBtn.Clicked() && imgW > 0 {
			if c.Modifiers()&(myui.Alt|myui.Shift) != 0 {
				st.Viewport.StepPercent(stageW, stageH, imgW, imgH, -1, insets)
			} else {
				cx, cy := st.Viewport.AnchorCenter(stageW, stageH, imgW, imgH, insets)
				st.Viewport.ZoomAt(cx, cy, stageW, stageH, imgW, imgH, 1.0/1.15, insets)
			}
		}

		// Center Optical Readout (Click -> Camera Zoom Dial | Drag -> Stepless Scrub | Wheel -> ±1%)
		zoomLbl := fmt.Sprintf("%d%%", pct)
		pctBtn = myui.Box(c.Key("zoom-pct-" + anchorID)).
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
			myui.Icon(c, IconPlus).Size(13, 13).TextColor(plusCol)
		})
		if plusBtn.Clicked() && imgW > 0 {
			if c.Modifiers()&(myui.Alt|myui.Shift) != 0 {
				st.Viewport.StepPercent(stageW, stageH, imgW, imgH, +1, insets)
			} else {
				cx, cy := st.Viewport.AnchorCenter(stageW, stageH, imgW, imgH, insets)
				st.Viewport.ZoomAt(cx, cy, stageW, stageH, imgW, imgH, 1.15, insets)
			}
		}
	})

	// Unfurled Camera Optical Zoom Dial (Liquid Glass focal ring + sliding vernier lens barrel scale)
	myui.PopoverBase(c, pctBtn, openPtr, func(panel myui.Element) {
		panel.AttachTo(pctBtn, myui.AnchorBottom, myui.AnchorTop).
			Margin(10, 0, 0, 0).
			Width(316).Padding(12, 14, 14, 14).Gap(10).
			Label(tr.ZoomFineHeading)
		a.styleFloatingMenuPanel(panel, 20)

		isFit := st.Viewport.IsAtFit(stageW, stageH, imgW, imgH, insets)
		magLabel := formatOpticalMag(curScale, isFit)

		// Row 1: Camera Viewfinder Optical Readout + Whisper-Quiet ±1% Micro-Trim Chevrons
		myui.Row(c.Key("zoom-cam-hdr")).FillWidth().AlignItems(myui.Center).Gap(6).Children(func() {
			myui.Text(c, tr.ZoomFineHeading).FontSize(11).FontWeight(500).TextColor(myui.Hex("#94A3B8")).NoWrap().Shrink(0)
			myui.Spacer(c)

			decBtn := myui.Box(c.Key("zoom-fine-dec")).
				Size(24, 24).Center().Radius(12).Shrink(0).
				Cursor(myui.CursorPointer).
				Tooltip("-1%").Label("-1%")
			decCol := myui.Hex("#94A3B8")
			if decBtn.Hovered() {
				decBtn.Background(myui.RGBA(255, 255, 255, 0.12))
				decCol = ColorTextPrimary
			}
			decBtn.Children(func() {
				myui.Icon(c, IconChevronLeft).Size(12, 12).TextColor(decCol)
			})
			if decBtn.Clicked() && imgW > 0 {
				st.Viewport.StepPercent(stageW, stageH, imgW, imgH, -1, insets)
			}

			myui.Row(c).Height(24).Padding(0, 8).Gap(5).AlignItems(myui.Center).Radius(12).
				Background(myui.RGBA(0, 0, 0, 0.28)).Shrink(0).
				Children(func() {
					myui.Text(c, fmt.Sprintf("%d%%", pct)).
						FontSize(12).FontWeight(600).Font("monospace").FontFeatures("tnum").TextColor(ColorTextPrimary).NoWrap().Shrink(0)
					myui.Text(c, magLabel).
						FontSize(10.5).Font("monospace").FontFeatures("tnum").TextColor(ColorAccentBright).NoWrap().Shrink(0)
				})

			incBtn := myui.Box(c.Key("zoom-fine-inc")).
				Size(24, 24).Center().Radius(12).Shrink(0).
				Cursor(myui.CursorPointer).
				Tooltip("+1%").Label("+1%")
			incCol := myui.Hex("#94A3B8")
			if incBtn.Hovered() {
				incBtn.Background(myui.RGBA(255, 255, 255, 0.12))
				incCol = ColorTextPrimary
			}
			incBtn.Children(func() {
				myui.Icon(c, IconChevronRight).Size(12, 12).TextColor(incCol)
			})
			if incBtn.Clicked() && imgW > 0 {
				st.Viewport.StepPercent(stageW, stageH, imgW, imgH, +1, insets)
			}
		})

		// Row 2: Camera Focal Magnification Ring Stops: (适应) (0.5×) (1×) (2×) (4×)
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
		myui.Row(c.Key("zoom-cam-stops")).FillWidth().Justify(myui.SpaceBetween).AlignItems(myui.Center).Gap(6).Children(func() {
			for _, pr := range stops {
				pr := pr
				act := (pr.fit && isFit) || (!pr.fit && !isFit && pct == int(math.Round(float64(pr.scale)*100)))
				ring := myui.Box(c.Key("zf-pre-" + pr.key)).
					Grow(1).Height(28).Center().Radius(14).
					Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
					Cursor(myui.CursorPointer).
					Label(pr.label)
				fg := myui.Hex("#CBD5E1")
				if act {
					ring.Background(myui.RGBA(255, 255, 255, 0.17)).Border(1, ColorAccentBorder)
					fg = ColorTextPrimary
				} else if ring.Hovered() {
					ring.Background(myui.RGBA(255, 255, 255, 0.11)).Border(1, myui.RGBA(255, 255, 255, 0.20))
					fg = ColorTextPrimary
				} else {
					ring.Background(myui.RGBA(255, 255, 255, 0.05)).Border(1, myui.RGBA(255, 255, 255, 0.09))
				}
				ring.Children(func() {
					tv := myui.Text(c, pr.label).FontSize(11).FontWeight(600).TextColor(fg).NoWrap().Shrink(0)
					if !pr.fit {
						tv.Font("monospace").FontFeatures("tnum")
					}
				})
				if ring.Clicked() && imgW > 0 {
					if pr.fit {
						st.Viewport.Fit()
					} else {
						st.Viewport.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, pr.scale, false, insets)
					}
				}
			}
		})

		// Row 3: Interactive Camera Lens Barrel Vernier Scale (drag left/right like turning a lens ring!)
		fitScale := st.Viewport.FitScale(stageW, stageH, imgW, imgH, insets)
		curLogT := scaleToLogSlider(curScale)
		fitLogT := scaleToLogSlider(fitScale)

		vernier := myui.Box(c.Key("zoom-vernier-dial")).
			FillWidth().Height(46).Radius(12).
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
				// Dragging left turns lens barrel toward higher magnification (zoom in); right zooms out.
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
			p.Fill(r, myui.RGBA(8, 10, 15, 0.50), 12)
			p.Stroke(r, myui.RGBA(255, 255, 255, 0.10), 12, 1)

			cx := r.X + r.W*0.5
			halfW := max(r.W*0.5-10, 1)

			p.Clip(r, 12, func() {
				// Subtle cylindrical lens-barrel edge darkening
				p.FillGradient(myui.Rect{X: r.X, Y: r.Y, W: 34, H: r.H}, myui.LinearGradient{
					Angle: 90,
					From:  myui.RGBA(6, 8, 12, 0.58),
					To:    myui.Transparent,
				}, 0)
				p.FillGradient(myui.Rect{X: r.X + r.W - 34, Y: r.Y, W: 34, H: r.H}, myui.LinearGradient{
					Angle: 90,
					From:  myui.Transparent,
					To:    myui.RGBA(6, 8, 12, 0.58),
				}, 0)

				// Logarithmic octave vernier ticks: 2^-4 (6.25%) to 2^4 (1600%), 5 subdivisions per octave
				const subDiv = 5
				for step := -4 * subDiv; step <= 4*subDiv; step++ {
					oct := float64(step) / float64(subDiv)
					sc := float32(math.Pow(2.0, oct))
					if sc < zoomSliderMinScale || sc > zoomSliderMaxScale {
						continue
					}
					t := scaleToLogSlider(sc)
					x := cx + float32((t-curLogT)*zoomVernierPixels)
					if x < r.X+4 || x > r.X+r.W-4 {
						continue
					}
					edgeNorm := math.Abs(float64(x-cx)) / float64(halfW)
					fade := float32(math.Cos(clampF64(edgeNorm, 0, 1) * math.Pi * 0.46))
					if fade < 0.10 {
						fade = 0.10
					}

					isMajor := step%subDiv == 0
					isOne := step == 0
					tickH := float32(8)
					tickW := float32(1.0)
					tickCol := myui.RGBA(226, 236, 248, 0.34*fade)
					if isOne {
						tickH = 16
						tickW = 1.7
						tickCol = myui.RGBA(125, 211, 252, 0.92*fade)
					} else if isMajor {
						tickH = 13
						tickW = 1.3
						tickCol = myui.RGBA(248, 250, 252, 0.80*fade)
					}
					tickPath := (&myui.Path{}).MoveTo(x, r.Y+5).LineTo(x, r.Y+5+tickH).Cap(myui.RoundCap)
					p.StrokePath(tickPath, tickW, tickCol)

					if isMajor && step >= -2*subDiv && step <= 3*subDiv {
						lbl := fmt.Sprintf("%d%%", int(math.Round(float64(sc)*100)))
						sp := myui.Span{
							Text:     lbl,
							Size:     9.0,
							Weight:   500,
							Color:    myui.RGBA(203, 213, 225, 0.72*fade),
							Font:     "monospace",
							Features: "tnum",
							Lang:     "en",
						}
						if isOne {
							sp.Color = myui.RGBA(125, 211, 252, 0.92*fade)
						}
						tw, _ := p.MeasureText(0, sp)
						p.RichText(x-tw*0.5, r.Y+27, 0, sp)
					}
				}

				// Fit reference diamond marker along the scale
				fitX := cx + float32((fitLogT-curLogT)*zoomVernierPixels)
				if fitX >= r.X+8 && fitX <= r.X+r.W-8 {
					p.Fill(myui.Rect{X: fitX - 2.5, Y: r.Y + 21, W: 5, H: 5}, myui.RGBA(56, 189, 248, 0.75), 2.5)
				}

				// Fixed luminous Center Index Needle (echoing the Quick Edit Straighten Dial!)
				needle := (&myui.Path{}).MoveTo(cx, r.Y+2).LineTo(cx, r.Y+24).Cap(myui.RoundCap)
				p.StrokePath(needle, 4.4, myui.RGBA(56, 189, 248, 0.22))
				p.StrokePath(needle, 1.8, ColorAccentCyan)
				tri := (&myui.Path{}).MoveTo(cx-3.5, r.Y+1).LineTo(cx+3.5, r.Y+1).LineTo(cx, r.Y+5.5).Close()
				p.FillPath(tri, ColorAccentCyan)
			})
		})
	})
}
