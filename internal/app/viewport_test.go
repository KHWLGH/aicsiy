package app

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"aicsiy/internal/decoder"
)

func TestSafeStageFitZeroOcclusion(t *testing.T) {
	vp := NewViewport()
	insets := DefaultInspectInsets()
	stageW, stageH := float32(1000), float32(700)
	imgW, imgH := float32(3840), float32(2160)

	r := vp.DisplayRect(stageW, stageH, imgW, imgH, insets)
	safe := SafeRect(stageW, stageH, insets)

	// Image must stay strictly inside SafeRect (0% occlusion)
	if r.X < safe.X-0.01 || r.Y < safe.Y-0.01 {
		t.Fatalf("DisplayRect top-left (%v,%v) intrudes past SafeRect (%v,%v)", r.X, r.Y, safe.X, safe.Y)
	}
	if r.X+r.W > safe.X+safe.W+0.01 || r.Y+r.H > safe.Y+safe.H+0.01 {
		t.Fatalf("DisplayRect bottom-right (%v,%v) intrudes past SafeRect (%v,%v)", r.X+r.W, r.Y+r.H, safe.X+safe.W, safe.Y+safe.H)
	}
	if vp.IsRoaming(stageW, stageH, imgW, imgH, insets) {
		t.Fatalf("Fit mode must not report roaming")
	}
}

func TestFigmaCursorAnchoredZoomAndRoaming(t *testing.T) {
	vp := NewViewport()
	insets := DefaultInspectInsets()
	stageW, stageH := float32(1200), float32(800)
	imgW, imgH := float32(2000), float32(1000)

	// Pick an off-center cursor point over the image
	before := vp.DisplayRect(stageW, stageH, imgW, imgH, insets)
	cursorX := before.X + before.W*0.75
	cursorY := before.Y + before.H*0.25

	// Normalized image coordinate under cursor before zoom
	uBefore := (cursorX - before.X) / before.W
	vBefore := (cursorY - before.Y) / before.H

	// Zoom in 2x (well above FitScale -> triggers Decision 1A Roaming)
	vp.ZoomAt(cursorX, cursorY, stageW, stageH, imgW, imgH, 2.0, insets)
	if !vp.IsRoaming(stageW, stageH, imgW, imgH, insets) {
		t.Fatalf("Zooming 2x past FitScale must activate Roaming (Decision 1A)")
	}

	after := vp.DisplayRect(stageW, stageH, imgW, imgH, insets)
	uAfter := (cursorX - after.X) / after.W
	vAfter := (cursorY - after.Y) / after.H

	if math.Abs(float64(uAfter-uBefore)) > 0.002 || math.Abs(float64(vAfter-vBefore)) > 0.002 {
		t.Fatalf("Cursor anchor drifted: before=(%.4f,%.4f), after=(%.4f,%.4f)", uBefore, vBefore, uAfter, vAfter)
	}
}

func TestRotate90SwapsDimensions(t *testing.T) {
	vp := NewViewport()
	insets := DefaultInspectInsets()
	r0 := vp.DisplayRect(1000, 700, 1600, 900, insets)
	vp.RotateCW()
	r90 := vp.DisplayRect(1000, 700, 1600, 900, insets)

	if !(r0.W > r0.H) {
		t.Fatalf("Expected landscape before rotation, got %vx%v", r0.W, r0.H)
	}
	if !(r90.H > r90.W) {
		t.Fatalf("Expected portrait after 90° CW rotation, got %vx%v", r90.W, r90.H)
	}
}

func TestViewportZoomBelowAndAboveFitNeverDriftsFromSafeCenter(t *testing.T) {
	vp := NewViewport()
	insets := QuickEditInsets()
	stageW, stageH := float32(992), float32(820)
	imgW, imgH := float32(2000), float32(1428)
	safe := SafeRect(stageW, stageH, insets)
	fit := vp.FitScale(stageW, stageH, imgW, imgH, insets)

	for _, factor := range []float32{0.5, 0.95, 1.0} {
		vp.FitMode = false
		vp.Scale = fit * factor
		vp.OffsetX = 30
		vp.OffsetY = 40
		vp.ClampPan(stageW, stageH, imgW, imgH, insets)

		r := vp.DisplayRect(stageW, stageH, imgW, imgH, insets)
		if r.X < safe.X-0.01 || r.Y < safe.Y-0.01 || r.X+r.W > safe.X+safe.W+0.01 || r.Y+r.H > safe.Y+safe.H+0.01 {
			t.Fatalf("scale=%.2f*fit drifted outside SafeRect: disp=%+v safe=%+v (off=%.1f,%.1f)", factor, r, safe, vp.OffsetX, vp.OffsetY)
		}
	}
}

func TestZoomFromSmallToFitSnapsAndRecognizesFit(t *testing.T) {
	vp := NewViewport()
	insets := DefaultInspectInsets()
	stageW, stageH := float32(1200), float32(800)
	imgW, imgH := float32(2400), float32(1600)
	cx, cy := AnchorCenter(stageW, stageH, insets)
	fit := vp.FitScale(stageW, stageH, imgW, imgH, insets)

	// Start zoomed well below Fit (e.g. 55% of FitScale)
	vp.FitMode = false
	vp.Scale = fit * 0.55
	if vp.IsAtFit(stageW, stageH, imgW, imgH, insets) {
		t.Fatalf("expected IsAtFit=false at 0.55*fit")
	}

	// Step UP repeatedly with standard mouse wheel factor (1.18) -> must snap cleanly into FitMode!
	snapped := false
	for i := 0; i < 6; i++ {
		vp.ZoomAt(cx, cy, stageW, stageH, imgW, imgH, 1.18, insets)
		if vp.FitMode && vp.IsAtFit(stageW, stageH, imgW, imgH, insets) {
			snapped = true
			break
		}
	}
	if !snapped {
		t.Fatalf("expected zooming up from < Fit across FitScale to snap cleanly into FitMode (scale=%.4f fit=%.4f)", vp.Scale, fit)
	}

	// One more zoom-in step from Fit must smoothly enter zoomed roaming (> Fit)
	vp.ZoomAt(cx, cy, stageW, stageH, imgW, imgH, 1.18, insets)
	if vp.FitMode || vp.IsAtFit(stageW, stageH, imgW, imgH, insets) || !vp.IsRoaming(stageW, stageH, imgW, imgH, insets) {
		t.Fatalf("expected zooming in past Fit to exit FitMode and start roaming (fitMode=%v scale=%.4f fit=%.4f)", vp.FitMode, vp.Scale, fit)
	}

	// Manually setting Scale == fit with FitMode=false must still be recognized by IsAtFit & ToggleFitOrActual
	vp.FitMode = false
	vp.Scale = fit
	vp.OffsetX = 0
	vp.OffsetY = 0
	if !vp.IsAtFit(stageW, stageH, imgW, imgH, insets) {
		t.Fatalf("expected IsAtFit=true when Scale matches FitScale and centered")
	}
	vp.ToggleFitOrActual(cx, cy, stageW, stageH, imgW, imgH, insets)
	if vp.FitMode || math.Abs(float64(vp.Scale-1.0)) > 0.01 {
		t.Fatalf("expected ToggleFitOrActual from Fit percentage to switch to 1:1, got fitMode=%v scale=%.3f", vp.FitMode, vp.Scale)
	}
}

func TestContinuousZoomAndOnePercentStepping(t *testing.T) {
	vp := NewViewport()
	insets := DefaultInspectInsets()
	stageW, stageH := float32(1200), float32(800)
	imgW, imgH := float32(2000), float32(1428)
	fit := vp.FitScale(stageW, stageH, imgW, imgH, insets)
	fitPct := vp.Percent(stageW, stageH, imgW, imgH, insets)

	// Without gentleFitSnap, setting Scale to Fit + 1% must NOT snap back into FitMode
	target := float32(fitPct+1) / 100.0
	vp.SetScaleContinuous(-1, -1, stageW, stageH, imgW, imgH, target, false, insets)
	if vp.FitMode {
		t.Fatalf("expected gentleFitSnap=false to allow exact %d%% right next to Fit (%d%%, fit=%.4f)", fitPct+1, fitPct, fit)
	}
	if got := vp.Percent(stageW, stageH, imgW, imgH, insets); got != fitPct+1 {
		t.Fatalf("expected exact %d%%, got %d%%", fitPct+1, got)
	}

	// StepPercent +1 and -1 move by exact 1% increments
	vp.StepPercent(stageW, stageH, imgW, imgH, +1, insets)
	if got := vp.Percent(stageW, stageH, imgW, imgH, insets); got != fitPct+2 {
		t.Fatalf("expected StepPercent(+1) -> %d%%, got %d%%", fitPct+2, got)
	}
	vp.StepPercent(stageW, stageH, imgW, imgH, -1, insets)
	if got := vp.Percent(stageW, stageH, imgW, imgH, insets); got != fitPct+1 {
		t.Fatalf("expected StepPercent(-1) -> %d%%, got %d%%", fitPct+1, got)
	}
}

func TestZeroDriftCursorZoomAcrossPortraitLandscapeAndEdges(t *testing.T) {
	insetsList := []SafeInsets{
		DefaultInspectInsets(),
		QuickEditInsets(),
		{Top: 64, Bottom: 132, Left: 28, Right: 28}, // Filmstrip asymmetric insets
	}
	sizes := [][2]float32{
		{600, 1200},  // Portrait (dispW < stageW on early zoom steps!)
		{2400, 1000}, // Wide landscape (dispH < stageH on early zoom steps!)
		{1000, 1000}, // Square
	}
	pivots := [][2]float32{
		{0.05, 0.05},
		{0.95, 0.05},
		{0.05, 0.95},
		{0.95, 0.95},
		{0.25, 0.80},
	}

	stageW, stageH := float32(1280), float32(820)
	for _, ins := range insetsList {
		for _, sz := range sizes {
			for _, pv := range pivots {
				vp := NewViewport()
				before := vp.DisplayRect(stageW, stageH, sz[0], sz[1], ins)
				cursorX := before.X + before.W*pv[0]
				cursorY := before.Y + before.H*pv[1]

				// Step through 4 consecutive 1.14x wheel notches (including the very first notch past Fit!)
				for step := 0; step < 4; step++ {
					vp.ZoomAt(cursorX, cursorY, stageW, stageH, sz[0], sz[1], 1.14, ins)
					after := vp.DisplayRect(stageW, stageH, sz[0], sz[1], ins)
					uAfter := (cursorX - after.X) / after.W
					vAfter := (cursorY - after.Y) / after.H
					if math.Abs(float64(uAfter-pv[0])) > 0.0005 || math.Abs(float64(vAfter-pv[1])) > 0.0005 {
						t.Fatalf("cursor pivot drifted on img=%vx%v pivot=%v step=%d: want=(%.4f,%.4f) got=(%.4f,%.4f)",
							sz[0], sz[1], pv, step+1, pv[0], pv[1], uAfter, vAfter)
					}
				}
			}
		}
	}
}

func TestViewportSentinelsActualSizeAndSmallImageZoom(t *testing.T) {
	ins := SafeInsets{}
	stageW, stageH := float32(1000), float32(800)

	// 1. ToggleFitOrActual with (-1, -1) sentinel zooms to 1:1 cleanly centered without NaN or off-canvas drift
	vp := NewViewport()
	vp.ToggleFitOrActual(-1, -1, stageW, stageH, 3000, 2000, ins)
	if vp.FitMode || math.IsNaN(float64(vp.OffsetX)) || math.IsNaN(float64(vp.OffsetY)) {
		t.Fatalf("ToggleFitOrActual(-1,-1) produced invalid state: %+v", vp)
	}
	r := vp.DisplayRect(stageW, stageH, 3000, 2000, ins)
	if math.Abs(float64((r.X+r.W*0.5)-stageW*0.5)) > 1 || math.Abs(float64((r.Y+r.H*0.5)-stageH*0.5)) > 1 {
		t.Fatalf("ToggleFitOrActual(-1,-1) did not center image: rect=%+v", r)
	}

	// 2. SetActualSize anchors under explicit cursor point
	vp = NewViewport()
	before := vp.DisplayRect(stageW, stageH, 3000, 2000, ins)
	cx, cy := before.X+before.W*0.25, before.Y+before.H*0.75
	vp.SetActualSize(cx, cy, stageW, stageH, 3000, 2000, ins)
	after := vp.DisplayRect(stageW, stageH, 3000, 2000, ins)
	u := (cx - after.X) / after.W
	v := (cy - after.Y) / after.H
	if math.Abs(float64(u-0.25)) > 0.002 || math.Abs(float64(v-0.75)) > 0.002 {
		t.Fatalf("SetActualSize did not preserve cursor anchor: got (%.4f, %.4f)", u, v)
	}

	// 3. Small 16x16 image whose Fit scale exceeds MaxZoomScale zooms monotonically in the requested direction
	vp = NewViewport()
	fit := vp.FitScale(stageW, stageH, 16, 16, ins)
	vp.ZoomAt(stageW*0.5, stageH*0.5, stageW, stageH, 16, 16, 0.85, ins)
	sOut := vp.EffectiveScale(stageW, stageH, 16, 16, ins)
	if sOut >= fit || sOut < fit*0.5 {
		t.Fatalf("small image zoom out jumped unexpectedly: fit=%v got=%v", fit, sOut)
	}
	vp.ZoomAt(stageW*0.5, stageH*0.5, stageW, stageH, 16, 16, 1.3, ins)
	sIn := vp.EffectiveScale(stageW, stageH, 16, 16, ins)
	if sIn <= sOut {
		t.Fatalf("small image zoom in did not increase from %v: got %v", sOut, sIn)
	}
}

func TestHiDPIPhysicalPixelActualSizeAndMonitorSync(t *testing.T) {
	ins := DefaultInspectInsets()
	// 1280x820 DIP window on a 200% HiDPI monitor (2560x1640 physical pixels)
	// Safe stage: (1280-56)=1224 x (820-140)=680 DIPs -> 2448 x 1360 physical pixels
	stageW, stageH := float32(940), float32(731) // Safe: 884 x 591 DIPs (1768 x 1182 physical px)
	imgW, imgH := float32(2048), float32(1371)

	vp := NewViewport()
	if !vp.SyncDeviceScale(2.0) {
		t.Fatalf("expected SyncDeviceScale(2.0) to report change from initial 1.0")
	}

	// 1. Fit percentage must reflect physical screen pixel ratio (~88%), NOT half-size DIP ratio (44%)!
	gotFitPct := vp.Percent(stageW, stageH, imgW, imgH, ins)
	if gotFitPct != 88 {
		t.Fatalf("expected HiDPI Fit percentage 88%% on 200%% scale, got %d%%", gotFitPct)
	}

	// 2. ToggleFitOrActual / SetActualSize must map 1 image pixel -> 1 physical screen pixel (Scale=0.5 DIPs/px)
	vp.ToggleFitOrActual(-1, -1, stageW, stageH, imgW, imgH, ins)
	if vp.FitMode || math.Abs(float64(vp.Scale-0.5)) > 1e-4 {
		t.Fatalf("expected 1:1 on 200%% HiDPI to set Scale=0.5 DIPs/px, got fit=%v scale=%.4f", vp.FitMode, vp.Scale)
	}
	if got := vp.Percent(stageW, stageH, imgW, imgH, ins); got != 100 {
		t.Fatalf("expected 1:1 physical zoom to report 100%%, got %d%%", got)
	}
	r := vp.DisplayRect(stageW, stageH, imgW, imgH, ins)
	if math.Abs(float64(r.W*vp.DeviceRatio()-imgW)) > 0.01 || math.Abs(float64(r.H*vp.DeviceRatio()-imgH)) > 0.01 {
		t.Fatalf("expected physical size %.0fx%.0f at 1:1, got %.2fx%.2f", imgW, imgH, r.W*vp.DeviceRatio(), r.H*vp.DeviceRatio())
	}

	// 3. StepPercent(+1) steps physical percentage to 101%, and moving to a 100% monitor preserves 101%
	vp.StepPercent(stageW, stageH, imgW, imgH, +1, ins)
	if got := vp.Percent(stageW, stageH, imgW, imgH, ins); got != 101 {
		t.Fatalf("expected StepPercent(+1) on HiDPI to reach 101%%, got %d%%", got)
	}
	vp.Pan(40, -25, stageW, stageH, imgW, imgH, ins)
	offPhysX := vp.OffsetX * vp.DeviceRatio()
	if !vp.SyncDeviceScale(1.0) {
		t.Fatalf("expected SyncDeviceScale(1.0) to report monitor DPI change")
	}
	if got := vp.Percent(stageW, stageH, imgW, imgH, ins); got != 101 {
		t.Fatalf("expected monitor DPI switch 2.0->1.0 to preserve 101%% zoom, got %d%%", got)
	}
	if math.Abs(float64(vp.OffsetX-offPhysX)) > 0.01 {
		t.Fatalf("expected monitor DPI switch to preserve physical pixel pan offset %.2f, got %.2f", offPhysX, vp.OffsetX)
	}
}

func TestFitWidthNoUpscaleFitAndPanBounds(t *testing.T) {
	ins := DefaultInspectInsets()
	stageW, stageH := float32(1280), float32(820)
	safe := SafeRect(stageW, stageH, ins)

	// 1. FitWidth on a 1080x15000 long screenshot fills safe width and aligns top edge to safe.Y!
	vp := NewViewport()
	vp.FitWidth(stageW, stageH, 1080, 15000, ins)
	if !vp.FitWidthMode || vp.FitMode {
		t.Fatalf("expected FitWidthMode=true, FitMode=false")
	}
	r := vp.DisplayRect(stageW, stageH, 1080, 15000, ins)
	if math.Abs(float64(r.W-safe.W)) > 0.5 {
		t.Fatalf("FitWidth width=%.1f want safe.W=%.1f", r.W, safe.W)
	}
	if math.Abs(float64(r.Y-safe.Y)) > 0.5 {
		t.Fatalf("FitWidth top=%.1f want safe.Y=%.1f (long image must start at top)", r.Y, safe.Y)
	}
	// Horizontal pan must stay locked at 0 (no blank void), while vertical pan scrolls smoothly!
	vp.Pan(200, -400, stageW, stageH, 1080, 15000, ins)
	if vp.OffsetX != 0 {
		t.Fatalf("expected horizontal pan locked to 0 when dispW==safe.W, got OffsetX=%.2f", vp.OffsetX)
	}
	rScrolled := vp.DisplayRect(stageW, stageH, 1080, 15000, ins)
	if rScrolled.Y >= r.Y-100 {
		t.Fatalf("expected vertical scroll to move image upward: before=%.1f after=%.1f", r.Y, rScrolled.Y)
	}

	// 2. NoUpscaleFit prevents 16x16 icon from blowing up past 100% physical pixels!
	vpIcon := NewViewport()
	vpIcon.NoUpscaleFit = true
	vpIcon.SyncDeviceScale(2.0) // 200% HiDPI -> 1:1 physical = 0.5 DIP/px
	if pct := vpIcon.Percent(stageW, stageH, 16, 16, ins); pct != 100 {
		t.Fatalf("expected NoUpscaleFit on 16x16 icon to cap at 100%% physical pixels, got %d%%", pct)
	}
}

func TestViewportD4FlipRotate90AllStates(t *testing.T) {
	// Rendering applies Rotation90 CW first, then FlipH / FlipV: T = F o R.
	// Screen coordinates: x right, y down, so 90 deg CW maps (x, y) -> (-y, x) and CCW maps (x, y) -> (y, -x).
	applyState := func(rot int, fh, fv bool, x, y float64) (float64, float64) {
		var rx, ry float64
		switch ((rot % 360) + 360) % 360 {
		case 0:
			rx, ry = x, y
		case 90:
			rx, ry = -y, x
		case 180:
			rx, ry = -x, -y
		case 270:
			rx, ry = y, -x
		}
		if fh {
			rx = -rx
		}
		if fv {
			ry = -ry
		}
		return rx, ry
	}

	probes := [][2]float64{{1, 2}, {-3, 5}, {0.3, -0.7}}
	rots := []int{0, 90, 180, 270}
	bools := []bool{false, true}

	for _, rot := range rots {
		for _, fh := range bools {
			for _, fv := range bools {
				// 1. RotateCW must equal screen CW rotation applied to current display state.
				vpCW := NewViewport()
				vpCW.Rotation90, vpCW.FlipH, vpCW.FlipV = rot, fh, fv
				vpCW.RotateCW()
				for _, p := range probes {
					bx, by := applyState(rot, fh, fv, p[0], p[1])
					wantX, wantY := -by, bx // 90 deg CW on screen
					gotX, gotY := applyState(vpCW.Rotation90, vpCW.FlipH, vpCW.FlipV, p[0], p[1])
					if math.Abs(gotX-wantX) > 1e-9 || math.Abs(gotY-wantY) > 1e-9 {
						t.Fatalf("RotateCW from (rot=%d,fh=%v,fv=%v) -> (rot=%d,fh=%v,fv=%v): pt %v got (%v,%v) want (%v,%v)",
							rot, fh, fv, vpCW.Rotation90, vpCW.FlipH, vpCW.FlipV, p, gotX, gotY, wantX, wantY)
					}
				}

				// 2. RotateCCW must equal screen CCW rotation applied to current display state.
				vpCCW := NewViewport()
				vpCCW.Rotation90, vpCCW.FlipH, vpCCW.FlipV = rot, fh, fv
				vpCCW.RotateCCW()
				for _, p := range probes {
					bx, by := applyState(rot, fh, fv, p[0], p[1])
					wantX, wantY := by, -bx // 90 deg CCW on screen
					gotX, gotY := applyState(vpCCW.Rotation90, vpCCW.FlipH, vpCCW.FlipV, p[0], p[1])
					if math.Abs(gotX-wantX) > 1e-9 || math.Abs(gotY-wantY) > 1e-9 {
						t.Fatalf("RotateCCW from (rot=%d,fh=%v,fv=%v) -> (rot=%d,fh=%v,fv=%v): pt %v got (%v,%v) want (%v,%v)",
							rot, fh, fv, vpCCW.Rotation90, vpCCW.FlipH, vpCCW.FlipV, p, gotX, gotY, wantX, wantY)
					}
				}

				// 3. RotateCW followed by RotateCCW is an exact state identity.
				vpCW.RotateCCW()
				if vpCW.Rotation90 != rot || vpCW.FlipH != fh || vpCW.FlipV != fv {
					t.Fatalf("RotateCW+RotateCCW not identity from (%d,%v,%v): got (%d,%v,%v)",
						rot, fh, fv, vpCW.Rotation90, vpCW.FlipH, vpCW.FlipV)
				}

				// 4. ToggleFlipH and ToggleFlipV match screen horizontal/vertical mirror.
				vpFH := NewViewport()
				vpFH.Rotation90, vpFH.FlipH, vpFH.FlipV = rot, fh, fv
				vpFH.ToggleFlipH()
				vpFV := NewViewport()
				vpFV.Rotation90, vpFV.FlipH, vpFV.FlipV = rot, fh, fv
				vpFV.ToggleFlipV()
				for _, p := range probes {
					bx, by := applyState(rot, fh, fv, p[0], p[1])
					gx, gy := applyState(vpFH.Rotation90, vpFH.FlipH, vpFH.FlipV, p[0], p[1])
					if math.Abs(gx-(-bx)) > 1e-9 || math.Abs(gy-by) > 1e-9 {
						t.Fatalf("ToggleFlipH mismatch from (%d,%v,%v)", rot, fh, fv)
					}
					gx, gy = applyState(vpFV.Rotation90, vpFV.FlipH, vpFV.FlipV, p[0], p[1])
					if math.Abs(gx-bx) > 1e-9 || math.Abs(gy-(-by)) > 1e-9 {
						t.Fatalf("ToggleFlipV mismatch from (%d,%v,%v)", rot, fh, fv)
					}
				}
			}
		}
	}
}

func TestInspectAndFilmstripActiveInsets(t *testing.T) {
	wantDef := SafeInsets{Top: 52, Bottom: 52, Left: 20, Right: 20}
	if got := DefaultInspectInsets(); got != wantDef {
		t.Fatalf("DefaultInspectInsets() = %+v, want %+v", got, wantDef)
	}

	dir := t.TempDir()
	p1 := filepath.Join(dir, "01.png")
	p2 := filepath.Join(dir, "02.png")
	if err := os.WriteFile(p1, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p2, []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}

	st := NewState(nil)
	defer st.Cache.Clear()
	st.StageW, st.StageH = 1280, 820
	if !st.OpenPaths([]string{p1, p2}) {
		t.Fatal("OpenPaths failed")
	}

	// Default ShowFilmstrip=false -> Bottom=52 even with multiple images.
	if got := st.ActiveInsets(); got != wantDef {
		t.Fatalf("ActiveInsets() with filmstrip off = %+v, want %+v", got, wantDef)
	}

	// Animated / multi-page controls sit inline in the docked bottom bar (never +40 vertically stacked).
	frame := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	st.Cache.ReplaceAsset(st.Playlist.Current(), &decoder.Asset{
		Width:       8,
		Height:      8,
		PageCount:   3,
		AnimDecoder: decoder.NewFrameSequenceDecoder([]image.Image{frame, frame}, []float64{0.05, 0.05}),
	})
	if got := st.ActiveInsets(); got.Bottom != 52 {
		t.Fatalf("ActiveInsets() with anim+multipage and filmstrip off = %+v, want Bottom=52", got)
	}

	// ShowFilmstrip=true with >1 images -> Bottom=108 (40px bottom strip + 6px gap + 50px floating filmstrip + 12px breathing).
	st.Settings.ShowFilmstrip = true
	if got := st.ActiveInsets(); got.Bottom != 108 {
		t.Fatalf("ActiveInsets() with filmstrip on = %+v, want Bottom=108", got)
	}

	// Quick Edit Adjust & Annotate share the 52px edit bottom bar -> Bottom=64 (12px breathing symmetric with Top=52).
	st.EnterQuickEdit(false)
	if got := st.ActiveInsets(); got.Bottom != 64 {
		t.Fatalf("ActiveInsets() in Quick Edit Adjust = %+v, want Bottom=64", got)
	}
	st.EnterAnnotate()
	if got := st.ActiveInsets(); got.Bottom != 64 {
		t.Fatalf("ActiveInsets() in Annotate = %+v, want Bottom=64", got)
	}
}

func TestFitHeightPanoramaAndLockZoomFitWidthAlignment(t *testing.T) {
	ins := DefaultInspectInsets()
	stageW, stageH := float32(1280), float32(820)
	safe := SafeRect(stageW, stageH, ins)

	// 1. FitHeight on an ultra-wide 4000x500 panorama fills safe height and aligns left edge to safe.X.
	vp := NewViewport()
	vp.FitHeight(stageW, stageH, 4000, 500, ins)
	if !vp.FitHeightMode || vp.FitMode || vp.FitWidthMode {
		t.Fatalf("expected FitHeightMode=true only, got fit=%v fitW=%v fitH=%v", vp.FitMode, vp.FitWidthMode, vp.FitHeightMode)
	}
	r := vp.DisplayRect(stageW, stageH, 4000, 500, ins)
	if math.Abs(float64(r.H-safe.H)) > 0.5 {
		t.Fatalf("FitHeight height=%.1f want safe.H=%.1f", r.H, safe.H)
	}
	if math.Abs(float64(r.X-safe.X)) > 0.5 {
		t.Fatalf("FitHeight left=%.1f want safe.X=%.1f (panorama must start at left edge)", r.X, safe.X)
	}
	// Vertical pan stays locked at 0 while horizontal pan moves smoothly!
	vp.Pan(-300, 200, stageW, stageH, 4000, 500, ins)
	if vp.OffsetY != 0 {
		t.Fatalf("expected FitHeight vertical pan locked to 0, got OffsetY=%.2f", vp.OffsetY)
	}
	rPanned := vp.DisplayRect(stageW, stageH, 4000, 500, ins)
	if rPanned.X >= r.X-100 {
		t.Fatalf("expected horizontal pan to shift panorama left: before=%.1f after=%.1f", r.X, rPanned.X)
	}

	// 2. LockZoom=true + FitWidthMode across NextImage / PrevImage:
	//    next page lands at TOP (never inherits previous page's bottom OffsetY), prev page lands at BOTTOM.
	dir := t.TempDir()
	p1 := filepath.Join(dir, "01_tall.png")
	p2 := filepath.Join(dir, "02_tall.png")
	writeTinyPNG := func(path string) {
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, image.NewNRGBA(image.Rect(0, 0, 16, 64))); err != nil {
			t.Fatal(err)
		}
	}
	writeTinyPNG(p1)
	writeTinyPNG(p2)

	st := NewState(nil)
	defer st.Cache.Clear()
	st.Settings.LockZoom = true
	if !st.OpenPaths([]string{p1, p2}) {
		t.Fatal("OpenPaths failed")
	}
	st.Viewport.FitWidth(stageW, stageH, 400, 3000, ins)
	// Scroll all the way to the bottom of page 1.
	st.Viewport.Pan(0, -100000, stageW, stageH, 400, 3000, ins)
	if st.Viewport.OffsetY >= 0 {
		t.Fatalf("expected scrolled-to-bottom OffsetY < 0, got %.1f", st.Viewport.OffsetY)
	}

	// Advance to page 2 -> must land cleanly at top of page 2!
	if !st.NextImage() {
		t.Fatal("NextImage failed")
	}
	if !st.Viewport.FitWidthMode {
		t.Fatal("expected LockZoom to preserve FitWidthMode across NextImage")
	}
	rNext := st.Viewport.DisplayRect(stageW, stageH, 400, 3000, ins)
	if math.Abs(float64(rNext.Y-safe.Y)) > 0.5 || st.Viewport.OffsetY <= 0 {
		t.Fatalf("expected NextImage in LockZoom+FitWidth to align top (r.Y=%.1f safe.Y=%.1f offY=%.1f)", rNext.Y, safe.Y, st.Viewport.OffsetY)
	}

	// Step back to page 1 -> aligns to bottom of previous page cleanly!
	if !st.PrevImage() {
		t.Fatal("PrevImage failed")
	}
	rPrev := st.Viewport.DisplayRect(stageW, stageH, 400, 3000, ins)
	if math.Abs(float64((rPrev.Y+rPrev.H)-(safe.Y+safe.H))) > 0.5 || st.Viewport.OffsetY >= 0 {
		t.Fatalf("expected PrevImage in LockZoom+FitWidth to align bottom (bottom=%.1f safeBot=%.1f offY=%.1f)", rPrev.Y+rPrev.H, safe.Y+safe.H, st.Viewport.OffsetY)
	}

	// 3. DefaultFitWidth opens fresh images directly in FitWidthMode aligned to top when LockZoom=false.
	st.Settings.LockZoom = false
	st.Settings.DefaultFitWidth = true
	if !st.NextImage() {
		t.Fatal("NextImage(DefaultFitWidth) failed")
	}
	if !st.Viewport.FitWidthMode || st.Viewport.FitMode {
		t.Fatalf("expected DefaultFitWidth to start image in FitWidthMode")
	}
	rDef := st.Viewport.DisplayRect(stageW, stageH, 400, 3000, ins)
	if math.Abs(float64(rDef.Y-safe.Y)) > 0.5 {
		t.Fatalf("expected DefaultFitWidth to align new image to top: r.Y=%.1f safe.Y=%.1f", rDef.Y, safe.Y)
	}
}

func TestViewportNaNAndInfGuards(t *testing.T) {
	nan := float32(math.NaN())
	inf := float32(math.Inf(1))
	ins := DefaultInspectInsets()

	vp := NewViewport()
	if got := vp.FitScale(1000, 700, nan, 500, ins); !isFinitePos32(got) {
		t.Fatalf("FitScale(NaN) = %v, want finite > 0", got)
	}
	if got := vp.FitScale(1000, 700, inf, 500, ins); !isFinitePos32(got) {
		t.Fatalf("FitScale(Inf) = %v, want finite > 0", got)
	}
	if r := vp.DisplayRect(1000, 700, nan, 500, ins); r.W != 0 || r.H != 0 {
		t.Fatalf("DisplayRect(NaN) = %+v, want zero rect", r)
	}
	vp.FitWidth(1000, 700, nan, 500, ins)
	vp.FitHeight(1000, 700, inf, 500, ins)
	vp.ZoomAt(nan, nan, 1000, 700, 1000, 1000, 2.0, ins)
	vp.ZoomAt(500, 350, 1000, 700, 1000, 1000, nan, ins)
	vp.SetScaleContinuous(nan, inf, 1000, 700, 1000, 1000, 2.0, false, ins)
	vp.SetScaleContinuous(500, 350, 1000, 700, 1000, 1000, nan, false, ins)
	vp.OffsetX, vp.OffsetY = nan, inf
	vp.Pan(nan, inf, 1000, 700, 1000, 1000, ins)
	vp.ClampPan(1000, 700, 1000, 1000, ins)
	if !isFinitePos32(vp.Scale) || !isFinite32(vp.OffsetX) || !isFinite32(vp.OffsetY) {
		t.Fatalf("viewport poisoned: scale=%v off=(%v,%v)", vp.Scale, vp.OffsetX, vp.OffsetY)
	}
	vp.Scale = nan
	if eff := vp.EffectiveScale(1000, 700, 1000, 1000, ins); !isFinitePos32(eff) {
		t.Fatalf("EffectiveScale with NaN Scale = %v, want finite > 0", eff)
	}
	dst := NewViewport()
	dst.Scale = 1.0
	SyncCompareViewport(&vp, 500, 700, nan, 500, &dst, 500, 700, 500, 500, ins)
	TransferCompareLayout(&dst, 500, 700, 800, 700, nan, 500, ins, ins)
	if !isFinitePos32(dst.Scale) || !isFinite32(dst.OffsetX) || !isFinite32(dst.OffsetY) {
		t.Fatalf("compare viewport poisoned: scale=%v off=(%v,%v)", dst.Scale, dst.OffsetX, dst.OffsetY)
	}
}
