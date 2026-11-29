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
	c.Clamp()
	if targetAspect <= 0 || imgW <= 0 || imgH <= 0 {
		return c
	}
	// In normalized coordinates: (w * imgW) / (h * imgH) = targetAspect => w / h = targetAspect * (imgH / imgW)
	normRatio := targetAspect * (imgH / imgW)

	switch handle {
	case "tl":
		// Anchor bottom-right
		w := c.Right - c.Left
		h := w / normRatio
		if c.Bottom-h < 0 {
			h = c.Bottom
			w = h * normRatio
		}
		c.Left = c.Right - w
		c.Top = c.Bottom - h
	case "tr":
		// Anchor bottom-left
		w := c.Right - c.Left
		h := w / normRatio
		if c.Bottom-h < 0 {
			h = c.Bottom
			w = h * normRatio
		}
		c.Right = c.Left + w
		c.Top = c.Bottom - h
	case "bl":
		// Anchor top-right
		w := c.Right - c.Left
		h := w / normRatio
		if c.Top+h > 1 {
			h = 1 - c.Top
			w = h * normRatio
		}
		c.Left = c.Right - w
		c.Bottom = c.Top + h
	case "br":
		// Anchor top-left
		w := c.Right - c.Left
		h := w / normRatio
		if c.Top+h > 1 {
			h = 1 - c.Top
			w = h * normRatio
		}
		c.Right = c.Left + w
		c.Bottom = c.Top + h
	case "l", "r":
		// Preserve vertical center when dragging left/right edge under locked aspect
		w := c.Right - c.Left
		h := w / normRatio
		cy := (c.Top + c.Bottom) / 2
		if h > 1 {
			h = 1
			w = h * normRatio
			if handle == "l" {
				c.Left = c.Right - w
			} else {
				c.Right = c.Left + w
			}
		}
		c.Top = clampF(cy-h/2, 0, 1-h)
		c.Bottom = c.Top + h
	case "t", "b":
		// Preserve horizontal center when dragging top/bottom edge under locked aspect
		h := c.Bottom - c.Top
		w := h * normRatio
		cx := (c.Left + c.Right) / 2
		if w > 1 {
			w = 1
			h = w / normRatio
			if handle == "t" {
				c.Top = c.Bottom - h
			} else {
				c.Bottom = c.Top + h
			}
		}
		c.Left = clampF(cx-w/2, 0, 1-w)
		c.Right = c.Left + w
	}
	c.Clamp()
	return c
}
