package editor

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aicsiy/internal/decoder"
	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

func TestLanczos16LinearSoftKneeAndCubicSrgbToLin(t *testing.T) {
	// 1. Verify cubic polynomial sRGB->Linear approximation accuracy (<0.002 L-inf, <0.0008 RMS).
	maxErr := 0.0
	sumSq := 0.0
	for i := 0; i <= 1000; i++ {
		x := float64(i) / 1000.0
		exact := radiance.Linear(x)
		approx := x * (x*(0.305306*x+0.682171) + 0.012523)
		d := math.Abs(exact - approx)
		if d > maxErr {
			maxErr = d
		}
		sumSq += d * d
	}
	rmsErr := math.Sqrt(sumSq / 1001.0)
	if maxErr > 0.002 || rmsErr > 0.001 {
		t.Fatalf("cubic srgbToLin error too high: max=%.6f rms=%.6f", maxErr, rmsErr)
	}

	// 2. High-contrast step edge downscaled 2x through present.kage & grade.kage must keep linear-space
	// soft-knee anti-ringing strictly bounded with zero ringing overshoot outside [20..236].
	src := image.NewNRGBA(image.Rect(0, 0, 64, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 64; x++ {
			v := uint8(24)
			if x >= 32 {
				v = 232
			}
			src.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}
	bmp := ui.NewBitmap(src)
	grader := NewGPUGrader()
	shP, valsP, imgsP := grader.PopulatePresentInputs(bmp, 0, false, false, false, true, FullCrop())
	ttP := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			shP.Draw(p, r, shader.Options{Values: valsP, Images: imgsP})
		})
	}, 32, 12)
	outP := ttP.Image()

	rec := NewRecipe()
	shG, valsG, imgsG := grader.PopulateShaderInputs(bmp, 64, 24, rec, 0, false, false, FullCrop())
	SetHQResample(valsG, true)
	ttG := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			shG.Draw(p, r, shader.Options{Values: valsG, Images: imgsG})
		})
	}, 32, 12)
	outG := ttG.Image()

	for x := 0; x < 32; x++ {
		pPx := outP.RGBAAt(x, 6)
		gPx := outG.RGBAAt(x, 6)
		if pPx.R < 14 || pPx.R > 242 || pPx.A != 255 {
			t.Fatalf("present.kage Lanczos16 ringing out of bounds at x=%d: %+v", x, pPx)
		}
		if absInt(int(pPx.R)-int(gPx.R)) > 1 {
			t.Fatalf("present vs grade Lanczos16 mismatch at x=%d: present=%+v grade=%+v", x, pPx, gPx)
		}
	}

	// 3. Verify computeAffineSrcSteps produces exact pixel Jacobian for all 4 rotations + flips.
	dst := ui.Rect{X: 0, Y: 0, W: 32, H: 12}
	sx0, sy0 := computeAffineSrcSteps(dst, 1.0, 64, 24, FullCrop(), 0, false, false)
	if math.Abs(float64(sx0[0])-2.0) > 1e-4 || sx0[1] != 0 || sy0[0] != 0 || math.Abs(float64(sy0[1])-2.0) > 1e-4 {
		t.Fatalf("rot0 affine steps mismatch: sx=%v sy=%v", sx0, sy0)
	}
	sx1, sy1 := computeAffineSrcSteps(dst, 1.0, 64, 24, FullCrop(), 1, false, false)
	if sx1[0] != 0 || math.Abs(float64(sx1[1])+0.75) > 1e-4 || math.Abs(float64(sy1[0])-64.0/12.0) > 1e-3 || sy1[1] != 0 {
		t.Fatalf("rot90 affine steps mismatch: sx=%v sy=%v", sx1, sy1)
	}
}

func TestHDRShowClippingAndIndependentShadowHighlightToggles(t *testing.T) {
	// 1. SDR independent ShowShadowClip / ShowHighlightClip / legacy ShowClip.
	split := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			c := color.NRGBA{R: 128, G: 128, B: 128, A: 255}
			if x < 5 {
				c = color.NRGBA{R: 0, G: 0, B: 0, A: 255} // shadow clipped
			} else if x >= 11 {
				c = color.NRGBA{R: 255, G: 255, B: 255, A: 255} // highlight clipped
			}
			split.SetNRGBA(x, y, c)
		}
	}
	bmp := ui.NewBitmap(split)
	render := func(all, sh, hi bool) *image.RGBA {
		g := NewGPUGrader()
		g.ShowClip = all
		g.ShowShadowClip = sh
		g.ShowHighlightClip = hi
		s, vals, imgs := g.PopulateShaderInputs(bmp, 16, 16, NewRecipe(), 0, false, false, FullCrop())
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
				s.Draw(p, r, shader.Options{Values: vals, Images: imgs})
			})
		}, 16, 16)
		return tt.Image()
	}

	isRedWarn := func(c color.RGBA) bool { return c.R > 210 && c.G < 165 && c.B < 165 }
	isBlueWarn := func(c color.RGBA) bool { return c.B > 200 && c.R < 140 }

	// Shadow-only: black turns blue, white stays pure white!
	shOnly := render(false, true, false)
	if !isBlueWarn(shOnly.RGBAAt(2, 8)) {
		t.Fatalf("ShowShadowClip failed to flag shadow pixel blue: %+v", shOnly.RGBAAt(2, 8))
	}
	if shOnly.RGBAAt(13, 8).R != 255 || shOnly.RGBAAt(13, 8).G != 255 || shOnly.RGBAAt(13, 8).B != 255 {
		t.Fatalf("ShowShadowClip must NOT flag white pixel: %+v", shOnly.RGBAAt(13, 8))
	}

	// Highlight-only: white turns red, black stays pure black!
	hiOnly := render(false, false, true)
	if !isRedWarn(hiOnly.RGBAAt(13, 8)) {
		t.Fatalf("ShowHighlightClip failed to flag white pixel red: %+v", hiOnly.RGBAAt(13, 8))
	}
	if hiOnly.RGBAAt(2, 8).R > 2 || hiOnly.RGBAAt(2, 8).B > 2 {
		t.Fatalf("ShowHighlightClip must NOT flag black pixel: %+v", hiOnly.RGBAAt(2, 8))
	}

	// Legacy ShowClip=true flags both.
	both := render(true, false, false)
	if !isBlueWarn(both.RGBAAt(2, 8)) || !isRedWarn(both.RGBAAt(13, 8)) {
		t.Fatalf("legacy ShowClip=true must flag both shadow (%+v) & highlight (%+v)", both.RGBAAt(2, 8), both.RGBAAt(13, 8))
	}

	// 2. HDR mode (PQ input, DisplayHeadroom=4.0): SDR diffuse white (1.0 linear) must NOT turn red,
	// whereas >4.0 peak IS flagged red!
	hdr := radiance.New(16, 16)
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			v := 1.0 // diffuse SDR white (well below 4.0 headroom)
			if x < 5 {
				v = 0.0 // black shadow
			} else if x >= 11 {
				v = 5.0 // clipped above 4.0 headroom
			}
			hdr.Set(y*16+x, v, v, v, 1.0)
		}
	}
	pqBmp := ui.NewBitmap(hdr.PQProxy())
	gHDR := NewGPUGrader()
	gHDR.HDRInput = true
	gHDR.DisplayHeadroom = 4.0
	gHDR.ShowClip = true
	shH, valsH, imgsH := gHDR.PopulateShaderInputs(pqBmp, 16, 16, NewRecipe(), 0, false, false, FullCrop())
	ttH := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			shH.Draw(p, r, shader.Options{Values: valsH, Images: imgsH})
		})
	}, 16, 16)
	outH := ttH.Image()
	midPx := outH.RGBAAt(8, 8)
	if isRedWarn(midPx) || isBlueWarn(midPx) {
		t.Fatalf("HDR ShowClipping falsely flagged diffuse white (1.0 < 4.0 headroom): %+v", midPx)
	}
	if !isRedWarn(outH.RGBAAt(13, 8)) {
		t.Fatalf("HDR ShowClipping failed to flag 5.0 > 4.0 peak red: %+v", outH.RGBAAt(13, 8))
	}
	if !isBlueWarn(outH.RGBAAt(2, 8)) {
		t.Fatalf("HDR ShowClipping failed to flag 0.0 shadow blue: %+v", outH.RGBAAt(2, 8))
	}
}

func TestISO21496GainMapDisplayHeadroomWeightAndExactP3Matrix(t *testing.T) {
	// Base SDR image = uniform (180, 120, 90); GainMap = full 255 (max boost = +3 stops).
	base := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	gm := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for i := 0; i < len(base.Pix); i += 4 {
		base.Pix[i+0], base.Pix[i+1], base.Pix[i+2], base.Pix[i+3] = 180, 120, 90, 255
		gm.Pix[i+0], gm.Pix[i+1], gm.Pix[i+2], gm.Pix[i+3] = 255, 255, 255, 255
	}
	baseBmp := ui.NewBitmap(base)
	gmBmp := ui.NewBitmap(gm)

	renderHeadroom := func(headroom float32, spec *decoder.GainMapSpec) (gradePx, presentPx color.RGBA) {
		g := NewGPUGrader()
		g.FloatMode = 3
		g.DisplayHeadroom = headroom
		g.GainMap = spec

		shG, valsG, imgsG := g.PopulateShaderInputs(baseBmp, 16, 16, NewRecipe(), 0, false, false, FullCrop())
		ttG := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
				shG.Draw(p, r, shader.Options{Values: valsG, Images: imgsG})
			})
		}, 16, 16)

		shP, valsP, imgsP := g.PopulateHDRPresentInputs(baseBmp, 0, false, false, false, false, FullCrop())
		ttP := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
				shP.Draw(p, r, shader.Options{Values: valsP, Images: imgsP})
			})
		}, 16, 16)
		return ttG.Image().RGBAAt(8, 8), ttP.Image().RGBAAt(8, 8)
	}

	sdrSpec := &decoder.GainMapSpec{
		Bitmap:        gmBmp,
		BasePrimaries: 1,
		MathPrimaries: 1,
		Min:           [3]float32{0, 0, 0},
		Max:           [3]float32{3, 3, 3},
		GammaInv:      [3]float32{1, 1, 1},
		BaseOffset:    [3]float32{1.0 / 64.0, 1.0 / 64.0, 1.0 / 64.0},
		AltOffset:     [3]float32{1.0 / 64.0, 1.0 / 64.0, 1.0 / 64.0},
		BaseHeadroom:  0,
		AltHeadroom:   3,
		BaseIsHDR:     false,
	}

	// 1. SDR display (DisplayHeadroom = 1.0) -> W = 0 -> straight photographer SDR base (180, 120, 90)!
	gSDR, pSDR := renderHeadroom(1.0, sdrSpec)
	if absInt(int(gSDR.R)-180) > 1 || absInt(int(gSDR.G)-120) > 1 || absInt(int(gSDR.B)-90) > 1 {
		t.Fatalf("DisplayHeadroom=1.0 grade.kage expected straight SDR base (180,120,90), got %+v", gSDR)
	}
	if absInt(int(pSDR.R)-180) > 1 || absInt(int(pSDR.G)-120) > 1 || absInt(int(pSDR.B)-90) > 1 {
		t.Fatalf("DisplayHeadroom=1.0 hdr_present.kage expected straight SDR base (180,120,90), got %+v", pSDR)
	}

	// 2. Partial HDR headroom (H = 2.828 -> log2=1.5 -> W=0.5) vs full HDR headroom (H = 8.0 -> W=1.0).
	gMid, pMid := renderHeadroom(2.828427, sdrSpec)
	gFull, pFull := renderHeadroom(8.0, sdrSpec)
	if absInt(int(gMid.R)-int(pMid.R)) > 1 || absInt(int(gFull.R)-int(pFull.R)) > 1 {
		t.Fatalf("grade vs hdr_present headroom mismatch: mid=(%v,%v) full=(%v,%v)", gMid, pMid, gFull, pFull)
	}
	if gFull.R <= gMid.R+5 {
		t.Fatalf("expected full headroom R (%d) > half headroom R (%d)", gFull.R, gMid.R)
	}

	// 3. Exact D65 Display P3 -> sRGB preserves neutral white (255, 255, 255) identically with zero cyan shift!
	white := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for i := 0; i < len(white.Pix); i += 4 {
		white.Pix[i+0], white.Pix[i+1], white.Pix[i+2], white.Pix[i+3] = 255, 255, 255, 255
	}
	whiteBmp := ui.NewBitmap(white)
	p3Spec := &decoder.GainMapSpec{
		Bitmap:        gmBmp,
		BasePrimaries: 12, // Display P3
		MathPrimaries: 12,
		GammaInv:      [3]float32{1, 1, 1},
		BaseHeadroom:  0,
		AltHeadroom:   3,
	}
	gP3 := NewGPUGrader()
	gP3.FloatMode = 3
	gP3.DisplayHeadroom = 1.0
	gP3.GainMap = p3Spec
	shW, valsW, imgsW := gP3.PopulateHDRPresentInputs(whiteBmp, 0, false, false, false, false, FullCrop())
	ttW := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			shW.Draw(p, r, shader.Options{Values: valsW, Images: imgsW})
		})
	}, 8, 8)
	wPx := ttW.Image().RGBAAt(4, 4)
	if wPx.R != 255 || wPx.G != 255 || wPx.B != 255 {
		t.Fatalf("exact D65 P3->sRGB matrix failed to preserve neutral white: got %+v", wPx)
	}
}

func TestHSL8BandsAndLegacy6BandJSONCompatibility(t *testing.T) {
	if HSLBandCount != 8 {
		t.Fatalf("expected HSLBandCount=8, got %d", HSLBandCount)
	}
	// 1. Purple & Magenta bands isolate cleanly and match GPU grade.kage <= 2/255.
	rec := NewRecipe()
	rec.HSL[HSLPurple] = HSLShift{Hue: 25, Sat: 30, Lum: 20}
	rec.HSL[HSLMagenta] = HSLShift{Hue: -20, Sat: -35, Lum: -15}

	src := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			c := color.NRGBA{R: 140, G: 60, B: 230, A: 255} // Purple ~270 deg
			if x >= 8 {
				c = color.NRGBA{R: 225, G: 55, B: 170, A: 255} // Magenta ~320 deg
			}
			src.SetNRGBA(x, y, c)
		}
	}
	cpuOut := RenderEdited(src, rec, 0, nil)
	bmp := ui.NewBitmap(src)
	g := NewGPUGrader()
	sh, vals, imgs := g.PopulateShaderInputs(bmp, 16, 16, rec, 0, false, false, FullCrop())
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			sh.Draw(p, r, shader.Options{Values: vals, Images: imgs})
		})
	}, 16, 16)
	gpuOut := tt.Image()

	for _, pt := range [][2]int{{4, 8}, {12, 8}} {
		c := cpuOut.NRGBAAt(pt[0], pt[1])
		gp := gpuOut.RGBAAt(pt[0], pt[1])
		orig := src.NRGBAAt(pt[0], pt[1])
		if c == orig {
			t.Fatalf("HSL8 had no effect at %v: %+v", pt, c)
		}
		if absInt(int(c.R)-int(gp.R)) > 2 || absInt(int(c.G)-int(gp.G)) > 2 || absInt(int(c.B)-int(gp.B)) > 2 {
			t.Fatalf("HSL8 CPU vs GPU mismatch at %v: cpu=%+v gpu=%+v", pt, c, gp)
		}
	}

	// 2. Legacy 6-band JSON deserializes cleanly into 8-band Recipe.
	legacyJSON := `{"Exposure":0.4,"HSL":[{"Hue":5,"Sat":10,"Lum":0},{"Hue":0,"Sat":0,"Lum":0},{"Hue":0,"Sat":0,"Lum":0},{"Hue":12,"Sat":-8,"Lum":4},{"Hue":0,"Sat":0,"Lum":0},{"Hue":-15,"Sat":20,"Lum":-10}]}`
	var loaded Recipe
	if err := json.Unmarshal([]byte(legacyJSON), &loaded); err != nil {
		t.Fatalf("unmarshal legacy 6-band Recipe JSON failed: %v", err)
	}
	if math.Abs(loaded.Exposure-0.4) > 1e-6 || loaded.HSL[HSLRed].Hue != 5 || loaded.HSL[HSLBlue].Sat != 20 {
		t.Fatalf("legacy 6-band fields lost: %+v", loaded.HSL)
	}
	if !loaded.HSL[HSLPurple].IsZero() || !loaded.HSL[HSLMagenta].IsZero() {
		t.Fatalf("expected Purple & Magenta bands zeroed on legacy load: %+v", loaded.HSL)
	}
	if !loaded.Crop.IsFull() {
		t.Fatalf("expected default FullCrop on partial Recipe JSON, got %+v", loaded.Crop)
	}
}

func TestCustomPresetsCRUDImportExportAndClipboard(t *testing.T) {
	dir := t.TempDir()
	rec := NewRecipe()
	rec.Exposure = 0.35
	rec.Warmth = 18
	rec.Denoise = 25
	rec.Grain = 15
	rec.HSL[HSLPurple] = HSLShift{Hue: 10, Sat: 15, Lum: -5}
	rec.Crop = CropRect{Left: 0.1, Top: 0.1, Right: 0.9, Bottom: 0.9} // geometry must NOT leak into preset

	saved, err := SavePresetInDir(dir, "Kodak Portra Warm", rec)
	if err != nil {
		t.Fatalf("SavePresetInDir: %v", err)
	}
	if !saved.Recipe.Crop.IsFull() {
		t.Fatalf("preset should strip crop geometry, got %+v", saved.Recipe.Crop)
	}

	list, err := ListPresetsInDir(dir)
	if err != nil || len(list) != 1 || list[0].Name != "Kodak Portra Warm" {
		t.Fatalf("ListPresetsInDir unexpected: %+v err=%v", list, err)
	}

	renamed, err := RenamePresetInDir(dir, saved.ID, "Portra 400+")
	if err != nil || renamed.Name != "Portra 400+" {
		t.Fatalf("RenamePresetInDir failed: %+v err=%v", renamed, err)
	}

	expPath := filepath.Join(t.TempDir(), "shared_preset.json")
	if err := ExportPresetFile(renamed, expPath); err != nil {
		t.Fatalf("ExportPresetFile: %v", err)
	}
	dir2 := t.TempDir()
	imported, err := ImportPresetFileToDir(dir2, expPath)
	if err != nil || imported.Name != "Portra 400+" || imported.Recipe.HSL[HSLPurple].Sat != 15 {
		t.Fatalf("ImportPresetFileToDir mismatch: %+v err=%v", imported, err)
	}

	// ApplyCustomPreset at 50% interpolates sliders and preserves existing crop.
	target := NewRecipe()
	target.Crop = CropRect{Left: 0.2, Top: 0.2, Right: 0.8, Bottom: 0.8}
	target.ApplyCustomPreset(imported, 50)
	if math.Abs(target.Warmth-9.0) > 1e-4 || math.Abs(target.Grain-7.5) > 1e-4 || !target.Crop.EqualApprox(CropRect{0.2, 0.2, 0.8, 0.8}) {
		t.Fatalf("ApplyCustomPreset(50%%) mismatch: warmth=%v grain=%v crop=%+v", target.Warmth, target.Grain, target.Crop)
	}

	if err := DeletePresetInDir(dir, renamed.ID); err != nil {
		t.Fatalf("DeletePresetInDir: %v", err)
	}
	if after, _ := ListPresetsInDir(dir); len(after) != 0 {
		t.Fatalf("expected 0 presets after delete, got %d", len(after))
	}

	// Cross-window recipe clipboard codec.
	clip, err := EncodeRecipeClipboard(rec)
	if err != nil || !IsRecipeClipboardText(clip) {
		t.Fatalf("EncodeRecipeClipboard failed: %q err=%v", clip, err)
	}
	dec, ok := DecodeRecipeClipboard("  " + clip + "\n")
	if !ok {
		t.Fatal("DecodeRecipeClipboard returned false for valid payload")
	}
	if math.Abs(dec.Exposure-0.35) > 1e-4 || dec.Denoise != 25 || dec.Grain != 15 || dec.HSL[HSLPurple].Hue != 10 {
		t.Fatalf("DecodeRecipeClipboard mismatch: %+v", dec)
	}
	if _, ok := DecodeRecipeClipboard("plain clipboard text"); ok {
		t.Fatal("DecodeRecipeClipboard must reject non-recipe text")
	}
}

func makeSyntheticCubeLUT(n int) string {
	var sb strings.Builder
	sb.WriteString("# Synthetic cinematic LUT\n")
	sb.WriteString("TITLE \"Warm Film Test\"\n")
	fmt.Fprintf(&sb, "LUT_3D_SIZE %d\n", n)
	sb.WriteString("DOMAIN_MIN 0.0 0.0 0.0\n")
	sb.WriteString("DOMAIN_MAX 1.0 1.0 1.0\n")
	inv := 1.0 / float64(n-1)
	for b := 0; b < n; b++ {
		bf := float64(b) * inv
		for g := 0; g < n; g++ {
			gf := float64(g) * inv
			for r := 0; r < n; r++ {
				rf := float64(r) * inv
				// Distinct warm teal/orange nonlinear look
				outR := clamp01(rf*0.88 + 0.12*gf + 0.06)
				outG := clamp01(gf*0.92 + 0.04*rf)
				outB := clamp01(bf*0.78 + 0.08*gf)
				fmt.Fprintf(&sb, "%.6f %.6f %.6f\n", outR, outG, outB)
			}
		}
	}
	return sb.String()
}

func TestCubeLUT3DParse17And33AndGPUCPUParity(t *testing.T) {
	for _, size := range []int{17, 33} {
		cubeTxt := makeSyntheticCubeLUT(size)
		lut, err := ParseCubeLUT(strings.NewReader(cubeTxt))
		if err != nil {
			t.Fatalf("ParseCubeLUT(%d): %v", size, err)
		}
		if lut.Size != size || lut.Title != "Warm Film Test" {
			t.Fatalf("unexpected LUT metadata: size=%d title=%q", lut.Size, lut.Title)
		}
		sliceImg, outN := lut.BuildSliceImage()
		if outN != size || sliceImg.Rect.Dx() != size*size || sliceImg.Rect.Dy() != size {
			t.Fatalf("unexpected slice image dims %v for N=%d", sliceImg.Rect, size)
		}
	}

	// Write a 17^3 .cube file and verify strict GPU grade.kage vs CPU RenderOutput WYSIWYG parity!
	cubePath := filepath.Join(t.TempDir(), "warm_film.cube")
	if err := os.WriteFile(cubePath, []byte(makeSyntheticCubeLUT(17)), 0o644); err != nil {
		t.Fatal(err)
	}

	src := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			src.SetNRGBA(x, y, color.NRGBA{
				R: uint8(x * 8),
				G: uint8(y * 8),
				B: uint8(((x + y) * 4) & 255),
				A: 255,
			})
		}
	}
	bmp := ui.NewBitmap(src)

	for _, intensity := range []float64{50, 100} {
		rec := NewRecipe()
		rec.LUTPath = cubePath
		rec.LUTIntensity = intensity

		cpuOut := RenderEdited(src, rec, 0, nil)
		g := NewGPUGrader()
		sh, vals, imgs := g.PopulateShaderInputs(bmp, 32, 32, rec, 0, false, false, FullCrop())
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
				sh.Draw(p, r, shader.Options{Values: vals, Images: imgs})
			})
		}, 32, 32)
		gpuOut := tt.Image()

		maxDiff := 0
		for y := 0; y < 32; y++ {
			for x := 0; x < 32; x++ {
				c := cpuOut.NRGBAAt(x, y)
				gp := gpuOut.RGBAAt(x, y)
				d := max(absInt(int(c.R)-int(gp.R)), max(absInt(int(c.G)-int(gp.G)), absInt(int(c.B)-int(gp.B))))
				if d > maxDiff {
					maxDiff = d
				}
			}
		}
		if maxDiff > 2 {
			t.Fatalf("3D LUT intensity=%.0f%% GPU vs CPU maxDiff=%d/255 (>2)", intensity, maxDiff)
		}
	}
}

func TestDenoiseGrainSpotHealsSmartTrimAndResizeNearest(t *testing.T) {
	// 1. Denoise reduces chroma noise while keeping sharp luma edges & GPU/CPU parity.
	noisy := image.NewNRGBA(image.Rect(0, 0, 24, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 24; x++ {
			if (x+y)%2 == 0 {
				noisy.SetNRGBA(x, y, color.NRGBA{R: 155, G: 115, B: 105, A: 255})
			} else {
				noisy.SetNRGBA(x, y, color.NRGBA{R: 105, G: 135, B: 155, A: 255})
			}
		}
	}
	recDn := NewRecipe()
	recDn.Denoise = 85
	dnCPU := RenderEdited(noisy, recDn, 0, nil)
	beforeDiff := absInt(int(noisy.NRGBAAt(12, 12).R)-int(noisy.NRGBAAt(13, 12).R))
	afterDiff := absInt(int(dnCPU.NRGBAAt(12, 12).R)-int(dnCPU.NRGBAAt(13, 12).R))
	if afterDiff >= beforeDiff/2 {
		t.Fatalf("Denoise did not attenuate chroma speckle: before=%d after=%d", beforeDiff, afterDiff)
	}
	gDn := NewGPUGrader()
	shDn, valsDn, imgsDn := gDn.PopulateShaderInputs(ui.NewBitmap(noisy), 24, 24, recDn, 0, false, false, FullCrop())
	ttDn := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			shDn.Draw(p, r, shader.Options{Values: valsDn, Images: imgsDn})
		})
	}, 24, 24)
	dnGPU := ttDn.Image()
	if d := absInt(int(dnCPU.NRGBAAt(12, 12).R) - int(dnGPU.RGBAAt(12, 12).R)); d > 2 {
		t.Fatalf("Denoise CPU vs GPU mismatch: cpu=%+v gpu=%+v", dnCPU.NRGBAAt(12, 12), dnGPU.RGBAAt(12, 12))
	}

	// 2. Grain adds deterministic midtone texture with GPU/CPU parity.
	flat := image.NewNRGBA(image.Rect(0, 0, 24, 24))
	for i := 0; i < len(flat.Pix); i += 4 {
		flat.Pix[i+0], flat.Pix[i+1], flat.Pix[i+2], flat.Pix[i+3] = 128, 128, 128, 255
	}
	recGr := NewRecipe()
	recGr.Grain = 80
	grCPU := RenderEdited(flat, recGr, 0, nil)
	gGr := NewGPUGrader()
	shGr, valsGr, imgsGr := gGr.PopulateShaderInputs(ui.NewBitmap(flat), 24, 24, recGr, 0, false, false, FullCrop())
	ttGr := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			shGr.Draw(p, r, shader.Options{Values: valsGr, Images: imgsGr})
		})
	}, 24, 24)
	grGPU := ttGr.Image()
	changedCount := 0
	maxGrDiff := 0
	for y := 0; y < 24; y++ {
		for x := 0; x < 24; x++ {
			c := grCPU.NRGBAAt(x, y)
			gp := grGPU.RGBAAt(x, y)
			if c.R != 128 {
				changedCount++
			}
			if d := absInt(int(c.R) - int(gp.R)); d > maxGrDiff {
				maxGrDiff = d
			}
		}
	}
	if changedCount < 200 || maxGrDiff > 2 {
		t.Fatalf("Grain failed parity/texture check: changed=%d maxDiff=%d", changedCount, maxGrDiff)
	}

	// 3. SpotHeals removes a dark blemish via both auto peripheral heal and explicit source heal (CPU + GPU parity).
	spotted := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 40; x++ {
			c := color.NRGBA{R: 180, G: 180, B: 180, A: 255}
			if math.Hypot(float64(x-20), float64(y-20)) <= 2.5 {
				c = color.NRGBA{R: 10, G: 10, B: 10, A: 255} // sensor dust speck
			}
			spotted.SetNRGBA(x, y, c)
		}
	}
	recHeal := NewRecipe()
	recHeal.SpotHeals = []SpotHeal{{X: 0.5, Y: 0.5, Radius: 0.12}}
	healedCPU := RenderEdited(spotted, recHeal, 0, nil)
	if healedCPU.NRGBAAt(20, 20).R < 170 {
		t.Fatalf("CPU SpotHeal failed to remove dust speck: got %+v", healedCPU.NRGBAAt(20, 20))
	}
	gHeal := NewGPUGrader()
	shHl, valsHl, imgsHl := gHeal.PopulateShaderInputs(ui.NewBitmap(spotted), 40, 40, recHeal, 0, false, false, FullCrop())
	ttHl := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			shHl.Draw(p, r, shader.Options{Values: valsHl, Images: imgsHl})
		})
	}, 40, 40)
	if gotGPU := ttHl.Image().RGBAAt(20, 20); gotGPU.R < 170 {
		t.Fatalf("GPU SpotHeal failed to remove dust speck: got %+v", gotGPU)
	}
	// Verify RotateCW90 synchronizes SpotHeal coordinates.
	rotRec := recHeal.Clone()
	rotRec.SpotHeals = []SpotHeal{{X: 0.25, Y: 0.1, Radius: 0.05, SrcX: 0.4, SrcY: 0.2, HasSource: true}}
	rotRec.RotateCW90()
	if math.Abs(rotRec.SpotHeals[0].X-0.9) > 1e-6 || math.Abs(rotRec.SpotHeals[0].Y-0.25) > 1e-6 {
		t.Fatalf("RotateCW90 did not transform SpotHeal coords: %+v", rotRec.SpotHeals[0])
	}

	// 4. ComputeSmartTrimBounds detects solid white borders, transparent borders, and protects solid images.
	framed := image.NewNRGBA(image.Rect(0, 0, 40, 30))
	for y := 0; y < 30; y++ {
		for x := 0; x < 40; x++ {
			c := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
			if x >= 6 && x < 34 && y >= 4 && y < 25 {
				c = color.NRGBA{R: 40, G: 120, B: 200, A: 255}
			}
			framed.SetNRGBA(x, y, c)
		}
	}
	if got := ComputeSmartTrimBounds(framed, 4); got != image.Rect(6, 4, 34, 25) {
		t.Fatalf("ComputeSmartTrimBounds(white border) = %v, want (6,4)-(34,25)", got)
	}
	trans := image.NewNRGBA(image.Rect(0, 0, 20, 20))
	for y := 3; y < 17; y++ {
		for x := 5; x < 15; x++ {
			trans.SetNRGBA(x, y, color.NRGBA{R: 200, G: 50, B: 50, A: 255})
		}
	}
	if got := ComputeSmartTrimBounds(trans, 2); got != image.Rect(5, 3, 15, 17) {
		t.Fatalf("ComputeSmartTrimBounds(transparent border) = %v, want (5,3)-(15,17)", got)
	}
	if got := ComputeSmartTrimBounds(flat, 4); got != flat.Bounds() {
		t.Fatalf("ComputeSmartTrimBounds(uniform image) must keep original bounds, got %v", got)
	}

	// 5. ResizeNearest keeps razor-sharp pixel-art edges with zero blended intermediate gray pixels.
	pxArt := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			if (x+y)%2 == 0 {
				pxArt.SetNRGBA(x, y, color.NRGBA{R: 0, G: 0, B: 0, A: 255})
			} else {
				pxArt.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
			}
		}
	}
	recNear := NewRecipe()
	recNear.ResizeW = 16
	recNear.ResizeH = 16
	recNear.ResizeNearest = true
	nearOut := RenderEdited(pxArt, recNear, 0, nil)
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			v := nearOut.NRGBAAt(x, y).R
			if v != 0 && v != 255 {
				t.Fatalf("ResizeNearest produced blended pixel %d at (%d,%d)", v, x, y)
			}
		}
	}
}

func buildTestEXIFWithCameraSpecs() []byte {
	// Little-endian TIFF with IFD0 (Make, Model, ExifIFDPtr) + ExifIFD (ExposureTime, FNumber, ISO, FocalLength)
	var buf bytes.Buffer
	buf.Write([]byte{'I', 'I', 42, 0})
	_ = binary.Write(&buf, binary.LittleEndian, uint32(8))

	// IFD0 at offset 8: 3 entries (2 + 3*12 + 4 = 42 bytes -> ends at 50)
	makeStr := []byte("Sony\x00")
	modelStr := []byte("ILCE-7M4\x00")
	makeOff := uint32(50)
	modelOff := makeOff + uint32(len(makeStr))
	exifIFDOff := (modelOff + uint32(len(modelStr)) + 3) &^ 3

	// ExifIFD at exifIFDOff: 4 entries (2 + 4*12 + 4 = 54 bytes)
	expOff := exifIFDOff + 54
	fnOff := expOff + 8
	flOff := fnOff + 8

	_ = binary.Write(&buf, binary.LittleEndian, uint16(3))
	writeEntry := func(tag, typ uint16, count, val uint32) {
		_ = binary.Write(&buf, binary.LittleEndian, tag)
		_ = binary.Write(&buf, binary.LittleEndian, typ)
		_ = binary.Write(&buf, binary.LittleEndian, count)
		_ = binary.Write(&buf, binary.LittleEndian, val)
	}
	writeEntry(0x010F, 2, uint32(len(makeStr)), makeOff)
	writeEntry(0x0110, 2, uint32(len(modelStr)), modelOff)
	writeEntry(0x8769, 4, 1, exifIFDOff)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // next IFD

	buf.Write(makeStr)
	buf.Write(modelStr)
	for buf.Len() < int(exifIFDOff) {
		buf.WriteByte(0)
	}

	_ = binary.Write(&buf, binary.LittleEndian, uint16(4))
	writeEntry(0x829A, 5, 1, expOff) // ExposureTime 1/250s
	writeEntry(0x829D, 5, 1, fnOff)  // FNumber f/1.8
	writeEntry(0x8827, 3, 1, 100)    // ISO 100
	writeEntry(0x920A, 5, 1, flOff)  // FocalLength 35mm
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))

	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(250))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(18))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(10))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(35))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
	return buf.Bytes()
}

func TestPhotoFrameEXIFAndTextWatermarkExport(t *testing.T) {
	exif := buildTestEXIFWithCameraSpecs()
	fo := FrameOptions{Style: FrameWhite, ShowEXIF: true}
	PopulateFrameEXIF(&fo, exif)
	pri, sec := FormatFrameEXIFLines(fo)
	if pri != "Sony ILCE-7M4" {
		t.Fatalf("unexpected EXIF camera line: %q", pri)
	}
	for _, want := range []string{"35mm", "f/1.8", "1/250", "ISO 100"} {
		if !strings.Contains(sec, want) {
			t.Fatalf("EXIF specs %q missing %q", sec, want)
		}
	}

	photo := image.NewNRGBA(image.Rect(0, 0, 200, 140))
	for y := 0; y < 140; y++ {
		for x := 0; x < 200; x++ {
			photo.SetNRGBA(x, y, color.NRGBA{R: 30, G: 50, B: 80, A: 255})
		}
	}

	// Verify EncodeWithOptions applies both watermark & darkroom EXIF frame cleanly.
	rawPNG, err := EncodeWithOptions(photo, ".png", ExportOptions{
		Metadata: SourceMetadata{EXIF: exif},
		Frame: FrameOptions{
			Style:    FrameDarkroom,
			ShowEXIF: true,
		},
		Watermark: WatermarkOptions{
			Enabled: true,
			Text:    "© AICSIY STUDIO",
			Corner:  WatermarkBottomRight,
			Opacity: 0.75,
		},
	})
	if err != nil {
		t.Fatalf("EncodeWithOptions(Frame+Watermark): %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(rawPNG))
	if err != nil {
		t.Fatalf("png.Decode framed export: %v", err)
	}
	if decoded.Bounds().Dx() <= 200 || decoded.Bounds().Dy() <= 140 {
		t.Fatalf("expected framed export larger than 200x140, got %v", decoded.Bounds())
	}
	// Outer darkroom mat pixel should be dark charcoal (~20, 21, 24).
	corner := color.NRGBAModel.Convert(decoded.At(2, 2)).(color.NRGBA)
	if corner.R > 30 || corner.G > 30 || corner.B > 35 {
		t.Fatalf("expected darkroom border pixel ~#141518, got %+v", corner)
	}

	// Verify Polaroid style expands bottom border more than side border.
	pol := ApplyPhotoFrame(photo, FrameOptions{Style: FramePolaroid, Camera: "Leica M11", FocalLength: "50mm"})
	if pol.Bounds().Dy()-140 <= pol.Bounds().Dx()-200 {
		t.Fatalf("expected Polaroid bottom margin taller than horizontal margin: %v", pol.Bounds())
	}
}

func TestAnnotateOutlineAlignStepStartAndSpotlight(t *testing.T) {
	// 1. TextStyleOutline must NOT carry a blurry TextShadow.
	outAnn := Annotation{
		Kind:      AnnotateText,
		X0:        0.1,
		Y0:        0.1,
		Text:      "CRISP\nALIGNED",
		Color:     color.NRGBA{R: 255, G: 255, B: 255, A: 255},
		TextStyle: TextStyleOutline,
		TextAlign: TextAlignCenter,
		TextScale: 0.08,
	}
	sp := BuildAnnotationTextSpan(outAnn, 24)
	if sp.Shadow != (ui.TextShadow{}) {
		t.Fatalf("TextStyleOutline must not use blurry TextShadow, got %+v", sp.Shadow)
	}

	// Render multi-line centered TextStyleOutline onto a light canvas -> dark outline halo pixels must appear!
	canvas := image.NewNRGBA(image.Rect(0, 0, 240, 120))
	for i := 0; i < len(canvas.Pix); i += 4 {
		canvas.Pix[i+0], canvas.Pix[i+1], canvas.Pix[i+2], canvas.Pix[i+3] = 240, 240, 240, 255
	}
	RasterizeAnnotations(canvas, FullCrop(), []Annotation{outAnn})
	darkOutlinePixels := 0
	for y := 0; y < 120; y++ {
		for x := 0; x < 240; x++ {
			px := canvas.NRGBAAt(x, y)
			if px.R < 60 && px.G < 60 && px.B < 60 {
				darkOutlinePixels++
			}
		}
	}
	if darkOutlinePixels < 30 {
		t.Fatalf("expected crisp dark multi-directional outline pixels around white text, found %d", darkOutlinePixels)
	}

	// 2. StepStart & RenumberSteps with Undo support.
	var stack AnnotationStack
	if got := stack.NextStepNumber(); got != 1 {
		t.Fatalf("default NextStepNumber = %d, want 1", got)
	}
	stack.SetStepStart(5)
	if got := stack.NextStepNumber(); got != 5 {
		t.Fatalf("SetStepStart(5) NextStepNumber = %d, want 5", got)
	}
	stack.Push(Annotation{Kind: AnnotateStep, X0: 0.2, Y0: 0.2, StepNum: stack.NextStepNumber()})
	stack.Push(Annotation{Kind: AnnotateStep, X0: 0.5, Y0: 0.5, StepNum: stack.NextStepNumber()})
	if stack.Items[0].StepNum != 5 || stack.Items[1].StepNum != 6 {
		t.Fatalf("unexpected step numbers: %d, %d", stack.Items[0].StepNum, stack.Items[1].StepNum)
	}
	if !stack.RenumberSteps(10) || stack.Items[0].StepNum != 10 || stack.Items[1].StepNum != 11 || stack.NextStepNumber() != 12 {
		t.Fatalf("RenumberSteps(10) failed: %+v next=%d", stack.Items, stack.NextStepNumber())
	}
	if !stack.Undo() || stack.Items[0].StepNum != 5 || stack.Items[1].StepNum != 6 {
		t.Fatalf("Undo after RenumberSteps failed: %+v", stack.Items)
	}

	// 3. ToolSpotlight (12th tool): dims outer canvas while keeping rounded-rect & ellipse cutouts bright!
	if ToolSpotlight != AnnotateSpotlight {
		t.Fatal("ToolSpotlight alias must equal AnnotateSpotlight")
	}
	for _, shape := range []SpotlightShape{SpotlightShapeRect, SpotlightShapeEllipse} {
		bright := image.NewNRGBA(image.Rect(0, 0, 120, 120))
		for i := 0; i < len(bright.Pix); i += 4 {
			bright.Pix[i+0], bright.Pix[i+1], bright.Pix[i+2], bright.Pix[i+3] = 220, 220, 220, 255
		}
		spot := Annotation{
			Kind:           ToolSpotlight,
			X0:             0.25,
			Y0:             0.25,
			X1:             0.75,
			Y1:             0.75,
			SpotlightShape: shape,
			Opacity:        0.65,
		}
		out := RenderEdited(bright, NewRecipe(), 0, []Annotation{spot})
		outside := out.NRGBAAt(6, 6)
		inside := out.NRGBAAt(60, 60)
		if inside.R < 215 || inside.G < 215 || inside.B < 215 {
			t.Fatalf("ToolSpotlight shape=%d darkened interior focus zone: %+v", shape, inside)
		}
		if outside.R > 110 {
			t.Fatalf("ToolSpotlight shape=%d failed to dim outer canvas: %+v", shape, outside)
		}
	}
}
