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
	if curPath != "" {
		hist = a.metaStore.Get(curPath, asset.Thumb).Hist
	}
	if asset.Thumb != nil && a.Recipe.HasColorEdits() {
		rec := a.Recipe
		hc := &a.histCache
		if hc.valid &&
			hc.path == curPath &&
			hc.thumb == asset.Thumb &&
			hc.recipe.ColorEqualApprox(rec) {
			hist = hc.hist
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
	a.renderHistogramCard(c, hist, layout)
}

func (a *AppUI) renderHistogramCard(c *myui.Context, hist cache.Histogram, layout histogramLayout) {
	tr := a.tr()
	ch := a.histChannel
	key, height := "insp-hist", float32(84)
	switch layout {
	case histogramNarrowInspector:
		height = 76
	case histogramQuickEdit:
		key, height = "qe-hist", 56
	}

	colGap := float32(6)
	if layout == histogramQuickEdit {
		colGap = 5
	}
	myui.Column(c.Key(key)).FillWidth().Gap(colGap).Children(func() {
		if heading := tr.HistogramHeading; heading != "" {
			myui.Row(c).FillWidth().AlignItems(myui.Center).Gap(4).Children(func() {
				myui.Text(c, heading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
				myui.Spacer(c)

				type chOpt struct {
					id    uint8
					key   string
					label string
					col   myui.Color
				}
				rChCol, gChCol, bChCol := myui.RGB(248, 113, 113), myui.RGB(52, 211, 153), myui.RGB(96, 165, 250)
				if !IsDarkTheme {
					rChCol, gChCol, bChCol = myui.RGB(220, 38, 38), myui.RGB(5, 150, 105), myui.RGB(37, 99, 235)
				}
				opts := []chOpt{
					{0, "all", "ALL", ColorTextPrimary},
					{1, "l", "L", ColorTextPrimary},
					{2, "r", "R", rChCol},
					{3, "g", "G", gChCol},
					{4, "b", "B", bChCol},
				}
				myui.Row(c.Key(key + "-ch-bar")).Gap(2).AlignItems(myui.Center).Children(func() {
					for _, opt := range opts {
						opt := opt
						act := ch == opt.id
						b := myui.Box(c.Key(key + "-ch-" + opt.key)).
							Height(18).Padding(0, 5).Center().
							Cursor(myui.CursorPointer).
							Label(opt.label)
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

		box := myui.Box(c.Key(key + "-plot")).FillWidth().Height(height).Clip().
			Radius(RadiusControl).Background(ColorPlotBg).Border(1, ColorPlotBorder)
		box.Draw(func(p *myui.Painter, r myui.Rect) {
			padX := float32(6)
			padTop := float32(7)
			padBot := float32(5)
			pw := max(r.W-padX*2, 4)
			ph := max(r.H-padTop-padBot, 4)
			x0 := r.X + padX
			yBase := r.Y + padTop + ph

			// Calibrated 4-zone tonal background grid (Blacks | Shadows | Highlights | Whites) + mid-level guide
			gridCol := ColorPlotGrid
			for _, frac := range []float32{0.25, 0.50, 0.75} {
				gx := x0 + pw*frac
				p.Line(gx, r.Y+4, gx, yBase, 1, gridCol)
			}
			p.Line(x0, yBase-ph*0.5, x0+pw, yBase-ph*0.5, 1, ColorPlotGrid)
			p.Line(x0, yBase, x0+pw, yBase, 1, ColorPlotAxis)

			if !hist.Valid {
				return
			}

			step := pw / float32(cache.HistBins)
			barW := max(step-0.35, 1.0)

			drawBars := func(bins *[cache.HistBins]float32, fillCol, capCol myui.Color, drawCap bool) {
				for i := 0; i < cache.HistBins; i++ {
					v := clamp01F32(bins[i])
					if v <= 0.008 {
						continue
					}
					bh := max(v*ph, 1.0)
					bx := x0 + float32(i)*step
					by := yBase - bh
					p.Fill(myui.Rect{X: bx, Y: by, W: barW, H: bh}, fillCol, 0)
					if drawCap && bh >= 1.5 {
						p.Fill(myui.Rect{X: bx, Y: by, W: barW, H: 1.2}, capCol, 0)
					}
				}
			}

			lumaFill, lumaCap := myui.RGBA(226, 232, 240, 0.62), myui.RGBA(248, 250, 252, 0.95)
			lumaAllFill, lumaAllCap := myui.RGBA(226, 232, 240, 0.42), myui.RGBA(248, 250, 252, 0.86)
			if !IsDarkTheme {
				lumaFill, lumaCap = myui.RGBA(71, 85, 105, 0.54), myui.RGBA(30, 41, 59, 0.88)
				lumaAllFill, lumaAllCap = myui.RGBA(71, 85, 105, 0.34), myui.RGBA(30, 41, 59, 0.72)
			}
			switch ch {
			case 1:
				drawBars(&hist.Luma, lumaFill, lumaCap, true)
			case 2:
				drawBars(&hist.R, myui.RGBA(239, 68, 68, 0.65), myui.RGBA(220, 38, 38, 0.92), true)
			case 3:
				drawBars(&hist.G, myui.RGBA(16, 185, 129, 0.62), myui.RGBA(5, 150, 105, 0.92), true)
			case 4:
				drawBars(&hist.B, myui.RGBA(59, 130, 246, 0.65), myui.RGBA(37, 99, 235, 0.92), true)
			default:
				drawBars(&hist.B, myui.RGBA(59, 130, 246, 0.42), myui.Transparent, false)
				drawBars(&hist.G, myui.RGBA(16, 185, 129, 0.38), myui.Transparent, false)
				drawBars(&hist.R, myui.RGBA(239, 68, 68, 0.40), myui.Transparent, false)
				drawBars(&hist.Luma, lumaAllFill, lumaAllCap, true)
			}
		})

		// Lightroom-style embedded top-left (Blacks) & top-right (Whites) clipping indicators (zero extra height!)
		if layout == histogramQuickEdit && hist.Valid {
			box.Children(func() {
				clipOn := a.grader != nil && a.grader.ShowClip
				hasBlk := hist.BlackClipPct >= 0.15
				hasWht := hist.WhiteClipPct >= 0.15

				blkBtn := myui.Box(c.Key(key + "-clip-blk")).
					Absolute().Top(5).Left(5).Size(15, 15).Radius(4).
					Cursor(myui.CursorPointer).
					Tooltip(a.clipCornerTip(tr.BlackClipTip, hist.BlackClipPct))
				blkHov := blkBtn.Hovered()
				blkBtn.Draw(func(p *myui.Painter, r myui.Rect) {
					if clipOn || blkHov {
						p.Fill(r, ColorPopoverSolidBg.Alpha(0.86), 4)
						bdr := ColorControlHoverBorder
						if clipOn {
							bdr = myui.RGBA(59, 130, 246, 0.78)
						}
						p.Stroke(r, bdr, 4, 1)
					}
					col := ColorTextDisabled
					if hasBlk {
						col = myui.RGB(59, 130, 246) // Shadow crush indicator
					} else if clipOn || blkHov {
						col = ColorTextSecondary
					}
					tri := (&myui.Path{}).
						MoveTo(r.X+3.5, r.Y+3.5).
						LineTo(r.X+11.5, r.Y+3.5).
						LineTo(r.X+3.5, r.Y+11.5).
						Close()
					p.FillPath(tri, col)
				})
				if blkBtn.Clicked() && a.grader != nil {
					a.grader.ShowClip = !a.grader.ShowClip
				}

				whtBtn := myui.Box(c.Key(key + "-clip-wht")).
					Absolute().Top(5).Right(5).Size(15, 15).Radius(4).
					Cursor(myui.CursorPointer).
					Tooltip(a.clipCornerTip(tr.WhiteClipTip, hist.WhiteClipPct))
				whtHov := whtBtn.Hovered()
				whtBtn.Draw(func(p *myui.Painter, r myui.Rect) {
					if clipOn || whtHov {
						p.Fill(r, ColorPopoverSolidBg.Alpha(0.86), 4)
						bdr := ColorControlHoverBorder
						if clipOn {
							bdr = myui.RGBA(239, 68, 68, 0.78)
						}
						p.Stroke(r, bdr, 4, 1)
					}
					col := ColorTextDisabled
					if hasWht {
						col = myui.RGB(239, 68, 68) // Highlight blow indicator
					} else if clipOn || whtHov {
						col = ColorTextSecondary
					}
					tri := (&myui.Path{}).
						MoveTo(r.X+3.5, r.Y+3.5).
						LineTo(r.X+11.5, r.Y+3.5).
						LineTo(r.X+11.5, r.Y+11.5).
						Close()
					p.FillPath(tri, col)
				})
				if whtBtn.Clicked() && a.grader != nil {
					a.grader.ShowClip = !a.grader.ShowClip
				}
			})
		}

		if layout != histogramQuickEdit && hist.Valid {
			statChip, gap := histStatChip, float32(6)
			if layout == histogramNarrowInspector {
				statChip, gap = narrowHistStatChip, 5
			}
			myui.Row(c.Key(key + "-stats")).FillWidth().Gap(gap).Children(func() {
				statChip(c, key+"-st-mean", tr.HistMeanLuma, fmt.Sprintf("%.0f%%", hist.MeanLuma))
				statChip(c, key+"-st-shd", tr.HistShadows, fmt.Sprintf("%.0f%%", hist.ShadowsPct))
				statChip(c, key+"-st-hi", tr.HistHighlights, fmt.Sprintf("%.0f%%", hist.HighlightsPct))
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
