package cache

import (
	"image"
	"image/color"
	"math"
)

const HistBins = 128

var (
	histU8ToF64 [256]float64
	histLumaR   [256]float64
	histLumaG   [256]float64
	histLumaB   [256]float64
)

func init() {
	for i := range histU8ToF64 {
		v := float64(i) / 255.0
		histU8ToF64[i] = v
		histLumaR[i] = 0.2126 * v
		histLumaG[i] = 0.7152 * v
		histLumaB[i] = 0.0722 * v
	}
}

// Histogram holds normalized [0..1] 128-bin RGB and perceptual Luminance distributions
// plus tonal telemetry (average luminance, shadow/midtone/highlight ratios, clipping, and exact per-bin % shares).
type Histogram struct {
	R             [HistBins]float32
	G             [HistBins]float32
	B             [HistBins]float32
	Luma          [HistBins]float32
	RPct          [HistBins]float32 // Exact unsmoothed % of sampled pixels in each bin (0..100)
	GPct          [HistBins]float32
	BPct          [HistBins]float32
	LumaPct       [HistBins]float32
	Samples       int
	MeanLuma      float32 // 0..100 (%)
	ShadowsPct    float32 // 0..100 (% pixels with luma < 0.25)
	HighlightsPct float32 // 0..100 (% pixels with luma > 0.75)
	BlackClipPct  float32 // 0..100 (% pixels with luma < 0.012)
	WhiteClipPct  float32 // 0..100 (% pixels with luma > 0.988)
	Valid         bool
}

// HistogramLevelSample summarizes pixel distribution metrics at a hovered 8-bit tonal level (0..255).
type HistogramLevelSample struct {
	Level      int     // Clamped 0..255 input level
	Bin        int     // Corresponding 128-bin index (level >> 1)
	LumaPct    float32 // % of pixels in this luminance bin (0..100)
	RPct       float32 // % of pixels in this Red bin (0..100)
	GPct       float32 // % of pixels in this Green bin (0..100)
	BPct       float32 // % of pixels in this Blue bin (0..100)
	CumLumaPct float32 // Cumulative % of pixels with luminance <= bin (0..100)
}

// QueryLevel inspects the histogram at an 8-bit tonal level (0..255) for interactive hover readouts.
func (h Histogram) QueryLevel(level int) HistogramLevelSample {
	if level < 0 {
		level = 0
	} else if level > 255 {
		level = 255
	}
	bin := clampBin(level >> 1)
	if !h.Valid {
		return HistogramLevelSample{Level: level, Bin: bin}
	}
	var cum float32
	for i := 0; i <= bin; i++ {
		cum += h.LumaPct[i]
	}
	if cum > 100 {
		cum = 100
	}
	return HistogramLevelSample{
		Level:      level,
		Bin:        bin,
		LumaPct:    h.LumaPct[bin],
		RPct:       h.RPct[bin],
		GPct:       h.GPct[bin],
		BPct:       h.BPct[bin],
		CumLumaPct: cum,
	}
}

// LevelPct returns the luminance pixel percentage (0..100%) at gray level 0..255.
func (h Histogram) LevelPct(level int) float32 {
	return h.QueryLevel(level).LumaPct
}

// ComputeHistogram computes a 128-bin RGB + Rec.709 Luminance histogram from img.
func ComputeHistogram(img image.Image) Histogram {
	return ComputeTransformedHistogram(img, nil)
}

// ComputeTransformedHistogram computes a 128-bin histogram and tonal telemetry after applying an optional
// per-pixel sRGB color transfer function fn(r,g,b in [0..1]) -> (r,g,b in [0..1]).
func ComputeTransformedHistogram(img image.Image, fn func(r, g, b float64) (float64, float64, float64)) Histogram {
	return computeHistogramImpl(img, fn, nil)
}

// ComputeTransformedHistogramUV computes a 128-bin histogram and tonal telemetry after applying an optional
// spatially-varying sRGB transfer function fn(u,v,r,g,b in [0..1]) -> (r,g,b in [0..1]), where (u,v) are exact
// normalized pixel-center coordinates that never drift when transparent pixels are skipped.
func ComputeTransformedHistogramUV(img image.Image, fn func(u, v, r, g, b float64) (float64, float64, float64)) Histogram {
	return computeHistogramImpl(img, nil, fn)
}

func computeHistogramImpl(
	img image.Image,
	fn func(r, g, b float64) (float64, float64, float64),
	uvFn func(u, v, r, g, b float64) (float64, float64, float64),
) Histogram {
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
	gridCap := 96
	if fn != nil || uvFn != nil {
		// Interactive graded histograms evaluate user color pipelines at 120Hz;
		// a 64x64 grid (~3,000-4,096 samples across 128 bins) is visually identical and 4x faster.
		gridCap = 64
	}
	stepX := max(w/gridCap, 1)
	stepY := max(ht/gridCap, 1)
	invW := 1.0 / float64(w)
	invH := 1.0 / float64(ht)
	samples := 0
	sumLuma := 0.0
	shadows, highlights := 0, 0
	blackClip, whiteClip := 0, 0

	switch src := img.(type) {
	case *image.NRGBA:
		if fn == nil && uvFn == nil {
			for y := b.Min.Y; y < b.Max.Y; y += stepY {
				offRow := (y - b.Min.Y) * src.Stride
				for x := b.Min.X; x < b.Max.X; x += stepX {
					off := offRow + (x-b.Min.X)*4
					if src.Pix[off+3] < 16 {
						continue
					}
					r8, g8, b8 := src.Pix[off+0], src.Pix[off+1], src.Pix[off+2]
					rCnt[r8>>1]++
					gCnt[g8>>1]++
					bCnt[b8>>1]++
					lum := histLumaR[r8] + histLumaG[g8] + histLumaB[b8]
					lCnt[clampBin(int(lum*float64(HistBins)))]++
					sumLuma += lum
					if lum < 0.25 {
						shadows++
					} else if lum > 0.75 {
						highlights++
					}
					if lum < 0.012 {
						blackClip++
					}
					if lum > 0.988 {
						whiteClip++
					}
					samples++
				}
			}
			break
		}
		for y := b.Min.Y; y < b.Max.Y; y += stepY {
			offRow := (y - b.Min.Y) * src.Stride
			v := (float64(y-b.Min.Y) + 0.5) * invH
			for x := b.Min.X; x < b.Max.X; x += stepX {
				off := offRow + (x-b.Min.X)*4
				if src.Pix[off+3] < 16 {
					continue
				}
				rf := histU8ToF64[src.Pix[off+0]]
				gf := histU8ToF64[src.Pix[off+1]]
				bf := histU8ToF64[src.Pix[off+2]]
				if uvFn != nil {
					u := (float64(x-b.Min.X) + 0.5) * invW
					rf, gf, bf = uvFn(u, v, rf, gf, bf)
				} else {
					rf, gf, bf = fn(rf, gf, bf)
				}
				lum := accumulateHist(&rCnt, &gCnt, &bCnt, &lCnt, rf, gf, bf)
				sumLuma += lum
				if lum < 0.25 {
					shadows++
				} else if lum > 0.75 {
					highlights++
				}
				if lum < 0.012 {
					blackClip++
				}
				if lum > 0.988 {
					whiteClip++
				}
				samples++
			}
		}
	case *image.RGBA:
		if fn == nil && uvFn == nil {
			for y := b.Min.Y; y < b.Max.Y; y += stepY {
				offRow := (y - b.Min.Y) * src.Stride
				for x := b.Min.X; x < b.Max.X; x += stepX {
					off := offRow + (x-b.Min.X)*4
					a := src.Pix[off+3]
					if a < 16 {
						continue
					}
					var lum float64
					if a == 255 {
						r8, g8, b8 := src.Pix[off+0], src.Pix[off+1], src.Pix[off+2]
						rCnt[r8>>1]++
						gCnt[g8>>1]++
						bCnt[b8>>1]++
						lum = histLumaR[r8] + histLumaG[g8] + histLumaB[b8]
						lCnt[clampBin(int(lum*float64(HistBins)))]++
					} else {
						invA := 1.0 / float64(a)
						lum = accumulateHist(&rCnt, &gCnt, &bCnt, &lCnt, float64(src.Pix[off+0])*invA, float64(src.Pix[off+1])*invA, float64(src.Pix[off+2])*invA)
					}
					sumLuma += lum
					if lum < 0.25 {
						shadows++
					} else if lum > 0.75 {
						highlights++
					}
					if lum < 0.012 {
						blackClip++
					}
					if lum > 0.988 {
						whiteClip++
					}
					samples++
				}
			}
			break
		}
		for y := b.Min.Y; y < b.Max.Y; y += stepY {
			offRow := (y - b.Min.Y) * src.Stride
			v := (float64(y-b.Min.Y) + 0.5) * invH
			for x := b.Min.X; x < b.Max.X; x += stepX {
				off := offRow + (x-b.Min.X)*4
				a := src.Pix[off+3]
				if a < 16 {
					continue
				}
				var rf, gf, bf float64
				if a == 255 {
					rf = histU8ToF64[src.Pix[off+0]]
					gf = histU8ToF64[src.Pix[off+1]]
					bf = histU8ToF64[src.Pix[off+2]]
				} else {
					invA := 1.0 / float64(a)
					rf = float64(src.Pix[off+0]) * invA
					gf = float64(src.Pix[off+1]) * invA
					bf = float64(src.Pix[off+2]) * invA
				}
				if uvFn != nil {
					u := (float64(x-b.Min.X) + 0.5) * invW
					rf, gf, bf = uvFn(u, v, rf, gf, bf)
				} else {
					rf, gf, bf = fn(rf, gf, bf)
				}
				lum := accumulateHist(&rCnt, &gCnt, &bCnt, &lCnt, rf, gf, bf)
				sumLuma += lum
				if lum < 0.25 {
					shadows++
				} else if lum > 0.75 {
					highlights++
				}
				if lum < 0.012 {
					blackClip++
				}
				if lum > 0.988 {
					whiteClip++
				}
				samples++
			}
		}
	default:
		for y := b.Min.Y; y < b.Max.Y; y += stepY {
			v := (float64(y-b.Min.Y) + 0.5) * invH
			for x := b.Min.X; x < b.Max.X; x += stepX {
				c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
				if c.A < 16 {
					continue
				}
				rf := histU8ToF64[c.R]
				gf := histU8ToF64[c.G]
				bf := histU8ToF64[c.B]
				if uvFn != nil {
					u := (float64(x-b.Min.X) + 0.5) * invW
					rf, gf, bf = uvFn(u, v, rf, gf, bf)
				} else if fn != nil {
					rf, gf, bf = fn(rf, gf, bf)
				}
				lum := accumulateHist(&rCnt, &gCnt, &bCnt, &lCnt, rf, gf, bf)
				sumLuma += lum
				if lum < 0.25 {
					shadows++
				} else if lum > 0.75 {
					highlights++
				}
				if lum < 0.012 {
					blackClip++
				}
				if lum > 0.988 {
					whiteClip++
				}
				samples++
			}
		}
	}

	if samples == 0 {
		return h
	}

	invN := 100.0 / float64(samples)
	h.Samples = samples
	h.MeanLuma = float32(sumLuma * invN)
	h.ShadowsPct = float32(float64(shadows) * invN)
	h.HighlightsPct = float32(float64(highlights) * invN)
	h.BlackClipPct = float32(float64(blackClip) * invN)
	h.WhiteClipPct = float32(float64(whiteClip) * invN)
	for i := 0; i < HistBins; i++ {
		h.RPct[i] = float32(rCnt[i] * invN)
		h.GPct[i] = float32(gCnt[i] * invN)
		h.BPct[i] = float32(bCnt[i] * invN)
		h.LumaPct[i] = float32(lCnt[i] * invN)
	}

	// Light 3-tap smoothing + gentle gamma compression preserves crisp discrete histogram column peaks
	// while keeping midtone and highlight distributions legible even with extreme spikes.
	smoothAndNormalize(&rCnt, &h.R)
	smoothAndNormalize(&gCnt, &h.G)
	smoothAndNormalize(&bCnt, &h.B)
	smoothAndNormalize(&lCnt, &h.Luma)
	h.Valid = true
	return h
}

const (
	DefaultParadeCols = 64
	DefaultParadeBins = 64
)

// RGBParade holds optional normalized [0..1] horizontal-column waveform distributions for R, G, and B channels.
// Each slice has length Cols*Bins indexed as [col*Bins + bin], where col is left-to-right image X
// and bin is dark (0) to bright (Bins-1).
type RGBParade struct {
	Cols  int
	Bins  int
	R     []float32
	G     []float32
	B     []float32
	Valid bool
}

// At returns the normalized [0..1] RGB parade intensity at horizontal column col and brightness bin.
func (p RGBParade) At(col, bin int) (r, g, b float32) {
	if !p.Valid || col < 0 || col >= p.Cols || bin < 0 || bin >= p.Bins {
		return 0, 0, 0
	}
	idx := col*p.Bins + bin
	return p.R[idx], p.G[idx], p.B[idx]
}

// ComputeRGBParade computes an opt-in RGB Parade scope from img without affecting ComputeHistogram overhead.
func ComputeRGBParade(img image.Image, cols, bins int) RGBParade {
	return ComputeTransformedRGBParade(img, cols, bins, nil)
}

// ComputeTransformedRGBParade computes an opt-in RGB Parade scope after applying an optional sRGB transfer fn.
func ComputeTransformedRGBParade(img image.Image, cols, bins int, fn func(r, g, b float64) (float64, float64, float64)) RGBParade {
	var p RGBParade
	if img == nil {
		return p
	}
	b := img.Bounds()
	w, ht := b.Dx(), b.Dy()
	if w <= 0 || ht <= 0 {
		return p
	}
	if cols <= 0 {
		cols = DefaultParadeCols
	} else if cols > 256 {
		cols = 256
	}
	if bins <= 0 {
		bins = DefaultParadeBins
	} else if bins > 128 {
		bins = 128
	}

	nCells := cols * bins
	rRaw := make([]float64, nCells)
	gRaw := make([]float64, nCells)
	bRaw := make([]float64, nCells)
	stepX := max(w/(cols*2), 1)
	stepY := max(ht/96, 1)
	samples := 0

	clampParadeBin := func(v float64) int {
		bi := int(v * float64(bins))
		if bi < 0 {
			return 0
		}
		if bi >= bins {
			return bins - 1
		}
		return bi
	}

	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if c.A < 16 {
				continue
			}
			rf, gf, bf := histU8ToF64[c.R], histU8ToF64[c.G], histU8ToF64[c.B]
			if fn != nil {
				rf, gf, bf = fn(rf, gf, bf)
			}
			col := ((x - b.Min.X) * cols) / w
			if col >= cols {
				col = cols - 1
			}
			base := col * bins
			rRaw[base+clampParadeBin(rf)]++
			gRaw[base+clampParadeBin(gf)]++
			bRaw[base+clampParadeBin(bf)]++
			samples++
		}
	}
	if samples == 0 {
		return p
	}

	p.Cols = cols
	p.Bins = bins
	p.R = make([]float32, nCells)
	p.G = make([]float32, nCells)
	p.B = make([]float32, nCells)
	normalizeParadeChannel(rRaw, p.R, cols, bins)
	normalizeParadeChannel(gRaw, p.G, cols, bins)
	normalizeParadeChannel(bRaw, p.B, cols, bins)
	p.Valid = true
	return p
}

func normalizeParadeChannel(raw []float64, out []float32, cols, bins int) {
	peak := 0.0
	for _, v := range raw {
		if v > peak {
			peak = v
		}
	}
	if peak <= 1e-9 {
		return
	}
	invPeak := 1.0 / math.Pow(peak, 0.55)
	for i, v := range raw {
		if v > 0 {
			val := math.Pow(v, 0.55) * invPeak
			if val > 1 {
				val = 1
			}
			out[i] = float32(val)
		}
	}
}

func accumulateHist(rCnt, gCnt, bCnt, lCnt *[HistBins]float64, r, g, b float64) float64 {
	ri := clampBin(int(r * float64(HistBins)))
	gi := clampBin(int(g * float64(HistBins)))
	bi := clampBin(int(b * float64(HistBins)))
	lum := 0.2126*r + 0.7152*g + 0.0722*b
	if lum < 0 {
		lum = 0
	} else if lum > 1 {
		lum = 1
	}
	li := clampBin(int(lum * float64(HistBins)))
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
