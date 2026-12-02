package editor

import "math"

var (
	srgbToLinLUT [256]float64
	linToSRGBLUT [1025]float64
)

func init() {
	for i := range srgbToLinLUT {
		srgbToLinLUT[i] = math.Pow(float64(i)/255.0, 2.2)
	}
	for i := range linToSRGBLUT {
		linToSRGBLUT[i] = math.Pow(float64(i)/1024.0, 1.0/2.2)
	}
}

func fastSRGBToLin(v float64) float64 {
	v = clamp01(v)
	x := v * 255.0
	i := int(x)
	if i == 0 {
		return math.Pow(v, 2.2)
	}
	if i >= 255 {
		return srgbToLinLUT[255]
	}
	f := x - float64(i)
	return srgbToLinLUT[i] + (srgbToLinLUT[i+1]-srgbToLinLUT[i])*f
}

func fastLinToSRGB(v float64) float64 {
	v = clamp01(v)
	if v < 4.0/1024.0 {
		return math.Pow(v, 1.0/2.2)
	}
	x := v * 1024.0
	i := int(x)
	if i <= 0 {
		return linToSRGBLUT[0]
	}
	if i >= 1024 {
		return linToSRGBLUT[1024]
	}
	f := x - float64(i)
	return linToSRGBLUT[i] + (linToSRGBLUT[i+1]-linToSRGBLUT[i])*f
}

func extendedLinToSRGB(v float64) float64 {
	if !(v > 0) {
		return 0
	}
	if v <= 1.0 {
		return fastLinToSRGB(v)
	}
	return math.Pow(v, 1.0/2.2)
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

// EvalGradeSRGBWithLUT evaluates the complete per-pixel color pipeline using a precomputed CurveLUT256
// so multi-megapixel CPU exports and live histograms never rebuild spline tables per pixel.
func EvalGradeSRGBWithLUT(r, g, b float64, rec Recipe, curveLUT *CurveLUT256) (float64, float64, float64) {
	r = clamp01(r)
	g = clamp01(g)
	b = clamp01(b)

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

	// 1. sRGB -> Linear light (unclamped above 1.0 after Exposure & WB so highlight color ratios survive!)
	lr := fastSRGBToLin(r)
	lg := fastSRGBToLin(g)
	lb := fastSRGBToLin(b)

	// 2. Exposure in photographic stops: 2^EV
	if exposure != 0 {
		gain := math.Exp2(exposure)
		lr *= gain
		lg *= gain
		lb *= gain
	}

	// 3. Perceptually balanced Warmth & Green-Magenta Tint
	if warmth != 0 {
		w := warmth / 50.0
		lr *= 1.0 + 0.24*w
		lg *= 1.0 + 0.02*w
		lb *= 1.0 - 0.26*w
	}
	if tint != 0 {
		t := tint / 50.0
		lr *= 1.0 + 0.10*t
		lg *= 1.0 - 0.18*t
		lb *= 1.0 + 0.10*t
	}

	// 4. Linear -> Extended sRGB (>= 0, preserving super-white values > 1.0 for highlight recovery)
	sr := extendedLinToSRGB(lr)
	sg := extendedLinToSRGB(lg)
	sb := extendedLinToSRGB(lb)

	// 5. Ratio-preserving Highlights / Shadows / Whites / Blacks tonal zones + filmic soft-shoulder rolloff
	if shadows != 0 || highlights != 0 || whites != 0 || blacks != 0 {
		lum := 0.2126*sr + 0.7152*sg + 0.0722*sb
		lum01 := clamp01(lum)
		invLum := 1.0 - lum01

		shDelta := (shadows / 50.0) * 0.28 * (invLum * invLum) * (1.0 - lum01*0.35)

		lumCap := math.Min(math.Max(lum, 0.0), 2.5)
		hiZone := smoothstepF(0.28, 1.05, math.Min(lumCap, 2.0))
		hiScale := 0.28
		if highlights < 0 {
			hiScale += 0.36 * math.Max(lumCap-0.85, 0.0)
		}
		hiDelta := (highlights / 50.0) * hiScale * hiZone

		whDelta := (whites / 50.0) * 0.22 * smoothstepF(0.50, 1.00, lum01)
		bkBase := 1.0 - smoothstepF(0.0, 0.42, lum01)
		bkDelta := (blacks / 50.0) * 0.16 * (bkBase * bkBase)

		td := shDelta + hiDelta + whDelta + bkDelta
		if math.Abs(td) > 1e-6 {
			targetLum := math.Max(lum+td, 0.0)
			ratioMix := smoothstepF(0.02, 0.18, lum)
			ratio := targetLum / math.Max(lum, 0.001)
			sr = math.Max((sr+td)*(1.0-ratioMix)+(sr*ratio)*ratioMix, 0.0)
			sg = math.Max((sg+td)*(1.0-ratioMix)+(sg*ratio)*ratioMix, 0.0)
			sb = math.Max((sb+td)*(1.0-ratioMix)+(sb*ratio)*ratioMix, 0.0)
		}
	}

	// Hue-preserving filmic highlight shoulder for any residual super-whites (> 0.96)
	maxPost := math.Max(sr, math.Max(sg, sb))
	if maxPost > 0.96 {
		excess := maxPost - 0.96
		rolled := 0.96 + 0.04*(excess/(excess+0.08))
		scaleOver := rolled / maxPost
		sr *= scaleOver
		sg *= scaleOver
		sb *= scaleOver
	}
	sr = clamp01(sr)
	sg = clamp01(sg)
	sb = clamp01(sb)

	// 6. Atmospheric Dehaze (> 0 cuts haze via dark-channel veil; < 0 adds soft atmospheric mist)
	if math.Abs(dehaze) > 0.05 {
		dh := dehaze / 50.0
		if dh > 0 {
			minCh := math.Min(sr, math.Min(sg, sb))
			veil := minCh * 0.36 * dh
			invT := 1.0 / math.Max(1.0-veil, 0.35)
			sr = clamp01((sr - veil) * invT)
			sg = clamp01((sg - veil) * invT)
			sb = clamp01((sb - veil) * invT)
		} else {
			mist := (-dh) * 0.26
			lumD := 0.2126*sr + 0.7152*sg + 0.0722*sb
			mw := mist * (1.0 - lumD*0.35)
			sr = clamp01(sr + (0.88-sr)*mw)
			sg = clamp01(sg + (0.90-sg)*mw)
			sb = clamp01(sb + (0.93-sb)*mw)
		}
	}

	// 7. Smooth Sigmoidal S-Curve Contrast anchored at 0.5
	if math.Abs(contrast) > 0.05 {
		cNorm := clampF(contrast/50.0, -1.0, 1.0)
		sr = evalSCurveContrast(sr, cNorm)
		sg = evalSCurveContrast(sg, cNorm)
		sb = evalSCurveContrast(sb, cNorm)
	}

	// 8. Monotone Cubic Spline Tone Curves (Master + R/G/B 256-step LUT)
	if curveLUT != nil && curveLUT.Active {
		sr, sg, sb = curveLUT.Sample(sr, sg, sb)
	}

	// 9. 6-Band HSL Color Mixer
	if rec.HasHSLEdits() {
		sr, sg, sb = EvalHSL6SRGB(sr, sg, sb, rec.HSL)
	}

	// 10. Smart Vibrance (boosts muted colors while protecting saturated tones)
	if math.Abs(vibrance) > 0.05 {
		maxC := math.Max(sr, math.Max(sg, sb))
		minC := math.Min(sr, math.Min(sg, sb))
		chroma := maxC - minC
		vibBoost := (vibrance / 50.0) * 0.75 * (1.0 - chroma)
		lumV := 0.2126*sr + 0.7152*sg + 0.0722*sb
		sr = clamp01(lumV + (sr-lumV)*(1.0+vibBoost))
		sg = clamp01(lumV + (sg-lumV)*(1.0+vibBoost))
		sb = clamp01(lumV + (sb-lumV)*(1.0+vibBoost))
	}

	// 11. Perceptual Rec.709 Saturation (-50 -> 0.0 pure silver B&W, +50 -> 2.0x)
	if math.Abs(saturation) > 0.05 {
		sat := 1.0 + (saturation / 50.0)
		lum2 := 0.2126*sr + 0.7152*sg + 0.0722*sb
		sr = clamp01(lum2 + (sr-lum2)*sat)
		sg = clamp01(lum2 + (sg-lum2)*sat)
		sb = clamp01(lum2 + (sb-lum2)*sat)
	}

	return sr, sg, sb
}

// ApplySpatialDetailSRGB applies local midtone Clarity [-50..+50] and edge-adaptive Sharpness [0..100]
// from neighbor luminance averages lumCross (4 cardinal ±1px neighbors) and lumDiag (4 diagonal ±rClar neighbors),
// matching gradeShaderSrc bit-for-bit.
func ApplySpatialDetailSRGB(r, g, b, lumCross, lumDiag, clarity, sharpness float64) (float64, float64, float64) {
	r = clamp01(r)
	g = clamp01(g)
	b = clamp01(b)
	lum0 := 0.2126*r + 0.7152*g + 0.0722*b
	var delta float64

	if sharpness > 0.05 {
		hp := lum0 - lumCross
		core := smoothstepF(0.006, 0.032, math.Abs(hp))
		haloGuard := 1.0 - 0.55*smoothstepF(0.85, 1.0, lum0)
		delta += hp * (sharpness / 100.0) * 1.35 * core * haloGuard
	}
	if math.Abs(clarity) > 0.05 {
		midMask := 4.0 * lum0 * (1.0 - lum0)
		delta += (lum0 - lumDiag) * (clarity / 50.0) * 0.72 * midMask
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

// EvalPixel6SRGB preserves backward-compatible 6-parameter evaluation.
func EvalPixel6SRGB(r, g, b, exposure, contrast, highlights, shadows, warmth, saturation float64) (float64, float64, float64) {
	return EvalPixel8SRGB(r, g, b, exposure, contrast, highlights, shadows, warmth, 0, 0, saturation)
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
	dist := math.Hypot(dx, dy)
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
