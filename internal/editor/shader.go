package editor

import (
	"image"
	"math"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

const gradeShaderSrc = `package main

var Exposure float
var Contrast float
var Highlights float
var Shadows float
var Whites float
var Blacks float
var Warmth float
var Tint float
var Vibrance float
var Saturation float
var Clarity float
var Dehaze float
var Sharpness float
var Vignette float
var HasCurve float
var HasHSL float
var HSL0 vec3
var HSL1 vec3
var HSL2 vec3
var HSL3 vec3
var HSL4 vec3
var HSL5 vec3
var SkipColorGrade float
var HasHomog float
var Homog0 vec3
var Homog1 vec3
var Homog2 vec3
var RotSteps float
var FlipH float
var FlipV float
var CropOrigin vec2
var CropSize vec2
var Pixelated float
var HQResample float
var ShowOriginal float
var SplitCompare float
var SplitPos float
var ShowClipping float

func clamp01(v float) float {
	return clamp(v, 0.0, 1.0)
}

func evalSCurve(x float, cNorm float) float {
	u := x - 0.5
	if cNorm >= 0.0 {
		k := cNorm * 0.78
		return clamp01(0.5 + (u*(1.0+k))/(1.0+4.0*k*u*u))
	}
	return clamp01(0.5 + u*(1.0+0.58*cNorm))
}

func hslBandWeight(hDeg float, center float, hw float) float {
	diff := abs(mod(hDeg-center+540.0, 360.0) - 180.0)
	if diff >= hw {
		return 0.0
	}
	return 0.5 * (1.0 + cos(3.14159265*(diff/hw)))
}

func evalHSL6(rgb vec3) vec3 {
	maxC := max(rgb.r, max(rgb.g, rgb.b))
	minC := min(rgb.r, min(rgb.g, rgb.b))
	delta := maxC - minC
	if delta < 0.0001 {
		return rgb
	}
	lum := 0.5 * (maxC + minC)
	denom := max(1.0-abs(2.0*lum-1.0), 0.0001)
	sat := clamp01(delta / denom)

	var hDeg float
	if maxC == rgb.r {
		q := (rgb.g - rgb.b) / delta
		if q < 0.0 {
			q = q + 6.0
		}
		hDeg = q * 60.0
	} else if maxC == rgb.g {
		hDeg = ((rgb.b-rgb.r)/delta + 2.0) * 60.0
	} else {
		hDeg = ((rgb.r-rgb.g)/delta + 4.0) * 60.0
	}

	chromaGate := smoothstep(0.02, 0.12, delta)

	w0 := hslBandWeight(hDeg, 0.0, 42.0)
	w1 := hslBandWeight(hDeg, 28.0, 34.0)
	w2 := hslBandWeight(hDeg, 58.0, 36.0)
	w3 := hslBandWeight(hDeg, 120.0, 62.0)
	w4 := hslBandWeight(hDeg, 184.0, 52.0)
	w5 := hslBandWeight(hDeg, 238.0, 68.0)

	dHue := (w0*HSL0.x + w1*HSL1.x + w2*HSL2.x + w3*HSL3.x + w4*HSL4.x + w5*HSL5.x) * (28.0 / 50.0)
	dSat := (w0*HSL0.y + w1*HSL1.y + w2*HSL2.y + w3*HSL3.y + w4*HSL4.y + w5*HSL5.y) / 50.0
	dLum := (w0*HSL0.z + w1*HSL1.z + w2*HSL2.z + w3*HSL3.z + w4*HSL4.z + w5*HSL5.z) / 50.0

	if abs(dHue) < 0.0001 && abs(dSat) < 0.0001 && abs(dLum) < 0.0001 {
		return rgb
	}

	h2 := mod(hDeg+dHue*chromaGate+360.0, 360.0)
	s2 := clamp01(sat * max(1.0+dSat*chromaGate, 0.0))
	l2 := clamp01(lum + dLum*0.28*chromaGate*(1.0-abs(2.0*lum-1.0)*0.65))

	c := (1.0 - abs(2.0*l2-1.0)) * s2
	hp := h2 / 60.0
	x := c * (1.0 - abs(mod(hp, 2.0)-1.0))
	m := l2 - 0.5*c

	var r1 vec3
	if hp < 1.0 {
		r1 = vec3(c, x, 0.0)
	} else if hp < 2.0 {
		r1 = vec3(x, c, 0.0)
	} else if hp < 3.0 {
		r1 = vec3(0.0, c, x)
	} else if hp < 4.0 {
		r1 = vec3(0.0, x, c)
	} else if hp < 5.0 {
		r1 = vec3(x, 0.0, c)
	} else {
		r1 = vec3(c, 0.0, x)
	}
	return clamp(r1+vec3(m), vec3(0.0), vec3(1.0))
}

func sampleUnpremulLuma(uvPx vec2, sz vec2) float {
	clamped := clamp(uvPx, vec2(0.5), max(sz-vec2(0.5), vec2(0.5)))
	s := image0Sample(clamped)
	if s.a <= 0.0001 {
		return 0.0
	}
	rgb := clamp(s.rgb/s.a, vec3(0.0), vec3(1.0))
	return dot(rgb, vec3(0.2126, 0.7152, 0.0722))
}

func gradeColor(rgb vec3) vec3 {
	// 1. sRGB -> Linear (unclamped above 1.0 so Exposure/WB preserve highlight color ratios)
	lin := vec3(
		pow(clamp01(rgb.r), 2.2),
		pow(clamp01(rgb.g), 2.2),
		pow(clamp01(rgb.b), 2.2),
	)

	// 2. Photographic Exposure (2^EV)
	gain := exp2(Exposure)
	lin = lin * gain

	// 3. Luminance-balanced Warmth & Green-Magenta Tint
	w := Warmth / 50.0
	lin.r = lin.r * (1.0 + 0.24*w)
	lin.g = lin.g * (1.0 + 0.02*w)
	lin.b = lin.b * (1.0 - 0.26*w)

	t := Tint / 50.0
	lin.r = lin.r * (1.0 + 0.10*t)
	lin.g = lin.g * (1.0 - 0.18*t)
	lin.b = lin.b * (1.0 + 0.10*t)

	lin = max(lin, vec3(0.0))

	// 4. Linear -> Extended sRGB (>= 0)
	sr := pow(lin.r, 1.0/2.2)
	sg := pow(lin.g, 1.0/2.2)
	sb := pow(lin.b, 1.0/2.2)

	// 5. Ratio-preserving Highlights / Shadows / Whites / Blacks + filmic soft-shoulder rolloff
	if abs(Shadows) > 0.01 || abs(Highlights) > 0.01 || abs(Whites) > 0.01 || abs(Blacks) > 0.01 {
		lum := 0.2126*sr + 0.7152*sg + 0.0722*sb
		lum01 := clamp01(lum)
		invLum := 1.0 - lum01
		shDelta := (Shadows / 50.0) * 0.28 * (invLum * invLum) * (1.0 - lum01*0.35)

		lumCap := clamp(lum, 0.0, 2.5)
		hiZone := smoothstep(0.28, 1.05, min(lumCap, 2.0))
		hiScale := 0.28
		if Highlights < 0.0 {
			hiScale = 0.28 + 0.36*max(lumCap-0.85, 0.0)
		}
		hiDelta := (Highlights / 50.0) * hiScale * hiZone

		whDelta := (Whites / 50.0) * 0.22 * smoothstep(0.50, 1.00, lum01)
		bkBase := 1.0 - smoothstep(0.0, 0.42, lum01)
		bkDelta := (Blacks / 50.0) * 0.16 * (bkBase * bkBase)

		td := shDelta + hiDelta + whDelta + bkDelta
		if abs(td) > 0.00001 {
			targetLum := max(lum+td, 0.0)
			ratioMix := smoothstep(0.02, 0.18, lum)
			ratio := targetLum / max(lum, 0.001)
			sr = max(mix(sr+td, sr*ratio, ratioMix), 0.0)
			sg = max(mix(sg+td, sg*ratio, ratioMix), 0.0)
			sb = max(mix(sb+td, sb*ratio, ratioMix), 0.0)
		}
	}

	maxPost := max(sr, max(sg, sb))
	if maxPost > 0.96 {
		excess := maxPost - 0.96
		rolled := 0.96 + 0.04*(excess/(excess+0.08))
		scaleOver := rolled / maxPost
		sr = sr * scaleOver
		sg = sg * scaleOver
		sb = sb * scaleOver
	}
	sr = clamp01(sr)
	sg = clamp01(sg)
	sb = clamp01(sb)

	// 6. Atmospheric Dehaze
	if abs(Dehaze) > 0.05 {
		dh := Dehaze / 50.0
		if dh > 0.0 {
			minCh := min(sr, min(sg, sb))
			veil := minCh * 0.36 * dh
			invT := 1.0 / max(1.0-veil, 0.35)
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

	// 7. Smooth Sigmoidal S-Curve Contrast
	if abs(Contrast) > 0.05 {
		cNorm := clamp(Contrast/50.0, -1.0, 1.0)
		sr = evalSCurve(sr, cNorm)
		sg = evalSCurve(sg, cNorm)
		sb = evalSCurve(sb, cNorm)
	}

	// 8. Monotone Cubic Spline Tone Curves (256x1 LUT in image1)
	if HasCurve > 0.5 {
		sr = image1Sample(vec2(sr*255.0+0.5, 0.5)).r
		sg = image1Sample(vec2(sg*255.0+0.5, 0.5)).g
		sb = image1Sample(vec2(sb*255.0+0.5, 0.5)).b
	}

	// 9. 6-Band HSL Color Mixer
	if HasHSL > 0.5 {
		mixed := evalHSL6(vec3(sr, sg, sb))
		sr = mixed.r
		sg = mixed.g
		sb = mixed.b
	}

	// 10. Smart Vibrance
	if abs(Vibrance) > 0.05 {
		maxC := max(sr, max(sg, sb))
		minC := min(sr, min(sg, sb))
		vibBoost := (Vibrance / 50.0) * 0.75 * (1.0 - (maxC - minC))
		lumV := 0.2126*sr + 0.7152*sg + 0.0722*sb
		sr = clamp01(lumV + (sr-lumV)*(1.0+vibBoost))
		sg = clamp01(lumV + (sg-lumV)*(1.0+vibBoost))
		sb = clamp01(lumV + (sb-lumV)*(1.0+vibBoost))
	}

	// 11. Perceptual Rec.709 Saturation
	if abs(Saturation) > 0.05 {
		sat := 1.0 + (Saturation / 50.0)
		lum2 := 0.2126*sr + 0.7152*sg + 0.0722*sb
		sr = clamp01(lum2 + (sr-lum2)*sat)
		sg = clamp01(lum2 + (sg-lum2)*sat)
		sb = clamp01(lum2 + (sb-lum2)*sat)
	}
	return vec3(sr, sg, sb)
}

func mapPosToSrcPx(pDIP vec2, rs vec2, sz vec2) vec3 {
	uv := pDIP / rs

	// Map viewport UV into active crop sub-rect of the full oriented image
	su := CropOrigin.x + uv.x*CropSize.x
	sv := CropOrigin.y + uv.y*CropSize.y

	// Apply precomputed 3x3 Homography (Straighten ±45° + Vertical/Horizontal Perspective + Zero-Black-Corner AutoZoom)
	if HasHomog > 0.5 && !(ShowOriginal > 0.5 && CropSize.x > 0.999 && CropSize.y > 0.999) {
		pt := vec3(su, sv, 1.0)
		w := max(dot(Homog2, pt), 0.00001)
		su = dot(Homog0, pt) / w
		sv = dot(Homog1, pt) / w
	}

	valid := 1.0
	if su < 0.0 || su > 1.0 || sv < 0.0 || sv > 1.0 {
		valid = 0.0
	}

	// Mirror in oriented display space before inverse 90-deg rotation
	if FlipH > 0.5 {
		su = 1.0 - su
	}
	if FlipV > 0.5 {
		sv = 1.0 - sv
	}

	// Map oriented UV back to raw source texture UV via inverse discrete 90-degree rotation
	srcU := su
	srcV := sv
	if RotSteps > 0.5 && RotSteps < 1.5 {
		srcU = sv
		srcV = 1.0 - su
	} else if RotSteps >= 1.5 && RotSteps < 2.5 {
		srcU = 1.0 - su
		srcV = 1.0 - sv
	} else if RotSteps >= 2.5 {
		srcU = 1.0 - sv
		srcV = su
	}

	return vec3(srcU*sz.x, srcV*sz.y, valid)
}

// sampleCatmullRom9 evaluates an exact 4x4 Catmull-Rom bicubic filter using 9 hardware-bilinear
// texture fetches plus a soft 2x2 neighborhood anti-ringing clamp for crisp detail without halos.
func sampleCatmullRom9(px vec2, sz vec2) vec4 {
	minB := vec2(0.5)
	maxB := max(sz-vec2(0.5), vec2(0.5))
	tc := px - vec2(0.5)
	base := floor(tc)
	f := tc - base
	f2 := f * f
	f3 := f2 * f

	w0 := -0.5*f3 + f2 - 0.5*f
	w1 := 1.5*f3 - 2.5*f2 + vec2(1.0)
	w2 := -1.5*f3 + 2.0*f2 + 0.5*f
	w3 := 0.5*f3 - 0.5*f2

	w12 := w1 + w2
	p0 := clamp(base-vec2(0.5), minB, maxB)
	p12 := clamp(base+vec2(0.5)+w2/max(w12, vec2(0.0001)), minB, maxB)
	p3 := clamp(base+vec2(2.5), minB, maxB)

	r0 := image0Sample(vec2(p0.x, p0.y))*w0.x + image0Sample(vec2(p12.x, p0.y))*w12.x + image0Sample(vec2(p3.x, p0.y))*w3.x
	r12 := image0Sample(vec2(p0.x, p12.y))*w0.x + image0Sample(vec2(p12.x, p12.y))*w12.x + image0Sample(vec2(p3.x, p12.y))*w3.x
	r3 := image0Sample(vec2(p0.x, p3.y))*w0.x + image0Sample(vec2(p12.x, p3.y))*w12.x + image0Sample(vec2(p3.x, p3.y))*w3.x
	acc := r0*w0.y + r12*w12.y + r3*w3.y

	maxIdx := max(sz-vec2(1.0), vec2(0.0))
	i0 := clamp(base, vec2(0.0), maxIdx)
	i1 := clamp(base+vec2(1.0), vec2(0.0), maxIdx)
	t00 := image0At(vec2(i0.x, i0.y))
	t10 := image0At(vec2(i1.x, i0.y))
	t01 := image0At(vec2(i0.x, i1.y))
	t11 := image0At(vec2(i1.x, i1.y))
	lo4 := min(min(t00, t10), min(t01, t11))
	hi4 := max(max(t00, t10), max(t01, t11))

	res := mix(clamp(acc, lo4, hi4), clamp(acc, vec4(0.0), vec4(1.0)), 0.18)
	res.a = clamp(res.a, 0.0, 1.0)
	res.rgb = clamp(res.rgb, vec3(0.0), vec3(res.a))
	return res
}

// sampleDownscale16 evaluates an anisotropic 4x4 Catmull-Rom / Lanczos-2 footprint filter
// along the physical screen pixel Jacobian vectors (dxPx, dyPx), preserving micro-contrast
// during Fit / zoomed-out viewing without skipping source texels or aliasing.
func sampleDownscale16(px vec2, dxPx vec2, dyPx vec2, sz vec2) vec4 {
	minB := vec2(0.5)
	maxB := max(sz-vec2(0.5), vec2(0.5))

	y0 := px - 0.75*dyPx
	y1 := px - 0.25*dyPx
	y2 := px + 0.25*dyPx
	y3 := px + 0.75*dyPx

	xFar := 0.75 * dxPx
	xNear := 0.25 * dxPx

	c00 := image0Sample(clamp(y0-xFar, minB, maxB))
	c10 := image0Sample(clamp(y0-xNear, minB, maxB))
	c20 := image0Sample(clamp(y0+xNear, minB, maxB))
	c30 := image0Sample(clamp(y0+xFar, minB, maxB))

	c01 := image0Sample(clamp(y1-xFar, minB, maxB))
	c11 := image0Sample(clamp(y1-xNear, minB, maxB))
	c21 := image0Sample(clamp(y1+xNear, minB, maxB))
	c31 := image0Sample(clamp(y1+xFar, minB, maxB))

	c02 := image0Sample(clamp(y2-xFar, minB, maxB))
	c12 := image0Sample(clamp(y2-xNear, minB, maxB))
	c22 := image0Sample(clamp(y2+xNear, minB, maxB))
	c32 := image0Sample(clamp(y2+xFar, minB, maxB))

	c03 := image0Sample(clamp(y3-xFar, minB, maxB))
	c13 := image0Sample(clamp(y3-xNear, minB, maxB))
	c23 := image0Sample(clamp(y3+xNear, minB, maxB))
	c33 := image0Sample(clamp(y3+xFar, minB, maxB))

	r0 := -0.0625*(c00+c30) + 0.5625*(c10+c20)
	r1 := -0.0625*(c01+c31) + 0.5625*(c11+c21)
	r2 := -0.0625*(c02+c32) + 0.5625*(c12+c22)
	r3 := -0.0625*(c03+c33) + 0.5625*(c13+c23)
	acc := -0.0625*(r0+r3) + 0.5625*(r1+r2)

	lo4 := min(min(c11, c21), min(c12, c22))
	hi4 := max(max(c11, c21), max(c12, c22))
	res := mix(clamp(acc, lo4, hi4), clamp(acc, vec4(0.0), vec4(1.0)), 0.20)
	res.a = clamp(res.a, 0.0, 1.0)
	res.rgb = clamp(res.rgb, vec3(0.0), vec3(res.a))
	return res
}

func Fragment(dst vec4, pos vec2) vec4 {
	rs := rectSize()
	if rs.x <= 0.0 || rs.y <= 0.0 {
		return vec4(0.0)
	}
	uv := pos / rs
	isOrig := ShowOriginal > 0.5 || (SplitCompare > 0.5 && uv.x < SplitPos)

	sz := image0Size()
	m0 := mapPosToSrcPx(pos, rs, sz)
	if m0.z < 0.5 {
		return vec4(0.0)
	}
	px := m0.xy

	var c vec4
	if HQResample > 0.5 {
		stepDIP := 1.0 / max(pixelScale(), 1.0)
		dxPx := mapPosToSrcPx(pos+vec2(stepDIP, 0.0), rs, sz).xy - px
		dyPx := mapPosToSrcPx(pos+vec2(0.0, stepDIP), rs, sz).xy - px
		lenX := length(dxPx)
		lenY := length(dyPx)
		maxFoot := max(lenX, lenY)
		fracPx := px - floor(px)

		if Pixelated > 0.5 {
			if maxFoot <= 1.05 {
				c = image0At(clamp(floor(px), vec2(0.0), max(sz-vec2(1.0), vec2(0.0))))
			} else {
				c = sampleDownscale16(px, dxPx, dyPx, sz)
			}
		} else if HasHomog < 0.5 && abs(lenX-1.0) < 0.015 && abs(lenY-1.0) < 0.015 && abs(fracPx.x-0.5) < 0.02 && abs(fracPx.y-0.5) < 0.02 {
			c = image0At(clamp(floor(px), vec2(0.0), max(sz-vec2(1.0), vec2(0.0))))
		} else if maxFoot <= 1.25 {
			c = sampleCatmullRom9(px, sz)
		} else if maxFoot >= 1.75 {
			c = sampleDownscale16(px, dxPx, dyPx, sz)
		} else {
			blend := smoothstep(1.25, 1.75, maxFoot)
			c = mix(sampleCatmullRom9(px, sz), sampleDownscale16(px, dxPx, dyPx, sz), blend)
		}
	} else if Pixelated > 0.5 {
		c = image0At(floor(px))
	} else {
		c = image0Sample(px)
	}

	if c.a <= 0.0001 {
		return vec4(0.0)
	}

	if isOrig {
		return c
	}

	rgb := clamp(c.rgb/c.a, vec3(0.0), vec3(1.0))

	if SkipColorGrade < 0.5 {
		// Spatial Detail (Clarity & Sharpness) sampled in source-texel coordinates matching RenderEdited
		if Sharpness > 0.05 || abs(Clarity) > 0.05 {
			lum0 := dot(rgb, vec3(0.2126, 0.7152, 0.0722))
			detDelta := 0.0
			if Sharpness > 0.05 {
				lL := sampleUnpremulLuma(px+vec2(-1.0, 0.0), sz)
				lR := sampleUnpremulLuma(px+vec2(1.0, 0.0), sz)
				lT := sampleUnpremulLuma(px+vec2(0.0, -1.0), sz)
				lB := sampleUnpremulLuma(px+vec2(0.0, 1.0), sz)
				hp := lum0 - 0.25*(lL+lR+lT+lB)
				core := smoothstep(0.006, 0.032, abs(hp))
				haloGuard := 1.0 - 0.55*smoothstep(0.85, 1.0, lum0)
				detDelta = detDelta + hp*(Sharpness/100.0)*1.35*core*haloGuard
			}
			if abs(Clarity) > 0.05 {
				rClar := clamp(min(sz.x, sz.y)*0.006, 1.5, 10.0)
				lTL := sampleUnpremulLuma(px+vec2(-rClar, -rClar), sz)
				lTR := sampleUnpremulLuma(px+vec2(rClar, -rClar), sz)
				lBL := sampleUnpremulLuma(px+vec2(-rClar, rClar), sz)
				lBR := sampleUnpremulLuma(px+vec2(rClar, rClar), sz)
				lumDiag := 0.25 * (lTL + lTR + lBL + lBR)
				midMask := 4.0 * lum0 * (1.0 - lum0)
				detDelta = detDelta + (lum0-lumDiag)*(Clarity/50.0)*0.72*midMask
			}
			rgb = clamp(rgb+vec3(detDelta), vec3(0.0), vec3(1.0))
		}

		rgb = gradeColor(rgb)

		if abs(Vignette) > 0.05 {
			vDist := length((uv - vec2(0.5)) * 2.0)
			falloff := smoothstep(0.42, 1.42, vDist)
			amount := (Vignette / 50.0) * 0.65 * falloff
			if amount < 0.0 {
				rgb = rgb * clamp01(1.0+amount)
			} else {
				rgb = clamp(rgb+(vec3(1.0)-rgb)*(amount*0.75), vec3(0.0), vec3(1.0))
			}
		}
	}

	// Live Darkroom Clipping Warning Overlay (J shortcut): Coral Red for blown highlights, Ice Blue for crushed blacks
	if ShowClipping > 0.5 {
		lumFinal := dot(rgb, vec3(0.2126, 0.7152, 0.0722))
		maxCh := max(rgb.r, max(rgb.g, rgb.b))
		stripe := step(0.5, mod(floor((pos.x+pos.y)*0.25), 2.0))
		if lumFinal >= 0.988 || maxCh >= 0.996 {
			warnHi := mix(vec3(0.98, 0.28, 0.28), vec3(1.0, 0.52, 0.45), stripe)
			rgb = mix(rgb, warnHi, 0.82)
		} else if lumFinal <= 0.012 {
			warnLo := mix(vec3(0.18, 0.56, 0.98), vec3(0.42, 0.76, 1.0), stripe)
			rgb = mix(rgb, warnLo, 0.82)
		}
	}

	return vec4(rgb*c.a, c.a)
}
`

var (
	gradeShaderOnce sync.Once
	gradeShader     *shader.Shader
	uExposure       shader.Uniform
	uContrast       shader.Uniform
	uHighlights     shader.Uniform
	uShadows        shader.Uniform
	uWhites         shader.Uniform
	uBlacks         shader.Uniform
	uWarmth         shader.Uniform
	uTint           shader.Uniform
	uVibrance       shader.Uniform
	uSaturation     shader.Uniform
	uClarity        shader.Uniform
	uDehaze         shader.Uniform
	uSharpness      shader.Uniform
	uVignette       shader.Uniform
	uHasCurve       shader.Uniform
	uHasHSL         shader.Uniform
	uHSL0           shader.Uniform
	uHSL1           shader.Uniform
	uHSL2           shader.Uniform
	uHSL3           shader.Uniform
	uHSL4           shader.Uniform
	uHSL5           shader.Uniform
	uSkipColorGrade shader.Uniform
	uHasHomog       shader.Uniform
	uHomog0         shader.Uniform
	uHomog1         shader.Uniform
	uHomog2         shader.Uniform
	uRotSteps       shader.Uniform
	uFlipH          shader.Uniform
	uFlipV          shader.Uniform
	uCropOrigin     shader.Uniform
	uCropSize       shader.Uniform
	uPixelated      shader.Uniform
	uHQResample     shader.Uniform
	uShowOriginal   shader.Uniform
	uSplitCompare   shader.Uniform
	uSplitPos       shader.Uniform
	uShowClipping   shader.Uniform

	warmupDummyOnce sync.Once
	warmupDummyBmp  *ui.Bitmap
)

func ensureGradeShader() {
	gradeShaderOnce.Do(func() {
		gradeShader = shader.MustCompile(gradeShaderSrc)
		uExposure = gradeShader.Uniform("Exposure")
		uContrast = gradeShader.Uniform("Contrast")
		uHighlights = gradeShader.Uniform("Highlights")
		uShadows = gradeShader.Uniform("Shadows")
		uWhites = gradeShader.Uniform("Whites")
		uBlacks = gradeShader.Uniform("Blacks")
		uWarmth = gradeShader.Uniform("Warmth")
		uTint = gradeShader.Uniform("Tint")
		uVibrance = gradeShader.Uniform("Vibrance")
		uSaturation = gradeShader.Uniform("Saturation")
		uClarity = gradeShader.Uniform("Clarity")
		uDehaze = gradeShader.Uniform("Dehaze")
		uSharpness = gradeShader.Uniform("Sharpness")
		uVignette = gradeShader.Uniform("Vignette")
		uHasCurve = gradeShader.Uniform("HasCurve")
		uHasHSL = gradeShader.Uniform("HasHSL")
		uHSL0 = gradeShader.Uniform("HSL0")
		uHSL1 = gradeShader.Uniform("HSL1")
		uHSL2 = gradeShader.Uniform("HSL2")
		uHSL3 = gradeShader.Uniform("HSL3")
		uHSL4 = gradeShader.Uniform("HSL4")
		uHSL5 = gradeShader.Uniform("HSL5")
		uSkipColorGrade = gradeShader.Uniform("SkipColorGrade")
		uHasHomog = gradeShader.Uniform("HasHomog")
		uHomog0 = gradeShader.Uniform("Homog0")
		uHomog1 = gradeShader.Uniform("Homog1")
		uHomog2 = gradeShader.Uniform("Homog2")
		uRotSteps = gradeShader.Uniform("RotSteps")
		uFlipH = gradeShader.Uniform("FlipH")
		uFlipV = gradeShader.Uniform("FlipV")
		uCropOrigin = gradeShader.Uniform("CropOrigin")
		uCropSize = gradeShader.Uniform("CropSize")
		uPixelated = gradeShader.Uniform("Pixelated")
		uHQResample = gradeShader.Uniform("HQResample")
		uShowOriginal = gradeShader.Uniform("ShowOriginal")
		uSplitCompare = gradeShader.Uniform("SplitCompare")
		uSplitPos = gradeShader.Uniform("SplitPos")
		uShowClipping = gradeShader.Uniform("ShowClipping")
	})
}

// PrecompileShaders compiles the Kage grading AST/HLSL off the main startup path.
func PrecompileShaders() {
	ensureGradeShader()
}

// GPUGrader holds pre-allocated zero-allocation uniform Values and a cached 256x1 Curve LUT texture.
type GPUGrader struct {
	vals       *shader.Values
	ShowClip   bool // Toggled via J shortcut or Histogram clipping indicators
	curveBmp   *ui.Bitmap
	curveValid bool
	lastMaster CurveChannel
	lastR      CurveChannel
	lastG      CurveChannel
	lastB      CurveChannel
}

// NewGPUGrader creates a reusable GPU shader uniform buffer (lazily initialized on first shader draw).
func NewGPUGrader() *GPUGrader {
	return &GPUGrader{}
}

func (g *GPUGrader) ensureVals() *shader.Values {
	ensureGradeShader()
	if g.vals == nil {
		g.vals = gradeShader.NewValues()
	}
	return g.vals
}

func (g *GPUGrader) ensureCurveBitmap(rec Recipe) *ui.Bitmap {
	if !rec.HasCurveEdits() {
		return nil
	}
	if g.curveValid && g.curveBmp != nil &&
		g.lastMaster.EqualApprox(rec.CurveMaster) &&
		g.lastR.EqualApprox(rec.CurveR) &&
		g.lastG.EqualApprox(rec.CurveG) &&
		g.lastB.EqualApprox(rec.CurveB) {
		return g.curveBmp
	}
	g.curveBmp = ui.NewBitmap(BuildCurveLUTImage(rec))
	g.lastMaster = rec.CurveMaster
	g.lastR = rec.CurveR
	g.lastG = rec.CurveG
	g.lastB = rec.CurveB
	g.curveValid = true
	return g.curveBmp
}

// WarmupGPU triggers a 1x1 transparent draw on accelerated backends so D3D11/Metal/OpenGL compiles
// the native pixel shader during post-startup idle time instead of on the first slider/dial drag.
func (g *GPUGrader) WarmupGPU(p *ui.Painter) {
	if !p.Accelerated() {
		return
	}
	warmupDummyOnce.Do(func() {
		warmupDummyBmp = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
	})
	vals := g.ensureVals()
	vals.
		Vec2(uCropOrigin, -2, -2).
		Vec2(uCropSize, 1, 1).
		Float(uShowOriginal, 1)
	gradeShader.Draw(p, ui.Rect{X: 0, Y: 0, W: 1, H: 1}, shader.Options{
		Values: vals,
		Images: [4]*ui.Bitmap{warmupDummyBmp, warmupDummyBmp},
	})
}

// PopulateShaderInputs configures uniform Values and optional Curve LUT bitmap identically for runtime & parity tests.
func (g *GPUGrader) PopulateShaderInputs(
	bmp *ui.Bitmap,
	rawW, rawH int,
	recipe Recipe,
	rotation90 int,
	pixelated bool,
	showOriginal bool,
	crop CropRect,
) (*shader.Shader, *shader.Values, [4]*ui.Bitmap) {
	rot := ((rotation90 % 360) + 360) % 360
	ow, oh := float64(max(rawW, 1)), float64(max(rawH, 1))
	if rot == 90 || rot == 270 {
		ow, oh = oh, ow
	}
	fullAspect := ow / oh
	crop.Clamp()

	hasColor := !showOriginal && recipe.HasColorEdits()
	hasWarp := !(showOriginal && crop.IsFull()) &&
		(math.Abs(recipe.StraightenDeg) > 0.005 || recipe.HasPerspectiveEdits())

	h0, h1, h2, _ := BuildUVHomography(recipe.StraightenDeg, recipe.PerspectiveV, recipe.PerspectiveH, fullAspect)

	var skipGradeFlag, homogFlag, curveFlag, hslFlag, pixFlag, origFlag, splitFlag, flipHFlag, flipVFlag, clipFlag float32
	if !hasColor {
		skipGradeFlag = 1
	}
	if hasWarp {
		homogFlag = 1
	}
	var curveBmp *ui.Bitmap
	if hasColor && recipe.HasCurveEdits() {
		curveBmp = g.ensureCurveBitmap(recipe)
		if curveBmp != nil {
			curveFlag = 1
		}
	}
	if hasColor && recipe.HasHSLEdits() {
		hslFlag = 1
	}
	if pixelated {
		pixFlag = 1
	}
	if showOriginal {
		origFlag = 1
	}
	if recipe.SplitCompare && !showOriginal {
		splitFlag = 1
	}
	if recipe.FlipH {
		flipHFlag = 1
	}
	if recipe.FlipV {
		flipVFlag = 1
	}
	if g.ShowClip && !showOriginal {
		clipFlag = 1
	}

	rotSteps := float32(rot / 90)
	vals := g.ensureVals()
	vals.
		Float(uExposure, float32(recipe.Exposure)).
		Float(uContrast, float32(recipe.Contrast)).
		Float(uHighlights, float32(recipe.Highlights)).
		Float(uShadows, float32(recipe.Shadows)).
		Float(uWhites, float32(recipe.Whites)).
		Float(uBlacks, float32(recipe.Blacks)).
		Float(uWarmth, float32(recipe.Warmth)).
		Float(uTint, float32(recipe.Tint)).
		Float(uVibrance, float32(recipe.Vibrance)).
		Float(uSaturation, float32(recipe.Saturation)).
		Float(uClarity, float32(recipe.Clarity)).
		Float(uDehaze, float32(recipe.Dehaze)).
		Float(uSharpness, float32(recipe.Sharpness)).
		Float(uVignette, float32(recipe.Vignette)).
		Float(uHasCurve, curveFlag).
		Float(uHasHSL, hslFlag).
		Vec3(uHSL0, float32(recipe.HSL[0].Hue), float32(recipe.HSL[0].Sat), float32(recipe.HSL[0].Lum)).
		Vec3(uHSL1, float32(recipe.HSL[1].Hue), float32(recipe.HSL[1].Sat), float32(recipe.HSL[1].Lum)).
		Vec3(uHSL2, float32(recipe.HSL[2].Hue), float32(recipe.HSL[2].Sat), float32(recipe.HSL[2].Lum)).
		Vec3(uHSL3, float32(recipe.HSL[3].Hue), float32(recipe.HSL[3].Sat), float32(recipe.HSL[3].Lum)).
		Vec3(uHSL4, float32(recipe.HSL[4].Hue), float32(recipe.HSL[4].Sat), float32(recipe.HSL[4].Lum)).
		Vec3(uHSL5, float32(recipe.HSL[5].Hue), float32(recipe.HSL[5].Sat), float32(recipe.HSL[5].Lum)).
		Float(uSkipColorGrade, skipGradeFlag).
		Float(uHasHomog, homogFlag).
		Vec3(uHomog0, float32(h0[0]), float32(h0[1]), float32(h0[2])).
		Vec3(uHomog1, float32(h1[0]), float32(h1[1]), float32(h1[2])).
		Vec3(uHomog2, float32(h2[0]), float32(h2[1]), float32(h2[2])).
		Float(uRotSteps, rotSteps).
		Float(uFlipH, flipHFlag).
		Float(uFlipV, flipVFlag).
		Vec2(uCropOrigin, float32(crop.Left), float32(crop.Top)).
		Vec2(uCropSize, float32(crop.Width()), float32(crop.Height())).
		Float(uPixelated, pixFlag).
		Float(uHQResample, 0).
		Float(uShowOriginal, origFlag).
		Float(uSplitCompare, splitFlag).
		Float(uSplitPos, float32(recipe.SplitPos)).
		Float(uShowClipping, clipFlag)

	return gradeShader, vals, [4]*ui.Bitmap{bmp, curveBmp}
}

// SetHQResample toggles GPU Catmull-Rom bicubic / 16-tap area prefiltering on vals.
func SetHQResample(vals *shader.Values, enabled bool) {
	ensureGradeShader()
	if vals == nil {
		return
	}
	if enabled {
		vals.Float(uHQResample, 1)
	} else {
		vals.Float(uHQResample, 0)
	}
}

// DrawBitmap renders bmp into dst. On GPU-accelerated backends, viewing at >=20% physical scale
// (shrink <= 5x) as well as any edited/cropped/pixelated state runs through the high-sharpness
// Catmull-Rom bicubic / 16-tap footprint-filtered shader so Fit and zoomed views stay razor-sharp;
// extreme zoom-out thumbnails (shrink > 5x) when unedited route through MyGo's mipmapped quad path.
func (g *GPUGrader) DrawBitmap(
	p *ui.Painter,
	dst ui.Rect,
	bmp *ui.Bitmap,
	rawW, rawH int,
	recipe Recipe,
	rotation90 int,
	pixelated bool,
	showOriginal bool,
	applyCrop bool,
) {
	if bmp == nil || dst.W <= 0 || dst.H <= 0 {
		return
	}

	rot := ((rotation90 % 360) + 360) % 360
	ow, oh := float64(max(rawW, 1)), float64(max(rawH, 1))
	if rot == 90 || rot == 270 {
		ow, oh = oh, ow
	}
	fullAspect := ow / oh

	crop := recipe.EffectiveCropBase()
	if applyCrop {
		crop = recipe.Crop
	}
	crop.Clamp()

	hasColor := !showOriginal && recipe.HasColorEdits()
	hasWarp := !(showOriginal && crop.IsFull()) &&
		(math.Abs(recipe.StraightenDeg) > 0.005 || recipe.HasPerspectiveEdits())
	showClip := g.ShowClip && !showOriginal

	dpiScale := float64(max(p.Scale(), 1.0))
	physW := max(float64(dst.W)*dpiScale, 1.0)
	physH := max(float64(dst.H)*dpiScale, 1.0)
	shrink := max((ow*crop.Width())/physW, (oh*crop.Height())/physH)

	// Non-accelerated software fallback OR unedited extreme zoom-out (>5x shrink, multi-level mipmap):
	if !p.Accelerated() || (!hasColor && !hasWarp && !pixelated && !showClip && crop.IsFull() && shrink > 5.0) {
		if !p.Accelerated() {
			fullW := dst.W / float32(crop.Width())
			fullH := dst.H / float32(crop.Height())
			fullX := dst.X - float32(crop.Left)*fullW
			fullY := dst.Y - float32(crop.Top)*fullH
			cx := fullX + fullW/2
			cy := fullY + fullH/2

			unrotW, unrotH := fullW, fullH
			if rot == 90 || rot == 270 {
				unrotW, unrotH = fullH, fullW
			}
			unrotRect := ui.Rect{X: cx - unrotW/2, Y: cy - unrotH/2, W: unrotW, H: unrotH}

			sx, sy := float32(1.0), float32(1.0)
			if recipe.FlipH {
				sx = -1.0
			}
			if recipe.FlipV {
				sy = -1.0
			}
			xform := ui.Rotation(float32(rot)).Then(ui.Scaling(sx, sy))
			if !showOriginal && math.Abs(recipe.StraightenDeg) > 0.01 {
				zoom := float32(StraightenZoom(recipe.StraightenDeg, fullAspect))
				xform = xform.Then(ui.Rotation(float32(recipe.StraightenDeg))).Then(ui.Scaling(zoom, zoom))
			}
			p.Clip(dst, 0, func() {
				p.Transform(xform, cx, cy, func() {
					p.Image(bmp, unrotRect, ui.FillBox)
				})
			})
			return
		}

		if rot == 0 && !recipe.FlipH && !recipe.FlipV {
			p.Image(bmp, dst, ui.FillBox)
			return
		}
		cx := dst.X + dst.W*0.5
		cy := dst.Y + dst.H*0.5
		unrotW, unrotH := dst.W, dst.H
		if rot == 90 || rot == 270 {
			unrotW, unrotH = dst.H, dst.W
		}
		unrotRect := ui.Rect{X: cx - unrotW*0.5, Y: cy - unrotH*0.5, W: unrotW, H: unrotH}
		sx, sy := float32(1.0), float32(1.0)
		if recipe.FlipH {
			sx = -1.0
		}
		if recipe.FlipV {
			sy = -1.0
		}
		xform := ui.Rotation(float32(rot)).Then(ui.Scaling(sx, sy))
		p.Transform(xform, cx, cy, func() {
			p.Image(bmp, unrotRect, ui.FillBox)
		})
		return
	}

	sh, vals, imgs := g.PopulateShaderInputs(bmp, rawW, rawH, recipe, rotation90, pixelated, showOriginal, crop)
	vals.Float(uHQResample, 1)
	sh.Draw(p, dst, shader.Options{
		Values: vals,
		Images: imgs,
	})
}
