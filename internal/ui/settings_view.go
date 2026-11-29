package ui

import (
	"fmt"
	"math"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

// buildSettingsCenter renders the dedicated two-column Apple System Settings-style
// Liquid Glass Settings Center (`设置中心`, Ctrl+, or top-right Gear icon).
func (a *AppUI) buildSettingsCenter(c *myui.Context) {
	st := a.State
	tr := a.tr()

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("settings-backdrop")).
			Absolute().Fill().
			Center().
			Padding(28).
			Background(myui.RGBA(6, 8, 12, 0.56)).
			Modal()

		backdrop.Children(func() {
			panel := myui.Row(c.Key("settings-panel")).
				Width(736).Height(528).
				Radius(22).Clip().
				Material(a.modalGlass()).
				Shadow(0, 28, 68, 0, ColorModalShadow).
				Role(myui.RoleDialog).
				Label(tr.SettingsTitle)

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside() {
				st.SettingsOpen = false
				return
			}

			panel.Children(func() {
				// 1. Left Category Navigation Rail
				myui.Column(c.Key("settings-nav-rail")).
					Width(204).FillHeight().Shrink(0).
					Padding(18, 12, 16, 12).Gap(6).
					Background(myui.RGBA(10, 12, 16, 0.28)).
					Children(func() {
						// Brand Header
						myui.Row(c).FillWidth().Padding(2, 8, 10, 8).Gap(9).AlignItems(myui.Center).Children(func() {
							if brandIconBitmap != nil {
								myui.Image(c, brandIconBitmap).Size(24, 24).Radius(6)
							}
							myui.Column(c).Gap(1).Children(func() {
								myui.Text(c, tr.SettingsTitle).FontSize(14).Bold().TextColor(ColorTextPrimary).SingleLine()
								myui.Text(c, "aicsiy · v0.6.0").FontSize(10.5).Font("monospace").TextColor(ColorTextMuted).SingleLine()
							})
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
							{app.SettingsShortcuts, "cat-sc", IconInfo, tr.CatShortcuts},
						}

						for _, item := range cats {
							item := item
							active := st.SettingsCat == item.cat
							nav := myui.Row(c.Key(item.key)).
								FillWidth().Height(38).Padding(0, 12).Gap(9).
								AlignItems(myui.Center).
								Cursor(myui.CursorPointer).
								Label(item.label)
							hovered := nav.Hovered()
							if active || hovered {
								StyleGlassCard(nav, 11, active, hovered)
							} else {
								nav.Radius(11)
							}
							fg := ColorTextSecondary
							icoCol := ColorTextMuted
							if active {
								fg = ColorTextPrimary
								icoCol = ColorAccentBright
							} else if hovered {
								fg = ColorTextPrimary
								icoCol = ColorAccentCyan
							}
							nav.Children(func() {
								myui.Icon(c, item.ico).Size(14.5, 14.5).TextColor(icoCol)
								t := myui.Text(c, item.label).FontSize(12.5).TextColor(fg).SingleLine()
								if active {
									t.FontWeight(600)
								}
							})
							if nav.Clicked() {
								st.SettingsCat = item.cat
							}
						}

						myui.Spacer(c)

						// Restore Factory Defaults Button
						rstBtn := myui.Row(c.Key("settings-reset-btn")).
							FillWidth().Height(32).Padding(0, 10).Gap(6).
							AlignItems(myui.Center).Justify(myui.Center).
							Cursor(myui.CursorPointer).
							Label(tr.SetResetDefaults)
						StyleGlassCard(rstBtn, 16, false, rstBtn.Hovered())
						rstBtn.Children(func() {
							myui.Icon(c, IconReset).Size(12.5, 12.5).TextColor(ColorTextSecondary)
							myui.Text(c, tr.SetResetDefaults).FontSize(11.5).TextColor(ColorTextSecondary).SingleLine()
						})
						if rstBtn.Clicked() {
							st.Settings = app.DefaultSettings()
							st.ApplySettings()
							st.PersistSettings()
							c.Toast(a.tr().ToastSettingsReset)
						}
					})

				// Hairline vertical divider
				myui.Box(c).Width(1).FillHeight().Shrink(0).Background(ColorDrawerSep)

				// 2. Right Scrollable Settings Content Pane
				myui.Column(c.Key("settings-body-col")).Grow(1).FillHeight().Children(func() {
					// Top Header Bar with Active Category Title + Explicit Close Button
					var activeTitle string
					switch st.SettingsCat {
					case app.SettingsViewing:
						activeTitle = tr.CatViewing
					case app.SettingsExport:
						activeTitle = tr.CatExport
					case app.SettingsShortcuts:
						activeTitle = tr.CatShortcuts
					default:
						activeTitle = tr.CatAppearance
					}

					myui.Row(c.Key("settings-hdr")).
						FillWidth().Height(56).Padding(0, 20).
						AlignItems(myui.Center).Shrink(0).
						Children(func() {
							myui.Column(c).Gap(2).Grow(1).Children(func() {
								myui.Text(c, activeTitle).FontSize(15.5).Bold().TextColor(ColorTextPrimary).SingleLine()
								myui.Text(c, tr.SettingsSubtitle).FontSize(11).TextColor(ColorTextMuted).SingleLine()
							})

							closeBtn := myui.Box(c.Key("settings-close-btn")).
								Size(30, 30).Center().
								Cursor(myui.CursorPointer).
								Tooltip(tr.WinClose + " (Esc)").
								Label(tr.WinClose)
							StyleGlassCard(closeBtn, 15, false, closeBtn.Hovered())
							closeBtn.Children(func() {
								myui.Icon(c, IconWinClose).Size(12.5, 12.5).TextColor(ColorTextPrimary)
							})
							if closeBtn.Clicked() {
								st.SettingsOpen = false
							}
						})

					myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

					myui.Scroll(c.Key("settings-scroll")).Grow(1).FillWidth().Children(func() {
						myui.Column(c).FillWidth().Padding(16, 20, 22, 20).Gap(12).Children(func() {
							switch st.SettingsCat {
							case app.SettingsViewing:
								a.buildSettingsViewingPane(c)
							case app.SettingsExport:
								a.buildSettingsExportPane(c)
							case app.SettingsShortcuts:
								a.buildSettingsShortcutsPane(c)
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

	// 1. Interface Language
	settingsSectionCard(c, "set-lang", tr.SetLangTitle, tr.SetLangDesc, func() {
		langs := []struct {
			code  string
			label string
		}{
			{"auto", tr.SetLangAuto},
			{"zh-Hans", "简体中文"},
			{"en", "English"},
		}
		myui.Row(c).FillWidth().Gap(6).Children(func() {
			for _, opt := range langs {
				opt := opt
				act := st.Settings.Language == opt.code
				b := myui.Box(c.Key("lang-opt-"+opt.code)).Grow(1).Height(32).Center().Cursor(myui.CursorPointer).Label(opt.label)
				StyleGlassCard(b, 16, act, b.Hovered())
				b.Children(func() {
					t := myui.Text(c, opt.label).FontSize(12).TextColor(ColorTextPrimary).SingleLine()
					if act {
						t.FontWeight(600)
					}
				})
				if b.Clicked() {
					st.Settings.Language = opt.code
					st.ApplySettings()
					st.PersistSettings()
				}
			}
		})
	})

	// 2. Darkroom Backdrop Swatch Cards
	settingsSectionCard(c, "set-bg", tr.SetBgTitle, tr.SetBgDesc, func() {
		bgs := []struct {
			bg      app.BgStyle
			key     string
			label   string
			preview myui.Color
		}{
			{app.BgAmbientDarkroom, "amb", tr.BgAmbient, myui.Hex("#1A2738")},
			{app.BgDarkroom, "char", tr.BgDarkroom, ColorDarkroomBg},
			{app.BgPureBlack, "blk", tr.BgPureBlack, ColorPureBlackBg},
			{app.BgChecker, "chk", tr.BgChecker, ColorCheckerLight},
		}
		myui.Row(c).FillWidth().Gap(6).Children(func() {
			for _, opt := range bgs {
				opt := opt
				act := st.BgStyle == opt.bg
				card := myui.Column(c.Key("bg-opt-"+opt.key)).
					Grow(1).Padding(8, 6).Gap(6).
					AlignItems(myui.Center).
					Cursor(myui.CursorPointer).
					Label(opt.label)
				StyleGlassCard(card, 12, act, card.Hovered())
				card.Children(func() {
					sw := myui.Box(c).FillWidth().Height(26).Radius(6).Background(opt.preview).Border(1, ColorPillBorder)
					if opt.bg == app.BgAmbientDarkroom {
						sw.Draw(func(p *myui.Painter, r myui.Rect) {
							p.FillRadialGradient(r, myui.RadialGradient{
								Center: myui.Point{X: 0.7, Y: 0.3},
								Radius: r.W * 0.8,
								Stops: []myui.GradientStop{
									{Color: myui.RGBA(56, 189, 248, 0.45), At: 0},
									{Color: ColorDarkroomBg, At: 1},
								},
								Oklab: true,
							}, 6)
						})
					}
					myui.Text(c, opt.label).FontSize(11).TextColor(ColorTextPrimary).SingleLine()
				})
				if card.Clicked() {
					st.BgStyle = opt.bg
					st.Settings.BgStyle = opt.bg
					st.PersistSettings()
				}
			}
		})
	})

	// 3. Liquid Glass Optical Intensity
	settingsSectionCard(c, "set-glass", tr.SetGlassTitle, tr.SetGlassDesc, func() {
		opts := []struct {
			p     app.GlassPreset
			key   string
			label string
		}{
			{app.GlassStandard, "std", tr.GlassStd},
			{app.GlassVivid, "viv", tr.GlassVivid},
			{app.GlassCrystal, "cry", tr.GlassCrystal},
		}
		myui.Row(c).FillWidth().Gap(6).Children(func() {
			for _, opt := range opts {
				opt := opt
				act := st.Settings.GlassPreset == opt.p
				b := myui.Box(c.Key("gl-opt-"+opt.key)).Grow(1).Height(32).Center().Cursor(myui.CursorPointer).Label(opt.label)
				StyleGlassCard(b, 16, act, b.Hovered())
				b.Children(func() {
					t := myui.Text(c, opt.label).FontSize(12).TextColor(ColorTextPrimary).SingleLine()
					if act {
						t.FontWeight(600)
					}
				})
				if b.Clicked() {
					st.Settings.GlassPreset = opt.p
					st.PersistSettings()
				}
			}
		})
	})

	// 4. Always On Top Toggle
	settingsToggleRow(c, "set-pin", tr.SetPinTitle, tr.SetPinDesc, st.Pinned, func() {
		st.TogglePin()
	})
}

func (a *AppUI) buildSettingsViewingPane(c *myui.Context) {
	st := a.State
	tr := a.tr()

	// 1. Mouse Wheel Action
	settingsSectionCard(c, "set-wheel", tr.SetWheelTitle, tr.SetWheelDesc, func() {
		opts := []struct {
			m     app.WheelBehavior
			key   string
			label string
		}{
			{app.WheelZoom, "zoom", tr.WheelOptZoom},
			{app.WheelNavigate, "nav", tr.WheelOptNav},
		}
		myui.Row(c).FillWidth().Gap(6).Children(func() {
			for _, opt := range opts {
				opt := opt
				act := st.Settings.WheelMode == opt.m
				b := myui.Box(c.Key("wh-opt-"+opt.key)).Grow(1).Height(32).Center().Cursor(myui.CursorPointer).Label(opt.label)
				StyleGlassCard(b, 16, act, b.Hovered())
				b.Children(func() {
					myui.Text(c, opt.label).FontSize(12).TextColor(ColorTextPrimary).SingleLine()
				})
				if b.Clicked() {
					st.Settings.WheelMode = opt.m
					st.PersistSettings()
				}
			}
		})
	})

	// 2. Default Initial Zoom
	settingsSectionCard(c, "set-defzoom", tr.SetDefZoomTitle, tr.SetDefZoomDesc, func() {
		opts := []struct {
			actual bool
			key    string
			label  string
		}{
			{false, "fit", tr.DefZoomFit},
			{true, "1to1", tr.DefZoomActual},
		}
		myui.Row(c).FillWidth().Gap(6).Children(func() {
			for _, opt := range opts {
				opt := opt
				act := st.Settings.DefaultActual == opt.actual
				b := myui.Box(c.Key("dz-opt-"+opt.key)).Grow(1).Height(32).Center().Cursor(myui.CursorPointer).Label(opt.label)
				StyleGlassCard(b, 16, act, b.Hovered())
				b.Children(func() {
					myui.Text(c, opt.label).FontSize(12).TextColor(ColorTextPrimary).SingleLine()
				})
				if b.Clicked() {
					st.Settings.DefaultActual = opt.actual
					st.PersistSettings()
				}
			}
		})
	})

	// 3. Toggles: Pixelated Upscale, Bottom Filmstrip, Zoom Minimap
	settingsToggleRow(c, "set-pixel", tr.SetPixelTitle, tr.SetPixelDesc, st.Settings.Pixelated, func() {
		st.Settings.Pixelated = !st.Settings.Pixelated
		st.Viewport.Pixelated = st.Settings.Pixelated
		st.PersistSettings()
	})
	settingsToggleRow(c, "set-filmstrip", tr.SetFilmstripTitle, tr.SetFilmstripDesc, st.Settings.ShowFilmstrip, func() {
		st.Settings.ShowFilmstrip = !st.Settings.ShowFilmstrip
		st.PersistSettings()
	})
	settingsToggleRow(c, "set-minimap", tr.SetMinimapTitle, tr.SetMinimapDesc, st.Settings.ShowMinimap, func() {
		st.Settings.ShowMinimap = !st.Settings.ShowMinimap
		st.PersistSettings()
	})
}

func (a *AppUI) buildSettingsExportPane(c *myui.Context) {
	st := a.State
	tr := a.tr()

	// 1. Default Export Format
	settingsSectionCard(c, "set-expfmt", tr.SetExportFmtTitle, tr.SetExportFmtDesc, func() {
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
		myui.Row(c).FillWidth().Gap(6).Children(func() {
			for _, opt := range fmts {
				opt := opt
				act := st.Settings.ExportFormat == opt.ext
				b := myui.Box(c.Key("ef-"+opt.ext)).Grow(1).Height(32).Center().Cursor(myui.CursorPointer).Label(opt.label)
				StyleGlassCard(b, 16, act, b.Hovered())
				b.Children(func() {
					myui.Text(c, opt.label).FontSize(12).TextColor(ColorTextPrimary).SingleLine()
				})
				if b.Clicked() {
					st.Settings.ExportFormat = opt.ext
					st.PersistSettings()
				}
			}
		})
	})

	// 2. JPEG Export Quality Slider
	settingsSectionCard(c, "set-jpegq", tr.SetJpegQualTitle, tr.SetJpegQualDesc, func() {
		qf := float64(st.Settings.JPEGQuality)
		prevQ := st.Settings.JPEGQuality
		myui.Row(c).FillWidth().AlignItems(myui.Center).Gap(12).Children(func() {
			sl := myui.SliderBase(c.Key("set-jpegq-slider"), &qf, 60, 100).
				Grow(1).Height(22).Padding(0, 7).
				Cursor(myui.CursorPointer).
				Label(tr.SetJpegQualTitle)
			sl.Draw(func(p *myui.Painter, r myui.Rect) {
				midY := r.Y + r.H/2
				pad := float32(7)
				tw := max(r.W-2*pad, 1)
				tx := r.X + pad
				p.Fill(myui.Rect{X: tx, Y: midY - 2, W: tw, H: 4}, myui.RGBA(255, 255, 255, 0.14), 2)
				t := float32((qf - 60) / 40.0)
				kx := tx + t*tw
				p.Fill(myui.Rect{X: tx, Y: midY - 2, W: kx - tx, H: 4}, ColorAccentCyan, 2)
				p.Fill(myui.Rect{X: kx - 6.5, Y: midY - 6.5, W: 13, H: 13}, ColorTextPrimary, 6.5)
			})
			newQ := int(math.Round(qf))
			if newQ != prevQ {
				st.Settings.JPEGQuality = newQ
				st.PersistSettings()
			}
			myui.Text(c, fmt.Sprintf("%d%%", st.Settings.JPEGQuality)).
				FontSize(12.5).Font("monospace").FontFeatures("tnum").TextColor(ColorAccentCyan).SingleLine()
		})
	})
}

func (a *AppUI) buildSettingsShortcutsPane(c *myui.Context) {
	tr := a.tr()
	cmd := cmdKeySymbol()

	// 1. Keyboard Shortcuts Reference Card
	scCard := myui.Column(c.Key("set-sc-card")).FillWidth().Padding(14).Gap(8)
	StyleGlassCard(scCard, 14, false, false)
	scCard.Children(func() {
		myui.Text(c, tr.ShortcutsHeading).FontSize(12.5).Bold().TextColor(ColorTextPrimary)
		pairs := [][2]string{
			{"← / → , A / D", tr.PrevImageTip + " / " + tr.NextImageTip},
			{"0 / 1 / Double-Click", tr.Fit + " / 1:1"},
			{"Tab / F11", tr.PureCanvasLabel + " / " + tr.MenuFullscreen},
			{"I / T / P", tr.MenuInspector + " / " + tr.MenuFilmstrip + " / " + tr.Pin},
			{"E / Hold \\", tr.QuickEditLabel + " / " + tr.HoldOriginal},
			{"R / Shift+R / Z / B", tr.Rotate + " / " + tr.PixelZoomLabel + " / " + tr.BackdropLabel},
			{cmd + "C / " + cmd + "S / " + cmd + "Shift+S", tr.MenuCopyImage + " / " + tr.SaveCopy + " / " + tr.SaveOverwrite},
			{cmd + "K / " + cmd + ",", tr.CommandsLabel + " / " + tr.SettingsTitle},
		}
		for _, pr := range pairs {
			myui.Row(c).FillWidth().Padding(3, 0).AlignItems(myui.Center).Children(func() {
				myui.Text(c, pr[1]).Grow(1).FontSize(11.5).TextColor(ColorTextSecondary).SingleLine().TruncateMiddle()
				myui.Box(c).Padding(2, 8).Radius(5).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Children(func() {
					myui.Text(c, pr[0]).FontSize(10.5).Font("monospace").TextColor(ColorAccentBright).SingleLine()
				})
			})
		}
	})

	// 2. 28-Format Native Codec Matrix Card
	fmtCard := myui.Column(c.Key("set-fmt-card")).FillWidth().Padding(14).Gap(8)
	StyleGlassCard(fmtCard, 14, false, false)
	fmtCard.Children(func() {
		myui.Text(c, tr.SetFormatsHeading).FontSize(12.5).Bold().TextColor(ColorTextPrimary)
		myui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
			for _, ext := range []string{
				"PNG", "JPEG", "WebP", "BMP", "TIFF", "SVG", "GIF", "APNG",
				"AVIF", "HEIC", "HEIF", "JXL",
				"EXR", "DDS", "TGA", "ICO", "QOI", "KRA", "JXR",
				"CR2", "CR3", "NEF", "ARW", "DNG", "RAF", "ORF", "RW2", "PEF",
			} {
				b := myui.Box(c).Height(22).Padding(0, 8).Center()
				StyleGlassCard(b, 6, false, false)
				b.Children(func() {
					myui.Text(c, ext).FontSize(10).Font("monospace").TextColor(ColorTextSecondary).SingleLine()
				})
			}
		})
	})
}

func settingsSectionCard(c *myui.Context, key, title, desc string, content func()) {
	card := myui.Column(c.Key(key)).FillWidth().Padding(13, 14).Gap(10)
	StyleGlassCard(card, 14, false, false)
	card.Children(func() {
		myui.Column(c).FillWidth().Gap(2).Children(func() {
			myui.Text(c, title).FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).SingleLine()
			myui.Text(c, desc).FontSize(11).TextColor(ColorTextMuted).SingleLine().TruncateMiddle()
		})
		content()
	})
}

func settingsToggleRow(c *myui.Context, key, title, desc string, checked bool, onToggle func()) {
	row := myui.Row(c.Key(key)).
		FillWidth().Padding(12, 14).Gap(12).
		AlignItems(myui.Center).
		Cursor(myui.CursorPointer).
		Label(title)
	StyleGlassCard(row, 14, false, row.Hovered())
	row.Children(func() {
		myui.Column(c).Grow(1).Gap(2).Children(func() {
			myui.Text(c, title).FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).SingleLine()
			myui.Text(c, desc).FontSize(11).TextColor(ColorTextMuted).SingleLine().TruncateMiddle()
		})

		// Custom tactile Liquid Glass Toggle Switch
		sw := myui.Box(c.Key(key + "-switch")).Size(42, 24).Radius(12)
		sw.Draw(func(p *myui.Painter, r myui.Rect) {
			trackCol := myui.RGBA(255, 255, 255, 0.16)
			knobX := r.X + 3
			if checked {
				trackCol = ColorAccentCyan
				knobX = r.X + r.W - 21
			}
			p.Fill(r, trackCol, 12)
			p.Stroke(r, myui.RGBA(255, 255, 255, 0.22), 12, 1)
			p.Fill(myui.Rect{X: knobX, Y: r.Y + 3, W: 18, H: 18}, ColorTextPrimary, 9)
		})
	})
	if row.Clicked() && onToggle != nil {
		onToggle()
	}
}
