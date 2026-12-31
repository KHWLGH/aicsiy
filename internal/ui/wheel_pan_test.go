package ui

import (
	"image/color"
	"math"
	"path/filepath"
	"testing"
	"time"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

func newWheelViewer(t *testing.T) (*AppUI, *myui.Tester) {
	t.Helper()
	dir := t.TempDir()
	first, second := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png")
	writeTestPNG(t, first, 400, 1200, color.RGBA{R: 200, A: 255})
	writeTestPNG(t, second, 200, 600, color.RGBA{G: 200, A: 255})
	st := app.NewState(&fakeHost{})
	st.Settings.ShowFilmstrip = false
	st.Settings.AutoHideChrome = false
	st.Settings.WheelMode = app.WheelPan
	a := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		a.thumbStore.Clear()
	})
	if !st.OpenPaths([]string{first, second}) {
		t.Fatal("open wheel test images")
	}
	waitReady(t, st)
	st.Viewport.SetScaleContinuous(-1, -1, 800, 600, 400, 1200, 4, false, st.ActiveInsets())
	return a, myui.NewTester(a.View, 800, 600)
}

func TestWheelPanReadingAndAxes(t *testing.T) {
	a, tt := newWheelViewer(t)
	st := a.State
	vp := &st.Viewport
	ins := st.ActiveInsets()
	st.Settings.WheelMode = app.WheelNavigate
	tt.SetPreferences(myui.Preferences{ReduceMotion: true})
	vp.FitWidth(800, 600, 400, 1200, ins)
	top := vp.OffsetY
	tt.Wheel(400, 300, 0, 99)
	if vp.OffsetY != top-99 || !vp.FitWidthMode || st.Playlist.Index() != 0 {
		t.Fatalf("one fit-width notch should pan 99 DIPs immediately, top=%v viewport=%+v", top, *vp)
	}

	// Tester.Wheel has no modifiers argument. Exercise the overlay path directly.
	shift := myui.InputEvent{Kind: myui.InputScroll, Mods: myui.Shift, DY: 99, Time: tt.Now()}
	a.handleStageScroll(shift, 800, 600, 400, 1200, ins, false)
	tt.Frame()
	if vp.OffsetY != top-99 || vp.OffsetX != 0 {
		t.Fatalf("Shift must consume the notch on a page with no horizontal overflow: %+v", *vp)
	}
	tt.Wheel(400, 300, 0, 4000)
	if distance := top - 99 - vp.OffsetY; distance <= 0 || distance >= app.SafeRect(800, 600, ins).H {
		t.Fatalf("large wheel delta skipped a page: distance=%v", distance)
	}
	vp.OffsetY = -top + 5
	tt.Wheel(400, 300, 0, 99)
	tt.Wheel(400, 300, 0, 99)
	if vp.OffsetY != -top || st.Playlist.Index() != 0 {
		t.Fatalf("notches at the bottom should stop without navigation: %+v", *vp)
	}

	vp.RotateCW()
	vp.FitHeight(800, 600, 400, 1200, ins)
	left := vp.OffsetX
	tt.Wheel(400, 300, 0, 99)
	if vp.OffsetX != left-99 || !vp.FitHeightMode || st.Playlist.Index() != 0 {
		t.Fatalf("fit-height should read from the left after rotation, left=%v viewport=%+v", left, *vp)
	}
	vp.SetActualSize(-1, -1, 800, 600, 400, 1200, ins)
	st.Settings.WheelMode = app.WheelPan
	before := vp.OffsetX
	tt.Wheel(400, 300, 0, 99)
	if vp.OffsetX != before-99 || vp.OffsetY != 0 {
		t.Fatalf("horizontal-only overflow should redirect a vertical notch: %+v", *vp)
	}
	vp.Fit()
	tt.Wheel(400, 300, 0, 99)
	if !vp.FitMode || st.Playlist.Index() != 0 {
		t.Fatal("pan mode should consume a wheel notch at fit")
	}
	vp.SetScaleContinuous(-1, -1, 800, 600, 400, 1200, 4, false, ins)
	for _, mode := range []app.WheelBehavior{app.WheelZoom, app.WheelNavigate, app.WheelPan} {
		st.Settings.WheelMode = mode
		tt.Wheel(400, 300, -99, 0)
		if vp.OffsetX != 99 || vp.OffsetY != 0 {
			t.Fatalf("mode %d horizontal wheel: %+v", mode, *vp)
		}
		a.handleStageScroll(shift, 800, 600, 400, 1200, ins, true)
		tt.Frame()
		if vp.OffsetX != 0 || vp.OffsetY != 0 || vp.Scale != 4 || st.Playlist.Index() != 0 {
			t.Fatalf("mode %d Shift+wheel: %+v", mode, *vp)
		}
	}
}

func TestWheelPanAnimationAndReversal(t *testing.T) {
	a, tt := newWheelViewer(t)
	vp := &a.State.Viewport
	tt.Wheel(400, 300, 0, 99)
	tt.Advance(50 * time.Millisecond)
	if vp.OffsetY >= 0 || vp.OffsetY <= -99 || !a.interactiveFastResample {
		t.Fatalf("expected an intermediate frame with fast resampling: %+v", *vp)
	}
	tt.Wheel(400, 300, 0, 99)
	tt.Advance(160 * time.Millisecond)
	if vp.OffsetY != -198 || vp.OffsetX != 0 {
		t.Fatalf("two notches should accumulate to 198 DIPs: %+v", *vp)
	}
	tt.Wheel(400, 300, 0, 99)
	tt.Wheel(400, 300, 0, 99)
	tt.Advance(20 * time.Millisecond)
	tt.Wheel(400, 300, 0, -99)
	reversed := vp.OffsetY
	tt.Advance(20 * time.Millisecond)
	if vp.OffsetY <= reversed {
		t.Fatal("reversal should discard queued downward motion immediately")
	}
	tt.Advance(220 * time.Millisecond)
	if vp.OffsetY != reversed+99 || a.interactiveFastResample {
		t.Fatalf("reversal should settle at one notch and restore quality, start=%v viewport=%+v", reversed, *vp)
	}

	// Simulate the next input arriving after the deadline but before a final frame.
	vp.OffsetY = 0
	tt.Wheel(400, 300, 0, 99)
	a.wheelPan.started = tt.Now().Add(-time.Second)
	tt.Wheel(400, 300, 0, -99)
	tt.Advance(160 * time.Millisecond)
	if vp.OffsetY != 0 {
		t.Fatalf("expired animation leaked a cleared target into the next notch: y=%v", vp.OffsetY)
	}
}

func TestWheelPanInterruptedByDragZoomAndNavigation(t *testing.T) {
	a, tt := newWheelViewer(t)
	st := a.State
	vp := &st.Viewport
	tt.Wheel(400, 300, 0, 99)
	tt.Advance(35 * time.Millisecond)
	tt.Press(400, 300)
	tt.Move(400, 320)
	tt.Release(400, 320)
	afterDrag := *vp
	tt.Advance(180 * time.Millisecond)
	if *vp != afterDrag {
		t.Fatalf("wheel continued after drag: %+v -> %+v", afterDrag, *vp)
	}
	tt.Wheel(400, 300, 0, 99)
	tt.Pinch(400, 300, 1.25)
	afterZoom := *vp
	tt.Advance(180 * time.Millisecond)
	if *vp != afterZoom || vp.Scale == afterDrag.Scale {
		t.Fatalf("pinch failed to take over: %+v -> %+v", afterZoom, *vp)
	}
	st.Settings.LockZoom = true
	tt.Wheel(400, 300, 0, 99)
	st.NextImage()
	waitReady(t, st)
	tt.Frame()
	tt.Advance(180 * time.Millisecond)
	if st.Playlist.Index() != 1 || vp.OffsetY != afterZoom.OffsetY {
		t.Fatalf("old motion leaked across locked image change: %+v -> %+v", afterZoom, *vp)
	}
}

func TestWheelPanTouchpadAndToolPriority(t *testing.T) {
	a, tt := newWheelViewer(t)
	st := a.State
	vp := &st.Viewport
	send := func(ev myui.InputEvent, canvas bool) {
		ev.Kind, ev.Time = myui.InputScroll, tt.Now()
		a.handleStageScroll(ev, 800, 600, 400, 1200, st.ActiveInsets(), canvas)
	}
	for _, mode := range []app.Mode{app.ModeQuickEdit, app.ModeAnnotate} {
		st.Mode = mode
		for _, mods := range []myui.Modifiers{0, myui.Shift} {
			scale := vp.Scale
			send(myui.InputEvent{Mods: mods, DY: 99}, true)
			if vp.Scale >= scale {
				t.Fatalf("wheel in mode %d with mods %d should zoom", mode, mods)
			}
		}
	}
	st.Mode = app.ModeQuickEdit
	a.editExtra().spotHealActive = true
	radius, before := a.spotHealRadius(), *vp
	send(myui.InputEvent{Mods: myui.Shift, DY: 99}, false)
	if a.spotHealRadius() <= radius || *vp != before {
		t.Fatal("spot heal should handle the wheel before viewport gestures")
	}
	st.Mode = app.ModeInspect
	send(myui.InputEvent{Mods: myui.Ctrl | myui.Shift, DY: -99}, true)
	if vp.Scale <= before.Scale {
		t.Fatal("Ctrl zoom should take precedence over Shift and pan mode")
	}
	before = *vp
	send(myui.InputEvent{Mods: myui.Alt, DY: -99}, true)
	if math.Abs(float64(vp.Scale/before.Scale)-1.015) > 1e-5 {
		t.Fatal("Alt should retain fine zoom")
	}
	vp.OffsetX, vp.OffsetY = 0, 0
	send(myui.InputEvent{Precise: true, DX: 12, DY: -20}, true)
	tt.Advance(stickyPreciseWindow + time.Millisecond)
	send(myui.InputEvent{Momentum: true, DX: 3, DY: -4}, false)
	if vp.OffsetX != -15 || vp.OffsetY != 24 || a.wheelPan.pane.vp != nil {
		t.Fatalf("touchpad motion should be immediate on both axes: %+v", *vp)
	}
	vp.Fit()
	send(myui.InputEvent{Precise: true, DX: 90}, false)
	if st.Playlist.Index() != 0 {
		t.Fatal("overlay should consume a horizontal swipe at fit")
	}
	send(myui.InputEvent{Precise: true, DX: 90}, true)
	if st.Playlist.Index() != 1 {
		t.Fatal("canvas should allow a horizontal swipe at fit")
	}
}

func TestWheelPanCompareSync(t *testing.T) {
	a, tt := newWheelViewer(t)
	st := a.State
	main := st.Viewport
	if !st.EnterCompare() {
		t.Fatal("enter compare")
	}
	waitCompareReady(t, st, app.CompareSlotA)
	waitCompareReady(t, st, app.CompareSlotB)
	left, right := &st.Compare.SlotA.Viewport, &st.Compare.SlotB.Viewport
	right.FitMode, right.Scale = false, 5
	tt.Frame()
	tt.Wheel(600, 300, 99, 0)
	tt.Advance(50 * time.Millisecond)
	if right.OffsetX >= 0 || right.OffsetX <= -99 || math.Abs(float64(left.OffsetX-right.OffsetX)) > 0.01 {
		t.Fatalf("sync must follow the hovered pane each frame: A=%+v B=%+v", *left, *right)
	}
	tt.Advance(120 * time.Millisecond)
	if right.OffsetX != -99 || math.Abs(float64(left.OffsetX+99)) > 0.01 || st.Viewport != main {
		t.Fatalf("sync lost the final position: A=%+v B=%+v", *left, *right)
	}
	st.Compare.SyncLock = false
	tt.Wheel(200, 300, 0, 99)
	tt.Advance(160 * time.Millisecond)
	if left.OffsetY != -99 || right.OffsetY != 0 || st.Viewport != main {
		t.Fatalf("unlocked wheel should pan only the hovered pane: A=%+v B=%+v", *left, *right)
	}
	st.Compare.SyncLock = true
	// Exercise immediate sync in the other layouts with a small software heatmap.
	tt.SetPreferences(myui.Preferences{ReduceMotion: true})
	tt.SetSize(360, 280)
	for _, layout := range []app.CompareLayout{app.CompareTopBottom, app.CompareSplit, app.CompareDiffHeatmap} {
		st.SetCompareLayout(layout)
		*left = app.Viewport{Scale: 0.25, DeviceScale: 1}
		tt.Frame()
		tt.Wheel(200, 110, 0, 33)
		if left.OffsetY != -33 || math.Abs(float64(right.OffsetY-left.OffsetY)) > 0.01 {
			t.Fatalf("layout %d lost sync: A=%+v B=%+v", layout, *left, *right)
		}
	}
}

func TestWheelZoomCanvasAndCompare(t *testing.T) {
	a, tt := newWheelViewer(t)
	st := a.State
	st.Settings.WheelMode = app.WheelZoom
	start := st.Viewport
	tt.Wheel(250, 180, 0, -99)
	want := st.Viewport
	if !st.EnterCompare() {
		t.Fatal("enter compare")
	}
	asset := waitCompareReady(t, st, app.CompareSlotA)
	waitCompareReady(t, st, app.CompareSlotB)
	st.SetCompareLayout(app.CompareSplit)
	left := &st.Compare.SlotA.Viewport
	*left = start
	tt.Frame()
	tt.Wheel(250, 180, 0, -99)
	if *left != want || want.Scale <= start.Scale || st.Viewport != want {
		t.Fatalf("wheel zoom should use the same pointer anchor: canvas=%+v compare=%+v", want, *left)
	}
	for _, ev := range []myui.InputEvent{
		{Mods: myui.Alt, DY: 99},
		{Mods: myui.Ctrl, Precise: true, DY: -3},
		{Mods: myui.Alt, Precise: true, DY: -6},
	} {
		ev.Kind, ev.Time = myui.InputScroll, tt.Now()
		ev.X, ev.Y = 310, 250
		before := *left
		a.handleCanvasWheelZoom(ev, 800, 600, 400, 1200, st.ActiveInsets())
		a.handleComparePaneInput(ev, app.CompareSlotA, 800, 600, asset, st.ActiveInsets())
		if *left != st.Viewport || left.Scale == before.Scale || math.Abs(float64(st.Compare.SlotB.Viewport.Scale-2*left.Scale)) > 1e-5 {
			t.Fatalf("zoom or sync mismatch for %+v: canvas=%+v compare=%+v", ev, st.Viewport, st.Compare)
		}
	}
}
