//go:build !aicsiy_precompiled_shaders

package editor

import (
	"bytes"
	"compress/flate"
	"io"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui/shader"
)

type precompiledShaderExporter interface {
	ExportPrecompiled() (hlsl string, lanes []int32, cbSize int, words int, backdrop bool, uniforms map[string]int)
}

func TestPrecompiledEditorShadersMatchLiveKage(t *testing.T) {
	ensurePresentShader()
	ensureHDRPresentShader()
	ensureGradeShader()

	cases := []struct {
		name     string
		live     *shader.Shader
		blob     precompiledShaderBlob
		uniforms []struct {
			name string
			word int
		}
	}{
		{
			name: "present",
			live: presentShader,
			blob: prePresentSpec,
			uniforms: []struct {
				name string
				word int
			}{
				{"RotSteps", prePresent_RotSteps},
				{"FlipH", prePresent_FlipH},
				{"FlipV", prePresent_FlipV},
				{"CropOrigin", prePresent_CropOrigin},
				{"CropSize", prePresent_CropSize},
				{"Pixelated", prePresent_Pixelated},
				{"HQResample", prePresent_HQResample},
				{"SrcStepX", prePresent_SrcStepX},
				{"SrcStepY", prePresent_SrcStepY},
			},
		},
		{
			name: "hdr_present",
			live: hdrPresentShader,
			blob: preHDRPresentSpec,
			uniforms: []struct {
				name string
				word int
			}{
				{"HDRInput", preHDRPresent_HDRInput},
				{"CICPPrimaries", preHDRPresent_CICPPrimaries},
				{"CICPTransfer", preHDRPresent_CICPTransfer},
				{"HasGainMap", preHDRPresent_HasGainMap},
				{"GMBasePrimaries", preHDRPresent_GMBasePrimaries},
				{"GMPrimaries", preHDRPresent_GMPrimaries},
				{"GMMin", preHDRPresent_GMMin},
				{"GMMax", preHDRPresent_GMMax},
				{"GMGammaInv", preHDRPresent_GMGammaInv},
				{"GMBaseOff", preHDRPresent_GMBaseOff},
				{"GMAltOff", preHDRPresent_GMAltOff},
				{"GMBaseHeadroom", preHDRPresent_GMBaseHeadroom},
				{"GMAltHeadroom", preHDRPresent_GMAltHeadroom},
				{"GMBaseIsHDR", preHDRPresent_GMBaseIsHDR},
				{"DisplayHeadroom", preHDRPresent_DisplayHeadroom},
				{"RotSteps", preHDRPresent_RotSteps},
				{"FlipH", preHDRPresent_FlipH},
				{"FlipV", preHDRPresent_FlipV},
				{"CropOrigin", preHDRPresent_CropOrigin},
				{"CropSize", preHDRPresent_CropSize},
				{"Pixelated", preHDRPresent_Pixelated},
				{"HQResample", preHDRPresent_HQResample},
				{"SDRWhiteNits", preHDRPresent_SDRWhiteNits},
				{"SrcStepX", preHDRPresent_SrcStepX},
				{"SrcStepY", preHDRPresent_SrcStepY},
			},
		},
		{
			name: "grade",
			live: gradeShader,
			blob: preGradeSpec,
			uniforms: []struct {
				name string
				word int
			}{
				{"HDRInput", preGrade_HDRInput},
				{"CICPPrimaries", preGrade_CICPPrimaries},
				{"CICPTransfer", preGrade_CICPTransfer},
				{"HasGainMap", preGrade_HasGainMap},
				{"GMBasePrimaries", preGrade_GMBasePrimaries},
				{"GMPrimaries", preGrade_GMPrimaries},
				{"GMMin", preGrade_GMMin},
				{"GMMax", preGrade_GMMax},
				{"GMGammaInv", preGrade_GMGammaInv},
				{"GMBaseOff", preGrade_GMBaseOff},
				{"GMAltOff", preGrade_GMAltOff},
				{"GMBaseHeadroom", preGrade_GMBaseHeadroom},
				{"GMAltHeadroom", preGrade_GMAltHeadroom},
				{"GMBaseIsHDR", preGrade_GMBaseIsHDR},
				{"DisplayHeadroom", preGrade_DisplayHeadroom},
				{"Exposure", preGrade_Exposure},
				{"Contrast", preGrade_Contrast},
				{"Highlights", preGrade_Highlights},
				{"Shadows", preGrade_Shadows},
				{"Whites", preGrade_Whites},
				{"Blacks", preGrade_Blacks},
				{"Warmth", preGrade_Warmth},
				{"Tint", preGrade_Tint},
				{"Vibrance", preGrade_Vibrance},
				{"Saturation", preGrade_Saturation},
				{"Clarity", preGrade_Clarity},
				{"Dehaze", preGrade_Dehaze},
				{"Sharpness", preGrade_Sharpness},
				{"Vignette", preGrade_Vignette},
				{"Denoise", preGrade_Denoise},
				{"Grain", preGrade_Grain},
				{"HasCurve", preGrade_HasCurve},
				{"HasHSL", preGrade_HasHSL},
				{"HSL0", preGrade_HSL0},
				{"HSL1", preGrade_HSL1},
				{"HSL2", preGrade_HSL2},
				{"HSL3", preGrade_HSL3},
				{"HSL4", preGrade_HSL4},
				{"HSL5", preGrade_HSL5},
				{"HSL6", preGrade_HSL6},
				{"HSL7", preGrade_HSL7},
				{"HasLUT", preGrade_HasLUT},
				{"LUTSize", preGrade_LUTSize},
				{"LUTIntensity", preGrade_LUTIntensity},
				{"LUTDomainMin", preGrade_LUTDomainMin},
				{"LUTDomainMax", preGrade_LUTDomainMax},
				{"SpotHealCount", preGrade_SpotHealCount},
				{"OrientedAspect", preGrade_OrientedAspect},
				{"SpotDst", preGrade_SpotDst},
				{"SpotSrc", preGrade_SpotSrc},
				{"SkipColorGrade", preGrade_SkipColorGrade},
				{"HasHomog", preGrade_HasHomog},
				{"Homog0", preGrade_Homog0},
				{"Homog1", preGrade_Homog1},
				{"Homog2", preGrade_Homog2},
				{"RotSteps", preGrade_RotSteps},
				{"FlipH", preGrade_FlipH},
				{"FlipV", preGrade_FlipV},
				{"CropOrigin", preGrade_CropOrigin},
				{"CropSize", preGrade_CropSize},
				{"Pixelated", preGrade_Pixelated},
				{"HQResample", preGrade_HQResample},
				{"ShowOriginal", preGrade_ShowOriginal},
				{"SplitCompare", preGrade_SplitCompare},
				{"SplitPos", preGrade_SplitPos},
				{"ShowClipping", preGrade_ShowClipping},
				{"ShowShadowClip", preGrade_ShowShadowClip},
				{"ShowHighlightClip", preGrade_ShowHighlightClip},
				{"SDRWhiteNits", preGrade_SDRWhiteNits},
				{"SrcScale", preGrade_SrcScale},
				{"SrcStepX", preGrade_SrcStepX},
				{"SrcStepY", preGrade_SrcStepY},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := flate.NewReader(bytes.NewReader(tc.blob.hlslFlate))
			hlslBytes, err := io.ReadAll(r)
			_ = r.Close()
			if err != nil {
				t.Fatalf("flate inflate failed: %v", err)
			}
			if len(hlslBytes) == 0 || tc.blob.words <= 43 || tc.blob.cbSize <= 0 || len(tc.blob.lanes) == 0 {
				t.Fatalf("precompiled blob %q appears uninitialized; run: go run -modfile build/go.hdr.mod ./scripts/gen_shaders.go", tc.name)
			}
			for _, u := range tc.uniforms {
				if u.word < 43 || u.word >= tc.blob.words {
					t.Fatalf("uniform %s word offset %d out of range [43,%d)", u.name, u.word, tc.blob.words)
				}
			}

			exp, ok := any(tc.live).(precompiledShaderExporter)
			if !ok {
				t.Skip("live HLSL parity check requires patched mygo (-modfile build/go.hdr.mod)")
			}
			wantHLSL, wantLanes, wantCBSize, wantWords, wantBackdrop, wantUniforms := exp.ExportPrecompiled()
			if string(hlslBytes) != wantHLSL {
				t.Fatalf("precompiled HLSL for %s drifted from live .kage compilation; re-run: go run -modfile build/go.hdr.mod ./scripts/gen_shaders.go", tc.name)
			}
			if !slices.Equal(tc.blob.lanes, wantLanes) {
				t.Fatalf("lanes mismatch for %s: got %v want %v", tc.name, tc.blob.lanes, wantLanes)
			}
			if tc.blob.cbSize != wantCBSize || tc.blob.words != wantWords || tc.blob.backdrop != wantBackdrop {
				t.Fatalf("layout mismatch for %s: got (cb=%d words=%d backdrop=%v) want (cb=%d words=%d backdrop=%v)",
					tc.name, tc.blob.cbSize, tc.blob.words, tc.blob.backdrop, wantCBSize, wantWords, wantBackdrop)
			}
			if len(tc.uniforms) != len(wantUniforms) {
				t.Fatalf("uniform count mismatch for %s: checked %d live %d", tc.name, len(tc.uniforms), len(wantUniforms))
			}
			for _, u := range tc.uniforms {
				wantWord, ok := wantUniforms[u.name]
				if !ok {
					t.Fatalf("uniform %s missing from live shader %s", u.name, tc.name)
				}
				if u.word != wantWord {
					t.Fatalf("uniform %s word offset mismatch for %s: got %d want %d", u.name, tc.name, u.word, wantWord)
				}
			}
		})
	}
}
