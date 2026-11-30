package ui

import (
	"fmt"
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
		wrap := myui.Row(c.Key("pure-exit-wrap")).
			Absolute().Bottom(18).Left(0).Right(0).
			Justify(myui.Center).
			PassThrough()
		wrap.Children(func() {
			exitBtn := myui.Row(c.Key("pure-exit-pill")).
				Height(36).Padding(0, 16).Gap(6).
				AlignItems(myui.Center).
				Cursor(myui.CursorPointer).
				Label(tr.ExitPureCanvas)
			exitHov := exitBtn.Hovered()
			a.styleStagePill(exitBtn, 18, true, exitHov, false)
			target := float32(0.0)
			if pureBottomHot || exitHov {
				target = 1.0
			}
			alpha := exitBtn.Animate("pure-exit-alpha", target, 160*time.Millisecond)
			exitBtn.Opacity(alpha)
			if alpha < 0.05 {
				exitBtn.IgnoreInput(true)
			}
			exitBtn.Children(func() {
				myui.Icon(c, IconArrowLeft).Size(13, 13).TextColor(ColorAccentCyan).Shrink(0)
				myui.Text(c, tr.ExitPureCanvas).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
			})
			if exitBtn.Clicked() {
				st.PureCanvas = false
			}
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

	pct := st.Viewport.Percent(stageW, stageH, imgW, imgH, insets)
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
			Height(42).Padding(4, 10).Gap(4).
			AlignItems(myui.Center).
			Transition(myui.ElementTransition{
				Duration: 180 * time.Millisecond,
				Enter:    &myui.Motion{Y: 14, Opacity: 0},
			})
		a.styleStagePill(pill, 21, roaming, false, false)

		pill.Children(func() {
			if pillIconBtn(c, "nav-prev", IconChevronLeft, false, !canNav, tr.PrevImageTip).Clicked() && canNav {
				st.PrevImage()
			}
			if pillIconBtn(c, "nav-next", IconChevronRight, false, !canNav, tr.NextImageTip).Clicked() && canNav {
				st.NextImage()
			}

			pillDivider(c)

			if pillIconBtn(c, "zoom-out", IconMinus, false, false, tr.ZoomOutTip).Clicked() && imgW > 0 {
				cx, cy := st.Viewport.AnchorCenter(stageW, stageH, imgW, imgH, insets)
				st.Viewport.ZoomAt(cx, cy, stageW, stageH, imgW, imgH, 0.8, insets)
			}

			zoomLbl := fmt.Sprintf("%d%%", pct)
			zoomTip := fmt.Sprintf("%d / %d — %s", st.Playlist.Index()+1, st.Playlist.Len(), tr.ZoomPctTip)
			pctBtn := myui.Box(c.Key("zoom-pct")).
				MinWidth(54).Height(28).Padding(0, 8).Radius(14).Center().
				Cursor(myui.CursorPointer).
				Tooltip(zoomTip).
				Label(zoomLbl)
			if pctBtn.Hovered() {
				pctBtn.Background(ColorPillHover)
			}
			pctBtn.Children(func() {
				myui.Text(c, zoomLbl).FontSize(12.5).FontWeight(600).FontFeatures("tnum").TextColor(ColorTextPrimary).NoWrap().Shrink(0)
			})
			if pctBtn.Clicked() && imgW > 0 {
				cx, cy := st.Viewport.AnchorCenter(stageW, stageH, imgW, imgH, insets)
				st.Viewport.ToggleFitOrActual(cx, cy, stageW, stageH, imgW, imgH, insets)
			}

			if pillIconBtn(c, "zoom-in", IconPlus, false, false, tr.ZoomInTip).Clicked() && imgW > 0 {
				cx, cy := st.Viewport.AnchorCenter(stageW, stageH, imgW, imgH, insets)
				st.Viewport.ZoomAt(cx, cy, stageW, stageH, imgW, imgH, 1.25, insets)
			}

			pillDivider(c)

			if pillIconBtn(c, "btn-rotate-ccw", IconRotateCCW, false, false, tr.RotateCCWTip).Clicked() {
				st.Viewport.RotateCCW()
				a.Recipe.Crop = a.Recipe.Crop.RotateCCW()
			}
			if pillIconBtn(c, "btn-rotate-cw", IconRotate, false, false, tr.RotateCWTip).Clicked() {
				st.Viewport.RotateCW()
				a.Recipe.Crop = a.Recipe.Crop.RotateCW()
			}

			pillDivider(c)

			if canNav {
				if pillIconBtn(c, "toggle-filmstrip", IconFilmstrip, st.Settings.ShowFilmstrip, false, tr.FilmstripTip).Clicked() {
					st.Settings.ShowFilmstrip = !st.Settings.ShowFilmstrip
					st.PersistSettings()
				}
			}

			if pillIconBtn(c, "toggle-info", IconInfo, st.SidebarOpen, false, tr.InspectorTip).Clicked() {
				st.ToggleSidebar()
			}
		})
	})
}

func pillDivider(c *myui.Context) {
	myui.Box(c).Width(1).Height(16).Margin(0, 4).Background(ColorHairline)
}

func pillIconBtn(c *myui.Context, key string, ico *myui.SVG, active, disabled bool, tip string) myui.Element {
	btn := myui.Box(c.Key(key)).
		Size(30, 30).
		Tooltip(tip).
		Label(tip)
	if !disabled {
		btn.Cursor(myui.CursorPointer)
	}
	hovered := !disabled && btn.Hovered()
	fg := ColorTextPrimary
	if disabled {
		btn.Radius(15)
		fg = ColorTextMuted
	} else {
		StyleMattePill(btn, 15, active, hovered)
		if active {
			fg = ColorAccentBright
		}
	}
	btn.Center().Children(func() {
		myui.Icon(c, ico).Size(15, 15).TextColor(fg)
	})
	return btn
}
