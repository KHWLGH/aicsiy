package editor

import (
	"encoding/json"
	"math"
)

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
	AspectA4
	AspectA4Portrait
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
	case AspectA4:
		return math.Sqrt2
	case AspectA4Portrait:
		return 1.0 / math.Sqrt2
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
	case AspectA4:
		return AspectA4Portrait
	case AspectA4Portrait:
		return AspectA4
	default:
		return a
	}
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
	FilmFuji
	FilmCinemaTeal
)

// MaxCurveKnots is the fixed maximum number of control points per tone curve channel.
const MaxCurveKnots = 8

// CurveKnot is a normalized [0..1]x[0..1] spline control point.
type CurveKnot struct {
	X float32
	Y float32
}

// CurveChannel stores up to MaxCurveKnots sorted control points as a pure value type (zero heap allocation).
// A zero-initialized CurveChannel (Len == 0) represents the linear identity [(0,0), (1,1)].
type CurveChannel struct {
	Len   uint8
	Knots [MaxCurveKnots]CurveKnot
}

// Reset restores the channel to the linear identity diagonal.
func (cc *CurveChannel) Reset() {
	*cc = CurveChannel{}
}

// IsIdentity reports whether the curve matches the linear y = x diagonal within visual tolerance.
func (cc CurveChannel) IsIdentity() bool {
	if cc.Len == 0 {
		return true
	}
	n := int(min(cc.Len, MaxCurveKnots))
	if n == 2 {
		return math.Abs(float64(cc.Knots[0].X)) <= 0.002 &&
			math.Abs(float64(cc.Knots[0].Y)) <= 0.002 &&
			math.Abs(float64(cc.Knots[1].X-1)) <= 0.002 &&
			math.Abs(float64(cc.Knots[1].Y-1)) <= 0.002
	}
	for i := 0; i < n; i++ {
		if math.Abs(float64(cc.Knots[i].Y-cc.Knots[i].X)) > 0.003 {
			return false
		}
	}
	return math.Abs(float64(cc.Knots[0].X)) <= 0.002 && math.Abs(float64(cc.Knots[n-1].X-1)) <= 0.002
}

// EqualApprox reports whether two curve channels have identical control knots within tolerance.
func (cc CurveChannel) EqualApprox(o CurveChannel) bool {
	if cc.IsIdentity() && o.IsIdentity() {
		return true
	}
	a := cc.NormalizedKnots()
	b := o.NormalizedKnots()
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if math.Abs(float64(a[i].X-b[i].X)) > 0.0015 || math.Abs(float64(a[i].Y-b[i].Y)) > 0.0015 {
			return false
		}
	}
	return true
}

// NormalizedKnots returns between 2 and MaxCurveKnots sorted control points.
func (cc CurveChannel) NormalizedKnots() []CurveKnot {
	if cc.Len < 2 {
		return []CurveKnot{{X: 0, Y: 0}, {X: 1, Y: 1}}
	}
	n := int(min(cc.Len, MaxCurveKnots))
	out := make([]CurveKnot, n)
	for i := 0; i < n; i++ {
		out[i] = CurveKnot{
			X: float32(clampF(float64(cc.Knots[i].X), 0, 1)),
			Y: float32(clampF(float64(cc.Knots[i].Y), 0, 1)),
		}
	}
	return out
}

// HSLBandCount is the number of targeted photographic color bands
// (Red, Orange, Yellow, Green, Aqua, Blue, Purple, Magenta).
const HSLBandCount = 8

const (
	HSLRed = iota
	HSLOrange
	HSLYellow
	HSLGreen
	HSLAqua
	HSLBlue
	HSLPurple
	HSLMagenta
)

// HSLShift stores targeted adjustments for a single hue band.
type HSLShift struct {
	Hue float64 // [-50, +50] (~ -28° .. +28°)
	Sat float64 // [-50, +50]
	Lum float64 // [-50, +50]
}

func (s HSLShift) IsZero() bool {
	return math.Abs(s.Hue) <= 0.05 && math.Abs(s.Sat) <= 0.05 && math.Abs(s.Lum) <= 0.05
}

func (s HSLShift) EqualApprox(o HSLShift) bool {
	return math.Abs(s.Hue-o.Hue) <= 1e-4 && math.Abs(s.Sat-o.Sat) <= 1e-4 && math.Abs(s.Lum-o.Lum) <= 1e-4
}

// PresetBaseRecipe returns the canonical 100%-strength Recipe parameters for preset p.
func PresetBaseRecipe(p FilmPreset) Recipe {
	r := NewRecipe()
	r.ActivePreset = p
	r.PresetAmount = 100
	switch p {
	case FilmVivid:
		r.Exposure, r.Contrast, r.Highlights, r.Shadows = 0.10, 12, -10, 14
		r.Whites, r.Blacks = 6, -6
		r.Warmth, r.Saturation, r.Vibrance, r.Clarity = 2, 12, 14, 8
	case FilmGolden:
		r.Exposure, r.Contrast, r.Highlights, r.Shadows = 0.15, 8, -8, 12
		r.Whites, r.Blacks = 4, 2
		r.Warmth, r.Tint, r.Saturation, r.Vibrance = 22, 4, 10, 8
	case FilmNordic:
		r.Exposure, r.Contrast, r.Highlights, r.Shadows = 0.0, 14, -10, 6
		r.Blacks = -8
		r.Warmth, r.Tint, r.Saturation, r.Clarity = -20, -4, -8, 10
	case FilmSilverBW:
		r.Exposure, r.Contrast, r.Highlights, r.Shadows = 0.05, 22, -12, 10
		r.Whites, r.Blacks = 10, -12
		r.Saturation, r.Clarity, r.Vignette = -50, 14, -8
	case FilmPunchy:
		r.Exposure, r.Contrast, r.Highlights, r.Shadows = 0.0, 28, -14, -8
		r.Whites, r.Blacks = 8, -10
		r.Saturation, r.Vibrance, r.Clarity, r.Vignette = 8, 10, 12, -10
	case FilmFuji:
		r.Exposure, r.Contrast, r.Highlights, r.Shadows = 0.12, 6, -14, 16
		r.Whites, r.Blacks = -4, 16 // Signature airy matte lifted black point
		r.Warmth, r.Tint, r.Vibrance, r.Saturation = 4, -5, 12, -4
		r.HSL[HSLGreen] = HSLShift{Hue: 12, Sat: -10, Lum: 6}
		r.HSL[HSLAqua] = HSLShift{Hue: -8, Sat: 10, Lum: 4}
	case FilmCinemaTeal:
		r.Exposure, r.Contrast, r.Highlights, r.Shadows = 0.0, 18, -16, 10
		r.Whites, r.Blacks = 4, -8
		r.Warmth, r.Vibrance, r.Clarity, r.Vignette = -4, 10, 8, -8
		r.HSL[HSLOrange] = HSLShift{Hue: -4, Sat: 14, Lum: 6}
		r.HSL[HSLAqua] = HSLShift{Hue: -10, Sat: 18, Lum: -6}
		r.HSL[HSLBlue] = HSLShift{Hue: -16, Sat: 12, Lum: -10}
	default:
		r.ActivePreset = FilmOriginal
	}
	return r
}

// ApplyPreset sets the tone, color, detail, HSL & vignette sliders to a curated darkroom preset at 100% strength while keeping geometry intact.
func (r *Recipe) ApplyPreset(p FilmPreset) {
	r.ApplyPresetWithAmount(p, 100)
}

// ApplyPresetWithAmount interpolates all color/tone parameters between neutral 0% and canonical preset p at amount [0..100]%.
func (r *Recipe) ApplyPresetWithAmount(p FilmPreset, amount float64) {
	if p == FilmOriginal {
		r.ResetColor()
		return
	}
	amt := clampF(amount, 0, 100)
	t := amt / 100.0
	base := PresetBaseRecipe(p)

	r.ResetCurvesAndHSL()
	r.ActivePreset = p
	r.PresetAmount = amt

	r.Exposure = base.Exposure * t
	r.Contrast = base.Contrast * t
	r.Highlights = base.Highlights * t
	r.Shadows = base.Shadows * t
	r.Whites = base.Whites * t
	r.Blacks = base.Blacks * t
	r.Warmth = base.Warmth * t
	r.Tint = base.Tint * t
	r.Vibrance = base.Vibrance * t
	r.Saturation = base.Saturation * t
	r.Clarity = base.Clarity * t
	r.Dehaze = base.Dehaze * t
	r.Sharpness = base.Sharpness * t
	r.Vignette = base.Vignette * t
	r.Denoise = base.Denoise * t
	r.Grain = base.Grain * t
	for i := 0; i < HSLBandCount; i++ {
		r.HSL[i] = HSLShift{
			Hue: base.HSL[i].Hue * t,
			Sat: base.HSL[i].Sat * t,
			Lum: base.HSL[i].Lum * t,
		}
	}
}

// SpotHealMode selects how a non-destructive spot-heal dab reconstructs covered pixels.
type SpotHealMode uint8

const (
	SpotHealPatch SpotHealMode = iota // Tone-matched seamless heal from source or surrounding peripheral ring
	SpotHealClone                     // Direct feathered clone stamp from source coordinates
)

// SpotHeal describes one non-destructive blemish/dust removal dab in normalized [0..1] oriented image coordinates.
type SpotHeal struct {
	X         float64      `json:"x"`
	Y         float64      `json:"y"`
	Radius    float64      `json:"radius"`              // Normalized radius relative to min(imgW, imgH)
	SrcX      float64      `json:"src_x,omitempty"`     // Clone/heal donor center X in [0..1]
	SrcY      float64      `json:"src_y,omitempty"`     // Clone/heal donor center Y in [0..1]
	HasSource bool         `json:"has_source,omitempty"`
	Feather   float64      `json:"feather,omitempty"`   // Soft edge ratio [0..1]; 0 defaults to 0.5
	Opacity   float64      `json:"opacity,omitempty"`   // Blend strength [0..1]; 0 defaults to 1.0
	Mode      SpotHealMode `json:"mode,omitempty"`
}

// EffectiveFeather returns the active soft-edge ratio in [0.05..1.0].
func (s SpotHeal) EffectiveFeather() float64 {
	if s.Feather <= 0 {
		return 0.5
	}
	return clampF(s.Feather, 0.05, 1.0)
}

// EffectiveOpacity returns the active opacity multiplier in [0.05..1.0].
func (s SpotHeal) EffectiveOpacity() float64 {
	if s.Opacity <= 0 {
		return 1.0
	}
	return clampF(s.Opacity, 0.05, 1.0)
}

func (s *SpotHeal) transformPoints(fn func(x, y float64) (float64, float64)) {
	s.X, s.Y = fn(s.X, s.Y)
	if s.HasSource {
		s.SrcX, s.SrcY = fn(s.SrcX, s.SrcY)
	}
}

// SpotHealsEqual reports whether two SpotHeal slices match within epsilon.
func SpotHealsEqual(a, b []SpotHeal) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if math.Abs(x.X-y.X) > 1e-5 || math.Abs(x.Y-y.Y) > 1e-5 ||
			math.Abs(x.Radius-y.Radius) > 1e-5 ||
			x.HasSource != y.HasSource ||
			math.Abs(x.SrcX-y.SrcX) > 1e-5 || math.Abs(x.SrcY-y.SrcY) > 1e-5 ||
			math.Abs(x.Feather-y.Feather) > 1e-4 || math.Abs(x.Opacity-y.Opacity) > 1e-4 ||
			x.Mode != y.Mode {
			return false
		}
	}
	return true
}

func cloneSpotHeals(src []SpotHeal) []SpotHeal {
	if len(src) == 0 {
		return nil
	}
	out := make([]SpotHeal, len(src))
	copy(out, src)
	return out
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

// Recipe stores all non-destructive quick-edit parameters for an image as a pure copy-by-value struct.
type Recipe struct {
	// Light (6 channels)
	Exposure   float64 // [-2.0, +2.0] EV
	Contrast   float64 // [-50, +50] S-curve contrast
	Highlights float64 // [-50, +50] Soft-knee highlight recovery / boost
	Shadows    float64 // [-50, +50] Shadow recovery / deepen
	Whites     float64 // [-50, +50] Upper white point anchor
	Blacks     float64 // [-50, +50] Deep black crush (-) / matte film lift (+)

	// Color (4 channels)
	Warmth     float64 // [-50, +50] Cool (-) <-> Amber (+)
	Tint       float64 // [-50, +50] Green (-) <-> Magenta (+)
	Vibrance   float64 // [-50, +50] Skin-safe smart saturation
	Saturation float64 // [-50, +50] (-50 == monochrome 0.0, +50 == 2.0x)

	// Detail & Optics (6 channels)
	Clarity   float64 // [-50, +50] Local midtone structure / definition
	Dehaze    float64 // [-50, +50] Atmospheric veil removal / bloom
	Sharpness float64 // [0, +100] Edge-adaptive crispness
	Vignette  float64 // [-50, +50] Edge darkening (-) / brightening (+)
	Denoise   float64 // [0, +100] Mild edge-preserving bilateral / chroma noise reduction
	Grain     float64 // [0, +100] Fine photographic film grain

	// Active Film Preset, Custom Preset Strength & 3D LUT (.cube)
	ActivePreset FilmPreset
	PresetAmount float64 // [0..100]%
	LUTPath      string  // Optional .cube 3D LUT file path
	LUTIntensity float64 // [0..100]% 3D LUT blend strength (default 100)

	// Tone Curves & 8-Band HSL Color Mixer
	CurveMaster CurveChannel
	CurveR      CurveChannel
	CurveG      CurveChannel
	CurveB      CurveChannel
	HSL         [HSLBandCount]HSLShift

	// Non-destructive blemish/dust removal spot heals
	SpotHeals []SpotHeal

	// Geometry, Perspective, Crop & Output Resize
	StraightenDeg float64 // [-45.0, +45.0] degrees
	PerspectiveV  float64 // [-30.0, +30.0] vertical keystone correction
	PerspectiveH  float64 // [-30.0, +30.0] horizontal keystone correction
	FlipH         bool
	FlipV         bool
	Aspect        AspectPreset
	CustomAspect  float64  // Positive W/H ratio when Aspect == AspectCustom
	CropBase      CropRect // Active frame displayed in the Crop stage for iterative multi-pass cropping
	Crop          CropRect
	ResizeW       int  // Target export width in pixels (0 = native cropped width)
	ResizeH       int  // Target export height in pixels (0 = native cropped height)
	ResizeNearest bool // Pixel-art crisp nearest-neighbor scaling instead of smooth Lanczos/Catmull-Rom

	// Interactive UI flags
	CropActive   bool
	SplitCompare bool
	SplitPos       float64 // [0.05..0.95] vertical curtain ratio
}

// NewRecipe creates a clean, unmodified non-destructive recipe.
func NewRecipe() Recipe {
	return Recipe{
		PresetAmount: 100,
		LUTIntensity: 100,
		CropBase:     FullCrop(),
		Crop:         FullCrop(),
		CropActive:   true,
		SplitPos:     0.5,
	}
}

// Clone returns an independent deep copy of the recipe (cloning slice fields such as SpotHeals).
func (r Recipe) Clone() Recipe {
	out := r
	out.SpotHeals = cloneSpotHeals(r.SpotHeals)
	return out
}

// UnmarshalJSON decodes a Recipe JSON payload while smoothly upgrading legacy 6-band HSL arrays
// into the 8-band HSL layout and applying safe defaults for omitted Crop / LUTIntensity fields.
func (r *Recipe) UnmarshalJSON(data []byte) error {
	type rawRecipe Recipe
	base := rawRecipe(NewRecipe())
	if err := json.Unmarshal(data, &base); err != nil {
		return err
	}
	res := Recipe(base)
	if !res.Crop.IsValid() {
		res.Crop = FullCrop()
	} else {
		res.Crop.Clamp()
	}
	if !res.CropBase.IsValid() {
		res.CropBase = FullCrop()
	} else {
		res.CropBase.Clamp()
	}
	if res.SplitPos < 0.05 || res.SplitPos > 0.95 {
		res.SplitPos = 0.5
	}
	res.PresetAmount = clampF(res.PresetAmount, 0, 100)
	res.LUTIntensity = clampF(res.LUTIntensity, 0, 100)
	res.Denoise = clampF(res.Denoise, 0, 100)
	res.Grain = clampF(res.Grain, 0, 100)
	*r = res
	return nil
}

// ResetLight restores the 6 Light sliders to zero.
func (r *Recipe) ResetLight() {
	r.Exposure = 0
	r.Contrast = 0
	r.Highlights = 0
	r.Shadows = 0
	r.Whites = 0
	r.Blacks = 0
	r.ActivePreset = FilmOriginal
}

// ResetColorGroup restores Warmth, Tint, Vibrance, and Saturation to zero.
func (r *Recipe) ResetColorGroup() {
	r.Warmth = 0
	r.Tint = 0
	r.Vibrance = 0
	r.Saturation = 0
	r.ActivePreset = FilmOriginal
}

// ResetDetailOptics restores Clarity, Dehaze, Sharpness, Vignette, Denoise, and Grain to zero.
func (r *Recipe) ResetDetailOptics() {
	r.Clarity = 0
	r.Dehaze = 0
	r.Sharpness = 0
	r.Vignette = 0
	r.Denoise = 0
	r.Grain = 0
	r.ActivePreset = FilmOriginal
}

// ResetCurvesAndHSL restores all 4 tone curves and all 8 HSL bands to identity.
func (r *Recipe) ResetCurvesAndHSL() {
	r.CurveMaster.Reset()
	r.CurveR.Reset()
	r.CurveG.Reset()
	r.CurveB.Reset()
	r.HSL = [HSLBandCount]HSLShift{}
}

// ResetSpotHeals removes all non-destructive spot heal dabs.
func (r *Recipe) ResetSpotHeals() {
	r.SpotHeals = nil
}

// ResetColor restores all light, color, detail, vignette, preset, LUT, curve, and HSL parameters to identity.
func (r *Recipe) ResetColor() {
	r.ResetLight()
	r.ResetColorGroup()
	r.ResetDetailOptics()
	r.ResetCurvesAndHSL()
	r.ActivePreset = FilmOriginal
	r.PresetAmount = 100
	r.LUTPath = ""
	r.LUTIntensity = 100
}

// CopyColorGradeFrom copies all non-geometric color/tone/detail/curve/HSL/LUT/preset adjustments from src.
func (r *Recipe) CopyColorGradeFrom(src Recipe) {
	r.Exposure = src.Exposure
	r.Contrast = src.Contrast
	r.Highlights = src.Highlights
	r.Shadows = src.Shadows
	r.Whites = src.Whites
	r.Blacks = src.Blacks
	r.Warmth = src.Warmth
	r.Tint = src.Tint
	r.Vibrance = src.Vibrance
	r.Saturation = src.Saturation
	r.Clarity = src.Clarity
	r.Dehaze = src.Dehaze
	r.Sharpness = src.Sharpness
	r.Vignette = src.Vignette
	r.Denoise = src.Denoise
	r.Grain = src.Grain
	r.ActivePreset = src.ActivePreset
	r.PresetAmount = src.PresetAmount
	r.LUTPath = src.LUTPath
	r.LUTIntensity = src.LUTIntensity
	r.CurveMaster = src.CurveMaster
	r.CurveR = src.CurveR
	r.CurveG = src.CurveG
	r.CurveB = src.CurveB
	r.HSL = src.HSL
}

// ResetGeometry restores straighten, perspective, flips, aspect, crop, and output resize to full uncropped state.
func (r *Recipe) ResetGeometry() {
	r.StraightenDeg = 0
	r.PerspectiveV = 0
	r.PerspectiveH = 0
	r.FlipH = false
	r.FlipV = false
	r.Aspect = AspectFree
	r.CustomAspect = 0
	r.CropBase = FullCrop()
	r.Crop = FullCrop()
	r.ResizeW = 0
	r.ResizeH = 0
	r.ResizeNearest = false
}

// HasResizeEdits reports whether an explicit output export resolution is active.
func (r Recipe) HasResizeEdits() bool {
	return r.ResizeW > 0 || r.ResizeH > 0
}

// EffectiveOutputSize resolves the final exported (W, H) given the cropped pixel dimensions.
func (r Recipe) EffectiveOutputSize(croppedW, croppedH int) (int, int) {
	if croppedW <= 0 || croppedH <= 0 {
		return max(croppedW, 1), max(croppedH, 1)
	}
	w, h := r.ResizeW, r.ResizeH
	if w <= 0 && h <= 0 {
		return croppedW, croppedH
	}
	if w > 0 && h <= 0 {
		h = max(int(math.Round(float64(w)*float64(croppedH)/float64(croppedW))), 1)
	} else if h > 0 && w <= 0 {
		w = max(int(math.Round(float64(h)*float64(croppedW)/float64(croppedH))), 1)
	}
	w = min(max(w, 1), 32768)
	h = min(max(h, 1), 32768)
	return w, h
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

func negNonZero(v float64) float64 {
	if v == 0 {
		return 0
	}
	return -v
}

// RotateCW90 rotates both CropBase, Crop, and SpotHeals 90 degrees clockwise, maintaining the
// D4 identity R_{+90} ∘ F_{H,V} = F_{V,H} ∘ R_{+90} and rotating perspective axes.
func (r *Recipe) RotateCW90() {
	r.FlipH, r.FlipV = r.FlipV, r.FlipH
	r.PerspectiveV, r.PerspectiveH = r.PerspectiveH, negNonZero(r.PerspectiveV)
	r.CropBase = r.EffectiveCropBase().RotateCW()
	r.Crop = r.Crop.RotateCW()
	for i := range r.SpotHeals {
		r.SpotHeals[i].transformPoints(func(x, y float64) (float64, float64) { return 1.0 - y, x })
	}
}

// RotateCCW90 rotates both CropBase, Crop, and SpotHeals 90 degrees counter-clockwise, maintaining
// R_{-90} ∘ F_{H,V} = F_{V,H} ∘ R_{-90} and rotating perspective axes.
func (r *Recipe) RotateCCW90() {
	r.FlipH, r.FlipV = r.FlipV, r.FlipH
	r.PerspectiveV, r.PerspectiveH = negNonZero(r.PerspectiveH), r.PerspectiveV
	r.CropBase = r.EffectiveCropBase().RotateCCW()
	r.Crop = r.Crop.RotateCCW()
	for i := range r.SpotHeals {
		r.SpotHeals[i].transformPoints(func(x, y float64) (float64, float64) { return y, 1.0 - x })
	}
}

// ToggleFlipH mirrors horizontally and synchronizes CropBase, Crop, SpotHeals, StraightenDeg, and PerspectiveH.
func (r *Recipe) ToggleFlipH() {
	r.FlipH = !r.FlipH
	r.StraightenDeg = negNonZero(r.StraightenDeg)
	r.PerspectiveH = negNonZero(r.PerspectiveH)
	r.CropBase = r.EffectiveCropBase().FlipHoriz()
	r.Crop = r.Crop.FlipHoriz()
	for i := range r.SpotHeals {
		r.SpotHeals[i].transformPoints(func(x, y float64) (float64, float64) { return 1.0 - x, y })
	}
}

// ToggleFlipV mirrors vertically and synchronizes CropBase, Crop, SpotHeals, StraightenDeg, and PerspectiveV.
func (r *Recipe) ToggleFlipV() {
	r.FlipV = !r.FlipV
	r.StraightenDeg = negNonZero(r.StraightenDeg)
	r.PerspectiveV = negNonZero(r.PerspectiveV)
	r.CropBase = r.EffectiveCropBase().FlipVert()
	r.Crop = r.Crop.FlipVert()
	for i := range r.SpotHeals {
		r.SpotHeals[i].transformPoints(func(x, y float64) (float64, float64) { return x, 1.0 - y })
	}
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

// Reset restores all grading, spot heals, straighten, perspective, flip, and crop parameters to identity.
func (r *Recipe) Reset() {
	r.ResetColor()
	r.ResetSpotHeals()
	r.ResetGeometry()
	r.SplitCompare = false
	r.SplitPos = 0.5
}

// HasLightEdits reports whether any Light slider is non-zero.
func (r Recipe) HasLightEdits() bool {
	return math.Abs(r.Exposure) > 0.001 ||
		math.Abs(r.Contrast) > 0.05 ||
		math.Abs(r.Highlights) > 0.05 ||
		math.Abs(r.Shadows) > 0.05 ||
		math.Abs(r.Whites) > 0.05 ||
		math.Abs(r.Blacks) > 0.05
}

// HasColorGroupEdits reports whether Warmth, Tint, Vibrance, or Saturation is non-zero.
func (r Recipe) HasColorGroupEdits() bool {
	return math.Abs(r.Warmth) > 0.05 ||
		math.Abs(r.Tint) > 0.05 ||
		math.Abs(r.Vibrance) > 0.05 ||
		math.Abs(r.Saturation) > 0.05
}

// HasSpatialDetailEdits reports whether neighborhood-sampling Clarity, Sharpness, or Denoise is active.
func (r Recipe) HasSpatialDetailEdits() bool {
	return math.Abs(r.Clarity) > 0.05 || r.Sharpness > 0.05 || r.Denoise > 0.05
}

// HasDetailEdits reports whether Clarity, Dehaze, Sharpness, Vignette, Denoise, or Grain is non-zero.
func (r Recipe) HasDetailEdits() bool {
	return math.Abs(r.Clarity) > 0.05 ||
		math.Abs(r.Dehaze) > 0.05 ||
		r.Sharpness > 0.05 ||
		math.Abs(r.Vignette) > 0.05 ||
		r.Denoise > 0.05 ||
		r.Grain > 0.05
}

// HasLUTEdits reports whether a .cube 3D LUT is actively applied with non-zero intensity.
func (r Recipe) HasLUTEdits() bool {
	return r.LUTPath != "" && r.LUTIntensity > 0.05
}

// HasSpotHeals reports whether any non-destructive spot heal dabs exist on the recipe.
func (r Recipe) HasSpotHeals() bool {
	return len(r.SpotHeals) > 0
}

// HasCurveEdits reports whether any of the 4 tone curve channels deviates from the linear diagonal.
func (r Recipe) HasCurveEdits() bool {
	return !r.CurveMaster.IsIdentity() ||
		!r.CurveR.IsIdentity() ||
		!r.CurveG.IsIdentity() ||
		!r.CurveB.IsIdentity()
}

// HasHSLEdits reports whether any of the 8 HSL color bands is non-zero.
func (r Recipe) HasHSLEdits() bool {
	for i := 0; i < HSLBandCount; i++ {
		if !r.HSL[i].IsZero() {
			return true
		}
	}
	return false
}

// HasColorEdits reports whether any tone, color, detail, curve, HSL, LUT, or vignette parameter is active.
func (r Recipe) HasColorEdits() bool {
	return r.HasLightEdits() || r.HasColorGroupEdits() || r.HasDetailEdits() || r.HasCurveEdits() || r.HasHSLEdits() || r.HasLUTEdits()
}

// HasPerspectiveEdits reports whether vertical or horizontal perspective correction is active.
func (r Recipe) HasPerspectiveEdits() bool {
	return math.Abs(r.PerspectiveV) > 0.05 || math.Abs(r.PerspectiveH) > 0.05
}

// HasGeometryEdits reports whether crop, straighten, perspective, flip, or resize differs from original.
func (r Recipe) HasGeometryEdits() bool {
	return math.Abs(r.StraightenDeg) > 0.01 || r.HasPerspectiveEdits() || r.FlipH || r.FlipV || !r.Crop.IsFull() || r.HasResizeEdits()
}

// CanLosslessRotateFlip reports whether the recipe + annotations consist solely of
// discrete 90-degree rotation / mirror flip with zero color, spot heal, crop, warp, resize, or annotation edits.
func (r Recipe) CanLosslessRotateFlip(rotation90 int, annCount int) bool {
	if annCount > 0 || r.HasColorEdits() || r.HasSpotHeals() || math.Abs(r.StraightenDeg) > 0.01 ||
		r.HasPerspectiveEdits() || !r.Crop.IsFull() || r.HasResizeEdits() {
		return false
	}
	return ((rotation90%360)+360)%360 != 0 || r.FlipH || r.FlipV
}

// IsModified reports whether any non-destructive edit differs from the original.
func (r Recipe) IsModified() bool {
	return r.HasColorEdits() || r.HasSpotHeals() || r.HasGeometryEdits()
}

// ColorEqualApprox reports whether all grading parameters of two recipes match within epsilon.
func (r Recipe) ColorEqualApprox(o Recipe) bool {
	if math.Abs(r.Exposure-o.Exposure) > 1e-4 ||
		math.Abs(r.Contrast-o.Contrast) > 1e-4 ||
		math.Abs(r.Highlights-o.Highlights) > 1e-4 ||
		math.Abs(r.Shadows-o.Shadows) > 1e-4 ||
		math.Abs(r.Whites-o.Whites) > 1e-4 ||
		math.Abs(r.Blacks-o.Blacks) > 1e-4 ||
		math.Abs(r.Warmth-o.Warmth) > 1e-4 ||
		math.Abs(r.Tint-o.Tint) > 1e-4 ||
		math.Abs(r.Vibrance-o.Vibrance) > 1e-4 ||
		math.Abs(r.Saturation-o.Saturation) > 1e-4 ||
		math.Abs(r.Clarity-o.Clarity) > 1e-4 ||
		math.Abs(r.Dehaze-o.Dehaze) > 1e-4 ||
		math.Abs(r.Sharpness-o.Sharpness) > 1e-4 ||
		math.Abs(r.Vignette-o.Vignette) > 1e-4 ||
		math.Abs(r.Denoise-o.Denoise) > 1e-4 ||
		math.Abs(r.Grain-o.Grain) > 1e-4 ||
		r.LUTPath != o.LUTPath ||
		math.Abs(r.LUTIntensity-o.LUTIntensity) > 1e-4 {
		return false
	}
	if !r.CurveMaster.EqualApprox(o.CurveMaster) ||
		!r.CurveR.EqualApprox(o.CurveR) ||
		!r.CurveG.EqualApprox(o.CurveG) ||
		!r.CurveB.EqualApprox(o.CurveB) {
		return false
	}
	for i := 0; i < HSLBandCount; i++ {
		if !r.HSL[i].EqualApprox(o.HSL[i]) {
			return false
		}
	}
	if !SpotHealsEqual(r.SpotHeals, o.SpotHeals) {
		return false
	}
	return true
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
