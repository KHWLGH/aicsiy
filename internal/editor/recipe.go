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
	Aspect21x9
	Aspect9x21
	Aspect235
	Aspect100x235
	Aspect4x5
	Aspect5x4
	AspectCustom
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
	case Aspect21x9:
		return 21.0 / 9.0
	case Aspect9x21:
		return 9.0 / 21.0
	case Aspect235:
		return 2.35
	case Aspect100x235:
		return 1.0 / 2.35
	case Aspect4x5:
		return 4.0 / 5.0
	case Aspect5x4:
		return 5.0 / 4.0
	default:
		return 0
	}
}

// SwapOrientation swaps landscape/portrait aspect presets (16:9 <-> 9:16, 4:3 <-> 3:4, 3:2 <-> 2:3, etc.).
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
	case Aspect21x9:
		return Aspect9x21
	case Aspect9x21:
		return Aspect21x9
	case Aspect235:
		return Aspect100x235
	case Aspect100x235:
		return Aspect235
	case Aspect4x5:
		return Aspect5x4
	case Aspect5x4:
		return Aspect4x5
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
func (c CropRect) Width() float64 { return max(c.Right-c.Left, 0.005) }

// Height returns the normalized height.
func (c CropRect) Height() float64 { return max(c.Bottom-c.Top, 0.005) }

// IsValid reports whether the crop rectangle defines a non-empty valid sub-box in [0..1]^2.
func (c CropRect) IsValid() bool {
	return c.Right > c.Left+0.001 && c.Bottom > c.Top+0.001 &&
		c.Left >= -0.001 && c.Top >= -0.001 && c.Right <= 1.001 && c.Bottom <= 1.001
}

// EqualApprox reports whether two crop rects match within visual rounding tolerance.
func (c CropRect) EqualApprox(o CropRect) bool {
	return math.Abs(c.Left-o.Left) <= 0.0015 &&
		math.Abs(c.Top-o.Top) <= 0.0015 &&
		math.Abs(c.Right-o.Right) <= 0.0015 &&
		math.Abs(c.Bottom-o.Bottom) <= 0.0015
}

// Clamp enforces valid [0..1] ordering with minimum 0.5% box size so multi-pass crops remain unconstrained.
func (c *CropRect) Clamp() {
	const minSpan = 0.005
	c.Left = clampF(c.Left, 0, 1-minSpan)
	c.Top = clampF(c.Top, 0, 1-minSpan)
	c.Right = clampF(c.Right, c.Left+minSpan, 1)
	c.Bottom = clampF(c.Bottom, c.Top+minSpan, 1)
}

// SubCrop maps a local [0..1]^2 rectangle expressed within receiver c into full-image [0..1]^2 coordinates.
func (c CropRect) SubCrop(local CropRect) CropRect {
	w := c.Width()
	h := c.Height()
	r := CropRect{
		Left:   c.Left + local.Left*w,
		Top:    c.Top + local.Top*h,
		Right:  c.Left + local.Right*w,
		Bottom: c.Top + local.Bottom*h,
	}
	r.Clamp()
	r.Left = clampF(r.Left, c.Left, max(c.Right-0.005, c.Left))
	r.Top = clampF(r.Top, c.Top, max(c.Bottom-0.005, c.Top))
	r.Right = clampF(r.Right, min(r.Left+0.005, c.Right), c.Right)
	r.Bottom = clampF(r.Bottom, min(r.Top+0.005, c.Bottom), c.Bottom)
	return r
}

// Relativize maps a full-image sub-rectangle into [0..1]^2 coordinates relative to receiver c.
func (c CropRect) Relativize(sub CropRect) CropRect {
	w := c.Width()
	h := c.Height()
	l := clampF((sub.Left-c.Left)/w, 0, 1-0.01)
	t := clampF((sub.Top-c.Top)/h, 0, 1-0.01)
	r := clampF((sub.Right-c.Left)/w, l+0.01, 1)
	b := clampF((sub.Bottom-c.Top)/h, t+0.01, 1)
	return CropRect{Left: l, Top: t, Right: r, Bottom: b}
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
	CustomAspect  float64  // Positive W/H ratio when Aspect == AspectCustom
	CropBase      CropRect // Active frame displayed in the Crop stage for iterative multi-pass cropping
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
		CropBase:   FullCrop(),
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
	r.CustomAspect = 0
	r.CropBase = FullCrop()
	r.Crop = FullCrop()
}

// EffectiveAspectRatio returns the constrained crop ratio (W/H) for the active preset or CustomAspect.
func (r Recipe) EffectiveAspectRatio(baseW, baseH, fullOrientedW, fullOrientedH float64) float64 {
	switch r.Aspect {
	case AspectOriginal:
		if fullOrientedH > 0 {
			return fullOrientedW / fullOrientedH
		}
		return 0
	case AspectCustom:
		if r.CustomAspect > 0 {
			return r.CustomAspect
		}
		return 0
	default:
		return r.Aspect.RatioFor(baseW, baseH)
	}
}

// EffectiveCropBase returns the normalized sub-region displayed on stage during iterative cropping.
func (r Recipe) EffectiveCropBase() CropRect {
	if !r.CropBase.IsValid() {
		return FullCrop()
	}
	b := r.CropBase
	b.Clamp()
	if r.Crop.IsValid() &&
		(r.Crop.Left < b.Left-0.002 || r.Crop.Top < b.Top-0.002 ||
			r.Crop.Right > b.Right+0.002 || r.Crop.Bottom > b.Bottom+0.002) {
		return FullCrop()
	}
	return b
}

// RotateCW90 rotates both CropBase and Crop 90 degrees clockwise.
func (r *Recipe) RotateCW90() {
	r.CropBase = r.EffectiveCropBase().RotateCW()
	r.Crop = r.Crop.RotateCW()
}

// RotateCCW90 rotates both CropBase and Crop 90 degrees counter-clockwise.
func (r *Recipe) RotateCCW90() {
	r.CropBase = r.EffectiveCropBase().RotateCCW()
	r.Crop = r.Crop.RotateCCW()
}

// ToggleFlipH mirrors horizontally and synchronizes both CropBase and Crop.
func (r *Recipe) ToggleFlipH() {
	r.FlipH = !r.FlipH
	r.CropBase = r.EffectiveCropBase().FlipHoriz()
	r.Crop = r.Crop.FlipHoriz()
}

// ToggleFlipV mirrors vertically and synchronizes both CropBase and Crop.
func (r *Recipe) ToggleFlipV() {
	r.FlipV = !r.FlipV
	r.CropBase = r.EffectiveCropBase().FlipVert()
	r.Crop = r.Crop.FlipVert()
}

// CommitCropPass locks the current Crop as the new CropBase so subsequent Crop opens allow iterative sub-cropping.
func (r *Recipe) CommitCropPass() bool {
	base := r.EffectiveCropBase()
	r.Crop.Clamp()
	changed := !base.EqualApprox(r.Crop)
	r.CropBase = r.Crop
	r.Aspect = AspectFree
	return changed
}

// ExpandCropBaseToFull non-destructively expands CropBase back to FullCrop while preserving Crop.
func (r *Recipe) ExpandCropBaseToFull() bool {
	base := r.EffectiveCropBase()
	if base.IsFull() {
		return false
	}
	r.CropBase = FullCrop()
	r.Aspect = AspectFree
	return true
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
