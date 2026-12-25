//go:build !aicsiy_precompiled_shaders

package ui

import (
	"sync"

	"aicsiy/internal/editor"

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

// compareDiffShaderSrc renders a real-time GPU difference heatmap (|A - B| * Gain, default 4.0)
// directly from two existing slot bitmaps with zero extra VRAM allocation.
const compareDiffShaderSrc = `package main

var Gain float
var RawRGB float
var RotA float
var FlipHA float
var FlipVA float
var CropOriginA vec2
var CropSizeA vec2
var RotB float
var FlipHB float
var FlipVB float
var CropOriginB vec2
var CropSizeB vec2

func mapSlotUV(uv vec2, origin vec2, size vec2, rot float, flipH float, flipV float) vec3 {
	su := origin.x + uv.x*size.x
	sv := origin.y + uv.y*size.y
	valid := 1.0
	if su < 0.0 || su > 1.0 || sv < 0.0 || sv > 1.0 {
		valid = 0.0
	}
	if flipH > 0.5 {
		su = 1.0 - su
	}
	if flipV > 0.5 {
		sv = 1.0 - sv
	}
	srcU := su
	srcV := sv
	if rot > 0.5 && rot < 1.5 {
		srcU = sv
		srcV = 1.0 - su
	} else if rot >= 1.5 && rot < 2.5 {
		srcU = 1.0 - su
		srcV = 1.0 - sv
	} else if rot >= 2.5 {
		srcU = 1.0 - sv
		srcV = su
	}
	return vec3(srcU, srcV, valid)
}

func heatmapColor(t float) vec3 {
	x := clamp(t, 0.0, 1.0)
	c0 := vec3(0.03, 0.04, 0.06)
	c1 := vec3(0.15, 0.39, 0.92)
	c2 := vec3(0.02, 0.71, 0.83)
	c3 := vec3(0.98, 0.80, 0.08)
	c4 := vec3(1.00, 0.23, 0.19)
	if x < 0.25 {
		return mix(c0, c1, x*4.0)
	}
	if x < 0.50 {
		return mix(c1, c2, (x-0.25)*4.0)
	}
	if x < 0.75 {
		return mix(c2, c3, (x-0.50)*4.0)
	}
	return mix(c3, c4, (x-0.75)*4.0)
}

func Fragment(dst vec4, pos vec2) vec4 {
	rs := rectSize()
	if rs.x <= 0.0 || rs.y <= 0.0 {
		return vec4(0.0)
	}
	uv := pos / rs
	mA := mapSlotUV(uv, CropOriginA, CropSizeA, RotA, FlipHA, FlipVA)
	mB := mapSlotUV(uv, CropOriginB, CropSizeB, RotB, FlipHB, FlipVB)
	if mA.z < 0.5 && mB.z < 0.5 {
		return vec4(0.0)
	}
	szA := image0Size()
	szB := image1Size()
	var rgbA vec3
	var aA float
	if mA.z > 0.5 {
		sA := image0Sample(clamp(mA.xy*szA, vec2(0.5), max(szA-vec2(0.5), vec2(0.5))))
		aA = sA.a
		if sA.a > 0.0001 {
			rgbA = sA.rgb / sA.a
		}
	}
	var rgbB vec3
	var aB float
	if mB.z > 0.5 {
		sB := image1Sample(clamp(mB.xy*szB, vec2(0.5), max(szB-vec2(0.5), vec2(0.5))))
		aB = sB.a
		if sB.a > 0.0001 {
			rgbB = sB.rgb / sB.a
		}
	}
	gain := Gain
	if gain <= 0.01 {
		gain = 4.0
	}
	diffRGB := abs(rgbA-rgbB) * gain
	diffA := abs(aA-aB) * gain
	if RawRGB > 0.5 {
		out := clamp(diffRGB, vec3(0.0), vec3(1.0))
		return vec4(out, 1.0)
	}
	mag := clamp(max(dot(diffRGB, vec3(0.299, 0.587, 0.114)), max(max(diffRGB.r, max(diffRGB.g, diffRGB.b)), diffA)), 0.0, 1.0)
	return vec4(heatmapColor(mag), 1.0)
}
`

// CompareDiffOptions configures the GPU comparison difference heatmap shader (|A - B| * Gain).
type CompareDiffOptions struct {
	Gain   float32         // Amplification factor (<= 0 defaults to 4.0)
	RawRGB bool            // When true, outputs direct RGB |A - B| * Gain instead of thermal heatmap
	RotA   int             // Slot A clockwise 90-degree rotation
	FlipHA bool            // Slot A horizontal mirror
	FlipVA bool            // Slot A vertical mirror
	CropA  editor.CropRect // Slot A normalized visible sub-rect (zero defaults to FullCrop)
	RotB   int             // Slot B clockwise 90-degree rotation
	FlipHB bool            // Slot B horizontal mirror
	FlipVB bool            // Slot B vertical mirror
	CropB  editor.CropRect // Slot B normalized visible sub-rect (zero defaults to FullCrop)
}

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

	compareDiffOnce     sync.Once
	compareDiffShader   *shader.Shader
	compareDiffValsPool sync.Pool
	uCmpGain            shader.Uniform
	uCmpRawRGB          shader.Uniform
	uCmpRotA            shader.Uniform
	uCmpFlipHA          shader.Uniform
	uCmpFlipVA          shader.Uniform
	uCmpCropOriginA     shader.Uniform
	uCmpCropSizeA       shader.Uniform
	uCmpRotB            shader.Uniform
	uCmpFlipHB          shader.Uniform
	uCmpFlipVB          shader.Uniform
	uCmpCropOriginB     shader.Uniform
	uCmpCropSizeB       shader.Uniform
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

func ensureCompareDiffShader() {
	compareDiffOnce.Do(func() {
		compareDiffShader = shader.MustCompile(compareDiffShaderSrc)
		uCmpGain = compareDiffShader.Uniform("Gain")
		uCmpRawRGB = compareDiffShader.Uniform("RawRGB")
		uCmpRotA = compareDiffShader.Uniform("RotA")
		uCmpFlipHA = compareDiffShader.Uniform("FlipHA")
		uCmpFlipVA = compareDiffShader.Uniform("FlipVA")
		uCmpCropOriginA = compareDiffShader.Uniform("CropOriginA")
		uCmpCropSizeA = compareDiffShader.Uniform("CropSizeA")
		uCmpRotB = compareDiffShader.Uniform("RotB")
		uCmpFlipHB = compareDiffShader.Uniform("FlipHB")
		uCmpFlipVB = compareDiffShader.Uniform("FlipVB")
		uCmpCropOriginB = compareDiffShader.Uniform("CropOriginB")
		uCmpCropSizeB = compareDiffShader.Uniform("CropSizeB")
	})
}

// PrecompileCompareDiffShader compiles the compareDiff GPU shader off the critical render path.
func PrecompileCompareDiffShader() {
	ensureCompareDiffShader()
}

// CompareDiffShaderReady reports whether the compareDiff GPU shader is ready on painter p.
func CompareDiffShaderReady(p *myui.Painter) bool {
	return p != nil && p.Accelerated()
}

// DrawCompareDiff renders the real-time |A - B| * Gain difference heatmap directly from bmpA and bmpB
// into dst with zero extra GPU texture allocation. Returns true if drawn.
func DrawCompareDiff(p *myui.Painter, dst myui.Rect, bmpA, bmpB *myui.Bitmap, opts CompareDiffOptions) bool {
	if p == nil || bmpA == nil || bmpB == nil || dst.W <= 0 || dst.H <= 0 {
		return false
	}
	ensureCompareDiffShader()
	var vals *shader.Values
	if v := compareDiffValsPool.Get(); v != nil {
		vals = v.(*shader.Values)
	} else {
		vals = compareDiffShader.NewValues()
	}
	defer compareDiffValsPool.Put(vals)

	gain := opts.Gain
	if gain <= 0.01 {
		gain = 4.0
	}
	rawF := float32(0)
	if opts.RawRGB {
		rawF = 1
	}
	rotA := float32((((opts.RotA % 360) + 360) % 360) / 90)
	rotB := float32((((opts.RotB % 360) + 360) % 360) / 90)
	var fHA, fVA, fHB, fVB float32
	if opts.FlipHA {
		fHA = 1
	}
	if opts.FlipVA {
		fVA = 1
	}
	if opts.FlipHB {
		fHB = 1
	}
	if opts.FlipVB {
		fVB = 1
	}
	cropA := opts.CropA
	if !cropA.IsValid() {
		cropA = editor.FullCrop()
	}
	cropB := opts.CropB
	if !cropB.IsValid() {
		cropB = editor.FullCrop()
	}

	vals.
		Float(uCmpGain, gain).
		Float(uCmpRawRGB, rawF).
		Float(uCmpRotA, rotA).
		Float(uCmpFlipHA, fHA).
		Float(uCmpFlipVA, fVA).
		Vec2(uCmpCropOriginA, float32(cropA.Left), float32(cropA.Top)).
		Vec2(uCmpCropSizeA, float32(cropA.Width()), float32(cropA.Height())).
		Float(uCmpRotB, rotB).
		Float(uCmpFlipHB, fHB).
		Float(uCmpFlipVB, fVB).
		Vec2(uCmpCropOriginB, float32(cropB.Left), float32(cropB.Top)).
		Vec2(uCmpCropSizeB, float32(cropB.Width()), float32(cropB.Height()))
	compareDiffShader.Draw(p, dst, shader.Options{
		Values: vals,
		Images: [4]*myui.Bitmap{bmpA, bmpB},
	})
	return true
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
