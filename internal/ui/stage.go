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
			if !ev.Precise && !ctrlHeld && st.Settings.WheelMode == app.WheelNavigate && st.Mode == app.ModeInspect {
				if ev.DY > 0 || ev.DX > 0 {
					st.NextImage()
				} else if ev.DY < 0 || ev.DX < 0 {
					st.PrevImage()
				}
				return true
			}
			if !ev.Precise || ctrlHeld || st.Viewport.FitMode {
				var factor float32 = 1.0
				if ev.DY < 0 {
					factor = 1.18
				} else if ev.DY > 0 {
					factor = 1.0 / 1.18
				}
				if factor != 1.0 {
					st.Viewport.ZoomAt(ev.X, ev.Y, stageW, stageH, imgW, imgH, factor, insets)
				}
				return true
			}
			st.Viewport.Pan(-ev.DX, -ev.DY, stageW, stageH, imgW, imgH, insets)
			return true
		}
		return false
	})

	// Drag-and-drop image files directly onto the stage.
	if files := stage.DroppedFiles(); len(files) > 0 {
		st.OpenPaths(files)
	}
	if stage.FileDragOver() {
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
			// In QuickEdit & Annotate workspaces, mouse wheel ALWAYS zooms smoothly around cursor!
			if !ev.Precise && !ctrlHeld && st.Settings.WheelMode == app.WheelNavigate && st.Mode == app.ModeInspect {
				if ev.DY > 0 || ev.DX > 0 {
					st.NextImage()
				} else if ev.DY < 0 || ev.DX < 0 {
					st.PrevImage()
				}
				return true
			}
			if !ev.Precise || ctrlHeld {
				var factor float32 = 1.0
				if ev.DY < 0 {
					factor = 1.18
				} else if ev.DY > 0 {
					factor = 1.0 / 1.18
				}
				if factor != 1.0 {
					st.Viewport.ZoomAt(ev.X, ev.Y, stageW, stageH, imgW, imgH, factor, insets)
				}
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
	tr := a.tr()
	empty := myui.Column(c.Key("empty-darkroom")).Fill().Center().Padding(24).DragWindow()
	empty.Children(func() {
		// Clean, restrained Apple HIG welcome card that lets native Dark Acrylic breathe softly underneath
		hasOSAcrylic := a.State.BgStyle == app.BgDarkAcrylic && c.Vibrancy()
		hero := myui.Column(c.Key("welcome-hero-card")).
			Width(520).Padding(34, 36, 28, 36).Gap(18).
			AlignItems(myui.Center).
			Radius(22).
			Border(1, ColorPillBorder).
			Shadow(0, 18, 44, 0, myui.RGBA(0, 0, 0, 0.36))
		if hasOSAcrylic {
			hero.Background(myui.RGBA(18, 20, 28, 0.52))
		} else {
			hero.Material(a.modalGlass())
		}

		hero.Children(func() {
			iconWrap := myui.Box(c).Size(84, 84).Radius(20).Center()
			iconWrap.Children(func() {
				if brandIconBitmap != nil {
					myui.Image(c, brandIconBitmap).Size(82, 82)
				} else {
					myui.Image(c, IconBrandMark).Size(76, 76)
				}
			})

			myui.Column(c).AlignItems(myui.Center).Gap(6).Children(func() {
				myui.Text(c, "aicsiy").FontSize(22).Bold().TextColor(ColorTextPrimary).SingleLine()
				myui.Row(c).Gap(7).AlignItems(myui.Center).Children(func() {
					myui.Text(c, tr.BrandSubtitle).FontSize(13).FontWeight(500).TextColor(ColorTextSecondary).SingleLine()
					myui.Box(c).Padding(1, 6).Radius(5).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Children(func() {
						myui.Text(c, "/ˈaɪ.siː/").FontSize(10.5).Font("monospace").TextColor(ColorAccentBright).SingleLine()
					})
				})
				myui.Text(c, tr.WelcomeTagline).FontSize(12).TextColor(ColorTextMuted).SingleLine()
			})

			// Primary & Secondary CTAs (clean matte/accent pills without stacked glass glare)
			myui.Row(c).Margin(4, 0, 2, 0).Gap(10).AlignItems(myui.Center).Children(func() {
				openBtn := myui.Row(c.Key("welcome-open-btn")).
					Height(40).Padding(0, 20).Gap(8).
					AlignItems(myui.Center).Radius(20).
					Background(myui.RGBA(56, 189, 248, 0.20)).
					Border(1, ColorAccentBorder).
					Cursor(myui.CursorPointer).
					Label(tr.OpenImageAction)
				if openBtn.Hovered() {
					openBtn.Background(myui.RGBA(56, 189, 248, 0.28))
				}
				openBtn.Children(func() {
					myui.Icon(c, IconFolder).Size(14.5, 14.5).TextColor(ColorAccentBright)
					myui.Text(c, tr.OpenImageAction).FontSize(13).FontWeight(600).TextColor(ColorTextPrimary).SingleLine()
				})
				if openBtn.Clicked() {
					a.openFilePicker()
				}

				folderBtn := myui.Row(c.Key("welcome-folder-btn")).
					Height(40).Padding(0, 16).Gap(6).
					AlignItems(myui.Center).
					Cursor(myui.CursorPointer).
					Label(tr.OpenFolderBtn)
				StyleSubtleBtn(folderBtn, 20, false, folderBtn.Hovered())
				folderBtn.Children(func() {
					myui.Text(c, tr.OpenFolderBtn).FontSize(12.5).FontWeight(500).TextColor(ColorTextPrimary).SingleLine()
				})
				if folderBtn.Clicked() {
					a.openFolderPicker()
				}
			})

			// Calm format badge strip
			myui.Row(c).Gap(6).Wrap().Justify(myui.Center).Children(func() {
				for _, tag := range []string{"PNG / JPG / WebP", "AVIF / HEIC / JXL", "SVG / GIF / APNG", "EXR / DDS / QOI", "RAW / DNG / CR3"} {
					pill := myui.Box(c).Height(22).Padding(0, 9).Center()
					StyleMatteCard(pill, 6)
					pill.Children(func() {
						myui.Text(c, tag).FontSize(10.5).Font("monospace").TextColor(ColorTextSecondary).SingleLine()
					})
				}
			})

			myui.Box(c).FillWidth().Height(1).Margin(2, 0).Background(ColorHairline)

			myui.Row(c).Gap(8).Wrap().Justify(myui.Center).AlignItems(myui.Center).Children(func() {
				hintBadge(c, "hb-open", cmdKeySymbol()+"O", tr.HintOpen, func() { a.openFilePicker() })
				hintBadge(c, "hb-paste", cmdKeySymbol()+"V", tr.HintPaste, func() { a.pasteFromClipboard(c) })
				hintBadge(c, "hb-pure", "Tab", tr.HintPureCanvas, func() { a.State.TogglePureCanvas() })
				hintBadge(c, "hb-cmd", cmdKeySymbol()+"K", tr.HintCommands, func() { a.State.PaletteOpen = true })
				hintBadge(c, "hb-set", cmdKeySymbol()+",", tr.SettingsBtn, func() { a.State.SettingsOpen = true })
			})
		})
	})
}

func hintBadge(c *myui.Context, key, shortcut, desc string, onClick func()) {
	row := myui.Row(c.Key(key)).Padding(3, 6).Radius(7).Gap(6).AlignItems(myui.Center).Cursor(myui.CursorPointer)
	if row.Hovered() {
		row.Background(ColorPillHover)
	}
	row.Children(func() {
		myui.Box(c).Padding(2, 7).Radius(5).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Children(func() {
			myui.Text(c, shortcut).FontSize(11).Font("monospace").TextColor(ColorTextPrimary).SingleLine()
		})
		myui.Text(c, desc).FontSize(11.5).TextColor(ColorTextSecondary).SingleLine()
	})
	if row.Clicked() && onClick != nil {
		onClick()
	}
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
