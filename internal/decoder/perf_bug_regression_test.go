package decoder

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"math/rand"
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

func refHalveSharpRGBA(src *image.RGBA, opaque bool) *image.RGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := (w+1)/2, (h+1)/2
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	if w <= 0 || h <= 0 {
		return dst
	}
	load := func(row []byte, off int, ch int) int32 {
		if opaque {
			return int32(srgbToLin14[row[off+ch]])
		}
		a := row[off+3]
		if ch == 3 {
			return int32(a)
		}
		if a == 0 {
			return 0
		}
		if a == 255 {
			return int32(srgbToLin14[row[off+ch]])
		}
		ai := int32(a)
		sv := (int32(min(row[off+ch], a))*255 + ai/2) / ai
		if sv > 255 {
			sv = 255
		}
		return (int32(srgbToLin14[sv])*ai + 127) / 255
	}
	filt := func(sy int, x int, ch int) int32 {
		if sy < 0 {
			sy = 0
		} else if sy >= h {
			sy = h - 1
		}
		row := src.Pix[sy*src.Stride:]
		i0 := max(2*x-2, 0) * 4
		i1 := max(2*x-1, 0) * 4
		i2 := min(2*x, w-1) * 4
		i3 := min(2*x+1, w-1) * 4
		i4 := min(2*x+2, w-1) * 4
		i5 := min(2*x+3, w-1) * 4
		return 6*(load(row, i0, ch)+load(row, i5, ch)) -
			35*(load(row, i1, ch)+load(row, i4, ch)) +
			157*(load(row, i2, ch)+load(row, i3, ch))
	}
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			v := func(ch int) int32 {
				return (6*(filt(2*y-2, x, ch)+filt(2*y+3, x, ch)) -
					35*(filt(2*y-1, x, ch)+filt(2*y+2, x, ch)) +
					157*(filt(2*y, x, ch)+filt(2*y+1, x, ch)) + 32768) >> 16
			}
			d := y*dst.Stride + x*4
			if opaque {
				dst.Pix[d+0] = lin14ToSrgb[max(0, min(16383, int(v(0))))]
				dst.Pix[d+1] = lin14ToSrgb[max(0, min(16383, int(v(1))))]
				dst.Pix[d+2] = lin14ToSrgb[max(0, min(16383, int(v(2))))]
				dst.Pix[d+3] = 255
				continue
			}
			a := v(3)
			if a <= 0 {
				continue
			}
			if a > 255 {
				a = 255
			}
			for ch := range 3 {
				u := (v(ch)*255 + a/2) / a
				u = max(0, min(16383, u))
				dst.Pix[d+ch] = byte((int32(lin14ToSrgb[u])*a + 127) / 255)
			}
			dst.Pix[d+3] = byte(a)
		}
	}
	return dst
}

func TestHalveSharpRGBASlidingWindowBitExact(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	for _, sz := range [][2]int{{1, 1}, {2, 3}, {5, 7}, {6, 6}, {7, 8}, {15, 13}, {64, 33}, {129, 97}} {
		w, h := sz[0], sz[1]
		parent := image.NewRGBA(image.Rect(-2, -1, w+3, h+2))
		_, _ = rng.Read(parent.Pix)
		src := parent.SubImage(image.Rect(0, 0, w, h)).(*image.RGBA)
		for _, opaque := range []bool{true, false} {
			got := halveSharpRGBAWithMode(src, opaque)
			want := refHalveSharpRGBA(src, opaque)
			if !bytes.Equal(got.Pix, want.Pix) {
				t.Fatalf("halveSharpRGBAWithMode(%dx%d, opaque=%v) mismatch vs reference", w, h, opaque)
			}
		}
	}
}

func TestIsOpaque8BitAlphaSubimage(t *testing.T) {
	parent := image.NewNRGBA(image.Rect(-3, -2, 610, 520))
	for i := 3; i < len(parent.Pix); i += 4 {
		parent.Pix[i] = 255
	}
	sub := parent.SubImage(image.Rect(2, 3, 591, 513)).(*image.NRGBA)
	b := sub.Bounds()
	if !isOpaque8BitAlpha(sub.Pix[sub.PixOffset(b.Min.X, b.Min.Y):], sub.Stride, b.Dx(), b.Dy()) {
		t.Fatal("expected opaque subimage")
	}
	// Set a pixel outside subimage to transparent -> subimage must still be opaque.
	parent.SetNRGBA(0, 0, color.NRGBA{A: 100})
	if !isOpaque8BitAlpha(sub.Pix[sub.PixOffset(b.Min.X, b.Min.Y):], sub.Stride, b.Dx(), b.Dy()) {
		t.Fatal("pixel outside subimage affected opacity check")
	}
	// Set the odd trailing bottom-right pixel inside subimage to 254 -> must return false.
	sub.SetNRGBA(b.Max.X-1, b.Max.Y-1, color.NRGBA{R: 10, G: 20, B: 30, A: 254})
	if isOpaque8BitAlpha(sub.Pix[sub.PixOffset(b.Min.X, b.Min.Y):], sub.Stride, b.Dx(), b.Dy()) {
		t.Fatal("expected non-opaque when trailing pixel alpha=254")
	}
}
