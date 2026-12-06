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

	myui "github.com/egoist/mygo/ui"
)

type savePromptMode uint8

const (
	savePromptNone savePromptMode = iota
	savePromptExit
	savePromptSidebar
	savePromptSwitch
	savePromptSaveAs
)

func (a *AppUI) clearSavePrompt() {
	a.savePrompt = savePromptNone
	a.pendingSwitchAction = nil
}

func (a *AppUI) initSaveModalOpts() {
	a.saveStripEXIF = !a.State.Settings.PreserveMetadata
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
	cur := a.State.Playlist.Current()
	cnt := 0
	if cur != "" && a.hasUnsavedEdits() {
		cnt++
	}
	for p := range a.sessionEdits {
		if p != "" && !strings.EqualFold(p, cur) {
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
	cur := a.State.Playlist.Current()
	files := a.State.Playlist.Files()
	for i, f := range files {
		if strings.EqualFold(f, cur) {
			continue
		}
		if _, dirty := a.sessionEdits[f]; dirty {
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
	a.clearEditHistory()
	a.syncCropDraftFromRecipe()
	if curPath != "" {
		delete(a.sessionEdits, curPath)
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

// openSaveAsModal opens the lightweight Save As modal (available even on unmodified images) so users can
// toggle per-save EXIF/GPS stripping and export a new copy without ever altering the original file.
func (a *AppUI) openSaveAsModal(_ *myui.Context) {
	a.commitPendingText()
	a.commitPendingCropIfActive()
	if !a.State.HasImage() {
		return
	}
	a.initSaveModalOpts()
	a.savePrompt = savePromptSaveAs
}

func (a *AppUI) saveOverwriteAndFinish(c *myui.Context) {
	curPath := a.State.Playlist.Current()
	ext := filepath.Ext(curPath)
	if a.needsHDRCopy(ext) {
		a.saveAsCopyAndFinish(c)
		return
	}
	if curPath != "" && !editor.SupportsEncodeExt(ext) {
		a.toastError(c, a.tr().ToastSaveFailed+"unsupported format "+ext)
		return
	}
	stripEXIF := a.saveStripEXIF
	if a.savePrompt == savePromptNone {
		stripEXIF = !a.State.Settings.PreserveMetadata
	}
	next := a.pendingSwitchAction
	a.clearSavePrompt()
	a.State.ExitQuickEdit()
	a.saveOverwriteCurrentWithOpts(c, next, stripEXIF)
}

func (a *AppUI) saveAsCopyAndFinish(_ *myui.Context) {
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
	recipe := a.Recipe
	rot90 := a.editRotation90
	anns := a.Annotations.Clone().Items
	jpegQ := a.State.Settings.JPEGQuality
	visualEdited := recipe.HasColorEdits() || recipe.HasGeometryEdits() || recipe.HasResizeEdits() || len(anns) > 0
	suggested := a.suggestCopyPath(curPath)
	tr := a.tr()
	animFrame := a.captureCurrentAnimFrame()

	a.clearSavePrompt()

	a.State.Host.SaveFileDialog(suggested, func(dstPath string) {
		if dstPath == "" {
			return
		}
		a.pushToast(tr.ToastSavingCopy)
		go func() {
			var data []byte
			var lossless bool
			dstExt := strings.ToLower(filepath.Ext(dstPath))
			srcExt := strings.ToLower(filepath.Ext(curPath))
			// Only use EXIF-tag lossless rotation when the user did NOT ask to strip EXIF metadata.
			if !stripEXIF && animFrame == nil && (srcExt == ".jpg" || srcExt == ".jpeg") && (dstExt == ".jpg" || dstExt == ".jpeg") &&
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
					src, _, err = decoder.DecodeSource(context.Background(), curPath)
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
				delete(a.sessionEdits, curPath)
				if a.State.Playlist.Current() == curPath && (a.isEditingMode() || a.hasUnsavedEdits()) {
					a.discardCurrentEdits()
					a.State.ExitQuickEdit()
				}
				if next != nil {
					next()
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
	format := a.State.Settings.ExportFormat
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

// buildSaveConfirmModal renders the centered Liquid Glass confirmation sheet offering:
//  1. Save to This Image (Overwrite Original)
//  2. Save As... (Export Copy)
//  3. Don't Save (Discard & Exit)
//  4. Cancel (Stay in Editor)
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

	title := tr.SavePromptExitTitle
	switch a.savePrompt {
	case savePromptSidebar:
		title = tr.SavePromptSidebarTitle
	case savePromptSaveAs:
		title = tr.SavePromptSaveAsTitle
	}
	desc := fmt.Sprintf(tr.SavePromptDirtyDescFmt, fileName)
	if a.savePrompt == savePromptSaveAs {
		desc = fmt.Sprintf(tr.SavePromptSaveAsDescFmt, fileName)
	} else if hasOtherUnsaved && a.savePrompt == savePromptSwitch {
		desc = fmt.Sprintf(tr.SavePromptMultiDescFmt, totalUnsaved, fileName)
	} else if !dirty {
		desc = fmt.Sprintf(tr.SavePromptCleanDescFmt, fileName)
	}

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("save-confirm-backdrop")).
			Absolute().Fill().
			Center().
			Padding(24, 16).
			Background(myui.RGBA(6, 8, 12, 0.48)).
			Modal()

		backdrop.Children(func() {
			panel := myui.Column(c.Key("save-confirm-panel")).
				Width(min(float32(404), max(winW-32, 280))).Padding(22, 22, 18, 22).Gap(16).
				Clip().
				Transition(myui.ElementTransition{
					Duration: 125 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6},
				}).
				Role(myui.RoleDialog).
				Label(title)
			a.styleFloatingMenuPanel(panel, 16)

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside() {
				a.clearSavePrompt()
				return
			}
			if a.savePrompt != savePromptSaveAs && a.matchOverlayShortcut(backdrop, app.ShortcutSaveOverwrite) {
				a.saveOverwriteAndFinish(c)
				return
			}

			panel.Children(func() {
				// Header
				myui.Row(c).FillWidth().Gap(12).AlignItems(myui.Center).Children(func() {
					icoBox := myui.Box(c).Size(38, 38).Radius(11).Center().
						Background(ColorAccentSoft).Border(1, ColorAccentBorder).Shrink(0)
					icoBox.Children(func() {
						myui.Icon(c, IconSave).Size(17, 17).TextColor(ColorAccentBright)
					})
					myui.Column(c).Grow(1).Gap(3).Children(func() {
						myui.Text(c, title).FontSize(14.5).Bold().TextColor(ColorTextPrimary).NoWrap()
						myui.Text(c, desc).FontSize(11.5).TextColor(ColorTextSecondary)
					})
				})

				// Per-save optional privacy switch: strip EXIF/GPS on this export only (never modifies source unless saving).
				showSaveActions := dirty || a.savePrompt == savePromptSidebar || a.savePrompt == savePromptSaveAs
				if showSaveActions {
					stripRow := myui.Row(c.Key("save-opt-strip-exif")).
						FillWidth().Padding(9, 12).Gap(10).AlignItems(myui.Center).
						Radius(11).Cursor(myui.CursorPointer).
						Background(myui.RGBA(255, 255, 255, 0.045)).
						Border(1, myui.RGBA(255, 255, 255, 0.09)).
						Label(tr.SaveStripEXIFLabel)
					if stripRow.Hovered() {
						stripRow.Background(myui.RGBA(255, 255, 255, 0.085)).Border(1, myui.RGBA(255, 255, 255, 0.16))
					}
					stripRow.Children(func() {
						cb := myui.Box(c).Size(16, 16).Center().Radius(4.5).Shrink(0)
						if a.saveStripEXIF {
							cb.Background(myui.Hex("#0EA5E9"))
						} else {
							cb.Background(myui.RGBA(255, 255, 255, 0.06)).Border(1, myui.RGBA(255, 255, 255, 0.24))
						}
						cb.Children(func() {
							if a.saveStripEXIF {
								myui.Icon(c, IconCheck).Size(11, 11).TextColor(myui.RGB(255, 255, 255))
							}
						})
						myui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							myui.Text(c, tr.SaveStripEXIFLabel).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary)
							myui.Text(c, tr.SaveStripEXIFHint).FontSize(10.5).TextColor(ColorTextMuted)
						})
					})
					if stripRow.Clicked() {
						a.saveStripEXIF = !a.saveStripEXIF
					}
				}

				// Action Cards: [Save to This Image] / [Save As...] / [Jump to Next Unsaved] / [Don't Save / Discard All]
				myui.Column(c).FillWidth().Gap(8).Children(func() {
					if a.savePrompt == savePromptSaveAs {
						if saveModalOptionRow(c, "save-opt-save-as", IconSave, tr.SaveAsNewBtn, "", true, false).Clicked() {
							a.saveAsCopyAndFinish(c)
							return
						}
					} else {
						if dirty || a.savePrompt == savePromptSidebar {
							// 1. Save to This Image (Primary)
							if saveModalOptionRow(c, "save-opt-overwrite", IconCheck, tr.SaveToCurrentBtn, a.scLabel(app.ShortcutSaveOverwrite), true, false).Clicked() {
								a.saveOverwriteAndFinish(c)
								return
							}

							// 2. Save As...
							if saveModalOptionRow(c, "save-opt-save-as", IconSave, tr.SaveAsNewBtn, "", false, false).Clicked() {
								a.saveAsCopyAndFinish(c)
								return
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
					}
				})

				// Footer Cancel Button
				myui.Row(c).FillWidth().Justify(myui.End).Children(func() {
					cancelBtn := myui.Box(c.Key("save-opt-cancel")).
						Height(32).Padding(0, 16).Center().
						Cursor(myui.CursorPointer).
						Label(tr.CancelBtn)
					StyleSubtleBtn(cancelBtn, 16, false, cancelBtn.Hovered())
					cancelBtn.Children(func() {
						myui.Text(c, tr.CancelBtn).FontSize(12).FontWeight(500).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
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
		FillWidth().Padding(10, 12).Gap(11).
		AlignItems(myui.Center).
		Radius(12).
		Transition(myui.ElementTransition{Duration: 120 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Label(title)
	hov := row.Hovered()

	var bg, border, icoCol, titleCol myui.Color
	switch {
	case primary:
		bg = myui.RGBA(56, 189, 248, 0.18)
		border = ColorAccentBorder
		if hov {
			bg = myui.RGBA(56, 189, 248, 0.28)
			border = myui.RGBA(125, 211, 252, 0.72)
		}
		icoCol = ColorAccentBright
		titleCol = ColorTextPrimary
	case danger:
		bg = myui.RGBA(239, 68, 68, 0.10)
		border = myui.RGBA(239, 68, 68, 0.24)
		if hov {
			bg = myui.RGBA(239, 68, 68, 0.20)
			border = myui.RGBA(248, 113, 113, 0.45)
		}
		icoCol = ColorDangerText
		titleCol = ColorDangerText
	default:
		bg = myui.RGBA(255, 255, 255, 0.075)
		border = myui.RGBA(255, 255, 255, 0.13)
		if hov {
			bg = myui.RGBA(255, 255, 255, 0.14)
			border = myui.RGBA(255, 255, 255, 0.24)
		}
		icoCol = ColorTextPrimary
		titleCol = ColorTextPrimary
	}
	row.Background(bg).Border(1, border)

	row.Children(func() {
		myui.Box(c).Size(28, 28).Radius(8).Center().Background(myui.RGBA(255, 255, 255, 0.06)).Shrink(0).Children(func() {
			myui.Icon(c, ico).Size(14, 14).TextColor(icoCol)
		})
		myui.Text(c, title).Grow(1).FontSize(12.5).FontWeight(600).TextColor(titleCol).NoWrap()
		if shortcut != "" {
			myui.Box(c).Padding(2, 6).Radius(5).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Shrink(0).Children(func() {
				myui.Text(c, shortcut).FontSize(10).Font(FontMono).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
			})
		}
	})
	return row
}

// isEditingMode reports whether Quick Edit or Annotate workspace is currently active.
func (a *AppUI) isEditingMode() bool {
	return a.State.Mode == app.ModeQuickEdit || a.State.Mode == app.ModeAnnotate
}
