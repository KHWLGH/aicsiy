package ui

import (
	"fmt"
	"math"
	"runtime"

	"aicsiy/internal/app"

	"github.com/egoist/mygo/plugins/glass"
	myui "github.com/egoist/mygo/ui"
)

// buildSettingsCenter renders the dedicated two-column macOS System Settings-style window:
//   - Left navigation rail uses macOS high-opacity dark sidebar vibrancy (subtle depth, zero color bleed)
//   - Right content pane uses 100% opaque macOS dark windowBackgroundColor (#1E1E22) + grouped matte cards
//     so underlying bright/colorful photos never distract or bleed into preference controls.
func (a *AppUI) buildSettingsCenter(c *myui.Context) {
	st := a.State
	tr := a.tr()

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("settings-backdrop")).
			Absolute().Fill().
			Center().
			Padding(28).
			Background(myui.RGBA(8, 9, 12, 0.68)).
			Modal()

		backdrop.Children(func() {
			panel := myui.Row(c.Key("settings-panel")).
				Width(736).Height(528).
				Radius(16).Clip().
				Material(glass.Blur{Radius: 28}).
				Border(1, ColorModalBorder).
				Shadow(0, 26, 68, 0, ColorModalShadow).
				Role(myui.RoleDialog).
				Label(tr.SettingsTitle)

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside() {
				st.SettingsOpen = false
				return
			}

			panel.Children(func() {
				// 1. Left macOS Sidebar Rail (high-opacity dark vibrancy — zero bright photo interference)
				myui.Column(c.Key("settings-nav-rail")).
					Width(204).FillHeight().Shrink(0).
					Padding(18, 12, 16, 12).Gap(4).
					Background(ColorSettingsSidebarBg).
					Children(func() {
						myui.Row(c).FillWidth().Padding(2, 8, 12, 8).Gap(9).AlignItems(myui.Center).Children(func() {
							if brandIconBitmap != nil {
								myui.Image(c, brandIconBitmap).Size(24, 24).Radius(6)
							}
							myui.Column(c).Gap(1).Children(func() {
								myui.Text(c, tr.SettingsTitle).FontSize(14).Bold().TextColor(ColorTextPrimary).SingleLine()
								myui.Text(c, "aicsiy · v0.7.0").FontSize(10.5).Font("monospace").TextColor(ColorTextMuted).SingleLine()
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
								FillWidth().Height(36).Padding(0, 11).Gap(9).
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
							}
							nav.Children(func() {
								myui.Icon(c, item.ico).Size(14, 14).TextColor(icoCol)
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

						rstBtn := myui.Row(c.Key("settings-reset-btn")).
							FillWidth().Height(32).Padding(0, 10).Gap(6).
							AlignItems(myui.Center).Justify(myui.Center).
							Cursor(myui.CursorPointer).
							Label(tr.SetResetDefaults)
						StyleSubtleBtn(rstBtn, 8, false, rstBtn.Hovered())
						rstBtn.Children(func() {
							myui.Icon(c, IconReset).Size(12, 12).TextColor(ColorTextSecondary)
							myui.Text(c, tr.SetResetDefaults).FontSize(11.5).TextColor(ColorTextSecondary).SingleLine()
						})
						if rstBtn.Clicked() {
							st.Settings = app.DefaultSettings()
							st.ApplySettings()
							st.PersistSettings()
							c.Toast(a.tr().ToastSettingsReset)
						}
					})

				myui.Box(c).Width(1).FillHeight().Shrink(0).Background(myui.Hex("#111215"))

				// 2. Right Opaque macOS Window Content Pane (#1E1E22 — zero bleed-through from stage photo)
				myui.Column(c.Key("settings-body-col")).Grow(1).FillHeight().MinHeight(0).Background(ColorSettingsContentBg).Children(func() {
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
						FillWidth().Height(54).Padding(0, 20).
						AlignItems(myui.Center).Shrink(0).
						Background(ColorSettingsHeaderBg).
						Children(func() {
							myui.Column(c).Gap(2).Grow(1).Children(func() {
								myui.Text(c, activeTitle).FontSize(15).Bold().TextColor(ColorTextPrimary).SingleLine()
								myui.Text(c, tr.SettingsSubtitle).FontSize(11).TextColor(ColorTextMuted).SingleLine().TruncateMiddle()
							})

							closeBtn := myui.Box(c.Key("settings-close-btn")).
								Size(28, 28).Center().
								Cursor(myui.CursorPointer).
								Tooltip(tr.WinClose + " (Esc)").
								Label(tr.WinClose)
							StyleMattePill(closeBtn, 14, false, closeBtn.Hovered())
							closeBtn.Children(func() {
								myui.Icon(c, IconWinClose).Size(12, 12).TextColor(ColorTextSecondary)
							})
							if closeBtn.Clicked() {
								st.SettingsOpen = false
							}
						})

					myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

					myui.Scroll(c.Key("settings-scroll")).Grow(1).Shrink(1).MinHeight(0).FillWidth().Children(func() {
						myui.Column(c).FillWidth().Padding(16, 20, 22, 20).Gap(10).Children(func() {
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
		track := myui.Row(c).FillWidth().Padding(3).Gap(2)
		StyleSegmentedTrack(track, 9)
		track.Children(func() {
			for _, opt := range langs {
				opt := opt
				act := st.Settings.Language == opt.code
				b := myui.Box(c.Key("lang-opt-" + opt.code)).Grow(1).Height(28).Center().Cursor(myui.CursorPointer).Label(opt.label)
				StyleMattePill(b, 7, act, b.Hovered())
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

	// 2. 3 Clean Darkroom Backdrops (Dark Acrylic Default · Neutral Charcoal · Pure Black — Checkerboard Removed!)
	settingsSectionCard(c, "set-bg", tr.SetBgTitle, tr.SetBgDesc, func() {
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
					sw := myui.Box(c).FillWidth().Height(26).Radius(5).Background(opt.preview).Border(1, myui.RGBA(255, 255, 255, 0.12))
					if opt.bg == app.BgDarkAcrylic {
						sw.Draw(func(p *myui.Painter, r myui.Rect) {
							p.FillGradient(r, myui.LinearGradient{
								Angle: 135,
								From:  myui.RGBA(46, 54, 68, 0.85),
								To:    myui.RGBA(20, 22, 27, 0.92),
							}, 5)
						})
					}
					myui.Text(c, opt.label).FontSize(11.5).TextColor(ColorTextPrimary).SingleLine()
				})
				if card.Clicked() {
					st.SetBgStyle(opt.bg)
				}
			}
		})
	})

	// 3. Navigation Layer Liquid Glass Clarity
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
		track := myui.Row(c).FillWidth().Padding(3).Gap(2)
		StyleSegmentedTrack(track, 9)
		track.Children(func() {
			for _, opt := range opts {
				opt := opt
				act := st.Settings.GlassPreset == opt.p
				b := myui.Box(c.Key("gl-opt-" + opt.key)).Grow(1).Height(28).Center().Cursor(myui.CursorPointer).Label(opt.label)
				StyleMattePill(b, 7, act, b.Hovered())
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

	// 1. Windows "Open With" User-Scope Registration (Windows native integration)
	if runtime.GOOS == "windows" && st.Host != nil {
		assoc := st.Host.IsFileAssociated()
		row := myui.Row(c.Key("set-win-assoc")).FillWidth().Padding(12, 14).Gap(12).AlignItems(myui.Center)
		StyleMatteCard(row, 11)
		row.Children(func() {
			myui.Column(c).Grow(1).Gap(2).Children(func() {
				myui.Text(c, tr.SetWinAssocTitle).FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).SingleLine()
				myui.Text(c, tr.SetWinAssocDesc).FontSize(11).TextColor(ColorTextMuted).SingleLine().TruncateMiddle()
			})
			btnLbl := tr.BtnRegisterAssoc
			if assoc {
				btnLbl = tr.BtnUnregisterAssoc
			}
			btn := myui.Box(c.Key("btn-win-assoc")).Height(30).Padding(0, 12).Center().Cursor(myui.CursorPointer).Label(btnLbl)
			StyleSubtleBtn(btn, 8, !assoc, btn.Hovered())
			btn.Children(func() {
				myui.Text(c, btnLbl).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary).SingleLine()
			})
			if btn.Clicked() {
				if assoc {
					if err := st.Host.UnregisterFileAssociations(); err != nil {
						c.Toast(tr.ToastAssocFailed + err.Error())
					} else {
						c.Toast(tr.ToastAssocRemoved)
					}
				} else {
					if err := st.Host.RegisterFileAssociations(); err != nil {
						c.Toast(tr.ToastAssocFailed + err.Error())
					} else {
						c.Toast(tr.ToastAssocDone)
					}
				}
			}
		})
	}

	// 2. Mouse Wheel Action
	settingsSectionCard(c, "set-wheel", tr.SetWheelTitle, tr.SetWheelDesc, func() {
		opts := []struct {
			m     app.WheelBehavior
			key   string
			label string
		}{
			{app.WheelZoom, "zoom", tr.WheelOptZoom},
			{app.WheelNavigate, "nav", tr.WheelOptNav},
		}
		track := myui.Row(c).FillWidth().Padding(3).Gap(2)
		StyleSegmentedTrack(track, 9)
		track.Children(func() {
			for _, opt := range opts {
				opt := opt
				act := st.Settings.WheelMode == opt.m
				b := myui.Box(c.Key("wh-opt-" + opt.key)).Grow(1).Height(28).Center().Cursor(myui.CursorPointer).Label(opt.label)
				StyleMattePill(b, 7, act, b.Hovered())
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

	// 3. Default Initial Zoom
	settingsSectionCard(c, "set-defzoom", tr.SetDefZoomTitle, tr.SetDefZoomDesc, func() {
		opts := []struct {
			actual bool
			key    string
			label  string
		}{
			{false, "fit", tr.DefZoomFit},
			{true, "1to1", tr.DefZoomActual},
		}
		track := myui.Row(c).FillWidth().Padding(3).Gap(2)
		StyleSegmentedTrack(track, 9)
		track.Children(func() {
			for _, opt := range opts {
				opt := opt
				act := st.Settings.DefaultActual == opt.actual
				b := myui.Box(c.Key("dz-opt-" + opt.key)).Grow(1).Height(28).Center().Cursor(myui.CursorPointer).Label(opt.label)
				StyleMattePill(b, 7, act, b.Hovered())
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

	// 4. Toggles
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
		track := myui.Row(c).FillWidth().Padding(3).Gap(2)
		StyleSegmentedTrack(track, 9)
		track.Children(func() {
			for _, opt := range fmts {
				opt := opt
				act := st.Settings.ExportFormat == opt.ext
				b := myui.Box(c.Key("ef-" + opt.ext)).Grow(1).Height(28).Center().Cursor(myui.CursorPointer).Label(opt.label)
				StyleMattePill(b, 7, act, b.Hovered())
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
				p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: tw, H: 3}, myui.RGBA(255, 255, 255, 0.14), 1.5)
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
				FontSize(12).Font("monospace").FontFeatures("tnum").TextColor(ColorAccentBright).SingleLine()
		})
	})
}

func (a *AppUI) buildSettingsShortcutsPane(c *myui.Context) {
	tr := a.tr()
	cmd := cmdKeySymbol()

	scCard := myui.Column(c.Key("set-sc-card")).FillWidth().Padding(14).Gap(7)
	StyleMatteCard(scCard, 11)
	scCard.Children(func() {
		myui.Text(c, tr.ShortcutsHeading).FontSize(12.5).Bold().TextColor(ColorTextPrimary)
		pairs := [][2]string{
			{"← / → , PgUp / PgDn , Home / End", tr.PrevImageTip + " / " + tr.NextImageTip},
			{"0 / 1 / Double-Click", tr.Fit + " / 1:1"},
			{"Tab / F11", tr.HintPureCanvas + " / " + tr.MenuFullscreen},
			{"I / Alt+Enter / T / P", tr.MenuInspector + " / " + tr.MenuFilmstrip + " / " + tr.Pin},
			{"E / Hold \\", tr.HintQuickEdit + " / " + tr.HoldOriginal},
			{"R / Shift+R / Z / B", tr.RotateCW + " / " + tr.RotateCCW + " / " + tr.MenuBackdrop},
			{cmd + "V / " + cmd + "C / " + cmd + "S", tr.MenuPasteImage + " / " + tr.MenuCopyImage + " / " + tr.SaveCopy},
			{cmd + "K / " + cmd + ", / Delete", tr.HintCommands + " / " + tr.SettingsTitle + " / " + tr.MenuMoveToTrash},
		}
		for _, pr := range pairs {
			myui.Row(c).FillWidth().Padding(3, 0).AlignItems(myui.Center).Children(func() {
				myui.Text(c, pr[1]).Grow(1).FontSize(11.5).TextColor(ColorTextSecondary).SingleLine().TruncateMiddle()
				myui.Box(c).Padding(2, 7).Radius(5).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Children(func() {
					myui.Text(c, pr[0]).FontSize(10.5).Font("monospace").TextColor(ColorTextPrimary).SingleLine()
				})
			})
		}
	})

	fmtCard := myui.Column(c.Key("set-fmt-card")).FillWidth().Padding(14).Gap(8)
	StyleMatteCard(fmtCard, 11)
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
				StyleMatteCard(b, 5)
				b.Children(func() {
					myui.Text(c, ext).FontSize(10).Font("monospace").TextColor(ColorTextSecondary).SingleLine()
				})
			}
		})
	})
}

func settingsSectionCard(c *myui.Context, key, title, desc string, content func()) {
	card := myui.Column(c.Key(key)).FillWidth().Padding(12, 14).Gap(9)
	StyleMatteCard(card, 11)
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
		FillWidth().Padding(11, 14).Gap(12).
		AlignItems(myui.Center).
		Cursor(myui.CursorPointer).
		Label(title)
	StyleSubtleBtn(row, 11, false, row.Hovered())
	row.Children(func() {
		myui.Column(c).Grow(1).Gap(2).Children(func() {
			myui.Text(c, title).FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).SingleLine()
			myui.Text(c, desc).FontSize(11).TextColor(ColorTextMuted).SingleLine().TruncateMiddle()
		})

		sw := myui.Box(c.Key(key + "-switch")).Size(40, 22).Radius(11)
		sw.Draw(func(p *myui.Painter, r myui.Rect) {
			trackCol := myui.RGBA(255, 255, 255, 0.14)
			knobX := r.X + 2.5
			if checked {
				trackCol = ColorAccentCyan
				knobX = r.X + r.W - 19.5
			}
			p.Fill(r, trackCol, 11)
			p.Fill(myui.Rect{X: knobX, Y: r.Y + 2.5, W: 17, H: 17}, ColorTextPrimary, 8.5)
		})
	})
	if row.Clicked() && onToggle != nil {
		onToggle()
	}
}
