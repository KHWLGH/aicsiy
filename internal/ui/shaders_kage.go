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
	cylLight := pow(clamp(cos(theta*1.12), 0.0, 1.0), 1.35)
	activeMod := 0.76 + 0.24*WinActive

	// Bounded Snell's-law bezel refraction + radial convex magnification + subtle R/G/B dispersion
	nrm := vec2(dx, dy) / max(dist, 0.001)
	bezelW := min(34.0, min(rs.x, rs.y)*0.50)
	bezelCurve := clamp(1.0-inDist/max(bezelW, 1.0), 0.0, 1.0)
	refrK := mix(0.85, 0.45, Frost)
	disp := 0.035 * (1.0 - Frost)
	sG := bezelW * refrK * glassLens(inDist, bezelW)

	maxPull := max(rs*0.5-vec2(bezelW*refrK*(1.0+disp)), vec2(0.0))
	rawPull := vec2(dx/(max(rs.x*0.5, 1.0))*18.0, (pos.y-rs.y*0.55)*0.12) * (1.0 - Frost)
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

	wetGloss := mix(1.0, 0.42, Frost)
	domeSheen := smoothstep(rs.y, 0.0, pos.y) * (0.052 + 0.040*cylLight) * activeMod
	meniscus := pow(bezelCurve, 1.65) * (0.085 + 0.22*cylLight*wetGloss) * activeMod
	outerRim := smoothstep(1.5+0.55*Contrast, 0.0, abs(outerEdge-0.72)) * (0.204 + 0.26*Contrast + 0.527*cylLight*wetGloss) * activeMod

	// Subtle rotating caustic shimmer locked gently to wheel motion
	wheelTheta := theta - WheelRad
	caustic := (sin(wheelTheta*18.0)*0.5 + 0.5) * 0.015 * cylLight * bezelCurve * wetGloss * activeMod

	luma := dot(photoRGB, vec3(0.2126, 0.7152, 0.0722))
	vib := clamp(mix(vec3(luma), photoRGB, mix(1.22, 1.38, Frost)), vec3(0.0), vec3(1.0))

	brightGuard := smoothstep(0.66, 0.98, luma) * (0.18 * (1.0 - Tint*0.65) * (1.0 - Frost*0.4))
	clearBase := clamp(vib*(0.96-brightGuard)+vec3(0.018, 0.018, 0.020), vec3(0.0), vec3(1.0))
	frostBase := clamp(vib*0.76+vec3(0.098, 0.098, 0.104), vec3(0.0), vec3(1.0))
	smokedTint := vec3(0.082, 0.082, 0.088)
	tintWeight := clamp(mix(0.05, 0.16, Frost)+Tint*mix(0.83, 0.75, Frost), 0.05, 0.92)

	roamRGB := mix(mix(clearBase, frostBase, Frost), smokedTint, tintWeight) + vec3(0.96, 0.96, 0.98)*(domeSheen+meniscus+caustic)
	roamA := 1.0

	var glassRGB vec3
	var alpha float
	if isAcrylic {
		acrBase := mix(vec3(0.158, 0.158, 0.166), vec3(0.134, 0.134, 0.140), Frost)
		acrRGB := mix(acrBase, smokedTint, Tint*0.65) + vec3(0.96, 0.96, 0.98)*(domeSheen+meniscus+caustic)
		acrA := clamp(mix(0.18, 0.44, Frost)+Tint*mix(0.64, 0.46, Frost)+meniscus*0.52+outerRim*0.58, 0.0, 0.94)
		glassRGB = mix(acrRGB, roamRGB, contentCov)
		alpha = mix(acrA, roamA, solidCov)
	} else {
		glassRGB = roamRGB
		alpha = roamA
	}

	// Luminous top-lit specular glass crown rim arc
	glassRGB = glassRGB + vec3(0.96, 0.96, 0.98)*outerRim
	if Active > 0.5 {
		crown := smoothstep(26.0, 0.0, abs(dx)) * smoothstep(3.0, 0.0, inDist) * 0.22
		glassRGB = glassRGB + vec3(0.22, 0.74, 0.98)*crown
	}
	glassRGB = clamp(glassRGB, vec3(0.0), vec3(1.0))
	outA := alpha * cov
	return vec4(glassRGB*outA, outA)
}
`

// stagePillGlassShaderSrc renders physical iOS-style 3D Liquid Glass ("透明") and domestic-Android-inspired
// matte Frosted Glass ("磨砂"), with independent Tint Concentration ("着色浓度").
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

	// Generous curved liquid bezel + convex droplet center magnification in Clear ("透明") mode
	maxBezel := 28.0
	if Mode >= 2.5 && Mode < 4.5 {
		maxBezel = 32.0
	} else if Mode >= 4.5 {
		maxBezel = 26.0
	}
	bezelW := min(maxBezel, min(rs.x, rs.y)*0.50)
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

	// Bounded Snell's-law bezel refraction + subtle R/G/B dispersion + clamped convex droplet magnification
	refrK := mix(0.85, 0.45, Frost)
	disp := 0.035 * (1.0 - Frost)
	shiftG := bezelW * refrK * glassLens(inDist, bezelW)

	magScale := 0.145 * (1.0 - Frost)
	if Mode >= 2.5 {
		magScale = 0.045 * (1.0 - Frost)
	}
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

	// 3D surface normal tilt & Schlick Fresnel + iOS dual-corner wet specular highlights
	uRim := clamp(1.0-inDist/max(bezelW, 1.0), 0.0, 0.99)
	slope3D := (uRim / max(sqrt(1.0-uRim*uRim), 0.09)) * mix(1.35, 0.65, Frost)
	n3 := normalize(vec3(grad*slope3D, 1.0))
	cosI := clamp(n3.z, 0.0, 1.0)
	t4 := 1.0 - cosI
	t42 := t4 * t4
	fresnel := 0.055 + 0.945*(t42*t42)

	keyDot := clamp(dot(grad, vec2(-0.38, -0.925)), 0.0, 1.0)
	causticDot := clamp(dot(grad, vec2(0.36, 0.933)), 0.0, 1.0)
	activeMod := 0.76 + 0.24*WinActive

	wetGloss := mix(1.0, 0.42, Frost)
	bezelTilt := smoothstep(0.0, 0.22, uRim)
	domeSheen := pow(clamp(1.0-pos.y/max(rs.y, 1.0), 0.0, 1.0), 1.65) * (0.048 + 0.026*Hover) * activeMod
	meniscus := fresnel * (0.09 + (0.28*pow(keyDot, 1.6)+0.14*(causticDot*causticDot))*wetGloss*bezelTilt + 0.04*Hover) * activeMod
	rim := smoothstep(1.35+0.55*Contrast, 0.0, abs(inDist-0.60)) * (0.24 + 0.26*Contrast + 0.56*keyDot*wetGloss + 0.26*causticDot*wetGloss + 0.14*Hover) * activeMod

	// Subtle internal thickness shadow just inside the bevel to anchor 3D physical volume
	innerDepth := smoothstep(0.0, bezelW*0.45, inDist) * (1.0 - smoothstep(bezelW*0.45, bezelW, inDist)) * 0.085 * (1.0 - Frost*0.5)

	luma := dot(photoRGB, vec3(0.2126, 0.7152, 0.0722))

	var glassRGB vec3
	var alpha float
	if Mode < 2.5 {
		// Floating Stage Capsules (TopBar, BottomDock, Filmstrip, Welcome Pill):
		// Over painted content, alpha is 1.0 so 100% of background light refracts cleanly through the lens!
		vib := clamp(mix(vec3(luma), photoRGB, mix(1.22, 1.38, Frost)), vec3(0.0), vec3(1.0))

		// Gentle highlight guard over blazing white clouds so crisp white icons stay readable even at 0% Tint
		brightGuard := smoothstep(0.66, 0.98, luma) * (0.20 * (1.0 - Tint*0.65) * (1.0 - Frost*0.4))
		clearTrans := clamp(vib*(0.97-brightGuard)+vec3(0.016, 0.016, 0.018), vec3(0.0), vec3(1.0)) * (1.0 - innerDepth)
		frostTrans := clamp(vib*0.76+vec3(0.100, 0.100, 0.106), vec3(0.0), vec3(1.0))
		baseTrans := mix(clearTrans, frostTrans, Frost)

		smokedTint := vec3(0.080, 0.080, 0.086)
		tintWeight := clamp(mix(0.04, 0.16, Frost)+Tint*mix(0.84, 0.76, Frost), 0.04, 0.92)
		overPhotoRGB := mix(baseTrans, smokedTint, tintWeight) + vec3(0.026)*Hover + vec3(0.96, 0.96, 0.98)*(domeSheen+meniscus)
		overPhotoA := 1.0

		if Mode < 0.5 || (Mode > 1.5 && HasAcrylic > 0.5) {
			acrBase := mix(vec3(0.158, 0.158, 0.166), vec3(0.134, 0.134, 0.140), Frost)
			acrRGB := mix(acrBase, smokedTint, Tint*0.65) + vec3(0.028)*Hover + vec3(0.96, 0.96, 0.98)*(domeSheen+meniscus)
			acrAlpha := clamp(mix(0.16, 0.42, Frost)+Tint*mix(0.66, 0.48, Frost)+0.05*Hover+meniscus*0.58+rim*0.62, 0.0, 0.95)
			glassRGB = mix(acrRGB, overPhotoRGB, contentCov)
			alpha = mix(acrAlpha, overPhotoA, solidCov)
		} else {
			glassRGB = overPhotoRGB
			alpha = overPhotoA
		}
	} else if Mode < 4.5 {
		// Floating Context Menus, Zoom Popover, Command Palette & Minimap:
		vib := clamp(mix(vec3(luma), photoRGB, 1.24), vec3(0.0), vec3(1.0))
		clearMenu := clamp(vib*0.78+vec3(0.036, 0.036, 0.040), vec3(0.0), vec3(1.0))
		frostMenu := clamp(vib*0.64+vec3(0.090, 0.090, 0.096), vec3(0.0), vec3(1.0))
		menuBase := mix(clearMenu, frostMenu, Frost)
		menuTint := clamp(mix(0.34, 0.46, Frost)+Tint*0.50, 0.30, 0.94)
		overPhotoRGB := mix(menuBase, vec3(0.084, 0.084, 0.090), menuTint) + vec3(0.96, 0.96, 0.98)*(domeSheen*0.72+meniscus*0.65)
		overPhotoA := 1.0

		if Mode < 3.5 {
			overAcrRGB := mix(vec3(0.136, 0.136, 0.144), vec3(0.086, 0.086, 0.092), Tint*0.60) + vec3(0.96, 0.96, 0.98)*(domeSheen*0.76+meniscus*0.65)
			overAcrA := clamp(mix(0.52, 0.72, Frost)+Tint*0.32+meniscus*0.28+rim*0.38, 0.0, 0.95)
			glassRGB = mix(overAcrRGB, overPhotoRGB, contentCov)
			alpha = mix(overAcrA, overPhotoA, solidCov)
		} else {
			glassRGB = overPhotoRGB
			alpha = 1.0
		}
	} else {
		// GNOME-Inspired Split Settings Sheet:
		//   - Left Navigation Sidebar (pos.x < RailW): live Clear/Frosted Liquid Glass with Snell's-law refraction
		//   - Right Content Pane (pos.x >= RailW): luminance-clamped dark velvet (>=9:1 WCAG text contrast)
		splitT := smoothstep(RailW-0.6, RailW+0.6, pos.x)

		// 1. Left Rail Material
		vibRail := clamp(mix(vec3(luma), photoRGB, 1.24), vec3(0.0), vec3(1.0))
		railClear := clamp(vibRail*0.84+vec3(0.032, 0.032, 0.036), vec3(0.0), vec3(1.0))
		railFrost := clamp(vibRail*0.68+vec3(0.094, 0.094, 0.100), vec3(0.0), vec3(1.0))
		railTintW := clamp(mix(0.42, 0.56, Frost)+Tint*0.44, 0.38, 0.94)
		railPhotoRGB := mix(mix(railClear, railFrost, Frost), vec3(0.086, 0.086, 0.092), railTintW) + vec3(0.96, 0.96, 0.98)*(domeSheen*0.68+meniscus*0.60)
		railPhotoA := 1.0

		railAcrRGB := mix(vec3(0.140, 0.140, 0.148), vec3(0.088, 0.088, 0.094), Tint*0.58) + vec3(0.96, 0.96, 0.98)*(domeSheen*0.72+meniscus*0.60)
		railAcrA := clamp(mix(0.48, 0.68, Frost)+Tint*0.34+meniscus*0.26+rim*0.34, 0.0, 0.94)
		railRGB := mix(railAcrRGB, railPhotoRGB, contentCov)
		railA := mix(railAcrA, railPhotoA, solidCov)
		if HasAcrylic <= 0.5 && Mode > 5.5 {
			railRGB = railPhotoRGB
			railA = railPhotoA
		}

		// 2. Right Content Velvet Material (tone-mapped luminance clamp + subtle ambient color)
		targetL := 0.112 + 0.042*(1.0-pow(max(1.0-luma, 0.0), 1.8))
		chroma := clamp(photoRGB-vec3(luma), vec3(-0.35), vec3(0.35))
		velvetRGB := clamp(vec3(targetL)+chroma*mix(0.18, 0.09, Tint)+vec3(0.008, 0.008, 0.010), vec3(0.102), vec3(0.195))
		velvetRGB = velvetRGB + vec3(0.96, 0.96, 0.98)*(domeSheen*0.24+meniscus*0.26)
		velvetA := 0.97
		if HasAcrylic > 0.5 {
			velvetA = mix(clamp(mix(0.84, 0.93, Frost)+Tint*0.08, 0.84, 0.96), 0.97, solidCov)
		}

		glassRGB = mix(railRGB, velvetRGB, splitT)
		alpha = mix(railA, velvetA, splitT)

		seam := smoothstep(0.9, 0.0, abs(pos.x-RailW))
		glassRGB = mix(glassRGB, glassRGB+vec3(0.065), seam*0.65)
	}

	rimCol := mix(vec3(0.96, 0.96, 0.98), vec3(0.32, 0.78, 0.99), Accent)
	rimBrightness := mix(0.82, 1.0, max(Hover, Contrast))
	glassRGB = glassRGB + rimCol*(rim*rimBrightness*(1.0+0.35*Accent))
	if Accent > 0.5 {
		glassRGB = glassRGB + vec3(0.06, 0.24, 0.36)*(0.18+0.24*bezelCurve)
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
		c0 = vec3(0.976, 0.980, 0.988)
		c1 = vec3(0.878, 0.894, 0.918)
	} else {
		c0 = vec3(0.130, 0.130, 0.140)
		c1 = vec3(0.169, 0.169, 0.184)
	}
	col := mix(c0, c1, step(0.5, odd))
	return vec4(col, 1.0)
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
