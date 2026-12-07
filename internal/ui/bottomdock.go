package ui

import (
	"time"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

// buildBottomDock renders the floating Apple HIG Navigation-Layer bottom capsule in Inspect mode
// (< | > | - 100% + | Filmstrip | Info), a hover-reveal exit pill in Pure Canvas mode,
// or delegates to Blueprint Fig. 2's Quick Edit dock (4 round buttons + floating semicircular dial).
func (a *AppUI) buildBottomDock(c *myui.Context, stageW, stageH, imgW, imgH float32, insets app.SafeInsets, pureBottomHot bool) {
	st := a.State
	if !st.HasImage() {
		return
	}

	if st.PureCanvas {
		tr := a.tr()
		canNav := st.Playlist.Len() > 1
		exitLbl := a.tipSC(tr.ExitPureCanvas, app.ShortcutPureCanvas)
		wrap := myui.Row(c.Key("pure-exit-wrap")).
			Absolute().Bottom(18).Left(0).Right(0).
			Justify(myui.Center).
			PassThrough()
		wrap.Children(func() {
			dock := myui.Row(c.Key("pure-exit-pill")).
				Height(36).Padding(4, 8).Gap(6).
				AlignItems(myui.Center).Radius(18)
			dockHov := dock.Hovered()
			target := float32(0.0)
			if pureBottomHot || dockHov {
				target = 1.0
			}
			alpha := dock.Animate("pure-exit-alpha", target, 160*time.Millisecond)
			if alpha >= 0.01 {
				a.styleStagePill(dock, 18, true, false, false)
			}
			dock.Opacity(alpha)
			if alpha < 0.05 {
				dock.IgnoreInput(true)
			}
			dock.Children(func() {
				if canNav {
					if pillIconBtn(c, "pure-nav-prev", IconChevronLeft, 28, false, false, a.tipSC(tr.PrevImageTip, app.ShortcutPrevImage)).Clicked() {
						st.PrevImage()
					}
				}
				exitBtn := myui.Row(c.Key("pure-exit-btn")).
					Height(28).Padding(0, 10).Gap(6).
					AlignItems(myui.Center).
					Cursor(myui.CursorPointer).
					Label(exitLbl)
				StyleMattePill(exitBtn, 14, false, exitBtn.Hovered())
				exitBtn.Children(func() {
					myui.Icon(c, IconArrowLeft).Size(13, 13).TextColor(ColorAccentCyan).Shrink(0)
					myui.Text(c, exitLbl).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
				})
				if exitBtn.Clicked() {
					st.PureCanvas = false
				}
				if canNav {
					if pillIconBtn(c, "pure-nav-next", IconChevronRight, 28, false, false, a.tipSC(tr.NextImageTip, app.ShortcutNextImage)).Clicked() {
						st.NextImage()
					}
				}
			})
		})
		return
	}

	if st.Mode == app.ModeAnnotate && a.buildAnnotatePanel != nil {
		a.buildAnnotatePanel(c)
		return
	}

	if st.Mode == app.ModeQuickEdit && a.buildQuickEditDock != nil {
		a.buildQuickEditDock(c, stageW, stageH, imgW, imgH, insets)
		return
	}

	compact := stageW < 420
	pad, gap, dividerMargin, iconSize := float32(9), float32(3), float32(4), float32(30)
	if compact {
		pad, gap, dividerMargin, iconSize = 6, 1, 2, 28
	}
	canNav := st.Playlist.Len() > 1
	tr := a.tr()

	wrapper := myui.Row(c.Key("bottom-dock-wrap")).
		Absolute().Bottom(14).Left(0).Right(0).
		Justify(myui.Center).
		PassThrough()

	wrapper.Children(func() {
		roaming := st.Viewport.IsRoaming(stageW, stageH, imgW, imgH, insets)
		// Zero drop shadow per NSGlassEffectView HIG spec
		pill := myui.Row(c.Key("bottom-nav-pill")).
			Height(40).Padding(4, pad).Gap(gap).
			AlignItems(myui.Center).
			Transition(myui.ElementTransition{
				Duration: 140 * time.Millisecond,
				Enter:    &myui.Motion{Y: 10},
			})
		if compact {
			pill.Padding(3, pad)
		}
		a.styleStagePill(pill, 20, roaming, false, false)

		pill.Children(func() {
			if pillIconBtn(c, "nav-prev", IconChevronLeft, iconSize, false, !canNav, a.tipSC(tr.PrevImageTip, app.ShortcutPrevImage)).Clicked() && canNav {
				st.PrevImage()
			}
			if pillIconBtn(c, "nav-next", IconChevronRight, iconSize, false, !canNav, a.tipSC(tr.NextImageTip, app.ShortcutNextImage)).Clicked() && canNav {
				st.NextImage()
			}

			pillDivider(c, dividerMargin)

			a.buildZoomCluster(c, "inspect", stageW, stageH, imgW, imgH, insets, compact)

			pillDivider(c, dividerMargin)

			if pillIconBtn(c, "btn-rotate-ccw", IconRotateCCW, iconSize, false, false, a.tipSC(tr.RotateCCWTip, app.ShortcutRotateCCW)).Clicked() {
				a.rotateCCW()
			}
			if pillIconBtn(c, "btn-rotate-cw", IconRotate, iconSize, false, false, a.tipSC(tr.RotateCWTip, app.ShortcutRotateCW)).Clicked() {
				a.rotateCW()
			}

			pillDivider(c, dividerMargin)

			if canNav {
				if pillIconBtn(c, "toggle-filmstrip", IconFilmstrip, iconSize, st.Settings.ShowFilmstrip, false, a.tipSC(tr.FilmstripTip, app.ShortcutFilmstrip)).Clicked() {
					st.Settings.ShowFilmstrip = !st.Settings.ShowFilmstrip
					st.PersistSettings()
				}
				if pillIconBtn(c, "toggle-gallery", IconGrid, iconSize, st.GalleryOpen, false, a.tipSC(tr.MenuGallery, app.ShortcutGallery)).Clicked() {
					a.openGallery()
				}
			}

			if pillIconBtn(c, "toggle-info", IconInfo, iconSize, st.SidebarOpen, false, a.tipSC(tr.InspectorTip, app.ShortcutInspector)).Clicked() {
				st.ToggleSidebar()
			}
		})
	})
}

func pillDivider(c *myui.Context, margin float32) {
	myui.Box(c).Width(1).Height(15).Margin(0, margin).Background(myui.RGBA(255, 255, 255, 0.14))
}

func pillIconBtn(c *myui.Context, key string, ico *myui.SVG, size float32, active, disabled bool, tip string) myui.Element {
	btn := myui.Box(c.Key(key)).
		Size(size, size).
		Tooltip(tip).
		Label(tip)
	if !disabled {
		btn.Cursor(myui.CursorPointer)
	}
	hovered := !disabled && btn.Hovered()
	fg := ColorTextPrimary
	if disabled {
		btn.Radius(size / 2)
		fg = ColorTextMuted
	} else {
		StyleMattePill(btn, size/2, active, hovered)
		if active {
			fg = ColorAccentBright
		}
	}
	btn.Center().Children(func() {
		myui.Icon(c, ico).Size(15, 15).TextColor(fg)
	})
	return btn
}
