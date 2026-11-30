package ui

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"time"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

type settingsSegOption struct {
	key    string
	label  string
	active bool
	onTap  func()
}

// buildSettingsCenter renders a clean, balanced two-pane Settings modal:
//   - Left navigation rail and right content header share an exact 52px baseline (zero vertical drift)
//   - Clipped rounded preference cards with uniform 46px row rhythm and flush-right controls
//   - Auto-sized segmented pills that never clip CJK or English labels
//   - Consistent slider column alignment with live right-aligned tabular readouts
func (a *AppUI) buildSettingsCenter(c *myui.Context) {
	st := a.State
	tr := a.tr()
	winW, winH := c.Size()
	panelW := clamp32F(winW-56, 600, 728)
	panelH := clamp32F(winH-48, 460, 556)

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("settings-backdrop")).
			Absolute().Fill().
			Center().
			Padding(24).
			Background(myui.RGBA(4, 5, 8, 0.44)).
			Transition(myui.ElementTransition{
				Duration: 130 * time.Millisecond,
				Enter:    &myui.Motion{Opacity: 0},
			}).
			Modal()

		backdrop.Children(func() {
			panelBorder := myui.RGBA(255, 255, 255, 0.12)
			if st.Settings.IncreaseContrast {
				panelBorder = myui.RGBA(255, 255, 255, 0.28)
			}
			panel := myui.Row(c.Key("settings-panel")).
				Width(panelW).Height(panelH).
				Radius(16).Clip().
				Border(1, panelBorder).
				Shadow(0, 24, 60, 0, myui.RGBA(0, 0, 0, 0.46)).
				Transition(myui.ElementTransition{
					Duration: 155 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6, Scale: 0.98, Opacity: 0},
				}).
				Role(myui.RoleDialog).
				Label(tr.SettingsTitle)

			panel.Draw(func(p *myui.Painter, r myui.Rect) {
				a.drawSettingsGlassPanel(p, r, 16)
			})

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside() {
				st.SettingsOpen = false
				return
			}

			panel.Children(func() {
				// 1. Left Navigation Rail (flush full-height, zero margin overflow!)
				rail := myui.Column(c.Key("settings-nav-rail")).
					Width(180).FillHeight().Shrink(0).
					Background(myui.RGBA(6, 8, 13, 0.22))
				rail.Children(func() {
					// Top title bar aligned strictly to the 52px right-pane header
					myui.Row(c.Key("settings-rail-hdr")).
						FillWidth().Height(52).Padding(0, 16).Gap(9).
						AlignItems(myui.Center).Shrink(0).
						Children(func() {
							myui.Box(c).Size(18, 18).Center().Shrink(0).Children(func() {
								myui.Icon(c, IconSettings).Size(14.5, 14.5).TextColor(ColorAccentBright)
							})
							myui.Text(c, tr.SettingsTitle).
								FontSize(13.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
						})

					myui.Box(c).FillWidth().Height(1).Shrink(0).Background(myui.RGBA(255, 255, 255, 0.06))

					// Category list + bottom reset button
					myui.Column(c.Key("settings-rail-list")).
						Grow(1).FillWidth().MinHeight(0).
						Padding(10, 10, 12, 10).Gap(3).
						Children(func() {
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
									FillWidth().Height(36).Padding(0, 11).Gap(10).
									AlignItems(myui.Center).
									Cursor(myui.CursorPointer).
									Label(item.label)
								StyleMattePill(nav, 9, active, nav.Hovered())
								fg := ColorTextSecondary
								icoCol := ColorTextMuted
								if active {
									fg = ColorTextPrimary
									icoCol = ColorAccentBright
								} else if nav.Hovered() {
									fg = ColorTextPrimary
									icoCol = ColorTextPrimary
								}
								nav.Children(func() {
									myui.Box(c).Size(18, 18).Center().Shrink(0).Children(func() {
										myui.Icon(c, item.ico).Size(14.5, 14.5).TextColor(icoCol)
									})
									myui.Text(c, item.label).FontSize(12.5).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
								})
								if nav.Clicked() {
									st.SettingsCat = item.cat
								}
							}

							myui.Spacer(c)

							rstBtn := myui.Row(c.Key("settings-reset-btn")).
								FillWidth().Height(34).Padding(0, 11).Gap(8).
								AlignItems(myui.Center).
								Cursor(myui.CursorPointer).
								Label(tr.SetResetDefaults)
							StyleMattePill(rstBtn, 9, false, rstBtn.Hovered())
							rstCol := ColorTextMuted
							if rstBtn.Hovered() {
								rstCol = ColorTextPrimary
							}
							rstBtn.Children(func() {
								myui.Box(c).Size(18, 18).Center().Shrink(0).Children(func() {
									myui.Icon(c, IconReset).Size(12.5, 12.5).TextColor(rstCol)
								})
								myui.Text(c, tr.SetResetDefaults).FontSize(12).FontWeight(500).TextColor(rstCol).NoWrap().Shrink(0)
							})
							if rstBtn.Clicked() {
								st.Settings = app.DefaultSettings()
								st.ApplySettings()
								st.PersistSettings()
								c.Toast(a.tr().ToastSettingsReset)
							}
						})
				})

				// Crisp vertical separator
				myui.Box(c).Width(1).FillHeight().Shrink(0).Background(myui.RGBA(255, 255, 255, 0.08))

				// 2. Right Content Column
				bodyCol := myui.Column(c.Key("settings-body-col")).Grow(1).FillHeight().MinWidth(0).MinHeight(0)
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

					// Symmetric 52px header matching settings-rail-hdr
					myui.Row(c.Key("settings-hdr")).
						FillWidth().Height(52).Padding(0, 18, 0, 24).
						AlignItems(myui.Center).Shrink(0).
						Children(func() {
							myui.Text(c, activeTitle).Grow(1).FontSize(15.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap()

							closeBtn := myui.Box(c.Key("settings-close-btn")).
								Size(28, 28).Center().Radius(8).
								Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
								Cursor(myui.CursorPointer).
								Tooltip(tr.WinClose + " (Esc)").
								Label(tr.WinClose)
							closeCol := ColorTextMuted
							if closeBtn.Hovered() {
								closeBtn.Background(myui.RGBA(255, 255, 255, 0.10))
								closeCol = ColorTextPrimary
							}
							closeBtn.Children(func() {
								myui.Icon(c, IconWinClose).Size(11.5, 11.5).TextColor(closeCol)
							})
							if closeBtn.Clicked() {
								st.SettingsOpen = false
							}
						})

					myui.Box(c).FillWidth().Height(1).Shrink(0).Background(myui.RGBA(255, 255, 255, 0.06))

					myui.Scroll(c.Key("settings-scroll")).Grow(1).Shrink(1).MinHeight(0).FillWidth().Children(func() {
						myui.Column(c.Key(fmt.Sprintf("set-cat-%d", st.SettingsCat))).
							FillWidth().Padding(14, 24, 18, 24).Gap(14).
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

	// Section 1: General (Language + Always On Top)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecGeneral)
		settingsGroup(c, "set-grp-app", func() {
			settingsInlineRow(c, "set-lang", tr.SetLangTitle, func() {
				settingsSegBar(c, false, false, []settingsSegOption{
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

	// Section 2: Liquid Glass
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetGlassTitle)
		settingsGroup(c, "set-liquid-glass-card", func() {
			glassDisabled := st.Settings.ReduceTransparency
			settingsInlineRow(c, "set-glass", tr.SetGlassModeTitle, func() {
				settingsSegBar(c, false, glassDisabled, []settingsSegOption{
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
				settingsSliderRow(c, "set-glass-tint", "set-glass-tint-slider", tr.SetGlassTintSlider, &tintVal, 0, 100, 24, func(v float64) string {
					return fmt.Sprintf("%d%%", int(math.Round(clampF64(v, 0, 100))))
				})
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

	// Section 3: Canvas Backdrop
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecBackdrop)
		settingsGroup(c, "set-bg", func() {
			settingsInlineRow(c, "set-bg-row", tr.SetBgTitle, func() {
				settingsSegBar(c, false, false, []settingsSegOption{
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
				settingsSliderRow(c, "set-acrylic-opacity", "set-acrylic-opacity-slider", tr.SetAcrylicOpacityTitle, &acrVal, 0, 85, 22, func(v float64) string {
					return fmt.Sprintf("%d%%", int(math.Round(clampF64(v, 0, 85))))
				})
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

	settingsGroup(c, "set-grp-nav", func() {
		settingsInlineRow(c, "set-open-target", tr.SetOpenTargetTitle, func() {
			settingsSegBar(c, false, false, []settingsSegOption{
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
			settingsSegBar(c, false, false, []settingsSegOption{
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
			settingsSegBar(c, false, false, []settingsSegOption{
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

	if runtime.GOOS == "windows" && st.Host != nil {
		assoc := st.Host.IsFileAssociated()
		myui.Column(c).FillWidth().Gap(7).Children(func() {
			settingsSectionLabel(c, tr.SetSecSystem)
			settingsGroup(c, "set-grp-win", func() {
				settingsInlineRow(c, "set-win-assoc", tr.SetWinAssocTitle, func() {
					btnLbl := tr.BtnRegisterAssoc
					if assoc {
						btnLbl = tr.BtnUnregisterAssoc
					}
					btn := settingsNeutralBtn(c, "btn-win-assoc", nil, btnLbl, 30)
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

	settingsGroup(c, "set-grp-export", func() {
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
		settingsInlineRow(c, "set-expfmt", tr.SetExportFmtTitle, func() {
			settingsSegBar(c, false, false, opts)
		})

		settingsDivider(c)

		qf := float64(st.Settings.JPEGQuality)
		prevQ := st.Settings.JPEGQuality
		settingsSliderRow(c, "set-jpegq", "set-jpegq-slider", tr.SetJpegQualTitle, &qf, 60, 100, 92, func(v float64) string {
			return fmt.Sprintf("%d%%", int(math.Round(clampF64(v, 60, 100))))
		})
		newQ := int(math.Round(clampF64(qf, 60, 100)))
		if newQ != prevQ {
			st.Settings.JPEGQuality = newQ
			st.PersistSettings()
		}
	})
}

func (a *AppUI) buildSettingsShortcutsPane(c *myui.Context) {
	tr := a.tr()
	cmd := strings.TrimSuffix(cmdKeySymbol(), "+")
	joinCmd := func(k string) string {
		if cmd == "⌘" {
			return "⌘" + k
		}
		return cmd + "+" + k
	}

	type scRow struct {
		label string
		keys  []string
	}

	viewShortcuts := []scRow{
		{tr.SetScBrowse, []string{"←", "→"}},
		{tr.SetScZoomStep, []string{"0", "1"}},
		{tr.HintPureCanvas, []string{"Tab"}},
		{tr.MenuFullscreen, []string{"F11"}},
		{tr.MenuInspector, []string{"I"}},
		{tr.MenuFilmstrip, []string{"T"}},
		{tr.Pin, []string{"P"}},
		{tr.SetPixelTitle, []string{"Z"}},
		{tr.MenuBackdrop, []string{"B"}},
	}
	editAndSysShortcuts := []scRow{
		{tr.HintQuickEdit, []string{"E"}},
		{tr.CropTool, []string{"C"}},
		{tr.AnnotateTool, []string{"A"}},
		{tr.HoldOriginal, []string{"\\"}},
		{tr.SetScRotate, []string{"R", "Shift+R"}},
		{tr.Undo + " / " + tr.Redo, []string{joinCmd("Z"), joinCmd("Y")}},
		{tr.SaveActionBtn, []string{joinCmd("S")}},
		{tr.MenuCopyImage + " / " + tr.PasteBtn, []string{joinCmd("C"), joinCmd("V")}},
		{tr.MenuNewWindow, []string{joinCmd("N")}},
		{tr.HintCommands, []string{joinCmd("K")}},
		{tr.SettingsTitle, []string{joinCmd(",")}},
	}

	renderShortcutCard := func(cardKey string, rows []scRow) {
		settingsGroup(c, cardKey, func() {
			for i, rw := range rows {
				if i > 0 {
					settingsDivider(c)
				}
				myui.Row(c.Key(fmt.Sprintf("%s-%d", cardKey, i))).
					FillWidth().Height(38).Padding(0, 16).Gap(12).
					AlignItems(myui.Center).
					Children(func() {
						myui.Text(c, rw.label).Grow(1).MinWidth(0).FontSize(12.5).TextColor(ColorTextPrimary).SingleLine().TruncateMiddle()
						myui.Row(c).Gap(5).AlignItems(myui.Center).Shrink(0).Children(func() {
							for _, k := range rw.keys {
								settingsKeyCap(c, k)
							}
						})
					})
			}
		})
	}

	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.CatViewing)
		renderShortcutCard("set-sc-view", viewShortcuts)
	})

	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.HintQuickEdit)
		renderShortcutCard("set-sc-edit", editAndSysShortcuts)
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

	// 1. Identity Card
	settingsGroup(c, "about-hero-card", func() {
		myui.Row(c).FillWidth().Padding(14, 16).Gap(14).AlignItems(myui.Center).Children(func() {
			if brandIconBitmap != nil {
				myui.Image(c, brandIconBitmap).Size(46, 46).Radius(11).Shrink(0)
			}
			myui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				myui.Row(c).FillWidth().Gap(8).AlignItems(myui.Center).Children(func() {
					myui.Text(c, "aicsiy").FontSize(16.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
					myui.Box(c).Padding(1, 6).Radius(5).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Shrink(0).Children(func() {
						myui.Text(c, app.VersionTag).FontSize(11).Font("monospace").TextColor(ColorAccentBright).NoWrap().Shrink(0)
					})
				})
				myui.Text(c, tr.AboutDesc).FontSize(12).TextColor(myui.Hex("#94A3B8")).SingleLine()
			})
		})
	})

	// 2. Factual Specification Card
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
				FillWidth().MinHeight(40).Padding(8, 16).Gap(14).
				AlignItems(myui.Center).
				Children(func() {
					myui.Text(c, rw.label).Width(84).Shrink(0).FontSize(12).TextColor(ColorTextMuted).NoWrap()
					tv := myui.Text(c, rw.val).Grow(1).MinWidth(0).FontSize(12).TextColor(myui.Hex("#E2E8F0")).SingleLine().TruncateMiddle()
					if rw.mono {
						tv.Font("monospace")
					}
				})
		}
	})

	// 3. Action Buttons
	myui.Row(c.Key("about-actions-row")).FillWidth().Gap(10).Children(func() {
		copyBtn := settingsNeutralBtn(c, "about-copy-ver-btn", IconCopy, tr.AboutCopyVerBtn, 34)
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
			cfgBtn := settingsNeutralBtn(c, "about-open-cfg-btn", IconFolder, tr.AboutOpenCfgBtn, 34)
			cfgBtn.Grow(1)
			if cfgBtn.Clicked() {
				st.Host.ShowInFolder(cfgPath)
			}
		}
	})
}

func settingsSectionLabel(c *myui.Context, title string) {
	myui.Text(c, title).Padding(0, 0, 0, 2).FontSize(11.5).FontWeight(600).TextColor(ColorTextMuted).NoWrap()
}

func settingsGroup(c *myui.Context, key string, content func()) {
	card := myui.Column(c.Key(key)).FillWidth().Clip()
	StyleSettingsCard(card, 12)
	card.Children(content)
}

func settingsDivider(c *myui.Context) {
	myui.Box(c).FillWidth().Padding(0, 16).Children(func() {
		myui.Box(c).FillWidth().Height(1).Background(ColorSettingsDivider)
	})
}

func settingsKeyCap(c *myui.Context, label string) {
	myui.Box(c).
		MinWidth(24).Height(22).Padding(0, 7).Center().
		Radius(5).
		Background(ColorKeyCapBg).
		Border(1, ColorKeyCapBorder).
		Shrink(0).
		Children(func() {
			myui.Text(c, label).FontSize(10.5).Font("monospace").FontFeatures("tnum").TextColor(ColorTextSecondary).NoWrap().Shrink(0)
		})
}

func settingsInlineRow(c *myui.Context, key, title string, control func()) {
	myui.Row(c.Key(key)).
		FillWidth().MinHeight(42).Padding(6, 16).Gap(14).
		AlignItems(myui.Center).
		Children(func() {
			myui.Text(c, title).Grow(1).MinWidth(0).FontSize(12.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()
			control()
		})
}

func settingsSegBar(c *myui.Context, fullWidth bool, disabled bool, opts []settingsSegOption) {
	track := myui.Row(c).Padding(3).Gap(2)
	StyleSegmentedTrack(track, 9)
	if fullWidth {
		track.FillWidth()
	} else {
		track.Shrink(0)
	}
	if disabled {
		track.Opacity(0.42)
	}
	track.Children(func() {
		for _, opt := range opts {
			opt := opt
			act := !disabled && opt.active
			b := myui.Box(c.Key(opt.key)).
				Height(26).Padding(0, 11).Center().
				Label(opt.label)
			if fullWidth {
				b.Grow(1)
			} else {
				b.MinWidth(52).Shrink(0)
			}
			if !disabled {
				b.Cursor(myui.CursorPointer)
			}
			StyleMattePill(b, 7, act, !disabled && b.Hovered())
			fg := ColorTextSecondary
			if act {
				fg = ColorTextPrimary
			} else if !disabled && b.Hovered() {
				fg = ColorTextPrimary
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

func settingsSliderRow(c *myui.Context, rowKey, sliderKey, title string, val *float64, minV, maxV, resetV float64, fmtReadout func(float64) string) {
	myui.Row(c.Key(rowKey)).FillWidth().Height(42).Padding(0, 16).Gap(14).AlignItems(myui.Center).Children(func() {
		myui.Row(c).MinWidth(96).Shrink(0).AlignItems(myui.Center).Children(func() {
			myui.Text(c, title).FontSize(12.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
		})
		sl := myui.SliderBase(c.Key(sliderKey), val, minV, maxV).
			Grow(1).Height(24).Padding(0, 7).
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
		hot := sl.Hovered() || sl.Pressed()
		sl.Draw(func(p *myui.Painter, r myui.Rect) {
			midY := r.Y + r.H*0.5
			pad := float32(7)
			tw := max(r.W-2*pad, 1)
			tx := r.X + pad
			p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: tw, H: 3}, myui.RGBA(255, 255, 255, 0.16), 1.5)
			span := max(maxV-minV, 1)
			t := float32(clampF64((cur-minV)/span, 0, 1))
			kx := tx + t*tw
			if kx-tx > 0.5 {
				p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: kx - tx, H: 3}, ColorAccentCyan, 1.5)
			}
			knobR := float32(6.0)
			if hot {
				knobR = 7.0
			}
			knobRect := myui.Rect{X: kx - knobR, Y: midY - knobR, W: knobR * 2, H: knobR * 2}
			p.Fill(knobRect, ColorTextPrimary, knobR)
			p.Stroke(knobRect, myui.RGBA(0, 0, 0, 0.35), knobR, 1)
		})
		myui.Row(c).Width(42).Shrink(0).Justify(myui.End).AlignItems(myui.Center).Children(func() {
			myui.Text(c, fmtReadout(*val)).
				FontSize(11.5).Font("monospace").FontFeatures("tnum").TextColor(ColorAccentBright).NoWrap().Shrink(0)
		})
	})
}

func settingsToggleRow(c *myui.Context, key, title string, checked bool, onToggle func()) {
	row := myui.Row(c.Key(key)).
		FillWidth().Height(42).Padding(0, 16).Gap(14).
		AlignItems(myui.Center).
		Cursor(myui.CursorPointer).
		Label(title)
	if row.Hovered() {
		row.Background(myui.RGBA(255, 255, 255, 0.04))
	}
	row.Children(func() {
		myui.Text(c, title).Grow(1).MinWidth(0).FontSize(12.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()

		sw := myui.Box(c.Key(key + "-switch")).Size(38, 22).Radius(11).Shrink(0)
		targetT := float32(0.0)
		if checked {
			targetT = 1.0
		}
		knobT := sw.Animate("knob", targetT, 130*time.Millisecond)
		sw.Draw(func(p *myui.Painter, r myui.Rect) {
			trackCol := myui.RGBA(255, 255, 255, 0.16).Mix(ColorAccentCyan, knobT)
			knobX := r.X + 2 + knobT*(r.W-22)
			p.Fill(r, trackCol, 11)
			knobRect := myui.Rect{X: knobX, Y: r.Y + 2, W: 18, H: 18}
			p.Fill(knobRect, ColorTextPrimary, 9)
			p.Stroke(knobRect, myui.RGBA(0, 0, 0, 0.25), 9, 1)
		})
	})
	if row.Clicked() && onToggle != nil {
		onToggle()
	}
}

func settingsNeutralBtn(c *myui.Context, key string, ico *myui.SVG, label string, height float32) myui.Element {
	btn := myui.Row(c.Key(key)).
		Height(height).Padding(0, 13).Gap(7).
		AlignItems(myui.Center).Justify(myui.Center).
		Cursor(myui.CursorPointer).
		Label(label)
	StyleSubtleBtn(btn, 9, false, btn.Hovered())
	btn.Children(func() {
		if ico != nil {
			myui.Icon(c, ico).Size(12.5, 12.5).TextColor(ColorTextSecondary).Shrink(0)
		}
		myui.Text(c, label).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
	})
	return btn
}
