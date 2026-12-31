package ui

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/decoder"
	"aicsiy/internal/i18n"
	"aicsiy/internal/platform"
	"aicsiy/internal/radiance"

	myui "github.com/egoist/mygo/ui"
)

const (
	settingsRailWidth     = float32(228)
	settingsSegStdWidth   = float32(248)
	settingsRowPadX       = float32(18)   // Authentic Windows 11 SettingsCard row horizontal padding
	settingsDividerInset  = float32(18)   // Aligned strictly with row text
	settingsNavPillRadius = RadiusControl // 6: compact sidebar selection row
	settingsSegTrackRad   = RadiusControl // 6: unified Fluent 2 segmented track
	settingsSegTrackPad   = float32(2)
	settingsSegThumbRad   = settingsSegTrackRad - settingsSegTrackPad // 4 (RadiusSubControl): strict concentricity
	settingsSwatchCardRad = RadiusContainer                           // 8
	settingsSwatchCardPad = float32(2)
	settingsSwatchPrevRad = settingsSwatchCardRad - settingsSwatchCardPad // 6 (RadiusControl): strict concentricity
)

type settingsDropdownOption struct {
	key    string
	label  string
	active bool
	onTap  func()
}

func (a *AppUI) settingsDropdown(
	c *myui.Context,
	btnKey string,
	menuLabel string,
	dropW float32,
	panelMinW float32,
	alignEnd bool,
	openPtr *bool,
	onOpen func(),
	opts []settingsDropdownOption,
) {
	if openPtr == nil || len(opts) == 0 {
		return
	}
	activeLabel := opts[0].label
	for _, opt := range opts {
		if opt.active {
			activeLabel = opt.label
			break
		}
	}
	if dropW < 120 {
		dropW = 156
	}
	btn := myui.Row(c.Key(btnKey)).
		Height(30).MinWidth(dropW).Padding(0, 10).Gap(8).
		AlignItems(myui.Center).
		Radius(RadiusControl).
		Cursor(myui.CursorPointer).
		Label(menuLabel + ": " + activeLabel)
	if alignEnd {
		btn.MaxWidth(dropW)
	}
	open := *openPtr
	switch {
	case open:
		btn.Background(ColorChromeHoverBg).Border(1, ColorAccentCyan)
	case btn.Hovered():
		btn.Background(ColorChromeHoverBg).Border(1, ColorControlBorder)
	default:
		btn.Background(ColorSurfaceSubtle).Border(1, ColorControlBorder)
	}
	btn.Children(func() {
		myui.Text(c, activeLabel).
			Grow(1).MinWidth(0).FontSize(12).FontWeight(500).
			TextColor(ColorTextPrimary).SingleLine()
		myui.Icon(c, IconChevronDown).Size(10, 10).TextColor(ColorTextSecondary).Shrink(0)
	})
	if btn.Clicked() {
		next := !open
		if next && onOpen != nil {
			onOpen()
		}
		*openPtr = next
	}
	myui.PopoverBase(c, btn, openPtr, func(panel myui.Element) {
		if alignEnd {
			panel.AttachTo(btn, myui.AnchorBottomEnd, myui.AnchorTopEnd).Margin(6, 0, 0, 0)
		} else {
			panel.AttachTo(btn, myui.AnchorBottomStart, myui.AnchorTopStart).Margin(6, 0, 0, 0)
		}
		panelW := max(dropW, max(panelMinW, 176))
		panel.Width(panelW).Padding(4, 4).Gap(2).Label(menuLabel)
		a.styleAcrylicPopover(panel, RadiusContainer)
		for _, opt := range opts {
			opt := opt
			item := myui.Row(c.Key(opt.key)).
				FillWidth().Height(28).Padding(0, 8).Gap(6).
				AlignItems(myui.Center).
				Radius(RadiusSubControl).
				Cursor(myui.CursorPointer).
				Label(opt.label)
			hov := item.Hovered()
			if hov {
				item.Background(ColorChromeHoverBg)
			}
			fg := ColorTextSecondary
			weight := 400
			if opt.active {
				fg = ColorTextPrimary
				weight = 600
			} else if hov {
				fg = ColorTextPrimary
			}
			item.Children(func() {
				myui.Box(c).Size(12, 12).Center().Shrink(0).Children(func() {
					if opt.active {
						myui.Icon(c, IconCheck).Size(11, 11).TextColor(ColorAccentBright)
					}
				})
				myui.Text(c, opt.label).
					Grow(1).MinWidth(0).FontSize(12).FontWeight(weight).
					TextColor(fg).SingleLine()
			})
			if item.Clicked() {
				*openPtr = false
				if opt.onTap != nil {
					opt.onTap()
				}
			}
		}
	})
}

type settingsSegOption struct {
	key    string
	label  string
	active bool
	onTap  func()
}

// buildSettingsCenter renders aicsiy's first-class full-window Settings Studio directly below
// the 44px unified top bar (zero floating fake window, zero overlapping titlebar chrome):
//   - Left Sidebar: full-height frosted docked navigation rail (1px vertical seam)
//   - Right Content Pane: full-height calm darkroom settings workspace with clean flat section rows
func (a *AppUI) buildSettingsCenter(c *myui.Context) {
	st := a.State
	tr := a.tr()
	winW, _ := c.Size()
	railW := settingsRailWidth
	switch {
	case winW < 620:
		railW = 148
	case winW < 760:
		railW = 176
	}
	railPadX := float32(10)
	railGap := float32(5)
	if railW == settingsRailWidth {
		railPadX = 12
		railGap = 6
	}
	bodyPadX := float32(40)
	if winW < 760 {
		bodyPadX = 16
	}
	bodyInnerW := min(winW-railW-bodyPadX*2, 760)
	segStdW := settingsSegStdWidth
	switch {
	case bodyInnerW < 360:
		segStdW = 0
	case bodyInnerW < 460:
		segStdW = clamp32F(bodyInnerW-152, 192, 248)
	}

	panel := myui.Row(c.Key("settings-panel")).
		Fill().Padding(topBarHeight, 0, 0, 0).
		AlignItems(myui.Stretch).
		Label(tr.SettingsTitle)

	panel.Children(func() {
		// 1. Full-height docked Left Navigation Rail (frosted studio rail + 1px right seam)
		rail := myui.Column(c.Key("settings-nav-rail")).
			Width(railW).FillHeight().Shrink(0)
		a.styleDockedSidePane(rail, false, true)
		rail.Children(func() {
			myui.Column(c.Key("settings-rail-list")).
				Grow(1).FillWidth().MinHeight(0).
				Padding(18, railPadX, 14, railPadX).Gap(railGap).
				Children(func() {
					type navCat struct {
						cat   app.SettingsCat
						key   string
						ico   *myui.SVG
						label string
					}
					renderNavItem := func(item navCat) {
						active := st.SettingsCat == item.cat
						nav := myui.Row(c.Key(item.key)).
							FillWidth().Height(36).Padding(0, 12).Gap(11).
							AlignItems(myui.Center).
							Radius(settingsNavPillRadius).
							Border(1, myui.Transparent).
							Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
							Cursor(myui.CursorPointer).
							Label(item.label)
						hov := nav.Hovered()
						fg := ColorTextSecondary
						icoCol := ColorTextMuted
						weight := 500
						if active {
							nav.Background(ColorActiveNeutralBg)
							if a.effectiveIncreaseContrast() {
								nav.Border(1, ColorHighContrastBorder)
							}
							fg = ColorTextPrimary
							icoCol = ColorAccentBright
							weight = 600
						} else if hov {
							nav.Background(ColorChromeHoverBg)
							fg = ColorTextPrimary
							icoCol = ColorTextSecondary
						}
						nav.Children(func() {
							if active {
								// Signature Windows 11 NavigationView 3×16px vertical rounded accent pill
								myui.Box(c).Absolute().Left(0).Top(10).Bottom(10).Width(3).Radius(1.5).Background(ColorAccentCyan)
							}
							myui.Box(c).Size(18, 18).Center().Shrink(0).Children(func() {
								myui.Icon(c, item.ico).Size(16, 16).TextColor(icoCol)
							})
							myui.Text(c, item.label).FontSize(13.5).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
							if item.cat == app.SettingsAbout && a.hasUnseenUpdateAvailable() {
								myui.Spacer(c)
								myui.Box(c).Size(6, 6).Radius(3).Background(ColorAccentCyan).Shrink(0)
							}
						})
						if nav.Clicked() {
							a.recordingShortcut = ""
							a.settingsLangDropOpen = false
							a.settingsArcEncDropOpen = false
							st.SettingsCat = item.cat
						}
					}

					// Semantic Cluster 1: Core Preferences
					renderNavItem(navCat{app.SettingsGeneral, "cat-gen", IconSettings, tr.CatGeneral})
					renderNavItem(navCat{app.SettingsAppearance, "cat-app", IconPalette, tr.CatAppearance})
					renderNavItem(navCat{app.SettingsViewing, "cat-view", IconFilmstrip, tr.CatViewing})
					renderNavItem(navCat{app.SettingsExport, "cat-exp", IconSave, tr.CatExport})

					// Quiet inset sidebar cluster divider
					myui.Box(c).FillWidth().Padding(5, 8).Shrink(0).Children(func() {
						myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
					})

					// Semantic Cluster 2: Reference & Info
					renderNavItem(navCat{app.SettingsShortcuts, "cat-sc", IconKeyboard, tr.CatShortcuts})
					renderNavItem(navCat{app.SettingsAbout, "cat-about", IconInfo, tr.CatAbout})

					myui.Spacer(c)

					// Quiet flat bottom reset action
					rstBtn := myui.Row(c.Key("settings-reset-btn")).
						FillWidth().Height(32).Padding(0, 10).Gap(8).
						AlignItems(myui.Center).
						Radius(settingsNavPillRadius).
						Border(1, myui.Transparent).
						Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
						Cursor(myui.CursorPointer).
						Label(tr.SetResetDefaults)
					rstCol := ColorTextMuted
					if rstBtn.Hovered() {
						rstBtn.Background(ColorChromeHoverBg).Border(1, ColorControlBorder)
						rstCol = ColorTextPrimary
					}
					rstBtn.Children(func() {
						myui.Box(c).Size(18, 18).Center().Shrink(0).Children(func() {
							myui.Icon(c, IconReset).Size(13, 13).TextColor(rstCol)
						})
						myui.Text(c, tr.SetResetDefaults).MinWidth(0).FontSize(12.5).FontWeight(500).TextColor(rstCol)
					})
					if rstBtn.Clicked() {
						a.recordingShortcut = ""
						a.settingsLangDropOpen = false
						a.settingsArcEncDropOpen = false
						a.archiveCLIDraft = ""
						a.archiveCLIDraftInit = false
						a.archiveCLIErr = ""
						a.archiveEngineChecked = time.Time{}
						a.uiScaleDraft = ""
						a.uiScaleFocused = false
						prevCM := st.Settings.ColorManagement
						st.Settings = app.DefaultSettings()
						st.ApplySettings()
						a.syncUIScale(c)
						st.PersistSettings()
						if prevCM != st.Settings.ColorManagement {
							st.ReloadColorManagedImages()
						}
						a.notify(c, a.tr().ToastSettingsReset)
					}
				})
		})

		// Subtle quiet 1px hairline separating nav rail and content workspace
		myui.Box(c).Width(1).FillHeight().Padding(14, 0, 16, 0).Shrink(0).Children(func() {
			myui.Box(c).Fill().Background(ColorHairline)
		})

		// 2. Full-height Right Content Workspace (centered balanced WinUI 3 reading column, zero right-side void)
		bodyCol := myui.Column(c.Key("settings-body-col")).Grow(1).FillHeight().MinWidth(0).MinHeight(0).Background(ColorDarkroomBg)
		bodyCol.Children(func() {
			var activeTitle string
			switch st.SettingsCat {
			case app.SettingsAppearance:
				activeTitle = tr.CatAppearance
			case app.SettingsViewing:
				activeTitle = tr.CatViewing
			case app.SettingsExport:
				activeTitle = tr.CatExport
			case app.SettingsShortcuts:
				activeTitle = tr.CatShortcuts
			case app.SettingsAbout:
				activeTitle = tr.CatAbout
			default:
				activeTitle = tr.CatGeneral
			}

			// Scrollable balanced Fluent 2 settings reading column
			myui.Scroll(c.Key(fmt.Sprintf("settings-scroll-%d", st.SettingsCat))).Grow(1).Shrink(1).MinHeight(0).FillWidth().Children(func() {
				myui.Column(c).FillWidth().AlignItems(myui.Center).Padding(30, bodyPadX, 44, bodyPadX).Children(func() {
					myui.Column(c.Key(fmt.Sprintf("set-cat-%d", st.SettingsCat))).
						FillWidth().MaxWidth(760).Gap(22).
						Children(func() {
							myui.Text(c, activeTitle).Padding(0, 0, 2, 2).FontSize(26).FontWeight(600).TextColor(ColorTextPrimary).NoWrap()
							switch st.SettingsCat {
							case app.SettingsAppearance:
								a.buildSettingsAppearancePane(c, segStdW, bodyInnerW)
							case app.SettingsViewing:
								a.buildSettingsViewingPane(c, segStdW, bodyInnerW)
							case app.SettingsExport:
								a.buildSettingsExportPane(c)
							case app.SettingsShortcuts:
								a.buildSettingsShortcutsPane(c, bodyInnerW)
							case app.SettingsAbout:
								a.buildSettingsAboutPane(c)
							default:
								a.buildSettingsGeneralPane(c, segStdW, bodyInnerW)
							}
						})
				})
			})
		})
	})
}

func (a *AppUI) buildSettingsGeneralPane(c *myui.Context, segStdW, bodyInnerW float32) {
	st := a.State
	tr := a.tr()
	incContrast := a.effectiveIncreaseContrast()

	// Card 1: App & Window (Language, Opening New Images, Always On Top, Low Resource Mode)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecAppWindow)
		settingsGroup(c, "set-grp-app-window", incContrast, func() {
			settingsControlRow(c, "set-lang", tr.SetLangTitle, segStdW == 0, func() {
				langOpts := make([]settingsDropdownOption, 0, 1+len(i18n.AllLangs()))
				langOpts = append(langOpts, settingsDropdownOption{
					key:    "lang-opt-auto",
					label:  tr.SetLangAuto,
					active: st.Settings.Language == "auto",
					onTap:  func() { st.SetLanguage("auto") },
				})
				for _, l := range i18n.AllLangs() {
					code := l.Code()
					langOpts = append(langOpts, settingsDropdownOption{
						key:    "lang-opt-" + code,
						label:  l.DisplayName(),
						active: st.Settings.Language == code,
						onTap:  func() { st.SetLanguage(code) },
					})
				}
				dropW := float32(156)
				if segStdW > 0 {
					dropW = max(min(segStdW, 196), 156)
				}
				a.settingsDropdown(c, "set-lang-btn", tr.SetLangTitle, dropW, 176, segStdW > 0, &a.settingsLangDropOpen, func() {
					a.settingsArcEncDropOpen = false
				}, langOpts)
			})
			settingsDivider(c)
			otOpts := []settingsSegOption{
				{key: "ot-opt-ask", label: tr.OpenOptAsk, active: st.Settings.OpenTarget == app.OpenAskEveryTime, onTap: func() {
					st.Settings.OpenTarget = app.OpenAskEveryTime
					st.PersistSettings()
				}},
				{key: "ot-opt-replace", label: tr.OpenOptReplace, active: st.Settings.OpenTarget == app.OpenReplaceCurrent, onTap: func() {
					st.Settings.OpenTarget = app.OpenReplaceCurrent
					st.PersistSettings()
				}},
				{key: "ot-opt-newwin", label: tr.OpenOptNewWin, active: st.Settings.OpenTarget == app.OpenInNewWindow, onTap: func() {
					st.Settings.OpenTarget = app.OpenInNewWindow
					st.PersistSettings()
				}},
			}
			otStack := settingsSegShouldStack(c, bodyInnerW, segStdW, otOpts)
			otW := segStdW
			if otStack {
				otW = 0
			}
			settingsControlRow(c, "set-open-target", tr.SetOpenTargetTitle, otStack, func() {
				settingsSegBar(c, otW, otOpts)
			})
			settingsDivider(c)
			settingsToggleRow(c, "set-pin", tr.SetPinTitle, st.Pinned, func() {
				a.togglePin(c)
			})
			settingsDivider(c)
			settingsToggleRowSub(c, "set-low-resource-mode", tr.SetLowResourceModeTitle, tr.SetLowResourceModeSub, st.Settings.LowResourceMode, func() {
				st.Settings.LowResourceMode = !st.Settings.LowResourceMode
				st.ApplySettings()
				st.PersistSettings()
			})
		})
	})

	// Card 2: File Safety (Confirm Before Delete)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecFileSafety)
		settingsGroup(c, "set-grp-file-safety", incContrast, func() {
			settingsToggleRowSub(c, "set-confirm-del", tr.SetConfirmDelTitle, tr.SetConfirmDelSub, st.Settings.ConfirmDelete, func() {
				st.Settings.ConfirmDelete = !st.Settings.ConfirmDelete
				st.Settings.ConfirmDeleteCustomized = true
				st.PersistSettings()
			})
		})
	})

	// Card 2: Archive Browsing (7-Zip / NanaZip Engine Status + Solid Spill Cache Quota)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecArchive)
		settingsGroup(c, "set-grp-archive", incContrast, func() {
			if time.Since(a.archiveEngineChecked) >= 10*time.Second && a.archiveEngineBusy.CompareAndSwap(false, true) {
				if a.shellExtras() == nil {
					name := ""
					if cli, ok := archive.DetectActiveCLI(); ok {
						name = filepath.Base(cli.Path)
					}
					a.archiveEngineName = name
					a.archiveEngineChecked = time.Now()
					a.archiveEngineBusy.Store(false)
				} else {
					host := st.Host
					go func() {
						defer a.archiveEngineBusy.Store(false)
						name := ""
						if cli, ok := archive.DetectActiveCLI(); ok {
							name = filepath.Base(cli.Path)
						}
						now := time.Now()
						if host != nil {
							host.Update(func() {
								a.archiveEngineName = name
								a.archiveEngineChecked = now
							})
						}
					}()
				}
			}
			found := a.archiveEngineName != ""
			statusText := tr.SetArchiveEngineMissing
			dotCol := ColorTextMuted
			if found {
				statusText = fmt.Sprintf(tr.SetArchiveEngineDetected, a.archiveEngineName)
				dotCol = ColorSuccessDot
			}
			settingsControlRowSub(c, "set-arc-engine", tr.SetArchiveEngineTitle, statusText, segStdW == 0, func() {
				badgeText := "ZIP / TAR"
				if found {
					badgeText = "7z / RAR / ZIP / TAR"
				}
				myui.Row(c).Height(28).Padding(0, 10).Gap(7).AlignItems(myui.Center).
					Radius(RadiusControl).Background(ColorControlFillBg).Border(1, ColorControlBorder).Shrink(0).Children(func() {
					myui.Box(c).Size(6, 6).Radius(3).Background(dotCol).Shrink(0)
					myui.Text(c, badgeText).FontSize(11.5).Font(FontMono).TextColor(ColorTextSecondary).NoWrap()
				})
			})
			settingsDivider(c)
			a.buildArchiveCLIRow(c)
			settingsDivider(c)
			settingsControlRowSub(c, "set-arc-quota", tr.SetArchiveQuotaTitle, tr.SetArchiveQuotaSub, segStdW == 0, func() {
				curMB := st.Settings.ArchiveSpillQuotaMB
				settingsSegBar(c, segStdW, []settingsSegOption{
					{key: "arc-q-128", label: "128M", active: curMB == 128, onTap: func() {
						st.Settings.ArchiveSpillQuotaMB = 128
						st.ApplySettings()
						st.PersistSettings()
					}},
					{key: "arc-q-256", label: "256M", active: curMB == 256, onTap: func() {
						st.Settings.ArchiveSpillQuotaMB = 256
						st.ApplySettings()
						st.PersistSettings()
					}},
					{key: "arc-q-512", label: "512M", active: curMB == 512, onTap: func() {
						st.Settings.ArchiveSpillQuotaMB = 512
						st.ApplySettings()
						st.PersistSettings()
					}},
					{key: "arc-q-1024", label: "1G", active: curMB == 1024, onTap: func() {
						st.Settings.ArchiveSpillQuotaMB = 1024
						st.ApplySettings()
						st.PersistSettings()
					}},
				})
			})
			settingsDivider(c)
			a.buildArchiveEncodingRow(c, segStdW)
		})
	})

	// Card 3: OS System Integration (File Associations, Default Apps, Windows Shell Thumbnails, RAW Engine)
	if st.Host != nil && (runtime.GOOS == "windows" || runtime.GOOS == "linux" || runtime.GOOS == "darwin") {
		if !a.fileAssocValid {
			if a.shellExtras() == nil {
				a.fileAssocCached = st.Host.IsFileAssociated()
				a.fileAssocValid = true
			} else if a.fileAssocBusy.CompareAndSwap(false, true) {
				host := st.Host
				go func() {
					defer a.fileAssocBusy.Store(false)
					val := host.IsFileAssociated()
					host.Update(func() {
						a.fileAssocCached = val
						a.fileAssocValid = true
					})
				}()
			}
		}
		assoc := a.fileAssocCached
		myui.Column(c).FillWidth().Gap(7).Children(func() {
			settingsSectionLabel(c, tr.SetSecSystem)
			settingsGroup(c, "set-grp-win", incContrast, func() {
				settingsControlRow(c, "set-win-assoc", tr.SetWinAssocTitle, segStdW == 0, func() {
					myui.Row(c).Gap(6).AlignItems(myui.Center).Children(func() {
						if runtime.GOOS == "darwin" {
							statusLbl := tr.MacAppBundleRequired
							dotCol := ColorTextMuted
							if assoc {
								statusLbl = tr.MacAppBundleManaged
								dotCol = ColorSuccessDot
							}
							myui.Row(c).Height(28).Padding(0, 10).Gap(7).AlignItems(myui.Center).
								Radius(RadiusControl).Background(ColorControlFillBg).Border(1, ColorControlBorder).Shrink(0).Children(func() {
								myui.Box(c).Size(6, 6).Radius(3).Background(dotCol).Shrink(0)
								myui.Text(c, statusLbl).FontSize(11.5).TextColor(ColorTextSecondary).NoWrap()
							})
						} else {
							btnLbl := tr.BtnRegisterAssoc
							if assoc {
								btnLbl = tr.BtnUnregisterAssoc
							}
							busy := a.fileAssocBusy.Load()
							btn := settingsNeutralBtn(c, "btn-win-assoc", nil, btnLbl, 32)
							if busy {
								btn.Opacity(0.55)
							}
							if btn.Clicked() && !busy {
								if a.shellExtras() == nil {
									// Keep headless unit-test hosts deterministic & synchronous.
									if assoc {
										if err := st.Host.UnregisterFileAssociations(); err != nil {
											a.toastError(c, tr.ToastAssocFailed+err.Error())
										} else {
											a.notify(c, tr.ToastAssocRemoved)
										}
									} else {
										if err := st.Host.RegisterFileAssociations(); err != nil {
											a.toastError(c, tr.ToastAssocFailed+err.Error())
										} else {
											a.notify(c, tr.ToastAssocDone)
										}
									}
									a.fileAssocCached = st.Host.IsFileAssociated()
									a.fileAssocValid = true
								} else if a.fileAssocBusy.CompareAndSwap(false, true) {
									wantUnreg := assoc
									host := st.Host
									go func() {
										defer a.fileAssocBusy.Store(false)
										var err error
										if wantUnreg {
											err = host.UnregisterFileAssociations()
										} else {
											err = host.RegisterFileAssociations()
										}
										newAssoc := host.IsFileAssociated()
										host.Update(func() {
											a.fileAssocCached = newAssoc
											a.fileAssocValid = true
											if err != nil {
												a.pushToastError(tr.ToastAssocFailed + err.Error())
											} else if wantUnreg {
												a.pushToast(tr.ToastAssocRemoved)
											} else {
												a.pushToast(tr.ToastAssocDone)
											}
										})
									}()
								}
							}
						}
						if a.canOpenDefaultApps() {
							if ex := a.shellExtras(); ex != nil {
								defBtn := settingsNeutralBtn(c, "btn-win-defapps", nil, tr.BtnOpenDefaultApps, 32)
								if defBtn.Clicked() {
									if err := ex.OpenDefaultApps(); err != nil {
										a.toastError(c, err.Error())
									}
								}
							}
						}
					})
				})
				if runtime.GOOS == "windows" {
					if thHost, ok := st.Host.(app.ShellThumbHost); ok {
						if !a.shellThumbValid {
							if a.shellExtras() == nil {
								a.shellThumbAvail = thHost.IsShellThumbAvailable()
								if a.shellThumbAvail {
									a.shellThumbCached = thHost.IsShellThumbRegistered()
								}
								a.shellThumbValid = true
							} else if a.shellThumbBusy.CompareAndSwap(false, true) {
								host := st.Host
								go func() {
									defer a.shellThumbBusy.Store(false)
									avail := thHost.IsShellThumbAvailable()
									reg := false
									if avail {
										reg = thHost.IsShellThumbRegistered()
									}
									host.Update(func() {
										a.shellThumbAvail = avail
										a.shellThumbCached = reg
										a.shellThumbValid = true
									})
								}()
							}
						}
						if a.shellThumbAvail {
							settingsDivider(c)
							thumbReg := a.shellThumbCached
							settingsControlRowSub(c, "set-win-shellthumb", tr.SetShellThumbTitle, tr.SetShellThumbSub, segStdW == 0, func() {
								btnLbl := tr.BtnEnableShellThumb
								if thumbReg {
									btnLbl = tr.BtnDisableShellThumb
								}
								busy := a.shellThumbBusy.Load()
								btn := settingsNeutralBtn(c, "btn-win-shellthumb", nil, btnLbl, 32)
								if busy {
									btn.Opacity(0.55)
								}
								if btn.Clicked() && !busy {
									if a.shellExtras() == nil {
										if thumbReg {
											if err := thHost.UnregisterShellThumb(); err != nil {
												a.toastError(c, tr.ToastShellThumbFailed+err.Error())
											} else {
												a.notify(c, tr.ToastShellThumbDisabled)
											}
										} else {
											if err := thHost.RegisterShellThumb(); err != nil {
												a.toastError(c, tr.ToastShellThumbFailed+err.Error())
											} else {
												a.notify(c, tr.ToastShellThumbEnabled)
											}
										}
										a.shellThumbCached = thHost.IsShellThumbRegistered()
										a.shellThumbValid = true
									} else if a.shellThumbBusy.CompareAndSwap(false, true) {
										wantUnreg := thumbReg
										host := st.Host
										go func() {
											defer a.shellThumbBusy.Store(false)
											var err error
											if wantUnreg {
												err = thHost.UnregisterShellThumb()
											} else {
												err = thHost.RegisterShellThumb()
											}
											newReg := thHost.IsShellThumbRegistered()
											host.Update(func() {
												a.shellThumbCached = newReg
												a.shellThumbValid = true
												if err != nil {
													a.pushToastError(tr.ToastShellThumbFailed + err.Error())
												} else if wantUnreg {
													a.pushToast(tr.ToastShellThumbDisabled)
												} else {
													a.pushToast(tr.ToastShellThumbEnabled)
												}
											})
										}()
									}
								}
							})
						}
					}
				}
				settingsDivider(c)
				settingsControlRow(c, "set-win-rawengine", tr.SetRAWEngineTitle, segStdW == 0, func() {
					fastRAW := decoder.HasFastRAWBackend()
					dotCol := ColorTextMuted
					engineName := rawFallbackEngineNameForLang(st.Lang, runtime.GOOS)
					if fastRAW {
						dotCol = ColorSuccessDot
						engineName = tr.RAWEngineRust
					}
					myui.Row(c).Height(28).Padding(0, 10).Gap(7).AlignItems(myui.Center).
						Radius(RadiusControl).Background(ColorControlFillBg).Border(1, ColorControlBorder).Shrink(0).Children(func() {
						myui.Box(c).Size(6, 6).Radius(3).Background(dotCol).Shrink(0)
						myui.Text(c, engineName).FontSize(11.5).Font(FontMono).TextColor(ColorTextSecondary).NoWrap()
					})
				})
			})
		})
	}
}

func rawFallbackEngineName(goos string) string {
	return rawFallbackEngineNameForLang(i18n.LangEN, goos)
}

func rawFallbackEngineNameForLang(lang i18n.Lang, goos string) string {
	tr := i18n.Get(lang)
	if goos == "windows" {
		return tr.RAWEngineWindowsWIC
	}
	return tr.RAWEngineBuiltinFallback
}

func (a *AppUI) buildSettingsAppearancePane(c *myui.Context, segStdW, bodyInnerW float32) {
	st := a.State
	tr := a.tr()
	incContrast := a.effectiveIncreaseContrast()

	// Card 1: Theme Mode (Follow System / Dark / Light visual window previews)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecBackdrop)
		settingsGroup(c, "set-bg", incContrast, func() {
			myui.Column(c.Key("set-bg-cards-wrap")).
				FillWidth().Padding(11, settingsRowPadX).Gap(8).
				Children(func() {
					themeOpts := []struct {
						mode  app.ThemeMode
						key   string
						label string
					}{
						{app.ThemeSystem, "theme-opt-system", tr.ThemeSystem},
						{app.ThemeDark, "theme-opt-dark", tr.ThemeDark},
						{app.ThemeLight, "theme-opt-light", tr.ThemeLight},
					}

					myui.Row(c.Key("set-bg-swatch-row")).FillWidth().Gap(9).Children(func() {
						for _, opt := range themeOpts {
							opt := opt
							clicked := settingsSwatch(c, opt.key, opt.label, st.ThemeMode == opt.mode, func() {
								preview := myui.Box(c).FillWidth().Height(42).Radius(settingsSwatchPrevRad)
								preview.Draw(func(p *myui.Painter, r myui.Rect) {
									p.Clip(r, settingsSwatchPrevRad, func() {
										switch opt.mode {
										case app.ThemeSystem:
											halfW := r.W * 0.5
											// Left: Light neutral floor + white sidebar accent
											p.Fill(myui.Rect{X: r.X, Y: r.Y, W: halfW, H: r.H}, myui.Hex("#F3F3F5"), 0)
											// Right: Dark neutral floor + charcoal sidebar card
											p.Fill(myui.Rect{X: r.X + halfW, Y: r.Y, W: r.W - halfW, H: r.H}, myui.Hex("#18181A"), 0)
											p.Fill(myui.Rect{X: r.X + r.W*0.74, Y: r.Y + 6, W: r.W*0.26 - 4, H: r.H - 10}, myui.Hex("#232327"), 3)
											p.Line(r.X+halfW, r.Y, r.X+halfW, r.Y+r.H, 1, myui.RGBA(128, 128, 134, 0.25))
										case app.ThemeDark:
											p.Fill(r, myui.Hex("#18181A"), 0)
											p.Fill(myui.Rect{X: r.X + r.W*0.74, Y: r.Y + 6, W: r.W*0.26 - 4, H: r.H - 10}, myui.Hex("#232327"), 3)
										case app.ThemeLight:
											p.Fill(r, myui.Hex("#F3F3F5"), 0)
											p.Fill(myui.Rect{X: r.X + r.W*0.74, Y: r.Y + 6, W: r.W*0.26 - 4, H: r.H - 10}, myui.Hex("#FFFFFF"), 3)
											p.Stroke(myui.Rect{X: r.X + r.W*0.74, Y: r.Y + 6, W: r.W*0.26 - 4, H: r.H - 10}, myui.RGBA(0, 0, 0, 0.08), 3, 0.75)
										}
										// Subtle miniature landscape photo frame inside each preview stage
										pw := r.W * 0.42
										ph := r.H * 0.56
										pr := myui.Rect{X: r.X + (r.W*0.74-pw)*0.5, Y: r.Y + (r.H-ph)*0.5 + 1, W: pw, H: ph}
										p.Shadow(pr, 3, 0, 1.5, 4, 0, myui.RGBA(0, 0, 0, 0.26))
										p.FillGradient(pr, myui.LinearGradient{
											Angle: 155,
											From:  myui.Hex("#5B7FA6"),
											To:    myui.Hex("#28394D"),
										}, 3)
										p.Stroke(pr, myui.RGBA(255, 255, 255, 0.16), 3, 0.75)
									})
									p.Stroke(r, ColorControlBorder, settingsSwatchPrevRad, 0.75)
								})
							})
							if clicked {
								st.SetThemeMode(opt.mode)
							}
						}
					})
				})
		})
	})

	// Card 2: Accent Color (Follow System vs Custom)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecAccent)
		settingsGroup(c, "set-grp-accent", incContrast, func() {
			settingsControlRow(c, "set-accent-mode", tr.SetAccentModeTitle, segStdW == 0, func() {
				settingsSegBar(c, segStdW, []settingsSegOption{
					{key: "acc-opt-system", label: tr.AccentOptSystem, active: st.Settings.AccentMode == app.AccentSystem, onTap: func() {
						st.Settings.AccentMode = app.AccentSystem
						st.PersistSettings()
					}},
					{key: "acc-opt-custom", label: tr.AccentOptCustom, active: st.Settings.AccentMode == app.AccentCustom, onTap: func() {
						st.Settings.AccentMode = app.AccentCustom
						if st.Settings.AccentColor == "" {
							st.Settings.AccentColor = app.DefaultAccentHex
						}
						a.accentHexDraft = st.Settings.AccentColor
						st.PersistSettings()
					}},
				})
			})

			if st.Settings.AccentMode == app.AccentCustom {
				settingsDivider(c)
				if a.accentHexDraft == "" {
					a.accentHexDraft = st.Settings.AccentColor
				}
				settingsControlRow(c, "set-accent-color", tr.SetAccentColorTitle, segStdW == 0, func() {
					myui.Row(c).AlignItems(myui.Center).Gap(8).Wrap().Children(func() {
						myui.Row(c).AlignItems(myui.Center).Gap(6).Children(func() {
							for _, sw := range AccentSwatches {
								sw := sw
								swName := accentSwatchName(sw, st.Lang)
								active := st.Settings.AccentColor == sw.Hex
								dot := myui.Box(c.Key("acc-sw-"+sw.Hex)).
									Size(22, 22).Radius(11).Center().Shrink(0).
									Cursor(myui.CursorPointer).
									Tooltip(swName + " (" + sw.Hex + ")").
									Label(swName)
								swCol := myui.Hex(sw.Hex)
								if active {
									dot.Border(1.75, ColorTextPrimary)
								} else if dot.Hovered() {
									dot.Border(1.25, ColorSwatchHoverRing)
								}
								dot.Children(func() {
									inner := myui.Box(c).Size(14, 14).Radius(7).Background(swCol)
									if !active {
										inner.Border(1, ColorSwatchRim)
									}
								})
								if dot.Clicked() {
									st.Settings.AccentColor = sw.Hex
									a.accentHexDraft = sw.Hex
									st.PersistSettings()
								}
							}
						})

						hexWrap := myui.Row(c.Key("acc-hex-wrap")).
							Width(86).Height(28).Padding(0, 8).AlignItems(myui.Center).
							Radius(RadiusControl).Background(ColorMatteTrackBg).Border(1, ColorMatteBorder)
						hexWrap.Children(func() {
							prev := a.accentHexDraft
							inp := myui.TextInputBase(c.Key("acc-hex-input"), &a.accentHexDraft).
								Grow(1).MinWidth(0).FontSize(11.5).Font(FontMono).Padding(0).
								Background(myui.Transparent).Border(0, myui.Transparent).
								FocusRingColor(myui.Transparent).TextColor(ColorTextPrimary).
								Placeholder(app.DefaultAccentHex).Label(tr.SetAccentColorTitle)
							if a.accentHexDraft != prev || inp.Submitted() {
								if _, _, _, norm, ok := app.NormalizeHexColor(a.accentHexDraft); ok {
									if st.Settings.AccentColor != norm {
										st.Settings.AccentColor = norm
										st.PersistSettings()
									}
									if inp.Submitted() {
										a.accentHexDraft = norm
									}
								}
							}
						})
					})
				})
			}
		})
	})

	// Card 3: Transparency Background (Alpha Grid + Dark/Light Tone Segmented Bar)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecAlphaBg)
		settingsGroup(c, "set-grp-alpha", incContrast, func() {
			settingsToggleRow(c, "set-alpha-grid", tr.SetAlphaGridTitle, st.Settings.ShowAlphaGrid, func() {
				st.Settings.ShowAlphaGrid = !st.Settings.ShowAlphaGrid
				st.Settings.AlphaGridCustomized = true
				st.PersistSettings()
			})
			if st.Settings.ShowAlphaGrid {
				settingsDivider(c)
				settingsControlRow(c, "set-alpha-tone", tr.SetAlphaGridToneTitle, segStdW == 0, func() {
					settingsSegBar(c, segStdW, []settingsSegOption{
						{key: "alpha-tone-dark", label: tr.AlphaToneDark, active: !st.Settings.AlphaGridLight, onTap: func() {
							st.Settings.AlphaGridLight = false
							st.PersistSettings()
						}},
						{key: "alpha-tone-light", label: tr.AlphaToneLight, active: st.Settings.AlphaGridLight, onTap: func() {
							st.Settings.AlphaGridLight = true
							st.PersistSettings()
						}},
					})
				})
			}
		})
	})

	// Card 4: Interface Scale (independent of system DPI; leaves canvas physical zoom untouched)
	scaleSec := myui.Column(c.Key("set-ui-scale-sec")).FillWidth().Gap(7)
	if a.uiScaleScrollNeed {
		scaleSec.ScrollIntoView()
		a.uiScaleScrollNeed = false
	}
	scaleSec.Children(func() {
		settingsSectionLabel(c, tr.SetSecUIScale)
		settingsGroup(c, "set-grp-ui-scale", incContrast, func() {
			curPct := app.ClampUIScale(st.Settings.UIScale)
			scaleSegW := float32(0)
			if segStdW > 0 {
				scaleSegW = clamp32F(max(segStdW, 276), segStdW, max(bodyInnerW-180, segStdW))
			}
			scaleOpts := make([]settingsSegOption, len(app.UIScalePresets))
			for i, preset := range app.UIScalePresets {
				preset := preset
				scaleOpts[i] = settingsSegOption{
					key:    fmt.Sprintf("ui-scale-opt-%d", preset),
					label:  fmt.Sprintf("%d%%", preset),
					active: curPct == preset,
					onTap: func() {
						a.uiScaleFocused = false
						a.setUIScalePct(c, preset)
					},
				}
			}
			settingsControlRowSub(c, "set-ui-scale-presets", tr.SetUIScaleTitle, tr.SetUIScaleSub, settingsSegShouldStack(c, bodyInnerW, scaleSegW, scaleOpts), func() {
				w := scaleSegW
				if settingsSegShouldStack(c, bodyInnerW, scaleSegW, scaleOpts) {
					w = 0
				}
				settingsSegBar(c, w, scaleOpts)
			})
			settingsDivider(c)
			if !a.uiScaleFocused {
				a.uiScaleDraft = strconv.Itoa(curPct)
			}
			settingsControlRowSub(c, "set-ui-scale-custom", tr.SetUIScaleCustomTitle, tr.SetUIScaleCustomSub, segStdW == 0, func() {
				myui.Row(c).AlignItems(myui.Center).Gap(6).Wrap().Children(func() {
					canDec := curPct > app.MinUIScale
					if settingsScaleStepBtn(c, "ui-scale-dec", IconMinus, tr.UIScaleDecreaseTip, !canDec, incContrast).Clicked() && canDec {
						a.uiScaleFocused = false
						a.setUIScalePct(c, app.ClampUIScale(st.Settings.UIScale)-5)
					}

					inpBorder := ColorMatteBorder
					if a.uiScaleFocused {
						inpBorder = ColorAccentBorder
					} else if incContrast {
						inpBorder = ColorHighContrastBorder
					}
					inpWrap := myui.Row(c.Key("ui-scale-input-wrap")).
						Width(76).Height(28).Padding(0, 8).Gap(2).AlignItems(myui.Center).
						Radius(RadiusControl).Background(ColorMatteTrackBg).Border(1, inpBorder).Shrink(0)
					inpWrap.Children(func() {
						wasFocused := a.uiScaleFocused
						inp := myui.TextInputBase(c.Key("ui-scale-input"), &a.uiScaleDraft).
							Grow(1).MinWidth(0).FontSize(12).Font(FontMono).FontFeatures("tnum").Padding(0).
							Background(myui.Transparent).Border(0, myui.Transparent).
							FocusRingColor(myui.Transparent).TextColor(ColorTextPrimary).
							Placeholder("100").Label(tr.SetUIScaleCustomTitle)
						foc := inp.Focused()
						a.uiScaleFocused = foc
						if inp.Submitted() || (wasFocused && !foc) {
							if pct, ok := parseUIScaleInput(a.uiScaleDraft); ok {
								a.setUIScalePct(c, pct)
							} else {
								a.uiScaleDraft = strconv.Itoa(app.ClampUIScale(st.Settings.UIScale))
							}
						}
						myui.Text(c, "%").FontSize(11.5).Font(FontMono).TextColor(ColorTextMuted).NoWrap().Shrink(0)
					})

					latestPct := app.ClampUIScale(st.Settings.UIScale)
					canInc := latestPct < app.MaxUIScale
					if settingsScaleStepBtn(c, "ui-scale-inc", IconPlus, tr.UIScaleIncreaseTip, !canInc, incContrast).Clicked() && canInc {
						a.uiScaleFocused = false
						a.setUIScalePct(c, app.ClampUIScale(st.Settings.UIScale)+5)
					}

					if app.ClampUIScale(st.Settings.UIScale) != app.DefaultUIScale {
						if settingsInlineBtn(c, "ui-scale-reset", IconReset, tr.UIScaleResetBtn, 28).Clicked() {
							a.uiScaleFocused = false
							a.setUIScalePct(c, app.DefaultUIScale)
						}
					}
				})
			})
		})
	})

	// Card 5: Accessibility (Reduce Transparency + Increase Contrast)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecAccessibility)
		settingsGroup(c, "set-grp-a11y", incContrast, func() {
			settingsToggleRow(c, "set-reduce-trans", tr.SetReduceTransTitle, st.Settings.ReduceTransparency, func() {
				st.Settings.ReduceTransparency = !st.Settings.ReduceTransparency
				st.ApplySettings()
				st.PersistSettings()
			})
			settingsDivider(c)
			settingsToggleRow(c, "set-inc-contrast", tr.SetIncContrastTitle, st.Settings.IncreaseContrast, func() {
				st.Settings.IncreaseContrast = !st.Settings.IncreaseContrast
				st.PersistSettings()
			})
		})
	})

	a.buildPhotoSettings(c, segStdW, bodyInnerW)
}

func (a *AppUI) buildSettingsViewingPane(c *myui.Context, segStdW, bodyInnerW float32) {
	st := a.State
	tr := a.tr()
	incContrast := a.effectiveIncreaseContrast()

	// Card 1: Interface & Chrome (Open Mode, Auto-Hide Chrome, Bottom Filmstrip, Zoom Minimap)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecUiChrome)
		settingsGroup(c, "set-grp-ui-chrome", incContrast, func() {
			ovOpts := []settingsSegOption{
				{key: "ov-opt-standard", label: tr.OpenViewStandard, active: st.Settings.OpenView == app.OpenViewStandard, onTap: func() {
					st.Settings.OpenView = app.OpenViewStandard
					st.PersistSettings()
				}},
				{key: "ov-opt-pure", label: tr.OpenViewPureCanvas, active: st.Settings.OpenView == app.OpenViewPureCanvas, onTap: func() {
					st.Settings.OpenView = app.OpenViewPureCanvas
					st.PersistSettings()
				}},
			}
			ovStack := settingsSegShouldStack(c, bodyInnerW, segStdW, ovOpts)
			ovW := segStdW
			if ovStack {
				ovW = 0
			}
			settingsControlRow(c, "set-open-view", tr.SetOpenViewTitle, ovStack, func() {
				settingsSegBar(c, ovW, ovOpts)
			})
			settingsDivider(c)
			settingsToggleRowSub(c, "set-auto-hide", tr.SetAutoHideChromeTitle, tr.SetAutoHideChromeSub, st.Settings.AutoHideChrome, func() {
				st.Settings.AutoHideChrome = !st.Settings.AutoHideChrome
				st.Settings.AutoHideChromeCustomized = true
				st.PersistSettings()
			})
			settingsDivider(c)
			settingsToggleRow(c, "set-filmstrip", tr.SetFilmstripTitle, st.Settings.ShowFilmstrip, func() {
				st.Settings.ShowFilmstrip = !st.Settings.ShowFilmstrip
				st.Settings.FilmstripCustomized = true
				st.PersistSettings()
			})
			settingsDivider(c)
			settingsToggleRow(c, "set-minimap", tr.SetMinimapTitle, st.Settings.ShowMinimap, func() {
				st.Settings.ShowMinimap = !st.Settings.ShowMinimap
				st.PersistSettings()
			})
		})
	})

	// Card 2: Zoom & Rendering (Initial Zoom, No Upscale, Lock Zoom, Pixelated Zoom, ICC Color Management)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecZoomRender)
		settingsGroup(c, "set-grp-zoom-render", incContrast, func() {
			dzOpts := []settingsSegOption{
				{key: "dz-opt-fit", label: tr.DefZoomFit, active: !st.Settings.DefaultActual && !st.Settings.DefaultFitWidth, onTap: func() {
					st.Settings.DefaultActual = false
					st.Settings.DefaultFitWidth = false
					st.PersistSettings()
				}},
				{key: "dz-opt-fitw", label: tr.DefZoomFitWidth, active: st.Settings.DefaultFitWidth && !st.Settings.DefaultActual, onTap: func() {
					st.Settings.DefaultActual = false
					st.Settings.DefaultFitWidth = true
					st.PersistSettings()
				}},
				{key: "dz-opt-1to1", label: tr.DefZoomActual, active: st.Settings.DefaultActual, onTap: func() {
					st.Settings.DefaultActual = true
					st.Settings.DefaultFitWidth = false
					st.PersistSettings()
				}},
			}
			dzStack := settingsSegShouldStack(c, bodyInnerW, segStdW, dzOpts)
			dzW := segStdW
			if dzStack {
				dzW = 0
			}
			settingsControlRow(c, "set-defzoom", tr.SetDefZoomTitle, dzStack, func() {
				settingsSegBar(c, dzW, dzOpts)
			})
			settingsDivider(c)
			settingsToggleRowSub(c, "set-fit-noupscale", tr.SetFitNoUpscaleTitle, tr.SetFitNoUpscaleSub, st.Settings.FitNoUpscale, func() {
				st.Settings.FitNoUpscale = !st.Settings.FitNoUpscale
				st.ApplySettings()
				st.PersistSettings()
			})
			settingsDivider(c)
			settingsToggleRowSub(c, "set-lock-zoom", tr.SetLockZoomTitle, tr.SetLockZoomSub, st.Settings.LockZoom, func() {
				st.Settings.LockZoom = !st.Settings.LockZoom
				st.PersistSettings()
			})
			settingsDivider(c)
			settingsToggleRow(c, "set-pixel", tr.SetPixelTitle, st.Settings.Pixelated, func() {
				st.Settings.Pixelated = !st.Settings.Pixelated
				st.ApplySettings()
				st.PersistSettings()
			})
			settingsDivider(c)
			settingsToggleRow(c, "set-color-mgmt", tr.SetColorMgmtTitle, st.Settings.ColorManagement, func() {
				st.Settings.ColorManagement = !st.Settings.ColorManagement
				st.Settings.ColorMgmtCustomized = true
				radiance.SetColorManagementEnabled(st.Settings.ColorManagement)
				st.PersistSettings()
				st.ReloadColorManagedImages()
			})
		})
	})

	// Card 3: Browsing & Slideshow (Scroll Wheel, Loop Navigation, Slideshow Interval)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecBrowseSlide)
		settingsGroup(c, "set-grp-browse-slide", incContrast, func() {
			wheelOpt := func(key, label string, mode app.WheelBehavior) settingsSegOption {
				return settingsSegOption{key: key, label: label, active: st.Settings.WheelMode == mode, onTap: func() {
					st.Settings.WheelMode = mode
					st.PersistSettings()
				}}
			}
			wheelOpts := []settingsSegOption{
				wheelOpt("wh-opt-zoom", tr.WheelOptZoom, app.WheelZoom),
				wheelOpt("wh-opt-nav", tr.WheelOptNav, app.WheelNavigate),
				wheelOpt("wh-opt-pan", tr.WheelOptPan, app.WheelPan),
			}
			wheelW := segStdW
			if settingsSegShouldStack(c, bodyInnerW, wheelW, wheelOpts) {
				wheelW = 0
			}
			settingsControlRowSub(c, "set-wheel", tr.SetWheelTitle, formatPlatformShortcutText(tr.SetWheelSub), wheelW == 0, func() {
				settingsSegBar(c, wheelW, wheelOpts)
			})
			settingsDivider(c)
			settingsToggleRow(c, "set-loop-nav", tr.SetLoopNavTitle, st.Settings.LoopNavigation, func() {
				st.Settings.LoopNavigation = !st.Settings.LoopNavigation
				st.Settings.LoopNavCustomized = true
				st.PersistSettings()
			})
			settingsDivider(c)
			ssVal := float64(st.Settings.SlideshowInterval)
			a.settingsSliderRow(c, "set-slideshow-sec", "set-slideshow-sec-slider", tr.SetSlideshowSecTitle, &ssVal, 2, 30, 4, func(v float64) string {
				return fmt.Sprintf("%ds", int(math.Round(clampF64(v, 2, 30))))
			}, func(v float64) {
				sec := int(math.Round(clampF64(v, 2, 30)))
				if sec != st.Settings.SlideshowInterval {
					st.Settings.SlideshowInterval = sec
					st.PersistSettings()
				}
			})
			settingsDivider(c)
			settingsToggleRow(c, "set-slideshow-shuffle", tr.SetSlideshowShuffleTitle, st.Settings.SlideshowShuffle, func() {
				st.Settings.SlideshowShuffle = !st.Settings.SlideshowShuffle
				st.PersistSettings()
			})
			settingsDivider(c)
			settingsToggleRow(c, "set-slideshow-pure", tr.SetSlideshowPureCanvasTitle, st.Settings.SlideshowPureCanvas, func() {
				st.Settings.SlideshowPureCanvas = !st.Settings.SlideshowPureCanvas
				st.PersistSettings()
			})
		})
	})

	// Card 4: GPS Map Provider (OpenStreetMap / Google Maps / AMap)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetMapProviderTitle)
		settingsGroup(c, "set-grp-map-provider", incContrast, func() {
			curProv := strings.ToLower(strings.TrimSpace(st.Settings.MapProvider))
			if curProv == "" {
				curProv = "osm"
			}
			mapOpts := []settingsSegOption{
				{key: "map-opt-osm", label: tr.MapProviderOSM, active: curProv == "osm", onTap: func() {
					st.Settings.MapProvider = "osm"
					st.PersistSettings()
				}},
				{key: "map-opt-google", label: tr.MapProviderGoogle, active: curProv == "google", onTap: func() {
					st.Settings.MapProvider = "google"
					st.PersistSettings()
				}},
				{key: "map-opt-amap", label: tr.MapProviderAMap, active: curProv == "amap", onTap: func() {
					st.Settings.MapProvider = "amap"
					st.PersistSettings()
				}},
			}
			mapSegW := segStdW
			if mapSegW > 0 {
				mapSegW = max(segStdW, 286)
			}
			mapStack := settingsSegShouldStack(c, bodyInnerW, mapSegW, mapOpts)
			if mapStack {
				mapSegW = 0
			}
			settingsControlRowSub(c, "set-map-provider", tr.SetMapProviderTitle, tr.SetMapProviderSub, mapStack, func() {
				settingsSegBar(c, mapSegW, mapOpts)
			})
		})
	})
}

func (a *AppUI) buildSettingsExportPane(c *myui.Context) {
	st := a.State
	tr := a.tr()
	incContrast := a.effectiveIncreaseContrast()

	// Export preferences
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecExportPref)
		settingsGroup(c, "set-grp-export", incContrast, func() {
			settingsControlRow(c, "set-expfmt", tr.SetExportFmtTitle, true, func() {
				myui.Column(c.Key("set-expfmt-grid")).FillWidth().Gap(6).Children(func() {
					const colsPerRow = 4
					options := exportFormatOptions(tr.ExportFmtAuto, "JPEG")
					for ri := 0; ri*colsPerRow < len(options); ri++ {
						rowOpts := options[ri*colsPerRow : min((ri+1)*colsPerRow, len(options))]
						myui.Row(c.Key(fmt.Sprintf("set-expfmt-row-%d", ri))).FillWidth().Gap(6).Children(func() {
							for _, opt := range rowOpts {
								opt := opt
								active := st.Settings.ExportFormat == opt.ext
								chip := myui.Box(c.Key("ef-"+opt.ext)).
									Grow(1).Basis(0).MinWidth(0).
									Height(30).Padding(0, 8).Center().
									Radius(RadiusControl).
									Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
									Cursor(myui.CursorPointer).
									Label(opt.label)
								hov := chip.Hovered()
								fg := ColorTextSecondary
								weight := 500
								if active {
									chip.Background(ColorControlFillBg).Border(1.5, ColorAccentCyan)
									fg = ColorTextPrimary
									weight = 600
								} else if hov {
									chip.Background(ColorChromeHoverBg).Border(1, myui.Transparent)
									fg = ColorTextPrimary
								} else {
									chip.Background(ColorSurfaceSubtle).Border(1, myui.Transparent)
								}
								chip.Children(func() {
									myui.Text(c, opt.label).FontSize(12).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
								})
								if chip.Clicked() {
									st.Settings.ExportFormat = opt.ext
									st.PersistSettings()
								}
							}
							for pad := len(rowOpts); pad < colsPerRow; pad++ {
								myui.Box(c).Grow(1).Basis(0).MinWidth(0).Height(30).Padding(0, 8).Border(1, myui.Transparent)
							}
						})
					}
				})
			})

			settingsDivider(c)

			qf := float64(st.Settings.JPEGQuality)
			a.settingsSliderRow(c, "set-jpegq", "set-jpegq-slider", tr.SetJpegQualTitle, &qf, 60, 100, 92, func(v float64) string {
				return fmt.Sprintf("%d%%", int(math.Round(clampF64(v, 60, 100))))
			}, func(v float64) {
				newQ := int(math.Round(clampF64(v, 60, 100)))
				if newQ != st.Settings.JPEGQuality {
					st.Settings.JPEGQuality = newQ
					st.PersistSettings()
				}
			})
			if st.Settings.ExportFormat == ".webp" {
				myui.Box(c).FillWidth().Padding(0, settingsRowPadX, 10, settingsRowPadX).Children(func() {
					myui.Text(c, tr.SetWebPLosslessNote).FontSize(11).LineHeight(1.35).TextColor(ColorTextMuted)
				})
			}
		})
	})

	// Card 2: Metadata
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecMetadata)
		settingsGroup(c, "set-grp-export-meta", incContrast, func() {
			settingsToggleRowSub(c, "set-auto-drafts", tr.DraftEnable, tr.DraftHelp, st.Settings.AutoDrafts, func() {
				st.Settings.AutoDrafts = !st.Settings.AutoDrafts
				st.PersistSettings()
			})
			settingsToggleRow(c, "set-preserve-meta", tr.SetPreserveMetaTitle, st.Settings.PreserveMetadata, func() {
				st.Settings.PreserveMetadata = !st.Settings.PreserveMetadata
				st.Settings.PreserveMetaCustomized = true
				st.PersistSettings()
			})
		})
	})
}

func (a *AppUI) buildSettingsAboutPane(c *myui.Context) {
	st := a.State
	tr := a.tr()
	incContrast := a.effectiveIncreaseContrast()

	cfgPath := st.SettingsPath
	if cfgPath == "" {
		cfgPath = app.DefaultSettingsPath()
	}
	runtimeInfo := fmt.Sprintf("%s / %s · %s", runtime.GOOS, runtime.GOARCH, runtime.Version())

	var updHost app.UpdateHost
	if uh, ok := st.Host.(app.UpdateHost); ok && uh != nil {
		updHost = uh
	}

	a.updateMu.Lock()
	checking := a.updateChecking
	checked := a.updateChecked
	manualCheck := a.updateManualCheck
	upInfo := a.updateInfo
	upErr := a.updateErr
	downloading := a.updateDownloading
	downBytes := a.updateDownBytes
	totalBytes := a.updateTotalBytes
	downloadedPath := a.updateDownloadedPath
	downErr := a.updateDownloadErr
	replaceErr := a.updateReplaceErr
	a.updateMu.Unlock()

	skippedVer := strings.TrimSpace(st.Settings.SkippedUpdateVersion)
	isSkipped := upInfo.HasUpdate && skippedVer != "" && platform.CompareSemver(upInfo.LatestVersion, skippedVer) == 0

	// Card 1: Brand Identity + "去 GitHub 给个 Star" button (exclusively in Settings -> About)
	settingsGroup(c, "about-hero-card", incContrast, func() {
		myui.Row(c.Key("about-brand-row")).FillWidth().Padding(16, settingsRowPadX).Gap(14).AlignItems(myui.Center).Children(func() {
			if ico := getBrandIconBitmap(); ico != nil {
				myui.Image(c, ico).Size(52, 52).Radius(12).Shrink(0)
			} else if IconBrandMark != nil {
				myui.Image(c, IconBrandMark).Size(52, 52).Radius(12).Shrink(0)
			}
			myui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				myui.Row(c).FillWidth().Gap(8).AlignItems(myui.Center).Children(func() {
					myui.Text(c, "aicsiy").FontSize(17).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
					myui.Box(c).Padding(2, 8).Radius(RadiusControl).
						Background(ColorControlFillBg).
						Border(1, ColorControlBorder).
						Shrink(0).Children(func() {
						myui.Text(c, app.VersionTag).FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextSecondary).NoWrap().Shrink(0)
					})
				})
				myui.Text(c, tr.AboutDesc).FontSize(12.5).LineHeight(1.35).TextColor(ColorTextSecondary)
			})

			starBtn := myui.Row(c.Key("about-star-github-btn")).
				Height(32).Padding(0, 12).Gap(6).AlignItems(myui.Center).Shrink(0).
				Radius(RadiusControl).
				Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
				Cursor(myui.CursorPointer).
				Tooltip(tr.AboutStarGitHubTip).
				Label(tr.AboutStarGitHubBtn)
			starHov := starBtn.Hovered()
			if starBtn.Pressed() {
				starBtn.Background(ColorActiveNeutralBg).Border(1, ColorControlHoverBorder)
			} else if starHov {
				starBtn.Background(ColorControlHoverBg).Border(1, ColorControlHoverBorder)
			} else {
				starBtn.Background(ColorControlFillBg).Border(1, ColorControlBorder)
			}
			if incContrast {
				starBtn.Border(1, ColorHighContrastBorder)
			}
			starCol := myui.Hex("#F59E0B")
			if !IsDarkTheme {
				starCol = myui.Hex("#D97706")
			}
			starBtn.Children(func() {
				myui.Icon(c, IconStar).Size(14, 14).TextColor(starCol).Shrink(0)
				myui.Text(c, tr.AboutStarGitHubBtn).FontSize(12).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
			})
			if starBtn.Clicked() {
				if err := platform.OpenExternalURL(platform.RepoURL); err != nil {
					c.WriteClipboard(platform.RepoURL)
					a.notify(c, fmt.Sprintf(tr.ToastCopiedFmt, platform.RepoURL))
				}
			}
		})
	})

	// Card 2: Software Updates (HTTPS GitHub Releases with SHA-256 verification)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.AboutSecUpdate)
		settingsGroup(c, "about-update-card", incContrast, func() {
			// Row 1: Update Status + Last Checked + Check Button
			myui.Row(c.Key("about-update-row")).
				FillWidth().MinHeight(54).Padding(10, settingsRowPadX).Gap(12).AlignItems(myui.Center).
				Children(func() {
					statusTxt := tr.AboutUpdateIdle
					statusCol := ColorTextSecondary
					if checking {
						statusTxt = tr.AboutCheckingUpdate
						statusCol = ColorAccentBright
					} else if upErr != "" {
						statusTxt = fmt.Sprintf(tr.AboutUpdateErrFmt, upErr)
						statusCol = ColorDangerText
					} else if checked {
						if upInfo.HasUpdate {
							statusTxt = fmt.Sprintf(tr.AboutUpdateAvailFmt, upInfo.LatestTag)
							statusCol = ColorAccentBright
						} else {
							statusTxt = fmt.Sprintf(tr.AboutUpToDateFmt, app.VersionTag)
							statusCol = ColorSuccessDot
						}
					}

					var metaParts []string
					if st.Settings.LastUpdateCheckUnix > 0 {
						lastCheckTime := time.Unix(st.Settings.LastUpdateCheckUnix, 0)
						metaParts = append(metaParts, fmt.Sprintf(tr.AboutLastCheckedFmt, lastCheckTime.Local().Format("2006-01-02 15:04")))
					}
					if isSkipped {
						metaParts = append(metaParts, fmt.Sprintf(tr.AboutSkippedVerFmt, upInfo.LatestTag))
					}

					myui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						myui.Row(c).FillWidth().Gap(6).AlignItems(myui.Center).Children(func() {
							myui.Text(c, statusTxt).FontSize(12.5).FontWeight(500).LineHeight(1.35).TextColor(statusCol).Shrink(1).MinWidth(0)
							if checked && !checking && upInfo.HasUpdate && upInfo.Prerelease {
								myui.Box(c).Padding(1, 6).Radius(RadiusSubControl).Background(ColorWarningSoft).Border(1, ColorWarningBorder).Shrink(0).Children(func() {
									myui.Text(c, tr.AboutPrereleaseBadge).FontSize(10).FontWeight(600).TextColor(ColorWarningText).NoWrap()
								})
							}
						})
						if len(metaParts) > 0 {
							myui.Text(c, strings.Join(metaParts, " · ")).FontSize(11).TextColor(ColorTextMuted).SingleLine()
						}
					})

					checkBtn := settingsInlineBtn(c, "about-check-update-btn", IconReset, tr.AboutCheckUpdateBtn, 28)
					if checking || downloading {
						checkBtn.Opacity(0.55)
					}
					if !checking && !downloading && checkBtn.Clicked() {
						a.startUpdateCheck(true)
					}
				})

			// Expanded Release Details, Progress Bar & User-Consented Portable Replacement
			if checked && !checking && upInfo.HasUpdate && (manualCheck || !isSkipped || downloading || downloadedPath != "") {
				myui.Box(c.Key("about-update-details-wrap")).FillWidth().Padding(0, settingsRowPadX, 12, settingsRowPadX).Children(func() {
					panel := myui.Column(c.Key("about-update-details")).
						FillWidth().Padding(11, 13).Gap(9).
						Radius(RadiusControl).
						Background(ColorSurfaceSubtle).
						Border(1, ColorHairline)
					panel.Children(func() {
						// Release header: version / title / date / asset size
						myui.Row(c).FillWidth().Gap(8).AlignItems(myui.Center).Children(func() {
							title := upInfo.LatestTag
							if upInfo.ReleaseName != "" && !strings.EqualFold(upInfo.ReleaseName, upInfo.LatestTag) {
								title = upInfo.ReleaseName
							}
							myui.Text(c, title).FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).SingleLine().Grow(1).MinWidth(0)
							var rightMeta []string
							if upInfo.PublishedAt != "" {
								rightMeta = append(rightMeta, upInfo.PublishedAt)
							}
							if upInfo.AssetName != "" {
								if upInfo.AssetSize > 0 {
									rightMeta = append(rightMeta, fmt.Sprintf("%s · %s", upInfo.AssetName, formatUpdateBytes(upInfo.AssetSize)))
								} else {
									rightMeta = append(rightMeta, upInfo.AssetName)
								}
							}
							if len(rightMeta) > 0 {
								myui.Text(c, strings.Join(rightMeta, " · ")).FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextMuted).NoWrap().Shrink(0)
							}
						})

						// Release notes snippet
						if preview := formatReleaseNotesPreview(upInfo.ReleaseNotes, st.Lang); preview != "" {
							myui.Text(c, preview).FontSize(11.5).LineHeight(1.45).TextColor(ColorTextSecondary)
						}

						switch {
						case downloading:
							pct := float32(0)
							progressTxt := formatUpdateBytes(downBytes)
							if totalBytes > 0 {
								pct = clamp01F32(float32(float64(downBytes) / float64(totalBytes)))
								progressTxt = fmt.Sprintf("%d%% (%s / %s)", int(math.Round(float64(pct*100))), formatUpdateBytes(downBytes), formatUpdateBytes(totalBytes))
							}
							myui.Column(c.Key("about-dl-progress")).FillWidth().Gap(6).Children(func() {
								myui.Row(c).FillWidth().Gap(8).AlignItems(myui.Center).Children(func() {
									myui.Text(c, fmt.Sprintf(tr.AboutDownloadingFmt, upInfo.AssetName, progressTxt)).
										FontSize(11.5).TextColor(ColorTextPrimary).Grow(1).MinWidth(0).SingleLine()
									cancelBtn := settingsInlineBtn(c, "about-dl-cancel-btn", nil, tr.CancelBtn, 26)
									if cancelBtn.Clicked() {
										a.cancelUpdateDownload()
									}
								})
								bar := myui.Box(c.Key("about-dl-bar")).FillWidth().Height(4).Radius(2).Background(ColorSliderTrack)
								bar.Draw(func(p *myui.Painter, r myui.Rect) {
									if pct > 0.005 {
										p.Fill(myui.Rect{X: r.X, Y: r.Y, W: r.W * pct, H: r.H}, ColorAccentCyan, 2)
									}
								})
							})

						case downloadedPath != "":
							canReplace := upInfo.AssetIsPortable && (upInfo.ChecksumURL != "" || upInfo.AssetSHA256 != "") && platform.CanReplaceSelfExecutable()
							myui.Column(c.Key("about-dl-ready")).FillWidth().Gap(7).Children(func() {
								if canReplace {
									myui.Text(c, tr.AboutReplaceConsentTitle).FontSize(12).FontWeight(600).TextColor(ColorTextPrimary)
									myui.Text(c, tr.AboutReplaceConsentDesc).FontSize(11).LineHeight(1.4).TextColor(ColorTextMuted)
								} else {
									myui.Text(c, tr.AboutDownloadedReady).FontSize(12).FontWeight(600).TextColor(ColorSuccessDot)
								}
								if replaceErr != "" {
									myui.Text(c, fmt.Sprintf(tr.AboutReplaceErrFmt, replaceErr)).FontSize(11).TextColor(ColorDangerText)
								}
								myui.Row(c).FillWidth().Gap(8).AlignItems(myui.Center).Children(func() {
									if canReplace {
										confirmBtn := myui.Row(c.Key("about-replace-confirm-btn")).
											Height(28).Padding(0, 12).Gap(5).Center().Radius(RadiusControl).
											Cursor(myui.CursorPointer).Shrink(0).
											Label(tr.AboutReplaceConfirmBtn)
										if confirmBtn.Pressed() {
											confirmBtn.Background(ColorAccentBtnPressed)
										} else if confirmBtn.Hovered() {
											confirmBtn.Background(ColorAccentBtnHover)
										} else {
											confirmBtn.Background(ColorAccentBtnBg)
										}
										confirmBtn.Children(func() {
											myui.Text(c, tr.AboutReplaceConfirmBtn).FontSize(12).FontWeight(600).TextColor(ColorAccentText).NoWrap().Shrink(0)
										})
										if confirmBtn.Clicked() {
											a.applyConsentedPortableUpdate(c, updHost, downloadedPath)
										}
									} else {
										openFileBtn := myui.Row(c.Key("about-open-dl-file-btn")).
											Height(28).Padding(0, 12).Gap(5).Center().Radius(RadiusControl).
											Cursor(myui.CursorPointer).Shrink(0).
											Label(tr.AboutOpenFileBtn)
										if openFileBtn.Pressed() {
											openFileBtn.Background(ColorAccentBtnPressed)
										} else if openFileBtn.Hovered() {
											openFileBtn.Background(ColorAccentBtnHover)
										} else {
											openFileBtn.Background(ColorAccentBtnBg)
										}
										openFileBtn.Children(func() {
											myui.Text(c, tr.AboutOpenFileBtn).FontSize(12).FontWeight(600).TextColor(ColorAccentText).NoWrap().Shrink(0)
										})
										if openFileBtn.Clicked() {
											a.launchDownloadedUpdate(c, updHost, downloadedPath, upInfo)
										}
									}
									if st.Host != nil {
										revealBtn := settingsInlineBtn(c, "about-reveal-dl-btn", IconFolder, tr.AboutRevealShort, 28)
										if revealBtn.Clicked() {
											st.Host.ShowInFolder(downloadedPath)
										}
									}
									laterBtn := settingsInlineBtn(c, "about-replace-later-btn", nil, tr.AboutReplaceLaterBtn, 28)
									if laterBtn.Clicked() {
										a.updateMu.Lock()
										a.updateDownloadedPath = ""
										a.updateReplaceErr = ""
										a.updateMu.Unlock()
									}
								})
							})

						default:
							if downErr != "" {
								myui.Text(c, fmt.Sprintf(tr.AboutDownloadErrFmt, downErr)).FontSize(11).TextColor(ColorDangerText)
							}
							myui.Row(c).FillWidth().Gap(8).AlignItems(myui.Center).Children(func() {
								if upInfo.AssetURL != "" {
									dlLabel := tr.AboutDownloadUpdateBtn
									if downErr != "" {
										dlLabel = tr.AboutRetryDownloadBtn
									}
									dlBtn := myui.Row(c.Key("about-download-update-btn")).
										Height(28).Padding(0, 12).Gap(5).Center().Radius(RadiusControl).
										Cursor(myui.CursorPointer).Shrink(0).
										Label(dlLabel)
									if dlBtn.Pressed() {
										dlBtn.Background(ColorAccentBtnPressed)
									} else if dlBtn.Hovered() {
										dlBtn.Background(ColorAccentBtnHover)
									} else {
										dlBtn.Background(ColorAccentBtnBg)
									}
									dlBtn.Children(func() {
										myui.Icon(c, IconDownload).Size(13, 13).TextColor(ColorAccentText).Shrink(0)
										myui.Text(c, dlLabel).FontSize(12).FontWeight(600).TextColor(ColorAccentText).NoWrap().Shrink(0)
									})
									if dlBtn.Clicked() {
										a.startUpdateDownload(upInfo)
									}
								}
								if upInfo.ReleaseURL != "" {
									openBtn := settingsInlineBtn(c, "about-open-release-btn", IconExternalLink, tr.AboutBrowserReleaseBtn, 28)
									if openBtn.Clicked() {
										if err := platform.OpenExternalURL(upInfo.ReleaseURL); err != nil {
											c.WriteClipboard(upInfo.ReleaseURL)
											a.notify(c, fmt.Sprintf(tr.ToastCopiedFmt, upInfo.ReleaseURL))
										}
									}
								}
								if !isSkipped {
									skipBtn := settingsInlineBtn(c, "about-skip-version-btn", nil, tr.AboutSkipVersionBtn, 28)
									if skipBtn.Clicked() {
										st.Settings.SkippedUpdateVersion = upInfo.LatestVersion
										st.PersistSettings()
									}
								}
							})
						}
					})
				})
			}

			settingsDivider(c)

			// Row 2: Opt-in automatic background update checks (default OFF)
			settingsToggleRowSub(c, "set-auto-update", tr.AboutAutoUpdateTitle, tr.AboutAutoUpdateDesc, st.Settings.AutoCheckUpdates, func() {
				st.Settings.AutoCheckUpdates = !st.Settings.AutoCheckUpdates
				st.PersistSettings()
			})

			settingsDivider(c)

			// Row 3: Pre-release (Beta) channel toggle (default OFF)
			settingsToggleRowSub(c, "set-update-prerelease", tr.AboutPrereleaseTitle, tr.AboutPrereleaseDesc, st.Settings.IncludePrereleases, func() {
				st.Settings.IncludePrereleases = !st.Settings.IncludePrereleases
				st.PersistSettings()
			})
		})
	})

	// Card 2: Complete Unabbreviated Supported File Formats Registry (all 37 viewing + all 11 export)
	groups := app.SupportedFormatGroups()
	totalExts := 0
	for _, g := range groups {
		totalExts += len(g.Exts)
	}
	exportExts := app.SupportedExportExts()

	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, fmt.Sprintf(tr.AboutFormatsTitleFmt, totalExts))
		settingsGroup(c, "about-formats-card", incContrast, func() {
			for gi, g := range groups {
				if gi > 0 {
					settingsDivider(c)
				}
				var groupTitle string
				switch g.ID {
				case "common":
					groupTitle = tr.AboutFmtCommon
				case "nextgen":
					groupTitle = tr.AboutFmtNextGen
				case "pro":
					groupTitle = tr.AboutFmtPro
				case "raw":
					groupTitle = tr.AboutFmtRAW
				default:
					groupTitle = g.ID
				}
				myui.Column(c.Key("about-fmt-grp-"+g.ID)).
					FillWidth().Padding(10, settingsRowPadX).Gap(7).
					Children(func() {
						myui.Row(c).FillWidth().Gap(6).AlignItems(myui.Center).Children(func() {
							myui.Text(c, groupTitle).FontSize(12).FontWeight(500).TextColor(ColorTextSecondary).NoWrap()
							myui.Text(c, fmt.Sprintf("(%d)", len(g.Exts))).FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextMuted).NoWrap()
						})
						myui.Row(c.Key("about-fmt-wrap-" + g.ID)).FillWidth().Wrap().Gap(5).Children(func() {
							for _, ext := range g.Exts {
								settingsFormatBadge(c, "about-fmt-"+g.ID+"-"+ext, ext)
							}
						})
					})
			}

			settingsDivider(c)

			myui.Column(c.Key("about-fmt-grp-export")).
				FillWidth().Padding(10, settingsRowPadX).Gap(7).
				Children(func() {
					myui.Text(c, fmt.Sprintf(tr.AboutFmtExportFmt, len(exportExts))).
						FontSize(12).FontWeight(500).TextColor(ColorTextSecondary).NoWrap()
					myui.Row(c.Key("about-fmt-wrap-export")).FillWidth().Wrap().Gap(5).Children(func() {
						for _, ext := range exportExts {
							settingsFormatBadge(c, "about-expfmt-"+ext, ext)
						}
					})
				})
		})
	})

	// Card 3: Runtime & Diagnostics (with inline row actions — no detached button strip)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.AboutSecRuntime)
		settingsGroup(c, "about-specs-card", incContrast, func() {
			const specLabelW = float32(80)

			// Row 1: Render Engine
			myui.Row(c.Key("about-spec-engine")).
				FillWidth().MinHeight(40).Padding(7, settingsRowPadX).Gap(10).
				AlignItems(myui.Center).
				Children(func() {
					myui.Text(c, tr.AboutEngineLabel).Width(specLabelW).Shrink(0).FontSize(12.5).TextColor(ColorTextMuted).NoWrap()
					myui.Text(c, tr.AboutEngineVal).Grow(1).MinWidth(0).FontSize(12.5).LineHeight(1.35).TextColor(ColorTextPrimary)
				})

			settingsDivider(c)

			// Row 2: Runtime + Inline Copy Info button
			myui.Row(c.Key("about-spec-runtime")).
				FillWidth().MinHeight(40).Padding(7, settingsRowPadX).Gap(10).
				AlignItems(myui.Center).
				Children(func() {
					myui.Text(c, tr.AboutArchLabel).Width(specLabelW).Shrink(0).FontSize(12.5).TextColor(ColorTextMuted).NoWrap()
					myui.Text(c, runtimeInfo).Grow(1).MinWidth(0).FontSize(12).Font(FontMono).TextColor(ColorTextPrimary).SingleLine().TruncateMiddle().Tooltip(runtimeInfo)
					copyBtn := settingsInlineBtn(c, "about-copy-ver-btn", IconCopy, tr.AboutCopyInfoShort, 26)
					if copyBtn.Clicked() {
						info := fmt.Sprintf("aicsiy %s\n%s: %s\n%s: %s",
							app.VersionTag,
							tr.AboutArchLabel, runtimeInfo,
							tr.AboutEngineLabel, tr.AboutEngineVal)
						c.WriteClipboard(info)
						a.notify(c, fmt.Sprintf(tr.ToastCopiedFmt, "aicsiy "+app.VersionTag))
					}
				})

			// Row 3: Config Path + Inline Reveal button
			if cfgPath != "" {
				settingsDivider(c)
				myui.Row(c.Key("about-spec-config")).
					FillWidth().MinHeight(40).Padding(7, settingsRowPadX).Gap(10).
					AlignItems(myui.Center).
					Children(func() {
						myui.Text(c, tr.AboutConfigLabel).Width(specLabelW).Shrink(0).FontSize(12.5).TextColor(ColorTextMuted).NoWrap()
						myui.Text(c, cfgPath).Grow(1).MinWidth(0).FontSize(11.5).Font(FontMono).TextColor(ColorTextSecondary).SingleLine().TruncateMiddle().Tooltip(cfgPath)
						if st.Host != nil {
							cfgBtn := settingsInlineBtn(c, "about-open-cfg-btn", IconFolder, tr.AboutRevealShort, 26)
							if cfgBtn.Clicked() {
								st.Host.ShowInFolder(cfgPath)
							}
						}
					})
			}

			// Row 4: Crash Logs + Inline Open Folder button
			if st.Host != nil {
				settingsDivider(c)
				logDir := platform.CrashLogDir()
				myui.Row(c.Key("about-spec-logs")).
					FillWidth().MinHeight(40).Padding(7, settingsRowPadX).Gap(10).
					AlignItems(myui.Center).
					Children(func() {
						myui.Text(c, tr.AboutLogsLabel).Width(specLabelW).Shrink(0).FontSize(12.5).TextColor(ColorTextMuted).NoWrap()
						myui.Text(c, logDir).Grow(1).MinWidth(0).FontSize(11.5).Font(FontMono).TextColor(ColorTextSecondary).SingleLine().TruncateMiddle().Tooltip(logDir)
						logBtn := settingsInlineBtn(c, "about-open-logs-btn", IconFolder, tr.AboutOpenDirShort, 26)
						if logBtn.Clicked() {
							_ = os.MkdirAll(logDir, 0o755)
							st.Host.ShowInFolder(logDir)
						}
					})
			}
		})
	})
}

func (a *AppUI) startManualUpdateCheck() {
	a.startUpdateCheck(true)
}

func (a *AppUI) startUpdateCheck(manual bool) {
	a.updateMu.Lock()
	if a.updateChecking {
		a.updateMu.Unlock()
		return
	}
	a.updateChecking = true
	if manual {
		a.updateManualCheck = true
		a.updateErr = ""
		a.updateDownloadErr = ""
		a.updateReplaceErr = ""
	}
	a.updateMu.Unlock()

	includePre := a.State != nil && a.State.Settings.IncludePrereleases
	go func() {
		info, err := platform.CheckForUpdates(context.Background(), app.Version, includePre)
		a.finishUpdateCheck(manual, info, err, time.Now().Unix())
	}()
}

func (a *AppUI) finishUpdateCheck(manual bool, info platform.UpdateInfo, err error, nowUnix int64) {
	a.updateMu.Lock()
	a.updateChecking = false
	if err != nil {
		// Background auto-checks fail silently so transient offline/timeout errors never
		// linger as red errors inside Settings -> About or overwrite a prior good state.
		if manual {
			a.updateChecked = true
			a.updateManualCheck = true
			a.updateErr = err.Error()
		}
	} else {
		a.updateChecked = true
		a.updateManualCheck = manual
		a.updateErr = ""
		a.updateInfo = info
		if !info.HasUpdate {
			a.updateDownloadedPath = ""
			go platform.CleanupUpdateDownloads(app.Version, 7*24*time.Hour)
		}
	}
	a.updateMu.Unlock()

	if err == nil && a.State != nil && a.State.Host != nil {
		a.State.Host.Update(func() {
			a.State.Settings.LastUpdateCheckUnix = nowUnix
			a.State.PersistSettings()
		})
	} else if a.State != nil && a.State.Host != nil {
		a.State.Host.Update(func() {})
	}
}

// MaybeScheduleOptInAutoUpdateCheck performs a single delayed background update check ONLY when
// the user has explicitly enabled AutoCheckUpdates (default OFF) and >= 24h have passed since last check.
func (a *AppUI) MaybeScheduleOptInAutoUpdateCheck() {
	if a.State == nil || !a.State.Settings.AutoCheckUpdates {
		return
	}
	a.updateMu.Lock()
	if a.updateAutoScheduled {
		a.updateMu.Unlock()
		return
	}
	a.updateAutoScheduled = true
	a.updateMu.Unlock()

	lastUnix := a.State.Settings.LastUpdateCheckUnix
	if lastUnix > 0 && time.Since(time.Unix(lastUnix, 0)) < 24*time.Hour {
		return
	}
	go func() {
		time.Sleep(10 * time.Second)
		if a.State == nil || !a.State.Settings.AutoCheckUpdates {
			return
		}
		a.startUpdateCheck(false)
	}()
}

func (a *AppUI) hasUnseenUpdateAvailable() bool {
	if a.State == nil {
		return false
	}
	a.updateMu.Lock()
	checked := a.updateChecked
	info := a.updateInfo
	a.updateMu.Unlock()
	if !checked || !info.HasUpdate {
		return false
	}
	skipped := strings.TrimSpace(a.State.Settings.SkippedUpdateVersion)
	if skipped != "" && platform.CompareSemver(info.LatestVersion, skipped) == 0 {
		return false
	}
	return true
}

func (a *AppUI) startUpdateDownload(info platform.UpdateInfo) {
	a.updateMu.Lock()
	if a.updateDownloading {
		a.updateMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.updateDownloading = true
	a.updateDownBytes = 0
	a.updateTotalBytes = info.AssetSize
	a.updateCancel = cancel
	a.updateDownloadedPath = ""
	a.updateDownloadErr = ""
	a.updateReplaceErr = ""
	a.updateMu.Unlock()

	go func() {
		defer cancel()
		dstPath, err := platform.DownloadReleaseAsset(ctx, info, app.Version, func(downloaded, total int64) {
			a.updateMu.Lock()
			a.updateDownBytes = downloaded
			if total > 0 {
				a.updateTotalBytes = total
			}
			a.updateMu.Unlock()
			if a.State != nil && a.State.Host != nil {
				a.State.Host.Update(func() {})
			}
		})

		a.updateMu.Lock()
		a.updateDownloading = false
		a.updateCancel = nil
		if err != nil {
			if ctx.Err() == nil {
				a.updateDownloadErr = err.Error()
			}
		} else {
			a.updateDownloadedPath = dstPath
			a.updateDownloadErr = ""
		}
		a.updateMu.Unlock()

		if a.State != nil && a.State.Host != nil {
			a.State.Host.Update(func() {})
		}
	}()
}

func (a *AppUI) cancelUpdateDownload() {
	a.updateMu.Lock()
	cancel := a.updateCancel
	a.updateMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *AppUI) applyConsentedPortableUpdate(c *myui.Context, updHost app.UpdateHost, downloadedPath string) {
	if a.saveInFlight.Load() {
		if c != nil {
			a.notify(c, a.tr().SaveInProgressToast)
		}
		return
	}
	performReplace := func() {
		if err := platform.ReplaceSelfExecutable(downloadedPath); err != nil {
			a.updateMu.Lock()
			a.updateReplaceErr = err.Error()
			a.updateMu.Unlock()
			a.pushToastError(fmt.Sprintf(a.tr().AboutReplaceErrFmt, err.Error()))
			return
		}
		a.updateMu.Lock()
		a.updateReplaceErr = ""
		a.updateDownloadedPath = ""
		a.updateMu.Unlock()
		if updHost != nil {
			updHost.RelaunchApp()
		} else if c != nil {
			a.notify(c, a.tr().AboutDownloadedReady)
		}
	}
	if a.hasUnsavedEdits() {
		a.setSettingsOpen(false)
		a.guardUnsavedBeforeSwitch(performReplace)
		return
	}
	performReplace()
}

var openLocalUpdateFile = platform.OpenLocalFile

func archiveCLISubText(tr *i18n.Strings, goos string) string {
	if goos == "windows" {
		return tr.SetArchiveCLISub
	}
	return tr.SetArchiveCLISubUnix
}

func archiveCLIPlaceholderText(tr *i18n.Strings, goos string) string {
	switch goos {
	case "darwin":
		return tr.SetArchiveCLIPlaceholderDarwin
	case "linux":
		return tr.SetArchiveCLIPlaceholderLinux
	default:
		return tr.SetArchiveCLIPlaceholder
	}
}

func (a *AppUI) buildArchiveCLIRow(c *myui.Context) {
	st := a.State
	tr := a.tr()

	if !a.archiveCLIDraftInit {
		a.archiveCLIDraft = st.Settings.ArchiveCLIPath
		a.archiveCLIDraftInit = true
	}

	applyCLIPath := func(raw string) {
		clean := strings.Trim(strings.TrimSpace(raw), "\"'")
		a.archiveCLIDraft = clean
		if clean == "" {
			a.archiveCLIErr = ""
			if st.Settings.ArchiveCLIPath != "" {
				st.Settings.ArchiveCLIPath = ""
				st.ApplySettings()
				st.PersistSettings()
				a.archiveEngineChecked = time.Time{}
			}
			return
		}
		info, err := os.Stat(clean)
		if err != nil || info.IsDir() {
			a.archiveCLIErr = tr.SetArchiveCLIInvalidErr
			return
		}
		a.archiveCLIErr = ""
		if st.Settings.ArchiveCLIPath != clean {
			st.Settings.ArchiveCLIPath = clean
			st.ApplySettings()
			st.PersistSettings()
		}
		a.archiveEngineChecked = time.Time{}
	}

	myui.Column(c.Key("set-arc-cli")).
		FillWidth().Padding(12, settingsRowPadX).Gap(9).
		Children(func() {
			myui.Column(c).FillWidth().Gap(3).Children(func() {
				myui.Text(c, tr.SetArchiveCLITitle).FontSize(13.5).FontWeight(500).TextColor(ColorTextPrimary)
				myui.Text(c, archiveCLISubText(tr, runtime.GOOS)).FontSize(12).LineHeight(1.35).TextColor(ColorTextMuted)
			})

			myui.Row(c.Key("arc-cli-controls")).FillWidth().Gap(8).AlignItems(myui.Center).Wrap().Children(func() {
				inpBorder := ColorMatteBorder
				if a.archiveCLIErr != "" {
					inpBorder = ColorDangerBorder
				}
				inpWrap := myui.Row(c.Key("arc-cli-inp-wrap")).
					Grow(1).MinWidth(160).Height(32).Padding(0, 10).AlignItems(myui.Center).
					Radius(RadiusInput).Background(ColorMatteTrackBg).Border(1, inpBorder)
				inpWrap.Children(func() {
					prev := a.archiveCLIDraft
					inp := myui.TextInputBase(c.Key("arc-cli-input"), &a.archiveCLIDraft).
						Grow(1).MinWidth(0).Height(30).FontSize(12.5).Padding(0).
						Background(myui.Transparent).Border(0, myui.Transparent).
						FocusRingColor(myui.Transparent).TextColor(ColorTextPrimary).
						Placeholder(archiveCLIPlaceholderText(tr, runtime.GOOS)).Label(tr.SetArchiveCLITitle)
					if a.archiveCLIErr == "" && inp.Focused() {
						inpWrap.Border(1, ColorAccentBorder)
					}
					if a.archiveCLIDraft != prev {
						a.archiveCLIErr = ""
						if strings.TrimSpace(a.archiveCLIDraft) == "" && st.Settings.ArchiveCLIPath != "" {
							st.Settings.ArchiveCLIPath = ""
							st.ApplySettings()
							st.PersistSettings()
							a.archiveEngineChecked = time.Time{}
						}
					}
					if inp.Submitted() {
						applyCLIPath(a.archiveCLIDraft)
					}
				})

				if st.Host != nil {
					if settingsInlineBtn(c, "arc-cli-browse-btn", IconFolder, tr.SetArchiveCLIBrowse, 32).Clicked() {
						st.Host.OpenFileDialog(func(paths []string) {
							if len(paths) > 0 && strings.TrimSpace(paths[0]) != "" {
								applyCLIPath(paths[0])
							}
						})
					}
				}
				if strings.TrimSpace(a.archiveCLIDraft) != "" || st.Settings.ArchiveCLIPath != "" {
					if settingsInlineBtn(c, "arc-cli-clear-btn", nil, tr.SetArchiveCLIClear, 32).Clicked() {
						applyCLIPath("")
					}
				}
			})

			if a.archiveCLIErr != "" {
				myui.Text(c, a.archiveCLIErr).FontSize(11.5).TextColor(ColorDangerText)
			}
		})
}

func (a *AppUI) buildArchiveEncodingRow(c *myui.Context, segStdW float32) {
	st := a.State
	tr := a.tr()

	cur := strings.ToLower(strings.TrimSpace(st.Settings.ArchiveEncoding))
	if cur == "auto" {
		cur = ""
	}
	rawOpts := []struct {
		key, val, label string
	}{
		{"arc-enc-auto", "", tr.ArchiveEncAuto},
		{"arc-enc-utf-8", "utf-8", tr.ArchiveEncUTF8},
		{"arc-enc-gb18030", "gb18030", tr.ArchiveEncGB18030},
		{"arc-enc-shift-jis", "shift-jis", tr.ArchiveEncShiftJIS},
		{"arc-enc-big5", "big5", tr.ArchiveEncBig5},
		{"arc-enc-euc-kr", "euc-kr", tr.ArchiveEncEUCKR},
		{"arc-enc-cp437", "cp437", tr.ArchiveEncCP437},
	}
	opts := make([]settingsDropdownOption, len(rawOpts))
	for i, opt := range rawOpts {
		val := opt.val
		opts[i] = settingsDropdownOption{
			key:    opt.key,
			label:  opt.label,
			active: cur == val,
			onTap:  func() { st.SetArchiveEncoding(val) },
		}
	}
	dropW := float32(156)
	if segStdW > 0 {
		dropW = max(min(segStdW, 248), 192)
	}
	settingsControlRowSub(c, "set-arc-encoding", tr.SetArchiveEncodingTitle, tr.SetArchiveEncodingSub, segStdW == 0, func() {
		a.settingsDropdown(c, "set-arc-enc-btn", tr.SetArchiveEncodingTitle, dropW, 248, segStdW > 0, &a.settingsArcEncDropOpen, func() {
			a.settingsLangDropOpen = false
		}, opts)
	})
}

func (a *AppUI) launchDownloadedUpdate(c *myui.Context, updHost app.UpdateHost, downloadedPath string, info platform.UpdateInfo) {
	if !platform.IsInstallerPackage(downloadedPath) {
		if err := openLocalUpdateFile(downloadedPath); err != nil {
			if c != nil {
				a.toastError(c, a.tr().AboutOpenFileBtn+": "+err.Error())
			} else {
				a.pushToastError(a.tr().AboutOpenFileBtn + ": " + err.Error())
			}
		}
		return
	}
	if a.saveInFlight.Load() {
		if c != nil {
			a.notify(c, a.tr().SaveInProgressToast)
		}
		return
	}
	performLaunch := func() {
		platform.AllowForegroundRelaunch()
		platform.MarkUpdatePackageLaunched(downloadedPath, info.LatestVersion)
		if err := openLocalUpdateFile(downloadedPath); err != nil {
			if c != nil {
				a.toastError(c, a.tr().AboutOpenFileBtn+": "+err.Error())
			} else {
				a.pushToastError(a.tr().AboutOpenFileBtn + ": " + err.Error())
			}
			return
		}
		a.updateMu.Lock()
		a.updateDownloadedPath = ""
		a.updateReplaceErr = ""
		a.updateMu.Unlock()
		if updHost != nil {
			updHost.QuitApp()
		}
	}
	if a.hasUnsavedEdits() {
		a.setSettingsOpen(false)
		a.guardUnsavedBeforeSwitch(performLaunch)
		return
	}
	performLaunch()
}

func formatUpdateBytes(n int64) string {
	switch {
	case n >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	case n >= 1024:
		return fmt.Sprintf("%.0f KB", float64(n)/1024)
	case n > 0:
		return fmt.Sprintf("%d B", n)
	default:
		return "0 B"
	}
}

func formatReleaseNotesPreview(raw string, lang i18n.Lang) string {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	if s == "" {
		return ""
	}
	s = selectLocalizedReleaseNotes(s, lang)
	lines := strings.Split(s, "\n")
	var out []string
	totalContentLines := 0
	for _, ln := range lines {
		clean := cleanReleaseNotesLine(ln)
		if clean == "" {
			continue
		}
		totalContentLines++
		if len(out) < 6 {
			out = append(out, clean)
		}
	}
	if len(out) == 0 {
		return ""
	}
	joined := strings.Join(out, "\n")
	runes := []rune(joined)
	if len(runes) > 360 {
		return string(runes[:357]) + "..."
	}
	if totalContentLines > len(out) {
		return joined + " …"
	}
	return joined
}

func selectLocalizedReleaseNotes(s string, lang i18n.Lang) string {
	detStart := strings.Index(s, "<details>")
	detEnd := strings.Index(s, "</details>")
	if detStart >= 0 && detEnd > detStart {
		inner := s[detStart+len("<details>") : detEnd]
		if sumEnd := strings.Index(inner, "</summary>"); sumEnd >= 0 {
			summary := inner[:sumEnd]
			match := false
			switch lang {
			case i18n.LangZH:
				match = strings.Contains(summary, "中文") || strings.Contains(summary, "简体")
			case i18n.LangZHTW:
				match = strings.Contains(summary, "繁體") || strings.Contains(summary, "繁中")
			case i18n.LangJA:
				match = strings.Contains(summary, "日本語")
			}
			if match {
				body := strings.TrimSpace(inner[sumEnd+len("</summary>"):])
				if body != "" {
					return body
				}
			}
		}
		before := strings.TrimSpace(s[:detStart])
		if before != "" {
			return before
		}
	}
	return s
}

func cleanReleaseNotesLine(ln string) string {
	ln = strings.TrimSpace(ln)
	if ln == "" || strings.HasPrefix(ln, "<") {
		return ""
	}
	if strings.HasPrefix(ln, "Full notes:") || strings.HasPrefix(ln, "完整说明：") {
		return ""
	}
	// Strip Markdown ATX heading markers (e.g. "## Added" -> "Added").
	trimmedHash := strings.TrimLeft(ln, "#")
	if len(trimmedHash) < len(ln) && (trimmedHash == "" || trimmedHash[0] == ' ') {
		ln = strings.TrimSpace(trimmedHash)
	}
	// Replace Markdown inline links [label](url) with label.
	ln = stripMarkdownLinks(ln)
	ln = strings.NewReplacer("**", "", "__", "", "`", "").Replace(ln)
	return strings.TrimSpace(ln)
}

func stripMarkdownLinks(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == '[' {
			closeBracket := strings.IndexByte(s[i+1:], ']')
			if closeBracket >= 0 {
				mid := i + 1 + closeBracket
				if mid+1 < len(s) && s[mid+1] == '(' {
					closeParen := strings.IndexByte(s[mid+2:], ')')
					if closeParen >= 0 {
						b.WriteString(s[i+1 : mid])
						i = mid + 2 + closeParen + 1
						continue
					}
				}
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func settingsSectionLabel(c *myui.Context, title string) {
	myui.Text(c, title).Padding(0, 0, 2, 2).FontSize(12.5).FontWeight(600).TextColor(ColorTextSecondary).NoWrap()
}

func settingsSwatch(c *myui.Context, key, label string, active bool, preview func()) bool {
	card := myui.Column(c.Key(key)).
		Grow(1).Basis(0).MinWidth(0).
		Padding(settingsSwatchCardPad, settingsSwatchCardPad, 6, settingsSwatchCardPad).Gap(5).
		AlignItems(myui.Center).
		Radius(settingsSwatchCardRad).
		Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Label(label)
	color, weight := ColorTextSecondary, 500
	if active {
		card.Background(ColorSurfaceSubtle).Border(1.5, ColorAccentCyan)
		color, weight = ColorTextPrimary, 600
	} else if card.Hovered() {
		card.Background(ColorChromeHoverBg).Border(1, ColorControlHoverBorder)
		color = ColorTextPrimary
	} else {
		card.Background(ColorSurfaceSubtle).Border(1, ColorHairline)
	}
	card.Children(func() {
		preview()
		myui.Text(c, label).FontSize(11.5).FontWeight(weight).TextColor(color).SingleLine()
	})
	return card.Clicked()
}

// settingsGroup implements authentic Windows 11 Fluent 2 SettingsCard container:
// translucent WinUI 3 CardBackgroundFillColorDefault that naturally inherits window Mica tint.
func settingsGroup(c *myui.Context, key string, increaseContrast bool, content func()) {
	borderCol := ColorSettingsCardBorder
	if increaseContrast {
		borderCol = ColorHighContrastBorder
	}
	section := myui.Column(c.Key(key)).
		FillWidth().
		Radius(RadiusContainer).
		Clip().
		Background(ColorSettingsCardBg).
		Border(1, borderCol)
	section.Children(content)
}

// settingsDivider draws a quiet 1px hairline row separator aligned cleanly to row text.
func settingsDivider(c *myui.Context) {
	myui.Box(c).FillWidth().Padding(0, settingsDividerInset).Shrink(0).Children(func() {
		myui.Box(c).FillWidth().Height(1).Background(ColorSettingsDivider)
	})
}

func settingsControlRow(c *myui.Context, key, title string, stacked bool, control func()) {
	container := myui.Row
	gap, align := float32(16), myui.Center
	padTop, padBottom := float32(10), float32(10)
	if stacked {
		container = myui.Column
		gap, align = 10, myui.Start
		padTop, padBottom = 12, 14
	}
	container(c.Key(key)).FillWidth().MinHeight(52).Padding(padTop, settingsRowPadX, padBottom, settingsRowPadX).Gap(gap).AlignItems(align).Children(func() {
		label := myui.Text(c, title).MinWidth(0).FontSize(13.5).FontWeight(500).TextColor(ColorTextPrimary)
		if !stacked {
			label.Grow(1)
		}
		control()
	})
}

func settingsControlRowSub(c *myui.Context, key, title, subtitle string, stacked bool, control func()) {
	container := myui.Row
	gap, align := float32(16), myui.Center
	padTop, padBottom := float32(12), float32(12)
	if stacked {
		container = myui.Column
		gap, align = 10, myui.Start
		padTop, padBottom = 12, 14
	}
	container(c.Key(key)).FillWidth().MinHeight(62).Padding(padTop, settingsRowPadX, padBottom, settingsRowPadX).Gap(gap).AlignItems(align).Children(func() {
		textCol := myui.Column(c).MinWidth(0).Gap(3)
		if !stacked {
			textCol.Grow(1)
		}
		textCol.Children(func() {
			myui.Text(c, title).MinWidth(0).FontSize(13.5).FontWeight(500).TextColor(ColorTextPrimary)
			if subtitle != "" {
				myui.Text(c, subtitle).MinWidth(0).FontSize(12).LineHeight(1.35).TextColor(ColorTextMuted)
			}
		})
		control()
	})
}

func measureSettingsSegWidths(c *myui.Context, trackW float32, opts []settingsSegOption) (pad, gap, padX float32, needW []float32, equalTotal, naturalTotal float32) {
	pad = settingsSegTrackPad
	gap = float32(3)
	padX = float32(8)
	if len(opts) >= 5 {
		padX = 6
		gap = 2
	}
	if trackW > 0 && trackW < settingsSegStdWidth {
		padX = 6
		gap = 2
	}
	needW = make([]float32, len(opts))
	var maxNeed, sumNeed float32
	for i, opt := range opts {
		tw, _ := c.MeasureText(0, myui.Span{Text: opt.label, Size: 12, Weight: 600})
		w := float32(math.Ceil(float64(tw))) + padX*2
		needW[i] = w
		if w > maxNeed {
			maxNeed = w
		}
		sumNeed += w
	}
	if len(opts) > 0 {
		chrome := pad*2 + gap*float32(len(opts)-1)
		equalTotal = chrome + maxNeed*float32(len(opts))
		naturalTotal = chrome + sumNeed
	}
	return pad, gap, padX, needW, equalTotal, naturalTotal
}

func settingsSegShouldStack(c *myui.Context, bodyInnerW, trackW float32, opts []settingsSegOption) bool {
	if trackW <= 0 {
		return true
	}
	_, _, _, _, _, natW := measureSettingsSegWidths(c, trackW, opts)
	rowInnerW := bodyInnerW - settingsRowPadX*2
	return max(natW, trackW)+16+124 > rowInnerW
}

// settingsSegBar renders an Apple macOS-style segmented control with strict concentric radii,
// subtle fading inter-segment hairlines, and a smooth spring-animated sliding active thumb.
// Segments are measured against their rendered 12px SemiBold glyphs so labels never overflow
// their segment or outer track border in any language.
func settingsSegBar(c *myui.Context, trackW float32, opts []settingsSegOption) {
	trackKey := "seg-track"
	if len(opts) > 0 {
		trackKey = "seg-track-" + opts[0].key
	}
	pad, gap, padX, needW, equalTotal, naturalTotal := measureSettingsSegWidths(c, trackW, opts)
	n := len(opts)

	track := myui.Row(c.Key(trackKey)).
		Padding(pad).Gap(gap).
		AlignItems(myui.Center).
		Radius(settingsSegTrackRad)
	var segWidths []float32
	switch {
	case trackW > 0 && equalTotal <= trackW:
		track.Width(trackW).Shrink(0)
	case trackW > 0 && naturalTotal <= trackW:
		track.Width(trackW).Shrink(0)
		extra := float32(0)
		if n > 0 {
			extra = (trackW - naturalTotal) / float32(n)
		}
		segWidths = make([]float32, n)
		for i := range opts {
			segWidths[i] = needW[i] + extra
		}
	case trackW > 0:
		track.Width(naturalTotal).Shrink(0)
		segWidths = needW
	default:
		track.FillWidth()
	}

	activeIdx := -1
	for i, opt := range opts {
		if opt.active {
			activeIdx = i
			break
		}
	}

	segElems := make([]myui.Element, n)
	track.Children(func() {
		for i, opt := range opts {
			b := myui.Box(c.Key(opt.key)).
				Height(28).Padding(0, padX).Center().
				Radius(settingsSegThumbRad).
				Transition(myui.ElementTransition{Duration: 90 * time.Millisecond, Colors: true}).
				Label(opt.label).Cursor(myui.CursorPointer)
			switch {
			case segWidths != nil:
				b.Width(segWidths[i]).Shrink(0)
			case trackW > 0:
				b.Grow(1).Basis(0)
			default:
				b.Grow(1).MinWidth(needW[i])
			}
			hov := !opt.active && b.Hovered()
			if hov {
				b.Background(ColorChromeHoverBg)
			}
			fg := ColorTextSecondary
			weight := 500
			if opt.active {
				fg = ColorTextPrimary
				weight = 600
			} else if hov {
				fg = ColorTextPrimary
			}
			b.Children(func() {
				myui.Text(c, opt.label).FontSize(12).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
			})
			if b.Clicked() && opt.onTap != nil {
				opt.onTap()
			}
			segElems[i] = b
		}
	})

	var targetXNorm, targetWNorm float32
	hasLayout := false
	if n > 0 && activeIdx >= 0 {
		estInnerW := max(trackW-2*pad, 240)
		segFrac := (estInnerW - gap*float32(n-1)) / (float32(n) * estInnerW)
		gapFrac := gap / estInnerW
		targetWNorm = clamp32F(segFrac, 0, 1)
		targetXNorm = clamp32F(float32(activeIdx)*(segFrac+gapFrac), 0, 1)

		trackLB := track.LayoutBounds()
		activeLB := segElems[activeIdx].LayoutBounds()
		innerW := trackLB.W - 2*pad
		if innerW > 1 && activeLB.W > 1 {
			hasLayout = true
			targetXNorm = clamp32F((activeLB.X-(trackLB.X+pad))/innerW, 0, 1)
			targetWNorm = clamp32F(activeLB.W/innerW, 0, 1)
		}
	}

	spring := myui.Animation{Spring: myui.SpringOptions{Duration: 210 * time.Millisecond, Bounce: 0.06}}
	var animXNorm, animWNorm float32
	if activeIdx >= 0 {
		if hasLayout {
			animXNorm = track.AnimateTo("seg-thumb-x", targetXNorm, spring)
			animWNorm = track.AnimateTo("seg-thumb-w", targetWNorm, spring)
		} else {
			animXNorm = targetXNorm
			animWNorm = targetWNorm
		}
	}

	divNorms := make([]float32, 0, max(n-1, 0))
	if n >= 3 {
		trackLB := track.LayoutBounds()
		innerW := trackLB.W - 2*pad
		for i := 0; i < n-1; i++ {
			dNorm := float32(i+1) / float32(n)
			if innerW > 1 {
				aLB := segElems[i].LayoutBounds()
				bLB := segElems[i+1].LayoutBounds()
				if aLB.W > 1 && bLB.W > 1 {
					mid := (aLB.X + aLB.W + bLB.X) * 0.5
					dNorm = clamp32F((mid-(trackLB.X+pad))/innerW, 0, 1)
				}
			}
			divNorms = append(divNorms, dNorm)
		}
	}

	track.Draw(func(p *myui.Painter, r myui.Rect) {
		p.Fill(r, ColorMatteTrackBg, settingsSegTrackRad)
		p.Stroke(r, ColorMatteBorder, settingsSegTrackRad, 1)

		innerX := r.X + pad
		innerY := r.Y + pad
		innerW := max(r.W-2*pad, 1)
		innerH := max(r.H-2*pad, 1)

		if activeIdx >= 0 {
			tw := clamp32F(animWNorm*innerW, 4, innerW)
			tx := clamp32F(innerX+animXNorm*innerW, innerX, innerX+innerW-tw)
			thumbRight := tx + tw

			for _, dNorm := range divNorms {
				dx := innerX + dNorm*innerW
				dist := float32(0)
				if dx < tx {
					dist = tx - dx
				} else if dx > thumbRight {
					dist = dx - thumbRight
				}
				fade := clamp32F(dist/10.0, 0, 1)
				if fade > 0.02 {
					p.Fill(myui.Rect{X: dx - 0.5, Y: innerY + 6, W: 1, H: max(innerH-12, 2)}, ColorDividerPipe.Alpha(fade), 0.5)
				}
			}

			thumbRect := myui.Rect{X: tx, Y: innerY, W: tw, H: innerH}
			if !IsDarkTheme {
				p.Shadow(thumbRect, settingsSegThumbRad, 0, 1, 2.5, 0, myui.RGBA(0, 0, 0, 0.07))
			}
			p.Fill(thumbRect, ColorSegmentedThumbBg, settingsSegThumbRad)
			p.Stroke(thumbRect, ColorSegmentedThumbBorder, settingsSegThumbRad, 1)
		}
	})
}

var settingsSliderResetHold sync.Map

func (a *AppUI) settingsSliderRow(c *myui.Context, rowKey, sliderKey, title string, val *float64, minV, maxV, resetV float64, fmtReadout func(float64) string, onChange func(float64)) myui.Element {
	var readout myui.Element
	prev := *val
	myui.Row(c.Key(rowKey)).FillWidth().Height(52).Padding(0, settingsRowPadX).Gap(16).AlignItems(myui.Center).Children(func() {
		myui.Row(c).MinWidth(96).Shrink(0).AlignItems(myui.Center).Children(func() {
			myui.Text(c, title).FontSize(13.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
		})
		const trackPad = float32(9)
		sl := myui.SliderBase(c.Key(sliderKey), val, minV, maxV).
			Step(1).
			Grow(1).Height(28).Padding(0, trackPad).
			Cursor(myui.CursorPointer).
			Label(title)
		if sl.DoubleClicked() {
			settingsSliderResetHold.Store(sliderKey, true)
			*val = resetV
		} else if _, held := settingsSliderResetHold.Load(sliderKey); held {
			if sl.Pressed() {
				*val = resetV
			} else {
				settingsSliderResetHold.Delete(sliderKey)
			}
		}
		if *val != prev && onChange != nil {
			onChange(*val)
		}
		step := (maxV - minV) * 0.02
		if step < 1 {
			step = 1
		}
		sl.HandleInput(func(ev myui.InputEvent) bool {
			if ev.Kind == myui.InputScroll {
				ev = a.normalizeScroll(ev)
				// One step per wheel notch; one step per 20 DIPs of touchpad travel (integer settings).
				steps := a.touchpad.settingsSliderAccum(sliderKey).Steps(ev, dominantScroll(ev, -1), 20)
				if steps == 0 {
					return true
				}
				curV := clampF64(*val-step*float64(steps), minV, maxV)
				*val = curV
				if onChange != nil {
					onChange(curV)
				}
				return true
			}
			return false
		})
		cur := *val
		hot := sl.Hovered() || sl.Pressed()
		pressed := sl.Pressed()
		sl.Draw(func(p *myui.Painter, r myui.Rect) {
			midY := r.Y + r.H*0.5
			tw := max(r.W-2*trackPad, 1)
			tx := r.X + trackPad
			const trackH = float32(3.0)
			const trackR = trackH * 0.5

			// Unified Windows 11 Photos slider track
			trackRect := myui.Rect{X: tx, Y: midY - trackR, W: tw, H: trackH}
			p.Fill(trackRect, ColorSliderTrack, trackR)

			span := max(maxV-minV, 1)
			t := float32(clampF64((cur-minV)/span, 0, 1))
			kx := tx + t*tw

			if kx-tx > 0.5 {
				p.Fill(myui.Rect{X: tx, Y: midY - trackR, W: kx - tx, H: trackH}, ColorAccentCyan, trackR)
			}

			// Subtle default detent tick mark on track
			if resetV >= minV && resetV <= maxV {
				resetT := float32(clampF64((resetV-minV)/span, 0, 1))
				dx := tx + resetT*tw
				p.Fill(myui.Rect{X: dx - 0.75, Y: midY - 3.6, W: 1.5, H: 7.2}, ColorSliderTick, 0.75)
			}

			// Unified Windows 11 Photos bright-core accent slider thumb
			drawFluentSliderThumb(p, kx, midY, 7.0, hot, pressed)
		})
		readoutCol := ColorTextSecondary
		if hot {
			readoutCol = ColorTextPrimary
		}
		readout = myui.Row(c.Key(sliderKey+"-readout")).Width(42).Shrink(0).Justify(myui.End).AlignItems(myui.Center)
		readout.Children(func() {
			myui.Text(c, fmtReadout(*val)).
				FontSize(11.5).Font(FontMono).FontFeatures("tnum").TextColor(readoutCol).NoWrap().Shrink(0)
		})
	})
	return readout
}

func settingsToggleRow(c *myui.Context, key, title string, checked bool, onToggle func()) {
	row := myui.Row(c.Key(key)).
		FillWidth().Height(52).Padding(0, settingsRowPadX).Gap(16).
		AlignItems(myui.Center).
		Transition(myui.ElementTransition{Duration: 90 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Label(title)
	hov := row.Hovered()
	pressed := row.Pressed()
	if hov {
		row.Background(ColorRowHoverBg)
	}
	row.Children(func() {
		myui.Text(c, title).Grow(1).MinWidth(0).FontSize(13.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()
		settingsToggleSwitch(c, key+"-switch", checked, hov, pressed)
	})
	if row.Clicked() && onToggle != nil {
		onToggle()
	}
}

func settingsToggleRowSub(c *myui.Context, key, title, subtitle string, checked bool, onToggle func()) {
	row := myui.Row(c.Key(key)).
		FillWidth().MinHeight(62).Padding(12, settingsRowPadX).Gap(16).
		AlignItems(myui.Center).
		Transition(myui.ElementTransition{Duration: 90 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Label(title)
	hov := row.Hovered()
	pressed := row.Pressed()
	if hov {
		row.Background(ColorRowHoverBg)
	}
	row.Children(func() {
		myui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			myui.Text(c, title).FontSize(13.5).FontWeight(500).TextColor(ColorTextPrimary)
			if subtitle != "" {
				myui.Text(c, subtitle).FontSize(12).LineHeight(1.35).TextColor(ColorTextMuted)
			}
		})
		settingsToggleSwitch(c, key+"-switch", checked, hov, pressed)
	})
	if row.Clicked() && onToggle != nil {
		onToggle()
	}
}

// settingsToggleSwitch draws an authentic Windows 11 Fluent 2 ToggleSwitch (40×20):
// hollow bordered pill + soft thumb when OFF, solid accent fill + adaptive contrast thumb when ON.
func settingsToggleSwitch(c *myui.Context, key string, checked, hov, pressed bool) {
	sw := myui.Box(c.Key(key)).Size(40, 20).Radius(10).Shrink(0)
	targetT := float32(0.0)
	if checked {
		targetT = 1.0
	}
	knobT := sw.AnimateTo("knob", targetT, myui.Animation{
		Spring: myui.SpringOptions{Duration: 190 * time.Millisecond, Bounce: 0.06},
	})
	pressTarget := float32(0.0)
	if pressed {
		pressTarget = 1.0
	}
	pressT := sw.AnimateTo("press", pressTarget, myui.Animation{Duration: 90 * time.Millisecond})

	sw.Draw(func(p *myui.Painter, r myui.Rect) {
		colorT := clamp32F(knobT, 0, 1)
		offBg := ColorToggleOffBg
		if hov {
			offBg = ColorToggleOffHoverBg
		}
		trackCol := offBg.Mix(ColorAccentCyan, colorT)
		p.Fill(r, trackCol, 10)
		offStroke := ColorToggleOffBorder
		if hov {
			offStroke = ColorToggleOffHoverBorder
		}
		strokeCol := offStroke.Mix(ColorAccentCyan, colorT)
		p.Stroke(r, strokeCol, 10, 1.0)

		const pad = float32(4.0)
		baseKnob := float32(12.0)
		if hov && !pressed {
			baseKnob = 13.0
		}
		stretch := 3.0 * clamp32F(pressT, 0, 1)
		knobW := baseKnob + stretch
		knobH := baseKnob
		travel := max(r.W-2*pad-knobW, 0)
		posT := clamp32F(knobT, -0.02, 1.02)
		knobX := clamp32F(r.X+pad+posT*travel, r.X+2, r.X+r.W-knobW-2)
		knobY := r.Y + (r.H-knobH)*0.5
		knobRect := myui.Rect{X: knobX, Y: knobY, W: knobW, H: knobH}
		knobR := knobH * 0.5

		offKnob := ColorToggleOffKnob
		if hov {
			offKnob = ColorTextPrimary
		}
		knobCol := offKnob.Mix(ColorAccentText, colorT)
		p.Fill(knobRect, knobCol, knobR)
	})
}

func settingsFormatBadge(c *myui.Context, key, ext string) {
	myui.Box(c.Key(key)).
		Height(22).Padding(0, 7).Center().
		Radius(RadiusSubControl).
		Background(ColorControlFillBg).
		Border(1, ColorControlBorder).
		Shrink(0).
		Children(func() {
			myui.Text(c, ext).FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextPrimary).NoWrap().Shrink(0)
		})
}

func settingsScaleStepBtn(c *myui.Context, key string, ico *myui.SVG, tip string, disabled, incContrast bool) myui.Element {
	borderCol := ColorControlBorder
	if incContrast {
		borderCol = ColorHighContrastBorder
	}
	btn := myui.Box(c.Key(key)).
		Size(28, 28).Center().Radius(RadiusControl).Shrink(0).
		Background(ColorControlFillBg).Border(1, borderCol).
		Transition(myui.ElementTransition{Duration: 90 * time.Millisecond, Colors: true}).
		Tooltip(tip).Label(tip)
	fg := ColorTextPrimary
	if disabled {
		btn.Opacity(0.42)
		fg = ColorTextMuted
	} else {
		btn.Cursor(myui.CursorPointer)
		if btn.Hovered() {
			btn.Background(ColorControlHoverBg)
			if !incContrast {
				btn.Border(1, ColorControlHoverBorder)
			}
		}
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(12, 12).TextColor(fg)
	})
	return btn
}

func settingsInlineBtn(c *myui.Context, key string, ico *myui.SVG, label string, height float32) myui.Element {
	padX := float32(10)
	fontSize := float32(12)
	if height <= 26 {
		padX = 9
		fontSize = 11.5
	}
	btn := myui.Row(c.Key(key)).
		Height(height).Padding(0, padX).Gap(5).
		AlignItems(myui.Center).Justify(myui.Center).
		Radius(RadiusControl).Shrink(0).
		Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Label(label)
	if btn.Hovered() {
		btn.Background(ColorControlHoverBg).Border(1, ColorControlHoverBorder)
	} else {
		btn.Background(ColorControlFillBg).Border(1, ColorControlBorder)
	}
	btn.Children(func() {
		if ico != nil {
			myui.Icon(c, ico).Size(11.5, 11.5).TextColor(ColorTextSecondary).Shrink(0)
		}
		myui.Text(c, label).FontSize(fontSize).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
	})
	return btn
}

func settingsNeutralBtn(c *myui.Context, key string, ico *myui.SVG, label string, height float32) myui.Element {
	btn := myui.Row(c.Key(key)).
		Height(height).Padding(0, 14).Gap(7).
		AlignItems(myui.Center).Justify(myui.Center).
		Radius(RadiusControl).
		Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Label(label)
	if btn.Hovered() {
		btn.Background(ColorControlHoverBg).Border(1, ColorControlHoverBorder)
	} else {
		btn.Background(ColorControlFillBg).Border(1, ColorControlBorder)
	}
	btn.Children(func() {
		if ico != nil {
			myui.Icon(c, ico).Size(13, 13).TextColor(ColorTextSecondary).Shrink(0)
		}
		myui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
	})
	return btn
}
