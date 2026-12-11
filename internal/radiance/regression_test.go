package radiance

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"math"
	"testing"
)

// refHalfFloat32 computes reference IEEE-754 binary16 with round-to-nearest-even
// (clamping >= 65504 to max finite 0x7bff and NaN to 0, matching Half's shader contract).
func refHalfFloat32(v float32) uint16 {
	bits := math.Float32bits(v)
	sign := uint16((bits >> 16) & 0x8000)
	if math.IsNaN(float64(v)) {
		return 0
	}
	absV := math.Abs(float64(v))
	if absV >= 65504.0 {
		return sign | 0x7bff
	}
	if absV == 0 {
		return sign
	}
	// Subnormal binary16 representable range: multiples of 2^-24 up to 1023*2^-24,
	// with 1023.5*2^-24 rounding up to smallest normal 2^-14 (0x0400).
	unit := math.Ldexp(1, -24)
	if absV < math.Ldexp(1, -14) {
		scaled := absV / unit
		q := math.RoundToEven(scaled)
		return sign | uint16(q)
	}
	// Normal range: mantissa has 10 bits, biased exp in [1..30].
	exp := int(math.Floor(math.Log2(absV)))
	step := math.Ldexp(1, exp-10)
	q := int(math.RoundToEven(absV / step))
	if q == 2048 {
		q = 1024
		exp++
	}
	if exp > 15 {
		return sign | 0x7bff
	}
	return sign | uint16((exp+15)<<10) | uint16(q-1024)
}

func TestHalfSubnormalExactRoundToNearestEven(t *testing.T) {
	// Test all critical subnormal boundaries, exact midpoints (ties-to-even), and Nextafter32 neighbors.
	unit := float32(math.Ldexp(1, -24))
	samples := []float32{
		0,
		float32(math.Copysign(0, -1)),
		float32(math.Ldexp(1, -26)),
		math.Nextafter32(float32(math.Ldexp(1, -25)), 0),
		float32(math.Ldexp(1, -25)), // exact tie between 0 and 2^-24 -> rounds to even 0
		math.Nextafter32(float32(math.Ldexp(1, -25)), 1),
		unit,
		1.5 * unit,    // tie between 1 and 2 -> rounds to even 2
		2.5 * unit,    // tie between 2 and 3 -> rounds to even 2
		3.5 * unit,    // tie between 3 and 4 -> rounds to even 4
		511.5 * unit,  // tie -> 512
		512.5 * unit,  // tie -> 512
		1023 * unit,   // max subnormal 0x03ff
		1023.5 * unit, // rounds up to smallest normal 0x0400 (2^-14)
		math.Nextafter32(float32(math.Ldexp(1, -14)), 0),
		float32(math.Ldexp(1, -14)),
		1.0,
		65504.0,
		70000.0,
		float32(math.Inf(1)),
		float32(math.Inf(-1)),
		float32(math.NaN()),
	}

	// Also sweep across every exponent bucket in [2^-25, 2^-14) with fine bit steps.
	for exp := uint32(102); exp <= 112; exp++ {
		for mant := uint32(0); mant <= 0x007fffff; mant += 0x0001ffff {
			f := math.Float32frombits((exp << 23) | mant)
			samples = append(samples, f, math.Nextafter32(f, 1), math.Nextafter32(f, 0))
		}
		top := math.Float32frombits((exp << 23) | 0x007fffff)
		samples = append(samples, top)
	}

	for _, s := range samples {
		for _, v := range []float32{s, -s} {
			got := Half(v)
			want := refHalfFloat32(v)
			if got != want {
				t.Fatalf("Half(%g / bits=%#08x) = %#04x, want %#04x", v, math.Float32bits(v), got, want)
			}
			// Specifically guard against Inf/NaN/65504 corruption on subnormals.
			if !math.IsNaN(float64(v)) && math.Abs(float64(v)) < math.Ldexp(1, -14) {
				if (got & 0x7fff) > 0x0400 {
					t.Fatalf("subnormal %g corrupted to non-subnormal half %#04x", v, got)
				}
			}
		}
	}
}

func TestToSDRRGBAAndToSDRNRGBANaNAndInfSafety(t *testing.T) {
	nan := float32(math.NaN())
	pinf := float32(math.Inf(1))
	ninf := float32(math.Inf(-1))

	im := New(8, 1)
	// 0: NaN RGB, opaque
	im.R[0], im.G[0], im.B[0], im.A[0] = nan, nan, nan, 1
	// 1: +Inf all channels, opaque -> Reinhard asymptote white (255,255,255,255)
	im.R[1], im.G[1], im.B[1], im.A[1] = pinf, pinf, pinf, 1
	// 2: +Inf red only, opaque -> red saturated (255,0,0,255)
	im.R[2], im.G[2], im.B[2], im.A[2] = pinf, 0.5, 0.2, 1
	// 3: -Inf RGB, opaque -> black (0,0,0,255)
	im.R[3], im.G[3], im.B[3], im.A[3] = ninf, ninf, ninf, 1
	// 4: NaN alpha -> transparent black (0,0,0,0)
	im.R[4], im.G[4], im.B[4], im.A[4] = 1, 1, 1, nan
	// 5: +Inf alpha -> clamped opaque
	im.R[5], im.G[5], im.B[5], im.A[5] = 1, 1, 1, pinf
	// 6: -Inf alpha -> transparent black (0,0,0,0)
	im.R[6], im.G[6], im.B[6], im.A[6] = 1, 1, 1, ninf
	// 7: valid half-alpha gray
	im.Set(7, 1, 1, 1, 0.5)

	rgba := ToSDRRGBA(im)
	if rgba == nil {
		t.Fatal("ToSDRRGBA returned nil")
	}
	if px := rgba.RGBAAt(0, 0); px != (color.RGBA{0, 0, 0, 255}) {
		t.Fatalf("NaN RGB pixel = %+v, want {0,0,0,255}", px)
	}
	if px := rgba.RGBAAt(1, 0); px != (color.RGBA{255, 255, 255, 255}) {
		t.Fatalf("+Inf white pixel = %+v, want {255,255,255,255}", px)
	}
	if px := rgba.RGBAAt(2, 0); px.R != 255 || px.G != 0 || px.B != 0 || px.A != 255 {
		t.Fatalf("+Inf red pixel = %+v, want {255,0,0,255}", px)
	}
	if px := rgba.RGBAAt(3, 0); px != (color.RGBA{0, 0, 0, 255}) {
		t.Fatalf("-Inf RGB pixel = %+v, want {0,0,0,255}", px)
	}
	if px := rgba.RGBAAt(4, 0); px != (color.RGBA{0, 0, 0, 0}) {
		t.Fatalf("NaN alpha pixel = %+v, want {0,0,0,0}", px)
	}
	if px := rgba.RGBAAt(5, 0); px.A != 255 || px.R < 180 {
		t.Fatalf("+Inf alpha pixel = %+v, want opaque bright", px)
	}
	if px := rgba.RGBAAt(6, 0); px != (color.RGBA{0, 0, 0, 0}) {
		t.Fatalf("-Inf alpha pixel = %+v, want {0,0,0,0}", px)
	}

	nrgba := im.ToSDRNRGBA()
	if px := nrgba.NRGBAAt(1, 0); px != (color.NRGBA{255, 255, 255, 255}) {
		t.Fatalf("ToSDRNRGBA +Inf white = %+v, want {255,255,255,255}", px)
	}
	if px := nrgba.NRGBAAt(4, 0); px != (color.NRGBA{0, 0, 0, 0}) {
		t.Fatalf("ToSDRNRGBA NaN alpha = %+v, want {0,0,0,0}", px)
	}
	// PQProxy and NRGBA64At must also never panic on NaN/+Inf/-Inf.
	_ = im.PQProxy()
	for x := 0; x < 8; x++ {
		_ = im.NRGBA64At(x, 0)
	}
}

func TestParseICCDescMLUCOverflowSafety(t *testing.T) {
	// Crafted mluc headers where count*recSize overflows signed int64.
	cases := [][2]uint32{
		{0xFFFFFFFF, 0xFFFFFFFF},
		{0x80000001, 0x00000010},
		{0x40000001, 0x20000000},
		{0x7FFFFFFF, 0x7FFFFFFF},
	}
	for _, tc := range cases {
		buf := make([]byte, 32)
		copy(buf[0:4], "mluc")
		binary.BigEndian.PutUint32(buf[8:12], tc[0])
		binary.BigEndian.PutUint32(buf[12:16], tc[1])
		if got := parseICCDesc(buf); got != "" {
			t.Fatalf("parseICCDesc overflow (%#x, %#x) = %q, want empty", tc[0], tc[1], got)
		}
	}

	// Valid mluc tag with UTF-16BE "Display P3"
	var valid bytes.Buffer
	valid.WriteString("mluc")
	valid.Write([]byte{0, 0, 0, 0})
	_ = binary.Write(&valid, binary.BigEndian, uint32(1))  // count
	_ = binary.Write(&valid, binary.BigEndian, uint32(12)) // recSize
	valid.WriteString("enUS")
	strBytes := []byte{0, 'D', 0, 'i', 0, 's', 0, 'p', 0, 'l', 0, 'a', 0, 'y', 0, ' ', 0, 'P', 0, '3'}
	_ = binary.Write(&valid, binary.BigEndian, uint32(len(strBytes)))
	_ = binary.Write(&valid, binary.BigEndian, uint32(28)) // offset = 16 + 12
	valid.Write(strBytes)
	if got := parseICCDesc(valid.Bytes()); got != "Display P3" {
		t.Fatalf("valid mluc = %q, want Display P3", got)
	}
}

func buildTestMFT2ICC(colorSpace, pcs string, inCh int, fillCLUT func(idx [4]int) [3]uint16) []byte {
	const grid = 2
	var mft bytes.Buffer
	mft.WriteString("mft2")
	mft.Write([]byte{0, 0, 0, 0})
	mft.WriteByte(byte(inCh))
	mft.WriteByte(3)
	mft.WriteByte(grid)
	mft.WriteByte(0)
	mat := [9]int32{65536, 0, 0, 0, 65536, 0, 0, 0, 65536}
	for _, v := range mat {
		_ = binary.Write(&mft, binary.BigEndian, v)
	}
	_ = binary.Write(&mft, binary.BigEndian, uint16(2)) // inEnt
	_ = binary.Write(&mft, binary.BigEndian, uint16(2)) // outEnt
	for c := 0; c < inCh; c++ {
		_ = binary.Write(&mft, binary.BigEndian, uint16(0))
		_ = binary.Write(&mft, binary.BigEndian, uint16(65535))
	}
	for r := 0; r < grid; r++ {
		for g := 0; g < grid; g++ {
			for b := 0; b < grid; b++ {
				out := fillCLUT([4]int{r, g, b, 0})
				for _, v := range out {
					_ = binary.Write(&mft, binary.BigEndian, v)
				}
			}
		}
	}
	for c := 0; c < 3; c++ {
		_ = binary.Write(&mft, binary.BigEndian, uint16(0))
		_ = binary.Write(&mft, binary.BigEndian, uint16(65535))
	}
	mftBytes := mft.Bytes()

	desc := []byte("desc\x00\x00\x00\x00\x00\x00\x00\x09MFT2 LUT\x00")
	const headerSize = 128
	const tagCount = 2
	dataStart := headerSize + 4 + tagCount*12
	var buf bytes.Buffer
	hdr := make([]byte, headerSize)
	copy(hdr[16:20], colorSpace)
	copy(hdr[20:24], pcs)
	copy(hdr[36:40], "acsp")
	buf.Write(hdr)
	_ = binary.Write(&buf, binary.BigEndian, uint32(tagCount))
	descOff := dataStart
	a2bOff := descOff + ((len(desc) + 3) &^ 3)
	buf.WriteString("desc")
	_ = binary.Write(&buf, binary.BigEndian, uint32(descOff))
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(desc)))
	buf.WriteString("A2B0")
	_ = binary.Write(&buf, binary.BigEndian, uint32(a2bOff))
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(mftBytes)))
	buf.Write(desc)
	for buf.Len() < a2bOff {
		buf.WriteByte(0)
	}
	buf.Write(mftBytes)
	raw := buf.Bytes()
	binary.BigEndian.PutUint32(raw[0:4], uint32(len(raw)))
	return raw
}

func TestICCMFT1VsMFT2LabPCSScaling(t *testing.T) {
	// mft1 (8-bit Lab): neutral gray is [128, 128, 128] -> L*=50.2, a*=0, b*=0 (IsV2Lab16 == false).
	mft1Raw := buildTestMFT1ICC("RGB ", "Lab ", 3, func(_ [4]int) [3]uint8 {
		return [3]uint8{128, 128, 128}
	})
	p1, ok := ParseICC(mft1Raw)
	if !ok || p1.A2B0 == nil {
		t.Fatal("failed to parse mft1 Lab profile")
	}
	if p1.A2B0.IsV2Lab16 {
		t.Fatal("mft1 must have IsV2Lab16 == false")
	}
	xf1 := BuildColorTransform(p1, nil)
	img1 := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img1.SetRGBA(0, 0, color.RGBA{128, 128, 128, 255})
	xf1.TransformRGBA(img1)
	px1 := img1.RGBAAt(0, 0)
	if absInt(int(px1.R)-int(px1.G)) > 1 || absInt(int(px1.G)-int(px1.B)) > 1 {
		t.Fatalf("mft1 neutral Lab [128,128,128] got tinted RGB %+v", px1)
	}

	// mft2 (16-bit v2 Lab): neutral gray is [0x8000, 0x8000, 0x8000] -> L*=50.0, a*=0, b*=0 (IsV2Lab16 == true).
	mft2Raw := buildTestMFT2ICC("RGB ", "Lab ", 3, func(_ [4]int) [3]uint16 {
		return [3]uint16{0x8000, 0x8000, 0x8000}
	})
	p2, ok := ParseICC(mft2Raw)
	if !ok || p2.A2B0 == nil {
		t.Fatal("failed to parse mft2 Lab profile")
	}
	if !p2.A2B0.IsV2Lab16 {
		t.Fatal("mft2 must have IsV2Lab16 == true")
	}
	xf2 := BuildColorTransform(p2, nil)
	img2 := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img2.SetRGBA(0, 0, color.RGBA{128, 128, 128, 255})
	xf2.TransformRGBA(img2)
	px2 := img2.RGBAAt(0, 0)
	if absInt(int(px2.R)-int(px2.G)) > 1 || absInt(int(px2.G)-int(px2.B)) > 1 {
		t.Fatalf("mft2 neutral Lab [0x8000,0x8000,0x8000] got tinted RGB %+v", px2)
	}
	// Verify 3D LUT transform caching returns identical pointer on repeated calls.
	if xf2Again := BuildColorTransform(p2, nil); xf2Again != xf2 {
		t.Fatal("expected BuildColorTransform to serve cached 3D LUT *ICCTransform")
	}
}

func TestConvertImageToSRGBPreserves16BitPrecision(t *testing.T) {
	adobeRaw := buildTestRGBICC(
		"Adobe RGB (1998)",
		[3]float64{0.60974, 0.31111, 0.01947},
		[3]float64{0.20528, 0.62567, 0.06087},
		[3]float64{0.14919, 0.06322, 0.74457},
		2.1992,
	)

	// 1. *image.NRGBA64 with fine 16-bit steps inside the same 8-bit bucket (30000..30240 -> all >> 8 == 117).
	src16 := image.NewNRGBA64(image.Rect(0, 0, 16, 1))
	for x := 0; x < 16; x++ {
		v := uint16(30000 + x*15)
		src16.SetNRGBA64(x, 0, color.NRGBA64{R: v, G: v, B: v, A: 65535})
	}
	out := ConvertImageToSRGB(src16, adobeRaw)
	out64, ok := out.(*image.NRGBA64)
	if !ok {
		t.Fatalf("ConvertImageToSRGB(*image.NRGBA64) returned %T, want *image.NRGBA64", out)
	}
	distinct := make(map[uint16]bool)
	prev := uint16(0)
	for x := 0; x < 16; x++ {
		px := out64.NRGBA64At(x, 0)
		distinct[px.R] = true
		if x > 0 && px.R < prev {
			t.Fatalf("16-bit ramp non-monotonic at x=%d: prev=%d cur=%d", x, prev, px.R)
		}
		prev = px.R
	}
	if len(distinct) < 12 {
		t.Fatalf("16-bit precision collapsed to 8-bit: only %d distinct values out of 16", len(distinct))
	}

	// 2. *image.RGBA64 and *image.Gray16 also return *image.NRGBA64.
	rgba64 := image.NewRGBA64(image.Rect(0, 0, 2, 1))
	rgba64.SetRGBA64(0, 0, color.RGBA64{R: 15000, G: 25000, B: 10000, A: 32768})
	if _, ok := ConvertImageToSRGB(rgba64, adobeRaw).(*image.NRGBA64); !ok {
		t.Fatal("ConvertImageToSRGB(*image.RGBA64) must return *image.NRGBA64")
	}
	gray16 := image.NewGray16(image.Rect(0, 0, 2, 1))
	gray16.SetGray16(0, 0, color.Gray16{Y: 20000})
	if _, ok := ConvertImageToSRGB(gray16, adobeRaw).(*image.NRGBA64); !ok {
		t.Fatal("ConvertImageToSRGB(*image.Gray16) must return *image.NRGBA64")
	}

	// 3. 16-bit input with 3D LUT profile (mft2) also returns *image.NRGBA64.
	mft2Raw := buildTestMFT2ICC("RGB ", "XYZ ", 3, func(idx [4]int) [3]uint16 {
		return [3]uint16{uint16(idx[0] * 32000), uint16(idx[1] * 32000), uint16(idx[2] * 32000)}
	})
	if _, ok := ConvertImageToSRGB(src16, mft2Raw).(*image.NRGBA64); !ok {
		t.Fatal("ConvertImageToSRGB(*image.NRGBA64, mft2) must return *image.NRGBA64")
	}
}

func TestPureGammaOutLUTZeroDarkShadowBanding(t *testing.T) {
	for _, gamma := range []float64{2.2, 2.4} {
		raw := buildTestRGBICC(
			"Gamma Display",
			[3]float64{0.51512, 0.24120, -0.00105},
			[3]float64{0.29198, 0.69225, 0.04189},
			[3]float64{0.15710, 0.06657, 0.78407},
			gamma,
		)
		prof, ok := ParseICC(raw)
		if !ok {
			t.Fatalf("ParseICC failed for gamma %.1f", gamma)
		}
		seen := make(map[uint8]bool)
		for _, v := range prof.OutLUT[0] {
			seen[v] = true
		}
		for code := uint8(0); code <= 12; code++ {
			if !seen[code] {
				t.Fatalf("gamma %.1f OutLUT missing dark-shadow code %d (dark-shadow banding!)", gamma, code)
			}
		}
	}
}

func TestTagPNGShortInputAndNaNICCMatrixNoPanic(t *testing.T) {
	short := []byte{1, 2, 3}
	if got := TagPNG(short); !bytes.Equal(got, short) {
		t.Fatalf("TagPNG altered short buffer: got %v want %v", got, short)
	}
	xf := &ICCTransform{
		mat: matrix{
			{math.NaN(), 0, 0},
			{0, math.NaN(), 0},
			{0, 0, math.NaN()},
		},
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, color.RGBA{R: 120, G: 130, B: 140, A: 255})
	xf.TransformRGBA(img)
}
