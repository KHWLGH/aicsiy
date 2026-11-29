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
	mu        sync.Mutex
	minimized int
	maxToggle int
	maximized bool
	closed    int
	pinned    bool
	title     string
	clipImage []byte
	saveDst   string
}

func (f *fakeHost) Minimize()                                { f.minimized++ }
func (f *fakeHost) ToggleMaximize()                          { f.maxToggle++; f.maximized = !f.maximized }
func (f *fakeHost) IsMaximized() bool                        { return f.maximized }
func (f *fakeHost) Close()                                   { f.closed++ }
func (f *fakeHost) SetAlwaysOnTop(v bool)                    { f.pinned = v }
func (f *fakeHost) SetTitle(title string)                    { f.title = title }
func (f *fakeHost) Update(fn func())                         { fn() }
func (f *fakeHost) OpenFileDialog(onPicked func([]string)) {}
func (f *fakeHost) OpenFolderDialog(onPicked func(string)) {}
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
func (f *fakeHost) ShowInFolder(path string)      {}
func (f *fakeHost) TrashFile(path string) error   { return nil }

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
