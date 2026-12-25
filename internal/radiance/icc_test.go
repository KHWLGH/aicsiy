package radiance

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"math"
	"testing"
)

func buildTestRGBICC(desc string, rXYZ, gXYZ, bXYZ [3]float64, gamma float64) []byte {
	writeTagXYZ := func(xyz [3]float64) []byte {
		b := make([]byte, 20)
		copy(b[0:4], "XYZ ")
		binary.BigEndian.PutUint32(b[8:12], uint32(int32(math.Round(xyz[0]*65536))))
		binary.BigEndian.PutUint32(b[12:16], uint32(int32(math.Round(xyz[1]*65536))))
		binary.BigEndian.PutUint32(b[16:20], uint32(int32(math.Round(xyz[2]*65536))))
		return b
	}
	writeTagCurvGamma := func(g float64) []byte {
		b := make([]byte, 16)
		copy(b[0:4], "curv")
		binary.BigEndian.PutUint32(b[8:12], 1)
		binary.BigEndian.PutUint16(b[12:14], uint16(math.Round(g*256)))
		return b
	}
	writeTagDesc := func(s string) []byte {
		raw := append([]byte(s), 0)
		b := make([]byte, 12+len(raw))
		copy(b[0:4], "desc")
		binary.BigEndian.PutUint32(b[8:12], uint32(len(raw)))
		copy(b[12:], raw)
		for len(b)%4 != 0 {
			b = append(b, 0)
		}
		return b
	}

	type tagRec struct {
		sig  string
		data []byte
	}
	tags := []tagRec{
		{"desc", writeTagDesc(desc)},
		{"rXYZ", writeTagXYZ(rXYZ)},
		{"gXYZ", writeTagXYZ(gXYZ)},
		{"bXYZ", writeTagXYZ(bXYZ)},
		{"rTRC", writeTagCurvGamma(gamma)},
		{"gTRC", writeTagCurvGamma(gamma)},
		{"bTRC", writeTagCurvGamma(gamma)},
	}

	header := make([]byte, 128)
	copy(header[16:20], "RGB ")
	copy(header[20:24], "XYZ ")
	copy(header[36:40], "acsp")

	var out bytes.Buffer
	out.Write(header)
	var u32 [4]byte
	binary.BigEndian.PutUint32(u32[:], uint32(len(tags)))
	out.Write(u32[:])

	dataOff := 128 + 4 + len(tags)*12
	for _, tg := range tags {
		out.WriteString(tg.sig)
		binary.BigEndian.PutUint32(u32[:], uint32(dataOff))
		out.Write(u32[:])
		binary.BigEndian.PutUint32(u32[:], uint32(len(tg.data)))
		out.Write(u32[:])
		dataOff += len(tg.data)
	}
	for _, tg := range tags {
		out.Write(tg.data)
	}
	raw := out.Bytes()
	binary.BigEndian.PutUint32(raw[0:4], uint32(len(raw)))
	return raw
}

func TestICCParseAndAdobeRGBToSRGB(t *testing.T) {
	// Canonical Adobe RGB (1998) D50-adapted primaries (gamma ~2.2).
	adobeRaw := buildTestRGBICC(
		"Adobe RGB (1998)",
		[3]float64{0.60974, 0.31111, 0.01947},
		[3]float64{0.20528, 0.62567, 0.06087},
		[3]float64{0.14919, 0.06322, 0.74457},
		2.1992,
	)
	prof, ok := ParseICC(adobeRaw)
	if !ok {
		t.Fatal("ParseICC failed on Adobe RGB")
	}
	if prof.Description != "Adobe RGB (1998)" {
		t.Fatalf("unexpected description: %q", prof.Description)
	}
	if !prof.HasMatrix || prof.IsSRGB() {
		t.Fatalf("expected non-sRGB matrix profile, got hasMatrix=%v isSRGB=%v", prof.HasMatrix, prof.IsSRGB())
	}

	xf := BuildColorTransform(prof, nil)
	if xf.IsNoop() {
		t.Fatal("Adobe RGB -> sRGB must not be noop")
	}
	// Neutral gray (128,128,128) must stay neutral gray!
	// Saturated green-cyan (0, 200, 120) must shift perceptibly toward wider gamut mapping.
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.SetRGBA(0, 0, color.RGBA{R: 128, G: 128, B: 128, A: 255})
	img.SetRGBA(1, 0, color.RGBA{R: 60, G: 180, B: 60, A: 255})
	xf.TransformRGBA(img)

	gray := img.RGBAAt(0, 0)
	if absInt(int(gray.R)-int(gray.G)) > 2 || absInt(int(gray.G)-int(gray.B)) > 2 {
		t.Fatalf("neutral gray lost neutrality: %+v", gray)
	}
	// In Adobe RGB, a mid-green has stronger chroma when mapped to sRGB (R drops, G rises).
	grn := img.RGBAAt(1, 0)
	if grn.G <= grn.R+120 {
		t.Fatalf("expected Adobe RGB green to expand chroma in sRGB, got %+v", grn)
	}
}

func TestICCSRGBNoopAndSameProfileNoop(t *testing.T) {
	// Standard sRGB D50-adapted primaries with gamma ~2.2 -> close to sRGB.
	p3Raw := buildTestRGBICC(
		"Display P3",
		[3]float64{0.51512, 0.24120, -0.00105},
		[3]float64{0.29198, 0.69225, 0.04189},
		[3]float64{0.15710, 0.06657, 0.78407},
		2.2,
	)
	p3, ok := ParseICC(p3Raw)
	if !ok {
		t.Fatal("ParseICC failed for Display P3")
	}
	if p3.IsSRGB() {
		t.Fatal("Display P3 should not be classified as sRGB")
	}
	// Display P3 photo on Display P3 monitor -> 0ms identity noop!
	same := BuildColorTransform(p3, p3)
	if !same.IsNoop() {
		t.Fatal("same Display P3 source and monitor should be noop")
	}
	// sRGB photo on Display P3 monitor -> NOT noop (clamps over-saturation on wide-gamut display!).
	srgbToP3 := BuildColorTransform(nil, p3)
	if srgbToP3.IsNoop() {
		t.Fatal("sRGB -> Display P3 monitor must not be noop")
	}

	// Once FP16 scRGB swap chain is active, EffectiveDisplayICCProfile must return nil (preventing double color management).
	SetDisplayICCProfile(p3Raw)
	defer SetDisplayICCProfile(nil)
	if EffectiveDisplayICCProfile() == nil {
		t.Fatal("expected active Display P3 display profile before FP16 upgrade")
	}
	SetFloatSwapChainActive(true)
	defer SetFloatSwapChainActive(false)
	if EffectiveDisplayICCProfile() != nil {
		t.Fatal("expected EffectiveDisplayICCProfile() == nil when FP16 scRGB swap chain is active")
	}
}

func buildTestMFT1ICC(colorSpace, pcs string, inCh int, fillCLUT func(idx [4]int) [3]uint8) []byte {
	const grid = 2
	var mft bytes.Buffer
	mft.WriteString("mft1")
	mft.Write([]byte{0, 0, 0, 0})
	mft.WriteByte(byte(inCh))
	mft.WriteByte(3)
	mft.WriteByte(grid)
	mft.WriteByte(0)
	// Identity 3x3 matrix (s15Fixed16)
	mat := [9]int32{65536, 0, 0, 0, 65536, 0, 0, 0, 65536}
	for _, v := range mat {
		_ = binary.Write(&mft, binary.BigEndian, v)
	}
	// Identity input curves
	for c := 0; c < inCh; c++ {
		for i := 0; i < 256; i++ {
			mft.WriteByte(byte(i))
		}
	}
	// 3D or 4D CLUT
	if inCh == 3 {
		for r := 0; r < grid; r++ {
			for g := 0; g < grid; g++ {
				for b := 0; b < grid; b++ {
					out := fillCLUT([4]int{r, g, b, 0})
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
	// Identity output curves
	for c := 0; c < 3; c++ {
		for i := 0; i < 256; i++ {
			mft.WriteByte(byte(i))
		}
	}
	mftBytes := mft.Bytes()

	// Build minimal ICC container with desc + A2B0 tags.
	desc := []byte("desc\x00\x00\x00\x00\x00\x00\x00\x09Test LUT\x00")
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
	// desc tag entry
	buf.WriteString("desc")
	_ = binary.Write(&buf, binary.BigEndian, uint32(descOff))
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(desc)))
	// A2B0 tag entry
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

func TestICCLUT3DRGBAndCMYK4DTransform(t *testing.T) {
	// 1. RGB mft1 3D LUT profile (Lab PCS): maps all input to pure red Lab (L=53, a=+80, b=+67)
	rgbLUTRaw := buildTestMFT1ICC("RGB ", "Lab ", 3, func(_ [4]int) [3]uint8 {
		return [3]uint8{135, 208, 195} // Lab ~(53, +80, +67) => bright red
	})
	pRGB, ok := ParseICC(rgbLUTRaw)
	if !ok || pRGB.A2B0 == nil {
		t.Fatal("failed to parse RGB mft1 A2B0 ICC profile")
	}
	xf := BuildColorTransform(pRGB, nil)
	if xf.IsNoop() || xf.lut3D == nil {
		t.Fatal("expected 3D LUT transform for LUT-only RGB ICC")
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, color.RGBA{R: 128, G: 128, B: 128, A: 255})
	xf.TransformRGBA(img)
	px := img.RGBAAt(0, 0)
	if px.R < 200 || px.G > 80 {
		t.Fatalf("expected Lab red via 3D LUT transform, got %+v", px)
	}

	// 2. CMYK mft1 4D LUT profile (Lab PCS): maps CMYK -> Lab green (L=70, a=-60, b=+50)
	cmykLUTRaw := buildTestMFT1ICC("CMYK", "Lab ", 4, func(_ [4]int) [3]uint8 {
		return [3]uint8{178, 68, 178} // Lab ~(70, -60, +50) => vivid green
	})
	// Wrap CMYK ICC in a minimal PNG-like or JPEG APP2 container so ExtractICC finds it.
	var fakeJPG bytes.Buffer
	fakeJPG.Write([]byte{0xFF, 0xD8})
	segLen := uint16(2 + 14 + len(cmykLUTRaw))
	fakeJPG.Write([]byte{0xFF, 0xE2, byte(segLen >> 8), byte(segLen)})
	fakeJPG.WriteString("ICC_PROFILE\x00")
	fakeJPG.Write([]byte{1, 1})
	fakeJPG.Write(cmykLUTRaw)
	fakeJPG.Write([]byte{0xFF, 0xD9})

	cm := image.NewCMYK(image.Rect(0, 0, 2, 2))
	cm.SetCMYK(0, 0, color.CMYK{C: 200, M: 10, Y: 200, K: 0})
	rgba, desc := ApplyCMYKICC(cm, fakeJPG.Bytes())
	if rgba == nil || desc != "Test LUT" {
		t.Fatalf("ApplyCMYKICC failed: rgba=%v desc=%q", rgba != nil, desc)
	}
	gpx := rgba.RGBAAt(0, 0)
	if gpx.G < 160 || gpx.R > 120 {
		t.Fatalf("expected vivid green from CMYK 4D CLUT ICC, got %+v", gpx)
	}
}

func TestGrayscaleICCAndSDRCICPAndSDRWhiteLevel(t *testing.T) {
	// 1. Grayscale ICC ("GRAY" + kTRC gamma 1.8) -> sRGB brightens midtones vs sRGB ~2.2
	var buf bytes.Buffer
	hdr := make([]byte, 128)
	copy(hdr[16:20], "GRAY")
	copy(hdr[20:24], "XYZ ")
	copy(hdr[36:40], "acsp")
	buf.Write(hdr)
	_ = binary.Write(&buf, binary.BigEndian, uint32(1)) // 1 tag: kTRC
	trcOff := 128 + 4 + 12
	var trc bytes.Buffer
	trc.WriteString("curv")
	trc.Write([]byte{0, 0, 0, 0})
	_ = binary.Write(&trc, binary.BigEndian, uint32(1))
	_ = binary.Write(&trc, binary.BigEndian, uint16(461)) // u8Fixed8 gamma ~1.801
	buf.WriteString("kTRC")
	_ = binary.Write(&buf, binary.BigEndian, uint32(trcOff))
	_ = binary.Write(&buf, binary.BigEndian, uint32(trc.Len()))
	buf.Write(trc.Bytes())
	rawGray := buf.Bytes()
	binary.BigEndian.PutUint32(rawGray[0:4], uint32(len(rawGray)))

	pGray, ok := ParseICC(rawGray)
	if !ok || !pGray.HasMatrix || pGray.ColorSpace != "GRAY" {
		t.Fatalf("expected Grayscale ICC with kTRC to parse as HasMatrix, got ok=%v prof=%+v", ok, pGray)
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, color.RGBA{128, 128, 128, 255})
	ApplyICCBytes(img, rawGray)
	px := img.RGBAAt(0, 0)
	if px.R <= 135 || px.R != px.G || px.G != px.B {
		t.Fatalf("gamma 1.8 Grayscale ICC midtone 128 should brighten neutrally in sRGB, got %+v", px)
	}

	// 2. SDR CICP Display P3 -> sRGB converts saturated P3 red into sRGB cleanly
	p3Img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	p3Img.SetRGBA(0, 0, color.RGBA{255, 100, 100, 255})
	name, changed := ApplySDRCICP(p3Img, 12, 13)
	if name != "Display P3" || !changed {
		t.Fatalf("ApplySDRCICP(12, 13) = (%q, %v), want (Display P3, true)", name, changed)
	}
	if p3Img.RGBAAt(0, 0).G >= 100 {
		t.Fatalf("Display P3 -> sRGB transform should shift green channel down for warm red, got %+v", p3Img.RGBAAt(0, 0))
	}

	// 3. Display SDR White Level clamping & FloatSwapChain un-latching
	SetDisplaySDRWhiteNits(300.0)
	if got := DisplaySDRWhiteNits(); got != 300.0 {
		t.Fatalf("DisplaySDRWhiteNits = %.1f, want 300.0", got)
	}
	SetDisplaySDRWhiteNits(10.0) // invalid -> fallback 203.0
	if got := DisplaySDRWhiteNits(); got != 203.0 {
		t.Fatalf("invalid DisplaySDRWhiteNits fallback = %.1f, want 203.0", got)
	}
	SetFloatSwapChainActive(true)
	if !SetFloatSwapChainActive(false) {
		t.Fatal("SetFloatSwapChainActive(false) must report changed=true when un-latching from true")
	}
}

func buildTestRGBICCWithBKPT(desc string, rXYZ, gXYZ, bXYZ [3]float64, gamma float64, bkptY float64) []byte {
	writeTagXYZ := func(xyz [3]float64) []byte {
		b := make([]byte, 20)
		copy(b[0:4], "XYZ ")
		binary.BigEndian.PutUint32(b[8:12], uint32(int32(math.Round(xyz[0]*65536))))
		binary.BigEndian.PutUint32(b[12:16], uint32(int32(math.Round(xyz[1]*65536))))
		binary.BigEndian.PutUint32(b[16:20], uint32(int32(math.Round(xyz[2]*65536))))
		return b
	}
	writeTagCurvGamma := func(g float64) []byte {
		b := make([]byte, 16)
		copy(b[0:4], "curv")
		binary.BigEndian.PutUint32(b[8:12], 1)
		binary.BigEndian.PutUint16(b[12:14], uint16(math.Round(g*256)))
		return b
	}
	writeTagDesc := func(s string) []byte {
		raw := append([]byte(s), 0)
		b := make([]byte, 12+len(raw))
		copy(b[0:4], "desc")
		binary.BigEndian.PutUint32(b[8:12], uint32(len(raw)))
		copy(b[12:], raw)
		for len(b)%4 != 0 {
			b = append(b, 0)
		}
		return b
	}
	type tagRec struct {
		sig  string
		data []byte
	}
	tags := []tagRec{
		{"desc", writeTagDesc(desc)},
		{"rXYZ", writeTagXYZ(rXYZ)},
		{"gXYZ", writeTagXYZ(gXYZ)},
		{"bXYZ", writeTagXYZ(bXYZ)},
		{"rTRC", writeTagCurvGamma(gamma)},
		{"gTRC", writeTagCurvGamma(gamma)},
		{"bTRC", writeTagCurvGamma(gamma)},
	}
	if bkptY > 0 {
		tags = append(tags, tagRec{"bkpt", writeTagXYZ([3]float64{bkptY * 0.96422, bkptY, bkptY * 0.82521})})
	}
	header := make([]byte, 128)
	copy(header[16:20], "RGB ")
	copy(header[20:24], "XYZ ")
	copy(header[36:40], "acsp")
	var out bytes.Buffer
	out.Write(header)
	var u32 [4]byte
	binary.BigEndian.PutUint32(u32[:], uint32(len(tags)))
	out.Write(u32[:])
	dataOff := 128 + 4 + len(tags)*12
	for _, tg := range tags {
		out.WriteString(tg.sig)
		binary.BigEndian.PutUint32(u32[:], uint32(dataOff))
		out.Write(u32[:])
		binary.BigEndian.PutUint32(u32[:], uint32(len(tg.data)))
		out.Write(u32[:])
		dataOff += len(tg.data)
	}
	for _, tg := range tags {
		out.Write(tg.data)
	}
	raw := out.Bytes()
	binary.BigEndian.PutUint32(raw[0:4], uint32(len(raw)))
	return raw
}

func TestTightSRGBCheckPreservesSubtleMonitorCalibration(t *testing.T) {
	// D50-adapted sRGB primaries with a subtle +0.005 shift on rXYZ.X (previously falsely collapsed to noop by 0.012 tol).
	r := [3]float64{0.43607, 0.22249, 0.01392}
	g := [3]float64{0.38515, 0.71687, 0.09708}
	b := [3]float64{0.14307, 0.06061, 0.71410}
	shiftedRaw := buildTestRGBICCWithBKPT("Subtle Calibrated sRGB", [3]float64{r[0] + 0.005, r[1], r[2]}, g, b, 2.2, 0)
	shifted, ok := ParseICC(shiftedRaw)
	if !ok {
		t.Fatal("ParseICC failed for subtly shifted sRGB")
	}
	if shifted.IsSRGB() {
		t.Fatal("expected subtly shifted profile (+0.005 rXYZ.X) not to be collapsed to sRGB")
	}
	if BuildColorTransform(shifted, nil).IsNoop() {
		t.Fatal("expected transform for subtly shifted sRGB profile not to be noop")
	}

	// Elevated bkpt Y=0.002 must also disable sRGB noop so BPC runs.
	bkptRaw := buildTestRGBICCWithBKPT("Elevated Black sRGB", r, g, b, 2.2, 0.002)
	bkptProf, ok := ParseICC(bkptRaw)
	if !ok {
		t.Fatal("ParseICC failed for elevated bkpt sRGB")
	}
	if bkptProf.IsSRGB() || bkptProf.BlackPointY < 0.0015 {
		t.Fatalf("expected bkpt profile non-sRGB with BlackPointY~0.002, got isSRGB=%v bkpt=%.5f", bkptProf.IsSRGB(), bkptProf.BlackPointY)
	}
	if BuildColorTransform(bkptProf, nil).IsNoop() {
		t.Fatal("expected transform for elevated bkpt profile not to be noop")
	}
}

func TestLUT3DTetrahedralAccuracyAndBPC(t *testing.T) {
	// Build a 3D mft1 Lab profile representing an elevated-black sRGB device (bkpt Y=0.004)
	// that encodes the neutral ramp cleanly across grid vertices.
	const grid = 2
	labProf := buildTestMFT1ICC("RGB ", "Lab ", 3, func(idx [4]int) [3]uint8 {
		r := float64(idx[0]) / float64(grid-1)
		g := float64(idx[1]) / float64(grid-1)
		b := float64(idx[2]) / float64(grid-1)
		lin := [3]float64{
			0.004 + 0.996*Linear(r),
			0.004 + 0.996*Linear(g),
			0.004 + 0.996*Linear(b),
		}
		xyz := srgbToXYZD50.mul(lin)
		fXYZ := func(t float64) float64 {
			if t > 0.008856 {
				return math.Cbrt(t)
			}
			return 7.787*t + 16.0/116.0
		}
		fx, fy, fz := fXYZ(xyz[0]/0.96422), fXYZ(xyz[1]/1.0), fXYZ(xyz[2]/0.82521)
		L := 116*fy - 16
		a := 500 * (fx - fy)
		bb := 200 * (fy - fz)
		enc := func(v, lo, hi float64) uint8 {
			return uint8(min(max(math.Round((v-lo)/(hi-lo)*255.0), 0), 255))
		}
		return [3]uint8{enc(L, 0, 100), enc(a, -128, 127), enc(bb, -128, 127)}
	})
	p, ok := ParseICC(labProf)
	if !ok || p.A2B0 == nil {
		t.Fatal("failed to parse Lab mft1 ICC")
	}
	if p.BlackPointY <= 0.0005 {
		t.Fatalf("expected dark neutral probe to detect elevated BlackPointY, got %.6f", p.BlackPointY)
	}
	xf := BuildColorTransform(p, nil)
	if xf.IsNoop() || xf.lut3D == nil {
		t.Fatal("expected 33^3 uint16 3D LUT transform")
	}
	if len(*xf.lut3D) != 33*33*33 {
		t.Fatalf("unexpected 3D LUT size: %d", len(*xf.lut3D))
	}
	img := image.NewRGBA(image.Rect(0, 0, 4, 1))
	img.SetRGBA(0, 0, color.RGBA{R: 0, G: 0, B: 0, A: 255})
	img.SetRGBA(1, 0, color.RGBA{R: 64, G: 64, B: 64, A: 255})
	img.SetRGBA(2, 0, color.RGBA{R: 128, G: 128, B: 128, A: 255})
	img.SetRGBA(3, 0, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	xf.TransformRGBA(img)
	black := img.RGBAAt(0, 0)
	if black.R > 3 || black.G > 3 || black.B > 3 {
		t.Fatalf("BPC failed to map elevated black point down to ~0: %+v", black)
	}
	prev := int(black.R)
	for x := 1; x < 4; x++ {
		c := img.RGBAAt(x, 0)
		if int(c.R) < prev {
			t.Fatalf("3D LUT neutral ramp non-monotonic at x=%d: %d < %d", x, c.R, prev)
		}
		if absInt(int(c.R)-int(c.G)) > 3 || absInt(int(c.G)-int(c.B)) > 3 {
			t.Fatalf("tetrahedral 3D LUT neutral drift at x=%d: %+v", x, c)
		}
		prev = int(c.R)
	}
}

func Test16BitMatrixTRCShadowPrecision(t *testing.T) {
	// Linear-gamma (1.0) wide-gamut profile keeps extreme 16-bit shadow steps distinct after sRGB conversion.
	rawICC := buildTestRGBICC(
		"Linear Adobe RGB Test",
		[3]float64{0.60974, 0.31111, 0.01947},
		[3]float64{0.20528, 0.62567, 0.06087},
		[3]float64{0.14919, 0.06322, 0.74457},
		1.0,
	)
	src := image.NewNRGBA64(image.Rect(0, 0, 6, 1))
	vals := []uint16{0, 100, 200, 300, 400, 500}
	for i, v := range vals {
		src.SetNRGBA64(i, 0, color.NRGBA64{R: v, G: v, B: v, A: 65535})
	}
	converted := ConvertImageToSRGB(src, rawICC)
	out, ok := converted.(*image.NRGBA64)
	if !ok {
		t.Fatalf("expected *image.NRGBA64 output, got %T", converted)
	}
	prev := out.NRGBA64At(0, 0).R
	for i := 1; i < len(vals); i++ {
		cur := out.NRGBA64At(i, 0).R
		if cur <= prev {
			t.Fatalf("16-bit shadow quantization collapsed at i=%d (in=%d): prev=%d cur=%d", i, vals[i], prev, cur)
		}
		prev = cur
	}
}

func TestPNGGammaChrmAndJPEGExifAdobeRGB(t *testing.T) {
	// 1. Minimal PNG with gAMA=100000 (file gamma 1.0 -> linear encoding brightens midtone 128 to ~188).
	writeChunk := func(buf *bytes.Buffer, typ string, payload []byte) {
		_ = binary.Write(buf, binary.BigEndian, uint32(len(payload)))
		buf.WriteString(typ)
		buf.Write(payload)
		_ = binary.Write(buf, binary.BigEndian, uint32(0)) // CRC unused by header scanner
	}
	var pngBuf bytes.Buffer
	pngBuf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	writeChunk(&pngBuf, "IHDR", make([]byte, 13))
	gama := make([]byte, 4)
	binary.BigEndian.PutUint32(gama, 100000)
	writeChunk(&pngBuf, "gAMA", gama)
	writeChunk(&pngBuf, "IDAT", []byte{0})
	p := FallbackProfileFromRawData(pngBuf.Bytes())
	if p == nil || p.IsSRGB() {
		t.Fatalf("expected non-sRGB fallback profile for PNG gAMA=1.0, got %+v", p)
	}
	pImg := image.NewRGBA(image.Rect(0, 0, 1, 1))
	pImg.SetRGBA(0, 0, color.RGBA{128, 128, 128, 255})
	BuildColorTransform(p, nil).TransformRGBA(pImg)
	if g := pImg.RGBAAt(0, 0).G; g < 180 || g > 196 {
		t.Fatalf("PNG gAMA=1.0 midtone 128 -> %d, want ~188", g)
	}

	// 2. Minimal JPEG with EXIF ColorSpace=0xFFFF + InteropIndex="R03\x00" (Adobe RGB 1998).
	buildEXIFJPEG := func(colorSpace uint16, interop string) []byte {
		tiff := make([]byte, 128)
		copy(tiff[0:2], "II")
		binary.LittleEndian.PutUint16(tiff[2:4], 0x2A)
		binary.LittleEndian.PutUint32(tiff[4:8], 8) // IFD0 at 8
		// IFD0: 1 entry (ExifIFD 0x8769 -> offset 26)
		binary.LittleEndian.PutUint16(tiff[8:10], 1)
		binary.LittleEndian.PutUint16(tiff[10:12], 0x8769)
		binary.LittleEndian.PutUint16(tiff[12:14], 4)
		binary.LittleEndian.PutUint32(tiff[14:18], 1)
		binary.LittleEndian.PutUint32(tiff[18:22], 26)
		// ExifIFD at 26: 2 entries (ColorSpace 0xA001, InteropIFD 0xA005 -> offset 56)
		binary.LittleEndian.PutUint16(tiff[26:28], 2)
		binary.LittleEndian.PutUint16(tiff[28:30], 0xA001)
		binary.LittleEndian.PutUint16(tiff[30:32], 3)
		binary.LittleEndian.PutUint32(tiff[32:36], 1)
		binary.LittleEndian.PutUint16(tiff[36:38], colorSpace)
		binary.LittleEndian.PutUint16(tiff[40:42], 0xA005)
		binary.LittleEndian.PutUint16(tiff[42:44], 4)
		binary.LittleEndian.PutUint32(tiff[44:48], 1)
		binary.LittleEndian.PutUint32(tiff[48:52], 56)
		// InteropIFD at 56: 1 entry (InteropIndex 0x0001 ASCII inline <=4 bytes)
		binary.LittleEndian.PutUint16(tiff[56:58], 1)
		binary.LittleEndian.PutUint16(tiff[58:60], 0x0001)
		binary.LittleEndian.PutUint16(tiff[60:62], 2)
		binary.LittleEndian.PutUint32(tiff[62:66], uint32(len(interop)))
		copy(tiff[66:66+len(interop)], interop)

		var jb bytes.Buffer
		jb.Write([]byte{0xFF, 0xD8})
		segLen := uint16(2 + 6 + len(tiff))
		jb.Write([]byte{0xFF, 0xE1, byte(segLen >> 8), byte(segLen)})
		jb.WriteString("Exif\x00\x00")
		jb.Write(tiff)
		jb.Write([]byte{0xFF, 0xD9})
		return jb.Bytes()
	}
	adobeJPG := buildEXIFJPEG(0xFFFF, "R03\x00")
	if !IsJPEGExifAdobeRGB(adobeJPG) {
		t.Fatal("expected IsJPEGExifAdobeRGB=true for ColorSpace=0xFFFF + InteropIndex=R03")
	}
	if fp := FallbackProfileFromRawData(adobeJPG); fp == nil || fp.Description != "Adobe RGB (EXIF)" {
		t.Fatalf("unexpected fallback profile for Adobe RGB JPEG: %+v", fp)
	}
	srgbJPG := buildEXIFJPEG(1, "R03\x00")
	if IsJPEGExifAdobeRGB(srgbJPG) {
		t.Fatal("expected IsJPEGExifAdobeRGB=false when ColorSpace=1 (sRGB)")
	}
}

func TestICCLUTPrecedenceAndSyntheticKeyAndNegativeGamut(t *testing.T) {
	// 1. A2B0 3D LUT must take precedence over HasMatrix when both exist on an RGB profile.
	// Build a minimal 2x2x2 CLUT that maps input (1,0,0) -> D50 XYZ of green, while HasMatrix has identity sRGB.
	clut := make([]float64, 2*2*2*3)
	greenXYZ := srgbToXYZD50.mul([3]float64{0, 1, 0})
	for r := 0; r < 2; r++ {
		for g := 0; g < 2; g++ {
			for b := 0; b < 2; b++ {
				idx := ((r*2+g)*2 + b) * 3
				var xyz [3]float64
				if r == 1 && g == 0 && b == 0 {
					xyz = greenXYZ
				} else {
					xyz = srgbToXYZD50.mul([3]float64{float64(r), float64(g), float64(b)})
				}
				clut[idx+0] = clamp01F(xyz[0] / iccXYZMax)
				clut[idx+1] = clamp01F(xyz[1] / iccXYZMax)
				clut[idx+2] = clamp01F(xyz[2] / iccXYZMax)
			}
		}
	}
	dualProf := &ICCProfile{
		Description: "Dual Matrix+A2B0",
		ColorSpace:  "RGB ",
		PCS:         "XYZ ",
		HasMatrix:   true,
		ToXYZD50:    srgbToXYZD50,
		FromXYZD50:  xyzD50ToSRGB,
		InLUT:       [3][256]float64{srgbDecodeLUT, srgbDecodeLUT, srgbDecodeLUT},
		OutLUT:      [3][4097]uint8{srgbEncodeLUT, srgbEncodeLUT, srgbEncodeLUT},
		OutLUT16:    [3][4097]float64{srgbEncode16LUT, srgbEncode16LUT, srgbEncode16LUT},
		A2B0: &ICCLUT{
			InCh:    3,
			OutCh:   3,
			GridPts: [4]int{2, 2, 2, 0},
			CLUT:    clut,
		},
	}
	xf := BuildColorTransform(dualProf, nil)
	if xf.IsNoop() || xf.lut3D == nil {
		t.Fatal("expected A2B0 3D LUT transform to take precedence over HasMatrix")
	}
	r8, g8, b8 := xf.evalPixel(255, 0, 0)
	if g8 < 220 || r8 > 40 || b8 > 40 {
		t.Fatalf("A2B0 precedence failed: (255,0,0) -> (%d,%d,%d), want green", r8, g8, b8)
	}

	// 2. Two distinct synthetic profiles with identical Description must NOT collide in profileTransformKey.
	pA := &ICCProfile{Description: "PNG gAMA/cHRM", ColorSpace: "RGB ", PCS: "XYZ ", HasMatrix: true, ToXYZD50: srgbToXYZD50, FromXYZD50: xyzD50ToSRGB}
	pB := &ICCProfile{Description: "PNG gAMA/cHRM", ColorSpace: "RGB ", PCS: "XYZ ", HasMatrix: true, ToXYZD50: AdobeRGBProfile().ToXYZD50, FromXYZD50: AdobeRGBProfile().FromXYZD50}
	kA, _ := profileTransformKey(pA)
	kB, _ := profileTransformKey(pB)
	if kA == kB {
		t.Fatalf("distinct synthetic profiles collided on key %v", kA)
	}

	// 3. Exact D65 Display P3 -> sRGB matrix row sums must equal 1.000000 (zero white-point drift).
	for row := 0; row < 3; row++ {
		sum := p3ToSRGB[row][0] + p3ToSRGB[row][1] + p3ToSRGB[row][2]
		if math.Abs(sum-1.0) > 1e-6 {
			t.Fatalf("p3ToSRGB row %d sum = %.8f, want 1.0", row, sum)
		}
	}

	// 4. Smooth negative-gamut chroma compression preserves exact luminance while eliminating <0 channels.
	cr, cg, cb := compressNegativeGamutRGB(1.22494018, -0.04205695, -0.01963755)
	if cr < 0 || cg < 0 || cb < 0 {
		t.Fatalf("expected non-negative compressed RGB, got (%v,%v,%v)", cr, cg, cb)
	}
	origY := 0.2126*1.22494018 + 0.7152*(-0.04205695) + 0.0722*(-0.01963755)
	compY := 0.2126*float64(cr) + 0.7152*float64(cg) + 0.0722*float64(cb)
	if math.Abs(origY-compY) > 1e-4 {
		t.Fatalf("negative-gamut compression shifted luminance: orig=%.5f comp=%.5f", origY, compY)
	}

	// 5. Convert16BitToDisplayRGBA applies 16-bit ICC + 4x4 Bayer dithering on smooth gradients.
	src16 := image.NewNRGBA64(image.Rect(0, 0, 16, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 16; x++ {
			// Mid-step between 8-bit levels (100.5/255) so 4x4 Bayer produces a mix of 100 and 101.
			src16.SetNRGBA64(x, y, color.NRGBA64{R: 25828, G: 25828, B: 25828, A: 65535})
		}
	}
	disp := Convert16BitToDisplayRGBA(src16, nil, nil)
	loCnt, hiCnt := 0, 0
	for y := 0; y < 4; y++ {
		for x := 0; x < 16; x++ {
			v := disp.RGBAAt(x, y).R
			if v == 100 {
				loCnt++
			} else if v == 101 {
				hiCnt++
			}
		}
	}
	if loCnt == 0 || hiCnt == 0 {
		t.Fatalf("expected Bayer dithering mix of 100 and 101, got lo=%d hi=%d", loCnt, hiCnt)
	}
}
