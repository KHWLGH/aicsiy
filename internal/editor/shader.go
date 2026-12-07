package editor

import (
	_ "embed"
	"image"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"aicsiy/internal/decoder"
	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

//go:embed present.kage
var presentShaderSrc string

//go:embed hdr_present.kage
var hdrPresentShaderSrc string

//go:embed grade.kage
var gradeShaderSrc string

var (
	presentShaderOnce  sync.Once
	presentShader      *shader.Shader
	presentShaderReady atomic.Bool
	uPresRotSteps      shader.Uniform
	uPresFlipH         shader.Uniform
	uPresFlipV         shader.Uniform
	uPresCropOrigin    shader.Uniform
	uPresCropSize      shader.Uniform
	uPresPixelated     shader.Uniform
	uPresHQResample    shader.Uniform

	hdrPresentShaderOnce  sync.Once
	hdrPresentShader      *shader.Shader
	hdrPresentShaderReady atomic.Bool
	uHP_HDRInput          shader.Uniform
	uHP_CICPPrimaries     shader.Uniform
	uHP_CICPTransfer      shader.Uniform
	uHP_HasGainMap        shader.Uniform
	uHP_GMBasePrimaries   shader.Uniform
	uHP_GMPrimaries       shader.Uniform
	uHP_GMMin             shader.Uniform
	uHP_GMMax             shader.Uniform
	uHP_GMGammaInv        shader.Uniform
	uHP_GMBaseOff         shader.Uniform
	uHP_GMAltOff          shader.Uniform
	uHP_RotSteps          shader.Uniform
	uHP_FlipH             shader.Uniform
	uHP_FlipV             shader.Uniform
	uHP_CropOrigin        shader.Uniform
	uHP_CropSize          shader.Uniform
	uHP_Pixelated         shader.Uniform
	uHP_HQResample        shader.Uniform
	uHP_SDRWhiteNits      shader.Uniform

	gradeShaderOnce  sync.Once
	gradeShader      *shader.Shader
	gradeShaderReady atomic.Bool
	uHDRInput       shader.Uniform
	uCICPPrimaries  shader.Uniform
	uCICPTransfer   shader.Uniform
	uHasGainMap      shader.Uniform
	uGMBasePrimaries shader.Uniform
	uGMPrimaries     shader.Uniform
	uGMMin          shader.Uniform
	uGMMax          shader.Uniform
	uGMGammaInv     shader.Uniform
	uGMBaseOff      shader.Uniform
	uGMAltOff       shader.Uniform
	uExposure       shader.Uniform
	uContrast       shader.Uniform
	uHighlights     shader.Uniform
	uShadows        shader.Uniform
	uWhites         shader.Uniform
	uBlacks         shader.Uniform
	uWarmth         shader.Uniform
	uTint           shader.Uniform
	uVibrance       shader.Uniform
	uSaturation     shader.Uniform
	uClarity        shader.Uniform
	uDehaze         shader.Uniform
	uSharpness      shader.Uniform
	uVignette       shader.Uniform
	uHasCurve       shader.Uniform
	uHasHSL         shader.Uniform
	uHSL0           shader.Uniform
	uHSL1           shader.Uniform
	uHSL2           shader.Uniform
	uHSL3           shader.Uniform
	uHSL4           shader.Uniform
	uHSL5           shader.Uniform
	uSkipColorGrade shader.Uniform
	uHasHomog       shader.Uniform
	uHomog0         shader.Uniform
	uHomog1         shader.Uniform
	uHomog2         shader.Uniform
	uRotSteps       shader.Uniform
	uFlipH          shader.Uniform
	uFlipV          shader.Uniform
	uCropOrigin     shader.Uniform
	uCropSize       shader.Uniform
	uPixelated      shader.Uniform
	uHQResample     shader.Uniform
	uShowOriginal   shader.Uniform
	uSplitCompare   shader.Uniform
	uSplitPos       shader.Uniform
	uShowClipping   shader.Uniform
	uSDRWhiteNits   shader.Uniform
	uSrcScale       shader.Uniform

	warmupDummyOnce sync.Once
	warmupDummyBmp  *ui.Bitmap
)

func ensurePresentShader() {
	presentShaderOnce.Do(func() {
		presentShader = shader.MustCompile(presentShaderSrc)
		uPresRotSteps = presentShader.Uniform("RotSteps")
		uPresFlipH = presentShader.Uniform("FlipH")
		uPresFlipV = presentShader.Uniform("FlipV")
		uPresCropOrigin = presentShader.Uniform("CropOrigin")
		uPresCropSize = presentShader.Uniform("CropSize")
		uPresPixelated = presentShader.Uniform("Pixelated")
		uPresHQResample = presentShader.Uniform("HQResample")
		presentShaderReady.Store(true)
	})
}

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

func ensureHDRPresentShader() {
	hdrPresentShaderOnce.Do(func() {
		hdrPresentShader = shader.MustCompile(hdrPresentShaderSrc)
		uHP_HDRInput = hdrPresentShader.Uniform("HDRInput")
		uHP_CICPPrimaries = hdrPresentShader.Uniform("CICPPrimaries")
		uHP_CICPTransfer = hdrPresentShader.Uniform("CICPTransfer")
		uHP_HasGainMap = hdrPresentShader.Uniform("HasGainMap")
		uHP_GMBasePrimaries = hdrPresentShader.Uniform("GMBasePrimaries")
		uHP_GMPrimaries = hdrPresentShader.Uniform("GMPrimaries")
		uHP_GMMin = hdrPresentShader.Uniform("GMMin")
		uHP_GMMax = hdrPresentShader.Uniform("GMMax")
		uHP_GMGammaInv = hdrPresentShader.Uniform("GMGammaInv")
		uHP_GMBaseOff = hdrPresentShader.Uniform("GMBaseOff")
		uHP_GMAltOff = hdrPresentShader.Uniform("GMAltOff")
		uHP_RotSteps = hdrPresentShader.Uniform("RotSteps")
		uHP_FlipH = hdrPresentShader.Uniform("FlipH")
		uHP_FlipV = hdrPresentShader.Uniform("FlipV")
		uHP_CropOrigin = hdrPresentShader.Uniform("CropOrigin")
		uHP_CropSize = hdrPresentShader.Uniform("CropSize")
		uHP_Pixelated = hdrPresentShader.Uniform("Pixelated")
		uHP_HQResample = hdrPresentShader.Uniform("HQResample")
		uHP_SDRWhiteNits = hdrPresentShader.Uniform("SDRWhiteNits")
		hdrPresentShaderReady.Store(true)
	})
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

// shaderDXBCReady reports whether s's GPU bytecode has finished compiling or loading from disk cache.
// On backends without Compiled() (e.g. unpatched tests / non-Windows), returns true immediately.
func shaderDXBCReady(s *shader.Shader) bool {
	if s == nil {
		return false
	}
	if c, ok := any(s).(interface{ Compiled() bool }); ok {
		return c.Compiled()
	}
	return true
}

func ensureGradeShader() {
	gradeShaderOnce.Do(func() {
		gradeShader = shader.MustCompile(gradeShaderSrc)
		uHDRInput = gradeShader.Uniform("HDRInput")
		uCICPPrimaries = gradeShader.Uniform("CICPPrimaries")
		uCICPTransfer = gradeShader.Uniform("CICPTransfer")
		uHasGainMap = gradeShader.Uniform("HasGainMap")
		uGMBasePrimaries = gradeShader.Uniform("GMBasePrimaries")
		uGMPrimaries = gradeShader.Uniform("GMPrimaries")
		uGMMin = gradeShader.Uniform("GMMin")
		uGMMax = gradeShader.Uniform("GMMax")
		uGMGammaInv = gradeShader.Uniform("GMGammaInv")
		uGMBaseOff = gradeShader.Uniform("GMBaseOff")
		uGMAltOff = gradeShader.Uniform("GMAltOff")
		uExposure = gradeShader.Uniform("Exposure")
		uContrast = gradeShader.Uniform("Contrast")
		uHighlights = gradeShader.Uniform("Highlights")
		uShadows = gradeShader.Uniform("Shadows")
		uWhites = gradeShader.Uniform("Whites")
		uBlacks = gradeShader.Uniform("Blacks")
		uWarmth = gradeShader.Uniform("Warmth")
		uTint = gradeShader.Uniform("Tint")
		uVibrance = gradeShader.Uniform("Vibrance")
		uSaturation = gradeShader.Uniform("Saturation")
		uClarity = gradeShader.Uniform("Clarity")
		uDehaze = gradeShader.Uniform("Dehaze")
		uSharpness = gradeShader.Uniform("Sharpness")
		uVignette = gradeShader.Uniform("Vignette")
		uHasCurve = gradeShader.Uniform("HasCurve")
		uHasHSL = gradeShader.Uniform("HasHSL")
		uHSL0 = gradeShader.Uniform("HSL0")
		uHSL1 = gradeShader.Uniform("HSL1")
		uHSL2 = gradeShader.Uniform("HSL2")
		uHSL3 = gradeShader.Uniform("HSL3")
		uHSL4 = gradeShader.Uniform("HSL4")
		uHSL5 = gradeShader.Uniform("HSL5")
		uSkipColorGrade = gradeShader.Uniform("SkipColorGrade")
		uHasHomog = gradeShader.Uniform("HasHomog")
		uHomog0 = gradeShader.Uniform("Homog0")
		uHomog1 = gradeShader.Uniform("Homog1")
		uHomog2 = gradeShader.Uniform("Homog2")
		uRotSteps = gradeShader.Uniform("RotSteps")
		uFlipH = gradeShader.Uniform("FlipH")
		uFlipV = gradeShader.Uniform("FlipV")
		uCropOrigin = gradeShader.Uniform("CropOrigin")
		uCropSize = gradeShader.Uniform("CropSize")
		uPixelated = gradeShader.Uniform("Pixelated")
		uHQResample = gradeShader.Uniform("HQResample")
		uShowOriginal = gradeShader.Uniform("ShowOriginal")
		uSplitCompare = gradeShader.Uniform("SplitCompare")
		uSplitPos = gradeShader.Uniform("SplitPos")
		uShowClipping = gradeShader.Uniform("ShowClipping")
		uSDRWhiteNits = gradeShader.Uniform("SDRWhiteNits")
		uSrcScale = gradeShader.Uniform("SrcScale")
		gradeShaderReady.Store(true)
	})
}

// GradeShaderReady reports whether the grading shader AST/HLSL precompilation has finished.
func GradeShaderReady() bool {
	return gradeShaderReady.Load()
}

// PrecompileShaders compiles the Kage grading AST/HLSL off the main startup path.
func PrecompileShaders() {
	ensureGradeShader()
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
	presentVals        *shader.Values
	hdrPresentVals     *shader.Values
	vals               *shader.Values
	ShowClip           bool // Toggled via J shortcut or Histogram clipping indicators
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

func (g *GPUGrader) ensurePresentVals() *shader.Values {
	ensurePresentShader()
	if g.presentVals == nil {
		g.presentVals = presentShader.NewValues()
	}
	return g.presentVals
}

func (g *GPUGrader) ensureHDRPresentVals() *shader.Values {
	ensureHDRPresentShader()
	if g.hdrPresentVals == nil {
		g.hdrPresentVals = hdrPresentShader.NewValues()
	}
	return g.hdrPresentVals
}

// PopulateHDRPresentInputs configures the lightweight HDR viewer presentation shader
// (9-tap Catmull-Rom + 16-tap Lanczos-3 + EXR/PQ/HLG/GainMap) for unedited HDR viewing.
func (g *GPUGrader) PopulateHDRPresentInputs(
	bmp *ui.Bitmap,
	rotation90 int,
	flipH, flipV bool,
	pixelated bool,
	hqResample bool,
	crop CropRect,
) (*shader.Shader, *shader.Values, [4]*ui.Bitmap) {
	rot := ((rotation90 % 360) + 360) % 360
	crop.Clamp()
	flipHFlag, flipVFlag, pixFlag, hqFlag := float32(0), float32(0), float32(0), float32(0)
	if flipH {
		flipHFlag = 1
	}
	if flipV {
		flipVFlag = 1
	}
	if pixelated {
		pixFlag = 1
	}
	if hqResample {
		hqFlag = 1
	}
	hdrFlag := float32(0)
	if g.HDRInput {
		hdrFlag = 1
	}
	var gainMapFlag, gmBasePrim, gmPrim float32
	var gainBmp *ui.Bitmap
	var gmMin, gmMax, gmGammaInv, gmBaseOff, gmAltOff [3]float32
	if g.GainMap != nil && g.GainMap.Bitmap != nil {
		gainMapFlag = 1
		gainBmp = g.GainMap.Bitmap
		gmBasePrim = float32(g.GainMap.BasePrimaries)
		gmPrim = float32(g.GainMap.MathPrimaries)
		gmMin = g.GainMap.Min
		gmMax = g.GainMap.Max
		gmGammaInv = g.GainMap.GammaInv
		gmBaseOff = g.GainMap.BaseOffset
		gmAltOff = g.GainMap.AltOffset
	}
	vals := g.ensureHDRPresentVals()
	vals.
		Float(uHP_HDRInput, max(hdrFlag, float32(g.FloatMode))).
		Float(uHP_CICPPrimaries, float32(g.CICPPrimaries)).
		Float(uHP_CICPTransfer, float32(g.CICPTransfer)).
		Float(uHP_HasGainMap, gainMapFlag).
		Float(uHP_GMBasePrimaries, gmBasePrim).
		Float(uHP_GMPrimaries, gmPrim).
		Vec3(uHP_GMMin, gmMin[0], gmMin[1], gmMin[2]).
		Vec3(uHP_GMMax, gmMax[0], gmMax[1], gmMax[2]).
		Vec3(uHP_GMGammaInv, gmGammaInv[0], gmGammaInv[1], gmGammaInv[2]).
		Vec3(uHP_GMBaseOff, gmBaseOff[0], gmBaseOff[1], gmBaseOff[2]).
		Vec3(uHP_GMAltOff, gmAltOff[0], gmAltOff[1], gmAltOff[2]).
		Float(uHP_RotSteps, float32((rot/90)%4)).
		Float(uHP_FlipH, flipHFlag).
		Float(uHP_FlipV, flipVFlag).
		Vec2(uHP_CropOrigin, float32(crop.Left), float32(crop.Top)).
		Vec2(uHP_CropSize, float32(crop.Width()), float32(crop.Height())).
		Float(uHP_Pixelated, pixFlag).
		Float(uHP_HQResample, hqFlag).
		Float(uHP_SDRWhiteNits, radiance.DisplaySDRWhiteNits())
	return hdrPresentShader, vals, [4]*ui.Bitmap{bmp, gainBmp}
}

func (g *GPUGrader) ensureVals() *shader.Values {
	ensureGradeShader()
	if g.vals == nil {
		g.vals = gradeShader.NewValues()
	}
	return g.vals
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
	g.curveBmp = ui.NewBitmap(BuildCurveLUTImage(rec))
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
	vals := g.ensurePresentVals()
	vals.
		Float(uPresRotSteps, 0).
		Float(uPresFlipH, 0).
		Float(uPresFlipV, 0).
		Vec2(uPresCropOrigin, -2, -2).
		Vec2(uPresCropSize, 1, 1).
		Float(uPresPixelated, 0).
		Float(uPresHQResample, 0)
	presentShader.Draw(p, ui.Rect{X: 0, Y: 0, W: 1, H: 1}, shader.Options{
		Values: vals,
		Images: [4]*ui.Bitmap{warmupDummyBmp},
	})
	g.shaderWarmed.Store(true)
}

// PopulatePresentInputs configures the lightweight viewer presentation shader (9-tap Catmull-Rom +
// 16-tap anisotropic Lanczos-2 downscaler) for unedited SDR viewing and sharpness unit tests.
func (g *GPUGrader) PopulatePresentInputs(
	bmp *ui.Bitmap,
	rotation90 int,
	flipH, flipV bool,
	pixelated bool,
	hqResample bool,
	crop CropRect,
) (*shader.Shader, *shader.Values, [4]*ui.Bitmap) {
	rot := ((rotation90 % 360) + 360) % 360
	crop.Clamp()
	flipHFlag, flipVFlag, pixFlag, hqFlag := float32(0), float32(0), float32(0), float32(0)
	if flipH {
		flipHFlag = 1
	}
	if flipV {
		flipVFlag = 1
	}
	if pixelated {
		pixFlag = 1
	}
	if hqResample {
		hqFlag = 1
	}
	vals := g.ensurePresentVals()
	vals.
		Float(uPresRotSteps, float32((rot/90)%4)).
		Float(uPresFlipH, flipHFlag).
		Float(uPresFlipV, flipVFlag).
		Vec2(uPresCropOrigin, float32(crop.Left), float32(crop.Top)).
		Vec2(uPresCropSize, float32(crop.Width()), float32(crop.Height())).
		Float(uPresPixelated, pixFlag).
		Float(uPresHQResample, hqFlag)
	return presentShader, vals, [4]*ui.Bitmap{bmp}
}

// PopulateShaderInputs configures uniform Values and optional Curve/GainMap textures identically for runtime & parity tests.
func (g *GPUGrader) PopulateShaderInputs(
	bmp *ui.Bitmap,
	rawW, rawH int,
	recipe Recipe,
	rotation90 int,
	pixelated bool,
	showOriginal bool,
	crop CropRect,
) (*shader.Shader, *shader.Values, [4]*ui.Bitmap) {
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

	var skipGradeFlag, homogFlag, curveFlag, hslFlag, pixFlag, origFlag, splitFlag, flipHFlag, flipVFlag, clipFlag float32
	gradeRecipe := recipe
	if g.HDRInput || g.FloatMode == 2 || g.FloatMode == 3 {
		gradeRecipe.Exposure = 0
	}
	if !hasColor || !gradeRecipe.HasColorEdits() {
		skipGradeFlag = 1
	}
	if hasWarp {
		homogFlag = 1
	}
	var curveBmp *ui.Bitmap
	if hasColor && recipe.HasCurveEdits() {
		curveBmp = g.ensureCurveBitmap(recipe)
		if curveBmp != nil {
			curveFlag = 1
		}
	}
	if hasColor && recipe.HasHSLEdits() {
		hslFlag = 1
	}
	if pixelated {
		pixFlag = 1
	}
	if showOriginal {
		origFlag = 1
	}
	if recipe.SplitCompare && !showOriginal {
		splitFlag = 1
	}
	if recipe.FlipH {
		flipHFlag = 1
	}
	if recipe.FlipV {
		flipVFlag = 1
	}
	if g.ShowClip && !showOriginal {
		clipFlag = 1
	}

	rotSteps := float32(rot / 90)
	hdrFlag := float32(0)
	if g.HDRInput {
		hdrFlag = 1
	}

	var gainMapFlag, gmBasePrim, gmPrim float32
	var gainBmp *ui.Bitmap
	var gmMin, gmMax, gmGammaInv, gmBaseOff, gmAltOff [3]float32
	if g.GainMap != nil && g.GainMap.Bitmap != nil {
		gainMapFlag = 1
		gainBmp = g.GainMap.Bitmap
		gmBasePrim = float32(g.GainMap.BasePrimaries)
		gmPrim = float32(g.GainMap.MathPrimaries)
		gmMin = g.GainMap.Min
		gmMax = g.GainMap.Max
		gmGammaInv = g.GainMap.GammaInv
		gmBaseOff = g.GainMap.BaseOffset
		gmAltOff = g.GainMap.AltOffset
	}

	srcScale := float32(1.0)
	if bmp != nil {
		if bw, _ := bmp.Size(); bw > 0 && rawW > bw {
			srcScale = float32(rawW) / float32(bw)
		}
	}
	sdrWhite := radiance.DisplaySDRWhiteNits()

	vals := g.ensureVals()
	vals.
		Float(uHDRInput, max(hdrFlag, float32(g.FloatMode))).
		Float(uCICPPrimaries, float32(g.CICPPrimaries)).
		Float(uCICPTransfer, float32(g.CICPTransfer)).
		Float(uHasGainMap, gainMapFlag).
		Float(uGMBasePrimaries, gmBasePrim).
		Float(uGMPrimaries, gmPrim).
		Vec3(uGMMin, gmMin[0], gmMin[1], gmMin[2]).
		Vec3(uGMMax, gmMax[0], gmMax[1], gmMax[2]).
		Vec3(uGMGammaInv, gmGammaInv[0], gmGammaInv[1], gmGammaInv[2]).
		Vec3(uGMBaseOff, gmBaseOff[0], gmBaseOff[1], gmBaseOff[2]).
		Vec3(uGMAltOff, gmAltOff[0], gmAltOff[1], gmAltOff[2]).
		Float(uExposure, float32(recipe.Exposure)).
		Float(uContrast, float32(recipe.Contrast)).
		Float(uHighlights, float32(recipe.Highlights)).
		Float(uShadows, float32(recipe.Shadows)).
		Float(uWhites, float32(recipe.Whites)).
		Float(uBlacks, float32(recipe.Blacks)).
		Float(uWarmth, float32(recipe.Warmth)).
		Float(uTint, float32(recipe.Tint)).
		Float(uVibrance, float32(recipe.Vibrance)).
		Float(uSaturation, float32(recipe.Saturation)).
		Float(uClarity, float32(recipe.Clarity)).
		Float(uDehaze, float32(recipe.Dehaze)).
		Float(uSharpness, float32(recipe.Sharpness)).
		Float(uVignette, float32(recipe.Vignette)).
		Float(uHasCurve, curveFlag).
		Float(uHasHSL, hslFlag).
		Vec3(uHSL0, float32(recipe.HSL[0].Hue), float32(recipe.HSL[0].Sat), float32(recipe.HSL[0].Lum)).
		Vec3(uHSL1, float32(recipe.HSL[1].Hue), float32(recipe.HSL[1].Sat), float32(recipe.HSL[1].Lum)).
		Vec3(uHSL2, float32(recipe.HSL[2].Hue), float32(recipe.HSL[2].Sat), float32(recipe.HSL[2].Lum)).
		Vec3(uHSL3, float32(recipe.HSL[3].Hue), float32(recipe.HSL[3].Sat), float32(recipe.HSL[3].Lum)).
		Vec3(uHSL4, float32(recipe.HSL[4].Hue), float32(recipe.HSL[4].Sat), float32(recipe.HSL[4].Lum)).
		Vec3(uHSL5, float32(recipe.HSL[5].Hue), float32(recipe.HSL[5].Sat), float32(recipe.HSL[5].Lum)).
		Float(uSkipColorGrade, skipGradeFlag).
		Float(uHasHomog, homogFlag).
		Vec3(uHomog0, float32(h0[0]), float32(h0[1]), float32(h0[2])).
		Vec3(uHomog1, float32(h1[0]), float32(h1[1]), float32(h1[2])).
		Vec3(uHomog2, float32(h2[0]), float32(h2[1]), float32(h2[2])).
		Float(uRotSteps, rotSteps).
		Float(uFlipH, flipHFlag).
		Float(uFlipV, flipVFlag).
		Vec2(uCropOrigin, float32(crop.Left), float32(crop.Top)).
		Vec2(uCropSize, float32(crop.Width()), float32(crop.Height())).
		Float(uPixelated, pixFlag).
		Float(uHQResample, 0).
		Float(uShowOriginal, origFlag).
		Float(uSplitCompare, splitFlag).
		Float(uSplitPos, float32(recipe.SplitPos)).
		Float(uShowClipping, clipFlag).
		Float(uSDRWhiteNits, sdrWhite).
		Float(uSrcScale, srcScale)

	return gradeShader, vals, [4]*ui.Bitmap{bmp, curveBmp, gainBmp}
}

// SetHQResample toggles GPU Catmull-Rom bicubic / footprint sampling on vals.
func SetHQResample(vals *shader.Values, enabled bool) {
	ensureGradeShader()
	if vals == nil {
		return
	}
	if enabled {
		vals.Float(uHQResample, 1)
	} else {
		vals.Float(uHQResample, 0)
	}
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

	dpiScale := float64(max(p.Scale(), 1.0))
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

	presentReady := presentShaderReady.Load() && shaderDXBCReady(presentShader)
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

	if usePresentOnly {
		sh, vals, imgs := g.PopulatePresentInputs(bmp, rotation90, recipe.FlipH, recipe.FlipV, pixelated, true, crop)
		g.drewFallback.Store(false)
		g.shaderWarmed.Store(true)
		sh.Draw(p, dst, shader.Options{
			Values: vals,
			Images: imgs,
		})
		return
	}

	if useHDRPresent {
		hdrReady := hdrPresentShaderReady.Load() && shaderDXBCReady(hdrPresentShader)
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
			if presentShaderReady.Load() && shaderDXBCReady(presentShader) {
				sh, vals, imgs := g.PopulatePresentInputs(fallback, rotation90, recipe.FlipH, recipe.FlipV, pixelated, true, crop)
				sh.Draw(p, dst, shader.Options{Values: vals, Images: imgs})
				return
			}
			p.Image(fallback, dst, ui.FillBox)
			return
		}
		sh, vals, imgs := g.PopulateHDRPresentInputs(bmp, rotation90, recipe.FlipH, recipe.FlipV, pixelated, true, crop)
		g.drewFallback.Store(false)
		g.shaderWarmed.Store(true)
		sh.Draw(p, dst, shader.Options{
			Values: vals,
			Images: imgs,
		})
		return
	}

	if p.Accelerated() && (!gradeShaderReady.Load() || !shaderDXBCReady(gradeShader)) {
		if !gradeShaderReady.Load() {
			go ensureGradeShader()
		}
		fallback := g.SDRFallbackBmp
		if fallback == nil {
			fallback = bmp
		}
		g.drewFallback.Store(true)
		p.After(24 * time.Millisecond)
		if presentShaderReady.Load() && shaderDXBCReady(presentShader) {
			sh, vals, imgs := g.PopulatePresentInputs(fallback, rotation90, recipe.FlipH, recipe.FlipV, pixelated, true, crop)
			sh.Draw(p, dst, shader.Options{Values: vals, Images: imgs})
			return
		}
		p.Image(fallback, dst, ui.FillBox)
		return
	}

	sh, vals, imgs := g.PopulateShaderInputs(bmp, rawW, rawH, recipe, rotation90, pixelated, showOriginal, crop)
	vals.Float(uHQResample, 1)
	g.drewFallback.Store(false)
	g.shaderWarmed.Store(true)
	sh.Draw(p, dst, shader.Options{
		Values: vals,
		Images: imgs,
	})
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
	for y := 0; y < h; y++ {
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
	g.swCacheSrc = src
	g.swCacheRecipe = recipe
	g.swCacheCrop = crop
	g.swCacheRot = rot
	g.swCacheFlipH = recipe.FlipH
	g.swCacheFlipV = recipe.FlipV
	g.swCacheBmp = ui.NewBitmap(out)
	return g.swCacheBmp
}
