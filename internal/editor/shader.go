package editor

import (
	"hash/fnv"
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

func displaySDRWhiteNits() float32 {
	if runtime.GOOS == "darwin" {
		// Metal extendedSRGB defines 1.0 == SDR white (unlike Windows scRGB where 1.0 == 80 nits).
		return 80.0
	}
	return radiance.DisplaySDRWhiteNits()
}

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

// MaxGPUSpotHeals is the maximum number of live SpotHeal dabs evaluated directly on the GPU in grade.kage.
// CPU export (RenderOutput) and software preview always apply an unlimited number of SpotHeals.
const MaxGPUSpotHeals = 8

type presentUniforms struct {
	rotSteps       float32
	flipH          float32
	flipV          float32
	cropOrigin     [2]float32
	cropSize       [2]float32
	pixelated      float32
	hqResample     float32
	srcStepX       [2]float32
	srcStepY       [2]float32
	hasDisplayLUT  float32
	displayLUTSize float32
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
	gmBaseHeadroom  float32
	gmAltHeadroom   float32
	gmBaseIsHDR     float32
	displayHeadroom float32
	rotSteps        float32
	flipH           float32
	flipV           float32
	cropOrigin      [2]float32
	cropSize        [2]float32
	pixelated       float32
	hqResample      float32
	sdrWhiteNits    float32
	srcStepX        [2]float32
	srcStepY        [2]float32
	hasDisplayLUT   float32
	displayLUTSize  float32
}

type gradeUniforms struct {
	hdrInput          float32
	cicpPrimaries     float32
	cicpTransfer      float32
	hasGainMap        float32
	gmBasePrimaries   float32
	gmPrimaries       float32
	gmMin             [3]float32
	gmMax             [3]float32
	gmGammaInv        [3]float32
	gmBaseOff         [3]float32
	gmAltOff          [3]float32
	gmBaseHeadroom    float32
	gmAltHeadroom     float32
	gmBaseIsHDR       float32
	displayHeadroom   float32
	exposure          float32
	contrast          float32
	highlights        float32
	shadows           float32
	whites            float32
	blacks            float32
	warmth            float32
	tint              float32
	vibrance          float32
	saturation        float32
	clarity           float32
	dehaze            float32
	sharpness         float32
	vignette          float32
	denoise           float32
	grain             float32
	hasCurve          float32
	hasHSL            float32
	hsl               [HSLBandCount][3]float32
	hasLUT            float32
	lutSize           float32
	lutIntensity      float32
	lutDomainMin      [3]float32
	lutDomainMax      [3]float32
	spotHealCount     float32
	orientedAspect    float32
	spotDst           [MaxGPUSpotHeals * 4]float32
	spotSrc           [MaxGPUSpotHeals * 4]float32
	skipColorGrade    float32
	hasHomog          float32
	homog0            [3]float32
	homog1            [3]float32
	homog2            [3]float32
	rotSteps          float32
	flipH             float32
	flipV             float32
	cropOrigin        [2]float32
	cropSize          [2]float32
	pixelated         float32
	hqResample        float32
	showOriginal      float32
	splitCompare      float32
	splitPos          float32
	showClipping      float32
	showShadowClip    float32
	showHighlightClip float32
	sdrWhiteNits      float32
	srcScale          float32
	srcStepX          [2]float32
	srcStepY          [2]float32
	hasDisplayLUT     float32
	displayLUTSize    float32
	displayLUTRowOff  float32
}

type combinedLUTKey struct {
	lutPath  string
	lutObj   *CubeLUT3D
	lutN     int
	dispHash uint64
	dispW    int
	dispH    int
	dispGrid int
}

// GPUGrader holds pre-allocated zero-allocation uniform Values and cached Curve / 3D LUT textures.
type GPUGrader struct {
	FloatMode          int
	HDRInput           bool
	CICPPrimaries      uint16
	CICPTransfer       uint16
	GainMap            *decoder.GainMapSpec
	DisplayHeadroom    float32      // Linear display HDR headroom PeakNits/SDRWhiteNits (1.0=SDR, >1.0=HDR, 0=auto)
	LUTOverride        *CubeLUT3D   // Optional in-memory 3D LUT overriding Recipe.LUTPath for preview/tests
	SDRFallbackBmp     *ui.Bitmap   // Optional tone-mapped SDR bitmap used for zero-freeze Frame-1 display while HDR shader compiles
	SoftwarePreviewSrc *image.NRGBA // Optional small preview for non-accelerated (WARP/RDP/VM) CPU grading fallback
	presentVals        *shaderVals
	hdrPresentVals     *shaderVals
	vals               *shaderVals
	ShowClip           bool // Legacy combined toggle (J shortcut): enables both shadow & highlight clipping
	ShowShadowClip     bool // Independent shadow clipping warning toggle (blue zebra)
	ShowHighlightClip  bool // Independent highlight clipping warning toggle (red zebra)
	FastResample       bool // When true (and not pixelated), uses 1-tap hardware bilinear for interactive gestures
	curveBmp           *ui.Bitmap
	curveValid         bool
	lastMaster         CurveChannel
	lastR              CurveChannel
	lastG              CurveChannel
	lastB              CurveChannel
	lutCachePath       string
	lutCacheObj        *CubeLUT3D
	lutCacheBmp        *ui.Bitmap
	lutSliceImg        *image.NRGBA
	lutCacheN          int
	dispLUTBmp         *ui.Bitmap
	dispLUTPix         []byte
	dispLUTW           int
	dispLUTH           int
	dispLUTGrid        int
	dispLUTHash        uint64
	combinedLUTBmp     *ui.Bitmap
	combinedLUTKey     combinedLUTKey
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

// ClearLUTCache releases any cached creative 3D LUT slice texture held by g.
func (g *GPUGrader) ClearLUTCache() {
	if g == nil {
		return
	}
	g.lutCachePath = ""
	g.lutCacheObj = nil
	g.lutSliceImg = nil
	g.lutCacheN = 0
	if g.lutCacheBmp != nil {
		if d, ok := any(g.lutCacheBmp).(disposableBitmap); ok {
			d.Dispose()
		}
		g.lutCacheBmp = nil
	}
	g.clearCombinedLUT()
}

func (g *GPUGrader) clearCombinedLUT() {
	g.combinedLUTKey = combinedLUTKey{}
	if g.combinedLUTBmp != nil {
		if d, ok := any(g.combinedLUTBmp).(disposableBitmap); ok {
			d.Dispose()
		}
		g.combinedLUTBmp = nil
	}
}

// SetDisplayICCLUT uploads a 2D horizontal-strip 3D LUT texture (e.g. 33^3 packed as 1089x33 RGBA
// where texel (b*gridSize + r, g) holds output RGB) for real-time GPU monitor ICC proofing in
// present.kage, hdr_present.kage (SDR proof), and grade.kage. Passing invalid/empty data clears it.
func (g *GPUGrader) SetDisplayICCLUT(rgba []byte, w, h, gridSize int) {
	if g == nil {
		return
	}
	need := w * h * 4
	if w <= 0 || h <= 0 || gridSize < 2 || w < gridSize*gridSize || h < gridSize || len(rgba) < need {
		g.ClearDisplayICCLUT()
		return
	}
	src := rgba[:need]
	hf := fnv.New64a()
	_, _ = hf.Write(src)
	sum := hf.Sum64()
	if g.dispLUTBmp != nil && g.dispLUTW == w && g.dispLUTH == h && g.dispLUTGrid == gridSize && g.dispLUTHash == sum && dispLUTRGBMatches(g.dispLUTPix, src) {
		return
	}
	norm := make([]byte, need)
	copy(norm, src)
	for i := 3; i < need; i += 4 {
		norm[i] = 255
	}
	texPix := append([]byte(nil), norm...)
	img := &image.RGBA{Pix: texPix, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
	if g.dispLUTBmp != nil {
		if bw, bh := g.dispLUTBmp.Size(); bw == w && bh == h {
			g.dispLUTBmp.Update(img)
		} else {
			if d, ok := any(g.dispLUTBmp).(disposableBitmap); ok {
				d.Dispose()
			}
			g.dispLUTBmp = ui.NewBitmap(img)
		}
	} else {
		g.dispLUTBmp = ui.NewBitmap(img)
	}
	g.dispLUTPix = norm
	g.dispLUTW = w
	g.dispLUTH = h
	g.dispLUTGrid = gridSize
	g.dispLUTHash = sum
	g.clearCombinedLUT()
}

// ClearDisplayICCLUT disables real-time GPU monitor ICC LUT lookup and releases its texture.
func (g *GPUGrader) ClearDisplayICCLUT() {
	if g == nil {
		return
	}
	g.dispLUTPix = nil
	g.dispLUTW = 0
	g.dispLUTH = 0
	g.dispLUTGrid = 0
	g.dispLUTHash = 0
	if g.dispLUTBmp != nil {
		if d, ok := any(g.dispLUTBmp).(disposableBitmap); ok {
			d.Dispose()
		}
		g.dispLUTBmp = nil
	}
	g.clearCombinedLUT()
}

// HasDisplayICCLUT reports whether a valid GPU monitor ICC 3D LUT texture is currently active.
func (g *GPUGrader) HasDisplayICCLUT() bool {
	return g != nil && g.dispLUTBmp != nil && g.dispLUTGrid >= 2
}

func dispLUTRGBMatches(stored, incoming []byte) bool {
	if len(stored) != len(incoming) {
		return false
	}
	for i := 0; i < len(stored); i += 4 {
		if stored[i] != incoming[i] || stored[i+1] != incoming[i+1] || stored[i+2] != incoming[i+2] {
			return false
		}
	}
	return true
}

func (g *GPUGrader) ensureCombinedLUTBitmap(creativeImg *image.NRGBA, creativeN int) (*ui.Bitmap, int) {
	if creativeImg == nil || creativeN < 2 || !g.HasDisplayICCLUT() || len(g.dispLUTPix) < g.dispLUTW*g.dispLUTH*4 {
		return nil, 0
	}
	key := combinedLUTKey{
		lutPath:  g.lutCachePath,
		lutObj:   g.lutCacheObj,
		lutN:     creativeN,
		dispHash: g.dispLUTHash,
		dispW:    g.dispLUTW,
		dispH:    g.dispLUTH,
		dispGrid: g.dispLUTGrid,
	}
	if g.combinedLUTBmp != nil && g.combinedLUTKey == key {
		return g.combinedLUTBmp, creativeImg.Rect.Dy()
	}
	w1, h1 := creativeImg.Rect.Dx(), creativeImg.Rect.Dy()
	w2, h2 := g.dispLUTW, g.dispLUTH
	aw, ah := max(w1, w2), h1+h2
	atlas := image.NewRGBA(image.Rect(0, 0, aw, ah))
	for y := 0; y < h1; y++ {
		copy(atlas.Pix[y*atlas.Stride:y*atlas.Stride+w1*4], creativeImg.Pix[y*creativeImg.Stride:y*creativeImg.Stride+w1*4])
	}
	for y := 0; y < h2; y++ {
		dstY := h1 + y
		copy(atlas.Pix[dstY*atlas.Stride:dstY*atlas.Stride+w2*4], g.dispLUTPix[y*w2*4:(y+1)*w2*4])
	}
	if g.combinedLUTBmp != nil {
		if bw, bh := g.combinedLUTBmp.Size(); bw == aw && bh == ah {
			g.combinedLUTBmp.Update(atlas)
		} else {
			if d, ok := any(g.combinedLUTBmp).(disposableBitmap); ok {
				d.Dispose()
			}
			g.combinedLUTBmp = ui.NewBitmap(atlas)
		}
	} else {
		g.combinedLUTBmp = ui.NewBitmap(atlas)
	}
	g.combinedLUTKey = key
	return g.combinedLUTBmp, h1
}

func computeAffineSrcSteps(dst ui.Rect, dpiScale, texW, texH float64, crop CropRect, rotSteps int, flipH, flipV bool) ([2]float32, [2]float32) {
	physW := float64(dst.W) * dpiScale
	physH := float64(dst.H) * dpiScale
	if physW <= 0 || physH <= 0 || texW <= 0 || texH <= 0 {
		return [2]float32{}, [2]float32{}
	}
	dsu := crop.Width() / physW
	dsv := crop.Height() / physH
	if flipH {
		dsu = -dsu
	}
	if flipV {
		dsv = -dsv
	}
	switch rotSteps % 4 {
	case 1:
		return [2]float32{0, float32(-dsu * texH)}, [2]float32{float32(dsv * texW), 0}
	case 2:
		return [2]float32{float32(-dsu * texW), 0}, [2]float32{0, float32(-dsv * texH)}
	case 3:
		return [2]float32{0, float32(dsu * texH)}, [2]float32{float32(-dsv * texW), 0}
	default:
		return [2]float32{float32(dsu * texW), 0}, [2]float32{0, float32(dsv * texH)}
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
	var dispBmp *ui.Bitmap
	if g.HasDisplayICCLUT() {
		u.hasDisplayLUT = 1
		u.displayLUTSize = float32(g.dispLUTGrid)
		dispBmp = g.dispLUTBmp
	}
	return u, [4]*ui.Bitmap{bmp, dispBmp}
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
		hdrInput:        max(hdrFlag, float32(g.FloatMode)),
		cicpPrimaries:   float32(g.CICPPrimaries),
		cicpTransfer:    float32(g.CICPTransfer),
		displayHeadroom: g.DisplayHeadroom,
		rotSteps:        float32((rot / 90) % 4),
		cropOrigin:      [2]float32{float32(crop.Left), float32(crop.Top)},
		cropSize:        [2]float32{float32(crop.Width()), float32(crop.Height())},
		sdrWhiteNits:    displaySDRWhiteNits(),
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
		u.gmBaseHeadroom = g.GainMap.BaseHeadroom
		u.gmAltHeadroom = g.GainMap.AltHeadroom
		if g.GainMap.BaseIsHDR {
			u.gmBaseIsHDR = 1
		}
	}
	var dispBmp *ui.Bitmap
	if g.HasDisplayICCLUT() {
		u.hasDisplayLUT = 1
		u.displayLUTSize = float32(g.dispLUTGrid)
		dispBmp = g.dispLUTBmp
	}
	return u, [4]*ui.Bitmap{bmp, gainBmp, dispBmp}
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

	hasColor := !showOriginal && (recipe.HasColorEdits() || (g.LUTOverride != nil && recipe.LUTIntensity > 0.05))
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
		hdrInput:        max(hdrFlag, float32(g.FloatMode)),
		cicpPrimaries:   float32(g.CICPPrimaries),
		cicpTransfer:    float32(g.CICPTransfer),
		displayHeadroom: g.DisplayHeadroom,
		exposure:        float32(recipe.Exposure),
		contrast:        float32(recipe.Contrast),
		highlights:      float32(recipe.Highlights),
		shadows:         float32(recipe.Shadows),
		whites:          float32(recipe.Whites),
		blacks:          float32(recipe.Blacks),
		warmth:          float32(recipe.Warmth),
		tint:            float32(recipe.Tint),
		vibrance:        float32(recipe.Vibrance),
		saturation:      float32(recipe.Saturation),
		clarity:         float32(recipe.Clarity),
		dehaze:          float32(recipe.Dehaze),
		sharpness:       float32(recipe.Sharpness),
		vignette:        float32(recipe.Vignette),
		denoise:         float32(recipe.Denoise),
		grain:           float32(recipe.Grain),
		orientedAspect:  float32(fullAspect),
		lutDomainMax:    [3]float32{1, 1, 1},
		homog0:          [3]float32{float32(h0[0]), float32(h0[1]), float32(h0[2])},
		homog1:          [3]float32{float32(h1[0]), float32(h1[1]), float32(h1[2])},
		homog2:          [3]float32{float32(h2[0]), float32(h2[1]), float32(h2[2])},
		rotSteps:        float32(rot / 90),
		cropOrigin:      [2]float32{float32(crop.Left), float32(crop.Top)},
		cropSize:        [2]float32{float32(crop.Width()), float32(crop.Height())},
		hqResample:      hqResample,
		splitPos:        float32(recipe.SplitPos),
		sdrWhiteNits:    displaySDRWhiteNits(),
		srcScale:        srcScale,
	}
	for i := range HSLBandCount {
		u.hsl[i] = [3]float32{float32(recipe.HSL[i].Hue), float32(recipe.HSL[i].Sat), float32(recipe.HSL[i].Lum)}
	}
	if !hasColor || (!gradeRecipe.HasColorEdits() && (g.LUTOverride == nil || recipe.LUTIntensity <= 0.05)) {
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
	var lutBmp *ui.Bitmap
	var lutN int
	if hasColor && (recipe.HasLUTEdits() || (g.LUTOverride != nil && recipe.LUTIntensity > 0.05)) {
		if b, n, dmin, dmax := g.ensureLUTBitmap(recipe); b != nil && n >= 2 {
			lutBmp = b
			lutN = n
			u.hasLUT = 1
			u.lutSize = float32(n)
			u.lutIntensity = float32(clamp01(recipe.LUTIntensity / 100.0))
			u.lutDomainMin = dmin
			u.lutDomainMax = dmax
		}
	}
	if g.HasDisplayICCLUT() {
		u.hasDisplayLUT = 1
		u.displayLUTSize = float32(g.dispLUTGrid)
		if lutBmp != nil {
			if combined, rowOff := g.ensureCombinedLUTBitmap(g.lutSliceImg, lutN); combined != nil {
				lutBmp = combined
				u.displayLUTRowOff = float32(rowOff)
			}
		} else {
			lutBmp = g.dispLUTBmp
			u.displayLUTRowOff = 0
		}
	}
	if !showOriginal && len(recipe.SpotHeals) > 0 {
		n := min(len(recipe.SpotHeals), MaxGPUSpotHeals)
		u.spotHealCount = float32(n)
		for i := 0; i < n; i++ {
			sh := recipe.SpotHeals[i]
			base := i * 4
			u.spotDst[base+0] = float32(sh.X)
			u.spotDst[base+1] = float32(sh.Y)
			u.spotDst[base+2] = float32(sh.Radius)
			u.spotDst[base+3] = float32(sh.EffectiveFeather())
			u.spotSrc[base+0] = float32(sh.SrcX)
			u.spotSrc[base+1] = float32(sh.SrcY)
			u.spotSrc[base+2] = float32(sh.EffectiveOpacity())
			if sh.HasSource {
				if sh.Mode == SpotHealPatch {
					u.spotSrc[base+3] = 2
				} else {
					u.spotSrc[base+3] = 1
				}
			}
		}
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
	if !showOriginal {
		if g.ShowClip {
			u.showClipping = 1
		}
		if g.ShowShadowClip {
			u.showShadowClip = 1
		}
		if g.ShowHighlightClip {
			u.showHighlightClip = 1
		}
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
		u.gmBaseHeadroom = g.GainMap.BaseHeadroom
		u.gmAltHeadroom = g.GainMap.AltHeadroom
		if g.GainMap.BaseIsHDR {
			u.gmBaseIsHDR = 1
		}
	}
	return u, [4]*ui.Bitmap{bmp, curveBmp, gainBmp, lutBmp}
}

func (g *GPUGrader) ensureLUTBitmap(rec Recipe) (*ui.Bitmap, int, [3]float32, [3]float32) {
	var lut *CubeLUT3D
	if g.LUTOverride != nil {
		lut = g.LUTOverride
	} else if rec.LUTPath != "" {
		var err error
		lut, err = LoadCubeLUTCached(rec.LUTPath)
		if err != nil {
			return nil, 0, [3]float32{}, [3]float32{1, 1, 1}
		}
	}
	if lut == nil || lut.Size < 2 {
		return nil, 0, [3]float32{}, [3]float32{1, 1, 1}
	}
	if g.lutCacheBmp != nil && g.lutCacheObj == lut && g.lutCachePath == rec.LUTPath && g.lutCacheN >= 2 {
		return g.lutCacheBmp, g.lutCacheN, lut.DomainMin, lut.DomainMax
	}
	sliceImg, n := lut.BuildSliceImage()
	if sliceImg == nil || n < 2 {
		return nil, 0, [3]float32{}, [3]float32{1, 1, 1}
	}
	if g.lutCacheBmp != nil {
		if bw, bh := g.lutCacheBmp.Size(); bw == sliceImg.Rect.Dx() && bh == sliceImg.Rect.Dy() {
			g.lutCacheBmp.Update(sliceImg)
		} else {
			if d, ok := any(g.lutCacheBmp).(disposableBitmap); ok {
				d.Dispose()
			}
			g.lutCacheBmp = ui.NewBitmap(sliceImg)
		}
	} else {
		g.lutCacheBmp = ui.NewBitmap(sliceImg)
	}
	g.lutCachePath = rec.LUTPath
	g.lutCacheObj = lut
	g.lutSliceImg = sliceImg
	g.lutCacheN = n
	g.clearCombinedLUT()
	return g.lutCacheBmp, n, lut.DomainMin, lut.DomainMax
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

	hasColor := !showOriginal && (recipe.HasColorEdits() || (g.LUTOverride != nil && recipe.LUTIntensity > 0.05))
	hasSpotHeals := !showOriginal && recipe.HasSpotHeals()
	hasWarp := !(showOriginal && crop.IsFull()) &&
		(math.Abs(recipe.StraightenDeg) > 0.005 || recipe.HasPerspectiveEdits())
	showClip := (g.ShowClip || g.ShowShadowClip || g.ShowHighlightClip) && !showOriginal

	ps := p.Scale()
	if ps <= 0 {
		ps = 1.0
	}
	dpiScale := float64(max(ps, 0.25))
	physW := max(float64(dst.W)*dpiScale, 1.0)
	physH := max(float64(dst.H)*dpiScale, 1.0)
	rawTexW, rawTexH := float64(max(rawW, 1)), float64(max(rawH, 1))
	if bw, bh := bmp.Size(); bw > 0 && bh > 0 {
		rawTexW, rawTexH = float64(bw), float64(bh)
	}
	texW, texH := rawTexW, rawTexH
	if rot == 90 || rot == 270 {
		texW, texH = texH, texW
	}
	shrink := max((texW*crop.Width())/physW, (texH*crop.Height())/physH)
	affineStepX, affineStepY := computeAffineSrcSteps(dst, dpiScale, rawTexW, rawTexH, crop, rot/90, recipe.FlipH, recipe.FlipV)

	usePresentOnly := g.FloatMode == 0 && !g.HDRInput && !hasColor && !hasSpotHeals && !hasWarp && !showClip
	useHDRPresent := !usePresentOnly && !hasColor && !hasSpotHeals && !hasWarp && !showClip && !(recipe.SplitCompare && !showOriginal) && (g.FloatMode != 0 || g.HDRInput)

	presentReady := presentShaderReady.Load() && presentShaderDXBCReady()
	if p.Accelerated() && usePresentOnly && !presentShaderReady.Load() {
		go ensurePresentShader()
	}
	if !p.Accelerated() || (usePresentOnly && !pixelated && crop.IsFull() && ((shrink > 16.0 && !g.HasDisplayICCLUT()) || !presentReady)) {
		if p.Accelerated() && !presentReady {
			g.drewFallback.Store(true)
			p.After(24 * time.Millisecond)
		}
		if !p.Accelerated() {
			drawBmp := bmp
			if (hasColor || hasSpotHeals) && g.SoftwarePreviewSrc != nil {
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
		u.srcStepX = affineStepX
		u.srcStepY = affineStepY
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
				fbW, fbH := rawTexW, rawTexH
				if bw, bh := fallback.Size(); bw > 0 && bh > 0 {
					fbW, fbH = float64(bw), float64(bh)
				}
				u.srcStepX, u.srcStepY = computeAffineSrcSteps(dst, dpiScale, fbW, fbH, crop, rot/90, recipe.FlipH, recipe.FlipV)
				g.drawPresentRaw(p, dst, u, imgs)
				return
			}
			p.Image(fallback, dst, ui.FillBox)
			return
		}
		u, imgs := g.computeHDRPresentUniforms(bmp, rotation90, recipe.FlipH, recipe.FlipV, pixelated, hq, crop)
		u.srcStepX = affineStepX
		u.srcStepY = affineStepY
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
			fbW, fbH := rawTexW, rawTexH
			if bw, bh := fallback.Size(); bw > 0 && bh > 0 {
				fbW, fbH = float64(bw), float64(bh)
			}
			u.srcStepX, u.srcStepY = computeAffineSrcSteps(dst, dpiScale, fbW, fbH, crop, rot/90, recipe.FlipH, recipe.FlipV)
			g.drawPresentRaw(p, dst, u, imgs)
			return
		}
		p.Image(fallback, dst, ui.FillBox)
		return
	}

	u, imgs := g.computeGradeUniforms(bmp, rawW, rawH, recipe, rotation90, pixelated, showOriginal, crop, hqF)
	if !hasWarp {
		u.srcStepX = affineStepX
		u.srcStepY = affineStepY
	}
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
	if g.LUTOverride != nil && recipe.LUTIntensity > 0.05 {
		eval.WithLUT3D(g.LUTOverride, recipe.LUTIntensity)
	}
	hasDenoise := recipe.Denoise > 0.05
	hasGrain := recipe.Grain > 0.05
	hasSharpness := recipe.Sharpness > 0.05
	hasClarity := math.Abs(recipe.Clarity) > 0.05
	hasSpotHeals := recipe.HasSpotHeals()
	rClar := clampF(math.Min(float64(w), float64(h))*0.006, 1.5, 10.0)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	invW := 1.0 / float64(max(w, 1))
	invH := 1.0 / float64(max(h, 1))
	invCropW := 1.0 / crop.Width()
	invCropH := 1.0 / crop.Height()
	owF, ohF := float64(w), float64(h)
	if rotSteps == 1 || rotSteps == 3 {
		owF, ohF = ohF, owF
	}
	fullAspect := owF / math.Max(ohF, 1.0)
	sampleOrientedSW := func(ou, ov float64) (float64, float64, float64, float64) {
		if recipe.FlipH {
			ou = 1.0 - ou
		}
		if recipe.FlipV {
			ov = 1.0 - ov
		}
		var srcU, srcV float64
		switch rotSteps {
		case 1:
			srcU, srcV = ov, 1.0-ou
		case 2:
			srcU, srcV = 1.0-ou, 1.0-ov
		case 3:
			srcU, srcV = 1.0-ov, ou
		default:
			srcU, srcV = ou, ov
		}
		return sampleBilinearNRGBA(src, srcU*float64(w)-0.5, srcV*float64(h)-0.5)
	}
	readSW := func(px, py int) [3]float64 {
		px = clampInt(px, 0, w-1)
		py = clampInt(py, 0, h-1)
		o := py*src.Stride + px*4
		return [3]float64{exportU8ToF64[src.Pix[o+0]], exportU8ToF64[src.Pix[o+1]], exportU8ToF64[src.Pix[o+2]]}
	}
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
				a := exportU8ToF64[a8]
				var su, sv float64
				if hasVig || hasSpotHeals {
					srcU := (float64(x) + 0.5) * invW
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
				}
				if hasSpotHeals {
					r, gv, bv, a = evalSpotHealsOriented(su, sv, fullAspect, r, gv, bv, a, recipe.SpotHeals, sampleOrientedSW, false)
				}
				if hasDenoise {
					nb := [8][3]float64{
						readSW(x-1, y), readSW(x+1, y), readSW(x, y-1), readSW(x, y+1),
						readSW(x-1, y-1), readSW(x+1, y-1), readSW(x-1, y+1), readSW(x+1, y+1),
					}
					r, gv, bv = ApplyDenoiseBilateralSRGB(r, gv, bv, nb, recipe.Denoise)
				}
				if hasSharpness || hasClarity {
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
					outU := (su - crop.Left) * invCropW
					outV := (sv - crop.Top) * invCropH
					r, gv, bv = ApplyVignetteSRGB(r, gv, bv, outU, outV, recipe.Vignette)
				}
				if hasGrain {
					r, gv, bv = ApplyGrainSRGB(r, gv, bv, float64(x)+0.5, float64(y)+0.5, recipe.Grain)
				}
				drow[o+0] = uint8(math.Round(clamp01(r) * a * 255.0))
				drow[o+1] = uint8(math.Round(clamp01(gv) * a * 255.0))
				drow[o+2] = uint8(math.Round(clamp01(bv) * a * 255.0))
				drow[o+3] = uint8(math.Round(clamp01(a) * 255.0))
			}
		}
	})
	g.swCacheSrc = src
	g.swCacheRecipe = recipe.Clone()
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
