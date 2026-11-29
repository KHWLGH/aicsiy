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
