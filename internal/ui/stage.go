package ui

import (
	"fmt"
	"math"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/resources"

	myui "github.com/egoist/mygo/ui"
)

var brandIconBitmap, _ = myui.DecodeBitmapScaled(resources.IconPNG, 160)

// StageState stores ephemeral pointer gesture state for panning & double-click detection.
type StageState struct {
	panning        bool
	lastX          float32
	lastY          float32
	displayedID    string
	drawnFrames    int
	lastRotation90 int
}

// buildStage renders the darkroom stage, active image (respecting Safe Stage Inset in Fit mode
// and full-bleed refraction roaming in Zoom > Fit mode per Decision 1A), welcome drop zone,
// filmstrip, corner minimap, and custom hooks for GPU shader / crop / annotations.
func (a *AppUI) buildStage(c *myui.Context, stageW, stageH float32) (imgW, imgH float32, insets app.SafeInsets, topHovered bool) {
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
	}

	// Track whether we already showed this asset for one frame so ReleasePixels() runs safely post-upload.
	curPath := st.Playlist.Current()
	if curPath != a.stage.displayedID {
		a.stage.displayedID = curPath
		a.stage.drawnFrames = 0
	}

	stage := myui.Box(c.Key("stage-root")).
		Grow(1).FillHeight().Clip()
	if st.BgStyle != app.BgAmbientDarkroom {
		stage.Background(stageBgColor(st.BgStyle))
	}

	// Drag-and-drop image files directly onto the stage.
	if files := stage.DroppedFiles(); len(files) > 0 {
		st.OpenPaths(files)
	}
	if stage.FileDragOver() {
		stage.Border(2, ColorAccentCyan)
	}

	stage.Children(func() {
		// 1. Canvas surface (image presentation + wheel/pinch/pan interaction)
		a.buildCanvasSurface(c, stageW, stageH, imgW, imgH, insets, entryState, asset, loadErr)

		// 2. Top floating chrome (brand/filename pill + back button + action pill + drag strip)
		topHovered = a.buildTopBar(c, stageW, imgW, imgH, insets)

		// 3. Bottom floating folder thumbnail filmstrip (when >1 image in Inspect mode)
		a.buildFilmstrip(c, stageW, imgW, imgH, insets)

		// 4. Bottom floating dock (Inspect pill, Quick Edit dial dock, or Pure Canvas hover exit pill)
		pureBottomHot := false
		if st.PureCanvas {
			if _, py, ok := stage.PointerPosition(); ok && py >= stageH-76 {
				pureBottomHot = true
			}
		}
		a.buildBottomDock(c, stageW, stageH, imgW, imgH, insets, pureBottomHot)
	})

	// 4. Right-click Liquid Glass Context Menu anchored anywhere on the stage (Welcome, Inspect, QuickEdit, PureCanvas)
	a.buildStageContextMenu(c, stage, stageW, stageH, imgW, imgH, insets)

	// After at least 1 painted frame of a static bitmap, release CPU pixel buffers cleanly on main thread.
	if asset != nil && asset.Bitmap != nil {
		if a.stage.drawnFrames >= 1 {
			asset.MarkDisplayed()
		}
		a.stage.drawnFrames++
	}

	return imgW, imgH, insets, topHovered
}

func stageBgColor(bg app.BgStyle) myui.Color {
	switch bg {
	case app.BgPureBlack:
		return ColorPureBlackBg
	default:
		return ColorDarkroomBg
	}
}

func (a *AppUI) buildCanvasSurface(
	c *myui.Context,
	stageW, stageH, imgW, imgH float32,
	insets app.SafeInsets,
	entryState cache.EntryState,
	asset *decoder.Asset,
	loadErr error,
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
				Margin(8, 0, 0, 0).Height(34).Padding(0, 16).Radius(17).Center().
				Material(PillGlass(true)).
				Cursor(myui.CursorPointer)
			openBtn.Children(func() {
				myui.Text(c, tr.ChooseAnother).FontSize(12.5).TextColor(ColorTextPrimary)
			})
			if openBtn.Clicked() {
				a.openFilePicker()
			}
		})
		return
	}

	roaming := st.Viewport.IsRoaming(stageW, stageH, imgW, imgH, insets)
	dispRect := st.Viewport.DisplayRect(stageW, stageH, imgW, imgH, insets)

	// Interactive full-stage viewport canvas
	canvas := myui.Box(c.Key("stage-canvas")).Absolute().Fill()
	if !st.Viewport.FitMode && st.Mode == app.ModeInspect {
		if a.stage.panning {
			canvas.Cursor(myui.CursorGrabbing)
		} else {
			canvas.Cursor(myui.CursorGrab)
		}
	}

	// Wheel, trackpad pinch, trackpad scroll, and drag panning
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
			if !ev.Precise && !ctrlHeld && st.Settings.WheelMode == app.WheelNavigate && st.Mode == app.ModeInspect {
				if ev.DY > 0 || ev.DX > 0 {
					st.NextImage()
				} else if ev.DY < 0 || ev.DX < 0 {
					st.PrevImage()
				}
				return true
			}
			if !ev.Precise || ctrlHeld {
				// Mouse wheel notch or Ctrl+scroll -> Figma cursor-anchored zoom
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
			// Precise touchpad scroll pans when zoomed in
			if !st.Viewport.FitMode {
				st.Viewport.Pan(-ev.DX, -ev.DY, stageW, stageH, imgW, imgH, insets)
				return true
			}
			return false
		case myui.InputPointerDown:
			// Double-click toggles Fit <-> 1:1 anchored at cursor (handled directly here so panning never swallows it)
			if ev.Button == 0 && ev.Clicks >= 2 && st.Mode == app.ModeInspect {
				a.stage.panning = false
				st.Viewport.ToggleFitOrActual(ev.X, ev.Y, stageW, stageH, imgW, imgH, insets)
				return true
			}
			// Primary drag pans when zoomed in (in Inspect mode); middle button pans anytime
			if (ev.Button == 0 && !st.Viewport.FitMode && st.Mode == app.ModeInspect) || ev.Button == 2 {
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

	// Draw static bitmap or SVG (and checkerboard backdrop if enabled)
	canvas.Draw(func(p *myui.Painter, r myui.Rect) {
		dst := myui.Rect{
			X: r.X + dispRect.X,
			Y: r.Y + dispRect.Y,
			W: dispRect.W,
			H: dispRect.H,
		}

		// Soft gallery darkroom elevation shadow painted BEFORE SafeRect clip so blur blooms naturally
		if !roaming && !st.PureCanvas {
			p.Shadow(dst, 2, 0, 14, 36, 0, ColorPhotoShadow)
		}

		drawContent := func() {
			// Optional dark transparency checkerboard strictly behind the image bounds
			if st.BgStyle == app.BgChecker {
				drawCheckerboard(p, dst, 12)
			}

			// If custom GPU editor renderer is registered, delegate static bitmap drawing there
			if a.drawImageHook != nil && asset.Bitmap != nil {
				a.drawImageHook(p, r, dst, asset)
				if !roaming && !st.PureCanvas {
					p.Stroke(dst, myui.RGBA(255, 255, 255, 0.08), 0, 1)
				}
				return
			}

			// Default direct GPU presentation with rotation transform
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

		// Decision 1A: Fit mode strictly clips to SafeRect (0% occlusion);
		// Zoom > Fit (roaming) unclips full stage so the image glides beneath Liquid Glass pills!
		if !roaming && !st.PureCanvas {
			safe := app.SafeRect(r.W, r.H, insets)
			clipRect := myui.Rect{X: r.X + safe.X, Y: r.Y + safe.Y, W: safe.W, H: safe.H}
			p.Clip(clipRect, 0, drawContent)
		} else {
			drawContent()
		}
	})

	// If animated asset (GIF / APNG / animated JXL), mount ui.Video element on main thread.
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

	// Optional interactive overlay hook (crop handles, split compare slider, vector annotations)
	if a.buildStageOverlay != nil {
		a.buildStageOverlay(c, stageW, stageH, dispRect, asset)
	}

	// Interactive corner zoom navigator minimap when roaming past Fit
	a.buildZoomMinimap(c, stageW, stageH, imgW, imgH, insets, dispRect, asset)
}

func (a *AppUI) buildEmptyState(c *myui.Context) {
	tr := a.tr()
	empty := myui.Column(c.Key("empty-darkroom")).Fill().Center().Padding(24).DragWindow()
	if a.State.BgStyle == app.BgAmbientDarkroom {
		empty.Draw(func(p *myui.Painter, r myui.Rect) {
			// Twin subtle sapphire/indigo optical lenses behind the Hero card so Liquid Glass refracts rich depth
			p.FillRadialGradient(r, myui.RadialGradient{
				Center: myui.Point{X: 0.36, Y: 0.36},
				Radius: min(r.W, r.H) * 0.42,
				Stops: []myui.GradientStop{
					{Color: myui.RGBA(56, 189, 248, 0.22), At: 0},
					{Color: myui.Transparent, At: 1},
				},
				Oklab: true,
			}, 0)
			p.FillRadialGradient(r, myui.RadialGradient{
				Center: myui.Point{X: 0.64, Y: 0.66},
				Radius: min(r.W, r.H) * 0.44,
				Stops: []myui.GradientStop{
					{Color: myui.RGBA(59, 130, 246, 0.20), At: 0},
					{Color: myui.Transparent, At: 1},
				},
				Oklab: true,
			}, 0)
		})
	}
	empty.Children(func() {
		// Flagship Liquid Glass Darkroom Hero Card
		hero := myui.Column(c.Key("welcome-hero-card")).
			Width(540).Padding(34, 36, 28, 36).Gap(18).
			AlignItems(myui.Center).
			Radius(26).
			Material(a.modalGlass()).
			Shadow(0, 24, 60, 0, ColorModalShadow)
		hero.Draw(func(p *myui.Painter, r myui.Rect) {
			p.Stroke(r, myui.RGBA(255, 255, 255, 0.14), 26, 1)
			if r.W > 60 {
				p.Line(r.X+28, r.Y+0.75, r.X+r.W-28, r.Y+0.75, 1, myui.RGBA(186, 230, 253, 0.38))
			}
		})
		hero.Children(func() {
			// Glowing app emblem with subtle halo
			iconWrap := myui.Box(c).Size(92, 92).Radius(24).Center().
				Shadow(0, 12, 32, 0, myui.RGBA(56, 189, 248, 0.28))
			iconWrap.Children(func() {
				if brandIconBitmap != nil {
					myui.Image(c, brandIconBitmap).Size(88, 88)
				} else {
					myui.Image(c, IconBrandMark).Size(80, 80)
				}
			})

			myui.Column(c).AlignItems(myui.Center).Gap(6).Children(func() {
				myui.Text(c, "aicsiy — "+tr.BrandSubtitle).FontSize(20).Bold().TextColor(ColorTextPrimary).SingleLine()
				myui.Text(c, tr.WelcomeTagline).FontSize(13).TextColor(ColorTextSecondary).SingleLine()
			})

			// Primary & Secondary CTAs with unmistakable visual hierarchy
			myui.Row(c).Margin(4, 0, 2, 0).Gap(12).AlignItems(myui.Center).Children(func() {
				openBtn := myui.Row(c.Key("welcome-open-btn")).
					Height(42).Padding(0, 22).Gap(8).
					AlignItems(myui.Center).Radius(21).
					Material(AccentGlass()).
					Shadow(0, 10, 26, 0, myui.RGBA(14, 165, 233, 0.32)).
					Cursor(myui.CursorPointer).
					Label(tr.OpenImageAction)
				openBtn.Children(func() {
					myui.Icon(c, IconFolder).Size(15, 15).TextColor(ColorAccentBright)
					myui.Text(c, tr.OpenImageAction).FontSize(13).FontWeight(600).TextColor(ColorTextPrimary).SingleLine()
				})
				if openBtn.Clicked() {
					a.openFilePicker()
				}

				folderBtn := myui.Row(c.Key("welcome-folder-btn")).
					Height(42).Padding(0, 18).Gap(7).
					AlignItems(myui.Center).
					Cursor(myui.CursorPointer).
					Label(tr.OpenFolderBtn)
				StyleGlassCard(folderBtn, 21, false, folderBtn.Hovered())
				folderBtn.Children(func() {
					myui.Text(c, tr.OpenFolderBtn).FontSize(13).FontWeight(500).TextColor(ColorTextPrimary).SingleLine()
				})
				if folderBtn.Clicked() {
					a.openFolderPicker()
				}
			})

			// Zero-CGo Format Matrix Tag Strip
			myui.Row(c).Gap(6).Wrap().Justify(myui.Center).Children(func() {
				for _, tag := range []string{"PNG / JPG / WebP", "AVIF / HEIC / JXL", "SVG / GIF / APNG", "EXR / DDS / QOI / KRA", "RAW (CR3·NEF·ARW·DNG·RAF)"} {
					pill := myui.Box(c).Height(22).Padding(0, 9).Center()
					StyleGlassCard(pill, 11, false, false)
					pill.Children(func() {
						myui.Text(c, tag).FontSize(10.5).Font("monospace").TextColor(ColorTextSecondary).SingleLine()
					})
				}
			})

			myui.Box(c).FillWidth().Height(1).Margin(2, 0).Background(ColorHairline)

			myui.Row(c).Gap(10).Wrap().Justify(myui.Center).AlignItems(myui.Center).Children(func() {
				hintBadge(c, "hb-open", cmdKeySymbol()+"O", tr.HintOpen, func() { a.openFilePicker() })
				hintBadge(c, "hb-pure", "Tab", tr.HintPureCanvas, func() { a.State.TogglePureCanvas() })
				hintBadge(c, "hb-edit", "E", tr.HintQuickEdit, func() { a.State.ToggleQuickEdit() })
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

func drawCheckerboard(p *myui.Painter, dst myui.Rect, tile float32) {
	p.Fill(dst, ColorCheckerDark, 0)
	cols := int(math.Ceil(float64(dst.W / tile)))
	rows := int(math.Ceil(float64(dst.H / tile)))
	// Cap tile count on extreme zoom-outs for constant 120Hz cost
	if cols > 120 || rows > 120 {
		tile = max(dst.W/80, dst.H/80)
		cols = int(math.Ceil(float64(dst.W / tile)))
		rows = int(math.Ceil(float64(dst.H / tile)))
	}
	for r := 0; r < rows; r++ {
		for col := 0; col < cols; col++ {
			if (r+col)%2 != 0 {
				continue
			}
			x := dst.X + float32(col)*tile
			y := dst.Y + float32(r)*tile
			w := min(tile, dst.X+dst.W-x)
			h := min(tile, dst.Y+dst.H-y)
			if w > 0 && h > 0 {
				p.Fill(myui.Rect{X: x, Y: y, W: w, H: h}, ColorCheckerLight, 0)
			}
		}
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
