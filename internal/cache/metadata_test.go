package cache

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildTestTIFFWithGPSAndAlt() []byte {
	var buf bytes.Buffer
	var pool bytes.Buffer
	const (
		gpsOff  = 26
		poolOff = 26 + 2 + 6*12 + 4 // 104
	)
	u32v := func(v uint32) [4]byte {
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], v)
		return b
	}
	allocStr := func(s string) (uint32, [4]byte) {
		raw := append([]byte(s), 0)
		if len(raw) <= 4 {
			var b [4]byte
			copy(b[:], raw)
			return uint32(len(raw)), b
		}
		off := uint32(poolOff + pool.Len())
		pool.Write(raw)
		return uint32(len(raw)), u32v(off)
	}
	allocCoord := func(deg, min, secNum, secDen uint32) [4]byte {
		off := uint32(poolOff + pool.Len())
		_ = binary.Write(&pool, binary.LittleEndian, [6]uint32{deg, 1, min, 1, secNum, secDen})
		return u32v(off)
	}
	allocURat := func(num, den uint32) [4]byte {
		off := uint32(poolOff + pool.Len())
		_ = binary.Write(&pool, binary.LittleEndian, [2]uint32{num, den})
		return u32v(off)
	}
	type entry struct {
		tag, typ uint16
		cnt      uint32
		val      [4]byte
	}
	writeIFD := func(entries []entry) {
		_ = binary.Write(&buf, binary.LittleEndian, uint16(len(entries)))
		for _, e := range entries {
			_ = binary.Write(&buf, binary.LittleEndian, e.tag)
			_ = binary.Write(&buf, binary.LittleEndian, e.typ)
			_ = binary.Write(&buf, binary.LittleEndian, e.cnt)
			buf.Write(e.val[:])
		}
		_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	}

	// TIFF header (8 bytes) + IFD0 (1 entry = 18 bytes -> ends at 26).
	buf.Write([]byte{'I', 'I'})
	_ = binary.Write(&buf, binary.LittleEndian, uint16(42))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(8))
	writeIFD([]entry{
		{0x8825, 4, 1, u32v(gpsOff)},
	})

	latRefCnt, latRefVal := allocStr("S")
	lonRefCnt, lonRefVal := allocStr("W")
	// 33°52'07.68" S (-33.8688), 151°12'33.48" W (-151.2093), Altitude 128.5m above sea level (ref=0).
	gpsIFD := []entry{
		{0x0001, 2, latRefCnt, latRefVal},
		{0x0002, 5, 3, allocCoord(33, 52, 768, 100)},
		{0x0003, 2, lonRefCnt, lonRefVal},
		{0x0004, 5, 3, allocCoord(151, 12, 3348, 100)},
		{0x0005, 1, 1, [4]byte{0, 0, 0, 0}},
		{0x0006, 5, 1, allocURat(257, 2)},
	}
	writeIFD(gpsIFD)
	buf.Write(pool.Bytes())
	return buf.Bytes()
}

func TestImageMetaRawGPSFieldsAndMapURL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gps.tif")
	if err := os.WriteFile(path, buildTestTIFFWithGPSAndAlt(), 0o644); err != nil {
		t.Fatal(err)
	}

	meta := ReadEXIF(path)
	if !meta.HasGPS || !meta.HasGPSAlt || !meta.HasEXIF {
		t.Fatalf("expected GPS & GPSAlt populated, got %+v", meta)
	}
	if math.Abs(meta.GPSLat-(-33.8688)) > 0.001 || math.Abs(meta.GPSLon-(-151.2093)) > 0.001 {
		t.Fatalf("raw GPS coords mismatch: lat=%.6f lon=%.6f", meta.GPSLat, meta.GPSLon)
	}
	if math.Abs(meta.GPSAlt-128.5) > 0.01 {
		t.Fatalf("GPSAlt = %.3f, want 128.5", meta.GPSAlt)
	}
	if !strings.Contains(meta.GPS, "°S") || !strings.Contains(meta.GPS, "°W") {
		t.Fatalf("formatted GPS backward-compat string mismatch: %q", meta.GPS)
	}

	// MapURL providers: osm, google, amap, default fallback, and invalid coords.
	osm := MapURL("osm", 35.6895, 139.6917)
	if !strings.HasPrefix(osm, "https://www.openstreetmap.org/?mlat=35.689500&mlon=139.691700") {
		t.Fatalf("unexpected OSM URL: %q", osm)
	}
	if def := MapURL("", 35.6895, 139.6917); def != osm {
		t.Fatalf("default MapURL = %q, want %q", def, osm)
	}
	ggl := MapURL("google", 35.6895, 139.6917)
	if ggl != "https://www.google.com/maps/search/?api=1&query=35.689500,139.691700" {
		t.Fatalf("unexpected Google Maps URL: %q", ggl)
	}
	amap := MapURL("amap", 35.6895, 139.6917)
	if amap != "https://uri.amap.com/marker?position=139.691700,35.689500" {
		t.Fatalf("unexpected AMap URL (must be lon,lat): %q", amap)
	}
	if bad := MapURL("osm", 95.0, 0); bad != "" {
		t.Fatalf("expected empty URL for out-of-range latitude, got %q", bad)
	}
	if bad := MapURL("google", math.NaN(), 10); bad != "" {
		t.Fatalf("expected empty URL for NaN coords, got %q", bad)
	}
}
