package ui

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
	"sync"

	"aicsiy/internal/app"
	"aicsiy/internal/decoder"
	"aicsiy/internal/radiance"

	myui "github.com/egoist/mygo/ui"
)

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// PixelCopyFormat selects the color string format copied on left-click in Pixel Inspector mode.
type PixelCopyFormat uint8

const (
	PixelCopyHEX PixelCopyFormat = iota
	PixelCopyRGB
	PixelCopyHSL
)

func (f PixelCopyFormat) Label() string {
	switch f {
	case PixelCopyRGB:
		return "RGB"
	case PixelCopyHSL:
		return "HSL"
	default:
		return "HEX"
	}
}

func (f PixelCopyFormat) Next() PixelCopyFormat {
	return PixelCopyFormat((uint8(f) + 1) % 3)
}

// PixelInspectorState tracks the on-demand 9x9 full-resolution loupe and drag-measure ruler.
// When inactive, it holds zero full-resolution image buffers and zero visual chrome.
type PixelInspectorState struct {
	active     bool
	copyFormat PixelCopyFormat

	hoverValid bool
	cursorX    float32 // Stage-local DIP X
	cursorY    float32 // Stage-local DIP Y
	imgX       int     // Oriented pixel X within displayed crop
	imgY       int     // Oriented pixel Y within displayed crop
	dispPxW    int
	dispPxH    int
	r8, g8, b8 uint8
	a8         uint8
	hasAlpha   bool
	isHDR      bool
	nits       float64
	patch      [81]color.NRGBA
	patchValid bool

	// Drag-to-measure ruler state (oriented image pixel coordinates)
	pointerDown bool
	downX       float32
	downY       float32
	dragging    bool
	rulerActive bool
	startImgX   int
	startImgY   int
	endImgX     int
	endImgY     int

	// Full-resolution pixel buffer decoded lazily only while Pixel Inspector is active
	mu          sync.Mutex
	srcPath     string
	srcPage     int
	srcImg      image.Image
	srcLoading  bool
	srcLoadPath string
	srcLoadPage int
}

func (a *AppUI) setPixelInspectorActive(c *myui.Context, active bool) {
	if active && (a.State == nil || !a.State.HasImage() || a.State.Mode != app.ModeInspect || a.State.Compare.Active) {
		active = false
	}
	if a.pixelInsp.active == active {
		return
	}
	a.pixelInsp.mu.Lock()
	a.pixelInsp.active = active
	a.pixelInsp.mu.Unlock()
	a.pixelInsp.hoverValid = false
	a.pixelInsp.patchValid = false
	a.pixelInsp.pointerDown = false
	a.pixelInsp.dragging = false
	a.pixelInsp.rulerActive = false
	if active {
		a.requestFullResIfNeeded(a.activeTargetPath(), a.State.Viewport, true)
	} else {
		a.clearPixelInspectorSource()
	}
	if c != nil {
		if active {
			c.Toast(a.tr().ToastPixelInspectorOn)
		} else {
			c.Toast(a.tr().ToastPixelInspectorOff)
		}
	}
}

func (a *AppUI) togglePixelInspector(c *myui.Context) {
	a.setPixelInspectorActive(c, !a.pixelInsp.active)
}

func (a *AppUI) clearPixelInspectorSource() {
	a.pixelInsp.mu.Lock()
	a.pixelInsp.srcPath = ""
	a.pixelInsp.srcPage = 0
	a.pixelInsp.srcImg = nil
	a.pixelInsp.srcLoading = false
	a.pixelInsp.srcLoadPath = ""
	a.pixelInsp.srcLoadPage = 0
	a.pixelInsp.mu.Unlock()
	a.pixelInsp.hoverValid = false
	a.pixelInsp.patchValid = false
	a.pixelInsp.pointerDown = false
	a.pixelInsp.dragging = false
	a.pixelInsp.rulerActive = false
}

// ensurePixelInspectorSource returns the full-resolution image buffer for asset.
// Linear HDR assets and animated frames are read directly; raster files decode full-resolution
// source pixels off-thread on desktop hosts (and synchronously on headless test hosts).
func (a *AppUI) ensurePixelInspectorSource(asset *decoder.Asset) image.Image {
	if asset == nil {
		return nil
	}
	if asset.Linear != nil {
		return asset.Linear
	}
	if asset.AnimDecoder != nil {
		if fr := captureAssetAnimFrame(asset); fr != nil {
			return fr
		}
	}
	pageIdx := assetPageIndex(asset)

	a.pixelInsp.mu.Lock()
	if a.pixelInsp.srcImg != nil && a.pixelInsp.srcPath == asset.Path && a.pixelInsp.srcPage == pageIdx {
		img := a.pixelInsp.srcImg
		a.pixelInsp.mu.Unlock()
		return img
	}
	if asset.Path == "" {
		a.pixelInsp.mu.Unlock()
		if asset.Preview != nil {
			return asset.Preview
		}
		return asset.Thumb
	}
	// Headless / synchronous host path (unit tests): decode full-res immediately.
	if a.shellExtras() == nil && !a.asyncOffloadForce {
		a.pixelInsp.mu.Unlock()
		src, _, err := decoder.DecodeSourcePage(context.Background(), asset.Path, pageIdx)
		if err == nil && src != nil {
			a.pixelInsp.mu.Lock()
			if a.pixelInsp.active {
				a.pixelInsp.srcPath = asset.Path
				a.pixelInsp.srcPage = pageIdx
				a.pixelInsp.srcImg = src
			}
			a.pixelInsp.mu.Unlock()
			return src
		}
		if asset.Preview != nil {
			return asset.Preview
		}
		return asset.Thumb
	}

	shouldStart := !a.pixelInsp.srcLoading || a.pixelInsp.srcLoadPath != asset.Path || a.pixelInsp.srcLoadPage != pageIdx
	if shouldStart {
		a.pixelInsp.srcLoading = true
		a.pixelInsp.srcLoadPath = asset.Path
		a.pixelInsp.srcLoadPage = pageIdx
	}
	a.pixelInsp.mu.Unlock()

	if shouldStart {
		targetPath := asset.Path
		host := a.State.Host
		go func() {
			src, _, err := decoder.DecodeSourcePage(context.Background(), targetPath, pageIdx)
			a.pixelInsp.mu.Lock()
			if a.pixelInsp.srcLoadPath == targetPath && a.pixelInsp.srcLoadPage == pageIdx {
				a.pixelInsp.srcLoading = false
				if err == nil && src != nil && a.pixelInsp.active {
					a.pixelInsp.srcPath = targetPath
					a.pixelInsp.srcPage = pageIdx
					a.pixelInsp.srcImg = src
				}
			}
			a.pixelInsp.mu.Unlock()
			if host != nil {
				host.Update(func() {})
			}
		}()
	}

	// Transient fallback only while background full-res decode finishes (~10–40ms).
	if asset.Preview != nil {
		return asset.Preview
	}
	return asset.Thumb
}

// rgbToHSL converts 8-bit sRGB channels to integer HSL (H: 0..359°, S: 0..100%, L: 0..100%).
func rgbToHSL(r8, g8, b8 uint8) (h, s, l int) {
	r := float64(r8) / 255.0
	g := float64(g8) / 255.0
	b := float64(b8) / 255.0
	maxC := max(r, max(g, b))
	minC := min(r, min(g, b))
	lf := (maxC + minC) * 0.5
	var hf, sf float64
	if maxC != minC {
		d := maxC - minC
		if lf > 0.5 {
			sf = d / (2.0 - maxC - minC)
		} else {
			sf = d / (maxC + minC)
		}
		switch maxC {
		case r:
			hf = (g - b) / d
			if g < b {
				hf += 6.0
			}
		case g:
			hf = (b-r)/d + 2.0
		default:
			hf = (r-g)/d + 4.0
		}
		hf *= 60.0
	}
	hi := int(math.Round(hf)) % 360
	if hi < 0 {
		hi += 360
	}
	si := int(math.Round(sf * 100.0))
	li := int(math.Round(lf * 100.0))
	return hi, si, li
}

// formatPixelCopyValue formats a sampled pixel color according to the active copy format.
func formatPixelCopyValue(format PixelCopyFormat, r, g, b, a uint8, hasAlpha bool) string {
	switch format {
	case PixelCopyRGB:
		if hasAlpha && a < 255 {
			return fmt.Sprintf("rgba(%d, %d, %d, %.2f)", r, g, b, float64(a)/255.0)
		}
		return fmt.Sprintf("rgb(%d, %d, %d)", r, g, b)
	case PixelCopyHSL:
		h, s, l := rgbToHSL(r, g, b)
		if hasAlpha && a < 255 {
			return fmt.Sprintf("hsla(%d, %d%%, %d%%, %.2f)", h, s, l, float64(a)/255.0)
		}
		return fmt.Sprintf("hsl(%d, %d%%, %d%%)", h, s, l)
	default:
		if hasAlpha && a < 255 {
			return fmt.Sprintf("#%02X%02X%02X%02X", r, g, b, a)
		}
		return fmt.Sprintf("#%02X%02X%02X", r, g, b)
	}
}

// pixelRulerMetrics computes width, height, Euclidean distance (px), and angle (°) between two pixel points.
func pixelRulerMetrics(x0, y0, x1, y1 int) (w, h int, dist, angleDeg float64) {
	dx := x1 - x0
	dy := y1 - y0
	if dx < 0 {
		w = -dx
	} else {
		w = dx
	}
	if dy < 0 {
		h = -dy
	} else {
		h = dy
	}
	dist = math.Hypot(float64(dx), float64(dy))
	angleDeg = math.Atan2(float64(-dy), float64(dx)) * 180.0 / math.Pi
	return w, h, dist, angleDeg
}

// readImagePixelFast extracts straight 8-bit NRGBA (and HDR approximate nits for radiance.Image) at (x, y).
func readImagePixelFast(src image.Image, x, y int) (px color.NRGBA, isHDR bool, nits float64) {
	b := src.Bounds()
	if x < b.Min.X {
		x = b.Min.X
	} else if x >= b.Max.X {
		x = b.Max.X - 1
	}
	if y < b.Min.Y {
		y = b.Min.Y
	} else if y >= b.Max.Y {
		y = b.Max.Y - 1
	}

	switch m := src.(type) {
	case *radiance.Image:
		idx := (y-b.Min.Y)*m.W + (x - b.Min.X)
		lr, lg, lb, la := m.Straight(idx)
		luma := 0.2126*lr + 0.7152*lg + 0.0722*lb
		if luma < 0 {
			luma = 0
		}
		nits = luma * float64(radiance.DisplaySDRWhiteNits())
		sr, sg, sb := radiance.SDR(lr, lg, lb)
		return color.NRGBA{
			R: radiance.LinearToSRGBByte(float32(sr)),
			G: radiance.LinearToSRGBByte(float32(sg)),
			B: radiance.LinearToSRGBByte(float32(sb)),
			A: uint8(clampF64(math.Round(la*255.0), 0, 255)),
		}, true, nits
	case *image.NRGBA:
		off := m.PixOffset(x, y)
		return color.NRGBA{
			R: m.Pix[off+0],
			G: m.Pix[off+1],
			B: m.Pix[off+2],
			A: m.Pix[off+3],
		}, false, 0
	case *image.RGBA:
		off := m.PixOffset(x, y)
		r, g, bl, a := m.Pix[off+0], m.Pix[off+1], m.Pix[off+2], m.Pix[off+3]
		if a == 0 {
			return color.NRGBA{}, false, 0
		}
		if a < 255 {
			r = uint8(min(int(r)*255/int(a), 255))
			g = uint8(min(int(g)*255/int(a), 255))
			bl = uint8(min(int(bl)*255/int(a), 255))
		}
		return color.NRGBA{R: r, G: g, B: bl, A: a}, false, 0
	case *image.Gray:
		v := m.GrayAt(x, y).Y
		return color.NRGBA{R: v, G: v, B: v, A: 255}, false, 0
	default:
		c := color.NRGBAModel.Convert(src.At(x, y)).(color.NRGBA)
		return c, false, 0
	}
}

// mapDisplayUVToSourcePixel converts a normalized display-space UV (0..1) inside dst
// through active crop, flip, and 90° rotation into source pixel coordinates on src.
func (a *AppUI) mapDisplayUVToSourcePixel(uvX, uvY float64, srcBounds image.Rectangle) (sx, sy int) {
	crop := a.stageDisplayCrop()
	su := crop.Left + clampF64(uvX, 0, 1)*crop.Width()
	sv := crop.Top + clampF64(uvY, 0, 1)*crop.Height()

	if a.State.Viewport.FlipH {
		su = 1.0 - su
	}
	if a.State.Viewport.FlipV {
		sv = 1.0 - sv
	}

	rot := ((a.State.Viewport.Rotation90 % 360) + 360) % 360
	var srcU, srcV float64
	switch rot {
	case 90:
		srcU, srcV = sv, 1.0-su
	case 180:
		srcU, srcV = 1.0-su, 1.0-sv
	case 270:
		srcU, srcV = 1.0-sv, su
	default:
		srcU, srcV = su, sv
	}

	w := max(srcBounds.Dx(), 1)
	h := max(srcBounds.Dy(), 1)
	sx = srcBounds.Min.X + clampInt(int(math.Floor(srcU*float64(w))), 0, w-1)
	sy = srcBounds.Min.Y + clampInt(int(math.Floor(srcV*float64(h))), 0, h-1)
	return sx, sy
}

func (a *AppUI) displayOrientedPixelDims(asset *decoder.Asset, src image.Image) (int, int) {
	var rawW, rawH int
	if src != nil {
		b := src.Bounds()
		rawW, rawH = b.Dx(), b.Dy()
	} else if asset != nil {
		rawW, rawH = asset.SourceDimensions()
	}
	if rawW <= 0 || rawH <= 0 {
		return 1, 1
	}
	rot := ((a.State.Viewport.Rotation90 % 360) + 360) % 360
	ow, oh := rawW, rawH
	if rot == 90 || rot == 270 {
		ow, oh = oh, ow
	}
	crop := a.stageDisplayCrop()
	cw := max(int(math.Round(float64(ow)*crop.Width())), 1)
	ch := max(int(math.Round(float64(oh)*crop.Height())), 1)
	return cw, ch
}

// sampleFullResPixel updates pixelInsp hover data & 9x9 loupe patch at stage-local (stageX, stageY).
func (a *AppUI) sampleFullResPixel(asset *decoder.Asset, dispRect myui.Rect, stageX, stageY float32) bool {
	if asset == nil || dispRect.W <= 1 || dispRect.H <= 1 {
		a.pixelInsp.hoverValid = false
		a.pixelInsp.patchValid = false
		return false
	}
	if stageX < dispRect.X || stageX > dispRect.X+dispRect.W || stageY < dispRect.Y || stageY > dispRect.Y+dispRect.H {
		a.pixelInsp.hoverValid = false
		a.pixelInsp.patchValid = false
		return false
	}
	src := a.ensurePixelInspectorSource(asset)
	if src == nil {
		a.pixelInsp.hoverValid = false
		a.pixelInsp.patchValid = false
		return false
	}
	b := src.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		a.pixelInsp.hoverValid = false
		a.pixelInsp.patchValid = false
		return false
	}

	dispW, dispH := a.displayOrientedPixelDims(asset, src)
	uvX := clampF64(float64((stageX-dispRect.X)/dispRect.W), 0, 1)
	uvY := clampF64(float64((stageY-dispRect.Y)/dispRect.H), 0, 1)

	pxX := clampInt(int(math.Floor(uvX*float64(dispW))), 0, dispW-1)
	pxY := clampInt(int(math.Floor(uvY*float64(dispH))), 0, dispH-1)

	centerU := (float64(pxX) + 0.5) / float64(dispW)
	centerV := (float64(pxY) + 0.5) / float64(dispH)
	sx, sy := a.mapDisplayUVToSourcePixel(centerU, centerV, b)
	centerPx, isHDR, nits := readImagePixelFast(src, sx, sy)

	// Fill 9x9 display-oriented neighborhood for the circular loupe.
	for dy := -4; dy <= 4; dy++ {
		ny := pxY + dy
		for dx := -4; dx <= 4; dx++ {
			nx := pxX + dx
			idx := (dy+4)*9 + (dx + 4)
			if nx < 0 || nx >= dispW || ny < 0 || ny >= dispH {
				a.pixelInsp.patch[idx] = color.NRGBA{R: 28, G: 28, B: 32, A: 255}
				continue
			}
			nu := (float64(nx) + 0.5) / float64(dispW)
			nv := (float64(ny) + 0.5) / float64(dispH)
			nsx, nsy := a.mapDisplayUVToSourcePixel(nu, nv, b)
			c, _, _ := readImagePixelFast(src, nsx, nsy)
			a.pixelInsp.patch[idx] = c
		}
	}

	pi := &a.pixelInsp
	pi.hoverValid = true
	pi.patchValid = true
	pi.cursorX = stageX
	pi.cursorY = stageY
	pi.imgX = pxX
	pi.imgY = pxY
	pi.dispPxW = dispW
	pi.dispPxH = dispH
	pi.r8 = centerPx.R
	pi.g8 = centerPx.G
	pi.b8 = centerPx.B
	pi.a8 = centerPx.A
	pi.hasAlpha = asset.HasAlpha || centerPx.A < 255
	pi.isHDR = isHDR
	pi.nits = nits
	return true
}

func (a *AppUI) buildPixelInspectorOverlay(
	c *myui.Context,
	stageW, stageH float32,
	dispRect myui.Rect,
	topClip, botClip float32,
	asset *decoder.Asset,
) {
	st := a.State
	if !a.pixelInsp.active || st.Mode != app.ModeInspect || st.Compare.Active || st.PureCanvas || asset == nil {
		return
	}
	tr := a.tr()

	ov := myui.Box(c.Key("pixel-inspector-overlay")).
		Absolute().Top(topClip).Bottom(botClip).Left(0).Right(0).
		Clip().
		Cursor(myui.CursorCrosshair)

	ov.HandleInput(func(ev myui.InputEvent) bool {
		// Convert overlay-local coordinates back to stage-local coordinates.
		stageX := ev.X
		stageY := ev.Y + topClip

		switch ev.Kind {
		case myui.InputPointerMove:
			a.handleStagePointerMove(myui.InputEvent{Kind: ev.Kind, X: stageX, Y: stageY, Time: ev.Time}, stageW, stageH)
			inside := a.sampleFullResPixel(asset, dispRect, stageX, stageY)
			if a.pixelInsp.pointerDown {
				if ev.Button < 0 {
					a.pixelInsp.pointerDown = false
					a.pixelInsp.dragging = false
					return false
				}
				if !a.pixelInsp.dragging && math.Hypot(float64(stageX-a.pixelInsp.downX), float64(stageY-a.pixelInsp.downY)) >= 3.0 {
					a.pixelInsp.dragging = true
					a.pixelInsp.rulerActive = true
				}
				if a.pixelInsp.dragging && a.pixelInsp.dispPxW > 0 && a.pixelInsp.dispPxH > 0 {
					// Clamp ruler end cleanly to image bounds even when cursor moves slightly outside dispRect.
					uvX := clampF64(float64((stageX-dispRect.X)/max(dispRect.W, 1)), 0, 1)
					uvY := clampF64(float64((stageY-dispRect.Y)/max(dispRect.H, 1)), 0, 1)
					a.pixelInsp.endImgX = clampInt(int(math.Floor(uvX*float64(a.pixelInsp.dispPxW))), 0, a.pixelInsp.dispPxW-1)
					a.pixelInsp.endImgY = clampInt(int(math.Floor(uvY*float64(a.pixelInsp.dispPxH))), 0, a.pixelInsp.dispPxH-1)
					a.pixelInsp.cursorX = stageX
					a.pixelInsp.cursorY = stageY
				}
				return true
			}
			_ = inside
			return false

		case myui.InputPointerDown:
			a.wakeChrome()
			if ev.Button == 1 {
				// Right-click cycles copy format HEX -> RGB -> HSL cleanly without opening context menu.
				a.pixelInsp.copyFormat = a.pixelInsp.copyFormat.Next()
				c.Toast(fmt.Sprintf("%s · %s", tr.PixelInspectorTitle, a.pixelInsp.copyFormat.Label()))
				return true
			}
			if ev.Button == 0 {
				if !a.sampleFullResPixel(asset, dispRect, stageX, stageY) {
					return false
				}
				a.pixelInsp.pointerDown = true
				a.pixelInsp.dragging = false
				a.pixelInsp.downX = stageX
				a.pixelInsp.downY = stageY
				a.pixelInsp.startImgX = a.pixelInsp.imgX
				a.pixelInsp.startImgY = a.pixelInsp.imgY
				a.pixelInsp.endImgX = a.pixelInsp.imgX
				a.pixelInsp.endImgY = a.pixelInsp.imgY
				return true
			}
			return false

		case myui.InputPointerUp:
			if ev.Button == 0 && a.pixelInsp.pointerDown {
				wasDrag := a.pixelInsp.dragging
				a.pixelInsp.pointerDown = false
				a.pixelInsp.dragging = false
				if !wasDrag {
					// Single left-click: copy current pixel color in active format.
					a.pixelInsp.rulerActive = false
					a.sampleFullResPixel(asset, dispRect, stageX, stageY)
					if a.pixelInsp.hoverValid {
						val := formatPixelCopyValue(
							a.pixelInsp.copyFormat,
							a.pixelInsp.r8, a.pixelInsp.g8, a.pixelInsp.b8, a.pixelInsp.a8,
							a.pixelInsp.hasAlpha,
						)
						c.WriteClipboard(val)
						c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, val))
					}
				}
				return true
			}
		}
		return false
	})

	ov.Draw(func(p *myui.Painter, r myui.Rect) {
		pi := &a.pixelInsp

		// 1. Draw drag-measure pixel ruler when active.
		if pi.rulerActive && pi.dispPxW > 0 && pi.dispPxH > 0 {
			sx := r.X + dispRect.X + (float32(pi.startImgX)+0.5)/float32(pi.dispPxW)*dispRect.W
			sy := r.Y + (dispRect.Y - topClip) + (float32(pi.startImgY)+0.5)/float32(pi.dispPxH)*dispRect.H
			ex := r.X + dispRect.X + (float32(pi.endImgX)+0.5)/float32(pi.dispPxW)*dispRect.W
			ey := r.Y + (dispRect.Y - topClip) + (float32(pi.endImgY)+0.5)/float32(pi.dispPxH)*dispRect.H

			// Subtle orthogonal ΔX / ΔY legs
			guideCol := myui.RGBA(255, 255, 255, 0.35)
			p.Line(sx, sy, ex, sy, 1.0, guideCol)
			p.Line(ex, sy, ex, ey, 1.0, guideCol)

			// High-contrast measurement line (dark halo + bright accent core)
			p.Line(sx, sy, ex, ey, 3.0, myui.RGBA(0, 0, 0, 0.55))
			p.Line(sx, sy, ex, ey, 1.5, ColorAccentCyan)

			// Crisp start & end endpoint dots
			for _, pt := range [2][2]float32{{sx, sy}, {ex, ey}} {
				p.Fill(myui.Rect{X: pt[0] - 4, Y: pt[1] - 4, W: 8, H: 8}, myui.RGBA(0, 0, 0, 0.72), 4)
				p.Fill(myui.Rect{X: pt[0] - 2.5, Y: pt[1] - 2.5, W: 5, H: 5}, myui.Hex("#FFFFFF"), 2.5)
			}

			// Compact measurement capsule near midpoint
			rw, rh, dist, ang := pixelRulerMetrics(pi.startImgX, pi.startImgY, pi.endImgX, pi.endImgY)
			label := fmt.Sprintf("%d × %d · %.1f px · %.1f°", rw, rh, dist, ang)
			span := myui.Span{
				Text:     label,
				Size:     11,
				Weight:   600,
				Color:    myui.Hex("#F5F5F7"),
				Font:     FontMono,
				Features: "tnum",
			}
			tw, th := p.MeasureText(0, span)
			pillW := tw + 16
			pillH := max(th+10, 24)
			mx := (sx+ex)*0.5 - pillW*0.5
			my := (sy+ey)*0.5 - pillH - 10
			if my < r.Y+8 {
				my = (sy+ey)*0.5 + 12
			}
			mx = clamp32F(mx, r.X+8, max(r.X+r.W-pillW-8, r.X+8))
			my = clamp32F(my, r.Y+8, max(r.Y+r.H-pillH-8, r.Y+8))
			pillRect := myui.Rect{X: mx, Y: my, W: pillW, H: pillH}
			p.Shadow(pillRect, RadiusControl, 0, 3, 10, 0, myui.RGBA(0, 0, 0, 0.35))
			p.Fill(pillRect, myui.RGBA(22, 22, 26, 0.90), RadiusControl)
			p.Stroke(pillRect, myui.RGBA(255, 255, 255, 0.16), RadiusControl, 1)
			p.RichText(mx+8, my+(pillH-th)*0.5, 0, span)
		}

		// 2. Draw 9x9 full-resolution pixel loupe ring + single-line readout capsule when hovering.
		if !pi.hoverValid || !pi.patchValid {
			return
		}
		const (
			gridN    = 9
			cellPx   = float32(11)
			loupeDia = float32(gridN) * cellPx // 99px
			loupeRad = loupeDia * 0.5
			gapOff   = float32(20)
			capH     = float32(26)
			capGap   = float32(6)
		)

		cx := r.X + pi.cursorX
		cy := r.Y + (pi.cursorY - topClip)

		hexStr := fmt.Sprintf("#%02X%02X%02X", pi.r8, pi.g8, pi.b8)
		var readout string
		switch {
		case pi.isHDR:
			readout = fmt.Sprintf("(%d, %d)  %s  RGB(%d,%d,%d)  ~%.0f nits", pi.imgX, pi.imgY, hexStr, pi.r8, pi.g8, pi.b8, pi.nits)
		case pi.hasAlpha:
			readout = fmt.Sprintf("(%d, %d)  %s  RGBA(%d,%d,%d,%d)", pi.imgX, pi.imgY, hexStr, pi.r8, pi.g8, pi.b8, pi.a8)
		default:
			readout = fmt.Sprintf("(%d, %d)  %s  RGB(%d,%d,%d)", pi.imgX, pi.imgY, hexStr, pi.r8, pi.g8, pi.b8)
		}
		if pi.copyFormat != PixelCopyHEX {
			readout += "  [" + pi.copyFormat.Label() + "]"
		}

		readSpan := myui.Span{
			Text:     readout,
			Size:     10.5,
			Weight:   500,
			Color:    myui.Hex("#F5F5F7"),
			Font:     FontMono,
			Features: "tnum",
		}
		txtW, txtH := p.MeasureText(0, readSpan)
		capW := txtW + 28 // 10px swatch + gaps + padding

		// Place loupe below-right of cursor, flipping smartly near stage boundaries.
		lx := cx + gapOff
		ly := cy + gapOff
		if lx+max(loupeDia, capW)+8 > r.X+r.W {
			lx = cx - gapOff - loupeDia
		}
		if ly+loupeDia+capGap+capH+8 > r.Y+r.H {
			ly = cy - gapOff - loupeDia - capGap - capH
		}
		lx = clamp32F(lx, r.X+8, max(r.X+r.W-loupeDia-8, r.X+8))
		ly = clamp32F(ly, r.Y+8, max(r.Y+r.H-loupeDia-capGap-capH-8, r.Y+8))

		loupeRect := myui.Rect{X: lx, Y: ly, W: loupeDia, H: loupeDia}
		p.Shadow(loupeRect, loupeRad, 0, 4, 14, 0, myui.RGBA(0, 0, 0, 0.42))
		p.Clip(loupeRect, loupeRad, func() {
			for gy := 0; gy < gridN; gy++ {
				for gx := 0; gx < gridN; gx++ {
					px := pi.patch[gy*gridN+gx]
					cell := myui.Rect{
						X: lx + float32(gx)*cellPx,
						Y: ly + float32(gy)*cellPx,
						W: cellPx + 0.35,
						H: cellPx + 0.35,
					}
					if px.A < 255 {
						// Mini alpha checkerboard inside translucent pixels
						bg := myui.RGB(44, 44, 48)
						if (gx+gy)&1 == 1 {
							bg = myui.RGB(62, 62, 68)
						}
						p.Fill(cell, bg, 0)
					}
					p.Fill(cell, myui.RGBA(px.R, px.G, px.B, float32(px.A)/255.0), 0)
				}
			}
			// Subtle pixel grid
			gridCol := myui.RGBA(255, 255, 255, 0.12)
			for i := 1; i < gridN; i++ {
				off := float32(i) * cellPx
				p.Line(lx+off, ly, lx+off, ly+loupeDia, 0.75, gridCol)
				p.Line(lx, ly+off, lx+loupeDia, ly+off, 0.75, gridCol)
			}
			// Center pixel high-contrast double reticle
			cRect := myui.Rect{X: lx + 4*cellPx, Y: ly + 4*cellPx, W: cellPx, H: cellPx}
			p.Stroke(cRect, myui.RGBA(0, 0, 0, 0.85), 1, 2.0)
			p.Stroke(myui.Rect{X: cRect.X + 1, Y: cRect.Y + 1, W: cRect.W - 2, H: cRect.H - 2}, myui.Hex("#FFFFFF"), 0.5, 1.0)
		})
		p.Stroke(loupeRect, myui.RGBA(255, 255, 255, 0.82), loupeRad, 1.5)
		p.Stroke(myui.Rect{X: lx - 1, Y: ly - 1, W: loupeDia + 2, H: loupeDia + 2}, myui.RGBA(0, 0, 0, 0.45), loupeRad+1, 1.0)

		// Single-line compact readout capsule centered under loupe
		capX := clamp32F(lx+(loupeDia-capW)*0.5, r.X+8, max(r.X+r.W-capW-8, r.X+8))
		capY := ly + loupeDia + capGap
		capRect := myui.Rect{X: capX, Y: capY, W: capW, H: capH}
		p.Shadow(capRect, RadiusControl, 0, 3, 10, 0, myui.RGBA(0, 0, 0, 0.35))
		p.Fill(capRect, myui.RGBA(22, 22, 26, 0.90), RadiusControl)
		p.Stroke(capRect, myui.RGBA(255, 255, 255, 0.16), RadiusControl, 1)

		swRect := myui.Rect{X: capX + 7, Y: capY + (capH-11)*0.5, W: 11, H: 11}
		p.Fill(swRect, myui.RGBA(pi.r8, pi.g8, pi.b8, float32(pi.a8)/255.0), 3)
		p.Stroke(swRect, myui.RGBA(255, 255, 255, 0.35), 3, 0.75)
		p.RichText(capX+23, capY+(capH-txtH)*0.5, 0, readSpan)
	})

	// Quiet top-center exit hint pill when not mid-drag
	if !a.pixelInsp.dragging {
		ov.Children(func() {
			myui.Row(c.Key("pixel-insp-hint-wrap")).
				Absolute().Top(8).Left(12).Right(12).
				Justify(myui.Center).PassThrough().
				Children(func() {
					chip := myui.Row(c.Key("pixel-insp-hint")).
						Height(28).MaxWidth(max(stageW-24, 180)).Padding(0, 6, 0, 10).Gap(6).
						AlignItems(myui.Center)
					a.styleAcrylicPopover(chip, RadiusControl)
					chip.Children(func() {
						myui.Icon(c, IconEyedropper).Size(12.5, 12.5).TextColor(ColorAccentBright).Shrink(0)
						myui.Text(c, tr.PixelRulerHint).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary).SingleLine().TruncateMiddle().Shrink(1).MinWidth(0)
						closeBtn := myui.Box(c.Key("pixel-insp-hint-close")).
							Height(18).Padding(0, 5).Radius(4).Center().Shrink(0).
							Cursor(myui.CursorPointer).Tooltip("Esc").Label("Esc")
						if closeBtn.Hovered() {
							closeBtn.Background(ColorPillHover)
						} else {
							closeBtn.Background(ColorKeyCapBg)
						}
						closeBtn.Children(func() {
							myui.Text(c, "Esc").FontSize(9.5).Font(FontMono).FontWeight(600).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
						})
						if closeBtn.Clicked() {
							a.setPixelInspectorActive(c, false)
						}
					})
				})
		})
	}
}
