package ui

import (
	"fmt"
	"path/filepath"
	"time"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

var topBarEnterTransition = myui.ElementTransition{
	Duration: 140 * time.Millisecond,
	Enter:    &myui.Motion{Y: -6},
}

// buildTopBar renders the clean Apple HIG Navigation-Layer Liquid Glass top capsules
// faithful to Blueprint Fig. 1 & Fig. 2:
// - Welcome:   [Brand Pill] ......................................... [Open | Paste | ⚙] [ - | □ | × ]
// - Inspect:   [←] [Filename 1/N · Edited] .............. [Fit | 1:1 | ↺ | ↻ | Edit | ⚙] [ - | □ | × ]
// - QuickEdit: [← Done] [Filename 1/N · Edited] ........................ [Hold \ | ⚙]    [ - | □ | × ]
func (a *AppUI) buildTopBar(c *myui.Context, stageW, imgW, imgH float32, insets app.SafeInsets) bool {
	st := a.State
	tr := a.tr()

	// Invisible drag handle spanning the safe top strip (double-click maximizes/restores naturally on Windows).
	dragStrip := myui.Box(c.Key("top-drag-strip")).
		Absolute().Top(0).Left(0).Right(0).Height(topStripHeight).
		DragWindow()
	topHovered := dragStrip.Hovered()

	if st.PureCanvas {
		return topHovered
	}

	roaming := st.HasImage() && st.Viewport.IsRoaming(stageW, st.StageH, imgW, imgH, insets)

	// Leave 126 DIP on top-right for the always-visible [ - | □ | × ] capsule when drawer is closed,
	// gliding smoothly down to 16 DIP in lockstep with the animated drawer width so capsules never overlap!
	winW, _ := c.Size()
	actualDrawerW := max(winW-stageW, 0)
	rightOffset := max(126-actualDrawerW, 16)

	// 1. Welcome Screen Top Bar: [Brand Icon + Name Pill] .................... [New Win | ⚙] [ - | □ | × ]
	if !st.HasImage() {
		brandPill := myui.Row(c.Key("brand-pill")).
			Absolute().Top(12).Left(16).
			Height(36).Padding(0, 14).Gap(8).
			AlignItems(myui.Center).
			Transition(topBarEnterTransition).
			Cursor(myui.CursorPointer).
			Tooltip(tr.OpenImageAction)
		brandHov := brandPill.Hovered()
		if brandHov {
			topHovered = true
		}
		a.styleStagePill(brandPill, 18, false, brandHov, false)
		brandPill.Children(func() {
			if ico := getBrandIconBitmap(); ico != nil {
				myui.Image(c, ico).Size(18, 18).Radius(4).Shrink(0)
			}
			myui.Text(c, "aicsiy").FontSize(13).Bold().TextColor(ColorTextPrimary).NoWrap().Shrink(0)
		})
		if brandPill.Clicked() {
			a.openFilePicker()
		}

		utilPill := myui.Row(c.Key("welcome-util-pill")).
			Absolute().Top(12).Right(rightOffset).
			Height(36).Padding(4, 6).Gap(2).
			AlignItems(myui.Center).
			Transition(topBarEnterTransition)
		if utilPill.Hovered() {
			topHovered = true
		}
		a.styleStagePill(utilPill, 18, false, false, false)
		utilPill.Children(func() {
			if topIconBtn(c, "btn-newwin-welcome", IconNewWindow, false, a.tipSC(tr.NewWindowTip, app.ShortcutNewWindow)).Clicked() {
				a.openNewWindow(c)
			}
			if topIconBtn(c, "btn-settings-welcome", IconSettings, st.SettingsOpen, a.tipSC(tr.SettingsTip, app.ShortcutSettings)).Clicked() {
				st.SettingsOpen = !st.SettingsOpen
			}
		})
		return topHovered
	}

	// 2. Active Image Top-Left Cluster: [Back] + [Image Filename Pill]
	curPath := st.Playlist.Current()
	fileName := filepath.Base(curPath)
	modified := a.Recipe.IsModified() || st.Viewport.Rotation90 != 0 || a.hasAnnotations()

	// Compute maxTitleW from resting target stage width (NOT animated stageW) so opening/closing the
	// right drawer never causes filename middle-truncation ("...") to jitter across intermediate frames!
	restingDrawerW := float32(0)
	if st.SidebarOpen && !st.PureCanvas {
		restingDrawerW = DrawerExpandedWidth
	}
	restingStageW := max(winW-restingDrawerW, 240)
	restingRightOff := max(126-restingDrawerW, 16)

	maxTitleW := max(min(restingStageW-restingRightOff-310, 340), 140)
	if a.isEditingMode() {
		maxTitleW = max(min(restingStageW-restingRightOff-484, 260), 115)
	}

	leftCluster := myui.Row(c.Key("top-left-cluster")).
		Absolute().Top(12).Left(16).
		Gap(8).AlignItems(myui.Center).
		PassThrough()

	leftCluster.Children(func() {
		if st.Mode == app.ModeQuickEdit || st.Mode == app.ModeAnnotate {
			backBtn := myui.Row(c.Key("top-back-btn")).
				Height(36).Padding(0, 13).Gap(5).
				AlignItems(myui.Center).
				Transition(topBarEnterTransition).
				Cursor(myui.CursorPointer).
				Tooltip(tr.BackToInspect + " (Esc)").
				Label(tr.BackToInspect)
			backHov := backBtn.Hovered()
			if backHov {
				topHovered = true
			}
			a.styleStagePill(backBtn, 18, roaming, backHov, false)
			backBtn.Children(func() {
				myui.Icon(c, IconArrowLeft).Size(13.5, 13.5).TextColor(ColorAccentCyan).Shrink(0)
				myui.Text(c, tr.BackToInspect).FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
			})
			if backBtn.Clicked() {
				a.requestFinishEditing()
			}
		} else {
			homeBtn := myui.Box(c.Key("top-home-btn")).
				Size(36, 36).Center().
				Transition(topBarEnterTransition).
				Cursor(myui.CursorPointer).
				Tooltip(tr.BackToHome).
				Label(tr.BackToHome)
			homeHov := homeBtn.Hovered()
			if homeHov {
				topHovered = true
			}
			a.styleStagePill(homeBtn, 18, roaming, homeHov, false)
			homeBtn.Children(func() {
				myui.Icon(c, IconArrowLeft).Size(14, 14).TextColor(ColorTextPrimary)
			})
			if homeBtn.Clicked() {
				st.CloseImage()
				return
			}
		}

		titleTip := fmt.Sprintf("%s (%d / %d)\n%s", curPath, st.Playlist.Index()+1, st.Playlist.Len(), a.tipSC(tr.TitleClickTip, app.ShortcutCommandPalette))
		titlePill := myui.Row(c.Key("title-pill")).
			Height(36).MaxWidth(maxTitleW).Padding(0, 13).Gap(7).
			AlignItems(myui.Center).
			Cursor(myui.CursorPointer).
			Tooltip(titleTip)
		titleHov := titlePill.Hovered()
		if titleHov {
			topHovered = true
		}
		a.styleStagePill(titlePill, 18, roaming, titleHov, false)
		titlePill.Children(func() {
			if st.Mode == app.ModeInspect {
				if ico := getBrandIconBitmap(); ico != nil {
					myui.Image(c, ico).Size(16, 16).Radius(4).Shrink(0)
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
				myui.Box(c).Size(6, 6).Radius(3).Background(ColorAccentCyan).Shrink(0)
			}
		})
		if _, asset, _ := st.CurrentAsset(); asset != nil && asset.IsHDR() {
			myui.Text(c, "HDR").FontSize(12).TextColor(ColorTextSecondary)
		}

		if titlePill.Clicked() {
			st.PaletteOpen = true
		}
	})

	// 3. Unified Quick Edit / Crop / Annotate Top-Right Capsule: [46% | Undo | Redo | Hold Original | ⚙]
	// Keeps one constant key & anchor without enter animation so switching tabs never replays a capsule animation.
	if st.Mode == app.ModeAnnotate || st.Mode == app.ModeQuickEdit {
		const anchorID = "quickedit"
		canUndo := a.canUndo()
		canRedo := a.canRedo()

		edRight := myui.Row(c.Key("edit-right-pill")).
			Absolute().Top(12).Right(rightOffset).
			Height(36).Padding(4, 6).Gap(2).
			AlignItems(myui.Center)
		if edRight.Hovered() {
			topHovered = true
		}
		a.styleStagePill(edRight, 18, roaming, false, false)
		edRight.Children(func() {
			a.buildZoomCluster(c, anchorID, stageW, st.StageH, imgW, imgH, insets, true)
			pillDivider(c)
			if topActionIconBtn(c, anchorID+"-top-undo", IconUndo, tr.Undo, !canUndo, a.tipSC(tr.Undo+" ("+cmdKeySymbol()+"Z)", app.ShortcutUndo)).Clicked() && canUndo {
				a.performUndo(c)
			}
			if topActionIconBtn(c, anchorID+"-top-redo", IconRedo, tr.Redo, !canRedo, a.tipSC(tr.Redo+" ("+cmdKeySymbol()+"Y)", app.ShortcutRedo)).Clicked() && canRedo {
				a.performRedo(c)
			}
			a.buildHistoryPopoverButton(c)
			pillDivider(c)
			holding := a.isHoldOriginalKeyDown(c)
			origBtn := myui.Box(c.Key("orig-pill")).
				Size(28, 28).Center().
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
			StyleMattePill(origBtn, 14, activeHold, hovered)
			icoCol := myui.Hex("#E8EDF5")
			if activeHold {
				icoCol = ColorAccentBright
			} else if hovered {
				icoCol = ColorTextPrimary
			}
			origBtn.Children(func() {
				myui.Icon(c, IconEye).Size(14.5, 14.5).TextColor(icoCol)
			})
			if topIconBtn(c, "btn-"+anchorID+"-settings", IconSettings, st.SettingsOpen, a.tipSC(tr.SettingsTip, app.ShortcutSettings)).Clicked() {
				st.SettingsOpen = !st.SettingsOpen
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
		Absolute().Top(12).Right(rightOffset).
		Height(36).Padding(4, 6).Gap(2).
		AlignItems(myui.Center).
		Transition(topBarEnterTransition)
	if actionPill.Hovered() {
		topHovered = true
	}
	a.styleStagePill(actionPill, 18, roaming, false, false)

	actionPill.Children(func() {
		if pillIconTextBtn(c, "btn-edit", IconEditPen, tr.Edit, false, a.tipSC(tr.EditTip, app.ShortcutQuickEdit)).Clicked() {
			st.ToggleQuickEdit()
		}
		if topIconBtn(c, "btn-settings", IconSettings, st.SettingsOpen, a.tipSC(tr.SettingsTip, app.ShortcutSettings)).Clicked() {
			st.SettingsOpen = !st.SettingsOpen
		}
	})

	return topHovered
}

func topIconBtn(c *myui.Context, key string, ico *myui.SVG, active bool, tip string) myui.Element {
	btn := myui.Box(c.Key(key)).
		Size(28, 28).Center().
		Cursor(myui.CursorPointer).
		Tooltip(tip).
		Label(tip)
	hovered := btn.Hovered()
	StyleMattePill(btn, 14, active, hovered)
	fg := myui.Hex("#E8EDF5")
	if active {
		fg = ColorAccentBright
	} else if hovered {
		fg = ColorTextPrimary
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(14, 14).TextColor(fg)
	})
	return btn
}

func topActionIconBtn(c *myui.Context, key string, ico *myui.SVG, label string, disabled bool, tip string) myui.Element {
	btn := myui.Box(c.Key(key)).
		Size(28, 28).Center().
		Tooltip(tip).
		Label(label)
	fg := myui.Hex("#E8EDF5")
	if disabled {
		btn.Radius(14)
		fg = myui.RGBA(148, 163, 184, 0.38)
	} else {
		btn.Cursor(myui.CursorPointer)
		hov := btn.Hovered()
		StyleMattePill(btn, 14, false, hov)
		if hov {
			fg = ColorTextPrimary
		}
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(13.5, 13.5).TextColor(fg)
	})
	return btn
}

func pillIconTextBtn(c *myui.Context, key string, ico *myui.SVG, label string, active bool, tip string) myui.Element {
	btn := myui.Row(c.Key(key)).
		Height(28).Padding(0, 10).Gap(5).
		AlignItems(myui.Center).
		Cursor(myui.CursorPointer).
		Tooltip(tip).
		Label(label)
	hovered := btn.Hovered()
	StyleMattePill(btn, 14, active, hovered)
	fg := myui.Hex("#E8EDF5")
	icoCol := myui.Hex("#E8EDF5")
	if active {
		fg = ColorTextPrimary
		icoCol = ColorAccentBright
	} else if hovered {
		fg = ColorTextPrimary
		icoCol = ColorTextPrimary
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(13.5, 13.5).TextColor(icoCol).Shrink(0)
		myui.Text(c, label).FontSize(12).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
	})
	return btn
}
