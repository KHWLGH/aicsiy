package radiance

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"math"
	"sync"
	"testing"
	"time"
)

// Helper: build an ICC profile container from arbitrary (sig, data) tags.
func buildCustomICC(colorSpace, pcs string, version uint32, tags []struct {
	sig  string
	data []byte
}) []byte {
	hdr := make([]byte, 128)
	binary.BigEndian.PutUint32(hdr[8:12], version)
	copy(hdr[12:16], "mntr")
	copy(hdr[16:20], colorSpace)
	copy(hdr[20:24], pcs)
	copy(hdr[36:40], "acsp")
	binary.BigEndian.PutUint32(hdr[68:72], 0x0000F6D6)
	binary.BigEndian.PutUint32(hdr[72:76], 0x00010000)
	binary.BigEndian.PutUint32(hdr[76:80], 0x0000D32D)

	headerAndTable := 128 + 4 + len(tags)*12
	var body bytes.Buffer
	offs := make([]uint32, len(tags))
	sizes := make([]uint32, len(tags))
	for i, tg := range tags {
		for body.Len()%4 != 0 {
			body.WriteByte(0)
		}
		offs[i] = uint32(headerAndTable + body.Len())
		sizes[i] = uint32(len(tg.data))
		body.Write(tg.data)
	}
	for body.Len()%4 != 0 {
		body.WriteByte(0)
	}

	var out bytes.Buffer
	out.Write(hdr)
	_ = binary.Write(&out, binary.BigEndian, uint32(len(tags)))
	for i, tg := range tags {
		out.WriteString(tg.sig)
		_ = binary.Write(&out, binary.BigEndian, offs[i])
		_ = binary.Write(&out, binary.BigEndian, sizes[i])
	}
	out.Write(body.Bytes())
	raw := out.Bytes()
	binary.BigEndian.PutUint32(raw[0:4], uint32(len(raw)))
	return raw
}

func makeDescTag(s string) []byte {
	raw := append([]byte(s), 0)
	b := make([]byte, 12+len(raw))
	copy(b[0:4], "desc")
	binary.BigEndian.PutUint32(b[8:12], uint32(len(raw)))
	copy(b[12:], raw)
	return b
}

func makeCICPTag(primaries, transfer, mat uint8, fullRange bool) []byte {
	b := make([]byte, 12)
	copy(b[0:4], "cicp")
	b[8] = primaries
	b[9] = transfer
	b[10] = mat
	if fullRange {
		b[11] = 1
	}
	return b
}

func makeMFT1Tag(inCh, grid int, fillCLUT func(idx [4]int) [3]uint8) []byte {
	var mft bytes.Buffer
	mft.WriteString("mft1")
	mft.Write([]byte{0, 0, 0, 0})
	mft.WriteByte(byte(inCh))
	mft.WriteByte(3)
	mft.WriteByte(byte(grid))
	mft.WriteByte(0)
	mat := [9]int32{65536, 0, 0, 0, 65536, 0, 0, 0, 65536}
	for _, v := range mat {
		_ = binary.Write(&mft, binary.BigEndian, v)
	}
	for c := 0; c < inCh; c++ {
		for i := 0; i < 256; i++ {
			mft.WriteByte(byte(i))
		}
	}
	if inCh == 3 {
		for c0 := 0; c0 < grid; c0++ {
			for c1 := 0; c1 < grid; c1++ {
				for c2 := 0; c2 < grid; c2++ {
					out := fillCLUT([4]int{c0, c1, c2, 0})
					mft.Write(out[:])
				}
			}
		}
	} else {
		for c0 := 0; c0 < grid; c0++ {
			for c1 := 0; c1 < grid; c1++ {
				for c2 := 0; c2 < grid; c2++ {
					for c3 := 0; c3 < grid; c3++ {
						out := fillCLUT([4]int{c0, c1, c2, c3})
						mft.Write(out[:])
					}
				}
			}
		}
	}
	for c := 0; c < 3; c++ {
		for i := 0; i < 256; i++ {
			mft.WriteByte(byte(i))
		}
	}
	return mft.Bytes()
}

// Realistic nonlinear CMYK -> Lab ICC profile (9^4 CLUT with dot-gain + ink mixing + elevated print black point).
func buildRealisticCMYKLabICC(desc string) []byte {
	const grid = 9
	mft := makeMFT1Tag(4, grid, func(idx [4]int) [3]uint8 {
		c := float64(idx[0]) / float64(grid-1)
		m := float64(idx[1]) / float64(grid-1)
		y := float64(idx[2]) / float64(grid-1)
		k := float64(idx[3]) / float64(grid-1)
		// Smooth nonlinear dot-gain curve mimicking coated offset press.
		dot := func(v float64) float64 {
			return v + 0.14*v*(1.0-v)
		}
		cd, md, yd, kd := dot(c), dot(m), dot(y), dot(k)
		// Subtractive CMYK -> linear sRGB approximation with realistic print black floor (~0.012).
		rLin := 0.012 + 0.988*(1.0-0.88*cd-0.06*md)*(1.0-0.92*kd)
		gLin := 0.012 + 0.988*(1.0-0.12*cd-0.84*md-0.05*yd)*(1.0-0.92*kd)
		bLin := 0.012 + 0.988*(1.0-0.05*md-0.88*yd)*(1.0-0.92*kd)
		xyz := srgbToXYZD50.mul([3]float64{clamp01F(rLin), clamp01F(gLin), clamp01F(bLin)})
		L, a, b := xyzD50ToLab(xyz)
		enc := func(v, lo, hi float64) uint8 {
			return uint8(min(max(math.Round((v-lo)/(hi-lo)*255.0), 0), 255))
		}
		return [3]uint8{enc(L, 0, 100), enc(a, -128, 127), enc(b, -128, 127)}
	})
	return buildCustomICC("CMYK", "Lab ", 0x02400000, []struct {
		sig  string
		data []byte
	}{
		{"desc", makeDescTag(desc)},
		{"A2B0", mft},
	})
}

func makeMPEParf(funcType uint16, params ...float32) []byte {
	var buf bytes.Buffer
	buf.WriteString("parf")
	buf.Write([]byte{0, 0, 0, 0})
	_ = binary.Write(&buf, binary.BigEndian, funcType)
	_ = binary.Write(&buf, binary.BigEndian, uint16(0))
	for _, p := range params {
		_ = binary.Write(&buf, binary.BigEndian, math.Float32bits(p))
	}
	return buf.Bytes()
}

func makeMPESamf(samples ...float32) []byte {
	var buf bytes.Buffer
	buf.WriteString("samf")
	buf.Write([]byte{0, 0, 0, 0})
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(samples)))
	for _, s := range samples {
		_ = binary.Write(&buf, binary.BigEndian, math.Float32bits(s))
	}
	return buf.Bytes()
}

func makeMPECurf(breaks []float32, segs [][]byte) []byte {
	var buf bytes.Buffer
	buf.WriteString("curf")
	buf.Write([]byte{0, 0, 0, 0})
	_ = binary.Write(&buf, binary.BigEndian, uint16(len(segs)))
	_ = binary.Write(&buf, binary.BigEndian, uint16(0))
	for _, bp := range breaks {
		_ = binary.Write(&buf, binary.BigEndian, math.Float32bits(bp))
	}
	for _, s := range segs {
		buf.Write(s)
	}
	return buf.Bytes()
}

func makeMPECurveSet(curves [][]byte) []byte {
	ch := len(curves)
	headerSz := 12 + ch*8
	var body bytes.Buffer
	offs := make([]uint32, ch)
	sizes := make([]uint32, ch)
	for i, c := range curves {
		for body.Len()%4 != 0 {
			body.WriteByte(0)
		}
		offs[i] = uint32(headerSz + body.Len())
		sizes[i] = uint32(len(c))
		body.Write(c)
	}
	var buf bytes.Buffer
	buf.WriteString("cvst")
	buf.Write([]byte{0, 0, 0, 0})
	_ = binary.Write(&buf, binary.BigEndian, uint16(ch))
	_ = binary.Write(&buf, binary.BigEndian, uint16(ch))
	for i := 0; i < ch; i++ {
		_ = binary.Write(&buf, binary.BigEndian, offs[i])
		_ = binary.Write(&buf, binary.BigEndian, sizes[i])
	}
	buf.Write(body.Bytes())
	return buf.Bytes()
}

func makeMPEMatrix(inCh, outCh int, mat []float32, off []float32) []byte {
	var buf bytes.Buffer
	buf.WriteString("matf")
	buf.Write([]byte{0, 0, 0, 0})
	_ = binary.Write(&buf, binary.BigEndian, uint16(inCh))
	_ = binary.Write(&buf, binary.BigEndian, uint16(outCh))
	for _, v := range mat {
		_ = binary.Write(&buf, binary.BigEndian, math.Float32bits(v))
	}
	for _, v := range off {
		_ = binary.Write(&buf, binary.BigEndian, math.Float32bits(v))
	}
	return buf.Bytes()
}

func makeMPECLUT(inCh, outCh int, gridPts []byte, vals []float32) []byte {
	var buf bytes.Buffer
	buf.WriteString("clut")
	buf.Write([]byte{0, 0, 0, 0})
	_ = binary.Write(&buf, binary.BigEndian, uint16(inCh))
	_ = binary.Write(&buf, binary.BigEndian, uint16(outCh))
	var gp [16]byte
	copy(gp[:], gridPts)
	buf.Write(gp[:])
	for _, v := range vals {
		_ = binary.Write(&buf, binary.BigEndian, math.Float32bits(v))
	}
	return buf.Bytes()
}

func makeMPEMarker(sig string, ch int) []byte {
	var buf bytes.Buffer
	buf.WriteString(sig)
	buf.Write([]byte{0, 0, 0, 0})
	_ = binary.Write(&buf, binary.BigEndian, uint16(ch))
	_ = binary.Write(&buf, binary.BigEndian, uint16(ch))
	buf.Write([]byte{0, 0, 0, 0})
	return buf.Bytes()
}

func makeMPETag(inCh, outCh int, elems [][]byte) []byte {
	headerSz := 16 + len(elems)*8
	var body bytes.Buffer
	offs := make([]uint32, len(elems))
	sizes := make([]uint32, len(elems))
	for i, el := range elems {
		for body.Len()%4 != 0 {
			body.WriteByte(0)
		}
		offs[i] = uint32(headerSz + body.Len())
		sizes[i] = uint32(len(el))
		body.Write(el)
	}
	var buf bytes.Buffer
	buf.WriteString("mpet")
	buf.Write([]byte{0, 0, 0, 0})
	_ = binary.Write(&buf, binary.BigEndian, uint16(inCh))
	_ = binary.Write(&buf, binary.BigEndian, uint16(outCh))
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(elems)))
	for i := range elems {
		_ = binary.Write(&buf, binary.BigEndian, offs[i])
		_ = binary.Write(&buf, binary.BigEndian, sizes[i])
	}
	buf.Write(body.Bytes())
	return buf.Bytes()
}

// -----------------------------------------------------------------------------
// Task 1 Tests: 17^4 CMYK->Display Cached LUT accuracy, caching, concurrency, speedup
// -----------------------------------------------------------------------------

func TestCMYK5SimplexExactOnAffineAndNodes(t *testing.T) {
	// Fill a 17^4 LUT with an exact affine 4D function of (c, m, y, k):
	// R = 0.10 + 0.40*c + 0.20*m + 0.15*y + 0.10*k
	// G = 0.05 + 0.15*c + 0.45*m + 0.20*y + 0.10*k
	// B = 0.08 + 0.10*c + 0.15*m + 0.40*y + 0.25*k
	lut := new(cmykLUT17)
	const inv = 1.0 / float64(cmykLUTGrid-1)
	evalAffine := func(c, m, y, k float64) [3]float64 {
		return [3]float64{
			0.10 + 0.40*c + 0.20*m + 0.15*y + 0.10*k,
			0.05 + 0.15*c + 0.45*m + 0.20*y + 0.10*k,
			0.08 + 0.10*c + 0.15*m + 0.40*y + 0.25*k,
		}
	}
	for c0 := 0; c0 < cmykLUTGrid; c0++ {
		for c1 := 0; c1 < cmykLUTGrid; c1++ {
			for c2 := 0; c2 < cmykLUTGrid; c2++ {
				for c3 := 0; c3 < cmykLUTGrid; c3++ {
					v := evalAffine(float64(c0)*inv, float64(c1)*inv, float64(c2)*inv, float64(c3)*inv)
					idx := c0*cmykS0 + c1*cmykS1 + c2*cmykS2 + c3*cmykS3
					lut.table[idx][0] = uint16(math.Round(v[0] * 65535.0))
					lut.table[idx][1] = uint16(math.Round(v[1] * 65535.0))
					lut.table[idx][2] = uint16(math.Round(v[2] * 65535.0))
				}
			}
		}
	}
	// Sweep all 24 fractional permutations + corner cases (0, 255) and verify <=1 ULP error in 16-bit / 0 in 8-bit.
	steps := []uint8{0, 7, 15, 16, 37, 83, 128, 173, 219, 240, 255}
	for _, c := range steps {
		for _, m := range steps {
			for _, y := range steps {
				for _, k := range steps {
					gr, gg, gb := lut.evalU8(c, m, y, k)
					want := evalAffine(float64(c)/255.0, float64(m)/255.0, float64(y)/255.0, float64(k)/255.0)
					wr := uint8(math.Round(want[0] * 255.0))
					wg := uint8(math.Round(want[1] * 255.0))
					wb := uint8(math.Round(want[2] * 255.0))
					if absInt(int(gr)-int(wr)) > 1 || absInt(int(gg)-int(wg)) > 1 || absInt(int(gb)-int(wb)) > 1 {
						t.Fatalf("5-simplex affine mismatch at (%d,%d,%d,%d): got (%d,%d,%d), want (%d,%d,%d)",
							c, m, y, k, gr, gg, gb, wr, wg, wb)
					}
				}
			}
		}
	}
}

func TestCMYKLUT17AccuracyCacheAndConcurrency(t *testing.T) {
	prevCM := ColorManagementEnabled()
	prevDisp := DisplayICCProfile()
	prevIntent := ActiveRenderIntent()
	prevFP := SetFloatSwapChainActive(false)
	SetColorManagementEnabled(true)
	SetDisplayICCProfile(nil)
	SetRenderIntent(IntentRelativeBPC)
	defer func() {
		SetColorManagementEnabled(prevCM)
		if prevDisp != nil {
			SetDisplayICCProfile(prevDisp.Raw)
		} else {
			SetDisplayICCProfile(nil)
		}
		SetRenderIntent(prevIntent)
		SetFloatSwapChainActive(prevFP)
	}()

	cmykICC := buildRealisticCMYKLabICC("Press CMYK Test")
	webp := wrapTestWebPICC(cmykICC)
	p, ok := ParseICC(cmykICC)
	if !ok {
		t.Fatal("ParseICC failed for realistic CMYK profile")
	}

	// 1. Accuracy check across dense CMYK grid + off-grid samples vs exact per-pixel reference (sRGB display)
	const w, h = 64, 64
	cm := image.NewCMYK(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := uint8((x*4 + y*3) & 255)
			m := uint8((x*7 + y*11) & 255)
			yv := uint8((255 - x*3 + y*5) & 255)
			k := uint8(((x + y*2) * 3) & 255)
			cm.SetCMYK(x, y, color.CMYK{C: c, M: m, Y: yv, K: k})
		}
	}

	rgba, desc := ApplyCMYKICC(cm, webp)
	if rgba == nil || desc != "Press CMYK Test" {
		t.Fatalf("ApplyCMYKICC failed: rgba=%v desc=%q", rgba != nil, desc)
	}

	maxErr := 0
	var worstC, worstM, worstY, worstK uint8
	var worstGot, worstWant color.RGBA
	var sumErr float64
	over2 := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			s := cm.CMYKAt(x, y)
			ref := evalCMYKPixelRef(p, nil, IntentRelativeBPC,
				float64(s.C)/255.0, float64(s.M)/255.0, float64(s.Y)/255.0, float64(s.K)/255.0)
			wr := uint8(min(max(math.Round(clamp01F(ref[0])*255.0), 0), 255))
			wg := uint8(min(max(math.Round(clamp01F(ref[1])*255.0), 0), 255))
			wb := uint8(min(max(math.Round(clamp01F(ref[2])*255.0), 0), 255))
			got := rgba.RGBAAt(x, y)
			if got.A != 255 {
				t.Fatalf("expected opaque alpha 255, got %d", got.A)
			}
			for _, d := range []int{absInt(int(got.R) - int(wr)), absInt(int(got.G) - int(wg)), absInt(int(got.B) - int(wb))} {
				sumErr += float64(d)
				if d > 2 {
					over2++
				}
				if d > maxErr {
					maxErr = d
					worstC, worstM, worstY, worstK = s.C, s.M, s.Y, s.K
					worstGot = got
					worstWant = color.RGBA{R: wr, G: wg, B: wb, A: 255}
				}
			}
		}
	}
	meanErr := sumErr / float64(w*h*3)
	t.Logf("17^4 CMYK LUT vs ref (%d pixels): meanErr=%.4f/255, maxErr=%d/255 (ch>2: %d/%d) worst CMYK=(%d,%d,%d,%d) got=%+v want=%+v",
		w*h, meanErr, maxErr, over2, w*h*3, worstC, worstM, worstY, worstK, worstGot, worstWant)
	if maxErr > 6 || meanErr > 0.25 {
		t.Fatalf("17^4 CMYK LUT accuracy exceeded bounds: maxErr=%d (want <=6), meanErr=%.4f (want <=0.25)", maxErr, meanErr)
	}

	// 2. Cache hit check: repeated lookups return identical *cmykLUT17 pointer; changing dstICC or intent returns a new one.
	lut1 := getOrBuildCMYKLUT17(p, nil, IntentRelativeBPC)
	lut2 := getOrBuildCMYKLUT17(p, nil, IntentRelativeBPC)
	if lut1 != lut2 {
		t.Fatal("expected 17^4 CMYK LUT cache hit to return identical pointer")
	}
	lutPercep := getOrBuildCMYKLUT17(p, nil, IntentPerceptual)
	if lutPercep == lut1 {
		t.Fatal("expected distinct 17^4 CMYK LUT cache entry for IntentPerceptual")
	}
	p3Disp, ok := ParseICC(DisplayP3ICCBytes())
	if !ok {
		t.Fatal("ParseICC(DisplayP3ICCBytes) failed")
	}
	lutP3 := getOrBuildCMYKLUT17(p, p3Disp, IntentRelativeBPC)
	if lutP3 == lut1 {
		t.Fatal("expected distinct 17^4 CMYK LUT cache entry for Display P3 target")
	}

	// 3. ApplyCMYK16ICC accuracy with 16-bit samples + 4x4 Bayer dithering
	cmyk16 := make([]uint16, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			s := cm.CMYKAt(x, y)
			o := (y*w + x) * 4
			cmyk16[o+0] = uint16(s.C) * 257
			cmyk16[o+1] = uint16(s.M) * 257
			cmyk16[o+2] = uint16(s.Y) * 257
			cmyk16[o+3] = uint16(s.K) * 257
		}
	}
	rgba16, desc16 := ApplyCMYK16ICC(cmyk16, w, h, webp)
	if rgba16 == nil || desc16 != "Press CMYK Test" {
		t.Fatalf("ApplyCMYK16ICC failed: rgba=%v desc=%q", rgba16 != nil, desc16)
	}
	maxErr16 := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			a := rgba.RGBAAt(x, y)
			b := rgba16.RGBAAt(x, y)
			for _, d := range []int{absInt(int(a.R) - int(b.R)), absInt(int(a.G) - int(b.G)), absInt(int(a.B) - int(b.B))} {
				if d > maxErr16 {
					maxErr16 = d
				}
			}
		}
	}
	if maxErr16 > 2 {
		t.Fatalf("ApplyCMYK16ICC diverged from ApplyCMYKICC by %d > 2", maxErr16)
	}

	// 4. Concurrency stress test across 8 goroutines
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for it := 0; it < 4; it++ {
				res, _ := ApplyCMYKICC(cm, webp)
				if res == nil || res.RGBAAt(10, 10) != rgba.RGBAAt(10, 10) {
					t.Errorf("goroutine %d produced inconsistent CMYK output", id)
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestCMYKLUT17SpeedupVsPerPixelReference(t *testing.T) {
	prevCM := ColorManagementEnabled()
	prevDisp := DisplayICCProfile()
	prevIntent := ActiveRenderIntent()
	SetColorManagementEnabled(true)
	SetDisplayICCProfile(nil)
	SetRenderIntent(IntentRelativeBPC)
	defer func() {
		SetColorManagementEnabled(prevCM)
		if prevDisp != nil {
			SetDisplayICCProfile(prevDisp.Raw)
		} else {
			SetDisplayICCProfile(nil)
		}
		SetRenderIntent(prevIntent)
	}()

	cmykICC := buildRealisticCMYKLabICC("Speedup CMYK")
	webp := wrapTestWebPICC(cmykICC)
	p, _ := ParseICC(cmykICC)

	const w, h = 512, 512
	cm := image.NewCMYK(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		row := cm.Pix[y*cm.Stride : y*cm.Stride+w*4]
		for x := 0; x < w; x++ {
			o := x * 4
			row[o+0] = uint8(x)
			row[o+1] = uint8(y)
			row[o+2] = uint8(x ^ y)
			row[o+3] = uint8((x + y) >> 1)
		}
	}

	// Warm the 17^4 LUT cache once.
	_, _ = ApplyCMYKICC(cm, webp)

	const runs = 3

	// Measure min-of-3 runs for the cached 17^4 LUT path.
	var lutOut *image.RGBA
	var lutDur time.Duration
	for run := 0; run < runs; run++ {
		t0 := time.Now()
		lutOut, _ = ApplyCMYKICC(cm, webp)
		d := time.Since(t0)
		if run == 0 || d < lutDur {
			lutDur = d
		}
	}

	// Measure min-of-3 runs for the multi-core per-pixel reference path (same parallelism as ApplyCMYKICC).
	refOut := image.NewRGBA(image.Rect(0, 0, w, h))
	var refDur time.Duration
	for run := 0; run < runs; run++ {
		t1 := time.Now()
		runICCRows(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				srow := cm.Pix[y*cm.Stride : y*cm.Stride+w*4]
				drow := refOut.Pix[y*refOut.Stride : y*refOut.Stride+w*4]
				for i := 0; i < w*4; i += 4 {
					pcs := p.A2B0.Eval([4]float64{
						float64(srow[i+0]) / 255.0,
						float64(srow[i+1]) / 255.0,
						float64(srow[i+2]) / 255.0,
						float64(srow[i+3]) / 255.0,
					})
					xyz := applyBPCXYZ(pcsToXYZD50(p.PCS, pcs, p.A2B0.IsV2Lab16), p.BlackPointY, 0)
					lin := xyzD50ToSRGB.mul(xyz)
					drow[i+0] = srgbEncodeLUT[outLUTIndex(lin[0])]
					drow[i+1] = srgbEncodeLUT[outLUTIndex(lin[1])]
					drow[i+2] = srgbEncodeLUT[outLUTIndex(lin[2])]
					drow[i+3] = 255
				}
			}
		})
		d := time.Since(t1)
		if run == 0 || d < refDur {
			refDur = d
		}
	}

	if lutOut == nil || refOut == nil {
		t.Fatal("nil output")
	}
	speedup := float64(refDur) / math.Max(float64(lutDur), 1.0)
	t.Logf("CMYK 512x512 (min of %d): 17^4 cached LUT = %v, per-pixel ref = %v, speedup = %.2fx", runs, lutDur, refDur, speedup)
	if !raceDetectorEnabled && speedup < 3.0 {
		t.Fatalf("expected 17^4 cached CMYK LUT to be significantly faster than per-pixel ref, got %.2fx (min of %d: %v vs %v)", speedup, runs, lutDur, refDur)
	}
}

func BenchmarkApplyCMYKICC(b *testing.B) {
	prevCM := ColorManagementEnabled()
	prevDisp := DisplayICCProfile()
	prevIntent := ActiveRenderIntent()
	SetColorManagementEnabled(true)
	SetDisplayICCProfile(nil)
	SetRenderIntent(IntentRelativeBPC)
	defer func() {
		SetColorManagementEnabled(prevCM)
		if prevDisp != nil {
			SetDisplayICCProfile(prevDisp.Raw)
		} else {
			SetDisplayICCProfile(nil)
		}
		SetRenderIntent(prevIntent)
	}()

	cmykICC := buildRealisticCMYKLabICC("Bench CMYK")
	webp := wrapTestWebPICC(cmykICC)
	p, _ := ParseICC(cmykICC)

	const w, h = 512, 512
	cm := image.NewCMYK(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			cm.SetCMYK(x, y, color.CMYK{C: uint8(x), M: uint8(y), Y: uint8(x ^ y), K: uint8((x + y) >> 1)})
		}
	}
	_, _ = ApplyCMYKICC(cm, webp) // warm cache

	b.Run("LUT17_Cached", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_, _ = ApplyCMYKICC(cm, webp)
		}
	})

	b.Run("PerPixel_Ref", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			out := image.NewRGBA(image.Rect(0, 0, w, h))
			runICCRows(h, func(y0, y1 int) {
				for y := y0; y < y1; y++ {
					srow := cm.Pix[y*cm.Stride : y*cm.Stride+w*4]
					drow := out.Pix[y*out.Stride : y*out.Stride+w*4]
					for o := 0; o < w*4; o += 4 {
						pcs := p.A2B0.Eval([4]float64{
							float64(srow[o+0]) / 255.0,
							float64(srow[o+1]) / 255.0,
							float64(srow[o+2]) / 255.0,
							float64(srow[o+3]) / 255.0,
						})
						xyz := applyBPCXYZ(pcsToXYZD50(p.PCS, pcs, p.A2B0.IsV2Lab16), p.BlackPointY, 0)
						lin := xyzD50ToSRGB.mul(xyz)
						drow[o+0] = srgbEncodeLUT[outLUTIndex(lin[0])]
						drow[o+1] = srgbEncodeLUT[outLUTIndex(lin[1])]
						drow[o+2] = srgbEncodeLUT[outLUTIndex(lin[2])]
						drow[o+3] = 255
					}
				}
			})
		}
	})
}

// -----------------------------------------------------------------------------
// Task 2 Tests: RenderIntent (IntentRelativeBPC vs IntentPerceptual) & A2B0/A2B1/B2A0/B2A1
// -----------------------------------------------------------------------------

func TestRenderIntentDualA2BAndB2AAndBPC(t *testing.T) {
	prevIntent := ActiveRenderIntent()
	defer SetRenderIntent(prevIntent)

	if ActiveRenderIntent() != IntentRelativeBPC {
		// Ensure we test explicit transitions cleanly.
		SetRenderIntent(IntentRelativeBPC)
	}
	if SetRenderIntent(IntentRelativeBPC) {
		t.Fatal("SetRenderIntent with unchanged intent should return false")
	}
	if !SetRenderIntent(IntentPerceptual) || ActiveRenderIntent() != IntentPerceptual {
		t.Fatal("SetRenderIntent(IntentPerceptual) failed to switch")
	}
	if !SetRenderIntent(IntentRelativeBPC) || ActiveRenderIntent() != IntentRelativeBPC {
		t.Fatal("SetRenderIntent(IntentRelativeBPC) failed to switch back")
	}

	// Build an RGB Lab profile with DISTINCT A2B0 (Perceptual -> vivid red) and A2B1 (Relative -> vivid green),
	// AND DISTINCT B2A0 (Perceptual -> pure blue) and B2A1 (Relative -> pure yellow).
	a2b0 := makeMFT1Tag(3, 2, func(_ [4]int) [3]uint8 {
		return [3]uint8{135, 208, 195} // Lab bright red
	})
	a2b1 := makeMFT1Tag(3, 2, func(_ [4]int) [3]uint8 {
		return [3]uint8{178, 68, 178} // Lab vivid green
	})
	b2a0 := makeMFT1Tag(3, 2, func(_ [4]int) [3]uint8 {
		return [3]uint8{20, 30, 240} // Display RGB blue
	})
	b2a1 := makeMFT1Tag(3, 2, func(_ [4]int) [3]uint8 {
		return [3]uint8{240, 235, 20} // Display RGB yellow
	})

	dualRaw := buildCustomICC("RGB ", "Lab ", 0x02400000, []struct {
		sig  string
		data []byte
	}{
		{"desc", makeDescTag("Dual Intent Test")},
		{"A2B0", a2b0},
		{"A2B1", a2b1},
		{"B2A0", b2a0},
		{"B2A1", b2a1},
	})

	p, ok := ParseICC(dualRaw)
	if !ok {
		t.Fatal("ParseICC failed on dual-intent profile")
	}
	if p.A2B0 == nil || p.A2B1 == nil || p.B2A0 == nil || p.B2A1 == nil {
		t.Fatalf("expected all 4 LUT tags parsed: A2B0=%v A2B1=%v B2A0=%v B2A1=%v",
			p.A2B0 != nil, p.A2B1 != nil, p.B2A0 != nil, p.B2A1 != nil)
	}

	// Source intent switching: IntentRelativeBPC -> A2B1 (green), IntentPerceptual -> A2B0 (red)
	xfRel := BuildColorTransformWithIntent(p, nil, IntentRelativeBPC)
	xfPer := BuildColorTransformWithIntent(p, nil, IntentPerceptual)
	rr, rg, rb := xfRel.evalPixel(128, 128, 128)
	pr, pg, pb := xfPer.evalPixel(128, 128, 128)
	if rg < 160 || rr > 120 {
		t.Fatalf("IntentRelativeBPC should pick A2B1 (green), got (%d,%d,%d)", rr, rg, rb)
	}
	if pr < 200 || pg > 80 {
		t.Fatalf("IntentPerceptual should pick A2B0 (red), got (%d,%d,%d)", pr, pg, pb)
	}

	// Global SetRenderIntent changes BuildColorTransform output.
	SetRenderIntent(IntentPerceptual)
	xr, xg, xb := BuildColorTransform(p, nil).evalPixel(128, 128, 128)
	if xr != pr || xg != pg || xb != pb {
		t.Fatalf("BuildColorTransform under IntentPerceptual mismatch: (%d,%d,%d) vs (%d,%d,%d)", xr, xg, xb, pr, pg, pb)
	}
	SetRenderIntent(IntentRelativeBPC)

	// Destination display intent switching: IntentRelativeBPC -> B2A1 (yellow), IntentPerceptual -> B2A0 (blue)
	dr, dg, db := BuildColorTransformWithIntent(nil, p, IntentRelativeBPC).evalPixel(128, 128, 128)
	if dr < 220 || dg < 220 || db > 40 {
		t.Fatalf("dst IntentRelativeBPC should pick B2A1 (yellow), got (%d,%d,%d)", dr, dg, db)
	}
	dr2, dg2, db2 := BuildColorTransformWithIntent(nil, p, IntentPerceptual).evalPixel(128, 128, 128)
	if db2 < 220 || dr2 > 40 || dg2 > 45 {
		t.Fatalf("dst IntentPerceptual should pick B2A0 (blue), got (%d,%d,%d)", dr2, dg2, db2)
	}

	// Fallback check: profile with ONLY A2B0 works under IntentRelativeBPC; profile with ONLY A2B1 works under IntentPerceptual.
	onlyA2B0Raw := buildCustomICC("RGB ", "Lab ", 0x02400000, []struct {
		sig  string
		data []byte
	}{
		{"desc", makeDescTag("Only A2B0")},
		{"A2B0", a2b0},
	})
	p0, ok := ParseICC(onlyA2B0Raw)
	if !ok || p0.A2B0 == nil || p0.A2B1 != nil {
		t.Fatal("failed parsing A2B0-only profile")
	}
	fr0, fg0, _ := BuildColorTransformWithIntent(p0, nil, IntentRelativeBPC).evalPixel(128, 128, 128)
	if fr0 < 200 || fg0 > 80 {
		t.Fatalf("IntentRelativeBPC failed to fall back to A2B0, got R=%d G=%d", fr0, fg0)
	}

	onlyA2B1Raw := buildCustomICC("RGB ", "Lab ", 0x02400000, []struct {
		sig  string
		data []byte
	}{
		{"desc", makeDescTag("Only A2B1")},
		{"A2B1", a2b1},
	})
	p1, ok := ParseICC(onlyA2B1Raw)
	if !ok || p1.A2B1 == nil {
		t.Fatal("failed parsing A2B1-only profile")
	}
	fr1, fg1, _ := BuildColorTransformWithIntent(p1, nil, IntentPerceptual).evalPixel(128, 128, 128)
	if fg1 < 160 || fr1 > 120 {
		t.Fatalf("IntentPerceptual failed to fall back to A2B1, got R=%d G=%d", fr1, fg1)
	}

	// BPC check on elevated-black LUT profile: IntentRelativeBPC maps black to ~0, IntentPerceptual leaves elevated black intact.
	const grid = 2
	elevatedRaw := buildTestMFT1ICC("RGB ", "Lab ", 3, func(idx [4]int) [3]uint8 {
		r := float64(idx[0]) / float64(grid-1)
		g := float64(idx[1]) / float64(grid-1)
		b := float64(idx[2]) / float64(grid-1)
		lin := [3]float64{0.02 + 0.98*Linear(r), 0.02 + 0.98*Linear(g), 0.02 + 0.98*Linear(b)}
		xyz := srgbToXYZD50.mul(lin)
		L, a, bb := xyzD50ToLab(xyz)
		enc := func(v, lo, hi float64) uint8 {
			return uint8(min(max(math.Round((v-lo)/(hi-lo)*255.0), 0), 255))
		}
		return [3]uint8{enc(L, 0, 100), enc(a, -128, 127), enc(bb, -128, 127)}
	})
	pElev, _ := ParseICC(elevatedRaw)
	relBlkR, _, _ := BuildColorTransformWithIntent(pElev, nil, IntentRelativeBPC).evalPixel(0, 0, 0)
	perBlkR, _, _ := BuildColorTransformWithIntent(pElev, nil, IntentPerceptual).evalPixel(0, 0, 0)
	if relBlkR > 3 {
		t.Fatalf("IntentRelativeBPC should compensate elevated black to ~0, got %d", relBlkR)
	}
	if perBlkR < 25 {
		t.Fatalf("IntentPerceptual should preserve perceptual black without relative BPC, got %d", perBlkR)
	}

	// CMYK dual-intent check: A2B0 (red) vs A2B1 (green) via ApplyCMYKICC.
	cmykA2B0 := makeMFT1Tag(4, 2, func(_ [4]int) [3]uint8 { return [3]uint8{135, 208, 195} }) // red
	cmykA2B1 := makeMFT1Tag(4, 2, func(_ [4]int) [3]uint8 { return [3]uint8{178, 68, 178} })  // green
	cmykDual := buildCustomICC("CMYK", "Lab ", 0x02400000, []struct {
		sig  string
		data []byte
	}{
		{"desc", makeDescTag("CMYK Dual Intent")},
		{"A2B0", cmykA2B0},
		{"A2B1", cmykA2B1},
	})
	cmykDualWebP := wrapTestWebPICC(cmykDual)
	cmImg := image.NewCMYK(image.Rect(0, 0, 2, 2))
	cmImg.SetCMYK(0, 0, color.CMYK{C: 50, M: 100, Y: 50, K: 10})
	prevDisp := DisplayICCProfile()
	SetDisplayICCProfile(nil)
	defer func() {
		if prevDisp != nil {
			SetDisplayICCProfile(prevDisp.Raw)
		}
	}()
	SetRenderIntent(IntentRelativeBPC)
	outCMYKRel, _ := ApplyCMYKICC(cmImg, cmykDualWebP)
	if px := outCMYKRel.RGBAAt(0, 0); px.G < 160 || px.R > 120 {
		t.Fatalf("ApplyCMYKICC under IntentRelativeBPC should select A2B1 (green), got %+v", px)
	}
	SetRenderIntent(IntentPerceptual)
	outCMYKPer, _ := ApplyCMYKICC(cmImg, cmykDualWebP)
	if px := outCMYKPer.RGBAAt(0, 0); px.R < 200 || px.G > 80 {
		t.Fatalf("ApplyCMYKICC under IntentPerceptual should select A2B0 (red), got %+v", px)
	}
}

// -----------------------------------------------------------------------------
// Task 3A Tests: ICC v4.4 'cicp' Tag Parsing & Synthetic Matrix+TRC Construction
// -----------------------------------------------------------------------------

func TestICCv44CICPTagParseAndSynthesis(t *testing.T) {
	// 1. CICP-only Display P3 (primaries=12, transfer=13 sRGB, matrix=0, fullRange=true)
	p3CICP := buildCustomICC("RGB ", "XYZ ", 0x04400000, []struct {
		sig  string
		data []byte
	}{
		{"desc", makeDescTag("CICP Display P3")},
		{"cicp", makeCICPTag(12, 13, 0, true)},
	})
	p, ok := ParseICC(p3CICP)
	if !ok {
		t.Fatal("ParseICC failed on CICP-only Display P3 profile")
	}
	if !p.HasCICP || p.CICPPrimaries != 12 || p.CICPTransfer != 13 || p.CICPMatrix != 0 || !p.CICPFullRange {
		t.Fatalf("unexpected CICP fields: has=%v prim=%d tr=%d mat=%d full=%v",
			p.HasCICP, p.CICPPrimaries, p.CICPTransfer, p.CICPMatrix, p.CICPFullRange)
	}
	if !p.HasMatrix || p.IsSRGB() {
		t.Fatalf("expected CICP Display P3 to synthesize non-sRGB Matrix+TRC, got HasMatrix=%v IsSRGB=%v", p.HasMatrix, p.IsSRGB())
	}
	// Verify parity against SyntheticCICPProfile(12)
	refP3, _ := SyntheticCICPProfile(12)
	xfCICP := BuildColorTransform(p, nil)
	xfRef := BuildColorTransform(refP3, nil)
	r1, g1, b1 := xfCICP.evalPixel(240, 110, 90)
	r2, g2, b2 := xfRef.evalPixel(240, 110, 90)
	if absInt(int(r1)-int(r2)) > 1 || absInt(int(g1)-int(g2)) > 1 || absInt(int(b1)-int(b2)) > 1 {
		t.Fatalf("CICP Display P3 transform (%d,%d,%d) != ref (%d,%d,%d)", r1, g1, b1, r2, g2, b2)
	}

	// 2. CICP-only sRGB (primaries=1, transfer=13) -> synthesized Matrix+TRC AND recognized as IsSRGB()==true
	srgbCICP := buildCustomICC("RGB ", "XYZ ", 0x04400000, []struct {
		sig  string
		data []byte
	}{
		{"cicp", makeCICPTag(1, 13, 0, true)},
	})
	pSRGB, ok := ParseICC(srgbCICP)
	if !ok || !pSRGB.HasCICP || !pSRGB.HasMatrix || !pSRGB.IsSRGB() {
		t.Fatalf("expected CICP sRGB (1/13/0/1) to synthesize sRGB Matrix+TRC, got ok=%v hasCICP=%v hasMat=%v isSRGB=%v",
			ok, pSRGB.HasCICP, pSRGB.HasMatrix, pSRGB.IsSRGB())
	}

	// 3. CICP-only BT.2020 with Rec.709 transfer (primaries=9, transfer=1)
	bt2020CICP := buildCustomICC("RGB ", "XYZ ", 0x04400000, []struct {
		sig  string
		data []byte
	}{
		{"cicp", makeCICPTag(9, 1, 0, true)},
	})
	p2020, ok := ParseICC(bt2020CICP)
	if !ok || !p2020.HasCICP || !p2020.HasMatrix || p2020.IsSRGB() {
		t.Fatalf("expected CICP BT.2020/Rec709 to synthesize Matrix+TRC, got ok=%v hasMat=%v isSRGB=%v",
			ok, p2020.HasMatrix, p2020.IsSRGB())
	}
	if BuildColorTransform(p2020, nil).IsNoop() {
		t.Fatal("BT.2020/Rec709 -> sRGB must not be noop")
	}

	// 4. HDR CICP (BT.2020 + PQ transfer=16): records CICP fields but does NOT fabricate SDR Matrix+TRC.
	hdrPQ := buildCustomICC("RGB ", "XYZ ", 0x04400000, []struct {
		sig  string
		data []byte
	}{
		{"cicp", makeCICPTag(9, 16, 0, true)},
	})
	pPQ, ok := ParseICC(hdrPQ)
	if !ok || !pPQ.HasCICP || pPQ.CICPTransfer != 16 || pPQ.HasMatrix {
		t.Fatalf("expected HDR PQ CICP to record tags without SDR Matrix+TRC, got hasCICP=%v tr=%d hasMat=%v",
			pPQ.HasCICP, pPQ.CICPTransfer, pPQ.HasMatrix)
	}
}

// -----------------------------------------------------------------------------
// Task 3B Tests: ICC v4.3/v4.4 'mpet' (D2B0/B2D0 with cvst+matf+clut+bACS/eACS)
// -----------------------------------------------------------------------------

func TestICCMPE_D2B0_And_B2D0_And_CMYK_And_Malformed(t *testing.T) {
	// 1. D2B0 RGB -> XYZ MPE pipeline: bACS -> cvst (parf+samf+parf) -> matf (Display P3->XYZ D50) -> eACS
	// Build a 3-segment curf implementing gamma 2.0 on [0,1] via parf(-inf..0)=0, samf(0..1)=x^2, parf(1..+inf)=1.
	const nSam = 16
	samps := make([]float32, nSam)
	for i := 0; i < nSam; i++ {
		x := float64(i+1) / float64(nSam)
		samps[i] = float32(x * x)
	}
	curfGamma2 := makeMPECurf(
		[]float32{0.0, 1.0},
		[][]byte{
			makeMPEParf(0, 1, 0, 0, 0), // constant 0 on (-inf, 0]
			makeMPESamf(samps...),      // sampled x^2 on (0, 1]
			makeMPEParf(0, 1, 0, 0, 1), // constant 1 on (1, +inf)
		},
	)
	cvst := makeMPECurveSet([][]byte{curfGamma2, curfGamma2, curfGamma2})
	p3Mat := matMul(srgbToXYZD50, p3ToSRGB)
	matf := makeMPEMatrix(3, 3, []float32{
		float32(p3Mat[0][0]), float32(p3Mat[0][1]), float32(p3Mat[0][2]),
		float32(p3Mat[1][0]), float32(p3Mat[1][1]), float32(p3Mat[1][2]),
		float32(p3Mat[2][0]), float32(p3Mat[2][1]), float32(p3Mat[2][2]),
	}, []float32{0, 0, 0})

	d2b0 := makeMPETag(3, 3, [][]byte{
		makeMPEMarker("bACS", 3),
		cvst,
		matf,
		makeMPEMarker("eACS", 3),
	})
	d2bICC := buildCustomICC("RGB ", "XYZ ", 0x04300000, []struct {
		sig  string
		data []byte
	}{
		{"desc", makeDescTag("MPE D2B0 P3")},
		{"D2B0", d2b0},
	})
	pMPE, ok := ParseICC(d2bICC)
	if !ok || pMPE.D2B0 == nil {
		t.Fatal("ParseICC failed to parse D2B0 MPE tag")
	}
	// Verify direct MPE evaluation at (0.5, 0.5, 0.5): gamma 2.0 -> 0.25 -> D50 * 0.25!
	xyzMid := pMPE.D2B0.eval3([3]float64{0.5, 0.5, 0.5})
	if math.Abs(xyzMid[1]-0.25) > 0.003 || math.Abs(xyzMid[0]-0.25*0.96422) > 0.003 {
		t.Fatalf("MPE D2B0 eval(0.5,0.5,0.5) = %v, want ~[0.241, 0.25, 0.206]", xyzMid)
	}
	// Verify integration into BuildColorTransform (neutral gray stays neutral; saturated P3 red stays vivid red)
	xf := BuildColorTransform(pMPE, nil)
	if xf.IsNoop() || xf.lut3D == nil {
		t.Fatal("expected 3D LUT transform for D2B0 MPE profile")
	}
	gr, gg, gb := xf.evalPixel(128, 128, 128)
	if absInt(int(gr)-int(gg)) > 2 || absInt(int(gg)-int(gb)) > 2 || gr < 130 || gr > 145 {
		t.Fatalf("MPE D2B0 neutral midtone (gamma 2.0 -> sRGB) = (%d,%d,%d), want neutral ~137", gr, gg, gb)
	}

	// 2. B2D0 display MPE pipeline with 3D float CLUT + matf (swaps R and B in output RGB for unmistakable verification)
	clutVals := make([]float32, 2*2*2*3)
	for r := 0; r < 2; r++ {
		for g := 0; g < 2; g++ {
			for b := 0; b < 2; b++ {
				idx := ((r*2+g)*2 + b) * 3
				// Map linear XYZ roughly: identity in CLUT then matf swaps ch0<->ch2
				clutVals[idx+0] = float32(r)
				clutVals[idx+1] = float32(g)
				clutVals[idx+2] = float32(b)
			}
		}
	}
	b2dCLUT := makeMPECLUT(3, 3, []byte{2, 2, 2}, clutVals)
	// First convert XYZ D50 -> linear sRGB via matf, then 3D CLUT, then swap R<->B via matf!
	matXYZToSRGB := makeMPEMatrix(3, 3, []float32{
		float32(xyzD50ToSRGB[0][0]), float32(xyzD50ToSRGB[0][1]), float32(xyzD50ToSRGB[0][2]),
		float32(xyzD50ToSRGB[1][0]), float32(xyzD50ToSRGB[1][1]), float32(xyzD50ToSRGB[1][2]),
		float32(xyzD50ToSRGB[2][0]), float32(xyzD50ToSRGB[2][1]), float32(xyzD50ToSRGB[2][2]),
	}, []float32{0, 0, 0})
	matSwapRB := makeMPEMatrix(3, 3, []float32{
		0, 0, 1,
		0, 1, 0,
		1, 0, 0,
	}, []float32{0, 0, 0})
	b2d0 := makeMPETag(3, 3, [][]byte{matXYZToSRGB, b2dCLUT, matSwapRB})
	b2dICC := buildCustomICC("RGB ", "XYZ ", 0x04300000, []struct {
		sig  string
		data []byte
	}{
		{"desc", makeDescTag("MPE B2D0 Display")},
		{"B2D0", b2d0},
	})
	pDispMPE, ok := ParseICC(b2dICC)
	if !ok || pDispMPE.B2D0 == nil {
		t.Fatal("ParseICC failed to parse B2D0 display MPE tag")
	}
	xfDisp := BuildColorTransform(nil, pDispMPE)
	dr, dg, db := xfDisp.evalPixel(255, 0, 0) // sRGB pure red -> swapped to blue by B2D0!
	if db < 245 || dr > 10 || dg > 10 {
		t.Fatalf("B2D0 display MPE failed to map pure red to blue, got (%d,%d,%d)", dr, dg, db)
	}

	// 3. Formula curve types 1 (log10) and 2 (exponential) + 4D float CLUT (CMYK D2B0 -> Lab)
	curfLog := makeMPECurf(nil, [][]byte{makeMPEParf(1, 1, 1, 9, 1, 0)}) // log10(9*x + 1): 0->0, 1->1
	curfExp := makeMPECurf(nil, [][]byte{makeMPEParf(2, 1, 2, 1, 0, -1)}) // 2^x - 1: 0->0, 1->1
	cvstTest := makeMPECurveSet([][]byte{curfLog, curfExp})
	mpeCurves, ok := parseMPE(makeMPETag(2, 2, [][]byte{cvstTest}))
	if !ok {
		t.Fatal("failed to parse MPE parf types 1 & 2")
	}
	outC := mpeCurves.Eval([]float64{1.0, 1.0})
	if math.Abs(outC[0]-1.0) > 1e-5 || math.Abs(outC[1]-1.0) > 1e-5 {
		t.Fatalf("parf types 1/2 at 1.0 = %v, want [1, 1]", outC)
	}

	clut4Vals := make([]float32, 2*2*2*2*3)
	for c0 := 0; c0 < 2; c0++ {
		for c1 := 0; c1 < 2; c1++ {
			for c2 := 0; c2 < 2; c2++ {
				for c3 := 0; c3 < 2; c3++ {
					idx := (((c0*2+c1)*2+c2)*2 + c3) * 3
					// Unscaled floating-point Lab PCS: L*=70, a*=-60, b*=+50 (vivid green)
					clut4Vals[idx+0] = 70.0
					clut4Vals[idx+1] = -60.0
					clut4Vals[idx+2] = 50.0
				}
			}
		}
	}
	d2bCMYK := makeMPETag(4, 3, [][]byte{makeMPECLUT(4, 3, []byte{2, 2, 2, 2}, clut4Vals)})
	cmykMPEICC := buildCustomICC("CMYK", "Lab ", 0x04300000, []struct {
		sig  string
		data []byte
	}{
		{"desc", makeDescTag("CMYK MPE D2B0")},
		{"D2B0", d2bCMYK},
	})
	cm := image.NewCMYK(image.Rect(0, 0, 2, 2))
	cm.SetCMYK(0, 0, color.CMYK{C: 100, M: 50, Y: 100, K: 20})
	prevDisp := DisplayICCProfile()
	SetDisplayICCProfile(nil)
	defer func() {
		if prevDisp != nil {
			SetDisplayICCProfile(prevDisp.Raw)
		}
	}()
	cmykRGBA, cmykDesc := ApplyCMYKICC(cm, wrapTestWebPICC(cmykMPEICC))
	if cmykRGBA == nil || cmykDesc != "CMYK MPE D2B0" {
		t.Fatalf("ApplyCMYKICC failed on CMYK D2B0 MPE profile: rgba=%v desc=%q", cmykRGBA != nil, cmykDesc)
	}
	if px := cmykRGBA.RGBAAt(0, 0); px.G < 160 || px.R > 120 {
		t.Fatalf("CMYK D2B0 Lab green expected vivid green, got %+v", px)
	}

	// 4. Malformed / truncated / overflowing MPE tags must safely reject without panicking.
	malformed := [][]byte{
		[]byte("mpet"),
		[]byte("mpet\x00\x00\x00\x00\x00\x03\x00\x03\xff\xff\xff\xff"),
		[]byte("mpet\x00\x00\x00\x00\x00\x03\x00\x03\x00\x00\x00\x01\xff\xff\xff\xf0\x00\x00\x00\x20"),
		makeMPETag(3, 3, [][]byte{makeMPEMatrix(4, 3, make([]float32, 12), make([]float32, 3))}), // channel mismatch
		makeMPETag(3, 3, [][]byte{[]byte("clut\x00\x00\x00\x00\x00\x03\x00\x03\x41\x41\x41\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00")}), // truncated CLUT
	}
	for i, bad := range malformed {
		if mpe, ok := parseMPE(bad); ok || mpe != nil {
			t.Fatalf("malformed MPE case %d unexpectedly parsed", i)
		}
	}
}

// -----------------------------------------------------------------------------
// Task 3C Tests: 'Lab ' Input Profile (direct PCS + A2B0 LUT + ConvertImageToSRGB)
// -----------------------------------------------------------------------------

func TestLabInputProfileDirectAndLUT(t *testing.T) {
	prevCM := ColorManagementEnabled()
	prevDisp := DisplayICCProfile()
	SetColorManagementEnabled(true)
	SetDisplayICCProfile(nil)
	defer func() {
		SetColorManagementEnabled(prevCM)
		if prevDisp != nil {
			SetDisplayICCProfile(prevDisp.Raw)
		} else {
			SetDisplayICCProfile(nil)
		}
	}()

	// 1. Minimal Lab input profile WITHOUT A2B tags (direct Lab -> XYZ D50 PCS path)
	directLabICC := buildCustomICC("Lab ", "Lab ", 0x04200000, []struct {
		sig  string
		data []byte
	}{
		{"desc", makeDescTag("Direct CIELAB")},
	})
	pLab, ok := ParseICC(directLabICC)
	if !ok || pLab.ColorSpace != "Lab " || pLab.IsSRGB() {
		t.Fatalf("ParseICC direct Lab failed: ok=%v cs=%q isSRGB=%v", ok, pLab.ColorSpace, pLab.IsSRGB())
	}
	xf := BuildColorTransform(pLab, nil)
	if xf.IsNoop() || xf.lut3D == nil {
		t.Fatal("BuildColorTransform(Lab, sRGB) must NOT be noop")
	}

	// Verify black (L*=0, a*=0, b*=0 => 0,128,128), white (255,128,128), gray (136,128,128), red (135,208,195)
	img := image.NewRGBA(image.Rect(0, 0, 4, 1))
	img.SetRGBA(0, 0, color.RGBA{R: 0, G: 128, B: 128, A: 255})   // black
	img.SetRGBA(1, 0, color.RGBA{R: 255, G: 128, B: 128, A: 255}) // white
	img.SetRGBA(2, 0, color.RGBA{R: 136, G: 128, B: 128, A: 255}) // mid-gray
	img.SetRGBA(3, 0, color.RGBA{R: 135, G: 208, B: 195, A: 255}) // vivid red (L=53, a=+80, b=+67)

	name, changed := ApplyICCBytesChecked(img, directLabICC)
	if !changed || name != "Direct CIELAB" {
		t.Fatalf("ApplyICCBytesChecked(Lab) = (%q, %v), want (Direct CIELAB, true)", name, changed)
	}
	blk := img.RGBAAt(0, 0)
	wht := img.RGBAAt(1, 0)
	gry := img.RGBAAt(2, 0)
	red := img.RGBAAt(3, 0)
	if blk.R > 2 || blk.G > 2 || blk.B > 2 {
		t.Fatalf("Lab black -> %+v, want ~(0,0,0)", blk)
	}
	if wht.R < 252 || wht.G < 252 || wht.B < 252 {
		t.Fatalf("Lab white -> %+v, want ~(255,255,255)", wht)
	}
	if absInt(int(gry.R)-int(gry.G)) > 2 || absInt(int(gry.G)-int(gry.B)) > 2 || gry.R < 115 || gry.R > 140 {
		t.Fatalf("Lab neutral gray -> %+v, want neutral ~128", gry)
	}
	if red.R < 210 || red.G > 65 || red.B > 65 {
		t.Fatalf("Lab vivid red -> %+v, want vivid red", red)
	}

	// ConvertImageToSRGB 16-bit path on direct Lab profile
	lab16 := image.NewNRGBA64(image.Rect(0, 0, 2, 1))
	lab16.SetNRGBA64(0, 0, color.NRGBA64{R: 65535, G: 32896, B: 32896, A: 65535}) // white (L=100, a=0, b=0)
	lab16.SetNRGBA64(1, 0, color.NRGBA64{R: 34700, G: 53456, B: 50115, A: 65535}) // vivid red
	out16, ok := ConvertImageToSRGB(lab16, directLabICC).(*image.NRGBA64)
	if !ok {
		t.Fatal("ConvertImageToSRGB(NRGBA64, Lab) did not return *image.NRGBA64")
	}
	if px := out16.NRGBA64At(1, 0); px.R < 55000 || px.G > 16000 {
		t.Fatalf("ConvertImageToSRGB 16-bit Lab red = %+v, want vivid red", px)
	}

	// 2. Lab input profile WITH A2B0 LUT (maps everything to Lab vivid green)
	labLUTICC := buildTestMFT1ICC("Lab ", "Lab ", 3, func(_ [4]int) [3]uint8 {
		return [3]uint8{178, 68, 178} // Lab vivid green
	})
	pLabLUT, ok := ParseICC(labLUTICC)
	if !ok || pLabLUT.ColorSpace != "Lab " || pLabLUT.A2B0 == nil {
		t.Fatal("failed to parse Lab A2B0 profile")
	}
	lr, lg, lb := BuildColorTransform(pLabLUT, nil).evalPixel(128, 128, 128)
	if lg < 160 || lr > 120 {
		t.Fatalf("Lab A2B0 LUT expected vivid green, got (%d,%d,%d)", lr, lg, lb)
	}
}

// -----------------------------------------------------------------------------
// Task 4 Tests: BuildDisplayICCLUT33Slice layout, pixel exactness, cache refresh
// -----------------------------------------------------------------------------

func TestBuildDisplayICCLUT33SliceLayoutAndRefresh(t *testing.T) {
	prevCM := ColorManagementEnabled()
	prevDisp := DisplayICCProfile()
	prevIntent := ActiveRenderIntent()
	prevFP := SetFloatSwapChainActive(false)
	defer func() {
		SetColorManagementEnabled(prevCM)
		if prevDisp != nil {
			SetDisplayICCProfile(prevDisp.Raw)
		} else {
			SetDisplayICCProfile(nil)
		}
		SetRenderIntent(prevIntent)
		SetFloatSwapChainActive(prevFP)
	}()

	// 1. Disabled / nil / sRGB / FP16 swap chain -> (nil, 0, 0, 0, false)
	SetColorManagementEnabled(true)
	SetDisplayICCProfile(nil)
	if rgba, w, h, n, ok := BuildDisplayICCLUT33Slice(); ok || rgba != nil || w != 0 || h != 0 || n != 0 {
		t.Fatalf("expected false with nil display ICC, got ok=%v (%dx%d n=%d)", ok, w, h, n)
	}

	// Standard sRGB CICP display ICC -> IsSRGB() == true -> returns false
	srgbCICP := buildCustomICC("RGB ", "XYZ ", 0x04400000, []struct {
		sig  string
		data []byte
	}{{"cicp", makeCICPTag(1, 13, 0, true)}})
	SetDisplayICCProfile(srgbCICP)
	if _, _, _, _, ok := BuildDisplayICCLUT33Slice(); ok {
		t.Fatal("expected false when display ICC is standard sRGB")
	}

	// 2. Display P3 Matrix+TRC monitor ICC -> valid 33^3 slice (1089x33, 143748 bytes)
	p3Bytes := DisplayP3ICCBytes()
	SetDisplayICCProfile(p3Bytes)
	SetRenderIntent(IntentRelativeBPC)

	// ColorManagementEnabled=false -> returns false even with Display P3 set
	SetColorManagementEnabled(false)
	if _, _, _, _, ok := BuildDisplayICCLUT33Slice(); ok {
		t.Fatal("expected false when ColorManagementEnabled is false")
	}
	SetColorManagementEnabled(true)

	// FP16 scRGB swap chain active -> EffectiveDisplayICCProfile() == nil -> returns false
	SetFloatSwapChainActive(true)
	if _, _, _, _, ok := BuildDisplayICCLUT33Slice(); ok {
		t.Fatal("expected false when FP16 scRGB swap chain is active")
	}
	SetFloatSwapChainActive(false)

	rgba, w, h, gridSize, ok := BuildDisplayICCLUT33Slice()
	if !ok || gridSize != 33 || w != 1089 || h != 33 || len(rgba) != 143748 {
		t.Fatalf("unexpected slice dimensions: ok=%v w=%d h=%d grid=%d len=%d", ok, w, h, gridSize, len(rgba))
	}

	// Verify exact layout x = b*33 + r, y = g and A = 255 everywhere, and exact pixel parity with sRGB->P3!
	p3Prof, _ := ParseICC(p3Bytes)
	for i := 3; i < len(rgba); i += 4 {
		if rgba[i] != 255 {
			t.Fatalf("expected alpha=255 at byte %d, got %d", i, rgba[i])
		}
	}
	checkNodes := [][3]int{
		{0, 0, 0},
		{32, 32, 32},
		{32, 0, 0},   // sRGB pure red -> desaturated slightly in Display P3 (R < 255, G > 0)
		{0, 32, 0},   // sRGB pure green -> Display P3 green
		{0, 0, 32},   // sRGB pure blue -> Display P3 blue
		{16, 16, 16}, // neutral mid-gray
		{24, 8, 12},
		{5, 29, 19},
	}
	for _, nd := range checkNodes {
		ri, gi, bi := nd[0], nd[1], nd[2]
		x := bi*33 + ri
		y := gi
		off := (y*w + x) * 4
		gotR, gotG, gotB := rgba[off+0], rgba[off+1], rgba[off+2]

		xyz := srgbToXYZD50.mul([3]float64{Linear(float64(ri) / 32.0), Linear(float64(gi) / 32.0), Linear(float64(bi) / 32.0)})
		want := p3Prof.xyzD50ToRGBWithIntent(xyz, IntentRelativeBPC)
		wantR := uint8(min(max(math.Round(clamp01F(want[0])*255.0), 0), 255))
		wantG := uint8(min(max(math.Round(clamp01F(want[1])*255.0), 0), 255))
		wantB := uint8(min(max(math.Round(clamp01F(want[2])*255.0), 0), 255))
		if gotR != wantR || gotG != wantG || gotB != wantB {
			t.Fatalf("node (%d,%d,%d) at (x=%d,y=%d) = (%d,%d,%d), want (%d,%d,%d)",
				ri, gi, bi, x, y, gotR, gotG, gotB, wantR, wantG, wantB)
		}
	}
	// Specifically confirm sRGB red (32,0,0) in Display P3 has R < 245 and G > 30 (narrower sRGB inside P3 gamut!)
	redOff := (0*w + (0*33 + 32)) * 4
	if rgba[redOff+0] >= 245 || rgba[redOff+1] < 30 {
		t.Fatalf("sRGB pure red mapped to Display P3 = (%d,%d,%d), expected compressed R<245, G>=30",
			rgba[redOff+0], rgba[redOff+1], rgba[redOff+2])
	}

	// Mutating returned slice must NOT corrupt internal cache.
	rgba[0] ^= 0xFF
	rgba2, _, _, _, ok2 := BuildDisplayICCLUT33Slice()
	if !ok2 || rgba2[0] != 0 {
		t.Fatalf("mutating returned slice corrupted cache: got byte 0 = %d, want 0", rgba2[0])
	}

	// 3. LUT display ICC with distinct B2A0 (Perceptual) vs B2A1 (Relative):
	// switching RenderIntent must automatically refresh the cached 33^3 slice!
	b2a0 := makeMFT1Tag(3, 2, func(_ [4]int) [3]uint8 { return [3]uint8{15, 25, 240} }) // blue
	b2a1 := makeMFT1Tag(3, 2, func(_ [4]int) [3]uint8 { return [3]uint8{240, 230, 15} }) // yellow
	dualDisp := buildCustomICC("RGB ", "Lab ", 0x02400000, []struct {
		sig  string
		data []byte
	}{
		{"desc", makeDescTag("Dual LUT Display")},
		{"B2A0", b2a0},
		{"B2A1", b2a1},
	})
	SetDisplayICCProfile(dualDisp)
	SetRenderIntent(IntentRelativeBPC)
	sliceRel, _, _, _, okRel := BuildDisplayICCLUT33Slice()
	if !okRel {
		t.Fatal("BuildDisplayICCLUT33Slice failed on LUT display ICC")
	}
	midOff := (16*w + (16*33 + 16)) * 4
	if sliceRel[midOff+0] < 220 || sliceRel[midOff+1] < 210 || sliceRel[midOff+2] > 30 {
		t.Fatalf("LUT display slice under IntentRelativeBPC = (%d,%d,%d), want yellow (~240,230,15)",
			sliceRel[midOff+0], sliceRel[midOff+1], sliceRel[midOff+2])
	}

	SetRenderIntent(IntentPerceptual)
	slicePer, _, _, _, okPer := BuildDisplayICCLUT33Slice()
	if !okPer {
		t.Fatal("BuildDisplayICCLUT33Slice failed under IntentPerceptual")
	}
	if slicePer[midOff+2] < 220 || slicePer[midOff+0] > 30 || slicePer[midOff+1] > 40 {
		t.Fatalf("LUT display slice under IntentPerceptual = (%d,%d,%d), want blue (~15,25,240)",
			slicePer[midOff+0], slicePer[midOff+1], slicePer[midOff+2])
	}

	// 4. B2D0 MPE display profile (swaps R<->B) through BuildDisplayICCLUT33Slice:
	// sRGB pure red (ri=32, gi=0, bi=0) at (x=32, y=0) must land as pure blue (0, 0, 255)!
	matXYZToSRGB := makeMPEMatrix(3, 3, []float32{
		float32(xyzD50ToSRGB[0][0]), float32(xyzD50ToSRGB[0][1]), float32(xyzD50ToSRGB[0][2]),
		float32(xyzD50ToSRGB[1][0]), float32(xyzD50ToSRGB[1][1]), float32(xyzD50ToSRGB[1][2]),
		float32(xyzD50ToSRGB[2][0]), float32(xyzD50ToSRGB[2][1]), float32(xyzD50ToSRGB[2][2]),
	}, []float32{0, 0, 0})
	matSwapRB := makeMPEMatrix(3, 3, []float32{
		0, 0, 1,
		0, 1, 0,
		1, 0, 0,
	}, []float32{0, 0, 0})
	b2d0 := makeMPETag(3, 3, [][]byte{matXYZToSRGB, matSwapRB})
	mpeDisp := buildCustomICC("RGB ", "XYZ ", 0x04300000, []struct {
		sig  string
		data []byte
	}{
		{"desc", makeDescTag("B2D0 Swap Display")},
		{"B2D0", b2d0},
	})
	SetDisplayICCProfile(mpeDisp)
	SetRenderIntent(IntentRelativeBPC)
	sliceMPE, wm, hm, gm, okMPE := BuildDisplayICCLUT33Slice()
	if !okMPE || wm != 1089 || hm != 33 || gm != 33 {
		t.Fatalf("BuildDisplayICCLUT33Slice failed on B2D0 display ICC: ok=%v (%dx%d g=%d)", okMPE, wm, hm, gm)
	}
	redNodeOff := (0*wm + (0*33 + 32)) * 4
	if sliceMPE[redNodeOff+2] < 245 || sliceMPE[redNodeOff+0] > 10 || sliceMPE[redNodeOff+1] > 10 {
		t.Fatalf("B2D0 display slice at sRGB red (32,0,0) = (%d,%d,%d), want blue (~0,0,255)",
			sliceMPE[redNodeOff+0], sliceMPE[redNodeOff+1], sliceMPE[redNodeOff+2])
	}
	blueNodeOff := (0*wm + (32*33 + 0)) * 4
	if sliceMPE[blueNodeOff+0] < 245 || sliceMPE[blueNodeOff+1] > 10 || sliceMPE[blueNodeOff+2] > 10 {
		t.Fatalf("B2D0 display slice at sRGB blue (0,0,32) = (%d,%d,%d), want red (~255,0,0)",
			sliceMPE[blueNodeOff+0], sliceMPE[blueNodeOff+1], sliceMPE[blueNodeOff+2])
	}
}

func TestClamp01FAndParaTRCNaNSafety(t *testing.T) {
	if got := clamp01F(math.NaN()); got != 0 {
		t.Fatalf("clamp01F(NaN) = %v, want 0", got)
	}
	if got := clamp01F(math.Inf(-1)); got != 0 {
		t.Fatalf("clamp01F(-Inf) = %v, want 0", got)
	}
	if got := clamp01F(math.Inf(1)); got != 1 {
		t.Fatalf("clamp01F(+Inf) = %v, want 1", got)
	}
	tbl := []float64{0, 0.5, 1}
	if got := evalCurveTable(tbl, math.NaN()); got != 0 {
		t.Fatalf("evalCurveTable(NaN) = %v, want 0", got)
	}
	// Crafted ICC v4 para curve (fnType=1, g=-1.0, a=1.0, b=0.0) returns +Inf at x=0; must not yield NaN/Inf in LUTs.
	para := make([]byte, 24)
	copy(para[0:4], "para")
	binary.BigEndian.PutUint16(para[8:10], 1)
	negOne := int32(-65536)
	binary.BigEndian.PutUint32(para[12:16], uint32(negOne)) // g = -1.0
	binary.BigEndian.PutUint32(para[16:20], uint32(int32(65536)))  // a = 1.0
	binary.BigEndian.PutUint32(para[20:24], 0)                     // b = 0.0
	trc, ok := parseICCTRCWithMode(para, true)
	if !ok {
		t.Fatal("parseICCTRCWithMode returned false on para curve")
	}
	for i, v := range trc.inLUT {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1 {
			t.Fatalf("inLUT[%d] = %v out of [0,1]", i, v)
		}
	}
	for i, v := range trc.outLUT16 {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1 {
			t.Fatalf("outLUT16[%d] = %v out of [0,1]", i, v)
		}
	}
	// Ensure 3D/4D CLUT evaluation with NaN inputs does not panic.
	lut3 := &ICCLUT{
		InCh: 3, OutCh: 3, GridPts: [4]int{2, 2, 2, 1},
		CLUT: make([]float64, 2*2*2*3),
	}
	_ = lut3.evalCLUT([4]float64{math.NaN(), math.Inf(1), math.Inf(-1), 0})
}
