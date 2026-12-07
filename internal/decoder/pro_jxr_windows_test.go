//go:build windows

package decoder

import (
	"context"
	"encoding/binary"
	"image"
	"math"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"unsafe"

	"aicsiy/internal/radiance"
	"aicsiy/internal/wincom"
)

var wicContainerWmp = syscall.GUID{Data1: 0x57a37caa, Data2: 0x367a, Data3: 0x4540, Data4: [8]byte{0x91, 0x6b, 0xf1, 0x83, 0xc5, 0x09, 0x3a, 0x4b}}

// encodeTestJXR uses Windows WIC WmpEncoder to generate authentic JPEG XR test files
// across 8-bit, 16-bit, grayscale, and 128bpp HDR float pixel formats.
func encodeTestJXR(t *testing.T, w, h int, pf syscall.GUID, stride int, pix []byte) string {
	t.Helper()
	outPath := filepath.Join(t.TempDir(), "sample.jxr")
	pathUTF16, err := syscall.UTF16PtrFromString(outPath)
	if err != nil {
		t.Fatal(err)
	}

	var encErr string
	withWICFactory(func(factory uintptr) {
		var stream uintptr
		if hr := wincom.Call(factory, 14, uintptr(unsafe.Pointer(&stream))); wincom.Failed(hr) {
			encErr = "CreateStream failed"
			return
		}
		defer wincom.Release(stream)

		const genericWrite = 0x40000000
		if hr := wincom.Call(stream, 15, uintptr(unsafe.Pointer(pathUTF16)), genericWrite); wincom.Failed(hr) {
			encErr = "InitializeFromFilename failed"
			return
		}

		var enc uintptr
		if hr := wincom.Call(factory, 8, uintptr(unsafe.Pointer(&wicContainerWmp)), 0, uintptr(unsafe.Pointer(&enc))); wincom.Failed(hr) {
			encErr = "CreateEncoder(Wmp) failed"
			return
		}
		defer wincom.Release(enc)

		// WICBitmapEncoderNoCache = 2
		if hr := wincom.Call(enc, 3, stream, 2); wincom.Failed(hr) {
			encErr = "Encoder.Initialize failed"
			return
		}

		var frame uintptr
		if hr := wincom.Call(enc, 10, uintptr(unsafe.Pointer(&frame)), 0); wincom.Failed(hr) {
			encErr = "CreateNewFrame failed"
			return
		}
		defer wincom.Release(frame)

		if hr := wincom.Call(frame, 3, 0); wincom.Failed(hr) {
			encErr = "Frame.Initialize failed"
			return
		}
		if hr := wincom.Call(frame, 4, uintptr(w), uintptr(h)); wincom.Failed(hr) {
			encErr = "Frame.SetSize failed"
			return
		}
		reqPF := pf
		if hr := wincom.Call(frame, 6, uintptr(unsafe.Pointer(&reqPF))); wincom.Failed(hr) {
			encErr = "Frame.SetPixelFormat failed"
			return
		}
		if reqPF != pf {
			encErr = "WIC WmpEncoder did not preserve requested pixel format"
			return
		}
		if hr := wincom.Call(frame, 10, uintptr(h), uintptr(stride), uintptr(len(pix)), uintptr(unsafe.Pointer(&pix[0]))); wincom.Failed(hr) {
			encErr = "Frame.WritePixels failed"
			return
		}
		if hr := wincom.Call(frame, 12); wincom.Failed(hr) {
			encErr = "Frame.Commit failed"
			return
		}
		if hr := wincom.Call(enc, 11); wincom.Failed(hr) {
			encErr = "Encoder.Commit failed"
			return
		}
	})
	if encErr != "" {
		t.Fatalf("encodeTestJXR failed: %s", encErr)
	}
	return outPath
}

func TestJXRDecodeSampleAndSource(t *testing.T) {
	sample := filepath.Clean(filepath.Join("..", "..", "testdata", "samples", "19_ocean_city_pier_wic.jxr"))
	asset, err := Decode(context.Background(), sample)
	if err != nil {
		t.Fatalf("Decode(%s): %v", sample, err)
	}
	if asset.Format != FormatJXR || asset.FormatLabel != "JPEG XR" {
		t.Fatalf("unexpected format: %s (%s)", asset.Format, asset.FormatLabel)
	}
	if asset.Width < 200 || asset.Height < 200 || asset.Bitmap == nil {
		t.Fatalf("unexpected sample decode result: %dx%d bmp=%v", asset.Width, asset.Height, asset.Bitmap != nil)
	}
	src, srcFmt, err := DecodeSource(context.Background(), sample)
	if err != nil {
		t.Fatalf("DecodeSource(%s): %v", sample, err)
	}
	if srcFmt != FormatJXR {
		t.Fatalf("expected FormatJXR, got %s", srcFmt)
	}
	if src.Bounds().Dx() != asset.OrigWidth || src.Bounds().Dy() != asset.OrigHeight {
		t.Fatalf("source dims %v != asset orig %dx%d", src.Bounds(), asset.OrigWidth, asset.OrigHeight)
	}
}

func TestJXRDecode8BitAlpha(t *testing.T) {
	const w, h = 16, 16
	pix := make([]byte, w*h*4)
	for i := 0; i < w*h; i++ {
		// BGRA order for wicPix32bppBGRA
		pix[i*4+0] = 40  // B
		pix[i*4+1] = 180 // G
		pix[i*4+2] = 220 // R
		pix[i*4+3] = 128 // A (semi-transparent)
	}
	p := encodeTestJXR(t, w, h, wicPix32bppBGRA, w*4, pix)

	asset, err := Decode(context.Background(), p)
	if err != nil {
		t.Fatalf("Decode 8-bit alpha JXR: %v", err)
	}
	if asset.Width != w || asset.Height != h || asset.BitDepth != 8 || !asset.HasAlpha || asset.Channels != 4 {
		t.Fatalf("unexpected 8-bit alpha asset: %dx%d %dbit alpha=%v ch=%d", asset.Width, asset.Height, asset.BitDepth, asset.HasAlpha, asset.Channels)
	}

	src, _, err := DecodeSource(context.Background(), p)
	if err != nil {
		t.Fatalf("DecodeSource 8-bit alpha JXR: %v", err)
	}
	nrgba, ok := src.(*image.NRGBA)
	if !ok {
		t.Fatalf("expected *image.NRGBA source, got %T", src)
	}
	c := nrgba.NRGBAAt(w/2, h/2)
	if c.R < 200 || c.G < 160 || c.B > 60 || c.A < 110 || c.A > 145 {
		t.Fatalf("unexpected 8-bit alpha center pixel: %+v", c)
	}
}

func TestJXRDecode16Bit64bppRGBAAnd48bppRGB(t *testing.T) {
	const w, h = 16, 16
	t.Run("64bppRGBA", func(t *testing.T) {
		pix := make([]byte, w*h*8)
		for i := 0; i < w*h; i++ {
			binary.LittleEndian.PutUint16(pix[i*8+0:], 50000) // R
			binary.LittleEndian.PutUint16(pix[i*8+2:], 25000) // G
			binary.LittleEndian.PutUint16(pix[i*8+4:], 10000) // B
			binary.LittleEndian.PutUint16(pix[i*8+6:], 40000) // A
		}
		p := encodeTestJXR(t, w, h, wicPix64bppRGBA, w*8, pix)

		asset, err := Decode(context.Background(), p)
		if err != nil {
			t.Fatalf("Decode 64bppRGBA JXR: %v", err)
		}
		if asset.BitDepth != 16 || !asset.HasAlpha || asset.Channels != 4 {
			t.Fatalf("unexpected 16-bit asset: %dbit alpha=%v ch=%d", asset.BitDepth, asset.HasAlpha, asset.Channels)
		}

		src, _, err := DecodeSource(context.Background(), p)
		if err != nil {
			t.Fatalf("DecodeSource 64bppRGBA JXR: %v", err)
		}
		img16, ok := src.(*image.NRGBA64)
		if !ok {
			t.Fatalf("expected *image.NRGBA64, got %T", src)
		}
		c := img16.NRGBA64At(w/2, h/2)
		if math.Abs(float64(c.R)-50000) > 1500 || math.Abs(float64(c.G)-25000) > 1500 ||
			math.Abs(float64(c.B)-10000) > 1500 || math.Abs(float64(c.A)-40000) > 1500 {
			t.Fatalf("unexpected 16-bit pixel: %+v", c)
		}
	})

	t.Run("48bppRGB", func(t *testing.T) {
		pix := make([]byte, w*h*6)
		for i := 0; i < w*h; i++ {
			binary.LittleEndian.PutUint16(pix[i*6+0:], 60000) // R
			binary.LittleEndian.PutUint16(pix[i*6+2:], 12000) // G
			binary.LittleEndian.PutUint16(pix[i*6+4:], 30000) // B
		}
		p := encodeTestJXR(t, w, h, wicPix48bppRGB, w*6, pix)

		asset, err := Decode(context.Background(), p)
		if err != nil {
			t.Fatalf("Decode 48bppRGB JXR: %v", err)
		}
		if asset.BitDepth != 16 || asset.HasAlpha || asset.Channels != 3 {
			t.Fatalf("unexpected 48bpp asset: %dbit alpha=%v ch=%d", asset.BitDepth, asset.HasAlpha, asset.Channels)
		}
		src, _, err := DecodeSource(context.Background(), p)
		if err != nil {
			t.Fatalf("DecodeSource 48bppRGB JXR: %v", err)
		}
		img16, ok := src.(*image.NRGBA64)
		if !ok {
			t.Fatalf("expected *image.NRGBA64, got %T", src)
		}
		c := img16.NRGBA64At(w/2, h/2)
		if c.A != 65535 || math.Abs(float64(c.R)-60000) > 1500 {
			t.Fatalf("unexpected 48bpp pixel: %+v", c)
		}
	})

	t.Run("16bppGray", func(t *testing.T) {
		pix := make([]byte, w*h*2)
		for i := 0; i < w*h; i++ {
			binary.LittleEndian.PutUint16(pix[i*2:], 42000)
		}
		p := encodeTestJXR(t, w, h, wicPix16bppGray, w*2, pix)

		asset, err := Decode(context.Background(), p)
		if err != nil {
			t.Fatalf("Decode 16bppGray JXR: %v", err)
		}
		if asset.BitDepth != 16 || asset.Channels != 1 {
			t.Fatalf("unexpected 16bppGray asset: %dbit ch=%d", asset.BitDepth, asset.Channels)
		}
		src, _, err := DecodeSource(context.Background(), p)
		if err != nil {
			t.Fatalf("DecodeSource 16bppGray JXR: %v", err)
		}
		g16, ok := src.(*image.Gray16)
		if !ok {
			t.Fatalf("expected *image.Gray16, got %T", src)
		}
		if math.Abs(float64(g16.Gray16At(w/2, h/2).Y)-42000) > 1500 {
			t.Fatalf("unexpected 16bppGray pixel: %+v", g16.Gray16At(w/2, h/2))
		}
	})
}

func TestJXRDecode128bppFloatHDR(t *testing.T) {
	const w, h = 16, 16
	pix := make([]byte, w*h*16)
	for i := 0; i < w*h; i++ {
		off := i * 16
		binary.LittleEndian.PutUint32(pix[off+0:], math.Float32bits(3.5))
		binary.LittleEndian.PutUint32(pix[off+4:], math.Float32bits(1.5))
		binary.LittleEndian.PutUint32(pix[off+8:], math.Float32bits(0.25))
		binary.LittleEndian.PutUint32(pix[off+12:], math.Float32bits(1.0))
	}
	p := encodeTestJXR(t, w, h, wicPix128bppRGBAFloat, w*16, pix)

	asset, err := Decode(context.Background(), p)
	if err != nil {
		t.Fatalf("Decode 128bpp float JXR: %v", err)
	}
	if !asset.IsHDR() || asset.Linear == nil || asset.BitDepth != 32 {
		t.Fatalf("expected 32-bit HDR radiance asset, got hdr=%v linear=%v bitDepth=%d", asset.IsHDR(), asset.Linear != nil, asset.BitDepth)
	}

	src, _, err := DecodeSource(context.Background(), p)
	if err != nil {
		t.Fatalf("DecodeSource 128bpp float JXR: %v", err)
	}
	rad, ok := src.(*radiance.Image)
	if !ok {
		t.Fatalf("expected *radiance.Image, got %T", src)
	}
	idx := (h/2)*w + (w / 2)
	if math.Abs(float64(rad.R[idx])-3.5) > 0.25 || math.Abs(float64(rad.G[idx])-1.5) > 0.2 || math.Abs(float64(rad.B[idx])-0.25) > 0.1 {
		t.Fatalf("HDR float values not preserved: R=%v G=%v B=%v", rad.R[idx], rad.G[idx], rad.B[idx])
	}
	if rad.A != nil {
		t.Fatalf("expected opaque HDR image to drop nil alpha plane")
	}

	thumb, err := DecodeThumbnail(context.Background(), p, 64)
	if err != nil || thumb == nil {
		t.Fatalf("DecodeThumbnail on HDR JXR failed: err=%v thumb=%v", err, thumb)
	}
}

func TestJXRDecodeCorruptReturnsError(t *testing.T) {
	badPath := filepath.Join(t.TempDir(), "corrupt.jxr")
	if err := os.WriteFile(badPath, []byte{'I', 'I', 0xBC, 0x01, 0, 0, 0, 0, 1, 2, 3, 4, 5, 6, 7, 8}, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(context.Background(), badPath); err == nil {
		t.Fatal("expected error decoding corrupt JXR")
	}
	if _, _, err := DecodeSource(context.Background(), badPath); err == nil {
		t.Fatal("expected error in DecodeSource for corrupt JXR")
	}
}

func TestOrientRadianceImage(t *testing.T) {
	// 2x3 image with distinct HDR values at corners.
	src := radiance.New(2, 3)
	src.A = nil
	src.R[0] = 4.0 // (0,0) top-left
	src.G[1] = 2.5 // (1,0) top-right
	src.B[4] = 3.0 // (0,2) bottom-left

	// Orientation 6 (90 deg CW): 2x3 -> 3x2, old (0,0) -> new (2,0)
	rot := orientRadianceImage(src, 6)
	if rot.W != 3 || rot.H != 2 {
		t.Fatalf("expected 3x2 after orient 6, got %dx%d", rot.W, rot.H)
	}
	if rot.A != nil {
		t.Fatal("expected nil alpha plane preserved")
	}
	if rot.R[0*3+2] != 4.0 {
		t.Fatalf("expected old (0,0)=4.0 at new (2,0), got %v", rot.R[0*3+2])
	}
	if rot.B[0*3+0] != 3.0 {
		t.Fatalf("expected old (0,2)=3.0 at new (0,0), got %v", rot.B[0*3+0])
	}
}

func TestSanitizeWICFloat(t *testing.T) {
	if got := sanitizeWICFloat(float32(math.NaN())); got != 0 {
		t.Fatalf("NaN -> %v, want 0", got)
	}
	if got := sanitizeWICFloat(float32(math.Inf(1))); got != 0 {
		t.Fatalf("+Inf -> %v, want 0", got)
	}
	if got := sanitizeWICFloat(float32(math.Inf(-1))); got != 0 {
		t.Fatalf("-Inf -> %v, want 0", got)
	}
	if got := sanitizeWICFloat(3.5); got != 3.5 {
		t.Fatalf("3.5 -> %v, want 3.5", got)
	}
	if got := sanitizeWICFloat(-0.25); got != -0.25 {
		t.Fatalf("-0.25 -> %v, want -0.25", got)
	}
}
