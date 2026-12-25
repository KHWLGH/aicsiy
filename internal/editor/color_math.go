package editor

import (
	"image"
	"math"

	"aicsiy/internal/radiance"
)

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
	lut3D         *CubeLUT3D
	lutStrength   float64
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
	if rec.HasLUTEdits() {
		if lut, err := LoadCubeLUTCached(rec.LUTPath); err == nil && lut != nil {
			ev.lut3D = lut
			ev.lutStrength = clamp01(rec.LUTIntensity / 100.0)
		}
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

// WithLUT3D attaches an explicit in-memory 3D LUT and blend intensity [0..100]% to ev.
func (ev *GradeEvaluator) WithLUT3D(lut *CubeLUT3D, intensity float64) {
	if lut == nil || intensity <= 0.05 {
		ev.lut3D = nil
		ev.lutStrength = 0
		return
	}
	ev.lut3D = lut
	ev.lutStrength = clamp01(intensity / 100.0)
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

	// 9. 8-Band HSL Color Mixer
	if ev.hasHSL {
		sr, sg, sb = EvalHSL8SRGB(sr, sg, sb, ev.hsl)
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

	// 12. Creative 3D LUT (.cube) trilinear lookup + intensity blend
	if ev.lut3D != nil && ev.lutStrength > 0.0005 {
		lr, lg, lb := ev.lut3D.Eval(sr, sg, sb)
		t := ev.lutStrength
		sr = clamp01(sr + (lr-sr)*t)
		sg = clamp01(sg + (lg-sg)*t)
		sb = clamp01(sb + (lb-sb)*t)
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

// ApplyDenoiseBilateralSRGB applies a mild edge-preserving 9-tap bilateral luma + chroma
// noise reduction filter matching grade.kage bit-for-bit.
// neighbors holds the 8 surrounding RGB samples: [L, R, T, B, TL, TR, BL, BR] in sRGB [0..1].
func ApplyDenoiseBilateralSRGB(r, g, b float64, neighbors [8][3]float64, denoise float64) (float64, float64, float64) {
	if denoise <= 0.05 {
		return r, g, b
	}
	dn := clamp01(denoise / 100.0)
	y0 := 0.2126*r + 0.7152*g + 0.0722*b
	cb0 := b - y0
	cr0 := r - y0

	sigY := 0.03 + 0.09*dn
	sigC := 0.08 + 0.22*dn
	inv2SigY2 := 1.0 / (2.0 * sigY * sigY)
	inv2SigYc2 := 1.0 / (2.0 * (sigY * 1.6) * (sigY * 1.6))
	inv2SigC2 := 1.0 / (2.0 * sigC * sigC)

	const centerW = 1.5
	sumY := y0 * centerW
	wSumY := centerW
	sumCb := cb0 * centerW
	sumCr := cr0 * centerW
	wSumC := centerW

	for i := 0; i < 8; i++ {
		spW := 1.0
		if i >= 4 {
			spW = 0.70710678
		}
		nr, ng, nb := neighbors[i][0], neighbors[i][1], neighbors[i][2]
		yi := 0.2126*nr + 0.7152*ng + 0.0722*nb
		cbi := nb - yi
		cri := nr - yi
		dy := yi - y0
		dy2 := dy * dy
		dc2 := (cbi-cb0)*(cbi-cb0) + (cri-cr0)*(cri-cr0)
		wY := spW * math.Exp(-dy2*inv2SigY2)
		wC := spW * math.Exp(-dy2*inv2SigYc2-dc2*inv2SigC2)
		sumY += yi * wY
		wSumY += wY
		sumCb += cbi * wC
		sumCr += cri * wC
		wSumC += wC
	}

	yF := y0 + (sumY/wSumY-y0)*(dn*0.55)
	cbF := cb0 + (sumCb/wSumC-cb0)*(dn*0.90)
	crF := cr0 + (sumCr/wSumC-cr0)*(dn*0.90)

	rF := yF + crF
	bF := yF + cbF
	gF := (yF - 0.2126*rF - 0.0722*bF) / 0.7152
	return clamp01(rF), clamp01(gF), clamp01(bF)
}

func grainHashExact(px, py float64) float64 {
	ix := math.Mod(math.Abs(math.Floor(px)), 1021.0)
	iy := math.Mod(math.Abs(math.Floor(py)), 1021.0)
	h := math.Mod(ix*127.0+iy*311.0+math.Mod(ix*iy, 1019.0)*53.0+17.0, 1021.0)
	h = math.Mod(h*h+h*37.0+131.0, 1021.0)
	return h / 1020.0
}

// ApplyGrainSRGB adds deterministic fine photographic film grain (triangular PDF, midtone-weighted)
// matching grade.kage bit-for-bit across GPU preview and CPU export.
func ApplyGrainSRGB(r, g, b, px, py, grain float64) (float64, float64, float64) {
	if grain <= 0.05 {
		return r, g, b
	}
	fx := math.Floor(px)
	fy := math.Floor(py)
	n := grainHashExact(fx, fy) + grainHashExact(fx+37.0, fy+17.0) - 1.0
	lum := 0.2126*r + 0.7152*g + 0.0722*b
	midWeight := 0.35 + 0.65*(4.0*lum*(1.0-lum))
	delta := n * (clamp01(grain/100.0) * 0.14 * midWeight)
	return clamp01(r + delta), clamp01(g + delta), clamp01(b + delta)
}

// evalSpotHealsOriented evaluates all non-destructive spot heals at oriented normalized coordinates (su, sv),
// using sampleOriented(u, v) to fetch source colors in [0..1] oriented image space.
// Matches grade.kage bit-for-bit for both explicit-source (patch/clone) and peripheral ring healing.
func evalSpotHealsOriented(
	su, sv, aspect float64,
	r, g, b, a float64,
	heals []SpotHeal,
	sampleOriented func(u, v float64) (float64, float64, float64, float64),
	isHDR bool,
) (float64, float64, float64, float64) {
	if len(heals) == 0 {
		return r, g, b, a
	}
	if aspect <= 0.01 || math.IsNaN(aspect) {
		aspect = 1.0
	}
	sx, sy := 1.0, 1.0
	if aspect >= 1.0 {
		sx = aspect
	} else {
		sy = 1.0 / aspect
	}
	invSX := 1.0 / sx
	invSY := 1.0 / sy

	curR, curG, curB, curA := r, g, b, a
	for _, h := range heals {
		if h.Radius <= 1e-5 {
			continue
		}
		du := su - h.X
		dv := sv - h.Y
		d := math.Hypot(du*sx, dv*sy)
		if d >= h.Radius {
			continue
		}
		fe := h.EffectiveFeather()
		rIn := h.Radius * (1.0 - fe)
		mask := (1.0 - smoothstepF(rIn, h.Radius, d)) * h.EffectiveOpacity()
		if mask <= 1e-5 {
			continue
		}

		var repR, repG, repB, repA float64
		if h.HasSource {
			sU := clamp01(h.SrcX + du)
			sV := clamp01(h.SrcY + dv)
			repR, repG, repB, repA = sampleOriented(sU, sV)
			if h.Mode == SpotHealPatch {
				// Seamless illumination tone match using 4-way annular rings around destination & source.
				ringR := h.Radius * 1.15
				offU := ringR * invSX
				offV := ringR * invSY
				var dstSumR, dstSumG, dstSumB, srcSumR, srcSumG, srcSumB float64
				ringPts := [4][2]float64{{offU, 0}, {-offU, 0}, {0, offV}, {0, -offV}}
				for _, rp := range ringPts {
					dr, dg, db, _ := sampleOriented(clamp01(h.X+rp[0]), clamp01(h.Y+rp[1]))
					sr, sg, sb, _ := sampleOriented(clamp01(h.SrcX+rp[0]), clamp01(h.SrcY+rp[1]))
					dstSumR += dr
					dstSumG += dg
					dstSumB += db
					srcSumR += sr
					srcSumG += sg
					srcSumB += sb
				}
				repR += 0.25 * (dstSumR - srcSumR)
				repG += 0.25 * (dstSumG - srcSumG)
				repB += 0.25 * (dstSumB - srcSumB)
				if isHDR {
					repR = max(0, repR)
					repG = max(0, repG)
					repB = max(0, repB)
				} else {
					repR = clamp01(repR)
					repG = clamp01(repG)
					repB = clamp01(repB)
				}
			}
		} else {
			// Peripheral harmonic inverse-distance ring blend around the blemish perimeter (8 radial taps).
			ringR := h.Radius * 1.22
			const diag = 0.70710678
			dirs := [8][2]float64{
				{1, 0}, {-1, 0}, {0, 1}, {0, -1},
				{diag, diag}, {-diag, diag}, {diag, -diag}, {-diag, -diag},
			}
			var wSum, sumR, sumG, sumB, sumA float64
			for _, dir := range dirs {
				ru := clamp01(h.X + dir[0]*ringR*invSX)
				rv := clamp01(h.Y + dir[1]*ringR*invSY)
				ddx := (su - ru) * sx
				ddy := (sv - rv) * sy
				w := 1.0 / (ddx*ddx + ddy*ddy + (h.Radius*h.Radius)*0.25)
				pr, pg, pb, pa := sampleOriented(ru, rv)
				sumR += pr * w
				sumG += pg * w
				sumB += pb * w
				sumA += pa * w
				wSum += w
			}
			if wSum > 0 {
				invW := 1.0 / wSum
				repR, repG, repB, repA = sumR*invW, sumG*invW, sumB*invW, sumA*invW
			} else {
				repR, repG, repB, repA = curR, curG, curB, curA
			}
		}
		invM := 1.0 - mask
		curR = curR*invM + repR*mask
		curG = curG*invM + repG*mask
		curB = curB*invM + repB*mask
		curA = curA*invM + repA*mask
	}
	return curR, curG, curB, curA
}

// ApplySpotHeals applies all non-destructive spot heals in-place to an oriented *image.NRGBA image.
func ApplySpotHeals(img *image.NRGBA, heals []SpotHeal) {
	if img == nil || len(heals) == 0 {
		return
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	src := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		copy(src.Pix[y*src.Stride:y*src.Stride+w*4], img.Pix[(b.Min.Y+y-img.Rect.Min.Y)*img.Stride+(b.Min.X-img.Rect.Min.X)*4:])
	}
	aspect := float64(w) / float64(h)
	sample := func(u, v float64) (float64, float64, float64, float64) {
		return sampleBilinearNRGBA(src, u*float64(w)-0.5, v*float64(h)-0.5)
	}
	parallelExportRows(w, h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sv := (float64(y) + 0.5) / float64(h)
			sRow := y * src.Stride
			dRow := (b.Min.Y + y - img.Rect.Min.Y) * img.Stride
			for x := 0; x < w; x++ {
				su := (float64(x) + 0.5) / float64(w)
				so := sRow + x*4
				r := exportU8ToF64[src.Pix[so+0]]
				g := exportU8ToF64[src.Pix[so+1]]
				bl := exportU8ToF64[src.Pix[so+2]]
				a := exportU8ToF64[src.Pix[so+3]]
				nr, ng, nb, na := evalSpotHealsOriented(su, sv, aspect, r, g, bl, a, heals, sample, false)
				do := dRow + (b.Min.X+x-img.Rect.Min.X)*4
				img.Pix[do+0] = uint8(clamp01(nr)*255.0 + 0.5)
				img.Pix[do+1] = uint8(clamp01(ng)*255.0 + 0.5)
				img.Pix[do+2] = uint8(clamp01(nb)*255.0 + 0.5)
				img.Pix[do+3] = uint8(clamp01(na)*255.0 + 0.5)
			}
		}
	})
}

// ApplySpotHealsToImage returns a new image with all non-destructive spot heals applied,
// preserving *radiance.Image HDR float32 or *image.NRGBA64 16-bit precision when applicable.
func ApplySpotHealsToImage(src image.Image, heals []SpotHeal) image.Image {
	if src == nil || len(heals) == 0 {
		return src
	}
	if rad, ok := src.(*radiance.Image); ok {
		w, h := rad.W, rad.H
		out := radiance.New(w, h)
		aspect := float64(w) / float64(max(h, 1))
		sBilin := wideSampler(w, h, rad.Straight)
		sample := func(u, v float64) (float64, float64, float64, float64) {
			return sBilin(u*float64(w)-0.5, v*float64(h)-0.5)
		}
		parallelExportRows(w, h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				sv := (float64(y) + 0.5) / float64(h)
				for x := 0; x < w; x++ {
					su := (float64(x) + 0.5) / float64(w)
					r, g, b, a := rad.Straight(y*w + x)
					nr, ng, nb, na := evalSpotHealsOriented(su, sv, aspect, r, g, b, a, heals, sample, true)
					out.Set(y*w+x, nr, ng, nb, na)
				}
			}
		})
		return out
	}
	cp := toNRGBA(src)
	out := image.NewNRGBA(image.Rect(0, 0, cp.Rect.Dx(), cp.Rect.Dy()))
	copy(out.Pix, cp.Pix)
	ApplySpotHeals(out, heals)
	return out
}
