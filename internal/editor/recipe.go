package editor

import "math"

// AspectPreset selects a crop aspect ratio constraint in Quick Edit mode.
type AspectPreset int

const (
	AspectFree AspectPreset = iota
	AspectOriginal
	Aspect16x9
	Aspect4x3
	Aspect3x2
	Aspect1x1
	Aspect9x16
	Aspect3x4
	Aspect2x3
)

// RatioFor returns the target width/height ratio for an oriented image of (imgW, imgH), or 0 for freeform.
func (a AspectPreset) RatioFor(imgW, imgH float64) float64 {
	switch a {
	case AspectOriginal:
		if imgW > 0 && imgH > 0 {
			return imgW / imgH
		}
		return 0
	case Aspect16x9:
		return 16.0 / 9.0
	case Aspect4x3:
		return 4.0 / 3.0
	case Aspect3x2:
		return 3.0 / 2.0
	case Aspect1x1:
		return 1.0
	case Aspect9x16:
		return 9.0 / 16.0
	case Aspect3x4:
		return 3.0 / 4.0
	case Aspect2x3:
		return 2.0 / 3.0
	default:
		return 0
	}
}

// SwapOrientation swaps landscape/portrait aspect presets (16:9 <-> 9:16, 4:3 <-> 3:4, 3:2 <-> 2:3).
func (a AspectPreset) SwapOrientation() AspectPreset {
	switch a {
	case Aspect16x9:
		return Aspect9x16
	case Aspect9x16:
		return Aspect16x9
	case Aspect4x3:
		return Aspect3x4
	case Aspect3x4:
		return Aspect4x3
	case Aspect3x2:
		return Aspect2x3
	case Aspect2x3:
		return Aspect3x2
	default:
		return a
	}
}

// Ratio returns the fixed aspect ratio (for presets independent of source size).
func (a AspectPreset) Ratio() float64 {
	return a.RatioFor(0, 0)
}

// FilmPreset identifies a one-click non-destructive darkroom grading look.
type FilmPreset uint8

const (
	FilmOriginal FilmPreset = iota
	FilmVivid
	FilmGolden
	FilmNordic
	FilmSilverBW
	FilmPunchy
)

// ApplyPreset sets the tone, color & vignette sliders to a curated darkroom preset while keeping geometry intact.
func (r *Recipe) ApplyPreset(p FilmPreset) {
	r.Tint, r.Vibrance, r.Vignette = 0, 0, 0
	switch p {
	case FilmVivid:
		r.Exposure, r.Contrast, r.Highlights, r.Shadows, r.Warmth, r.Saturation = 0.10, 12, -10, 14, 2, 12
		r.Vibrance = 14
	case FilmGolden:
		r.Exposure, r.Contrast, r.Highlights, r.Shadows, r.Warmth, r.Saturation = 0.15, 8, -8, 12, 22, 10
		r.Tint = 4
	case FilmNordic:
		r.Exposure, r.Contrast, r.Highlights, r.Shadows, r.Warmth, r.Saturation = 0.0, 14, -8, 6, -20, -8
		r.Tint = -4
	case FilmSilverBW:
		r.Exposure, r.Contrast, r.Highlights, r.Shadows, r.Warmth, r.Saturation = 0.05, 22, -12, 10, 0, -50
		r.Vignette = -8
	case FilmPunchy:
		r.Exposure, r.Contrast, r.Highlights, r.Shadows, r.Warmth, r.Saturation = 0.0, 28, -14, -8, 0, 8
		r.Vibrance = 10
		r.Vignette = -10
	default:
		r.ResetColor()
	}
}

// CropRect holds normalized [0..1] crop coordinates in the oriented display space.
type CropRect struct {
	Left   float64
	Top    float64
	Right  float64
	Bottom float64
}

// FullCrop returns the uncropped [0,0]..[1,1] rectangle.
func FullCrop() CropRect {
	return CropRect{Left: 0, Top: 0, Right: 1, Bottom: 1}
}

// IsFull reports whether the crop covers essentially the entire image.
func (c CropRect) IsFull() bool {
	return c.Left <= 0.001 && c.Top <= 0.001 && c.Right >= 0.999 && c.Bottom >= 0.999
}

// Width returns the normalized width.
func (c CropRect) Width() float64 { return max(c.Right-c.Left, 0.01) }

// Height returns the normalized height.
func (c CropRect) Height() float64 { return max(c.Bottom-c.Top, 0.01) }

// Clamp enforces valid [0..1] ordering with minimum 5% box size.
func (c *CropRect) Clamp() {
	const minSpan = 0.05
	c.Left = clampF(c.Left, 0, 1-minSpan)
	c.Top = clampF(c.Top, 0, 1-minSpan)
	c.Right = clampF(c.Right, c.Left+minSpan, 1)
	c.Bottom = clampF(c.Bottom, c.Top+minSpan, 1)
}

// RotateCW rotates normalized crop coordinates 90 degrees clockwise to stay aligned with the image.
func (c CropRect) RotateCW() CropRect {
	r := CropRect{
		Left:   1.0 - c.Bottom,
		Top:    c.Left,
		Right:  1.0 - c.Top,
		Bottom: c.Right,
	}
	r.Clamp()
	return r
}

// RotateCCW rotates normalized crop coordinates 90 degrees counter-clockwise.
func (c CropRect) RotateCCW() CropRect {
	r := CropRect{
		Left:   c.Top,
		Top:    1.0 - c.Right,
		Right:  c.Bottom,
		Bottom: 1.0 - c.Left,
	}
	r.Clamp()
	return r
}

// FlipHoriz mirrors normalized crop coordinates horizontally.
func (c CropRect) FlipHoriz() CropRect {
	r := CropRect{
		Left:   1.0 - c.Right,
		Top:    c.Top,
		Right:  1.0 - c.Left,
		Bottom: c.Bottom,
	}
	r.Clamp()
	return r
}

// FlipVert mirrors normalized crop coordinates vertically.
func (c CropRect) FlipVert() CropRect {
	r := CropRect{
		Left:   c.Left,
		Top:    1.0 - c.Bottom,
		Right:  c.Right,
		Bottom: 1.0 - c.Top,
	}
	r.Clamp()
	return r
}

// Recipe stores all non-destructive quick-edit parameters for an image.
type Recipe struct {
	// 9-channel darkroom color, tone & optics grading
	Exposure   float64 // [-2.0, +2.0] EV
	Contrast   float64 // [-50, +50]
	Highlights float64 // [-50, +50]
	Shadows    float64 // [-50, +50]
	Warmth     float64 // [-50, +50]
	Tint       float64 // [-50, +50] Green (-) <-> Magenta (+)
	Vibrance   float64 // [-50, +50] Skin-safe smart saturation
	Saturation float64 // [-50, +50] (-50 == monochrome 0.0, +50 == 2.0x)
	Vignette   float64 // [-50, +50] Edge darkening (-) / brightening (+)

	// Geometry & Crop
	StraightenDeg float64 // [-15.0, +15.0] degrees
	FlipH         bool
	FlipV         bool
	Aspect        AspectPreset
	Crop          CropRect

	// Interactive UI flags
	CropActive     bool
	AnnotateActive bool
	SplitCompare   bool
	SplitPos       float64 // [0.05..0.95] vertical curtain ratio
}

// NewRecipe creates a clean, unmodified non-destructive recipe.
func NewRecipe() Recipe {
	return Recipe{
		Crop:       FullCrop(),
		CropActive: true,
		SplitPos:   0.5,
	}
}

// ResetColor restores all tone, color & vignette sliders to zero.
func (r *Recipe) ResetColor() {
	r.Exposure = 0
	r.Contrast = 0
	r.Highlights = 0
	r.Shadows = 0
	r.Warmth = 0
	r.Tint = 0
	r.Vibrance = 0
	r.Saturation = 0
	r.Vignette = 0
}

// ResetGeometry restores straighten, flips, aspect, and crop to full uncropped state.
func (r *Recipe) ResetGeometry() {
	r.StraightenDeg = 0
	r.FlipH = false
	r.FlipV = false
	r.Aspect = AspectFree
	r.Crop = FullCrop()
}

// Reset restores all grading, straighten, flip, and crop parameters to identity.
func (r *Recipe) Reset() {
	r.ResetColor()
	r.ResetGeometry()
	r.SplitCompare = false
	r.SplitPos = 0.5
}

// HasColorEdits reports whether any tone, color, or vignette slider is non-zero.
func (r Recipe) HasColorEdits() bool {
	return math.Abs(r.Exposure) > 0.001 ||
		math.Abs(r.Contrast) > 0.05 ||
		math.Abs(r.Highlights) > 0.05 ||
		math.Abs(r.Shadows) > 0.05 ||
		math.Abs(r.Warmth) > 0.05 ||
		math.Abs(r.Tint) > 0.05 ||
		math.Abs(r.Vibrance) > 0.05 ||
		math.Abs(r.Saturation) > 0.05 ||
		math.Abs(r.Vignette) > 0.05
}

// HasGeometryEdits reports whether crop, straighten, or flip differs from original.
func (r Recipe) HasGeometryEdits() bool {
	return math.Abs(r.StraightenDeg) > 0.01 || r.FlipH || r.FlipV || !r.Crop.IsFull()
}

// IsModified reports whether any non-destructive edit differs from the original.
func (r Recipe) IsModified() bool {
	return r.HasColorEdits() || r.HasGeometryEdits()
}

func clampF(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
