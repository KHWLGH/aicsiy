package ui

import (
	"fmt"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

// buildStageContextMenu attaches an Apple Liquid Glass right-click context menu to the stage.
func (a *AppUI) buildStageContextMenu(
	c *myui.Context,
	target myui.Element,
	stageW, stageH, imgW, imgH float32,
	insets app.SafeInsets,
) {
	st := a.State
	tr := a.tr()

	menu := myui.ContextMenuBase(c, target, &a.ctxMenuOpen)
	menu.Popup(func(panel myui.Element) {
		panel.Width(244).Padding(5).Gap(1)
		a.styleFloatingMenuPanel(panel, 13)

		if !st.HasImage() {
			if ctxMenuItem(c, menu.Item(), IconFolder, tr.MenuOpenImage, a.scLabel(app.ShortcutOpenImage), false, false).Clicked() {
				a.openFilePicker()
			}
			if ctxMenuItem(c, menu.Item(), IconFolder, tr.MenuOpenFolder, "", false, false).Clicked() {
				a.openFolderPicker()
			}
			if ctxMenuItem(c, menu.Item(), IconPlus, tr.MenuNewWindow, a.scLabel(app.ShortcutNewWindow), false, false).Clicked() {
				a.openNewWindow(c)
			}
			if ctxMenuItem(c, menu.Item(), IconPaste, tr.MenuPasteImage, a.scLabel(app.ShortcutPasteImage), false, false).Clicked() {
				a.pasteFromClipboard(c)
			}

			ctxMenuSep(c)

			a.buildBackdropSubmenu(c, menu, tr.MenuBackdrop)
			if ctxMenuCheckItem(c, menu.CheckItem(st.Pinned), tr.MenuPin, a.scLabel(app.ShortcutPin), st.Pinned).Clicked() {
				st.TogglePin()
				if st.Pinned {
					c.Toast(tr.ToastPinned)
				} else {
					c.Toast(tr.ToastUnpinned)
				}
			}

			ctxMenuSep(c)

			if ctxMenuItem(c, menu.Item(), IconSettings, tr.MenuSettings, a.scLabel(app.ShortcutSettings), false, false).Clicked() {
				st.SettingsOpen = true
			}
			if ctxMenuItem(c, menu.Item(), IconSearch, tr.MenuCommandPalette, a.scLabel(app.ShortcutCommandPalette), false, false).Clicked() {
				st.PaletteOpen = true
			}
			if ctxMenuItem(c, menu.Item(), IconGlobe, tr.MenuSwitchLang, "", false, false).Clicked() {
				st.ToggleLang()
				c.Toast(a.tr().ToastLangSwitched)
			}
			return
		}

		// --- Group 1: Quick Edit & View ---
		editLbl := tr.MenuQuickEdit
		if a.isEditingMode() {
			editLbl = tr.MenuExitQuickEdit
		}
		if ctxMenuItem(c, menu.Item(), IconEditPen, editLbl, a.scLabel(app.ShortcutQuickEdit), a.isEditingMode(), false).Clicked() {
			if a.isEditingMode() {
				a.requestFinishEditing()
			} else {
				st.ToggleQuickEdit()
			}
		}
		isFit := st.Viewport.IsAtFit(stageW, stageH, imgW, imgH, insets)
		if ctxMenuItem(c, menu.Item(), nil, tr.MenuFit, a.scLabel(app.ShortcutFitStage), isFit, false).Clicked() {
			st.Viewport.Fit()
		}
		isActual := !isFit && st.Viewport.Percent(stageW, stageH, imgW, imgH, insets) == 100
		if ctxMenuItem(c, menu.Item(), nil, tr.MenuActual, a.scLabel(app.ShortcutActualSize), isActual, false).Clicked() && imgW > 0 {
			st.Viewport.SetActualSize(-1, -1, stageW, stageH, imgW, imgH, insets)
		}
		if ctxMenuItem(c, menu.Item(), IconRotate, tr.MenuRotateCW, a.scLabel(app.ShortcutRotateCW), false, false).Clicked() && st.HasImage() {
			if a.isEditingMode() {
				a.commitPendingText()
				a.recordEditSnapshot()
			}
			a.rotateCW()
		}
		if ctxMenuItem(c, menu.Item(), IconRotateCCW, tr.MenuRotateCCW, a.scLabel(app.ShortcutRotateCCW), false, false).Clicked() && st.HasImage() {
			if a.isEditingMode() {
				a.commitPendingText()
				a.recordEditSnapshot()
			}
			a.rotateCCW()
		}
		a.buildViewDarkroomSubmenu(c, menu)

		ctxMenuSep(c)

		// --- Group 2: Clipboard, Grading Recipe & Output ---
		if ctxMenuItem(c, menu.Item(), IconCopy, tr.MenuCopyImage, a.scLabel(app.ShortcutCopyImage), false, false).Clicked() {
			if a.onCopyShortcut != nil {
				a.onCopyShortcut(c)
			}
		}
		if ctxMenuItem(c, menu.Item(), IconPaste, tr.MenuPasteImage, a.scLabel(app.ShortcutPasteImage), false, false).Clicked() {
			a.pasteFromClipboard(c)
		}
		if ctxMenuItem(c, menu.Item(), IconSliders, tr.CopyRecipeBtn, a.scLabel(app.ShortcutCopyRecipe), false, false).Clicked() {
			a.copyColorRecipe(c)
		}
		if a.hasCopiedRecipe {
			if ctxMenuItem(c, menu.Item(), IconPasteGrade, tr.PasteRecipeBtn, a.scLabel(app.ShortcutPasteRecipe), false, false).Clicked() {
				a.pasteColorRecipe(c)
			}
		}
		if ctxMenuItem(c, menu.Item(), IconSave, tr.MenuSaveCopy, a.scLabel(app.ShortcutSave), false, false).Clicked() {
			if a.onSaveShortcut != nil {
				a.onSaveShortcut(c)
			}
		}

		ctxMenuSep(c)

		// --- Group 3: Explorer & File ---
		curPath := st.Playlist.Current()
		if ctxMenuItem(c, menu.Item(), IconFolder, tr.MenuShowInFolder, "", false, false).Clicked() {
			if st.Host != nil && curPath != "" {
				st.Host.ShowInFolder(curPath)
			}
		}
		if ctxMenuItem(c, menu.Item(), IconCopy, tr.MenuCopyPath, "", false, false).Clicked() && curPath != "" {
			c.WriteClipboard(curPath)
			c.Toast(tr.ToastCopiedPath)
		}
		if ctxMenuItem(c, menu.Item(), IconFolder, tr.MenuOpenImage, a.scLabel(app.ShortcutOpenImage), false, false).Clicked() {
			a.openFilePicker()
		}
		if ctxMenuItem(c, menu.Item(), IconNewWindow, tr.MenuOpenInNewWin, a.scLabel(app.ShortcutOpenNewWin), false, false).Clicked() {
			a.openFilePickerInNewWindow(c)
		}
		if ctxMenuItem(c, menu.Item(), IconPlus, tr.MenuNewWindow, a.scLabel(app.ShortcutNewWindow), false, false).Clicked() {
			a.openNewWindow(c)
		}

		ctxMenuSep(c)

		// --- Group 4: Settings, Palette, Close & Trash ---
		if ctxMenuItem(c, menu.Item(), IconSettings, tr.MenuSettings, a.scLabel(app.ShortcutSettings), false, false).Clicked() {
			st.SettingsOpen = true
		}
		if ctxMenuItem(c, menu.Item(), IconSearch, tr.MenuCommandPalette, a.scLabel(app.ShortcutCommandPalette), false, false).Clicked() {
			st.PaletteOpen = true
		}
		if ctxMenuItem(c, menu.Item(), IconArrowLeft, tr.MenuCloseImage, "", false, false).Clicked() {
			a.guardUnsavedBeforeSwitch(func() { st.CloseImage() })
		}
		if ctxMenuItem(c, menu.Item(), IconTrash, tr.MenuMoveToTrash, a.scLabel(app.ShortcutTrashFile), false, true).Clicked() {
			a.trashCurrentImage(c)
		}
	})
}

func (a *AppUI) buildViewDarkroomSubmenu(c *myui.Context, menu myui.MenuParts) {
	st := a.State
	tr := a.tr()

	sub := menu.SubmenuItem().
		Height(26).FillWidth().Padding(0, 8).Radius(7).
		AlignItems(myui.Center).Gap(8).
		Cursor(myui.CursorPointer).
		Label(tr.MenuViewDarkroom)
	if sub.Highlighted() {
		sub.Background(ColorPillHover)
	}
	sub.Children(func() {
		myui.Box(c).Size(15, 15).Center().Children(func() {
			myui.Box(c).Size(6, 6).Radius(3).Background(ColorAccentCyan)
		})
		myui.Text(c, tr.MenuViewDarkroom).FontSize(12).TextColor(ColorTextPrimary).Grow(1).SingleLine()
		myui.Icon(c, IconChevronRight).Size(12, 12).TextColor(ColorTextMuted)
	})

	menu.Submenu(sub, func(subPanel myui.Element) {
		subPanel.Width(220).Padding(5).Gap(1)
		a.styleFloatingMenuPanel(subPanel, 13)

		if ctxMenuCheckItem(c, menu.CheckItem(st.Viewport.Pixelated), tr.MenuPixelZoom, a.scLabel(app.ShortcutPixelZoom), st.Viewport.Pixelated).Clicked() {
			st.Viewport.Pixelated = !st.Viewport.Pixelated
			st.Settings.Pixelated = st.Viewport.Pixelated
			st.PersistSettings()
			if st.Viewport.Pixelated {
				c.Toast(tr.ToastPixelOn)
			} else {
				c.Toast(tr.ToastPixelOff)
			}
		}
		if ctxMenuCheckItem(c, menu.CheckItem(st.SidebarOpen), tr.MenuInspector, a.scLabel(app.ShortcutInspector), st.SidebarOpen).Clicked() {
			st.ToggleSidebar()
		}
		if ctxMenuCheckItem(c, menu.CheckItem(st.Settings.ShowFilmstrip), tr.MenuFilmstrip, a.scLabel(app.ShortcutFilmstrip), st.Settings.ShowFilmstrip).Clicked() {
			st.Settings.ShowFilmstrip = !st.Settings.ShowFilmstrip
			st.PersistSettings()
		}
		pureLbl := tr.MenuPureCanvas
		if st.PureCanvas {
			pureLbl = tr.MenuExitPureCanvas
		}
		if ctxMenuItem(c, menu.Item(), nil, pureLbl, a.scLabel(app.ShortcutPureCanvas), st.PureCanvas, false).Clicked() {
			st.TogglePureCanvas()
		}
		if ctxMenuItem(c, menu.Item(), IconFullscreen, tr.MenuFullscreen, a.scLabel(app.ShortcutFullscreen), st.Host != nil && st.Host.IsFullScreen(), false).Clicked() {
			if st.Host != nil {
				st.Host.ToggleFullScreen()
			}
		}
		if ctxMenuCheckItem(c, menu.CheckItem(st.Pinned), tr.MenuPin, a.scLabel(app.ShortcutPin), st.Pinned).Clicked() {
			st.TogglePin()
			if st.Pinned {
				c.Toast(tr.ToastPinned)
			} else {
				c.Toast(tr.ToastUnpinned)
			}
		}

		ctxMenuSep(c)
		a.buildBackdropRadios(c, menu)
	})
}

func (a *AppUI) buildBackdropSubmenu(c *myui.Context, menu myui.MenuParts, title string) {
	sub := menu.SubmenuItem().
		Height(26).FillWidth().Padding(0, 8).Radius(7).
		AlignItems(myui.Center).Gap(8).
		Cursor(myui.CursorPointer).
		Label(title)
	if sub.Highlighted() {
		sub.Background(ColorPillHover)
	}
	sub.Children(func() {
		myui.Box(c).Size(15, 15).Center().Children(func() {
			myui.Box(c).Size(6, 6).Radius(3).Background(ColorAccentCyan)
		})
		myui.Text(c, title).FontSize(12).TextColor(ColorTextPrimary).Grow(1).SingleLine()
		myui.Icon(c, IconChevronRight).Size(12, 12).TextColor(ColorTextMuted)
	})

	menu.Submenu(sub, func(subPanel myui.Element) {
		subPanel.Width(196).Padding(5).Gap(1)
		a.styleFloatingMenuPanel(subPanel, 13)
		a.buildBackdropRadios(c, menu)
	})
}

func (a *AppUI) buildBackdropRadios(c *myui.Context, menu myui.MenuParts) {
	st := a.State
	tr := a.tr()
	styles := []struct {
		bg    app.BgStyle
		label string
	}{
		{app.BgDarkAcrylic, tr.BgDarkAcrylic},
		{app.BgAmbient, tr.BgAmbient},
		{app.BgDarkroom, tr.BgDarkroom},
	}
	for _, opt := range styles {
		selected := st.BgStyle == opt.bg
		item := menu.RadioItem(selected).
			Height(26).FillWidth().Padding(0, 8).Radius(7).
			AlignItems(myui.Center).Gap(8).
			Cursor(myui.CursorPointer).
			Label(opt.label)
		if item.Highlighted() {
			item.Background(ColorPillHover)
		}
		item.Children(func() {
			myui.Box(c).Size(15, 15).Center().Children(func() {
				if selected {
					myui.Icon(c, IconCheck).Size(13, 13).TextColor(ColorAccentCyan)
				}
			})
			fg := ColorTextPrimary
			if selected {
				fg = ColorAccentBright
			}
			myui.Text(c, opt.label).FontSize(12).TextColor(fg).Grow(1).SingleLine()
		})
		if item.Clicked() {
			st.SetBgStyle(opt.bg)
			c.Toast(fmt.Sprintf(tr.ToastBackdropFmt, opt.label))
		}
	}

	ctxMenuSep(c)
	if ctxMenuCheckItem(c, menu.CheckItem(st.Settings.ShowAlphaGrid), tr.SetAlphaGridTitle, "", st.Settings.ShowAlphaGrid).Clicked() {
		st.Settings.ShowAlphaGrid = !st.Settings.ShowAlphaGrid
		st.Settings.AlphaGridCustomized = true
		st.PersistSettings()
	}
}

func ctxMenuItem(c *myui.Context, row myui.Element, ico *myui.SVG, label, shortcut string, accent, danger bool) myui.Element {
	row.Height(26).FillWidth().Padding(0, 8).Radius(7).
		AlignItems(myui.Center).Gap(8).
		Cursor(myui.CursorPointer).
		Label(label)

	fg := ColorTextPrimary
	icoColor := ColorTextSecondary
	if danger {
		fg = myui.RGB(248, 113, 113)
		icoColor = fg
	} else if accent {
		fg = ColorAccentBright
		icoColor = ColorAccentBright
	}

	if row.Highlighted() {
		if danger {
			row.Background(myui.RGBA(239, 68, 68, 0.22))
		} else {
			row.Background(ColorPillHover)
		}
	}

	row.Children(func() {
		myui.Box(c).Size(15, 15).Center().Children(func() {
			if ico != nil {
				myui.Icon(c, ico).Size(13.5, 13.5).TextColor(icoColor)
			}
		})
		myui.Text(c, label).FontSize(12).TextColor(fg).Grow(1).NoWrap()
		if shortcut != "" {
			myui.Text(c, shortcut).FontSize(10.5).Font("monospace").TextColor(ColorTextMuted).NoWrap().Shrink(0)
		}
	})
	return row
}

func ctxMenuCheckItem(c *myui.Context, row myui.Element, label, shortcut string, checked bool) myui.Element {
	row.Height(26).FillWidth().Padding(0, 8).Radius(7).
		AlignItems(myui.Center).Gap(8).
		Cursor(myui.CursorPointer).
		Label(label)
	if row.Highlighted() {
		row.Background(ColorPillHover)
	}
	fg := ColorTextPrimary
	if checked {
		fg = ColorAccentBright
	}
	row.Children(func() {
		myui.Box(c).Size(15, 15).Center().Children(func() {
			if checked {
				myui.Icon(c, IconCheck).Size(13.5, 13.5).TextColor(ColorAccentCyan)
			}
		})
		myui.Text(c, label).FontSize(12).TextColor(fg).Grow(1).NoWrap()
		if shortcut != "" {
			myui.Text(c, shortcut).FontSize(10.5).Font("monospace").TextColor(ColorTextMuted).NoWrap().Shrink(0)
		}
	})
	return row
}

func ctxMenuSep(c *myui.Context) {
	myui.Box(c).Height(1).FillWidth().Margin(3, 6).Background(ColorHairline)
}
