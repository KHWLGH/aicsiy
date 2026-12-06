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
}
