package app

import (
	"math"

	"github.com/egoist/mygo/ui"
)

const (
	MinZoomScale = 0.05
	MaxZoomScale = 64.0
)

// SafeInsets defines the outer darkroom margins reserved for floating pills
// so that Fit mode guarantees 0% pixel occlusion.
type SafeInsets struct {
	Top    float32
	Bottom float32
	Left   float32
	Right  float32
}

// DefaultInspectInsets returns safe margins for default inspection mode
// (symmetric 40px top bar + 40px bottom bar with calm 12px stage breathing).
func DefaultInspectInsets() SafeInsets {
	return SafeInsets{Top: 52, Bottom: 52, Left: 20, Right: 20}
}

// QuickEditInsets returns safe margins for Quick Edit / Crop mode
// (40px top bar + 52px docked horizontal vernier ruler console at bottom).
func QuickEditInsets() SafeInsets {
	return SafeInsets{Top: 52, Bottom: 64, Left: 20, Right: 20}
}

// PureCanvasInsets returns zero margins for Tab pure-canvas mode.
func PureCanvasInsets() SafeInsets {
	return SafeInsets{Top: 0, Bottom: 0, Left: 0, Right: 0}
}

// Viewport manages the image-to-stage transform with Safe Stage Inset framing,
// Figma-style cursor-anchored zooming, Zoom > Fit full-bleed roaming (Decision 1A),
// and discrete 90-degree viewing rotation.
type Viewport struct {
	FitMode              bool
	FitWidthMode         bool    // Fit image width to safe stage width (starts at top, wheel scrolls vertically on long images)
	FitHeightMode        bool    // Fit image height to safe stage height (starts at left, ideal for ultra-wide panoramas)
	FitWidthAlignPending int8    // Pending edge alignment on next ClampPan/DisplayRect in FitWidthMode (+1=top, -1=bottom)
	NoUpscaleFit         bool    // When true, FitScale caps at 1:1 physical pixels so small icons stay crisp instead of blurry upscaling
	Scale                float32 // DIPs per image pixel (1/DeviceRatio() == 100% / 1:1 physical pixel)
	DeviceScale          float32 // Physical screen pixels per DIP (e.g. 2.0 on 200% HiDPI; <=0 treated as 1.0)
	OffsetX              float32 // Pan offset from safe/stage center in DIPs
	OffsetY              float32
	Rotation90           int // 0, 90, 180, 270 clockwise
	FlipH                bool
	FlipV                bool
	Pixelated            bool
}

// NewViewport creates a viewport defaulted to zero-occlusion Fit mode.
func NewViewport() Viewport {
	return Viewport{
		FitMode: true,
		Scale:   1.0,
	}
}

// DeviceRatio returns the active physical-pixels-per-DIP ratio, defaulting to 1.0 when unset.
func (v *Viewport) DeviceRatio() float32 {
	if v.DeviceScale <= 0 || math.IsNaN(float64(v.DeviceScale)) || math.IsInf(float64(v.DeviceScale), 0) {
		return 1.0
	}
	return v.DeviceScale
}

// ActualScale returns the DIPs-per-image-pixel scale where 1 image pixel maps to 1 physical screen pixel (100%).
func (v *Viewport) ActualScale() float32 {
	return 1.0 / v.DeviceRatio()
}

// SyncDeviceScale updates the physical-pixels-per-DIP ratio and preserves the physical zoom
// percentage and centered pixel anchor when moving across monitors of different DPI.
func (v *Viewport) SyncDeviceScale(scale float32) bool {
	if scale <= 0 || math.IsNaN(float64(scale)) || math.IsInf(float64(scale), 0) {
		return false
	}
	prev := v.DeviceRatio()
	if v.DeviceScale > 0 && math.Abs(float64(v.DeviceScale-scale)) < 1e-4 {
		return false
	}
	v.DeviceScale = scale
	changed := math.Abs(float64(prev-scale)) >= 1e-4
	if !v.FitMode && changed {
		ratio := prev / scale
		v.Scale *= ratio
		v.OffsetX *= ratio
		v.OffsetY *= ratio
	}
	return changed
}

// Reset returns to Fit mode with zero pan and zero rotation while preserving DeviceScale & NoUpscaleFit.
func (v *Viewport) Reset() {
	v.FitMode = true
	v.FitWidthMode = false
	v.FitHeightMode = false
	v.FitWidthAlignPending = 0
	v.Scale = v.ActualScale()
	v.OffsetX = 0
	v.OffsetY = 0
	v.Rotation90 = 0
	v.FlipH = false
	v.FlipV = false
}

// Fit resets zoom and pan to Safe Stage Fit while preserving Rotation90 & Pixelated.
func (v *Viewport) Fit() {
	v.FitMode = true
	v.FitWidthMode = false
	v.FitHeightMode = false
	v.FitWidthAlignPending = 0
	v.OffsetX = 0
	v.OffsetY = 0
}

// FitWidth scales the image to fill the safe stage width and aligns the top of tall images to the top safe margin.
func (v *Viewport) FitWidth(stageW, stageH, imgW, imgH float32, insets SafeInsets) {
	ew, eh := v.EffectiveSize(imgW, imgH)
	if !isFinitePos32(ew) || !isFinitePos32(eh) || !isFinitePos32(stageW) || !isFinitePos32(stageH) {
		return
	}
	safe := SafeRect(stageW, stageH, insets)
	s := safe.W / ew
	lo, hi := v.scaleBounds(stageW, stageH, imgW, imgH, insets)
	s = clamp32(s, lo, hi)
	v.FitMode = false
	v.FitWidthMode = true
	v.FitHeightMode = false
	v.FitWidthAlignPending = 0
	v.Scale = s
	v.OffsetX = 0
	dispH := eh * s
	if dispH > safe.H {
		// Align top edge cleanly to safe.Y so long screenshots / webtoons begin at the very top
		// using the exact same expression as ClampPan to avoid cross-arch FMA 1-ULP drift.
		v.OffsetY = (dispH - safe.H) * 0.5
	} else {
		v.OffsetY = 0
	}
}

// FitHeight scales the image to fill the safe stage height and aligns the left edge of wide panoramas to the left safe margin.
func (v *Viewport) FitHeight(stageW, stageH, imgW, imgH float32, insets SafeInsets) {
	ew, eh := v.EffectiveSize(imgW, imgH)
	if !isFinitePos32(ew) || !isFinitePos32(eh) || !isFinitePos32(stageW) || !isFinitePos32(stageH) {
		return
	}
	safe := SafeRect(stageW, stageH, insets)
	s := safe.H / eh
	lo, hi := v.scaleBounds(stageW, stageH, imgW, imgH, insets)
	s = clamp32(s, lo, hi)
	v.FitMode = false
	v.FitWidthMode = false
	v.FitHeightMode = true
	v.FitWidthAlignPending = 0
	v.Scale = s
	v.OffsetY = 0
	dispW := ew * s
	if dispW > safe.W {
		v.OffsetX = (dispW - safe.W) * 0.5
	} else {
		v.OffsetX = 0
	}
}

func (v *Viewport) applyPendingFitWidthAlign(stageW, stageH, imgW, imgH float32, insets SafeInsets) {
	if !v.FitWidthMode || v.FitWidthAlignPending == 0 {
		return
	}
	ew, eh := v.EffectiveSize(imgW, imgH)
	if !isFinitePos32(ew) || !isFinitePos32(eh) || !isFinitePos32(stageW) || !isFinitePos32(stageH) {
		return
	}
	safe := SafeRect(stageW, stageH, insets)
	s := v.EffectiveScale(stageW, stageH, imgW, imgH, insets)
	v.Scale = s
	v.OffsetX = 0
	dispH := eh * s
	if dispH > safe.H {
		maxY := (dispH - safe.H) * 0.5
		if v.FitWidthAlignPending < 0 {
			v.OffsetY = -maxY
		} else {
			v.OffsetY = maxY
		}
	} else {
		v.OffsetY = 0
	}
	v.FitWidthAlignPending = 0
}

// RotateCW rotates the display orientation 90 degrees clockwise and re-fits if in FitMode.
// Because rendering applies Rotation90 followed by FlipH/FlipV (T = F ∘ R), rotating a
// flipped image on screen by ±90° satisfies R_{±90} ∘ F_H = F_V ∘ R_{±90}, so FlipH and FlipV swap.
func (v *Viewport) RotateCW() {
	v.Rotation90 = (v.Rotation90 + 90) % 360
	v.FlipH, v.FlipV = v.FlipV, v.FlipH
	if v.FitMode {
		v.OffsetX = 0
		v.OffsetY = 0
	}
}

// RotateCCW rotates 90 degrees counter-clockwise.
func (v *Viewport) RotateCCW() {
	v.Rotation90 = (v.Rotation90 + 270) % 360
	v.FlipH, v.FlipV = v.FlipV, v.FlipH
	if v.FitMode {
		v.OffsetX = 0
		v.OffsetY = 0
	}
}

// ToggleFlipH mirrors the display orientation horizontally.
func (v *Viewport) ToggleFlipH() {
	v.FlipH = !v.FlipH
}

// ToggleFlipV mirrors the display orientation vertically.
func (v *Viewport) ToggleFlipV() {
	v.FlipV = !v.FlipV
}

// EffectiveSize swaps width and height when rotated 90 or 270 degrees.
func (v *Viewport) EffectiveSize(imgW, imgH float32) (float32, float32) {
	if v.Rotation90 == 90 || v.Rotation90 == 270 {
		return imgH, imgW
	}
	return imgW, imgH
}

// SafeRect computes the unobstructed safe box inside the stage.
func SafeRect(stageW, stageH float32, insets SafeInsets) ui.Rect {
	w := max(stageW-insets.Left-insets.Right, 1)
	h := max(stageH-insets.Top-insets.Bottom, 1)
	return ui.Rect{
		X: insets.Left,
		Y: insets.Top,
		W: w,
		H: h,
	}
}

// FitScale computes the scale that fits the image inside the Safe Stage Inset.
func (v *Viewport) FitScale(stageW, stageH, imgW, imgH float32, insets SafeInsets) float32 {
	ew, eh := v.EffectiveSize(imgW, imgH)
	if !isFinitePos32(ew) || !isFinitePos32(eh) || !isFinitePos32(stageW) || !isFinitePos32(stageH) {
		return 1.0
	}
	safe := SafeRect(stageW, stageH, insets)
	sx := safe.W / ew
	sy := safe.H / eh
	s := min(sx, sy)
	if !isFinitePos32(s) {
		return 1.0
	}
	if v.NoUpscaleFit {
		actual := v.ActualScale()
		if s > actual {
			s = actual
		}
	}
	return s
}

func (v *Viewport) scaleBounds(stageW, stageH, imgW, imgH float32, insets SafeInsets) (float32, float32) {
	fit := v.FitScale(stageW, stageH, imgW, imgH, insets)
	dr := v.DeviceRatio()
	return min(float32(MinZoomScale)/dr, fit), max(float32(MaxZoomScale)/dr, fit)
}

// EffectiveScale returns the actual active scale (resolving FitMode / FitWidthMode / FitHeightMode dynamically).
func (v *Viewport) EffectiveScale(stageW, stageH, imgW, imgH float32, insets SafeInsets) float32 {
	if v.FitMode {
		return v.FitScale(stageW, stageH, imgW, imgH, insets)
	}
	lo, hi := v.scaleBounds(stageW, stageH, imgW, imgH, insets)
	if v.FitWidthMode {
		ew, _ := v.EffectiveSize(imgW, imgH)
		if ew > 0 {
			safe := SafeRect(stageW, stageH, insets)
			return clamp32(safe.W/ew, lo, hi)
		}
	}
	if v.FitHeightMode {
		_, eh := v.EffectiveSize(imgW, imgH)
		if eh > 0 {
			safe := SafeRect(stageW, stageH, insets)
			return clamp32(safe.H/eh, lo, hi)
		}
	}
	return clamp32(v.Scale, lo, hi)
}

// IsAtFit reports whether the viewport is currently in Fit mode or has zoomed/centered
// directly onto the exact Fit scale percentage.
func (v *Viewport) IsAtFit(stageW, stageH, imgW, imgH float32, insets SafeInsets) bool {
	if v.FitMode {
		return true
	}
	if imgW <= 0 || imgH <= 0 || stageW <= 0 || stageH <= 0 {
		return false
	}
	fit := v.FitScale(stageW, stageH, imgW, imgH, insets)
	fitPct := int(math.Round(float64(fit*v.DeviceRatio()) * 100))
	if fitPct < 1 {
		fitPct = 1
	}
	curPct := v.Percent(stageW, stageH, imgW, imgH, insets)
	scaleMatches := math.Abs(float64(v.Scale-fit)) <= float64(fit)*0.015 || curPct == fitPct
	return scaleMatches && math.Abs(float64(v.OffsetX)) <= 1.5 && math.Abs(float64(v.OffsetY)) <= 1.5
}

// IsRoaming reports whether the viewport is zoomed beyond FitScale (Decision 1A).
// When true, the image is allowed to bleed across the full stage underneath the
// floating Liquid Glass pills so that edge lens refraction activates naturally.
func (v *Viewport) IsRoaming(stageW, stageH, imgW, imgH float32, insets SafeInsets) bool {
	if v.FitMode {
		return false
	}
	fit := v.FitScale(stageW, stageH, imgW, imgH, insets)
	s := v.EffectiveScale(stageW, stageH, imgW, imgH, insets)
	return s > fit*1.005
}

// AnchorCenter returns the center of the stage's safe rectangle.
func AnchorCenter(stageW, stageH float32, insets SafeInsets) (float32, float32) {
	safe := SafeRect(stageW, stageH, insets)
	return safe.X + safe.W/2, safe.Y + safe.H/2
}

// DisplayRect returns the exact destination rectangle (in stage-local DIPs) where the
// oriented image should be painted.
func (v *Viewport) DisplayRect(stageW, stageH, imgW, imgH float32, insets SafeInsets) ui.Rect {
	ew, eh := v.EffectiveSize(imgW, imgH)
	if !isFinitePos32(ew) || !isFinitePos32(eh) || !isFinitePos32(stageW) || !isFinitePos32(stageH) {
		return ui.Rect{}
	}
	v.applyPendingFitWidthAlign(stageW, stageH, imgW, imgH, insets)
	scale := v.EffectiveScale(stageW, stageH, imgW, imgH, insets)
	cx, cy := AnchorCenter(stageW, stageH, insets)
	offX := finiteOrZero32(v.OffsetX)
	offY := finiteOrZero32(v.OffsetY)
	w := ew * scale
	h := eh * scale
	return ui.Rect{
		X: cx + offX - w/2,
		Y: cy + offY - h/2,
		W: w,
		H: h,
	}
}

// ZoomAt performs Figma-style cursor-anchored zooming, keeping the exact pixel under
// (cursorX, cursorY) locked beneath the pointer.
func (v *Viewport) ZoomAt(cursorX, cursorY, stageW, stageH, imgW, imgH, factor float32, insets SafeInsets) {
	if !isFinitePos32(factor) || !isFinitePos32(stageW) || !isFinitePos32(stageH) || !isFinitePos32(imgW) || !isFinitePos32(imgH) {
		return
	}
	lo, hi := v.scaleBounds(stageW, stageH, imgW, imgH, insets)
	oldScale := v.EffectiveScale(stageW, stageH, imgW, imgH, insets)
	newScale := clamp32(oldScale*factor, lo, hi)
	if math.Abs(float64(newScale-oldScale)) < 1e-6 {
		return
	}
	if !isFinite32(cursorX) || !isFinite32(cursorY) || cursorX < 0 || cursorY < 0 {
		cursorX, cursorY = AnchorCenter(stageW, stageH, insets)
	}
	v.OffsetX = finiteOrZero32(v.OffsetX)
	v.OffsetY = finiteOrZero32(v.OffsetY)

	oldRect := v.DisplayRect(stageW, stageH, imgW, imgH, insets)
	anchorX := cursorX
	anchorY := cursorY
	if oldRect.W > 0 && oldRect.H > 0 {
		anchorX = clamp32(cursorX, oldRect.X, oldRect.X+oldRect.W)
		anchorY = clamp32(cursorY, oldRect.Y, oldRect.Y+oldRect.H)
	}

	cx, cy := AnchorCenter(stageW, stageH, insets)
	// Current image center in stage coords is (cx + OffsetX, cy + OffsetY).
	// Keep (anchor - imgCenter) scaled by newScale/oldScale so the exact pixel under the pointer never drifts.
	ratio := newScale / oldScale
	imgCenterX := cx + v.OffsetX
	imgCenterY := cy + v.OffsetY

	newCenterX := anchorX - (anchorX-imgCenterX)*ratio
	newCenterY := anchorY - (anchorY-imgCenterY)*ratio

	v.FitMode = false
	v.FitWidthMode = false
	v.FitHeightMode = false
	v.FitWidthAlignPending = 0
	v.Scale = newScale
	v.OffsetX = newCenterX - cx
	v.OffsetY = newCenterY - cy

	// Bidirectional Fit detent: snap cleanly into FitMode whether zooming down from > Fit,
	// zooming up from < Fit across FitScale, or landing within ±1.5% of FitScale.
	fit := v.FitScale(stageW, stageH, imgW, imgH, insets)
	nearFit := math.Abs(float64(newScale-fit)) <= float64(fit)*0.015
	crossedDown := oldScale > fit*1.005 && factor < 1.0 && newScale <= fit*1.015 && newScale >= fit*0.76
	crossedUp := oldScale < fit*0.995 && factor > 1.0 && newScale >= fit*0.985 && newScale <= fit*1.28
	if nearFit || crossedDown || crossedUp {
		v.Fit()
		return
	}
	v.ClampPan(stageW, stageH, imgW, imgH, insets)
}

// SetScaleContinuous sets an exact target scale anchored at (cursorX, cursorY) — or safe center when
// negative — for stepless logarithmic zoom sliders, scrubbing, exact % entry, and 1% fine wheel zooming.
// When gentleFitSnap is false, zero Fit detent is applied so every 1% increment can be held cleanly.
func (v *Viewport) SetScaleContinuous(cursorX, cursorY, stageW, stageH, imgW, imgH, targetScale float32, gentleFitSnap bool, insets SafeInsets) {
	if !isFinitePos32(targetScale) || !isFinitePos32(stageW) || !isFinitePos32(stageH) || !isFinitePos32(imgW) || !isFinitePos32(imgH) {
		return
	}
	lo, hi := v.scaleBounds(stageW, stageH, imgW, imgH, insets)
	oldScale := v.EffectiveScale(stageW, stageH, imgW, imgH, insets)
	newScale := clamp32(targetScale, lo, hi)
	if !isFinitePos32(oldScale) {
		oldScale = 1.0
	}
	cx, cy := AnchorCenter(stageW, stageH, insets)
	if !isFinite32(cursorX) || !isFinite32(cursorY) || cursorX < 0 || cursorY < 0 {
		cursorX, cursorY = cx, cy
	}
	v.OffsetX = finiteOrZero32(v.OffsetX)
	v.OffsetY = finiteOrZero32(v.OffsetY)

	if gentleFitSnap {
		fit := v.FitScale(stageW, stageH, imgW, imgH, insets)
		if math.Abs(float64(newScale-fit)) <= float64(fit)*0.008 {
			v.Fit()
			return
		}
	}

	oldRect := v.DisplayRect(stageW, stageH, imgW, imgH, insets)
	anchorX, anchorY := cursorX, cursorY
	if oldRect.W > 0 && oldRect.H > 0 {
		anchorX = clamp32(cursorX, oldRect.X, oldRect.X+oldRect.W)
		anchorY = clamp32(cursorY, oldRect.Y, oldRect.Y+oldRect.H)
	}

	ratio := newScale / oldScale
	imgCenterX := cx + v.OffsetX
	imgCenterY := cy + v.OffsetY
	newCenterX := anchorX - (anchorX-imgCenterX)*ratio
	newCenterY := anchorY - (anchorY-imgCenterY)*ratio

	v.FitMode = false
	v.FitWidthMode = false
	v.FitHeightMode = false
	v.FitWidthAlignPending = 0
	v.Scale = newScale
	v.OffsetX = newCenterX - cx
	v.OffsetY = newCenterY - cy
	v.ClampPan(stageW, stageH, imgW, imgH, insets)
}

// StepPercent nudges the zoom level by deltaPct percentage points (e.g. -1 or +1) with zero Fit snap deadzone.
func (v *Viewport) StepPercent(stageW, stageH, imgW, imgH float32, deltaPct int, insets SafeInsets) {
	dr := v.DeviceRatio()
	curPct := v.Percent(stageW, stageH, imgW, imgH, insets)
	lo, hi := v.scaleBounds(stageW, stageH, imgW, imgH, insets)
	minPct := max(int(math.Floor(float64(lo*dr)*100)), 1)
	maxPct := max(int(math.Ceil(float64(hi*dr)*100)), 6400)
	nextPct := curPct + deltaPct
	if nextPct < minPct {
		nextPct = minPct
	} else if nextPct > maxPct {
		nextPct = maxPct
	}
	v.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, (float32(nextPct)/100.0)/dr, false, insets)
}

// SetActualSize switches to 1:1 (100% physical pixels) centered on (cursorX, cursorY), or stage center if negative.
func (v *Viewport) SetActualSize(cursorX, cursorY, stageW, stageH, imgW, imgH float32, insets SafeInsets) {
	if stageW <= 0 || stageH <= 0 || imgW <= 0 || imgH <= 0 {
		return
	}
	v.SetScaleContinuous(cursorX, cursorY, stageW, stageH, imgW, imgH, v.ActualScale(), false, insets)
}

// ToggleFitOrActual toggles between Fit mode and 1:1 actual pixel inspection.
func (v *Viewport) ToggleFitOrActual(cursorX, cursorY, stageW, stageH, imgW, imgH float32, insets SafeInsets) {
	if !v.IsAtFit(stageW, stageH, imgW, imgH, insets) {
		v.Fit()
		return
	}
	if cursorX < 0 || cursorY < 0 {
		cursorX, cursorY = AnchorCenter(stageW, stageH, insets)
	}
	fit := v.FitScale(stageW, stageH, imgW, imgH, insets)
	actual := v.ActualScale()
	if math.Abs(float64(fit-actual)) < float64(actual)*0.02 {
		// Already roughly 1:1 at Fit -> zoom to 200% for meaningful inspection.
		v.ZoomAt(cursorX, cursorY, stageW, stageH, imgW, imgH, 2.0, insets)
		return
	}
	v.SetActualSize(cursorX, cursorY, stageW, stageH, imgW, imgH, insets)
}

// Pan shifts the image by (dx, dy) DIPs and clamps tightly to visible stage bounds so manual
// dragging never slides a non-overflowing axis into blank void.
func (v *Viewport) Pan(dx, dy, stageW, stageH, imgW, imgH float32, insets SafeInsets) {
	if v.FitMode {
		return
	}
	v.applyPendingFitWidthAlign(stageW, stageH, imgW, imgH, insets)
	ew, eh := v.EffectiveSize(imgW, imgH)
	if !isFinitePos32(ew) || !isFinitePos32(eh) || !isFinitePos32(stageW) || !isFinitePos32(stageH) {
		return
	}
	safe := SafeRect(stageW, stageH, insets)
	scale := v.EffectiveScale(stageW, stageH, imgW, imgH, insets)
	dispW, dispH := ew*scale, eh*scale

	if dispW > safe.W {
		maxX := (dispW - safe.W) * 0.5
		v.OffsetX = clamp32(finiteOrZero32(v.OffsetX)+finiteOrZero32(dx), -maxX, maxX)
	} else {
		v.OffsetX = 0
	}
	if dispH > safe.H {
		maxY := (dispH - safe.H) * 0.5
		v.OffsetY = clamp32(finiteOrZero32(v.OffsetY)+finiteOrZero32(dy), -maxY, maxY)
	} else {
		v.OffsetY = 0
	}
}

// ClampPan ensures the image can never be dragged out of view while preserving C⁰ continuity
// across Fit <-> Roaming and 0.00px cursor-anchor lock at every zoom level and aspect ratio.
func (v *Viewport) ClampPan(stageW, stageH, imgW, imgH float32, insets SafeInsets) {
	if v.FitMode {
		v.OffsetX = 0
		v.OffsetY = 0
		return
	}
	if v.FitWidthMode {
		v.applyPendingFitWidthAlign(stageW, stageH, imgW, imgH, insets)
		ew, eh := v.EffectiveSize(imgW, imgH)
		if !isFinitePos32(ew) || !isFinitePos32(eh) || !isFinitePos32(stageW) || !isFinitePos32(stageH) {
			return
		}
		safe := SafeRect(stageW, stageH, insets)
		scale := v.EffectiveScale(stageW, stageH, imgW, imgH, insets)
		dispH := eh * scale
		v.OffsetX = 0
		if dispH > safe.H {
			maxY := (dispH - safe.H) * 0.5
			v.OffsetY = clamp32(finiteOrZero32(v.OffsetY), -maxY, maxY)
		} else {
			v.OffsetY = 0
		}
		return
	}
	if v.FitHeightMode {
		ew, eh := v.EffectiveSize(imgW, imgH)
		if !isFinitePos32(ew) || !isFinitePos32(eh) || !isFinitePos32(stageW) || !isFinitePos32(stageH) {
			return
		}
		safe := SafeRect(stageW, stageH, insets)
		scale := v.EffectiveScale(stageW, stageH, imgW, imgH, insets)
		dispW := ew * scale
		v.OffsetY = 0
		if dispW > safe.W {
			maxX := (dispW - safe.W) * 0.5
			v.OffsetX = clamp32(finiteOrZero32(v.OffsetX), -maxX, maxX)
		} else {
			v.OffsetX = 0
		}
		return
	}
	ew, eh := v.EffectiveSize(imgW, imgH)
	if !isFinitePos32(ew) || !isFinitePos32(eh) || !isFinitePos32(stageW) || !isFinitePos32(stageH) {
		return
	}
	if !v.IsRoaming(stageW, stageH, imgW, imgH, insets) {
		v.OffsetX = 0
		v.OffsetY = 0
		return
	}

	scale := v.EffectiveScale(stageW, stageH, imgW, imgH, insets)
	dispW, dispH := ew*scale, eh*scale
	fitScale := v.FitScale(stageW, stageH, imgW, imgH, insets)
	fitW, fitH := ew*fitScale, eh*fitScale

	halfOverX := max((dispW-fitW)*0.5, 0)
	halfOverY := max((dispH-fitH)*0.5, 0)
	v.OffsetX = clamp32(finiteOrZero32(v.OffsetX), -halfOverX, halfOverX)
	v.OffsetY = clamp32(finiteOrZero32(v.OffsetY), -halfOverY, halfOverY)
}

// Percent returns the physical zoom percentage rounded to nearest integer (e.g., 100 for 1:1 physical pixel).
func (v *Viewport) Percent(stageW, stageH, imgW, imgH float32, insets SafeInsets) int {
	s := v.EffectiveScale(stageW, stageH, imgW, imgH, insets) * v.DeviceRatio()
	p := int(math.Round(float64(s) * 100))
	if p < 1 {
		return 1
	}
	return p
}

func isFinite32(v float32) bool {
	return !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0)
}

func isFinitePos32(v float32) bool {
	return v > 0 && !math.IsInf(float64(v), 0)
}

func finiteOrZero32(v float32) float32 {
	if !isFinite32(v) {
		return 0
	}
	return v
}

func clamp32(v, lo, hi float32) float32 {
	if !(v >= lo) {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
