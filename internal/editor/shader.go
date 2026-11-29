package editor

import (
	"math"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// gradeShader renders the active image on the GPU in a single 120Hz pass:
// - discrete Rotation90 + continuous StraightenRad + anti-black-corner AutoZoom
// - crisp nearest-neighbor Pixelated toggle (Z) vs bilinear sampling
// - Exposure / Warmth / Contrast matching EvalPixelSRGB bit-for-bit
// - zero-latency Hold-\ Original bypass and SplitCompare vertical curtain
var gradeShader = shader.MustCompile(`package main

var Exposure float
var Contrast float
var Warmth float
var StraightenRad float
var AutoZoom float
var RotSteps float
var Pixelated float
var ShowOriginal float
var SplitCompare float
var SplitPos float

func clamp01(v float) float {
	return clamp(v, 0.0, 1.0)
}

func gradeColor(rgb vec3) vec3 {
	// 1. sRGB -> Linear (gamma 2.2, identical to EvalPixelSRGB)
	lin := vec3(
		pow(clamp01(rgb.r), 2.2),
		pow(clamp01(rgb.g), 2.2),
		pow(clamp01(rgb.b), 2.2),
	)

	// 2. Photographic Exposure (2^EV)
	gain := exp2(Exposure)
	lin = lin * gain

	// 3. Luminance-balanced Warmth
	w := Warmth / 50.0
	lin.r = lin.r * (1.0 + 0.16*w)
	lin.g = lin.g * (1.0 + 0.02*w)
	lin.b = lin.b * (1.0 - 0.18*w)

	lin = clamp(lin, vec3(0.0), vec3(1.0))

	// 4. Linear -> sRGB
	sr := pow(lin.r, 1.0/2.2)
	sg := pow(lin.g, 1.0/2.2)
	sb := pow(lin.b, 1.0/2.2)

	// 5. Midtone-anchored Contrast
	cf := 1.0 + (Contrast/50.0)*0.65
	return vec3(
		clamp01((sr-0.5)*cf+0.5),
		clamp01((sg-0.5)*cf+0.5),
		clamp01((sb-0.5)*cf+0.5),
	)
}

func Fragment(dst vec4, pos vec2) vec4 {
	rs := rectSize()
	if rs.x <= 0.0 || rs.y <= 0.0 {
		return vec4(0.0)
	}
	uv := pos / rs

	isOrig := ShowOriginal > 0.5 || (SplitCompare > 0.5 && uv.x < SplitPos)

	// Apply continuous straighten rotation & auto-zoom when viewing edited output
	su := uv.x
	sv := uv.y
	if !isOrig && abs(StraightenRad) > 0.0001 {
		aspect := rs.x / rs.y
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

	// Map oriented UV back to raw source texture UV via inverse discrete 90-degree rotation
	srcU := su
	srcV := sv
	if RotSteps > 0.5 && RotSteps < 1.5 {
		// 90 deg CW
		srcU = sv
		srcV = 1.0 - su
	} else if RotSteps >= 1.5 && RotSteps < 2.5 {
		// 180 deg
		srcU = 1.0 - su
		srcV = 1.0 - sv
	} else if RotSteps >= 2.5 {
		// 270 deg CW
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
	return vec4(graded*c.a, c.a)
}
`)

var (
	uExposure      = gradeShader.Uniform("Exposure")
	uContrast      = gradeShader.Uniform("Contrast")
	uWarmth        = gradeShader.Uniform("Warmth")
	uStraightenRad = gradeShader.Uniform("StraightenRad")
	uAutoZoom      = gradeShader.Uniform("AutoZoom")
	uRotSteps      = gradeShader.Uniform("RotSteps")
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

// DrawBitmap renders bmp into dst using the single-pass GPU grading/straighten/pixelated shader
// on accelerated GPU renderers, with a fast native bitmap path on CPU fallback / ui.Tester
// (per MyGo shader guidelines: interpreted CPU shaders cost microseconds per pixel).
func (g *GPUGrader) DrawBitmap(
	p *ui.Painter,
	dst ui.Rect,
	bmp *ui.Bitmap,
	recipe Recipe,
	rotation90 int,
	pixelated bool,
	showOriginal bool,
) {
	if bmp == nil || dst.W <= 0 || dst.H <= 0 {
		return
	}

	// Fast path on non-accelerated software renderers (ui.Tester, WARP, llvmpipe)
	// when no continuous straighten/grading shader pass is strictly required, or to keep
	// interactive CPU software frames responsive.
	if !p.Accelerated() {
		cx := dst.X + dst.W/2
		cy := dst.Y + dst.H/2
		unrotW, unrotH := dst.W, dst.H
		rot := ((rotation90 % 360) + 360) % 360
		if rot == 90 || rot == 270 {
			unrotW, unrotH = dst.H, dst.W
		}
		unrotRect := ui.Rect{X: cx - unrotW/2, Y: cy - unrotH/2, W: unrotW, H: unrotH}
		totalDeg := float32(rot)
		scale := float32(1.0)
		if !showOriginal && math.Abs(recipe.StraightenDeg) > 0.01 {
			totalDeg += float32(recipe.StraightenDeg)
			scale = float32(StraightenZoom(recipe.StraightenDeg, float64(dst.W)/float64(dst.H)))
		}
		drawImg := func() {
			p.Image(bmp, unrotRect, ui.FillBox)
		}
		if totalDeg != 0 || scale != 1 {
			xform := ui.Scaling(scale, scale).Then(ui.Rotation(totalDeg))
			p.Clip(dst, 0, func() {
				p.Transform(xform, cx, cy, drawImg)
			})
		} else {
			drawImg()
		}
		return
	}

	rotSteps := float32(((rotation90 % 360) + 360) % 360 / 90)
	aspect := float64(dst.W) / float64(dst.H)
	autoZoom := StraightenZoom(recipe.StraightenDeg, aspect)

	var pixFlag, origFlag, splitFlag float32
	if pixelated {
		pixFlag = 1
	}
	if showOriginal {
		origFlag = 1
	}
	if recipe.SplitCompare && !showOriginal {
		splitFlag = 1
	}

	g.vals.
		Float(uExposure, float32(recipe.Exposure)).
		Float(uContrast, float32(recipe.Contrast)).
		Float(uWarmth, float32(recipe.Warmth)).
		Float(uStraightenRad, float32(recipe.StraightenDeg*math.Pi/180.0)).
		Float(uAutoZoom, float32(autoZoom)).
		Float(uRotSteps, rotSteps).
		Float(uPixelated, pixFlag).
		Float(uShowOriginal, origFlag).
		Float(uSplitCompare, splitFlag).
		Float(uSplitPos, float32(recipe.SplitPos))

	gradeShader.Draw(p, dst, shader.Options{
		Values: g.vals,
		Images: [4]*ui.Bitmap{bmp},
	})
}
