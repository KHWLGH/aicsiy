package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

// CropUIState stores transient Crop sidebar, straighten ruler & pending crop box state.
type CropUIState struct {
	draftValid      bool
	draftCrop       editor.CropRect
	wDraft          string
	hDraft          string
	lastSyncOutW    int
	lastSyncOutH    int
	wFocused        bool
	hFocused        bool
	lockExactAspect bool
	customWDraft    string
	customHDraft    string
	customWFocused  bool
	customHFocused  bool
	gridMode        uint8 // 0=Thirds, 1=Golden, 2=Spiral, 3=Diagonal, 4=CenterCross, 5=None
	spiralFlip      uint8 // 0..3 quadrant orientation (Shift+O)
	resizeExpanded  bool

	rulerActive   bool
	rulerDragging bool
	rulerX0       float32
	rulerY0       float32
	rulerX1       float32
	rulerY1       float32
}

func (s *CropUIState) resetDrafts() {
	s.wDraft = ""
	s.hDraft = ""
	s.lastSyncOutW = 0
	s.lastSyncOutH = 0
	s.wFocused = false
	s.hFocused = false
}

// CropDragState tracks active dragging of crop handles, outer-corner freehand rotation, or split curtain.
type CropDragState struct {
	handle     string // "", "tl", "tr", "bl", "br", "l", "r", "t", "b", "move", "rot", "split"
	startX     float32
	startY     float32
	startCrop  editor.CropRect
	startSplit float64
	startAngle float64
	startRad   float64
}

// toggleAutoEnhance analyzes the active image's luminance percentiles & neutral cast in <1ms,
// writing balanced non-destructive sliders into Recipe (or restoring pre-Auto sliders when clicked again).
func (a *AppUI) toggleAutoEnhance(c *myui.Context) {
	a.commitPendingText()
	tr := a.tr()
	if a.adjustUI.autoActive {
		a.recordEditSnapshot()
		a.Recipe.CopyColorGradeFrom(a.adjustUI.preAutoRecipe)
		a.adjustUI.autoActive = false
		a.histCache.valid = false
		if c != nil {
			c.Toast(tr.ToastAutoRestored)
		}
		return
	}
	_, asset, _ := a.State.CurrentAsset()
	if asset == nil || asset.Thumb == nil {
		return
	}
	a.recordEditSnapshot()
	a.adjustUI.preAutoRecipe = a.Recipe
	enhanced := editor.AnalyzeAutoEnhance(asset.Thumb, a.Recipe)
	a.Recipe.CopyColorGradeFrom(enhanced)
	a.adjustUI.autoActive = true
	a.adjustUI.wbPickerActive = false
	a.histCache.valid = false
	if c != nil {
		c.Toast(tr.ToastAutoEnhanced)
	}
}

func (a *AppUI) copyColorRecipe(c *myui.Context) {
	if !a.State.HasImage() {
		return
	}
	a.commitPendingText()
	a.copiedRecipe = a.Recipe
	a.hasCopiedRecipe = true
	if c != nil {
		c.Toast(a.tr().ToastCopiedRecipe)
	}
}

func (a *AppUI) pasteColorRecipe(c *myui.Context) bool {
	if !a.hasCopiedRecipe || !a.State.HasImage() {
		return false
	}
	a.commitPendingText()
	if a.Recipe.ColorEqualApprox(a.copiedRecipe) {
		if c != nil {
			c.Toast(a.tr().ToastPastedRecipe)
		}
		return true
	}
	a.recordEditSnapshot()
	a.Recipe.CopyColorGradeFrom(a.copiedRecipe)
	a.adjustUI.autoActive = false
	a.adjustUI.wbPickerActive = false
	a.histCache.valid = false
	if c != nil {
		c.Toast(a.tr().ToastPastedRecipe)
	}
	return true
}

func (a *AppUI) swapCropAspectOrientation() {
	st := a.State
	_, asset, _ := st.CurrentAsset()
	var imgW, imgH float64 = 1600, 1000
	if asset != nil {
		srcW, srcH := asset.SourceDimensions()
		ew, eh := st.Viewport.EffectiveSize(float32(srcW), float32(srcH))
		imgW, imgH = float64(ew), float64(eh)
	}
	base := a.Recipe.EffectiveCropBase()
	draft := a.effectiveDraftCrop()
	baseW := imgW * base.Width()
	baseH := imgH * base.Height()

	a.commitPendingText()
	a.cropUI.rulerActive = false
	a.cropUI.rulerDragging = false
	a.adjustUI.wbPickerActive = false
	a.adjustUI.wbHoverValid = false
	st.SetEditTab(app.EditTabCrop)
	a.Recipe.SplitCompare = false
	if a.Recipe.Aspect == editor.AspectCustom && a.Recipe.CustomAspect > 0 {
		a.Recipe.CustomAspect = 1.0 / a.Recipe.CustomAspect
		a.cropUI.customWDraft, a.cropUI.customHDraft = a.cropUI.customHDraft, a.cropUI.customWDraft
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

func (a *AppUI) cycleCropGridOverlay(flipSpiral bool) {
	if flipSpiral {
		if a.cropUI.gridMode != 2 {
			a.cropUI.gridMode = 2
		} else {
			a.cropUI.spiralFlip = (a.cropUI.spiralFlip + 1) % 4
		}
		return
	}
	a.cropUI.gridMode = (a.cropUI.gridMode + 1) % 6
}

func (a *AppUI) nudgeDraftCrop(dxNorm, dyNorm float64) bool {
	base := a.Recipe.EffectiveCropBase()
	draft := a.effectiveDraftCrop()
	local := base.Relativize(draft)
	if local.IsFull() {
		return false
	}
	w, h := local.Width(), local.Height()
	nl := clampF64(local.Left+dxNorm, 0, 1-w)
	nt := clampF64(local.Top+dyNorm, 0, 1-h)
	a.setDraftCrop(base.SubCrop(editor.CropRect{Left: nl, Top: nt, Right: nl + w, Bottom: nt + h}))
	return true
}

// buildEditSidebarTabs renders the fixed 3-step workspace switcher [ 调色 | 裁剪 | 标注 ] at the top of
// the right editing drawer. Leaving Crop automatically commits any pending crop box so edits are never lost.
func (a *AppUI) buildEditSidebarTabs(c *myui.Context, drawerW float32) {
	sidePad := drawerSidePadding(drawerW)
	fontSize, gap, tabPad := float32(12), float32(5), float32(6)
	if drawerW < 260 {
		fontSize, gap, tabPad = 11, 4, 4
	}
	st := a.State
	tr := a.tr()

	curTab := app.EditTabAdjust
	if st.Mode == app.ModeAnnotate {
		curTab = app.EditTabAnnotate
	} else if st.CropActive {
		curTab = app.EditTabCrop
	}

	hasGeo := a.Recipe.HasGeometryEdits() || a.hasPendingCrop() || a.editRotation90 != 0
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
		{app.EditTabCrop, "edtab-crop", IconCrop, tr.CropTool, a.tipSC(tr.CropTabTip, app.ShortcutCropTab), hasGeo},
		{app.EditTabAnnotate, "edtab-annotate", IconAnnotate, tr.AnnotateTool, a.tipSC(tr.AnnotateTabTip, app.ShortcutAnnotateTab), hasAnn},
	}

	myui.Column(c.Key("qe-sidebar-tabs-hdr")).FillWidth().Shrink(0).Children(func() {
		myui.Box(c).FillWidth().Padding(2, sidePad, 10, sidePad).Children(func() {
			track := myui.Row(c.Key("qe-sidebar-tabs-track")).FillWidth().Padding(3).Gap(3)
			StyleSegmentedTrack(track, 11)
			track.Children(func() {
				for _, item := range tabs {
					item := item
					act := curTab == item.tab
					btn := myui.Row(c.Key(item.key)).
						Grow(1).Height(30).Padding(0, tabPad).Gap(gap).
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
						icoCol = ColorTextPrimary
					} else if hov {
						fg = ColorTextPrimary
						icoCol = ColorTextPrimary
					}
					btn.Children(func() {
						myui.Icon(c, item.ico).Size(13.5, 13.5).TextColor(icoCol).Shrink(0)
						myui.Text(c, item.label).FontSize(fontSize).FontWeight(600).TextColor(fg).NoWrap().Shrink(0)
						if !act && item.modified {
							myui.Box(c).Size(5, 5).Radius(2.5).Background(myui.RGBA(255, 255, 255, 0.78)).Shrink(0)
						}
					})
					if btn.Clicked() && !act {
						a.commitPendingText()
						a.adjustUI.wbPickerActive = false
						a.cropUI.rulerActive = false
						a.cropUI.rulerDragging = false
						if curTab == app.EditTabCrop && item.tab != app.EditTabCrop {
							if a.hasPendingCrop() {
								a.applyCrop()
							} else {
								a.syncCropDraftFromRecipe()
							}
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
// shared identically across Adjust (调色), Crop (裁剪), and Annotate (标注), with crisp 3-tier
// Apple HIG button hierarchy (quiet disabled/secondary Reset & Copy vs solid studio-white primary Save CTA).
func (a *AppUI) buildEditSidebarFooter(c *myui.Context, drawerW float32) {
	sidePad := drawerSidePadding(drawerW)
	st := a.State
	tr := a.tr()
	modified := a.Recipe.IsModified() || a.hasPendingCrop() || a.editRotation90 != 0 || a.hasAnnotations()

	const footerBtnH = float32(34)
	const footerBtnR = footerBtnH / 2

	myui.Box(c).FillWidth().Height(1).Shrink(0).Background(ColorHairline)

	myui.Row(c.Key("qe-footer")).FillWidth().Padding(10, sidePad, 12, sidePad).Gap(8).AlignItems(myui.Center).Shrink(0).Children(func() {
		resetBtn := myui.Row(c.Key("qe-reset")).
			Height(footerBtnH).Padding(0, 13).Center().Radius(footerBtnR).
			Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
			Label(tr.Reset)
		resetCol := myui.RGBA(245, 245, 247, 0.34)
		if modified {
			resetBtn.Cursor(myui.CursorPointer)
			resetCol = ColorTextPrimary
			if resetBtn.Hovered() {
				resetBtn.Background(myui.RGBA(255, 255, 255, 0.13)).Border(1, myui.RGBA(255, 255, 255, 0.18))
			} else {
				resetBtn.Background(myui.RGBA(255, 255, 255, 0.08)).Border(1, myui.RGBA(255, 255, 255, 0.12))
			}
		} else {
			resetBtn.Background(myui.RGBA(255, 255, 255, 0.03)).Border(1, myui.RGBA(255, 255, 255, 0.06))
		}
		resetBtn.Children(func() {
			myui.Text(c, tr.Reset).FontSize(12).FontWeight(500).TextColor(resetCol).NoWrap().Shrink(0)
		})
		if resetBtn.Clicked() && modified {
			a.commitPendingText()
			a.recordEditSnapshot()
			a.Recipe.Reset()
			a.adjustUI.autoActive = false
			a.adjustUI.resetTransient()
			a.cropUI.rulerActive = false
			a.cropUI.rulerDragging = false
			a.dial.mode = DialModeStraighten
			a.editRotation90 = 0
			st.Viewport.Rotation90 = 0
			st.Viewport.FlipH = false
			st.Viewport.FlipV = false
			a.stage.lastRotation90 = 0
			a.syncCropDraftFromRecipe()
			a.Annotations.Items = nil
			a.annotateUI.SelectedIdx = -1
			a.annotateUI.clearMosaicCache()
			a.resizeWDraft = ""
			a.resizeHDraft = ""
			a.resizeLastW = 0
			a.resizeLastH = 0
			a.histCache.valid = false
			if st.Mode == app.ModeQuickEdit {
				st.CropActive = st.EditTab == app.EditTabCrop
			}
			st.Viewport.Fit()
			c.Toast(tr.ToastResetEdits)
		}

		copyBtn := myui.Box(c.Key("qe-copy")).
			Size(footerBtnH, footerBtnH).Center().Shrink(0).Radius(footerBtnR).
			Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
			Cursor(myui.CursorPointer).
			Tooltip(a.tipSC(tr.MenuCopyImage+" ("+cmdKeySymbol()+"C)", app.ShortcutCopyImage)).
			Label(tr.MenuCopyImage)
		if copyBtn.Hovered() {
			copyBtn.Background(myui.RGBA(255, 255, 255, 0.13)).Border(1, myui.RGBA(255, 255, 255, 0.18))
		} else {
			copyBtn.Background(myui.RGBA(255, 255, 255, 0.08)).Border(1, myui.RGBA(255, 255, 255, 0.12))
		}
		copyBtn.Children(func() {
			myui.Icon(c, IconCopy).Size(14, 14).TextColor(ColorTextPrimary)
		})
		if copyBtn.Clicked() && a.onCopyShortcut != nil {
			a.commitPendingText()
			if st.Mode == app.ModeQuickEdit && st.CropActive && a.hasPendingCrop() {
				a.applyCrop()
			}
			a.onCopyShortcut(c)
		}

		saveSC := a.scLabel(app.ShortcutSave)
		saveBtn := myui.Row(c.Key("qe-save-copy")).
			Grow(1).Height(footerBtnH).Padding(0, 14).Gap(6).
			Center().Radius(footerBtnR).
			Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
			Cursor(myui.CursorPointer).
			Tooltip(a.tipSC(tr.SaveActionTip, app.ShortcutSave)).
			Label(tr.SaveActionBtn)
		saveFg := ColorTextPrimary
		saveSCCol := myui.RGBA(245, 245, 247, 0.48)
		if modified {
			// Luminous translucent Apple accent pill so primary Save feels like living tinted glass.
			saveSCCol = myui.RGBA(245, 245, 247, 0.70)
			switch {
			case saveBtn.Pressed():
				saveBtn.Background(myui.RGBA(56, 189, 248, 0.24)).Border(1, ColorAccentBorder)
			case saveBtn.Hovered():
				saveBtn.Background(myui.RGBA(56, 189, 248, 0.34)).Border(1, myui.RGBA(125, 211, 252, 0.74))
			default:
				saveBtn.Background(ColorAccentSoft).Border(1, ColorAccentBorder)
			}
		} else {
			if saveBtn.Hovered() {
				saveBtn.Background(myui.RGBA(255, 255, 255, 0.18)).Border(1, myui.RGBA(255, 255, 255, 0.26))
			} else {
				saveBtn.Background(myui.RGBA(255, 255, 255, 0.12)).Border(1, myui.RGBA(255, 255, 255, 0.18))
			}
		}
		saveBtn.Children(func() {
			myui.Text(c, tr.SaveActionBtn).FontSize(12.5).FontWeight(600).TextColor(saveFg).NoWrap().Shrink(0)
			if saveSC != "" && drawerW >= 276 {
				myui.Text(c, saveSC).FontSize(10).FontWeight(500).Font(FontMono).TextColor(saveSCCol).NoWrap().Shrink(0)
			}
		})
		if saveBtn.Clicked() {
			a.openSaveChoiceModal(c)
		}
	})
}

// buildQuickEditDockView renders the contextual bottom stage dock for Quick Edit:
//   - Adjust tab: unified 5-cluster Liquid Glass Darkroom Console [ ‹ › | 🪄 自动 · 💧 吸管 | ↺ ↻ | ⚠ · ◫ 对比 | ⎘ · ⎗ ]
//   - Crop tab: balanced 2-capsule triad flanking StraightenDial:
//     Wide:   [ ↺ ↻ | ⇆ ⇅ | ⟲ ⏢ ⏥ ] · ( Dial ) · [ 📏 拉直  ↺ | ✓ 应用裁剪 ]
//     Narrow: [ ↺ ↻ | ⇆ ⇅ | ⟲ ⏢ ⏥ | 📏 ↺ ]  [ ✓ 应用裁剪 ] above ( Dial )
func (a *AppUI) buildQuickEditDockView(c *myui.Context, stageW, stageH, imgW, imgH float32, insets app.SafeInsets) {
	st := a.State
	tr := a.tr()

	roaming := st.Viewport.IsRoaming(stageW, stageH, imgW, imgH, insets)

	// Adjust tools share a single strictly concentric Liquid Glass capsule.
	if !st.CropActive {
		canNav := st.Playlist.Len() > 1
		clipOn := a.grader != nil && a.grader.ShowClip
		compact := stageW < 620
		pillH, pillR, pad, iconSize, gap, dividerMargin := bottomDockHeight, bottomDockRadius, bottomDockPadding, bottomDockIconSize, float32(2), float32(4)
		if compact {
			pillH, pillR, pad, iconSize, gap, dividerMargin = bottomDockCompactH, bottomDockCompactR, bottomDockCompactPad, bottomDockCompactIcon, 1, 2
		}

		wrap := myui.Row(c.Key("quickedit-adjust-dock-wrap")).
			Absolute().Bottom(bottomDockBottomOffset).Left(0).Right(0).
			Justify(myui.Center).
			PassThrough()

		wrap.Children(func() {
			pill := myui.Row(c.Key("qe-adjust-dock-pill")).
				Height(pillH).Padding(pad).Gap(gap).
				AlignItems(myui.Center).
				Transition(myui.ElementTransition{
					Duration: 135 * time.Millisecond,
					Enter:    &myui.Motion{Y: 10},
				})
			a.styleStagePill(pill, pillR, roaming, false, false)

			pill.Children(func() {
				// Cluster 1: Multi-image navigation inside Quick Edit (preserves per-image sessionEdits!)
				if canNav {
					prevTip := a.tipSC(tr.PrevImageTip, app.ShortcutPrevImage)
					nextTip := a.tipSC(tr.NextImageTip, app.ShortcutNextImage)
					if qeDockPillSubBtn(c, "qe-nav-prev", IconChevronLeft, iconSize, prevTip, prevTip, false).Clicked() {
						a.commitPendingText()
						st.PrevImage()
					}
					if qeDockPillSubBtn(c, "qe-nav-next", IconChevronRight, iconSize, nextTip, nextTip, false).Clicked() {
						a.commitPendingText()
						st.NextImage()
					}
					pillDivider(c, dividerMargin)
				}

				// Cluster 2: Smart Baseline & Direct-Stage WB Picker
				if qeDockLabeledBtn(c, "qe-btn-auto", IconWand, iconSize, compact, tr.AutoEnhanceBtn, tr.AutoEnhanceTip, a.adjustUI.autoActive).Clicked() {
					a.toggleAutoEnhance(c)
				}
				if qeDockLabeledBtn(c, "qe-btn-wb-picker", IconEyedropper, iconSize, compact, tr.WBEyedropperBtn, tr.WBEyedropperTip, a.adjustUI.wbPickerActive).Clicked() {
					a.commitPendingText()
					a.adjustUI.wbPickerActive = !a.adjustUI.wbPickerActive
					if a.adjustUI.wbPickerActive {
						a.Recipe.SplitCompare = false
					}
				}

				pillDivider(c, dividerMargin)

				// Cluster 3: Orientation
				if qeDockPillSubBtn(c, "qe-btn-rot-ccw", IconRotateCCW, iconSize, tr.RotateCCW, a.tipSC(tr.RotateCCWTip, app.ShortcutRotateCCW), false).Clicked() {
					a.commitPendingText()
					a.recordEditSnapshot()
					a.rotateCCW()
				}
				if qeDockPillSubBtn(c, "qe-btn-rot-cw", IconRotate, iconSize, tr.RotateCW, a.tipSC(tr.RotateCWTip, app.ShortcutRotateCW), false).Clicked() {
					a.commitPendingText()
					a.recordEditSnapshot()
					a.rotateCW()
				}

				pillDivider(c, dividerMargin)

				// Cluster 4: Darkroom Stage Inspection (Clipping Zebra + Split Curtain)
				if qeDockPillSubBtn(c, "qe-btn-clip-warn", IconClipWarn, iconSize, tr.ClipWarnBtn, a.tipSC(tr.ClipWarnTip, app.ShortcutClipWarn), clipOn).Clicked() && a.grader != nil {
					a.grader.ShowClip = !a.grader.ShowClip
				}
				if qeDockLabeledBtn(c, "qe-btn-compare", IconCompare, iconSize, compact, tr.CompareTool, tr.CompareToolTip, a.Recipe.SplitCompare).Clicked() {
					a.commitPendingText()
					a.adjustUI.wbPickerActive = false
					a.Recipe.SplitCompare = !a.Recipe.SplitCompare
					if a.Recipe.SplitCompare && (a.Recipe.SplitPos < 0.05 || a.Recipe.SplitPos > 0.95) {
						a.Recipe.SplitPos = 0.5
					}
					st.Viewport.Fit()
				}

				pillDivider(c, dividerMargin)

				// Cluster 5: Cross-Image Grading Recipe Copy / Paste
				if qeDockPillSubBtn(c, "qe-btn-copy-recipe", IconCopy, iconSize, tr.CopyRecipeBtn, a.tipSC(tr.CopyRecipeTip, app.ShortcutCopyRecipe), false).Clicked() {
					a.copyColorRecipe(c)
				}
				pasteBtn := qeDockPillSubBtnDisabled(c, "qe-btn-paste-recipe", IconPasteGrade, iconSize, tr.PasteRecipeBtn, a.tipSC(tr.PasteRecipeTip, app.ShortcutPasteRecipe), false, !a.hasCopiedRecipe)
				if a.hasCopiedRecipe && pasteBtn.Clicked() {
					a.pasteColorRecipe(c)
				}
			})
		})
		return
	}

	dialW, _, _, _ := responsiveDialMetrics(stageW)
	dockGap := float32(12)
	if stageW < 820 {
		dockGap = 10
	}
	wingW := (stageW - dialW - dockGap*2) * 0.5
	narrow := stageW < 660
	compactWing := wingW < 260
	pillH, pillR, iconSize := bottomDockHeight, bottomDockRadius, bottomDockIconSize
	padY, padX, btnGap, divM := bottomDockPadding, bottomDockPadding, float32(2), float32(3)
	switch {
	case narrow:
		pillH, pillR, iconSize = bottomDockCompactH, bottomDockCompactR, bottomDockCompactIcon
		padY, padX, btnGap, divM = bottomDockCompactPad, 5, 1, 1
	case wingW < 228:
		pillH, pillR, iconSize = bottomDockCompactH, bottomDockCompactR, 26
		padY, padX, btnGap, divM = bottomDockCompactPad, bottomDockCompactPad, 1, 1
	case wingW < 260:
		pillH, pillR, iconSize = bottomDockCompactH, bottomDockCompactR, bottomDockCompactIcon
		padY, padX, btnGap, divM = bottomDockCompactPad, bottomDockCompactPad, 1, 2
	}

	buildCapsule := func(key string, gap float32, contents func()) {
		pill := myui.Row(c.Key(key)).Height(pillH).Padding(padY, padX).Gap(gap).AlignItems(myui.Center).Shrink(0)
		a.styleStagePill(pill, pillR, roaming, pill.Hovered(), false)
		pill.Children(contents)
	}

	buildTransformAndDialControls := func() {
		if qeDockPillSubBtn(c, "qe-btn-rot-ccw", IconRotateCCW, iconSize, tr.RotateCCW, a.tipSC(tr.RotateCCWTip, app.ShortcutRotateCCW), false).Clicked() {
			a.commitPendingText()
			a.recordEditSnapshot()
			a.rotateCCW()
		}
		if qeDockPillSubBtn(c, "qe-btn-rot-cw", IconRotate, iconSize, tr.RotateCW, a.tipSC(tr.RotateCWTip, app.ShortcutRotateCW), false).Clicked() {
			a.commitPendingText()
			a.recordEditSnapshot()
			a.rotateCW()
		}
		pillDivider(c, divM)
		if qeDockPillSubBtn(c, "qe-btn-fliph", IconFlipH, iconSize, tr.FlipH, a.tipSC(tr.FlipH, app.ShortcutFlipH), a.Recipe.FlipH).Clicked() {
			a.commitPendingText()
			a.recordEditSnapshot()
			a.toggleFlipH()
		}
		if qeDockPillSubBtn(c, "qe-btn-flipv", IconFlipV, iconSize, tr.FlipV, a.tipSC(tr.FlipV, app.ShortcutFlipV), a.Recipe.FlipV).Clicked() {
			a.commitPendingText()
			a.recordEditSnapshot()
			a.toggleFlipV()
		}
		pillDivider(c, divM)
		modes := []struct {
			mode       DialMode
			key        string
			icon       *myui.SVG
			label, tip string
			modified   bool
		}{
			{DialModeStraighten, "qe-dmode-level", IconStraighten, tr.StraightenHeading, tr.DialModeLevelTip, math.Abs(a.Recipe.StraightenDeg) > 0.05},
			{DialModePerspV, "qe-dmode-pv", IconPerspV, tr.PerspectiveVTitle, tr.DialModePerspVTip, math.Abs(a.Recipe.PerspectiveV) > 0.05},
			{DialModePerspH, "qe-dmode-ph", IconPerspH, tr.PerspectiveHTitle, tr.DialModePerspHTip, math.Abs(a.Recipe.PerspectiveH) > 0.05},
		}
		for _, mode := range modes {
			active := a.dial.mode == mode.mode
			btn := qeDockPillSubBtn(c, mode.key, mode.icon, iconSize, mode.label, mode.tip, active)
			if !active && mode.modified {
				btn.Children(func() {
					myui.Box(c).Absolute().Bottom(2).Left(iconSize/2-2).Size(4, 4).Radius(2).Background(myui.RGBA(255, 255, 255, 0.84)).PassThrough()
				})
			}
			if btn.Clicked() {
				a.dial.mode = mode.mode
				a.dial.dragging = false
			}
		}
	}

	buildRuler := func() {
		active := a.cropUI.rulerActive
		iconOnly := narrow || compactWing
		btn := qeDockLabeledBtn(c, "qe-ruler-btn", IconRuler, iconSize, iconOnly, tr.RulerToolBtn, tr.RulerToolTip, active)
		if btn.Clicked() {
			a.commitPendingText()
			a.cropUI.rulerActive = !active
			a.cropUI.rulerDragging = false
			if a.cropUI.rulerActive {
				a.dial.mode = DialModeStraighten
			}
		}
	}

	buildReset := func() {
		committed := a.Recipe.HasGeometryEdits() || a.editRotation90 != 0
		canReset := committed || a.hasPendingCrop() || !a.Recipe.EffectiveCropBase().EqualApprox(a.Recipe.Crop)
		btn := qeDockPillSubBtnDisabled(c, "qe-reset-crop", IconReset, iconSize, tr.ResetCropBtn, tr.ResetCropBtn, false, !canReset)
		if canReset && btn.Clicked() {
			a.commitPendingText()
			a.cropUI.rulerActive = false
			a.cropUI.rulerDragging = false
			if committed {
				a.recordEditSnapshot()
				prevRot := a.editRotation90
				prevFlipH := a.Recipe.FlipH
				prevFlipV := a.Recipe.FlipV
				a.Recipe.ResetGeometry()
				a.editRotation90 = 0
				st.Viewport.Rotation90 = 0
				st.Viewport.FlipH = false
				st.Viewport.FlipV = false
				a.stage.lastRotation90 = 0
				a.inverseTransformAnnotations(prevRot, prevFlipH, prevFlipV)
				a.annotateUI.clearMosaicCache()
				a.resizeWDraft = ""
				a.resizeHDraft = ""
				a.resizeLastW = 0
				a.resizeLastH = 0
			}
			a.syncCropDraftFromRecipe()
			st.Viewport.Fit()
		}
	}

	buildApply := func(standalone bool) {
		canApply := a.hasPendingCrop()
		btnH := iconSize
		btnR := iconSize / 2
		if standalone {
			btnH = pillH
			btnR = pillR
		}
		apply := myui.Row(c.Key("qe-btn-apply-crop")).
			Height(btnH).Center().Shrink(0).Radius(btnR).
			Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
			Tooltip(tr.ApplyCropTip).Label(tr.ApplyCropBtn)
		iconOnly := standalone && stageW < 450
		switch {
		case iconOnly:
			apply.Width(btnH)
		case standalone:
			apply.Padding(0, 12).Gap(5)
		default:
			apply.Padding(0, 11).Gap(5)
		}
		fg := myui.RGBA(245, 245, 247, 0.34)
		iconColor := fg
		if canApply {
			apply.Cursor(myui.CursorPointer)
			fg = ColorTextPrimary
			iconColor = ColorAccentBright
			switch {
			case apply.Pressed():
				apply.Background(myui.RGBA(56, 189, 248, 0.24)).Border(1, ColorAccentBorder)
			case apply.Hovered():
				apply.Background(myui.RGBA(56, 189, 248, 0.34)).Border(1, myui.RGBA(125, 211, 252, 0.74))
			default:
				apply.Background(ColorAccentSoft).Border(1, ColorAccentBorder)
			}
		} else if standalone {
			a.styleStagePill(apply, pillR, roaming, false, false)
		}
		apply.Children(func() {
			myui.Icon(c, IconCheck).Size(14, 14).TextColor(iconColor).Shrink(0)
			if !iconOnly {
				myui.Text(c, tr.ApplyCropBtn).FontSize(12).FontWeight(600).TextColor(fg).NoWrap().Shrink(0)
			}
		})
		if canApply && apply.Clicked() {
			a.applyCrop()
		}
	}

	wrap := myui.Row(c.Key("quickedit-dock-wrap")).
		Absolute().Bottom(0).Left(0).Right(0).
		Justify(myui.Center).AlignItems(myui.End).Gap(dockGap).PassThrough()
	if narrow {
		wrap.Children(func() { a.buildStraightenDial(c, stageW, roaming) })
		gap := float32(6)
		if stageW < 450 {
			gap = 5
		}
		myui.Row(c.Key("qe-crop-tools-wrap")).Absolute().Bottom(76).Left(0).Right(0).
			Justify(myui.Center).AlignItems(myui.Center).Gap(gap).PassThrough().Children(func() {
			buildCapsule("qe-crop-tools-capsule", btnGap, func() {
				buildTransformAndDialControls()
				pillDivider(c, divM)
				buildRuler()
				buildReset()
			})
			buildApply(true)
		})
		return
	}

	wing := func(key string, align myui.Align, contents func()) {
		myui.Row(c.Key(key)).Width(wingW).Shrink(0).Justify(align).
			AlignItems(myui.Center).Margin(0, 0, bottomDockBottomOffset, 0).PassThrough().Children(contents)
	}
	wrap.Children(func() {
		wing("qe-dock-left", myui.End, func() {
			buildCapsule("qe-crop-left-capsule", btnGap, buildTransformAndDialControls)
		})
		a.buildStraightenDial(c, stageW, roaming)
		wing("qe-dock-right", myui.Start, func() {
			buildCapsule("qe-crop-right-capsule", btnGap, func() {
				buildRuler()
				buildReset()
				pillDivider(c, divM)
				buildApply(false)
			})
		})
	})
}

func qeDockPillSubBtn(c *myui.Context, key string, ico *myui.SVG, size float32, label, tip string, active bool) myui.Element {
	return qeDockPillSubBtnDisabled(c, key, ico, size, label, tip, active, false)
}

func qeDockPillSubBtnDisabled(c *myui.Context, key string, ico *myui.SVG, size float32, label, tip string, active, disabled bool) myui.Element {
	btn := myui.Box(c.Key(key)).
		Size(size, size).Center().Shrink(0).
		Tooltip(tip).
		Label(label)
	if !disabled {
		btn.Cursor(myui.CursorPointer)
	}
	hovered := !disabled && btn.Hovered()
	if disabled {
		btn.Radius(size / 2)
	} else {
		StyleMattePill(btn, size/2, active, hovered)
		if active {
			btn.Background(myui.RGBA(255, 255, 255, 0.21)).Border(1, myui.RGBA(255, 255, 255, 0.22))
		}
	}
	icoCol := myui.RGBA(245, 245, 247, 0.90)
	if disabled {
		icoCol = myui.RGBA(245, 245, 247, 0.30)
	} else if active {
		icoCol = myui.Hex("#FFFFFF")
	} else if hovered {
		icoCol = ColorTextPrimary
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(14.5, 14.5).TextColor(icoCol)
	})
	return btn
}

func qeDockLabeledBtn(c *myui.Context, key string, ico *myui.SVG, size float32, compact bool, label, tip string, active bool) myui.Element {
	if compact {
		return qeDockPillSubBtn(c, key, ico, size, label, tip, active)
	}
	btn := myui.Row(c.Key(key)).
		Height(size).Padding(0, 10).Gap(5).
		AlignItems(myui.Center).Shrink(0).
		Cursor(myui.CursorPointer).
		Tooltip(tip).
		Label(label)
	hov := btn.Hovered()
	StyleMattePill(btn, size/2, active, hov)
	fg := myui.RGBA(245, 245, 247, 0.92)
	icoCol := ColorTextSecondary
	weight := 500
	if active {
		btn.Background(myui.RGBA(255, 255, 255, 0.21)).Border(1, myui.RGBA(255, 255, 255, 0.22))
		fg = myui.Hex("#FFFFFF")
		icoCol = myui.Hex("#FFFFFF")
		weight = 600
	} else if hov {
		fg = ColorTextPrimary
		icoCol = ColorTextPrimary
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(14, 14).TextColor(icoCol).Shrink(0)
		myui.Text(c, label).FontSize(12).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
	})
	return btn
}

// buildQuickEditDrawerView renders the calm, parameter-focused right editing sidebar:
//   - Fixed top [ 调色 | 裁剪 | 标注 ] workspace switcher
//   - Adjust panel (Histogram + 2x4 Presets w/ Dynamic Intensity + Collapsible Darkroom Accordions)
//   - Crop panel (Aspect w/ Orientation Swap & Custom Ratio + Exact Size w/ Lock + Framing + Grid w/ Spiral)
//   - Persistent bottom [Reset] [❐] [Save Ctrl+S] footer
func (a *AppUI) buildQuickEditDrawerView(c *myui.Context, drawerW float32) {
	sidePad := drawerSidePadding(drawerW)
	st := a.State
	_, asset, _ := st.CurrentAsset()

	var fullOrientedW, fullOrientedH float64 = 1600, 1000
	if asset != nil {
		srcW, srcH := asset.SourceDimensions()
		ew, eh := st.Viewport.EffectiveSize(float32(srcW), float32(srcH))
		fullOrientedW, fullOrientedH = float64(ew), float64(eh)
	}

	myui.Column(c.Key("qe-drawer-root")).
		Grow(1).Shrink(1).MinHeight(0).FillWidth().
		Children(func() {
			a.buildEditSidebarTabs(c, drawerW)

			scrollKey := "qe-scroll-adjust"
			if st.CropActive {
				scrollKey = "qe-scroll-crop"
			}
			myui.Scroll(c.Key(scrollKey)).
				Grow(1).Shrink(1).MinHeight(0).FillWidth().
				Children(func() {
					topPad := float32(8)
					if st.CropActive {
						topPad = 12
					}
					myui.Column(c).FillWidth().Padding(topPad, sidePad, 16, sidePad).Gap(14).Children(func() {
						if st.CropActive {
							a.buildCropDrawerBody(c, drawerW, fullOrientedW, fullOrientedH)
						} else {
							if asset != nil {
								a.buildHistogramCard(c, asset, true)
							}
							a.buildAdjustmentsSection(c, asset, drawerW)
						}
					})
				})

			a.buildEditSidebarFooter(c, drawerW)
		})
}

func (a *AppUI) buildCropDrawerBody(c *myui.Context, drawerW float32, fullOrientedW, fullOrientedH float64) {
	a.buildAspectSection(c, fullOrientedW, fullOrientedH)
	a.buildCropDimensionsCard(c, fullOrientedW, fullOrientedH)
	a.buildCropComposeCard(c, drawerW)
}

func styleCropTonalChip(elem myui.Element, radius float32, active, hovered, incContrast bool, restingAlpha float32) {
	elem.Radius(radius).Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true})
	switch {
	case active:
		borderAlpha := float32(0.18)
		if incContrast {
			borderAlpha = 0.34
		}
		elem.Background(myui.RGBA(255, 255, 255, 0.165)).Border(1, myui.RGBA(255, 255, 255, borderAlpha))
	case hovered:
		elem.Background(myui.RGBA(255, 255, 255, 0.085))
		if incContrast {
			elem.Border(1, myui.RGBA(255, 255, 255, 0.20))
		}
	default:
		if restingAlpha > 0 {
			elem.Background(myui.RGBA(255, 255, 255, restingAlpha))
		}
		if incContrast {
			elem.Border(1, myui.RGBA(255, 255, 255, 0.10))
		}
	}
}

func cropLockBtn(c *myui.Context, key string, locked, incContrast bool, tip string) myui.Element {
	btn := myui.Box(c.Key(key)).
		Size(24, 24).Radius(6).Center().
		Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Tooltip(tip).
		Label(tip)
	hovered := btn.Hovered()
	lockIco := IconUnlock
	lockCol := ColorTextMuted
	switch {
	case locked:
		borderAlpha := float32(0.14)
		if incContrast {
			borderAlpha = 0.30
		}
		btn.Background(myui.RGBA(255, 255, 255, 0.12)).Border(1, myui.RGBA(255, 255, 255, borderAlpha))
		lockIco = IconLock
		lockCol = ColorTextPrimary
	case hovered:
		btn.Background(myui.RGBA(255, 255, 255, 0.08))
		lockCol = ColorTextSecondary
		if incContrast {
			btn.Border(1, myui.RGBA(255, 255, 255, 0.20))
		}
	}
	btn.Children(func() {
		myui.Icon(c, lockIco).Size(12.5, 12.5).TextColor(lockCol)
	})
	return btn
}

func cropRecessedWell(c *myui.Context, boxKey, inpKey, prefix, label string, draft *string, height, padX, gap, radius float32, incContrast bool) (sub, foc bool) {
	box := myui.Row(c.Key(boxKey)).
		Grow(1).Basis(0).MinWidth(0).Height(height).Padding(0, padX).Gap(gap).
		AlignItems(myui.Center).
		Radius(radius).
		Background(myui.RGBA(0, 0, 0, 0.24))
	box.Children(func() {
		if prefix != "" {
			myui.Text(c, prefix).FontSize(10.5).Font(FontMono).FontWeight(600).TextColor(ColorTextMuted).NoWrap().Shrink(0)
		}
		inp := myui.TextInputBase(c.Key(inpKey), draft).
			Grow(1).MinWidth(0).FontSize(11.5).Font(FontMono).Padding(0).
			Background(myui.Transparent).
			Border(0, myui.Transparent).
			FocusRingColor(myui.Transparent).
			TextColor(ColorTextPrimary).
			Label(label)
		sub = inp.Submitted()
		foc = inp.Focused()
	})
	borderAlpha := float32(0.07)
	if foc {
		borderAlpha = 0.18
	} else if incContrast {
		borderAlpha = 0.20
	}
	box.Border(1, myui.RGBA(255, 255, 255, borderAlpha))
	return sub, foc
}

func cropDimInputRow(
	c *myui.Context,
	rowKey string,
	wBoxKey, wInpKey, wLabel string, wDraft *string,
	hBoxKey, hInpKey, hLabel string, hDraft *string,
	applyKey, applyLabel, applyTip string,
	applyDirty, incContrast bool,
) (subW, subH, focW, focH, clicked bool) {
	myui.Row(c.Key(rowKey)).FillWidth().Height(32).Gap(6).AlignItems(myui.Center).Children(func() {
		subW, focW = cropRecessedWell(c, wBoxKey, wInpKey, "W", wLabel, wDraft, 32, 9, 5, 8, incContrast)
		myui.Text(c, "×").FontSize(11.5).Font(FontMono).TextColor(ColorTextMuted).NoWrap().Shrink(0)
		subH, focH = cropRecessedWell(c, hBoxKey, hInpKey, "H", hLabel, hDraft, 32, 9, 5, 8, incContrast)

		applyBtn := myui.Box(c.Key(applyKey)).
			Size(32, 32).Center().Shrink(0).Radius(8).
			Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
			Cursor(myui.CursorPointer).
			Tooltip(applyTip).
			Label(applyLabel)
		hov := applyBtn.Hovered()
		icoCol := ColorTextSecondary
		switch {
		case applyDirty:
			icoCol = ColorAccentBright
			if hov {
				applyBtn.Background(myui.RGBA(56, 189, 248, 0.26)).Border(1, myui.RGBA(125, 211, 252, 0.58))
			} else {
				applyBtn.Background(ColorAccentSoft).Border(1, ColorAccentBorder)
			}
		case hov:
			icoCol = ColorTextPrimary
			applyBtn.Background(myui.RGBA(255, 255, 255, 0.13)).Border(1, myui.RGBA(255, 255, 255, 0.14))
		default:
			applyBtn.Background(myui.RGBA(255, 255, 255, 0.07))
			if incContrast {
				applyBtn.Border(1, myui.RGBA(255, 255, 255, 0.18))
			} else {
				applyBtn.Border(1, myui.RGBA(255, 255, 255, 0.06))
			}
		}
		applyBtn.Children(func() {
			myui.Icon(c, IconCheck).Size(14, 14).TextColor(icoCol)
		})
		clicked = applyBtn.Clicked()
	})
	return subW, subH, focW, focH, clicked
}

func (a *AppUI) buildAspectSection(c *myui.Context, imgW, imgH float64) {
	st := a.State
	tr := a.tr()
	incContrast := st.Settings.IncreaseContrast

	base := a.Recipe.EffectiveCropBase()
	draft := a.effectiveDraftCrop()
	baseW := imgW * base.Width()
	baseH := imgH * base.Height()
	outW := max(int(math.Round(imgW*draft.Width())), 1)
	outH := max(int(math.Round(imgH*draft.Height())), 1)
	isPortrait := outH > outW

	myui.Column(c.Key("qe-aspect-sec")).FillWidth().Gap(7).Children(func() {
		myui.Row(c).FillWidth().Padding(0, 2, 0, 0).AlignItems(myui.Center).Gap(6).Children(func() {
			inspectorSectionHeading(c, tr.AspectHeading)
			myui.Spacer(c)

			dimCol := ColorTextMuted
			if a.hasPendingCrop() || !draft.IsFull() {
				dimCol = ColorAccentBright
			}
			myui.Text(c, fmt.Sprintf(tr.CroppedSizeFmt, outW, outH)).
				FontSize(11).Font(FontMono).FontFeatures("tnum").
				TextColor(dimCol).NoWrap().Shrink(0)

			swapTip := a.tipSC(tr.SwapAspectTip, app.ShortcutSwapAspect)
			swapActive := isPortrait && a.Recipe.Aspect != editor.AspectFree && a.Recipe.Aspect != editor.AspectOriginal && a.Recipe.Aspect != editor.Aspect1x1
			swapBtn := myui.Box(c.Key("qe-swap-aspect")).Size(22, 22).Radius(6).Center().
				Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
				Cursor(myui.CursorPointer).Tooltip(swapTip).Label(swapTip)
			swapHov := swapBtn.Hovered()
			swapCol := ColorTextSecondary
			if swapActive {
				swapBtn.Background(myui.RGBA(255, 255, 255, 0.14))
				if incContrast {
					swapBtn.Border(1, myui.RGBA(255, 255, 255, 0.26))
				}
				swapCol = ColorTextPrimary
			} else if swapHov {
				swapBtn.Background(myui.RGBA(255, 255, 255, 0.09))
				swapCol = ColorTextPrimary
			}
			swapBtn.Children(func() { myui.Icon(c, IconSwapAspect).Size(12.5, 12.5).TextColor(swapCol) })
			if swapBtn.Clicked() {
				a.swapCropAspectOrientation()
			}
		})

		type aspectItem struct {
			preset editor.AspectPreset
			alt    editor.AspectPreset
			label  string
		}
		// Zero-duplicate 3x4 borderless tonal matrix: SwapOrientation (X) toggles landscape/portrait cleanly!
		rows := [][]aspectItem{
			{
				{editor.AspectFree, editor.AspectFree, tr.AspectFree},
				{editor.AspectOriginal, editor.AspectOriginal, tr.AspectOrig},
				{editor.Aspect1x1, editor.Aspect1x1, "1:1"},
				{editor.Aspect16x9, editor.Aspect9x16, "16:9"},
			},
			{
				{editor.Aspect4x3, editor.Aspect3x4, "4:3"},
				{editor.Aspect3x2, editor.Aspect2x3, "3:2"},
				{editor.Aspect4x5, editor.Aspect5x4, "4:5"},
				{editor.Aspect5x4, editor.Aspect4x5, "5:4"},
			},
			{
				{editor.Aspect21x9, editor.Aspect9x21, "21:9"},
				{editor.Aspect235, editor.Aspect100x235, "2.35:1"},
				{editor.AspectA4, editor.AspectA4Portrait, "A4"},
				{editor.AspectCustom, editor.AspectCustom, tr.AspectCustomLbl},
			},
		}

		aspectCard := myui.Column(c.Key("qe-aspect-card")).FillWidth().Padding(8).Gap(6)
		a.styleInspectorGroup(aspectCard, inspectorGroupRadius)
		aspectCard.Children(func() {
			grid := myui.Column(c.Key("aspect-segmented-grid")).FillWidth().Gap(4)
			grid.Children(func() {
				for ri, items := range rows {
					track := myui.Row(c.Key(fmt.Sprintf("aspect-seg-%d", ri))).FillWidth().Gap(4)
					track.Children(func() {
						for _, item := range items {
							item := item
							active := a.Recipe.Aspect == item.preset || (item.alt != item.preset && item.preset != editor.Aspect4x5 && item.preset != editor.Aspect5x4 && a.Recipe.Aspect == item.alt)
							dispLabel := item.label
							if a.Recipe.Aspect == item.alt && item.alt != item.preset && item.preset != editor.Aspect4x5 && item.preset != editor.Aspect5x4 {
								switch item.alt {
								case editor.Aspect9x16:
									dispLabel = "9:16"
								case editor.Aspect3x4:
									dispLabel = "3:4"
								case editor.Aspect2x3:
									dispLabel = "2:3"
								case editor.Aspect9x21:
									dispLabel = "9:21"
								case editor.Aspect100x235:
									dispLabel = "1:2.35"
								case editor.AspectA4Portrait:
									dispLabel = tr.AspectA4Portrait
								}
							}
							btn := myui.Box(c.Key("asp-" + item.label)).
								Grow(1).Basis(0).MinWidth(0).Height(28).Center().
								Cursor(myui.CursorPointer).
								Label(dispLabel)
							hov := btn.Hovered()
							styleCropTonalChip(btn, 6.5, active, hov, incContrast, 0.032)
							fg, weight := ColorTextSecondary, 500
							if active {
								fg, weight = myui.Hex("#FFFFFF"), 600
							} else if hov {
								fg = ColorTextPrimary
							}
							btn.Children(func() {
								myui.Text(c, dispLabel).FontSize(11).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
							})
							if btn.Clicked() {
								a.commitPendingText()
								st.CropActive = true
								st.AnnotateOpen = false
								a.Recipe.SplitCompare = false
								if item.preset == editor.AspectCustom {
									a.Recipe.Aspect = editor.AspectCustom
									if a.Recipe.CustomAspect <= 0 {
										if a.cropUI.customWDraft == "" {
											a.cropUI.customWDraft = "16"
											a.cropUI.customHDraft = "10"
										}
										a.Recipe.CustomAspect = 1.6
									}
									fitted := editor.FitCropToAspect(baseW, baseH, a.Recipe.CustomAspect)
									a.setDraftCrop(base.SubCrop(fitted))
								} else {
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
								}
								a.cropUI.resetDrafts()
								st.Viewport.Fit()
							}
						}
					})
				}
			})

			// Contextual Custom Ratio W : H input row (only unfolds inside the card when AspectCustom is active!)
			if a.Recipe.Aspect == editor.AspectCustom {
				if !a.cropUI.customWFocused && !a.cropUI.customHFocused && (a.cropUI.customWDraft == "" || a.cropUI.customHDraft == "") {
					a.cropUI.customWDraft = "16"
					a.cropUI.customHDraft = "10"
				}
				inspectorInsetDivider(c, 2)
				var subCW, subCH, focCW, focCH bool
				var applyCustom myui.Element
				myui.Row(c.Key("qe-custom-aspect-row")).FillWidth().Gap(6).AlignItems(myui.Center).Children(func() {
					subCW, focCW = cropRecessedWell(c, "qe-cust-wbox", "qe-cust-w", "", "Custom Ratio W", &a.cropUI.customWDraft, 30, 9, 4, 7, incContrast)
					myui.Text(c, ":").FontSize(12).Font(FontMono).FontWeight(600).TextColor(ColorTextMuted).NoWrap().Shrink(0)
					subCH, focCH = cropRecessedWell(c, "qe-cust-hbox", "qe-cust-h", "", "Custom Ratio H", &a.cropUI.customHDraft, 30, 9, 4, 7, incContrast)
					applyCustom = myui.Box(c.Key("qe-cust-apply")).
						Size(30, 30).Radius(7).Center().Shrink(0).
						Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
						Cursor(myui.CursorPointer).
						Tooltip(tr.CustomRatioApply).
						Label(tr.CustomRatioApply)
					hov := applyCustom.Hovered()
					icoCol := ColorTextSecondary
					if hov {
						icoCol = ColorTextPrimary
						applyCustom.Background(myui.RGBA(255, 255, 255, 0.13)).Border(1, myui.RGBA(255, 255, 255, 0.14))
					} else {
						applyCustom.Background(myui.RGBA(255, 255, 255, 0.07))
						if incContrast {
							applyCustom.Border(1, myui.RGBA(255, 255, 255, 0.18))
						} else {
							applyCustom.Border(1, myui.RGBA(255, 255, 255, 0.06))
						}
					}
					applyCustom.Children(func() {
						myui.Icon(c, IconCheck).Size(13.5, 13.5).TextColor(icoCol)
					})
				})
				a.cropUI.customWFocused = focCW
				a.cropUI.customHFocused = focCH
				if applyCustom.Clicked() || subCW || subCH {
					rw, e1 := strconv.ParseFloat(strings.TrimSpace(a.cropUI.customWDraft), 64)
					rh, e2 := strconv.ParseFloat(strings.TrimSpace(a.cropUI.customHDraft), 64)
					if e1 == nil && e2 == nil && rw > 0.01 && rh > 0.01 {
						a.Recipe.Aspect = editor.AspectCustom
						a.Recipe.CustomAspect = clampF64(rw/rh, 0.05, 20.0)
						fitted := editor.FitCropToAspect(baseW, baseH, a.Recipe.CustomAspect)
						a.setDraftCrop(base.SubCrop(fitted))
						a.cropUI.resetDrafts()
						st.Viewport.Fit()
					}
				}
			}
		})
	})
}

func (a *AppUI) buildCropDimensionsCard(c *myui.Context, imgW, imgH float64) {
	st := a.State
	tr := a.tr()
	incContrast := st.Settings.IncreaseContrast

	base := a.Recipe.EffectiveCropBase()
	draft := a.effectiveDraftCrop()
	outW := max(int(math.Round(imgW*draft.Width())), 1)
	outH := max(int(math.Round(imgH*draft.Height())), 1)
	effW, effH := a.Recipe.EffectiveOutputSize(outW, outH)

	if !a.cropUI.wFocused && !a.cropUI.hFocused &&
		(a.cropUI.wDraft == "" || a.cropUI.hDraft == "" || outW != a.cropUI.lastSyncOutW || outH != a.cropUI.lastSyncOutH) {
		a.cropUI.wDraft = strconv.Itoa(outW)
		a.cropUI.hDraft = strconv.Itoa(outH)
		a.cropUI.lastSyncOutW = outW
		a.cropUI.lastSyncOutH = outH
	}
	if !a.resizeWFocused && !a.resizeHFocused &&
		(a.resizeWDraft == "" || a.resizeHDraft == "" || effW != a.resizeLastW || effH != a.resizeLastH) {
		a.resizeWDraft = strconv.Itoa(effW)
		a.resizeHDraft = strconv.Itoa(effH)
		a.resizeLastW = effW
		a.resizeLastH = effH
	}

	myui.Column(c.Key("qe-dims-sec")).FillWidth().Gap(7).Children(func() {
		myui.Row(c).FillWidth().Padding(0, 2, 0, 0).AlignItems(myui.Center).Children(func() {
			inspectorSectionHeading(c, tr.ExactCropHeading)
			myui.Spacer(c)
			lockBtn := cropLockBtn(c, "qe-exact-lock", a.cropUI.lockExactAspect, incContrast, tr.LockAspectTip)
			if lockBtn.Clicked() {
				a.cropUI.lockExactAspect = !a.cropUI.lockExactAspect
			}
		})

		dimsCard := myui.Column(c.Key("qe-dims-card")).FillWidth().Padding(10).Gap(9)
		a.styleInspectorGroup(dimsCard, inspectorGroupRadius)
		dimsCard.Children(func() {
			// Upper block: Exact Pixel Crop
			prevWDraft := a.cropUI.wDraft
			prevHDraft := a.cropUI.hDraft
			exactDirty := strings.TrimSpace(a.cropUI.wDraft) != strconv.Itoa(outW) ||
				strings.TrimSpace(a.cropUI.hDraft) != strconv.Itoa(outH)

			submittedW, submittedH, focusedW, focusedH, exactClicked := cropDimInputRow(
				c, "qe-exact-row",
				"qe-exact-wbox", "qe-exact-w-px", "Exact Width", &a.cropUI.wDraft,
				"qe-exact-hbox", "qe-exact-h-px", "Exact Height", &a.cropUI.hDraft,
				"qe-exact-apply", tr.ExactApplyBtn, tr.ExactApplyTip,
				exactDirty, incContrast,
			)

			// Live proportional sync when aspect lock is active
			if a.cropUI.lockExactAspect && outW > 0 && outH > 0 {
				curRatio := float64(outW) / float64(outH)
				if a.cropUI.wDraft != prevWDraft {
					if tw, err := strconv.Atoi(strings.TrimSpace(a.cropUI.wDraft)); err == nil && tw >= 1 {
						a.cropUI.hDraft = strconv.Itoa(max(int(math.Round(float64(tw)/curRatio)), 1))
					}
				} else if a.cropUI.hDraft != prevHDraft {
					if th, err := strconv.Atoi(strings.TrimSpace(a.cropUI.hDraft)); err == nil && th >= 1 {
						a.cropUI.wDraft = strconv.Itoa(max(int(math.Round(float64(th)*curRatio)), 1))
					}
				}
			}

			a.cropUI.wFocused = focusedW
			a.cropUI.hFocused = focusedH
			if exactClicked || submittedW || submittedH {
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

			inspectorInsetDivider(c, 0)

			// Lower block: Collapsible Output Size (Resize)
			expanded := a.cropUI.resizeExpanded || a.Recipe.HasResizeEdits()
			myui.Row(c.Key("qe-resize-hdr")).FillWidth().Height(24).Gap(6).AlignItems(myui.Center).Children(func() {
				toggle := myui.Row(c.Key("qe-resize-toggle")).
					Grow(1).MinWidth(0).FillHeight().Padding(0, 4).Gap(5).Radius(6).
					AlignItems(myui.Center).
					Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
					Cursor(myui.CursorPointer).
					Label(tr.ResizeHeading)
				hov := toggle.Hovered()
				if hov {
					toggle.Background(myui.RGBA(255, 255, 255, 0.055))
				}
				chev := IconChevronRight
				if expanded {
					chev = IconChevronDown
				}
				titleCol := ColorTextSecondary
				if hov || expanded {
					titleCol = ColorTextPrimary
				}
				toggle.Children(func() {
					myui.Icon(c, chev).Size(11, 11).TextColor(ColorTextMuted).Shrink(0)
					myui.Text(c, tr.ResizeHeading).FontSize(11.5).FontWeight(500).TextColor(titleCol).NoWrap().Shrink(0)
					myui.Spacer(c)
					if !expanded {
						myui.Text(c, tr.ResizeResetBtn).FontSize(11).TextColor(ColorTextMuted).NoWrap().Shrink(0)
					}
				})
				if toggle.Clicked() {
					a.cropUI.resizeExpanded = !expanded
				}

				if expanded {
					if a.Recipe.HasResizeEdits() {
						rst := myui.Box(c.Key("qe-resize-reset")).
							Height(20).Padding(0, 7).Radius(5).Center().Shrink(0).
							Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
							Cursor(myui.CursorPointer).Label(tr.ResizeResetBtn)
						if rst.Hovered() {
							rst.Background(myui.RGBA(255, 255, 255, 0.13))
						} else {
							rst.Background(myui.RGBA(255, 255, 255, 0.07))
						}
						rst.Children(func() {
							myui.Text(c, tr.ResizeResetBtn).FontSize(10).TextColor(ColorAccentBright).NoWrap()
						})
						if rst.Clicked() {
							a.recordEditSnapshot()
							a.Recipe.ResizeW = 0
							a.Recipe.ResizeH = 0
							a.resizeWDraft = strconv.Itoa(outW)
							a.resizeHDraft = strconv.Itoa(outH)
						}
					}
					resLock := cropLockBtn(c, "qe-resize-lock", a.resizeLockAspect, incContrast, tr.LockAspectTip)
					if resLock.Clicked() {
						a.resizeLockAspect = !a.resizeLockAspect
					}
				}
			})

			if expanded {
				prevW, prevH := a.resizeWDraft, a.resizeHDraft
				resizeDirty := strings.TrimSpace(a.resizeWDraft) != strconv.Itoa(effW) ||
					strings.TrimSpace(a.resizeHDraft) != strconv.Itoa(effH)

				subW, subH, focW, focH, resClicked := cropDimInputRow(
					c, "qe-resize-inputs",
					"qe-res-wbox", "qe-res-w", tr.ResizeWidthLabel, &a.resizeWDraft,
					"qe-res-hbox", "qe-res-h", tr.ResizeHeightLabel, &a.resizeHDraft,
					"qe-resize-apply", tr.ResizeApplyTip, tr.ResizeApplyTip,
					resizeDirty, incContrast,
				)
				a.resizeWFocused = focW
				a.resizeHFocused = focH

				if a.resizeLockAspect && outW > 0 && outH > 0 {
					ratio := float64(outW) / float64(outH)
					if a.resizeWDraft != prevW {
						if tw, err := strconv.Atoi(strings.TrimSpace(a.resizeWDraft)); err == nil && tw >= 1 {
							a.resizeHDraft = strconv.Itoa(max(int(math.Round(float64(tw)/ratio)), 1))
						}
					} else if a.resizeHDraft != prevH {
						if th, err := strconv.Atoi(strings.TrimSpace(a.resizeHDraft)); err == nil && th >= 1 {
							a.resizeWDraft = strconv.Itoa(max(int(math.Round(float64(th)*ratio)), 1))
						}
					}
				}

				if resClicked || subW || subH {
					tw, e1 := strconv.Atoi(strings.TrimSpace(a.resizeWDraft))
					th, e2 := strconv.Atoi(strings.TrimSpace(a.resizeHDraft))
					if e1 == nil && e2 == nil && tw >= 1 && th >= 1 {
						tw = min(tw, 32768)
						th = min(th, 32768)
						a.recordEditSnapshot()
						if tw == outW && th == outH {
							a.Recipe.ResizeW = 0
							a.Recipe.ResizeH = 0
						} else {
							a.Recipe.ResizeW = tw
							a.Recipe.ResizeH = th
							a.cropUI.resizeExpanded = true
						}
						a.resizeWDraft = strconv.Itoa(tw)
						a.resizeHDraft = strconv.Itoa(th)
					}
				}

				// Quick preset pills: 50% | 75% | 1920 | 4K
				type resPreset struct {
					key   string
					label string
					apply func() (int, int)
				}
				presets := []resPreset{
					{"50p", "50%", func() (int, int) { return max(outW/2, 1), max(outH/2, 1) }},
					{"75p", "75%", func() (int, int) { return max(outW*3/4, 1), max(outH*3/4, 1) }},
					{"1920", "1920", func() (int, int) { return fitLongEdge(outW, outH, 1920) }},
					{"3840", "4K", func() (int, int) { return fitLongEdge(outW, outH, 3840) }},
				}
				myui.Row(c.Key("qe-resize-presets")).FillWidth().Gap(4).Children(func() {
					for _, p := range presets {
						p := p
						tw, th := p.apply()
						act := a.Recipe.ResizeW == tw && a.Recipe.ResizeH == th && a.Recipe.HasResizeEdits()
						btn := myui.Box(c.Key("qe-res-pre-" + p.key)).
							Grow(1).Basis(0).MinWidth(0).Height(26).Center().
							Cursor(myui.CursorPointer).Label(p.label)
						hov := btn.Hovered()
						styleCropTonalChip(btn, 6.5, act, hov, incContrast, 0.04)
						fg, weight := ColorTextSecondary, 500
						if act {
							fg, weight = myui.Hex("#FFFFFF"), 600
						} else if hov {
							fg = ColorTextPrimary
						}
						btn.Children(func() {
							myui.Text(c, p.label).FontSize(10.5).Font(FontMono).FontWeight(weight).TextColor(fg).NoWrap()
						})
						if btn.Clicked() {
							a.recordEditSnapshot()
							a.Recipe.ResizeW = tw
							a.Recipe.ResizeH = th
							a.cropUI.resizeExpanded = true
							a.resizeWDraft = strconv.Itoa(tw)
							a.resizeHDraft = strconv.Itoa(th)
						}
					}
				})
			}
		})
	})
}

func fitLongEdge(w, h, target int) (int, int) {
	if w <= 0 || h <= 0 || target <= 0 {
		return max(w, 1), max(h, 1)
	}
	if w >= h {
		return target, max(int(math.Round(float64(h)*float64(target)/float64(w))), 1)
	}
	return max(int(math.Round(float64(w)*float64(target)/float64(h))), 1), target
}

func (a *AppUI) buildCropComposeCard(c *myui.Context, drawerW float32) {
	st := a.State
	tr := a.tr()
	incContrast := st.Settings.IncreaseContrast

	base := a.Recipe.EffectiveCropBase()
	draft := a.effectiveDraftCrop()
	local := base.Relativize(draft)
	canMove := !local.IsFull()
	canExpand := !base.IsFull()

	composeCard := myui.Column(c.Key("qe-compose-card")).FillWidth().Padding(10).Gap(10)
	a.styleInspectorGroup(composeCard, inspectorGroupRadius)
	composeCard.Children(func() {
		// Upper block: Composition Grid Overlay
		myui.Column(c.Key("qe-grid-sec")).FillWidth().Gap(7).Children(func() {
			myui.Row(c).FillWidth().AlignItems(myui.Center).Children(func() {
				myui.Text(c, tr.CropGridLabel).FontSize(11.5).FontWeight(500).TextColor(ColorTextSecondary)
				myui.Spacer(c)
				if gridSC := a.scLabel(app.ShortcutCycleGrid); gridSC != "" {
					myui.Box(c).
						MinWidth(20).Height(18).Padding(0, 5).Center().
						Radius(4.5).
						Background(ColorKeyCapBg).
						Border(1, myui.RGBA(255, 255, 255, 0.09)).
						Shrink(0).
						Children(func() {
							myui.Text(c, gridSC).FontSize(10).Font(FontMono).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
						})
				}
			})
			track := myui.Column(c.Key("qe-grid-track")).
				FillWidth().Padding(3).Gap(2).
				Radius(9).
				Background(ColorMatteTrackBg).
				Border(1, myui.RGBA(255, 255, 255, 0.06))
			track.Children(func() {
				grids := []struct {
					m   uint8
					lbl string
				}{
					{0, tr.GridThirds},
					{1, tr.GridGolden},
					{2, tr.GridSpiral},
					{3, tr.GridDiag},
					{4, tr.GridCenter},
					{5, tr.GridNone},
				}
				columns := len(grids)
				if drawerW < 272 {
					columns = 3
				}
				for start := 0; start < len(grids); start += columns {
					myui.Row(c.Key(start)).FillWidth().Gap(2).Children(func() {
						for _, g := range grids[start:min(start+columns, len(grids))] {
							g := g
							act := a.cropUI.gridMode == g.m
							b := myui.Box(c.Key(fmt.Sprintf("qe-grid-%d", g.m))).
								Grow(1).Basis(0).MinWidth(0).Height(26).Center().
								Cursor(myui.CursorPointer).Label(g.lbl)
							hov := b.Hovered()
							b.Radius(6).Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true})
							switch {
							case act:
								borderA := float32(0.16)
								if incContrast {
									borderA = 0.30
								}
								b.Background(myui.RGBA(255, 255, 255, 0.165)).Border(1, myui.RGBA(255, 255, 255, borderA))
							case hov:
								b.Background(myui.RGBA(255, 255, 255, 0.075))
							}
							fg, weight := ColorTextSecondary, 500
							if act {
								fg, weight = myui.Hex("#FFFFFF"), 600
							} else if hov {
								fg = ColorTextPrimary
							}
							gridFont := float32(10.5)
							if columns == len(grids) && len(tr.GridThirds) > 0 && tr.GridThirds[0] < 0x80 {
								gridFont = 9.75
							}
							b.Children(func() {
								myui.Text(c, g.lbl).FontSize(gridFont).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
							})
							if b.Clicked() {
								if a.cropUI.gridMode == 2 && g.m == 2 {
									a.cropUI.spiralFlip = (a.cropUI.spiralFlip + 1) % 4
								}
								a.cropUI.gridMode = g.m
							}
						}
					})
				}
			})
		})

		inspectorInsetDivider(c, 0)

		// Lower block: Symmetrical 3-column Framing Actions strip
		cropActionBtn := func(key string, ico *myui.SVG, label, tip string, enabled bool) bool {
			btn := myui.Row(c.Key(key)).
				Grow(1).Basis(0).MinWidth(0).Height(30).Padding(0, 5).Gap(4).
				AlignItems(myui.Center).Justify(myui.Center).
				Radius(7).
				Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
				Tooltip(tip).
				Label(label)
			hov := enabled && btn.Hovered()
			txtCol := myui.RGBA(245, 245, 247, 0.34)
			icoCol := txtCol
			if enabled {
				btn.Cursor(myui.CursorPointer)
				txtCol = ColorTextPrimary
				icoCol = ColorTextSecondary
				if hov {
					btn.Background(myui.RGBA(255, 255, 255, 0.145))
					icoCol = ColorTextPrimary
				} else {
					btn.Background(myui.RGBA(255, 255, 255, 0.085))
				}
				if incContrast {
					btn.Border(1, myui.RGBA(255, 255, 255, 0.22))
				}
			} else {
				btn.Background(myui.RGBA(255, 255, 255, 0.025))
			}
			showIcon := drawerW >= 268
			btn.Children(func() {
				if showIcon {
					myui.Icon(c, ico).Size(12.5, 12.5).TextColor(icoCol).Shrink(0)
				}
				myui.Text(c, label).FontSize(11).FontWeight(500).TextColor(txtCol).SingleLine().MinWidth(0)
			})
			return enabled && btn.Clicked()
		}

		myui.Column(c.Key("qe-framing-sec")).FillWidth().Gap(7).Children(func() {
			myui.Text(c, tr.CropAlignHeading).FontSize(11.5).FontWeight(500).TextColor(ColorTextSecondary)
			myui.Row(c.Key("qe-framing-row")).FillWidth().Gap(5).Children(func() {
				if cropActionBtn("qe-align-center", IconAlignCenter, tr.CropCenterBtn, tr.CropCenterBtn, canMove) {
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
				if cropActionBtn("qe-fill-canvas", IconFullscreen, tr.CropFillCanvasBtn, tr.CropFillCanvasBtn, canMove) {
					a.Recipe.Aspect = editor.AspectFree
					a.Recipe.CustomAspect = 0
					a.setDraftCrop(base)
					st.Viewport.Fit()
				}
				if cropActionBtn("qe-expand-crop-base", IconImageFrame, tr.ExpandFullCropBtn, tr.ExpandFullCropTip, canExpand) {
					a.Recipe.ExpandCropBaseToFull()
					a.setDraftCrop(draft)
					st.Viewport.Fit()
				}
			})
		})
	})
}

func (a *AppUI) buildAdjustmentsSection(c *myui.Context, asset *decoder.Asset, drawerW float32) {
	tr := a.tr()

	var curHist cache.Histogram
	if a.histCache.valid {
		curHist = a.histCache.hist
	} else if asset != nil {
		curHist = a.metaStore.Get(a.State.Playlist.Current(), asset.Thumb).Hist
	}

	myui.Column(c.Key("qe-adjust-sec")).FillWidth().Gap(9).Children(func() {
		// Peer Darkroom Sub-Switcher right beneath the live Histogram: [ 光色调节 | 曲线 | 混色 HSL ]
		a.buildAdjustSubModeBar(c)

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
		fmtPct := func(v float64) string {
			return fmt.Sprintf("%d", int(math.Round(v)))
		}

		renderPresetsGroup := func() {
			myui.Column(c.Key("qe-presets-sec")).FillWidth().Gap(6).Children(func() {
				myui.Text(c, tr.PresetsHeading).FontSize(11).FontWeight(600).TextColor(ColorTextSecondary)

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
						{editor.FilmNordic, "cool", tr.PresetCool},
					},
					{
						{editor.FilmSilverBW, "mono", tr.PresetMono},
						{editor.FilmPunchy, "punch", tr.PresetPunch},
						{editor.FilmFuji, "fuji", tr.PresetFuji},
						{editor.FilmCinemaTeal, "cinema", tr.PresetCinema},
					},
				}
				grid := myui.Column(c.Key("film-preset-grid")).FillWidth().Gap(5)
				grid.Children(func() {
					for ri, rowItems := range presetRows {
						presetTrack := myui.Row(c.Key(fmt.Sprintf("film-preset-bar-%d", ri))).FillWidth().Gap(5)
						presetTrack.Children(func() {
							for _, fp := range rowItems {
								fp := fp
								active := a.isPresetActive(fp.p)
								b := myui.Box(c.Key("preset-" + fp.key)).
									Grow(1).Basis(0).MinWidth(0).Height(27).Center().
									Cursor(myui.CursorPointer).
									Label(fp.lbl)
								StyleSubtleBtn(b, 7, active, b.Hovered())
								fg, weight := ColorTextSecondary, 500
								if active {
									fg, weight = ColorTextPrimary, 600
								}
								b.Children(func() {
									myui.Text(c, fp.lbl).FontSize(10.5).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
								})
								if b.Clicked() {
									a.recordEditSnapshot()
									a.adjustUI.autoActive = false
									a.Recipe.ApplyPreset(fp.p)
								}
							}
						})
					}
				})

				if a.Recipe.ActivePreset != editor.FilmOriginal {
					prevAmt := a.Recipe.PresetAmount
					a.presetStrengthSlider(c, "sl-preset-amt", tr.PresetStrength, &a.Recipe.PresetAmount)
					if math.Abs(a.Recipe.PresetAmount-prevAmt) > 0.05 {
						a.Recipe.ApplyPresetWithAmount(a.Recipe.ActivePreset, a.Recipe.PresetAmount)
					}
				}
			})
		}

		renderLightGroup := func() {
			a.buildCollapsibleAdjustGroup(c, "grp-light", tr.LightGroupHeading, !a.adjustUI.collapseLight, a.Recipe.HasLightEdits(),
				func() { a.adjustUI.collapseLight = !a.adjustUI.collapseLight },
				func() {
					a.recordEditSnapshot()
					a.Recipe.ResetLight()
					a.adjustUI.autoActive = false
				},
				func() {
					a.darkroomSlider(c, "sl-exposure", tr.Exposure, tr.SliderResetTip, &a.Recipe.Exposure, -2.0, 2.0, fmtEV)
					a.darkroomSlider(c, "sl-contrast", tr.Contrast, tr.SliderResetTip, &a.Recipe.Contrast, -50, 50, fmtInt)
					a.darkroomSlider(c, "sl-highlights", tr.Highlights, tr.SliderResetTip, &a.Recipe.Highlights, -50, 50, fmtInt)
					a.darkroomSlider(c, "sl-shadows", tr.Shadows, tr.SliderResetTip, &a.Recipe.Shadows, -50, 50, fmtInt)
					a.darkroomSlider(c, "sl-whites", tr.Whites, tr.SliderResetTip, &a.Recipe.Whites, -50, 50, fmtInt)
					a.darkroomSlider(c, "sl-blacks", tr.Blacks, tr.SliderResetTip, &a.Recipe.Blacks, -50, 50, fmtInt)
				},
			)
		}

		renderColorGroup := func() {
			a.buildCollapsibleAdjustGroup(c, "grp-color", tr.ColorGroupHeading, !a.adjustUI.collapseColor, a.Recipe.HasColorGroupEdits(),
				func() { a.adjustUI.collapseColor = !a.adjustUI.collapseColor },
				func() {
					a.recordEditSnapshot()
					a.Recipe.ResetColorGroup()
					a.adjustUI.autoActive = false
				},
				func() {
					a.darkroomSliderTinted(c, "sl-warmth", tr.Warmth, tr.SliderResetTip, &a.Recipe.Warmth, -50, 50, fmtInt,
						myui.RGBA(56, 189, 248, 0.28), myui.RGBA(251, 191, 36, 0.30))
					a.darkroomSliderTinted(c, "sl-tint", tr.Tint, tr.SliderResetTip, &a.Recipe.Tint, -50, 50, fmtInt,
						myui.RGBA(52, 211, 153, 0.28), myui.RGBA(232, 121, 249, 0.28))
					a.darkroomSlider(c, "sl-vibrance", tr.Vibrance, tr.SliderResetTip, &a.Recipe.Vibrance, -50, 50, fmtInt)
					a.darkroomSlider(c, "sl-saturation", tr.Saturation, tr.SliderResetTip, &a.Recipe.Saturation, -50, 50, fmtInt)
				},
			)
		}

		renderDetailGroup := func() {
			a.buildCollapsibleAdjustGroup(c, "grp-optics", tr.OpticsGroupHeading, !a.adjustUI.collapseDetail, a.Recipe.HasDetailEdits(),
				func() { a.adjustUI.collapseDetail = !a.adjustUI.collapseDetail },
				func() {
					a.recordEditSnapshot()
					a.Recipe.ResetDetailOptics()
					a.adjustUI.autoActive = false
				},
				func() {
					a.darkroomSlider(c, "sl-clarity", tr.Clarity, tr.SliderResetTip, &a.Recipe.Clarity, -50, 50, fmtInt)
					a.darkroomSlider(c, "sl-dehaze", tr.Dehaze, tr.SliderResetTip, &a.Recipe.Dehaze, -50, 50, fmtInt)
					a.darkroomSlider(c, "sl-sharpness", tr.Sharpness, tr.SliderResetTip, &a.Recipe.Sharpness, 0, 100, fmtPct)
					a.darkroomSlider(c, "sl-vignette", tr.Vignette, tr.SliderResetTip, &a.Recipe.Vignette, -50, 50, fmtInt)
				},
			)
		}

		switch a.adjustUI.panelTab {
		case 1:
			// Tone Curve paired seamlessly with Tonal Light & Detail controls below (zero blank sidebar void)
			a.buildToneCurveEditor(c, curHist, drawerW)
			myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
			renderLightGroup()
			myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
			renderDetailGroup()
		case 2:
			// 6-Band HSL Mixer paired seamlessly with Global Color & Film Presets below (zero blank sidebar void)
			a.buildHSLMixerEditor(c)
			myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
			renderColorGroup()
			myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
			renderPresetsGroup()
		default:
			renderPresetsGroup()
			myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
			renderLightGroup()
			myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
			renderColorGroup()
			myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
			renderDetailGroup()
		}
	})
}

func (a *AppUI) buildCollapsibleAdjustGroup(
	c *myui.Context,
	key, title string,
	expanded, modified bool,
	onToggle func(),
	onReset func(),
	body func(),
) {
	tr := a.tr()
	myui.Column(c.Key(key)).FillWidth().Gap(7).Children(func() {
		hdr := myui.Row(c.Key(key + "-hdr")).
			FillWidth().Height(22).AlignItems(myui.Center).Gap(6)
		hdrHov := hdr.Hovered()

		hdr.Children(func() {
			toggleHit := myui.Row(c.Key(key + "-toggle")).
				Grow(1).FillHeight().AlignItems(myui.Center).Gap(5).
				Cursor(myui.CursorPointer).
				Label(title)
			chev := IconChevronRight
			if expanded {
				chev = IconChevronDown
			}
			titleCol := ColorTextSecondary
			if toggleHit.Hovered() {
				titleCol = ColorTextPrimary
			}
			toggleHit.Children(func() {
				myui.Icon(c, chev).Size(11, 11).TextColor(ColorTextMuted).Shrink(0)
				myui.Text(c, title).FontSize(11).FontWeight(600).TextColor(titleCol).NoWrap().Shrink(0)
				if modified {
					myui.Box(c).Size(5, 5).Radius(2.5).Background(ColorAccentCyan).Shrink(0)
				}
				myui.Spacer(c)
			})
			if toggleHit.Clicked() && onToggle != nil {
				onToggle()
			}

			if modified && (hdrHov || !expanded) {
				rst := myui.Box(c.Key(key+"-rst")).
					Size(20, 20).Radius(6).Center().
					Cursor(myui.CursorPointer).
					Tooltip(tr.ResetGroupTip).
					Label(tr.ResetGroupTip)
				if rst.Hovered() {
					rst.Background(ColorPillHover)
				}
				rst.Children(func() {
					myui.Icon(c, IconReset).Size(10.5, 10.5).TextColor(ColorTextSecondary)
				})
				if rst.Clicked() && onReset != nil {
					onReset()
				}
			}
		})

		if expanded && body != nil {
			myui.Column(c.Key(key + "-body")).FillWidth().Gap(7).Children(body)
		}
	})
}

func (a *AppUI) isPresetActive(p editor.FilmPreset) bool {
	if p == editor.FilmOriginal {
		return !a.Recipe.HasColorEdits() && a.Recipe.ActivePreset == editor.FilmOriginal
	}
	if a.Recipe.ActivePreset == p {
		return true
	}
	ref := editor.PresetBaseRecipe(p)
	return a.Recipe.ColorEqualApprox(ref)
}

func (a *AppUI) presetStrengthSlider(c *myui.Context, key, label string, value *float64) {
	col := myui.Column(c.Key(key)).FillWidth().Gap(4)
	col.Children(func() {
		var labelText, readout myui.Element
		myui.Row(c.Key(key + "-hdr")).FillWidth().AlignItems(myui.Center).Children(func() {
			labelText = myui.Text(c, label).FontSize(11.5).NoWrap().Shrink(0)
			myui.Spacer(c)
			readout = myui.Text(c, fmt.Sprintf("%d%%", int(math.Round(*value)))).FontSize(11).Font(FontMono).FontFeatures("tnum").NoWrap().Shrink(0)
		})
		prevVal := *value
		sl := myui.SliderBase(c.Key(key+"-base"), value, 0, 100).
			FillWidth().Height(18).Padding(0, 6).
			Cursor(myui.CursorPointer).
			Label(label)
		if sl.Pressed() {
			if a.activeSliderDrag != key {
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
		if sl.DoubleClicked() {
			a.recordEditSnapshot()
			*value = 100
		}
		hot := sl.Hovered() || sl.Pressed()
		nonZero := math.Abs(*value) >= 0.5
		labelColor, valueColor := ColorTextSecondary, ColorTextMuted
		if nonZero || hot || col.Hovered() {
			labelColor = ColorTextPrimary
		}
		if nonZero {
			valueColor = ColorAccentBright
		}
		labelText.TextColor(labelColor)
		readout.TextColor(valueColor)
		sl.Draw(func(p *myui.Painter, r myui.Rect) {
			midY := r.Y + r.H/2
			trackH := float32(3.0)
			pad := float32(6)
			trackW := max(r.W-2*pad, 1)
			trackX := r.X + pad
			p.Fill(myui.Rect{X: trackX, Y: midY - trackH/2, W: trackW, H: trackH}, myui.RGBA(255, 255, 255, 0.12), trackH/2)
			valT := clamp01F32(float32(*value / 100.0))
			thumbX := trackX + valT*trackW
			if thumbX-trackX > 0.5 {
				p.Fill(myui.Rect{X: trackX, Y: midY - trackH/2, W: thumbX - trackX, H: trackH}, ColorAccentCyan, trackH/2)
			}
			drawDarkroomSliderThumb(p, thumbX, midY, hot)
		})
	})
}

func (a *AppUI) darkroomSlider(c *myui.Context, key, label, resetTip string, value *float64, lo, hi float64, format func(float64) string) {
	a.darkroomSliderTinted(c, key, label, resetTip, value, lo, hi, format, myui.Transparent, myui.Transparent)
}

func (a *AppUI) darkroomSliderTinted(
	c *myui.Context,
	key, label, resetTip string,
	value *float64,
	lo, hi float64,
	format func(float64) string,
	leftTint, rightTint myui.Color,
) {
	col := myui.Column(c.Key(key)).FillWidth().Gap(3)
	nonZero := math.Abs(*value) > (hi-lo)*0.005

	col.Children(func() {
		var labelText myui.Element
		hdr := myui.Row(c.Key(key + "-hdr")).FillWidth().AlignItems(myui.Center).Gap(5)
		hdr.Children(func() {
			labelText = myui.Text(c, label).FontSize(12).NoWrap().Shrink(0)
			myui.Spacer(c)
			valColor := ColorTextMuted
			if nonZero {
				valColor = ColorAccentBright
			}
			myui.Text(c, format(*value)).FontSize(11.5).Font(FontMono).FontFeatures("tnum").TextColor(valColor).NoWrap().Shrink(0)

			if nonZero {
				rst := myui.Box(c.Key(key+"-rst")).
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
					a.Recipe.ActivePreset = editor.FilmOriginal
					a.adjustUI.autoActive = false
				}
			}
		})
		if hdr.DoubleClicked() && nonZero {
			a.recordEditSnapshot()
			*value = 0
			a.Recipe.ActivePreset = editor.FilmOriginal
			a.adjustUI.autoActive = false
		}

		prevVal := *value
		sl := myui.SliderBase(c.Key(key+"-base"), value, lo, hi).
			FillWidth().Height(19).Padding(0, 6).
			Cursor(myui.CursorPointer).
			Label(label)
		if sl.Pressed() {
			if a.activeSliderDrag != key {
				cur := *value
				*value = prevVal
				a.recordEditSnapshot()
				*value = cur
				a.activeSliderDrag = key
			}
			if math.Abs(*value-prevVal) > 1e-6 {
				a.Recipe.ActivePreset = editor.FilmOriginal
				a.adjustUI.autoActive = false
			}
		} else if a.activeSliderDrag == key {
			a.activeSliderDrag = ""
			a.pruneNoopTopSnapshot()
		}
		if sl.DoubleClicked() && math.Abs(*value) > (hi-lo)*0.001 {
			a.recordEditSnapshot()
			*value = 0
			a.Recipe.ActivePreset = editor.FilmOriginal
			a.adjustUI.autoActive = false
		}
		sl.HandleInput(func(ev myui.InputEvent) bool {
			if ev.Kind == myui.InputScroll {
				ev = a.normalizeScroll(ev)
				f := preciseSliderFactor(ev, dominantScroll(ev, -1))
				if f == 0 {
					return true
				}
				a.recordEditSnapshot()
				step := (hi - lo) * 0.02
				*value = clampF64(*value-step*f, lo, hi)
				a.Recipe.ActivePreset = editor.FilmOriginal
				a.adjustUI.autoActive = false
				return true
			}
			return false
		})

		hot := sl.Hovered() || sl.Pressed()
		labelColor := ColorTextSecondary
		if nonZero || hot || hdr.Hovered() {
			labelColor = ColorTextPrimary
		}
		labelText.TextColor(labelColor)
		hasTrackGrad := leftTint.A > 0 || rightTint.A > 0
		sl.Draw(func(p *myui.Painter, r myui.Rect) {
			midY := r.Y + r.H/2
			trackH := float32(3.0)
			pad := float32(6)
			trackW := max(r.W-2*pad, 1)
			trackX := r.X + pad
			trackRect := myui.Rect{X: trackX, Y: midY - trackH/2, W: trackW, H: trackH}

			if hasTrackGrad {
				p.FillGradient(trackRect, myui.LinearGradient{
					Angle: 90,
					From:  leftTint,
					To:    rightTint,
				}, trackH/2)
			} else {
				p.Fill(trackRect, myui.RGBA(255, 255, 255, 0.12), trackH/2)
			}

			zeroT := clamp01F32(float32((0 - lo) / (hi - lo)))
			zeroX := trackX + zeroT*trackW
			if lo < 0 && hi > 0 {
				p.Fill(myui.Rect{X: zeroX - 0.75, Y: midY - 3, W: 1.5, H: 6}, myui.RGBA(255, 255, 255, 0.22), 0.75)
			}

			valT := clamp01F32(float32((*value - lo) / (hi - lo)))
			thumbX := trackX + valT*trackW
			fillLeft := min(zeroX, thumbX)
			fillRight := max(zeroX, thumbX)
			if fillRight-fillLeft > 0.5 {
				p.Fill(myui.Rect{X: fillLeft, Y: midY - trackH/2, W: fillRight - fillLeft, H: trackH}, ColorAccentCyan, trackH/2)
			}

			drawDarkroomSliderThumb(p, thumbX, midY, hot)
		})
	})
}

func drawDarkroomSliderThumb(p *myui.Painter, x, y float32, hot bool) {
	knobR := float32(5)
	if hot {
		knobR = 6.2
		const haloR = 8.5
		p.Fill(myui.Rect{X: x - haloR, Y: y - haloR, W: 2 * haloR, H: 2 * haloR}, myui.RGBA(56, 189, 248, 0.18), haloR)
	}
	knob := myui.Rect{X: x - knobR, Y: y - knobR, W: 2 * knobR, H: 2 * knobR}
	p.Fill(knob, ColorTextPrimary, knobR)
	p.Stroke(knob, myui.RGBA(0, 0, 0, 0.35), knobR, 1)
}

// buildQuickEditStageOverlay mounts the clean non-overlapping stage layers:
//   - WB Eyedropper interactive loupe (when Adjust tab && wbPickerActive)
//   - Straighten Ruler reference line OR Crop 9-zone + 4 outer-corner rotation handles (when CropActive)
//   - Vector/Step/Text/Mosaic Annotation layer
//   - Split Compare draggable curtain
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
	if a.State.PureCanvas {
		a.cropDrag.handle = ""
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
		if a.cropUI.rulerActive {
			a.buildCropRulerOverlay(c, dst, asset)
		} else {
			a.buildCropInteractiveOverlay(c, dst, asset)
		}
	} else if !a.State.CropActive && a.adjustUI.wbPickerActive && !a.CompareHoldActive {
		a.buildWBEyedropperOverlay(c, dst, asset)
	}

	if a.buildAnnotateStage != nil {
		a.buildAnnotateStage(c, dst, asset)
	}

	if a.Recipe.SplitCompare && !a.CompareHoldActive {
		a.buildSplitCompareOverlay(c, dst)
	}
}

func (a *AppUI) sampleSourceThumbAtStagePos(dst myui.Rect, asset *decoder.Asset, localX, localY float32) (r, g, b float64, r8, g8, b8 uint8, ok bool) {
	if asset == nil || asset.Thumb == nil || dst.W <= 1 || dst.H <= 1 {
		return 0, 0, 0, 0, 0, 0, false
	}
	uvX := clampF64(float64((localX-dst.X)/dst.W), 0, 1)
	uvY := clampF64(float64((localY-dst.Y)/dst.H), 0, 1)

	crop := a.stageDisplayCrop()
	su := crop.Left + uvX*crop.Width()
	sv := crop.Top + uvY*crop.Height()

	rot := ((a.State.Viewport.Rotation90 % 360) + 360) % 360
	rotSteps := rot / 90
	ow, oh := float64(max(asset.Width, 1)), float64(max(asset.Height, 1))
	if rotSteps == 1 || rotSteps == 3 {
		ow, oh = oh, ow
	}
	if math.Abs(a.Recipe.StraightenDeg) > 0.005 || a.Recipe.HasPerspectiveEdits() {
		h0, h1, h2, _ := editor.BuildUVHomography(a.Recipe.StraightenDeg, a.Recipe.PerspectiveV, a.Recipe.PerspectiveH, ow/oh)
		su, sv = editor.EvalUVHomography(h0, h1, h2, su, sv)
	}
	if su < 0 || su > 1 || sv < 0 || sv > 1 {
		return 0, 0, 0, 0, 0, 0, false
	}
	if a.Recipe.FlipH {
		su = 1.0 - su
	}
	if a.Recipe.FlipV {
		sv = 1.0 - sv
	}
	var srcU, srcV float64
	switch rotSteps {
	case 1:
		srcU, srcV = sv, 1.0-su
	case 2:
		srcU, srcV = 1.0-su, 1.0-sv
	case 3:
		srcU, srcV = 1.0-sv, su
	default:
		srcU, srcV = su, sv
	}

	tb := asset.Thumb.Bounds()
	tw, th := tb.Dx(), tb.Dy()
	if tw <= 0 || th <= 0 {
		return 0, 0, 0, 0, 0, 0, false
	}
	cx := clampIntUI(int(math.Round(srcU*float64(tw-1))), 0, tw-1)
	cy := clampIntUI(int(math.Round(srcV*float64(th-1))), 0, th-1)

	// 3x3 spatial average suppresses ISO grain for rock-steady White Balance sampling
	var sr, sg, sb, cnt float64
	for dy := -1; dy <= 1; dy++ {
		py := tb.Min.Y + clampIntUI(cy+dy, 0, th-1)
		for dx := -1; dx <= 1; dx++ {
			px := tb.Min.X + clampIntUI(cx+dx, 0, tw-1)
			c := asset.Thumb.NRGBAAt(px, py)
			if c.A < 16 {
				continue
			}
			sr += float64(c.R)
			sg += float64(c.G)
			sb += float64(c.B)
			cnt++
		}
	}
	if cnt == 0 {
		return 0, 0, 0, 0, 0, 0, false
	}
	mr, mg, mb := sr/cnt, sg/cnt, sb/cnt
	return mr / 255.0, mg / 255.0, mb / 255.0, uint8(math.Round(mr)), uint8(math.Round(mg)), uint8(math.Round(mb)), true
}

// drawCrispLine renders an antialiased line segment at ANY angle (horizontal, vertical, or slanted).
// Note: myui.Painter.Line strictly paints axis-aligned H/V segments; StrokePath must be used for diagonals.
func drawCrispLine(p *myui.Painter, x0, y0, x1, y1, width float32, col myui.Color) {
	seg := (&myui.Path{}).MoveTo(x0, y0).LineTo(x1, y1).Cap(myui.RoundCap)
	p.StrokePath(seg, width, col)
}

// drawPrecisionReticle paints a single-layer Apple/Figma-style open-center hairline crosshair
// with zero center dot and zero Win32 monochrome cursor inversion artifacts.
func drawPrecisionReticle(p *myui.Painter, cx, cy float32) {
	const gap = float32(3.5)
	const arm = float32(6.0)
	var path myui.Path
	path.MoveTo(cx-gap-arm, cy).LineTo(cx-gap, cy)
	path.MoveTo(cx+gap, cy).LineTo(cx+gap+arm, cy)
	path.MoveTo(cx, cy-gap-arm).LineTo(cx, cy-gap)
	path.MoveTo(cx, cy+gap).LineTo(cx, cy+gap+arm)
	path.Cap(myui.RoundCap)
	p.StrokePath(&path, 2.6, myui.RGBA(0, 0, 0, 0.52))
	p.StrokePath(&path, 1.25, myui.RGBA(255, 255, 255, 0.95))
}

// drawOpticalSamplerLoupe paints a single-layer concentric color sampler ring with an unobstructed
// optical center window and live sampled color collar (zero duplicate OS crosshair or offset dot).
func drawOpticalSamplerLoupe(p *myui.Painter, cx, cy float32, swCol myui.Color) {
	// Outer contrast shadow + crisp white bezel
	p.Stroke(myui.Rect{X: cx - 14.5, Y: cy - 14.5, W: 29, H: 29}, myui.RGBA(0, 0, 0, 0.45), 14.5, 1.4)
	p.Stroke(myui.Rect{X: cx - 13.3, Y: cy - 13.3, W: 26.6, H: 26.6}, myui.RGBA(255, 255, 255, 0.95), 13.3, 1.3)
	// Concentric live-sampled color collar
	p.Stroke(myui.Rect{X: cx - 10.6, Y: cy - 10.6, W: 21.2, H: 21.2}, swCol, 10.6, 3.8)
	// Inner aperture rim keeping the exact center pixel crystal clear
	p.Stroke(myui.Rect{X: cx - 8.2, Y: cy - 8.2, W: 16.4, H: 16.4}, myui.RGBA(0, 0, 0, 0.42), 8.2, 1.0)
	p.Stroke(myui.Rect{X: cx - 7.4, Y: cy - 7.4, W: 14.8, H: 14.8}, myui.RGBA(255, 255, 255, 0.72), 7.4, 0.9)
	// Delicate outer cardinal alignment ticks
	var ticks myui.Path
	ticks.MoveTo(cx-18.0, cy).LineTo(cx-15.2, cy)
	ticks.MoveTo(cx+15.2, cy).LineTo(cx+18.0, cy)
	ticks.MoveTo(cx, cy-18.0).LineTo(cx, cy-15.2)
	ticks.MoveTo(cx, cy+15.2).LineTo(cx, cy+18.0)
	ticks.Cap(myui.RoundCap)
	p.StrokePath(&ticks, 2.2, myui.RGBA(0, 0, 0, 0.45))
	p.StrokePath(&ticks, 1.1, myui.RGBA(255, 255, 255, 0.90))
}

// buildStageToolPromptPill mounts a genuine aicsiy 3D Liquid Glass floating HUD capsule
// aligned cleanly in the top navigation bar slot (zero photo occlusion, matching top bar glass & height).
func (a *AppUI) buildStageToolPromptPill(c *myui.Context, key string, stageW float32, roaming bool, ico *myui.SVG, text string, onCancel func()) bool {
	topY := float32(12)
	pillH := float32(36)
	pillR := float32(18)
	if stageW < 880 {
		topY = 56
		pillH = 32
		pillR = 16
	}
	var pillHovered bool
	wrap := myui.Row(c.Key(key + "-wrap")).
		Absolute().Top(topY).Left(0).Width(stageW).
		Justify(myui.Center).AlignItems(myui.Center).
		PassThrough()
	wrap.Children(func() {
		pill := myui.Row(c.Key(key)).
			Height(pillH).MaxWidth(max(stageW-32, 180)).Padding(0, 6, 0, 13).Gap(7).
			AlignItems(myui.Center).
			Transition(myui.ElementTransition{
				Duration: 130 * time.Millisecond,
				Enter:    &myui.Motion{Y: -4},
			})
		pillHovered = pill.Hovered()
		a.styleStagePill(pill, pillR, roaming, false, false)
		pill.Children(func() {
			myui.Icon(c, ico).Size(13.5, 13.5).TextColor(ColorAccentCyan).Shrink(0)
			myui.Text(c, text).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary).SingleLine().TruncateMiddle().Shrink(1).MinWidth(0)

			closeBtn := myui.Box(c.Key(key+"-close")).
				Height(22).Padding(0, 7).Radius(11).Center().
				Cursor(myui.CursorPointer).
				Tooltip("Esc").
				Label("Esc")
			if closeBtn.Hovered() {
				closeBtn.Background(ColorPillHover)
			} else {
				closeBtn.Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder)
			}
			closeBtn.Children(func() {
				myui.Text(c, "Esc").FontSize(9.5).Font(FontMono).FontWeight(600).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
			})
			if closeBtn.Clicked() && onCancel != nil {
				onCancel()
			}
		})
	})
	return pillHovered
}

func (a *AppUI) buildWBEyedropperOverlay(c *myui.Context, dst myui.Rect, asset *decoder.Asset) {
	tr := a.tr()
	layer := myui.Box(c.Key("wb-picker-overlay")).
		Absolute().Fill().
		Label("WB Picker Overlay")

	ptrX, ptrY, overLayer := layer.PointerPosition()
	overImage := overLayer && ptrX >= dst.X && ptrX <= dst.X+dst.W && ptrY >= dst.Y && ptrY <= dst.Y+dst.H
	if overImage {
		layer.Cursor(myui.CursorNone)
		_, _, _, r8, g8, b8, ok := a.sampleSourceThumbAtStagePos(dst, asset, ptrX, ptrY)
		a.adjustUI.wbHoverValid = ok
		a.adjustUI.wbHoverR, a.adjustUI.wbHoverG, a.adjustUI.wbHoverB = r8, g8, b8
		a.adjustUI.wbHoverX, a.adjustUI.wbHoverY = ptrX, ptrY
	} else {
		layer.Cursor(myui.CursorDefault)
		a.adjustUI.wbHoverValid = false
	}

	layer.HitTest(func(x, y float32, r myui.Rect) bool {
		return x >= r.X+dst.X && x <= r.X+dst.X+dst.W && y >= r.Y+dst.Y && y <= r.Y+dst.Y+dst.H
	})

	layer.HandleInput(func(ev myui.InputEvent) bool {
		switch ev.Kind {
		case myui.InputPointerMove:
			_, _, _, r8, g8, b8, ok := a.sampleSourceThumbAtStagePos(dst, asset, ev.X, ev.Y)
			a.adjustUI.wbHoverValid = ok
			a.adjustUI.wbHoverR, a.adjustUI.wbHoverG, a.adjustUI.wbHoverB = r8, g8, b8
			a.adjustUI.wbHoverX, a.adjustUI.wbHoverY = ev.X, ev.Y
			return true
		case myui.InputPointerDown:
			if ev.Button == 0 {
				rf, gf, bf, _, _, _, ok := a.sampleSourceThumbAtStagePos(dst, asset, ev.X, ev.Y)
				if ok {
					wSolve, tSolve := editor.SolveWhiteBalanceEyedropper(rf, gf, bf)
					a.recordEditSnapshot()
					a.Recipe.Warmth = wSolve
					a.Recipe.Tint = tSolve
					a.Recipe.ActivePreset = editor.FilmOriginal
					a.adjustUI.autoActive = false
					a.adjustUI.wbPickerActive = false
					a.adjustUI.wbHoverValid = false
					a.histCache.valid = false
					c.Toast(fmt.Sprintf(tr.ToastWBPicked, int(math.Round(wSolve)), int(math.Round(tSolve))))
				}
				return true
			}
			if ev.Button == 2 {
				a.adjustUI.wbPickerActive = false
				a.adjustUI.wbHoverValid = false
				return true
			}
		}
		return false
	})

	layer.Draw(func(p *myui.Painter, r myui.Rect) {
		if overImage && a.adjustUI.wbHoverValid {
			hx := r.X + ptrX
			hy := r.Y + ptrY
			swCol := myui.RGB(a.adjustUI.wbHoverR, a.adjustUI.wbHoverG, a.adjustUI.wbHoverB)
			drawOpticalSamplerLoupe(p, hx, hy, swCol)
		}
	})
}

func (a *AppUI) buildCropRulerOverlay(c *myui.Context, dst myui.Rect, _ *decoder.Asset) {
	tr := a.tr()
	layer := myui.Box(c.Key("crop-ruler-overlay")).
		Absolute().Fill().
		Label("Straighten Ruler Overlay")

	minStageY := float32(52)
	maxStageY := max(a.State.StageH-92, minStageY+20)

	ptrX, ptrY, overLayer := layer.PointerPosition()
	overImage := overLayer && ptrY >= minStageY && ptrY <= maxStageY &&
		ptrX >= dst.X && ptrX <= dst.X+dst.W && ptrY >= dst.Y && ptrY <= dst.Y+dst.H
	if overImage || a.cropUI.rulerDragging {
		layer.Cursor(myui.CursorNone)
	} else {
		layer.Cursor(myui.CursorDefault)
	}

	layer.HitTest(func(x, y float32, r myui.Rect) bool {
		if a.cropUI.rulerDragging {
			return true
		}
		ly := y - r.Y
		if ly < minStageY || ly > maxStageY {
			return false
		}
		return x >= r.X+dst.X && x <= r.X+dst.X+dst.W && y >= r.Y+dst.Y && y <= r.Y+dst.Y+dst.H
	})

	layer.HandleInput(func(ev myui.InputEvent) bool {
		switch ev.Kind {
		case myui.InputPointerDown:
			if ev.Button == 0 {
				a.cropUI.rulerDragging = true
				a.cropUI.rulerX0, a.cropUI.rulerY0 = ev.X, ev.Y
				a.cropUI.rulerX1, a.cropUI.rulerY1 = ev.X, ev.Y
				return true
			}
			if ev.Button == 2 {
				a.cropUI.rulerActive = false
				a.cropUI.rulerDragging = false
				return true
			}
		case myui.InputPointerMove:
			if a.cropUI.rulerDragging {
				if ev.Button < 0 {
					a.cropUI.rulerDragging = false
					return false
				}
				a.cropUI.rulerX1, a.cropUI.rulerY1 = ev.X, ev.Y
				return true
			}
		case myui.InputPointerUp:
			if a.cropUI.rulerDragging {
				a.cropUI.rulerDragging = false
				dx := float64(a.cropUI.rulerX1 - a.cropUI.rulerX0)
				dy := float64(a.cropUI.rulerY1 - a.cropUI.rulerY0)
				if math.Hypot(dx, dy) >= 12.0 {
					delta := editor.AngleFromRulerLine(dx, dy)
					next := editor.SnapStraighten(a.Recipe.StraightenDeg + delta)
					a.recordEditSnapshot()
					a.Recipe.StraightenDeg = next
					a.dial.mode = DialModeStraighten
					a.cropUI.rulerActive = false
					c.Toast(fmt.Sprintf(tr.ToastRulerLeveled, delta))
				}
				return true
			}
		}
		return false
	})

	layer.Draw(func(p *myui.Painter, r myui.Rect) {
		// Subtle 6x6 leveling reference grid across photo
		gx0, gy0 := r.X+dst.X, r.Y+dst.Y
		for i := 1; i < 6; i++ {
			f := float32(i) / 6.0
			p.Line(gx0+dst.W*f, gy0, gx0+dst.W*f, gy0+dst.H, 1, myui.RGBA(255, 255, 255, 0.14))
			p.Line(gx0, gy0+dst.H*f, gx0+dst.W, gy0+dst.H*f, 1, myui.RGBA(255, 255, 255, 0.14))
		}

		if a.cropUI.rulerDragging {
			x0, y0 := r.X+a.cropUI.rulerX0, r.Y+a.cropUI.rulerY0
			x1, y1 := r.X+a.cropUI.rulerX1, r.Y+a.cropUI.rulerY1
			drawCrispLine(p, x0, y0, x1, y1, 3.4, myui.RGBA(0, 0, 0, 0.42))
			drawCrispLine(p, x0, y0, x1, y1, 1.7, myui.RGBA(255, 255, 255, 0.96))
			for _, pt := range [][2]float32{{x0, y0}, {x1, y1}} {
				p.Fill(myui.Rect{X: pt[0] - 4.0, Y: pt[1] - 4.0, W: 8, H: 8}, myui.Hex("#141720"), 4)
				p.Stroke(myui.Rect{X: pt[0] - 4.0, Y: pt[1] - 4.0, W: 8, H: 8}, myui.RGBA(255, 255, 255, 0.96), 4, 1.6)
			}

			dx, dy := float64(x1-x0), float64(y1-y0)
			if math.Hypot(dx, dy) >= 8 {
				delta := editor.AngleFromRulerLine(dx, dy)
				angSp := myui.Span{Text: fmt.Sprintf("%+.1f°", delta), Size: 11, Weight: 600, Font: FontMono, Color: ColorTextPrimary}
				aw, ah := p.MeasureText(0, angSp)
				mx, my := (x0+x1)*0.5+10, (y0+y1)*0.5-ah-12
				ab := myui.Rect{X: mx, Y: my, W: aw + 14, H: ah + 7}
				p.Fill(ab, myui.RGBA(18, 20, 26, 0.84), ab.H*0.5)
				p.Stroke(ab, ColorPillBorder, ab.H*0.5, 1)
				p.RichText(mx+7, my+3.5, 0, angSp)
			}
		} else if overImage {
			drawPrecisionReticle(p, r.X+ptrX, r.Y+ptrY)
		}
	})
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
	case "rot":
		return myui.CursorGrab
	default:
		return myui.CursorDefault
	}
}

// buildCropInteractiveOverlay renders the crop mask, composition guide lines (including Golden Spiral),
// 8 visual handles, 9 cursor-aware resize/move zones, AND 4 outer-corner freehand rotation zones!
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

	srcW, srcH := asset.SourceDimensions()
	ew, eh := a.State.Viewport.EffectiveSize(float32(srcW), float32(srcH))
	baseW := float64(ew) * base.Width()
	baseH := float64(eh) * base.Height()
	targetRatio := a.Recipe.EffectiveAspectRatio(baseW, baseH, float64(ew), float64(eh))

	cropLayer := myui.Box(c.Key("crop-overlay")).Absolute().Fill().PassThrough()

	applyCropDrag := func(winX, winY float32, mods myui.Modifiers) {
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

		effRatio := targetRatio
		// Holding Shift in Free aspect temporarily locks the starting crop's pixel aspect ratio
		if effRatio <= 0 && (mods&myui.Shift != 0) && dst.H > 0 {
			sw := a.cropDrag.startCrop.Width() * float64(dst.W)
			sh := a.cropDrag.startCrop.Height() * float64(dst.H)
			if sh > 1 {
				effRatio = sw / sh
			}
		}
		symmetric := mods&myui.Alt != 0
		constrained := editor.ConstrainCropResizeSymmetric(
			next, a.cropDrag.startCrop, a.cropDrag.handle,
			float64(dst.W), float64(dst.H), effRatio, symmetric,
		)
		a.setDraftCrop(base.SubCrop(constrained))
	}

	minStageY := float32(52)
	maxStageY := max(a.State.StageH-90, minStageY+20)
	maxStageX := max(a.State.StageW, 120)

	mountZone := func(part string, x, y, w, h float32) {
		isActive := a.cropDrag.handle == part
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
		cur := cursorForCropHandle(part)
		zone := myui.Box(c.Key("crop-hit-"+part)).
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
					applyCropDrag(x0+ev.X, y0+ev.Y, ev.Mods)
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

	// Capture One / Lightroom style outer-corner freehand rotation zones (strictly outside corner handles!)
	pivotX := dst.X + dst.W*0.5
	pivotY := dst.Y + dst.H*0.5
	mountOuterRotZone := func(key string, x, y, w, h float32) {
		activeKey := "rot-" + key
		isActive := a.cropDrag.handle == activeKey
		x0 := clamp32F(x, 0, maxStageX)
		y0 := clamp32F(y, minStageY, maxStageY)
		x1 := clamp32F(x+w, 0, maxStageX)
		y1 := clamp32F(y+h, minStageY, maxStageY)
		zw, zh := x1-x0, y1-y0
		if zw <= 2 || zh <= 2 {
			if !isActive {
				return
			}
			zw, zh = max(zw, 2), max(zh, 2)
		}
		cur := myui.CursorGrab
		if isActive {
			cur = myui.CursorGrabbing
		}
		zone := myui.Box(c.Key("crop-rot-"+key)).
			Absolute().Left(x0).Top(y0).Size(zw, zh).
			Cursor(cur).
			Tooltip(a.tr().StraightenDialTip)
		zone.HandleInput(func(ev myui.InputEvent) bool {
			switch ev.Kind {
			case myui.InputPointerDown:
				if ev.Button == 0 {
					a.recordEditSnapshot()
					a.cropDrag.handle = activeKey
					wx, wy := x0+ev.X, y0+ev.Y
					a.cropDrag.startAngle = a.Recipe.StraightenDeg
					a.cropDrag.startRad = math.Atan2(float64(wy-pivotY), float64(wx-pivotX))
					a.dial.mode = DialModeStraighten
					return true
				}
			case myui.InputPointerMove:
				if a.cropDrag.handle == activeKey {
					if ev.Button < 0 {
						a.cropDrag.handle = ""
						a.pruneNoopTopSnapshot()
						return false
					}
					wx, wy := x0+ev.X, y0+ev.Y
					curRad := math.Atan2(float64(wy-pivotY), float64(wx-pivotX))
					dDeg := (curRad - a.cropDrag.startRad) * 180.0 / math.Pi
					if dDeg > 180 {
						dDeg -= 360
					} else if dDeg < -180 {
						dDeg += 360
					}
					a.Recipe.StraightenDeg = editor.SnapStraighten(a.cropDrag.startAngle + dDeg)
					return true
				}
			case myui.InputPointerUp:
				if a.cropDrag.handle == activeKey {
					a.cropDrag.handle = ""
					a.pruneNoopTopSnapshot()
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
		const rotSz = float32(24)

		// 0. Four outer-corner freehand rotation zones (non-overlapping outside [cx0-halfCorner .. cx1+halfCorner])
		mountOuterRotZone("tl", cx0-halfCorner-rotSz, cy0-halfCorner-rotSz, rotSz, rotSz)
		mountOuterRotZone("tr", cx1+halfCorner, cy0-halfCorner-rotSz, rotSz, rotSz)
		mountOuterRotZone("bl", cx0-halfCorner-rotSz, cy1+halfCorner, rotSz, rotSz)
		mountOuterRotZone("br", cx1+halfCorner, cy1+halfCorner, rotSz, rotSz)

		// 1. Interior move zone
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
			activelyAdjusting := (a.cropDrag.handle != "" && a.cropDrag.handle != "split") || a.dial.dragging
			gridAlpha := float32(0.18)
			if activelyAdjusting {
				gridAlpha = 0.36
			}
			gridCol := myui.RGBA(255, 255, 255, gridAlpha)
			switch a.cropUI.gridMode {
			case 0: // Rule of thirds (plus fine horizon sub-grid when actively rotating/persp scrubbing!)
				p.Line(x0+cw/3, y0, x0+cw/3, y1, 1, gridCol)
				p.Line(x0+2*cw/3, y0, x0+2*cw/3, y1, 1, gridCol)
				p.Line(x0, y0+ch/3, x1, y0+ch/3, 1, gridCol)
				p.Line(x0, y0+2*ch/3, x1, y0+2*ch/3, 1, gridCol)
				if a.dial.dragging || strings.HasPrefix(a.cropDrag.handle, "rot-") {
					subCol := myui.RGBA(255, 255, 255, 0.12)
					for k := 1; k < 9; k++ {
						if k%3 == 0 {
							continue
						}
						fk := float32(k) / 9.0
						p.Line(x0+cw*fk, y0, x0+cw*fk, y1, 1, subCol)
						p.Line(x0, y0+ch*fk, x1, y0+ch*fk, 1, subCol)
					}
				}
			case 1: // Golden ratio (phi ~ 0.382 / 0.618)
				const phi1, phi2 = float32(0.381966), float32(0.618034)
				p.Line(x0+cw*phi1, y0, x0+cw*phi1, y1, 1, gridCol)
				p.Line(x0+cw*phi2, y0, x0+cw*phi2, y1, 1, gridCol)
				p.Line(x0, y0+ch*phi1, x1, y0+ch*phi1, 1, gridCol)
				p.Line(x0, y0+ch*phi2, x1, y0+ch*phi2, 1, gridCol)
			case 2: // Fibonacci Golden Spiral (4-orientation Shift+O support)
				drawGoldenSpiralOverlay(p, x0, y0, cw, ch, a.cropUI.spiralFlip, gridCol)
			case 3: // Diagonals (corner-to-corner X + subtle dark shadow for readability over bright highlights)
				diagShadow := myui.RGBA(0, 0, 0, gridAlpha*0.65)
				diagCol := myui.RGBA(255, 255, 255, min(gridAlpha+0.08, 0.52))
				drawCrispLine(p, x0, y0, x1, y1, 2.2, diagShadow)
				drawCrispLine(p, x0, y1, x1, y0, 2.2, diagShadow)
				drawCrispLine(p, x0, y0, x1, y1, 1.15, diagCol)
				drawCrispLine(p, x0, y1, x1, y0, 1.15, diagCol)
			case 4: // Center crosshair + reticle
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
				sp := myui.Span{Text: txt, Size: 10.5, Weight: 600, Color: ColorTextPrimary, Font: FontMono}
				tw, th := p.MeasureText(0, sp)
				br := myui.Rect{X: x0 + 8, Y: y0 + 8, W: tw + 14, H: th + 6}
				p.Fill(br, myui.RGBA(18, 18, 20, 0.78), br.H/2)
				p.Stroke(br, ColorPillBorder, br.H/2, 1)
				p.RichText(br.X+7, br.Y+3, 0, sp)
			}
		})
	})
}

// drawGoldenSpiralOverlay renders a C¹ tangent-continuous 8-stage Fibonacci Golden Spiral
// and its golden subdivision rectangles across any crop frame, supporting 4 quadrant orientations.
func drawGoldenSpiralOverlay(p *myui.Painter, x0, y0, cw, ch float32, flip uint8, col myui.Color) {
	if cw < 8 || ch < 8 {
		return
	}
	mapPt := func(u, v float64) (float32, float32) {
		switch flip % 4 {
		case 1:
			u = 1.0 - u
		case 2:
			u, v = 1.0-u, 1.0-v
		case 3:
			v = 1.0 - v
		}
		return x0 + float32(u)*cw, y0 + float32(v)*ch
	}

	const phi = 0.61803398875
	u0, v0, uw, vh := 0.0, 0.0, 1.0, 1.0
	subCol := myui.Color{R: col.R, G: col.G, B: col.B, A: uint8(float32(col.A) * 0.52)}

	var spiral myui.Path
	started := false

	addQuarterArc := func(cx, cy, rx, ry, aStart, aEnd float64) {
		const segs = 14
		for s := 0; s <= segs; s++ {
			t := float64(s) / float64(segs)
			ang := aStart + (aEnd-aStart)*t
			px, py := mapPt(cx+rx*math.Cos(ang), cy+ry*math.Sin(ang))
			if !started {
				spiral.MoveTo(px, py)
				started = true
			} else {
				spiral.LineTo(px, py)
			}
		}
	}

	for step := 0; step < 8; step++ {
		switch step % 4 {
		case 0:
			wCut := uw * phi
			sx0, sy0 := mapPt(u0+wCut, v0)
			sx1, sy1 := mapPt(u0+wCut, v0+vh)
			p.Line(sx0, sy0, sx1, sy1, 1, subCol)
			addQuarterArc(u0+wCut, v0+vh, wCut, vh, math.Pi, 1.5*math.Pi)
			u0 += wCut
			uw -= wCut
		case 1:
			hCut := vh * phi
			sx0, sy0 := mapPt(u0, v0+hCut)
			sx1, sy1 := mapPt(u0+uw, v0+hCut)
			p.Line(sx0, sy0, sx1, sy1, 1, subCol)
			addQuarterArc(u0, v0+hCut, uw, hCut, 1.5*math.Pi, 2.0*math.Pi)
			v0 += hCut
			vh -= hCut
		case 2:
			wCut := uw * phi
			rem := uw - wCut
			sx0, sy0 := mapPt(u0+rem, v0)
			sx1, sy1 := mapPt(u0+rem, v0+vh)
			p.Line(sx0, sy0, sx1, sy1, 1, subCol)
			addQuarterArc(u0+rem, v0, wCut, vh, 0, 0.5*math.Pi)
			uw = rem
		case 3:
			hCut := vh * phi
			rem := vh - hCut
			sx0, sy0 := mapPt(u0, v0+rem)
			sx1, sy1 := mapPt(u0+uw, v0+rem)
			p.Line(sx0, sy0, sx1, sy1, 1, subCol)
			addQuarterArc(u0+uw, v0+rem, uw, hCut, 0.5*math.Pi, math.Pi)
			vh = rem
		}
	}

	spiral.Cap(myui.RoundCap).Join(myui.RoundJoin)
	p.StrokePath(&spiral, 1.35, col)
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
			sp := myui.Span{Text: text, Font: FontUI, Size: 10.5, Weight: 600, Color: fg}
			tw, th := p.MeasureText(0, sp)
			rect := myui.Rect{X: bx, Y: by, W: tw + 14, H: th + 8}
			p.Fill(rect, myui.RGBA(18, 18, 20, 0.78), rect.H/2)
			p.Stroke(rect, ColorPillBorder, rect.H/2, 1)
			p.RichText(bx+7, by+4, 0, sp)
		}
		tr := a.tr()
		if splitX-dst.X > 76 {
			drawBadge(r.X+dst.X+10, r.Y+dst.Y+10, tr.OriginalBadge, false)
		}
		if (dst.X+dst.W)-splitX > 76 {
			sp := myui.Span{Text: tr.EditedBadgeShort, Font: FontUI, Size: 10.5, Weight: 600, Color: ColorAccentBright}
			tw, _ := p.MeasureText(0, sp)
			drawBadge(r.X+dst.X+dst.W-tw-24, r.Y+dst.Y+10, tr.EditedBadgeShort, true)
		}
	})
}

func dist2D(x0, y0, x1, y1 float32) float32 {
	return float32(math.Hypot(float64(x0-x1), float64(y0-y1)))
}
