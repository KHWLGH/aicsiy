package ui

import (
	"fmt"
	"math"
	"runtime"
	"time"

	"aicsiy/internal/app"

	"github.com/egoist/mygo/plugins/glass"
	myui "github.com/egoist/mygo/ui"
)

type settingsSegOption struct {
	key    string
	label  string
	active bool
	onTap  func()
}

// buildSettingsCenter renders a calm, restrained native macOS / Linear style Settings window:
// neutral deep graphite surface, monochrome sidebar navigation, flat single-hairline form groups,
// borderless recessed segmented controls, and restrained accent color strictly on active toggles.
func (a *AppUI) buildSettingsCenter(c *myui.Context) {
	st := a.State
	tr := a.tr()

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("settings-backdrop")).
			Absolute().Fill().
			Center().
			Padding(28).
			Background(myui.RGBA(4, 5, 8, 0.56)).
			Transition(myui.ElementTransition{
				Duration: 130 * time.Millisecond,
				Enter:    &myui.Motion{Opacity: 0},
			}).
			Modal()

		backdrop.Children(func() {
			panelBorder := myui.RGBA(255, 255, 255, 0.10)
			if st.Settings.IncreaseContrast {
				panelBorder = myui.RGBA(255, 255, 255, 0.26)
			}
			panel := myui.Row(c.Key("settings-panel")).
				Width(652).Height(468).
				Radius(14).Clip().
				Border(1, panelBorder).
				Shadow(0, 22, 54, 0, myui.RGBA(0, 0, 0, 0.52)).
				Transition(myui.ElementTransition{
					Duration: 150 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6, Scale: 0.98, Opacity: 0},
				}).
				Role(myui.RoleDialog).
				Label(tr.SettingsTitle)
			if !a.hasOSAcrylic && !st.Settings.ReduceTransparency {
				panel.Material(glass.Blur{Radius: 28})
			}

			reduceTrans := st.Settings.ReduceTransparency
			panel.Draw(func(p *myui.Painter, r myui.Rect) {
				bgAlpha := float32(0.96)
				if reduceTrans {
					bgAlpha = 1.0
				}
				p.Fill(r, myui.RGBA(24, 26, 32, bgAlpha), 14)
			})

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside() {
				st.SettingsOpen = false
				return
			}

			panel.Children(func() {
				// 1. Quiet monochrome left sidebar navigation
				rail := myui.Column(c.Key("settings-nav-rail")).
					Width(160).FillHeight().Shrink(0).
					Padding(16, 10, 14, 10).Gap(2).
					Background(myui.RGBA(0, 0, 0, 0.18))
				rail.Children(func() {
					myui.Box(c).Height(4).FillWidth()

					cats := []struct {
						cat   app.SettingsCat
						key   string
						ico   *myui.SVG
						label string
					}{
						{app.SettingsAppearance, "cat-app", IconGlobe, tr.CatAppearance},
						{app.SettingsViewing, "cat-view", IconFilmstrip, tr.CatViewing},
						{app.SettingsExport, "cat-exp", IconSliders, tr.CatExport},
						{app.SettingsShortcuts, "cat-sc", IconSearch, tr.CatShortcuts},
						{app.SettingsAbout, "cat-about", IconInfo, tr.CatAbout},
					}

					for _, item := range cats {
						item := item
						active := st.SettingsCat == item.cat
						nav := myui.Row(c.Key(item.key)).
							FillWidth().Height(32).Padding(0, 10).Gap(9).
							AlignItems(myui.Center).Radius(8).
							Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
							Cursor(myui.CursorPointer).
							Label(item.label)
						fg := myui.Hex("#8E96A4")
						icoCol := myui.Hex("#8E96A4")
						if active {
							nav.Background(myui.RGBA(255, 255, 255, 0.10))
							fg = ColorTextPrimary
							icoCol = ColorTextPrimary
						} else if nav.Hovered() {
							nav.Background(myui.RGBA(255, 255, 255, 0.05))
							fg = myui.Hex("#E2E8F0")
							icoCol = myui.Hex("#CBD5E1")
						}
						nav.Children(func() {
							myui.Icon(c, item.ico).Size(14, 14).TextColor(icoCol).Shrink(0)
							myui.Text(c, item.label).FontSize(12.5).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
						})
						if nav.Clicked() {
							st.SettingsCat = item.cat
						}
					}

					myui.Spacer(c)

					rstBtn := myui.Row(c.Key("settings-reset-btn")).
						FillWidth().Height(28).Padding(0, 10).Gap(7).
						AlignItems(myui.Center).Radius(7).
						Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
						Cursor(myui.CursorPointer).
						Label(tr.SetResetDefaults)
					rstCol := myui.Hex("#8E96A4")
					if rstBtn.Hovered() {
						rstBtn.Background(myui.RGBA(255, 255, 255, 0.06))
						rstCol = ColorTextPrimary
					}
					rstBtn.Children(func() {
						myui.Icon(c, IconReset).Size(11.5, 11.5).TextColor(rstCol).Shrink(0)
						myui.Text(c, tr.SetResetDefaults).FontSize(11.5).FontWeight(500).TextColor(rstCol).NoWrap().Shrink(0)
					})
					if rstBtn.Clicked() {
						st.Settings = app.DefaultSettings()
						st.ApplySettings()
						st.PersistSettings()
						c.Toast(a.tr().ToastSettingsReset)
					}
				})

				myui.Box(c).Width(1).FillHeight().Shrink(0).Background(myui.RGBA(255, 255, 255, 0.07))

				// 2. Right content column
				bodyCol := myui.Column(c.Key("settings-body-col")).Grow(1).FillHeight().MinHeight(0)
				bodyCol.Children(func() {
					var activeTitle string
					switch st.SettingsCat {
					case app.SettingsViewing:
						activeTitle = tr.CatViewing
					case app.SettingsExport:
						activeTitle = tr.CatExport
					case app.SettingsShortcuts:
						activeTitle = tr.CatShortcuts
					case app.SettingsAbout:
						activeTitle = tr.CatAbout
					default:
						activeTitle = tr.CatAppearance
					}

					myui.Row(c.Key("settings-hdr")).
						FillWidth().Height(46).Padding(12, 20, 4, 24).
						AlignItems(myui.Center).Shrink(0).
						Children(func() {
							myui.Text(c, activeTitle).Grow(1).FontSize(15).FontWeight(600).TextColor(ColorTextPrimary).NoWrap()

							closeBtn := myui.Box(c.Key("settings-close-btn")).
								Size(26, 26).Center().Radius(7).
								Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
								Cursor(myui.CursorPointer).
								Tooltip(tr.WinClose + " (Esc)").
								Label(tr.WinClose)
							closeCol := myui.Hex("#8E96A4")
							if closeBtn.Hovered() {
								closeBtn.Background(myui.RGBA(255, 255, 255, 0.09))
								closeCol = ColorTextPrimary
							}
							closeBtn.Children(func() {
								myui.Icon(c, IconWinClose).Size(11, 11).TextColor(closeCol)
							})
							if closeBtn.Clicked() {
								st.SettingsOpen = false
							}
						})

					myui.Scroll(c.Key("settings-scroll")).Grow(1).Shrink(1).MinHeight(0).FillWidth().Children(func() {
						myui.Column(c.Key(fmt.Sprintf("set-cat-%d", st.SettingsCat))).
							FillWidth().Padding(10, 24, 22, 24).Gap(16).
							Transition(myui.ElementTransition{
								Duration: 110 * time.Millisecond,
								Enter:    &myui.Motion{Y: 4, Opacity: 0},
							}).
							Children(func() {
								switch st.SettingsCat {
								case app.SettingsViewing:
									a.buildSettingsViewingPane(c)
								case app.SettingsExport:
									a.buildSettingsExportPane(c)
								case app.SettingsShortcuts:
									a.buildSettingsShortcutsPane(c)
								case app.SettingsAbout:
									a.buildSettingsAboutPane(c)
								default:
									a.buildSettingsAppearancePane(c)
								}
							})
					})
				})
			})
		})
	})
}

func (a *AppUI) buildSettingsAppearancePane(c *myui.Context) {
	st := a.State
	tr := a.tr()

	// Section 1: General (Language + Pin)
	myui.Column(c).FillWidth().Gap(6).Children(func() {
		settingsSectionLabel(c, tr.SetSecGeneral)
		settingsGroup(c, "set-grp-app", func() {
			settingsInlineRow(c, "set-lang", tr.SetLangTitle, func() {
				settingsSegBar(c, 228, false, []settingsSegOption{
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
			settingsToggleRow(c, "set-pin", tr.SetPinTitle, st.Pinned, func() {
				st.TogglePin()
			})
		})
	})

	// Section 2: Apple Liquid Glass
	myui.Column(c).FillWidth().Gap(6).Children(func() {
		settingsSectionLabel(c, tr.SetGlassTitle)
		settingsGroup(c, "set-liquid-glass-card", func() {
			glassDisabled := st.Settings.ReduceTransparency
			settingsInlineRow(c, "set-glass", tr.SetGlassTitle, func() {
				settingsSegBar(c, 180, glassDisabled, []settingsSegOption{
					{key: "gl-opt-clear", label: tr.GlassClearOpt, active: st.Settings.GlassPreset == app.GlassClear, onTap: func() {
						st.Settings.GlassPreset = app.GlassClear
						st.Settings.GlassTint = 24
						st.Settings.GlassTintCustomized = true
						st.PersistSettings()
					}},
					{key: "gl-opt-tinted", label: tr.GlassTintedOpt, active: st.Settings.GlassPreset == app.GlassTinted, onTap: func() {
						st.Settings.GlassPreset = app.GlassTinted
						st.Settings.GlassTint = 72
						st.Settings.GlassTintCustomized = true
						st.PersistSettings()
					}},
				})
			})

			if !glassDisabled {
				settingsDivider(c)
				tintVal := float64(st.Settings.GlassTint)
				prevTint := st.Settings.GlassTint
				settingsSliderRow(c, "set-glass-tint", "set-glass-tint-slider", tr.SetGlassTintSlider, &tintVal, 0, 100, 24, fmt.Sprintf("%d%%", st.Settings.GlassTint))
				newTint := int(math.Round(clampF64(tintVal, 0, 100)))
				if newTint != prevTint {
					st.Settings.GlassTint = newTint
					st.Settings.GlassTintCustomized = true
					if newTint >= 50 {
						st.Settings.GlassPreset = app.GlassTinted
					} else {
						st.Settings.GlassPreset = app.GlassClear
					}
					st.PersistSettings()
				}
			}

			settingsDivider(c)
			settingsToggleRow(c, "set-reduce-trans", tr.SetReduceTransTitle, st.Settings.ReduceTransparency, func() {
				st.Settings.ReduceTransparency = !st.Settings.ReduceTransparency
				st.PersistSettings()
			})
			settingsDivider(c)
			settingsToggleRow(c, "set-inc-contrast", tr.SetIncContrastTitle, st.Settings.IncreaseContrast, func() {
				st.Settings.IncreaseContrast = !st.Settings.IncreaseContrast
				st.PersistSettings()
			})
		})
	})

	// Section 3: Canvas Backdrop (clean inline segmented selector + nested Acrylic tint slider)
	myui.Column(c).FillWidth().Gap(6).Children(func() {
		settingsSectionLabel(c, tr.SetBgTitle)
		settingsGroup(c, "set-bg", func() {
			settingsInlineRow(c, "set-bg-row", tr.SetBgTitle, func() {
				settingsSegBar(c, 268, false, []settingsSegOption{
					{key: "bg-opt-acrylic", label: tr.BgDarkAcrylic, active: st.BgStyle == app.BgDarkAcrylic, onTap: func() {
						st.SetBgStyle(app.BgDarkAcrylic)
					}},
					{key: "bg-opt-char", label: tr.BgDarkroom, active: st.BgStyle == app.BgDarkroom, onTap: func() {
						st.SetBgStyle(app.BgDarkroom)
					}},
					{key: "bg-opt-blk", label: tr.BgPureBlack, active: st.BgStyle == app.BgPureBlack, onTap: func() {
						st.SetBgStyle(app.BgPureBlack)
					}},
				})
			})

			if st.BgStyle == app.BgDarkAcrylic {
				settingsDivider(c)
				acrVal := float64(st.Settings.AcrylicOpacity)
				prevAcr := st.Settings.AcrylicOpacity
				settingsSliderRow(c, "set-acrylic-opacity", "set-acrylic-opacity-slider", tr.SetAcrylicOpacityTitle, &acrVal, 0, 85, 22, fmt.Sprintf("%d%%", st.Settings.AcrylicOpacity))
				newAcr := int(math.Round(clampF64(acrVal, 0, 85)))
				if newAcr != prevAcr {
					st.Settings.AcrylicOpacity = newAcr
					st.Settings.AcrylicCustomized = true
					st.PersistSettings()
				}
			}
		})
	})
}

func (a *AppUI) buildSettingsViewingPane(c *myui.Context) {
	st := a.State
	tr := a.tr()

	myui.Column(c).FillWidth().Gap(6).Children(func() {
		settingsSectionLabel(c, tr.CatViewing)
		settingsGroup(c, "set-grp-nav", func() {
			settingsInlineRow(c, "set-open-target", tr.SetOpenTargetTitle, func() {
				settingsSegBar(c, 228, false, []settingsSegOption{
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
			settingsInlineRow(c, "set-wheel", tr.SetWheelTitle, func() {
				settingsSegBar(c, 196, false, []settingsSegOption{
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
			settingsInlineRow(c, "set-defzoom", tr.SetDefZoomTitle, func() {
				settingsSegBar(c, 196, false, []settingsSegOption{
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
			settingsToggleRow(c, "set-pixel", tr.SetPixelTitle, st.Settings.Pixelated, func() {
				st.Settings.Pixelated = !st.Settings.Pixelated
				st.Viewport.Pixelated = st.Settings.Pixelated
				st.PersistSettings()
			})
			settingsDivider(c)
			settingsToggleRow(c, "set-filmstrip", tr.SetFilmstripTitle, st.Settings.ShowFilmstrip, func() {
				st.Settings.ShowFilmstrip = !st.Settings.ShowFilmstrip
				st.PersistSettings()
			})
			settingsDivider(c)
			settingsToggleRow(c, "set-minimap", tr.SetMinimapTitle, st.Settings.ShowMinimap, func() {
				st.Settings.ShowMinimap = !st.Settings.ShowMinimap
				st.PersistSettings()
			})
		})
	})

	if runtime.GOOS == "windows" && st.Host != nil {
		assoc := st.Host.IsFileAssociated()
		myui.Column(c).FillWidth().Gap(6).Children(func() {
			settingsSectionLabel(c, tr.SetSecSystem)
			settingsGroup(c, "set-grp-win", func() {
				settingsInlineRow(c, "set-win-assoc", tr.SetWinAssocTitle, func() {
					btnLbl := tr.BtnRegisterAssoc
					if assoc {
						btnLbl = tr.BtnUnregisterAssoc
					}
					btn := settingsNeutralBtn(c, "btn-win-assoc", nil, btnLbl, 28)
					if btn.Clicked() {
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
					}
				})
			})
		})
	}
}

func (a *AppUI) buildSettingsExportPane(c *myui.Context) {
	st := a.State
	tr := a.tr()

	myui.Column(c).FillWidth().Gap(6).Children(func() {
		settingsSectionLabel(c, tr.CatExport)
		settingsGroup(c, "set-grp-export", func() {
			myui.Column(c.Key("set-expfmt")).FillWidth().Padding(11, 14).Gap(8).Children(func() {
				myui.Text(c, tr.SetExportFmtTitle).FontSize(12.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
				fmts := []struct {
					ext   string
					label string
				}{
					{"auto", tr.ExportFmtAuto},
					{".png", "PNG"},
					{".jpg", "JPEG"},
					{".avif", "AVIF"},
					{".jxl", "JXL"},
				}
				opts := make([]settingsSegOption, 0, len(fmts))
				for _, opt := range fmts {
					opt := opt
					opts = append(opts, settingsSegOption{
						key:    "ef-" + opt.ext,
						label:  opt.label,
						active: st.Settings.ExportFormat == opt.ext,
						onTap: func() {
							st.Settings.ExportFormat = opt.ext
							st.PersistSettings()
						},
					})
				}
				settingsSegBar(c, 0, false, opts)
			})

			settingsDivider(c)

			qf := float64(st.Settings.JPEGQuality)
			prevQ := st.Settings.JPEGQuality
			settingsSliderRow(c, "set-jpegq", "set-jpegq-slider", tr.SetJpegQualTitle, &qf, 60, 100, 92, fmt.Sprintf("%d%%", st.Settings.JPEGQuality))
			newQ := int(math.Round(clampF64(qf, 60, 100)))
			if newQ != prevQ {
				st.Settings.JPEGQuality = newQ
				st.PersistSettings()
			}
		})
	})
}

func (a *AppUI) buildSettingsShortcutsPane(c *myui.Context) {
	tr := a.tr()
	cmd := cmdKeySymbol()

	settingsGroup(c, "set-sc-card", func() {
		pairs := [][2]string{
			{"← / →", tr.WheelOptNav},
			{"0 / 1", tr.Fit + " / 1:1"},
			{"Tab / F11", tr.HintPureCanvas + " / " + tr.MenuFullscreen},
			{"I / T / P", tr.MenuInspector + " / " + tr.MenuFilmstrip + " / " + tr.Pin},
			{"E / \\", tr.HintQuickEdit + " / " + tr.HoldOriginal},
			{"R / Shift+R", tr.RotateCW + " / " + tr.RotateCCW},
			{"Z / B", tr.SetPixelTitle + " / " + tr.MenuBackdrop},
			{cmd + "K / " + cmd + ",", tr.HintCommands + " / " + tr.SettingsTitle},
			{cmd + "N", tr.MenuNewWindow},
			{cmd + "C / " + cmd + "V / " + cmd + "S", tr.MenuCopyImage + " / " + tr.PasteBtn + " / " + tr.SaveCopy},
		}
		for i, pr := range pairs {
			if i > 0 {
				settingsDivider(c)
			}
			myui.Row(c).FillWidth().MinHeight(34).Padding(6, 14).Gap(10).AlignItems(myui.Center).Children(func() {
				myui.Text(c, pr[1]).Grow(1).MinWidth(0).FontSize(12).TextColor(myui.Hex("#CBD5E1")).SingleLine().TruncateMiddle()
				myui.Text(c, pr[0]).FontSize(11).Font("monospace").TextColor(myui.Hex("#8E96A4")).NoWrap().Shrink(0)
			})
		}
	})
}

func (a *AppUI) buildSettingsAboutPane(c *myui.Context) {
	st := a.State
	tr := a.tr()

	cfgPath := st.SettingsPath
	if cfgPath == "" {
		cfgPath = app.DefaultSettingsPath()
	}
	runtimeInfo := fmt.Sprintf("%s / %s · %s", runtime.GOOS, runtime.GOARCH, runtime.Version())

	// 1. Clean understated identity lockup (zero glowing badges or buzzwords)
	myui.Row(c.Key("about-hero-card")).FillWidth().Padding(4, 2, 4, 2).Gap(14).AlignItems(myui.Center).Children(func() {
		if brandIconBitmap != nil {
			myui.Image(c, brandIconBitmap).Size(44, 44).Radius(10).Shrink(0)
		}
		myui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			myui.Row(c).FillWidth().Gap(8).AlignItems(myui.Center).Children(func() {
				myui.Text(c, "aicsiy").FontSize(16).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
				myui.Text(c, app.VersionTag).FontSize(12).Font("monospace").TextColor(myui.Hex("#94A3B8")).NoWrap().Shrink(0)
			})
			myui.Text(c, tr.AboutDesc).FontSize(12).TextColor(myui.Hex("#8E96A4")).SingleLine()
		})
	})

	// 2. Clean factual specification group
	settingsGroup(c, "about-specs-card", func() {
		rows := []struct {
			label string
			val   string
			mono  bool
		}{
			{tr.AboutVersionLabel, app.VersionTag, true},
			{tr.AboutEngineLabel, tr.AboutEngineVal, false},
			{tr.AboutArchLabel, runtimeInfo, true},
			{tr.AboutCodecsLabel, tr.AboutCodecsVal, false},
		}
		if cfgPath != "" {
			rows = append(rows, struct {
				label string
				val   string
				mono  bool
			}{tr.AboutConfigLabel, cfgPath, true})
		}
		for i, rw := range rows {
			if i > 0 {
				settingsDivider(c)
			}
			myui.Row(c.Key(fmt.Sprintf("about-spec-%d", i))).
				FillWidth().MinHeight(36).Padding(7, 14).Gap(12).
				AlignItems(myui.Center).
				Children(func() {
					myui.Text(c, rw.label).Width(78).Shrink(0).FontSize(12).TextColor(myui.Hex("#8E96A4")).NoWrap()
					tv := myui.Text(c, rw.val).Grow(1).MinWidth(0).FontSize(12).TextColor(myui.Hex("#E2E8F0")).SingleLine().TruncateMiddle()
					if rw.mono {
						tv.Font("monospace")
					}
				})
		}
	})

	// 3. Understated action buttons
	myui.Row(c.Key("about-actions-row")).FillWidth().Gap(8).Children(func() {
		copyBtn := settingsNeutralBtn(c, "about-copy-ver-btn", IconCopy, tr.AboutCopyVerBtn, 32)
		copyBtn.Grow(1)
		if copyBtn.Clicked() {
			info := fmt.Sprintf("aicsiy %s\n%s: %s\n%s: %s",
				app.VersionTag,
				tr.AboutArchLabel, runtimeInfo,
				tr.AboutEngineLabel, tr.AboutEngineVal)
			c.WriteClipboard(info)
			c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, "aicsiy "+app.VersionTag))
		}

		if cfgPath != "" && st.Host != nil {
			cfgBtn := settingsNeutralBtn(c, "about-open-cfg-btn", IconFolder, tr.AboutOpenCfgBtn, 32)
			cfgBtn.Grow(1)
			if cfgBtn.Clicked() {
				st.Host.ShowInFolder(cfgPath)
			}
		}
	})
}

func settingsSectionLabel(c *myui.Context, title string) {
	myui.Text(c, title).Padding(0, 0, 0, 2).FontSize(11).FontWeight(500).TextColor(myui.Hex("#7E8694")).NoWrap()
}

func settingsGroup(c *myui.Context, key string, content func()) {
	myui.Column(c.Key(key)).
		FillWidth().Radius(10).
		Background(myui.RGBA(255, 255, 255, 0.036)).
		Border(1, myui.RGBA(255, 255, 255, 0.068)).
		Children(content)
}

func settingsDivider(c *myui.Context) {
	myui.Box(c).FillWidth().Padding(0, 14).Children(func() {
		myui.Box(c).FillWidth().Height(1).Background(myui.RGBA(255, 255, 255, 0.055))
	})
}

func settingsInlineRow(c *myui.Context, key, title string, control func()) {
	myui.Row(c.Key(key)).
		FillWidth().MinHeight(42).Padding(7, 14).Gap(10).
		AlignItems(myui.Center).
		Children(func() {
			myui.Text(c, title).Grow(1).MinWidth(0).FontSize(12.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()
			control()
		})
}

func settingsSegBar(c *myui.Context, width float32, disabled bool, opts []settingsSegOption) {
	track := myui.Row(c).Padding(2).Gap(2).Radius(7).Background(myui.RGBA(0, 0, 0, 0.30))
	if width > 0 {
		track.Width(width).Shrink(0)
	} else {
		track.FillWidth()
	}
	if disabled {
		track.Opacity(0.42)
	}
	track.Children(func() {
		for _, opt := range opts {
			opt := opt
			act := !disabled && opt.active
			b := myui.Box(c.Key(opt.key)).
				Grow(1).Height(24).Padding(0, 6).Center().Radius(5.5).
				Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
				Label(opt.label)
			if !disabled {
				b.Cursor(myui.CursorPointer)
			}
			fg := myui.Hex("#94A3B8")
			if act {
				b.Background(myui.Hex("#303440"))
				fg = ColorTextPrimary
			} else if !disabled && b.Hovered() {
				b.Background(myui.RGBA(255, 255, 255, 0.05))
				fg = myui.Hex("#E2E8F0")
			}
			b.Children(func() {
				myui.Text(c, opt.label).FontSize(11.5).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
			})
			if !disabled && b.Clicked() && opt.onTap != nil {
				opt.onTap()
			}
		}
	})
}

func settingsSliderRow(c *myui.Context, rowKey, sliderKey, title string, val *float64, minV, maxV, resetV float64, readout string) {
	myui.Row(c.Key(rowKey)).FillWidth().MinHeight(42).Padding(7, 14).Gap(12).AlignItems(myui.Center).Children(func() {
		myui.Text(c, title).FontSize(12.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
		sl := myui.SliderBase(c.Key(sliderKey), val, minV, maxV).
			Grow(1).Height(22).Padding(0, 6).
			Cursor(myui.CursorPointer).
			Label(title)
		if sl.DoubleClicked() {
			*val = resetV
		}
		step := (maxV - minV) * 0.02
		if step < 1 {
			step = 1
		}
		sl.HandleInput(func(ev myui.InputEvent) bool {
			if ev.Kind == myui.InputScroll {
				if ev.DY > 0 || ev.DX < 0 {
					*val = clampF64(*val-step, minV, maxV)
				} else if ev.DY < 0 || ev.DX > 0 {
					*val = clampF64(*val+step, minV, maxV)
				}
				return true
			}
			return false
		})
		cur := *val
		sl.Draw(func(p *myui.Painter, r myui.Rect) {
			midY := r.Y + r.H/2
			pad := float32(6)
			tw := max(r.W-2*pad, 1)
			tx := r.X + pad
			p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: tw, H: 3}, myui.RGBA(255, 255, 255, 0.14), 1.5)
			span := max(maxV-minV, 1)
			t := float32(clampF64((cur-minV)/span, 0, 1))
			kx := tx + t*tw
			p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: max(kx-tx, 0), H: 3}, myui.Hex("#CBD5E1"), 1.5)
			p.Fill(myui.Rect{X: kx - 6, Y: midY - 6, W: 12, H: 12}, ColorTextPrimary, 6)
		})
		myui.Text(c, readout).
			MinWidth(38).FontSize(11.5).Font("monospace").FontFeatures("tnum").TextColor(myui.Hex("#CBD5E1")).NoWrap().Shrink(0)
	})
}

func settingsToggleRow(c *myui.Context, key, title string, checked bool, onToggle func()) {
	row := myui.Row(c.Key(key)).
		FillWidth().Height(40).Padding(0, 14).Gap(10).
		AlignItems(myui.Center).
		Cursor(myui.CursorPointer).
		Label(title)
	if row.Hovered() {
		row.Background(myui.RGBA(255, 255, 255, 0.03))
	}
	row.Children(func() {
		myui.Text(c, title).Grow(1).MinWidth(0).FontSize(12.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()

		sw := myui.Box(c.Key(key + "-switch")).Size(36, 20).Radius(10)
		targetT := float32(0.0)
		if checked {
			targetT = 1.0
		}
		knobT := sw.Animate("knob", targetT, 130*time.Millisecond)
		sw.Draw(func(p *myui.Painter, r myui.Rect) {
			trackCol := myui.Hex("#2B2F3A").Mix(myui.Hex("#0EA5E9"), knobT)
			knobX := r.X + 2 + knobT*(r.W-20)
			p.Fill(r, trackCol, 10)
			p.Fill(myui.Rect{X: knobX, Y: r.Y + 2, W: 16, H: 16}, myui.RGB(255, 255, 255), 8)
		})
	})
	if row.Clicked() && onToggle != nil {
		onToggle()
	}
}

func settingsNeutralBtn(c *myui.Context, key string, ico *myui.SVG, label string, height float32) myui.Element {
	btn := myui.Row(c.Key(key)).
		Height(height).Padding(0, 12).Gap(7).
		AlignItems(myui.Center).Justify(myui.Center).Radius(8).
		Background(myui.RGBA(255, 255, 255, 0.07)).
		Border(1, myui.RGBA(255, 255, 255, 0.11)).
		Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Label(label)
	if btn.Hovered() {
		btn.Background(myui.RGBA(255, 255, 255, 0.12)).Border(1, myui.RGBA(255, 255, 255, 0.18))
	}
	btn.Children(func() {
		if ico != nil {
			myui.Icon(c, ico).Size(12.5, 12.5).TextColor(myui.Hex("#CBD5E1")).Shrink(0)
		}
		myui.Text(c, label).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
	})
	return btn
}
