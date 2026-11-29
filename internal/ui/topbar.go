package ui

import (
	"fmt"
	"path/filepath"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

// buildTopBar renders the unified 3-level workspace top bar:
// - Welcome: [Brand Pill] ....................................... [Open Image | Settings] [Window Controls]
// - Inspect: [← Home] [Filename 1/N · Edited] ................... [Fit | 1:1 | Rotate | Edit | ⚙] [Window Controls]
// - QuickEdit: [← Done] [Filename] ... [✂ Crop | ☀ Color | ✎ Annotate] ... [Hold \ | Split | ⚙] [Window Controls]
func (a *AppUI) buildTopBar(c *myui.Context, stageW, imgW, imgH float32, insets app.SafeInsets) bool {
	st := a.State
	tr := a.tr()

	// Invisible drag handle spanning the safe top margin so users can drag the frameless window easily.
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

	// Top-right offset: leave 128 DIP for [ - | □ | × ] when drawer is closed; 16 DIP when drawer is open.
	rightOffset := float32(128)
	if st.SidebarOpen {
		rightOffset = 16
	}

	// 1. Welcome Screen Top Bar
	if !st.HasImage() {
		brandPill := myui.Row(c.Key("brand-pill")).
			Absolute().Top(12).Left(16).
			Height(36).Padding(0, 14).Gap(8).
			AlignItems(myui.Center).
			Radius(18).
			Material(a.pillGlass(true)).
			Shadow(0, 8, 24, 0, ColorPillShadow).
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
			Height(36).Padding(4, 6).Gap(4).
			AlignItems(myui.Center).
			Radius(18).
			Material(a.pillGlass(false)).
			Shadow(0, 8, 24, 0, ColorPillShadow)
		if utilPill.Hovered() {
			topHovered = true
		}
		utilPill.Children(func() {
			if pillTextBtn(c, "btn-open-top", tr.HintOpen, false, false, tr.OpenImageAction+" ("+cmdKeySymbol()+"O)").Clicked() {
				a.openFilePicker()
			}
			if pillIconTextBtn(c, "btn-settings-welcome", IconSettings, tr.SettingsBtn, st.SettingsOpen, tr.SettingsTip).Clicked() {
				st.SettingsOpen = !st.SettingsOpen
			}
		})
		return topHovered
	}

	// 2. Active Image Top-Left Cluster: [Hierarchical Back] + [Image Filename Pill]
	curPath := st.Playlist.Current()
	fileName := filepath.Base(curPath)
	modified := a.Recipe.IsModified() || st.Viewport.Rotation90 != 0 || a.hasAnnotations()

	maxTitleW := max(stageW-rightOffset-390, 120)
	if st.Mode == app.ModeQuickEdit {
		// Leave clean breathing room before the centered 3-workspace capsule
		maxTitleW = max(stageW*0.5-268, 125)
	}

	leftCluster := myui.Row(c.Key("top-left-cluster")).
		Absolute().Top(12).Left(16).
		Gap(8).AlignItems(myui.Center).
		PassThrough()

	leftCluster.Children(func() {
		if st.Mode == app.ModeQuickEdit {
			backBtn := myui.Row(c.Key("top-back-btn")).
				Height(36).Padding(0, 12).Gap(5).
				AlignItems(myui.Center).
				Radius(18).
				Material(pillMat(true)).
				Shadow(0, 8, 24, 0, ColorPillShadow).
				Cursor(myui.CursorPointer).
				Tooltip(tr.BackToInspect + " (Esc)").
				Label(tr.BackToInspect)
			if backBtn.Hovered() {
				topHovered = true
			}
			backBtn.Children(func() {
				myui.Icon(c, IconArrowLeft).Size(13.5, 13.5).TextColor(ColorAccentCyan)
				myui.Text(c, tr.BackToInspect).FontSize(12).FontWeight(600).TextColor(ColorTextPrimary).SingleLine()
			})
			if backBtn.Clicked() {
				st.ExitQuickEdit()
			}
		} else {
			homeBtn := myui.Box(c.Key("top-home-btn")).
				Size(36, 36).Radius(18).Center().
				Material(pillMat(true)).
				Shadow(0, 8, 24, 0, ColorPillShadow).
				Cursor(myui.CursorPointer).
				Tooltip(tr.BackToHome).
				Label(tr.BackToHome)
			if homeBtn.Hovered() {
				topHovered = true
			}
			homeBtn.Children(func() {
				myui.Icon(c, IconArrowLeft).Size(14, 14).TextColor(ColorTextSecondary)
			})
			if homeBtn.Clicked() {
				st.CloseImage()
				return
			}
		}

		titleTip := fmt.Sprintf("%s (%d / %d)\n%s", curPath, st.Playlist.Index()+1, st.Playlist.Len(), tr.TitleClickTip)
		titlePill := myui.Row(c.Key("title-pill")).
			Height(36).MaxWidth(maxTitleW).Padding(0, 12).Gap(6).
			AlignItems(myui.Center).
			Radius(18).
			Material(pillMat(true)).
			Shadow(0, 8, 24, 0, ColorPillShadow).
			Cursor(myui.CursorPointer).
			Tooltip(titleTip)
		if titlePill.Hovered() {
			topHovered = true
		}
		titlePill.Children(func() {
			if brandIconBitmap != nil && st.Mode != app.ModeQuickEdit {
				myui.Image(c, brandIconBitmap).Size(16, 16).Radius(4).Shrink(0)
			}
			myui.Text(c, fileName).
				FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).
				SingleLine().TruncateMiddle().Shrink(1)
			if st.Playlist.Len() > 1 {
				myui.Text(c, fmt.Sprintf("%d/%d", st.Playlist.Index()+1, st.Playlist.Len())).
					FontSize(11).Font("monospace").FontFeatures("tnum").TextColor(ColorTextMuted).SingleLine().Shrink(0)
			}
			if modified {
				myui.Row(c).Padding(2, 7).Radius(9).Gap(4).AlignItems(myui.Center).Background(ColorAccentSoft).Shrink(0).Children(func() {
					myui.Box(c).Size(5, 5).Radius(2.5).Background(ColorAccentCyan).Shrink(0)
					myui.Text(c, tr.EditedBadge).FontSize(10).FontWeight(600).TextColor(ColorAccentCyan).SingleLine().Shrink(0)
				})
			}
		})
		if titlePill.Clicked() {
			st.PaletteOpen = true
		}
	})

	// 3. Quick Edit Center 3-Workspace Switcher + Right Compare/Settings Bar
	if st.Mode == app.ModeQuickEdit {
		// Center 3-Workspace Segmented Liquid Glass Capsule: [ ✂ 裁剪构图 | ☀ 光色调节 | ✎ 矢量标注 ]
		if stageW >= 620 {
			centerLeft := float32(0)
			if st.SidebarOpen {
				centerLeft = 36
			}
			centerWrap := myui.Row(c.Key("qe-center-tabs-wrap")).
				Absolute().Top(12).Left(centerLeft).Right(rightOffset - 16).
				Justify(myui.Center).
				PassThrough()
			centerWrap.Children(func() {
				tabsPill := myui.Row(c.Key("qe-workspace-tabs")).
					Height(36).Padding(3, 4).Gap(3).
					AlignItems(myui.Center).
					Radius(18).
					Material(pillMat(false)).
					Shadow(0, 10, 26, 0, ColorPillShadow)
				if tabsPill.Hovered() {
					topHovered = true
				}
				tabs := []struct {
					tab   app.EditTab
					key   string
					ico   *myui.SVG
					label string
				}{
					{app.EditTabCrop, "tab-crop", IconCrop, tr.TabCrop},
					{app.EditTabAdjust, "tab-adjust", IconSliders, tr.TabAdjust},
					{app.EditTabAnnotate, "tab-annotate", IconAnnotate, tr.TabAnnotate},
				}
				tabsPill.Children(func() {
					for _, item := range tabs {
						item := item
						active := st.EditTab == item.tab
						btn := myui.Row(c.Key(item.key)).
							Height(28).Padding(0, 12).Gap(6).
							AlignItems(myui.Center).
							Cursor(myui.CursorPointer).
							Label(item.label)
						hovered := btn.Hovered()
						if active || hovered {
							StyleGlassCard(btn, 14, active, hovered)
						} else {
							btn.Radius(14)
						}
						fg := ColorTextSecondary
						icoCol := ColorTextSecondary
						if active {
							fg = ColorTextPrimary
							icoCol = ColorAccentBright
						} else if hovered {
							fg = ColorTextPrimary
						}
						btn.Children(func() {
							myui.Icon(c, item.ico).Size(13.5, 13.5).TextColor(icoCol)
							t := myui.Text(c, item.label).FontSize(12).TextColor(fg).SingleLine()
							if active {
								t.FontWeight(600)
							}
						})
						if btn.Clicked() && st.EditTab != item.tab {
							st.EditTab = item.tab
							a.annotateUI.SelectedIdx = -1
							st.Viewport.Fit()
						}
					}
				})
			})
		}

		// Top-Right Quick Edit Utility Capsule: [Hold \ Original | Compare | ⚙]
		holding := c.KeyDown(myui.KeyBackslash)
		qeRight := myui.Row(c.Key("qe-right-pill")).
			Absolute().Top(12).Right(rightOffset).
			Height(36).Padding(4, 6).Gap(3).
			AlignItems(myui.Center).
			Radius(18).
			Material(pillMat(false)).
			Shadow(0, 8, 24, 0, ColorPillShadow)
		if qeRight.Hovered() {
			topHovered = true
		}
		qeRight.Children(func() {
			origBtn := myui.Row(c.Key("orig-pill")).
				Height(28).Padding(0, 10).Gap(5).
				AlignItems(myui.Center).Radius(14).
				Cursor(myui.CursorPointer).
				Tooltip(tr.HoldOriginalTip)
			a.origPillPressed = origBtn.Pressed()
			if holding || a.origPillPressed {
				a.CompareHoldActive = true
				StyleGlassCard(origBtn, 14, true, false)
			} else if origBtn.Hovered() {
				origBtn.Background(ColorPillHover)
			}
			origBtn.Children(func() {
				lblCol := ColorTextSecondary
				if a.CompareHoldActive {
					lblCol = ColorAccentBright
				}
				myui.Box(c).Padding(1, 5).Radius(4).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Children(func() {
					myui.Text(c, `\`).FontSize(10.5).Font("monospace").TextColor(ColorTextPrimary).SingleLine()
				})
				myui.Text(c, tr.HoldOriginal).FontSize(11.5).TextColor(lblCol).SingleLine()
			})

			if pillIconTextBtn(c, "btn-qe-split", IconCompare, tr.CompareTool, a.Recipe.SplitCompare, tr.CompareTool).Clicked() {
				a.Recipe.SplitCompare = !a.Recipe.SplitCompare
			}
			if topGearBtn(c, "btn-qe-settings", st.SettingsOpen, tr.SettingsTip).Clicked() {
				st.SettingsOpen = !st.SettingsOpen
			}
		})
		return topHovered
	}

	// 4. Inspect Mode Top-Right Capsule: [Fit | 1:1 | Rotate | Edit | ⚙]
	actionPill := myui.Row(c.Key("action-pill")).
		Absolute().Top(12).Right(rightOffset).
		Height(36).Padding(4, 6).Gap(2).
		AlignItems(myui.Center).
		Radius(18).
		Material(pillMat(false)).
		Shadow(0, 8, 24, 0, ColorPillShadow)
	if actionPill.Hovered() {
		topHovered = true
	}

	isActual := !st.Viewport.FitMode && st.Viewport.Percent(stageW, st.StageH, imgW, imgH, insets) == 100

	actionPill.Children(func() {
		if pillTextBtn(c, "btn-fit", tr.Fit, st.Viewport.FitMode, false, tr.FitTip).Clicked() {
			st.Viewport.Fit()
		}
		if pillTextBtn(c, "btn-1to1", tr.ActualSize, isActual, false, tr.ActualSizeTip).Clicked() {
			if imgW > 0 && imgH > 0 {
				st.Viewport.SetActualSize(-1, -1, stageW, st.StageH, imgW, imgH, insets)
			}
		}
		if pillTextBtn(c, "btn-rotate", tr.Rotate, st.Viewport.Rotation90 != 0, false, tr.RotateTip).Clicked() {
			st.Viewport.RotateCW()
			a.Recipe.Crop = a.Recipe.Crop.RotateCW()
		}
		myui.Box(c).Width(1).Height(15).Margin(0, 3).Background(ColorHairline)
		if pillIconTextBtn(c, "btn-edit", IconSliders, tr.Edit, false, tr.EditTip).Clicked() {
			st.ToggleQuickEdit()
		}
		if topGearBtn(c, "btn-settings", st.SettingsOpen, tr.SettingsTip).Clicked() {
			st.SettingsOpen = !st.SettingsOpen
		}
	})

	return topHovered
}

func topGearBtn(c *myui.Context, key string, active bool, tip string) myui.Element {
	btn := myui.Box(c.Key(key)).
		Size(28, 28).Radius(14).Center().
		Cursor(myui.CursorPointer).
		Tooltip(tip).
		Label(tip)
	fg := ColorTextSecondary
	if active {
		StyleGlassCard(btn, 14, true, false)
		fg = ColorAccentBright
	} else if btn.Hovered() {
		btn.Background(ColorPillHover)
		fg = ColorTextPrimary
	}
	btn.Children(func() {
		myui.Icon(c, IconSettings).Size(14.5, 14.5).TextColor(fg)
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
	if active || hovered {
		StyleGlassCard(btn, 14, active, hovered)
	} else {
		btn.Radius(14)
	}
	fg := ColorTextSecondary
	icoCol := ColorTextSecondary
	if active {
		fg = ColorTextPrimary
		icoCol = ColorAccentBright
	} else if hovered {
		fg = ColorTextPrimary
		icoCol = ColorAccentCyan
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(13.5, 13.5).TextColor(icoCol)
		t := myui.Text(c, label).FontSize(12).TextColor(fg).SingleLine()
		if active {
			t.FontWeight(600)
		}
	})
	return btn
}

func pillTextBtn(c *myui.Context, key, label string, active, accent bool, tip string) myui.Element {
	btn := myui.Box(c.Key(key)).
		Height(28).Padding(0, 10).Center().
		Cursor(myui.CursorPointer).
		Tooltip(tip).
		Label(label)
	hovered := btn.Hovered()
	textColor := ColorTextSecondary
	if active {
		StyleGlassCard(btn, 14, accent || true, false)
		if accent {
			textColor = ColorAccentBright
		} else {
			textColor = ColorTextPrimary
		}
	} else if hovered {
		btn.Radius(14).Background(ColorPillHover)
		textColor = ColorTextPrimary
	} else {
		btn.Radius(14)
	}
	btn.Children(func() {
		t := myui.Text(c, label).FontSize(12).TextColor(textColor).SingleLine()
		if active {
			t.FontWeight(600)
		}
	})
	return btn
}
