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
