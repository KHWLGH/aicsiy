//go:build !aicsiy_precompiled_shaders

package editor

import (
	"bytes"
	"compress/flate"
	"image"
	"image/color"
	"io"
	"math"
	"runtime"
	"slices"
	"testing"

	"aicsiy/internal/decoder"

	"github.com/egoist/mygo/ui"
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
				{"HasDisplayLUT", prePresent_HasDisplayLUT},
				{"DisplayLUTSize", prePresent_DisplayLUTSize},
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
				{"HasDisplayLUT", preHDRPresent_HasDisplayLUT},
				{"DisplayLUTSize", preHDRPresent_DisplayLUTSize},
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
				{"HasDisplayLUT", preGrade_HasDisplayLUT},
				{"DisplayLUTSize", preGrade_DisplayLUTSize},
				{"DisplayLUTRowOff", preGrade_DisplayLUTRowOff},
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

func buildTestDisplayLUT3D(n int, swapRB bool) []byte {
	w, h := n*n, n
	pix := make([]byte, w*h*4)
	inv := 1.0 / float64(n-1)
	for b := 0; b < n; b++ {
		for g := 0; g < n; g++ {
			for r := 0; r < n; r++ {
				rf := float64(r) * inv
				gf := float64(g) * inv
				bf := float64(b) * inv
				if swapRB {
					rf, bf = bf, rf
				}
				off := (g*w + b*n + r) * 4
				pix[off+0] = uint8(math.Round(rf * 255.0))
				pix[off+1] = uint8(math.Round(gf * 255.0))
				pix[off+2] = uint8(math.Round(bf * 255.0))
				pix[off+3] = 255
			}
		}
	}
	return pix
}

func TestGPUDisplayICCLUTPresentHDRAndGrade(t *testing.T) {
	const grid = 33
	swapLUT := buildTestDisplayLUT3D(grid, true)
	identLUT := buildTestDisplayLUT3D(grid, false)

	mkSolid := func(r, g, b uint8) *ui.Bitmap {
		im := image.NewNRGBA(image.Rect(0, 0, 16, 16))
		for y := range 16 {
			for x := range 16 {
				im.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
			}
		}
		return ui.NewBitmap(im)
	}
	bmp := mkSolid(220, 110, 40)

	render := func(sh *shader.Shader, vals *shader.Values, imgs [4]*ui.Bitmap) color.RGBA {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
				sh.Draw(p, r, shader.Options{Values: vals, Images: imgs})
			})
		}, 16, 16)
		tt.Frame()
		return tt.Image().RGBAAt(8, 8)
	}

	g := NewGPUGrader()

	// 1. Identity 33^3 Display ICC LUT in present.kage preserves RGB within <= 1 LSB.
	g.SetDisplayICCLUT(identLUT, grid*grid, grid, grid)
	if !g.HasDisplayICCLUT() {
		t.Fatal("expected HasDisplayICCLUT() == true after SetDisplayICCLUT")
	}
	sh, vals, imgs := g.PopulatePresentInputs(bmp, 0, false, false, false, false, FullCrop())
	got := render(sh, vals, imgs)
	if math.Abs(float64(got.R)-220) > 2 || math.Abs(float64(got.G)-110) > 2 || math.Abs(float64(got.B)-40) > 2 {
		t.Fatalf("present.kage identity Display ICC LUT drifted: got %+v want ~(220,110,40)", got)
	}

	// 2. R<->B channel-swap 33^3 Display ICC LUT in present.kage swaps (220,110,40) -> (40,110,220).
	g.SetDisplayICCLUT(swapLUT, grid*grid, grid, grid)
	sh, vals, imgs = g.PopulatePresentInputs(bmp, 0, false, false, false, false, FullCrop())
	got = render(sh, vals, imgs)
	if math.Abs(float64(got.R)-40) > 2 || math.Abs(float64(got.G)-110) > 2 || math.Abs(float64(got.B)-220) > 2 {
		t.Fatalf("present.kage swap Display ICC LUT failed: got %+v want ~(40,110,220)", got)
	}

	// 3. grade.kage with BOTH Creative 3D LUT (green boost) AND Display ICC 33^3 LUT simultaneously
	//    via vertical-stacked image3 atlas (no cross-bleed, both transforms apply in order!).
	creativeN := 9
	creativeData := make([]float32, creativeN*creativeN*creativeN*3)
	for b := range creativeN {
		for gr := range creativeN {
			for r := range creativeN {
				idx := ((b*creativeN+gr)*creativeN + r) * 3
				creativeData[idx+0] = float32(r) / float32(creativeN-1)
				creativeData[idx+1] = float32(math.Min(1.0, float64(gr)/float64(creativeN-1)+0.25))
				creativeData[idx+2] = float32(b) / float32(creativeN-1)
			}
		}
	}
	g.LUTOverride = &CubeLUT3D{
		Size:      creativeN,
		DomainMin: [3]float32{0, 0, 0},
		DomainMax: [3]float32{1, 1, 1},
		Data:      creativeData,
	}
	rec := NewRecipe()
	rec.LUTIntensity = 100
	shG, valsG, imgsG := g.PopulateShaderInputs(bmp, 16, 16, rec, 0, false, false, FullCrop())
	gotCombined := render(shG, valsG, imgsG)
	// Expected: (220,110,40) -> Creative LUT (+64 G -> 220,174,40) -> Display ICC swap R<->B -> ~(40,174,220).
	if math.Abs(float64(gotCombined.R)-40) > 3 || math.Abs(float64(gotCombined.G)-174) > 4 || math.Abs(float64(gotCombined.B)-220) > 3 {
		t.Fatalf("grade.kage combined Creative + Display ICC LUT failed: got %+v want ~(40,174,220)", gotCombined)
	}

	// 4. hdr_present.kage SDR proof applies Display ICC LUT; native HDR scRGB (FloatMode=2) skips SDR Display ICC LUT.
	g.LUTOverride = nil
	g.HDRInput = true
	g.FloatMode = 1 // SDR proof
	g.CICPPrimaries = 1
	g.CICPTransfer = 16
	shHP, valsHP, imgsHP := g.PopulateHDRPresentInputs(bmp, 0, false, false, false, false, FullCrop())
	gotHDRProofSwap := render(shHP, valsHP, imgsHP)
	g.ClearDisplayICCLUT()
	if g.HasDisplayICCLUT() {
		t.Fatal("expected HasDisplayICCLUT() == false after ClearDisplayICCLUT")
	}
	shHPNo, valsHPNo, imgsHPNo := g.PopulateHDRPresentInputs(bmp, 0, false, false, false, false, FullCrop())
	gotHDRProofPlain := render(shHPNo, valsHPNo, imgsHPNo)
	if math.Abs(float64(gotHDRProofSwap.R)-float64(gotHDRProofPlain.B)) > 3 ||
		math.Abs(float64(gotHDRProofSwap.B)-float64(gotHDRProofPlain.R)) > 3 {
		t.Fatalf("hdr_present.kage SDR proof Display ICC LUT did not swap R/B: swap=%+v plain=%+v", gotHDRProofSwap, gotHDRProofPlain)
	}
}

func TestGainMap4TapAndMergedSharpnessClarity(t *testing.T) {
	// 1. 4-tap GainMap downscale filter smooths a sharp alternating-column gain map instead of aliasing.
	baseImg := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	gmImg := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := range 32 {
		for x := range 32 {
			baseImg.SetNRGBA(x, y, color.NRGBA{R: 120, G: 120, B: 120, A: 255})
		}
	}
	for y := range 16 {
		for x := range 16 {
			v := uint8(0)
			if x%2 == 0 {
				v = 255
			}
			gmImg.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}
	baseBmp := ui.NewBitmap(baseImg)
	gmBmp := ui.NewBitmap(gmImg)

	g := NewGPUGrader()
	g.HDRInput = true
	g.FloatMode = 1
	g.DisplayHeadroom = 4.0
	g.GainMap = &decoder.GainMapSpec{
		Bitmap:        gmBmp,
		BasePrimaries: 1,
		MathPrimaries: 1,
		Min:           [3]float32{0, 0, 0},
		Max:           [3]float32{2, 2, 2},
		GammaInv:      [3]float32{1, 1, 1},
		BaseHeadroom:  0,
		AltHeadroom:   2,
	}

	shHP, valsHP, imgsHP := g.PopulateHDRPresentInputs(baseBmp, 0, false, false, false, true, FullCrop())
	ttHP := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			shHP.Draw(p, r, shader.Options{Values: valsHP, Images: imgsHP})
		})
	}, 8, 8)
	ttHP.Frame()
	hpImg := ttHP.Image()
	minR, maxR := 255, 0
	for x := 2; x < 6; x++ {
		r := int(hpImg.RGBAAt(x, 4).R)
		if r < minR {
			minR = r
		}
		if r > maxR {
			maxR = r
		}
	}
	if maxR-minR > 10 {
		t.Fatalf("4-tap GainMap downscale exhibited excessive aliasing spread [%d..%d]", minR, maxR)
	}

	// 2. Merged Sharpness + Clarity in grade.kage enhances edge contrast cleanly in a single 4-tap pass.
	edge := image.NewNRGBA(image.Rect(0, 0, 24, 24))
	for y := range 24 {
		for x := range 24 {
			v := uint8(70)
			if x >= 12 {
				v = 185
			}
			edge.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}
	edgeBmp := ui.NewBitmap(edge)
	g2 := NewGPUGrader()
	recFlat := NewRecipe()
	recBoth := NewRecipe()
	recBoth.Sharpness = 60
	recBoth.Clarity = 40

	renderEdge := func(rec Recipe) *image.RGBA {
		sh, vals, imgs := g2.PopulateShaderInputs(edgeBmp, 24, 24, rec, 0, false, false, FullCrop())
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
				sh.Draw(p, r, shader.Options{Values: vals, Images: imgs})
			})
		}, 24, 24)
		tt.Frame()
		return tt.Image()
	}
	flatImg := renderEdge(recFlat)
	bothImg := renderEdge(recBoth)
	// Bright side next to edge (x=12) should be lifted and dark side (x=11) deepened.
	if bothImg.RGBAAt(12, 12).R <= flatImg.RGBAAt(12, 12).R || bothImg.RGBAAt(11, 12).R >= flatImg.RGBAAt(11, 12).R {
		t.Fatalf("merged Sharpness+Clarity did not enhance edge contrast: flat=(%d,%d) both=(%d,%d)",
			flatImg.RGBAAt(11, 12).R, flatImg.RGBAAt(12, 12).R,
			bothImg.RGBAAt(11, 12).R, bothImg.RGBAAt(12, 12).R)
	}

	// 3. Also confirm hdrResolveDXBC matches HLSL on Windows in default test tag too.
	if runtime.GOOS == "windows" {
		if err := ui.VerifyHDRResolveDXBC(); err != nil {
			t.Fatalf("VerifyHDRResolveDXBC failed: %v", err)
		}
	}
}
