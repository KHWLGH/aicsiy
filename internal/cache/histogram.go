package cache

import (
	"image"
	"image/color"
	"math"
)

const HistBins = 128

// Histogram holds normalized [0..1] 128-bin RGB and perceptual Luminance distributions
// plus tonal telemetry (average luminance, shadow/midtone/highlight ratios, and clipping).
type Histogram struct {
	R             [HistBins]float32
	G             [HistBins]float32
	B             [HistBins]float32
	Luma          [HistBins]float32
	MeanLuma      float32 // 0..100 (%)
	ShadowsPct    float32 // 0..100 (% pixels with luma < 0.25)
	MidtonesPct   float32 // 0..100 (% pixels with luma 0.25..0.75)
	HighlightsPct float32 // 0..100 (% pixels with luma > 0.75)
	BlackClipPct  float32 // 0..100 (% pixels with luma < 0.012)
	WhiteClipPct  float32 // 0..100 (% pixels with luma > 0.988)
	Valid         bool
}

// ComputeHistogram computes a 128-bin RGB + Rec.709 Luminance histogram from img.
func ComputeHistogram(img image.Image) Histogram {
	return ComputeTransformedHistogram(img, nil)
}

// ComputeTransformedHistogram computes a 128-bin histogram and tonal telemetry after applying an optional
// per-pixel sRGB color transfer function fn(r,g,b in [0..1]) -> (r,g,b in [0..1]).
func ComputeTransformedHistogram(img image.Image, fn func(r, g, b float64) (float64, float64, float64)) Histogram {
	var h Histogram
	if img == nil {
		return h
	}
	b := img.Bounds()
	w, ht := b.Dx(), b.Dy()
	if w <= 0 || ht <= 0 {
		return h
	}

	var rCnt, gCnt, bCnt, lCnt [HistBins]float64
	stepX := max(w/96, 1)
	stepY := max(ht/96, 1)
	samples := 0
	sumLuma := 0.0
	shadows, midtones, highlights := 0, 0, 0
	blackClip, whiteClip := 0, 0

	record := func(rf, gf, bf float64) {
		lum := accumulateHist(&rCnt, &gCnt, &bCnt, &lCnt, rf, gf, bf)
		sumLuma += lum
		switch {
		case lum < 0.25:
			shadows++
		case lum > 0.75:
			highlights++
		default:
			midtones++
		}
		if lum < 0.012 {
			blackClip++
		}
		if lum > 0.988 {
			whiteClip++
		}
		samples++
	}

	if nrgba, ok := img.(*image.NRGBA); ok {
		for y := b.Min.Y; y < b.Max.Y; y += stepY {
			offRow := (y - b.Min.Y) * nrgba.Stride
			for x := b.Min.X; x < b.Max.X; x += stepX {
				off := offRow + (x-b.Min.X)*4
				a := nrgba.Pix[off+3]
				if a < 16 {
					continue
				}
				rf := float64(nrgba.Pix[off+0]) / 255.0
				gf := float64(nrgba.Pix[off+1]) / 255.0
				bf := float64(nrgba.Pix[off+2]) / 255.0
				if fn != nil {
					rf, gf, bf = fn(rf, gf, bf)
				}
				record(rf, gf, bf)
			}
		}
	} else {
		for y := b.Min.Y; y < b.Max.Y; y += stepY {
			for x := b.Min.X; x < b.Max.X; x += stepX {
				c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
				if c.A < 16 {
					continue
				}
				rf := float64(c.R) / 255.0
				gf := float64(c.G) / 255.0
				bf := float64(c.B) / 255.0
				if fn != nil {
					rf, gf, bf = fn(rf, gf, bf)
				}
				record(rf, gf, bf)
			}
		}
	}

	if samples == 0 {
		return h
	}

	invN := 100.0 / float64(samples)
	h.MeanLuma = float32(sumLuma * invN)
	h.ShadowsPct = float32(float64(shadows) * invN)
	h.MidtonesPct = float32(float64(midtones) * invN)
	h.HighlightsPct = float32(float64(highlights) * invN)
	h.BlackClipPct = float32(float64(blackClip) * invN)
	h.WhiteClipPct = float32(float64(whiteClip) * invN)

	// Light 3-tap smoothing + gentle gamma compression preserves crisp discrete histogram column peaks
	// while keeping midtone and highlight distributions legible even with extreme spikes.
	smoothAndNormalize(&rCnt, &h.R)
	smoothAndNormalize(&gCnt, &h.G)
	smoothAndNormalize(&bCnt, &h.B)
	smoothAndNormalize(&lCnt, &h.Luma)
	h.Valid = true
	return h
}

func accumulateHist(rCnt, gCnt, bCnt, lCnt *[HistBins]float64, r, g, b float64) float64 {
	ri := clampBin(int(r * float64(HistBins-1)))
	gi := clampBin(int(g * float64(HistBins-1)))
	bi := clampBin(int(b * float64(HistBins-1)))
	lum := 0.2126*r + 0.7152*g + 0.0722*b
	if lum < 0 {
		lum = 0
	} else if lum > 1 {
		lum = 1
	}
	li := clampBin(int(lum * float64(HistBins-1)))
	rCnt[ri]++
	gCnt[gi]++
	bCnt[bi]++
	lCnt[li]++
	return lum
}

func smoothAndNormalize(raw *[HistBins]float64, out *[HistBins]float32) {
	var sm [HistBins]float64
	peak := 0.0
	for i := 0; i < HistBins; i++ {
		prev := raw[max(i-1, 0)]
		cur := raw[i]
		next := raw[min(i+1, HistBins-1)]
		val := math.Pow(0.14*prev+0.72*cur+0.14*next, 0.58)
		sm[i] = val
		if val > peak {
			peak = val
		}
	}
	if peak <= 1e-9 {
		return
	}
	for i := 0; i < HistBins; i++ {
		out[i] = float32(sm[i] / peak)
	}
}

func clampBin(i int) int {
	if i < 0 {
		return 0
	}
	if i >= HistBins {
		return HistBins - 1
	}
	return i
}
