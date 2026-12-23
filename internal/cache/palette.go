package cache

import (
	"image"
	"image/color"
	"math"
	"sort"
	"sync"
)

// Swatch represents one extracted dominant color in sRGB and Oklab coordinates.
type Swatch struct {
	R, G, B uint8
	Hex     string
	L       float64 // Oklab lightness [0..1]
	Weight  float64 // Fraction of sampled pixels [0..1]
}

type oklab struct {
	l, a, b float32
}

type paletteScratch struct {
	samples     []oklab
	minDist     []float32
	chromaBoost []float32
	prevAssign  []uint8
}

var paletteScratchPool sync.Pool

func getPaletteScratch(capHint int) *paletteScratch {
	if v := paletteScratchPool.Get(); v != nil {
		sc := v.(*paletteScratch)
		sc.samples = sc.samples[:0]
		if cap(sc.minDist) < capHint {
			sc.minDist = make([]float32, capHint)
		} else {
			sc.minDist = sc.minDist[:capHint]
		}
		if cap(sc.chromaBoost) < capHint {
			sc.chromaBoost = make([]float32, capHint)
		} else {
			sc.chromaBoost = sc.chromaBoost[:capHint]
		}
		if cap(sc.prevAssign) < capHint {
			sc.prevAssign = make([]uint8, capHint)
		} else {
			sc.prevAssign = sc.prevAssign[:capHint]
		}
		return sc
	}
	return &paletteScratch{
		samples:     make([]oklab, 0, capHint),
		minDist:     make([]float32, capHint),
		chromaBoost: make([]float32, capHint),
		prevAssign:  make([]uint8, capHint),
	}
}

func putPaletteScratch(sc *paletteScratch) {
	if sc != nil && cap(sc.samples) <= 8192 {
		paletteScratchPool.Put(sc)
	}
}

// ExtractPalette computes k perceptually distinct dominant swatches (typically 5)
// using deterministic Oklab K-Means++ clustering, sorted from dark to bright.
func ExtractPalette(img image.Image, k int) []Swatch {
	if img == nil || k <= 0 {
		return nil
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}

	// Sample up to ~4096 pixels evenly across the thumbnail (zero-boxing direct slice fast paths).
	stepX := max(w/64, 1)
	stepY := max(h/64, 1)
	est := (1 + (w-1)/stepX) * (1 + (h-1)/stepY)
	sc := getPaletteScratch(est)
	defer putPaletteScratch(sc)
	samples := sc.samples
	switch m := img.(type) {
	case *image.NRGBA:
		for y := bounds.Min.Y; y < bounds.Max.Y; y += stepY {
			row := m.Pix[(y-m.Rect.Min.Y)*m.Stride:]
			for x := bounds.Min.X; x < bounds.Max.X; x += stepX {
				off := (x - m.Rect.Min.X) * 4
				if row[off+3] < 32 {
					continue
				}
				samples = append(samples, srgbToOklab(row[off+0], row[off+1], row[off+2]))
			}
		}
	case *image.RGBA:
		for y := bounds.Min.Y; y < bounds.Max.Y; y += stepY {
			row := m.Pix[(y-m.Rect.Min.Y)*m.Stride:]
			for x := bounds.Min.X; x < bounds.Max.X; x += stepX {
				off := (x - m.Rect.Min.X) * 4
				a := row[off+3]
				if a < 32 {
					continue
				}
				if a == 255 {
					samples = append(samples, srgbToOklab(row[off+0], row[off+1], row[off+2]))
				} else {
					a32 := uint32(a)
					r := uint8(min((uint32(row[off+0])*255+a32/2)/a32, 255))
					g := uint8(min((uint32(row[off+1])*255+a32/2)/a32, 255))
					b := uint8(min((uint32(row[off+2])*255+a32/2)/a32, 255))
					samples = append(samples, srgbToOklab(r, g, b))
				}
			}
		}
	default:
		for y := bounds.Min.Y; y < bounds.Max.Y; y += stepY {
			for x := bounds.Min.X; x < bounds.Max.X; x += stepX {
				c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
				if c.A < 32 {
					continue
				}
				samples = append(samples, srgbToOklab(c.R, c.G, c.B))
			}
		}
	}
	sc.samples = samples
	if len(samples) == 0 {
		return nil
	}

	// Deduplicate / cap k to available samples
	if len(samples) < k {
		k = len(samples)
	}

	// Deterministic K-Means++ initialization:
	// Pick first centroid as the darkest/most common anchor, then iteratively pick the
	// farthest point in perceptual Oklab distance (with a small chroma boost so luminous
	// accents like moonlight or highlights earn their own swatch).
	var centBuf [16]oklab
	var centroids []oklab
	if k <= len(centBuf) {
		centroids = centBuf[:0]
	} else {
		centroids = make([]oklab, 0, k)
	}
	firstIdx := 0
	minL := float32(math.MaxFloat32)
	for i, s := range samples {
		if s.l < minL {
			minL = s.l
			firstIdx = i
		}
	}
	centroids = append(centroids, samples[firstIdx])

	minDist := sc.minDist[:len(samples)]
	chromaBoost := sc.chromaBoost[:len(samples)]
	for i, s := range samples {
		minDist[i] = math.MaxFloat32
		chromaBoost[i] = 1.0 + 1.8*float32(math.Sqrt(float64(s.a*s.a+s.b*s.b)))
	}

	for len(centroids) < k {
		last := centroids[len(centroids)-1]
		bestIdx := -1
		bestScore := float32(-1.0)
		for i, s := range samples {
			d := dist2Oklab(s, last)
			if d < minDist[i] {
				minDist[i] = d
			}
			score := minDist[i] * chromaBoost[i]
			if score > bestScore {
				bestScore = score
				bestIdx = i
			}
		}
		if bestIdx < 0 || bestScore <= 1e-9 {
			break
		}
		centroids = append(centroids, samples[bestIdx])
	}

	actualK := len(centroids)
	var countsBuf [16]int
	var sumsBuf [16]oklab
	var counts []int
	var sums []oklab
	if actualK <= len(countsBuf) {
		counts = countsBuf[:actualK]
		sums = sumsBuf[:actualK]
	} else {
		counts = make([]int, actualK)
		sums = make([]oklab, actualK)
	}
	var prevAssign []uint8
	var prevAssignWide []int
	if actualK <= 255 {
		prevAssign = sc.prevAssign[:len(samples)]
		clear(prevAssign)
	} else {
		prevAssignWide = make([]int, len(samples))
	}

	// Run up to 12 iterations of Lloyd's K-Means in Oklab space.
	if actualK == 5 {
		_ = prevAssign[len(samples)-1]
		c0l, c0a, c0b := centroids[0].l, centroids[0].a, centroids[0].b
		c1l, c1a, c1b := centroids[1].l, centroids[1].a, centroids[1].b
		c2l, c2a, c2b := centroids[2].l, centroids[2].a, centroids[2].b
		c3l, c3a, c3b := centroids[3].l, centroids[3].a, centroids[3].b
		c4l, c4a, c4b := centroids[4].l, centroids[4].a, centroids[4].b
		for iter := 0; iter < 12; iter++ {
			var cnt [5]int
			var sum [5]oklab
			changed := iter == 0
			for i, s := range samples {
				dl := s.l - c0l
				da := s.a - c0a
				db := s.b - c0b
				bestD := dl*dl + da*da + db*db
				bestJ := uint8(0)

				dl = s.l - c1l
				da = s.a - c1a
				db = s.b - c1b
				if d := dl*dl + da*da + db*db; d < bestD {
					bestD = d
					bestJ = 1
				}
				dl = s.l - c2l
				da = s.a - c2a
				db = s.b - c2b
				if d := dl*dl + da*da + db*db; d < bestD {
					bestD = d
					bestJ = 2
				}
				dl = s.l - c3l
				da = s.a - c3a
				db = s.b - c3b
				if d := dl*dl + da*da + db*db; d < bestD {
					bestD = d
					bestJ = 3
				}
				dl = s.l - c4l
				da = s.a - c4a
				db = s.b - c4b
				if d := dl*dl + da*da + db*db; d < bestD {
					bestJ = 4
				}

				if prevAssign[i] != bestJ {
					prevAssign[i] = bestJ
					changed = true
				}
				cnt[bestJ]++
				sum[bestJ].l += s.l
				sum[bestJ].a += s.a
				sum[bestJ].b += s.b
			}
			for j := range 5 {
				counts[j] = cnt[j]
			}
			if !changed {
				break
			}
			if cnt[0] > 0 {
				inv := float32(1.0) / float32(cnt[0])
				c0l, c0a, c0b = sum[0].l*inv, sum[0].a*inv, sum[0].b*inv
			}
			if cnt[1] > 0 {
				inv := float32(1.0) / float32(cnt[1])
				c1l, c1a, c1b = sum[1].l*inv, sum[1].a*inv, sum[1].b*inv
			}
			if cnt[2] > 0 {
				inv := float32(1.0) / float32(cnt[2])
				c2l, c2a, c2b = sum[2].l*inv, sum[2].a*inv, sum[2].b*inv
			}
			if cnt[3] > 0 {
				inv := float32(1.0) / float32(cnt[3])
				c3l, c3a, c3b = sum[3].l*inv, sum[3].a*inv, sum[3].b*inv
			}
			if cnt[4] > 0 {
				inv := float32(1.0) / float32(cnt[4])
				c4l, c4a, c4b = sum[4].l*inv, sum[4].a*inv, sum[4].b*inv
			}
		}
		centroids[0] = oklab{l: c0l, a: c0a, b: c0b}
		centroids[1] = oklab{l: c1l, a: c1a, b: c1b}
		centroids[2] = oklab{l: c2l, a: c2a, b: c2b}
		centroids[3] = oklab{l: c3l, a: c3a, b: c3b}
		centroids[4] = oklab{l: c4l, a: c4a, b: c4b}
	} else {
		for iter := 0; iter < 12; iter++ {
			for j := 0; j < actualK; j++ {
				counts[j] = 0
				sums[j] = oklab{}
			}
			changed := iter == 0
			for i, s := range samples {
				bestJ := 0
				bestD := dist2Oklab(s, centroids[0])
				for j := 1; j < actualK; j++ {
					if d := dist2Oklab(s, centroids[j]); d < bestD {
						bestD = d
						bestJ = j
					}
				}
				if prevAssign != nil {
					bj := uint8(bestJ)
					if prevAssign[i] != bj {
						prevAssign[i] = bj
						changed = true
					}
				} else if prevAssignWide[i] != bestJ {
					prevAssignWide[i] = bestJ
					changed = true
				}
				counts[bestJ]++
				sums[bestJ].l += s.l
				sums[bestJ].a += s.a
				sums[bestJ].b += s.b
			}
			if !changed {
				break
			}
			for j := 0; j < actualK; j++ {
				if counts[j] > 0 {
					inv := float32(1.0) / float32(counts[j])
					centroids[j] = oklab{
						l: sums[j].l * inv,
						a: sums[j].a * inv,
						b: sums[j].b * inv,
					}
				}
			}
		}
	}

	total := float64(len(samples))
	swatches := make([]Swatch, 0, actualK)
	var seenBuf [16]uint32
	seenCount := 0
	var seenRGB map[uint32]bool
	if actualK > len(seenBuf) {
		seenRGB = make(map[uint32]bool, actualK)
	}
	for j := 0; j < actualK; j++ {
		if counts[j] == 0 {
			continue
		}
		r, g, b := oklabToSRGB(centroids[j])
		rgbKey := uint32(r)<<16 | uint32(g)<<8 | uint32(b)
		if seenRGB != nil {
			if seenRGB[rgbKey] {
				continue
			}
			seenRGB[rgbKey] = true
		} else {
			dup := false
			for i := range seenCount {
				if seenBuf[i] == rgbKey {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			seenBuf[seenCount] = rgbKey
			seenCount++
		}
		swatches = append(swatches, Swatch{
			R:      r,
			G:      g,
			B:      b,
			Hex:    formatHexRGB(r, g, b),
			L:      float64(centroids[j].l),
			Weight: float64(counts[j]) / total,
		})
	}

	// Sort from darkest to lightest so swatches create a refined visual gradient like Fig. 1.
	sort.Slice(swatches, func(i, j int) bool {
		li := math.Round(swatches[i].L * 500)
		lj := math.Round(swatches[j].L * 500)
		if li != lj {
			return li < lj
		}
		return swatches[i].Weight > swatches[j].Weight
	})
	return swatches
}

func formatHexRGB(r, g, b uint8) string {
	const digits = "0123456789ABCDEF"
	buf := [7]byte{'#', digits[r>>4], digits[r&0xF], digits[g>>4], digits[g&0xF], digits[b>>4], digits[b&0xF]}
	return string(buf[:])
}

func dist2Oklab(x, y oklab) float32 {
	dl := x.l - y.l
	da := x.a - y.a
	db := x.b - y.b
	return dl*dl + da*da + db*db
}

var (
	srgbToLinearLUT = func() [256]float32 {
		var t [256]float32
		for i := 0; i < 256; i++ {
			v := float64(i) / 255.0
			if v <= 0.04045 {
				t[i] = float32(v / 12.92)
			} else {
				t[i] = float32(math.Pow((v+0.055)/1.055, 2.4))
			}
		}
		return t
	}()
	cbrtFineLUT = func() [1025]float32 {
		var t [1025]float32
		for i := range t {
			t[i] = float32(math.Cbrt(1.0/256.0 + (float64(i)/1024.0)*(15.0/256.0)))
		}
		return t
	}()
	cbrtCoarseLUT = func() [1025]float32 {
		var t [1025]float32
		for i := range t {
			t[i] = float32(math.Cbrt(1.0/16.0 + (float64(i)/1024.0)*(15.0/16.0)))
		}
		return t
	}()
)

func fastCbrtF32(v float32) float32 {
	if v == 0 {
		return 0
	}
	if v < 1.0/256.0 {
		return float32(math.Cbrt(float64(v)))
	}
	if v >= 1.0 {
		return 1.0
	}
	if v < 1.0/16.0 {
		fx := (v - 1.0/256.0) * (1024.0 / (15.0 / 256.0))
		i := int(fx)
		if i < 0 {
			i = 0
		}
		if i >= 1024 {
			return cbrtFineLUT[1024]
		}
		f := fx - float32(i)
		return cbrtFineLUT[i] + (cbrtFineLUT[i+1]-cbrtFineLUT[i])*f
	}
	fx := (v - 1.0/16.0) * (1024.0 / (15.0 / 16.0))
	i := int(fx)
	if i < 0 {
		i = 0
	}
	if i >= 1024 {
		return cbrtCoarseLUT[1024]
	}
	f := fx - float32(i)
	return cbrtCoarseLUT[i] + (cbrtCoarseLUT[i+1]-cbrtCoarseLUT[i])*f
}

func srgbToLinear(u uint8) float32 {
	return srgbToLinearLUT[u]
}

func linearToSRGB(v float32) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 255
	}
	var s float64
	if v <= 0.0031308 {
		s = 12.92 * float64(v)
	} else {
		s = 1.055*math.Pow(float64(v), 1.0/2.4) - 0.055
	}
	return uint8(math.Round(clamp01(s) * 255.0))
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// Bjorn Ottosson's canonical sRGB -> Oklab transform.
func srgbToOklab(r8, g8, b8 uint8) oklab {
	r := srgbToLinear(r8)
	g := srgbToLinear(g8)
	b := srgbToLinear(b8)

	l := 0.4122214708*r + 0.5363325363*g + 0.0514459929*b
	m := 0.2119034982*r + 0.6806995451*g + 0.1073969566*b
	s := 0.0883024619*r + 0.2817188376*g + 0.6299787005*b

	l_ := fastCbrtF32(l)
	m_ := fastCbrtF32(m)
	s_ := fastCbrtF32(s)

	return oklab{
		l: 0.2104542553*l_ + 0.7936177850*m_ - 0.0040720468*s_,
		a: 1.9779984951*l_ - 2.4285922050*m_ + 0.4505937099*s_,
		b: 0.0259040371*l_ + 0.7827717662*m_ - 0.8086757660*s_,
	}
}

func oklabToSRGB(c oklab) (uint8, uint8, uint8) {
	l_ := c.l + 0.3963377774*c.a + 0.2158037573*c.b
	m_ := c.l - 0.1055613458*c.a - 0.0638541728*c.b
	s_ := c.l - 0.0894841775*c.a - 1.2914855480*c.b

	l := l_ * l_ * l_
	m := m_ * m_ * m_
	s := s_ * s_ * s_

	r := +4.0767416621*l - 3.3077115913*m + 0.2309699292*s
	g := -1.2684380046*l + 2.6097574011*m - 0.3413193965*s
	b := -0.0041960863*l - 0.7034186147*m + 1.7076147010*s

	return linearToSRGB(r), linearToSRGB(g), linearToSRGB(b)
}
