package ui

import (
	"image"
	"image/color"
	"image/png"
	"math"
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

func (f *fakeHost) Minimize()                              { f.minimized++ }
func (f *fakeHost) ToggleMaximize()                        { f.maxToggle++; f.maximized = !f.maximized }
func (f *fakeHost) IsMaximized() bool                      { return f.maximized }
func (f *fakeHost) Close()                                 { f.closed++ }
func (f *fakeHost) SetAlwaysOnTop(v bool)                  { f.pinned = v }
func (f *fakeHost) SetTitle(title string)                  { f.title = title }
func (f *fakeHost) Update(fn func())                       { fn() }
func (f *fakeHost) OpenFileDialog(onPicked func([]string)) { f.openFileCalled++ }
func (f *fakeHost) OpenFolderDialog(onPicked func(string)) { f.openFolderCalled++ }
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

func TestAppUIInspectFlowAnd3WorkspaceQuickEdit(t *testing.T) {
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

	// Verify active filename title pill & clean Inspect action bar render
	for _, want := range []string{"01_moon.png", "1/2", "Fit", "1:1", "Rotate", "Edit"} {
		if !tt.HasText(want) {
			t.Fatalf("Missing top bar text %q; got texts: %v", want, tt.Texts())
		}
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

	// Test F11 Fullscreen & P Pin shortcuts
	tt.Key(0, myui.KeyF11)
	if !host.fullscreen {
		t.Fatalf("expected F11 to toggle fullscreen")
	}
	tt.Key(0, myui.KeyP)
	if !st.Pinned || !host.pinned {
		t.Fatalf("expected P shortcut to toggle Pin on")
	}

	// Test Tab Pure Canvas mode + hover exit pill
	tt.Key(0, myui.KeyTab)
	if !st.PureCanvas || tt.HasText("Fit") {
		t.Fatalf("expected PureCanvas to hide Fit pill")
	}
	tt.Move(640, 775)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("Exit Pure Canvas (Tab)"); err != nil {
		t.Fatalf("Click Pure Canvas exit pill failed: %v", err)
	}
	if st.PureCanvas {
		t.Fatalf("expected PureCanvas=false after clicking exit pill")
	}

	// Test Next image navigation via filmstrip click (`Thumb 2`)
	if err := tt.Click("Thumb 2"); err != nil {
		t.Fatalf("Click filmstrip Thumb 2 failed: %v", err)
	}
	waitReady(t, st)
	if filepath.Base(st.Playlist.Current()) != "02_stars.png" {
		t.Fatalf("expected 02_stars.png after clicking Thumb 2, got %s", st.Playlist.Current())
	}

	// Test wheel zoom activates Roaming mode + Zoom Minimap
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

	// Open Inspector drawer (I): verify Live Histogram + Oklab swatch click-to-copy
	tt.Key(0, myui.KeyI)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if tt.HasText("#38BDF8") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tt.HasText("Live RGB Histogram") || !tt.HasText("#38BDF8") {
		t.Fatalf("expected Histogram & #38BDF8 swatch in Inspector; got: %v", tt.Texts())
	}
	if err := tt.Click("#38BDF8"); err != nil {
		t.Fatalf("Click swatch #38BDF8 failed: %v", err)
	}
	if got := tt.Clipboard(); got != "#38BDF8" {
		t.Fatalf("Clipboard = %q, want #38BDF8", got)
	}

	// Press E -> enters Quick Edit on Light & Color tab with 3-workspace top switcher
	tt.Key(0, myui.KeyE)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if st.Mode != app.ModeQuickEdit || st.EditTab != app.EditTabAdjust {
		t.Fatalf("expected QuickEdit on EditTabAdjust, got mode=%v tab=%v", st.Mode, st.EditTab)
	}
	for _, want := range []string{"Crop & Geo", "Light & Color", "Annotate", "Darkroom Presets", "Silver B&W", "Exposure", "Highlights", "Shadows", "Saturation", "Save Copy"} {
		if !tt.HasText(want) {
			t.Fatalf("QuickEdit Light & Color missing %q; got: %v", want, tt.Texts())
		}
	}

	// Switch to Crop & Geo workspace tab, apply 16:9 crop & Preview Crop
	if err := tt.Click("Crop & Geo"); err != nil {
		t.Fatalf("Click Crop & Geo tab failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("16:9"); err != nil {
		t.Fatalf("Click 16:9 failed: %v", err)
	}
	if uiApp.Recipe.Crop.IsFull() {
		t.Fatalf("expected 16:9 crop on 600x600 image to crop top/bottom")
	}
	if err := tt.Click("Preview Crop"); err != nil {
		t.Fatalf("Click Preview Crop failed: %v", err)
	}
	tt.Frame()
	if !uiApp.isCropAppliedOnStage() {
		t.Fatalf("expected crop to be live-applied after clicking Preview Crop")
	}
	cw, ch := uiApp.displayedBaseSize(600, 600)
	if math.Abs(float64(cw/ch)-16.0/9.0) > 0.02 {
		t.Fatalf("expected live displayed cropped ratio ~16:9, got %.2fx%.2f", cw, ch)
	}

	// Toggle Split Compare & Hold \ Original
	if err := tt.Click("Compare"); err != nil {
		t.Fatalf("Click Compare failed: %v", err)
	}
	if !uiApp.Recipe.SplitCompare {
		t.Fatalf("expected SplitCompare=true")
	}
	tt.KeyDown(myui.KeyBackslash)
	tt.Frame()
	if !uiApp.CompareHoldActive {
		t.Fatalf("expected CompareHoldActive=true")
	}
	tt.KeyUp(myui.KeyBackslash)
	tt.Frame()

	// Reset edits
	if err := tt.Click("Reset"); err != nil {
		t.Fatalf("Click Reset failed: %v", err)
	}
	if uiApp.Recipe.IsModified() {
		t.Fatalf("expected Recipe unmodified after Reset")
	}

	// Test Ctrl+C clipboard synthesis & Save Copy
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

	// Switch to Annotate workspace tab: draw Arrow, select & Delete, Undo & Redo
	if err := tt.Click("Annotate"); err != nil {
		t.Fatalf("Click Annotate tab failed: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"Arrow", "Box", "Ellipse", "Marker", "Mosaic"} {
		if !tt.HasText(want) {
			t.Fatalf("Annotate tab missing tool %q; got: %v", want, tt.Texts())
		}
	}
	tt.Press(350, 300)
	tt.Move(600, 450)
	tt.Release(600, 450)
	tt.Frame()
	if len(uiApp.Annotations.Items) != 1 || uiApp.annotateUI.SelectedIdx != 0 {
		t.Fatalf("expected 1 selected arrow annotation, got len=%d sel=%d", len(uiApp.Annotations.Items), uiApp.annotateUI.SelectedIdx)
	}
	// Delete selected annotation with KeyDelete, then Undo with Ctrl+Z!
	tt.Key(0, myui.KeyDelete)
	tt.Frame()
	if len(uiApp.Annotations.Items) != 0 {
		t.Fatalf("expected KeyDelete to remove selected annotation")
	}
	tt.Key(myui.Cmd, myui.KeyZ)
	tt.Frame()
	if len(uiApp.Annotations.Items) != 1 {
		t.Fatalf("expected Ctrl+Z Undo to restore deleted annotation")
	}

	// Test Ctrl+K Command Palette fuzzy jump back to 01_moon.png
	tt.Key(myui.Cmd, myui.KeyK)
	tt.Frame()
	tt.Type("01_moon")
	tt.Frame()
	if err := tt.Click("01_moon.png"); err != nil {
		t.Fatalf("Click 01_moon.png in palette failed: %v", err)
	}
	waitReady(t, st)
	if filepath.Base(st.Playlist.Current()) != "01_moon.png" {
		t.Fatalf("expected jump to 01_moon.png, got %s", st.Playlist.Current())
	}
}

func TestIndependentSettingsCenterAndPersistence(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	dir := t.TempDir()
	img1 := filepath.Join(dir, "01_a.png")
	img2 := filepath.Join(dir, "02_b.png")
	writeTestPNG(t, img1, 640, 480, color.RGBA{R: 30, G: 60, B: 100, A: 255})
	writeTestPNG(t, img2, 640, 480, color.RGBA{R: 80, G: 120, B: 180, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.LoadUserSettings(cfgPath, []string{"zh-Hans-CN"})
	uiApp := NewAppUI(st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()

	// Welcome screen shows clean Hero CTAs + Settings button (zero dead buttons)
	for _, want := range []string{"aicsiy", "打开图片或直接拖入窗口", "打开文件夹", "设置"} {
		if !tt.HasText(want) {
			t.Fatalf("Welcome (ZH) missing %q; got: %v", want, tt.Texts())
		}
	}
	for _, dead := range []string{"适应", "1:1", "旋转"} {
		if tt.HasText(dead) {
			t.Fatalf("Welcome screen should not render dead button %q", dead)
		}
	}

	// Open Independent Settings Center via top-right Settings button
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("Click 设置 button failed: %v", err)
	}
	tt.Frame()
	if !st.SettingsOpen {
		t.Fatalf("expected SettingsOpen=true")
	}
	for _, cat := range []string{"外观与暗房", "看图与操控", "快编与导出", "快捷键与格式"} {
		if !tt.HasText(cat) {
			t.Fatalf("Settings Center missing category %q; got: %v", cat, tt.Texts())
		}
	}

	// Switch language to English inside Settings Center -> verifies live update + disk persistence
	if err := tt.Click("English"); err != nil {
		t.Fatalf("Click English in Settings failed: %v", err)
	}
	tt.Frame()
	if st.Lang != i18n.LangEN || !tt.HasText("Viewing & Input") {
		t.Fatalf("expected English Settings UI, got lang=%v texts=%v", st.Lang, tt.Texts())
	}

	// Switch to Viewing & Input category and set mouse wheel to Previous / Next Image
	if err := tt.Click("Viewing & Input"); err != nil {
		t.Fatalf("Click Viewing & Input failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Previous / Next Image"); err != nil {
		t.Fatalf("Click Previous / Next Image failed: %v", err)
	}

	// Verify persisted settings.json on disk
	reloaded := app.LoadSettings(cfgPath)
	if reloaded.Language != "en" || reloaded.WheelMode != app.WheelNavigate {
		t.Fatalf("expected persisted settings en + WheelNavigate, got %+v", reloaded)
	}

	// Close Settings via Esc, open folder images, verify mouse wheel now navigates images!
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if st.SettingsOpen {
		t.Fatalf("expected Esc to close Settings Center")
	}

	if err := st.OpenPath(img1); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	tt.Frame()
	tt.Wheel(500, 400, 0, 1) // wheel down -> next image!
	waitReady(t, st)
	if filepath.Base(st.Playlist.Current()) != "02_b.png" {
		t.Fatalf("expected wheel-down in WheelNavigate mode to switch to 02_b.png, got %s", st.Playlist.Current())
	}
}

func TestLiveCropAndSessionMemoryAcrossImages(t *testing.T) {
	dir := t.TempDir()
	img1 := filepath.Join(dir, "01_moon.png")
	img2 := filepath.Join(dir, "02_stars.png")
	writeTestPNG(t, img1, 1000, 1000, color.RGBA{R: 25, G: 50, B: 100, A: 255})
	writeTestPNG(t, img2, 800, 600, color.RGBA{R: 56, G: 189, B: 248, A: 255})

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

	// Enter Quick Edit, apply Silver B&W preset + 16:9 crop
	if err := tt.Click("快编"); err != nil {
		t.Fatalf("Click 快编 failed: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("银盐黑白"); err != nil {
		t.Fatalf("Click 银盐黑白 preset failed: %v", err)
	}
	if uiApp.Recipe.Saturation > -49 {
		t.Fatalf("expected Silver B&W preset to set Saturation=-50, got %.1f", uiApp.Recipe.Saturation)
	}

	if err := tt.Click("裁剪构图"); err != nil {
		t.Fatalf("Click 裁剪构图 tab failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("16:9"); err != nil {
		t.Fatalf("Click 16:9 failed: %v", err)
	}

	// Return to Inspect via 返回检视 -> crop MUST remain live on stage!
	if err := tt.Click("返回检视"); err != nil {
		t.Fatalf("Click 返回检视 failed: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if st.Mode != app.ModeInspect || !uiApp.isCropAppliedOnStage() {
		t.Fatalf("expected Inspect mode with live crop active")
	}
	cw, ch := uiApp.displayedBaseSize(1000, 1000)
	if cw != 1000 || math.Abs(float64(ch-562.5)) > 2 {
		t.Fatalf("expected cropped 1000x562.5 in Inspect mode, got %.1fx%.1f", cw, ch)
	}

	// Navigate to 02_stars.png -> clean recipe; navigate back to 01_moon.png -> edits restored!
	tt.Key(0, myui.KeyRight)
	waitReady(t, st)
	tt.Frame()
	if uiApp.Recipe.IsModified() {
		t.Fatalf("expected 02_stars.png to start unmodified")
	}

	tt.Key(0, myui.KeyLeft)
	waitReady(t, st)
	tt.Frame()
	if uiApp.Recipe.Crop.IsFull() || uiApp.Recipe.Saturation > -49 {
		t.Fatalf("expected session edits for 01_moon.png to be preserved across navigation; got %+v", uiApp.Recipe)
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
	st.EnterQuickEditTab(app.EditTabCrop)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	// 1. Drag Straighten Dial & double-click reset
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
		t.Fatalf("expected StraightenDeg > 3°, got %.2f°", uiApp.Recipe.StraightenDeg)
	}
	tt.ClickAt(dx0, dy0)
	tt.ClickAt(dx0, dy0)
	tt.Frame()
	if uiApp.Recipe.StraightenDeg != 0 {
		t.Fatalf("expected double-click dial reset to 0°, got %.2f°", uiApp.Recipe.StraightenDeg)
	}

	// 2. Flip Horizontal button
	if err := tt.Click("水平翻转"); err != nil {
		t.Fatalf("Click 水平翻转 failed: %v", err)
	}
	if !uiApp.Recipe.FlipH {
		t.Fatalf("expected FlipH=true")
	}

	// 3. Drag Crop BR corner handle & interior move
	stageW := float32(1280) - DrawerExpandedWidth
	dst := st.Viewport.DisplayRect(stageW, 800, 800, 500, st.ActiveInsets())
	brX, brY := dst.X+dst.W, dst.Y+dst.H
	tt.Press(brX-2, brY-2)
	tt.Move(brX-140, brY-90)
	tt.Release(brX-140, brY-90)
	tt.Frame()
	if uiApp.Recipe.Crop.Right > 0.88 || uiApp.Recipe.Crop.Bottom > 0.88 {
		t.Fatalf("expected BR crop drag to shrink crop, got %+v", uiApp.Recipe.Crop)
	}

	prevLeft := uiApp.Recipe.Crop.Left
	midX := dst.X + float32((uiApp.Recipe.Crop.Left+uiApp.Recipe.Crop.Right)/2)*dst.W
	midY := dst.Y + float32((uiApp.Recipe.Crop.Top+uiApp.Recipe.Crop.Bottom)/2)*dst.H
	tt.Press(midX, midY)
	tt.Move(midX+50, midY+30)
	tt.Release(midX+50, midY+30)
	tt.Frame()
	if uiApp.Recipe.Crop.Left <= prevLeft+0.02 {
		t.Fatalf("expected interior drag to move crop box, got %+v", uiApp.Recipe.Crop)
	}

	// 4. Drag Split Compare curtain from top bar toggle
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
		t.Fatalf("expected SplitPos > 0.60, got %.3f", uiApp.Recipe.SplitPos)
	}

	// 5. Switch to 光色调节 tab & drag Exposure slider
	if err := tt.Click("光色调节"); err != nil {
		t.Fatalf("Click 光色调节 tab failed: %v", err)
	}
	tt.Frame()
	slRect, ok := tt.Find("曝光")
	if !ok {
		t.Fatalf("could not locate 曝光 slider")
	}
	trackY := slRect.Y + slRect.H + 14
	trackX0 := float32(1280 - DrawerExpandedWidth + 130)
	trackX1 := float32(1280 - 36)
	tt.Press(trackX0, trackY)
	tt.Move(trackX1, trackY)
	tt.Release(trackX1, trackY)
	tt.Frame()
	if uiApp.Recipe.Exposure < 0.3 {
		t.Fatalf("expected Exposure > 0.3 after dragging slider, got %.2f", uiApp.Recipe.Exposure)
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
		tt.RightClickAt(500, 320)
		tt.Frame()
		if !uiApp.ctxMenuOpen {
			t.Fatalf("expected context menu open after right click")
		}
	}

	// 1. Open Settings Center from context menu
	openMenu()
	if err := tt.Click("设置中心..."); err != nil {
		t.Fatalf("Click 设置中心... failed: %v", err)
	}
	tt.Frame()
	if !st.SettingsOpen {
		t.Fatalf("expected SettingsOpen=true from context menu")
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	// 2. Rotate 90 CW via context menu
	openMenu()
	if err := tt.Click("顺时针旋转 90°"); err != nil {
		t.Fatalf("Click 顺时针旋转 90° failed: %v", err)
	}
	tt.Frame()
	if st.Viewport.Rotation90 != 90 {
		t.Fatalf("expected Rotation90=90, got %d", st.Viewport.Rotation90)
	}

	// 3. Reveal in Explorer & Copy Path
	openMenu()
	if err := tt.Click("在资源管理器中显示"); err != nil {
		t.Fatalf("Click 在资源管理器中显示 failed: %v", err)
	}
	if host.revealedPath != img1 {
		t.Fatalf("expected revealedPath=%q, got %q", img1, host.revealedPath)
	}

	openMenu()
	if err := tt.Click("复制文件路径"); err != nil {
		t.Fatalf("Click 复制文件路径 failed: %v", err)
	}
	if got := tt.Clipboard(); got != img1 {
		t.Fatalf("expected Clipboard=%q, got %q", img1, got)
	}

	// 4. View & Darkroom submenu -> Pure Black backdrop
	openMenu()
	if err := tt.Click("视图与暗房"); err != nil {
		t.Fatalf("Click 视图与暗房 submenu failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("极夜纯黑"); err != nil {
		t.Fatalf("Click 极夜纯黑 failed: %v", err)
	}
	if st.BgStyle != app.BgPureBlack {
		t.Fatalf("expected BgPureBlack, got %v", st.BgStyle)
	}

	// 5. Move to Trash advances to 02_second.png
	openMenu()
	if err := tt.Click("移至回收站"); err != nil {
		t.Fatalf("Click 移至回收站 failed: %v", err)
	}
	waitReady(t, st)
	if filepath.Base(st.Playlist.Current()) != "02_second.png" {
		t.Fatalf("expected 02_second.png after trash, got %s", st.Playlist.Current())
	}

	// 6. Close image returns home
	openMenu()
	if err := tt.Click("关闭图片（返回主页）"); err != nil {
		t.Fatalf("Click 关闭图片（返回主页） failed: %v", err)
	}
	tt.Frame()
	if st.HasImage() {
		t.Fatalf("expected !HasImage() after Close Image")
	}
}
