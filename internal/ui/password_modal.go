package ui

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"aicsiy/internal/archive"

	myui "github.com/egoist/mygo/ui"
)

func (a *AppUI) openArchivePasswordModal(archivePath, entryPath string, wrongPassword bool) {
	a.dismissTransientPopovers()
	a.archivePwdOpen = true
	a.archivePwdPath = archivePath
	a.archivePwdEntry = entryPath
	a.archivePwdDraft = ""
	a.archivePwdReveal = false
	if wrongPassword {
		a.archivePwdErr = a.tr().ArchivePwdWrongErr
	} else {
		a.archivePwdErr = ""
	}
	a.archivePwdHandle.SelectAll()
}

func (a *AppUI) closeArchivePasswordModal() {
	a.archivePwdOpen = false
	a.archivePwdPath = ""
	a.archivePwdEntry = ""
	a.archivePwdDraft = ""
	a.archivePwdErr = ""
	a.archivePwdReveal = false
}

func (a *AppUI) submitArchivePassword(c *myui.Context) {
	if !a.archivePwdOpen {
		return
	}
	arcPath := a.archivePwdPath
	entryPath := a.archivePwdEntry
	pwd := a.archivePwdDraft
	if pwd == "" {
		a.archivePwdErr = a.tr().ArchivePwdWrongErr
		return
	}
	// Clear draft immediately after capturing so no password lingers in UI state.
	a.archivePwdDraft = ""

	err := a.State.SubmitArchivePassword(arcPath, entryPath, pwd)
	if err != nil {
		if errors.Is(err, archive.ErrWrongPassword) || errors.Is(err, archive.ErrPasswordRequired) {
			a.archivePwdErr = a.tr().ArchivePwdWrongErr
			return
		}
		a.archivePwdErr = err.Error()
		if c != nil {
			a.toastError(c, err.Error())
		}
		return
	}
	a.closeArchivePasswordModal()
}

func (a *AppUI) buildArchivePasswordModal(c *myui.Context) {
	if !a.archivePwdOpen {
		return
	}
	tr := a.tr()
	winW, _ := c.Size()
	arcName := filepath.Base(a.archivePwdPath)
	if arcName == "" || arcName == "." {
		arcName = "archive"
	}

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("arc-pwd-backdrop")).
			Absolute().Fill().Center().Padding(24).
			Background(myui.RGBA(0, 0, 0, 0.28)).
			Modal()

		backdrop.Children(func() {
			panel := myui.Column(c.Key("arc-pwd-panel")).
				Width(min(float32(428), max(winW-32, 280))).Clip().
				Transition(myui.ElementTransition{
					Duration: 120 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6},
				}).
				Role(myui.RoleDialog).
				Label(tr.ArchivePwdTitle)
			a.styleAcrylicSheet(panel, RadiusModal)

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside() {
				a.closeArchivePasswordModal()
				return
			}

			panel.Children(func() {
				myui.Column(c).FillWidth().Padding(20, 22, 18, 22).Gap(10).Children(func() {
					myui.Text(c, tr.ArchivePwdTitle).FontSize(14.5).FontWeight(600).TextColor(ColorTextPrimary)
					myui.Text(c, fmt.Sprintf(tr.ArchivePwdDescFmt, arcName)).
						FontSize(12).TextColor(ColorTextSecondary)

					inpWrap := myui.Row(c.Key("arc-pwd-inp-wrap")).
						FillWidth().Height(36).Padding(0, 6, 0, 10).Gap(6).AlignItems(myui.Center).
						Radius(RadiusInput).Background(myui.RGBA(0, 0, 0, 0.28)).Border(1, ColorAccentBorder)
					inpWrap.Children(func() {
						inp := myui.TextInputBase(c.Key("arc-pwd-text-input"), &a.archivePwdDraft).
							Bind(&a.archivePwdHandle).
							Grow(1).MinWidth(0).AutoFocus().FontSize(13).Padding(0).
							Background(myui.Transparent).Border(0, myui.Transparent).
							FocusRingColor(myui.Transparent).TextColor(ColorTextPrimary).
							Placeholder(tr.ArchivePwdPlaceholder).Label(tr.ArchivePwdTitle)
						if !a.archivePwdReveal {
							inp.Password()
						}
						if inp.Submitted() {
							a.submitArchivePassword(c)
						}

						eyeTip := tr.ArchivePwdShowTip
						if a.archivePwdReveal {
							eyeTip = tr.ArchivePwdHideTip
						}
						eyeBtn := myui.Box(c.Key("arc-pwd-reveal-btn")).
							Size(26, 26).Center().Radius(RadiusControl).
							Cursor(myui.CursorPointer).Tooltip(eyeTip).Label(eyeTip)
						if eyeBtn.Hovered() {
							eyeBtn.Background(ColorChromeHoverBg)
						}
						eyeBtn.Children(func() {
							col := ColorTextMuted
							if a.archivePwdReveal {
								col = ColorAccentBright
							}
							myui.Icon(c, IconEye).Size(14, 14).TextColor(col)
						})
						if eyeBtn.Clicked() {
							a.archivePwdReveal = !a.archivePwdReveal
						}
					})

					if a.archivePwdErr != "" {
						myui.Text(c, a.archivePwdErr).FontSize(11.5).TextColor(ColorDangerText)
					}
				})

				myui.Box(c).FillWidth().Height(1).Background(ColorHairline).Shrink(0)

				myui.Row(c).FillWidth().MinHeight(50).Padding(10, 18).Justify(myui.End).Gap(8).
					AlignItems(myui.Center).Background(myui.RGBA(0, 0, 0, 0.20)).Children(func() {
					if studioDialogBtn(c, "arc-pwd-cancel", tr.CancelBtn, "Esc", dialogBtnGhost).Clicked() {
						a.closeArchivePasswordModal()
					}
					if studioDialogBtn(c, "arc-pwd-ok", tr.ArchivePwdUnlockBtn, "", dialogBtnPrimary).Clicked() {
						a.submitArchivePassword(c)
					}
				})
			})
		})
	})
}
