package ui

import (
	"fmt"
	"path/filepath"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

var (
	topBarControlFg       = myui.RGBA(244, 244, 246, 0.86)
	topBarControlDisabled = myui.RGBA(244, 244, 246, 0.28)
)

// buildUnifiedTopBar renders the single full-width 44px docked desktop title/toolbar spanning 0..winW.
// Every workspace (Welcome, Inspect, QuickEdit/Crop/Annotate, Gallery Light Table, Settings Studio)
// shares this exact horizontal architectural horizon and 1px bottom seam — zero floating corner pills,
// zero peeking modal overlap, zero material jumping.
func (a *AppUI) buildUnifiedTopBar(c *myui.Context, winW, stageW, imgW, imgH float32, insets app.SafeInsets) bool {
	st := a.State
	tr := a.tr()

	if st.PureCanvas {
		return false
	}

	editing := a.isEditingMode()
	persistent := st.SettingsOpen || st.GalleryOpen || !st.HasImage() || editing || st.SidebarOpen
	alpha := float32(1.0)
	if !persistent {
		alpha = a.inspectChromeAlpha()
	}

	leftInset := a.topBarLeftInset(c)
	rightInset := a.topBarRightInset(c)

	bar := myui.Row(c.Key("unified-top-bar")).
		Absolute().Top(0).Left(0).Right(0).
		Height(topBarHeight).
		Padding(0, rightInset, 0, leftInset).
		Gap(8).
		AlignItems(myui.Center)
	a.styleDockedChromeBar(bar, false, true)

	if alpha < 0.999 {
		bar.Opacity(alpha)
	}
	if alpha < 0.05 {
		bar.IgnoreInput(true)
	}
	barHovered := bar.Hovered()

	bar.Children(func() {
		switch {
		case st.SettingsOpen:
			a.buildTopBarSettingsContents(c, tr)
		case st.GalleryOpen:
			a.buildTopBarGalleryContents(c, winW, tr)
		case !st.HasImage():
			a.buildTopBarWelcomeContents(c, tr)
		case editing:
			a.buildTopBarEditContents(c, winW, stageW, imgW, imgH, insets, tr)
		default:
			a.buildTopBarInspectContents(c, winW, tr)
		}

		// Unified trailing platform window controls (omitted on macOS where traffic lights live on left)
		if a.showsCustomWindowControls(c) {
			pillDivider(c, 4)
			a.buildInlineWindowControls(c)
		}
	})

	return barHovered
}

func (a *AppUI) buildTopBarSettingsContents(c *myui.Context, tr *i18n.Strings) {
	st := a.State
	backBtn := topTextActionBtn(c, "settings-back-btn", IconArrowLeft, tr.BackToInspect, false, tr.WinClose+" (Esc)")
	if backBtn.Clicked() {
		a.recordingShortcut = ""
		st.SettingsOpen = false
	}
	pillDivider(c, 2)
	myui.Text(c, tr.SettingsTitle).FontSize(13).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
	myui.Box(c.Key("top-drag-spacer-settings")).Grow(1).FillHeight().DragWindow()
}

func (a *AppUI) buildTopBarWelcomeContents(c *myui.Context, tr *i18n.Strings) {
	st := a.State
	brand := myui.Row(c.Key("brand-pill")).
		Height(topBarBtnSize).Padding(0, 8).Gap(7).
		AlignItems(myui.Center).Radius(topBarBtnRadius).
		Cursor(myui.CursorPointer).
		Tooltip(tr.OpenImageAction).
		Label("aicsiy")
	if brand.Hovered() {
		brand.Background(ColorChromeHoverBg)
	}
	brand.Children(func() {
		if ico := getBrandIconBitmap(); ico != nil {
			myui.Image(c, ico).Size(17, 17).Radius(4).Shrink(0)
		}
		myui.Text(c, "aicsiy").FontSize(13).Bold().TextColor(ColorTextPrimary).NoWrap().Shrink(0)
	})
	if brand.Clicked() {
		a.openFilePicker()
	}

	myui.Box(c.Key("top-drag-spacer-welcome")).Grow(1).FillHeight().DragWindow()

	if topIconBtn(c, "btn-newwin-welcome", IconNewWindow, topBarBtnSize, false, a.tipSC(tr.NewWindowTip, app.ShortcutNewWindow)).Clicked() {
		a.openNewWindow(c)
	}
	if topIconBtn(c, "btn-settings-welcome", IconSettings, topBarBtnSize, st.SettingsOpen, a.tipSC(tr.SettingsTip, app.ShortcutSettings)).Clicked() {
		a.setSettingsOpen(!st.SettingsOpen)
	}
}

func (a *AppUI) buildTopBarInspectContents(c *myui.Context, winW float32, tr *i18n.Strings) {
	st := a.State
	curPath := st.Playlist.Current()
	fileName := filepath.Base(curPath)
	modified := a.hasUnsavedEdits()
	_, curAsset, _ := st.CurrentAsset()
	showGallery := st.Playlist.Len() > 1
	compactEditBtn := winW < 620

	// Left cluster: [⊞ Gallery] + [icon filename 1/28 · HDR]
	if showGallery {
		if topIconBtn(c, "toggle-gallery", IconGrid, topBarBtnSize, st.GalleryOpen, a.tipSC(tr.MenuGallery, app.ShortcutGallery)).Clicked() {
			a.openGallery()
		}
		pillDivider(c, 1)
	}

	titleTip := fmt.Sprintf("%s (%d / %d)\n%s\n%s", curPath, st.Playlist.Index()+1, st.Playlist.Len(), a.tipSC(tr.TitleClickTip, app.ShortcutCommandPalette), tr.DragOutTip)
	maxTitleW := clamp32F(winW*0.36, 120, 380)
	titleTrigger := myui.Row(c.Key("title-trigger")).
		Height(topBarBtnSize).MaxWidth(maxTitleW).Padding(0, 8).Gap(6).
		AlignItems(myui.Center).Radius(topBarBtnRadius).
		Cursor(myui.CursorPointer).
		Tooltip(titleTip).Label(curPath)
	if titleTrigger.Hovered() {
		titleTrigger.Background(ColorChromeHoverBg)
	}
	a.attachFileDragOut(titleTrigger, curPath, curAsset)
	titleTrigger.Children(func() {
		if winW >= 720 {
			if ico := getBrandIconBitmap(); ico != nil {
				myui.Image(c, ico).Size(15, 15).Radius(3.5).Shrink(0)
			}
		}
		myui.Text(c, fileName).
			FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).
			SingleLine().TruncateMiddle().Shrink(1).MinWidth(0)
		if st.Playlist.Len() > 1 {
			myui.Text(c, fmt.Sprintf("%d/%d", st.Playlist.Index()+1, st.Playlist.Len())).
				FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextMuted).NoWrap().Shrink(0)
		}
		if modified {
			myui.Box(c).Size(5.5, 5.5).Radius(2.75).Background(ColorAccentCyan).Shrink(0)
		}
		if curAsset != nil && curAsset.IsHDR() {
			myui.Box(c).Padding(1, 5).Radius(4).Background(ColorAccentSoft).Shrink(0).Children(func() {
				myui.Text(c, "HDR").FontSize(9.5).FontWeight(700).Font(FontMono).TextColor(ColorAccentBright).NoWrap()
			})
		}
	})
	if titleTrigger.Clicked() {
		a.setPaletteOpen(true)
	}

	// Center draggable title bar region
	myui.Box(c.Key("top-drag-spacer-inspect")).Grow(1).FillHeight().DragWindow()

	// Right action controls: [✎ Edit] [ⓘ Inspector] [⚙ Settings]
	editTip := a.tipSC(tr.EditTip, app.ShortcutQuickEdit)
	if compactEditBtn {
		if topAccentIconBtn(c, "btn-edit", IconEditPen, topBarBtnSize, tr.Edit, editTip).Clicked() {
			st.ToggleQuickEdit()
		}
	} else {
		if pillIconTextBtn(c, "btn-edit", IconEditPen, 10, tr.Edit, true, editTip).Clicked() {
			st.ToggleQuickEdit()
		}
	}
	if topIconBtn(c, "toggle-info", IconInfo, topBarBtnSize, st.SidebarOpen, a.tipSC(tr.InspectorTip, app.ShortcutInspector)).Clicked() {
		st.ToggleSidebar()
	}
	if topIconBtn(c, "btn-settings", IconSettings, topBarBtnSize, st.SettingsOpen, a.tipSC(tr.SettingsTip, app.ShortcutSettings)).Clicked() {
		a.setSettingsOpen(!st.SettingsOpen)
	}
}

func (a *AppUI) buildTopBarEditContents(c *myui.Context, winW, stageW, imgW, imgH float32, insets app.SafeInsets, tr *i18n.Strings) {
	st := a.State
	curPath := st.Playlist.Current()
	fileName := filepath.Base(curPath)
	modified := a.hasUnsavedEdits()
	_, curAsset, _ := st.CurrentAsset()
	compactBack := winW < 640
	compactEdit := winW < 760
	iconSize := topBarBtnSize
	if compactEdit {
		iconSize = 26
	}

	// Left: [← Done] + [filename 9/28 •]
	backBtn := myui.Row(c.Key("top-back-btn")).
		Height(topBarBtnSize).Padding(0, 10).Gap(5).
		AlignItems(myui.Center).Radius(topBarBtnRadius).
		Cursor(myui.CursorPointer).
		Tooltip(tr.BackToInspect + " (Esc)").
		Label(tr.BackToInspect)
	if compactBack {
		backBtn.Width(topBarBtnSize).Padding(0).Gap(0).Justify(myui.Center)
	}
	backHov := backBtn.Hovered()
	if backHov {
		backBtn.Background(ColorChromeHoverBg)
	} else {
		backBtn.Background(ColorControlFillBg)
	}
	backBtn.Children(func() {
		myui.Icon(c, IconArrowLeft).Size(13, 13).TextColor(ColorTextPrimary).Shrink(0)
		if !compactBack {
			myui.Text(c, tr.BackToInspect).FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
		}
	})
	if backBtn.Clicked() {
		a.requestFinishEditing()
	}

	titleTip := fmt.Sprintf("%s (%d / %d)\n%s\n%s", curPath, st.Playlist.Index()+1, st.Playlist.Len(), a.tipSC(tr.TitleClickTip, app.ShortcutCommandPalette), tr.DragOutTip)
	maxTitleW := clamp32F(winW*0.24, 96, 260)
	titleTrigger := myui.Row(c.Key("title-trigger")).
		Height(topBarBtnSize).MaxWidth(maxTitleW).Padding(0, 7).Gap(5).
		AlignItems(myui.Center).Radius(topBarBtnRadius).
		Cursor(myui.CursorPointer).
		Tooltip(titleTip).Label(curPath)
	if titleTrigger.Hovered() {
		titleTrigger.Background(ColorChromeHoverBg)
	}
	a.attachFileDragOut(titleTrigger, curPath, curAsset)
	titleTrigger.Children(func() {
		myui.Text(c, fileName).
			FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).
			SingleLine().TruncateMiddle().Shrink(1).MinWidth(0)
		if st.Playlist.Len() > 1 && winW >= 720 {
			myui.Text(c, fmt.Sprintf("%d/%d", st.Playlist.Index()+1, st.Playlist.Len())).
				FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextMuted).NoWrap().Shrink(0)
		}
		if modified {
			myui.Box(c).Size(5.5, 5.5).Radius(2.75).Background(ColorAccentCyan).Shrink(0)
		}
	})
	if titleTrigger.Clicked() {
		a.setPaletteOpen(true)
	}

	// Center: inline active tool prompt (Ruler / WB Eyedropper) OR clean drag spacer
	hasToolHint := false
	if st.Mode == app.ModeQuickEdit && !a.CompareHoldActive && winW >= 860 {
		if st.CropActive && a.cropUI.rulerActive && !a.cropUI.rulerDragging {
			hasToolHint = true
			myui.Box(c).Grow(1).FillHeight().DragWindow()
			a.buildInlineTopToolHint(c, "ruler-stage-hint-pill", IconRuler, tr.RulerStageHint, func() {
				a.cropUI.rulerActive = false
				a.cropUI.rulerDragging = false
			})
			myui.Box(c).Grow(1).FillHeight().DragWindow()
		} else if !st.CropActive && a.adjustUI.wbPickerActive {
			hasToolHint = true
			myui.Box(c).Grow(1).FillHeight().DragWindow()
			a.buildInlineTopToolHint(c, "wb-stage-hint-pill", IconEyedropper, tr.WBEyedropperHint, func() {
				a.adjustUI.wbPickerActive = false
				a.adjustUI.wbHoverValid = false
			})
			myui.Box(c).Grow(1).FillHeight().DragWindow()
		}
	}
	if !hasToolHint {
		myui.Box(c.Key("top-drag-spacer-edit")).Grow(1).FillHeight().DragWindow()
	}

	// Right Edit toolbar controls: [Zoom | Undo Redo Hist | Hold Original | Settings]
	const anchorID = "quickedit"
	canUndo := a.canUndo()
	canRedo := a.canRedo()

	myui.Row(c).Width(56).Shrink(0).Justify(myui.Center).Children(func() {
		a.buildZoomCluster(c, anchorID, stageW, st.StageH, imgW, imgH, insets, true)
	})
	pillDivider(c, 2)
	if topActionIconBtn(c, anchorID+"-top-undo", IconUndo, iconSize, tr.Undo, !canUndo, a.tipSC(tr.Undo+" ("+cmdKeySymbol()+"Z)", app.ShortcutUndo)).Clicked() && canUndo {
		a.performUndo(c)
	}
	if topActionIconBtn(c, anchorID+"-top-redo", IconRedo, iconSize, tr.Redo, !canRedo, a.tipSC(tr.Redo+" ("+cmdKeySymbol()+"Y)", app.ShortcutRedo)).Clicked() && canRedo {
		a.performRedo(c)
	}
	myui.Row(c).Width(42).Shrink(0).Justify(myui.Center).Children(func() {
		a.buildHistoryPopoverButton(c)
	})
	pillDivider(c, 2)

	holding := a.isHoldOriginalKeyDown(c)
	origBtn := myui.Box(c.Key("orig-pill")).
		Size(iconSize, iconSize).Center().Radius(topBarBtnRadius).
		Cursor(myui.CursorPointer).
		Tooltip(a.holdOriginalTip()).
		Label(tr.HoldOriginal)
	prevPressed := a.origPillPressed
	a.origPillPressed = origBtn.Pressed()
	activeHold := holding || a.origPillPressed
	a.CompareHoldActive = activeHold
	if a.origPillPressed != prevPressed {
		c.After(0)
	}
	hovered := origBtn.Hovered()
	if activeHold {
		origBtn.Background(ColorAccentSoft).Border(1, ColorAccentBorder)
	} else if hovered {
		origBtn.Background(ColorChromeHoverBg)
	}
	icoCol := topBarControlFg
	if activeHold {
		icoCol = ColorAccentBright
	} else if hovered {
		icoCol = ColorTextPrimary
	}
	origBtn.Children(func() {
		myui.Icon(c, IconEye).Size(14, 14).TextColor(icoCol)
	})
	if topIconBtn(c, "btn-"+anchorID+"-settings", IconSettings, iconSize, st.SettingsOpen, a.tipSC(tr.SettingsTip, app.ShortcutSettings)).Clicked() {
		a.setSettingsOpen(!st.SettingsOpen)
	}
}

func (a *AppUI) buildInlineTopToolHint(c *myui.Context, key string, ico *myui.SVG, text string, onCancel func()) {
	chip := myui.Row(c.Key(key)).
		Height(26).Padding(0, 6, 0, 10).Gap(6).
		AlignItems(myui.Center).Radius(RadiusControl).
		Background(ColorAccentSoft).Border(1, ColorAccentBorder)
	chip.Children(func() {
		myui.Icon(c, ico).Size(12.5, 12.5).TextColor(ColorAccentBright).Shrink(0)
		myui.Text(c, text).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
		closeBtn := myui.Box(c.Key(key+"-close")).
			Height(18).Padding(0, 5).Radius(4).Center().
			Cursor(myui.CursorPointer).Tooltip("Esc").Label("Esc")
		if closeBtn.Hovered() {
			closeBtn.Background(ColorPillHover)
		} else {
			closeBtn.Background(ColorKeyCapBg)
		}
		closeBtn.Children(func() {
			myui.Text(c, "Esc").FontSize(9.5).Font(FontMono).FontWeight(600).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
		})
		if closeBtn.Clicked() && onCancel != nil {
			onCancel()
		}
	})
}

func topTextActionBtn(c *myui.Context, key string, ico *myui.SVG, label string, active bool, tip string) myui.Element {
	btn := myui.Row(c.Key(key)).
		Height(topBarBtnSize).Padding(0, 10).Gap(5).
		AlignItems(myui.Center).Radius(topBarBtnRadius).
		Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Tooltip(tip).Label(label)
	hov := btn.Hovered()
	if active {
		btn.Background(ColorAccentSoft).Border(1, ColorAccentBorder)
	} else if hov {
		btn.Background(ColorChromeHoverBg)
	} else {
		btn.Background(ColorControlFillBg)
	}
	btn.Children(func() {
		if ico != nil {
			myui.Icon(c, ico).Size(13, 13).TextColor(ColorTextPrimary).Shrink(0)
		}
		myui.Text(c, label).FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
	})
	return btn
}

func topAccentIconBtn(c *myui.Context, key string, ico *myui.SVG, size float32, label, tip string) myui.Element {
	btn := myui.Box(c.Key(key)).
		Size(size, size).Center().
		Cursor(myui.CursorPointer).
		Tooltip(tip).
		Label(label)
	hovered := btn.Hovered()
	btn.Radius(topBarBtnRadius).Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true})
	if hovered {
		btn.Background(ColorAccentHover).Border(1, ColorAccentBorderStrong)
	} else {
		btn.Background(ColorAccentSoft).Border(1, ColorAccentBorder)
	}
	fg := ColorAccentBright
	if hovered {
		fg = ColorTextPrimary
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(13.5, 13.5).TextColor(fg)
	})
	return btn
}

func topIconBtn(c *myui.Context, key string, ico *myui.SVG, size float32, active bool, tip string) myui.Element {
	return topIconBtnWithLabel(c, key, ico, size, active, tip, tip)
}

func topIconBtnWithLabel(c *myui.Context, key string, ico *myui.SVG, size float32, active bool, label, tip string) myui.Element {
	btn := myui.Box(c.Key(key)).
		Size(size, size).Center().
		Cursor(myui.CursorPointer).
		Tooltip(tip).
		Label(label)
	hovered := btn.Hovered()
	btn.Radius(topBarBtnRadius).Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true})
	if active {
		btn.Background(ColorAccentSoft).Border(1, ColorAccentBorder)
	} else if hovered {
		btn.Background(ColorChromeHoverBg)
	}
	fg := topBarControlFg
	if active {
		fg = ColorAccentBright
	} else if hovered {
		fg = ColorTextPrimary
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(13.5, 13.5).TextColor(fg)
	})
	return btn
}

func topActionIconBtn(c *myui.Context, key string, ico *myui.SVG, size float32, label string, disabled bool, tip string) myui.Element {
	btn := myui.Box(c.Key(key)).
		Size(size, size).Center().
		Tooltip(tip).
		Label(label)
	fg := topBarControlFg
	if disabled {
		btn.Radius(topBarBtnRadius)
		fg = topBarControlDisabled
	} else {
		btn.Cursor(myui.CursorPointer)
		hov := btn.Hovered()
		btn.Radius(topBarBtnRadius).Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true})
		if hov {
			btn.Background(ColorChromeHoverBg)
			fg = ColorTextPrimary
		}
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(13.5, 13.5).TextColor(fg)
	})
	return btn
}

func pillIconTextBtn(c *myui.Context, key string, ico *myui.SVG, padX float32, label string, accent bool, tip string) myui.Element {
	btn := myui.Row(c.Key(key)).
		Height(topBarBtnSize).Padding(0, padX).Gap(5).
		AlignItems(myui.Center).
		Cursor(myui.CursorPointer).
		Tooltip(tip).
		Label(label)
	hovered := btn.Hovered()
	btn.Radius(topBarBtnRadius).Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true})
	fg := topBarControlFg
	icoCol := topBarControlFg
	if accent {
		if hovered {
			btn.Background(ColorAccentHover).Border(1, ColorAccentBorderStrong)
			fg = myui.Hex("#FFFFFF")
			icoCol = myui.Hex("#FFFFFF")
		} else {
			btn.Background(ColorAccentSoft).Border(1, ColorAccentBorder)
			fg = ColorTextPrimary
			icoCol = ColorAccentBright
		}
	} else if hovered {
		btn.Background(ColorChromeHoverBg)
		fg = ColorTextPrimary
		icoCol = ColorTextPrimary
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(13, 13).TextColor(icoCol).Shrink(0)
		myui.Text(c, label).FontSize(12).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
	})
	return btn
}
