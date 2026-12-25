package imgmeta

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

func buildExtendedTIFFExif() []byte {
	le := binary.LittleEndian
	var buf bytes.Buffer
	buf.Write([]byte{'I', 'I', 0x2A, 0x00})
	_ = binary.Write(&buf, le, uint32(8))

	type entry struct {
		tag, typ uint16
		cnt      uint32
		val      [4]byte
	}
	// IFD0 (3 entries -> 42 bytes, ends @ 50)
	// ExifIFD @ 50 (4 entries -> 54 bytes, ends @ 104)
	// GPSIFD @ 104 (6 entries -> 78 bytes, ends @ 182)
	const (
		exifOff = 50
		gpsOff  = 104
		poolOff = 182
	)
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
	allocURat := func(n, d uint32) [4]byte {
		var v [4]byte
		off := uint32(poolOff + pool.Len())
		_ = binary.Write(&pool, le, [2]uint32{n, d})
		le.PutUint32(v[:], off)
		return v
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

	makeCnt, makeVal := allocStr("Nikon")
	ifd0 := []entry{
		{0x010F, 2, makeCnt, makeVal},
		{0x8769, 4, 1, u32v(exifOff)},
		{0x8825, 4, 1, u32v(gpsOff)},
	}

	dtCnt, dtVal := allocStr("2026:12:25 20:30:00")
	offCnt, offVal := allocStr("+08:00")
	exifIFD := []entry{
		{0x8827, 3, 1, u16v(65535)},   // ISOSpeedRatings capped at 65535
		{0x8833, 4, 1, u32v(102400)},  // ISOSpeed > 65535
		{0x9003, 2, dtCnt, dtVal},     // DateTimeOriginal
		{0x9011, 2, offCnt, offVal},   // OffsetTimeOriginal
	}

	latOff := uint32(poolOff + pool.Len())
	_ = binary.Write(&pool, le, [6]uint32{31, 1, 13, 1, 4944, 100})
	lonOff := uint32(poolOff + pool.Len())
	_ = binary.Write(&pool, le, [6]uint32{121, 1, 28, 1, 2532, 100})
	latRefCnt, latRefVal := allocStr("N")
	lonRefCnt, lonRefVal := allocStr("E")
	altVal := allocURat(85, 2) // 42.5m below sea level (ref=1)
	gpsIFD := []entry{
		{0x0001, 2, latRefCnt, latRefVal},
		{0x0002, 5, 3, u32v(latOff)},
		{0x0003, 2, lonRefCnt, lonRefVal},
		{0x0004, 5, 3, u32v(lonOff)},
		{0x0005, 1, 1, [4]byte{1, 0, 0, 0}}, // Below sea level
		{0x0006, 5, 1, altVal},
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

func TestExtendedExifISOSpeedOffsetTimeGPSAlt(t *testing.T) {
	tiffData := buildExtendedTIFFExif()
	f, ok := ReadBytes(tiffData)
	if !ok {
		t.Fatal("ReadBytes returned false")
	}
	if f.Make != "Nikon" {
		t.Fatalf("Make = %q, want Nikon", f.Make)
	}
	if f.ISOSpeed != 102400 || f.ISO != 102400 {
		t.Fatalf("ISOSpeed=%d ISO=%d, want 102400", f.ISOSpeed, f.ISO)
	}
	if f.OffsetTimeOriginal != "+08:00" {
		t.Fatalf("OffsetTimeOriginal = %q, want +08:00", f.OffsetTimeOriginal)
	}
	_, zoneOff := f.DateTime.Zone()
	if zoneOff != 8*3600 {
		t.Fatalf("DateTime zone offset = %d, want +28800", zoneOff)
	}
	if !f.HasGPS || !f.HasGPSAlt || math.Abs(f.GPSAlt-(-42.5)) > 0.01 {
		t.Fatalf("GPS alt mismatch: HasGPS=%v HasAlt=%v Alt=%.3f (want -42.5)", f.HasGPS, f.HasGPSAlt, f.GPSAlt)
	}
}

func TestReadPSDAndJXRExif(t *testing.T) {
	exifTIFF := buildExtendedTIFFExif()

	// 1. PSD with 8BIM resource 1058 (EXIF Data 1)
	var res bytes.Buffer
	res.WriteString("8BIM")
	_ = binary.Write(&res, binary.BigEndian, uint16(1058))
	res.Write([]byte{0, 0}) // empty pascal name padded to even
	_ = binary.Write(&res, binary.BigEndian, uint32(len(exifTIFF)))
	res.Write(exifTIFF)
	if len(exifTIFF)&1 == 1 {
		res.WriteByte(0)
	}

	var psd bytes.Buffer
	psd.WriteString("8BPS")
	_ = binary.Write(&psd, binary.BigEndian, uint16(1))
	psd.Write(make([]byte, 6))
	_ = binary.Write(&psd, binary.BigEndian, uint16(3))
	_ = binary.Write(&psd, binary.BigEndian, uint32(2))
	_ = binary.Write(&psd, binary.BigEndian, uint32(2))
	_ = binary.Write(&psd, binary.BigEndian, uint16(8))
	_ = binary.Write(&psd, binary.BigEndian, uint16(3))
	_ = binary.Write(&psd, binary.BigEndian, uint32(0)) // color len
	_ = binary.Write(&psd, binary.BigEndian, uint32(res.Len()))
	psd.Write(res.Bytes())

	fPSD, ok := ReadBytes(psd.Bytes())
	if !ok || fPSD.Make != "Nikon" || fPSD.ISOSpeed != 102400 || !fPSD.HasGPSAlt {
		t.Fatalf("PSD EXIF read mismatch: ok=%v fields=%+v", ok, fPSD)
	}

	// 2. JPEG XR (II\xBC\x01) header with EXIF & Orientation
	jxr := bytes.Clone(exifTIFF)
	jxr[2], jxr[3] = 0xBC, 0x01
	fJXR, ok := ReadBytes(jxr)
	if !ok || fJXR.Make != "Nikon" || fJXR.ISOSpeed != 102400 {
		t.Fatalf("JXR EXIF read mismatch: ok=%v fields=%+v", ok, fJXR)
	}
}
