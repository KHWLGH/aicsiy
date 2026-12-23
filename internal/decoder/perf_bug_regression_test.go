package decoder

import (
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	"aicsiy/internal/radiance"
)

func TestMakePreviewNRGBA64AndRadianceInf(t *testing.T) {
	// 1. NRGBA64 mid-gray (~32768) must average to ~128, NOT saturate to 255.
	src64 := image.NewNRGBA64(image.Rect(0, 0, 512, 512))
	for y := 0; y < 512; y++ {
		for x := 0; x < 512; x++ {
			src64.SetNRGBA64(x, y, color.NRGBA64{R: 32768, G: 16384, B: 49152, A: 65535})
		}
	}
	p64 := MakePreview(src64, 128)
	c64 := p64.NRGBAAt(64, 64)
	if abs := func(a, b int) int {
		if a < b {
			return b - a
		}
		return a - b
	}; abs(int(c64.R), 128) > 2 || abs(int(c64.G), 64) > 2 || abs(int(c64.B), 192) > 2 || c64.A != 255 {
		t.Fatalf("MakePreview(NRGBA64) wrong values: got %+v, want ~(128,64,192,255)", c64)
	}

	// 2. +Inf pixels in radiance.Image must not become NaN/0 in MakePreview.
	rad := radiance.New(256, 256)
	rad.A = nil
	for i := range rad.R {
		rad.R[i] = float32(math.Inf(1))
		rad.G[i] = float32(math.Inf(1))
		rad.B[i] = 1.0
	}
	pr := MakePreview(rad, 64)
	cr := pr.NRGBAAt(32, 32)
	if cr.R < 240 || cr.G < 240 || cr.A != 255 {
		t.Fatalf("MakePreview(radiance +Inf) produced bad pixel: %+v", cr)
	}
}

func TestHalveLinearFloatPositiveEnvelope(t *testing.T) {
	// A bright semi-transparent pixel surrounded by fully transparent zeros must NOT
	// be clamped down toward 0 by a zero-initialized minSR/maxSR envelope.
	const w, h = 8, 8
	sr := make([]float32, w*h)
	sg := make([]float32, w*h)
	sb := make([]float32, w*h)
	sa := make([]float32, w*h)
	idx := 2*w + 2
	const alpha = float32(0.5)
	sr[idx] = 2.0 * alpha
	sg[idx] = 4.0 * alpha
	sb[idx] = 6.0 * alpha
	sa[idx] = alpha
	dr, dg, db, da, dw, _ := halveLinearFloat(sr, sg, sb, sa, w, h)
	di := 1*dw + 1
	if !(da[di] > 0.1) || !(dr[di] > 0.2) || !(dg[di] > 0.4) || !(db[di] > 0.6) {
		t.Fatalf("halveLinearFloat crushed positive semi-transparent pixel: r=%v g=%v b=%v a=%v", dr[di], dg[di], db[di], da[di])
	}
}

func TestStreamingWebPFrameImageAtDoesNotClobberOutRing(t *testing.T) {
	// Construct minimal valid 2x2 single-color WebP canvas frames directly through StreamingWebPDecoder.
	canvas := image.NewRGBA(image.Rect(0, 0, 2, 2))
	canvas.SetRGBA(0, 0, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	ring0 := image.NewRGBA(image.Rect(0, 0, 2, 2))
	ring1 := image.NewRGBA(image.Rect(0, 0, 2, 2))
	d := &StreamingWebPDecoder{
		w:          2,
		h:          2,
		meta:       []webpFrameMeta{{fw: 2, fh: 2}, {fw: 2, fh: 2}},
		starts:     []time.Duration{0, 1},
		canvas:     canvas,
		outRing:    [2]*image.RGBA{ring0, ring1},
		ringIdx:    [2]int{0, -1},
		ringSlot:   0,
		firstFrame: cloneRGBAImage(canvas),
		compIdx:    1,
	}
	copy(ring0.Pix, canvas.Pix)
	// Mutate canvas to simulate frame 1 being different from ring0 (frame 0).
	canvas.SetRGBA(0, 0, color.RGBA{R: 200, G: 100, B: 50, A: 255})

	snap := d.FrameImageAt(1).(*image.RGBA)
	if snap.RGBAAt(0, 0).R != 200 {
		t.Fatalf("FrameImageAt(1) did not return frame 1 color, got %+v", snap.RGBAAt(0, 0))
	}
	if ring0.RGBAAt(0, 0).R != 10 {
		t.Fatalf("FrameImageAt(1) clobbered outRing[0] in-flight buffer: got %+v", ring0.RGBAAt(0, 0))
	}
}
