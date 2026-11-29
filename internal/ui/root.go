package ui

import (
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/decoder"

	myui "github.com/egoist/mygo/ui"
)

const DrawerExpandedWidth = float32(272)

// AppUI renders the entire aicsiy native GPU interface and dispatches keyboard/pointer interactions.
type AppUI struct {
	State  *app.State
	theme  *myui.Theme
	chrome ChromeState
	stage  StageState

	CompareHoldActive bool

	// Extension hooks populated in Steps 5-8 without coupling Step 3 core chrome:
	buildDrawerHook    func(c *myui.Context, drawerW float32)
	buildQuickEditDock func(c *myui.Context, stageW, stageH, imgW, imgH float32, insets app.SafeInsets)
	drawImageHook      func(p *myui.Painter, stageRect, dst myui.Rect, asset *decoder.Asset)
	buildStageOverlay  func(c *myui.Context, stageW, stageH float32, dst myui.Rect, asset *decoder.Asset)
	buildPaletteHook   func(c *myui.Context)
	onCopyShortcut     func(c *myui.Context)
	onSaveShortcut     func(c *myui.Context)
	onUndoShortcut     func(c *myui.Context)
	onRedoShortcut     func(c *myui.Context)
}

// NewAppUI creates a new root UI controller bound to state.
func NewAppUI(state *app.State) *AppUI {
	return &AppUI{
		State: state,
		theme: DarkroomTheme(),
	}
}

// View is the MyGo ui.View entry point invoked on the main UI thread.
func (a *AppUI) View(c *myui.Context) {
	st := a.State
	c.SetTheme(a.theme)
	c.Root().Background(ColorDarkroomBg)

	// Clean up any evicted animated VideoPlayers safely on the main UI thread.
	st.Cache.DrainEvicted()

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
					if a.buildDrawerHook != nil {
						a.buildDrawerHook(c, drawerW)
					} else {
						a.buildPlaceholderDrawer(c)
					}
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

func (a *AppUI) buildPlaceholderDrawer(c *myui.Context) {
	st := a.State
	_, asset, _ := st.CurrentAsset()
	myui.Column(c).Grow(1).Padding(8, 16, 16, 16).Gap(10).Children(func() {
		myui.Text(c, "Inspector").FontSize(13).Bold().TextColor(ColorTextPrimary)
		if asset != nil {
			myui.Text(c, FormatFileSize(asset.FileSize)).FontSize(12).Font("monospace").TextColor(ColorTextSecondary)
		} else {
			myui.Text(c, "No image selected").FontSize(12).TextColor(ColorTextMuted)
		}
	})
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

	// Escape closes overlays / exits QuickEdit / exits PureCanvas cleanly
	if c.Shortcut(0, myui.KeyEscape) && !c.ShortcutRepeated() {
		switch {
		case st.PaletteOpen:
			st.PaletteOpen = false
		case st.PureCanvas:
			st.PureCanvas = false
		case st.Mode == app.ModeQuickEdit:
			st.Mode = app.ModeInspect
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
