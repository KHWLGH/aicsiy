package editor

import (
	"image"
	"math"
	"sort"
)

// AddOrSelectKnot inserts a new control knot at (x, y) into cc (maintaining sorted X order),
// or updates an existing knot if one already sits within ΔX <= 0.035. Returns the active knot index.
func (cc *CurveChannel) AddOrSelectKnot(x, y float64) int {
	knots := cc.NormalizedKnots()
	xf := float32(clamp01(x))
	yf := float32(clamp01(y))

	for i := range knots {
		if math.Abs(float64(knots[i].X-xf)) <= 0.035 {
			return cc.UpdateKnot(i, x, y)
		}
	}
	if len(knots) >= MaxCurveKnots {
		// Pick nearest interior knot
		best := 1
		bestDist := math.MaxFloat64
		for i := 1; i < len(knots)-1; i++ {
			d := math.Abs(float64(knots[i].X - xf))
			if d < bestDist {
				bestDist = d
				best = i
			}
		}
		knots[best] = CurveKnot{X: xf, Y: yf}
		return cc.setSortedWithTarget(knots, xf)
	}
	knots = append(knots, CurveKnot{X: xf, Y: yf})
	return cc.setSortedWithTarget(knots, xf)
}

// UpdateKnot moves knot idx to (x, y), clamping interior knots cleanly between neighbors so curves remain single-valued functions.
func (cc *CurveChannel) UpdateKnot(idx int, x, y float64) int {
	knots := cc.NormalizedKnots()
	if idx < 0 || idx >= len(knots) {
		return -1
	}
	yf := float32(clamp01(y))
	if idx == 0 {
		hi := float64(knots[1].X) - 0.02
		if hi < 0 {
			hi = 0
		}
		xf := float32(clampF(x, 0, hi))
		knots[0] = CurveKnot{X: xf, Y: yf}
		cc.setSorted(knots)
		return 0
	}
	if idx == len(knots)-1 {
		lo := float64(knots[idx-1].X) + 0.02
		if lo > 1 {
			lo = 1
		}
		xf := float32(clampF(x, lo, 1))
		knots[idx] = CurveKnot{X: xf, Y: yf}
		cc.setSorted(knots)
		return idx
	}
	lo := float64(knots[idx-1].X) + 0.02
	hi := float64(knots[idx+1].X) - 0.02
	if lo > hi {
		mid := 0.5 * (lo + hi)
		lo, hi = mid, mid
	}
	xf := float32(clampF(x, lo, hi))
	knots[idx] = CurveKnot{X: xf, Y: yf}
	cc.setSorted(knots)
	return idx
}

// RemoveKnot removes an interior knot (endpoints 0 and len-1 reset their Y to 0 / 1 instead of removing).
func (cc *CurveChannel) RemoveKnot(idx int) bool {
	knots := cc.NormalizedKnots()
	if idx < 0 || idx >= len(knots) {
		return false
	}
	if idx == 0 {
		knots[0] = CurveKnot{X: 0, Y: 0}
		cc.setSorted(knots)
		return true
	}
	if idx == len(knots)-1 {
		knots[idx] = CurveKnot{X: 1, Y: 1}
		cc.setSorted(knots)
		return true
	}
	knots = append(knots[:idx], knots[idx+1:]...)
	cc.setSorted(knots)
	return true
}

func (cc *CurveChannel) setSorted(knots []CurveKnot) {
	_ = cc.setSortedWithTarget(knots, -1)
}

func (cc *CurveChannel) setSortedWithTarget(knots []CurveKnot, targetX float32) int {
	for i := range knots {
		knots[i].X = float32(clamp01(float64(knots[i].X)))
		knots[i].Y = float32(clamp01(float64(knots[i].Y)))
	}
	sort.SliceStable(knots, func(i, j int) bool {
		return knots[i].X < knots[j].X
	})
	if len(knots) > MaxCurveKnots {
		knots = knots[:MaxCurveKnots]
	}

	var next CurveChannel
	next.Len = uint8(len(knots))
	found := 0
	bestD := float32(999)
	for i, k := range knots {
		next.Knots[i] = k
		if targetX >= 0 {
			if d := float32(math.Abs(float64(k.X - targetX))); d < bestD {
				bestD = d
				found = i
			}
		}
	}
	if next.IsIdentity() && next.Len == 2 {
		*cc = CurveChannel{}
		return found
	}
	*cc = next
	return found
}

// EvalCurveChannel evaluates cc at x in [0..1] using Fritsch-Carlson monotone cubic Hermite interpolation.
func EvalCurveChannel(cc CurveChannel, x float64) float64 {
	x = clamp01(x)
	if cc.IsIdentity() {
		return x
	}
	knots := cc.NormalizedKnots()
	n := len(knots)
	if n < 2 {
		return x
	}
	if x <= float64(knots[0].X) {
		return clamp01(float64(knots[0].Y))
	}
	if x >= float64(knots[n-1].X) {
		return clamp01(float64(knots[n-1].Y))
	}

	var xs, ys [MaxCurveKnots]float64
	for i := 0; i < n; i++ {
		xs[i] = float64(knots[i].X)
		ys[i] = float64(knots[i].Y)
	}

	// Secant slopes
	var d, h [MaxCurveKnots]float64
	for i := 0; i < n-1; i++ {
		hi := xs[i+1] - xs[i]
		if hi < 1e-5 {
			hi = 1e-5
		}
		h[i] = hi
		d[i] = (ys[i+1] - ys[i]) / hi
	}

	// Tangents m[i] with Fritsch-Carlson monotonicity preservation
	var m [MaxCurveKnots]float64
	m[0] = d[0]
	m[n-1] = d[n-2]
	for i := 1; i < n-1; i++ {
		if d[i-1]*d[i] <= 0 {
			m[i] = 0
		} else {
			w1 := 2*h[i] + h[i-1]
			w2 := h[i] + 2*h[i-1]
			m[i] = (w1 + w2) / (w1/d[i-1] + w2/d[i])
		}
	}
	for i := 0; i < n-1; i++ {
		if math.Abs(d[i]) < 1e-8 {
			m[i] = 0
			m[i+1] = 0
			continue
		}
		a := m[i] / d[i]
		b := m[i+1] / d[i]
		if s := a*a + b*b; s > 9.0 {
			tau := 3.0 / math.Sqrt(s)
			m[i] = tau * a * d[i]
			m[i+1] = tau * b * d[i]
		}
	}

	seg := 0
	for i := 0; i < n-2; i++ {
		if x >= xs[i+1] {
			seg = i + 1
		} else {
			break
		}
	}
	t := clamp01((x - xs[seg]) / h[seg])
	t2 := t * t
	t3 := t2 * t
	h00 := 2*t3 - 3*t2 + 1
	h10 := t3 - 2*t2 + t
	h01 := -2*t3 + 3*t2
	h11 := t3 - t2
	val := h00*ys[seg] + h10*h[seg]*m[seg] + h01*ys[seg+1] + h11*h[seg]*m[seg+1]
	return clamp01(val)
}

// CurveLUT256 holds pre-baked 256-entry RGB lookup values in [0..1] quantized identically to our 256x1 GPU texture.
type CurveLUT256 struct {
	Active bool
	Table  [256][3]float64
}

// BuildCurveLUT256 synthesizes the combined Master -> per-channel R/G/B 256-step lookup table.
func BuildCurveLUT256(rec Recipe) CurveLUT256 {
	var lut CurveLUT256
	if !rec.HasCurveEdits() {
		return lut
	}
	lut.Active = true
	for i := 0; i < 256; i++ {
		x := float64(i) / 255.0
		xm := EvalCurveChannel(rec.CurveMaster, x)
		rf := math.Round(clamp01(EvalCurveChannel(rec.CurveR, xm))*255.0) / 255.0
		gf := math.Round(clamp01(EvalCurveChannel(rec.CurveG, xm))*255.0) / 255.0
		bf := math.Round(clamp01(EvalCurveChannel(rec.CurveB, xm))*255.0) / 255.0
		lut.Table[i] = [3]float64{rf, gf, bf}
	}
	return lut
}

// BuildCurveLUTImage builds a 256x1 NRGBA image matching BuildCurveLUT256 bit-for-bit for GPU shader image1Sample.
func BuildCurveLUTImage(rec Recipe) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 256, 1))
	lut := BuildCurveLUT256(rec)
	for i := 0; i < 256; i++ {
		off := i * 4
		if !lut.Active {
			v := uint8(i)
			img.Pix[off+0], img.Pix[off+1], img.Pix[off+2], img.Pix[off+3] = v, v, v, 255
			continue
		}
		img.Pix[off+0] = uint8(math.Round(lut.Table[i][0] * 255.0))
		img.Pix[off+1] = uint8(math.Round(lut.Table[i][1] * 255.0))
		img.Pix[off+2] = uint8(math.Round(lut.Table[i][2] * 255.0))
		img.Pix[off+3] = 255
	}
	return img
}

// SampleR/G/B linearly interpolates the 256-entry LUT identically to GPU hardware bilinear texture sampling.
func (lut *CurveLUT256) Sample(r, g, b float64) (float64, float64, float64) {
	if lut == nil || !lut.Active {
		return r, g, b
	}
	return lut.sampleCh(0, r), lut.sampleCh(1, g), lut.sampleCh(2, b)
}

func (lut *CurveLUT256) sampleCh(ch int, v float64) float64 {
	v = clamp01(v)
	x := v * 255.0
	i := int(x)
	if i < 0 {
		return lut.Table[0][ch]
	}
	if i >= 255 {
		return lut.Table[255][ch]
	}
	f := x - float64(i)
	return lut.Table[i][ch] + (lut.Table[i+1][ch]-lut.Table[i][ch])*f
}

// CurveLUT16 holds an unquantized high-precision 4097-entry RGB curve lookup table for
// 16-bit and HDR CPU export (eliminating 8-bit /255 curve quantization banding).
type CurveLUT16 struct {
	Active bool
	Table  [4097][3]float64
}

// BuildCurveLUT16 synthesizes the combined Master -> per-channel R/G/B unquantized float64 lookup table.
func BuildCurveLUT16(rec Recipe) CurveLUT16 {
	var lut CurveLUT16
	if !rec.HasCurveEdits() {
		return lut
	}
	lut.Active = true
	for i := 0; i <= 4096; i++ {
		x := float64(i) / 4096.0
		xm := EvalCurveChannel(rec.CurveMaster, x)
		lut.Table[i] = [3]float64{
			clamp01(EvalCurveChannel(rec.CurveR, xm)),
			clamp01(EvalCurveChannel(rec.CurveG, xm)),
			clamp01(EvalCurveChannel(rec.CurveB, xm)),
		}
	}
	return lut
}

// Sample linearly interpolates the 4097-entry unquantized curve LUT for 16-bit/HDR pipelines.
func (lut *CurveLUT16) Sample(r, g, b float64) (float64, float64, float64) {
	if lut == nil || !lut.Active {
		return r, g, b
	}
	return lut.sampleCh(0, r), lut.sampleCh(1, g), lut.sampleCh(2, b)
}

func (lut *CurveLUT16) sampleCh(ch int, v float64) float64 {
	v = clamp01(v)
	x := v * 4096.0
	i := int(x)
	if i < 0 {
		return lut.Table[0][ch]
	}
	if i >= 4096 {
		return lut.Table[4096][ch]
	}
	f := x - float64(i)
	return lut.Table[i][ch] + (lut.Table[i+1][ch]-lut.Table[i][ch])*f
}

var hslBandCenters = [HSLBandCount]float64{0.0, 28.0, 58.0, 120.0, 184.0, 230.0, 278.0, 320.0}
var hslBandWidths = [HSLBandCount]float64{34.0, 32.0, 34.0, 56.0, 48.0, 56.0, 42.0, 42.0}

// EvalHSL6SRGB is a backward-compatible alias for EvalHSL8SRGB.
func EvalHSL6SRGB(r, g, b float64, hsl [HSLBandCount]HSLShift) (float64, float64, float64) {
	return EvalHSL8SRGB(r, g, b, hsl)
}

// EvalHSL8SRGB evaluates the 8-band smooth cosine-windowed HSL Color Mixer identically to grade.kage.
func EvalHSL8SRGB(r, g, b float64, hsl [HSLBandCount]HSLShift) (float64, float64, float64) {
	maxC := math.Max(r, math.Max(g, b))
	minC := math.Min(r, math.Min(g, b))
	delta := maxC - minC
	if delta < 1e-4 {
		return r, g, b
	}

	lum := 0.5 * (maxC + minC)
	denom := math.Max(1.0-math.Abs(2.0*lum-1.0), 1e-4)
	sat := clamp01(delta / denom)

	var hDeg float64
	if maxC == r {
		hDeg = math.Mod((g-b)/delta, 6.0) * 60.0
		if hDeg < 0 {
			hDeg += 360.0
		}
	} else if maxC == g {
		hDeg = ((b-r)/delta + 2.0) * 60.0
	} else {
		hDeg = ((r-g)/delta + 4.0) * 60.0
	}

	// Smooth chroma gate protects neutral grays/whites from blotchy hue/lum artifacts
	gt := clamp01((delta - 0.02) / 0.10)
	chromaGate := gt * gt * (3.0 - 2.0*gt)

	var dHue, dSat, dLum float64
	for i := 0; i < HSLBandCount; i++ {
		sh := hsl[i]
		if math.Abs(sh.Hue) <= 0.02 && math.Abs(sh.Sat) <= 0.02 && math.Abs(sh.Lum) <= 0.02 {
			continue
		}
		diff := math.Abs(math.Mod(hDeg-hslBandCenters[i]+540.0, 360.0) - 180.0)
		hw := hslBandWidths[i]
		if diff >= hw {
			continue
		}
		w := 0.5 * (1.0 + math.Cos(math.Pi*(diff/hw)))
		dHue += w * (sh.Hue / 50.0) * 28.0
		dSat += w * (sh.Sat / 50.0)
		dLum += w * (sh.Lum / 50.0)
	}

	if math.Abs(dHue) < 1e-4 && math.Abs(dSat) < 1e-4 && math.Abs(dLum) < 1e-4 {
		return r, g, b
	}

	h2 := math.Mod(hDeg+dHue*chromaGate+360.0, 360.0)
	s2 := clamp01(sat * math.Max(1.0+dSat*chromaGate, 0.0))
	l2 := clamp01(lum + dLum*0.28*chromaGate*(1.0-math.Abs(2.0*lum-1.0)*0.65))

	c := (1.0 - math.Abs(2.0*l2-1.0)) * s2
	hp := h2 / 60.0
	x := c * (1.0 - math.Abs(math.Mod(hp, 2.0)-1.0))
	m := l2 - 0.5*c

	var r1, g1, b1 float64
	switch {
	case hp < 1.0:
		r1, g1, b1 = c, x, 0
	case hp < 2.0:
		r1, g1, b1 = x, c, 0
	case hp < 3.0:
		r1, g1, b1 = 0, c, x
	case hp < 4.0:
		r1, g1, b1 = 0, x, c
	case hp < 5.0:
		r1, g1, b1 = x, 0, c
	default:
		r1, g1, b1 = c, 0, x
	}
	return clamp01(r1 + m), clamp01(g1 + m), clamp01(b1 + m)
}
