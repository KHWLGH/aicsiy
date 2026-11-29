package ui

import (
	"fmt"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

// buildBottomDock renders the floating bottom pill in Inspect mode (< | > | - 100% + | i)
// or delegates to the Quick Edit dock in Edit mode.
func (a *AppUI) buildBottomDock(c *myui.Context, stageW, stageH, imgW, imgH float32, insets app.SafeInsets) {
	st := a.State
	if st.PureCanvas || !st.HasImage() {
		return
	}

	if st.Mode == app.ModeQuickEdit && a.buildQuickEditDock != nil {
		a.buildQuickEditDock(c, stageW, stageH, imgW, imgH, insets)
		return
	}

	pct := st.Viewport.Percent(stageW, stageH, imgW, imgH, insets)
	canNav := st.Playlist.Len() > 1

	// Centered bottom floating Liquid Glass pill (matches Blueprint Fig. 1)
	wrapper := myui.Row(c.Key("bottom-dock-wrap")).
		Absolute().Bottom(16).Left(0).Right(0).
		Justify(myui.Center).
		PassThrough()

	wrapper.Children(func() {
		pill := myui.Row(c.Key("bottom-nav-pill")).
			Height(40).Padding(4, 8).Gap(4).
			AlignItems(myui.Center).
			Radius(20).
			Material(PillGlass(false)).
			Border(1, ColorPillBorder)

		pill.Children(func() {
			// Previous image (<)
			if pillIconBtn(c, "nav-prev", IconChevronLeft, false, !canNav, "Previous image (← / A)").Clicked() && canNav {
				st.PrevImage()
			}
			// Next image (>)
			if pillIconBtn(c, "nav-next", IconChevronRight, false, !canNav, "Next image (→ / D)").Clicked() && canNav {
				st.NextImage()
			}

			pillDivider(c)

			// Zoom out (-)
			if pillIconBtn(c, "zoom-out", IconMinus, false, false, "Zoom out (-)").Clicked() && imgW > 0 {
				cx, cy := st.Viewport.AnchorCenter(stageW, stageH, imgW, imgH, insets)
				st.Viewport.ZoomAt(cx, cy, stageW, stageH, imgW, imgH, 0.8, insets)
			}

			// Zoom percentage readout (click toggles Fit / 1:1)
			zoomLbl := fmt.Sprintf("%d%%", pct)
			zoomTip := fmt.Sprintf("%d / %d — Click to toggle Fit / 1:1", st.Playlist.Index()+1, st.Playlist.Len())
			pctBtn := myui.Box(c.Key("zoom-pct")).
				MinWidth(52).Height(28).Padding(0, 8).Radius(14).Center().
				Cursor(myui.CursorPointer).
				Tooltip(zoomTip).
				Label(zoomLbl)
			if pctBtn.Hovered() {
				pctBtn.Background(ColorPillHover)
			}
			pctBtn.Children(func() {
				myui.Text(c, zoomLbl).FontSize(12.5).FontWeight(500).FontFeatures("tnum").TextColor(ColorTextPrimary).SingleLine()
			})
			if pctBtn.Clicked() && imgW > 0 {
				cx, cy := st.Viewport.AnchorCenter(stageW, stageH, imgW, imgH, insets)
				st.Viewport.ToggleFitOrActual(cx, cy, stageW, stageH, imgW, imgH, insets)
			}

			// Zoom in (+)
			if pillIconBtn(c, "zoom-in", IconPlus, false, false, "Zoom in (+)").Clicked() && imgW > 0 {
				cx, cy := st.Viewport.AnchorCenter(stageW, stageH, imgW, imgH, insets)
				st.Viewport.ZoomAt(cx, cy, stageW, stageH, imgW, imgH, 1.25, insets)
			}

			pillDivider(c)

			// Inspector drawer toggle (i)
			if pillIconBtn(c, "toggle-info", IconInfo, st.SidebarOpen, false, "Toggle inspector sidebar (I)").Clicked() {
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
		Size(30, 30).Radius(15).Center().
		Tooltip(tip).
		Label(tip)
	if !disabled {
		btn.Cursor(myui.CursorPointer)
	}
	fg := ColorTextPrimary
	if disabled {
		fg = ColorTextMuted
	} else if active {
		btn.Background(ColorAccentSoft)
		fg = ColorAccentCyan
	} else if btn.Hovered() {
		btn.Background(ColorPillHover)
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(15, 15).TextColor(fg)
	})
	return btn
}
