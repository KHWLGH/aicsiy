package ui

import (
	"fmt"
	"image"
	"math"
	"path/filepath"
	"sync"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/resources"

	"github.com/egoist/mygo/transfer"
	myui "github.com/egoist/mygo/ui"
)

var getBrandIconBitmap = sync.OnceValue(func() *myui.Bitmap {
	bmp, _ := myui.DecodeBitmap(resources.IconPNG)
	return bmp
})

// getWelcomeAmbientBitmap caches the serene Apple studio Welcome wash for bilinear upscaling.
var getWelcomeAmbientBitmap = sync.OnceValue(func() *myui.Bitmap {
	const w, h = 64, 40
	out := image.NewRGBA(image.Rect(0, 0, w, h))

	gaussian := func(x, y, cx, cy, sigmaX, sigmaY float64) float64 {
		dx, dy := (x-cx)/sigmaX, (y-cy)/sigmaY
		return math.Exp(-0.5 * (dx*dx + dy*dy))
	}
	bayer := [4][4]float64{
		{0, 8, 2, 10},
		{12, 4, 14, 6},
		{3, 11, 1, 9},
		{15, 7, 13, 5},
	}
	for y := 0; y < h; y++ {
		v := (float64(y) + 0.5) / h
		ny := 2*v - 1
		row := out.Pix[y*out.Stride:]
		for x := 0; x < w; x++ {
			u := (float64(x) + 0.5) / w
			nx := 2*u - 1
			dome := gaussian(u, v, 0.48, 0.36, 0.44, 0.42)
			silver := gaussian(u, v, 0.72, 0.68, 0.38, 0.42)
			vig := 1.0 - 0.18*math.Min((nx*nx+ny*ny)*0.55, 1.0)

			// Offset quantization by less than half a channel step to soften banding.
			d := (bayer[y%4][x%4] + 0.5) / 16
			o := x * 4
			row[o+0] = uint8((18+15*dome+9*silver)*vig + d)
			row[o+1] = uint8((18+17*dome+8*silver)*vig + d)
			row[o+2] = uint8((20+21*dome+12*silver)*vig + d)
			row[o+3] = 255
		}
	}
	return myui.NewBitmap(out)
})

// getDarkroomMatteBitmap caches the Bayer-dithered achromatic neutral studio darkroom wash.
var getDarkroomMatteBitmap = sync.OnceValue(func() *myui.Bitmap {
	const w, h = 64, 40
	out := image.NewRGBA(image.Rect(0, 0, w, h))

	bayer := [4][4]float64{
		{0, 8, 2, 10},
		{12, 4, 14, 6},
		{3, 11, 1, 9},
		{15, 7, 13, 5},
	}
	for y := 0; y < h; y++ {
		v := (float64(y) + 0.5) / h
		dy := (v - 0.46) / 0.52
		row := out.Pix[y*out.Stride:]
		for x := 0; x < w; x++ {
			u := (float64(x) + 0.5) / w
			dx := (u - 0.50) / 0.54
			glow := math.Exp(-0.5 * (dx*dx + dy*dy))
			d := (bayer[y%4][x%4] + 0.5) / 16
			o := x * 4
			row[o+0] = uint8(20 + 7*glow + d)
			row[o+1] = uint8(20 + 7*glow + d)
			row[o+2] = uint8(22 + 8*glow + d)
			row[o+3] = 255
		}
	}
	return myui.NewBitmap(out)
})

// WarmWelcomeBackdrop precomputes the static Welcome & Studio Matte washes during window creation.
func WarmWelcomeBackdrop() {
	_ = getWelcomeAmbientBitmap()
	_ = getDarkroomMatteBitmap()
}

// StageState stores ephemeral pointer gesture state, ambient aura cache, & post-upload pixel release.
type StageState struct {
	panning        bool
	lastX          float32
	lastY          float32
	displayedID    string
	drawnFrames    int
	lastRotation90 int
	dragOver       bool

	loadingPath  string
	loadingSince time.Time

	ambientPath      string
	ambientBmp       *myui.Bitmap
	prevAmbientBmp   *myui.Bitmap
	ambientFadeStart time.Time
	gridVals         *uiShaderValues
}

const ambientFadeDuration = 260 * time.Millisecond

func clamp01F64(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func ambientSRGBToLinear(u uint8) float64 {
	v := float64(u) / 255.0
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func ambientLinearToSRGBFloat(v float64) float64 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	if v <= 0.0031308 {
		return 12.92 * v
	}
	return 1.055*math.Pow(v, 1.0/2.4) - 0.055
}

func ambientLinearRGBToOklab(r, g, b float64) (L, A, B float64) {
	l := 0.4122214708*r + 0.5363325363*g + 0.0514459929*b
	m := 0.2119034982*r + 0.6806995451*g + 0.1073969566*b
	s := 0.0883024619*r + 0.2817188376*g + 0.6299787005*b

	l_ := math.Cbrt(math.Max(l, 0))
	m_ := math.Cbrt(math.Max(m, 0))
	s_ := math.Cbrt(math.Max(s, 0))

	return 0.2104542553*l_ + 0.7936177850*m_ - 0.0040720468*s_,
		1.9779984951*l_ - 2.4285922050*m_ + 0.4505937099*s_,
		0.0259040371*l_ + 0.7827717662*m_ - 0.8086757660*s_
}

func ambientOklabToLinearRGB(L, A, B float64) (r, g, b float64) {
	l_ := L + 0.3963377774*A + 0.2158037573*B
	m_ := L - 0.1055613458*A - 0.0638541728*B
	s_ := L - 0.0894841775*A - 1.2914855480*B

	l := l_ * l_ * l_
	m := m_ * m_ * m_
	s := s_ * s_ * s_

	r = +4.0767416621*l - 3.3077115913*m + 0.2309699292*s
	g = -1.2684380046*l + 2.6097574011*m - 0.3413193965*s
	b = -0.0041960863*l - 0.7034186147*m + 1.7076147010*s
	return r, g, b
}

// ensureAmbientAura builds and caches a smooth Oklab-clamped 32x32 atmospheric aura
// bitmap sampled in linear light from the active image's thumbnail, with 260ms crossfade tracking.
func (s *StageState) ensureAmbientAura(now time.Time, path string, thumb *image.NRGBA) *myui.Bitmap {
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

	const N = 32
	const rad = 8
	const invWin = float32(1.0 / float64(2*rad+1))
	var buf, tmp [N * N][3]float32
	var sumR, sumG, sumB float64

	const inv255 = float32(1.0 / 255.0)
	for y := 0; y < N; y++ {
		sy := tb.Min.Y + (y*th)/N
		rowOff := (sy - tb.Min.Y) * thumb.Stride
		base := y * N
		for x := 0; x < N; x++ {
			sx := tb.Min.X + (x*tw)/N
			off := rowOff + (sx-tb.Min.X)*4
			a := float32(thumb.Pix[off+3]) * inv255
			invA := 1.0 - a
			lr := float32(ambientSRGBToLinear(thumb.Pix[off+0]))*a + 0.02*invA
			lg := float32(ambientSRGBToLinear(thumb.Pix[off+1]))*a + 0.02*invA
			lb := float32(ambientSRGBToLinear(thumb.Pix[off+2]))*a + 0.02*invA
			buf[base+x] = [3]float32{lr, lg, lb}
			sumR += float64(lr)
			sumG += float64(lg)
			sumB += float64(lb)
		}
	}
	meanR := sumR / float64(N*N)
	meanG := sumG / float64(N*N)
	meanB := sumB / float64(N*N)

	// 4-pass separable O(1)-per-pixel running-sum box blur (radius = 8 on 32x32 linear grid)
	for pass := 0; pass < 4; pass++ {
		for y := 0; y < N; y++ {
			row := y * N
			var sr, sg, sb float32
			for k := -rad; k <= rad; k++ {
				c := buf[row+min(max(k, 0), N-1)]
				sr += c[0]
				sg += c[1]
				sb += c[2]
			}
			tmp[row] = [3]float32{sr * invWin, sg * invWin, sb * invWin}
			for x := 1; x < N; x++ {
				outC := buf[row+max(x-rad-1, 0)]
				inC := buf[row+min(x+rad, N-1)]
				sr += inC[0] - outC[0]
				sg += inC[1] - outC[1]
				sb += inC[2] - outC[2]
				tmp[row+x] = [3]float32{sr * invWin, sg * invWin, sb * invWin}
			}
		}
		for x := 0; x < N; x++ {
			var sr, sg, sb float32
			for k := -rad; k <= rad; k++ {
				c := tmp[min(max(k, 0), N-1)*N+x]
				sr += c[0]
				sg += c[1]
				sb += c[2]
			}
			buf[x] = [3]float32{sr * invWin, sg * invWin, sb * invWin}
			for y := 1; y < N; y++ {
				outC := tmp[max(y-rad-1, 0)*N+x]
				inC := tmp[min(y+rad, N-1)*N+x]
				sr += inC[0] - outC[0]
				sg += inC[1] - outC[1]
				sb += inC[2] - outC[2]
				buf[y*N+x] = [3]float32{sr * invWin, sg * invWin, sb * invWin}
			}
		}
	}

	bayer := [4][4]float64{
		{0, 8, 2, 10},
		{12, 4, 14, 6},
		{3, 11, 1, 9},
		{15, 7, 13, 5},
	}
	out := image.NewRGBA(image.Rect(0, 0, N, N))
	for y := 0; y < N; y++ {
		ny := (float64(y)+0.5)/float64(N)*2.0 - 1.0
		ny2 := ny * ny
		base := y * N
		row := out.Pix[y*out.Stride:]
		for x := 0; x < N; x++ {
			nx := (float64(x)+0.5)/float64(N)*2.0 - 1.0
			c := buf[base+x]
			// Cohesive whole-window blend: 72% wide diffused local + 28% global scene mean
			lr := float64(c[0])*0.72 + meanR*0.28
			lg := float64(c[1])*0.72 + meanG*0.28
			lb := float64(c[2])*0.72 + meanB*0.28

			L, a, b := ambientLinearRGBToOklab(lr, lg, lb)
			C := math.Hypot(a, b)
			oliveW := 0.0
			theta := math.Atan2(b, a)
			if theta >= 1.08 && theta <= 2.52 {
				oliveW = math.Max(0.0, math.Cos((theta-1.80)*2.2))
			}
			lOut := 0.205 + 0.090*math.Pow(clamp01F64(L), 0.85)
			lOut *= 1.0 - 0.13*math.Min((nx*nx+ny2)*0.55, 1.0)

			maxC := lOut * 0.165 * (1.0 - 0.22*oliveW)
			var aOut, bOut float64
			if C > 1e-6 && maxC > 1e-6 {
				cOut := maxC * math.Tanh(C*1.25/maxC)
				scale := cOut / C
				aOut = a * scale
				bOut = b * scale
			}

			or, og, ob := ambientOklabToLinearRGB(lOut, aOut, bOut)
			grayLin := lOut * lOut * lOut
			minLin := grayLin * 0.32
			minCh := math.Min(or, math.Min(og, ob))
			if minCh < minLin && grayLin > minCh {
				k := (grayLin - minLin) / (grayLin - minCh)
				or = grayLin + (or-grayLin)*k
				og = grayLin + (og-grayLin)*k
				ob = grayLin + (ob-grayLin)*k
			}
			d := (bayer[y%4][x%4] + 0.5) / 16.0
			r8 := clamp01F64((ambientLinearToSRGBFloat(or)*255.0 + d) / 255.0)
			g8 := clamp01F64((ambientLinearToSRGBFloat(og)*255.0 + d) / 255.0)
			b8 := clamp01F64((ambientLinearToSRGBFloat(ob)*255.0 + d) / 255.0)

			po := x * 4
			row[po+0] = uint8(r8 * 255.0)
			row[po+1] = uint8(g8 * 255.0)
			row[po+2] = uint8(b8 * 255.0)
			row[po+3] = 255
		}
	}

	bmp := myui.NewBitmap(out)
	if s.ambientBmp != nil && s.ambientPath != "" && s.ambientPath != path {
		s.prevAmbientBmp = s.ambientBmp
		s.ambientFadeStart = now
	} else if s.ambientBmp == nil {
		s.prevAmbientBmp = nil
		s.ambientFadeStart = time.Time{}
	}
	s.ambientPath = path
	s.ambientBmp = bmp
	return s.ambientBmp
}

func (s *StageState) drawAmbientWithCrossfade(p *myui.Painter, r myui.Rect, curBmp *myui.Bitmap) {
	if curBmp == nil {
		return
	}
	if s.prevAmbientBmp != nil && s.prevAmbientBmp != curBmp && !s.ambientFadeStart.IsZero() {
		elapsed := p.Now().Sub(s.ambientFadeStart)
		if elapsed < 0 {
			elapsed = 0
		}
		if elapsed < ambientFadeDuration {
			t := clamp01F64(float64(elapsed) / float64(ambientFadeDuration))
			inv := 1.0 - t
			ease := float32(1.0 - inv*inv*inv)
			p.Image(s.prevAmbientBmp, r, myui.FillBox)
			if ease > 0.001 {
				p.ImageRegion(curBmp, myui.Rect{}, r, myui.ImageOptions{
					Tint: myui.RGBA(255, 255, 255, ease),
				})
			}
			p.AnimationFrame()
			return
		}
		s.prevAmbientBmp = nil
	}
	p.Image(curBmp, r, myui.FillBox)
}

func (a *AppUI) drawStageBackdropForm(p *myui.Painter, r myui.Rect, asset *decoder.Asset) {
	if a.hasOSMaterial || a.pureCanvasOpaque {
		return
	}
	switch a.State.BgStyle {
	case app.BgAmbient:
		if a.State.HasImage() {
			now := p.Now()
			// 1. Active image's own thumbnail (zero I/O)
			if asset != nil && asset.Thumb != nil {
				if aura := a.stage.ensureAmbientAura(now, asset.Path, asset.Thumb); aura != nil {
					a.stage.drawAmbientWithCrossfade(p, r, aura)
					return
				}
			}
			// 2. Filmstrip thumbnail for the newly selected image if already cached (instant color transition!)
			if cur := a.State.Playlist.Current(); cur != "" && a.thumbStore != nil {
				if thumb := a.thumbStore.Image(cur); thumb != nil {
					if aura := a.stage.ensureAmbientAura(now, cur, thumb); aura != nil {
						a.stage.drawAmbientWithCrossfade(p, r, aura)
						return
					}
				}
			}
			// 3. Hold previous photo's ambient aura while the next photo decodes — never flash Welcome backdrop!
			if a.stage.ambientBmp != nil {
				a.stage.drawAmbientWithCrossfade(p, r, a.stage.ambientBmp)
				return
			}
			// 4. First photo still decoding on direct open: calm neutral darkroom base
			p.Fill(r, ColorAmbientBaseBg, 0)
			return
		}
		// Release the cached photo aura when returning to the Welcome screen.
		a.stage.ambientPath = ""
		a.stage.ambientBmp = nil
		a.stage.prevAmbientBmp = nil
		a.stage.ambientFadeStart = time.Time{}
		p.Image(getWelcomeAmbientBitmap(), r, myui.FillBox)
		return
	case app.BgDarkroom:
		p.Image(getDarkroomMatteBitmap(), r, myui.FillBox)
	}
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
func (a *AppUI) buildStage(c *myui.Context, stageW, stageH float32) (imgW, imgH float32, insets app.SafeInsets, topHovered, chromeHovered, roaming bool) {
	st := a.State
	st.StageW = stageW
	st.StageH = stageH
	insets = st.ActiveInsets()

	entryState, asset, loadErr := st.CurrentAsset()
	if asset != nil {
		imgW, imgH = a.displayedBaseSize(float32(asset.Width), float32(asset.Height))
		if canSeedFilmstripThumb(asset) && a.thumbStore != nil {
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
			a.wakeChrome()
			if ev.Scale > 0 {
				st.Viewport.ZoomAt(ev.X, ev.Y, stageW, stageH, imgW, imgH, ev.Scale, insets)
			}
			return true
		case myui.InputScroll:
			a.wakeChrome()
			ev = a.normalizeScroll(ev)
			ctrlHeld := ev.Mods&myui.Cmd != 0 || ev.Mods&myui.Ctrl != 0
			altHeld := ev.Mods&myui.Alt != 0
			// In Fit-Width long-image reading mode, plain mouse wheel scrolls smoothly vertically down the page!
			if !ctrlHeld && !altHeld && st.Viewport.FitWidthMode && st.Mode == app.ModeInspect {
				dy := -ev.DY
				if !ev.Precise {
					dy *= 48
				}
				st.Viewport.Pan(-ev.DX, dy, stageW, stageH, imgW, imgH, insets)
				return true
			}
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
			// Touchpad two-finger scroll: pans when zoomed; in Fit it never zooms (pinch to zoom).
			if st.Viewport.FitMode {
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
		// 1. Canvas surface (+ corner minimap when zoomed)
		minimapHovered := a.buildCanvasSurface(c, stageW, stageH, imgW, imgH, insets, entryState, asset, loadErr, roaming)

		// 2. Top floating chrome (unified filename+gallery pill + action pill + drag strip)
		var topPillHovered bool
		topHovered, topPillHovered = a.buildTopBar(c, stageW, imgW, imgH, insets)

		// 2b. Slideshow HUD (top-center)
		slideshowHovered := a.buildSlideshowHUD(c, stageW)

		// 3. Bottom floating folder thumbnail filmstrip (when >1 image in Inspect mode and ShowFilmstrip enabled)
		filmstripHovered := a.buildFilmstrip(c, stageW, imgW, imgH, insets)

		// 4. Bottom dock (Inspect slim pill + horizontal sibling anim/page micro-capsule, Quick Edit dock, Annotate dock, or Pure Canvas exit)
		pureBottomHot := false
		if st.PureCanvas {
			if px, py, ok := stage.PointerPosition(); ok {
				if py >= stageH-76 {
					pureBottomHot = true
				}
				if py <= 54 && px >= stageW-168 {
					topHovered = true
				}
			}
		}
		dockHovered := a.buildBottomDock(c, stageW, stageH, imgW, imgH, insets, asset, pureBottomHot)
		chromeHovered = topPillHovered || slideshowHovered || filmstripHovered || dockHovered || minimapHovered
	})

	// 6. Right-click Liquid Glass Context Menu anchored anywhere on the stage
	a.buildStageContextMenu(c, stage, stageW, stageH, imgW, imgH, insets)

	// After at least 1 painted frame of a static raster-only bitmap, release CPU pixel buffers cleanly on main thread.
	// Hybrid SVG assets retain their fallback bitmap until needed for Quick Edit shader grading or >4096px zoom.
	if asset != nil && asset.Bitmap != nil && asset.SVG == nil {
		if a.stage.drawnFrames >= 1 {
			asset.MarkDisplayed()
		}
		a.stage.drawnFrames++
	}

	return imgW, imgH, insets, topHovered, chromeHovered, roaming
}

func (a *AppUI) buildCanvasSurface(
	c *myui.Context,
	stageW, stageH, imgW, imgH float32,
	insets app.SafeInsets,
	entryState cache.EntryState,
	asset *decoder.Asset,
	loadErr error,
	roaming bool,
) bool {
	st := a.State
	if !st.HasImage() {
		a.buildEmptyState(c)
		return false
	}

	if asset == nil && (entryState == cache.StateLoading || entryState == cache.StateEmpty) {
		curPath := st.Playlist.Current()
		if curPath != a.stage.loadingPath {
			a.stage.loadingPath = curPath
			a.stage.loadingSince = time.Now()
		}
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
					return false
				}
			}
		}
		// 2. Suppress spinner flash for fast (<90ms) cold decodes so switching feels seamless.
		if time.Since(a.stage.loadingSince) < 90*time.Millisecond {
			myui.Box(c.Key("stage-loading-quiet")).Absolute().Fill().DragWindow().Draw(func(p *myui.Painter, _ myui.Rect) {
				p.After(95 * time.Millisecond)
			})
			return false
		}
		myui.Column(c.Key("stage-loading")).Fill().Center().Gap(10).DragWindow().Children(func() {
			myui.Spinner(c)
			myui.Text(c, a.tr().DecodingImage).FontSize(12.5).TextColor(ColorTextSecondary)
		})
		return false
	}
	a.stage.loadingPath = ""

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
		return false
	}

	if !st.Viewport.FitMode && !a.stage.panning && !a.zoom.scrubbing && !a.zoom.dialDragging && stageW > 0 && stageH > 0 && imgW > 0 && imgH > 0 {
		st.Viewport.ClampPan(stageW, stageH, imgW, imgH, insets)
	}
	dispRect := st.Viewport.DisplayRect(stageW, stageH, imgW, imgH, insets)

	// Interactive full-stage viewport canvas (supports zoom & pan across Inspect, QuickEdit, and Annotate!)
	canvas := myui.Box(c.Key("stage-canvas")).Absolute().Fill()
	spaceHeld := c.KeyDown(myui.KeySpace) && !a.annotateUI.EditingText && !c.FocusTakesText()
	pannable := st.Viewport.IsRoaming(stageW, stageH, imgW, imgH, insets) || st.Viewport.FitWidthMode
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
			if ev.Scale > 0 {
				st.Viewport.ZoomAt(ev.X, ev.Y, stageW, stageH, imgW, imgH, ev.Scale, insets)
			}
			return true
		case myui.InputScroll:
			a.wakeChrome()
			ev = a.normalizeScroll(ev)
			ctrlHeld := ev.Mods&myui.Cmd != 0 || ev.Mods&myui.Ctrl != 0
			altHeld := ev.Mods&myui.Alt != 0
			// In Fit-Width long-image reading mode, plain mouse wheel scrolls smoothly vertically down the page!
			if !ctrlHeld && !altHeld && st.Viewport.FitWidthMode && st.Mode == app.ModeInspect {
				dy := -ev.DY
				if !ev.Precise {
					dy *= 48
				}
				st.Viewport.Pan(-ev.DX, dy, stageW, stageH, imgW, imgH, insets)
				return true
			}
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
			// Intentional horizontal two-finger touchpad swipe in Fit Inspect mode navigates Prev/Next image,
			// while vertical touchpad scroll in Fit stays safely inert (pinch zooms).
			if st.Mode == app.ModeInspect && math.Abs(float64(ev.DX)) > math.Abs(float64(ev.DY))*1.4 && ev.DX != 0 {
				steps := a.touchpad.stageSwipe.Steps(ev, ev.DX, 85)
				for ; steps > 0; steps-- {
					st.NextImage()
				}
				for ; steps < 0; steps++ {
					st.PrevImage()
				}
			}
			return true // touchpad two-finger scroll never zooms in Fit (pinch zooms)
		case myui.InputPointerDown:
			a.wakeChrome()
			if ev.Button == 0 && ev.Clicks >= 2 && (st.Mode == app.ModeInspect || st.Mode == app.ModeAnnotate) {
				a.stage.panning = false
				st.Viewport.ToggleFitOrActual(ev.X, ev.Y, stageW, stageH, imgW, imgH, insets)
				return true
			}
			if (ev.Button == 0 && pannable && (st.Mode == app.ModeInspect || spaceHeld || st.Mode == app.ModeAnnotate)) || ev.Button == 2 {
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
		dpiScale := max(p.Scale(), 1.0)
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
		snapDst := shouldSnapStageDst(a.stage.panning, a.zoom.scrubbing, a.zoom.dialDragging, dst, dpiScale, st.Viewport, imgW, imgH)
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

		if !roaming && !st.PureCanvas {
			p.Shadow(dst, 1, 0, 6, 22, 0, ColorPhotoShadow)
		}

		if showAlphaGrid {
			a.drawInBoundsAlphaGrid(p, dst)
		}

		frameRim := myui.RGBA(255, 255, 255, 0.045)
		if st.Settings.IncreaseContrast {
			frameRim = myui.RGBA(255, 255, 255, 0.09)
		}

		drawContent := func() {
			showClip := st.Mode == app.ModeQuickEdit && a.grader != nil && a.grader.ShowClip
			// For unmodified SVGs in Inspect/Annotate within MyGo's 4096px vector atlas cap,
			// render true resolution-independent vector geometry; otherwise grade/render via GPU Bitmap!
			if asset.SVG != nil && !a.Recipe.IsModified() && !showClip && st.Viewport.Rotation90 == 0 && !st.Viewport.FlipH && !st.Viewport.FlipV && (dst.W*dpiScale > 4080 || dst.H*dpiScale > 4080) {
				used := false
				p.Clip(dst, 0, func() {
					used = asset.DrawVectorRegion(p, dst, r, func() {
						if st.Host != nil {
							st.Host.Update(func() {})
						}
					})
				})
				if used {
					if !roaming && !st.PureCanvas {
						p.Stroke(dst, frameRim, 0, 1)
					}
					return
				}
			}
			// For tall/wide oversized raster images (e.g. long screenshots / comics >12288px), stream crisp 1024px
			// full-resolution tiles for the visible viewport once zoomed past the capped overview texture (including 90° rotate & flip!).
			if asset.HasRasterTiles() && !a.Recipe.IsModified() && !showClip && !st.Viewport.Pixelated && asset.Bitmap != nil {
				bw, bh := asset.Bitmap.Size()
				rotSwap := st.Viewport.Rotation90 == 90 || st.Viewport.Rotation90 == 270
				if rotSwap {
					bw, bh = bh, bw
				}
				if dst.W*dpiScale > float32(bw)*1.02 || dst.H*dpiScale > float32(bh)*1.02 {
					used := false
					p.Clip(dst, 0, func() {
						used = asset.DrawRasterRegionTransformed(p, dst, r, st.Viewport.Rotation90, st.Viewport.FlipH, st.Viewport.FlipV)
					})
					if used {
						if !roaming && !st.PureCanvas {
							p.Stroke(dst, frameRim, 0, 1)
						}
						return
					}
				}
			}
			preferLiveVectorSVG := asset.SVG != nil &&
				st.Mode != app.ModeQuickEdit &&
				!a.Recipe.IsModified() &&
				dst.W*dpiScale <= 4080 &&
				dst.H*dpiScale <= 4080

			if !preferLiveVectorSVG && a.drawImageHook != nil && (asset.Bitmap != nil || (asset.AnimDecoder != nil && (a.isEditingMode() || a.Recipe.IsModified()))) {
				if asset.Bitmap == nil && asset.AnimDecoder != nil {
					var pos time.Duration
					if asset.Player != nil {
						pos = asset.Player.Position()
					}
					if snapBmp := asset.EnsureAnimStaticBitmap(pos); snapBmp != nil {
						tmpAsset := &decoder.Asset{
							Path:     asset.Path,
							Format:   asset.Format,
							Width:    asset.Width,
							Height:   asset.Height,
							HasAlpha: asset.HasAlpha,
							Bitmap:   snapBmp,
						}
						a.drawImageHook(p, r, dst, tmpAsset)
						if !roaming && !st.PureCanvas {
							p.Stroke(dst, frameRim, 0, 1)
						}
						return
					}
				}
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
				if asset.SVG != nil && unrotW*dpiScale <= 4080 && unrotH*dpiScale <= 4080 {
					p.Image(asset.SVG, unrotRect, myui.FillBox)
				} else if asset.Bitmap != nil {
					p.Image(asset.Bitmap, unrotRect, myui.FillBox)
				} else if asset.SVG != nil {
					p.Image(asset.SVG, unrotRect, myui.FillBox)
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
				p.Stroke(dst, frameRim, 0, 1)
			}
		}

		drawContent()
	})

	if asset.AnimDecoder != nil && !a.isEditingMode() && !a.Recipe.IsModified() {
		if player := asset.EnsurePlayer(); player != nil {
			canvas.Children(func() {
				unrotW, unrotH := dispRect.W, dispRect.H
				if st.Viewport.Rotation90 == 90 || st.Viewport.Rotation90 == 270 {
					unrotW, unrotH = dispRect.H, dispRect.W
				}
				cx := dispRect.X + dispRect.W/2
				cy := dispRect.Y + dispRect.H/2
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
		}
	}

	if a.buildStageOverlay != nil {
		a.buildStageOverlay(c, stageW, stageH, dispRect, asset)
	}

	return a.buildZoomMinimap(c, stageW, stageH, imgW, imgH, insets, dispRect, asset)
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

func (a *AppUI) buildEmptyState(c *myui.Context) {
	st := a.State
	tr := a.tr()

	compact := st.StageW < 520
	pillH := float32(42) // shared diameter for both the hero capsule and the 2 circular icon buttons
	outerPad := float32(6)
	innerGap := float32(6)
	heroMinW := float32(180)
	heroPadX := float32(28)
	heroIco := float32(18)
	heroFont := float32(14.5)
	circleIco := float32(17)

	if compact {
		pillH = 36
		outerPad = 5
		innerGap = 5
		heroMinW = 136
		heroPadX = 20
		heroIco = 16
		heroFont = 13.5
		circleIco = 15
	}

	barH := pillH + outerPad*2
	barRadius := barH * 0.5
	pillRadius := pillH * 0.5
	useTextShadow := !st.Settings.ReduceTransparency

	// Asymmetric Centered Nested-Capsule Welcome Bar:
	// [       🖼 打开图片       ]  ( 📁 )  ( 📋 )
	empty := myui.Column(c.Key("empty-darkroom")).
		Fill().Center().Padding(44, 24, 32, 24).
		DragWindow()

	empty.Children(func() {
		bar := myui.Row(c.Key("welcome-glass-actions")).
			Height(barH).
			Padding(outerPad).
			Gap(innerGap).
			AlignItems(myui.Center).
			Justify(myui.Center).
			Transition(myui.ElementTransition{
				Duration: 150 * time.Millisecond,
				Enter:    &myui.Motion{Y: 8},
			})
		a.styleStagePill(bar, barRadius, false, false, false)
		if !st.Settings.ReduceTransparency && (st.BgStyle == app.BgAmbient || st.BgStyle == app.BgDarkroom) {
			bar.Shadow(0, 10, 32, 0, myui.RGBA(0, 0, 0, 0.22))
		}

		bar.Children(func() {
			// 1. Primary Hero Nested Capsule: 打开图片
			hero := myui.Row(c.Key("welcome-open-btn")).
				Height(pillH).
				MinWidth(heroMinW).
				Padding(0, heroPadX).
				Gap(9).
				AlignItems(myui.Center).
				Justify(myui.Center).
				Shrink(0).
				Radius(pillRadius).
				Transition(myui.ElementTransition{Duration: 120 * time.Millisecond, Colors: true}).
				Cursor(myui.CursorPointer).
				Tooltip(a.tipSC(tr.OpenImageAction+" ("+cmdKeySymbol()+"O)", app.ShortcutOpenImage)).
				Label(tr.WelcomeOpenBtn)

			heroHov := hero.Hovered()
			heroBg := myui.RGBA(56, 189, 248, 0.18)
			heroBorderAlpha := float32(0.28)
			heroIcoCol := ColorAccentBright
			heroTxtCol := ColorTextPrimary
			if st.Settings.ReduceTransparency {
				heroBg = myui.Hex("#1A3548")
				heroBorderAlpha = 0.42
			}
			if heroHov {
				if st.Settings.ReduceTransparency {
					heroBg = myui.Hex("#224861")
				} else {
					heroBg = myui.RGBA(56, 189, 248, 0.26)
				}
				heroBorderAlpha = 0.48
				heroIcoCol = myui.Hex("#E0F2FE")
				heroTxtCol = myui.Hex("#FFFFFF")
			}
			if st.Settings.IncreaseContrast {
				heroBorderAlpha += 0.24
			}
			hero.Background(heroBg).Border(1, myui.RGBA(125, 211, 252, heroBorderAlpha))
			hero.Children(func() {
				myui.Icon(c, IconImageFrame).Size(heroIco, heroIco).TextColor(heroIcoCol).Shrink(0)
				txt := myui.Text(c, tr.WelcomeOpenBtn).
					FontSize(heroFont).
					FontWeight(600).
					TextColor(heroTxtCol).
					NoWrap().
					Shrink(0)
				if useTextShadow {
					txt.TextShadow(0, 1, 5, myui.RGBA(0, 0, 0, 0.34))
				}
			})
			if hero.Clicked() {
				a.openFilePicker()
			}

			// 2. Secondary Circular Nested Capsules (icon-only, exact same diameter pillH)
			circleBtn := func(key string, ico *myui.SVG, label, tip string, onClick func()) {
				btn := myui.Box(c.Key(key)).
					Size(pillH, pillH).
					Center().
					Shrink(0).
					Radius(pillRadius).
					Transition(myui.ElementTransition{Duration: 120 * time.Millisecond, Colors: true}).
					Cursor(myui.CursorPointer).
					Tooltip(tip).
					Label(label)

				hov := btn.Hovered()
				bg := myui.RGBA(255, 255, 255, 0.075)
				if st.Settings.ReduceTransparency {
					bg = myui.Hex("#2A2A2E")
				}
				icoCol := ColorTextSecondary
				if st.Settings.IncreaseContrast {
					btn.Border(1, myui.RGBA(255, 255, 255, 0.28))
					icoCol = ColorTextPrimary
				}
				if hov {
					if st.Settings.ReduceTransparency {
						bg = myui.Hex("#35353A")
					} else {
						bg = myui.RGBA(255, 255, 255, 0.15)
					}
					icoCol = ColorAccentBright
				}
				btn.Background(bg)

				btn.Children(func() {
					myui.Icon(c, ico).Size(circleIco, circleIco).TextColor(icoCol).Shrink(0)
				})

				if btn.Clicked() && onClick != nil {
					onClick()
				}
			}

			circleBtn("welcome-folder-btn", IconFolder, tr.OpenFolderBtn, tr.OpenFolderBtn, func() {
				a.openFolderPicker()
			})
			circleBtn("welcome-paste-btn", IconPaste, tr.PasteBtn, a.tipSC(tr.PasteTip, app.ShortcutPasteImage), func() {
				a.pasteFromClipboard(c)
			})
		})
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
