package ui

import (
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/i18n"
	"aicsiy/internal/radiance"

	myui "github.com/egoist/mygo/ui"
)

func init() {
	// Keep AICSIY_LOOK dynamic inside go test so existing t.Setenv("AICSIY_LOOK", ...)
	// cross-platform look tests can switch profiles within one test binary.
	// Production binaries leave activeLookLive=false and read the env var once via sync.Once.
	activeLookLive = true
}

func TestPointerMoveNoRebuildOverVisibleUI(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "calm.png")
	writeTestPNG(t, imgPath, 640, 480, color.RGBA{R: 40, G: 80, B: 120, A: 255})

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()

	// 1. Moving cursor across already-visible Inspect UI must return false (0 View rebuilds)
	// while still refreshing chrome.lastActivity.
	t0 := uiApp.chrome.lastActivity
	for i := 0; i < 50; i++ {
		ev := myui.InputEvent{
			Kind: myui.InputPointerMove,
			X:    float32(200 + i*10),
			Y:    350,
			Time: t0.Add(time.Duration(i+1) * 20 * time.Millisecond),
		}
		if uiApp.handleStagePointerMove(ev, 1280, 800) {
			t.Fatalf("pointer move #%d over already-visible chrome requested unnecessary rebuild", i)
		}
	}
	if !uiApp.chrome.lastActivity.After(t0) {
		t.Fatalf("expected pointer moves over visible chrome to advance lastActivity")
	}

	// 2. Once chrome is idle-hidden, micro-jitter <= 3px returns false; real move > 3px returns true.
	uiApp.chrome.idleHidden = true
	uiApp.chrome.alpha = 0
	lastX, lastY := uiApp.chrome.lastPtrX, uiApp.chrome.lastPtrY
	if uiApp.handleStagePointerMove(myui.InputEvent{
		Kind: myui.InputPointerMove,
		X:    lastX + 2,
		Y:    lastY + 1,
		Time: t0.Add(5 * time.Second),
	}, 1280, 800) {
		t.Fatalf("micro-jitter <=3px must not trigger rebuild/wake")
	}
	if !uiApp.handleStagePointerMove(myui.InputEvent{
		Kind: myui.InputPointerMove,
		X:    lastX + 24,
		Y:    lastY,
		Time: t0.Add(5*time.Second + 10*time.Millisecond),
	}, 1280, 800) {
		t.Fatalf("pointer move >3px while hidden must request wake rebuild")
	}
	if !uiApp.chrome.wakeRequested {
		t.Fatalf("expected wakeRequested=true after >3px move while hidden")
	}

	// 3. Pure Canvas mode: moving inside neutral area returns false; crossing hot-zone boundaries
	// returns true exactly once on entry and once on exit.
	st.PureCanvas = true
	tt.Frame()
	for i := 0; i < 20; i++ {
		if uiApp.handleStagePointerMove(myui.InputEvent{
			Kind: myui.InputPointerMove,
			X:    float32(300 + i*10),
			Y:    400,
		}, 1280, 800) {
			t.Fatalf("neutral Pure Canvas move #%d must not request rebuild", i)
		}
	}
	// Enter bottom hot zone -> 1 rebuild; move inside -> 0 rebuilds; leave -> 1 rebuild.
	if !uiApp.handleStagePointerMove(myui.InputEvent{Kind: myui.InputPointerMove, X: 640, Y: 760}, 1280, 800) {
		t.Fatalf("entering Pure Canvas bottom hot zone must trigger rebuild")
	}
	if !uiApp.chrome.pureBottomHot {
		t.Fatalf("expected pureBottomHot=true")
	}
	if uiApp.handleStagePointerMove(myui.InputEvent{Kind: myui.InputPointerMove, X: 650, Y: 770}, 1280, 800) {
		t.Fatalf("moving inside Pure Canvas bottom hot zone must not trigger rebuild")
	}
	if !uiApp.handleStagePointerMove(myui.InputEvent{Kind: myui.InputPointerMove, X: 640, Y: 400}, 1280, 800) {
		t.Fatalf("leaving Pure Canvas bottom hot zone must trigger rebuild")
	}
	if uiApp.chrome.pureBottomHot {
		t.Fatalf("expected pureBottomHot=false after leaving bottom edge")
	}

	// Enter top-right window controls hot zone -> 1 rebuild; stay -> 0 rebuilds; leave -> 1 rebuild.
	if !uiApp.handleStagePointerMove(myui.InputEvent{Kind: myui.InputPointerMove, X: 1200, Y: 24}, 1280, 800) {
		t.Fatalf("entering Pure Canvas top-right hot zone must trigger rebuild")
	}
	if !uiApp.chrome.pureTopHot {
		t.Fatalf("expected pureTopHot=true")
	}
	if uiApp.handleStagePointerMove(myui.InputEvent{Kind: myui.InputPointerMove, X: 1210, Y: 28}, 1280, 800) {
		t.Fatalf("moving inside Pure Canvas top-right hot zone must not trigger rebuild")
	}
	if !uiApp.handleStagePointerMove(myui.InputEvent{Kind: myui.InputPointerMove, X: 640, Y: 400}, 1280, 800) {
		t.Fatalf("leaving Pure Canvas top-right hot zone must trigger rebuild")
	}
	if uiApp.chrome.pureTopHot {
		t.Fatalf("expected pureTopHot=false after leaving top-right corner")
	}
}

func TestThemeSyncMemoizationAndLookOnce(t *testing.T) {
	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	st.SetThemeMode(app.ThemeDark)
	uiApp := NewAppUI(st)

	tt := myui.NewTester(uiApp.View, 1024, 700)
	tt.SetDark(true)
	for i := 0; i < 25; i++ {
		tt.Frame()
	}
	if uiApp.themeSyncCount != 1 {
		t.Fatalf("expected exactly 1 theme sync across 25 identical frames, got %d", uiApp.themeSyncCount)
	}

	// Switching dark -> light triggers exactly 1 recompute.
	st.SetThemeMode(app.ThemeLight)
	for i := 0; i < 10; i++ {
		tt.Frame()
	}
	if uiApp.themeSyncCount != 2 {
		t.Fatalf("expected themeSyncCount=2 after ThemeLight switch, got %d", uiApp.themeSyncCount)
	}

	// Switching accent triggers 1 recompute, then stays memoized.
	st.Settings.AccentMode = app.AccentCustom
	st.Settings.AccentColor = "#38BDF8"
	for i := 0; i < 10; i++ {
		tt.Frame()
	}
	if uiApp.themeSyncCount != 3 {
		t.Fatalf("expected themeSyncCount=3 after custom accent change, got %d", uiApp.themeSyncCount)
	}

	// Verify sync.Once behavior of ActiveLook() when activeLookLive is false (production mode).
	prevLive := activeLookLive
	prevCached := activeLookCached
	t.Cleanup(func() {
		activeLookLive = prevLive
		activeLookOnce = sync.Once{}
		activeLookCached = prevCached
	})
	activeLookLive = false
	activeLookOnce = sync.Once{}
	t.Setenv("AICSIY_LOOK", "macos")
	if got := ActiveLook(); got != LookMacOS {
		t.Fatalf("expected LookMacOS on first cached ActiveLook(), got %v", got)
	}
	t.Setenv("AICSIY_LOOK", "windows")
	if got := ActiveLook(); got != LookMacOS {
		t.Fatalf("expected sync.Once to retain cached LookMacOS after env mutation, got %v", got)
	}
}

func TestGalleryViewportVirtualization(t *testing.T) {
	// Pure row-window math verification (visible rows + 1-row overscan above & below).
	s0, e0 := galleryVisibleRowWindow(0, 760, 14, 163, 18)
	if s0 != 0 || e0 != 6 {
		t.Fatalf("expected top window [0,6), got [%d,%d)", s0, e0)
	}
	sMid, eMid := galleryVisibleRowWindow(1000, 760, 14, 163, 18)
	if sMid != 5 || eMid != 12 {
		t.Fatalf("expected mid window [5,12), got [%d,%d)", sMid, eMid)
	}
	sBot, eBot := galleryVisibleRowWindow(2500, 760, 14, 163, 18)
	if sBot != 14 || eBot != 18 {
		t.Fatalf("expected bottom window [14,18), got [%d,%d)", sBot, eBot)
	}

	// End-to-end 120-image Gallery page: Frame 1 must virtualize and NOT build far-offscreen rows.
	dir := t.TempDir()
	var first string
	for i := 0; i < 120; i++ {
		p := filepath.Join(dir, fmt.Sprintf("vimg_%03d.png", i))
		if i == 0 {
			first = p
		}
		writeTestPNG(t, p, 8, 8, color.RGBA{uint8(i * 2), 90, 170, 255})
	}

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	if err := st.OpenPath(first); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1200, 780)
	tt.Frame()

	uiApp.ToggleGallery()
	tt.Frame()

	if !tt.HasText("vimg_000.png") {
		t.Fatalf("expected first tile vimg_000.png visible on Frame 1")
	}
	if tt.HasText("vimg_119.png") {
		t.Fatalf("expected bottom offscreen tile vimg_119.png to be virtualized away on Frame 1")
	}

	// Scrolling to the bottom mounts vimg_119.png and culls vimg_000.png.
	uiApp.galleryScroll.Y = 3000
	tt.Frame()
	if !tt.HasText("vimg_119.png") {
		t.Fatalf("expected vimg_119.png to mount after scrolling to bottom")
	}
	if tt.HasText("vimg_000.png") {
		t.Fatalf("expected top offscreen tile vimg_000.png to be culled when scrolled to bottom")
	}

	// Programmatic scroll-into-view (as triggered by Home/End/Arrow keyboard navigation) brings row 0 back immediately.
	uiApp.gallerySelected = 0
	uiApp.galleryScrollNeed = true
	tt.Frame()
	if !tt.HasText("vimg_000.png") {
		t.Fatalf("expected galleryScrollNeed on row 0 to bring vimg_000.png back into visible window")
	}
}

func TestInteractiveGestureSettleTimer(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "gesture.png")
	writeTestPNG(t, imgPath, 1600, 1200, color.RGBA{R: 120, G: 140, B: 160, A: 255})

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()

	if uiApp.interactiveFastResample {
		t.Fatalf("expected interactiveFastResample=false at rest")
	}

	// Wheel zoom activates fast resampling immediately.
	tt.Wheel(640, 400, 0, -1)
	if !uiApp.interactiveFastResample {
		t.Fatalf("expected interactiveFastResample=true immediately after wheel zoom")
	}

	// Still active before the 70ms settle window expires.
	tt.Advance(30 * time.Millisecond)
	tt.Frame()
	if !uiApp.interactiveFastResample {
		t.Fatalf("expected interactiveFastResample=true at 30ms (< 70ms settle delay)")
	}

	// Settles back to HQ once >70ms elapses after last gesture event.
	tt.Advance(50 * time.Millisecond)
	tt.Frame()
	if uiApp.interactiveFastResample {
		t.Fatalf("expected interactiveFastResample=false after 80ms (> 70ms settle delay)")
	}

	// Live window resize also engages fast resample and settles cleanly.
	tt.SetSize(1024, 700)
	tt.Frame()
	if !uiApp.interactiveFastResample {
		t.Fatalf("expected interactiveFastResample=true during live window resize")
	}
	tt.Advance(80 * time.Millisecond)
	tt.Frame()
	if uiApp.interactiveFastResample {
		t.Fatalf("expected interactiveFastResample=false after resize settles")
	}

	// Continuous slider drag keeps fast resample active until release.
	uiApp.activeSliderDrag = "exposure"
	tt.Frame()
	if !uiApp.interactiveFastResample {
		t.Fatalf("expected interactiveFastResample=true while dragging slider")
	}
	uiApp.activeSliderDrag = ""
	tt.Frame()
	if uiApp.interactiveFastResample {
		t.Fatalf("expected interactiveFastResample=false immediately after slider drag ends")
	}
}

func TestStaleRefCleanupFolderSwitchAndMipThreshold(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()
	imgA1 := filepath.Join(dirA, "a1.png")
	imgA2 := filepath.Join(dirA, "a2.png")
	imgB1 := filepath.Join(dirB, "b1.png")
	writeTestPNG(t, imgA1, 64, 64, color.RGBA{200, 80, 60, 255})
	writeTestPNG(t, imgA2, 64, 64, color.RGBA{80, 200, 60, 255})
	writeTestPNG(t, imgB1, 64, 64, color.RGBA{60, 80, 200, 255})

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})

	// 1. resetLiveEditState must nil stale grader, histogram, and preset thumbnail refs.
	dummyNRGBA := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	dummyBmp := myui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 8, 8)))
	uiApp.grader.SDRFallbackBmp = dummyBmp
	uiApp.grader.SoftwarePreviewSrc = dummyNRGBA
	uiApp.grader.GainMap = &decoder.GainMapSpec{}
	uiApp.histCache.valid = true
	uiApp.histCache.path = imgA1
	uiApp.histCache.thumb = dummyNRGBA
	uiApp.adjustUI.presetCache.valid = true
	uiApp.adjustUI.presetCache.path = imgA1
	uiApp.adjustUI.presetCache.thumb = dummyNRGBA

	uiApp.resetLiveEditState()

	if uiApp.grader.SDRFallbackBmp != nil || uiApp.grader.SoftwarePreviewSrc != nil || uiApp.grader.GainMap != nil {
		t.Fatalf("resetLiveEditState must clear all grader asset references")
	}
	if uiApp.histCache.valid || uiApp.histCache.thumb != nil {
		t.Fatalf("resetLiveEditState must clear histCache.thumb and valid flag")
	}
	if uiApp.adjustUI.presetCache.valid || uiApp.adjustUI.presetCache.thumb != nil {
		t.Fatalf("resetLiveEditState must clear presetCache.thumb and valid flag")
	}

	// 2. Same-folder switch retains thumbStore & thumbAlphaCache; different-folder switch clears both.
	if err := st.OpenPath(imgA1); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	uiApp.thumbStore.Seed(imgA1, dummyNRGBA)
	uiApp.thumbHasAlpha(imgA1, dummyNRGBA)
	if uiApp.thumbStore.PeekBitmap(imgA1) == nil || len(uiApp.thumbAlphaCache) == 0 {
		t.Fatalf("expected seeded thumbStore and thumbAlphaCache entries before switch")
	}

	st.NextImage()
	waitReady(t, st)
	if uiApp.thumbStore.PeekBitmap(imgA1) == nil || len(uiApp.thumbAlphaCache) == 0 {
		t.Fatalf("switching within the same folder must preserve thumbStore and thumbAlphaCache")
	}

	if err := st.OpenPath(imgB1); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	if uiApp.thumbStore.PeekBitmap(imgA1) != nil {
		t.Fatalf("switching to a different folder must clear thumbStore")
	}
	if len(uiApp.thumbAlphaCache) != 0 {
		t.Fatalf("switching to a different folder must clear thumbAlphaCache, got %d entries", len(uiApp.thumbAlphaCache))
	}

	// 3. computeLogicalMipShrink selects L1 on 1440p/4K Fit when L1 >= viewport density,
	// while preserving L0 whenever L1 would upscale (zero softening).
	fit4K := computeLogicalMipShrink(6000, 4000, myui.Rect{W: 2880, H: 1920}, 1.0, editor.FullCrop(), 0)
	if fit4K < 2.0 {
		t.Fatalf("24MP photo on 4K Fit (L1=3000x2000 > 2880x1920) should select L1 (shrink>=2.0), got %.3f", fit4K)
	}
	fit1440 := computeLogicalMipShrink(4000, 3000, myui.Rect{W: 1813, H: 1360}, 1.0, editor.FullCrop(), 0)
	if fit1440 < 2.0 {
		t.Fatalf("12MP photo on 1440p Fit (L1=2000x1500 > 1813x1360) should select L1 (shrink>=2.0), got %.3f", fit1440)
	}
	pure4K := computeLogicalMipShrink(6000, 4000, myui.Rect{W: 3240, H: 2160}, 1.0, editor.FullCrop(), 0)
	if pure4K >= 2.0 {
		t.Fatalf("24MP photo filling full 4K height (L1=2000 < 2160) must keep L0 (shrink<2.0), got %.3f", pure4K)
	}
}

type floatCanvasTestHost struct {
	fakeHost
	disableCalls atomic.Int32
}

func (h *floatCanvasTestHost) DisableFloatCanvas() bool {
	h.disableCalls.Add(1)
	return true
}

type voidDisableFloatTarget struct {
	called bool
}

func (v *voidDisableFloatTarget) DisableFloatCanvas() {
	v.called = true
}

func TestHDRFloatCanvasCooldown(t *testing.T) {
	// Verify helper supports both func() bool and func() signatures.
	voidTarget := &voidDisableFloatTarget{}
	if sup, dis := tryDisableFloatCanvas(voidTarget); !sup || !dis || !voidTarget.called {
		t.Fatalf("tryDisableFloatCanvas failed on func() signature: sup=%v dis=%v called=%v", sup, dis, voidTarget.called)
	}

	dir := t.TempDir()
	sdrPath := filepath.Join(dir, "sdr.png")
	writeTestPNG(t, sdrPath, 320, 240, color.RGBA{90, 120, 150, 255})

	host := &floatCanvasTestHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	if err := st.OpenPath(sdrPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1024, 700)
	// Simulate having just left an HDR image onto an SDR image with FP16 swapchain active.
	uiApp.floatCanvasActive = true
	tt.Frame()

	// After 10s (< 20s cooldown), FP16 swapchain stays active to avoid rapid-switch flicker.
	tt.Advance(10 * time.Second)
	tt.Frame()
	if host.disableCalls.Load() != 0 || !uiApp.floatCanvasActive {
		t.Fatalf("DisableFloatCanvas triggered too early at 10s: calls=%d active=%v", host.disableCalls.Load(), uiApp.floatCanvasActive)
	}

	// After 21s total (>= 20s cooldown), DisableFloatCanvas fires once and reclaims FP16 VRAM.
	tt.Advance(11 * time.Second)
	tt.Frame()
	if host.disableCalls.Load() != 1 || uiApp.floatCanvasActive {
		t.Fatalf("expected DisableFloatCanvas once after 20s SDR cooldown: calls=%d active=%v", host.disableCalls.Load(), uiApp.floatCanvasActive)
	}
}

func TestHistogramPathsAndAsyncSliderDrag(t *testing.T) {
	// 1. Empty bins return nil paths.
	var empty [cache.HistBins]float32
	if fp, cp := buildHistogramChannelPaths(&empty, 0, 100, 200, 80, true); fp != nil || cp != nil {
		t.Fatalf("expected nil paths for empty histogram bins")
	}

	// 2. Multi-run bins produce non-nil fill and cap paths.
	var bins [cache.HistBins]float32
	for i := 5; i <= 20; i++ {
		bins[i] = 0.5
	}
	for i := 60; i <= 90; i++ {
		bins[i] = 0.85
	}
	fp, cp := buildHistogramChannelPaths(&bins, 6, 80, 220, 68, true)
	if fp == nil || cp == nil {
		t.Fatalf("expected non-nil fill and cap paths for populated bins")
	}
	fpNoCap, cpNoCap := buildHistogramChannelPaths(&bins, 6, 80, 220, 68, false)
	if fpNoCap == nil || cpNoCap != nil {
		t.Fatalf("expected fill path only when wantCap=false")
	}

	// 3. Render Quick Edit histogram across all 5 channel modes (ALL, L, R, G, B) + async slider drag.
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "hist.png")
	writeTestPNG(t, imgPath, 240, 160, color.RGBA{200, 120, 60, 255})

	doneCh := make(chan struct{}, 8)
	host := &asyncHistHost{onUpdate: func() {
		select {
		case doneCh <- struct{}{}:
		default:
		}
	}}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	uiApp.asyncOffloadForce = true
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	st.EnterQuickEdit(false)
	uiApp.Recipe.Exposure = 0.75
	tt := myui.NewTester(uiApp.View, 1280, 800)

	for ch := uint8(0); ch <= 4; ch++ {
		uiApp.histChannel = ch
		tt.Frame()
	}

	// Simulate active slider drag triggering off-thread histogram recomputation.
	uiApp.activeSliderDrag = "exposure"
	uiApp.Recipe.Exposure = 1.4
	tt.Frame()

	select {
	case <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for async slider-drag histogram update")
	}
	tt.Frame()
	if !uiApp.histCache.valid || !uiApp.histCache.recipe.ColorEqualApprox(uiApp.Recipe) {
		t.Fatalf("expected async histogram result to be harvested into histCache")
	}
}

type asyncHistHost struct {
	fakeHost
	onUpdate func()
}

func (h *asyncHistHost) Update(fn func()) {
	if fn != nil {
		fn()
	}
	if h.onUpdate != nil {
		h.onUpdate()
	}
}

type gpuGenTestHost struct {
	fakeHost
	gen atomic.Uint64
}

func (h *gpuGenTestHost) GPUGeneration() uint64 {
	return h.gen.Load()
}

func TestGPUGenerationResetReloadsCacheAndResetsHDRState(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "reset.png")
	writeTestPNG(t, imgPath, 320, 240, color.RGBA{110, 140, 190, 255})

	host := &gpuGenTestHost{}
	host.gen.Store(1)
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		radiance.SetFloatSwapChainActive(false)
		st.Cache.Clear()
		st.Cache.DrainEvicted()
		uiApp.thumbStore.Clear()
	})

	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	_, initialAsset, _ := st.CurrentAsset()
	if initialAsset == nil {
		t.Fatal("expected initial decoded asset")
	}

	// Enter Quick Edit with active edits, simulated FP16 swapchain, and cached SVG/grader refs.
	st.EnterQuickEdit(false)
	uiApp.Recipe.Exposure = 0.75
	uiApp.floatCanvasActive = true
	radiance.SetFloatSwapChainActive(true)
	dummyNRGBA := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	dummyBmp := myui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 8, 8)))
	uiApp.grader.SDRFallbackBmp = dummyBmp
	uiApp.grader.SoftwarePreviewSrc = dummyNRGBA
	uiApp.grader.GainMap = &decoder.GainMapSpec{}
	uiApp.asyncPrepMu.Lock()
	uiApp.svgRasterAsset = initialAsset
	uiApp.svgRasterSide = 512
	uiApp.svgRasterBmp = dummyBmp
	uiApp.asyncPrepMu.Unlock()

	tt := myui.NewTester(uiApp.View, 1024, 700)
	// First frame with gen=1 records lastGPUGen=1 without spuriously reloading the cache.
	tt.Frame()
	if uiApp.lastGPUGen != 1 {
		t.Fatalf("expected lastGPUGen=1 after initial frame, got %d", uiApp.lastGPUGen)
	}
	_, afterFirstFrame, _ := st.CurrentAsset()
	if afterFirstFrame != initialAsset {
		t.Fatalf("initial GPUGeneration observation must not reload RingCache")
	}
	if !uiApp.floatCanvasActive {
		t.Fatalf("initial GPUGeneration observation must not clear floatCanvasActive")
	}

	// Simulate D3D11 device reset / TDR / sleep-wake / RDP fallback advancing GPUGeneration 1 -> 2.
	uiApp.wantDisableFloatCanvas = true
	host.gen.Store(2)
	tt.Frame()

	if uiApp.lastGPUGen != 2 {
		t.Fatalf("expected lastGPUGen=2 after GPU reset, got %d", uiApp.lastGPUGen)
	}
	if uiApp.floatCanvasActive || uiApp.wantDisableFloatCanvas {
		t.Fatalf("GPU reset must clear floatCanvasActive=%v and wantDisableFloatCanvas=%v", uiApp.floatCanvasActive, uiApp.wantDisableFloatCanvas)
	}
	if uiApp.grader.SDRFallbackBmp != nil || uiApp.grader.SoftwarePreviewSrc != nil || uiApp.grader.GainMap != nil {
		t.Fatalf("GPU reset must clear stale grader asset refs")
	}
	uiApp.asyncPrepMu.Lock()
	svgBmp := uiApp.svgRasterBmp
	uiApp.asyncPrepMu.Unlock()
	if svgBmp != nil {
		t.Fatalf("GPU reset must clear cached svgRasterBmp")
	}
	if uiApp.Recipe.Exposure != 0.75 || st.Mode != app.ModeQuickEdit {
		t.Fatalf("GPU reset recovery must preserve live Quick Edit mode/recipe: mode=%v exposure=%.2f", st.Mode, uiApp.Recipe.Exposure)
	}

	// Reloaded RingCache must decode a fresh asset instance from disk.
	waitReady(t, st)
	_, reloadedAsset, _ := st.CurrentAsset()
	if reloadedAsset == nil || reloadedAsset == initialAsset {
		t.Fatalf("expected fresh decoded asset after GPU reset, initial=%p reloaded=%p", initialAsset, reloadedAsset)
	}
}

func TestAsyncSVGRasterDefersDisposeToUIThread(t *testing.T) {
	svgBytes := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" fill="#38bdf8"/></svg>`)
	svgDoc, err := myui.ParseSVG(svgBytes)
	if err != nil {
		t.Fatal(err)
	}

	doneCh := make(chan struct{}, 4)
	host := &asyncHistHost{onUpdate: func() {
		select {
		case doneCh <- struct{}{}:
		default:
		}
	}}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		uiApp.clearStageAsyncCaches()
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})

	baseBmp := myui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 64, 64)))
	oldBmp := myui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 128, 128)))
	ast := &decoder.Asset{
		Path:   "test.svg",
		Format: decoder.FormatSVG,
		Width:  64,
		Height: 64,
		SVG:    svgDoc,
		Bitmap: baseBmp,
	}
	uiApp.asyncPrepMu.Lock()
	uiApp.svgRasterAsset = ast
	uiApp.svgRasterSide = 128
	uiApp.svgRasterBmp = oldBmp
	uiApp.asyncPrepMu.Unlock()

	// Request a higher zoom level (shrink=0.25 -> target=256 > 128); returns oldBmp immediately
	// while rasterizing 256px off-thread.
	got := uiApp.asyncSVGRasterBitmap(ast, 0.25)
	if got != oldBmp {
		t.Fatalf("expected immediate fallback to existing svgRasterBmp while higher zoom rasterizes")
	}
	select {
	case <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for async SVG rasterization")
	}

	// Replaced oldBmp must be queued in deferredDispose (not disposed on the worker goroutine).
	uiApp.asyncPrepMu.Lock()
	queued := append([]*myui.Bitmap(nil), uiApp.deferredDispose...)
	newBmp := uiApp.svgRasterBmp
	uiApp.asyncPrepMu.Unlock()
	if newBmp == nil || newBmp == oldBmp {
		t.Fatalf("expected new svgRasterBmp to be installed after async rasterization")
	}
	if len(queued) != 1 || queued[0] != oldBmp {
		t.Fatalf("expected oldBmp to be queued in deferredDispose for UI-thread drain, got %d items", len(queued))
	}

	// Next UI frame drains deferredDispose cleanly on the UI thread.
	tt := myui.NewTester(uiApp.View, 800, 600)
	tt.Frame()
	uiApp.asyncPrepMu.Lock()
	rem := len(uiApp.deferredDispose)
	uiApp.asyncPrepMu.Unlock()
	if rem != 0 {
		t.Fatalf("expected View(c) to drain deferredDispose, %d items remain", rem)
	}
}
