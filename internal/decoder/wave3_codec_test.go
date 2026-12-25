package decoder

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"aicsiy/internal/radiance"

	"github.com/gen2brain/gav1d/avif"
	"github.com/gen2brain/h265/heic"
	"github.com/gen2brain/jxl"
	"golang.org/x/image/tiff"
)

// --- 1. Lightweight ISOBMFF av1C / hvcC / pixi bit-depth probing ---

func buildTestISOBMFFBox(typ string, payload []byte) []byte {
	out := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint32(out[0:4], uint32(len(out)))
	copy(out[4:8], typ)
	copy(out[8:], payload)
	return out
}

func buildTestISOBMFFFullBox(typ string, ver byte, flags uint32, payload []byte) []byte {
	body := make([]byte, 4+len(payload))
	body[0] = ver
	body[1] = byte(flags >> 16)
	body[2] = byte(flags >> 8)
	body[3] = byte(flags)
	copy(body[4:], payload)
	return buildTestISOBMFFBox(typ, body)
}

func buildSyntheticHVCC(lumaBits, chromaBits int) []byte {
	b := make([]byte, 23)
	b[0] = 1 // configurationVersion
	b[17] = 0xF8 | byte((lumaBits-8)&0x07)
	b[18] = 0xF8 | byte((chromaBits-8)&0x07)
	return b
}

func buildSyntheticAV1C(profile byte, highBitDepth, twelveBit bool) []byte {
	b := make([]byte, 4)
	b[0] = 0x81 // marker=1, version=1
	b[1] = (profile & 0x07) << 5
	var f byte
	if highBitDepth {
		f |= 1 << 6
	}
	if twelveBit {
		f |= 1 << 5
	}
	b[2] = f
	return b
}

func TestProbeISOBMFFBitDepth(t *testing.T) {
	// 1. Direct hvcC / av1C payload parsers
	for _, tc := range []struct {
		luma, chroma, want int
	}{
		{8, 8, 8},
		{10, 8, 10},
		{10, 10, 10},
		{12, 12, 12},
	} {
		got, ok := parseHVCCBitDepth(buildSyntheticHVCC(tc.luma, tc.chroma))
		if !ok || got != tc.want {
			t.Fatalf("parseHVCCBitDepth(%d,%d) = (%d,%v), want (%d,true)", tc.luma, tc.chroma, got, ok, tc.want)
		}
	}
	for _, tc := range []struct {
		prof     byte
		hi, tw   bool
		wantBits int
	}{
		{0, false, false, 8},
		{0, true, false, 10},
		{2, true, true, 12},
	} {
		got, ok := parseAV1CBitDepth(buildSyntheticAV1C(tc.prof, tc.hi, tc.tw))
		if !ok || got != tc.wantBits {
			t.Fatalf("parseAV1CBitDepth(%d,%v,%v) = (%d,%v), want (%d,true)", tc.prof, tc.hi, tc.tw, got, ok, tc.wantBits)
		}
	}

	// 2. Full container with pitm=1 bound via ipma to 8-bit hvcC (prop #1) while item 2 uses 10-bit hvcC (prop #2).
	var ipco bytes.Buffer
	ipco.Write(buildTestISOBMFFBox("hvcC", buildSyntheticHVCC(8, 8)))
	ipco.Write(buildTestISOBMFFBox("hvcC", buildSyntheticHVCC(10, 10)))

	var ipmaBody bytes.Buffer
	_ = binary.Write(&ipmaBody, binary.BigEndian, uint32(2)) // 2 entries
	_ = binary.Write(&ipmaBody, binary.BigEndian, uint16(1)) // item 1
	ipmaBody.WriteByte(1)                                    // 1 assoc
	ipmaBody.WriteByte(0x80 | 1)                             // essential, prop #1 (8-bit)
	_ = binary.Write(&ipmaBody, binary.BigEndian, uint16(2)) // item 2
	ipmaBody.WriteByte(1)
	ipmaBody.WriteByte(0x80 | 2) // essential, prop #2 (10-bit)

	var pitmBody [2]byte
	binary.BigEndian.PutUint16(pitmBody[:], 1)

	iprp := buildTestISOBMFFBox("iprp", append(
		buildTestISOBMFFBox("ipco", ipco.Bytes()),
		buildTestISOBMFFFullBox("ipma", 0, 0, ipmaBody.Bytes())...,
	))
	meta := buildTestISOBMFFFullBox("meta", 0, 0, append(
		buildTestISOBMFFFullBox("pitm", 0, 0, pitmBody[:]),
		iprp...,
	))
	ftyp := buildTestISOBMFFBox("ftyp", []byte("heic\x00\x00\x00\x00mif1heic"))
	container := append(ftyp, meta...)

	if depth, ok := probeISOBMFFBitDepth(container, FormatHEIC); !ok || depth != 8 {
		t.Fatalf("primary 8-bit + aux 10-bit HEIC probed (%d,%v), want (8,true)", depth, ok)
	}
	if !isISOBMFF8Bit(container, FormatHEIC) {
		t.Fatal("expected isISOBMFF8Bit == true for 8-bit primary HEIC")
	}

	// Switch pitm to item 2 (10-bit) -> must detect 10-bit and reject 8-bit fast path.
	binary.BigEndian.PutUint16(pitmBody[:], 2)
	meta10 := buildTestISOBMFFFullBox("meta", 0, 0, append(
		buildTestISOBMFFFullBox("pitm", 0, 0, pitmBody[:]),
		iprp...,
	))
	container10 := append(bytes.Clone(ftyp), meta10...)
	if depth, ok := probeISOBMFFBitDepth(container10, FormatHEIC); !ok || depth != 10 {
		t.Fatalf("primary 10-bit HEIC probed (%d,%v), want (10,true)", depth, ok)
	}
	if isISOBMFF8Bit(container10, FormatHEIC) {
		t.Fatal("expected isISOBMFF8Bit == false for 10-bit primary HEIC")
	}

	// 3. Real encoded 8-bit HEIC & 10-bit HEIC & 8-bit AVIF round-trip verification.
	src8 := makeSampleImage(32, 32)
	var buf bytes.Buffer
	if err := heic.Encode(&buf, src8, heic.EncodeOptions{Quality: 75}); err != nil {
		t.Fatalf("heic.Encode 8-bit: %v", err)
	}
	if depth, ok := probeISOBMFFBitDepth(buf.Bytes(), FormatHEIC); !ok || depth != 8 {
		t.Fatalf("real 8-bit HEIC probe = (%d,%v), want (8,true)", depth, ok)
	}

	buf.Reset()
	if err := heic.Encode(&buf, src8, heic.EncodeOptions{Quality: 75, BitDepth: 10}); err != nil {
		t.Fatalf("heic.Encode 10-bit: %v", err)
	}
	if depth, ok := probeISOBMFFBitDepth(buf.Bytes(), FormatHEIC); !ok || depth != 10 {
		t.Fatalf("real 10-bit HEIC probe = (%d,%v), want (10,true)", depth, ok)
	}

	buf.Reset()
	if err := avif.Encode(&buf, src8, avif.EncodeOptions{Quality: 75, Speed: 8}); err != nil {
		t.Fatalf("avif.Encode 8-bit: %v", err)
	}
	if depth, ok := probeISOBMFFBitDepth(buf.Bytes(), FormatAVIF); !ok || depth != 8 {
		t.Fatalf("real 8-bit AVIF probe = (%d,%v), want (8,true)", depth, ok)
	}
}

// --- 2. DecodeFitProxy extended formats (TIFF, PSD, JXL, HEIC, AVIF) ---

func makeSolidColorImage(w, h int, c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	row := make([]byte, w*4)
	for x := 0; x < w; x++ {
		row[x*4+0] = c.R
		row[x*4+1] = c.G
		row[x*4+2] = c.B
		row[x*4+3] = c.A
	}
	for y := 0; y < h; y++ {
		copy(img.Pix[y*img.Stride:], row)
	}
	return img
}

func buildSimpleRGBPSD(w, h int, r, g, b byte) []byte {
	var out bytes.Buffer
	out.WriteString("8BPS")
	_ = binary.Write(&out, binary.BigEndian, uint16(1)) // PSD v1
	out.Write(make([]byte, 6))
	_ = binary.Write(&out, binary.BigEndian, uint16(3)) // 3 channels
	_ = binary.Write(&out, binary.BigEndian, uint32(h))
	_ = binary.Write(&out, binary.BigEndian, uint32(w))
	_ = binary.Write(&out, binary.BigEndian, uint16(8)) // 8-bit
	_ = binary.Write(&out, binary.BigEndian, uint16(3)) // RGB
	_ = binary.Write(&out, binary.BigEndian, uint32(0)) // ColorModeData
	_ = binary.Write(&out, binary.BigEndian, uint32(0)) // ImageResources
	_ = binary.Write(&out, binary.BigEndian, uint32(0)) // LayerMask
	_ = binary.Write(&out, binary.BigEndian, uint16(2)) // ZIP compression (tiny for uniform image!)

	planeSz := w * h
	plane := make([]byte, planeSz)
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	for _, val := range []byte{r, g, b} {
		for i := range plane {
			plane[i] = val
		}
		_, _ = zw.Write(plane)
	}
	_ = zw.Close()
	out.Write(zbuf.Bytes())
	return out.Bytes()
}

func TestDecodeFitProxyExtendedFormats(t *testing.T) {
	dir := t.TempDir()
	const w, h = 2400, 2000 // 4.8MP > fitProxyMinPixels (4.5MP)
	const maxSide = 1200
	wantR, wantG, wantB := uint8(40), uint8(150), uint8(220)
	src := makeSolidColorImage(w, h, color.NRGBA{R: wantR, G: wantG, B: wantB, A: 255})

	checkProxy := func(t *testing.T, path string, wantFmt Format) {
		t.Helper()
		asset, err := DecodeFitProxy(context.Background(), path, maxSide)
		if err != nil {
			t.Fatalf("DecodeFitProxy(%s) error: %v", filepath.Base(path), err)
		}
		if asset == nil {
			t.Fatalf("DecodeFitProxy(%s) returned nil, expected FitProxy asset", filepath.Base(path))
		}
		defer asset.Close()
		if !asset.IsFitProxy() {
			t.Fatalf("%s: expected IsFitProxy() == true", filepath.Base(path))
		}
		if asset.Format != wantFmt {
			t.Fatalf("%s: Format = %q, want %q", filepath.Base(path), asset.Format, wantFmt)
		}
		if asset.Width != w || asset.Height != h || asset.OrigWidth != w || asset.OrigHeight != h {
			t.Fatalf("%s: logical dims = %dx%d (orig %dx%d), want %dx%d", filepath.Base(path), asset.Width, asset.Height, asset.OrigWidth, asset.OrigHeight, w, h)
		}
		bw, bh := asset.Bitmap.Size()
		if bw != 1200 || bh != 1000 {
			t.Fatalf("%s: proxy bitmap dims = %dx%d, want 1200x1000", filepath.Base(path), bw, bh)
		}
		if asset.base != nil {
			off := asset.base.PixOffset(bw/2, bh/2)
			pr, pg, pb := asset.base.Pix[off], asset.base.Pix[off+1], asset.base.Pix[off+2]
			if absDiffU8(pr, wantR) > 12 || absDiffU8(pg, wantG) > 12 || absDiffU8(pb, wantB) > 12 {
				t.Fatalf("%s: center pixel = (%d,%d,%d), want ~(%d,%d,%d)", filepath.Base(path), pr, pg, pb, wantR, wantG, wantB)
			}
		}
	}

	// 1. PSD (>4.5MP)
	psdPath := filepath.Join(dir, "large.psd")
	if err := os.WriteFile(psdPath, buildSimpleRGBPSD(w, h, wantR, wantG, wantB), 0o644); err != nil {
		t.Fatal(err)
	}
	checkProxy(t, psdPath, FormatPSD)

	// 2. Single-page TIFF (>4.5MP)
	tifPath := filepath.Join(dir, "large.tif")
	var buf bytes.Buffer
	if err := tiff.Encode(&buf, src, &tiff.Options{Compression: tiff.Deflate, Predictor: true}); err != nil {
		t.Fatalf("tiff.Encode: %v", err)
	}
	if err := os.WriteFile(tifPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	checkProxy(t, tifPath, FormatTIFF)

	// 3. JXL (>4.5MP)
	jxlPath := filepath.Join(dir, "large.jxl")
	buf.Reset()
	if err := jxl.Encode(&buf, src, jxl.EncodeOptions{Quality: 85, Effort: 1}); err != nil {
		t.Fatalf("jxl.Encode: %v", err)
	}
	if err := os.WriteFile(jxlPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	checkProxy(t, jxlPath, FormatJXL)

	// 4. HEIC (>4.5MP)
	heicPath := filepath.Join(dir, "large.heic")
	buf.Reset()
	if err := heic.Encode(&buf, src, heic.EncodeOptions{Quality: 75}); err != nil {
		t.Fatalf("heic.Encode: %v", err)
	}
	if err := os.WriteFile(heicPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	checkProxy(t, heicPath, FormatHEIC)

	// 5. AVIF (>4.5MP)
	avifPath := filepath.Join(dir, "large.avif")
	buf.Reset()
	if err := avif.Encode(&buf, src, avif.EncodeOptions{Quality: 75, Speed: 8}); err != nil {
		t.Fatalf("avif.Encode: %v", err)
	}
	if err := os.WriteFile(avifPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	checkProxy(t, avifPath, FormatAVIF)
}

func absDiffU8(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

// --- 3. JXL thumbnail low-memory & embedded EXIF thumbnail fast-path ---

func TestJXLThumbLowMemAndExifFastPath(t *testing.T) {
	// Part A: Static JXL thumbnail via decodeJXLThumbLowMem returns accurate scaled pixels without retaining full float32.
	src := makeSolidColorImage(512, 384, color.NRGBA{R: 180, G: 70, B: 50, A: 255})
	var jxlBuf bytes.Buffer
	if err := jxl.Encode(&jxlBuf, src, jxl.EncodeOptions{Quality: 90, Effort: 1}); err != nil {
		t.Fatalf("jxl.Encode: %v", err)
	}
	rawCS := jxlBuf.Bytes()

	var mBefore, mAfter runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&mBefore)
	th, _, _, err := decodeJXLThumbLowMem(rawCS, 128)
	if err != nil {
		t.Fatalf("decodeJXLThumbLowMem: %v", err)
	}
	if th == nil || th.Rect.Dx() != 128 || th.Rect.Dy() != 96 {
		t.Fatalf("JXL thumb dims = %v, want 128x96", th.Bounds())
	}
	off := th.PixOffset(64, 48)
	if absDiffU8(th.Pix[off], 180) > 8 || absDiffU8(th.Pix[off+1], 70) > 8 || absDiffU8(th.Pix[off+2], 50) > 8 {
		t.Fatalf("JXL thumb center = (%d,%d,%d), want ~(180,70,50)", th.Pix[off], th.Pix[off+1], th.Pix[off+2])
	}
	runtime.GC()
	runtime.ReadMemStats(&mAfter)
	// Retained live heap growth after GC should be tiny (only the ~48KB thumbnail, never the full float32 buffer).
	if mAfter.HeapAlloc > mBefore.HeapAlloc+(4<<20) {
		t.Fatalf("unexpected retained heap growth after JXL thumb: +%d bytes", mAfter.HeapAlloc-mBefore.HeapAlloc)
	}

	// Part B: JXL container with an Exif box containing a distinct IFD1 JPEG thumbnail (green) proves
	// extractJXLExifThumb short-circuits JXL codestream decode!
	thumbSrc := makeSolidColorImage(160, 120, color.NRGBA{R: 20, G: 210, B: 40, A: 255})
	var thumbJPG bytes.Buffer
	if err := jpeg.Encode(&thumbJPG, thumbSrc, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	exifTIFF := buildMinimalExifWithIFD1Thumb(thumbJPG.Bytes())
	var jxlContainer bytes.Buffer
	// JXL signature box (12 bytes)
	jxlContainer.Write([]byte{0x00, 0x00, 0x00, 0x0C, 'J', 'X', 'L', ' ', 0x0D, 0x0A, 0x87, 0x0A})
	jxlContainer.Write(buildTestISOBMFFBox("ftyp", []byte("jxl \x00\x00\x00\x00jxl ")))
	jxlContainer.Write(buildTestISOBMFFBox("jxlc", rawCS))
	exifPayload := make([]byte, 4+len(exifTIFF))
	copy(exifPayload[4:], exifTIFF)
	jxlContainer.Write(buildTestISOBMFFBox("Exif", exifPayload))

	exTh, ok := extractJXLExifThumb(jxlContainer.Bytes(), 128)
	if !ok || exTh == nil {
		t.Fatal("expected extractJXLExifThumb to extract embedded IFD1 JPEG thumbnail from JXL container")
	}
	if exTh.Rect.Dx() != 128 || exTh.Rect.Dy() != 96 {
		t.Fatalf("EXIF fast-path JXL thumb dims = %v, want 128x96", exTh.Bounds())
	}
	off = exTh.PixOffset(64, 48)
	if exTh.Pix[off+1] < 180 || exTh.Pix[off] > 60 {
		t.Fatalf("expected green EXIF fast-path thumb, got (%d,%d,%d)", exTh.Pix[off], exTh.Pix[off+1], exTh.Pix[off+2])
	}
}

func buildMinimalExifWithIFD1Thumb(thumbJPG []byte) []byte {
	// Little-endian TIFF: Header(8) + IFD0(2+12+4=18) + IFD1(2+24+4=30) + thumbJPG
	const ifd0Off = 8
	const ifd1Off = ifd0Off + 2 + 12 + 4
	const thumbOff = ifd1Off + 2 + 2*12 + 4
	out := make([]byte, thumbOff+len(thumbJPG))
	copy(out[0:4], []byte{'I', 'I', 0x2A, 0x00})
	binary.LittleEndian.PutUint32(out[4:8], ifd0Off)
	// IFD0: 1 entry (Orientation=1), nextIFD = ifd1Off
	binary.LittleEndian.PutUint16(out[ifd0Off:ifd0Off+2], 1)
	binary.LittleEndian.PutUint16(out[ifd0Off+2:ifd0Off+4], 0x0112)
	binary.LittleEndian.PutUint16(out[ifd0Off+4:ifd0Off+6], 3)
	binary.LittleEndian.PutUint32(out[ifd0Off+6:ifd0Off+10], 1)
	binary.LittleEndian.PutUint16(out[ifd0Off+10:ifd0Off+12], 1)
	binary.LittleEndian.PutUint32(out[ifd0Off+14:ifd0Off+18], ifd1Off)
	// IFD1: 2 entries (0x0201 offset, 0x0202 length), nextIFD = 0
	binary.LittleEndian.PutUint16(out[ifd1Off:ifd1Off+2], 2)
	e0 := ifd1Off + 2
	binary.LittleEndian.PutUint16(out[e0:e0+2], 0x0201)
	binary.LittleEndian.PutUint16(out[e0+2:e0+4], 4)
	binary.LittleEndian.PutUint32(out[e0+4:e0+8], 1)
	binary.LittleEndian.PutUint32(out[e0+8:e0+12], thumbOff)
	e1 := e0 + 12
	binary.LittleEndian.PutUint16(out[e1:e1+2], 0x0202)
	binary.LittleEndian.PutUint16(out[e1+2:e1+4], 4)
	binary.LittleEndian.PutUint32(out[e1+4:e1+8], 1)
	binary.LittleEndian.PutUint32(out[e1+8:e1+12], uint32(len(thumbJPG)))
	copy(out[thumbOff:], thumbJPG)
	return out
}

// --- 4. OpenEXR B44 / B44A and DWAA / DWAB decompression ---

func halfFromB44Test(f float32) uint16 {
	return float32ToHalf(f)
}

func b44FromHalfTest(h uint16) uint16 {
	if h&0x7C00 == 0x7C00 {
		return 0x8000
	}
	if h&0x8000 != 0 {
		return ^h
	}
	return h | 0x8000
}

// packB44Block encodes a 4x4 half-float block into either 3 bytes (B44A flat) or 14 bytes (B44).
func packB44Block(s [16]uint16, flatFields bool) []byte {
	var t [16]uint16
	for i := range s {
		t[i] = b44FromHalfTest(s[i])
	}
	if flatFields {
		allEq := true
		for i := 1; i < 16; i++ {
			if t[i] != t[0] {
				allEq = false
				break
			}
		}
		if allEq {
			return []byte{byte(t[0] >> 8), byte(t[0]), 0xFC}
		}
	}
	// Find minimum shift in 0..13 such that all 15 running differences fit in [-32, +31].
	order := [15][2]int{
		{4, 0}, {8, 4}, {12, 8},
		{1, 0}, {5, 4}, {9, 8}, {13, 12},
		{2, 1}, {6, 5}, {10, 9}, {14, 13},
		{3, 2}, {7, 6}, {11, 10}, {15, 14},
	}
	var shift uint
	var r [15]uint32
	for shift = 0; shift <= 13; shift++ {
		var cur [16]int
		cur[0] = int(t[0])
		ok := true
		for i, pair := range order {
			diff := int(t[pair[0]]) - cur[pair[1]]
			// Round difference to nearest multiple of 1<<shift
			var q int
			if diff >= 0 {
				q = (diff + (1<<shift)/2) >> shift
			} else {
				q = -((-diff + (1<<shift)/2) >> shift)
			}
			if q < -32 || q > 31 {
				ok = false
				break
			}
			r[i] = uint32(q + 32)
			cur[pair[0]] = cur[pair[1]] + (q << shift)
		}
		if ok {
			break
		}
	}
	b := make([]byte, 14)
	b[0] = byte(t[0] >> 8)
	b[1] = byte(t[0])
	b[2] = byte((uint32(shift) << 2) | (r[0] >> 4))
	b[3] = byte((r[0] << 4) | (r[1] >> 2))
	b[4] = byte((r[1] << 6) | r[2])
	b[5] = byte((r[3] << 2) | (r[4] >> 4))
	b[6] = byte((r[4] << 4) | (r[5] >> 2))
	b[7] = byte((r[5] << 6) | r[6])
	b[8] = byte((r[7] << 2) | (r[8] >> 4))
	b[9] = byte((r[8] << 4) | (r[9] >> 2))
	b[10] = byte((r[9] << 6) | r[10])
	b[11] = byte((r[11] << 2) | (r[12] >> 4))
	b[12] = byte((r[12] << 4) | (r[13] >> 2))
	b[13] = byte((r[13] << 6) | r[14])
	return b
}

func buildTestEXRFile(w, h int, comp byte, chNames []string, chTypes []int, chunkPayloads [][]byte, linesPerChunk int) []byte {
	var out bytes.Buffer
	out.Write([]byte{0x76, 0x2F, 0x31, 0x01, 0x02, 0x00, 0x00, 0x00})
	writeAttr := func(name, typ string, val []byte) {
		out.WriteString(name)
		out.WriteByte(0)
		out.WriteString(typ)
		out.WriteByte(0)
		_ = binary.Write(&out, binary.LittleEndian, uint32(len(val)))
		out.Write(val)
	}
	var chVal bytes.Buffer
	for i, cn := range chNames {
		chVal.WriteString(cn)
		chVal.WriteByte(0)
		_ = binary.Write(&chVal, binary.LittleEndian, int32(chTypes[i]))
		_ = binary.Write(&chVal, binary.LittleEndian, uint32(0))
		_ = binary.Write(&chVal, binary.LittleEndian, int32(1))
		_ = binary.Write(&chVal, binary.LittleEndian, int32(1))
	}
	chVal.WriteByte(0)
	writeAttr("channels", "chlist", chVal.Bytes())
	writeAttr("compression", "compression", []byte{comp})
	var dw bytes.Buffer
	_ = binary.Write(&dw, binary.LittleEndian, [4]int32{0, 0, int32(w - 1), int32(h - 1)})
	writeAttr("dataWindow", "box2i", dw.Bytes())
	writeAttr("displayWindow", "box2i", dw.Bytes())
	out.WriteByte(0)

	tableStart := out.Len()
	off := uint64(tableStart + len(chunkPayloads)*8)
	for _, cp := range chunkPayloads {
		_ = binary.Write(&out, binary.LittleEndian, off)
		off += uint64(8 + len(cp))
	}
	for i, cp := range chunkPayloads {
		_ = binary.Write(&out, binary.LittleEndian, int32(i*linesPerChunk))
		_ = binary.Write(&out, binary.LittleEndian, uint32(len(cp)))
		out.Write(cp)
	}
	return out.Bytes()
}

func TestOpenEXRB44AndB44A(t *testing.T) {
	const w, h = 11, 9 // non-multiple of 4 on both axes to test edge clipping!
	// Channels sorted alphabetically per OpenEXR spec: A (FLOAT verbatim), B (HALF), G (HALF), R (HALF)
	chNames := []string{"A", "B", "G", "R"}
	chTypes := []int{exrPixelFloat, exrPixelHalf, exrPixelHalf, exrPixelHalf}

	srcR := make([]float32, w*h)
	srcG := make([]float32, w*h)
	srcB := make([]float32, w*h)
	srcA := make([]float32, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			// Top-left 4x4 block is completely flat (triggers B44A 3-byte block!), rest varies smoothly.
			if x < 4 && y < 4 {
				srcR[i] = 0.75
				srcG[i] = 0.25
				srcB[i] = 1.5
			} else {
				srcR[i] = float32(x) * 0.125
				srcG[i] = float32(y) * 0.25
				srcB[i] = -0.25 + float32(x+y)*0.05
			}
			srcA[i] = 0.5 + float32(x)/float32(w)*0.5
		}
	}

	for _, tc := range []struct {
		name string
		comp byte
		flat bool
	}{
		{"B44", exrCompB44, false},
		{"B44A", exrCompB44A, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var chunk bytes.Buffer
			// Channel 0: A (FLOAT verbatim)
			for i := 0; i < w*h; i++ {
				_ = binary.Write(&chunk, binary.LittleEndian, math.Float32bits(srcA[i]))
			}
			// Channels 1..3: B, G, R (HALF 4x4 B44/B44A blocks)
			for _, plane := range [][]float32{srcB, srcG, srcR} {
				for by := 0; by < h; by += 4 {
					for bx := 0; bx < w; bx += 4 {
						var blk [16]uint16
						for ry := 0; ry < 4; ry++ {
							sy := min(by+ry, h-1)
							for rx := 0; rx < 4; rx++ {
								sx := min(bx+rx, w-1)
								blk[ry*4+rx] = halfFromB44Test(plane[sy*w+sx])
							}
						}
						chunk.Write(packB44Block(blk, tc.flat))
					}
				}
			}
			exrBytes := buildTestEXRFile(w, h, tc.comp, chNames, chTypes, [][]byte{chunk.Bytes()}, 32)
			img, err := decodeEXRBytes(context.Background(), exrBytes)
			if err != nil {
				t.Fatalf("decodeEXRBytes(%s): %v", tc.name, err)
			}
			rad, ok := img.(*radiance.Image)
			if !ok || rad.W != w || rad.H != h || len(rad.A) != w*h {
				t.Fatalf("unexpected decoded EXR image: %T %dx%d", img, rad.W, rad.H)
			}
			for i := 0; i < w*h; i++ {
				if math.Abs(float64(rad.R[i]-srcR[i])) > 0.03 ||
					math.Abs(float64(rad.G[i]-srcG[i])) > 0.03 ||
					math.Abs(float64(rad.B[i]-srcB[i])) > 0.03 ||
					math.Abs(float64(rad.A[i]-srcA[i])) > 1e-5 {
					t.Fatalf("%s pixel %d mismatch: got (%.4f,%.4f,%.4f,%.4f), want (%.4f,%.4f,%.4f,%.4f)",
						tc.name, i, rad.R[i], rad.G[i], rad.B[i], rad.A[i], srcR[i], srcG[i], srcB[i], srcA[i])
				}
			}
		})
	}
}

func dwaForwardLinearToNonlinear(v float64) float32 {
	neg := v < 0
	av := math.Abs(v)
	var nl float64
	if av <= 1.0 {
		nl = math.Pow(av, 1.0/2.2)
	} else {
		nl = math.Log(av)/2.2 + 1.0
	}
	if neg {
		nl = -nl
	}
	return float32(nl)
}

func compressEXRBytesWithPred(raw []byte) []byte {
	// Inverse of reconstructEXRBytes: de-interleave even/odd bytes, then forward delta predictor.
	n := len(raw)
	pred := make([]byte, n)
	split := (n + 1) / 2
	for i := 0; i < split; i++ {
		pred[i] = raw[2*i]
		if split+i < n {
			pred[split+i] = raw[2*i+1]
		}
	}
	for i := n - 1; i >= 1; i-- {
		pred[i] = pred[i] - pred[i-1] + 128
	}
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	_, _ = zw.Write(pred)
	_ = zw.Close()
	return zbuf.Bytes()
}

func TestOpenEXRDWAAAndDWAB(t *testing.T) {
	// Test DWAA (32 lines/chunk) and DWAB (256 lines/chunk) with:
	// - R, G, B (HALF, LOSSY_DCT + CSC709 + nonlinear half + DEFLATE AC)
	// - A (HALF, RLE stream via zlib + OpenEXR RLE)
	// - Z (FLOAT, UNKNOWN stream via zlib)
	const w, h = 13, 11 // non-multiple of 8 (2x2 = 4 8x8 DCT blocks)
	chNames := []string{"A", "B", "G", "R", "Z"}
	chTypes := []int{exrPixelHalf, exrPixelHalf, exrPixelHalf, exrPixelHalf, exrPixelFloat}

	const wantR, wantG, wantB, wantA = 0.65, 0.35, 1.25, 0.75

	// Nonlinear RGB -> YCbCr (Rec. 709 forward matching csc709Inverse)
	nlR := dwaForwardLinearToNonlinear(wantR)
	nlG := dwaForwardLinearToNonlinear(wantG)
	nlB := dwaForwardLinearToNonlinear(wantB)
	yVal := 0.2126*nlR + 0.7152*nlG + 0.0722*nlB
	cbVal := (nlB - yVal) / 1.8556
	crVal := (nlR - yVal) / 1.5747

	nbx, nby := (w+7)/8, (h+7)/8
	nBlocks := nbx * nby // 4 blocks per component

	// For a constant 8x8 block, orthonormal 2D DCT has DC = 8*val and all 63 AC = 0!
	var dcRaw bytes.Buffer
	for _, compVal := range []float32{yVal, cbVal, crVal} {
		dcH := float32ToHalf(8.0 * compVal)
		for b := 0; b < nBlocks; b++ {
			_ = binary.Write(&dcRaw, binary.LittleEndian, dcH)
		}
	}
	dcCompressed := compressEXRBytesWithPred(dcRaw.Bytes())

	// AC stream: 3 components * nBlocks EOB markers (0xFF00), compressed with DEFLATE.
	acCount := 3 * nBlocks
	var acRaw bytes.Buffer
	for i := 0; i < acCount; i++ {
		_ = binary.Write(&acRaw, binary.LittleEndian, uint16(0xFF00))
	}
	var acZ bytes.Buffer
	zw := zlib.NewWriter(&acZ)
	_, _ = zw.Write(acRaw.Bytes())
	_ = zw.Close()
	acCompressed := acZ.Bytes()

	// RLE stream for A (HALF): 2 byte lanes, each w*h identical bytes -> simple literal/repeat RLE -> zlib.
	aHalf := float32ToHalf(wantA)
	nPx := w * h
	var rleEncoded bytes.Buffer
	writeRLERun := func(val byte, count int) {
		for count > 0 {
			n := min(count, 127)
			rleEncoded.WriteByte(byte(n - 1)) // positive count = repeat (count+1) times
			rleEncoded.WriteByte(val)
			count -= n
		}
	}
	writeRLERun(byte(aHalf&0xFF), nPx)
	writeRLERun(byte(aHalf>>8), nPx)
	rleUncomp := rleEncoded.Bytes()
	var rleZ bytes.Buffer
	zw = zlib.NewWriter(&rleZ)
	_, _ = zw.Write(rleUncomp)
	_ = zw.Close()
	rleCompressed := rleZ.Bytes()

	// UNKNOWN stream for Z (FLOAT): w*h float32 values (2.5) -> raw zlib.
	var unkRaw bytes.Buffer
	for i := 0; i < nPx; i++ {
		_ = binary.Write(&unkRaw, binary.LittleEndian, math.Float32bits(2.5))
	}
	var unkZ bytes.Buffer
	zw = zlib.NewWriter(&unkZ)
	_, _ = zw.Write(unkRaw.Bytes())
	_ = zw.Close()
	unkCompressed := unkZ.Bytes()

	// Build 88-byte DWA v1 chunk header + substreams.
	buildDWAChunk := func(version int64) []byte {
		var chunk bytes.Buffer
		hdr := [11]int64{
			version,
			int64(unkRaw.Len()),
			int64(len(unkCompressed)),
			int64(len(acCompressed)),
			int64(len(dcCompressed)),
			int64(len(rleCompressed)),
			int64(len(rleUncomp)),
			int64(nPx * 2),
			int64(acCount),
			int64(3 * nBlocks),
			dwaACDeflate,
		}
		for _, v := range hdr {
			_ = binary.Write(&chunk, binary.LittleEndian, uint64(v))
		}
		if version == 2 {
			// Write explicit v2 channel rules table
			var rtab bytes.Buffer
			addRule := func(name string, scheme byte, ci bool, csc int8) {
				rtab.WriteString(name)
				rtab.WriteByte(0)
				val := scheme << 2
				if ci {
					val |= 1
				}
				rtab.WriteByte(val)
				rtab.WriteByte(byte(csc))
			}
			addRule("R", dwaSchemeLossyDCT, true, 0)
			addRule("G", dwaSchemeLossyDCT, true, 1)
			addRule("B", dwaSchemeLossyDCT, true, 2)
			addRule("A", dwaSchemeRLE, true, -1)
			_ = binary.Write(&chunk, binary.LittleEndian, uint16(2+rtab.Len()))
			chunk.Write(rtab.Bytes())
		}
		chunk.Write(unkCompressed)
		chunk.Write(acCompressed)
		chunk.Write(dcCompressed)
		chunk.Write(rleCompressed)
		return chunk.Bytes()
	}

	for _, tc := range []struct {
		name  string
		comp  byte
		ver   int64
		lines int
	}{
		{"DWAA_v1", exrCompDWAA, 1, 32},
		{"DWAB_v2", exrCompDWAB, 2, 256},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exrBytes := buildTestEXRFile(w, h, tc.comp, chNames, chTypes, [][]byte{buildDWAChunk(tc.ver)}, tc.lines)
			img, err := decodeEXRBytes(context.Background(), exrBytes)
			if err != nil {
				t.Fatalf("decodeEXRBytes(%s): %v", tc.name, err)
			}
			rad, ok := img.(*radiance.Image)
			if !ok || rad.W != w || rad.H != h || len(rad.A) != w*h {
				t.Fatalf("unexpected decoded DWA EXR: %T %dx%d", img, rad.W, rad.H)
			}
			for i := 0; i < w*h; i++ {
				if math.Abs(float64(rad.R[i]-wantR)) > 0.02 ||
					math.Abs(float64(rad.G[i]-wantG)) > 0.02 ||
					math.Abs(float64(rad.B[i]-wantB)) > 0.02 ||
					math.Abs(float64(rad.A[i]-wantA)) > 0.005 {
					t.Fatalf("%s pixel %d = (%.4f,%.4f,%.4f,%.4f), want ~(%.4f,%.4f,%.4f,%.4f)",
						tc.name, i, rad.R[i], rad.G[i], rad.B[i], rad.A[i], wantR, wantG, wantB, wantA)
				}
			}
		})
	}

	// Malformed DWA header safety test (negative size / unsupported version)
	badChunk := make([]byte, 88)
	binary.LittleEndian.PutUint64(badChunk[0:8], 99) // unsupported version
	badEXR := buildTestEXRFile(8, 8, exrCompDWAA, []string{"B", "G", "R"}, []int{1, 1, 1}, [][]byte{badChunk}, 32)
	if _, err := decodeEXRBytes(context.Background(), badEXR); err == nil {
		t.Fatal("expected error for malformed DWA version 99")
	}

	// Verify non-zero AC frequency + 0xFF00|run zero-run RLE + orthonormal 8x8 IDCT round-trip on an 8x8 ramp.
	t.Run("DWAA_NonZeroAC_ZigZag_ZeroRun", func(t *testing.T) {
		var spatial [64]float32
		for y := 0; y < 8; y++ {
			for x := 0; x < 8; x++ {
				// Smooth horizontal+vertical ramp in nonlinear half space [0.2 .. 0.9]
				spatial[y*8+x] = 0.2 + 0.05*float32(x) + 0.04*float32(y)
			}
		}
		// Forward orthonormal 2D DCT-II
		var coeffs [64]float32
		for v := 0; v < 8; v++ {
			av := float64(0.5)
			if v == 0 {
				av = 1.0 / math.Sqrt(8)
			}
			for u := 0; u < 8; u++ {
				au := float64(0.5)
				if u == 0 {
					au = 1.0 / math.Sqrt(8)
				}
				var sum float64
				for y := 0; y < 8; y++ {
					cy := math.Cos(math.Pi * float64(2*y+1) * float64(v) / 16.0)
					for x := 0; x < 8; x++ {
						cx := math.Cos(math.Pi * float64(2*x+1) * float64(u) / 16.0)
						sum += float64(spatial[y*8+x]) * cx * cy
					}
				}
				coeffs[v*8+u] = float32(au * av * sum)
			}
		}
		// Pack single grayscale Y channel (LOSSY_DCT, cscIdx=-1, nonlinear=true)
		dcH := float32ToHalf(coeffs[0])
		var dcRaw bytes.Buffer
		_ = binary.Write(&dcRaw, binary.LittleEndian, dcH)
		dcComp := compressEXRBytesWithPred(dcRaw.Bytes())

		var acSyms []uint16
		zeroRun := 0
		for zi := 1; zi < 64; zi++ {
			val := coeffs[dwaZigZag[zi]]
			hVal := float32ToHalf(val)
			if math.Abs(float64(val)) < 1e-4 || hVal&0x7FFF == 0 {
				zeroRun++
				continue
			}
			if zeroRun > 0 {
				acSyms = append(acSyms, 0xFF00|uint16(zeroRun))
				zeroRun = 0
			}
			acSyms = append(acSyms, hVal)
		}
		acSyms = append(acSyms, 0xFF00) // EOB
		var acRaw bytes.Buffer
		for _, s := range acSyms {
			_ = binary.Write(&acRaw, binary.LittleEndian, s)
		}
		var acZ bytes.Buffer
		zw := zlib.NewWriter(&acZ)
		_, _ = zw.Write(acRaw.Bytes())
		_ = zw.Close()

		var chunk bytes.Buffer
		hdr := [11]int64{
			1, 0, 0,
			int64(acZ.Len()), int64(len(dcComp)),
			0, 0, 0,
			int64(len(acSyms)), 1,
			dwaACDeflate,
		}
		for _, v := range hdr {
			_ = binary.Write(&chunk, binary.LittleEndian, uint64(v))
		}
		chunk.Write(acZ.Bytes())
		chunk.Write(dcComp)

		exrBytes := buildTestEXRFile(8, 8, exrCompDWAA, []string{"Y"}, []int{exrPixelHalf}, [][]byte{chunk.Bytes()}, 32)
		img, err := decodeEXRBytes(context.Background(), exrBytes)
		if err != nil {
			t.Fatalf("decodeEXRBytes(DWAA AC): %v", err)
		}
		rad := img.(*radiance.Image)
		for i := 0; i < 64; i++ {
			wantLin := math.Pow(float64(spatial[i]), 2.2)
			if math.Abs(float64(rad.R[i])-wantLin) > 0.015 {
				t.Fatalf("AC ramp px %d = %.4f, want %.4f", i, rad.R[i], wantLin)
			}
		}
	})
}

// --- 5. PSD Section 3 Layer & Mask Information compositing fallback ---

type testPSDLayer struct {
	top, left, bottom, right int
	r, g, b, a               byte
	opacity                  byte
	hidden                   bool
	comp                     uint16 // 0=raw, 1=RLE, 2=ZIP
	sectionDivider           int    // 0=normal, 1=folder header, 3=folder bound
}

func buildLayeredPSDWithoutComposite(ver uint16, w, h int, layers []testPSDLayer, includePlaceholderComposite bool, setVersionNoMerged bool) []byte {
	var out bytes.Buffer
	out.WriteString("8BPS")
	_ = binary.Write(&out, binary.BigEndian, ver)
	out.Write(make([]byte, 6))
	_ = binary.Write(&out, binary.BigEndian, uint16(3)) // RGB
	_ = binary.Write(&out, binary.BigEndian, uint32(h))
	_ = binary.Write(&out, binary.BigEndian, uint32(w))
	_ = binary.Write(&out, binary.BigEndian, uint16(8)) // 8-bit
	_ = binary.Write(&out, binary.BigEndian, uint16(3)) // RGB
	_ = binary.Write(&out, binary.BigEndian, uint32(0)) // ColorModeData

	// Section 2: Image Resources (optional Resource ID 1057 Version Info with hasRealMergedData=0)
	var res bytes.Buffer
	if setVersionNoMerged {
		res.WriteString("8BIM")
		_ = binary.Write(&res, binary.BigEndian, uint16(1057))
		res.Write([]byte{0, 0}) // empty Pascal name (padded to 2)
		var vblk [8]byte
		binary.BigEndian.PutUint32(vblk[0:4], 1) // version=1
		vblk[4] = 0                              // hasRealMergedData=0 ("Maximize Compatibility = Off")
		_ = binary.Write(&res, binary.BigEndian, uint32(len(vblk)))
		res.Write(vblk[:])
	}
	_ = binary.Write(&out, binary.BigEndian, uint32(res.Len()))
	out.Write(res.Bytes())

	// Section 3: Layer and Mask Information
	var layerInfo bytes.Buffer
	_ = binary.Write(&layerInfo, binary.BigEndian, int16(-len(layers)))

	encodeChan := func(val byte, lw, lh int, comp uint16) []byte {
		var cb bytes.Buffer
		_ = binary.Write(&cb, binary.BigEndian, comp)
		if lw <= 0 || lh <= 0 {
			return cb.Bytes()
		}
		plane := bytes.Repeat([]byte{val}, lw*lh)
		switch comp {
		case 0:
			cb.Write(plane)
		case 1:
			// Simple RLE PackBits per row
			var rows [][]byte
			for y := 0; y < lh; y++ {
				var rbuf bytes.Buffer
				rem := lw
				for rem > 0 {
					n := min(rem, 128)
					rbuf.WriteByte(byte(int8(1 - n)))
					rbuf.WriteByte(val)
					rem -= n
				}
				rows = append(rows, rbuf.Bytes())
			}
			for _, r := range rows {
				if ver == 2 {
					_ = binary.Write(&cb, binary.BigEndian, uint32(len(r)))
				} else {
					_ = binary.Write(&cb, binary.BigEndian, uint16(len(r)))
				}
			}
			for _, r := range rows {
				cb.Write(r)
			}
		case 2:
			zw := zlib.NewWriter(&cb)
			_, _ = zw.Write(plane)
			_ = zw.Close()
		}
		return cb.Bytes()
	}

	var allChPayloads [][]byte
	for _, ly := range layers {
		lw := ly.right - ly.left
		lh := ly.bottom - ly.top
		chIDs := []int16{-1, 0, 1, 2}
		chVals := []byte{ly.a, ly.r, ly.g, ly.b}
		var payloads [][]byte
		for idx := range chIDs {
			payloads = append(payloads, encodeChan(chVals[idx], lw, lh, ly.comp))
		}
		allChPayloads = append(allChPayloads, payloads...)

		_ = binary.Write(&layerInfo, binary.BigEndian, int32(ly.top))
		_ = binary.Write(&layerInfo, binary.BigEndian, int32(ly.left))
		_ = binary.Write(&layerInfo, binary.BigEndian, int32(ly.bottom))
		_ = binary.Write(&layerInfo, binary.BigEndian, int32(ly.right))
		_ = binary.Write(&layerInfo, binary.BigEndian, uint16(len(chIDs)))
		for idx, id := range chIDs {
			_ = binary.Write(&layerInfo, binary.BigEndian, id)
			if ver == 2 {
				_ = binary.Write(&layerInfo, binary.BigEndian, uint64(len(payloads[idx])))
			} else {
				_ = binary.Write(&layerInfo, binary.BigEndian, uint32(len(payloads[idx])))
			}
		}
		layerInfo.WriteString("8BIMnorm")
		layerInfo.WriteByte(ly.opacity)
		layerInfo.WriteByte(0) // clipping
		var flags byte
		if ly.hidden {
			flags |= 0x02
		}
		layerInfo.WriteByte(flags)
		layerInfo.WriteByte(0) // filler

		// Extra data: mask(0) + blend(0) + name("L") + optional lsct
		var extra bytes.Buffer
		_ = binary.Write(&extra, binary.BigEndian, uint32(0)) // mask
		_ = binary.Write(&extra, binary.BigEndian, uint32(0)) // blend
		extra.Write([]byte{1, 'L', 0, 0})                     // padded to 4
		if ly.sectionDivider != 0 {
			extra.WriteString("8BIMlsct")
			_ = binary.Write(&extra, binary.BigEndian, uint32(4))
			_ = binary.Write(&extra, binary.BigEndian, uint32(ly.sectionDivider))
		}
		_ = binary.Write(&layerInfo, binary.BigEndian, uint32(extra.Len()))
		layerInfo.Write(extra.Bytes())
	}
	for _, p := range allChPayloads {
		layerInfo.Write(p)
	}
	if layerInfo.Len()&1 == 1 {
		layerInfo.WriteByte(0)
	}

	var sec3 bytes.Buffer
	if ver == 2 {
		_ = binary.Write(&sec3, binary.BigEndian, uint64(layerInfo.Len()))
	} else {
		_ = binary.Write(&sec3, binary.BigEndian, uint32(layerInfo.Len()))
	}
	sec3.Write(layerInfo.Bytes())
	_ = binary.Write(&sec3, binary.BigEndian, uint32(0)) // Global layer mask info

	if ver == 2 {
		_ = binary.Write(&out, binary.BigEndian, uint64(sec3.Len()))
	} else {
		_ = binary.Write(&out, binary.BigEndian, uint32(sec3.Len()))
	}
	out.Write(sec3.Bytes())

	// Section 4: either omitted completely OR all-white placeholder composite
	if includePlaceholderComposite {
		_ = binary.Write(&out, binary.BigEndian, uint16(0)) // Raw
		out.Write(bytes.Repeat([]byte{255}, w*h*3))
	}
	return out.Bytes()
}

func TestPSDLayerCompositeFallback(t *testing.T) {
	// Bottom: opaque red (200, 0, 0) covering full 16x16 (Raw)
	// Middle: 50% opacity green (0, 200, 0) covering [4..12, 4..12) (RLE PackBits)
	// Hidden group containing bright blue (0, 0, 255) (ZIP) -> MUST BE SKIPPED!
	// Top hidden standalone yellow layer -> MUST BE SKIPPED!
	layers := []testPSDLayer{
		{top: 0, left: 0, bottom: 16, right: 16, r: 200, g: 0, b: 0, a: 255, opacity: 255, comp: 0},
		{top: 4, left: 4, bottom: 12, right: 12, r: 0, g: 200, b: 0, a: 255, opacity: 128, comp: 1},
		{top: 0, left: 0, bottom: 0, right: 0, opacity: 255, sectionDivider: 3},
		{top: 0, left: 0, bottom: 16, right: 16, r: 0, g: 0, b: 255, a: 255, opacity: 255, comp: 2},
		{top: 0, left: 0, bottom: 0, right: 0, opacity: 255, hidden: true, sectionDivider: 1},
		{top: 0, left: 0, bottom: 16, right: 16, r: 255, g: 255, b: 0, a: 255, opacity: 255, hidden: true, comp: 0},
	}

	verify := func(t *testing.T, psdData []byte) {
		t.Helper()
		rgba, depth, _, _, err := decodePSDRGBA(context.Background(), psdData)
		if err != nil {
			t.Fatalf("decodePSDRGBA failed: %v", err)
		}
		if depth != 8 || rgba.Rect.Dx() != 16 || rgba.Rect.Dy() != 16 {
			t.Fatalf("unexpected PSD output: depth=%d rect=%v", depth, rgba.Rect)
		}
		// Corner (1,1): pure red (200, 0, 0, 255)
		c := rgba.RGBAAt(1, 1)
		if absDiffU8(c.R, 200) > 2 || c.G > 2 || c.B > 2 || c.A != 255 {
			t.Fatalf("corner (1,1) = %v, want ~(200,0,0,255)", c)
		}
		// Center (8,8): 50% green over red -> ~(100, 100, 0, 255)
		mid := rgba.RGBAAt(8, 8)
		if absDiffU8(mid.R, 100) > 3 || absDiffU8(mid.G, 100) > 3 || mid.B > 2 || mid.A != 255 {
			t.Fatalf("center (8,8) = %v, want ~(100,100,0,255)", mid)
		}
	}

	t.Run("PSD_MissingComposite", func(t *testing.T) {
		verify(t, buildLayeredPSDWithoutComposite(1, 16, 16, layers, false, false))
	})
	t.Run("PSD_MaximizeCompatOff_Resource1057", func(t *testing.T) {
		verify(t, buildLayeredPSDWithoutComposite(1, 16, 16, layers, true, true))
	})
	t.Run("PSB_v2_MissingComposite", func(t *testing.T) {
		verify(t, buildLayeredPSDWithoutComposite(2, 16, 16, layers, false, false))
	})
}

// --- 6. Multi-page BigTIFF (0x002B, 8-byte offsets, 20-byte IFD entries) ---

type bigTIFFPageSpec struct {
	w, h   int
	r, g, b byte
	orient uint16
	icc    []byte
}

func buildTestBigTIFF(bo binary.ByteOrder, pages []bigTIFFPageSpec) []byte {
	var out bytes.Buffer
	if bo == binary.LittleEndian {
		out.Write([]byte{'I', 'I', 0x2B, 0x00, 0x08, 0x00, 0x00, 0x00})
	} else {
		out.Write([]byte{'M', 'M', 0x00, 0x2B, 0x00, 0x08, 0x00, 0x00})
	}
	_ = binary.Write(&out, bo, uint64(0)) // placeholder first IFD offset

	ifdPositions := make([]uint64, len(pages))
	nextPtrPositions := make([]int, len(pages))

	for pi, pg := range pages {
		// Write uncompressed RGB strip payload
		if out.Len()&1 == 1 {
			out.WriteByte(0)
		}
		stripOff := uint64(out.Len())
		strip := make([]byte, pg.w*pg.h*3)
		for i := 0; i < pg.w*pg.h; i++ {
			strip[i*3+0] = pg.r
			strip[i*3+1] = pg.g
			strip[i*3+2] = pg.b
		}
		out.Write(strip)

		var iccOff uint64
		if len(pg.icc) > 0 {
			if out.Len()&1 == 1 {
				out.WriteByte(0)
			}
			iccOff = uint64(out.Len())
			out.Write(pg.icc)
		}

		// Write BitsPerSample [8, 8, 8] inline (6 bytes <= 8 bytes in BigTIFF!)
		if out.Len()&1 == 1 {
			out.WriteByte(0)
		}
		ifdPositions[pi] = uint64(out.Len())

		type bEnt struct {
			tag   uint16
			typ   uint16
			count uint64
			val   [8]byte
		}
		var ents []bEnt
		addU64 := func(tag, typ uint16, v uint64) {
			var f [8]byte
			switch typ {
			case 3:
				bo.PutUint16(f[0:2], uint16(v))
			case 4:
				bo.PutUint32(f[0:4], uint32(v))
			case 16:
				bo.PutUint64(f[0:8], v)
			}
			ents = append(ents, bEnt{tag: tag, typ: typ, count: 1, val: f})
		}
		addU64(256, 4, uint64(pg.w)) // ImageWidth
		addU64(257, 4, uint64(pg.h)) // ImageLength
		var bpsVal [8]byte
		bo.PutUint16(bpsVal[0:2], 8)
		bo.PutUint16(bpsVal[2:4], 8)
		bo.PutUint16(bpsVal[4:6], 8)
		ents = append(ents, bEnt{tag: 258, typ: 3, count: 3, val: bpsVal}) // BitsPerSample
		addU64(259, 3, 1)                                                  // Compression = None
		addU64(262, 3, 2)                                                  // Photometric = RGB
		addU64(273, 16, stripOff)                                          // StripOffsets (LONG8!)
		if pg.orient > 0 {
			addU64(274, 3, uint64(pg.orient))
		}
		addU64(277, 3, 3)                  // SamplesPerPixel = 3
		addU64(278, 4, uint64(pg.h))       // RowsPerStrip
		addU64(279, 16, uint64(len(strip))) // StripByteCounts (LONG8!)
		if len(pg.icc) > 0 {
			var f [8]byte
			bo.PutUint64(f[0:8], iccOff)
			ents = append(ents, bEnt{tag: 34675, typ: 7, count: uint64(len(pg.icc)), val: f})
		}

		_ = binary.Write(&out, bo, uint64(len(ents)))
		for _, e := range ents {
			_ = binary.Write(&out, bo, e.tag)
			_ = binary.Write(&out, bo, e.typ)
			_ = binary.Write(&out, bo, e.count)
			out.Write(e.val[:])
		}
		nextPtrPositions[pi] = out.Len()
		_ = binary.Write(&out, bo, uint64(0)) // next IFD placeholder
	}

	res := out.Bytes()
	bo.PutUint64(res[8:16], ifdPositions[0])
	for pi := 0; pi+1 < len(pages); pi++ {
		bo.PutUint64(res[nextPtrPositions[pi]:nextPtrPositions[pi]+8], ifdPositions[pi+1])
	}
	return res
}

func TestBigTIFFMultiPage(t *testing.T) {
	dir := t.TempDir()
	p3ICC := radiance.DisplayP3ICCBytes()
	pages := []bigTIFFPageSpec{
		{w: 16, h: 12, r: 220, g: 40, b: 30, orient: 1},
		{w: 20, h: 10, r: 30, g: 190, b: 60, orient: 6}, // 90 deg CW -> displayed 10x20!
		{w: 12, h: 12, r: 40, g: 80, b: 230, orient: 1, icc: p3ICC},
	}

	for _, tc := range []struct {
		name string
		bo   binary.ByteOrder
	}{
		{"LittleEndian", binary.LittleEndian},
		{"BigEndian", binary.BigEndian},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := buildTestBigTIFF(tc.bo, pages)
			path := filepath.Join(dir, "multi_"+tc.name+".btf")
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}

			if got := Sniff(data, path); got != FormatTIFF {
				t.Fatalf("Sniff(BigTIFF %s) = %q, want %q", tc.name, got, FormatTIFF)
			}
			offs, bo := listBigTIFFIFDOffsets(data)
			if bo != tc.bo || len(offs) != 3 {
				t.Fatalf("listBigTIFFIFDOffsets = (%d, %v), want 3", len(offs), bo)
			}

			asset, err := Decode(context.Background(), path)
			if err != nil {
				t.Fatalf("Decode(BigTIFF): %v", err)
			}
			defer asset.Close()
			if asset.FormatLabel != "BigTIFF" || !asset.HasPages() || asset.PageCount != 3 || asset.PageIndex != 0 {
				t.Fatalf("unexpected BigTIFF page 0 meta: label=%q pages=%d idx=%d", asset.FormatLabel, asset.PageCount, asset.PageIndex)
			}
			if asset.Width != 16 || asset.Height != 12 {
				t.Fatalf("page 0 dims = %dx%d, want 16x12", asset.Width, asset.Height)
			}
			if asset.base != nil {
				c := asset.base.RGBAAt(8, 6)
				if absDiffU8(c.R, 220) > 4 || absDiffU8(c.G, 40) > 4 || absDiffU8(c.B, 30) > 4 {
					t.Fatalf("page 0 pixel = %v, want ~(220,40,30)", c)
				}
			}

			// Page 1: 20x10 with Orientation=6 -> rotated 10x20 green
			p1, err := asset.LoadPage(1)
			if err != nil {
				t.Fatalf("LoadPage(1): %v", err)
			}
			defer p1.Close()
			if p1.PageIndex != 1 || p1.PageCount != 3 || p1.Width != 10 || p1.Height != 20 {
				t.Fatalf("page 1 = idx:%d cnt:%d %dx%d, want idx:1 cnt:3 10x20", p1.PageIndex, p1.PageCount, p1.Width, p1.Height)
			}
			if p1.base != nil {
				c := p1.base.RGBAAt(5, 10)
				if absDiffU8(c.R, 30) > 4 || absDiffU8(c.G, 190) > 4 || absDiffU8(c.B, 60) > 4 {
					t.Fatalf("page 1 pixel = %v, want ~(30,190,60)", c)
				}
			}

			// Page 2: embedded Display P3 ICC
			p2, err := asset.LoadPage(2)
			if err != nil {
				t.Fatalf("LoadPage(2): %v", err)
			}
			defer p2.Close()
			if p2.PageIndex != 2 || p2.Width != 12 || p2.Height != 12 {
				t.Fatalf("page 2 = idx:%d %dx%d, want idx:2 12x12", p2.PageIndex, p2.Width, p2.Height)
			}

			// DecodeSourcePage(1) & DecodeThumbnail
			src1, fmt1, err := DecodeSourcePage(context.Background(), path, 1)
			if err != nil || fmt1 != FormatTIFF || src1.Bounds().Dx() != 10 || src1.Bounds().Dy() != 20 {
				t.Fatalf("DecodeSourcePage(1) = (%v, %q, %v), want 10x20 TIFF", src1, fmt1, err)
			}
			th, err := DecodeThumbnail(context.Background(), path, 128)
			if err != nil || th == nil || th.Rect.Dx() != 16 || th.Rect.Dy() != 12 {
				t.Fatalf("DecodeThumbnail(BigTIFF) = (%v, %v), want 16x12", th, err)
			}
		})
	}
}
