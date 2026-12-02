package decoder

import (
	"bytes"
	"context"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFastDecodeBreakdown(t *testing.T) {
	for _, tc := range []struct {
		name string
		fmt  Format
	}{
		{"01_polar_lights_5k.jpg", FormatJPEG},
		{"02_mountain_wilderness.png", FormatPNG},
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
