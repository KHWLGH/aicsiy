package ui

import (
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

// buildHistogramCard computes the active (or live color-graded) RGB/Luma histogram for asset
// and renders it inside a calm Apple HIG matte card.
func (a *AppUI) buildHistogramCard(c *myui.Context, asset *decoder.Asset, compact bool) {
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
			hc.exposure == rec.Exposure &&
			hc.contrast == rec.Contrast &&
			hc.highlights == rec.Highlights &&
			hc.shadows == rec.Shadows &&
			hc.warmth == rec.Warmth &&
			hc.tint == rec.Tint &&
			hc.vibrance == rec.Vibrance &&
			hc.saturation == rec.Saturation {
			hist = hc.hist
		} else {
			recCopy := rec
			hist = cache.ComputeTransformedHistogram(asset.Thumb, func(r, g, b float64) (float64, float64, float64) {
				return editor.EvalGradeSRGB(r, g, b, recCopy)
			})
			hc.path = curPath
			hc.exposure = rec.Exposure
			hc.contrast = rec.Contrast
			hc.highlights = rec.Highlights
			hc.shadows = rec.Shadows
			hc.warmth = rec.Warmth
			hc.tint = rec.Tint
			hc.vibrance = rec.Vibrance
			hc.saturation = rec.Saturation
			hc.hist = hist
			hc.valid = true
		}
	}
	h := float32(72)
	key := "insp-hist"
	if compact {
		h = 62
		key = "qe-hist"
	}
	renderHistogramCard(c, key, a.tr().HistogramHeading, hist, h)
}

func renderHistogramCard(c *myui.Context, key, heading string, hist cache.Histogram, height float32) {
	myui.Column(c.Key(key)).FillWidth().Gap(6).Children(func() {
		if heading != "" {
			myui.Row(c).FillWidth().AlignItems(myui.Center).Children(func() {
				myui.Text(c, heading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)
				myui.Spacer(c)
				myui.Row(c).Gap(5).AlignItems(myui.Center).Children(func() {
					myui.Box(c).Size(5, 5).Radius(2.5).Background(myui.RGB(248, 113, 113))
					myui.Box(c).Size(5, 5).Radius(2.5).Background(myui.RGB(52, 211, 153))
					myui.Box(c).Size(5, 5).Radius(2.5).Background(myui.RGB(96, 165, 250))
					myui.Box(c).Size(5, 5).Radius(2.5).Background(ColorTextPrimary)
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

			gridCol := myui.RGBA(255, 255, 255, 0.05)
			for _, frac := range []float32{0.25, 0.50, 0.75} {
				gx := x0 + pw*frac
				p.Line(gx, r.Y+4, gx, r.Y+r.H-4, 1, gridCol)
			}

			if !hist.Valid {
				return
			}

			drawChannel := func(bins *[cache.HistBins]float32, fillCol, strokeCol myui.Color, strokeW float32) {
				area := &myui.Path{}
				line := (&myui.Path{}).Cap(myui.RoundCap).Join(myui.RoundJoin)
				area.MoveTo(x0, yBase)
				for i := 0; i < cache.HistBins; i++ {
					tx := float32(i) / float32(cache.HistBins-1)
					px := x0 + tx*pw
					py := yBase - clamp01F32(bins[i])*ph
					area.LineTo(px, py)
					if i == 0 {
						line.MoveTo(px, py)
					} else {
						line.LineTo(px, py)
					}
				}
				area.LineTo(x0+pw, yBase)
				area.Close()
				p.FillPath(area, fillCol)
				p.StrokePath(line, strokeW, strokeCol)
			}

			drawChannel(&hist.B, myui.RGBA(59, 130, 246, 0.18), myui.RGBA(96, 165, 250, 0.62), 1.1)
			drawChannel(&hist.G, myui.RGBA(16, 185, 129, 0.15), myui.RGBA(52, 211, 153, 0.60), 1.1)
			drawChannel(&hist.R, myui.RGBA(239, 68, 68, 0.15), myui.RGBA(248, 113, 113, 0.60), 1.1)
			drawChannel(&hist.Luma, myui.RGBA(224, 242, 254, 0.10), myui.RGBA(240, 249, 255, 0.88), 1.35)
		})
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
