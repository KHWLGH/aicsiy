//go:build aicsiy_precompiled_shaders

package editor

import (
	"bytes"
	"compress/flate"
	"io"
	"math"

	"github.com/egoist/mygo/ui"
)

type shaderVals struct {
	words []uint32
}

func (v *shaderVals) setFloat(off int, x float32) {
	v.words[off] = math.Float32bits(x)
}

func (v *shaderVals) setVec2(off int, x, y float32) {
	v.words[off] = math.Float32bits(x)
	v.words[off+1] = math.Float32bits(y)
}

func (v *shaderVals) setVec3(off int, x, y, z float32) {
	v.words[off] = math.Float32bits(x)
	v.words[off+1] = math.Float32bits(y)
	v.words[off+2] = math.Float32bits(z)
}

func (v *shaderVals) setFloats(off int, xs []float32) {
	for i, x := range xs {
		v.words[off+i] = math.Float32bits(x)
	}
}

var (
	presentPreShader    *ui.PrecompiledShader
	hdrPresentPreShader *ui.PrecompiledShader
	gradePreShader      *ui.PrecompiledShader
)

func inflateShaderBytes(data []byte) []byte {
	if len(data) == 0 {
		return nil
	}
	r := flate.NewReader(bytes.NewReader(data))
	out, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil {
		panic("editor: corrupt precompiled shader payload: " + err.Error())
	}
	return out
}

func newPrecompiledEditorShader(b precompiledShaderBlob) *ui.PrecompiledShader {
	return ui.NewPrecompiledShader(ui.PrecompiledShaderSpec{
		Name:     b.name,
		HLSL:     string(inflateShaderBytes(b.hlslFlate)),
		DXBC:     inflateShaderBytes(b.dxbcFlate),
		DXBCSum:  b.dxbcSum,
		Lanes:    b.lanes,
		CBSize:   b.cbSize,
		Words:    b.words,
		Backdrop: b.backdrop,
	})
}

func ensurePresentShader() {
	presentShaderOnce.Do(func() {
		presentPreShader = newPrecompiledEditorShader(prePresentSpec)
		presentShaderReady.Store(true)
	})
}

func ensureHDRPresentShader() {
	hdrPresentShaderOnce.Do(func() {
		hdrPresentPreShader = newPrecompiledEditorShader(preHDRPresentSpec)
		hdrPresentShaderReady.Store(true)
	})
}

func ensureGradeShader() {
	gradeShaderOnce.Do(func() {
		gradePreShader = newPrecompiledEditorShader(preGradeSpec)
		gradeShaderReady.Store(true)
	})
}

func presentShaderDXBCReady() bool    { return presentPreShader != nil && presentPreShader.Compiled() }
func hdrPresentShaderDXBCReady() bool { return hdrPresentPreShader != nil && hdrPresentPreShader.Compiled() }
func gradeShaderDXBCReady() bool      { return gradePreShader != nil && gradePreShader.Compiled() }

func (g *GPUGrader) ensurePresentVals() *shaderVals {
	ensurePresentShader()
	if g.presentVals == nil {
		g.presentVals = &shaderVals{words: make([]uint32, prePresentSpec.words)}
	}
	return g.presentVals
}

func (g *GPUGrader) ensureHDRPresentVals() *shaderVals {
	ensureHDRPresentShader()
	if g.hdrPresentVals == nil {
		g.hdrPresentVals = &shaderVals{words: make([]uint32, preHDRPresentSpec.words)}
	}
	return g.hdrPresentVals
}

func (g *GPUGrader) ensureVals() *shaderVals {
	ensureGradeShader()
	if g.vals == nil {
		g.vals = &shaderVals{words: make([]uint32, preGradeSpec.words)}
	}
	return g.vals
}

func (g *GPUGrader) drawPresentRaw(p *ui.Painter, dst ui.Rect, u presentUniforms, imgs [4]*ui.Bitmap) {
	v := g.ensurePresentVals()
	v.setFloat(prePresent_RotSteps, u.rotSteps)
	v.setFloat(prePresent_FlipH, u.flipH)
	v.setFloat(prePresent_FlipV, u.flipV)
	v.setVec2(prePresent_CropOrigin, u.cropOrigin[0], u.cropOrigin[1])
	v.setVec2(prePresent_CropSize, u.cropSize[0], u.cropSize[1])
	v.setFloat(prePresent_Pixelated, u.pixelated)
	v.setFloat(prePresent_HQResample, u.hqResample)
	v.setVec2(prePresent_SrcStepX, u.srcStepX[0], u.srcStepX[1])
	v.setVec2(prePresent_SrcStepY, u.srcStepY[0], u.srcStepY[1])
	v.setFloat(prePresent_HasDisplayLUT, u.hasDisplayLUT)
	v.setFloat(prePresent_DisplayLUTSize, u.displayLUTSize)
	presentPreShader.Draw(p, dst, 0, 0, v.words, imgs)
}

func (g *GPUGrader) drawHDRPresentRaw(p *ui.Painter, dst ui.Rect, u hdrPresentUniforms, imgs [4]*ui.Bitmap) {
	v := g.ensureHDRPresentVals()
	v.setFloat(preHDRPresent_HDRInput, u.hdrInput)
	v.setFloat(preHDRPresent_CICPPrimaries, u.cicpPrimaries)
	v.setFloat(preHDRPresent_CICPTransfer, u.cicpTransfer)
	v.setFloat(preHDRPresent_HasGainMap, u.hasGainMap)
	v.setFloat(preHDRPresent_GMBasePrimaries, u.gmBasePrimaries)
	v.setFloat(preHDRPresent_GMPrimaries, u.gmPrimaries)
	v.setVec3(preHDRPresent_GMMin, u.gmMin[0], u.gmMin[1], u.gmMin[2])
	v.setVec3(preHDRPresent_GMMax, u.gmMax[0], u.gmMax[1], u.gmMax[2])
	v.setVec3(preHDRPresent_GMGammaInv, u.gmGammaInv[0], u.gmGammaInv[1], u.gmGammaInv[2])
	v.setVec3(preHDRPresent_GMBaseOff, u.gmBaseOff[0], u.gmBaseOff[1], u.gmBaseOff[2])
	v.setVec3(preHDRPresent_GMAltOff, u.gmAltOff[0], u.gmAltOff[1], u.gmAltOff[2])
	v.setFloat(preHDRPresent_GMBaseHeadroom, u.gmBaseHeadroom)
	v.setFloat(preHDRPresent_GMAltHeadroom, u.gmAltHeadroom)
	v.setFloat(preHDRPresent_GMBaseIsHDR, u.gmBaseIsHDR)
	v.setFloat(preHDRPresent_DisplayHeadroom, u.displayHeadroom)
	v.setFloat(preHDRPresent_RotSteps, u.rotSteps)
	v.setFloat(preHDRPresent_FlipH, u.flipH)
	v.setFloat(preHDRPresent_FlipV, u.flipV)
	v.setVec2(preHDRPresent_CropOrigin, u.cropOrigin[0], u.cropOrigin[1])
	v.setVec2(preHDRPresent_CropSize, u.cropSize[0], u.cropSize[1])
	v.setFloat(preHDRPresent_Pixelated, u.pixelated)
	v.setFloat(preHDRPresent_HQResample, u.hqResample)
	v.setFloat(preHDRPresent_SDRWhiteNits, u.sdrWhiteNits)
	v.setVec2(preHDRPresent_SrcStepX, u.srcStepX[0], u.srcStepX[1])
	v.setVec2(preHDRPresent_SrcStepY, u.srcStepY[0], u.srcStepY[1])
	v.setFloat(preHDRPresent_HasDisplayLUT, u.hasDisplayLUT)
	v.setFloat(preHDRPresent_DisplayLUTSize, u.displayLUTSize)
	hdrPresentPreShader.Draw(p, dst, 0, 0, v.words, imgs)
}

func (g *GPUGrader) drawGradeRaw(p *ui.Painter, dst ui.Rect, u gradeUniforms, imgs [4]*ui.Bitmap) {
	v := g.ensureVals()
	v.setFloat(preGrade_HDRInput, u.hdrInput)
	v.setFloat(preGrade_CICPPrimaries, u.cicpPrimaries)
	v.setFloat(preGrade_CICPTransfer, u.cicpTransfer)
	v.setFloat(preGrade_HasGainMap, u.hasGainMap)
	v.setFloat(preGrade_GMBasePrimaries, u.gmBasePrimaries)
	v.setFloat(preGrade_GMPrimaries, u.gmPrimaries)
	v.setVec3(preGrade_GMMin, u.gmMin[0], u.gmMin[1], u.gmMin[2])
	v.setVec3(preGrade_GMMax, u.gmMax[0], u.gmMax[1], u.gmMax[2])
	v.setVec3(preGrade_GMGammaInv, u.gmGammaInv[0], u.gmGammaInv[1], u.gmGammaInv[2])
	v.setVec3(preGrade_GMBaseOff, u.gmBaseOff[0], u.gmBaseOff[1], u.gmBaseOff[2])
	v.setVec3(preGrade_GMAltOff, u.gmAltOff[0], u.gmAltOff[1], u.gmAltOff[2])
	v.setFloat(preGrade_GMBaseHeadroom, u.gmBaseHeadroom)
	v.setFloat(preGrade_GMAltHeadroom, u.gmAltHeadroom)
	v.setFloat(preGrade_GMBaseIsHDR, u.gmBaseIsHDR)
	v.setFloat(preGrade_DisplayHeadroom, u.displayHeadroom)
	v.setFloat(preGrade_Exposure, u.exposure)
	v.setFloat(preGrade_Contrast, u.contrast)
	v.setFloat(preGrade_Highlights, u.highlights)
	v.setFloat(preGrade_Shadows, u.shadows)
	v.setFloat(preGrade_Whites, u.whites)
	v.setFloat(preGrade_Blacks, u.blacks)
	v.setFloat(preGrade_Warmth, u.warmth)
	v.setFloat(preGrade_Tint, u.tint)
	v.setFloat(preGrade_Vibrance, u.vibrance)
	v.setFloat(preGrade_Saturation, u.saturation)
	v.setFloat(preGrade_Clarity, u.clarity)
	v.setFloat(preGrade_Dehaze, u.dehaze)
	v.setFloat(preGrade_Sharpness, u.sharpness)
	v.setFloat(preGrade_Vignette, u.vignette)
	v.setFloat(preGrade_Denoise, u.denoise)
	v.setFloat(preGrade_Grain, u.grain)
	v.setFloat(preGrade_HasCurve, u.hasCurve)
	v.setFloat(preGrade_HasHSL, u.hasHSL)
	v.setVec3(preGrade_HSL0, u.hsl[0][0], u.hsl[0][1], u.hsl[0][2])
	v.setVec3(preGrade_HSL1, u.hsl[1][0], u.hsl[1][1], u.hsl[1][2])
	v.setVec3(preGrade_HSL2, u.hsl[2][0], u.hsl[2][1], u.hsl[2][2])
	v.setVec3(preGrade_HSL3, u.hsl[3][0], u.hsl[3][1], u.hsl[3][2])
	v.setVec3(preGrade_HSL4, u.hsl[4][0], u.hsl[4][1], u.hsl[4][2])
	v.setVec3(preGrade_HSL5, u.hsl[5][0], u.hsl[5][1], u.hsl[5][2])
	v.setVec3(preGrade_HSL6, u.hsl[6][0], u.hsl[6][1], u.hsl[6][2])
	v.setVec3(preGrade_HSL7, u.hsl[7][0], u.hsl[7][1], u.hsl[7][2])
	v.setFloat(preGrade_HasLUT, u.hasLUT)
	v.setFloat(preGrade_LUTSize, u.lutSize)
	v.setFloat(preGrade_LUTIntensity, u.lutIntensity)
	v.setVec3(preGrade_LUTDomainMin, u.lutDomainMin[0], u.lutDomainMin[1], u.lutDomainMin[2])
	v.setVec3(preGrade_LUTDomainMax, u.lutDomainMax[0], u.lutDomainMax[1], u.lutDomainMax[2])
	v.setFloat(preGrade_SpotHealCount, u.spotHealCount)
	v.setFloat(preGrade_OrientedAspect, u.orientedAspect)
	v.setFloats(preGrade_SpotDst, u.spotDst[:])
	v.setFloats(preGrade_SpotSrc, u.spotSrc[:])
	v.setFloat(preGrade_SkipColorGrade, u.skipColorGrade)
	v.setFloat(preGrade_HasHomog, u.hasHomog)
	v.setVec3(preGrade_Homog0, u.homog0[0], u.homog0[1], u.homog0[2])
	v.setVec3(preGrade_Homog1, u.homog1[0], u.homog1[1], u.homog1[2])
	v.setVec3(preGrade_Homog2, u.homog2[0], u.homog2[1], u.homog2[2])
	v.setFloat(preGrade_RotSteps, u.rotSteps)
	v.setFloat(preGrade_FlipH, u.flipH)
	v.setFloat(preGrade_FlipV, u.flipV)
	v.setVec2(preGrade_CropOrigin, u.cropOrigin[0], u.cropOrigin[1])
	v.setVec2(preGrade_CropSize, u.cropSize[0], u.cropSize[1])
	v.setFloat(preGrade_Pixelated, u.pixelated)
	v.setFloat(preGrade_HQResample, u.hqResample)
	v.setFloat(preGrade_ShowOriginal, u.showOriginal)
	v.setFloat(preGrade_SplitCompare, u.splitCompare)
	v.setFloat(preGrade_SplitPos, u.splitPos)
	v.setFloat(preGrade_ShowClipping, u.showClipping)
	v.setFloat(preGrade_ShowShadowClip, u.showShadowClip)
	v.setFloat(preGrade_ShowHighlightClip, u.showHighlightClip)
	v.setFloat(preGrade_SDRWhiteNits, u.sdrWhiteNits)
	v.setFloat(preGrade_SrcScale, u.srcScale)
	v.setVec2(preGrade_SrcStepX, u.srcStepX[0], u.srcStepX[1])
	v.setVec2(preGrade_SrcStepY, u.srcStepY[0], u.srcStepY[1])
	v.setFloat(preGrade_HasDisplayLUT, u.hasDisplayLUT)
	v.setFloat(preGrade_DisplayLUTSize, u.displayLUTSize)
	v.setFloat(preGrade_DisplayLUTRowOff, u.displayLUTRowOff)
	gradePreShader.Draw(p, dst, 0, 0, v.words, imgs)
}
