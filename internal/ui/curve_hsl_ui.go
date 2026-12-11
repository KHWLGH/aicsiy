package ui

import (
	"fmt"
	"math"

	"aicsiy/internal/cache"
	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

// AdjustUIState holds transient UI state for Quick Edit's Adjust workspace:
// peer sub-panels (Sliders | Tone Curve | 6-Band HSL), collapsible groups, Auto Enhance & WB Picker.
type AdjustUIState struct {
	panelTab       uint8 // 0 = Sliders (Presets + Light/Color/Detail), 1 = Tone Curve, 2 = 6-Band HSL Mixer
	collapseLight  bool
	collapseColor  bool
	collapseDetail bool

	autoActive    bool
	preAutoRecipe editor.Recipe

	wbPickerActive bool
	wbHoverValid   bool
	wbHoverR       uint8
	wbHoverG       uint8
	wbHoverB       uint8
	wbHoverX       float32
	wbHoverY       float32

	curveChan     uint8 // 0 = Master RGB, 1 = Red, 2 = Green, 3 = Blue
	curveDragKnot int   // -1 when idle
	hslBand       int   // 0..5 (Red, Orange, Yellow, Green, Aqua, Blue)
}

func (s *AdjustUIState) resetTransient() {
	s.wbPickerActive = false
	s.wbHoverValid = false
	s.curveDragKnot = -1
}

func (a *AppUI) activeCurveChannelPtr() *editor.CurveChannel {
	switch a.adjustUI.curveChan {
	case 1:
		return &a.Recipe.CurveR
	case 2:
		return &a.Recipe.CurveG
	case 3:
		return &a.Recipe.CurveB
	default:
		return &a.Recipe.CurveMaster
	}
}

// buildAdjustSubModeBar renders clean borderless inline text tabs [ 光色调节  曲线  混色 HSL ]
// directly beneath the live Histogram — eliminating the stacked double-segmented-box clutter!
func (a *AppUI) buildAdjustSubModeBar(c *myui.Context) {
	tr := a.tr()
	hasSliders := a.Recipe.HasLightEdits() || a.Recipe.HasColorGroupEdits() || a.Recipe.HasDetailEdits()

	myui.Column(c.Key("qe-adj-submode-bar")).FillWidth().Children(func() {
		myui.Row(c).FillWidth().Height(30).Gap(4).AlignItems(myui.Stretch).Children(func() {
			tabs := []struct {
				id       uint8
				key      string
				label    string
				modified bool
			}{
				{0, "qe-sub-sliders", tr.AdjustHeading, hasSliders},
				{1, "qe-sub-curve", tr.ToneCurveTab, a.Recipe.HasCurveEdits()},
				{2, "qe-sub-hsl", tr.HSLMixerTab, a.Recipe.HasHSLEdits()},
			}
			for _, tb := range tabs {
				tb := tb
				act := a.adjustUI.panelTab == tb.id
				btn := myui.Box(c.Key(tb.key)).
					Grow(1).FillHeight().
					Cursor(myui.CursorPointer).
					Label(tb.label)
				hov := btn.Hovered()
				fg := ColorTextMuted
				weight := 500
				if act {
					fg = ColorTextPrimary
					weight = 600
				} else if hov {
					fg = ColorTextSecondary
				}
				btn.Children(func() {
					myui.Row(c).Fill().Gap(4).Center().Children(func() {
						myui.Text(c, tb.label).FontSize(11.5).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
						if !act && tb.modified {
							myui.Box(c).Size(4, 4).Radius(2).Background(ColorAccentCyan).Shrink(0)
						}
					})
					if act {
						myui.Row(c).Absolute().Bottom(0).Left(0).Right(0).Justify(myui.Center).PassThrough().Children(func() {
							myui.Box(c).Width(20).Height(2).Radius(1).Background(ColorAccentCyan)
						})
					}
				})
				if btn.Clicked() {
					a.adjustUI.panelTab = tb.id
					a.adjustUI.curveDragKnot = -1
				}
			}
		})
		myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
	})
}

func (a *AppUI) buildToneCurveEditor(c *myui.Context, hist cache.Histogram, drawerW float32) {
	tr := a.tr()

	chanDefs := []struct {
		id     uint8
		key    string
		label  string
		stroke myui.Color
		dot    myui.Color
		mod    bool
	}{
		{0, "rgb", "RGB", myui.RGB(241, 245, 249), myui.RGB(226, 232, 240), !a.Recipe.CurveMaster.IsIdentity()},
		{1, "r", "R", myui.RGB(248, 113, 113), myui.RGB(239, 68, 68), !a.Recipe.CurveR.IsIdentity()},
		{2, "g", "G", myui.RGB(52, 211, 153), myui.RGB(16, 185, 129), !a.Recipe.CurveG.IsIdentity()},
		{3, "b", "B", myui.RGB(96, 165, 250), myui.RGB(59, 130, 246), !a.Recipe.CurveB.IsIdentity()},
	}

	curChan := a.activeCurveChannelPtr()
	curDef := chanDefs[min(int(a.adjustUI.curveChan), 3)]

	// Channel selector pills + single-channel reset
	myui.Row(c.Key("qe-curve-ch-row")).FillWidth().AlignItems(myui.Center).Gap(4).Children(func() {
		for _, ch := range chanDefs {
			ch := ch
			act := a.adjustUI.curveChan == ch.id
			pill := myui.Row(c.Key("qe-curve-ch-" + ch.key)).
				Height(22).Padding(0, 7).Gap(4).AlignItems(myui.Center).
				Cursor(myui.CursorPointer).
				Label("Curve " + ch.label)
			StyleMattePill(pill, 6, act, pill.Hovered())
			fg := ColorTextMuted
			if act {
				fg = ColorTextPrimary
			}
			pill.Children(func() {
				myui.Box(c).Size(6, 6).Radius(3).Background(ch.dot).Shrink(0)
				myui.Text(c, ch.label).FontSize(10).FontWeight(600).Font(FontMono).TextColor(fg).NoWrap().Shrink(0)
				if !act && ch.mod {
					myui.Box(c).Size(4, 4).Radius(2).Background(ColorAccentCyan).Shrink(0)
				}
			})
			if pill.Clicked() {
				a.adjustUI.curveChan = ch.id
				a.adjustUI.curveDragKnot = -1
			}
		}

		myui.Spacer(c)

		if !curChan.IsIdentity() {
			rst := myui.Box(c.Key("qe-curve-rst")).
				Size(22, 22).Radius(6).Center().
				Cursor(myui.CursorPointer).
				Tooltip(tr.CurveResetTip).
				Label(tr.CurveResetTip)
			if rst.Hovered() {
				rst.Background(ColorPillHover)
			}
			rst.Children(func() {
				myui.Icon(c, IconReset).Size(11, 11).TextColor(ColorTextSecondary)
			})
			if rst.Clicked() {
				a.recordEditSnapshot()
				curChan.Reset()
				a.Recipe.ActivePreset = editor.FilmOriginal
				a.adjustUI.autoActive = false
				a.adjustUI.curveDragKnot = -1
			}
		}
	})

	// Interactive 204px Darkroom Spline Plot with live histogram silhouette
	const plotH = float32(204)
	const pad = float32(10)

	plot := myui.Box(c.Key("qe-curve-plot")).
		FillWidth().Height(plotH).Clip().
		Cursor(myui.CursorCrosshair).
		Tooltip(tr.CurveHint).
		Label("Tone Curve Plot")
	StyleMatteCard(plot, 10)

	plotW := drawerW - 1 - 2*drawerSidePadding(drawerW) // Draw records the actual plot width.
	if a.lastCurvePlotW > 40 {
		plotW = a.lastCurvePlotW
	}

	toNorm := func(lx, ly float32) (float64, float64) {
		iw := max(plotW-pad*2, 20)
		ih := max(plotH-pad*2, 20)
		nx := clampF64(float64((lx-pad)/iw), 0, 1)
		ny := clampF64(1.0-float64((ly-pad)/ih), 0, 1)
		return nx, ny
	}

	findNearKnot := func(nx, ny float64) int {
		knots := curChan.NormalizedKnots()
		best := -1
		bestDist := 0.065
		for i, k := range knots {
			d := math.Hypot(float64(k.X)-nx, float64(k.Y)-ny)
			if d < bestDist {
				bestDist = d
				best = i
			}
		}
		return best
	}

	plot.HandleInput(func(ev myui.InputEvent) bool {
		switch ev.Kind {
		case myui.InputPointerDown:
			if ev.Button == 0 {
				nx, ny := toNorm(ev.X, ev.Y)
				near := findNearKnot(nx, ny)
				if ev.Clicks >= 2 && near >= 0 {
					a.recordEditSnapshot()
					curChan.RemoveKnot(near)
					a.Recipe.ActivePreset = editor.FilmOriginal
					a.adjustUI.autoActive = false
					a.adjustUI.curveDragKnot = -1
					return true
				}
				a.recordEditSnapshot()
				a.Recipe.ActivePreset = editor.FilmOriginal
				a.adjustUI.autoActive = false
				if near >= 0 {
					a.adjustUI.curveDragKnot = curChan.UpdateKnot(near, nx, ny)
				} else {
					a.adjustUI.curveDragKnot = curChan.AddOrSelectKnot(nx, ny)
				}
				return true
			}
		case myui.InputPointerMove:
			if a.adjustUI.curveDragKnot >= 0 {
				if ev.Button < 0 {
					a.adjustUI.curveDragKnot = -1
					a.pruneNoopTopSnapshot()
					return false
				}
				nx, ny := toNorm(ev.X, ev.Y)
				a.adjustUI.curveDragKnot = curChan.UpdateKnot(a.adjustUI.curveDragKnot, nx, ny)
				return true
			}
		case myui.InputPointerUp:
			if a.adjustUI.curveDragKnot >= 0 {
				a.adjustUI.curveDragKnot = -1
				a.pruneNoopTopSnapshot()
				return true
			}
		}
		return false
	})

	activeCC := *curChan
	masterCC := a.Recipe.CurveMaster
	rCC := a.Recipe.CurveR
	gCC := a.Recipe.CurveG
	bCC := a.Recipe.CurveB
	chanIdx := a.adjustUI.curveChan
	dragIdx := a.adjustUI.curveDragKnot

	plot.Draw(func(p *myui.Painter, r myui.Rect) {
		a.lastCurvePlotW = r.W
		iw := max(r.W-pad*2, 16)
		ih := max(r.H-pad*2, 16)
		x0 := r.X + pad
		y0 := r.Y + pad
		yBot := y0 + ih

		// 1. Subtle live histogram backdrop matching the selected curve channel
		if hist.Valid {
			var bins *[cache.HistBins]float32
			histCol := myui.RGBA(226, 232, 240, 0.12)
			switch chanIdx {
			case 1:
				bins = &hist.R
				histCol = myui.RGBA(248, 113, 113, 0.14)
			case 2:
				bins = &hist.G
				histCol = myui.RGBA(52, 211, 153, 0.14)
			case 3:
				bins = &hist.B
				histCol = myui.RGBA(96, 165, 250, 0.14)
			default:
				bins = &hist.Luma
			}
			step := iw / float32(cache.HistBins)
			bw := max(step, 1.0)
			for i := 0; i < cache.HistBins; i++ {
				v := clamp01F32(bins[i])
				if v <= 0.01 {
					continue
				}
				bh := v * ih * 0.86
				p.Fill(myui.Rect{X: x0 + float32(i)*step, Y: yBot - bh, W: bw, H: bh}, histCol, 0)
			}
		}

		// 2. Crisp 4x4 tonal grid + linear reference diagonal
		gridCol := myui.RGBA(255, 255, 255, 0.07)
		for _, f := range []float32{0.25, 0.50, 0.75} {
			p.Line(x0+iw*f, y0, x0+iw*f, yBot, 1, gridCol)
			p.Line(x0, y0+ih*f, x0+iw, y0+ih*f, 1, gridCol)
		}
		p.Stroke(myui.Rect{X: x0, Y: y0, W: iw, H: ih}, myui.RGBA(255, 255, 255, 0.10), 2, 1)
		drawCrispLine(p, x0, yBot, x0+iw, y0, 1.1, myui.RGBA(255, 255, 255, 0.22))

		// 3. Faint ghost curves of inactive non-identity channels so multi-channel grading stays visible
		drawSpline := func(cc editor.CurveChannel, col myui.Color, width float32) {
			const samples = 64
			var path myui.Path
			for i := 0; i <= samples; i++ {
				t := float64(i) / float64(samples)
				vy := editor.EvalCurveChannel(cc, t)
				px := x0 + float32(t)*iw
				py := yBot - float32(vy)*ih
				if i == 0 {
					path.MoveTo(px, py)
				} else {
					path.LineTo(px, py)
				}
			}
			path.Cap(myui.RoundCap).Join(myui.RoundJoin)
			p.StrokePath(&path, width, col)
		}

		if chanIdx != 0 && !masterCC.IsIdentity() {
			drawSpline(masterCC, myui.RGBA(241, 245, 249, 0.28), 1.2)
		}
		if chanIdx != 1 && !rCC.IsIdentity() {
			drawSpline(rCC, myui.RGBA(248, 113, 113, 0.30), 1.2)
		}
		if chanIdx != 2 && !gCC.IsIdentity() {
			drawSpline(gCC, myui.RGBA(52, 211, 153, 0.30), 1.2)
		}
		if chanIdx != 3 && !bCC.IsIdentity() {
			drawSpline(bCC, myui.RGBA(96, 165, 250, 0.30), 1.2)
		}

		// 4. Active channel spline + luminous control knots
		drawSpline(activeCC, curDef.stroke, 2.0)

		knots := activeCC.NormalizedKnots()
		for i, k := range knots {
			kx := x0 + k.X*iw
			ky := yBot - k.Y*ih
			kr := float32(4.5)
			if i == dragIdx {
				kr = 5.8
				p.Fill(myui.Rect{X: kx - 9, Y: ky - 9, W: 18, H: 18}, ColorAccentSoft, 9)
			}
			p.Fill(myui.Rect{X: kx - kr, Y: ky - kr, W: kr * 2, H: kr * 2}, myui.Hex("#141720"), kr)
			p.Stroke(myui.Rect{X: kx - kr, Y: ky - kr, W: kr * 2, H: kr * 2}, curDef.stroke, kr, 1.8)
		}
	})
}

func (a *AppUI) buildHSLMixerEditor(c *myui.Context) {
	tr := a.tr()

	bands := []struct {
		idx   int
		label string
		col   myui.Color
	}{
		{editor.HSLRed, tr.ColorRed, myui.Hex("#EF4444")},
		{editor.HSLOrange, tr.ColorOrange, myui.Hex("#F97316")},
		{editor.HSLYellow, tr.ColorYellow, myui.Hex("#EAB308")},
		{editor.HSLGreen, tr.ColorGreen, myui.Hex("#22C55E")},
		{editor.HSLAqua, tr.ColorAqua, myui.Hex("#06B6D4")},
		{editor.HSLBlue, tr.ColorBlue, myui.Hex("#3B82F6")},
	}

	sel := clampIntUI(a.adjustUI.hslBand, 0, editor.HSLBandCount-1)
	a.adjustUI.hslBand = sel

	// Single compact row of 6 glowing color swatches
	myui.Row(c.Key("qe-hsl-swatches")).FillWidth().Justify(myui.SpaceBetween).AlignItems(myui.Center).Padding(2, 2).Children(func() {
		for _, b := range bands {
			b := b
			act := sel == b.idx
			mod := !a.Recipe.HSL[b.idx].IsZero()
			sw := myui.Column(c.Key(fmt.Sprintf("qe-hsl-band-%d", b.idx))).
				Width(36).Height(38).Gap(3).AlignItems(myui.Center).Justify(myui.Center).
				Radius(8).
				Cursor(myui.CursorPointer).
				Tooltip(b.label).
				Label("HSL " + b.label)
			if act {
				sw.Background(myui.RGBA(255, 255, 255, 0.12)).Border(1, myui.RGBA(255, 255, 255, 0.26))
			} else if sw.Hovered() {
				sw.Background(myui.RGBA(255, 255, 255, 0.07))
			}
			sw.Children(func() {
				dotSz := float32(14)
				if act {
					dotSz = 16
				}
				dot := myui.Box(c).Size(dotSz, dotSz).Radius(dotSz * 0.5).Background(b.col)
				if act {
					dot.Border(1.5, ColorTextPrimary)
				}
				if mod {
					myui.Box(c).Size(4, 4).Radius(2).Background(ColorAccentBright)
				} else {
					myui.Box(c).Size(4, 4)
				}
			})
			if sw.Clicked() {
				a.adjustUI.hslBand = b.idx
			}
		}
	})

	fmtInt := func(v float64) string {
		iv := int(math.Round(v))
		if iv > 0 {
			return fmt.Sprintf("+%d", iv)
		}
		return fmt.Sprintf("%d", iv)
	}

	bandCol := bands[sel].col
	bandTint := myui.RGBA(bandCol.R, bandCol.G, bandCol.B, 0.45)
	bandPtr := &a.Recipe.HSL[sel]
	a.darkroomSliderTinted(c, fmt.Sprintf("sl-hsl-hue-%d", sel), tr.HSLHue, tr.SliderResetTip, &bandPtr.Hue, -50, 50, fmtInt, myui.Transparent, myui.Transparent)
	a.darkroomSliderTinted(c, fmt.Sprintf("sl-hsl-sat-%d", sel), tr.HSLSat, tr.SliderResetTip, &bandPtr.Sat, -50, 50, fmtInt, myui.RGBA(148, 163, 184, 0.22), bandTint)
	a.darkroomSliderTinted(c, fmt.Sprintf("sl-hsl-lum-%d", sel), tr.HSLLum, tr.SliderResetTip, &bandPtr.Lum, -50, 50, fmtInt, myui.RGBA(15, 23, 42, 0.45), myui.RGBA(248, 250, 252, 0.35))
}
