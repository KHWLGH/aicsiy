package ui

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/radiance"

	myui "github.com/egoist/mygo/ui"
)

// CompareUIState tracks ephemeral pointer, drop, and per-item context menu state for Dual-Image Compare.
type CompareUIState struct {
	panning       bool
	panSlot       app.CompareSlot
	lastX         float32
	lastY         float32
	draggingSplit bool
	dragOverA     bool
	dragOverB     bool
	lastPaneW     float32
	lastPaneH     float32
	ctxOpens      map[string]*bool
	drawSlotHook  func(slot app.CompareSlot, p *myui.Painter, dst myui.Rect, asset *decoder.Asset)
	// 对比槽位加载计时：用于延迟显示轻量加载状态胶囊，避免本地快速解码闪烁。
	loadingPathA  string
	loadingSinceA time.Time
	loadingPathB  string
	loadingSinceB time.Time
}

func (cs *CompareUIState) itemCtxOpenPtr(key string) *bool {
	if cs.ctxOpens == nil {
		cs.ctxOpens = make(map[string]*bool)
	}
	if p, ok := cs.ctxOpens[key]; ok && p != nil {
		return p
	}
	if len(cs.ctxOpens) > 128 {
		for k, v := range cs.ctxOpens {
			if v == nil || !*v {
				delete(cs.ctxOpens, k)
			}
		}
	}
	b := false
	cs.ctxOpens[key] = &b
	return &b
}

func (cs *CompareUIState) anyCtxOpen() bool {
	for _, v := range cs.ctxOpens {
		if v != nil && *v {
			return true
		}
	}
	return false
}

func (cs *CompareUIState) resetLoadingTimers() {
	cs.loadingPathA = ""
	cs.loadingSinceA = time.Time{}
	cs.loadingPathB = ""
	cs.loadingSinceB = time.Time{}
}

// trackCompareLoading 跟踪单个对比槽位的加载状态与起始时间。
// 当槽位不再加载或路径变化时重置计时；加载持续时间达到延迟阈值后返回 true。
func (a *AppUI) trackCompareLoading(c *myui.Context, slot app.CompareSlot, path string, loading bool) bool {
	loadingPath := &a.compareUI.loadingPathA
	loadingSince := &a.compareUI.loadingSinceA
	if slot == app.CompareSlotB {
		loadingPath = &a.compareUI.loadingPathB
		loadingSince = &a.compareUI.loadingSinceB
	}
	if !loading || path == "" {
		*loadingPath = ""
		*loadingSince = time.Time{}
		return false
	}
	now := c.Now()
	if *loadingPath != path || loadingSince.IsZero() {
		*loadingPath = path
		*loadingSince = now
	}
	elapsed := now.Sub(*loadingSince)
	if elapsed < previewLoadingPillDelay {
		c.After(max(previewLoadingPillDelay-elapsed, time.Millisecond))
		return false
	}
	return true
}

func comparePaneSize(layout app.CompareLayout, stageW, stageH float32) (paneW, paneH float32) {
	if layout == app.CompareSideBySide {
		return max(float32(math.Floor(float64(stageW-1)*0.5)), 1), max(stageH, 1)
	}
	return max(stageW, 1), max(stageH, 1)
}

func comparePaneInsets(layout app.CompareLayout, base app.SafeInsets, pureCanvas bool) app.SafeInsets {
	if pureCanvas {
		return app.PureCanvasInsets()
	}
	if layout == app.CompareSideBySide {
		return app.SafeInsets{Top: base.Top, Bottom: base.Bottom, Left: 14, Right: 14}
	}
	return base
}

func compareAssetDims(asset *decoder.Asset) (float32, float32) {
	if asset == nil {
		return 0, 0
	}
	return float32(asset.Width), float32(asset.Height)
}

func compareSlotTag(slot app.CompareSlot) string {
	if slot == app.CompareSlotB {
		return "B"
	}
	return "A"
}

func (a *AppUI) syncComparePartner(srcSlot app.CompareSlot, paneW, paneH float32, insets app.SafeInsets) {
	st := a.State
	if !st.Compare.Active || !st.Compare.SyncLock {
		return
	}
	dstSlot := app.CompareSlotB
	if srcSlot == app.CompareSlotB {
		dstSlot = app.CompareSlotA
	}
	_, srcAsset, _ := st.CompareAsset(srcSlot)
	_, dstAsset, _ := st.CompareAsset(dstSlot)
	sw, sh := compareAssetDims(srcAsset)
	dw, dh := compareAssetDims(dstAsset)
	if sw <= 0 || sh <= 0 || dw <= 0 || dh <= 0 {
		return
	}
	app.SyncCompareViewport(
		&st.CompareSlotRef(srcSlot).Viewport, paneW, paneH, sw, sh,
		&st.CompareSlotRef(dstSlot).Viewport, paneW, paneH, dw, dh,
		insets,
	)
}

func (a *AppUI) toggleCompareLayout(stageW, stageH float32, baseInsets app.SafeInsets) {
	st := a.State
	if !st.Compare.Active {
		return
	}
	oldLayout := st.Compare.Layout
	newLayout := app.CompareSplit
	if oldLayout == app.CompareSplit {
		newLayout = app.CompareSideBySide
	}
	oldW, oldH := comparePaneSize(oldLayout, stageW, stageH)
	newW, newH := comparePaneSize(newLayout, stageW, stageH)
	oldIns := comparePaneInsets(oldLayout, baseInsets, st.PureCanvas)
	newIns := comparePaneInsets(newLayout, baseInsets, st.PureCanvas)

	_, assetA, _ := st.CompareAsset(app.CompareSlotA)
	_, assetB, _ := st.CompareAsset(app.CompareSlotB)
	aw, ah := compareAssetDims(assetA)
	bw, bh := compareAssetDims(assetB)
	app.TransferCompareLayout(&st.Compare.SlotA.Viewport, oldW, oldH, newW, newH, aw, ah, oldIns, newIns)
	app.TransferCompareLayout(&st.Compare.SlotB.Viewport, oldW, oldH, newW, newH, bw, bh, oldIns, newIns)
	st.Compare.Layout = newLayout
	if st.Compare.SplitPos < 0.05 || st.Compare.SplitPos > 0.95 {
		st.Compare.SplitPos = 0.5
	}
	a.compareUI.panning = false
	a.compareUI.draggingSplit = false
}

func (a *AppUI) openCompareFilePicker(slot app.CompareSlot) {
	st := a.State
	if st.Host == nil {
		return
	}
	st.Host.OpenFileDialog(func(paths []string) {
		valid := make([]string, 0, len(paths))
		for _, p := range paths {
			if app.IsSupportedExt(p) {
				valid = append(valid, p)
			}
		}
		if len(valid) == 0 {
			return
		}
		if len(valid) >= 2 {
			st.SetCompareBothPaths(valid[0], valid[1])
			return
		}
		st.SetCompareSlotPath(slot, valid[0])
		st.SetCompareFocus(slot)
	})
}

func (a *AppUI) handleCompareDrop(targetSlot app.CompareSlot, files []string) {
	st := a.State
	valid := make([]string, 0, len(files))
	for _, f := range files {
		if app.IsSupportedExt(f) {
			valid = append(valid, f)
		}
	}
	if len(valid) == 0 {
		return
	}
	if len(valid) >= 2 {
		st.SetCompareBothPaths(valid[0], valid[1])
		return
	}
	st.SetCompareSlotPath(targetSlot, valid[0])
	st.SetCompareFocus(targetSlot)
}

func (a *AppUI) pasteIntoCompare(c *myui.Context) {
	st := a.State
	paths, ok := st.MaterializeClipboardTargets()
	if !ok || len(paths) == 0 {
		c.Toast(a.tr().ToastClipboardEmpty)
		return
	}
	target := st.Compare.Focus
	if st.Compare.SlotB.Path == "" {
		target = app.CompareSlotB
	}
	a.handleCompareDrop(target, paths)
	c.Toast(a.tr().ToastPastedImg)
}

func (a *AppUI) drawCompareSlotImage(
	p *myui.Painter,
	dst myui.Rect,
	clipRect myui.Rect,
	slot app.CompareSlot,
	asset *decoder.Asset,
	grader *editor.GPUGrader,
	vp app.Viewport,
	roaming bool,
	snapDst bool,
) {
	st := a.State
	if asset == nil || dst.W <= 0 || dst.H <= 0 {
		return
	}
	dpiScale := safePixelScale(p.Scale())
	if st.SyncDeviceScale(dpiScale) {
		p.After(0)
	}
	imgW, imgH := float32(asset.Width), float32(asset.Height)
	if snapDst && shouldSnapStageDst(a.compareUI.panning, a.zoom.scrubbing, a.zoom.dialDragging, dst, dpiScale, vp, imgW, imgH) {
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

	if a.compareUI.drawSlotHook != nil {
		a.compareUI.drawSlotHook(slot, p, dst, asset)
	}

	showAlphaGrid := st.Settings.ShowAlphaGrid && (asset.HasAlpha || asset.Format == decoder.FormatSVG)
	frameRim := ColorPhotoRim
	if a.effectiveIncreaseContrast() {
		frameRim = ColorHighContrastBorder
	}

	p.Clip(clipRect, 0, func() {
		if !roaming && !st.PureCanvas && st.Compare.Layout == app.CompareSideBySide {
			p.Shadow(dst, 1, 0, 6, 22, 0, ColorPhotoShadow)
		}
		if showAlphaGrid {
			a.drawInBoundsAlphaGrid(p, dst)
		}

		// Animated images (GIF / APNG / animated WebP, AVIF, HEIF, JXL) render via myui.Video child overlay.
		if asset.AnimDecoder != nil {
			if grader != nil {
				grader.ClearAssetRefs()
			}
			if !roaming && !st.PureCanvas {
				p.Stroke(dst, frameRim, 0, 1)
			}
			return
		}

		// SVG vector tiles when deeply zoomed (>4080px).
		if asset.SVG != nil && vp.Rotation90 == 0 && !vp.FlipH && !vp.FlipV && (dst.W*dpiScale > 4080 || dst.H*dpiScale > 4080) {
			used := false
			p.Clip(dst, 0, func() {
				used = asset.DrawVectorRegion(p, dst, clipRect, func() {
					if st.Host != nil {
						st.Host.Update(func() {})
					}
				})
			})
			if used {
				if grader != nil {
					grader.ClearAssetRefs()
				}
				if !roaming && !st.PureCanvas {
					p.Stroke(dst, frameRim, 0, 1)
				}
				return
			}
		}

		// Oversized raster streaming tiles when zoomed past overview cap.
		if asset.HasRasterTiles() && !vp.Pixelated && asset.Bitmap != nil && !a.isContinuousGestureActive() {
			bw, bh := asset.Bitmap.Size()
			rotSwap := vp.Rotation90 == 90 || vp.Rotation90 == 270
			if rotSwap {
				bw, bh = bh, bw
			}
			if dst.W*dpiScale > float32(bw)*1.02 || dst.H*dpiScale > float32(bh)*1.02 {
				used := false
				p.Clip(dst, 0, func() {
					used = asset.DrawRasterRegionTransformed(p, dst, clipRect, vp.Rotation90, vp.FlipH, vp.FlipV)
				})
				if used {
					if grader != nil {
						grader.ClearAssetRefs()
					}
					if !roaming && !st.PureCanvas {
						p.Stroke(dst, frameRim, 0, 1)
					}
					return
				}
			}
		}

		// Crisp vector SVG rendering when within vector atlas limit.
		if asset.SVG != nil && dst.W*dpiScale <= 4080 && dst.H*dpiScale <= 4080 {
			if grader != nil {
				grader.ClearAssetRefs()
			}
			p.Clip(dst, 0, func() {
				p.Image(asset.SVG, dst, myui.FillBox)
			})
			if !roaming && !st.PureCanvas {
				p.Stroke(dst, frameRim, 0, 1)
			}
			return
		}

		if grader == nil {
			if asset.Bitmap != nil {
				p.Image(asset.Bitmap, dst, myui.FillBox)
			}
			return
		}

		rec := editor.Recipe{FlipH: vp.FlipH, FlipV: vp.FlipV}
		crop := rec.EffectiveCropBase()
		dpi := float64(dpiScale)
		logicalMipShrink := computeLogicalMipShrink(asset.Width, asset.Height, dst, dpi, crop, vp.Rotation90)
		displayMipShrink := computeDisplayMipShrink(asset, dst, dpi, crop, vp.Rotation90)
		if asset.IsFitProxy() && displayMipShrink < 1.05 && st.Cache != nil {
			st.Cache.EnsureFullRes(asset.Path)
		}

		grader.FloatMode = 0
		grader.HDRInput = false
		grader.CICPPrimaries = 0
		grader.CICPTransfer = 0
		grader.GainMap = nil
		grader.SDRFallbackBmp = asset.Bitmap
		grader.SoftwarePreviewSrc = asset.Preview

		fpCanvas, hdrDisplay := false, false
		if asset.IsHDR() && p.Accelerated() {
			if fc, ok := any(p).(interface{ FloatCanvas() (bool, bool) }); ok {
				prevActiveICC := radiance.HasActiveDisplayICC()
				fpCanvas, hdrDisplay = fc.FloatCanvas()
				if fpCanvas {
					a.floatCanvasActive = true
					a.sdrSince = time.Time{}
					a.wantDisableFloatCanvas = false
					radiance.SetFloatSwapChainActive(true)
					if prevActiveICC && !radiance.HasActiveDisplayICC() && st.Host != nil {
						st.Host.Update(func() {
							st.ReloadSDRCache()
						})
					}
				}
			}
		}

		var sel graderInputSelection
		canAsync := st.Host != nil && (a.shellExtras() != nil || a.asyncOffloadForce)
		if canAsync && asset.SVG != nil && displayMipShrink > 0 {
			sel.bmp = a.asyncSVGRasterBitmap(asset, displayMipShrink)
		} else {
			sel = selectGraderInput(asset, rec, p.Accelerated(), fpCanvas, hdrDisplay, false, logicalMipShrink, displayMipShrink)
		}
		grader.FloatMode = sel.floatMode
		grader.HDRInput = sel.hdrInput
		grader.CICPPrimaries = sel.cicpPrimaries
		grader.CICPTransfer = sel.cicpTransfer
		grader.GainMap = sel.gainMap
		fastResample := a.interactiveFastResample && !vp.Pixelated && !(a.compareUI.panning && snapDst)
		grader.SetFastResample(fastResample)
		grader.DrawBitmap(p, dst, sel.bmp, asset.Width, asset.Height, rec, vp.Rotation90, vp.Pixelated, false, false)

		if !roaming && !st.PureCanvas {
			p.Stroke(dst, frameRim, 0, 1)
		}
	})
}

func (a *AppUI) mountCompareAnimVideo(
	c *myui.Context,
	clipKey, videoKey string,
	clipLeft, clipW, topClip, botClip float32,
	fullWidth bool,
	dispRect myui.Rect,
	vp app.Viewport,
	asset *decoder.Asset,
) {
	if asset == nil || asset.AnimDecoder == nil || dispRect.W <= 0 || dispRect.H <= 0 {
		return
	}
	if !fullWidth && clipW <= 0 {
		return
	}
	player := asset.EnsurePlayer()
	if player == nil {
		return
	}
	clipBox := myui.Box(c.Key(clipKey)).Absolute().Top(topClip).Bottom(botClip).Clip().PassThrough()
	if fullWidth {
		clipBox.Left(0).Right(0)
	} else {
		clipBox.Left(clipLeft).Width(clipW)
	}
	clipBox.Children(func() {
		unrotW, unrotH := dispRect.W, dispRect.H
		if vp.Rotation90 == 90 || vp.Rotation90 == 270 {
			unrotW, unrotH = dispRect.H, dispRect.W
		}
		cx := dispRect.X + dispRect.W*0.5 - clipLeft
		cy := dispRect.Y + dispRect.H*0.5 - topClip
		vid := myui.Video(c.Key(videoKey), player).
			Absolute().
			Left(cx-unrotW*0.5).Top(cy-unrotH*0.5).
			Size(unrotW, unrotH).
			Fit(myui.FillBox).
			PassThrough()
		if vp.Rotation90 != 0 {
			vid.Rotate(float32(vp.Rotation90))
		}
		if vp.FlipH || vp.FlipV {
			sx, sy := float32(1.0), float32(1.0)
			if vp.FlipH {
				sx = -1.0
			}
			if vp.FlipV {
				sy = -1.0
			}
			vid.Scale(sx, sy)
		}
	})
}

func (a *AppUI) buildCompareCornerBadge(
	c *myui.Context,
	key string,
	top, maxW float32,
	alignRight bool,
	slot app.CompareSlot,
	path string,
	focused, flickering bool,
	alpha float32,
) {
	if alpha < 0.02 {
		return
	}
	name := filepath.Base(archive.DisplayName(path))
	if path == "" {
		name = "—"
	}
	label := compareSlotTag(slot) + " · " + name
	if flickering {
		label = label + " · " + a.tr().CompareFlickerBadge
	}
	textCol := myui.RGBA(243, 243, 245, 1)
	bgCol := myui.RGBA(24, 24, 27, 0.84)
	borderCol := myui.RGBA(255, 255, 255, 0.14)
	if focused {
		borderCol = ColorAccentCyan.Alpha(0.40)
	}
	if !IsDarkTheme {
		textCol = myui.RGBA(24, 24, 27, 1)
		bgCol = myui.RGBA(255, 255, 255, 0.88)
		borderCol = myui.RGBA(0, 0, 0, 0.10)
		if focused {
			borderCol = ColorAccentCyan.Alpha(0.38)
		}
	}
	badge := myui.Row(c.Key(key)).
		Absolute().Top(top).Height(24).MaxWidth(max(maxW, 64)).
		Padding(0, 8).Gap(6).AlignItems(myui.Center).Justify(myui.Center).
		Radius(RadiusSubControl).Background(bgCol).Border(1, borderCol).
		IgnoreInput(true).PassThrough()
	if alignRight {
		badge.Right(12)
	} else {
		badge.Left(12)
	}
	if !IsDarkTheme {
		badge.Shadow(0, 2, 8, 0, myui.RGBA(0, 0, 0, 0.08))
	}
	if alpha < 0.999 {
		badge.Opacity(alpha)
	}
	badge.Children(func() {
		if focused {
			myui.Box(c.Key(key+"-dot")).Size(6, 6).Radius(3).Background(ColorAccentCyan).Shrink(0)
		}
		myui.Text(c, label).Margin(0, 0, 2, 0).FontSize(11).FontWeight(600).TextColor(textCol).SingleLine().TruncateMiddle().Shrink(1).MinWidth(0)
	})
}

func (a *AppUI) buildCompareStage(
	c *myui.Context,
	stage myui.Element,
	stageW, stageH float32,
	baseInsets app.SafeInsets,
	insetsAnimating bool,
) (topHovered, chromeHovered bool) {
	st := a.State
	tr := a.tr()

	stateA, assetA, _ := st.CompareAsset(app.CompareSlotA)
	stateB, assetB, _ := st.CompareAsset(app.CompareSlotB)
	if (st.Compare.SlotA.Path != "" && stateA == cache.StateEmpty) || (st.Compare.SlotB.Path != "" && stateB == cache.StateEmpty) {
		st.RestorePrefetch()
		stateA, assetA, _ = st.CompareAsset(app.CompareSlotA)
		stateB, assetB, _ = st.CompareAsset(app.CompareSlotB)
	}
	if a.thumbStore != nil {
		for _, ca := range []*decoder.Asset{assetA, assetB} {
			if canSeedFilmstripThumb(ca) && (a.thumbStore.PeekBitmap(ca.Path) == nil || a.thumbStore.IsCloudThumb(ca.Path)) {
				a.thumbStore.Seed(ca.Path, ca.Thumb)
			}
		}
	}

	paneW, paneH := comparePaneSize(st.Compare.Layout, stageW, stageH)
	paneIns := comparePaneInsets(st.Compare.Layout, baseInsets, st.PureCanvas)
	a.compareUI.lastPaneW = paneW
	a.compareUI.lastPaneH = paneH

	chromeAlpha := float32(1.0)
	if !st.SidebarOpen && !st.PureCanvas {
		chromeAlpha = a.inspectChromeAlpha()
	}
	var topClip, botClip float32
	if !st.PureCanvas {
		topClip = topBarHeight * chromeAlpha
		botClip = bottomBarHeight * chromeAlpha
	}
	filmstripVisible := !st.PureCanvas && st.Settings.ShowFilmstrip && st.Playlist.Len() > 1
	dividerTop := topClip
	dividerBot := botClip
	if !st.PureCanvas {
		if filmstripVisible {
			dividerBot = (bottomBarHeight + filmstripBarHeight + 2) * chromeAlpha
		}
		dividerTop += 10 * chromeAlpha
		dividerBot += 10 * chromeAlpha
	}

	stage.HandleInput(func(ev myui.InputEvent) bool {
		if ev.Kind == myui.InputPointerMove {
			return a.handleStagePointerMove(ev, stageW, stageH)
		}
		return false
	})

	stage.Children(func() {
		if st.Compare.Layout == app.CompareSplit {
			a.buildCompareSplitView(c, stageW, stageH, paneIns, topClip, botClip, dividerTop, dividerBot, chromeAlpha, insetsAnimating, stateA, assetA, stateB, assetB)
		} else {
			a.buildCompareSideBySideView(c, stageW, stageH, paneW, paneIns, topClip, botClip, dividerTop, dividerBot, chromeAlpha, insetsAnimating, stateA, assetA, stateB, assetB)
		}

		pureBottomHot := false
		if st.PureCanvas {
			pureBottomHot = a.chrome.pureBottomHot
			topHovered = a.chrome.pureTopHot
		}
		dockHovered := a.buildBottomDock(c, stageW, stageH, 0, 0, baseInsets, nil, pureBottomHot)
		chromeHovered = dockHovered
	})

	a.buildCompareContextMenu(c, stage, stageW, stageH, baseInsets)

	if assetA != nil && assetA.Bitmap != nil && assetA.SVG == nil {
		assetA.MarkDisplayed()
	}
	if assetB != nil && assetB.Bitmap != nil && assetB.SVG == nil {
		assetB.MarkDisplayed()
	}
	_ = tr
	return topHovered, chromeHovered
}

func (a *AppUI) handleComparePaneInput(ev myui.InputEvent, slot app.CompareSlot, paneW, paneH float32, asset *decoder.Asset, insets app.SafeInsets) bool {
	st := a.State
	imgW, imgH := compareAssetDims(asset)
	vp := &st.CompareSlotRef(slot).Viewport

	switch ev.Kind {
	case myui.InputPointerDown:
		a.wakeChrome()
		st.SetCompareFocus(slot)
		if ev.Button == 1 {
			return false
		}
		if imgW <= 0 || imgH <= 0 {
			return true
		}
		if ev.Button == 0 && ev.Clicks >= 2 {
			a.compareUI.panning = false
			vp.ToggleFitOrActual(ev.X, ev.Y, paneW, paneH, imgW, imgH, insets)
			a.syncComparePartner(slot, paneW, paneH, insets)
			return true
		}
		if ev.Button == 0 && (vp.IsRoaming(paneW, paneH, imgW, imgH, insets) || vp.FitWidthMode) || ev.Button == 2 {
			a.compareUI.panning = true
			a.compareUI.panSlot = slot
			a.compareUI.lastX = ev.X
			a.compareUI.lastY = ev.Y
			return true
		}
		return true
	case myui.InputPointerMove:
		if a.compareUI.panning && a.compareUI.panSlot == slot {
			if ev.Button < 0 {
				a.compareUI.panning = false
				return false
			}
			dx := ev.X - a.compareUI.lastX
			dy := ev.Y - a.compareUI.lastY
			a.compareUI.lastX = ev.X
			a.compareUI.lastY = ev.Y
			a.noteInteractiveGesture(ev.Time)
			vp.Pan(dx, dy, paneW, paneH, imgW, imgH, insets)
			a.syncComparePartner(slot, paneW, paneH, insets)
			return true
		}
		return a.handleStagePointerMove(ev, paneW, paneH)
	case myui.InputPointerUp:
		if a.compareUI.panning && a.compareUI.panSlot == slot {
			a.compareUI.panning = false
			return true
		}
	case myui.InputZoom:
		if imgW <= 0 || imgH <= 0 {
			return false
		}
		a.wakeChrome()
		st.SetCompareFocus(slot)
		a.noteInteractiveGesture(ev.Time)
		if ev.Scale > 0 {
			vp.ZoomAt(ev.X, ev.Y, paneW, paneH, imgW, imgH, ev.Scale, insets)
			a.syncComparePartner(slot, paneW, paneH, insets)
		}
		return true
	case myui.InputScroll:
		a.wakeChrome()
		ev = a.normalizeScroll(ev)
		ctrlHeld := ev.Mods&myui.Cmd != 0 || ev.Mods&myui.Ctrl != 0
		altHeld := ev.Mods&myui.Alt != 0
		if !ev.Precise && !ctrlHeld && !altHeld && st.Settings.WheelMode == app.WheelNavigate {
			st.SetCompareFocus(slot)
			if ev.DY > 0 || ev.DX > 0 {
				st.StepCompareFocused(+1)
			} else if ev.DY < 0 || ev.DX < 0 {
				st.StepCompareFocused(-1)
			}
			return true
		}
		if imgW <= 0 || imgH <= 0 {
			return false
		}
		if !ev.Precise || ctrlHeld || altHeld {
			a.noteInteractiveGesture(ev.Time)
			if ev.Mods&myui.Alt != 0 {
				cur := vp.EffectiveScale(paneW, paneH, imgW, imgH, insets)
				steps := float64(ev.DY)
				if !ev.Precise {
					if ev.DY < 0 {
						steps = -1
					} else {
						steps = 1
					}
				} else {
					steps = clampF64(steps/12.0, -4, 4)
				}
				vp.SetScaleContinuous(ev.X, ev.Y, paneW, paneH, imgW, imgH, cur*float32(math.Pow(1.015, -steps)), false, insets)
			} else if ev.Precise {
				cur := vp.EffectiveScale(paneW, paneH, imgW, imgH, insets)
				vp.SetScaleContinuous(ev.X, ev.Y, paneW, paneH, imgW, imgH, cur*float32(math.Pow(1.012, clampF64(float64(-ev.DY), -40, 40))), true, insets)
			} else {
				var factor float32 = 1.0
				if ev.DY < 0 {
					factor = 1.14
				} else if ev.DY > 0 {
					factor = 1.0 / 1.14
				}
				if factor != 1.0 {
					vp.ZoomAt(ev.X, ev.Y, paneW, paneH, imgW, imgH, factor, insets)
				}
			}
			a.syncComparePartner(slot, paneW, paneH, insets)
			return true
		}
		if !vp.FitMode {
			a.noteInteractiveGesture(ev.Time)
			vp.Pan(-ev.DX, -ev.DY, paneW, paneH, imgW, imgH, insets)
			a.syncComparePartner(slot, paneW, paneH, insets)
		}
		return true
	}
	return false
}

func (a *AppUI) buildCompareSideBySideView(
	c *myui.Context,
	stageW, stageH, paneW float32,
	insets app.SafeInsets,
	topClip, botClip, dividerTop, dividerBot, chromeAlpha float32,
	insetsAnimating bool,
	stateA cache.EntryState, assetA *decoder.Asset,
	stateB cache.EntryState, assetB *decoder.Asset,
) {
	st := a.State
	tr := a.tr()

	buildPane := func(slot app.CompareSlot, key string, width float32, entryState cache.EntryState, asset *decoder.Asset, otherAsset *decoder.Asset, otherSlot app.CompareSlot, grader *editor.GPUGrader, dragOver *bool) {
		slotRef := st.CompareSlotRef(slot)
		otherRef := st.CompareSlotRef(otherSlot)
		focused := st.Compare.Focus == slot
		imgW, imgH := compareAssetDims(asset)
		if !slotRef.Viewport.FitMode && !a.compareUI.panning && !a.zoom.scrubbing && !a.zoom.dialDragging && imgW > 0 && imgH > 0 {
			slotRef.Viewport.ClampPan(width, stageH, imgW, imgH, insets)
		}
		dispRect := slotRef.Viewport.DisplayRect(width, stageH, imgW, imgH, insets)
		roaming := asset != nil && slotRef.Viewport.IsRoaming(width, stageH, imgW, imgH, insets)

		pane := myui.Box(c.Key(key)).Height(stageH).Clip()
		if slot == app.CompareSlotA {
			pane.Width(width).Shrink(0)
		} else {
			pane.Grow(1).MinWidth(1)
		}

		if files := pane.DroppedFiles(); len(files) > 0 {
			a.handleCompareDrop(slot, files)
		}
		*dragOver = pane.FileDragOver()
		if *dragOver {
			pane.Border(2, ColorAccentCyan)
		}

		if asset != nil && (slotRef.Viewport.IsRoaming(width, stageH, imgW, imgH, insets) || slotRef.Viewport.FitWidthMode) {
			if a.compareUI.panning && a.compareUI.panSlot == slot {
				pane.Cursor(myui.CursorGrabbing)
			} else {
				pane.Cursor(myui.CursorGrab)
			}
		}

		pane.HandleInput(func(ev myui.InputEvent) bool {
			return a.handleComparePaneInput(ev, slot, width, stageH, asset, insets)
		})

		// In-place hold-`\` Flicker peek: swap the opposite image directly into the focused pane.
		drawAsset := asset
		drawSlot := slot
		drawVP := slotRef.Viewport
		drawRect := dispRect
		drawGrader := grader
		drawRoam := roaming
		flickering := a.CompareFlickerActive && focused && otherAsset != nil
		if flickering {
			ow, oh := compareAssetDims(otherAsset)
			drawAsset = otherAsset
			drawSlot = otherSlot
			drawVP = otherRef.Viewport
			drawRect = otherRef.Viewport.DisplayRect(width, stageH, ow, oh, insets)
			drawRoam = otherRef.Viewport.IsRoaming(width, stageH, ow, oh, insets)
			if otherSlot == app.CompareSlotB {
				drawGrader = a.compareGrader
			} else {
				drawGrader = a.grader
			}
		}
		badgePath := slotRef.Path
		badgeSlot := slot
		if flickering {
			badgePath = otherRef.Path
			badgeSlot = otherSlot
		}

		pane.Draw(func(p *myui.Painter, r myui.Rect) {
			clipRect := myui.Rect{X: r.X, Y: r.Y + topClip, W: r.W, H: max(r.H-topClip-botClip, 1)}
			if drawAsset != nil {
				dst := myui.Rect{X: r.X + drawRect.X, Y: r.Y + drawRect.Y, W: drawRect.W, H: drawRect.H}
				a.drawCompareSlotImage(p, dst, clipRect, drawSlot, drawAsset, drawGrader, drawVP, drawRoam, !insetsAnimating)
			} else if slotRef.Path != "" && entryState == cache.StateLoading && a.thumbStore != nil {
				if thumbBmp := a.thumbStore.PeekBitmap(slotRef.Path); thumbBmp != nil {
					if tw, th := thumbBmp.Size(); tw > 0 && th > 0 {
						tDisp := slotRef.Viewport.DisplayRect(width, stageH, float32(tw), float32(th), insets)
						p.Clip(clipRect, 0, func() {
							p.Image(thumbBmp, myui.Rect{X: r.X + tDisp.X, Y: r.Y + tDisp.Y, W: tDisp.W, H: tDisp.H}, myui.FillBox)
						})
					}
				}
			}
		})

		pane.Children(func() {
			a.mountCompareAnimVideo(c, key+"-anim-clip", key+"-anim-video", 0, width, topClip, botClip, true, drawRect, drawVP, drawAsset)

			if slotRef.Path == "" {
				myui.Column(c.Key(key + "-empty")).
					Absolute().Top(topClip).Bottom(botClip).Left(0).Right(0).
					Center().Padding(24).Gap(10).
					Children(func() {
						myui.Icon(c, IconCompare).Size(28, 28).TextColor(ColorTextMuted)
						myui.Text(c, tr.CompareEmptyTitle).FontSize(14).FontWeight(600).TextColor(ColorTextPrimary).TextAlign(myui.Center)
						myui.Text(c, tr.CompareEmptyHint).FontSize(11.5).TextColor(ColorTextMuted).TextAlign(myui.Center)
						myui.Row(c).Margin(6, 0, 0, 0).Gap(8).AlignItems(myui.Center).Children(func() {
							pickBtn := myui.Row(c.Key("cmp-pick-b")).
								Height(32).Padding(0, 14).Gap(6).AlignItems(myui.Center).
								Cursor(myui.CursorPointer).Label(tr.ComparePickBtn)
							StyleSubtleBtn(pickBtn, RadiusControl, true, pickBtn.Hovered())
							pickBtn.Children(func() {
								myui.Icon(c, IconFolder).Size(13, 13).TextColor(ColorTextPrimary)
								myui.Text(c, tr.ComparePickBtn).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()
							})
							if pickBtn.Clicked() {
								a.openCompareFilePicker(slot)
							}

							pasteBtn := myui.Row(c.Key("cmp-paste-b")).
								Height(32).Padding(0, 14).Gap(6).AlignItems(myui.Center).
								Cursor(myui.CursorPointer).Label(tr.ComparePasteBtn)
							StyleSubtleBtn(pasteBtn, RadiusControl, false, pasteBtn.Hovered())
							pasteBtn.Children(func() {
								myui.Icon(c, IconPaste).Size(13, 13).TextColor(ColorTextSecondary)
								myui.Text(c, tr.ComparePasteBtn).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()
							})
							if pasteBtn.Clicked() {
								a.pasteIntoCompare(c)
							}
						})
					})
			} else if asset == nil && entryState == cache.StateError {
				myui.Column(c.Key(key + "-err")).
					Absolute().Top(topClip).Bottom(botClip).Left(0).Right(0).
					Center().Padding(20).Gap(8).
					Children(func() {
						myui.Text(c, tr.DecodeFailed).FontSize(13).FontWeight(600).TextColor(ColorTextPrimary)
						myui.Text(c, filepath.Base(slotRef.Path)).FontSize(11.5).TextColor(ColorTextMuted)
					})
			}

			// 慢速/云端槽位延迟显示轻量加载状态胶囊（居中于当前窗格内，并避开底部胶片条）。
			isLoading := slotRef.Path != "" && asset == nil && (entryState == cache.StateLoading || entryState == cache.StateEmpty)
			if a.trackCompareLoading(c, slot, slotRef.Path, isLoading) && !flickering {
				a.buildLoadingStatusPill(c, key+"-loading-pill", slotRef.Path, dividerBot+12, myui.Center, 0)
			}

			if !st.PureCanvas && chromeAlpha >= 0.02 && (badgePath != "" || slot == app.CompareSlotA) {
				a.buildCompareCornerBadge(c, key+"-badge", topClip+10, width-24, false, badgeSlot, badgePath, focused, flickering, chromeAlpha)
			}
		})
	}

	myui.Row(c.Key("compare-sbs-row")).Fill().AlignItems(myui.Stretch).Children(func() {
		buildPane(app.CompareSlotA, "compare-pane-a", paneW, stateA, assetA, assetB, app.CompareSlotB, a.grader, &a.compareUI.dragOverA)
		myui.Box(c.Key("compare-divider")).Width(1).FillHeight().Padding(dividerTop, 0, dividerBot, 0).Shrink(0).Children(func() {
			myui.Box(c.Key("compare-divider-line")).Fill().Background(ColorHairline)
		})
		rightW := max(stageW-paneW-1, 1)
		buildPane(app.CompareSlotB, "compare-pane-b", rightW, stateB, assetB, assetA, app.CompareSlotA, a.compareGrader, &a.compareUI.dragOverB)
	})
}

func (a *AppUI) buildCompareSplitView(
	c *myui.Context,
	stageW, stageH float32,
	insets app.SafeInsets,
	topClip, botClip, dividerTop, dividerBot, chromeAlpha float32,
	insetsAnimating bool,
	stateA cache.EntryState, assetA *decoder.Asset,
	stateB cache.EntryState, assetB *decoder.Asset,
) {
	st := a.State
	tr := a.tr()

	aw, ah := compareAssetDims(assetA)
	bw, bh := compareAssetDims(assetB)
	if !st.Compare.SlotA.Viewport.FitMode && !a.compareUI.panning && !a.zoom.scrubbing && !a.zoom.dialDragging && aw > 0 && ah > 0 {
		st.Compare.SlotA.Viewport.ClampPan(stageW, stageH, aw, ah, insets)
	}
	if !st.Compare.SlotB.Viewport.FitMode && !a.compareUI.panning && !a.zoom.scrubbing && !a.zoom.dialDragging && bw > 0 && bh > 0 {
		st.Compare.SlotB.Viewport.ClampPan(stageW, stageH, bw, bh, insets)
	}
	dispA := st.Compare.SlotA.Viewport.DisplayRect(stageW, stageH, aw, ah, insets)
	dispB := st.Compare.SlotB.Viewport.DisplayRect(stageW, stageH, bw, bh, insets)

	splitRef := dispA
	if splitRef.W <= 1 {
		splitRef = myui.Rect{X: 0, Y: topClip, W: stageW, H: max(stageH-topClip-botClip, 1)}
	}
	if st.Compare.SplitPos < 0.05 || st.Compare.SplitPos > 0.95 {
		st.Compare.SplitPos = 0.5
	}
	splitX := clamp32F(splitRef.X+splitRef.W*float32(st.Compare.SplitPos), 24, max(stageW-24, 24))

	splitBox := myui.Box(c.Key("compare-split-stage")).Absolute().Fill()
	if a.compareUI.draggingSplit {
		splitBox.Cursor(myui.CursorResizeEW)
	}

	handleSplitInput := func(ev myui.InputEvent) bool {
		focusSlot := st.Compare.Focus
		focusAsset := assetA
		if focusSlot == app.CompareSlotB {
			focusAsset = assetB
		}
		switch ev.Kind {
		case myui.InputPointerDown:
			if ev.Button == 0 && math.Abs(float64(ev.X-splitX)) <= 18 && !a.CompareFlickerActive {
				a.wakeChrome()
				a.compareUI.draggingSplit = true
				ratio := float64((ev.X - splitRef.X) / max(splitRef.W, 1))
				st.Compare.SplitPos = clampF64(ratio, 0.05, 0.95)
				return true
			}
			return a.handleComparePaneInput(ev, focusSlot, stageW, stageH, focusAsset, insets)
		case myui.InputPointerMove:
			if a.compareUI.draggingSplit {
				if ev.Button < 0 {
					a.compareUI.draggingSplit = false
					return false
				}
				ratio := float64((ev.X - splitRef.X) / max(splitRef.W, 1))
				st.Compare.SplitPos = clampF64(ratio, 0.05, 0.95)
				return true
			}
			return a.handleComparePaneInput(ev, focusSlot, stageW, stageH, focusAsset, insets)
		case myui.InputPointerUp:
			if a.compareUI.draggingSplit {
				a.compareUI.draggingSplit = false
				return true
			}
			return a.handleComparePaneInput(ev, focusSlot, stageW, stageH, focusAsset, insets)
		default:
			return a.handleComparePaneInput(ev, focusSlot, stageW, stageH, focusAsset, insets)
		}
	}
	splitBox.HandleInput(handleSplitInput)

	targetSlot := app.CompareSlotB
	targetAsset := assetB
	targetRect := dispB
	targetVP := st.Compare.SlotB.Viewport
	targetGrader := a.compareGrader
	if st.Compare.Focus == app.CompareSlotB {
		targetSlot = app.CompareSlotA
		targetAsset = assetA
		targetRect = dispA
		targetVP = st.Compare.SlotA.Viewport
		targetGrader = a.grader
	}

	splitBox.Draw(func(p *myui.Painter, r myui.Rect) {
		clipFull := myui.Rect{X: r.X, Y: r.Y + topClip, W: r.W, H: max(r.H-topClip-botClip, 1)}
		drawSplitThumb := func(slot app.CompareSlot, entryState cache.EntryState, clip myui.Rect) {
			slotRef := st.CompareSlotRef(slot)
			if slotRef.Path == "" || entryState != cache.StateLoading || a.thumbStore == nil {
				return
			}
			thumbBmp := a.thumbStore.PeekBitmap(slotRef.Path)
			if thumbBmp == nil {
				return
			}
			if tw, th := thumbBmp.Size(); tw > 0 && th > 0 {
				tDisp := slotRef.Viewport.DisplayRect(stageW, stageH, float32(tw), float32(th), insets)
				p.Clip(clip, 0, func() {
					p.Image(thumbBmp, myui.Rect{X: r.X + tDisp.X, Y: r.Y + tDisp.Y, W: tDisp.W, H: tDisp.H}, myui.FillBox)
				})
			}
		}

		if a.CompareFlickerActive {
			if targetAsset != nil {
				dst := myui.Rect{X: r.X + targetRect.X, Y: r.Y + targetRect.Y, W: targetRect.W, H: targetRect.H}
				a.drawCompareSlotImage(p, dst, clipFull, targetSlot, targetAsset, targetGrader, targetVP, true, !insetsAnimating)
			} else {
				targetState := stateB
				if targetSlot == app.CompareSlotA {
					targetState = stateA
				}
				drawSplitThumb(targetSlot, targetState, clipFull)
			}
			return
		}

		leftClip := myui.Rect{X: r.X, Y: clipFull.Y, W: max(splitX, 0), H: clipFull.H}
		rightClip := myui.Rect{X: r.X + splitX, Y: clipFull.Y, W: max(r.W-splitX, 0), H: clipFull.H}
		if assetA != nil {
			dstA := myui.Rect{X: r.X + dispA.X, Y: r.Y + dispA.Y, W: dispA.W, H: dispA.H}
			a.drawCompareSlotImage(p, dstA, leftClip, app.CompareSlotA, assetA, a.grader, st.Compare.SlotA.Viewport, true, !insetsAnimating)
		} else {
			drawSplitThumb(app.CompareSlotA, stateA, leftClip)
		}
		if assetB != nil {
			dstB := myui.Rect{X: r.X + dispB.X, Y: r.Y + dispB.Y, W: dispB.W, H: dispB.H}
			a.drawCompareSlotImage(p, dstB, rightClip, app.CompareSlotB, assetB, a.compareGrader, st.Compare.SlotB.Viewport, true, !insetsAnimating)
		} else {
			drawSplitThumb(app.CompareSlotB, stateB, rightClip)
		}
	})

	splitBox.Children(func() {
		// Animated images render via myui.Video above the painter surface, clipped cleanly to each half.
		if a.CompareFlickerActive {
			a.mountCompareAnimVideo(c, "compare-split-flicker-anim-clip", "compare-split-flicker-anim-video", 0, stageW, topClip, botClip, true, targetRect, targetVP, targetAsset)
		} else {
			a.mountCompareAnimVideo(c, "compare-split-a-anim-clip", "compare-split-a-anim-video", 0, max(splitX, 0), topClip, botClip, false, dispA, st.Compare.SlotA.Viewport, assetA)
			a.mountCompareAnimVideo(c, "compare-split-b-anim-clip", "compare-split-b-anim-video", splitX, max(stageW-splitX, 0), topClip, botClip, false, dispB, st.Compare.SlotB.Viewport, assetB)
		}

		// Dual left/right file-drop zones forwarding pointer input to the split handler so both
		// per-half OS file drops and curtain dragging/panning work accurately across the stage.
		myui.Row(c.Key("compare-split-drops")).Absolute().Fill().Children(func() {
			dropA := myui.Box(c.Key("compare-split-drop-a")).Grow(1).Basis(0).FillHeight()
			dropA.HandleInput(handleSplitInput)
			if files := dropA.DroppedFiles(); len(files) > 0 {
				a.handleCompareDrop(app.CompareSlotA, files)
			}
			a.compareUI.dragOverA = dropA.FileDragOver()
			if a.compareUI.dragOverA {
				dropA.Border(2, ColorAccentCyan)
			}
			dropB := myui.Box(c.Key("compare-split-drop-b")).Grow(1).Basis(0).FillHeight()
			dropB.HandleInput(func(ev myui.InputEvent) bool {
				// Convert right-half local X to stage coordinates for curtain hit-testing & zooming.
				if ev.Kind == myui.InputPointerDown || ev.Kind == myui.InputPointerMove || ev.Kind == myui.InputPointerUp || ev.Kind == myui.InputScroll || ev.Kind == myui.InputZoom {
					ev.X += stageW * 0.5
				}
				return handleSplitInput(ev)
			})
			if files := dropB.DroppedFiles(); len(files) > 0 {
				a.handleCompareDrop(app.CompareSlotB, files)
			}
			a.compareUI.dragOverB = dropB.FileDragOver()
			if a.compareUI.dragOverB {
				dropB.Border(2, ColorAccentCyan)
			}
		})

		// 慢速/云端槽位延迟显示轻量加载状态胶囊；分屏模式下左右槽位各自贴边显示。
		showA := a.trackCompareLoading(c, app.CompareSlotA, st.Compare.SlotA.Path, st.Compare.SlotA.Path != "" && assetA == nil && (stateA == cache.StateLoading || stateA == cache.StateEmpty))
		showB := a.trackCompareLoading(c, app.CompareSlotB, st.Compare.SlotB.Path, st.Compare.SlotB.Path != "" && assetB == nil && (stateB == cache.StateLoading || stateB == cache.StateEmpty))
		if a.CompareFlickerActive {
			if (targetSlot == app.CompareSlotA && showA) || (targetSlot == app.CompareSlotB && showB) {
				a.buildLoadingStatusPill(c, "compare-split-loading-flicker", st.CompareSlotRef(targetSlot).Path, dividerBot+12, myui.Center, 0)
			}
		} else {
			if showA {
				a.buildLoadingStatusPill(c, "compare-split-loading-a", st.Compare.SlotA.Path, dividerBot+12, myui.Start, 12)
			}
			if showB {
				a.buildLoadingStatusPill(c, "compare-split-loading-b", st.Compare.SlotB.Path, dividerBot+12, myui.End, 12)
			}
		}

		// Quick Edit–consistent split curtain divider + 28px circular handle rendered ABOVE all static & animated layers.
		if !a.CompareFlickerActive {
			myui.Box(c.Key("compare-split-curtain")).Absolute().Fill().PassThrough().Draw(func(p *myui.Painter, r myui.Rect) {
				lx := r.X + splitX
				y0 := r.Y + dividerTop
				y1 := max(r.Y+r.H-dividerBot, y0+28)
				p.Line(lx, y0, lx, y1, 1.5, myui.RGBA(255, 255, 255, 0.88))
				hy := (y0 + y1) * 0.5
				p.Fill(myui.Rect{X: lx - 14, Y: hy - 14, W: 28, H: 28}, myui.RGBA(22, 22, 24, 0.92), 14)
				p.Stroke(myui.Rect{X: lx - 14, Y: hy - 14, W: 28, H: 28}, myui.RGBA(255, 255, 255, 0.22), 14, 1.0)
				hudLightFg := myui.Hex("#F3F3F3")
				leftChev := (&myui.Path{}).MoveTo(lx-2.5, hy-3.5).LineTo(lx-6.5, hy).LineTo(lx-2.5, hy+3.5).Cap(myui.RoundCap).Join(myui.RoundJoin)
				rightChev := (&myui.Path{}).MoveTo(lx+2.5, hy-3.5).LineTo(lx+6.5, hy).LineTo(lx+2.5, hy+3.5).Cap(myui.RoundCap).Join(myui.RoundJoin)
				p.StrokePath(leftChev, 1.4, hudLightFg)
				p.StrokePath(rightChev, 1.4, hudLightFg)
			})
		}

		// Corner badges rendered last so they stay cleanly above both static and animated media.
		if !st.PureCanvas && chromeAlpha >= 0.02 {
			if a.CompareFlickerActive {
				a.buildCompareCornerBadge(c, "compare-split-badge-flicker", topClip+10, stageW-24, false, targetSlot, st.CompareSlotRef(targetSlot).Path, true, true, chromeAlpha)
			} else {
				halfMax := max(stageW*0.42, 64)
				a.buildCompareCornerBadge(c, "compare-split-badge-a", topClip+10, halfMax, false, app.CompareSlotA, st.Compare.SlotA.Path, st.Compare.Focus == app.CompareSlotA, false, chromeAlpha)
				if st.Compare.SlotB.Path != "" {
					a.buildCompareCornerBadge(c, "compare-split-badge-b", topClip+10, halfMax, true, app.CompareSlotB, st.Compare.SlotB.Path, st.Compare.Focus == app.CompareSlotB, false, chromeAlpha)
				}
			}
		}
	})

	_ = stateA
	_ = stateB
	_ = tr
}

func (a *AppUI) buildCompareZoomBar(
	c *myui.Context,
	stageW, stageH float32,
	baseInsets app.SafeInsets,
	layoutW float32,
) {
	st := a.State
	slot := st.Compare.Focus
	vp := &st.CompareSlotRef(slot).Viewport
	_, asset, _ := st.CompareAsset(slot)
	imgW, imgH := compareAssetDims(asset)
	paneW, paneH := comparePaneSize(st.Compare.Layout, stageW, stageH)
	paneIns := comparePaneInsets(st.Compare.Layout, baseInsets, st.PureCanvas)

	ds := vp.DeviceRatio()
	fitScalePhys := vp.FitScale(paneW, paneH, imgW, imgH, paneIns) * ds
	fitLogT := scaleToLogSlider(fitScalePhys)
	oneLogT := scaleToLogSlider(1.0)

	showSlider := layoutW >= 680
	pct := vp.Percent(paneW, paneH, imgW, imgH, paneIns)
	if imgW <= 0 || imgH <= 0 {
		pct = 100
	}

	myui.Row(c.Key("compare-inline-zoom")).Gap(4).AlignItems(myui.Center).Shrink(0).Children(func() {
		if showSlider && imgW > 0 && imgH > 0 {
			sliderW := float32(84)
			if layoutW >= 980 {
				sliderW = 100
			}
			vernier := myui.Box(c.Key("compare-zoom-dial")).
				Width(sliderW).Height(24).Shrink(0).
				Cursor(myui.CursorPointer).
				Label("Compare Zoom Slider")
			resolvedW := vernier.LayoutBounds().W
			if resolvedW <= 1 {
				resolvedW = sliderW
			}
			applyTrack := func(localX float32, mods myui.Modifiers) {
				tw := max(resolvedW-2*zoomTrackPad, 1)
				t := clampF64(float64(localX-zoomTrackPad)/float64(tw), 0, 1)
				if mods&(myui.Shift|myui.Alt) == 0 {
					if math.Abs(t-fitLogT) <= 0.016 {
						vp.Fit()
						a.syncComparePartner(slot, paneW, paneH, paneIns)
						return
					}
					if math.Abs(t-oneLogT) <= 0.016 {
						vp.SetScaleContinuous(-1, -1, paneW, paneH, imgW, imgH, vp.ActualScale(), false, paneIns)
						a.syncComparePartner(slot, paneW, paneH, paneIns)
						return
					}
				}
				nextPhys := logSliderToScale(t)
				vp.SetScaleContinuous(-1, -1, paneW, paneH, imgW, imgH, nextPhys/ds, false, paneIns)
				a.syncComparePartner(slot, paneW, paneH, paneIns)
			}
			vernier.HandleInput(func(ev myui.InputEvent) bool {
				switch ev.Kind {
				case myui.InputPointerDown:
					if ev.Button != 0 {
						return false
					}
					if ev.Clicks >= 2 {
						a.zoom.dialDragging = false
						cx, cy := app.AnchorCenter(paneW, paneH, paneIns)
						vp.ToggleFitOrActual(cx, cy, paneW, paneH, imgW, imgH, paneIns)
						a.syncComparePartner(slot, paneW, paneH, paneIns)
						return true
					}
					a.zoom.dialDragging = true
					applyTrack(ev.X, ev.Mods)
					return true
				case myui.InputPointerMove:
					if !a.zoom.dialDragging {
						return false
					}
					if ev.Button < 0 {
						a.zoom.dialDragging = false
						return false
					}
					applyTrack(ev.X, ev.Mods)
					return true
				case myui.InputPointerUp:
					if a.zoom.dialDragging {
						a.zoom.dialDragging = false
						return true
					}
				}
				return false
			})

			curLogT := scaleToLogSlider(vp.EffectiveScale(paneW, paneH, imgW, imgH, paneIns) * ds)
			hot := vernier.Hovered() || a.zoom.dialDragging
			vernier.Draw(func(p *myui.Painter, r myui.Rect) {
				midY := r.Y + r.H*0.5
				tx := r.X + zoomTrackPad
				tw := max(r.W-2*zoomTrackPad, 1)
				const trackH = float32(3.0)
				p.Fill(myui.Rect{X: tx, Y: midY - trackH*0.5, W: tw, H: trackH}, ColorSliderTrack, trackH*0.5)
				kx := tx + float32(curLogT)*tw
				if kx-tx > 0.5 {
					p.Fill(myui.Rect{X: tx, Y: midY - trackH*0.5, W: kx - tx, H: trackH}, ColorAccentCyan, trackH*0.5)
				}
				fitX := tx + float32(fitLogT)*tw
				p.Fill(myui.Rect{X: fitX - 0.65, Y: midY - 3.6, W: 1.3, H: 7.2}, ColorSliderTick, 0.65)
				drawFluentSliderThumb(p, kx, midY, 6.2, hot, a.zoom.dialDragging)
			})
		}

		pctBtn := myui.Row(c.Key("compare-zoom-pct")).
			MinWidth(48).Height(26).Padding(0, 8).Radius(RadiusControl).
			AlignItems(myui.Center).Justify(myui.Center).Shrink(0).
			Cursor(myui.CursorPointer).
			Background(ColorControlFillBg).Border(1, ColorControlBorder).
			Tooltip(a.tr().ZoomFineHeading).
			Label(fmt.Sprintf("%d%%", pct))
		if pctBtn.Hovered() {
			pctBtn.Background(ColorControlHoverBg).Border(1, ColorControlHoverBorder)
		}
		pctBtn.Children(func() {
			myui.Text(c, fmt.Sprintf("%d%%", pct)).FontSize(11.5).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextPrimary).NoWrap()
		})
		if pctBtn.Clicked() && imgW > 0 && imgH > 0 {
			cx, cy := app.AnchorCenter(paneW, paneH, paneIns)
			vp.ToggleFitOrActual(cx, cy, paneW, paneH, imgW, imgH, paneIns)
			a.syncComparePartner(slot, paneW, paneH, paneIns)
		}
	})
}

func (a *AppUI) buildCompareBottomBar(
	c *myui.Context,
	stageW, stageH float32,
	baseInsets app.SafeInsets,
	layoutW, iconSize, alpha float32,
) bool {
	st := a.State
	tr := a.tr()
	canNav := st.Playlist.Len() > 1
	_, focusedAsset, _ := st.CompareAsset(st.Compare.Focus)

	bar := myui.Box(c.Key("compare-bottom-bar")).FillWidth().Height(bottomBarHeight)
	if alpha >= 0.01 {
		a.styleDockedChromeBar(bar, false, false)
	}
	hovered := bar.Hovered()

	bar.Children(func() {
		myui.Row(c.Key("compare-bottom-edges")).
			Fill().Padding(0, 14).Gap(10).AlignItems(myui.Center).
			Children(func() {
				// Left: focused slot pill + dimensions + format badge
				myui.Row(c).Grow(1).MinWidth(0).Gap(6).AlignItems(myui.Center).Children(func() {
					if layoutW >= 540 {
						myui.Box(c).Padding(1, 5).Radius(4).Background(ColorActiveNeutralBg).Shrink(0).Children(func() {
							myui.Text(c, compareSlotTag(st.Compare.Focus)).FontSize(9.5).FontWeight(700).Font(FontMono).TextColor(ColorAccentBright).NoWrap()
						})
					}
					if focusedAsset != nil && layoutW >= 620 {
						w, h := focusedAsset.SourceDimensions()
						if w > 0 && h > 0 {
							myui.Text(c, fmt.Sprintf("%d × %d", w, h)).
								FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextMuted).NoWrap().Shrink(0)
						}
					}
					if focusedAsset != nil && focusedAsset.Format != "" && layoutW >= 780 {
						myui.Box(c).Padding(1, 5).Radius(4).Background(ColorControlFillBg).Shrink(0).Children(func() {
							myui.Text(c, string(focusedAsset.Format)).FontSize(9.5).FontWeight(600).Font(FontMono).TextColor(ColorTextSecondary).NoWrap()
						})
					}
				})

				// Right: focused-slot zoom + filmstrip + pure canvas
				myui.Row(c).Justify(myui.End).Gap(4).AlignItems(myui.Center).Shrink(0).Children(func() {
					a.buildCompareZoomBar(c, stageW, stageH, baseInsets, layoutW)
					myui.Box(c).Width(4).Shrink(0)
					if canNav {
						if pillIconBtn(c, "toggle-filmstrip", IconFilmstrip, iconSize, st.Settings.ShowFilmstrip, a.tipSC(tr.FilmstripTip, app.ShortcutFilmstrip)).Clicked() {
							st.Settings.ShowFilmstrip = !st.Settings.ShowFilmstrip
							st.Settings.FilmstripCustomized = true
							st.PersistSettings()
						}
					}
					if pillIconBtn(c, "btn-pure-canvas", IconFullscreen, iconSize, false, a.tipSC(tr.OpenViewPureCanvas, app.ShortcutPureCanvas)).Clicked() {
						st.PureCanvas = true
					}
				})
			})

		// Mathematically centered compare micro-control strip (replaces single-image nav cluster in-place).
		myui.Row(c.Key("compare-bottom-center")).
			Absolute().Top(0).Bottom(0).Left(0).Right(0).
			Justify(myui.Center).AlignItems(myui.Center).PassThrough().
			Children(func() {
				myui.Row(c).Gap(2).AlignItems(myui.Center).Shrink(0).Children(func() {
					if pillIconBtn(c, "cmp-layout-sbs", IconSideBySide, iconSize, st.Compare.Layout == app.CompareSideBySide, tr.CompareSideBySideTip).Clicked() && st.Compare.Layout != app.CompareSideBySide {
						a.toggleCompareLayout(stageW, stageH, baseInsets)
					}
					if pillIconBtn(c, "cmp-layout-split", IconSplitCurtain, iconSize, st.Compare.Layout == app.CompareSplit, tr.CompareSplitTip).Clicked() && st.Compare.Layout != app.CompareSplit {
						a.toggleCompareLayout(stageW, stageH, baseInsets)
					}
					lockIcon := IconUnlock
					syncTip := tr.CompareSyncUnlockTip
					if st.Compare.SyncLock {
						lockIcon = IconLock
						syncTip = tr.CompareSyncLockTip
					}
					if pillIconBtn(c, "cmp-sync-lock", lockIcon, iconSize, st.Compare.SyncLock, syncTip).Clicked() {
						st.Compare.SyncLock = !st.Compare.SyncLock
						if st.Compare.SyncLock {
							pW, pH := comparePaneSize(st.Compare.Layout, stageW, stageH)
							pIns := comparePaneInsets(st.Compare.Layout, baseInsets, st.PureCanvas)
							a.syncComparePartner(st.Compare.Focus, pW, pH, pIns)
							c.Toast(tr.ToastCompareSyncOn)
						} else {
							c.Toast(tr.ToastCompareSyncOff)
						}
					}
					if pillIconBtn(c, "cmp-swap", IconSwapAspect, iconSize, false, tr.CompareSwapTip).Clicked() {
						st.SwapCompareSlots()
						c.Toast(tr.ToastCompareSwapped)
					}
					if canNav {
						pillDivider(c, 4)
						if pillIconBtn(c, "cmp-prev", IconChevronLeft, iconSize, false, a.tipSC(tr.PrevImageTip, app.ShortcutPrevImage)).Clicked() {
							st.StepCompareFocused(-1)
						}
						if pillIconBtn(c, "cmp-next", IconChevronRight, iconSize, false, a.tipSC(tr.NextImageTip, app.ShortcutNextImage)).Clicked() {
							st.StepCompareFocused(+1)
						}
					}
					pillDivider(c, 4)
					if pillIconBtn(c, "cmp-exit", IconWinClose, iconSize, false, tr.CompareExitTip).Clicked() {
						st.ExitCompare(true)
					}
				})
			})
	})

	return hovered
}

func (a *AppUI) copyCompareSlotImageToClipboard(c *myui.Context, slotPath string) {
	if slotPath == "" || a.State.Host == nil {
		return
	}
	tr := a.tr()
	if c != nil {
		c.Toast(tr.ToastCopyingImg)
	} else {
		a.pushToast(tr.ToastCopyingImg)
	}
	go func() {
		src, _, err := decoder.DecodeSourcePage(context.Background(), slotPath, 0)
		if err != nil {
			a.pushToastError(tr.ToastCopyFailed + err.Error())
			return
		}
		pngBytes, err := editor.EncodeClipboardPNG(src)
		if err != nil {
			a.pushToastError(tr.ToastCopyFailed + err.Error())
			return
		}
		if err := a.State.Host.WriteClipboardImage(pngBytes); err != nil {
			a.pushToastError(tr.ToastCopyFailed + err.Error())
			return
		}
		a.pushToast(tr.ToastCopiedImg)
	}()
}

func (a *AppUI) copyCompareSlotFileToClipboard(c *myui.Context, slotPath string) {
	if slotPath == "" {
		return
	}
	if archive.IsVirtualPath(slotPath) {
		a.copyCompareSlotImageToClipboard(c, slotPath)
		return
	}
	ex := a.shellExtras()
	if ex == nil {
		a.copyCompareSlotImageToClipboard(c, slotPath)
		return
	}
	if err := ex.CopyFilesToClipboard([]string{slotPath}); err != nil {
		a.toastError(c, a.tr().ToastCopyFailed+err.Error())
		return
	}
	if c != nil {
		c.Toast(a.tr().ToastCopyFileClip)
	}
}

func (a *AppUI) buildCompareContextMenu(
	c *myui.Context,
	target myui.Element,
	stageW, stageH float32,
	baseInsets app.SafeInsets,
) {
	st := a.State
	tr := a.tr()

	menu := myui.ContextMenuBase(c, target, &a.ctxMenuOpen)
	menu.Popup(func(panel myui.Element) {
		panel.Width(244).Padding(ctxMenuPanelPad).Gap(1)
		a.styleAcrylicPopover(panel, ctxMenuPanelRadius)

		slot := st.Compare.Focus
		slotTag := compareSlotTag(slot)
		slotPath := st.CompareSlotRef(slot).Path
		replaceLbl := tr.CompareReplaceA
		if slot == app.CompareSlotB {
			replaceLbl = tr.CompareReplaceB
		}

		// --- Group 1: Right-clicked / focused slot ---
		if ctxMenuItem(c, menu.Item(), IconFolder, replaceLbl, "", false, false).Clicked() {
			a.openCompareFilePicker(slot)
		}
		if slotPath != "" {
			copySub := ctxSubmenuRow(c, menu, IconCopy, fmt.Sprintf(tr.CompareCopySlotFmt, slotTag))
			menu.Submenu(copySub, func(subPanel myui.Element) {
				subPanel.Width(220).Padding(ctxMenuPanelPad).Gap(1)
				a.styleAcrylicPopover(subPanel, ctxMenuPanelRadius)
				if ctxMenuItem(c, menu.Item(), IconCopy, tr.MenuCopyImage, "", false, false).Clicked() {
					a.copyCompareSlotImageToClipboard(c, slotPath)
				}
				if ctxMenuItem(c, menu.Item(), IconCopy, tr.MenuCopyFile, "", false, false).Clicked() {
					a.copyCompareSlotFileToClipboard(c, slotPath)
				}
				if ctxMenuItem(c, menu.Item(), IconCopy, tr.MenuCopyPath, "", false, false).Clicked() {
					c.WriteClipboard(archive.ContainerPath(slotPath))
					c.Toast(tr.ToastCopiedPath)
				}
			})
			if ctxMenuItem(c, menu.Item(), IconFolder, fmt.Sprintf(tr.CompareShowInFolderFmt, slotTag), "", false, false).Clicked() {
				if st.Host != nil {
					st.Host.ShowInFolder(archive.ContainerPath(slotPath))
				}
			}
		}

		ctxMenuSep(c)

		// --- Group 2: Compare controls ---
		toggleIco := IconSplitCurtain
		toggleLbl := tr.CompareSwitchToSplit
		if st.Compare.Layout == app.CompareSplit {
			toggleIco = IconSideBySide
			toggleLbl = tr.CompareSwitchToSideBySide
		}
		if ctxMenuItem(c, menu.Item(), toggleIco, toggleLbl, "", false, false).Clicked() {
			a.toggleCompareLayout(stageW, stageH, baseInsets)
		}
		if ctxMenuItem(c, menu.Item(), IconSwapAspect, tr.CompareSwapShort, "", false, false).Clicked() {
			st.SwapCompareSlots()
		}
		if ctxMenuCheckItem(c, menu.CheckItem(st.Compare.SyncLock), tr.CompareSyncShort, "", st.Compare.SyncLock).Clicked() {
			st.Compare.SyncLock = !st.Compare.SyncLock
			if st.Compare.SyncLock {
				pW, pH := comparePaneSize(st.Compare.Layout, stageW, stageH)
				pIns := comparePaneInsets(st.Compare.Layout, baseInsets, st.PureCanvas)
				a.syncComparePartner(st.Compare.Focus, pW, pH, pIns)
				c.Toast(tr.ToastCompareSyncOn)
			} else {
				c.Toast(tr.ToastCompareSyncOff)
			}
		}

		viewSub := ctxSubmenuRow(c, menu, IconEye, tr.CompareViewSub)
		menu.Submenu(viewSub, func(subPanel myui.Element) {
			subPanel.Width(220).Padding(ctxMenuPanelPad).Gap(1)
			a.styleAcrylicPopover(subPanel, ctxMenuPanelRadius)

			paneW, paneH := comparePaneSize(st.Compare.Layout, stageW, stageH)
			paneIns := comparePaneInsets(st.Compare.Layout, baseInsets, st.PureCanvas)
			vp := &st.CompareSlotRef(slot).Viewport
			_, fAsset, _ := st.CompareAsset(slot)
			iw, ih := compareAssetDims(fAsset)
			if ctxMenuItem(c, menu.Item(), nil, tr.MenuFit, a.scLabel(app.ShortcutFitStage), vp.FitMode, false).Clicked() {
				vp.Fit()
				a.syncComparePartner(slot, paneW, paneH, paneIns)
			}
			if ctxMenuItem(c, menu.Item(), nil, tr.MenuActual, a.scLabel(app.ShortcutActualSize), false, false).Clicked() && iw > 0 {
				vp.SetActualSize(-1, -1, paneW, paneH, iw, ih, paneIns)
				a.syncComparePartner(slot, paneW, paneH, paneIns)
			}
			if ctxMenuCheckItem(c, menu.CheckItem(st.Settings.Pixelated), tr.MenuPixelZoom, a.scLabel(app.ShortcutPixelZoom), st.Settings.Pixelated).Clicked() {
				st.Settings.Pixelated = !st.Settings.Pixelated
				st.ApplySettings()
				st.PersistSettings()
			}
			ctxMenuSep(c)
			if ctxMenuItem(c, menu.Item(), nil, tr.MenuPureCanvas, a.scLabel(app.ShortcutPureCanvas), st.PureCanvas, false).Clicked() {
				st.TogglePureCanvas()
			}
		})

		ctxMenuSep(c)

		// --- Group 3: Exit (read-only: intentionally NO Delete / Trash / Rename entries) ---
		if ctxMenuItem(c, menu.Item(), IconWinClose, tr.CompareExitShort, "Esc", false, false).Clicked() {
			st.ExitCompare(true)
		}
	})
}

func (a *AppUI) buildCompareInspectorHeader(c *myui.Context, drawerW, cellPad, dividerInset float32) {
	st := a.State
	tr := a.tr()

	_, assetA, _ := st.CompareAsset(app.CompareSlotA)
	_, assetB, _ := st.CompareAsset(app.CompareSlotB)

	shortLabel := func(slot app.CompareSlot, path string) string {
		if path == "" {
			return compareSlotTag(slot)
		}
		base := filepath.Base(archive.DisplayName(path))
		return compareSlotTag(slot) + " · " + base
	}

	// 1. Compact A / B focus switcher capsule
	track := myui.Row(c.Key("compare-insp-switcher")).
		FillWidth().Padding(2).Gap(2).AlignItems(myui.Center).
		Radius(RadiusControl).Background(ColorMatteTrackBg).Border(1, ColorMatteBorder)
	track.Children(func() {
		for _, slot := range []app.CompareSlot{app.CompareSlotA, app.CompareSlotB} {
			slot := slot
			active := st.Compare.Focus == slot
			lbl := shortLabel(slot, st.CompareSlotRef(slot).Path)
			key := "compare-insp-tab-a"
			if slot == app.CompareSlotB {
				key = "compare-insp-tab-b"
			}
			tab := myui.Box(c.Key(key)).
				Grow(1).Basis(0).MinWidth(0).Height(26).Padding(0, 8).Center().
				Radius(RadiusSubControl).Cursor(myui.CursorPointer).
				Label(lbl)
			fg := ColorTextSecondary
			weight := 500
			if active {
				tab.Background(ColorSegmentedThumbBg).Border(1, ColorSegmentedThumbBorder)
				fg = ColorTextPrimary
				weight = 600
			} else if tab.Hovered() {
				tab.Background(ColorChromeHoverBg)
				fg = ColorTextPrimary
			}
			tab.Children(func() {
				myui.Text(c, lbl).FontSize(11).FontWeight(weight).TextColor(fg).SingleLine().TruncateMiddle().MinWidth(0)
			})
			if tab.Clicked() {
				st.SetCompareFocus(slot)
			}
		}
	})

	// 2. Compact A vs B Specs Diff card when both images are decoded
	if assetA != nil && assetB != nil {
		wa, ha := assetA.SourceDimensions()
		wb, hb := assetB.SourceDimensions()
		resSame := wa == wb && ha == hb
		resDiff := fmt.Sprintf("%d×%d  /  %d×%d", wa, ha, wb, hb)

		sizeSame := assetA.FileSize > 0 && assetB.FileSize > 0 && assetA.FileSize == assetB.FileSize
		sizeDiff := fmt.Sprintf("%s  /  %s", FormatFileSize(assetA.FileSize), FormatFileSize(assetB.FileSize))
		if assetA.FileSize > 0 && assetB.FileSize > 0 && !sizeSame {
			pctDelta := math.Round((float64(assetB.FileSize-assetA.FileSize) / float64(assetA.FileSize)) * 100)
			sign := "+"
			if pctDelta < 0 {
				sign = ""
			}
			sizeDiff = fmt.Sprintf("%s / %s (%s%.0f%%)", FormatFileSize(assetA.FileSize), FormatFileSize(assetB.FileSize), sign, pctDelta)
		}

		csA := assetA.ColorProfile
		if csA == "" {
			csA = "sRGB"
		}
		csB := assetB.ColorProfile
		if csB == "" {
			csB = "sRGB"
		}
		fmtA := strings.TrimSpace(string(assetA.Format))
		fmtB := strings.TrimSpace(string(assetB.Format))
		fmtColorSame := fmtA == fmtB && csA == csB
		fmtColorDiff := fmt.Sprintf("%s·%s / %s·%s", fmtA, csA, fmtB, csB)

		myui.Column(c.Key("insp-compare-diff-sec")).FillWidth().Gap(6).Children(func() {
			inspectorSectionHeading(c, tr.CompareDiffHeading)
			diffCard := myui.Column(c.Key("insp-compare-diff")).FillWidth().Padding(4, 0)
			a.styleInspectorGroup(diffCard)
			diffRow := func(idx int, label, val string, same bool) {
				if idx > 0 {
					inspectorInsetDivider(c, dividerInset)
				}
				myui.Row(c.Key(fmt.Sprintf("cmp-diff-row-%d", idx))).
					FillWidth().Padding(5, cellPad).Gap(8).AlignItems(myui.Center).Children(func() {
					myui.Text(c, label).FontSize(11).FontWeight(500).TextColor(ColorTextMuted).NoWrap().Shrink(0)
					valCol := ColorAccentBright
					valText := val
					if same {
						valCol = ColorTextMuted
						valText = tr.CompareDiffSame
					}
					myui.Text(c, valText).Grow(1).MinWidth(0).FontSize(10.5).Font(FontMono).FontFeatures("tnum").
						TextAlign(myui.End).TextColor(valCol).SingleLine().TruncateMiddle()
				})
			}
			diffCard.Children(func() {
				diffRow(0, tr.SpecResolution, resDiff, resSame)
				diffRow(1, tr.SpecSize, sizeDiff, sizeSame)
				diffRow(2, tr.SpecFormat, fmtColorDiff, fmtColorSame)
			})
		})
	}

	myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
	_ = drawerW
}

func (a *AppUI) buildCompareHintBarText() string {
	return a.tr().CompareFlickerHint
}
