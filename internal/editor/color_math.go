package editor

import "math"

// EvalGradeSRGB executes the exact 6-channel darkroom color-grading transfer curve used by
// the Kage GPU fragment shader in shader.go, ensuring pixel-exact WYSIWYG parity (<= 2/255)
// between 120Hz GPU previews and exported files / clipboard images.
func EvalGradeSRGB(r, g, b float64, rec Recipe) (float64, float64, float64) {
	return EvalPixel6SRGB(r, g, b, rec.Exposure, rec.Contrast, rec.Highlights, rec.Shadows, rec.Warmth, rec.Saturation)
}

// EvalPixelSRGB preserves backward-compatible 3-parameter evaluation for callers/tests.
func EvalPixelSRGB(r, g, b, exposure, contrast, warmth float64) (float64, float64, float64) {
	return EvalPixel6SRGB(r, g, b, exposure, contrast, 0, 0, warmth, 0)
}

// EvalPixel6SRGB evaluates Exposure, Contrast, Highlights, Shadows, Warmth, and Saturation.
func EvalPixel6SRGB(r, g, b, exposure, contrast, highlights, shadows, warmth, saturation float64) (float64, float64, float64) {
	// 1. sRGB -> Linear light (power 2.2 matches Kage shader bit-for-bit)
	lr := math.Pow(clamp01(r), 2.2)
	lg := math.Pow(clamp01(g), 2.2)
	lb := math.Pow(clamp01(b), 2.2)

	// 2. Exposure in photographic stops: 2^EV
	gain := math.Exp2(exposure)
	lr *= gain
	lg *= gain
	lb *= gain

	// 3. Perceptually balanced Warmth (luminance-preserving warm/cool balance)
	w := warmth / 50.0 // [-1..+1]
	lr *= 1.0 + 0.16*w
	lg *= 1.0 + 0.02*w
	lb *= 1.0 - 0.18*w

	lr = clamp01(lr)
	lg = clamp01(lg)
	lb = clamp01(lb)

	// 4. Linear -> sRGB
	sr := math.Pow(lr, 1.0/2.2)
	sg := math.Pow(lg, 1.0/2.2)
	sb := math.Pow(lb, 1.0/2.2)

	// 5. Smooth Highlights & Shadows tonal recovery / lift
	lum := 0.2126*sr + 0.7152*sg + 0.0722*sb
	invLum := 1.0 - lum
	shDelta := (shadows / 50.0) * 0.28 * (invLum * invLum) * (1.0 - lum*0.35)
	hiDelta := (highlights / 50.0) * 0.28 * (lum * lum) * (0.35 + lum*0.65)
	toneDelta := shDelta + hiDelta
	sr = clamp01(sr + toneDelta)
	sg = clamp01(sg + toneDelta)
	sb = clamp01(sb + toneDelta)

	// 6. Midtone-anchored Contrast around 0.5 in sRGB space
	cf := 1.0 + (contrast/50.0)*0.65
	sr = clamp01((sr-0.5)*cf + 0.5)
	sg = clamp01((sg-0.5)*cf + 0.5)
	sb = clamp01((sb-0.5)*cf + 0.5)

	// 7. Perceptual Rec.709 Saturation (-50 -> 0.0 pure silver B&W, +50 -> 2.0x)
	sat := 1.0 + (saturation / 50.0)
	lum2 := 0.2126*sr + 0.7152*sg + 0.0722*sb
	sr = clamp01(lum2 + (sr-lum2)*sat)
	sg = clamp01(lum2 + (sg-lum2)*sat)
	sb = clamp01(lum2 + (sb-lum2)*sat)

	return sr, sg, sb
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
