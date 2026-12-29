package ui

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/imgmeta"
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
		a.notify(c, fmt.Sprintf(a.tr().ToastRenamedFmt, filepath.Base(newPath)))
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
			a.notify(c, a.tr().ToastArchiveReadOnly)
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
			a.notify(c, a.tr().ToastArchiveReadOnly)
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
	a.State.MarkClipboardNonSensitive()
	if c != nil {
		a.notify(c, a.tr().ToastCopyFileClip)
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
		if err := os.MkdirAll(wallDir, 0o755); err != nil {
			a.pushToastError(tr.ToastWallpaperFail + err.Error())
			return
		}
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
	platform.RegisterSensitiveTempFile(path)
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

func (a *AppUI) printCurrentImage(c *myui.Context) {
	cur := a.activeTargetPath()
	if cur == "" {
		return
	}
	tr := a.tr()
	ex := a.shellExtras()
	if ex == nil || !a.canPrintImage() {
		a.toastError(c, tr.ToastPrintFailed+"print service unavailable")
		return
	}
	a.commitPendingText()
	a.commitPendingCropIfActive()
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
		if src == nil {
			a.pushToastError(tr.ToastPrintFailed + tr.DecodeFailed)
			return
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
		a.notify(c, a.tr().ToastRefreshed)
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

func extDisplayLabel(ext string) string {
	label := strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(ext), "."))
	if label == "" {
		return "FILE"
	}
	return label
}

func isFileReadOnlyOnDisk(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return true
	}
	if info.Mode()&0o200 == 0 {
		return true
	}
	if runtime.GOOS != "windows" {
		if dirInfo, err := os.Stat(filepath.Dir(path)); err == nil && dirInfo.Mode()&0o222 == 0 {
			return true
		}
	}
	return false
}

func assetFormatMatchesExt(format decoder.Format, ext string) bool {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".jpg", ".jpeg", ".jpe", ".jfif":
		return format == decoder.FormatJPEG
	case ".png", ".apng":
		return format == decoder.FormatPNG || format == decoder.FormatAPNG
	case ".webp":
		return format == decoder.FormatWebP || format == decoder.FormatWebPAnimated
	case ".tif", ".tiff":
		return format == decoder.FormatTIFF
	case ".bmp", ".dib":
		return format == decoder.FormatBMP
	case ".avif":
		return format == decoder.FormatAVIF
	case ".heic", ".heif":
		return format == decoder.FormatHEIC
	case ".jxl":
		return format == decoder.FormatJXL
	default:
		return false
	}
}

func sniffLosslessStripHeader(path, ext string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var hdr [16]byte
	n, err := io.ReadFull(f, hdr[:])
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".jpg", ".jpeg", ".jpe", ".jfif":
		return n >= 2 && hdr[0] == 0xFF && hdr[1] == 0xD8
	case ".png", ".apng":
		return n >= 8 && bytes.Equal(hdr[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	case ".webp":
		return n >= 12 && bytes.Equal(hdr[:4], []byte("RIFF")) && bytes.Equal(hdr[8:12], []byte("WEBP"))
	default:
		return false
	}
}

func (a *AppUI) isLosslessStripContainer(path string, asset *decoder.Asset) bool {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".jpg", ".jpeg", ".jpe", ".jfif", ".png", ".apng", ".webp":
	default:
		return false
	}
	if asset != nil && platform.EqualPath(asset.Path, path) {
		return assetFormatMatchesExt(asset.Format, ext)
	}
	return sniffLosslessStripHeader(path, ext)
}

func (a *AppUI) targetAssetStatus(target string) (cache.EntryState, *decoder.Asset, bool) {
	if target == "" || a == nil || a.State == nil {
		return cache.StateEmpty, nil, false
	}
	if cur := a.activeTargetPath(); cur != "" && platform.EqualPath(cur, target) {
		status, asset, _ := a.activeAsset()
		return status, asset, true
	}
	if cur := a.State.Playlist.Current(); cur != "" && platform.EqualPath(cur, target) {
		status, asset, _ := a.State.CurrentAsset()
		return status, asset, true
	}
	return cache.StateEmpty, nil, false
}

func (a *AppUI) canStripMetadataUI(target string, asset *decoder.Asset) bool {
	if target == "" || archive.IsVirtualPath(target) || app.IsTempClipboardPath(target) ||
		a.State.Playlist.IsArchive() || a.State.Compare.Active {
		return false
	}
	if status, trackedAsset, tracked := a.targetAssetStatus(target); tracked {
		if status != cache.StateReady || trackedAsset == nil {
			return false
		}
		if asset == nil {
			asset = trackedAsset
		}
	}
	if asset != nil && platform.EqualPath(a.activeTargetPath(), target) && !platform.EqualPath(asset.Path, target) {
		return false
	}
	return true
}

func (a *AppUI) canStripMetadataPath(target string) bool {
	return a.canStripMetadataUI(target, nil)
}

// requestStripMetadata opens the confirmation sheet to strip privacy metadata (Save As or overwrite in place).
func (a *AppUI) requestStripMetadata(target string) {
	tr := a.tr()
	if a.saveInFlight.Load() {
		a.pushToast(tr.SaveInProgressToast)
		return
	}
	if target == "" {
		target = a.activeTargetPath()
	}
	if target == "" {
		return
	}
	if archive.IsVirtualPath(target) || a.State.Playlist.IsArchive() {
		a.pushToast(tr.ToastArchiveReadOnly)
		return
	}
	if app.IsTempClipboardPath(target) {
		a.pushToast(tr.SaveNoOverwriteTemp)
		return
	}
	if status, asset, tracked := a.targetAssetStatus(target); tracked && (status != cache.StateReady || asset == nil) {
		a.pushToast(tr.SaveNotReady)
		return
	}
	if info, err := os.Stat(target); err != nil || info.IsDir() {
		a.pushToast(tr.SaveNotReady)
		return
	}
	version, err := editor.ReadSourceVersion(target)
	if err != nil {
		a.pushToastError(err.Error())
		return
	}
	a.confirmStripVersion = version
	a.confirmStripMetaPath = target
	a.confirmStripMetaSaving = false
	a.confirmStripMetaOpen = true
}

func (a *AppUI) canOverwriteStripMetadata(target string) (bool, string) {
	tr := a.tr()
	if a.State.Compare.Active {
		return false, ""
	}
	if target == "" || app.IsTempClipboardPath(target) {
		return false, tr.SaveNoOverwriteTemp
	}
	if a.State.Playlist.IsArchive() || archive.IsVirtualPath(target) {
		return false, tr.SaveNoOverwriteArchive
	}
	status, asset, tracked := a.targetAssetStatus(target)
	if tracked && (status != cache.StateReady || asset == nil) {
		return false, tr.SaveNotReady
	}
	if isFileReadOnlyOnDisk(target) {
		return false, tr.SaveNoOverwriteReadOnly
	}
	ext := strings.ToLower(filepath.Ext(target))
	if a.isLosslessStripContainer(target, asset) {
		return true, ""
	}
	if !editor.SupportsEncodeExt(ext) || (asset != nil && !assetFormatMatchesExt(asset.Format, ext)) {
		return false, fmt.Sprintf(tr.SaveNoOverwriteFmt, extDisplayLabel(ext))
	}
	if asset != nil {
		if asset.AnimDecoder != nil {
			return false, tr.SaveNoOverwriteAnim
		}
		if asset.PageCount > 1 {
			return false, tr.SaveNoOverwriteMultiPage
		}
		if asset.IsHDR() && !strings.EqualFold(ext, ".png") {
			return false, tr.SaveNoOverwriteHDR
		}
	}
	return true, ""
}

func (a *AppUI) suggestStripCopyPath(target string) string {
	ext := strings.ToLower(filepath.Ext(target))
	_, asset, _ := a.targetAssetStatus(target)
	if a.isLosslessStripContainer(target, asset) {
		return editor.SuggestCopyPathWithSuffix(target, "_clean", ext)
	}
	if editor.SupportsEncodeExt(ext) &&
		(asset == nil || assetFormatMatchesExt(asset.Format, ext)) &&
		(asset == nil || !asset.IsHDR() || strings.EqualFold(ext, ".png")) {
		return editor.SuggestCopyPathWithSuffix(target, "_clean", ext)
	}
	return editor.SuggestCopyPathWithSuffix(target, "_clean", ".png")
}

// stripPrivacyMetadataBytes performs zero-reencode container-level stripping of privacy metadata
// (EXIF, GPS, XMP, IPTC, comments) for JPEG, PNG/APNG, and WebP while keeping ICC color profiles
// and exact pixel data intact. For non-1 EXIF orientation, it preserves only a
// minimal 26-byte Orientation-only IFD0 so visual display orientation stays identical with zero re-encoding.
func stripPrivacyMetadataBytes(raw []byte, ext string) ([]byte, bool) {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".jpg", ".jpeg", ".jpe", ".jfif":
		return stripJPEGPrivacyLossless(raw)
	case ".png", ".apng":
		return stripPNGPrivacyLossless(raw)
	case ".webp":
		return stripWebPPrivacyLossless(raw)
	default:
		return nil, false
	}
}

func readOrientationFromTIFF(tiff []byte) uint16 {
	if len(tiff) < 14 {
		return 1
	}
	var bo binary.ByteOrder
	switch {
	case tiff[0] == 'I' && tiff[1] == 'I' && tiff[2] == 0x2A && tiff[3] == 0x00:
		bo = binary.LittleEndian
	case tiff[0] == 'M' && tiff[1] == 'M' && tiff[2] == 0x00 && tiff[3] == 0x2A:
		bo = binary.BigEndian
	default:
		return 1
	}
	ifdOff := int(bo.Uint32(tiff[4:8]))
	if ifdOff < 8 || ifdOff+2 > len(tiff) {
		return 1
	}
	count := int(bo.Uint16(tiff[ifdOff : ifdOff+2]))
	off := ifdOff + 2
	for i := 0; i < count && off+12 <= len(tiff); i++ {
		tag := bo.Uint16(tiff[off : off+2])
		typ := bo.Uint16(tiff[off+2 : off+4])
		cnt := bo.Uint32(tiff[off+4 : off+8])
		if tag == 0x0112 && typ == 3 && cnt == 1 {
			v := bo.Uint16(tiff[off+8 : off+10])
			if v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
		off += 12
	}
	return 1
}

func orientationTIFF(orientation uint16) []byte {
	if orientation < 2 || orientation > 8 {
		return nil
	}
	tiff := make([]byte, 26)
	copy(tiff[0:4], []byte{'I', 'I', 0x2A, 0x00})
	binary.LittleEndian.PutUint32(tiff[4:8], 8)
	binary.LittleEndian.PutUint16(tiff[8:10], 1)
	binary.LittleEndian.PutUint16(tiff[10:12], 0x0112)
	binary.LittleEndian.PutUint16(tiff[12:14], 3)
	binary.LittleEndian.PutUint32(tiff[14:18], 1)
	binary.LittleEndian.PutUint16(tiff[18:20], orientation)
	return tiff
}

func stripJPEGPrivacyLossless(raw []byte) ([]byte, bool) {
	if len(raw) < 4 || raw[0] != 0xFF || raw[1] != 0xD8 {
		return nil, false
	}
	var out bytes.Buffer
	out.Grow(len(raw))
	out.Write(raw[:2]) // SOI

	var savedOrient uint16 = 1
	orientWritten := false
	writeMinimalOrient := func() {
		if orientWritten || savedOrient <= 1 || savedOrient > 8 {
			return
		}
		orientWritten = true
		tiff := orientationTIFF(savedOrient)
		segLen := uint16(2 + 6 + len(tiff))
		out.Write([]byte{0xFF, 0xE1, byte(segLen >> 8), byte(segLen)})
		out.WriteString("Exif\x00\x00")
		out.Write(tiff)
	}

	pos := 2
	for pos < len(raw) {
		if raw[pos] != 0xFF {
			out.Write(raw[pos:])
			break
		}
		segStart := pos
		for pos < len(raw) && raw[pos] == 0xFF {
			pos++
		}
		if pos >= len(raw) {
			out.Write(raw[segStart:])
			break
		}
		marker := raw[pos]
		pos++
		if marker == 0xDA { // SOS: copy remaining entropy scan + EOI untouched
			writeMinimalOrient()
			out.Write(raw[segStart:])
			return out.Bytes(), true
		}
		if marker == 0xD9 { // EOI
			writeMinimalOrient()
			out.Write(raw[segStart:])
			return out.Bytes(), true
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			out.Write(raw[segStart:pos])
			continue
		}
		if pos+2 > len(raw) {
			return nil, false
		}
		segLen := int(binary.BigEndian.Uint16(raw[pos : pos+2]))
		if segLen < 2 || pos+segLen > len(raw) {
			return nil, false
		}
		payload := raw[pos+2 : pos+segLen]
		segEnd := pos + segLen
		pos = segEnd

		switch marker {
		case 0xE1: // APP1: drop Exif / XMP (capture orientation if Exif)
			if len(payload) > 6 && bytes.Equal(payload[:6], []byte("Exif\x00\x00")) {
				if savedOrient == 1 {
					savedOrient = readOrientationFromTIFF(payload[6:])
				}
				continue
			}
			if len(payload) > 29 && bytes.Equal(payload[:29], []byte("http://ns.adobe.com/xap/1.0/\x00")) {
				continue
			}
			// Drop extended XMP too
			if bytes.HasPrefix(payload, []byte("http://ns.adobe.com/xmp/extension/\x00")) {
				continue
			}
		case 0xED: // APP13: drop Photoshop / IPTC privacy data
			continue
		case 0xFE: // COM: drop text comment
			continue
		}
		// Keep APP0 (JFIF), APP2 (ICC_PROFILE / GainMap), DQT, DHT, SOF*, DRI, etc. verbatim!
		out.Write(raw[segStart:segEnd])
	}
	return out.Bytes(), true
}

func stripPNGPrivacyLossless(raw []byte) ([]byte, bool) {
	sig := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	if len(raw) < 33 || !bytes.Equal(raw[:8], sig) {
		return nil, false
	}
	var out bytes.Buffer
	out.Grow(len(raw))
	out.Write(sig)
	orientation := orientationTIFF(uint16(imgmeta.ReadOrientation(raw)))

	pos := 8
	for pos+12 <= len(raw) {
		chunkLen := int(binary.BigEndian.Uint32(raw[pos : pos+4]))
		chunkType := string(raw[pos+4 : pos+8])
		next := pos + 12 + chunkLen
		if chunkLen < 0 || next > len(raw) || next <= pos {
			return nil, false
		}
		switch chunkType {
		case "eXIf":
			if orientation != nil {
				chunk := append([]byte("eXIf"), orientation...)
				_ = binary.Write(&out, binary.BigEndian, uint32(len(orientation)))
				out.Write(chunk)
				_ = binary.Write(&out, binary.BigEndian, crc32.ChecksumIEEE(chunk))
				orientation = nil
			}
		case "tEXt", "zTXt", "iTXt", "tIME":
			// Drop privacy/text metadata chunks while keeping IHDR, iCCP, cICP, sRGB, IDAT, APNG, IEND bit-exact.
		default:
			out.Write(raw[pos:next])
		}
		pos = next
		if chunkType == "IEND" {
			return out.Bytes(), true
		}
	}
	return nil, false
}

func stripWebPPrivacyLossless(raw []byte) ([]byte, bool) {
	if len(raw) < 16 || !bytes.Equal(raw[:4], []byte("RIFF")) || !bytes.Equal(raw[8:12], []byte("WEBP")) {
		return nil, false
	}
	var body bytes.Buffer
	body.Grow(len(raw))
	orientation := orientationTIFF(uint16(imgmeta.ReadOrientation(raw)))

	pos := 12
	for pos+8 <= len(raw) {
		fourCC := string(raw[pos : pos+4])
		sz := int(binary.LittleEndian.Uint32(raw[pos+4 : pos+8]))
		payloadStart := pos + 8
		payloadEnd := payloadStart + sz
		if sz < 0 || payloadEnd > len(raw) {
			return nil, false
		}
		next := payloadEnd
		if sz&1 == 1 && next < len(raw) {
			next++
		}
		switch fourCC {
		case "EXIF", "XMP ":
			// Drop EXIF and XMP metadata chunks losslessly.
		case "VP8X":
			chunk := bytes.Clone(raw[pos:next])
			if len(chunk) >= 9 {
				// Clear EXIF (bit 3) and XMP (bit 2); preserve ICCP (bit 5), Alpha (bit 4), Anim (bit 1).
				chunk[8] &^= (1 << 3) | (1 << 2)
				if orientation != nil {
					chunk[8] |= 1 << 3
				}
			}
			body.Write(chunk)
		default:
			body.Write(raw[pos:next])
		}
		pos = next
	}

	if orientation != nil {
		body.WriteString("EXIF")
		_ = binary.Write(&body, binary.LittleEndian, uint32(len(orientation)))
		body.Write(orientation)
	}
	var out bytes.Buffer
	out.Grow(12 + body.Len())
	out.WriteString("RIFF")
	var u32 [4]byte
	binary.LittleEndian.PutUint32(u32[:], uint32(4+body.Len()))
	out.Write(u32[:])
	out.WriteString("WEBP")
	out.Write(body.Bytes())
	return out.Bytes(), true
}

func (a *AppUI) executeStripMetadata(c *myui.Context, target string, overwrite bool) {
	if target == "" || archive.IsVirtualPath(target) || app.IsTempClipboardPath(target) || a.State.Playlist.IsArchive() || a.confirmStripMetaSaving {
		return
	}
	tr := a.tr()
	if overwrite {
		if ok, reason := a.canOverwriteStripMetadata(target); !ok {
			if c != nil {
				a.toastError(c, reason)
			} else {
				a.pushToastError(reason)
			}
			return
		}
	}
	st := a.State
	host := st.Host
	watcher := st.Watcher
	quality := st.Settings.JPEGQuality

	version := a.confirmStripVersion
	checkSource := func() error {
		if !version.Matches(target) {
			return fmt.Errorf("%s", tr.SaveSourceChanged)
		}
		return nil
	}
	_, activeAst, _ := a.targetAssetStatus(target)
	runStrip := func(dstPath string) ([]byte, error) {
		if err := checkSource(); err != nil {
			return nil, err
		}
		raw, err := os.ReadFile(target)
		if err != nil {
			return nil, err
		}
		srcExt := strings.ToLower(filepath.Ext(target))
		dstExt := strings.ToLower(filepath.Ext(dstPath))
		if dstExt == "" {
			dstExt = srcExt
		}
		if editor.SameFormatFamily(srcExt, dstExt) {
			if stripped, ok := stripPrivacyMetadataBytes(raw, srcExt); ok && len(stripped) > 0 {
				return stripped, nil
			}
		}
		if overwrite && (srcExt == ".apng" || (activeAst != nil && activeAst.AnimDecoder != nil)) {
			return nil, fmt.Errorf("%s", tr.SaveNoOverwriteAnim)
		}
		// Re-check the actual container before a fallback that would flatten it.
		if overwrite {
			fresh, err := decoder.Decode(context.Background(), target)
			if err != nil {
				return nil, err
			}
			defer fresh.Close()
			switch {
			case fresh.AnimDecoder != nil:
				return nil, fmt.Errorf("%s", tr.SaveNoOverwriteAnim)
			case fresh.PageCount > 1:
				return nil, fmt.Errorf("%s", tr.SaveNoOverwriteMultiPage)
			case fresh.IsHDR() && dstExt != ".png":
				return nil, fmt.Errorf("%s", tr.SaveNoOverwriteHDR)
			case !assetFormatMatchesExt(fresh.Format, dstExt):
				return nil, fmt.Errorf(tr.SaveNoOverwriteFmt, extDisplayLabel(dstExt))
			}
		}
		// Safe fallback through existing metadata-stripping export pipeline (retains ICC, strips EXIF/XMP/IPTC).
		if !editor.SupportsEncodeExt(dstExt) {
			return nil, fmt.Errorf(tr.ToastUnsupportedExportFmt, extDisplayLabel(dstExt))
		}
		src, _, err := decoder.DecodeSourcePage(context.Background(), target, 0)
		if err != nil {
			return nil, err
		}
		return editor.EncodeWithOptions(src, dstExt, editor.ExportOptions{
			Quality:          quality,
			PreserveMetadata: false,
			StripEXIF:        true,
			SourcePath:       target,
		})
	}

	finishUI := func(ctx *myui.Context, savedPath string, isOverwrite bool, err error) {
		a.confirmStripMetaSaving = false
		if err != nil {
			msg := tr.ToastMetadataStripFailed + err.Error()
			if ctx != nil {
				a.toastError(ctx, msg)
			} else {
				a.pushToastError(msg)
			}
			return
		}
		a.confirmStripMetaOpen = false
		a.confirmStripMetaPath = ""
		a.metaStore.Invalidate(savedPath)
		a.thumbStore.Invalidate(savedPath)
		a.invalidateThumbAlpha(savedPath)
		a.invalidateEXIFExtra(savedPath)
		if platform.EqualPath(st.Playlist.Current(), savedPath) {
			a.inspSpecCache.valid = false
			st.ReloadCurrentFile()
		} else {
			if st.Cache != nil {
				st.Cache.Invalidate(savedPath)
			}
			if st.OnFileReloaded != nil {
				st.OnFileReloaded(savedPath)
			}
		}
		fmtStr := tr.ToastMetadataStrippedFmt
		if isOverwrite {
			fmtStr = tr.ToastMetadataStrippedOrigFmt
		}
		msg := fmt.Sprintf(fmtStr, filepath.Base(savedPath))
		if ctx != nil {
			a.notify(ctx, msg)
		} else {
			a.pushToast(msg)
		}
	}

	writeTo := func(dstPath string) {
		if strings.TrimSpace(dstPath) == "" {
			a.confirmStripMetaSaving = false
			return
		}
		if !overwrite && filepath.Ext(dstPath) == "" {
			dstPath += filepath.Ext(a.suggestStripCopyPath(target))
		}
		doSave := func() (string, error) {
			data, err := runStrip(dstPath)
			if err != nil {
				return "", err
			}
			if overwrite {
				if watcher != nil {
					watcher.SuppressPath(target, 2*time.Second)
				}
				return target, editor.SaveOverwriteChecked(target, data, checkSource)
			}
			return editor.SaveCopyAtomic(target, dstPath, data)
		}
		// Headless / synchronous test path vs real async desktop path
		if a.shellExtras() == nil && !a.asyncOffloadForce {
			saved, err := doSave()
			finishUI(c, saved, overwrite, err)
			return
		}
		a.saveWG.Add(1)
		go func() {
			defer a.saveWG.Done()
			saved, err := doSave()
			if host != nil {
				host.Update(func() {
					finishUI(nil, saved, overwrite, err)
				})
			} else {
				finishUI(nil, saved, overwrite, err)
			}
		}()
	}

	if overwrite {
		a.confirmStripMetaSaving = true
		writeTo(target)
		return
	}
	if host == nil {
		msg := tr.ToastMetadataStripFailed + "save dialog unavailable"
		if c != nil {
			a.toastError(c, msg)
		} else {
			a.pushToastError(msg)
		}
		return
	}
	a.confirmStripMetaSaving = true
	host.SaveFileDialog(a.suggestStripCopyPath(target), writeTo)
}

func (a *AppUI) buildConfirmStripMetaModal(c *myui.Context) {
	if !a.confirmStripMetaOpen {
		return
	}
	tr := a.tr()
	winW, _ := c.Size()
	target := a.confirmStripMetaPath
	if target == "" {
		target = a.activeTargetPath()
	}
	name := filepath.Base(target)
	canOverwrite, overwriteReason := a.canOverwriteStripMetadata(target)
	saving := a.confirmStripMetaSaving

	title := tr.StripMetaModalTitle
	desc := fmt.Sprintf(tr.StripMetaModalDescFmt, name)
	if !canOverwrite {
		desc = fmt.Sprintf(tr.StripMetaModalCopyOnlyDescFmt, name)
	}

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("strip-meta-backdrop")).
			Absolute().Fill().Center().Padding(24).
			Background(ColorModalScrim).
			Modal()

		backdrop.Children(func() {
			panel := myui.Column(c.Key("strip-meta-panel")).
				Width(min(float32(460), max(winW-32, 300))).Clip().
				Transition(myui.ElementTransition{
					Duration: 120 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6},
				}).
				Role(myui.RoleDialog).
				Label(title)
			a.styleAcrylicSheet(panel, RadiusModal)

			if !saving && (backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside()) {
				a.confirmStripMetaOpen = false
				a.confirmStripMetaPath = ""
				return
			}
			if !saving && backdrop.OverlayShortcut(0, myui.KeyEnter) {
				a.executeStripMetadata(c, target, false)
				return
			}
			if !saving && canOverwrite && a.matchOverlayShortcut(backdrop, app.ShortcutSaveOverwrite) {
				a.executeStripMetadata(c, target, true)
				return
			}

			panel.Children(func() {
				myui.Column(c).FillWidth().Padding(20, 22, 18, 22).Gap(7).Children(func() {
					myui.Row(c).FillWidth().Gap(8).AlignItems(myui.Center).Children(func() {
						myui.Icon(c, iconPrivacyShield).Size(15, 15).TextColor(ColorAccentBright).Shrink(0)
						myui.Text(c, title).FontSize(14.5).FontWeight(600).TextColor(ColorTextPrimary)
					})
					myui.Text(c, desc).FontSize(12).LineHeight(1.45).TextColor(ColorTextSecondary)
					if !canOverwrite && overwriteReason != "" {
						myui.Text(c.Key("strip-meta-no-overwrite-hint"), overwriteReason).
							FontSize(11).LineHeight(1.35).TextColor(ColorTextMuted)
					}
				})

				myui.Box(c).FillWidth().Height(1).Background(ColorHairline).Shrink(0)

				myui.Row(c).FillWidth().MinHeight(50).Padding(10, 18).Justify(myui.End).Gap(8).
					AlignItems(myui.Center).Background(ColorSheetFooterBg).Children(func() {
					cancelBtn := studioDialogBtn(c, "strip-meta-cancel", tr.CancelBtn, "Esc", dialogBtnGhost)
					if saving {
						cancelBtn.Opacity(0.55)
					}
					if !saving && cancelBtn.Clicked() {
						a.confirmStripMetaOpen = false
						a.confirmStripMetaPath = ""
					}
					if canOverwrite {
						overwriteBtn := studioDialogBtn(c, "strip-meta-overwrite", tr.SaveToCurrentBtn, a.scLabel(app.ShortcutSaveOverwrite), dialogBtnSecondary)
						if saving {
							overwriteBtn.Opacity(0.55)
						}
						if !saving && overwriteBtn.Clicked() {
							a.executeStripMetadata(c, target, true)
						}
					}
					saveAsBtn := studioDialogBtn(c, "strip-meta-save-as", tr.SaveAsNewBtn, "Enter", dialogBtnPrimary)
					if saving {
						saveAsBtn.Opacity(0.55)
					}
					if !saving && saveAsBtn.Clicked() {
						a.executeStripMetadata(c, target, false)
					}
				})
			})
		})
	})
}
