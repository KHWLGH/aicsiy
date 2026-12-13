package ui

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/i18n"
	"aicsiy/internal/platform"
	"aicsiy/internal/radiance"

	myui "github.com/egoist/mygo/ui"
)

const (
	settingsRailWidth     = float32(216)
	settingsSegStdWidth   = float32(260)
	settingsRowPadX       = float32(16)   // Authentic Windows 11 SettingsCard row padding
	settingsDividerInset  = float32(16)   // Aligned cleanly with row text
	settingsNavPillRadius = RadiusControl // 6: compact sidebar selection row
	settingsSegTrackRad   = float32(7)    // sleek desktop segmented track
	settingsSegTrackPad   = float32(2)
	settingsSegThumbRad   = settingsSegTrackRad - settingsSegTrackPad // 5: strict concentricity
	settingsSwatchCardRad = RadiusContainer                           // 8
	settingsSwatchCardPad = float32(2)
	settingsSwatchPrevRad = settingsSwatchCardRad - settingsSwatchCardPad // 6 (RadiusControl): strict concentricity
)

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
	bodyPadX := float32(32)
	if winW < 760 {
		bodyPadX = 16
	}
	bodyInnerW := min(winW-railW-bodyPadX*2, 580)
	segStdW := settingsSegStdWidth
	switch {
	case bodyInnerW < 360:
		segStdW = 0
	case bodyInnerW < 450:
		segStdW = clamp32F(bodyInnerW-152, 196, 288)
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
				Padding(14, railPadX, 12, railPadX).Gap(railGap).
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
							FillWidth().Height(34).Padding(0, 10).Gap(10).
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
								nav.Border(1, myui.RGBA(255, 255, 255, 0.28))
							}
							fg = ColorTextPrimary
							icoCol = ColorTextPrimary
							weight = 600
						} else if hov {
							nav.Background(myui.RGBA(255, 255, 255, 0.055))
							fg = ColorTextPrimary
							icoCol = ColorTextSecondary
						}
						nav.Children(func() {
							if active {
								// Signature Windows 11 NavigationView 3×16px vertical rounded accent pill
								myui.Box(c).Absolute().Left(0).Top(9).Bottom(9).Width(3).Radius(1.5).Background(ColorAccentCyan)
							}
							myui.Box(c).Size(18, 18).Center().Shrink(0).Children(func() {
								myui.Icon(c, item.ico).Size(14.5, 14.5).TextColor(icoCol)
							})
							myui.Text(c, item.label).FontSize(13).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
						})
						if nav.Clicked() {
							a.recordingShortcut = ""
							st.SettingsCat = item.cat
						}
					}

					// Semantic Cluster 1: Core Preferences
					renderNavItem(navCat{app.SettingsGeneral, "cat-gen", IconSettings, tr.CatGeneral})
					renderNavItem(navCat{app.SettingsAppearance, "cat-app", IconWand, tr.CatAppearance})
					renderNavItem(navCat{app.SettingsViewing, "cat-view", IconFilmstrip, tr.CatViewing})
					renderNavItem(navCat{app.SettingsExport, "cat-exp", IconSave, tr.CatExport})

					// Quiet inset sidebar cluster divider
					myui.Box(c).FillWidth().Padding(5, 8).Shrink(0).Children(func() {
						myui.Box(c).FillWidth().Height(1).Background(myui.RGBA(255, 255, 255, 0.07))
					})

					// Semantic Cluster 2: Reference & Info
					renderNavItem(navCat{app.SettingsShortcuts, "cat-sc", IconSearch, tr.CatShortcuts})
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
						rstBtn.Background(myui.RGBA(255, 255, 255, 0.07)).Border(1, myui.RGBA(255, 255, 255, 0.08))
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
						prevCM := st.Settings.ColorManagement
						st.Settings = app.DefaultSettings()
						st.ApplySettings()
						st.PersistSettings()
						if prevCM != st.Settings.ColorManagement {
							st.ReloadColorManagedImages()
						}
						c.Toast(a.tr().ToastSettingsReset)
					}
				})
		})

		// 2. Full-height Right Content Workspace (calm flat studio form directly below 44px top bar)
		bodyCol := myui.Column(c.Key("settings-body-col")).Grow(1).FillHeight().MinWidth(0).MinHeight(0)
		if a.effectiveReduceTransparency() {
			bodyCol.Background(ColorDarkroomBg)
		} else if !a.hasOSMaterial {
			if st.BgStyle == app.BgAmbient {
				bodyCol.Background(myui.RGBA(16, 16, 19, 0.42))
			} else {
				bodyCol.Background(myui.RGBA(16, 16, 19, 0.34))
			}
		} else {
			bodyCol.Background(myui.RGBA(18, 18, 21, 0.56))
		}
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

			// Scrollable flat studio settings body
			myui.Scroll(c.Key("settings-scroll")).Grow(1).Shrink(1).MinHeight(0).FillWidth().Children(func() {
				myui.Column(c).FillWidth().AlignItems(myui.Center).Padding(22, bodyPadX, 28, bodyPadX).Children(func() {
					myui.Column(c.Key(fmt.Sprintf("set-cat-%d", st.SettingsCat))).
						FillWidth().MaxWidth(580).Gap(18).
						Children(func() {
							myui.Text(c, activeTitle).FontSize(18).FontWeight(600).TextColor(ColorTextPrimary).NoWrap()
							switch st.SettingsCat {
							case app.SettingsAppearance:
								a.buildSettingsAppearancePane(c, segStdW)
							case app.SettingsViewing:
								a.buildSettingsViewingPane(c, segStdW)
							case app.SettingsExport:
								a.buildSettingsExportPane(c)
							case app.SettingsShortcuts:
								a.buildSettingsShortcutsPane(c, bodyInnerW)
							case app.SettingsAbout:
								a.buildSettingsAboutPane(c)
							default:
								a.buildSettingsGeneralPane(c, segStdW)
							}
						})
				})
			})
		})
	})
}

func (a *AppUI) buildSettingsGeneralPane(c *myui.Context, segStdW float32) {
	st := a.State
	tr := a.tr()
	incContrast := a.effectiveIncreaseContrast()

	// Card 1: App & Window (Language, Opening New Images, Always On Top)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecAppWindow)
		settingsGroup(c, "set-grp-app-window", incContrast, func() {
			settingsControlRow(c, "set-lang", tr.SetLangTitle, segStdW == 0, func() {
				settingsSegBar(c, segStdW, []settingsSegOption{
					{key: "lang-opt-auto", label: tr.SetLangAuto, active: st.Settings.Language == "auto", onTap: func() {
						st.Settings.Language = "auto"
						st.ApplySettings()
						st.PersistSettings()
					}},
					{key: "lang-opt-zh-Hans", label: "简体中文", active: st.Settings.Language == "zh-Hans", onTap: func() {
						st.Settings.Language = "zh-Hans"
						st.ApplySettings()
						st.PersistSettings()
					}},
					{key: "lang-opt-en", label: "English", active: st.Settings.Language == "en", onTap: func() {
						st.Settings.Language = "en"
						st.ApplySettings()
						st.PersistSettings()
					}},
				})
			})
			settingsDivider(c)
			settingsControlRow(c, "set-open-target", tr.SetOpenTargetTitle, segStdW == 0, func() {
				settingsSegBar(c, segStdW, []settingsSegOption{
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
				})
			})
			settingsDivider(c)
			settingsToggleRow(c, "set-pin", tr.SetPinTitle, st.Pinned, func() {
				st.TogglePin()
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

	// Card 2b: Archive Browsing (7-Zip / NanaZip Engine Status + Solid Spill Cache Quota)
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
			statusCol := ColorTextMuted
			if found {
				statusText = fmt.Sprintf(tr.SetArchiveEngineDetected, a.archiveEngineName)
				statusCol = ColorAccentBright
			}
			settingsControlRowSub(c, "set-arc-engine", tr.SetArchiveEngineTitle, statusText, segStdW == 0, func() {
				badgeText := "ZIP / TAR"
				if found {
					badgeText = "7z / RAR / ZIP / TAR"
				}
				myui.Box(c).Padding(4, 9).Radius(RadiusControl).Background(ColorActiveNeutralBg).Shrink(0).Children(func() {
					myui.Text(c, badgeText).FontSize(11).Font(FontMono).TextColor(statusCol).NoWrap()
				})
			})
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
		})
	})

	// Card 3: Windows System Integration (File Associations + Default Apps)
	if runtime.GOOS == "windows" && st.Host != nil {
		if !a.fileAssocValid {
			a.fileAssocCached = st.Host.IsFileAssociated()
			a.fileAssocValid = true
		}
		assoc := a.fileAssocCached
		myui.Column(c).FillWidth().Gap(7).Children(func() {
			settingsSectionLabel(c, tr.SetSecSystem)
			settingsGroup(c, "set-grp-win", incContrast, func() {
				settingsControlRow(c, "set-win-assoc", tr.SetWinAssocTitle, segStdW == 0, func() {
					myui.Row(c).Gap(6).AlignItems(myui.Center).Children(func() {
						btnLbl := tr.BtnRegisterAssoc
						if assoc {
							btnLbl = tr.BtnUnregisterAssoc
						}
						busy := a.fileAssocBusy.Load()
						btn := settingsNeutralBtn(c, "btn-win-assoc", nil, btnLbl, 30)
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
										c.Toast(tr.ToastAssocRemoved)
									}
								} else {
									if err := st.Host.RegisterFileAssociations(); err != nil {
										a.toastError(c, tr.ToastAssocFailed+err.Error())
									} else {
										c.Toast(tr.ToastAssocDone)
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
						if a.canOpenDefaultApps() {
							if ex := a.shellExtras(); ex != nil {
								defBtn := settingsNeutralBtn(c, "btn-win-defapps", nil, tr.BtnOpenDefaultApps, 30)
								if defBtn.Clicked() {
									_ = ex.OpenDefaultApps()
								}
							}
						}
					})
				})
			})
		})
	}
}

func (a *AppUI) buildSettingsAppearancePane(c *myui.Context, segStdW float32) {
	st := a.State
	tr := a.tr()
	incContrast := a.effectiveIncreaseContrast()

	// Card 1: Canvas Backdrop (3 visual mini-stage swatches with strict concentricity)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecBackdrop)
		settingsGroup(c, "set-bg", incContrast, func() {
			myui.Column(c.Key("set-bg-cards-wrap")).
				FillWidth().Padding(11, settingsRowPadX).Gap(8).
				Children(func() {
					canvasStyles := []struct {
						bg    app.BgStyle
						key   string
						label string
					}{
						{app.BgMica, "bg-opt-mica", tr.BgMica},
						{app.BgAmbient, "bg-opt-ambient", tr.BgAmbient},
						{app.BgDarkroom, "bg-opt-char", tr.BgDarkroom},
					}

					myui.Row(c.Key("set-bg-swatch-row")).FillWidth().Gap(9).Children(func() {
						for _, opt := range canvasStyles {
							opt := opt
							active := st.BgStyle == opt.bg
							card := myui.Column(c.Key(opt.key)).
								Grow(1).Basis(0).MinWidth(0).
								Padding(settingsSwatchCardPad, settingsSwatchCardPad, 6, settingsSwatchCardPad).Gap(5).
								AlignItems(myui.Center).
								Radius(settingsSwatchCardRad).
								Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
								Cursor(myui.CursorPointer).
								Label(opt.label)
							hov := card.Hovered()
							if active {
								card.Background(myui.RGBA(255, 255, 255, 0.085)).Border(1.5, ColorAccentCyan)
							} else if hov {
								card.Background(myui.RGBA(255, 255, 255, 0.065)).Border(1, myui.RGBA(255, 255, 255, 0.12))
							} else {
								card.Background(myui.RGBA(255, 255, 255, 0.028)).Border(1, myui.RGBA(255, 255, 255, 0.065))
							}

							card.Children(func() {
								preview := myui.Box(c).FillWidth().Height(36).Radius(settingsSwatchPrevRad)
								preview.Draw(func(p *myui.Painter, r myui.Rect) {
									p.Clip(r, settingsSwatchPrevRad, func() {
										switch opt.bg {
										case app.BgMica:
											p.FillGradient(r, myui.LinearGradient{
												Angle: 135,
												From:  myui.Hex("#2A2A2D"),
												To:    myui.Hex("#1C1C1E"),
											}, settingsSwatchPrevRad)
											p.FillRadialGradient(r, myui.RadialGradient{
												Center: myui.Point{X: 0.30, Y: 0.28},
												Stops: []myui.GradientStop{
													{Color: myui.RGBA(232, 232, 236, 0.11), At: 0},
													{Color: myui.RGBA(24, 24, 26, 0.0), At: 1},
												},
											}, settingsSwatchPrevRad)
										case app.BgAmbient:
											p.FillGradient(r, myui.LinearGradient{
												Angle: 135,
												From:  myui.Hex("#262425"),
												To:    myui.Hex("#18181A"),
											}, settingsSwatchPrevRad)
											p.FillRadialGradient(r, myui.RadialGradient{
												Center: myui.Point{X: 0.28, Y: 0.35},
												Stops: []myui.GradientStop{
													{Color: myui.RGBA(212, 168, 128, 0.22), At: 0},
													{Color: myui.RGBA(24, 24, 26, 0.0), At: 1},
												},
											}, settingsSwatchPrevRad)
											p.FillRadialGradient(r, myui.RadialGradient{
												Center: myui.Point{X: 0.78, Y: 0.65},
												Stops: []myui.GradientStop{
													{Color: myui.RGBA(118, 158, 184, 0.18), At: 0},
													{Color: myui.RGBA(24, 24, 26, 0.0), At: 1},
												},
											}, settingsSwatchPrevRad)
										case app.BgDarkroom:
											p.FillGradient(r, myui.LinearGradient{
												Angle: 165,
												From:  myui.Hex("#232325"),
												To:    myui.Hex("#161618"),
											}, settingsSwatchPrevRad)
										}
										// Minimal darkroom gallery photo motif centered inside each canvas preview
										pw := r.W * 0.42
										ph := r.H * 0.56
										pr := myui.Rect{X: r.X + (r.W-pw)*0.5, Y: r.Y + (r.H-ph)*0.5, W: pw, H: ph}
										p.Shadow(pr, 2.5, 0, 1, 3, 0, myui.RGBA(0, 0, 0, 0.38))
										p.FillGradient(pr, myui.LinearGradient{
											Angle: 145,
											From:  myui.Hex("#D4D4D8"),
											To:    myui.Hex("#8E8E93"),
										}, 2.5)
										p.Stroke(pr, myui.RGBA(255, 255, 255, 0.24), 2.5, 0.75)
									})
									p.Stroke(r, myui.RGBA(255, 255, 255, 0.10), settingsSwatchPrevRad, 0.75)
								})

								lblCol := ColorTextSecondary
								lblWeight := 500
								if active {
									lblCol = ColorTextPrimary
									lblWeight = 600
								} else if hov {
									lblCol = ColorTextPrimary
								}
								myui.Text(c, opt.label).FontSize(11.5).FontWeight(lblWeight).TextColor(lblCol).SingleLine()
							})

							if card.Clicked() {
								st.SetBgStyle(opt.bg)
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
								swName := sw.NameE
								if st.Lang == i18n.LangZH {
									swName = sw.NameZ
								}
								active := st.Settings.AccentColor == sw.Hex
								dot := myui.Box(c.Key("acc-sw-"+sw.Hex)).
									Size(20, 20).Radius(10).Center().Shrink(0).
									Cursor(myui.CursorPointer).
									Tooltip(swName + " (" + sw.Hex + ")").
									Label(swName)
								swCol := myui.Hex(sw.Hex)
								if active {
									dot.Background(swCol).Border(2, myui.Hex("#FFFFFF"))
								} else if dot.Hovered() {
									dot.Background(swCol).Border(1.5, myui.RGBA(255, 255, 255, 0.72))
								} else {
									dot.Background(swCol).Border(1, myui.RGBA(255, 255, 255, 0.22))
								}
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

	// Card 3: Frosted Surface (continuous Frost Opacity slider controlling Desktop Frosted Acrylic)
	if !a.effectiveReduceTransparency() {
		myui.Column(c).FillWidth().Gap(7).Children(func() {
			settingsSectionLabel(c, tr.SetGlassTitle)
			settingsGroup(c, "set-acrylic-card", incContrast, func() {
				tintVal := float64(st.Settings.GlassTint)
				a.settingsSliderRow(c, "set-glass-tint", "set-glass-tint-slider", tr.SetGlassTintSlider, &tintVal, 0, 100, 24, func(v float64) string {
					return fmt.Sprintf("%d%%", int(math.Round(clampF64(v, 0, 100))))
				}, func(v float64) {
					newTint := int(math.Round(clampF64(v, 0, 100)))
					if newTint != st.Settings.GlassTint || !st.Settings.GlassTintCustomized || st.Settings.GlassPreset != app.GlassClear {
						st.Settings.GlassPreset = app.GlassClear
						st.Settings.GlassTint = newTint
						st.Settings.GlassTintCustomized = true
						st.PersistSettings()
					}
				})
			})
		})
	}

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

	// Card 4: Accessibility (Reduce Transparency + Increase Contrast)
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
}

func (a *AppUI) buildSettingsViewingPane(c *myui.Context, segStdW float32) {
	st := a.State
	tr := a.tr()
	incContrast := a.effectiveIncreaseContrast()

	// Card 1: Interface & Chrome (Open Mode, Auto-Hide Chrome, Bottom Filmstrip, Zoom Minimap)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecUiChrome)
		settingsGroup(c, "set-grp-ui-chrome", incContrast, func() {
			settingsControlRow(c, "set-open-view", tr.SetOpenViewTitle, segStdW == 0, func() {
				settingsSegBar(c, segStdW, []settingsSegOption{
					{key: "ov-opt-standard", label: tr.OpenViewStandard, active: st.Settings.OpenView == app.OpenViewStandard, onTap: func() {
						st.Settings.OpenView = app.OpenViewStandard
						st.PersistSettings()
					}},
					{key: "ov-opt-pure", label: tr.OpenViewPureCanvas, active: st.Settings.OpenView == app.OpenViewPureCanvas, onTap: func() {
						st.Settings.OpenView = app.OpenViewPureCanvas
						st.PersistSettings()
					}},
				})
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
			settingsControlRow(c, "set-defzoom", tr.SetDefZoomTitle, segStdW == 0, func() {
				settingsSegBar(c, segStdW, []settingsSegOption{
					{key: "dz-opt-fit", label: tr.DefZoomFit, active: !st.Settings.DefaultActual, onTap: func() {
						st.Settings.DefaultActual = false
						st.PersistSettings()
					}},
					{key: "dz-opt-1to1", label: tr.DefZoomActual, active: st.Settings.DefaultActual, onTap: func() {
						st.Settings.DefaultActual = true
						st.PersistSettings()
					}},
				})
			})
			settingsDivider(c)
			settingsToggleRowSub(c, "set-fit-noupscale", tr.SetFitNoUpscaleTitle, tr.SetFitNoUpscaleSub, st.Settings.FitNoUpscale, func() {
				st.Settings.FitNoUpscale = !st.Settings.FitNoUpscale
				st.Viewport.NoUpscaleFit = st.Settings.FitNoUpscale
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
				st.Viewport.Pixelated = st.Settings.Pixelated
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
			settingsControlRow(c, "set-wheel", tr.SetWheelTitle, segStdW == 0, func() {
				settingsSegBar(c, segStdW, []settingsSegOption{
					{key: "wh-opt-zoom", label: tr.WheelOptZoom, active: st.Settings.WheelMode == app.WheelZoom, onTap: func() {
						st.Settings.WheelMode = app.WheelZoom
						st.PersistSettings()
					}},
					{key: "wh-opt-nav", label: tr.WheelOptNav, active: st.Settings.WheelMode == app.WheelNavigate, onTap: func() {
						st.Settings.WheelMode = app.WheelNavigate
						st.PersistSettings()
					}},
				})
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
		})
	})
}

func (a *AppUI) buildSettingsExportPane(c *myui.Context) {
	st := a.State
	tr := a.tr()
	incContrast := a.effectiveIncreaseContrast()

	// Card 1: Export Preferences (Spacious 2-row format chip selector + Lossy Quality)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecExportPref)
		settingsGroup(c, "set-grp-export", incContrast, func() {
			type exportFmtOpt struct {
				ext   string
				label string
			}
			rows := [][]exportFmtOpt{
				{
					{"auto", tr.ExportFmtAuto},
					{".png", "PNG"},
					{".jpg", "JPEG"},
					{".webp", "WebP"},
				},
				{
					{".avif", "AVIF"},
					{".jxl", "JXL"},
					{".heic", "HEIC"},
				},
			}

			settingsControlRow(c, "set-expfmt", tr.SetExportFmtTitle, true, func() {
				myui.Column(c.Key("set-expfmt-grid")).FillWidth().Gap(6).Children(func() {
					const colsPerRow = 4
					for ri, rowOpts := range rows {
						myui.Row(c.Key(fmt.Sprintf("set-expfmt-row-%d", ri))).FillWidth().Gap(6).Children(func() {
							for _, opt := range rowOpts {
								opt := opt
								active := st.Settings.ExportFormat == opt.ext
								chip := myui.Box(c.Key("ef-"+opt.ext)).
									Grow(1).Basis(0).MinWidth(0).
									Height(30).Padding(0, 8).Center().
									Radius(7).
									Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
									Cursor(myui.CursorPointer).
									Label(opt.label)
								hov := chip.Hovered()
								fg := ColorTextSecondary
								weight := 500
								if active {
									chip.Background(myui.RGBA(255, 255, 255, 0.145))
									if incContrast {
										chip.Border(1.5, ColorAccentCyan)
									} else {
										chip.Border(1, ColorAccentBorder)
									}
									fg = ColorTextPrimary
									weight = 600
								} else if hov {
									chip.Background(myui.RGBA(255, 255, 255, 0.065)).Border(1, myui.RGBA(255, 255, 255, 0.13))
									fg = ColorTextPrimary
								} else {
									chip.Background(ColorMatteTrackBg).Border(1, myui.RGBA(255, 255, 255, 0.075))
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

	a.updateMu.Lock()
	checking := a.updateChecking
	checked := a.updateChecked
	upInfo := a.updateInfo
	upErr := a.updateErr
	a.updateMu.Unlock()

	// Card 1: Brand Identity + Inline Manual Update Row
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
					myui.Box(c).Padding(2, 8).Radius(6).
						Background(myui.RGBA(255, 255, 255, 0.08)).
						Border(1, myui.RGBA(255, 255, 255, 0.11)).
						Shrink(0).Children(func() {
						myui.Text(c, app.VersionTag).FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextSecondary).NoWrap().Shrink(0)
					})
				})
				myui.Text(c, tr.AboutDesc).FontSize(12.5).LineHeight(1.35).TextColor(ColorTextSecondary)
			})
		})

		settingsDivider(c)

		myui.Row(c.Key("about-update-row")).
			FillWidth().MinHeight(44).Padding(8, settingsRowPadX).Gap(12).AlignItems(myui.Center).
			Children(func() {
				statusTxt := tr.AboutUpdateIdle
				statusCol := ColorTextMuted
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
						statusCol = myui.Hex("#30D158")
					}
				}
				myui.Text(c, statusTxt).Grow(1).MinWidth(0).FontSize(12).LineHeight(1.35).TextColor(statusCol)

				myui.Row(c).Gap(8).AlignItems(myui.Center).Shrink(0).Children(func() {
					if checked && !checking && upInfo.HasUpdate && upInfo.ReleaseURL != "" {
						dlBtn := myui.Row(c.Key("about-open-release-btn")).
							Height(28).Padding(0, 11).Gap(5).Center().Radius(7).
							Cursor(myui.CursorPointer).Shrink(0).
							Label(tr.AboutOpenReleaseBtn)
						StyleSubtleBtn(dlBtn, 7, true, dlBtn.Hovered())
						dlBtn.Children(func() {
							myui.Text(c, tr.AboutOpenReleaseBtn).FontSize(12).FontWeight(600).TextColor(ColorAccentBright).NoWrap().Shrink(0)
						})
						if dlBtn.Clicked() {
							if err := platform.OpenExternalURL(upInfo.ReleaseURL); err != nil {
								c.WriteClipboard(upInfo.ReleaseURL)
								c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, upInfo.ReleaseURL))
							}
						}
					}

					checkBtn := settingsInlineBtn(c, "about-check-update-btn", nil, tr.AboutCheckUpdateBtn, 28)
					if checking {
						checkBtn.Opacity(0.55)
					}
					if !checking && checkBtn.Clicked() {
						a.startManualUpdateCheck()
					}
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
						c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, "aicsiy "+app.VersionTag))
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
	a.updateMu.Lock()
	if a.updateChecking {
		a.updateMu.Unlock()
		return
	}
	a.updateChecking = true
	a.updateErr = ""
	a.updateMu.Unlock()

	go func() {
		info, err := platform.CheckLatestRelease(context.Background(), app.Version)
		a.updateMu.Lock()
		a.updateChecking = false
		a.updateChecked = true
		if err != nil {
			a.updateErr = err.Error()
		} else {
			a.updateErr = ""
			a.updateInfo = info
		}
		a.updateMu.Unlock()
		if a.State != nil && a.State.Host != nil {
			a.State.Host.Update(func() {})
		}
	}()
}

func settingsSectionLabel(c *myui.Context, title string) {
	myui.Text(c, title).Padding(0, 0, 0, 14).FontSize(12).FontWeight(600).TextColor(ColorTextSecondary).NoWrap()
}

// settingsGroup implements authentic Windows 11 Fluent 2 SettingsCard container:
// subtle raised neutral layer fill with 1px top-lit elevation rim.
func settingsGroup(c *myui.Context, key string, increaseContrast bool, content func()) {
	borderCol := ColorSettingsCardBorder
	if increaseContrast {
		borderCol = myui.RGBA(255, 255, 255, 0.26)
	}
	section := myui.Column(c.Key(key)).
		FillWidth().
		Radius(RadiusControl).
		Clip().
		Background(ColorSettingsCardBg).
		Border(1, borderCol).
		InsetShadow(0, 1, 0, 0, myui.RGBA(255, 255, 255, 0.04))
	section.Children(content)
}

// settingsDivider draws a quiet 1px hairline row separator aligned cleanly to row text.
func settingsDivider(c *myui.Context) {
	myui.Box(c).FillWidth().Padding(0, settingsDividerInset).Shrink(0).Children(func() {
		myui.Box(c).FillWidth().Height(1).Background(myui.RGBA(255, 255, 255, 0.048))
	})
}

func settingsControlRow(c *myui.Context, key, title string, stacked bool, control func()) {
	container := myui.Row
	gap, align := float32(14), myui.Center
	padTop, padBottom := float32(6), float32(6)
	if stacked {
		container = myui.Column
		gap, align = 8, myui.Start
		padTop, padBottom = 10, 12
	}
	container(c.Key(key)).FillWidth().MinHeight(42).Padding(padTop, settingsRowPadX, padBottom, settingsRowPadX).Gap(gap).AlignItems(align).Children(func() {
		label := myui.Text(c, title).MinWidth(0).FontSize(13).FontWeight(500).TextColor(ColorTextPrimary)
		if !stacked {
			label.Grow(1)
		}
		control()
	})
}

func settingsControlRowSub(c *myui.Context, key, title, subtitle string, stacked bool, control func()) {
	container := myui.Row
	gap, align := float32(14), myui.Center
	padTop, padBottom := float32(9), float32(9)
	if stacked {
		container = myui.Column
		gap, align = 8, myui.Start
		padTop, padBottom = 10, 12
	}
	container(c.Key(key)).FillWidth().MinHeight(48).Padding(padTop, settingsRowPadX, padBottom, settingsRowPadX).Gap(gap).AlignItems(align).Children(func() {
		textCol := myui.Column(c).MinWidth(0).Gap(2)
		if !stacked {
			textCol.Grow(1)
		}
		textCol.Children(func() {
			myui.Text(c, title).MinWidth(0).FontSize(13).FontWeight(500).TextColor(ColorTextPrimary)
			if subtitle != "" {
				myui.Text(c, subtitle).MinWidth(0).FontSize(11.5).TextColor(ColorTextMuted)
			}
		})
		control()
	})
}

// settingsSegBar renders an Apple macOS-style segmented control with strict concentric radii,
// subtle fading inter-segment hairlines, and a smooth spring-animated sliding active thumb.
func settingsSegBar(c *myui.Context, trackW float32, opts []settingsSegOption) {
	trackKey := "seg-track"
	if len(opts) > 0 {
		trackKey = "seg-track-" + opts[0].key
	}
	pad := settingsSegTrackPad
	gap := float32(3)
	padX := float32(8)
	if len(opts) >= 5 {
		padX = 6
		gap = 2
	}
	if trackW > 0 && trackW < settingsSegStdWidth {
		padX = 4
		gap = 2
	}

	track := myui.Row(c.Key(trackKey)).
		Padding(pad).Gap(gap).
		AlignItems(myui.Center).
		Radius(settingsSegTrackRad)
	if trackW > 0 {
		track.Width(trackW).Shrink(0)
	} else {
		track.FillWidth()
	}

	activeIdx := -1
	for i, opt := range opts {
		if opt.active {
			activeIdx = i
			break
		}
	}

	segElems := make([]myui.Element, len(opts))
	track.Children(func() {
		for i, opt := range opts {
			b := myui.Box(c.Key(opt.key)).
				Grow(1).Basis(0).
				Height(26).Padding(0, padX).Center().
				Radius(settingsSegThumbRad).
				Transition(myui.ElementTransition{Duration: 90 * time.Millisecond, Colors: true}).
				Label(opt.label).Cursor(myui.CursorPointer)
			hov := !opt.active && b.Hovered()
			if hov {
				b.Background(myui.RGBA(255, 255, 255, 0.055))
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

	n := len(opts)
	var targetXNorm, targetWNorm float32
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
			targetXNorm = clamp32F((activeLB.X-(trackLB.X+pad))/innerW, 0, 1)
			targetWNorm = clamp32F(activeLB.W/innerW, 0, 1)
		}
	}

	spring := myui.Animation{Spring: myui.SpringOptions{Duration: 210 * time.Millisecond, Bounce: 0.06}}
	var animXNorm, animWNorm float32
	if activeIdx >= 0 {
		animXNorm = track.AnimateTo("seg-thumb-x", targetXNorm, spring)
		animWNorm = track.AnimateTo("seg-thumb-w", targetWNorm, spring)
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
		p.Stroke(r, myui.RGBA(255, 255, 255, 0.075), settingsSegTrackRad, 1)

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
					p.Fill(myui.Rect{X: dx - 0.5, Y: innerY + 6, W: 1, H: max(innerH-12, 2)}, myui.RGBA(255, 255, 255, 0.09*fade), 0.5)
				}
			}

			thumbRect := myui.Rect{X: tx, Y: innerY, W: tw, H: innerH}
			p.Fill(thumbRect, ColorActiveNeutralBg, settingsSegThumbRad)
			p.Stroke(thumbRect, ColorActiveNeutralBorder, settingsSegThumbRad, 1)
		}
	})
}

var settingsSliderResetHold sync.Map

func (a *AppUI) settingsSliderRow(c *myui.Context, rowKey, sliderKey, title string, val *float64, minV, maxV, resetV float64, fmtReadout func(float64) string, onChange func(float64)) {
	prev := *val
	myui.Row(c.Key(rowKey)).FillWidth().Height(42).Padding(0, settingsRowPadX).Gap(14).AlignItems(myui.Center).Children(func() {
		myui.Row(c).MinWidth(96).Shrink(0).AlignItems(myui.Center).Children(func() {
			myui.Text(c, title).FontSize(13).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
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
		targetKnobR := float32(7.5)
		if hot {
			targetKnobR = 8.25
		}
		knobR := sl.AnimateTo("knob-r", targetKnobR, myui.Animation{Duration: 110 * time.Millisecond})
		sl.Draw(func(p *myui.Painter, r myui.Rect) {
			midY := r.Y + r.H*0.46
			tw := max(r.W-2*trackPad, 1)
			tx := r.X + trackPad
			const trackH = float32(4)
			const trackR = trackH * 0.5

			// Recessed macOS slider track
			trackRect := myui.Rect{X: tx, Y: midY - trackR, W: tw, H: trackH}
			p.Fill(trackRect, myui.RGBA(255, 255, 255, 0.14), trackR)
			p.Stroke(trackRect, myui.RGBA(255, 255, 255, 0.06), trackR, 0.75)

			span := max(maxV-minV, 1)
			t := float32(clampF64((cur-minV)/span, 0, 1))
			kx := tx + t*tw

			// Subtle macOS default/zero detent tick mark (on-track notch + below-track pip)
			if resetV >= minV && resetV <= maxV {
				resetT := float32(clampF64((resetV-minV)/span, 0, 1))
				dx := tx + resetT*tw
				atDefault := math.Abs(cur-resetV) <= 0.5
				pipAlpha := float32(0.28)
				if atDefault {
					pipAlpha = 0.46
				}
				p.Fill(myui.Rect{X: dx - 0.75, Y: midY - 3.0, W: 1.5, H: 6.0}, myui.RGBA(255, 255, 255, 0.24), 0.75)
				p.Fill(myui.Rect{X: dx - 0.75, Y: midY + 9.2, W: 1.5, H: 3.6}, myui.RGBA(255, 255, 255, pipAlpha), 0.75)
			}

			if kx-tx > 0.5 {
				p.Fill(myui.Rect{X: tx, Y: midY - trackR, W: kx - tx, H: trackH}, ColorAccentCyan, trackR)
			}

			// Tactile macOS thumb with soft elevation shadow and ceramic micro-gradient
			knobRect := myui.Rect{X: kx - knobR, Y: midY - knobR, W: knobR * 2, H: knobR * 2}
			p.Shadow(knobRect, knobR, 0, 1.5, 4.5, 0, myui.RGBA(0, 0, 0, 0.40))
			p.Shadow(knobRect, knobR, 0, 0.5, 1.5, 0, myui.RGBA(0, 0, 0, 0.24))
			p.FillGradient(knobRect, myui.LinearGradient{
				Angle: 180,
				From:  myui.Hex("#FFFFFF"),
				To:    myui.Hex("#EBEBED"),
			}, knobR)
			p.Stroke(knobRect, myui.RGBA(0, 0, 0, 0.16), knobR, 0.75)
		})
		readoutCol := ColorTextSecondary
		if hot {
			readoutCol = ColorTextPrimary
		}
		myui.Row(c).Width(42).Shrink(0).Justify(myui.End).AlignItems(myui.Center).Children(func() {
			myui.Text(c, fmtReadout(*val)).
				FontSize(11.5).Font(FontMono).FontFeatures("tnum").TextColor(readoutCol).NoWrap().Shrink(0)
		})
	})
}

func settingsToggleRow(c *myui.Context, key, title string, checked bool, onToggle func()) {
	row := myui.Row(c.Key(key)).
		FillWidth().Height(42).Padding(0, settingsRowPadX).Gap(14).
		AlignItems(myui.Center).
		Transition(myui.ElementTransition{Duration: 90 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Label(title)
	hov := row.Hovered()
	pressed := row.Pressed()
	if hov {
		row.Background(myui.RGBA(255, 255, 255, 0.038))
	}
	row.Children(func() {
		myui.Text(c, title).Grow(1).MinWidth(0).FontSize(13).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()
		settingsToggleSwitch(c, key+"-switch", checked, hov, pressed)
	})
	if row.Clicked() && onToggle != nil {
		onToggle()
	}
}

func settingsToggleRowSub(c *myui.Context, key, title, subtitle string, checked bool, onToggle func()) {
	row := myui.Row(c.Key(key)).
		FillWidth().MinHeight(48).Padding(8, settingsRowPadX).Gap(14).
		AlignItems(myui.Center).
		Transition(myui.ElementTransition{Duration: 90 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Label(title)
	hov := row.Hovered()
	pressed := row.Pressed()
	if hov {
		row.Background(myui.RGBA(255, 255, 255, 0.038))
	}
	row.Children(func() {
		myui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			myui.Text(c, title).FontSize(13).FontWeight(500).TextColor(ColorTextPrimary)
			if subtitle != "" {
				myui.Text(c, subtitle).FontSize(11).LineHeight(1.3).TextColor(ColorTextMuted)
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
		offBg := myui.RGBA(0, 0, 0, 0.14)
		if hov {
			offBg = myui.RGBA(255, 255, 255, 0.05)
		}
		trackCol := offBg.Mix(ColorAccentCyan, colorT)
		p.Fill(r, trackCol, 10)
		offStroke := myui.RGBA(255, 255, 255, 0.54)
		if hov {
			offStroke = myui.RGBA(255, 255, 255, 0.72)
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

		offKnob := myui.RGBA(230, 230, 234, 0.88)
		if hov {
			offKnob = myui.Hex("#FFFFFF")
		}
		knobCol := offKnob.Mix(ColorAccentText, colorT)
		p.Fill(knobRect, knobCol, knobR)
	})
}

func settingsFormatBadge(c *myui.Context, key, ext string) {
	myui.Box(c.Key(key)).
		Height(22).Padding(0, 7).Center().
		Radius(5).
		Background(myui.RGBA(255, 255, 255, 0.065)).
		Border(1, myui.RGBA(255, 255, 255, 0.08)).
		Shrink(0).
		Children(func() {
			myui.Text(c, ext).FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextPrimary).NoWrap().Shrink(0)
		})
}

func settingsInlineBtn(c *myui.Context, key string, ico *myui.SVG, label string, height float32) myui.Element {
	rad := float32(7)
	padX := float32(10)
	fontSize := float32(12)
	if height <= 26 {
		rad = 6
		padX = 9
		fontSize = 11.5
	}
	btn := myui.Row(c.Key(key)).
		Height(height).Padding(0, padX).Gap(5).
		AlignItems(myui.Center).Justify(myui.Center).
		Radius(rad).Shrink(0).
		Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Label(label)
	if btn.Hovered() {
		btn.Background(myui.RGBA(255, 255, 255, 0.13)).Border(1, myui.RGBA(255, 255, 255, 0.15))
	} else {
		btn.Background(myui.RGBA(255, 255, 255, 0.075)).Border(1, myui.RGBA(255, 255, 255, 0.095))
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
		Radius(8).
		Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Label(label)
	if btn.Hovered() {
		btn.Background(myui.RGBA(255, 255, 255, 0.13)).Border(1, myui.RGBA(255, 255, 255, 0.15))
	} else {
		btn.Background(myui.RGBA(255, 255, 255, 0.075)).Border(1, myui.RGBA(255, 255, 255, 0.095))
	}
	btn.Children(func() {
		if ico != nil {
			myui.Icon(c, ico).Size(13, 13).TextColor(ColorTextSecondary).Shrink(0)
		}
		myui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
	})
	return btn
}
