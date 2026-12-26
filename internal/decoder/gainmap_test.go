package decoder

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"testing"

	"github.com/gen2brain/h265/heic"
)

func buildISO21496TestPayload(baseHeadN, baseHeadD, altHeadN, altHeadD uint32, minN int32, maxN int32) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, uint16(0))    // min_version
	_ = binary.Write(&b, binary.BigEndian, uint16(0))    // writer_version
	b.WriteByte(0x40)                                     // single-channel, use_base_colour_space
	_ = binary.Write(&b, binary.BigEndian, baseHeadN)
	_ = binary.Write(&b, binary.BigEndian, baseHeadD)
	_ = binary.Write(&b, binary.BigEndian, altHeadN)
	_ = binary.Write(&b, binary.BigEndian, altHeadD)
	// channel 0: min, max, gamma, baseOffset, altOffset
	_ = binary.Write(&b, binary.BigEndian, minN)
	_ = binary.Write(&b, binary.BigEndian, uint32(1000))
	_ = binary.Write(&b, binary.BigEndian, maxN)
	_ = binary.Write(&b, binary.BigEndian, uint32(1000))
	_ = binary.Write(&b, binary.BigEndian, uint32(1000)) // gamma = 1.0
	_ = binary.Write(&b, binary.BigEndian, uint32(1000))
	_ = binary.Write(&b, binary.BigEndian, int32(1))     // baseOffset = 1/64
	_ = binary.Write(&b, binary.BigEndian, uint32(64))
	_ = binary.Write(&b, binary.BigEndian, int32(1))     // altOffset = 1/64
	_ = binary.Write(&b, binary.BigEndian, uint32(64))
	return b.Bytes()
}

func makeSmallJPEG(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func injectJPEGSegment(jpg []byte, marker byte, payload []byte) []byte {
	var out bytes.Buffer
	out.Write(jpg[:2])
	segLen := uint16(len(payload) + 2)
	out.Write([]byte{0xFF, marker, byte(segLen >> 8), byte(segLen)})
	out.Write(payload)
	out.Write(jpg[2:])
	return out.Bytes()
}

func buildUltraHDRJPEGWithMPF(t *testing.T, primary, secondary []byte) []byte {
	t.Helper()
	// Build APP2 MPF segment pointing to secondary JPEG appended immediately after primary.
	// MPF TIFF structure (little-endian):
	// [0..8]   TIFF header ("II", 0x002A, offset=8)
	// [8..10]  IFD count = 2
	// [10..22] Tag 0xB001 NumberOfImages = 2
	// [22..34] Tag 0xB002 MPEntry (count=32, offset=38)
	// [34..38] Next IFD = 0
	// [38..70] 2 MPEntries (16 bytes each)
	const mpfTIFFLen = 70
	const mpfSegTotal = 2 + 2 + 4 + mpfTIFFLen // FF E2 + len(2) + "MPF\0"(4) + tiff(70)
	// In the final file, MPF is injected right after SOI (offset 2):
	// tiffBase = 2 + 2 + 2 + 4 = 10
	// primaryTotalLen = len(primary) + mpfSegTotal
	// secondaryOffsetFromTIFF = primaryTotalLen - tiffBase
	const tiffBase = 10
	primaryTotal := len(primary) + mpfSegTotal
	secOffFromTIFF := uint32(primaryTotal - tiffBase)

	tiff := make([]byte, mpfTIFFLen)
	copy(tiff[0:4], []byte{'I', 'I', 0x2A, 0x00})
	binary.LittleEndian.PutUint32(tiff[4:8], 8)
	binary.LittleEndian.PutUint16(tiff[8:10], 2)
	// Entry 0: 0xB001 NumberOfImages = 2
	binary.LittleEndian.PutUint16(tiff[10:12], 0xB001)
	binary.LittleEndian.PutUint16(tiff[12:14], 4)
	binary.LittleEndian.PutUint32(tiff[14:18], 1)
	binary.LittleEndian.PutUint32(tiff[18:22], 2)
	// Entry 1: 0xB002 MPEntry (32 bytes at offset 38)
	binary.LittleEndian.PutUint16(tiff[22:24], 0xB002)
	binary.LittleEndian.PutUint16(tiff[24:26], 7)
	binary.LittleEndian.PutUint32(tiff[26:30], 32)
	binary.LittleEndian.PutUint32(tiff[30:34], 38)
	// MPEntry[0]: primary
	binary.LittleEndian.PutUint32(tiff[38:42], 0x030000)
	binary.LittleEndian.PutUint32(tiff[42:46], uint32(primaryTotal))
	binary.LittleEndian.PutUint32(tiff[46:50], 0)
	// MPEntry[1]: secondary gain map
	binary.LittleEndian.PutUint32(tiff[54:58], 0)
	binary.LittleEndian.PutUint32(tiff[58:62], uint32(len(secondary)))
	binary.LittleEndian.PutUint32(tiff[62:66], secOffFromTIFF)

	mpfPayload := append([]byte("MPF\x00"), tiff...)
	withMPF := injectJPEGSegment(primary, 0xE2, mpfPayload)
	return append(withMPF, secondary...)
}

func TestISO21496GainMapSDRAndHDRBase(t *testing.T) {
	// 1. SDR base (headroom 0) -> HDR alternate (headroom 2.5 stops)
	pSDR := buildISO21496TestPayload(0, 1, 2500, 1000, 0, 2500)
	spec, ok := parseISO21496Metadata(pSDR)
	if !ok || spec == nil {
		t.Fatal("parseISO21496Metadata(SDR base) failed")
	}
	if spec.BaseIsHDR || spec.BaseHeadroom != 0 || math.Abs(float64(spec.AltHeadroom)-2.5) > 1e-4 {
		t.Fatalf("unexpected SDR-base spec: %+v", spec)
	}

	// 2. HDR base (headroom 3.0) -> SDR alternate (headroom 0)
	pHDR := buildISO21496TestPayload(3000, 1000, 0, 1, -3000, 0)
	specH, ok := parseISO21496Metadata(pHDR)
	if !ok || specH == nil {
		t.Fatal("parseISO21496Metadata(HDR base) failed")
	}
	if !specH.BaseIsHDR || math.Abs(float64(specH.BaseHeadroom)-3.0) > 1e-4 || specH.AltHeadroom != 0 {
		t.Fatalf("unexpected HDR-base spec: %+v", specH)
	}
}

func TestUltraHDRJPEGDecodeXMPAndISO21496(t *testing.T) {
	primary := makeSmallJPEG(t, 16, 12, color.NRGBA{180, 120, 90, 255})
	gainRaw := makeSmallJPEG(t, 8, 6, color.NRGBA{200, 200, 200, 255})

	// Variant A: Google UltraHDR v1 XMP hdrgm: on secondary JPEG + APP2 MPF\0
	xmp := `http://ns.adobe.com/xap/1.0/` + "\x00" +
		`<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">` +
		`<rdf:Description xmlns:hdrgm="http://ns.adobe.com/hdr-gain-map/1.0/" ` +
		`hdrgm:Version="1.0" hdrgm:GainMapMin="0.0" hdrgm:GainMapMax="2.3" hdrgm:Gamma="1.0" ` +
		`hdrgm:OffsetSDR="0.015625" hdrgm:OffsetHDR="0.015625" hdrgm:HDRCapacityMin="0.0" hdrgm:HDRCapacityMax="2.3"/>` +
		`</rdf:RDF></x:xmpmeta>`
	secXMP := injectJPEGSegment(gainRaw, 0xE1, []byte(xmp))
	uhdrXMP := buildUltraHDRJPEGWithMPF(t, primary, secXMP)

	asset, err := decodeStandardBitmap("ultrahdr_xmp.jpg", FormatJPEG, uhdrXMP, int64(len(uhdrXMP)))
	if err != nil || asset == nil {
		t.Fatalf("decode UltraHDR XMP JPEG failed: %v", err)
	}
	defer asset.Close()
	if asset.GainMap == nil || asset.GainMap.Image == nil || asset.GainMap.Bitmap == nil {
		t.Fatalf("expected GainMap on UltraHDR XMP JPEG, got %+v", asset.GainMap)
	}
	if asset.GainMap.BaseIsHDR || math.Abs(float64(asset.GainMap.AltHeadroom)-2.3) > 1e-3 {
		t.Fatalf("unexpected UltraHDR XMP headroom: %+v", asset.GainMap)
	}

	// Variant B: ISO 21496-1 APP2 binary on secondary JPEG + APP2 MPF\0
	isoAPP2 := append([]byte(iso21496APP2Prefix), buildISO21496TestPayload(0, 1, 2800, 1000, 0, 2800)...)
	secISO := injectJPEGSegment(gainRaw, 0xE2, isoAPP2)
	uhdrISO := buildUltraHDRJPEGWithMPF(t, primary, secISO)

	assetISO, err := decodeStandardBitmap("ultrahdr_iso.jpg", FormatJPEG, uhdrISO, int64(len(uhdrISO)))
	if err != nil || assetISO == nil {
		t.Fatalf("decode UltraHDR ISO 21496-1 JPEG failed: %v", err)
	}
	defer assetISO.Close()
	if assetISO.GainMap == nil || assetISO.GainMap.Image == nil {
		t.Fatalf("expected GainMap on UltraHDR ISO JPEG, got %+v", assetISO.GainMap)
	}
	if math.Abs(float64(assetISO.GainMap.AltHeadroom)-2.8) > 1e-3 {
		t.Fatalf("unexpected UltraHDR ISO AltHeadroom=%v, want 2.8", assetISO.GainMap.AltHeadroom)
	}
}

func makeISOBMFFBox(typ string, body []byte) []byte {
	out := make([]byte, 8+len(body))
	binary.BigEndian.PutUint32(out[0:4], uint32(len(out)))
	copy(out[4:8], typ)
	copy(out[8:], body)
	return out
}

func makeISOBMFFFullBox(typ string, ver byte, flags uint32, body []byte) []byte {
	hdr := make([]byte, 4+len(body))
	hdr[0] = ver
	hdr[1] = byte(flags >> 16)
	hdr[2] = byte(flags >> 8)
	hdr[3] = byte(flags)
	copy(hdr[4:], body)
	return makeISOBMFFBox(typ, hdr)
}

func TestAppleHDRHEICGainMapDecode(t *testing.T) {
	// Encode two minimal valid HEIC files via gen2brain/h265/heic, extract their hvcC + mdat HEVC bitstreams,
	// and assemble a valid Apple HDR HEIC with primary item (id=1), auxl gain map item (id=2) carrying
	// auxC = "urn:com:apple:photo:2020:aux:hdrgainmap", and XMP HDRGainMapHeadroom = 4.0 (2.0 stops).
	mkHEIC := func(w, h int, c color.NRGBA) []byte {
		im := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				im.SetNRGBA(x, y, c)
			}
		}
		var b bytes.Buffer
		if err := heic.Encode(&b, im, heic.EncodeOptions{Quality: 80}); err != nil {
			t.Fatalf("heic.Encode: %v", err)
		}
		return b.Bytes()
	}
	extractHvcCAndMdat := func(heicBytes []byte) (hvcC, mdat []byte) {
		pos := 0
		for pos+8 <= len(heicBytes) {
			sz := int(binary.BigEndian.Uint32(heicBytes[pos : pos+4]))
			typ := string(heicBytes[pos+4 : pos+8])
			if sz < 8 || pos+sz > len(heicBytes) {
				break
			}
			if typ == "mdat" {
				mdat = bytes.Clone(heicBytes[pos+8 : pos+sz])
			} else if typ == "meta" {
				// Find hvcC inside meta
				if idx := bytes.Index(heicBytes[pos:pos+sz], []byte("hvcC")); idx >= 4 {
					hsz := int(binary.BigEndian.Uint32(heicBytes[pos+idx-4 : pos+idx]))
					if hsz >= 8 && pos+idx-4+hsz <= pos+sz {
						hvcC = bytes.Clone(heicBytes[pos+idx-4 : pos+idx-4+hsz])
					}
				}
			}
			pos += sz
		}
		if len(hvcC) == 0 || len(mdat) == 0 {
			t.Fatal("failed to extract hvcC/mdat from encoded HEIC")
		}
		return hvcC, mdat
	}

	primHEIC := mkHEIC(16, 16, color.NRGBA{140, 160, 180, 255})
	gainHEIC := mkHEIC(16, 16, color.NRGBA{220, 220, 220, 255})
	primHvcC, primMdat := extractHvcCAndMdat(primHEIC)
	gainHvcC, gainMdat := extractHvcCAndMdat(gainHEIC)
	xmpData := []byte(`<x:xmpmeta><rdf:RDF><rdf:Description HDRGainMap:HDRGainMapHeadroom="4.0"/></rdf:RDF></x:xmpmeta>`)

	ftyp := makeISOBMFFBox("ftyp", append([]byte("heic\x00\x00\x00\x00mif1heic"), nil...))
	hdlr := makeISOBMFFFullBox("hdlr", 0, 0, append(make([]byte, 4), append([]byte("pict"), make([]byte, 13)...)...))
	pitm := makeISOBMFFFullBox("pitm", 0, 0, []byte{0, 1}) // primary = 1

	mkInfe := func(id uint16, typ, extra string) []byte {
		var b bytes.Buffer
		_ = binary.Write(&b, binary.BigEndian, id)
		_ = binary.Write(&b, binary.BigEndian, uint16(0))
		b.WriteString(typ)
		b.WriteByte(0)
		if extra != "" {
			b.WriteString(extra)
			b.WriteByte(0)
		}
		return makeISOBMFFFullBox("infe", 2, 0, b.Bytes())
	}
	var iinfBody bytes.Buffer
	_ = binary.Write(&iinfBody, binary.BigEndian, uint16(3))
	iinfBody.Write(mkInfe(1, "hvc1", ""))
	iinfBody.Write(mkInfe(2, "hvc1", ""))
	iinfBody.Write(mkInfe(3, "mime", "application/rdf+xml"))
	iinf := makeISOBMFFFullBox("iinf", 0, 0, iinfBody.Bytes())

	// iref: auxl from 2 -> 1
	auxl := makeISOBMFFBox("auxl", []byte{0, 2, 0, 1, 0, 1})
	iref := makeISOBMFFFullBox("iref", 0, 0, auxl)

	// ipco: [1]=ispe(16x16), [2]=primHvcC, [3]=gainHvcC, [4]=auxC(appleGainMapURN)
	var ispeBody [8]byte
	binary.BigEndian.PutUint32(ispeBody[0:4], 16)
	binary.BigEndian.PutUint32(ispeBody[4:8], 16)
	ispe := makeISOBMFFFullBox("ispe", 0, 0, ispeBody[:])
	auxC := makeISOBMFFFullBox("auxC", 0, 0, append([]byte(appleGainMapURN), 0))
	var ipcoBody bytes.Buffer
	ipcoBody.Write(ispe)
	ipcoBody.Write(primHvcC)
	ipcoBody.Write(gainHvcC)
	ipcoBody.Write(auxC)
	ipco := makeISOBMFFBox("ipco", ipcoBody.Bytes())

	// ipma: item 1 -> [1, 2]; item 2 -> [1, 3, 4]
	var ipmaBody bytes.Buffer
	_ = binary.Write(&ipmaBody, binary.BigEndian, uint32(2))
	_ = binary.Write(&ipmaBody, binary.BigEndian, uint16(1))
	ipmaBody.Write([]byte{2, 0x81, 0x82})
	_ = binary.Write(&ipmaBody, binary.BigEndian, uint16(2))
	ipmaBody.Write([]byte{3, 0x81, 0x83, 0x84})
	ipma := makeISOBMFFFullBox("ipma", 0, 0, ipmaBody.Bytes())
	iprp := makeISOBMFFBox("iprp", append(ipco, ipma...))

	// Build iloc with placeholder offsets, then compute exact mdat offset and patch.
	buildIloc := func(off1, off2, off3 uint32) []byte {
		var b bytes.Buffer
		b.Write([]byte{0x44, 0x00}) // offSize=4, lenSize=4, baseOffSize=0
		_ = binary.Write(&b, binary.BigEndian, uint16(3))
		addEntry := func(id uint16, off, sz uint32) {
			_ = binary.Write(&b, binary.BigEndian, id)
			_ = binary.Write(&b, binary.BigEndian, uint16(0)) // dataRef=0
			_ = binary.Write(&b, binary.BigEndian, uint16(1)) // extentCount=1
			_ = binary.Write(&b, binary.BigEndian, off)
			_ = binary.Write(&b, binary.BigEndian, sz)
		}
		addEntry(1, off1, uint32(len(primMdat)))
		addEntry(2, off2, uint32(len(gainMdat)))
		addEntry(3, off3, uint32(len(xmpData)))
		return makeISOBMFFFullBox("iloc", 0, 0, b.Bytes())
	}
	dummyIloc := buildIloc(0, 0, 0)
	metaBody := func(iloc []byte) []byte {
		var mb bytes.Buffer
		mb.Write(hdlr)
		mb.Write(pitm)
		mb.Write(iinf)
		mb.Write(iref)
		mb.Write(iprp)
		mb.Write(iloc)
		return makeISOBMFFFullBox("meta", 0, 0, mb.Bytes())
	}
	mdatPayloadOff := uint32(len(ftyp) + len(metaBody(dummyIloc)) + 8)
	off1 := mdatPayloadOff
	off2 := off1 + uint32(len(primMdat))
	off3 := off2 + uint32(len(gainMdat))
	meta := metaBody(buildIloc(off1, off2, off3))
	var mdatBody bytes.Buffer
	mdatBody.Write(primMdat)
	mdatBody.Write(gainMdat)
	mdatBody.Write(xmpData)
	mdat := makeISOBMFFBox("mdat", mdatBody.Bytes())

	var full bytes.Buffer
	full.Write(ftyp)
	full.Write(meta)
	full.Write(mdat)
	heicBytes := full.Bytes()

	asset, err := decodeHEIC(context.Background(), "iphone_hdr.heic", heicBytes)
	if err != nil || asset == nil {
		t.Fatalf("decodeHEIC(Apple HDR) failed: %v", err)
	}
	defer asset.Close()
	if asset.GainMap == nil || asset.GainMap.Image == nil || asset.GainMap.Bitmap == nil {
		t.Fatalf("expected GainMap on Apple HDR HEIC, got %+v", asset.GainMap)
	}
	if asset.GainMap.BaseIsHDR || math.Abs(float64(asset.GainMap.AltHeadroom)-2.0) > 1e-3 {
		t.Fatalf("expected Apple HDR headroom 2.0 stops (from 4.0 linear), got %+v", asset.GainMap)
	}
}

func TestReadHEICItemBytesOffsetWraparoundAndClamp01F32NaN(t *testing.T) {
	// iloc v0, offSize=8, lenSize=4, baseOffSize=8, itemCount=1, id=1, dataRefIdx=0,
	// baseOff=math.MaxUint64, extCount=1, extOff=1, extLen=8.
	// Without overflow guard, baseOff+extOff wraps to 0 and leaks fullData[0:8].
	var iloc bytes.Buffer
	iloc.Write([]byte{0, 0, 0, 0}) // version + flags
	iloc.WriteByte(0x84)           // offSize=8, lenSize=4
	iloc.WriteByte(0x80)           // baseOffSize=8, reserved=0
	_ = binary.Write(&iloc, binary.BigEndian, uint16(1))
	_ = binary.Write(&iloc, binary.BigEndian, uint16(1))
	_ = binary.Write(&iloc, binary.BigEndian, uint16(0))
	_ = binary.Write(&iloc, binary.BigEndian, uint64(math.MaxUint64))
	_ = binary.Write(&iloc, binary.BigEndian, uint16(1))
	_ = binary.Write(&iloc, binary.BigEndian, uint64(1))
	_ = binary.Write(&iloc, binary.BigEndian, uint32(8))

	fullData := []byte("SECRET_DATA_DO_NOT_LEAK")
	if got := readHEICItemBytes(fullData, iloc.Bytes(), 1); len(got) != 0 {
		t.Fatalf("readHEICItemBytes(wraparound) = %q, want empty", string(got))
	}

	if got := clamp01F32(float32(math.NaN())); got != 0 {
		t.Fatalf("clamp01F32(NaN) = %v, want 0", got)
	}
	nanSamples := []float32{float32(math.NaN()), 0.5, 0.5, 1.0}
	out := downsampleJXLFloatToNRGBA(nanSamples, 1, 1, 4, 8)
	if out == nil {
		t.Fatal("downsampleJXLFloatToNRGBA returned nil")
	}
	c := out.NRGBAAt(0, 0)
	if c.R != 0 || c.G != 128 || c.B != 128 || c.A != 255 {
		t.Fatalf("downsampleJXLFloatToNRGBA(NaN R) = %+v, want {0,128,128,255}", c)
	}
}
