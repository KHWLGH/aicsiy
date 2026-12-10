package ui

import (
	"context"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/platform"

	myui "github.com/egoist/mygo/ui"
)

type savePromptMode uint8

const (
	savePromptNone savePromptMode = iota
	savePromptExit
	savePromptSidebar
	savePromptSwitch
)

func (a *AppUI) clearSavePrompt() {
	a.savePrompt = savePromptNone
	a.pendingSwitchAction = nil
}

func (a *AppUI) initSaveModalOpts() {
	a.saveStripEXIF = !a.State.Settings.PreserveMetadata
}

// canOverwriteCurrent reports whether the active asset can safely be overwritten in place without
// destroying animations, multi-page frames, HDR dynamic range, or read-only/unencodable formats.
func (a *AppUI) canOverwriteCurrent() (bool, string) {
	tr := a.tr()
	curPath := a.State.Playlist.Current()
	if curPath == "" || app.IsTempClipboardPath(curPath) {
		return false, tr.SaveNoOverwriteTemp
	}
	_, asset, _ := a.State.CurrentAsset()
	if asset != nil {
		if asset.AnimDecoder != nil {
			return false, tr.SaveNoOverwriteAnim
		}
		if asset.HasPages() {
			return false, tr.SaveNoOverwriteMultiPage
		}
	}
	ext := filepath.Ext(curPath)
	if a.needsHDRCopy(ext) {
		return false, tr.SaveNoOverwriteHDR
	}
	if !editor.SupportsEncodeExt(ext) {
		label := strings.ToUpper(strings.TrimPrefix(ext, "."))
		if label == "" {
			label = "FILE"
		}
		return false, fmt.Sprintf(tr.SaveNoOverwriteFmt, label)
	}
	return true, ""
}

// continueNextUnsavedAfterSave advances to the next remaining dirty image and re-opens the switch
// confirmation sheet so multi-image close/switch actions never silently discard remaining edits.
func (a *AppUI) continueNextUnsavedAfterSave(next func()) {
	if !a.HasAnyUnsavedEdits() {
		if next != nil {
			next()
		}
		return
	}
	if a.JumpToNextUnsaved() {
		a.pendingSwitchAction = next
		a.initSaveModalOpts()
		a.savePrompt = savePromptSwitch
		return
	}
	// If remaining dirty entries aren't in the current playlist (e.g. from another folder),
	// keep the modal open with the pending action so the user explicitly chooses Discard All or Cancel.
	a.pendingSwitchAction = next
	a.initSaveModalOpts()
	a.savePrompt = savePromptSwitch
}

// guardUnsavedBeforeSwitch protects active Quick Edit / Annotate edits AND any other
// dirty images in sessionEdits before closing, re-opening, pasting, dropping, or switching.
func (a *AppUI) guardUnsavedBeforeSwitch(next func()) {
	if next == nil {
		return
	}
	a.commitPendingText()
	a.commitPendingCropIfActive()
	if a.HasAnyUnsavedEdits() {
		a.pendingSwitchAction = next
		a.initSaveModalOpts()
		a.savePrompt = savePromptSwitch
		return
	}
	if a.isEditingMode() {
		a.State.ExitQuickEdit()
	}
	next()
}

// RequestWindowClose is called by OS window close hooks (Alt+F4, taskbar close, titlebar ×).
// Returns true if the close may proceed immediately, or false if an unsaved-changes dialog was opened.
func (a *AppUI) RequestWindowClose(proceed func()) bool {
	a.commitPendingText()
	a.commitPendingCropIfActive()
	if !a.HasAnyUnsavedEdits() {
		return true
	}
	a.pendingSwitchAction = proceed
	a.initSaveModalOpts()
	a.savePrompt = savePromptSwitch
	return false
}

func (a *AppUI) hasUnsavedEdits() bool {
	return a.Recipe.IsModified() || a.hasPendingCrop() || a.editRotation90 != 0 || a.hasAnnotations()
}

// UnsavedImageCount returns the total number of images with unsaved edits across the entire window session.
func (a *AppUI) UnsavedImageCount() int {
	a.pruneStaleSessionEdits()
	cur := a.State.Playlist.Current()
	cnt := 0
	if cur != "" && a.hasUnsavedEdits() {
		cnt++
	}
	for p := range a.sessionEdits {
		if p != "" && !platform.EqualPath(p, cur) {
			cnt++
		}
	}
	return cnt
}

// HasAnyUnsavedEdits reports whether the current image OR any other image in sessionEdits has unsaved edits.
func (a *AppUI) HasAnyUnsavedEdits() bool {
	return a.UnsavedImageCount() > 0
}

// JumpToNextUnsaved navigates directly to another dirty image in sessionEdits so the user can review & save it.
func (a *AppUI) JumpToNextUnsaved() bool {
	a.pruneStaleSessionEdits()
	cur := a.State.Playlist.Current()
	files := a.State.Playlist.Files()
	for i, f := range files {
		if platform.EqualPath(f, cur) {
			continue
		}
		if _, _, dirty := a.findSessionEdit(f); dirty {
			a.clearSavePrompt()
			a.State.JumpTo(i)
			return true
		}
	}
	return false
}

// DiscardAllEdits discards edits on the active image AND clears all other dirty sessionEdits.
func (a *AppUI) DiscardAllEdits() {
	a.sessionEdits = make(map[string]*imageSession)
	a.discardCurrentEdits()
}

func (a *AppUI) discardCurrentEdits() {
	curPath := a.State.Playlist.Current()
	a.Recipe.Reset()
	a.adjustUI.autoActive = false
	a.adjustUI.resetTransient()
	a.cropUI.rulerActive = false
	a.cropUI.rulerDragging = false
	a.dial.mode = DialModeStraighten
	a.editRotation90 = 0
	a.State.Viewport.Rotation90 = 0
	a.State.Viewport.FlipH = false
	a.State.Viewport.FlipV = false
	a.stage.lastRotation90 = 0
	a.Annotations.ResetHard()
	a.annotateUI.SelectedIdx = -1
	a.annotateUI.EditingText = false
	a.annotateUI.TextDraft = ""
	a.annotateUI.clearMosaicCache()
	a.histCache.valid = false
	a.clearEditHistory()
	a.syncCropDraftFromRecipe()
	a.resizeWDraft = ""
	a.resizeHDraft = ""
	a.resizeLastW = 0
	a.resizeLastH = 0
	if curPath != "" {
		a.deleteSessionEdit(curPath)
	}
	a.State.Viewport.Fit()
}

// requestFinishEditing handles leaving Quick Edit ("完成" / Esc / E):
//   - If unmodified, exits cleanly to Inspect with zero friction.
//   - If modified, opens the Save / Save As / Don't Save confirmation sheet.
func (a *AppUI) requestFinishEditing() {
	a.commitPendingText()
	a.commitPendingCropIfActive()
	if !a.hasUnsavedEdits() {
		a.State.ExitQuickEdit()
		return
	}
	a.initSaveModalOpts()
	a.savePrompt = savePromptExit
}

// openSaveChoiceModal opens the unified Save confirmation sheet from the right-sidebar Save button or Ctrl+S.
func (a *AppUI) openSaveChoiceModal(_ *myui.Context) {
	a.commitPendingText()
	a.commitPendingCropIfActive()
	if !a.State.HasImage() {
		return
	}
	a.initSaveModalOpts()
	a.savePrompt = savePromptSidebar
}

// saveAsCopyDirect goes straight to the OS native Save File Dialog (which already provides native
// directory, filename, and format-filter selection) without popping up a redundant custom modal first.
func (a *AppUI) saveAsCopyDirect(c *myui.Context) {
	a.commitPendingText()
	a.commitPendingCropIfActive()
	if !a.State.HasImage() {
		return
	}
	a.saveAsCopyAndFinish(c)
}

func (a *AppUI) saveOverwriteAndFinish(c *myui.Context) {
	if ok, reason := a.canOverwriteCurrent(); !ok {
		if reason != "" {
			if c != nil {
				c.Toast(reason)
			} else {
				a.pushToast(reason)
			}
		}
		a.saveAsCopyAndFinish(c)
		return
	}
	stripEXIF := a.saveStripEXIF
	if a.savePrompt == savePromptNone {
		stripEXIF = !a.State.Settings.PreserveMetadata
	}
	next := a.pendingSwitchAction
	a.clearSavePrompt()
	// Do NOT exit Quick Edit before the atomic write succeeds; saveOverwriteCurrentWithOpts exits inside finish().
	a.saveOverwriteCurrentWithOpts(c, next, stripEXIF)
}

func (a *AppUI) saveAsCopyAndFinish(_ *myui.Context) {
	a.commitPendingCropIfActive()
	curPath := a.State.Playlist.Current()
	next := a.pendingSwitchAction
	if curPath == "" || a.State.Host == nil {
		a.clearSavePrompt()
		return
	}
	stripEXIF := a.saveStripEXIF
	if a.savePrompt == savePromptNone {
		stripEXIF = !a.State.Settings.PreserveMetadata
	}
	jpegQ := a.State.Settings.JPEGQuality
	fmtPref := a.State.Settings.ExportFormat
	savedSnap := a.currentEditSnapshot()
	recipe := a.Recipe
	rot90 := a.editRotation90
	anns := a.Annotations.Clone().Items
	visualEdited := recipe.HasColorEdits() || recipe.HasGeometryEdits() || recipe.HasResizeEdits() || len(anns) > 0
	suggested := a.suggestCopyPathWithPref(curPath, fmtPref)
	tr := a.tr()
	animFrame := a.captureCurrentAnimFrame()
	pageIdx := a.currentPageIndex()

	a.clearSavePrompt()

	a.State.Host.SaveFileDialog(suggested, func(dstPath string) {
		if dstPath == "" {
			return
		}
		release, ok := a.beginSaveJob(dstPath)
		if !ok {
			a.pushToast(tr.SaveInProgressToast)
			return
		}
		a.pushToast(tr.ToastSavingCopy)
		go func() {
			defer release()
			var data []byte
			var lossless bool
			dstExt := strings.ToLower(filepath.Ext(dstPath))
			srcExt := strings.ToLower(filepath.Ext(curPath))
			// Only use EXIF-tag lossless rotation when the user did NOT ask to strip EXIF metadata.
			if !stripEXIF && animFrame == nil && pageIdx == 0 && (srcExt == ".jpg" || srcExt == ".jpeg") && (dstExt == ".jpg" || dstExt == ".jpeg") &&
				recipe.CanLosslessRotateFlip(rot90, len(anns)) {
				if rawSrc, rerr := os.ReadFile(curPath); rerr == nil {
					if rotated, ok := editor.TryLosslessJPEGRotate(rawSrc, rot90, recipe.FlipH, recipe.FlipV); ok {
						data = rotated
						lossless = true
					}
				}
			}
			if data == nil {
				var src image.Image
				var err error
				if animFrame != nil {
					src = animFrame
				} else {
					src, _, err = decoder.DecodeSourcePage(context.Background(), curPath, pageIdx)
					if err != nil {
						a.pushToastError(tr.ToastSaveFailed + err.Error())
						return
					}
				}
				rendered := editor.RenderOutput(src, recipe, rot90, anns)
				data, err = editor.EncodeWithOptions(rendered, filepath.Ext(dstPath), editor.ExportOptions{
					Quality:          jpegQ,
					PreserveMetadata: !stripEXIF,
					StripEXIF:        stripEXIF,
					StripThumbnail:   visualEdited,
					SourcePath:       curPath,
				})
				if err != nil {
					a.pushToastError(tr.ToastSaveFailed + err.Error())
					return
				}
			}
			savedPath, err := editor.SaveCopyAtomic(curPath, dstPath, data)
			if err != nil {
				a.pushToastError(tr.ToastSaveFailed + err.Error())
				return
			}
			finish := func() {
				if platform.EqualPath(a.State.Playlist.Current(), curPath) {
					// Never discard newer post-save edits made while the Save File Dialog / async encode ran!
					if !a.hasPendingCrop() && a.snapshotsEqual(savedSnap, a.currentEditSnapshot()) {
						a.deleteSessionEdit(curPath)
						if a.isEditingMode() || a.hasUnsavedEdits() {
							a.discardCurrentEdits()
							a.State.ExitQuickEdit()
						}
					}
				} else if _, sess, hasSess := a.findSessionEdit(curPath); hasSess {
					if a.snapshotsEqual(savedSnap, editSnapshot{
						recipe:      sess.recipe,
						rotation90:  sess.rotation90,
						annotations: sess.annotations,
					}) {
						a.deleteSessionEdit(curPath)
					}
				}
				if next != nil {
					if a.HasAnyUnsavedEdits() {
						a.continueNextUnsavedAfterSave(next)
					} else {
						next()
					}
				}
			}
			if a.State.Host != nil {
				a.State.Host.Update(finish)
			} else {
				finish()
			}
			if lossless {
				a.pushToast(fmt.Sprintf(tr.ToastLosslessRotFmt, filepath.Base(savedPath)))
			} else {
				a.pushToast(fmt.Sprintf(tr.ToastSavedCopyFmt, filepath.Base(savedPath)))
			}
		}()
	})
}

func (a *AppUI) needsHDRCopy(ext string) bool {
	_, asset, _ := a.State.CurrentAsset()
	return asset != nil && asset.IsHDR() && !strings.EqualFold(ext, ".png")
}

func (a *AppUI) suggestCopyPath(path string) string {
	return a.suggestCopyPathWithPref(path, a.State.Settings.ExportFormat)
}

func (a *AppUI) suggestCopyPathWithPref(path, format string) string {
	if (format == "" || format == "auto") && a.needsHDRCopy(filepath.Ext(path)) {
		format = ".png"
	}
	return editor.SuggestCopyPathWithFormat(path, format)
}

func (a *AppUI) discardAndFinish(c *myui.Context) {
	next := a.pendingSwitchAction
	isSwitch := a.savePrompt == savePromptSwitch
	a.clearSavePrompt()
	if isSwitch {
		a.DiscardAllEdits()
	} else {
		a.discardCurrentEdits()
	}
	a.State.ExitQuickEdit()
	c.Toast(a.tr().ToastDiscardedEdits)
	if next != nil {
		next()
	}
}

const (
	saveSheetRadius = float32(20)
	saveSheetPad    = float32(10)
	saveRowRadius   = saveSheetRadius - saveSheetPad // 10 DIP strict Apple concentricity
)

// buildSaveConfirmModal renders the centered macOS Liquid Glass confirmation sheet offering:
//  1. Save As... (Primary highlighted — non-destructive default!)
//  2. Save to This Image (Secondary overwrite — hidden/guarded on animations, multi-page, HDR, and read-only formats)
//  3. Jump to Next Unsaved (when multiple session images are dirty)
//  4. Don't Save / Discard All
//  5. Cancel (Stay in Editor)
func (a *AppUI) buildSaveConfirmModal(c *myui.Context) {
	if a.savePrompt == savePromptNone {
		return
	}
	st := a.State
	tr := a.tr()
	winW, _ := c.Size()
	fileName := filepath.Base(st.Playlist.Current())
	dirty := a.hasUnsavedEdits()
	totalUnsaved := a.UnsavedImageCount()
	hasOtherUnsaved := totalUnsaved > 1 || (!dirty && totalUnsaved > 0)
	canOverwrite, overwriteReason := a.canOverwriteCurrent()

	title := tr.SavePromptExitTitle
	if a.savePrompt == savePromptSidebar {
		title = tr.SavePromptSidebarTitle
	}
	desc := fmt.Sprintf(tr.SavePromptDirtyDescFmt, fileName)
	if hasOtherUnsaved && a.savePrompt == savePromptSwitch {
		desc = fmt.Sprintf(tr.SavePromptMultiDescFmt, totalUnsaved, fileName)
	} else if !dirty {
		desc = fmt.Sprintf(tr.SavePromptCleanDescFmt, fileName)
	}

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("save-confirm-backdrop")).
			Absolute().Fill().
			Center().
			Padding(24, 16).
			Background(myui.RGBA(0, 0, 0, 0.42)).
			Modal()

		backdrop.Children(func() {
			panel := myui.Column(c.Key("save-confirm-panel")).
				Width(min(float32(412), max(winW-32, 290))).
				Padding(18, saveSheetPad, saveSheetPad, saveSheetPad).
				Gap(12).
				Clip().
				Transition(myui.ElementTransition{
					Duration: 120 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6},
				}).
				Role(myui.RoleDialog).
				Label(title)
			a.styleFloatingMenuPanel(panel, saveSheetRadius)

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside() {
				a.clearSavePrompt()
				return
			}
			if canOverwrite && a.matchOverlayShortcut(backdrop, app.ShortcutSaveOverwrite) {
				a.saveOverwriteAndFinish(c)
				return
			}

			panel.Children(func() {
				// Header (extra horizontal inset so title breathes cleanly above concentric action rows)
				myui.Row(c).FillWidth().Padding(0, 8, 2, 8).Gap(12).AlignItems(myui.Center).Children(func() {
					icoBox := myui.Box(c).Size(36, 36).Radius(10).Center().
						Background(myui.RGBA(255, 255, 255, 0.075)).
						Border(1, myui.RGBA(255, 255, 255, 0.10)).
						Shrink(0)
					icoBox.Children(func() {
						myui.Icon(c, IconSave).Size(16, 16).TextColor(ColorTextPrimary)
					})
					myui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						myui.Text(c, title).FontSize(14.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap()
						myui.Text(c, desc).FontSize(12).LineHeight(1.35).TextColor(ColorTextSecondary)
					})
				})

				// Single compact privacy switch: strip EXIF/GPS on this save only (format/path stay in the native OS Save dialog).
				if dirty || a.savePrompt == savePromptSidebar {
					stripRow := myui.Row(c.Key("save-opt-strip-exif")).
						FillWidth().Padding(9, 12).Gap(10).AlignItems(myui.Center).
						Radius(saveRowRadius).
						Transition(myui.ElementTransition{Duration: 90 * time.Millisecond, Colors: true}).
						Cursor(myui.CursorPointer).
						Background(myui.RGBA(0, 0, 0, 0.16)).
						Border(1, myui.RGBA(255, 255, 255, 0.06)).
						Label(tr.SaveStripEXIFLabel)
					if stripRow.Hovered() {
						stripRow.Background(myui.RGBA(255, 255, 255, 0.055)).Border(1, myui.RGBA(255, 255, 255, 0.10))
					}
					stripRow.Children(func() {
						cb := myui.Box(c).Size(16, 16).Center().Radius(4.5).Shrink(0)
						if a.saveStripEXIF {
							cb.Background(ColorAccentCyan)
						} else {
							cb.Background(myui.RGBA(255, 255, 255, 0.06)).Border(1, myui.RGBA(255, 255, 255, 0.22))
						}
						cb.Children(func() {
							if a.saveStripEXIF {
								myui.Icon(c, IconCheck).Size(11, 11).TextColor(myui.Hex("#0B1117"))
							}
						})
						myui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							myui.Text(c, tr.SaveStripEXIFLabel).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary)
							myui.Text(c, tr.SaveStripEXIFHint).FontSize(11).TextColor(ColorTextMuted)
						})
					})
					if stripRow.Clicked() {
						a.saveStripEXIF = !a.saveStripEXIF
					}
				}

				// Action Rows (strictly concentric with outer sheet: 20 - 10 = 10 DIP):
				//   1. Save As... (Primary highlighted — opens OS native Save File Dialog)
				//   2. Save to This Image (Secondary — safely guarded for animations/multi-page/HDR/read-only)
				//   3. Jump to Next Unsaved (when other session images are dirty)
				//   4. Don't Save / Discard All
				myui.Column(c).FillWidth().Gap(6).Children(func() {
					if dirty || a.savePrompt == savePromptSidebar {
						// 1. Save As... (Primary highlighted!)
						if saveModalOptionRow(c, "save-opt-save-as", IconSave, tr.SaveAsNewBtn, "", true, false).Clicked() {
							a.saveAsCopyAndFinish(c)
							return
						}

						// 2. Save to This Image (Secondary — safely guarded for animations/multi-page/HDR/read-only)
						if canOverwrite {
							if saveModalOptionRow(c, "save-opt-overwrite", IconCheck, tr.SaveToCurrentBtn, a.scLabel(app.ShortcutSaveOverwrite), false, false).Clicked() {
								a.saveOverwriteAndFinish(c)
								return
							}
						} else if overwriteReason != "" {
							myui.Box(c.Key("save-no-overwrite-hint")).
								FillWidth().Padding(8, 12).Radius(saveRowRadius).
								Background(myui.RGBA(255, 255, 255, 0.032)).
								Border(1, myui.RGBA(255, 255, 255, 0.07)).
								Children(func() {
									myui.Text(c, overwriteReason).FontSize(11).TextColor(ColorTextMuted)
								})
						}
					}

					if hasOtherUnsaved && a.savePrompt == savePromptSwitch {
						if saveModalOptionRow(c, "save-opt-jump-unsaved", IconArrowLeft, tr.SaveJumpUnsavedBtn, "", !dirty, false).Clicked() {
							a.JumpToNextUnsaved()
							return
						}
					}

					// 3. Don't Save / Discard All
					discardLbl := tr.DontSaveBtn
					if hasOtherUnsaved && a.savePrompt == savePromptSwitch {
						discardLbl = tr.DiscardAllBtn
					}
					if saveModalOptionRow(c, "save-opt-discard", IconReset, discardLbl, "", false, true).Clicked() {
						a.discardAndFinish(c)
						return
					}
				})

				// Footer Cancel Button (concentric corner radius with sheet bottom-right edge)
				myui.Row(c).FillWidth().Padding(2, 0, 0, 0).Justify(myui.End).Children(func() {
					cancelBtn := myui.Box(c.Key("save-opt-cancel")).
						Height(32).Padding(0, 16).Center().
						Radius(saveRowRadius).
						Transition(myui.ElementTransition{Duration: 90 * time.Millisecond, Colors: true}).
						Cursor(myui.CursorPointer).
						Label(tr.CancelBtn)
					cancelTextCol := ColorTextSecondary
					if cancelBtn.Hovered() {
						cancelBtn.Background(myui.RGBA(255, 255, 255, 0.13)).Border(1, myui.RGBA(255, 255, 255, 0.15))
						cancelTextCol = ColorTextPrimary
					} else {
						cancelBtn.Background(myui.RGBA(255, 255, 255, 0.065)).Border(1, myui.RGBA(255, 255, 255, 0.09))
					}
					cancelBtn.Children(func() {
						myui.Text(c, tr.CancelBtn).FontSize(12.5).FontWeight(500).TextColor(cancelTextCol).NoWrap().Shrink(0)
					})
					if cancelBtn.Clicked() {
						a.clearSavePrompt()
					}
				})
			})
		})
	})
}

func saveModalOptionRow(c *myui.Context, key string, ico *myui.SVG, title, shortcut string, primary, danger bool) myui.Element {
	row := myui.Row(c.Key(key)).
		FillWidth().Height(40).Padding(0, 12).Gap(10).
		AlignItems(myui.Center).
		Radius(saveRowRadius).
		Transition(myui.ElementTransition{Duration: 95 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Label(title)
	hov := row.Hovered()

	var bg, border, icoCol, titleCol myui.Color
	switch {
	case primary:
		bg = myui.RGBA(56, 189, 248, 0.20)
		border = myui.RGBA(125, 211, 252, 0.24)
		if hov {
			bg = myui.RGBA(56, 189, 248, 0.29)
			border = myui.RGBA(125, 211, 252, 0.38)
		}
		icoCol = ColorAccentBright
		titleCol = ColorTextPrimary
	case danger:
		bg = myui.RGBA(255, 255, 255, 0.042)
		border = myui.RGBA(255, 255, 255, 0.075)
		icoCol = myui.RGB(255, 105, 97)
		titleCol = icoCol
		if hov {
			bg = myui.RGBA(255, 69, 58, 0.16)
			border = myui.RGBA(255, 105, 97, 0.28)
			icoCol = myui.Hex("#FFD6D4")
			titleCol = icoCol
		}
	default:
		bg = myui.RGBA(255, 255, 255, 0.075)
		border = myui.RGBA(255, 255, 255, 0.09)
		if hov {
			bg = myui.RGBA(255, 255, 255, 0.13)
			border = myui.RGBA(255, 255, 255, 0.15)
		}
		icoCol = ColorTextPrimary
		titleCol = ColorTextPrimary
	}
	row.Background(bg).Border(1, border)

	row.Children(func() {
		myui.Box(c).Size(20, 20).Center().Shrink(0).Children(func() {
			myui.Icon(c, ico).Size(15, 15).TextColor(icoCol)
		})
		myui.Text(c, title).Grow(1).FontSize(13).FontWeight(500).TextColor(titleCol).NoWrap()
		if shortcut != "" {
			myui.Box(c).Padding(2, 6).Radius(5).
				Background(myui.RGBA(255, 255, 255, 0.065)).
				Border(1, myui.RGBA(255, 255, 255, 0.09)).
				Shrink(0).
				Children(func() {
					myui.Text(c, shortcut).FontSize(10.5).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextSecondary).NoWrap().Shrink(0)
				})
		}
	})
	return row
}

// isEditingMode reports whether Quick Edit or Annotate workspace is currently active.
func (a *AppUI) isEditingMode() bool {
	return a.State.Mode == app.ModeQuickEdit || a.State.Mode == app.ModeAnnotate
}
