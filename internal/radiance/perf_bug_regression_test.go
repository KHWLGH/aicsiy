package radiance

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"math"
	"testing"
)

func TestICCTransformAccuracyVsSqrt(t *testing.T) {
	profiles := []struct {
		name  string
		r, g, b [3]float64
		gamma float64
	}{
		{"Display P3", [3]float64{0.51512, 0.24120, -0.00105}, [3]float64{0.29198, 0.69225, 0.04189}, [3]float64{0.15710, 0.06657, 0.78407}, 2.2},
		{"Adobe RGB", [3]float64{0.60974, 0.31111, 0.01947}, [3]float64{0.20528, 0.62567, 0.06087}, [3]float64{0.14919, 0.06322, 0.74457}, 2.1992},
		{"ProPhoto", [3]float64{0.79767, 0.28804, 0.00000}, [3]float64{0.13519, 0.71187, 0.00000}, [3]float64{0.03135, 0.00009, 0.82521}, 1.8},
		{"Gamma 2.2", [3]float64{0.43607, 0.22250, 0.01393}, [3]float64{0.38506, 0.71689, 0.09710}, [3]float64{0.14307, 0.06062, 0.71417}, 2.2},
	}

	for _, tc := range profiles {
		raw := buildTestRGBICC(tc.name, tc.r, tc.g, tc.b, tc.gamma)
		p, ok := ParseICC(raw)
		if !ok {
			t.Fatalf("ParseICC failed for %s", tc.name)
		}
		xf := BuildColorTransform(p, nil)
		if xf.IsNoop() {
			continue
		}
		img := image.NewRGBA(image.Rect(0, 0, 256, 16))
		orig := image.NewRGBA(image.Rect(0, 0, 256, 16))
		for y := 0; y < 16; y++ {
			for x := 0; x < 256; x++ {
				c := color.RGBA{R: uint8(x), G: uint8((x*3 + y*17) & 255), B: uint8((255 - x + y*9) & 255), A: 255}
				img.SetRGBA(x, y, c)
				orig.SetRGBA(x, y, c)
			}
		}
		xf.TransformRGBA(img)
		maxDiff := 0
		for y := 0; y < 16; y++ {
			for x := 0; x < 256; x++ {
				src := orig.RGBAAt(x, y)
				got := img.RGBAAt(x, y)
				wr, wg, wb := xf.evalPixel(src.R, src.G, src.B) // exact math.Sqrt reference
				for _, d := range []int{absInt(int(got.R) - int(wr)), absInt(int(got.G) - int(wg)), absInt(int(got.B) - int(wb))} {
					if d > maxDiff {
						maxDiff = d
					}
				}
			}
		}
		if maxDiff > 1 {
			t.Fatalf("%s: 2-tier LUT max diff %d > 1 vs exact math.Sqrt", tc.name, maxDiff)
		}
	}
}

func buildTestCMYKICC() []byte {
	// Minimal ICC v2 CMYK->XYZ A2B0 mft1 profile with 2x2x2x2 grid.
	var lut bytes.Buffer
	lut.WriteString("mft1")
	lut.Write([]byte{0, 0, 0, 0})
	lut.Write([]byte{4, 3, 2, 0}) // inCh=4, outCh=3, grid=2
	// Identity 3x3 s15Fixed16 matrix
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			v := int32(0)
			if r == c {
				v = 65536
			}
			_ = binary.Write(&lut, binary.BigEndian, v)
		}
	}
	// 4 linear input curves (256B each)
	for c := 0; c < 4; c++ {
		for i := 0; i < 256; i++ {
			lut.WriteByte(byte(i))
		}
	}
	// 16 * 3 CLUT entries mapping CMYK -> neutral inverted gray XYZ
	for c0 := 0; c0 < 2; c0++ {
		for c1 := 0; c1 < 2; c1++ {
			for c2 := 0; c2 < 2; c2++ {
				for c3 := 0; c3 < 2; c3++ {
					inv := func(v int) float64 { return (1 - float64(v)) * (1 - float64(c3)) }
					r := uint8(math.Round(inv(c0) * 127))
					g := uint8(math.Round(inv(c1) * 127))
					b := uint8(math.Round(inv(c2) * 127))
					lut.Write([]byte{r, g, b})
				}
			}
		}
	}
	// 3 linear output curves (256B each)
	for c := 0; c < 3; c++ {
		for i := 0; i < 256; i++ {
			lut.WriteByte(byte(i))
		}
	}

	hdr := make([]byte, 128)
	copy(hdr[16:20], "CMYK")
	copy(hdr[20:24], "XYZ ")
	copy(hdr[36:40], "acsp")
	var out bytes.Buffer
	out.Write(hdr)
	_ = binary.Write(&out, binary.BigEndian, uint32(1))
	out.WriteString("A2B0")
	_ = binary.Write(&out, binary.BigEndian, uint32(128+4+12))
	_ = binary.Write(&out, binary.BigEndian, uint32(lut.Len()))
	out.Write(lut.Bytes())
	raw := out.Bytes()
	binary.BigEndian.PutUint32(raw[0:4], uint32(len(raw)))
	return wrapTestWebPICC(raw)
}

func wrapTestWebPICC(icc []byte) []byte {
	pad := len(icc) & 1
	out := make([]byte, 20+len(icc)+pad)
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(12+len(icc)+pad))
	copy(out[8:12], "WEBP")
	copy(out[12:16], "ICCP")
	binary.LittleEndian.PutUint32(out[16:20], uint32(len(icc)))
	copy(out[20:], icc)
	return out
}

func TestApplyCMYKICCSubImageBounds(t *testing.T) {
	prevCM := ColorManagementEnabled()
	SetColorManagementEnabled(true)
	defer SetColorManagementEnabled(prevCM)

	full := image.NewCMYK(image.Rect(0, 0, 10, 10))
	for y := 0; y < 10; y++ {
		for x := 0; x < 10; x++ {
			full.SetCMYK(x, y, color.CMYK{C: 255, M: 255, Y: 255, K: 255})
		}
	}
	// Sub-image rectangle at (4,4)-(8,8) is pure white (0,0,0,0).
	for y := 4; y < 8; y++ {
		for x := 4; x < 8; x++ {
			full.SetCMYK(x, y, color.CMYK{C: 0, M: 0, Y: 0, K: 0})
		}
	}
	sub := full.SubImage(image.Rect(4, 4, 8, 8)).(*image.CMYK)
	webp := buildTestCMYKICC()
	rgba, _ := ApplyCMYKICC(sub, webp)
	if rgba == nil {
		t.Fatal("ApplyCMYKICC returned nil")
	}
	c := rgba.RGBAAt(1, 1)
	if c.R < 200 || c.G < 200 || c.B < 200 {
		t.Fatalf("ApplyCMYKICC ignored SubImage Bounds().Min offset, got %+v", c)
	}
}

func TestConvertSDRCICPToSRGBPreservesStraightAlpha(t *testing.T) {
	prevCM := ColorManagementEnabled()
	prevDisp := DisplayICCProfile()
	SetColorManagementEnabled(true)
	// Set a deliberately different non-sRGB display ICC (ProPhoto) to prove ConvertSDRCICPToSRGB targets sRGB.
	proPhoto := buildTestRGBICC(
		"ProPhoto",
		[3]float64{0.79767, 0.28804, 0.00000},
		[3]float64{0.13519, 0.71187, 0.00000},
		[3]float64{0.03135, 0.00009, 0.82521},
		1.8,
	)
	SetDisplayICCProfile(proPhoto)
	defer func() {
		SetColorManagementEnabled(prevCM)
		if prevDisp != nil {
			SetDisplayICCProfile(prevDisp.Raw)
		} else {
			SetDisplayICCProfile(nil)
		}
	}()

	p3Img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	p3Img.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 0, B: 0, A: 128})
	refImg := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	refImg.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 0, B: 0, A: 128})

	if _, changed := ConvertSDRCICPToSRGB(p3Img, 12, 13); !changed {
		t.Fatal("expected Display P3 -> sRGB conversion")
	}
	got := p3Img.NRGBAAt(0, 0)
	if got.A != 128 || got.R < 250 {
		t.Fatalf("expected straight alpha=128 and pure red mapped to sRGB, got %+v", got)
	}
	// Compare against sRGB-target transform (display profile temporarily nil).
	SetDisplayICCProfile(nil)
	ApplyNRGBASDRCICP(refImg, 12, 13)
	want := refImg.NRGBAAt(0, 0)
	if absInt(int(got.R)-int(want.R)) > 1 || absInt(int(got.G)-int(want.G)) > 1 || absInt(int(got.B)-int(want.B)) > 1 {
		t.Fatalf("ConvertSDRCICPToSRGB leaked display ICC: got=%+v want=%+v", got, want)
	}
}
