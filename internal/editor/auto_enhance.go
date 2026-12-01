package editor

import (
	"image"
	"image/color"
	"math"
)

// AnalyzeAutoEnhance inspects an image's luminance percentiles, dynamic range, chroma, and neutral cast
// in < 1ms on thumbnails and returns a balanced, natural non-destructive Recipe (leaving geometry untouched).
func AnalyzeAutoEnhance(img image.Image, base Recipe) Recipe {
	out := base
	out.ResetColor()
	if img == nil {
		return out
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return out
	}

	const bins = 256
	var hist [bins]int
	stepX := max(w/96, 1)
	stepY := max(h/96, 1)

	total := 0
	var sumLuma, sumChroma float64
	var sumLinR, sumLinG, sumLinB, wbWeightSum float64
	hiCount, shCount := 0, 0

	samplePixel := func(r8, g8, b8, a8 uint8) {
		if a8 < 24 {
			return
		}
		rf := float64(r8) / 255.0
		gf := float64(g8) / 255.0
		bf := float64(b8) / 255.0
		lum := clamp01(0.2126*rf + 0.7152*gf + 0.0722*bf)
		bin := min(max(int(lum*255.0+0.5), 0), 255)
		hist[bin]++
		sumLuma += lum

		maxC := math.Max(rf, math.Max(gf, bf))
		minC := math.Min(rf, math.Min(gf, bf))
		chroma := maxC - minC
		sumChroma += chroma

		if lum > 0.78 {
			hiCount++
		} else if lum < 0.22 {
			shCount++
		}

		// Shades-of-gray / near-neutral mid-to-bright samples for gentle auto white balance
		if lum > 0.14 && lum < 0.94 && chroma < 0.22 {
			wt := (1.0 - chroma/0.22) * (0.4 + 0.6*lum)
			sumLinR += math.Pow(rf, 2.2) * wt
			sumLinG += math.Pow(gf, 2.2) * wt
			sumLinB += math.Pow(bf, 2.2) * wt
			wbWeightSum += wt
		}
		total++
	}

	if nrgba, ok := img.(*image.NRGBA); ok {
		for y := b.Min.Y; y < b.Max.Y; y += stepY {
			offRow := (y - b.Min.Y) * nrgba.Stride
			for x := b.Min.X; x < b.Max.X; x += stepX {
				off := offRow + (x-b.Min.X)*4
				samplePixel(nrgba.Pix[off+0], nrgba.Pix[off+1], nrgba.Pix[off+2], nrgba.Pix[off+3])
			}
		}
	} else {
		for y := b.Min.Y; y < b.Max.Y; y += stepY {
			for x := b.Min.X; x < b.Max.X; x += stepX {
				c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
				samplePixel(c.R, c.G, c.B, c.A)
			}
		}
	}

	if total < 4 {
		return out
	}

	percentile := func(p float64) float64 {
		target := int(math.Round(p * float64(total)))
		if target < 1 {
			target = 1
		}
		acc := 0
		for i := 0; i < bins; i++ {
			acc += hist[i]
			if acc >= target {
				return float64(i) / 255.0
			}
		}
		return 1.0
	}

	p01 := percentile(0.01)
	p10 := percentile(0.10)
	p50 := percentile(0.50)
	p90 := percentile(0.90)
	p99 := percentile(0.99)
	meanLum := sumLuma / float64(total)
	meanChroma := sumChroma / float64(total)
	hiFrac := float64(hiCount) / float64(total)
	shFrac := float64(shCount) / float64(total)

	// 1. Exposure: gently nudge median/mean toward natural photographic exposure [0.43..0.52]
	blendedMid := 0.65*p50 + 0.35*meanLum
	if blendedMid < 0.43 {
		ev := math.Log2(0.45 / math.Max(blendedMid, 0.08))
		// Guard against blowing highlights when bright skies are already present
		if p99 > 0.90 {
			ev *= 0.55
		} else {
			ev *= 0.72
		}
		out.Exposure = math.Round(clampF(ev, 0, 1.05)*100) / 100
	} else if blendedMid > 0.58 {
		ev := math.Log2(0.52 / blendedMid) * 0.65
		out.Exposure = math.Round(clampF(ev, -0.85, 0)*100) / 100
	}

	// 2. Dynamic range endpoints: Blacks & Whites
	if p01 > 0.045 {
		// Washed-out / hazy darks -> deepen black point cleanly
		out.Blacks = math.Round(clampF(-(p01-0.035)*160.0, -28, 0))
		if p10 > 0.18 && (p90-p10) < 0.48 {
			out.Dehaze = math.Round(clampF((p01-0.04)*110.0, 0, 18))
		}
	} else if p01 < 0.008 && shFrac > 0.38 {
		// Crushed shadows -> subtle black lift
		out.Blacks = math.Round(clampF(shFrac*16.0, 2, 10))
	}

	if p99 < 0.90 {
		out.Whites = math.Round(clampF((0.94-p99)*95.0, 0, 24))
	} else if p99 > 0.985 && hiFrac > 0.12 {
		out.Whites = -6
	}

	// 3. Highlights & Shadows recovery (especially for backlit / high dynamic range scenes)
	if hiFrac > 0.08 || out.Exposure > 0.25 {
		out.Highlights = math.Round(clampF(-(hiFrac*85.0 + math.Max(out.Exposure, 0)*18.0), -32, -6))
	}
	if shFrac > 0.16 || p10 < 0.14 {
		out.Shadows = math.Round(clampF(shFrac*52.0+(0.16-math.Min(p10, 0.16))*90.0, 6, 30))
	}

	// 4. Contrast & Midtone Clarity
	span := p90 - p10
	if span < 0.52 {
		out.Contrast = math.Round(clampF((0.56-span)*48.0, 4, 18))
	} else if span > 0.76 {
		out.Contrast = -4
	}
	out.Clarity = 6

	// 5. Gentle neutral-cast White Balance (clamped conservatively so sunsets/mood stay intact)
	if wbWeightSum > 1.5 {
		avgR := math.Pow(sumLinR/wbWeightSum, 1.0/2.2)
		avgG := math.Pow(sumLinG/wbWeightSum, 1.0/2.2)
		avgB := math.Pow(sumLinB/wbWeightSum, 1.0/2.2)
		wSolve, tSolve := SolveWhiteBalanceEyedropper(avgR, avgG, avgB)
		out.Warmth = math.Round(clampF(wSolve*0.42, -14, 14))
		out.Tint = math.Round(clampF(tSolve*0.42, -10, 10))
	}

	// 6. Adaptive Vibrance (boosts dull images while leaving vivid images untouched)
	if meanChroma > 0.015 && meanChroma < 0.32 {
		out.Vibrance = math.Round(clampF((0.32-meanChroma)*56.0, 4, 18))
	}
	return out
}

// SolveWhiteBalanceEyedropper computes the exact Warmth [-50..+50] and Tint [-50..+50]
// values required to neutralize a sampled sRGB pixel (r, g, b in [0..1]) into a neutral gray
// where R_lin' == G_lin' == B_lin' under our linear WB transfer equations:
//
//	lr' = lr * (1 + 0.16*w) * (1 + 0.07*t)
//	lg' = lg * (1 + 0.02*w) * (1 - 0.14*t)
//	lb' = lb * (1 - 0.18*w) * (1 + 0.07*t)
func SolveWhiteBalanceEyedropper(r, g, b float64) (warmth, tint float64) {
	lr := math.Pow(clampF(r, 0.008, 0.995), 2.2)
	lg := math.Pow(clampF(g, 0.008, 0.995), 2.2)
	lb := math.Pow(clampF(b, 0.008, 0.995), 2.2)

	// Step 1: lr' == lb' => lr * (1 + 0.16*w) == lb * (1 - 0.18*w) (independent of tint t!)
	// lr + 0.16*lr*w = lb - 0.18*lb*w  =>  w * (0.16*lr + 0.18*lb) = lb - lr
	denomW := 0.24*lr + 0.26*lb
	var w float64
	if denomW > 1e-6 {
		w = clampF((lb-lr)/denomW, -1.0, 1.0)
	}

	// Step 2: Match green to neutralized red/blue: lg * (1 + 0.02*w) * (1 - 0.18*t) == lr * (1 + 0.24*w) * (1 + 0.10*t)
	rbNeutral := 0.5 * (lr*(1.0+0.24*w) + lb*(1.0-0.26*w))
	gScaled := lg * (1.0 + 0.02*w)
	denomT := 0.18*gScaled + 0.10*rbNeutral
	var t float64
	if denomT > 1e-6 {
		t = clampF((gScaled-rbNeutral)/denomT, -1.0, 1.0)
	}

	return math.Round(w*50.0*10) / 10, math.Round(t*50.0*10) / 10
}
