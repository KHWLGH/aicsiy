package imgmeta

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const readSeekerBufSize = 32 * 1024

var readSeekerBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, readSeekerBufSize)
		return &b
	},
}

// bufferedReadSeeker caches a 32 KiB sliding window over unbuffered io.ReadSeeker streams
// (such as *os.File) so small JPEG marker reads, TIFF IFD tag/rational seeks, and ISO-BMFF
// box walks collapse from 20-60 OS syscalls down to 1-2 with zero heap churn.
type bufferedReadSeeker struct {
	r             io.ReadSeeker
	buf           []byte
	bufPtr        *[]byte
	bufStart      int64
	bufLen        int
	pos           int64
	fileSize      int64
	underlyingPos int64
	posValid      bool
}

func wrapBufferedReadSeeker(r io.ReadSeeker, fileSize int64) (io.ReadSeeker, func()) {
	switch r.(type) {
	case *bytes.Reader, *bufferedReadSeeker:
		return r, func() {}
	}
	bp := readSeekerBufPool.Get().(*[]byte)
	br := &bufferedReadSeeker{
		r:        r,
		buf:      *bp,
		bufPtr:   bp,
		fileSize: fileSize,
	}
	return br, func() {
		if br.bufPtr != nil {
			readSeekerBufPool.Put(br.bufPtr)
			br.bufPtr = nil
			br.buf = nil
		}
	}
}

func (b *bufferedReadSeeker) Seek(offset int64, whence int) (int64, error) {
	var target int64
	switch whence {
	case io.SeekStart:
		target = offset
	case io.SeekCurrent:
		target = b.pos + offset
	case io.SeekEnd:
		if b.fileSize <= 0 {
			end, err := b.r.Seek(0, io.SeekEnd)
			if err != nil {
				return 0, err
			}
			b.fileSize = end
			b.underlyingPos = end
			b.posValid = true
		}
		target = b.fileSize + offset
	default:
		return 0, errors.New("imgmeta: invalid whence")
	}
	if target < 0 {
		return 0, errors.New("imgmeta: negative seek position")
	}
	b.pos = target
	return b.pos, nil
}

func (b *bufferedReadSeeker) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	// Fast path: serve from buffered window with zero syscalls.
	if b.bufLen > 0 && b.pos >= b.bufStart && b.pos < b.bufStart+int64(b.bufLen) {
		off := int(b.pos - b.bufStart)
		n := copy(p, b.buf[off:b.bufLen])
		b.pos += int64(n)
		return n, nil
	}
	// Large read larger than buffer window: read directly into caller slice.
	if len(p) >= len(b.buf) {
		if !b.posValid || b.underlyingPos != b.pos {
			if _, err := b.r.Seek(b.pos, io.SeekStart); err != nil {
				b.posValid = false
				return 0, err
			}
			b.underlyingPos = b.pos
			b.posValid = true
		}
		n, err := b.r.Read(p)
		b.pos += int64(n)
		b.underlyingPos += int64(n)
		return n, err
	}
	// Refill 32 KiB sliding window starting at b.pos in a single Read syscall.
	if !b.posValid || b.underlyingPos != b.pos {
		if _, err := b.r.Seek(b.pos, io.SeekStart); err != nil {
			b.posValid = false
			return 0, err
		}
		b.underlyingPos = b.pos
		b.posValid = true
	}
	n, err := b.r.Read(b.buf)
	b.bufStart = b.pos
	b.bufLen = n
	b.underlyingPos += int64(n)
	if n > 0 {
		copied := copy(p, b.buf[:n])
		b.pos += int64(copied)
		return copied, nil
	}
	return 0, err
}

// ErrNoPreview indicates no embedded JPEG preview stream was found.
var ErrNoPreview = errors.New("no embedded JPEG preview found")

const (
	maxTIFFWindowBytes = 4 * 1024 * 1024
	sofScanFastBytes   = 64 * 1024
	sofScanLimit       = 512 * 1024
	maxJPEGSegments    = 128
	maxContainerChunks = 65536
)

var (
	cr3MetaUUID    = [16]byte{0x85, 0xc0, 0xb6, 0x87, 0x82, 0x0f, 0x11, 0xe0, 0x81, 0x11, 0xf4, 0xce, 0x46, 0x2b, 0x6a, 0x48}
	cr3PreviewUUID = [16]byte{0xea, 0xf4, 0x2b, 0x5e, 0x1c, 0x98, 0x4b, 0x88, 0xb9, 0xfb, 0xb7, 0xdc, 0x40, 0x6e, 0x4d, 0x16}
)

// Fields holds parsed EXIF, TIFF, and GPS metadata fields.
type Fields struct {
	Make               string
	Model              string
	LensMake           string
	LensModel          string
	ISO                uint32
	REI                uint32
	ISOSpeed           uint32 // EXIF 2.3+ tag 0x8833 (supports ISO > 65535)
	FNumber            float64
	ExposureTime       string
	FocalLength        float64
	FocalLength35mm    uint32
	ExposureBias       string
	WhiteBalance       int // -1 = unset, 0 = auto, 1 = manual
	MeteringMode       string
	Software           string
	Artist             string
	Copyright          string
	XResolution        float64
	ResolutionUnit     uint16 // 1 = none, 2 = inches, 3 = cm
	HasGPS             bool
	GPSLat             float64
	GPSLon             float64
	HasGPSAlt          bool
	GPSAlt             float64 // meters (+ above sea level, - below sea level)
	DateTime           time.Time
	OffsetTimeOriginal string // tag 0x9011 (e.g. "+08:00", "-05:00", "Z")
	ColorSpace         uint16
	Orientation        int
}

type previewSpan struct {
	offset uint64
	length uint64
}

// ReadBytes parses EXIF metadata from an in-memory image buffer.
func ReadBytes(data []byte) (Fields, bool) {
	return Read(bytes.NewReader(data), int64(len(data)))
}

// ReadOrientation returns the EXIF orientation (1..8), or 0 when absent.
func ReadOrientation(data []byte) int {
	if len(data) < 4 {
		return 0
	}
	if data[0] == 0xFF && data[1] == 0xD8 {
		if tiffBuf, ok := findJPEGExifPayload(data); ok {
			return parseTIFFOrientationFast(tiffBuf)
		}
		return 0
	}
	if isTIFFMagic(data) || isJXRMagic(data) {
		return parseTIFFOrientationFast(data)
	}
	f, ok := ReadBytes(data)
	if !ok {
		return 0
	}
	return f.Orientation
}

// Read parses EXIF/TIFF/GPS metadata from a seekable stream without loading pixel payloads.
func Read(r io.ReadSeeker, fileSize int64) (Fields, bool) {
	f := Fields{WhiteBalance: -1}
	if fileSize <= 0 {
		if end, err := r.Seek(0, io.SeekEnd); err == nil {
			fileSize = end
		}
	}
	if fileSize < 8 {
		return f, false
	}
	r, releaseBuf := wrapBufferedReadSeeker(r, fileSize)
	defer releaseBuf()
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return f, false
	}
	var magic [16]byte
	n, _ := io.ReadFull(r, magic[:])
	if n < 8 {
		return f, false
	}

	switch {
	case magic[0] == 0xFF && magic[1] == 0xD8:
		tiffBuf, ok := readJPEGExifReader(r, fileSize)
		if !ok {
			return f, false
		}
		ok = parseTIFFMetadata(&f, bytes.NewReader(tiffBuf), int64(len(tiffBuf)))
		return f, ok

	case n >= 16 && string(magic[:16]) == "FUJIFILMCCD-RAW ":
		if _, err := r.Seek(0x54, io.SeekStart); err != nil {
			return f, false
		}
		var offLen [8]byte
		if _, err := io.ReadFull(r, offLen[:]); err != nil {
			return f, false
		}
		off := int64(binary.BigEndian.Uint32(offLen[0:4]))
		ln := int64(binary.BigEndian.Uint32(offLen[4:8]))
		if off <= 0 || ln < 16 || off+ln > fileSize {
			return f, false
		}
		sr := io.NewSectionReader(readerAtFromSeeker{r}, off, ln)
		tiffBuf, ok := readJPEGExifReader(sr, ln)
		if !ok {
			return f, false
		}
		ok = parseTIFFMetadata(&f, bytes.NewReader(tiffBuf), int64(len(tiffBuf)))
		return f, ok

	case isTIFFMagic(magic[:n]) || isJXRMagic(magic[:n]):
		ok := parseTIFFMetadata(&f, r, fileSize)
		return f, ok

	case string(magic[:4]) == "8BPS":
		tiffBuf, ok := readPSDExifReader(r, fileSize)
		if !ok {
			return f, false
		}
		ok = parseTIFFMetadata(&f, bytes.NewReader(tiffBuf), int64(len(tiffBuf)))
		return f, ok

	case string(magic[:8]) == "\x89PNG\r\n\x1a\n":
		tiffBuf, ok := readPNGExifReader(r, fileSize)
		if !ok {
			return f, false
		}
		ok = parseTIFFMetadata(&f, bytes.NewReader(tiffBuf), int64(len(tiffBuf)))
		return f, ok

	case n >= 12 && string(magic[0:4]) == "RIFF" && string(magic[8:12]) == "WEBP":
		tiffBuf, ok := readWebPExifReader(r, fileSize)
		if !ok {
			return f, false
		}
		ok = parseTIFFMetadata(&f, bytes.NewReader(tiffBuf), int64(len(tiffBuf)))
		return f, ok

	case n >= 12 && string(magic[4:8]) == "ftyp":
		brand := string(magic[8:12])
		if brand == "crx " {
			ok := parseCR3Metadata(&f, r, fileSize)
			return f, ok
		}
		tiffBuf, ok := readISOBMFFExifReader(r, fileSize)
		if !ok {
			return f, false
		}
		ok = parseTIFFMetadata(&f, bytes.NewReader(tiffBuf), int64(len(tiffBuf)))
		return f, ok

	case n >= 12 && bytes.Equal(magic[:12], []byte{0x00, 0x00, 0x00, 0x0C, 'J', 'X', 'L', ' ', 0x0D, 0x0A, 0x87, 0x0A}):
		tiffBuf, ok := readJXLExifReader(r, fileSize)
		if !ok {
			return f, false
		}
		ok = parseTIFFMetadata(&f, bytes.NewReader(tiffBuf), int64(len(tiffBuf)))
		return f, ok
	}

	return f, false
}

// readJXLExifReader walks top-level ISO BMFF boxes in a JPEG XL container to locate an 'Exif' box.
func readJXLExifReader(r io.ReadSeeker, fileSize int64) ([]byte, bool) {
	pos := int64(0)
	var hdr [8]byte
	for boxes := 0; boxes < maxContainerChunks && pos+8 <= fileSize; boxes++ {
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			return nil, false
		}
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return nil, false
		}
		boxSz := int64(binary.BigEndian.Uint32(hdr[0:4]))
		boxTyp := string(hdr[4:8])
		hdrLen := int64(8)
		if boxSz == 1 {
			var ext [8]byte
			if _, err := io.ReadFull(r, ext[:]); err != nil {
				return nil, false
			}
			u64 := binary.BigEndian.Uint64(ext[:])
			if u64 > uint64(fileSize-pos) {
				return nil, false
			}
			boxSz = int64(u64)
			hdrLen = 16
		} else if boxSz == 0 {
			boxSz = fileSize - pos
		}
		if boxSz < hdrLen || boxSz > fileSize-pos {
			return nil, false
		}
		payloadSz := boxSz - hdrLen
		if boxTyp == "Exif" && payloadSz >= 12 && payloadSz <= maxTIFFWindowBytes {
			buf := make([]byte, payloadSz)
			if _, err := io.ReadFull(r, buf); err != nil {
				return nil, false
			}
			off := int(binary.BigEndian.Uint32(buf[0:4]))
			tiffStart := 4 + off
			if tiffStart >= 4 && tiffStart+8 <= len(buf) {
				payload := buf[tiffStart:]
				if len(payload) > 6 && string(payload[:6]) == "Exif\x00\x00" {
					payload = payload[6:]
				}
				if isTIFFMagic(payload) {
					return payload, true
				}
			}
			return nil, false
		}
		pos += boxSz
	}
	return nil, false
}

// ExtractEmbeddedThumbReader extracts a fast embedded EXIF IFD1 JPEG thumbnail (when present) and IFD0 orientation.
func ExtractEmbeddedThumbReader(r io.ReadSeeker, fileSize int64) ([]byte, int) {
	if fileSize < 16 {
		return nil, 0
	}
	r, releaseBuf := wrapBufferedReadSeeker(r, fileSize)
	defer releaseBuf()
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, 0
	}
	var magic [16]byte
	n, _ := io.ReadFull(r, magic[:])
	if n < 4 {
		return nil, 0
	}
	if magic[0] == 0xFF && magic[1] == 0xD8 {
		tiffBuf, ok := readJPEGExifReader(r, fileSize)
		if !ok {
			return nil, 0
		}
		orient := parseTIFFOrientationFast(tiffBuf)
		thumb := extractIFD1ThumbBytes(tiffBuf)
		return thumb, orient
	}
	return nil, 0
}

// ExtractRAWPreviewReader extracts the largest renderable embedded JPEG preview from a camera RAW stream
// without reading raw sensor strips into memory unless a full-stream fallback scan is needed.
func ExtractRAWPreviewReader(r io.ReadSeeker, fileSize int64, maxBytes int64) ([]byte, error) {
	if fileSize < 16 {
		return nil, ErrNoPreview
	}
	if maxBytes <= 0 {
		maxBytes = 64 * 1024 * 1024
	}
	r, releaseBuf := wrapBufferedReadSeeker(r, fileSize)
	defer releaseBuf()
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	var magic [16]byte
	if _, err := io.ReadFull(r, magic[:]); err != nil {
		return nil, err
	}

	// 1. Fujifilm RAF ("FUJIFILMCCD-RAW ")
	if string(magic[:16]) == "FUJIFILMCCD-RAW " {
		if b, ok := extractRAFPreviewReader(r, fileSize, maxBytes); ok {
			return b, nil
		}
	}

	// 2. Canon CR3 ("ftypcrx ")
	if string(magic[4:8]) == "ftyp" && string(magic[8:12]) == "crx " {
		if b, ok := extractCR3PreviewReader(r, fileSize, maxBytes); ok {
			return b, nil
		}
	}

	// 3. Standard TIFF-based RAWs (CR2, NEF, ARW, DNG, PEF, RW2, ORF)
	if isTIFFMagic(magic[:]) {
		if b, ok := extractTIFFPreviewReader(r, fileSize, maxBytes); ok {
			return b, nil
		}
	}

	return nil, ErrNoPreview
}

type readerAtFromSeeker struct {
	rs io.ReadSeeker
}

func (ra readerAtFromSeeker) ReadAt(p []byte, off int64) (int, error) {
	if _, err := ra.rs.Seek(off, io.SeekStart); err != nil {
		return 0, err
	}
	return io.ReadFull(ra.rs, p)
}

func isJXRMagic(b []byte) bool {
	return len(b) >= 4 && b[0] == 'I' && b[1] == 'I' && b[2] == 0xBC && b[3] == 0x01
}

// readPSDExifReader locates EXIF Data 1 (8BIM resource ID 1058 / 0x0422) inside a PSD/PSB stream
// without reading composite image planes.
func readPSDExifReader(r io.ReadSeeker, fileSize int64) ([]byte, bool) {
	if fileSize < 34 {
		return nil, false
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, false
	}
	var hdr [26]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, false
	}
	if string(hdr[0:4]) != "8BPS" {
		return nil, false
	}
	ver := binary.BigEndian.Uint16(hdr[4:6])
	if ver != 1 && ver != 2 {
		return nil, false
	}
	var u32 [4]byte
	if _, err := io.ReadFull(r, u32[:]); err != nil {
		return nil, false
	}
	colorLen := int64(binary.BigEndian.Uint32(u32[:]))
	resPos := int64(30) + colorLen
	if colorLen < 0 || resPos+4 > fileSize {
		return nil, false
	}
	if _, err := r.Seek(resPos, io.SeekStart); err != nil {
		return nil, false
	}
	if _, err := io.ReadFull(r, u32[:]); err != nil {
		return nil, false
	}
	resLen := int64(binary.BigEndian.Uint32(u32[:]))
	pos := resPos + 4
	end := min(pos+resLen, fileSize)
	if resLen <= 0 || end <= pos {
		return nil, false
	}
	var blockHdr [7]byte
	for blocks := 0; blocks < maxContainerChunks && pos+12 <= end; blocks++ {
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			return nil, false
		}
		if _, err := io.ReadFull(r, blockHdr[:]); err != nil {
			return nil, false
		}
		if string(blockHdr[0:4]) != "8BIM" {
			return nil, false
		}
		resID := binary.BigEndian.Uint16(blockHdr[4:6])
		nameLen := int64(blockHdr[6])
		nameTotal := 1 + nameLen
		if nameTotal&1 == 1 {
			nameTotal++
		}
		pos += 6 + nameTotal
		if pos+4 > end {
			return nil, false
		}
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			return nil, false
		}
		if _, err := io.ReadFull(r, u32[:]); err != nil {
			return nil, false
		}
		sz := int64(binary.BigEndian.Uint32(u32[:]))
		pos += 4
		if sz < 0 || pos+sz > end {
			return nil, false
		}
		if (resID == 1058 || resID == 1059) && sz >= 8 && sz <= maxTIFFWindowBytes {
			buf := make([]byte, sz)
			if _, err := io.ReadFull(r, buf); err != nil {
				return nil, false
			}
			if len(buf) > 6 && string(buf[:6]) == "Exif\x00\x00" {
				buf = buf[6:]
			}
			if isTIFFMagic(buf) {
				return buf, true
			}
		}
		pos += sz
		if sz&1 == 1 {
			pos++
		}
	}
	return nil, false
}

func isTIFFMagic(b []byte) bool {
	if len(b) < 4 {
		return false
	}
	if b[0] == 'I' && b[1] == 'I' {
		// Standard TIFF (0x002A), Panasonic RW2 (0x0055), Olympus ORF ("IIRO" / "IIRS")
		return (b[2] == 0x2A && b[3] == 0x00) ||
			(b[2] == 0x55 && b[3] == 0x00) ||
			(b[2] == 'R' && (b[3] == 'O' || b[3] == 'S'))
	}
	return b[0] == 'M' && b[1] == 'M' && b[2] == 0x00 && b[3] == 0x2A
}

func tiffByteOrder(b []byte) (binary.ByteOrder, bool) {
	if len(b) < 4 {
		return nil, false
	}
	if b[0] == 'I' && b[1] == 'I' && ((b[2] == 0x2A && b[3] == 0x00) || (b[2] == 0x55 && b[3] == 0x00) || (b[2] == 0xBC && b[3] == 0x01) || (b[2] == 'R' && (b[3] == 'O' || b[3] == 'S'))) {
		return binary.LittleEndian, true
	}
	if b[0] == 'M' && b[1] == 'M' && b[2] == 0x00 && b[3] == 0x2A {
		return binary.BigEndian, true
	}
	return nil, false
}

func findJPEGExifPayload(jpg []byte) ([]byte, bool) {
	for i := 2; i+4 <= len(jpg); {
		if jpg[i] != 0xFF {
			return nil, false
		}
		for i < len(jpg) && jpg[i] == 0xFF {
			i++
		}
		if i+3 > len(jpg) {
			return nil, false
		}
		marker := jpg[i]
		i++
		if marker == 0xDA || marker == 0xD9 {
			return nil, false
		}
		if marker == 0x00 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD8) {
			continue
		}
		size := int(binary.BigEndian.Uint16(jpg[i : i+2]))
		if size < 2 || i+size > len(jpg) {
			return nil, false
		}
		seg := jpg[i+2 : i+size]
		if marker == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return seg[6:], true
		}
		i += size
	}
	return nil, false
}

func readJPEGExifReader(r io.ReadSeeker, fileSize int64) ([]byte, bool) {
	if _, err := r.Seek(2, io.SeekStart); err != nil {
		return nil, false
	}
	var hdr [4]byte
	pos := int64(2)
	for segs := 0; segs < maxJPEGSegments && pos+4 <= fileSize; segs++ {
		if _, err := io.ReadFull(r, hdr[:2]); err != nil {
			return nil, false
		}
		pos += 2
		if hdr[0] != 0xFF {
			return nil, false
		}
		marker := hdr[1]
		for marker == 0xFF && pos < fileSize {
			if _, err := io.ReadFull(r, hdr[1:2]); err != nil {
				return nil, false
			}
			pos++
			marker = hdr[1]
		}
		if marker == 0xDA || marker == 0xD9 {
			return nil, false
		}
		if marker == 0x00 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD8) {
			continue
		}
		if _, err := io.ReadFull(r, hdr[2:4]); err != nil {
			return nil, false
		}
		pos += 2
		segLen := int64(binary.BigEndian.Uint16(hdr[2:4]))
		if segLen < 2 || pos+segLen-2 > fileSize {
			return nil, false
		}
		payloadLen := segLen - 2
		if marker == 0xE1 && payloadLen > 14 && payloadLen <= maxTIFFWindowBytes {
			var sig [6]byte
			if _, err := io.ReadFull(r, sig[:]); err != nil {
				return nil, false
			}
			if string(sig[:]) == "Exif\x00\x00" {
				buf := make([]byte, payloadLen-6)
				if _, err := io.ReadFull(r, buf); err != nil {
					return nil, false
				}
				return buf, true
			}
			pos += payloadLen
			if _, err := r.Seek(pos, io.SeekStart); err != nil {
				return nil, false
			}
			continue
		}
		pos += payloadLen
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			return nil, false
		}
	}
	return nil, false
}

func readPNGExifReader(r io.ReadSeeker, fileSize int64) ([]byte, bool) {
	pos := int64(8)
	var hdr [8]byte
	for chunks := 0; chunks < maxContainerChunks && pos+12 <= fileSize; chunks++ {
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			return nil, false
		}
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return nil, false
		}
		length := int64(binary.BigEndian.Uint32(hdr[0:4]))
		ctype := string(hdr[4:8])
		if length < 0 || pos+12+length > fileSize {
			return nil, false
		}
		if ctype == "eXIf" && length >= 8 && length <= maxTIFFWindowBytes {
			buf := make([]byte, length)
			if _, err := io.ReadFull(r, buf); err != nil {
				return nil, false
			}
			if len(buf) > 6 && string(buf[:6]) == "Exif\x00\x00" {
				buf = buf[6:]
			}
			return buf, true
		}
		if ctype == "IEND" {
			return nil, false
		}
		pos += 12 + length
	}
	return nil, false
}

func readWebPExifReader(r io.ReadSeeker, fileSize int64) ([]byte, bool) {
	pos := int64(12)
	var hdr [8]byte
	for chunks := 0; chunks < maxContainerChunks && pos+8 <= fileSize; chunks++ {
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			return nil, false
		}
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return nil, false
		}
		ctype := string(hdr[0:4])
		length := int64(binary.LittleEndian.Uint32(hdr[4:8]))
		if length < 0 || pos+8+length > fileSize {
			return nil, false
		}
		if ctype == "EXIF" && length >= 8 && length <= maxTIFFWindowBytes {
			buf := make([]byte, length)
			if _, err := io.ReadFull(r, buf); err != nil {
				return nil, false
			}
			if len(buf) > 6 && string(buf[:6]) == "Exif\x00\x00" {
				buf = buf[6:]
			}
			return buf, true
		}
		pad := length & 1
		pos += 8 + length + pad
	}
	return nil, false
}

func parseTIFFOrientationFast(t []byte) int {
	bo, ok := tiffByteOrder(t)
	if !ok || len(t) < 8 {
		return 0
	}
	ifd := int(bo.Uint32(t[4:8]))
	if ifd < 8 || ifd+2 > len(t) {
		return 0
	}
	n := int(bo.Uint16(t[ifd : ifd+2]))
	for e := ifd + 2; e+12 <= len(t) && n > 0; e, n = e+12, n-1 {
		if bo.Uint16(t[e:e+2]) == 0x0112 {
			typ := bo.Uint16(t[e+2 : e+4])
			var o int
			if typ == 3 {
				o = int(bo.Uint16(t[e+8 : e+10]))
			} else if typ == 4 {
				o = int(bo.Uint32(t[e+8 : e+12]))
			}
			if o >= 1 && o <= 8 {
				return o
			}
			return 0
		}
	}
	return 0
}

func extractIFD1ThumbBytes(t []byte) []byte {
	bo, ok := tiffByteOrder(t)
	if !ok || len(t) < 8 {
		return nil
	}
	ifd0 := int(bo.Uint32(t[4:8]))
	if ifd0 < 8 || ifd0+2 > len(t) {
		return nil
	}
	n0 := int(bo.Uint16(t[ifd0 : ifd0+2]))
	nextPos := ifd0 + 2 + n0*12
	if nextPos+4 > len(t) {
		return nil
	}
	ifd1 := int(bo.Uint32(t[nextPos : nextPos+4]))
	if ifd1 < 8 || ifd1+2 > len(t) {
		return nil
	}
	n1 := int(bo.Uint16(t[ifd1 : ifd1+2]))
	var thumbOff, thumbLen uint32
	for e := ifd1 + 2; e+12 <= len(t) && n1 > 0; e, n1 = e+12, n1-1 {
		tag := bo.Uint16(t[e : e+2])
		typ := bo.Uint16(t[e+2 : e+4])
		switch tag {
		case 0x0201:
			thumbOff = readInlineUint(bo, typ, t[e+8:e+12])
		case 0x0202:
			thumbLen = readInlineUint(bo, typ, t[e+8:e+12])
		}
	}
	if thumbOff == 0 || thumbLen < 16 || uint64(thumbOff) > uint64(len(t)) || uint64(thumbLen) > uint64(len(t))-uint64(thumbOff) {
		return nil
	}
	cand := t[thumbOff : thumbOff+thumbLen]
	if !IsRenderableJPEG(cand) {
		return nil
	}
	return bytes.Clone(cand)
}

func readInlineUint(bo binary.ByteOrder, typ uint16, raw []byte) uint32 {
	switch typ {
	case 1, 7:
		return uint32(raw[0])
	case 3:
		return uint32(bo.Uint16(raw[0:2]))
	case 4, 9, 13:
		return bo.Uint32(raw[0:4])
	default:
		return 0
	}
}

// ReducedTIFFDimensions returns IFD0's dimensions when NewSubfileType marks it as a reduced image.
func ReducedTIFFDimensions(data []byte) (int, int) {
	bo, ok := tiffByteOrder(data)
	if !ok || len(data) < 8 {
		return 0, 0
	}
	off := int(bo.Uint32(data[4:8]))
	if off < 8 || off > len(data)-2 {
		return 0, 0
	}
	count := int(bo.Uint16(data[off:]))
	entries := data[off+2:]
	if count > len(entries)/12 {
		return 0, 0
	}
	var reduced bool
	var w, h int
	for i := range count {
		e := entries[i*12:][:12]
		typ := bo.Uint16(e[2:])
		if bo.Uint32(e[4:]) != 1 || (typ != 3 && typ != 4) {
			continue
		}
		v := readInlineUint(bo, typ, e[8:])
		switch bo.Uint16(e) {
		case 254:
			reduced = v&1 != 0
		case 256:
			w = int(v)
		case 257:
			h = int(v)
		}
	}
	if reduced {
		return w, h
	}
	return 0, 0
}

type tiffReader struct {
	r    io.ReadSeeker
	size int64
	bo   binary.ByteOrder
}

func (tr *tiffReader) readBytesAt(off uint64, n int) ([]byte, bool) {
	if n <= 0 || n > maxTIFFWindowBytes || int64(off)+int64(n) > tr.size || int64(off) < 0 {
		return nil, false
	}
	if _, err := tr.r.Seek(int64(off), io.SeekStart); err != nil {
		return nil, false
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(tr.r, buf); err != nil {
		return nil, false
	}
	return buf, true
}

func (tr *tiffReader) readString(typ uint16, count uint32, valBytes []byte) string {
	if count == 0 || count > 4096 {
		return ""
	}
	if typ != 2 && typ != 7 && typ != 1 {
		return ""
	}
	var raw []byte
	if count <= 4 {
		raw = valBytes[:count]
	} else {
		off := tr.bo.Uint32(valBytes)
		var ok bool
		raw, ok = tr.readBytesAt(uint64(off), int(count))
		if !ok {
			return ""
		}
	}
	raw = bytes.TrimRight(raw, "\x00 ")
	if idx := bytes.IndexByte(raw, 0); idx >= 0 {
		raw = raw[:idx]
	}
	return strings.TrimSpace(string(raw))
}

func (tr *tiffReader) readUint32s(typ uint16, count uint32, valBytes []byte) []uint32 {
	if count == 0 || count > 512 {
		return nil
	}
	elemSz := 0
	switch typ {
	case 1:
		elemSz = 1
	case 3:
		elemSz = 2
	case 4, 13:
		elemSz = 4
	default:
		return nil
	}
	total := int(count) * elemSz
	var raw []byte
	if total <= 4 {
		raw = valBytes[:total]
	} else {
		off := tr.bo.Uint32(valBytes)
		var ok bool
		raw, ok = tr.readBytesAt(uint64(off), total)
		if !ok {
			return nil
		}
	}
	out := make([]uint32, count)
	for i := uint32(0); i < count; i++ {
		p := raw[int(i)*elemSz:]
		switch elemSz {
		case 1:
			out[i] = uint32(p[0])
		case 2:
			out[i] = uint32(tr.bo.Uint16(p[:2]))
		case 4:
			out[i] = tr.bo.Uint32(p[:4])
		}
	}
	return out
}

func (tr *tiffReader) readURational(typ uint16, count uint32, valBytes []byte) (uint32, uint32, bool) {
	if typ != 5 || count < 1 {
		return 0, 0, false
	}
	off := tr.bo.Uint32(valBytes)
	raw, ok := tr.readBytesAt(uint64(off), 8)
	if !ok {
		return 0, 0, false
	}
	num := tr.bo.Uint32(raw[0:4])
	den := tr.bo.Uint32(raw[4:8])
	if den == 0 {
		return 0, 0, false
	}
	return num, den, true
}

func (tr *tiffReader) readSRational(typ uint16, count uint32, valBytes []byte) (int32, int32, bool) {
	if (typ != 10 && typ != 5) || count < 1 {
		return 0, 0, false
	}
	off := tr.bo.Uint32(valBytes)
	raw, ok := tr.readBytesAt(uint64(off), 8)
	if !ok {
		return 0, 0, false
	}
	num := int32(tr.bo.Uint32(raw[0:4]))
	den := int32(tr.bo.Uint32(raw[4:8]))
	if den == 0 {
		return 0, 0, false
	}
	if den < 0 {
		num = -num
		den = -den
	}
	return num, den, true
}

func (tr *tiffReader) readGPSCoord(typ uint16, count uint32, valBytes []byte) (float64, bool) {
	if typ != 5 || count < 3 {
		return 0, false
	}
	off := tr.bo.Uint32(valBytes)
	raw, ok := tr.readBytesAt(uint64(off), 24)
	if !ok {
		return 0, false
	}
	var parts [3]float64
	for i := 0; i < 3; i++ {
		num := tr.bo.Uint32(raw[i*8 : i*8+4])
		den := tr.bo.Uint32(raw[i*8+4 : i*8+8])
		if den == 0 {
			if i == 0 {
				return 0, false
			}
			parts[i] = 0
			continue
		}
		parts[i] = float64(num) / float64(den)
	}
	deg := parts[0] + parts[1]/60.0 + parts[2]/3600.0
	if math.IsNaN(deg) || math.IsInf(deg, 0) {
		return 0, false
	}
	return deg, true
}

func parseTIFFMetadata(f *Fields, r io.ReadSeeker, size int64) bool {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return false
	}
	var hdr [8]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return false
	}
	bo, ok := tiffByteOrder(hdr[:])
	if !ok {
		return false
	}
	firstIFD := bo.Uint32(hdr[4:8])
	if firstIFD < 8 || int64(firstIFD) >= size {
		return false
	}
	tr := &tiffReader{r: r, size: size, bo: bo}
	var dateOrig, dateDig, dateIFD0 string
	var offsetOrig, offsetDig, offsetIFD0 string
	var latRef, lonRef string
	var latVal, lonVal, altVal float64
	var altRef uint32
	var hasLat, hasLon, hasAlt bool

	var exifOff, gpsOff uint32
	tr.walkIFD(firstIFD, func(tag, typ uint16, count uint32, val []byte) {
		switch tag {
		case 0x010F:
			f.Make = tr.readString(typ, count, val)
		case 0x0110:
			f.Model = tr.readString(typ, count, val)
		case 0x0112:
			if v := readInlineUint(bo, typ, val); v >= 1 && v <= 8 {
				f.Orientation = int(v)
			}
		case 0x011A:
			if num, den, ok := tr.readURational(typ, count, val); ok {
				f.XResolution = float64(num) / float64(den)
			}
		case 0x0128:
			f.ResolutionUnit = uint16(readInlineUint(bo, typ, val))
		case 0x0131:
			f.Software = tr.readString(typ, count, val)
		case 0x0132:
			dateIFD0 = tr.readString(typ, count, val)
		case 0x013B:
			f.Artist = tr.readString(typ, count, val)
		case 0x8298:
			f.Copyright = tr.readString(typ, count, val)
		case 0x8769:
			exifOff = readInlineUint(bo, typ, val)
		case 0x8825:
			gpsOff = readInlineUint(bo, typ, val)
		}
	})

	if exifOff >= 8 && int64(exifOff) < size {
		tr.walkIFD(exifOff, func(tag, typ uint16, count uint32, val []byte) {
			parseExifTag(f, tr, tag, typ, count, val, &dateOrig, &dateDig, &offsetOrig, &offsetDig, &offsetIFD0)
		})
	}

	if gpsOff >= 8 && int64(gpsOff) < size {
		tr.walkIFD(gpsOff, func(tag, typ uint16, count uint32, val []byte) {
			parseGPSTag(tr, tag, typ, count, val, &latRef, &lonRef, &latVal, &lonVal, &hasLat, &hasLon, &altRef, &altVal, &hasAlt)
		})
	}

	finalizeMetadata(f, dateOrig, dateDig, dateIFD0, offsetOrig, offsetDig, offsetIFD0, latRef, lonRef, latVal, lonVal, hasLat, hasLon, altRef, altVal, hasAlt)
	return true
}

func parseExifTag(f *Fields, tr *tiffReader, tag, typ uint16, count uint32, val []byte, dateOrig, dateDig, offsetOrig, offsetDig, offsetIFD0 *string) {
	switch tag {
	case 0x829A: // ExposureTime
		if num, den, ok := tr.readURational(typ, count, val); ok && num > 0 {
			f.ExposureTime = formatShutterRational(num, den)
		}
	case 0x829D: // FNumber
		if num, den, ok := tr.readURational(typ, count, val); ok && num > 0 {
			f.FNumber = float64(num) / float64(den)
		}
	case 0x8827: // ISOSpeedRatings
		if vs := tr.readUint32s(typ, count, val); len(vs) > 0 && vs[0] > 0 {
			f.ISO = vs[0]
		}
	case 0x8832: // RecommendedExposureIndex
		if v := readInlineUint(tr.bo, typ, val); v > 0 {
			f.REI = v
		}
	case 0x8833: // ISOSpeed (EXIF 2.3+, supports ISO > 65535)
		if v := readInlineUint(tr.bo, typ, val); v > 0 {
			f.ISOSpeed = v
		}
	case 0x9003: // DateTimeOriginal
		*dateOrig = tr.readString(typ, count, val)
	case 0x9004: // DateTimeDigitized
		*dateDig = tr.readString(typ, count, val)
	case 0x9010: // OffsetTime
		*offsetIFD0 = tr.readString(typ, count, val)
	case 0x9011: // OffsetTimeOriginal
		*offsetOrig = tr.readString(typ, count, val)
	case 0x9012: // OffsetTimeDigitized
		*offsetDig = tr.readString(typ, count, val)
	case 0x9204: // ExposureBiasValue
		if num, den, ok := tr.readSRational(typ, count, val); ok {
			f.ExposureBias = formatExposureBias(num, den)
		}
	case 0x9207: // MeteringMode
		f.MeteringMode = formatMeteringMode(uint16(readInlineUint(tr.bo, typ, val)))
	case 0x920A: // FocalLength
		if num, den, ok := tr.readURational(typ, count, val); ok && num > 0 {
			f.FocalLength = float64(num) / float64(den)
		}
	case 0xA001: // ColorSpace
		f.ColorSpace = uint16(readInlineUint(tr.bo, typ, val))
	case 0xA403: // WhiteBalance
		f.WhiteBalance = int(readInlineUint(tr.bo, typ, val))
	case 0xA405: // FocalLengthIn35mmFilm
		f.FocalLength35mm = readInlineUint(tr.bo, typ, val)
	case 0xA433: // LensMake
		f.LensMake = tr.readString(typ, count, val)
	case 0xA434: // LensModel
		f.LensModel = tr.readString(typ, count, val)
	}
}

func parseGPSTag(tr *tiffReader, tag, typ uint16, count uint32, val []byte, latRef, lonRef *string, latVal, lonVal *float64, hasLat, hasLon *bool, altRef *uint32, altVal *float64, hasAlt *bool) {
	switch tag {
	case 0x0001:
		*latRef = strings.ToUpper(tr.readString(typ, count, val))
	case 0x0002:
		if v, ok := tr.readGPSCoord(typ, count, val); ok {
			*latVal = v
			*hasLat = true
		}
	case 0x0003:
		*lonRef = strings.ToUpper(tr.readString(typ, count, val))
	case 0x0004:
		if v, ok := tr.readGPSCoord(typ, count, val); ok {
			*lonVal = v
			*hasLon = true
		}
	case 0x0005: // GPSAltitudeRef (0 = above sea level, 1 = below sea level)
		*altRef = readInlineUint(tr.bo, typ, val)
	case 0x0006: // GPSAltitude (URational meters)
		if num, den, ok := tr.readURational(typ, count, val); ok {
			v := float64(num) / float64(den)
			if !math.IsNaN(v) && !math.IsInf(v, 0) {
				*altVal = v
				*hasAlt = true
			}
		}
	}
}

func parseEXIFOffsetSeconds(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	if s == "Z" || s == "z" {
		return 0, true
	}
	if len(s) != 6 || (s[0] != '+' && s[0] != '-') || s[3] != ':' {
		return 0, false
	}
	hh, err1 := strconv.Atoi(s[1:3])
	mm, err2 := strconv.Atoi(s[4:6])
	if err1 != nil || err2 != nil || hh < 0 || hh > 14 || mm < 0 || mm > 59 {
		return 0, false
	}
	sec := hh*3600 + mm*60
	if s[0] == '-' {
		sec = -sec
	}
	return sec, true
}

func finalizeMetadata(f *Fields, dateOrig, dateDig, dateIFD0, offsetOrig, offsetDig, offsetIFD0, latRef, lonRef string, latVal, lonVal float64, hasLat, hasLon bool, altRef uint32, altVal float64, hasAlt bool) {
	if f.ISOSpeed > 0 && (f.ISO == 0 || (f.ISO == 65535 && f.ISOSpeed > 65535)) {
		f.ISO = f.ISOSpeed
	}
	chosenOff := ""
	for _, o := range []string{offsetOrig, offsetDig, offsetIFD0} {
		o = strings.TrimSpace(o)
		if _, ok := parseEXIFOffsetSeconds(o); ok {
			chosenOff = o
			break
		}
	}
	f.OffsetTimeOriginal = chosenOff
	for _, s := range []string{dateOrig, dateDig, dateIFD0} {
		if dt, ok := parseEXIFTime(s); ok {
			if sec, hasOff := parseEXIFOffsetSeconds(chosenOff); hasOff {
				loc := time.FixedZone(chosenOff, sec)
				dt = time.Date(dt.Year(), dt.Month(), dt.Day(), dt.Hour(), dt.Minute(), dt.Second(), 0, loc)
			}
			f.DateTime = dt
			break
		}
	}
	if hasLat && hasLon && (latVal != 0 || lonVal != 0) {
		if strings.HasPrefix(latRef, "S") {
			latVal = -math.Abs(latVal)
		}
		if strings.HasPrefix(lonRef, "W") {
			lonVal = -math.Abs(lonVal)
		}
		f.HasGPS = true
		f.GPSLat = latVal
		f.GPSLon = lonVal
	}
	if hasAlt {
		if altRef == 1 {
			altVal = -math.Abs(altVal)
		}
		f.HasGPSAlt = true
		f.GPSAlt = altVal
	}
}

func (tr *tiffReader) walkIFD(offset uint32, visit func(tag, typ uint16, count uint32, val []byte)) uint32 {
	cntBuf, ok := tr.readBytesAt(uint64(offset), 2)
	if !ok {
		return 0
	}
	n := int(tr.bo.Uint16(cntBuf))
	if n <= 0 || n > 1024 {
		return 0
	}
	tableLen := n*12 + 4
	if int64(offset)+2+int64(tableLen) > tr.size {
		tableLen = n * 12
	}
	entries, ok := tr.readBytesAt(uint64(offset)+2, tableLen)
	if !ok {
		return 0
	}
	for i := 0; i < n; i++ {
		e := entries[i*12 : i*12+12]
		tag := tr.bo.Uint16(e[0:2])
		typ := tr.bo.Uint16(e[2:4])
		cnt := tr.bo.Uint32(e[4:8])
		visit(tag, typ, cnt, e[8:12])
	}
	if len(entries) >= n*12+4 {
		return tr.bo.Uint32(entries[n*12 : n*12+4])
	}
	return 0
}

func formatShutterRational(num, den uint32) string {
	if den == 0 || num == 0 {
		return ""
	}
	g := gcdU32(num, den)
	num /= g
	den /= g
	if den == 1 {
		return strconv.FormatUint(uint64(num), 10)
	}
	sec := float64(num) / float64(den)
	if sec >= 1.0 {
		rounded := math.Round(sec*10) / 10
		if math.Abs(rounded-math.Round(rounded)) < 0.01 {
			return fmt.Sprintf("%.0f", math.Round(rounded))
		}
		return fmt.Sprintf("%.1f", rounded)
	}
	if num == 1 {
		return fmt.Sprintf("1/%d", den)
	}
	recip := math.Round(1.0 / sec)
	if recip >= 2 && math.Abs(1.0/recip-sec)/sec < 0.03 {
		return fmt.Sprintf("1/%.0f", recip)
	}
	return fmt.Sprintf("%.2f", sec)
}

func formatExposureBias(num, den int32) string {
	if den == 0 {
		return ""
	}
	if num == 0 {
		return "0"
	}
	v := float64(num) / float64(den)
	rounded := math.Round(v*10) / 10
	if math.Abs(rounded) < 0.01 {
		return "0"
	}
	sign := ""
	if rounded > 0 {
		sign = "+"
	}
	if math.Abs(rounded-math.Round(rounded)) < 0.01 {
		return fmt.Sprintf("%s%.0f", sign, math.Round(rounded))
	}
	return fmt.Sprintf("%s%.1f", sign, rounded)
}

func formatMeteringMode(v uint16) string {
	switch v {
	case 1:
		return "Average"
	case 2:
		return "Center-weighted average"
	case 3:
		return "Spot"
	case 4:
		return "Multi-spot"
	case 5:
		return "Multi-segment"
	case 6:
		return "Partial"
	case 255:
		return "Other"
	default:
		return ""
	}
}

func parseEXIFTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 19 || strings.HasPrefix(s, "0000:00:00") {
		return time.Time{}, false
	}
	core := s[:19]
	for _, layout := range []string{"2006:01:02 15:04:05", "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, core); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func gcdU32(a, b uint32) uint32 {
	for b != 0 {
		a, b = b, a%b
	}
	if a == 0 {
		return 1
	}
	return a
}

// --- ISO-BMFF (CR3, HEIC, AVIF) Metadata & Preview ---

type bmffBox struct {
	typ   string
	start int64 // start of box payload (after 8/16-byte header)
	end   int64 // end of box
}

func nextBMFFBox(r io.ReadSeeker, pos, limit int64) (bmffBox, bool) {
	if pos+8 > limit {
		return bmffBox{}, false
	}
	if _, err := r.Seek(pos, io.SeekStart); err != nil {
		return bmffBox{}, false
	}
	var hdr [16]byte
	if _, err := io.ReadFull(r, hdr[:8]); err != nil {
		return bmffBox{}, false
	}
	sz32 := binary.BigEndian.Uint32(hdr[0:4])
	typ := string(hdr[4:8])
	hdrLen := int64(8)
	var total int64
	switch sz32 {
	case 0:
		total = limit - pos
	case 1:
		if pos+16 > limit {
			return bmffBox{}, false
		}
		if _, err := io.ReadFull(r, hdr[8:16]); err != nil {
			return bmffBox{}, false
		}
		u64 := binary.BigEndian.Uint64(hdr[8:16])
		if u64 < 16 || u64 > uint64(limit-pos) {
			return bmffBox{}, false
		}
		total = int64(u64)
		hdrLen = 16
	default:
		if sz32 < 8 {
			return bmffBox{}, false
		}
		total = int64(sz32)
	}
	end := pos + total
	if end > limit || end <= pos {
		return bmffBox{}, false
	}
	return bmffBox{typ: typ, start: pos + hdrLen, end: end}, true
}

func parseCR3Metadata(f *Fields, r io.ReadSeeker, fileSize int64) bool {
	var dateOrig, dateDig, dateIFD0 string
	var offsetOrig, offsetDig, offsetIFD0 string
	var latRef, lonRef string
	var latVal, lonVal, altVal float64
	var altRef uint32
	var hasLat, hasLon, hasAlt bool
	foundAny := false

	for pos := int64(0); pos < fileSize; {
		b, ok := nextBMFFBox(r, pos, fileSize)
		if !ok {
			break
		}
		if b.typ == "moov" {
			for mpos := b.start; mpos < b.end; {
				mb, mok := nextBMFFBox(r, mpos, b.end)
				if !mok {
					break
				}
				if mb.typ == "uuid" && mb.end-mb.start >= 16 {
					var uuid [16]byte
					if _, err := r.Seek(mb.start, io.SeekStart); err == nil {
						_, _ = io.ReadFull(r, uuid[:])
					}
					if uuid == cr3MetaUUID {
						for cpos := mb.start + 16; cpos < mb.end; {
							cb, cok := nextBMFFBox(r, cpos, mb.end)
							if !cok {
								break
							}
							clen := cb.end - cb.start
							if (cb.typ == "CMT1" || cb.typ == "CMT2" || cb.typ == "CMT4") && clen >= 8 && clen <= maxTIFFWindowBytes {
								buf := make([]byte, clen)
								if _, err := r.Seek(cb.start, io.SeekStart); err == nil {
									if _, err := io.ReadFull(r, buf); err == nil {
										if bo, tok := tiffByteOrder(buf); tok {
											ifd := bo.Uint32(buf[4:8])
											tr := &tiffReader{r: bytes.NewReader(buf), size: clen, bo: bo}
											switch cb.typ {
											case "CMT1":
												foundAny = true
												tr.walkIFD(ifd, func(tag, typ uint16, count uint32, val []byte) {
													switch tag {
													case 0x010F:
														f.Make = tr.readString(typ, count, val)
													case 0x0110:
														f.Model = tr.readString(typ, count, val)
													case 0x0112:
														if v := readInlineUint(bo, typ, val); v >= 1 && v <= 8 {
															f.Orientation = int(v)
														}
													case 0x011A:
														if num, den, rok := tr.readURational(typ, count, val); rok {
															f.XResolution = float64(num) / float64(den)
														}
													case 0x0128:
														f.ResolutionUnit = uint16(readInlineUint(bo, typ, val))
													case 0x0131:
														f.Software = tr.readString(typ, count, val)
													case 0x0132:
														dateIFD0 = tr.readString(typ, count, val)
													case 0x013B:
														f.Artist = tr.readString(typ, count, val)
													case 0x8298:
														f.Copyright = tr.readString(typ, count, val)
													}
												})
											case "CMT2":
												foundAny = true
												tr.walkIFD(ifd, func(tag, typ uint16, count uint32, val []byte) {
													parseExifTag(f, tr, tag, typ, count, val, &dateOrig, &dateDig, &offsetOrig, &offsetDig, &offsetIFD0)
												})
											case "CMT4":
												foundAny = true
												tr.walkIFD(ifd, func(tag, typ uint16, count uint32, val []byte) {
													parseGPSTag(tr, tag, typ, count, val, &latRef, &lonRef, &latVal, &lonVal, &hasLat, &hasLon, &altRef, &altVal, &hasAlt)
												})
											}
										}
									}
								}
							}
							cpos = cb.end
						}
					}
				}
				mpos = mb.end
			}
			break
		}
		pos = b.end
	}
	if foundAny {
		finalizeMetadata(f, dateOrig, dateDig, dateIFD0, offsetOrig, offsetDig, offsetIFD0, latRef, lonRef, latVal, lonVal, hasLat, hasLon, altRef, altVal, hasAlt)
	}
	return foundAny
}

// readISOBMFFExifReader locates the "Exif" item inside an ISO-BMFF `meta` box (HEIC / AVIF).
func readISOBMFFExifReader(r io.ReadSeeker, fileSize int64) ([]byte, bool) {
	for pos := int64(0); pos < fileSize; {
		b, ok := nextBMFFBox(r, pos, fileSize)
		if !ok {
			break
		}
		if b.typ == "meta" && b.end-b.start > 4 {
			return parseHEIFMetaExif(r, b.start+4, b.end, fileSize)
		}
		pos = b.end
	}
	return nil, false
}

func parseHEIFMetaExif(r io.ReadSeeker, start, end, fileSize int64) ([]byte, bool) {
	var exifItemID uint32
	var idatStart, idatEnd int64
	var ilocStart, ilocEnd int64

	for pos := start; pos < end; {
		b, ok := nextBMFFBox(r, pos, end)
		if !ok {
			break
		}
		switch b.typ {
		case "iinf":
			exifItemID = findExifItemID(r, b.start, b.end)
		case "iloc":
			ilocStart, ilocEnd = b.start, b.end
		case "idat":
			idatStart, idatEnd = b.start, b.end
		}
		pos = b.end
	}
	if exifItemID == 0 || ilocStart == 0 {
		return nil, false
	}
	itemBytes, ok := readILOCItem(r, ilocStart, ilocEnd, exifItemID, idatStart, idatEnd, fileSize)
	if !ok || len(itemBytes) < 12 {
		return nil, false
	}
	// ISO/IEC 23008-12 Annex A.2.1: 4-byte big-endian exif_tiff_header_offset prefix.
	tiffOff := int(binary.BigEndian.Uint32(itemBytes[0:4]))
	payload := itemBytes[4:]
	if tiffOff >= 0 && tiffOff+8 <= len(payload) {
		cand := payload[tiffOff:]
		if isTIFFMagic(cand) {
			return cand, true
		}
	}
	if len(payload) > 6 && string(payload[:6]) == "Exif\x00\x00" && isTIFFMagic(payload[6:]) {
		return payload[6:], true
	}
	if isTIFFMagic(itemBytes) {
		return itemBytes, true
	}
	return nil, false
}

func findExifItemID(r io.ReadSeeker, start, end int64) uint32 {
	if end-start < 6 {
		return 0
	}
	if _, err := r.Seek(start, io.SeekStart); err != nil {
		return 0
	}
	var hdr [8]byte
	if _, err := io.ReadFull(r, hdr[:6]); err != nil {
		return 0
	}
	ver := hdr[0]
	var count uint32
	entryPos := start + 6
	if ver == 0 {
		count = uint32(binary.BigEndian.Uint16(hdr[4:6]))
	} else {
		if end-start < 8 {
			return 0
		}
		if _, err := io.ReadFull(r, hdr[6:8]); err != nil {
			return 0
		}
		count = binary.BigEndian.Uint32(hdr[4:8])
		entryPos = start + 8
	}
	for i := uint32(0); i < count && i < 1024 && entryPos < end; i++ {
		eb, ok := nextBMFFBox(r, entryPos, end)
		if !ok {
			break
		}
		if eb.typ == "infe" && eb.end-eb.start >= 12 {
			buf := make([]byte, min(int(eb.end-eb.start), 64))
			if _, err := r.Seek(eb.start, io.SeekStart); err == nil {
				if _, err := io.ReadFull(r, buf); err == nil {
					iver := buf[0]
					if iver == 2 && len(buf) >= 12 {
						id := uint32(binary.BigEndian.Uint16(buf[4:6]))
						if string(buf[8:12]) == "Exif" {
							return id
						}
					} else if iver >= 3 && len(buf) >= 14 {
						id := binary.BigEndian.Uint32(buf[4:8])
						if string(buf[10:14]) == "Exif" {
							return id
						}
					}
				}
			}
		}
		entryPos = eb.end
	}
	return 0
}

func readILOCItem(r io.ReadSeeker, start, end int64, targetID uint32, idatStart, idatEnd, fileSize int64) ([]byte, bool) {
	length := end - start
	if length < 8 || length > 256*1024 {
		return nil, false
	}
	buf := make([]byte, length)
	if _, err := r.Seek(start, io.SeekStart); err != nil {
		return nil, false
	}
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, false
	}
	ver := buf[0]
	offsetSize := int(buf[4] >> 4)
	lengthSize := int(buf[4] & 0x0F)
	baseOffsetSize := int(buf[5] >> 4)
	indexSize := 0
	if ver == 1 || ver == 2 {
		indexSize = int(buf[5] & 0x0F)
	}
	pos := 6
	var itemCount uint32
	if ver < 2 {
		if pos+2 > len(buf) {
			return nil, false
		}
		itemCount = uint32(binary.BigEndian.Uint16(buf[pos : pos+2]))
		pos += 2
	} else {
		if pos+4 > len(buf) {
			return nil, false
		}
		itemCount = binary.BigEndian.Uint32(buf[pos : pos+4])
		pos += 4
	}
	readUintN := func(p *int, n int) (uint64, bool) {
		if n == 0 {
			return 0, true
		}
		if n != 4 && n != 8 && n != 2 && n != 1 {
			return 0, false
		}
		if *p+n > len(buf) {
			return 0, false
		}
		var v uint64
		for i := 0; i < n; i++ {
			v = (v << 8) | uint64(buf[*p+i])
		}
		*p += n
		return v, true
	}

	for i := uint32(0); i < itemCount && i < 2048; i++ {
		var id uint32
		if ver < 2 {
			v, ok := readUintN(&pos, 2)
			if !ok {
				return nil, false
			}
			id = uint32(v)
		} else {
			v, ok := readUintN(&pos, 4)
			if !ok {
				return nil, false
			}
			id = uint32(v)
		}
		constructionMethod := 0
		if ver == 1 || ver == 2 {
			v, ok := readUintN(&pos, 2)
			if !ok {
				return nil, false
			}
			constructionMethod = int(v & 0x0F)
		}
		if _, ok := readUintN(&pos, 2); !ok { // data_reference_index
			return nil, false
		}
		baseOff, ok := readUintN(&pos, baseOffsetSize)
		if !ok {
			return nil, false
		}
		extCountU, ok := readUintN(&pos, 2)
		if !ok {
			return nil, false
		}
		extCount := int(extCountU)
		if extCount > 64 {
			return nil, false
		}
		if id != targetID {
			skip := extCount * (indexSize + offsetSize + lengthSize)
			if pos+skip > len(buf) {
				return nil, false
			}
			pos += skip
			continue
		}
		var out bytes.Buffer
		for e := 0; e < extCount; e++ {
			if _, ok := readUintN(&pos, indexSize); !ok {
				return nil, false
			}
			extOff, ok := readUintN(&pos, offsetSize)
			if !ok {
				return nil, false
			}
			extLen, ok := readUintN(&pos, lengthSize)
			if !ok || extLen == 0 || extLen > maxTIFFWindowBytes || int64(out.Len())+int64(extLen) > maxTIFFWindowBytes {
				return nil, false
			}
			var absOff int64
			if constructionMethod == 1 {
				if idatStart == 0 || idatEnd < idatStart {
					return nil, false
				}
				idatLen := uint64(idatEnd - idatStart)
				if baseOff > idatLen || extOff > idatLen-baseOff || extLen > idatLen-baseOff-extOff {
					return nil, false
				}
				absOff = idatStart + int64(baseOff+extOff)
			} else {
				if fileSize < 0 {
					return nil, false
				}
				limit := uint64(fileSize)
				if baseOff > limit || extOff > limit-baseOff || extLen > limit-baseOff-extOff {
					return nil, false
				}
				absOff = int64(baseOff + extOff)
			}
			chunk := make([]byte, extLen)
			if _, err := r.Seek(absOff, io.SeekStart); err != nil {
				return nil, false
			}
			if _, err := io.ReadFull(r, chunk); err != nil {
				return nil, false
			}
			out.Write(chunk)
		}
		return out.Bytes(), out.Len() > 0
	}
	return nil, false
}

// --- RAW Preview Helpers ---

func extractRAFPreviewReader(r io.ReadSeeker, fileSize, maxBytes int64) ([]byte, bool) {
	if fileSize < 0x5C {
		return nil, false
	}
	if _, err := r.Seek(0x54, io.SeekStart); err != nil {
		return nil, false
	}
	var offLen [8]byte
	if _, err := io.ReadFull(r, offLen[:]); err != nil {
		return nil, false
	}
	off := int64(binary.BigEndian.Uint32(offLen[0:4]))
	ln := int64(binary.BigEndian.Uint32(offLen[4:8]))
	if off <= 0 || ln < 4 || ln > maxBytes || off+ln > fileSize {
		return nil, false
	}
	if _, err := r.Seek(off, io.SeekStart); err != nil {
		return nil, false
	}
	buf := make([]byte, ln)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, false
	}
	if buf[0] != 0xFF || buf[1] != 0xD8 {
		return nil, false
	}
	return buf, true
}

func extractCR3PreviewReader(r io.ReadSeeker, fileSize, maxBytes int64) ([]byte, bool) {
	var bestThumb []byte
	for pos := int64(0); pos < fileSize; {
		b, ok := nextBMFFBox(r, pos, fileSize)
		if !ok {
			break
		}
		switch b.typ {
		case "uuid":
			if b.end-b.start >= 16 {
				var uuid [16]byte
				if _, err := r.Seek(b.start, io.SeekStart); err == nil {
					_, _ = io.ReadFull(r, uuid[:])
				}
				if uuid == cr3PreviewUUID {
					if jpg, ok := readCR3PRVWPayload(r, b.start+16, b.end, maxBytes); ok {
						return jpg, true
					}
				}
			}
		case "moov":
			if bestThumb == nil {
				bestThumb = findCR3MoovThumb(r, b.start, b.end, maxBytes)
			}
		}
		pos = b.end
	}
	if len(bestThumb) > 0 {
		return bestThumb, true
	}
	return nil, false
}

func readCR3PRVWPayload(r io.ReadSeeker, start, end, maxBytes int64) ([]byte, bool) {
	for _, skip := range []int64{0, 8} {
		p := start + skip
		if p+24 > end {
			continue
		}
		var hdr [24]byte
		if _, err := r.Seek(p, io.SeekStart); err != nil {
			return nil, false
		}
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return nil, false
		}
		boxSz := int64(binary.BigEndian.Uint32(hdr[0:4]))
		if string(hdr[4:8]) != "PRVW" || boxSz < 24 || p+boxSz > end {
			continue
		}
		jpgSz := int64(binary.BigEndian.Uint32(hdr[20:24]))
		if jpgSz < 4 || jpgSz > maxBytes || p+24+jpgSz > p+boxSz {
			continue
		}
		jpg := make([]byte, jpgSz)
		if _, err := io.ReadFull(r, jpg); err != nil {
			return nil, false
		}
		if jpg[0] == 0xFF && jpg[1] == 0xD8 {
			return jpg, true
		}
	}
	return nil, false
}

func findCR3MoovThumb(r io.ReadSeeker, start, end, maxBytes int64) []byte {
	for pos := start; pos < end; {
		mb, ok := nextBMFFBox(r, pos, end)
		if !ok {
			break
		}
		if mb.typ == "uuid" && mb.end-mb.start >= 16 {
			var uuid [16]byte
			if _, err := r.Seek(mb.start, io.SeekStart); err == nil {
				_, _ = io.ReadFull(r, uuid[:])
			}
			if uuid == cr3MetaUUID {
				for cpos := mb.start + 16; cpos < mb.end; {
					cb, cok := nextBMFFBox(r, cpos, mb.end)
					if !cok {
						break
					}
					if (cb.typ == "THMB" || cb.typ == "thmb") && cb.end-cb.start >= 16 {
						var th [16]byte
						if _, err := r.Seek(cb.start, io.SeekStart); err == nil {
							if _, err := io.ReadFull(r, th[:]); err == nil {
								sz := int64(binary.BigEndian.Uint32(th[8:12]))
								if sz >= 4 && sz <= maxBytes && cb.start+16+sz <= cb.end {
									jpg := make([]byte, sz)
									if _, err := io.ReadFull(r, jpg); err == nil && jpg[0] == 0xFF && jpg[1] == 0xD8 {
										return jpg
									}
								}
							}
						}
					}
					cpos = cb.end
				}
			}
		}
		pos = mb.end
	}
	return nil
}

func extractTIFFPreviewReader(r io.ReadSeeker, fileSize, maxBytes int64) ([]byte, bool) {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, false
	}
	var hdr [8]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, false
	}
	bo, ok := tiffByteOrder(hdr[:])
	if !ok {
		return nil, false
	}
	firstIFD := bo.Uint32(hdr[4:8])
	if firstIFD < 8 || int64(firstIFD) >= fileSize {
		return nil, false
	}
	tr := &tiffReader{r: r, size: fileSize, bo: bo}
	visited := make(map[uint32]bool, 16)
	queue := []uint32{firstIFD}
	var spans []previewSpan

	for len(queue) > 0 && len(visited) < 32 {
		cur := queue[0]
		queue = queue[1:]
		if cur < 8 || int64(cur) >= fileSize || visited[cur] {
			continue
		}
		visited[cur] = true

		var jpegOff, jpegLen uint32
		var stripOffs, stripLens []uint32
		var panasonicJPGOff, panasonicJPGLen uint32

		nextIFD := tr.walkIFD(cur, func(tag, typ uint16, count uint32, val []byte) {
			switch tag {
			case 0x014A: // SubIFDs
				for _, sub := range tr.readUint32s(typ, count, val) {
					if sub >= 8 && !visited[sub] {
						queue = append(queue, sub)
					}
				}
			case 0x0201: // JPEGInterchangeFormat
				jpegOff = readInlineUint(bo, typ, val)
			case 0x0202: // JPEGInterchangeFormatLength
				jpegLen = readInlineUint(bo, typ, val)
			case 0x0111: // StripOffsets
				stripOffs = tr.readUint32s(typ, count, val)
			case 0x0117: // StripByteCounts
				stripLens = tr.readUint32s(typ, count, val)
			case 0x002E: // Panasonic RW2 JpgFromRaw inline tag
				if count > 16 && int64(count) <= maxBytes {
					panasonicJPGOff = bo.Uint32(val)
					panasonicJPGLen = count
				}
			}
		})
		if nextIFD >= 8 && !visited[nextIFD] {
			queue = append(queue, nextIFD)
		}

		if jpegOff > 0 && jpegLen > 0 {
			spans = append(spans, previewSpan{offset: uint64(jpegOff), length: uint64(jpegLen)})
		}
		if panasonicJPGOff > 0 && panasonicJPGLen > 0 {
			spans = append(spans, previewSpan{offset: uint64(panasonicJPGOff), length: uint64(panasonicJPGLen)})
		}
		if len(stripOffs) == 1 && len(stripLens) == 1 && stripOffs[0] > 0 && stripLens[0] > 0 {
			spans = append(spans, previewSpan{offset: uint64(stripOffs[0]), length: uint64(stripLens[0])})
		}
	}

	sort.Slice(spans, func(i, j int) bool { return spans[i].length > spans[j].length })

	var checkBuf []byte
	for _, sp := range spans {
		if sp.length < 4 || int64(sp.length) > maxBytes || int64(sp.offset)+int64(sp.length) > fileSize {
			continue
		}
		win := min(int(sp.length), sofScanFastBytes)
		if cap(checkBuf) < win {
			checkBuf = make([]byte, win)
		} else {
			checkBuf = checkBuf[:win]
		}
		if _, err := r.Seek(int64(sp.offset), io.SeekStart); err != nil {
			continue
		}
		n, err := io.ReadFull(r, checkBuf)
		if n < 4 || (err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF)) {
			continue
		}
		state := inspectJPEGHeader(checkBuf[:n])
		if state == 0 && int(sp.length) > sofScanFastBytes {
			// Large APP1/APP2/MPF headers exceeded 64KB before SOF; expand scan window up to 512KB.
			bigWin := min(int(sp.length), sofScanLimit)
			if cap(checkBuf) < bigWin {
				bigger := make([]byte, bigWin)
				copy(bigger, checkBuf[:n])
				checkBuf = bigger
			} else {
				checkBuf = checkBuf[:bigWin]
			}
			extra, err2 := io.ReadFull(r, checkBuf[n:])
			if err2 == nil || errors.Is(err2, io.ErrUnexpectedEOF) || errors.Is(err2, io.EOF) {
				state = inspectJPEGHeader(checkBuf[:n+extra])
			}
		}
		if state <= 0 {
			continue
		}
		if _, err := r.Seek(int64(sp.offset), io.SeekStart); err != nil {
			continue
		}
		out := make([]byte, sp.length)
		if _, err := io.ReadFull(r, out); err != nil {
			continue
		}
		return out, true
	}
	return nil, false
}

// inspectJPEGHeader scans JPEG segments in buf and returns:
//
//	+1 = confirmed renderable DCT JPEG (SOF0/SOF1/SOF2)
//	-1 = confirmed non-renderable or malformed (e.g. SOF3 lossless RAW, SOS/EOI before SOF, invalid marker)
//	 0 = inconclusive because valid headers extended beyond len(buf)
func inspectJPEGHeader(buf []byte) int {
	if len(buf) < 4 || buf[0] != 0xFF || buf[1] != 0xD8 {
		return -1
	}
	i := 2
	for segs := 0; segs < maxJPEGSegments; segs++ {
		if i+2 > len(buf) {
			return 0
		}
		if buf[i] != 0xFF {
			return -1
		}
		marker := buf[i+1]
		switch {
		case marker == 0xFF:
			i++
			continue
		case marker >= 0xD0 && marker <= 0xD7:
			i += 2
			continue
		}
		switch marker {
		case 0xC0, 0xC1, 0xC2:
			return 1
		case 0xC3, 0xC5, 0xC6, 0xC7, 0xC9, 0xCA, 0xCB, 0xCD, 0xCE, 0xCF, 0xD9, 0xDA:
			return -1
		}
		if i+4 > len(buf) {
			return 0
		}
		segLen := int(buf[i+2])<<8 | int(buf[i+3])
		if segLen < 2 {
			return -1
		}
		i += 2 + segLen
		if i > len(buf) {
			return 0
		}
	}
	return -1
}

// IsRenderableJPEG checks that buf begins with a baseline, extended-sequential, or progressive DCT JPEG
// (SOF0/SOF1/SOF2), rejecting lossless-JPEG raw sensor strips (SOF3) found in DNG/CR2 files.
func IsRenderableJPEG(buf []byte) bool {
	return inspectJPEGHeader(buf) > 0
}
