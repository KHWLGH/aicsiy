package ui

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
	"sync"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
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

// PixelToolMode separates the pixel Eyedropper loupe from the interactive Ruler so they never fight each other.
type PixelToolMode uint8

const (
	PixelToolEyedropper PixelToolMode = iota
	PixelToolRuler
)

type rulerDragMode uint8

const (
	rulerDragNone rulerDragMode = iota
	rulerDragNew
	rulerDragStart
	rulerDragEnd
)

// PixelCopyFormat selects the color string format copied on left-click in Eyedropper mode.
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

// PixelInspectorState tracks the on-demand split Eyedropper (11×11 full-resolution loupe)
// and interactive Ruler (Shift snap, draggable endpoints, click-to-copy badge).
// When inactive, it holds zero full-resolution image buffers and zero visual chrome.
type PixelInspectorState struct {
	active     bool
	tool       PixelToolMode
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
	patch      [121]color.NRGBA
	patchValid bool
	barHovered bool

	// Visibility & sampling cache keys (avoid resampling/re-uploading within the same image pixel)
	keyNudgeActive bool
	sampleValid    bool
	sampleSrc      image.Image
	sampleRot      int
	sampleFlipH    bool
	sampleFlipV    bool
	sampleCrop     editor.CropRect

	// Reusable circular-masked loupe bitmap (176x176, zero p.Clip / zero CPU ClipMask per frame)
	loupeRGBA  *image.RGBA
	loupeBmp   *myui.Bitmap
	loupeDirty bool

	// Cached readout text metrics
	lastValText  string
	lastMetaText string
	lastValW     float32
	lastValH     float32
	lastMetaW    float32
	lastMetaH    float32

	// Canvas pan state (Space+drag or Middle-drag inside either tool)
	panning  bool
	panLastX float32
	panLastY float32

	// Interactive ruler state (oriented image pixel coordinates)
	pointerDown      bool
	downX            float32
	downY            float32
	dragging         bool
	rulerDrag        rulerDragMode
	rulerActive      bool
	rulerHoverHandle uint8 // 0=none, 1=start, 2=end, 3=pill
	rulerPillRect    myui.Rect
	startImgX        int
	startImgY        int
	endImgX          int
	endImgY          int
	pendingCopyText  string
	pendingCopyToast string

	// Full-resolution pixel buffer decoded lazily only while Pixel Inspector is active
	mu            sync.Mutex
	srcPath       string
	srcPage       int
	srcImg        image.Image
	srcLoading    bool
	srcLoadGen    uint64
	srcLoadCancel context.CancelFunc
	srcLoadPath   string
	srcLoadPage   int
	srcFailedPath string
	srcFailedPage int
	srcFailed     bool

	// Animated frame snapshot cache (avoids extracting frame buffer on every pointer move)
	animCachePath string
	animCacheIdx  int
	animCachePos  time.Duration
	animCacheImg  image.Image
}

const (
	loupeGridN   = 11
	loupeTexCell = 16
	loupeTexSize = loupeGridN * loupeTexCell // 176x176 premultiplied RGBA
)

var (
	loupeCircleAlphaOnce sync.Once
	loupeCircleAlpha     [loupeTexSize * loupeTexSize]uint8
)

func initLoupeCircleAlpha() {
	const (
		center = float64(loupeTexSize) * 0.5 // 88.0
		outerR = center - 0.5                // 87.5
		innerR = outerR - 1.0                // 86.5
	)
	for y := 0; y < loupeTexSize; y++ {
		dy := float64(y) + 0.5 - center
		row := y * loupeTexSize
		for x := 0; x < loupeTexSize; x++ {
			dx := float64(x) + 0.5 - center
			dist := math.Hypot(dx, dy)
			switch {
			case dist <= innerR:
				loupeCircleAlpha[row+x] = 255
			case dist >= outerR:
				loupeCircleAlpha[row+x] = 0
			default:
				loupeCircleAlpha[row+x] = uint8(math.Round((outerR - dist) * 255.0))
			}
		}
	}
}

// rebuildLoupeBitmap renders the 11x11 pixel grid, subtle grid lines, transparency checkerboard,
// and anti-aliased circular alpha mask directly into a reusable 176x176 premultiplied RGBA texture.
func (a *AppUI) rebuildLoupeBitmap() {
	loupeCircleAlphaOnce.Do(initLoupeCircleAlpha)
	pi := &a.pixelInsp
	if pi.loupeRGBA == nil {
		pi.loupeRGBA = image.NewRGBA(image.Rect(0, 0, loupeTexSize, loupeTexSize))
	}
	pix := pi.loupeRGBA.Pix
	stride := pi.loupeRGBA.Stride

	for gy := 0; gy < loupeGridN; gy++ {
		yBase := gy * loupeTexCell
		for gx := 0; gx < loupeGridN; gx++ {
			px := pi.patch[gy*loupeGridN+gx]
			cr, cg, cb := uint32(px.R), uint32(px.G), uint32(px.B)
			if px.A < 255 {
				bgR, bgG, bgB := uint32(44), uint32(44), uint32(48)
				if (gx+gy)&1 == 1 {
					bgR, bgG, bgB = 62, 62, 68
				}
				al := uint32(px.A)
				inv := 255 - al
				cr = (cr*al + bgR*inv + 127) / 255
				cg = (cg*al + bgG*inv + 127) / 255
				cb = (cb*al + bgB*inv + 127) / 255
			}
			// Subtle grid line: 88% cell color + 12% white
			gr := (cr*224 + 255*31 + 128) >> 8
			gg := (cg*224 + 255*31 + 128) >> 8
			gb := (cb*224 + 255*31 + 128) >> 8

			xBase := gx * loupeTexCell
			for ly := 0; ly < loupeTexCell; ly++ {
				y := yBase + ly
				rowPix := y * stride
				rowMask := y * loupeTexSize
				isHGrid := ly == 0 && gy > 0
				for lx := 0; lx < loupeTexCell; lx++ {
					x := xBase + lx
					ma := uint32(loupeCircleAlpha[rowMask+x])
					off := rowPix + x*4
					if ma == 0 {
						pix[off+0] = 0
						pix[off+1] = 0
						pix[off+2] = 0
						pix[off+3] = 0
						continue
					}
					r, g, b := cr, cg, cb
					if isHGrid || (lx == 0 && gx > 0) {
						r, g, b = gr, gg, gb
					}
					if ma == 255 {
						pix[off+0] = uint8(r)
						pix[off+1] = uint8(g)
						pix[off+2] = uint8(b)
						pix[off+3] = 255
					} else {
						pix[off+0] = uint8((r*ma + 127) / 255)
						pix[off+1] = uint8((g*ma + 127) / 255)
						pix[off+2] = uint8((b*ma + 127) / 255)
						pix[off+3] = uint8(ma)
					}
				}
			}
		}
	}

	if pi.loupeBmp == nil {
		pi.loupeBmp = myui.NewBitmap(pi.loupeRGBA)
	} else {
		pi.loupeBmp.Update(pi.loupeRGBA)
	}
	pi.loupeDirty = false
}

func (a *AppUI) disposeLoupeBitmap() {
	pi := &a.pixelInsp
	if pi.loupeBmp != nil {
		disposeBitmapIfSupported(pi.loupeBmp)
		pi.loupeBmp = nil
	}
	pi.loupeRGBA = nil
	pi.loupeDirty = false
}

func (a *AppUI) pixelInspectorSrcImg() image.Image {
	a.pixelInsp.mu.Lock()
	img := a.pixelInsp.srcImg
	a.pixelInsp.mu.Unlock()
	return img
}

func (a *AppUI) pixelSampleValid() bool {
	a.pixelInsp.mu.Lock()
	v := a.pixelInsp.sampleValid
	a.pixelInsp.mu.Unlock()
	return v
}

func (a *AppUI) setPixelSampleValid(v bool) {
	a.pixelInsp.mu.Lock()
	a.pixelInsp.sampleValid = v
	a.pixelInsp.mu.Unlock()
}

func (a *AppUI) setPixelInspectorActive(_ *myui.Context, active bool) {
	if active && (a.State == nil || !a.State.HasImage() || a.State.Mode != app.ModeInspect || a.State.Compare.Active) {
		active = false
	}
	if a.pixelInsp.active == active {
		return
	}
	a.pixelInsp.mu.Lock()
	a.pixelInsp.active = active
	a.pixelInsp.sampleValid = false
	a.pixelInsp.mu.Unlock()
	a.pixelInsp.hoverValid = false
	a.pixelInsp.patchValid = false
	a.pixelInsp.barHovered = false
	a.pixelInsp.keyNudgeActive = false
	a.pixelInsp.sampleSrc = nil
	a.pixelInsp.loupeDirty = false
	a.pixelInsp.pointerDown = false
	a.pixelInsp.dragging = false
	a.pixelInsp.panning = false
	a.pixelInsp.rulerDrag = rulerDragNone
	a.pixelInsp.rulerActive = false
	a.pixelInsp.rulerHoverHandle = 0
	a.pixelInsp.rulerPillRect = myui.Rect{}
	if active {
		a.requestFullResIfNeeded(a.activeTargetPath(), a.State.Viewport, true)
		// Eagerly kick off background full-res pixel source decode before the first mouse move.
		if a.pixelInsp.tool == PixelToolEyedropper {
			if _, ast, _ := a.State.CurrentAsset(); ast != nil {
				a.ensurePixelInspectorSource(ast)
			}
		}
	} else {
		a.clearPixelInspectorSource()
	}
}

func (a *AppUI) setPixelToolMode(mode PixelToolMode) {
	if a.pixelInsp.tool == mode {
		return
	}
	a.pixelInsp.tool = mode
	a.pixelInsp.pointerDown = false
	a.pixelInsp.dragging = false
	a.pixelInsp.panning = false
	a.pixelInsp.rulerDrag = rulerDragNone
	a.pixelInsp.rulerHoverHandle = 0
	a.pixelInsp.hoverValid = false
	a.pixelInsp.patchValid = false
	a.pixelInsp.barHovered = false
	a.pixelInsp.keyNudgeActive = false
	a.setPixelSampleValid(false)
	a.pixelInsp.sampleSrc = nil
	if mode == PixelToolEyedropper && a.pixelInsp.active && a.State != nil {
		if _, ast, _ := a.State.CurrentAsset(); ast != nil {
			a.ensurePixelInspectorSource(ast)
		}
	}
}

func (a *AppUI) togglePixelInspector(c *myui.Context) {
	a.setPixelInspectorActive(c, !a.pixelInsp.active)
}

func (a *AppUI) clearPixelInspectorSource() {
	a.pixelInsp.mu.Lock()
	active := a.pixelInsp.active
	cancel := a.pixelInsp.srcLoadCancel
	a.pixelInsp.srcLoadCancel = nil
	a.pixelInsp.srcLoadGen++
	a.pixelInsp.srcPath = ""
	a.pixelInsp.srcPage = 0
	a.pixelInsp.srcImg = nil
	a.pixelInsp.srcLoading = false
	a.pixelInsp.srcLoadPath = ""
	a.pixelInsp.srcLoadPage = 0
	a.pixelInsp.srcFailedPath = ""
	a.pixelInsp.srcFailedPage = 0
	a.pixelInsp.srcFailed = false
	a.pixelInsp.animCachePath = ""
	a.pixelInsp.animCacheIdx = -1
	a.pixelInsp.animCachePos = 0
	a.pixelInsp.animCacheImg = nil
	a.pixelInsp.sampleValid = false
	a.pixelInsp.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	a.pixelInsp.hoverValid = false
	a.pixelInsp.patchValid = false
	a.pixelInsp.barHovered = false
	a.pixelInsp.keyNudgeActive = false
	a.pixelInsp.sampleSrc = nil
	a.pixelInsp.loupeDirty = false
	if !active {
		a.disposeLoupeBitmap()
	}
	a.pixelInsp.pointerDown = false
	a.pixelInsp.dragging = false
	a.pixelInsp.panning = false
	a.pixelInsp.rulerDrag = rulerDragNone
	a.pixelInsp.rulerActive = false
	a.pixelInsp.rulerHoverHandle = 0
	a.pixelInsp.rulerPillRect = myui.Rect{}
	a.pixelInsp.pendingCopyText = ""
	a.pixelInsp.pendingCopyToast = ""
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
		var pos time.Duration
		if asset.Player != nil {
			pos = asset.Player.Position()
		}
		if ins, ok := asset.AnimDecoder.(decoder.AnimInspector); ok {
			idx := ins.FrameIndexAt(pos)
			a.pixelInsp.mu.Lock()
			if a.pixelInsp.animCacheImg != nil && a.pixelInsp.animCachePath == asset.Path && a.pixelInsp.animCacheIdx == idx {
				fr := a.pixelInsp.animCacheImg
				a.pixelInsp.mu.Unlock()
				return fr
			}
			a.pixelInsp.mu.Unlock()
			if fr := captureAssetAnimFrame(asset); fr != nil {
				a.pixelInsp.mu.Lock()
				a.pixelInsp.animCachePath = asset.Path
				a.pixelInsp.animCacheIdx = idx
				a.pixelInsp.animCachePos = pos
				a.pixelInsp.animCacheImg = fr
				a.pixelInsp.mu.Unlock()
				return fr
			}
		} else {
			a.pixelInsp.mu.Lock()
			if a.pixelInsp.animCacheImg != nil && a.pixelInsp.animCachePath == asset.Path && a.pixelInsp.animCachePos == pos {
				fr := a.pixelInsp.animCacheImg
				a.pixelInsp.mu.Unlock()
				return fr
			}
			a.pixelInsp.mu.Unlock()
			if fr := captureAssetAnimFrame(asset); fr != nil {
				a.pixelInsp.mu.Lock()
				a.pixelInsp.animCachePath = asset.Path
				a.pixelInsp.animCacheIdx = -1
				a.pixelInsp.animCachePos = pos
				a.pixelInsp.animCacheImg = fr
				a.pixelInsp.mu.Unlock()
				return fr
			}
		}
	}
	pageIdx := assetPageIndex(asset)

	a.pixelInsp.mu.Lock()
	if a.pixelInsp.srcImg != nil && a.pixelInsp.srcPath == asset.Path && a.pixelInsp.srcPage == pageIdx {
		img := a.pixelInsp.srcImg
		a.pixelInsp.mu.Unlock()
		return img
	}
	if a.pixelInsp.srcFailed && a.pixelInsp.srcFailedPath == asset.Path && a.pixelInsp.srcFailedPage == pageIdx {
		a.pixelInsp.mu.Unlock()
		if asset.Preview != nil {
			return asset.Preview
		}
		return asset.Thumb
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
				a.pixelInsp.srcFailed = false
			}
			a.pixelInsp.mu.Unlock()
			return src
		}
		a.pixelInsp.mu.Lock()
		a.pixelInsp.srcFailed = true
		a.pixelInsp.srcFailedPath = asset.Path
		a.pixelInsp.srcFailedPage = pageIdx
		a.pixelInsp.mu.Unlock()
		if asset.Preview != nil {
			return asset.Preview
		}
		return asset.Thumb
	}

	shouldStart := !a.pixelInsp.srcLoading || a.pixelInsp.srcLoadPath != asset.Path || a.pixelInsp.srcLoadPage != pageIdx
	var prevCancel context.CancelFunc
	var loadCtx context.Context
	var loadCancel context.CancelFunc
	var loadGen uint64
	if shouldStart {
		prevCancel = a.pixelInsp.srcLoadCancel
		a.pixelInsp.srcLoadGen++
		loadGen = a.pixelInsp.srcLoadGen
		loadCtx, loadCancel = context.WithCancel(context.Background())
		a.pixelInsp.srcLoadCancel = loadCancel
		a.pixelInsp.srcLoading = true
		a.pixelInsp.srcLoadPath = asset.Path
		a.pixelInsp.srcLoadPage = pageIdx
	}
	a.pixelInsp.mu.Unlock()
	if prevCancel != nil {
		prevCancel()
	}

	if shouldStart {
		targetPath := asset.Path
		var host app.WindowHost
		if a.State != nil {
			host = a.State.Host
		}
		go func(ctx context.Context, cancel context.CancelFunc, gen uint64) {
			defer cancel()
			src, _, err := decoder.DecodeSourcePage(ctx, targetPath, pageIdx)
			cancelled := ctx.Err() != nil
			a.pixelInsp.mu.Lock()
			match := a.pixelInsp.srcLoadGen == gen && a.pixelInsp.srcLoadPath == targetPath && a.pixelInsp.srcLoadPage == pageIdx
			if match {
				a.pixelInsp.srcLoading = false
				a.pixelInsp.srcLoadCancel = nil
				if !cancelled && err == nil && src != nil && a.pixelInsp.active {
					a.pixelInsp.srcPath = targetPath
					a.pixelInsp.srcPage = pageIdx
					a.pixelInsp.srcImg = src
					a.pixelInsp.srcFailed = false
					a.pixelInsp.sampleValid = false
				} else if !cancelled && (err != nil || src == nil) {
					a.pixelInsp.srcFailed = true
					a.pixelInsp.srcFailedPath = targetPath
					a.pixelInsp.srcFailedPage = pageIdx
				}
			}
			a.pixelInsp.mu.Unlock()
			if match && !cancelled && host != nil {
				host.Update(func() {})
			}
		}(loadCtx, loadCancel, loadGen)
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

// formatPixelRulerCopy formats the active ruler measurement for clipboard copy.
func formatPixelRulerCopy(x0, y0, x1, y1 int) string {
	w, h, dist, ang := pixelRulerMetrics(x0, y0, x1, y1)
	return fmt.Sprintf("%d × %d px (%.1f px, %.1f°)", w, h, dist, ang)
}

// snapRulerPoint snaps (x1, y1) relative to anchor (x0, y0) to the nearest 0°, 45°, or 90° ray,
// clamped within [0, maxW-1] × [0, maxH-1].
func snapRulerPoint(x0, y0, x1, y1, maxW, maxH int) (int, int) {
	if maxW <= 0 || maxH <= 0 {
		return x1, y1
	}
	dx := float64(x1 - x0)
	dy := float64(y1 - y0)
	if dx == 0 && dy == 0 {
		return clampInt(x1, 0, maxW-1), clampInt(y1, 0, maxH-1)
	}
	bestDist := math.Inf(1)
	bestX, bestY := x1, y1

	tryCand := func(cx, cy float64) {
		ix := clampInt(int(math.Round(cx)), 0, maxW-1)
		iy := clampInt(int(math.Round(cy)), 0, maxH-1)
		d := math.Hypot(float64(ix-x1), float64(iy-y1))
		if d < bestDist {
			bestDist = d
			bestX = ix
			bestY = iy
		}
	}

	// Horizontal (0° / 180°)
	tryCand(float64(x1), float64(y0))
	// Vertical (90° / -90°)
	tryCand(float64(x0), float64(y1))
	// Diagonal +45° (y - y0 == x - x0)
	t1 := (dx + dy) * 0.5
	tryCand(float64(x0)+t1, float64(y0)+t1)
	// Diagonal -45° (y - y0 == -(x - x0))
	t2 := (dx - dy) * 0.5
	tryCand(float64(x0)+t2, float64(y0)-t2)

	return bestX, bestY
}

func pointInRect(x, y float32, r myui.Rect) bool {
	return r.W > 0 && r.H > 0 && x >= r.X && x <= r.X+r.W && y >= r.Y && y <= r.Y+r.H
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
		if m.W <= 0 || m.H <= 0 || idx < 0 || idx >= m.W*m.H ||
			idx >= len(m.R) || idx >= len(m.G) || idx >= len(m.B) || (m.A != nil && idx >= len(m.A)) {
			return color.NRGBA{}, true, 0
		}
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
	case *image.YCbCr:
		yi := m.YOffset(x, y)
		ci := m.COffset(x, y)
		r, g, bl := color.YCbCrToRGB(m.Y[yi], m.Cb[ci], m.Cr[ci])
		return color.NRGBA{R: r, G: g, B: bl, A: 255}, false, 0
	case *image.NRGBA64:
		off := m.PixOffset(x, y)
		return color.NRGBA{
			R: m.Pix[off+0],
			G: m.Pix[off+2],
			B: m.Pix[off+4],
			A: m.Pix[off+6],
		}, false, 0
	case *image.RGBA64:
		off := m.PixOffset(x, y)
		r16 := uint32(m.Pix[off+0])<<8 | uint32(m.Pix[off+1])
		g16 := uint32(m.Pix[off+2])<<8 | uint32(m.Pix[off+3])
		b16 := uint32(m.Pix[off+4])<<8 | uint32(m.Pix[off+5])
		a16 := uint32(m.Pix[off+6])<<8 | uint32(m.Pix[off+7])
		if a16 == 0 {
			return color.NRGBA{}, false, 0
		}
		if a16 < 65535 {
			r16 = min(r16*65535/a16, 65535)
			g16 = min(g16*65535/a16, 65535)
			b16 = min(b16*65535/a16, 65535)
		}
		return color.NRGBA{
			R: uint8(r16 >> 8),
			G: uint8(g16 >> 8),
			B: uint8(b16 >> 8),
			A: uint8(a16 >> 8),
		}, false, 0
	case *image.Gray16:
		v := m.Pix[m.PixOffset(x, y)]
		return color.NRGBA{R: v, G: v, B: v, A: 255}, false, 0
	case *image.Paletted:
		if len(m.Palette) == 0 {
			return color.NRGBA{}, false, 0
		}
		idx := int(m.Pix[m.PixOffset(x, y)])
		if idx >= len(m.Palette) {
			return color.NRGBA{}, false, 0
		}
		c := color.NRGBAModel.Convert(m.Palette[idx]).(color.NRGBA)
		return c, false, 0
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

func (a *AppUI) samplePixelPatch(asset *decoder.Asset, src image.Image, pxX, pxY, dispW, dispH int, cursorX, cursorY float32) {
	b := src.Bounds()
	pxX = clampInt(pxX, 0, dispW-1)
	pxY = clampInt(pxY, 0, dispH-1)

	centerU := (float64(pxX) + 0.5) / float64(dispW)
	centerV := (float64(pxY) + 0.5) / float64(dispH)
	sx, sy := a.mapDisplayUVToSourcePixel(centerU, centerV, b)
	centerPx, isHDR, nits := readImagePixelFast(src, sx, sy)

	// Fill 11×11 display-oriented neighborhood for the circular loupe.
	const half = 5
	const gridN = 11
	for dy := -half; dy <= half; dy++ {
		ny := pxY + dy
		for dx := -half; dx <= half; dx++ {
			nx := pxX + dx
			idx := (dy+half)*gridN + (dx + half)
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
	pi.cursorX = cursorX
	pi.cursorY = cursorY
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
}

// sampleFullResPixel updates pixelInsp hover data & 11×11 loupe patch at stage-local (stageX, stageY).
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

	pi := &a.pixelInsp
	rot := a.State.Viewport.Rotation90
	flipH := a.State.Viewport.FlipH
	flipV := a.State.Viewport.FlipV
	crop := a.stageDisplayCrop()
	if pi.hoverValid && pi.patchValid && a.pixelSampleValid() &&
		pi.sampleSrc == src && pi.imgX == pxX && pi.imgY == pxY &&
		pi.dispPxW == dispW && pi.dispPxH == dispH &&
		pi.sampleRot == rot && pi.sampleFlipH == flipH &&
		pi.sampleFlipV == flipV && pi.sampleCrop == crop {
		pi.cursorX = stageX
		pi.cursorY = stageY
		return true
	}

	a.samplePixelPatch(asset, src, pxX, pxY, dispW, dispH, stageX, stageY)
	pi.sampleSrc = src
	pi.sampleRot = rot
	pi.sampleFlipH = flipH
	pi.sampleFlipV = flipV
	pi.sampleCrop = crop
	pi.loupeDirty = true
	a.setPixelSampleValid(true)
	return true
}

// nudgePixelInspector moves the Eyedropper sample cursor by (dx, dy) oriented image pixels.
func (a *AppUI) nudgePixelInspector(asset *decoder.Asset, dispRect myui.Rect, dx, dy int) bool {
	if !a.pixelInsp.active || a.pixelInsp.tool != PixelToolEyedropper || asset == nil {
		return false
	}
	src := a.ensurePixelInspectorSource(asset)
	if src == nil {
		return false
	}
	b := src.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return false
	}
	dispW, dispH := a.displayOrientedPixelDims(asset, src)
	nx, ny := a.pixelInsp.imgX, a.pixelInsp.imgY
	if !a.pixelInsp.hoverValid {
		nx = dispW / 2
		ny = dispH / 2
	} else {
		nx = clampInt(nx+dx, 0, dispW-1)
		ny = clampInt(ny+dy, 0, dispH-1)
	}
	cx := dispRect.X + float32((float64(nx)+0.5)/float64(dispW))*dispRect.W
	cy := dispRect.Y + float32((float64(ny)+0.5)/float64(dispH))*dispRect.H
	a.samplePixelPatch(asset, src, nx, ny, dispW, dispH, cx, cy)
	pi := &a.pixelInsp
	pi.sampleSrc = src
	pi.sampleRot = a.State.Viewport.Rotation90
	pi.sampleFlipH = a.State.Viewport.FlipH
	pi.sampleFlipV = a.State.Viewport.FlipV
	pi.sampleCrop = a.stageDisplayCrop()
	pi.loupeDirty = true
	pi.keyNudgeActive = true
	pi.barHovered = false
	a.setPixelSampleValid(true)
	return true
}

func (a *AppUI) stageCoordToImagePixel(asset *decoder.Asset, dispRect myui.Rect, stageX, stageY float32) (pxX, pxY, dispW, dispH int, ok bool) {
	if asset == nil || dispRect.W <= 1 || dispRect.H <= 1 {
		return 0, 0, 0, 0, false
	}
	dispW, dispH = a.displayOrientedPixelDims(asset, a.pixelInspectorSrcImg())
	if dispW <= 0 || dispH <= 0 {
		return 0, 0, 0, 0, false
	}
	uvX := clampF64(float64((stageX-dispRect.X)/dispRect.W), 0, 1)
	uvY := clampF64(float64((stageY-dispRect.Y)/dispRect.H), 0, 1)
	pxX = clampInt(int(math.Floor(uvX*float64(dispW))), 0, dispW-1)
	pxY = clampInt(int(math.Floor(uvY*float64(dispH))), 0, dispH-1)
	return pxX, pxY, dispW, dispH, true
}

func (a *AppUI) rulerEndpointsOverlay(dispRect myui.Rect, topClip float32) (sx, sy, ex, ey float32) {
	pi := &a.pixelInsp
	if pi.dispPxW <= 0 || pi.dispPxH <= 0 {
		return 0, 0, 0, 0
	}
	sx = dispRect.X + (float32(pi.startImgX)+0.5)/float32(pi.dispPxW)*dispRect.W
	sy = (dispRect.Y - topClip) + (float32(pi.startImgY)+0.5)/float32(pi.dispPxH)*dispRect.H
	ex = dispRect.X + (float32(pi.endImgX)+0.5)/float32(pi.dispPxW)*dispRect.W
	ey = (dispRect.Y - topClip) + (float32(pi.endImgY)+0.5)/float32(pi.dispPxH)*dispRect.H
	return sx, sy, ex, ey
}

func (a *AppUI) buildPixelInspectorOverlay(
	c *myui.Context,
	stageW, stageH, imgW, imgH float32,
	insets app.SafeInsets,
	dispRect myui.Rect,
	topClip, botClip float32,
	roaming bool,
	asset *decoder.Asset,
) {
	st := a.State
	if !a.pixelInsp.active || st.Mode != app.ModeInspect || st.Compare.Active || st.PureCanvas || asset == nil {
		return
	}
	tr := a.tr()
	pi := &a.pixelInsp
	ovTop := topClip
	if !st.PureCanvas && ovTop < topBarHeight {
		ovTop = topBarHeight
	}
	barBottom := botClip + 10
	if st.Playlist.Len() > 1 && st.Settings.ShowFilmstrip && !roaming && a.inspectChromeAlpha() >= 0.01 {
		barBottom += filmstripBarHeight + 2
	}

	// Flush click-to-copy requests queued inside HandleInput during the live View build pass.
	if pi.pendingCopyText != "" {
		c.WriteClipboard(pi.pendingCopyText)
		if pi.pendingCopyToast != "" {
			a.notify(c, pi.pendingCopyToast)
		}
		pi.pendingCopyText = ""
		pi.pendingCopyToast = ""
	}

	// Ensure dispPxW/dispPxH stay fresh in Ruler mode without eagerly decoding full-res pixel buffers.
	if pi.tool == PixelToolRuler {
		pi.dispPxW, pi.dispPxH = a.displayOrientedPixelDims(asset, a.pixelInspectorSrcImg())
	} else if pi.hoverValid && !a.pixelSampleValid() {
		// Background full-res decode completed while cursor remained stationary: upgrade sample seamlessly.
		a.sampleFullResPixel(asset, dispRect, pi.cursorX, pi.cursorY)
	}
	if pi.tool == PixelToolEyedropper && pi.hoverValid && pi.patchValid && (pi.loupeDirty || pi.loupeBmp == nil) {
		a.rebuildLoupeBitmap()
	}

	spaceHeld := c.KeyDown(myui.KeySpace) && !c.FocusTakesText()
	pannable := st.Viewport.IsRoaming(stageW, stageH, imgW, imgH, insets) || st.Viewport.FitWidthMode || st.Viewport.FitHeightMode
	cursor := myui.CursorCrosshair
	switch {
	case pi.panning:
		cursor = myui.CursorGrabbing
	case spaceHeld && pannable:
		cursor = myui.CursorGrab
	case pi.tool == PixelToolRuler && pi.rulerHoverHandle > 0:
		cursor = myui.CursorPointer
	}

	ov := myui.Box(c.Key("pixel-inspector-overlay")).
		Absolute().Top(ovTop).Bottom(botClip).Left(0).Right(0).
		Clip().
		Cursor(cursor)
	ovHovered := ov.Hovered()

	ov.HandleInput(func(ev myui.InputEvent) bool {
		// Convert overlay-local coordinates back to stage-local coordinates.
		stageX := ev.X
		stageY := ev.Y + ovTop

		switch ev.Kind {
		case myui.InputZoom:
			a.wakeChrome()
			a.noteInteractiveGesture(ev.Time)
			if ev.Scale > 0 && imgW > 0 && imgH > 0 {
				st.Viewport.ZoomAt(stageX, stageY, stageW, stageH, imgW, imgH, ev.Scale, insets)
				a.requestFullResIfNeeded(st.Playlist.Current(), st.Viewport, false)
				if pi.tool == PixelToolEyedropper {
					pi.cursorX, pi.cursorY = stageX, stageY
					a.setPixelSampleValid(false)
				}
			}
			return true

		case myui.InputScroll:
			a.wakeChrome()
			evNorm := a.normalizeScroll(ev)
			evNorm.X = stageX
			evNorm.Y = stageY
			ctrlHeld := evNorm.Mods&myui.Cmd != 0 || evNorm.Mods&myui.Ctrl != 0
			altHeld := evNorm.Mods&myui.Alt != 0
			if !evNorm.Precise || ctrlHeld || altHeld {
				a.handleCanvasWheelZoom(evNorm, stageW, stageH, imgW, imgH, insets)
				if pi.tool == PixelToolEyedropper {
					pi.cursorX, pi.cursorY = stageX, stageY
					a.setPixelSampleValid(false)
				}
				return true
			}
			if !st.Viewport.FitMode && imgW > 0 && imgH > 0 {
				a.noteInteractiveGesture(ev.Time)
				st.Viewport.Pan(-evNorm.DX, -evNorm.DY, stageW, stageH, imgW, imgH, insets)
				if pi.tool == PixelToolEyedropper {
					pi.cursorX, pi.cursorY = stageX, stageY
					a.setPixelSampleValid(false)
				}
			}
			return true

		case myui.InputPointerMove:
			a.handleStagePointerMove(myui.InputEvent{Kind: ev.Kind, X: stageX, Y: stageY, Time: ev.Time}, stageW, stageH)
			if pi.panning {
				if ev.Button < 0 {
					pi.panning = false
					if pi.tool == PixelToolEyedropper {
						a.sampleFullResPixel(asset, st.Viewport.DisplayRect(stageW, stageH, imgW, imgH, insets), stageX, stageY)
					}
					return false
				}
				dx := stageX - pi.panLastX
				dy := stageY - pi.panLastY
				pi.panLastX = stageX
				pi.panLastY = stageY
				if imgW > 0 && imgH > 0 {
					a.noteInteractiveGesture(ev.Time)
					st.Viewport.Pan(dx, dy, stageW, stageH, imgW, imgH, insets)
				}
				return true
			}
			if pi.tool == PixelToolEyedropper {
				pi.keyNudgeActive = false
				prevValid := pi.hoverValid
				prevX, prevY := pi.cursorX, pi.cursorY
				a.sampleFullResPixel(asset, dispRect, stageX, stageY)
				return pi.hoverValid != prevValid || (pi.hoverValid && (pi.cursorX != prevX || pi.cursorY != prevY))
			}

			// PixelToolRuler hover & drag handling
			if pi.pointerDown {
				if ev.Button < 0 {
					pi.pointerDown = false
					pi.dragging = false
					pi.rulerDrag = rulerDragNone
					return false
				}
				px, py, dw, dh, ok := a.stageCoordToImagePixel(asset, dispRect, stageX, stageY)
				if !ok {
					return true
				}
				pi.dispPxW, pi.dispPxH = dw, dh
				shift := ev.Mods&myui.Shift != 0
				switch pi.rulerDrag {
				case rulerDragNew:
					if !pi.dragging && math.Hypot(float64(stageX-pi.downX), float64(stageY-pi.downY)) >= 2.0 {
						pi.dragging = true
						pi.rulerActive = true
					}
					if pi.dragging {
						if shift {
							px, py = snapRulerPoint(pi.startImgX, pi.startImgY, px, py, dw, dh)
						}
						pi.endImgX = px
						pi.endImgY = py
					}
				case rulerDragStart:
					if shift {
						px, py = snapRulerPoint(pi.endImgX, pi.endImgY, px, py, dw, dh)
					}
					pi.startImgX = px
					pi.startImgY = py
				case rulerDragEnd:
					if shift {
						px, py = snapRulerPoint(pi.startImgX, pi.startImgY, px, py, dw, dh)
					}
					pi.endImgX = px
					pi.endImgY = py
				}
				return true
			}

			// Hover hit-testing on measurement badge and endpoint handles
			prevHover := pi.rulerHoverHandle
			pi.rulerHoverHandle = 0
			if pi.rulerActive && pi.dispPxW > 0 && pi.dispPxH > 0 {
				if pointInRect(ev.X, ev.Y, pi.rulerPillRect) {
					pi.rulerHoverHandle = 3
				} else {
					sx, sy, ex, ey := a.rulerEndpointsOverlay(dispRect, ovTop)
					if math.Hypot(float64(ev.X-sx), float64(ev.Y-sy)) <= 11.0 {
						pi.rulerHoverHandle = 1
					} else if math.Hypot(float64(ev.X-ex), float64(ev.Y-ey)) <= 11.0 {
						pi.rulerHoverHandle = 2
					}
				}
			}
			return pi.rulerHoverHandle != prevHover

		case myui.InputPointerDown:
			a.wakeChrome()
			if ev.Button == 1 {
				// Right-click cleanly exits the active tool (clear & predictable).
				a.setPixelInspectorActive(c, false)
				return true
			}
			if ev.Button == 2 || (ev.Button == 0 && spaceHeld) {
				if !pannable {
					return true
				}
				pi.panning = true
				pi.panLastX = stageX
				pi.panLastY = stageY
				a.noteInteractiveGesture(ev.Time)
				return true
			}
			if ev.Button == 0 {
				if pi.tool == PixelToolEyedropper {
					if !a.sampleFullResPixel(asset, dispRect, stageX, stageY) {
						return false
					}
					val := formatPixelCopyValue(pi.copyFormat, pi.r8, pi.g8, pi.b8, pi.a8, pi.hasAlpha)
					pi.pendingCopyText = val
					pi.pendingCopyToast = fmt.Sprintf(tr.ToastCopiedFmt, val)
					return true
				}

				// PixelToolRuler: pill copy -> handle drag -> new measurement
				if pi.rulerActive && pointInRect(ev.X, ev.Y, pi.rulerPillRect) {
					val := formatPixelRulerCopy(pi.startImgX, pi.startImgY, pi.endImgX, pi.endImgY)
					pi.pendingCopyText = val
					pi.pendingCopyToast = fmt.Sprintf(tr.ToastCopiedFmt, val)
					return true
				}
				if pi.rulerActive && pi.dispPxW > 0 && pi.dispPxH > 0 {
					sx, sy, ex, ey := a.rulerEndpointsOverlay(dispRect, ovTop)
					if math.Hypot(float64(ev.X-sx), float64(ev.Y-sy)) <= 11.0 {
						pi.pointerDown = true
						pi.dragging = true
						pi.rulerDrag = rulerDragStart
						return true
					}
					if math.Hypot(float64(ev.X-ex), float64(ev.Y-ey)) <= 11.0 {
						pi.pointerDown = true
						pi.dragging = true
						pi.rulerDrag = rulerDragEnd
						return true
					}
				}
				if stageX < dispRect.X || stageX > dispRect.X+dispRect.W || stageY < dispRect.Y || stageY > dispRect.Y+dispRect.H {
					return false
				}
				px, py, dw, dh, ok := a.stageCoordToImagePixel(asset, dispRect, stageX, stageY)
				if !ok {
					return false
				}
				pi.dispPxW, pi.dispPxH = dw, dh
				pi.pointerDown = true
				pi.dragging = false
				pi.rulerDrag = rulerDragNew
				pi.downX = stageX
				pi.downY = stageY
				pi.startImgX = px
				pi.startImgY = py
				pi.endImgX = px
				pi.endImgY = py
				return true
			}
			return false

		case myui.InputPointerUp:
			if pi.panning {
				pi.panning = false
				a.noteInteractiveGesture(ev.Time)
				if pi.tool == PixelToolEyedropper {
					a.sampleFullResPixel(asset, st.Viewport.DisplayRect(stageW, stageH, imgW, imgH, insets), stageX, stageY)
				}
				return true
			}
			if ev.Button == 0 && pi.pointerDown {
				pi.pointerDown = false
				pi.dragging = false
				pi.rulerDrag = rulerDragNone
				return true
			}
		}
		return false
	})

	ov.Draw(func(p *myui.Painter, r myui.Rect) {
		pi.rulerPillRect = myui.Rect{}

		// 1. Ruler mode: unobstructed measurement line, orthogonal ΔX/ΔY legs, draggable endpoint handles, clickable badge.
		if pi.tool == PixelToolRuler {
			if !pi.rulerActive || pi.dispPxW <= 0 || pi.dispPxH <= 0 {
				return
			}
			osX, osY, oeX, oeY := a.rulerEndpointsOverlay(dispRect, ovTop)
			sx, sy := r.X+osX, r.Y+osY
			ex, ey := r.X+oeX, r.Y+oeY

			guideCol := myui.RGBA(255, 255, 255, 0.32)
			p.Line(sx, sy, ex, sy, 1.0, guideCol)
			p.Line(ex, sy, ex, ey, 1.0, guideCol)

			p.Line(sx, sy, ex, ey, 3.0, myui.RGBA(0, 0, 0, 0.55))
			p.Line(sx, sy, ex, ey, 1.5, ColorAccentCyan)

			for idx, pt := range [2][2]float32{{sx, sy}, {ex, ey}} {
				hot := pi.rulerHoverHandle == uint8(idx+1) ||
					(idx == 0 && pi.rulerDrag == rulerDragStart) ||
					(idx == 1 && (pi.rulerDrag == rulerDragEnd || (pi.rulerDrag == rulerDragNew && pi.dragging)))
				outerR := float32(5.0)
				innerR := float32(3.0)
				ringCol := myui.RGBA(0, 0, 0, 0.72)
				if hot {
					outerR = 7.0
					innerR = 3.5
					ringCol = ColorAccentCyan
				}
				p.Fill(myui.Rect{X: pt[0] - outerR, Y: pt[1] - outerR, W: outerR * 2, H: outerR * 2}, ringCol, outerR)
				p.Fill(myui.Rect{X: pt[0] - innerR, Y: pt[1] - innerR, W: innerR * 2, H: innerR * 2}, myui.Hex("#FFFFFF"), innerR)
			}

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
			pillW := tw + 18
			pillH := max(th+10, 26)
			mx := (sx+ex)*0.5 - pillW*0.5
			my := (sy+ey)*0.5 - pillH - 12
			if my < r.Y+8 {
				my = (sy+ey)*0.5 + 14
			}
			bottomReserve := float32(8)
			if !pi.dragging {
				bottomReserve = max(bottomReserve, (barBottom-botClip)+32+8)
			}
			mx = clamp32F(mx, r.X+8, max(r.X+r.W-pillW-8, r.X+8))
			my = clamp32F(my, r.Y+8, max(r.Y+r.H-pillH-bottomReserve, r.Y+8))
			pillRect := myui.Rect{X: mx, Y: my, W: pillW, H: pillH}
			pi.rulerPillRect = myui.Rect{X: mx - r.X, Y: my - r.Y, W: pillW, H: pillH}

			borderCol := myui.RGBA(255, 255, 255, 0.18)
			if pi.rulerHoverHandle == 3 {
				borderCol = ColorAccentCyan
			}
			p.Shadow(pillRect, RadiusControl, 0, 3, 10, 0, myui.RGBA(0, 0, 0, 0.35))
			p.Fill(pillRect, myui.RGBA(22, 22, 26, 0.90), RadiusControl)
			p.Stroke(pillRect, borderCol, RadiusControl, 1)
			p.RichText(mx+9, my+(pillH-th)*0.5, 0, span)
			return
		}

		// 2. Eyedropper mode: reusable 176x176 circular-masked texture (zero p.Clip!) + clean 2-line color card.
		if !pi.hoverValid || !pi.patchValid || pi.barHovered || pi.panning || (!ovHovered && !pi.keyNudgeActive) || pi.loupeBmp == nil {
			return
		}
		const (
			cellPx   = float32(11)
			loupeDia = float32(loupeGridN) * cellPx // 121px
			loupeRad = loupeDia * 0.5
			gapOff   = float32(20)
			capH     = float32(42)
			capGap   = float32(6)
		)

		cx := r.X + pi.cursorX
		cy := r.Y + (pi.cursorY - ovTop)

		primaryVal := formatPixelCopyValue(pi.copyFormat, pi.r8, pi.g8, pi.b8, pi.a8, pi.hasAlpha)
		metaLine := fmt.Sprintf("(%d, %d)", pi.imgX, pi.imgY)
		if pi.isHDR {
			metaLine += fmt.Sprintf("  ·  ~%.0f nits", pi.nits)
		} else if pi.hasAlpha && pi.a8 < 255 {
			metaLine += fmt.Sprintf("  ·  α %d%%", int(math.Round(float64(pi.a8)*100.0/255.0)))
		}

		valSpan := myui.Span{
			Text:     primaryVal,
			Size:     12,
			Weight:   700,
			Color:    myui.Hex("#F5F5F7"),
			Font:     FontMono,
			Features: "tnum",
		}
		metaSpan := myui.Span{
			Text:     metaLine,
			Size:     10,
			Weight:   500,
			Color:    myui.RGBA(235, 235, 240, 0.65),
			Font:     FontMono,
			Features: "tnum",
		}
		var valW, valH, metaW, metaH float32
		if pi.lastValText == primaryVal {
			valW, valH = pi.lastValW, pi.lastValH
		} else {
			valW, valH = p.MeasureText(0, valSpan)
			pi.lastValText = primaryVal
			pi.lastValW, pi.lastValH = valW, valH
		}
		if pi.lastMetaText == metaLine {
			metaW, metaH = pi.lastMetaW, pi.lastMetaH
		} else {
			metaW, metaH = p.MeasureText(0, metaSpan)
			pi.lastMetaText = metaLine
			pi.lastMetaW, pi.lastMetaH = metaW, metaH
		}
		capW := max(valW+36, metaW+36)
		if capW < 126 {
			capW = 126
		}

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
		p.Image(pi.loupeBmp, loupeRect, myui.FillBox)
		// Crisp vector center-pixel [5,5] double reticle (always inside circle, zero clip needed)
		cRect := myui.Rect{X: lx + 5*cellPx, Y: ly + 5*cellPx, W: cellPx, H: cellPx}
		p.Stroke(cRect, myui.RGBA(0, 0, 0, 0.85), 1, 2.0)
		p.Stroke(myui.Rect{X: cRect.X + 1, Y: cRect.Y + 1, W: cRect.W - 2, H: cRect.H - 2}, myui.Hex("#FFFFFF"), 0.5, 1.0)
		// Circular outer rim
		p.Stroke(loupeRect, myui.RGBA(255, 255, 255, 0.82), loupeRad, 1.5)
		p.Stroke(myui.Rect{X: lx - 1, Y: ly - 1, W: loupeDia + 2, H: loupeDia + 2}, myui.RGBA(0, 0, 0, 0.45), loupeRad+1, 1.0)

		capX := clamp32F(lx+(loupeDia-capW)*0.5, r.X+8, max(r.X+r.W-capW-8, r.X+8))
		capY := ly + loupeDia + capGap
		capRect := myui.Rect{X: capX, Y: capY, W: capW, H: capH}
		p.Shadow(capRect, RadiusControl, 0, 3, 10, 0, myui.RGBA(0, 0, 0, 0.35))
		p.Fill(capRect, myui.RGBA(22, 22, 26, 0.90), RadiusControl)
		p.Stroke(capRect, myui.RGBA(255, 255, 255, 0.16), RadiusControl, 1)

		swRect := myui.Rect{X: capX + 10, Y: capY + (capH-16)*0.5, W: 16, H: 16}
		p.Fill(swRect, myui.RGBA(pi.r8, pi.g8, pi.b8, float32(pi.a8)/255.0), 4)
		p.Stroke(swRect, myui.RGBA(255, 255, 255, 0.35), 4, 0.75)

		textX := capX + 32
		totalTextH := valH + 1 + metaH
		ty := capY + (capH-totalTextH)*0.5
		p.RichText(textX, ty, 0, valSpan)
		p.RichText(textX, ty+valH+1, 0, metaSpan)
	})

	// Compact bottom-center split toolbar ([Eyedropper | Ruler] · format/clear · Esc) rendered
	// cleanly above the bottom dock and optional filmstrip so the top bar always stays unobstructed.
	if !pi.dragging {
		myui.Row(c.Key("pixel-insp-bar-wrap")).
			Absolute().Bottom(barBottom).Left(12).Right(12).
			Justify(myui.Center).PassThrough().
			Children(func() {
				bar := myui.Row(c.Key("pixel-insp-bar")).
					Height(32).Padding(3, 5).Gap(5).
					AlignItems(myui.Center)
				a.styleAcrylicPopover(bar, RadiusContainer)
				if pi.panning {
					bar.IgnoreInput(true)
					pi.barHovered = false
				} else {
					pi.barHovered = bar.Hovered()
				}
				bar.Children(func() {
					// Split tool switcher
					track := myui.Row(c.Key("pixel-tool-switch")).
						Height(24).Padding(2).Gap(2).AlignItems(myui.Center).
						Radius(RadiusControl).Background(ColorMatteTrackBg).Border(1, ColorControlBorder)
					track.Children(func() {
						toolBtn := func(key string, ico *myui.SVG, label string, mode PixelToolMode) {
							act := pi.tool == mode
							btn := myui.Row(c.Key(key)).Height(18).Padding(0, 8).Gap(4).AlignItems(myui.Center).
								Radius(RadiusSubControl).Cursor(myui.CursorPointer).Label(label)
							if act {
								btn.Background(ColorSegmentedThumbBg)
							} else if btn.Hovered() {
								btn.Background(ColorChromeHoverBg)
							}
							fg := ColorTextMuted
							weight := 500
							if act || btn.Hovered() {
								fg = ColorTextPrimary
							}
							if act {
								weight = 600
							}
							btn.Children(func() {
								myui.Icon(c, ico).Size(11.5, 11.5).TextColor(fg).Shrink(0)
								myui.Text(c, label).FontSize(11).FontWeight(weight).TextColor(fg).NoWrap()
							})
							if btn.Clicked() {
								a.setPixelToolMode(mode)
							}
						}
						toolBtn("pixel-tool-eyedropper", IconEyedropper, tr.PixelToolEyedropper, PixelToolEyedropper)
						toolBtn("pixel-tool-ruler", IconRuler, tr.PixelToolRuler, PixelToolRuler)
					})

					pillDivider(c, 1)

					if pi.tool == PixelToolEyedropper {
						fmtTrack := myui.Row(c.Key("pixel-fmt-switch")).
							Height(24).Padding(2).Gap(1).AlignItems(myui.Center).
							Radius(RadiusControl).Background(ColorMatteTrackBg).Border(1, ColorControlBorder)
						fmtTrack.Children(func() {
							for _, f := range []PixelCopyFormat{PixelCopyHEX, PixelCopyRGB, PixelCopyHSL} {
								f := f
								act := pi.copyFormat == f
								fb := myui.Box(c.Key("pixel-fmt-"+f.Label())).
									Height(18).Padding(0, 6).Center().Radius(RadiusSubControl).
									Cursor(myui.CursorPointer).Label(f.Label())
								if act {
									fb.Background(ColorSegmentedThumbBg)
								} else if fb.Hovered() {
									fb.Background(ColorChromeHoverBg)
								}
								fg := ColorTextMuted
								if act || fb.Hovered() {
									fg = ColorTextPrimary
								}
								fb.Children(func() {
									myui.Text(c, f.Label()).FontSize(10).Font(FontMono).FontWeight(600).TextColor(fg).NoWrap()
								})
								if fb.Clicked() {
									pi.copyFormat = f
								}
							}
						})
					} else if pi.rulerActive {
						clrBtn := myui.Box(c.Key("pixel-ruler-clear")).
							Height(22).Padding(0, 8).Center().Radius(RadiusControl).
							Cursor(myui.CursorPointer).Label(tr.RulerClearBtn)
						StyleSubtleBtn(clrBtn, RadiusControl, false, clrBtn.Hovered())
						clrBtn.Children(func() {
							myui.Text(c, tr.RulerClearBtn).FontSize(11).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()
						})
						if clrBtn.Clicked() {
							pi.rulerActive = false
							pi.rulerHoverHandle = 0
						}
					} else {
						myui.Text(c, tr.RulerHint).Padding(0, 4).FontSize(10.5).TextColor(ColorTextMuted).
							SingleLine().TruncateMiddle().MaxWidth(max(stageW-260, 120))
					}

					closeBtn := myui.Box(c.Key("pixel-insp-hint-close")).
						Height(20).Padding(0, 6).Radius(4).Center().Shrink(0).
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
	} else {
		pi.barHovered = false
	}
}
