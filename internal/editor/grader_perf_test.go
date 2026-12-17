package editor

import (
	"image"
	"image/color"
	"testing"

	"aicsiy/internal/decoder"

	"github.com/egoist/mygo/ui"
)

func TestGPUGraderCurveBitmapReusedInPlace(t *testing.T) {
	g := NewGPUGrader()
	rec1 := NewRecipe()
	rec1.CurveMaster.AddOrSelectKnot(0.5, 0.7)
	bmp1 := g.ensureCurveBitmap(rec1)
	if bmp1 == nil {
		t.Fatal("expected non-nil curve bitmap")
	}

	rec2 := NewRecipe()
	rec2.CurveMaster.AddOrSelectKnot(0.5, 0.25)
	bmp2 := g.ensureCurveBitmap(rec2)
	if bmp2 != bmp1 {
		t.Fatal("expected ensureCurveBitmap to reuse existing *ui.Bitmap via Update() without leaking textures")
	}
	if !g.lastMaster.EqualApprox(rec2.CurveMaster) {
		t.Fatal("expected lastMaster updated to rec2")
	}
}

func TestGPUGraderFastResampleAndClearAssetRefs(t *testing.T) {
	g := NewGPUGrader()
	if g.FastResample {
		t.Fatal("FastResample should default to false")
	}
	if !g.hqResampleEnabled(false) || !g.hqResampleEnabled(true) {
		t.Fatal("expected HQResample enabled by default")
	}

	g.SetFastResample(true)
	if !g.FastResample {
		t.Fatal("SetFastResample(true) did not set FastResample")
	}
	if g.hqResampleEnabled(false) {
		t.Fatal("expected HQResample=false when FastResample=true and pixelated=false")
	}
	if !g.hqResampleEnabled(true) {
		t.Fatal("expected pixelated=true to remain unaffected by FastResample")
	}

	// Verify uniform generation reflects HQResample=0 when FastResample=true.
	bmp := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 16, 16)))
	uFast, _ := g.computePresentUniforms(bmp, 0, false, false, false, g.hqResampleEnabled(false), FullCrop())
	if uFast.hqResample != 0 {
		t.Fatalf("presentUniforms.hqResample = %v, want 0 under FastResample=true", uFast.hqResample)
	}
	g.SetFastResample(false)
	uHQ, _ := g.computePresentUniforms(bmp, 0, false, false, false, g.hqResampleEnabled(false), FullCrop())
	if uHQ.hqResample != 1 {
		t.Fatalf("presentUniforms.hqResample = %v, want 1 under FastResample=false", uHQ.hqResample)
	}

	// Populate all asset references and verify ClearAssetRefs releases every one of them.
	src := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	src.SetNRGBA(4, 4, color.NRGBA{120, 140, 160, 255})
	g.SDRFallbackBmp = bmp
	g.SoftwarePreviewSrc = src
	g.GainMap = &decoder.GainMapSpec{Image: src, Bitmap: bmp}
	rec := NewRecipe()
	rec.Exposure = 0.5
	if sw := g.ensureSoftwareGradedBitmap(rec, FullCrop(), 0); sw == nil {
		t.Fatal("expected non-nil software graded bitmap")
	}
	if g.swCacheSrc == nil || g.swCacheBmp == nil {
		t.Fatal("expected software preview cache populated")
	}

	g.ClearAssetRefs()
	if g.SDRFallbackBmp != nil || g.SoftwarePreviewSrc != nil || g.GainMap != nil || g.swCacheSrc != nil || g.swCacheBmp != nil {
		t.Fatal("ClearAssetRefs() did not nil all asset-owned references")
	}
}
