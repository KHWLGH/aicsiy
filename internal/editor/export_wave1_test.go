package editor

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"

	"aicsiy/internal/imgmeta"
	"aicsiy/internal/radiance"

	"github.com/gen2brain/gav1d/avif"
	"github.com/gen2brain/h265/heic"
	"github.com/gen2brain/jxl"
	"golang.org/x/image/webp"
)

func TestHDRExportAVIFHEICJXLPNG(t *testing.T) {
	// Linear HDR image: left half SDR (0.5), right half bright HDR highlight (4.0 = 400+ nits)
	hdr := radiance.New(16, 16)
	hdr.A = nil
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			v := float32(0.5)
			if x >= 8 {
				v = 4.0
			}
			i := y*16 + x
			hdr.R[i], hdr.G[i], hdr.B[i] = v, v, v
		}
	}

	// 1. HDR AVIF (PQ + nclx(9,16,9,full))
	avifBytes, err := EncodeWithOptions(hdr, ".avif", ExportOptions{Quality: 92})
	if err != nil {
		t.Fatalf("HDR AVIF encode failed: %v", err)
	}
	aImg, aCI, err := avif.DecodeColor(bytes.NewReader(avifBytes))
	if err != nil {
		t.Fatalf("HDR AVIF decode failed: %v", err)
	}
	if aCI.Primaries != 9 || aCI.Transfer != 16 || aCI.Matrix != 9 || !aCI.FullRange {
		t.Fatalf("HDR AVIF CICP = %+v, want Primaries=9 Transfer=16 Matrix=9 FullRange=true", aCI)
	}
	arL, _, _, _ := aImg.At(3, 8).RGBA()
	arR, _, _, _ := aImg.At(12, 8).RGBA()
	if arR <= arL+3000 {
		t.Fatalf("HDR AVIF highlight not preserved above SDR: left=%d right=%d", arL, arR)
	}

	// 2. HDR HEIC (10-bit HEVC + nclx(9,16,9,full))
	heicBytes, err := EncodeWithOptions(hdr, ".heic", ExportOptions{Quality: 92})
	if err != nil {
		t.Fatalf("HDR HEIC encode failed: %v", err)
	}
	hImg, hCI, err := heic.DecodeColor(bytes.NewReader(heicBytes))
	if err != nil {
		t.Fatalf("HDR HEIC decode failed: %v", err)
	}
	if hCI.Primaries != 9 || hCI.Transfer != 16 || hCI.Matrix != 9 || !hCI.FullRange {
		t.Fatalf("HDR HEIC CICP = %+v, want Primaries=9 Transfer=16 Matrix=9 FullRange=true", hCI)
	}
	if _, ok := hImg.(*image.NRGBA64); !ok {
		t.Fatalf("expected 10-bit HDR HEIC to decode as *image.NRGBA64, got %T", hImg)
	}
	hrL, _, _, _ := hImg.At(3, 8).RGBA()
	hrR, _, _, _ := hImg.At(12, 8).RGBA()
	if hrR <= hrL+3000 {
		t.Fatalf("HDR HEIC highlight not preserved above SDR: left=%d right=%d", hrL, hrR)
	}

	// 3. HDR JXL (16-bit Modular PQ + BT.2100/PQ codestream + colr nclx(9,16,9,full))
	jxlBytes, err := EncodeWithOptions(hdr, ".jxl", ExportOptions{Quality: 92})
	if err != nil {
		t.Fatalf("HDR JXL encode failed: %v", err)
	}
	jImg, jCI, err := jxl.DecodeColor(bytes.NewReader(jxlBytes))
	if err != nil {
		t.Fatalf("HDR JXL decode failed: %v", err)
	}
	if jCI.Primaries != 9 || jCI.Transfer != 16 {
		t.Fatalf("HDR JXL ColorInfo = %+v, want Primaries=9 Transfer=16", jCI)
	}
	if _, ok := jImg.(*image.NRGBA64); !ok {
		t.Fatalf("expected 16-bit HDR JXL to decode as *image.NRGBA64, got %T", jImg)
	}
	wantPQ := hdr.PQImage()
	gotLeft := jImg.(*image.NRGBA64).NRGBA64At(3, 8)
	wantLeft := wantPQ.NRGBA64At(3, 8)
	gotRight := jImg.(*image.NRGBA64).NRGBA64At(12, 8)
	wantRight := wantPQ.NRGBA64At(12, 8)
	if gotLeft != wantLeft || gotRight != wantRight {
		t.Fatalf("HDR JXL 16-bit PQ roundtrip mismatch: got (%+v,%+v) want (%+v,%+v)", gotLeft, gotRight, wantLeft, wantRight)
	}

	// 4. HDR PNG (16-bit fast striped PNG + cICP(9,16))
	pngBytes, err := EncodeWithOptions(hdr, ".png", ExportOptions{Quality: 92})
	if err != nil {
		t.Fatalf("HDR PNG encode failed: %v", err)
	}
	if prim, tr := radiance.PNGColor(pngBytes); prim != 9 || tr != 16 {
		t.Fatalf("HDR PNG cICP = (%d,%d), want (9,16)", prim, tr)
	}
}

func TestPureCICPDisplayP3Export(t *testing.T) {
	// Saturated Display P3 green (0, 255, 0) with NO embedded ICC, only CICPPrimaries=12.
	p3Img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for i := 0; i < len(p3Img.Pix); i += 4 {
		p3Img.Pix[i], p3Img.Pix[i+1], p3Img.Pix[i+2], p3Img.Pix[i+3] = 200, 50, 40, 255
	}

	// 1. PreserveMetadata=true embeds valid Display P3 ICC into PNG / AVIF / JXL.
	for _, ext := range []string{".png", ".avif", ".jxl"} {
		out, err := EncodeWithOptions(p3Img, ext, ExportOptions{
			Quality:             92,
			PreserveMetadata:    true,
			SourceCICPPrimaries: 12,
		})
		if err != nil {
			t.Fatalf("P3 %s encode failed: %v", ext, err)
		}
		meta := ExtractMetadata(out)
		prof, ok := radiance.ParseICC(meta.ICC)
		if !ok || prof.Description != "Display P3" {
			t.Fatalf("P3 %s missing synthesized Display P3 ICC: ok=%v desc=%q len=%d", ext, ok, prof.Description, len(meta.ICC))
		}
	}

	// 2. PreserveMetadata=false converts Display P3 pixels cleanly to sRGB instead of leaving untagged P3.
	srgbPNG, err := EncodeWithOptions(p3Img, ".png", ExportOptions{
		Quality:             92,
		PreserveMetadata:    false,
		SourceCICPPrimaries: 12,
	})
	if err != nil {
		t.Fatalf("P3->sRGB PNG encode failed: %v", err)
	}
	dec, err := png.Decode(bytes.NewReader(srgbPNG))
	if err != nil {
		t.Fatalf("png.Decode failed: %v", err)
	}
	got := color.NRGBAModel.Convert(dec.At(0, 0)).(color.NRGBA)
	// Display P3 (200, 50, 40) converted to sRGB has higher R (>205) and lower G (<45).
	if got.R <= 205 || got.G >= 48 {
		t.Fatalf("expected P3->sRGB conversion on untagged export, got %+v (input was 200,50,40)", got)
	}
}

func makeRichTestEXIF(makeStr string, iso uint16, orient uint16, pxW, pxH uint32, extraPad int) []byte {
	le := binary.LittleEndian
	var buf bytes.Buffer
	buf.Write([]byte{'I', 'I', 0x2A, 0x00})
	_ = binary.Write(&buf, le, uint32(8))

	type entry struct {
		tag, typ uint16
		cnt      uint32
		val      [4]byte
	}
	// IFD0 (4 entries -> 54 bytes, ends @ 62)
	// ExifIFD @ 62 (3 or 4 entries)
	exifEntryCnt := 3
	if extraPad > 0 {
		exifEntryCnt = 4 // add huge MakerNote
	}
	const ifd0End = 62
	exifEnd := ifd0End + 2 + exifEntryCnt*12 + 4
	gpsOff := exifEnd
	poolOff := gpsOff + 2 + 4*12 + 4

	var pool bytes.Buffer
	allocStr := func(s string) (uint32, [4]byte) {
		b := append([]byte(s), 0)
		var v [4]byte
		if len(b) <= 4 {
			copy(v[:], b)
			return uint32(len(b)), v
		}
		off := uint32(poolOff + pool.Len())
		pool.Write(b)
		if pool.Len()&1 == 1 {
			pool.WriteByte(0)
		}
		le.PutUint32(v[:], off)
		return uint32(len(b)), v
	}
	u16v := func(x uint16) [4]byte {
		var v [4]byte
		le.PutUint16(v[:2], x)
		return v
	}
	u32v := func(x uint32) [4]byte {
		var v [4]byte
		le.PutUint32(v[:], x)
		return v
	}

	makeCnt, makeVal := allocStr(makeStr)
	ifd0 := []entry{
		{0x010F, 2, makeCnt, makeVal},
		{0x0112, 3, 1, u16v(orient)},
		{0x8769, 4, 1, u32v(uint32(ifd0End))},
		{0x8825, 4, 1, u32v(uint32(gpsOff))},
	}

	exifIFD := []entry{
		{0x8827, 3, 1, u16v(iso)},
		{0xA002, 4, 1, u32v(pxW)},
		{0xA003, 4, 1, u32v(pxH)},
	}
	if extraPad > 0 {
		mnOff := uint32(poolOff + pool.Len())
		pool.Write(make([]byte, extraPad))
		exifIFD = append(exifIFD, entry{0x927C, 7, uint32(extraPad), u32v(mnOff)})
	}

	latOff := uint32(poolOff + pool.Len())
	_ = binary.Write(&pool, le, [6]uint32{35, 1, 41, 1, 22, 1})
	lonOff := uint32(poolOff + pool.Len())
	_ = binary.Write(&pool, le, [6]uint32{139, 1, 41, 1, 30, 1})
	latRefCnt, latRefVal := allocStr("N")
	lonRefCnt, lonRefVal := allocStr("E")
	gpsIFD := []entry{
		{0x0001, 2, latRefCnt, latRefVal},
		{0x0002, 5, 3, u32v(latOff)},
		{0x0003, 2, lonRefCnt, lonRefVal},
		{0x0004, 5, 3, u32v(lonOff)},
	}

	writeIFD := func(es []entry) {
		_ = binary.Write(&buf, le, uint16(len(es)))
		for _, e := range es {
			_ = binary.Write(&buf, le, e.tag)
			_ = binary.Write(&buf, le, e.typ)
			_ = binary.Write(&buf, le, e.cnt)
			buf.Write(e.val[:])
		}
		_ = binary.Write(&buf, le, uint32(0))
	}
	writeIFD(ifd0)
	writeIFD(exifIFD)
	writeIFD(gpsIFD)
	buf.Write(pool.Bytes())
	return buf.Bytes()
}

func TestMetadataTIFFAVIFJXLJPEGOver64KIPTCAndCR3(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 24, 18))
	img.SetNRGBA(0, 0, color.NRGBA{R: 100, G: 150, B: 200, A: 255})

	richExif := makeRichTestEXIF("Fujifilm", 800, 6, 4000, 3000, 0)
	xmpOrig := []byte(`<x:xmpmeta><rdf:Description tiff:Orientation="6"><tiff:Orientation>8</tiff:Orientation></rdf:Description></x:xmpmeta>`)
	iptc := append([]byte("Photoshop 3.0\x008BIM\x04\x04\x00\x00\x00\x00\x00\x04"), []byte("TEST")...)
	p3ICC := radiance.DisplayP3ICCBytes()

	meta := SourceMetadata{
		EXIF: richExif,
		XMP:  xmpOrig,
		IPTC: iptc,
		ICC:  p3ICC,
	}

	// 1. TIFF EXIF IFD + GPS + XMP + ICC injection
	tifBytes, err := EncodeWithOptions(img, ".tif", ExportOptions{Quality: 92, PreserveMetadata: true, Metadata: meta})
	if err != nil {
		t.Fatalf("TIFF encode failed: %v", err)
	}
	tf, ok := imgmeta.ReadBytes(tifBytes)
	if !ok || tf.Make != "Fujifilm" || tf.ISO != 800 || !tf.HasGPS {
		t.Fatalf("TIFF injected EXIF/GPS missing: ok=%v fields=%+v", ok, tf)
	}
	tMeta := ExtractMetadata(tifBytes)
	if !bytes.Contains(tMeta.XMP, []byte(`tiff:Orientation="1"`)) || !bytes.Contains(tMeta.XMP, []byte(`<tiff:Orientation>1</tiff:Orientation>`)) {
		t.Fatalf("TIFF XMP orientation not reset: %q", tMeta.XMP)
	}

	// 2. AVIF & JXL ISOBMFF Exif / xml / colr injection + PixelX/YDimension patch
	for _, ext := range []string{".avif", ".jxl"} {
		out, err := EncodeWithOptions(img, ext, ExportOptions{Quality: 90, PreserveMetadata: true, Metadata: meta})
		if err != nil {
			t.Fatalf("%s encode failed: %v", ext, err)
		}
		f, ok := imgmeta.ReadBytes(out)
		if !ok || f.Make != "Fujifilm" || f.ISO != 800 || !f.HasGPS {
			t.Fatalf("%s imgmeta EXIF/GPS mismatch: ok=%v fields=%+v", ext, ok, f)
		}
		got := ExtractMetadata(out)
		if len(got.ICC) != len(p3ICC) {
			t.Fatalf("%s ICC len = %d, want %d", ext, len(got.ICC), len(p3ICC))
		}
		if !bytes.Contains(got.XMP, []byte(`tiff:Orientation="1"`)) {
			t.Fatalf("%s XMP orientation not reset: %q", ext, got.XMP)
		}
		// Verify PixelXDimension (24) / PixelYDimension (18) patched inside EXIF!
		if !bytes.Contains(got.EXIF, []byte{0x02, 0xA0, 0x04, 0x00, 0x01, 0x00, 0x00, 0x00, 24, 0, 0, 0}) {
			t.Fatalf("%s EXIF PixelXDimension not updated to 24", ext)
		}
		if !bytes.Contains(got.EXIF, []byte{0x03, 0xA0, 0x04, 0x00, 0x01, 0x00, 0x00, 0x00, 18, 0, 0, 0}) {
			t.Fatalf("%s EXIF PixelYDimension not updated to 18", ext)
		}
	}

	// 3. JPEG EXIF >64KB compact fallback + APP13 IPTC passthrough + StripEXIF clears IPTC
	hugeExif := makeRichTestEXIF("Canon", 1600, 6, 6000, 4000, 70000)
	if len(hugeExif) <= 65535 {
		t.Fatalf("expected hugeExif > 64KB, got %d", len(hugeExif))
	}
	jpgBytes, err := EncodeWithOptions(img, ".jpg", ExportOptions{
		Quality:          90,
		PreserveMetadata: true,
		Metadata:         SourceMetadata{EXIF: hugeExif, XMP: xmpOrig, IPTC: iptc, ICC: p3ICC},
	})
	if err != nil {
		t.Fatalf("JPEG huge EXIF encode failed: %v", err)
	}
	jf, ok := imgmeta.ReadBytes(jpgBytes)
	if !ok || jf.Make != "Canon" || jf.ISO != 1600 || !jf.HasGPS {
		t.Fatalf("JPEG >64KB EXIF fallback lost metadata: ok=%v fields=%+v", ok, jf)
	}
	jMeta := ExtractMetadata(jpgBytes)
	if !bytes.Equal(jMeta.IPTC, iptc) {
		t.Fatalf("JPEG APP13 IPTC lost: got %q want %q", jMeta.IPTC, iptc)
	}
	strippedJPG, err := EncodeWithOptions(img, ".jpg", ExportOptions{
		Quality:   90,
		StripEXIF: true,
		Metadata:  SourceMetadata{EXIF: richExif, XMP: xmpOrig, IPTC: iptc, ICC: p3ICC},
	})
	if err != nil {
		t.Fatalf("JPEG StripEXIF encode failed: %v", err)
	}
	sMeta := ExtractMetadata(strippedJPG)
	if len(sMeta.EXIF) != 0 || len(sMeta.XMP) != 0 || len(sMeta.IPTC) != 0 || len(sMeta.ICC) != len(p3ICC) {
		t.Fatalf("StripEXIF mismatch: exif=%d xmp=%d iptc=%d icc=%d", len(sMeta.EXIF), len(sMeta.XMP), len(sMeta.IPTC), len(sMeta.ICC))
	}

	// 4. Synthetic CR3 CMT1/CMT2/CMT4 compact EXIF extraction
	makeSingleIFDTIFF := func(tag, typ uint16, val []byte) []byte {
		var b bytes.Buffer
		b.Write([]byte{'I', 'I', 0x2A, 0x00})
		_ = binary.Write(&b, binary.LittleEndian, uint32(8))
		_ = binary.Write(&b, binary.LittleEndian, uint16(1))
		_ = binary.Write(&b, binary.LittleEndian, tag)
		_ = binary.Write(&b, binary.LittleEndian, typ)
		cnt := uint32(len(val))
		if typ == 3 {
			cnt = 1
		}
		_ = binary.Write(&b, binary.LittleEndian, cnt)
		if len(val) <= 4 {
			var inl [4]byte
			copy(inl[:], val)
			b.Write(inl[:])
			_ = binary.Write(&b, binary.LittleEndian, uint32(0))
		} else {
			_ = binary.Write(&b, binary.LittleEndian, uint32(26))
			_ = binary.Write(&b, binary.LittleEndian, uint32(0))
			b.Write(val)
		}
		return b.Bytes()
	}
	cmt1 := makeSingleIFDTIFF(0x010F, 2, []byte("Canon\x00"))
	cmt2 := makeSingleIFDTIFF(0x8827, 3, []byte{0x90, 0x01}) // ISO 400
	uuidBody := append(bytes.Clone(cr3MetaBoxUUID[:]), makeISOBMFFBox("CMT1", cmt1)...)
	uuidBody = append(uuidBody, makeISOBMFFBox("CMT2", cmt2)...)
	moovBox := makeISOBMFFBox("moov", makeISOBMFFBox("uuid", uuidBody))
	cr3Bytes := append(makeISOBMFFBox("ftyp", []byte("crx \x00\x00\x00\x01crx ")), moovBox...)

	cr3Meta := ExtractMetadata(cr3Bytes)
	cf, ok := imgmeta.ReadBytes(cr3Meta.EXIF)
	if !ok || cf.Make != "Canon" || cf.ISO != 400 {
		t.Fatalf("CR3 CMT1/CMT2 compact EXIF mismatch: ok=%v fields=%+v", ok, cf)
	}
}

func TestFast16BitStripedPNGRoundtrip(t *testing.T) {
	// Test >65536 pixels (triggers multi-strip producer/consumer pipeline) across NRGBA64 opaque,
	// NRGBA64 transparent, RGBA64, and Gray16.
	w, h := 300, 240

	n64Opaque := image.NewNRGBA64(image.Rect(0, 0, w, h))
	n64Alpha := image.NewNRGBA64(image.Rect(0, 0, w, h))
	g16 := image.NewGray16(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r := uint16((x * 217) & 0xFFFF)
			g := uint16((y * 271) & 0xFFFF)
			b := uint16(((x + y) * 131) & 0xFFFF)
			a := uint16((x*191 + y*37) & 0xFFFF)
			n64Opaque.SetNRGBA64(x, y, color.NRGBA64{R: r, G: g, B: b, A: 0xFFFF})
			n64Alpha.SetNRGBA64(x, y, color.NRGBA64{R: r, G: g, B: b, A: a})
			g16.SetGray16(x, y, color.Gray16{Y: r ^ g})
		}
	}

	for name, src := range map[string]image.Image{
		"nrgba64_opaque": n64Opaque,
		"nrgba64_alpha":  n64Alpha,
		"gray16":         g16,
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			ok, err := encodeFastLosslessPNG(&buf, src)
			if err != nil || !ok {
				t.Fatalf("encodeFastLosslessPNG(%s) ok=%v err=%v", name, ok, err)
			}
			dec, err := png.Decode(bytes.NewReader(buf.Bytes()))
			if err != nil {
				t.Fatalf("png.Decode(%s) failed: %v", name, err)
			}
			for y := 0; y < h; y += 7 {
				for x := 0; x < w; x += 11 {
					c1 := color.NRGBA64Model.Convert(src.At(x, y)).(color.NRGBA64)
					c2 := color.NRGBA64Model.Convert(dec.At(x, y)).(color.NRGBA64)
					if c1 != c2 {
						t.Fatalf("%s mismatch at (%d,%d): got %+v want %+v", name, x, y, c2, c1)
					}
				}
			}
		})
	}
}

func TestWebPLZ77AndColorCacheCompression(t *testing.T) {
	// UI-like repeated pattern + palette colors to exercise hash-chain LZ77 (non-adjacent distances) + 6-bit color cache.
	w, h := 128, 96
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	palette := []color.NRGBA{
		{R: 30, G: 34, B: 42, A: 255},
		{R: 240, G: 244, B: 248, A: 255},
		{R: 66, G: 133, B: 244, A: 255},
		{R: 234, G: 67, B: 53, A: 220},
		{R: 52, G: 168, B: 83, A: 180},
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// Repeat 16x16 icon tiles across the canvas (triggers LZ77 distance = 16 & 16*w!).
			tx, ty := x%16, y%16
			c := palette[(tx/3+ty/4)%len(palette)]
			if tx == ty {
				c = palette[2]
			}
			img.SetNRGBA(x, y, c)
		}
	}
	encoded, err := EncodeWebPLossless(img)
	if err != nil {
		t.Fatalf("EncodeWebPLossless failed: %v", err)
	}
	dec, err := webp.Decode(bytes.NewReader(encoded))
	if err != nil {
		t.Fatalf("webp.Decode failed: %v", err)
	}
	got := toNRGBA(dec)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if got.NRGBAAt(x, y) != img.NRGBAAt(x, y) {
				t.Fatalf("WebP mismatch at (%d,%d): got %+v want %+v", x, y, got.NRGBAAt(x, y), img.NRGBAAt(x, y))
			}
		}
	}
	rawBytes := w * h * 4
	if len(encoded) > rawBytes/10 {
		t.Fatalf("expected strong LZ77+ColorCache compression on tiled UI image (<10%% of raw %d), got %d bytes", rawBytes, len(encoded))
	}
}

func TestCurveLUT16AndExportBayerDithering(t *testing.T) {
	// Smooth 16-bit ramp graded with a subtle S-curve must retain >256 distinct 16-bit output values.
	src16 := image.NewNRGBA64(image.Rect(0, 0, 512, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 512; x++ {
			v := uint16(x * 128)
			src16.SetNRGBA64(x, y, color.NRGBA64{R: v, G: v, B: v, A: 65535})
		}
	}
	rec := NewRecipe()
	rec.CurveMaster.AddOrSelectKnot(0.25, 0.20)
	rec.CurveMaster.AddOrSelectKnot(0.75, 0.80)
	out := RenderOutput(src16, rec, 0, nil)
	out64, ok := out.(*image.NRGBA64)
	if !ok {
		t.Fatalf("expected *image.NRGBA64 from 16-bit RenderOutput, got %T", out)
	}
	unique := make(map[uint16]bool)
	for x := 0; x < 512; x++ {
		unique[out64.NRGBA64At(x, 0).R] = true
	}
	if len(unique) <= 260 {
		t.Fatalf("expected unquantized CurveLUT16 to preserve >260 distinct 16-bit levels across 512px ramp, got %d", len(unique))
	}

	// Verify toNRGBA 4x4 Bayer dithering produces intermediate average on constant fractional 16-bit value (128.5 * 257).
	flat := image.NewNRGBA64(image.Rect(0, 0, 16, 16))
	const halfStep = uint16(128*257 + 128) // exactly halfway between 8-bit 128 and 129
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			flat.SetNRGBA64(x, y, color.NRGBA64{R: halfStep, G: halfStep, B: halfStep, A: 65535})
		}
	}
	dithered := toNRGBA(flat)
	c128, c129 := 0, 0
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			switch dithered.NRGBAAt(x, y).R {
			case 128:
				c128++
			case 129:
				c129++
			default:
				t.Fatalf("unexpected dithered value %d at (%d,%d)", dithered.NRGBAAt(x, y).R, x, y)
			}
		}
	}
	if math.Abs(float64(c128-c129)) > 16 {
		t.Fatalf("expected balanced 4x4 Bayer dithering around 128.5, got count(128)=%d count(129)=%d", c128, c129)
	}
}

func TestEncodeWebPLosslessSmallSolidImages(t *testing.T) {
	// Regression test for LZ77 quick-reject probe when bestLen == maxLen < 64 on small solid images.
	for _, sz := range [][2]int{{1, 1}, {2, 2}, {4, 4}, {8, 8}, {7, 9}} {
		w, h := sz[0], sz[1]
		src := image.NewNRGBA(image.Rect(0, 0, w, h))
		want := color.NRGBA{R: 255, G: 100, B: 100, A: 255}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				src.SetNRGBA(x, y, want)
			}
		}
		enc, err := EncodeWebPLossless(src)
		if err != nil {
			t.Fatalf("EncodeWebPLossless(%dx%d) failed: %v", w, h, err)
		}
		dec, err := webp.Decode(bytes.NewReader(enc))
		if err != nil {
			t.Fatalf("webp.Decode(%dx%d) failed: %v", w, h, err)
		}
		if dec.Bounds().Dx() != w || dec.Bounds().Dy() != h {
			t.Fatalf("%dx%d decoded as %v", w, h, dec.Bounds())
		}
		got := color.NRGBAModel.Convert(dec.At(0, 0)).(color.NRGBA)
		if got != want {
			t.Fatalf("%dx%d pixel mismatch: got %+v want %+v", w, h, got, want)
		}
	}
}
