//go:build !aicsiy_precompiled_shaders

package ui

import (
	"bytes"
	"compress/flate"
	"image"
	"image/color"
	"io"
	"runtime"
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
	ensureAlphaGridShader()
	ensureAcrylicShader()
	ensureCompareDiffShader()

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
		{
			name: "compareDiff",
			live: compareDiffShader,
			blob: preCompareDiffSpec,
			uniforms: []struct {
				name string
				word int
			}{
				{"Gain", preCompareDiff_Gain},
				{"RawRGB", preCompareDiff_RawRGB},
				{"RotA", preCompareDiff_RotA},
				{"FlipHA", preCompareDiff_FlipHA},
				{"FlipVA", preCompareDiff_FlipVA},
				{"CropOriginA", preCompareDiff_CropOriginA},
				{"CropSizeA", preCompareDiff_CropSizeA},
				{"RotB", preCompareDiff_RotB},
				{"FlipHB", preCompareDiff_FlipHB},
				{"FlipVB", preCompareDiff_FlipVB},
				{"CropOriginB", preCompareDiff_CropOriginB},
				{"CropSizeB", preCompareDiff_CropSizeB},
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

			if runtime.GOOS != "windows" {
				t.Skip("live HLSL parity check applies to Windows D3D11 (Metal/OpenGL use different constant-buffer packing)")
			}
			exp, ok := any(tc.live).(precompiledUIShaderExporter)
			if !ok {
				t.Skip("live HLSL parity check requires patched mygo (-modfile build/go.hdr.mod)")
			}
			wantHLSL, wantLanes, wantCBSize, wantWords, wantBackdrop, wantUniforms := exp.ExportPrecompiled()
			if wantHLSL != "" && string(hlslBytes) != wantHLSL {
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

func TestCompareDiffShaderHeatmapAndRawRGB(t *testing.T) {
	mkSolid := func(r, g, b uint8) *myui.Bitmap {
		img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
		for y := 0; y < 16; y++ {
			for x := 0; x < 16; x++ {
				img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
			}
		}
		return myui.NewBitmap(img)
	}
	bmpA := mkSolid(100, 120, 140)
	bmpSame := mkSolid(100, 120, 140)
	bmpDiff := mkSolid(125, 120, 140) // dR = 25/255 -> *4.0 = 100/255

	render := func(a, b *myui.Bitmap, opts CompareDiffOptions) color.RGBA {
		tt := myui.NewTester(func(c *myui.Context) {
			myui.Box(c).Fill().Draw(func(p *myui.Painter, r myui.Rect) {
				if !DrawCompareDiff(p, r, a, b, opts) {
					t.Errorf("DrawCompareDiff returned false")
				}
			})
		}, 16, 16)
		return tt.Image().RGBAAt(8, 8)
	}

	// 1. Identical images -> calm obsidian dark (c0 = 0.03, 0.04, 0.06 ~ (8, 10, 15))
	samePx := render(bmpA, bmpSame, CompareDiffOptions{Gain: 4.0})
	if samePx.R > 16 || samePx.G > 18 || samePx.B > 24 || samePx.A != 255 {
		t.Fatalf("expected identical images heatmap to stay calm dark, got %+v", samePx)
	}

	// 2. Differing images -> amplified heatmap glows brightly (clearly above dark baseline)
	diffPx := render(bmpA, bmpDiff, CompareDiffOptions{Gain: 4.0})
	if int(diffPx.R)+int(diffPx.G)+int(diffPx.B) < 160 {
		t.Fatalf("expected differing images heatmap to glow brightly, got %+v", diffPx)
	}

	// 3. RawRGB mode -> exact |A - B| * 4.0 amplification (~100, 0, 0)
	rawPx := render(bmpA, bmpDiff, CompareDiffOptions{Gain: 4.0, RawRGB: true})
	if rawPx.R < 94 || rawPx.R > 106 || rawPx.G > 4 || rawPx.B > 4 {
		t.Fatalf("expected RawRGB |A-B|*4 ~ (100,0,0), got %+v", rawPx)
	}
}
