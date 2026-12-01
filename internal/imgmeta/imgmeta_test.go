package imgmeta

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"testing"
)

func makeTestJPEG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 120, G: 180, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80})
	return buf.Bytes()
}

func buildSampleTIFFExif(thumbJPG []byte) []byte {
	le := binary.LittleEndian
	var buf bytes.Buffer
	buf.Write([]byte{'I', 'I', 0x2A, 0x00})
	_ = binary.Write(&buf, le, uint32(8)) // IFD0 @ 8

	// Reserve space dynamically using offsets
	type entry struct {
		tag, typ uint16
		cnt      uint32
		val      [4]byte
	}
	var pool bytes.Buffer
	addBytes := func(b []byte) uint32 {
		// pool will be placed at poolBase
		off := uint32(pool.Len())
		pool.Write(b)
		if pool.Len()%2 != 0 {
			pool.WriteByte(0)
		}
		return off
	}
	_ = addBytes

	// Fixed layout:
	// IFD0 @ 8: 9 entries -> 2 + 9*12 + 4 = 114 bytes -> ends @ 122
	// ExifIFD @ 122: 10 entries -> 2 + 10*12 + 4 = 126 bytes -> ends @ 248
	// GPSIFD @ 248: 4 entries -> 2 + 4*12 + 4 = 54 bytes -> ends @ 302
	// IFD1 @ 302: 2 entries -> 2 + 2*12 + 4 = 30 bytes -> ends @ 332
	// Pool @ 332
	const (
		ifd0Off = 8
		exifOff = 122
		gpsOff  = 248
		ifd1Off = 302
		poolOff = 332
	)

	allocStr := func(s string) (uint32, [4]byte) {
		b := append([]byte(s), 0)
		var v [4]byte
		if len(b) <= 4 {
			copy(v[:], b)
			return uint32(len(b)), v
		}
		off := uint32(poolOff + pool.Len())
		pool.Write(b)
		if pool.Len()%2 != 0 {
			pool.WriteByte(0)
		}
		le.PutUint32(v[:], off)
		return uint32(len(b)), v
	}
	allocURat := func(n, d uint32) [4]byte {
		var v [4]byte
		off := uint32(poolOff + pool.Len())
		_ = binary.Write(&pool, le, [2]uint32{n, d})
		le.PutUint32(v[:], off)
		return v
	}
	allocSRat := func(n, d int32) [4]byte {
		var v [4]byte
		off := uint32(poolOff + pool.Len())
		_ = binary.Write(&pool, le, [2]int32{n, d})
		le.PutUint32(v[:], off)
		return v
	}
	allocShort := func(x uint16) [4]byte {
		var v [4]byte
		le.PutUint16(v[:2], x)
		return v
	}
	allocLong := func(x uint32) [4]byte {
		var v [4]byte
		le.PutUint32(v[:], x)
		return v
	}

	makeCnt, makeVal := allocStr("Sony")
	modelCnt, modelVal := allocStr("ILCE-7M4")
	softCnt, softVal := allocStr("Capture One")
	artCnt, artVal := allocStr("Jane Doe")
	xresVal := allocURat(300, 1)

	ifd0 := []entry{
		{0x010F, 2, makeCnt, makeVal},
		{0x0110, 2, modelCnt, modelVal},
		{0x0112, 3, 1, allocShort(6)},
		{0x011A, 5, 1, xresVal},
		{0x0128, 3, 1, allocShort(2)},
		{0x0131, 2, softCnt, softVal},
		{0x013B, 2, artCnt, artVal},
		{0x8769, 4, 1, allocLong(exifOff)},
		{0x8825, 4, 1, allocLong(gpsOff)},
	}

	dtCnt, dtVal := allocStr("2026:11:30 14:22:09")
	lensCnt, lensVal := allocStr("FE 35mm F1.4 GM")
	expVal := allocURat(1, 250)
	fnVal := allocURat(18, 10)
	flVal := allocURat(35, 1)
	ebVal := allocSRat(3, 10)

	exifIFD := []entry{
		{0x829A, 5, 1, expVal},
		{0x829D, 5, 1, fnVal},
		{0x8827, 3, 1, allocShort(100)},
		{0x9003, 2, dtCnt, dtVal},
		{0x9204, 10, 1, ebVal},
		{0x9207, 3, 1, allocShort(5)},
		{0x920A, 5, 1, flVal},
		{0xA001, 3, 1, allocShort(1)},
		{0xA403, 3, 1, allocShort(0)},
		{0xA434, 2, lensCnt, lensVal},
	}

	latOff := uint32(poolOff + pool.Len())
	_ = binary.Write(&pool, le, [6]uint32{35, 1, 41, 1, 2220, 100})
	lonOff := uint32(poolOff + pool.Len())
	_ = binary.Write(&pool, le, [6]uint32{139, 1, 41, 1, 3012, 100})
	latRefCnt, latRefVal := allocStr("N")
	lonRefCnt, lonRefVal := allocStr("E")
	gpsIFD := []entry{
		{0x0001, 2, latRefCnt, latRefVal},
		{0x0002, 5, 3, allocLong(latOff)},
		{0x0003, 2, lonRefCnt, lonRefVal},
		{0x0004, 5, 3, allocLong(lonOff)},
	}

	var thumbOff uint32
	if len(thumbJPG) > 0 {
		thumbOff = uint32(poolOff + pool.Len())
		pool.Write(thumbJPG)
	}
	ifd1 := []entry{
		{0x0201, 4, 1, allocLong(thumbOff)},
		{0x0202, 4, 1, allocLong(uint32(len(thumbJPG)))},
	}

	writeIFD := func(es []entry, next uint32) {
		_ = binary.Write(&buf, le, uint16(len(es)))
		for _, e := range es {
			_ = binary.Write(&buf, le, e.tag)
			_ = binary.Write(&buf, le, e.typ)
			_ = binary.Write(&buf, le, e.cnt)
			buf.Write(e.val[:])
		}
		_ = binary.Write(&buf, le, next)
	}

	next0 := uint32(0)
	if len(thumbJPG) > 0 {
		next0 = ifd1Off
	}
	writeIFD(ifd0, next0)
	writeIFD(exifIFD, 0)
	writeIFD(gpsIFD, 0)
	writeIFD(ifd1, 0)
	buf.Write(pool.Bytes())
	return buf.Bytes()
}

func TestReadJPEGExifAndEmbeddedThumb(t *testing.T) {
	mainJPG := makeTestJPEG(320, 240)
	thumbJPG := makeTestJPEG(80, 60)
	tiffPayload := buildSampleTIFFExif(thumbJPG)

	app1Body := append([]byte("Exif\x00\x00"), tiffPayload...)
	segLen := len(app1Body) + 2
	var full bytes.Buffer
	full.Write(mainJPG[:2])
	full.Write([]byte{0xFF, 0xE1, byte(segLen >> 8), byte(segLen)})
	full.Write(app1Body)
	full.Write(mainJPG[2:])
	jpgBytes := full.Bytes()

	if o := ReadOrientation(jpgBytes); o != 6 {
		t.Fatalf("Orientation = %d, want 6", o)
	}
	f, ok := ReadBytes(jpgBytes)
	if !ok {
		t.Fatal("ReadBytes returned false")
	}
	if f.Make != "Sony" || f.Model != "ILCE-7M4" || f.LensModel != "FE 35mm F1.4 GM" {
		t.Fatalf("camera/lens mismatch: %+v", f)
	}
	if f.ISO != 100 || math.Abs(f.FNumber-1.8) > 0.01 || f.ExposureTime != "1/250" || f.ExposureBias != "+0.3" {
		t.Fatalf("exposure mismatch: %+v", f)
	}
	if !f.HasGPS || math.Abs(f.GPSLat-35.6895) > 0.001 || math.Abs(f.GPSLon-139.6917) > 0.001 {
		t.Fatalf("GPS mismatch: %+v", f)
	}
	if f.DateTime.Format("2006-01-02 15:04:05") != "2026-11-30 14:22:09" {
		t.Fatalf("DateTime = %v", f.DateTime)
	}

	gotThumb, gotOrient := ExtractEmbeddedThumbReader(bytes.NewReader(jpgBytes), int64(len(jpgBytes)))
	if gotOrient != 6 || !bytes.Equal(gotThumb, thumbJPG) {
		t.Fatalf("ExtractEmbeddedThumbReader failed: orient=%d len=%d wantLen=%d", gotOrient, len(gotThumb), len(thumbJPG))
	}
}

func TestExtractCR3PreviewAndMetadata(t *testing.T) {
	previewJPG := makeTestJPEG(400, 300)
	tiffPayload := buildSampleTIFFExif(nil)

	makeBox := func(typ string, payload []byte) []byte {
		var b bytes.Buffer
		_ = binary.Write(&b, binary.BigEndian, uint32(8+len(payload)))
		b.WriteString(typ)
		b.Write(payload)
		return b.Bytes()
	}

	ftyp := makeBox("ftyp", []byte("crx \x00\x00\x00\x01crx isom"))
	cmt1 := makeBox("CMT1", tiffPayload)
	var metaUUIDPayload bytes.Buffer
	metaUUIDPayload.Write(cr3MetaUUID[:])
	metaUUIDPayload.Write(cmt1)
	moov := makeBox("moov", makeBox("uuid", metaUUIDPayload.Bytes()))

	var prvwBody bytes.Buffer
	prvwBody.Write(make([]byte, 6)) // version/flags + pad
	_ = binary.Write(&prvwBody, binary.BigEndian, uint16(400))
	_ = binary.Write(&prvwBody, binary.BigEndian, uint16(300))
	_ = binary.Write(&prvwBody, binary.BigEndian, uint16(0))
	_ = binary.Write(&prvwBody, binary.BigEndian, uint32(len(previewJPG)))
	prvwBody.Write(previewJPG)
	prvwBox := makeBox("PRVW", prvwBody.Bytes())

	var prvwUUID bytes.Buffer
	prvwUUID.Write(cr3PreviewUUID[:])
	prvwUUID.Write(make([]byte, 8)) // 8-byte prefix before PRVW
	prvwUUID.Write(prvwBox)

	var cr3 bytes.Buffer
	cr3.Write(ftyp)
	cr3.Write(moov)
	cr3.Write(makeBox("uuid", prvwUUID.Bytes()))
	cr3Bytes := cr3.Bytes()

	gotJPG, err := ExtractRAWPreviewReader(bytes.NewReader(cr3Bytes), int64(len(cr3Bytes)), 16*1024*1024)
	if err != nil || !bytes.Equal(gotJPG, previewJPG) {
		t.Fatalf("CR3 preview failed: err=%v len=%d", err, len(gotJPG))
	}

	f, ok := ReadBytes(cr3Bytes)
	if !ok || f.Model != "ILCE-7M4" || f.Orientation != 6 {
		t.Fatalf("CR3 metadata failed: ok=%v %+v", ok, f)
	}
}
