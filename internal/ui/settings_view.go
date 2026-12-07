package ui

import (
	"context"
	"fmt"
	"math"
	"os"
	"runtime"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/platform"
	"aicsiy/internal/radiance"

	myui "github.com/egoist/mygo/ui"
)

const (
	settingsRailWidth   = float32(208)
	settingsSegStdWidth = float32(288)
)

type settingsSegOption struct {
	key    string
	label  string
	active bool
	onTap  func()
}

// buildSettingsCenter renders aicsiy's GNOME libadwaita-inspired Settings window paired with
// a split-material optical surface:
//   - Left AdwNavigationSplitView sidebar: borderless flat HeaderBar, semantic category clusters,
//     and borderless tonal selection pills over translucent refractive Liquid Glass
//   - Right AdwPreferencesPage: flat centered-title HeaderBar with circular close pill, AdwClamp centered
//     column, and borderless .boxed-list elevated cards over luminance-clamped dark velvet (>=9:1 contrast)
func (a *AppUI) buildSettingsCenter(c *myui.Context) {
	st := a.State
	tr := a.tr()
	winW, winH := c.Size()
	panelW := min(clamp32F(winW-32, 320, 760), max(winW-20, 280))
	panelH := min(clamp32F(winH-32, 320, 608), max(winH-20, 280))
	railW := settingsRailWidth
	switch {
	case panelW < 560:
		railW = 144
	case panelW < 680:
		railW = 164
	}
	navItemInset := float32(0)
	if railW == settingsRailWidth {
		navItemInset = 2
	}
	bodyPadX := float32(24)
	if panelW < 660 {
		bodyPadX = 16
	}
	bodyInnerW := min(panelW-railW-bodyPadX*2, 492)
	segStdW := settingsSegStdWidth
	switch {
	case bodyInnerW < 360:
		segStdW = 0
	case bodyInnerW < 430:
		segStdW = clamp32F(bodyInnerW-152, 196, 288)
	}

	myui.Overlay(c, func() {
		// Gentle ambient focus veil so canvas backdrop & Liquid Glass updates remain clearly visible live!
		backdrop := myui.Column(c.Key("settings-backdrop")).
			Absolute().Fill().
			Center().
			Padding(10).
			Background(myui.RGBA(4, 6, 10, 0.40)).
			Modal()

		backdrop.Children(func() {
			panel := myui.Row(c.Key("settings-panel")).
				Width(panelW).Height(panelH).
				Radius(16).Clip().
				Shadow(0, 22, 56, 0, myui.RGBA(0, 0, 0, 0.48)).
				Transition(myui.ElementTransition{
					Duration: 120 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6},
				}).
				Role(myui.RoleDialog).
				Label(tr.SettingsTitle)
			if st.Settings.ReduceTransparency {
				panel.Background(myui.Hex("#20222A"))
			}

			panel.Draw(func(p *myui.Painter, r myui.Rect) {
				a.drawSettingsGlassPanel(p, r, 16, railW)
			})

			if panel.PressedOutside() {
				a.recordingShortcut = ""
				st.SettingsOpen = false
				return
			}
			if a.recordingShortcut == "" {
				if backdrop.OverlayShortcut(0, myui.KeyEscape) || a.matchOverlayShortcut(backdrop, app.ShortcutSettings) {
					st.SettingsOpen = false
					return
				}
			}

			panel.Children(func() {
				// 1. GNOME AdwNavigationSplitView Left Sidebar (borderless headerbar + grouped tonal pills)
				rail := myui.Column(c.Key("settings-nav-rail")).
					Width(railW).FillHeight().Shrink(0)
				rail.Children(func() {
					// Flat borderless HeaderBar with centered "Settings" title
					myui.Row(c.Key("settings-rail-hdr")).
						FillWidth().Height(48).Padding(0, 16).
						Center().Shrink(0).
						DragWindow().
						Children(func() {
							myui.Text(c, tr.SettingsTitle).
								FontSize(13.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
						})

					myui.Column(c.Key("settings-rail-list")).
						Grow(1).FillWidth().MinHeight(0).
						Padding(6, 10, 12, 10).Gap(6).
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
									FillWidth().Height(38).Margin(0, navItemInset).Padding(0, 13).Gap(11).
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
									a.recordingShortcut = ""
									st.SettingsCat = item.cat
								}
							}

							// Semantic Cluster 1: Core Preferences
							renderNavItem(navCat{app.SettingsAppearance, "cat-app", IconGlobe, tr.CatAppearance})
							renderNavItem(navCat{app.SettingsViewing, "cat-view", IconFilmstrip, tr.CatViewing})
							renderNavItem(navCat{app.SettingsExport, "cat-exp", IconSliders, tr.CatExport})

							// Subtle GNOME sidebar cluster divider
							myui.Box(c).FillWidth().Padding(7, 8).Shrink(0).Children(func() {
								myui.Box(c).FillWidth().Height(1).Background(myui.RGBA(255, 255, 255, 0.07))
							})

							// Semantic Cluster 2: Reference & About
							renderNavItem(navCat{app.SettingsShortcuts, "cat-sc", IconSearch, tr.CatShortcuts})
							renderNavItem(navCat{app.SettingsAbout, "cat-about", IconInfo, tr.CatAbout})

							myui.Spacer(c)

							// Quiet flat GNOME bottom action button
							rstBtn := myui.Row(c.Key("settings-reset-btn")).
								FillWidth().Height(36).Margin(0, navItemInset).Padding(0, 8).Gap(7).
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
								myui.Text(c, tr.SetResetDefaults).MinWidth(0).FontSize(12.5).FontWeight(500).TextColor(rstCol)
							})
							if rstBtn.Clicked() {
								a.recordingShortcut = ""
								prevCM := st.Settings.ColorManagement
								st.Settings = app.DefaultSettings()
								st.ApplySettings()
								st.PersistSettings()
								if prevCM != st.Settings.ColorManagement {
									st.Cache.Clear()
									if st.HasImage() {
										st.ReloadCurrentFile()
									}
								}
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
								a.recordingShortcut = ""
								st.SettingsOpen = false
							}
						})

					// Scrollable AdwClamp body
					myui.Scroll(c.Key("settings-scroll")).Grow(1).Shrink(1).MinHeight(0).FillWidth().Children(func() {
						myui.Column(c).FillWidth().AlignItems(myui.Center).Padding(4, bodyPadX, 20, bodyPadX).Children(func() {
							myui.Column(c.Key(fmt.Sprintf("set-cat-%d", st.SettingsCat))).
								FillWidth().MaxWidth(492).Gap(16).
								Children(func() {
									switch st.SettingsCat {
									case app.SettingsViewing:
										a.buildSettingsViewingPane(c, segStdW)
									case app.SettingsExport:
										a.buildSettingsExportPane(c)
									case app.SettingsShortcuts:
										a.buildSettingsShortcutsPane(c, bodyInnerW)
									case app.SettingsAbout:
										a.buildSettingsAboutPane(c)
									default:
										a.buildSettingsAppearancePane(c, segStdW)
									}
								})
						})
					})
				})
			})
		})
	})
}

func (a *AppUI) buildSettingsAppearancePane(c *myui.Context, segStdW float32) {
	st := a.State
	tr := a.tr()
	incContrast := st.Settings.IncreaseContrast

	// Group 1: General (Language + Always On Top)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecGeneral)
		settingsGroup(c, "set-grp-app", incContrast, func() {
			settingsControlRow(c, "set-lang", tr.SetLangTitle, segStdW == 0, func() {
				settingsSegBar(c, segStdW, false, []settingsSegOption{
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

	// Group 2: Liquid Glass ("透明 / 磨砂" surface texture decoupled from "着色浓度" tint slider)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetGlassTitle)
		settingsGroup(c, "set-liquid-glass-card", incContrast, func() {
			glassDisabled := st.Settings.ReduceTransparency
			settingsControlRow(c, "set-glass", tr.SetGlassModeTitle, segStdW == 0, func() {
				settingsSegBar(c, segStdW, glassDisabled, []settingsSegOption{
					{key: "gl-opt-clear", label: tr.GlassClearOpt, active: st.Settings.GlassPreset == app.GlassClear, onTap: func() {
						st.Settings.GlassPreset = app.GlassClear
						st.PersistSettings()
					}},
					{key: "gl-opt-frosted", label: tr.GlassFrostedOpt, active: st.Settings.GlassPreset == app.GlassFrosted, onTap: func() {
						st.Settings.GlassPreset = app.GlassFrosted
						st.PersistSettings()
					}},
				})
			})

			if !glassDisabled {
				settingsDivider(c)
				tintVal := float64(st.Settings.GlassTint)
				settingsSliderRow(c, "set-glass-tint", "set-glass-tint-slider", tr.SetGlassTintSlider, &tintVal, 0, 100, 24, func(v float64) string {
					return fmt.Sprintf("%d%%", int(math.Round(clampF64(v, 0, 100))))
				}, func(v float64) {
					newTint := int(math.Round(clampF64(v, 0, 100)))
					if newTint != st.Settings.GlassTint || !st.Settings.GlassTintCustomized {
						st.Settings.GlassTint = newTint
						st.Settings.GlassTintCustomized = true
						st.PersistSettings()
					}
				})
			}

			settingsDivider(c)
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

	// Group 3: Canvas Presentation Forms (3 visual mini-stage swatches + Acrylic Tint + Alpha Grid)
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
					}

					myui.Row(c.Key("set-bg-swatch-row")).FillWidth().Gap(9).Children(func() {
						for _, opt := range canvasStyles {
							opt := opt
							active := st.BgStyle == opt.bg
							card := myui.Column(c.Key(opt.key)).
								Grow(1).Basis(0).MinWidth(0).
								Padding(6, 6, 7, 6).Gap(5).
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
								preview := myui.Box(c).FillWidth().Height(30).Radius(6)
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
												From:  myui.Hex("#263A4E"),
												To:    myui.Hex("#1A2033"),
											}, 6)
										case app.BgDarkroom:
											p.FillGradient(r, myui.LinearGradient{
												Angle: 165,
												From:  myui.Hex("#2E333E"),
												To:    myui.Hex("#1A1D24"),
											}, 6)
										}
										// Mini framed photo motif centered inside each canvas preview
										pw := r.W * 0.42
										ph := r.H * 0.56
										pr := myui.Rect{X: r.X + (r.W-pw)*0.5, Y: r.Y + (r.H-ph)*0.5, W: pw, H: ph}
										p.FillGradient(pr, myui.LinearGradient{
											Angle: 140,
											From:  myui.Hex("#7DD3FC"),
											To:    myui.Hex("#38BDF8"),
										}, 2)
									})
									p.Stroke(r, myui.RGBA(255, 255, 255, 0.12), 6, 1)
								})

								lblCol := myui.Hex("#CBD5E1")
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

			if st.BgStyle == app.BgDarkAcrylic {
				settingsDivider(c)
				acrVal := float64(st.Settings.AcrylicOpacity)
				settingsSliderRow(c, "set-acrylic-opacity", "set-acrylic-opacity-slider", tr.SetAcrylicOpacityTitle, &acrVal, 0, 85, 22, func(v float64) string {
					return fmt.Sprintf("%d%%", int(math.Round(clampF64(v, 0, 85))))
				}, func(v float64) {
					newAcr := int(math.Round(clampF64(v, 0, 85)))
					if newAcr != st.Settings.AcrylicOpacity || !st.Settings.AcrylicCustomized {
						st.Settings.AcrylicOpacity = newAcr
						st.Settings.AcrylicCustomized = true
						st.PersistSettings()
					}
				})
			}

			settingsDivider(c)
			settingsToggleRow(c, "set-alpha-grid", tr.SetAlphaGridTitle, st.Settings.ShowAlphaGrid, func() {
				st.Settings.ShowAlphaGrid = !st.Settings.ShowAlphaGrid
				st.Settings.AlphaGridCustomized = true
				st.PersistSettings()
			})
			if st.Settings.ShowAlphaGrid {
				settingsDivider(c)
				settingsToggleRow(c, "set-alpha-light", tr.SetAlphaGridLightTitle, st.Settings.AlphaGridLight, func() {
					st.Settings.AlphaGridLight = !st.Settings.AlphaGridLight
					st.PersistSettings()
				})
			}
		})
	})
}

func (a *AppUI) buildSettingsViewingPane(c *myui.Context, segStdW float32) {
	st := a.State
	tr := a.tr()
	incContrast := st.Settings.IncreaseContrast

	// Group 1: Navigation & Interaction
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecNavZoom)
		settingsGroup(c, "set-grp-nav", incContrast, func() {
			settingsControlRow(c, "set-open-target", tr.SetOpenTargetTitle, segStdW == 0, func() {
				settingsSegBar(c, segStdW, false, []settingsSegOption{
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
			settingsControlRow(c, "set-open-view", tr.SetOpenViewTitle, segStdW == 0, func() {
				settingsSegBar(c, segStdW, false, []settingsSegOption{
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
			settingsControlRow(c, "set-wheel", tr.SetWheelTitle, segStdW == 0, func() {
				settingsSegBar(c, segStdW, false, []settingsSegOption{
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
			settingsControlRow(c, "set-defzoom", tr.SetDefZoomTitle, segStdW == 0, func() {
				settingsSegBar(c, segStdW, false, []settingsSegOption{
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
		})
	})

	// Group 2: Stage Overlays & Rendering Switches (dedicated switch card separated cleanly from segmented rows)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecViewAid)
		settingsGroup(c, "set-grp-view-aid", incContrast, func() {
			settingsToggleRow(c, "set-pixel", tr.SetPixelTitle, st.Settings.Pixelated, func() {
				st.Settings.Pixelated = !st.Settings.Pixelated
				st.Viewport.Pixelated = st.Settings.Pixelated
				st.PersistSettings()
			})
			settingsDivider(c)
			settingsToggleRow(c, "set-fit-noupscale", tr.SetFitNoUpscaleTitle, st.Settings.FitNoUpscale, func() {
				st.Settings.FitNoUpscale = !st.Settings.FitNoUpscale
				st.Viewport.NoUpscaleFit = st.Settings.FitNoUpscale
				st.PersistSettings()
			})
			settingsDivider(c)
			settingsToggleRow(c, "set-lock-zoom", tr.SetLockZoomTitle, st.Settings.LockZoom, func() {
				st.Settings.LockZoom = !st.Settings.LockZoom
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
			settingsDivider(c)
			settingsToggleRow(c, "set-color-mgmt", tr.SetColorMgmtTitle, st.Settings.ColorManagement, func() {
				st.Settings.ColorManagement = !st.Settings.ColorManagement
				st.Settings.ColorMgmtCustomized = true
				radiance.SetColorManagementEnabled(st.Settings.ColorManagement)
				st.PersistSettings()
				st.Cache.Clear()
				if st.HasImage() {
					st.ReloadCurrentFile()
				}
			})
			settingsDivider(c)
			settingsToggleRow(c, "set-confirm-del", tr.SetConfirmDelTitle, st.Settings.ConfirmDelete, func() {
				st.Settings.ConfirmDelete = !st.Settings.ConfirmDelete
				st.Settings.ConfirmDeleteCustomized = true
				st.PersistSettings()
			})
			settingsDivider(c)
			settingsToggleRow(c, "set-loop-nav", tr.SetLoopNavTitle, st.Settings.LoopNavigation, func() {
				st.Settings.LoopNavigation = !st.Settings.LoopNavigation
				st.Settings.LoopNavCustomized = true
				st.PersistSettings()
			})
			settingsDivider(c)
			ssVal := float64(st.Settings.SlideshowInterval)
			settingsSliderRow(c, "set-slideshow-sec", "set-slideshow-sec-slider", tr.SetSlideshowSecTitle, &ssVal, 2, 30, 4, func(v float64) string {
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
						if ex := a.shellExtras(); ex != nil {
							defBtn := settingsNeutralBtn(c, "btn-win-defapps", nil, tr.BtnOpenDefaultApps, 30)
							if defBtn.Clicked() {
								_ = ex.OpenDefaultApps()
							}
						}
					})
				})
			})
		})
	}
}

func (a *AppUI) buildSettingsExportPane(c *myui.Context) {
	st := a.State
	tr := a.tr()

	myui.Column(c).FillWidth().Gap(7).Children(func() {
		settingsSectionLabel(c, tr.SetSecExportPref)
		settingsGroup(c, "set-grp-export", st.Settings.IncreaseContrast, func() {
			fmts := []struct {
				ext   string
				label string
			}{
				{"auto", tr.ExportFmtAuto},
				{".png", "PNG"},
				{".jpg", "JPEG"},
				{".webp", "WebP"},
				{".avif", "AVIF"},
				{".jxl", "JXL"},
				{".heic", "HEIC"},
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
			// Six format choices need the full card width so longer localized labels
			// like "跟随原图" never crowd or clip inside the segmented capsule.
			settingsControlRow(c, "set-expfmt", tr.SetExportFmtTitle, true, func() {
				settingsSegBar(c, 0, false, opts)
			})

			settingsDivider(c)

			settingsToggleRow(c, "set-preserve-meta", tr.SetPreserveMetaTitle, st.Settings.PreserveMetadata, func() {
				st.Settings.PreserveMetadata = !st.Settings.PreserveMetadata
				st.Settings.PreserveMetaCustomized = true
				st.PersistSettings()
			})

			settingsDivider(c)

			qf := float64(st.Settings.JPEGQuality)
			settingsSliderRow(c, "set-jpegq", "set-jpegq-slider", tr.SetJpegQualTitle, &qf, 60, 100, 92, func(v float64) string {
				return fmt.Sprintf("%d%%", int(math.Round(clampF64(v, 60, 100))))
			}, func(v float64) {
				newQ := int(math.Round(clampF64(v, 60, 100)))
				if newQ != st.Settings.JPEGQuality {
					st.Settings.JPEGQuality = newQ
					st.PersistSettings()
				}
			})
			if st.Settings.ExportFormat == ".webp" {
				myui.Box(c).FillWidth().Padding(0, 16, 10, 16).Children(func() {
					myui.Text(c, tr.SetWebPLosslessNote).FontSize(11).TextColor(ColorTextMuted)
				})
			}
		})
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
			if ico := getBrandIconBitmap(); ico != nil {
				myui.Image(c, ico).Size(48, 48).Radius(11).Shrink(0)
			}
			myui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				myui.Row(c).FillWidth().Gap(8).AlignItems(myui.Center).Children(func() {
					myui.Text(c, "aicsiy").FontSize(16.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
					myui.Box(c).Padding(1, 7).Radius(6).Background(myui.RGBA(56, 189, 248, 0.14)).Shrink(0).Children(func() {
						myui.Text(c, app.VersionTag).FontSize(11).Font(FontMono).TextColor(ColorAccentBright).NoWrap().Shrink(0)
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
					tv := myui.Text(c, rw.val).Grow(1).MinWidth(0).FontSize(12.5).LineHeight(1.35).TextColor(myui.Hex("#EDF2F7"))
					if rw.mono {
						tv.Font(FontMono)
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

		if st.Host != nil {
			logBtn := settingsNeutralBtn(c, "about-open-logs-btn", IconFolder, tr.AboutOpenLogsBtn, 36)
			logBtn.Grow(1)
			if logBtn.Clicked() {
				logDir := platform.CrashLogDir()
				_ = os.MkdirAll(logDir, 0o755)
				st.Host.ShowInFolder(logDir)
			}
		}
	})

	// 4. Manual-Only Update Check Card (zero background telemetry or startup polling)
	a.updateMu.Lock()
	checking := a.updateChecking
	checked := a.updateChecked
	upInfo := a.updateInfo
	upErr := a.updateErr
	a.updateMu.Unlock()

	settingsGroup(c, "about-update-card", incContrast, func() {
		myui.Row(c.Key("about-update-row")).
			FillWidth().MinHeight(46).Padding(8, 16).Gap(12).AlignItems(myui.Center).
			Children(func() {
				statusTxt := tr.AboutCheckUpdateBtn
				statusCol := myui.Hex("#B8C4D4")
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
						statusCol = myui.Hex("#6EE7B7")
					}
				}
				myui.Text(c, statusTxt).Grow(1).MinWidth(0).FontSize(12.5).TextColor(statusCol)

				if checked && !checking && upInfo.HasUpdate && upInfo.ReleaseURL != "" {
					dlBtn := myui.Row(c.Key("about-open-release-btn")).
						Height(30).Padding(0, 12).Gap(6).Center().Radius(8).
						Cursor(myui.CursorPointer).Shrink(0)
					StyleSubtleBtn(dlBtn, 8, true, dlBtn.Hovered())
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

				checkBtn := settingsNeutralBtn(c, "about-check-update-btn", nil, tr.AboutCheckUpdateBtn, 30)
				if checking {
					checkBtn.Opacity(0.55)
				}
				if !checking && checkBtn.Clicked() {
					a.startManualUpdateCheck()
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
			myui.Text(c, label).FontSize(10.5).Font(FontMono).FontFeatures("tnum").TextColor(myui.Hex("#D8E0EC")).NoWrap().Shrink(0)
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
	container(c.Key(key)).FillWidth().MinHeight(44).Padding(padTop, 16, padBottom, 16).Gap(gap).AlignItems(align).Children(func() {
		label := myui.Text(c, title).MinWidth(0).FontSize(13).FontWeight(500).TextColor(ColorTextPrimary)
		if !stacked {
			label.Grow(1)
		}
		control()
	})
}

// settingsSegBar renders a calibrated fixed-grid segmented control matching Quick Edit's mode selector:
// generous inter-segment gap, balanced pills that never crush labels below their intrinsic width,
// and crisp frosted active/hover capsules without cramped dividers.
func settingsSegBar(c *myui.Context, trackW float32, disabled bool, opts []settingsSegOption) {
	track := myui.Row(c).
		Padding(3.5).Gap(6).
		AlignItems(myui.Center)
	StyleSegmentedTrack(track, 11)
	padX := float32(8)
	if trackW > 0 {
		track.Width(trackW).Shrink(0)
	} else {
		track.FillWidth()
	}
	if len(opts) >= 5 {
		padX = 5
		track.Gap(3)
	}
	if trackW > 0 && trackW < settingsSegStdWidth {
		padX = 4
		track.Gap(4)
	}
	if disabled {
		track.Opacity(0.42)
	}
	track.Children(func() {
		for _, opt := range opts {
			opt := opt
			act := !disabled && opt.active
			b := myui.Box(c.Key(opt.key)).
				Grow(1).Basis(0).
				Height(28).Padding(0, padX).Center().
				Label(opt.label)
			if !disabled {
				b.Cursor(myui.CursorPointer)
			}
			hov := !disabled && b.Hovered()
			StyleMattePill(b, 8, act, hov)
			if !act && !hov {
				b.Border(1, myui.Transparent)
			}
			fg := ColorTextSecondary
			weight := 500
			if act {
				fg = ColorTextPrimary
				weight = 600
			} else if hov {
				fg = ColorTextPrimary
			}
			b.Children(func() {
				myui.Text(c, opt.label).FontSize(12).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
			})
			if !disabled && b.Clicked() && opt.onTap != nil {
				opt.onTap()
			}
		}
	})
}

func settingsSliderRow(c *myui.Context, rowKey, sliderKey, title string, val *float64, minV, maxV, resetV float64, fmtReadout func(float64) string, onChange func(float64)) {
	prev := *val
	myui.Row(c.Key(rowKey)).FillWidth().Height(42).Padding(0, 16).Gap(14).AlignItems(myui.Center).Children(func() {
		myui.Row(c).MinWidth(96).Shrink(0).AlignItems(myui.Center).Children(func() {
			myui.Text(c, title).FontSize(13).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
		})
		sl := myui.SliderBase(c.Key(sliderKey), val, minV, maxV).
			Step(1).
			Grow(1).Height(24).Padding(0, 7).
			Cursor(myui.CursorPointer).
			Label(title)
		if sl.DoubleClicked() {
			*val = resetV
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
				// One step per wheel notch; one step per 20 DIPs of touchpad travel (integer settings).
				steps := settingsSliderAccum(sliderKey).Steps(ev, dominantScroll(ev, -1), 20)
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
				FontSize(11.5).Font(FontMono).FontFeatures("tnum").TextColor(ColorAccentBright).NoWrap().Shrink(0)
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

		sw := myui.Box(c.Key(key+"-switch")).Size(40, 22).Radius(11).Shrink(0)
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
