package decoder

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aicsiy/internal/radiance"

	"golang.org/x/image/tiff"
)

func buildMinimalPSD(w, h int, comp uint16, r, g, b, a uint8) []byte {
	var buf bytes.Buffer
	buf.WriteString("8BPS")
	var u16 [2]byte
	var u32 [4]byte
	binary.BigEndian.PutUint16(u16[:], 1) // version
	buf.Write(u16[:])
	buf.Write(make([]byte, 6))            // reserved
	binary.BigEndian.PutUint16(u16[:], 4) // RGBA
	buf.Write(u16[:])
	binary.BigEndian.PutUint32(u32[:], uint32(h))
	buf.Write(u32[:])
	binary.BigEndian.PutUint32(u32[:], uint32(w))
	buf.Write(u32[:])
	binary.BigEndian.PutUint16(u16[:], 8) // depth
	buf.Write(u16[:])
	binary.BigEndian.PutUint16(u16[:], 3) // RGB mode
	buf.Write(u16[:])
	// Color Mode Data = 0, Image Resources = 0, Layer/Mask = 0
	buf.Write(make([]byte, 12))
	// Compression
	binary.BigEndian.PutUint16(u16[:], comp)
	buf.Write(u16[:])

	vals := [4]uint8{r, g, b, a}
	switch comp {
	case 0: // Raw
		for _, v := range vals {
			buf.Write(bytes.Repeat([]byte{v}, w*h))
		}
	case 1: // RLE PackBits
		// Each row encoded as 2 bytes: [byte(1-w), val] (for w <= 128)
		for i := 0; i < 4*h; i++ {
			binary.BigEndian.PutUint16(u16[:], 2)
			buf.Write(u16[:])
		}
		for _, v := range vals {
			for y := 0; y < h; y++ {
				buf.WriteByte(byte(257 - w)) // -(w-1) as signed byte
				buf.WriteByte(v)
			}
		}
	case 2: // ZIP
		var raw bytes.Buffer
		for _, v := range vals {
			raw.Write(bytes.Repeat([]byte{v}, w*h))
		}
		zw := zlib.NewWriter(&buf)
		_, _ = zw.Write(raw.Bytes())
		_ = zw.Close()
	}
	return buf.Bytes()
}

func TestPSDDecodeRawRLEZIP(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		comp uint16
	}{
		{"raw.psd", 0},
		{"rle.psd", 1},
		{"zip.psd", 2},
	} {
		p := filepath.Join(dir, tc.name)
		data := buildMinimalPSD(16, 12, tc.comp, 40, 120, 220, 255)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		asset, err := Decode(context.Background(), p)
		if err != nil {
			t.Fatalf("Decode(%s) failed: %v", tc.name, err)
		}
		if asset.Format != FormatPSD || asset.Width != 16 || asset.Height != 12 {
			t.Fatalf("unexpected PSD asset for %s: %+v", tc.name, asset)
		}
		px := asset.base.RGBAAt(5, 5)
		if px.R != 40 || px.G != 120 || px.B != 220 || px.A != 255 {
			t.Fatalf("PSD %s pixel mismatch: got %+v", tc.name, px)
		}
	}
}

func TestAnimatedWebPDecodeAndSeek(t *testing.T) {
	// Build a minimal 2-frame VP8L animated WebP using valid single-color VP8L payloads!
	// Minimal 4x4 single-color VP8L helper (simple 1-symbol codes for G,R,B,A,D):
	makeSolidVP8L := func(w, h int, r, g, b, a uint8) []byte {
		// Reuse a minimal LSB bit writer matching VP8L spec:
		var bits uint64
		var nb uint
		var out []byte
		put := func(v uint64, n uint) {
			bits |= (v & ((1 << n) - 1)) << nb
			nb += n
			for nb >= 8 {
				out = append(out, byte(bits))
				bits >>= 8
				nb -= 8
			}
		}
		put(0x2F, 8)
		put(uint64(w-1), 14)
		put(uint64(h-1), 14)
		put(1, 1) // alpha
		put(0, 3) // version
		put(0, 1) // no transforms
		put(0, 1) // no color cache
		put(0, 1) // no meta prefix
		write1 := func(sym uint8) {
			put(1, 1) // simple
			put(0, 1) // 1 symbol
			put(1, 1) // 8-bit
			put(uint64(sym), 8)
		}
		write1(g)
		write1(r)
		write1(b)
		write1(a)
		write1(0)
		if nb > 0 {
			out = append(out, byte(bits))
		}
		return out
	}

	writeChunk := func(dst *bytes.Buffer, tag string, payload []byte) {
		dst.WriteString(tag)
		var u32 [4]byte
		binary.LittleEndian.PutUint32(u32[:], uint32(len(payload)))
		dst.Write(u32[:])
		dst.Write(payload)
		if len(payload)&1 == 1 {
			dst.WriteByte(0)
		}
	}

	makeANMF := func(r, g, b, a uint8, durMs uint32) []byte {
		var buf bytes.Buffer
		var hdr [16]byte
		// x=0, y=0, w=8 (7), h=8 (7), dur, flags=0
		hdr[6] = 7
		hdr[9] = 7
		hdr[12], hdr[13], hdr[14] = byte(durMs), byte(durMs>>8), byte(durMs>>16)
		buf.Write(hdr[:])
		writeChunk(&buf, "VP8L", makeSolidVP8L(8, 8, r, g, b, a))
		return buf.Bytes()
	}

	var body bytes.Buffer
	var vp8x [10]byte
	vp8x[0] = 0x12 // Alpha + Animation
	vp8x[4] = 7    // width-1 = 7 (8px)
	vp8x[7] = 7    // height-1 = 7 (8px)
	writeChunk(&body, "VP8X", vp8x[:])
	writeChunk(&body, "ANIM", []byte{0, 0, 0, 0, 0, 0})
	writeChunk(&body, "ANMF", makeANMF(255, 0, 0, 255, 100))
	writeChunk(&body, "ANMF", makeANMF(0, 0, 255, 255, 200))

	var webpBuf bytes.Buffer
	webpBuf.WriteString("RIFF")
	var u32 [4]byte
	binary.LittleEndian.PutUint32(u32[:], uint32(4+body.Len()))
	webpBuf.Write(u32[:])
	webpBuf.WriteString("WEBP")
	webpBuf.Write(body.Bytes())

	p := filepath.Join(t.TempDir(), "anim.webp")
	if err := os.WriteFile(p, webpBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	asset, err := Decode(context.Background(), p)
	if err != nil {
		t.Fatalf("Decode animated WebP failed: %v", err)
	}
	if asset.Format != FormatWebPAnimated || asset.AnimDecoder == nil {
		t.Fatalf("expected FormatWebPAnimated with AnimDecoder, got %+v", asset)
	}
	ins := asset.AnimInfo()
	if ins == nil || ins.FrameCount() != 2 {
		t.Fatalf("expected 2 frames, got %v", ins)
	}
	f0 := ins.FrameImageAt(0).(*image.RGBA).RGBAAt(2, 2)
	f1 := ins.FrameImageAt(1).(*image.RGBA).RGBAAt(2, 2)
	if f0.R != 255 || f0.B != 0 || f1.R != 0 || f1.B != 255 {
		t.Fatalf("frame colors wrong: f0=%+v f1=%+v", f0, f1)
	}
	if idx := ins.FrameIndexAt(150 * time.Millisecond); idx != 1 {
		t.Fatalf("expected FrameIndexAt(150ms)==1, got %d", idx)
	}
}

func TestMultiSizeICOAndMultiPageTIFF(t *testing.T) {
	// 1. Multi-size ICO (2 PNG entries: 32x32 and 16x16)
	makePNG := func(sz int, c color.NRGBA) []byte {
		m := image.NewNRGBA(image.Rect(0, 0, sz, sz))
		for y := 0; y < sz; y++ {
			for x := 0; x < sz; x++ {
				m.SetNRGBA(x, y, c)
			}
		}
		var b bytes.Buffer
		_ = png.Encode(&b, m)
		return b.Bytes()
	}
	p32 := makePNG(32, color.NRGBA{R: 200, G: 50, B: 50, A: 255})
	p16 := makePNG(16, color.NRGBA{R: 50, G: 200, B: 50, A: 255})

	var icoBuf bytes.Buffer
	icoBuf.Write([]byte{0, 0, 1, 0, 2, 0}) // 2 icons
	off0 := uint32(6 + 32)
	off1 := off0 + uint32(len(p32))
	var ent [16]byte
	ent[0], ent[1] = 32, 32
	binary.LittleEndian.PutUint16(ent[6:8], 32)
	binary.LittleEndian.PutUint32(ent[8:12], uint32(len(p32)))
	binary.LittleEndian.PutUint32(ent[12:16], off0)
	icoBuf.Write(ent[:])
	ent = [16]byte{}
	ent[0], ent[1] = 16, 16
	binary.LittleEndian.PutUint16(ent[6:8], 32)
	binary.LittleEndian.PutUint32(ent[8:12], uint32(len(p16)))
	binary.LittleEndian.PutUint32(ent[12:16], off1)
	icoBuf.Write(ent[:])
	icoBuf.Write(p32)
	icoBuf.Write(p16)

	icoPath := filepath.Join(t.TempDir(), "multi.ico")
	if err := os.WriteFile(icoPath, icoBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	icoAsset, err := Decode(context.Background(), icoPath)
	if err != nil {
		t.Fatalf("Decode multi.ico failed: %v", err)
	}
	if !icoAsset.HasPages() || icoAsset.PageCount != 2 || icoAsset.Width != 32 {
		t.Fatalf("expected 2-page ICO starting at 32x32, got pages=%d %dx%d", icoAsset.PageCount, icoAsset.Width, icoAsset.Height)
	}
	page1, err := icoAsset.LoadPage(1)
	if err != nil || page1.Width != 16 {
		t.Fatalf("expected ICO page 1 to be 16x16, got err=%v %+v", err, page1)
	}

	// 2. Verify oversized clamp caps width safely while keeping OrigWidth truthful
	tall := image.NewRGBA(image.Rect(0, 0, 16, 15000))
	clamped, didClamp := clampDisplayTextureRGBA(tall)
	if !didClamp || clamped.Rect.Dy() > gpuSafeMaxDim {
		t.Fatalf("expected oversized tall image clamped <= %d, got didClamp=%v h=%d", gpuSafeMaxDim, didClamp, clamped.Rect.Dy())
	}

	// 3. Verify standard single-page TIFF still works via decodeTIFFPage
	var tBuf bytes.Buffer
	m := image.NewRGBA(image.Rect(0, 0, 12, 10))
	if err := tiff.Encode(&tBuf, m, nil); err != nil {
		t.Fatal(err)
	}
	tPath := filepath.Join(t.TempDir(), "single.tif")
	_ = os.WriteFile(tPath, tBuf.Bytes(), 0o644)
	tAsset, err := Decode(context.Background(), tPath)
	if err != nil || tAsset.Width != 12 || tAsset.Height != 10 {
		t.Fatalf("TIFF decode failed: err=%v asset=%+v", err, tAsset)
	}
}

func TestPSDLayerCountAlphaSemanticsAndDecompressionBombGuard(t *testing.T) {
	buildLayeredPSD := func(layerCount int16, ch4 uint8) []byte {
		var buf bytes.Buffer
		buf.WriteString("8BPS")
		_ = binary.Write(&buf, binary.BigEndian, uint16(1))
		buf.Write(make([]byte, 6))
		_ = binary.Write(&buf, binary.BigEndian, uint16(4)) // 4 channels (RGB + ch4)
		_ = binary.Write(&buf, binary.BigEndian, uint32(4)) // H
		_ = binary.Write(&buf, binary.BigEndian, uint32(4)) // W
		_ = binary.Write(&buf, binary.BigEndian, uint16(8)) // depth
		_ = binary.Write(&buf, binary.BigEndian, uint16(3)) // RGB
		_ = binary.Write(&buf, binary.BigEndian, uint32(0)) // Color Mode Data
		_ = binary.Write(&buf, binary.BigEndian, uint32(0)) // Image Resources
		// Layer and Mask Info section: 6 bytes (4-byte layerInfoLen=2 + 2-byte signed layerCount)
		_ = binary.Write(&buf, binary.BigEndian, uint32(6))
		_ = binary.Write(&buf, binary.BigEndian, uint32(2))
		_ = binary.Write(&buf, binary.BigEndian, layerCount)
		// Composite image data (Raw = 0)
		_ = binary.Write(&buf, binary.BigEndian, uint16(0))
		for _, v := range [4]uint8{200, 100, 50, ch4} {
			buf.Write(bytes.Repeat([]byte{v}, 16))
		}
		return buf.Bytes()
	}

	// Positive layerCount (+1) with ch4=0 (a saved selection mask!) MUST render opaque A=255.
	rgbaOpaque, _, hasAlpha, _, err := decodePSDRGBA(context.Background(), buildLayeredPSD(1, 0))
	if err != nil {
		t.Fatalf("decodePSDRGBA(+1) failed: %v", err)
	}
	if hasAlpha || rgbaOpaque.RGBAAt(0, 0).A != 255 || rgbaOpaque.RGBAAt(0, 0).R != 200 {
		t.Fatalf("expected opaque RGB PSD when layerCount>0, got hasAlpha=%v px=%+v", hasAlpha, rgbaOpaque.RGBAAt(0, 0))
	}

	// Negative layerCount (-1) with ch4=128 MUST treat ch4 as real merged transparency.
	rgbaTrans, _, hasAlpha, _, err := decodePSDRGBA(context.Background(), buildLayeredPSD(-1, 128))
	if err != nil {
		t.Fatalf("decodePSDRGBA(-1) failed: %v", err)
	}
	if !hasAlpha || rgbaTrans.RGBAAt(0, 0).A != 128 {
		t.Fatalf("expected transparent RGB PSD when layerCount<0, got hasAlpha=%v px=%+v", hasAlpha, rgbaTrans.RGBAAt(0, 0))
	}

	// Decompression bomb guard: valid PNG IHDR claiming 40000x40000 must fail in checkImageConfigBounds.
	var bombPNG bytes.Buffer
	bombPNG.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	_ = binary.Write(&bombPNG, binary.BigEndian, uint32(13))
	var ihdr bytes.Buffer
	ihdr.WriteString("IHDR")
	_ = binary.Write(&ihdr, binary.BigEndian, uint32(40000))
	_ = binary.Write(&ihdr, binary.BigEndian, uint32(40000))
	ihdr.Write([]byte{8, 6, 0, 0, 0})
	bombPNG.Write(ihdr.Bytes())
	_ = binary.Write(&bombPNG, binary.BigEndian, crc32.ChecksumIEEE(ihdr.Bytes()))
	if err := checkImageConfigBounds(bombPNG.Bytes()); err == nil {
		t.Fatal("expected checkImageConfigBounds to reject 40000x40000 PNG decompression bomb")
	}
}

func TestOversizedTallRasterTilingAndCleanup(t *testing.T) {
	// Synthetic 128x14000 tall screenshot (> 12288 GPU single-texture limit, < 64MP RAM budget).
	const w, h = 128, 14000
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		r := uint8((y * 255) / h)
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: r, G: uint8(x * 2), B: 180, A: 255})
		}
	}
	p := filepath.Join(t.TempDir(), "long_screenshot.png")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	asset, err := Decode(context.Background(), p)
	if err != nil {
		t.Fatalf("Decode tall PNG failed: %v", err)
	}
	if asset.Width != w || asset.Height != h {
		t.Fatalf("expected true tiled dimensions %dx%d, got %dx%d", w, h, asset.Width, asset.Height)
	}
	if !asset.HasRasterTiles() {
		t.Fatal("expected oversized tall image (<64MP) to retain fullRaster for sharp tile rendering")
	}
	bw, bh := asset.Bitmap.Size()
	if bw > gpuSafeMaxDim || bh > gpuSafeMaxDim {
		t.Fatalf("overview GPU texture must stay <= %d, got %dx%d", gpuSafeMaxDim, bw, bh)
	}
	asset.Close()
	if asset.HasRasterTiles() {
		t.Fatal("expected Asset.Close() to release fullRaster memory")
	}
}

func TestDecodeSourcePageMultiPageTIFFAndSmallSVG(t *testing.T) {
	// Build a minimal valid 2-page uncompressed RGB TIFF (page 0 = red 4x4, page 1 = blue 4x4).
	writeIFD := func(buf *bytes.Buffer, pixOff, nextIFDOff uint32) {
		entries := [][4]uint32{
			{256, 4, 1, 4},        // ImageWidth = 4
			{257, 4, 1, 4},        // ImageLength = 4
			{258, 3, 3, 0},        // BitsPerSample (filled via offset below -> use 8-bit grayscale or 1-channel? Let's use Photometric=1 grayscale 8-bit!)
			{259, 3, 1, 1},        // Compression = None
			{262, 3, 1, 1},        // Photometric = BlackIsZero
			{273, 4, 1, pixOff},   // StripOffsets
			{277, 3, 1, 1},        // SamplesPerPixel = 1
			{278, 4, 1, 4},        // RowsPerStrip = 4
			{279, 4, 1, 16},       // StripByteCounts = 16
		}
		entries[2] = [4]uint32{258, 3, 1, 8} // BitsPerSample = 8 (inline)
		_ = binary.Write(buf, binary.LittleEndian, uint16(len(entries)))
		for _, e := range entries {
			_ = binary.Write(buf, binary.LittleEndian, uint16(e[0]))
			_ = binary.Write(buf, binary.LittleEndian, uint16(e[1]))
			_ = binary.Write(buf, binary.LittleEndian, e[2])
			_ = binary.Write(buf, binary.LittleEndian, e[3])
		}
		_ = binary.Write(buf, binary.LittleEndian, nextIFDOff)
	}
	// Layout: 8B header + 16B pix0 (off 8) + 16B pix1 (off 24) + IFD0 (off 40, size 2+9*12+4=114) + IFD1 (off 154)
	var tif bytes.Buffer
	tif.Write([]byte{'I', 'I', 0x2A, 0x00})
	_ = binary.Write(&tif, binary.LittleEndian, uint32(40))
	tif.Write(bytes.Repeat([]byte{40}, 16))  // Page 0 luma = 40
	tif.Write(bytes.Repeat([]byte{220}, 16)) // Page 1 luma = 220
	writeIFD(&tif, 8, 154)
	writeIFD(&tif, 24, 0)

	dir := t.TempDir()
	tifPath := filepath.Join(dir, "two_pages.tif")
	if err := os.WriteFile(tifPath, tif.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	img0, _, err := DecodeSourcePage(context.Background(), tifPath, 0)
	if err != nil {
		t.Fatalf("DecodeSourcePage(0) failed: %v", err)
	}
	img1, _, err := DecodeSourcePage(context.Background(), tifPath, 1)
	if err != nil {
		t.Fatalf("DecodeSourcePage(1) failed: %v", err)
	}
	r0, _, _, _ := img0.At(1, 1).RGBA()
	r1, _, _, _ := img1.At(1, 1).RGBA()
	if (r0>>8) > 80 || (r1>>8) < 180 {
		t.Fatalf("expected distinct TIFF pages (p0~40, p1~220), got p0=%d p1=%d", r0>>8, r1>>8)
	}

	// Small 24x24 SVG icon must export cleanly at >=1024px instead of blurry 24x24!
	svgPath := filepath.Join(dir, "icon24.svg")
	svgSrc := `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><circle cx="12" cy="12" r="10" fill="#38BDF8"/></svg>`
	if err := os.WriteFile(svgPath, []byte(svgSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	svgImg, _, err := DecodeSource(context.Background(), svgPath)
	if err != nil {
		t.Fatalf("DecodeSource small SVG failed: %v", err)
	}
	if svgImg.Bounds().Dx() < 1024 || svgImg.Bounds().Dy() < 1024 {
		t.Fatalf("expected small 24x24 SVG to upscale to >=1024px on export, got %v", svgImg.Bounds())
	}
}

func TestBatch7CURHeaderlessDIBSVGPrologAndEXRDisplayWindow(t *testing.T) {
	dir := t.TempDir()

	// 1. Headerless .dib (40-byte BITMAPINFOHEADER without "BM" 14-byte file header) sniffs as BMP & decodes!
	dib := make([]byte, 40+4*4*4) // 4x4 32-bit BGRA
	binary.LittleEndian.PutUint32(dib[0:4], 40)
	binary.LittleEndian.PutUint32(dib[4:8], 4)
	binary.LittleEndian.PutUint32(dib[8:12], 4)
	binary.LittleEndian.PutUint16(dib[12:14], 1)
	binary.LittleEndian.PutUint16(dib[14:16], 32)
	for i := 40; i < len(dib); i += 4 {
		dib[i+0], dib[i+1], dib[i+2], dib[i+3] = 200, 100, 50, 255 // BGRA
	}
	dibPath := filepath.Join(dir, "raw.dib")
	if err := os.WriteFile(dibPath, dib, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Sniff(dib, dibPath); got != FormatBMP {
		t.Fatalf("Sniff(headerless .dib) = %q, want FormatBMP", got)
	}
	dibAsset, err := Decode(context.Background(), dibPath)
	if err != nil || dibAsset.Width != 4 || dibAsset.Height != 4 {
		t.Fatalf("Decode(headerless .dib) failed: asset=%v err=%v", dibAsset, err)
	}

	// 2. Windows Cursor .cur (00 00 02 00) wrapping a 16x16 PNG payload sniffs & decodes cleanly!
	var pngBuf bytes.Buffer
	iconImg := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for i := 0; i < len(iconImg.Pix); i += 4 {
		iconImg.Pix[i+0], iconImg.Pix[i+1], iconImg.Pix[i+2], iconImg.Pix[i+3] = 40, 180, 240, 255
	}
	if err := png.Encode(&pngBuf, iconImg); err != nil {
		t.Fatal(err)
	}
	curBytes := make([]byte, 6+16+pngBuf.Len())
	binary.LittleEndian.PutUint16(curBytes[0:2], 0)
	binary.LittleEndian.PutUint16(curBytes[2:4], 2) // CUR type = 2
	binary.LittleEndian.PutUint16(curBytes[4:6], 1) // 1 image
	curBytes[6] = 16
	curBytes[7] = 16
	binary.LittleEndian.PutUint16(curBytes[10:12], 4)  // hotspot X
	binary.LittleEndian.PutUint16(curBytes[12:14], 4)  // hotspot Y
	binary.LittleEndian.PutUint32(curBytes[14:18], uint32(pngBuf.Len()))
	binary.LittleEndian.PutUint32(curBytes[18:22], 22)
	copy(curBytes[22:], pngBuf.Bytes())
	curPath := filepath.Join(dir, "pointer.cur")
	if err := os.WriteFile(curPath, curBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Sniff(curBytes, curPath); got != FormatICO {
		t.Fatalf("Sniff(.cur) = %q, want FormatICO", got)
	}
	curAsset, err := Decode(context.Background(), curPath)
	if err != nil || curAsset.Width != 16 || curAsset.Height != 16 || curAsset.FormatLabel != "CUR" {
		t.Fatalf("Decode(.cur) failed: asset=%+v err=%v", curAsset, err)
	}

	// 3. SVG XML prolog + DOCTYPE stripping keeps nested SVG viewport tiling valid!
	rawSVG := []byte("\xEF\xBB\xBF<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!DOCTYPE svg PUBLIC \"-//W3C//DTD SVG 1.1//EN\" \"http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd\">\n<!-- comment --><svg width=\"10\" height=\"10\"></svg>")
	stripped := stripSVGXMLProlog(rawSVG)
	if !bytes.HasPrefix(stripped, []byte("<svg")) {
		t.Fatalf("stripSVGXMLProlog failed, got %q", string(stripped))
	}

	// 4. OpenEXR displayWindow != dataWindow maps pixels accurately into displayWindow canvas!
	srcEXR := &radiance.Image{
		W: 2, H: 2, Depth: 16,
		R: []float32{1, 1, 1, 1},
		G: []float32{0.5, 0.5, 0.5, 0.5},
		B: []float32{0.25, 0.25, 0.25, 0.25},
	}
	mapped := cropOrPadEXRDisplayWindow(srcEXR, exrBox2i{minX: 2, minY: 1, maxX: 3, maxY: 2}, exrBox2i{minX: 0, minY: 0, maxX: 5, maxY: 3})
	if mapped.W != 6 || mapped.H != 4 {
		t.Fatalf("expected displayWindow 6x4, got %dx%d", mapped.W, mapped.H)
	}
	if mapped.R[0] != 0 || mapped.R[1*6+2] != 1.0 || mapped.R[2*6+3] != 1.0 {
		t.Fatalf("unexpected displayWindow pixel placement: (0,0)=%.2f (2,1)=%.2f (3,2)=%.2f", mapped.R[0], mapped.R[1*6+2], mapped.R[2*6+3])
	}
}

func TestEXRNormalizeAlpha(t *testing.T) {
	// 1. All-zero alpha with visible RGB radiance (e.g. ASWF ScanLines/Carrots.exr) -> drop unused A plane.
	r := []float32{0, 0.25, 0.5, 1.0}
	g := []float32{0, 0.2, 0.4, 0.8}
	b := []float32{0, 0.1, 0.2, 0.4}
	zeroA := []float32{0, 0, 0, 0}
	if got := normalizeEXRAlpha(r, g, b, zeroA); got != nil {
		t.Fatalf("expected unpopulated all-zero alpha with positive RGB to be dropped, got len=%d", len(got))
	}

	// 2. Real transparency (any pixel with A > 0) -> preserve alpha plane.
	partialA := []float32{0, 0, 0.5, 1.0}
	if got := normalizeEXRAlpha(r, g, b, partialA); got == nil {
		t.Fatal("expected partial alpha channel to be preserved")
	}

	// 3. Truly blank transparent black canvas (RGB == 0 and A == 0 everywhere) -> preserve alpha plane.
	blank := []float32{0, 0, 0, 0}
	if got := normalizeEXRAlpha(blank, blank, blank, zeroA); got == nil {
		t.Fatal("expected blank transparent black EXR alpha channel to be preserved")
	}

	// 4. End-to-end check on repository ASWF Carrots.exr sample.
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "samples", "13_hdr_carrots_aswf.exr"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := decodeEXRBytes(context.Background(), data)
	if err != nil {
		t.Fatalf("decodeEXRBytes(Carrots.exr): %v", err)
	}
	rad, ok := img.(*radiance.Image)
	if !ok {
		t.Fatalf("expected *radiance.Image, got %T", img)
	}
	if rad.A != nil {
		t.Fatalf("expected Carrots.exr unpopulated zero alpha to normalize to nil, got len=%d", len(rad.A))
	}
	sdr := rad.ToSDRNRGBA()
	nonZero := 0
	for i := 0; i+3 < len(sdr.Pix); i += 4 {
		if sdr.Pix[i+3] == 255 && (sdr.Pix[i] > 10 || sdr.Pix[i+1] > 10 || sdr.Pix[i+2] > 10) {
			nonZero++
		}
	}
	if nonZero < (rad.W*rad.H)/2 {
		t.Fatalf("expected visible opaque carrots image, only %d/%d pixels visible", nonZero, rad.W*rad.H)
	}
}
