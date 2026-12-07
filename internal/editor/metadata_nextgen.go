package editor

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"aicsiy/internal/imgmeta"
)

func isRAWExt(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".cr2", ".cr3", ".nef", ".arw", ".dng", ".raf", ".orf", ".rw2", ".pef":
		return true
	default:
		return false
	}
}

func isISOBMFFHeader(head []byte) bool {
	return len(head) >= 12 && bytes.Equal(head[4:8], []byte("ftyp"))
}

func isJXLContainerHeader(head []byte) bool {
	return len(head) >= 12 && bytes.Equal(head[:12], []byte{0x00, 0x00, 0x00, 0x0C, 'J', 'X', 'L', ' ', 0x0D, 0x0A, 0x87, 0x0A})
}

// extractRAWMetadataFile extracts EXIF, XMP, and ICC from a Camera RAW file via seekable streaming
// (never reading 40-120MB sensor payloads into RAM).
func extractRAWMetadataFile(f *os.File, size int64) SourceMetadata {
	var meta SourceMetadata
	if jpgBytes, err := imgmeta.ExtractRAWPreviewReader(f, size, 64<<20); err == nil && len(jpgBytes) > 0 {
		meta = extractJPEGMetadata(jpgBytes)
	}
	// Many TIFF-based RAWs (CR2/NEF/ARW/DNG/ORF/RW2/PEF) store EXIF directly in the outer TIFF IFD0/ExifIFD/GPSIFD
	// rather than inside an APP1 segment of the embedded preview JPEG.
	if len(meta.EXIF) == 0 {
		if exif := extractCompactTIFFEXIF(f, size); len(exif) >= 26 {
			meta.EXIF = exif
		}
	}
	// If embedded preview lacked ICC or XMP, probe the leading 512KB TIFF/ISOBMFF header.
	if len(meta.ICC) == 0 || len(meta.XMP) == 0 || len(meta.EXIF) == 0 {
		if _, err := f.Seek(0, io.SeekStart); err == nil {
			headLen := min(size, 512<<10)
			buf := make([]byte, headLen)
			n, _ := io.ReadFull(f, buf)
			buf = buf[:n]
			var hdrMeta SourceMetadata
			if isISOBMFFHeader(buf) {
				hdrMeta = extractISOBMFFMetadataReader(f, size)
			} else {
				hdrMeta = extractTIFFMetadata(buf)
			}
			if len(meta.ICC) == 0 && len(hdrMeta.ICC) > 0 {
				meta.ICC = hdrMeta.ICC
			}
			if len(meta.XMP) == 0 && len(hdrMeta.XMP) > 0 {
				meta.XMP = hdrMeta.XMP
			}
			if len(meta.EXIF) == 0 && len(hdrMeta.EXIF) > 0 {
				meta.EXIF = hdrMeta.EXIF
			}
		}
	}
	return meta
}

// extractCompactTIFFEXIF rebuilds a clean, compact (<48KB) standalone little-endian EXIF TIFF block
// containing IFD0 camera/descriptive tags + ExifIFD + GPSIFD from any TIFF or Camera RAW stream,
// stripping huge raw image strips & oversized MakerNotes so it embeds cleanly into JPEG/PNG/WebP/HEIC.
func extractCompactTIFFEXIF(r io.ReadSeeker, size int64) []byte {
	var hdr [8]byte
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil
	}
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil
	}
	var bo binary.ByteOrder
	switch {
	case hdr[0] == 'I' && hdr[1] == 'I' && ((hdr[2] == 0x2A && hdr[3] == 0x00) || (hdr[2] == 0x55 && hdr[3] == 0x00) || (hdr[2] == 'R' && hdr[3] == 'O')):
		bo = binary.LittleEndian
	case hdr[0] == 'M' && hdr[1] == 'M' && hdr[2] == 0x00 && hdr[3] == 0x2A:
		bo = binary.BigEndian
	default:
		return nil
	}
	ifd0Off := int64(bo.Uint32(hdr[4:8]))
	if ifd0Off < 8 || ifd0Off >= size {
		return nil
	}

	type parsedTag struct {
		tag   uint16
		typ   uint16
		count uint32
		val   []byte // normalized to little-endian value bytes
	}

	typeUnitSize := func(t uint16) int {
		switch t {
		case 1, 2, 6, 7: // BYTE, ASCII, SBYTE, UNDEFINED
			return 1
		case 3, 8: // SHORT, SSHORT
			return 2
		case 4, 9, 11: // LONG, SLONG, FLOAT
			return 4
		case 5, 10, 12: // RATIONAL, SRATIONAL, DOUBLE
			return 8
		default:
			return 0
		}
	}

	normalizeToLE := func(typ uint16, count uint32, raw []byte) []byte {
		if bo == binary.LittleEndian {
			return bytes.Clone(raw)
		}
		out := bytes.Clone(raw)
		switch typ {
		case 3, 8:
			for i := 0; i+2 <= len(out); i += 2 {
				binary.LittleEndian.PutUint16(out[i:i+2], binary.BigEndian.Uint16(out[i:i+2]))
			}
		case 4, 9, 11:
			for i := 0; i+4 <= len(out); i += 4 {
				binary.LittleEndian.PutUint32(out[i:i+4], binary.BigEndian.Uint32(out[i:i+4]))
			}
		case 5, 10:
			for i := 0; i+8 <= len(out); i += 8 {
				binary.LittleEndian.PutUint32(out[i:i+4], binary.BigEndian.Uint32(out[i:i+4]))
				binary.LittleEndian.PutUint32(out[i+4:i+8], binary.BigEndian.Uint32(out[i+4:i+8]))
			}
		case 12:
			for i := 0; i+8 <= len(out); i += 8 {
				binary.LittleEndian.PutUint64(out[i:i+8], binary.BigEndian.Uint64(out[i:i+8]))
			}
		}
		_ = count
		return out
	}

	readIFD := func(off int64, allow func(uint16) bool) ([]parsedTag, int64, int64) {
		if off < 8 || off+2 > size {
			return nil, 0, 0
		}
		cntBuf := readRangeBounded(r, off, 2, 2)
		if len(cntBuf) < 2 {
			return nil, 0, 0
		}
		cnt := int(bo.Uint16(cntBuf))
		if cnt <= 0 || cnt > 256 {
			return nil, 0, 0
		}
		rawEntries := readRangeBounded(r, off+2, int64(cnt)*12, 64<<10)
		if len(rawEntries) < cnt*12 {
			return nil, 0, 0
		}
		var tags []parsedTag
		var exifPtr, gpsPtr int64
		for i := 0; i < cnt; i++ {
			e := rawEntries[i*12 : (i+1)*12]
			tag := bo.Uint16(e[0:2])
			typ := bo.Uint16(e[2:4])
			count := bo.Uint32(e[4:8])
			if tag == 0x8769 {
				exifPtr = int64(bo.Uint32(e[8:12]))
				continue
			}
			if tag == 0x8825 {
				gpsPtr = int64(bo.Uint32(e[8:12]))
				continue
			}
			if !allow(tag) {
				continue
			}
			unit := typeUnitSize(typ)
			if unit == 0 || count == 0 {
				continue
			}
			total := int64(unit) * int64(count)
			if total <= 0 || total > 8192 {
				continue
			}
			var valBytes []byte
			if total <= 4 {
				valBytes = normalizeToLE(typ, count, e[8:8+total])
			} else {
				valOff := int64(bo.Uint32(e[8:12]))
				rawVal := readRangeBounded(r, valOff, total, 8192)
				if int64(len(rawVal)) != total {
					continue
				}
				valBytes = normalizeToLE(typ, count, rawVal)
			}
			tags = append(tags, parsedTag{tag: tag, typ: typ, count: count, val: valBytes})
		}
		return tags, exifPtr, gpsPtr
	}

	allowIFD0 := func(tag uint16) bool {
		switch tag {
		case 0x010E, // ImageDescription
			0x010F, // Make
			0x0110, // Model
			0x011A, // XResolution
			0x011B, // YResolution
			0x0128, // ResolutionUnit
			0x0131, // Software
			0x0132, // DateTime
			0x013B, // Artist
			0x8298: // Copyright
			return true
		}
		return false
	}
	allowExif := func(tag uint16) bool {
		// Exclude MakerNote (0x927C) and InteroperabilityIFDPointer (0xA005) which contain
		// absolute file offsets tied to the original RAW/TIFF layout.
		return tag != 0x927C && tag != 0xA005
	}
	allowGPS := func(_ uint16) bool { return true }

	ifd0Tags, exifPtr, gpsPtr := readIFD(ifd0Off, allowIFD0)
	var exifTags, gpsTags []parsedTag
	if exifPtr > 0 {
		exifTags, _, _ = readIFD(exifPtr, allowExif)
	}
	if gpsPtr > 0 {
		gpsTags, _, _ = readIFD(gpsPtr, allowGPS)
	}
	if len(ifd0Tags) == 0 && len(exifTags) == 0 && len(gpsTags) == 0 {
		return nil
	}

	// Build standalone little-endian TIFF buffer: Header(8) + IFD0 + ExifIFD + GPSIFD.
	var out bytes.Buffer
	out.Write([]byte{'I', 'I', 0x2A, 0x00})
	_ = binary.Write(&out, binary.LittleEndian, uint32(8))

	writeIFDBlock := func(tags []parsedTag, subExifOffPos, subGPSOffPos *int) uint32 {
		if out.Len()&1 == 1 {
			out.WriteByte(0)
		}
		start := uint32(out.Len())
		sort.Slice(tags, func(i, j int) bool { return tags[i].tag < tags[j].tag })
		n := len(tags)
		if subExifOffPos != nil {
			n++
		}
		if subGPSOffPos != nil {
			n++
		}
		_ = binary.Write(&out, binary.LittleEndian, uint16(n))

		// Precompute start of value heap after entries + nextIFD(4).
		heapStart := int(start) + 2 + n*12 + 4
		var heap bytes.Buffer
		writeEntry := func(tag, typ uint16, count uint32, val []byte) {
			_ = binary.Write(&out, binary.LittleEndian, tag)
			_ = binary.Write(&out, binary.LittleEndian, typ)
			_ = binary.Write(&out, binary.LittleEndian, count)
			if len(val) <= 4 {
				var inline [4]byte
				copy(inline[:], val)
				out.Write(inline[:])
			} else {
				if heap.Len()&1 == 1 {
					heap.WriteByte(0)
				}
				valOff := uint32(heapStart + heap.Len())
				_ = binary.Write(&out, binary.LittleEndian, valOff)
				heap.Write(val)
			}
		}

		exifWritten := subExifOffPos == nil
		gpsWritten := subGPSOffPos == nil
		for _, tg := range tags {
			if !exifWritten && tg.tag > 0x8769 {
				_ = binary.Write(&out, binary.LittleEndian, uint16(0x8769))
				_ = binary.Write(&out, binary.LittleEndian, uint16(4))
				_ = binary.Write(&out, binary.LittleEndian, uint32(1))
				*subExifOffPos = out.Len()
				_ = binary.Write(&out, binary.LittleEndian, uint32(0))
				exifWritten = true
			}
			if !gpsWritten && tg.tag > 0x8825 {
				_ = binary.Write(&out, binary.LittleEndian, uint16(0x8825))
				_ = binary.Write(&out, binary.LittleEndian, uint16(4))
				_ = binary.Write(&out, binary.LittleEndian, uint32(1))
				*subGPSOffPos = out.Len()
				_ = binary.Write(&out, binary.LittleEndian, uint32(0))
				gpsWritten = true
			}
			writeEntry(tg.tag, tg.typ, tg.count, tg.val)
		}
		if !exifWritten {
			_ = binary.Write(&out, binary.LittleEndian, uint16(0x8769))
			_ = binary.Write(&out, binary.LittleEndian, uint16(4))
			_ = binary.Write(&out, binary.LittleEndian, uint32(1))
			*subExifOffPos = out.Len()
			_ = binary.Write(&out, binary.LittleEndian, uint32(0))
		}
		if !gpsWritten {
			_ = binary.Write(&out, binary.LittleEndian, uint16(0x8825))
			_ = binary.Write(&out, binary.LittleEndian, uint16(4))
			_ = binary.Write(&out, binary.LittleEndian, uint32(1))
			*subGPSOffPos = out.Len()
			_ = binary.Write(&out, binary.LittleEndian, uint32(0))
		}
		_ = binary.Write(&out, binary.LittleEndian, uint32(0)) // nextIFD = 0
		out.Write(heap.Bytes())
		return start
	}

	var exifPos, gpsPos int
	var pExif, pGPS *int
	if len(exifTags) > 0 {
		pExif = &exifPos
	}
	if len(gpsTags) > 0 {
		pGPS = &gpsPos
	}
	writeIFDBlock(ifd0Tags, pExif, pGPS)

	var exifOff, gpsOff uint32
	if len(exifTags) > 0 {
		exifOff = writeIFDBlock(exifTags, nil, nil)
	}
	if len(gpsTags) > 0 {
		gpsOff = writeIFDBlock(gpsTags, nil, nil)
	}
	res := out.Bytes()
	if pExif != nil && exifPos+4 <= len(res) {
		binary.LittleEndian.PutUint32(res[exifPos:exifPos+4], exifOff)
	}
	if pGPS != nil && gpsPos+4 <= len(res) {
		binary.LittleEndian.PutUint32(res[gpsPos:gpsPos+4], gpsOff)
	}
	if len(res) > 60000 {
		return nil
	}
	return res
}

type isobmffBox struct {
	typ     string
	off     int64 // start of box header
	dataOff int64 // start of box payload
	end     int64 // end of box
}

func readISOBMFFBoxes(r io.ReadSeeker, start, end int64) []isobmffBox {
	var out []isobmffBox
	pos := start
	var hdr [16]byte
	for pos+8 <= end && len(out) < 512 {
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			break
		}
		if _, err := io.ReadFull(r, hdr[:8]); err != nil {
			break
		}
		sz := int64(binary.BigEndian.Uint32(hdr[0:4]))
		typ := string(hdr[4:8])
		dataOff := pos + 8
		if sz == 1 {
			if pos+16 > end {
				break
			}
			if _, err := io.ReadFull(r, hdr[8:16]); err != nil {
				break
			}
			sz = int64(binary.BigEndian.Uint64(hdr[8:16]))
			dataOff = pos + 16
		} else if sz == 0 {
			sz = end - pos
		}
		if sz < dataOff-pos || sz > end-pos {
			break
		}
		out = append(out, isobmffBox{typ: typ, off: pos, dataOff: dataOff, end: pos + sz})
		pos += sz
	}
	return out
}

func readRangeBounded(r io.ReadSeeker, off, length, limit int64) []byte {
	if off < 0 || length <= 0 || length > limit {
		return nil
	}
	if _, err := r.Seek(off, io.SeekStart); err != nil {
		return nil
	}
	buf := make([]byte, length)
	n, err := io.ReadFull(r, buf)
	if err != nil && err != io.ErrUnexpectedEOF {
		return nil
	}
	return buf[:n]
}

// extractISOBMFFMetadataReader extracts EXIF, XMP, and ICC from HEIC / HEIF / AVIF containers
// by parsing the ISO/IEC 14496-12 / 23008-12 meta -> iinf + iloc + iprp/ipco/colr boxes.
func extractISOBMFFMetadataReader(r io.ReadSeeker, size int64) SourceMetadata {
	var meta SourceMetadata
	topBoxes := readISOBMFFBoxes(r, 0, size)
	for _, b := range topBoxes {
		if b.typ != "meta" {
			continue
		}
		// FullBox: 4 bytes version + flags before child boxes
		if b.dataOff+4 > b.end {
			continue
		}
		children := readISOBMFFBoxes(r, b.dataOff+4, b.end)
		var exifIDs []uint32
		var xmpIDs []uint32
		var ilocData []byte
		var idatOff int64

		for _, ch := range children {
			switch ch.typ {
			case "iinf":
				if raw := readRangeBounded(r, ch.dataOff, ch.end-ch.dataOff, 4<<20); len(raw) >= 6 {
					ex, xm := parseIINF(raw)
					exifIDs = append(exifIDs, ex...)
					xmpIDs = append(xmpIDs, xm...)
				}
			case "iloc":
				ilocData = readRangeBounded(r, ch.dataOff, ch.end-ch.dataOff, 4<<20)
			case "idat":
				idatOff = ch.dataOff
			case "iprp":
				if len(meta.ICC) == 0 {
					meta.ICC = extractICCFromIPRP(r, ch.dataOff, ch.end)
				}
			}
		}

		if len(ilocData) > 0 && (len(exifIDs) > 0 || len(xmpIDs) > 0) {
			locs := parseILOC(ilocData)
			if len(meta.EXIF) == 0 {
				for _, id := range exifIDs {
					if loc, ok := locs[id]; ok {
						if payload := readILOCItem(r, size, idatOff, loc, 4<<20); len(payload) > 4 {
							if tiff := unwrapISOBMFFExif(payload); len(tiff) >= 8 {
								meta.EXIF = tiff
								break
							}
						}
					}
				}
			}
			if len(meta.XMP) == 0 {
				for _, id := range xmpIDs {
					if loc, ok := locs[id]; ok {
						if payload := readILOCItem(r, size, idatOff, loc, 4<<20); len(payload) > 0 {
							meta.XMP = payload
							break
						}
					}
				}
			}
		}
	}
	return meta
}

func extractISOBMFFMetadataBytes(data []byte) SourceMetadata {
	return extractISOBMFFMetadataReader(bytes.NewReader(data), int64(len(data)))
}

func extractICCFromIPRP(r io.ReadSeeker, start, end int64) []byte {
	for _, b := range readISOBMFFBoxes(r, start, end) {
		if b.typ != "ipco" {
			continue
		}
		for _, prop := range readISOBMFFBoxes(r, b.dataOff, b.end) {
			if prop.typ != "colr" {
				continue
			}
			raw := readRangeBounded(r, prop.dataOff, prop.end-prop.dataOff, 16<<20)
			if len(raw) >= 136 {
				ct := string(raw[0:4])
				if (ct == "prof" || ct == "rICC") && string(raw[4+36:4+40]) == "acsp" {
					return bytes.Clone(raw[4:])
				}
			}
		}
	}
	return nil
}

func parseIINF(data []byte) (exifIDs, xmpIDs []uint32) {
	if len(data) < 6 {
		return nil, nil
	}
	ver := data[0]
	pos := 4
	var entryCount int
	if ver == 0 {
		entryCount = int(binary.BigEndian.Uint16(data[pos : pos+2]))
		pos += 2
	} else {
		if pos+4 > len(data) {
			return nil, nil
		}
		entryCount = int(binary.BigEndian.Uint32(data[pos : pos+4]))
		pos += 4
	}
	for i := 0; i < entryCount && pos+8 <= len(data); i++ {
		sz := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		typ := string(data[pos+4 : pos+8])
		if sz < 8 || pos+sz > len(data) {
			break
		}
		payload := data[pos+8 : pos+sz]
		pos += sz
		if typ != "infe" || len(payload) < 12 {
			continue
		}
		infeVer := payload[0]
		var itemID uint32
		var itemType string
		var rest []byte
		switch infeVer {
		case 2:
			itemID = uint32(binary.BigEndian.Uint16(payload[4:6]))
			itemType = string(payload[8:12])
			rest = payload[12:]
		case 3:
			if len(payload) < 14 {
				continue
			}
			itemID = binary.BigEndian.Uint32(payload[4:8])
			itemType = string(payload[10:14])
			rest = payload[14:]
		default:
			continue
		}
		switch itemType {
		case "Exif":
			exifIDs = append(exifIDs, itemID)
		case "mime":
			if bytes.Contains(bytes.ToLower(rest), []byte("rdf+xml")) || bytes.Contains(bytes.ToLower(rest), []byte("xmp")) {
				xmpIDs = append(xmpIDs, itemID)
			}
		}
	}
	return exifIDs, xmpIDs
}

type ilocExtent struct {
	offset uint64
	length uint64
}

type ilocItem struct {
	constructionMethod uint8 // 0=file offset, 1=idat offset
	baseOffset         uint64
	extents            []ilocExtent
}

func readUintN(b []byte, n int) uint64 {
	var v uint64
	for i := 0; i < n && i < len(b); i++ {
		v = (v << 8) | uint64(b[i])
	}
	return v
}

func parseILOC(data []byte) map[uint32]ilocItem {
	out := make(map[uint32]ilocItem)
	if len(data) < 8 {
		return out
	}
	ver := data[0]
	offSz := int(data[4] >> 4)
	lenSz := int(data[4] & 0x0F)
	baseOffSz := int(data[5] >> 4)
	idxSz := 0
	if ver == 1 || ver == 2 {
		idxSz = int(data[5] & 0x0F)
	}
	pos := 6
	var itemCount int
	if ver < 2 {
		if pos+2 > len(data) {
			return out
		}
		itemCount = int(binary.BigEndian.Uint16(data[pos : pos+2]))
		pos += 2
	} else {
		if pos+4 > len(data) {
			return out
		}
		itemCount = int(binary.BigEndian.Uint32(data[pos : pos+4]))
		pos += 4
	}
	for i := 0; i < itemCount && pos < len(data); i++ {
		var itemID uint32
		if ver < 2 {
			if pos+2 > len(data) {
				break
			}
			itemID = uint32(binary.BigEndian.Uint16(data[pos : pos+2]))
			pos += 2
		} else {
			if pos+4 > len(data) {
				break
			}
			itemID = binary.BigEndian.Uint32(data[pos : pos+4])
			pos += 4
		}
		var cm uint8
		if ver == 1 || ver == 2 {
			if pos+2 > len(data) {
				break
			}
			cm = data[pos+1] & 0x0F
			pos += 2
		}
		if pos+2+baseOffSz+2 > len(data) {
			break
		}
		pos += 2 // data_reference_index
		baseOff := readUintN(data[pos:pos+baseOffSz], baseOffSz)
		pos += baseOffSz
		extCount := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		pos += 2
		extents := make([]ilocExtent, 0, extCount)
		for e := 0; e < extCount; e++ {
			if pos+idxSz+offSz+lenSz > len(data) {
				break
			}
			pos += idxSz
			eo := readUintN(data[pos:pos+offSz], offSz)
			pos += offSz
			el := readUintN(data[pos:pos+lenSz], lenSz)
			pos += lenSz
			extents = append(extents, ilocExtent{offset: eo, length: el})
		}
		out[itemID] = ilocItem{
			constructionMethod: cm,
			baseOffset:         baseOff,
			extents:            extents,
		}
	}
	return out
}

func readILOCItem(r io.ReadSeeker, fileSize, idatOff int64, item ilocItem, maxBytes int64) []byte {
	if item.constructionMethod > 1 || len(item.extents) == 0 {
		return nil
	}
	var total int64
	for _, ex := range item.extents {
		if ex.length > uint64(maxBytes) || total > maxBytes-int64(ex.length) {
			return nil
		}
		total += int64(ex.length)
	}
	if total <= 0 || total > maxBytes {
		return nil
	}
	var buf bytes.Buffer
	buf.Grow(int(total))
	for _, ex := range item.extents {
		if ex.offset > uint64(fileSize) || item.baseOffset > uint64(fileSize)-ex.offset {
			return nil
		}
		off := int64(item.baseOffset + ex.offset)
		if item.constructionMethod == 1 {
			if idatOff <= 0 || off > fileSize-idatOff {
				return nil
			}
			off += idatOff
		}
		if off < 0 || int64(ex.length) > fileSize-off {
			return nil
		}
		chunk := readRangeBounded(r, off, int64(ex.length), maxBytes)
		if len(chunk) != int(ex.length) {
			return nil
		}
		buf.Write(chunk)
	}
	return buf.Bytes()
}

func unwrapISOBMFFExif(payload []byte) []byte {
	if len(payload) < 12 {
		return nil
	}
	tiffOff := int(binary.BigEndian.Uint32(payload[0:4]))
	start := 4 + tiffOff
	if start >= 4 && start+8 <= len(payload) {
		cand := payload[start:]
		if (cand[0] == 'I' && cand[1] == 'I' && cand[2] == 0x2A && cand[3] == 0x00) ||
			(cand[0] == 'M' && cand[1] == 'M' && cand[2] == 0x00 && cand[3] == 0x2A) {
			return bytes.Clone(cand)
		}
	}
	// Fallback: search for Exif\0\0 header or TIFF signature near start.
	if idx := bytes.Index(payload[:min(len(payload), 64)], []byte("Exif\x00\x00")); idx >= 0 && idx+14 <= len(payload) {
		return bytes.Clone(payload[idx+6:])
	}
	return nil
}

// extractJXLMetadata parses ISO BMFF JPEG XL container boxes for Exif, xml (XMP), and colr (ICC).
func extractJXLMetadata(data []byte) SourceMetadata {
	var meta SourceMetadata
	r := bytes.NewReader(data)
	for _, b := range readISOBMFFBoxes(r, 0, int64(len(data))) {
		payload := data[b.dataOff:b.end]
		switch b.typ {
		case "Exif":
			if len(meta.EXIF) == 0 {
				if tiff := unwrapISOBMFFExif(payload); len(tiff) >= 8 {
					meta.EXIF = tiff
				}
			}
		case "xml ":
			if len(meta.XMP) == 0 && len(payload) > 0 {
				meta.XMP = bytes.Clone(payload)
			}
		case "colr":
			if len(meta.ICC) == 0 && len(payload) >= 136 {
				ct := string(payload[0:4])
				if (ct == "prof" || ct == "rICC") && string(payload[4+36:4+40]) == "acsp" {
					meta.ICC = bytes.Clone(payload[4:])
				}
			}
		}
	}
	return meta
}

// injectTIFFMetadata appends XMP (tag 700) and ICC Profile (tag 34675) cleanly into an encoded
// TIFF buffer by relocating IFD0 to the end of the file so all existing strip/data offsets stay intact.
func injectTIFFMetadata(tiffBytes []byte, meta SourceMetadata) []byte {
	if len(tiffBytes) < 14 || (len(meta.ICC) == 0 && len(meta.XMP) == 0) {
		return tiffBytes
	}
	var bo binary.ByteOrder
	switch {
	case tiffBytes[0] == 'I' && tiffBytes[1] == 'I' && tiffBytes[2] == 0x2A && tiffBytes[3] == 0x00:
		bo = binary.LittleEndian
	case tiffBytes[0] == 'M' && tiffBytes[1] == 'M' && tiffBytes[2] == 0x00 && tiffBytes[3] == 0x2A:
		bo = binary.BigEndian
	default:
		return tiffBytes
	}
	ifdOff := int(bo.Uint32(tiffBytes[4:8]))
	if ifdOff < 8 || ifdOff+2 > len(tiffBytes) {
		return tiffBytes
	}
	count := int(bo.Uint16(tiffBytes[ifdOff : ifdOff+2]))
	ifdEnd := ifdOff + 2 + count*12 + 4
	if ifdEnd > len(tiffBytes) || count >= 0xFFFD {
		return tiffBytes
	}
	nextIFD := bo.Uint32(tiffBytes[ifdEnd-4 : ifdEnd])

	type tiffEntry struct {
		tag uint16
		raw [12]byte
	}
	entries := make([]tiffEntry, 0, count+2)
	for i := 0; i < count; i++ {
		eOff := ifdOff + 2 + i*12
		tag := bo.Uint16(tiffBytes[eOff : eOff+2])
		if (tag == 700 && len(meta.XMP) > 0) || (tag == 34675 && len(meta.ICC) > 0) {
			continue
		}
		var te tiffEntry
		te.tag = tag
		copy(te.raw[:], tiffBytes[eOff:eOff+12])
		entries = append(entries, te)
	}

	out := bytes.Clone(tiffBytes)
	if len(out)&1 == 1 {
		out = append(out, 0)
	}

	addBlobTag := func(tag, typ uint16, payload []byte) {
		if len(payload) == 0 {
			return
		}
		valOff := uint32(len(out))
		out = append(out, payload...)
		if len(out)&1 == 1 {
			out = append(out, 0)
		}
		var te tiffEntry
		te.tag = tag
		bo.PutUint16(te.raw[0:2], tag)
		bo.PutUint16(te.raw[2:4], typ)
		bo.PutUint32(te.raw[4:8], uint32(len(payload)))
		bo.PutUint32(te.raw[8:12], valOff)
		entries = append(entries, te)
	}

	if len(meta.XMP) > 0 {
		addBlobTag(700, 1, meta.XMP) // BYTE
	}
	if len(meta.ICC) > 0 {
		addBlobTag(34675, 7, meta.ICC) // UNDEFINED
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].tag < entries[j].tag
	})

	newIFDOff := uint32(len(out))
	bo.PutUint32(out[4:8], newIFDOff)

	var u16 [2]byte
	bo.PutUint16(u16[:], uint16(len(entries)))
	out = append(out, u16[:]...)
	for _, e := range entries {
		out = append(out, e.raw[:]...)
	}
	var u32 [4]byte
	bo.PutUint32(u32[:], nextIFD)
	out = append(out, u32[:]...)
	return out
}
