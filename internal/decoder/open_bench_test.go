package decoder

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gen2brain/h265/heic"
	"golang.org/x/image/tiff"
	"golang.org/x/image/webp"
)

func TestFastDecodeBreakdown(t *testing.T) {
	for _, tc := range []struct {
		name string
		fmt  Format
	}{
		{"01_polar_lights_5k.jpg", FormatJPEG},
		{"02_mountain_wilderness.png", FormatPNG},
		{"03_clouds_ocean_drone.webp", FormatWebP},
		{"05_lions_head_dusk.tif", FormatTIFF},
		{"10_ocean_shore_waves.heic", FormatHEIC},
		{"11_sunset_mountains.heif", FormatHEIC},
		{"19_ocean_city_pier_wic.jxr", FormatJXR},
	} {
		path := filepath.Join("..", "..", "testdata", "samples", tc.name)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		t0 := time.Now()
		native, hasA, ch := decodeFastNativeRGBA(data, tc.fmt)
		dNative := time.Since(t0)

		t1 := time.Now()
		var dStd time.Duration
		if tc.fmt != FormatJXR {
			_, _, _ = image.Decode(bytes.NewReader(data))
			dStd = time.Since(t1)
		}
		t2 := time.Now()
		asset, err := Decode(context.Background(), path)
		dFull := time.Since(t2)
		if err != nil {
			t.Fatal(err)
		}
		t3 := time.Now()
		_ = asset.DisplayBitmap(3)
		dDisp := time.Since(t3)

		t.Logf("%s: native=%v (ok=%v alpha=%v ch=%d) stdlib=%v fullDecode=%v uiDisplayBitmap(3)=%v",
			tc.name, dNative, native != nil, hasA, ch, dStd, dFull, dDisp)
	}
}

func TestWICParityAndThumbBreakdown(t *testing.T) {
	for _, tc := range []struct {
		name string
		fmt  Format
	}{
		{"01_polar_lights_5k.jpg", FormatJPEG},
		{"02_mountain_wilderness.png", FormatPNG},
		{"03_clouds_ocean_drone.webp", FormatWebP},
		{"05_lions_head_dusk.tif", FormatTIFF},
		{"10_ocean_shore_waves.heic", FormatHEIC},
		{"11_sunset_mountains.heif", FormatHEIC},
	} {
		path := filepath.Join("..", "..", "testdata", "samples", tc.name)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		tThumb := time.Now()
		th, err := DecodeThumbnail(context.Background(), path, 128)
		dThumb := time.Since(tThumb)
		if err != nil || th == nil {
			t.Fatalf("%s thumb failed: %v", tc.name, err)
		}
		native, _, _ := decodeFastNativeRGBA(data, tc.fmt)
		if native == nil {
			t.Logf("%s: WIC not available (skipped parity), thumb=%v", tc.name, dThumb)
			continue
		}
		var ref image.Image
		switch tc.fmt {
		case FormatWebP:
			ref, err = webp.Decode(bytes.NewReader(data))
		case FormatTIFF:
			ref, err = tiff.Decode(bytes.NewReader(data))
		case FormatHEIC:
			ref, _, err = heic.DecodeColor(bytes.NewReader(data), heic.Options{AutoRotate: true})
		default:
			ref, _, err = image.Decode(bytes.NewReader(data))
		}
		if err != nil {
			t.Fatalf("%s ref decode failed: %v", tc.name, err)
		}
		nb, rb := native.Bounds(), ref.Bounds()
		if nb.Dx() != rb.Dx() || nb.Dy() != rb.Dy() {
			t.Fatalf("%s bounds mismatch: WIC=%v ref=%v", tc.name, nb, rb)
		}
		var sumDiff float64
		const grid = 16
		for gy := 0; gy < grid; gy++ {
			y := (gy*nb.Dy() + nb.Dy()/2) / grid
			for gx := 0; gx < grid; gx++ {
				x := (gx*nb.Dx() + nb.Dx()/2) / grid
				c1 := native.RGBAAt(x, y)
				c2 := color.RGBAModel.Convert(ref.At(rb.Min.X+x, rb.Min.Y+y)).(color.RGBA)
				dr := float64(c1.R) - float64(c2.R)
				dg := float64(c1.G) - float64(c2.G)
				db := float64(c1.B) - float64(c2.B)
				if dr < 0 {
					dr = -dr
				}
				if dg < 0 {
					dg = -dg
				}
				if db < 0 {
					db = -db
				}
				sumDiff += (dr + dg + db) / 3.0
			}
		}
		meanDiff := sumDiff / float64(grid*grid)
		t.Logf("%s: WIC parity (%dx%d meanRGBDiff=%.2f/255), thumb=%v (%dx%d) sampleWIC=%v sampleRef=%v",
			tc.name, nb.Dx(), nb.Dy(), meanDiff, dThumb, th.Bounds().Dx(), th.Bounds().Dy(),
			native.RGBAAt(nb.Dx()/2, nb.Dy()/2), color.RGBAModel.Convert(ref.At(rb.Min.X+nb.Dx()/2, rb.Min.Y+nb.Dy()/2)))
		maxDiff := 8.0
		if tc.fmt == FormatWebP {
			// x/image/webp uses JPEG full-range YCbCr on VP8's BT.601 studio-range YUV (+15 lifted blacks),
			// whereas Windows WIC uses official libwebp studio-range YUV->RGB (more color-accurate).
			maxDiff = 12.0
		}
		if meanDiff > maxDiff {
			t.Errorf("%s WIC vs pure-Go meanRGBDiff=%.2f exceeds %.1f (possible orientation or channel swap!)", tc.name, meanDiff, maxDiff)
		}
	}
}

func BenchmarkFirstDrawable(b *testing.B) {
	for _, name := range []string{"24_apple_iphone_se.dng", "21_canon_eos_r6.cr3", "13_hdr_carrots_aswf.exr", "01_polar_lights_5k.jpg"} {
		b.Run(filepath.Ext(name), func(b *testing.B) {
			path := filepath.Join("..", "..", "testdata", "samples", name)
			for b.Loop() {
				asset, _ := OpenRAWPreview(context.Background(), path)
				var err error
				if asset == nil {
					asset, err = Decode(context.Background(), path)
				}
				if err != nil {
					b.Fatal(err)
				}
				asset.DisplayBitmap(3)
			}
		})
	}
}
