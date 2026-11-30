package decoder

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/tiff"
)

func makeSampleImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x * 4), G: uint8(y * 4), B: 180, A: 255})
		}
	}
	return img
}

func TestL1SniffAndDecodeAll(t *testing.T) {
	dir := t.TempDir()
	src := makeSampleImage(64, 48)

	// 1. PNG
	pngPath := filepath.Join(dir, "sample.png")
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pngPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	asset, err := Decode(context.Background(), pngPath)
	if err != nil {
		t.Fatalf("Decode PNG failed: %v", err)
	}
	if asset.Format != FormatPNG || asset.Width != 64 || asset.Height != 48 || asset.Bitmap == nil {
		t.Fatalf("Unexpected PNG asset: %+v", asset)
	}
	asset.MarkDisplayed()

	// 2. JPEG
	jpgPath := filepath.Join(dir, "sample.jpg")
	buf.Reset()
	if err := jpeg.Encode(&buf, src, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jpgPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	asset, err = Decode(context.Background(), jpgPath)
	if err != nil {
		t.Fatalf("Decode JPEG failed: %v", err)
	}
	if asset.Format != FormatJPEG || asset.Width != 64 || asset.Height != 48 {
		t.Fatalf("Unexpected JPEG asset: %+v", asset)
	}

	// 3. TIFF
	tifPath := filepath.Join(dir, "sample.tif")
	buf.Reset()
	if err := tiff.Encode(&buf, src, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tifPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	asset, err = Decode(context.Background(), tifPath)
	if err != nil {
		t.Fatalf("Decode TIFF failed: %v", err)
	}
	if asset.Format != FormatTIFF || asset.Width != 64 || asset.Height != 48 || asset.Bitmap == nil {
		t.Fatalf("Unexpected TIFF asset: %+v", asset)
	}

	// 4. Animated 2-frame GIF
	gifPath := filepath.Join(dir, "anim.gif")
	pal := color.Palette{color.Black, color.White, color.RGBA{R: 56, G: 189, B: 248, A: 255}}
	f1 := image.NewPaletted(image.Rect(0, 0, 32, 32), pal)
	f2 := image.NewPaletted(image.Rect(0, 0, 32, 32), pal)
	f2.SetColorIndex(10, 10, 2)
	buf.Reset()
	if err := gif.EncodeAll(&buf, &gif.GIF{
		Image: []*image.Paletted{f1, f2},
		Delay: []int{10, 10},
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gifPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	asset, err = Decode(context.Background(), gifPath)
	if err != nil {
		t.Fatalf("Decode animated GIF failed: %v", err)
	}
	if asset.Format != FormatGIFAnimated || asset.AnimDecoder == nil {
		t.Fatalf("Expected animated GIF decoder, got format=%s anim=%v", asset.Format, asset.AnimDecoder != nil)
	}

	// 5. SVG
	svgPath := filepath.Join(dir, "vector.svg")
	svgData := `<svg xmlns="http://www.w3.org/2000/svg" width="120" height="80" viewBox="0 0 120 80"><circle cx="60" cy="40" r="30" fill="#38bdf8"/></svg>`
	if err := os.WriteFile(svgPath, []byte(svgData), 0o644); err != nil {
		t.Fatal(err)
	}
	asset, err = Decode(context.Background(), svgPath)
	if err != nil {
		t.Fatalf("Decode SVG failed: %v", err)
	}
	if asset.Format != FormatSVG || asset.SVG == nil || asset.Width != 120 || asset.Height != 80 {
		t.Fatalf("Unexpected SVG asset: %+v", asset)
	}
}

func buildEXIFOrient6APP1(extra []byte) []byte {
	// Little-endian TIFF with 1 IFD0 entry: Orientation (0x0112) SHORT = 6
	tiffHdr := []byte{
		'I', 'I', 0x2A, 0x00, 0x08, 0x00, 0x00, 0x00,
		0x01, 0x00, // 1 entry
		0x12, 0x01, // Tag Orientation
		0x03, 0x00, // Type SHORT
		0x01, 0x00, 0x00, 0x00, // Count 1
		0x06, 0x00, 0x00, 0x00, // Value 6 (Rotate 90 CW)
		0x00, 0x00, 0x00, 0x00, // Next IFD
	}
	payload := append([]byte("Exif\x00\x00"), tiffHdr...)
	payload = append(payload, extra...)
	segLen := len(payload) + 2
	app1 := []byte{0xFF, 0xE1, byte(segLen >> 8), byte(segLen)}
	return append(app1, payload...)
}

func TestEXIFOrientationJPEGAndTIFFAndSVGBoundedAndRAWJPEG(t *testing.T) {
	dir := t.TempDir()

	// 1. Landscape 12x8 JPEG tagged with EXIF Orientation=6 -> upright 8x12
	src := image.NewNRGBA(image.Rect(0, 0, 12, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 12; x++ {
			c := color.NRGBA{R: 20, G: 30, B: 40, A: 255}
			if x == 0 && y == 7 {
				// Under Orientation=6 (rotate 90 CW), bottom-left (0, h-1) maps to top-left (0, 0)
				c = color.NRGBA{R: 240, G: 20, B: 20, A: 255}
			}
			src.SetNRGBA(x, y, c)
		}
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, src, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	rawJPG := jpgBuf.Bytes()
	// Insert APP1 with embedded nested fake thumbnail SOI/EOI after SOI
	app1 := buildEXIFOrient6APP1([]byte{0xFF, 0xD8, 0x00, 0x01, 0xFF, 0xD9})
	orientedJPG := append(append([]byte{}, rawJPG[:2]...), app1...)
	orientedJPG = append(orientedJPG, rawJPG[2:]...)
	jpgPath := filepath.Join(dir, "orient6.jpg")
	if err := os.WriteFile(jpgPath, orientedJPG, 0o644); err != nil {
		t.Fatal(err)
	}

	fullImg, _, err := DecodeSource(context.Background(), jpgPath)
	if err != nil {
		t.Fatalf("DecodeSource JPEG failed: %v", err)
	}
	if fullImg.Bounds().Dx() != 8 || fullImg.Bounds().Dy() != 12 {
		t.Fatalf("expected EXIF Orientation=6 rotated bounds 8x12, got %v", fullImg.Bounds())
	}
	asset, err := Decode(context.Background(), jpgPath)
	if err != nil {
		t.Fatalf("Decode JPEG failed: %v", err)
	}
	if asset.Thumb == nil || asset.Thumb.Bounds().Dx() != 8 || asset.Thumb.Bounds().Dy() != 12 {
		t.Fatalf("expected rotated thumb bounds 8x12, got %+v", asset.Thumb.Bounds())
	}

	// 2. scanLargestJPEG skips nested APP1 FF D9 and returns complete main JPEG (>=160px wide)
	largeSrc := image.NewNRGBA(image.Rect(0, 0, 200, 160))
	var largeBuf bytes.Buffer
	if err := jpeg.Encode(&largeBuf, largeSrc, &jpeg.Options{Quality: 75}); err != nil {
		t.Fatal(err)
	}
	largeAPP1 := buildEXIFOrient6APP1([]byte{0xFF, 0xD8, 0x00, 0x01, 0xFF, 0xD9})
	largeJPG := append(append([]byte{}, largeBuf.Bytes()[:2]...), largeAPP1...)
	largeJPG = append(largeJPG, largeBuf.Bytes()[2:]...)
	garbagePrefix := make([]byte, 32)
	embedded := append(garbagePrefix, largeJPG...)
	extracted, ok := scanLargestJPEG(embedded)
	if !ok || len(extracted) != len(largeJPG) {
		t.Fatalf("scanLargestJPEG truncated at nested EOI: ok=%v gotLen=%d want=%d", ok, len(extracted), len(largeJPG))
	}

	// 3. Tall/extreme-aspect SVG decoding stays bounded and non-zero
	svgPath := filepath.Join(dir, "tall.svg")
	svgData := `<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20000" viewBox="0 0 40 20000"><rect width="40" height="20000" fill="#22c55e"/></svg>`
	if err := os.WriteFile(svgPath, []byte(svgData), 0o644); err != nil {
		t.Fatal(err)
	}
	svgImg, _, err := DecodeSource(context.Background(), svgPath)
	if err != nil {
		t.Fatalf("DecodeSource tall SVG failed: %v", err)
	}
	if svgImg.Bounds().Dy() > 8192 || svgImg.Bounds().Dx() < 1 || svgImg.Bounds().Dy() < 1 {
		t.Fatalf("unexpected bounded SVG source bounds: %v", svgImg.Bounds())
	}
	svgAsset, err := Decode(context.Background(), svgPath)
	if err != nil {
		t.Fatalf("Decode tall SVG failed: %v", err)
	}
	if svgAsset.Thumb == nil || svgAsset.Thumb.Bounds().Dx() < 1 || svgAsset.Thumb.Bounds().Dy() < 1 {
		t.Fatalf("expected non-empty tall SVG thumb, got %+v", svgAsset.Thumb)
	}

	// 4. applyEXIFOrientation direct check for Orientation=6 TIFF bytes
	tiffData := buildEXIFOrient6APP1(nil)[10:]
	rot := applyEXIFOrientation(src, tiffData)
	if rot.Bounds().Dx() != 8 || rot.Bounds().Dy() != 12 {
		t.Fatalf("applyEXIFOrientation(TIFF Orient=6) got bounds %v, want 8x12", rot.Bounds())
	}
}
