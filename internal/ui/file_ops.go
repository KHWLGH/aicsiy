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

// openRenameModal opens the inline F2 rename dialog pre-filled with the filename stem only,
// showing the original file extension as a fixed read-only badge so users never delete it by mistake.
func (a *AppUI) openRenameModal() {
	cur := a.State.Playlist.Current()
	if cur == "" || app.IsTempClipboardPath(cur) {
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
	if !a.renameOpen {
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
	cur := a.State.Playlist.Current()
	if cur == "" || a.State.Host == nil {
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

func (a *AppUI) requestPermDeleteCurrent(_ *myui.Context) {
	cur := a.State.Playlist.Current()
	if cur == "" || a.State.Host == nil {
		return
	}
	// Permanent deletion always shows an explicit danger confirmation modal.
	a.confirmPermDelete = true
	a.confirmDeletePath = cur
	a.confirmDeleteOpen = true
}

func (a *AppUI) copyCurrentFileToClipboard(c *myui.Context) {
	cur := a.State.Playlist.Current()
	if cur == "" {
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

// renderDisplaySafeSRGBPNG renders and encodes an image into an 8-bit sRGB PNG for Windows Wallpaper
// and Printing Wizard, cleanly tone-mapping HDR and converting wide-gamut / CMYK ICC profiles to sRGB
// so colors never wash out or desaturate in shell consumers that ignore PNG iCCP chunks.
func renderDisplaySafeSRGBPNG(src image.Image, sourcePath string, recipe editor.Recipe, rot90 int, anns []editor.Annotation) ([]byte, error) {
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
		return editor.EncodeWithOptions(hdrImg.ToSDRNRGBA(), ".png", editor.ExportOptions{})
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
	return editor.EncodeWithOptions(outImg, ".png", editor.ExportOptions{})
}

func (a *AppUI) setCurrentAsWallpaper(_ *myui.Context) {
	cur := a.State.Playlist.Current()
	ex := a.shellExtras()
	if cur == "" || ex == nil {
		return
	}
	tr := a.tr()
	ext := strings.ToLower(filepath.Ext(cur))
	_, asset, _ := a.State.CurrentAsset()
	needsSDRConvert := asset != nil && (asset.IsHDR() || isWideGamutOrCMYKProfile(asset.ColorProfile))
	nativeWallpaper := ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".bmp"
	if nativeWallpaper && !needsSDRConvert && !a.hasUnsavedEdits() {
		go func() {
			if err := ex.SetWallpaper(cur); err != nil {
				a.pushToastError(tr.ToastWallpaperFail + err.Error())
				return
			}
			a.pushToast(tr.ToastWallpaperSet)
		}()
		return
	}
	// Convert WebP/HEIC/AVIF/RAW/EXR/HDR/CMYK/wide-gamut/edited images to an 8-bit sRGB PNG in config dir before applying wallpaper.
	recipe := a.Recipe
	rot90 := a.editRotation90
	anns := a.Annotations.Clone().Items
	pageIdx := a.currentPageIndex()
	go func() {
		src, _, err := decoder.DecodeSourcePage(context.Background(), cur, pageIdx)
		if err != nil {
			a.pushToastError(tr.ToastWallpaperFail + err.Error())
			return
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

func (a *AppUI) printCurrentImage(_ *myui.Context) {
	cur := a.State.Playlist.Current()
	ex := a.shellExtras()
	if cur == "" || ex == nil {
		return
	}
	tr := a.tr()
	ext := strings.ToLower(filepath.Ext(cur))
	_, asset, _ := a.State.CurrentAsset()
	needsSDRConvert := asset != nil && (asset.IsHDR() || isWideGamutOrCMYKProfile(asset.ColorProfile))
	nativePrint := ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".bmp" || ext == ".tif" || ext == ".tiff"
	if nativePrint && !needsSDRConvert && !a.hasUnsavedEdits() {
		go func() {
			if err := ex.PrintFile(cur); err != nil {
				a.pushToastError(tr.ToastPrintFailed + err.Error())
				return
			}
			a.pushToast(tr.ToastPrintStarted)
		}()
		return
	}
	recipe := a.Recipe
	rot90 := a.editRotation90
	anns := a.Annotations.Clone().Items
	pageIdx := a.currentPageIndex()
	go func() {
		src, _, err := decoder.DecodeSourcePage(context.Background(), cur, pageIdx)
		if err != nil {
			a.pushToastError(tr.ToastPrintFailed + err.Error())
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
	cur := a.State.Playlist.Current()
	ex := a.shellExtras()
	if cur == "" || ex == nil {
		return
	}
	if err := ex.ShowOpenWith(cur); err != nil {
		a.toastError(c, a.tr().ToastOpenWithFail+err.Error())
	}
}

func (a *AppUI) refreshFolderAndCurrent(c *myui.Context) {
	if a.State.Host != nil && a.shellExtras() != nil {
		a.State.RefreshFolderAsync()
	} else {
		a.State.RefreshFolder()
	}
	if a.State.HasImage() {
		cur := a.State.Playlist.Current()
		a.metaStore.Invalidate(cur)
		a.thumbStore.Invalidate(cur)
		a.invalidateThumbAlpha(cur)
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
			Background(myui.RGBA(0, 0, 0, 0.52)).
			Modal()

		backdrop.Children(func() {
			panel := myui.Column(c.Key("rename-panel")).
				Width(min(float32(412), max(winW-32, 280))).
				Padding(20, 20, 18, 20).Gap(14).
				Transition(myui.ElementTransition{
					Duration: 120 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6},
				}).
				Role(myui.RoleDialog).
				Label(tr.RenameTitle)
			a.styleFloatingMenuPanel(panel, 16)

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside() {
				a.renameOpen = false
				a.renameTargetPath = ""
				a.renameErr = ""
				return
			}

			panel.Children(func() {
				myui.Text(c, tr.RenameTitle).FontSize(14.5).Bold().TextColor(ColorTextPrimary)

				inpWrap := myui.Row(c.Key("rename-inp-wrap")).
					FillWidth().Height(38).Padding(0, 8, 0, 11).Gap(6).AlignItems(myui.Center).
					Radius(9).Background(myui.RGBA(0, 0, 0, 0.28)).Border(1, ColorAccentBorder)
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
						myui.Box(c).Padding(3, 7).Radius(6).Background(myui.RGBA(255, 255, 255, 0.08)).Shrink(0).Children(func() {
							myui.Text(c, a.renameExt).FontSize(11.5).Font(FontMono).TextColor(ColorTextMuted).NoWrap()
						})
					}
				})

				if a.renameErr != "" {
					myui.Text(c, a.renameErr).FontSize(11.5).TextColor(ColorDangerText)
				}

				myui.Row(c).FillWidth().Justify(myui.End).Gap(8).Children(func() {
					cancelBtn := settingsNeutralBtn(c, "rename-cancel", nil, tr.CancelBtn, 32)
					if cancelBtn.Clicked() {
						a.renameOpen = false
						a.renameTargetPath = ""
						a.renameErr = ""
					}
					okBtn := myui.Box(c.Key("rename-ok")).
						Height(32).Padding(0, 16).Center().Radius(8).
						Background(myui.RGBA(56, 189, 248, 0.22)).Border(1, ColorAccentBorder).
						Cursor(myui.CursorPointer).Label(tr.RenameConfirmBtn)
					if okBtn.Hovered() {
						okBtn.Background(myui.RGBA(56, 189, 248, 0.34))
					}
					okBtn.Children(func() {
						myui.Text(c, tr.RenameConfirmBtn).FontSize(12).FontWeight(600).TextColor(ColorTextPrimary).NoWrap()
					})
					if okBtn.Clicked() {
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
			Background(myui.RGBA(0, 0, 0, 0.52)).
			Modal()

		backdrop.Children(func() {
			panel := myui.Column(c.Key("del-confirm-panel")).
				Width(min(float32(392), max(winW-32, 280))).
				Padding(20, 20, 18, 20).Gap(14).
				Transition(myui.ElementTransition{
					Duration: 120 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6},
				}).
				Role(myui.RoleDialog).
				Label(title)
			a.styleFloatingMenuPanel(panel, 16)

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
				myui.Text(c, title).FontSize(14.5).Bold().TextColor(ColorTextPrimary)
				myui.Text(c, desc).FontSize(12).TextColor(ColorTextSecondary)

				myui.Row(c).FillWidth().Justify(myui.End).Gap(8).Children(func() {
					cancelBtn := settingsNeutralBtn(c, "del-cancel", nil, tr.CancelBtn, 32)
					if cancelBtn.Clicked() {
						a.confirmDeleteOpen = false
						a.confirmPermDelete = false
						a.confirmDeletePath = ""
					}
					delBtn := myui.Box(c.Key("del-ok")).
						Height(32).Padding(0, 16).Center().Radius(8).
						Background(myui.RGBA(239, 68, 68, 0.24)).Border(1, myui.RGBA(248, 113, 113, 0.55)).
						Cursor(myui.CursorPointer).Label(confirmLbl)
					if delBtn.Hovered() {
						delBtn.Background(myui.RGBA(239, 68, 68, 0.36))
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
