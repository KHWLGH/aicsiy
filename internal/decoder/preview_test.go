package decoder

import (
	"image"
	"image/color"
	"testing"
)

func TestMakePreviewSizeAndAntialiasing(t *testing.T) {
	// 1px black/white checkerboard: point sampling aliases to pure black or white, while a proper
	// antialiased downscale averages it to mid-gray everywhere.
	const sw, sh = 2048, 1024
	src := image.NewNRGBA(image.Rect(0, 0, sw, sh))
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			v := uint8(0)
			if (x+y)%2 == 0 {
				v = 255
			}
			src.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}
	p := MakePreview(src, PreviewMaxSide)
	if p == nil || p.Bounds().Dx() != 512 || p.Bounds().Dy() != 256 {
		t.Fatalf("expected 512x256 preview, got %v", p.Bounds())
	}
	for _, pt := range [][2]int{{0, 0}, {100, 50}, {511, 255}, {256, 128}} {
		c := p.NRGBAAt(pt[0], pt[1])
		if c.R < 100 || c.R > 155 || c.A != 255 {
			t.Fatalf("expected antialiased mid-gray at %v, got %+v", pt, c)
		}
	}

	// Small images are kept at native size; portrait limits the height.
	if q := MakePreview(image.NewNRGBA(image.Rect(0, 0, 300, 200)), PreviewMaxSide); q.Bounds().Dx() != 300 || q.Bounds().Dy() != 200 {
		t.Fatalf("expected small image kept at 300x200, got %v", q.Bounds())
	}
	if q := MakePreview(image.NewNRGBA(image.Rect(0, 0, 1000, 4000)), PreviewMaxSide); q.Bounds().Dx() != 128 || q.Bounds().Dy() != 512 {
		t.Fatalf("expected portrait 128x512, got %v", q.Bounds())
	}

	// Transparent pixels never bleed black into opaque neighbors (premultiplied averaging).
	half := image.NewNRGBA(image.Rect(0, 0, 1024, 1024))
	for y := 0; y < 1024; y++ {
		for x := 0; x < 1024; x++ {
			if x%2 == 0 {
				half.SetNRGBA(x, y, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
			}
		}
	}
	c := MakePreview(half, PreviewMaxSide).NRGBAAt(10, 10)
	if c.R < 250 || c.A < 100 || c.A > 155 {
		t.Fatalf("expected pure red at ~50%% alpha, got %+v", c)
	}

	// YCbCr fast path (JPEG) yields the right color.
	ycc := image.NewYCbCr(image.Rect(0, 0, 1200, 800), image.YCbCrSubsampleRatio420)
	yy, cb, cr := color.RGBToYCbCr(30, 140, 220)
	for i := range ycc.Y {
		ycc.Y[i] = yy
	}
	for i := range ycc.Cb {
		ycc.Cb[i], ycc.Cr[i] = cb, cr
	}
	c = MakePreview(ycc, PreviewMaxSide).NRGBAAt(200, 100)
	if d := int(c.B) - 220; d > 3 || d < -3 || c.A != 255 {
		t.Fatalf("expected YCbCr preview ~(30,140,220), got %+v", c)
	}
}

func BenchmarkMakePreview24MP(b *testing.B) {
	src := image.NewYCbCr(image.Rect(0, 0, 6000, 4000), image.YCbCrSubsampleRatio420)
	for i := range src.Y {
		src.Y[i] = uint8(i)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		MakePreview(src, PreviewMaxSide)
	}
}
