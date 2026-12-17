//go:build windows

package decoder

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"golang.org/x/image/tiff"
)

func TestWICFlipRotatorParityAll8Orientations(t *testing.T) {
	// Asymmetric non-square pattern with unique corner & gradient colors so any transpose/flip error fails immediately.
	const w, h = 48, 32
	src := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r := uint8(x * 5)
			g := uint8(y * 7)
			b := uint8((x*3 + y*11) & 255)
			src.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	// Distinct 4x4 corner blocks.
	fillCorner := func(x0, y0 int, c color.RGBA) {
		for dy := 0; dy < 4; dy++ {
			for dx := 0; dx < 4; dx++ {
				src.SetRGBA(x0+dx, y0+dy, c)
			}
		}
	}
	fillCorner(0, 0, color.RGBA{255, 0, 0, 255})
	fillCorner(w-4, 0, color.RGBA{0, 255, 0, 255})
	fillCorner(0, h-4, color.RGBA{0, 0, 255, 255})
	fillCorner(w-4, h-4, color.RGBA{255, 255, 0, 255})

	// 1. Lossless PNG with semi-transparent alpha (32bpp WIC path): must be 100% bit-exact for all 8 orientations!
	srcAlpha := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := src.RGBAAt(x, y)
			a := uint8(255)
			if (x+y)%5 == 0 {
				a = uint8(64 + (x*3+y*5)%190)
			} else if x == 1 && y == 1 {
				a = 0
			}
			srcAlpha.SetNRGBA(x, y, color.NRGBA{R: c.R, G: c.G, B: c.B, A: a})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, srcAlpha); err != nil {
		t.Fatal(err)
	}
	pngData := pngBuf.Bytes()

	for o := 1; o <= 8; o++ {
		got, _, _, origW, origH, oriented := decodeFastNativeRGBACappedOriented(pngData, FormatPNG, o)
		if got == nil {
			t.Fatalf("PNG WIC decode returned nil for orientation %d", o)
		}
		if o > 1 && !oriented {
			t.Fatalf("PNG orientation %d was not fused by WIC oriented strip path", o)
		}
		want := orientToRGBA(srcAlpha, o)
		if origW != want.Rect.Dx() || origH != want.Rect.Dy() {
			t.Fatalf("PNG o=%d origDims=%dx%d want %dx%d", o, origW, origH, want.Rect.Dx(), want.Rect.Dy())
		}
		if got.Rect != want.Rect {
			t.Fatalf("PNG o=%d rect=%v want %v", o, got.Rect, want.Rect)
		}
		for y := 0; y < want.Rect.Dy(); y++ {
			for x := 0; x < want.Rect.Dx(); x++ {
				if gpx, wpx := got.RGBAAt(x, y), want.RGBAAt(x, y); gpx != wpx {
					t.Fatalf("PNG32 WIC orient mismatch o=%d at (%d,%d): got %+v want %+v", o, x, y, gpx, wpx)
				}
			}
		}
	}

	// 2. JPEG (24bppBGR strip WIC path): compare WIC-rotated against WIC-unrotated + orientToRGBA.
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, src, &jpeg.Options{Quality: 98}); err != nil {
		t.Fatal(err)
	}
	jpgData := jpgBuf.Bytes()
	baseJPG, _, _, _, _, _ := decodeFastNativeRGBACappedOriented(jpgData, FormatJPEG, 1)
	if baseJPG == nil {
		t.Fatal("JPEG baseline WIC decode returned nil")
	}
	for o := 2; o <= 8; o++ {
		got, _, _, origW, origH, oriented := decodeFastNativeRGBACappedOriented(jpgData, FormatJPEG, o)
		if got == nil || !oriented {
			t.Fatalf("JPEG WIC orientation %d failed: got=%v oriented=%v", o, got != nil, oriented)
		}
		want := orientToRGBA(baseJPG, o)
		if origW != want.Rect.Dx() || origH != want.Rect.Dy() || got.Rect != want.Rect {
			t.Fatalf("JPEG o=%d dims mismatch: got=%v orig=%dx%d want=%v", o, got.Rect, origW, origH, want.Rect)
		}
		for y := 0; y < want.Rect.Dy(); y++ {
			for x := 0; x < want.Rect.Dx(); x++ {
				if gpx, wpx := got.RGBAAt(x, y), want.RGBAAt(x, y); gpx != wpx {
					t.Fatalf("JPEG WIC FlipRotator mismatch o=%d at (%d,%d): got %+v want %+v", o, x, y, gpx, wpx)
				}
			}
		}
	}

	// 3. TIFF page WIC FlipRotator parity.
	var tifBuf bytes.Buffer
	if err := tiff.Encode(&tifBuf, src, nil); err != nil {
		t.Fatal(err)
	}
	tifData := tifBuf.Bytes()
	for o := 2; o <= 8; o++ {
		got, _, _, _, origW, origH, oriented := decodeFastNativePageRGBAOriented(tifData, 0, o)
		if got == nil || !oriented {
			t.Fatalf("TIFF WIC orientation %d failed: got=%v oriented=%v", o, got != nil, oriented)
		}
		want := orientToRGBA(src, o)
		if origW != want.Rect.Dx() || origH != want.Rect.Dy() || got.Rect != want.Rect {
			t.Fatalf("TIFF o=%d dims mismatch", o)
		}
		for y := 0; y < want.Rect.Dy(); y++ {
			for x := 0; x < want.Rect.Dx(); x++ {
				if gpx, wpx := got.RGBAAt(x, y), want.RGBAAt(x, y); gpx != wpx {
					t.Fatalf("TIFF WIC FlipRotator mismatch o=%d at (%d,%d): got %+v want %+v", o, x, y, gpx, wpx)
				}
			}
		}
	}

	// 4. Multi-strip non-multiple-of-32 JPEG (611x541 > 256 stripRows) verifying exact strip + tile boundary parity!
	const mw, mh = 611, 541
	big := image.NewRGBA(image.Rect(0, 0, mw, mh))
	for y := 0; y < mh; y++ {
		for x := 0; x < mw; x++ {
			big.SetRGBA(x, y, color.RGBA{
				R: uint8((x*7 + y*3) & 255),
				G: uint8((x*11 + y*5) & 255),
				B: uint8((x*13 + y*17) & 255),
				A: 255,
			})
		}
	}
	var bigJpg bytes.Buffer
	if err := jpeg.Encode(&bigJpg, big, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatal(err)
	}
	bigJpgData := bigJpg.Bytes()
	baseBig, _, _, _, _, _ := decodeFastNativeRGBACappedOriented(bigJpgData, FormatJPEG, 1)
	if baseBig == nil {
		t.Fatal("multi-strip JPEG baseline decode returned nil")
	}
	for o := 2; o <= 8; o++ {
		got, _, _, origW, origH, oriented := decodeFastNativeRGBACappedOriented(bigJpgData, FormatJPEG, o)
		if got == nil || !oriented {
			t.Fatalf("multi-strip JPEG o=%d failed: got=%v oriented=%v", o, got != nil, oriented)
		}
		want := orientToRGBA(baseBig, o)
		if origW != want.Rect.Dx() || origH != want.Rect.Dy() || got.Rect != want.Rect {
			t.Fatalf("multi-strip JPEG o=%d dims mismatch: got=%v orig=%dx%d want=%v", o, got.Rect, origW, origH, want.Rect)
		}
		if !bytes.Equal(got.Pix, want.Pix) {
			t.Fatalf("multi-strip JPEG o=%d pixel mismatch vs orientToRGBA", o)
		}
	}

	// 5. Grayscale JPEG (8bppGray -> IWICFormatConverter -> copyWIC32StripsOriented path).
	graySrc := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			graySrc.SetGray(x, y, color.Gray{Y: uint8((x*5 + y*11) & 255)})
		}
	}
	var grayBuf bytes.Buffer
	if err := jpeg.Encode(&grayBuf, graySrc, &jpeg.Options{Quality: 98}); err != nil {
		t.Fatal(err)
	}
	grayData := grayBuf.Bytes()
	baseGray, _, _, _, _, _ := decodeFastNativeRGBACappedOriented(grayData, FormatJPEG, 1)
	if baseGray == nil {
		t.Fatal("Grayscale JPEG baseline decode returned nil")
	}
	for o := 2; o <= 8; o++ {
		got, _, _, origW, origH, oriented := decodeFastNativeRGBACappedOriented(grayData, FormatJPEG, o)
		if got == nil || !oriented {
			t.Fatalf("Grayscale JPEG o=%d failed: got=%v oriented=%v", o, got != nil, oriented)
		}
		want := orientToRGBA(baseGray, o)
		if origW != want.Rect.Dx() || origH != want.Rect.Dy() || got.Rect != want.Rect {
			t.Fatalf("Grayscale JPEG o=%d dims mismatch", o)
		}
		if !bytes.Equal(got.Pix, want.Pix) {
			t.Fatalf("Grayscale JPEG o=%d pixel mismatch vs orientToRGBA", o)
		}
	}
}

func BenchmarkWICOrientDecode(b *testing.B) {
	// 24MP (6000x4000) RGB JPEG, 12MP (4000x3000) Grayscale JPEG, 12MP 32bpp PNG, 12MP TIFF.
	makeGradRGBA := func(w, h int) *image.RGBA {
		im := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			row := im.Pix[y*im.Stride : y*im.Stride+w*4]
			for x := 0; x < w; x++ {
				o := x * 4
				row[o+0] = byte((x + y) & 255)
				row[o+1] = byte((x*3 + y) & 255)
				row[o+2] = byte((x + y*5) & 255)
				row[o+3] = 255
			}
		}
		return im
	}
	makeGradGray := func(w, h int) *image.Gray {
		im := image.NewGray(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			row := im.Pix[y*im.Stride : y*im.Stride+w]
			for x := 0; x < w; x++ {
				row[x] = byte((x*3 + y*5) & 255)
			}
		}
		return im
	}

	var jpg24 bytes.Buffer
	if err := jpeg.Encode(&jpg24, makeGradRGBA(6000, 4000), &jpeg.Options{Quality: 90}); err != nil {
		b.Fatal(err)
	}
	jpg24Bytes := jpg24.Bytes()

	var gray12 bytes.Buffer
	if err := jpeg.Encode(&gray12, makeGradGray(4000, 3000), &jpeg.Options{Quality: 90}); err != nil {
		b.Fatal(err)
	}
	gray12Bytes := gray12.Bytes()

	im12 := makeGradRGBA(4000, 3000)
	im12Alpha := image.NewNRGBA(image.Rect(0, 0, 4000, 3000))
	for y := 0; y < 3000; y++ {
		srow := im12.Pix[y*im12.Stride : y*im12.Stride+4000*4]
		drow := im12Alpha.Pix[y*im12Alpha.Stride : y*im12Alpha.Stride+4000*4]
		copy(drow, srow)
		drow[3] = 200
	}
	var png12 bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&png12, im12Alpha); err != nil {
		b.Fatal(err)
	}
	png12Bytes := png12.Bytes()

	var tif12 bytes.Buffer
	if err := tiff.Encode(&tif12, im12, nil); err != nil {
		b.Fatal(err)
	}
	tif12Bytes := tif12.Bytes()

	for _, tc := range []struct {
		name   string
		data   []byte
		format Format
		orient int
		page   bool
	}{
		{"JPEG24MP_o1", jpg24Bytes, FormatJPEG, 1, false},
		{"JPEG24MP_o3", jpg24Bytes, FormatJPEG, 3, false},
		{"JPEG24MP_o6", jpg24Bytes, FormatJPEG, 6, false},
		{"JPEG24MP_o8", jpg24Bytes, FormatJPEG, 8, false},
		{"GrayJPEG12MP_o1", gray12Bytes, FormatJPEG, 1, false},
		{"GrayJPEG12MP_o6", gray12Bytes, FormatJPEG, 6, false},
		{"PNG12MP_o1", png12Bytes, FormatPNG, 1, false},
		{"PNG12MP_o6", png12Bytes, FormatPNG, 6, false},
		{"TIFF12MP_o1", tif12Bytes, FormatTIFF, 1, true},
		{"TIFF12MP_o6", tif12Bytes, FormatTIFF, 6, true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				var got *image.RGBA
				if tc.page {
					got, _, _, _, _, _, _ = decodeFastNativePageRGBAOriented(tc.data, 0, tc.orient)
				} else {
					got, _, _, _, _, _ = decodeFastNativeRGBACappedOriented(tc.data, tc.format, tc.orient)
				}
				if got == nil {
					b.Fatal("decode returned nil")
				}
			}
		})
	}
}
