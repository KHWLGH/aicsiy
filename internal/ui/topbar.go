package ui

import (
	"fmt"
	"path/filepath"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

var (
	topBarControlFg       = myui.RGBA(245, 245, 246, 0.80)
	topBarControlDisabled = myui.RGBA(245, 245, 246, 0.26)
)

// buildUnifiedTopBar renders the single full-width 44px docked desktop title/toolbar spanning 0..winW.
// When an image is loaded, flush full-height studio workspace tabs [ Gallery | View | Edit ] are
// anchored at exact mathematical window center (winW / 2), matching the right sidebar's underline tabs.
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

	// Seamless full-width 40px Windows 11 Photos titlebar/toolbar (zero horizontal dividing seam and
	// zero mid-bar zoom tint jump because zoomed photos & scrolled galleries clip cleanly below topBarHeight).
	bar := myui.Box(c.Key("unified-top-bar")).
		Absolute().Top(0).Left(0).Right(0).
		Height(topBarHeight)
	a.styleDockedChromeBar(bar, false, false)

	if alpha < 0.999 {
		bar.Opacity(alpha)
	}
	if alpha < 0.05 {
		bar.IgnoreInput(true)
	}
	barHovered := bar.Hovered()

	inlineTabs := editing && winW < 820

	bar.Children(func() {
		// Base full-width flex row for left/right controls & drag strip
		myui.Row(c.Key("unified-top-row")).
			Fill().Padding(0, rightInset, 0, leftInset).Gap(8).AlignItems(myui.Center).
			Children(func() {
				switch {
				case st.SettingsOpen:
					a.buildTopBarSettingsContents(c, tr)
				case !st.HasImage():
					a.buildTopBarWelcomeContents(c, tr)
				default:
					a.buildTopBarStudioRow(c, winW, stageW, imgW, imgH, insets, inlineTabs, tr)
				}

				// Authentic Windows 11 flush caption strip (with calm breathing room before Minimize; omitted on macOS)
				if a.showsCustomWindowControls(c) {
					myui.Box(c).Width(6).Shrink(0)
					a.buildInlineWindowControls(c)
				}
			})

		// True mathematical center (winW / 2) flush underline workspace tabs across all desktop widths.
		if !st.SettingsOpen && st.HasImage() && !inlineTabs {
			a.buildWorkspaceModeTabs(c, winW, false, tr)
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
	myui.Box(c).Width(4).Shrink(0)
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
		} else if IconBrandMark != nil {
			myui.Image(c, IconBrandMark).Size(17, 17).Radius(4).Shrink(0)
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
	if a.topSettingsBtn(c, "btn-settings-welcome", topBarBtnSize, tr).Clicked() {
		a.setSettingsOpen(!st.SettingsOpen)
	}
}

// buildTopBarStudioRow lays out the left and right edges of the 44px top bar around the
// dead-center flush workspace tabs (gracefully folding tabs inline below 720px in Edit mode).
func (a *AppUI) buildTopBarStudioRow(c *myui.Context, winW, stageW, imgW, imgH float32, insets app.SafeInsets, inlineTabs bool, tr *i18n.Strings) {
	st := a.State
	editing := a.isEditingMode()
	inGallery := st.GalleryOpen

	// Left edge: filename / gallery search (constrained so it never encroaches on the centered tabs)
	maxLeftW := clamp32F(winW*0.34-24, 96, 360)
	if inGallery && winW >= galleryFilterInTopBarMinW {
		maxLeftW = clamp32F(winW*0.38-24, 96, 460)
	}
	if editing && winW < 920 {
		maxLeftW = clamp32F(winW*0.24, 72, 200)
	}
	if inlineTabs {
		maxLeftW = clamp32F(winW*0.22, 64, 150)
	}
	myui.Row(c.Key("top-zone-left")).MaxWidth(maxLeftW).FillHeight().Gap(6).AlignItems(myui.Center).Shrink(1).MinWidth(0).Children(func() {
		if inGallery {
			a.buildTopBarGalleryLeft(c, winW, tr)
		} else {
			a.buildTopBarFileIdentity(c, winW, maxLeftW, tr)
		}
	})

	if inlineTabs {
		a.buildWorkspaceModeTabs(c, winW, true, tr)
	}

	// Draggable window spacer bridging left & right behind the pass-through centered tabs
	myui.Box(c.Key("top-drag-center")).Grow(1).MinWidth(4).FillHeight().DragWindow()

	// Right edge: contextual workspace tools
	myui.Row(c.Key("top-zone-right")).FillHeight().Gap(3).AlignItems(myui.Center).Shrink(0).Children(func() {
		switch {
		case inGallery:
			a.buildTopBarGalleryRight(c, winW, tr)
			if a.topSettingsBtn(c, "btn-gallery-settings", topBarBtnSize, tr).Clicked() {
				a.setSettingsOpen(!st.SettingsOpen)
			}
		case editing:
			a.buildTopBarEditRightTools(c, winW, stageW, imgW, imgH, insets, tr)
		default:
			if st.HasImage() && !st.Compare.Active {
				if topIconBtnWithLabel(c, "toggle-pixel-inspector", IconEyedropper, topBarBtnSize, a.pixelInsp.active, tr.PixelInspectorTitle, a.tipSC(tr.PixelInspectorTip, app.ShortcutPixelInspector)).Clicked() {
					a.togglePixelInspector(c)
				}
			}
			if st.HasImage() {
				if topIconBtn(c, "toggle-compare", IconCompare, topBarBtnSize, st.Compare.Active, a.tipSC(tr.DualCompareTip, app.ShortcutDualCompare)).Clicked() {
					if st.ToggleCompare() {
						c.Toast(tr.ToastCompareEntered)
					}
				}
			}
			if topIconBtn(c, "toggle-info", IconInfo, topBarBtnSize, st.SidebarOpen, a.tipSC(tr.InspectorTip, app.ShortcutInspector)).Clicked() {
				st.ToggleSidebar()
			}
			if a.topSettingsBtn(c, "btn-settings", topBarBtnSize, tr).Clicked() {
				a.setSettingsOpen(!st.SettingsOpen)
			}
		}
	})
}

type topBarIDCache struct {
	valid       bool
	curPath     string
	isArc       bool
	archivePath string
	lang        i18n.Lang
	titleTipSC  string
	idx         int
	total       int

	fileName   string
	titleTip   string
	counterStr string
}

func (a *AppUI) buildTopBarFileIdentity(c *myui.Context, winW, maxW float32, tr *i18n.Strings) {
	st := a.State
	curPath := st.Playlist.Current()
	isArc := st.Playlist.IsArchive()
	_, curAsset, _ := st.CurrentAsset()
	if st.Compare.Active {
		if fp := st.CompareFocusedPath(); fp != "" {
			curPath = fp
		}
		_, curAsset, _ = st.CompareAsset(st.Compare.Focus)
	}
	modified := a.hasUnsavedEdits()
	arcPath := ""
	if isArc {
		arcPath = st.Playlist.ArchivePath()
	}
	total := st.Playlist.Len()
	idx := -1
	if total > 1 {
		idx = st.Playlist.Index()
		if st.Compare.Active {
			if ci := st.Playlist.IndexOf(curPath); ci >= 0 {
				idx = ci
			}
		}
	}
	titleTipSC := a.tipSC(tr.TitleClickTip, app.ShortcutCommandPalette)
	tc := &a.topBarIDCache
	if !tc.valid ||
		tc.curPath != curPath ||
		tc.isArc != isArc ||
		tc.archivePath != arcPath ||
		tc.lang != st.Lang ||
		tc.titleTipSC != titleTipSC ||
		tc.idx != idx ||
		tc.total != total {
		tc.curPath = curPath
		tc.isArc = isArc
		tc.archivePath = arcPath
		tc.lang = st.Lang
		tc.titleTipSC = titleTipSC
		tc.idx = idx
		tc.total = total
		tc.fileName = archive.DisplayName(curPath)
		if isArc {
			tc.titleTip = filepath.Base(arcPath) + " · " + tc.fileName + "\n" + titleTipSC
		} else {
			tc.titleTip = tc.fileName + "\n" + titleTipSC
		}
		if total > 1 && idx >= 0 {
			tc.counterStr = fmt.Sprintf("%d/%d", idx+1, total)
		} else {
			tc.counterStr = ""
		}
		tc.valid = true
	}
	fileName := tc.fileName
	titleTip := tc.titleTip
	counterStr := tc.counterStr

	titleTrigger := myui.Row(c.Key("title-trigger")).
		Height(topBarBtnSize).MaxWidth(maxW).Padding(0, 7).Gap(6).
		AlignItems(myui.Center).Radius(topBarBtnRadius).
		Cursor(myui.CursorPointer).
		Tooltip(titleTip).Label(curPath)
	if titleTrigger.Hovered() {
		titleTrigger.Background(ColorChromeHoverBg)
	}
	if !isArc {
		a.attachFileDragOut(titleTrigger, curPath, curAsset)
	}
	titleTrigger.Children(func() {
		if winW >= 820 {
			if ico := getBrandIconBitmap(); ico != nil {
				myui.Image(c, ico).Size(15, 15).Radius(3.5).Shrink(0)
			}
		}
		if st.Compare.Active {
			myui.Box(c).Padding(1, 5).Radius(4).Background(ColorActiveNeutralBg).Shrink(0).Children(func() {
				myui.Text(c, compareSlotTag(st.Compare.Focus)).FontSize(9.5).FontWeight(700).Font(FontMono).TextColor(ColorAccentBright).NoWrap()
			})
		}
		myui.Text(c, fileName).
			FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).
			SingleLine().TruncateMiddle().Shrink(1).MinWidth(0)
		if counterStr != "" && winW >= 740 {
			myui.Text(c, counterStr).
				FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextMuted).NoWrap().Shrink(0)
		}
		if !a.isEditingMode() && curPath != "" && winW >= 680 {
			if cm := st.CullingMark(curPath); !cm.IsZero() {
				a.buildInlineCullingBadge(c, "topbar-cull-badge", cm)
			}
		}
		if isArc && winW >= 860 {
			badge := tr.ArchiveReadOnlyBadge
			if st.Playlist.IsArchiveEncrypted() {
				badge = tr.ArchiveEncryptedBadge
			}
			myui.Box(c).Padding(1, 5).Radius(4).Background(ColorActiveNeutralBg).Shrink(0).Children(func() {
				myui.Text(c, badge).FontSize(9.5).FontWeight(600).TextColor(ColorTextSecondary).NoWrap()
			})
		}
		if modified {
			myui.Box(c).Size(5.5, 5.5).Radius(2.75).Background(ColorAccentCyan).Shrink(0)
		}
		if curAsset != nil && curAsset.IsHDR() {
			myui.Box(c).Padding(1, 5).Radius(4).Background(ColorActiveNeutralBg).Shrink(0).Children(func() {
				myui.Text(c, "HDR").FontSize(9.5).FontWeight(700).Font(FontMono).TextColor(ColorAccentBright).NoWrap()
			})
		}
	})
	if titleTrigger.Clicked() {
		a.setPaletteOpen(true)
	}
}

// buildWorkspaceModeTabs renders flush, borderless full-height (44px) studio underline tabs
// [ Gallery | View | Edit ] mathematically centered at winW / 2 — unifying top workspace tabs
// with the right sidebar's [ Adjust | Crop | Annotate ] underline tab grammar.
func (a *AppUI) buildWorkspaceModeTabs(c *myui.Context, winW float32, inline bool, tr *i18n.Strings) {
	st := a.State
	showGallery := st.Playlist.Len() > 1
	editing := a.isEditingMode()
	inGallery := st.GalleryOpen
	inInspect := !inGallery && !editing

	// Collapse to clean icon-only tabs on compact widths where Edit/Gallery tools approach winW/2
	compact := inline || winW < 760 || (editing && winW < 960) || (inGallery && winW < 920)

	renderTabs := func() {
		tabsRow := myui.Row(c.Key("workspace-mode-switcher")).
			FillHeight().Gap(3).AlignItems(myui.Center).Shrink(0)

		tabBtn := func(key string, ico *myui.SVG, label, tip string, active bool, onClick func()) {
			btn := myui.Box(c.Key(key)).
				Height(30).Radius(topBarBtnRadius).Shrink(0).
				Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
				Cursor(myui.CursorPointer).
				Label(label)
			if tip != "" {
				btn.Tooltip(tip)
			}
			if compact {
				btn.Width(32)
			} else {
				btn.Padding(0, 12)
			}
			hov := btn.Hovered()
			pressed := btn.Pressed()
			fg := ColorTextMuted
			icoCol := ColorTextMuted
			weight := 500
			if active {
				fg = ColorTextPrimary
				icoCol = ColorTextPrimary
				weight = 600
				if hov {
					btn.Background(ColorChromeHoverBg)
				}
			} else if pressed {
				btn.Background(ColorActiveNeutralBg)
				fg = ColorTextPrimary
				icoCol = ColorTextPrimary
			} else if hov {
				btn.Background(ColorChromeHoverBg)
				fg = ColorTextSecondary
				icoCol = ColorTextSecondary
			}
			btn.Children(func() {
				myui.Row(c).FillHeight().Padding(0, 0, 2, 0).Gap(5).AlignItems(myui.Center).Justify(myui.Center).Children(func() {
					myui.Icon(c, ico).Size(14, 14).TextColor(icoCol).Shrink(0)
					if !compact {
						myui.Text(c, label).FontSize(12).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
					}
				})
				if active {
					// Signature Windows 11 Fluent 2 short centered 18×2.5px rounded accent pill tucked cleanly inside the tab
					myui.Row(c).Absolute().Bottom(1).Left(0).Right(0).Justify(myui.Center).PassThrough().Children(func() {
						myui.Box(c).Width(18).Height(2.5).Radius(1.25).Background(ColorAccentCyan)
					})
				}
			})
			if btn.Clicked() && onClick != nil && !a.saveInFlight.Load() {
				onClick()
			}
		}

		tabsRow.Children(func() {
			if showGallery {
				galTip := a.tipSC(tr.ModeGallery+" (G)", app.ShortcutGallery)
				tabBtn("toggle-gallery", IconGrid, tr.ModeGallery, galTip, inGallery, func() {
					if inGallery {
						st.GalleryOpen = false
						return
					}
					a.ToggleGallery()
				})
			}

			inspectTip := ""
			if compact {
				inspectTip = tr.ModeInspect
			} else if !inInspect {
				inspectTip = tr.ModeInspect + " (Esc)"
			}
			tabBtn("mode-btn-inspect", IconImageFrame, tr.ModeInspect, inspectTip, inInspect, func() {
				if inGallery {
					st.GalleryOpen = false
					return
				}
				if editing {
					a.requestFinishEditing()
				}
			})

			tabBtn("btn-edit", IconEditPen, tr.Edit, a.tipSC(tr.EditTip, app.ShortcutQuickEdit), editing, func() {
				if inGallery {
					st.GalleryOpen = false
				}
				if !editing {
					st.ToggleQuickEdit()
				}
			})
		})
	}

	if inline {
		renderTabs()
		return
	}

	overlay := myui.Row(c.Key("workspace-mode-overlay")).
		Absolute().Top(0).Bottom(0).Left(0).Right(0).
		Justify(myui.Center).AlignItems(myui.Stretch).
		PassThrough()
	overlay.Children(renderTabs)
}

func (a *AppUI) buildTopBarEditRightTools(c *myui.Context, winW, stageW, imgW, imgH float32, insets app.SafeInsets, tr *i18n.Strings) {
	st := a.State
	iconSize := topBarBtnSize
	if winW < 780 {
		iconSize = 26
	}

	// Inline active stage tool indicator (Ruler / WB Eyedropper) when plenty of room exists
	if st.Mode == app.ModeQuickEdit && !a.CompareHoldActive && winW >= 1140 {
		if st.CropActive && a.cropUI.rulerActive && !a.cropUI.rulerDragging {
			a.buildInlineTopToolHint(c, "ruler-stage-hint-pill", IconRuler, tr.RulerStageHint, func() {
				a.cropUI.rulerActive = false
				a.cropUI.rulerDragging = false
			})
			pillDivider(c, 2)
		} else if !st.CropActive && a.adjustUI.wbPickerActive {
			a.buildInlineTopToolHint(c, "wb-stage-hint-pill", IconEyedropper, tr.WBEyedropperHint, func() {
				a.adjustUI.wbPickerActive = false
				a.adjustUI.wbHoverValid = false
			})
			pillDivider(c, 2)
		}
	}

	const anchorID = "quickedit"
	canUndo := a.canUndo()
	canRedo := a.canRedo()

	a.buildZoomCluster(c, anchorID, stageW, st.StageH, imgW, imgH, insets, true)
	pillDivider(c, 2)
	if topActionIconBtn(c, anchorID+"-top-undo", IconUndo, iconSize, tr.Undo, !canUndo, a.tipSC(tr.Undo+" ("+cmdKeySymbol()+"Z)", app.ShortcutUndo)).Clicked() && canUndo {
		a.performUndo(c)
	}
	if topActionIconBtn(c, anchorID+"-top-redo", IconRedo, iconSize, tr.Redo, !canRedo, a.tipSC(tr.Redo+" ("+cmdKeySymbol()+"Y)", app.ShortcutRedo)).Clicked() && canRedo {
		a.performRedo(c)
	}
	a.buildHistoryPopoverButton(c)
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
		origBtn.Background(ColorActiveNeutralBg).Border(1, ColorActiveNeutralBorder)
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
	if a.topSettingsBtn(c, "btn-"+anchorID+"-settings", iconSize, tr).Clicked() {
		a.setSettingsOpen(!st.SettingsOpen)
	}
}

// buildFloatingStageToolHint renders the Straighten Ruler / WB Eyedropper hint gently floating
// at top-center of the stage on narrow / HiDPI windows (winW < 1140) where the top bar omits it.
func (a *AppUI) buildFloatingStageToolHint(c *myui.Context) {
	st := a.State
	winW, _ := c.Size()
	if winW >= 1140 || st.PureCanvas || st.Mode != app.ModeQuickEdit || a.CompareHoldActive {
		return
	}
	tr := a.tr()
	var (
		key      string
		ico      *myui.SVG
		text     string
		onCancel func()
	)
	if st.CropActive && a.cropUI.rulerActive && !a.cropUI.rulerDragging {
		key = "ruler-stage-hint-pill"
		ico = IconRuler
		text = tr.RulerStageHint
		onCancel = func() {
			a.cropUI.rulerActive = false
			a.cropUI.rulerDragging = false
		}
	} else if !st.CropActive && a.adjustUI.wbPickerActive {
		key = "wb-stage-hint-pill"
		ico = IconEyedropper
		text = tr.WBEyedropperHint
		onCancel = func() {
			a.adjustUI.wbPickerActive = false
			a.adjustUI.wbHoverValid = false
		}
	} else {
		return
	}
	myui.Row(c.Key(key + "-float-wrap")).
		Absolute().Top(topBarHeight+8).Left(12).Right(12).
		Justify(myui.Center).PassThrough().
		Children(func() {
			chip := myui.Row(c.Key(key)).
				Height(28).MaxWidth(max(st.StageW-24, 180)).Padding(0, 6, 0, 10).Gap(6).
				AlignItems(myui.Center)
			a.styleAcrylicPopover(chip, RadiusControl)
			chip.Children(func() {
				myui.Icon(c, ico).Size(12.5, 12.5).TextColor(ColorAccentBright).Shrink(0)
				myui.Text(c, text).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary).SingleLine().TruncateMiddle().Shrink(1).MinWidth(0)
				closeBtn := myui.Box(c.Key(key+"-close")).
					Height(18).Padding(0, 5).Radius(4).Center().Shrink(0).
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
		})
}

func (a *AppUI) buildInlineTopToolHint(c *myui.Context, key string, ico *myui.SVG, text string, onCancel func()) {
	chip := myui.Row(c.Key(key)).
		Height(26).Padding(0, 6, 0, 9).Gap(6).
		AlignItems(myui.Center).Radius(RadiusControl).
		Background(ColorActiveNeutralBg).Border(1, ColorActiveNeutralBorder)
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
		btn.Background(ColorActiveNeutralBg)
	} else if hov {
		btn.Background(ColorChromeHoverBg)
	}
	btn.Children(func() {
		if ico != nil {
			myui.Icon(c, ico).Size(13, 13).TextColor(ColorTextPrimary).Shrink(0)
		}
		myui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
	})
	return btn
}

func (a *AppUI) topSettingsBtn(c *myui.Context, key string, size float32, tr *i18n.Strings) myui.Element {
	tip := a.tipSC(tr.SettingsTip, app.ShortcutSettings)
	btn := topIconBtnWithLabel(c, key, IconSettings, size, a.State.SettingsOpen, tip, tip)
	if a.hasUnseenUpdateAvailable() {
		btn.Children(func() {
			myui.Box(c).Absolute().Top(4).Right(4).Size(5.5, 5.5).Radius(2.75).Background(ColorAccentCyan).PassThrough()
		})
	}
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
		btn.Background(ColorActiveNeutralBg)
	} else if hovered {
		btn.Background(ColorChromeHoverBg)
	}
	fg := topBarControlFg
	if active || hovered {
		fg = ColorTextPrimary
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(14, 14).TextColor(fg)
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
		myui.Icon(c, ico).Size(14, 14).TextColor(fg)
	})
	return btn
}
