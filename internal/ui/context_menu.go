package ui

import (
	"fmt"
	"math"
	"path/filepath"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

func toolsSubmenuTitle(lang i18n.Lang) string {
	return i18n.Get(lang).MenuToolsSubmenu
}

func exportOptionsMenuLabel(lang i18n.Lang) string {
	return i18n.Get(lang).MenuExportOptions
}

func animExportCurrentFrameLabel(lang i18n.Lang) string {
	return i18n.Get(lang).MenuExportAnimCurrentFrame
}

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
			a.buildRecentSubmenu(c, menu)
			if ctxMenuItem(c, menu.Item(), IconPlus, tr.MenuNewWindow, a.scLabel(app.ShortcutNewWindow), false, false).Clicked() {
				a.openNewWindow(c)
			}
			if ctxMenuItem(c, menu.Item(), IconPaste, tr.MenuPasteImage, a.scLabel(app.ShortcutPasteImage), false, false).Clicked() {
				a.pasteFromClipboard(c)
			}

			ctxMenuSep(c)

			a.buildBackdropSubmenu(c, menu, tr.MenuBackdrop)
			if ctxMenuCheckItem(c, menu.CheckItem(st.Pinned), tr.MenuPin, a.scLabel(app.ShortcutPin), st.Pinned).Clicked() {
				a.togglePin(c)
			}

			ctxMenuSep(c)

			if ctxMenuItem(c, menu.Item(), IconSettings, tr.MenuSettings, a.scLabel(app.ShortcutSettings), false, false).Clicked() {
				a.setSettingsOpen(true)
			}
			if ctxMenuItem(c, menu.Item(), IconSearch, tr.MenuCommandPalette, a.scLabel(app.ShortcutCommandPalette), false, false).Clicked() {
				a.setPaletteOpen(true)
			}
			langSub := ctxSubmenuRow(c, menu, IconGlobe, tr.MenuSwitchLang)
			menu.Submenu(langSub, func(subPanel myui.Element) {
				subPanel.Width(176).Padding(ctxMenuPanelPad).Gap(1)
				a.styleAcrylicPopover(subPanel, ctxMenuPanelRadius)
				for _, l := range i18n.AllLangs() {
					l := l
					if ctxMenuCheckItem(c, menu.CheckItem(st.Lang == l), l.DisplayName(), "", st.Lang == l).Clicked() {
						st.SetLanguage(l.Code())
					}
				}
			})
			return
		}

		// --- Group 1: Compare, Edit, Transform & View ---
		if st.Mode == app.ModeInspect {
			if ctxMenuItem(c, menu.Item(), IconCompare, tr.MenuDualCompare, a.scLabel(app.ShortcutDualCompare), st.Compare.Active, false).Clicked() {
				st.ToggleCompare()
			}
		}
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
		a.buildToolsSubmenu(c, menu)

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
		if ctxMenuItem(c, menu.Item(), IconSliders, exportOptionsMenuLabel(st.Lang), "", false, false).Clicked() {
			a.openExportOptionsModal()
		}
		if a.isEditingMode() && a.hasUnsavedEdits() && !st.Playlist.IsArchive() {
			if ctxMenuItem(c, menu.Item(), IconCheck, tr.SaveToCurrentBtn, a.scLabel(app.ShortcutSaveOverwrite), true, false).Clicked() {
				a.openSaveChoiceModal(c)
			}
		}

		ctxMenuSep(c)

		// --- Group 3: File & System ---
		curPath := st.Playlist.Current()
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

		// --- Group 4: Safe Delete Zone ---
		if !st.Playlist.IsArchive() {
			ctxMenuSep(c)
			if ctxMenuItem(c, menu.Item(), IconTrash, tr.MenuMoveToTrash, a.scLabel(app.ShortcutTrashFile), false, true).Clicked() {
				a.requestTrashCurrent(c)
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
		sub.Background(ColorMenuHoverBg)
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

type ctxMenuMeasureRow struct {
	label    string
	shortcut string
	weight   int
}

func ctxMenuFitWidth(c *myui.Context, minW float32, rows ...ctxMenuMeasureRow) float32 {
	const (
		panelPad2  = ctxMenuPanelPad * 2 // 4
		rowPad2    = float32(9 * 2)      // 18
		iconW      = float32(15)
		gap        = float32(9)
		baseChrome = panelPad2 + rowPad2 + iconW + gap // 46
	)
	best := minW
	for _, r := range rows {
		if r.label == "" {
			continue
		}
		w := r.weight
		if w <= 0 {
			w = 500
		}
		lblW, _ := c.MeasureText(0, myui.Span{Text: r.label, Size: 12.5, Weight: w})
		need := baseChrome + float32(math.Ceil(float64(lblW)))
		if r.shortcut != "" {
			scW, _ := c.MeasureText(0, myui.Span{Text: r.shortcut, Font: FontMono, Size: 10.5, Features: "tnum"})
			need += gap + float32(math.Ceil(float64(scW)))
		}
		need += 6
		if need > best {
			best = need
		}
	}
	return min(best, 360)
}

func (a *AppUI) buildCopySubmenu(c *myui.Context, menu myui.MenuParts) {
	st := a.State
	tr := a.tr()
	curPath := st.Playlist.Current()

	sub := ctxSubmenuRow(c, menu, IconCopy, tr.MenuCopySub)
	menu.Submenu(sub, func(subPanel myui.Element) {
		rows := []ctxMenuMeasureRow{
			{label: tr.MenuCopyImage, shortcut: a.scLabel(app.ShortcutCopyImage)},
			{label: tr.MenuCopyFile, shortcut: a.scLabel(app.ShortcutCopyFile)},
			{label: tr.MenuCopyPath},
		}
		if a.isEditingMode() {
			rows = append(rows, ctxMenuMeasureRow{label: tr.CopyRecipeBtn, shortcut: a.scLabel(app.ShortcutCopyRecipe)})
			if a.hasCopiedRecipe {
				rows = append(rows, ctxMenuMeasureRow{label: tr.PasteRecipeBtn, shortcut: a.scLabel(app.ShortcutPasteRecipe)})
			}
		}
		subPanel.Width(ctxMenuFitWidth(c, 234, rows...)).Padding(ctxMenuPanelPad).Gap(1)
		a.styleAcrylicPopover(subPanel, ctxMenuPanelRadius)

		if ctxMenuItem(c, menu.Item(), IconCopy, tr.MenuCopyImage, a.scLabel(app.ShortcutCopyImage), false, false).Clicked() {
			a.copyEditedToClipboard(c)
		}
		if ctxMenuItem(c, menu.Item(), IconCopy, tr.MenuCopyFile, a.scLabel(app.ShortcutCopyFile), false, false).Clicked() {
			a.copyCurrentFileToClipboard(c)
		}
		if ctxMenuItem(c, menu.Item(), IconCopy, tr.MenuCopyPath, "", false, false).Clicked() && curPath != "" {
			c.WriteClipboard(archive.ContainerPath(curPath))
			a.notify(c, tr.ToastCopiedPath)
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
	st := a.State
	tr := a.tr()

	sub := ctxSubmenuRow(c, menu, IconSettings, tr.MenuMoreSub)
	menu.Submenu(sub, func(subPanel myui.Element) {
		moreRows := []ctxMenuMeasureRow{
			{label: tr.MenuOpenImage, shortcut: a.scLabel(app.ShortcutOpenImage)},
			{label: tr.MenuNewWindow, shortcut: a.scLabel(app.ShortcutNewWindow)},
			{label: tr.MenuOpenInNewWin, shortcut: a.scLabel(app.ShortcutOpenNewWin)},
			{label: tr.MenuOpenWith},
			{label: tr.MenuPrintImage, shortcut: a.scLabel(app.ShortcutPrint)},
			{label: tr.MenuSetWallpaper},
			{label: tr.MenuRefreshFolder, shortcut: a.scLabel(app.ShortcutRefresh)},
			{label: tr.MenuCommandPalette, shortcut: a.scLabel(app.ShortcutCommandPalette)},
			{label: tr.MenuSettings, shortcut: a.scLabel(app.ShortcutSettings)},
			{label: tr.MenuCloseImage},
			{label: tr.MenuPermDelete, shortcut: a.scLabel(app.ShortcutPermDelete)},
		}
		subPanel.Width(ctxMenuFitWidth(c, 234, moreRows...)).Padding(ctxMenuPanelPad).Gap(1)
		a.styleAcrylicPopover(subPanel, ctxMenuPanelRadius)

		if ctxMenuItem(c, menu.Item(), IconFolder, tr.MenuOpenImage, a.scLabel(app.ShortcutOpenImage), false, false).Clicked() {
			a.openFilePicker()
		}
		if ctxMenuItem(c, menu.Item(), IconPlus, tr.MenuNewWindow, a.scLabel(app.ShortcutNewWindow), false, false).Clicked() {
			a.openNewWindow(c)
		}
		if ctxMenuItem(c, menu.Item(), IconNewWindow, tr.MenuOpenInNewWin, a.scLabel(app.ShortcutOpenNewWin), false, false).Clicked() {
			a.openFilePickerInNewWindow(c)
		}
		a.buildRecentSubmenu(c, menu)
		hasOpenWith := a.canOpenWith() && !st.Playlist.IsArchive()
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
			if hasWallpaper && ctxMenuItem(c, menu.Item(), IconMonitor, tr.MenuSetWallpaper, "", false, false).Clicked() {
				a.openWallpaperModal(c)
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
		ctxMenuSep(c)
		if ctxMenuItem(c, menu.Item(), IconArrowLeft, tr.MenuCloseImage, "", false, false).Clicked() {
			a.guardUnsavedBeforeSwitch(func() { st.CloseImage() })
		}
		if !st.Playlist.IsArchive() {
			if ctxMenuItem(c, menu.Item(), IconTrash, tr.MenuPermDelete, a.scLabel(app.ShortcutPermDelete), false, true).Clicked() {
				a.requestPermDeleteCurrent(c)
			}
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
			{app.SortByDateTaken, tr.SortByDateTaken},
			{app.SortBySize, tr.SortBySize},
			{app.SortByType, tr.SortByType},
			{app.SortByShuffle, tr.SortByShuffle},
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
		}
		if ctxMenuCheckItem(c, menu.CheckItem(st.Settings.LockZoom), tr.MenuLockZoom, a.scLabel(app.ShortcutLockZoom), st.Settings.LockZoom).Clicked() {
			st.Settings.LockZoom = !st.Settings.LockZoom
			st.PersistSettings()
		}
		if ctxMenuCheckItem(c, menu.CheckItem(st.Viewport.Pixelated), tr.MenuPixelZoom, a.scLabel(app.ShortcutPixelZoom), st.Viewport.Pixelated).Clicked() {
			st.Viewport.Pixelated = !st.Viewport.Pixelated
			st.Settings.Pixelated = st.Viewport.Pixelated
			st.PersistSettings()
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
		if st.Playlist.Len() > 1 {
			if ctxMenuItem(c, menu.Item(), nil, tr.MenuSlideshow, a.scLabel(app.ShortcutSlideshow), st.SlideshowActive, false).Clicked() {
				a.toggleSlideshow(c)
			}
		}
		if ctxMenuCheckItem(c, menu.CheckItem(st.Pinned), tr.MenuPin, a.scLabel(app.ShortcutPin), st.Pinned).Clicked() {
			a.togglePin(c)
		}

		ctxMenuSep(c)
		a.buildReadingLayoutSubmenu(c, menu)
		a.buildSortSubmenu(c, menu)
		a.buildBackdropSubmenu(c, menu, tr.MenuBackdrop)
	})
}

func (a *AppUI) buildToolsSubmenu(c *myui.Context, menu myui.MenuParts) {
	st := a.State
	tr := a.tr()
	curPath := a.activeTargetPath()

	sub := ctxSubmenuRow(c, menu, IconWand, toolsSubmenuTitle(st.Lang))
	menu.Submenu(sub, func(subPanel myui.Element) {
		subPanel.Width(240).Padding(ctxMenuPanelPad).Gap(1)
		a.styleAcrylicPopover(subPanel, ctxMenuPanelRadius)

		if st.Mode == app.ModeInspect && !st.Compare.Active {
			if ctxMenuItem(c, menu.Item(), IconEyedropper, tr.MenuPixelInspector, a.scLabel(app.ShortcutPixelInspector), a.pixelInsp.active, false).Clicked() {
				a.togglePixelInspector(c)
			}
		}
		if ctxMenuItem(c, menu.Item(), iconOCRText, tr.MenuOCR, "", false, false).Clicked() {
			a.startOCR(c)
		}
		if ctxMenuItem(c, menu.Item(), iconQRCode, tr.MenuScanQR, "", false, false).Clicked() {
			a.startQRScan(c)
		}
		if cancel := a.w2b().play.cancelExport; cancel != nil {
			ctxMenuSep(c)
			if ctxMenuItem(c, menu.Item(), IconWinClose, tr.CancelFrameExport, "", false, false).Clicked() {
				cancel()
			}
		} else if _, ast, _ := a.activeAsset(); ast != nil && ast.AnimDecoder != nil {
			ctxMenuSep(c)
			if ctxMenuItem(c, menu.Item(), IconSave, animExportCurrentFrameLabel(st.Lang), "", false, false).Clicked() {
				a.exportCurrentAnimFrame()
			}
			if ctxMenuItem(c, menu.Item(), IconDownload, tr.MenuExportAnimFrames, "", false, false).Clicked() {
				a.exportAllAnimFrames()
			}
		}
		if a.canStripMetadataPath(curPath) {
			ctxMenuSep(c)
			if ctxMenuItem(c, menu.Item(), iconPrivacyShield, tr.MenuStripMetadata, "", false, false).Clicked() {
				a.requestStripMetadata(curPath)
			}
		}
	})
}

func (a *AppUI) buildReadingLayoutSubmenu(c *myui.Context, menu myui.MenuParts) {
	st := a.State
	tr := a.tr()

	sub := ctxSubmenuRow(c, menu, IconSideBySide, tr.MenuReadingLayout)
	menu.Submenu(sub, func(subPanel myui.Element) {
		subPanel.Width(226).Padding(ctxMenuPanelPad).Gap(1)
		a.styleAcrylicPopover(subPanel, ctxMenuPanelRadius)

		opts := []struct {
			layout app.ReadingLayout
			label  string
			sc     string
			toast  string
		}{
			{app.ReadingSingle, tr.ReadingSingle, "", tr.ToastSinglePage},
			{app.ReadingDualLTR, tr.ReadingDualLTR, a.scLabel(app.ShortcutToggleDualPage), tr.ToastDualPageLTR},
			{app.ReadingDualRTL, tr.ReadingDualRTL, "", tr.ToastDualPageRTL},
		}
		for _, opt := range opts {
			opt := opt
			sel := st.ReadingLayout == opt.layout
			if ctxMenuCheckItem(c, menu.RadioItem(sel), opt.label, opt.sc, sel).Clicked() {
				st.SetReadingLayout(opt.layout)
			}
		}
	})
}

func (a *AppUI) buildRecentSubmenu(c *myui.Context, menu myui.MenuParts) {
	tr := a.tr()
	items := a.recentSnapshot()

	sub := ctxSubmenuRow(c, menu, IconHistory, tr.MenuOpenRecent)
	menu.Submenu(sub, func(subPanel myui.Element) {
		subPanel.Width(264).Padding(ctxMenuPanelPad).Gap(1)
		a.styleAcrylicPopover(subPanel, ctxMenuPanelRadius)

		if len(items) == 0 {
			myui.Row(c).Height(27).FillWidth().Padding(0, 10).AlignItems(myui.Center).Children(func() {
				myui.Text(c, tr.RecentEmpty).FontSize(12).TextColor(ColorTextMuted).SingleLine()
			})
			return
		}

		for _, it := range items {
			it := it
			ico := IconImageFrame
			if it.IsDir {
				ico = IconFolder
			}
			label := filepath.Base(it.Path)
			if label == "" || label == "." {
				label = it.Path
			}
			progress := ""
			if it.Reading != nil {
				progress = fmt.Sprintf("%d/%d", it.Reading.Page, it.Reading.Total)
			}
			row := ctxMenuItem(c, menu.Item(), ico, label, progress, false, false)
			row.Tooltip(it.Path)
			if row.Clicked() {
				if !a.State.HasImage() {
					a.openTargetsInCurrentWindow([]string{it.Path})
				} else {
					a.requestOpenTargets([]string{it.Path})
				}
			}
		}
		ctxMenuSep(c)
		if ctxMenuItem(c, menu.Item(), IconTrash, tr.RecentClearBtn, "", false, false).Clicked() {
			a.clearRecentHistory(c)
		}
	})
}

func (a *AppUI) buildBackdropSubmenu(c *myui.Context, menu myui.MenuParts, title string) {
	tr := a.tr()
	sub := ctxSubmenuRow(c, menu, IconImageFrame, title)
	menu.Submenu(sub, func(subPanel myui.Element) {
		w := ctxMenuFitWidth(c, 198,
			ctxMenuMeasureRow{label: tr.ThemeSystem},
			ctxMenuMeasureRow{label: tr.ThemeDark},
			ctxMenuMeasureRow{label: tr.ThemeLight},
			ctxMenuMeasureRow{label: tr.SetAlphaGridTitle},
			ctxMenuMeasureRow{label: tr.MenuAlphaGridLight, shortcut: a.scLabel(app.ShortcutAlphaGridMode)},
		)
		subPanel.Width(w).Padding(ctxMenuPanelPad).Gap(1)
		a.styleAcrylicPopover(subPanel, ctxMenuPanelRadius)
		a.buildBackdropRadios(c, menu)
	})
}

func (a *AppUI) buildBackdropRadios(c *myui.Context, menu myui.MenuParts) {
	st := a.State
	tr := a.tr()
	modes := []struct {
		mode  app.ThemeMode
		label string
	}{
		{app.ThemeSystem, tr.ThemeSystem},
		{app.ThemeDark, tr.ThemeDark},
		{app.ThemeLight, tr.ThemeLight},
	}
	for _, opt := range modes {
		selected := st.ThemeMode == opt.mode
		item := menu.RadioItem(selected).
			Height(27).FillWidth().Padding(0, 9).Radius(ctxMenuItemRadius).
			AlignItems(myui.Center).Gap(9).
			Transition(myui.ElementTransition{Duration: 80 * time.Millisecond, Colors: true}).
			Cursor(myui.CursorPointer).
			Label(opt.label)
		if item.Highlighted() {
			item.Background(ColorMenuHoverBg)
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
			st.SetThemeMode(opt.mode)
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
		fg = ColorDangerMenuFg
		icoColor = fg
	} else if accent {
		icoColor = ColorAccentBright
		weight = 500
	}

	if hov {
		if danger {
			row.Background(ColorDangerSoftHover)
			fg = ColorDangerMenuHoverFg
			icoColor = fg
			scColor = ColorDangerMenuHoverFg.Alpha(0.78)
		} else {
			row.Background(ColorMenuHoverBg)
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
		row.Background(ColorMenuHoverBg)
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
		myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
	})
}
