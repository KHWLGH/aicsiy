//go:build windows

package decoder

import (
	"context"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"
)

var all9RAWSamples = []string{
	"20_canon_eos_1000d.cr2",
	"21_canon_eos_r6.cr3",
	"22_nikon_d3.nef",
	"23_sony_alpha_a200.arw",
	"24_apple_iphone_se.dng",
	"25_fujifilm_finepix_s5200.raf",
	"26_olympus_e510.orf",
	"27_panasonic_lumix_lx7.rw2",
	"28_pentax_k200d.pef",
}

func sampleRGBAFromAsset(t *testing.T, a *Asset) *image.RGBA {
	t.Helper()
	if a == nil || a.base == nil {
		t.Fatal("asset or base RGBA is nil")
	}
	return a.base
}

func colorParityMetrics(half, full *image.RGBA) (meanShift, mae8x8, mae2x2 float64) {
	hb, fb := half.Bounds(), full.Bounds()
	w := min(hb.Dx(), fb.Dx()/2)
	h := min(hb.Dy(), fb.Dy()/2)
	if w <= 0 || h <= 0 {
		return 255, 255, 255
	}
	var sum2, cnt2 float64
	stepY := max(h/48, 1)
	stepX := max(w/48, 1)
	for y := 0; y < h; y += stepY {
		for x := 0; x < w; x += stepX {
			hc := half.RGBAAt(hb.Min.X+x, hb.Min.Y+y)
			var fr, fg, fbSum float64
			for dy := range 2 {
				for dx := range 2 {
					fc := full.RGBAAt(fb.Min.X+x*2+dx, fb.Min.Y+y*2+dy)
					fr += float64(fc.R)
					fg += float64(fc.G)
					fbSum += float64(fc.B)
				}
			}
			fr *= 0.25
			fg *= 0.25
			fbSum *= 0.25
			sum2 += (math.Abs(float64(hc.R)-fr) + math.Abs(float64(hc.G)-fg) + math.Abs(float64(hc.B)-fbSum)) / 3.0
			cnt2++
		}
	}
	mae2x2 = sum2 / max(cnt2, 1)

	var hMean, fMean [3]float64
	var sum8, cnt8 float64
	bw, bh := w/4, h/4
	sy, sx := max(bh/16, 1), max(bw/16, 1)
	for by := 0; by < bh; by += sy {
		for bx := 0; bx < bw; bx += sx {
			var hs, fs [3]float64
			for dy := range 4 {
				for dx := range 4 {
					hc := half.RGBAAt(hb.Min.X+bx*4+dx, hb.Min.Y+by*4+dy)
					hs[0] += float64(hc.R)
					hs[1] += float64(hc.G)
					hs[2] += float64(hc.B)
				}
			}
			for dy := range 8 {
				for dx := range 8 {
					fc := full.RGBAAt(fb.Min.X+bx*8+dx, fb.Min.Y+by*8+dy)
					fs[0] += float64(fc.R)
					fs[1] += float64(fc.G)
					fs[2] += float64(fc.B)
				}
			}
			for c := range 3 {
				hm := hs[c] / 16.0
				fm := fs[c] / 64.0
				hMean[c] += hm
				fMean[c] += fm
				sum8 += math.Abs(hm - fm)
			}
			cnt8++
		}
	}
	mae8x8 = sum8 / max(cnt8*3, 1)
	for c := range 3 {
		meanShift += math.Abs(hMean[c]-fMean[c]) / max(cnt8, 1)
	}
	meanShift /= 3.0
	return meanShift, mae8x8, mae2x2
}

func sameOrientation(w1, h1, w2, h2 int) bool {
	if w1 == h1 || w2 == h2 {
		return true
	}
	return (w1 > h1) == (w2 > h2)
}

func TestRAWAccelParityAndOrientation(t *testing.T) {
	if !HasFastRAWBackend() {
		t.Skip("aicsiy-raw.dll not built")
	}
	if got := RAWBackendName(); got != "Rust Multi-Core RAW" {
		t.Fatalf("RAWBackendName() = %q, want Rust Multi-Core RAW", got)
	}

	ctx := context.Background()
	for _, name := range all9RAWSamples {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join("..", "..", "testdata", "samples", name)
			fit, err := DecodeRAWFitProxy(ctx, p)
			if err != nil || fit == nil {
				t.Fatalf("DecodeRAWFitProxy(%s): asset=%v err=%v", name, fit, err)
			}
			defer fit.Close()
			full, err := Decode(ctx, p)
			if err != nil || full == nil {
				t.Fatalf("Decode(%s): asset=%v err=%v", name, full, err)
			}
			defer full.Close()

			if !fit.IsFitProxy() || fit.PreviewOnly {
				t.Fatalf("%s fit flags: isFitProxy=%v previewOnly=%v", name, fit.IsFitProxy(), fit.PreviewOnly)
			}
			if full.IsFitProxy() || full.PreviewOnly {
				t.Fatalf("%s full flags: isFitProxy=%v previewOnly=%v", name, full.IsFitProxy(), full.PreviewOnly)
			}
			if fit.Width != full.Width || fit.Height != full.Height {
				t.Fatalf("%s logical dims mismatch: fit=%dx%d full=%dx%d", name, fit.Width, fit.Height, full.Width, full.Height)
			}

			fitRGBA := sampleRGBAFromAsset(t, fit)
			fullRGBA := sampleRGBAFromAsset(t, full)
			shift, mae8, mae2 := colorParityMetrics(fitRGBA, fullRGBA)
			t.Logf("%s: fit=%dx%d (logical %dx%d) full=%dx%d shift=%.2f mae8x8=%.2f mae2x2=%.2f",
				name, fitRGBA.Rect.Dx(), fitRGBA.Rect.Dy(), fit.Width, fit.Height,
				fullRGBA.Rect.Dx(), fullRGBA.Rect.Dy(), shift, mae8, mae2)
			if shift >= 2.0 || mae8 >= 2.0 || mae2 >= 6.0 {
				t.Fatalf("%s half vs full parity exceeded (shift=%.2f mae8x8=%.2f mae2x2=%.2f)", name, shift, mae8, mae2)
			}

			// Verify orientation matches WIC (with DLL disabled via env).
			data, rerr := os.ReadFile(p)
			if rerr != nil {
				t.Fatal(rerr)
			}
			orient := readEXIFOrientation(data)
			wicImg, _ := developWithWIC(ctx, p, data, orient)
			if wicImg != nil {
				wb := wicImg.Bounds()
				if !sameOrientation(full.Width, full.Height, wb.Dx(), wb.Dy()) {
					t.Fatalf("%s orientation mismatch: rust=%dx%d wic=%dx%d", name, full.Width, full.Height, wb.Dx(), wb.Dy())
				}
				// Verify pixel isn't empty black/transparent.
				c := color.RGBAModel.Convert(fullRGBA.RGBAAt(fullRGBA.Rect.Dx()/2, fullRGBA.Rect.Dy()/2)).(color.RGBA)
				if c.A != 255 {
					t.Fatalf("%s center alpha=%d, want 255", name, c.A)
				}
			}
		})
	}
}

func TestRAWAccelFallbackWhenDisabled(t *testing.T) {
	t.Setenv("AICSIY_RAW_DLL", "off")
	if HasFastRAWBackend() {
		t.Fatal("HasFastRAWBackend() should be false when AICSIY_RAW_DLL=off")
	}
	if got := RAWBackendName(); got != "Windows WIC" {
		t.Fatalf("RAWBackendName() = %q, want Windows WIC", got)
	}
	p := filepath.Join("..", "..", "testdata", "samples", "20_canon_eos_1000d.cr2")
	if fit, err := DecodeRAWFitProxy(context.Background(), p); err != nil || fit != nil {
		t.Fatalf("DecodeRAWFitProxy when disabled: got (%v, %v), want (nil, nil)", fit, err)
	}
	full, err := Decode(context.Background(), p)
	if err != nil || full == nil {
		t.Fatalf("Decode fallback failed: %v", err)
	}
	defer full.Close()
	if full.Width <= 0 || full.Height <= 0 {
		t.Fatalf("invalid fallback dimensions: %dx%d", full.Width, full.Height)
	}
}
