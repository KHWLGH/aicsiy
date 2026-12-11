//go:build !aicsiy_precompiled_shaders

package ui

import (
	"sync"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

type uiShaderValues = shader.Values

const dialFig2ShaderSrc = `package main

var WheelRad float
var Active float
var OuterR float
var CenterY float
var Mode float
var Tint float
var Frost float
var WinActive float
var Contrast float
var RootVeil float
var HasAcrylic float
` + glassOpticsKage + `
func Fragment(dst vec4, pos vec2) vec4 {
	rs := rectSize()
	cx := rs.x * 0.5
	botY := rs.y

	dx := pos.x - cx
	dy := pos.y - CenterY
	dist := length(vec2(dx, dy))

	// Sleek circular lens arc rising gently from Bottom(0)
	outerEdge := OuterR - dist
	cov := smoothstep(-0.85, 0.85, outerEdge) * step(pos.y, botY+0.5)
	if cov <= 0.0001 {
		return vec4(0.0)
	}
	inDist := max(outerEdge, 0.0)

	// Polar angle from 12 o'clock for smooth overhead studio lighting
	theta := atan2(dx, max(-dy, 0.001))
	cylLight := pow(clamp(cos(theta*1.12), 0.0, 1.0), 1.40)
	activeMod := 0.78 + 0.22*WinActive

	// Lively curved liquid bezel refraction + subtle physical crown-glass dispersion
	nrm := vec2(dx, dy) / max(dist, 0.001)
	bezelW := min(28.0, min(rs.x, rs.y)*0.46)
	bezelCurve := clamp(1.0-inDist/max(bezelW, 1.0), 0.0, 1.0)
	refrK := mix(0.76, 0.38, Frost)
	disp := 0.014 * (1.0 - Frost)
	sG := bezelW * refrK * glassLens(inDist, bezelW)

	maxPull := max(rs*0.5-vec2(bezelW*refrK*(1.0+disp)), vec2(0.0))
	rawPull := vec2(dx/(max(rs.x*0.5, 1.0))*14.0, (pos.y-rs.y*0.55)*0.10) * (1.0 - Frost)
	domePull := clamp(rawPull, -maxPull, maxPull)

	isAcrylic := Mode < 0.5 || (Mode > 1.5 && HasAcrylic > 0.5)
	uvG := glassMirrorBox(pos-domePull-nrm*sG, rs)
	bg := backdropSample(uvG)
	direct := bg
	// Mirroring can also move the sample at the edges of the rect.
	if sG > 0.001 || abs(domePull.x) > 0.001 || abs(domePull.y) > 0.001 || uvG.x != pos.x || uvG.y != pos.y {
		direct = backdropSample(pos)
	}
	contentCov := glassContentCov(bg.a, RootVeil)
	directCov := glassContentCov(direct.a, RootVeil)
	rayT := 1.0
	if isAcrylic && directCov > 0.005 && (directCov > contentCov+0.005 || bg.a < mix(RootVeil, direct.a, 0.99)) {
		rayT = glassClampAcrylicRay(pos, uvG, direct.a, directCov, RootVeil)
		uvG = mix(pos, uvG, rayT)
		bg = backdropSample(uvG)
		contentCov = max(glassContentCov(bg.a, RootVeil), directCov)
	}
	solidCov := max(contentCov, directCov)

	var photoRGB vec3
	if sG > 0.001 && disp > 0.001 {
		sR := sG * (1.0 + disp)
		sB := sG * (1.0 - disp)
		uvR := glassMirrorBox(pos-domePull-nrm*sR, rs)
		uvB := glassMirrorBox(pos-domePull-nrm*sB, rs)
		if rayT < 0.999 {
			uvR = mix(pos, uvR, rayT)
			uvB = mix(pos, uvB, rayT)
		}
		bgR := backdropSample(uvR)
		bgB := backdropSample(uvB)
		if isAcrylic && contentCov > 0.001 {
			aLo := mix(RootVeil, bg.a, 0.96)
			aSpan := max(mix(RootVeil, bg.a, 0.995)-aLo, 0.001)
			rKeep := clamp((bgR.a-aLo)/aSpan, 0.0, 1.0)
			bKeep := clamp((bgB.a-aLo)/aSpan, 0.0, 1.0)
			bgR = mix(bg, bgR, rKeep)
			bgB = mix(bg, bgB, bKeep)
		}
		photoRGB = glassUnpremulRGB(bgR, bg, bgB)
	} else {
		photoRGB = clamp(bg.rgb/max(bg.a, 0.001), vec3(0.0), vec3(1.0))
	}

	wetGloss := mix(1.0, 0.44, Frost)
	domeSheen := smoothstep(rs.y, 0.0, pos.y) * (0.046 + 0.036*cylLight) * activeMod
	meniscus := pow(bezelCurve, 1.70) * (0.055 + 0.20*cylLight*wetGloss) * activeMod
	outerRim := smoothstep(1.30+0.50*Contrast, 0.0, abs(outerEdge-0.68)) * (0.085 + 0.24*Contrast + 0.48*cylLight*wetGloss) * activeMod

	// Subtle rotating caustic shimmer locked gently to wheel motion
	wheelTheta := theta - WheelRad
	caustic := (sin(wheelTheta*18.0)*0.5 + 0.5) * 0.014 * cylLight * bezelCurve * wetGloss * activeMod

	luma := dot(photoRGB, vec3(0.2126, 0.7152, 0.0722))
	// High-shoulder monotonic crystal transmission: luminous sky transparency + >=4.5:1 WCAG AA legibility over pure white
	vib := clamp(mix(vec3(luma), photoRGB, mix(1.20, 1.28, Frost)), vec3(0.0), vec3(1.0))
	s0 := mix(0.42, 0.34, Frost)
	headroom := 0.12
	excess := max(luma-s0, 0.0)
	targetLuma := min(luma, s0) + headroom*(excess/(excess+headroom))
	lumaScale := 1.0
	if luma > 0.001 {
		lumaScale = targetLuma / luma
	}
	darkLift := (1.0 - smoothstep(0.06, 0.36, luma)) * mix(0.036, 0.056, Frost)
	bodyBase := clamp(vib*lumaScale+vec3(darkLift), vec3(0.0), vec3(1.0))

	smokedTint := vec3(0.084, 0.084, 0.088)
	tintWeight := clamp(mix(0.04, 0.16, Frost)+Tint*mix(0.80, 0.72, Frost), 0.04, 0.92)

	roamRGB := mix(bodyBase, smokedTint, tintWeight) + vec3(domeSheen+meniscus+caustic)
	roamA := 1.0

	var glassRGB vec3
	var alpha float
	if isAcrylic {
		acrBase := mix(vec3(0.152, 0.152, 0.156), vec3(0.132, 0.132, 0.136), Frost)
		acrRGB := mix(acrBase, smokedTint, Tint*0.62) + vec3(domeSheen+meniscus+caustic)
		acrA := clamp(mix(0.20, 0.44, Frost)+Tint*mix(0.62, 0.46, Frost)+meniscus*0.48+outerRim*0.52, 0.0, 0.94)
		glassRGB = mix(acrRGB, roamRGB, contentCov)
		alpha = mix(acrA, roamA, solidCov)
	} else {
		glassRGB = roamRGB
		alpha = roamA
	}

	// Refined achromatic top-lit specular glass crown rim arc
	glassRGB = glassRGB + vec3(outerRim)
	if Active > 0.5 {
		crown := smoothstep(24.0, 0.0, abs(dx)) * smoothstep(2.6, 0.0, inDist) * 0.14
		glassRGB = glassRGB + vec3(0.26, 0.72, 0.95)*crown
	}
	glassRGB = clamp(glassRGB, vec3(0.0), vec3(1.0))
	outA := alpha * cov
	return vec4(glassRGB*outA, outA)
}
`

// stagePillGlassShaderSrc renders Apple HIG Liquid Glass ("透明") and matte Frosted Glass ("磨砂"),
// with independent Tint Concentration ("着色浓度"), monotonic bright-highlight scrimming, and restrained specular rims.
const stagePillGlassShaderSrc = `package main

var Radius float
var Mode float
var Tint float
var Frost float
var Hover float
var WinActive float
var Accent float
var Contrast float
var RootVeil float
var RailW float
var HasAcrylic float
` + glassOpticsKage + `
func Fragment(dst vec4, pos vec2) vec4 {
	rs := rectSize()
	half := rs * 0.5
	rad := min(Radius, min(half.x, half.y))
	pRel := pos - half
	inner := max(half-vec2(rad), vec2(0.0))
	q := abs(pRel) - inner
	outside := max(q, vec2(0.0))
	outLen := length(outside)
	sd := outLen + min(max(q.x, q.y), 0.0) - rad

	cov := smoothstep(0.75, -0.75, sd)
	inDist := max(-sd, 0.0)

	// Curved liquid lens bezel + subtle physical crown-glass shimmer
	maxBezel := 26.0
	if Mode >= 2.5 && Mode < 4.5 {
		maxBezel = 24.0
	} else if Mode >= 4.5 {
		maxBezel = 22.0
	}
	bezelW := min(maxBezel, min(rs.x, rs.y)*0.48)
	bezelCurve := clamp(1.0-inDist/max(bezelW, 1.0), 0.0, 1.0)

	// Smooth squircle-biased outward normal field (continuous across straight-to-corner joins and full bezel)
	sx := 1.0
	if pRel.x < 0.0 {
		sx = -1.0
	}
	sy := 1.0
	if pRel.y < 0.0 {
		sy = -1.0
	}
	normRad := min(max(rad*1.45, bezelW), min(half.x, half.y))
	normInner := max(half-vec2(normRad), vec2(0.0))
	nq := abs(pRel) - normInner
	nout := max(nq, vec2(0.0))
	noutLen := length(nout)
	var grad vec2
	if noutLen > 0.001 {
		grad = vec2(sx, sy) * (nout / noutLen)
	} else if nq.x > nq.y {
		grad = vec2(sx, 0.0)
	} else {
		grad = vec2(0.0, sy)
	}

	// Curved optical bezel refraction + subtle crown-glass dispersion (zero loud rainbow smearing)
	refrK := mix(0.78, 0.38, Frost)
	magScale := 0.125 * (1.0 - Frost)
	disp := 0.014 * (1.0 - Frost)
	if Mode >= 2.5 && Mode < 4.5 {
		refrK = mix(0.46, 0.22, Frost)
		magScale = 0.035 * (1.0 - Frost)
		disp = 0.008 * (1.0 - Frost)
	} else if Mode >= 4.5 {
		refrK = mix(0.40, 0.20, Frost)
		magScale = 0.025 * (1.0 - Frost)
		disp = 0.008 * (1.0 - Frost)
	}
	shiftG := bezelW * refrK * glassLens(inDist, bezelW)

	maxPull := max(half-vec2(bezelW*refrK*(1.0+disp)), vec2(0.0))
	pullAmt := min(min(half, vec2(26.0))*magScale, maxPull)
	domePull := (pRel / max(half, vec2(1.0))) * pullAmt

	isAcrylic := (Mode < 0.5) || (Mode > 1.5 && Mode < 2.5 && HasAcrylic > 0.5) || (Mode >= 2.5 && Mode < 3.5) || (Mode >= 4.5 && (HasAcrylic > 0.5 || Mode < 5.5))
	uvG := glassMirrorBox(pos-domePull-grad*shiftG, rs)
	bg := backdropSample(uvG)
	direct := bg
	// Mirroring can also move the sample at the edges of the rect.
	if shiftG > 0.001 || abs(domePull.x) > 0.001 || abs(domePull.y) > 0.001 || uvG.x != pos.x || uvG.y != pos.y {
		direct = backdropSample(pos)
	}
	contentCov := glassContentCov(bg.a, RootVeil)
	directCov := glassContentCov(direct.a, RootVeil)
	rayT := 1.0
	if isAcrylic && directCov > 0.005 && (directCov > contentCov+0.005 || bg.a < mix(RootVeil, direct.a, 0.99)) {
		rayT = glassClampAcrylicRay(pos, uvG, direct.a, directCov, RootVeil)
		uvG = mix(pos, uvG, rayT)
		bg = backdropSample(uvG)
		contentCov = max(glassContentCov(bg.a, RootVeil), directCov)
	}
	solidCov := max(contentCov, directCov)

	var photoRGB vec3
	if shiftG > 0.001 && disp > 0.001 {
		shiftR := shiftG * (1.0 + disp)
		shiftB := shiftG * (1.0 - disp)
		uvR := glassMirrorBox(pos-domePull-grad*shiftR, rs)
		uvB := glassMirrorBox(pos-domePull-grad*shiftB, rs)
		if rayT < 0.999 {
			uvR = mix(pos, uvR, rayT)
			uvB = mix(pos, uvB, rayT)
		}
		bgR := backdropSample(uvR)
		bgB := backdropSample(uvB)
		if isAcrylic && contentCov > 0.001 {
			aLo := mix(RootVeil, bg.a, 0.96)
			aSpan := max(mix(RootVeil, bg.a, 0.995)-aLo, 0.001)
			rKeep := clamp((bgR.a-aLo)/aSpan, 0.0, 1.0)
			bKeep := clamp((bgB.a-aLo)/aSpan, 0.0, 1.0)
			bgR = mix(bg, bgR, rKeep)
			bgB = mix(bg, bgB, bKeep)
		}
		photoRGB = glassUnpremulRGB(bgR, bg, bgB)
	} else {
		photoRGB = clamp(bg.rgb/max(bg.a, 0.001), vec3(0.0), vec3(1.0))
	}

	// Anisotropic directional Liquid Glass specular highlights (quiet unlit flanks, gleaming catch-light shoulders)
	uRim := clamp(1.0-inDist/max(bezelW, 1.0), 0.0, 0.99)
	slope3D := (uRim / max(sqrt(1.0-uRim*uRim), 0.10)) * mix(1.25, 0.58, Frost)
	n3 := normalize(vec3(grad*slope3D, 1.0))
	cosI := clamp(n3.z, 0.0, 1.0)
	t4 := 1.0 - cosI
	t42 := t4 * t4
	fresnel := 0.045 + 0.955*(t42*t42)

	keyDot := clamp(dot(grad, vec2(-0.38, -0.925)), 0.0, 1.0)
	causticDot := clamp(dot(grad, vec2(0.36, 0.933)), 0.0, 1.0)
	activeMod := 0.78 + 0.22*WinActive

	wetGloss := mix(1.0, 0.44, Frost)
	bezelTilt := smoothstep(0.0, 0.22, uRim)
	domeSheen := pow(clamp(1.0-pos.y/max(rs.y, 1.0), 0.0, 1.0), 1.75) * (0.046 + 0.026*Hover) * activeMod
	meniscus := fresnel * (0.048 + (0.24*pow(keyDot, 1.65)+0.13*pow(causticDot, 1.9))*wetGloss*bezelTilt + 0.045*Hover) * activeMod
	rim := smoothstep(1.20+0.48*Contrast, 0.0, abs(inDist-0.58)) * (0.072 + 0.24*Contrast + 0.50*pow(keyDot, 1.55)*wetGloss + 0.24*pow(causticDot, 1.85)*wetGloss + 0.13*Hover) * activeMod

	// Subtle internal bevel depth without heavy dark rings
	innerDepth := smoothstep(0.0, bezelW*0.42, inDist) * (1.0 - smoothstep(bezelW*0.42, bezelW, inDist)) * 0.055 * (1.0 - Frost*0.5)

	luma := dot(photoRGB, vec3(0.2126, 0.7152, 0.0722))

	var glassRGB vec3
	var alpha float
	panelRimScale := 1.0
	if Mode < 2.5 {
		// Floating Stage Capsules (TopBar, BottomDock, Filmstrip, Welcome Pill):
		// High-shoulder monotonic crystal transmission preserves bright-sky luminosity while keeping pure-white contrast >=4.5:1.
		vib := clamp(mix(vec3(luma), photoRGB, mix(1.20, 1.28, Frost)), vec3(0.0), vec3(1.0))

		s0 := mix(0.42, 0.34, Frost)
		headroom := 0.12
		excess := max(luma-s0, 0.0)
		targetLuma := min(luma, s0) + headroom*(excess/(excess+headroom))
		lumaScale := 1.0
		if luma > 0.001 {
			lumaScale = targetLuma / luma
		}
		darkLift := (1.0 - smoothstep(0.06, 0.36, luma)) * mix(0.036, 0.056, Frost)
		baseTrans := clamp(vib*lumaScale+vec3(darkLift), vec3(0.0), vec3(1.0)) * (1.0 - innerDepth)

		smokedTint := vec3(0.084, 0.084, 0.088)
		tintWeight := clamp(mix(0.04, 0.16, Frost)+Tint*mix(0.80, 0.72, Frost), 0.04, 0.92)
		overPhotoRGB := mix(baseTrans, smokedTint, tintWeight) + vec3(0.024)*Hover + vec3(domeSheen+meniscus)
		overPhotoA := 1.0

		if Mode < 0.5 || (Mode > 1.5 && HasAcrylic > 0.5) {
			acrBase := mix(vec3(0.152, 0.152, 0.156), vec3(0.132, 0.132, 0.136), Frost)
			acrRGB := mix(acrBase, smokedTint, Tint*0.62) + vec3(0.024)*Hover + vec3(domeSheen+meniscus)
			acrAlpha := clamp(mix(0.19, 0.44, Frost)+Tint*mix(0.62, 0.46, Frost)+0.05*Hover+meniscus*0.48+rim*0.50, 0.0, 0.94)
			glassRGB = mix(acrRGB, overPhotoRGB, contentCov)
			alpha = mix(acrAlpha, overPhotoA, solidCov)
		} else {
			glassRGB = overPhotoRGB
			alpha = overPhotoA
		}
	} else if Mode < 4.5 {
		// Floating Context Menus, Zoom Popover, Command Palette & Minimap:
		panelRimScale = 0.76
		vib := clamp(mix(vec3(luma), photoRGB, 1.16), vec3(0.0), vec3(1.0))
		s0 := 0.34
		headroom := 0.14
		excess := max(luma-s0, 0.0)
		targetLuma := min(luma, s0) + headroom*(excess/(excess+headroom))
		lumaScale := 1.0
		if luma > 0.001 {
			lumaScale = targetLuma / luma
		}
		darkLift := (1.0 - smoothstep(0.06, 0.36, luma)) * mix(0.034, 0.050, Frost)
		menuBase := clamp(vib*lumaScale+vec3(darkLift), vec3(0.0), vec3(1.0))
		menuTint := clamp(mix(0.36, 0.48, Frost)+Tint*0.44, 0.32, 0.94)
		overPhotoRGB := mix(menuBase, vec3(0.094, 0.094, 0.098), menuTint) + vec3(domeSheen*0.72+meniscus*0.68)
		overPhotoA := 1.0

		if Mode < 3.5 {
			overAcrRGB := mix(vec3(0.138, 0.138, 0.141), vec3(0.094, 0.094, 0.098), Tint*0.58) + vec3(domeSheen*0.72+meniscus*0.68)
			overAcrA := clamp(mix(0.56, 0.74, Frost)+Tint*0.30+meniscus*0.24+rim*0.30, 0.0, 0.95)
			glassRGB = mix(overAcrRGB, overPhotoRGB, contentCov)
			alpha = mix(overAcrA, overPhotoA, solidCov)
		} else {
			glassRGB = overPhotoRGB
			alpha = 1.0
		}
	} else {
		// Split Settings Sheet:
		//   - Left Navigation Sidebar (pos.x < RailW): lively Liquid/Frosted Glass with directional catch-light
		//   - Right Content Pane (pos.x >= RailW): luminance-clamped neutral darkroom surface (>=9:1 WCAG contrast)
		panelRimScale = 0.64
		splitT := smoothstep(RailW-0.6, RailW+0.6, pos.x)

		// 1. Left Rail Material
		vibRail := clamp(mix(vec3(luma), photoRGB, 1.18), vec3(0.0), vec3(1.0))
		s0 := 0.34
		headroom := 0.14
		excess := max(luma-s0, 0.0)
		targetLuma := min(luma, s0) + headroom*(excess/(excess+headroom))
		lumaScale := 1.0
		if luma > 0.001 {
			lumaScale = targetLuma / luma
		}
		darkLift := (1.0 - smoothstep(0.06, 0.36, luma)) * mix(0.034, 0.050, Frost)
		railBase := clamp(vibRail*lumaScale+vec3(darkLift), vec3(0.0), vec3(1.0))
		railTintW := clamp(mix(0.38, 0.50, Frost)+Tint*0.42, 0.34, 0.94)
		railPhotoRGB := mix(railBase, vec3(0.094, 0.094, 0.098), railTintW) + vec3(domeSheen*0.66+meniscus*0.62)
		railPhotoA := 1.0

		railAcrRGB := mix(vec3(0.142, 0.142, 0.145), vec3(0.094, 0.094, 0.098), Tint*0.56) + vec3(domeSheen*0.66+meniscus*0.62)
		railAcrA := clamp(mix(0.54, 0.72, Frost)+Tint*0.30+meniscus*0.22+rim*0.26, 0.0, 0.94)
		railRGB := mix(railAcrRGB, railPhotoRGB, contentCov)
		railA := mix(railAcrA, railPhotoA, solidCov)
		if HasAcrylic <= 0.5 && Mode > 5.5 {
			railRGB = railPhotoRGB
			railA = railPhotoA
		}

		// 2. Right Content Neutral Darkroom Velvet (tone-mapped luminance clamp + restrained ambient tint)
		targetL := 0.114 + 0.028*(1.0-pow(max(1.0-luma, 0.0), 1.8))
		chroma := clamp(photoRGB-vec3(luma), vec3(-0.30), vec3(0.30))
		velvetRGB := clamp(vec3(targetL)+chroma*mix(0.09, 0.04, Tint), vec3(0.106), vec3(0.175))
		velvetRGB = velvetRGB + vec3(domeSheen*0.14+meniscus*0.15)
		velvetA := 0.97
		if HasAcrylic > 0.5 {
			velvetA = mix(clamp(mix(0.86, 0.94, Frost)+Tint*0.07, 0.86, 0.96), 0.97, solidCov)
		}

		glassRGB = mix(railRGB, velvetRGB, splitT)
		alpha = mix(railA, velvetA, splitT)

		seam := smoothstep(0.85, 0.0, abs(pos.x-RailW))
		glassRGB = mix(glassRGB, glassRGB+vec3(0.045), seam*0.65)
	}

	rimCol := mix(vec3(1.0, 1.0, 1.0), vec3(0.38, 0.78, 0.96), Accent)
	rimBrightness := mix(0.86, 1.0, max(Hover, Contrast)) * panelRimScale
	glassRGB = glassRGB + rimCol*(rim*rimBrightness*(1.0+0.30*Accent))
	if Accent > 0.5 {
		glassRGB = glassRGB + vec3(0.05, 0.20, 0.30)*(0.11+0.13*bezelCurve)
	}
	glassRGB = clamp(glassRGB, vec3(0.0), vec3(1.0))
	finalA := alpha * cov
	return vec4(glassRGB*finalA, finalA)
}
`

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
//   1. Hardware Gaussian-blurred backdrop (BackdropBlur)
//   2. Saturation boost to counteract Gaussian color averaging
//   3. WinUI Exclusion lift (gives darkroom/shadow surfaces tactile frosted depth)
//   4. True W3C Luminosity blend (SetLum preserving backdrop hue & chroma while pinning brightness)
//   5. Low-opacity Surface Tint + subtle vertical ambient catchlight sheen
//   6. Seamless 1:1 physical-pixel monochrome frosted acrylic micro-grain
//   7. Fluent 2 directional 1px specular bevel rim for floating overlays
//   8. Clean premultiplied-alpha un-premultiplication over Windows 11 Mica / macOS Vibrancy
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
		micaRGB := tintCol + vec3(sheen * 0.90)
		col = mix(micaRGB, inAppRGB, contentCov)
		alpha = mix(MicaAlpha, 1.0, contentCov)
	} else {
		col = inAppRGB
		alpha = 1.0
	}

	// 7. Crisp 1:1 physical-pixel monochrome frosted acrylic micro-grain.
	if NoiseAmt > 0.0001 {
		px := floor(pos * max(pixelScale(), 1.0))
		col = col + vec3(acrylicNoise(px) * NoiseAmt)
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

		pw := 1.0 / max(pixelScale(), 1.0)
		rimW := max(1.0, pw)
		rimMask := 1.0 - smoothstep(rimW * 0.35, rimW * 1.35, inDist)

		topLight := clamp(-nrm.y, 0.0, 1.0)
		botShade := clamp(nrm.y, 0.0, 1.0)
		rimCol := vec3(1.0, 1.0, 1.0)
		rimA := mix(0.105, 0.20, topLight) * (1.0 - 0.32 * botShade)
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
	dialShaderOnce  sync.Once
	dialFig2Shader  *shader.Shader
	uDialWheelRad   shader.Uniform
	uDialActive     shader.Uniform
	uDialOuterR     shader.Uniform
	uDialCenterY    shader.Uniform
	uDialMode       shader.Uniform
	uDialTint       shader.Uniform
	uDialFrost      shader.Uniform
	uDialWinActive  shader.Uniform
	uDialContrast   shader.Uniform
	uDialRootVeil   shader.Uniform
	uDialHasAcrylic shader.Uniform

	pillShaderOnce       sync.Once
	stagePillGlassShader *shader.Shader
	uPillRadius          shader.Uniform
	uPillMode            shader.Uniform
	uPillTint            shader.Uniform
	uPillFrost           shader.Uniform
	uPillHover           shader.Uniform
	uPillWinActive       shader.Uniform
	uPillAccent          shader.Uniform
	uPillContrast        shader.Uniform
	uPillRootVeil        shader.Uniform
	uPillRailW           shader.Uniform
	uPillHasAcrylic      shader.Uniform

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

func ensureDialShader() {
	dialShaderOnce.Do(func() {
		dialFig2Shader = shader.MustCompile(dialFig2ShaderSrc)
		uDialWheelRad = dialFig2Shader.Uniform("WheelRad")
		uDialActive = dialFig2Shader.Uniform("Active")
		uDialOuterR = dialFig2Shader.Uniform("OuterR")
		uDialCenterY = dialFig2Shader.Uniform("CenterY")
		uDialMode = dialFig2Shader.Uniform("Mode")
		uDialTint = dialFig2Shader.Uniform("Tint")
		uDialFrost = dialFig2Shader.Uniform("Frost")
		uDialWinActive = dialFig2Shader.Uniform("WinActive")
		uDialContrast = dialFig2Shader.Uniform("Contrast")
		uDialRootVeil = dialFig2Shader.Uniform("RootVeil")
		uDialHasAcrylic = dialFig2Shader.Uniform("HasAcrylic")
	})
}

func ensureStagePillShader() {
	pillShaderOnce.Do(func() {
		stagePillGlassShader = shader.MustCompile(stagePillGlassShaderSrc)
		uPillRadius = stagePillGlassShader.Uniform("Radius")
		uPillMode = stagePillGlassShader.Uniform("Mode")
		uPillTint = stagePillGlassShader.Uniform("Tint")
		uPillFrost = stagePillGlassShader.Uniform("Frost")
		uPillHover = stagePillGlassShader.Uniform("Hover")
		uPillWinActive = stagePillGlassShader.Uniform("WinActive")
		uPillAccent = stagePillGlassShader.Uniform("Accent")
		uPillContrast = stagePillGlassShader.Uniform("Contrast")
		uPillRootVeil = stagePillGlassShader.Uniform("RootVeil")
		uPillRailW = stagePillGlassShader.Uniform("RailW")
		uPillHasAcrylic = stagePillGlassShader.Uniform("HasAcrylic")
	})
}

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

func acrylicShaderReady(p *myui.Painter) bool {
	return p != nil && p.Accelerated()
}

func (d *DialState) drawGlass(p *myui.Painter, r myui.Rect, blur, wheelRad, active, outerR, centerY, mode, tint, frost, winAct, contrastF, rootVeil, hasAcrF float32) {
	ensureDialShader()
	if d.vals == nil {
		d.vals = dialFig2Shader.NewValues()
	}
	d.vals.
		Float(uDialWheelRad, wheelRad).
		Float(uDialActive, active).
		Float(uDialOuterR, outerR).
		Float(uDialCenterY, centerY).
		Float(uDialMode, mode).
		Float(uDialTint, tint).
		Float(uDialFrost, frost).
		Float(uDialWinActive, winAct).
		Float(uDialContrast, contrastF).
		Float(uDialRootVeil, rootVeil).
		Float(uDialHasAcrylic, hasAcrF)
	dialFig2Shader.Draw(p, r, shader.Options{
		BackdropBlur: blur,
		Values:       d.vals,
	})
}

func (a *AppUI) drawStagePillGlass(p *myui.Painter, r myui.Rect, blur, radius, mode, tint, frost, hoverF, winActF, accentF, contrastF, rootVeil, railW, hasAcrF float32) {
	ensureStagePillShader()
	if a.pillVals == nil {
		a.pillVals = stagePillGlassShader.NewValues()
	}
	a.pillVals.
		Float(uPillRadius, radius).
		Float(uPillMode, mode).
		Float(uPillTint, tint).
		Float(uPillFrost, frost).
		Float(uPillHover, hoverF).
		Float(uPillWinActive, winActF).
		Float(uPillAccent, accentF).
		Float(uPillContrast, contrastF).
		Float(uPillRootVeil, rootVeil).
		Float(uPillRailW, railW).
		Float(uPillHasAcrylic, hasAcrF)
	stagePillGlassShader.Draw(p, r, shader.Options{
		BackdropBlur: blur,
		Values:       a.pillVals,
	})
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
