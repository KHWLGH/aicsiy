package editor

import "math"

var (
	srgbToLinLUT     [257]float64
	srgbToLinFineLUT [257]float64
	linToSRGBLUT     [4098]float64
	linToSRGBFineLUT [1025]float64
	linToSRGBExtLUT  [2049]float64
)

func init() {
	for i := 0; i < 256; i++ {
		srgbToLinLUT[i] = math.Pow(float64(i)/255.0, 2.2)
	}
	srgbToLinLUT[256] = 1.0
	for i := range srgbToLinFineLUT {
		srgbToLinFineLUT[i] = math.Pow((float64(i)/256.0)/255.0, 2.2)
	}
	for i := 0; i <= 4096; i++ {
		linToSRGBLUT[i] = math.Pow(float64(i)/4096.0, 1.0/2.2)
	}
	linToSRGBLUT[4097] = 1.0
	for i := range linToSRGBFineLUT {
		linToSRGBFineLUT[i] = math.Pow((float64(i)/1024.0)*(4.0/1024.0), 1.0/2.2)
	}
	for i := range linToSRGBExtLUT {
		linToSRGBExtLUT[i] = math.Pow(1.0+float64(i)*(16.0/2048.0), 1.0/2.2)
	}
}

func fastSRGBToLinDark(x float64) float64 {
	fx := x * 256.0
	fi := int(fx)
	if fi >= 256 {
		return srgbToLinFineLUT[256]
	}
	f := fx - float64(fi)
	return srgbToLinFineLUT[fi] + (srgbToLinFineLUT[fi+1]-srgbToLinFineLUT[fi])*f
}

func fastSRGBToLin(v float64) float64 {
	if !(v > 0) {
		return 0
	}
	if v >= 1.0 {
		return 1.0
	}
	x := v * 255.0
	i := int(x)
	if i == 0 {
		return fastSRGBToLinDark(x)
	}
	if i >= 255 {
		return 1.0
	}
	f := x - float64(i)
	return srgbToLinLUT[i] + (srgbToLinLUT[i+1]-srgbToLinLUT[i])*f
}

func fastLinToSRGBShadow(v float64) float64 {
	const (
		fineStep    = (4.0 / 1024.0) / 1024.0
		invFineStep = 1.0 / fineStep
		a           = 1.0 / 2.2
		c2          = a * (a - 1.0) * 0.5
		c3          = a * (a - 1.0) * (a - 2.0) / 6.0
	)
	i := int(v*invFineStep + 0.5)
	if i < 2 {
		return math.Pow(v, a)
	}
	if i > 1024 {
		i = 1024
	}
	x0 := float64(i) * fineStep
	t := (v - x0) / x0
	return linToSRGBFineLUT[i] * (1.0 + t*(a+t*(c2+t*c3)))
}

func fastLinToSRGB(v float64) float64 {
	if !(v > 0) {
		return 0
	}
	if v >= 1.0 {
		return 1.0
	}
	if v < 4.0/1024.0 {
		return fastLinToSRGBShadow(v)
	}
	x := v * 4096.0
	i := int(x)
	if i >= 4096 {
		return 1.0
	}
	f := x - float64(i)
	return linToSRGBLUT[i] + (linToSRGBLUT[i+1]-linToSRGBLUT[i])*f
}

func extendedLinToSRGBOver(v float64) float64 {
	if v == 1.0 {
		return 1.0
	}
	if v <= 17.0 {
		fx := (v - 1.0) * (2048.0 / 16.0)
		fi := int(fx)
		if fi >= 2048 {
			return linToSRGBExtLUT[2048]
		}
		f := fx - float64(fi)
		return linToSRGBExtLUT[fi] + (linToSRGBExtLUT[fi+1]-linToSRGBExtLUT[fi])*f
	}
	return math.Pow(v, 1.0/2.2)
}

func extendedLinToSRGB(v float64) float64 {
	if !(v > 0) {
		return 0
	}
	if v >= 1.0 {
		return extendedLinToSRGBOver(v)
	}
	if v < 4.0/1024.0 {
		return fastLinToSRGBShadow(v)
	}
	x := v * 4096.0
	i := int(x)
	if i >= 4096 {
		return 1.0
	}
	f := x - float64(i)
	return linToSRGBLUT[i] + (linToSRGBLUT[i+1]-linToSRGBLUT[i])*f
}

func cleanParam(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func smoothstepF(edge0, edge1, x float64) float64 {
	if edge1 <= edge0 {
		if x >= edge0 {
			return 1
		}
		return 0
	}
	t := clamp01((x - edge0) / (edge1 - edge0))
	return t * t * (3.0 - 2.0*t)
}

func evalSCurveContrast(x, cNorm float64) float64 {
	u := x - 0.5
	if cNorm >= 0 {
		k := cNorm * 0.78
		return clamp01(0.5 + (u*(1.0+k))/(1.0+4.0*k*u*u))
	}
	return clamp01(0.5 + u*(1.0+0.58*cNorm))
}

// EvalGradeSRGB executes the exact darkroom color-grading transfer curve used by
// the Kage GPU fragment shader in shader.go, ensuring pixel-exact WYSIWYG parity (<= 2/255)
// between 120Hz GPU previews, live histograms, and exported files / clipboard images.
func EvalGradeSRGB(r, g, b float64, rec Recipe) (float64, float64, float64) {
	var lutPtr *CurveLUT256
	if rec.HasCurveEdits() {
		lut := BuildCurveLUT256(rec)
		lutPtr = &lut
	}
	return EvalGradeSRGBWithLUT(r, g, b, rec, lutPtr)
}

// GradeEvaluator holds precomputed per-recipe invariants so high-frequency pixel loops
// (120Hz live QuickEdit histograms, multi-megapixel CPU exports, and graded mosaic previews)
// avoid redundant per-pixel Exp2/NaN/HSL-presence checks and skip linear gamma round-trips when unused.
type GradeEvaluator struct {
	needLinear             bool
	srgbGainR, srgbGainG   float64
	srgbGainB              float64
	hasToneZones           bool
	highlights    float64
	shScale       float64
	hiScale       float64
	whScale       float64
	bkScale       float64
	hasDehaze     bool
	dh            float64
	hasContrast   bool
	cNorm         float64
	curveLUT      *CurveLUT256
	curveLUT16    *CurveLUT16
	hasHSL        bool
	hsl           [HSLBandCount]HSLShift
	hasVibrance   bool
	vibScale      float64
	hasSaturation bool
	satScale      float64
}

// NewGradeEvaluator precomputes all per-recipe grading constants once outside pixel loops.
func NewGradeEvaluator(rec Recipe, curveLUT *CurveLUT256) GradeEvaluator {
	exposure := cleanParam(rec.Exposure)
	contrast := cleanParam(rec.Contrast)
	highlights := cleanParam(rec.Highlights)
	shadows := cleanParam(rec.Shadows)
	whites := cleanParam(rec.Whites)
	blacks := cleanParam(rec.Blacks)
	warmth := cleanParam(rec.Warmth)
	tint := cleanParam(rec.Tint)
	dehaze := cleanParam(rec.Dehaze)
	vibrance := cleanParam(rec.Vibrance)
	saturation := cleanParam(rec.Saturation)

	ev := GradeEvaluator{
		srgbGainR:     1.0,
		srgbGainG:     1.0,
		srgbGainB:     1.0,
		hasToneZones:  shadows != 0 || highlights != 0 || whites != 0 || blacks != 0,
		highlights:    highlights,
		shScale:       (shadows / 50.0) * 0.28,
		hiScale:       highlights / 50.0,
		whScale:       (whites / 50.0) * 0.22,
		bkScale:       (blacks / 50.0) * 0.16,
		hasDehaze:     math.Abs(dehaze) > 0.05,
		dh:            dehaze / 50.0,
		hasContrast:   math.Abs(contrast) > 0.05,
		cNorm:         clampF(contrast/50.0, -1.0, 1.0),
		hasHSL:        rec.HasHSLEdits(),
		hsl:           rec.HSL,
		hasVibrance:   math.Abs(vibrance) > 0.05,
		vibScale:      (vibrance / 50.0) * 0.75,
		hasSaturation: math.Abs(saturation) > 0.05,
		satScale:      1.0 + (saturation / 50.0),
	}
	if curveLUT != nil && curveLUT.Active {
		ev.curveLUT = curveLUT
	}
	if exposure != 0 || warmth != 0 || tint != 0 {
		ev.needLinear = true
		gR, gG, gB := 1.0, 1.0, 1.0
		if exposure != 0 {
			gain := math.Exp2(exposure)
			gR *= gain
			gG *= gain
			gB *= gain
		}
		if warmth != 0 {
			w := warmth / 50.0
			gR *= 1.0 + 0.24*w
			gG *= 1.0 + 0.02*w
			gB *= 1.0 - 0.26*w
		}
		if tint != 0 {
			t := tint / 50.0
			gR *= 1.0 + 0.10*t
			gG *= 1.0 - 0.18*t
			gB *= 1.0 + 0.10*t
		}
		// Algebraically collapse (max(sr^2.2 * gain, 0))^(1/2.2) == sr * max(gain, 0)^(1/2.2)
		// for sr in [0, 1], eliminating all 6 per-pixel gamma LUT lookups to machine epsilon.
		const invGamma = 1.0 / 2.2
		if gR > 0 {
			ev.srgbGainR = math.Pow(gR, invGamma)
		} else {
			ev.srgbGainR = 0
		}
		if gG > 0 {
			ev.srgbGainG = math.Pow(gG, invGamma)
		} else {
			ev.srgbGainG = 0
		}
		if gB > 0 {
			ev.srgbGainB = math.Pow(gB, invGamma)
		} else {
			ev.srgbGainB = 0
		}
	}
	return ev
}

// NewGradeEvaluator16 constructs a GradeEvaluator using an unquantized 4097-entry CurveLUT16
// for 16-bit and HDR CPU export paths (avoiding 8-bit curve posterization).
func NewGradeEvaluator16(rec Recipe, curveLUT16 *CurveLUT16) GradeEvaluator {
	ev := NewGradeEvaluator(rec, nil)
	if curveLUT16 != nil && curveLUT16.Active {
		ev.curveLUT16 = curveLUT16
	}
	return ev
}

// Eval evaluates the prepared color-grading pipeline for one sRGB pixel in [0..1]^3.
func (ev *GradeEvaluator) Eval(r, g, b float64) (float64, float64, float64) {
	sr := clamp01(r)
	sg := clamp01(g)
	sb := clamp01(b)

	// 1-4. Linear Exposure & WB collapsed into exact sRGB-space multipliers (skipped when 0).
	if ev.needLinear {
		sr *= ev.srgbGainR
		sg *= ev.srgbGainG
		sb *= ev.srgbGainB
	}

	// 5. Ratio-preserving Highlights / Shadows / Whites / Blacks tonal zones + filmic soft-shoulder rolloff
	if ev.hasToneZones {
		lum := 0.2126*sr + 0.7152*sg + 0.0722*sb
		lum01 := clamp01(lum)
		invLum := 1.0 - lum01

		shDelta := ev.shScale * (invLum * invLum) * (1.0 - lum01*0.35)

		lumCap := math.Min(math.Max(lum, 0.0), 2.5)
		hiZone := smoothstepF(0.28, 1.05, math.Min(lumCap, 2.0))
		hiMul := 0.28
		if ev.highlights < 0 {
			hiMul += 0.36 * math.Max(lumCap-0.85, 0.0)
		}
		hiDelta := ev.hiScale * hiMul * hiZone

		whDelta := ev.whScale * smoothstepF(0.50, 1.00, lum01)
		bkBase := 1.0 - smoothstepF(0.0, 0.42, lum01)
		bkDelta := ev.bkScale * (bkBase * bkBase)

		td := shDelta + hiDelta + whDelta + bkDelta
		if td > 1e-6 || td < -1e-6 {
			targetLum := math.Max(lum+td, 0.0)
			ratioMix := smoothstepF(0.02, 0.18, lum)
			ratio := targetLum / math.Max(lum, 0.001)
			sr = math.Max((sr+td)*(1.0-ratioMix)+(sr*ratio)*ratioMix, 0.0)
			sg = math.Max((sg+td)*(1.0-ratioMix)+(sg*ratio)*ratioMix, 0.0)
			sb = math.Max((sb+td)*(1.0-ratioMix)+(sb*ratio)*ratioMix, 0.0)
		}
	}

	// Hue-preserving highlight normalization ONLY when exposure/WB/tone boosts push pixels above 1.0,
	// so pure white #FFFFFF (1.0) and normalized HDR peaks never lose brightness.
	maxPost := sr
	if sg > maxPost {
		maxPost = sg
	}
	if sb > maxPost {
		maxPost = sb
	}
	if maxPost > 1.0 {
		scaleOver := 1.0 / maxPost
		sr *= scaleOver
		sg *= scaleOver
		sb *= scaleOver
	}
	sr = clamp01(sr)
	sg = clamp01(sg)
	sb = clamp01(sb)

	// 6. Atmospheric Dehaze
	if ev.hasDehaze {
		if ev.dh > 0 {
			minCh := sr
			if sg < minCh {
				minCh = sg
			}
			if sb < minCh {
				minCh = sb
			}
			veil := minCh * 0.36 * ev.dh
			invT := 1.0 / math.Max(1.0-veil, 0.35)
			sr = clamp01((sr - veil) * invT)
			sg = clamp01((sg - veil) * invT)
			sb = clamp01((sb - veil) * invT)
		} else {
			mist := (-ev.dh) * 0.26
			lumD := 0.2126*sr + 0.7152*sg + 0.0722*sb
			mw := mist * (1.0 - lumD*0.35)
			sr = clamp01(sr + (0.88-sr)*mw)
			sg = clamp01(sg + (0.90-sg)*mw)
			sb = clamp01(sb + (0.93-sb)*mw)
		}
	}

	// 7. Smooth Sigmoidal S-Curve Contrast anchored at 0.5
	if ev.hasContrast {
		sr = evalSCurveContrast(sr, ev.cNorm)
		sg = evalSCurveContrast(sg, ev.cNorm)
		sb = evalSCurveContrast(sb, ev.cNorm)
	}

	// 8. Monotone Cubic Spline Tone Curves (unquantized CurveLUT16 for 16-bit/HDR or 256-step LUT for 8-bit GPU parity)
	if ev.curveLUT16 != nil {
		sr, sg, sb = ev.curveLUT16.Sample(sr, sg, sb)
	} else if ev.curveLUT != nil {
		sr, sg, sb = ev.curveLUT.Sample(sr, sg, sb)
	}

	// 9. 6-Band HSL Color Mixer
	if ev.hasHSL {
		sr, sg, sb = EvalHSL6SRGB(sr, sg, sb, ev.hsl)
	}

	// 10. Smart Vibrance
	if ev.hasVibrance {
		maxC := sr
		if sg > maxC {
			maxC = sg
		}
		if sb > maxC {
			maxC = sb
		}
		minC := sr
		if sg < minC {
			minC = sg
		}
		if sb < minC {
			minC = sb
		}
		vibBoost := ev.vibScale * (1.0 - (maxC - minC))
		lumV := 0.2126*sr + 0.7152*sg + 0.0722*sb
		scale := 1.0 + vibBoost
		sr = clamp01(lumV + (sr-lumV)*scale)
		sg = clamp01(lumV + (sg-lumV)*scale)
		sb = clamp01(lumV + (sb-lumV)*scale)
	}

	// 11. Perceptual Rec.709 Saturation
	if ev.hasSaturation {
		lum2 := 0.2126*sr + 0.7152*sg + 0.0722*sb
		sr = clamp01(lum2 + (sr-lum2)*ev.satScale)
		sg = clamp01(lum2 + (sg-lum2)*ev.satScale)
		sb = clamp01(lum2 + (sb-lum2)*ev.satScale)
	}

	return sr, sg, sb
}

// EvalGradeSRGBWithLUT evaluates the complete per-pixel color pipeline using a precomputed CurveLUT256
// so multi-megapixel CPU exports and live histograms never rebuild spline tables per pixel.
func EvalGradeSRGBWithLUT(r, g, b float64, rec Recipe, curveLUT *CurveLUT256) (float64, float64, float64) {
	ev := NewGradeEvaluator(rec, curveLUT)
	return ev.Eval(r, g, b)
}

// ApplySpatialDetailSRGB applies local midtone Clarity [-50..+50] and edge-adaptive Sharpness [0..100]
// from neighbor luminance averages lumCross (4 cardinal ±1px neighbors) and lumDiag (4 diagonal ±rClar neighbors),
// matching gradeShaderSrc bit-for-bit.
func ApplySpatialDetailSRGB(r, g, b, lumCross, lumDiag, clarity, sharpness float64) (float64, float64, float64) {
	r = clamp01(r)
	g = clamp01(g)
	b = clamp01(b)
	lum0 := 0.2126*r + 0.7152*g + 0.0722*b
	return applySpatialDetailWithCenterSRGB(r, g, b, lum0, lum0, lumCross, lumDiag, clarity, sharpness)
}

func applySpatialDetailWithCenterSRGB(r, g, b, lum0, lumCenter, lumCross, lumDiag, clarity, sharpness float64) (float64, float64, float64) {
	var delta float64

	if sharpness > 0.05 {
		hp := lumCenter - lumCross
		core := smoothstepF(0.006, 0.032, math.Abs(hp))
		haloGuard := 1.0 - 0.55*smoothstepF(0.85, 1.0, lum0)
		delta += hp * (sharpness / 100.0) * 1.35 * core * haloGuard
	}
	if math.Abs(clarity) > 0.05 {
		midMask := 4.0 * lum0 * (1.0 - lum0)
		delta += (lumCenter - lumDiag) * (clarity / 50.0) * 0.72 * midMask
	}
	if math.Abs(delta) <= 1e-6 {
		return r, g, b
	}
	return clamp01(r + delta), clamp01(g + delta), clamp01(b + delta)
}

// EvalPixelSRGB preserves backward-compatible 3-parameter evaluation for callers/tests.
func EvalPixelSRGB(r, g, b, exposure, contrast, warmth float64) (float64, float64, float64) {
	return EvalPixel8SRGB(r, g, b, exposure, contrast, 0, 0, warmth, 0, 0, 0)
}

// EvalPixel8SRGB evaluates Exposure, Contrast, Highlights, Shadows, Warmth, Tint, Vibrance, and Saturation.
func EvalPixel8SRGB(r, g, b, exposure, contrast, highlights, shadows, warmth, tint, vibrance, saturation float64) (float64, float64, float64) {
	rec := Recipe{
		Exposure:   exposure,
		Contrast:   contrast,
		Highlights: highlights,
		Shadows:    shadows,
		Warmth:     warmth,
		Tint:       tint,
		Vibrance:   vibrance,
		Saturation: saturation,
	}
	return EvalGradeSRGBWithLUT(r, g, b, rec, nil)
}

// ApplyVignetteSRGB applies optical edge darkening (vignette < 0) or brightening (vignette > 0)
// based on crop-space UV coordinates in [0..1]^2, matching gradeShader bit-for-bit.
func ApplyVignetteSRGB(r, g, b, u, v, vignette float64) (float64, float64, float64) {
	if math.Abs(vignette) <= 0.05 {
		return r, g, b
	}
	dx := (u - 0.5) * 2.0
	dy := (v - 0.5) * 2.0
	d2 := dx*dx + dy*dy
	if d2 <= 0.42*0.42 {
		return r, g, b
	}
	dist := math.Sqrt(d2)
	t := clamp01((dist - 0.42) / 1.00)
	falloff := t * t * (3.0 - 2.0*t)
	amount := (vignette / 50.0) * 0.65 * falloff
	if amount < 0 {
		scale := clamp01(1.0 + amount)
		return r * scale, g * scale, b * scale
	}
	return clamp01(r + (1.0-r)*amount*0.75), clamp01(g + (1.0-g)*amount*0.75), clamp01(b + (1.0-b)*amount*0.75)
}

func clamp01(v float64) float64 {
	if !(v > 0) {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
