package ui

import (
	"fmt"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"

	myui "github.com/egoist/mygo/ui"
)

const (
	ctxMenuPanelRadius = RadiusContainer // 8: crisp studio menu container
	ctxMenuPanelPad    = float32(2)
	ctxMenuItemRadius  = ctxMenuPanelRadius - ctxMenuPanelPad // 6 (RadiusControl): strict concentricity
)

// buildStageContextMenu attaches a concise, frosted desktop right-click context menu.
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
		panel.Width(240).Padding(ctxMenuPanelPad).Gap(1)
		a.styleAcrylicPopover(panel, ctxMenuPanelRadius)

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
				a.setSettingsOpen(true)
			}
			if ctxMenuItem(c, menu.Item(), IconSearch, tr.MenuCommandPalette, a.scLabel(app.ShortcutCommandPalette), false, false).Clicked() {
				a.setPaletteOpen(true)
			}
			if ctxMenuItem(c, menu.Item(), IconGlobe, tr.MenuSwitchLang, "", false, false).Clicked() {
				st.ToggleLang()
				c.Toast(a.tr().ToastLangSwitched)
			}
			return
		}

		// --- Group 1: Edit, Transform & View ---
		editLbl := tr.MenuQuickEdit
		if a.isEditingMode() {
			editLbl = tr.MenuExitQuickEdit
		}
		if ctxMenuItem(c, menu.Item(), IconEditPen, editLbl, a.scLabel(app.ShortcutQuickEdit), a.isEditingMode(), false).Clicked() {
			a.ToggleQuickEdit()
		}
		if ctxMenuItem(c, menu.Item(), IconAnnotate, tr.AnnotateTool, a.scLabel(app.ShortcutAnnotateTab), st.Mode == app.ModeAnnotate, false).Clicked() {
			if st.Mode == app.ModeAnnotate {
				a.commitPendingText()
				st.ExitAnnotate()
			} else {
				st.EnterAnnotate()
			}
		}
		a.buildTransformSubmenu(c, menu)
		a.buildViewDarkroomSubmenu(c, menu, stageW, stageH, imgW, imgH, insets)

		ctxMenuSep(c)

		// --- Group 2: Copy, Paste & Save ---
		a.buildCopySubmenu(c, menu)
		if ctxMenuItem(c, menu.Item(), IconPaste, tr.MenuPasteImage, a.scLabel(app.ShortcutPasteImage), false, false).Clicked() {
			a.pasteFromClipboard(c)
		}
		saveAsShortcut := ""
		if !a.hasUnsavedEdits() {
			saveAsShortcut = a.scLabel(app.ShortcutSave)
		}
		saveAsLbl := tr.MenuSaveAs
		if st.Playlist.IsArchive() {
			saveAsLbl = tr.MenuExtractSaveAs
		}
		if ctxMenuItem(c, menu.Item(), IconSave, saveAsLbl, saveAsShortcut, false, false).Clicked() {
			a.saveAsCopyAndFinish(c)
		}
		if a.isEditingMode() && a.hasUnsavedEdits() && !st.Playlist.IsArchive() {
			if ctxMenuItem(c, menu.Item(), IconCheck, tr.SaveToCurrentBtn, a.scLabel(app.ShortcutSaveOverwrite), true, false).Clicked() {
				a.openSaveChoiceModal(c)
			}
		}

		ctxMenuSep(c)

		// --- Group 3: Open & System ---
		curPath := st.Playlist.Current()
		if ctxMenuItem(c, menu.Item(), IconFolder, tr.MenuOpenImage, a.scLabel(app.ShortcutOpenImage), false, false).Clicked() {
			a.openFilePicker()
		}
		revealLbl := tr.MenuShowInFolder
		revealTarget := curPath
		if st.Playlist.IsArchive() {
			revealLbl = tr.MenuShowArchiveInFolder
			revealTarget = st.Playlist.ArchivePath()
		}
		if ctxMenuItem(c, menu.Item(), IconFolder, revealLbl, "", false, false).Clicked() {
			if st.Host != nil && revealTarget != "" {
				st.Host.ShowInFolder(revealTarget)
			}
		}
		if curPath != "" && !app.IsTempClipboardPath(curPath) && !st.Playlist.IsArchive() {
			if ctxMenuItem(c, menu.Item(), IconEditPen, tr.MenuRenameFile, a.scLabel(app.ShortcutRenameFile), false, false).Clicked() {
				a.openRenameModal()
			}
		}
		a.buildMoreSystemSubmenu(c, menu)

		ctxMenuSep(c)

		// --- Group 4: Close & Trash ---
		if ctxMenuItem(c, menu.Item(), IconArrowLeft, tr.MenuCloseImage, "", false, false).Clicked() {
			a.guardUnsavedBeforeSwitch(func() { st.CloseImage() })
		}
		if !st.Playlist.IsArchive() {
			if ctxMenuItem(c, menu.Item(), IconTrash, tr.MenuMoveToTrash, a.scLabel(app.ShortcutTrashFile), false, true).Clicked() {
				a.requestTrashCurrent(c)
			}
			if ctxMenuItem(c, menu.Item(), IconTrash, tr.MenuPermDelete, a.scLabel(app.ShortcutPermDelete), false, true).Clicked() {
				a.requestPermDeleteCurrent(c)
			}
		}
	})
}

func ctxSubmenuRow(c *myui.Context, menu myui.MenuParts, ico *myui.SVG, label string) myui.Element {
	sub := menu.SubmenuItem().
		Height(27).FillWidth().Padding(0, 9).Radius(ctxMenuItemRadius).
		AlignItems(myui.Center).Gap(9).
		Transition(myui.ElementTransition{Duration: 80 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Label(label)
	hov := sub.Highlighted()
	icoCol := ColorTextSecondary
	chevCol := ColorTextMuted
	if hov {
		sub.Background(myui.RGBA(255, 255, 255, 0.13))
		icoCol = ColorTextPrimary
		chevCol = ColorTextSecondary
	}
	sub.Children(func() {
		myui.Box(c).Size(15, 15).Center().Shrink(0).Children(func() {
			if ico != nil {
				myui.Icon(c, ico).Size(13.5, 13.5).TextColor(icoCol)
			}
		})
		myui.Text(c, label).FontSize(12.5).TextColor(ColorTextPrimary).Grow(1).SingleLine()
		myui.Icon(c, IconChevronRight).Size(11.5, 11.5).TextColor(chevCol).Shrink(0)
	})
	return sub
}

func (a *AppUI) buildTransformSubmenu(c *myui.Context, menu myui.MenuParts) {
	st := a.State
	tr := a.tr()

	sub := ctxSubmenuRow(c, menu, IconRotate, tr.MenuTransformSub)
	menu.Submenu(sub, func(subPanel myui.Element) {
		subPanel.Width(214).Padding(ctxMenuPanelPad).Gap(1)
		a.styleAcrylicPopover(subPanel, ctxMenuPanelRadius)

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
		ctxMenuSep(c)
		if ctxMenuItem(c, menu.Item(), IconFlipH, tr.FlipH, a.scLabel(app.ShortcutFlipH), st.Viewport.FlipH, false).Clicked() && st.HasImage() {
			if a.isEditingMode() {
				a.commitPendingText()
				a.recordEditSnapshot()
			}
			a.toggleFlipH()
		}
		if ctxMenuItem(c, menu.Item(), IconFlipV, tr.FlipV, a.scLabel(app.ShortcutFlipV), st.Viewport.FlipV, false).Clicked() && st.HasImage() {
			if a.isEditingMode() {
				a.commitPendingText()
				a.recordEditSnapshot()
			}
			a.toggleFlipV()
		}
	})
}

func (a *AppUI) buildCopySubmenu(c *myui.Context, menu myui.MenuParts) {
	st := a.State
	tr := a.tr()
	curPath := st.Playlist.Current()

	sub := ctxSubmenuRow(c, menu, IconCopy, tr.MenuCopySub)
	menu.Submenu(sub, func(subPanel myui.Element) {
		subPanel.Width(234).Padding(ctxMenuPanelPad).Gap(1)
		a.styleAcrylicPopover(subPanel, ctxMenuPanelRadius)

		if ctxMenuItem(c, menu.Item(), IconCopy, tr.MenuCopyImage, a.scLabel(app.ShortcutCopyImage), false, false).Clicked() {
			a.copyEditedToClipboard(c)
		}
		if ctxMenuItem(c, menu.Item(), IconCopy, tr.MenuCopyFile, a.scLabel(app.ShortcutCopyFile), false, false).Clicked() {
			a.copyCurrentFileToClipboard(c)
		}
		if ctxMenuItem(c, menu.Item(), IconCopy, tr.MenuCopyPath, "", false, false).Clicked() && curPath != "" {
			c.WriteClipboard(archive.ContainerPath(curPath))
			c.Toast(tr.ToastCopiedPath)
		}
		if a.isEditingMode() {
			ctxMenuSep(c)
			if ctxMenuItem(c, menu.Item(), IconSliders, tr.CopyRecipeBtn, a.scLabel(app.ShortcutCopyRecipe), false, false).Clicked() {
				a.copyColorRecipe(c)
			}
			if a.hasCopiedRecipe {
				if ctxMenuItem(c, menu.Item(), IconPasteGrade, tr.PasteRecipeBtn, a.scLabel(app.ShortcutPasteRecipe), false, false).Clicked() {
					a.pasteColorRecipe(c)
				}
			}
		}
	})
}

func (a *AppUI) buildMoreSystemSubmenu(c *myui.Context, menu myui.MenuParts) {
	tr := a.tr()

	sub := ctxSubmenuRow(c, menu, IconSettings, tr.MenuMoreSub)
	menu.Submenu(sub, func(subPanel myui.Element) {
		subPanel.Width(234).Padding(ctxMenuPanelPad).Gap(1)
		a.styleAcrylicPopover(subPanel, ctxMenuPanelRadius)

		if ctxMenuItem(c, menu.Item(), IconPlus, tr.MenuNewWindow, a.scLabel(app.ShortcutNewWindow), false, false).Clicked() {
			a.openNewWindow(c)
		}
		if ctxMenuItem(c, menu.Item(), IconNewWindow, tr.MenuOpenInNewWin, a.scLabel(app.ShortcutOpenNewWin), false, false).Clicked() {
			a.openFilePickerInNewWindow(c)
		}
		hasOpenWith := a.canOpenWith() && !a.State.Playlist.IsArchive()
		hasPrint := a.canPrintImage()
		hasWallpaper := a.canSetWallpaper()
		if hasOpenWith || hasPrint || hasWallpaper {
			ctxMenuSep(c)
			if hasOpenWith && ctxMenuItem(c, menu.Item(), IconNewWindow, tr.MenuOpenWith, "", false, false).Clicked() {
				a.openCurrentWithDialog(c)
			}
			if hasPrint && ctxMenuItem(c, menu.Item(), nil, tr.MenuPrintImage, a.scLabel(app.ShortcutPrint), false, false).Clicked() {
				a.printCurrentImage(c)
			}
			if hasWallpaper && ctxMenuItem(c, menu.Item(), nil, tr.MenuSetWallpaper, "", false, false).Clicked() {
				a.setCurrentAsWallpaper(c)
			}
		}
		ctxMenuSep(c)
		if ctxMenuItem(c, menu.Item(), IconReset, tr.MenuRefreshFolder, a.scLabel(app.ShortcutRefresh), false, false).Clicked() {
			a.refreshFolderAndCurrent(c)
		}
		if ctxMenuItem(c, menu.Item(), IconSearch, tr.MenuCommandPalette, a.scLabel(app.ShortcutCommandPalette), false, false).Clicked() {
			a.setPaletteOpen(true)
		}
		if ctxMenuItem(c, menu.Item(), IconSettings, tr.MenuSettings, a.scLabel(app.ShortcutSettings), false, false).Clicked() {
			a.setSettingsOpen(true)
		}
	})
}

func (a *AppUI) buildSortSubmenu(c *myui.Context, menu myui.MenuParts) {
	st := a.State
	tr := a.tr()

	sub := ctxSubmenuRow(c, menu, IconSliders, tr.MenuSortBy)
	menu.Submenu(sub, func(subPanel myui.Element) {
		subPanel.Width(202).Padding(ctxMenuPanelPad).Gap(1)
		a.styleAcrylicPopover(subPanel, ctxMenuPanelRadius)

		modes := []struct {
			mode  app.SortMode
			label string
		}{
			{app.SortByName, tr.SortByName},
			{app.SortByModTime, tr.SortByModTime},
			{app.SortBySize, tr.SortBySize},
			{app.SortByType, tr.SortByType},
		}
		for _, opt := range modes {
			opt := opt
			sel := st.Settings.SortMode == opt.mode
			if ctxMenuCheckItem(c, menu.RadioItem(sel), opt.label, "", sel).Clicked() {
				st.SetSort(opt.mode, st.Settings.SortDesc)
			}
		}
		ctxMenuSep(c)
		if ctxMenuCheckItem(c, menu.RadioItem(!st.Settings.SortDesc), tr.SortAsc, "", !st.Settings.SortDesc).Clicked() {
			st.SetSort(st.Settings.SortMode, false)
		}
		if ctxMenuCheckItem(c, menu.RadioItem(st.Settings.SortDesc), tr.SortDesc, "", st.Settings.SortDesc).Clicked() {
			st.SetSort(st.Settings.SortMode, true)
		}
	})
}

func (a *AppUI) buildViewDarkroomSubmenu(
	c *myui.Context,
	menu myui.MenuParts,
	stageW, stageH, imgW, imgH float32,
	insets app.SafeInsets,
) {
	st := a.State
	tr := a.tr()

	sub := ctxSubmenuRow(c, menu, IconEye, tr.MenuViewDarkroom)
	menu.Submenu(sub, func(subPanel myui.Element) {
		subPanel.Width(234).Padding(ctxMenuPanelPad).Gap(1)
		a.styleAcrylicPopover(subPanel, ctxMenuPanelRadius)

		isFit := st.Viewport.IsAtFit(stageW, stageH, imgW, imgH, insets)
		if ctxMenuItem(c, menu.Item(), nil, tr.MenuFit, a.scLabel(app.ShortcutFitStage), isFit, false).Clicked() {
			st.Viewport.Fit()
		}
		isActual := !isFit && st.Viewport.Percent(stageW, stageH, imgW, imgH, insets) == 100
		if ctxMenuItem(c, menu.Item(), nil, tr.MenuActual, a.scLabel(app.ShortcutActualSize), isActual, false).Clicked() && imgW > 0 {
			st.Viewport.SetActualSize(-1, -1, stageW, stageH, imgW, imgH, insets)
		}
		if ctxMenuItem(c, menu.Item(), nil, tr.MenuFitWidth, a.scLabel(app.ShortcutFitWidth), st.Viewport.FitWidthMode, false).Clicked() && imgW > 0 {
			st.Viewport.FitWidth(stageW, stageH, imgW, imgH, insets)
			c.Toast(tr.ToastFitWidthOn)
		}
		if ctxMenuCheckItem(c, menu.CheckItem(st.Settings.LockZoom), tr.MenuLockZoom, a.scLabel(app.ShortcutLockZoom), st.Settings.LockZoom).Clicked() {
			st.Settings.LockZoom = !st.Settings.LockZoom
			st.PersistSettings()
			if st.Settings.LockZoom {
				c.Toast(tr.ToastLockZoomOn)
			} else {
				c.Toast(tr.ToastLockZoomOff)
			}
		}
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

		ctxMenuSep(c)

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
		if ctxMenuCheckItem(c, menu.CheckItem(st.SidebarOpen), tr.MenuInspector, a.scLabel(app.ShortcutInspector), st.SidebarOpen).Clicked() {
			st.ToggleSidebar()
		}
		if ctxMenuCheckItem(c, menu.CheckItem(st.Settings.ShowFilmstrip), tr.MenuFilmstrip, a.scLabel(app.ShortcutFilmstrip), st.Settings.ShowFilmstrip).Clicked() {
			st.Settings.ShowFilmstrip = !st.Settings.ShowFilmstrip
			st.Settings.FilmstripCustomized = true
			st.PersistSettings()
		}
		if ctxMenuItem(c, menu.Item(), IconGrid, tr.MenuGallery, a.scLabel(app.ShortcutGallery), st.GalleryOpen, false).Clicked() {
			a.ToggleGallery()
		}
		if st.Playlist.Len() > 1 {
			if ctxMenuItem(c, menu.Item(), nil, tr.MenuSlideshow, a.scLabel(app.ShortcutSlideshow), st.SlideshowActive, false).Clicked() {
				a.toggleSlideshow(c)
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
		a.buildSortSubmenu(c, menu)
		a.buildBackdropSubmenu(c, menu, tr.MenuBackdrop)
	})
}

func (a *AppUI) buildBackdropSubmenu(c *myui.Context, menu myui.MenuParts, title string) {
	sub := ctxSubmenuRow(c, menu, IconImageFrame, title)
	menu.Submenu(sub, func(subPanel myui.Element) {
		subPanel.Width(198).Padding(ctxMenuPanelPad).Gap(1)
		a.styleAcrylicPopover(subPanel, ctxMenuPanelRadius)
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
		{app.BgMica, tr.BgMica},
		{app.BgAmbient, tr.BgAmbient},
		{app.BgDarkroom, tr.BgDarkroom},
	}
	for _, opt := range styles {
		selected := st.BgStyle == opt.bg
		item := menu.RadioItem(selected).
			Height(27).FillWidth().Padding(0, 9).Radius(ctxMenuItemRadius).
			AlignItems(myui.Center).Gap(9).
			Transition(myui.ElementTransition{Duration: 80 * time.Millisecond, Colors: true}).
			Cursor(myui.CursorPointer).
			Label(opt.label)
		if item.Highlighted() {
			item.Background(myui.RGBA(255, 255, 255, 0.13))
		}
		item.Children(func() {
			myui.Box(c).Size(15, 15).Center().Shrink(0).Children(func() {
				if selected {
					myui.Icon(c, IconCheck).Size(13, 13).TextColor(ColorTextPrimary)
				}
			})
			weight := 400
			if selected {
				weight = 500
			}
			myui.Text(c, opt.label).FontSize(12.5).FontWeight(weight).TextColor(ColorTextPrimary).Grow(1).SingleLine()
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
	if ctxMenuCheckItem(c, menu.CheckItem(st.Settings.AlphaGridLight), tr.MenuAlphaGridLight, a.scLabel(app.ShortcutAlphaGridMode), st.Settings.AlphaGridLight).Clicked() {
		st.Settings.ShowAlphaGrid = true
		st.Settings.AlphaGridCustomized = true
		st.Settings.AlphaGridLight = !st.Settings.AlphaGridLight
		st.PersistSettings()
		if st.Settings.AlphaGridLight {
			c.Toast(tr.ToastAlphaLightOn)
		} else {
			c.Toast(tr.ToastAlphaLightOff)
		}
	}
}

func ctxMenuItem(c *myui.Context, row myui.Element, ico *myui.SVG, label, shortcut string, accent, danger bool) myui.Element {
	row.Height(27).FillWidth().Padding(0, 9).Radius(ctxMenuItemRadius).
		AlignItems(myui.Center).Gap(9).
		Transition(myui.ElementTransition{Duration: 80 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Label(label)

	hov := row.Highlighted()
	fg := ColorTextPrimary
	icoColor := ColorTextSecondary
	scColor := ColorTextMuted
	weight := 400
	if danger {
		fg = myui.RGB(255, 105, 97)
		icoColor = fg
	} else if accent {
		icoColor = ColorAccentBright
		weight = 500
	}

	if hov {
		if danger {
			row.Background(myui.RGBA(255, 69, 58, 0.22))
			fg = myui.Hex("#FFD6D4")
			icoColor = fg
			scColor = myui.RGBA(255, 214, 212, 0.78)
		} else {
			row.Background(myui.RGBA(255, 255, 255, 0.13))
			if !accent {
				icoColor = ColorTextPrimary
			}
			scColor = ColorTextSecondary
		}
	}

	row.Children(func() {
		myui.Box(c).Size(15, 15).Center().Shrink(0).Children(func() {
			if ico != nil {
				myui.Icon(c, ico).Size(13.5, 13.5).TextColor(icoColor)
			}
		})
		myui.Text(c, label).FontSize(12.5).FontWeight(weight).TextColor(fg).Grow(1).SingleLine()
		if shortcut != "" {
			myui.Text(c, shortcut).FontSize(10.5).Font(FontMono).FontFeatures("tnum").TextColor(scColor).NoWrap().Shrink(0)
		}
	})
	return row
}

func ctxMenuCheckItem(c *myui.Context, row myui.Element, label, shortcut string, checked bool) myui.Element {
	row.Height(27).FillWidth().Padding(0, 9).Radius(ctxMenuItemRadius).
		AlignItems(myui.Center).Gap(9).
		Transition(myui.ElementTransition{Duration: 80 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Label(label)
	hov := row.Highlighted()
	scColor := ColorTextMuted
	if hov {
		row.Background(myui.RGBA(255, 255, 255, 0.13))
		scColor = ColorTextSecondary
	}
	weight := 400
	if checked {
		weight = 500
	}
	row.Children(func() {
		myui.Box(c).Size(15, 15).Center().Shrink(0).Children(func() {
			if checked {
				myui.Icon(c, IconCheck).Size(13, 13).TextColor(ColorTextPrimary)
			}
		})
		myui.Text(c, label).FontSize(12.5).FontWeight(weight).TextColor(ColorTextPrimary).Grow(1).SingleLine()
		if shortcut != "" {
			myui.Text(c, shortcut).FontSize(10.5).Font(FontMono).FontFeatures("tnum").TextColor(scColor).NoWrap().Shrink(0)
		}
	})
	return row
}

func ctxMenuSep(c *myui.Context) {
	myui.Box(c).FillWidth().Padding(4, 9).Shrink(0).Children(func() {
		myui.Box(c).FillWidth().Height(1).Background(myui.RGBA(255, 255, 255, 0.08))
	})
}
