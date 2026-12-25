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
	"github.com/gen2brain/jxl"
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
	// Probe header to detect CR3 vs TIFF-based RAWs.
	var head [32]byte
	var headLen int
	if _, err := f.Seek(0, io.SeekStart); err == nil {
		headLen, _ = io.ReadFull(f, head[:])
	}
	isCR3 := headLen >= 12 && bytes.Equal(head[4:8], []byte("ftyp")) && string(head[8:12]) == "crx "

	// Canon CR3 stores full IFD0/ExifIFD/GPSIFD inside moov -> uuid(cr3MetaUUID) -> CMT1/CMT2/CMT4.
	if isCR3 {
		cr3Meta := extractCR3MetadataReader(f, size)
		if len(cr3Meta.EXIF) > 0 {
			meta.EXIF = cr3Meta.EXIF
		}
		if len(meta.XMP) == 0 && len(cr3Meta.XMP) > 0 {
			meta.XMP = cr3Meta.XMP
		}
		if len(meta.ICC) == 0 && len(cr3Meta.ICC) > 0 {
			meta.ICC = cr3Meta.ICC
		}
	}

	// Many TIFF-based RAWs (CR2/NEF/ARW/DNG/ORF/RW2/PEF) store EXIF directly in the outer TIFF IFD0/ExifIFD/GPSIFD
	// rather than inside an APP1 segment of the embedded preview JPEG.
	if len(meta.EXIF) == 0 && !isCR3 {
		if exif := extractCompactTIFFEXIF(f, size); len(exif) >= 26 {
			meta.EXIF = exif
		}
	}
	// If embedded preview lacked ICC or XMP, probe the leading 512KB TIFF/ISOBMFF header.
	if len(meta.ICC) == 0 || len(meta.XMP) == 0 || len(meta.EXIF) == 0 {
		if _, err := f.Seek(0, io.SeekStart); err == nil {
			probeLen := min(size, 512<<10)
			buf := make([]byte, probeLen)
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

var (
	cr3MetaBoxUUID = [16]byte{0x85, 0xc0, 0xb6, 0x87, 0x82, 0x0f, 0x11, 0xe0, 0x81, 0x11, 0xf4, 0xce, 0x46, 0x2b, 0x6a, 0x48}
	cr3XMPBoxUUID  = [16]byte{0xbe, 0x7a, 0xcf, 0xcb, 0x97, 0xa9, 0x42, 0xe8, 0x9c, 0x71, 0x99, 0x94, 0x91, 0xe3, 0xaf, 0xac}
)

type parsedTIFFTag struct {
	tag   uint16
	typ   uint16
	count uint32
	val   []byte // normalized to target byte order
}

func tiffTypeUnitSize(t uint16) int {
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

func normalizeTIFFValOrder(srcBO, dstBO binary.ByteOrder, typ uint16, raw []byte) []byte {
	out := bytes.Clone(raw)
	if srcBO == dstBO {
		return out
	}
	switch typ {
	case 3, 8:
		for i := 0; i+2 <= len(out); i += 2 {
			dstBO.PutUint16(out[i:i+2], srcBO.Uint16(out[i:i+2]))
		}
	case 4, 9, 11:
		for i := 0; i+4 <= len(out); i += 4 {
			dstBO.PutUint32(out[i:i+4], srcBO.Uint32(out[i:i+4]))
		}
	case 5, 10:
		for i := 0; i+8 <= len(out); i += 8 {
			dstBO.PutUint32(out[i:i+4], srcBO.Uint32(out[i:i+4]))
			dstBO.PutUint32(out[i+4:i+8], srcBO.Uint32(out[i+4:i+8]))
		}
	case 12:
		for i := 0; i+8 <= len(out); i += 8 {
			dstBO.PutUint64(out[i:i+8], srcBO.Uint64(out[i:i+8]))
		}
	}
	return out
}

func allowCompactIFD0Tag(tag uint16) bool {
	switch tag {
	case 0x010E, // ImageDescription
		0x010F, // Make
		0x0110, // Model
		0x0112, // Orientation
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

func allowCompactExifTag(tag uint16) bool {
	// Exclude MakerNote (0x927C) and InteroperabilityIFDPointer (0xA005) which carry file-relative offsets.
	return tag != 0x927C && tag != 0xA005
}

func readTIFFIFDTags(r io.ReadSeeker, size int64, bo, dstBO binary.ByteOrder, off int64, allow func(uint16) bool) ([]parsedTIFFTag, int64, int64) {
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
	var tags []parsedTIFFTag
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
		unit := tiffTypeUnitSize(typ)
		if unit == 0 || count == 0 {
			continue
		}
		total := int64(unit) * int64(count)
		if total <= 0 || total > 8192 {
			continue
		}
		var valBytes []byte
		if total <= 4 {
			valBytes = normalizeTIFFValOrder(bo, dstBO, typ, e[8:8+total])
		} else {
			valOff := int64(bo.Uint32(e[8:12]))
			rawVal := readRangeBounded(r, valOff, total, 8192)
			if int64(len(rawVal)) != total {
				continue
			}
			valBytes = normalizeTIFFValOrder(bo, dstBO, typ, rawVal)
		}
		tags = append(tags, parsedTIFFTag{tag: tag, typ: typ, count: count, val: valBytes})
	}
	return tags, exifPtr, gpsPtr
}

func buildCompactEXIFBlock(ifd0Tags, exifTags, gpsTags []parsedTIFFTag) []byte {
	if len(ifd0Tags) == 0 && len(exifTags) == 0 && len(gpsTags) == 0 {
		return nil
	}
	var out bytes.Buffer
	out.Write([]byte{'I', 'I', 0x2A, 0x00})
	_ = binary.Write(&out, binary.LittleEndian, uint32(8))

	writeIFDBlock := func(tags []parsedTIFFTag, subExifOffPos, subGPSOffPos *int) uint32 {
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
		_ = binary.Write(&out, binary.LittleEndian, uint32(0))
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

// extractCR3MetadataReader parses Canon CR3 CMT1 (IFD0), CMT2 (ExifIFD), CMT4 (GPSIFD) boxes
// inside moov -> uuid(cr3MetaBoxUUID) and optional top-level XMP UUID box into a compact EXIF block.
func extractCR3MetadataReader(r io.ReadSeeker, size int64) SourceMetadata {
	var meta SourceMetadata
	var ifd0Tags, exifTags, gpsTags []parsedTIFFTag

	readSingleCMT := func(buf []byte, allow func(uint16) bool) []parsedTIFFTag {
		if len(buf) < 8 {
			return nil
		}
		var bo binary.ByteOrder
		switch {
		case buf[0] == 'I' && buf[1] == 'I' && buf[2] == 0x2A && buf[3] == 0x00:
			bo = binary.LittleEndian
		case buf[0] == 'M' && buf[1] == 'M' && buf[2] == 0x00 && buf[3] == 0x2A:
			bo = binary.BigEndian
		default:
			return nil
		}
		ifdOff := int64(bo.Uint32(buf[4:8]))
		tags, _, _ := readTIFFIFDTags(bytes.NewReader(buf), int64(len(buf)), bo, binary.LittleEndian, ifdOff, allow)
		return tags
	}

	for _, b := range readISOBMFFBoxes(r, 0, size) {
		switch b.typ {
		case "uuid":
			if len(meta.XMP) == 0 && b.end-b.dataOff > 16 {
				u := readRangeBounded(r, b.dataOff, 16, 16)
				if len(u) == 16 && bytes.Equal(u, cr3XMPBoxUUID[:]) {
					if xmp := readRangeBounded(r, b.dataOff+16, b.end-(b.dataOff+16), 4<<20); len(xmp) > 0 {
						meta.XMP = xmp
					}
				}
			}
		case "moov":
			for _, mb := range readISOBMFFBoxes(r, b.dataOff, b.end) {
				if mb.typ != "uuid" || mb.end-mb.dataOff < 16 {
					continue
				}
				u := readRangeBounded(r, mb.dataOff, 16, 16)
				if len(u) != 16 || !bytes.Equal(u, cr3MetaBoxUUID[:]) {
					continue
				}
				for _, cb := range readISOBMFFBoxes(r, mb.dataOff+16, mb.end) {
					switch cb.typ {
					case "CMT1":
						if buf := readRangeBounded(r, cb.dataOff, cb.end-cb.dataOff, 2<<20); len(buf) >= 8 {
							ifd0Tags = readSingleCMT(buf, allowCompactIFD0Tag)
						}
					case "CMT2":
						if buf := readRangeBounded(r, cb.dataOff, cb.end-cb.dataOff, 2<<20); len(buf) >= 8 {
							exifTags = readSingleCMT(buf, allowCompactExifTag)
						}
					case "CMT4":
						if buf := readRangeBounded(r, cb.dataOff, cb.end-cb.dataOff, 1<<20); len(buf) >= 8 {
							gpsTags = readSingleCMT(buf, func(uint16) bool { return true })
						}
					}
				}
			}
		}
	}
	if exif := buildCompactEXIFBlock(ifd0Tags, exifTags, gpsTags); len(exif) >= 26 {
		meta.EXIF = exif
	}
	return meta
}

// extractCompactTIFFEXIF rebuilds a clean, compact (<60KB) standalone little-endian EXIF TIFF block
// containing IFD0 camera/descriptive tags + ExifIFD + GPSIFD from any TIFF or Camera RAW stream,
// stripping huge raw image strips & oversized MakerNotes so it embeds cleanly into JPEG/PNG/WebP/HEIC/AVIF/JXL.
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

	ifd0Tags, exifPtr, gpsPtr := readTIFFIFDTags(r, size, bo, binary.LittleEndian, ifd0Off, allowCompactIFD0Tag)
	var exifTags, gpsTags []parsedTIFFTag
	if exifPtr > 0 {
		exifTags, _, _ = readTIFFIFDTags(r, size, bo, binary.LittleEndian, exifPtr, allowCompactExifTag)
	}
	if gpsPtr > 0 {
		gpsTags, _, _ = readTIFFIFDTags(r, size, bo, binary.LittleEndian, gpsPtr, func(uint16) bool { return true })
	}
	return buildCompactEXIFBlock(ifd0Tags, exifTags, gpsTags)
}

type isobmffBox struct {
	typ     string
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
		out = append(out, isobmffBox{typ: typ, dataOff: dataOff, end: pos + sz})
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
				icc, prim, tr, clli, mdcv := extractColorFromIPRP(r, ch.dataOff, ch.end)
				if len(meta.ICC) == 0 && len(icc) > 0 {
					meta.ICC = icc
				}
				if meta.CICPPrimaries == 0 && prim != 0 {
					meta.CICPPrimaries = prim
					meta.CICPTransfer = tr
				}
				if len(meta.CLLI) == 0 && len(clli) == 4 {
					meta.CLLI = clli
				}
				if len(meta.MDCV) == 0 && len(mdcv) == 24 {
					meta.MDCV = mdcv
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

func extractColorFromIPRP(r io.ReadSeeker, start, end int64) (icc []byte, primaries, transfer uint16, clli, mdcv []byte) {
	for _, b := range readISOBMFFBoxes(r, start, end) {
		if b.typ != "ipco" {
			continue
		}
		for _, prop := range readISOBMFFBoxes(r, b.dataOff, b.end) {
			switch prop.typ {
			case "colr":
				raw := readRangeBounded(r, prop.dataOff, prop.end-prop.dataOff, 16<<20)
				if len(raw) < 4 {
					continue
				}
				ct := string(raw[0:4])
				if (ct == "prof" || ct == "rICC") && len(raw) >= 136 && string(raw[4+36:4+40]) == "acsp" {
					if len(icc) == 0 {
						icc = bytes.Clone(raw[4:])
					}
				} else if ct == "nclx" && len(raw) >= 10 && primaries == 0 {
					primaries = binary.BigEndian.Uint16(raw[4:6])
					transfer = binary.BigEndian.Uint16(raw[6:8])
				}
			case "clli":
				if len(clli) == 0 && prop.end-prop.dataOff == 4 {
					if raw := readRangeBounded(r, prop.dataOff, 4, 4); len(raw) == 4 {
						clli = raw
					}
				}
			case "mdcv":
				if len(mdcv) == 0 && prop.end-prop.dataOff == 24 {
					if raw := readRangeBounded(r, prop.dataOff, 24, 24); len(raw) == 24 {
						mdcv = raw
					}
				}
			}
		}
	}
	return icc, primaries, transfer, clli, mdcv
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

// extractJXLCodestreamCICP extracts ICC/CICP signaling from a bare JPEG XL codestream.
func extractJXLCodestreamCICP(data []byte) SourceMetadata {
	var meta SourceMetadata
	if _, ci, err := jxl.DecodeColor(bytes.NewReader(data), jxl.Options{FrameSizeLimit: 128 << 20}); err == nil {
		if len(ci.ICCP) >= 128 {
			meta.ICC = bytes.Clone(ci.ICCP)
		}
		if ci.Primaries == 11 {
			meta.CICPPrimaries = 12 // JXL prP3 (11) maps to CICP Display P3 (12)
		} else {
			meta.CICPPrimaries = ci.Primaries
		}
		meta.CICPTransfer = ci.Transfer
	}
	return meta
}

// extractJXLMetadata parses ISO BMFF JPEG XL container boxes for Exif, xml (XMP), and colr (ICC/nclx).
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
			if len(payload) >= 4 {
				ct := string(payload[0:4])
				if len(meta.ICC) == 0 && (ct == "prof" || ct == "rICC") && len(payload) >= 136 && string(payload[4+36:4+40]) == "acsp" {
					meta.ICC = bytes.Clone(payload[4:])
				} else if ct == "nclx" && len(payload) >= 10 && meta.CICPPrimaries == 0 {
					meta.CICPPrimaries = binary.BigEndian.Uint16(payload[4:6])
					meta.CICPTransfer = binary.BigEndian.Uint16(payload[6:8])
				}
			}
		}
	}
	return meta
}

// injectTIFFMetadata appends EXIF (IFD0 descriptive tags + ExifIFD 0x8769 + GPSIFD 0x8825),
// XMP (tag 700, Orientation reset), and ICC Profile (tag 34675) cleanly into an encoded TIFF buffer
// by relocating IFD0 to the end of the file so all existing strip/data offsets stay intact.
func injectTIFFMetadata(tiffBytes []byte, meta SourceMetadata) []byte {
	xmpPayload := meta.XMP
	if len(xmpPayload) == 0 && len(meta.ExtendedXMP) > 0 {
		xmpPayload = meta.ExtendedXMP
	}
	if len(tiffBytes) < 14 || (len(meta.EXIF) == 0 && len(meta.ICC) == 0 && len(xmpPayload) == 0) {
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
	if ifdEnd > len(tiffBytes) || count >= 0xFF00 {
		return tiffBytes
	}
	nextIFD := bo.Uint32(tiffBytes[ifdEnd-4 : ifdEnd])

	type tiffEntry struct {
		tag uint16
		raw [12]byte
	}
	existingTags := make(map[uint16]bool, count+8)
	entries := make([]tiffEntry, 0, count+16)
	for i := 0; i < count; i++ {
		eOff := ifdOff + 2 + i*12
		tag := bo.Uint16(tiffBytes[eOff : eOff+2])
		if (tag == 700 && len(xmpPayload) > 0) || (tag == 34675 && len(meta.ICC) > 0) ||
			(tag == 0x8769 && len(meta.EXIF) > 0) || (tag == 0x8825 && len(meta.EXIF) > 0) {
			continue
		}
		var te tiffEntry
		te.tag = tag
		copy(te.raw[:], tiffBytes[eOff:eOff+12])
		entries = append(entries, te)
		existingTags[tag] = true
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
		existingTags[tag] = true
	}

	addParsedTag := func(tg parsedTIFFTag) {
		if existingTags[tg.tag] {
			return
		}
		var te tiffEntry
		te.tag = tg.tag
		bo.PutUint16(te.raw[0:2], tg.tag)
		bo.PutUint16(te.raw[2:4], tg.typ)
		bo.PutUint32(te.raw[4:8], tg.count)
		if len(tg.val) <= 4 {
			copy(te.raw[8:12], tg.val)
		} else {
			if len(out)&1 == 1 {
				out = append(out, 0)
			}
			valOff := uint32(len(out))
			out = append(out, tg.val...)
			if len(out)&1 == 1 {
				out = append(out, 0)
			}
			bo.PutUint32(te.raw[8:12], valOff)
		}
		entries = append(entries, te)
		existingTags[tg.tag] = true
	}

	appendSubIFD := func(tags []parsedTIFFTag) uint32 {
		if len(tags) == 0 {
			return 0
		}
		sort.Slice(tags, func(i, j int) bool { return tags[i].tag < tags[j].tag })
		if len(out)&1 == 1 {
			out = append(out, 0)
		}
		subOff := uint32(len(out))
		heapStart := len(out) + 2 + len(tags)*12 + 4
		var heap bytes.Buffer
		var u16 [2]byte
		var u32 [4]byte
		bo.PutUint16(u16[:], uint16(len(tags)))
		out = append(out, u16[:]...)
		for _, tg := range tags {
			var raw [12]byte
			bo.PutUint16(raw[0:2], tg.tag)
			bo.PutUint16(raw[2:4], tg.typ)
			bo.PutUint32(raw[4:8], tg.count)
			if len(tg.val) <= 4 {
				copy(raw[8:12], tg.val)
			} else {
				if heap.Len()&1 == 1 {
					heap.WriteByte(0)
				}
				bo.PutUint32(raw[8:12], uint32(heapStart+heap.Len()))
				heap.Write(tg.val)
			}
			out = append(out, raw[:]...)
		}
		bo.PutUint32(u32[:], 0)
		out = append(out, u32[:]...)
		out = append(out, heap.Bytes()...)
		if len(out)&1 == 1 {
			out = append(out, 0)
		}
		return subOff
	}

	// Inject EXIF IFD0 descriptive tags + ExifIFD (0x8769) + GPSIFD (0x8825) normalized to output byte order.
	if len(meta.EXIF) >= 8 {
		srcExif := ResetEXIFOrientation(meta.EXIF)
		var srcBO binary.ByteOrder
		switch {
		case srcExif[0] == 'I' && srcExif[1] == 'I' && srcExif[2] == 0x2A && srcExif[3] == 0x00:
			srcBO = binary.LittleEndian
		case srcExif[0] == 'M' && srcExif[1] == 'M' && srcExif[2] == 0x00 && srcExif[3] == 0x2A:
			srcBO = binary.BigEndian
		}
		if srcBO != nil {
			srcIFD0 := int64(srcBO.Uint32(srcExif[4:8]))
			r := bytes.NewReader(srcExif)
			sz := int64(len(srcExif))
			ifd0Tags, exifPtr, gpsPtr := readTIFFIFDTags(r, sz, srcBO, bo, srcIFD0, func(tag uint16) bool {
				return allowCompactIFD0Tag(tag) && tag != 0x0112
			})
			for _, tg := range ifd0Tags {
				addParsedTag(tg)
			}
			if exifPtr > 0 {
				if exifTags, _, _ := readTIFFIFDTags(r, sz, srcBO, bo, exifPtr, allowCompactExifTag); len(exifTags) > 0 {
					if off := appendSubIFD(exifTags); off > 0 {
						var ptr [4]byte
						bo.PutUint32(ptr[:], off)
						addParsedTag(parsedTIFFTag{tag: 0x8769, typ: 4, count: 1, val: ptr[:]})
					}
				}
			}
			if gpsPtr > 0 {
				if gpsTags, _, _ := readTIFFIFDTags(r, sz, srcBO, bo, gpsPtr, func(uint16) bool { return true }); len(gpsTags) > 0 {
					if off := appendSubIFD(gpsTags); off > 0 {
						var ptr [4]byte
						bo.PutUint32(ptr[:], off)
						addParsedTag(parsedTIFFTag{tag: 0x8825, typ: 4, count: 1, val: ptr[:]})
					}
				}
			}
		}
	}

	if len(xmpPayload) > 0 {
		addBlobTag(700, 1, ResetXMPOrientation(xmpPayload)) // BYTE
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

// patchISOBMFFNCLX patches the primary colr/nclx box inside an AVIF/HEIC container in place.
func patchISOBMFFNCLX(data []byte, primaries, transfer, matrix uint16, fullRange bool) []byte {
	out := bytes.Clone(data)
	r := bytes.NewReader(out)
	for _, top := range readISOBMFFBoxes(r, 0, int64(len(out))) {
		if top.typ != "meta" || top.dataOff+4 > top.end {
			continue
		}
		for _, ch := range readISOBMFFBoxes(r, top.dataOff+4, top.end) {
			if ch.typ != "iprp" {
				continue
			}
			for _, ip := range readISOBMFFBoxes(r, ch.dataOff, ch.end) {
				if ip.typ != "ipco" {
					continue
				}
				for _, prop := range readISOBMFFBoxes(r, ip.dataOff, ip.end) {
					if prop.typ == "colr" && prop.end-prop.dataOff >= 11 &&
						string(out[prop.dataOff:prop.dataOff+4]) == "nclx" {
						binary.BigEndian.PutUint16(out[prop.dataOff+4:prop.dataOff+6], primaries)
						binary.BigEndian.PutUint16(out[prop.dataOff+6:prop.dataOff+8], transfer)
						binary.BigEndian.PutUint16(out[prop.dataOff+8:prop.dataOff+10], matrix)
						if fullRange {
							out[prop.dataOff+10] = 0x80
						} else {
							out[prop.dataOff+10] = 0x00
						}
						return out
					}
				}
			}
		}
	}
	return out
}

func makeISOBMFFBox(typ string, body []byte) []byte {
	out := make([]byte, 8+len(body))
	binary.BigEndian.PutUint32(out[0:4], uint32(len(out)))
	copy(out[4:8], typ)
	copy(out[8:], body)
	return out
}

func makeISOBMFFFullBox(typ string, version uint8, flags uint32, body []byte) []byte {
	full := make([]byte, 4+len(body))
	full[0] = version
	full[1] = byte(flags >> 16)
	full[2] = byte(flags >> 8)
	full[3] = byte(flags)
	copy(full[4:], body)
	return makeISOBMFFBox(typ, full)
}

// injectAVIFMetadata injects EXIF (Exif item + cdsc), XMP (mime application/rdf+xml + cdsc),
// ICC (colr/prof), and HDR clli/mdcv properties in ipco/ipma into an encoded AVIF file cleanly.
func injectAVIFMetadata(avifBytes []byte, meta SourceMetadata) []byte {
	xmpPayload := meta.XMP
	if len(xmpPayload) == 0 && len(meta.ExtendedXMP) > 0 {
		xmpPayload = meta.ExtendedXMP
	}
	clli4 := encodeISOBMFFCLLI(meta.CLLI)
	hasMDCV := len(meta.MDCV) == 24
	if len(avifBytes) < 32 || (len(meta.EXIF) == 0 && len(xmpPayload) == 0 && len(meta.ICC) == 0 && len(clli4) == 0 && !hasMDCV) {
		return avifBytes
	}
	r := bytes.NewReader(avifBytes)
	sz := int64(len(avifBytes))
	topBoxes := readISOBMFFBoxes(r, 0, sz)

	var ftypRaw []byte
	var metaBox isobmffBox
	var foundMeta bool
	for _, b := range topBoxes {
		switch b.typ {
		case "ftyp":
			ftypRaw = avifBytes[b.dataOff-8 : b.end]
		case "meta":
			metaBox = b
			foundMeta = true
		}
	}
	if len(ftypRaw) == 0 || !foundMeta || metaBox.dataOff+4 > metaBox.end {
		return avifBytes
	}

	children := readISOBMFFBoxes(r, metaBox.dataOff+4, metaBox.end)
	var hdlrRaw []byte
	var primaryID uint16 = 1
	var ilocRaw, iinfRaw, irefRaw, ipcoRaw, ipmaRaw []byte
	var idatOff int64
	for _, ch := range children {
		switch ch.typ {
		case "hdlr":
			hdlrRaw = avifBytes[ch.dataOff-8 : ch.end]
		case "pitm":
			p := avifBytes[ch.dataOff:ch.end]
			if len(p) >= 6 {
				if p[0] == 0 {
					primaryID = binary.BigEndian.Uint16(p[4:6])
				} else if len(p) >= 8 {
					primaryID = uint16(binary.BigEndian.Uint32(p[4:8]))
				}
			}
		case "iloc":
			ilocRaw = avifBytes[ch.dataOff:ch.end]
		case "iinf":
			iinfRaw = avifBytes[ch.dataOff:ch.end]
		case "iref":
			irefRaw = avifBytes[ch.dataOff:ch.end]
		case "idat":
			idatOff = ch.dataOff
		case "iprp":
			for _, ip := range readISOBMFFBoxes(r, ch.dataOff, ch.end) {
				if ip.typ == "ipco" {
					ipcoRaw = avifBytes[ip.dataOff:ip.end]
				} else if ip.typ == "ipma" {
					ipmaRaw = avifBytes[ip.dataOff:ip.end]
				}
			}
		}
	}
	if len(hdlrRaw) == 0 || len(ilocRaw) == 0 || len(iinfRaw) == 0 || len(ipcoRaw) == 0 || len(ipmaRaw) == 0 {
		return avifBytes
	}

	// Parse existing items from iinf + iloc.
	locs := parseILOC(ilocRaw)
	type avifItem struct {
		id      uint16
		infeBox []byte // raw fullbox bytes of infe
		payload []byte
	}
	var items []avifItem
	var maxID uint16

	if len(iinfRaw) < 6 {
		return avifBytes
	}
	iinfPos := 4
	var iinfCnt int
	if iinfRaw[0] == 0 {
		iinfCnt = int(binary.BigEndian.Uint16(iinfRaw[iinfPos : iinfPos+2]))
		iinfPos += 2
	} else if len(iinfRaw) >= 8 {
		iinfCnt = int(binary.BigEndian.Uint32(iinfRaw[iinfPos : iinfPos+4]))
		iinfPos += 4
	}
	for i := 0; i < iinfCnt && iinfPos+8 <= len(iinfRaw); i++ {
		bsz := int(binary.BigEndian.Uint32(iinfRaw[iinfPos : iinfPos+4]))
		if bsz < 16 || iinfPos+bsz > len(iinfRaw) {
			return avifBytes
		}
		boxBytes := iinfRaw[iinfPos : iinfPos+bsz]
		iinfPos += bsz
		if string(boxBytes[4:8]) != "infe" {
			continue
		}
		ver := boxBytes[8]
		var id uint16
		if ver == 2 && len(boxBytes) >= 20 {
			id = binary.BigEndian.Uint16(boxBytes[12:14])
		} else if ver == 3 && len(boxBytes) >= 22 {
			id = uint16(binary.BigEndian.Uint32(boxBytes[12:16]))
		} else {
			return avifBytes
		}
		loc, ok := locs[uint32(id)]
		if !ok {
			return avifBytes
		}
		payload := readILOCItem(r, sz, idatOff, loc, 128<<20)
		if payload == nil {
			return avifBytes
		}
		if id > maxID {
			maxID = id
		}
		items = append(items, avifItem{id: id, infeBox: boxBytes, payload: payload})
	}
	if len(items) == 0 {
		return avifBytes
	}

	// Clone ipco and optionally append ICC colr/prof, clli, and mdcv properties + associate in ipma.
	newIPCO := bytes.Clone(ipcoRaw)
	newIPMA := bytes.Clone(ipmaRaw)
	propCount := len(readISOBMFFBoxes(bytes.NewReader(ipcoRaw), 0, int64(len(ipcoRaw))))
	appendIPCOProp := func(boxBytes []byte) {
		if propCount >= 126 {
			return
		}
		if updatedIPMA, ok := appendIPMAProperty(newIPMA, primaryID, byte(propCount+1)); ok {
			newIPCO = append(newIPCO, boxBytes...)
			newIPMA = updatedIPMA
			propCount++
		}
	}
	if len(meta.ICC) >= 128 {
		colrBody := append([]byte("prof"), meta.ICC...)
		appendIPCOProp(makeISOBMFFBox("colr", colrBody))
	}
	if len(clli4) == 4 {
		appendIPCOProp(makeISOBMFFBox("clli", clli4))
	}
	if hasMDCV {
		appendIPCOProp(makeISOBMFFBox("mdcv", meta.MDCV))
	}

	// Keep existing iref child boxes (e.g. auxl for alpha) and append cdsc references for EXIF / XMP.
	var irefBody []byte
	if len(irefRaw) > 4 {
		irefBody = append(irefBody, irefRaw[4:]...)
	}
	addCDSC := func(fromID, toID uint16) {
		var b [6]byte
		binary.BigEndian.PutUint16(b[0:2], fromID)
		binary.BigEndian.PutUint16(b[2:4], 1)
		binary.BigEndian.PutUint16(b[4:6], toID)
		irefBody = append(irefBody, makeISOBMFFBox("cdsc", b[:])...)
	}

	if len(meta.EXIF) > 0 {
		maxID++
		exifID := maxID
		var infeBody bytes.Buffer
		_ = binary.Write(&infeBody, binary.BigEndian, exifID)
		_ = binary.Write(&infeBody, binary.BigEndian, uint16(0))
		infeBody.WriteString("Exif")
		infeBody.WriteString("exif\x00")
		exifData := make([]byte, 4+len(meta.EXIF))
		copy(exifData[4:], ResetEXIFOrientation(meta.EXIF))
		items = append(items, avifItem{
			id:      exifID,
			infeBox: makeISOBMFFFullBox("infe", 2, 0, infeBody.Bytes()),
			payload: exifData,
		})
		addCDSC(exifID, primaryID)
	}
	if len(xmpPayload) > 0 {
		maxID++
		xmpID := maxID
		var infeBody bytes.Buffer
		_ = binary.Write(&infeBody, binary.BigEndian, xmpID)
		_ = binary.Write(&infeBody, binary.BigEndian, uint16(0))
		infeBody.WriteString("mime")
		infeBody.WriteString("xmp\x00")
		infeBody.WriteString("application/rdf+xml\x00\x00")
		items = append(items, avifItem{
			id:      xmpID,
			infeBox: makeISOBMFFFullBox("infe", 2, 0, infeBody.Bytes()),
			payload: ResetXMPOrientation(xmpPayload),
		})
		addCDSC(xmpID, primaryID)
	}

	buildMeta := func(mdatDataStart uint32) []byte {
		var pitmBody [2]byte
		binary.BigEndian.PutUint16(pitmBody[:], primaryID)
		pitmBox := makeISOBMFFFullBox("pitm", 0, 0, pitmBody[:])

		var ilocBody bytes.Buffer
		ilocBody.Write([]byte{0x44, 0x00})
		_ = binary.Write(&ilocBody, binary.BigEndian, uint16(len(items)))
		off := mdatDataStart
		for _, it := range items {
			_ = binary.Write(&ilocBody, binary.BigEndian, it.id)
			_ = binary.Write(&ilocBody, binary.BigEndian, uint16(0))
			_ = binary.Write(&ilocBody, binary.BigEndian, uint16(1))
			_ = binary.Write(&ilocBody, binary.BigEndian, off)
			_ = binary.Write(&ilocBody, binary.BigEndian, uint32(len(it.payload)))
			off += uint32(len(it.payload))
		}
		ilocBox := makeISOBMFFFullBox("iloc", 0, 0, ilocBody.Bytes())

		var iinfBody bytes.Buffer
		_ = binary.Write(&iinfBody, binary.BigEndian, uint16(len(items)))
		for _, it := range items {
			iinfBody.Write(it.infeBox)
		}
		iinfBox := makeISOBMFFFullBox("iinf", 0, 0, iinfBody.Bytes())

		iprpBox := makeISOBMFFBox("iprp", append(makeISOBMFFBox("ipco", newIPCO), makeISOBMFFBox("ipma", newIPMA)...))

		var mb bytes.Buffer
		mb.Write(hdlrRaw)
		mb.Write(pitmBox)
		mb.Write(ilocBox)
		mb.Write(iinfBox)
		if len(irefBody) > 0 {
			mb.Write(makeISOBMFFFullBox("iref", 0, 0, irefBody))
		}
		mb.Write(iprpBox)
		return makeISOBMFFFullBox("meta", 0, 0, mb.Bytes())
	}

	metaPass1 := buildMeta(0)
	mdatDataStart := uint32(len(ftypRaw) + len(metaPass1) + 8)
	metaFinal := buildMeta(mdatDataStart)

	var mdatPayload bytes.Buffer
	for _, it := range items {
		mdatPayload.Write(it.payload)
	}
	mdatBox := makeISOBMFFBox("mdat", mdatPayload.Bytes())

	out := make([]byte, 0, len(ftypRaw)+len(metaFinal)+len(mdatBox))
	out = append(out, ftypRaw...)
	out = append(out, metaFinal...)
	out = append(out, mdatBox...)
	return out
}

func appendIPMAProperty(ipmaPayload []byte, targetID uint16, propIdx byte) ([]byte, bool) {
	// ipmaPayload starts at version(1) + flags(3) + entry_count(4)
	if len(ipmaPayload) < 8 {
		return nil, false
	}
	ver := ipmaPayload[0]
	flags := uint32(ipmaPayload[1])<<16 | uint32(ipmaPayload[2])<<8 | uint32(ipmaPayload[3])
	if ver != 0 || flags&1 != 0 {
		return nil, false
	}
	entryCount := int(binary.BigEndian.Uint32(ipmaPayload[4:8]))
	pos := 8
	var out bytes.Buffer
	out.Write(ipmaPayload[:8])
	patched := false
	for i := 0; i < entryCount; i++ {
		if pos+3 > len(ipmaPayload) {
			return nil, false
		}
		id := binary.BigEndian.Uint16(ipmaPayload[pos : pos+2])
		assocCnt := int(ipmaPayload[pos+2])
		if pos+3+assocCnt > len(ipmaPayload) {
			return nil, false
		}
		out.Write(ipmaPayload[pos : pos+2])
		if id == targetID && assocCnt < 255 {
			out.WriteByte(byte(assocCnt + 1))
			out.Write(ipmaPayload[pos+3 : pos+3+assocCnt])
			out.WriteByte(propIdx)
			patched = true
		} else {
			out.WriteByte(byte(assocCnt))
			out.Write(ipmaPayload[pos+3 : pos+3+assocCnt])
		}
		pos += 3 + assocCnt
	}
	if !patched {
		return nil, false
	}
	return out.Bytes(), true
}

// injectJXLMetadata wraps a bare JPEG XL codestream (or updates an existing JXL container)
// with ISO/IEC 18181-2 container boxes: JXL signature + ftyp + jxlc + optional Exif / xml / colr.
func injectJXLMetadata(jxlBytes []byte, meta SourceMetadata, hdrNCLX bool) []byte {
	xmpPayload := meta.XMP
	if len(xmpPayload) == 0 && len(meta.ExtendedXMP) > 0 {
		xmpPayload = meta.ExtendedXMP
	}
	if len(jxlBytes) < 2 {
		return jxlBytes
	}
	if !hdrNCLX && len(meta.EXIF) == 0 && len(xmpPayload) == 0 && len(meta.ICC) == 0 {
		return jxlBytes
	}
	var cs []byte
	if jxlBytes[0] == 0xFF && jxlBytes[1] == 0x0A {
		cs = jxlBytes
	} else if isJXLContainerHeader(jxlBytes) {
		for _, b := range readISOBMFFBoxes(bytes.NewReader(jxlBytes), 0, int64(len(jxlBytes))) {
			if b.typ == "jxlc" {
				cs = jxlBytes[b.dataOff:b.end]
				break
			}
		}
		if len(cs) == 0 {
			return jxlBytes
		}
	} else {
		return jxlBytes
	}

	var out bytes.Buffer
	// 1. JXL Signature box (12 bytes)
	out.Write([]byte{0x00, 0x00, 0x00, 0x0C, 'J', 'X', 'L', ' ', 0x0D, 0x0A, 0x87, 0x0A})
	// 2. ftyp box (20 bytes)
	out.Write(makeISOBMFFBox("ftyp", []byte("jxl \x00\x00\x00\x00jxl ")))
	// 3. jxlc codestream box
	out.Write(makeISOBMFFBox("jxlc", cs))
	// 4. Optional colr box (HDR nclx(9,16,9,full) or SDR ICC prof)
	if hdrNCLX {
		var nclx [11]byte
		copy(nclx[0:4], "nclx")
		binary.BigEndian.PutUint16(nclx[4:6], 9)  // BT.2020
		binary.BigEndian.PutUint16(nclx[6:8], 16) // PQ
		binary.BigEndian.PutUint16(nclx[8:10], 9) // BT.2020-NCL
		nclx[10] = 0x80                           // full range
		out.Write(makeISOBMFFBox("colr", nclx[:]))
	} else if len(meta.ICC) >= 128 {
		out.Write(makeISOBMFFBox("colr", append([]byte("prof"), meta.ICC...)))
	}
	// 5. Optional Exif box (4-byte TIFF offset = 0 + TIFF bytes)
	if len(meta.EXIF) > 0 {
		exifBody := make([]byte, 4+len(meta.EXIF))
		copy(exifBody[4:], ResetEXIFOrientation(meta.EXIF))
		out.Write(makeISOBMFFBox("Exif", exifBody))
	}
	// 6. Optional xml (XMP) box
	if len(xmpPayload) > 0 {
		out.Write(makeISOBMFFBox("xml ", ResetXMPOrientation(xmpPayload)))
	}
	return out.Bytes()
}

// patchJXLCodestreamBT2100PQ rewrites ImageMetadata.color_encoding in a Modular 16-bit JXL
// codestream (generated by jxl.Encode with Lossless:true) from default sRGB to BT.2100 + PQ
// while preserving the byte-aligned frame payload untouched.
func patchJXLCodestreamBT2100PQ(cs []byte) []byte {
	if len(cs) < 6 || cs[0] != 0xFF || cs[1] != 0x0A {
		return cs
	}
	type bitR struct {
		b   []byte
		pos int
	}
	readBits := func(r *bitR, n int) (uint32, bool) {
		if n < 0 || n > 32 || r.pos+n > len(r.b)*8 {
			return 0, false
		}
		var v uint32
		for i := 0; i < n; i++ {
			bp := r.pos + i
			if (r.b[bp>>3]>>(bp&7))&1 != 0 {
				v |= 1 << uint(i)
			}
		}
		r.pos += n
		return v, true
	}
	readU32 := func(r *bitR, d [4][2]int) (uint32, bool) {
		sel, ok := readBits(r, 2)
		if !ok {
			return 0, false
		}
		nBits, off := d[sel][0], d[sel][1]
		var v uint32
		if nBits > 0 {
			v, ok = readBits(r, nBits)
			if !ok {
				return 0, false
			}
		}
		return v + uint32(off), true
	}
	skipSize := func(r *bitR) bool {
		div8, ok := readBits(r, 1)
		if !ok {
			return false
		}
		if div8 == 1 {
			if _, ok := readBits(r, 5); !ok {
				return false
			}
		} else {
			if _, ok := readU32(r, [4][2]int{{9, 0}, {13, 0}, {18, 0}, {30, 0}}); !ok {
				return false
			}
		}
		ratio, ok := readBits(r, 3)
		if !ok {
			return false
		}
		if ratio == 0 {
			if div8 == 1 {
				if _, ok := readBits(r, 5); !ok {
					return false
				}
			} else {
				if _, ok := readU32(r, [4][2]int{{9, 0}, {13, 0}, {18, 0}, {30, 0}}); !ok {
					return false
				}
			}
		}
		return true
	}
	skipDepth := func(r *bitR) bool {
		flt, ok := readBits(r, 1)
		if !ok || flt != 0 {
			return false
		}
		_, ok = readU32(r, [4][2]int{{0, 8}, {0, 10}, {0, 12}, {6, 1}})
		return ok
	}

	r := &bitR{b: cs, pos: 16}
	if !skipSize(r) {
		return cs
	}
	// ImageMetadata: all_default=0, extra_fields=0
	allDef, ok := readBits(r, 1)
	if !ok || allDef != 0 {
		return cs
	}
	extraFields, ok := readBits(r, 1)
	if !ok || extraFields != 0 {
		return cs
	}
	if !skipDepth(r) {
		return cs
	}
	// modular_16bit_sufficient
	if _, ok := readBits(r, 1); !ok {
		return cs
	}
	numExtra, ok := readU32(r, [4][2]int{{0, 0}, {0, 1}, {4, 2}, {12, 1}})
	if !ok || numExtra > 4 {
		return cs
	}
	for i := uint32(0); i < numExtra; i++ {
		ecDef, ok := readBits(r, 1)
		if !ok {
			return cs
		}
		if ecDef == 0 {
			ecType, ok := readU32(r, [4][2]int{{0, 0}, {0, 1}, {4, 2}, {6, 18}})
			if !ok {
				return cs
			}
			if !skipDepth(r) {
				return cs
			}
			if _, ok := readU32(r, [4][2]int{{0, 0}, {0, 3}, {0, 4}, {3, 1}}); !ok {
				return cs
			}
			nameLen, ok := readU32(r, [4][2]int{{0, 0}, {4, 0}, {5, 16}, {10, 48}})
			if !ok {
				return cs
			}
			if _, ok := readBits(r, int(nameLen)*8); !ok {
				return cs
			}
			if ecType == 0 { // ecAlpha
				if _, ok := readBits(r, 1); !ok {
					return cs
				}
			}
		}
	}
	// xyb_encoded (must be 0 for modular raw PQ samples)
	xyb, ok := readBits(r, 1)
	if !ok || xyb != 0 {
		return cs
	}
	colorBitPos := r.pos
	colorAllDef, ok := readBits(r, 1)
	if !ok || colorAllDef != 1 {
		return cs
	}
	// extensions = u64(0) (2 bits: 00)
	extSel, ok := readBits(r, 2)
	if !ok || extSel != 0 {
		return cs
	}
	// customTransformData: all_default = 1 (1 bit)
	xformDef, ok := readBits(r, 1)
	if !ok || xformDef != 1 {
		return cs
	}
	headerEndBitPos := r.pos
	oldFrameByte := (headerEndBitPos + 7) / 8
	if oldFrameByte > len(cs) {
		return cs
	}

	// Splice new header bitstream with BT.2100 + PQ colorEncoding and re-align to byte boundary.
	var hdrBuf []byte
	var acc uint64
	var accBits uint
	putBits := func(v uint64, n uint) {
		acc |= (v & ((uint64(1) << n) - 1)) << accBits
		accBits += n
		for accBits >= 8 {
			hdrBuf = append(hdrBuf, byte(acc))
			acc >>= 8
			accBits -= 8
		}
	}
	copyBitRange := func(start, end int) {
		for p := start; p < end; p++ {
			b := uint64((cs[p>>3] >> uint(p&7)) & 1)
			putBits(b, 1)
		}
	}

	copyBitRange(0, colorBitPos)
	// colorEncoding: all_default=0, wantICC=0, space=csRGB(0), white=wpD65(1),
	// prim=prBT2100(9), haveGamma=0, tf=tfPQ(16), renderingIntent=riRelative(1)
	putBits(0, 1)   // all_default = false
	putBits(0, 1)   // wantICC = false
	putBits(0, 2)   // enum(0) = csRGB
	putBits(1, 2)   // enum(1) = wpD65
	putBits(2, 2)   // enum selector 2 (dBitsOff(4, 2))
	putBits(9-2, 4) // prBT2100 = 9
	putBits(0, 1)   // haveGamma = false
	putBits(2, 2)   // enum selector 2 (dBitsOff(4, 2))
	putBits(16-2, 4) // tfPQ = 16
	putBits(1, 2)   // enum(1) = riRelative
	copyBitRange(colorBitPos+1, headerEndBitPos)
	if accBits > 0 {
		hdrBuf = append(hdrBuf, byte(acc))
	}

	out := make([]byte, 0, len(hdrBuf)+len(cs)-oldFrameByte)
	out = append(out, hdrBuf...)
	out = append(out, cs[oldFrameByte:]...)
	return out
}
