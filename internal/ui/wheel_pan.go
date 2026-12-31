package ui

import (
	"time"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

const wheelPanDuration = 140 * time.Millisecond

// A wheel gesture belongs to the pane under the pointer, which can differ
// from the focused pane in a side-by-side or top/bottom comparison.
type wheelPane struct {
	vp            *app.Viewport
	slot          app.CompareSlot
	width, height float32
	imgW, imgH    float32
	insets        app.SafeInsets
}

func (a *AppUI) handleStageScroll(ev myui.InputEvent, stageW, stageH, imgW, imgH float32, insets app.SafeInsets, allowSwipe bool) bool {
	return a.handleViewportScroll(ev, wheelPane{
		vp: &a.State.Viewport, width: stageW, height: stageH,
		imgW: imgW, imgH: imgH, insets: insets,
	}, allowSwipe)
}

func (a *AppUI) handleViewportScroll(ev myui.InputEvent, pane wheelPane, allowSwipe bool) bool {
	a.wakeChrome()
	ev = a.normalizeScroll(ev)
	st := a.State
	vp := pane.vp
	zoom := ev.Mods&(myui.Ctrl|myui.Cmd|myui.Alt) != 0
	if !zoom && a.handleSpotHealWheel(dominantScroll(ev, -1)) {
		a.wheelPan = wheelPanAnimation{}
		return true
	}

	inspect := st.Mode == app.ModeInspect
	shift := ev.Mods&myui.Shift != 0
	panMode := inspect && (shift || ev.DX != 0 || vp.FitWidthMode || vp.FitHeightMode || st.Settings.WheelMode == app.WheelPan)
	if !zoom && (ev.Precise || panMode) {
		if vp.FitMode {
			a.wheelPan = wheelPanAnimation{}
			if allowSwipe && inspect && ev.Precise && !shift {
				a.swipeStageAtFit(ev)
			}
			return true
		}
		if inspect && shift {
			ev.DX, ev.DY = dominantScroll(ev, 1), 0
		}
		a.panByWheel(ev, pane)
		return true
	}

	if ev.DY == 0 {
		return true
	}
	if !zoom && inspect && st.Settings.WheelMode == app.WheelNavigate {
		a.wheelPan = wheelPanAnimation{}
		step := 1
		if ev.DY < 0 {
			step = -1
		}
		if st.Compare.Active {
			st.SetCompareFocus(pane.slot)
			st.StepCompareFocused(step)
		} else {
			st.StepDualPage(step)
		}
		return true
	}
	return a.zoomViewportByWheel(ev, pane)
}

// MyGo already converts wheel distances to local DIPs. Limit a single
// notch to slightly less than a page so successive views overlap.
func (p wheelPane) panDelta(ev myui.InputEvent) (dx, dy float32) {
	dx, dy = -ev.DX, -ev.DY
	if ev.Precise {
		return dx, dy
	}
	safe := app.SafeRect(p.width, p.height, p.insets)
	if dx == 0 && !p.vp.FitWidthMode {
		ew, eh := p.vp.EffectiveSize(p.imgW, p.imgH)
		scale := p.vp.EffectiveScale(p.width, p.height, p.imgW, p.imgH, p.insets)
		if p.vp.FitHeightMode || (ew*scale > safe.W && eh*scale <= safe.H) {
			dx, dy = dy, 0
		}
	}
	return clamp32F(dx, -0.9*safe.W, 0.9*safe.W), clamp32F(dy, -0.9*safe.H, 0.9*safe.H)
}

type wheelPanAnimation struct {
	pane             wheelPane
	last             app.Viewport
	pathA, pathB     string
	layout           app.CompareLayout
	syncLock         bool
	started          time.Time
	fromX, fromY     float32
	targetX, targetY float32
}

// Compare slots can change without OnImageChanged. A replacement or any
// transform written by a zoom, drag or fit command supersedes wheel motion.
func (a *AppUI) wheelPanCurrent() bool {
	w := &a.wheelPan
	st := a.State
	if w.pane.vp == nil || *w.pane.vp != w.last || st.Mode != app.ModeInspect {
		return false
	}
	if st.Compare.Active {
		return w.pane.vp == &st.CompareSlotRef(w.pane.slot).Viewport &&
			w.pathA == st.Compare.SlotA.Path && w.pathB == st.Compare.SlotB.Path &&
			w.layout == st.Compare.Layout && w.syncLock == st.Compare.SyncLock
	}
	return w.pane.vp == &st.Viewport
}

func (a *AppUI) panByWheel(ev myui.InputEvent, pane wheelPane) {
	dx, dy := pane.panDelta(ev)
	now := a.eventNow(ev.Time)
	vp := pane.vp
	if ev.Precise {
		// Touchpads supply both motion and momentum. Follow each event immediately.
		a.wheelPan = wheelPanAnimation{}
		a.noteInteractiveGesture(now)
		vp.Pan(dx, dy, pane.width, pane.height, pane.imgW, pane.imgH, pane.insets)
		a.syncComparePartner(pane.slot, pane.width, pane.height, pane.insets)
		return
	}

	w := &a.wheelPan
	// Multiple notches may arrive between display frames. Start a reversal
	// at the visible position, discarding the remaining travel on that axis.
	if w.pane == pane && a.wheelPanCurrent() && a.advanceWheelPan(now, false) {
		if dx*(w.targetX-vp.OffsetX) > 0 {
			dx += w.targetX - vp.OffsetX
		}
		if dy*(w.targetY-vp.OffsetY) > 0 {
			dy += w.targetY - vp.OffsetY
		}
	}
	// Clamp the destination before queuing it so there is no overscroll debt at an edge.
	target := *vp
	target.Pan(dx, dy, pane.width, pane.height, pane.imgW, pane.imgH, pane.insets)
	if target.OffsetX == vp.OffsetX && target.OffsetY == vp.OffsetY {
		*w = wheelPanAnimation{}
		return
	}
	st := a.State
	*w = wheelPanAnimation{
		pane: pane, last: *vp, started: now,
		fromX: vp.OffsetX, fromY: vp.OffsetY,
		targetX: target.OffsetX, targetY: target.OffsetY,
	}
	if st.Compare.Active {
		w.pathA, w.pathB = st.Compare.SlotA.Path, st.Compare.SlotB.Path
		w.layout, w.syncLock = st.Compare.Layout, st.Compare.SyncLock
	}
}

func (a *AppUI) tickWheelPan(c *myui.Context, interrupted bool) {
	if a.wheelPan.pane.vp == nil {
		return
	}
	if interrupted || a.isContinuousDragActive() || a.compareUI.panning || a.compareUI.draggingSplit || !a.wheelPanCurrent() {
		a.wheelPan = wheelPanAnimation{}
		return
	}
	if a.advanceWheelPan(c.Now(), c.Preferences().ReduceMotion || c.Instant()) {
		c.AnimationFrame()
	}
}

func (a *AppUI) advanceWheelPan(now time.Time, instant bool) bool {
	w := &a.wheelPan
	p := w.pane
	elapsed := now.Sub(w.started)
	moving := !instant && elapsed < wheelPanDuration
	x, y := w.targetX, w.targetY
	if moving {
		t := myui.EaseOut(max(0, float32(elapsed)/float32(wheelPanDuration)))
		x = w.fromX + (x-w.fromX)*t
		y = w.fromY + (y-w.fromY)*t
	}
	a.noteInteractiveGesture(now)
	if x != p.vp.OffsetX || y != p.vp.OffsetY {
		p.vp.OffsetX, p.vp.OffsetY = x, y
		a.syncComparePartner(p.slot, p.width, p.height, p.insets)
	}
	w.last = *p.vp
	if !moving {
		*w = wheelPanAnimation{}
	}
	return moving
}
