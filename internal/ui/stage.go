package ui

import (
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/resources"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

var brandIconBitmap, _ = myui.DecodeBitmapScaled(resources.IconPNG, 256)

// alphaGridShader renders a crisp, subtle transparency checkerboard strictly inside an image's
// display bounds (never across the outer stage margin!) in a single 120Hz GPU pass.
var alphaGridShader = shader.MustCompile(`package main

var CellSize float
var Light float

func Fragment(dst vec4, pos vec2) vec4 {
	cs := max(CellSize, 4.0)
	cx := floor(pos.x / cs)
	cy := floor(pos.y / cs)
	odd := mod(cx+cy, 2.0)
	var c0 vec3
	var c1 vec3
	if Light > 0.5 {
		c0 = vec3(0.976, 0.980, 0.988)
		c1 = vec3(0.878, 0.894, 0.918)
	} else {
		c0 = vec3(0.132, 0.144, 0.174)
		c1 = vec3(0.180, 0.196, 0.234)
	}
	col := mix(c0, c1, step(0.5, odd))
	return vec4(col, 1.0)
}
`)

var (
	uAlphaGridCell  = alphaGridShader.Uniform("CellSize")
	uAlphaGridLight = alphaGridShader.Uniform("Light")
)

// StageState stores ephemeral pointer gesture state, ambient aura cache, & post-upload pixel release.
type StageState struct {
	panning        bool
	lastX          float32
	lastY          float32
	displayedID    string
	drawnFrames    int
	lastRotation90 int
	dragOver       bool

	ambientPath string
	ambientBmp  *myui.Bitmap
	gridVals    *shader.Values
}

// ensureAmbientAura builds and caches a silky 48x48 blurred, color-boosted, vignetted ambient aura
// bitmap sampled from the active image's thumbnail (computed at most once per image in < 0.1ms).
func (s *StageState) ensureAmbientAura(path string, thumb *image.NRGBA) *myui.Bitmap {
	if path == "" || thumb == nil {
		return nil
	}
	if s.ambientPath == path && s.ambientBmp != nil {
		return s.ambientBmp
	}
	tb := thumb.Bounds()
	tw, th := tb.Dx(), tb.Dy()
	if tw <= 0 || th <= 0 {
		return nil
	}

	const N = 48
	buf := make([][3]float64, N*N)
	tmp := make([][3]float64, N*N)

	for y := 0; y < N; y++ {
		sy := tb.Min.Y + (y*th)/N
		rowOff := (sy - tb.Min.Y) * thumb.Stride
		for x := 0; x < N; x++ {
			sx := tb.Min.X + (x*tw)/N
			off := rowOff + (sx-tb.Min.X)*4
			a := float64(thumb.Pix[off+3]) / 255.0
			r := (float64(thumb.Pix[off+0]) / 255.0) * a
			g := (float64(thumb.Pix[off+1]) / 255.0) * a
			b := (float64(thumb.Pix[off+2]) / 255.0) * a
			buf[y*N+x] = [3]float64{r, g, b}
		}
	}

	// 3-pass separable box blur (radius = 6 on 48x48 grid -> ultra-smooth ambient wash)
	const rad = 6
	for pass := 0; pass < 3; pass++ {
		for y := 0; y < N; y++ {
			for x := 0; x < N; x++ {
				var sr, sg, sb float64
				var cnt float64
				for k := -rad; k <= rad; k++ {
					nx := min(max(x+k, 0), N-1)
					c := buf[y*N+nx]
					sr += c[0]
					sg += c[1]
					sb += c[2]
					cnt++
				}
				tmp[y*N+x] = [3]float64{sr / cnt, sg / cnt, sb / cnt}
			}
		}
		for y := 0; y < N; y++ {
			for x := 0; x < N; x++ {
				var sr, sg, sb float64
				var cnt float64
				for k := -rad; k <= rad; k++ {
					ny := min(max(y+k, 0), N-1)
					c := tmp[ny*N+x]
					sr += c[0]
					sg += c[1]
					sb += c[2]
					cnt++
				}
				buf[y*N+x] = [3]float64{sr / cnt, sg / cnt, sb / cnt}
			}
		}
	}

	out := image.NewNRGBA(image.Rect(0, 0, N, N))
	for y := 0; y < N; y++ {
		ny := (float64(y)+0.5)/float64(N)*2.0 - 1.0
		for x := 0; x < N; x++ {
			nx := (float64(x)+0.5)/float64(N)*2.0 - 1.0
			c := buf[y*N+x]
			luma := 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]
			// Boost chroma gently while clamping luminance into a rich darkroom glow [0.08..0.34]
			r := luma + (c[0]-luma)*1.32
			g := luma + (c[1]-luma)*1.32
			b := luma + (c[2]-luma)*1.32
			targetL := 0.095 + 0.245*(1.0-math.Pow(math.Max(1.0-luma, 0.0), 1.4))
			scale := targetL / math.Max(luma, 0.035)
			if luma < 0.035 {
				r, g, b = 0.085, 0.098, 0.132
			} else {
				r = r*scale*0.76 + 0.028
				g = g*scale*0.76 + 0.032
				b = b*scale*0.76 + 0.044
			}
			// Soft gallery corner vignette
			dist2 := nx*nx + ny*ny
			vig := 1.0 - 0.34*math.Min(dist2*0.62, 1.0)
			r = math.Min(math.Max(r*vig, 0.04), 0.48)
			g = math.Min(math.Max(g*vig, 0.04), 0.48)
			b = math.Min(math.Max(b*vig, 0.05), 0.52)

			po := y*out.Stride + x*4
			out.Pix[po+0] = uint8(math.Round(r * 255.0))
			out.Pix[po+1] = uint8(math.Round(g * 255.0))
			out.Pix[po+2] = uint8(math.Round(b * 255.0))
			out.Pix[po+3] = 255
		}
	}

	s.ambientPath = path
	s.ambientBmp = myui.NewBitmap(out)
	return s.ambientBmp
}

func (a *AppUI) drawStageBackdropForm(p *myui.Painter, r myui.Rect, asset *decoder.Asset) {
	if a.hasOSAcrylic {
		return
	}
	switch a.State.BgStyle {
	case app.BgAmbient:
		if asset != nil && asset.Thumb != nil {
			if aura := a.stage.ensureAmbientAura(asset.Path, asset.Thumb); aura != nil {
				p.Image(aura, r, myui.FillBox)
				return
			}
		}
		p.FillGradient(r, myui.LinearGradient{
			Angle: 145,
			From:  myui.Hex("#1C2536"),
			To:    myui.Hex("#11141E"),
		}, 0)
	case app.BgDarkroom:
		// Vignetted Studio Matte (#282C35 center-top -> #191B22 outer studio shadow)
		p.FillGradient(r, myui.LinearGradient{
			Angle: 165,
			From:  myui.Hex("#282C35"),
			To:    myui.Hex("#181A21"),
		}, 0)
	case app.BgGalleryLight:
		// Soft warm-neutral Gallery Light mat (#F2F4F8 -> #E4E8F0)
		p.FillGradient(r, myui.LinearGradient{
			Angle: 165,
			From:  myui.Hex("#F2F4F8"),
			To:    myui.Hex("#E3E7EF"),
		}, 0)
	case app.BgPureBlack:
		p.Fill(r, ColorPureBlackBg, 0)
	}
}

func (a *AppUI) drawInBoundsAlphaGrid(p *myui.Painter, dst myui.Rect) {
	isLight := a.State.BgStyle == app.BgGalleryLight
	if p.Accelerated() {
		if a.stage.gridVals == nil {
			a.stage.gridVals = alphaGridShader.NewValues()
		}
		var lf float32
		if isLight {
			lf = 1.0
		}
		a.stage.gridVals.
			Float(uAlphaGridCell, 10.0).
			Float(uAlphaGridLight, lf)
		alphaGridShader.Draw(p, dst, shader.Options{Values: a.stage.gridVals})
		return
	}
	c0 := myui.Hex("#22252D")
	c1 := myui.Hex("#2E323D")
	if isLight {
		c0 = myui.Hex("#F9FAFC")
		c1 = myui.Hex("#E0E5ED")
	}
	p.Fill(dst, c0, 0)
	p.Clip(dst, 0, func() {
		const cell = float32(12)
		maxCols := min(int(math.Ceil(float64(dst.W/cell))), 160)
		maxRows := min(int(math.Ceil(float64(dst.H/cell))), 160)
		for ry := 0; ry < maxRows; ry++ {
			for rx := (ry & 1); rx < maxCols; rx += 2 {
				p.Fill(myui.Rect{
					X: dst.X + float32(rx)*cell,
					Y: dst.Y + float32(ry)*cell,
					W: cell,
					H: cell,
				}, c1, 0)
			}
		}
	})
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
	stage.Draw(func(p *myui.Painter, r myui.Rect) {
		a.drawStageBackdropForm(p, r, asset)
	})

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

		// 2. Top floating chrome (filename pill + back button + action pill + drag strip)
		topHovered = a.buildTopBar(c, stageW, imgW, imgH, insets)

		// 3. Bottom floating folder thumbnail filmstrip (when >1 image in Inspect mode)
		a.buildFilmstrip(c, stageW, imgW, imgH, insets)

		// 4. Bottom dock (Inspect pill, Quick Edit dock, Dedicated Annotate tool dock, or Pure Canvas exit)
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
	isLight := st.BgStyle == app.BgGalleryLight
	if !st.HasImage() {
		a.buildEmptyState(c)
		return
	}

	if entryState == cache.StateLoading || entryState == cache.StateEmpty {
		fg := ColorTextSecondary
		if isLight {
			fg = myui.Hex("#475569")
		}
		myui.Column(c.Key("stage-loading")).Fill().Center().Gap(10).DragWindow().Children(func() {
			myui.Spinner(c)
			myui.Text(c, a.tr().DecodingImage).FontSize(12.5).TextColor(fg)
		})
		return
	}

	if entryState == cache.StateError || asset == nil {
		tr := a.tr()
		msg := tr.DecodeFailed
		if loadErr != nil {
			msg = loadErr.Error()
		}
		titleFg := ColorTextPrimary
		subFg := ColorTextMuted
		if isLight {
			titleFg = myui.Hex("#0F172A")
			subFg = myui.Hex("#475569")
		}
		myui.Column(c.Key("stage-error")).Fill().Center().Gap(10).DragWindow().Children(func() {
			myui.Text(c, tr.DecodeFailed).FontSize(15).Bold().TextColor(titleFg)
			myui.Text(c, msg).FontSize(12).TextColor(subFg)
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

	showAlphaGrid := st.Settings.ShowAlphaGrid && (asset.HasAlpha || asset.Format == decoder.FormatSVG)
	canvas.Draw(func(p *myui.Painter, r myui.Rect) {
		dst := myui.Rect{
			X: r.X + dispRect.X,
			Y: r.Y + dispRect.Y,
			W: dispRect.W,
			H: dispRect.H,
		}

		if !roaming && !st.PureCanvas {
			shadowCol := ColorPhotoShadow
			if isLight {
				shadowCol = myui.RGBA(15, 23, 42, 0.18)
			}
			p.Shadow(dst, 2, 0, 12, 32, 0, shadowCol)
		}

		if showAlphaGrid {
			a.drawInBoundsAlphaGrid(p, dst)
		}

		frameRim := myui.RGBA(255, 255, 255, 0.08)
		if isLight {
			frameRim = myui.RGBA(15, 23, 42, 0.10)
		}

		drawContent := func() {
			if a.drawImageHook != nil && asset.Bitmap != nil {
				a.drawImageHook(p, r, dst, asset)
				if !roaming && !st.PureCanvas {
					p.Stroke(dst, frameRim, 0, 1)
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
			if !roaming && !st.PureCanvas {
				p.Stroke(dst, frameRim, 0, 1)
			}
		}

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
	isLight := st.BgStyle == app.BgGalleryLight

	contentW := clamp32F(st.StageW-104, 380, 720)

	primaryCol := ColorTextPrimary
	subCol := myui.Hex("#94A3B8")
	mutedCol := myui.Hex("#8B95A5")
	linkCol := ColorAccentBright
	linkHovCol := myui.Hex("#BAE6FD")
	icoBaseCol := ColorAccentCyan
	rowHovBg := myui.RGBA(255, 255, 255, 0.10)
	rowHovBorder := myui.RGBA(255, 255, 255, 0.14)
	shadowAlpha := float32(0.42)
	if isLight {
		primaryCol = myui.Hex("#0F172A")
		subCol = myui.Hex("#475569")
		mutedCol = myui.Hex("#64748B")
		linkCol = myui.Hex("#0284C7")
		linkHovCol = myui.Hex("#0369A1")
		icoBaseCol = myui.Hex("#0284C7")
		rowHovBg = myui.RGBA(15, 23, 42, 0.06)
		rowHovBorder = myui.RGBA(15, 23, 42, 0.10)
		shadowAlpha = 0.0
	}

	// Open, borderless Viewer Welcome with symmetric [ Start (Left) | Recent (Right) ] columns
	empty := myui.Column(c.Key("empty-darkroom")).
		Fill().Center().Padding(36, 32, 32, 32).
		DragWindow()

	empty.Children(func() {
		col := myui.Column(c.Key("welcome-vscode-layout")).
			Width(contentW).
			AlignItems(myui.Start).
			Gap(30).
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
						Shadow(0, 8, 22, 0, myui.RGBA(0, 0, 0, 0.30)).
						Children(func() {
							myui.Image(c, brandIconBitmap).Size(56, 56).Radius(13)
						})
				}
				myui.Column(c.Key("welcome-brand-titles")).AlignItems(myui.Start).Gap(4).Children(func() {
					t1 := myui.Text(c, "aicsiy").
						FontSize(30).FontWeight(600).TextColor(primaryCol).
						NoWrap().Shrink(0)
					t2 := myui.Text(c, tr.WelcomeHeroSub).
						FontSize(15.5).FontWeight(400).TextColor(subCol).
						NoWrap().Shrink(0)
					if shadowAlpha > 0 {
						t1.TextShadow(0, 1, 8, myui.RGBA(0, 0, 0, shadowAlpha))
						t2.TextShadow(0, 1, 6, myui.RGBA(0, 0, 0, shadowAlpha*0.85))
					}
				})
			})

			buildStartColumn := func() {
				myui.Column(c.Key("welcome-start-sec")).
					Grow(1).Shrink(1).Basis(0).MinWidth(180).
					AlignItems(myui.Start).Gap(4).
					Children(func() {
						sh := myui.Text(c, tr.WelcomeStartHeading).
							Margin(0, 0, 4, 0).
							FontSize(13.5).FontWeight(600).TextColor(primaryCol).
							NoWrap()
						if shadowAlpha > 0 {
							sh.TextShadow(0, 1, 5, myui.RGBA(0, 0, 0, shadowAlpha*0.85))
						}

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
							txtCol := linkCol
							icoCol := icoBaseCol
							if hov {
								row.Background(rowHovBg).Border(1, rowHovBorder)
								txtCol = linkHovCol
								icoCol = linkHovCol
							}
							row.Children(func() {
								myui.Icon(c, ico).Size(15, 15).TextColor(icoCol).Shrink(0)
								lt := myui.Text(c, label).FontSize(13).FontWeight(500).TextColor(txtCol).NoWrap().Shrink(0)
								if shadowAlpha > 0 {
									lt.TextShadow(0, 1, 4, myui.RGBA(0, 0, 0, shadowAlpha*0.75))
								}
								if shortcut != "" && hov {
									myui.Text(c, shortcut).Margin(0, 0, 0, 6).
										FontSize(10.5).Font("monospace").TextColor(mutedCol).NoWrap().Shrink(0)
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
			}

			buildRecentColumn := func() {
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

				myui.Column(c.Key("welcome-recent-sec")).
					Grow(1).Shrink(1).Basis(0).MinWidth(200).
					AlignItems(myui.Start).Gap(4).
					Children(func() {
						myui.Row(c).FillWidth().Margin(0, 0, 4, 0).AlignItems(myui.Center).Gap(10).Children(func() {
							rh := myui.Text(c, tr.WelcomeRecentHeading).
								FontSize(13.5).FontWeight(600).TextColor(primaryCol).
								NoWrap()
							if shadowAlpha > 0 {
								rh.TextShadow(0, 1, 5, myui.RGBA(0, 0, 0, shadowAlpha*0.85))
							}
							if len(validRecents) > 0 {
								clrBtn := myui.Box(c.Key("welcome-recent-clear")).
									Height(22).Padding(0, 7).Center().Radius(6).
									Cursor(myui.CursorPointer).
									Label(tr.WelcomeRecentClear)
								clrFg := mutedCol
								if clrBtn.Hovered() {
									clrBtn.Background(rowHovBg)
									clrFg = primaryCol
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
								p1 := myui.Text(c, tr.WelcomeRecentEmptyPre).
									FontSize(12.5).TextColor(subCol)
								inlineOpen := myui.Box(c.Key("welcome-recent-open-inline")).
									Padding(1, 4).Radius(5).
									Cursor(myui.CursorPointer).
									Label(tr.WelcomeOpenBtn)
								inlineCol := linkCol
								if inlineOpen.Hovered() {
									inlineOpen.Background(rowHovBg)
									inlineCol = linkHovCol
								}
								inlineOpen.Children(func() {
									myui.Text(c, tr.WelcomeOpenBtn).FontSize(12.5).FontWeight(500).TextColor(inlineCol).NoWrap()
								})
								if inlineOpen.Clicked() {
									a.openFilePicker()
								}
								p2 := myui.Text(c, tr.WelcomeRecentEmptyPost).
									FontSize(12.5).TextColor(subCol)
								if shadowAlpha > 0 {
									p1.TextShadow(0, 1, 4, myui.RGBA(0, 0, 0, shadowAlpha*0.75))
									p2.TextShadow(0, 1, 4, myui.RGBA(0, 0, 0, shadowAlpha*0.75))
								}
							})
						} else {
							for i, rp := range validRecents {
								rp := rp
								baseName := filepath.Base(rp)
								parentDir := filepath.Dir(rp)
								recRow := myui.Row(c.Key(fmt.Sprintf("welcome-recent-%d", i))).
									FillWidth().Height(28).Padding(0, 8).Margin(0, 0, 0, -8).Gap(8).
									AlignItems(myui.Center).Radius(7).
									Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
									Cursor(myui.CursorPointer).
									Tooltip(rp).
									Label(baseName)
								hov := recRow.Hovered()
								nameCol := linkCol
								if hov {
									recRow.Background(rowHovBg)
									nameCol = linkHovCol
								}
								recRow.Children(func() {
									nt := myui.Text(c, baseName).FontSize(12.5).FontWeight(500).TextColor(nameCol).NoWrap().Shrink(0)
									if shadowAlpha > 0 {
										nt.TextShadow(0, 1, 4, myui.RGBA(0, 0, 0, shadowAlpha*0.75))
									}
									myui.Text(c, parentDir).Grow(1).MinWidth(0).FontSize(11.5).TextColor(mutedCol).
										SingleLine().TruncateMiddle()
								})
								if recRow.Clicked() {
									a.requestOpenTargets([]string{rp})
								}
							}
						}
					})
			}

			// 2. Symmetric Two-Column Body: [ Start (Left) | Recent (Right) ]
			if st.StageW >= 540 {
				myui.Row(c.Key("welcome-body-row")).
					FillWidth().AlignItems(myui.Start).Gap(44).
					Children(func() {
						buildStartColumn()
						buildRecentColumn()
					})
			} else {
				myui.Column(c.Key("welcome-body-col")).
					FillWidth().AlignItems(myui.Start).Gap(22).
					Children(func() {
						buildStartColumn()
						buildRecentColumn()
					})
			}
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
