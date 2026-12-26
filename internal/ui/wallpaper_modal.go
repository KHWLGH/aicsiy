package ui

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/i18n"
	"aicsiy/internal/platform"

	myui "github.com/egoist/mygo/ui"
)

// WallpaperModalState holds transient UI state for the interactive desktop wallpaper crop & framing modal.
type WallpaperModalState struct {
	open         bool
	applying     atomic.Bool
	targetPath   string
	monitors     []platform.DisplayMonitor
	monitorIdx   int // >=0 targets monitors[monitorIdx]; -1 targets all displays (framed to current display)
	mode         editor.WallpaperMode
	scale        float64 // Output desktop px / oriented image px
	offsetX      float64 // Image center X offset in target desktop px
	offsetY      float64 // Image center Y offset in target desktop px
	bgColor      color.RGBA
	bgHexDraft   string
	autoBgColor  color.RGBA
	autoBgHex    string
	showTaskbar  bool
	dragging     bool
	dragLastX    float32
	dragLastY    float32
	activeMotion time.Time
	sliderVal    float64
	lastScreenR  myui.Rect
}

var wallpaperBgPresets = []struct {
	Hex   string
	R     uint8
	G     uint8
	B     uint8
	NameZ string
	NameE string
}{
	{"#000000", 0x00, 0x00, 0x00, "纯黑", "Pure Black"},
	{"#18181A", 0x18, 0x18, 0x1A, "暗房炭灰", "Darkroom Charcoal"},
	{"#27272A", 0x27, 0x27, 0x2A, "石墨灰", "Graphite"},
	{"#0F172A", 0x0F, 0x17, 0x2A, "深夜蓝", "Midnight Slate"},
	{"#FFFFFF", 0xFF, 0xFF, 0xFF, "纯白", "Pure White"},
}

func (a *AppUI) wallpaperHost() app.WallpaperHost {
	if a.State == nil || a.State.Host == nil {
		return nil
	}
	wh, _ := a.State.Host.(app.WallpaperHost)
	return wh
}

// wallpaperOrientedSize returns the oriented (and cropped, if active) source pixel dimensions
// matching what the live GPU preview and CPU wallpaper renderer operate on.
func (a *AppUI) wallpaperOrientedSize(asset *decoder.Asset) (float64, float64) {
	if asset == nil || asset.Width <= 0 || asset.Height <= 0 {
		return 1, 1
	}
	ow, oh := float64(asset.Width), float64(asset.Height)
	rot := 0
	if vp := a.activeViewport(); vp != nil {
		rot = ((vp.Rotation90 % 360) + 360) % 360
	}
	if rot == 90 || rot == 270 {
		ow, oh = oh, ow
	}
	if a.State.Compare.Active {
		return math.Max(math.Round(ow), 1), math.Max(math.Round(oh), 1)
	}
	crop := a.Recipe.Crop
	crop.Clamp()
	return math.Max(math.Round(ow*crop.Width()), 1), math.Max(math.Round(oh*crop.Height()), 1)
}

func (wp *WallpaperModalState) activeMonitor() platform.DisplayMonitor {
	if len(wp.monitors) == 0 {
		return platform.DefaultDisplayMonitor()
	}
	if wp.monitorIdx >= 0 && wp.monitorIdx < len(wp.monitors) {
		return wp.monitors[wp.monitorIdx]
	}
	for _, m := range wp.monitors {
		if m.Current {
			return m
		}
	}
	return wp.monitors[0]
}

func (wp *WallpaperModalState) resetFramingForMode(mode editor.WallpaperMode, imgW, imgH float64) {
	mon := wp.activeMonitor()
	wp.mode = mode
	wp.scale = editor.WallpaperBaseScale(imgW, imgH, float64(mon.Width), float64(mon.Height), mode)
	wp.offsetX = 0
	wp.offsetY = 0
	wp.syncSliderFromScale(imgW, imgH)
}

func (wp *WallpaperModalState) syncSliderFromScale(imgW, imgH float64) {
	mon := wp.activeMonitor()
	minS, maxS := editor.WallpaperZoomBounds(imgW, imgH, float64(mon.Width), float64(mon.Height))
	s := clampF64(wp.scale, minS, maxS)
	wp.scale = s
	logSpan := math.Log(maxS / minS)
	if logSpan <= 1e-6 {
		wp.sliderVal = 0.5
		return
	}
	wp.sliderVal = clampF64(math.Log(s/minS)/logSpan, 0, 1)
}

func (wp *WallpaperModalState) scaleFromSlider(t, imgW, imgH float64) float64 {
	mon := wp.activeMonitor()
	minS, maxS := editor.WallpaperZoomBounds(imgW, imgH, float64(mon.Width), float64(mon.Height))
	t = clampF64(t, 0, 1)
	return minS * math.Exp(t*math.Log(maxS/minS))
}

func (wp *WallpaperModalState) isDefaultFraming(imgW, imgH float64) bool {
	if wp.mode == editor.WallpaperStretch {
		return true
	}
	mon := wp.activeMonitor()
	base := editor.WallpaperBaseScale(imgW, imgH, float64(mon.Width), float64(mon.Height), wp.mode)
	return math.Abs(wp.scale-base) <= base*0.005 && math.Abs(wp.offsetX) < 0.5 && math.Abs(wp.offsetY) < 0.5
}

func (wp *WallpaperModalState) setScaleAnchored(newScale, anchorDeskX, anchorDeskY, imgW, imgH float64) {
	mon := wp.activeMonitor()
	sw, sh := float64(mon.Width), float64(mon.Height)
	minS, maxS := editor.WallpaperZoomBounds(imgW, imgH, sw, sh)
	if wp.mode == editor.WallpaperStretch {
		wp.mode = editor.WallpaperFill
		wp.scale = editor.WallpaperBaseScale(imgW, imgH, sw, sh, editor.WallpaperFill)
		wp.offsetX = 0
		wp.offsetY = 0
	}
	oldScale := wp.scale
	if oldScale <= 0 {
		oldScale = editor.WallpaperBaseScale(imgW, imgH, sw, sh, wp.mode)
	}
	newScale = clampF64(newScale, minS, maxS)
	ratio := newScale / oldScale
	rx := anchorDeskX - (sw*0.5 + wp.offsetX)
	ry := anchorDeskY - (sh*0.5 + wp.offsetY)
	wp.scale = newScale
	wp.offsetX = anchorDeskX - sw*0.5 - rx*ratio
	wp.offsetY = anchorDeskY - sh*0.5 - ry*ratio
	wp.offsetX, wp.offsetY = editor.ClampWallpaperOffset(imgW, imgH, sw, sh, wp.scale, wp.offsetX, wp.offsetY)
	wp.syncSliderFromScale(imgW, imgH)
}

func (wp *WallpaperModalState) panByDesktop(dx, dy, imgW, imgH float64) {
	mon := wp.activeMonitor()
	sw, sh := float64(mon.Width), float64(mon.Height)
	if wp.mode == editor.WallpaperStretch {
		wp.mode = editor.WallpaperFill
		wp.scale = editor.WallpaperBaseScale(imgW, imgH, sw, sh, editor.WallpaperFill)
		wp.offsetX = 0
		wp.offsetY = 0
		wp.syncSliderFromScale(imgW, imgH)
	}
	wp.offsetX, wp.offsetY = editor.ClampWallpaperOffset(imgW, imgH, sw, sh, wp.scale, wp.offsetX+dx, wp.offsetY+dy)
}

func (wp *WallpaperModalState) noteMotion(now time.Time) {
	if now.IsZero() {
		now = time.Now()
	}
	wp.activeMotion = now.Add(480 * time.Millisecond)
}

func (wp *WallpaperModalState) setBgColor(c color.RGBA) {
	c.A = 255
	wp.bgColor = c
	wp.bgHexDraft = fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
}

// openWallpaperModal opens the interactive desktop wallpaper crop & framing dialog for the active image.
func (a *AppUI) openWallpaperModal(_ *myui.Context) {
	if a.saveInFlight.Load() {
		a.pushToast(a.tr().SaveInProgressToast)
		return
	}
	cur := a.activeTargetPath()
	ex := a.shellExtras()
	if cur == "" || ex == nil || !a.canSetWallpaper() {
		return
	}
	status, asset, _ := a.activeAsset()
	if status != cache.StateReady || asset == nil || !platform.EqualPath(asset.Path, cur) {
		a.pushToast(a.tr().SaveNotReady)
		return
	}
	a.commitPendingText()
	a.commitPendingCropIfActive()
	a.dismissTransientPopovers()

	var mons []platform.DisplayMonitor
	if wh := a.wallpaperHost(); wh != nil {
		mons = wh.DesktopMonitors()
	}
	if len(mons) == 0 {
		mons = []platform.DisplayMonitor{platform.DefaultDisplayMonitor()}
	}
	curIdx := 0
	for i, m := range mons {
		if m.Current {
			curIdx = i
			break
		}
	}

	var sampleSrc image.Image = asset.Thumb
	if sampleSrc == nil {
		sampleSrc = asset.Preview
	}
	autoCol := editor.SampleEdgeBackgroundColor(sampleSrc)

	wp := &a.wallpaper
	wp.open = true
	wp.applying.Store(false)
	wp.targetPath = cur
	wp.monitors = mons
	wp.monitorIdx = curIdx
	wp.autoBgColor = autoCol
	wp.autoBgHex = fmt.Sprintf("#%02X%02X%02X", autoCol.R, autoCol.G, autoCol.B)
	wp.setBgColor(color.RGBA{R: 0x00, G: 0x00, B: 0x00, A: 255})
	wp.showTaskbar = true
	wp.dragging = false
	wp.activeMotion = time.Time{}

	imgW, imgH := a.wallpaperOrientedSize(asset)
	wp.resetFramingForMode(editor.WallpaperFill, imgW, imgH)
}

func (a *AppUI) closeWallpaperModal() {
	a.wallpaper.open = false
	a.wallpaper.dragging = false
	a.wallpaper.targetPath = ""
	a.wallpaper.activeMotion = time.Time{}
}

func (a *AppUI) applyWallpaperModal(_ *myui.Context) {
	wp := &a.wallpaper
	if !wp.open || !wp.applying.CompareAndSwap(false, true) {
		return
	}
	cur := a.activeTargetPath()
	ex := a.shellExtras()
	if cur == "" || ex == nil || !a.canSetWallpaper() || !platform.EqualPath(cur, wp.targetPath) {
		wp.applying.Store(false)
		a.closeWallpaperModal()
		return
	}

	mon := wp.activeMonitor()
	monitorID := ""
	fileName := "wallpaper.png"
	if len(wp.monitors) > 1 && wp.monitorIdx >= 0 && wp.monitorIdx < len(wp.monitors) {
		monitorID = mon.ID
		fileName = fmt.Sprintf("wallpaper-%d.png", mon.Index)
	}

	recipe, rot90, anns := a.effectiveExportState()
	// Clear Save Resize so wallpaper renders strictly at monitor resolution.
	recipe.ResizeW = 0
	recipe.ResizeH = 0
	_, asset, _ := a.activeAsset()
	pageIdx := assetPageIndex(asset)
	animFrame := captureAssetAnimFrame(asset)
	spec := editor.WallpaperSpec{
		TargetW:    mon.Width,
		TargetH:    mon.Height,
		Mode:       wp.mode,
		Scale:      wp.scale,
		OffsetX:    wp.offsetX,
		OffsetY:    wp.offsetY,
		Background: wp.bgColor,
	}
	wh := a.wallpaperHost()
	host := a.State.Host
	tr := a.tr()

	go func() {
		var applyErr error
		defer func() {
			finish := func() {
				wp.applying.Store(false)
				if applyErr != nil {
					a.pushToastError(tr.ToastWallpaperFail + applyErr.Error())
					return
				}
				a.closeWallpaperModal()
				a.pushToast(tr.ToastWallpaperSet)
			}
			if host != nil {
				host.Update(finish)
			} else {
				finish()
			}
		}()

		src := animFrame
		if src == nil {
			var err error
			src, _, err = decoder.DecodeSourcePage(context.Background(), cur, pageIdx)
			if err != nil {
				applyErr = err
				return
			}
		}
		if src == nil {
			applyErr = fmt.Errorf("%s", tr.DecodeFailed)
			return
		}
		srgbImg := renderDisplaySafeSRGBImage(src, cur, recipe, rot90, anns)
		framed := editor.RenderWallpaperFrame(srgbImg, spec)
		pngData, err := editor.EncodeWithOptions(framed, ".png", editor.ExportOptions{})
		if err != nil {
			applyErr = err
			return
		}
		wallDir := platform.AppDataDir()
		_ = os.MkdirAll(wallDir, 0o755)
		wallPath := filepath.Join(wallDir, fileName)
		if err := editor.SaveOverwriteAtomic(wallPath, pngData); err != nil {
			applyErr = err
			return
		}
		if wh != nil {
			applyErr = wh.SetWallpaperForMonitor(monitorID, wallPath)
		} else {
			applyErr = ex.SetWallpaper(wallPath)
		}
	}()
}

// fitWallpaperScreenRect computes a centered desktop monitor preview rectangle inside (boxW, boxH)
// preserving the exact physical aspect ratio (monW / monH).
func fitWallpaperScreenRect(boxW, boxH float32, monW, monH int) myui.Rect {
	const margin = float32(12)
	availW := max(boxW-margin*2, 40)
	availH := max(boxH-margin*2, 40)
	aspect := float32(16.0 / 9.0)
	if monW > 0 && monH > 0 {
		aspect = float32(monW) / float32(monH)
	}
	w := availW
	h := w / aspect
	if h > availH {
		h = availH
		w = h * aspect
	}
	w = float32(math.Round(float64(w)))
	h = float32(math.Round(float64(h)))
	return myui.Rect{
		X: float32(math.Round(float64((boxW - w) * 0.5))),
		Y: float32(math.Round(float64((boxH - h) * 0.5))),
		W: max(w, 1),
		H: max(h, 1),
	}
}

func wallpaperTaskbarRect(screenR myui.Rect, mon platform.DisplayMonitor) (myui.Rect, string, bool) {
	if mon.Width <= 0 || mon.Height <= 0 {
		return myui.Rect{}, "", false
	}
	sx := screenR.W / float32(mon.Width)
	sy := screenR.H / float32(mon.Height)
	if mon.WorkBottom > 0 && mon.WorkBottom < mon.Height {
		h := clamp32F(float32(mon.Height-mon.WorkBottom)*sy, 6, screenR.H*0.22)
		return myui.Rect{X: screenR.X, Y: screenR.Y + screenR.H - h, W: screenR.W, H: h}, "bottom", true
	}
	if mon.WorkTop > 0 && mon.WorkTop < mon.Height {
		h := clamp32F(float32(mon.WorkTop)*sy, 6, screenR.H*0.22)
		return myui.Rect{X: screenR.X, Y: screenR.Y, W: screenR.W, H: h}, "top", true
	}
	if mon.WorkLeft > 0 && mon.WorkLeft < mon.Width {
		w := clamp32F(float32(mon.WorkLeft)*sx, 6, screenR.W*0.22)
		return myui.Rect{X: screenR.X, Y: screenR.Y, W: w, H: screenR.H}, "left", true
	}
	if mon.WorkRight > 0 && mon.WorkRight < mon.Width {
		w := clamp32F(float32(mon.Width-mon.WorkRight)*sx, 6, screenR.W*0.22)
		return myui.Rect{X: screenR.X + screenR.W - w, Y: screenR.Y, W: w, H: screenR.H}, "right", true
	}
	return myui.Rect{}, "", false
}

func (a *AppUI) buildWallpaperModal(c *myui.Context) {
	wp := &a.wallpaper
	if !wp.open {
		return
	}
	cur := a.activeTargetPath()
	_, asset, _ := a.activeAsset()
	if cur == "" || asset == nil || !platform.EqualPath(cur, wp.targetPath) {
		a.closeWallpaperModal()
		return
	}

	tr := a.tr()
	winW, winH := c.Size()
	mon := wp.activeMonitor()
	monW, monH := float64(mon.Width), float64(mon.Height)
	imgW, imgH := a.wallpaperOrientedSize(asset)
	applying := wp.applying.Load()
	compact := winW < 640
	panelW := min(float32(780), max(winW-36, 320))
	wellH := clamp32F(winH-290, 168, 376)

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("wallpaper-backdrop")).
			Absolute().Fill().Center().Padding(16, 18).
			Background(ColorModalScrim).
			Modal()

		backdrop.Children(func() {
			panel := myui.Column(c.Key("wallpaper-panel")).
				Width(panelW).Clip().
				Transition(myui.ElementTransition{
					Duration: 120 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6},
				}).
				Role(myui.RoleDialog).
				Label(tr.WallpaperModalTitle)
			a.styleAcrylicSheet(panel, RadiusModal)

			if !applying && (backdrop.OverlayShortcut(0, myui.KeyEscape) || (!wp.dragging && panel.PressedOutside())) {
				a.closeWallpaperModal()
				return
			}

			// Keyboard controls while modal is open (ignored while editing hex color input).
			if !applying && !c.FocusTakesText() {
				if backdrop.OverlayShortcut(0, myui.KeyEnter) {
					a.applyWallpaperModal(c)
					return
				}
				if backdrop.OverlayShortcut(0, myui.KeyEqual) || backdrop.OverlayShortcut(myui.Shift, myui.KeyEqual) {
					wp.setScaleAnchored(wp.scale*1.12, monW*0.5, monH*0.5, imgW, imgH)
					wp.noteMotion(c.Now())
				} else if backdrop.OverlayShortcut(0, myui.KeyMinus) {
					wp.setScaleAnchored(wp.scale/1.12, monW*0.5, monH*0.5, imgW, imgH)
					wp.noteMotion(c.Now())
				} else if backdrop.OverlayShortcut(0, myui.Key0) {
					wp.resetFramingForMode(wp.mode, imgW, imgH)
					wp.noteMotion(c.Now())
				}
				stepX := max(monW*0.01, 4)
				stepY := max(monH*0.01, 4)
				switch {
				case backdrop.OverlayShortcut(myui.Shift, myui.KeyLeft):
					wp.panByDesktop(-stepX*5, 0, imgW, imgH)
					wp.noteMotion(c.Now())
				case backdrop.OverlayShortcut(0, myui.KeyLeft):
					wp.panByDesktop(-stepX, 0, imgW, imgH)
					wp.noteMotion(c.Now())
				case backdrop.OverlayShortcut(myui.Shift, myui.KeyRight):
					wp.panByDesktop(stepX*5, 0, imgW, imgH)
					wp.noteMotion(c.Now())
				case backdrop.OverlayShortcut(0, myui.KeyRight):
					wp.panByDesktop(stepX, 0, imgW, imgH)
					wp.noteMotion(c.Now())
				case backdrop.OverlayShortcut(myui.Shift, myui.KeyUp):
					wp.panByDesktop(0, -stepY*5, imgW, imgH)
					wp.noteMotion(c.Now())
				case backdrop.OverlayShortcut(0, myui.KeyUp):
					wp.panByDesktop(0, -stepY, imgW, imgH)
					wp.noteMotion(c.Now())
				case backdrop.OverlayShortcut(myui.Shift, myui.KeyDown):
					wp.panByDesktop(0, stepY*5, imgW, imgH)
					wp.noteMotion(c.Now())
				case backdrop.OverlayShortcut(0, myui.KeyDown):
					wp.panByDesktop(0, stepY, imgW, imgH)
					wp.noteMotion(c.Now())
				}
			}

			panel.Children(func() {
				// 1. Clean Header Row: Icon + Title + Resolution / Multi-Monitor Selector + Close ×
				myui.Row(c.Key("wp-header")).
					FillWidth().Padding(14, 18, 10, 20).Gap(10).AlignItems(myui.Center).
					Children(func() {
						myui.Icon(c, IconMonitor).Size(15, 15).TextColor(ColorTextSecondary).Shrink(0)
						myui.Text(c, tr.WallpaperModalTitle).FontSize(14.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)

						if len(wp.monitors) <= 1 {
							myui.Box(c.Key("wp-res-badge")).
								Padding(2, 7).Radius(RadiusSubControl).
								Background(ColorControlFillBg).Border(1, ColorControlBorder).Shrink(0).
								Children(func() {
									myui.Text(c, mon.ResolutionLabel()).FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextSecondary).NoWrap()
								})
						} else {
							// Compact multi-monitor picker pills
							myui.Row(c.Key("wp-monitor-pills")).Gap(4).AlignItems(myui.Center).Wrap().Children(func() {
								for i, m := range wp.monitors {
									idx := i
									active := wp.monitorIdx == idx
									lbl := fmt.Sprintf(tr.WallpaperMonitorFmt, m.Index)
									if !compact {
										lbl += " · " + m.ResolutionLabel()
									}
									pill := myui.Box(c.Key(fmt.Sprintf("wp-mon-%d", idx))).
										Height(24).Padding(0, 8).Center().Cursor(myui.CursorPointer).
										Label(lbl)
									StyleMattePill(pill, RadiusSubControl, active, pill.Hovered())
									fg := ColorTextSecondary
									if active {
										fg = ColorTextPrimary
									}
									pill.Children(func() {
										myui.Text(c, lbl).FontSize(11.5).FontFeatures("tnum").TextColor(fg).NoWrap()
									})
									if !applying && pill.Clicked() && wp.monitorIdx != idx {
										wp.monitorIdx = idx
										wp.resetFramingForMode(wp.mode, imgW, imgH)
									}
								}
								allActive := wp.monitorIdx == -1
								allPill := myui.Box(c.Key("wp-mon-all")).
									Height(24).Padding(0, 8).Center().Cursor(myui.CursorPointer).
									Label(tr.WallpaperMonitorAll)
								StyleMattePill(allPill, RadiusSubControl, allActive, allPill.Hovered())
								fg := ColorTextSecondary
								if allActive {
									fg = ColorTextPrimary
								}
								allPill.Children(func() {
									myui.Text(c, tr.WallpaperMonitorAll).FontSize(11.5).TextColor(fg).NoWrap()
								})
								if !applying && allPill.Clicked() && wp.monitorIdx != -1 {
									wp.monitorIdx = -1
									wp.resetFramingForMode(wp.mode, imgW, imgH)
								}
							})
						}

						myui.Spacer(c)

						closeBtn := myui.Box(c.Key("wp-close-x")).
							Size(26, 26).Center().Radius(RadiusControl).Shrink(0).
							Cursor(myui.CursorPointer).Tooltip(tr.CancelBtn + " (Esc)").Label(tr.WinClose)
						closeFg := ColorTextMuted
						if closeBtn.Hovered() {
							closeBtn.Background(ColorChromeHoverBg)
							closeFg = ColorTextPrimary
						}
						closeBtn.Children(func() {
							myui.Icon(c, IconWinClose).Size(11, 11).TextColor(closeFg)
						})
						if !applying && closeBtn.Clicked() {
							a.closeWallpaperModal()
							return
						}
					})

				// 2. Interactive Desktop Monitor Preview Well
				myui.Box(c.Key("wp-preview-wrap")).FillWidth().Padding(0, 20, 10, 20).Children(func() {
					cursor := myui.CursorGrab
					if wp.dragging {
						cursor = myui.CursorGrabbing
					}
					well := myui.Box(c.Key("wp-preview-well")).
						FillWidth().Height(wellH).Clip().
						Radius(RadiusContainer).
						Background(ColorPlotBg).
						Border(1, ColorPlotBorder).
						Cursor(cursor).
						Label(tr.WallpaperModalTitle)

					wellLB := well.LayoutBounds()
					wellW := max(wellLB.W, panelW-40)
					localScreen := fitWallpaperScreenRect(wellW, wellH, mon.Width, mon.Height)
					wp.lastScreenR = localScreen
					previewRatio := float64(localScreen.W) / math.Max(monW, 1)

					well.HandleInput(func(ev myui.InputEvent) bool {
						if applying {
							return false
						}
						switch ev.Kind {
						case myui.InputPointerDown:
							if ev.Button == 0 {
								if ev.Clicks >= 2 {
									wp.dragging = false
									wp.resetFramingForMode(wp.mode, imgW, imgH)
									wp.noteMotion(ev.Time)
									return true
								}
								wp.dragging = true
								wp.dragLastX = ev.X
								wp.dragLastY = ev.Y
								wp.noteMotion(ev.Time)
								return true
							}
						case myui.InputPointerMove:
							if wp.dragging {
								if ev.Button < 0 {
									wp.dragging = false
									return false
								}
								dx := float64(ev.X-wp.dragLastX) / math.Max(previewRatio, 1e-4)
								dy := float64(ev.Y-wp.dragLastY) / math.Max(previewRatio, 1e-4)
								wp.dragLastX = ev.X
								wp.dragLastY = ev.Y
								wp.panByDesktop(dx, dy, imgW, imgH)
								wp.noteMotion(ev.Time)
								a.noteInteractiveGesture(ev.Time)
								return true
							}
						case myui.InputPointerUp:
							if wp.dragging {
								wp.dragging = false
								wp.noteMotion(ev.Time)
								return true
							}
						case myui.InputScroll:
							ev = a.normalizeScroll(ev)
							var factor float64
							if ev.Precise {
								factor = math.Exp(clampF64(-float64(ev.DY)*0.0045, -0.35, 0.35))
							} else {
								factor = math.Pow(1.12, clampF64(-float64(ev.DY), -4, 4))
							}
							if math.Abs(factor-1.0) > 1e-4 {
								anchorX := clampF64(float64(ev.X-localScreen.X)/math.Max(previewRatio, 1e-4), 0, monW)
								anchorY := clampF64(float64(ev.Y-localScreen.Y)/math.Max(previewRatio, 1e-4), 0, monH)
								wp.setScaleAnchored(wp.scale*factor, anchorX, anchorY, imgW, imgH)
								wp.noteMotion(ev.Time)
								a.noteInteractiveGesture(ev.Time)
							}
							return true
						case myui.InputZoom:
							if ev.Scale > 0 {
								anchorX := clampF64(float64(ev.X-localScreen.X)/math.Max(previewRatio, 1e-4), 0, monW)
								anchorY := clampF64(float64(ev.Y-localScreen.Y)/math.Max(previewRatio, 1e-4), 0, monH)
								wp.setScaleAnchored(wp.scale*float64(ev.Scale), anchorX, anchorY, imgW, imgH)
								wp.noteMotion(ev.Time)
								a.noteInteractiveGesture(ev.Time)
							}
							return true
						}
						return false
					})

					now := c.Now()
					showGuides := wp.dragging
					if !wp.activeMotion.IsZero() {
						if rem := wp.activeMotion.Sub(now); rem > 0 {
							showGuides = true
							c.After(rem)
						} else {
							wp.activeMotion = time.Time{}
						}
					}

					well.Draw(func(p *myui.Painter, r myui.Rect) {
						scrLocal := fitWallpaperScreenRect(r.W, r.H, mon.Width, mon.Height)
						screenR := myui.Rect{
							X: r.X + scrLocal.X,
							Y: r.Y + scrLocal.Y,
							W: scrLocal.W,
							H: scrLocal.H,
						}
						const screenRad = float32(4)
						p.Shadow(screenR, screenRad, 0, 4, 16, 0, ColorPhotoShadow)

						bgCol := myui.RGB(wp.bgColor.R, wp.bgColor.G, wp.bgColor.B)
						ratio := float64(screenR.W) / math.Max(monW, 1)
						dx, dy, dw, dh := editor.WallpaperImageRect(imgW, imgH, monW, monH, wp.mode, wp.scale, wp.offsetX, wp.offsetY)
						imgDst := myui.Rect{
							X: screenR.X + float32(dx*ratio),
							Y: screenR.Y + float32(dy*ratio),
							W: max(float32(dw*ratio), 1),
							H: max(float32(dh*ratio), 1),
						}

						p.Clip(screenR, screenRad, func() {
							p.Fill(screenR, bgCol, 0)

							// Draw live GPU image (preserving HDR/ICC, Quick Edit grade, rotation, flip, and paused anim frame)
							drawAsset := asset
							if asset.Bitmap == nil && asset.AnimDecoder != nil {
								var pos time.Duration
								if asset.Player != nil {
									pos = asset.Player.Position()
								}
								if snapBmp := asset.EnsureAnimStaticBitmap(pos); snapBmp != nil {
									drawAsset = &decoder.Asset{
										Path:     asset.Path,
										Format:   asset.Format,
										Width:    asset.Width,
										Height:   asset.Height,
										HasAlpha: asset.HasAlpha,
										Bitmap:   snapBmp,
									}
								}
							}
							if a.drawImageHook != nil && drawAsset.Bitmap != nil {
								a.drawImageHook(p, imgDst, drawAsset)
							} else if drawAsset.SVG != nil {
								p.Image(drawAsset.SVG, imgDst, myui.FillBox)
							} else if drawAsset.Bitmap != nil {
								p.Image(drawAsset.Bitmap, imgDst, myui.FillBox)
							}

							// Render committed Quick Annotations on top of the framed image preview
							if len(a.Annotations.Items) > 0 {
								visCrop := a.stageDisplayCrop()
								fullW := imgDst.W / max(float32(visCrop.Width()), 0.001)
								fullH := imgDst.H / max(float32(visCrop.Height()), 0.001)
								fullBox := myui.Rect{
									X: imgDst.X - float32(visCrop.Left)*fullW,
									Y: imgDst.Y - float32(visCrop.Top)*fullH,
									W: fullW,
									H: fullH,
								}
								for _, item := range a.Annotations.Items {
									paintAnnotationLive(p, fullBox, visCrop, item, nil, false, false, myui.Rect{})
								}
							}

							// Subtle rule-of-thirds composition grid while actively dragging or zooming
							if showGuides {
								for i := 1; i <= 2; i++ {
									f := float32(i) / 3.0
									gx := screenR.X + screenR.W*f
									gy := screenR.Y + screenR.H*f
									p.Line(gx, screenR.Y, gx, screenR.Y+screenR.H, 1.5, myui.RGBA(0, 0, 0, 0.22))
									p.Line(gx, screenR.Y, gx, screenR.Y+screenR.H, 0.85, myui.RGBA(255, 255, 255, 0.36))
									p.Line(screenR.X, gy, screenR.X+screenR.W, gy, 1.5, myui.RGBA(0, 0, 0, 0.22))
									p.Line(screenR.X, gy, screenR.X+screenR.W, gy, 0.85, myui.RGBA(255, 255, 255, 0.36))
								}
							}

							// Translucent Windows 11 taskbar safe-area overlay matching real monitor rcWork
							if wp.showTaskbar {
								if tbRect, edge, ok := wallpaperTaskbarRect(screenR, mon); ok {
									tbFill := myui.RGBA(18, 18, 22, 0.56)
									tbLine := myui.RGBA(255, 255, 255, 0.22)
									pillCol := myui.RGBA(255, 255, 255, 0.36)
									if !IsDarkTheme {
										tbFill = myui.RGBA(244, 244, 248, 0.66)
										tbLine = myui.RGBA(0, 0, 0, 0.14)
										pillCol = myui.RGBA(24, 24, 27, 0.28)
									}
									p.Fill(tbRect, tbFill, 0)
									switch edge {
									case "bottom":
										p.Line(tbRect.X, tbRect.Y, tbRect.X+tbRect.W, tbRect.Y, 1, tbLine)
									case "top":
										p.Line(tbRect.X, tbRect.Y+tbRect.H, tbRect.X+tbRect.W, tbRect.Y+tbRect.H, 1, tbLine)
									case "left":
										p.Line(tbRect.X+tbRect.W, tbRect.Y, tbRect.X+tbRect.W, tbRect.Y+tbRect.H, 1, tbLine)
									case "right":
										p.Line(tbRect.X, tbRect.Y, tbRect.X, tbRect.Y+tbRect.H, 1, tbLine)
									}
									// Miniature centered taskbar icon indicators
									if edge == "bottom" || edge == "top" {
										const count = 5
										dotS := clamp32F(tbRect.H*0.44, 3, 7)
										dotGap := dotS * 0.85
										totalW := float32(count)*dotS + float32(count-1)*dotGap
										startX := tbRect.X + (tbRect.W-totalW)*0.5
										cy := tbRect.Y + (tbRect.H-dotS)*0.5
										for i := 0; i < count; i++ {
											col := pillCol
											if i == 0 {
												col = ColorAccentCyan.Alpha(0.75)
											}
											p.Fill(myui.Rect{
												X: startX + float32(i)*(dotS+dotGap),
												Y: cy,
												W: dotS,
												H: dotS,
											}, col, dotS*0.28)
										}
									}
								}
							}
						})

						bezelCol := ColorModalBorder
						if wp.dragging {
							bezelCol = ColorAccentBorder
						} else if a.effectiveIncreaseContrast() {
							bezelCol = ColorHighContrastBorder
						}
						p.Stroke(screenR, bezelCol, screenRad, 1)
					})
				})

				// 3. Compact Studio Controls (Mode Segmented Bar + Zoom Slider + Backdrop Swatches)
				myui.Column(c.Key("wp-controls")).
					FillWidth().Padding(2, 20, 14, 20).Gap(10).
					Children(func() {
						// Row A: Mode Segmented Control + Zoom Slider + Taskbar Toggle + Reset
						myui.Row(c.Key("wp-ctrl-row-a")).
							FillWidth().Gap(12).AlignItems(myui.Center).Wrap().
							Children(func() {
								modeW := float32(252)
								if compact {
									modeW = 0
								}
								settingsSegBar(c, modeW, []settingsSegOption{
									{key: "wp-mode-fill", label: tr.WallpaperModeFill, active: wp.mode == editor.WallpaperFill, onTap: func() {
										if !applying {
											wp.resetFramingForMode(editor.WallpaperFill, imgW, imgH)
										}
									}},
									{key: "wp-mode-fit", label: tr.WallpaperModeFit, active: wp.mode == editor.WallpaperFit, onTap: func() {
										if !applying {
											wp.resetFramingForMode(editor.WallpaperFit, imgW, imgH)
										}
									}},
									{key: "wp-mode-center", label: tr.WallpaperModeCenter, active: wp.mode == editor.WallpaperCenter, onTap: func() {
										if !applying {
											wp.resetFramingForMode(editor.WallpaperCenter, imgW, imgH)
										}
									}},
									{key: "wp-mode-stretch", label: tr.WallpaperModeStretch, active: wp.mode == editor.WallpaperStretch, onTap: func() {
										if !applying {
											wp.resetFramingForMode(editor.WallpaperStretch, imgW, imgH)
										}
									}},
								})

								// Zoom slider + mono percentage readout + taskbar & reset buttons
								myui.Row(c.Key("wp-zoom-group")).
									Grow(1).MinWidth(180).Gap(8).AlignItems(myui.Center).
									Children(func() {
										wp.syncSliderFromScale(imgW, imgH)
										prevT := wp.sliderVal
										const trackPad = float32(8)
										sl := myui.SliderBase(c.Key("wp-zoom-slider"), &wp.sliderVal, 0, 1).
											Step(0.002).
											Grow(1).Height(28).Padding(0, trackPad).
											Cursor(myui.CursorPointer).
											Tooltip(tr.WallpaperZoomTip).
											Label(tr.WallpaperZoomTip)
										if !applying {
											if sl.DoubleClicked() {
												wp.resetFramingForMode(wp.mode, imgW, imgH)
												wp.noteMotion(c.Now())
											} else if math.Abs(wp.sliderVal-prevT) > 1e-6 {
												targetScale := wp.scaleFromSlider(wp.sliderVal, imgW, imgH)
												wp.setScaleAnchored(targetScale, monW*0.5, monH*0.5, imgW, imgH)
												wp.noteMotion(c.Now())
											}
										}
										slHot := sl.Hovered() || sl.Pressed()
										slPressed := sl.Pressed()
										curT := float32(clampF64(wp.sliderVal, 0, 1))
										minS, maxS := editor.WallpaperZoomBounds(imgW, imgH, monW, monH)
										fillS := editor.WallpaperBaseScale(imgW, imgH, monW, monH, editor.WallpaperFill)
										fillT := float32(0.5)
										if span := math.Log(maxS / minS); span > 1e-6 {
											fillT = float32(clampF64(math.Log(clampF64(fillS, minS, maxS)/minS)/span, 0, 1))
										}
										isStretch := wp.mode == editor.WallpaperStretch
										sl.Draw(func(p *myui.Painter, r myui.Rect) {
											midY := r.Y + r.H*0.5
											tw := max(r.W-2*trackPad, 1)
											tx := r.X + trackPad
											const trackH = float32(3.0)
											const trackR = trackH * 0.5
											p.Fill(myui.Rect{X: tx, Y: midY - trackR, W: tw, H: trackH}, ColorSliderTrack, trackR)
											kx := tx + curT*tw
											if !isStretch && kx-tx > 0.5 {
												p.Fill(myui.Rect{X: tx, Y: midY - trackR, W: kx - tx, H: trackH}, ColorAccentCyan, trackR)
											}
											dx := tx + fillT*tw
											p.Fill(myui.Rect{X: dx - 0.75, Y: midY - 3.6, W: 1.5, H: 7.2}, ColorSliderTick, 0.75)
											drawFluentSliderThumb(p, kx, midY, 6.5, slHot, slPressed)
										})

										zoomTxt := "—"
										if !isStretch {
											zoomTxt = fmt.Sprintf("%d%%", max(int(math.Round(wp.scale*100)), 1))
										}
										myui.Row(c).Width(44).Shrink(0).Justify(myui.End).AlignItems(myui.Center).Children(func() {
											myui.Text(c, zoomTxt).FontSize(11.5).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextSecondary).NoWrap()
										})

										// Taskbar safe-area preview toggle
										tbBtn := myui.Box(c.Key("wp-taskbar-toggle")).
											Size(28, 28).Center().Shrink(0).
											Cursor(myui.CursorPointer).
											Tooltip(tr.WallpaperTaskbarTip).
											Label(tr.WallpaperTaskbarTip)
										StyleSubtleBtn(tbBtn, RadiusControl, wp.showTaskbar, tbBtn.Hovered())
										tbCol := ColorTextSecondary
										if wp.showTaskbar {
											tbCol = ColorAccentBright
										}
										tbBtn.Children(func() {
											myui.Icon(c, IconTaskbar).Size(14, 14).TextColor(tbCol)
										})
										if tbBtn.Clicked() {
											wp.showTaskbar = !wp.showTaskbar
										}

										// Reset zoom & position button
										isDefault := wp.isDefaultFraming(imgW, imgH)
										rstBtn := myui.Box(c.Key("wp-reset-btn")).
											Size(28, 28).Center().Shrink(0).
											Cursor(myui.CursorPointer).
											Tooltip(tr.WallpaperResetTip).
											Label(tr.WallpaperResetTip)
										StyleSubtleBtn(rstBtn, RadiusControl, false, !isDefault && rstBtn.Hovered())
										rstCol := ColorTextSecondary
										if isDefault {
											rstCol = ColorTextDisabled
										} else if rstBtn.Hovered() {
											rstCol = ColorTextPrimary
										}
										rstBtn.Children(func() {
											myui.Icon(c, IconReset).Size(13.5, 13.5).TextColor(rstCol)
										})
										if !applying && !isDefault && rstBtn.Clicked() {
											wp.resetFramingForMode(wp.mode, imgW, imgH)
										}
									})
							})

						// Row B: Backdrop Color Swatches (Auto-Edge + Presets + Hex Input) + Subtle Hint
						myui.Row(c.Key("wp-ctrl-row-b")).
							FillWidth().Gap(8).AlignItems(myui.Center).Wrap().
							Children(func() {
								myui.Text(c, tr.WallpaperBgLabel).FontSize(12).FontWeight(500).TextColor(ColorTextSecondary).NoWrap().Shrink(0)

								myui.Row(c.Key("wp-bg-swatches")).Gap(5).AlignItems(myui.Center).Shrink(0).Children(func() {
									renderSwatch := func(key, hexCode, tip string, r, g, b uint8) {
										active := wp.bgColor.R == r && wp.bgColor.G == g && wp.bgColor.B == b
										dot := myui.Box(c.Key(key)).
											Size(20, 20).Radius(10).Center().Shrink(0).
											Cursor(myui.CursorPointer).
											Tooltip(tip + " (" + hexCode + ")").
											Label(tip)
										if active {
											dot.Border(1.75, ColorTextPrimary)
										} else if dot.Hovered() {
											dot.Border(1.25, ColorSwatchHoverRing)
										}
										dot.Children(func() {
											inner := myui.Box(c).Size(13, 13).Radius(6.5).Background(myui.RGB(r, g, b))
											if !active {
												inner.Border(1, ColorSwatchRim)
											}
										})
										if !applying && dot.Clicked() {
											wp.setBgColor(color.RGBA{R: r, G: g, B: b, A: 255})
										}
									}

									// Swatch 0: Auto-sampled image edge backdrop color
									renderSwatch("wp-bg-auto", wp.autoBgHex, tr.WallpaperBgAutoTip, wp.autoBgColor.R, wp.autoBgColor.G, wp.autoBgColor.B)

									for _, sw := range wallpaperBgPresets {
										name := sw.NameE
										if a.State.Lang == i18n.LangZH {
											name = sw.NameZ
										}
										renderSwatch("wp-bg-"+sw.Hex, sw.Hex, name, sw.R, sw.G, sw.B)
									}
								})

								hexWrap := myui.Row(c.Key("wp-bg-hex-wrap")).
									Width(80).Height(26).Padding(0, 7).AlignItems(myui.Center).Shrink(0).
									Radius(RadiusControl).Background(ColorMatteTrackBg).Border(1, ColorMatteBorder)
								hexWrap.Children(func() {
									prev := wp.bgHexDraft
									inp := myui.TextInputBase(c.Key("wp-bg-hex-input"), &wp.bgHexDraft).
										Grow(1).MinWidth(0).FontSize(11).Font(FontMono).Padding(0).
										Background(myui.Transparent).Border(0, myui.Transparent).
										FocusRingColor(myui.Transparent).TextColor(ColorTextPrimary).
										Placeholder("#000000").Label(tr.WallpaperBgLabel)
									if !applying && (wp.bgHexDraft != prev || inp.Submitted()) {
										if rr, gg, bb, norm, ok := app.NormalizeHexColor(wp.bgHexDraft); ok {
											wp.bgColor = color.RGBA{R: rr, G: gg, B: bb, A: 255}
											if inp.Submitted() {
												wp.bgHexDraft = norm
											}
										}
									}
								})

								if panelW >= 620 {
									myui.Spacer(c)
									myui.Text(c, tr.WallpaperHint).FontSize(11).TextColor(ColorTextMuted).SingleLine()
								}
							})
					})

				// 4. Crisp 1px Architectural Hairline + Unified Desktop Dialog Footer Strip
				myui.Box(c).FillWidth().Height(1).Background(ColorHairline).Shrink(0)

				myui.Row(c.Key("wp-footer")).
					FillWidth().MinHeight(52).Padding(10, 20).Gap(8).
					AlignItems(myui.Center).Background(ColorSheetFooterBg).
					Children(func() {
						outMeta := fmt.Sprintf(tr.WallpaperOutputFmt, mon.Width, mon.Height) + " · PNG"
						myui.Text(c, outMeta).FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextMuted).NoWrap().Shrink(0)

						myui.Spacer(c)

						cancelBtn := studioDialogBtn(c, "wp-cancel", tr.CancelBtn, "Esc", dialogBtnGhost)
						if applying {
							cancelBtn.Opacity(0.5)
						}
						if !applying && cancelBtn.Clicked() {
							a.closeWallpaperModal()
							return
						}

						applyLbl := tr.WallpaperApplyBtn
						if applying {
							applyLbl = tr.WallpaperApplyingBtn
						}
						applyBtn := studioDialogBtn(c, "wp-apply", applyLbl, "Enter", dialogBtnPrimary)
						if applying {
							applyBtn.Opacity(0.65)
						}
						if !applying && applyBtn.Clicked() {
							a.applyWallpaperModal(c)
							return
						}
					})
			})
		})
	})
}
