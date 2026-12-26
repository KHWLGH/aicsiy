//go:build windows

package decoder

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aicsiy/internal/radiance"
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

func meanLumaImage(img image.Image) float64 {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return 0
	}
	stepX := max(w/64, 1)
	stepY := max(h/64, 1)
	var sum, cnt float64
	for y := 0; y < h; y += stepY {
		for x := 0; x < w; x += stepX {
			c := color.RGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.RGBA)
			sum += 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
			cnt++
		}
	}
	return sum / max(cnt, 1)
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
			if shift >= 2.0 || mae8 >= 2.0 || mae2 >= 10.0 {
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
				rustLuma := meanLumaImage(fullRGBA)
				wicLuma := meanLumaImage(wicImg)
				// clsidMSRawDec applies uncapped LibRaw auto-bright on Apple DNGs (+23.8 vs Apple's
				// own embedded JPEG ~89.5), whereas our bounded gain keeps DNG faithful to the JPEG.
				maxLumaDiff := 20.0
				if strings.EqualFold(filepath.Ext(name), ".dng") {
					maxLumaDiff = 25.0
				}
				t.Logf("%s luma parity: rust=%.1f wic=%.1f diff=%+.1f", name, rustLuma, wicLuma, rustLuma-wicLuma)
				if math.Abs(rustLuma-wicLuma) > maxLumaDiff {
					t.Fatalf("%s brightness parity exceeded: rust=%.1f wic=%.1f diff=%+.1f (limit %.1f)", name, rustLuma, wicLuma, rustLuma-wicLuma, maxLumaDiff)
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

func buildTestDisplayP3ICC() []byte {
	writeXYZ := func(xyz [3]float64) []byte {
		b := make([]byte, 20)
		copy(b[0:4], "XYZ ")
		binary.BigEndian.PutUint32(b[8:12], uint32(int32(math.Round(xyz[0]*65536))))
		binary.BigEndian.PutUint32(b[12:16], uint32(int32(math.Round(xyz[1]*65536))))
		binary.BigEndian.PutUint32(b[16:20], uint32(int32(math.Round(xyz[2]*65536))))
		return b
	}
	writeGamma := func(g float64) []byte {
		b := make([]byte, 16)
		copy(b[0:4], "curv")
		binary.BigEndian.PutUint32(b[8:12], 1)
		binary.BigEndian.PutUint16(b[12:14], uint16(math.Round(g*256)))
		return b
	}
	writeDesc := func(s string) []byte {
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
	type tag struct {
		sig  string
		data []byte
	}
	tags := []tag{
		{"desc", writeDesc("Display P3")},
		{"rXYZ", writeXYZ([3]float64{0.51512, 0.24120, -0.00105})},
		{"gXYZ", writeXYZ([3]float64{0.29198, 0.69225, 0.04189})},
		{"bXYZ", writeXYZ([3]float64{0.15710, 0.06657, 0.78407})},
		{"rTRC", writeGamma(2.2)},
		{"gTRC", writeGamma(2.2)},
		{"bTRC", writeGamma(2.2)},
	}
	hdr := make([]byte, 128)
	copy(hdr[16:20], "RGB ")
	copy(hdr[20:24], "XYZ ")
	copy(hdr[36:40], "acsp")
	var buf bytes.Buffer
	buf.Write(hdr)
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(tags)))
	off := 128 + 4 + len(tags)*12
	for _, tg := range tags {
		buf.WriteString(tg.sig)
		_ = binary.Write(&buf, binary.BigEndian, uint32(off))
		_ = binary.Write(&buf, binary.BigEndian, uint32(len(tg.data)))
		off += len(tg.data)
	}
	for _, tg := range tags {
		buf.Write(tg.data)
	}
	out := buf.Bytes()
	binary.BigEndian.PutUint32(out[0:4], uint32(len(out)))
	return out
}

func TestRAW16BitSourceAndWideGamutDisplay(t *testing.T) {
	if !HasFastRAWBackend() {
		t.Skip("aicsiy-raw.dll not built")
	}
	ctx := context.Background()
	p := filepath.Join("..", "..", "testdata", "samples", "20_canon_eos_1000d.cr2")

	// 1. decodeRAWSource returns genuine 16-bit *image.NRGBA64 (not 8-bit replicated v*257).
	srcImg, err := decodeRAWSource(ctx, p, nil)
	if err != nil || srcImg == nil {
		t.Fatalf("decodeRAWSource failed: img=%v err=%v", srcImg, err)
	}
	n16, ok := srcImg.(*image.NRGBA64)
	if !ok {
		t.Fatalf("expected *image.NRGBA64 from decodeRAWSource, got %T", srcImg)
	}
	nonRep := 0
	b := n16.Bounds()
	stepX, stepY := max(b.Dx()/64, 1), max(b.Dy()/64, 1)
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			c := n16.NRGBA64At(x, y)
			if (c.R>>8) != (c.R&0xFF) || (c.G>>8) != (c.G&0xFF) || (c.B>>8) != (c.B&0xFF) {
				nonRep++
			}
		}
	}
	if nonRep < 100 {
		t.Fatalf("expected genuine 16-bit low bytes from RAW ABI v3, got only %d non-replicated samples", nonRep)
	}

	// 2. Display P3 wide-gamut output activates cleanly when Display P3 monitor ICC is configured.
	prevFloat := radiance.SetFloatSwapChainActive(false)
	defer radiance.SetFloatSwapChainActive(prevFloat)
	radiance.SetDisplayICCProfile(buildTestDisplayP3ICC())
	defer radiance.SetDisplayICCProfile(nil)

	fit, err := DecodeRAWFitProxy(ctx, p)
	if err != nil || fit == nil {
		t.Fatalf("DecodeRAWFitProxy(P3) failed: asset=%v err=%v", fit, err)
	}
	defer fit.Close()
	full, err := Decode(ctx, p)
	if err != nil || full == nil {
		t.Fatalf("Decode(P3) failed: asset=%v err=%v", full, err)
	}
	defer full.Close()
	if fit.ColorProfile != "Display P3 (RAW)" || full.ColorProfile != "Display P3 (RAW)" {
		t.Fatalf("expected Display P3 (RAW) profile on fit/full, got %q / %q", fit.ColorProfile, full.ColorProfile)
	}
}

func buildTestAdobeRGBICC() []byte {
	writeXYZ := func(xyz [3]float64) []byte {
		b := make([]byte, 20)
		copy(b[0:4], "XYZ ")
		binary.BigEndian.PutUint32(b[8:12], uint32(int32(math.Round(xyz[0]*65536))))
		binary.BigEndian.PutUint32(b[12:16], uint32(int32(math.Round(xyz[1]*65536))))
		binary.BigEndian.PutUint32(b[16:20], uint32(int32(math.Round(xyz[2]*65536))))
		return b
	}
	writeGamma := func(g float64) []byte {
		b := make([]byte, 16)
		copy(b[0:4], "curv")
		binary.BigEndian.PutUint32(b[8:12], 1)
		binary.BigEndian.PutUint16(b[12:14], uint16(math.Round(g*256)))
		return b
	}
	writeDesc := func(s string) []byte {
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
	type tag struct {
		sig  string
		data []byte
	}
	tags := []tag{
		{"desc", writeDesc("Adobe RGB (1998)")},
		{"rXYZ", writeXYZ([3]float64{0.60974, 0.31111, 0.01947})},
		{"gXYZ", writeXYZ([3]float64{0.20528, 0.62567, 0.06087})},
		{"bXYZ", writeXYZ([3]float64{0.14919, 0.06322, 0.74457})},
		{"rTRC", writeGamma(2.19921875)},
		{"gTRC", writeGamma(2.19921875)},
		{"bTRC", writeGamma(2.19921875)},
	}
	hdr := make([]byte, 128)
	copy(hdr[16:20], "RGB ")
	copy(hdr[20:24], "XYZ ")
	copy(hdr[36:40], "acsp")
	var buf bytes.Buffer
	buf.Write(hdr)
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(tags)))
	off := 128 + 4 + len(tags)*12
	for _, tg := range tags {
		buf.WriteString(tg.sig)
		_ = binary.Write(&buf, binary.BigEndian, uint32(off))
		_ = binary.Write(&buf, binary.BigEndian, uint32(len(tg.data)))
		off += len(tg.data)
	}
	for _, tg := range tags {
		buf.Write(tg.data)
	}
	out := buf.Bytes()
	binary.BigEndian.PutUint32(out[0:4], uint32(len(out)))
	return out
}

func TestRAWDecodeSource16BitAndNoP3Shift(t *testing.T) {
	if !HasFastRAWBackend() {
		t.Skip("aicsiy-raw.dll not built")
	}
	ctx := context.Background()
	p := filepath.Join("..", "..", "testdata", "samples", "20_canon_eos_1000d.cr2")

	// DecodeSource with sRGB display
	prevFloat := radiance.SetFloatSwapChainActive(false)
	defer radiance.SetFloatSwapChainActive(prevFloat)
	radiance.SetDisplayICCProfile(nil)
	srcSRGB, fmt1, err := DecodeSource(ctx, p)
	if err != nil || srcSRGB == nil || fmt1 != FormatRAW {
		t.Fatalf("DecodeSource(sRGB): img=%v fmt=%v err=%v", srcSRGB, fmt1, err)
	}
	n16SRGB, ok := srcSRGB.(*image.NRGBA64)
	if !ok {
		t.Fatalf("DecodeSource(RAW) must return 16-bit *image.NRGBA64, got %T", srcSRGB)
	}

	// DecodeSource with Display P3 monitor ICC active must STILL return identical sRGB 16-bit pixels (zero P3 shift).
	radiance.SetDisplayICCProfile(buildTestDisplayP3ICC())
	defer radiance.SetDisplayICCProfile(nil)
	srcP3Mon, fmt2, err := DecodeSource(ctx, p)
	if err != nil || srcP3Mon == nil || fmt2 != FormatRAW {
		t.Fatalf("DecodeSource(P3 monitor): img=%v fmt=%v err=%v", srcP3Mon, fmt2, err)
	}
	n16P3Mon, ok := srcP3Mon.(*image.NRGBA64)
	if !ok {
		t.Fatalf("DecodeSource(RAW, P3 monitor) must return 16-bit *image.NRGBA64, got %T", srcP3Mon)
	}
	if !bytes.Equal(n16SRGB.Pix, n16P3Mon.Pix) {
		t.Fatalf("DecodeSource(RAW) pixels shifted when P3 monitor ICC was active!")
	}
}

func TestRAWV4HandleReuseAdobeRGBAndCancel(t *testing.T) {
	if !HasFastRAWBackend() {
		t.Skip("aicsiy-raw.dll not built")
	}
	ctx := context.Background()
	p := filepath.Join("..", "..", "testdata", "samples", "20_canon_eos_1000d.cr2")

	// 1. Handle reuse across FitProxy -> Full -> DecodeSource (ABI v4)
	rawHandleCache.clear()
	beforeHits := rawHandleCache.hits.Load()
	fit, err := DecodeRAWFitProxy(ctx, p)
	if err != nil || fit == nil {
		t.Fatalf("DecodeRAWFitProxy failed: %v", err)
	}
	defer fit.Close()
	full, err := Decode(ctx, p)
	if err != nil || full == nil {
		t.Fatalf("Decode failed: %v", err)
	}
	defer full.Close()
	if loadFastRAWBackend().abiVer >= aicsiyRawABIVersionV4 {
		if rawHandleCache.hits.Load() <= beforeHits {
			t.Fatalf("expected ABI v4 PreparedRaw handle cache hit on FitProxy->Full, hits=%d", rawHandleCache.hits.Load()-beforeHits)
		}
	}
	rawHandleCache.clear()

	// 2. Adobe RGB display ICC selects gamut=2
	prevFloat := radiance.SetFloatSwapChainActive(false)
	defer radiance.SetFloatSwapChainActive(prevFloat)
	radiance.SetDisplayICCProfile(buildTestAdobeRGBICC())
	defer radiance.SetDisplayICCProfile(nil)
	if g := rawDisplayGamut(); g != 2 {
		t.Fatalf("rawDisplayGamut(Adobe RGB ICC) = %d, want 2", g)
	}
	adobeAsset, err := DecodeRAWFitProxy(ctx, p)
	if err != nil || adobeAsset == nil {
		t.Fatalf("DecodeRAWFitProxy(Adobe RGB) failed: %v", err)
	}
	defer adobeAsset.Close()
	if adobeAsset.ColorProfile != "Adobe RGB (RAW)" {
		t.Fatalf("expected Adobe RGB (RAW) profile, got %q", adobeAsset.ColorProfile)
	}

	// 3. Pre-cancelled context aborts immediately
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if rgba, _, _, _, ok := decodeFastRAWFile(cctx, p, false); ok || rgba != nil {
		t.Fatalf("expected cancelled decodeFastRAWFile to abort cleanly")
	}

	// 4. ClearPreparedRAWCache immediately drops cached ABI v4 handle, and non-RAW extensions
	//    short-circuit IsRAWFastProxyCandidate without requiring RAW decode.
	if IsRAWFastProxyCandidate("sample.jpg") {
		t.Fatal("expected IsRAWFastProxyCandidate to return false for non-RAW JPEG")
	}
	fit2, err := DecodeRAWFitProxy(ctx, p)
	if err != nil || fit2 == nil {
		t.Fatalf("DecodeRAWFitProxy(2) failed: %v", err)
	}
	fit2.Close()
	ClearPreparedRAWCache()
	if key, ok := statRAWHandleKey(p); ok {
		if h := rawHandleCache.checkout(key); h != 0 {
			loadFastRAWBackend().closeHandle(h)
			t.Fatal("expected ClearPreparedRAWCache to evict cached PreparedRaw handle")
		}
	}
}
