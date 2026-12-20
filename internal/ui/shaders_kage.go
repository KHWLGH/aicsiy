//go:build !aicsiy_precompiled_shaders

package ui

import (
	"sync"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

type uiShaderValues = shader.Values

// alphaGridShaderSrc renders a crisp, subtle transparency checkerboard strictly inside an image's
// display bounds (never across the outer stage margin!) in a single 120Hz GPU pass.
const alphaGridShaderSrc = `package main

var CellSize float
var Light float

func Fragment(dst vec4, pos vec2) vec4 {
	cs := max(CellSize, 4.0)
	cx := floor(pos.x / cs)
	cy := floor(pos.y / cs)
	odd := mod(cx+cy, 2.0)
	var c0 vec3
	var c1 vec3
	if Light > 0.5 {
		c0 = vec3(0.976, 0.980, 0.984)
		c1 = vec3(0.886, 0.892, 0.900)
	} else {
		c0 = vec3(0.132, 0.132, 0.135)
		c1 = vec3(0.172, 0.172, 0.176)
	}
	col := mix(c0, c1, step(0.5, odd))
	return vec4(col, 1.0)
}
`

// fluentAcrylicShaderSrc renders genuine Windows 11 Fluent 2 Acrylic in a single GPU pass:
//  1. Hardware Gaussian-blurred backdrop (BackdropBlur)
//  2. Saturation boost to counteract Gaussian color averaging
//  3. WinUI Exclusion lift (gives darkroom/shadow surfaces tactile frosted depth)
//  4. True W3C Luminosity blend (SetLum preserving backdrop hue & chroma while pinning brightness)
//  5. Low-opacity Surface Tint + subtle vertical ambient catchlight sheen
//  6. Seamless 1:1 physical-pixel monochrome frosted acrylic micro-grain
//  7. Fluent 2 directional 1px specular bevel rim for floating overlays
//  8. Clean premultiplied-alpha un-premultiplication over Windows 11 Mica / macOS Vibrancy
const fluentAcrylicShaderSrc = `package main

var Radius float
var TintR float
var TintG float
var TintB float
var LumTarget float
var LumOpacity float
var TintOpacity float
var SatBoost float
var Exclusion float
var NoiseAmt float
var SheenAmt float
var RimMode float
var HasOSMat float
var RootVeil float
var MicaAlpha float
var AccentR float
var AccentG float
var AccentB float

func acrylicClipColor(c vec3) vec3 {
	l := dot(c, vec3(0.2126, 0.7152, 0.0722))
	n := min(c.r, min(c.g, c.b))
	x := max(c.r, max(c.g, c.b))
	if n < 0.0 {
		c = vec3(l) + ((c - vec3(l)) * l) / max(l - n, 0.0001)
	}
	if x > 1.0 {
		c = vec3(l) + ((c - vec3(l)) * (1.0 - l)) / max(x - l, 0.0001)
	}
	return clamp(c, vec3(0.0), vec3(1.0))
}

func acrylicSetLum(c vec3, l float) vec3 {
	d := l - dot(c, vec3(0.2126, 0.7152, 0.0722))
	return acrylicClipColor(c + vec3(d))
}

func acrylicNoise(px vec2) float {
	p3 := fract(vec3(px.x, px.y, px.x) * vec3(0.1031, 0.1030, 0.0973))
	p3 = p3 + vec3(dot(p3, vec3(p3.y, p3.z, p3.x) + vec3(33.33)))
	return fract((p3.x + p3.y) * p3.z) - 0.5
}

func Fragment(dst vec4, pos vec2) vec4 {
	rs := rectSize()
	tintCol := vec3(TintR, TintG, TintB)

	bg := backdropSample(pos)

	contentCov := 1.0
	var rawRGB vec3
	if HasOSMat > 0.5 {
		contentCov = clamp((bg.a - RootVeil) / max(1.0 - RootVeil, 0.001), 0.0, 1.0)
		veilRGB := vec3(14.0/255.0, 14.0/255.0, 16.0/255.0)
		photoPremul := max(bg.rgb - veilRGB * RootVeil * (1.0 - contentCov), vec3(0.0))
		photoRGB := clamp(photoPremul / max(contentCov, 0.04), vec3(0.0), vec3(1.0))
		rawRGB = mix(tintCol, photoRGB, smoothstep(0.0, 0.08, contentCov))
	} else {
		rawRGB = clamp(bg.rgb / max(bg.a, 0.001), vec3(0.0), vec3(1.0))
	}

	// 1. Saturation boost counteracts Gaussian blur desaturation.
	l0 := dot(rawRGB, vec3(0.2126, 0.7152, 0.0722))
	satRGB := clamp(mix(vec3(l0), rawRGB, SatBoost), vec3(0.0), vec3(1.0))

	// 2. WinUI Exclusion lift: softens pure black & pure white extremes.
	satRGB = satRGB + vec3(Exclusion) - 2.0 * satRGB * Exclusion

	// 3. Authentic W3C Luminosity blend: preserves hue & chroma while stabilizing luminance.
	lumBlended := mix(satRGB, acrylicSetLum(satRGB, LumTarget), LumOpacity)

	// 4. Low-opacity surface tint layer.
	inAppRGB := mix(lumBlended, tintCol, TintOpacity)

	// 5. Delicate top-down ambient frosted sheen.
	vNorm := clamp(pos.y / max(rs.y, 1.0), 0.0, 1.0)
	sheen := (1.0 - smoothstep(0.0, 0.62, vNorm)) * SheenAmt
	inAppRGB = inAppRGB + vec3(sheen)

	// 6. Composite cleanly with native OS Mica over empty translucent margins.
	var col vec3
	var alpha float
	if HasOSMat > 0.5 {
		micaRGB := tintCol + vec3(Exclusion * 0.45) + vec3(sheen * 1.05)
		col = mix(micaRGB, inAppRGB, contentCov)
		alpha = mix(MicaAlpha, 1.0, contentCov)
	} else {
		col = inAppRGB
		alpha = 1.0
	}

	// 7. Crisp 1:1 physical-pixel monochrome frosted acrylic micro-grain (compensated for Mica alpha).
	if NoiseAmt > 0.0001 {
		px := floor(pos * max(pixelScale(), 0.25))
		noiseGain := 1.0 / max(alpha, 0.55)
		col = col + vec3(acrylicNoise(px) * NoiseAmt * noiseGain)
	}

	// 8. Fluent 2 directional 1px specular catchlight bevel rim (floating overlays).
	if RimMode > 0.5 {
		half := rs * 0.5
		rad := min(Radius, min(half.x, half.y))
		pRel := pos - half
		inner := max(half - vec2(rad), vec2(0.0))
		q := abs(pRel) - inner
		outside := max(q, vec2(0.0))
		outLen := length(outside)
		sd := outLen + min(max(q.x, q.y), 0.0) - rad
		inDist := max(-sd, 0.0)

		sx := 1.0
		if pRel.x < 0.0 {
			sx = -1.0
		}
		sy := 1.0
		if pRel.y < 0.0 {
			sy = -1.0
		}
		var nrm vec2
		if outLen > 0.0001 {
			nrm = vec2(sx, sy) * (outside / outLen)
		} else if q.x > q.y {
			nrm = vec2(sx, 0.0)
		} else {
			nrm = vec2(0.0, sy)
		}

		pw := 1.0 / max(pixelScale(), 0.25)
		rimW := max(1.0, pw)
		rimMask := 1.0 - smoothstep(rimW * 0.35, rimW * 1.35, inDist)

		topLight := clamp(-nrm.y, 0.0, 1.0)
		botShade := clamp(nrm.y, 0.0, 1.0)
		rimCol := vec3(1.0, 1.0, 1.0)
		rimA := mix(0.135, 0.26, topLight) * (1.0 - 0.30 * botShade)
		if RimMode > 2.5 {
			rimCol = vec3(AccentR, AccentG, AccentB)
			rimA = mix(0.55, 0.80, topLight)
		} else if RimMode > 1.5 {
			rimA = mix(0.32, 0.48, topLight)
		}
		col = mix(col, rimCol, rimMask * rimA)
		alpha = max(alpha, rimMask * rimA * 0.85)
	}

	col = clamp(col, vec3(0.0), vec3(1.0))
	return vec4(col * alpha, alpha)
}
`

var (
	alphaGridOnce   sync.Once
	alphaGridShader *shader.Shader
	uAlphaGridCell  shader.Uniform
	uAlphaGridLight shader.Uniform

	acrylicShaderOnce   sync.Once
	fluentAcrylicShader *shader.Shader
	uAcrRadius          shader.Uniform
	uAcrTintR           shader.Uniform
	uAcrTintG           shader.Uniform
	uAcrTintB           shader.Uniform
	uAcrLumTarget       shader.Uniform
	uAcrLumOpacity      shader.Uniform
	uAcrTintOpacity     shader.Uniform
	uAcrSatBoost        shader.Uniform
	uAcrExclusion       shader.Uniform
	uAcrNoiseAmt        shader.Uniform
	uAcrSheenAmt        shader.Uniform
	uAcrRimMode         shader.Uniform
	uAcrHasOSMat        shader.Uniform
	uAcrRootVeil        shader.Uniform
	uAcrMicaAlpha       shader.Uniform
	uAcrAccentR         shader.Uniform
	uAcrAccentG         shader.Uniform
	uAcrAccentB         shader.Uniform
)

func ensureAlphaGridShader() {
	alphaGridOnce.Do(func() {
		alphaGridShader = shader.MustCompile(alphaGridShaderSrc)
		uAlphaGridCell = alphaGridShader.Uniform("CellSize")
		uAlphaGridLight = alphaGridShader.Uniform("Light")
	})
}

func ensureAcrylicShader() {
	acrylicShaderOnce.Do(func() {
		fluentAcrylicShader = shader.MustCompile(fluentAcrylicShaderSrc)
		uAcrRadius = fluentAcrylicShader.Uniform("Radius")
		uAcrTintR = fluentAcrylicShader.Uniform("TintR")
		uAcrTintG = fluentAcrylicShader.Uniform("TintG")
		uAcrTintB = fluentAcrylicShader.Uniform("TintB")
		uAcrLumTarget = fluentAcrylicShader.Uniform("LumTarget")
		uAcrLumOpacity = fluentAcrylicShader.Uniform("LumOpacity")
		uAcrTintOpacity = fluentAcrylicShader.Uniform("TintOpacity")
		uAcrSatBoost = fluentAcrylicShader.Uniform("SatBoost")
		uAcrExclusion = fluentAcrylicShader.Uniform("Exclusion")
		uAcrNoiseAmt = fluentAcrylicShader.Uniform("NoiseAmt")
		uAcrSheenAmt = fluentAcrylicShader.Uniform("SheenAmt")
		uAcrRimMode = fluentAcrylicShader.Uniform("RimMode")
		uAcrHasOSMat = fluentAcrylicShader.Uniform("HasOSMat")
		uAcrRootVeil = fluentAcrylicShader.Uniform("RootVeil")
		uAcrMicaAlpha = fluentAcrylicShader.Uniform("MicaAlpha")
		uAcrAccentR = fluentAcrylicShader.Uniform("AccentR")
		uAcrAccentG = fluentAcrylicShader.Uniform("AccentG")
		uAcrAccentB = fluentAcrylicShader.Uniform("AccentB")
	})
}

const precompiledAcrylicBuild = false

func acrylicShaderCompiled() bool {
	ensureAcrylicShader()
	return fluentAcrylicShader != nil
}

func acrylicShaderReady(p *myui.Painter) bool {
	return p != nil && p.Accelerated()
}

func (s *StageState) drawAlphaGrid(p *myui.Painter, dst myui.Rect, cellSize, lightVal float32) {
	ensureAlphaGridShader()
	if s.gridVals == nil {
		s.gridVals = alphaGridShader.NewValues()
	}
	s.gridVals.
		Float(uAlphaGridCell, cellSize).
		Float(uAlphaGridLight, lightVal)
	alphaGridShader.Draw(p, dst, shader.Options{Values: s.gridVals})
}

func (a *AppUI) drawFluentAcrylic(p *myui.Painter, r myui.Rect, radius float32, m acrylicMaterial) {
	ensureAcrylicShader()
	if a.acrylicVals == nil {
		a.acrylicVals = fluentAcrylicShader.NewValues()
	}
	a.acrylicVals.
		Float(uAcrRadius, radius).
		Float(uAcrTintR, float32(m.Tint.R)/255.0).
		Float(uAcrTintG, float32(m.Tint.G)/255.0).
		Float(uAcrTintB, float32(m.Tint.B)/255.0).
		Float(uAcrLumTarget, m.LumTarget).
		Float(uAcrLumOpacity, m.LumOpacity).
		Float(uAcrTintOpacity, m.TintOpacity).
		Float(uAcrSatBoost, m.SatBoost).
		Float(uAcrExclusion, m.Exclusion).
		Float(uAcrNoiseAmt, m.NoiseAmt).
		Float(uAcrSheenAmt, m.SheenAmt).
		Float(uAcrRimMode, m.RimMode).
		Float(uAcrHasOSMat, m.HasOSMat).
		Float(uAcrRootVeil, m.RootVeil).
		Float(uAcrMicaAlpha, m.MicaAlpha).
		Float(uAcrAccentR, float32(m.Accent.R)/255.0).
		Float(uAcrAccentG, float32(m.Accent.G)/255.0).
		Float(uAcrAccentB, float32(m.Accent.B)/255.0)
	fluentAcrylicShader.Draw(p, r, shader.Options{
		Radius:       radius,
		BackdropBlur: m.Blur,
		Values:       a.acrylicVals,
	})
}
