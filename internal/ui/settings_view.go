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

// buildSettingsCenter renders a single unified translucent Liquid Glass / Dark Acrylic Settings sheet
// (no split two-material seam: left navigation and right content breathe on one cohesive frosted plane).
func (a *AppUI) buildSettingsCenter(c *myui.Context) {
	st := a.State
	tr := a.tr()

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("settings-backdrop")).
			Absolute().Fill().
			Center().
			Padding(28).
			Background(myui.RGBA(6, 8, 12, 0.52)).
			Transition(myui.ElementTransition{
				Duration: 140 * time.Millisecond,
				Enter:    &myui.Motion{Opacity: 0},
			}).
			Modal()

		backdrop.Children(func() {
			panelBorder := myui.RGBA(255, 255, 255, 0.14)
			if st.Settings.IncreaseContrast {
				panelBorder = myui.RGBA(255, 255, 255, 0.30)
			}
			panel := myui.Row(c.Key("settings-panel")).
				Width(708).Height(516).
				Radius(16).Clip().
				Border(1, panelBorder).
				Shadow(0, 20, 56, 0, myui.RGBA(0, 0, 0, 0.48)).
				Transition(myui.ElementTransition{
					Duration: 170 * time.Millisecond,
					Enter:    &myui.Motion{Y: 8, Scale: 0.97, Opacity: 0},
				}).
				Role(myui.RoleDialog).
				Label(tr.SettingsTitle)
			if !a.hasOSAcrylic && !st.Settings.ReduceTransparency {
				panel.Material(glass.Blur{Radius: 32})
			}

			baseVeil := clamp32F(float32(st.Settings.AcrylicOpacity)/100.0, 0.0, 0.85)
			hasAcrylic := a.hasOSAcrylic
			reduceTrans := st.Settings.ReduceTransparency
			panel.Draw(func(p *myui.Painter, r myui.Rect) {
				// Grounded unified dark frosted sheet (or solid surface when Reduce Transparency is active).
				bgAlpha := float32(0.95)
				if reduceTrans {
					bgAlpha = 1.0
				} else if hasAcrylic {
					bgAlpha = clamp32F(0.91+baseVeil*0.06, 0.90, 0.96)
				}
				p.Fill(r, myui.RGBA(20, 22, 29, bgAlpha), 16)
				if !reduceTrans {
					p.FillGradient(r, myui.LinearGradient{
						Angle: 180,
						From:  myui.RGBA(255, 255, 255, 0.042),
						To:    myui.Transparent,
					}, 16)
				}
			})

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside() {
				st.SettingsOpen = false
				return
			}

			panel.Children(func() {
				// 1. Left Navigation Rail on the same unified grounded sheet
				rail := myui.Column(c.Key("settings-nav-rail")).
					Width(196).FillHeight().Shrink(0).
					Padding(16, 12, 16, 12).Gap(4).
					Background(myui.RGBA(0, 0, 0, 0.12))
				rail.Children(func() {
					myui.Row(c).FillWidth().Padding(2, 6, 12, 6).Gap(8).AlignItems(myui.Center).Children(func() {
						if brandIconBitmap != nil {
							myui.Image(c, brandIconBitmap).Size(24, 24).Radius(6).Shrink(0)
						}
						myui.Text(c, tr.SettingsTitle).FontSize(14.5).Bold().TextColor(ColorTextPrimary).NoWrap().Shrink(0)
					})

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
							FillWidth().Height(36).Padding(0, 11).Gap(9).
							AlignItems(myui.Center).
							Cursor(myui.CursorPointer).
							Label(item.label)
						StyleMattePill(nav, 9, active, nav.Hovered())
						fg := ColorTextSecondary
						icoCol := ColorTextSecondary
						if active {
							fg = ColorTextPrimary
							icoCol = ColorAccentBright
						} else if nav.Hovered() {
							fg = ColorTextPrimary
							icoCol = ColorTextPrimary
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
						FillWidth().Height(32).Padding(0, 10).Gap(6).
						AlignItems(myui.Center).Justify(myui.Center).
						Cursor(myui.CursorPointer).
						Label(tr.SetResetDefaults)
					StyleSubtleBtn(rstBtn, 8, false, rstBtn.Hovered())
					rstBtn.Children(func() {
						myui.Icon(c, IconReset).Size(12, 12).TextColor(ColorTextPrimary).Shrink(0)
						myui.Text(c, tr.SetResetDefaults).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
					})
					if rstBtn.Clicked() {
						st.Settings = app.DefaultSettings()
						st.ApplySettings()
						st.PersistSettings()
						c.Toast(a.tr().ToastSettingsReset)
					}
				})

				// Unified whisper-soft hairline separating nav rail & content on the same glass pane
				myui.Box(c).Width(1).FillHeight().Shrink(0).Background(ColorHairline)

				// 2. Right Content Area sharing the exact same unified glass surface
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
						FillWidth().Height(50).Padding(4, 20, 0, 20).
						AlignItems(myui.Center).Shrink(0).
						Children(func() {
							myui.Text(c, activeTitle).Grow(1).FontSize(15).Bold().TextColor(ColorTextPrimary).NoWrap()

							closeBtn := myui.Box(c.Key("settings-close-btn")).
								Size(28, 28).Center().
								Cursor(myui.CursorPointer).
								Tooltip(tr.WinClose + " (Esc)").
								Label(tr.WinClose)
							StyleSubtleBtn(closeBtn, 14, false, closeBtn.Hovered())
							closeBtn.Children(func() {
								myui.Icon(c, IconWinClose).Size(11.5, 11.5).TextColor(ColorTextPrimary)
							})
							if closeBtn.Clicked() {
								st.SettingsOpen = false
							}
						})

					myui.Scroll(c.Key("settings-scroll")).Grow(1).Shrink(1).MinHeight(0).FillWidth().Children(func() {
						myui.Column(c.Key(fmt.Sprintf("set-cat-%d", st.SettingsCat))).
							FillWidth().Padding(10, 20, 20, 20).Gap(12).
							Transition(myui.ElementTransition{
								Duration: 130 * time.Millisecond,
								Enter:    &myui.Motion{Y: 5, Opacity: 0},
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

	// Group 1: Language & Always On Top
	settingsGroup(c, "set-grp-app", func() {
		settingsInlineRow(c, "set-lang", tr.SetLangTitle, "", func() {
			langs := []struct {
				code  string
				label string
			}{
				{"auto", tr.SetLangAuto},
				{"zh-Hans", "简体中文"},
				{"en", "English"},
			}
			track := myui.Row(c).Width(240).Padding(3).Gap(2)
			StyleSegmentedTrack(track, 9)
			track.Children(func() {
				for _, opt := range langs {
					opt := opt
					act := st.Settings.Language == opt.code
					b := myui.Box(c.Key("lang-opt-" + opt.code)).Grow(1).Height(26).Center().Cursor(myui.CursorPointer).Label(opt.label)
					StyleMattePill(b, 7, act, b.Hovered())
					b.Children(func() {
						myui.Text(c, opt.label).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
					})
					if b.Clicked() {
						st.Settings.Language = opt.code
						st.ApplySettings()
						st.PersistSettings()
					}
				}
			})
		})

		settingsDivider(c)

		settingsToggleInlineRow(c, "set-pin", tr.SetPinTitle, "P", st.Pinned, func() {
			st.TogglePin()
		})
	})

	// Group 2: Apple iOS 26.1 / macOS 26 Tahoe-style Liquid Glass Customization
	//   - Clear (透明) vs Tinted (色调) segmented switcher
	//   - Continuous Tint Level (着色浓度 0%..100%) slider synced with Clear/Tinted
	//   - Accessibility toggles: Reduce Transparency (减弱透明度) & Increase Contrast (增强对比度)
	settingsGroup(c, "set-liquid-glass-card", func() {
		glassDisabled := st.Settings.ReduceTransparency

		settingsInlineRow(c, "set-glass", tr.SetGlassTitle, "", func() {
			opts := []struct {
				p     app.GlassPreset
				tint  int
				key   string
				label string
			}{
				{app.GlassClear, 24, "clear", tr.GlassClearOpt},
				{app.GlassTinted, 72, "tinted", tr.GlassTintedOpt},
			}
			track := myui.Row(c).Width(212).Padding(3).Gap(2)
			StyleSegmentedTrack(track, 9)
			if glassDisabled {
				track.Opacity(0.42)
			}
			track.Children(func() {
				for _, opt := range opts {
					opt := opt
					act := !glassDisabled && st.Settings.GlassPreset == opt.p
					b := myui.Box(c.Key("gl-opt-" + opt.key)).Grow(1).Height(26).Center().Label(opt.label)
					if !glassDisabled {
						b.Cursor(myui.CursorPointer)
					}
					StyleMattePill(b, 7, act, !glassDisabled && b.Hovered())
					b.Children(func() {
						myui.Text(c, opt.label).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
					})
					if !glassDisabled && b.Clicked() {
						st.Settings.GlassPreset = opt.p
						st.Settings.GlassTint = opt.tint
						st.Settings.GlassTintCustomized = true
						st.PersistSettings()
					}
				}
			})
		})

		if !glassDisabled {
			settingsDivider(c)
			tintVal := float64(st.Settings.GlassTint)
			prevTint := st.Settings.GlassTint
			myui.Row(c.Key("set-glass-tint")).FillWidth().MinHeight(44).Padding(8, 14).Gap(10).AlignItems(myui.Center).Children(func() {
				myui.Text(c, tr.SetGlassTintSlider).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
				sl := myui.SliderBase(c.Key("set-glass-tint-slider"), &tintVal, 0, 100).
					Grow(1).Height(22).Padding(0, 7).
					Cursor(myui.CursorPointer).
					Label(tr.SetGlassTintSlider)
				if sl.DoubleClicked() {
					tintVal = 24
				}
				sl.HandleInput(func(ev myui.InputEvent) bool {
					if ev.Kind == myui.InputScroll {
						if ev.DY > 0 || ev.DX < 0 {
							tintVal = clampF64(tintVal-2, 0, 100)
						} else if ev.DY < 0 || ev.DX > 0 {
							tintVal = clampF64(tintVal+2, 0, 100)
						}
						return true
					}
					return false
				})
				sl.Draw(func(p *myui.Painter, r myui.Rect) {
					midY := r.Y + r.H/2
					pad := float32(7)
					tw := max(r.W-2*pad, 1)
					tx := r.X + pad
					p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: tw, H: 3}, myui.RGBA(255, 255, 255, 0.16), 1.5)
					t := float32(tintVal / 100.0)
					kx := tx + t*tw
					p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: kx - tx, H: 3}, ColorAccentCyan, 1.5)
					p.Fill(myui.Rect{X: kx - 6, Y: midY - 6, W: 12, H: 12}, ColorTextPrimary, 6)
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
				myui.Text(c, fmt.Sprintf("%d%%", st.Settings.GlassTint)).
					MinWidth(42).FontSize(11.5).Font("monospace").FontFeatures("tnum").TextColor(ColorAccentBright).NoWrap().Shrink(0)
			})
		}

		settingsDivider(c)
		settingsToggleInlineRow(c, "set-reduce-trans", tr.SetReduceTransTitle, "", st.Settings.ReduceTransparency, func() {
			st.Settings.ReduceTransparency = !st.Settings.ReduceTransparency
			st.PersistSettings()
		})

		settingsDivider(c)
		settingsToggleInlineRow(c, "set-inc-contrast", tr.SetIncContrastTitle, "", st.Settings.IncreaseContrast, func() {
			st.Settings.IncreaseContrast = !st.Settings.IncreaseContrast
			st.PersistSettings()
		})
	})

	// Group 2: 3 Clean Darkroom Backdrops (swatch strip with zero redundant paragraph)
	bgCard := myui.Column(c.Key("set-bg")).FillWidth().Padding(12, 14).Gap(10)
	StyleSettingsCard(bgCard, 12)
	bgCard.Children(func() {
		myui.Row(c).FillWidth().AlignItems(myui.Center).Gap(7).Children(func() {
			myui.Text(c, tr.SetBgTitle).FontSize(12.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
			settingsKeyCap(c, "B")
		})
		bgs := []struct {
			bg      app.BgStyle
			key     string
			label   string
			preview myui.Color
		}{
			{app.BgDarkAcrylic, "acrylic", tr.BgDarkAcrylic, myui.Hex("#20242D")},
			{app.BgDarkroom, "char", tr.BgDarkroom, ColorDarkroomBg},
			{app.BgPureBlack, "blk", tr.BgPureBlack, ColorPureBlackBg},
		}
		myui.Row(c).FillWidth().Gap(8).Children(func() {
			for _, opt := range bgs {
				opt := opt
				act := st.BgStyle == opt.bg
				card := myui.Column(c.Key("bg-opt-" + opt.key)).
					Grow(1).Padding(8).Gap(6).
					AlignItems(myui.Center).
					Cursor(myui.CursorPointer).
					Label(opt.label)
				StyleSubtleBtn(card, 10, act, card.Hovered())
				card.Children(func() {
					sw := myui.Box(c).FillWidth().Height(28).Radius(6).Background(opt.preview).Border(1, myui.RGBA(255, 255, 255, 0.14))
					if opt.bg == app.BgDarkAcrylic {
						sw.Draw(func(p *myui.Painter, r myui.Rect) {
							p.FillGradient(r, myui.LinearGradient{
								Angle: 135,
								From:  myui.RGBA(48, 56, 72, 0.88),
								To:    myui.RGBA(18, 20, 26, 0.94),
							}, 6)
						})
					}
					myui.Text(c, opt.label).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
				})
				if card.Clicked() {
					st.SetBgStyle(opt.bg)
				}
			}
		})

		// Acrylic Tint Density slider (0%..85%) shown whenever Dark Acrylic backdrop is active
		if st.BgStyle == app.BgDarkAcrylic {
			myui.Box(c).FillWidth().Height(1).Margin(2, 0).Background(ColorSettingsDivider)
			acrVal := float64(st.Settings.AcrylicOpacity)
			prevAcr := st.Settings.AcrylicOpacity
			myui.Row(c.Key("set-acrylic-opacity")).FillWidth().AlignItems(myui.Center).Gap(10).Children(func() {
				myui.Text(c, tr.SetAcrylicOpacityTitle).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
				sl := myui.SliderBase(c.Key("set-acrylic-opacity-slider"), &acrVal, 0, 85).
					Grow(1).Height(22).Padding(0, 7).
					Cursor(myui.CursorPointer).
					Label(tr.SetAcrylicOpacityTitle)
				if sl.DoubleClicked() {
					acrVal = 22
				}
				sl.HandleInput(func(ev myui.InputEvent) bool {
					if ev.Kind == myui.InputScroll {
						if ev.DY > 0 || ev.DX < 0 {
							acrVal = clampF64(acrVal-2, 0, 85)
						} else if ev.DY < 0 || ev.DX > 0 {
							acrVal = clampF64(acrVal+2, 0, 85)
						}
						return true
					}
					return false
				})
				sl.Draw(func(p *myui.Painter, r myui.Rect) {
					midY := r.Y + r.H/2
					pad := float32(7)
					tw := max(r.W-2*pad, 1)
					tx := r.X + pad
					p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: tw, H: 3}, myui.RGBA(255, 255, 255, 0.16), 1.5)
					t := float32(acrVal / 85.0)
					kx := tx + t*tw
					p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: kx - tx, H: 3}, ColorAccentCyan, 1.5)
					p.Fill(myui.Rect{X: kx - 6, Y: midY - 6, W: 12, H: 12}, ColorTextPrimary, 6)
				})
				newAcr := int(math.Round(clampF64(acrVal, 0, 85)))
				if newAcr != prevAcr {
					st.Settings.AcrylicOpacity = newAcr
					st.Settings.AcrylicCustomized = true
					st.PersistSettings()
				}
				myui.Text(c, fmt.Sprintf("%d%%", st.Settings.AcrylicOpacity)).
					MinWidth(42).FontSize(11.5).Font("monospace").FontFeatures("tnum").TextColor(ColorAccentBright).NoWrap().Shrink(0)
			})
		}
	})
}

func (a *AppUI) buildSettingsViewingPane(c *myui.Context) {
	st := a.State
	tr := a.tr()

	// Group 1: Wheel & Initial Zoom
	settingsGroup(c, "set-grp-nav", func() {
		settingsInlineRow(c, "set-wheel", tr.SetWheelTitle, "", func() {
			opts := []struct {
				m     app.WheelBehavior
				key   string
				label string
			}{
				{app.WheelZoom, "zoom", tr.WheelOptZoom},
				{app.WheelNavigate, "nav", tr.WheelOptNav},
			}
			track := myui.Row(c).Width(212).Padding(3).Gap(2)
			StyleSegmentedTrack(track, 9)
			track.Children(func() {
				for _, opt := range opts {
					opt := opt
					act := st.Settings.WheelMode == opt.m
					b := myui.Box(c.Key("wh-opt-" + opt.key)).Grow(1).Height(26).Center().Cursor(myui.CursorPointer).Label(opt.label)
					StyleMattePill(b, 7, act, b.Hovered())
					b.Children(func() {
						myui.Text(c, opt.label).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
					})
					if b.Clicked() {
						st.Settings.WheelMode = opt.m
						st.PersistSettings()
					}
				}
			})
		})

		settingsDivider(c)

		settingsInlineRow(c, "set-defzoom", tr.SetDefZoomTitle, "", func() {
			opts := []struct {
				actual bool
				key    string
				label  string
			}{
				{false, "fit", tr.DefZoomFit},
				{true, "1to1", tr.DefZoomActual},
			}
			track := myui.Row(c).Width(212).Padding(3).Gap(2)
			StyleSegmentedTrack(track, 9)
			track.Children(func() {
				for _, opt := range opts {
					opt := opt
					act := st.Settings.DefaultActual == opt.actual
					b := myui.Box(c.Key("dz-opt-" + opt.key)).Grow(1).Height(26).Center().Cursor(myui.CursorPointer).Label(opt.label)
					StyleMattePill(b, 7, act, b.Hovered())
					b.Children(func() {
						myui.Text(c, opt.label).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
					})
					if b.Clicked() {
						st.Settings.DefaultActual = opt.actual
						st.PersistSettings()
					}
				}
			})
		})
	})

	// Group 2: Display Toggles
	settingsGroup(c, "set-grp-toggles", func() {
		settingsToggleInlineRow(c, "set-pixel", tr.SetPixelTitle, "Z", st.Settings.Pixelated, func() {
			st.Settings.Pixelated = !st.Settings.Pixelated
			st.Viewport.Pixelated = st.Settings.Pixelated
			st.PersistSettings()
		})
		settingsDivider(c)
		settingsToggleInlineRow(c, "set-filmstrip", tr.SetFilmstripTitle, "T", st.Settings.ShowFilmstrip, func() {
			st.Settings.ShowFilmstrip = !st.Settings.ShowFilmstrip
			st.PersistSettings()
		})
		settingsDivider(c)
		settingsToggleInlineRow(c, "set-minimap", tr.SetMinimapTitle, "", st.Settings.ShowMinimap, func() {
			st.Settings.ShowMinimap = !st.Settings.ShowMinimap
			st.PersistSettings()
		})
	})

	// Group 3: Windows Native File Association (single compact row)
	if runtime.GOOS == "windows" && st.Host != nil {
		assoc := st.Host.IsFileAssociated()
		settingsGroup(c, "set-grp-win", func() {
			settingsInlineRow(c, "set-win-assoc", tr.SetWinAssocTitle, "28", func() {
				btnLbl := tr.BtnRegisterAssoc
				if assoc {
					btnLbl = tr.BtnUnregisterAssoc
				}
				btn := myui.Box(c.Key("btn-win-assoc")).Height(28).Padding(0, 14).Center().Cursor(myui.CursorPointer).Label(btnLbl)
				StyleSubtleBtn(btn, 8, !assoc, btn.Hovered())
				btn.Children(func() {
					myui.Text(c, btnLbl).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
				})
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
	}
}

func (a *AppUI) buildSettingsExportPane(c *myui.Context) {
	st := a.State
	tr := a.tr()

	settingsGroup(c, "set-grp-export", func() {
		myui.Column(c.Key("set-expfmt")).FillWidth().Padding(12, 14).Gap(9).Children(func() {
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
			track := myui.Row(c).FillWidth().Padding(3).Gap(2)
			StyleSegmentedTrack(track, 9)
			track.Children(func() {
				for _, opt := range fmts {
					opt := opt
					act := st.Settings.ExportFormat == opt.ext
					b := myui.Box(c.Key("ef-" + opt.ext)).Grow(1).Height(26).Center().Cursor(myui.CursorPointer).Label(opt.label)
					StyleMattePill(b, 7, act, b.Hovered())
					b.Children(func() {
						myui.Text(c, opt.label).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
					})
					if b.Clicked() {
						st.Settings.ExportFormat = opt.ext
						st.PersistSettings()
					}
				}
			})
		})

		settingsDivider(c)

		settingsInlineRow(c, "set-jpegq", tr.SetJpegQualTitle, "", func() {
			qf := float64(st.Settings.JPEGQuality)
			prevQ := st.Settings.JPEGQuality
			myui.Row(c).Width(226).AlignItems(myui.Center).Gap(10).Children(func() {
				sl := myui.SliderBase(c.Key("set-jpegq-slider"), &qf, 60, 100).
					Grow(1).Height(22).Padding(0, 7).
					Cursor(myui.CursorPointer).
					Label(tr.SetJpegQualTitle)
				sl.Draw(func(p *myui.Painter, r myui.Rect) {
					midY := r.Y + r.H/2
					pad := float32(7)
					tw := max(r.W-2*pad, 1)
					tx := r.X + pad
					p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: tw, H: 3}, myui.RGBA(255, 255, 255, 0.16), 1.5)
					t := float32((qf - 60) / 40.0)
					kx := tx + t*tw
					p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: kx - tx, H: 3}, ColorAccentCyan, 1.5)
					p.Fill(myui.Rect{X: kx - 6, Y: midY - 6, W: 12, H: 12}, ColorTextPrimary, 6)
				})
				newQ := int(math.Round(qf))
				if newQ != prevQ {
					st.Settings.JPEGQuality = newQ
					st.PersistSettings()
				}
				myui.Text(c, fmt.Sprintf("%d%%", st.Settings.JPEGQuality)).
					MinWidth(44).FontSize(12).Font("monospace").FontFeatures("tnum").TextColor(ColorAccentBright).NoWrap().Shrink(0)
			})
		})
	})
}

func (a *AppUI) buildSettingsShortcutsPane(c *myui.Context) {
	tr := a.tr()
	cmd := cmdKeySymbol()

	scCard := myui.Column(c.Key("set-sc-card")).FillWidth().Padding(12, 14).Gap(6)
	StyleSettingsCard(scCard, 12)
	scCard.Children(func() {
		myui.Text(c, tr.ShortcutsHeading).FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary)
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
				myui.Box(c).FillWidth().Height(1).Background(myui.RGBA(255, 255, 255, 0.03))
			}
			myui.Row(c).FillWidth().Padding(3, 0).Gap(8).AlignItems(myui.Center).Children(func() {
				myui.Text(c, pr[1]).Grow(1).MinWidth(0).FontSize(11.5).TextColor(ColorTextSecondary).SingleLine().TruncateMiddle()
				settingsKeyCap(c, pr[0])
			})
		}
	})

	fmtCard := myui.Column(c.Key("set-fmt-card")).FillWidth().Padding(12, 14).Gap(9)
	StyleSettingsCard(fmtCard, 12)
	fmtCard.Children(func() {
		myui.Row(c).FillWidth().AlignItems(myui.Center).Gap(7).Children(func() {
			myui.Text(c, tr.SetFormatsHeading).FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
			settingsKeyCap(c, "28")
		})
		myui.Row(c).FillWidth().Gap(5).Wrap().Children(func() {
			for _, ext := range []string{
				"PNG", "JPEG", "WebP", "BMP", "TIFF", "SVG", "GIF", "APNG",
				"AVIF", "HEIC", "HEIF", "JXL",
				"EXR", "DDS", "TGA", "ICO", "QOI", "KRA", "JXR",
				"CR2", "CR3", "NEF", "ARW", "DNG", "RAF", "ORF", "RW2", "PEF",
			} {
				b := myui.Box(c).Height(22).Padding(0, 7).Center()
				StyleMatteCard(b, 5)
				b.Children(func() {
					myui.Text(c, ext).FontSize(10).Font("monospace").TextColor(ColorTextSecondary).NoWrap().Shrink(0)
				})
			}
		})
	})
}

func (a *AppUI) buildSettingsAboutPane(c *myui.Context) {
	st := a.State
	tr := a.tr()

	cfgPath := st.SettingsPath
	if cfgPath == "" {
		cfgPath = app.DefaultSettingsPath()
	}
	runtimeInfo := fmt.Sprintf("%s / %s (%s)", runtime.GOOS, runtime.GOARCH, runtime.Version())

	// 1. Hero Identity Card (App Icon + Brand + Version Badge + Description)
	hero := myui.Column(c.Key("about-hero-card")).FillWidth().Padding(16, 16).Gap(12)
	StyleSettingsCard(hero, 12)
	hero.Children(func() {
		myui.Row(c).FillWidth().Gap(14).AlignItems(myui.Center).Children(func() {
			if brandIconBitmap != nil {
				myui.Image(c, brandIconBitmap).Size(48, 48).Radius(12).Shrink(0)
			}
			myui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				myui.Row(c).FillWidth().Gap(8).AlignItems(myui.Center).Children(func() {
					myui.Text(c, "aicsiy").FontSize(17).Bold().TextColor(ColorTextPrimary).NoWrap().Shrink(0)
					myui.Box(c).Padding(2, 8).Radius(6).
						Background(myui.RGBA(56, 189, 248, 0.16)).
						Border(1, myui.RGBA(125, 211, 252, 0.34)).
						Shrink(0).
						Children(func() {
							myui.Text(c, app.VersionTag).FontSize(11).Font("monospace").FontWeight(600).TextColor(ColorAccentBright).NoWrap().Shrink(0)
						})
				})
				myui.Text(c, tr.BrandSubtitle).FontSize(11.5).FontWeight(500).TextColor(ColorTextSecondary).SingleLine()
			})
		})
		myui.Text(c, tr.AboutDesc).FontSize(11.5).TextColor(ColorTextSecondary)
	})

	// 2. Technical Spec Sheet
	specsCard := myui.Column(c.Key("about-specs-card")).FillWidth().Padding(4, 0)
	StyleSettingsCard(specsCard, 12)
	specsCard.Children(func() {
		rows := []struct {
			label string
			val   string
			mono  bool
		}{
			{tr.AboutVersionLabel, app.VersionTag, true},
			{tr.AboutEngineLabel, tr.AboutEngineVal, false},
			{tr.AboutArchLabel, runtimeInfo, true},
			{tr.AboutCodecsLabel, tr.AboutCodecsVal, false},
			{tr.AboutDesignLabel, tr.AboutDesignVal, false},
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
				FillWidth().MinHeight(38).Padding(8, 14).Gap(12).
				AlignItems(myui.Center).
				Children(func() {
					myui.Text(c, rw.label).Width(92).Shrink(0).FontSize(12).FontWeight(500).TextColor(ColorTextMuted).NoWrap()
					tv := myui.Text(c, rw.val).Grow(1).MinWidth(0).FontSize(12).TextColor(ColorTextPrimary).SingleLine().TruncateMiddle()
					if rw.mono {
						tv.Font("monospace")
					}
				})
		}
	})

	// 3. Action Buttons (Copy Version Info / Reveal Config File)
	myui.Row(c.Key("about-actions-row")).FillWidth().Gap(10).Children(func() {
		copyBtn := myui.Row(c.Key("about-copy-ver-btn")).
			Grow(1).Height(34).Padding(0, 12).Gap(7).
			AlignItems(myui.Center).Justify(myui.Center).
			Cursor(myui.CursorPointer).
			Label(tr.AboutCopyVerBtn)
		StyleSubtleBtn(copyBtn, 9, false, copyBtn.Hovered())
		copyBtn.Children(func() {
			myui.Icon(c, IconCopy).Size(12.5, 12.5).TextColor(ColorAccentBright).Shrink(0)
			myui.Text(c, tr.AboutCopyVerBtn).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
		})
		if copyBtn.Clicked() {
			info := fmt.Sprintf("aicsiy %s (%s)\n%s: %s\n%s: %s",
				app.VersionTag, tr.BrandSubtitle,
				tr.AboutArchLabel, runtimeInfo,
				tr.AboutEngineLabel, tr.AboutEngineVal)
			c.WriteClipboard(info)
			c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, "aicsiy "+app.VersionTag))
		}

		if cfgPath != "" && st.Host != nil {
			cfgBtn := myui.Row(c.Key("about-open-cfg-btn")).
				Grow(1).Height(34).Padding(0, 12).Gap(7).
				AlignItems(myui.Center).Justify(myui.Center).
				Cursor(myui.CursorPointer).
				Label(tr.AboutOpenCfgBtn)
			StyleSubtleBtn(cfgBtn, 9, false, cfgBtn.Hovered())
			cfgBtn.Children(func() {
				myui.Icon(c, IconFolder).Size(12.5, 12.5).TextColor(ColorTextSecondary).Shrink(0)
				myui.Text(c, tr.AboutOpenCfgBtn).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
			})
			if cfgBtn.Clicked() {
				st.Host.ShowInFolder(cfgPath)
			}
		}
	})
}

func settingsGroup(c *myui.Context, key string, content func()) {
	card := myui.Column(c.Key(key)).FillWidth()
	StyleSettingsCard(card, 12)
	card.Children(content)
}

func settingsDivider(c *myui.Context) {
	myui.Box(c).FillWidth().Padding(0, 14).Children(func() {
		myui.Box(c).FillWidth().Height(1).Background(ColorSettingsDivider)
	})
}

func settingsKeyCap(c *myui.Context, label string) {
	if label == "" {
		return
	}
	myui.Box(c).Padding(1, 6).Radius(5).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Shrink(0).Children(func() {
		myui.Text(c, label).FontSize(10).Font("monospace").TextColor(ColorTextSecondary).NoWrap().Shrink(0)
	})
}

func settingsInlineRow(c *myui.Context, key, title, badge string, control func()) {
	myui.Row(c.Key(key)).
		FillWidth().MinHeight(46).Padding(8, 14).Gap(10).
		AlignItems(myui.Center).
		Children(func() {
			myui.Row(c).Grow(1).Gap(7).AlignItems(myui.Center).Children(func() {
				myui.Text(c, title).FontSize(12.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
				settingsKeyCap(c, badge)
			})
			control()
		})
}

func settingsToggleInlineRow(c *myui.Context, key, title, badge string, checked bool, onToggle func()) {
	row := myui.Row(c.Key(key)).
		FillWidth().Height(44).Padding(0, 14).Gap(10).
		AlignItems(myui.Center).
		Cursor(myui.CursorPointer).
		Label(title)
	if row.Hovered() {
		row.Background(myui.RGBA(255, 255, 255, 0.04))
	}
	row.Children(func() {
		myui.Row(c).Grow(1).Gap(7).AlignItems(myui.Center).Children(func() {
			myui.Text(c, title).FontSize(12.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
			settingsKeyCap(c, badge)
		})

		sw := myui.Box(c.Key(key + "-switch")).Size(40, 22).Radius(11)
		targetT := float32(0.0)
		if checked {
			targetT = 1.0
		}
		knobT := sw.Animate("knob", targetT, 140*time.Millisecond)
		sw.Draw(func(p *myui.Painter, r myui.Rect) {
			trackCol := myui.RGBA(255, 255, 255, 0.16).Mix(ColorAccentCyan, knobT)
			knobX := r.X + 2.5 + knobT*(r.W-22.0)
			p.Fill(r, trackCol, 11)
			p.Fill(myui.Rect{X: knobX, Y: r.Y + 2.5, W: 17, H: 17}, ColorTextPrimary, 8.5)
		})
	})
	if row.Clicked() && onToggle != nil {
		onToggle()
	}
}
