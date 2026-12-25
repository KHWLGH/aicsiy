//go:build !aicsiy_precompiled_shaders

package editor

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

//go:embed present.kage
var presentShaderSrc string

//go:embed hdr_present.kage
var hdrPresentShaderSrc string

//go:embed grade.kage
var gradeShaderSrc string

type shaderVals = shader.Values

var (
	presentShader   *shader.Shader
	uPresRotSteps   shader.Uniform
	uPresFlipH      shader.Uniform
	uPresFlipV      shader.Uniform
	uPresCropOrigin shader.Uniform
	uPresCropSize   shader.Uniform
	uPresPixelated  shader.Uniform
	uPresHQResample shader.Uniform
	uPresSrcStepX       shader.Uniform
	uPresSrcStepY       shader.Uniform
	uPresHasDisplayLUT  shader.Uniform
	uPresDisplayLUTSize shader.Uniform

	hdrPresentShader    *shader.Shader
	uHP_HDRInput        shader.Uniform
	uHP_CICPPrimaries   shader.Uniform
	uHP_CICPTransfer    shader.Uniform
	uHP_HasGainMap      shader.Uniform
	uHP_GMBasePrimaries shader.Uniform
	uHP_GMPrimaries     shader.Uniform
	uHP_GMMin           shader.Uniform
	uHP_GMMax           shader.Uniform
	uHP_GMGammaInv      shader.Uniform
	uHP_GMBaseOff       shader.Uniform
	uHP_GMAltOff        shader.Uniform
	uHP_GMBaseHeadroom  shader.Uniform
	uHP_GMAltHeadroom   shader.Uniform
	uHP_GMBaseIsHDR     shader.Uniform
	uHP_DisplayHeadroom shader.Uniform
	uHP_RotSteps        shader.Uniform
	uHP_FlipH           shader.Uniform
	uHP_FlipV           shader.Uniform
	uHP_CropOrigin      shader.Uniform
	uHP_CropSize        shader.Uniform
	uHP_Pixelated       shader.Uniform
	uHP_HQResample      shader.Uniform
	uHP_SDRWhiteNits    shader.Uniform
	uHP_SrcStepX       shader.Uniform
	uHP_SrcStepY       shader.Uniform
	uHP_HasDisplayLUT  shader.Uniform
	uHP_DisplayLUTSize shader.Uniform

	gradeShader        *shader.Shader
	uHDRInput          shader.Uniform
	uCICPPrimaries     shader.Uniform
	uCICPTransfer      shader.Uniform
	uHasGainMap        shader.Uniform
	uGMBasePrimaries   shader.Uniform
	uGMPrimaries       shader.Uniform
	uGMMin             shader.Uniform
	uGMMax             shader.Uniform
	uGMGammaInv        shader.Uniform
	uGMBaseOff         shader.Uniform
	uGMAltOff          shader.Uniform
	uGMBaseHeadroom    shader.Uniform
	uGMAltHeadroom     shader.Uniform
	uGMBaseIsHDR       shader.Uniform
	uDisplayHeadroom   shader.Uniform
	uExposure          shader.Uniform
	uContrast          shader.Uniform
	uHighlights        shader.Uniform
	uShadows           shader.Uniform
	uWhites            shader.Uniform
	uBlacks            shader.Uniform
	uWarmth            shader.Uniform
	uTint              shader.Uniform
	uVibrance          shader.Uniform
	uSaturation        shader.Uniform
	uClarity           shader.Uniform
	uDehaze            shader.Uniform
	uSharpness         shader.Uniform
	uVignette          shader.Uniform
	uDenoise           shader.Uniform
	uGrain             shader.Uniform
	uHasCurve          shader.Uniform
	uHasHSL            shader.Uniform
	uHSL0              shader.Uniform
	uHSL1              shader.Uniform
	uHSL2              shader.Uniform
	uHSL3              shader.Uniform
	uHSL4              shader.Uniform
	uHSL5              shader.Uniform
	uHSL6              shader.Uniform
	uHSL7              shader.Uniform
	uHasLUT            shader.Uniform
	uLUTSize           shader.Uniform
	uLUTIntensity      shader.Uniform
	uLUTDomainMin      shader.Uniform
	uLUTDomainMax      shader.Uniform
	uSpotHealCount     shader.Uniform
	uOrientedAspect    shader.Uniform
	uSpotDst           shader.Uniform
	uSpotSrc           shader.Uniform
	uSkipColorGrade    shader.Uniform
	uHasHomog          shader.Uniform
	uHomog0            shader.Uniform
	uHomog1            shader.Uniform
	uHomog2            shader.Uniform
	uRotSteps          shader.Uniform
	uFlipH             shader.Uniform
	uFlipV             shader.Uniform
	uCropOrigin        shader.Uniform
	uCropSize          shader.Uniform
	uPixelated         shader.Uniform
	uHQResample        shader.Uniform
	uShowOriginal      shader.Uniform
	uSplitCompare      shader.Uniform
	uSplitPos          shader.Uniform
	uShowClipping      shader.Uniform
	uShowShadowClip    shader.Uniform
	uShowHighlightClip shader.Uniform
	uSDRWhiteNits      shader.Uniform
	uSrcScale          shader.Uniform
	uSrcStepX          shader.Uniform
	uSrcStepY          shader.Uniform
	uHasDisplayLUT     shader.Uniform
	uDisplayLUTSize    shader.Uniform
	uDisplayLUTRowOff  shader.Uniform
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
		uPresSrcStepX = presentShader.Uniform("SrcStepX")
		uPresSrcStepY = presentShader.Uniform("SrcStepY")
		uPresHasDisplayLUT = presentShader.Uniform("HasDisplayLUT")
		uPresDisplayLUTSize = presentShader.Uniform("DisplayLUTSize")
		presentShaderReady.Store(true)
	})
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
		uHP_GMBaseHeadroom = hdrPresentShader.Uniform("GMBaseHeadroom")
		uHP_GMAltHeadroom = hdrPresentShader.Uniform("GMAltHeadroom")
		uHP_GMBaseIsHDR = hdrPresentShader.Uniform("GMBaseIsHDR")
		uHP_DisplayHeadroom = hdrPresentShader.Uniform("DisplayHeadroom")
		uHP_RotSteps = hdrPresentShader.Uniform("RotSteps")
		uHP_FlipH = hdrPresentShader.Uniform("FlipH")
		uHP_FlipV = hdrPresentShader.Uniform("FlipV")
		uHP_CropOrigin = hdrPresentShader.Uniform("CropOrigin")
		uHP_CropSize = hdrPresentShader.Uniform("CropSize")
		uHP_Pixelated = hdrPresentShader.Uniform("Pixelated")
		uHP_HQResample = hdrPresentShader.Uniform("HQResample")
		uHP_SDRWhiteNits = hdrPresentShader.Uniform("SDRWhiteNits")
		uHP_SrcStepX = hdrPresentShader.Uniform("SrcStepX")
		uHP_SrcStepY = hdrPresentShader.Uniform("SrcStepY")
		uHP_HasDisplayLUT = hdrPresentShader.Uniform("HasDisplayLUT")
		uHP_DisplayLUTSize = hdrPresentShader.Uniform("DisplayLUTSize")
		hdrPresentShaderReady.Store(true)
	})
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
		uGMBaseHeadroom = gradeShader.Uniform("GMBaseHeadroom")
		uGMAltHeadroom = gradeShader.Uniform("GMAltHeadroom")
		uGMBaseIsHDR = gradeShader.Uniform("GMBaseIsHDR")
		uDisplayHeadroom = gradeShader.Uniform("DisplayHeadroom")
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
		uDenoise = gradeShader.Uniform("Denoise")
		uGrain = gradeShader.Uniform("Grain")
		uHasCurve = gradeShader.Uniform("HasCurve")
		uHasHSL = gradeShader.Uniform("HasHSL")
		uHSL0 = gradeShader.Uniform("HSL0")
		uHSL1 = gradeShader.Uniform("HSL1")
		uHSL2 = gradeShader.Uniform("HSL2")
		uHSL3 = gradeShader.Uniform("HSL3")
		uHSL4 = gradeShader.Uniform("HSL4")
		uHSL5 = gradeShader.Uniform("HSL5")
		uHSL6 = gradeShader.Uniform("HSL6")
		uHSL7 = gradeShader.Uniform("HSL7")
		uHasLUT = gradeShader.Uniform("HasLUT")
		uLUTSize = gradeShader.Uniform("LUTSize")
		uLUTIntensity = gradeShader.Uniform("LUTIntensity")
		uLUTDomainMin = gradeShader.Uniform("LUTDomainMin")
		uLUTDomainMax = gradeShader.Uniform("LUTDomainMax")
		uSpotHealCount = gradeShader.Uniform("SpotHealCount")
		uOrientedAspect = gradeShader.Uniform("OrientedAspect")
		uSpotDst = gradeShader.Uniform("SpotDst")
		uSpotSrc = gradeShader.Uniform("SpotSrc")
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
		uShowShadowClip = gradeShader.Uniform("ShowShadowClip")
		uShowHighlightClip = gradeShader.Uniform("ShowHighlightClip")
		uSDRWhiteNits = gradeShader.Uniform("SDRWhiteNits")
		uSrcScale = gradeShader.Uniform("SrcScale")
		uSrcStepX = gradeShader.Uniform("SrcStepX")
		uSrcStepY = gradeShader.Uniform("SrcStepY")
		uHasDisplayLUT = gradeShader.Uniform("HasDisplayLUT")
		uDisplayLUTSize = gradeShader.Uniform("DisplayLUTSize")
		uDisplayLUTRowOff = gradeShader.Uniform("DisplayLUTRowOff")
		gradeShaderReady.Store(true)
	})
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

func presentShaderDXBCReady() bool    { return shaderDXBCReady(presentShader) }
func hdrPresentShaderDXBCReady() bool { return shaderDXBCReady(hdrPresentShader) }
func gradeShaderDXBCReady() bool      { return shaderDXBCReady(gradeShader) }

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

func (g *GPUGrader) ensureVals() *shader.Values {
	ensureGradeShader()
	if g.vals == nil {
		g.vals = gradeShader.NewValues()
	}
	return g.vals
}

func fillPresentKageVals(vals *shader.Values, u presentUniforms) {
	vals.
		Float(uPresRotSteps, u.rotSteps).
		Float(uPresFlipH, u.flipH).
		Float(uPresFlipV, u.flipV).
		Vec2(uPresCropOrigin, u.cropOrigin[0], u.cropOrigin[1]).
		Vec2(uPresCropSize, u.cropSize[0], u.cropSize[1]).
		Float(uPresPixelated, u.pixelated).
		Float(uPresHQResample, u.hqResample).
		Vec2(uPresSrcStepX, u.srcStepX[0], u.srcStepX[1]).
		Vec2(uPresSrcStepY, u.srcStepY[0], u.srcStepY[1]).
		Float(uPresHasDisplayLUT, u.hasDisplayLUT).
		Float(uPresDisplayLUTSize, u.displayLUTSize)
}

func fillHDRPresentKageVals(vals *shader.Values, u hdrPresentUniforms) {
	vals.
		Float(uHP_HDRInput, u.hdrInput).
		Float(uHP_CICPPrimaries, u.cicpPrimaries).
		Float(uHP_CICPTransfer, u.cicpTransfer).
		Float(uHP_HasGainMap, u.hasGainMap).
		Float(uHP_GMBasePrimaries, u.gmBasePrimaries).
		Float(uHP_GMPrimaries, u.gmPrimaries).
		Vec3(uHP_GMMin, u.gmMin[0], u.gmMin[1], u.gmMin[2]).
		Vec3(uHP_GMMax, u.gmMax[0], u.gmMax[1], u.gmMax[2]).
		Vec3(uHP_GMGammaInv, u.gmGammaInv[0], u.gmGammaInv[1], u.gmGammaInv[2]).
		Vec3(uHP_GMBaseOff, u.gmBaseOff[0], u.gmBaseOff[1], u.gmBaseOff[2]).
		Vec3(uHP_GMAltOff, u.gmAltOff[0], u.gmAltOff[1], u.gmAltOff[2]).
		Float(uHP_GMBaseHeadroom, u.gmBaseHeadroom).
		Float(uHP_GMAltHeadroom, u.gmAltHeadroom).
		Float(uHP_GMBaseIsHDR, u.gmBaseIsHDR).
		Float(uHP_DisplayHeadroom, u.displayHeadroom).
		Float(uHP_RotSteps, u.rotSteps).
		Float(uHP_FlipH, u.flipH).
		Float(uHP_FlipV, u.flipV).
		Vec2(uHP_CropOrigin, u.cropOrigin[0], u.cropOrigin[1]).
		Vec2(uHP_CropSize, u.cropSize[0], u.cropSize[1]).
		Float(uHP_Pixelated, u.pixelated).
		Float(uHP_HQResample, u.hqResample).
		Float(uHP_SDRWhiteNits, u.sdrWhiteNits).
		Vec2(uHP_SrcStepX, u.srcStepX[0], u.srcStepX[1]).
		Vec2(uHP_SrcStepY, u.srcStepY[0], u.srcStepY[1]).
		Float(uHP_HasDisplayLUT, u.hasDisplayLUT).
		Float(uHP_DisplayLUTSize, u.displayLUTSize)
}

func fillGradeKageVals(vals *shader.Values, u gradeUniforms) {
	vals.
		Float(uHDRInput, u.hdrInput).
		Float(uCICPPrimaries, u.cicpPrimaries).
		Float(uCICPTransfer, u.cicpTransfer).
		Float(uHasGainMap, u.hasGainMap).
		Float(uGMBasePrimaries, u.gmBasePrimaries).
		Float(uGMPrimaries, u.gmPrimaries).
		Vec3(uGMMin, u.gmMin[0], u.gmMin[1], u.gmMin[2]).
		Vec3(uGMMax, u.gmMax[0], u.gmMax[1], u.gmMax[2]).
		Vec3(uGMGammaInv, u.gmGammaInv[0], u.gmGammaInv[1], u.gmGammaInv[2]).
		Vec3(uGMBaseOff, u.gmBaseOff[0], u.gmBaseOff[1], u.gmBaseOff[2]).
		Vec3(uGMAltOff, u.gmAltOff[0], u.gmAltOff[1], u.gmAltOff[2]).
		Float(uGMBaseHeadroom, u.gmBaseHeadroom).
		Float(uGMAltHeadroom, u.gmAltHeadroom).
		Float(uGMBaseIsHDR, u.gmBaseIsHDR).
		Float(uDisplayHeadroom, u.displayHeadroom).
		Float(uExposure, u.exposure).
		Float(uContrast, u.contrast).
		Float(uHighlights, u.highlights).
		Float(uShadows, u.shadows).
		Float(uWhites, u.whites).
		Float(uBlacks, u.blacks).
		Float(uWarmth, u.warmth).
		Float(uTint, u.tint).
		Float(uVibrance, u.vibrance).
		Float(uSaturation, u.saturation).
		Float(uClarity, u.clarity).
		Float(uDehaze, u.dehaze).
		Float(uSharpness, u.sharpness).
		Float(uVignette, u.vignette).
		Float(uDenoise, u.denoise).
		Float(uGrain, u.grain).
		Float(uHasCurve, u.hasCurve).
		Float(uHasHSL, u.hasHSL).
		Vec3(uHSL0, u.hsl[0][0], u.hsl[0][1], u.hsl[0][2]).
		Vec3(uHSL1, u.hsl[1][0], u.hsl[1][1], u.hsl[1][2]).
		Vec3(uHSL2, u.hsl[2][0], u.hsl[2][1], u.hsl[2][2]).
		Vec3(uHSL3, u.hsl[3][0], u.hsl[3][1], u.hsl[3][2]).
		Vec3(uHSL4, u.hsl[4][0], u.hsl[4][1], u.hsl[4][2]).
		Vec3(uHSL5, u.hsl[5][0], u.hsl[5][1], u.hsl[5][2]).
		Vec3(uHSL6, u.hsl[6][0], u.hsl[6][1], u.hsl[6][2]).
		Vec3(uHSL7, u.hsl[7][0], u.hsl[7][1], u.hsl[7][2]).
		Float(uHasLUT, u.hasLUT).
		Float(uLUTSize, u.lutSize).
		Float(uLUTIntensity, u.lutIntensity).
		Vec3(uLUTDomainMin, u.lutDomainMin[0], u.lutDomainMin[1], u.lutDomainMin[2]).
		Vec3(uLUTDomainMax, u.lutDomainMax[0], u.lutDomainMax[1], u.lutDomainMax[2]).
		Float(uSpotHealCount, u.spotHealCount).
		Float(uOrientedAspect, u.orientedAspect).
		Floats(uSpotDst, u.spotDst[:]...).
		Floats(uSpotSrc, u.spotSrc[:]...).
		Float(uSkipColorGrade, u.skipColorGrade).
		Float(uHasHomog, u.hasHomog).
		Vec3(uHomog0, u.homog0[0], u.homog0[1], u.homog0[2]).
		Vec3(uHomog1, u.homog1[0], u.homog1[1], u.homog1[2]).
		Vec3(uHomog2, u.homog2[0], u.homog2[1], u.homog2[2]).
		Float(uRotSteps, u.rotSteps).
		Float(uFlipH, u.flipH).
		Float(uFlipV, u.flipV).
		Vec2(uCropOrigin, u.cropOrigin[0], u.cropOrigin[1]).
		Vec2(uCropSize, u.cropSize[0], u.cropSize[1]).
		Float(uPixelated, u.pixelated).
		Float(uHQResample, u.hqResample).
		Float(uShowOriginal, u.showOriginal).
		Float(uSplitCompare, u.splitCompare).
		Float(uSplitPos, u.splitPos).
		Float(uShowClipping, u.showClipping).
		Float(uShowShadowClip, u.showShadowClip).
		Float(uShowHighlightClip, u.showHighlightClip).
		Float(uSDRWhiteNits, u.sdrWhiteNits).
		Float(uSrcScale, u.srcScale).
		Vec2(uSrcStepX, u.srcStepX[0], u.srcStepX[1]).
		Vec2(uSrcStepY, u.srcStepY[0], u.srcStepY[1]).
		Float(uHasDisplayLUT, u.hasDisplayLUT).
		Float(uDisplayLUTSize, u.displayLUTSize).
		Float(uDisplayLUTRowOff, u.displayLUTRowOff)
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
	u, imgs := g.computeHDRPresentUniforms(bmp, rotation90, flipH, flipV, pixelated, hqResample, crop)
	vals := g.ensureHDRPresentVals()
	fillHDRPresentKageVals(vals, u)
	return hdrPresentShader, vals, imgs
}

// PopulatePresentInputs configures the lightweight viewer presentation shader (9-tap Catmull-Rom +
// 16-tap anisotropic Lanczos-3 downscaler) for unedited SDR viewing and sharpness unit tests.
func (g *GPUGrader) PopulatePresentInputs(
	bmp *ui.Bitmap,
	rotation90 int,
	flipH, flipV bool,
	pixelated bool,
	hqResample bool,
	crop CropRect,
) (*shader.Shader, *shader.Values, [4]*ui.Bitmap) {
	u, imgs := g.computePresentUniforms(bmp, rotation90, flipH, flipV, pixelated, hqResample, crop)
	vals := g.ensurePresentVals()
	fillPresentKageVals(vals, u)
	return presentShader, vals, imgs
}

// PopulateShaderInputs configures uniform Values and optional Curve/GainMap/LUT textures identically for runtime & parity tests.
func (g *GPUGrader) PopulateShaderInputs(
	bmp *ui.Bitmap,
	rawW, rawH int,
	recipe Recipe,
	rotation90 int,
	pixelated bool,
	showOriginal bool,
	crop CropRect,
) (*shader.Shader, *shader.Values, [4]*ui.Bitmap) {
	u, imgs := g.computeGradeUniforms(bmp, rawW, rawH, recipe, rotation90, pixelated, showOriginal, crop, 0)
	vals := g.ensureVals()
	fillGradeKageVals(vals, u)
	return gradeShader, vals, imgs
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

func (g *GPUGrader) drawPresentRaw(p *ui.Painter, dst ui.Rect, u presentUniforms, imgs [4]*ui.Bitmap) {
	vals := g.ensurePresentVals()
	fillPresentKageVals(vals, u)
	presentShader.Draw(p, dst, shader.Options{
		Values: vals,
		Images: imgs,
	})
}

func (g *GPUGrader) drawHDRPresentRaw(p *ui.Painter, dst ui.Rect, u hdrPresentUniforms, imgs [4]*ui.Bitmap) {
	vals := g.ensureHDRPresentVals()
	fillHDRPresentKageVals(vals, u)
	hdrPresentShader.Draw(p, dst, shader.Options{
		Values: vals,
		Images: imgs,
	})
}

func (g *GPUGrader) drawGradeRaw(p *ui.Painter, dst ui.Rect, u gradeUniforms, imgs [4]*ui.Bitmap) {
	vals := g.ensureVals()
	fillGradeKageVals(vals, u)
	gradeShader.Draw(p, dst, shader.Options{
		Values: vals,
		Images: imgs,
	})
}
