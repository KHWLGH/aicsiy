//go:build aicsiy_precompiled_shaders

package editor

import (
	_ "embed"
	"image"
	"image/color"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// Test-only Kage bridge so CPU-interpreter parity tests in export_test.go,
// precision_test.go, regression_test.go, and hdr_windows_test.go still compile
// and pass under `go test -tags aicsiy_precompiled_shaders ./...` without adding
// mygo/ui/shader to the production binary.

//go:embed present.kage
var testPresentShaderSrc string

//go:embed hdr_present.kage
var testHDRPresentShaderSrc string

//go:embed grade.kage
var testGradeShaderSrc string

var (
	testPresOnce     sync.Once
	testPresShader   *shader.Shader
	testUPresRot     shader.Uniform
	testUPresFlipH   shader.Uniform
	testUPresFlipV   shader.Uniform
	testUPresCropO   shader.Uniform
	testUPresCropS   shader.Uniform
	testUPresPix     shader.Uniform
	testUPresHQ      shader.Uniform

	testHPOnce      sync.Once
	testHPShader    *shader.Shader
	testUHP_HDR     shader.Uniform
	testUHP_Prim    shader.Uniform
	testUHP_Trans   shader.Uniform
	testUHP_HasGM   shader.Uniform
	testUHP_GMBaseP shader.Uniform
	testUHP_GMP     shader.Uniform
	testUHP_GMMin   shader.Uniform
	testUHP_GMMax   shader.Uniform
	testUHP_GMGam   shader.Uniform
	testUHP_GMBO    shader.Uniform
	testUHP_GMAO    shader.Uniform
	testUHP_Rot     shader.Uniform
	testUHP_FlipH   shader.Uniform
	testUHP_FlipV   shader.Uniform
	testUHP_CropO   shader.Uniform
	testUHP_CropS   shader.Uniform
	testUHP_Pix     shader.Uniform
	testUHP_HQ      shader.Uniform
	testUHP_SDR     shader.Uniform

	testGradeOnce      sync.Once
	testGradeShader    *shader.Shader
	testUG_HDR         shader.Uniform
	testUG_Prim        shader.Uniform
	testUG_Trans       shader.Uniform
	testUG_HasGM       shader.Uniform
	testUG_GMBaseP     shader.Uniform
	testUG_GMP         shader.Uniform
	testUG_GMMin       shader.Uniform
	testUG_GMMax       shader.Uniform
	testUG_GMGam       shader.Uniform
	testUG_GMBO        shader.Uniform
	testUG_GMAO        shader.Uniform
	testUG_Exp         shader.Uniform
	testUG_Con         shader.Uniform
	testUG_Hi          shader.Uniform
	testUG_Sh          shader.Uniform
	testUG_Wh          shader.Uniform
	testUG_Bl          shader.Uniform
	testUG_Warm        shader.Uniform
	testUG_Tint        shader.Uniform
	testUG_Vib         shader.Uniform
	testUG_Sat         shader.Uniform
	testUG_Clar        shader.Uniform
	testUG_Deh         shader.Uniform
	testUG_Shp         shader.Uniform
	testUG_Vig         shader.Uniform
	testUG_HasC        shader.Uniform
	testUG_HasHSL      shader.Uniform
	testUG_HSL         [6]shader.Uniform
	testUG_SkipGrade   shader.Uniform
	testUG_HasHomog    shader.Uniform
	testUG_Homog0      shader.Uniform
	testUG_Homog1      shader.Uniform
	testUG_Homog2      shader.Uniform
	testUG_Rot         shader.Uniform
	testUG_FlipH       shader.Uniform
	testUG_FlipV       shader.Uniform
	testUG_CropO       shader.Uniform
	testUG_CropS       shader.Uniform
	testUG_Pix         shader.Uniform
	testUG_HQ          shader.Uniform
	testUG_ShowOrig    shader.Uniform
	testUG_SplitCmp    shader.Uniform
	testUG_SplitPos    shader.Uniform
	testUG_ShowClip    shader.Uniform
	testUG_SDR         shader.Uniform
	testUG_SrcScale    shader.Uniform
)

func ensureTestPresentKage() {
	testPresOnce.Do(func() {
		testPresShader = shader.MustCompile(testPresentShaderSrc)
		testUPresRot = testPresShader.Uniform("RotSteps")
		testUPresFlipH = testPresShader.Uniform("FlipH")
		testUPresFlipV = testPresShader.Uniform("FlipV")
		testUPresCropO = testPresShader.Uniform("CropOrigin")
		testUPresCropS = testPresShader.Uniform("CropSize")
		testUPresPix = testPresShader.Uniform("Pixelated")
		testUPresHQ = testPresShader.Uniform("HQResample")
	})
}

func ensureTestHDRPresentKage() {
	testHPOnce.Do(func() {
		testHPShader = shader.MustCompile(testHDRPresentShaderSrc)
		testUHP_HDR = testHPShader.Uniform("HDRInput")
		testUHP_Prim = testHPShader.Uniform("CICPPrimaries")
		testUHP_Trans = testHPShader.Uniform("CICPTransfer")
		testUHP_HasGM = testHPShader.Uniform("HasGainMap")
		testUHP_GMBaseP = testHPShader.Uniform("GMBasePrimaries")
		testUHP_GMP = testHPShader.Uniform("GMPrimaries")
		testUHP_GMMin = testHPShader.Uniform("GMMin")
		testUHP_GMMax = testHPShader.Uniform("GMMax")
		testUHP_GMGam = testHPShader.Uniform("GMGammaInv")
		testUHP_GMBO = testHPShader.Uniform("GMBaseOff")
		testUHP_GMAO = testHPShader.Uniform("GMAltOff")
		testUHP_Rot = testHPShader.Uniform("RotSteps")
		testUHP_FlipH = testHPShader.Uniform("FlipH")
		testUHP_FlipV = testHPShader.Uniform("FlipV")
		testUHP_CropO = testHPShader.Uniform("CropOrigin")
		testUHP_CropS = testHPShader.Uniform("CropSize")
		testUHP_Pix = testHPShader.Uniform("Pixelated")
		testUHP_HQ = testHPShader.Uniform("HQResample")
		testUHP_SDR = testHPShader.Uniform("SDRWhiteNits")
	})
}

func ensureTestGradeKage() {
	testGradeOnce.Do(func() {
		testGradeShader = shader.MustCompile(testGradeShaderSrc)
		testUG_HDR = testGradeShader.Uniform("HDRInput")
		testUG_Prim = testGradeShader.Uniform("CICPPrimaries")
		testUG_Trans = testGradeShader.Uniform("CICPTransfer")
		testUG_HasGM = testGradeShader.Uniform("HasGainMap")
		testUG_GMBaseP = testGradeShader.Uniform("GMBasePrimaries")
		testUG_GMP = testGradeShader.Uniform("GMPrimaries")
		testUG_GMMin = testGradeShader.Uniform("GMMin")
		testUG_GMMax = testGradeShader.Uniform("GMMax")
		testUG_GMGam = testGradeShader.Uniform("GMGammaInv")
		testUG_GMBO = testGradeShader.Uniform("GMBaseOff")
		testUG_GMAO = testGradeShader.Uniform("GMAltOff")
		testUG_Exp = testGradeShader.Uniform("Exposure")
		testUG_Con = testGradeShader.Uniform("Contrast")
		testUG_Hi = testGradeShader.Uniform("Highlights")
		testUG_Sh = testGradeShader.Uniform("Shadows")
		testUG_Wh = testGradeShader.Uniform("Whites")
		testUG_Bl = testGradeShader.Uniform("Blacks")
		testUG_Warm = testGradeShader.Uniform("Warmth")
		testUG_Tint = testGradeShader.Uniform("Tint")
		testUG_Vib = testGradeShader.Uniform("Vibrance")
		testUG_Sat = testGradeShader.Uniform("Saturation")
		testUG_Clar = testGradeShader.Uniform("Clarity")
		testUG_Deh = testGradeShader.Uniform("Dehaze")
		testUG_Shp = testGradeShader.Uniform("Sharpness")
		testUG_Vig = testGradeShader.Uniform("Vignette")
		testUG_HasC = testGradeShader.Uniform("HasCurve")
		testUG_HasHSL = testGradeShader.Uniform("HasHSL")
		testUG_HSL[0] = testGradeShader.Uniform("HSL0")
		testUG_HSL[1] = testGradeShader.Uniform("HSL1")
		testUG_HSL[2] = testGradeShader.Uniform("HSL2")
		testUG_HSL[3] = testGradeShader.Uniform("HSL3")
		testUG_HSL[4] = testGradeShader.Uniform("HSL4")
		testUG_HSL[5] = testGradeShader.Uniform("HSL5")
		testUG_SkipGrade = testGradeShader.Uniform("SkipColorGrade")
		testUG_HasHomog = testGradeShader.Uniform("HasHomog")
		testUG_Homog0 = testGradeShader.Uniform("Homog0")
		testUG_Homog1 = testGradeShader.Uniform("Homog1")
		testUG_Homog2 = testGradeShader.Uniform("Homog2")
		testUG_Rot = testGradeShader.Uniform("RotSteps")
		testUG_FlipH = testGradeShader.Uniform("FlipH")
		testUG_FlipV = testGradeShader.Uniform("FlipV")
		testUG_CropO = testGradeShader.Uniform("CropOrigin")
		testUG_CropS = testGradeShader.Uniform("CropSize")
		testUG_Pix = testGradeShader.Uniform("Pixelated")
		testUG_HQ = testGradeShader.Uniform("HQResample")
		testUG_ShowOrig = testGradeShader.Uniform("ShowOriginal")
		testUG_SplitCmp = testGradeShader.Uniform("SplitCompare")
		testUG_SplitPos = testGradeShader.Uniform("SplitPos")
		testUG_ShowClip = testGradeShader.Uniform("ShowClipping")
		testUG_SDR = testGradeShader.Uniform("SDRWhiteNits")
		testUG_SrcScale = testGradeShader.Uniform("SrcScale")
	})
}

func (g *GPUGrader) PopulatePresentInputs(
	bmp *ui.Bitmap,
	rotation90 int,
	flipH, flipV bool,
	pixelated bool,
	hqResample bool,
	crop CropRect,
) (*shader.Shader, *shader.Values, [4]*ui.Bitmap) {
	ensureTestPresentKage()
	u, imgs := g.computePresentUniforms(bmp, rotation90, flipH, flipV, pixelated, hqResample, crop)
	vals := testPresShader.NewValues().
		Float(testUPresRot, u.rotSteps).
		Float(testUPresFlipH, u.flipH).
		Float(testUPresFlipV, u.flipV).
		Vec2(testUPresCropO, u.cropOrigin[0], u.cropOrigin[1]).
		Vec2(testUPresCropS, u.cropSize[0], u.cropSize[1]).
		Float(testUPresPix, u.pixelated).
		Float(testUPresHQ, u.hqResample)
	return testPresShader, vals, imgs
}

func (g *GPUGrader) PopulateHDRPresentInputs(
	bmp *ui.Bitmap,
	rotation90 int,
	flipH, flipV bool,
	pixelated bool,
	hqResample bool,
	crop CropRect,
) (*shader.Shader, *shader.Values, [4]*ui.Bitmap) {
	ensureTestHDRPresentKage()
	u, imgs := g.computeHDRPresentUniforms(bmp, rotation90, flipH, flipV, pixelated, hqResample, crop)
	vals := testHPShader.NewValues().
		Float(testUHP_HDR, u.hdrInput).
		Float(testUHP_Prim, u.cicpPrimaries).
		Float(testUHP_Trans, u.cicpTransfer).
		Float(testUHP_HasGM, u.hasGainMap).
		Float(testUHP_GMBaseP, u.gmBasePrimaries).
		Float(testUHP_GMP, u.gmPrimaries).
		Vec3(testUHP_GMMin, u.gmMin[0], u.gmMin[1], u.gmMin[2]).
		Vec3(testUHP_GMMax, u.gmMax[0], u.gmMax[1], u.gmMax[2]).
		Vec3(testUHP_GMGam, u.gmGammaInv[0], u.gmGammaInv[1], u.gmGammaInv[2]).
		Vec3(testUHP_GMBO, u.gmBaseOff[0], u.gmBaseOff[1], u.gmBaseOff[2]).
		Vec3(testUHP_GMAO, u.gmAltOff[0], u.gmAltOff[1], u.gmAltOff[2]).
		Float(testUHP_Rot, u.rotSteps).
		Float(testUHP_FlipH, u.flipH).
		Float(testUHP_FlipV, u.flipV).
		Vec2(testUHP_CropO, u.cropOrigin[0], u.cropOrigin[1]).
		Vec2(testUHP_CropS, u.cropSize[0], u.cropSize[1]).
		Float(testUHP_Pix, u.pixelated).
		Float(testUHP_HQ, u.hqResample).
		Float(testUHP_SDR, u.sdrWhiteNits)
	return testHPShader, vals, imgs
}

func (g *GPUGrader) PopulateShaderInputs(
	bmp *ui.Bitmap,
	rawW, rawH int,
	recipe Recipe,
	rotation90 int,
	pixelated bool,
	showOriginal bool,
	crop CropRect,
) (*shader.Shader, *shader.Values, [4]*ui.Bitmap) {
	ensureTestGradeKage()
	u, imgs := g.computeGradeUniforms(bmp, rawW, rawH, recipe, rotation90, pixelated, showOriginal, crop, 0)
	vals := testGradeShader.NewValues().
		Float(testUG_HDR, u.hdrInput).
		Float(testUG_Prim, u.cicpPrimaries).
		Float(testUG_Trans, u.cicpTransfer).
		Float(testUG_HasGM, u.hasGainMap).
		Float(testUG_GMBaseP, u.gmBasePrimaries).
		Float(testUG_GMP, u.gmPrimaries).
		Vec3(testUG_GMMin, u.gmMin[0], u.gmMin[1], u.gmMin[2]).
		Vec3(testUG_GMMax, u.gmMax[0], u.gmMax[1], u.gmMax[2]).
		Vec3(testUG_GMGam, u.gmGammaInv[0], u.gmGammaInv[1], u.gmGammaInv[2]).
		Vec3(testUG_GMBO, u.gmBaseOff[0], u.gmBaseOff[1], u.gmBaseOff[2]).
		Vec3(testUG_GMAO, u.gmAltOff[0], u.gmAltOff[1], u.gmAltOff[2]).
		Float(testUG_Exp, u.exposure).
		Float(testUG_Con, u.contrast).
		Float(testUG_Hi, u.highlights).
		Float(testUG_Sh, u.shadows).
		Float(testUG_Wh, u.whites).
		Float(testUG_Bl, u.blacks).
		Float(testUG_Warm, u.warmth).
		Float(testUG_Tint, u.tint).
		Float(testUG_Vib, u.vibrance).
		Float(testUG_Sat, u.saturation).
		Float(testUG_Clar, u.clarity).
		Float(testUG_Deh, u.dehaze).
		Float(testUG_Shp, u.sharpness).
		Float(testUG_Vig, u.vignette).
		Float(testUG_HasC, u.hasCurve).
		Float(testUG_HasHSL, u.hasHSL).
		Vec3(testUG_HSL[0], u.hsl[0][0], u.hsl[0][1], u.hsl[0][2]).
		Vec3(testUG_HSL[1], u.hsl[1][0], u.hsl[1][1], u.hsl[1][2]).
		Vec3(testUG_HSL[2], u.hsl[2][0], u.hsl[2][1], u.hsl[2][2]).
		Vec3(testUG_HSL[3], u.hsl[3][0], u.hsl[3][1], u.hsl[3][2]).
		Vec3(testUG_HSL[4], u.hsl[4][0], u.hsl[4][1], u.hsl[4][2]).
		Vec3(testUG_HSL[5], u.hsl[5][0], u.hsl[5][1], u.hsl[5][2]).
		Float(testUG_SkipGrade, u.skipColorGrade).
		Float(testUG_HasHomog, u.hasHomog).
		Vec3(testUG_Homog0, u.homog0[0], u.homog0[1], u.homog0[2]).
		Vec3(testUG_Homog1, u.homog1[0], u.homog1[1], u.homog1[2]).
		Vec3(testUG_Homog2, u.homog2[0], u.homog2[1], u.homog2[2]).
		Float(testUG_Rot, u.rotSteps).
		Float(testUG_FlipH, u.flipH).
		Float(testUG_FlipV, u.flipV).
		Vec2(testUG_CropO, u.cropOrigin[0], u.cropOrigin[1]).
		Vec2(testUG_CropS, u.cropSize[0], u.cropSize[1]).
		Float(testUG_Pix, u.pixelated).
		Float(testUG_HQ, u.hqResample).
		Float(testUG_ShowOrig, u.showOriginal).
		Float(testUG_SplitCmp, u.splitCompare).
		Float(testUG_SplitPos, u.splitPos).
		Float(testUG_ShowClip, u.showClipping).
		Float(testUG_SDR, u.sdrWhiteNits).
		Float(testUG_SrcScale, u.srcScale)
	return testGradeShader, vals, imgs
}

func SetHQResample(vals *shader.Values, enabled bool) {
	ensureTestGradeKage()
	if vals == nil {
		return
	}
	if enabled {
		vals.Float(testUG_HQ, 1)
	} else {
		vals.Float(testUG_HQ, 0)
	}
}

func TestPrecompiledEditorShadersInitAndFallback(t *testing.T) {
	PrecompilePresentShader()
	PrecompileHDRPresentShader()
	PrecompileShaders()
	if !PresentShaderReady() || !HDRPresentShaderReady() || !GradeShaderReady() {
		t.Fatalf("expected all precompiled editor shaders to report ready")
	}
	if !presentShaderDXBCReady() || !hdrPresentShaderDXBCReady() || !gradeShaderDXBCReady() {
		t.Fatalf("expected embedded DXBC checksums to validate immediately without D3DCompile")
	}

	src := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			src.SetNRGBA(x, y, color.NRGBA{R: 120, G: 160, B: 200, A: 255})
		}
	}
	bmp := ui.NewBitmap(src)
	grader := NewGPUGrader()
	grader.SoftwarePreviewSrc = src
	rec := NewRecipe()
	rec.Exposure = 0.5

	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			grader.WarmupGPU(p)
			grader.DrawBitmap(p, r, bmp, 16, 16, rec, 0, false, false, false)
		})
	}, 16, 16)
	tt.Frame()
	got := tt.Image().RGBAAt(8, 8)
	if got.R <= 120 || got.A != 255 {
		t.Fatalf("expected non-accelerated software fallback to brighten pixel, got %+v", got)
	}
}
