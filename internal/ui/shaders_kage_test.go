//go:build !aicsiy_precompiled_shaders

package ui

import (
	"bytes"
	"compress/flate"
	"image"
	"io"
	"slices"
	"testing"

	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

func verifyCrossModuleGPUShader(
	t *testing.T,
	grader *editor.GPUGrader,
	bmp *myui.Bitmap,
	sw, sh int,
	recipe editor.Recipe,
	editRot int,
	rot int,
	fh, fv bool,
	op string,
	want *image.NRGBA,
) {
	t.Helper()
	shd, vals, imgs := grader.PopulateShaderInputs(bmp, sw, sh, recipe, editRot, true, false, editor.FullCrop())
	gpuT := myui.NewTester(func(c *myui.Context) {
		myui.Box(c).Fill().Draw(func(p *myui.Painter, r myui.Rect) {
			shd.Draw(p, r, shader.Options{Values: vals, Images: imgs})
		})
	}, want.Rect.Dx(), want.Rect.Dy())
	gotGPU := gpuT.Image()
	for y := 0; y < want.Rect.Dy(); y++ {
		for x := 0; x < want.Rect.Dx(); x++ {
			g := gotGPU.RGBAAt(x, y)
			wpx := want.NRGBAAt(x, y)
			if g.R != wpx.R || g.G != wpx.G || g.B != wpx.B {
				t.Fatalf("GPU grade.kage pixel mismatch at (%d,%d) after (%d,%v,%v)+%s: got %+v want %+v",
					x, y, rot, fh, fv, op, g, wpx)
			}
		}
	}
}

type precompiledUIShaderExporter interface {
	ExportPrecompiled() (hlsl string, lanes []int32, cbSize int, words int, backdrop bool, uniforms map[string]int)
}

func TestPrecompiledUIShadersMatchLiveKage(t *testing.T) {
	ensureDialShader()
	ensureStagePillShader()
	ensureAlphaGridShader()
	ensureAcrylicShader()

	cases := []struct {
		name     string
		live     *shader.Shader
		blob     precompiledUIShaderBlob
		uniforms []struct {
			name string
			word int
		}
	}{
		{
			name: "dialFig2",
			live: dialFig2Shader,
			blob: preDialSpec,
			uniforms: []struct {
				name string
				word int
			}{
				{"WheelRad", preDial_WheelRad},
				{"Active", preDial_Active},
				{"OuterR", preDial_OuterR},
				{"CenterY", preDial_CenterY},
				{"Mode", preDial_Mode},
				{"Tint", preDial_Tint},
				{"Frost", preDial_Frost},
				{"WinActive", preDial_WinActive},
				{"Contrast", preDial_Contrast},
				{"RootVeil", preDial_RootVeil},
				{"HasAcrylic", preDial_HasAcrylic},
			},
		},
		{
			name: "stagePillGlass",
			live: stagePillGlassShader,
			blob: preStagePillSpec,
			uniforms: []struct {
				name string
				word int
			}{
				{"Radius", preStagePill_Radius},
				{"Mode", preStagePill_Mode},
				{"Tint", preStagePill_Tint},
				{"Frost", preStagePill_Frost},
				{"Hover", preStagePill_Hover},
				{"WinActive", preStagePill_WinActive},
				{"Accent", preStagePill_Accent},
				{"Contrast", preStagePill_Contrast},
				{"RootVeil", preStagePill_RootVeil},
				{"RailW", preStagePill_RailW},
				{"HasAcrylic", preStagePill_HasAcrylic},
			},
		},
		{
			name: "alphaGrid",
			live: alphaGridShader,
			blob: preAlphaGridSpec,
			uniforms: []struct {
				name string
				word int
			}{
				{"CellSize", preAlphaGrid_CellSize},
				{"Light", preAlphaGrid_Light},
			},
		},
		{
			name: "fluentAcrylic",
			live: fluentAcrylicShader,
			blob: preAcrylicSpec,
			uniforms: []struct {
				name string
				word int
			}{
				{"Radius", preAcrylic_Radius},
				{"TintR", preAcrylic_TintR},
				{"TintG", preAcrylic_TintG},
				{"TintB", preAcrylic_TintB},
				{"LumTarget", preAcrylic_LumTarget},
				{"LumOpacity", preAcrylic_LumOpacity},
				{"TintOpacity", preAcrylic_TintOpacity},
				{"SatBoost", preAcrylic_SatBoost},
				{"Exclusion", preAcrylic_Exclusion},
				{"NoiseAmt", preAcrylic_NoiseAmt},
				{"SheenAmt", preAcrylic_SheenAmt},
				{"RimMode", preAcrylic_RimMode},
				{"HasOSMat", preAcrylic_HasOSMat},
				{"RootVeil", preAcrylic_RootVeil},
				{"MicaAlpha", preAcrylic_MicaAlpha},
				{"AccentR", preAcrylic_AccentR},
				{"AccentG", preAcrylic_AccentG},
				{"AccentB", preAcrylic_AccentB},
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

			exp, ok := any(tc.live).(precompiledUIShaderExporter)
			if !ok {
				t.Skip("live HLSL parity check requires patched mygo (-modfile build/go.hdr.mod)")
			}
			wantHLSL, wantLanes, wantCBSize, wantWords, wantBackdrop, wantUniforms := exp.ExportPrecompiled()
			if string(hlslBytes) != wantHLSL {
				t.Fatalf("precompiled HLSL for %s drifted from live Kage source; re-run: go run -modfile build/go.hdr.mod ./scripts/gen_shaders.go", tc.name)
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
