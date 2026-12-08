package ui

import (
	"time"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

const (
	bottomDockBottomOffset = float32(14)
	bottomDockHeight       = float32(38)
	bottomDockPadding      = float32(4)
	bottomDockRadius       = bottomDockHeight / 2                   // 19
	bottomDockIconSize     = bottomDockHeight - 2*bottomDockPadding // 30: concentric R15 = R19 - 4
	bottomDockCompactH     = float32(36)
	bottomDockCompactPad   = float32(4)
	bottomDockCompactR     = bottomDockCompactH / 2                      // 18
	bottomDockCompactIcon  = bottomDockCompactH - 2*bottomDockCompactPad // 28: concentric R14 = R18 - 4
)

// buildBottomDock renders the sole floating Apple HIG Liquid Glass Navigation capsule in Inspect mode
// (< > | 100% | Rotate | Filmstrip · Grid · Info), a hover-reveal exit pill in Pure Canvas mode,
// or delegates to the contextual Quick Edit / Annotate bottom dock.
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
				Height(bottomDockCompactH).Padding(bottomDockCompactPad).Gap(4).
				AlignItems(myui.Center).Radius(bottomDockCompactR)
			dockHov := dock.Hovered()
			target := float32(0.0)
			if pureBottomHot || dockHov {
				target = 1.0
			}
			alpha := dock.Animate("pure-exit-alpha", target, 160*time.Millisecond)
			if alpha >= 0.01 {
				a.styleStagePill(dock, bottomDockCompactR, true, false, false)
			}
			dock.Opacity(alpha)
			if alpha < 0.05 {
				dock.IgnoreInput(true)
			}
			dock.Children(func() {
				if canNav {
					if pillIconBtn(c, "pure-nav-prev", IconChevronLeft, bottomDockCompactIcon, false, false, a.tipSC(tr.PrevImageTip, app.ShortcutPrevImage)).Clicked() {
						st.PrevImage()
					}
				}
				exitBtn := myui.Row(c.Key("pure-exit-btn")).
					Height(bottomDockCompactIcon).Padding(0, 11).Gap(6).
					AlignItems(myui.Center).
					Cursor(myui.CursorPointer).
					Label(exitLbl)
				StyleMattePill(exitBtn, bottomDockCompactIcon/2, false, exitBtn.Hovered())
				exitBtn.Children(func() {
					myui.Icon(c, IconArrowLeft).Size(13, 13).TextColor(ColorTextPrimary).Shrink(0)
					myui.Text(c, exitLbl).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
				})
				if exitBtn.Clicked() {
					st.PureCanvas = false
				}
				if canNav {
					if pillIconBtn(c, "pure-nav-next", IconChevronRight, bottomDockCompactIcon, false, false, a.tipSC(tr.NextImageTip, app.ShortcutNextImage)).Clicked() {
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
	pillH, pillR, pad, gap, dividerMargin, iconSize := bottomDockHeight, bottomDockRadius, bottomDockPadding, float32(2), float32(5), bottomDockIconSize
	if compact {
		pillH, pillR, pad, gap, dividerMargin, iconSize = bottomDockCompactH, bottomDockCompactR, bottomDockCompactPad, 1, 3, bottomDockCompactIcon
	}
	canNav := st.Playlist.Len() > 1
	tr := a.tr()

	wrapper := myui.Row(c.Key("bottom-dock-wrap")).
		Absolute().Bottom(bottomDockBottomOffset).Left(0).Right(0).
		Justify(myui.Center).
		PassThrough()

	wrapper.Children(func() {
		roaming := st.Viewport.IsRoaming(stageW, stageH, imgW, imgH, insets)
		// Zero drop shadow per NSGlassEffectView HIG spec; uniform padding enforces exact capsule concentricity.
		pill := myui.Row(c.Key("bottom-nav-pill")).
			Height(pillH).Padding(pad).Gap(gap).
			AlignItems(myui.Center).
			Transition(myui.ElementTransition{
				Duration: 140 * time.Millisecond,
				Enter:    &myui.Motion{Y: 10},
			})
		a.styleStagePill(pill, pillR, roaming, false, false)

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
	myui.Box(c).Width(1).Height(16).Margin(0, margin).Background(myui.RGBA(255, 255, 255, 0.12))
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
	fg := myui.RGBA(245, 245, 247, 0.90)
	if disabled {
		btn.Radius(size / 2)
		fg = myui.RGBA(245, 245, 247, 0.30)
	} else {
		StyleMattePill(btn, size/2, active, hovered)
		if active {
			// Crisp neutral luminous selection inside darkroom glass (no saturated chromatic cast next to photo).
			btn.Background(myui.RGBA(255, 255, 255, 0.21)).Border(1, myui.RGBA(255, 255, 255, 0.22))
			fg = myui.Hex("#FFFFFF")
		} else if hovered {
			fg = ColorTextPrimary
		}
	}
	btn.Center().Children(func() {
		myui.Icon(c, ico).Size(15, 15).TextColor(fg)
	})
	return btn
}
