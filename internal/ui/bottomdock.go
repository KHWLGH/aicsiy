package ui

import (
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/decoder"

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

// buildBottomDock renders the slim floating Apple HIG Liquid Glass Navigation capsule in Inspect mode:
//   - Multi-image folder:  [ < > | 100% | ↺ ↻ | 🎞 ]  (+ horizontal sibling anim/page micro-capsule when applicable)
//   - Single-image folder: [ 100% | ↺ ↻ ]             (+ horizontal sibling anim/page micro-capsule when applicable)
//
// In Pure Canvas mode it renders the hover-reveal exit pill, or delegates to Quick Edit / Annotate docks.
func (a *AppUI) buildBottomDock(c *myui.Context, stageW, stageH, imgW, imgH float32, insets app.SafeInsets, asset *decoder.Asset, pureBottomHot bool) bool {
	st := a.State
	if !st.HasImage() {
		return false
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
		return false
	}

	if st.Mode == app.ModeAnnotate && a.buildAnnotatePanel != nil {
		a.buildAnnotatePanel(c)
		return false
	}

	if st.Mode == app.ModeQuickEdit && a.buildQuickEditDock != nil {
		a.buildQuickEditDock(c, stageW, stageH, imgW, imgH, insets)
		return false
	}

	compact := stageW < 420
	pillH, pillR, pad, gap, dividerMargin, iconSize := bottomDockHeight, bottomDockRadius, bottomDockPadding, float32(2), float32(5), bottomDockIconSize
	if compact {
		pillH, pillR, pad, gap, dividerMargin, iconSize = bottomDockCompactH, bottomDockCompactR, bottomDockCompactPad, 1, 3, bottomDockCompactIcon
	}
	canNav := st.Playlist.Len() > 1
	tr := a.tr()
	alpha := a.inspectChromeAlpha()
	dockHovered := false

	wrapper := myui.Row(c.Key("bottom-dock-wrap")).
		Absolute().Bottom(bottomDockBottomOffset).Left(0).Right(0).
		Justify(myui.Center).AlignItems(myui.Center).Gap(8).
		PassThrough()
	if alpha < 0.999 {
		wrapper.Opacity(alpha)
	}
	if alpha < 0.05 {
		wrapper.IgnoreInput(true)
	}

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
		if alpha < 0.05 {
			pill.IgnoreInput(true)
		}
		if pill.Hovered() {
			dockHovered = true
		}
		if alpha >= 0.01 {
			a.styleStagePill(pill, pillR, roaming, false, false)
		}

		pill.Children(func() {
			if canNav {
				if pillIconBtn(c, "nav-prev", IconChevronLeft, iconSize, false, false, a.tipSC(tr.PrevImageTip, app.ShortcutPrevImage)).Clicked() {
					st.PrevImage()
				}
				if pillIconBtn(c, "nav-next", IconChevronRight, iconSize, false, false, a.tipSC(tr.NextImageTip, app.ShortcutNextImage)).Clicked() {
					st.NextImage()
				}
				pillDivider(c, dividerMargin)
			}

			a.buildZoomCluster(c, "inspect", stageW, stageH, imgW, imgH, insets, compact)

			pillDivider(c, dividerMargin)

			if pillIconBtn(c, "btn-rotate-ccw", IconRotateCCW, iconSize, false, false, a.tipSC(tr.RotateCCWTip, app.ShortcutRotateCCW)).Clicked() {
				a.rotateCCW()
			}
			if pillIconBtn(c, "btn-rotate-cw", IconRotate, iconSize, false, false, a.tipSC(tr.RotateCWTip, app.ShortcutRotateCW)).Clicked() {
				a.rotateCW()
			}

			if canNav {
				pillDivider(c, dividerMargin)
				if pillIconBtn(c, "toggle-filmstrip", IconFilmstrip, iconSize, st.Settings.ShowFilmstrip, false, a.tipSC(tr.FilmstripTip, app.ShortcutFilmstrip)).Clicked() {
					st.Settings.ShowFilmstrip = !st.Settings.ShowFilmstrip
					st.Settings.FilmstripCustomized = true
					st.PersistSettings()
				}
			}
		})

		if a.buildAnimOrPageSiblingPill(c, stageW, asset, roaming, pillH, pillR, pad, iconSize, alpha) {
			dockHovered = true
		}
	})

	return dockHovered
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
