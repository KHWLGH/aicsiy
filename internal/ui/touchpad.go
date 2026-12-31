package ui

import (
	"math"
	"time"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

// stickyPreciseWindow is how long after a touchpad (Precise) scroll event a whole-notch event is still
// treated as part of the same touchpad gesture. Windows tells touchpads from mouse wheels only by
// whether the delta is a multiple of WHEEL_DELTA (120), so a fast two-finger swipe occasionally
// emits whole-notch deltas mid-gesture that would otherwise flip images or jump a zoom detent.
const stickyPreciseWindow = 350 * time.Millisecond

// scrollAccumIdle resets an accumulator once a gesture pauses this long.
const scrollAccumIdle = 400 * time.Millisecond

// TouchpadState tracks touchpad gesture detection and the per-control scroll accumulators that turn
// a touchpad's stream of tiny pixel deltas into discrete steps (one image, one zoom detent...).
type TouchpadState struct {
	lastPrecise time.Time

	filmstrip       scrollAccum
	dial            scrollAccum
	zoomPill        scrollAccum
	stageSwipe      scrollAccum
	settingsSliders map[string]*scrollAccum
}

// normalizeScroll keeps momentum and whole-notch deltas in a touchpad gesture precise.
func (a *AppUI) normalizeScroll(ev myui.InputEvent) myui.InputEvent {
	if ev.Kind != myui.InputScroll {
		return ev
	}
	now := ev.Time
	if now.IsZero() {
		now = time.Now()
	}
	if ev.Precise || ev.Momentum {
		ev.Precise = true
		a.touchpad.lastPrecise = now
		return ev
	}
	if !a.touchpad.lastPrecise.IsZero() {
		if d := now.Sub(a.touchpad.lastPrecise); d >= 0 && d < stickyPreciseWindow {
			ev.Precise = true
			a.touchpad.lastPrecise = now
		}
	}
	return ev
}

// At fit, only a deliberate horizontal two-finger swipe advances the playlist.
func (a *AppUI) swipeStageAtFit(ev myui.InputEvent) {
	if math.Abs(float64(ev.DX)) <= math.Abs(float64(ev.DY))*1.4 {
		return
	}
	steps := a.touchpad.stageSwipe.Steps(ev, ev.DX, 85)
	for ; steps > 0; steps-- {
		a.State.StepDualPage(+1)
	}
	for ; steps < 0; steps++ {
		a.State.StepDualPage(-1)
	}
}

// dominantScroll returns the larger-magnitude axis of a scroll event, with horizontal deltas mapped
// by hSign (+1: rightward counts like downward, -1: rightward counts like upward).
func dominantScroll(ev myui.InputEvent, hSign float32) float32 {
	if math.Abs(float64(ev.DX)) > math.Abs(float64(ev.DY)) {
		return ev.DX * hSign
	}
	return ev.DY
}

// scrollAccum converts scroll deltas into whole steps: a mouse wheel notch is always exactly one
// step, while a touchpad accumulates v DIPs and yields one step per threshold DIPs.
type scrollAccum struct {
	acc  float32
	last time.Time
}

// Steps returns the signed number of steps v (positive = forward) is worth.
func (s *scrollAccum) Steps(ev myui.InputEvent, v, threshold float32) int {
	now := ev.Time
	if now.IsZero() {
		now = time.Now()
	}
	if !ev.Precise {
		s.acc = 0
		s.last = now
		switch {
		case v > 0:
			return 1
		case v < 0:
			return -1
		}
		return 0
	}
	if threshold <= 0 {
		threshold = 1
	}
	if s.last.IsZero() || now.Sub(s.last) > scrollAccumIdle || (s.acc > 0 && v < 0) || (s.acc < 0 && v > 0) {
		s.acc = 0
	}
	s.last = now
	s.acc += v
	steps := int(s.acc / threshold)
	s.acc -= float32(steps) * threshold
	return steps
}

// stepViewportZoomByScroll steps vp one percentage point per wheel notch, or per 24 DIPs of
// touchpad travel. Scrolling up / right zooms in. Returns true if vp was stepped.
func (a *AppUI) stepViewportZoomByScroll(ev myui.InputEvent, vp *app.Viewport, stageW, stageH, imgW, imgH float32, insets app.SafeInsets) bool {
	if vp == nil || imgW <= 0 || imgH <= 0 {
		return false
	}
	ev = a.normalizeScroll(ev)
	steps := a.touchpad.zoomPill.Steps(ev, dominantScroll(ev, -1), 24)
	if steps == 0 {
		return false
	}
	for ; steps > 0; steps-- {
		vp.StepPercent(stageW, stageH, imgW, imgH, -1, insets)
	}
	for ; steps < 0; steps++ {
		vp.StepPercent(stageW, stageH, imgW, imgH, +1, insets)
	}
	return true
}

// stepZoomPillByScroll steps the primary viewport zoom pill / vernier one detent per wheel notch,
// or one detent per 24 DIPs of touchpad travel. Scrolling up / right zooms in.
func (a *AppUI) stepZoomPillByScroll(ev myui.InputEvent, stageW, stageH, imgW, imgH float32, insets app.SafeInsets) {
	a.stepViewportZoomByScroll(ev, &a.State.Viewport, stageW, stageH, imgW, imgH, insets)
}

func (t *TouchpadState) settingsSliderAccum(key string) *scrollAccum {
	if t.settingsSliders == nil {
		t.settingsSliders = make(map[string]*scrollAccum, 4)
	}
	s := t.settingsSliders[key]
	if s == nil {
		s = &scrollAccum{}
		t.settingsSliders[key] = s
	}
	return s
}

// preciseSliderFactor returns how many "wheel notches" a scroll event on a continuous slider is
// worth: exactly ±1 for a mouse wheel, and proportional (1 per 20 DIPs) for a touchpad.
func preciseSliderFactor(ev myui.InputEvent, v float32) float64 {
	if !ev.Precise {
		switch {
		case v > 0:
			return 1
		case v < 0:
			return -1
		}
		return 0
	}
	f := float64(v) / 20.0
	return clampF64(f, -4, 4)
}
