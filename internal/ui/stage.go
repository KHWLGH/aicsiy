package ui

import (
	"fmt"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/resources"

	myui "github.com/egoist/mygo/ui"
)

var brandIconBitmap, _ = myui.DecodeBitmapScaled(resources.IconPNG, 160)

// StageState stores ephemeral pointer gesture state for panning & post-upload pixel release.
type StageState struct {
	panning        bool
	lastX          float32
	lastY          float32
	displayedID    string
	drawnFrames    int
	lastRotation90 int
	dragOver       bool
}

// buildStage renders the darkroom stage (respecting Safe Stage Inset in Fit mode and full-bleed
// refraction roaming in Zoom > Fit mode), welcome drop zone, floating annotation bar, filmstrip,
// corner minimap, and bottom navigation / Quick Edit dial dock.
func (a *AppUI) buildStage(c *myui.Context, stageW, stageH float32) (imgW, imgH float32, insets app.SafeInsets, topHovered, roaming bool) {
	st := a.State
	insets = st.ActiveInsets()
	st.StageW = stageW
	st.StageH = stageH

	entryState, asset, loadErr := st.CurrentAsset()
	if asset != nil {
		imgW, imgH = a.displayedBaseSize(float32(asset.Width), float32(asset.Height))
		if asset.Thumb != nil && a.thumbStore != nil {
			a.thumbStore.Seed(asset.Path, asset.Thumb)
		}
		roaming = st.Viewport.IsRoaming(stageW, stageH, imgW, imgH, insets)
	}

	curPath := st.Playlist.Current()
	if curPath != a.stage.displayedID {
		a.stage.displayedID = curPath
		a.stage.drawnFrames = 0
	}

	stage := myui.Box(c.Key("stage-root")).
		Grow(1).FillHeight().Clip()

	// Smoothly animate Safe Stage insets across Inspect / QuickEdit / Annotate / Filmstrip / PureCanvas
	insetsAnim := myui.Animation{Duration: 160 * time.Millisecond, Ease: myui.EaseOut}
	insets = app.SafeInsets{
		Top:    stage.AnimateTo("inset-top", insets.Top, insetsAnim),
		Bottom: stage.AnimateTo("inset-bottom", insets.Bottom, insetsAnim),
		Left:   stage.AnimateTo("inset-left", insets.Left, insetsAnim),
		Right:  stage.AnimateTo("inset-right", insets.Right, insetsAnim),
	}
	if asset != nil {
		roaming = st.Viewport.IsRoaming(stageW, stageH, imgW, imgH, insets)
	}

	// Fallback stage-wide wheel/pinch zoom so scrolling over any stage overlay (Crop handles, Split curtain, etc.)
	// zooms smoothly around the cursor even when sibling overlays sit above stage-canvas.
	stage.HandleInput(func(ev myui.InputEvent) bool {
		if !st.HasImage() || imgW <= 0 || imgH <= 0 {
			return false
		}
		switch ev.Kind {
		case myui.InputZoom:
			if ev.Scale > 0 {
				st.Viewport.ZoomAt(ev.X, ev.Y, stageW, stageH, imgW, imgH, ev.Scale, insets)
			}
			return true
		case myui.InputScroll:
			ctrlHeld := ev.Mods&myui.Cmd != 0 || ev.Mods&myui.Ctrl != 0
			altHeld := ev.Mods&myui.Alt != 0
			if !ev.Precise && !ctrlHeld && !altHeld && st.Settings.WheelMode == app.WheelNavigate && st.Mode == app.ModeInspect {
				if ev.DY > 0 || ev.DX > 0 {
					st.NextImage()
				} else if ev.DY < 0 || ev.DX < 0 {
					st.PrevImage()
				}
				return true
			}
			if !ev.Precise || ctrlHeld || altHeld || st.Viewport.FitMode {
				a.handleCanvasWheelZoom(ev, stageW, stageH, imgW, imgH, insets)
				return true
			}
			st.Viewport.Pan(-ev.DX, -ev.DY, stageW, stageH, imgW, imgH, insets)
			return true
		}
		return false
	})

	// Drag-and-drop image files directly onto the stage.
	if files := stage.DroppedFiles(); len(files) > 0 {
		a.guardUnsavedBeforeSwitch(func() { st.OpenPaths(files) })
	}
	a.stage.dragOver = stage.FileDragOver()
	if a.stage.dragOver {
		stage.Border(2, ColorAccentCyan)
	}

	stage.Children(func() {
		// 1. Canvas surface (image presentation + wheel/pinch/pan + crop/split/annotation overlays)
		a.buildCanvasSurface(c, stageW, stageH, imgW, imgH, insets, entryState, asset, loadErr, roaming)

		// 2. Top floating chrome (brand/filename pill + back button + action pill + drag strip)
		topHovered = a.buildTopBar(c, stageW, imgW, imgH, insets)

		// 3. Bottom floating folder thumbnail filmstrip (when >1 image in Inspect mode)
		a.buildFilmstrip(c, stageW, imgW, imgH, insets)

		// 4. Bottom dock (Inspect pill, Quick Edit Glass-Wheel+Axle dock, Dedicated Annotate 10-tool dock, or Pure Canvas exit)
		pureBottomHot := false
		if st.PureCanvas {
			if _, py, ok := stage.PointerPosition(); ok && py >= stageH-76 {
				pureBottomHot = true
			}
		}
		a.buildBottomDock(c, stageW, stageH, imgW, imgH, insets, pureBottomHot)
	})

	// 6. Right-click Liquid Glass Context Menu anchored anywhere on the stage
	a.buildStageContextMenu(c, stage, stageW, stageH, imgW, imgH, insets)

	// After at least 1 painted frame of a static bitmap, release CPU pixel buffers cleanly on main thread.
	if asset != nil && asset.Bitmap != nil {
		if a.stage.drawnFrames >= 1 {
			asset.MarkDisplayed()
		}
		a.stage.drawnFrames++
	}

	return imgW, imgH, insets, topHovered, roaming
}

func (a *AppUI) buildCanvasSurface(
	c *myui.Context,
	stageW, stageH, imgW, imgH float32,
	insets app.SafeInsets,
	entryState cache.EntryState,
	asset *decoder.Asset,
	loadErr error,
	roaming bool,
) {
	st := a.State
	if !st.HasImage() {
		a.buildEmptyState(c)
		return
	}

	if entryState == cache.StateLoading || entryState == cache.StateEmpty {
		myui.Column(c.Key("stage-loading")).Fill().Center().Gap(10).DragWindow().Children(func() {
			myui.Spinner(c)
			myui.Text(c, a.tr().DecodingImage).FontSize(12.5).TextColor(ColorTextSecondary)
		})
		return
	}

	if entryState == cache.StateError || asset == nil {
		tr := a.tr()
		msg := tr.DecodeFailed
		if loadErr != nil {
			msg = loadErr.Error()
		}
		myui.Column(c.Key("stage-error")).Fill().Center().Gap(10).DragWindow().Children(func() {
			myui.Text(c, tr.DecodeFailed).FontSize(15).Bold().TextColor(ColorTextPrimary)
			myui.Text(c, msg).FontSize(12).TextColor(ColorTextMuted)
			openBtn := myui.Box(c.Key("err-open-btn")).
				Margin(8, 0, 0, 0).Height(34).Padding(0, 16).Center().
				Cursor(myui.CursorPointer)
			a.styleStagePill(openBtn, 17, false, openBtn.Hovered(), false)
			openBtn.Children(func() {
				myui.Text(c, tr.ChooseAnother).FontSize(12.5).TextColor(ColorTextPrimary)
			})
			if openBtn.Clicked() {
				a.openFilePicker()
			}
		})
		return
	}

	dispRect := st.Viewport.DisplayRect(stageW, stageH, imgW, imgH, insets)

	// Interactive full-stage viewport canvas (supports zoom & pan across Inspect, QuickEdit, and Annotate!)
	canvas := myui.Box(c.Key("stage-canvas")).Absolute().Fill()
	spaceHeld := c.KeyDown(myui.KeySpace) && !a.annotateUI.EditingText && !c.FocusTakesText()
	canPan := !st.Viewport.FitMode && (st.Mode == app.ModeInspect || spaceHeld || (st.Mode == app.ModeAnnotate && a.annotateUI.Tool == 0))
	if a.stage.panning {
		canvas.Cursor(myui.CursorGrabbing)
	} else if canPan {
		canvas.Cursor(myui.CursorGrab)
	}

	canvas.HandleInput(func(ev myui.InputEvent) bool {
		if imgW <= 0 || imgH <= 0 {
			return false
		}
		switch ev.Kind {
		case myui.InputZoom:
			if ev.Scale > 0 {
				st.Viewport.ZoomAt(ev.X, ev.Y, stageW, stageH, imgW, imgH, ev.Scale, insets)
			}
			return true
		case myui.InputScroll:
			ctrlHeld := ev.Mods&myui.Cmd != 0 || ev.Mods&myui.Ctrl != 0
			altHeld := ev.Mods&myui.Alt != 0
			// In QuickEdit & Annotate workspaces, mouse wheel ALWAYS zooms smoothly around cursor!
			if !ev.Precise && !ctrlHeld && !altHeld && st.Settings.WheelMode == app.WheelNavigate && st.Mode == app.ModeInspect {
				if ev.DY > 0 || ev.DX > 0 {
					st.NextImage()
				} else if ev.DY < 0 || ev.DX < 0 {
					st.PrevImage()
				}
				return true
			}
			if !ev.Precise || ctrlHeld || altHeld {
				a.handleCanvasWheelZoom(ev, stageW, stageH, imgW, imgH, insets)
				return true
			}
			if !st.Viewport.FitMode {
				st.Viewport.Pan(-ev.DX, -ev.DY, stageW, stageH, imgW, imgH, insets)
				return true
			}
			return false
		case myui.InputPointerDown:
			if ev.Button == 0 && ev.Clicks >= 2 && (st.Mode == app.ModeInspect || st.Mode == app.ModeAnnotate) {
				a.stage.panning = false
				st.Viewport.ToggleFitOrActual(ev.X, ev.Y, stageW, stageH, imgW, imgH, insets)
				return true
			}
			if (ev.Button == 0 && !st.Viewport.FitMode && (st.Mode == app.ModeInspect || spaceHeld || st.Mode == app.ModeAnnotate)) || ev.Button == 2 {
				a.stage.panning = true
				a.stage.lastX = ev.X
				a.stage.lastY = ev.Y
				return true
			}
		case myui.InputPointerMove:
			if a.stage.panning {
				dx := ev.X - a.stage.lastX
				dy := ev.Y - a.stage.lastY
				a.stage.lastX = ev.X
				a.stage.lastY = ev.Y
				st.Viewport.Pan(dx, dy, stageW, stageH, imgW, imgH, insets)
				return true
			}
		case myui.InputPointerUp:
			if a.stage.panning {
				a.stage.panning = false
				return true
			}
		}
		return false
	})

	canvas.Draw(func(p *myui.Painter, r myui.Rect) {
		dst := myui.Rect{
			X: r.X + dispRect.X,
			Y: r.Y + dispRect.Y,
			W: dispRect.W,
			H: dispRect.H,
		}

		if !roaming && !st.PureCanvas {
			p.Shadow(dst, 2, 0, 12, 32, 0, ColorPhotoShadow)
		}

		drawContent := func() {
			if a.drawImageHook != nil && asset.Bitmap != nil {
				a.drawImageHook(p, r, dst, asset)
				if !roaming && !st.PureCanvas {
					p.Stroke(dst, myui.RGBA(255, 255, 255, 0.08), 0, 1)
				}
				return
			}

			cx := dst.X + dst.W/2
			cy := dst.Y + dst.H/2
			unrotW, unrotH := dst.W, dst.H
			if st.Viewport.Rotation90 == 90 || st.Viewport.Rotation90 == 270 {
				unrotW, unrotH = dst.H, dst.W
			}
			unrotRect := myui.Rect{
				X: cx - unrotW/2,
				Y: cy - unrotH/2,
				W: unrotW,
				H: unrotH,
			}

			paintAsset := func() {
				if asset.Bitmap != nil {
					p.Image(asset.Bitmap, unrotRect, myui.FillBox)
				} else if asset.SVG != nil {
					p.Image(asset.SVG, unrotRect, myui.FillBox)
				}
			}

			if st.Viewport.Rotation90 != 0 {
				p.Transform(myui.Rotation(float32(st.Viewport.Rotation90)), cx, cy, paintAsset)
			} else {
				paintAsset()
			}
		}

		// Always draw the full image matching dispRect (stage-root already clips to stage bounds) so the
		// image can never be chopped short of the crop frame or annotation overlay at any zoom level.
		drawContent()
	})

	if asset.AnimDecoder != nil {
		if player := asset.EnsurePlayer(); player != nil {
			canvas.Children(func() {
				vid := myui.Video(c.Key("stage-anim-video"), player).
					Absolute().
					Left(dispRect.X).Top(dispRect.Y).
					Size(dispRect.W, dispRect.H).
					Fit(myui.FillBox).
					PassThrough()
				if st.Viewport.Rotation90 != 0 {
					vid.Rotate(float32(st.Viewport.Rotation90))
				}
			})
		}
	}

	if a.buildStageOverlay != nil {
		a.buildStageOverlay(c, stageW, stageH, dispRect, asset)
	}

	a.buildZoomMinimap(c, stageW, stageH, imgW, imgH, insets, dispRect, asset)
}

func (a *AppUI) buildEmptyState(c *myui.Context) {
	st := a.State
	tr := a.tr()
	dragOver := a.stage.dragOver
	hasAcrylic := a.hasOSAcrylic
	reduceTrans := st.Settings.ReduceTransparency
	incContrast := st.Settings.IncreaseContrast

	empty := myui.Column(c.Key("empty-darkroom")).Fill().Center().Padding(24).DragWindow()
	empty.Children(func() {
		// Grounded Smoked Optical Glass Viewfinder Card: guaranteed >12:1 legibility even over bright OS Acrylic desktop windows.
		dropCard := myui.Column(c.Key("welcome-drop-card")).
			Width(368).
			Padding(30, 30, 28, 30).
			AlignItems(myui.Center).
			Gap(18).
			Radius(20).
			Shadow(0, 18, 44, 0, myui.RGBA(0, 0, 0, 0.44)).
			Transition(myui.ElementTransition{
				Duration: 180 * time.Millisecond,
				Enter:    &myui.Motion{Y: 6, Opacity: 0},
			})

		dropCard.Draw(func(p *myui.Painter, r myui.Rect) {
			bg := myui.RGBA(20, 22, 29, 0.90)
			if reduceTrans {
				bg = myui.Hex("#161820")
			} else if hasAcrylic {
				bg = myui.RGBA(16, 18, 24, 0.86)
			}
			if dragOver {
				bg = myui.RGBA(20, 34, 48, 0.92)
			}
			p.Fill(r, bg, 20)
			if !reduceTrans {
				p.FillGradient(r, myui.LinearGradient{
					Angle: 180,
					From:  myui.RGBA(255, 255, 255, 0.045),
					To:    myui.Transparent,
				}, 20)
			}

			borderCol := myui.RGBA(255, 255, 255, 0.16)
			if incContrast {
				borderCol = myui.RGBA(255, 255, 255, 0.32)
			}
			if dragOver {
				borderCol = ColorAccentCyan
			}
			p.Stroke(r, borderCol, 20, 1)

			// Subtle camera viewfinder corner brackets inset cleanly inside the smoked optical card
			brCol := myui.RGBA(255, 255, 255, 0.16)
			if incContrast {
				brCol = myui.RGBA(255, 255, 255, 0.30)
			}
			if dragOver {
				brCol = ColorAccentCyan
			}
			const inset = float32(13)
			const arm = float32(10)
			x0, y0 := r.X+inset, r.Y+inset
			x1, y1 := r.X+r.W-inset, r.Y+r.H-inset
			corners := [4]*myui.Path{
				(&myui.Path{}).MoveTo(x0, y0+arm).LineTo(x0, y0).LineTo(x0+arm, y0).Cap(myui.RoundCap).Join(myui.RoundJoin),
				(&myui.Path{}).MoveTo(x1-arm, y0).LineTo(x1, y0).LineTo(x1, y0+arm).Cap(myui.RoundCap).Join(myui.RoundJoin),
				(&myui.Path{}).MoveTo(x0, y1-arm).LineTo(x0, y1).LineTo(x0+arm, y1).Cap(myui.RoundCap).Join(myui.RoundJoin),
				(&myui.Path{}).MoveTo(x1-arm, y1).LineTo(x1, y1).LineTo(x1, y1-arm).Cap(myui.RoundCap).Join(myui.RoundJoin),
			}
			for _, cp := range corners {
				p.StrokePath(cp, 1.25, brCol)
			}
		})

		dropCard.Children(func() {
			// 1. Minimal circular optical frame glyph
			wellBg := myui.RGBA(255, 255, 255, 0.07)
			wellBorder := myui.RGBA(255, 255, 255, 0.14)
			icoCol := myui.Hex("#F1F5F9")
			if dragOver {
				wellBg = myui.RGBA(56, 189, 248, 0.18)
				wellBorder = ColorAccentBorder
				icoCol = ColorAccentBright
			}
			myui.Box(c.Key("welcome-drop-icon")).
				Size(48, 48).Center().Radius(24).
				Background(wellBg).
				Border(1, wellBorder).
				Children(func() {
					myui.Icon(c, IconImageFrame).Size(22, 22).TextColor(icoCol)
				})

			// 2. Single crisp high-contrast prompt (zero verbose subtitle or redundant format strip)
			myui.Text(c, tr.WelcomeDropTitle).FontSize(15.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)

			// 3. Balanced high-contrast desktop actions: [打开图片] [打开文件夹] [粘贴]
			myui.Row(c.Key("welcome-action-row")).
				Gap(8).
				AlignItems(myui.Center).
				Children(func() {
					openBtn := myui.Row(c.Key("welcome-open-btn")).
						Height(36).Padding(0, 17).Gap(7).
						AlignItems(myui.Center).Radius(10).
						Background(myui.RGBA(255, 255, 255, 0.17)).
						Border(1, myui.RGBA(255, 255, 255, 0.28)).
						Transition(myui.ElementTransition{Duration: 120 * time.Millisecond, Colors: true}).
						Cursor(myui.CursorPointer).
						Tooltip(tr.OpenImageAction + " (" + cmdKeySymbol() + "O)").
						Label(tr.WelcomeOpenBtn)
					if openBtn.Hovered() {
						openBtn.Background(myui.RGBA(255, 255, 255, 0.25)).Border(1, myui.RGBA(255, 255, 255, 0.40))
					}
					openBtn.Children(func() {
						myui.Icon(c, IconFolder).Size(14, 14).TextColor(ColorTextPrimary).Shrink(0)
						myui.Text(c, tr.WelcomeOpenBtn).FontSize(12.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
					})
					if openBtn.Clicked() {
						a.openFilePicker()
					}

					folderBtn := myui.Row(c.Key("welcome-folder-btn")).
						Height(36).Padding(0, 14).
						AlignItems(myui.Center).Radius(10).
						Background(myui.RGBA(255, 255, 255, 0.075)).
						Border(1, myui.RGBA(255, 255, 255, 0.13)).
						Transition(myui.ElementTransition{Duration: 120 * time.Millisecond, Colors: true}).
						Cursor(myui.CursorPointer).
						Label(tr.OpenFolderBtn)
					if folderBtn.Hovered() {
						folderBtn.Background(myui.RGBA(255, 255, 255, 0.14)).Border(1, myui.RGBA(255, 255, 255, 0.22))
					}
					folderBtn.Children(func() {
						myui.Text(c, tr.OpenFolderBtn).FontSize(12.5).FontWeight(500).TextColor(myui.Hex("#E2E8F0")).NoWrap().Shrink(0)
					})
					if folderBtn.Clicked() {
						a.openFolderPicker()
					}

					pasteBtn := myui.Row(c.Key("welcome-paste-btn")).
						Height(36).Padding(0, 13).Gap(5).
						AlignItems(myui.Center).Radius(10).
						Background(myui.RGBA(255, 255, 255, 0.075)).
						Border(1, myui.RGBA(255, 255, 255, 0.13)).
						Transition(myui.ElementTransition{Duration: 120 * time.Millisecond, Colors: true}).
						Cursor(myui.CursorPointer).
						Tooltip(tr.PasteTip).
						Label(tr.PasteBtn)
					if pasteBtn.Hovered() {
						pasteBtn.Background(myui.RGBA(255, 255, 255, 0.14)).Border(1, myui.RGBA(255, 255, 255, 0.22))
					}
					pasteBtn.Children(func() {
						myui.Icon(c, IconPaste).Size(13.5, 13.5).TextColor(myui.Hex("#CBD5E1")).Shrink(0)
						myui.Text(c, tr.PasteBtn).FontSize(12.5).FontWeight(500).TextColor(myui.Hex("#E2E8F0")).NoWrap().Shrink(0)
					})
					if pasteBtn.Clicked() {
						a.pasteFromClipboard(c)
					}
				})
		})
	})
}

// FormatFileSize formats byte counts cleanly (e.g. "3.8 MB", "420 KB").
func FormatFileSize(n int64) string {
	switch {
	case n >= 1024*1024*1024:
		return fmt.Sprintf("%.2f GB", float64(n)/(1024*1024*1024))
	case n >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	case n >= 1024:
		return fmt.Sprintf("%.0f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%d B", n)
	}
}
