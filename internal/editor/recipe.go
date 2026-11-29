package editor

import "math"

// AspectPreset selects a crop aspect ratio constraint in Quick Edit mode.
type AspectPreset int

const (
	AspectFree AspectPreset = iota
	Aspect16x9
	Aspect1x1
	Aspect4x3
	Aspect3x2
)

// Labels returns the UI segmented labels matching Blueprint Fig. 2.
func AspectLabels() []string {
	return []string{"Free", "16:9", "1:1", "4:3"}
}

// Ratio returns the target width/height ratio, or 0 for freeform.
func (a AspectPreset) Ratio() float64 {
	switch a {
	case Aspect16x9:
		return 16.0 / 9.0
	case Aspect1x1:
		return 1.0
	case Aspect4x3:
		return 4.0 / 3.0
	case Aspect3x2:
		return 3.0 / 2.0
	default:
		return 0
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

// Recipe stores all non-destructive quick-edit parameters for the current image.
type Recipe struct {
	Exposure      float64 // [-2.0, +2.0] EV
	Contrast      float64 // [-50, +50]
	Warmth        float64 // [-50, +50]
	StraightenDeg float64 // [-15.0, +15.0] degrees
	Aspect        AspectPreset
	Crop          CropRect

	// Interactive UI flags inside Quick Edit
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

// Reset restores all grading, straighten, and crop parameters to identity.
func (r *Recipe) Reset() {
	r.Exposure = 0
	r.Contrast = 0
	r.Warmth = 0
	r.StraightenDeg = 0
	r.Aspect = AspectFree
	r.Crop = FullCrop()
	r.SplitCompare = false
	r.SplitPos = 0.5
}

// HasColorEdits reports whether any tone or color slider is non-zero.
func (r Recipe) HasColorEdits() bool {
	return math.Abs(r.Exposure) > 0.001 || math.Abs(r.Contrast) > 0.05 || math.Abs(r.Warmth) > 0.05
}

// IsModified reports whether any non-destructive edit differs from the original.
func (r Recipe) IsModified() bool {
	return r.HasColorEdits() || math.Abs(r.StraightenDeg) > 0.01 || !r.Crop.IsFull()
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
