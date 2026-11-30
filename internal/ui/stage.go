package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/resources"

	myui "github.com/egoist/mygo/ui"
)

var brandIconBitmap, _ = myui.DecodeBitmapScaled(resources.IconPNG, 256)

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
		a.requestOpenTargets(files)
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
	cmd := cmdKeySymbol()

	contentW := clamp32F(st.StageW-112, 340, 660)

	// Open, borderless VS Code-inspired Viewer Welcome floating directly on aicsiy's Dark Acrylic canvas
	empty := myui.Column(c.Key("empty-darkroom")).
		Fill().Center().Padding(48, 32, 32, 32).
		DragWindow()

	empty.Children(func() {
		col := myui.Column(c.Key("welcome-vscode-layout")).
			Width(contentW).
			AlignItems(myui.Start).
			Gap(26).
			Transition(myui.ElementTransition{
				Duration: 180 * time.Millisecond,
				Enter:    &myui.Motion{Y: 6, Opacity: 0},
			})

		col.Children(func() {
			// 1. Clean Editorial Brand Header: App Icon on the left + "aicsiy" & "All I Can See Is You" on the right
			myui.Row(c.Key("welcome-header")).AlignItems(myui.Center).Gap(16).Children(func() {
				if brandIconBitmap != nil {
					myui.Box(c.Key("welcome-brand-icon")).
						Size(56, 56).Radius(13).Shrink(0).
						Border(1, myui.RGBA(255, 255, 255, 0.14)).
						Shadow(0, 8, 22, 0, myui.RGBA(0, 0, 0, 0.36)).
						Children(func() {
							myui.Image(c, brandIconBitmap).Size(56, 56).Radius(13)
						})
				}
				myui.Column(c.Key("welcome-brand-titles")).AlignItems(myui.Start).Gap(4).Children(func() {
					myui.Text(c, "aicsiy").
						FontSize(30).FontWeight(600).TextColor(ColorTextPrimary).
						TextShadow(0, 1, 8, myui.RGBA(0, 0, 0, 0.45)).
						NoWrap().Shrink(0)
					myui.Text(c, tr.WelcomeHeroSub).
						FontSize(15.5).FontWeight(400).TextColor(myui.Hex("#94A3B8")).
						TextShadow(0, 1, 6, myui.RGBA(0, 0, 0, 0.38)).
						NoWrap().Shrink(0)
				})
			})

			// 2. "启动 / Start" Section: Viewer-native actions with aicsiy ice-cyan Liquid Glass hover pills
			myui.Column(c.Key("welcome-start-sec")).FillWidth().AlignItems(myui.Start).Gap(4).Children(func() {
				myui.Text(c, tr.WelcomeStartHeading).
					Margin(0, 0, 4, 0).
					FontSize(13.5).FontWeight(600).TextColor(ColorTextPrimary).
					TextShadow(0, 1, 5, myui.RGBA(0, 0, 0, 0.38)).
					NoWrap()

				startAction := func(key string, ico *myui.SVG, label, shortcut, tip string, onClick func()) {
					row := myui.Row(c.Key(key)).
						Height(30).Padding(0, 10, 0, 8).Margin(0, 0, 0, -8).Gap(9).
						AlignItems(myui.Center).Radius(8).
						Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
						Cursor(myui.CursorPointer).
						Label(label)
					if tip != "" {
						row.Tooltip(tip)
					}
					hov := row.Hovered()
					txtCol := ColorAccentBright
					icoCol := ColorAccentCyan
					if hov {
						row.Background(myui.RGBA(255, 255, 255, 0.10)).Border(1, myui.RGBA(255, 255, 255, 0.14))
						txtCol = myui.Hex("#BAE6FD")
						icoCol = ColorAccentBright
					}
					row.Children(func() {
						myui.Icon(c, ico).Size(15, 15).TextColor(icoCol).Shrink(0)
						myui.Text(c, label).FontSize(13).FontWeight(500).TextColor(txtCol).
							TextShadow(0, 1, 4, myui.RGBA(0, 0, 0, 0.35)).NoWrap().Shrink(0)
						if shortcut != "" && hov {
							myui.Text(c, shortcut).Margin(0, 0, 0, 6).
								FontSize(10.5).Font("monospace").TextColor(ColorTextMuted).NoWrap().Shrink(0)
						}
					})
					if row.Clicked() && onClick != nil {
						onClick()
					}
				}

				startAction("welcome-open-btn", IconImageFrame, tr.WelcomeOpenBtn, cmd+"O", tr.OpenImageAction+" ("+cmd+"O)", func() {
					a.openFilePicker()
				})
				startAction("welcome-folder-btn", IconFolder, tr.OpenFolderBtn, "", "", func() {
					a.openFolderPicker()
				})
				startAction("welcome-paste-btn", IconPaste, tr.PasteBtn, cmd+"V", tr.PasteTip, func() {
					a.pasteFromClipboard(c)
				})
				startAction("welcome-newwin-btn", IconNewWindow, tr.MenuNewWindow, cmd+"N", tr.NewWindowTip, func() {
					a.openNewWindow(c)
				})
			})

			// 3. "最近 / Recent" Section: Persistent recent images list (or clean VS Code-style empty prompt)
			validRecents := make([]string, 0, 6)
			for _, rp := range st.Settings.RecentFiles {
				if rp == "" {
					continue
				}
				if _, err := os.Stat(rp); err == nil {
					validRecents = append(validRecents, rp)
					if len(validRecents) >= 6 {
						break
					}
				}
			}

			myui.Column(c.Key("welcome-recent-sec")).FillWidth().AlignItems(myui.Start).Gap(4).Children(func() {
				myui.Row(c).FillWidth().Margin(0, 0, 4, 0).AlignItems(myui.Center).Gap(10).Children(func() {
					myui.Text(c, tr.WelcomeRecentHeading).
						FontSize(13.5).FontWeight(600).TextColor(ColorTextPrimary).
						TextShadow(0, 1, 5, myui.RGBA(0, 0, 0, 0.38)).
						NoWrap()
					if len(validRecents) > 0 {
						clrBtn := myui.Box(c.Key("welcome-recent-clear")).
							Height(22).Padding(0, 7).Center().Radius(6).
							Cursor(myui.CursorPointer).
							Label(tr.WelcomeRecentClear)
						clrFg := ColorTextMuted
						if clrBtn.Hovered() {
							clrBtn.Background(myui.RGBA(255, 255, 255, 0.09))
							clrFg = ColorTextPrimary
						}
						clrBtn.Children(func() {
							myui.Text(c, tr.WelcomeRecentClear).FontSize(11).TextColor(clrFg).NoWrap().Shrink(0)
						})
						if clrBtn.Clicked() {
							st.ClearRecentFiles()
						}
					}
				})

				if len(validRecents) == 0 {
					myui.Row(c.Key("welcome-recent-empty")).FillWidth().AlignItems(myui.Center).Wrap().Children(func() {
						myui.Text(c, tr.WelcomeRecentEmptyPre).
							FontSize(12.5).TextColor(myui.Hex("#94A3B8")).
							TextShadow(0, 1, 4, myui.RGBA(0, 0, 0, 0.35)).NoWrap()
						inlineOpen := myui.Box(c.Key("welcome-recent-open-inline")).
							Padding(1, 4).Radius(5).
							Cursor(myui.CursorPointer).
							Label(tr.WelcomeOpenBtn)
						inlineCol := ColorAccentBright
						if inlineOpen.Hovered() {
							inlineOpen.Background(myui.RGBA(255, 255, 255, 0.08))
							inlineCol = myui.Hex("#BAE6FD")
						}
						inlineOpen.Children(func() {
							myui.Text(c, tr.WelcomeOpenBtn).FontSize(12.5).FontWeight(500).TextColor(inlineCol).NoWrap()
						})
						if inlineOpen.Clicked() {
							a.openFilePicker()
						}
						myui.Text(c, tr.WelcomeRecentEmptyPost).
							FontSize(12.5).TextColor(myui.Hex("#94A3B8")).
							TextShadow(0, 1, 4, myui.RGBA(0, 0, 0, 0.35)).NoWrap()
					})
				} else {
					for i, rp := range validRecents {
						rp := rp
						baseName := filepath.Base(rp)
						parentDir := filepath.Dir(rp)
						recRow := myui.Row(c.Key(fmt.Sprintf("welcome-recent-%d", i))).
							FillWidth().Height(28).Padding(0, 8).Margin(0, 0, 0, -8).Gap(10).
							AlignItems(myui.Center).Radius(7).
							Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
							Cursor(myui.CursorPointer).
							Tooltip(rp).
							Label(baseName)
						hov := recRow.Hovered()
						nameCol := ColorAccentBright
						if hov {
							recRow.Background(myui.RGBA(255, 255, 255, 0.09))
							nameCol = myui.Hex("#BAE6FD")
						}
						recRow.Children(func() {
							myui.Text(c, baseName).FontSize(12.5).FontWeight(500).TextColor(nameCol).
								TextShadow(0, 1, 4, myui.RGBA(0, 0, 0, 0.32)).NoWrap().Shrink(0)
							myui.Text(c, parentDir).Grow(1).MinWidth(0).FontSize(11.5).TextColor(myui.Hex("#8B95A5")).
								SingleLine().TruncateMiddle()
						})
						if recRow.Clicked() {
							a.requestOpenTargets([]string{rp})
						}
					}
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
