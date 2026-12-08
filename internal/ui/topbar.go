package ui

import (
	"fmt"
	"path/filepath"
	"time"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

var (
	topBarControlFg       = myui.RGBA(245, 245, 247, 0.86)
	topBarControlDisabled = myui.RGBA(245, 245, 247, 0.28)
)

var topBarEnterTransition = myui.ElementTransition{
	Duration: 140 * time.Millisecond,
	Enter:    &myui.Motion{Y: -6},
}

// buildTopBar renders the calm Apple HIG Navigation-Layer Liquid Glass top capsules
// harmonized in height, concentric radius, and margin with win-ctrl-pill and the floating sidebar:
// - Welcome:   [Brand Pill] ......................................... [New Win | ⚙] [ - | □ | × ]
// - Inspect:   [←] [Filename 1/N · Edited] ............................. [Edit | ⚙] [ - | □ | × ]
// - QuickEdit: [← Done] [Filename 1/N · Edited] ........ [Zoom | Undo | Redo | Hist | Eye | ⚙] [ - | □ | × ]
func (a *AppUI) buildTopBar(c *myui.Context, stageW, imgW, imgH float32, insets app.SafeInsets) bool {
	st := a.State
	tr := a.tr()

	if st.PureCanvas {
		// Never mount DragWindow over the image in Pure Canvas ("All I Can See Is You"); hover reveal uses stage pointer checks.
		return false
	}

	roaming := st.HasImage() && st.Viewport.IsRoaming(stageW, st.StageH, imgW, imgH, insets)
	interactiveTopCanvas := roaming ||
		st.Viewport.FitWidthMode ||
		st.Mode == app.ModeAnnotate ||
		(st.Mode == app.ModeQuickEdit && (st.CropActive || a.adjustUI.wbPickerActive || a.cropUI.rulerActive))

	// Only mount the invisible top drag strip when the top strip is genuinely safe darkroom margin
	// (never stealing clicks/drags from zoomed imagery, Pure Canvas, Annotate, Crop, or Eyedropper).
	topHovered := false
	if !interactiveTopCanvas {
		dragStrip := myui.Box(c.Key("top-drag-strip")).
			Absolute().Top(0).Left(0).Right(0).Height(topStripHeight).
			DragWindow()
		topHovered = dragStrip.Hovered()
	}

	// Reserve clean clearance for [ - | □ | × ] when drawer is closed, gliding smoothly down to
	// topBarStageGap in lockstep with the animated drawer width so capsules never overlap.
	winW, _ := c.Size()
	actualDrawerW := max(winW-stageW, 0)
	rightOffset := max(topControlsReserve-actualDrawerW, topBarStageGap)

	// 1. Welcome Screen Top Bar: [Brand Icon + Name Pill] .................... [New Win | ⚙] [ - | □ | × ]
	if !st.HasImage() {
		brandPill := myui.Row(c.Key("brand-pill")).
			Absolute().Top(topBarTop).Left(topBarEdgeInset).
			Height(topBarHeight).Padding(0, 12).Gap(7).
			AlignItems(myui.Center).
			Transition(topBarEnterTransition).
			Cursor(myui.CursorPointer).
			Tooltip(tr.OpenImageAction).
			Label("aicsiy")
		brandHov := brandPill.Hovered()
		if brandHov {
			topHovered = true
		}
		a.styleStagePill(brandPill, topBarRadius, false, brandHov, false)
		brandPill.Children(func() {
			if ico := getBrandIconBitmap(); ico != nil {
				myui.Image(c, ico).Size(17, 17).Radius(4).Shrink(0)
			}
			myui.Text(c, "aicsiy").FontSize(13).Bold().TextColor(ColorTextPrimary).NoWrap().Shrink(0)
		})
		if brandPill.Clicked() {
			a.openFilePicker()
		}

		utilPill := myui.Row(c.Key("welcome-util-pill")).
			Absolute().Top(topBarTop).Right(rightOffset).
			Height(topBarHeight).Padding(3, 5).Gap(2).
			AlignItems(myui.Center).
			Transition(topBarEnterTransition)
		if utilPill.Hovered() {
			topHovered = true
		}
		a.styleStagePill(utilPill, topBarRadius, false, false, false)
		utilPill.Children(func() {
			if topIconBtn(c, "btn-newwin-welcome", IconNewWindow, 28, false, a.tipSC(tr.NewWindowTip, app.ShortcutNewWindow)).Clicked() {
				a.openNewWindow(c)
			}
			if topIconBtn(c, "btn-settings-welcome", IconSettings, 28, st.SettingsOpen, a.tipSC(tr.SettingsTip, app.ShortcutSettings)).Clicked() {
				a.setSettingsOpen(!st.SettingsOpen)
			}
		})
		return topHovered
	}

	// 2. Active Image Top-Left Cluster: [Back] + [Image Filename Pill]
	curPath := st.Playlist.Current()
	fileName := filepath.Base(curPath)
	modified := a.hasUnsavedEdits()

	restingDrawerW := float32(0)
	if st.SidebarOpen && !st.PureCanvas {
		restingDrawerW = responsiveDrawerWidth(winW)
	}
	restingStageW := max(winW-restingDrawerW, 240)
	restingRightOff := max(topControlsReserve-restingDrawerW, topBarStageGap)
	// Use the tighter budget while the drawer is still closing.
	topSpan := min(restingStageW-restingRightOff, stageW-rightOffset)
	layoutStageW := min(restingStageW, stageW)
	editing := a.isEditingMode()
	compactBack := layoutStageW < 560
	compactEdit := layoutStageW < 620
	editPad, editGap, editIconSize, dividerMargin := float32(5), float32(2), float32(28), float32(4)
	if compactEdit {
		editPad, editGap, editIconSize, dividerMargin = 4, 1, 26, 2
	}
	const zoomSlotW, historySlotW = float32(60), float32(46)
	const leftClusterGap = float32(7)
	editPadX := float32(10)
	if layoutStageW < 420 {
		editPadX = 8
	}
	editLabelW, _ := c.MeasureText(0, myui.Span{Text: tr.Edit, Size: 12, Weight: 500})
	actionPillEstW := 12 + 2 + 28 + 2*editPadX + 13.5 + 5 + editLabelW + 2
	availTitle := topSpan - topBarEdgeInset - topBarHeight - leftClusterGap - actionPillEstW - 10
	minTitleW, maxTitleW, counterThreshold := float32(84), float32(340), float32(140)
	if editing {
		backW := topBarHeight
		if !compactBack {
			backLabelW, _ := c.MeasureText(0, myui.Span{Text: tr.BackToInspect, Size: 12.5, Weight: 600})
			backW = 24 + 13.5 + 5 + backLabelW + 2
		}
		rightCapsuleEstW := 2*editPad + 7*editGap + 4*editIconSize + 2*(1+2*dividerMargin) + zoomSlotW + historySlotW + 2
		availTitle = topSpan - topBarEdgeInset - backW - leftClusterGap - rightCapsuleEstW - 10
		minTitleW, maxTitleW, counterThreshold = 76, 260, 148
	}

	leftCluster := myui.Row(c.Key("top-left-cluster")).
		Absolute().Top(topBarTop).Left(topBarEdgeInset).
		Gap(leftClusterGap).AlignItems(myui.Center).
		PassThrough()

	leftCluster.Children(func() {
		if editing {
			backBtn := myui.Row(c.Key("top-back-btn")).
				Height(topBarHeight).Padding(0, 12).Gap(5).
				AlignItems(myui.Center).
				Transition(topBarEnterTransition).
				Cursor(myui.CursorPointer).
				Tooltip(tr.BackToInspect + " (Esc)").
				Label(tr.BackToInspect)
			if compactBack {
				backBtn.Width(topBarHeight).Padding(0).Gap(0).Justify(myui.Center)
			}
			backHov := backBtn.Hovered()
			if backHov {
				topHovered = true
			}
			a.styleStagePill(backBtn, topBarRadius, roaming, backHov, false)
			backIcoCol := topBarControlFg
			if backHov {
				backIcoCol = ColorTextPrimary
			}
			backBtn.Children(func() {
				myui.Icon(c, IconArrowLeft).Size(13, 13).TextColor(backIcoCol).Shrink(0)
				if !compactBack {
					myui.Text(c, tr.BackToInspect).FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
				}
			})
			if backBtn.Clicked() {
				a.requestFinishEditing()
			}
		} else {
			homeBtn := myui.Box(c.Key("top-home-btn")).
				Size(topBarHeight, topBarHeight).Center().
				Transition(topBarEnterTransition).
				Cursor(myui.CursorPointer).
				Tooltip(tr.BackToHome).
				Label(tr.BackToHome)
			homeHov := homeBtn.Hovered()
			if homeHov {
				topHovered = true
			}
			a.styleStagePill(homeBtn, topBarRadius, roaming, homeHov, false)
			homeIcoCol := topBarControlFg
			if homeHov {
				homeIcoCol = ColorTextPrimary
			}
			homeBtn.Children(func() {
				myui.Icon(c, IconArrowLeft).Size(13.5, 13.5).TextColor(homeIcoCol)
			})
			if homeBtn.Clicked() {
				a.guardUnsavedBeforeSwitch(func() { st.CloseImage() })
				return
			}
		}

		if availTitle < minTitleW {
			return
		}
		titleTip := fmt.Sprintf("%s (%d / %d)\n%s\n%s", curPath, st.Playlist.Index()+1, st.Playlist.Len(), a.tipSC(tr.TitleClickTip, app.ShortcutCommandPalette), tr.DragOutTip)
		titlePill := myui.Row(c.Key("title-pill")).
			Height(topBarHeight).MaxWidth(clamp32F(availTitle, minTitleW, maxTitleW)).Padding(0, 12).Gap(6).
			AlignItems(myui.Center).
			Cursor(myui.CursorPointer).
			Tooltip(titleTip).Label(curPath)
		_, curAsset, _ := st.CurrentAsset()
		a.attachFileDragOut(titlePill, curPath, curAsset)
		if availTitle < 148 {
			titlePill.Padding(0, 9).Gap(5)
		}
		titleHov := titlePill.Hovered()
		if titleHov {
			topHovered = true
		}
		a.styleStagePill(titlePill, topBarRadius, roaming, titleHov, false)
		titlePill.Children(func() {
			if !editing && availTitle >= 190 {
				if ico := getBrandIconBitmap(); ico != nil {
					myui.Image(c, ico).Size(15, 15).Radius(4).Shrink(0)
				}
			}
			myui.Text(c, fileName).
				FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).
				SingleLine().TruncateMiddle().Shrink(1).MinWidth(0)
			if st.Playlist.Len() > 1 && availTitle >= counterThreshold {
				myui.Text(c, fmt.Sprintf("%d/%d", st.Playlist.Index()+1, st.Playlist.Len())).
					FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextMuted).NoWrap().Shrink(0)
			}
			if modified {
				myui.Box(c).Size(5.5, 5.5).Radius(2.75).Background(ColorAccentCyan).Shrink(0)
			}
			if _, asset, _ := st.CurrentAsset(); asset != nil && asset.IsHDR() {
				myui.Box(c).Padding(1, 5).Radius(4).Background(myui.RGBA(56, 189, 248, 0.16)).Shrink(0).Children(func() {
					myui.Text(c, "HDR").FontSize(9.5).FontWeight(700).Font(FontMono).TextColor(ColorAccentBright).NoWrap()
				})
			}
		})

		if titlePill.Clicked() {
			a.setPaletteOpen(true)
		}
	})

	// 3. Unified Quick Edit / Crop / Annotate Top-Right Capsule: [46% | Undo | Redo | Hist | Hold Original | ⚙]
	// Keeps one constant key & anchor without enter animation so switching tabs never replays a capsule animation.
	if editing {
		const anchorID = "quickedit"
		canUndo := a.canUndo()
		canRedo := a.canRedo()

		edRight := myui.Row(c.Key("edit-right-pill")).
			Absolute().Top(topBarTop).Right(rightOffset).
			Height(topBarHeight).Padding(3, editPad).Gap(editGap).
			AlignItems(myui.Center)
		if edRight.Hovered() {
			topHovered = true
		}
		a.styleStagePill(edRight, topBarRadius, roaming, false, false)
		edRight.Children(func() {
			myui.Row(c).Width(zoomSlotW).Shrink(0).Justify(myui.Center).Children(func() {
				a.buildZoomCluster(c, anchorID, stageW, st.StageH, imgW, imgH, insets, true)
			})
			pillDivider(c, dividerMargin)
			if topActionIconBtn(c, anchorID+"-top-undo", IconUndo, editIconSize, tr.Undo, !canUndo, a.tipSC(tr.Undo+" ("+cmdKeySymbol()+"Z)", app.ShortcutUndo)).Clicked() && canUndo {
				a.performUndo(c)
			}
			if topActionIconBtn(c, anchorID+"-top-redo", IconRedo, editIconSize, tr.Redo, !canRedo, a.tipSC(tr.Redo+" ("+cmdKeySymbol()+"Y)", app.ShortcutRedo)).Clicked() && canRedo {
				a.performRedo(c)
			}
			myui.Row(c).Width(historySlotW).Shrink(0).Justify(myui.Center).Children(func() {
				a.buildHistoryPopoverButton(c)
			})
			pillDivider(c, dividerMargin)
			holding := a.isHoldOriginalKeyDown(c)
			origBtn := myui.Box(c.Key("orig-pill")).
				Size(editIconSize, editIconSize).Center().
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
			StyleMattePill(origBtn, editIconSize/2, activeHold, hovered)
			icoCol := topBarControlFg
			if activeHold {
				icoCol = ColorAccentBright
			} else if hovered {
				icoCol = ColorTextPrimary
			}
			origBtn.Children(func() {
				myui.Icon(c, IconEye).Size(14, 14).TextColor(icoCol)
			})
			if topIconBtn(c, "btn-"+anchorID+"-settings", IconSettings, editIconSize, st.SettingsOpen, a.tipSC(tr.SettingsTip, app.ShortcutSettings)).Clicked() {
				a.setSettingsOpen(!st.SettingsOpen)
			}
		})

		if st.Mode == app.ModeQuickEdit && !a.CompareHoldActive {
			if st.CropActive && a.cropUI.rulerActive && !a.cropUI.rulerDragging {
				if a.buildStageToolPromptPill(c, "ruler-stage-hint-pill", stageW, roaming, IconRuler, tr.RulerStageHint, func() {
					a.cropUI.rulerActive = false
					a.cropUI.rulerDragging = false
				}) {
					topHovered = true
				}
			} else if !st.CropActive && a.adjustUI.wbPickerActive {
				if a.buildStageToolPromptPill(c, "wb-stage-hint-pill", stageW, roaming, IconEyedropper, tr.WBEyedropperHint, func() {
					a.adjustUI.wbPickerActive = false
					a.adjustUI.wbHoverValid = false
				}) {
					topHovered = true
				}
			}
		}
		return topHovered
	}

	// 4. Inspect Mode Top-Right Capsule: [Edit | ⚙] (zoom controls live cleanly in the bottom dock pill)
	actionPill := myui.Row(c.Key("action-pill")).
		Absolute().Top(topBarTop).Right(rightOffset).
		Height(topBarHeight).Padding(3, 5).Gap(2).
		AlignItems(myui.Center).
		Transition(topBarEnterTransition)
	if actionPill.Hovered() {
		topHovered = true
	}
	a.styleStagePill(actionPill, topBarRadius, roaming, false, false)

	actionPill.Children(func() {
		if pillIconTextBtn(c, "btn-edit", IconEditPen, editPadX, tr.Edit, false, a.tipSC(tr.EditTip, app.ShortcutQuickEdit)).Clicked() {
			st.ToggleQuickEdit()
		}
		if topIconBtn(c, "btn-settings", IconSettings, 28, st.SettingsOpen, a.tipSC(tr.SettingsTip, app.ShortcutSettings)).Clicked() {
			a.setSettingsOpen(!st.SettingsOpen)
		}
	})

	return topHovered
}

func topIconBtn(c *myui.Context, key string, ico *myui.SVG, size float32, active bool, tip string) myui.Element {
	btn := myui.Box(c.Key(key)).
		Size(size, size).Center().
		Cursor(myui.CursorPointer).
		Tooltip(tip).
		Label(tip)
	hovered := btn.Hovered()
	StyleMattePill(btn, size/2, active, hovered)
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
		btn.Radius(size / 2)
		fg = topBarControlDisabled
	} else {
		btn.Cursor(myui.CursorPointer)
		hov := btn.Hovered()
		StyleMattePill(btn, size/2, false, hov)
		if hov {
			fg = ColorTextPrimary
		}
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(13.5, 13.5).TextColor(fg)
	})
	return btn
}

func pillIconTextBtn(c *myui.Context, key string, ico *myui.SVG, padX float32, label string, active bool, tip string) myui.Element {
	btn := myui.Row(c.Key(key)).
		Height(28).Padding(0, padX).Gap(5).
		AlignItems(myui.Center).
		Cursor(myui.CursorPointer).
		Tooltip(tip).
		Label(label)
	hovered := btn.Hovered()
	StyleMattePill(btn, 14, active, hovered)
	fg := topBarControlFg
	icoCol := topBarControlFg
	if active {
		fg = ColorTextPrimary
		icoCol = ColorAccentBright
	} else if hovered {
		fg = ColorTextPrimary
		icoCol = ColorTextPrimary
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(13, 13).TextColor(icoCol).Shrink(0)
		myui.Text(c, label).FontSize(12).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
	})
	return btn
}
