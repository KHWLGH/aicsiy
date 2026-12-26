package ui

import (
	"errors"
	"fmt"
	"image"
	"math"
	"path/filepath"
	"sync"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/i18n"
	"aicsiy/internal/radiance"
	"aicsiy/resources"

	"github.com/egoist/mygo/transfer"
	myui "github.com/egoist/mygo/ui"
)

// computeDisplayHeadroom computes the linear HDR display headroom (PeakNits / SDRWhiteNits)
// fed to GPUGrader.DisplayHeadroom for ISO 21496-1 Gain-Map reconstruction:
//   - On SDR displays (!hdrDisplay), returns exactly 1.0 so Gain-Map weight W=0 outputs the SDR base directly.
//   - On HDR displays, queries painter headroom/peak luminance if exposed, otherwise derives from system peak/SDR white ratio.
func computeDisplayHeadroom(p *myui.Painter, hdrDisplay bool) float32 {
	if !hdrDisplay {
		return 1.0
	}
	if p != nil {
		if dh, ok := any(p).(interface{ DisplayHeadroom() float32 }); ok {
			if h := dh.DisplayHeadroom(); h >= 1.0 && !math.IsNaN(float64(h)) && !math.IsInf(float64(h), 0) {
				return clamp32F(h, 1.0, 16.0)
			}
		}
		if pk, ok := any(p).(interface{ HDRMaxLuminance() float32 }); ok {
			if peakNits := pk.HDRMaxLuminance(); peakNits >= 80.0 && !math.IsNaN(float64(peakNits)) && !math.IsInf(float64(peakNits), 0) {
				sdrWhite := max(radiance.DisplaySDRWhiteNits(), 80.0)
				return clamp32F(peakNits/sdrWhite, 1.0, 16.0)
			}
		}
	}
	sdrWhite := max(radiance.DisplaySDRWhiteNits(), 80.0)
	// Reference BT.2408 / VESA HDR display peak (1000 nits) over system SDR content white level.
	const defaultHDRPeakNits = float32(1000.0)
	return clamp32F(defaultHDRPeakNits/sdrWhite, 1.0, 16.0)
}

type dualPageRenderInfo struct {
	paired     bool
	spread     app.DualPageSpread
	leftPath   string
	rightPath  string
	leftAsset  *decoder.Asset
	rightAsset *decoder.Asset
	leftRatio  float32
	rightRatio float32
	totalW     float32
	totalH     float32
}

const dualPageGutterRatio = float32(0.004)

func (a *AppUI) resolveDualPageSpread(curAsset *decoder.Asset) dualPageRenderInfo {
	st := a.State
	if st == nil || st.Mode != app.ModeInspect || st.Compare.Active || st.ReadingLayout == app.ReadingSingle || st.Playlist.Len() <= 1 {
		return dualPageRenderInfo{}
	}
	curIdx := st.Playlist.Index()
	if curAsset != nil && curAsset.Width > 0 && curAsset.Height > 0 {
		st.SetPageDims(curAsset.Path, curAsset.Width, curAsset.Height)
	}
	spread := st.DualPagePair(curIdx)
	if !spread.IsPaired || spread.PartnerIdx < 0 {
		return dualPageRenderInfo{spread: spread}
	}

	partnerPath := st.Playlist.At(spread.PartnerIdx)
	var partnerAsset *decoder.Asset
	if partnerPath != "" && st.Cache != nil {
		pState, pa, _ := st.Cache.Get(partnerPath)
		if pState == cache.StateEmpty {
			st.RestorePrefetch()
			_, pa, _ = st.Cache.Get(partnerPath)
		}
		if pa != nil && pa.Width > 0 && pa.Height > 0 {
			partnerAsset = pa
			st.SetPageDims(pa.Path, pa.Width, pa.Height)
			// Re-evaluate spread now that partner dimensions are known (auto-solo if partner is wide).
			spread = st.DualPagePair(curIdx)
			if !spread.IsPaired || spread.PartnerIdx < 0 {
				return dualPageRenderInfo{spread: spread}
			}
		}
	}

	leftPath := st.Playlist.At(spread.LeftIdx)
	rightPath := st.Playlist.At(spread.RightIdx)
	var leftAsset, rightAsset *decoder.Asset
	if spread.LeftIdx == curIdx {
		leftAsset = curAsset
		rightAsset = partnerAsset
	} else {
		leftAsset = partnerAsset
		rightAsset = curAsset
	}

	pageDims := func(ast *decoder.Asset, fallbackW, fallbackH float32) (float32, float32) {
		if ast != nil && ast.Width > 0 && ast.Height > 0 {
			return a.displayedBaseSize(float32(ast.Width), float32(ast.Height))
		}
		if fallbackW > 0 && fallbackH > 0 {
			return fallbackW, fallbackH
		}
		return 0, 0
	}
	cw, ch := float32(0), float32(0)
	if curAsset != nil {
		cw, ch = a.displayedBaseSize(float32(curAsset.Width), float32(curAsset.Height))
	}
	lw, lh := pageDims(leftAsset, cw, ch)
	rw, rh := pageDims(rightAsset, cw, ch)
	if lw <= 0 || lh <= 0 || rw <= 0 || rh <= 0 {
		return dualPageRenderInfo{spread: spread}
	}
	commonH := max(lh, rh)
	scaledLW := lw * (commonH / lh)
	scaledRW := rw * (commonH / rh)
	gutter := max(commonH*dualPageGutterRatio, 2)
	totalW := scaledLW + scaledRW + gutter
	return dualPageRenderInfo{
		paired:     true,
		spread:     spread,
		leftPath:   leftPath,
		rightPath:  rightPath,
		leftAsset:  leftAsset,
		rightAsset: rightAsset,
		leftRatio:  scaledLW / totalW,
		rightRatio: scaledRW / totalW,
		totalW:     totalW,
		totalH:     commonH,
	}
}

var getBrandIconBitmap = sync.OnceValue(func() *myui.Bitmap {
	bmp, _ := myui.DecodeBitmap(resources.IconPNG)
	return bmp
})

// StageState stores ephemeral pointer gesture state & post-upload pixel release.
type StageState struct {
	panning         bool
	snapDst         bool
	lastX           float32
	lastY           float32
	displayedID     string
	seededThumbPath string
	drawnFrames     int
	dragOver        bool

	loadingPath  string
	loadingSince time.Time
	gridVals     *uiShaderValues
}

// previewLoadingPillDelay 为预览缩略图或慢速加载态显示轻量状态胶囊前的延迟阈值，避免本地快速解码闪烁。
const previewLoadingPillDelay = 200 * time.Millisecond

// loadingStatusLabel 返回加载态文案：仅当缩略图来自云端回退时显示云端加载文案，否则显示本地解码文案。
// 纯内存查询，UI 线程零文件 I/O。
func (a *AppUI) loadingStatusLabel(path string) string {
	if path != "" && a.thumbStore != nil && a.thumbStore.IsCloudThumb(path) {
		return a.tr().DownloadingCloudImage
	}
	return a.tr().DecodingImage
}

// buildLoadingStatusPill 在预览缩略图或慢速槽位上方渲染轻量、非遮挡的浮层状态胶囊。
func (a *AppUI) buildLoadingStatusPill(c *myui.Context, key, path string, bottom float32, align myui.Align, sidePad float32) {
	msg := a.loadingStatusLabel(path)
	anchor := myui.Row(c.Key(key + "-anchor")).Absolute().Bottom(bottom).Left(0).Right(0).Justify(align).IgnoreInput(true).PassThrough()
	switch align {
	case myui.Start:
		anchor.Padding(0, 0, 0, sidePad)
	case myui.End:
		anchor.Padding(0, sidePad, 0, 0)
	}
	anchor.Children(func() {
		pill := myui.Row(c.Key(key)).Height(28).Padding(0, 12, 0, 10).Gap(7).AlignItems(myui.Center).IgnoreInput(true).PassThrough()
		a.styleAcrylicPopover(pill, RadiusContainer)
		pill.Children(func() {
			myui.Spinner(c).FontSize(12.5).TextColor(ColorTextSecondary).Shrink(0)
			myui.Text(c, msg).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
		})
	})
}

func (a *AppUI) drawInBoundsAlphaGrid(p *myui.Painter, dst myui.Rect) {
	light := a.State.Settings.AlphaGridLight
	if p.Accelerated() {
		lightVal := float32(0.0)
		if light {
			lightVal = 1.0
		}
		a.stage.drawAlphaGrid(p, dst, 10.0, lightVal)
		return
	}
	c0 := myui.Hex("#212124")
	c1 := myui.Hex("#2B2B2F")
	if light {
		c0 = myui.Hex("#F9FAFC")
		c1 = myui.Hex("#E0E4EA")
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
func (a *AppUI) buildStage(c *myui.Context, stageW, stageH float32) (imgW, imgH float32, insets app.SafeInsets, topHovered, chromeHovered bool) {
	st := a.State
	// Evaluate target Safe Stage Insets using the resting stage width so narrow (<660px)
	// margin changes commit once at t=0 rather than popping mid-animation during sidebar slides.
	if a.restingStageW > 0 {
		st.StageW = a.restingStageW
	} else {
		st.StageW = stageW
	}
	st.StageH = stageH
	targetInsets := st.ActiveInsets()
	st.StageW = stageW
	insets = targetInsets
	roaming := false

	entryState, asset, loadErr := st.CurrentAsset()
	dual := a.resolveDualPageSpread(asset)
	if asset != nil {
		if dual.paired {
			imgW, imgH = dual.totalW, dual.totalH
		} else {
			imgW, imgH = a.displayedBaseSize(float32(asset.Width), float32(asset.Height))
		}
		if canSeedFilmstripThumb(asset) && a.thumbStore != nil {
			// 云端缩略图在本地资源就绪后需要升级为本地高清缩略图。
			if a.stage.seededThumbPath != asset.Path || a.thumbStore.PeekBitmap(asset.Path) == nil || a.thumbStore.IsCloudThumb(asset.Path) {
				a.thumbStore.Seed(asset.Path, asset.Thumb)
				a.stage.seededThumbPath = asset.Path
			}
		}
		if dual.paired && a.thumbStore != nil {
			for _, pa := range []*decoder.Asset{dual.leftAsset, dual.rightAsset} {
				if pa != nil && pa != asset && canSeedFilmstripThumb(pa) && (a.thumbStore.PeekBitmap(pa.Path) == nil || a.thumbStore.IsCloudThumb(pa.Path)) {
					a.thumbStore.Seed(pa.Path, pa.Thumb)
				}
			}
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

	// Smoothly animate Safe Stage insets in lockstep with drawer-width (180ms EaseOut)
	insetsAnim := myui.Animation{Duration: stageTransitionDuration, Ease: myui.EaseOut}
	rawTop := stage.AnimateTo("inset-top", targetInsets.Top, insetsAnim)
	rawBot := stage.AnimateTo("inset-bottom", targetInsets.Bottom, insetsAnim)
	rawLeft := stage.AnimateTo("inset-left", targetInsets.Left, insetsAnim)
	rawRight := stage.AnimateTo("inset-right", targetInsets.Right, insetsAnim)
	insetsAnimating := math.Abs(float64(rawTop-targetInsets.Top)) > 0.25 ||
		math.Abs(float64(rawBot-targetInsets.Bottom)) > 0.25 ||
		math.Abs(float64(rawLeft-targetInsets.Left)) > 0.25 ||
		math.Abs(float64(rawRight-targetInsets.Right)) > 0.25
	insets = app.SafeInsets{
		Top:    float32(math.Round(float64(rawTop))),
		Bottom: float32(math.Round(float64(rawBot))),
		Left:   float32(math.Round(float64(rawLeft))),
		Right:  float32(math.Round(float64(rawRight))),
	}
	if asset != nil {
		roaming = st.Viewport.IsRoaming(stageW, stageH, imgW, imgH, insets)
	}

	if st.Mode == app.ModeInspect && st.Compare.Active {
		a.stage.loadingPath = ""
		a.stage.loadingSince = time.Time{}
		topHovered, chromeHovered = a.buildCompareStage(c, stage, stageW, stageH, insets, insetsAnimating)
		return 0, 0, insets, topHovered, chromeHovered
	}
	a.compareUI.resetLoadingTimers()

	// Fallback stage-wide wheel/pinch zoom so scrolling over any stage overlay (Crop handles, Split curtain, etc.)
	// zooms smoothly around the cursor even when sibling overlays sit above stage-canvas.
	stage.HandleInput(func(ev myui.InputEvent) bool {
		if ev.Kind == myui.InputPointerMove {
			return a.handleStagePointerMove(ev, stageW, stageH)
		}
		if !st.HasImage() || imgW <= 0 || imgH <= 0 {
			return false
		}
		switch ev.Kind {
		case myui.InputZoom:
			a.wakeChrome()
			a.noteInteractiveGesture(ev.Time)
			if ev.Scale > 0 {
				st.Viewport.ZoomAt(ev.X, ev.Y, stageW, stageH, imgW, imgH, ev.Scale, insets)
				a.requestFullResIfNeeded(st.Playlist.Current(), st.Viewport, false)
			}
			return true
		case myui.InputScroll:
			a.wakeChrome()
			ev = a.normalizeScroll(ev)
			ctrlHeld := ev.Mods&myui.Cmd != 0 || ev.Mods&myui.Ctrl != 0
			altHeld := ev.Mods&myui.Alt != 0
			if a.spotHealActive() && !ctrlHeld && !altHeld {
				if delta := dominantScroll(ev, -1); delta != 0 && a.handleSpotHealWheel(delta) {
					return true
				}
			}
			// In Fit-Width long-image reading mode, plain mouse wheel scrolls smoothly vertically down the page!
			if !ctrlHeld && !altHeld && st.Viewport.FitWidthMode && st.Mode == app.ModeInspect {
				dy := -ev.DY
				if !ev.Precise {
					dy *= 48
				}
				a.noteInteractiveGesture(ev.Time)
				st.Viewport.Pan(-ev.DX, dy, stageW, stageH, imgW, imgH, insets)
				return true
			}
			if !ev.Precise && !ctrlHeld && !altHeld && st.Settings.WheelMode == app.WheelNavigate && st.Mode == app.ModeInspect {
				if ev.DY > 0 || ev.DX > 0 {
					st.StepDualPage(+1)
				} else if ev.DY < 0 || ev.DX < 0 {
					st.StepDualPage(-1)
				}
				return true
			}
			if !ev.Precise || ctrlHeld || altHeld {
				a.handleCanvasWheelZoom(ev, stageW, stageH, imgW, imgH, insets)
				return true
			}
			// Touchpad two-finger scroll: pans when zoomed; in Fit it never zooms (pinch to zoom).
			if st.Viewport.FitMode {
				return true
			}
			a.noteInteractiveGesture(ev.Time)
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
		// 1. Canvas surface (+ corner minimap when zoomed)
		minimapHovered := a.buildCanvasSurface(c, stageW, stageH, imgW, imgH, insets, entryState, asset, dual, loadErr, roaming, insetsAnimating)

		// 2. Slideshow HUD + narrow-window active tool hint (top-center below 44px top bar)
		slideshowHovered := a.buildSlideshowHUD(c)
		a.buildFloatingStageToolHint(c)

		// 3. Unified docked bottom deck (optional 54px filmstrip band + 40/48px bottom console, or Pure Canvas exit)
		pureBottomHot := false
		if st.PureCanvas {
			pureBottomHot = a.chrome.pureBottomHot
			topHovered = a.chrome.pureTopHot
		}
		dockHovered := a.buildBottomDock(c, stageW, stageH, imgW, imgH, insets, asset, pureBottomHot)
		chromeHovered = slideshowHovered || dockHovered || minimapHovered || a.pixelInsp.barHovered
	})

	// 6. Right-click Liquid Glass Context Menu anchored anywhere on the stage
	// (when Eyedropper / Ruler is active, right-click exits the tool instead).
	if !a.pixelInsp.active {
		a.buildStageContextMenu(c, stage, stageW, stageH, imgW, imgH, insets)
	}

	// After at least 1 painted frame of a static raster-only bitmap, release CPU pixel buffers cleanly on main thread.
	// Hybrid SVG assets retain their fallback bitmap until needed for Quick Edit shader grading or >4096px zoom.
	if asset != nil && asset.Bitmap != nil && asset.SVG == nil {
		if a.stage.drawnFrames >= 1 {
			asset.MarkDisplayed()
		}
		a.stage.drawnFrames++
	}
	if dual.paired {
		for _, pa := range []*decoder.Asset{dual.leftAsset, dual.rightAsset} {
			if pa != nil && pa != asset && pa.Bitmap != nil && pa.SVG == nil {
				pa.MarkDisplayed()
			}
		}
	}

	return imgW, imgH, insets, topHovered, chromeHovered
}

func (a *AppUI) buildCanvasSurface(
	c *myui.Context,
	stageW, stageH, imgW, imgH float32,
	insets app.SafeInsets,
	entryState cache.EntryState,
	asset *decoder.Asset,
	dual dualPageRenderInfo,
	loadErr error,
	roaming bool,
	insetsAnimating bool,
) bool {
	st := a.State
	if !st.HasImage() {
		a.stage.loadingPath = ""
		a.stage.loadingSince = time.Time{}
		a.clearGraderAssetRefs()
		a.buildEmptyState(c)
		return false
	}

	if asset == nil && (entryState == cache.StateLoading || entryState == cache.StateEmpty) {
		curPath := st.Playlist.Current()
		now := c.Now()
		if curPath != a.stage.loadingPath || a.stage.loadingSince.IsZero() {
			a.stage.loadingPath = curPath
			a.stage.loadingSince = now
		}
		elapsed := now.Sub(a.stage.loadingSince)
		// 1. Instant 0ms visual arrival from already-cached filmstrip thumbnail while full image finishes decoding!
		if curPath != "" && a.thumbStore != nil {
			if thumbBmp := a.thumbStore.PeekBitmap(curPath); thumbBmp != nil {
				tw, th := thumbBmp.Size()
				if tw > 0 && th > 0 {
					disp := st.Viewport.DisplayRect(stageW, stageH, float32(tw), float32(th), insets)
					myui.Box(c.Key("stage-loading-thumb")).Absolute().Fill().DragWindow().Draw(func(p *myui.Painter, r myui.Rect) {
						dst := myui.Rect{X: r.X + disp.X, Y: r.Y + disp.Y, W: disp.W, H: disp.H}
						p.Image(thumbBmp, dst, myui.FillBox)
					})
					// 延迟约 200ms 后再显示轻量状态胶囊，避免本地快速解码闪烁。
					if elapsed < previewLoadingPillDelay {
						c.After(max(previewLoadingPillDelay-elapsed, time.Millisecond))
					} else {
						a.buildLoadingStatusPill(c, "stage-loading-pill", curPath, insets.Bottom+14, myui.Center, 0)
					}
					return false
				}
			}
		}
		// 2. Suppress spinner flash for fast (<90ms) cold decodes so switching feels seamless.
		if elapsed < 90*time.Millisecond {
			c.After(max(95*time.Millisecond-elapsed, time.Millisecond))
			myui.Box(c.Key("stage-loading-quiet")).Absolute().Fill().DragWindow()
			return false
		}
		myui.Column(c.Key("stage-loading")).Fill().Center().Gap(10).DragWindow().Children(func() {
			myui.Spinner(c)
			myui.Text(c, a.loadingStatusLabel(curPath)).FontSize(12.5).TextColor(ColorTextSecondary)
		})
		return false
	}
	a.stage.loadingPath = ""
	a.stage.loadingSince = time.Time{}

	if entryState == cache.StateError || asset == nil {
		tr := a.tr()
		needsPwd := errors.Is(loadErr, archive.ErrPasswordRequired) || errors.Is(loadErr, archive.ErrWrongPassword)
		if needsPwd && st.Playlist.IsArchive() {
			cur := st.Playlist.Current()
			errKey := cur + "|" + loadErr.Error()
			if !a.archivePwdOpen && a.archivePwdLastErr != errKey {
				a.archivePwdLastErr = errKey
				a.openArchivePasswordModal(st.Playlist.ArchivePath(), cur, errors.Is(loadErr, archive.ErrWrongPassword))
			}
			myui.Column(c.Key("stage-error")).Fill().Center().Gap(10).DragWindow().Children(func() {
				myui.Text(c, tr.ArchivePwdTitle).FontSize(15).Bold().TextColor(ColorTextPrimary)
				myui.Text(c, fmt.Sprintf(tr.ArchivePwdDescFmt, filepath.Base(st.Playlist.ArchivePath()))).
					FontSize(12).TextColor(ColorTextMuted)
				unlockBtn := myui.Box(c.Key("err-unlock-btn")).
					Margin(8, 0, 0, 0).Height(34).Padding(0, 16).Center().
					Cursor(myui.CursorPointer)
				StyleSubtleBtn(unlockBtn, RadiusInput, true, unlockBtn.Hovered())
				unlockBtn.Children(func() {
					myui.Text(c, tr.ArchivePwdUnlockBtn).FontSize(12.5).TextColor(ColorTextPrimary)
				})
				if unlockBtn.Clicked() {
					a.openArchivePasswordModal(st.Playlist.ArchivePath(), cur, false)
				}
			})
			return false
		}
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
			StyleSubtleBtn(openBtn, RadiusInput, false, openBtn.Hovered())
			openBtn.Children(func() {
				myui.Text(c, tr.ChooseAnother).FontSize(12.5).TextColor(ColorTextPrimary)
			})
			if openBtn.Clicked() {
				a.openFilePicker()
			}
		})
		return false
	}

	if !st.Viewport.FitMode && !a.isStagePanning() && !a.zoom.scrubbing && !a.zoom.dialDragging && stageW > 0 && stageH > 0 && imgW > 0 && imgH > 0 {
		st.Viewport.ClampPan(stageW, stageH, imgW, imgH, insets)
	}
	dispRect := st.Viewport.DisplayRect(stageW, stageH, imgW, imgH, insets)

	// Interactive full-stage viewport canvas (supports zoom & pan across Inspect, QuickEdit, and Annotate!)
	canvas := myui.Box(c.Key("stage-canvas")).Absolute().Fill()
	spaceHeld := c.KeyDown(myui.KeySpace) && !a.annotateUI.EditingText && !c.FocusTakesText()
	pannable := st.Viewport.IsRoaming(stageW, stageH, imgW, imgH, insets) || st.Viewport.FitWidthMode || st.Viewport.FitHeightMode
	canPan := pannable && (st.Mode == app.ModeInspect || spaceHeld || (st.Mode == app.ModeAnnotate && a.annotateUI.Tool == 0))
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
			a.wakeChrome()
			a.noteInteractiveGesture(ev.Time)
			if ev.Scale > 0 {
				st.Viewport.ZoomAt(ev.X, ev.Y, stageW, stageH, imgW, imgH, ev.Scale, insets)
				a.requestFullResIfNeeded(st.Playlist.Current(), st.Viewport, false)
			}
			return true
		case myui.InputScroll:
			a.wakeChrome()
			ev = a.normalizeScroll(ev)
			ctrlHeld := ev.Mods&myui.Cmd != 0 || ev.Mods&myui.Ctrl != 0
			altHeld := ev.Mods&myui.Alt != 0
			if a.spotHealActive() && !ctrlHeld && !altHeld {
				if delta := dominantScroll(ev, -1); delta != 0 && a.handleSpotHealWheel(delta) {
					return true
				}
			}
			// In Fit-Width long-image reading mode, plain mouse wheel scrolls smoothly vertically down the page!
			if !ctrlHeld && !altHeld && st.Viewport.FitWidthMode && st.Mode == app.ModeInspect {
				dy := -ev.DY
				if !ev.Precise {
					dy *= 48
				}
				a.noteInteractiveGesture(ev.Time)
				st.Viewport.Pan(-ev.DX, dy, stageW, stageH, imgW, imgH, insets)
				return true
			}
			// In QuickEdit & Annotate workspaces, mouse wheel ALWAYS zooms smoothly around cursor!
			if !ev.Precise && !ctrlHeld && !altHeld && st.Settings.WheelMode == app.WheelNavigate && st.Mode == app.ModeInspect {
				if ev.DY > 0 || ev.DX > 0 {
					st.StepDualPage(+1)
				} else if ev.DY < 0 || ev.DX < 0 {
					st.StepDualPage(-1)
				}
				return true
			}
			if !ev.Precise || ctrlHeld || altHeld {
				a.handleCanvasWheelZoom(ev, stageW, stageH, imgW, imgH, insets)
				return true
			}
			if !st.Viewport.FitMode {
				a.noteInteractiveGesture(ev.Time)
				st.Viewport.Pan(-ev.DX, -ev.DY, stageW, stageH, imgW, imgH, insets)
				return true
			}
			// Intentional horizontal two-finger touchpad swipe in Fit Inspect mode navigates Prev/Next image,
			// while vertical touchpad scroll in Fit stays safely inert (pinch zooms).
			if st.Mode == app.ModeInspect && math.Abs(float64(ev.DX)) > math.Abs(float64(ev.DY))*1.4 && ev.DX != 0 {
				steps := a.touchpad.stageSwipe.Steps(ev, ev.DX, 85)
				for ; steps > 0; steps-- {
					st.StepDualPage(+1)
				}
				for ; steps < 0; steps++ {
					st.StepDualPage(-1)
				}
			}
			return true // touchpad two-finger scroll never zooms in Fit (pinch zooms)
		case myui.InputPointerDown:
			a.wakeChrome()
			if ev.Button == 0 && ev.Clicks >= 2 && (st.Mode == app.ModeInspect || st.Mode == app.ModeAnnotate) {
				a.stage.panning = false
				st.Viewport.ToggleFitOrActual(ev.X, ev.Y, stageW, stageH, imgW, imgH, insets)
				if !st.Viewport.FitMode {
					a.requestFullResIfNeeded(st.Playlist.Current(), st.Viewport, true)
				}
				return true
			}
			if (ev.Button == 0 && pannable && (st.Mode == app.ModeInspect || spaceHeld || st.Mode == app.ModeAnnotate)) || (ev.Button == 2 && !a.spotHealActive()) {
				a.stage.panning = true
				a.stage.lastX = ev.X
				a.stage.lastY = ev.Y
				return true
			}
		case myui.InputPointerMove:
			if a.stage.panning {
				if ev.Button < 0 {
					a.stage.panning = false
					return false
				}
				dx := ev.X - a.stage.lastX
				dy := ev.Y - a.stage.lastY
				a.stage.lastX = ev.X
				a.stage.lastY = ev.Y
				st.Viewport.Pan(dx, dy, stageW, stageH, imgW, imgH, insets)
				return true
			}
			return a.handleStagePointerMove(ev, stageW, stageH)
		case myui.InputPointerUp:
			if a.stage.panning {
				a.stage.panning = false
				return true
			}
		}
		return false
	})

	showAlphaGrid := st.Settings.ShowAlphaGrid && (asset.HasAlpha || asset.Format == decoder.FormatSVG)
	// Clean Windows 11 Photos / Lightroom viewport clipping: keep zoomed photos cleanly framed
	// between top bar & bottom bar when chrome is visible (full-bleed 0..stageH in Pure Canvas / Auto-Hide),
	// eliminating abrupt mid-bar zoom tint seams and bright bleed behind toolbar labels.
	var topClip, botClip float32
	if !st.PureCanvas {
		chromeAlpha := float32(1.0)
		if st.Mode == app.ModeInspect && !st.SidebarOpen {
			chromeAlpha = a.inspectChromeAlpha()
		}
		topClip = topBarHeight * chromeAlpha
		switch {
		case st.Mode == app.ModeInspect:
			botClip = bottomBarHeight * chromeAlpha
		case st.Mode == app.ModeQuickEdit && st.CropActive && a.effectiveLayoutStageW(stageW) < 640:
			botClip = 84
		case st.Mode == app.ModeQuickEdit || st.Mode == app.ModeAnnotate:
			botClip = editBottomBarHeight
		}
	}
	canvas.Draw(func(p *myui.Painter, r myui.Rect) {
		dpiScale := safePixelScale(p.Scale())
		if st.Viewport.SyncDeviceScale(dpiScale) {
			p.After(0)
		}
		dst := myui.Rect{
			X: r.X + dispRect.X,
			Y: r.Y + dispRect.Y,
			W: dispRect.W,
			H: dispRect.H,
		}
		// Snap resting stage destination rectangle to exact physical device pixels so 1:1 and Fit
		// views (especially odd-dimensioned photos) never straddle half-texels on HiDPI displays.
		// Also preserve whole-pixel snapping while panning at exact 1:1 physical zoom (including 90°/270° rotated)
		// so screenshots stay razor sharp.
		// Disable per-frame pixel quantization while the sidebar or insets are animating so the photo
		// glides smoothly without 1px edge breathing jitter, then re-snap cleanly the instant it settles.
		snapDst := !a.drawerAnimating && !insetsAnimating && shouldSnapStageDst(a.isStagePanning(), a.zoom.scrubbing, a.zoom.dialDragging, dst, dpiScale, st.Viewport, imgW, imgH)
		a.stage.snapDst = snapDst
		if snapDst {
			px0 := float32(math.Round(float64(dst.X * dpiScale)))
			py0 := float32(math.Round(float64(dst.Y * dpiScale)))
			pw := max(float32(math.Round(float64(dst.W*dpiScale))), 1)
			ph := max(float32(math.Round(float64(dst.H*dpiScale))), 1)
			dst = myui.Rect{
				X: px0 / dpiScale,
				Y: py0 / dpiScale,
				W: pw / dpiScale,
				H: ph / dpiScale,
			}
		}

		clipRect := myui.Rect{
			X: r.X,
			Y: r.Y + topClip,
			W: r.W,
			H: max(r.H-topClip-botClip, 1),
		}
		p.Clip(clipRect, 0, func() {
			if !roaming && !st.PureCanvas {
				p.Shadow(dst, 1, 0, 6, 22, 0, ColorPhotoShadow)
			}

			if showAlphaGrid {
				a.drawInBoundsAlphaGrid(p, dst)
			}

			frameRim := ColorPhotoRim
			if a.effectiveIncreaseContrast() {
				frameRim = ColorHighContrastBorder
			}

			drawSingleAsset := func(pageDst myui.Rect, pageAsset *decoder.Asset, pagePath string) {
				if pageAsset == nil {
					if pagePath != "" && a.thumbStore != nil {
						if thumbBmp := a.thumbStore.PeekBitmap(pagePath); thumbBmp != nil {
							p.Image(thumbBmp, pageDst, myui.FillBox)
						}
					}
					return
				}
				showClip := a.anyClipWarningActive()
				// For unmodified SVGs in Inspect/Annotate within MyGo's 4096px vector atlas cap,
				// render true resolution-independent vector geometry; otherwise grade/render via GPU Bitmap!
				if pageAsset.SVG != nil && !a.Recipe.IsModified() && !showClip && st.Viewport.Rotation90 == 0 && !st.Viewport.FlipH && !st.Viewport.FlipV && (pageDst.W*dpiScale > 4080 || pageDst.H*dpiScale > 4080) {
					used := false
					p.Clip(pageDst, 0, func() {
						used = pageAsset.DrawVectorRegion(p, pageDst, clipRect, func() {
							if st.Host != nil {
								st.Host.Update(func() {})
							}
						})
					})
					if used {
						a.clearGraderAssetRefs()
						if !roaming && !st.PureCanvas {
							p.Stroke(pageDst, frameRim, 0, 1)
						}
						return
					}
				}
				// For tall/wide oversized raster images (e.g. long screenshots / comics >12288px), stream crisp 1024px
				// full-resolution tiles asynchronously for the visible viewport once zoomed past the capped overview
				// texture (including 90° rotate & flip!), smoothly falling back to the overview while tiles slice off-thread.
				if pageAsset.HasRasterTiles() && !a.Recipe.IsModified() && !showClip && !st.Viewport.Pixelated && pageAsset.Bitmap != nil {
					bw, bh := pageAsset.Bitmap.Size()
					rotSwap := st.Viewport.Rotation90 == 90 || st.Viewport.Rotation90 == 270
					if rotSwap {
						bw, bh = bh, bw
					}
					if pageDst.W*dpiScale > float32(bw)*1.02 || pageDst.H*dpiScale > float32(bh)*1.02 {
						used := false
						var tileOpts decoder.RasterRegionOptions
						if st.Host != nil {
							tileOpts.OnReady = func() {
								st.Host.Update(func() {})
							}
						}
						p.Clip(pageDst, 0, func() {
							used = pageAsset.DrawRasterRegionTransformed(p, pageDst, clipRect, st.Viewport.Rotation90, st.Viewport.FlipH, st.Viewport.FlipV, tileOpts)
						})
						if used {
							a.clearGraderAssetRefs()
							if !roaming && !st.PureCanvas {
								p.Stroke(pageDst, frameRim, 0, 1)
							}
							return
						}
					}
				}
				preferLiveVectorSVG := pageAsset.SVG != nil &&
					st.Mode != app.ModeQuickEdit &&
					!a.Recipe.IsModified() &&
					!showClip &&
					pageDst.W*dpiScale <= 4080 &&
					pageDst.H*dpiScale <= 4080

				if !preferLiveVectorSVG && a.drawImageHook != nil && (pageAsset.Bitmap != nil || (pageAsset.AnimDecoder != nil && (a.isEditingMode() || a.Recipe.IsModified()))) {
					if pageAsset.Bitmap == nil && pageAsset.AnimDecoder != nil {
						var pos time.Duration
						if pageAsset.Player != nil {
							pos = pageAsset.Player.Position()
						}
						if snapBmp := pageAsset.EnsureAnimStaticBitmap(pos); snapBmp != nil {
							tmpAsset := &decoder.Asset{
								Path:     pageAsset.Path,
								Format:   pageAsset.Format,
								Width:    pageAsset.Width,
								Height:   pageAsset.Height,
								HasAlpha: pageAsset.HasAlpha,
								Bitmap:   snapBmp,
							}
							a.drawImageHook(p, pageDst, tmpAsset)
							if !roaming && !st.PureCanvas {
								p.Stroke(pageDst, frameRim, 0, 1)
							}
							return
						}
					}
					a.drawImageHook(p, pageDst, pageAsset)
					if !roaming && !st.PureCanvas {
						p.Stroke(pageDst, frameRim, 0, 1)
					}
					return
				}

				a.clearGraderAssetRefs()
				cx := pageDst.X + pageDst.W/2
				cy := pageDst.Y + pageDst.H/2
				unrotW, unrotH := pageDst.W, pageDst.H
				if st.Viewport.Rotation90 == 90 || st.Viewport.Rotation90 == 270 {
					unrotW, unrotH = pageDst.H, pageDst.W
				}
				unrotRect := myui.Rect{
					X: cx - unrotW/2,
					Y: cy - unrotH/2,
					W: unrotW,
					H: unrotH,
				}

				paintAsset := func() {
					if pageAsset.SVG != nil && unrotW*dpiScale <= 4080 && unrotH*dpiScale <= 4080 {
						p.Image(pageAsset.SVG, unrotRect, myui.FillBox)
					} else if pageAsset.Bitmap != nil {
						p.Image(pageAsset.Bitmap, unrotRect, myui.FillBox)
					} else if pageAsset.SVG != nil {
						p.Image(pageAsset.SVG, unrotRect, myui.FillBox)
					}
				}

				if st.Viewport.Rotation90 != 0 || st.Viewport.FlipH || st.Viewport.FlipV {
					sx, sy := float32(1.0), float32(1.0)
					if st.Viewport.FlipH {
						sx = -1.0
					}
					if st.Viewport.FlipV {
						sy = -1.0
					}
					xform := myui.Rotation(float32(st.Viewport.Rotation90)).Then(myui.Scaling(sx, sy))
					p.Transform(xform, cx, cy, paintAsset)
				} else {
					paintAsset()
				}
				if !roaming && !st.PureCanvas {
					p.Stroke(pageDst, frameRim, 0, 1)
				}
			}

			if dual.paired {
				leftW := dst.W * dual.leftRatio
				rightW := dst.W * dual.rightRatio
				gutterW := max(dst.W-leftW-rightW, 0)
				leftDst := myui.Rect{X: dst.X, Y: dst.Y, W: max(leftW, 1), H: dst.H}
				rightDst := myui.Rect{X: dst.X + leftW + gutterW, Y: dst.Y, W: max(rightW, 1), H: dst.H}
				drawSingleAsset(leftDst, dual.leftAsset, dual.leftPath)
				drawSingleAsset(rightDst, dual.rightAsset, dual.rightPath)
				spineX := dst.X + leftW + gutterW*0.5
				p.Line(spineX, dst.Y, spineX, dst.Y+dst.H, 1, ColorHairline)
			} else {
				drawSingleAsset(dst, asset, st.Playlist.Current())
			}
		})
	})

	if !dual.paired && asset.AnimDecoder != nil && !a.isEditingMode() && !a.Recipe.IsModified() {
		a.clearGraderAssetRefs()
		if player := asset.EnsurePlayer(); player != nil {
			canvas.Children(func() {
				myui.Box(c.Key("stage-anim-clip")).Absolute().Left(0).Right(0).Top(topClip).Bottom(botClip).Clip().PassThrough().Children(func() {
					unrotW, unrotH := dispRect.W, dispRect.H
					if st.Viewport.Rotation90 == 90 || st.Viewport.Rotation90 == 270 {
						unrotW, unrotH = dispRect.H, dispRect.W
					}
					cx := dispRect.X + dispRect.W/2
					cy := dispRect.Y + dispRect.H/2 - topClip
					vid := myui.Video(c.Key("stage-anim-video"), player).
						Absolute().
						Left(cx-unrotW/2).Top(cy-unrotH/2).
						Size(unrotW, unrotH).
						Fit(myui.FillBox).
						PassThrough()
					if st.Viewport.Rotation90 != 0 {
						vid.Rotate(float32(st.Viewport.Rotation90))
					}
					if st.Viewport.FlipH || st.Viewport.FlipV {
						sx, sy := float32(1.0), float32(1.0)
						if st.Viewport.FlipH {
							sx = -1.0
						}
						if st.Viewport.FlipV {
							sy = -1.0
						}
						vid.Scale(sx, sy)
					}
				})
			})
		}
	}

	a.buildQuickEditStageOverlay(c, dispRect, asset)
	if !dual.paired {
		a.buildPixelInspectorOverlay(c, stageW, stageH, imgW, imgH, insets, dispRect, topClip, botClip, roaming, asset)
	}

	return a.buildZoomMinimap(c, stageW, stageH, imgW, imgH, insets, dispRect, topClip, botClip, asset)
}

// attachFileDragOut turns el into a native OS OLE drag source for the active image path so users can
// drag images straight from aicsiy into WeChat, QQ, browsers, Photoshop, or Explorer folders.
func (a *AppUI) attachFileDragOut(el myui.Element, path string, asset *decoder.Asset) {
	if path == "" || !filepath.IsAbs(path) {
		return
	}
	var opts transfer.DragOptions
	opts.Operations = transfer.Copy
	if asset != nil && asset.Thumb != nil {
		b := asset.Thumb.Bounds()
		if b.Dx() > 0 && b.Dy() > 0 {
			opts.Preview = asset.Thumb
			opts.Hotspot = image.Pt(b.Dx()/2, b.Dy()/2)
		}
	}
	el.DragDataFrom(func() transfer.Data {
		d, err := transfer.FileData(path)
		if err != nil {
			return transfer.Data{}
		}
		return d
	}, opts)
}

// emptyStateHint is the single quiet line shown on the empty (no-Welcome) canvas.
func emptyStateHint(lang i18n.Lang) string {
	if lang == i18n.LangZH {
		return "拖入图片，或按 " + formatPlatformShortcutText("Ctrl+O") + " 打开"
	}
	return "Drop an image, or press " + formatPlatformShortcutText("Ctrl+O") + " to open"
}

func (a *AppUI) buildEmptyState(c *myui.Context) {
	st := a.State

	// Chrome-less empty canvas (no Welcome card / buttons): the window simply looks like the
	// viewer with nothing loaded. Opening stays one gesture away — drop files anywhere (the stage
	// shows its accent outline), Ctrl+O / Ctrl+V / Ctrl+K, the top-bar buttons, or right-click.
	hint := emptyStateHint(st.Lang)
	hintCol := ColorTextMuted
	if a.stage.dragOver {
		hintCol = ColorTextSecondary
	}

	empty := myui.Column(c.Key("empty-darkroom")).
		Fill().Center().Padding(topBarHeight+16, 20, 24, 20).
		DragWindow()
	modalOpen := st.PaletteOpen || a.renameOpen || a.archivePwdOpen || a.confirmDeleteOpen || a.batchModalOpen() || a.savePrompt != savePromptNone || len(a.pendingOpenPaths) > 0
	empty.Children(func() {
		if !modalOpen {
			myui.Text(c, hint).FontSize(12).TextColor(hintCol).NoWrap()
		}
	})
}

// shouldSnapStageDst reports whether dst should snap to whole physical device pixels.
// Resting frames always snap; during active panning, exact 1:1 physical zoom also snaps
// (using post-rotation EffectiveSize so 90°/270° rotated images stay razor-sharp).
func shouldSnapStageDst(
	panning, scrubbing, dialDragging bool,
	dst myui.Rect,
	dpiScale float32,
	vp app.Viewport,
	imgW, imgH float32,
) bool {
	if !panning && !scrubbing && !dialDragging {
		return true
	}
	if panning && !scrubbing && !dialDragging {
		ew, eh := vp.EffectiveSize(imgW, imgH)
		if math.Abs(float64(dst.W*dpiScale)-float64(ew)) < 0.75 && math.Abs(float64(dst.H*dpiScale)-float64(eh)) < 0.75 {
			return true
		}
	}
	return false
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
