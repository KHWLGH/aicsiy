package ui

import (
	"fmt"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/decoder"

	myui "github.com/egoist/mygo/ui"
)

const (
	bottomBarHeight       = float32(40)   // Balanced docked Inspect studio status/control bar (symmetric with 40px top bar)
	editBottomBarHeight   = float32(52)   // Unified full-width docked QuickEdit / Crop / Annotate bottom bar (matches right footer!)
	bottomDockBtnRadius   = RadiusControl // 6
	bottomDockIconSize    = float32(28)
	bottomDockCompactH    = float32(36)
	bottomDockCompactPad  = float32(4)
	bottomDockCompactR    = RadiusContainer // 8
	bottomDockCompactIcon = float32(24)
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
		canNav := st.Mode == app.ModeInspect && st.Playlist.Len() > 1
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
					if pillIconBtn(c, "pure-nav-prev", IconChevronLeft, bottomDockCompactIcon, false, a.tipSC(tr.PrevImageTip, app.ShortcutPrevImage)).Clicked() {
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
					if pillIconBtn(c, "pure-nav-next", IconChevronRight, bottomDockCompactIcon, false, a.tipSC(tr.NextImageTip, app.ShortcutNextImage)).Clicked() {
						st.NextImage()
					}
				}
			})
		})
		return false
	}

	roaming := st.Viewport.IsRoaming(stageW, stageH, imgW, imgH, insets)
	if st.Mode == app.ModeAnnotate {
		a.buildAnnotatePanelView(c)
		return false
	}

	if st.Mode == app.ModeQuickEdit {
		a.buildQuickEditDockView(c, stageW)
		return false
	}

	layoutW := a.effectiveLayoutStageW(stageW)
	compact := layoutW < 480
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
			if a.buildDockedFilmstripBand(c, stageW, roaming) {
				dockHovered = true
			}
		}

		if st.Compare.Active {
			if a.buildCompareBottomBar(c, stageW, stageH, insets, layoutW, iconSize, alpha) {
				dockHovered = true
			}
			return
		}

		bar := myui.Box(c.Key("bottom-nav-pill")).
			FillWidth().Height(bottomBarHeight)
		if alpha >= 0.01 {
			a.styleDockedChromeBar(bar, false, false)
		}

		bar.Children(func() {
			hasInlineMedia := asset != nil && (asset.AnimDecoder != nil || asset.HasPages())
			centerHalfW := iconSize + 1 + 10
			if canNav {
				centerHalfW = iconSize*2 + 10 + 10
			}
			leftBudget := max(layoutW*0.5-centerHalfW-14, 0)

			// Edge row for left metadata (+ anchored anim/page controls) & right zoom/view controls
			myui.Row(c.Key("bottom-nav-edges")).
				Fill().Padding(0, 14).Gap(12).AlignItems(myui.Center).
				Children(func() {
					// Left: crisp minimal dimensions + format badge + contextual anim/multi-page controls
					// anchored left-aligned so the centered [<][>]|[↺][↻] cluster NEVER shifts on format changes.
					myui.Row(c).Grow(1).MinWidth(0).Gap(7).AlignItems(myui.Center).Children(func() {
						showMeta := false
						usedLeftW := float32(0)
						if asset != nil {
							w, h := asset.SourceDimensions()
							showDim := w > 0 && h > 0 && ((!hasInlineMedia && layoutW >= 580) || (hasInlineMedia && leftBudget >= 280))
							showFmt := asset.Format != "" && ((!hasInlineMedia && layoutW >= 700 && showDim) || (hasInlineMedia && leftBudget >= 195))
							if showDim {
								myui.Text(c, fmt.Sprintf("%d × %d", w, h)).
									FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextMuted).
									NoWrap().Shrink(0)
								usedLeftW += 86
								showMeta = true
							}
							if showFmt {
								myui.Box(c).Padding(1, 5).Radius(4).Background(ColorControlFillBg).Shrink(0).Children(func() {
									myui.Text(c, string(asset.Format)).
										FontSize(9.5).FontWeight(600).Font(FontMono).TextColor(ColorTextSecondary).NoWrap()
								})
								usedLeftW += 44
								showMeta = true
							}
						}
						if hasInlineMedia {
							remBudget := max(leftBudget-usedLeftW, 0)
							if a.buildAnimOrPageInlineControls(c, remBudget, asset, iconSize, showMeta) {
								dockHovered = true
							}
						}
					})

					// Right: clean bare zoom slider + percentage + filmstrip & pure canvas
					myui.Row(c).Justify(myui.End).Gap(4).AlignItems(myui.Center).Shrink(0).Children(func() {
						a.buildInlineZoomBar(c, stageW, stageH, imgW, imgH, insets)
						myui.Box(c).Width(6).Shrink(0)
						if canNav {
							if pillIconBtn(c, "toggle-filmstrip", IconFilmstrip, iconSize, st.Settings.ShowFilmstrip, a.tipSC(tr.FilmstripTip, app.ShortcutFilmstrip)).Clicked() {
								st.Settings.ShowFilmstrip = !st.Settings.ShowFilmstrip
								st.Settings.FilmstripCustomized = true
								st.PersistSettings()
							}
						}
						if pillIconBtn(c, "btn-pure-canvas", IconFullscreen, iconSize, false, a.tipSC(tr.OpenViewPureCanvas, app.ShortcutPureCanvas)).Clicked() {
							st.PureCanvas = true
						}
					})
				})

			// Mathematically centered (stageW / 2) navigation & orientation cluster permanently locked
			// dead-center under filmstrip (zero horizontal shift across static, animated, and multi-page files).
			myui.Row(c.Key("bottom-nav-center")).
				Absolute().Top(0).Bottom(0).Left(0).Right(0).
				Justify(myui.Center).AlignItems(myui.Center).PassThrough().
				Children(func() {
					myui.Row(c).Gap(2).AlignItems(myui.Center).Shrink(0).Children(func() {
						if canNav {
							if pillIconBtn(c, "nav-prev", IconChevronLeft, iconSize, false, a.tipSC(tr.PrevImageTip, app.ShortcutPrevImage)).Clicked() {
								st.PrevImage()
							}
							if pillIconBtn(c, "nav-next", IconChevronRight, iconSize, false, a.tipSC(tr.NextImageTip, app.ShortcutNextImage)).Clicked() {
								st.NextImage()
							}
							pillDivider(c, 6)
						}
						if pillIconBtn(c, "btn-rotate-ccw", IconRotateCCW, iconSize, false, a.tipSC(tr.RotateCCWTip, app.ShortcutRotateCCW)).Clicked() {
							a.rotateCCW()
						}
						if pillIconBtn(c, "btn-rotate-cw", IconRotate, iconSize, false, a.tipSC(tr.RotateCWTip, app.ShortcutRotateCW)).Clicked() {
							a.rotateCW()
						}
					})
				})
		})
	})

	return dockHovered
}

func pillDivider(c *myui.Context, margin float32) {
	myui.Box(c).Width(1).Height(15).Margin(0, margin).Background(ColorDividerPipe).Shrink(0)
}

func pillIconBtn(c *myui.Context, key string, ico *myui.SVG, size float32, active bool, tip string) myui.Element {
	btn := myui.Box(c.Key(key)).
		Size(size, size).Shrink(0).
		Tooltip(tip).
		Label(tip).Cursor(myui.CursorPointer).
		Radius(bottomDockBtnRadius).Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true})
	fg := ColorIconPrimary
	if active {
		btn.Background(ColorActiveNeutralBg)
		fg = ColorTextPrimary
	} else if btn.Hovered() {
		btn.Background(ColorChromeHoverBg)
		fg = ColorTextPrimary
	}
	btn.Center().Children(func() {
		myui.Icon(c, ico).Size(14, 14).TextColor(fg)
	})
	return btn
}
