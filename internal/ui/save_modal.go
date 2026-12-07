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
	a.saveFormat = a.State.Settings.ExportFormat
	if a.saveFormat == "" {
		a.saveFormat = "auto"
	}
	a.saveQuality = a.State.Settings.JPEGQuality
	if a.saveQuality < 60 || a.saveQuality > 100 {
		a.saveQuality = 92
	}
	a.saveMatteDark = false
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

func (a *AppUI) effectiveSaveModalExt() string {
	curPath := a.State.Playlist.Current()
	fmtOpt := a.saveFormat
	if fmtOpt == "" || fmtOpt == "auto" {
		if a.needsHDRCopy(filepath.Ext(curPath)) {
			return ".png"
		}
		ext := strings.ToLower(filepath.Ext(curPath))
		if editor.SupportsEncodeExt(ext) && ext != "" {
			if ext == ".jpeg" {
				return ".jpg"
			}
			return ext
		}
		return ".png"
	}
	return strings.ToLower(fmtOpt)
}

func isLossyExportExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg", ".avif", ".jxl", ".heic", ".heif":
		return true
	default:
		return false
	}
}

func lacksAlphaExportExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg", ".bmp":
		return true
	default:
		return false
	}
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
	a.resizeWDraft = ""
	a.resizeHDraft = ""
	a.resizeLastW = 0
	a.resizeLastH = 0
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
	jpegQ := a.saveQuality
	if a.savePrompt == savePromptNone || jpegQ < 60 || jpegQ > 100 {
		jpegQ = a.State.Settings.JPEGQuality
	}
	fmtPref := a.saveFormat
	if a.savePrompt == savePromptNone || fmtPref == "" {
		fmtPref = a.State.Settings.ExportFormat
	}
	matte := a.saveAlphaMatte()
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
					AlphaMatte:       matte,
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

// buildSaveConfirmModal renders the centered Liquid Glass confirmation sheet offering:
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
	_, curAsset, _ := st.CurrentAsset()
	hasAlpha := curAsset != nil && (curAsset.HasAlpha || curAsset.Format == decoder.FormatSVG)
	effExt := a.effectiveSaveModalExt()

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
				Width(min(float32(436), max(winW-32, 290))).Padding(22, 22, 18, 22).Gap(14).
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
			if a.savePrompt != savePromptSaveAs && canOverwrite && a.matchOverlayShortcut(backdrop, app.ShortcutSaveOverwrite) {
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

				// Per-save export options card (Format, Quality when lossy, Alpha Matte when applicable, EXIF strip)
				showSaveActions := dirty || a.savePrompt == savePromptSidebar || a.savePrompt == savePromptSaveAs
				if showSaveActions {
					optsCard := myui.Column(c.Key("save-opts-card")).
						FillWidth().Padding(10, 12).Gap(9).Radius(12).
						Background(myui.RGBA(255, 255, 255, 0.04)).
						Border(1, myui.RGBA(255, 255, 255, 0.09))
					optsCard.Children(func() {
						// 1. Per-save format quick pills (for Save As copy)
						fmts := []struct {
							ext   string
							label string
						}{
							{"auto", tr.ExportFmtAuto},
							{".png", "PNG"},
							{".jpg", "JPG"},
							{".webp", "WebP"},
							{".avif", "AVIF"},
							{".jxl", "JXL"},
							{".heic", "HEIC"},
						}
						myui.Column(c).FillWidth().Gap(5).Children(func() {
							myui.Row(c).FillWidth().AlignItems(myui.Center).Justify(myui.SpaceBetween).Children(func() {
								myui.Text(c, tr.SaveOptFormatLabel).FontSize(11).FontWeight(500).TextColor(ColorTextSecondary)
								if isLossyExportExt(effExt) {
									myui.Row(c).Gap(4).AlignItems(myui.Center).Children(func() {
										myui.Text(c, tr.SaveOptQualityLabel).FontSize(10.5).TextColor(ColorTextMuted)
										qMinus := myui.Box(c.Key("save-q-minus")).Size(20, 20).Center().Radius(5).
											Background(myui.RGBA(255, 255, 255, 0.08)).Cursor(myui.CursorPointer).Label(tr.SaveQualityDec)
										qMinus.Children(func() {
											myui.Text(c, "-").FontSize(11).Bold().TextColor(ColorTextPrimary)
										})
										if qMinus.Clicked() && a.saveQuality > 60 {
											a.saveQuality = max(a.saveQuality-4, 60)
										}
										myui.Text(c, fmt.Sprintf("%d%%", a.saveQuality)).FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextPrimary).NoWrap()
										qPlus := myui.Box(c.Key("save-q-plus")).Size(20, 20).Center().Radius(5).
											Background(myui.RGBA(255, 255, 255, 0.08)).Cursor(myui.CursorPointer).Label(tr.SaveQualityInc)
										qPlus.Children(func() {
											myui.Text(c, "+").FontSize(11).Bold().TextColor(ColorTextPrimary)
										})
										if qPlus.Clicked() && a.saveQuality < 100 {
											a.saveQuality = min(a.saveQuality+4, 100)
										}
									})
								}
							})
							track := myui.Row(c.Key("save-fmt-track")).FillWidth().Padding(2).Gap(2)
							StyleSegmentedTrack(track, 8)
							track.Children(func() {
								for _, opt := range fmts {
									opt := opt
									act := a.saveFormat == opt.ext
									btn := myui.Box(c.Key("sfmt-"+opt.ext)).
										Grow(1).Basis(0).MinWidth(0).Height(24).Center().
										Cursor(myui.CursorPointer).Label(opt.label)
									StyleMattePill(btn, 6, act, btn.Hovered())
									fg := ColorTextSecondary
									if act {
										fg = ColorTextPrimary
									}
									btn.Children(func() {
										myui.Text(c, opt.label).FontSize(10.5).FontWeight(500).TextColor(fg).SingleLine()
									})
									if btn.Clicked() {
										a.saveFormat = opt.ext
									}
								}
							})
						})

						if effExt == ".webp" {
							myui.Text(c, tr.SaveOptWebPLosslessHint).FontSize(10.5).TextColor(ColorTextMuted)
						}

						if hasAlpha && lacksAlphaExportExt(effExt) {
							myui.Row(c.Key("save-matte-row")).FillWidth().AlignItems(myui.Center).Justify(myui.SpaceBetween).Gap(8).Children(func() {
								myui.Text(c, tr.SaveOptMatteLabel).FontSize(11).FontWeight(500).TextColor(ColorTextSecondary)
								mTrack := myui.Row(c.Key("save-matte-track")).Padding(2).Gap(2)
								StyleSegmentedTrack(mTrack, 8)
								mTrack.Children(func() {
									wBtn := myui.Box(c.Key("save-matte-white")).Height(22).Padding(0, 10).Center().Cursor(myui.CursorPointer).Label(tr.SaveOptMatteWhite)
									StyleMattePill(wBtn, 6, !a.saveMatteDark, wBtn.Hovered())
									wBtn.Children(func() {
										myui.Text(c, tr.SaveOptMatteWhite).FontSize(10.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()
									})
									if wBtn.Clicked() {
										a.saveMatteDark = false
									}

									dBtn := myui.Box(c.Key("save-matte-dark")).Height(22).Padding(0, 10).Center().Cursor(myui.CursorPointer).Label(tr.SaveOptMatteDark)
									StyleMattePill(dBtn, 6, a.saveMatteDark, dBtn.Hovered())
									dBtn.Children(func() {
										myui.Text(c, tr.SaveOptMatteDark).FontSize(10.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()
									})
									if dBtn.Clicked() {
										a.saveMatteDark = true
									}
								})
							})
						}

						myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

						// 2. Per-save optional privacy switch: strip EXIF/GPS on this export only.
						stripRow := myui.Row(c.Key("save-opt-strip-exif")).
							FillWidth().Padding(4, 2).Gap(10).AlignItems(myui.Center).
							Radius(8).Cursor(myui.CursorPointer).
							Label(tr.SaveStripEXIFLabel)
						if stripRow.Hovered() {
							stripRow.Background(myui.RGBA(255, 255, 255, 0.05))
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
								myui.Text(c, tr.SaveStripEXIFLabel).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary)
								myui.Text(c, tr.SaveStripEXIFHint).FontSize(10.5).TextColor(ColorTextMuted)
							})
						})
						if stripRow.Clicked() {
							a.saveStripEXIF = !a.saveStripEXIF
						}
					})
				}

				// Action Cards:
				//   1. Save As... (Primary highlighted — non-destructive safe default)
				//   2. Save to This Image (Secondary — only when asset can safely be overwritten in place)
				//   3. Jump to Next Unsaved (when other session images are dirty)
				//   4. Don't Save / Discard All
				myui.Column(c).FillWidth().Gap(8).Children(func() {
					if a.savePrompt == savePromptSaveAs {
						if saveModalOptionRow(c, "save-opt-save-as", IconSave, tr.SaveAsNewBtn, "", true, false).Clicked() {
							a.saveAsCopyAndFinish(c)
							return
						}
					} else {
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
									FillWidth().Padding(8, 11).Radius(9).
									Background(myui.RGBA(255, 255, 255, 0.035)).
									Border(1, myui.RGBA(255, 255, 255, 0.08)).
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
