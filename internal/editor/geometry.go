package editor

import "math"

const (
	MaxStraightenDeg     = 15.0
	MagneticZeroSnapDeg  = 0.30 // ±0.3° magnetic snap-to-zero per blueprint
)

// SnapStraighten clamps angleDeg to [-15°, +15°] and applies ±0.3° magnetic snap to 0.0°.
func SnapStraighten(angleDeg float64) float64 {
	clamped := clampF(angleDeg, -MaxStraightenDeg, MaxStraightenDeg)
	if math.Abs(clamped) <= MagneticZeroSnapDeg {
		return 0.0
	}
	return math.Round(clamped*10) / 10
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
		// Target is wider -> crop vertically
		hFrac := curAspect / targetAspect
		margin := (1.0 - hFrac) / 2.0
		return CropRect{Left: 0, Top: margin, Right: 1, Bottom: 1 - margin}
	}
	// Target is taller -> crop horizontally
	wFrac := targetAspect / curAspect
	margin := (1.0 - wFrac) / 2.0
	return CropRect{Left: margin, Top: 0, Right: 1 - margin, Bottom: 1}
}

// ConstrainCropResize adjusts a dragged corner handle to respect targetAspect (in pixel coordinates)
// while keeping the opposite anchor fixed inside [0..1]^2.
func ConstrainCropResize(c CropRect, handle string, imgW, imgH, targetAspect float64) CropRect {
	const minSpan = 0.05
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
	// In normalized coordinates: (w * imgW) / (h * imgH) = targetAspect => w / h = targetAspect * (imgH / imgW)
	normRatio := targetAspect * (imgH / imgW)
	minW := math.Max(minSpan, minSpan*normRatio)
	minH := math.Max(minSpan, minSpan/normRatio)

	switch handle {
	case "tl":
		// Anchor bottom-right
		maxW := math.Min(c.Right, c.Bottom*normRatio)
		w := clampF(c.Right-c.Left, math.Min(minW, maxW), maxW)
		h := w / normRatio
		c.Left = c.Right - w
		c.Top = c.Bottom - h
	case "tr":
		// Anchor bottom-left
		maxW := math.Min(1-c.Left, c.Bottom*normRatio)
		w := clampF(c.Right-c.Left, math.Min(minW, maxW), maxW)
		h := w / normRatio
		c.Right = c.Left + w
		c.Top = c.Bottom - h
	case "bl":
		// Anchor top-right
		maxW := math.Min(c.Right, (1-c.Top)*normRatio)
		w := clampF(c.Right-c.Left, math.Min(minW, maxW), maxW)
		h := w / normRatio
		c.Left = c.Right - w
		c.Bottom = c.Top + h
	case "br":
		// Anchor top-left
		maxW := math.Min(1-c.Left, (1-c.Top)*normRatio)
		w := clampF(c.Right-c.Left, math.Min(minW, maxW), maxW)
		h := w / normRatio
		c.Right = c.Left + w
		c.Bottom = c.Top + h
	case "l", "r":
		// Preserve vertical center when dragging left/right edge under locked aspect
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
		// Preserve horizontal center when dragging top/bottom edge under locked aspect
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
