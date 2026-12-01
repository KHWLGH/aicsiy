package editor

import (
	"math"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// gradeShader renders the active image on the GPU in a single 120Hz pass:
// - Live Crop window (CropOrigin + CropSize) when viewing outside the Crop editor tab
// - Discrete Rotation90 + FlipH / FlipV + continuous StraightenRad + anti-black-corner AutoZoom
// - Crisp nearest-neighbor Pixelated toggle (Z) vs bilinear sampling
// - 6-channel Exposure / Contrast / Highlights / Shadows / Warmth / Saturation matching EvalPixel6SRGB
// - Zero-latency Hold-\ Original bypass and SplitCompare vertical curtain
var gradeShader = shader.MustCompile(`package main

var Exposure float
var Contrast float
var Highlights float
var Shadows float
var Warmth float
var Tint float
var Vibrance float
var Saturation float
var Vignette float
var StraightenRad float
var AutoZoom float
var FullAspect float
var RotSteps float
var FlipH float
var FlipV float
var CropOrigin vec2
var CropSize vec2
var Pixelated float
var ShowOriginal float
var SplitCompare float
var SplitPos float

func clamp01(v float) float {
	return clamp(v, 0.0, 1.0)
}

func gradeColor(rgb vec3) vec3 {
	// 1. sRGB -> Linear (gamma 2.2, identical to EvalPixel6SRGB)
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
	lin.r = lin.r * (1.0 + 0.16*w)
	lin.g = lin.g * (1.0 + 0.02*w)
	lin.b = lin.b * (1.0 - 0.18*w)

	t := Tint / 50.0
	lin.r = lin.r * (1.0 + 0.07*t)
	lin.g = lin.g * (1.0 - 0.14*t)
	lin.b = lin.b * (1.0 + 0.07*t)

	lin = clamp(lin, vec3(0.0), vec3(1.0))

	// 4. Linear -> sRGB
	sr := pow(lin.r, 1.0/2.2)
	sg := pow(lin.g, 1.0/2.2)
	sb := pow(lin.b, 1.0/2.2)

	// 5. Smooth Highlights & Shadows tonal zones
	lum := 0.2126*sr + 0.7152*sg + 0.0722*sb
	invLum := 1.0 - lum
	shDelta := (Shadows / 50.0) * 0.28 * (invLum * invLum) * (1.0 - lum*0.35)
	hiDelta := (Highlights / 50.0) * 0.28 * (lum * lum) * (0.35 + lum*0.65)
	td := shDelta + hiDelta
	sr = clamp01(sr + td)
	sg = clamp01(sg + td)
	sb = clamp01(sb + td)

	// 6. Midtone-anchored Contrast
	cf := 1.0 + (Contrast/50.0)*0.65
	sr = clamp01((sr-0.5)*cf + 0.5)
	sg = clamp01((sg-0.5)*cf + 0.5)
	sb = clamp01((sb-0.5)*cf + 0.5)

	// 7. Smart Vibrance
	maxC := max(sr, max(sg, sb))
	minC := min(sr, min(sg, sb))
	vibBoost := (Vibrance / 50.0) * 0.75 * (1.0 - (maxC - minC))
	lumV := 0.2126*sr + 0.7152*sg + 0.0722*sb
	sr = clamp01(lumV + (sr-lumV)*(1.0+vibBoost))
	sg = clamp01(lumV + (sg-lumV)*(1.0+vibBoost))
	sb = clamp01(lumV + (sb-lumV)*(1.0+vibBoost))

	// 8. Perceptual Rec.709 Saturation
	sat := 1.0 + (Saturation / 50.0)
	lum2 := 0.2126*sr + 0.7152*sg + 0.0722*sb
	return vec3(
		clamp01(lum2+(sr-lum2)*sat),
		clamp01(lum2+(sg-lum2)*sat),
		clamp01(lum2+(sb-lum2)*sat),
	)
}

func Fragment(dst vec4, pos vec2) vec4 {
	rs := rectSize()
	if rs.x <= 0.0 || rs.y <= 0.0 {
		return vec4(0.0)
	}
	uv := pos / rs

	isOrig := ShowOriginal > 0.5 || (SplitCompare > 0.5 && uv.x < SplitPos)

	// Map viewport UV into active crop sub-rect of the full oriented image
	su := CropOrigin.x + uv.x*CropSize.x
	sv := CropOrigin.y + uv.y*CropSize.y

	// Apply continuous straighten rotation & auto-zoom around full oriented center (0.5, 0.5)
	if abs(StraightenRad) > 0.0001 && !(ShowOriginal > 0.5 && CropSize.x > 0.999 && CropSize.y > 0.999) {
		aspect := max(FullAspect, 0.01)
		dx := (su - 0.5) * aspect
		dy := sv - 0.5
		invZoom := 1.0 / max(AutoZoom, 1.0)
		dx = dx * invZoom
		dy = dy * invZoom
		cs := cos(-StraightenRad)
		sn := sin(-StraightenRad)
		rx := dx*cs - dy*sn
		ry := dx*sn + dy*cs
		su = rx/aspect + 0.5
		sv = ry + 0.5
	}

	if su < 0.0 || su > 1.0 || sv < 0.0 || sv > 1.0 {
		return vec4(0.0)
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

	sz := image0Size()
	px := vec2(srcU*sz.x, srcV*sz.y)

	var c vec4
	if Pixelated > 0.5 {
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

	rgb := c.rgb / c.a
	graded := gradeColor(rgb)
	if abs(Vignette) > 0.05 {
		vDist := length((uv - vec2(0.5)) * 2.0)
		falloff := smoothstep(0.42, 1.42, vDist)
		amount := (Vignette / 50.0) * 0.65 * falloff
		if amount < 0.0 {
			graded = graded * clamp01(1.0+amount)
		} else {
			graded = clamp(graded+(vec3(1.0)-graded)*(amount*0.75), vec3(0.0), vec3(1.0))
		}
	}
	return vec4(graded*c.a, c.a)
}
`)

var (
	uExposure      = gradeShader.Uniform("Exposure")
	uContrast      = gradeShader.Uniform("Contrast")
	uHighlights    = gradeShader.Uniform("Highlights")
	uShadows       = gradeShader.Uniform("Shadows")
	uWarmth        = gradeShader.Uniform("Warmth")
	uTint          = gradeShader.Uniform("Tint")
	uVibrance      = gradeShader.Uniform("Vibrance")
	uSaturation    = gradeShader.Uniform("Saturation")
	uVignette      = gradeShader.Uniform("Vignette")
	uStraightenRad = gradeShader.Uniform("StraightenRad")
	uAutoZoom      = gradeShader.Uniform("AutoZoom")
	uFullAspect    = gradeShader.Uniform("FullAspect")
	uRotSteps      = gradeShader.Uniform("RotSteps")
	uFlipH         = gradeShader.Uniform("FlipH")
	uFlipV         = gradeShader.Uniform("FlipV")
	uCropOrigin    = gradeShader.Uniform("CropOrigin")
	uCropSize      = gradeShader.Uniform("CropSize")
	uPixelated     = gradeShader.Uniform("Pixelated")
	uShowOriginal  = gradeShader.Uniform("ShowOriginal")
	uSplitCompare  = gradeShader.Uniform("SplitCompare")
	uSplitPos      = gradeShader.Uniform("SplitPos")
)

// GPUGrader holds pre-allocated zero-allocation uniform Values for 120Hz shader rendering.
type GPUGrader struct {
	vals *shader.Values
}

// NewGPUGrader creates a reusable GPU shader uniform buffer.
func NewGPUGrader() *GPUGrader {
	return &GPUGrader{
		vals: gradeShader.NewValues(),
	}
}

// DrawBitmap renders bmp into dst using the single-pass GPU grading/crop/flip/straighten shader
// on accelerated GPU renderers, with a fast software fallback for ui.Tester / CPU renderers.
// When applyCrop is true, recipe.Crop is actively cropped into dst; when false (inside Crop tab),
// the full oriented image fills dst so the user can drag crop handles over the entire photo.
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

	// Fast path on non-accelerated software renderers (ui.Tester, WARP, llvmpipe)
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

	rotSteps := float32(rot / 90)
	autoZoom := StraightenZoom(recipe.StraightenDeg, fullAspect)

	var pixFlag, origFlag, splitFlag, flipHFlag, flipVFlag float32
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

	g.vals.
		Float(uExposure, float32(recipe.Exposure)).
		Float(uContrast, float32(recipe.Contrast)).
		Float(uHighlights, float32(recipe.Highlights)).
		Float(uShadows, float32(recipe.Shadows)).
		Float(uWarmth, float32(recipe.Warmth)).
		Float(uTint, float32(recipe.Tint)).
		Float(uVibrance, float32(recipe.Vibrance)).
		Float(uSaturation, float32(recipe.Saturation)).
		Float(uVignette, float32(recipe.Vignette)).
		Float(uStraightenRad, float32(recipe.StraightenDeg*math.Pi/180.0)).
		Float(uAutoZoom, float32(autoZoom)).
		Float(uFullAspect, float32(fullAspect)).
		Float(uRotSteps, rotSteps).
		Float(uFlipH, flipHFlag).
		Float(uFlipV, flipVFlag).
		Vec2(uCropOrigin, float32(crop.Left), float32(crop.Top)).
		Vec2(uCropSize, float32(crop.Width()), float32(crop.Height())).
		Float(uPixelated, pixFlag).
		Float(uShowOriginal, origFlag).
		Float(uSplitCompare, splitFlag).
		Float(uSplitPos, float32(recipe.SplitPos))

	gradeShader.Draw(p, dst, shader.Options{
		Values: g.vals,
		Images: [4]*ui.Bitmap{bmp},
	})
}
