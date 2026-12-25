package editor

import (
	"image"
	"image/color"
	"math"
)

const (
	MaxStraightenDeg    = 45.0
	MaxPerspectiveVal   = 30.0
	MagneticZeroSnapDeg = 0.30 // ±0.3° magnetic snap-to-zero
	MagneticZeroSnapKey = 0.45 // magnetic snap-to-zero on keystone dial
)

// SnapStraighten clamps angleDeg to [-45°, +45°] and applies ±0.3° magnetic snap to 0.0°.
func SnapStraighten(angleDeg float64) float64 {
	clamped := clampF(angleDeg, -MaxStraightenDeg, MaxStraightenDeg)
	if math.Abs(clamped) <= MagneticZeroSnapDeg {
		return 0.0
	}
	return math.Round(clamped*10) / 10
}

// SnapPerspective clamps perspective v to [-30, +30] and applies magnetic snap to 0.0.
func SnapPerspective(v float64) float64 {
	clamped := clampF(v, -MaxPerspectiveVal, MaxPerspectiveVal)
	if math.Abs(clamped) <= MagneticZeroSnapKey {
		return 0.0
	}
	return math.Round(clamped*10) / 10
}

// AngleFromRulerLine computes the corrective delta angle (in degrees) needed to level a user-drawn line
// (dx, dy in screen/oriented pixel coordinates). Lines closer to horizontal level to 0°; lines closer to
// vertical plumb to 90° so architectural verticals and horizons both work seamlessly.
func AngleFromRulerLine(dx, dy float64) float64 {
	if math.Hypot(dx, dy) < 1e-4 {
		return 0
	}
	if math.Abs(dx) >= math.Abs(dy) {
		if dx < 0 {
			dx, dy = -dx, -dy
		}
		return -math.Atan2(dy, dx) * 180.0 / math.Pi
	}
	if dy < 0 {
		dx, dy = -dx, -dy
	}
	return math.Atan2(dx, dy) * 180.0 / math.Pi
}

// StraightenZoom computes the exact minimum auto-zoom scale factor so rotating an image
// of aspect ratio (w/h) by angleDeg produces zero black corners inside the unrotated frame:
//
//	k(θ, r) = cos(|θ|) + max(r, 1/r) * sin(|θ|)
func StraightenZoom(angleDeg, aspect float64) float64 {
	if math.Abs(angleDeg) < 1e-5 || aspect <= 0 {
		return 1.0
	}
	rad := math.Abs(angleDeg) * math.Pi / 180.0
	rMax := aspect
	if inv := 1.0 / aspect; inv > rMax {
		rMax = inv
	}
	return math.Cos(rad) + rMax*math.Sin(rad)
}

// BuildUVHomography synthesizes the exact 3x3 projective homography rows [H0, H1, H2] mapping
// oriented normalized UV [su, sv, 1]^T -> source oriented UV [su', sv', 1] (after perspective divide)
// for combined StraightenDeg [-45..+45], PerspectiveV [-30..+30], and PerspectiveH [-30..+30],
// automatically computing the exact minimum center-anchored AutoZoom so all 4 frame corners remain
// strictly inside [0..1]^2 with zero black border triangles.
func BuildUVHomography(straightenDeg, perspV, perspH, aspect float64) (h0, h1, h2 [3]float64, autoZoom float64) {
	if aspect <= 0.01 || math.IsNaN(aspect) {
		aspect = 1.0
	}
	hasRoll := math.Abs(straightenDeg) > 1e-4
	hasPersp := math.Abs(perspV) > 1e-3 || math.Abs(perspH) > 1e-3
	if !hasRoll && !hasPersp {
		return [3]float64{1, 0, 0}, [3]float64{0, 1, 0}, [3]float64{0, 0, 1}, 1.0
	}

	// Pure 2D roll fast path (100% identical to StraightenZoom)
	if !hasPersp {
		z := StraightenZoom(straightenDeg, aspect)
		invZ := 1.0 / math.Max(z, 1.0)
		rad := -straightenDeg * math.Pi / 180.0
		cs, sn := math.Cos(rad), math.Sin(rad)
		// dx = (su - 0.5) * aspect * invZ, dy = (sv - 0.5) * invZ
		// su' = (dx*cs - dy*sn)/aspect + 0.5 = (su - 0.5)*(invZ*cs) - (sv - 0.5)*(invZ*sn/aspect) + 0.5
		// sv' = (dx*sn + dy*cs) + 0.5        = (su - 0.5)*(aspect*invZ*sn) + (sv - 0.5)*(invZ*cs) + 0.5
		a00 := invZ * cs
		a01 := -invZ * sn / aspect
		a02 := 0.5 - 0.5*a00 - 0.5*a01

		a10 := aspect * invZ * sn
		a11 := invZ * cs
		a12 := 0.5 - 0.5*a10 - 0.5*a11
		return [3]float64{a00, a01, a02}, [3]float64{a10, a11, a12}, [3]float64{0, 0, 1}, z
	}

	// Full 3D center-pivoted plane-intersection homography: R = R_z(roll) * R_x(pitch) * R_y(yaw)
	roll := straightenDeg * math.Pi / 180.0
	pitch := (clampF(perspV, -MaxPerspectiveVal, MaxPerspectiveVal) / MaxPerspectiveVal) * (18.0 * math.Pi / 180.0)
	yaw := -(clampF(perspH, -MaxPerspectiveVal, MaxPerspectiveVal) / MaxPerspectiveVal) * (18.0 * math.Pi / 180.0)

	cr, sr := math.Cos(roll), math.Sin(roll)
	cp, sp := math.Cos(pitch), math.Sin(pitch)
	cy, sy := math.Cos(yaw), math.Sin(yaw)

	// R_x(pitch) * R_y(yaw):
	// [ cy,       0,   sy    ]
	// [ sp*sy,   cp,  -sp*cy ]
	// [ -cp*sy,  sp,   cp*cy ]
	b00, b01, b02 := cy, 0.0, sy
	b10, b11, b12 := sp*sy, cp, -sp*cy
	b20, b21, b22 := -cp*sy, sp, cp*cy

	// R = R_z(roll) * B:
	r00 := cr*b00 - sr*b10
	r01 := cr*b01 - sr*b11
	r02 := cr*b02 - sr*b12
	r10 := sr*b00 + cr*b10
	r11 := sr*b01 + cr*b11
	r12 := sr*b02 + cr*b12
	r20, r21, r22 := b20, b21, b22

	// q(x0, y0) = R^T * [x0, y0, f]^T:
	// q.x = r00*x0 + r10*y0 + r20*f
	// q.y = r01*x0 + r11*y0 + r21*f
	// q.z = r02*x0 + r12*y0 + r22*f
	// c   = R^T * [0, 0, f]^T = [r20*f, r21*f, r22*f]
	// X = (c.z * q.x - c.x * q.z) / q.z
	// Y = (c.z * q.y - c.y * q.z) / q.z
	f := 1.65 * math.Max(aspect, 1.0)
	cx, cy3, cz := r20*f, r21*f, r22*f

	// Linear numerator coefficients in (x0, y0):
	// numX = nxX*x0 + nxY*y0   (constant term vanishes identically because (0,0) is an exact fixed point!)
	// numY = nyX*x0 + nyY*y0
	// den  = r02*x0 + r12*y0 + cz
	nxX := cz*r00 - cx*r02
	nxY := cz*r10 - cx*r12
	nyX := cz*r01 - cy3*r02
	nyY := cz*r11 - cy3*r12

	halfX := 0.5 * aspect
	halfY := 0.5
	corners := [4][2]float64{
		{-halfX, -halfY},
		{halfX, -halfY},
		{-halfX, halfY},
		{halfX, halfY},
	}

	fits := func(zoom float64) bool {
		inv := 1.0 / zoom
		for _, pt := range corners {
			x0 := pt[0] * inv
			y0 := pt[1] * inv
			den := r02*x0 + r12*y0 + cz
			if den <= 1e-4 {
				return false
			}
			X := (nxX*x0 + nxY*y0) / den
			Y := (nyX*x0 + nyY*y0) / den
			if math.Abs(X) > halfX-1e-7 || math.Abs(Y) > halfY-1e-7 {
				return false
			}
		}
		return true
	}

	autoZoom = 1.0
	if !fits(1.0) {
		lo, hi := 1.0, 8.0
		for !fits(hi) && hi < 64.0 {
			hi *= 2.0
		}
		for iter := 0; iter < 28; iter++ {
			mid := 0.5 * (lo + hi)
			if fits(mid) {
				hi = mid
			} else {
				lo = mid
			}
		}
		autoZoom = hi * 1.0005 // microscopic safety margin against float32 rounding at corners
	}

	invZ := 1.0 / autoZoom
	// Express x0 = (su - 0.5) * aspect * invZ = kx * su - 0.5 * kx
	//         y0 = (sv - 0.5) * invZ          = ky * sv - 0.5 * ky
	kx := aspect * invZ
	ky := invZ

	// den(su, sv) = dU*su + dV*sv + dC
	dU := r02 * kx
	dV := r12 * ky
	dC := cz - 0.5*dU - 0.5*dV

	// X(su, sv) = (xU*su + xV*sv + xC) / den;  su' = X/aspect + 0.5 = ((xU/aspect + 0.5*dU)*su + ...) / den
	xU := nxX * kx
	xV := nxY * ky
	xC := -0.5*xU - 0.5*xV

	yU := nyX * kx
	yV := nyY * ky
	yC := -0.5*yU - 0.5*yV

	invAsp := 1.0 / aspect
	h0 = [3]float64{xU*invAsp + 0.5*dU, xV*invAsp + 0.5*dV, xC*invAsp + 0.5*dC}
	h1 = [3]float64{yU + 0.5*dU, yV + 0.5*dV, yC + 0.5*dC}
	h2 = [3]float64{dU, dV, dC}
	return h0, h1, h2, autoZoom
}

// EvalUVHomography applies (h0, h1, h2) to normalized oriented coordinates (su, sv).
func EvalUVHomography(h0, h1, h2 [3]float64, su, sv float64) (float64, float64) {
	w := h2[0]*su + h2[1]*sv + h2[2]
	if w <= 1e-6 {
		return -1, -1
	}
	invW := 1.0 / w
	return (h0[0]*su + h0[1]*sv + h0[2]) * invW, (h1[0]*su + h1[1]*sv + h1[2]) * invW
}

// FitCropToAspect computes the largest centered CropRect inside an image of dimensions (imgW, imgH)
// matching targetAspect (width/height). If targetAspect <= 0, returns FullCrop().
func FitCropToAspect(imgW, imgH, targetAspect float64) CropRect {
	if targetAspect <= 0 || imgW <= 0 || imgH <= 0 {
		return FullCrop()
	}
	curAspect := imgW / imgH
	if math.Abs(curAspect-targetAspect) < 0.005 {
		return FullCrop()
	}
	if targetAspect > curAspect {
		hFrac := curAspect / targetAspect
		margin := (1.0 - hFrac) / 2.0
		return CropRect{Left: 0, Top: margin, Right: 1, Bottom: 1 - margin}
	}
	wFrac := targetAspect / curAspect
	margin := (1.0 - wFrac) / 2.0
	return CropRect{Left: margin, Top: 0, Right: 1 - margin, Bottom: 1}
}

// ConstrainCropResize adjusts a dragged corner/edge handle to respect targetAspect (in pixel coordinates)
// while keeping the opposite anchor fixed inside [0..1]^2.
func ConstrainCropResize(c CropRect, handle string, imgW, imgH, targetAspect float64) CropRect {
	return ConstrainCropResizeSymmetric(c, CropRect{}, handle, imgW, imgH, targetAspect, false)
}

// ConstrainCropResizeSymmetric supports both opposite-corner anchoring and Alt-held center-symmetric resizing.
func ConstrainCropResizeSymmetric(c, start CropRect, handle string, imgW, imgH, targetAspect float64, symmetric bool) CropRect {
	const minSpan = 0.05
	if symmetric && start.IsValid() {
		cx := 0.5 * (start.Left + start.Right)
		cy := 0.5 * (start.Top + start.Bottom)
		maxHalfW := math.Min(cx, 1.0-cx)
		maxHalfH := math.Min(cy, 1.0-cy)

		var halfW, halfH float64
		switch handle {
		case "tl", "bl", "l":
			halfW = clampF(cx-c.Left, minSpan*0.5, maxHalfW)
		case "tr", "br", "r":
			halfW = clampF(c.Right-cx, minSpan*0.5, maxHalfW)
		default:
			halfW = 0.5 * start.Width()
		}
		switch handle {
		case "tl", "tr", "t":
			halfH = clampF(cy-c.Top, minSpan*0.5, maxHalfH)
		case "bl", "br", "b":
			halfH = clampF(c.Bottom-cy, minSpan*0.5, maxHalfH)
		default:
			halfH = 0.5 * start.Height()
		}

		if targetAspect > 0 && imgW > 0 && imgH > 0 {
			normRatio := targetAspect * (imgH / imgW)
			limHalfW := math.Min(maxHalfW, maxHalfH*normRatio)
			if handle == "t" || handle == "b" {
				halfW = clampF(halfH*normRatio, math.Min(minSpan*0.5, limHalfW), limHalfW)
			} else {
				halfW = clampF(halfW, math.Min(minSpan*0.5, limHalfW), limHalfW)
			}
			halfH = halfW / normRatio
		}
		out := CropRect{Left: cx - halfW, Top: cy - halfH, Right: cx + halfW, Bottom: cy + halfH}
		out.Clamp()
		return out
	}

	switch handle {
	case "tl":
		c.Right = clampF(c.Right, minSpan, 1)
		c.Bottom = clampF(c.Bottom, minSpan, 1)
		c.Left = clampF(c.Left, 0, c.Right-minSpan)
		c.Top = clampF(c.Top, 0, c.Bottom-minSpan)
	case "tr":
		c.Left = clampF(c.Left, 0, 1-minSpan)
		c.Bottom = clampF(c.Bottom, minSpan, 1)
		c.Right = clampF(c.Right, c.Left+minSpan, 1)
		c.Top = clampF(c.Top, 0, c.Bottom-minSpan)
	case "bl":
		c.Right = clampF(c.Right, minSpan, 1)
		c.Top = clampF(c.Top, 0, 1-minSpan)
		c.Left = clampF(c.Left, 0, c.Right-minSpan)
		c.Bottom = clampF(c.Bottom, c.Top+minSpan, 1)
	case "br":
		c.Left = clampF(c.Left, 0, 1-minSpan)
		c.Top = clampF(c.Top, 0, 1-minSpan)
		c.Right = clampF(c.Right, c.Left+minSpan, 1)
		c.Bottom = clampF(c.Bottom, c.Top+minSpan, 1)
	case "l":
		c.Right = clampF(c.Right, minSpan, 1)
		c.Top = clampF(c.Top, 0, 1-minSpan)
		c.Bottom = clampF(c.Bottom, c.Top+minSpan, 1)
		c.Left = clampF(c.Left, 0, c.Right-minSpan)
	case "r":
		c.Left = clampF(c.Left, 0, 1-minSpan)
		c.Top = clampF(c.Top, 0, 1-minSpan)
		c.Bottom = clampF(c.Bottom, c.Top+minSpan, 1)
		c.Right = clampF(c.Right, c.Left+minSpan, 1)
	case "t":
		c.Bottom = clampF(c.Bottom, minSpan, 1)
		c.Left = clampF(c.Left, 0, 1-minSpan)
		c.Right = clampF(c.Right, c.Left+minSpan, 1)
		c.Top = clampF(c.Top, 0, c.Bottom-minSpan)
	case "b":
		c.Top = clampF(c.Top, 0, 1-minSpan)
		c.Left = clampF(c.Left, 0, 1-minSpan)
		c.Right = clampF(c.Right, c.Left+minSpan, 1)
		c.Bottom = clampF(c.Bottom, c.Top+minSpan, 1)
	default:
		c.Clamp()
	}

	if targetAspect <= 0 || imgW <= 0 || imgH <= 0 {
		return c
	}
	normRatio := targetAspect * (imgH / imgW)
	minW := math.Max(minSpan, minSpan*normRatio)
	minH := math.Max(minSpan, minSpan/normRatio)

	switch handle {
	case "tl":
		maxW := math.Min(c.Right, c.Bottom*normRatio)
		w := clampF(c.Right-c.Left, math.Min(minW, maxW), maxW)
		h := w / normRatio
		c.Left = c.Right - w
		c.Top = c.Bottom - h
	case "tr":
		maxW := math.Min(1-c.Left, c.Bottom*normRatio)
		w := clampF(c.Right-c.Left, math.Min(minW, maxW), maxW)
		h := w / normRatio
		c.Right = c.Left + w
		c.Top = c.Bottom - h
	case "bl":
		maxW := math.Min(c.Right, (1-c.Top)*normRatio)
		w := clampF(c.Right-c.Left, math.Min(minW, maxW), maxW)
		h := w / normRatio
		c.Left = c.Right - w
		c.Bottom = c.Top + h
	case "br":
		maxW := math.Min(1-c.Left, (1-c.Top)*normRatio)
		w := clampF(c.Right-c.Left, math.Min(minW, maxW), maxW)
		h := w / normRatio
		c.Right = c.Left + w
		c.Bottom = c.Top + h
	case "l", "r":
		cy := (c.Top + c.Bottom) / 2
		availW := 1 - c.Left
		if handle == "l" {
			availW = c.Right
		}
		maxW := math.Min(availW, normRatio)
		w := clampF(c.Right-c.Left, math.Min(minW, maxW), maxW)
		h := w / normRatio
		if handle == "l" {
			c.Left = c.Right - w
		} else {
			c.Right = c.Left + w
		}
		c.Top = clampF(cy-h/2, 0, 1-h)
		c.Bottom = c.Top + h
	case "t", "b":
		cx := (c.Left + c.Right) / 2
		availH := 1 - c.Top
		if handle == "t" {
			availH = c.Bottom
		}
		maxH := math.Min(availH, 1.0/normRatio)
		h := clampF(c.Bottom-c.Top, math.Min(minH, maxH), maxH)
		w := h * normRatio
		if handle == "t" {
			c.Top = c.Bottom - h
		} else {
			c.Bottom = c.Top + h
		}
		c.Left = clampF(cx-w/2, 0, 1-w)
		c.Right = c.Left + w
	}
	c.Clamp()
	return c
}

// ComputeSmartTrimBounds detects uniform solid-color or transparent borders on any edge of img
// within per-channel tolerance [0..255] and returns the tight inner content rectangle.
// If the entire image is uniform (or empty/1px), it returns img.Bounds() unchanged so callers
// never receive an empty crop rectangle.
func ComputeSmartTrimBounds(img image.Image, tolerance uint8) image.Rectangle {
	if img == nil {
		return image.Rectangle{}
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 1 || h <= 1 {
		return b
	}

	tol := int(tolerance)
	pixAt := func(x, y int) color.NRGBA {
		return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
	}
	if nrgba, ok := img.(*image.NRGBA); ok {
		pixAt = func(x, y int) color.NRGBA { return nrgba.NRGBAAt(x, y) }
	} else if rgba, ok := img.(*image.RGBA); ok {
		pixAt = func(x, y int) color.NRGBA {
			c := rgba.RGBAAt(x, y)
			if c.A == 255 || c.A == 0 {
				return color.NRGBA{R: c.R, G: c.G, B: c.B, A: c.A}
			}
			a := uint32(c.A)
			return color.NRGBA{
				R: uint8(min((uint32(c.R)*255+a/2)/a, 255)),
				G: uint8(min((uint32(c.G)*255+a/2)/a, 255)),
				B: uint8(min((uint32(c.B)*255+a/2)/a, 255)),
				A: c.A,
			}
		}
	}

	absDiff := func(a, b uint8) int {
		d := int(a) - int(b)
		if d < 0 {
			return -d
		}
		return d
	}
	matchRef := func(px, ref color.NRGBA) bool {
		if int(ref.A) <= tol {
			return int(px.A) <= tol
		}
		return absDiff(px.A, ref.A) <= tol &&
			absDiff(px.R, ref.R) <= tol &&
			absDiff(px.G, ref.G) <= tol &&
			absDiff(px.B, ref.B) <= tol
	}

	minX, minY, maxX, maxY := b.Min.X, b.Min.Y, b.Max.X, b.Max.Y

	// 1. Trim top uniform/transparent border if top-left & top-right corners agree.
	if tl, tr := pixAt(minX, minY), pixAt(maxX-1, minY); matchRef(tr, tl) {
		for minY < maxY {
			allMatch := true
			for x := minX; x < maxX; x++ {
				if !matchRef(pixAt(x, minY), tl) {
					allMatch = false
					break
				}
			}
			if !allMatch {
				break
			}
			minY++
		}
	}
	if minY >= maxY {
		return b
	}

	// 2. Trim bottom uniform/transparent border if bottom-left & bottom-right corners agree.
	if bl, br := pixAt(minX, maxY-1), pixAt(maxX-1, maxY-1); matchRef(br, bl) {
		for maxY > minY {
			allMatch := true
			for x := minX; x < maxX; x++ {
				if !matchRef(pixAt(x, maxY-1), bl) {
					allMatch = false
					break
				}
			}
			if !allMatch {
				break
			}
			maxY--
		}
	}
	if minY >= maxY {
		return b
	}

	// 3. Trim left uniform/transparent border along remaining [minY, maxY).
	if tl, bl := pixAt(minX, minY), pixAt(minX, maxY-1); matchRef(bl, tl) {
		for minX < maxX {
			allMatch := true
			for y := minY; y < maxY; y++ {
				if !matchRef(pixAt(minX, y), tl) {
					allMatch = false
					break
				}
			}
			if !allMatch {
				break
			}
			minX++
		}
	}
	if minX >= maxX {
		return b
	}

	// 4. Trim right uniform/transparent border along remaining [minY, maxY).
	if tr, br := pixAt(maxX-1, minY), pixAt(maxX-1, maxY-1); matchRef(br, tr) {
		for maxX > minX {
			allMatch := true
			for y := minY; y < maxY; y++ {
				if !matchRef(pixAt(maxX-1, y), tr) {
					allMatch = false
					break
				}
			}
			if !allMatch {
				break
			}
			maxX--
		}
	}
	if minX >= maxX || minY >= maxY {
		return b
	}
	return image.Rect(minX, minY, maxX, maxY)
}

// SmartTrimCropRect converts ComputeSmartTrimBounds(img, tolerance) into a normalized CropRect,
// reporting trimmed=true when at least one border pixel was removed.
func SmartTrimCropRect(img image.Image, tolerance uint8) (CropRect, bool) {
	if img == nil {
		return FullCrop(), false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 1 || h <= 1 {
		return FullCrop(), false
	}
	trimmed := ComputeSmartTrimBounds(img, tolerance)
	if trimmed == b || trimmed.Empty() {
		return FullCrop(), false
	}
	cr := CropRect{
		Left:   float64(trimmed.Min.X-b.Min.X) / float64(w),
		Top:    float64(trimmed.Min.Y-b.Min.Y) / float64(h),
		Right:  float64(trimmed.Max.X-b.Min.X) / float64(w),
		Bottom: float64(trimmed.Max.Y-b.Min.Y) / float64(h),
	}
	cr.Clamp()
	return cr, !cr.IsFull()
}
