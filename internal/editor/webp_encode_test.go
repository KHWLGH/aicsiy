package editor

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"testing"

	"aicsiy/internal/radiance"
	"golang.org/x/image/webp"
)

func computeRGBPSNR(a, b *image.NRGBA) float64 {
	w, h := a.Bounds().Dx(), a.Bounds().Dy()
	var mse float64
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			ca := a.NRGBAAt(x, y)
			cb := b.NRGBAAt(x, y)
			dr := float64(ca.R) - float64(cb.R)
			dg := float64(ca.G) - float64(cb.G)
			db := float64(ca.B) - float64(cb.B)
			mse += dr*dr + dg*dg + db*db
		}
	}
	mse /= float64(w * h * 3)
	if mse == 0 {
		return 99.9
	}
	return 10.0 * math.Log10((255.0*255.0)/mse)
}

func makeRichPhotoLikeImage(w, h int, withAlpha bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		fy := float64(y) / float64(max(h-1, 1))
		for x := 0; x < w; x++ {
			fx := float64(x) / float64(max(w-1, 1))
			// Smooth sky/sunset gradient + soft sinusoidal hills + crisp geometric building block
			r := 40 + 180*fx + 25*math.Sin(fx*10+fy*4)
			g := 60 + 140*fy + 20*math.Cos(fx*8-fy*6)
			b := 210 - 130*fy + 25*math.Sin((fx+fy)*12)
			if x >= w/3 && x < 2*w/3 && y >= h/3 && y < 2*h/3 {
				// Crisp high-contrast detail block (exercises I4x4 directional modes)
				if ((x/4)+(y/4))%2 == 0 {
					r, g, b = 235, 220, 195
				} else {
					r, g, b = 45, 55, 75
				}
			}
			a := uint8(255)
			if withAlpha {
				dx := fx - 0.5
				dy := fy - 0.5
				dist := math.Sqrt(dx*dx + dy*dy)
				if dist > 0.45 {
					a = 0
				} else if dist > 0.30 {
					a = uint8(clamp01((0.45-dist)/0.15)*255 + 0.5)
				}
			}
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(clampF(r, 0, 255)),
				G: uint8(clampF(g, 0, 255)),
				B: uint8(clampF(b, 0, 255)),
				A: a,
			})
		}
	}
	return img
}

func TestEncodeWebPLossyRoundtripSizesPSNRAndAlpha(t *testing.T) {
	sizes := []struct {
		name      string
		w, h      int
		withAlpha bool
		minPSNR   float64
	}{
		{"odd_37x29_opaque", 37, 29, false, 30.0},
		{"medium_128x96_opaque", 128, 96, false, 34.0},
		{"large_256x256_opaque", 256, 256, false, 35.0},
		{"odd_53x41_alpha", 53, 41, true, 30.0},
		{"medium_128x96_alpha", 128, 96, true, 33.0},
		{"tiny_1x1_opaque", 1, 1, false, 28.0},
	}

	for _, tc := range sizes {
		t.Run(tc.name, func(t *testing.T) {
			src := makeRichPhotoLikeImage(tc.w, tc.h, tc.withAlpha)
			lossy, err := EncodeWebPLossy(src, 88)
			if err != nil {
				t.Fatalf("EncodeWebPLossy failed: %v", err)
			}
			dec, err := webp.Decode(bytes.NewReader(lossy))
			if err != nil {
				t.Fatalf("webp.Decode failed: %v", err)
			}
			got := toNRGBA(dec)
			if got.Bounds() != src.Bounds() {
				t.Fatalf("bounds mismatch: got %v want %v", got.Bounds(), src.Bounds())
			}

			psnr := computeRGBPSNR(src, got)
			if psnr < tc.minPSNR {
				t.Fatalf("PSNR too low at q=88: got %.2f dB, want >= %.2f dB", psnr, tc.minPSNR)
			}

			if tc.withAlpha {
				if _, ok := dec.(*image.NYCbCrA); !ok {
					t.Fatalf("expected *image.NYCbCrA for alpha lossy WebP, got %T", dec)
				}
				// Alpha channel in ALPH chunk must be 100% lossless!
				for y := 0; y < tc.h; y++ {
					for x := 0; x < tc.w; x++ {
						if got.NRGBAAt(x, y).A != src.NRGBAAt(x, y).A {
							t.Fatalf("alpha mismatch at (%d,%d): got %d want %d", x, y, got.NRGBAAt(x, y).A, src.NRGBAAt(x, y).A)
						}
					}
				}
			} else {
				if _, ok := dec.(*image.YCbCr); !ok {
					t.Fatalf("expected *image.YCbCr for opaque lossy WebP, got %T", dec)
				}
			}
		})
	}
}

func TestEncodeWebPLossyCompressionAndQualityScaling(t *testing.T) {
	// Textured 256x256 photo-like image: lossy WebP must be dramatically smaller than lossless VP8L
	// and scale cleanly with quality (q=30 < q=75 < q=92 in size, and PSNR increases with quality).
	src := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			// Continuous smooth gradient + subtle pseudo-noise texture (photographic entropy)
			n := int(((x*73856093 ^ y*19349663) >> 12) & 15)
			r := clampInt(30+x*180/256+n, 0, 255)
			g := clampInt(40+y*170/256+n/2, 0, 255)
			b := clampInt(200-(x+y)*120/512+n, 0, 255)
			src.SetNRGBA(x, y, color.NRGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 255})
		}
	}

	lossless, err := EncodeWebPLossless(src)
	if err != nil {
		t.Fatalf("EncodeWebPLossless failed: %v", err)
	}
	q30, err := EncodeWebPLossy(src, 30)
	if err != nil {
		t.Fatalf("EncodeWebPLossy(30) failed: %v", err)
	}
	q75, err := EncodeWebPLossy(src, 75)
	if err != nil {
		t.Fatalf("EncodeWebPLossy(75) failed: %v", err)
	}
	q90, err := EncodeWebPLossy(src, 90)
	if err != nil {
		t.Fatalf("EncodeWebPLossy(90) failed: %v", err)
	}

	if !(len(q30) < len(q75) && len(q75) < len(q90)) {
		t.Fatalf("expected size monotonic with quality: q30=%d q75=%d q90=%d", len(q30), len(q75), len(q90))
	}
	if len(q75) >= len(lossless)/2 {
		t.Fatalf("expected lossy q=75 (%d bytes) to be < 50%% of lossless VP8L (%d bytes)", len(q75), len(lossless))
	}

	dec30, err := webp.Decode(bytes.NewReader(q30))
	if err != nil {
		t.Fatalf("decode q30 failed: %v", err)
	}
	dec90, err := webp.Decode(bytes.NewReader(q90))
	if err != nil {
		t.Fatalf("decode q90 failed: %v", err)
	}
	psnr30 := computeRGBPSNR(src, toNRGBA(dec30))
	psnr90 := computeRGBPSNR(src, toNRGBA(dec90))
	if psnr90 <= psnr30 || psnr90 < 36.0 {
		t.Fatalf("unexpected PSNR scaling: q30=%.2f dB q90=%.2f dB (want q90 > q30 and >= 36 dB)", psnr30, psnr90)
	}
}

func TestEncodeWithOptionsWebPLossyLosslessAndMetadataRoundtrip(t *testing.T) {
	p3ICC := radiance.DisplayP3ICCBytes()
	meta := SourceMetadata{
		EXIF: makeRichTestEXIF("Leica", 200, 6, 64, 48, 0),
		XMP:  []byte(`<x:xmpmeta><rdf:Description tiff:Orientation="6">webp-meta</rdf:Description></x:xmpmeta>`),
		ICC:  p3ICC,
	}

	// 1. Quality == 100 -> bit-exact lossless VP8L
	srcAlpha := makeRichPhotoLikeImage(64, 48, true)
	losslessOut, err := EncodeWithOptions(srcAlpha, ".webp", ExportOptions{
		Quality:          100,
		PreserveMetadata: true,
		Metadata:         meta,
	})
	if err != nil {
		t.Fatalf("EncodeWithOptions(q=100) failed: %v", err)
	}
	if !bytes.Contains(losslessOut, []byte("VP8L")) {
		t.Fatal("expected Quality=100 WebP to emit VP8L chunk")
	}
	decLL, err := webp.Decode(bytes.NewReader(losslessOut))
	if err != nil {
		t.Fatalf("decode lossless WebP failed: %v", err)
	}
	assertImagesPixelEqual(t, "webp_q100_lossless", decLL, srcAlpha)

	// 2. Lossless: true with Quality=80 -> still lossless VP8L
	forcedLL, err := EncodeWithOptions(srcAlpha, ".webp", ExportOptions{
		Quality:  80,
		Lossless: true,
	})
	if err != nil {
		t.Fatalf("EncodeWithOptions(Lossless=true) failed: %v", err)
	}
	if !bytes.Contains(forcedLL, []byte("VP8L")) {
		t.Fatal("expected Lossless=true WebP to emit VP8L chunk")
	}

	// 3. Quality=40 (1..99 respected even below 60!) + Metadata on BOTH opaque and transparent images
	for _, withAlpha := range []bool{false, true} {
		name := "opaque"
		if withAlpha {
			name = "alpha"
		}
		t.Run(name, func(t *testing.T) {
			src := makeRichPhotoLikeImage(64, 48, withAlpha)
			out85, err := EncodeWithOptions(src, ".webp", ExportOptions{
				Quality:          85,
				PreserveMetadata: true,
				Metadata:         meta,
			})
			if err != nil {
				t.Fatalf("EncodeWithOptions(%s, q=85) failed: %v", name, err)
			}
			if !bytes.Contains(out85, []byte("VP8 ")) {
				t.Fatalf("expected lossy WebP (%s) to contain VP8 chunk", name)
			}
			if withAlpha && !bytes.Contains(out85, []byte("ALPH")) {
				t.Fatalf("expected transparent lossy WebP to contain ALPH chunk")
			}
			dec, err := webp.Decode(bytes.NewReader(out85))
			if err != nil {
				t.Fatalf("webp.Decode(%s with metadata) failed: %v", name, err)
			}
			got := toNRGBA(dec)
			if psnr := computeRGBPSNR(src, got); psnr < 32.0 {
				t.Fatalf("%s lossy WebP PSNR too low: %.2f dB", name, psnr)
			}
			if withAlpha {
				for y := 0; y < 48; y++ {
					for x := 0; x < 64; x++ {
						if got.NRGBAAt(x, y).A != src.NRGBAAt(x, y).A {
							t.Fatalf("alpha lost after metadata injection at (%d,%d)", x, y)
						}
					}
				}
			}

			gotMeta := ExtractMetadata(out85)
			if len(gotMeta.EXIF) == 0 || readTIFFOrientationQuick(gotMeta.EXIF) != 1 {
				t.Fatalf("%s EXIF missing or orientation not 1: len=%d orient=%d", name, len(gotMeta.EXIF), readTIFFOrientationQuick(gotMeta.EXIF))
			}
			if !bytes.Equal(gotMeta.ICC, p3ICC) {
				t.Fatalf("%s ICC mismatch: got %d want %d", name, len(gotMeta.ICC), len(p3ICC))
			}
			if !bytes.Contains(gotMeta.XMP, []byte("webp-meta")) || !bytes.Contains(gotMeta.XMP, []byte(`tiff:Orientation="1"`)) {
				t.Fatalf("%s XMP mismatch: %q", name, gotMeta.XMP)
			}

			// Verify Quality=40 produces smaller output than Quality=85 (1..59 respected for WebP!)
			out40, err := EncodeWithOptions(src, ".webp", ExportOptions{Quality: 40})
			if err != nil {
				t.Fatalf("EncodeWithOptions(%s, q=40) failed: %v", name, err)
			}
			out85NoMeta, _ := EncodeWithOptions(src, ".webp", ExportOptions{Quality: 85})
			if len(out40) >= len(out85NoMeta) {
				t.Fatalf("%s expected q=40 (%d) < q=85 (%d)", name, len(out40), len(out85NoMeta))
			}
		})
	}
}
