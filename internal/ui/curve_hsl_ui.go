package ui

import (
	"fmt"
	"image"
	"math"
	"sort"
	"time"

	"aicsiy/internal/cache"
	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

const (
	presetPreviewW = 96
	presetPreviewH = 64
	presetCount    = 8
)

type presetThumbCache struct {
	path  string
	thumb *image.NRGBA
	bmps  [presetCount]*myui.Bitmap
	valid bool
}

// AdjustUIState holds transient UI state for Quick Edit's Adjust workspace:
// semantic domain cards (Presets, Light [Sliders|Curve], Color [Global|HSL], Detail),
// cached live preset thumbnails, Auto Enhance & WB Picker.
type AdjustUIState struct {
	collapsePresets bool
	collapseLight   bool
	collapseColor   bool
	collapseDetail  bool

	lightMode uint8 // 0 = Sliders, 1 = Tone Curve
	colorMode uint8 // 0 = Global sliders, 1 = 8-Band HSL Mixer

	autoActive    bool
	preAutoRecipe editor.Recipe

	wbPickerActive bool
	wbHoverValid   bool
	wbHoverR       uint8
	wbHoverG       uint8
	wbHoverB       uint8

	curveChan     uint8 // 0 = Master RGB, 1 = Red, 2 = Green, 3 = Blue
	curveDragKnot int   // -1 when idle
	hslBand       int   // 0..7 (Red, Orange, Yellow, Green, Aqua, Blue, Purple, Magenta)

	presetCache presetThumbCache
}

func (s *AdjustUIState) resetTransient() {
	s.wbPickerActive = false
	s.wbHoverValid = false
	s.curveDragKnot = -1
}

// ensurePresetThumbs lazily builds and caches tiny 96×64 graded GPU bitmaps for all 8 film presets
// from the current image's thumbnail, reusing GPU textures across image switches (zero churn).
func (a *AppUI) ensurePresetThumbs(path string, thumb *image.NRGBA) *[presetCount]*myui.Bitmap {
	pc := &a.adjustUI.presetCache
	if thumb == nil {
		return nil
	}
	if pc.valid && pc.path == path && pc.thumb == thumb {
		return &pc.bmps
	}

	base := resampleCoverNRGBA(thumb, presetPreviewW, presetPreviewH)
	if base == nil {
		return nil
	}

	updateSlot := func(idx int, img *image.NRGBA) {
		if pc.bmps[idx] == nil {
			pc.bmps[idx] = myui.NewBitmap(img)
		} else {
			pc.bmps[idx].Update(img)
		}
	}

	updateSlot(int(editor.FilmOriginal), base)

	dst := image.NewNRGBA(image.Rect(0, 0, presetPreviewW, presetPreviewH))
	for p := editor.FilmPreset(1); p < presetCount; p++ {
		rec := editor.PresetBaseRecipe(p)
		eval := editor.NewGradeEvaluator(rec, nil)
		hasVig := math.Abs(rec.Vignette) > 0.05
		invW := 1.0 / float64(presetPreviewW)
		invH := 1.0 / float64(presetPreviewH)

		for y := 0; y < presetPreviewH; y++ {
			v := (float64(y) + 0.5) * invH
			rowOff := y * base.Stride
			for x := 0; x < presetPreviewW; x++ {
				off := rowOff + x*4
				r := float64(base.Pix[off]) * (1.0 / 255.0)
				g := float64(base.Pix[off+1]) * (1.0 / 255.0)
				b := float64(base.Pix[off+2]) * (1.0 / 255.0)
				aVal := base.Pix[off+3]

				r, g, b = eval.Eval(r, g, b)
				if hasVig {
					u := (float64(x) + 0.5) * invW
					r, g, b = editor.ApplyVignetteSRGB(r, g, b, u, v, rec.Vignette)
				}
				dst.Pix[off] = uint8(clamp01F64(r)*255.0 + 0.5)
				dst.Pix[off+1] = uint8(clamp01F64(g)*255.0 + 0.5)
				dst.Pix[off+2] = uint8(clamp01F64(b)*255.0 + 0.5)
				dst.Pix[off+3] = aVal
			}
		}
		updateSlot(int(p), dst)
	}

	pc.path = path
	pc.thumb = thumb
	pc.valid = true
	return &pc.bmps
}

// renderPresetPreviewNRGBA renders a crisp 96x64 live graded thumbnail for any Recipe (built-in or custom, including curves/HSL/LUT).
func renderPresetPreviewNRGBA(base *image.NRGBA, rec editor.Recipe) *image.NRGBA {
	if base == nil {
		return nil
	}
	b := base.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	var curveLUT *editor.CurveLUT256
	if rec.HasCurveEdits() {
		built := editor.BuildCurveLUT256(rec)
		curveLUT = &built
	}
	eval := editor.NewGradeEvaluator(rec, curveLUT)
	if rec.HasLUTEdits() {
		if lut, err := editor.LoadCubeLUTCached(rec.LUTPath); err == nil && lut != nil {
			eval.WithLUT3D(lut, rec.LUTIntensity)
		}
	}
	hasVig := math.Abs(rec.Vignette) > 0.05
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	invW := 1.0 / float64(w)
	invH := 1.0 / float64(h)
	for y := 0; y < h; y++ {
		v := (float64(y) + 0.5) * invH
		rowOff := y * base.Stride
		dstRow := y * dst.Stride
		for x := 0; x < w; x++ {
			off := rowOff + x*4
			r := float64(base.Pix[off]) * (1.0 / 255.0)
			g := float64(base.Pix[off+1]) * (1.0 / 255.0)
			bVal := float64(base.Pix[off+2]) * (1.0 / 255.0)
			aVal := base.Pix[off+3]

			r, g, bVal = eval.Eval(r, g, bVal)
			if hasVig {
				u := (float64(x) + 0.5) * invW
				r, g, bVal = editor.ApplyVignetteSRGB(r, g, bVal, u, v, rec.Vignette)
			}
			dOff := dstRow + x*4
			dst.Pix[dOff] = uint8(clamp01F64(r)*255.0 + 0.5)
			dst.Pix[dOff+1] = uint8(clamp01F64(g)*255.0 + 0.5)
			dst.Pix[dOff+2] = uint8(clamp01F64(bVal)*255.0 + 0.5)
			dst.Pix[dOff+3] = aVal
		}
	}
	return dst
}

func clamp01F64(v float64) float64 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	return v
}

// resampleCoverNRGBA center-crops and bilinearly resamples src into a crisp dstW×dstH NRGBA image.
func resampleCoverNRGBA(src *image.NRGBA, dstW, dstH int) *image.NRGBA {
	if src == nil || dstW <= 0 || dstH <= 0 {
		return nil
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return nil
	}

	// Center-crop aspect match (CSS object-fit: cover)
	srcAsp := float64(sw) / float64(sh)
	dstAsp := float64(dstW) / float64(dstH)
	cropX, cropY := 0.0, 0.0
	cropW, cropH := float64(sw), float64(sh)
	if srcAsp > dstAsp {
		cropW = float64(sh) * dstAsp
		cropX = (float64(sw) - cropW) * 0.5
	} else if srcAsp < dstAsp {
		cropH = float64(sw) / dstAsp
		cropY = (float64(sh) - cropH) * 0.5
	}

	out := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	maxSX := sw - 1
	maxSY := sh - 1
	for y := 0; y < dstH; y++ {
		sy := cropY + (float64(y)+0.5)*cropH/float64(dstH) - 0.5
		if sy < 0 {
			sy = 0
		} else if sy > float64(maxSY) {
			sy = float64(maxSY)
		}
		y0 := int(sy)
		y1 := min(y0+1, maxSY)
		fy := sy - float64(y0)
		wy0, wy1 := 1.0-fy, fy

		row0 := y0 * src.Stride
		row1 := y1 * src.Stride
		dstRow := y * out.Stride

		for x := 0; x < dstW; x++ {
			sx := cropX + (float64(x)+0.5)*cropW/float64(dstW) - 0.5
			if sx < 0 {
				sx = 0
			} else if sx > float64(maxSX) {
				sx = float64(maxSX)
			}
			x0 := int(sx)
			x1 := min(x0+1, maxSX)
			fx := sx - float64(x0)
			wx0, wx1 := 1.0-fx, fx

			w00 := wx0 * wy0
			w10 := wx1 * wy0
			w01 := wx0 * wy1
			w11 := wx1 * wy1

			o00 := row0 + x0*4
			o10 := row0 + x1*4
			o01 := row1 + x0*4
			o11 := row1 + x1*4

			dOff := dstRow + x*4
			for ch := 0; ch < 4; ch++ {
				v := float64(src.Pix[o00+ch])*w00 +
					float64(src.Pix[o10+ch])*w10 +
					float64(src.Pix[o01+ch])*w01 +
					float64(src.Pix[o11+ch])*w11
				out.Pix[dOff+ch] = uint8(v + 0.5)
			}
		}
	}
	return out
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

type cardModeOpt struct {
	id       uint8
	key      string
	label    string
	modified bool
}

// buildCardModeSwitch renders a compact inline 2-state pill switch inside a semantic card header
// (e.g., [ 滑块 | 曲线 ] inside Light, [ 全局 | 混色 ] inside Color), eliminating nested 2nd-level tabs.
func (a *AppUI) buildCardModeSwitch(c *myui.Context, key string, active uint8, opts [2]cardModeOpt, onChange func(uint8)) {
	track := myui.Row(c.Key(key)).
		Height(22).Padding(2).Gap(2).
		AlignItems(myui.Stretch).Shrink(0).
		Radius(RadiusControl).
		Background(ColorAdjustSwitchTrack)
	if a.effectiveIncreaseContrast() {
		track.Border(1, ColorHighContrastBorder)
	}
	track.Children(func() {
		for _, opt := range opts {
			opt := opt
			act := active == opt.id
			btn := myui.Row(c.Key(opt.key)).
				FillHeight().Padding(0, 7).Gap(3).
				AlignItems(myui.Center).Justify(myui.Center).
				Radius(RadiusSubControl).
				Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
				Cursor(myui.CursorPointer).
				Label(opt.label)
			hov := btn.Hovered()
			fg := ColorTextMuted
			weight := 500
			if act {
				btn.Background(ColorAdjustSwitchThumb)
				if !IsDarkTheme {
					btn.Shadow(0, 1, 2.5, 0, myui.RGBA(0, 0, 0, 0.08))
				}
				fg = ColorTextPrimary
				weight = 600
			} else if hov {
				btn.Background(ColorChromeHoverBg)
				fg = ColorTextSecondary
			}
			btn.Children(func() {
				myui.Text(c, opt.label).FontSize(10.5).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
				if !act && opt.modified {
					myui.Box(c).Size(4, 4).Radius(2).Background(ColorAccentCyan).Shrink(0)
				}
			})
			if btn.Clicked() && onChange != nil {
				onChange(opt.id)
			}
		}
	})
}

func (a *AppUI) buildToneCurveEditor(c *myui.Context, hist cache.Histogram, drawerW float32) {
	tr := a.tr()

	masterStroke := myui.RGB(241, 245, 249)
	masterDot := myui.RGB(226, 232, 240)
	rStroke, gStroke, bStroke := myui.RGB(248, 113, 113), myui.RGB(52, 211, 153), myui.RGB(96, 165, 250)
	if !IsDarkTheme {
		masterStroke = ColorTextPrimary
		masterDot = ColorTextSecondary
		rStroke, gStroke, bStroke = myui.RGB(220, 38, 38), myui.RGB(5, 150, 105), myui.RGB(37, 99, 235)
	}
	chanDefs := []struct {
		id     uint8
		key    string
		label  string
		stroke myui.Color
		dot    myui.Color
		mod    bool
	}{
		{0, "rgb", "RGB", masterStroke, masterDot, !a.Recipe.CurveMaster.IsIdentity()},
		{1, "r", "R", rStroke, myui.RGB(239, 68, 68), !a.Recipe.CurveR.IsIdentity()},
		{2, "g", "G", gStroke, myui.RGB(16, 185, 129), !a.Recipe.CurveG.IsIdentity()},
		{3, "b", "B", bStroke, myui.RGB(59, 130, 246), !a.Recipe.CurveB.IsIdentity()},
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
			StyleMattePill(pill, RadiusSubControl, act, pill.Hovered())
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

	// Interactive 172px Darkroom Spline Plot with live histogram silhouette inside the Light card
	const plotH = float32(172)
	const pad = float32(10)

	plot := myui.Box(c.Key("qe-curve-plot")).
		FillWidth().Height(plotH).Clip().
		Cursor(myui.CursorCrosshair).
		Tooltip(tr.CurveHint).
		Label("Tone Curve Plot")
	plot.Radius(RadiusControl).Background(ColorPlotBg).Border(1, ColorPlotBorder)

	plotW := drawerW - 1 - 2*drawerSidePadding(drawerW) - 20 // Draw records the actual plot width.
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
		bestDist := 0.075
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
			histCol := ColorTextSecondary.Alpha(0.14)
			switch chanIdx {
			case 1:
				bins = &hist.R
				histCol = myui.RGBA(239, 68, 68, 0.16)
			case 2:
				bins = &hist.G
				histCol = myui.RGBA(16, 185, 129, 0.16)
			case 3:
				bins = &hist.B
				histCol = myui.RGBA(59, 130, 246, 0.16)
			default:
				bins = &hist.Luma
			}
			if fillPath, _ := buildHistogramChannelPaths(bins, x0, yBot, iw, ih*0.86, false); fillPath != nil {
				p.FillPath(fillPath, histCol)
			}
		}

		// 2. Crisp 4x4 tonal grid + linear reference diagonal
		gridCol := ColorPlotGrid
		for _, f := range []float32{0.25, 0.50, 0.75} {
			p.Line(x0+iw*f, y0, x0+iw*f, yBot, 1, gridCol)
			p.Line(x0, y0+ih*f, x0+iw, y0+ih*f, 1, gridCol)
		}
		p.Stroke(myui.Rect{X: x0, Y: y0, W: iw, H: ih}, ColorPlotBorder, 2, 1)
		drawCrispLine(p, x0, yBot, x0+iw, y0, 1.1, ColorPlotAxis)

		// 3. Faint ghost curves of inactive non-identity channels so multi-channel grading stays visible
		drawSpline := func(cc editor.CurveChannel, col myui.Color, width float32) {
			const samples = 64
			knots := cc.NormalizedKnots()
			xs := make([]float64, 0, samples+1+len(knots))
			for i := 0; i <= samples; i++ {
				xs = append(xs, float64(i)/float64(samples))
			}
			for _, k := range knots {
				xs = append(xs, clampF64(float64(k.X), 0, 1))
			}
			sort.Float64s(xs)
			var path myui.Path
			prevX := -1.0
			first := true
			for _, t := range xs {
				if !first && t-prevX < 1e-5 {
					continue
				}
				prevX = t
				vy := editor.EvalCurveChannel(cc, t)
				px := x0 + float32(t)*iw
				py := yBot - float32(vy)*ih
				if first {
					path.MoveTo(px, py)
					first = false
				} else {
					path.LineTo(px, py)
				}
			}
			path.Cap(myui.RoundCap).Join(myui.RoundJoin)
			p.StrokePath(&path, width, col)
		}

		if chanIdx != 0 && !masterCC.IsIdentity() {
			drawSpline(masterCC, masterStroke.Alpha(0.28), 1.2)
		}
		if chanIdx != 1 && !rCC.IsIdentity() {
			drawSpline(rCC, rStroke.Alpha(0.30), 1.2)
		}
		if chanIdx != 2 && !gCC.IsIdentity() {
			drawSpline(gCC, gStroke.Alpha(0.30), 1.2)
		}
		if chanIdx != 3 && !bCC.IsIdentity() {
			drawSpline(bCC, bStroke.Alpha(0.30), 1.2)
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
			p.Fill(myui.Rect{X: kx - kr, Y: ky - kr, W: kr * 2, H: kr * 2}, ColorFloatingCardBg, kr)
			p.Stroke(myui.Rect{X: kx - kr, Y: ky - kr, W: kr * 2, H: kr * 2}, curDef.stroke, kr, 1.8)
		}
	})
}

func (a *AppUI) buildHSLMixerEditor(c *myui.Context) {
	tr := a.tr()

	bands := [editor.HSLBandCount]struct {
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
		{editor.HSLPurple, tr.ColorPurple, myui.Hex("#A855F7")},
		{editor.HSLMagenta, tr.ColorMagenta, myui.Hex("#EC4899")},
	}

	sel := clampIntUI(a.adjustUI.hslBand, 0, editor.HSLBandCount-1)
	a.adjustUI.hslBand = sel

	// Clean Lightroom / Apple Photos row of 8 circular color swatches with concentric ring selection (zero square boxes)
	myui.Row(c.Key("qe-hsl-swatches")).FillWidth().Justify(myui.SpaceBetween).AlignItems(myui.Center).Padding(2, 0).Children(func() {
		for _, b := range bands {
			b := b
			act := sel == b.idx
			mod := !a.Recipe.HSL[b.idx].IsZero()
			sw := myui.Column(c.Key(fmt.Sprintf("qe-hsl-band-%d", b.idx))).
				Grow(1).Basis(0).MinWidth(0).Height(32).Gap(3).AlignItems(myui.Center).Justify(myui.Center).
				Cursor(myui.CursorPointer).
				Tooltip(b.label).
				Label("HSL " + b.label)
			hov := sw.Hovered()
			sw.Children(func() {
				ring := myui.Box(c).Size(21, 21).Radius(10.5).Center()
				if act {
					ring.Border(1.75, ColorTextPrimary)
				} else if hov {
					ring.Border(1.25, ColorSwatchHoverRing)
				}
				ring.Children(func() {
					dot := myui.Box(c).Size(13, 13).Radius(6.5).Background(b.col)
					if !act {
						dot.Border(1, ColorSwatchRim)
					}
				})
				if mod {
					myui.Box(c).Size(3.5, 3.5).Radius(1.75).Background(ColorTextSecondary)
				} else {
					myui.Box(c).Size(3.5, 3.5)
				}
			})
			if sw.Clicked() {
				a.adjustUI.hslBand = b.idx
			}
		}
	})

	bandCol := bands[sel].col
	bandTint := myui.RGBA(bandCol.R, bandCol.G, bandCol.B, 0.45)
	bandPtr := &a.Recipe.HSL[sel]
	a.darkroomSliderTintedKeys(c, hslHueSliderKeys[sel], tr.HSLHue, tr.SliderResetTip, &bandPtr.Hue, -50, 50, formatSignedInt, myui.Transparent, myui.Transparent)
	a.darkroomSliderTintedKeys(c, hslSatSliderKeys[sel], tr.HSLSat, tr.SliderResetTip, &bandPtr.Sat, -50, 50, formatSignedInt, myui.RGBA(148, 163, 184, 0.22), bandTint)
	a.darkroomSliderTintedKeys(c, hslLumSliderKeys[sel], tr.HSLLum, tr.SliderResetTip, &bandPtr.Lum, -50, 50, formatSignedInt, myui.RGBA(15, 23, 42, 0.45), myui.RGBA(248, 250, 252, 0.35))
}
