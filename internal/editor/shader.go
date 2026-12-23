package editor

import (
	"image"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"aicsiy/internal/decoder"
	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
)

var (
	presentShaderOnce     sync.Once
	presentShaderReady    atomic.Bool
	hdrPresentShaderOnce  sync.Once
	hdrPresentShaderReady atomic.Bool
	gradeShaderOnce       sync.Once
	gradeShaderReady      atomic.Bool

	warmupDummyOnce sync.Once
	warmupDummyBmp  *ui.Bitmap
)

// PresentShaderReady reports whether the lightweight viewer presentation shader is compiled.
func PresentShaderReady() bool {
	return presentShaderReady.Load()
}

// PrecompilePresentShader compiles the ultra-lean viewer presentation shader (9-tap Catmull-Rom +
// 16-tap Lanczos-3) at startup so Inspect viewing achieves instant GPU JIT with zero
// multi-second uber-shader driver compile stalls.
func PrecompilePresentShader() {
	ensurePresentShader()
}

// HDRPresentShaderReady reports whether the lean HDR viewer shader AST/HLSL precompilation has finished.
func HDRPresentShaderReady() bool {
	return hdrPresentShaderReady.Load()
}

// PrecompileHDRPresentShader compiles the lightweight HDR presentation shader off the UI thread
// so opening HDR photos (EXR / PQ / HLG / GainMap) never blocks waiting for the full grading uber-shader.
func PrecompileHDRPresentShader() {
	ensureHDRPresentShader()
}

// GradeShaderReady reports whether the grading shader AST/HLSL precompilation has finished.
func GradeShaderReady() bool {
	return gradeShaderReady.Load()
}

// PrecompileShaders compiles the Kage grading AST/HLSL off the main startup path.
func PrecompileShaders() {
	ensureGradeShader()
}

type presentUniforms struct {
	rotSteps   float32
	flipH      float32
	flipV      float32
	cropOrigin [2]float32
	cropSize   [2]float32
	pixelated  float32
	hqResample float32
}

type hdrPresentUniforms struct {
	hdrInput        float32
	cicpPrimaries   float32
	cicpTransfer    float32
	hasGainMap      float32
	gmBasePrimaries float32
	gmPrimaries     float32
	gmMin           [3]float32
	gmMax           [3]float32
	gmGammaInv      [3]float32
	gmBaseOff       [3]float32
	gmAltOff        [3]float32
	rotSteps        float32
	flipH           float32
	flipV           float32
	cropOrigin      [2]float32
	cropSize        [2]float32
	pixelated       float32
	hqResample      float32
	sdrWhiteNits    float32
}

type gradeUniforms struct {
	hdrInput        float32
	cicpPrimaries   float32
	cicpTransfer    float32
	hasGainMap      float32
	gmBasePrimaries float32
	gmPrimaries     float32
	gmMin           [3]float32
	gmMax           [3]float32
	gmGammaInv      [3]float32
	gmBaseOff       [3]float32
	gmAltOff        [3]float32
	exposure        float32
	contrast        float32
	highlights      float32
	shadows         float32
	whites          float32
	blacks          float32
	warmth          float32
	tint            float32
	vibrance        float32
	saturation      float32
	clarity         float32
	dehaze          float32
	sharpness       float32
	vignette        float32
	hasCurve        float32
	hasHSL          float32
	hsl             [6][3]float32
	skipColorGrade  float32
	hasHomog        float32
	homog0          [3]float32
	homog1          [3]float32
	homog2          [3]float32
	rotSteps        float32
	flipH           float32
	flipV           float32
	cropOrigin      [2]float32
	cropSize        [2]float32
	pixelated       float32
	hqResample      float32
	showOriginal    float32
	splitCompare    float32
	splitPos        float32
	showClipping    float32
	sdrWhiteNits    float32
	srcScale        float32
}

// GPUGrader holds pre-allocated zero-allocation uniform Values and a cached 256x1 Curve LUT texture.
type GPUGrader struct {
	FloatMode          int
	HDRInput           bool
	CICPPrimaries      uint16
	CICPTransfer       uint16
	GainMap            *decoder.GainMapSpec
	SDRFallbackBmp     *ui.Bitmap   // Optional tone-mapped SDR bitmap used for zero-freeze Frame-1 display while HDR shader compiles
	SoftwarePreviewSrc *image.NRGBA // Optional small preview for non-accelerated (WARP/RDP/VM) CPU grading fallback
	presentVals        *shaderVals
	hdrPresentVals     *shaderVals
	vals               *shaderVals
	ShowClip           bool // Toggled via J shortcut or Histogram clipping indicators
	FastResample       bool // When true (and not pixelated), uses 1-tap hardware bilinear for interactive gestures
	curveBmp           *ui.Bitmap
	curveValid         bool
	lastMaster         CurveChannel
	lastR              CurveChannel
	lastG              CurveChannel
	lastB              CurveChannel
	swCacheSrc         *image.NRGBA
	swCacheRecipe      Recipe
	swCacheCrop        CropRect
	swCacheRot         int
	swCacheFlipH       bool
	swCacheFlipV       bool
	swCacheBmp         *ui.Bitmap
	drewFallback       atomic.Bool
	shaderWarmed       atomic.Bool
}

// ConsumeBilinearFallback reports (and clears) whether Frame 1 had to fall back to hardware bilinear
// while grade.kage was still compiling asynchronously, so the UI can trigger an immediate crisp repaint.
func (g *GPUGrader) ConsumeBilinearFallback() bool {
	if g == nil {
		return false
	}
	return g.drewFallback.Swap(false)
}

// NewGPUGrader creates a reusable GPU shader uniform buffer (lazily initialized on first shader draw).
func NewGPUGrader() *GPUGrader {
	return &GPUGrader{}
}

// SetFastResample switches non-pixelated shader resampling between 1-tap hardware bilinear
// (fast=true, for interactive pan/zoom/resize/slider drags) and high-quality Catmull-Rom/Lanczos
// (fast=false, default).
func (g *GPUGrader) SetFastResample(fast bool) {
	if g != nil {
		g.FastResample = fast
	}
}

func (g *GPUGrader) hqResampleEnabled(pixelated bool) bool {
	if g == nil {
		return true
	}
	return pixelated || !g.FastResample
}

type disposableBitmap interface {
	Dispose()
}

// ClearAssetRefs releases all references to the previously displayed asset's bitmaps,
// gain map, and software-grading cache so evicted or closed assets can be reclaimed immediately.
func (g *GPUGrader) ClearAssetRefs() {
	if g == nil {
		return
	}
	g.SDRFallbackBmp = nil
	g.SoftwarePreviewSrc = nil
	g.GainMap = nil
	g.swCacheSrc = nil
	if g.swCacheBmp != nil {
		if d, ok := any(g.swCacheBmp).(disposableBitmap); ok {
			d.Dispose()
		}
		g.swCacheBmp = nil
	}
}

func (g *GPUGrader) computePresentUniforms(
	bmp *ui.Bitmap,
	rotation90 int,
	flipH, flipV bool,
	pixelated bool,
	hqResample bool,
	crop CropRect,
) (presentUniforms, [4]*ui.Bitmap) {
	rot := ((rotation90 % 360) + 360) % 360
	crop.Clamp()
	u := presentUniforms{
		rotSteps:   float32((rot / 90) % 4),
		cropOrigin: [2]float32{float32(crop.Left), float32(crop.Top)},
		cropSize:   [2]float32{float32(crop.Width()), float32(crop.Height())},
	}
	if flipH {
		u.flipH = 1
	}
	if flipV {
		u.flipV = 1
	}
	if pixelated {
		u.pixelated = 1
	}
	if hqResample {
		u.hqResample = 1
	}
	return u, [4]*ui.Bitmap{bmp}
}

func (g *GPUGrader) computeHDRPresentUniforms(
	bmp *ui.Bitmap,
	rotation90 int,
	flipH, flipV bool,
	pixelated bool,
	hqResample bool,
	crop CropRect,
) (hdrPresentUniforms, [4]*ui.Bitmap) {
	rot := ((rotation90 % 360) + 360) % 360
	crop.Clamp()
	hdrFlag := float32(0)
	if g.HDRInput {
		hdrFlag = 1
	}
	u := hdrPresentUniforms{
		hdrInput:      max(hdrFlag, float32(g.FloatMode)),
		cicpPrimaries: float32(g.CICPPrimaries),
		cicpTransfer:  float32(g.CICPTransfer),
		rotSteps:      float32((rot / 90) % 4),
		cropOrigin:    [2]float32{float32(crop.Left), float32(crop.Top)},
		cropSize:      [2]float32{float32(crop.Width()), float32(crop.Height())},
		sdrWhiteNits:  radiance.DisplaySDRWhiteNits(),
	}
	if flipH {
		u.flipH = 1
	}
	if flipV {
		u.flipV = 1
	}
	if pixelated {
		u.pixelated = 1
	}
	if hqResample {
		u.hqResample = 1
	}
	var gainBmp *ui.Bitmap
	if g.GainMap != nil && g.GainMap.Bitmap != nil {
		u.hasGainMap = 1
		gainBmp = g.GainMap.Bitmap
		u.gmBasePrimaries = float32(g.GainMap.BasePrimaries)
		u.gmPrimaries = float32(g.GainMap.MathPrimaries)
		u.gmMin = g.GainMap.Min
		u.gmMax = g.GainMap.Max
		u.gmGammaInv = g.GainMap.GammaInv
		u.gmBaseOff = g.GainMap.BaseOffset
		u.gmAltOff = g.GainMap.AltOffset
	}
	return u, [4]*ui.Bitmap{bmp, gainBmp}
}

func (g *GPUGrader) computeGradeUniforms(
	bmp *ui.Bitmap,
	rawW, rawH int,
	recipe Recipe,
	rotation90 int,
	pixelated bool,
	showOriginal bool,
	crop CropRect,
	hqResample float32,
) (gradeUniforms, [4]*ui.Bitmap) {
	rot := ((rotation90 % 360) + 360) % 360
	ow, oh := float64(max(rawW, 1)), float64(max(rawH, 1))
	if rot == 90 || rot == 270 {
		ow, oh = oh, ow
	}
	fullAspect := ow / oh
	crop.Clamp()

	hasColor := !showOriginal && recipe.HasColorEdits()
	hasWarp := !(showOriginal && crop.IsFull()) &&
		(math.Abs(recipe.StraightenDeg) > 0.005 || recipe.HasPerspectiveEdits())

	h0, h1, h2, _ := BuildUVHomography(recipe.StraightenDeg, recipe.PerspectiveV, recipe.PerspectiveH, fullAspect)

	gradeRecipe := recipe
	if g.HDRInput || g.FloatMode == 2 || g.FloatMode == 3 {
		gradeRecipe.Exposure = 0
	}
	hdrFlag := float32(0)
	if g.HDRInput {
		hdrFlag = 1
	}
	srcScale := float32(1.0)
	if bmp != nil {
		if bw, _ := bmp.Size(); bw > 0 && rawW > bw {
			srcScale = float32(rawW) / float32(bw)
		}
	}

	u := gradeUniforms{
		hdrInput:      max(hdrFlag, float32(g.FloatMode)),
		cicpPrimaries: float32(g.CICPPrimaries),
		cicpTransfer:  float32(g.CICPTransfer),
		exposure:      float32(recipe.Exposure),
		contrast:      float32(recipe.Contrast),
		highlights:    float32(recipe.Highlights),
		shadows:       float32(recipe.Shadows),
		whites:        float32(recipe.Whites),
		blacks:        float32(recipe.Blacks),
		warmth:        float32(recipe.Warmth),
		tint:          float32(recipe.Tint),
		vibrance:      float32(recipe.Vibrance),
		saturation:    float32(recipe.Saturation),
		clarity:       float32(recipe.Clarity),
		dehaze:        float32(recipe.Dehaze),
		sharpness:     float32(recipe.Sharpness),
		vignette:      float32(recipe.Vignette),
		homog0:        [3]float32{float32(h0[0]), float32(h0[1]), float32(h0[2])},
		homog1:        [3]float32{float32(h1[0]), float32(h1[1]), float32(h1[2])},
		homog2:        [3]float32{float32(h2[0]), float32(h2[1]), float32(h2[2])},
		rotSteps:      float32(rot / 90),
		cropOrigin:    [2]float32{float32(crop.Left), float32(crop.Top)},
		cropSize:      [2]float32{float32(crop.Width()), float32(crop.Height())},
		hqResample:    hqResample,
		splitPos:      float32(recipe.SplitPos),
		sdrWhiteNits:  radiance.DisplaySDRWhiteNits(),
		srcScale:      srcScale,
	}
	for i := range 6 {
		u.hsl[i] = [3]float32{float32(recipe.HSL[i].Hue), float32(recipe.HSL[i].Sat), float32(recipe.HSL[i].Lum)}
	}
	if !hasColor || !gradeRecipe.HasColorEdits() {
		u.skipColorGrade = 1
	}
	if hasWarp {
		u.hasHomog = 1
	}
	var curveBmp *ui.Bitmap
	if hasColor && recipe.HasCurveEdits() {
		curveBmp = g.ensureCurveBitmap(recipe)
		if curveBmp != nil {
			u.hasCurve = 1
		}
	}
	if hasColor && recipe.HasHSLEdits() {
		u.hasHSL = 1
	}
	if pixelated {
		u.pixelated = 1
	}
	if showOriginal {
		u.showOriginal = 1
	}
	if recipe.SplitCompare && !showOriginal {
		u.splitCompare = 1
	}
	if recipe.FlipH {
		u.flipH = 1
	}
	if recipe.FlipV {
		u.flipV = 1
	}
	if g.ShowClip && !showOriginal {
		u.showClipping = 1
	}
	var gainBmp *ui.Bitmap
	if g.GainMap != nil && g.GainMap.Bitmap != nil {
		u.hasGainMap = 1
		gainBmp = g.GainMap.Bitmap
		u.gmBasePrimaries = float32(g.GainMap.BasePrimaries)
		u.gmPrimaries = float32(g.GainMap.MathPrimaries)
		u.gmMin = g.GainMap.Min
		u.gmMax = g.GainMap.Max
		u.gmGammaInv = g.GainMap.GammaInv
		u.gmBaseOff = g.GainMap.BaseOffset
		u.gmAltOff = g.GainMap.AltOffset
	}
	return u, [4]*ui.Bitmap{bmp, curveBmp, gainBmp}
}

func (g *GPUGrader) ensureCurveBitmap(rec Recipe) *ui.Bitmap {
	if !rec.HasCurveEdits() {
		return nil
	}
	if g.curveValid && g.curveBmp != nil &&
		g.lastMaster.EqualApprox(rec.CurveMaster) &&
		g.lastR.EqualApprox(rec.CurveR) &&
		g.lastG.EqualApprox(rec.CurveG) &&
		g.lastB.EqualApprox(rec.CurveB) {
		return g.curveBmp
	}
	lutImg := BuildCurveLUTImage(rec)
	if g.curveBmp != nil {
		g.curveBmp.Update(lutImg)
	} else {
		g.curveBmp = ui.NewBitmap(lutImg)
	}
	g.lastMaster = rec.CurveMaster
	g.lastR = rec.CurveR
	g.lastG = rec.CurveG
	g.lastB = rec.CurveB
	g.curveValid = true
	return g.curveBmp
}

// WarmupGPU triggers a 1x1 transparent draw of the lightweight presentation shader on accelerated
// backends so D3D11/Metal/OpenGL initializes it during idle time without touching the heavy grading uber-shader.
func (g *GPUGrader) WarmupGPU(p *ui.Painter) {
	if !p.Accelerated() || g.shaderWarmed.Load() {
		return
	}
	warmupDummyOnce.Do(func() {
		warmupDummyBmp = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
	})
	g.drawPresentRaw(p, ui.Rect{X: 0, Y: 0, W: 1, H: 1}, presentUniforms{
		cropOrigin: [2]float32{-2, -2},
		cropSize:   [2]float32{1, 1},
	}, [4]*ui.Bitmap{warmupDummyBmp})
	g.shaderWarmed.Store(true)
}

// DrawBitmap renders bmp into dst.
func (g *GPUGrader) DrawBitmap(
	p *ui.Painter,
	dst ui.Rect,
	bmp *ui.Bitmap,
	rawW, rawH int,
	recipe Recipe,
	rotation90 int,
	pixelated bool,
	showOriginal bool,
	applyCrop bool,
) {
	if bmp == nil || dst.W <= 0 || dst.H <= 0 {
		return
	}

	rot := ((rotation90 % 360) + 360) % 360
	ow, oh := float64(max(rawW, 1)), float64(max(rawH, 1))
	if rot == 90 || rot == 270 {
		ow, oh = oh, ow
	}
	fullAspect := ow / oh

	crop := recipe.EffectiveCropBase()
	if applyCrop {
		crop = recipe.Crop
	}
	crop.Clamp()

	hasColor := !showOriginal && recipe.HasColorEdits()
	hasWarp := !(showOriginal && crop.IsFull()) &&
		(math.Abs(recipe.StraightenDeg) > 0.005 || recipe.HasPerspectiveEdits())
	showClip := g.ShowClip && !showOriginal

	ps := p.Scale()
	if ps <= 0 {
		ps = 1.0
	}
	dpiScale := float64(max(ps, 0.25))
	physW := max(float64(dst.W)*dpiScale, 1.0)
	physH := max(float64(dst.H)*dpiScale, 1.0)
	texW, texH := float64(max(rawW, 1)), float64(max(rawH, 1))
	if bw, bh := bmp.Size(); bw > 0 && bh > 0 {
		texW, texH = float64(bw), float64(bh)
	}
	if rot == 90 || rot == 270 {
		texW, texH = texH, texW
	}
	shrink := max((texW*crop.Width())/physW, (texH*crop.Height())/physH)

	usePresentOnly := g.FloatMode == 0 && !g.HDRInput && !hasColor && !hasWarp && !showClip
	useHDRPresent := !usePresentOnly && !hasColor && !hasWarp && !showClip && !(recipe.SplitCompare && !showOriginal) && (g.FloatMode != 0 || g.HDRInput)

	presentReady := presentShaderReady.Load() && presentShaderDXBCReady()
	if p.Accelerated() && usePresentOnly && !presentShaderReady.Load() {
		go ensurePresentShader()
	}
	if !p.Accelerated() || (usePresentOnly && !pixelated && crop.IsFull() && (shrink > 16.0 || !presentReady)) {
		if p.Accelerated() && !presentReady {
			g.drewFallback.Store(true)
			p.After(24 * time.Millisecond)
		}
		if !p.Accelerated() {
			drawBmp := bmp
			if hasColor && g.SoftwarePreviewSrc != nil {
				if sw := g.ensureSoftwareGradedBitmap(recipe, crop, rot); sw != nil {
					drawBmp = sw
				}
			}
			fullW := dst.W / float32(crop.Width())
			fullH := dst.H / float32(crop.Height())
			fullX := dst.X - float32(crop.Left)*fullW
			fullY := dst.Y - float32(crop.Top)*fullH
			cx := fullX + fullW/2
			cy := fullY + fullH/2

			unrotW, unrotH := fullW, fullH
			if rot == 90 || rot == 270 {
				unrotW, unrotH = fullH, fullW
			}
			unrotRect := ui.Rect{X: cx - unrotW/2, Y: cy - unrotH/2, W: unrotW, H: unrotH}

			sx, sy := float32(1.0), float32(1.0)
			if recipe.FlipH {
				sx = -1.0
			}
			if recipe.FlipV {
				sy = -1.0
			}
			xform := ui.Rotation(float32(rot)).Then(ui.Scaling(sx, sy))
			if !showOriginal && math.Abs(recipe.StraightenDeg) > 0.01 {
				zoom := float32(StraightenZoom(recipe.StraightenDeg, fullAspect))
				xform = xform.Then(ui.Rotation(float32(recipe.StraightenDeg))).Then(ui.Scaling(zoom, zoom))
			}
			p.Clip(dst, 0, func() {
				p.Transform(xform, cx, cy, func() {
					p.Image(drawBmp, unrotRect, ui.FillBox)
				})
			})
			return
		}

		if rot == 0 && !recipe.FlipH && !recipe.FlipV {
			p.Image(bmp, dst, ui.FillBox)
			return
		}
		cx := dst.X + dst.W*0.5
		cy := dst.Y + dst.H*0.5
		unrotW, unrotH := dst.W, dst.H
		if rot == 90 || rot == 270 {
			unrotW, unrotH = dst.H, dst.W
		}
		unrotRect := ui.Rect{X: cx - unrotW*0.5, Y: cy - unrotH*0.5, W: unrotW, H: unrotH}
		sx, sy := float32(1.0), float32(1.0)
		if recipe.FlipH {
			sx = -1.0
		}
		if recipe.FlipV {
			sy = -1.0
		}
		xform := ui.Rotation(float32(rot)).Then(ui.Scaling(sx, sy))
		p.Transform(xform, cx, cy, func() {
			p.Image(bmp, unrotRect, ui.FillBox)
		})
		return
	}

	hq := g.hqResampleEnabled(pixelated)
	hqF := float32(0)
	if hq {
		hqF = 1
	}

	if usePresentOnly {
		u, imgs := g.computePresentUniforms(bmp, rotation90, recipe.FlipH, recipe.FlipV, pixelated, hq, crop)
		g.drewFallback.Store(false)
		g.shaderWarmed.Store(true)
		g.drawPresentRaw(p, dst, u, imgs)
		return
	}

	if useHDRPresent {
		hdrReady := hdrPresentShaderReady.Load() && hdrPresentShaderDXBCReady()
		if !hdrReady {
			if !hdrPresentShaderReady.Load() {
				go ensureHDRPresentShader()
			}
			// Never stall the UI thread waiting for cold HDR shader compilation: display the
			// already tone-mapped SDR fallback immediately and swap seamlessly once DXBC is ready.
			fallback := g.SDRFallbackBmp
			if fallback == nil {
				fallback = bmp
			}
			g.drewFallback.Store(true)
			p.After(24 * time.Millisecond)
			if crop.IsFull() && rot == 0 && !recipe.FlipH && !recipe.FlipV {
				p.Image(fallback, dst, ui.FillBox)
				return
			}
			if presentShaderReady.Load() && presentShaderDXBCReady() {
				u, imgs := g.computePresentUniforms(fallback, rotation90, recipe.FlipH, recipe.FlipV, pixelated, hq, crop)
				g.drawPresentRaw(p, dst, u, imgs)
				return
			}
			p.Image(fallback, dst, ui.FillBox)
			return
		}
		u, imgs := g.computeHDRPresentUniforms(bmp, rotation90, recipe.FlipH, recipe.FlipV, pixelated, hq, crop)
		g.drewFallback.Store(false)
		g.shaderWarmed.Store(true)
		g.drawHDRPresentRaw(p, dst, u, imgs)
		return
	}

	if p.Accelerated() && (!gradeShaderReady.Load() || !gradeShaderDXBCReady()) {
		if !gradeShaderReady.Load() {
			go ensureGradeShader()
		}
		fallback := g.SDRFallbackBmp
		if fallback == nil {
			fallback = bmp
		}
		g.drewFallback.Store(true)
		p.After(24 * time.Millisecond)
		if presentShaderReady.Load() && presentShaderDXBCReady() {
			u, imgs := g.computePresentUniforms(fallback, rotation90, recipe.FlipH, recipe.FlipV, pixelated, hq, crop)
			g.drawPresentRaw(p, dst, u, imgs)
			return
		}
		p.Image(fallback, dst, ui.FillBox)
		return
	}

	u, imgs := g.computeGradeUniforms(bmp, rawW, rawH, recipe, rotation90, pixelated, showOriginal, crop, hqF)
	g.drewFallback.Store(false)
	g.shaderWarmed.Store(true)
	g.drawGradeRaw(p, dst, u, imgs)
}

// ensureSoftwareGradedBitmap produces a cached CPU-graded preview bitmap from g.SoftwarePreviewSrc
// for non-accelerated (WARP/RDP/VM/headless) renderers so live color, spatial detail, and crop-space
// vignette adjustments remain visible.
func (g *GPUGrader) ensureSoftwareGradedBitmap(recipe Recipe, crop CropRect, rotation90 int) *ui.Bitmap {
	src := g.SoftwarePreviewSrc
	if src == nil {
		return nil
	}
	rot := ((rotation90 % 360) + 360) % 360
	rotSteps := rot / 90
	crop.Clamp()
	hasVig := math.Abs(recipe.Vignette) > 0.05
	if g.swCacheBmp != nil && g.swCacheSrc == src && g.swCacheRecipe.ColorEqualApprox(recipe) &&
		(!hasVig || (g.swCacheCrop.EqualApprox(crop) && g.swCacheRot == rot && g.swCacheFlipH == recipe.FlipH && g.swCacheFlipV == recipe.FlipV)) {
		return g.swCacheBmp
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	var curveLUT *CurveLUT256
	if recipe.HasCurveEdits() {
		lut := BuildCurveLUT256(recipe)
		curveLUT = &lut
	}
	eval := NewGradeEvaluator(recipe, curveLUT)
	hasSpatial := recipe.HasSpatialDetailEdits()
	hasSharpness := recipe.Sharpness > 0.05
	hasClarity := math.Abs(recipe.Clarity) > 0.05
	rClar := clampF(math.Min(float64(w), float64(h))*0.006, 1.5, 10.0)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	invW := 1.0 / float64(max(w, 1))
	invH := 1.0 / float64(max(h, 1))
	invCropW := 1.0 / crop.Width()
	invCropH := 1.0 / crop.Height()
	runRows := func(fn func(y0, y1 int)) {
		workers := min(runtime.GOMAXPROCS(0), max(1, h/32))
		if workers <= 1 || w*h < 65536 {
			fn(0, h)
			return
		}
		chunk := (h + workers - 1) / workers
		var wg sync.WaitGroup
		for y0 := 0; y0 < h; y0 += chunk {
			y1 := min(y0+chunk, h)
			wg.Add(1)
			go func(a, b int) {
				defer wg.Done()
				fn(a, b)
			}(y0, y1)
		}
		wg.Wait()
	}
	runRows(func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			srow := src.Pix[y*src.Stride : y*src.Stride+w*4]
			drow := out.Pix[y*out.Stride : y*out.Stride+w*4]
			srcV := (float64(y) + 0.5) * invH
			for x := 0; x < w; x++ {
				o := x * 4
				a8 := srow[o+3]
				if a8 == 0 {
					continue
				}
				r := exportU8ToF64[srow[o+0]]
				gv := exportU8ToF64[srow[o+1]]
				bv := exportU8ToF64[srow[o+2]]
				if hasSpatial {
					var lumCross, lumDiag float64
					if hasSharpness {
						lumCross = 0.25 * (alignedExportLuma(src, max(x-1, 0), y) + alignedExportLuma(src, min(x+1, w-1), y) + alignedExportLuma(src, x, max(y-1, 0)) + alignedExportLuma(src, x, min(y+1, h-1)))
					}
					if hasClarity {
						lumDiag = sampleExportClarity(src, float64(x), float64(y), rClar)
					}
					r, gv, bv = ApplySpatialDetailSRGB(r, gv, bv, lumCross, lumDiag, recipe.Clarity, recipe.Sharpness)
				}
				r, gv, bv = eval.Eval(r, gv, bv)
				if hasVig {
					srcU := (float64(x) + 0.5) * invW
					var su, sv float64
					switch rotSteps {
					case 1:
						su, sv = 1.0-srcV, srcU
					case 2:
						su, sv = 1.0-srcU, 1.0-srcV
					case 3:
						su, sv = srcV, 1.0-srcU
					default:
						su, sv = srcU, srcV
					}
					if recipe.FlipH {
						su = 1.0 - su
					}
					if recipe.FlipV {
						sv = 1.0 - sv
					}
					outU := (su - crop.Left) * invCropW
					outV := (sv - crop.Top) * invCropH
					r, gv, bv = ApplyVignetteSRGB(r, gv, bv, outU, outV, recipe.Vignette)
				}
				a := exportU8ToF64[a8]
				drow[o+0] = uint8(math.Round(clamp01(r) * a * 255.0))
				drow[o+1] = uint8(math.Round(clamp01(gv) * a * 255.0))
				drow[o+2] = uint8(math.Round(clamp01(bv) * a * 255.0))
				drow[o+3] = a8
			}
		}
	})
	g.swCacheSrc = src
	g.swCacheRecipe = recipe
	g.swCacheCrop = crop
	g.swCacheRot = rot
	g.swCacheFlipH = recipe.FlipH
	g.swCacheFlipV = recipe.FlipV
	if g.swCacheBmp != nil {
		if bw, bh := g.swCacheBmp.Size(); bw == w && bh == h {
			g.swCacheBmp.Update(out)
			return g.swCacheBmp
		}
		if d, ok := any(g.swCacheBmp).(disposableBitmap); ok {
			d.Dispose()
		}
	}
	g.swCacheBmp = ui.NewBitmap(out)
	return g.swCacheBmp
}
