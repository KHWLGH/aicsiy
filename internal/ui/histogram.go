package ui

import (
	"aicsiy/internal/cache"

	myui "github.com/egoist/mygo/ui"
)

// buildHistogramCard renders a sleek optical glass card displaying a smooth 64-bin
// RGB + Rec.709 Luminance waveform histogram with subtle 25%/50%/75% exposure guides.
func buildHistogramCard(c *myui.Context, key, heading string, hist cache.Histogram) {
	myui.Column(c.Key(key)).FillWidth().Gap(7).Children(func() {
		if heading != "" {
			myui.Row(c).FillWidth().AlignItems(myui.Center).Children(func() {
				myui.Text(c, heading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)
				myui.Spacer(c)
				// Tiny RGB + Luma channel legend dots
				myui.Row(c).Gap(5).AlignItems(myui.Center).Children(func() {
					myui.Box(c).Size(6, 6).Radius(3).Background(myui.RGB(248, 113, 113))
					myui.Box(c).Size(6, 6).Radius(3).Background(myui.RGB(52, 211, 153))
					myui.Box(c).Size(6, 6).Radius(3).Background(myui.RGB(96, 165, 250))
					myui.Box(c).Size(6, 6).Radius(3).Background(ColorTextPrimary)
				})
			})
		}

		box := myui.Box(c.Key(key + "-plot")).FillWidth().Height(74).Clip()
		StyleGlassCard(box, 10, false, false)
		box.Draw(func(p *myui.Painter, r myui.Rect) {
			padX := float32(6)
			padTop := float32(8)
			padBot := float32(6)
			pw := max(r.W-padX*2, 4)
			ph := max(r.H-padTop-padBot, 4)
			x0 := r.X + padX
			yBase := r.Y + padTop + ph

			// Exposure zone quarter hairlines (Shadows | Quarter | Mid | Three-Quarter | Highlights)
			gridCol := myui.RGBA(255, 255, 255, 0.06)
			for _, frac := range []float32{0.25, 0.50, 0.75} {
				gx := x0 + pw*frac
				p.Line(gx, r.Y+4, gx, r.Y+r.H-4, 1, gridCol)
			}
			p.Line(x0, r.Y+padTop+ph*0.5, x0+pw, r.Y+padTop+ph*0.5, 1, myui.RGBA(255, 255, 255, 0.04))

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

			// Layered RGB translucent waves + bright Luminance master curve
			drawChannel(&hist.B, myui.RGBA(59, 130, 246, 0.20), myui.RGBA(96, 165, 250, 0.65), 1.15)
			drawChannel(&hist.G, myui.RGBA(16, 185, 129, 0.16), myui.RGBA(52, 211, 153, 0.62), 1.15)
			drawChannel(&hist.R, myui.RGBA(239, 68, 68, 0.16), myui.RGBA(248, 113, 113, 0.62), 1.15)
			drawChannel(&hist.Luma, myui.RGBA(224, 242, 254, 0.12), myui.RGBA(240, 249, 255, 0.90), 1.45)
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
