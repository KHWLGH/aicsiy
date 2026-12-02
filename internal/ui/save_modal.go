package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"

	"github.com/egoist/mygo/plugins/glass"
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

// guardUnsavedBeforeSwitch protects active Quick Edit / Annotate sessions before re-opening,
// pasting, dropping, switching, or closing an image.
func (a *AppUI) guardUnsavedBeforeSwitch(next func()) {
	if next == nil {
		return
	}
	a.commitPendingText()
	a.commitPendingCropIfActive()
	if a.isEditingMode() && a.hasUnsavedEdits() {
		a.pendingSwitchAction = next
		a.savePrompt = savePromptSwitch
		return
	}
	if a.isEditingMode() {
		a.State.ExitQuickEdit()
	}
	next()
}

func (a *AppUI) hasUnsavedEdits() bool {
	return a.Recipe.IsModified() || a.hasPendingCrop() || a.State.Viewport.Rotation90 != 0 || a.hasAnnotations()
}

func (a *AppUI) discardCurrentEdits() {
	curPath := a.State.Playlist.Current()
	a.Recipe.Reset()
	a.adjustUI.autoActive = false
	a.adjustUI.resetTransient()
	a.cropUI.rulerActive = false
	a.cropUI.rulerDragging = false
	a.dial.mode = DialModeStraighten
	a.State.Viewport.Rotation90 = 0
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
	a.savePrompt = savePromptExit
}

// openSaveChoiceModal opens the unified Save confirmation sheet from the right-sidebar Save button or Ctrl+S.
func (a *AppUI) openSaveChoiceModal(_ *myui.Context) {
	a.commitPendingText()
	a.commitPendingCropIfActive()
	if !a.State.HasImage() {
		return
	}
	a.savePrompt = savePromptSidebar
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
	next := a.pendingSwitchAction
	a.clearSavePrompt()
	a.State.ExitQuickEdit()
	a.saveOverwriteCurrentThen(c, next)
}

func (a *AppUI) saveAsCopyAndFinish(_ *myui.Context) {
	curPath := a.State.Playlist.Current()
	next := a.pendingSwitchAction
	if curPath == "" || a.State.Host == nil {
		a.clearSavePrompt()
		return
	}
	recipe := a.Recipe
	rot90 := a.State.Viewport.Rotation90
	anns := a.Annotations.Clone().Items
	jpegQ := a.State.Settings.JPEGQuality
	suggested := a.suggestCopyPath(curPath)
	tr := a.tr()

	a.clearSavePrompt()

	a.State.Host.SaveFileDialog(suggested, func(dstPath string) {
		if dstPath == "" {
			return
		}
		a.pushToast(tr.ToastSavingCopy)
		go func() {
			src, _, err := decoder.DecodeSource(context.Background(), curPath)
			if err != nil {
				a.pushToastError(tr.ToastSaveFailed + err.Error())
				return
			}
			rendered := editor.RenderOutput(src, recipe, rot90, anns)
			data, err := editor.EncodeBytesWithQuality(rendered, filepath.Ext(dstPath), jpegQ)
			if err != nil {
				a.pushToastError(tr.ToastSaveFailed + err.Error())
				return
			}
			savedPath, err := editor.SaveCopyAtomic(curPath, dstPath, data)
			if err != nil {
				a.pushToastError(tr.ToastSaveFailed + err.Error())
				return
			}
			finish := func() {
				delete(a.sessionEdits, curPath)
				if a.State.Playlist.Current() == curPath {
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
			a.pushToast(fmt.Sprintf(tr.ToastSavedCopyFmt, filepath.Base(savedPath)))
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
	a.clearSavePrompt()
	a.discardCurrentEdits()
	a.State.ExitQuickEdit()
	c.Toast(a.tr().ToastDiscardedEdits)
	if next != nil {
		next()
	}
}

// buildSaveConfirmModal renders the centered Liquid Glass confirmation sheet offering:
//   1. Save to This Image (Overwrite Original)
//   2. Save As... (Export Copy)
//   3. Don't Save (Discard & Exit)
//   4. Cancel (Stay in Editor)
func (a *AppUI) buildSaveConfirmModal(c *myui.Context) {
	if a.savePrompt == savePromptNone {
		return
	}
	st := a.State
	tr := a.tr()
	fileName := filepath.Base(st.Playlist.Current())
	dirty := a.hasUnsavedEdits()

	title := tr.SavePromptExitTitle
	if a.savePrompt == savePromptSidebar {
		title = tr.SavePromptSidebarTitle
	}
	desc := fmt.Sprintf(tr.SavePromptDirtyDescFmt, fileName)
	if !dirty {
		desc = fmt.Sprintf(tr.SavePromptCleanDescFmt, fileName)
	}

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("save-confirm-backdrop")).
			Absolute().Fill().
			Center().
			Padding(24).
			Background(myui.RGBA(6, 8, 12, 0.48)).
			Modal()

		backdrop.Children(func() {
			panel := myui.Column(c.Key("save-confirm-panel")).
				Width(404).Padding(22, 22, 18, 22).Gap(16).
				Radius(18).Clip().
				Border(1, myui.RGBA(255, 255, 255, 0.14)).
				Shadow(0, 24, 60, 0, ColorModalShadow).
				Transition(myui.ElementTransition{
					Duration: 125 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6},
				}).
				Role(myui.RoleDialog).
				Label(title)
			if !a.hasOSAcrylic {
				panel.Material(glass.Blur{Radius: 28})
			}
			hasAcrylic := a.hasOSAcrylic
			panel.Draw(func(p *myui.Painter, r myui.Rect) {
				bg := myui.RGBA(22, 24, 32, 0.90)
				if hasAcrylic {
					bg = myui.RGBA(20, 22, 30, 0.78)
				}
				p.Fill(r, bg, 18)
				p.FillGradient(r, myui.LinearGradient{
					Angle: 180,
					From:  myui.RGBA(255, 255, 255, 0.06),
					To:    myui.Transparent,
				}, 18)
			})

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside() {
				a.clearSavePrompt()
				return
			}
			if a.matchOverlayShortcut(backdrop, app.ShortcutSaveOverwrite) {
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

				// Three Action Cards: [Save to This Image] / [Save As...] / [Don't Save]
				myui.Column(c).FillWidth().Gap(8).Children(func() {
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

					// 3. Don't Save (Discard)
					if saveModalOptionRow(c, "save-opt-discard", IconReset, tr.DontSaveBtn, "", false, true).Clicked() {
						a.discardAndFinish(c)
						return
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
