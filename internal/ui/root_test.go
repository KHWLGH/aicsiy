package ui

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

type fakeHost struct {
	mu               sync.Mutex
	minimized        int
	maxToggle        int
	maximized        bool
	closed           int
	pinned           bool
	title            string
	clipImage        []byte
	saveDst          string
	openFileCalled   int
	openFolderCalled int
	revealedPath     string
	trashedPath      string
	fullscreen       bool
}

func (f *fakeHost) Minimize()                                { f.minimized++ }
func (f *fakeHost) ToggleMaximize()                          { f.maxToggle++; f.maximized = !f.maximized }
func (f *fakeHost) IsMaximized() bool                        { return f.maximized }
func (f *fakeHost) Close()                                   { f.closed++ }
func (f *fakeHost) SetAlwaysOnTop(v bool)                    { f.pinned = v }
func (f *fakeHost) SetTitle(title string)                    { f.title = title }
func (f *fakeHost) Update(fn func())                         { fn() }
func (f *fakeHost) OpenFileDialog(onPicked func([]string))   { f.openFileCalled++ }
func (f *fakeHost) OpenFolderDialog(onPicked func(string))   { f.openFolderCalled++ }
func (f *fakeHost) SaveFileDialog(def string, onPicked func(string)) {
	dst := f.saveDst
	if dst == "" {
		dst = def
	}
	onPicked(dst)
}
func (f *fakeHost) WriteClipboardImage(pngBytes []byte) error {
	f.mu.Lock()
	f.clipImage = append([]byte(nil), pngBytes...)
	f.mu.Unlock()
	return nil
}
func (f *fakeHost) ShowInFolder(path string) { f.revealedPath = path }
func (f *fakeHost) TrashFile(path string) error {
	f.trashedPath = path
	return nil
}
func (f *fakeHost) ToggleFullScreen()  { f.fullscreen = !f.fullscreen }
func (f *fakeHost) IsFullScreen() bool { return f.fullscreen }

func writeTestPNG(t *testing.T, path string, w, h int, c color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func waitReady(t *testing.T, st *app.State) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s, asset, err := st.CurrentAsset()
		if err != nil {
			t.Fatalf("unexpected decode error: %v", err)
		}
		if s == cache.StateReady && asset != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for current asset to decode")
}

func TestAppUIInspectFlowAndWindowControls(t *testing.T) {
	dir := t.TempDir()
	img1 := filepath.Join(dir, "01_moon.png")
	img2 := filepath.Join(dir, "02_stars.png")
	writeTestPNG(t, img1, 800, 500, color.RGBA{R: 20, G: 40, B: 90, A: 255})
	writeTestPNG(t, img2, 600, 600, color.RGBA{R: 56, G: 189, B: 248, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)

	if err := st.OpenPath(img1); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()

	// Verify current image filename title pill (User Decision #4) and action capsules render
	if !tt.HasText("01_moon.png") || !tt.HasText("1/2") || !tt.HasText("Fit") || !tt.HasText("1:1") || !tt.HasText("Rotate") || !tt.HasText("Pin") || !tt.HasText("Edit") {
		t.Fatalf("Missing top bar filename/action capsule texts; got texts: %v", tt.Texts())
	}

	// Test explicit window control buttons (hover top-right to trigger fade-in)
	tt.Move(1260, 24)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()

	if err := tt.Click("Minimize"); err != nil {
		t.Fatalf("Click Minimize failed: %v", err)
	}
	if host.minimized != 1 {
		t.Fatalf("expected minimized=1, got %d", host.minimized)
	}

	if err := tt.Click("Maximize"); err != nil {
		t.Fatalf("Click Maximize failed: %v", err)
	}
	if !host.maximized {
		t.Fatalf("expected maximized=true")
	}

	// Test Pin shortcut (P)
	tt.Key(0, myui.KeyP)
	if !st.Pinned || !host.pinned {
		t.Fatalf("expected P shortcut to toggle Pin on")
	}

	// Test Tab Pure Canvas mode
	tt.Key(0, myui.KeyTab)
	if !st.PureCanvas {
		t.Fatalf("expected Tab to activate PureCanvas")
	}
	if tt.HasText("Fit") {
		t.Fatalf("Fit capsule must be hidden in PureCanvas mode")
	}
	tt.Key(0, myui.KeyTab)
	if st.PureCanvas {
		t.Fatalf("expected second Tab to restore Inspect mode")
	}

	// Test Next image navigation via Right arrow
	tt.Key(0, myui.KeyRight)
	waitReady(t, st)
	if filepath.Base(st.Playlist.Current()) != "02_stars.png" {
		t.Fatalf("expected 02_stars.png after KeyRight, got %s", st.Playlist.Current())
	}

	// Test wheel zoom activates Decision 1A Roaming mode
	tt.Frame()
	for i := 0; i < 6; i++ {
		tt.Wheel(640, 400, 0, -1)
	}
	if st.Viewport.FitMode {
		t.Fatalf("expected wheel zoom to exit FitMode")
	}
	if !st.Viewport.IsRoaming(1280, 800, 600, 600, st.ActiveInsets()) {
		t.Fatalf("expected 6 wheel-up notches to enter Roaming mode")
	}

	// Verify rendered frame is non-empty RGBA
	rgba := tt.Image()
	if rgba == nil || rgba.Bounds().Dx() != 1280 || rgba.Bounds().Dy() != 800 {
		t.Fatalf("unexpected rendered frame bounds: %v", rgba.Bounds())
	}

	// Test opening Inspector drawer (I) and clicking an extracted Oklab palette swatch to copy HEX
	tt.Key(0, myui.KeyI)
	if !st.SidebarOpen {
		t.Fatalf("expected I shortcut to open sidebar")
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	// Wait briefly for async Oklab palette extraction to populate swatches
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if tt.HasText("#38BDF8") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tt.HasText("#38BDF8") {
		t.Fatalf("expected #38BDF8 swatch in Inspector drawer; got texts: %v", tt.Texts())
	}
	if err := tt.Click("#38BDF8"); err != nil {
		t.Fatalf("Click swatch #38BDF8 failed: %v", err)
	}
	if got := tt.Clipboard(); got != "#38BDF8" {
		t.Fatalf("Clipboard after clicking swatch = %q, want #38BDF8", got)
	}

	// Test pressing E to enter Quick Edit mode (Fig. 2)
	tt.Key(0, myui.KeyE)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if st.Mode != app.ModeQuickEdit {
		t.Fatalf("expected E shortcut to enter ModeQuickEdit")
	}
	for _, want := range []string{"Aspect", "Free", "16:9", "1:1", "Adjustments", "Exposure", "Contrast", "Warmth", "Reset", "Save Copy", "Crop", "Rotate 90°", "Annotate", "Compare"} {
		if !tt.HasText(want) {
			t.Fatalf("QuickEdit missing expected label %q; got texts: %v", want, tt.Texts())
		}
	}

	// Click 16:9 aspect preset and verify crop updated
	if err := tt.Click("16:9"); err != nil {
		t.Fatalf("Click 16:9 failed: %v", err)
	}
	if uiApp.Recipe.Crop.IsFull() {
		t.Fatalf("expected 16:9 crop on 600x600 image to crop top/bottom, got %+v", uiApp.Recipe.Crop)
	}

	// Toggle Compare split-curtain button
	if err := tt.Click("Compare"); err != nil {
		t.Fatalf("Click Compare failed: %v", err)
	}
	if !uiApp.Recipe.SplitCompare {
		t.Fatalf("expected SplitCompare=true after clicking Compare")
	}

	// Hold backslash key to compare original
	tt.KeyDown(myui.KeyBackslash)
	tt.Frame()
	if !uiApp.CompareHoldActive {
		t.Fatalf("expected CompareHoldActive=true while holding KeyBackslash")
	}
	tt.KeyUp(myui.KeyBackslash)
	tt.Frame()
	if uiApp.CompareHoldActive {
		t.Fatalf("expected CompareHoldActive=false after releasing KeyBackslash")
	}

	// Click Reset to restore unmodified state
	if err := tt.Click("Reset"); err != nil {
		t.Fatalf("Click Reset failed: %v", err)
	}
	if uiApp.Recipe.IsModified() {
		t.Fatalf("expected Recipe unmodified after Reset")
	}

	// Test Ctrl+C direct clipboard PNG synthesis
	tt.Key(myui.Cmd, myui.KeyC)
	clipDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(clipDeadline) {
		host.mu.Lock()
		n := len(host.clipImage)
		host.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	host.mu.Lock()
	clipLen := len(host.clipImage)
	host.mu.Unlock()
	if clipLen < 64 {
		t.Fatalf("expected Ctrl+C to write valid PNG bytes to clipboard, got %d bytes", clipLen)
	}

	// Test Save Copy button creates a non-destructive edited sibling file
	outCopy := filepath.Join(dir, "exported_copy.png")
	host.saveDst = outCopy
	if err := tt.Click("Save Copy"); err != nil {
		t.Fatalf("Click Save Copy failed: %v", err)
	}
	saveDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(saveDeadline) {
		if info, err := os.Stat(outCopy); err == nil && info.Size() > 64 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if info, err := os.Stat(outCopy); err != nil || info.Size() < 64 {
		t.Fatalf("expected Save Copy to write %s, err=%v", outCopy, err)
	}

	// Test Annotate mode: enable Annotate, draw an arrow stroke, Undo & Redo
	if err := tt.Click("Annotate"); err != nil {
		t.Fatalf("Click Annotate failed: %v", err)
	}
	if !uiApp.Recipe.AnnotateActive {
		t.Fatalf("expected AnnotateActive=true")
	}
	if !tt.HasText("Arrow") || !tt.HasText("Box") || !tt.HasText("Marker") || !tt.HasText("Mosaic") {
		t.Fatalf("expected Annotate tool strip in drawer; got texts: %v", tt.Texts())
	}
	// Drag arrow across center of stage (stage width = 1280 - 272 = 1008)
	tt.Press(350, 300)
	tt.Move(600, 450)
	tt.Release(600, 450)
	if len(uiApp.Annotations.Items) != 1 {
		t.Fatalf("expected 1 committed arrow annotation, got %d", len(uiApp.Annotations.Items))
	}
	tt.Key(myui.Cmd, myui.KeyZ)
	if len(uiApp.Annotations.Items) != 0 {
		t.Fatalf("expected Undo to pop annotation")
	}
	tt.Key(myui.Cmd, myui.KeyY)
	if len(uiApp.Annotations.Items) != 1 {
		t.Fatalf("expected Redo to restore annotation")
	}

	// Test Ctrl+K Command Palette fuzzy jump back to 01_moon.png
	tt.Key(myui.Cmd, myui.KeyK)
	tt.Frame()
	if !st.PaletteOpen {
		t.Fatalf("expected Ctrl+K to open Command Palette")
	}
	tt.Type("01_moon")
	tt.Frame()
	if !tt.HasText("01_moon.png") {
		t.Fatalf("expected fuzzy match 01_moon.png in command palette; got texts: %v", tt.Texts())
	}
	if err := tt.Click("01_moon.png"); err != nil {
		t.Fatalf("Click 01_moon.png in palette failed: %v", err)
	}
	if st.PaletteOpen {
		t.Fatalf("expected palette to close after selecting file")
	}
	waitReady(t, st)
	if filepath.Base(st.Playlist.Current()) != "01_moon.png" {
		t.Fatalf("expected jump to 01_moon.png, got %s", st.Playlist.Current())
	}
}

func TestWelcomeScreenLocalizationAndNoDeadButtons(t *testing.T) {
	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	uiApp := NewAppUI(st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()

	// Welcome screen renders brand, Chinese CTAs, language toggle & pin — and zero dead image buttons.
	for _, want := range []string{"aicsiy", "打开图片或直接拖入窗口", "打开文件夹", "简体中文", "置顶"} {
		if !tt.HasText(want) {
			t.Fatalf("Welcome (ZH) missing %q; got texts: %v", want, tt.Texts())
		}
	}
	for _, dead := range []string{"适应", "1:1", "旋转"} {
		if tt.HasText(dead) {
			t.Fatalf("Welcome screen should not render dead button %q", dead)
		}
	}

	// Verify Open Folder button actually invokes host dialog
	if err := tt.Click("打开文件夹"); err != nil {
		t.Fatalf("Click 打开文件夹 failed: %v", err)
	}
	if host.openFolderCalled != 1 {
		t.Fatalf("expected openFolderCalled=1, got %d", host.openFolderCalled)
	}

	// Switch language from top bar pill ZH -> EN
	if err := tt.Click("简体中文"); err != nil {
		t.Fatalf("Click 简体中文 failed: %v", err)
	}
	tt.Frame()
	if st.Lang != i18n.LangEN {
		t.Fatalf("expected LangEN after toggling language")
	}
	if !tt.HasText("Open Image or Drop Files Here") || !tt.HasText("Open Folder") {
		t.Fatalf("expected English welcome labels after toggle; got: %v", tt.Texts())
	}

	// Right-click empty Welcome canvas opens context menu & switches back to ZH
	tt.RightClickAt(320, 260)
	tt.Frame()
	if !uiApp.ctxMenuOpen || !tt.HasText("Open Image...") || !tt.HasText("切换语言：简体中文") {
		t.Fatalf("expected Welcome context menu open; ctxMenuOpen=%v texts=%v", uiApp.ctxMenuOpen, tt.Texts())
	}
	if err := tt.Click("切换语言：简体中文"); err != nil {
		t.Fatalf("Click language item in context menu failed: %v", err)
	}
	tt.Frame()
	if st.Lang != i18n.LangZH || uiApp.ctxMenuOpen {
		t.Fatalf("expected LangZH and closed menu, got lang=%v open=%v", st.Lang, uiApp.ctxMenuOpen)
	}
}

func TestHierarchicalBackAndPureCanvasHoverExit(t *testing.T) {
	dir := t.TempDir()
	img1 := filepath.Join(dir, "01_moon.png")
	img2 := filepath.Join(dir, "02_stars.png")
	writeTestPNG(t, img1, 800, 500, color.RGBA{R: 25, G: 50, B: 100, A: 255})
	writeTestPNG(t, img2, 600, 600, color.RGBA{R: 56, G: 189, B: 248, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	uiApp := NewAppUI(st)
	if err := st.OpenPath(img1); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()

	// Top title bar shows active filename & counter instead of static brand
	if !tt.HasText("01_moon.png") || !tt.HasText("1/2") {
		t.Fatalf("expected active filename 01_moon.png and 1/2 in top bar; got: %v", tt.Texts())
	}

	// Enter QuickEdit -> Annotate -> back to QuickEdit -> back to Inspect
	if err := tt.Click("快编"); err != nil {
		t.Fatalf("Click 快编 failed: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if st.Mode != app.ModeQuickEdit || !tt.HasText("返回检视") {
		t.Fatalf("expected QuickEdit with 返回检视 button; mode=%v texts=%v", st.Mode, tt.Texts())
	}

	if err := tt.Click("标注"); err != nil {
		t.Fatalf("Click 标注 failed: %v", err)
	}
	tt.Frame()
	if !uiApp.Recipe.AnnotateActive || !tt.HasText("完成标注") {
		t.Fatalf("expected Annotate active with 完成标注 back button; texts=%v", tt.Texts())
	}

	// Level 1 Back: Done Annotating -> stays in QuickEdit (Crop active)
	if err := tt.Click("完成标注"); err != nil {
		t.Fatalf("Click 完成标注 failed: %v", err)
	}
	tt.Frame()
	if uiApp.Recipe.AnnotateActive || st.Mode != app.ModeQuickEdit {
		t.Fatalf("expected exiting Annotate back to QuickEdit; annotate=%v mode=%v", uiApp.Recipe.AnnotateActive, st.Mode)
	}

	// Level 2 Back: Back to Inspect
	if err := tt.Click("返回检视"); err != nil {
		t.Fatalf("Click 返回检视 failed: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if st.Mode != app.ModeInspect {
		t.Fatalf("expected Inspect mode after clicking 返回检视, got %v", st.Mode)
	}

	// Pure Canvas hover bottom edge -> click exit pill
	tt.Key(0, myui.KeyTab)
	tt.Frame()
	if !st.PureCanvas {
		t.Fatalf("expected PureCanvas=true")
	}
	tt.Move(640, 770)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("退出纯画布 (Tab)"); err != nil {
		t.Fatalf("Click hover exit pill in Pure Canvas failed: %v", err)
	}
	tt.Frame()
	if st.PureCanvas {
		t.Fatalf("expected PureCanvas=false after clicking exit pill")
	}

	// Level 3 Back: Close Image & return to Welcome screen
	if err := tt.Click("关闭图片并返回主页"); err != nil {
		t.Fatalf("Click home back button failed: %v", err)
	}
	tt.Frame()
	if st.HasImage() || !tt.HasText("aicsiy") {
		t.Fatalf("expected Welcome screen after closing image; hasImage=%v texts=%v", st.HasImage(), tt.Texts())
	}
}

func TestQuickEditRealPointerDragging(t *testing.T) {
	dir := t.TempDir()
	img1 := filepath.Join(dir, "01_landscape.png")
	writeTestPNG(t, img1, 800, 500, color.RGBA{R: 40, G: 80, B: 130, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	uiApp := NewAppUI(st)
	if err := st.OpenPath(img1); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()
	tt.Key(0, myui.KeyE)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	// 1. Real pointer drag on the semicircular Straighten Dial
	dialRect, ok := tt.Find("Straighten Dial")
	if !ok {
		t.Fatalf("could not locate Straighten Dial")
	}
	dx0, dy0 := dialRect.X+dialRect.W/2, dialRect.Y+dialRect.H*0.65
	tt.Press(dx0, dy0)
	tt.Move(dx0+60, dy0)
	tt.Release(dx0+60, dy0)
	tt.Frame()
	if uiApp.Recipe.StraightenDeg < 3.0 {
		t.Fatalf("expected dragging Straighten Dial right to increase angle > 3°, got %.2f°", uiApp.Recipe.StraightenDeg)
	}
	// Double-click resets Straighten Dial back to 0°
	tt.ClickAt(dx0, dy0)
	tt.ClickAt(dx0, dy0)
	tt.Frame()
	if uiApp.Recipe.StraightenDeg != 0 {
		t.Fatalf("expected double-clicking Straighten Dial to reset to 0°, got %.2f°", uiApp.Recipe.StraightenDeg)
	}

	// 2. Real pointer drag on Exposure SliderBase
	slRect, ok := tt.Find("曝光")
	if !ok {
		t.Fatalf("could not locate 曝光 slider")
	}
	// Drag near right side of the slider control (or use slider hit rect directly)
	tt.Press(slRect.X+slRect.W*0.5, slRect.Y+slRect.H*0.5)
	tt.Move(slRect.X+slRect.W*0.85, slRect.Y+slRect.H*0.5)
	tt.Release(slRect.X+slRect.W*0.85, slRect.Y+slRect.H*0.5)
	tt.Frame()
	// Note: tt.Find("曝光") may match the text label above the slider; if so, drag the SliderBase track 22px below it.
	if uiApp.Recipe.Exposure < 0.2 {
		trackY := slRect.Y + slRect.H + 16
		trackX0 := float32(1280 - 272 + 16 + 120)
		trackX1 := float32(1280 - 16 - 20)
		tt.Press(trackX0, trackY)
		tt.Move(trackX1, trackY)
		tt.Release(trackX1, trackY)
		tt.Frame()
	}
	if uiApp.Recipe.Exposure < 0.3 {
		t.Fatalf("expected dragging Exposure slider right to raise Exposure > 0.3, got %.2f", uiApp.Recipe.Exposure)
	}

	// 3. Real pointer drag on Crop bottom-right corner handle
	stageW := float32(1280) - DrawerExpandedWidth
	dst := st.Viewport.DisplayRect(stageW, 800, 800, 500, st.ActiveInsets())
	brX, brY := dst.X+dst.W, dst.Y+dst.H
	tt.Press(brX-2, brY-2)
	tt.Move(brX-140, brY-90)
	tt.Release(brX-140, brY-90)
	tt.Frame()
	if uiApp.Recipe.Crop.Right > 0.88 || uiApp.Recipe.Crop.Bottom > 0.88 {
		t.Fatalf("expected dragging BR crop corner inward to shrink crop, got %+v", uiApp.Recipe.Crop)
	}

	// 4. Real pointer drag inside cropped frame moves crop box cleanly
	prevLeft := uiApp.Recipe.Crop.Left
	midX := dst.X + float32((uiApp.Recipe.Crop.Left+uiApp.Recipe.Crop.Right)/2)*dst.W
	midY := dst.Y + float32((uiApp.Recipe.Crop.Top+uiApp.Recipe.Crop.Bottom)/2)*dst.H
	tt.Press(midX, midY)
	tt.Move(midX+50, midY+30)
	tt.Release(midX+50, midY+30)
	tt.Frame()
	if uiApp.Recipe.Crop.Left <= prevLeft+0.02 {
		t.Fatalf("expected dragging interior of cropped frame to move Crop.Left > %.3f, got %+v", prevLeft, uiApp.Recipe.Crop)
	}

	// 5. Real pointer drag on Split Compare curtain (even while Crop overlay is active!)
	if err := tt.Click("分屏对比"); err != nil {
		t.Fatalf("Click 分屏对比 failed: %v", err)
	}
	tt.Frame()
	splitX := dst.X + dst.W*0.5
	splitY := dst.Y + dst.H*0.5
	tt.Press(splitX, splitY)
	tt.Move(splitX+120, splitY)
	tt.Release(splitX+120, splitY)
	tt.Frame()
	if uiApp.Recipe.SplitPos < 0.60 {
		t.Fatalf("expected dragging Split Compare curtain right to push SplitPos > 0.60, got %.3f", uiApp.Recipe.SplitPos)
	}
}

func TestRightClickContextMenuAllActions(t *testing.T) {
	dir := t.TempDir()
	img1 := filepath.Join(dir, "01_first.png")
	img2 := filepath.Join(dir, "02_second.png")
	writeTestPNG(t, img1, 800, 500, color.RGBA{R: 30, G: 60, B: 110, A: 255})
	writeTestPNG(t, img2, 600, 600, color.RGBA{R: 120, G: 180, B: 220, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	uiApp := NewAppUI(st)
	if err := st.OpenPath(img1); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()

	openMenu := func() {
		tt.RightClickAt(500, 360)
		tt.Frame()
		if !uiApp.ctxMenuOpen {
			t.Fatalf("expected context menu open after right click")
		}
	}

	// 1. Rotate 90 CW via context menu
	openMenu()
	if err := tt.Click("顺时针旋转 90°"); err != nil {
		t.Fatalf("Click 顺时针旋转 90° failed: %v", err)
	}
	tt.Frame()
	if st.Viewport.Rotation90 != 90 {
		t.Fatalf("expected Rotation90=90, got %d", st.Viewport.Rotation90)
	}

	// 2. Reveal in Explorer via context menu
	openMenu()
	if err := tt.Click("在资源管理器中显示"); err != nil {
		t.Fatalf("Click 在资源管理器中显示 failed: %v", err)
	}
	if host.revealedPath != img1 {
		t.Fatalf("expected revealedPath=%q, got %q", img1, host.revealedPath)
	}

	// 3. Copy file path via context menu
	openMenu()
	if err := tt.Click("复制文件路径"); err != nil {
		t.Fatalf("Click 复制文件路径 failed: %v", err)
	}
	if got := tt.Clipboard(); got != img1 {
		t.Fatalf("expected Clipboard=%q, got %q", img1, got)
	}

	// 4. Toggle Pixelated Zoom check item inside View & Darkroom submenu
	openMenu()
	if err := tt.Click("视图与暗房"); err != nil {
		t.Fatalf("Click 视图与暗房 submenu failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("像素锐利放大"); err != nil {
		t.Fatalf("Click 像素锐利放大 failed: %v", err)
	}
	if !st.Viewport.Pixelated {
		t.Fatalf("expected Pixelated=true after menu check item")
	}

	// 5. Switch darkroom backdrop via View & Darkroom submenu
	openMenu()
	if err := tt.Click("视图与暗房"); err != nil {
		t.Fatalf("Click 视图与暗房 submenu failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("极夜纯黑"); err != nil {
		t.Fatalf("Click 极夜纯黑 in backdrop submenu failed: %v", err)
	}
	if st.BgStyle != app.BgPureBlack {
		t.Fatalf("expected BgPureBlack, got %v", st.BgStyle)
	}

	// 6. Move to Trash removes current image and advances to 02_second.png
	openMenu()
	if err := tt.Click("移至回收站"); err != nil {
		t.Fatalf("Click 移至回收站 failed: %v", err)
	}
	waitReady(t, st)
	if host.trashedPath != img1 {
		t.Fatalf("expected trashedPath=%q, got %q", img1, host.trashedPath)
	}
	if filepath.Base(st.Playlist.Current()) != "02_second.png" {
		t.Fatalf("expected playlist to advance to 02_second.png after trash, got %s", st.Playlist.Current())
	}

	// 7. Close image returns cleanly to Welcome screen
	openMenu()
	if err := tt.Click("关闭图片（返回主页）"); err != nil {
		t.Fatalf("Click 关闭图片（返回主页） failed: %v", err)
	}
	tt.Frame()
	if st.HasImage() {
		t.Fatalf("expected !HasImage() after Close Image menu action")
	}
}
