package ui

import (
	"fmt"
	"path/filepath"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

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
	pillMat := func(interactive bool) myui.Material {
		if roaming {
			return a.clearStageGlass(interactive)
		}
		return a.pillGlass(interactive)
	}

	// Leave 126 DIP on top-right for the always-visible [ - | □ | × ] capsule when drawer is closed,
	// gliding smoothly down to 16 DIP in lockstep with the animated drawer width so capsules never overlap!
	winW, _ := c.Size()
	actualDrawerW := max(winW-stageW, 0)
	rightOffset := max(126-actualDrawerW, 16)

	// 1. Welcome Screen Top Bar
	if !st.HasImage() {
		brandPill := myui.Row(c.Key("brand-pill")).
			Absolute().Top(12).Left(16).
			Height(36).Padding(0, 14).Gap(8).
			AlignItems(myui.Center).
			Radius(18).
			Material(a.pillGlass(true)).
			Cursor(myui.CursorPointer).
			Tooltip(tr.OpenImageAction)
		if brandPill.Hovered() {
			topHovered = true
		}
		brandPill.Children(func() {
			if brandIconBitmap != nil {
				myui.Image(c, brandIconBitmap).Size(18, 18).Radius(4)
			}
			myui.Text(c, "aicsiy").FontSize(13).Bold().TextColor(ColorTextPrimary).SingleLine()
			myui.Text(c, "— "+tr.BrandSubtitle).FontSize(12).TextColor(ColorTextSecondary).SingleLine()
		})
		if brandPill.Clicked() {
			a.openFilePicker()
		}

		utilPill := myui.Row(c.Key("welcome-util-pill")).
			Absolute().Top(12).Right(rightOffset).
			Height(36).Padding(4, 6).Gap(2).
			AlignItems(myui.Center).
			Radius(18).
			Material(a.pillGlass(false))
		if utilPill.Hovered() {
			topHovered = true
		}
		utilPill.Children(func() {
			if pillTextBtn(c, "btn-open-top", tr.HintOpen, false, tr.OpenImageAction+" ("+cmdKeySymbol()+"O)").Clicked() {
				a.openFilePicker()
			}
			if pillIconTextBtn(c, "btn-paste-top", IconPaste, tr.PasteBtn, false, tr.PasteTip).Clicked() {
				a.pasteFromClipboard(c)
			}
			if topIconBtn(c, "btn-settings-welcome", IconSettings, st.SettingsOpen, tr.SettingsTip).Clicked() {
				st.SettingsOpen = !st.SettingsOpen
			}
		})
		return topHovered
	}

	// 2. Active Image Top-Left Cluster: [Back] + [Image Filename Pill]
	curPath := st.Playlist.Current()
	fileName := filepath.Base(curPath)
	modified := a.Recipe.IsModified() || st.Viewport.Rotation90 != 0 || a.hasAnnotations()

	maxTitleW := max(min(stageW-rightOffset-420, 310), 130)
	if st.Mode == app.ModeQuickEdit {
		maxTitleW = max(min(stageW-rightOffset-320, 320), 140)
	} else if st.Mode == app.ModeAnnotate {
		maxTitleW = max(min(stageW-rightOffset-400, 280), 130)
	}

	leftCluster := myui.Row(c.Key("top-left-cluster")).
		Absolute().Top(12).Left(16).
		Gap(8).AlignItems(myui.Center).
		PassThrough()

	leftCluster.Children(func() {
		if st.Mode == app.ModeAnnotate {
			backBtn := myui.Row(c.Key("top-ann-back-btn")).
				Height(36).Padding(0, 13).Gap(5).
				AlignItems(myui.Center).
				Radius(18).
				Material(pillMat(true)).
				Cursor(myui.CursorPointer).
				Tooltip(tr.BackToQuickEdit + " (Esc)").
				Label(tr.BackToQuickEdit)
			if backBtn.Hovered() {
				topHovered = true
			}
			backBtn.Children(func() {
				myui.Icon(c, IconArrowLeft).Size(13.5, 13.5).TextColor(ColorAccentCyan)
				myui.Text(c, tr.BackToQuickEdit).FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).SingleLine()
			})
			if backBtn.Clicked() {
				a.commitPendingText()
				st.ExitAnnotate()
			}
		} else if st.Mode == app.ModeQuickEdit {
			backBtn := myui.Row(c.Key("top-back-btn")).
				Height(36).Padding(0, 13).Gap(5).
				AlignItems(myui.Center).
				Radius(18).
				Material(pillMat(true)).
				Cursor(myui.CursorPointer).
				Tooltip(tr.BackToInspect + " (Esc)").
				Label(tr.BackToInspect)
			if backBtn.Hovered() {
				topHovered = true
			}
			backBtn.Children(func() {
				myui.Icon(c, IconArrowLeft).Size(13.5, 13.5).TextColor(ColorAccentCyan)
				myui.Text(c, tr.BackToInspect).FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).SingleLine()
			})
			if backBtn.Clicked() {
				st.ExitQuickEdit()
			}
		} else {
			homeBtn := myui.Box(c.Key("top-home-btn")).
				Size(36, 36).Radius(18).Center().
				Material(pillMat(true)).
				Cursor(myui.CursorPointer).
				Tooltip(tr.BackToHome).
				Label(tr.BackToHome)
			if homeBtn.Hovered() {
				topHovered = true
			}
			homeBtn.Children(func() {
				myui.Icon(c, IconArrowLeft).Size(14, 14).TextColor(ColorTextPrimary)
			})
			if homeBtn.Clicked() {
				st.CloseImage()
				return
			}
		}

		titleTip := fmt.Sprintf("%s (%d / %d)\n%s", curPath, st.Playlist.Index()+1, st.Playlist.Len(), tr.TitleClickTip)
		titlePill := myui.Row(c.Key("title-pill")).
			Height(36).MaxWidth(maxTitleW).Padding(0, 13).Gap(7).
			AlignItems(myui.Center).
			Radius(18).
			Material(pillMat(true)).
			Cursor(myui.CursorPointer).
			Tooltip(titleTip)
		if titlePill.Hovered() {
			topHovered = true
		}
		titlePill.Children(func() {
			if brandIconBitmap != nil && st.Mode == app.ModeInspect {
				myui.Image(c, brandIconBitmap).Size(16, 16).Radius(4).Shrink(0)
			}
			myui.Text(c, fileName).
				FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).
				SingleLine().TruncateMiddle().Shrink(1)
			if st.Playlist.Len() > 1 {
				myui.Text(c, fmt.Sprintf("%d/%d", st.Playlist.Index()+1, st.Playlist.Len())).
					FontSize(11).Font("monospace").FontFeatures("tnum").TextColor(ColorTextMuted).SingleLine().Shrink(0)
			}
			if st.Mode == app.ModeAnnotate {
				myui.Row(c).Padding(2, 7).Radius(9).Gap(4).AlignItems(myui.Center).Background(ColorAccentSoft).Shrink(0).Children(func() {
					myui.Box(c).Size(5, 5).Radius(2.5).Background(ColorAccentCyan).Shrink(0)
					myui.Text(c, tr.AnnotateModeBadge).FontSize(10).FontWeight(600).TextColor(ColorAccentBright).SingleLine().Shrink(0)
				})
			} else if modified {
				myui.Row(c).Padding(2, 7).Radius(9).Gap(4).AlignItems(myui.Center).Background(ColorAccentSoft).Shrink(0).Children(func() {
					myui.Box(c).Size(5, 5).Radius(2.5).Background(ColorAccentCyan).Shrink(0)
					myui.Text(c, tr.EditedBadge).FontSize(10).FontWeight(600).TextColor(ColorAccentBright).SingleLine().Shrink(0)
				})
			}
		})
		if titlePill.Clicked() {
			st.PaletteOpen = true
		}
	})

	// 3a. Dedicated Annotation Workspace Top-Right Capsule (Single unified top bar — zero stacked second bar!):
	//     [Fit | 1:1 | - 100% + | Undo | Redo | ⚙]
	if st.Mode == app.ModeAnnotate {
		pct := st.Viewport.Percent(stageW, st.StageH, imgW, imgH, insets)
		isActualAnn := !st.Viewport.FitMode && pct == 100
		annRight := myui.Row(c.Key("ann-right-pill")).
			Absolute().Top(12).Right(rightOffset).
			Height(36).Padding(4, 6).Gap(2).
			AlignItems(myui.Center).
			Radius(18).
			Material(pillMat(false))
		if annRight.Hovered() {
			topHovered = true
		}
		annRight.Children(func() {
			if pillTextBtn(c, "ann-btn-fit", tr.Fit, st.Viewport.FitMode, tr.FitTip).Clicked() {
				st.Viewport.Fit()
			}
			if pillTextBtn(c, "ann-btn-1x", tr.ActualSize, isActualAnn, tr.ActualSizeTip).Clicked() && imgW > 0 {
				st.Viewport.SetActualSize(-1, -1, stageW, st.StageH, imgW, imgH, insets)
			}
			pillDivider(c)
			if topIconBtn(c, "ann-zoom-out", IconMinus, false, tr.ZoomOutTip).Clicked() && imgW > 0 {
				cx, cy := st.Viewport.AnchorCenter(stageW, st.StageH, imgW, imgH, insets)
				st.Viewport.ZoomAt(cx, cy, stageW, st.StageH, imgW, imgH, 0.8, insets)
			}
			zoomLbl := fmt.Sprintf("%d%%", pct)
			pctBtn := myui.Box(c.Key("ann-zoom-pct")).
				MinWidth(48).Height(26).Padding(0, 6).Radius(13).Center().
				Cursor(myui.CursorPointer).
				Tooltip(tr.ZoomPctTip).
				Label(zoomLbl)
			if pctBtn.Hovered() {
				pctBtn.Background(ColorPillHover)
			}
			pctBtn.Children(func() {
				myui.Text(c, zoomLbl).FontSize(11.5).FontWeight(600).FontFeatures("tnum").TextColor(ColorTextPrimary).SingleLine()
			})
			if pctBtn.Clicked() && imgW > 0 {
				cx, cy := st.Viewport.AnchorCenter(stageW, st.StageH, imgW, imgH, insets)
				st.Viewport.ToggleFitOrActual(cx, cy, stageW, st.StageH, imgW, imgH, insets)
			}
			if topIconBtn(c, "ann-zoom-in", IconPlus, false, tr.ZoomInTip).Clicked() && imgW > 0 {
				cx, cy := st.Viewport.AnchorCenter(stageW, st.StageH, imgW, imgH, insets)
				st.Viewport.ZoomAt(cx, cy, stageW, st.StageH, imgW, imgH, 1.25, insets)
			}
			pillDivider(c)
			if topIconBtn(c, "ann-top-undo", IconUndo, false, tr.Undo+" ("+cmdKeySymbol()+"Z)").Clicked() {
				a.commitPendingText()
				a.Annotations.Undo()
				a.annotateUI.SelectedIdx = -1
			}
			if topIconBtn(c, "ann-top-redo", IconRedo, false, tr.Redo+" ("+cmdKeySymbol()+"Y)").Clicked() {
				a.commitPendingText()
				a.Annotations.Redo()
				a.annotateUI.SelectedIdx = -1
			}
			pillDivider(c)
			if topIconBtn(c, "btn-ann-settings", IconSettings, st.SettingsOpen, tr.SettingsTip).Clicked() {
				st.SettingsOpen = !st.SettingsOpen
			}
		})
		return topHovered
	}

	// 3. Quick Edit Top-Right Capsule (Blueprint Fig. 2): [Hold \ Original | ⚙]
	if st.Mode == app.ModeQuickEdit {
		holding := c.KeyDown(myui.KeyBackslash)
		qeRight := myui.Row(c.Key("qe-right-pill")).
			Absolute().Top(12).Right(rightOffset).
			Height(36).Padding(4, 6).Gap(3).
			AlignItems(myui.Center).
			Radius(18).
			Material(pillMat(false))
		if qeRight.Hovered() {
			topHovered = true
		}
		qeRight.Children(func() {
			origBtn := myui.Row(c.Key("orig-pill")).
				Height(28).Padding(0, 10).Gap(6).
				AlignItems(myui.Center).
				Cursor(myui.CursorPointer).
				Tooltip(tr.HoldOriginalTip)
			a.origPillPressed = origBtn.Pressed()
			activeHold := holding || a.origPillPressed
			if activeHold {
				a.CompareHoldActive = true
			}
			StyleMattePill(origBtn, 14, activeHold, origBtn.Hovered())
			origBtn.Children(func() {
				lblCol := ColorTextPrimary
				myui.Text(c, tr.HoldPrefix).FontSize(11.5).TextColor(lblCol).SingleLine()
				myui.Box(c).Padding(1, 5).Radius(4).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Children(func() {
					myui.Text(c, `\`).FontSize(10.5).Font("monospace").TextColor(ColorTextPrimary).SingleLine()
				})
				myui.Text(c, tr.HoldOriginal).FontSize(11.5).TextColor(lblCol).SingleLine()
			})

			if topIconBtn(c, "btn-qe-settings", IconSettings, st.SettingsOpen, tr.SettingsTip).Clicked() {
				st.SettingsOpen = !st.SettingsOpen
			}
		})
		return topHovered
	}

	// 4. Inspect Mode Top-Right Capsule (Blueprint Fig. 1 + Dual Icon CW/CCW Rotate):
	//    [Fit | 1:1 | ↺ | ↻ | Edit | ⚙]
	actionPill := myui.Row(c.Key("action-pill")).
		Absolute().Top(12).Right(rightOffset).
		Height(36).Padding(4, 6).Gap(2).
		AlignItems(myui.Center).
		Radius(18).
		Material(pillMat(false))
	if actionPill.Hovered() {
		topHovered = true
	}

	isActual := !st.Viewport.FitMode && st.Viewport.Percent(stageW, st.StageH, imgW, imgH, insets) == 100

	actionPill.Children(func() {
		if pillTextBtn(c, "btn-fit", tr.Fit, st.Viewport.FitMode, tr.FitTip).Clicked() {
			st.Viewport.Fit()
		}
		if pillTextBtn(c, "btn-1to1", tr.ActualSize, isActual, tr.ActualSizeTip).Clicked() {
			if imgW > 0 && imgH > 0 {
				st.Viewport.SetActualSize(-1, -1, stageW, st.StageH, imgW, imgH, insets)
			}
		}

		myui.Box(c).Width(1).Height(15).Margin(0, 3).Background(ColorHairline)

		// Counter-Clockwise 90° Icon Button [↺]
		if topIconBtn(c, "btn-rotate-ccw", IconRotateCCW, false, tr.RotateCCWTip).Clicked() {
			st.Viewport.RotateCCW()
			a.Recipe.Crop = a.Recipe.Crop.RotateCCW()
		}
		// Clockwise 90° Icon Button [↻]
		if topIconBtn(c, "btn-rotate-cw", IconRotate, false, tr.RotateCWTip).Clicked() {
			st.Viewport.RotateCW()
			a.Recipe.Crop = a.Recipe.Crop.RotateCW()
		}

		myui.Box(c).Width(1).Height(15).Margin(0, 3).Background(ColorHairline)

		if pillIconTextBtn(c, "btn-edit", IconSliders, tr.Edit, false, tr.EditTip).Clicked() {
			st.ToggleQuickEdit()
		}
		if topIconBtn(c, "btn-settings", IconSettings, st.SettingsOpen, tr.SettingsTip).Clicked() {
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
		myui.Icon(c, ico).Size(13.5, 13.5).TextColor(icoCol)
		t := myui.Text(c, label).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
		if active {
			t.FontWeight(600)
		}
	})
	return btn
}

func pillTextBtn(c *myui.Context, key, label string, active bool, tip string) myui.Element {
	btn := myui.Box(c.Key(key)).
		Height(28).Padding(0, 10).Center().
		Cursor(myui.CursorPointer).
		Tooltip(tip).
		Label(label)
	hovered := btn.Hovered()
	StyleMattePill(btn, 14, active, hovered)
	textColor := myui.Hex("#E8EDF5")
	if active || hovered {
		textColor = ColorTextPrimary
	}
	btn.Children(func() {
		t := myui.Text(c, label).FontSize(12).FontWeight(500).TextColor(textColor).SingleLine()
		if active {
			t.FontWeight(600)
		}
	})
	return btn
}
