package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

// CropUIState stores transient Crop sidebar & pending crop box state until Apply Crop commits it.
type CropUIState struct {
	draftValid   bool
	draftCrop    editor.CropRect
	wDraft       string
	hDraft       string
	lastSyncOutW int
	lastSyncOutH int
	wFocused     bool
	hFocused     bool
	gridMode     uint8 // 0=Thirds, 1=Golden, 2=Diagonal, 3=CenterCross, 4=None
}

func (s *CropUIState) resetDrafts() {
	s.wDraft = ""
	s.hDraft = ""
	s.lastSyncOutW = 0
	s.lastSyncOutH = 0
	s.wFocused = false
	s.hFocused = false
}

// CropDragState tracks active dragging of one of the 9 crop hit zones or the split-compare curtain.
type CropDragState struct {
	handle     string // "", "tl", "tr", "bl", "br", "l", "r", "t", "b", "move", "split"
	startX     float32
	startY     float32
	startCrop  editor.CropRect
	startSplit float64
}

// buildEditSidebarTabs renders the fixed 3-step workspace switcher [ 调色 | 裁剪 | 标注 ] at the top of
// the right editing drawer so switching tools never shifts target positions or bounces across sub-screens.
func (a *AppUI) buildEditSidebarTabs(c *myui.Context) {
	st := a.State
	tr := a.tr()

	curTab := app.EditTabAdjust
	if st.Mode == app.ModeAnnotate {
		curTab = app.EditTabAnnotate
	} else if st.CropActive {
		curTab = app.EditTabCrop
	}

	hasGeo := !a.Recipe.Crop.IsFull() || math.Abs(a.Recipe.StraightenDeg) > 0.05 || a.Recipe.FlipH || a.Recipe.FlipV || st.Viewport.Rotation90 != 0
	hasColor := a.Recipe.HasColorEdits()
	hasAnn := a.hasAnnotations()

	tabs := []struct {
		tab      app.EditTab
		key      string
		ico      *myui.SVG
		label    string
		tip      string
		modified bool
	}{
		{app.EditTabAdjust, "edtab-adjust", IconSliders, tr.EditTabAdjust, tr.AdjustTabTip, hasColor},
		{app.EditTabCrop, "edtab-crop", IconCrop, tr.CropTool, tr.CropTabTip, hasGeo},
		{app.EditTabAnnotate, "edtab-annotate", IconAnnotate, tr.AnnotateTool, tr.AnnotateTabTip, hasAnn},
	}

	myui.Column(c.Key("qe-sidebar-tabs-hdr")).FillWidth().Shrink(0).Children(func() {
		myui.Box(c).FillWidth().Padding(2, 16, 10, 16).Children(func() {
			track := myui.Row(c.Key("qe-sidebar-tabs-track")).FillWidth().Padding(3).Gap(3)
			StyleSegmentedTrack(track, 11)
			track.Children(func() {
				for _, item := range tabs {
					item := item
					act := curTab == item.tab
					btn := myui.Row(c.Key(item.key)).
						Grow(1).Height(30).Padding(0, 6).Gap(5).
						AlignItems(myui.Center).Justify(myui.Center).
						Cursor(myui.CursorPointer).
						Tooltip(item.tip).
						Label(item.label)
					hov := btn.Hovered()
					StyleMattePill(btn, 8, act, hov)
					fg := ColorTextSecondary
					icoCol := ColorTextMuted
					if act {
						fg = ColorTextPrimary
						icoCol = ColorAccentBright
					} else if hov {
						fg = ColorTextPrimary
						icoCol = ColorTextPrimary
					}
					btn.Children(func() {
						myui.Icon(c, item.ico).Size(13.5, 13.5).TextColor(icoCol).Shrink(0)
						myui.Text(c, item.label).FontSize(12).FontWeight(600).TextColor(fg).NoWrap().Shrink(0)
						if !act && item.modified {
							myui.Box(c).Size(5, 5).Radius(2.5).Background(ColorAccentCyan).Shrink(0)
						}
					})
					if btn.Clicked() && !act {
						a.commitPendingText()
						if curTab == app.EditTabCrop && item.tab != app.EditTabCrop {
							a.syncCropDraftFromRecipe()
						}
						if item.tab != app.EditTabAdjust {
							a.Recipe.SplitCompare = false
						}
						st.SetEditTab(item.tab)
					}
				}
			})
		})
		myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
	})
}

// buildEditSidebarFooter renders the persistent bottom action bar [Reset] [❐] [Save Ctrl+S]
// shared identically across Adjust (调色), Crop (裁剪), and Annotate (标注).
func (a *AppUI) buildEditSidebarFooter(c *myui.Context) {
	st := a.State
	tr := a.tr()
	modified := a.Recipe.IsModified() || st.Viewport.Rotation90 != 0 || a.hasAnnotations()

	myui.Box(c).FillWidth().Height(1).Shrink(0).Background(ColorHairline)

	myui.Row(c.Key("qe-footer")).FillWidth().Padding(12, 16, 14, 16).Gap(8).AlignItems(myui.Center).Shrink(0).Children(func() {
		resetBtn := myui.Row(c.Key("qe-reset")).
			Height(36).Padding(0, 14).Center().
			Cursor(myui.CursorPointer).
			Label(tr.Reset)
		StyleSubtleBtn(resetBtn, 18, false, modified && resetBtn.Hovered())
		resetCol := ColorTextSecondary
		if modified {
			resetCol = ColorTextPrimary
		}
		resetBtn.Children(func() {
			myui.Text(c, tr.Reset).FontSize(12).FontWeight(500).TextColor(resetCol).NoWrap().Shrink(0)
		})
		if resetBtn.Clicked() && modified {
			a.commitPendingText()
			a.recordEditSnapshot()
			a.Recipe.Reset()
			st.Viewport.Rotation90 = 0
			a.stage.lastRotation90 = 0
			a.syncCropDraftFromRecipe()
			a.Annotations.Items = nil
			a.annotateUI.SelectedIdx = -1
			if st.Mode == app.ModeQuickEdit {
				st.CropActive = st.EditTab == app.EditTabCrop
			}
			st.Viewport.Fit()
			c.Toast(tr.ToastResetEdits)
		}

		copyBtn := myui.Box(c.Key("qe-copy")).
			Size(36, 36).Center().Shrink(0).
			Cursor(myui.CursorPointer).
			Tooltip(tr.MenuCopyImage + " (" + cmdKeySymbol() + "C)").
			Label(tr.MenuCopyImage)
		StyleSubtleBtn(copyBtn, 18, false, copyBtn.Hovered())
		copyBtn.Children(func() {
			myui.Icon(c, IconCopy).Size(14, 14).TextColor(ColorTextPrimary)
		})
		if copyBtn.Clicked() && a.onCopyShortcut != nil {
			a.commitPendingText()
			a.onCopyShortcut(c)
		}

		saveBg := myui.RGBA(255, 255, 255, 0.14)
		saveBorder := myui.RGBA(255, 255, 255, 0.24)
		if modified {
			saveBg = myui.RGBA(56, 189, 248, 0.22)
			saveBorder = ColorAccentBorder
		}
		saveBtn := myui.Row(c.Key("qe-save-copy")).
			Grow(1).Height(36).Padding(0, 12).Gap(6).
			Center().Radius(18).
			Background(saveBg).
			Border(1, saveBorder).
			Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
			Cursor(myui.CursorPointer).
			Tooltip(tr.SaveActionTip).
			Label(tr.SaveActionBtn)
		if saveBtn.Hovered() {
			if modified {
				saveBtn.Background(myui.RGBA(56, 189, 248, 0.32)).Border(1, myui.RGBA(125, 211, 252, 0.72))
			} else {
				saveBtn.Background(myui.RGBA(255, 255, 255, 0.22)).Border(1, myui.RGBA(255, 255, 255, 0.34))
			}
		}
		saveBtn.Children(func() {
			myui.Text(c, tr.SaveActionBtn).FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
			myui.Box(c).Padding(1, 5).Radius(4).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Shrink(0).Children(func() {
				myui.Text(c, cmdKeySymbol()+"S").FontSize(10).Font("monospace").TextColor(ColorTextSecondary).NoWrap().Shrink(0)
			})
		})
		if saveBtn.Clicked() {
			a.openSaveChoiceModal(c)
		}
	})
}

// buildQuickEditDockView renders the contextual bottom stage dock for Quick Edit:
//   - Adjust tab (Default): compact centered capsule [ ↺ | ↻ | ◫ Compare ] (zero crop/dial clutter!)
//   - Crop tab: symmetric [ ↺ | ↻ ]  ( Liquid Glass Straighten Dial )  [ ✓ Apply Crop ]
func (a *AppUI) buildQuickEditDockView(c *myui.Context, stageW, stageH, imgW, imgH float32, insets app.SafeInsets) {
	st := a.State
	tr := a.tr()

	roaming := st.Viewport.IsRoaming(stageW, stageH, imgW, imgH, insets)

	// 1. Default Adjust Tab: clean, unobstructed minimal stage dock
	if !st.CropActive {
		wrap := myui.Row(c.Key("quickedit-adjust-dock-wrap")).
			Absolute().Bottom(14).Left(0).Right(0).
			Justify(myui.Center).
			PassThrough()

		wrap.Children(func() {
			pill := myui.Row(c.Key("qe-adjust-dock-pill")).
				Height(42).Padding(4, 8).Gap(3).
				AlignItems(myui.Center).
				Transition(myui.ElementTransition{
					Duration: 170 * time.Millisecond,
					Enter:    &myui.Motion{Y: 12, Opacity: 0},
				})
			a.styleStagePill(pill, 21, roaming, false, false)

			pill.Children(func() {
				if qeDockPillSubBtn(c, "qe-btn-rot-ccw", IconRotateCCW, tr.RotateCCW, tr.RotateCCWTip, false).Clicked() {
					a.commitPendingText()
					a.recordEditSnapshot()
					a.rotateCCW()
				}
				if qeDockPillSubBtn(c, "qe-btn-rot-cw", IconRotate, tr.RotateCW, tr.RotateCWTip, false).Clicked() {
					a.commitPendingText()
					a.recordEditSnapshot()
					a.rotateCW()
				}

				pillDivider(c)

				cmpBtn := myui.Row(c.Key("qe-btn-compare")).
					Height(32).Padding(0, 12).Gap(6).
					AlignItems(myui.Center).
					Cursor(myui.CursorPointer).
					Tooltip(tr.CompareToolTip).
					Label(tr.CompareTool)
				StyleMattePill(cmpBtn, 16, a.Recipe.SplitCompare, cmpBtn.Hovered())
				cmpFg := ColorTextPrimary
				cmpIco := ColorTextSecondary
				if a.Recipe.SplitCompare {
					cmpFg = ColorAccentBright
					cmpIco = ColorAccentBright
				} else if cmpBtn.Hovered() {
					cmpIco = ColorTextPrimary
				}
				cmpBtn.Children(func() {
					myui.Icon(c, IconCompare).Size(15, 15).TextColor(cmpIco).Shrink(0)
					myui.Text(c, tr.CompareTool).FontSize(12).FontWeight(500).TextColor(cmpFg).NoWrap().Shrink(0)
				})
				if cmpBtn.Clicked() {
					a.commitPendingText()
					a.Recipe.SplitCompare = !a.Recipe.SplitCompare
					if a.Recipe.SplitCompare && (a.Recipe.SplitPos < 0.05 || a.Recipe.SplitPos > 0.95) {
						a.Recipe.SplitPos = 0.5
					}
					st.Viewport.Fit()
				}
			})
		})
		return
	}

	// 2. Crop Tab: Symmetric wings flanking the bottom-mounted Liquid Glass Straighten Dial on stageW*0.5
	dialW, _, _, _ := responsiveDialMetrics(stageW)
	const dockGap = float32(12)
	wingW := max(clamp32F((stageW-dialW-dockGap*2)*0.5, 154, 176), 148)
	hasCommittedGeo := a.Recipe.HasGeometryEdits() || st.Viewport.Rotation90 != 0
	canResetGeo := hasCommittedGeo || a.hasPendingCrop() || !a.Recipe.EffectiveCropBase().EqualApprox(a.Recipe.Crop)

	wrap := myui.Row(c.Key("quickedit-dock-wrap")).
		Absolute().Bottom(0).Left(0).Right(0).
		Justify(myui.Center).AlignItems(myui.End).
		Gap(dockGap).
		Transition(myui.ElementTransition{
			Duration: 190 * time.Millisecond,
			Enter:    &myui.Motion{Y: 16, Opacity: 0},
		}).
		PassThrough()

	wrap.Children(func() {
		// Left wing (exact symmetric wingW matching qe-dock-right so the dial centers strictly on stageW*0.5!)
		myui.Row(c.Key("qe-dock-left")).
			Width(wingW).Shrink(0).Justify(myui.End).
			Gap(10).AlignItems(myui.Center).Margin(0, 0, 14, 0).
			PassThrough().Children(func() {
			rotActive := st.Viewport.Rotation90 != 0 || a.Recipe.FlipH || a.Recipe.FlipV
			rotBox := myui.Row(c.Key("qe-rotate-box")).
				Height(42).Padding(4, 6).Gap(2).
				AlignItems(myui.Center)
			a.styleStagePill(rotBox, 21, roaming, rotBox.Hovered(), rotActive)
			rotBox.Children(func() {
				if qeDockPillSubBtn(c, "qe-btn-rot-ccw", IconRotateCCW, tr.RotateCCW, tr.RotateCCWTip, false).Clicked() {
					a.commitPendingText()
					a.recordEditSnapshot()
					a.rotateCCW()
				}
				if qeDockPillSubBtn(c, "qe-btn-rot-cw", IconRotate, tr.RotateCW, tr.RotateCWTip, false).Clicked() {
					a.commitPendingText()
					a.recordEditSnapshot()
					a.rotateCW()
				}
				myui.Box(c).Width(1).Height(16).Margin(0, 1).Background(ColorHairline)
				if qeDockPillSubBtn(c, "qe-btn-fliph", IconFlipH, tr.FlipH, tr.FlipH, a.Recipe.FlipH).Clicked() {
					a.commitPendingText()
					a.recordEditSnapshot()
					a.toggleFlipH()
				}
				if qeDockPillSubBtn(c, "qe-btn-flipv", IconFlipV, tr.FlipV, tr.FlipV, a.Recipe.FlipV).Clicked() {
					a.commitPendingText()
					a.recordEditSnapshot()
					a.toggleFlipV()
				}
			})
		})

		// Center bottom-anchored translucent Liquid Glass arc straighten dial (-15° ~ +15°)
		a.buildStraightenDial(c, stageW, roaming)

		// Right wing (exact symmetric wingW matching qe-dock-left!)
		myui.Row(c.Key("qe-dock-right")).
			Width(wingW).Shrink(0).Justify(myui.Start).
			Gap(8).AlignItems(myui.Center).Margin(0, 0, 14, 0).
			PassThrough().Children(func() {
			rstBtn := myui.Box(c.Key("qe-reset-crop")).
				Size(42, 42).Center().Shrink(0).
				Tooltip(tr.ResetCropBtn).
				Label(tr.ResetCropBtn)
			if canResetGeo {
				rstBtn.Cursor(myui.CursorPointer)
			}
			a.styleStagePill(rstBtn, 21, roaming, canResetGeo && rstBtn.Hovered(), false)
			rstIcoCol := ColorTextMuted
			if canResetGeo {
				rstIcoCol = ColorTextPrimary
			}
			rstBtn.Children(func() {
				myui.Icon(c, IconReset).Size(15, 15).TextColor(rstIcoCol)
			})
			if rstBtn.Clicked() && canResetGeo {
				a.commitPendingText()
				if hasCommittedGeo {
					a.recordEditSnapshot()
					a.Recipe.ResetGeometry()
					st.Viewport.Rotation90 = 0
					a.stage.lastRotation90 = 0
				}
				a.syncCropDraftFromRecipe()
				st.Viewport.Fit()
			}

			canApply := a.hasPendingCrop()
			applyBtn := myui.Row(c.Key("qe-btn-apply-crop")).
				Height(42).Padding(0, 14).Gap(6).
				AlignItems(myui.Center).
				Tooltip(tr.ApplyCropTip).
				Label(tr.ApplyCropBtn)
			if canApply {
				applyBtn.Cursor(myui.CursorPointer)
			}
			a.styleStagePill(applyBtn, 21, roaming, canApply && (applyBtn.Hovered() || applyBtn.Pressed()), canApply)
			applyIcoCol := ColorTextMuted
			applyTxtCol := ColorTextMuted
			if canApply {
				applyIcoCol = ColorAccentBright
				applyTxtCol = ColorTextPrimary
			}
			applyBtn.Children(func() {
				myui.Icon(c, IconCheck).Size(14, 14).TextColor(applyIcoCol).Shrink(0)
				myui.Text(c, tr.ApplyCropBtn).FontSize(12).FontWeight(600).TextColor(applyTxtCol).NoWrap().Shrink(0)
			})
			if canApply && applyBtn.Clicked() {
				a.applyCrop()
			}
		})
	})
}

func qeDockPillSubBtn(c *myui.Context, key string, ico *myui.SVG, label, tip string, active bool) myui.Element {
	btn := myui.Box(c.Key(key)).
		Size(30, 30).Center().
		Cursor(myui.CursorPointer).
		Tooltip(tip).
		Label(label)
	hovered := btn.Hovered()
	StyleMattePill(btn, 15, active, hovered)
	icoCol := myui.Hex("#F1F5F9")
	if active {
		icoCol = ColorAccentBright
	} else if hovered {
		icoCol = ColorTextPrimary
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(15, 15).TextColor(icoCol)
	})
	return btn
}

// buildQuickEditDrawerView renders the streamlined right editing sidebar with:
//   - Fixed top [ 调色 | 裁剪 | 标注 ] workspace switcher
//   - Contextual Adjust panel (Histogram + Presets + Light/Color Sliders) OR Crop sidebar (Aspect + Exact Size + Framing + Grid)
//   - Persistent bottom [Reset] [❐] [Save Ctrl+S] footer
func (a *AppUI) buildQuickEditDrawerView(c *myui.Context, _ float32) {
	st := a.State
	_, asset, _ := st.CurrentAsset()

	var fullOrientedW, fullOrientedH float64 = 1600, 1000
	if asset != nil {
		ew, eh := st.Viewport.EffectiveSize(float32(asset.Width), float32(asset.Height))
		fullOrientedW, fullOrientedH = float64(ew), float64(eh)
	}

	myui.Column(c.Key("qe-drawer-root")).
		Grow(1).Shrink(1).MinHeight(0).FillWidth().
		Children(func() {
			a.buildEditSidebarTabs(c)

			scrollKey := "qe-scroll-adjust"
			if st.CropActive {
				scrollKey = "qe-scroll-crop"
			}
			myui.Scroll(c.Key(scrollKey)).
				Grow(1).Shrink(1).MinHeight(0).FillWidth().
				Transition(myui.ElementTransition{
					Duration: 140 * time.Millisecond,
					Enter:    &myui.Motion{Y: 4, Opacity: 0},
				}).
				Children(func() {
					myui.Column(c).FillWidth().Padding(8, 16, 16, 16).Gap(16).Children(func() {
						if st.CropActive {
							a.buildCropDrawerBody(c, fullOrientedW, fullOrientedH)
						} else {
							if asset != nil {
								a.buildHistogramCard(c, asset, true)
							}
							a.buildAdjustmentsSection(c)
						}
					})
				})

			a.buildEditSidebarFooter(c)
		})
}

func (a *AppUI) buildCropDrawerBody(c *myui.Context, fullOrientedW, fullOrientedH float64) {
	a.buildAspectSection(c, fullOrientedW, fullOrientedH)

	myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

	a.buildExactCropSection(c, fullOrientedW, fullOrientedH)

	myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

	a.buildCropFramingSection(c)

	myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

	a.buildCropGridSection(c)
}

func (a *AppUI) buildAspectSection(c *myui.Context, imgW, imgH float64) {
	st := a.State
	tr := a.tr()

	base := a.Recipe.EffectiveCropBase()
	draft := a.effectiveDraftCrop()
	baseW := imgW * base.Width()
	baseH := imgH * base.Height()
	outW := max(int(math.Round(imgW*draft.Width())), 1)
	outH := max(int(math.Round(imgH*draft.Height())), 1)

	myui.Column(c.Key("qe-aspect-sec")).FillWidth().Gap(8).Children(func() {
		myui.Row(c).FillWidth().AlignItems(myui.Center).Gap(6).Children(func() {
			myui.Text(c, tr.AspectHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
			myui.Spacer(c)

			dimCol := ColorTextMuted
			if a.hasPendingCrop() || !draft.IsFull() {
				dimCol = ColorAccentBright
			}
			myui.Text(c, fmt.Sprintf(tr.CroppedSizeFmt, outW, outH)).
				FontSize(11.5).Font("monospace").FontFeatures("tnum").
				TextColor(dimCol).NoWrap().Shrink(0)

			swapBtn := myui.Box(c.Key("qe-swap-aspect")).Size(24, 24).Center().Cursor(myui.CursorPointer).Tooltip(tr.SwapAspectTip).Label(tr.SwapAspectTip)
			StyleMattePill(swapBtn, 6, false, swapBtn.Hovered())
			swapCol := ColorTextSecondary
			if swapBtn.Hovered() {
				swapCol = ColorTextPrimary
			}
			swapBtn.Children(func() { myui.Icon(c, IconSwapAspect).Size(13, 13).TextColor(swapCol) })
			if swapBtn.Clicked() {
				a.commitPendingText()
				st.SetEditTab(app.EditTabCrop)
				a.Recipe.SplitCompare = false
				if a.Recipe.Aspect == editor.AspectCustom && a.Recipe.CustomAspect > 0 {
					a.Recipe.CustomAspect = 1.0 / a.Recipe.CustomAspect
					fitted := editor.FitCropToAspect(baseW, baseH, a.Recipe.CustomAspect)
					a.setDraftCrop(base.SubCrop(fitted))
				} else {
					swapped := a.Recipe.Aspect.SwapOrientation()
					if swapped != a.Recipe.Aspect {
						a.Recipe.Aspect = swapped
						ratio := swapped.RatioFor(baseW, baseH)
						if swapped == editor.AspectOriginal && imgH > 0 {
							ratio = imgW / imgH
						}
						fitted := editor.FitCropToAspect(baseW, baseH, ratio)
						a.setDraftCrop(base.SubCrop(fitted))
					} else if baseW > 0 && baseH > 0 {
						curW := imgW * draft.Width()
						curH := imgH * draft.Height()
						if curW > 0 && curH > 0 {
							fitted := editor.FitCropToAspect(baseW, baseH, curH/curW)
							a.setDraftCrop(base.SubCrop(fitted))
						}
					}
				}
				a.cropUI.resetDrafts()
				st.Viewport.Fit()
			}
		})

		type aspectItem struct {
			preset editor.AspectPreset
			label  string
		}
		rows := [][]aspectItem{
			{
				{editor.AspectFree, tr.AspectFree},
				{editor.AspectOriginal, tr.AspectOrig},
				{editor.Aspect1x1, "1:1"},
				{editor.Aspect16x9, "16:9"},
			},
			{
				{editor.Aspect4x3, "4:3"},
				{editor.Aspect3x2, "3:2"},
				{editor.Aspect9x16, "9:16"},
				{editor.Aspect3x4, "3:4"},
			},
			{
				{editor.Aspect21x9, "21:9"},
				{editor.Aspect235, "2.35:1"},
				{editor.Aspect4x5, "4:5"},
				{editor.Aspect2x3, "2:3"},
			},
		}
		myui.Column(c.Key("aspect-segmented-grid")).FillWidth().Gap(4).Children(func() {
			for ri, items := range rows {
				track := myui.Row(c.Key(fmt.Sprintf("aspect-seg-%d", ri))).FillWidth().Padding(3).Gap(2)
				StyleSegmentedTrack(track, 9)
				track.Children(func() {
					for _, item := range items {
						item := item
						active := a.Recipe.Aspect == item.preset
						btn := myui.Box(c.Key("asp-"+item.label)).
							Grow(1).Height(26).Center().
							Cursor(myui.CursorPointer).
							Label(item.label)
						StyleMattePill(btn, 6, active, btn.Hovered())
						fg := ColorTextSecondary
						if active {
							fg = ColorTextPrimary
						}
						btn.Children(func() {
							myui.Text(c, item.label).FontSize(11).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
						})
						if btn.Clicked() {
							a.commitPendingText()
							st.CropActive = true
							st.AnnotateOpen = false
							a.Recipe.SplitCompare = false
							a.Recipe.Aspect = item.preset
							a.Recipe.CustomAspect = 0
							if item.preset != editor.AspectFree {
								ratio := item.preset.RatioFor(baseW, baseH)
								if item.preset == editor.AspectOriginal && imgH > 0 {
									ratio = imgW / imgH
								}
								fitted := editor.FitCropToAspect(baseW, baseH, ratio)
								a.setDraftCrop(base.SubCrop(fitted))
							}
							a.cropUI.resetDrafts()
							st.Viewport.Fit()
						}
					}
				})
			}
		})
	})
}

func (a *AppUI) buildExactCropSection(c *myui.Context, imgW, imgH float64) {
	st := a.State
	tr := a.tr()

	base := a.Recipe.EffectiveCropBase()
	draft := a.effectiveDraftCrop()
	outW := max(int(math.Round(imgW*draft.Width())), 1)
	outH := max(int(math.Round(imgH*draft.Height())), 1)

	if !a.cropUI.wFocused && !a.cropUI.hFocused &&
		(a.cropUI.wDraft == "" || a.cropUI.hDraft == "" || outW != a.cropUI.lastSyncOutW || outH != a.cropUI.lastSyncOutH) {
		a.cropUI.wDraft = strconv.Itoa(outW)
		a.cropUI.hDraft = strconv.Itoa(outH)
		a.cropUI.lastSyncOutW = outW
		a.cropUI.lastSyncOutH = outH
	}

	myui.Column(c.Key("qe-exact-crop-sec")).FillWidth().Gap(8).Children(func() {
		myui.Text(c, tr.ExactCropHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)

		var submittedW, submittedH, focusedW, focusedH bool
		var applyBtn myui.Element

		myui.Row(c.Key("qe-exact-row")).FillWidth().Gap(6).AlignItems(myui.Center).Children(func() {
			wBox := myui.Row(c.Key("qe-exact-wbox")).Grow(1).Height(32).Padding(0, 9).Gap(5).AlignItems(myui.Center)
			StyleMatteCard(wBox, 8)
			wBox.Children(func() {
				myui.Text(c, "W").FontSize(10.5).Font("monospace").FontWeight(600).TextColor(ColorTextMuted).NoWrap().Shrink(0)
				wInp := myui.TextInputBase(c.Key("qe-exact-w-px"), &a.cropUI.wDraft).
					Grow(1).FontSize(11.5).Font("monospace").
					Padding(0).
					Background(myui.Transparent).
					Border(0, myui.Transparent).
					FocusRingColor(myui.Transparent).
					TextColor(ColorTextPrimary).
					Label("Exact Width")
				submittedW = wInp.Submitted()
				focusedW = wInp.Focused()
			})

			myui.Text(c, "×").FontSize(11.5).Font("monospace").TextColor(ColorTextMuted).NoWrap().Shrink(0)

			hBox := myui.Row(c.Key("qe-exact-hbox")).Grow(1).Height(32).Padding(0, 9).Gap(5).AlignItems(myui.Center)
			StyleMatteCard(hBox, 8)
			hBox.Children(func() {
				myui.Text(c, "H").FontSize(10.5).Font("monospace").FontWeight(600).TextColor(ColorTextMuted).NoWrap().Shrink(0)
				hInp := myui.TextInputBase(c.Key("qe-exact-h-px"), &a.cropUI.hDraft).
					Grow(1).FontSize(11.5).Font("monospace").
					Padding(0).
					Background(myui.Transparent).
					Border(0, myui.Transparent).
					FocusRingColor(myui.Transparent).
					TextColor(ColorTextPrimary).
					Label("Exact Height")
				submittedH = hInp.Submitted()
				focusedH = hInp.Focused()
			})

			applyBtn = myui.Box(c.Key("qe-exact-apply")).
				Size(32, 32).Center().Shrink(0).
				Cursor(myui.CursorPointer).
				Tooltip(tr.ExactApplyTip).
				Label(tr.ExactApplyBtn)
			StyleSubtleBtn(applyBtn, 8, false, applyBtn.Hovered())
			applyBtn.Children(func() {
				myui.Icon(c, IconCheck).Size(14, 14).TextColor(ColorAccentBright)
			})
		})

		a.cropUI.wFocused = focusedW
		a.cropUI.hFocused = focusedH
		if applyBtn.Clicked() || submittedW || submittedH {
			tw, err1 := strconv.Atoi(strings.TrimSpace(a.cropUI.wDraft))
			th, err2 := strconv.Atoi(strings.TrimSpace(a.cropUI.hDraft))
			if err1 == nil && err2 == nil && tw >= 1 && th >= 1 && imgW > 0 && imgH > 0 {
				tw = min(tw, max(int(math.Round(imgW)), 1))
				th = min(th, max(int(math.Round(imgH)), 1))
				nw := clampF64(float64(tw)/imgW, 0.005, 1.0)
				nh := clampF64(float64(th)/imgH, 0.005, 1.0)
				cx := (draft.Left + draft.Right) * 0.5
				cy := (draft.Top + draft.Bottom) * 0.5
				nl := clampF64(cx-nw*0.5, 0, 1.0-nw)
				nt := clampF64(cy-nh*0.5, 0, 1.0-nh)
				next := editor.CropRect{Left: nl, Top: nt, Right: nl + nw, Bottom: nt + nh}
				next.Clamp()

				a.Recipe.Aspect = editor.AspectFree
				a.Recipe.CustomAspect = 0
				if next.Left < base.Left-0.001 || next.Top < base.Top-0.001 || next.Right > base.Right+0.001 || next.Bottom > base.Bottom+0.001 {
					a.Recipe.CropBase = editor.FullCrop()
				}
				a.setDraftCrop(next)
				a.cropUI.lastSyncOutW = tw
				a.cropUI.lastSyncOutH = th
				a.cropUI.wDraft = strconv.Itoa(tw)
				a.cropUI.hDraft = strconv.Itoa(th)
				a.cropUI.wFocused = false
				a.cropUI.hFocused = false
				st.Viewport.Fit()
			}
		}
	})
}

func (a *AppUI) buildCropFramingSection(c *myui.Context) {
	st := a.State
	tr := a.tr()

	base := a.Recipe.EffectiveCropBase()
	draft := a.effectiveDraftCrop()
	local := base.Relativize(draft)
	canMove := !local.IsFull()
	canExpand := !base.IsFull()

	cropActionBtn := func(key string, ico *myui.SVG, label, tip string, enabled, accent bool) bool {
		btn := myui.Row(c.Key(key)).
			Grow(1).Height(32).Padding(0, 8).Gap(6).
			AlignItems(myui.Center).Justify(myui.Center).
			Tooltip(tip).
			Label(label)
		hov := enabled && btn.Hovered()
		if enabled {
			btn.Cursor(myui.CursorPointer)
			StyleSubtleBtn(btn, 8, accent, hov)
		} else {
			StyleMatteCard(btn, 8)
		}
		txtCol := ColorTextMuted
		icoCol := ColorTextMuted
		if enabled {
			txtCol = ColorTextPrimary
			icoCol = ColorTextSecondary
			if accent {
				icoCol = ColorAccentBright
			} else if hov {
				icoCol = ColorTextPrimary
			}
		}
		btn.Children(func() {
			myui.Icon(c, ico).Size(13, 13).TextColor(icoCol).Shrink(0)
			myui.Text(c, label).FontSize(11).FontWeight(500).TextColor(txtCol).SingleLine().MinWidth(0)
		})
		return enabled && btn.Clicked()
	}

	myui.Column(c.Key("qe-framing-sec")).FillWidth().Gap(8).Children(func() {
		myui.Text(c, tr.CropAlignHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)

		myui.Column(c.Key("qe-framing-grid")).FillWidth().Gap(6).Children(func() {
			myui.Row(c.Key("qe-framing-r1")).FillWidth().Gap(6).Children(func() {
				if cropActionBtn("qe-align-center", IconAlignCenter, tr.CropCenterBtn, tr.CropCenterBtn, canMove, false) {
					tl := 0.5 * (1.0 - local.Width())
					tt := 0.5 * (1.0 - local.Height())
					a.setDraftCrop(base.SubCrop(editor.CropRect{
						Left:   tl,
						Top:    tt,
						Right:  tl + local.Width(),
						Bottom: tt + local.Height(),
					}))
					st.Viewport.Fit()
				}
				if cropActionBtn("qe-fill-canvas", IconFullscreen, tr.CropFillCanvasBtn, tr.CropFillCanvasBtn, canMove, false) {
					a.Recipe.Aspect = editor.AspectFree
					a.Recipe.CustomAspect = 0
					a.setDraftCrop(base)
					st.Viewport.Fit()
				}
			})

			myui.Row(c.Key("qe-framing-r2")).FillWidth().Gap(6).Children(func() {
				if cropActionBtn("qe-expand-crop-base", IconImageFrame, tr.ExpandFullCropBtn, tr.ExpandFullCropTip, canExpand, false) {
					a.Recipe.ExpandCropBaseToFull()
					a.setDraftCrop(draft)
					st.Viewport.Fit()
				}
			})
		})
	})
}

func (a *AppUI) buildCropGridSection(c *myui.Context) {
	tr := a.tr()

	myui.Column(c.Key("qe-grid-sec")).FillWidth().Gap(8).Children(func() {
		myui.Text(c, tr.CropGridLabel).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)
		track := myui.Row(c.Key("qe-grid-track")).FillWidth().Padding(3).Gap(2)
		StyleSegmentedTrack(track, 9)
		track.Children(func() {
			grids := []struct {
				m   uint8
				lbl string
			}{
				{0, tr.GridThirds},
				{1, tr.GridGolden},
				{2, tr.GridDiag},
				{3, tr.GridCenter},
				{4, tr.GridNone},
			}
			for _, g := range grids {
				g := g
				act := a.cropUI.gridMode == g.m
				b := myui.Box(c.Key(fmt.Sprintf("qe-grid-%d", g.m))).Grow(1).Height(26).Center().Cursor(myui.CursorPointer).Label(g.lbl)
				StyleMattePill(b, 6, act, b.Hovered())
				fg := ColorTextSecondary
				if act {
					fg = ColorTextPrimary
				}
				b.Children(func() {
					myui.Text(c, g.lbl).FontSize(11).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
				})
				if b.Clicked() {
					a.cropUI.gridMode = g.m
				}
			}
		})
	})
}

func (a *AppUI) buildAdjustmentsSection(c *myui.Context) {
	tr := a.tr()

	myui.Column(c.Key("qe-adjust-sec")).FillWidth().Gap(12).Children(func() {
		myui.Text(c, tr.AdjustHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)

		// 6 Curated Film Look Presets arranged cleanly in 2 balanced 3-pill rows
		type filmItem struct {
			p   editor.FilmPreset
			key string
			lbl string
		}
		presetRows := [][]filmItem{
			{
				{editor.FilmOriginal, "none", tr.PresetOrig},
				{editor.FilmVivid, "vivid", tr.PresetVivid},
				{editor.FilmGolden, "warm", tr.PresetWarm},
			},
			{
				{editor.FilmNordic, "cool", tr.PresetCool},
				{editor.FilmSilverBW, "mono", tr.PresetMono},
				{editor.FilmPunchy, "punch", tr.PresetPunch},
			},
		}
		myui.Column(c.Key("film-preset-grid")).FillWidth().Gap(4).Children(func() {
			for ri, rowItems := range presetRows {
				presetTrack := myui.Row(c.Key(fmt.Sprintf("film-preset-bar-%d", ri))).FillWidth().Padding(3).Gap(2)
				StyleSegmentedTrack(presetTrack, 9)
				presetTrack.Children(func() {
					for _, fp := range rowItems {
						fp := fp
						active := a.isPresetActive(fp.p)
						b := myui.Box(c.Key("preset-"+fp.key)).
							Grow(1).Height(25).Center().
							Cursor(myui.CursorPointer).
							Label(fp.lbl)
						StyleMattePill(b, 6, active, b.Hovered())
						fg := ColorTextSecondary
						if active {
							fg = ColorTextPrimary
						}
						b.Children(func() {
							myui.Text(c, fp.lbl).FontSize(11).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
						})
						if b.Clicked() {
							a.recordEditSnapshot()
							a.Recipe.ApplyPreset(fp.p)
						}
					}
				})
			}
		})

		fmtEV := func(v float64) string {
			if math.Abs(v) < 0.02 {
				return "0.0"
			}
			if v > 0 {
				return fmt.Sprintf("+%.2f", v)
			}
			return fmt.Sprintf("%.2f", v)
		}
		fmtInt := func(v float64) string {
			iv := int(math.Round(v))
			if iv > 0 {
				return fmt.Sprintf("+%d", iv)
			}
			return fmt.Sprintf("%d", iv)
		}

		// Light Group
		myui.Text(c, tr.LightGroupHeading).FontSize(10.5).FontWeight(600).TextColor(ColorTextMuted)
		a.darkroomSlider(c, "sl-exposure", tr.Exposure, tr.SliderResetTip, &a.Recipe.Exposure, -2.0, 2.0, fmtEV)
		a.darkroomSlider(c, "sl-contrast", tr.Contrast, tr.SliderResetTip, &a.Recipe.Contrast, -50, 50, fmtInt)
		a.darkroomSlider(c, "sl-highlights", tr.Highlights, tr.SliderResetTip, &a.Recipe.Highlights, -50, 50, fmtInt)
		a.darkroomSlider(c, "sl-shadows", tr.Shadows, tr.SliderResetTip, &a.Recipe.Shadows, -50, 50, fmtInt)

		myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

		// Color Group
		myui.Text(c, tr.ColorGroupHeading).FontSize(10.5).FontWeight(600).TextColor(ColorTextMuted)
		a.darkroomSlider(c, "sl-warmth", tr.Warmth, tr.SliderResetTip, &a.Recipe.Warmth, -50, 50, fmtInt)
		a.darkroomSlider(c, "sl-tint", tr.Tint, tr.SliderResetTip, &a.Recipe.Tint, -50, 50, fmtInt)
		a.darkroomSlider(c, "sl-vibrance", tr.Vibrance, tr.SliderResetTip, &a.Recipe.Vibrance, -50, 50, fmtInt)
		a.darkroomSlider(c, "sl-saturation", tr.Saturation, tr.SliderResetTip, &a.Recipe.Saturation, -50, 50, fmtInt)

		myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

		// Optics Group
		myui.Text(c, tr.OpticsGroupHeading).FontSize(10.5).FontWeight(600).TextColor(ColorTextMuted)
		a.darkroomSlider(c, "sl-vignette", tr.Vignette, tr.SliderResetTip, &a.Recipe.Vignette, -50, 50, fmtInt)
	})
}

func (a *AppUI) isPresetActive(p editor.FilmPreset) bool {
	ref := editor.NewRecipe()
	ref.ApplyPreset(p)
	const eps = 0.05
	return math.Abs(a.Recipe.Exposure-ref.Exposure) < eps &&
		math.Abs(a.Recipe.Contrast-ref.Contrast) < 0.5 &&
		math.Abs(a.Recipe.Highlights-ref.Highlights) < 0.5 &&
		math.Abs(a.Recipe.Shadows-ref.Shadows) < 0.5 &&
		math.Abs(a.Recipe.Warmth-ref.Warmth) < 0.5 &&
		math.Abs(a.Recipe.Tint-ref.Tint) < 0.5 &&
		math.Abs(a.Recipe.Vibrance-ref.Vibrance) < 0.5 &&
		math.Abs(a.Recipe.Saturation-ref.Saturation) < 0.5 &&
		math.Abs(a.Recipe.Vignette-ref.Vignette) < 0.5
}

func (a *AppUI) darkroomSlider(c *myui.Context, key, label, resetTip string, value *float64, lo, hi float64, format func(float64) string) {
	col := myui.Column(c.Key(key)).FillWidth().Gap(4)
	nonZero := math.Abs(*value) > (hi-lo)*0.005

	col.Children(func() {
		hdr := myui.Row(c.Key(key + "-hdr")).FillWidth().AlignItems(myui.Center).Gap(5)
		hdr.Children(func() {
			myui.Text(c, label).FontSize(12).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
			myui.Spacer(c)
			valColor := ColorTextMuted
			if nonZero {
				valColor = ColorAccentBright
			}
			myui.Text(c, format(*value)).FontSize(11.5).Font("monospace").FontFeatures("tnum").TextColor(valColor).NoWrap().Shrink(0)

			if nonZero {
				rst := myui.Box(c.Key(key + "-rst")).
					Size(16, 16).Radius(8).Center().
					Cursor(myui.CursorPointer).
					Tooltip(resetTip)
				if rst.Hovered() {
					rst.Background(ColorPillHover)
				}
				rst.Children(func() {
					myui.Icon(c, IconReset).Size(10, 10).TextColor(ColorTextSecondary)
				})
				if rst.Clicked() {
					a.recordEditSnapshot()
					*value = 0
				}
			}
		})
		if hdr.DoubleClicked() && nonZero {
			a.recordEditSnapshot()
			*value = 0
		}

		prevVal := *value
		sl := myui.SliderBase(c.Key(key+"-base"), value, lo, hi).
			FillWidth().Height(20).Padding(0, 6).
			Cursor(myui.CursorPointer).
			Label(label)
		if sl.Pressed() {
			if a.activeSliderDrag != key {
				// Record snapshot with value prior to this frame's slider drag mutation
				cur := *value
				*value = prevVal
				a.recordEditSnapshot()
				*value = cur
				a.activeSliderDrag = key
			}
		} else if a.activeSliderDrag == key {
			a.activeSliderDrag = ""
			a.pruneNoopTopSnapshot()
		}
		if sl.DoubleClicked() && math.Abs(*value) > (hi-lo)*0.001 {
			a.recordEditSnapshot()
			*value = 0
		}
		sl.HandleInput(func(ev myui.InputEvent) bool {
			if ev.Kind == myui.InputScroll {
				ev = a.normalizeScroll(ev)
				// 2% of the range per wheel notch; proportional to travel for a touchpad.
				f := preciseSliderFactor(ev, dominantScroll(ev, -1))
				if f == 0 {
					return true
				}
				a.recordEditSnapshot()
				step := (hi - lo) * 0.02
				*value = clampF64(*value-step*f, lo, hi)
				return true
			}
			return false
		})

		hovered := sl.Hovered() || sl.Pressed()
		sl.Draw(func(p *myui.Painter, r myui.Rect) {
			midY := r.Y + r.H/2
			trackH := float32(3.0)
			pad := float32(6)
			trackW := max(r.W-2*pad, 1)
			trackX := r.X + pad

			p.Fill(myui.Rect{X: trackX, Y: midY - trackH/2, W: trackW, H: trackH}, myui.RGBA(255, 255, 255, 0.12), trackH/2)

			zeroT := float32((0 - lo) / (hi - lo))
			zeroX := trackX + zeroT*trackW
			p.Fill(myui.Rect{X: zeroX - 0.75, Y: midY - 4, W: 1.5, H: 8}, myui.RGBA(255, 255, 255, 0.28), 0.75)

			valT := float32((*value - lo) / (hi - lo))
			thumbX := trackX + valT*trackW
			fillLeft := min(zeroX, thumbX)
			fillRight := max(zeroX, thumbX)
			if fillRight-fillLeft > 0.5 {
				p.Fill(myui.Rect{X: fillLeft, Y: midY - trackH/2, W: fillRight - fillLeft, H: trackH}, ColorAccentCyan, trackH/2)
			}

			knobR := float32(6.0)
			if hovered {
				knobR = 7.0
			}
			p.Fill(myui.Rect{X: thumbX - knobR, Y: midY - knobR, W: knobR * 2, H: knobR * 2}, ColorTextPrimary, knobR)
			p.Stroke(myui.Rect{X: thumbX - knobR, Y: midY - knobR, W: knobR * 2, H: knobR * 2}, myui.RGBA(0, 0, 0, 0.35), knobR, 1)
		})
	})
}

// buildQuickEditStageOverlay mounts the clean non-overlapping stage layers:
//   - Crop 9-zone cursor-aware interactive overlay (when ModeQuickEdit && CropActive && !AnnotateOpen)
//   - Vector/Step/Text/Mosaic Annotation layer (interactive when ModeQuickEdit && AnnotateOpen, read-only otherwise)
//   - Split Compare draggable curtain (always mounted on top when SplitCompare is active)
func (a *AppUI) buildQuickEditStageOverlay(c *myui.Context, stageW, stageH float32, dst myui.Rect, asset *decoder.Asset) {
	if asset == nil || dst.W <= 2 || dst.H <= 2 {
		a.cropDrag.handle = ""
		return
	}
	if a.State.Mode == app.ModeAnnotate {
		a.cropDrag.handle = ""
		if a.buildAnnotateStage != nil {
			a.buildAnnotateStage(c, dst, asset)
		}
		return
	}
	if a.State.Mode != app.ModeQuickEdit {
		a.cropDrag.handle = ""
		if a.buildAnnotateStage != nil && len(a.Annotations.Items) > 0 {
			a.buildAnnotateStage(c, dst, asset)
		}
		return
	}

	if a.CompareHoldActive {
		a.cropDrag.handle = ""
	}
	if a.Recipe.SplitCompare && !a.CompareHoldActive {
		a.State.CropActive = false
	}
	if !a.State.CropActive && a.cropDrag.handle != "split" {
		a.cropDrag.handle = ""
	}
	if !a.Recipe.SplitCompare && a.cropDrag.handle == "split" {
		a.cropDrag.handle = ""
	}
	if a.State.CropActive && !a.Recipe.SplitCompare && !a.CompareHoldActive {
		a.buildCropInteractiveOverlay(c, dst, asset)
	}

	if a.buildAnnotateStage != nil {
		a.buildAnnotateStage(c, dst, asset)
	}

	if a.Recipe.SplitCompare && !a.CompareHoldActive {
		a.buildSplitCompareOverlay(c, dst)
	}
}

func cursorForCropHandle(part string) myui.Cursor {
	switch part {
	case "tl", "br":
		return myui.CursorResizeNWSE
	case "tr", "bl":
		return myui.CursorResizeNESW
	case "l", "r":
		return myui.CursorResizeEW
	case "t", "b":
		return myui.CursorResizeNS
	case "move":
		return myui.CursorMove
	default:
		return myui.CursorDefault
	}
}

// buildCropInteractiveOverlay renders the crop mask, rule-of-thirds grid, and 8 visual handles,
// AND mounts 9 dedicated declarative child hit-target Boxes so MyGo's native hit-tester switches
// OS mouse cursors (NWSE / NESW / EW / NS / Move) instantaneously on hover and drag!
func (a *AppUI) buildCropInteractiveOverlay(c *myui.Context, dst myui.Rect, asset *decoder.Asset) {
	base := a.Recipe.EffectiveCropBase()
	draft := a.effectiveDraftCrop()
	cr := base.Relativize(draft)
	cx0 := dst.X + float32(cr.Left)*dst.W
	cy0 := dst.Y + float32(cr.Top)*dst.H
	cx1 := dst.X + float32(cr.Right)*dst.W
	cy1 := dst.Y + float32(cr.Bottom)*dst.H
	cw := max(cx1-cx0, 4)
	ch := max(cy1-cy0, 4)

	ew, eh := a.State.Viewport.EffectiveSize(float32(asset.Width), float32(asset.Height))
	baseW := float64(ew) * base.Width()
	baseH := float64(eh) * base.Height()
	targetRatio := a.Recipe.EffectiveAspectRatio(baseW, baseH, float64(ew), float64(eh))

	// Visual layer (PassThrough so non-handle areas let wheel zoom pass to canvas!)
	cropLayer := myui.Box(c.Key("crop-overlay")).Absolute().Fill().PassThrough()

	applyCropDrag := func(winX, winY float32) {
		dx := float64(winX-a.cropDrag.startX) / float64(max(dst.W, 1))
		dy := float64(winY-a.cropDrag.startY) / float64(max(dst.H, 1))
		next := a.cropDrag.startCrop
		switch a.cropDrag.handle {
		case "tl":
			next.Left += dx
			next.Top += dy
		case "tr":
			next.Right += dx
			next.Top += dy
		case "bl":
			next.Left += dx
			next.Bottom += dy
		case "br":
			next.Right += dx
			next.Bottom += dy
		case "l":
			next.Left += dx
		case "r":
			next.Right += dx
		case "t":
			next.Top += dy
		case "b":
			next.Bottom += dy
		case "move":
			w, h := next.Width(), next.Height()
			nl := clampF64(next.Left+dx, 0, 1-w)
			nt := clampF64(next.Top+dy, 0, 1-h)
			a.setDraftCrop(base.SubCrop(editor.CropRect{Left: nl, Top: nt, Right: nl + w, Bottom: nt + h}))
			return
		}
		constrained := editor.ConstrainCropResize(next, a.cropDrag.handle, float64(dst.W), float64(dst.H), targetRatio)
		a.setDraftCrop(base.SubCrop(constrained))
	}

	// Mount 9 dedicated cursor-aware hit zones (clamped inside interactive stage band so zoomed crop handles
	// never steal pointer clicks from the top bar or bottom dial dock!)
	minStageY := float32(52)
	maxStageY := max(a.State.StageH-90, minStageY+20)
	maxStageX := max(a.State.StageW, 120)
	mountZone := func(part string, x, y, w, h float32) {
		isActive := a.cropDrag.handle == part
		origX, origY := x, y
		x0 := clamp32F(x, 0, maxStageX)
		y0 := clamp32F(y, minStageY, maxStageY)
		x1 := clamp32F(x+w, 0, maxStageX)
		y1 := clamp32F(y+h, minStageY, maxStageY)
		w, h = x1-x0, y1-y0
		if w <= 1 || h <= 1 {
			if !isActive {
				return
			}
			if x0 > maxStageX-2 {
				x0 = maxStageX - 2
			}
			if y0 > maxStageY-2 {
				y0 = maxStageY - 2
			}
			w = max(w, 2)
			h = max(h, 2)
		}
		_ = origX
		_ = origY
		cur := cursorForCropHandle(part)
		zone := myui.Box(c.Key("crop-hit-" + part)).
			Absolute().Left(x0).Top(y0).Size(w, h).
			Cursor(cur)
		zone.HandleInput(func(ev myui.InputEvent) bool {
			switch ev.Kind {
			case myui.InputPointerDown:
				if ev.Button == 0 {
					a.cropDrag.handle = part
					a.cropDrag.startX = x0 + ev.X
					a.cropDrag.startY = y0 + ev.Y
					a.cropDrag.startCrop = base.Relativize(a.effectiveDraftCrop())
					return true
				}
			case myui.InputPointerMove:
				if a.cropDrag.handle == part {
					if ev.Button < 0 {
						a.cropDrag.handle = ""
						return false
					}
					applyCropDrag(x0+ev.X, y0+ev.Y)
					return true
				}
			case myui.InputPointerUp:
				if a.cropDrag.handle == part {
					a.cropDrag.handle = ""
					return true
				}
			}
			return false
		})
	}

	cropLayer.Children(func() {
		const cornerSz = float32(28)
		const halfCorner = cornerSz * 0.5
		const edgeThick = float32(18)
		const halfEdge = edgeThick * 0.5

		// 1. Interior move zone (active whenever cropped smaller than full frame)
		if !cr.IsFull() && ((cw > 32 && ch > 32) || a.cropDrag.handle == "move") {
			mountZone("move", cx0+12, cy0+12, max(cw-24, 4), max(ch-24, 4))
		}
		// 2. Four edge resize bars
		if cw > cornerSz || a.cropDrag.handle == "t" {
			mountZone("t", cx0+halfCorner, cy0-halfEdge, max(cw-cornerSz, 4), edgeThick)
		}
		if cw > cornerSz || a.cropDrag.handle == "b" {
			mountZone("b", cx0+halfCorner, cy1-halfEdge, max(cw-cornerSz, 4), edgeThick)
		}
		if ch > cornerSz || a.cropDrag.handle == "l" {
			mountZone("l", cx0-halfEdge, cy0+halfCorner, edgeThick, max(ch-cornerSz, 4))
		}
		if ch > cornerSz || a.cropDrag.handle == "r" {
			mountZone("r", cx1-halfEdge, cy0+halfCorner, edgeThick, max(ch-cornerSz, 4))
		}
		// 3. Four corner L-bracket boxes (highest z-priority)
		mountZone("tl", cx0-halfCorner, cy0-halfCorner, cornerSz, cornerSz)
		mountZone("tr", cx1-halfCorner, cy0-halfCorner, cornerSz, cornerSz)
		mountZone("bl", cx0-halfCorner, cy1-halfCorner, cornerSz, cornerSz)
		mountZone("br", cx1-halfCorner, cy1-halfCorner, cornerSz, cornerSz)
	})

	cropLayer.Draw(func(p *myui.Painter, r myui.Rect) {
		p.Clip(r, 0, func() {
			x0, y0 := r.X+cx0, r.Y+cy0
			x1, y1 := r.X+cx1, r.Y+cy1
			dx0, dy0 := r.X+dst.X, r.Y+dst.Y
			dx1, dy1 := dx0+dst.W, dy0+dst.H

		// Dimmed outer crop mask
		if y0 > dy0 {
			p.Fill(myui.Rect{X: dx0, Y: dy0, W: dst.W, H: y0 - dy0}, ColorCropMask, 0)
		}
		if dy1 > y1 {
			p.Fill(myui.Rect{X: dx0, Y: y1, W: dst.W, H: dy1 - y1}, ColorCropMask, 0)
		}
		if x0 > dx0 {
			p.Fill(myui.Rect{X: dx0, Y: y0, W: x0 - dx0, H: y1 - y0}, ColorCropMask, 0)
		}
		if dx1 > x1 {
			p.Fill(myui.Rect{X: x1, Y: y0, W: dx1 - x1, H: y1 - y0}, ColorCropMask, 0)
		}

		// Crisp perimeter + selectable viewfinder composition guide lines
		p.Stroke(myui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, myui.RGBA(255, 255, 255, 0.45), 0, 1)
		gridAlpha := float32(0.18)
		if (a.cropDrag.handle != "" && a.cropDrag.handle != "split") || a.dial.dragging {
			gridAlpha = 0.34
		}
		gridCol := myui.RGBA(255, 255, 255, gridAlpha)
		switch a.cropUI.gridMode {
		case 0: // Rule of thirds
			p.Line(x0+cw/3, y0, x0+cw/3, y1, 1, gridCol)
			p.Line(x0+2*cw/3, y0, x0+2*cw/3, y1, 1, gridCol)
			p.Line(x0, y0+ch/3, x1, y0+ch/3, 1, gridCol)
			p.Line(x0, y0+2*ch/3, x1, y0+2*ch/3, 1, gridCol)
		case 1: // Golden ratio (phi ~ 0.382 / 0.618)
			const phi1, phi2 = float32(0.381966), float32(0.618034)
			p.Line(x0+cw*phi1, y0, x0+cw*phi1, y1, 1, gridCol)
			p.Line(x0+cw*phi2, y0, x0+cw*phi2, y1, 1, gridCol)
			p.Line(x0, y0+ch*phi1, x1, y0+ch*phi1, 1, gridCol)
			p.Line(x0, y0+ch*phi2, x1, y0+ch*phi2, 1, gridCol)
		case 2: // Diagonals
			p.Line(x0, y0, x1, y1, 1, gridCol)
			p.Line(x0, y1, x1, y0, 1, gridCol)
		case 3: // Center crosshair + reticle
			mx, my := (x0+x1)*0.5, (y0+y1)*0.5
			p.Line(mx, y0, mx, y1, 1, gridCol)
			p.Line(x0, my, x1, my, 1, gridCol)
			p.Stroke(myui.Rect{X: mx - 6, Y: my - 6, W: 12, H: 12}, gridCol, 6, 1)
		}

		// 4 Corner L-brackets + 4 Edge Midpoint Handles
		arm := min(float32(20), min(cw/3, ch/3))
		bw := float32(3.0)
		tl := (&myui.Path{}).MoveTo(x0, y0+arm).LineTo(x0, y0).LineTo(x0+arm, y0).Cap(myui.SquareCap).Join(myui.MiterJoin)
		trp := (&myui.Path{}).MoveTo(x1-arm, y0).LineTo(x1, y0).LineTo(x1, y0+arm).Cap(myui.SquareCap).Join(myui.MiterJoin)
		bl := (&myui.Path{}).MoveTo(x0, y1-arm).LineTo(x0, y1).LineTo(x0+arm, y1).Cap(myui.SquareCap).Join(myui.MiterJoin)
		br := (&myui.Path{}).MoveTo(x1-arm, y1).LineTo(x1, y1).LineTo(x1, y1-arm).Cap(myui.SquareCap).Join(myui.MiterJoin)
		p.StrokePath(tl, bw, ColorCropBorder)
		p.StrokePath(trp, bw, ColorCropBorder)
		p.StrokePath(bl, bw, ColorCropBorder)
		p.StrokePath(br, bw, ColorCropBorder)

		if cw > 76 {
			mx := (x0 + x1) * 0.5
			p.Fill(myui.Rect{X: mx - 11, Y: y0 - 2, W: 22, H: 4}, ColorCropBorder, 2)
			p.Fill(myui.Rect{X: mx - 11, Y: y1 - 2, W: 22, H: 4}, ColorCropBorder, 2)
		}
		if ch > 76 {
			my := (y0 + y1) * 0.5
			p.Fill(myui.Rect{X: x0 - 2, Y: my - 11, W: 4, H: 22}, ColorCropBorder, 2)
			p.Fill(myui.Rect{X: x1 - 2, Y: my - 11, W: 4, H: 22}, ColorCropBorder, 2)
		}

		// Compact resolution pill badge inside top-left of crop box when actively cropped
		if (!cr.IsFull() || !base.IsFull()) && cw > 110 && ch > 44 {
			outW := max(int(math.Round(float64(ew)*draft.Width())), 1)
			outH := max(int(math.Round(float64(eh)*draft.Height())), 1)
			txt := fmt.Sprintf("%d × %d", outW, outH)
			sp := myui.Span{Text: txt, Size: 10.5, Weight: 600, Color: ColorTextPrimary, Font: "monospace"}
			tw, th := p.MeasureText(0, sp)
			br := myui.Rect{X: x0 + 8, Y: y0 + 8, W: tw + 14, H: th + 6}
			p.Fill(br, myui.RGBA(16, 18, 24, 0.80), br.H/2)
			p.Stroke(br, ColorPillBorder, br.H/2, 1)
			p.RichText(br.X+7, br.Y+3, 0, sp)
		}
		})
	})
}

func (a *AppUI) buildSplitCompareOverlay(c *myui.Context, dst myui.Rect) {
	splitX := dst.X + dst.W*float32(a.Recipe.SplitPos)
	overlay := myui.Box(c.Key("split-overlay")).Absolute().Fill().Cursor(myui.CursorResizeEW)
	overlay.HitTest(func(x, y float32, r myui.Rect) bool {
		if a.cropDrag.handle == "split" {
			return true
		}
		inPhoto := x >= r.X+dst.X && x <= r.X+dst.X+dst.W && y >= r.Y+dst.Y && y <= r.Y+dst.Y+dst.H
		if !inPhoto {
			return false
		}
		// When Annotate is also open, capture ±22 DIP around the curtain handle so canvas drawing still works;
		// otherwise allow clicking/dragging anywhere across the photo to scrub the split curtain effortlessly!
		if a.State.AnnotateOpen {
			return math.Abs(float64(x-(r.X+splitX))) <= 22
		}
		return true
	})
	overlay.HandleInput(func(ev myui.InputEvent) bool {
		switch ev.Kind {
		case myui.InputPointerDown:
			if ev.Button == 0 {
				a.cropDrag.handle = "split"
				ratio := float64((ev.X - dst.X) / max(dst.W, 1))
				a.Recipe.SplitPos = clampF64(ratio, 0.05, 0.95)
				return true
			}
		case myui.InputPointerMove:
			if a.cropDrag.handle == "split" {
				if ev.Button < 0 {
					a.cropDrag.handle = ""
					return false
				}
				ratio := float64((ev.X - dst.X) / max(dst.W, 1))
				a.Recipe.SplitPos = clampF64(ratio, 0.05, 0.95)
				return true
			}
		case myui.InputPointerUp:
			if a.cropDrag.handle == "split" {
				a.cropDrag.handle = ""
				return true
			}
		}
		return false
	})
	overlay.Draw(func(p *myui.Painter, r myui.Rect) {
		x := r.X + splitX
		p.Line(x, r.Y+dst.Y, x, r.Y+dst.Y+dst.H, 1.5, myui.RGBA(255, 255, 255, 0.88))
		hy := r.Y + dst.Y + dst.H/2
		p.Fill(myui.Rect{X: x - 16, Y: hy - 16, W: 32, H: 32}, myui.RGBA(20, 22, 28, 0.90), 16)
		p.Stroke(myui.Rect{X: x - 16, Y: hy - 16, W: 32, H: 32}, myui.RGBA(255, 255, 255, 0.35), 16, 1.2)
		leftChev := (&myui.Path{}).MoveTo(x-3, hy-4).LineTo(x-7.5, hy).LineTo(x-3, hy+4).Cap(myui.RoundCap).Join(myui.RoundJoin)
		rightChev := (&myui.Path{}).MoveTo(x+3, hy-4).LineTo(x+7.5, hy).LineTo(x+3, hy+4).Cap(myui.RoundCap).Join(myui.RoundJoin)
		p.StrokePath(leftChev, 1.5, ColorTextPrimary)
		p.StrokePath(rightChev, 1.5, ColorTextPrimary)

		drawBadge := func(bx, by float32, text string, accent bool) {
			fg := ColorTextPrimary
			if accent {
				fg = ColorAccentBright
			}
			sp := myui.Span{Text: text, Size: 10.5, Weight: 600, Color: fg}
			tw, th := p.MeasureText(0, sp)
			rect := myui.Rect{X: bx, Y: by, W: tw + 14, H: th + 8}
			p.Fill(rect, myui.RGBA(16, 18, 24, 0.80), rect.H/2)
			p.Stroke(rect, ColorPillBorder, rect.H/2, 1)
			p.RichText(bx+7, by+4, 0, sp)
		}
		tr := a.tr()
		if splitX-dst.X > 76 {
			drawBadge(r.X+dst.X+10, r.Y+dst.Y+10, tr.OriginalBadge, false)
		}
		if (dst.X+dst.W)-splitX > 76 {
			sp := myui.Span{Text: tr.EditedBadgeShort, Size: 10.5, Weight: 600, Color: ColorAccentBright}
			tw, _ := p.MeasureText(0, sp)
			drawBadge(r.X+dst.X+dst.W-tw-24, r.Y+dst.Y+10, tr.EditedBadgeShort, true)
		}
	})
}

func dist2D(x0, y0, x1, y1 float32) float32 {
	return float32(math.Hypot(float64(x0-x1), float64(y0-y1)))
}
