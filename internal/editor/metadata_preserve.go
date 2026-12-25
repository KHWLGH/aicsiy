package editor

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"hash/crc32"
	"io"
	"os"
	"strings"

	"aicsiy/internal/archive"
	"aicsiy/internal/radiance"
)

// SourceMetadata holds raw EXIF (TIFF payload), XMP XML, IPTC (APP13), ICC profile bytes,
// and CICP color signaling extracted from a source image so edited exports preserve camera info,
// GPS, timestamps, IPTC captions, and wide-gamut color profiles.
type SourceMetadata struct {
	EXIF          []byte // Raw TIFF payload starting with "II*\0" or "MM\0*" (without "Exif\0\0")
	XMP           []byte // Raw UTF-8 XMP XML document
	ICC           []byte // Raw ICC color profile bytes
	IPTC          []byte // Raw JPEG APP13 Photoshop 3.0 / IPTC payload
	CICPPrimaries uint16 // Detected CICP primaries (e.g. 12 = Display P3, 9 = BT.2020)
	CICPTransfer  uint16 // Detected CICP transfer (e.g. 13 = sRGB, 16 = PQ, 18 = HLG)
}

// IsEmpty reports whether no embeddable metadata blocks were extracted.
func (m SourceMetadata) IsEmpty() bool {
	return len(m.EXIF) == 0 && len(m.XMP) == 0 && len(m.ICC) == 0 && len(m.IPTC) == 0
}

// ExtractMetadataFile reads path and extracts EXIF, XMP, and ICC blocks across JPEG, PNG, WebP,
// TIFF, PSD, HEIC/HEIF, AVIF, JXL, and Camera RAW files (streaming large RAW/ISOBMFF files safely).
func ExtractMetadataFile(path string) SourceMetadata {
	if path == "" {
		return SourceMetadata{}
	}
	if archive.IsVirtualPath(path) {
		data, err := archive.ReadEntry(context.Background(), path, 128<<20)
		if err != nil || len(data) == 0 {
			return SourceMetadata{}
		}
		return ExtractMetadata(data)
	}
	f, err := os.Open(path)
	if err != nil {
		return SourceMetadata{}
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() <= 0 {
		return SourceMetadata{}
	}
	size := info.Size()
	var head [32]byte
	n, _ := io.ReadFull(f, head[:])
	headSlice := head[:n]

	if isRAWExt(path) {
		return extractRAWMetadataFile(f, size)
	}
	if isISOBMFFHeader(headSlice) {
		return extractISOBMFFMetadataReader(f, size)
	}
	// Cap full-file reads for remaining formats (JPEG/PNG/WebP/TIFF/PSD/JXL) to 256MB.
	if size > 256<<20 {
		return SourceMetadata{}
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return SourceMetadata{}
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return SourceMetadata{}
	}
	return ExtractMetadata(data)
}

// ExtractMetadata extracts raw EXIF (TIFF), XMP, and ICC chunks from JPEG, PNG, WebP, TIFF, PSD, HEIC/AVIF, or JXL bytes.
func ExtractMetadata(data []byte) SourceMetadata {
	if len(data) < 12 {
		return SourceMetadata{}
	}
	switch {
	case data[0] == 0xFF && data[1] == 0xD8:
		return extractJPEGMetadata(data)
	case bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}):
		return extractPNGMetadata(data)
	case bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
		return extractWebPMetadata(data)
	case (data[0] == 'I' && data[1] == 'I' && data[2] == 0x2A && data[3] == 0x00) ||
		(data[0] == 'M' && data[1] == 'M' && data[2] == 0x00 && data[3] == 0x2A):
		return extractTIFFMetadata(data)
	case bytes.Equal(data[:4], []byte("8BPS")):
		return extractPSDMetadata(data)
	case isISOBMFFHeader(data):
		if len(data) >= 12 && string(data[8:12]) == "crx " {
			return extractCR3MetadataReader(bytes.NewReader(data), int64(len(data)))
		}
		return extractISOBMFFMetadataBytes(data)
	case isJXLContainerHeader(data):
		return extractJXLMetadata(data)
	case len(data) >= 2 && data[0] == 0xFF && data[1] == 0x0A:
		return extractJXLCodestreamCICP(data)
	}
	return SourceMetadata{}
}

func extractJPEGMetadata(data []byte) SourceMetadata {
	var meta SourceMetadata
	var iccParts map[int][]byte
	var iccTotal int

	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xFF {
			break
		}
		for pos < len(data) && data[pos] == 0xFF {
			pos++
		}
		if pos >= len(data) {
			break
		}
		marker := data[pos]
		pos++
		if marker == 0xD9 || marker == 0xDA { // EOI or SOS
			break
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if pos+2 > len(data) {
			break
		}
		segLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		if segLen < 2 || pos+segLen > len(data) {
			break
		}
		payload := data[pos+2 : pos+segLen]
		pos += segLen

		switch marker {
		case 0xE1: // APP1: Exif or XMP
			if len(meta.EXIF) == 0 && len(payload) > 6 && bytes.Equal(payload[:6], []byte("Exif\x00\x00")) {
				meta.EXIF = bytes.Clone(payload[6:])
			} else if len(meta.XMP) == 0 && len(payload) > 29 && bytes.Equal(payload[:29], []byte("http://ns.adobe.com/xap/1.0/\x00")) {
				meta.XMP = bytes.Clone(payload[29:])
			}
		case 0xE2: // APP2: ICC_PROFILE
			const hdr = "ICC_PROFILE\x00"
			if len(payload) > len(hdr)+2 && bytes.Equal(payload[:len(hdr)], []byte(hdr)) {
				seq := int(payload[len(hdr)])
				cnt := int(payload[len(hdr)+1])
				if seq >= 1 && cnt >= seq && cnt <= 255 {
					if iccParts == nil {
						iccParts = make(map[int][]byte, cnt)
						iccTotal = cnt
					}
					if cnt == iccTotal {
						iccParts[seq] = payload[len(hdr)+2:]
					}
				}
			}
		case 0xED: // APP13: Photoshop 3.0 / IPTC
			if len(meta.IPTC) == 0 && len(payload) > 14 &&
				(bytes.HasPrefix(payload, []byte("Photoshop 3.0\x00")) || bytes.Contains(payload[:min(len(payload), 32)], []byte("8BIM"))) {
				meta.IPTC = bytes.Clone(payload)
			}
		}
	}

	if iccTotal > 0 && len(iccParts) == iccTotal {
		var buf bytes.Buffer
		for i := 1; i <= iccTotal; i++ {
			buf.Write(iccParts[i])
		}
		meta.ICC = buf.Bytes()
	}
	return meta
}

func extractPNGMetadata(data []byte) SourceMetadata {
	var meta SourceMetadata
	if prim, tr := radiance.PNGColor(data); prim != 0 || tr != 0 {
		meta.CICPPrimaries = prim
		meta.CICPTransfer = tr
	}
	pos := 8
	for pos+12 <= len(data) {
		chunkLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		chunkType := string(data[pos+4 : pos+8])
		next := pos + 12 + chunkLen
		if chunkLen < 0 || next > len(data) || next <= pos {
			break
		}
		payload := data[pos+8 : pos+8+chunkLen]
		pos = next
		switch chunkType {
		case "eXIf":
			if len(meta.EXIF) == 0 && len(payload) >= 8 {
				meta.EXIF = bytes.Clone(payload)
			}
		case "iCCP":
			if len(meta.ICC) == 0 {
				nul := bytes.IndexByte(payload, 0)
				if nul > 0 && nul+2 < len(payload) && payload[nul+1] == 0 {
					if zr, err := zlib.NewReader(bytes.NewReader(payload[nul+2:])); err == nil {
						if icc, err := io.ReadAll(io.LimitReader(zr, 16<<20)); err == nil && len(icc) >= 128 {
							meta.ICC = icc
						}
						_ = zr.Close()
					}
				}
			}
		case "iTXt":
			const xmpKey = "XML:com.adobe.xmp\x00"
			if len(meta.XMP) == 0 && len(payload) > len(xmpKey)+4 && bytes.Equal(payload[:len(xmpKey)], []byte(xmpKey)) {
				rest := payload[len(xmpKey):]
				compFlag := rest[0]
				// skip compFlag(1), compMethod(1), langTag(\0), transKey(\0)
				i := 2
				for skips := 0; skips < 2 && i < len(rest); skips++ {
					n := bytes.IndexByte(rest[i:], 0)
					if n < 0 {
						i = len(rest)
						break
					}
					i += n + 1
				}
				if i < len(rest) {
					if compFlag == 0 {
						meta.XMP = bytes.Clone(rest[i:])
					} else if zr, err := zlib.NewReader(bytes.NewReader(rest[i:])); err == nil {
						if xmp, err := io.ReadAll(io.LimitReader(zr, 4<<20)); err == nil {
							meta.XMP = xmp
						}
						_ = zr.Close()
					}
				}
			}
		case "IEND":
			return meta
		}
	}
	return meta
}

func extractWebPMetadata(data []byte) SourceMetadata {
	var meta SourceMetadata
	pos := 12
	for pos+8 <= len(data) {
		fourCC := string(data[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		pos += 8
		if size < 0 || pos+size > len(data) {
			break
		}
		payload := data[pos : pos+size]
		pos += size
		if size&1 == 1 && pos < len(data) {
			pos++
		}
		switch fourCC {
		case "ICCP":
			if len(meta.ICC) == 0 && len(payload) >= 128 {
				meta.ICC = bytes.Clone(payload)
			}
		case "EXIF":
			if len(meta.EXIF) == 0 && len(payload) >= 8 {
				p := payload
				if bytes.HasPrefix(p, []byte("Exif\x00\x00")) {
					p = p[6:]
				}
				meta.EXIF = bytes.Clone(p)
			}
		case "XMP ":
			if len(meta.XMP) == 0 && len(payload) > 0 {
				meta.XMP = bytes.Clone(payload)
			}
		}
	}
	return meta
}

func extractTIFFMetadata(data []byte) SourceMetadata {
	var meta SourceMetadata
	if len(data) < 8 {
		return meta
	}
	var bo binary.ByteOrder = binary.LittleEndian
	if data[0] == 'M' {
		bo = binary.BigEndian
	}
	ifdOff := int(bo.Uint32(data[4:8]))
	if ifdOff < 8 || ifdOff+2 > len(data) {
		return meta
	}
	count := int(bo.Uint16(data[ifdOff : ifdOff+2]))
	off := ifdOff + 2
	for i := 0; i < count && off+12 <= len(data); i++ {
		tag := bo.Uint16(data[off : off+2])
		valCount := int(bo.Uint32(data[off+4 : off+8]))
		valOff := int(bo.Uint32(data[off+8 : off+12]))
		off += 12
		switch tag {
		case 34675: // ICC Profile
			if valCount >= 128 && valOff >= 8 && valOff+valCount <= len(data) {
				meta.ICC = bytes.Clone(data[valOff : valOff+valCount])
			}
		case 700: // XMP
			if valCount > 0 && valOff >= 8 && valOff+valCount <= len(data) {
				meta.XMP = bytes.Clone(data[valOff : valOff+valCount])
			}
		}
	}
	if len(meta.EXIF) == 0 {
		if exif := extractCompactTIFFEXIF(bytes.NewReader(data), int64(len(data))); len(exif) >= 26 {
			meta.EXIF = exif
		}
	}
	return meta
}

func extractPSDMetadata(data []byte) SourceMetadata {
	var meta SourceMetadata
	if len(data) < 34 || !bytes.Equal(data[:4], []byte("8BPS")) {
		return meta
	}
	pos := 26
	if pos+4 > len(data) {
		return meta
	}
	colorDataLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
	pos += 4 + colorDataLen
	if pos+4 > len(data) {
		return meta
	}
	resLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
	pos += 4
	end := min(pos+resLen, len(data))
	for pos+12 <= end {
		if !bytes.Equal(data[pos:pos+4], []byte("8BIM")) {
			break
		}
		resID := binary.BigEndian.Uint16(data[pos+4 : pos+6])
		nameLen := int(data[pos+6])
		nameTotal := 1 + nameLen
		if nameTotal&1 == 1 {
			nameTotal++
		}
		pos += 6 + nameTotal
		if pos+4 > end {
			break
		}
		sz := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		pos += 4
		if sz < 0 || pos+sz > end {
			break
		}
		payload := data[pos : pos+sz]
		pos += sz
		if sz&1 == 1 {
			pos++
		}
		switch resID {
		case 1039: // ICC Profile
			if len(meta.ICC) == 0 && len(payload) >= 128 {
				meta.ICC = bytes.Clone(payload)
			}
		case 1058: // EXIF data 1
			if len(meta.EXIF) == 0 && len(payload) >= 8 {
				meta.EXIF = bytes.Clone(payload)
			}
		case 1060: // XMP
			if len(meta.XMP) == 0 && len(payload) > 0 {
				meta.XMP = bytes.Clone(payload)
			}
		}
	}
	return meta
}

// ResetEXIFOrientation returns a copy of raw TIFF EXIF bytes with IFD0 tag 0x0112 (Orientation)
// rewritten to 1 so pixel-rotated exports do not get double-rotated by viewers.
func ResetEXIFOrientation(tiff []byte) []byte {
	out := bytes.Clone(tiff)
	patchTIFFOrientationInPlace(out, 1)
	return out
}

// PatchEXIFDimensions updates ExifIFD PixelXDimension (0xA002) / PixelYDimension (0xA003)
// (and IFD0 ImageWidth 0x0100 / ImageLength 0x0101 if present) on a cloned EXIF TIFF buffer
// so cropped/resized exports report accurate dimensions in metadata inspectors.
func PatchEXIFDimensions(tiff []byte, width, height int) []byte {
	if len(tiff) < 14 || width <= 0 || height <= 0 {
		return bytes.Clone(tiff)
	}
	var bo binary.ByteOrder
	switch {
	case tiff[0] == 'I' && tiff[1] == 'I' && tiff[2] == 0x2A && tiff[3] == 0x00:
		bo = binary.LittleEndian
	case tiff[0] == 'M' && tiff[1] == 'M' && tiff[2] == 0x00 && tiff[3] == 0x2A:
		bo = binary.BigEndian
	default:
		return bytes.Clone(tiff)
	}
	out := bytes.Clone(tiff)
	patchDim := func(ifdOff int, wTag, hTag uint16) int {
		if ifdOff < 8 || ifdOff+2 > len(out) {
			return 0
		}
		cnt := int(bo.Uint16(out[ifdOff : ifdOff+2]))
		off := ifdOff + 2
		var exifPtr int
		for i := 0; i < cnt && off+12 <= len(out); i++ {
			tag := bo.Uint16(out[off : off+2])
			typ := bo.Uint16(out[off+2 : off+4])
			valCnt := bo.Uint32(out[off+4 : off+8])
			if tag == 0x8769 && (typ == 4 || typ == 3) && valCnt == 1 {
				if typ == 4 {
					exifPtr = int(bo.Uint32(out[off+8 : off+12]))
				} else {
					exifPtr = int(bo.Uint16(out[off+8 : off+10]))
				}
			}
			if (tag == wTag || tag == hTag) && valCnt == 1 {
				v := width
				if tag == hTag {
					v = height
				}
				if typ == 3 && v <= 0xFFFF {
					bo.PutUint16(out[off+8:off+10], uint16(v))
				} else if typ == 4 {
					bo.PutUint32(out[off+8:off+12], uint32(v))
				}
			}
			off += 12
		}
		return exifPtr
	}
	ifd0Off := int(bo.Uint32(out[4:8]))
	exifOff := patchDim(ifd0Off, 0x0100, 0x0101)
	if exifOff >= 8 && exifOff+2 <= len(out) {
		patchDim(exifOff, 0xA002, 0xA003)
	}
	return out
}

// ResetXMPOrientation rewrites any tiff:Orientation attribute or element value in XMP XML to "1"
// so pixel-baked exports are never double-rotated by XMP-aware viewers.
func ResetXMPOrientation(xmp []byte) []byte {
	if len(xmp) == 0 || !bytes.Contains(xmp, []byte("tiff:Orientation")) {
		return xmp
	}
	out := bytes.Clone(xmp)
	const attrKey = "tiff:Orientation="
	for i := 0; i < len(out); {
		idx := bytes.Index(out[i:], []byte(attrKey))
		if idx < 0 {
			break
		}
		p := i + idx + len(attrKey)
		if p+2 < len(out) && (out[p] == '"' || out[p] == '\'') {
			q := out[p]
			end := bytes.IndexByte(out[p+1:], q)
			if end >= 1 && end <= 2 {
				repl := make([]byte, 0, len(out)-end+1)
				repl = append(repl, out[:p+1]...)
				repl = append(repl, '1')
				repl = append(repl, out[p+1+end:]...)
				out = repl
				i = p + 3
				continue
			}
		}
		i = p
	}
	const elemOpen = "<tiff:Orientation>"
	const elemClose = "</tiff:Orientation>"
	for i := 0; i < len(out); {
		idx := bytes.Index(out[i:], []byte(elemOpen))
		if idx < 0 {
			break
		}
		p := i + idx + len(elemOpen)
		end := bytes.Index(out[p:], []byte(elemClose))
		if end >= 1 && end <= 8 {
			repl := make([]byte, 0, len(out)-end+1)
			repl = append(repl, out[:p]...)
			repl = append(repl, '1')
			repl = append(repl, out[p+end:]...)
			out = repl
			i = p + 1 + len(elemClose)
			continue
		}
		i = p
	}
	return out
}

// StripEXIFThumbnail returns a copy of raw TIFF EXIF bytes with IFD1 disconnected (IFD0 nextIFD=0)
// and any embedded IFD1 JPEG thumbnail bytes zeroed out, so cropped/mosaicked exports never leak
// stale unedited imagery while retaining all IFD0 / ExifIFD / GPSIFD camera metadata intact.
func StripEXIFThumbnail(tiff []byte) []byte {
	if len(tiff) < 14 {
		return bytes.Clone(tiff)
	}
	var bo binary.ByteOrder
	switch {
	case tiff[0] == 'I' && tiff[1] == 'I' && tiff[2] == 0x2A && tiff[3] == 0x00:
		bo = binary.LittleEndian
	case tiff[0] == 'M' && tiff[1] == 'M' && tiff[2] == 0x00 && tiff[3] == 0x2A:
		bo = binary.BigEndian
	default:
		return bytes.Clone(tiff)
	}
	out := bytes.Clone(tiff)
	ifd0Off := int(bo.Uint32(out[4:8]))
	if ifd0Off < 8 || ifd0Off+2 > len(out) {
		return out
	}
	cnt0 := int(bo.Uint16(out[ifd0Off : ifd0Off+2]))
	nextPtrOff := ifd0Off + 2 + cnt0*12
	if nextPtrOff+4 > len(out) {
		return out
	}
	ifd1Off := int(bo.Uint32(out[nextPtrOff : nextPtrOff+4]))
	if ifd1Off == 0 {
		return out
	}
	// Disconnect IFD1 cleanly in IFD0 header.
	bo.PutUint32(out[nextPtrOff:nextPtrOff+4], 0)

	// Locate and scrub IFD1 JPEG thumbnail payload (tags 0x0201 offset + 0x0202 length) if present.
	if ifd1Off >= 8 && ifd1Off+2 <= len(out) {
		cnt1 := int(bo.Uint16(out[ifd1Off : ifd1Off+2]))
		var thumbOff, thumbLen int
		off := ifd1Off + 2
		for i := 0; i < cnt1 && off+12 <= len(out); i++ {
			tag := bo.Uint16(out[off : off+2])
			typ := bo.Uint16(out[off+2 : off+4])
			val := int(bo.Uint32(out[off+8 : off+12]))
			if typ == 3 { // SHORT
				val = int(bo.Uint16(out[off+8 : off+10]))
			}
			switch tag {
			case 0x0201: // JPEGInterchangeFormat
				thumbOff = val
			case 0x0202: // JPEGInterchangeFormatLength
				thumbLen = val
			}
			off += 12
		}
		if thumbOff >= 8 && thumbLen > 0 && thumbOff+thumbLen <= len(out) {
			clear(out[thumbOff : thumbOff+thumbLen])
		}
	}
	return out
}

// patchTIFFOrientationInPlace updates IFD0 Orientation (0x0112) in-place and reports whether it was found.
func patchTIFFOrientationInPlace(tiff []byte, newOrient uint16) bool {
	if len(tiff) < 8 {
		return false
	}
	var bo binary.ByteOrder
	switch {
	case tiff[0] == 'I' && tiff[1] == 'I' && tiff[2] == 0x2A && tiff[3] == 0x00:
		bo = binary.LittleEndian
	case tiff[0] == 'M' && tiff[1] == 'M' && tiff[2] == 0x00 && tiff[3] == 0x2A:
		bo = binary.BigEndian
	default:
		return false
	}
	ifdOff := int(bo.Uint32(tiff[4:8]))
	if ifdOff < 8 || ifdOff+2 > len(tiff) {
		return false
	}
	count := int(bo.Uint16(tiff[ifdOff : ifdOff+2]))
	off := ifdOff + 2
	for i := 0; i < count && off+12 <= len(tiff); i++ {
		tag := bo.Uint16(tiff[off : off+2])
		typ := bo.Uint16(tiff[off+2 : off+4])
		cnt := bo.Uint32(tiff[off+4 : off+8])
		if tag == 0x0112 && typ == 3 && cnt == 1 {
			bo.PutUint16(tiff[off+8:off+10], newOrient)
			return true
		}
		off += 12
	}
	return false
}

// readTIFFOrientationQuick reads IFD0 Orientation (0x0112) from a raw TIFF buffer, or returns 1 if absent.
func readTIFFOrientationQuick(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch {
	case tiff[0] == 'I' && tiff[1] == 'I' && tiff[2] == 0x2A && tiff[3] == 0x00:
		bo = binary.LittleEndian
	case tiff[0] == 'M' && tiff[1] == 'M' && tiff[2] == 0x00 && tiff[3] == 0x2A:
		bo = binary.BigEndian
	default:
		return 1
	}
	ifdOff := int(bo.Uint32(tiff[4:8]))
	if ifdOff < 8 || ifdOff+2 > len(tiff) {
		return 1
	}
	count := int(bo.Uint16(tiff[ifdOff : ifdOff+2]))
	off := ifdOff + 2
	for i := 0; i < count && off+12 <= len(tiff); i++ {
		tag := bo.Uint16(tiff[off : off+2])
		typ := bo.Uint16(tiff[off+2 : off+4])
		cnt := bo.Uint32(tiff[off+4 : off+8])
		if tag == 0x0112 && typ == 3 && cnt == 1 {
			v := int(bo.Uint16(tiff[off+8 : off+10]))
			if v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
		off += 12
	}
	return 1
}

// InjectMetadata inserts preserved EXIF (with Orientation reset to 1), XMP (with tiff:Orientation reset),
// IPTC (JPEG APP13), and ICC metadata into encoded JPEG, PNG, WebP, TIFF, AVIF, or JXL output bytes.
func InjectMetadata(encoded []byte, ext string, meta SourceMetadata) []byte {
	if len(encoded) == 0 || meta.IsEmpty() {
		return encoded
	}
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".jpg", ".jpeg":
		return injectJPEGMetadata(encoded, meta)
	case "", ".png":
		return injectPNGMetadata(encoded, meta)
	case ".webp":
		return injectWebPMetadata(encoded, meta)
	case ".tif", ".tiff":
		return injectTIFFMetadata(encoded, meta)
	case ".avif":
		return injectAVIFMetadata(encoded, meta)
	case ".jxl":
		return injectJXLMetadata(encoded, meta, false)
	default:
		return encoded
	}
}

func injectJPEGMetadata(jpegBytes []byte, meta SourceMetadata) []byte {
	if len(jpegBytes) < 4 || jpegBytes[0] != 0xFF || jpegBytes[1] != 0xD8 {
		return jpegBytes
	}
	// Preserve JFIF APP0 right after SOI if present, then insert EXIF / XMP / IPTC / ICC segments.
	insertPos := 2
	if len(jpegBytes) >= 6 && jpegBytes[2] == 0xFF && jpegBytes[3] == 0xE0 {
		segLen := int(binary.BigEndian.Uint16(jpegBytes[4:6]))
		if segLen >= 2 && 4+segLen <= len(jpegBytes) {
			insertPos = 4 + segLen
		}
	}

	var extra bytes.Buffer
	if len(meta.EXIF) > 0 {
		exif := meta.EXIF
		if len(exif)+8 > 65535 {
			// Oversized EXIF (typically large camera MakerNotes >64KB): fall back to compact EXIF
			// (IFD0 + ExifIFD + GPSIFD) instead of silently dropping all camera/GPS metadata.
			if compact := extractCompactTIFFEXIF(bytes.NewReader(exif), int64(len(exif))); len(compact) > 0 && len(compact)+8 <= 65535 {
				exif = compact
			} else {
				exif = nil
			}
		}
		if len(exif) > 0 && len(exif)+8 <= 65535 {
			exif = ResetEXIFOrientation(exif)
			segLen := uint16(2 + 6 + len(exif))
			extra.Write([]byte{0xFF, 0xE1, byte(segLen >> 8), byte(segLen)})
			extra.WriteString("Exif\x00\x00")
			extra.Write(exif)
		}
	}
	if len(meta.XMP) > 0 {
		xmp := ResetXMPOrientation(meta.XMP)
		if len(xmp)+31 <= 65535 {
			const xmpHdr = "http://ns.adobe.com/xap/1.0/\x00"
			segLen := uint16(2 + len(xmpHdr) + len(xmp))
			extra.Write([]byte{0xFF, 0xE1, byte(segLen >> 8), byte(segLen)})
			extra.WriteString(xmpHdr)
			extra.Write(xmp)
		}
	}
	if len(meta.IPTC) > 0 && len(meta.IPTC)+2 <= 65535 {
		segLen := uint16(2 + len(meta.IPTC))
		extra.Write([]byte{0xFF, 0xED, byte(segLen >> 8), byte(segLen)})
		extra.Write(meta.IPTC)
	}
	if len(meta.ICC) > 0 {
		const maxChunk = 65519 // 65535 - 2(len) - 12("ICC_PROFILE\0") - 2(seq/cnt)
		chunks := (len(meta.ICC) + maxChunk - 1) / maxChunk
		if chunks >= 1 && chunks <= 255 {
			for i := 0; i < chunks; i++ {
				start := i * maxChunk
				end := min(start+maxChunk, len(meta.ICC))
				part := meta.ICC[start:end]
				segLen := uint16(2 + 14 + len(part))
				extra.Write([]byte{0xFF, 0xE2, byte(segLen >> 8), byte(segLen)})
				extra.WriteString("ICC_PROFILE\x00")
				extra.WriteByte(byte(i + 1))
				extra.WriteByte(byte(chunks))
				extra.Write(part)
			}
		}
	}
	if extra.Len() == 0 {
		return jpegBytes
	}

	out := make([]byte, 0, len(jpegBytes)+extra.Len())
	out = append(out, jpegBytes[:insertPos]...)
	out = append(out, extra.Bytes()...)
	out = append(out, jpegBytes[insertPos:]...)
	return out
}

func writePNGChunk(dst *bytes.Buffer, typ string, payload []byte) {
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(payload)))
	dst.Write(lenBuf[:])
	dst.WriteString(typ)
	dst.Write(payload)
	h := crc32.NewIEEE()
	_, _ = h.Write([]byte(typ))
	_, _ = h.Write(payload)
	var crcBuf [4]byte
	binary.BigEndian.PutUint32(crcBuf[:], h.Sum32())
	dst.Write(crcBuf[:])
}

func injectPNGMetadata(pngBytes []byte, meta SourceMetadata) []byte {
	if len(pngBytes) < 33 || !bytes.Equal(pngBytes[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return pngBytes
	}
	// Find end of IHDR chunk (always first chunk after 8-byte signature).
	ihdrLen := int(binary.BigEndian.Uint32(pngBytes[8:12]))
	insertPos := 8 + 12 + ihdrLen
	if insertPos > len(pngBytes) || string(pngBytes[12:16]) != "IHDR" {
		return pngBytes
	}
	hasCICP := bytes.Contains(pngBytes[:min(len(pngBytes), 512)], []byte("cICP"))

	var chunks bytes.Buffer
	// Skip embedding SDR ICC profile when the PNG carries HDR cICP signaling.
	if len(meta.ICC) > 0 && !hasCICP {
		var zbuf bytes.Buffer
		zw := zlib.NewWriter(&zbuf)
		_, _ = zw.Write(meta.ICC)
		_ = zw.Close()
		var iccp bytes.Buffer
		iccp.WriteString("ICC Profile")
		iccp.WriteByte(0) // null terminator
		iccp.WriteByte(0) // compression method 0 (zlib)
		iccp.Write(zbuf.Bytes())
		writePNGChunk(&chunks, "iCCP", iccp.Bytes())
	}
	if len(meta.EXIF) > 0 {
		writePNGChunk(&chunks, "eXIf", ResetEXIFOrientation(meta.EXIF))
	}
	if len(meta.XMP) > 0 {
		var itxt bytes.Buffer
		itxt.WriteString("XML:com.adobe.xmp\x00\x00\x00\x00\x00")
		itxt.Write(ResetXMPOrientation(meta.XMP))
		writePNGChunk(&chunks, "iTXt", itxt.Bytes())
	}
	if chunks.Len() == 0 {
		return pngBytes
	}

	out := make([]byte, 0, len(pngBytes)+chunks.Len())
	out = append(out, pngBytes[:insertPos]...)
	out = append(out, chunks.Bytes()...)
	out = append(out, pngBytes[insertPos:]...)
	return out
}

func injectWebPMetadata(webpBytes []byte, meta SourceMetadata) []byte {
	if len(webpBytes) < 25 || !bytes.Equal(webpBytes[:4], []byte("RIFF")) || !bytes.Equal(webpBytes[8:12], []byte("WEBP")) {
		return webpBytes
	}
	fourCC := string(webpBytes[12:16])
	if fourCC != "VP8L" {
		return webpBytes
	}
	vp8lSize := int(binary.LittleEndian.Uint32(webpBytes[16:20]))
	if vp8lSize < 5 || 20+vp8lSize > len(webpBytes) {
		return webpBytes
	}
	vp8lData := webpBytes[20 : 20+vp8lSize]
	if vp8lData[0] != 0x2F {
		return webpBytes
	}
	bits := binary.LittleEndian.Uint32(vp8lData[1:5])
	wMinus1 := bits & 0x3FFF
	hMinus1 := (bits >> 14) & 0x3FFF
	hasAlpha := (bits>>28)&1 != 0

	var flags byte
	if hasAlpha {
		flags |= 1 << 4 // Alpha
	}
	if len(meta.ICC) > 0 {
		flags |= 1 << 5 // ICCP
	}
	if len(meta.EXIF) > 0 {
		flags |= 1 << 3 // EXIF
	}
	if len(meta.XMP) > 0 {
		flags |= 1 << 2 // XMP
	}

	var body bytes.Buffer
	writeChunk := func(tag string, payload []byte) {
		body.WriteString(tag)
		var u32 [4]byte
		binary.LittleEndian.PutUint32(u32[:], uint32(len(payload)))
		body.Write(u32[:])
		body.Write(payload)
		if len(payload)&1 == 1 {
			body.WriteByte(0)
		}
	}

	var vp8x [10]byte
	vp8x[0] = flags
	vp8x[4] = byte(wMinus1)
	vp8x[5] = byte(wMinus1 >> 8)
	vp8x[6] = byte(wMinus1 >> 16)
	vp8x[7] = byte(hMinus1)
	vp8x[8] = byte(hMinus1 >> 8)
	vp8x[9] = byte(hMinus1 >> 16)
	writeChunk("VP8X", vp8x[:])

	if len(meta.ICC) > 0 {
		writeChunk("ICCP", meta.ICC)
	}
	writeChunk("VP8L", vp8lData)
	if len(meta.EXIF) > 0 {
		writeChunk("EXIF", ResetEXIFOrientation(meta.EXIF))
	}
	if len(meta.XMP) > 0 {
		writeChunk("XMP ", ResetXMPOrientation(meta.XMP))
	}

	var out bytes.Buffer
	out.Grow(12 + body.Len())
	out.WriteString("RIFF")
	var u32 [4]byte
	binary.LittleEndian.PutUint32(u32[:], uint32(4+body.Len()))
	out.Write(u32[:])
	out.WriteString("WEBP")
	out.Write(body.Bytes())
	return out.Bytes()
}

// composeEXIFOrientation applies a viewer transform (rot90 CW, then flipH, then flipV)
// on top of an existing EXIF orientation code (1..8) using exact D4 dihedral composition.
func composeEXIFOrientation(orig, rot90 int, flipH, flipV bool) int {
	if orig < 1 || orig > 8 {
		orig = 1
	}
	// Represent each EXIF orientation as the 2x2 signed permutation matrix mapping
	// displayed coords (x,y) -> stored sensor coords (sx,sy) around center.
	// Using standard EXIF orientation semantics (matching mapOrientCoord in decoder/exif_orient.go):
	type mat2 [4]int // [a, b, c, d]: sx = a*x + b*y, sy = c*x + d*y
	orientToMat := [9]mat2{
		1: {1, 0, 0, 1},   // identity
		2: {-1, 0, 0, 1},  // flipH
		3: {-1, 0, 0, -1}, // rot180
		4: {1, 0, 0, -1},  // flipV
		5: {0, 1, 1, 0},   // transpose
		6: {0, 1, -1, 0},  // rot90 CW display
		7: {0, -1, -1, 0}, // transverse
		8: {0, -1, 1, 0},  // rot270 CW display
	}
	mul := func(m1, m2 mat2) mat2 {
		return mat2{
			m1[0]*m2[0] + m1[1]*m2[2], m1[0]*m2[1] + m1[1]*m2[3],
			m1[2]*m2[0] + m1[3]*m2[2], m1[2]*m2[1] + m1[3]*m2[3],
		}
	}

	// Build viewer-space inverse transform (new displayed (x,y) -> old displayed (u,v)):
	// In RenderOutput, flipH/flipV are applied in oriented space, then rot90 CW maps back.
	v := mat2{1, 0, 0, 1}
	rot := ((rot90 % 360) + 360) % 360
	switch rot {
	case 90:
		v = mul(v, orientToMat[6])
	case 180:
		v = mul(v, orientToMat[3])
	case 270:
		v = mul(v, orientToMat[8])
	}
	if flipH {
		v = mul(v, orientToMat[2])
	}
	if flipV {
		v = mul(v, orientToMat[4])
	}

	// Combined mapping: new display -> old display (v) -> stored sensor (orig): M_total = M_orig * M_v
	total := mul(orientToMat[orig], v)
	for o := 1; o <= 8; o++ {
		if orientToMat[o] == total {
			return o
		}
	}
	return 1
}

// TryLosslessJPEGRotate performs a 100% bit-exact lossless rotation/flip of a JPEG file by
// updating (or inserting) its EXIF Orientation tag without re-encoding a single DCT block,
// preserving all original pixels, EXIF, GPS, MakerNotes, XMP, and ICC profiles.
func TryLosslessJPEGRotate(srcData []byte, rot90 int, flipH, flipV bool) ([]byte, bool) {
	if len(srcData) < 4 || srcData[0] != 0xFF || srcData[1] != 0xD8 {
		return nil, false
	}
	rot := ((rot90 % 360) + 360) % 360
	if rot == 0 && !flipH && !flipV {
		return bytes.Clone(srcData), true
	}

	// Walk JPEG segments to locate an existing APP1 Exif segment.
	pos := 2
	exifSegStart := -1
	exifSegEnd := -1
	exifTIFFStart := -1
	insertPos := 2

	for pos+4 <= len(srcData) {
		if srcData[pos] != 0xFF {
			break
		}
		segStart := pos
		for pos < len(srcData) && srcData[pos] == 0xFF {
			pos++
		}
		if pos >= len(srcData) {
			break
		}
		marker := srcData[pos]
		pos++
		if marker == 0xD9 || marker == 0xDA {
			break
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if pos+2 > len(srcData) {
			break
		}
		segLen := int(binary.BigEndian.Uint16(srcData[pos : pos+2]))
		if segLen < 2 || pos+segLen > len(srcData) {
			break
		}
		payloadStart := pos + 2
		segEnd := pos + segLen
		if marker == 0xE0 && insertPos == 2 {
			insertPos = segEnd
		}
		if marker == 0xE1 && segEnd-payloadStart > 14 && bytes.Equal(srcData[payloadStart:payloadStart+6], []byte("Exif\x00\x00")) {
			exifSegStart = segStart
			exifSegEnd = segEnd
			exifTIFFStart = payloadStart + 6
			break
		}
		pos = segEnd
	}

	origOrient := 1
	if exifTIFFStart > 0 {
		origOrient = readTIFFOrientationQuick(srcData[exifTIFFStart:exifSegEnd])
	}
	newOrient := uint16(composeEXIFOrientation(origOrient, rot, flipH, flipV))
	if int(newOrient) == origOrient && exifTIFFStart > 0 {
		return bytes.Clone(srcData), true
	}

	// Fast path: existing EXIF APP1 already has an Orientation entry — patch 2 bytes in-place!
	if exifTIFFStart > 0 {
		out := bytes.Clone(srcData)
		if patchTIFFOrientationInPlace(out[exifTIFFStart:exifSegEnd], newOrient) {
			return out, true
		}
		// Existing EXIF lacks an Orientation tag in IFD0: append Orientation entry cleanly if space permits.
		if patched, ok := addTIFFOrientationTag(srcData[exifTIFFStart:exifSegEnd], newOrient); ok && len(patched)+8 <= 65535 {
			var res bytes.Buffer
			res.Grow(len(srcData) + 24)
			res.Write(srcData[:exifSegStart])
			segLen := uint16(2 + 6 + len(patched))
			res.Write([]byte{0xFF, 0xE1, byte(segLen >> 8), byte(segLen)})
			res.WriteString("Exif\x00\x00")
			res.Write(patched)
			res.Write(srcData[exifSegEnd:])
			return res.Bytes(), true
		}
		return nil, false
	}

	// No existing EXIF APP1: insert a minimal valid little-endian TIFF APP1 segment with Orientation.
	var app1 bytes.Buffer
	// Header(8) + Count(2) + 1 Entry(12) + NextIFD(4) = 26 bytes TIFF
	tiff := make([]byte, 26)
	copy(tiff[0:4], []byte{'I', 'I', 0x2A, 0x00})
	binary.LittleEndian.PutUint32(tiff[4:8], 8)
	binary.LittleEndian.PutUint16(tiff[8:10], 1)
	binary.LittleEndian.PutUint16(tiff[10:12], 0x0112) // Orientation
	binary.LittleEndian.PutUint16(tiff[12:14], 3)      // SHORT
	binary.LittleEndian.PutUint32(tiff[14:18], 1)      // count = 1
	binary.LittleEndian.PutUint16(tiff[18:20], newOrient)
	// bytes 22..26 = nextIFD = 0
	segLen := uint16(2 + 6 + len(tiff))
	app1.Write([]byte{0xFF, 0xE1, byte(segLen >> 8), byte(segLen)})
	app1.WriteString("Exif\x00\x00")
	app1.Write(tiff)

	out := make([]byte, 0, len(srcData)+app1.Len())
	out = append(out, srcData[:insertPos]...)
	out = append(out, app1.Bytes()...)
	out = append(out, srcData[insertPos:]...)
	return out, true
}

// addTIFFOrientationTag relocates IFD0 to the end of the TIFF payload with an added Orientation entry
// so all existing offsets inside IFD0/ExifIFD/GPSIFD/MakerNotes stay 100% untouched!
func addTIFFOrientationTag(tiff []byte, newOrient uint16) ([]byte, bool) {
	if len(tiff) < 14 {
		return nil, false
	}
	var bo binary.ByteOrder
	switch {
	case tiff[0] == 'I' && tiff[1] == 'I' && tiff[2] == 0x2A && tiff[3] == 0x00:
		bo = binary.LittleEndian
	case tiff[0] == 'M' && tiff[1] == 'M' && tiff[2] == 0x00 && tiff[3] == 0x2A:
		bo = binary.BigEndian
	default:
		return nil, false
	}
	ifdOff := int(bo.Uint32(tiff[4:8]))
	if ifdOff < 8 || ifdOff+2 > len(tiff) {
		return nil, false
	}
	count := int(bo.Uint16(tiff[ifdOff : ifdOff+2]))
	ifdEnd := ifdOff + 2 + count*12 + 4
	if ifdEnd > len(tiff) || count >= 0xFFFE {
		return nil, false
	}
	nextIFD := bo.Uint32(tiff[ifdEnd-4 : ifdEnd])

	// Copy original bytes, align to even boundary, append new IFD0 with sorted Orientation entry.
	out := bytes.Clone(tiff)
	if len(out)&1 == 1 {
		out = append(out, 0)
	}
	newIFDOff := uint32(len(out))
	bo.PutUint32(out[4:8], newIFDOff)

	var orientEntry [12]byte
	bo.PutUint16(orientEntry[0:2], 0x0112)
	bo.PutUint16(orientEntry[2:4], 3)
	bo.PutUint32(orientEntry[4:8], 1)
	bo.PutUint16(orientEntry[8:10], newOrient)

	var newIFD bytes.Buffer
	var u16 [2]byte
	bo.PutUint16(u16[:], uint16(count+1))
	newIFD.Write(u16[:])
	inserted := false
	for i := 0; i < count; i++ {
		eOff := ifdOff + 2 + i*12
		tag := bo.Uint16(tiff[eOff : eOff+2])
		if !inserted && tag > 0x0112 {
			newIFD.Write(orientEntry[:])
			inserted = true
		}
		newIFD.Write(tiff[eOff : eOff+12])
	}
	if !inserted {
		newIFD.Write(orientEntry[:])
	}
	var u32 [4]byte
	bo.PutUint32(u32[:], nextIFD)
	newIFD.Write(u32[:])

	out = append(out, newIFD.Bytes()...)
	return out, true
}
