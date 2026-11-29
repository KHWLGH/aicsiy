package ui

import (
	"fmt"
	"path/filepath"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

// buildTopBar renders the top-left title pill (displaying current image filename + index + back button
// when an image is open, or brand title on Welcome screen), top-right action pill (or Hold \ Original),
// and the top window drag zone inside the Stage column. Returns true if pointer hovers the top strip.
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

	roaming := st.HasImage() && st.Viewport.IsRoaming(stageW, st.StageH, imgW, imgH, insets)
	pillMat := func(interactive bool) myui.Material {
		if roaming {
			return ClearStageGlass(interactive)
		}
		return PillGlass(interactive)
	}

	// Top-right offset: leave 128 DIP for [ - | □ | × ] when drawer is closed; 16 DIP when drawer is open.
	rightOffset := float32(128)
	if st.SidebarOpen {
		rightOffset = 16
	}

	// 1. Top-Left Cluster: Back button (when applicable) + Filename / Brand Title Pill
	if !st.HasImage() {
		// Welcome screen: Brand capsule
		brandPill := myui.Row(c.Key("brand-pill")).
			Absolute().Top(12).Left(16).
			Height(34).Padding(0, 14).Gap(8).
			AlignItems(myui.Center).
			Radius(17).
			Material(PillGlass(true)).
			Shadow(0, 8, 24, 0, ColorPillShadow).
			Cursor(myui.CursorPointer).
			Tooltip(tr.OpenImageAction)
		if brandPill.Hovered() {
			topHovered = true
		}
		brandPill.Children(func() {
			if brandIconBitmap != nil {
				myui.Image(c, brandIconBitmap).Size(17, 17).Radius(4)
			}
			myui.Text(c, "aicsiy").FontSize(12.5).Bold().TextColor(ColorTextPrimary).SingleLine()
			myui.Text(c, "— "+tr.BrandSubtitle).FontSize(12).TextColor(ColorTextSecondary).SingleLine()
		})
		if brandPill.Clicked() {
			a.openFilePicker()
		}

		// Welcome screen top-right: only controls that actually work without an image (Language + Pin)
		utilPill := myui.Row(c.Key("welcome-util-pill")).
			Absolute().Top(12).Right(rightOffset).
			Height(34).Padding(3, 5).Gap(2).
			AlignItems(myui.Center).
			Radius(17).
			Material(PillGlass(false)).
			Shadow(0, 8, 24, 0, ColorPillShadow)
		if utilPill.Hovered() {
			topHovered = true
		}
		utilPill.Children(func() {
			if pillTextBtn(c, "btn-lang-top", st.Lang.DisplayName(), false, false, tr.CmdSwitchLang).Clicked() {
				st.ToggleLang()
				c.Toast(a.tr().ToastLangSwitched)
			}
			if pillTextBtn(c, "btn-pin", tr.Pin, st.Pinned, st.Pinned, tr.PinTip).Clicked() {
				st.TogglePin()
				if st.Pinned {
					c.Toast(tr.ToastPinned)
				} else {
					c.Toast(tr.ToastUnpinned)
				}
			}
		})
		return topHovered
	}

	// Image is open: build left cluster [Back Button] + [Current Image Filename Pill]
	curPath := st.Playlist.Current()
	fileName := filepath.Base(curPath)
	modified := a.Recipe.IsModified() || st.Viewport.Rotation90 != 0 || a.hasAnnotations()

	// Cap title pill width gracefully so it never collides with right action pills even on narrow windows.
	maxTitleW := max(stageW-rightOffset-380, 140)
	if st.Mode == app.ModeQuickEdit {
		maxTitleW = max(stageW-rightOffset-340, 140)
	}

	leftCluster := myui.Row(c.Key("top-left-cluster")).
		Absolute().Top(12).Left(16).
		Gap(8).AlignItems(myui.Center).
		PassThrough()

	leftCluster.Children(func() {
		// Hierarchical Back button:
		// - Annotate active -> exits Annotate back to Crop/QuickEdit
		// - QuickEdit active -> exits QuickEdit back to Inspect
		// - Inspect active -> closes image cleanly back to Welcome Home
		if st.Mode == app.ModeQuickEdit {
			backLabel := tr.BackToInspect
			if a.Recipe.AnnotateActive {
				backLabel = tr.DoneAnnotate
			}
			backBtn := myui.Row(c.Key("top-back-btn")).
				Height(34).Padding(0, 12).Gap(6).
				AlignItems(myui.Center).
				Radius(17).
				Material(pillMat(true)).
				Shadow(0, 8, 24, 0, ColorPillShadow).
				Cursor(myui.CursorPointer).
				Tooltip(backLabel + " (Esc)").
				Label(backLabel)
			if backBtn.Hovered() {
				topHovered = true
			}
			backBtn.Children(func() {
				myui.Icon(c, IconArrowLeft).Size(14, 14).TextColor(ColorAccentCyan)
				myui.Text(c, backLabel).FontSize(12).FontWeight(600).TextColor(ColorTextPrimary).SingleLine()
			})
			if backBtn.Clicked() {
				if a.Recipe.AnnotateActive {
					a.Recipe.AnnotateActive = false
					a.Recipe.CropActive = true
				} else {
					st.ExitQuickEdit()
				}
			}
		} else {
			homeBtn := myui.Box(c.Key("top-home-btn")).
				Size(34, 34).Radius(17).Center().
				Material(pillMat(true)).
				Shadow(0, 8, 24, 0, ColorPillShadow).
				Cursor(myui.CursorPointer).
				Tooltip(tr.BackToHome).
				Label(tr.BackToHome)
			if homeBtn.Hovered() {
				topHovered = true
			}
			homeBtn.Children(func() {
				myui.Icon(c, IconArrowLeft).Size(14, 14).TextColor(ColorTextSecondary)
			})
			if homeBtn.Clicked() {
				st.CloseImage()
				return
			}
		}

		// Current Image Name Title Pill (User Decision #4!)
		titleTip := fmt.Sprintf("%s (%d / %d)\n%s", curPath, st.Playlist.Index()+1, st.Playlist.Len(), tr.TitleClickTip)
		titlePill := myui.Row(c.Key("title-pill")).
			Height(34).MaxWidth(maxTitleW).Padding(0, 12).Gap(7).
			AlignItems(myui.Center).
			Radius(17).
			Material(pillMat(true)).
			Shadow(0, 8, 24, 0, ColorPillShadow).
			Cursor(myui.CursorPointer).
			Tooltip(titleTip)
		if titlePill.Hovered() {
			topHovered = true
		}
		titlePill.Children(func() {
			if brandIconBitmap != nil {
				myui.Image(c, brandIconBitmap).Size(16, 16).Radius(4)
			}
			myui.Text(c, fileName).
				FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).
				SingleLine().TruncateMiddle().Shrink(1)
			if st.Playlist.Len() > 1 {
				myui.Text(c, fmt.Sprintf("%d/%d", st.Playlist.Index()+1, st.Playlist.Len())).
					FontSize(11).Font("monospace").FontFeatures("tnum").TextColor(ColorTextMuted).SingleLine()
			}
			if modified {
				myui.Row(c).Padding(2, 6).Radius(8).Gap(4).AlignItems(myui.Center).Background(ColorAccentSoft).Children(func() {
					myui.Box(c).Size(5, 5).Radius(2.5).Background(ColorAccentCyan)
					myui.Text(c, tr.EditedBadge).FontSize(10).FontWeight(600).TextColor(ColorAccentCyan).SingleLine()
				})
			}
		})
		if titlePill.Clicked() {
			st.PaletteOpen = true
		}
	})

	// 2. Top-Right Action Capsule inside Stage
	if st.Mode == app.ModeQuickEdit {
		holding := c.KeyDown(myui.KeyBackslash)
		origPill := myui.Row(c.Key("orig-pill")).
			Absolute().Top(12).Right(rightOffset).
			Height(34).Padding(0, 14).Gap(6).
			AlignItems(myui.Center).
			Radius(17).
			Material(pillMat(true)).
			Shadow(0, 8, 24, 0, ColorPillShadow).
			Cursor(myui.CursorPointer).
			Tooltip(tr.HoldOriginalTip)
		if origPill.Hovered() {
			topHovered = true
		}
		a.origPillPressed = origPill.Pressed()
		if holding || a.origPillPressed {
			a.CompareHoldActive = true
			origPill.Border(1.2, myui.RGBA(56, 189, 248, 0.72))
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
		Material(pillMat(false)).
		Shadow(0, 8, 24, 0, ColorPillShadow)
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
			if st.Pinned {
				c.Toast(tr.ToastPinned)
			} else {
				c.Toast(tr.ToastUnpinned)
			}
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
