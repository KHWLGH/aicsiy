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
	if i <= 0 {
		return srgbToLinLUT[0]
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

// EvalGradeSRGB executes the exact darkroom color-grading transfer curve used by
// the Kage GPU fragment shader in shader.go, ensuring pixel-exact WYSIWYG parity (<= 2/255)
// between 120Hz GPU previews, live histograms, and exported files / clipboard images.
func EvalGradeSRGB(r, g, b float64, rec Recipe) (float64, float64, float64) {
	return EvalPixel8SRGB(r, g, b, rec.Exposure, rec.Contrast, rec.Highlights, rec.Shadows, rec.Warmth, rec.Tint, rec.Vibrance, rec.Saturation)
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
	// 1. sRGB -> Linear light (LUT-accelerated gamma 2.2 matching Kage shader)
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
		w := warmth / 50.0 // [-1..+1]
		lr *= 1.0 + 0.16*w
		lg *= 1.0 + 0.02*w
		lb *= 1.0 - 0.18*w
	}
	if tint != 0 {
		t := tint / 50.0 // [-1..+1]
		lr *= 1.0 + 0.07*t
		lg *= 1.0 - 0.14*t
		lb *= 1.0 + 0.07*t
	}

	// 4. Linear -> sRGB
	sr := fastLinToSRGB(lr)
	sg := fastLinToSRGB(lg)
	sb := fastLinToSRGB(lb)

	// 5. Smooth Highlights & Shadows tonal recovery / lift
	if shadows != 0 || highlights != 0 {
		lum := 0.2126*sr + 0.7152*sg + 0.0722*sb
		invLum := 1.0 - lum
		shDelta := (shadows / 50.0) * 0.28 * (invLum * invLum) * (1.0 - lum*0.35)
		hiDelta := (highlights / 50.0) * 0.28 * (lum * lum) * (0.35 + lum*0.65)
		toneDelta := shDelta + hiDelta
		sr = clamp01(sr + toneDelta)
		sg = clamp01(sg + toneDelta)
		sb = clamp01(sb + toneDelta)
	}

	// 6. Midtone-anchored Contrast around 0.5 in sRGB space
	if contrast != 0 {
		cf := 1.0 + (contrast/50.0)*0.65
		sr = clamp01((sr-0.5)*cf + 0.5)
		sg = clamp01((sg-0.5)*cf + 0.5)
		sb = clamp01((sb-0.5)*cf + 0.5)
	}

	// 7. Smart Vibrance (boosts muted colors while protecting saturated tones)
	if vibrance != 0 {
		maxC := math.Max(sr, math.Max(sg, sb))
		minC := math.Min(sr, math.Min(sg, sb))
		chroma := maxC - minC
		vibBoost := (vibrance / 50.0) * 0.75 * (1.0 - chroma)
		lumV := 0.2126*sr + 0.7152*sg + 0.0722*sb
		sr = clamp01(lumV + (sr-lumV)*(1.0+vibBoost))
		sg = clamp01(lumV + (sg-lumV)*(1.0+vibBoost))
		sb = clamp01(lumV + (sb-lumV)*(1.0+vibBoost))
	}

	// 8. Perceptual Rec.709 Saturation (-50 -> 0.0 pure silver B&W, +50 -> 2.0x)
	if saturation != 0 {
		sat := 1.0 + (saturation / 50.0)
		lum2 := 0.2126*sr + 0.7152*sg + 0.0722*sb
		sr = clamp01(lum2 + (sr-lum2)*sat)
		sg = clamp01(lum2 + (sg-lum2)*sat)
		sb = clamp01(lum2 + (sb-lum2)*sat)
	}

	return sr, sg, sb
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
	// smoothstep(0.42, 1.42, dist)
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
