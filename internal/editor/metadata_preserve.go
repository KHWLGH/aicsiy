package editor

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math/bits"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"aicsiy/internal/archive"
	"aicsiy/internal/radiance"
)

const (
	maxExtendedXMPBytes = 16 << 20 // 16 MiB cap against malformed/hostile Extended XMP streams
	jpegStdXMPHeader    = "http://ns.adobe.com/xap/1.0/\x00"
	jpegExtXMPHeader    = "http://ns.adobe.com/xmp/extension/\x00"
)

// SourceMetadata holds raw EXIF (TIFF payload), XMP XML (plus optional JPEG Extended XMP),
// IPTC (APP13), ICC profile bytes, HDR mastering/light-level metadata (cLLI/mDCV),
// and CICP color signaling extracted from a source image so edited exports preserve camera info,
// GPS, timestamps, IPTC captions, HDR luminance metadata, and wide-gamut color profiles.
type SourceMetadata struct {
	EXIF          []byte // Raw TIFF payload starting with "II*\0" or "MM\0*" (without "Exif\0\0")
	XMP           []byte // Raw UTF-8 XMP XML document
	ExtendedXMP   []byte // Raw UTF-8 JPEG Extended XMP payload (reassembled from Adobe XMP Part 3 segments)
	ICC           []byte // Raw ICC color profile bytes
	IPTC          []byte // Raw JPEG APP13 Photoshop 3.0 / IPTC payload
	CLLI          []byte // Content Light Level Info: 8 bytes (PNG 3rd Ed 0.0001 cd/m^2) or 4 bytes (ISOBMFF 1 cd/m^2)
	MDCV          []byte // Mastering Display Color Volume: 24 bytes SMPTE ST 2086 payload
	CICPPrimaries uint16 // Detected CICP primaries (e.g. 12 = Display P3, 9 = BT.2020)
	CICPTransfer  uint16 // Detected CICP transfer (e.g. 13 = sRGB, 16 = PQ, 18 = HLG)
}

// IsEmpty reports whether no embeddable metadata blocks were extracted.
func (m SourceMetadata) IsEmpty() bool {
	return len(m.EXIF) == 0 && len(m.XMP) == 0 && len(m.ExtendedXMP) == 0 &&
		len(m.ICC) == 0 && len(m.IPTC) == 0 && len(m.CLLI) == 0 && len(m.MDCV) == 0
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

	type extXMPAsm struct {
		totalLen uint32
		buf      []byte
		spans    [][2]uint32
	}
	var extByGUID map[string]*extXMPAsm
	var extOrder []string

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
		case 0xE1: // APP1: Exif, Standard XMP, or Extended XMP
			if len(meta.EXIF) == 0 && len(payload) > 6 && bytes.Equal(payload[:6], []byte("Exif\x00\x00")) {
				meta.EXIF = bytes.Clone(payload[6:])
			} else if len(meta.XMP) == 0 && len(payload) > len(jpegStdXMPHeader) && bytes.Equal(payload[:len(jpegStdXMPHeader)], []byte(jpegStdXMPHeader)) {
				meta.XMP = bytes.Clone(payload[len(jpegStdXMPHeader):])
			} else if len(payload) > len(jpegExtXMPHeader)+40 && bytes.Equal(payload[:len(jpegExtXMPHeader)], []byte(jpegExtXMPHeader)) {
				hdrEnd := len(jpegExtXMPHeader)
				guid := strings.ToUpper(string(payload[hdrEnd : hdrEnd+32]))
				totalLen := binary.BigEndian.Uint32(payload[hdrEnd+32 : hdrEnd+36])
				offset := binary.BigEndian.Uint32(payload[hdrEnd+36 : hdrEnd+40])
				chunk := payload[hdrEnd+40:]
				if totalLen > 0 && totalLen <= maxExtendedXMPBytes && len(chunk) > 0 && uint64(offset)+uint64(len(chunk)) <= uint64(totalLen) {
					if extByGUID == nil {
						extByGUID = make(map[string]*extXMPAsm, 2)
					}
					asm, ok := extByGUID[guid]
					if !ok && len(extByGUID) < 8 {
						asm = &extXMPAsm{totalLen: totalLen, buf: make([]byte, totalLen)}
						extByGUID[guid] = asm
						extOrder = append(extOrder, guid)
					}
					if asm != nil && asm.totalLen == totalLen && len(asm.spans) < 4096 {
						copy(asm.buf[offset:], chunk)
						asm.spans = append(asm.spans, [2]uint32{offset, offset + uint32(len(chunk))})
					}
				}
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

	if len(extByGUID) > 0 {
		// Prefer the GUID referenced by Standard XMP's xmpNote:HasExtendedXMP if present.
		preferredGUID := extractXMPHasExtendedGUID(meta.XMP)
		candidates := extOrder
		if preferredGUID != "" {
			if _, ok := extByGUID[preferredGUID]; ok {
				candidates = append([]string{preferredGUID}, extOrder...)
			}
		}
		for _, guid := range candidates {
			asm := extByGUID[guid]
			if asm == nil || len(asm.spans) == 0 {
				continue
			}
			sort.Slice(asm.spans, func(i, j int) bool {
				if asm.spans[i][0] != asm.spans[j][0] {
					return asm.spans[i][0] < asm.spans[j][0]
				}
				return asm.spans[i][1] < asm.spans[j][1]
			})
			if asm.spans[0][0] != 0 {
				continue
			}
			covered := asm.spans[0][1]
			complete := true
			for _, sp := range asm.spans[1:] {
				if sp[0] > covered {
					complete = false
					break
				}
				if sp[1] > covered {
					covered = sp[1]
				}
			}
			if complete && covered == asm.totalLen {
				meta.ExtendedXMP = asm.buf
				break
			}
		}
	}
	return meta
}

func extractXMPHasExtendedGUID(xmp []byte) string {
	if len(xmp) == 0 {
		return ""
	}
	const attrKey = "xmpNote:HasExtendedXMP="
	if idx := bytes.Index(xmp, []byte(attrKey)); idx >= 0 {
		p := idx + len(attrKey)
		if p+34 <= len(xmp) && (xmp[p] == '"' || xmp[p] == '\'') {
			q := xmp[p]
			if end := bytes.IndexByte(xmp[p+1:], q); end == 32 {
				return strings.ToUpper(string(xmp[p+1 : p+33]))
			}
		}
	}
	const elemOpen = "<xmpNote:HasExtendedXMP>"
	const elemClose = "</xmpNote:HasExtendedXMP>"
	if idx := bytes.Index(xmp, []byte(elemOpen)); idx >= 0 {
		p := idx + len(elemOpen)
		if end := bytes.Index(xmp[p:], []byte(elemClose)); end == 32 {
			return strings.ToUpper(string(xmp[p : p+32]))
		}
	}
	return ""
}

func ensureXMPHasExtendedGUID(stdXMP []byte, guid string) []byte {
	const maxStd = 65502
	makeMinimal := func() []byte {
		return []byte(fmt.Sprintf(
			`<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description rdf:about="" xmlns:xmpNote="http://ns.adobe.com/xmp/note/" xmpNote:HasExtendedXMP="%s"/></rdf:RDF></x:xmpmeta>`,
			guid,
		))
	}
	if len(stdXMP) == 0 || len(stdXMP) > maxStd {
		return makeMinimal()
	}
	// Replace existing attribute value if present.
	const attrKey = "xmpNote:HasExtendedXMP="
	if idx := bytes.Index(stdXMP, []byte(attrKey)); idx >= 0 {
		p := idx + len(attrKey)
		if p+2 < len(stdXMP) && (stdXMP[p] == '"' || stdXMP[p] == '\'') {
			q := stdXMP[p]
			if end := bytes.IndexByte(stdXMP[p+1:], q); end >= 0 && end <= 64 {
				out := make([]byte, 0, len(stdXMP)-end+len(guid))
				out = append(out, stdXMP[:p+1]...)
				out = append(out, guid...)
				out = append(out, stdXMP[p+1+end:]...)
				if len(out) <= maxStd {
					return out
				}
				return makeMinimal()
			}
		}
	}
	// Replace existing element value if present.
	const elemOpen = "<xmpNote:HasExtendedXMP>"
	const elemClose = "</xmpNote:HasExtendedXMP>"
	if idx := bytes.Index(stdXMP, []byte(elemOpen)); idx >= 0 {
		p := idx + len(elemOpen)
		if end := bytes.Index(stdXMP[p:], []byte(elemClose)); end >= 0 && end <= 64 {
			out := make([]byte, 0, len(stdXMP)-end+len(guid))
			out = append(out, stdXMP[:p]...)
			out = append(out, guid...)
			out = append(out, stdXMP[p+end:]...)
			if len(out) <= maxStd {
				return out
			}
			return makeMinimal()
		}
	}
	// Inject into first <rdf:Description tag if present and fits within maxStd.
	const descTag = "<rdf:Description"
	if idx := bytes.Index(stdXMP, []byte(descTag)); idx >= 0 {
		insertAt := idx + len(descTag)
		var inject string
		if bytes.Contains(stdXMP, []byte("xmlns:xmpNote=")) {
			inject = fmt.Sprintf(` xmpNote:HasExtendedXMP="%s"`, guid)
		} else {
			inject = fmt.Sprintf(` xmlns:xmpNote="http://ns.adobe.com/xmp/note/" xmpNote:HasExtendedXMP="%s"`, guid)
		}
		if len(stdXMP)+len(inject) <= maxStd {
			out := make([]byte, 0, len(stdXMP)+len(inject))
			out = append(out, stdXMP[:insertAt]...)
			out = append(out, inject...)
			out = append(out, stdXMP[insertAt:]...)
			return out
		}
	}
	return makeMinimal()
}

func encodePNGCLLI(clli []byte) []byte {
	switch len(clli) {
	case 8:
		return clli
	case 4:
		maxCLL := uint32(binary.BigEndian.Uint16(clli[0:2])) * 10000
		maxFALL := uint32(binary.BigEndian.Uint16(clli[2:4])) * 10000
		out := make([]byte, 8)
		binary.BigEndian.PutUint32(out[0:4], maxCLL)
		binary.BigEndian.PutUint32(out[4:8], maxFALL)
		return out
	default:
		return nil
	}
}

func encodeISOBMFFCLLI(clli []byte) []byte {
	switch len(clli) {
	case 4:
		return clli
	case 8:
		maxCLL := (uint64(binary.BigEndian.Uint32(clli[0:4])) + 5000) / 10000
		maxFALL := (uint64(binary.BigEndian.Uint32(clli[4:8])) + 5000) / 10000
		if maxCLL > 0xFFFF {
			maxCLL = 0xFFFF
		}
		if maxFALL > 0xFFFF {
			maxFALL = 0xFFFF
		}
		out := make([]byte, 4)
		binary.BigEndian.PutUint16(out[0:2], uint16(maxCLL))
		binary.BigEndian.PutUint16(out[2:4], uint16(maxFALL))
		return out
	default:
		return nil
	}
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
		case "cLLI":
			if len(meta.CLLI) == 0 && len(payload) == 8 {
				meta.CLLI = bytes.Clone(payload)
			}
		case "mDCV":
			if len(meta.MDCV) == 0 && len(payload) == 24 {
				meta.MDCV = bytes.Clone(payload)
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
			if valCount >= 128 && valOff >= 8 && uint64(valOff) <= uint64(len(data)) && uint64(valCount) <= uint64(len(data))-uint64(valOff) {
				meta.ICC = bytes.Clone(data[valOff : valOff+valCount])
			}
		case 700: // XMP
			if valCount > 0 && valOff >= 8 && uint64(valOff) <= uint64(len(data)) && uint64(valCount) <= uint64(len(data))-uint64(valOff) {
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
		if thumbOff >= 8 && thumbLen > 0 && uint64(thumbOff) <= uint64(len(out)) && uint64(thumbLen) <= uint64(len(out))-uint64(thumbOff) {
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
	case ".jpg", ".jpeg", ".jpe", ".jfif":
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
	if len(meta.XMP) > 0 || len(meta.ExtendedXMP) > 0 {
		writeJPEGXMPSegments(&extra, meta.XMP, meta.ExtendedXMP)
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
	if len(meta.MDCV) == 24 {
		writePNGChunk(&chunks, "mDCV", meta.MDCV)
	}
	if clli8 := encodePNGCLLI(meta.CLLI); len(clli8) == 8 {
		writePNGChunk(&chunks, "cLLI", clli8)
	}
	if len(meta.EXIF) > 0 {
		writePNGChunk(&chunks, "eXIf", ResetEXIFOrientation(meta.EXIF))
	}
	xmpPayload := meta.XMP
	if len(xmpPayload) == 0 && len(meta.ExtendedXMP) > 0 {
		xmpPayload = meta.ExtendedXMP
	}
	if len(xmpPayload) > 0 {
		var itxt bytes.Buffer
		itxt.WriteString("XML:com.adobe.xmp\x00\x00\x00\x00\x00")
		itxt.Write(ResetXMPOrientation(xmpPayload))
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

func writeJPEGXMPSegments(dst *bytes.Buffer, rawStdXMP, rawExtXMP []byte) {
	const (
		maxStdXMP = 65502 // 65535 - 2(len) - 29(header) - 2(margin)
		maxExtSeg = 65458 // 65535 - 2(len) - 35(header) - 32(guid) - 4(total) - 4(offset)
	)
	stdXMP := ResetXMPOrientation(rawStdXMP)
	extXMP := ResetXMPOrientation(rawExtXMP)

	if len(extXMP) == 0 && len(stdXMP) <= maxStdXMP {
		if len(stdXMP) == 0 {
			return
		}
		segLen := uint16(2 + len(jpegStdXMPHeader) + len(stdXMP))
		dst.Write([]byte{0xFF, 0xE1, byte(segLen >> 8), byte(segLen)})
		dst.WriteString(jpegStdXMPHeader)
		dst.Write(stdXMP)
		return
	}

	// Standard XMP exceeds single-APP1 limit: place full XMP into Extended XMP segments
	// with a valid minimal standard XMP stub carrying xmpNote:HasExtendedXMP.
	if len(extXMP) == 0 && len(stdXMP) > maxStdXMP {
		extXMP = stdXMP
		stdXMP = nil
	}
	if len(extXMP) > maxExtendedXMPBytes {
		return
	}
	sum := md5.Sum(extXMP)
	guid := strings.ToUpper(hex.EncodeToString(sum[:]))
	stdOut := ensureXMPHasExtendedGUID(stdXMP, guid)

	// Emit Standard APP1 XMP segment.
	stdLen := uint16(2 + len(jpegStdXMPHeader) + len(stdOut))
	dst.Write([]byte{0xFF, 0xE1, byte(stdLen >> 8), byte(stdLen)})
	dst.WriteString(jpegStdXMPHeader)
	dst.Write(stdOut)

	// Emit Extended XMP APP1 segments.
	totalLen := uint32(len(extXMP))
	var u32 [4]byte
	for off := 0; off < len(extXMP); off += maxExtSeg {
		end := min(off+maxExtSeg, len(extXMP))
		part := extXMP[off:end]
		segLen := uint16(2 + len(jpegExtXMPHeader) + 32 + 4 + 4 + len(part))
		dst.Write([]byte{0xFF, 0xE1, byte(segLen >> 8), byte(segLen)})
		dst.WriteString(jpegExtXMPHeader)
		dst.WriteString(guid)
		binary.BigEndian.PutUint32(u32[:], totalLen)
		dst.Write(u32[:])
		binary.BigEndian.PutUint32(u32[:], uint32(off))
		dst.Write(u32[:])
		dst.Write(part)
	}
}

func injectWebPMetadata(webpBytes []byte, meta SourceMetadata) []byte {
	xmpPayload := meta.XMP
	if len(xmpPayload) == 0 && len(meta.ExtendedXMP) > 0 {
		xmpPayload = meta.ExtendedXMP
	}
	if len(meta.ICC) == 0 && len(meta.EXIF) == 0 && len(xmpPayload) == 0 {
		return webpBytes
	}
	if len(webpBytes) < 20 || !bytes.Equal(webpBytes[:4], []byte("RIFF")) || !bytes.Equal(webpBytes[8:12], []byte("WEBP")) {
		return webpBytes
	}

	type webpChunk struct {
		fourCC string
		data   []byte
	}
	var (
		wMinus1, hMinus1 uint32
		flags            byte
		imageChunks      []webpChunk
		existingICC      []byte
		existingEXIF     []byte
		existingXMP      []byte
	)

	fourCC := string(webpBytes[12:16])
	switch fourCC {
	case "VP8L":
		sz := int(binary.LittleEndian.Uint32(webpBytes[16:20]))
		if sz < 5 || 20+sz > len(webpBytes) {
			return webpBytes
		}
		vp8lData := webpBytes[20 : 20+sz]
		if vp8lData[0] != 0x2F {
			return webpBytes
		}
		b := binary.LittleEndian.Uint32(vp8lData[1:5])
		wMinus1 = b & 0x3FFF
		hMinus1 = (b >> 14) & 0x3FFF
		if (b>>28)&1 != 0 {
			flags |= 1 << 4 // Alpha
		}
		imageChunks = append(imageChunks, webpChunk{fourCC: "VP8L", data: vp8lData})

	case "VP8 ":
		sz := int(binary.LittleEndian.Uint32(webpBytes[16:20]))
		if sz < 10 || 20+sz > len(webpBytes) {
			return webpBytes
		}
		vp8Data := webpBytes[20 : 20+sz]
		if vp8Data[3] != 0x9D || vp8Data[4] != 0x01 || vp8Data[5] != 0x2A {
			return webpBytes
		}
		w := uint32(vp8Data[6]) | uint32(vp8Data[7]&0x3F)<<8
		h := uint32(vp8Data[8]) | uint32(vp8Data[9]&0x3F)<<8
		if w == 0 || h == 0 {
			return webpBytes
		}
		wMinus1 = w - 1
		hMinus1 = h - 1
		imageChunks = append(imageChunks, webpChunk{fourCC: "VP8 ", data: vp8Data})

	case "VP8X":
		sz := int(binary.LittleEndian.Uint32(webpBytes[16:20]))
		if sz != 10 || 20+sz > len(webpBytes) {
			return webpBytes
		}
		vp8x := webpBytes[20:30]
		flags = vp8x[0] & (1<<1 | 1<<4) // preserve Animation & Alpha bits
		wMinus1 = uint32(vp8x[4]) | uint32(vp8x[5])<<8 | uint32(vp8x[6])<<16
		hMinus1 = uint32(vp8x[7]) | uint32(vp8x[8])<<8 | uint32(vp8x[9])<<16
		pos := 30
		for pos+8 <= len(webpBytes) {
			cc := string(webpBytes[pos : pos+4])
			csz := int(binary.LittleEndian.Uint32(webpBytes[pos+4 : pos+8]))
			pos += 8
			if csz < 0 || pos+csz > len(webpBytes) {
				return webpBytes
			}
			payload := webpBytes[pos : pos+csz]
			pos += csz
			if csz&1 == 1 && pos < len(webpBytes) {
				pos++
			}
			switch cc {
			case "ICCP":
				existingICC = payload
			case "EXIF":
				existingEXIF = payload
			case "XMP ":
				existingXMP = payload
			case "ALPH":
				flags |= 1 << 4
				imageChunks = append(imageChunks, webpChunk{fourCC: cc, data: payload})
			default:
				imageChunks = append(imageChunks, webpChunk{fourCC: cc, data: payload})
			}
		}
		if len(imageChunks) == 0 {
			return webpBytes
		}
	default:
		return webpBytes
	}

	iccOut := existingICC
	if len(meta.ICC) > 0 {
		iccOut = meta.ICC
	}
	exifOut := existingEXIF
	if len(meta.EXIF) > 0 {
		exifOut = ResetEXIFOrientation(meta.EXIF)
	}
	xmpOut := existingXMP
	if len(xmpPayload) > 0 {
		xmpOut = ResetXMPOrientation(xmpPayload)
	}

	if len(iccOut) > 0 {
		flags |= 1 << 5 // ICCP
	}
	if len(exifOut) > 0 {
		flags |= 1 << 3 // EXIF
	}
	if len(xmpOut) > 0 {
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

	if len(iccOut) > 0 {
		writeChunk("ICCP", iccOut)
	}
	for _, ch := range imageChunks {
		writeChunk(ch.fourCC, ch.data)
	}
	if len(exifOut) > 0 {
		writeChunk("EXIF", exifOut)
	}
	if len(xmpOut) > 0 {
		writeChunk("XMP ", xmpOut)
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

// TryLosslessJPEGRotate performs a lossless rotation/flip of a JPEG file without pixel re-quantization.
// When the input is an MCU-aligned Baseline JPEG (SOF0, 8-bit, 1 or 3 channels), it performs true
// lossless 8x8 DCT block transposition/sign-flipping (resetting EXIF Orientation to 1) so even
// EXIF-unaware viewers display the rotated pixels directly. When the input has non-MCU-aligned
// dimensions, progressive coding (SOF2), arithmetic coding, or an unsupported layout, it safely
// falls back to updating the EXIF Orientation tag in-place.
func TryLosslessJPEGRotate(srcData []byte, rot90 int, flipH, flipV bool) ([]byte, bool) {
	if len(srcData) < 4 || srcData[0] != 0xFF || srcData[1] != 0xD8 {
		return nil, false
	}
	rot := ((rot90 % 360) + 360) % 360
	if rot == 0 && !flipH && !flipV {
		return bytes.Clone(srcData), true
	}
	if out, ok := TryLosslessJPEGRotateDCT(srcData, rot, flipH, flipV, false); ok {
		return out, true
	}
	return tryLosslessJPEGRotateEXIFOnly(srcData, rot, flipH, flipV)
}

func tryLosslessJPEGRotateEXIFOnly(srcData []byte, rot int, flipH, flipV bool) ([]byte, bool) {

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

// ============================================================================
// True Lossless Baseline JPEG MCU / 8x8 DCT Block D4 Transform
// ============================================================================

var jpegUnzig = [64]uint8{
	0, 1, 8, 16, 9, 2, 3, 10,
	17, 24, 32, 25, 18, 11, 4, 5,
	12, 19, 26, 33, 40, 48, 41, 34,
	27, 20, 13, 6, 7, 14, 21, 28,
	35, 42, 49, 56, 57, 50, 43, 36,
	29, 22, 15, 23, 30, 37, 44, 51,
	58, 59, 52, 45, 38, 31, 39, 46,
	53, 60, 61, 54, 47, 55, 62, 63,
}

type jpegDecHuffTable struct {
	valid   bool
	minCode [17]int32
	maxCode [17]int32
	valPtr  [17]int32
	vals    []byte
	lutSym  [256]byte
	lutLen  [256]uint8 // 0 means code > 8 bits or invalid
}

func buildJPEGDecHuffTable(bitsCnt [16]byte, vals []byte) (jpegDecHuffTable, bool) {
	var t jpegDecHuffTable
	total := 0
	for _, c := range bitsCnt {
		total += int(c)
	}
	if total != len(vals) || total > 256 {
		return t, false
	}
	t.vals = vals
	code := int32(0)
	idx := int32(0)
	for l := 1; l <= 16; l++ {
		cnt := int32(bitsCnt[l-1])
		if cnt == 0 {
			t.maxCode[l] = -1
		} else {
			if code+cnt > (1 << uint(l)) {
				return t, false
			}
			t.valPtr[l] = idx
			t.minCode[l] = code
			t.maxCode[l] = code + cnt - 1
			if l <= 8 {
				shift := uint(8 - l)
				for j := int32(0); j < cnt; j++ {
					sym := vals[idx+j]
					base := int((code + j) << shift)
					span := 1 << shift
					for k := 0; k < span; k++ {
						t.lutSym[base+k] = sym
						t.lutLen[base+k] = uint8(l)
					}
				}
			}
			idx += cnt
			code += cnt
		}
		code <<= 1
	}
	t.valid = true
	return t, true
}

type jpegBitReader struct {
	data   []byte
	pos    int
	acc    uint32
	nBits  uint8
	hitEnd bool
	marker byte
}

func (r *jpegBitReader) fillByte() {
	if r.hitEnd {
		return
	}
	if r.pos >= len(r.data) {
		r.hitEnd = true
		return
	}
	b := r.data[r.pos]
	r.pos++
	if b == 0xFF {
		if r.pos >= len(r.data) {
			r.hitEnd = true
			return
		}
		next := r.data[r.pos]
		for next == 0xFF {
			r.pos++
			if r.pos >= len(r.data) {
				r.hitEnd = true
				return
			}
			next = r.data[r.pos]
		}
		if next == 0x00 {
			r.pos++ // byte-stuffed 0xFF
		} else {
			r.pos++
			r.marker = next
			r.hitEnd = true
			return
		}
	}
	r.acc = (r.acc << 8) | uint32(b)
	r.nBits += 8
}

func (r *jpegBitReader) readBit() (uint32, bool) {
	if r.nBits == 0 {
		r.fillByte()
		if r.nBits == 0 {
			return 0, false
		}
	}
	r.nBits--
	return (r.acc >> r.nBits) & 1, true
}

func (r *jpegBitReader) readBits(n uint8) (int32, bool) {
	for r.nBits < n {
		if r.hitEnd {
			return 0, false
		}
		r.fillByte()
		if r.nBits < n && r.hitEnd {
			return 0, false
		}
	}
	r.nBits -= n
	v := int32((r.acc >> r.nBits) & ((uint32(1) << n) - 1))
	return v, true
}

func (r *jpegBitReader) decodeHuff(t *jpegDecHuffTable) (byte, bool) {
	if r.nBits < 8 && !r.hitEnd {
		r.fillByte()
	}
	if r.nBits >= 8 {
		peek := byte((r.acc >> (r.nBits - 8)) & 0xFF)
		if l := t.lutLen[peek]; l > 0 {
			r.nBits -= l
			return t.lutSym[peek], true
		}
	}
	var code int32
	for l := 1; l <= 16; l++ {
		b, ok := r.readBit()
		if !ok {
			return 0, false
		}
		code = (code << 1) | int32(b)
		if code <= t.maxCode[l] {
			idx := t.valPtr[l] + (code - t.minCode[l])
			if idx < 0 || int(idx) >= len(t.vals) {
				return 0, false
			}
			return t.vals[idx], true
		}
	}
	return 0, false
}

func (r *jpegBitReader) consumeRestartMarker(expected int) bool {
	if r.nBits >= 8 {
		return false
	}
	r.acc = 0
	r.nBits = 0
	var m byte
	if r.hitEnd {
		m = r.marker
		r.hitEnd = false
		r.marker = 0
	} else {
		if r.pos >= len(r.data) || r.data[r.pos] != 0xFF {
			return false
		}
		for r.pos < len(r.data) && r.data[r.pos] == 0xFF {
			r.pos++
		}
		if r.pos >= len(r.data) {
			return false
		}
		m = r.data[r.pos]
		r.pos++
	}
	return m == byte(0xD0+(expected&7))
}

func (r *jpegBitReader) peekNextMarker() (byte, bool) {
	if r.hitEnd {
		return r.marker, r.marker != 0
	}
	p := r.pos
	for p < len(r.data) && r.data[p] != 0xFF {
		p++
	}
	for p < len(r.data) && r.data[p] == 0xFF {
		p++
	}
	if p >= len(r.data) {
		return 0, false
	}
	return r.data[p], true
}

func jpegReceiveExtend(v int32, s uint8) int16 {
	if s == 0 {
		return 0
	}
	if v < (1 << (s - 1)) {
		return int16(v - (1 << s) + 1)
	}
	return int16(v)
}

func jpegEncodeCategory(val int) (uint8, uint32) {
	if val == 0 {
		return 0, 0
	}
	if val > 0 {
		cat := uint8(bits.Len(uint(val)))
		return cat, uint32(val)
	}
	cat := uint8(bits.Len(uint(-val)))
	return cat, uint32((1<<cat) - 1 + val)
}

type jpegEncHuffTable struct {
	bits    [16]byte
	vals    []byte
	code    [256]uint16
	codeLen [256]uint8
}

// buildJPEGEncHuffTable constructs an optimal canonical JPEG Huffman table (length <= 16,
// guaranteed no all-1s codeword per ITU-T T.81 Annex K/C).
func buildJPEGEncHuffTable(freqs [256]int) jpegEncHuffTable {
	type node struct {
		freq   int
		sym    int // 0..255 real symbols, 256 pseudo-symbol reserving the all-1s codeword
		left   *node
		right  *node
		length uint
	}
	var active []*node
	for s, f := range freqs {
		if f > 0 {
			active = append(active, &node{freq: f, sym: s})
		}
	}
	if len(active) == 0 {
		active = append(active, &node{freq: 1, sym: 0})
	}
	// Pseudo-symbol 256 with freq=0 always takes the deepest/all-1s slot and is omitted from DHT.
	pseudo := &node{freq: 0, sym: 256}
	active = append(active, pseudo)

	pool := make([]*node, len(active))
	copy(pool, active)
	for len(pool) > 1 {
		sort.Slice(pool, func(i, j int) bool {
			if pool[i].freq != pool[j].freq {
				return pool[i].freq < pool[j].freq
			}
			return pool[i].sym > pool[j].sym
		})
		a, b := pool[0], pool[1]
		parent := &node{freq: a.freq + b.freq, sym: max(a.sym, b.sym), left: a, right: b}
		pool = append(pool[2:], parent)
	}

	var walk func(nd *node, d uint)
	walk = func(nd *node, d uint) {
		if nd.left == nil && nd.right == nil {
			nd.length = d
			return
		}
		walk(nd.left, d+1)
		walk(nd.right, d+1)
	}
	walk(pool[0], 0)

	// Clamp to 16 bits preserving exact Kraft sum == 1<<16 while keeping pseudo at max length.
	const maxBits = 16
	sort.Slice(active, func(i, j int) bool {
		if active[i].length != active[j].length {
			return active[i].length > active[j].length
		}
		if active[i].freq != active[j].freq {
			return active[i].freq < active[j].freq
		}
		return active[i].sym > active[j].sym
	})
	overflow := false
	for _, nd := range active {
		if nd.length > maxBits {
			nd.length = maxBits
			overflow = true
		}
	}
	if overflow {
		const kraftMax = uint64(1) << maxBits
		var kraft uint64
		for _, nd := range active {
			kraft += uint64(1) << (maxBits - nd.length)
		}
		for kraft > kraftMax {
			for i := 0; i < len(active) && kraft > kraftMax; i++ {
				if active[i].length < maxBits {
					kraft -= uint64(1) << (maxBits - active[i].length - 1)
					active[i].length++
				}
			}
		}
		for kraft < kraftMax {
			progressed := false
			for i := len(active) - 1; i >= 0 && kraft < kraftMax; i-- {
				if active[i].sym == 256 {
					continue
				}
				if active[i].length > 1 {
					gain := uint64(1) << (maxBits - active[i].length)
					if kraft+gain <= kraftMax {
						active[i].length--
						kraft += gain
						progressed = true
					}
				}
			}
			if !progressed {
				break
			}
		}
	}

	// Ensure pseudo-symbol 256 has length >= every real symbol so it always consumes the all-1s code.
	maxRealLen := uint(1)
	for _, nd := range active {
		if nd.sym != 256 && nd.length > maxRealLen {
			maxRealLen = nd.length
		}
	}
	if pseudo.length < maxRealLen {
		// Swap lengths with a real symbol of length maxRealLen (preserves Kraft sum identically).
		for _, nd := range active {
			if nd.sym != 256 && nd.length == maxRealLen {
				nd.length, pseudo.length = pseudo.length, nd.length
				break
			}
		}
	}

	sort.Slice(active, func(i, j int) bool {
		if active[i].length != active[j].length {
			return active[i].length < active[j].length
		}
		return active[i].sym < active[j].sym
	})

	var out jpegEncHuffTable
	out.vals = make([]byte, 0, len(active)-1)
	var code uint32
	var prevLen uint
	for _, nd := range active {
		if prevLen > 0 {
			code = (code + 1) << (nd.length - prevLen)
		}
		prevLen = nd.length
		if nd.sym == 256 {
			continue
		}
		out.bits[nd.length-1]++
		out.vals = append(out.vals, byte(nd.sym))
		out.code[nd.sym] = uint16(code)
		out.codeLen[nd.sym] = uint8(nd.length)
	}
	return out
}

type jpegBitWriter struct {
	buf   []byte
	acc   uint32
	nBits uint8
}

func (w *jpegBitWriter) writeBits(val uint32, n uint8) {
	if n == 0 {
		return
	}
	w.acc = (w.acc << n) | (val & ((uint32(1) << n) - 1))
	w.nBits += n
	for w.nBits >= 8 {
		w.nBits -= 8
		b := byte(w.acc >> w.nBits)
		w.buf = append(w.buf, b)
		if b == 0xFF {
			w.buf = append(w.buf, 0x00)
		}
	}
}

func (w *jpegBitWriter) flush() {
	if w.nBits > 0 {
		pad := 8 - w.nBits
		b := byte((w.acc << pad) | ((uint32(1) << pad) - 1))
		w.buf = append(w.buf, b)
		if b == 0xFF {
			w.buf = append(w.buf, 0x00)
		}
		w.acc = 0
		w.nBits = 0
	}
}

func transformDCTBlock(src [64]int16, orient int) [64]int16 {
	var dst [64]int16
	switch orient {
	case 1: // identity
		return src
	case 2: // flipH: F'(u,v) = (-1)^u F(u,v)
		for v := 0; v < 8; v++ {
			for u := 0; u < 8; u++ {
				val := src[v*8+u]
				if u&1 == 1 {
					val = -val
				}
				dst[v*8+u] = val
			}
		}
	case 3: // rot180: F'(u,v) = (-1)^(u+v) F(u,v)
		for v := 0; v < 8; v++ {
			for u := 0; u < 8; u++ {
				val := src[v*8+u]
				if (u+v)&1 == 1 {
					val = -val
				}
				dst[v*8+u] = val
			}
		}
	case 4: // flipV: F'(u,v) = (-1)^v F(u,v)
		for v := 0; v < 8; v++ {
			for u := 0; u < 8; u++ {
				val := src[v*8+u]
				if v&1 == 1 {
					val = -val
				}
				dst[v*8+u] = val
			}
		}
	case 5: // transpose: F'(u,v) = F(v,u)
		for v := 0; v < 8; v++ {
			for u := 0; u < 8; u++ {
				dst[v*8+u] = src[u*8+v]
			}
		}
	case 6: // rot90 CW: F'(u,v) = (-1)^u F(v,u)
		for v := 0; v < 8; v++ {
			for u := 0; u < 8; u++ {
				val := src[u*8+v]
				if u&1 == 1 {
					val = -val
				}
				dst[v*8+u] = val
			}
		}
	case 7: // transverse: F'(u,v) = (-1)^(u+v) F(v,u)
		for v := 0; v < 8; v++ {
			for u := 0; u < 8; u++ {
				val := src[u*8+v]
				if (u+v)&1 == 1 {
					val = -val
				}
				dst[v*8+u] = val
			}
		}
	case 8: // rot270 CW: F'(u,v) = (-1)^v F(v,u)
		for v := 0; v < 8; v++ {
			for u := 0; u < 8; u++ {
				val := src[u*8+v]
				if v&1 == 1 {
					val = -val
				}
				dst[v*8+u] = val
			}
		}
	}
	return dst
}

// TryLosslessJPEGRotateDCT performs true lossless 8x8 DCT coefficient block transposition
// and sign-flipping on MCU-aligned Baseline JPEGs (SOF0, 8-bit, 1 or 3 channels, 4:4:4 /
// 4:2:2 / 4:2:0 / 4:4:0, with optional DRI restart markers).
//
// It composes any existing EXIF Orientation with (rot90, flipH, flipV), transforms the
// DCT blocks directly (swapping SOF0 width/height, H/V sampling factors, and transposing
// DQT tables for 90°/270°/transpose/transverse), re-encodes with optimal canonical Huffman
// tables, and resets EXIF/XMP Orientation to 1.
//
// When stripEXIF is true, EXIF, XMP (standard + extended), IPTC (APP13), and COM segments
// are omitted while APP0 (JFIF), APP2 (ICC), and APP14 (Adobe) are preserved losslessly.
// Returns (nil, false) for non-MCU-aligned dimensions, progressive SOF2, arithmetic coding,
// multi-scan, or unsupported layouts so callers can safely fall back.
func TryLosslessJPEGRotateDCT(srcData []byte, rot90 int, flipH, flipV bool, stripEXIF bool) ([]byte, bool) {
	if len(srcData) < 4 || srcData[0] != 0xFF || srcData[1] != 0xD8 {
		return nil, false
	}

	type rawSegment struct {
		marker  byte
		payload []byte
	}
	type compSpec struct {
		id     byte
		h, v   int
		tq     byte
		td, ta byte
	}

	var (
		preserved []rawSegment
		dqt       [4][64]byte
		dqtValid  [4]bool
		dcHuff    [4]jpegDecHuffTable
		acHuff    [4]jpegDecHuffTable
		dri       int
		hasSOF0   bool
		width     int
		height    int
		comps     []compSpec
		scanOrder []int
		scanStart int
		origOrient = 1
	)

	pos := 2
	for pos+2 <= len(srcData) {
		if srcData[pos] != 0xFF {
			return nil, false
		}
		for pos < len(srcData) && srcData[pos] == 0xFF {
			pos++
		}
		if pos >= len(srcData) {
			return nil, false
		}
		marker := srcData[pos]
		pos++
		if marker == 0xD9 { // EOI before SOS
			return nil, false
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if pos+2 > len(srcData) {
			return nil, false
		}
		segLen := int(binary.BigEndian.Uint16(srcData[pos : pos+2]))
		if segLen < 2 || pos+segLen > len(srcData) {
			return nil, false
		}
		payload := srcData[pos+2 : pos+segLen]
		pos += segLen

		switch {
		case marker == 0xDB: // DQT
			p := 0
			for p < len(payload) {
				pq := payload[p] >> 4
				tq := payload[p] & 0x0F
				p++
				if pq != 0 || tq > 3 || p+64 > len(payload) {
					return nil, false // 16-bit DQT or invalid table ID
				}
				for k := 0; k < 64; k++ {
					dqt[tq][jpegUnzig[k]] = payload[p+k]
				}
				dqtValid[tq] = true
				p += 64
			}

		case marker == 0xC4: // DHT
			p := 0
			for p < len(payload) {
				if p+17 > len(payload) {
					return nil, false
				}
				tc := payload[p] >> 4
				th := payload[p] & 0x0F
				p++
				if tc > 1 || th > 3 {
					return nil, false
				}
				var bitsCnt [16]byte
				copy(bitsCnt[:], payload[p:p+16])
				p += 16
				total := 0
				for _, c := range bitsCnt {
					total += int(c)
				}
				if p+total > len(payload) {
					return nil, false
				}
				ht, ok := buildJPEGDecHuffTable(bitsCnt, payload[p:p+total])
				if !ok {
					return nil, false
				}
				if tc == 0 {
					dcHuff[th] = ht
				} else {
					acHuff[th] = ht
				}
				p += total
			}

		case marker == 0xDD: // DRI
			if len(payload) != 2 {
				return nil, false
			}
			dri = int(binary.BigEndian.Uint16(payload))

		case marker == 0xC0: // SOF0 Baseline DCT
			if hasSOF0 || len(payload) < 6 {
				return nil, false
			}
			if payload[0] != 8 { // 8-bit sample precision only
				return nil, false
			}
			height = int(binary.BigEndian.Uint16(payload[1:3]))
			width = int(binary.BigEndian.Uint16(payload[3:5]))
			nf := int(payload[5])
			if (nf != 1 && nf != 3) || len(payload) != 6+nf*3 {
				return nil, false
			}
			comps = make([]compSpec, nf)
			for i := 0; i < nf; i++ {
				off := 6 + i*3
				id := payload[off]
				hv := payload[off+1]
				tq := payload[off+2]
				h := int(hv >> 4)
				v := int(hv & 0x0F)
				if h < 1 || h > 2 || v < 1 || v > 2 || tq > 3 {
					return nil, false
				}
				comps[i] = compSpec{id: id, h: h, v: v, tq: tq}
			}
			hasSOF0 = true

		case marker >= 0xC1 && marker <= 0xCF && marker != 0xC4 && marker != 0xC8 && marker != 0xCC:
			// Progressive (SOF2), Extended Sequential, Lossless, Arithmetic, etc.
			return nil, false

		case marker == 0xCC: // DAC (Arithmetic coding)
			return nil, false

		case marker == 0xDA: // SOS
			if !hasSOF0 || len(payload) < 4 {
				return nil, false
			}
			ns := int(payload[0])
			if ns != len(comps) || len(payload) != 1+ns*2+3 {
				return nil, false
			}
			// Must be full baseline spectral selection Ss=0, Se=63, Ah=0, Al=0
			if payload[1+ns*2] != 0 || payload[1+ns*2+1] != 63 || payload[1+ns*2+2] != 0 {
				return nil, false
			}
			scanOrder = make([]int, ns)
			seen := make([]bool, len(comps))
			for i := 0; i < ns; i++ {
				cs := payload[1+i*2]
				tdta := payload[1+i*2+1]
				td := tdta >> 4
				ta := tdta & 0x0F
				if td > 3 || ta > 3 || !dcHuff[td].valid || !acHuff[ta].valid {
					return nil, false
				}
				found := -1
				for ci := range comps {
					if comps[ci].id == cs {
						found = ci
						break
					}
				}
				if found < 0 || seen[found] {
					return nil, false
				}
				seen[found] = true
				comps[found].td = td
				comps[found].ta = ta
				scanOrder[i] = found
			}
			scanStart = pos
			goto parsedHeaders

		case (marker >= 0xE0 && marker <= 0xEF) || marker == 0xFE:
			if marker == 0xE1 && len(payload) > 14 && bytes.Equal(payload[:6], []byte("Exif\x00\x00")) {
				origOrient = readTIFFOrientationQuick(payload[6:])
			}
			preserved = append(preserved, rawSegment{marker: marker, payload: payload})
		}
	}
	return nil, false

parsedHeaders:
	if !hasSOF0 || width <= 0 || height <= 0 || int64(width)*int64(height) > 200_000_000 {
		return nil, false
	}
	maxH, maxV := 1, 1
	for _, c := range comps {
		if !dqtValid[c.tq] {
			return nil, false
		}
		if c.h > maxH {
			maxH = c.h
		}
		if c.v > maxV {
			maxV = c.v
		}
	}
	for _, c := range comps {
		if maxH%c.h != 0 || maxV%c.v != 0 {
			return nil, false
		}
	}
	mcuW := maxH * 8
	mcuH := maxV * 8
	// Require exact full-MCU boundaries so no partial edge MCU padding shifts into visible pixels.
	if width%mcuW != 0 || height%mcuH != 0 {
		return nil, false
	}

	rot := ((rot90 % 360) + 360) % 360
	totalOrient := composeEXIFOrientation(origOrient, rot, flipH, flipV)
	if totalOrient == 1 && origOrient == 1 && !stripEXIF {
		return bytes.Clone(srcData), true
	}

	mcuCols := width / mcuW
	mcuRows := height / mcuH
	totalMCUs := mcuCols * mcuRows

	// Allocate per-component 2D grids of 8x8 DCT blocks.
	srcBlocks := make([][][64]int16, len(comps))
	compW := make([]int, len(comps))
	compH := make([]int, len(comps))
	for ci, c := range comps {
		compW[ci] = mcuCols * c.h
		compH[ci] = mcuRows * c.v
		srcBlocks[ci] = make([][64]int16, compW[ci]*compH[ci])
	}

	// Entropy-decode all MCUs (with DRI restart marker handling).
	br := jpegBitReader{data: srcData, pos: scanStart}
	prevDC := make([]int16, len(comps))
	mcuDone := 0
	rstIdx := 0

	for my := 0; my < mcuRows; my++ {
		for mx := 0; mx < mcuCols; mx++ {
			for _, ci := range scanOrder {
				c := comps[ci]
				dcTab := &dcHuff[c.td]
				acTab := &acHuff[c.ta]
				for vy := 0; vy < c.v; vy++ {
					by := my*c.v + vy
					for hx := 0; hx < c.h; hx++ {
						bx := mx*c.h + hx
						blk := &srcBlocks[ci][by*compW[ci]+bx]

						// DC coefficient
						s, ok := br.decodeHuff(dcTab)
						if !ok || s > 11 {
							return nil, false
						}
						var diff int16
						if s > 0 {
							v, ok := br.readBits(s)
							if !ok {
								return nil, false
							}
							diff = jpegReceiveExtend(v, s)
						}
						dc := prevDC[ci] + diff
						prevDC[ci] = dc
						blk[0] = dc

						// AC coefficients
						for k := 1; k < 64; {
							rs, ok := br.decodeHuff(acTab)
							if !ok {
								return nil, false
							}
							r := int(rs >> 4)
							as := rs & 0x0F
							if as == 0 {
								if r == 0 {
									break // EOB
								}
								if r == 15 {
									k += 16 // ZRL
									continue
								}
								return nil, false
							}
							k += r
							if k >= 64 || as > 10 {
								return nil, false
							}
							v, ok := br.readBits(as)
							if !ok {
								return nil, false
							}
							blk[jpegUnzig[k]] = jpegReceiveExtend(v, as)
							k++
						}
					}
				}
			}
			mcuDone++
			if dri > 0 && mcuDone%dri == 0 && mcuDone < totalMCUs {
				if !br.consumeRestartMarker(rstIdx) {
					return nil, false
				}
				rstIdx++
				clear(prevDC)
			}
		}
	}

	// Reject multi-scan JPEGs if another SOS follows.
	if nextM, ok := br.peekNextMarker(); ok && nextM == 0xDA {
		return nil, false
	}

	// Apply D4 transform to dimensions, sampling factors, and 2D block grids.
	transpose := totalOrient >= 5
	dstWidth, dstHeight := width, height
	if transpose {
		dstWidth, dstHeight = height, width
	}
	dstComps := make([]compSpec, len(comps))
	dstBlocks := make([][][64]int16, len(comps))
	dstCompW := make([]int, len(comps))
	dstCompH := make([]int, len(comps))

	for ci, c := range comps {
		dc := c
		sw, sh := compW[ci], compH[ci]
		dw, dh := sw, sh
		if transpose {
			dc.h, dc.v = c.v, c.h
			dw, dh = sh, sw
		}
		dstComps[ci] = dc
		dstCompW[ci] = dw
		dstCompH[ci] = dh
		grid := make([][64]int16, dw*dh)
		for dy := 0; dy < dh; dy++ {
			for dx := 0; dx < dw; dx++ {
				var sx, sy int
				switch totalOrient {
				case 1:
					sx, sy = dx, dy
				case 2:
					sx, sy = sw-1-dx, dy
				case 3:
					sx, sy = sw-1-dx, sh-1-dy
				case 4:
					sx, sy = dx, sh-1-dy
				case 5:
					sx, sy = dy, dx
				case 6:
					sx, sy = dy, sh-1-dx
				case 7:
					sx, sy = sw-1-dy, sh-1-dx
				case 8:
					sx, sy = sw-1-dy, dx
				}
				grid[dy*dw+dx] = transformDCTBlock(srcBlocks[ci][sy*sw+sx], totalOrient)
			}
		}
		dstBlocks[ci] = grid
	}

	dstMaxH, dstMaxV := maxH, maxV
	if transpose {
		dstMaxH, dstMaxV = maxV, maxH
	}
	dstMCUCols := dstWidth / (dstMaxH * 8)
	dstMCURows := dstHeight / (dstMaxV * 8)

	// Pass 1: Count DC & AC Huffman symbol frequencies (class 0 = luma, class 1 = chroma).
	numClasses := 1
	if len(dstComps) > 1 {
		numClasses = 2
	}
	var dcFreqs [2][256]int
	var acFreqs [2][256]int
	clear(prevDC)

	for my := 0; my < dstMCURows; my++ {
		for mx := 0; mx < dstMCUCols; mx++ {
			for ci, c := range dstComps {
				cls := 0
				if ci > 0 {
					cls = 1
				}
				for vy := 0; vy < c.v; vy++ {
					by := my*c.v + vy
					for hx := 0; hx < c.h; hx++ {
						bx := mx*c.h + hx
						blk := &dstBlocks[ci][by*dstCompW[ci]+bx]
						diff := int(blk[0]) - int(prevDC[ci])
						prevDC[ci] = blk[0]
						dcCat, _ := jpegEncodeCategory(diff)
						if dcCat > 11 {
							return nil, false
						}
						dcFreqs[cls][dcCat]++

						zeroRun := 0
						for k := 1; k < 64; k++ {
							v := int(blk[jpegUnzig[k]])
							if v == 0 {
								zeroRun++
								continue
							}
							for zeroRun >= 16 {
								acFreqs[cls][0xF0]++
								zeroRun -= 16
							}
							acCat, _ := jpegEncodeCategory(v)
							if acCat > 10 {
								return nil, false
							}
							acFreqs[cls][byte(zeroRun<<4)|acCat]++
							zeroRun = 0
						}
						if zeroRun > 0 {
							acFreqs[cls][0x00]++
						}
					}
				}
			}
		}
	}

	var encDC [2]jpegEncHuffTable
	var encAC [2]jpegEncHuffTable
	for cls := 0; cls < numClasses; cls++ {
		encDC[cls] = buildJPEGEncHuffTable(dcFreqs[cls])
		encAC[cls] = buildJPEGEncHuffTable(acFreqs[cls])
	}

	// Emit standard Baseline JPEG output.
	var out bytes.Buffer
	out.Grow(len(srcData))
	out.Write([]byte{0xFF, 0xD8}) // SOI

	writeSegment := func(marker byte, payload []byte) {
		segLen := uint16(2 + len(payload))
		out.Write([]byte{0xFF, marker, byte(segLen >> 8), byte(segLen)})
		out.Write(payload)
	}

	// Emit preserved APP/COM segments (filtering privacy metadata when stripEXIF=true,
	// and resetting EXIF/XMP Orientation=1 + EXIF dimensions when !stripEXIF).
	for _, seg := range preserved {
		if stripEXIF {
			if seg.marker == 0xED || seg.marker == 0xFE { // IPTC / COM
				continue
			}
			if seg.marker == 0xE1 &&
				(bytes.HasPrefix(seg.payload, []byte("Exif\x00\x00")) ||
					bytes.HasPrefix(seg.payload, []byte(jpegStdXMPHeader)) ||
					bytes.HasPrefix(seg.payload, []byte(jpegExtXMPHeader))) {
				continue
			}
			writeSegment(seg.marker, seg.payload)
			continue
		}
		if seg.marker == 0xE1 && len(seg.payload) > 6 && bytes.Equal(seg.payload[:6], []byte("Exif\x00\x00")) {
			tiff := ResetEXIFOrientation(seg.payload[6:])
			if transpose && width != height {
				tiff = PatchEXIFDimensions(tiff, dstWidth, dstHeight)
			}
			if len(tiff)+8 <= 65535 {
				payload := make([]byte, 6+len(tiff))
				copy(payload[:6], "Exif\x00\x00")
				copy(payload[6:], tiff)
				writeSegment(0xE1, payload)
			}
			continue
		}
		if seg.marker == 0xE1 && len(seg.payload) > len(jpegStdXMPHeader) && bytes.Equal(seg.payload[:len(jpegStdXMPHeader)], []byte(jpegStdXMPHeader)) {
			xmp := ResetXMPOrientation(seg.payload[len(jpegStdXMPHeader):])
			if len(xmp)+len(jpegStdXMPHeader)+2 <= 65535 {
				payload := make([]byte, len(jpegStdXMPHeader)+len(xmp))
				copy(payload, jpegStdXMPHeader)
				copy(payload[len(jpegStdXMPHeader):], xmp)
				writeSegment(0xE1, payload)
			}
			continue
		}
		writeSegment(seg.marker, seg.payload)
	}

	// Emit DQT segments for every used quantization table (transposing 8x8 matrix if transpose).
	var usedTQ [4]bool
	for _, c := range dstComps {
		usedTQ[c.tq] = true
	}
	for tq := byte(0); tq < 4; tq++ {
		if !usedTQ[tq] {
			continue
		}
		var qPayload [65]byte
		qPayload[0] = tq // Pq=0 (8-bit), Tq=tq
		for k := 0; k < 64; k++ {
			nat := jpegUnzig[k]
			if transpose {
				row, col := nat/8, nat%8
				qPayload[1+k] = dqt[tq][col*8+row]
			} else {
				qPayload[1+k] = dqt[tq][nat]
			}
		}
		writeSegment(0xDB, qPayload[:])
	}

	// Emit SOF0 segment.
	sofPayload := make([]byte, 6+len(dstComps)*3)
	sofPayload[0] = 8
	binary.BigEndian.PutUint16(sofPayload[1:3], uint16(dstHeight))
	binary.BigEndian.PutUint16(sofPayload[3:5], uint16(dstWidth))
	sofPayload[5] = byte(len(dstComps))
	for i, c := range dstComps {
		off := 6 + i*3
		sofPayload[off] = c.id
		sofPayload[off+1] = byte(c.h<<4 | c.v)
		sofPayload[off+2] = c.tq
	}
	writeSegment(0xC0, sofPayload)

	// Emit DHT segments.
	writeDHT := func(tc, th byte, ht *jpegEncHuffTable) {
		p := make([]byte, 1+16+len(ht.vals))
		p[0] = (tc << 4) | th
		copy(p[1:17], ht.bits[:])
		copy(p[17:], ht.vals)
		writeSegment(0xC4, p)
	}
	for cls := 0; cls < numClasses; cls++ {
		writeDHT(0, byte(cls), &encDC[cls])
		writeDHT(1, byte(cls), &encAC[cls])
	}

	// Emit SOS segment.
	sosPayload := make([]byte, 1+len(dstComps)*2+3)
	sosPayload[0] = byte(len(dstComps))
	for i, c := range dstComps {
		cls := byte(0)
		if i > 0 {
			cls = 1
		}
		sosPayload[1+i*2] = c.id
		sosPayload[1+i*2+1] = (cls << 4) | cls
	}
	sosPayload[1+len(dstComps)*2] = 0
	sosPayload[1+len(dstComps)*2+1] = 63
	sosPayload[1+len(dstComps)*2+2] = 0
	writeSegment(0xDA, sosPayload)

	// Pass 2: Entropy-encode transformed DCT blocks.
	bw := jpegBitWriter{buf: make([]byte, 0, len(srcData)-scanStart+64)}
	clear(prevDC)
	for my := 0; my < dstMCURows; my++ {
		for mx := 0; mx < dstMCUCols; mx++ {
			for ci, c := range dstComps {
				cls := 0
				if ci > 0 {
					cls = 1
				}
				dcTab := &encDC[cls]
				acTab := &encAC[cls]
				for vy := 0; vy < c.v; vy++ {
					by := my*c.v + vy
					for hx := 0; hx < c.h; hx++ {
						bx := mx*c.h + hx
						blk := &dstBlocks[ci][by*dstCompW[ci]+bx]
						diff := int(blk[0]) - int(prevDC[ci])
						prevDC[ci] = blk[0]
						dcCat, dcBits := jpegEncodeCategory(diff)
						bw.writeBits(uint32(dcTab.code[dcCat]), dcTab.codeLen[dcCat])
						if dcCat > 0 {
							bw.writeBits(dcBits, dcCat)
						}

						zeroRun := 0
						for k := 1; k < 64; k++ {
							v := int(blk[jpegUnzig[k]])
							if v == 0 {
								zeroRun++
								continue
							}
							for zeroRun >= 16 {
								bw.writeBits(uint32(acTab.code[0xF0]), acTab.codeLen[0xF0])
								zeroRun -= 16
							}
							acCat, acBits := jpegEncodeCategory(v)
							sym := byte(zeroRun<<4) | acCat
							bw.writeBits(uint32(acTab.code[sym]), acTab.codeLen[sym])
							bw.writeBits(acBits, acCat)
							zeroRun = 0
						}
						if zeroRun > 0 {
							bw.writeBits(uint32(acTab.code[0x00]), acTab.codeLen[0x00])
						}
					}
				}
			}
		}
	}
	bw.flush()
	out.Write(bw.buf)
	out.Write([]byte{0xFF, 0xD9}) // EOI
	return out.Bytes(), true
}

// ============================================================================
// Lossless In-Place Editable EXIF Metadata API (JPEG / PNG / WebP / TIFF)
// ============================================================================

// EditableEXIF holds the four standard user-editable descriptive EXIF metadata fields:
//   - DateTimeOriginal: ExifIFD tag 0x9003 (format "YYYY:MM:DD HH:MM:SS")
//   - Description:      IFD0 tag 0x010E (ImageDescription)
//   - Artist:           IFD0 tag 0x013B (Artist)
//   - Copyright:        IFD0 tag 0x8298 (Copyright)
//
// In UpdateEditableEXIF and UpdateEditableEXIFBytes, non-empty strings create or update
// the corresponding ASCII tag (NUL-terminated), while empty strings remove that tag if
// present. All image pixels, ICC profiles, XMP, IPTC, GPS, MakerNotes, Orientation, and
// every other EXIF tag are preserved without pixel re-encoding.
type EditableEXIF struct {
	DateTimeOriginal string
	Description      string
	Artist           string
	Copyright        string
}

// ReadEditableEXIF reads DateTimeOriginal, Description, Artist, and Copyright from
// JPEG, PNG, WebP, TIFF, HEIC, AVIF, JXL, PSD, or raw TIFF/EXIF bytes.
func ReadEditableEXIF(data []byte) EditableEXIF {
	if len(data) < 8 {
		return EditableEXIF{}
	}
	var tiff []byte
	if (data[0] == 'I' && data[1] == 'I' && data[2] == 0x2A && data[3] == 0x00) ||
		(data[0] == 'M' && data[1] == 'M' && data[2] == 0x00 && data[3] == 0x2A) {
		tiff = data
	} else {
		tiff = ExtractMetadata(data).EXIF
	}
	return readEditableEXIFFromTIFF(tiff)
}

func readEditableEXIFFromTIFF(tiff []byte) EditableEXIF {
	var res EditableEXIF
	if len(tiff) < 8 {
		return res
	}
	var bo binary.ByteOrder
	switch {
	case tiff[0] == 'I' && tiff[1] == 'I' && tiff[2] == 0x2A && tiff[3] == 0x00:
		bo = binary.LittleEndian
	case tiff[0] == 'M' && tiff[1] == 'M' && tiff[2] == 0x00 && tiff[3] == 0x2A:
		bo = binary.BigEndian
	default:
		return res
	}
	readASCIITag := func(typ uint16, cnt uint32, valField []byte) string {
		if (typ != 2 && typ != 1 && typ != 7) || cnt == 0 || cnt > 65536 {
			return ""
		}
		var raw []byte
		if cnt <= 4 {
			raw = valField[:cnt]
		} else {
			off := uint64(bo.Uint32(valField))
			if off < 8 || off > uint64(len(tiff)) || uint64(cnt) > uint64(len(tiff))-off {
				return ""
			}
			raw = tiff[int(off) : int(off)+int(cnt)]
		}
		if idx := bytes.IndexByte(raw, 0); idx >= 0 {
			raw = raw[:idx]
		}
		return string(raw)
	}

	ifd0Off := int(bo.Uint32(tiff[4:8]))
	if ifd0Off < 8 || ifd0Off+2 > len(tiff) {
		return res
	}
	cnt0 := int(bo.Uint16(tiff[ifd0Off : ifd0Off+2]))
	var exifOff int
	off := ifd0Off + 2
	for i := 0; i < cnt0 && off+12 <= len(tiff); i++ {
		tag := bo.Uint16(tiff[off : off+2])
		typ := bo.Uint16(tiff[off+2 : off+4])
		cnt := bo.Uint32(tiff[off+4 : off+8])
		vf := tiff[off+8 : off+12]
		switch tag {
		case 0x010E:
			res.Description = readASCIITag(typ, cnt, vf)
		case 0x013B:
			res.Artist = readASCIITag(typ, cnt, vf)
		case 0x8298:
			res.Copyright = readASCIITag(typ, cnt, vf)
		case 0x8769:
			if typ == 4 && cnt == 1 {
				exifOff = int(bo.Uint32(vf))
			} else if typ == 3 && cnt == 1 {
				exifOff = int(bo.Uint16(vf[:2]))
			}
		}
		off += 12
	}
	if exifOff >= 8 && exifOff+2 <= len(tiff) {
		cntE := int(bo.Uint16(tiff[exifOff : exifOff+2]))
		off = exifOff + 2
		for i := 0; i < cntE && off+12 <= len(tiff); i++ {
			tag := bo.Uint16(tiff[off : off+2])
			typ := bo.Uint16(tiff[off+2 : off+4])
			cnt := bo.Uint32(tiff[off+4 : off+8])
			if tag == 0x9003 {
				res.DateTimeOriginal = readASCIITag(typ, cnt, tiff[off+8:off+12])
				break
			}
			off += 12
		}
	}
	return res
}

// SourceVersion captures the identity of an open file as well as its last write.
type SourceVersion struct {
	Info os.FileInfo
}

func ReadSourceVersion(path string) (SourceVersion, error) {
	f, err := os.Open(path)
	if err != nil {
		return SourceVersion{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	return SourceVersion{Info: info}, err
}

func (v SourceVersion) Matches(path string) bool {
	now, err := ReadSourceVersion(path)
	return err == nil && v.matchesInfo(now.Info)
}

func (v SourceVersion) matchesInfo(info os.FileInfo) bool {
	return v.Info != nil && v.Info.Size() == info.Size() &&
		v.Info.ModTime().Equal(info.ModTime()) && os.SameFile(v.Info, info)
}

var ErrSourceChanged = errors.New("source file changed")

func (v SourceVersion) readEditedEXIF(path string, edit EditableEXIF) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !v.matchesInfo(info) {
		return nil, ErrSourceChanged
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	return UpdateEditableEXIFBytes(data, filepath.Ext(path), edit)
}

// UpdateEditableEXIF losslessly updates editable EXIF fields (DateTimeOriginal, Description,
// Artist, Copyright) in a JPEG, PNG, WebP, or TIFF file on disk via SaveOverwriteAtomic
// without re-encoding image pixels or dropping ICC, XMP, IPTC, GPS, or MakerNotes.
func UpdateEditableEXIF(path string, edit EditableEXIF) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("exif edit: empty path")
	}
	version, err := ReadSourceVersion(path)
	if err != nil {
		return err
	}
	return version.UpdateEditableEXIF(path, edit)
}

// UpdateEditableEXIF uses the caller's original version throughout the read,
// rewrite and replacement, even if the worker started after the file changed.
func (version SourceVersion) UpdateEditableEXIF(path string, edit EditableEXIF) error {
	check := func() error {
		if !version.Matches(path) {
			return ErrSourceChanged
		}
		return nil
	}
	updated, err := version.readEditedEXIF(path, edit)
	if err != nil {
		return err
	}
	return SaveOverwriteChecked(path, updated, check)
}

// UpdateEditableEXIFCopy losslessly writes editable EXIF field updates to dstPath via
// SaveCopyAtomic while leaving srcPath completely untouched. Because no pixel re-encoding is
// performed, dstPath must keep the same container format family as srcPath.
func UpdateEditableEXIFCopy(srcPath, dstPath string, edit EditableEXIF) (string, error) {
	if strings.TrimSpace(srcPath) == "" {
		return "", fmt.Errorf("exif edit: empty source path")
	}
	version, err := ReadSourceVersion(srcPath)
	if err != nil {
		return "", err
	}
	return version.UpdateEditableEXIFCopy(srcPath, dstPath, edit)
}

// UpdateEditableEXIFCopy uses the source captured when the EXIF editor opened.
func (version SourceVersion) UpdateEditableEXIFCopy(srcPath, dstPath string, edit EditableEXIF) (string, error) {
	if strings.TrimSpace(dstPath) == "" {
		return "", fmt.Errorf("exif edit: empty destination path")
	}
	srcExt := filepath.Ext(srcPath)
	dstExt := filepath.Ext(dstPath)
	if dstExt == "" && srcExt != "" {
		dstPath += srcExt
		dstExt = srcExt
	}
	if srcExt != "" && !SameFormatFamily(srcExt, dstExt) {
		return "", fmt.Errorf("exif edit: lossless save requires keeping the original format (%s), got %s", srcExt, dstExt)
	}
	updated, err := version.readEditedEXIF(srcPath, edit)
	if err != nil {
		return "", err
	}
	if !version.Matches(srcPath) {
		return "", ErrSourceChanged
	}
	return SaveCopyAtomic(srcPath, dstPath, updated)
}

// SupportsEditableEXIFExt reports whether ext names a container format supported by
// lossless EXIF editing (JPEG, PNG/APNG, WebP, and classic TIFF).
func SupportsEditableEXIFExt(ext string) bool {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".jpg", ".jpeg", ".jpe", ".jfif", ".png", ".apng", ".webp", ".tif", ".tiff":
		return true
	default:
		return false
	}
}

// SupportsEditableEXIFFile verifies both that path has an editable EXIF extension
// (excluding TIFF-derived RAW extensions such as .cr2/.nef/.arw/.dng/.pef) and that
// its leading magic header matches that container format (excluding BigTIFF and misnamed files).
func SupportsEditableEXIFFile(path string) (bool, error) {
	ext := strings.ToLower(strings.TrimSpace(filepath.Ext(path)))
	if !SupportsEditableEXIFExt(ext) {
		return false, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	var hdr [16]byte
	n, err := io.ReadFull(f, hdr[:])
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return false, err
	}
	switch ext {
	case ".jpg", ".jpeg", ".jpe", ".jfif":
		return n >= 2 && hdr[0] == 0xFF && hdr[1] == 0xD8, nil
	case ".png", ".apng":
		return n >= 8 && bytes.Equal(hdr[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}), nil
	case ".webp":
		return n >= 12 && bytes.Equal(hdr[:4], []byte("RIFF")) && bytes.Equal(hdr[8:12], []byte("WEBP")), nil
	case ".tif", ".tiff":
		return n >= 4 && ((hdr[0] == 'I' && hdr[1] == 'I' && hdr[2] == 0x2A && hdr[3] == 0x00) ||
			(hdr[0] == 'M' && hdr[1] == 'M' && hdr[2] == 0x00 && hdr[3] == 0x2A)), nil
	default:
		return false, nil
	}
}

// UpdateEditableEXIFBytes losslessly updates editable EXIF fields on in-memory JPEG, PNG/APNG,
// WebP, or TIFF bytes without re-encoding pixels. If ext is empty, the format is detected
// from the magic header.
func UpdateEditableEXIFBytes(data []byte, ext string, edit EditableEXIF) ([]byte, error) {
	if len(data) < 12 {
		return nil, fmt.Errorf("exif edit: input too short (%d bytes)", len(data))
	}
	normExt := strings.ToLower(strings.TrimSpace(ext))
	if normExt == "" {
		switch {
		case data[0] == 0xFF && data[1] == 0xD8:
			normExt = ".jpg"
		case bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}):
			normExt = ".png"
		case bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
			normExt = ".webp"
		case (data[0] == 'I' && data[1] == 'I' && data[2] == 0x2A && data[3] == 0x00) ||
			(data[0] == 'M' && data[1] == 'M' && data[2] == 0x00 && data[3] == 0x2A):
			normExt = ".tif"
		}
	}
	switch normExt {
	case ".jpg", ".jpeg", ".jpe", ".jfif":
		return updateJPEGEditableEXIF(data, edit)
	case ".png", ".apng":
		return updatePNGEditableEXIF(data, edit)
	case ".webp":
		return updateWebPEditableEXIF(data, edit)
	case ".tif", ".tiff":
		return patchTIFFEditableEXIF(data, edit, true)
	default:
		return nil, fmt.Errorf("exif edit: unsupported format %q", ext)
	}
}

// patchTIFFEditableEXIF updates tags 0x010E, 0x013B, 0x8298 (IFD0) and 0x9003 (ExifIFD)
// on a standalone TIFF file or embedded EXIF TIFF payload by appending new string data and
// relocated IFD tables to EOF, keeping every existing offset (pixel strips, GPS, MakerNote,
// IFD1 thumbnail, ICC, XMP) 100% intact.
func patchTIFFEditableEXIF(tiff []byte, edit EditableEXIF, standaloneTIFF bool) ([]byte, error) {
	hasAnyEdit := edit.Description != "" || edit.Artist != "" || edit.Copyright != "" || edit.DateTimeOriginal != ""
	if len(tiff) == 0 {
		if standaloneTIFF {
			return nil, fmt.Errorf("exif edit: empty TIFF data")
		}
		if !hasAnyEdit {
			return nil, nil
		}
		// Build a fresh little-endian minimal EXIF TIFF payload.
		var out bytes.Buffer
		out.Write([]byte{'I', 'I', 0x2A, 0x00})
		_ = binary.Write(&out, binary.LittleEndian, uint32(8))
		// Minimal 0-entry IFD0 at offset 8 so the general append-relocate path handles it uniformly.
		_ = binary.Write(&out, binary.LittleEndian, uint16(0))
		_ = binary.Write(&out, binary.LittleEndian, uint32(0))
		tiff = out.Bytes()
	}

	if len(tiff) < 8 {
		return nil, fmt.Errorf("exif edit: invalid TIFF header")
	}
	var bo binary.ByteOrder
	switch {
	case tiff[0] == 'I' && tiff[1] == 'I' && tiff[2] == 0x2A && tiff[3] == 0x00:
		bo = binary.LittleEndian
	case tiff[0] == 'M' && tiff[1] == 'M' && tiff[2] == 0x00 && tiff[3] == 0x2A:
		bo = binary.BigEndian
	default:
		return nil, fmt.Errorf("exif edit: unrecognized TIFF magic")
	}
	ifd0Off := int(bo.Uint32(tiff[4:8]))
	if ifd0Off < 8 || ifd0Off+2 > len(tiff) {
		return nil, fmt.Errorf("exif edit: invalid IFD0 offset %d", ifd0Off)
	}
	cnt0 := int(bo.Uint16(tiff[ifd0Off : ifd0Off+2]))
	ifd0End := ifd0Off + 2 + cnt0*12 + 4
	if ifd0End > len(tiff) || cnt0 > 0xFF00 {
		return nil, fmt.Errorf("exif edit: truncated IFD0")
	}
	ifd0Next := bo.Uint32(tiff[ifd0End-4 : ifd0End])

	type ifdEntry struct {
		tag uint16
		raw [12]byte
	}
	var ifd0Entries []ifdEntry
	var origExifOff int
	for i := 0; i < cnt0; i++ {
		eOff := ifd0Off + 2 + i*12
		tag := bo.Uint16(tiff[eOff : eOff+2])
		if tag == 0x8769 {
			typ := bo.Uint16(tiff[eOff+2 : eOff+4])
			if typ == 4 {
				origExifOff = int(bo.Uint32(tiff[eOff+8 : eOff+12]))
			} else if typ == 3 {
				origExifOff = int(bo.Uint16(tiff[eOff+8 : eOff+10]))
			}
			continue
		}
		if tag == 0x010E || tag == 0x013B || tag == 0x8298 {
			continue
		}
		var e ifdEntry
		e.tag = tag
		copy(e.raw[:], tiff[eOff:eOff+12])
		ifd0Entries = append(ifd0Entries, e)
	}

	out := bytes.Clone(tiff)
	alignEven := func() {
		if len(out)&1 == 1 {
			out = append(out, 0)
		}
	}
	makeASCIIEntry := func(tag uint16, val string) ifdEntry {
		raw := append([]byte(val), 0)
		var e ifdEntry
		e.tag = tag
		bo.PutUint16(e.raw[0:2], tag)
		bo.PutUint16(e.raw[2:4], 2) // ASCII
		bo.PutUint32(e.raw[4:8], uint32(len(raw)))
		if len(raw) <= 4 {
			copy(e.raw[8:12], raw)
		} else {
			alignEven()
			off := uint32(len(out))
			out = append(out, raw...)
			bo.PutUint32(e.raw[8:12], off)
		}
		return e
	}

	// Build updated ExifIFD if original ExifIFD existed or DateTimeOriginal is non-empty.
	var newExifOff uint32
	var exifEntries []ifdEntry
	var exifNext uint32
	if origExifOff >= 8 && origExifOff+2 <= len(tiff) {
		cntE := int(bo.Uint16(tiff[origExifOff : origExifOff+2]))
		exifEnd := origExifOff + 2 + cntE*12 + 4
		if exifEnd <= len(tiff) && cntE <= 0xFF00 {
			exifNext = bo.Uint32(tiff[exifEnd-4 : exifEnd])
			for i := 0; i < cntE; i++ {
				eOff := origExifOff + 2 + i*12
				tag := bo.Uint16(tiff[eOff : eOff+2])
				if tag == 0x9003 {
					continue
				}
				var e ifdEntry
				e.tag = tag
				copy(e.raw[:], tiff[eOff:eOff+12])
				exifEntries = append(exifEntries, e)
			}
		}
	}
	if edit.DateTimeOriginal != "" {
		exifEntries = append(exifEntries, makeASCIIEntry(0x9003, edit.DateTimeOriginal))
	}
	if len(exifEntries) > 0 {
		sort.Slice(exifEntries, func(i, j int) bool { return exifEntries[i].tag < exifEntries[j].tag })
		alignEven()
		newExifOff = uint32(len(out))
		var u16 [2]byte
		bo.PutUint16(u16[:], uint16(len(exifEntries)))
		out = append(out, u16[:]...)
		for _, e := range exifEntries {
			out = append(out, e.raw[:]...)
		}
		var u32 [4]byte
		bo.PutUint32(u32[:], exifNext)
		out = append(out, u32[:]...)
	}

	if edit.Description != "" {
		ifd0Entries = append(ifd0Entries, makeASCIIEntry(0x010E, edit.Description))
	}
	if edit.Artist != "" {
		ifd0Entries = append(ifd0Entries, makeASCIIEntry(0x013B, edit.Artist))
	}
	if edit.Copyright != "" {
		ifd0Entries = append(ifd0Entries, makeASCIIEntry(0x8298, edit.Copyright))
	}
	if newExifOff > 0 {
		var ptr ifdEntry
		ptr.tag = 0x8769
		bo.PutUint16(ptr.raw[0:2], 0x8769)
		bo.PutUint16(ptr.raw[2:4], 4) // LONG
		bo.PutUint32(ptr.raw[4:8], 1)
		bo.PutUint32(ptr.raw[8:12], newExifOff)
		ifd0Entries = append(ifd0Entries, ptr)
	}

	if len(ifd0Entries) == 0 && !standaloneTIFF {
		return nil, nil
	}

	sort.Slice(ifd0Entries, func(i, j int) bool { return ifd0Entries[i].tag < ifd0Entries[j].tag })
	alignEven()
	newIFD0Off := uint32(len(out))
	bo.PutUint32(out[4:8], newIFD0Off)
	var u16 [2]byte
	bo.PutUint16(u16[:], uint16(len(ifd0Entries)))
	out = append(out, u16[:]...)
	for _, e := range ifd0Entries {
		out = append(out, e.raw[:]...)
	}
	var u32 [4]byte
	bo.PutUint32(u32[:], ifd0Next)
	out = append(out, u32[:]...)
	return out, nil
}

func updateJPEGEditableEXIF(data []byte, edit EditableEXIF) ([]byte, error) {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return nil, fmt.Errorf("exif edit: invalid JPEG header")
	}
	pos := 2
	exifSegStart := -1
	exifSegEnd := -1
	exifTIFFStart := -1
	insertPos := 2

	for pos+4 <= len(data) {
		if data[pos] != 0xFF {
			break
		}
		segStart := pos
		for pos < len(data) && data[pos] == 0xFF {
			pos++
		}
		if pos >= len(data) {
			break
		}
		marker := data[pos]
		pos++
		if marker == 0xD9 || marker == 0xDA {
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
		payloadStart := pos + 2
		segEnd := pos + segLen
		if marker == 0xE0 && insertPos == 2 {
			insertPos = segEnd
		}
		if marker == 0xE1 && segEnd-payloadStart > 14 && bytes.Equal(data[payloadStart:payloadStart+6], []byte("Exif\x00\x00")) {
			exifSegStart = segStart
			exifSegEnd = segEnd
			exifTIFFStart = payloadStart + 6
			break
		}
		pos = segEnd
	}

	var origTIFF []byte
	if exifTIFFStart > 0 {
		origTIFF = data[exifTIFFStart:exifSegEnd]
	}
	newTIFF, err := patchTIFFEditableEXIF(origTIFF, edit, false)
	if err != nil {
		return nil, err
	}
	// If appending exceeded JPEG APP1 64KB limit, compact original EXIF first and re-apply edit.
	if len(newTIFF)+8 > 65535 && len(origTIFF) > 0 {
		if compact := extractCompactTIFFEXIF(bytes.NewReader(origTIFF), int64(len(origTIFF))); len(compact) > 0 {
			if rebuilt, rerr := patchTIFFEditableEXIF(compact, edit, false); rerr == nil && len(rebuilt)+8 <= 65535 {
				newTIFF = rebuilt
			}
		}
	}
	if len(newTIFF)+8 > 65535 {
		return nil, fmt.Errorf("exif edit: resulting JPEG EXIF exceeds 64KB APP1 limit (%d bytes)", len(newTIFF))
	}

	var out bytes.Buffer
	out.Grow(len(data) + len(newTIFF) + 16)
	writeAPP1 := func() {
		if len(newTIFF) == 0 {
			return
		}
		segLen := uint16(2 + 6 + len(newTIFF))
		out.Write([]byte{0xFF, 0xE1, byte(segLen >> 8), byte(segLen)})
		out.WriteString("Exif\x00\x00")
		out.Write(newTIFF)
	}
	if exifSegStart >= 0 {
		out.Write(data[:exifSegStart])
		writeAPP1()
		out.Write(data[exifSegEnd:])
	} else {
		out.Write(data[:insertPos])
		writeAPP1()
		out.Write(data[insertPos:])
	}
	return out.Bytes(), nil
}

func updatePNGEditableEXIF(data []byte, edit EditableEXIF) ([]byte, error) {
	if len(data) < 33 || !bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return nil, fmt.Errorf("exif edit: invalid PNG signature")
	}
	pos := 8
	exifStart, exifEnd := -1, -1
	var origEXIF []byte
	insertPos := -1
	for pos+12 <= len(data) {
		chunkLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		chunkType := string(data[pos+4 : pos+8])
		next := pos + 12 + chunkLen
		if chunkLen < 0 || next > len(data) || next <= pos {
			return nil, fmt.Errorf("exif edit: corrupted PNG chunk at %d", pos)
		}
		if chunkType == "IHDR" && insertPos < 0 {
			insertPos = next
		}
		if chunkType == "IDAT" && insertPos < 0 {
			insertPos = pos
		}
		if chunkType == "eXIf" && exifStart < 0 {
			exifStart = pos
			exifEnd = next
			origEXIF = data[pos+8 : pos+8+chunkLen]
		}
		pos = next
		if chunkType == "IEND" {
			break
		}
	}
	if insertPos < 0 {
		return nil, fmt.Errorf("exif edit: missing PNG IHDR")
	}
	newEXIF, err := patchTIFFEditableEXIF(origEXIF, edit, false)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.Grow(len(data) + len(newEXIF) + 16)
	if exifStart >= 0 {
		out.Write(data[:exifStart])
		if len(newEXIF) > 0 {
			writePNGChunk(&out, "eXIf", newEXIF)
		}
		out.Write(data[exifEnd:])
	} else {
		out.Write(data[:insertPos])
		if len(newEXIF) > 0 {
			writePNGChunk(&out, "eXIf", newEXIF)
		}
		out.Write(data[insertPos:])
	}
	return out.Bytes(), nil
}

func updateWebPEditableEXIF(data []byte, edit EditableEXIF) ([]byte, error) {
	if len(data) < 20 || !bytes.Equal(data[:4], []byte("RIFF")) || !bytes.Equal(data[8:12], []byte("WEBP")) {
		return nil, fmt.Errorf("exif edit: invalid WebP header")
	}
	type chunk struct {
		fourCC string
		data   []byte
	}
	var (
		wMinus1, hMinus1 uint32
		flags            byte
		imageChunks      []chunk
		iccChunk         []byte
		origEXIF         []byte
		xmpChunk         []byte
	)

	fourCC := string(data[12:16])
	switch fourCC {
	case "VP8L":
		sz := int(binary.LittleEndian.Uint32(data[16:20]))
		if sz < 5 || 20+sz > len(data) || data[20] != 0x2F {
			return nil, fmt.Errorf("exif edit: invalid VP8L chunk")
		}
		vp8l := data[20 : 20+sz]
		b := binary.LittleEndian.Uint32(vp8l[1:5])
		wMinus1 = b & 0x3FFF
		hMinus1 = (b >> 14) & 0x3FFF
		if (b>>28)&1 != 0 {
			flags |= 1 << 4
		}
		imageChunks = append(imageChunks, chunk{"VP8L", vp8l})
	case "VP8 ":
		sz := int(binary.LittleEndian.Uint32(data[16:20]))
		if sz < 10 || 20+sz > len(data) || data[23] != 0x9D || data[24] != 0x01 || data[25] != 0x2A {
			return nil, fmt.Errorf("exif edit: invalid VP8 chunk")
		}
		vp8 := data[20 : 20+sz]
		w := uint32(vp8[6]) | uint32(vp8[7]&0x3F)<<8
		h := uint32(vp8[8]) | uint32(vp8[9]&0x3F)<<8
		if w == 0 || h == 0 {
			return nil, fmt.Errorf("exif edit: invalid VP8 dimensions")
		}
		wMinus1 = w - 1
		hMinus1 = h - 1
		imageChunks = append(imageChunks, chunk{"VP8 ", vp8})
	case "VP8X":
		sz := int(binary.LittleEndian.Uint32(data[16:20]))
		if sz != 10 || 20+sz > len(data) {
			return nil, fmt.Errorf("exif edit: invalid VP8X chunk")
		}
		vp8x := data[20:30]
		flags = vp8x[0] & (1<<1 | 1<<4)
		wMinus1 = uint32(vp8x[4]) | uint32(vp8x[5])<<8 | uint32(vp8x[6])<<16
		hMinus1 = uint32(vp8x[7]) | uint32(vp8x[8])<<8 | uint32(vp8x[9])<<16
		pos := 30
		for pos+8 <= len(data) {
			cc := string(data[pos : pos+4])
			csz := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
			pos += 8
			if csz < 0 || pos+csz > len(data) {
				return nil, fmt.Errorf("exif edit: truncated WebP chunk %q", cc)
			}
			payload := data[pos : pos+csz]
			pos += csz
			if csz&1 == 1 && pos < len(data) {
				pos++
			}
			switch cc {
			case "ICCP":
				iccChunk = payload
			case "EXIF":
				p := payload
				if bytes.HasPrefix(p, []byte("Exif\x00\x00")) {
					p = p[6:]
				}
				origEXIF = p
			case "XMP ":
				xmpChunk = payload
			case "ALPH":
				flags |= 1 << 4
				imageChunks = append(imageChunks, chunk{cc, payload})
			default:
				imageChunks = append(imageChunks, chunk{cc, payload})
			}
		}
	default:
		return nil, fmt.Errorf("exif edit: unsupported WebP chunk %q", fourCC)
	}

	newEXIF, err := patchTIFFEditableEXIF(origEXIF, edit, false)
	if err != nil {
		return nil, err
	}
	if len(newEXIF) == 0 && fourCC != "VP8X" {
		return bytes.Clone(data), nil
	}

	if len(iccChunk) > 0 {
		flags |= 1 << 5
	}
	if len(newEXIF) > 0 {
		flags |= 1 << 3
	}
	if len(xmpChunk) > 0 {
		flags |= 1 << 2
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
	if len(iccChunk) > 0 {
		writeChunk("ICCP", iccChunk)
	}
	for _, ch := range imageChunks {
		writeChunk(ch.fourCC, ch.data)
	}
	if len(newEXIF) > 0 {
		writeChunk("EXIF", newEXIF)
	}
	if len(xmpChunk) > 0 {
		writeChunk("XMP ", xmpChunk)
	}

	var out bytes.Buffer
	out.Grow(12 + body.Len())
	out.WriteString("RIFF")
	var u32 [4]byte
	binary.LittleEndian.PutUint32(u32[:], uint32(4+body.Len()))
	out.Write(u32[:])
	out.WriteString("WEBP")
	out.Write(body.Bytes())
	return out.Bytes(), nil
}
