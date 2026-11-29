package ui

import (
	"fmt"
	"path/filepath"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

// buildTopBar renders the top-left brand pill, top-right action pill (or Hold \ Original in Edit mode),
// and the top window drag zone inside the Stage column. Returns true if the pointer hovers the top strip.
func (a *AppUI) buildTopBar(c *myui.Context, stageW, imgW, imgH float32, insets app.SafeInsets) bool {
	st := a.State
	tr := a.tr()

	// Invisible drag handle spanning the safe top margin so users can drag the frameless window easily.
	dragStrip := myui.Box(c.Key("top-drag-strip")).
		Absolute().Top(0).Left(0).Right(0).Height(topStripHeight).
		DragWindow()
	topHovered := dragStrip.Hovered()

	if st.PureCanvas {
		return topHovered
	}

	// Top-left: Brand capsule ("aicsiy — All I Can See Is You")
	brandTip := tr.OpenImageAction
	if cur := st.Playlist.Current(); cur != "" {
		brandTip = fmt.Sprintf("%s (%d / %d)", filepath.Base(cur), st.Playlist.Index()+1, st.Playlist.Len())
	}
	brandPill := myui.Row(c.Key("brand-pill")).
		Absolute().Top(12).Left(16).
		Height(34).Padding(0, 14).Gap(6).
		AlignItems(myui.Center).
		Radius(17).
		Material(PillGlass(true)).
		Border(1, ColorPillBorder).
		Cursor(myui.CursorPointer).
		Tooltip(brandTip)
	if brandPill.Hovered() {
		topHovered = true
		brandPill.Border(1, ColorPillBorderHi)
	}
	brandPill.Children(func() {
		myui.Text(c, "aicsiy").FontSize(12.5).Bold().TextColor(ColorTextPrimary).SingleLine()
		myui.Text(c, "— "+tr.BrandSubtitle).FontSize(12).TextColor(ColorTextSecondary).SingleLine()
	})
	if brandPill.Clicked() {
		a.openFilePicker()
	}

	// Top-right action capsule inside the Stage.
	rightOffset := float32(128)
	if st.SidebarOpen {
		rightOffset = 16
	}

	if st.Mode == app.ModeQuickEdit {
		// Quick Edit top-right pill: "Hold \ Original"
		holding := c.KeyDown(myui.KeyBackslash)
		origPill := myui.Row(c.Key("orig-pill")).
			Absolute().Top(12).Right(rightOffset).
			Height(34).Padding(0, 14).Gap(6).
			AlignItems(myui.Center).
			Radius(17).
			Material(PillGlass(true)).
			Border(1, ColorPillBorder).
			Cursor(myui.CursorPointer).
			Tooltip(tr.HoldOriginalTip)
		if origPill.Hovered() {
			topHovered = true
		}
		a.origPillPressed = origPill.Pressed()
		if holding || a.origPillPressed {
			a.CompareHoldActive = true
			origPill.Border(1, ColorAccentCyan)
		} else {
			a.CompareHoldActive = false
		}
		origPill.Children(func() {
			lblColor := ColorTextSecondary
			if a.CompareHoldActive {
				lblColor = ColorAccentCyan
			}
			myui.Text(c, tr.HoldPrefix).FontSize(12).TextColor(lblColor).SingleLine()
			myui.Box(c).Padding(1, 6).Radius(5).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Children(func() {
				myui.Text(c, `\`).FontSize(11.5).Font("monospace").TextColor(ColorTextPrimary).SingleLine()
			})
			myui.Text(c, tr.HoldOriginal).FontSize(12).TextColor(ColorTextPrimary).SingleLine()
		})
		return topHovered
	}

	// Default Inspect mode top-right pill: Fit | 1:1 | Rotate | Pin | Edit
	actionPill := myui.Row(c.Key("action-pill")).
		Absolute().Top(12).Right(rightOffset).
		Height(34).Padding(3, 5).Gap(2).
		AlignItems(myui.Center).
		Radius(17).
		Material(PillGlass(false)).
		Border(1, ColorPillBorder)
	if actionPill.Hovered() {
		topHovered = true
	}

	isActual := !st.Viewport.FitMode && st.Viewport.Percent(stageW, st.StageH, imgW, imgH, insets) == 100

	actionPill.Children(func() {
		if pillTextBtn(c, "btn-fit", tr.Fit, st.Viewport.FitMode, false, tr.FitTip).Clicked() {
			st.Viewport.Fit()
		}
		if pillTextBtn(c, "btn-1to1", tr.ActualSize, isActual, false, tr.ActualSizeTip).Clicked() {
			if imgW > 0 && imgH > 0 {
				st.Viewport.SetActualSize(-1, -1, stageW, st.StageH, imgW, imgH, insets)
			}
		}
		if pillTextBtn(c, "btn-rotate", tr.Rotate, st.Viewport.Rotation90 != 0, false, tr.RotateTip).Clicked() {
			st.Viewport.RotateCW()
		}
		if pillTextBtn(c, "btn-pin", tr.Pin, st.Pinned, st.Pinned, tr.PinTip).Clicked() {
			st.TogglePin()
		}
		if pillTextBtn(c, "btn-edit", tr.Edit, st.Mode == app.ModeQuickEdit, false, tr.EditTip).Clicked() {
			st.ToggleQuickEdit()
		}
	})

	return topHovered
}

func pillTextBtn(c *myui.Context, key, label string, active, accent bool, tip string) myui.Element {
	btn := myui.Box(c.Key(key)).
		Height(26).Padding(0, 10).Radius(13).Center().
		Cursor(myui.CursorPointer).
		Tooltip(tip).
		Label(label)
	textColor := ColorTextSecondary
	if active {
		if accent {
			btn.Background(ColorAccentSoft)
			textColor = ColorAccentCyan
		} else {
			btn.Background(ColorPillActive)
			textColor = ColorTextPrimary
		}
	} else if btn.Hovered() {
		btn.Background(ColorPillHover)
		textColor = ColorTextPrimary
	}
	btn.Children(func() {
		t := myui.Text(c, label).FontSize(12).TextColor(textColor).SingleLine()
		if active {
			t.FontWeight(600)
		}
	})
	return btn
}
