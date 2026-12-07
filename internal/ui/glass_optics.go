package ui

// glassOpticsKage provides shared Kage shader helpers for Liquid Glass refraction,
// safety-net mirror bounds, backdrop alpha/content detection, and un-premultiplied
// chromatic dispersion across stage pills, floating panels, settings, and the dial.
const glassOpticsKage = `
// glassLens is a normalized convex-meniscus refraction profile: 0 at the bezel's
// inner edge (t >= bezel), rising smoothly to exactly 1.0 at the outer rim (t = 0)
// using Snell's law at IOR 1.5. Bounded to [0, 1] so displacement = scale * glassLens
// never exceeds scale.
func glassLens(t float, bezel float) float {
	if bezel <= 0.0 || t >= bezel {
		return 0.0
	}
	u := clamp(1.0-max(t, 0.0)/bezel, 0.0, 1.0)
	v := 1.0 - u*u*u*u
	a := sqrt(v * sqrt(v))
	b := u * u * u
	n := max(sqrt(a*a+b*b), 0.0001)
	s := b / n
	c := a / n
	st := s / 1.5
	ct := sqrt(1.0 - st*st)
	return (s*ct - c*st) / (c*ct + s*st) / 1.1180340
}

// glassMirrorBox keeps backdrop sample coordinates inside [0.5, rs - 1.0] as a
// safety net (e.g., where the bottom-anchored arc dial is clipped at the viewport bottom).
func glassMirrorBox(q vec2, rs vec2) vec2 {
	hi := max(rs-vec2(1.0), vec2(1.0))
	p := abs(q - vec2(0.5))
	over := max(p-(hi-vec2(0.5)), vec2(0.0))
	return clamp(p-2.0*over+vec2(0.5), vec2(0.5), hi)
}

// glassContentCov detects painted stage content above the translucent Dark Acrylic veil.
func glassContentCov(a float, rootVeil float) float {
	veilCeil := min(rootVeil+0.38, 0.88)
	return smoothstep(rootVeil+0.025, max(veilCeil, rootVeil+0.075), a)
}

// glassUnpremulRGB extracts and un-premultiplies per-channel refracted samples.
func glassUnpremulRGB(bgR vec4, bgG vec4, bgB vec4) vec3 {
	rCh := bgR.r / max(bgR.a, 0.001)
	gCh := bgG.g / max(bgG.a, 0.001)
	bCh := bgB.b / max(bgB.a, 0.001)
	return clamp(vec3(rCh, gCh, bCh), vec3(0.0), vec3(1.0))
}

// glassClampAcrylicRay returns t in [0, 1] along pos -> uvG that remains on painted stage content
// whenever pos sits over painted content (directCov > contentCov) on an OS Acrylic window.
// Both content coverage and raw alpha above rootVeil are checked so bilinear edge texels blended
// with the dark acrylic veil do not dim the refracted bevel.
func glassClampAcrylicRay(pos vec2, uvG vec2, directA float, directCov float, rootVeil float) float {
	tLo := 0.0
	tHi := 1.0
	covThresh := max(directCov*0.99, directCov-0.01)
	aThresh := mix(rootVeil, directA, 0.995)
	for i := 0; i < 8; i++ {
		tMid := (tLo + tHi) * 0.5
		sMid := backdropSample(mix(pos, uvG, tMid))
		cMid := glassContentCov(sMid.a, rootVeil)
		if cMid >= covThresh && sMid.a >= aThresh {
			tLo = tMid
		} else {
			tHi = tMid
		}
	}
	return tLo
}
`
