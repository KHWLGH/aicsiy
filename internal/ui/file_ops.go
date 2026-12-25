package ui

import (
	"context"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/platform"
	"aicsiy/internal/radiance"

	myui "github.com/egoist/mygo/ui"
)

func (a *AppUI) shellExtras() app.ShellExtras {
	if a.State == nil || a.State.Host == nil {
		return nil
	}
	ex, _ := a.State.Host.(app.ShellExtras)
	return ex
}

func (a *AppUI) canOpenWith() bool {
	if a.shellExtras() == nil {
		return false
	}
	if caps, ok := a.State.Host.(app.ShellCapabilities); ok {
		return caps.SupportsOpenWith()
	}
	return true
}

func (a *AppUI) canPrintImage() bool {
	if a.shellExtras() == nil {
		return false
	}
	if caps, ok := a.State.Host.(app.ShellCapabilities); ok {
		return caps.SupportsPrint()
	}
	return true
}

func (a *AppUI) canSetWallpaper() bool {
	if a.shellExtras() == nil {
		return false
	}
	if caps, ok := a.State.Host.(app.ShellCapabilities); ok {
		return caps.SupportsWallpaper()
	}
	return true
}

func (a *AppUI) canOpenDefaultApps() bool {
	if a.shellExtras() == nil {
		return false
	}
	if caps, ok := a.State.Host.(app.ShellCapabilities); ok {
		return caps.SupportsDefaultApps()
	}
	return true
}

// openRenameModal opens the inline F2 rename dialog pre-filled with the filename stem only,
// showing the original file extension as a fixed read-only badge so users never delete it by mistake.
func (a *AppUI) openRenameModal() {
	if a.saveInFlight.Load() {
		a.pushToast(a.tr().SaveInProgressToast)
		return
	}
	cur := a.State.Playlist.Current()
	if cur == "" || app.IsTempClipboardPath(cur) {
		return
	}
	if a.State.Playlist.IsArchive() || archive.IsVirtualPath(cur) {
		a.pushToast(a.tr().ToastArchiveReadOnly)
		return
	}
	base := filepath.Base(cur)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	a.renameOpen = true
	a.renameTargetPath = cur
	a.renameDraft = stem
	a.renameExt = ext
	a.renameErr = ""
	a.renameInputHandle.SelectAll()
}

func (a *AppUI) submitRename(c *myui.Context) {
	if !a.renameOpen || a.saveInFlight.Load() {
		return
	}
	snapPath := a.renameTargetPath
	cur := a.State.Playlist.Current()
	if snapPath == "" || !platform.EqualPath(cur, snapPath) {
		// Target image is no longer active — abort safely instead of renaming a different image.
		a.renameOpen = false
		a.renameTargetPath = ""
		a.renameDraft = ""
		a.renameExt = ""
		a.renameErr = ""
		return
	}
	target := strings.TrimSpace(a.renameDraft)
	if target != "" && a.renameExt != "" && !strings.EqualFold(filepath.Ext(target), a.renameExt) {
		target += a.renameExt
	}
	newPath, err := a.State.RenameCurrent(target)
	if err != nil {
		a.renameErr = err.Error()
		if c != nil {
			a.toastError(c, a.tr().ToastRenameFailed+err.Error())
		}
		return
	}
	a.renameOpen = false
	a.renameTargetPath = ""
	a.renameDraft = ""
	a.renameExt = ""
	a.renameErr = ""
	if c != nil {
		c.Toast(fmt.Sprintf(a.tr().ToastRenamedFmt, filepath.Base(newPath)))
	}
}

func (a *AppUI) requestTrashCurrent(c *myui.Context) {
	if a.saveInFlight.Load() {
		a.pushToast(a.tr().SaveInProgressToast)
		return
	}
	cur := a.State.Playlist.Current()
	if cur == "" || a.State.Host == nil {
		return
	}
	if a.State.Playlist.IsArchive() || archive.IsVirtualPath(cur) {
		if c != nil {
			c.Toast(a.tr().ToastArchiveReadOnly)
		} else {
			a.pushToast(a.tr().ToastArchiveReadOnly)
		}
		return
	}
	if a.isEditingMode() {
		a.guardUnsavedBeforeSwitch(func() { a.requestTrashCurrent(nil) })
		return
	}
	a.confirmPermDelete = false
	if a.State.Settings.ConfirmDelete {
		a.confirmDeletePath = cur
		a.confirmDeleteOpen = true
		return
	}
	a.trashImagePath(c, cur)
}

func (a *AppUI) requestPermDeleteCurrent(c *myui.Context) {
	if a.saveInFlight.Load() {
		a.pushToast(a.tr().SaveInProgressToast)
		return
	}
	cur := a.State.Playlist.Current()
	if cur == "" || a.State.Host == nil {
		return
	}
	if a.State.Playlist.IsArchive() || archive.IsVirtualPath(cur) {
		if c != nil {
			c.Toast(a.tr().ToastArchiveReadOnly)
		} else {
			a.pushToast(a.tr().ToastArchiveReadOnly)
		}
		return
	}
	if a.isEditingMode() {
		a.guardUnsavedBeforeSwitch(func() { a.requestPermDeleteCurrent(nil) })
		return
	}
	a.confirmPermDelete = true
	a.confirmDeletePath = cur
	a.confirmDeleteOpen = true
}

func (a *AppUI) copyCurrentFileToClipboard(c *myui.Context) {
	cur := a.activeTargetPath()
	if cur == "" {
		return
	}
	if archive.IsVirtualPath(cur) {
		a.copyEditedToClipboard(c)
		return
	}
	ex := a.shellExtras()
	if ex == nil {
		a.copyEditedToClipboard(c)
		return
	}
	if err := ex.CopyFilesToClipboard([]string{cur}); err != nil {
		a.toastError(c, a.tr().ToastCopyFailed+err.Error())
		return
	}
	if c != nil {
		c.Toast(a.tr().ToastCopyFileClip)
	}
}

func isWideGamutOrCMYKProfile(prof string) bool {
	p := strings.ToUpper(strings.TrimSpace(prof))
	if p == "" || strings.Contains(p, "SRGB") || strings.Contains(p, "REC.709") || strings.Contains(p, "BT.709") || strings.Contains(p, "IEC61966") {
		return false
	}
	return true
}

// renderDisplaySafeSRGBImage renders an image into an 8-bit sRGB image for Windows Wallpaper
// and Printing Wizard, cleanly tone-mapping HDR and converting wide-gamut / CMYK ICC profiles to sRGB
// so colors never wash out or desaturate in shell consumers that ignore PNG iCCP chunks.
func renderDisplaySafeSRGBImage(src image.Image, sourcePath string, recipe editor.Recipe, rot90 int, anns []editor.Annotation) image.Image {
	var srcICC []byte
	if sourcePath != "" {
		meta := editor.ExtractMetadataFile(sourcePath)
		srcICC = meta.ICC
	}
	if cm, ok := src.(*image.CMYK); ok && len(srcICC) >= 20 && string(srcICC[16:20]) == "CMYK" {
		src = radiance.ConvertImageToSRGB(cm, srcICC)
		srcICC = nil
	}
	outImg := editor.RenderOutput(src, recipe, rot90, anns)
	if hdrImg, ok := outImg.(*radiance.Image); ok {
		return hdrImg.ToSDRNRGBA()
	}
	if len(srcICC) >= 20 {
		cs := string(srcICC[16:20])
		if cs != "CMYK" && cs != "Lab " {
			outImg = radiance.ConvertImageToSRGB(outImg, srcICC)
		}
	}
	switch outImg.(type) {
	case *image.NRGBA, *image.RGBA, *image.Gray, *image.YCbCr, *image.Paletted:
	default:
		outImg = editor.RenderEdited(outImg, editor.Recipe{}, 0, nil)
	}
	return outImg
}

// renderDisplaySafeSRGBPNG renders and encodes an image into an 8-bit sRGB PNG for Windows Wallpaper
// and Printing Wizard, cleanly tone-mapping HDR and converting wide-gamut / CMYK ICC profiles to sRGB
// so colors never wash out or desaturate in shell consumers that ignore PNG iCCP chunks.
func renderDisplaySafeSRGBPNG(src image.Image, sourcePath string, recipe editor.Recipe, rot90 int, anns []editor.Annotation) ([]byte, error) {
	outImg := renderDisplaySafeSRGBImage(src, sourcePath, recipe, rot90, anns)
	return editor.EncodeWithOptions(outImg, ".png", editor.ExportOptions{})
}

func (a *AppUI) setCurrentAsWallpaper(_ *myui.Context) {
	cur := a.activeTargetPath()
	ex := a.shellExtras()
	if cur == "" || ex == nil || !a.canSetWallpaper() {
		return
	}
	a.commitPendingText()
	a.commitPendingCropIfActive()
	tr := a.tr()
	ext := strings.ToLower(archive.InnerExt(cur))
	_, asset, _ := a.activeAsset()
	animFrame := captureAssetAnimFrame(asset)
	recipe, rot90, anns := a.effectiveExportState()
	hasOrientation := rot90 != 0 || recipe.FlipH || recipe.FlipV
	needsSDRConvert := asset != nil && (asset.IsHDR() || isWideGamutOrCMYKProfile(asset.ColorProfile))
	nativeWallpaper := !archive.IsVirtualPath(cur) && animFrame == nil && (ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".bmp")
	if nativeWallpaper && !needsSDRConvert && !a.hasUnsavedEdits() && !hasOrientation {
		go func() {
			if err := ex.SetWallpaper(cur); err != nil {
				a.pushToastError(tr.ToastWallpaperFail + err.Error())
				return
			}
			a.pushToast(tr.ToastWallpaperSet)
		}()
		return
	}
	// Convert WebP/HEIC/AVIF/RAW/EXR/HDR/CMYK/wide-gamut/animated/edited images to an 8-bit sRGB PNG in config dir before applying wallpaper.
	pageIdx := assetPageIndex(asset)
	go func() {
		src := animFrame
		var err error
		if src == nil {
			src, _, err = decoder.DecodeSourcePage(context.Background(), cur, pageIdx)
			if err != nil {
				a.pushToastError(tr.ToastWallpaperFail + err.Error())
				return
			}
		}
		pngData, err := renderDisplaySafeSRGBPNG(src, cur, recipe, rot90, anns)
		if err != nil {
			a.pushToastError(tr.ToastWallpaperFail + err.Error())
			return
		}
		wallDir := platform.AppDataDir()
		_ = os.MkdirAll(wallDir, 0o755)
		wallPath := filepath.Join(wallDir, "wallpaper.png")
		if err := editor.SaveOverwriteAtomic(wallPath, pngData); err != nil {
			a.pushToastError(tr.ToastWallpaperFail + err.Error())
			return
		}
		if err := ex.SetWallpaper(wallPath); err != nil {
			a.pushToastError(tr.ToastWallpaperFail + err.Error())
			return
		}
		a.pushToast(tr.ToastWallpaperSet)
	}()
}

var (
	encryptedPrintTempsMu sync.Mutex
	encryptedPrintTemps   []string
)

func trackEncryptedPrintTemp(path string) {
	if path == "" {
		return
	}
	encryptedPrintTempsMu.Lock()
	encryptedPrintTemps = append(encryptedPrintTemps, path)
	encryptedPrintTempsMu.Unlock()
}

// CleanupEncryptedPrintTemps removes temporary plaintext PNGs created for printing images from
// encrypted archives so sensitive images never remain in os.TempDir() after exit.
func CleanupEncryptedPrintTemps() {
	encryptedPrintTempsMu.Lock()
	paths := encryptedPrintTemps
	encryptedPrintTemps = nil
	encryptedPrintTempsMu.Unlock()
	for _, p := range paths {
		_ = os.Remove(p)
	}
}

func (a *AppUI) printCurrentImage(_ *myui.Context) {
	cur := a.activeTargetPath()
	ex := a.shellExtras()
	if cur == "" || ex == nil || !a.canPrintImage() {
		return
	}
	a.commitPendingText()
	a.commitPendingCropIfActive()
	tr := a.tr()
	ext := strings.ToLower(archive.InnerExt(cur))
	_, asset, _ := a.activeAsset()
	animFrame := captureAssetAnimFrame(asset)
	recipe, rot90, anns := a.effectiveExportState()
	hasOrientation := rot90 != 0 || recipe.FlipH || recipe.FlipV
	fromEncryptedArchive := archive.IsVirtualPath(cur) && a.State.Playlist.IsArchiveEncrypted()
	needsSDRConvert := asset != nil && (asset.IsHDR() || isWideGamutOrCMYKProfile(asset.ColorProfile))
	nativePrint := animFrame == nil && (ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".bmp" || ext == ".tif" || ext == ".tiff")
	if nativePrint && !archive.IsVirtualPath(cur) && !needsSDRConvert && !a.hasUnsavedEdits() && !hasOrientation {
		go func() {
			if err := ex.PrintFile(cur); err != nil {
				a.pushToastError(tr.ToastPrintFailed + err.Error())
				return
			}
			a.pushToast(tr.ToastPrintStarted)
		}()
		return
	}
	pageIdx := assetPageIndex(asset)
	go func() {
		src := animFrame
		var err error
		if src == nil {
			src, _, err = decoder.DecodeSourcePage(context.Background(), cur, pageIdx)
			if err != nil {
				a.pushToastError(tr.ToastPrintFailed + err.Error())
				return
			}
		}
		pngData, err := renderDisplaySafeSRGBPNG(src, cur, recipe, rot90, anns)
		if err != nil {
			a.pushToastError(tr.ToastPrintFailed + err.Error())
			return
		}
		PruneOldPrintTemps(2 * time.Hour)
		tmpFile, err := os.CreateTemp("", "aicsiy-print-*.png")
		if err != nil {
			a.pushToastError(tr.ToastPrintFailed + err.Error())
			return
		}
		tmpPath := tmpFile.Name()
		_, werr := tmpFile.Write(pngData)
		cerr := tmpFile.Close()
		if werr != nil || cerr != nil {
			_ = os.Remove(tmpPath)
			if werr != nil {
				a.pushToastError(tr.ToastPrintFailed + werr.Error())
			} else {
				a.pushToastError(tr.ToastPrintFailed + cerr.Error())
			}
			return
		}
		if err := ex.PrintFile(tmpPath); err != nil {
			_ = os.Remove(tmpPath)
			a.pushToastError(tr.ToastPrintFailed + err.Error())
			return
		}
		if fromEncryptedArchive {
			trackEncryptedPrintTemp(tmpPath)
		}
		a.pushToast(tr.ToastPrintStarted)
	}()
}

// PruneOldPrintTemps removes temporary print PNG files older than maxAge from os.TempDir().
func PruneOldPrintTemps(maxAge time.Duration) {
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-maxAge)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, "aicsiy-print-") || !strings.HasSuffix(name, ".png") {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(os.TempDir(), name))
		}
	}
}

func (a *AppUI) openCurrentWithDialog(c *myui.Context) {
	cur := a.activeTargetPath()
	ex := a.shellExtras()
	if cur == "" || ex == nil || !a.canOpenWith() {
		return
	}
	if archive.IsVirtualPath(cur) {
		a.pushToast(a.tr().ToastArchiveReadOnly)
		return
	}
	if err := ex.ShowOpenWith(cur); err != nil {
		a.toastError(c, a.tr().ToastOpenWithFail+err.Error())
	}
}

func (a *AppUI) refreshFolderAndCurrent(c *myui.Context) {
	if a.isEditingMode() {
		a.guardUnsavedBeforeSwitch(func() { a.refreshFolderAndCurrent(nil) })
		return
	}
	if a.State.Playlist.IsArchive() {
		a.State.RefreshArchive(func() { a.pushToast(a.tr().ToastRefreshed) })
		return
	}
	if a.State.Host != nil && a.shellExtras() != nil {
		a.State.RefreshFolderAsync()
	} else {
		a.State.RefreshFolder()
	}
	if a.State.HasImage() {
		a.State.ReloadCurrentFile()
	}
	if c != nil {
		c.Toast(a.tr().ToastRefreshed)
	}
}

func (a *AppUI) buildRenameModal(c *myui.Context) {
	if !a.renameOpen {
		return
	}
	tr := a.tr()
	winW, _ := c.Size()

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("rename-backdrop")).
			Absolute().Fill().Center().Padding(24).
			Background(ColorModalScrim).
			Modal()

		backdrop.Children(func() {
			panel := myui.Column(c.Key("rename-panel")).
				Width(min(float32(412), max(winW-32, 280))).Clip().
				Transition(myui.ElementTransition{
					Duration: 120 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6},
				}).
				Role(myui.RoleDialog).
				Label(tr.RenameTitle)
			a.styleAcrylicSheet(panel, RadiusModal)

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside() {
				a.renameOpen = false
				a.renameTargetPath = ""
				a.renameErr = ""
				return
			}

			panel.Children(func() {
				myui.Column(c).FillWidth().Padding(20, 22, 18, 22).Gap(12).Children(func() {
					myui.Text(c, tr.RenameTitle).FontSize(14.5).FontWeight(600).TextColor(ColorTextPrimary)

					inpWrap := myui.Row(c.Key("rename-inp-wrap")).
						FillWidth().Height(36).Padding(0, 8, 0, 10).Gap(6).AlignItems(myui.Center).
						Radius(RadiusInput).Background(ColorMatteTrackBg).Border(1, ColorAccentBorder)
					inpWrap.Children(func() {
						inp := myui.TextInputBase(c.Key("rename-text-input"), &a.renameDraft).
							Bind(&a.renameInputHandle).
							Grow(1).MinWidth(0).AutoFocus().FontSize(13).Padding(0).
							Background(myui.Transparent).Border(0, myui.Transparent).
							FocusRingColor(myui.Transparent).TextColor(ColorTextPrimary).
							Placeholder(tr.RenamePlaceholder).Label(tr.RenameTitle)
						if inp.Submitted() {
							a.submitRename(c)
						}
						if a.renameExt != "" {
							myui.Box(c).Padding(2, 6).Radius(4).Background(ColorControlFillBg).Shrink(0).Children(func() {
								myui.Text(c, a.renameExt).FontSize(11).Font(FontMono).TextColor(ColorTextMuted).NoWrap()
							})
						}
					})

					if a.renameErr != "" {
						myui.Text(c, a.renameErr).FontSize(11.5).TextColor(ColorDangerText)
					}
				})

				myui.Box(c).FillWidth().Height(1).Background(ColorHairline).Shrink(0)

				myui.Row(c).FillWidth().MinHeight(50).Padding(10, 18).Justify(myui.End).Gap(8).
					AlignItems(myui.Center).Background(ColorSheetFooterBg).Children(func() {
					if studioDialogBtn(c, "rename-cancel", tr.CancelBtn, "Esc", dialogBtnGhost).Clicked() {
						a.renameOpen = false
						a.renameTargetPath = ""
						a.renameErr = ""
					}
					if studioDialogBtn(c, "rename-ok", tr.RenameConfirmBtn, "", dialogBtnPrimary).Clicked() {
						a.submitRename(c)
					}
				})
			})
		})
	})
}

func (a *AppUI) buildConfirmDeleteModal(c *myui.Context) {
	if !a.confirmDeleteOpen {
		return
	}
	tr := a.tr()
	winW, _ := c.Size()
	snapPath := a.confirmDeletePath
	displayPath := snapPath
	if displayPath == "" {
		displayPath = a.State.Playlist.Current()
	}
	name := filepath.Base(displayPath)
	perm := a.confirmPermDelete
	title := tr.ConfirmDeleteTitle
	desc := fmt.Sprintf(tr.ConfirmDeleteDescFmt, name)
	confirmLbl := tr.ConfirmDeleteBtn
	if perm {
		title = tr.PermDeleteTitle
		desc = fmt.Sprintf(tr.PermDeleteDescFmt, name)
		confirmLbl = tr.PermDeleteConfirm
	}

	confirmExec := func() {
		target := a.confirmDeletePath
		a.confirmDeleteOpen = false
		a.confirmPermDelete = false
		a.confirmDeletePath = ""
		if target == "" || !platform.EqualPath(a.State.Playlist.Current(), target) {
			return
		}
		if perm {
			a.permDeleteImagePath(c, target)
		} else {
			a.trashImagePath(c, target)
		}
	}

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("del-confirm-backdrop")).
			Absolute().Fill().Center().Padding(24).
			Background(ColorModalScrim).
			Modal()

		backdrop.Children(func() {
			panel := myui.Column(c.Key("del-confirm-panel")).
				Width(min(float32(400), max(winW-32, 280))).Clip().
				Transition(myui.ElementTransition{
					Duration: 120 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6},
				}).
				Role(myui.RoleDialog).
				Label(title)
			a.styleAcrylicSheet(panel, RadiusModal)

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside() {
				a.confirmDeleteOpen = false
				a.confirmPermDelete = false
				a.confirmDeletePath = ""
				return
			}
			if backdrop.OverlayShortcut(0, myui.KeyEnter) {
				confirmExec()
				return
			}

			panel.Children(func() {
				myui.Column(c).FillWidth().Padding(20, 22, 18, 22).Gap(6).Children(func() {
					myui.Text(c, title).FontSize(14.5).FontWeight(600).TextColor(ColorTextPrimary)
					myui.Text(c, desc).FontSize(12).LineHeight(1.4).TextColor(ColorTextSecondary)
				})

				myui.Box(c).FillWidth().Height(1).Background(ColorHairline).Shrink(0)

				myui.Row(c).FillWidth().MinHeight(50).Padding(10, 18).Justify(myui.End).Gap(8).
					AlignItems(myui.Center).Background(ColorSheetFooterBg).Children(func() {
					if studioDialogBtn(c, "del-cancel", tr.CancelBtn, "Esc", dialogBtnGhost).Clicked() {
						a.confirmDeleteOpen = false
						a.confirmPermDelete = false
						a.confirmDeletePath = ""
					}
					delBtn := myui.Row(c.Key("del-ok")).
						Height(30).Padding(0, 14).AlignItems(myui.Center).Justify(myui.Center).Radius(RadiusControl).
						Background(ColorDangerSoft).Border(1, ColorDangerBorder).
						Transition(myui.ElementTransition{Duration: 95 * time.Millisecond, Colors: true}).
						Cursor(myui.CursorPointer).Label(confirmLbl)
					if delBtn.Hovered() {
						delBtn.Background(ColorDangerSoftHover)
					}
					delBtn.Children(func() {
						myui.Text(c, confirmLbl).FontSize(12).FontWeight(600).TextColor(ColorDangerText).NoWrap()
					})
					if delBtn.Clicked() {
						confirmExec()
					}
				})
			})
		})
	})
}
