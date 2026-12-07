package editor

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
	"golang.org/x/image/webp"
)

func TestWebPLosslessRoundtrip(t *testing.T) {
	cases := []struct {
		name string
		img  *image.NRGBA
	}{
		{
			name: "1x1_opaque",
			img: func() *image.NRGBA {
				m := image.NewNRGBA(image.Rect(0, 0, 1, 1))
				m.SetNRGBA(0, 0, color.NRGBA{R: 123, G: 45, B: 67, A: 255})
				return m
			}(),
		},
		{
			name: "solid_color",
			img: func() *image.NRGBA {
				m := image.NewNRGBA(image.Rect(0, 0, 17, 13))
				for y := 0; y < 13; y++ {
					for x := 0; x < 17; x++ {
						m.SetNRGBA(x, y, color.NRGBA{R: 20, G: 180, B: 240, A: 255})
					}
				}
				return m
			}(),
		},
		{
			name: "two_color_checker",
			img: func() *image.NRGBA {
				m := image.NewNRGBA(image.Rect(0, 0, 19, 15))
				for y := 0; y < 15; y++ {
					for x := 0; x < 19; x++ {
						if (x+y)%2 == 0 {
							m.SetNRGBA(x, y, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
						} else {
							m.SetNRGBA(x, y, color.NRGBA{R: 200, G: 210, B: 220, A: 255})
						}
					}
				}
				return m
			}(),
		},
		{
			name: "full_gradient_alpha",
			img: func() *image.NRGBA {
				m := image.NewNRGBA(image.Rect(0, 0, 67, 53))
				for y := 0; y < 53; y++ {
					for x := 0; x < 67; x++ {
						m.SetNRGBA(x, y, color.NRGBA{
							R: uint8((x * 7 + y * 3) & 0xFF),
							G: uint8((y * 11 + x) & 0xFF),
							B: uint8(((x ^ y) * 5) & 0xFF),
							A: uint8((x*3 + y*5) & 0xFF),
						})
					}
				}
				return m
			}(),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			encoded, err := EncodeWebPLossless(tc.img)
			if err != nil {
				t.Fatalf("EncodeWebPLossless failed: %v", err)
			}
			dec, err := webp.Decode(bytes.NewReader(encoded))
			if err != nil {
				t.Fatalf("webp.Decode failed: %v", err)
			}
			got := toNRGBA(dec)
			if got.Bounds() != tc.img.Bounds() {
				t.Fatalf("bounds mismatch: got %v want %v", got.Bounds(), tc.img.Bounds())
			}
			for y := 0; y < tc.img.Bounds().Dy(); y++ {
				for x := 0; x < tc.img.Bounds().Dx(); x++ {
					a := tc.img.NRGBAAt(x, y)
					b := got.NRGBAAt(x, y)
					if a != b {
						t.Fatalf("pixel mismatch at (%d,%d): got %+v want %+v", x, y, b, a)
					}
				}
			}
		})
	}
}

func TestTIFFAndBMPExportAndResize(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 80, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 80; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 3), G: uint8(y * 6), B: 120, A: 255})
		}
	}

	rec := NewRecipe()
	rec.ResizeW = 40
	rec.ResizeH = 20
	out := RenderOutput(src, rec, 0, nil)
	if out.Bounds().Dx() != 40 || out.Bounds().Dy() != 20 {
		t.Fatalf("expected resized 40x20, got %dx%d", out.Bounds().Dx(), out.Bounds().Dy())
	}

	tiffBytes, err := EncodeBytesWithQuality(out, ".tif", 90)
	if err != nil {
		t.Fatalf("TIFF encode failed: %v", err)
	}
	if dec, err := tiff.Decode(bytes.NewReader(tiffBytes)); err != nil || dec.Bounds().Dx() != 40 || dec.Bounds().Dy() != 20 {
		t.Fatalf("TIFF decode mismatch: err=%v bounds=%v", err, dec)
	}

	bmpBytes, err := EncodeBytesWithQuality(out, ".bmp", 90)
	if err != nil {
		t.Fatalf("BMP encode failed: %v", err)
	}
	if dec, err := bmp.Decode(bytes.NewReader(bmpBytes)); err != nil || dec.Bounds().Dx() != 40 || dec.Bounds().Dy() != 20 {
		t.Fatalf("BMP decode mismatch: err=%v bounds=%v", err, dec)
	}
}

func makeMinimalTIFF(orient uint16, includeOrient bool) []byte {
	// Little-endian TIFF with Make="Cam" and optional Orientation
	var entries int
	if includeOrient {
		entries = 2
	} else {
		entries = 1
	}
	makeOffset := uint32(8 + 2 + entries*12 + 4)
	buf := make([]byte, int(makeOffset)+4)
	copy(buf[0:4], []byte{'I', 'I', 0x2A, 0x00})
	binary.LittleEndian.PutUint32(buf[4:8], 8)
	binary.LittleEndian.PutUint16(buf[8:10], uint16(entries))
	pos := 10
	// Tag 0x010F Make = "Cam\0"
	binary.LittleEndian.PutUint16(buf[pos:pos+2], 0x010F)
	binary.LittleEndian.PutUint16(buf[pos+2:pos+4], 2)
	binary.LittleEndian.PutUint32(buf[pos+4:pos+8], 4)
	binary.LittleEndian.PutUint32(buf[pos+8:pos+12], makeOffset)
	pos += 12
	if includeOrient {
		binary.LittleEndian.PutUint16(buf[pos:pos+2], 0x0112)
		binary.LittleEndian.PutUint16(buf[pos+2:pos+4], 3)
		binary.LittleEndian.PutUint32(buf[pos+4:pos+8], 1)
		binary.LittleEndian.PutUint16(buf[pos+8:pos+10], orient)
		pos += 12
	}
	copy(buf[makeOffset:], []byte("Cam\x00"))
	return buf
}

func TestMetadataPreserveAcrossFormats(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 16, 12))
	img.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 10, B: 20, A: 255})

	fakeICC := make([]byte, 140)
	copy(fakeICC[36:40], []byte("acsp"))
	meta := SourceMetadata{
		EXIF: makeMinimalTIFF(6, true),
		XMP:  []byte(`<x:xmpmeta>test</x:xmpmeta>`),
		ICC:  fakeICC,
	}

	for _, ext := range []string{".jpg", ".png", ".webp"} {
		t.Run(ext, func(t *testing.T) {
			encoded, err := EncodeWithOptions(img, ext, ExportOptions{
				Quality:          90,
				PreserveMetadata: true,
				Metadata:         meta,
			})
			if err != nil {
				t.Fatalf("EncodeWithOptions(%s) failed: %v", ext, err)
			}
			got := ExtractMetadata(encoded)
			if len(got.EXIF) == 0 {
				t.Fatalf("%s: EXIF lost", ext)
			}
			if orient := readTIFFOrientationQuick(got.EXIF); orient != 1 {
				t.Fatalf("%s: expected EXIF Orientation reset to 1, got %d", ext, orient)
			}
			if !bytes.Equal(got.XMP, meta.XMP) {
				t.Fatalf("%s: XMP mismatch: got %q", ext, got.XMP)
			}
			if !bytes.Equal(got.ICC, meta.ICC) {
				t.Fatalf("%s: ICC mismatch: len got %d want %d", ext, len(got.ICC), len(meta.ICC))
			}
		})
	}
}

func TestLosslessJPEGRotateAllD4(t *testing.T) {
	// Create a base JPEG with no EXIF
	var rawBuf bytes.Buffer
	m := image.NewRGBA(image.Rect(0, 0, 8, 8))
	if err := jpeg.Encode(&rawBuf, m, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	baseNoExif := rawBuf.Bytes()

	// 1. Test JPEG without existing EXIF
	rotNoExif, ok := TryLosslessJPEGRotate(baseNoExif, 90, false, false)
	if !ok {
		t.Fatal("TryLosslessJPEGRotate failed on JPEG without EXIF")
	}
	meta := ExtractMetadata(rotNoExif)
	if got := readTIFFOrientationQuick(meta.EXIF); got != 6 {
		t.Fatalf("expected orientation 6 for +90 CW on no-EXIF JPEG, got %d", got)
	}

	// 2. Test JPEG with EXIF missing Orientation tag
	withExifNoOrient := injectJPEGMetadata(baseNoExif, SourceMetadata{EXIF: makeMinimalTIFF(1, false)})
	rotAdded, ok := TryLosslessJPEGRotate(withExifNoOrient, 270, false, false)
	if !ok {
		t.Fatal("TryLosslessJPEGRotate failed when adding Orientation to existing EXIF")
	}
	if got := readTIFFOrientationQuick(ExtractMetadata(rotAdded).EXIF); got != 8 {
		t.Fatalf("expected orientation 8 for +270 CW, got %d", got)
	}

	// 3. Exhaustive algebraic check of D4 orientation composition across all 128 cases:
	// rotating/flipping an image oriented by `orig` and then applying `rot90, flipH, flipV`
	// must equal orienting directly by `composeEXIFOrientation(orig, rot90, flipH, flipV)`!
	applyOrientPt := func(x, y, o int) (int, int) {
		switch o {
		case 2:
			return -x, y
		case 3:
			return -x, -y
		case 4:
			return x, -y
		case 5:
			return y, x
		case 6:
			return y, -x
		case 7:
			return -y, -x
		case 8:
			return -y, x
		default:
			return x, y
		}
	}
	for orig := 1; orig <= 8; orig++ {
		for _, rot := range []int{0, 90, 180, 270} {
			for _, fh := range []bool{false, true} {
				for _, fv := range []bool{false, true} {
					gotO := composeEXIFOrientation(orig, rot, fh, fv)
					// Check mapping of an asymmetric point (2, 5)
					u, v := 2, 5
					if fh {
						u = -u
					}
					if fv {
						v = -v
					}
					switch rot {
					case 90:
						u, v = v, -u
					case 180:
						u, v = -u, -v
					case 270:
						u, v = -v, u
					}
					wantX, wantY := applyOrientPt(u, v, orig)
					gotX, gotY := applyOrientPt(2, 5, gotO)
					if gotX != wantX || gotY != wantY {
						t.Fatalf("D4 mismatch orig=%d rot=%d fh=%v fv=%v: composed=%d got (%d,%d) want (%d,%d)",
							orig, rot, fh, fv, gotO, gotX, gotY, wantX, wantY)
					}
				}
			}
		}
	}
}

func TestStripEXIFKeepsICCAndScrubsIFD1Thumbnail(t *testing.T) {
	// Build a little-endian EXIF TIFF with IFD0 (Make="Cam") -> IFD1 (embedded fake JPEG thumbnail "SECRETTHUMB").
	var tiff bytes.Buffer
	tiff.Write([]byte{'I', 'I', 0x2A, 0x00})
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(8)) // IFD0 offset = 8
	// IFD0: 1 entry (10..22) + nextIFD (22..26) = offset 32
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(1))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x010F)) // Make
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(2))      // ASCII
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(4))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(26)) // "Cam\0" at offset 26
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(32)) // IFD1 at offset 32
	tiff.Write([]byte("Cam\x00\x00\x00"))                    // bytes 26..32
	// IFD1 at offset 32: 2 entries (34..58) + nextIFD(0) (58..62), thumbnail at offset 62
	thumbSecret := []byte{0xFF, 0xD8, 'S', 'E', 'C', 'R', 'E', 'T', 0xFF, 0xD9}
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(2))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0201)) // JPEGInterchangeFormat
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(4))      // LONG
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(62))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0202)) // JPEGInterchangeFormatLength
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(4))      // LONG
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(len(thumbSecret)))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0)) // nextIFD = 0
	tiff.Write(thumbSecret)

	fakeICC := make([]byte, 140)
	copy(fakeICC[36:40], []byte("acsp"))
	meta := SourceMetadata{
		EXIF: tiff.Bytes(),
		XMP:  []byte(`<x:xmpmeta>gps</x:xmpmeta>`),
		ICC:  fakeICC,
	}

	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	// 1. StripEXIF=true -> EXIF & XMP removed, ICC retained
	stripped, err := EncodeWithOptions(img, ".jpg", ExportOptions{
		Quality:   90,
		StripEXIF: true,
		Metadata:  meta,
	})
	if err != nil {
		t.Fatalf("EncodeWithOptions(StripEXIF) failed: %v", err)
	}
	gotStripped := ExtractMetadata(stripped)
	if len(gotStripped.EXIF) != 0 || len(gotStripped.XMP) != 0 {
		t.Fatalf("expected EXIF and XMP stripped, got exif=%d xmp=%d", len(gotStripped.EXIF), len(gotStripped.XMP))
	}
	if !bytes.Equal(gotStripped.ICC, fakeICC) {
		t.Fatalf("expected ICC retained when StripEXIF=true, got len=%d", len(gotStripped.ICC))
	}

	// 2. PreserveMetadata=true + StripThumbnail=true -> Make preserved, IFD1 disconnected & secret thumbnail zeroed
	scrubbed, err := EncodeWithOptions(img, ".jpg", ExportOptions{
		Quality:          90,
		PreserveMetadata: true,
		StripThumbnail:   true,
		Metadata:         meta,
	})
	if err != nil {
		t.Fatalf("EncodeWithOptions(StripThumbnail) failed: %v", err)
	}
	gotScrubbed := ExtractMetadata(scrubbed)
	if len(gotScrubbed.EXIF) == 0 || !bytes.Contains(gotScrubbed.EXIF, []byte("Cam")) {
		t.Fatal("expected IFD0 EXIF camera metadata preserved")
	}
	if bytes.Contains(gotScrubbed.EXIF, []byte("SECRET")) {
		t.Fatal("expected embedded IFD1 thumbnail bytes to be completely scrubbed")
	}
	if nextIFD := binary.LittleEndian.Uint32(gotScrubbed.EXIF[22:26]); nextIFD != 0 {
		t.Fatalf("expected IFD0 nextIFD zeroed, got %d", nextIFD)
	}
}

func TestWebPLosslessCompressionAndRoundtripLarge(t *testing.T) {
	// Verify predictor + LZ77 RLE achieves strong lossless compression on a realistic 128x128 UI/gradient image
	m := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			if y < 64 {
				// Flat solid banner (tests LZ77 RLE)
				m.SetNRGBA(x, y, color.NRGBA{R: 32, G: 48, B: 72, A: 255})
			} else {
				// Smooth gradient (tests Select spatial predictor)
				m.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 2), G: uint8(y), B: uint8((x + y) / 2), A: 255})
			}
		}
	}
	encoded, err := EncodeWebPLossless(m)
	if err != nil {
		t.Fatalf("EncodeWebPLossless failed: %v", err)
	}
	// Raw RGBA is 65536 bytes; with Predictor + LZ77 RLE this should be under 6KB (>10x compression)!
	if len(encoded) > 6144 {
		t.Fatalf("expected strong lossless WebP compression (<6KB), got %d bytes", len(encoded))
	}
	dec, err := webp.Decode(bytes.NewReader(encoded))
	if err != nil {
		t.Fatalf("webp.Decode failed: %v", err)
	}
	got := toNRGBA(dec)
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			if got.NRGBAAt(x, y) != m.NRGBAAt(x, y) {
				t.Fatalf("pixel mismatch at (%d,%d): got %+v want %+v", x, y, got.NRGBAAt(x, y), m.NRGBAAt(x, y))
			}
		}
	}
}

func TestHEICAndTIFFMetadataRoundtripAndRAWExtraction(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(40 + x*2), G: uint8(80 + y*2), B: 180, A: 255})
		}
	}

	fakeICC := make([]byte, 140)
	copy(fakeICC[36:40], "acsp")
	copy(fakeICC[16:20], "RGB ")
	copy(fakeICC[20:24], "XYZ ")
	copy(fakeICC[100:108], "P3-TEST!")
	binary.BigEndian.PutUint32(fakeICC[0:4], uint32(len(fakeICC)))

	var exifBuf bytes.Buffer
	exifBuf.Write([]byte{'I', 'I', 0x2A, 0x00})
	_ = binary.Write(&exifBuf, binary.LittleEndian, uint32(8))
	_ = binary.Write(&exifBuf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&exifBuf, binary.LittleEndian, uint16(0x010F)) // Make
	_ = binary.Write(&exifBuf, binary.LittleEndian, uint16(2))      // ASCII
	_ = binary.Write(&exifBuf, binary.LittleEndian, uint32(10))
	_ = binary.Write(&exifBuf, binary.LittleEndian, uint32(26))
	_ = binary.Write(&exifBuf, binary.LittleEndian, uint32(0))
	exifBuf.Write([]byte("CanonTest\x00"))
	exifBytes := exifBuf.Bytes()
	xmpBytes := []byte(`<x:xmpmeta xmlns:x="adobe:ns:meta/">hello-xmp</x:xmpmeta>`)
	meta := SourceMetadata{EXIF: exifBytes, XMP: xmpBytes, ICC: fakeICC}

	// 1. HEIC export injects EXIF, XMP, and ICC via native ISOBMFF items & colr box, and ExtractMetadata reads them back!
	heicBytes, err := EncodeWithOptions(img, ".heic", ExportOptions{
		Quality:          90,
		PreserveMetadata: true,
		Metadata:         meta,
	})
	if err != nil {
		t.Fatalf("HEIC EncodeWithOptions failed: %v", err)
	}
	gotHEIC := ExtractMetadata(heicBytes)
	if len(gotHEIC.EXIF) == 0 || !bytes.Contains(gotHEIC.EXIF, []byte("CanonTest")) {
		t.Fatalf("expected EXIF preserved in HEIC roundtrip, got len=%d", len(gotHEIC.EXIF))
	}
	if len(gotHEIC.XMP) == 0 || !bytes.Contains(gotHEIC.XMP, []byte("hello-xmp")) {
		t.Fatalf("expected XMP preserved in HEIC roundtrip, got len=%d", len(gotHEIC.XMP))
	}
	if !bytes.Equal(gotHEIC.ICC, fakeICC) {
		t.Fatalf("expected ICC preserved in HEIC roundtrip, got len=%d want %d", len(gotHEIC.ICC), len(fakeICC))
	}

	// 2. TIFF export injects ICC + XMP cleanly without breaking TIFF decoding!
	tifBytes, err := EncodeWithOptions(img, ".tif", ExportOptions{
		PreserveMetadata: true,
		Metadata:         meta,
	})
	if err != nil {
		t.Fatalf("TIFF EncodeWithOptions failed: %v", err)
	}
	gotTIF := ExtractMetadata(tifBytes)
	if !bytes.Equal(gotTIF.ICC, fakeICC) {
		t.Fatalf("expected ICC preserved in TIFF roundtrip, got len=%d", len(gotTIF.ICC))
	}
	if !bytes.Contains(gotTIF.XMP, []byte("hello-xmp")) {
		t.Fatalf("expected XMP preserved in TIFF roundtrip, got len=%d", len(gotTIF.XMP))
	}

	// 3. Real Camera RAW sample (Canon CR2) metadata extraction via streaming reader!
	cr2Path := filepath.Join("..", "..", "testdata", "samples", "20_canon_eos_1000d.cr2")
	if _, err := os.Stat(cr2Path); err == nil {
		rawMeta := ExtractMetadataFile(cr2Path)
		if len(rawMeta.EXIF) == 0 {
			t.Fatalf("expected EXIF extracted from Canon CR2 RAW %s", cr2Path)
		}
	}
}

func TestAlphaMatteDefaultWhiteAndDarkAndCMYKICCGuard(t *testing.T) {
	// Transparent image: default JPEG matte must be pure white (#FFFFFF), dark matte must be dark (#161618).
	trans := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	// Center 4x4 opaque black text pixel on transparent canvas
	for y := 6; y < 10; y++ {
		for x := 6; x < 10; x++ {
			trans.SetNRGBA(x, y, color.NRGBA{R: 0, G: 0, B: 0, A: 255})
		}
	}
	whiteJPG, err := EncodeWithOptions(trans, ".jpg", ExportOptions{Quality: 98})
	if err != nil {
		t.Fatalf("EncodeWithOptions white matte failed: %v", err)
	}
	decWhite, _, err := image.Decode(bytes.NewReader(whiteJPG))
	if err != nil {
		t.Fatal(err)
	}
	wr, wg, wb, _ := decWhite.At(0, 0).RGBA()
	if wr>>8 < 245 || wg>>8 < 245 || wb>>8 < 245 {
		t.Fatalf("expected default white alpha matte (~255), got RGB=(%d,%d,%d)", wr>>8, wg>>8, wb>>8)
	}

	dark := color.RGBA{R: 22, G: 22, B: 24, A: 255}
	darkJPG, err := EncodeWithOptions(trans, ".jpg", ExportOptions{Quality: 98, AlphaMatte: &dark})
	if err != nil {
		t.Fatalf("EncodeWithOptions dark matte failed: %v", err)
	}
	decDark, _, err := image.Decode(bytes.NewReader(darkJPG))
	if err != nil {
		t.Fatal(err)
	}
	dr, dg, db, _ := decDark.At(0, 0).RGBA()
	if dr>>8 > 40 || dg>>8 > 40 || db>>8 > 40 {
		t.Fatalf("expected explicit dark alpha matte (~22), got RGB=(%d,%d,%d)", dr>>8, dg>>8, db>>8)
	}

	// Build a minimal CMYK ICC header ("CMYK" at offset 16) and ensure it is NEVER re-embedded into an RGB JPEG!
	cmykICC := make([]byte, 132)
	binary.BigEndian.PutUint32(cmykICC[0:4], uint32(len(cmykICC)))
	copy(cmykICC[16:20], "CMYK")
	copy(cmykICC[20:24], "XYZ ")
	copy(cmykICC[36:40], "acsp")
	rgbJPG, err := EncodeWithOptions(trans, ".jpg", ExportOptions{
		Quality:          92,
		PreserveMetadata: true,
		Metadata:         SourceMetadata{ICC: cmykICC},
	})
	if err != nil {
		t.Fatalf("EncodeWithOptions with CMYK ICC failed: %v", err)
	}
	if outMeta := ExtractMetadata(rgbJPG); len(outMeta.ICC) != 0 {
		t.Fatalf("CMYK ICC profile must NEVER be embedded onto RGB JPEG output, got %d bytes", len(outMeta.ICC))
	}
}
