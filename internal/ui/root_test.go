package ui

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/editor"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

type fakeHost struct {
	mu               sync.Mutex
	minimized        int
	maxToggle        int
	maximized        bool
	closed           int
	alwaysOnTop      bool
	alwaysOnTopCalls int
	title            string
	pastePNG         []byte
	pasteFiles       []string
	saveDst          string
	openPaths        []string
	openFileCalled   int
	openFolderCalled int
	revealedPath     string
	trashedPath      string
	trashCount       int
	fullscreen       bool
	themeMode        app.ThemeMode
	themeDark        bool
	associated       bool
	spawnedWindows   int
	lastSpawnedPath  string
	spawnedArgs      [][]string
	saveDialogCalls  int
	cancelSaveDialog bool
}

func (f *fakeHost) Minimize()                              { f.minimized++ }
func (f *fakeHost) ToggleMaximize()                        { f.maxToggle++; f.maximized = !f.maximized }
func (f *fakeHost) IsMaximized() bool                      { return f.maximized }
func (f *fakeHost) Close()                                 { f.closed++ }
func (f *fakeHost) SetAlwaysOnTop(v bool) {
	f.mu.Lock()
	f.alwaysOnTop = v
	f.alwaysOnTopCalls++
	f.mu.Unlock()
}
func (f *fakeHost) SetTitle(title string)                  { f.title = title }
func (f *fakeHost) Update(fn func())                       { fn() }
func (f *fakeHost) OpenFileDialog(onPicked func([]string)) {
	f.openFileCalled++
	if len(f.openPaths) > 0 && onPicked != nil {
		onPicked(f.openPaths)
	}
}
func (f *fakeHost) OpenFolderDialog(onPicked func(string)) { f.openFolderCalled++ }
func (f *fakeHost) SaveFileDialog(def string, onPicked func(string)) {
	f.saveDialogCalls++
	if f.cancelSaveDialog {
		onPicked("")
		return
	}
	dst := f.saveDst
	if dst == "" {
		dst = def
	}
	onPicked(dst)
}
func (f *fakeHost) WriteClipboardImage([]byte) error { return nil }
func (f *fakeHost) ReadClipboardImageOrFiles() ([]byte, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pastePNG, f.pasteFiles
}
func (f *fakeHost) ShowInFolder(path string) { f.revealedPath = path }
func (f *fakeHost) TrashFile(path string) error {
	f.trashedPath = path
	f.trashCount++
	return nil
}
func (f *fakeHost) ToggleFullScreen()                    { f.fullscreen = !f.fullscreen }
func (f *fakeHost) IsFullScreen() bool                   { return f.fullscreen }
func (f *fakeHost) SetWindowTheme(m app.ThemeMode, dark bool) { f.themeMode = m; f.themeDark = dark }
func (f *fakeHost) IsFileAssociated() bool   { return f.associated }
func (f *fakeHost) RegisterFileAssociations() error {
	f.associated = true
	return nil
}
func (f *fakeHost) UnregisterFileAssociations() error {
	f.associated = false
	return nil
}
func (f *fakeHost) SpawnNewWindow(paths ...string) error {
	f.spawnedWindows++
	if len(paths) > 0 {
		f.lastSpawnedPath = paths[0]
		f.spawnedArgs = append(f.spawnedArgs, append([]string(nil), paths...))
	} else {
		f.lastSpawnedPath = ""
		f.spawnedArgs = append(f.spawnedArgs, nil)
	}
	return nil
}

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

func makePNGBytes(w, h int, c color.RGBA) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func waitReady(t testing.TB, st *app.State) {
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

func TestAlwaysVisibleWindowControlsDualRotateAndBlueprintQuickEdit(t *testing.T) {
	t.Setenv("AICSIY_LOOK", "windows")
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

	// 1. Window controls [Minimize | Maximize | Close] are ALWAYS visible immediately WITHOUT hovering!
	if err := tt.Click("Minimize"); err != nil {
		t.Fatalf("Click always-visible Minimize failed without prior hover: %v", err)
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

	// 2. Main Inspect bottom dock has BOTH CW and CCW icon rotate buttons (moved down from top bar!)
	cwRect, foundCW := tt.Find("Rotate Right (R)")
	if !foundCW || cwRect.Y < 700 {
		t.Fatalf("expected CW rotate button to live in bottom dock (Y>=700), found=%v rect=%+v", foundCW, cwRect)
	}
	if err := tt.Click("Rotate Right (R)"); err != nil {
		t.Fatalf("Click CW rotate icon button failed: %v", err)
	}
	if st.Viewport.Rotation90 != 90 {
		t.Fatalf("expected Rotation90=90 after CW click, got %d", st.Viewport.Rotation90)
	}
	if err := tt.Click("Rotate Left (Shift+R)"); err != nil {
		t.Fatalf("Click CCW rotate icon button failed: %v", err)
	}
	if st.Viewport.Rotation90 != 0 {
		t.Fatalf("expected Rotation90=0 after CCW click, got %d", st.Viewport.Rotation90)
	}

	// 3. Pure Canvas mode hides chrome at rest and reveals on hover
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

	// 4. Default ShowFilmstrip is false -> toggle Filmstrip via bottom dock button (marks FilmstripCustomized) & switch to 02_stars.png
	if st.Settings.ShowFilmstrip {
		t.Fatalf("expected ShowFilmstrip=false by default")
	}
	st.Settings.FilmstripCustomized = false
	if err := tt.Click(uiApp.tipSC(uiApp.tr().FilmstripTip, app.ShortcutFilmstrip)); err != nil {
		t.Fatalf("Click bottom dock filmstrip toggle failed: %v", err)
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if !st.Settings.ShowFilmstrip || !st.Settings.FilmstripCustomized {
		t.Fatalf("expected clicking toggle-filmstrip to enable ShowFilmstrip and set FilmstripCustomized: show=%v cust=%v",
			st.Settings.ShowFilmstrip, st.Settings.FilmstripCustomized)
	}
	if err := tt.Click("Thumb 2"); err != nil {
		t.Fatalf("Click filmstrip Thumb 2 failed: %v", err)
	}
	waitReady(t, st)
	tt.Frame()

	// 5. Press E -> morphs in place into Quick Edit (EditTabAdjust by default — does NOT auto-trigger Crop!):
	tt.Key(0, myui.KeyE)
	tt.Frame()
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	if st.Mode != app.ModeQuickEdit || st.CropActive || st.EditTab != app.EditTabAdjust {
		t.Fatalf("expected ModeQuickEdit in EditTabAdjust (CropActive=false), got mode=%v crop=%v tab=%v", st.Mode, st.CropActive, st.EditTab)
	}
	if _, dialOnAdjust := tt.Find("Straighten Dial"); dialOnAdjust {
		t.Fatalf("Straighten Dial must NOT clutter the stage before entering Crop tab")
	}
	for _, want := range []string{"Adjust", "Crop", "Annotate", "Rotate CCW", "Rotate CW", "Compare", "Presets", "Light", "Sliders", "Curve", "Exposure", "Color", "Global", "HSL", "Tint", "Vibrance", "Detail", "Vignette", "Save"} {
		if !tt.HasText(want) {
			t.Fatalf("Quick Edit Adjust tab missing %q; got: %v", want, tt.Texts())
		}
	}

	// Switch to Crop tab via fixed sidebar switcher -> Straighten Dial + Aspect + Rotate/Flip appear!
	if err := tt.Click("Crop"); err != nil {
		t.Fatalf("Click Crop tab failed: %v", err)
	}
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	if !st.CropActive || st.EditTab != app.EditTabCrop {
		t.Fatalf("expected CropActive=true in EditTabCrop")
	}
	dialRect, ok := tt.Find("Straighten Dial")
	if !ok {
		t.Fatalf("Straighten Dial not found in Crop tab")
	}
	if dialRect.Y < 800-editBottomBarHeight-1 || dialRect.Y+dialRect.H > 800.5 {
		t.Fatalf("Horizontal Vernier Straighten Ruler must sit cleanly inside the %.0fpx frameless Crop bottom strip, got %+v", editBottomBarHeight, dialRect)
	}
	if dialRect.W < 200 || dialRect.W > 320 || dialRect.H < 40 || dialRect.H > 48 {
		t.Fatalf("expected cylindrical tick wheel (W in [200..320], H in [40..48]), got W=%.1f H=%.1f", dialRect.W, dialRect.H)
	}
	stageW := float32(1280) - DrawerExpandedWidth
	dialCenterX := dialRect.X + dialRect.W*0.5
	if math.Abs(float64(dialCenterX-stageW*0.5)) > 0.5 {
		t.Fatalf("expected Straighten Dial centered strictly on stage/image centerline %.2f, got %.2f", stageW*0.5, dialCenterX)
	}

	// Scrub mechanical wheel LEFT -> 1:1 rigid wheel rotation increases StraightenDeg > 0!
	dialCX := dialRect.X + dialRect.W*0.5
	dialCY := dialRect.Y + dialRect.H*0.45
	tt.Press(dialCX, dialCY)
	tt.Move(dialCX-50, dialCY)
	tt.Release(dialCX-50, dialCY)
	tt.Frame()
	if uiApp.Recipe.StraightenDeg <= 1.0 {
		t.Fatalf("expected dragging mechanical wheel left to rotate wheel & increase StraightenDeg > 1.0, got %.2f", uiApp.Recipe.StraightenDeg)
	}
	// Double-click dial resets to 0.0°
	tt.ClickAt(dialCX, dialCY)
	tt.ClickAt(dialCX, dialCY)
	tt.Advance(180 * time.Millisecond)
	tt.Frame()
	if math.Abs(uiApp.Recipe.StraightenDeg) > 0.01 {
		t.Fatalf("expected double-clicking mechanical wheel to reset StraightenDeg=0, got %.2f", uiApp.Recipe.StraightenDeg)
	}

	// 6. Click [Rotate CW] & [Rotate CCW] buttons!
	if err := tt.Click("Rotate CW"); err != nil {
		t.Fatalf("Click Quick Edit Rotate CW button failed: %v", err)
	}
	tt.Frame()
	if st.Viewport.Rotation90 != 90 {
		t.Fatalf("expected Rotation90=90 after Quick Edit Rotate CW, got %d", st.Viewport.Rotation90)
	}
	if err := tt.Click("Rotate CCW"); err != nil {
		t.Fatalf("Click Quick Edit Rotate CCW button failed: %v", err)
	}
	tt.Frame()
	if st.Viewport.Rotation90 != 0 {
		t.Fatalf("expected Rotation90=0 after Quick Edit Rotate CCW, got %d", st.Viewport.Rotation90)
	}

	// 7. Select 16:9 Aspect (pending preview only) -> click [Apply Crop] -> commits crop while staying in Crop tab!
	if err := tt.Click("16:9"); err != nil {
		t.Fatalf("Click 16:9 failed: %v", err)
	}
	tt.Frame()
	if !uiApp.Recipe.Crop.IsFull() || !uiApp.hasPendingCrop() {
		t.Fatalf("selecting 16:9 must create pending crop without mutating Recipe.Crop until Apply Crop: crop=%+v pending=%v", uiApp.Recipe.Crop, uiApp.hasPendingCrop())
	}
	if err := tt.Click("Apply Crop"); err != nil {
		t.Fatalf("Click Apply Crop button failed: %v", err)
	}
	tt.Frame()
	if !st.CropActive || st.EditTab != app.EditTabCrop {
		t.Fatalf("clicking Apply Crop must keep user in Crop tab: cropActive=%v tab=%v", st.CropActive, st.EditTab)
	}
	if uiApp.Recipe.Crop.IsFull() || uiApp.hasPendingCrop() {
		t.Fatalf("clicking Apply Crop failed to commit crop and clear pending flag: crop=%+v pending=%v", uiApp.Recipe.Crop, uiApp.hasPendingCrop())
	}
	cw, ch := uiApp.displayedBaseSize(600, 600)
	if math.Abs(float64(cw/ch)-16.0/9.0) > 0.02 {
		t.Fatalf("expected live displayed cropped ratio ~16:9, got %.2fx%.2f", cw, ch)
	}

	// 8. Click [Annotate] tab in sidebar -> switches into Annotation tab with unified Save footer!
	if err := tt.Click("Annotate"); err != nil {
		t.Fatalf("Click Annotate tab failed: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if st.Mode != app.ModeAnnotate || st.CropActive {
		t.Fatalf("clicking Annotate tab failed to enter ModeAnnotate: Mode=%v CropActive=%v", st.Mode, st.CropActive)
	}
	if _, dialStillVisible := tt.Find("Straighten Dial"); dialStillVisible {
		t.Fatalf("expected Straighten Dial to be hidden in ModeAnnotate")
	}
	if tt.HasText("Canvas Zoom & Pan") {
		t.Fatalf("expected duplicate Canvas Zoom & Pan section to be removed from Annotate sidebar")
	}
	for _, want := range []string{"Adjust", "Crop", "Annotate", "Ink Color", "Stroke Size", "Annotations", "Save", "View"} {
		if !tt.HasText(want) {
			t.Fatalf("Unified Annotation tab missing %q; got: %v", want, tt.Texts())
		}
	}

	// Touchpad two-finger scroll in Fit must NOT zoom any more (pinch is the touchpad zoom gesture)
	tt.Scroll(450, 350, 0, -30)
	tt.Frame()
	if !st.Viewport.FitMode {
		t.Fatalf("expected touchpad two-finger scroll in Fit NOT to zoom the Annotation Workspace")
	}
	// Verify live touchpad pinch zoom inside Annotation Workspace!
	tt.Pinch(450, 350, 1.25)
	tt.Pinch(450, 350, 1.25)
	tt.Frame()
	if st.Viewport.FitMode {
		t.Fatalf("expected pinch inside Annotation Workspace to zoom in (FitMode=false)")
	}

	// Pan zoomed canvas using Select / Pan tool on empty canvas, then reset to Fit for predictable drawing coords
	if err := tt.Click("Select / Pan"); err != nil {
		t.Fatalf("Click Select / Pan tool failed: %v", err)
	}
	prevOffX := st.Viewport.OffsetX
	tt.Press(450, 350)
	tt.Move(510, 350)
	tt.Release(510, 350)
	tt.Frame()
	if math.Abs(float64(st.Viewport.OffsetX-prevOffX)) < 5 {
		t.Fatalf("expected dragging empty canvas with Select / Pan tool while zoomed to pan viewport")
	}
	pctLbl := fmt.Sprintf("%d%%", st.Viewport.Percent(st.StageW, st.StageH, 600, 400, st.ActiveInsets()))
	if err := tt.Click(pctLbl); err != nil {
		t.Fatalf("Click zoom pill %q in Annotation Workspace failed: %v", pctLbl, err)
	}
	tt.Frame()
	if err := tt.Click("Fit"); err != nil {
		t.Fatalf("Click Fit in Annotation Workspace zoom dropdown failed: %v", err)
	}
	tt.Frame()

	// Place two Step Counter badges (①, ②) with 1 click each!
	if err := tt.Click("Step Counter"); err != nil {
		t.Fatalf("Click Step Counter tool failed: %v", err)
	}
	tt.ClickAt(420, 320)
	tt.ClickAt(520, 380)
	tt.Frame()
	if len(uiApp.Annotations.Items) != 2 || uiApp.Annotations.Items[0].StepNum != 1 || uiApp.Annotations.Items[1].StepNum != 2 {
		t.Fatalf("expected Step Counter 1 & 2, got %+v", uiApp.Annotations.Items)
	}

	// Place an inline Text annotation & switch its TextStyle / TextFont via the Right Sidebar!
	if err := tt.Click("Text"); err != nil {
		t.Fatalf("Click Text tool failed: %v", err)
	}
	tt.ClickAt(380, 440)
	tt.Frame()
	if !uiApp.annotateUI.EditingText {
		t.Fatalf("expected EditingText=true after clicking canvas with Text tool")
	}
	tt.Type("Focus Here")
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if len(uiApp.Annotations.Items) != 3 || uiApp.Annotations.Items[2].Text != "Focus Here" {
		t.Fatalf("expected committed text annotation 'Focus Here', got %+v", uiApp.Annotations.Items)
	}
	if err := tt.Click("Solid"); err != nil {
		t.Fatalf("Click TextStyle Solid in right sidebar failed: %v", err)
	}
	if err := tt.Click("System Default"); err != nil {
		t.Fatalf("Click searchable Font Picker button in right sidebar failed: %v", err)
	}
	tt.Frame()
	tt.Type("Georgia")
	tt.Frame()
	if err := tt.Click("Georgia"); err != nil {
		t.Fatalf("Click Georgia in searchable Font Picker failed: %v", err)
	}
	tt.Frame()
	if uiApp.Annotations.Items[2].TextStyle != editor.TextStyleSolid || uiApp.Annotations.Items[2].TextFontFamily() != "Georgia" {
		t.Fatalf("expected right sidebar to update text style=Solid font=Georgia, got %+v", uiApp.Annotations.Items[2])
	}

	// Draw a straight Line annotation
	if err := tt.Click("Line"); err != nil {
		t.Fatalf("Click Line tool failed: %v", err)
	}
	tt.Press(340, 280)
	tt.Move(580, 280)
	tt.Release(580, 280)
	tt.Frame()
	if len(uiApp.Annotations.Items) != 4 || uiApp.Annotations.Items[3].Kind != editor.AnnotateLine {
		t.Fatalf("expected 4th annotation to be AnnotateLine, got %+v", uiApp.Annotations.Items)
	}

	// Delete selected Line with KeyDelete, then Undo with Ctrl+Z
	tt.Key(0, myui.KeyDelete)
	tt.Frame()
	if len(uiApp.Annotations.Items) != 3 {
		t.Fatalf("expected KeyDelete to delete selected Line")
	}
	tt.Key(myui.Cmd, myui.KeyZ)
	tt.Frame()
	if len(uiApp.Annotations.Items) != 4 {
		t.Fatalf("expected Ctrl+Z to restore Line")
	}

	// Switch directly from Annotate tab to Adjust tab via sidebar [Adjust], then click [Compare]!
	if err := tt.Click("Adjust"); err != nil {
		t.Fatalf("Click Adjust tab from Annotate failed: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if st.Mode != app.ModeQuickEdit || st.CropActive {
		t.Fatalf("expected clicking Adjust tab to switch to ModeQuickEdit Adjust, got mode=%v crop=%v", st.Mode, st.CropActive)
	}
	if err := tt.Click("Compare"); err != nil {
		t.Fatalf("Click Quick Edit Compare icon button failed: %v", err)
	}
	tt.Frame()
	if !uiApp.Recipe.SplitCompare || !tt.HasText("Original") {
		t.Fatalf("clicking Compare icon failed to activate SplitCompare (SplitCompare=%v)", uiApp.Recipe.SplitCompare)
	}
	tt.Press(490, 360)
	tt.Move(340, 360)
	tt.Release(340, 360)
	tt.Frame()
	if uiApp.Recipe.SplitPos >= 0.45 {
		t.Fatalf("expected dragging Split Compare curtain left to reduce SplitPos < 0.45, got %.2f", uiApp.Recipe.SplitPos)
	}
}

func TestDarkAcrylicDefaultPasteClipboardAndSettingsCenter(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	t.Cleanup(app.FlushPendingSettings)
	host := &fakeHost{
		pastePNG: makePNGBytes(320, 240, color.RGBA{R: 40, G: 160, B: 220, A: 255}),
	}
	st := app.NewState(host)
	st.LoadUserSettings(cfgPath, []string{"zh-Hans-CN"})
	uiApp := NewAppUI(st)

	if st.ThemeMode != app.ThemeSystem || host.themeMode != app.ThemeSystem || !host.themeDark {
		t.Fatalf("expected default ThemeSystem (dark=true), got theme=%v hostMode=%v dark=%v", st.ThemeMode, host.themeMode, host.themeDark)
	}

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()

	// Open Settings Center (defaults to General), switch to Appearance and verify removed Mica/Ambient styles are GONE & all 3 theme modes are present
	if err := tt.Click(uiApp.tipSC(uiApp.tr().SettingsTip, app.ShortcutSettings)); err != nil {
		t.Fatalf("Click top-right Settings gear failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("外观"); err != nil {
		t.Fatalf("Click Settings category 外观 failed: %v", err)
	}
	tt.Frame()
	if tt.HasText("系统云母") || tt.HasText("氛围流光") || tt.HasText("透明棋盘格") || tt.HasText("画廊白卡") || tt.HasText("亚克力浓淡") {
		t.Fatalf("Removed Mica/Ambient styles must not appear in Settings!")
	}
	for _, want := range []string{"跟随系统", "深色", "浅色", "透明区域棋盘格"} {
		if !tt.HasText(want) {
			t.Fatalf("Settings missing theme option %q; got: %v", want, tt.Texts())
		}
	}

	// Switch across all 6 Settings categories smoothly
	for _, cat := range []string{"通用", "看图", "导出", "快捷键", "关于", "外观"} {
		if err := tt.Click(cat); err != nil {
			t.Fatalf("Click Settings category %q failed: %v", cat, err)
		}
		tt.Advance(180 * time.Millisecond)
		tt.Frame()
	}
	// Switch to Light (浅色) -> theme updates live and persists!
	if err := tt.Click("浅色"); err != nil {
		t.Fatalf("Click 浅色 failed: %v", err)
	}
	if st.ThemeMode != app.ThemeLight || host.themeMode != app.ThemeLight || host.themeDark {
		t.Fatalf("expected ThemeLight (dark=false), got mode=%v hostMode=%v dark=%v", st.ThemeMode, host.themeMode, host.themeDark)
	}
	// Switch to Dark (深色) -> theme updates live!
	if err := tt.Click("深色"); err != nil {
		t.Fatalf("Click 深色 failed: %v", err)
	}
	if st.ThemeMode != app.ThemeDark || host.themeMode != app.ThemeDark || !host.themeDark {
		t.Fatalf("expected ThemeDark (dark=true), got mode=%v hostMode=%v dark=%v", st.ThemeMode, host.themeMode, host.themeDark)
	}

	// Close Settings & press Ctrl+V to paste image directly from Windows clipboard!
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	tt.Key(myui.Cmd, myui.KeyV)
	waitReady(t, st)
	tt.Frame()
	if !st.HasImage() {
		t.Fatalf("expected Ctrl+V to open pasted clipboard PNG!")
	}
}

func TestCrop9ZonePointerDraggingAndDial(t *testing.T) {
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
	st.EnterQuickEdit(false)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if st.CropActive {
		t.Fatalf("entering Quick Edit must NOT auto-trigger CropActive")
	}
	if err := tt.Click("裁剪"); err != nil {
		t.Fatalf("Click 裁剪 tab failed: %v", err)
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()

	// 1. Drag Straighten Dial & double-click reset
	dialRect, ok := tt.Find("Straighten Dial")
	if !ok {
		t.Fatalf("could not locate Straighten Dial")
	}
	dx0, dy0 := dialRect.X+dialRect.W/2, dialRect.Y+dialRect.H*0.55
	// Dragging mechanical wheel LEFT rotates +5°/+10° under top pointer (> +3°); dragging RIGHT (< -3°)
	tt.Press(dx0, dy0)
	tt.Move(dx0-70, dy0)
	tt.Release(dx0-70, dy0)
	tt.Frame()
	if uiApp.Recipe.StraightenDeg < 3.0 {
		t.Fatalf("expected dragging wheel left to give StraightenDeg > 3°, got %.2f°", uiApp.Recipe.StraightenDeg)
	}
	tt.Advance(600 * time.Millisecond)
	tt.Press(dx0, dy0)
	tt.Move(dx0+140, dy0)
	tt.Release(dx0+140, dy0)
	tt.Frame()
	if uiApp.Recipe.StraightenDeg > -3.0 {
		t.Fatalf("expected dragging wheel right to give StraightenDeg < -3°, got %.2f°", uiApp.Recipe.StraightenDeg)
	}
	tt.Advance(600 * time.Millisecond)
	tt.ClickAt(dx0, dy0)
	tt.ClickAt(dx0, dy0)
	tt.Frame()
	if uiApp.Recipe.StraightenDeg != 0 {
		t.Fatalf("expected double-click dial reset to 0°, got %.2f°", uiApp.Recipe.StraightenDeg)
	}

	// 2. Drag Crop BR corner zone (`crop-hit-br`) & interior move zone (`crop-hit-move`) updates draft crop until 应用裁剪
	stageW := float32(1280) - DrawerExpandedWidth
	dst := st.Viewport.DisplayRect(stageW, 800, 800, 500, st.ActiveInsets())
	brX, brY := dst.X+dst.W, dst.Y+dst.H
	tt.Press(brX-2, brY-2)
	tt.Move(brX-140, brY-90)
	tt.Release(brX-140, brY-90)
	tt.Frame()
	draft := uiApp.effectiveDraftCrop()
	if draft.Right > 0.88 || draft.Bottom > 0.88 || !uiApp.Recipe.Crop.IsFull() {
		t.Fatalf("expected BR crop drag to shrink draft while Recipe.Crop remains unapplied: draft=%+v crop=%+v", draft, uiApp.Recipe.Crop)
	}

	prevLeft := draft.Left
	midX := dst.X + float32((draft.Left+draft.Right)/2)*dst.W
	midY := dst.Y + float32((draft.Top+draft.Bottom)/2)*dst.H
	tt.Press(midX, midY)
	tt.Move(midX+50, midY+30)
	tt.Release(midX+50, midY+30)
	tt.Frame()
	draft = uiApp.effectiveDraftCrop()
	if draft.Left <= prevLeft+0.02 || !uiApp.Recipe.Crop.IsFull() {
		t.Fatalf("expected interior drag to move draft crop box: draft=%+v crop=%+v", draft, uiApp.Recipe.Crop)
	}

	// 3. Click [应用裁剪] (stays in Crop & commits) -> switch to [调色] tab -> click bottom [对比] button & drag Split Compare curtain
	if err := tt.Click("应用裁剪"); err != nil {
		t.Fatalf("Click 应用裁剪 failed: %v", err)
	}
	tt.Frame()
	if !st.CropActive || uiApp.Recipe.Crop.IsFull() || uiApp.hasPendingCrop() {
		t.Fatalf("expected 应用裁剪 to stay in Crop tab and commit crop: active=%v crop=%+v pending=%v", st.CropActive, uiApp.Recipe.Crop, uiApp.hasPendingCrop())
	}
	if err := tt.Click("调色"); err != nil {
		t.Fatalf("Click 调色 tab failed: %v", err)
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("对比"); err != nil {
		t.Fatalf("Click bottom 对比 button failed: %v", err)
	}
	tt.Frame()
	cwAdj, chAdj := uiApp.displayedBaseSize(800, 500)
	adjDst := st.Viewport.DisplayRect(stageW, 800, cwAdj, chAdj, st.ActiveInsets())
	splitX := adjDst.X + adjDst.W*0.5
	splitY := adjDst.Y + adjDst.H*0.5
	tt.Press(splitX, splitY)
	tt.Move(splitX+120, splitY)
	tt.Release(splitX+120, splitY)
	tt.Frame()
	if uiApp.Recipe.SplitPos < 0.60 {
		t.Fatalf("expected SplitPos > 0.60, got %.3f", uiApp.Recipe.SplitPos)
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

	// 1. Rotate CW & CCW via redesigned Transform submenu
	openMenu()
	// Ensure streamlined menu exposes Save As... and omits removed Compare/Move bloat
	if !tt.HasText("另存为...") {
		t.Fatalf("expected redesigned context menu to include 另存为..., got: %v", tt.Texts())
	}
	if tt.HasText("移动到文件夹...") || tt.HasText("双图同步对比") {
		t.Fatalf("removed file-manager/compare entries should not appear in context menu: %v", tt.Texts())
	}
	if err := tt.Click("旋转与翻转"); err != nil {
		t.Fatalf("Click 旋转与翻转 submenu failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("顺时针旋转 90°"); err != nil {
		t.Fatalf("Click 顺时针旋转 90° failed: %v", err)
	}
	tt.Frame()
	if st.Viewport.Rotation90 != 90 {
		t.Fatalf("expected Rotation90=90, got %d", st.Viewport.Rotation90)
	}

	openMenu()
	if err := tt.Click("旋转与翻转"); err != nil {
		t.Fatalf("Click 旋转与翻转 submenu failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("逆时针旋转 90°"); err != nil {
		t.Fatalf("Click 逆时针旋转 90° failed: %v", err)
	}
	tt.Frame()
	if st.Viewport.Rotation90 != 0 {
		t.Fatalf("expected Rotation90=0, got %d", st.Viewport.Rotation90)
	}

	// 2. View & Theme submenu -> Appearance Theme -> Light
	openMenu()
	if err := tt.Click("视图与主题"); err != nil {
		t.Fatalf("Click 视图与主题 submenu failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("外观主题"); err != nil {
		t.Fatalf("Click 外观主题 submenu failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("浅色"); err != nil {
		t.Fatalf("Click 浅色 failed: %v", err)
	}
	if st.ThemeMode != app.ThemeLight {
		t.Fatalf("expected ThemeLight, got %v", st.ThemeMode)
	}

	// 3. Move to Trash opens ConfirmDelete modal by default; Enter confirms and advances to 02_second.png
	openMenu()
	trashLabel := uiApp.tr().MenuMoveToTrash
	if err := tt.Click(trashLabel); err != nil {
		t.Fatalf("Click %s failed: %v", trashLabel, err)
	}
	tt.Frame()
	if !uiApp.confirmDeleteOpen {
		t.Fatalf("expected confirmDeleteOpen after clicking %s with default ConfirmDelete=true", trashLabel)
	}
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	waitReady(t, st)
	if filepath.Base(st.Playlist.Current()) != "02_second.png" {
		t.Fatalf("expected 02_second.png after confirmed trash, got %s", st.Playlist.Current())
	}
}

func TestInspectorBentoHierarchyConciseSettingsAndZoomedCropAlignment(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "anime_scene.png")
	writeTestPNG(t, imgPath, 2000, 1428, color.RGBA{R: 130, G: 185, B: 235, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	uiApp := NewAppUI(st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()

	// 1. Welcome renders top-left brand capsule + 3 large horizontal Liquid Glass actions (no phonetic badge or Start/Recent clutter)
	for _, want := range []string{"aicsiy", emptyStateHint(i18n.LangZH)} {
		if !tt.HasText(want) {
			t.Fatalf("Welcome screen missing %q; got: %v", want, tt.Texts())
		}
	}
	if tt.HasText("/ˈaɪ.siː/") || tt.HasText("启动") || tt.HasText("最近") {
		t.Fatalf("Welcome screen should omit redundant badges/sections; got: %v", tt.Texts())
	}

	// 2. Open image & expand Inspector -> verify structured 2x2 Bento Grid & ZERO "·" in Inspector texts
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	st.SidebarOpen = true
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	for _, want := range []string{"图像规格", "分辨率", "2000 × 1428", "格式", "PNG", "文件大小", "色彩空间", "sRGB", "文件位置"} {
		if !tt.HasText(want) {
			t.Fatalf("Inspector Bento Grid missing %q; got: %v", want, tt.Texts())
		}
	}
	for _, txt := range tt.Texts() {
		if txt == "PNG · 309 KB" || txt == "sRGB · 8-bit" {
			t.Fatalf("Inspector should never render middle-dot joined strings, found %q", txt)
		}
	}

	// 3. Open concise translucent Settings -> verify version badge moved OUT of nav rail into About tab ("关于软件")
	st.SettingsOpen = true
	tt.Frame()
	if tt.HasText("v0.8.0") || tt.HasText(app.VersionTag) {
		t.Fatalf("Settings nav rail should not render version badge outside About tab; got: %v", tt.Texts())
	}
	for _, forbidden := range []string{
		"aicsiy · v0.7.0",
		"自定义暗色亚克力外观、看图操控、Windows 系统集成与导出偏好",
		"即时切换界面、右键菜单与系统文件对话框语言",
	} {
		if tt.HasText(forbidden) {
			t.Fatalf("Concise Settings must NOT render redundant text %q", forbidden)
		}
	}
	if err := tt.Click("关于"); err != nil {
		t.Fatalf("Settings missing '关于' category: %v; got: %v", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText(app.VersionTag) {
		t.Fatalf("Settings About page missing %q; got: %v", app.VersionTag, tt.Texts())
	}
	st.SettingsCat = app.SettingsAppearance
	st.SettingsOpen = false
	tt.Frame()

	// 4. Enter Quick Edit, switch to Crop tab, zoom BELOW Fit and ABOVE Fit -> verify crop overlay never overhangs or drifts!
	st.EnterQuickEdit(false)
	tt.Frame()
	if err := tt.Click("裁剪"); err != nil {
		t.Fatalf("Click 裁剪 tab failed: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	stageW := float32(1280) - DrawerExpandedWidth
	insets := st.ActiveInsets()
	cx, cy := app.AnchorCenter(stageW, 800, insets)

	// Zoom OUT slightly below Fit -> must stay centered (OffsetX==0, OffsetY==0), zero downward drift!
	st.Viewport.ZoomAt(cx, cy, stageW, 800, 2000, 1428, 0.85, insets)
	tt.Frame()
	if math.Abs(float64(st.Viewport.OffsetY)) > 0.5 || math.Abs(float64(st.Viewport.OffsetX)) > 0.5 {
		t.Fatalf("Zoomed-out non-roaming Quick Edit image drifted: Offset=(%.2f, %.2f)", st.Viewport.OffsetX, st.Viewport.OffsetY)
	}
	dstSmall := st.Viewport.DisplayRect(stageW, 800, 2000, 1428, insets)
	if dstSmall.Y+dstSmall.H > 800-insets.Bottom+0.5 {
		t.Fatalf("Zoomed-out image bottom %.1f exceeded safe bottom %.1f", dstSmall.Y+dstSmall.H, 800-insets.Bottom)
	}

	// Zoom IN past Fit (roaming) -> crop overlay renders & stays clamped inside stage bounds!
	st.Viewport.ZoomAt(cx, cy, stageW, 800, 2000, 1428, 2.2, insets)
	tt.Frame()
	if st.Viewport.FitMode {
		t.Fatalf("expected FitMode=false after zooming in")
	}
	if !tt.HasText("2000 × 1428") {
		t.Fatalf("expected Quick Edit aspect pill to show clean '2000 × 1428' without leading middle dot")
	}
}

func TestDialExactImageCenterlineAndSaveConfirmationFlows(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "portrait_test.png")
	writeTestPNG(t, imgPath, 800, 500, color.RGBA{R: 60, G: 110, B: 170, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	uiApp := NewAppUI(st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()

	// 1. Welcome renders top-left brand capsule & 3 horizontal Liquid Glass actions without legacy format wall or Start/Recent columns
	for _, want := range []string{"aicsiy", emptyStateHint(i18n.LangZH)} {
		if !tt.HasText(want) {
			t.Fatalf("Welcome stage missing %q; got: %v", want, tt.Texts())
		}
	}
	if tt.HasText("PNG / JPG / WebP") || tt.HasText("启动") || tt.HasText("最近") {
		t.Fatalf("Redesigned Welcome stage must not render legacy format wall or Start/Recent sections")
	}

	// 2. Open image & enter Quick Edit -> switch to Crop tab -> verify Straighten Dial aligns strictly on the image's horizontal centerline!
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	st.EnterQuickEdit(false)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if st.CropActive {
		t.Fatalf("Quick Edit entry must not auto-trigger CropActive")
	}
	if err := tt.Click("裁剪"); err != nil {
		t.Fatalf("Click 裁剪 tab failed: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	stageW := float32(1280) - DrawerExpandedWidth
	dispRect := st.Viewport.DisplayRect(stageW, 800, 800, 500, st.ActiveInsets())
	dialRect, ok := tt.Find("Straighten Dial")
	if !ok {
		t.Fatalf("Straighten Dial not found")
	}
	imgCenterX := dispRect.X + dispRect.W*0.5
	dialCenterX := dialRect.X + dialRect.W*0.5
	if math.Abs(float64(dialCenterX-imgCenterX)) > 0.5 {
		t.Fatalf("Straighten Dial center %.2f must match image horizontal centerline %.2f", dialCenterX, imgCenterX)
	}

	// 3. Unmodified Exit: clicking "看图" in the workspace mode switcher exits immediately with zero modal friction
	if err := tt.Click("看图"); err != nil {
		t.Fatalf("Click 看图 mode segment failed: %v", err)
	}
	tt.Frame()
	if st.Mode != app.ModeInspect || uiApp.savePrompt != savePromptNone {
		t.Fatalf("expected unmodified switch to View to exit directly to ModeInspect, mode=%v prompt=%v", st.Mode, uiApp.savePrompt)
	}

	// 4. Modified Exit -> Cancel keeps edits, then Esc -> "不保存" discards edits & exits
	st.EnterQuickEdit(false)
	tt.Frame()
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	uiApp.Recipe.Exposure = 0.75
	tt.Frame()

	if err := tt.Click("看图"); err != nil {
		t.Fatalf("Click 看图 while modified failed: %v", err)
	}
	tt.Frame()
	if uiApp.savePrompt != savePromptExit {
		t.Fatalf("expected savePromptExit when finishing with unsaved edits")
	}
	for _, want := range []string{"保存到此图片", "另存为...", "不保存", "取消"} {
		if !tt.HasText(want) {
			t.Fatalf("Save confirmation modal missing %q; got: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("Click 取消 failed: %v", err)
	}
	tt.Frame()
	if st.Mode != app.ModeQuickEdit || uiApp.savePrompt != savePromptNone || math.Abs(uiApp.Recipe.Exposure-0.75) > 0.001 {
		t.Fatalf("Cancel must keep user in Quick Edit with edits preserved")
	}

	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if uiApp.savePrompt != savePromptExit {
		t.Fatalf("expected Esc in dirty Quick Edit to open save confirmation modal")
	}
	if err := tt.Click("不保存"); err != nil {
		t.Fatalf("Click 不保存 failed: %v", err)
	}
	tt.Frame()
	if st.Mode != app.ModeInspect || uiApp.Recipe.Exposure != 0 {
		t.Fatalf("expected Don't Save to discard Exposure and return to ModeInspect, mode=%v exp=%.2f", st.Mode, uiApp.Recipe.Exposure)
	}

	// 5. Right-Sidebar "保存" button -> "另存为..." exports new file and returns cleanly to ModeInspect
	st.EnterQuickEdit(false)
	tt.Frame()
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	uiApp.Recipe.Warmth = 25
	copyPath := filepath.Join(dir, "exported_copy.png")
	host.saveDst = copyPath
	tt.Frame()

	if err := tt.Click("保存"); err != nil {
		t.Fatalf("Click right-sidebar 保存 failed: %v", err)
	}
	tt.Frame()
	if uiApp.savePrompt != savePromptSidebar {
		t.Fatalf("expected savePromptSidebar after clicking sidebar 保存")
	}
	if err := tt.Click("另存为..."); err != nil {
		t.Fatalf("Click 另存为... failed: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if info, err := os.Stat(copyPath); err == nil && info.Size() > 0 && st.Mode == app.ModeInspect && uiApp.Recipe.Warmth == 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	tt.Frame()
	if st.Mode != app.ModeInspect || uiApp.Recipe.Warmth != 0 {
		t.Fatalf("expected Save As to finish editing cleanly, mode=%v warmth=%.1f", st.Mode, uiApp.Recipe.Warmth)
	}
	if info, err := os.Stat(copyPath); err != nil || info.Size() == 0 {
		t.Fatalf("expected Save As to write %s cleanly, err=%v", copyPath, err)
	}

	// 6. Done -> "保存到此图片" atomically overwrites original image (800x500 rotated 90° CW -> 500x800 on disk!)
	st.EnterQuickEdit(false)
	tt.Frame()
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("顺时针旋转"); err != nil {
		t.Fatalf("Click Quick Edit 顺时针旋转 failed: %v", err)
	}
	tt.Frame()
	if st.Viewport.Rotation90 != 90 {
		t.Fatalf("expected Rotation90=90 before saving to original")
	}
	if err := tt.Click("看图"); err != nil {
		t.Fatalf("Click 看图 after rotate failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("保存到此图片"); err != nil {
		t.Fatalf("Click 保存到此图片 failed: %v", err)
	}

	var outW, outH int
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		f, err := os.Open(imgPath)
		if err == nil {
			cfg, decErr := png.DecodeConfig(f)
			_ = f.Close()
			if decErr == nil && cfg.Width == 500 && cfg.Height == 800 && st.Viewport.Rotation90 == 0 && st.Mode == app.ModeInspect {
				outW, outH = cfg.Width, cfg.Height
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	tt.Frame()
	if st.Mode != app.ModeInspect {
		t.Fatalf("expected Save to This Image to return to ModeInspect, got %v", st.Mode)
	}
	if outW != 500 || outH != 800 {
		t.Fatalf("expected overwritten original PNG on disk to be 500x800, got %dx%d", outW, outH)
	}
	waitReady(t, st)
}

func TestTenUXEnhancementsSidebarTextColorLayersAndMosaic(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "ux_ten_items.png")
	// Rich multicolored image so Thumb & live mosaic rendering produce visible distinct patches
	img := image.NewNRGBA(image.Rect(0, 0, 800, 500))
	for y := 0; y < 500; y++ {
		for x := 0; x < 800; x++ {
			if ((x/16)+(y/16))%2 == 0 {
				img.SetNRGBA(x, y, color.NRGBA{R: 220, G: 95, B: 85, A: 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 55, G: 135, B: 230, A: 255})
			}
		}
	}
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	uiApp := NewAppUI(st)
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()

	// 1. Sidebar state restoration on Quick Edit exit (both closed & open prior states)
	if st.SidebarOpen {
		t.Fatalf("expected initial Inspect SidebarOpen=false")
	}
	st.EnterQuickEdit(false)
	tt.Frame()
	if !st.SidebarOpen || st.Mode != app.ModeQuickEdit {
		t.Fatalf("expected QuickEdit to open edit drawer, mode=%v sidebar=%v", st.Mode, st.SidebarOpen)
	}
	st.ExitQuickEdit()
	tt.Frame()
	if st.Mode != app.ModeInspect || st.SidebarOpen {
		t.Fatalf("expected ExitQuickEdit to restore SidebarOpen=false, mode=%v sidebar=%v", st.Mode, st.SidebarOpen)
	}

	st.SidebarOpen = true
	tt.Frame()
	st.EnterQuickEdit(false)
	tt.Frame()
	st.ExitQuickEdit()
	tt.Frame()
	if st.Mode != app.ModeInspect || !st.SidebarOpen {
		t.Fatalf("expected ExitQuickEdit to restore SidebarOpen=true when previously open, mode=%v sidebar=%v", st.Mode, st.SidebarOpen)
	}

	// 2. Enlarged Liquid Glass straighten dial geometry & exact image centerline alignment (in Crop tab)
	st.EnterQuickEdit(false)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("裁剪"); err != nil {
		t.Fatalf("Click 裁剪 tab failed: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	dialRect, ok := tt.Find("Straighten Dial")
	if !ok {
		t.Fatalf("could not locate Straighten Dial")
	}
	if dialRect.W < 200 || dialRect.W > 320 || dialRect.H < 40 || dialRect.H > 48 {
		t.Fatalf("expected cylindrical tick wheel W=[200..320], H=[40..48], got %.1fx%.1f", dialRect.W, dialRect.H)
	}
	stageW := float32(1280) - DrawerExpandedWidth
	imgDst := st.Viewport.DisplayRect(stageW, 800, 800, 500, st.ActiveInsets())
	dialCenterX := dialRect.X + dialRect.W*0.5
	imgCenterX := imgDst.X + imgDst.W*0.5
	if math.Abs(float64(dialCenterX-imgCenterX)) > 1.0 {
		t.Fatalf("expected enlarged dial centered on image midline %.2f, got %.2f", imgCenterX, dialCenterX)
	}

	// 3. Enter Annotate workspace: verify default TextStylePlain & 0px inline text alignment
	st.EnterAnnotate()
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if uiApp.annotateUI.TextStyle != editor.TextStylePlain {
		t.Fatalf("expected default TextStylePlain, got %v", uiApp.annotateUI.TextStyle)
	}

	if err := tt.Click("文字"); err != nil {
		t.Fatalf("Click 文字 tool failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("纯字") {
		t.Fatalf("expected Text style bar to include 纯字, texts=%v", tt.Texts())
	}

	// Click on stage to open inline WYSIWYG text box
	annDst := st.Viewport.DisplayRect(stageW, 800, 800, 500, st.ActiveInsets())
	clickX, clickY := annDst.X+annDst.W*0.35, annDst.Y+annDst.H*0.35
	tt.ClickAt(clickX, clickY)
	tt.Frame()
	if !uiApp.annotateUI.EditingText {
		t.Fatalf("expected clicking stage with Text tool to activate inline EditingText")
	}
	tt.Type("Hello纯字")
	tt.Frame()

	// Measure rendered Coral Red (#F87171) glyph bbox BEFORE Enter (live TextInputBase) vs AFTER Enter (PaintVectorAnnotation)!
	findGlyphOrigin := func(rgba *image.RGBA, region myui.Rect) (minX, minY, count int) {
		minX, minY = 1<<30, 1<<30
		x0, y0 := max(int(region.X)-6, 0), max(int(region.Y)-6, 0)
		x1, y1 := min(int(region.X+region.W)+180, rgba.Bounds().Dx()), min(int(region.Y+region.H)+48, rgba.Bounds().Dy())
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				o := y*rgba.Stride + x*4
				r, g, b := rgba.Pix[o+0], rgba.Pix[o+1], rgba.Pix[o+2]
				if r > 225 && g < 140 && b < 140 {
					if x < minX {
						minX = x
					}
					if y < minY {
						minY = y
					}
					count++
				}
			}
		}
		return minX, minY, count
	}
	probeRegion := myui.Rect{X: clickX - 10, Y: clickY - 24, W: 160, H: 48}
	liveMinX, liveMinY, liveCnt := findGlyphOrigin(tt.Image(), probeRegion)

	// Verify the live TextInputBase glyph rect has 0px drift from committed PaintVectorAnnotation textX/textY!
	anchorX, anchorY := uiApp.annotateUI.TextAnchorX, uiApp.annotateUI.TextAnchorY
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if uiApp.annotateUI.EditingText {
		t.Fatalf("expected Enter to commit inline text")
	}
	if len(uiApp.Annotations.Items) != 1 {
		t.Fatalf("expected 1 committed text annotation, got %d", len(uiApp.Annotations.Items))
	}
	txtItem := uiApp.Annotations.Items[0]
	if txtItem.Kind != editor.AnnotateText || txtItem.Text != "Hello纯字" || txtItem.TextStyle != editor.TextStylePlain {
		t.Fatalf("unexpected committed text item: %+v", txtItem)
	}
	if math.Abs(txtItem.X0-anchorX) > 1e-6 || math.Abs(txtItem.Y0-anchorY) > 1e-6 {
		t.Fatalf("expected committed text anchor to match inline anchor exactly")
	}
	commitMinX, commitMinY, commitCnt := findGlyphOrigin(tt.Image(), probeRegion)
	if liveCnt > 10 && commitCnt > 10 {
		dx := math.Abs(float64(liveMinX - commitMinX))
		dy := math.Abs(float64(liveMinY - commitMinY))
		if dx > 1.5 || dy > 1.5 {
			t.Fatalf("inline text glyph origin shifted on commit! live=(%d,%d) committed=(%d,%d) drift=(%.1f,%.1f)",
				liveMinX, liveMinY, commitMinX, commitMinY, dx, dy)
		}
	}

	// 4. Contextual hiding of Ink Color on Select (empty) & Mosaic, plus Custom #FF5599 Hex Color Picker
	if err := tt.Click("选择/漫游"); err != nil {
		t.Fatalf("Click 选择/漫游 failed: %v", err)
	}
	uiApp.annotateUI.SelectedIdx = -1
	tt.Frame()
	if tt.HasText("标注颜色") {
		t.Fatalf("expected 标注颜色 section to be HIDDEN when Select tool has no selection")
	}

	if err := tt.Click("马赛克"); err != nil {
		t.Fatalf("Click 马赛克 failed: %v", err)
	}
	tt.Frame()
	if tt.HasText("标注颜色") {
		t.Fatalf("expected 标注颜色 section to be HIDDEN when Mosaic tool is active")
	}
	if !tt.HasText("马赛克形状") || !tt.HasText("马赛克样式") {
		t.Fatalf("expected Mosaic shape & style sections visible when Mosaic tool is active")
	}

	if err := tt.Click("箭头"); err != nil {
		t.Fatalf("Click 箭头 failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("标注颜色") {
		t.Fatalf("expected 标注颜色 section visible when Arrow tool is active")
	}
	if err := tt.Click("自定义"); err != nil {
		t.Fatalf("Click 自定义 color toggle failed: %v", err)
	}
	tt.Frame()
	if !uiApp.annotateUI.ColorPickerOpen {
		t.Fatalf("expected ColorPickerOpen=true after clicking 自定义")
	}
	// Focus Hex input and enter custom color #FF5599
	hexRect, ok := tt.Find("色值")
	if !ok {
		t.Fatalf("could not locate Hex input 色值")
	}
	tt.ClickAt(hexRect.X+hexRect.W+40, hexRect.Y+hexRect.H*0.5)
	tt.Frame()
	tt.Key(myui.Cmd, myui.KeyA)
	tt.Key(0, myui.KeyBackspace)
	tt.Type("#FF5599")
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	gotCol := uiApp.annotateUI.currentColor()
	wantCol := color.NRGBA{R: 0xFF, G: 0x55, B: 0x99, A: 255}
	if !uiApp.annotateUI.UseCustomColor || gotCol != wantCol {
		t.Fatalf("expected custom hex color %+v, got UseCustom=%v col=%+v (draft=%q)", wantCol, uiApp.annotateUI.UseCustomColor, gotCol, uiApp.annotateUI.HexDraft)
	}
	// Close color picker so layers list stays well within sidebar viewport
	if err := tt.Click("自定义"); err != nil {
		t.Fatalf("Click 自定义 to close picker failed: %v", err)
	}
	tt.Frame()

	// 5. Multi-Shape x Multi-Mode Mosaic creation (Ellipse + Blur, Brush + Crystal)
	if err := tt.Click("马赛克"); err != nil {
		t.Fatalf("Click 马赛克 failed: %v", err)
	}
	tt.Frame()
	shHead, ok := tt.Find("马赛克形状")
	if !ok {
		t.Fatalf("could not locate 马赛克形状 heading in sidebar")
	}
	// Click middle segment (椭圆) inside the 马赛克形状 bar (distinct from bottom-dock 椭圆 shape tool)
	tt.ClickAt(shHead.X+114, shHead.Y+shHead.H+22)
	tt.Frame()
	if err := tt.Click("高斯磨砂"); err != nil {
		t.Fatalf("Click 高斯磨砂 mosaic mode failed: %v", err)
	}
	tt.Frame()
	mx0, my0 := annDst.X+annDst.W*0.20, annDst.Y+annDst.H*0.55
	mx1, my1 := annDst.X+annDst.W*0.45, annDst.Y+annDst.H*0.80
	tt.Press(mx0, my0)
	tt.Move(mx1, my1)
	tt.Release(mx1, my1)
	tt.Frame()

	if len(uiApp.Annotations.Items) != 2 {
		t.Fatalf("expected 2 items after drawing ellipse mosaic, got %d", len(uiApp.Annotations.Items))
	}
	m1 := uiApp.Annotations.Items[1]
	if m1.Kind != editor.AnnotateMosaic || m1.MosaicShape != editor.MosaicShapeEllipse || m1.MosaicMode != editor.MosaicBlur {
		t.Fatalf("expected Ellipse+Blur mosaic, got %+v", m1)
	}

	// Switch to Brush + Crystal without modifying selected item: first deselect, then switch
	uiApp.annotateUI.SelectedIdx = -1
	tt.Frame()
	if err := tt.Click("涂抹"); err != nil {
		t.Fatalf("Click 涂抹 mosaic shape failed: %v", err)
	}
	if err := tt.Click("蜂巢晶格"); err != nil {
		t.Fatalf("Click 蜂巢晶格 mosaic mode failed: %v", err)
	}
	tt.Frame()
	bx0, by0 := annDst.X+annDst.W*0.55, annDst.Y+annDst.H*0.60
	bx1, by1 := annDst.X+annDst.W*0.75, annDst.Y+annDst.H*0.68
	tt.Press(bx0, by0)
	tt.Move((bx0+bx1)*0.5, by0+10)
	tt.Move(bx1, by1)
	tt.Release(bx1, by1)
	tt.Frame()

	if len(uiApp.Annotations.Items) != 3 {
		t.Fatalf("expected 3 items after drawing brush crystal mosaic, got %d", len(uiApp.Annotations.Items))
	}
	m2 := uiApp.Annotations.Items[2]
	if m2.Kind != editor.AnnotateMosaic || m2.MosaicShape != editor.MosaicShapeBrush || m2.MosaicMode != editor.MosaicCrystal || len(m2.Points) < 2 {
		t.Fatalf("expected Brush+Crystal mosaic with >=2 points, got %+v", m2)
	}

	// 6. Layer reorder ([↑]/[↓]), Right-Click Context Menu, and Crash-Free Deletion!
	// Verify top 4-button action bar is GONE (moved into right-click menu; topbar window pin uses "窗口置顶 (P)")
	for _, txt := range tt.Texts() {
		if txt == "置顶" || txt == "置底" {
			t.Fatalf("expected old top ann-sel-actions bar (置顶/置底) to be removed when context menu is closed, found %q", txt)
		}
	}

	// Currently items are: [0]=Text("Hello纯字"), [1]=Ellipse+Blur, [2]=Brush+Crystal
	// Move top layer [2] down by clicking the first enabled "下移一层" button (topmost displayed row = idx 2)
	if err := tt.Click("下移一层"); err != nil {
		t.Fatalf("Click inline 下移一层 failed: %v", err)
	}
	tt.Frame()
	if uiApp.Annotations.Items[1].MosaicShape != editor.MosaicShapeBrush || uiApp.Annotations.Items[2].MosaicShape != editor.MosaicShapeEllipse {
		t.Fatalf("expected MoveDown on top layer to swap [1] and [2], got [1]=%+v [2]=%+v", uiApp.Annotations.Items[1].MosaicShape, uiApp.Annotations.Items[2].MosaicShape)
	}

	// Right-click on the Text layer row ("Hello纯字") to open its Liquid Glass context menu
	rowRect, ok := tt.Find("Hello纯字")
	if !ok {
		t.Fatalf("could not locate Hello纯字 layer row in sidebar")
	}
	tt.RightClickAt(rowRect.X+rowRect.W*0.5, rowRect.Y+rowRect.H*0.5)
	tt.Frame()
	for _, want := range []string{"上移一层", "下移一层", "置顶", "置底", "编辑文字", "复制", "删除图层"} {
		if !tt.HasText(want) {
			t.Fatalf("expected layer right-click context menu to show %q; texts=%v", want, tt.Texts())
		}
	}

	// Delete via right-click context menu — MUST NOT PANIC!
	if err := tt.Click("删除图层"); err != nil {
		t.Fatalf("Click 删除图层 in layer context menu failed: %v", err)
	}
	tt.Frame()
	if len(uiApp.Annotations.Items) != 2 {
		t.Fatalf("expected 2 items after deleting layer via right-click menu, got %d", len(uiApp.Annotations.Items))
	}

	// Delete another layer via inline delete icon button — MUST NOT PANIC!
	if err := tt.Click("删除图层"); err != nil {
		t.Fatalf("Click inline layer delete button failed: %v", err)
	}
	tt.Frame()
	if len(uiApp.Annotations.Items) != 1 {
		t.Fatalf("expected 1 item after deleting layer via inline delete button, got %d", len(uiApp.Annotations.Items))
	}
}

func TestEightUXRefinementsAcrylicZoomPopoverUndoAndReopenGuard(t *testing.T) {
	dir := t.TempDir()
	img1 := filepath.Join(dir, "01_sky.png")
	img2 := filepath.Join(dir, "02_forest.png")
	writeTestPNG(t, img1, 2000, 1428, color.RGBA{R: 110, G: 170, B: 235, A: 255})
	writeTestPNG(t, img2, 1600, 1200, color.RGBA{R: 70, G: 175, B: 110, A: 255})
	settingsPath := filepath.Join(dir, "settings.json")
	t.Cleanup(app.FlushPendingSettings)

	host := &fakeHost{}
	st := app.NewState(host)
	st.LoadUserSettings(settingsPath, []string{"zh-CN"})
	st.Lang = i18n.LangZH
	uiApp := NewAppUI(st)

	if err := st.OpenPath(img1); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 820)
	tt.Frame()

	// 1. Unified Settings panel + live Fluent 2 slider persistence (Export JPEG Quality)
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsExport
	tt.Frame()
	qualLbl := uiApp.tr().SetJpegQualTitle
	if !tt.HasText(qualLbl) {
		t.Fatalf("Settings export pane missing %q slider; texts=%v", qualLbl, tt.Texts())
	}
	lblRect, ok := tt.Find(qualLbl)
	if !ok {
		t.Fatalf("could not find %q label bounds", qualLbl)
	}
	valRect, ok := tt.Find("92%")
	if !ok {
		t.Fatalf("could not find 92%% readout bounds next to quality slider")
	}
	// Click inside the slider track toward ~30% of track
	trackStart := lblRect.X + lblRect.W + 10
	trackEnd := valRect.X - 10
	clickX := trackStart + (trackEnd-trackStart)*0.30
	tt.ClickAt(clickX, lblRect.Y+lblRect.H*0.5)
	tt.Frame()
	if st.Settings.JPEGQuality == 92 {
		t.Fatalf("expected clicking quality slider to update JPEGQuality, still 92")
	}
	reloaded := app.LoadSettings(settingsPath)
	if reloaded.JPEGQuality != st.Settings.JPEGQuality {
		t.Fatalf("expected persisted JPEGQuality=%d, reloaded=%d", st.Settings.JPEGQuality, reloaded.JPEGQuality)
	}
	st.SettingsOpen = false
	tt.Frame()

	// 2. Minimalist iOS Camera-style Zoom Scrubber across Inspect, Quick Edit, and Annotate
	checkFineZoom := func(modeLabel string) {
		t.Helper()
		insets := st.ActiveInsets()
		pctBefore := st.Viewport.Percent(st.StageW, st.StageH, 2000, 1428, insets)
		pctText := fmt.Sprintf("%d%%", pctBefore)
		pctRect, ok := tt.Find(pctText)
		if !ok {
			t.Fatalf("[%s] could not locate zoom readout %q; texts=%v", modeLabel, pctText, tt.Texts())
		}
		tt.ClickAt(pctRect.X+pctRect.W*0.5, pctRect.Y+pctRect.H*0.5)
		tt.Frame()
		if tt.HasText("镜头变焦") {
			t.Fatalf("[%s] minimalist iOS zoom scrubber must NOT render 镜头变焦 header; texts=%v", modeLabel, tt.Texts())
		}
		for _, wantStop := range []string{"50%", "100%", "200%", "400%"} {
			if !tt.HasText(wantStop) {
				t.Fatalf("[%s] clicking %q did not open Studio Zoom menu (%s missing); texts=%v", modeLabel, pctText, wantStop, tt.Texts())
			}
		}
		// Click zoom stop "200%" -> 200%
		if err := tt.Click("200%"); err != nil {
			t.Fatalf("[%s] Click 200%% zoom stop failed: %v", modeLabel, err)
		}
		tt.Frame()
		if got := st.Viewport.Percent(st.StageW, st.StageH, 2000, 1428, st.ActiveInsets()); got != 200 {
			t.Fatalf("[%s] expected clicking 200%% stop to set zoom 200%%, got %d%%", modeLabel, got)
		}
		// In Edit mode, reopen menu to access its compact slider; in Inspect mode, inline slider is already mounted in the bottom bar.
		if _, hasInline := tt.Find("Zoom Vernier Dial"); !hasInline {
			tt.Click("200%")
			tt.Frame()
		}
		// Drag the 1:1 Zoom Slider RIGHT -> zooms in beyond 200% with 0px thumb drift
		dialRect, ok := tt.Find("Zoom Vernier Dial")
		if !ok {
			t.Fatalf("[%s] could not locate Zoom Vernier Dial", modeLabel)
		}
		tt.Press(dialRect.X+dialRect.W*0.55, dialRect.Y+dialRect.H*0.5)
		tt.Move(dialRect.X+dialRect.W*0.82, dialRect.Y+dialRect.H*0.5)
		tt.Release(dialRect.X+dialRect.W*0.82, dialRect.Y+dialRect.H*0.5)
		tt.Frame()
		if got := st.Viewport.Percent(st.StageW, st.StageH, 2000, 1428, st.ActiveInsets()); got <= 200 {
			t.Fatalf("[%s] expected dragging Zoom Vernier Dial right to zoom in >200%%, got %d%%", modeLabel, got)
		}
		// Escape closes Zoom Scrubber cleanly without leaving editing mode
		tt.Key(0, myui.KeyEscape)
		tt.Frame()
		if uiApp.zoom.anyOpen() {
			t.Fatalf("[%s] expected Escape to close Camera Zoom Dial", modeLabel)
		}
		st.Viewport.Fit()
		tt.Frame()
	}

	checkFineZoom("Inspect")

	// Enter Quick Edit & verify Fine-Zoom Popover + Top-Right Undo/Redo
	st.EnterQuickEdit(false)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	checkFineZoom("QuickEdit")
	if st.Mode != app.ModeQuickEdit {
		t.Fatalf("closing Fine-Zoom Popover via Escape must keep ModeQuickEdit, got %v", st.Mode)
	}

	// 3. Quick Edit Undo / Redo across Exposure + Rotate CW
	uiApp.recordEditSnapshot()
	uiApp.Recipe.Exposure = 1.15
	tt.Frame()
	uiApp.recordEditSnapshot()
	st.Viewport.RotateCW()
	tt.Frame()
	if !uiApp.canUndo() {
		t.Fatalf("expected Quick Edit canUndo() == true after Exposure + Rotate")
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatalf("Click top-right 撤销 in Quick Edit failed: %v", err)
	}
	tt.Frame()
	if st.Viewport.Rotation90 != 0 || math.Abs(uiApp.Recipe.Exposure-1.15) > 0.01 {
		t.Fatalf("expected 1st Undo to revert Rotation90=0 while keeping Exposure=1.15, got rot=%d exp=%.2f", st.Viewport.Rotation90, uiApp.Recipe.Exposure)
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatalf("Click 2nd 撤销 in Quick Edit failed: %v", err)
	}
	tt.Frame()
	if math.Abs(uiApp.Recipe.Exposure) > 0.01 {
		t.Fatalf("expected 2nd Undo to restore Exposure=0, got %.2f", uiApp.Recipe.Exposure)
	}
	if err := tt.Click("重做"); err != nil {
		t.Fatalf("Click top-right 重做 in Quick Edit failed: %v", err)
	}
	tt.Frame()
	if math.Abs(uiApp.Recipe.Exposure-1.15) > 0.01 {
		t.Fatalf("expected Redo to reapply Exposure=1.15, got %.2f", uiApp.Recipe.Exposure)
	}

	// 4. Enter Annotate -> verify Fine-Zoom Popover works, duplicate sidebar zoom removed & redundant copy removed
	st.EnterAnnotate()
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if tt.HasText("画布缩放") {
		t.Fatalf("duplicate 画布缩放 section must be removed from Annotate sidebar")
	}
	if tt.HasText("拖拽排序 · 右键菜单") {
		t.Fatalf("redundant 拖拽排序 · 右键菜单 helper copy must be removed from Annotate sidebar")
	}
	checkFineZoom("Annotate")
	st.ExitAnnotate()
	tt.Frame()

	// 5. Re-open / switch image while Quick Edit has unsaved edits triggers Save Confirm Modal (when replacing current)
	// Ensure img1 is dirty (Exposure = 1.15)
	if !uiApp.hasUnsavedEdits() {
		t.Fatalf("expected img1 to have unsaved edits before testing reopen guard")
	}
	st.Settings.OpenTarget = app.OpenReplaceCurrent
	host.openPaths = []string{img2}
	uiApp.openFilePicker()
	tt.Frame()
	if uiApp.savePrompt != savePromptSwitch {
		t.Fatalf("expected openFilePicker on dirty Quick Edit to open savePromptSwitch, got %v", uiApp.savePrompt)
	}
	if st.Playlist.Current() != img1 {
		t.Fatalf("image must not switch before user responds to Save Prompt; cur=%s", st.Playlist.Current())
	}

	// 5a. Cancel stays on img1 in ModeQuickEdit with edits intact
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("Click 取消 on reopen save prompt failed: %v", err)
	}
	tt.Frame()
	if uiApp.savePrompt != savePromptNone || st.Mode != app.ModeQuickEdit || st.Playlist.Current() != img1 || math.Abs(uiApp.Recipe.Exposure-1.15) > 0.01 {
		t.Fatalf("Cancel should keep img1 dirty in ModeQuickEdit; prompt=%v mode=%v cur=%s exp=%.2f", uiApp.savePrompt, st.Mode, st.Playlist.Current(), uiApp.Recipe.Exposure)
	}

	// 5b. Trigger external open (e.g. Explorer double-click / file drop) -> Don't Save discards edits & switches to img2
	st.RunExternalOpen(func() { _ = st.OpenPath(img2) })
	tt.Frame()
	if uiApp.savePrompt != savePromptSwitch {
		t.Fatalf("expected RunExternalOpen on dirty Quick Edit to open savePromptSwitch, got %v", uiApp.savePrompt)
	}
	if err := tt.Click("不保存"); err != nil {
		t.Fatalf("Click 不保存 on reopen save prompt failed: %v", err)
	}
	tt.Frame()
	if st.Mode != app.ModeInspect || st.Playlist.Current() != img2 {
		t.Fatalf("expected 不保存 to exit Quick Edit and open img2; mode=%v cur=%s", st.Mode, st.Playlist.Current())
	}
	waitReady(t, st)
	tt.Frame()

	// 5c. Edit img2 in Quick Edit, trigger switch to img1 -> Save to This Image overwrites img2 on disk & opens img1
	origInfo, err := os.ReadFile(img2)
	if err != nil {
		t.Fatal(err)
	}
	st.EnterQuickEdit(false)
	tt.Frame()
	uiApp.Recipe.Exposure = 1.4
	st.Viewport.RotateCW()
	tt.Frame()

	st.RunExternalOpen(func() { _ = st.OpenPath(img1) })
	tt.Frame()
	if uiApp.savePrompt != savePromptSwitch {
		t.Fatalf("expected savePromptSwitch when switching from dirty img2 to img1")
	}
	if err := tt.Click("保存到此图片"); err != nil {
		t.Fatalf("Click 保存到此图片 failed: %v", err)
	}
	// Wait for async atomic overwrite + switch callback (including post-open recent.json write)
	uiApp.saveWG.Wait()
	if st.Playlist.Current() != img1 || st.Mode != app.ModeInspect {
		t.Fatalf("expected 保存到此图片 to finish saving img2 and switch to img1 in ModeInspect; cur=%s mode=%v", st.Playlist.Current(), st.Mode)
	}
	afterBytes, err := os.ReadFile(img2)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(origInfo, afterBytes) {
		t.Fatalf("expected img2 on disk to be atomically updated with rotated/graded pixels")
	}
}

func TestQuickEditOverlayExclusivityInteractiveToastAndRichInspector(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "illust_2000x1428.png")
	writeTestPNG(t, imgPath, 2000, 1428, color.RGBA{R: 120, G: 180, B: 230, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	uiApp := NewAppUI(st)

	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 820)
	tt.Frame()

	// 1. Quick Edit defaults to Adjust (CropActive=false) and enforces CropActive vs SplitCompare mutual exclusion
	st.EnterQuickEdit(false)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if st.CropActive || uiApp.Recipe.SplitCompare {
		t.Fatalf("initial Quick Edit must NOT auto-trigger Crop (CropActive=false, SplitCompare=false); got crop=%v split=%v", st.CropActive, uiApp.Recipe.SplitCompare)
	}

	// Enable Split Compare in Adjust tab
	if err := tt.Click("对比"); err != nil {
		t.Fatalf("Click 对比 failed: %v", err)
	}
	tt.Frame()
	if !uiApp.Recipe.SplitCompare || st.CropActive {
		t.Fatalf("enabling SplitCompare must keep CropActive=false; got crop=%v split=%v", st.CropActive, uiApp.Recipe.SplitCompare)
	}

	// Unmodified exit & re-enter Quick Edit -> SplitCompare must reset cleanly!
	if err := tt.Click("看图"); err != nil {
		t.Fatalf("Click 看图 failed: %v", err)
	}
	tt.Frame()
	st.EnterQuickEdit(false)
	tt.Frame()
	if st.CropActive || uiApp.Recipe.SplitCompare {
		t.Fatalf("re-entering Quick Edit must start cleanly in Adjust tab; got crop=%v split=%v", st.CropActive, uiApp.Recipe.SplitCompare)
	}

	// Enable SplitCompare, then switch to 裁剪 tab and click 16:9 aspect (activates Crop & disables SplitCompare), then Undo -> never both active!
	if err := tt.Click("对比"); err != nil {
		t.Fatalf("Click 对比 (2nd) failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("裁剪"); err != nil {
		t.Fatalf("Click 裁剪 tab failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("16:9"); err != nil {
		t.Fatalf("Click 16:9 failed: %v", err)
	}
	tt.Frame()
	if !st.CropActive || uiApp.Recipe.SplitCompare {
		t.Fatalf("clicking 16:9 in Crop tab must activate Crop and disable SplitCompare; got crop=%v split=%v", st.CropActive, uiApp.Recipe.SplitCompare)
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatalf("Click 撤销 failed: %v", err)
	}
	tt.Frame()
	if st.CropActive && uiApp.Recipe.SplitCompare {
		t.Fatalf("Undo must NEVER activate both CropActive and SplitCompare simultaneously")
	}

	// Discard & return to Inspect
	uiApp.discardCurrentEdits()
	st.ExitQuickEdit()
	tt.Frame()

	// 2. Upper-right HUD Toast: click message copies error report + shows "已复制", click × ("关闭提示") dismisses!
	errMsg := "保存失败：磁盘空间不足 (ENOSPC)"
	uiApp.pushToastError(errMsg)
	tt.Frame()
	if !tt.HasText(errMsg) {
		t.Fatalf("expected error toast %q to appear; texts=%v", errMsg, tt.Texts())
	}
	if err := tt.Click(errMsg); err != nil {
		t.Fatalf("Click toast message to copy failed: %v", err)
	}
	tt.Frame()
	if uiApp.copiedToastID == "" || !tt.HasText("已复制") {
		t.Fatalf("expected clicking toast to mark copied & show 已复制 badge; copiedID=%q texts=%v", uiApp.copiedToastID, tt.Texts())
	}
	if err := tt.Click(fmt.Sprintf("关闭提示: %s", errMsg)); err != nil {
		t.Fatalf("Click toast dismiss button failed: %v", err)
	}
	tt.Frame()
	if tt.HasText(errMsg) {
		t.Fatalf("expected toast %q to be dismissed after clicking 关闭提示; texts=%v", errMsg, tt.Texts())
	}

	// 3. True 128-bin Column Histogram channel selector & Rich Inspector Specs (non-EXIF image)
	st.SidebarOpen = true
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	// Wait briefly for async metaStore palette/histogram/stat computation
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if tt.HasText("平均亮度") && tt.HasText("修改时间") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	for _, want := range []string{"ALL", "L", "R", "G", "B", "平均亮度", "暗部占比", "亮部占比", "像素总量", "2.86 MP", "显存占用", "透明通道", "修改时间"} {
		if !tt.HasText(want) {
			t.Fatalf("Rich Inspector missing %q; got: %v", want, tt.Texts())
		}
	}

	// Click "R" histogram channel button -> switches active channel to Red (2)
	if err := tt.Click("R"); err != nil {
		t.Fatalf("Click histogram channel R failed: %v", err)
	}
	tt.Frame()
	if uiApp.histChannel != 2 {
		t.Fatalf("expected histChannel=2 (R) after clicking R, got %d", uiApp.histChannel)
	}
}

func TestAppleLiquidGlassControlsAboutTabWelcomeAndMultiInstance(t *testing.T) {
	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	st.SettingsPath = filepath.Join(t.TempDir(), "settings.json")
	uiApp := NewAppUI(st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()

	// 1. Minimalist Liquid Glass Welcome: top-left brand pill + 3 large horizontal actions, NO redundant format list or Start/Recent
	for _, want := range []string{"aicsiy", emptyStateHint(i18n.LangZH)} {
		if !tt.HasText(want) {
			t.Fatalf("Welcome screen missing %q; got: %v", want, tt.Texts())
		}
	}
	for _, removed := range []string{"RAW", "HEIC", "AVIF", "JXL", "启动", "最近"} {
		if tt.HasText(removed) {
			t.Fatalf("Welcome screen should omit redundant element %q; texts=%v", removed, tt.Texts())
		}
	}
	for _, txt := range tt.Texts() {
		if txt == "打开" {
			t.Fatalf("Welcome top-bar should no longer duplicate the '打开' text button; texts=%v", tt.Texts())
		}
	}

	// 2. Multi-instance support: Ctrl+N, top-right New Window button, and right-click Context Menu "新建窗口"
	tt.Key(myui.Cmd, myui.KeyN)
	tt.Frame()
	if host.spawnedWindows != 1 {
		t.Fatalf("expected Ctrl+N to spawn 1 new window, got %d", host.spawnedWindows)
	}

	if err := tt.Click(uiApp.tipSC(uiApp.tr().NewWindowTip, app.ShortcutNewWindow)); err != nil {
		t.Fatalf("Click Welcome New Window icon button failed: %v", err)
	}
	tt.Frame()
	if host.spawnedWindows != 2 {
		t.Fatalf("expected Welcome New Window button to spawn 2nd window, got %d", host.spawnedWindows)
	}

	tt.RightClickAt(120, 260)
	tt.Frame()
	if err := tt.Click("新建窗口"); err != nil {
		t.Fatalf("Click right-click context menu '新建窗口' failed: %v; texts=%v", err, tt.Texts())
	}
	tt.Frame()
	if host.spawnedWindows != 3 {
		t.Fatalf("expected right-click '新建窗口' to spawn 3rd window, got %d", host.spawnedWindows)
	}

	// 3. Appearance controls: Accent Color (Follow System / Custom) + Transparency + Accessibility (no redundant Acrylic Opacity slider)
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsAppearance
	tt.Frame()
	for _, want := range []string{"强调色", "跟随系统", "自定义", "透明背景", "减弱透明度", "增强对比度", "关于"} {
		if !tt.HasText(want) {
			t.Fatalf("Settings Appearance missing %q; got: %v", want, tt.Texts())
		}
	}
	for _, txt := range tt.Texts() {
		if txt == "色调" {
			t.Fatalf("Settings Appearance should not contain legacy '色调'")
		}
	}
	for _, gone := range []string{"亚克力材质", "亚克力浓度"} {
		if tt.HasText(gone) {
			t.Fatalf("Settings Appearance should not contain %q", gone)
		}
	}
	if tt.HasText(app.VersionTag) {
		t.Fatalf("Version badge %q must NOT appear outside the About tab", app.VersionTag)
	}

	// Calibrated transient Fluent 2 acrylic stays clean, neutral, and low-noise across flyouts & sheets.
	flyoutMat := uiApp.acrylic(acrylicFlyout, false, false)
	sheetMat := uiApp.acrylic(acrylicSheet, false, false)
	if flyoutMat.SatBoost > 1.25 || flyoutMat.NoiseAmt > 0.025 || sheetMat.TintOpacity < 0.50 {
		t.Fatalf("expected calm calibrated transient acrylic parameters: flyout=%+v sheet=%+v", flyoutMat, sheetMat)
	}
	// Scroll Appearance pane so Card 5 (Reduce Transparency / Increase Contrast) stays inside the
	// 800px viewport across Windows, macOS, and Linux (Noto Sans CJK) font metrics.
	for i := 0; i < 6; i++ {
		tt.Scroll(760, 440, 0, 120)
		tt.Frame()
	}
	// Toggle Reduce Transparency ON and back OFF, then Increase Contrast ON
	if err := tt.Click("减弱透明度"); err != nil {
		t.Fatalf("Click 减弱透明度 failed: %v", err)
	}
	tt.Frame()
	if !st.Settings.ReduceTransparency {
		t.Fatalf("expected ReduceTransparency=true")
	}

	if err := tt.Click("减弱透明度"); err != nil {
		t.Fatalf("Click 减弱透明度 (off) failed: %v", err)
	}
	tt.Frame()
	if st.Settings.ReduceTransparency {
		t.Fatalf("expected ReduceTransparency=false after toggling off")
	}
	if err := tt.Click("增强对比度"); err != nil {
		t.Fatalf("Click 增强对比度 failed: %v", err)
	}
	tt.Frame()
	if st.Settings.ReduceTransparency || !st.Settings.IncreaseContrast {
		t.Fatalf("expected ReduceTransparency=false, IncreaseContrast=true; got (%v, %v)", st.Settings.ReduceTransparency, st.Settings.IncreaseContrast)
	}

	// 4. Settings "关于" About page -> shows version, engine, formats, and working inline diagnostic actions (zero AI buzzwords)
	if err := tt.Click("关于"); err != nil {
		t.Fatalf("Click 关于 failed: %v", err)
	}
	tt.Frame()
	for _, want := range []string{app.VersionTag, "原生 GPU 图像查看与轻量快编工具"} {
		if !tt.HasText(want) {
			t.Fatalf("Settings About page missing %q; got: %v", want, tt.Texts())
		}
	}
	// Scroll down to Card 3 (Runtime & Diagnostics) so inline row buttons are within the scroll viewport
	for i := 0; i < 16; i++ {
		tt.Scroll(760, 440, 0, 120)
		tt.Frame()
	}
	for _, want := range []string{"MyGo Native GPU · 纯 Go 零依赖", "复制信息", "定位文件", "打开目录"} {
		if !tt.HasText(want) {
			t.Fatalf("Settings About page missing %q; got: %v", want, tt.Texts())
		}
	}
	if tt.HasText("Dark Acrylic · Apple Liquid Glass") {
		t.Fatalf("Settings About page should omit self-promotional design buzzword row")
	}
	if err := tt.Click("复制信息"); err != nil {
		t.Fatalf("Click 复制信息 failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("已复制 aicsiy " + app.VersionTag) {
		t.Fatalf("expected copy version toast; texts=%v", tt.Texts())
	}
	if err := tt.Click("定位文件"); err != nil {
		t.Fatalf("Click 定位文件 failed: %v", err)
	}
	tt.Frame()
	if host.revealedPath != st.SettingsPath {
		t.Fatalf("expected ShowInFolder(%q), got %q", st.SettingsPath, host.revealedPath)
	}
}

func TestWelcomeReadabilityMinimalSettingsOpenChoiceEraserAndCameraZoom(t *testing.T) {
	dir := t.TempDir()
	img1 := filepath.Join(dir, "photo_a.png")
	img2 := filepath.Join(dir, "photo_b.png")
	writeTestPNG(t, img1, 1000, 700, color.RGBA{R: 120, G: 170, B: 220, A: 255})
	writeTestPNG(t, img2, 800, 600, color.RGBA{R: 220, G: 140, B: 100, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	st.SettingsPath = filepath.Join(t.TempDir(), "settings.json")
	uiApp := NewAppUI(st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()

	// 1. Liquid Glass Welcome omits redundant format list & Start/Recent, rendering only primary actions
	for _, want := range []string{"aicsiy", emptyStateHint(i18n.LangZH)} {
		if !tt.HasText(want) {
			t.Fatalf("Welcome missing %q; texts=%v", want, tt.Texts())
		}
	}
	for _, gone := range []string{"RAW", "HEIC", "AVIF", "JXL", "WebP", "启动", "最近"} {
		if tt.HasText(gone) {
			t.Fatalf("Welcome must NOT render redundant element %q", gone)
		}
	}

	// 2. Open img1 on empty Welcome screen -> opens directly without Open Choice prompt
	host.openPaths = []string{img1}
	uiApp.openFilePicker()
	waitReady(t, st)
	tt.Frame()
	if st.Playlist.Current() != img1 || len(uiApp.pendingOpenPaths) != 0 {
		t.Fatalf("opening first image on empty stage should load directly; cur=%s pending=%v", st.Playlist.Current(), uiApp.pendingOpenPaths)
	}

	// 3. Open img2 while img1 is active (default OpenAskEveryTime) -> shows Open Choice modal!
	host.openPaths = []string{img2}
	uiApp.openFilePicker()
	tt.Frame()
	for _, want := range []string{"选择打开方式", "在新窗口中打开", "替换当前图片", "记住我的选择"} {
		if !tt.HasText(want) {
			t.Fatalf("Open Choice modal missing %q; texts=%v", want, tt.Texts())
		}
	}
	// 3a. Choose "在新窗口中打开" -> spawns new window with img2 while keeping img1 untouched!
	if err := tt.Click("在新窗口中打开"); err != nil {
		t.Fatalf("Click 在新窗口中打开 failed: %v", err)
	}
	tt.Frame()
	if host.spawnedWindows != 1 || host.lastSpawnedPath != img2 {
		t.Fatalf("expected SpawnNewWindow(%q), got count=%d last=%q", img2, host.spawnedWindows, host.lastSpawnedPath)
	}
	if st.Playlist.Current() != img1 {
		t.Fatalf("choosing New Window must keep current image %q, got %q", img1, st.Playlist.Current())
	}

	// 3b. Trigger open again, check "记住我的选择", click "替换当前图片" -> persists OpenReplaceCurrent & loads img2!
	host.openPaths = []string{img2}
	uiApp.openFilePicker()
	tt.Frame()
	if err := tt.Click("记住我的选择（可在「设置 → 通用」中更改）"); err != nil {
		t.Fatalf("Click Remember choice failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("替换当前图片"); err != nil {
		t.Fatalf("Click 替换当前图片 failed: %v", err)
	}
	waitReady(t, st)
	tt.Frame()
	if st.Playlist.Current() != img2 || st.Settings.OpenTarget != app.OpenReplaceCurrent {
		t.Fatalf("expected Replace Current to load img2 & persist OpenReplaceCurrent; cur=%q target=%v", st.Playlist.Current(), st.Settings.OpenTarget)
	}

	// 3c. Verify "打开新图片" preference in Settings -> 通用 switches to 新建窗口
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsGeneral
	tt.Frame()
	if err := tt.Click("新建窗口"); err != nil {
		t.Fatalf("Click 新建窗口 in Settings General failed: %v", err)
	}
	tt.Frame()
	if st.Settings.OpenTarget != app.OpenInNewWindow {
		t.Fatalf("expected OpenTarget=OpenInNewWindow, got %v", st.Settings.OpenTarget)
	}
	st.SettingsOpen = false
	tt.Frame()

	// 4. Conflict-Free Dual-Mode Annotation Eraser (Partial split + Mosaic cutout + Undo + Object sweep)
	st.EnterQuickEdit(false)
	tt.Frame()
	st.EnterAnnotate()
	tt.Frame()
	tt.Advance(220 * time.Millisecond)
	tt.Frame()

	insets := st.ActiveInsets()
	dst := st.Viewport.DisplayRect(st.StageW, st.StageH, 800, 600, insets)

	// Push a horizontal Pen stroke, a Rect Mosaic, and an Arrow
	uiApp.Annotations.Push(editor.Annotation{
		Kind:  editor.AnnotatePen,
		X0:    0.15, Y0: 0.50, X1: 0.85, Y1: 0.50,
		Width: 0.008,
		Color: color.NRGBA{R: 248, G: 113, B: 113, A: 255},
		Points: [][2]float64{
			{0.15, 0.50}, {0.35, 0.50}, {0.50, 0.50}, {0.65, 0.50}, {0.85, 0.50},
		},
	})
	uiApp.Annotations.Push(editor.Annotation{
		Kind:        editor.AnnotateMosaic,
		X0:          0.25, Y0: 0.18, X1: 0.75, Y1: 0.38,
		Width:       0.008,
		MosaicShape: editor.MosaicShapeRect,
		MosaicMode:  editor.MosaicPixelate,
	})
	uiApp.Annotations.Push(editor.Annotation{
		Kind:  editor.AnnotateArrow,
		X0:    0.20, Y0: 0.75, X1: 0.80, Y1: 0.75,
		Width: 0.008,
		Color: color.NRGBA{R: 56, G: 189, B: 248, A: 255},
	})
	tt.Frame()

	// Click Eraser tool -> smart default picks Partial (局部擦除) because Pen & Mosaic exist!
	if err := tt.Click("橡皮擦"); err != nil {
		t.Fatalf("Click 橡皮擦 failed: %v", err)
	}
	tt.Frame()
	if uiApp.annotateUI.Tool != editor.AnnotateEraser || uiApp.annotateUI.EraserObjectMode {
		t.Fatalf("expected Eraser in Partial mode; tool=%v objMode=%v", uiApp.annotateUI.Tool, uiApp.annotateUI.EraserObjectMode)
	}
	if !tt.HasText("局部擦除") || !tt.HasText("对象擦除") {
		t.Fatalf("Eraser sidebar missing mode controls; texts=%v", tt.Texts())
	}

	// 4a. Drag Eraser vertically across the middle of the Pen stroke (x=0.50, y=0.45..0.55)
	// Must NOT select/move the stroke — must cut the Pen ink layer into 2 strokes, still ONE layer!
	midX := dst.X + dst.W*0.50
	tt.Press(midX, dst.Y+dst.H*0.44)
	tt.Move(midX, dst.Y+dst.H*0.56)
	tt.Release(midX, dst.Y+dst.H*0.56)
	tt.Frame()
	penCount, penStrokes := 0, 0
	for _, it := range uiApp.Annotations.Items {
		if it.Kind == editor.AnnotatePen {
			penCount++
			penStrokes += it.InkStrokeCount()
		}
	}
	if penCount != 1 || penStrokes != 2 {
		t.Fatalf("expected Partial Eraser to cut the Pen layer into 2 strokes of 1 layer, got layers=%d strokes=%d (total=%d)", penCount, penStrokes, len(uiApp.Annotations.Items))
	}

	// 4b. Undo restores the original unsplit Pen stroke in ONE step!
	if !uiApp.performUndo(nil) {
		t.Fatalf("expected Undo after partial erase to succeed")
	}
	tt.Frame()
	penCount, penStrokes = 0, 0
	for _, it := range uiApp.Annotations.Items {
		if it.Kind == editor.AnnotatePen {
			penCount++
			penStrokes += it.InkStrokeCount()
		}
	}
	if penCount != 1 || penStrokes != 1 {
		t.Fatalf("expected single Undo to restore 1 unsplit Pen stroke, got layers=%d strokes=%d", penCount, penStrokes)
	}

	// 4c. Partial Erase across the Rect Mosaic -> carves transparent cutout in RenderMosaicPatch!
	tt.Press(dst.X+dst.W*0.45, dst.Y+dst.H*0.28)
	tt.Move(dst.X+dst.W*0.55, dst.Y+dst.H*0.28)
	tt.Release(dst.X+dst.W*0.55, dst.Y+dst.H*0.28)
	tt.Frame()
	var mosaicItem *editor.Annotation
	for i := range uiApp.Annotations.Items {
		if uiApp.Annotations.Items[i].Kind == editor.AnnotateMosaic {
			mosaicItem = &uiApp.Annotations.Items[i]
			break
		}
	}
	if mosaicItem == nil || len(mosaicItem.ErasePaths) == 0 {
		t.Fatalf("expected Partial Eraser to record ErasePaths cutout on Rect Mosaic")
	}
	srcBuf := image.NewNRGBA(image.Rect(0, 0, 400, 300))
	for i := 0; i < len(srcBuf.Pix); i += 4 {
		srcBuf.Pix[i], srcBuf.Pix[i+1], srcBuf.Pix[i+2], srcBuf.Pix[i+3] = 90, 140, 210, 255
	}
	patch, pBounds := editor.RenderMosaicPatch(srcBuf, editor.FullCrop(), *mosaicItem)
	if patch == nil || pBounds.Empty() {
		t.Fatalf("expected valid mosaic patch")
	}
	centerAlpha := patch.NRGBAAt(pBounds.Dx()/2, pBounds.Dy()/2).A
	cornerAlpha := patch.NRGBAAt(4, 4).A
	if centerAlpha != 0 || cornerAlpha == 0 {
		t.Fatalf("expected erased mosaic center alpha=0 and intact corner alpha>0, got center=%d corner=%d", centerAlpha, cornerAlpha)
	}

	// 4d. Switch to Object Eraser (对象擦除) -> sweep over the Arrow -> deletes Arrow cleanly without drag-moving it!
	if err := tt.Click("对象擦除"); err != nil {
		t.Fatalf("Click 对象擦除 failed: %v", err)
	}
	tt.Frame()
	tt.Press(dst.X+dst.W*0.45, dst.Y+dst.H*0.75)
	tt.Move(dst.X+dst.W*0.55, dst.Y+dst.H*0.75)
	tt.Release(dst.X+dst.W*0.55, dst.Y+dst.H*0.75)
	tt.Frame()
	for _, it := range uiApp.Annotations.Items {
		if it.Kind == editor.AnnotateArrow {
			t.Fatalf("expected Object Eraser sweep to delete Arrow cleanly")
		}
	}

	// 5. Camera Optical Zoom Dial double-click vernier toggles Fit <-> 100%
	pctNow := st.Viewport.Percent(st.StageW, st.StageH, 800, 600, st.ActiveInsets())
	pctRect, ok := tt.Find(fmt.Sprintf("%d%%", pctNow))
	if !ok {
		t.Fatalf("could not find zoom pill %d%%", pctNow)
	}
	tt.ClickAt(pctRect.X+pctRect.W*0.5, pctRect.Y+pctRect.H*0.5)
	tt.Frame()
	if err := tt.Click("200%"); err != nil {
		t.Fatalf("Click 200%% zoom stop failed: %v", err)
	}
	tt.Frame()
	if got := st.Viewport.Percent(st.StageW, st.StageH, 800, 600, st.ActiveInsets()); got != 200 {
		t.Fatalf("expected 200%% after clicking 200%%, got %d%%", got)
	}
	if _, hasInline := tt.Find("Zoom Vernier Dial"); !hasInline {
		_ = tt.Click("200%")
		tt.Frame()
	}
	dialRect, ok := tt.Find("Zoom Vernier Dial")
	if !ok {
		t.Fatalf("Zoom Vernier Dial missing")
	}
	tt.ClickAt(dialRect.X+dialRect.W*0.5, dialRect.Y+dialRect.H*0.5)
	tt.ClickAt(dialRect.X+dialRect.W*0.5, dialRect.Y+dialRect.H*0.5)
	tt.Frame()
	if !st.Viewport.FitMode {
		t.Fatalf("expected double-clicking Zoom Vernier Dial from 200%% to reset cleanly to FitMode")
	}
}

func TestVSCodeWelcomeIOSZoomFastEraserCustomSizeAndFontSearch(t *testing.T) {
	dir := t.TempDir()
	img1 := filepath.Join(dir, "recent_photo.png")
	writeTestPNG(t, img1, 800, 400, color.RGBA{R: 50, G: 110, B: 170, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	st.SettingsPath = filepath.Join(t.TempDir(), "settings.json")

	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1200, 760)
	tt.Frame()

	// 1. Minimalist Liquid Glass Welcome page (top-left brand pill + 3 horizontal actions, no Start/Recent/Clear)
	for _, want := range []string{"aicsiy", emptyStateHint(i18n.LangZH)} {
		if !tt.HasText(want) {
			t.Fatalf("Welcome missing %q; texts=%v", want, tt.Texts())
		}
	}
	for _, gone := range []string{"镜头变焦", "启动", "最近", "清空", "All I Can See Is You"} {
		if tt.HasText(gone) {
			t.Fatalf("Welcome should not show %q; texts=%v", gone, tt.Texts())
		}
	}

	// Open image -> close image -> Welcome stays clean without Recent clutter
	st.OpenPath(img1)
	waitReady(t, st)
	tt.Frame()
	st.CloseImage()
	tt.Frame()
	if tt.HasText("recent_photo.png") || tt.HasText("清空") {
		t.Fatalf("Welcome should only retain the 3 horizontal actions without recent file list; texts=%v", tt.Texts())
	}

	// Re-open image for Zoom, Eraser, Custom Size & Font Search checks
	st.OpenPath(img1)
	waitReady(t, st)
	tt.Frame()

	// 2. Minimalist iOS Camera Zoom Scrubber: single % pill, zero "镜头变焦", zero +1%/-1% buttons
	pctNow := st.Viewport.Percent(st.StageW, st.StageH, 800, 400, st.ActiveInsets())
	pctRect, ok := tt.Find(fmt.Sprintf("%d%%", pctNow))
	if !ok {
		t.Fatalf("could not locate single zoom pill %d%%", pctNow)
	}
	tt.ClickAt(pctRect.X+pctRect.W*0.5, pctRect.Y+pctRect.H*0.5)
	tt.Frame()
	for _, banned := range []string{"镜头变焦", "+1%", "-1%"} {
		if tt.HasText(banned) {
			t.Fatalf("minimalist iOS zoom scrubber must NOT contain %q; texts=%v", banned, tt.Texts())
		}
	}
	for _, want := range []string{"适应", "50%", "100%", "200%", "400%"} {
		if !tt.HasText(want) {
			t.Fatalf("Studio Zoom menu missing stop %q; texts=%v", want, tt.Texts())
		}
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	// 3. Enter Quick Edit -> top bar has no redundant Fit/1:1 beside % pill
	st.EnterQuickEdit(false)
	tt.Frame()
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	if tt.HasText("适应") {
		t.Fatalf("Quick Edit top bar should not render duplicate 适应 button alongside iOS zoom pill; texts=%v", tt.Texts())
	}

	// 4. Enter Annotate -> Custom Brush & Eraser Size sliders + [ / ] hotkeys + Smart Partial Eraser + Auto-hide
	st.EnterAnnotate()
	tt.Frame()
	tt.Advance(220 * time.Millisecond)
	tt.Frame()

	if !tt.HasText("12 px") {
		t.Fatalf("expected default custom brush size 12 px; texts=%v", tt.Texts())
	}
	tt.Key(0, myui.KeyBracketRight)
	tt.Frame()
	if uiApp.annotateUI.BrushSize != 14 || !tt.HasText("14 px") {
		t.Fatalf("expected ] hotkey to bump BrushSize to 14 px, got %.0f", uiApp.annotateUI.BrushSize)
	}
	tt.Key(0, myui.KeyBracketLeft)
	tt.Frame()
	if uiApp.annotateUI.BrushSize != 12 {
		t.Fatalf("expected [ hotkey to return BrushSize to 12 px, got %.0f", uiApp.annotateUI.BrushSize)
	}

	// Push an atomic Arrow and erase it directly in Partial mode (smart direct-object fallback!)
	insets := st.ActiveInsets()
	dst := st.Viewport.DisplayRect(st.StageW, st.StageH, 800, 400, insets)
	uiApp.Annotations.Push(editor.Annotation{
		Kind:  editor.AnnotateArrow,
		X0:    0.25, Y0: 0.50, X1: 0.75, Y1: 0.50,
		Width: 0.008,
		Color: color.NRGBA{R: 56, G: 189, B: 248, A: 255},
	})
	tt.Frame()

	if err := tt.Click("橡皮擦"); err != nil {
		t.Fatalf("Click 橡皮擦 failed: %v", err)
	}
	tt.Frame()
	// Force Partial mode explicitly to verify direct-object fallback on Arrow
	if err := tt.Click("局部擦除"); err != nil {
		t.Fatalf("Click 局部擦除 failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("26 px") {
		t.Fatalf("expected independent default EraserSize 26 px; texts=%v", tt.Texts())
	}
	tt.Key(0, myui.KeyBracketRight)
	tt.Frame()
	if uiApp.annotateUI.EraserSize != 28 || !tt.HasText("28 px") {
		t.Fatalf("expected ] hotkey to bump EraserSize to 28 px, got %.0f", uiApp.annotateUI.EraserSize)
	}

	tt.Press(dst.X+dst.W*0.50, dst.Y+dst.H*0.50)
	tt.Release(dst.X+dst.W*0.50, dst.Y+dst.H*0.50)
	tt.Frame()
	if len(uiApp.Annotations.Items) != 0 {
		t.Fatalf("expected Partial Eraser direct-object fallback to erase atomic Arrow cleanly, got %d items", len(uiApp.Annotations.Items))
	}
	// Move pointer off the image onto the right sidebar to exercise PointerPosition auto-hiding
	tt.Move(st.StageW-20, 200)
	tt.Frame()

	// 5. Searchable System Font Picker with CJK alias ("楷体" -> "KaiTi")
	if err := tt.Click("文字"); err != nil {
		t.Fatalf("Click 文字 tool failed: %v", err)
	}
	tt.Frame()
	tt.ClickAt(dst.X+dst.W*0.40, dst.Y+dst.H*0.45)
	tt.Frame()
	tt.Type("字体搜索测试")
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if len(uiApp.Annotations.Items) != 1 || uiApp.Annotations.Items[0].Kind != editor.AnnotateText {
		t.Fatalf("expected committed Text annotation, got %+v", uiApp.Annotations.Items)
	}
	if err := tt.Click("系统默认"); err != nil {
		t.Fatalf("Click 系统默认 font picker button failed: %v", err)
	}
	tt.Frame()
	tt.Type("楷体")
	tt.Frame()
	if !tt.HasText("楷体 (KaiTi)") {
		t.Fatalf("expected searching 楷体 to match 楷体 (KaiTi); texts=%v", tt.Texts())
	}
	if err := tt.Click("楷体 (KaiTi)"); err != nil {
		t.Fatalf("Click 楷体 (KaiTi) failed: %v", err)
	}
	tt.Frame()
	if got := uiApp.Annotations.Items[0].TextFontFamily(); got != "KaiTi" {
		t.Fatalf("expected Text annotation FontFamily=KaiTi, got %q", got)
	}
	if uiApp.annotateUI.FontPickerOpen {
		t.Fatalf("expected selecting font to close FontPickerOpen")
	}
}

func TestWelcomeIconSettingsAlignmentZeroOffsetZoomAndStreamlinedEditTabs(t *testing.T) {
	dir := t.TempDir()
	t.Cleanup(app.FlushPendingSettings)
	imgPath := filepath.Join(dir, "sample.png")
	writeTestPNG(t, imgPath, 1200, 800, color.RGBA{R: 60, G: 120, B: 190, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	st.SettingsPath = filepath.Join(dir, "settings.json")
	uiApp := NewAppUI(st)
	defer uiApp.ReleaseResources()
	defer st.CloseImage()
	defer uiApp.WaitForPendingSaves(3 * time.Second)

	tt := myui.NewTester(uiApp.View, 1280, 820)
	tt.Frame()

	// 1. Welcome page: top-left brand-pill ("aicsiy") is anchored in the top-left corner, and no center hero subtitle remains
	if tt.HasText("All I Can See Is You") || tt.HasText("暗房看图 · 轻量快编") {
		t.Fatalf("Welcome should omit center hero subtitle; texts=%v", tt.Texts())
	}
	brandRect, okBrand := tt.Find("aicsiy")
	if !okBrand || brandRect.X > 80 || brandRect.Y > 40 {
		t.Fatalf("expected top-left brand-pill 'aicsiy' near (16,12); found=%v rect=%+v", okBrand, brandRect)
	}

	// 2. Settings layout & alignment: General and Appearance sections & reset button fit cleanly inside dialog without clipping
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsGeneral
	tt.Frame()
	dlgRect, okDlg := tt.Find("设置")
	if !okDlg {
		t.Fatalf("could not locate Settings dialog")
	}
	for _, sec := range []string{"应用与窗口", "界面语言", "打开新图片", "文件安全", "恢复默认设置"} {
		secRect, okSec := tt.Find(sec)
		if !okSec {
			t.Fatalf("Settings General missing %q", sec)
		}
		if secRect.Y < dlgRect.Y || secRect.Y+secRect.H > dlgRect.Y+dlgRect.H {
			t.Fatalf("Settings General element %q (%+v) overflowed or clipped outside dialog (%+v)", sec, secRect, dlgRect)
		}
	}
	st.SettingsCat = app.SettingsAppearance
	tt.Frame()
	for _, sec := range []string{"主题模式", "跟随系统", "深色", "浅色", "强调色", "透明背景", "辅助清晰度", "恢复默认设置"} {
		secRect, okSec := tt.Find(sec)
		if !okSec {
			t.Fatalf("Settings Appearance missing %q", sec)
		}
		if secRect.Y < dlgRect.Y || secRect.Y+secRect.H > dlgRect.Y+dlgRect.H {
			t.Fatalf("Settings element %q (%+v) overflowed or clipped outside dialog (%+v)", sec, secRect, dlgRect)
		}
	}
	st.SettingsOpen = false
	tt.Frame()

	// 3. 1:1 Direct-Manipulation Zoom Slider thumb alignment
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	tt.Frame()

	pctNow := st.Viewport.Percent(st.StageW, st.StageH, 1200, 800, st.ActiveInsets())
	if err := tt.Click(fmt.Sprintf("%d%%", pctNow)); err != nil {
		t.Fatalf("Click zoom pill failed: %v", err)
	}
	tt.Frame()
	dialRect, ok := tt.Find("Zoom Vernier Dial")
	if !ok {
		t.Fatalf("Zoom Vernier Dial not found")
	}
	// Click at 75% of the inner zoom track -> resulting scaleToLogSlider(EffectiveScale) must equal 0.75 (0px thumb offset)!
	tw := dialRect.W - 2*zoomTrackPad
	wantT := 0.75
	clickX := dialRect.X + zoomTrackPad + float32(wantT)*tw
	tt.ClickAt(clickX, dialRect.Y+dialRect.H*0.5)
	tt.Frame()
	gotT := scaleToLogSlider(st.Viewport.EffectiveScale(st.StageW, st.StageH, 1200, 800, st.ActiveInsets()))
	if math.Abs(gotT-wantT) > 0.01 {
		t.Fatalf("zoom thumb dot misaligned with click position: want logT=%.3f, got %.3f", wantT, gotT)
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	// 4. Streamlined Quick Edit tabs (E -> Adjust default, C -> Crop, Enter -> Apply Crop, A -> Annotate + 4-corner resize)
	tt.Key(0, myui.KeyE)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if st.CropActive || st.EditTab != app.EditTabAdjust {
		t.Fatalf("entering Quick Edit must NOT auto-trigger Crop; crop=%v tab=%v", st.CropActive, st.EditTab)
	}

	// Press C -> enters Crop tab; select 4:3 (draft only); press Enter -> commits crop while staying in Crop tab!
	tt.Key(0, myui.KeyC)
	tt.Frame()
	if !st.CropActive || st.EditTab != app.EditTabCrop {
		t.Fatalf("expected C key to enter EditTabCrop")
	}
	if err := tt.Click("4:3"); err != nil {
		t.Fatalf("Click 4:3 failed: %v", err)
	}
	tt.Frame()
	if !uiApp.Recipe.Crop.IsFull() || !uiApp.hasPendingCrop() {
		t.Fatalf("expected 4:3 selection to remain pending draft until Enter/Apply Crop: crop=%+v pending=%v", uiApp.Recipe.Crop, uiApp.hasPendingCrop())
	}
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if !st.CropActive || st.EditTab != app.EditTabCrop || uiApp.Recipe.Crop.IsFull() || uiApp.hasPendingCrop() {
		t.Fatalf("expected Enter in Crop tab to apply 4:3 crop while remaining in EditTabCrop: active=%v tab=%v crop=%+v pending=%v", st.CropActive, st.EditTab, uiApp.Recipe.Crop, uiApp.hasPendingCrop())
	}

	// Press A -> enters Annotate tab; draw Rectangle and resize via TR corner dot!
	tt.Key(0, myui.KeyA)
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	if st.Mode != app.ModeAnnotate || st.EditTab != app.EditTabAnnotate {
		t.Fatalf("expected A key to enter EditTabAnnotate")
	}
	cw, ch := uiApp.displayedBaseSize(1200, 800)
	dst := st.Viewport.DisplayRect(st.StageW, st.StageH, cw, ch, st.ActiveInsets())
	uiApp.Annotations.Push(editor.Annotation{
		Kind:  editor.AnnotateRect,
		X0:    0.30, Y0: 0.30, X1: 0.60, Y1: 0.60,
		Width: 0.008,
		Color: color.NRGBA{R: 56, G: 189, B: 248, A: 255},
	})
	uiApp.annotateUI.SelectedIdx = 0
	tt.Frame()

	// Drag Top-Right (tr) corner handle dot right on the exact corner of the shape!
	vis := uiApp.Recipe.Crop
	trX := dst.X + float32((0.60-vis.Left)/vis.Width())*dst.W
	trY := dst.Y + float32((0.30-vis.Top)/vis.Height())*dst.H
	tt.Press(trX, trY)
	tt.Move(trX+60, trY-40)
	tt.Release(trX+60, trY-40)
	tt.Frame()
	resized := uiApp.Annotations.Items[0]
	if resized.X1 <= 0.63 || resized.Y0 >= 0.27 {
		t.Fatalf("expected dragging TR corner dot to expand X1>0.63 and Y0<0.27, got %+v", resized)
	}

	// 5. Top-right capsule stability across all 3 modes (same bounds, zero enter animation jump on switch)
	uiApp.annotateUI.SelectedIdx = -1
	st.SetEditTab(app.EditTabAdjust)
	tt.Frame()
	undoAdj, okAdj := tt.Find("撤销")
	st.SetEditTab(app.EditTabCrop)
	tt.Frame()
	undoCrop, okCrop := tt.Find("撤销")
	st.SetEditTab(app.EditTabAnnotate)
	tt.Frame()
	undoAnn, okAnn := tt.Find("撤销")
	if !okAdj || !okCrop || !okAnn ||
		math.Abs(float64(undoAdj.Y-undoCrop.Y)) > 0.5 || math.Abs(float64(undoAdj.X-undoCrop.X)) > 0.5 ||
		math.Abs(float64(undoAdj.Y-undoAnn.Y)) > 0.5 || math.Abs(float64(undoAdj.X-undoAnn.X)) > 0.5 {
		t.Fatalf("expected top-right Undo button to stay pixel-locked across all 3 edit tabs without animation; adj=%+v crop=%+v ann=%+v", undoAdj, undoCrop, undoAnn)
	}

	// Verify 8 fixed basic annotation swatches exist + save & remove custom swatch without altering basic set
	if len(annotateSwatches) != 8 {
		t.Fatalf("expected 8 fixed basic swatches, got %d", len(annotateSwatches))
	}
	if err := tt.Click("箭头"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("笔触粗细") || tt.HasText("笔触粗细与粒度") {
		t.Fatalf("expected Arrow tool to show '笔触粗细' (without mosaic text); texts=%v", tt.Texts())
	}
	if err := tt.Click("自定义"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	hexBox, okHex := tt.Find("色值")
	if !okHex {
		t.Fatalf("missing 色值 input")
	}
	tt.ClickAt(hexBox.X+hexBox.W+40, hexBox.Y+hexBox.H*0.5)
	tt.Frame()
	tt.Key(myui.Cmd, myui.KeyA)
	tt.Key(0, myui.KeyBackspace)
	tt.Type("#12C48A")
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if err := tt.Click("添加到自定义色板"); err != nil {
		t.Fatalf("Click 添加到自定义色板 failed: %v", err)
	}
	tt.Frame()
	if _, foundSavedRow := tt.Find("自定义色板"); !foundSavedRow || len(st.Settings.CustomColors) != 1 || st.Settings.CustomColors[0] != "#12C48A" {
		t.Fatalf("expected saved custom swatch #12C48A in CustomColors, got %v", st.Settings.CustomColors)
	}
	if err := tt.Click("移除自定义颜色"); err != nil {
		t.Fatalf("Click 移除自定义颜色 failed: %v", err)
	}
	tt.Frame()
	if _, stillSavedRow := tt.Find("自定义色板"); stillSavedRow || len(st.Settings.CustomColors) != 0 {
		t.Fatalf("expected 移除自定义颜色 to clear custom swatch row, got row=%v colors=%v", stillSavedRow, st.Settings.CustomColors)
	}
	if err := tt.Click("自定义"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Mosaic mode: displays mosaic-specific description ('马赛克粒度' / '马赛克笔刷与粒度')
	if err := tt.Click("马赛克"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("马赛克粒度") || tt.HasText("笔触粗细") {
		t.Fatalf("expected Rect Mosaic to display '马赛克粒度', texts=%v", tt.Texts())
	}
	if err := tt.Click("涂抹"); err != nil {
		t.Fatalf("Click 涂抹 failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("马赛克笔刷与粒度") {
		t.Fatalf("expected Brush Mosaic to display '马赛克笔刷与粒度', texts=%v", tt.Texts())
	}
}

func TestSymmetricWelcomeGnomeSettingsFiveCanvasStylesAndAlphaGrid(t *testing.T) {
	dir := t.TempDir()
	alphaPath := filepath.Join(dir, "translucent_badge.png")
	alphaImg := image.NewNRGBA(image.Rect(0, 0, 640, 480))
	for y := 0; y < 480; y++ {
		for x := 0; x < 640; x++ {
			a := uint8(255)
			if (x+y)%5 == 0 {
				a = 96
			}
			alphaImg.SetNRGBA(x, y, color.NRGBA{R: uint8((x * 255) / 640), G: 110, B: uint8((y * 255) / 480), A: a})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, alphaImg); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(alphaPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	st.SettingsPath = filepath.Join(dir, "settings.json")
	uiApp := NewAppUI(st)

	tt := myui.NewTester(uiApp.View, 1280, 820)
	tt.Frame()

	// 1. Welcome page: top-left brand-pill ("aicsiy") + centered horizontal Liquid Glass bar with 3 nested capsules
	brandRect, okBrand := tt.Find("aicsiy")
	if !okBrand || brandRect.X > 80 || brandRect.Y > 40 {
		t.Fatalf("expected top-left brand-pill 'aicsiy', got ok=%v rect=%+v", okBrand, brandRect)
	}
	// Empty canvas: no Welcome card or action capsules, just one quiet hint line.
	if _, ok := tt.Find(emptyStateHint(i18n.LangZH)); !ok {
		t.Fatalf("expected empty-canvas hint; texts=%v", tt.Texts())
	}
	for _, gone := range []string{"打开图片", "打开文件夹", "粘贴"} {
		if tt.HasText(gone) {
			t.Fatalf("empty canvas must not render Welcome action %q", gone)
		}
	}

	// 2. GNOME-style Settings: all 3 canvas presentation cards & Transparency Grid switch fit cleanly inside dialog
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsAppearance
	tt.Frame()
	dlgRect, okDlg := tt.Find("设置")
	if !okDlg {
		t.Fatalf("could not locate Settings dialog")
	}
	for _, want := range []string{"跟随系统", "深色", "浅色", "透明区域棋盘格"} {
		r, ok := tt.Find(want)
		if !ok {
			t.Fatalf("Settings missing %q", want)
		}
		if r.Y < dlgRect.Y || r.Y+r.H > dlgRect.Y+dlgRect.H {
			t.Fatalf("Settings item %q (%+v) clipped outside dialog (%+v)", want, r, dlgRect)
		}
	}

	// Toggle Transparency Grid off and back on -> persists cleanly
	if err := tt.Click("透明区域棋盘格"); err != nil {
		t.Fatalf("Click 透明区域棋盘格 failed: %v", err)
	}
	tt.Frame()
	if st.Settings.ShowAlphaGrid {
		t.Fatalf("expected ShowAlphaGrid=false after toggling switch")
	}
	if err := tt.Click("透明区域棋盘格"); err != nil {
		t.Fatalf("second Click 透明区域棋盘格 failed: %v", err)
	}
	tt.Frame()
	if !st.Settings.ShowAlphaGrid {
		t.Fatalf("expected ShowAlphaGrid=true after toggling switch back")
	}
	st.SettingsOpen = false
	tt.Frame()

	// 3. Open translucent PNG & cycle all 3 canvas forms via 'B' key (including Ambient Glow & Studio Matte)
	if err := st.OpenPath(alphaPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	tt.Frame()
	if _, cur, _ := st.CurrentAsset(); cur == nil || !cur.HasAlpha {
		t.Fatalf("expected decoded asset with HasAlpha=true, got %+v", cur)
	}

	wantOrder := []app.ThemeMode{
		app.ThemeDark,
		app.ThemeLight,
		app.ThemeSystem,
	}
	for _, wantMode := range wantOrder {
		tt.Key(0, myui.KeyB)
		tt.Frame()
		if st.ThemeMode != wantMode {
			t.Fatalf("B key theme cycle mismatch: got %v, want %v", st.ThemeMode, wantMode)
		}
	}
}

func TestInspectDeleteRotationSessionCtrlWUnifiedUndoSettingsScrollAndEraserText(t *testing.T) {
	dir := t.TempDir()
	img1 := filepath.Join(dir, "01_one.png")
	img2 := filepath.Join(dir, "02_two.png")
	writeTestPNG(t, img1, 800, 600, color.RGBA{R: 40, G: 80, B: 140, A: 255})
	writeTestPNG(t, img2, 600, 600, color.RGBA{R: 120, G: 160, B: 60, A: 255})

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
	tr := uiApp.tr()

	// 1. KeyDelete in Inspect mode prompts ConfirmDelete by default, and Enter confirms TrashFile -> advances to img2
	tt.Key(0, myui.KeyDelete)
	tt.Frame()
	if !uiApp.confirmDeleteOpen || host.trashCount != 0 {
		t.Fatalf("KeyDelete with default ConfirmDelete: confirmOpen=%v trashCount=%d", uiApp.confirmDeleteOpen, host.trashCount)
	}
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if host.trashCount != 1 || host.trashedPath != img1 {
		t.Fatalf("KeyDelete confirmed in Inspect: trashCount=%d trashedPath=%q want count=1 path=%q", host.trashCount, host.trashedPath, img1)
	}
	waitReady(t, st)
	tt.Frame()

	// 2. Rotation-only session survives QuickEdit <-> Annotate switch & Done prompts savePromptExit
	st.EnterQuickEdit(false)
	tt.Frame()
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	if err := tt.Click(tr.RotateCW); err != nil {
		t.Fatalf("Click %q failed: %v (texts=%v)", tr.RotateCW, err, tt.Texts())
	}
	tt.Frame()
	if st.Viewport.Rotation90 != 90 {
		t.Fatalf("expected Rotation90=90 after RotateCW, got %d", st.Viewport.Rotation90)
	}
	if err := tt.Click("Annotate"); err != nil {
		t.Fatalf("Click Annotate failed: %v (texts=%v)", err, tt.Texts())
	}
	tt.Frame()
	if st.Viewport.Rotation90 != 90 {
		t.Fatalf("expected Rotation90=90 preserved across QuickEdit -> Annotate switch, got %d", st.Viewport.Rotation90)
	}
	if err := tt.Click(tr.ModeInspect); err != nil {
		t.Fatalf("Click %q failed: %v", tr.ModeInspect, err)
	}
	tt.Frame()
	if uiApp.savePrompt != savePromptExit {
		t.Fatalf("expected Done with rotation-only edit to show savePromptExit, got %v", uiApp.savePrompt)
	}
	// Cancel confirmation modal and verify Ctrl+W also prompts instead of closing while dirty
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	// 3. Ctrl+W prompts unsaved confirmation instead of closing immediately when dirty
	tt.Key(myui.Cmd, myui.KeyW)
	tt.Frame()
	if host.closed != 0 || uiApp.savePrompt != savePromptSwitch {
		t.Fatalf("expected Ctrl+W when dirty to prompt savePromptSwitch without closing, closed=%d prompt=%v", host.closed, uiApp.savePrompt)
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	// 4. Unified undo preserves annotation steps across QuickEdit <-> Annotate & single-step undo after Reset
	if err := tt.Click(tr.ToolArrow); err != nil {
		t.Fatalf("Click %q failed: %v", tr.ToolArrow, err)
	}
	tt.Frame()
	dst := st.Viewport.DisplayRect(st.StageW, st.StageH, 600, 600, st.ActiveInsets())
	if dst.W <= 20 || dst.H <= 20 {
		t.Fatalf("invalid stage rect: %+v", dst)
	}
	tt.Press(dst.X+dst.W*0.30, dst.Y+dst.H*0.30)
	tt.Move(dst.X+dst.W*0.50, dst.Y+dst.H*0.50)
	tt.Release(dst.X+dst.W*0.50, dst.Y+dst.H*0.50)
	tt.Frame()
	if len(uiApp.Annotations.Items) != 1 {
		t.Fatalf("expected 1 Arrow annotation, got %d", len(uiApp.Annotations.Items))
	}
	if err := tt.Click(tr.EditTabAdjust); err != nil {
		t.Fatalf("Click %q failed: %v", tr.EditTabAdjust, err)
	}
	tt.Frame()
	tt.Key(myui.Cmd, myui.KeyZ)
	tt.Frame()
	if len(uiApp.Annotations.Items) != 0 || st.Viewport.Rotation90 != 90 {
		t.Fatalf("first Cmd+Z in Adjust should undo Arrow only: anns=%d rot=%d", len(uiApp.Annotations.Items), st.Viewport.Rotation90)
	}
	tt.Key(myui.Cmd, myui.KeyZ)
	tt.Frame()
	if st.Viewport.Rotation90 != 0 {
		t.Fatalf("second Cmd+Z should undo RotateCW back to 0, got %d", st.Viewport.Rotation90)
	}
	tt.Key(myui.Cmd|myui.Shift, myui.KeyZ)
	tt.Frame()
	tt.Key(myui.Cmd|myui.Shift, myui.KeyZ)
	tt.Frame()
	if st.Viewport.Rotation90 != 90 || len(uiApp.Annotations.Items) != 1 {
		t.Fatalf("expected Cmd+Shift+Z to redo Rotation90 & Arrow: rot=%d anns=%d", st.Viewport.Rotation90, len(uiApp.Annotations.Items))
	}
	if err := tt.Click(tr.Reset); err != nil {
		t.Fatalf("Click %q failed: %v", tr.Reset, err)
	}
	tt.Frame()
	if st.Viewport.Rotation90 != 0 || len(uiApp.Annotations.Items) != 0 {
		t.Fatalf("Reset did not clear Rotation90 & Annotations: rot=%d anns=%d", st.Viewport.Rotation90, len(uiApp.Annotations.Items))
	}
	tt.Key(myui.Cmd, myui.KeyZ)
	tt.Frame()
	if st.Viewport.Rotation90 != 90 || len(uiApp.Annotations.Items) != 1 {
		t.Fatalf("single Cmd+Z after Reset must restore both Rotation90 & Annotations: rot=%d anns=%d", st.Viewport.Rotation90, len(uiApp.Annotations.Items))
	}

	// 5. Object Eraser with multiple Text items deletes targeted Text items without textRects index drift
	if err := tt.Click("Annotate"); err != nil {
		t.Fatalf("Click Annotate failed: %v", err)
	}
	tt.Frame()
	uiApp.Annotations.Clear()
	uiApp.Annotations.Push(editor.Annotation{
		Kind:      editor.AnnotateText,
		X0:        0.22,
		Y0:        0.22,
		X1:        0.22,
		Y1:        0.22,
		Text:      "First Label",
		TextScale: 0.04,
		Color:     color.NRGBA{R: 255, G: 255, B: 255, A: 255},
		Opacity:   1,
	})
	uiApp.Annotations.Push(editor.Annotation{
		Kind:      editor.AnnotateText,
		X0:        0.60,
		Y0:        0.65,
		X1:        0.60,
		Y1:        0.65,
		Text:      "Second Label",
		TextScale: 0.04,
		Color:     color.NRGBA{R: 255, G: 255, B: 255, A: 255},
		Opacity:   1,
	})
	tt.Frame()
	if err := tt.Click(tr.ToolEraser); err != nil {
		t.Fatalf("Click %q failed: %v", tr.ToolEraser, err)
	}
	tt.Frame()
	if err := tt.Click(tr.EraserModeObject); err != nil {
		t.Fatalf("Click %q failed: %v", tr.EraserModeObject, err)
	}
	tt.Frame()
	dst = st.Viewport.DisplayRect(st.StageW, st.StageH, 600, 600, st.ActiveInsets())
	// Sweep over First Label (near normalized (0.24, 0.24))
	tt.Press(dst.X+dst.W*0.23, dst.Y+dst.H*0.24)
	tt.Move(dst.X+dst.W*0.26, dst.Y+dst.H*0.24)
	tt.Release(dst.X+dst.W*0.26, dst.Y+dst.H*0.24)
	tt.Frame()
	if len(uiApp.Annotations.Items) != 1 || uiApp.Annotations.Items[0].Text != "Second Label" {
		t.Fatalf("expected deleting First Label to leave only Second Label, got %+v", uiApp.Annotations.Items)
	}
	// Sweep over Second Label (near normalized (0.62, 0.67)) — fails if textRects kept stale index 1 instead of 0
	tt.Press(dst.X+dst.W*0.61, dst.Y+dst.H*0.67)
	tt.Move(dst.X+dst.W*0.64, dst.Y+dst.H*0.67)
	tt.Release(dst.X+dst.W*0.64, dst.Y+dst.H*0.67)
	tt.Frame()
	if len(uiApp.Annotations.Items) != 0 {
		t.Fatalf("expected sweeping Second Label after index shift to delete it, got %+v", uiApp.Annotations.Items)
	}

	// 6. Settings slider scroll wheel (InputScroll) updates setting value (Export JPEG quality)
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsExport
	tt.Frame()
	qualLblRect, ok := tt.Find(tr.SetJpegQualTitle)
	if !ok {
		t.Fatalf("could not find settings slider label %q", tr.SetJpegQualTitle)
	}
	qualValRect, ok := tt.Find("92%")
	if !ok {
		t.Fatalf("could not find 92%% readout next to %q", tr.SetJpegQualTitle)
	}
	beforeQual := st.Settings.JPEGQuality
	sliderX := (qualLblRect.X + qualLblRect.W + qualValRect.X) * 0.5
	sliderY := qualLblRect.Y + qualLblRect.H*0.5
	tt.Scroll(sliderX, sliderY, 0, 24)
	tt.Frame()
	if st.Settings.JPEGQuality == beforeQual {
		t.Fatalf("expected InputScroll on Settings slider to update JPEGQuality from %d", beforeQual)
	}
}

func TestDeduplicatedUIMultiPassCropAndEditHistory(t *testing.T) {
	dir := t.TempDir()
	img1 := filepath.Join(dir, "01_wide.png")
	img2 := filepath.Join(dir, "02_square.png")
	writeTestPNG(t, img1, 1200, 800, color.RGBA{R: 50, G: 110, B: 180, A: 255})
	writeTestPNG(t, img2, 1000, 1000, color.RGBA{R: 160, G: 120, B: 60, A: 255})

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
	tr := uiApp.tr()

	// 1. UI Deduplication in Inspect mode: no Fit/1:1 on top bar, no duplicate 1/2 in Inspector specs header
	if tt.HasText(tr.Fit) || tt.HasText(tr.ActualSize) {
		t.Fatalf("Inspect top bar must not duplicate %q/%q alongside bottom zoom pill; texts=%v", tr.Fit, tr.ActualSize, tt.Texts())
	}
	idxCount := 0
	for _, s := range tt.Texts() {
		if s == "1 / 2" || s == "1/2" {
			idxCount++
		}
	}
	if idxCount != 1 {
		t.Fatalf("expected image index indicator once (title pill only), found %d times in %v", idxCount, tt.Texts())
	}

	// 2. UI Deduplication in Crop tab: Rotate/Flip/Straighten/ResetCrop consolidated in centered bottom dock; none duplicated in right sidebar
	st.EnterQuickEdit(false)
	tt.Frame()
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	if err := tt.Click(tr.CropTool); err != nil {
		t.Fatalf("Click %q tab failed: %v", tr.CropTool, err)
	}
	tt.Frame()
	tt.Advance(350 * time.Millisecond)
	tt.Frame()

	for _, dockLbl := range []string{tr.FlipH, tr.FlipV, tr.ResetCropBtn, tr.RotateCW, tr.RotateCCW, tr.ApplyCropBtn} {
		r, ok := tt.Find(dockLbl)
		if !ok || r.Y < 700 {
			t.Fatalf("expected Crop control %q in bottom dock (Y>=700), ok=%v rect=%+v", dockLbl, ok, r)
		}
	}
	stageW := float32(1280) - DrawerExpandedWidth
	dialRect, ok := tt.Find("Straighten Dial")
	if !ok {
		t.Fatalf("Straighten Dial missing in Crop tab")
	}
	if diff := math.Abs(float64(dialRect.X+dialRect.W*0.5 - stageW*0.5)); diff > 0.5 {
		t.Fatalf("Straighten Dial off-center with Flip/ResetCrop wings: diff=%.2f", diff)
	}
	if tt.HasText(tr.TransformHeading) || tt.HasText("0.0°") {
		t.Fatalf("Right Crop sidebar must not duplicate dock Transform/Straighten controls; texts=%v", tt.Texts())
	}
	for _, wantStudio := range []string{tr.AspectHeading, "1200 × 800", "21:9", "2.35:1", "4:5", tr.ExactCropHeading, tr.CropAlignHeading, tr.ExpandFullCropBtn, tr.CropGridLabel, tr.GridGolden} {
		if !tt.HasText(wantStudio) {
			t.Fatalf("Crop sidebar missing %q; texts=%v", wantStudio, tt.Texts())
		}
	}
	for _, unwanted := range []string{"Mask", "Blackout", "外框遮罩", "Pixels", "像素 px", "定格画幅", "Lock Frame"} {
		if tt.HasText(unwanted) {
			t.Fatalf("Crop sidebar must not contain removed clutter %q; texts=%v", unwanted, tt.Texts())
		}
	}

	// Uncropped initial state: Apply Crop is inactive (no-op click)
	if uiApp.hasPendingCrop() {
		t.Fatalf("expected initial uncropped state to have no pending crop")
	}
	if err := tt.Click(tr.ApplyCropBtn); err != nil {
		t.Fatalf("Click %q failed: %v", tr.ApplyCropBtn, err)
	}
	tt.Frame()
	if len(uiApp.editUndo) != 0 || !uiApp.Recipe.Crop.IsFull() {
		t.Fatalf("expected Apply Crop when uncropped to be inactive no-op: undo=%d crop=%+v", len(uiApp.editUndo), uiApp.Recipe.Crop)
	}

	// Exact Pixel Crop (800 x 500 -> Set) + Quick Align (Center Box) + Grid mode updates draft only until Apply Crop!
	if err := tt.Click("Exact Width"); err != nil {
		t.Fatalf("Click Exact Width failed: %v", err)
	}
	tt.Key(myui.Cmd, myui.KeyA)
	tt.Type("800")
	tt.Frame()
	if err := tt.Click("Exact Height"); err != nil {
		t.Fatalf("Click Exact Height failed: %v", err)
	}
	tt.Key(myui.Cmd, myui.KeyA)
	tt.Type("500")
	tt.Frame()
	if err := tt.Click(tr.ExactApplyBtn); err != nil {
		t.Fatalf("Click %q failed: %v", tr.ExactApplyBtn, err)
	}
	tt.Frame()
	draft := uiApp.effectiveDraftCrop()
	if gotW, gotH := int(math.Round(1200*draft.Width())), int(math.Round(800*draft.Height())); gotW != 800 || gotH != 500 {
		t.Fatalf("Exact Pixel Crop draft got %dx%d, want 800x500", gotW, gotH)
	}
	if !uiApp.Recipe.Crop.IsFull() || !uiApp.hasPendingCrop() {
		t.Fatalf("expected Exact Pixel Crop to stay pending until Apply Crop: recipe=%+v pending=%v", uiApp.Recipe.Crop, uiApp.hasPendingCrop())
	}
	if err := tt.Click(tr.GridGolden); err != nil {
		t.Fatalf("Click %q grid mode failed: %v", tr.GridGolden, err)
	}
	tt.Frame()
	if uiApp.cropUI.gridMode != 1 {
		t.Fatalf("expected gridMode=1, got %d", uiApp.cropUI.gridMode)
	}
	if err := tt.Click(tr.CropCenterBtn); err != nil {
		t.Fatalf("Click %q failed: %v", tr.CropCenterBtn, err)
	}
	tt.Frame()
	draft = uiApp.effectiveDraftCrop()
	if math.Abs((draft.Left+draft.Right)*0.5-0.5) > 0.01 {
		t.Fatalf("expected Center Box to center draft crop horizontally: %+v", draft)
	}

	// Pressing Esc inside Crop tab cancels an uncommitted draft cleanly; whereas switching tabs auto-commits so user crops are never lost!
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if !st.CropActive || !uiApp.Recipe.Crop.IsFull() || uiApp.hasPendingCrop() {
		t.Fatalf("expected Esc inside Crop tab to cancel pending draft cleanly: active=%v crop=%+v pending=%v", st.CropActive, uiApp.Recipe.Crop, uiApp.hasPendingCrop())
	}
	if err := tt.Click("16:9"); err != nil {
		t.Fatalf("Click 16:9 before tab switch failed: %v", err)
	}
	tt.Frame()
	if !uiApp.hasPendingCrop() {
		t.Fatalf("expected 16:9 to stage a pending crop")
	}
	if err := tt.Click(tr.EditTabAdjust); err != nil {
		t.Fatalf("Click %q tab failed: %v", tr.EditTabAdjust, err)
	}
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if st.CropActive || uiApp.Recipe.Crop.IsFull() {
		t.Fatalf("expected switching from Crop to Adjust tab to auto-commit pending crop: active=%v crop=%+v", st.CropActive, uiApp.Recipe.Crop)
	}
	// Reset back to full uncropped canvas for the Multi-Pass cropping scenario below
	uiApp.discardCurrentEdits()
	st.EnterQuickEdit(false)
	tt.Frame()
	if err := tt.Click(tr.CropTool); err != nil {
		t.Fatalf("Re-enter %q tab failed: %v", tr.CropTool, err)
	}
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if uiApp.hasPendingCrop() || !uiApp.Recipe.Crop.IsFull() {
		t.Fatalf("expected clean uncropped state upon fresh Crop tab entry")
	}

	// 3. Multi-Pass Non-Destructive Cropping inside Crop tab (Pass 1: 16:9 -> Apply (stays in Crop) -> Pass 2: 1:1 -> Apply -> Full Image)
	if err := tt.Click("16:9"); err != nil {
		t.Fatalf("Click 16:9 failed: %v", err)
	}
	tt.Frame()
	pass1Draft := uiApp.effectiveDraftCrop()
	if !uiApp.Recipe.Crop.IsFull() || !uiApp.hasPendingCrop() {
		t.Fatalf("expected 16:9 selection to set pending draft while Recipe.Crop remains full")
	}
	if err := tt.Click(tr.ApplyCropBtn); err != nil {
		t.Fatalf("Click %q failed: %v", tr.ApplyCropBtn, err)
	}
	tt.Frame()
	if !st.CropActive || st.EditTab != app.EditTabCrop {
		t.Fatalf("expected Apply Crop to stay in Crop tab: active=%v tab=%v", st.CropActive, st.EditTab)
	}
	if !uiApp.Recipe.Crop.EqualApprox(pass1Draft) || !uiApp.Recipe.EffectiveCropBase().EqualApprox(pass1Draft) || uiApp.hasPendingCrop() {
		t.Fatalf("expected Apply Crop to commit Pass 1 %+v and lock CropBase without pending draft: crop=%+v base=%+v pending=%v",
			pass1Draft, uiApp.Recipe.Crop, uiApp.Recipe.EffectiveCropBase(), uiApp.hasPendingCrop())
	}
	bw, bh := uiApp.displayedBaseSize(1200, 800)
	if math.Abs(float64(bw-1200)) > 2 || math.Abs(float64(bh-675)) > 2 {
		t.Fatalf("expected displayedBaseSize after 16:9 pass1 ~1200x675, got %.1fx%.1f", bw, bh)
	}

	// Pass 2 directly inside Crop tab: 1:1 narrows inside 16:9 -> Apply Crop commits Pass 2 and resets Apply button state!
	if err := tt.Click("1:1"); err != nil {
		t.Fatalf("Click 1:1 for Pass 2 failed: %v", err)
	}
	tt.Frame()
	pass2Draft := uiApp.effectiveDraftCrop()
	if pass2Draft.Width() >= pass1Draft.Width()-0.05 {
		t.Fatalf("expected 1:1 Pass 2 inside 16:9 Pass 1 to narrow horizontal crop: pass1=%+v pass2=%+v", pass1Draft, pass2Draft)
	}
	if !uiApp.Recipe.Crop.EqualApprox(pass1Draft) || !uiApp.hasPendingCrop() {
		t.Fatalf("expected Pass 2 draft to stay pending before Apply Crop: crop=%+v pending=%v", uiApp.Recipe.Crop, uiApp.hasPendingCrop())
	}
	if err := tt.Click(tr.ApplyCropBtn); err != nil {
		t.Fatalf("Click %q for Pass 2 failed: %v", tr.ApplyCropBtn, err)
	}
	tt.Frame()
	if !st.CropActive || !uiApp.Recipe.Crop.EqualApprox(pass2Draft) || !uiApp.Recipe.EffectiveCropBase().EqualApprox(pass2Draft) || uiApp.hasPendingCrop() {
		t.Fatalf("expected Pass 2 Apply Crop to commit %+v and stay in Crop tab: active=%v crop=%+v base=%+v pending=%v",
			pass2Draft, st.CropActive, uiApp.Recipe.Crop, uiApp.Recipe.EffectiveCropBase(), uiApp.hasPendingCrop())
	}
	// Clicking Apply Crop when already committed (no pending delta) is a no-op
	undoCountAfterPass2 := len(uiApp.editUndo)
	if err := tt.Click(tr.ApplyCropBtn); err != nil {
		t.Fatalf("Click %q when clean failed: %v", tr.ApplyCropBtn, err)
	}
	tt.Frame()
	if len(uiApp.editUndo) != undoCountAfterPass2 {
		t.Fatalf("expected inactive Apply Crop click to record no history snapshot: got %d want %d", len(uiApp.editUndo), undoCountAfterPass2)
	}
	if err := tt.Click(tr.ExpandFullCropBtn); err != nil {
		t.Fatalf("Click %q failed: %v", tr.ExpandFullCropBtn, err)
	}
	tt.Frame()
	if !uiApp.Recipe.EffectiveCropBase().IsFull() || !uiApp.Recipe.Crop.EqualApprox(pass2Draft) || uiApp.hasPendingCrop() {
		t.Fatalf("Full Image should reveal full bounds while preserving Pass 2 Crop: base=%+v crop=%+v pending=%v", uiApp.Recipe.CropBase, uiApp.Recipe.Crop, uiApp.hasPendingCrop())
	}

	// 4. UI Deduplication in Annotate bottom dock (no Clear icon in dock) + Interactive Edit History timeline jumps
	if err := tt.Click(tr.Reset); err != nil {
		t.Fatalf("Click %q failed: %v", tr.Reset, err)
	}
	tt.Frame()
	// Reset leaves 1 history step ("Reset All"); re-open clean session via Discard + re-enter QuickEdit
	uiApp.discardCurrentEdits()
	uiApp.State.EnterQuickEdit(false)
	tt.Frame()
	tt.Advance(350 * time.Millisecond)
	tt.Frame()

	// Step 1: Rotate CW in Adjust dock
	if err := tt.Click(tr.RotateCW); err != nil {
		t.Fatalf("Click %q failed: %v", tr.RotateCW, err)
	}
	tt.Frame()

	// Step 2: Crop 1:1 & Apply Crop (stays in Crop tab) -> click Adjust tab
	if err := tt.Click(tr.CropTool); err != nil {
		t.Fatalf("Click %q failed: %v", tr.CropTool, err)
	}
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("1:1"); err != nil {
		t.Fatalf("Click 1:1 failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click(tr.ApplyCropBtn); err != nil {
		t.Fatalf("Click %q failed: %v", tr.ApplyCropBtn, err)
	}
	tt.Frame()
	if err := tt.Click(tr.EditTabAdjust); err != nil {
		t.Fatalf("Click %q failed: %v", tr.EditTabAdjust, err)
	}
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	// Step 3: Adjust Exposure slider via scroll wheel
	expLblRect, ok := tt.Find(tr.Exposure)
	if !ok {
		t.Fatalf("could not find %q slider label in Adjust tab", tr.Exposure)
	}
	tt.Scroll(expLblRect.X+80, expLblRect.Y+expLblRect.H+12, 0, -24)
	tt.Frame()
	if math.Abs(uiApp.Recipe.Exposure) < 0.01 {
		t.Fatalf("expected scroll on Exposure slider to change Recipe.Exposure, got %.3f", uiApp.Recipe.Exposure)
	}

	// Step 4: Switch to Annotate tab, add Arrow & verify bottom dock has no duplicate Clear button
	if err := tt.Click(tr.AnnotateTool); err != nil {
		t.Fatalf("Click %q failed: %v", tr.AnnotateTool, err)
	}
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	dst := st.Viewport.DisplayRect(st.StageW, st.StageH, 800, 800, st.ActiveInsets())
	tt.Press(dst.X+dst.W*0.25, dst.Y+dst.H*0.25)
	tt.Move(dst.X+dst.W*0.65, dst.Y+dst.H*0.65)
	tt.Release(dst.X+dst.W*0.65, dst.Y+dst.H*0.65)
	tt.Frame()
	if len(uiApp.Annotations.Items) != 1 {
		t.Fatalf("expected 1 Arrow annotation before testing Edit History, got %d", len(uiApp.Annotations.Items))
	}
	if clrRect, hasClr := tt.Find(tr.Clear); !hasClr || clrRect.X < stageW || clrRect.Y >= 700 {
		t.Fatalf("expected single %q button in right sidebar only (X>=%.0f, Y<700), got has=%v rect=%+v", tr.Clear, stageW, hasClr, clrRect)
	}

	// Open Top-Right Edit History Popover inside unified 44px top bar -> jump to Initial, then forward to Add Arrow, then Esc
	histBtnRect, hasHist := tt.Find(tr.HistoryHeading)
	if !hasHist || histBtnRect.Y >= topBarHeight {
		t.Fatalf("expected %q button in unified %.0fpx top bar, has=%v rect=%+v", tr.HistoryHeading, topBarHeight, hasHist, histBtnRect)
	}
	if err := tt.Click(tr.HistoryHeading); err != nil {
		t.Fatalf("Click %q popover button failed: %v", tr.HistoryHeading, err)
	}
	tt.Frame()
	if !uiApp.historyPopoverOpen {
		t.Fatalf("expected clicking %q button to open top-right Edit History popover", tr.HistoryHeading)
	}
	addArrowLbl := fmt.Sprintf(tr.HistoryAddAnnFmt, tr.ToolArrow)
	for _, want := range []string{tr.HistoryOriginal, tr.RotateCW, tr.HistoryCropFmt, tr.Exposure, addArrowLbl} {
		if !tt.HasText(want) {
			t.Fatalf("Edit History missing %q; texts=%v", want, tt.Texts())
		}
	}

	if err := tt.Click(tr.HistoryOriginal); err != nil {
		t.Fatalf("Click %q in Edit History failed: %v", tr.HistoryOriginal, err)
	}
	tt.Frame()
	if st.Viewport.Rotation90 != 0 || !uiApp.Recipe.Crop.IsFull() || math.Abs(uiApp.Recipe.Exposure) > 0.005 || len(uiApp.Annotations.Items) != 0 {
		t.Fatalf("jumping to %q did not restore original state: rot=%d crop=%+v exp=%.3f anns=%d", tr.HistoryOriginal, st.Viewport.Rotation90, uiApp.Recipe.Crop, uiApp.Recipe.Exposure, len(uiApp.Annotations.Items))
	}

	if err := tt.Click(addArrowLbl); err != nil {
		t.Fatalf("Click %q in Edit History failed: %v", addArrowLbl, err)
	}
	tt.Frame()
	if st.Viewport.Rotation90 != 90 || uiApp.Recipe.Crop.IsFull() || math.Abs(uiApp.Recipe.Exposure) < 0.01 || len(uiApp.Annotations.Items) != 1 {
		t.Fatalf("jumping forward to %q did not restore full edit state: rot=%d crop=%+v exp=%.3f anns=%d", addArrowLbl, st.Viewport.Rotation90, uiApp.Recipe.Crop, uiApp.Recipe.Exposure, len(uiApp.Annotations.Items))
	}

	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if uiApp.historyPopoverOpen || st.Mode != app.ModeAnnotate {
		t.Fatalf("expected Escape to close Edit History popover without exiting Annotate mode: open=%v mode=%v", uiApp.historyPopoverOpen, st.Mode)
	}
}

func TestProQuickEditDarkroomDockPerspectiveCurveHSLAndCrossImageRecipe(t *testing.T) {
	dir := t.TempDir()
	img1 := filepath.Join(dir, "01_warm_hazy.png")
	img2 := filepath.Join(dir, "02_second.png")
	writeTestPNG(t, img1, 1000, 700, color.RGBA{R: 185, G: 155, B: 115, A: 255})
	writeTestPNG(t, img2, 1000, 700, color.RGBA{R: 90, G: 120, B: 160, A: 255})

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
	tr := uiApp.tr()

	st.EnterQuickEdit(false)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	// 1. Verify Adjust 4-cluster bottom Darkroom Console & progressive-disclosure sidebar (Curve & HSL collapsed by default!)
	for _, dockItem := range []string{tr.AutoEnhanceBtn, tr.WBEyedropperBtn, tr.ClipWarnBtn, tr.CompareTool, tr.CopyRecipeBtn} {
		r, ok := tt.Find(dockItem)
		if !ok || r.Y < 700 {
			t.Fatalf("expected Adjust bottom dock item %q at Y>=700, ok=%v rect=%+v", dockItem, ok, r)
		}
	}
	if _, expanded := tt.Find("Tone Curve Plot"); expanded {
		t.Fatalf("expected Curve & HSL group to stay collapsed by default for an uncluttered sidebar")
	}

	// 2. Auto Enhance toggle & WB Eyedropper stage click calibration
	if err := tt.Click(tr.AutoEnhanceBtn); err != nil {
		t.Fatalf("Click %q failed: %v", tr.AutoEnhanceBtn, err)
	}
	tt.Frame()
	if !uiApp.adjustUI.autoActive || !uiApp.Recipe.HasColorEdits() {
		t.Fatalf("expected Auto Enhance to populate color recipe")
	}
	// Clicking Auto again restores clean pre-Auto state
	if err := tt.Click(tr.AutoEnhanceBtn); err != nil {
		t.Fatalf("Second click %q failed: %v", tr.AutoEnhanceBtn, err)
	}
	tt.Frame()
	if uiApp.adjustUI.autoActive || uiApp.Recipe.HasColorEdits() {
		t.Fatalf("expected second Auto Enhance click to restore original sliders")
	}

	// WB Picker: click bottom [吸管] -> click center of warm-cast image -> Warmth becomes negative (cooler) to neutralize!
	if err := tt.Click(tr.WBEyedropperBtn); err != nil {
		t.Fatalf("Click %q failed: %v", tr.WBEyedropperBtn, err)
	}
	tt.Frame()
	stageW := float32(1280) - DrawerExpandedWidth
	dst := st.Viewport.DisplayRect(stageW, 800, 1000, 700, st.ActiveInsets())
	tt.ClickAt(dst.X+dst.W*0.5, dst.Y+dst.H*0.5)
	tt.Frame()
	if uiApp.adjustUI.wbPickerActive || uiApp.Recipe.Warmth >= -5 {
		t.Fatalf("expected WB Eyedropper click on warm image to calibrate negative Warmth and close picker: active=%v warmth=%.1f",
			uiApp.adjustUI.wbPickerActive, uiApp.Recipe.Warmth)
	}

	// 3. Fuji Film Preset unfolds contextual Intensity slider; unfolding Curve & HSL enables Curve & HSL edits
	if err := tt.Click(tr.PresetFuji); err != nil {
		t.Fatalf("Click %q preset failed: %v", tr.PresetFuji, err)
	}
	tt.Frame()
	if !tt.HasText(tr.PresetStrength) || uiApp.Recipe.Blacks < 10 {
		t.Fatalf("expected Fuji preset to reveal %q slider and lift Blacks (got %.1f)", tr.PresetStrength, uiApp.Recipe.Blacks)
	}
	if err := tt.Click(tr.ToneCurveTab); err != nil {
		t.Fatalf("Click %q sub-tab failed: %v", tr.ToneCurveTab, err)
	}
	tt.Frame()
	curveRect, ok := tt.Find("Tone Curve Plot")
	if !ok {
		t.Fatalf("expected unfolding Curve & HSL to mount Tone Curve Plot")
	}
	// Click-drag on upper-right quadrant of Curve plot to add an S-curve highlight boost knot
	kx, ky := curveRect.X+curveRect.W*0.72, curveRect.Y+curveRect.H*0.20
	tt.Press(kx, ky)
	tt.Move(kx, ky-12)
	tt.Release(kx, ky-12)
	tt.Frame()
	if !uiApp.Recipe.HasCurveEdits() {
		t.Fatalf("expected dragging inside Tone Curve Plot to create non-identity CurveMaster")
	}

	tt.Key(myui.Cmd|myui.Shift, myui.KeyC)
	tt.Frame()
	if !uiApp.hasCopiedRecipe {
		t.Fatalf("expected Ctrl+Shift+C to copy active color recipe")
	}
	uiApp.requestFinishEditing()
	tt.Frame()
	if err := tt.Click(tr.DontSaveBtn); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !st.NextImage() {
		t.Fatal("cannot navigate after leaving Quick Edit")
	}
	waitReady(t, st)
	st.EnterQuickEdit(false)
	tt.Frame()
	if uiApp.Recipe.HasColorEdits() {
		t.Fatalf("expected second image to start unedited")
	}
	tt.Key(myui.Cmd|myui.Shift, myui.KeyV)
	tt.Frame()
	if !uiApp.Recipe.HasCurveEdits() || uiApp.Recipe.Blacks < 10 {
		t.Fatalf("expected Ctrl+Shift+V on second image to paste Fuji + Curve recipe: blacks=%.1f curve=%v",
			uiApp.Recipe.Blacks, uiApp.Recipe.HasCurveEdits())
	}

	// 5. Crop Tab: Zero-vertical-intrusion Tri-Mode Dial (Vertical Perspective) + Straighten Ruler + Golden Spiral (O) + Swap (X)
	if err := tt.Click(tr.CropTool); err != nil {
		t.Fatalf("Click %q tab failed: %v", tr.CropTool, err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	if gotInsets := st.ActiveInsets(); gotInsets.Bottom != 64 {
		t.Fatalf("Crop bottom inset must remain compact 64 DIP (52px docked wheel bar + 12px margin), got %.1f", gotInsets.Bottom)
	}
	dialRect, ok := tt.Find("Straighten Dial")
	if !ok || math.Abs(float64(dialRect.X+dialRect.W*0.5-stageW*0.5)) > 0.5 {
		t.Fatalf("Straighten Dial must remain centered on stageW*0.5: rect=%+v stageW=%.1f", dialRect, stageW)
	}

	// Switch dial to Vertical Perspective & drag
	if err := tt.Click(tr.PerspectiveVTitle); err != nil {
		t.Fatalf("Click %q mode failed: %v", tr.PerspectiveVTitle, err)
	}
	tt.Frame()
	dx0, dy0 := dialRect.X+dialRect.W*0.5, dialRect.Y+dialRect.H*0.55
	tt.Press(dx0, dy0)
	tt.Move(dx0-60, dy0)
	tt.Release(dx0-60, dy0)
	tt.Frame()
	if uiApp.Recipe.PerspectiveV < 2.0 {
		t.Fatalf("expected dragging dial in Vertical Perspective mode to set PerspectiveV > 2.0, got %.2f", uiApp.Recipe.PerspectiveV)
	}

	// Straighten Ruler: click [拉直] -> drag tilted line across canvas -> auto-levels StraightenDeg!
	if err := tt.Click(tr.RulerToolBtn); err != nil {
		t.Fatalf("Click %q failed: %v", tr.RulerToolBtn, err)
	}
	tt.Frame()
	cropDst := st.Viewport.DisplayRect(stageW, 800, 1000, 700, st.ActiveInsets())
	rx0, ry0 := cropDst.X+cropDst.W*0.25, cropDst.Y+cropDst.H*0.50
	tt.Press(rx0, ry0)
	tt.Move(rx0+180, ry0+32)
	tt.Release(rx0+180, ry0+32)
	tt.Frame()
	if uiApp.cropUI.rulerActive || math.Abs(uiApp.Recipe.StraightenDeg) < 5.0 {
		t.Fatalf("expected Straighten Ruler drag to level StraightenDeg (got %.2f°) and exit ruler mode", uiApp.Recipe.StraightenDeg)
	}

	// Select 16:9 -> press X to swap to portrait 9:16 -> press Shift+O twice to engage & flip Golden Spiral
	if err := tt.Click("16:9"); err != nil {
		t.Fatalf("Click 16:9 failed: %v", err)
	}
	tt.Frame()
	tt.Key(0, myui.KeyX)
	tt.Frame()
	if uiApp.Recipe.Aspect != editor.Aspect9x16 {
		t.Fatalf("expected X key to swap 16:9 to 9:16, got %v", uiApp.Recipe.Aspect)
	}
	tt.Key(myui.Shift, myui.KeyO)
	tt.Frame()
	tt.Key(myui.Shift, myui.KeyO)
	tt.Frame()
	if uiApp.cropUI.gridMode != 2 || uiApp.cropUI.spiralFlip != 1 {
		t.Fatalf("expected Shift+O to activate Golden Spiral (mode=2) and rotate orientation (flip=1), got mode=%d flip=%d",
			uiApp.cropUI.gridMode, uiApp.cropUI.spiralFlip)
	}
}

func TestPolishFixesCursorsDiagonalsLayoutInspectorAndSVG(t *testing.T) {
	samplesDir := filepath.Clean(filepath.Join("..", "..", "testdata", "samples"))
	svgPath := filepath.Join(samplesDir, "06_bird_wing_skeleton.svg")
	pefPath := filepath.Join(samplesDir, "28_pentax_k200d.pef")
	if _, err := os.Stat(svgPath); err != nil {
		t.Skipf("sample suite not present: %v", err)
	}

	shotDir := os.Getenv("AICSIY_DUMP_POLISH_SHOTS")
	dumpShot := func(tt *myui.Tester, name string) {
		if shotDir == "" {
			return
		}
		img := tt.Image()
		if img == nil {
			return
		}
		// Composite over a realistic mid-gray Windows 11 Acrylic desktop backdrop (#62656B) when alpha < 255
		// so screenshots faithfully reproduce translucent Dark Acrylic contrast!
		w, h := img.Bounds().Dx(), img.Bounds().Dy()
		out := image.NewNRGBA(image.Rect(0, 0, w, h))
		const bgR, bgG, bgB = 98.0, 101.0, 107.0
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				o := y*img.Stride + x*4
				pr, pg, pb, pa := float64(img.Pix[o+0]), float64(img.Pix[o+1]), float64(img.Pix[o+2]), float64(img.Pix[o+3])/255.0
				out.Pix[o+0] = uint8(math.Round(min(pr+bgR*(1.0-pa), 255)))
				out.Pix[o+1] = uint8(math.Round(min(pg+bgG*(1.0-pa), 255)))
				out.Pix[o+2] = uint8(math.Round(min(pb+bgB*(1.0-pa), 255)))
				out.Pix[o+3] = 255
			}
		}
		f, err := os.Create(filepath.Join(shotDir, name))
		if err != nil {
			t.Fatalf("create screenshot %s: %v", name, err)
		}
		defer f.Close()
		if err := png.Encode(f, out); err != nil {
			t.Fatalf("encode screenshot %s: %v", name, err)
		}
	}

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	st.SidebarOpen = true
	uiApp := NewAppUI(st)

	tt := myui.NewTester(uiApp.View, 1360, 860)
	tt.SetDark(true)
	tr := uiApp.tr()

	// 1. Test SVG sample: 0 unrendered features (no yellow warning banner) + live Quick Edit support
	if err := st.OpenPath(svgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	for range 6 {
		tt.Advance(60 * time.Millisecond)
		tt.Frame()
	}
	_, svgAsset, _ := st.CurrentAsset()
	if svgAsset == nil || len(svgAsset.SVGUnsupported) > 0 {
		t.Fatalf("expected 0 unrendered SVG features for 06_bird_wing_skeleton.svg, got %+v", svgAsset)
	}
	if tt.HasText("部分 SVG 高级特性未渲染") {
		t.Fatalf("unexpected unrendered SVG warning banner in Inspector")
	}
	dumpShot(tt, "fix6_svg_inspect.png")

	// 2. Test RAW Inspector on 28_pentax_k200d.pef: full "ISO 100" (never truncated to "ISO...00") & 2x2 EXIF grid
	if err := st.OpenPath(pefPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	for i := 0; i < 40; i++ {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
		if tt.HasText("ISO 100") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !tt.HasText("ISO 100") {
		t.Fatalf("expected full 'ISO 100' in Inspector without middle-truncation, texts=%v", tt.Texts())
	}
	dumpShot(tt, "fix5_inspector_contrast.png")

	// Verify Dark and Light themes render cleanly across sunset sample
	sunsetPath := filepath.Join(samplesDir, "11_sunset_mountains.heif")
	if err := st.OpenPath(sunsetPath); err == nil {
		waitReady(t, st)
		st.SetThemeMode(app.ThemeLight)
		tt.Frame()
		dumpShot(tt, "theme_light_sunset.png")
		st.SetThemeMode(app.ThemeDark)
		tt.Frame()
		dumpShot(tt, "theme_dark_sunset.png")
		_ = st.OpenPath(pefPath)
		waitReady(t, st)
		tt.Frame()
	}

	// 3. Enter Quick Edit: verify compact group headers (zero 31px empty gap) + WB Eyedropper single-layer cursor
	st.EnterQuickEdit(false)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	lightHdr, okL := tt.Find(tr.LightGroupHeading)
	presetOrig, okP := tt.Find(tr.PresetCinema)
	if !okL || !okP {
		t.Fatalf("missing PresetCinema (%v) or LightGroupHeading (%v)", okP, okL)
	}
	if gap := lightHdr.Y - (presetOrig.Y + presetOrig.H); gap > 32 {
		t.Fatalf("expected compact spacing above Light group header (<=32 DIP), got %.1f DIP", gap)
	}
	dumpShot(tt, "fix2_adjust_sliders.png")

	// Switch Light card in-place to Curve & Color card in-place to HSL:
	// verify semantic cards swap in-place while sibling cards (Color/Detail/Presets) stay mounted cleanly.
	if err := tt.Click(tr.ToneCurveTab); err != nil {
		t.Fatalf("Click ToneCurveTab: %v", err)
	}
	tt.Frame()
	if _, okCurve := tt.Find("Tone Curve Plot"); !okCurve {
		t.Fatalf("expected Tone Curve Plot mounted in-place inside Light card")
	}
	if !tt.HasText(tr.ColorGroupHeading) || !tt.HasText(tr.OpticsGroupHeading) {
		t.Fatalf("expected Color & Detail cards mounted beneath Light Curve card")
	}
	dumpShot(tt, "fix2_adjust_curve_filled.png")

	if err := tt.Click(tr.HSLMixerTab); err != nil {
		t.Fatalf("Click HSLMixerTab: %v", err)
	}
	tt.Frame()
	if !tt.HasText(tr.ColorGroupHeading) || !tt.HasText(tr.HSLHue) || !tt.HasText(tr.PresetsHeading) {
		t.Fatalf("expected HSL Mixer mounted in-place inside Color card alongside Presets")
	}
	dumpShot(tt, "fix2_adjust_hsl_filled.png")

	// Activate WB Eyedropper -> move over photo -> Cursor must be CursorNone (single concentric sampler ring!)
	if err := tt.Click(tr.WBEyedropperBtn); err != nil {
		t.Fatalf("Click WBEyedropperBtn: %v", err)
	}
	tt.Advance(160 * time.Millisecond)
	tt.Frame()
	stageW := float32(1360) - DrawerExpandedWidth
	dst := st.Viewport.DisplayRect(stageW, 860, float32(svgAsset.Width), float32(svgAsset.Height), st.ActiveInsets())
	_, pefAsset, _ := st.CurrentAsset()
	if pefAsset != nil {
		dst = st.Viewport.DisplayRect(stageW, 860, float32(pefAsset.Width), float32(pefAsset.Height), st.ActiveInsets())
	}
	cx, cy := dst.X+dst.W*0.52, dst.Y+dst.H*0.36
	tt.Move(cx, cy)
	tt.Frame()
	if got := tt.Cursor(); got != myui.CursorNone {
		t.Fatalf("expected WB Eyedropper over image to hide OS cursor (CursorNone), got %v", got)
	}
	if !tt.HasText(tr.WBEyedropperHint) || !tt.HasText("Esc") {
		t.Fatalf("expected Liquid Glass WB stage prompt capsule with Esc badge")
	}
	dumpShot(tt, "fix1_wb_eyedropper_cursor.png")
	// Dismiss WB Eyedropper via Esc keycap pill
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	// 4. Crop Tab: Diagonal Grid lines + Straighten Ruler Liquid Glass prompt capsule
	if err := tt.Click(tr.CropTool); err != nil {
		t.Fatalf("Click CropTool: %v", err)
	}
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	if err := tt.Click(tr.GridDiag); err != nil {
		t.Fatalf("Click GridDiag: %v", err)
	}
	tt.Frame()
	// Verify diagonal pixels at 30% along top-left -> bottom-right diagonal differ from a pure un-stroked frame
	diagImg := tt.Image()
	if err := tt.Click(tr.GridNone); err != nil {
		t.Fatalf("Click GridNone: %v", err)
	}
	tt.Frame()
	noneImg := tt.Image()
	if err := tt.Click(tr.GridDiag); err != nil {
		t.Fatalf("Re-click GridDiag: %v", err)
	}
	tt.Frame()
	dumpShot(tt, "fix3_crop_diagonals.png")

	if diagImg != nil && noneImg != nil && pefAsset != nil {
		cdst := st.Viewport.DisplayRect(stageW, 860, float32(pefAsset.Width), float32(pefAsset.Height), st.ActiveInsets())
		diffCount := 0
		for _, frac := range []float32{0.22, 0.35, 0.65, 0.78} {
			px := int(math.Round(float64(cdst.X + cdst.W*frac)))
			py := int(math.Round(float64(cdst.Y + cdst.H*frac)))
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					c1 := diagImg.RGBAAt(px+dx, py+dy)
					c0 := noneImg.RGBAAt(px+dx, py+dy)
					if c1 != c0 {
						diffCount++
					}
				}
			}
		}
		if diffCount == 0 {
			t.Fatalf("expected Crop Diagonal grid (GridDiag) to draw visible diagonal pixels across crop frame")
		}
	}

	// Activate Straighten Ruler -> verify Liquid Glass prompt capsule + CursorNone + slanted drag line
	if err := tt.Click(tr.RulerToolBtn); err != nil {
		t.Fatalf("Click RulerToolBtn: %v", err)
	}
	tt.Advance(180 * time.Millisecond)
	tt.Frame()
	tt.Move(cx, cy)
	tt.Frame()
	if got := tt.Cursor(); got != myui.CursorNone {
		t.Fatalf("expected Straighten Ruler over image to use CursorNone + custom reticle, got %v", got)
	}
	if !tt.HasText(tr.RulerStageHint) {
		t.Fatalf("expected Liquid Glass Straighten Ruler prompt capsule")
	}
	dumpShot(tt, "fix4_ruler_glass_prompt.png")
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	// 5. Annotate Tab: Pen & Arrow single-layer cursors (CursorNone over image, zero extra dot)
	if err := tt.Click(tr.AnnotateTool); err != nil {
		t.Fatalf("Click AnnotateTool: %v", err)
	}
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	if err := tt.Click(tr.ToolPen); err != nil {
		t.Fatalf("Click ToolPen: %v", err)
	}
	tt.Frame()
	tt.Move(cx, cy)
	tt.Frame()
	if got := tt.Cursor(); got != myui.CursorNone {
		t.Fatalf("expected Annotate Pen over image to use CursorNone + clean brush ring, got %v", got)
	}
	dumpShot(tt, "fix1_annotate_pen_cursor.png")
}

func TestSettingsAlignedSegmentedLayoutAndCustomizableShortcutsSync(t *testing.T) {
	shotDir := os.Getenv("AICSIY_DUMP_POLISH_SHOTS")
	dumpShot := func(tt *myui.Tester, name string) {
		if shotDir == "" {
			return
		}
		img := tt.Image()
		if img == nil {
			return
		}
		w, h := img.Bounds().Dx(), img.Bounds().Dy()
		out := image.NewNRGBA(image.Rect(0, 0, w, h))
		const bgR, bgG, bgB = 98.0, 101.0, 107.0
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				o := y*img.Stride + x*4
				pr, pg, pb, pa := float64(img.Pix[o+0]), float64(img.Pix[o+1]), float64(img.Pix[o+2]), float64(img.Pix[o+3])/255.0
				out.Pix[o+0] = uint8(math.Round(min(pr+bgR*(1.0-pa), 255)))
				out.Pix[o+1] = uint8(math.Round(min(pg+bgG*(1.0-pa), 255)))
				out.Pix[o+2] = uint8(math.Round(min(pb+bgB*(1.0-pa), 255)))
				out.Pix[o+3] = 255
			}
		}
		f, err := os.Create(filepath.Join(shotDir, name))
		if err != nil {
			t.Fatalf("create screenshot %s: %v", name, err)
		}
		defer f.Close()
		if err := png.Encode(f, out); err != nil {
			t.Fatalf("encode screenshot %s: %v", name, err)
		}
	}

	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "photo.png")
	srcImg := image.NewNRGBA(image.Rect(0, 0, 960, 640))
	for y := 0; y < 640; y++ {
		for x := 0; x < 960; x++ {
			srcImg.SetNRGBA(x, y, color.NRGBA{
				R: uint8(40 + x*160/960),
				G: uint8(70 + y*130/640),
				B: uint8(135),
				A: 255,
			})
		}
	}
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatalf("create test png: %v", err)
	}
	if err := png.Encode(f, srcImg); err != nil {
		f.Close()
		t.Fatalf("encode test png: %v", err)
	}
	f.Close()

	settingsPath := filepath.Join(tmpDir, "settings.json")
	host := &fakeHost{}
	st := app.NewState(host)
	st.SettingsPath = settingsPath
	st.Lang = i18n.LangZH
	st.Settings.Language = "zh-Hans"
	uiApp := NewAppUI(st)

	const winW, winH = 1280, 820
	tt := myui.NewTester(uiApp.View, winW, winH)
	tt.SetDark(true)
	tt.Frame()

	tr := uiApp.tr()

	// 1. Open Settings -> 通用 & 看图 over Welcome screen and verify strict 0px vertical alignment across segmented bars!
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsGeneral
	tt.Advance(200 * time.Millisecond)
	tt.Frame()

	if !tt.HasText(tr.SetSecAppWindow) || !tt.HasText(tr.SetSecFileSafety) {
		t.Fatalf("expected semantic section headings %q and %q in Settings -> General", tr.SetSecAppWindow, tr.SetSecFileSafety)
	}
	langBtnLabel := tr.SetLangTitle + ": " + tr.SetLangAuto
	if st.Settings.Language != "auto" {
		langBtnLabel = tr.SetLangTitle + ": " + st.Lang.DisplayName()
	}
	rLangBtn, okLangBtn := tt.Find(langBtnLabel)
	rAsk, ok1 := tt.Find(tr.OpenOptAsk)
	rNewWin, ok2 := tt.Find(tr.OpenOptNewWin)
	if !okLangBtn || !ok1 || !ok2 {
		t.Fatalf("missing language dropdown or segmented pills in Settings -> General: langBtn=%v (%q) open=[%v %v]",
			okLangBtn, langBtnLabel, ok1, ok2)
	}
	if rLangBtn.W < 150 || rLangBtn.H < 28 {
		t.Fatalf("language dropdown trigger collapsed in Settings -> General: %+v", rLangBtn)
	}
	if rAsk.X >= rNewWin.X {
		t.Fatalf("General open-target pills order invalid: ask.X=%.1f newWin.X=%.1f", rAsk.X, rNewWin.X)
	}
	right1 := rNewWin.X + rNewWin.W

	st.SettingsCat = app.SettingsViewing
	tt.Advance(160 * time.Millisecond)
	tt.Frame()

	if !tt.HasText(tr.SetSecUiChrome) || !tt.HasText(tr.SetSecZoomRender) || !tt.HasText(tr.SetSecBrowseSlide) {
		t.Fatalf("expected semantic section headings %q, %q, and %q in Settings -> Viewing", tr.SetSecUiChrome, tr.SetSecZoomRender, tr.SetSecBrowseSlide)
	}

	rViewStd, okView1 := tt.Find(tr.OpenViewStandard)
	rViewPure, okView2 := tt.Find(tr.OpenViewPureCanvas)
	rInitFit, ok5 := tt.Find(tr.DefZoomFit)
	rInitActual, ok6 := tt.Find(tr.DefZoomActual)
	rWheelZoom, ok3 := tt.Find(tr.WheelOptZoom)
	rWheelNav, ok4 := tt.Find(tr.WheelOptNav)
	rWheelPan, okPan := tt.Find(tr.WheelOptPan)
	if !okView1 || !okView2 || !ok3 || !ok4 || !okPan || !ok5 || !ok6 {
		t.Fatalf("missing segmented option pills in Settings -> Viewing: view=%v/%v wheel=%v/%v/%v zoom=%v/%v", okView1, okView2, ok3, ok4, okPan, ok5, ok6)
	}
	if rWheelZoom.X+rWheelZoom.W > rWheelNav.X || rWheelNav.X+rWheelNav.W > rWheelPan.X {
		t.Fatalf("expected separate zoom, navigate and pan segments in order: %+v %+v %+v", rWheelZoom, rWheelNav, rWheelPan)
	}
	if math.Abs(float64(rAsk.X-rViewStd.X)) > 1.5 || math.Abs(float64(rAsk.X-rWheelZoom.X)) > 1.5 || math.Abs(float64(rAsk.X-rInitFit.X)) > 1.5 {
		t.Fatalf("segmented bars left edge misaligned (staircase regression): ask.X=%.1f openView.X=%.1f wheel.X=%.1f init.X=%.1f", rAsk.X, rViewStd.X, rWheelZoom.X, rInitFit.X)
	}
	rightView := rViewPure.X + rViewPure.W
	right2 := rWheelPan.X + rWheelPan.W
	right3 := rInitActual.X + rInitActual.W
	if math.Abs(float64(right1-rightView)) > 1.5 || math.Abs(float64(right1-right2)) > 1.5 || math.Abs(float64(right1-right3)) > 1.5 {
		t.Fatalf("segmented bars right edge misaligned: r1=%.1f rView=%.1f r2=%.1f r3=%.1f", right1, rightView, right2, right3)
	}
	if math.Abs(float64(rViewStd.W-rViewPure.W)) > 1.5 || math.Abs(float64(rInitFit.W-rInitActual.W)) > 1.5 ||
		math.Abs(float64(rWheelZoom.W-rWheelNav.W)) > 1.5 || math.Abs(float64(rWheelZoom.W-rWheelPan.W)) > 1.5 {
		t.Fatalf("expected equal segment widths inside each segmented bar: openView=(%.1f, %.1f) wheel=(%.1f, %.1f, %.1f) init=(%.1f, %.1f)",
			rViewStd.W, rViewPure.W, rWheelZoom.W, rWheelNav.W, rWheelPan.W, rInitFit.W, rInitActual.W)
	}
	dumpShot(tt, "settings_viewing_aligned.png")

	// 2. Switch to Settings -> 快捷键: test Esc cancel, live rebinding, conflict resolution, delete, reset & full-UI sync!
	if err := tt.Click(tr.CatShortcuts); err != nil {
		t.Fatalf("Click %q failed: %v", tr.CatShortcuts, err)
	}
	tt.Advance(160 * time.Millisecond)
	tt.Frame()

	// Filter to "保存" so ShortcutSave is right at the top
	uiApp.shortcutFilter = tr.SaveActionBtn
	tt.Frame()

	savePillLbl := tr.SaveActionBtn + " Shortcut"
	if err := tt.Click(savePillLbl); err != nil {
		t.Fatalf("Click %q failed: %v", savePillLbl, err)
	}
	tt.Frame()
	if uiApp.recordingShortcut != app.ShortcutSave || !tt.HasText(tr.ScPressNewKey) {
		t.Fatalf("expected recording state for ShortcutSave, got rec=%q", uiApp.recordingShortcut)
	}

	// Pressing Escape while recording cancels recording WITHOUT closing Settings!
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if uiApp.recordingShortcut != "" || !st.SettingsOpen {
		t.Fatalf("expected Escape during recording to cancel recording while keeping Settings open: rec=%q open=%v", uiApp.recordingShortcut, st.SettingsOpen)
	}

	// Rebind ShortcutSave ("Ctrl+S") -> "F2"
	if err := tt.Click(savePillLbl); err != nil {
		t.Fatalf("Re-click %q failed: %v", savePillLbl, err)
	}
	tt.Frame()
	tt.Key(0, myui.KeyF2)
	tt.Frame()
	if got := st.Settings.ShortcutLabel(app.ShortcutSave); got != "F2" {
		t.Fatalf("expected ShortcutSave rebound to F2, got %q", got)
	}
	app.FlushPendingSettings()
	loadedDisk := app.LoadSettings(settingsPath)
	if got := loadedDisk.ShortcutLabel(app.ShortcutSave); got != "F2" {
		t.Fatalf("expected persisted settings.json to store F2 for ShortcutSave, got %q", got)
	}

	// Clear filter: showcase modified ("F3" + cyan dot + Reset + Delete), unbound ("未绑定" + Reset), and recording ("请按键…") right in top viewport!
	uiApp.shortcutFilter = ""
	tt.Frame()
	if err := tt.Click(tr.HintPureCanvas + " Shortcut"); err != nil {
		t.Fatalf("Click PureCanvas shortcut pill failed: %v", err)
	}
	tt.Frame()
	tt.Key(0, myui.KeyF3)
	tt.Frame()
	if got := st.Settings.ShortcutLabel(app.ShortcutPureCanvas); got != "F3" {
		t.Fatalf("expected ShortcutPureCanvas rebound to F3, got %q", got)
	}
	if err := tt.Click(tr.ScDeleteItemTip + ": " + tr.MenuFullscreen); err != nil {
		t.Fatalf("Delete ShortcutFullscreen failed: %v", err)
	}
	tt.Frame()
	if got := st.Settings.ShortcutLabel(app.ShortcutFullscreen); got != "" {
		t.Fatalf("expected ShortcutFullscreen deleted/unbound, got %q", got)
	}
	if err := tt.Click(tr.MenuFit + " Shortcut"); err != nil {
		t.Fatalf("Click FitStage shortcut pill failed: %v", err)
	}
	tt.Frame()
	dumpShot(tt, "settings_shortcuts_custom.png")
	// Cancel FitStage recording with Escape, then test per-row Reset on PureCanvas!
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if err := tt.Click(tr.ScResetItemTip + ": " + tr.HintPureCanvas); err != nil {
		t.Fatalf("Per-row Reset on PureCanvas failed: %v", err)
	}
	tt.Frame()
	if got := st.Settings.ShortcutLabel(app.ShortcutPureCanvas); got != "Tab" {
		t.Fatalf("expected per-row Reset to restore PureCanvas to Tab, got %q", got)
	}

	// 3. Load image & verify EVERY UI surface dynamically reflects ShortcutSave == "F2"!
	st.SettingsOpen = false
	tt.Advance(5 * time.Second)
	tt.Frame()
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatalf("OpenPath: %v", err)
	}
	waitReady(t, st)
	for range 4 {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}

	// Enter Quick Edit via "E" -> verify Save button's dynamic tooltip reflects rebound 'F2' (not 'Ctrl+S')!
	tt.Key(0, myui.KeyE)
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	if st.Mode != app.ModeQuickEdit {
		t.Fatalf("expected E to enter QuickEdit, got mode=%v", st.Mode)
	}
	if gotTip := uiApp.tipSC(uiApp.tr().SaveActionTip, app.ShortcutSave); !strings.Contains(gotTip, "F2") || strings.Contains(gotTip, "Ctrl+S") {
		t.Fatalf("expected dynamic Save tooltip to show 'F2' after rebind, got %q", gotTip)
	}

	// Pressing F2 triggers Save confirmation modal!
	tt.Key(0, myui.KeyF2)
	tt.Frame()
	if uiApp.savePrompt == savePromptNone {
		t.Fatalf("expected pressing rebound F2 shortcut to open Save confirmation modal")
	}
	uiApp.clearSavePrompt()
	tt.Frame()

	// Open Command Palette (Ctrl+K) filtered to "保存" -> verify BOTH Command Palette row AND sidebar Save button display "F2"!
	st.PaletteOpen = true
	uiApp.paletteQuery = tr.SaveActionBtn
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("F2") || !tt.HasText(tr.CmdSaveCopy) {
		t.Fatalf("expected Command Palette to dynamically show 'F2' for %q", tr.CmdSaveCopy)
	}
	dumpShot(tt, "quickedit_shortcut_synced.png")
	st.PaletteOpen = false
	uiApp.paletteQuery = ""
	tt.Frame()

	// Open Stage Context Menu -> verify Save menu row also displays "F2"!
	tt.RightClickAt(400, 350)
	tt.Frame()
	if !tt.HasText("F2") {
		t.Fatalf("expected Stage Context Menu to dynamically show 'F2' for Save; texts=%v", tt.Texts())
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	// 4. Test Scope Conflict Resolution + Unbound Badge Hiding:
	// Rebind ShortcutQuickEdit ("E") to "F2" -> conflicts with global ShortcutSave ("F2"), automatically unbinding ShortcutSave!
	displaced := st.Settings.SetShortcut(app.ShortcutQuickEdit, app.KeyChord{Key: myui.KeyF2})
	if displaced != app.ShortcutSave {
		t.Fatalf("expected rebinding QuickEdit to F2 to displace ShortcutSave, got %q", displaced)
	}
	if st.Settings.ShortcutLabel(app.ShortcutSave) != "" {
		t.Fatalf("expected displaced ShortcutSave to become unbound")
	}
	tt.Frame()
	// Now that ShortcutSave is unbound, the Save button keycap badge in QuickEdit must vanish cleanly!
	if tt.HasText("F2") || tt.HasText(cmdKeySymbol()+"S") {
		t.Fatalf("expected unbound ShortcutSave to hide keycap badge on QuickEdit Save button")
	}

	// Exit QuickEdit via new F2 shortcut!
	tt.Key(0, myui.KeyF2)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if st.Mode != app.ModeInspect {
		t.Fatalf("expected rebound F2 to exit QuickEdit to Inspect, got mode=%v", st.Mode)
	}
	// Hover Inspect top-right [快编] button and verify its live Tooltip synced from "(E)" to "(F2)"!
	rEdit, okEdit := tt.Find(tr.Edit)
	if !okEdit {
		t.Fatalf("expected to find %q button in Inspect top bar", tr.Edit)
	}
	tt.Move(rEdit.X+rEdit.W*0.5, rEdit.Y+rEdit.H*0.5)
	tt.Advance(800 * time.Millisecond)
	tt.Frame()
	wantEditTipF2 := stripTrailingShortcutSuffix(tr.EditTip) + " (F2)"
	if !tt.HasText(wantEditTipF2) {
		t.Fatalf("expected Inspect Edit button hover tooltip to sync to %q, texts=%v", wantEditTipF2, tt.Texts())
	}
	tt.Move(10, 400)
	tt.Frame()

	// Delete ShortcutQuickEdit & ShortcutRotateCW -> verify pressing E / F2 does NOT enter QuickEdit,
	// and both TopBar tooltip and BottomDock button label omit the "(...)" parenthetical!
	st.Settings.DeleteShortcut(app.ShortcutQuickEdit)
	st.Settings.DeleteShortcut(app.ShortcutRotateCW)
	tt.Frame()
	tt.Key(0, myui.KeyE)
	tt.Key(0, myui.KeyF2)
	tt.Frame()
	if st.Mode != app.ModeInspect {
		t.Fatalf("expected deleted QuickEdit shortcut not to trigger on E or F2")
	}
	if _, ok := tt.Find(stripTrailingShortcutSuffix(tr.RotateCWTip)); !ok {
		t.Fatalf("expected BottomDock RotateCW button label to strip '(R)' when unbound")
	}
	tt.Move(rEdit.X+rEdit.W*0.5, rEdit.Y+rEdit.H*0.5)
	tt.Advance(800 * time.Millisecond)
	tt.Frame()
	if !tt.HasText(stripTrailingShortcutSuffix(tr.EditTip)) || tt.HasText(wantEditTipF2) || tt.HasText(tr.EditTip) {
		t.Fatalf("expected Inspect Edit tooltip to omit shortcut suffix when unbound, texts=%v", tt.Texts())
	}
	tt.Move(10, 400)
	tt.Frame()

	// 5. Open Settings -> 快捷键 -> click "恢复全部默认" and verify factory defaults + full UI restoration!
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsShortcuts
	tt.Frame()
	if err := tt.Click(tr.ScResetAllBtn); err != nil {
		t.Fatalf("Click %q failed: %v", tr.ScResetAllBtn, err)
	}
	tt.Frame()
	if st.Settings.HasCustomShortcuts() {
		t.Fatalf("expected Reset All Shortcuts to clear all custom bindings")
	}
	st.SettingsOpen = false
	tt.Frame()
	if _, ok := tt.Find(tr.RotateCWTip); !ok {
		t.Fatalf("expected BottomDock RotateCW button label to restore factory %q after Reset All", tr.RotateCWTip)
	}
}

func TestInspectorFullTextWrapSettingsRailSpacingAndHiDPIZoomStops(t *testing.T) {
	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "05_lions_head_dusk_long_filename_sample.jpg")
	srcImg := image.NewNRGBA(image.Rect(0, 0, 2048, 1371))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			srcImg.SetNRGBA(x, y, color.NRGBA{R: 60, G: 110, B: 170, A: 255})
		}
	}
	var rawJPG bytes.Buffer
	if err := jpeg.Encode(&rawJPG, srcImg, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode test jpeg: %v", err)
	}
	const fullSoftware = "Adobe Photoshop 25.9 (Macintosh)"
	softBytes := append([]byte(fullSoftware), 0)
	var tiffBuf bytes.Buffer
	tiffBuf.Write([]byte{'I', 'I', 0x2A, 0x00})
	_ = binary.Write(&tiffBuf, binary.LittleEndian, uint32(8))          // IFD0 offset
	_ = binary.Write(&tiffBuf, binary.LittleEndian, uint16(1))          // 1 IFD entry
	_ = binary.Write(&tiffBuf, binary.LittleEndian, uint16(0x0131))     // Tag: Software
	_ = binary.Write(&tiffBuf, binary.LittleEndian, uint16(2))          // Type: ASCII
	_ = binary.Write(&tiffBuf, binary.LittleEndian, uint32(len(softBytes)))
	_ = binary.Write(&tiffBuf, binary.LittleEndian, uint32(8+2+12+4))   // Value offset = 26
	_ = binary.Write(&tiffBuf, binary.LittleEndian, uint32(0))          // Next IFD = 0
	tiffBuf.Write(softBytes)

	app1Payload := append([]byte("Exif\x00\x00"), tiffBuf.Bytes()...)
	var exifJPG bytes.Buffer
	jpgBytes := rawJPG.Bytes()
	exifJPG.Write(jpgBytes[:2]) // SOI (FF D8)
	exifJPG.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&exifJPG, binary.BigEndian, uint16(len(app1Payload)+2))
	exifJPG.Write(app1Payload)
	exifJPG.Write(jpgBytes[2:])
	if err := os.WriteFile(imgPath, exifJPG.Bytes(), 0644); err != nil {
		t.Fatalf("write test jpeg with EXIF: %v", err)
	}

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.Settings.Language = "zh-Hans"
	uiApp := NewAppUI(st)

	const winW, winH = 1280, 820
	tt := myui.NewTester(uiApp.View, winW, winH)
	tt.SetScale(2.0) // Genuine 200% HiDPI display scale (matching 3200x2000 @ 192 DPI)
	tt.SetDark(true)
	tt.Frame()

	if err := st.OpenPath(imgPath); err != nil {
		t.Fatalf("OpenPath: %v", err)
	}
	waitReady(t, st)
	_, asset, _ := st.CurrentAsset()
	if asset == nil {
		t.Fatalf("expected decoded asset")
	}

	// 1. Open Inspector drawer: wait for async MetaStore parse, then verify full Software string renders without '…'!
	st.SidebarOpen = true
	tr := uiApp.tr()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(40 * time.Millisecond)
		tt.Frame()
		if tt.HasText(fullSoftware) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Let the 200ms right-drawer open animation settle to its resting position
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !tt.HasText(fullSoftware) {
		t.Fatalf("expected Inspector to display full Software %q without truncation; texts=%v", fullSoftware, tt.Texts())
	}
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "Photos…") || strings.Contains(txt, "Photos...") {
			t.Fatalf("Inspector still truncated Software text: %q", txt)
		}
	}
	lblRect, okLbl := tt.Find(tr.SpecSoftware)
	valRect, okVal := tt.Find(fullSoftware)
	if !okLbl || !okVal {
		t.Fatalf("expected to locate both %q and %q in Inspector", tr.SpecSoftware, fullSoftware)
	}
	if valRect.X < lblRect.X+lblRect.W+4 {
		t.Fatalf("Inspector Software value overlapped label: lbl=%+v val=%+v", lblRect, valRect)
	}
	if valRect.X+valRect.W > float32(winW)-4 {
		t.Fatalf("Inspector Software value overflowed window right edge: val=%+v winW=%d", valRect, winW)
	}

	// 2. Verify Settings left navigation rail horizontal inset (>=12 DIP) and vertical item spacing (>=5 DIP)!
	st.SidebarOpen = false
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsAppearance
	for range 3 {
		tt.Advance(60 * time.Millisecond)
		tt.Frame()
	}
	panelRect, okPanel := tt.Find(tr.SettingsTitle)
	navApp, okApp := tt.Find(tr.CatAppearance)
	navView, okView := tt.Find(tr.CatViewing)
	if !okPanel || !okApp || !okView {
		t.Fatalf("expected to find Settings panel and rail items: panel=%v app=%v view=%v", okPanel, okApp, okView)
	}
	leftInset := navApp.X - panelRect.X
	if leftInset < 12.0 {
		t.Fatalf("Settings left rail horizontal padding too narrow: got %.1f DIP, want >= 12.0 DIP", leftInset)
	}
	itemGap := navView.Y - (navApp.Y + navApp.H)
	if itemGap < 5.0 {
		t.Fatalf("Settings left rail vertical pill gap too cramped: got %.1f DIP, want >= 5.0 DIP", itemGap)
	}
	st.SettingsOpen = false
	tt.Frame()

	// 3. Verify 200% HiDPI Zoom Popover "1×" stop maps to true 1:1 physical pixels (100%, Scale == 0.5 DIP/px)!
	pctFit := st.Viewport.Percent(st.StageW, st.StageH, float32(asset.Width), float32(asset.Height), st.ActiveInsets())
	if pctFit < 75 {
		t.Fatalf("expected 2048x1371 Fit zoom on 200%% HiDPI 1280x820 window to report physical ~117%%/86%% (>=75%%), got %d%%", pctFit)
	}
	if err := tt.Click(fmt.Sprintf("%d%%", pctFit)); err != nil {
		t.Fatalf("Click zoom pill: %v", err)
	}
	tt.Frame()
	if err := tt.Click("100%"); err != nil {
		t.Fatalf("Click 100%% zoom stop: %v", err)
	}
	tt.Frame()
	if st.Viewport.FitMode || math.Abs(float64(st.Viewport.Scale-0.5)) > 1e-3 {
		t.Fatalf("expected clicking 1× on 200%% HiDPI to set Scale=0.5 DIPs/px, got fit=%v scale=%.4f", st.Viewport.FitMode, st.Viewport.Scale)
	}
	if got := st.Viewport.Percent(st.StageW, st.StageH, float32(asset.Width), float32(asset.Height), st.ActiveInsets()); got != 100 {
		t.Fatalf("expected 100%% readout after clicking 1× on 200%% HiDPI, got %d%%", got)
	}
}

func TestSettingsOpenViewModeToggleAndOpenFlow(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "settings.json")
	t.Cleanup(app.FlushPendingSettings)
	imgPath := filepath.Join(dir, "sample.png")
	src := image.NewRGBA(image.Rect(0, 0, 120, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 120; x++ {
			src.SetRGBA(x, y, color.RGBA{R: 32, G: 140, B: 210, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imgPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	host := &fakeHost{}
	st := app.NewState(host)
	st.LoadUserSettings(cfgPath, []string{"zh-Hans"})
	uiApp := NewAppUI(st)

	tt := myui.NewTester(uiApp.View, 1280, 820)
	tt.SetDark(true)
	tt.Frame()

	tr := uiApp.tr()
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsViewing
	tt.Advance(160 * time.Millisecond)
	tt.Frame()

	if !tt.HasText(tr.SetOpenViewTitle) {
		t.Fatalf("expected Settings -> Viewing to display %q", tr.SetOpenViewTitle)
	}
	if err := tt.Click(tr.OpenViewPureCanvas); err != nil {
		t.Fatalf("Click %q failed: %v", tr.OpenViewPureCanvas, err)
	}
	tt.Frame()
	if st.Settings.OpenView != app.OpenViewPureCanvas {
		t.Fatalf("expected clicking Pure Canvas to set OpenViewPureCanvas, got %v", st.Settings.OpenView)
	}
	st.SettingsOpen = false
	tt.Frame()

	// Opening an image now enters Pure Canvas automatically
	if !st.OpenPaths([]string{imgPath}) {
		t.Fatalf("OpenPaths failed")
	}
	tt.Frame()
	if !st.PureCanvas {
		t.Fatalf("expected opening image with OpenViewPureCanvas to enter PureCanvas=true")
	}

	// Switch back to Standard Viewing in Settings and reopen -> Standard mode
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsViewing
	tt.Frame()
	if err := tt.Click(tr.OpenViewStandard); err != nil {
		t.Fatalf("Click %q failed: %v", tr.OpenViewStandard, err)
	}
	tt.Frame()
	if st.Settings.OpenView != app.OpenViewStandard {
		t.Fatalf("expected clicking Standard to set OpenViewStandard, got %v", st.Settings.OpenView)
	}
	st.SettingsOpen = false
	if !st.OpenPaths([]string{imgPath}) {
		t.Fatalf("reopen OpenPaths failed")
	}
	tt.Frame()
	if st.PureCanvas {
		t.Fatalf("expected opening image with OpenViewStandard to enter PureCanvas=false")
	}

	app.FlushPendingSettings()
	persisted := app.LoadSettings(cfgPath)
	if persisted.OpenView != app.OpenViewStandard {
		t.Fatalf("expected persisted OpenViewStandard, got %v", persisted.OpenView)
	}
}

func TestToneCurveHorizontalEndpointDrag(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "curve_ep.png")
	writeTestPNG(t, imgPath, 400, 300, color.RGBA{R: 128, G: 128, B: 128, A: 255})
	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	tt.Frame()

	st.EnterQuickEdit(false)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if err := tt.Click(uiApp.tr().ToneCurveTab); err != nil {
		t.Fatalf("Click ToneCurveTab failed: %v", err)
	}
	tt.Frame()
	curveRect, ok := tt.Find("Tone Curve Plot")
	if !ok {
		t.Fatal("Tone Curve Plot not found")
	}

	const pad = float32(10)
	iw := curveRect.W - pad*2
	ih := curveRect.H - pad*2
	// Drag bottom-left endpoint rightward
	blX, blY := curveRect.X+pad, curveRect.Y+pad+ih
	tt.Press(blX, blY)
	tt.Move(blX+iw*0.25, blY)
	tt.Release(blX+iw*0.25, blY)
	tt.Frame()

	// Drag top-right endpoint leftward
	trX, trY := curveRect.X+pad+iw, curveRect.Y+pad
	tt.Press(trX, trY)
	tt.Move(trX-iw*0.25, trY)
	tt.Release(trX-iw*0.25, trY)
	tt.Frame()

	knots := uiApp.Recipe.CurveMaster.NormalizedKnots()
	if len(knots) < 2 || knots[0].X <= 0.15 || knots[len(knots)-1].X >= 0.85 {
		t.Fatalf("expected horizontal endpoint dragging to shift endpoints (0.15 < x0, xLast < 0.85), got %+v", knots)
	}
}

func TestCropBottomAndTopEdgeHitZonesWideAndNarrow(t *testing.T) {
	if cursorForCropHandle("b") != myui.CursorResizeNS {
		t.Fatalf("expected cursorForCropHandle(b)=CursorResizeNS, got %v", cursorForCropHandle("b"))
	}
	cases := []struct {
		name string
		winW int
		winH int
	}{
		{name: "wide", winW: 1280, winH: 800},
		{name: "narrow", winW: 720, winH: 800},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			imgPath := filepath.Join(dir, "tall.png")
			writeTestPNG(t, imgPath, 400, 1000, color.RGBA{R: 90, G: 140, B: 200, A: 255})
			st := app.NewState(&fakeHost{})
			st.Lang = i18n.LangZH
			if err := st.OpenPath(imgPath); err != nil {
				t.Fatal(err)
			}
			waitReady(t, st)
			uiApp := NewAppUI(st)
			tt := myui.NewTester(uiApp.View, tc.winW, tc.winH)
			tt.SetDark(true)
			tt.Frame()

			st.SetEditTab(app.EditTabCrop)
			tt.Frame()
			tt.Advance(300 * time.Millisecond)
			tt.Frame()

			stageW := st.StageW
			dst := st.Viewport.DisplayRect(stageW, float32(tc.winH), 400, 1000, st.ActiveInsets())
			// Bottom edge midpoint drag upward
			midX := dst.X + dst.W*0.5
			botY := dst.Y + dst.H
			tt.Press(midX, botY)
			tt.Move(midX, botY-120)
			tt.Release(midX, botY-120)
			tt.Frame()
			draft := uiApp.effectiveDraftCrop()
			if draft.Bottom >= 0.90 {
				t.Fatalf("%s: expected dragging bottom crop edge upward to shrink draft.Bottom < 0.90, got %+v (dst=%+v stageW=%.1f stageH=%.1f)", tc.name, draft, dst, st.StageW, st.StageH)
			}

			// Top edge midpoint drag downward
			topY := dst.Y
			tt.Press(midX, topY)
			tt.Move(midX, topY+80)
			tt.Release(midX, topY+80)
			tt.Frame()
			draft = uiApp.effectiveDraftCrop()
			if draft.Top <= 0.05 {
				t.Fatalf("%s: expected dragging top crop edge downward to raise draft.Top > 0.05, got %+v (dst=%+v)", tc.name, draft, dst)
			}
		})
	}
}
