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
		key, height = "qe-hist", 68
	}

	myui.Column(c.Key(key)).FillWidth().Gap(6).Children(func() {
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
				opts := []chOpt{
					{0, "all", "ALL", ColorTextPrimary},
					{1, "l", "L", myui.RGB(241, 245, 249)},
					{2, "r", "R", myui.RGB(248, 113, 113)},
					{3, "g", "G", myui.RGB(52, 211, 153)},
					{4, "b", "B", myui.RGB(96, 165, 250)},
				}
				myui.Row(c.Key(key + "-ch-bar")).Gap(2).AlignItems(myui.Center).Children(func() {
					for _, opt := range opts {
						opt := opt
						act := ch == opt.id
						b := myui.Box(c.Key(key + "-ch-" + opt.key)).
							Height(18).Padding(0, 5).Center().
							Cursor(myui.CursorPointer).
							Label(opt.label)
						StyleMattePill(b, 5, act, b.Hovered())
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

		box := myui.Box(c.Key(key + "-plot")).FillWidth().Height(height).Clip()
		StyleMatteCard(box, 10)
		box.Draw(func(p *myui.Painter, r myui.Rect) {
			padX := float32(6)
			padTop := float32(7)
			padBot := float32(5)
			pw := max(r.W-padX*2, 4)
			ph := max(r.H-padTop-padBot, 4)
			x0 := r.X + padX
			yBase := r.Y + padTop + ph

			// Calibrated 4-zone tonal background grid (Blacks | Shadows | Highlights | Whites) + mid-level guide
			gridCol := myui.RGBA(255, 255, 255, 0.06)
			for _, frac := range []float32{0.25, 0.50, 0.75} {
				gx := x0 + pw*frac
				p.Line(gx, r.Y+4, gx, yBase, 1, gridCol)
			}
			p.Line(x0, yBase-ph*0.5, x0+pw, yBase-ph*0.5, 1, myui.RGBA(255, 255, 255, 0.04))
			p.Line(x0, yBase, x0+pw, yBase, 1, myui.RGBA(255, 255, 255, 0.10))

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

			switch ch {
			case 1:
				drawBars(&hist.Luma, myui.RGBA(226, 232, 240, 0.62), myui.RGBA(248, 250, 252, 0.95), true)
			case 2:
				drawBars(&hist.R, myui.RGBA(239, 68, 68, 0.65), myui.RGBA(252, 165, 165, 0.95), true)
			case 3:
				drawBars(&hist.G, myui.RGBA(16, 185, 129, 0.62), myui.RGBA(110, 231, 183, 0.95), true)
			case 4:
				drawBars(&hist.B, myui.RGBA(59, 130, 246, 0.65), myui.RGBA(147, 197, 253, 0.95), true)
			default:
				drawBars(&hist.B, myui.RGBA(59, 130, 246, 0.42), myui.Transparent, false)
				drawBars(&hist.G, myui.RGBA(16, 185, 129, 0.38), myui.Transparent, false)
				drawBars(&hist.R, myui.RGBA(239, 68, 68, 0.40), myui.Transparent, false)
				drawBars(&hist.Luma, myui.RGBA(226, 232, 240, 0.42), myui.RGBA(248, 250, 252, 0.86), true)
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
						p.Fill(r, myui.RGBA(14, 18, 26, 0.78), 4)
						bdr := myui.RGBA(255, 255, 255, 0.24)
						if clipOn {
							bdr = myui.RGBA(96, 165, 250, 0.72)
						}
						p.Stroke(r, bdr, 4, 1)
					}
					col := myui.RGBA(255, 255, 255, 0.22)
					if hasBlk {
						col = myui.RGB(96, 165, 250) // Ice-blue shadow crush indicator
					} else if clipOn || blkHov {
						col = myui.RGBA(255, 255, 255, 0.55)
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
						p.Fill(r, myui.RGBA(14, 18, 26, 0.78), 4)
						bdr := myui.RGBA(255, 255, 255, 0.24)
						if clipOn {
							bdr = myui.RGBA(248, 113, 113, 0.72)
						}
						p.Stroke(r, bdr, 4, 1)
					}
					col := myui.RGBA(255, 255, 255, 0.22)
					if hasWht {
						col = myui.RGB(248, 113, 113) // Coral-red highlight blow indicator
					} else if clipOn || whtHov {
						col = myui.RGBA(255, 255, 255, 0.55)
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
	chip := myui.Row(c.Key(key)).Grow(1).Padding(4, 7).AlignItems(myui.Center).Gap(4)
	StyleMatteCard(chip, 7)
	chip.Children(func() {
		myui.Text(c, label).FontSize(10).FontWeight(500).TextColor(ColorTextMuted).NoWrap().Shrink(0)
		myui.Spacer(c)
		myui.Text(c, value).FontSize(10.5).FontWeight(600).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextPrimary).NoWrap().Shrink(0)
	})
}

func narrowHistStatChip(c *myui.Context, key, label, value string) {
	chip := myui.Column(c.Key(key)).Grow(1).Basis(0).MinWidth(0).Padding(5, 4).Gap(2).AlignItems(myui.Center)
	StyleMatteCard(chip, 7)
	chip.Children(func() {
		myui.Text(c, label).FontSize(9.5).FontWeight(500).TextColor(ColorTextMuted).NoWrap()
		myui.Text(c, value).FontSize(11).FontWeight(600).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextPrimary).NoWrap()
	})
}

// computeGradedHistogram computes the live color-graded histogram for thumb.
// When Vignette is active, exact spatial (x, y) -> (u, v) coordinates are evaluated directly
// on a <=64x64 sampled image (leaving transparent a<16 pixels transparent) before binning,
// so skipped transparent pixels never drift Vignette UV coordinates.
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
	tb := thumb.Bounds()
	tw, th := tb.Dx(), tb.Dy()
	if tw <= 0 || th <= 0 {
		return cache.Histogram{}
	}
	stepX := max(tw/64, 1)
	stepY := max(th/64, 1)
	cols := (tw + stepX - 1) / stepX
	rows := (th + stepY - 1) / stepY
	sampled := image.NewNRGBA(image.Rect(0, 0, cols, rows))
	invW := 1.0 / float64(tw)
	invH := 1.0 / float64(th)
	halfX := 0.5 * float64(stepX)
	halfY := 0.5 * float64(stepY)
	for dy, y := 0, tb.Min.Y; y < tb.Max.Y; dy, y = dy+1, y+stepY {
		sRow := (y - tb.Min.Y) * thumb.Stride
		dRow := dy * sampled.Stride
		v := min((float64(y-tb.Min.Y)+halfY)*invH, 1.0)
		for dx, x := 0, tb.Min.X; x < tb.Max.X; dx, x = dx+1, x+stepX {
			so := sRow + (x-tb.Min.X)*4
			a8 := thumb.Pix[so+3]
			if a8 < 16 {
				continue
			}
			u := min((float64(x-tb.Min.X)+halfX)*invW, 1.0)
			gr, gg, gb := gradeEval.Eval(
				float64(thumb.Pix[so+0])/255.0,
				float64(thumb.Pix[so+1])/255.0,
				float64(thumb.Pix[so+2])/255.0,
			)
			gr, gg, gb = editor.ApplyVignetteSRGB(gr, gg, gb, u, v, rec.Vignette)
			do := dRow + dx*4
			sampled.Pix[do+0] = uint8(math.Round(clampF64(gr, 0, 1) * 255))
			sampled.Pix[do+1] = uint8(math.Round(clampF64(gg, 0, 1) * 255))
			sampled.Pix[do+2] = uint8(math.Round(clampF64(gb, 0, 1) * 255))
			sampled.Pix[do+3] = a8
		}
	}
	return cache.ComputeHistogram(sampled)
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
