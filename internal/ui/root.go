package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/i18n"

	"github.com/egoist/mygo/plugins/glass"
	myui "github.com/egoist/mygo/ui"
)

const DrawerExpandedWidth = float32(284)

type imageSession struct {
	recipe      editor.Recipe
	rotation90  int
	annotations editor.AnnotationStack
}

// AppUI renders the entire aicsiy native GPU interface and dispatches keyboard/pointer interactions.
type AppUI struct {
	State      *app.State
	theme      *myui.Theme
	chrome     ChromeState
	stage      StageState
	metaStore  *cache.MetaStore
	thumbStore *cache.ThumbStore
	minimap    MinimapState

	// Non-destructive Quick Edit state & per-image session memory
	Recipe         editor.Recipe
	Annotations    editor.AnnotationStack
	annotateUI     AnnotateUIState
	grader         *editor.GPUGrader
	dial           DialState
	cropDrag       CropDragState
	activeEditPath string
	sessionEdits   map[string]*imageSession

	// Command Palette (Ctrl+K) & Right-Click Context Menu state
	paletteQuery    string
	paletteSelected int
	ctxMenuOpen     bool

	CompareHoldActive bool
	origPillPressed   bool

	// Pending toast messages sent from async export/clipboard workers to display on main UI thread
	toastMu      sync.Mutex
	pendingToast string

	// Extension hooks
	buildQuickEditDrawer func(c *myui.Context, drawerW float32)
	buildQuickEditDock   func(c *myui.Context, stageW, stageH, imgW, imgH float32, insets app.SafeInsets)
	drawImageHook        func(p *myui.Painter, stageRect, dst myui.Rect, asset *decoder.Asset)
	buildStageOverlay    func(c *myui.Context, stageW, stageH float32, dst myui.Rect, asset *decoder.Asset)
	buildAnnotatePanel   func(c *myui.Context)
	buildAnnotateStage   func(c *myui.Context, dst myui.Rect, asset *decoder.Asset)
	buildPaletteHook     func(c *myui.Context)
	buildSettingsHook    func(c *myui.Context)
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
		State:        state,
		theme:        DarkroomTheme(),
		Recipe:       editor.NewRecipe(),
		grader:       editor.NewGPUGrader(),
		sessionEdits: make(map[string]*imageSession),
	}
	a.annotateUI.SelectedIdx = -1
	notify := func() {
		if state.Host != nil {
			state.Host.Update(func() {})
		}
	}
	a.metaStore = cache.NewMetaStore(notify)
	a.thumbStore = cache.NewThumbStore(48, notify)

	// Wire Quick Edit GPU renderer, bottom dial dock, right adjustments drawer & stage crop/split overlay.
	a.drawImageHook = func(p *myui.Painter, _ myui.Rect, dst myui.Rect, asset *decoder.Asset) {
		a.grader.DrawBitmap(
			p,
			dst,
			asset.Bitmap,
			asset.Width,
			asset.Height,
			a.Recipe,
			a.State.Viewport.Rotation90,
			a.State.Viewport.Pixelated,
			a.CompareHoldActive,
			a.isCropAppliedOnStage(),
		)
	}
	a.buildQuickEditDock = a.buildQuickEditDockView
	a.buildQuickEditDrawer = a.buildQuickEditDrawerView
	a.buildStageOverlay = a.buildQuickEditStageOverlay
	a.buildAnnotatePanel = a.buildAnnotatePanelView
	a.buildAnnotateStage = a.buildAnnotateStageView
	a.buildPaletteHook = a.buildCommandPalette
	a.buildSettingsHook = a.buildSettingsCenter

	a.hasAnnotationsFn = func() bool { return len(a.Annotations.Items) > 0 }
	a.clearAnnotationsFn = func() { a.Annotations.Clear() }

	a.onCopyShortcut = a.copyEditedToClipboard
	a.onSaveShortcut = a.saveEditedCopy
	a.onUndoShortcut = func(c *myui.Context) {
		if a.Annotations.Undo() {
			c.Toast(a.tr().ToastUndoAnn)
		}
	}
	a.onRedoShortcut = func(c *myui.Context) {
		if a.Annotations.Redo() {
			c.Toast(a.tr().ToastRedoAnn)
		}
	}

	prevHook := state.OnImageChanged
	state.OnImageChanged = func(path string) {
		// Save current non-destructive session edits before switching images
		if a.activeEditPath != "" && a.activeEditPath != path {
			if a.Recipe.IsModified() || state.Viewport.Rotation90 != 0 || a.hasAnnotations() {
				a.sessionEdits[a.activeEditPath] = &imageSession{
					recipe:      a.Recipe,
					rotation90:  a.stage.lastRotation90,
					annotations: a.Annotations.Clone(),
				}
			} else {
				delete(a.sessionEdits, a.activeEditPath)
			}
		}
		a.activeEditPath = path
		a.annotateUI.SelectedIdx = -1
		a.annotateUI.drawing = false
		a.annotateUI.moving = false
		if path == "" {
			a.Recipe.Reset()
			a.Annotations.ResetHard()
			a.sessionEdits = make(map[string]*imageSession)
			a.thumbStore.Clear()
		} else if saved, ok := a.sessionEdits[path]; ok {
			a.Recipe = saved.recipe
			state.Viewport.Rotation90 = saved.rotation90
			a.Annotations = saved.annotations.Clone()
		} else {
			a.Recipe.Reset()
			a.Annotations.ResetHard()
		}
		if prevHook != nil {
			prevHook(path)
		}
	}
	return a
}

func (a *AppUI) pillGlass(interactive bool) glass.Glass {
	return PillGlassFor(a.State.Settings.GlassPreset, interactive)
}

func (a *AppUI) clearStageGlass(interactive bool) glass.Glass {
	return ClearStageGlassFor(a.State.Settings.GlassPreset, interactive)
}

func (a *AppUI) drawerGlass() glass.Glass {
	return DrawerGlassFor(a.State.Settings.GlassPreset)
}

func (a *AppUI) modalGlass() glass.Glass {
	return ModalGlassFor(a.State.Settings.GlassPreset)
}

// isCropAppliedOnStage reports whether the active viewport & GPU shader should frame ONLY the
// cropped sub-region (true in Inspect mode, Light & Color tab, and Annotate tab; false inside
// the Crop & Geometry tab where the user sees the full image beneath the dimmed crop mask).
func (a *AppUI) isCropAppliedOnStage() bool {
	return !(a.State.Mode == app.ModeQuickEdit && a.State.EditTab == app.EditTabCrop)
}

// displayedBaseSize returns the pre-rotation (w, h) to feed into Viewport so that when
// Viewport.EffectiveSize applies Rotation90, the resulting oriented dimensions match the active crop.
func (a *AppUI) displayedBaseSize(rawW, rawH float32) (float32, float32) {
	if rawW <= 0 || rawH <= 0 || !a.isCropAppliedOnStage() || a.Recipe.Crop.IsFull() {
		return rawW, rawH
	}
	ew, eh := a.State.Viewport.EffectiveSize(rawW, rawH)
	cw := ew * float32(a.Recipe.Crop.Width())
	ch := eh * float32(a.Recipe.Crop.Height())
	rot := ((a.State.Viewport.Rotation90 % 360) + 360) % 360
	if rot == 90 || rot == 270 {
		return ch, cw
	}
	return cw, ch
}

func (a *AppUI) tr() *i18n.Strings {
	return a.State.Strings()
}

func (a *AppUI) bgLabel(bg app.BgStyle) string {
	tr := a.tr()
	switch bg {
	case app.BgDarkroom:
		return tr.BgDarkroom
	case app.BgPureBlack:
		return tr.BgPureBlack
	case app.BgChecker:
		return tr.BgChecker
	default:
		return tr.BgAmbient
	}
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
	if !c.FocusTakesText() {
		// Ensure single-key shortcuts (E, I, R, Z, B, T, F, P) work even when a Chinese IME is active!
		c.Root().InputMethod(false)
	}
	a.stage.lastRotation90 = st.Viewport.Rotation90
	if a.activeEditPath == "" && st.Playlist.Current() != "" {
		a.activeEditPath = st.Playlist.Current()
	}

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
	root := myui.Box(c.Key("aicsiy-root")).Fill().Background(stageBgColor(st.BgStyle))
	targetDrawerW := float32(0)
	if st.SidebarOpen && !st.PureCanvas {
		targetDrawerW = DrawerExpandedWidth
	}
	drawerW := root.Animate("drawer-width", targetDrawerW, 200*time.Millisecond)
	stageW := max(winW-drawerW, 240)

	// Fetch active palette early so the ambient chromatic darkroom aura illuminates
	// BOTH the stage periphery and the right Liquid Glass drawer seamlessly.
	var ambientSwatches []cache.Swatch
	if curPath := st.Playlist.Current(); curPath != "" {
		_, asset, _ := st.CurrentAsset()
		if asset != nil && asset.Thumb != nil {
			ambientSwatches = a.metaStore.Get(curPath, asset.Thumb).Swatches
		} else {
			ambientSwatches = a.metaStore.Get(curPath, nil).Swatches
		}
	}

	if st.BgStyle == app.BgAmbientDarkroom {
		root.Draw(func(p *myui.Painter, r myui.Rect) {
			paintAmbientDarkroomAura(p, r, ambientSwatches, st.Settings.GlassPreset)
		})
	}

	var (
		imgW, imgH float32
		insets     app.SafeInsets
		topHovered bool
	)

	root.Children(func() {
		// Main horizontal split: Left Safe Stage + Right Collapsible Liquid Glass Drawer
		myui.Row(c.Key("main-split")).Fill().AlignItems(myui.Stretch).Children(func() {
			imgW, imgH, insets, topHovered = a.buildStage(c, stageW, winH)

			if drawerW > 1 {
				// Genuine translucent Liquid Glass right drawer (refracts ambient backdrop seamlessly)
				drawer := myui.Row(c.Key("right-drawer")).
					Width(drawerW).FillHeight().Shrink(0).Clip().
					Material(a.drawerGlass())
				drawer.Children(func() {
					// Delicate 1px vertical specular frosted edge separator
					myui.Box(c).Width(1).FillHeight().Shrink(0).Background(ColorDrawerSep)
					myui.Column(c).Grow(1).FillHeight().Children(func() {
						// Top 48 DIP strip inside drawer houses fixed top-right window controls & drags window
						drag := myui.Box(c.Key("drawer-top-drag")).Height(48).FillWidth().Shrink(0).DragWindow()
						if drag.Hovered() {
							topHovered = true
						}
						a.buildDrawer(c, drawerW)
					})
				})
			}
		})

		// Fixed window top-right explicit fade-in controls: [ - | □ | × ]
		a.chrome.buildWindowControls(c, st, topHovered)

		// Independent Settings Center overlay (Ctrl+, or Gear icon)
		if st.SettingsOpen && a.buildSettingsHook != nil {
			a.buildSettingsHook(c)
		}

		// Command Palette overlay (Ctrl+K)
		if st.PaletteOpen && a.buildPaletteHook != nil {
			a.buildPaletteHook(c)
		}

		// Unified Liquid Glass Toast Pills at top-center (never obscures bottom dock or context menus)
		myui.ToastViewportBase(c, func(viewport myui.Element, toasts []myui.Toast) {
			viewport.Padding(56, 16, 0, 16).Gap(6).
				Justify(myui.Start).AlignItems(myui.Center).
				PassThrough()
			for _, t := range toasts {
				tp := myui.ToastBase(c, t)
				tp.Root.Row().
					Height(32).Padding(0, 14).Gap(7).
					AlignItems(myui.Center).Radius(16).
					Material(a.pillGlass(false)).
					Shadow(0, 10, 26, 0, ColorPillShadow).
					IgnoreInput(true).
					Children(func() {
						myui.Box(c).Size(6, 6).Radius(3).Background(ColorAccentCyan)
						myui.Text(c, t.Title).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary).SingleLine()
					})
			}
		})
	})

	// Handle global keyboard shortcuts (skipping single-key shortcuts while typing inside a search field).
	a.handleShortcuts(c, stageW, winH, imgW, imgH, insets)
}

func (a *AppUI) handleShortcuts(c *myui.Context, stageW, stageH, imgW, imgH float32, insets app.SafeInsets) {
	st := a.State

	// Always-active modifier shortcuts
	if c.Shortcut(myui.Cmd, myui.KeyComma) && !c.ShortcutRepeated() {
		st.SettingsOpen = !st.SettingsOpen
		if st.SettingsOpen {
			st.PaletteOpen = false
		}
		return
	}
	if c.Shortcut(0, myui.KeyF11) && !c.ShortcutRepeated() {
		if st.Host != nil {
			st.Host.ToggleFullScreen()
		}
		return
	}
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
		if st.PaletteOpen {
			st.SettingsOpen = false
		}
		return
	}
	if c.Shortcut(myui.Cmd, myui.KeyC) && !c.ShortcutRepeated() {
		if a.onCopyShortcut != nil {
			a.onCopyShortcut(c)
		}
		return
	}
	if c.Shortcut(myui.Cmd|myui.Shift, myui.KeyS) && !c.ShortcutRepeated() {
		a.saveOverwriteCurrent(c)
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

	// Escape cleanly unwinds one level up (ContextMenu -> Settings -> Palette -> PureCanvas -> QuickEdit)
	if c.Shortcut(0, myui.KeyEscape) && !c.ShortcutRepeated() {
		switch {
		case a.ctxMenuOpen:
			a.ctxMenuOpen = false
		case st.SettingsOpen:
			st.SettingsOpen = false
		case st.PaletteOpen:
			st.PaletteOpen = false
		case st.PureCanvas:
			st.PureCanvas = false
		case st.Mode == app.ModeQuickEdit && st.EditTab == app.EditTabAnnotate && a.annotateUI.SelectedIdx >= 0:
			a.annotateUI.SelectedIdx = -1
		case st.Mode == app.ModeQuickEdit:
			st.ExitQuickEdit()
		}
		return
	}

	// Never hijack single-key shortcuts while typing inside a text field or browsing modal screens
	if c.FocusTakesText() || st.PaletteOpen || st.SettingsOpen || a.ctxMenuOpen {
		return
	}

	// Delete / Backspace removes selected annotation in Annotate workspace
	if (c.Shortcut(0, myui.KeyDelete) || c.Shortcut(0, myui.KeyBackspace)) && !c.ShortcutRepeated() {
		if st.Mode == app.ModeQuickEdit && st.EditTab == app.EditTabAnnotate && a.annotateUI.SelectedIdx >= 0 {
			if a.Annotations.DeleteAt(a.annotateUI.SelectedIdx) {
				a.annotateUI.SelectedIdx = -1
				c.Toast(a.tr().ToastDeletedAnn)
			}
			return
		}
	}

	// T: toggle bottom folder thumbnail filmstrip
	if c.Shortcut(0, myui.KeyT) && !c.ShortcutRepeated() {
		st.Settings.ShowFilmstrip = !st.Settings.ShowFilmstrip
		st.PersistSettings()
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
			c.Toast(a.tr().ToastPinned)
		} else {
			c.Toast(a.tr().ToastUnpinned)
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
		st.Settings.Pixelated = st.Viewport.Pixelated
		st.PersistSettings()
		if st.Viewport.Pixelated {
			c.Toast(a.tr().ToastPixelOn)
		} else {
			c.Toast(a.tr().ToastPixelOff)
		}
		return
	}

	// R / Shift+R: rotate 90° CW / CCW (keeping CropRect aligned!)
	if c.Shortcut(0, myui.KeyR) && !c.ShortcutRepeated() {
		st.Viewport.RotateCW()
		a.Recipe.Crop = a.Recipe.Crop.RotateCW()
		return
	}
	if c.Shortcut(myui.Shift, myui.KeyR) && !c.ShortcutRepeated() {
		st.Viewport.RotateCCW()
		a.Recipe.Crop = a.Recipe.Crop.RotateCCW()
		return
	}

	// B: cycle darkroom backdrop
	if c.Shortcut(0, myui.KeyB) && !c.ShortcutRepeated() {
		st.CycleBgStyle()
		c.Toast(fmt.Sprintf(a.tr().ToastBackdropFmt, a.bgLabel(st.BgStyle)))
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

func (a *AppUI) openFolderPicker() {
	if a.State.Host == nil {
		return
	}
	a.State.Host.OpenFolderDialog(func(dir string) {
		if dir != "" {
			_ = a.State.OpenPath(dir)
		}
	})
}

func (a *AppUI) trashCurrentImage(c *myui.Context) {
	cur := a.State.Playlist.Current()
	if cur == "" || a.State.Host == nil {
		return
	}
	name := filepath.Base(cur)
	if err := a.State.Host.TrashFile(cur); err != nil {
		c.Toast(a.tr().ToastTrashFailed + err.Error())
		return
	}
	a.State.RemoveCurrentFromPlaylist()
	c.Toast(fmt.Sprintf(a.tr().ToastTrashedFmt, name))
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
	tr := a.tr()

	c.Toast(tr.ToastCopyingImg)
	go func() {
		src, _, err := decoder.DecodeSource(context.Background(), curPath)
		if err != nil {
			a.pushToast(tr.ToastCopyFailed + err.Error())
			return
		}
		rendered := editor.RenderEdited(src, recipe, rot90, anns)
		pngBytes, err := editor.EncodeBytes(rendered, ".png")
		if err != nil {
			a.pushToast(tr.ToastCopyFailed + err.Error())
			return
		}
		if err := a.State.Host.WriteClipboardImage(pngBytes); err != nil {
			a.pushToast(tr.ToastCopyFailed + err.Error())
			return
		}
		a.pushToast(tr.ToastCopiedImg)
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
	prefFmt := a.State.Settings.ExportFormat
	jpegQ := a.State.Settings.JPEGQuality
	suggested := editor.SuggestCopyPathWithFormat(curPath, prefFmt)
	tr := a.tr()

	a.State.Host.SaveFileDialog(suggested, func(dstPath string) {
		if dstPath == "" {
			return
		}
		a.pushToast(tr.ToastSavingCopy)
		go func() {
			src, _, err := decoder.DecodeSource(context.Background(), curPath)
			if err != nil {
				a.pushToast(tr.ToastSaveFailed + err.Error())
				return
			}
			rendered := editor.RenderEdited(src, recipe, rot90, anns)
			data, err := editor.EncodeBytesWithQuality(rendered, filepath.Ext(dstPath), jpegQ)
			if err != nil {
				a.pushToast(tr.ToastSaveFailed + err.Error())
				return
			}
			savedPath, err := editor.SaveCopyAtomic(curPath, dstPath, data)
			if err != nil {
				a.pushToast(tr.ToastSaveFailed + err.Error())
				return
			}
			a.pushToast(fmt.Sprintf(tr.ToastSavedCopyFmt, filepath.Base(savedPath)))
		}()
	})
}

func (a *AppUI) saveOverwriteCurrent(c *myui.Context) {
	curPath := a.State.Playlist.Current()
	if curPath == "" {
		return
	}
	ext := filepath.Ext(curPath)
	recipe := a.Recipe
	rot90 := a.State.Viewport.Rotation90
	anns := append([]editor.Annotation(nil), a.Annotations.Items...)
	jpegQ := a.State.Settings.JPEGQuality
	tr := a.tr()

	c.Toast(tr.ToastSavingCopy)
	go func() {
		src, _, err := decoder.DecodeSource(context.Background(), curPath)
		if err != nil {
			a.pushToast(tr.ToastSaveFailed + err.Error())
			return
		}
		rendered := editor.RenderEdited(src, recipe, rot90, anns)
		data, err := editor.EncodeBytesWithQuality(rendered, ext, jpegQ)
		if err != nil {
			a.pushToast(tr.ToastSaveFailed + err.Error())
			return
		}
		if err := editor.SaveOverwriteAtomic(curPath, data); err != nil {
			a.pushToast(tr.ToastSaveFailed + err.Error())
			return
		}
		if a.State.Host != nil {
			a.State.Host.Update(func() {
				a.Recipe.Reset()
				a.Annotations.ResetHard()
				a.State.Viewport.Rotation90 = 0
				delete(a.sessionEdits, curPath)
				a.State.Cache.Clear()
				_ = a.State.OpenPath(curPath)
			})
		}
		a.pushToast(fmt.Sprintf(tr.ToastSavedOrigFmt, filepath.Base(curPath)))
	}()
}
