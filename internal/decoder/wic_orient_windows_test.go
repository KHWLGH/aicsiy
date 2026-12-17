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

	// 1. Lossless PNG (32bpp WIC path): must be 100% bit-exact for all 8 orientations!
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, src); err != nil {
		t.Fatal(err)
	}
	pngData := pngBuf.Bytes()

	for o := 1; o <= 8; o++ {
		got, _, _, origW, origH, oriented := decodeFastNativeRGBACappedOriented(pngData, FormatPNG, o)
		if got == nil {
			t.Fatalf("PNG WIC decode returned nil for orientation %d", o)
		}
		if o > 1 && !oriented {
			t.Fatalf("PNG orientation %d was not fused by IWICBitmapFlipRotator", o)
		}
		want := orientToRGBA(src, o)
		if origW != want.Rect.Dx() || origH != want.Rect.Dy() {
			t.Fatalf("PNG o=%d origDims=%dx%d want %dx%d", o, origW, origH, want.Rect.Dx(), want.Rect.Dy())
		}
		if got.Rect != want.Rect {
			t.Fatalf("PNG o=%d rect=%v want %v", o, got.Rect, want.Rect)
		}
		for y := 0; y < want.Rect.Dy(); y++ {
			for x := 0; x < want.Rect.Dx(); x++ {
				if gpx, wpx := got.RGBAAt(x, y), want.RGBAAt(x, y); gpx != wpx {
					t.Fatalf("PNG WIC FlipRotator mismatch o=%d at (%d,%d): got %+v want %+v", o, x, y, gpx, wpx)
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
}
