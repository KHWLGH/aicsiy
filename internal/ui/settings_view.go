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

const settingsRailWidth = float32(196)

type settingsSegOption struct {
	key    string
	label  string
	active bool
	onTap  func()
}

// buildSettingsCenter renders aicsiy's GNOME libadwaita-inspired Settings window paired with
// a split-material optical surface:
//   - Left AdwNavigationSplitView sidebar (196px): borderless flat HeaderBar, semantic category clusters,
//     and borderless tonal selection pills over translucent refractive Liquid Glass
//   - Right AdwPreferencesPage: flat centered-title HeaderBar with circular close pill, AdwClamp centered
//     column, and borderless .boxed-list elevated cards over luminance-clamped dark velvet (>=9:1 contrast)
func (a *AppUI) buildSettingsCenter(c *myui.Context) {
	st := a.State
	tr := a.tr()
	winW, winH := c.Size()
	panelW := clamp32F(winW-48, 616, 744)
	panelH := clamp32F(winH-40, 480, 608)

	myui.Overlay(c, func() {
		// Gentle ambient focus veil so canvas backdrop & Liquid Glass updates remain clearly visible live!
		backdrop := myui.Column(c.Key("settings-backdrop")).
			Absolute().Fill().
			Center().
			Padding(20).
			Background(myui.RGBA(4, 6, 10, 0.24)).
			Transition(myui.ElementTransition{
				Duration: 125 * time.Millisecond,
				Enter:    &myui.Motion{Opacity: 0},
			}).
			Modal()

		backdrop.Children(func() {
			panel := myui.Row(c.Key("settings-panel")).
				Width(panelW).Height(panelH).
				Radius(16).Clip().
				Shadow(0, 22, 56, 0, myui.RGBA(0, 0, 0, 0.48)).
				Transition(myui.ElementTransition{
					Duration: 150 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6, Scale: 0.985, Opacity: 0},
				}).
				Role(myui.RoleDialog).
				Label(tr.SettingsTitle)

			panel.Draw(func(p *myui.Painter, r myui.Rect) {
				a.drawSettingsGlassPanel(p, r, 16, settingsRailWidth)
			})

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside() {
				st.SettingsOpen = false
				return
			}

			panel.Children(func() {
				// 1. GNOME AdwNavigationSplitView Left Sidebar (borderless headerbar + grouped tonal pills)
				rail := myui.Column(c.Key("settings-nav-rail")).
					Width(settingsRailWidth).FillHeight().Shrink(0)
				rail.Children(func() {
					// Flat borderless HeaderBar with centered "Settings" title
					myui.Row(c.Key("settings-rail-hdr")).
						FillWidth().Height(48).Padding(0, 14).
						Center().Shrink(0).
						DragWindow().
						Children(func() {
							myui.Text(c, tr.SettingsTitle).
								FontSize(13.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
						})

					myui.Column(c.Key("settings-rail-list")).
						Grow(1).FillWidth().MinHeight(0).
						Padding(4, 10, 12, 10).Gap(2).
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
									FillWidth().Height(38).Padding(0, 12).Gap(11).
									AlignItems(myui.Center).
									Radius(9).
									Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
									Cursor(myui.CursorPointer).
									Label(item.label)
								hov := nav.Hovered()
								fg := myui.Hex("#D0D7E2")
								icoCol := myui.Hex("#9AA5B6")
								weight := 500
								if active {
									nav.Background(myui.RGBA(255, 255, 255, 0.135))
									if st.Settings.IncreaseContrast {
										nav.Border(1, myui.RGBA(255, 255, 255, 0.32))
									}
									fg = ColorTextPrimary
									icoCol = ColorTextPrimary
									weight = 600
								} else if hov {
									nav.Background(myui.RGBA(255, 255, 255, 0.065))
									fg = ColorTextPrimary
									icoCol = myui.Hex("#D8E0EC")
								}
								nav.Children(func() {
									myui.Box(c).Size(18, 18).Center().Shrink(0).Children(func() {
										myui.Icon(c, item.ico).Size(15, 15).TextColor(icoCol)
									})
									myui.Text(c, item.label).FontSize(13).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
								})
								if nav.Clicked() {
									st.SettingsCat = item.cat
								}
							}

							// Semantic Cluster 1: Core Preferences
							renderNavItem(navCat{app.SettingsAppearance, "cat-app", IconGlobe, tr.CatAppearance})
							renderNavItem(navCat{app.SettingsViewing, "cat-view", IconFilmstrip, tr.CatViewing})
							renderNavItem(navCat{app.SettingsExport, "cat-exp", IconSliders, tr.CatExport})

							// Subtle GNOME sidebar cluster divider
							myui.Box(c).FillWidth().Padding(6, 10).Shrink(0).Children(func() {
								myui.Box(c).FillWidth().Height(1).Background(myui.RGBA(255, 255, 255, 0.07))
							})

							// Semantic Cluster 2: Reference & About
							renderNavItem(navCat{app.SettingsShortcuts, "cat-sc", IconSearch, tr.CatShortcuts})
							renderNavItem(navCat{app.SettingsAbout, "cat-about", IconInfo, tr.CatAbout})

							myui.Spacer(c)

							// Quiet flat GNOME bottom action button
							rstBtn := myui.Row(c.Key("settings-reset-btn")).
								FillWidth().Height(36).Padding(0, 12).Gap(9).
								AlignItems(myui.Center).
								Radius(9).
								Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
								Cursor(myui.CursorPointer).
								Label(tr.SetResetDefaults)
							rstCol := myui.Hex("#9AA5B6")
							if rstBtn.Hovered() {
								rstBtn.Background(myui.RGBA(255, 255, 255, 0.08))
								rstCol = ColorTextPrimary
							}
							rstBtn.Children(func() {
								myui.Box(c).Size(18, 18).Center().Shrink(0).Children(func() {
									myui.Icon(c, IconReset).Size(13, 13).TextColor(rstCol)
								})
								myui.Text(c, tr.SetResetDefaults).FontSize(12.5).FontWeight(500).TextColor(rstCol).NoWrap().Shrink(0)
							})
							if rstBtn.Clicked() {
								st.Settings = app.DefaultSettings()
								st.ApplySettings()
								st.PersistSettings()
								c.Toast(a.tr().ToastSettingsReset)
							}
						})
				})

				// 2. GNOME AdwPreferencesPage Right Content Pane (centered flat HeaderBar + AdwClamp .boxed-list)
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

					// Flat borderless GNOME HeaderBar: symmetric spacer + centered page title + circular close pill
					myui.Row(c.Key("settings-hdr")).
						FillWidth().Height(48).Padding(0, 14).
						AlignItems(myui.Center).Shrink(0).
						DragWindow().
						Children(func() {
							myui.Box(c).Size(26, 26).Shrink(0)
							myui.Row(c).Grow(1).Center().PassThrough().Children(func() {
								myui.Text(c, activeTitle).FontSize(14).FontWeight(600).TextColor(ColorTextPrimary).NoWrap()
							})

							closeBtn := myui.Box(c.Key("settings-close-btn")).
								Size(26, 26).Center().Radius(13).Shrink(0).
								Background(myui.RGBA(255, 255, 255, 0.08)).
								Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
								Cursor(myui.CursorPointer).
								Tooltip(tr.WinClose + " (Esc)").
								Label(tr.WinClose)
							closeCol := myui.Hex("#CBD5E1")
							if closeBtn.Hovered() {
								closeBtn.Background(myui.RGBA(255, 255, 255, 0.16))
								closeCol = ColorTextPrimary
							}
							closeBtn.Children(func() {
								myui.Icon(c, IconWinClose).Size(10.5, 10.5).TextColor(closeCol)
							})
							if closeBtn.Clicked() {
								st.SettingsOpen = false
							}
						})

					// Scrollable AdwClamp body
					myui.Scroll(c.Key("settings-scroll")).Grow(1).Shrink(1).MinHeight(0).FillWidth().Children(func() {
						myui.Column(c).FillWidth().AlignItems(myui.Center).Padding(4, 24, 20, 24).Children(func() {
							myui.Column(c.Key(fmt.Sprintf("set-cat-%d", st.SettingsCat))).
								FillWidth().MaxWidth(492).Gap(16).
								Transition(myui.ElementTransition{
									Duration: 110 * time.Millisecond,
									Colors:   true,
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
	})
}

func (a *AppUI) buildSettingsAppearancePane(c *myui.Context) {
	st := a.State
	tr := a.tr()
	incContrast := st.Settings.IncreaseContrast

	// Group 1: General (Language + Always On Top)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecGeneral)
		settingsGroup(c, "set-grp-app", incContrast, func() {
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

	// Group 2: Liquid Glass
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetGlassTitle)
		settingsGroup(c, "set-liquid-glass-card", incContrast, func() {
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

	// Group 3: Canvas Presentation Forms (5 visual mini-stage swatches + Acrylic Tint + Alpha Grid)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecBackdrop)
		settingsGroup(c, "set-bg", incContrast, func() {
			myui.Column(c.Key("set-bg-cards-wrap")).
				FillWidth().Padding(10, 14).Gap(8).
				Children(func() {
					canvasStyles := []struct {
						bg    app.BgStyle
						key   string
						label string
					}{
						{app.BgDarkAcrylic, "bg-opt-acrylic", tr.BgDarkAcrylic},
						{app.BgAmbient, "bg-opt-ambient", tr.BgAmbient},
						{app.BgDarkroom, "bg-opt-char", tr.BgDarkroom},
						{app.BgGalleryLight, "bg-opt-light", tr.BgGalleryLight},
						{app.BgPureBlack, "bg-opt-blk", tr.BgPureBlack},
					}

					myui.Row(c.Key("set-bg-swatch-row")).FillWidth().Gap(7).Children(func() {
						for _, opt := range canvasStyles {
							opt := opt
							active := st.BgStyle == opt.bg
							card := myui.Column(c.Key(opt.key)).
								Grow(1).Basis(0).MinWidth(0).
								Padding(5, 4, 6, 4).Gap(5).
								AlignItems(myui.Center).
								Radius(9).
								Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
								Cursor(myui.CursorPointer).
								Label(opt.label)
							hov := card.Hovered()
							if active {
								card.Background(myui.RGBA(56, 189, 248, 0.14)).Border(1.5, ColorAccentCyan)
							} else if hov {
								card.Background(myui.RGBA(255, 255, 255, 0.08))
							} else {
								card.Background(myui.RGBA(255, 255, 255, 0.03))
							}

							card.Children(func() {
								preview := myui.Box(c).FillWidth().Height(28).Radius(6)
								preview.Draw(func(p *myui.Painter, r myui.Rect) {
									p.Clip(r, 6, func() {
										switch opt.bg {
										case app.BgDarkAcrylic:
											p.FillGradient(r, myui.LinearGradient{
												Angle: 130,
												From:  myui.Hex("#25364C"),
												To:    myui.Hex("#1A1F2E"),
											}, 6)
											p.Fill(myui.Rect{X: r.X, Y: r.Y, W: r.W * 0.52, H: r.H}, myui.RGBA(125, 211, 252, 0.14), 0)
										case app.BgAmbient:
											p.FillGradient(r, myui.LinearGradient{
												Angle: 135,
												From:  myui.Hex("#4B2E4E"),
												To:    myui.Hex("#1C3B57"),
											}, 6)
										case app.BgDarkroom:
											p.FillGradient(r, myui.LinearGradient{
												Angle: 165,
												From:  myui.Hex("#2E333E"),
												To:    myui.Hex("#1A1D24"),
											}, 6)
										case app.BgGalleryLight:
											p.FillGradient(r, myui.LinearGradient{
												Angle: 165,
												From:  myui.Hex("#F4F6FA"),
												To:    myui.Hex("#DFE4ED"),
											}, 6)
										case app.BgPureBlack:
											p.Fill(r, myui.Hex("#050507"), 6)
										}
										// Mini framed photo motif centered inside each canvas preview
										pw := r.W * 0.44
										ph := r.H * 0.56
										pr := myui.Rect{X: r.X + (r.W-pw)*0.5, Y: r.Y + (r.H-ph)*0.5, W: pw, H: ph}
										if opt.bg == app.BgGalleryLight {
											p.Fill(myui.Rect{X: pr.X + 1, Y: pr.Y + 1.5, W: pr.W, H: pr.H}, myui.RGBA(15, 23, 42, 0.22), 2)
										}
										p.FillGradient(pr, myui.LinearGradient{
											Angle: 140,
											From:  myui.Hex("#7DD3FC"),
											To:    myui.Hex("#38BDF8"),
										}, 2)
									})
									rim := myui.RGBA(255, 255, 255, 0.12)
									if opt.bg == app.BgGalleryLight {
										rim = myui.RGBA(15, 23, 42, 0.16)
									}
									p.Stroke(r, rim, 6, 1)
								})

								lblCol := myui.Hex("#CBD5E1")
								lblWeight := 500
								if active {
									lblCol = ColorTextPrimary
									lblWeight = 600
								} else if hov {
									lblCol = ColorTextPrimary
								}
								myui.Text(c, opt.label).FontSize(11).FontWeight(lblWeight).TextColor(lblCol).SingleLine()
							})

							if card.Clicked() {
								st.SetBgStyle(opt.bg)
							}
						}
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

			settingsDivider(c)
			settingsToggleRow(c, "set-alpha-grid", tr.SetAlphaGridTitle, st.Settings.ShowAlphaGrid, func() {
				st.Settings.ShowAlphaGrid = !st.Settings.ShowAlphaGrid
				st.Settings.AlphaGridCustomized = true
				st.PersistSettings()
			})
		})
	})
}

func (a *AppUI) buildSettingsViewingPane(c *myui.Context) {
	st := a.State
	tr := a.tr()
	incContrast := st.Settings.IncreaseContrast

	settingsGroup(c, "set-grp-nav", incContrast, func() {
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
			settingsGroup(c, "set-grp-win", incContrast, func() {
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

	settingsGroup(c, "set-grp-export", st.Settings.IncreaseContrast, func() {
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
	st := a.State
	tr := a.tr()
	incContrast := st.Settings.IncreaseContrast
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
		settingsGroup(c, cardKey, incContrast, func() {
			for i, rw := range rows {
				if i > 0 {
					settingsDivider(c)
				}
				myui.Row(c.Key(fmt.Sprintf("%s-%d", cardKey, i))).
					FillWidth().Height(40).Padding(0, 16).Gap(12).
					AlignItems(myui.Center).
					Children(func() {
						myui.Text(c, rw.label).Grow(1).MinWidth(0).FontSize(13).TextColor(ColorTextPrimary).SingleLine().TruncateMiddle()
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
	incContrast := st.Settings.IncreaseContrast

	cfgPath := st.SettingsPath
	if cfgPath == "" {
		cfgPath = app.DefaultSettingsPath()
	}
	runtimeInfo := fmt.Sprintf("%s / %s · %s", runtime.GOOS, runtime.GOARCH, runtime.Version())

	// 1. Identity Card
	settingsGroup(c, "about-hero-card", incContrast, func() {
		myui.Row(c).FillWidth().Padding(16, 18).Gap(14).AlignItems(myui.Center).Children(func() {
			if brandIconBitmap != nil {
				myui.Image(c, brandIconBitmap).Size(48, 48).Radius(11).Shrink(0)
			}
			myui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				myui.Row(c).FillWidth().Gap(8).AlignItems(myui.Center).Children(func() {
					myui.Text(c, "aicsiy").FontSize(16.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
					myui.Box(c).Padding(1, 7).Radius(6).Background(myui.RGBA(56, 189, 248, 0.14)).Shrink(0).Children(func() {
						myui.Text(c, app.VersionTag).FontSize(11).Font("monospace").TextColor(ColorAccentBright).NoWrap().Shrink(0)
					})
				})
				myui.Text(c, tr.AboutDesc).FontSize(12).TextColor(myui.Hex("#A8B4C6")).SingleLine()
			})
		})
	})

	// 2. Factual Specification Card (.boxed-list property rows)
	settingsGroup(c, "about-specs-card", incContrast, func() {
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
				FillWidth().MinHeight(42).Padding(8, 16).Gap(14).
				AlignItems(myui.Center).
				Children(func() {
					myui.Text(c, rw.label).Width(84).Shrink(0).FontSize(12.5).TextColor(myui.Hex("#9AA5B6")).NoWrap()
					tv := myui.Text(c, rw.val).Grow(1).MinWidth(0).FontSize(12.5).TextColor(myui.Hex("#EDF2F7")).SingleLine().TruncateMiddle()
					if rw.mono {
						tv.Font("monospace")
					}
				})
		}
	})

	// 3. Action Pill Buttons
	myui.Row(c.Key("about-actions-row")).FillWidth().Gap(10).Children(func() {
		copyBtn := settingsNeutralBtn(c, "about-copy-ver-btn", IconCopy, tr.AboutCopyVerBtn, 36)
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
			cfgBtn := settingsNeutralBtn(c, "about-open-cfg-btn", IconFolder, tr.AboutOpenCfgBtn, 36)
			cfgBtn.Grow(1)
			if cfgBtn.Clicked() {
				st.Host.ShowInFolder(cfgPath)
			}
		}
	})
}

func settingsSectionLabel(c *myui.Context, title string) {
	myui.Text(c, title).Padding(0, 0, 0, 2).FontSize(12.5).FontWeight(600).TextColor(myui.Hex("#DCE4F0")).NoWrap()
}

// settingsGroup implements GNOME libadwaita's .boxed-list container:
// soft elevated tonal surface + subtle drop shadow without harsh bright white outer borders.
func settingsGroup(c *myui.Context, key string, increaseContrast bool, content func()) {
	card := myui.Column(c.Key(key)).
		FillWidth().
		Radius(12).
		Clip().
		Background(myui.RGBA(255, 255, 255, 0.062)).
		Shadow(0, 1, 3, 0, myui.RGBA(0, 0, 0, 0.24))
	if increaseContrast {
		card.Border(1, myui.RGBA(255, 255, 255, 0.24))
	}
	card.Children(content)
}

// settingsDivider draws a full-bleed 1px row separator matching GTK4 .boxed-list rows.
func settingsDivider(c *myui.Context) {
	myui.Box(c).FillWidth().Height(1).Background(myui.RGBA(255, 255, 255, 0.062))
}

func settingsKeyCap(c *myui.Context, label string) {
	myui.Box(c).
		MinWidth(24).Height(22).Padding(0, 7).Center().
		Radius(5).
		Background(myui.RGBA(255, 255, 255, 0.09)).
		Shrink(0).
		Children(func() {
			myui.Text(c, label).FontSize(10.5).Font("monospace").FontFeatures("tnum").TextColor(myui.Hex("#D8E0EC")).NoWrap().Shrink(0)
		})
}

func settingsInlineRow(c *myui.Context, key, title string, control func()) {
	myui.Row(c.Key(key)).
		FillWidth().MinHeight(44).Padding(6, 16).Gap(14).
		AlignItems(myui.Center).
		Children(func() {
			myui.Text(c, title).Grow(1).MinWidth(0).FontSize(13).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()
			control()
		})
}

// settingsSegBar renders a calm borderless GNOME inline switcher (zero nested white border clutter).
func settingsSegBar(c *myui.Context, fullWidth bool, disabled bool, opts []settingsSegOption) {
	track := myui.Row(c).Padding(3).Gap(2).Radius(9).Background(myui.RGBA(0, 0, 0, 0.28))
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
				Radius(7).
				Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
				Label(opt.label)
			if fullWidth {
				b.Grow(1)
			} else {
				b.MinWidth(52).Shrink(0)
			}
			if !disabled {
				b.Cursor(myui.CursorPointer)
			}
			hov := !disabled && b.Hovered()
			fg := myui.Hex("#B8C3D4")
			weight := 500
			if act {
				b.Background(myui.RGBA(255, 255, 255, 0.18))
				fg = ColorTextPrimary
				weight = 600
			} else if hov {
				b.Background(myui.RGBA(255, 255, 255, 0.08))
				fg = ColorTextPrimary
			}
			b.Children(func() {
				myui.Text(c, opt.label).FontSize(11.5).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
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
			myui.Text(c, title).FontSize(13).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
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
			p.Stroke(knobRect, myui.RGBA(0, 0, 0, 0.30), knobR, 1)
		})
		myui.Row(c).Width(42).Shrink(0).Justify(myui.End).AlignItems(myui.Center).Children(func() {
			myui.Text(c, fmtReadout(*val)).
				FontSize(11.5).Font("monospace").FontFeatures("tnum").TextColor(ColorAccentBright).NoWrap().Shrink(0)
		})
	})
}

func settingsToggleRow(c *myui.Context, key, title string, checked bool, onToggle func()) {
	row := myui.Row(c.Key(key)).
		FillWidth().Height(44).Padding(0, 16).Gap(14).
		AlignItems(myui.Center).
		Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Label(title)
	if row.Hovered() {
		row.Background(myui.RGBA(255, 255, 255, 0.04))
	}
	row.Children(func() {
		myui.Text(c, title).Grow(1).MinWidth(0).FontSize(13).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()

		sw := myui.Box(c.Key(key + "-switch")).Size(40, 22).Radius(11).Shrink(0)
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
			p.Stroke(knobRect, myui.RGBA(0, 0, 0, 0.22), 9, 1)
		})
	})
	if row.Clicked() && onToggle != nil {
		onToggle()
	}
}

func settingsNeutralBtn(c *myui.Context, key string, ico *myui.SVG, label string, height float32) myui.Element {
	btn := myui.Row(c.Key(key)).
		Height(height).Padding(0, 14).Gap(7).
		AlignItems(myui.Center).Justify(myui.Center).
		Radius(9).
		Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Label(label)
	if btn.Hovered() {
		btn.Background(myui.RGBA(255, 255, 255, 0.14))
	} else {
		btn.Background(myui.RGBA(255, 255, 255, 0.08))
	}
	btn.Children(func() {
		if ico != nil {
			myui.Icon(c, ico).Size(13, 13).TextColor(ColorTextSecondary).Shrink(0)
		}
		myui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
	})
	return btn
}
