package ui

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

const DrawerExpandedWidth = float32(272)

// AppUI renders the entire aicsiy native GPU interface and dispatches keyboard/pointer interactions.
type AppUI struct {
	State     *app.State
	theme     *myui.Theme
	chrome    ChromeState
	stage     StageState
	metaStore *cache.MetaStore

	// Non-destructive Quick Edit state & 120Hz GPU shader
	Recipe      editor.Recipe
	Annotations editor.AnnotationStack
	annotateUI  AnnotateUIState
	grader      *editor.GPUGrader
	dial        DialState
	cropDrag    CropDragState

	// Command Palette (Ctrl+K) state
	paletteQuery    string
	paletteSelected int

	CompareHoldActive bool
	origPillPressed   bool

	// Pending toast messages sent from async export/clipboard workers to display on main UI thread
	toastMu      sync.Mutex
	pendingToast string

	// Extension hooks populated in Steps 7-8 without coupling core chrome:
	buildQuickEditDrawer func(c *myui.Context, drawerW float32)
	buildQuickEditDock   func(c *myui.Context, stageW, stageH, imgW, imgH float32, insets app.SafeInsets)
	drawImageHook        func(p *myui.Painter, stageRect, dst myui.Rect, asset *decoder.Asset)
	buildStageOverlay    func(c *myui.Context, stageW, stageH float32, dst myui.Rect, asset *decoder.Asset)
	buildAnnotatePanel   func(c *myui.Context)
	buildAnnotateStage   func(c *myui.Context, dst myui.Rect, asset *decoder.Asset)
	buildPaletteHook     func(c *myui.Context)
	onCopyShortcut       func(c *myui.Context)
	onSaveShortcut       func(c *myui.Context)
	onUndoShortcut       func(c *myui.Context)
	onRedoShortcut       func(c *myui.Context)
	hasAnnotationsFn     func() bool
	clearAnnotationsFn   func()
}

// NewAppUI creates a new root UI controller bound to state.
func NewAppUI(state *app.State) *AppUI {
	a := &AppUI{
		State:  state,
		theme:  DarkroomTheme(),
		Recipe: editor.NewRecipe(),
		grader: editor.NewGPUGrader(),
	}
	a.metaStore = cache.NewMetaStore(func() {
		if state.Host != nil {
			state.Host.Update(func() {})
		}
	})

	// Wire Quick Edit GPU renderer, bottom dial dock, right adjustments drawer & stage crop/split overlay.
	a.drawImageHook = func(p *myui.Painter, _ myui.Rect, dst myui.Rect, asset *decoder.Asset) {
		a.grader.DrawBitmap(
			p,
			dst,
			asset.Bitmap,
			a.Recipe,
			a.State.Viewport.Rotation90,
			a.State.Viewport.Pixelated,
			a.CompareHoldActive,
		)
	}
	a.buildQuickEditDock = a.buildQuickEditDockView
	a.buildQuickEditDrawer = a.buildQuickEditDrawerView
	a.buildStageOverlay = a.buildQuickEditStageOverlay
	a.buildAnnotatePanel = a.buildAnnotatePanelView
	a.buildAnnotateStage = a.buildAnnotateStageView
	a.buildPaletteHook = a.buildCommandPalette

	a.hasAnnotationsFn = func() bool { return len(a.Annotations.Items) > 0 }
	a.clearAnnotationsFn = func() { a.Annotations.Clear() }

	a.onCopyShortcut = a.copyEditedToClipboard
	a.onSaveShortcut = a.saveEditedCopy
	a.onUndoShortcut = func(c *myui.Context) {
		if a.Annotations.Undo() {
			c.Toast("Undo annotation")
		}
	}
	a.onRedoShortcut = func(c *myui.Context) {
		if a.Annotations.Redo() {
			c.Toast("Redo annotation")
		}
	}

	prevHook := state.OnImageChanged
	state.OnImageChanged = func(path string) {
		a.Recipe.Reset()
		a.clearAnnotations()
		if prevHook != nil {
			prevHook(path)
		}
	}
	return a
}

func (a *AppUI) hasAnnotations() bool {
	if a.hasAnnotationsFn != nil {
		return a.hasAnnotationsFn()
	}
	return false
}

func (a *AppUI) clearAnnotations() {
	if a.clearAnnotationsFn != nil {
		a.clearAnnotationsFn()
	}
}

// View is the MyGo ui.View entry point invoked on the main UI thread.
func (a *AppUI) View(c *myui.Context) {
	st := a.State
	c.SetTheme(a.theme)
	c.Root().Background(ColorDarkroomBg)

	// Clean up any evicted animated VideoPlayers safely on the main UI thread.
	st.Cache.DrainEvicted()

	// Evaluate 0-frame original compare state BEFORE drawing stage so there is zero frame lag.
	a.CompareHoldActive = st.Mode == app.ModeQuickEdit && (c.KeyDown(myui.KeyBackslash) || a.origPillPressed)

	// Flush any pending toast from async export/clipboard goroutines
	a.toastMu.Lock()
	toastMsg := a.pendingToast
	a.pendingToast = ""
	a.toastMu.Unlock()
	if toastMsg != "" {
		c.Toast(toastMsg)
	}

	winW, winH := c.Size()

	// Animate collapsible right drawer width smoothly (200ms ease-out).
	root := myui.Box(c.Key("aicsiy-root")).Fill().Background(ColorDarkroomBg)
	targetDrawerW := float32(0)
	if st.SidebarOpen && !st.PureCanvas {
		targetDrawerW = DrawerExpandedWidth
	}
	drawerW := root.Animate("drawer-width", targetDrawerW, 200*time.Millisecond)
	stageW := max(winW-drawerW, 240)

	var (
		imgW, imgH float32
		insets     app.SafeInsets
		topHovered bool
	)

	root.Children(func() {
		// Main horizontal split: Left Safe Stage + Right Collapsible Glass Drawer
		myui.Row(c.Key("main-split")).Fill().AlignItems(myui.Stretch).Children(func() {
			imgW, imgH, insets, topHovered = a.buildStage(c, stageW, winH)

			if drawerW > 1 {
				drawer := myui.Column(c.Key("right-drawer")).
					Width(drawerW).FillHeight().Shrink(0).Clip().
					Background(ColorDrawerBg).
					Border(1, ColorDrawerBorder)
				// Top 44 DIP strip inside the drawer aligns with the fixed top-right window controls & drags window.
				drawer.Children(func() {
					drag := myui.Box(c.Key("drawer-top-drag")).Height(44).FillWidth().Shrink(0).DragWindow()
					if drag.Hovered() {
						topHovered = true
					}
					a.buildDrawer(c, drawerW)
				})
			}
		})

		// Fixed window top-right explicit fade-in controls: [ - | □ | × ]
		a.chrome.buildWindowControls(c, st, topHovered)

		// Command Palette overlay (Ctrl+K, implemented in Step 8)
		if st.PaletteOpen && a.buildPaletteHook != nil {
			a.buildPaletteHook(c)
		}
	})

	// Handle global keyboard shortcuts (skipping single-key shortcuts while typing inside a search field).
	a.handleShortcuts(c, stageW, winH, imgW, imgH, insets)
}

func (a *AppUI) handleShortcuts(c *myui.Context, stageW, stageH, imgW, imgH float32, insets app.SafeInsets) {
	st := a.State

	// Always-active modifier shortcuts
	if c.Shortcut(myui.Cmd, myui.KeyO) && !c.ShortcutRepeated() {
		a.openFilePicker()
		return
	}
	if c.Shortcut(myui.Cmd, myui.KeyW) && !c.ShortcutRepeated() {
		if st.Host != nil {
			st.Host.Close()
		}
		return
	}
	if c.Shortcut(myui.Cmd, myui.KeyK) && !c.ShortcutRepeated() {
		st.PaletteOpen = !st.PaletteOpen
		return
	}
	if c.Shortcut(myui.Cmd, myui.KeyC) && !c.ShortcutRepeated() {
		if a.onCopyShortcut != nil {
			a.onCopyShortcut(c)
		}
		return
	}
	if c.Shortcut(myui.Cmd, myui.KeyS) && !c.ShortcutRepeated() {
		if a.onSaveShortcut != nil {
			a.onSaveShortcut(c)
		}
		return
	}
	if c.Shortcut(myui.Cmd, myui.KeyZ) && !c.ShortcutRepeated() {
		if a.onUndoShortcut != nil {
			a.onUndoShortcut(c)
		}
		return
	}
	if (c.Shortcut(myui.Cmd|myui.Shift, myui.KeyZ) || c.Shortcut(myui.Cmd, myui.KeyY)) && !c.ShortcutRepeated() {
		if a.onRedoShortcut != nil {
			a.onRedoShortcut(c)
		}
		return
	}

	// Escape cleanly unwinds one level up (Palette -> Annotate -> QuickEdit -> PureCanvas)
	if c.Shortcut(0, myui.KeyEscape) && !c.ShortcutRepeated() {
		switch {
		case st.PaletteOpen:
			st.PaletteOpen = false
		case st.PureCanvas:
			st.PureCanvas = false
		case st.Mode == app.ModeQuickEdit && a.Recipe.AnnotateActive:
			a.Recipe.AnnotateActive = false
			a.Recipe.CropActive = true
		case st.Mode == app.ModeQuickEdit:
			st.ExitQuickEdit()
		}
		return
	}

	// Never hijack single-key shortcuts while typing inside a text field (e.g. Command Palette search)
	if c.FocusTakesText() || st.PaletteOpen {
		return
	}

	// Tab: All I Can See Is You pure canvas mode
	if c.Shortcut(0, myui.KeyTab) && !c.ShortcutRepeated() {
		st.TogglePureCanvas()
		return
	}

	// I: toggle right inspector drawer
	if c.Shortcut(0, myui.KeyI) && !c.ShortcutRepeated() {
		st.ToggleSidebar()
		return
	}

	// P: toggle window AlwaysOnTop pin
	if c.Shortcut(0, myui.KeyP) && !c.ShortcutRepeated() {
		st.TogglePin()
		if st.Pinned {
			c.Toast("Pinned on top")
		} else {
			c.Toast("Unpinned")
		}
		return
	}

	// E: toggle Quick Edit mode
	if c.Shortcut(0, myui.KeyE) && !c.ShortcutRepeated() {
		st.ToggleQuickEdit()
		return
	}

	// Z: toggle crisp Pixelated scaling
	if c.Shortcut(0, myui.KeyZ) && !c.ShortcutRepeated() {
		st.Viewport.Pixelated = !st.Viewport.Pixelated
		if st.Viewport.Pixelated {
			c.Toast("Pixelated crisp zoom ON")
		} else {
			c.Toast("Smooth zoom ON")
		}
		return
	}

	// R / Shift+R: rotate 90° CW / CCW
	if c.Shortcut(0, myui.KeyR) && !c.ShortcutRepeated() {
		st.Viewport.RotateCW()
		return
	}
	if c.Shortcut(myui.Shift, myui.KeyR) && !c.ShortcutRepeated() {
		st.Viewport.RotateCCW()
		return
	}

	// B: cycle darkroom / pure black / transparency checkerboard
	if c.Shortcut(0, myui.KeyB) && !c.ShortcutRepeated() {
		st.CycleBgStyle()
		return
	}

	// 0 / F: Fit; 1: 1:1 Actual Size; =/+ and -: zoom step
	if (c.Shortcut(0, myui.Key0) || c.Shortcut(0, myui.KeyF)) && !c.ShortcutRepeated() {
		st.Viewport.Fit()
		return
	}
	if c.Shortcut(0, myui.Key1) && !c.ShortcutRepeated() && imgW > 0 {
		st.Viewport.SetActualSize(-1, -1, stageW, stageH, imgW, imgH, insets)
		return
	}
	if c.Shortcut(0, myui.KeyEqual) && imgW > 0 {
		cx, cy := st.Viewport.AnchorCenter(stageW, stageH, imgW, imgH, insets)
		st.Viewport.ZoomAt(cx, cy, stageW, stageH, imgW, imgH, 1.25, insets)
		return
	}
	if c.Shortcut(0, myui.KeyMinus) && imgW > 0 {
		cx, cy := st.Viewport.AnchorCenter(stageW, stageH, imgW, imgH, insets)
		st.Viewport.ZoomAt(cx, cy, stageW, stageH, imgW, imgH, 0.8, insets)
		return
	}

	// Image navigation (Inspect mode): Left/Right or A/D
	if st.Mode == app.ModeInspect {
		if c.Shortcut(0, myui.KeyRight) || c.Shortcut(0, myui.KeyD) {
			st.NextImage()
			return
		}
		if c.Shortcut(0, myui.KeyLeft) || c.Shortcut(0, myui.KeyA) {
			st.PrevImage()
			return
		}
	}
}

func (a *AppUI) openFilePicker() {
	if a.State.Host == nil {
		return
	}
	a.State.Host.OpenFileDialog(func(paths []string) {
		if len(paths) > 0 {
			a.State.OpenPaths(paths)
		}
	})
}

func (a *AppUI) pushToast(msg string) {
	a.toastMu.Lock()
	a.pendingToast = msg
	a.toastMu.Unlock()
	if a.State.Host != nil {
		a.State.Host.Update(func() {})
	}
}

func (a *AppUI) copyEditedToClipboard(c *myui.Context) {
	curPath := a.State.Playlist.Current()
	if curPath == "" || a.State.Host == nil {
		return
	}
	recipe := a.Recipe
	rot90 := a.State.Viewport.Rotation90
	anns := append([]editor.Annotation(nil), a.Annotations.Items...)

	c.Toast("Copying image...")
	go func() {
		src, _, err := decoder.DecodeSource(context.Background(), curPath)
		if err != nil {
			a.pushToast("Copy failed: " + err.Error())
			return
		}
		rendered := editor.RenderEdited(src, recipe, rot90, anns)
		pngBytes, err := editor.EncodeBytes(rendered, ".png")
		if err != nil {
			a.pushToast("Encode failed: " + err.Error())
			return
		}
		if err := a.State.Host.WriteClipboardImage(pngBytes); err != nil {
			a.pushToast("Clipboard failed: " + err.Error())
			return
		}
		a.pushToast("Copied image to clipboard")
	}()
}

func (a *AppUI) saveEditedCopy(c *myui.Context) {
	curPath := a.State.Playlist.Current()
	if curPath == "" || a.State.Host == nil {
		return
	}
	recipe := a.Recipe
	rot90 := a.State.Viewport.Rotation90
	anns := append([]editor.Annotation(nil), a.Annotations.Items...)
	suggested := editor.SuggestCopyPath(curPath)

	a.State.Host.SaveFileDialog(suggested, func(dstPath string) {
		if dstPath == "" {
			return
		}
		a.pushToast("Saving copy...")
		go func() {
			src, _, err := decoder.DecodeSource(context.Background(), curPath)
			if err != nil {
				a.pushToast("Save failed: " + err.Error())
				return
			}
			rendered := editor.RenderEdited(src, recipe, rot90, anns)
			data, err := editor.EncodeBytes(rendered, filepath.Ext(dstPath))
			if err != nil {
				a.pushToast("Encode failed: " + err.Error())
				return
			}
			savedPath, err := editor.SaveCopyAtomic(curPath, dstPath, data)
			if err != nil {
				a.pushToast("Write failed: " + err.Error())
				return
			}
			a.pushToast("Saved copy: " + filepath.Base(savedPath))
		}()
	})
}
