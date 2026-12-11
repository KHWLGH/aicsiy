package ui

import (
	"fmt"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/decoder"

	myui "github.com/egoist/mygo/ui"
)

const (
	bottomBarHeight        = float32(40) // Balanced docked Inspect studio status/control bar (symmetric with 40px top bar)
	editBottomBarHeight    = float32(52) // Unified full-width docked QuickEdit / Crop / Annotate bottom bar (matches right footer!)
	bottomDockBottomOffset = float32(0)
	bottomDockHeight       = bottomBarHeight
	bottomDockPadding      = float32(4)
	bottomDockRadius       = RadiusContainer // 8 (used for Pure Canvas floating exit bar)
	bottomDockBtnRadius    = RadiusControl   // 6
	bottomDockIconSize     = float32(28)
	bottomDockCompactH     = float32(36)
	bottomDockCompactPad   = float32(4)
	bottomDockCompactR     = RadiusContainer // 8
	bottomDockCompactIcon  = float32(24)
)

// buildBottomDock renders the unified full-width docked bottom console (with optional docked
// 54px filmstrip band directly above it in Inspect mode), or delegates to Quick Edit / Annotate
// docked bars, or renders the minimal Pure Canvas hover-reveal exit bar.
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
			Absolute().Bottom(16).Left(0).Right(0).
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
				a.styleAcrylicDock(dock, bottomDockCompactR, false, false)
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
					Height(bottomDockCompactIcon).Padding(0, 10).Gap(6).
					AlignItems(myui.Center).
					Cursor(myui.CursorPointer).
					Label(exitLbl)
				StyleMattePill(exitBtn, bottomDockBtnRadius, false, exitBtn.Hovered())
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

	compact := stageW < 480
	iconSize := bottomDockIconSize
	if compact {
		iconSize = bottomDockCompactIcon
	}
	canNav := st.Playlist.Len() > 1
	tr := a.tr()
	alpha := a.inspectChromeAlpha()
	dockHovered := false

	// Unified full-width docked bottom deck (optional 54px filmstrip band + 40px status/control bar)
	deck := myui.Column(c.Key("bottom-dock-wrap")).
		Absolute().Bottom(0).Left(0).Right(0).
		AlignItems(myui.Stretch)
	if alpha < 0.999 {
		deck.Opacity(alpha)
	}
	if alpha < 0.05 {
		deck.IgnoreInput(true)
	}
	if deck.Hovered() {
		dockHovered = true
	}

	deck.Children(func() {
		if canNav && alpha >= 0.01 {
			if a.buildDockedFilmstripBand(c, stageW) {
				dockHovered = true
			}
		}

		bar := myui.Box(c.Key("bottom-nav-pill")).
			FillWidth().Height(bottomBarHeight)
		if alpha >= 0.01 {
			a.styleDockedChromeBar(bar, true, false)
		}

		bar.Children(func() {
			// Edge row for left metadata & right zoom/view controls
			myui.Row(c.Key("bottom-nav-edges")).
				Fill().Padding(0, 14).Gap(12).AlignItems(myui.Center).
				Children(func() {
					// Left: crisp minimal dimensions + subtle format badge (zero "·" concatenation)
					myui.Row(c).Grow(1).MinWidth(0).Gap(7).AlignItems(myui.Center).Children(func() {
						if asset != nil && stageW >= 580 {
							w, h := asset.SourceDimensions()
							if w > 0 && h > 0 {
								myui.Text(c, fmt.Sprintf("%d × %d", w, h)).
									FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextMuted).
									NoWrap().Shrink(0)
								if stageW >= 700 && asset.Format != "" {
									myui.Box(c).Padding(1, 5).Radius(4).Background(ColorControlFillBg).Shrink(0).Children(func() {
										myui.Text(c, string(asset.Format)).
											FontSize(9.5).FontWeight(600).Font(FontMono).TextColor(ColorTextSecondary).NoWrap()
									})
								}
							}
						}
					})

					// Right: clean bare zoom slider + percentage + filmstrip & pure canvas
					myui.Row(c).Justify(myui.End).Gap(4).AlignItems(myui.Center).Shrink(0).Children(func() {
						a.buildInlineZoomBar(c, stageW, stageH, imgW, imgH, insets)
						myui.Box(c).Width(6).Shrink(0)
						if canNav {
							if pillIconBtn(c, "toggle-filmstrip", IconFilmstrip, iconSize, st.Settings.ShowFilmstrip, false, a.tipSC(tr.FilmstripTip, app.ShortcutFilmstrip)).Clicked() {
								st.Settings.ShowFilmstrip = !st.Settings.ShowFilmstrip
								st.Settings.FilmstripCustomized = true
								st.PersistSettings()
							}
						}
						if pillIconBtn(c, "btn-pure-canvas", IconFullscreen, iconSize, false, false, a.tipSC(tr.OpenViewPureCanvas, app.ShortcutPureCanvas)).Clicked() {
							st.PureCanvas = true
						}
					})
				})

			// Mathematically centered (stageW / 2) navigation & orientation cluster aligned dead-center under filmstrip
			myui.Row(c.Key("bottom-nav-center")).
				Absolute().Top(0).Bottom(0).Left(0).Right(0).
				Justify(myui.Center).AlignItems(myui.Center).PassThrough().
				Children(func() {
					myui.Row(c).Gap(2).AlignItems(myui.Center).Shrink(0).Children(func() {
						if canNav {
							if pillIconBtn(c, "nav-prev", IconChevronLeft, iconSize, false, false, a.tipSC(tr.PrevImageTip, app.ShortcutPrevImage)).Clicked() {
								st.PrevImage()
							}
							if pillIconBtn(c, "nav-next", IconChevronRight, iconSize, false, false, a.tipSC(tr.NextImageTip, app.ShortcutNextImage)).Clicked() {
								st.NextImage()
							}
							myui.Box(c).Width(10).Shrink(0)
						}
						if pillIconBtn(c, "btn-rotate-ccw", IconRotateCCW, iconSize, false, false, a.tipSC(tr.RotateCCWTip, app.ShortcutRotateCCW)).Clicked() {
							a.rotateCCW()
						}
						if pillIconBtn(c, "btn-rotate-cw", IconRotate, iconSize, false, false, a.tipSC(tr.RotateCWTip, app.ShortcutRotateCW)).Clicked() {
							a.rotateCW()
						}
						if a.buildAnimOrPageInlineControls(c, stageW, asset, iconSize) {
							dockHovered = true
						}
					})
				})
		})
	})

	return dockHovered
}

func pillDivider(c *myui.Context, margin float32) {
	myui.Box(c).Width(1).Height(15).Margin(0, margin).Background(myui.RGBA(255, 255, 255, 0.09)).Shrink(0)
}

func pillIconBtn(c *myui.Context, key string, ico *myui.SVG, size float32, active, disabled bool, tip string) myui.Element {
	btn := myui.Box(c.Key(key)).
		Size(size, size).Shrink(0).
		Tooltip(tip).
		Label(tip)
	if !disabled {
		btn.Cursor(myui.CursorPointer)
	}
	hovered := !disabled && btn.Hovered()
	fg := myui.RGBA(245, 245, 246, 0.68)
	if disabled {
		btn.Radius(bottomDockBtnRadius)
		fg = myui.RGBA(245, 245, 246, 0.24)
	} else {
		btn.Radius(bottomDockBtnRadius).Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true})
		if active {
			btn.Background(ColorActiveNeutralBg).Border(1, ColorActiveNeutralBorder)
			fg = ColorTextPrimary
		} else if hovered {
			btn.Background(ColorChromeHoverBg)
			fg = ColorTextPrimary
		}
	}
	btn.Center().Children(func() {
		myui.Icon(c, ico).Size(14, 14).TextColor(fg)
	})
	return btn
}
