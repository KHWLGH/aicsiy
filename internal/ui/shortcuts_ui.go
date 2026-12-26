package ui

import (
	"fmt"
	"strings"
	"time"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

// scLabel returns the active user-configured display string for id (or "" when unbound).
func (a *AppUI) scLabel(id app.ShortcutID) string {
	if a == nil || a.State == nil {
		return ""
	}
	return formatPlatformShortcutText(a.State.Settings.ShortcutLabel(id))
}

// stripTrailingShortcutSuffix removes a trailing " (...)" parenthetical from a localized tooltip
// so live rebinding or unbinding replaces hardcoded factory shortcut suffixes cleanly.
func stripTrailingShortcutSuffix(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, ")") {
		if idx := strings.LastIndex(s, " ("); idx > 0 {
			return s[:idx]
		}
	}
	return s
}

// tipSC formats a localized tooltip or button label with the current live shortcut(s),
// omitting the parenthetical completely when all referenced shortcuts are unbound/deleted.
func (a *AppUI) tipSC(base string, ids ...app.ShortcutID) string {
	if len(ids) == 1 {
		id := ids[0]
		_, unbound, isDef := a.State.Settings.ShortcutChord(id)
		if isDef && !unbound {
			return formatPlatformShortcutText(base)
		}
		stem := stripTrailingShortcutSuffix(base)
		lbl := a.scLabel(id)
		if unbound || lbl == "" {
			return stem
		}
		return stem + " (" + lbl + ")"
	}
	stem := stripTrailingShortcutSuffix(base)
	if len(ids) == 0 {
		return stem
	}
	var parts []string
	for _, id := range ids {
		if lbl := a.scLabel(id); lbl != "" {
			parts = append(parts, lbl)
		}
	}
	if len(parts) == 0 {
		return stem
	}
	return stem + " (" + strings.Join(parts, " / ") + ")"
}

// holdOriginalTip formats HoldOriginalTip with the live HoldOriginal shortcut (or omits the key mention when unbound).
func (a *AppUI) holdOriginalTip() string {
	tr := a.tr()
	lbl := a.scLabel(app.ShortcutHoldOriginal)
	_, unbound, isDef := a.State.Settings.ShortcutChord(app.ShortcutHoldOriginal)
	if isDef && !unbound {
		return tr.HoldOriginalTip
	}
	if unbound || lbl == "" {
		s := strings.ReplaceAll(tr.HoldOriginalTip, "按住 \\ 键或", "")
		s = strings.ReplaceAll(s, "\\ key or ", "")
		return s
	}
	return strings.ReplaceAll(tr.HoldOriginalTip, "\\", lbl)
}

// clipCornerTip formats BlackClipTip / WhiteClipTip with the live ClipWarn shortcut.
func (a *AppUI) clipCornerTip(baseFmt string, pct float32) string {
	base := fmt.Sprintf(baseFmt, pct)
	lbl := a.scLabel(app.ShortcutClipWarn)
	_, unbound, isDef := a.State.Settings.ShortcutChord(app.ShortcutClipWarn)
	if isDef && !unbound {
		return base
	}
	if unbound || lbl == "" {
		s := strings.ReplaceAll(base, "或按 J ", "")
		s = strings.ReplaceAll(s, " or press J", "")
		return s
	}
	s := strings.ReplaceAll(base, "按 J", "按 "+lbl)
	s = strings.ReplaceAll(s, "press J", "press "+lbl)
	return s
}

// shortcutActionTitle returns the human-readable localized title for any ShortcutID.
func (a *AppUI) shortcutActionTitle(id app.ShortcutID) string {
	tr := a.tr()
	switch id {
	case app.ShortcutPrevImage:
		return tr.ScPrevImage
	case app.ShortcutNextImage:
		return tr.ScNextImage
	case app.ShortcutFitStage:
		return tr.MenuFit
	case app.ShortcutActualSize:
		return tr.MenuActual
	case app.ShortcutFitWidth:
		return tr.ScFitWidth
	case app.ShortcutLockZoom:
		return tr.ScLockZoom
	case app.ShortcutAlphaGridMode:
		return tr.ScAlphaGridMode
	case app.ShortcutZoomIn:
		return tr.ScZoomIn
	case app.ShortcutZoomOut:
		return tr.ScZoomOut
	case app.ShortcutPureCanvas:
		return tr.HintPureCanvas
	case app.ShortcutFullscreen:
		return tr.MenuFullscreen
	case app.ShortcutInspector:
		return tr.MenuInspector
	case app.ShortcutFilmstrip:
		return tr.MenuFilmstrip
	case app.ShortcutPin:
		return tr.Pin
	case app.ShortcutPixelZoom:
		return tr.SetPixelTitle
	case app.ShortcutCycleBackdrop:
		return tr.MenuBackdrop
	case app.ShortcutTrashFile:
		return tr.MenuMoveToTrash
	case app.ShortcutPermDelete:
		return tr.ScPermDelete
	case app.ShortcutGallery:
		return tr.ScGallery
	case app.ShortcutDualCompare:
		return tr.ScDualCompare
	case app.ShortcutCompareFocus:
		return tr.ScCompareFocus
	case app.ShortcutCompareSwap:
		return tr.ScCompareSwap
	case app.ShortcutCompareLayout:
		return tr.ScCompareLayout
	case app.ShortcutCompareSync:
		return tr.ScCompareSync
	case app.ShortcutSlideshow:
		return tr.ScSlideshow
	case app.ShortcutRenameFile:
		return tr.ScRenameFile
	case app.ShortcutRefresh:
		return tr.ScRefresh
	case app.ShortcutTogglePlay:
		return tr.ScTogglePlay
	case app.ShortcutPrevFrame:
		return tr.ScPrevFrame
	case app.ShortcutNextFrame:
		return tr.ScNextFrame
	case app.ShortcutPixelInspector:
		return tr.ScPixelInspector
	case app.ShortcutQuickTriage:
		return tr.ScQuickTriage
	case app.ShortcutToggleDualPage:
		return tr.ScToggleDualPage
	case app.ShortcutCompareDiff:
		return tr.ScCompareDiff
	case app.ShortcutCullPick:
		return tr.ScCullPick
	case app.ShortcutCullReject:
		return tr.ScCullReject
	case app.ShortcutCullClear:
		return tr.ScCullClear
	case app.ShortcutCullRate0:
		return tr.CullRateClear
	case app.ShortcutCullRate1:
		return fmt.Sprintf(tr.ScCullRateFmt, 1)
	case app.ShortcutCullRate2:
		return fmt.Sprintf(tr.ScCullRateFmt, 2)
	case app.ShortcutCullRate3:
		return fmt.Sprintf(tr.ScCullRateFmt, 3)
	case app.ShortcutCullRate4:
		return fmt.Sprintf(tr.ScCullRateFmt, 4)
	case app.ShortcutCullRate5:
		return fmt.Sprintf(tr.ScCullRateFmt, 5)
	case app.ShortcutQuickEdit:
		return tr.HintQuickEdit
	case app.ShortcutCropTab:
		return tr.CropTool
	case app.ShortcutAnnotateTab:
		return tr.AnnotateTool
	case app.ShortcutHoldOriginal:
		return tr.HoldOriginal
	case app.ShortcutClipWarn:
		return tr.ClipWarnBtn
	case app.ShortcutSwapAspect:
		return stripTrailingShortcutSuffix(tr.SwapAspectTip)
	case app.ShortcutCycleGrid:
		return tr.CropGridLabel
	case app.ShortcutRotateCW:
		return tr.MenuRotateCW
	case app.ShortcutRotateCCW:
		return tr.MenuRotateCCW
	case app.ShortcutFlipH:
		return tr.FlipH
	case app.ShortcutFlipV:
		return tr.FlipV
	case app.ShortcutCopyRecipe:
		return tr.CopyRecipeBtn
	case app.ShortcutPasteRecipe:
		return tr.PasteRecipeBtn
	case app.ShortcutOpenImage:
		return tr.MenuOpenImage
	case app.ShortcutOpenNewWin:
		return tr.MenuOpenInNewWin
	case app.ShortcutNewWindow:
		return tr.MenuNewWindow
	case app.ShortcutCloseWindow:
		return tr.ScCloseWindow
	case app.ShortcutSave:
		return tr.SaveActionBtn
	case app.ShortcutSaveOverwrite:
		return tr.SaveOverwrite
	case app.ShortcutCopyImage:
		return tr.MenuCopyImage
	case app.ShortcutCopyFile:
		return tr.ScCopyFile
	case app.ShortcutPasteImage:
		return tr.PasteBtn
	case app.ShortcutPrint:
		return tr.ScPrint
	case app.ShortcutUndo:
		return tr.Undo
	case app.ShortcutRedo:
		return tr.Redo
	case app.ShortcutCommandPalette:
		return tr.HintCommands
	case app.ShortcutSettings:
		return tr.SettingsTitle
	default:
		return string(id)
	}
}

// matchShortcut checks whether id's active binding (or factory-default ergonomic aliases) fired on this frame.
func (a *AppUI) matchShortcut(c *myui.Context, id app.ShortcutID, allowRepeat bool) bool {
	if !allowRepeat && c.ShortcutRepeated() {
		return false
	}
	kc, unbound, isDef := a.State.Settings.ShortcutChord(id)
	if unbound || kc.IsEmpty() {
		return false
	}
	inText := c.FocusTakesText() || a.annotateUI.EditingText
	hasSysMod := kc.Mods&(myui.Ctrl|myui.Alt|myui.Super) != 0
	if inText && hasSysMod && isTextEditChord(kc) {
		return false
	}
	if (!inText || hasSysMod) && c.Shortcut(kc.Mods, kc.Key) {
		return true
	}
	if !isDef {
		return false
	}
	// Built-in ergonomic secondary keys active strictly when the shortcut remains at factory default,
	// aliases are enabled, and no primary shortcut in an overlapping scope claims the same chord:
	for _, al := range app.ShortcutAliasesFor(id) {
		if !a.State.Settings.IsAliasActive(al) {
			continue
		}
		alSysMod := al.Chord.Mods&(myui.Ctrl|myui.Alt|myui.Super) != 0
		if inText && alSysMod && isTextEditChord(al.Chord) {
			continue
		}
		if (!inText || alSysMod) && c.Shortcut(al.Chord.Mods, al.Chord.Key) {
			return true
		}
	}
	return false
}

func isTextEditChord(kc app.KeyChord) bool {
	if kc.Mods == myui.Cmd || kc.Mods == myui.Ctrl {
		switch kc.Key {
		case myui.KeyC, myui.KeyV, myui.KeyX, myui.KeyZ, myui.KeyY, myui.KeyA:
			return true
		}
	}
	if kc.Mods == (myui.Cmd|myui.Shift) || kc.Mods == (myui.Ctrl|myui.Shift) {
		if kc.Key == myui.KeyZ {
			return true
		}
	}
	return false
}

// matchOverlayShortcut checks whether an overlay backdrop received the active shortcut for id.
func (a *AppUI) matchOverlayShortcut(backdrop myui.Element, id app.ShortcutID) bool {
	kc, unbound, _ := a.State.Settings.ShortcutChord(id)
	if unbound || kc.IsEmpty() {
		return false
	}
	return backdrop.OverlayShortcut(kc.Mods, kc.Key)
}

// matchCycleGridReverse checks Shift + the CycleGrid key (used to flip Golden Spiral orientation).
func (a *AppUI) matchCycleGridReverse(c *myui.Context) bool {
	if c.ShortcutRepeated() {
		return false
	}
	kc, unbound, _ := a.State.Settings.ShortcutChord(app.ShortcutCycleGrid)
	if unbound || kc.IsEmpty() || kc.Mods&myui.Shift != 0 {
		return false
	}
	return c.Shortcut(kc.Mods|myui.Shift, kc.Key)
}

// isHoldOriginalKeyDown reports whether the user is holding the configured Hold-Original chord.
func (a *AppUI) isHoldOriginalKeyDown(c *myui.Context) bool {
	if c.FocusTakesText() || a.annotateUI.EditingText || a.recordingShortcut != "" {
		return false
	}
	kc, unbound, _ := a.State.Settings.ShortcutChord(app.ShortcutHoldOriginal)
	if unbound || kc.IsEmpty() {
		return false
	}
	const modMask = myui.Shift | myui.Ctrl | myui.Alt | myui.Super
	return c.KeyDown(kc.Key) && (c.Modifiers()&modMask) == (kc.Mods&modMask)
}

// toastShortcut updates a single coalesced toast (ID "shortcut-cfg") so rapid edits never stack multiple banners.
func (a *AppUI) toastShortcut(c *myui.Context, msg string) {
	t := myui.Toast{ID: "shortcut-cfg", Title: msg}
	if c != nil {
		c.AddToast(t)
		return
	}
	a.toastMu.Lock()
	replaced := false
	for i := range a.pendingToasts {
		if a.pendingToasts[i].ID == "shortcut-cfg" {
			a.pendingToasts[i] = t
			replaced = true
			break
		}
	}
	if !replaced {
		a.pendingToasts = append(a.pendingToasts, t)
	}
	a.toastMu.Unlock()
}

func (a *AppUI) buildSettingsShortcutsPane(c *myui.Context, bodyW float32) {
	st := a.State
	tr := a.tr()
	incContrast := a.effectiveIncreaseContrast()
	bindMinW := float32(96)
	searchPad, resetPad := float32(11), float32(12)
	rowPadLeft, rowPadRight, rowGap := settingsRowPadX, float32(16), float32(10)
	if bodyW < 430 {
		bindMinW = 82
		searchPad, resetPad = 8, 8
		rowPadLeft, rowPadRight, rowGap = 10, 8, 6
	}

	// Top filter & global Reset-All toolbar
	myui.Row(c.Key("set-sc-toolbar")).FillWidth().Gap(8).AlignItems(myui.Center).Children(func() {
		searchBox := myui.Row(c.Key("set-sc-search-box")).
			Grow(1).MinWidth(0).Height(36).Padding(0, searchPad).Gap(8).
			AlignItems(myui.Center).
			Radius(RadiusControl).
			Background(ColorSettingsCardBg).
			Border(1, ColorSettingsCardBorder)
		if searchBox.Pressed() && a.recordingShortcut != "" {
			a.recordingShortcut = ""
		}
		searchBox.Children(func() {
			myui.Icon(c, IconSearch).Size(13.5, 13.5).TextColor(ColorTextMuted).Shrink(0)
			myui.TextInputBase(c.Key("set-sc-search-inp"), &a.shortcutFilter).
				Grow(1).MinWidth(0).FontSize(12.5).Padding(0).
				Background(myui.Transparent).
				Border(0, myui.Transparent).
				FocusRingColor(myui.Transparent).
				TextColor(ColorTextPrimary).
				Placeholder(tr.ScSearchHint).
				Label(tr.ScSearchHint)
			if a.shortcutFilter != "" {
				clr := myui.Box(c.Key("set-sc-search-clr")).
					Size(18, 18).Radius(9).Center().Shrink(0).
					Cursor(myui.CursorPointer)
				if clr.Hovered() {
					clr.Background(ColorPillHover)
				}
				clr.Children(func() {
					myui.Icon(c, IconWinClose).Size(9, 9).TextColor(ColorTextMuted)
				})
				if clr.Clicked() {
					a.shortcutFilter = ""
				}
			}
		})

		hasCustom := st.Settings.HasCustomShortcuts()
		rstAll := myui.Row(c.Key("set-sc-reset-all")).
			Height(36).Padding(0, resetPad).Gap(6).
			AlignItems(myui.Center).
			Radius(RadiusControl).Shrink(0).
			Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
			Label(tr.ScResetAllBtn)
		if bodyW < 240 {
			rstAll.Tooltip(tr.ScResetAllBtn)
		}
		if hasCustom {
			rstAll.Cursor(myui.CursorPointer)
			if rstAll.Hovered() {
				rstAll.Background(ColorControlHoverBg).Border(1, ColorControlHoverBorder)
			} else {
				rstAll.Background(ColorControlFillBg).Border(1, ColorControlBorder)
			}
		} else {
			rstAll.Background(ColorSurfaceSubtle).Opacity(0.45)
		}
		rstAll.Children(func() {
			myui.Icon(c, IconReset).Size(12, 12).TextColor(ColorTextSecondary).Shrink(0)
			if bodyW >= 240 {
				myui.Text(c, tr.ScResetAllBtn).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
			}
		})
		if hasCustom && rstAll.Clicked() {
			a.recordingShortcut = ""
			st.Settings.ResetAllShortcuts()
			st.PersistSettings()
			a.toastShortcut(c, tr.ToastScResetAll)
		}
	})

	viewGroup := []app.ShortcutID{
		app.ShortcutPrevImage,
		app.ShortcutNextImage,
		app.ShortcutFitStage,
		app.ShortcutActualSize,
		app.ShortcutFitWidth,
		app.ShortcutLockZoom,
		app.ShortcutAlphaGridMode,
		app.ShortcutZoomIn,
		app.ShortcutZoomOut,
		app.ShortcutPureCanvas,
		app.ShortcutFullscreen,
		app.ShortcutInspector,
		app.ShortcutDualCompare,
		app.ShortcutFilmstrip,
		app.ShortcutPin,
		app.ShortcutPixelZoom,
		app.ShortcutCycleBackdrop,
		app.ShortcutGallery,
		app.ShortcutSlideshow,
		app.ShortcutTogglePlay,
		app.ShortcutPrevFrame,
		app.ShortcutNextFrame,
		app.ShortcutRenameFile,
		app.ShortcutRefresh,
		app.ShortcutTrashFile,
		app.ShortcutPermDelete,
		app.ShortcutPixelInspector,
		app.ShortcutQuickTriage,
		app.ShortcutToggleDualPage,
		app.ShortcutCullPick,
		app.ShortcutCullReject,
		app.ShortcutCullClear,
		app.ShortcutCullRate0,
		app.ShortcutCullRate1,
		app.ShortcutCullRate2,
		app.ShortcutCullRate3,
		app.ShortcutCullRate4,
		app.ShortcutCullRate5,
	}
	compareGroup := []app.ShortcutID{
		app.ShortcutCompareFocus,
		app.ShortcutCompareSwap,
		app.ShortcutCompareLayout,
		app.ShortcutCompareSync,
		app.ShortcutCompareDiff,
	}
	editGroup := []app.ShortcutID{
		app.ShortcutQuickEdit,
		app.ShortcutCropTab,
		app.ShortcutAnnotateTab,
		app.ShortcutHoldOriginal,
		app.ShortcutClipWarn,
		app.ShortcutSwapAspect,
		app.ShortcutCycleGrid,
		app.ShortcutRotateCW,
		app.ShortcutRotateCCW,
		app.ShortcutFlipH,
		app.ShortcutFlipV,
		app.ShortcutCopyRecipe,
		app.ShortcutPasteRecipe,
	}
	sysGroup := []app.ShortcutID{
		app.ShortcutOpenImage,
		app.ShortcutOpenNewWin,
		app.ShortcutNewWindow,
		app.ShortcutCloseWindow,
		app.ShortcutSave,
		app.ShortcutSaveOverwrite,
		app.ShortcutCopyImage,
		app.ShortcutCopyFile,
		app.ShortcutPasteImage,
		app.ShortcutPrint,
		app.ShortcutUndo,
		app.ShortcutRedo,
		app.ShortcutCommandPalette,
		app.ShortcutSettings,
	}

	q := strings.ToLower(strings.TrimSpace(a.shortcutFilter))
	matchesFilter := func(id app.ShortcutID) bool {
		if q == "" {
			return true
		}
		title := strings.ToLower(a.shortcutActionTitle(id))
		lbl := strings.ToLower(st.Settings.ShortcutLabel(id))
		return strings.Contains(title, q) || strings.Contains(lbl, q) || strings.Contains(string(id), q)
	}

	renderShortcutGroup := func(secTitle, cardKey string, ids []app.ShortcutID) {
		visible := make([]app.ShortcutID, 0, len(ids))
		for _, id := range ids {
			if matchesFilter(id) {
				visible = append(visible, id)
			}
		}
		if len(visible) == 0 {
			return
		}
		myui.Column(c.Key(cardKey + "-sec")).FillWidth().Gap(7).Children(func() {
			settingsSectionLabel(c, secTitle)
			settingsGroup(c, cardKey, incContrast, func() {
				for i, id := range visible {
					id := id
					if i > 0 {
						settingsDivider(c)
					}
					title := a.shortcutActionTitle(id)
					_, unbound, isDef := st.Settings.ShortcutChord(id)
					modified := !isDef
					disp := formatPlatformShortcutText(st.Settings.ShortcutLabel(id))
					recording := a.recordingShortcut == id

					row := myui.Row(c.Key("sc-row-"+string(id))).
						FillWidth().Height(48).Padding(0, rowPadRight, 0, rowPadLeft).Gap(rowGap).
						AlignItems(myui.Center)
					rowHov := row.Hovered()
					if recording {
						row.Background(ColorAccentCyan.Alpha(0.10))
					} else if rowHov {
						row.Background(ColorRowHoverBg)
					}

					row.Children(func() {
						// Left: Action name + subtle cyan modified indicator dot
						myui.Row(c).Grow(1).MinWidth(0).Gap(7).AlignItems(myui.Center).Children(func() {
							myui.Text(c, title).FontSize(13.5).FontWeight(500).TextColor(ColorTextPrimary).SingleLine().TruncateMiddle().MinWidth(0)
							if modified {
								myui.Box(c).Size(5.5, 5.5).Radius(3).Background(ColorAccentCyan).Shrink(0)
							}
						})

						// Per-row Reset to Default button (visible whenever modified or unbound)
						if modified {
							rstBtn := myui.Box(c.Key("sc-rst-"+string(id))).
								Size(24, 24).Radius(6).Center().Shrink(0).
								Cursor(myui.CursorPointer).
								Tooltip(tr.ScResetItemTip).
								Label(tr.ScResetItemTip + ": " + title)
							rstCol := ColorTextMuted
							if rstBtn.Hovered() {
								rstBtn.Background(ColorControlHoverBg)
								rstCol = ColorTextPrimary
							}
							rstBtn.Children(func() {
								myui.Icon(c, IconReset).Size(11.5, 11.5).TextColor(rstCol)
							})
							if rstBtn.Clicked() {
								a.recordingShortcut = ""
								displaced := st.Settings.ResetShortcut(id)
								st.PersistSettings()
								newDisp := st.Settings.ShortcutLabel(id)
								if displaced != "" {
									a.toastShortcut(c, fmt.Sprintf(tr.ToastScConflictFmt, title, newDisp, a.shortcutActionTitle(displaced)))
								} else {
									a.toastShortcut(c, fmt.Sprintf(tr.ToastScReboundFmt, title, newDisp))
								}
							}
						}

						// Per-row Delete / Unbind button (available whenever currently bound)
						if !unbound {
							delBtn := myui.Box(c.Key("sc-del-"+string(id))).
								Size(24, 24).Radius(6).Center().Shrink(0).
								Cursor(myui.CursorPointer).
								Tooltip(tr.ScDeleteItemTip).
								Label(tr.ScDeleteItemTip + ": " + title)
							delHov := delBtn.Hovered()
							delCol := ColorTextDisabled
							if delHov {
								delBtn.Background(ColorDangerSoft)
								delCol = ColorDangerText
							} else if rowHov || modified {
								delCol = ColorTextMuted
							}
							delBtn.Children(func() {
								myui.Icon(c, IconWinClose).Size(9.5, 9.5).TextColor(delCol)
							})
							if delBtn.Clicked() {
								a.recordingShortcut = ""
								st.Settings.DeleteShortcut(id)
								st.PersistSettings()
								a.toastShortcut(c, fmt.Sprintf(tr.ToastScDeletedFmt, title))
							}
						}

						// Interactive Keycap Recorder Pill
						bindKey := "sc-bind-" + string(id)
						if recording {
							bindKey = "sc-bind-rec-" + string(id)
						}
						bindBtn := myui.Row(c.Key(bindKey)).
							MinWidth(bindMinW).Height(27).Padding(0, 10).Gap(4).
							AlignItems(myui.Center).Justify(myui.Center).Shrink(0).
							Radius(RadiusControl).
							Focusable().InputMethod(false).
							FocusRingColor(myui.Transparent).
							Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
							Cursor(myui.CursorPointer).
							Tooltip(tr.ScClickToBind).
							Label(title + " Shortcut")
						if bodyW < 430 {
							bindBtn.MaxWidth(max(bindMinW, bodyW*0.36))
							if disp != "" && !recording {
								bindBtn.Tooltip(disp + " · " + tr.ScClickToBind)
							}
						}
						bindHov := bindBtn.Hovered()
						switch {
						case recording:
							bindBtn.Background(ColorAccentSoft).Border(1.5, ColorAccentCyan).
								AutoFocus().
								HandleInput(func(ev myui.InputEvent) bool {
									if ev.Kind != myui.InputKeyDown {
										return false
									}
									if ev.Key == myui.KeyEscape {
										a.recordingShortcut = ""
										return true
									}
									if !app.IsBindableKey(ev.Key) {
										// Ignore standalone modifier keydowns while waiting for main key
										return true
									}
									chord := app.KeyChord{Mods: ev.Mods, Key: ev.Key}
									displaced, shadowedAlias := st.Settings.SetShortcutWithAlias(id, chord)
									st.PersistSettings()
									a.recordingShortcut = ""
									newDisp := st.Settings.ShortcutLabel(id)
									if displaced != "" {
										a.toastShortcut(nil, fmt.Sprintf(tr.ToastScConflictFmt, title, newDisp, a.shortcutActionTitle(displaced)))
									} else if shadowedAlias != "" {
										a.toastShortcut(nil, fmt.Sprintf(tr.ToastScAliasShadowFmt, title, newDisp, a.shortcutActionTitle(shadowedAlias)))
									} else {
										a.toastShortcut(nil, fmt.Sprintf(tr.ToastScReboundFmt, title, newDisp))
									}
									return true
								})
						case unbound:
							if bindHov {
								bindBtn.Background(ColorControlHoverBg).Border(1, ColorControlHoverBorder)
							} else {
								bindBtn.Background(ColorMatteTrackBg).Border(1, ColorMatteBorder)
							}
						default:
							if bindHov {
								bindBtn.Background(ColorControlHoverBg).Border(1, ColorControlHoverBorder)
							} else {
								bindBtn.Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder)
							}
						}
						bindBtn.Children(func() {
							switch {
							case recording:
								myui.Text(c, tr.ScPressNewKey).FontSize(11).FontWeight(600).TextColor(ColorAccentBright).SingleLine().MinWidth(0)
							case unbound:
								myui.Text(c, tr.ScUnbound).FontSize(11).FontWeight(500).TextColor(ColorTextMuted).NoWrap().Shrink(0)
							default:
								myui.Text(c, disp).FontSize(11).FontWeight(600).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextPrimary).SingleLine().TruncateMiddle().MinWidth(0)
							}
						})
						if bindBtn.Clicked() {
							if a.recordingShortcut == id {
								a.recordingShortcut = ""
							} else {
								a.recordingShortcut = id
							}
						}
					})
				}
			})
		})
	}

	renderShortcutGroup(tr.CatViewing, "set-sc-view", viewGroup)
	renderShortcutGroup(tr.MenuDualCompare, "set-sc-compare", compareGroup)
	renderShortcutGroup(tr.HintQuickEdit, "set-sc-edit", editGroup)
	renderShortcutGroup(tr.SetSecFileSystem, "set-sc-sys", sysGroup)

	// Collapsible Secondary Ergonomic Keys section (shows all built-in secondary aliases + enable toggle)
	aliases := app.ShortcutAliases()
	visibleAliases := make([]app.ShortcutAliasDef, 0, len(aliases))
	for _, al := range aliases {
		if q == "" {
			visibleAliases = append(visibleAliases, al)
			continue
		}
		targetTitle := strings.ToLower(a.shortcutActionTitle(al.TargetID))
		aliasDisp := strings.ToLower(formatPlatformShortcutText(app.FormatChordDisplay(al.Chord)))
		if strings.Contains(targetTitle, q) || strings.Contains(aliasDisp, q) || strings.Contains(strings.ToLower(tr.ScAliasesHeading), q) {
			visibleAliases = append(visibleAliases, al)
		}
	}
	if len(visibleAliases) > 0 {
		aliasesEnabled := !st.Settings.DisableShortcutAliases
		expanded := a.shortcutAliasesExpanded || q != ""
		myui.Column(c.Key("set-sc-aliases-sec")).FillWidth().Gap(7).Children(func() {
			settingsGroup(c, "set-sc-aliases", incContrast, func() {
				hdrRow := myui.Row(c.Key("sc-aliases-hdr")).
					FillWidth().MinHeight(56).Padding(10, rowPadRight, 10, rowPadLeft).Gap(12).
					AlignItems(myui.Center)
				hdrRow.Children(func() {
					expBtn := myui.Row(c.Key("sc-aliases-expand")).
						Grow(1).MinWidth(0).Gap(10).AlignItems(myui.Center).
						Cursor(myui.CursorPointer).Label(tr.ScAliasesHeading)
					expBtn.Children(func() {
						chev := IconChevronRight
						if expanded {
							chev = IconChevronDown
						}
						myui.Icon(c, chev).Size(12, 12).TextColor(ColorTextMuted).Shrink(0)
						myui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							myui.Text(c, tr.ScAliasesHeading).FontSize(13.5).FontWeight(500).TextColor(ColorTextPrimary).SingleLine().TruncateMiddle()
							myui.Text(c, tr.ScAliasesSub).FontSize(11.5).LineHeight(1.3).TextColor(ColorTextMuted)
						})
					})
					if expBtn.Clicked() {
						a.shortcutAliasesExpanded = !a.shortcutAliasesExpanded
					}

					togWrap := myui.Box(c.Key("sc-aliases-toggle")).
						Padding(4).Cursor(myui.CursorPointer).Shrink(0).
						Label(tr.ScAliasesHeading + " Toggle")
					togWrap.Children(func() {
						settingsToggleSwitch(c, "sc-aliases-switch", aliasesEnabled, togWrap.Hovered(), togWrap.Pressed())
					})
					if togWrap.Clicked() {
						st.Settings.DisableShortcutAliases = !st.Settings.DisableShortcutAliases
						st.PersistSettings()
					}
				})

				if expanded {
					for _, al := range visibleAliases {
						settingsDivider(c)
						title := a.shortcutActionTitle(al.TargetID)
						disp := formatPlatformShortcutText(app.FormatChordDisplay(al.Chord))
						active := st.Settings.IsAliasActive(al)
						shadowedBy := st.Settings.AliasShadowedBy(al)
						row := myui.Row(c.Key("sc-alias-row-"+string(al.TargetID)+"-"+al.Spec)).
							FillWidth().Height(42).Padding(0, rowPadRight, 0, rowPadLeft+22).Gap(rowGap).
							AlignItems(myui.Center)
						if !aliasesEnabled {
							row.Opacity(0.55)
						}
						row.Children(func() {
							myui.Text(c, title).Grow(1).MinWidth(0).FontSize(12.5).FontWeight(400).TextColor(ColorTextSecondary).SingleLine().TruncateMiddle()
							if aliasesEnabled && (!active || shadowedBy != "") {
								myui.Box(c).Padding(2, 6).Radius(4).Background(ColorSurfaceSubtle).Shrink(0).Children(func() {
									myui.Text(c, tr.ScAliasShadowed).FontSize(10.5).TextColor(ColorTextMuted).NoWrap()
								})
							}
							myui.Row(c).MinWidth(min(bindMinW, 76)).Height(25).Padding(0, 8).
								AlignItems(myui.Center).Justify(myui.Center).Shrink(0).
								Radius(RadiusControl).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).
								Children(func() {
									myui.Text(c, disp).FontSize(11).FontWeight(500).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextSecondary).NoWrap()
								})
						})
					}
				}
			})
		})
	}
}
