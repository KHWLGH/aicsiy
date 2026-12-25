package ui

import (
	"fmt"
	"image"
	"math"

	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

type histogramLayout uint8

const (
	histogramInspector histogramLayout = iota
	histogramNarrowInspector
	histogramQuickEdit
)

// buildHistogramCard computes the active (or live color-graded) 128-bin RGB/Luma column histogram
// for asset and renders it with interactive channel filtering, clipping indicators, and tonal telemetry.
func (a *AppUI) buildHistogramCard(c *myui.Context, asset *decoder.Asset, compact bool) {
	layout := histogramInspector
	if compact {
		layout = histogramQuickEdit
	}
	a.buildHistogramCardForLayout(c, asset, layout)
}

func (a *AppUI) buildHistogramCardForLayout(c *myui.Context, asset *decoder.Asset, layout histogramLayout) {
	if asset == nil {
		return
	}
	var hist cache.Histogram
	curPath := a.State.Playlist.Current()
	if a.State.Compare.Active {
		curPath = a.State.CompareFocusedPath()
	}
	if curPath != "" {
		hist = a.metaStore.Get(curPath, asset.Thumb).Hist
	}
	if asset.Thumb != nil && a.Recipe.HasColorEdits() {
		rec := a.Recipe
		hc := &a.histCache
		// Harvest any completed off-thread histogram computation onto the UI thread.
		a.histMu.Lock()
		if a.histAsync.readyValid &&
			a.histAsync.readyPath == curPath &&
			a.histAsync.readyThumb == asset.Thumb {
			hc.path = a.histAsync.readyPath
			hc.thumb = a.histAsync.readyThumb
			hc.recipe = a.histAsync.readyRec
			hc.hist = a.histAsync.readyHist
			hc.valid = true
			a.histAsync.readyValid = false
			a.histAsync.readyThumb = nil
		}
		a.histMu.Unlock()

		if hc.valid &&
			hc.path == curPath &&
			hc.thumb == asset.Thumb &&
			hc.recipe.ColorEqualApprox(rec) {
			hist = hc.hist
		} else {
			dragging := a.activeSliderDrag != "" || a.adjustUI.curveDragKnot >= 0
			canAsync := a.State.Host != nil && (a.shellExtras() != nil || a.asyncOffloadForce)
			if dragging && canAsync {
				if hc.valid && hc.path == curPath {
					hist = hc.hist
				}
				a.scheduleGradedHistogramAsync(curPath, asset.Thumb, rec)
			} else {
				recCopy := rec
				hist = computeGradedHistogram(asset.Thumb, recCopy)
				hc.path = curPath
				hc.thumb = asset.Thumb
				hc.recipe = recCopy
				hc.hist = hist
				hc.valid = true
			}
		}
	}
	var parade cache.RGBParade
	if a.histChannel == 5 && asset.Thumb != nil {
		parade = a.cachedRGBParade(curPath, asset.Thumb, a.Recipe)
	}
	a.renderHistogramCard(c, hist, parade, layout)
}

type paradeCache struct {
	valid  bool
	path   string
	thumb  *image.NRGBA
	graded bool
	recipe editor.Recipe
	parade cache.RGBParade
}

func (a *AppUI) cachedRGBParade(path string, thumb *image.NRGBA, rec editor.Recipe) cache.RGBParade {
	if thumb == nil {
		return cache.RGBParade{}
	}
	graded := rec.HasColorEdits()
	pc := &a.paradeCache
	if pc.valid && pc.path == path && pc.thumb == thumb && pc.graded == graded && (!graded || pc.recipe.ColorEqualApprox(rec)) {
		return pc.parade
	}
	var p cache.RGBParade
	if !graded {
		p = cache.ComputeRGBParade(thumb, 48, 48)
	} else {
		var lutPtr *editor.CurveLUT256
		if rec.HasCurveEdits() {
			built := editor.BuildCurveLUT256(rec)
			lutPtr = &built
		}
		gradeEval := editor.NewGradeEvaluator(rec, lutPtr)
		p = cache.ComputeTransformedRGBParade(thumb, 48, 48, func(r, g, b float64) (float64, float64, float64) {
			return gradeEval.Eval(r, g, b)
		})
	}
	pc.valid = true
	pc.path = path
	pc.thumb = thumb
	pc.graded = graded
	pc.recipe = rec
	pc.parade = p
	return p
}

func (a *AppUI) scheduleGradedHistogramAsync(path string, thumb *image.NRGBA, rec editor.Recipe) {
	if thumb == nil {
		return
	}
	host := a.State.Host
	a.histMu.Lock()
	a.histAsync.pendingPath = path
	a.histAsync.pendingThumb = thumb
	a.histAsync.pendingRec = rec
	a.histAsync.pendingValid = true
	if a.histAsync.computing {
		a.histMu.Unlock()
		return
	}
	a.histAsync.computing = true
	a.histMu.Unlock()

	go func() {
		for {
			a.histMu.Lock()
			if !a.histAsync.pendingValid || a.histAsync.pendingThumb == nil {
				a.histAsync.computing = false
				a.histMu.Unlock()
				return
			}
			p := a.histAsync.pendingPath
			th := a.histAsync.pendingThumb
			rc := a.histAsync.pendingRec
			a.histAsync.pendingValid = false
			a.histAsync.pendingThumb = nil
			a.histMu.Unlock()

			computed := computeGradedHistogram(th, rc)

			a.histMu.Lock()
			a.histAsync.readyPath = p
			a.histAsync.readyThumb = th
			a.histAsync.readyRec = rc
			a.histAsync.readyHist = computed
			a.histAsync.readyValid = true
			more := a.histAsync.pendingValid
			if !more {
				a.histAsync.computing = false
			}
			a.histMu.Unlock()

			if host != nil {
				host.Update(func() {})
			}
			if !more {
				return
			}
		}
	}()
}

// buildHistogramChannelPaths collapses a 128-bin channel into a single closed fill Path
// (plus an optional top-ridge cap Path), cutting ALL-mode draw calls from up to 640 fills
// down to 4 FillPath + 1 StrokePath calls.
func buildHistogramChannelPaths(bins *[cache.HistBins]float32, x0, yBase, pw, ph float32, wantCap bool) (fillPath, capPath *myui.Path) {
	if bins == nil || pw <= 0 || ph <= 0 {
		return nil, nil
	}
	step := pw / float32(cache.HistBins)
	inRun := false
	var lastXR float32
	for i := 0; i < cache.HistBins; i++ {
		v := clamp01F32(bins[i])
		if v <= 0.008 {
			if inRun {
				fillPath.LineTo(lastXR, yBase).Close()
				inRun = false
			}
			continue
		}
		bh := max(v*ph, 1.0)
		xL := x0 + float32(i)*step
		xR := xL + step
		by := yBase - bh
		if !inRun {
			if fillPath == nil {
				fillPath = &myui.Path{}
			}
			fillPath.MoveTo(xL, yBase).LineTo(xL, by).LineTo(xR, by)
			if wantCap {
				if capPath == nil {
					capPath = &myui.Path{}
				}
				capPath.MoveTo(xL, by).LineTo(xR, by)
			}
			inRun = true
		} else {
			fillPath.LineTo(xL, by).LineTo(xR, by)
			if wantCap {
				capPath.LineTo(xL, by).LineTo(xR, by)
			}
		}
		lastXR = xR
	}
	if inRun && fillPath != nil {
		fillPath.LineTo(lastXR, yBase).Close()
	}
	return fillPath, capPath
}

type histPathCache struct {
	valid     bool
	hist      cache.Histogram
	ch        uint8
	x0, yBase float32
	pw, ph    float32
	bFill     *myui.Path
	gFill     *myui.Path
	rFill     *myui.Path
	lumaFill  *myui.Path
	capPath   *myui.Path
}

type histStatStrCache struct {
	valid      bool
	meanLuma   float32
	shadowsPct float32
	highPct    float32
	meanStr    string
	shdStr     string
	hiStr      string
}

type histKeySet struct {
	root    string
	chBar   string
	chOpts  [6]string
	plot    string
	clipBlk string
	clipWht string
	stats   string
	stMean  string
	stShd   string
	stHi    string
}

var (
	histKeysInsp = histKeySet{
		root:    "insp-hist",
		chBar:   "insp-hist-ch-bar",
		chOpts:  [6]string{"insp-hist-ch-all", "insp-hist-ch-l", "insp-hist-ch-r", "insp-hist-ch-g", "insp-hist-ch-b", "insp-hist-ch-p"},
		plot:    "insp-hist-plot",
		clipBlk: "insp-hist-clip-blk",
		clipWht: "insp-hist-clip-wht",
		stats:   "insp-hist-stats",
		stMean:  "insp-hist-st-mean",
		stShd:   "insp-hist-st-shd",
		stHi:    "insp-hist-st-hi",
	}
	histKeysQE = histKeySet{
		root:    "qe-hist",
		chBar:   "qe-hist-ch-bar",
		chOpts:  [6]string{"qe-hist-ch-all", "qe-hist-ch-l", "qe-hist-ch-r", "qe-hist-ch-g", "qe-hist-ch-b", "qe-hist-ch-p"},
		plot:    "qe-hist-plot",
		clipBlk: "qe-hist-clip-blk",
		clipWht: "qe-hist-clip-wht",
		stats:   "qe-hist-stats",
		stMean:  "qe-hist-st-mean",
		stShd:   "qe-hist-st-shd",
		stHi:    "qe-hist-st-hi",
	}
	histKeysTable = [3]histKeySet{histKeysInsp, histKeysInsp, histKeysQE}
)

func (a *AppUI) toggleShadowClipWarning() {
	if a.grader == nil {
		return
	}
	if a.grader.ShowClip {
		a.grader.ShowClip = false
		a.grader.ShowShadowClip = false
		a.grader.ShowHighlightClip = true
		return
	}
	a.grader.ShowShadowClip = !a.grader.ShowShadowClip
}

func (a *AppUI) toggleHighlightClipWarning() {
	if a.grader == nil {
		return
	}
	if a.grader.ShowClip {
		a.grader.ShowClip = false
		a.grader.ShowShadowClip = true
		a.grader.ShowHighlightClip = false
		return
	}
	a.grader.ShowHighlightClip = !a.grader.ShowHighlightClip
}

func (a *AppUI) shadowClipActive() bool {
	return a.grader != nil && (a.grader.ShowClip || a.grader.ShowShadowClip)
}

func (a *AppUI) highlightClipActive() bool {
	return a.grader != nil && (a.grader.ShowClip || a.grader.ShowHighlightClip)
}

func (a *AppUI) anyClipWarningActive() bool {
	return a.grader != nil && (a.grader.ShowClip || a.grader.ShowShadowClip || a.grader.ShowHighlightClip)
}

func (a *AppUI) clearClipWarnings() {
	if a.grader == nil {
		return
	}
	a.grader.ShowClip = false
	a.grader.ShowShadowClip = false
	a.grader.ShowHighlightClip = false
}

func histogramHoverPct(hist cache.Histogram, ch uint8, level int) (cache.HistogramLevelSample, float32) {
	s := hist.QueryLevel(level)
	switch ch {
	case 2:
		return s, s.RPct
	case 3:
		return s, s.GPct
	case 4:
		return s, s.BPct
	default:
		return s, s.LumaPct
	}
}

func (a *AppUI) renderHistogramCard(c *myui.Context, hist cache.Histogram, parade cache.RGBParade, layout histogramLayout) {
	tr := a.tr()
	ch := a.histChannel
	paradeMode := ch == 5
	keys := &histKeysTable[layout]
	height := float32(84)
	switch layout {
	case histogramNarrowInspector:
		height = 76
	case histogramQuickEdit:
		height = 56
	}

	colGap := float32(6)
	if layout == histogramQuickEdit {
		colGap = 5
	}
	myui.Column(c.Key(keys.root)).FillWidth().Gap(colGap).Children(func() {
		if heading := tr.HistogramHeading; heading != "" {
			myui.Row(c).FillWidth().AlignItems(myui.Center).Gap(4).Children(func() {
				myui.Text(c, heading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
				myui.Spacer(c)

				type chOpt struct {
					id    uint8
					label string
					tip   string
					a11y  string
					col   myui.Color
				}
				rChCol, gChCol, bChCol := myui.RGB(248, 113, 113), myui.RGB(52, 211, 153), myui.RGB(96, 165, 250)
				if !IsDarkTheme {
					rChCol, gChCol, bChCol = myui.RGB(220, 38, 38), myui.RGB(5, 150, 105), myui.RGB(37, 99, 235)
				}
				opts := [6]chOpt{
					{0, "ALL", tr.HistModeRGB, "ALL", ColorTextPrimary},
					{1, "L", "", "L", ColorTextPrimary},
					{2, "R", "", "R", rChCol},
					{3, "G", "", "G", gChCol},
					{4, "B", "", "B", bChCol},
					{5, "P", tr.HistModeParade, tr.HistModeParade, ColorAccentBright},
				}
				myui.Row(c.Key(keys.chBar)).Gap(1.5).AlignItems(myui.Center).Children(func() {
					for i, opt := range opts {
						act := ch == opt.id
						b := myui.Box(c.Key(keys.chOpts[i])).
							Height(18).Padding(0, 4.5).Center().
							Cursor(myui.CursorPointer).
							Label(opt.a11y)
						if opt.tip != "" {
							b.Tooltip(opt.tip)
						}
						b.Radius(RadiusSubControl)
						if act {
							b.Background(ColorActiveNeutralBg)
						} else if b.Hovered() {
							b.Background(ColorChromeHoverBg)
						}
						fg := ColorTextMuted
						if act {
							fg = opt.col
						} else if b.Hovered() {
							fg = ColorTextPrimary
						}
						b.Children(func() {
							myui.Text(c, opt.label).FontSize(9).FontWeight(600).Font(FontMono).TextColor(fg).NoWrap().Shrink(0)
						})
						if b.Clicked() {
							a.histChannel = opt.id
						}
					}
				})
			})
		}

		box := myui.Box(c.Key(keys.plot)).FillWidth().Height(height).Clip().
			Radius(RadiusControl).Background(ColorPlotBg).Border(1, ColorPlotBorder)

		plotW := box.LayoutBounds().W
		if !box.Hovered() && a.histHoverLayout == layout && a.histHoverValid {
			a.histHoverValid = false
		}
		box.HandleInput(func(ev myui.InputEvent) bool {
			if ev.Kind != myui.InputPointerMove || paradeMode || !hist.Valid {
				return false
			}
			w := plotW
			if w <= 12 {
				w = 260
			}
			const padX = float32(6)
			pw := max(w-padX*2, 4)
			t := clamp32F((ev.X-padX)/pw, 0, 1)
			a.histHoverValid = true
			a.histHoverLevel = clampInt(int(math.Round(float64(t)*255.0)), 0, 255)
			a.histHoverLayout = layout
			return false
		})

		box.Draw(func(p *myui.Painter, r myui.Rect) {
			padX := float32(6)
			padTop := float32(7)
			padBot := float32(5)
			pw := max(r.W-padX*2, 4)
			ph := max(r.H-padTop-padBot, 4)
			x0 := r.X + padX
			yBase := r.Y + padTop + ph

			// Calibrated tonal background grid + baseline
			gridCol := ColorPlotGrid
			if paradeMode {
				p.Line(x0+pw/3.0, r.Y+4, x0+pw/3.0, yBase, 1, gridCol)
				p.Line(x0+pw*2.0/3.0, r.Y+4, x0+pw*2.0/3.0, yBase, 1, gridCol)
				p.Line(x0, yBase-ph*0.5, x0+pw, yBase-ph*0.5, 1, ColorPlotGrid)
				p.Line(x0, yBase, x0+pw, yBase, 1, ColorPlotAxis)
				if parade.Valid && parade.Cols > 0 && parade.Bins > 0 {
					const chanGap = float32(3)
					segW := max((pw-chanGap*2)/3.0, 2)
					colW := segW / float32(parade.Cols)
					binH := ph / float32(parade.Bins)
					chanColors := [3]myui.Color{
						myui.RGB(239, 68, 68),
						myui.RGB(16, 185, 129),
						myui.RGB(59, 130, 246),
					}
					for chIdx := 0; chIdx < 3; chIdx++ {
						cx0 := x0 + float32(chIdx)*(segW+chanGap)
						baseCol := chanColors[chIdx]
						for col := 0; col < parade.Cols; col++ {
							rx := cx0 + float32(col)*colW
							for bin := 0; bin < parade.Bins; bin++ {
								rv, gv, bv := parade.At(col, bin)
								v := rv
								if chIdx == 1 {
									v = gv
								} else if chIdx == 2 {
									v = bv
								}
								if v <= 0.04 {
									continue
								}
								alpha := clamp32F(0.20+v*0.80, 0.20, 1.0)
								ry := yBase - float32(bin+1)*binH
								p.Fill(myui.Rect{X: rx, Y: ry, W: max(colW, 1.0), H: max(binH, 1.0)}, baseCol.Alpha(alpha), 0)
							}
						}
					}
				}
				return
			}

			// Calibrated 4-zone tonal background grid (Blacks | Shadows | Highlights | Whites) + mid-level guide
			p.Line(x0+pw*0.25, r.Y+4, x0+pw*0.25, yBase, 1, gridCol)
			p.Line(x0+pw*0.50, r.Y+4, x0+pw*0.50, yBase, 1, gridCol)
			p.Line(x0+pw*0.75, r.Y+4, x0+pw*0.75, yBase, 1, gridCol)
			p.Line(x0, yBase-ph*0.5, x0+pw, yBase-ph*0.5, 1, ColorPlotGrid)
			p.Line(x0, yBase, x0+pw, yBase, 1, ColorPlotAxis)

			if !hist.Valid {
				return
			}

			pc := &a.histPathCaches[layout]
			if !pc.valid || pc.ch != ch || pc.x0 != x0 || pc.yBase != yBase || pc.pw != pw || pc.ph != ph || pc.hist != hist {
				pc.bFill, pc.gFill, pc.rFill, pc.lumaFill, pc.capPath = nil, nil, nil, nil, nil
				switch ch {
				case 1:
					pc.lumaFill, pc.capPath = buildHistogramChannelPaths(&hist.Luma, x0, yBase, pw, ph, true)
				case 2:
					pc.rFill, pc.capPath = buildHistogramChannelPaths(&hist.R, x0, yBase, pw, ph, true)
				case 3:
					pc.gFill, pc.capPath = buildHistogramChannelPaths(&hist.G, x0, yBase, pw, ph, true)
				case 4:
					pc.bFill, pc.capPath = buildHistogramChannelPaths(&hist.B, x0, yBase, pw, ph, true)
				default:
					pc.bFill, _ = buildHistogramChannelPaths(&hist.B, x0, yBase, pw, ph, false)
					pc.gFill, _ = buildHistogramChannelPaths(&hist.G, x0, yBase, pw, ph, false)
					pc.rFill, _ = buildHistogramChannelPaths(&hist.R, x0, yBase, pw, ph, false)
					pc.lumaFill, pc.capPath = buildHistogramChannelPaths(&hist.Luma, x0, yBase, pw, ph, true)
				}
				pc.hist = hist
				pc.ch = ch
				pc.x0 = x0
				pc.yBase = yBase
				pc.pw = pw
				pc.ph = ph
				pc.valid = true
			}

			lumaFill, lumaCap := myui.RGBA(226, 232, 240, 0.62), myui.RGBA(248, 250, 252, 0.95)
			lumaAllFill, lumaAllCap := myui.RGBA(226, 232, 240, 0.42), myui.RGBA(248, 250, 252, 0.86)
			if !IsDarkTheme {
				lumaFill, lumaCap = myui.RGBA(71, 85, 105, 0.54), myui.RGBA(30, 41, 59, 0.88)
				lumaAllFill, lumaAllCap = myui.RGBA(71, 85, 105, 0.34), myui.RGBA(30, 41, 59, 0.72)
			}
			switch ch {
			case 1:
				if pc.lumaFill != nil {
					p.FillPath(pc.lumaFill, lumaFill)
				}
				if pc.capPath != nil {
					p.StrokePath(pc.capPath, 1.2, lumaCap)
				}
			case 2:
				if pc.rFill != nil {
					p.FillPath(pc.rFill, myui.RGBA(239, 68, 68, 0.65))
				}
				if pc.capPath != nil {
					p.StrokePath(pc.capPath, 1.2, myui.RGBA(220, 38, 38, 0.92))
				}
			case 3:
				if pc.gFill != nil {
					p.FillPath(pc.gFill, myui.RGBA(16, 185, 129, 0.62))
				}
				if pc.capPath != nil {
					p.StrokePath(pc.capPath, 1.2, myui.RGBA(5, 150, 105, 0.92))
				}
			case 4:
				if pc.bFill != nil {
					p.FillPath(pc.bFill, myui.RGBA(59, 130, 246, 0.65))
				}
				if pc.capPath != nil {
					p.StrokePath(pc.capPath, 1.2, myui.RGBA(37, 99, 235, 0.92))
				}
			default:
				if pc.bFill != nil {
					p.FillPath(pc.bFill, myui.RGBA(59, 130, 246, 0.42))
				}
				if pc.gFill != nil {
					p.FillPath(pc.gFill, myui.RGBA(16, 185, 129, 0.38))
				}
				if pc.rFill != nil {
					p.FillPath(pc.rFill, myui.RGBA(239, 68, 68, 0.40))
				}
				if pc.lumaFill != nil {
					p.FillPath(pc.lumaFill, lumaAllFill)
				}
				if pc.capPath != nil {
					p.StrokePath(pc.capPath, 1.2, lumaAllCap)
				}
			}

			// Hover cursor vertical hairline + exact level (0..255) & % share readout capsule
			if a.histHoverValid && a.histHoverLayout == layout {
				lvl := clampInt(a.histHoverLevel, 0, 255)
				hx := x0 + (float32(lvl)/255.0)*pw
				p.Line(hx, r.Y+3, hx, yBase, 1.0, ColorAccentCyan.Alpha(0.85))
				sample, pct := histogramHoverPct(hist, ch, lvl)
				hoverTxt := fmt.Sprintf(tr.HistHoverFmt, sample.Level, pct)
				span := myui.Span{
					Text:     hoverTxt,
					Size:     9.5,
					Weight:   600,
					Color:    ColorTextPrimary,
					Font:     FontMono,
					Features: "tnum",
				}
				tw, th := p.MeasureText(0, span)
				pillW := tw + 10
				pillH := max(th+4, 15)
				px := clamp32F(hx-pillW*0.5, r.X+23, max(r.X+r.W-pillW-23, r.X+23))
				py := r.Y + 4
				pillRect := myui.Rect{X: px, Y: py, W: pillW, H: pillH}
				p.Fill(pillRect, ColorPopoverSolidBg.Alpha(0.88), 4)
				p.Stroke(pillRect, ColorControlBorder, 4, 0.75)
				p.RichText(px+5, py+(pillH-th)*0.5, 0, span)
			}
		})

		// Lightroom-style embedded top-left (Shadows) & top-right (Highlights) independent clipping toggles
		// available in BOTH Inspect Inspector and Quick Edit (zero extra height!).
		if hist.Valid && !a.State.Compare.Active {
			box.Children(func() {
				shadowOn := a.shadowClipActive()
				highOn := a.highlightClipActive()
				hasBlk := hist.BlackClipPct >= 0.15
				hasWht := hist.WhiteClipPct >= 0.15

				blkBtn := myui.Box(c.Key(keys.clipBlk)).
					Absolute().Top(5).Left(5).Size(15, 15).Radius(4).
					Cursor(myui.CursorPointer).
					Label(tr.ClipShadowOnly).
					Tooltip(a.clipCornerTip(tr.BlackClipTip, hist.BlackClipPct))
				blkHov := blkBtn.Hovered()
				blkBtn.Draw(func(p *myui.Painter, r myui.Rect) {
					if shadowOn || blkHov {
						p.Fill(r, ColorPopoverSolidBg.Alpha(0.86), 4)
						bdr := ColorControlHoverBorder
						if shadowOn {
							bdr = myui.RGBA(59, 130, 246, 0.78)
						}
						p.Stroke(r, bdr, 4, 1)
					}
					col := ColorTextDisabled
					if shadowOn || hasBlk {
						col = myui.RGB(59, 130, 246) // Shadow crush indicator
					} else if blkHov {
						col = ColorTextSecondary
					}
					tri := (&myui.Path{}).
						MoveTo(r.X+3.5, r.Y+3.5).
						LineTo(r.X+11.5, r.Y+3.5).
						LineTo(r.X+3.5, r.Y+11.5).
						Close()
					p.FillPath(tri, col)
				})
				if blkBtn.Clicked() {
					a.toggleShadowClipWarning()
				}

				whtBtn := myui.Box(c.Key(keys.clipWht)).
					Absolute().Top(5).Right(5).Size(15, 15).Radius(4).
					Cursor(myui.CursorPointer).
					Label(tr.ClipHighlightOnly).
					Tooltip(a.clipCornerTip(tr.WhiteClipTip, hist.WhiteClipPct))
				whtHov := whtBtn.Hovered()
				whtBtn.Draw(func(p *myui.Painter, r myui.Rect) {
					if highOn || whtHov {
						p.Fill(r, ColorPopoverSolidBg.Alpha(0.86), 4)
						bdr := ColorControlHoverBorder
						if highOn {
							bdr = myui.RGBA(239, 68, 68, 0.78)
						}
						p.Stroke(r, bdr, 4, 1)
					}
					col := ColorTextDisabled
					if highOn || hasWht {
						col = myui.RGB(239, 68, 68) // Highlight blow indicator
					} else if whtHov {
						col = ColorTextSecondary
					}
					tri := (&myui.Path{}).
						MoveTo(r.X+3.5, r.Y+3.5).
						LineTo(r.X+11.5, r.Y+3.5).
						LineTo(r.X+11.5, r.Y+11.5).
						Close()
					p.FillPath(tri, col)
				})
				if whtBtn.Clicked() {
					a.toggleHighlightClipWarning()
				}
			})
		}

		if layout != histogramQuickEdit && hist.Valid {
			sc := &a.histStatCache
			if !sc.valid || sc.meanLuma != hist.MeanLuma || sc.shadowsPct != hist.ShadowsPct || sc.highPct != hist.HighlightsPct {
				sc.meanLuma = hist.MeanLuma
				sc.shadowsPct = hist.ShadowsPct
				sc.highPct = hist.HighlightsPct
				sc.meanStr = fmt.Sprintf("%.0f%%", hist.MeanLuma)
				sc.shdStr = fmt.Sprintf("%.0f%%", hist.ShadowsPct)
				sc.hiStr = fmt.Sprintf("%.0f%%", hist.HighlightsPct)
				sc.valid = true
			}
			statChip, gap := histStatChip, float32(6)
			if layout == histogramNarrowInspector {
				statChip, gap = narrowHistStatChip, 5
			}
			myui.Row(c.Key(keys.stats)).FillWidth().Gap(gap).Children(func() {
				statChip(c, keys.stMean, tr.HistMeanLuma, sc.meanStr)
				statChip(c, keys.stShd, tr.HistShadows, sc.shdStr)
				statChip(c, keys.stHi, tr.HistHighlights, sc.hiStr)
			})
		}
	})
}

func histStatChip(c *myui.Context, key, label, value string) {
	chip := myui.Row(c.Key(key)).Grow(1).Padding(4, 7).AlignItems(myui.Center).Gap(4).
		Radius(RadiusControl).Background(ColorSurfaceSubtle)
	chip.Children(func() {
		myui.Text(c, label).FontSize(10).FontWeight(500).TextColor(ColorTextMuted).NoWrap().Shrink(0)
		myui.Spacer(c)
		myui.Text(c, value).FontSize(10.5).FontWeight(600).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextPrimary).NoWrap().Shrink(0)
	})
}

func narrowHistStatChip(c *myui.Context, key, label, value string) {
	chip := myui.Column(c.Key(key)).Grow(1).Basis(0).MinWidth(0).Padding(5, 4).Gap(2).AlignItems(myui.Center).
		Radius(RadiusControl).Background(ColorSurfaceSubtle)
	chip.Children(func() {
		myui.Text(c, label).FontSize(9.5).FontWeight(500).TextColor(ColorTextMuted).NoWrap()
		myui.Text(c, value).FontSize(11).FontWeight(600).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextPrimary).NoWrap()
	})
}

// computeGradedHistogram computes the live color-graded histogram for thumb.
// When Vignette is active, cache.ComputeTransformedHistogramUV evaluates exact pixel-center (u, v)
// coordinates directly in float64 with zero intermediate bitmap allocation so skipped transparent
// pixels never drift Vignette falloff.
func computeGradedHistogram(thumb *image.NRGBA, rec editor.Recipe) cache.Histogram {
	if thumb == nil {
		return cache.Histogram{}
	}
	var lutPtr *editor.CurveLUT256
	if rec.HasCurveEdits() {
		built := editor.BuildCurveLUT256(rec)
		lutPtr = &built
	}
	gradeEval := editor.NewGradeEvaluator(rec, lutPtr)
	if math.Abs(rec.Vignette) <= 0.05 {
		return cache.ComputeTransformedHistogram(thumb, func(r, g, b float64) (float64, float64, float64) {
			return gradeEval.Eval(r, g, b)
		})
	}
	return cache.ComputeTransformedHistogramUV(thumb, func(u, v, r, g, b float64) (float64, float64, float64) {
		r, g, b = gradeEval.Eval(r, g, b)
		return editor.ApplyVignetteSRGB(r, g, b, u, v, rec.Vignette)
	})
}

func clamp01F32(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
