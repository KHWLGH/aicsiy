package decoder

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"io"
	"sort"
	"time"

	"aicsiy/internal/radiance"

	"codeberg.org/rabenauge/picsetgo/formats/ico"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/tiff"
)

// HasPages reports whether this asset contains multiple static pages/frames (e.g. multi-page TIFF or multi-size ICO).
func (a *Asset) HasPages() bool {
	if a == nil {
		return false
	}
	a.mu.RLock()
	ok := a.PageCount > 1 && a.loadPage != nil
	a.mu.RUnlock()
	return ok
}

// LoadPage decodes and returns page idx (0..PageCount-1) of a multi-page asset cleanly.
func (a *Asset) LoadPage(idx int) (*Asset, error) {
	if a == nil {
		return nil, fmt.Errorf("asset is not multi-page")
	}
	a.mu.RLock()
	fn := a.loadPage
	cnt := a.PageCount
	a.mu.RUnlock()
	if fn == nil {
		return nil, fmt.Errorf("asset is not multi-page")
	}
	if idx < 0 || idx >= cnt {
		return nil, fmt.Errorf("page index %d out of range [0..%d)", idx, cnt)
	}
	page, err := fn(idx)
	if page != nil {
		page.SourceModified = a.SourceModified
	}
	return page, err
}

// listTIFFIFDOffsets walks the IFD chain in a classic 32-bit TIFF file and returns every page's IFD offset.
func listTIFFIFDOffsets(data []byte) ([]uint32, binary.ByteOrder) {
	if len(data) < 8 {
		return nil, nil
	}
	var bo binary.ByteOrder
	switch {
	case data[0] == 'I' && data[1] == 'I' && data[2] == 0x2A && data[3] == 0x00:
		bo = binary.LittleEndian
	case data[0] == 'M' && data[1] == 'M' && data[2] == 0x00 && data[3] == 0x2A:
		bo = binary.BigEndian
	default:
		return nil, nil
	}
	var offsets []uint32
	seen := make(map[uint32]bool, 8)
	off := bo.Uint32(data[4:8])
	for off >= 8 && int(off)+2 <= len(data) && !seen[off] && len(offsets) < 256 {
		seen[off] = true
		offsets = append(offsets, off)
		cnt := int(bo.Uint16(data[off : off+2]))
		nextPos := int(off) + 2 + cnt*12
		if nextPos+4 > len(data) {
			break
		}
		off = bo.Uint32(data[nextPos : nextPos+4])
	}
	return offsets, bo
}

// patchedTIFFReader provides a zero-copy io.ReadSeeker/io.ReaderAt view over a multi-page TIFF
// buffer with bytes [4:8] patched to point directly at a target page's IFD offset (zero 100MB clone!).
type patchedTIFFReader struct {
	data  []byte
	hdr4  [4]byte
	pos   int64
}

func newPatchedTIFFReader(data []byte, bo binary.ByteOrder, ifdOff uint32) *patchedTIFFReader {
	r := &patchedTIFFReader{data: data}
	bo.PutUint32(r.hdr4[:], ifdOff)
	return r
}

func (r *patchedTIFFReader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, fmt.Errorf("tiff: negative offset")
	}
	if off >= int64(len(r.data)) {
		return 0, io.EOF
	}
	n := copy(p, r.data[off:])
	for i := 0; i < n; i++ {
		abs := off + int64(i)
		if abs >= 4 && abs < 8 {
			p[i] = r.hdr4[abs-4]
		}
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (r *patchedTIFFReader) Read(p []byte) (int, error) {
	n, err := r.ReadAt(p, r.pos)
	r.pos += int64(n)
	return n, err
}

func (r *patchedTIFFReader) Seek(offset int64, whence int) (int64, error) {
	var next int64
	switch whence {
	case io.SeekStart:
		next = offset
	case io.SeekCurrent:
		next = r.pos + offset
	case io.SeekEnd:
		next = int64(len(r.data)) + offset
	default:
		return 0, fmt.Errorf("tiff: invalid whence")
	}
	if next < 0 {
		return 0, fmt.Errorf("tiff: negative seek")
	}
	r.pos = next
	return next, nil
}

// readTIFFIFDMetadata reads EXIF Orientation (tag 274) and embedded ICC profile (tag 34675)
// directly from the target page IFD without copying the TIFF buffer.
func readTIFFIFDMetadata(data []byte, bo binary.ByteOrder, ifdOff uint32) (orient int, icc []byte) {
	if bo == nil || ifdOff < 8 || int(ifdOff)+2 > len(data) {
		return 1, nil
	}
	orient = 1
	count := int(bo.Uint16(data[ifdOff : ifdOff+2]))
	off := int(ifdOff) + 2
	for i := 0; i < count && off+12 <= len(data); i++ {
		tag := bo.Uint16(data[off : off+2])
		switch tag {
		case 274: // Orientation (SHORT or LONG)
			typ := bo.Uint16(data[off+2 : off+4])
			var v int
			if typ == 4 {
				v = int(bo.Uint32(data[off+8 : off+12]))
			} else if typ == 3 {
				v = int(bo.Uint16(data[off+8 : off+10]))
			}
			if v >= 1 && v <= 8 {
				orient = v
			}
		case 34675: // ICC Profile
			cnt := int(bo.Uint32(data[off+4 : off+8]))
			valOff := int(bo.Uint32(data[off+8 : off+12]))
			if cnt >= 128 && valOff >= 8 && valOff+cnt <= len(data) {
				icc = data[valOff : valOff+cnt]
			}
		}
		off += 12
	}
	return orient, icc
}

func checkTIFFConfigBounds(r io.ReadSeeker) error {
	cfg, err := tiff.DecodeConfig(r)
	_, _ = r.Seek(0, io.SeekStart)
	if err != nil {
		return nil // Let tiff.Decode report format-specific errors or fallbacks.
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxDecodeDim || cfg.Height > maxDecodeDim ||
		uint64(cfg.Width)*uint64(cfg.Height) > maxDecodePixels {
		return fmt.Errorf("image dimensions %dx%d exceed safe decode limit", cfg.Width, cfg.Height)
	}
	return nil
}

// wrapICCForRadiance wraps raw ICC bytes in a minimal WebP ICCP container when per-page TIFF ICC
// differs from IFD0 so radiance.ApplyCMYKICC can parse it cleanly without cloning the TIFF buffer.
func wrapICCForRadiance(icc []byte) []byte {
	if len(icc) < 132 {
		return nil
	}
	pad := len(icc) & 1
	out := make([]byte, 20+len(icc)+pad)
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(12+len(icc)+pad))
	copy(out[8:12], "WEBP")
	copy(out[12:16], "ICCP")
	binary.LittleEndian.PutUint32(out[16:20], uint32(len(icc)))
	copy(out[20:], icc)
	return out
}

func applyCMYKTIFFICC(cmyk *image.CMYK, rawTIFF, pageICC []byte) (*image.RGBA, string) {
	if len(pageICC) >= 132 {
		if converted, cp := radiance.ApplyCMYKICC(cmyk, wrapICCForRadiance(pageICC)); converted != nil {
			return converted, cp
		}
	}
	return radiance.ApplyCMYKICC(cmyk, rawTIFF)
}

// isBigTIFF reports whether data starts with a valid BigTIFF header (magic 0x002B, offset size 8).
func isBigTIFF(data []byte) (binary.ByteOrder, bool) {
	if len(data) < 16 {
		return nil, false
	}
	switch {
	case data[0] == 'I' && data[1] == 'I' && data[2] == 0x2B && data[3] == 0x00:
		if binary.LittleEndian.Uint16(data[4:6]) == 8 && binary.LittleEndian.Uint16(data[6:8]) == 0 {
			return binary.LittleEndian, true
		}
	case data[0] == 'M' && data[1] == 'M' && data[2] == 0x00 && data[3] == 0x2B:
		if binary.BigEndian.Uint16(data[4:6]) == 8 && binary.BigEndian.Uint16(data[6:8]) == 0 {
			return binary.BigEndian, true
		}
	}
	return nil, false
}

// listBigTIFFIFDOffsets walks the 64-bit IFD chain in a BigTIFF (0x002B) file, reading 8-byte
// entry counts, 20-byte IFD entries, and 8-byte next-IFD offsets for every page.
func listBigTIFFIFDOffsets(data []byte) ([]uint64, binary.ByteOrder) {
	bo, ok := isBigTIFF(data)
	if !ok {
		return nil, nil
	}
	size := uint64(len(data))
	var offsets []uint64
	seen := make(map[uint64]bool, 8)
	off := bo.Uint64(data[8:16])
	for off >= 16 && off+8 <= size && !seen[off] && len(offsets) < 256 {
		seen[off] = true
		offsets = append(offsets, off)
		cnt := bo.Uint64(data[off : off+8])
		if cnt > 4096 {
			break
		}
		entriesBytes := cnt * 20
		if off+8+entriesBytes+8 > size {
			break
		}
		nextPos := off + 8 + entriesBytes
		off = bo.Uint64(data[nextPos : nextPos+8])
	}
	return offsets, bo
}

func bigTIFFTypeUnitSize(typ uint16) uint64 {
	switch typ {
	case 1, 2, 6, 7: // BYTE, ASCII, SBYTE, UNDEFINED
		return 1
	case 3, 8: // SHORT, SSHORT
		return 2
	case 4, 9, 11, 13: // LONG, SLONG, FLOAT, IFD
		return 4
	case 5, 10, 12, 16, 17, 18: // RATIONAL, SRATIONAL, DOUBLE, LONG8, SLONG8, IFD8
		return 8
	default:
		return 0
	}
}

// readBigTIFFIFDMetadata reads EXIF Orientation (tag 274) and embedded ICC profile (tag 34675)
// directly from a 20-byte BigTIFF IFD.
func readBigTIFFIFDMetadata(data []byte, bo binary.ByteOrder, ifdOff uint64) (orient int, icc []byte) {
	size := uint64(len(data))
	if bo == nil || ifdOff < 16 || ifdOff+8 > size {
		return 1, nil
	}
	orient = 1
	cnt := bo.Uint64(data[ifdOff : ifdOff+8])
	if cnt > 4096 {
		return 1, nil
	}
	off := ifdOff + 8
	for i := uint64(0); i < cnt && off+20 <= size; i++ {
		tag := bo.Uint16(data[off : off+2])
		typ := bo.Uint16(data[off+2 : off+4])
		valCnt := bo.Uint64(data[off+4 : off+12])
		valField := data[off+12 : off+20]
		switch tag {
		case 274: // Orientation
			var v uint64
			switch typ {
			case 3:
				v = uint64(bo.Uint16(valField[0:2]))
			case 4:
				v = uint64(bo.Uint32(valField[0:4]))
			case 16:
				v = bo.Uint64(valField[0:8])
			}
			if v >= 1 && v <= 8 {
				orient = int(v)
			}
		case 34675: // ICC Profile
			if valCnt >= 128 && valCnt <= 16<<20 {
				valOff := bo.Uint64(valField[0:8])
				if valOff >= 16 && valOff <= size && valCnt <= size-valOff {
					icc = data[valOff : valOff+valCnt]
				}
			}
		}
		off += 20
	}
	return orient, icc
}

func readBigTIFFUintArray(data []byte, bo binary.ByteOrder, typ uint16, count uint64, valField []byte) ([]uint64, bool) {
	unit := bigTIFFTypeUnitSize(typ)
	if unit == 0 || count == 0 || count > 1<<20 {
		return nil, false
	}
	total := count * unit
	var src []byte
	if total <= 8 {
		src = valField[:total]
	} else {
		valOff := bo.Uint64(valField[0:8])
		if valOff < 16 || valOff > uint64(len(data)) || total > uint64(len(data))-valOff {
			return nil, false
		}
		src = data[valOff : valOff+total]
	}
	out := make([]uint64, int(count))
	for i := 0; i < int(count); i++ {
		switch typ {
		case 1:
			out[i] = uint64(src[i])
		case 3:
			out[i] = uint64(bo.Uint16(src[i*2 : i*2+2]))
		case 4, 13:
			out[i] = uint64(bo.Uint32(src[i*4 : i*4+4]))
		case 16, 18:
			out[i] = bo.Uint64(src[i*8 : i*8+8])
		default:
			return nil, false
		}
	}
	return out, true
}

// buildClassicTIFFFromBigTIFFPage materializes a single page from an in-memory BigTIFF (0x002B)
// into a compact, spec-compliant classic 32-bit TIFF (0x002A) buffer containing only that page's
// referenced strips/tiles and translated IFD0 entries, enabling full WIC and golang.org/x/image/tiff
// decoding across all compressions (Uncompressed/LZW/Deflate/PackBits/JPEG) and pixel formats.
func buildClassicTIFFFromBigTIFFPage(data []byte, bo binary.ByteOrder, ifdOff uint64) ([]byte, error) {
	size := uint64(len(data))
	if bo == nil || ifdOff < 16 || ifdOff+8 > size {
		return nil, fmt.Errorf("bigtiff: invalid IFD offset")
	}
	cnt := bo.Uint64(data[ifdOff : ifdOff+8])
	if cnt == 0 || cnt > 4096 || ifdOff+8+cnt*20 > size {
		return nil, fmt.Errorf("bigtiff: invalid IFD entry count %d", cnt)
	}

	type rawEntry struct {
		tag      uint16
		typ      uint16
		count    uint64
		valField [8]byte
	}
	entries := make([]rawEntry, 0, int(cnt))
	var stripOffs, stripCounts, tileOffs, tileCounts []uint64
	off := ifdOff + 8
	for i := uint64(0); i < cnt; i++ {
		e := rawEntry{
			tag:   bo.Uint16(data[off : off+2]),
			typ:   bo.Uint16(data[off+2 : off+4]),
			count: bo.Uint64(data[off+4 : off+12]),
		}
		copy(e.valField[:], data[off+12:off+20])
		off += 20

		switch e.tag {
		case 273: // StripOffsets
			if arr, ok := readBigTIFFUintArray(data, bo, e.typ, e.count, e.valField[:]); ok {
				stripOffs = arr
			}
		case 279: // StripByteCounts
			if arr, ok := readBigTIFFUintArray(data, bo, e.typ, e.count, e.valField[:]); ok {
				stripCounts = arr
			}
		case 324: // TileOffsets
			if arr, ok := readBigTIFFUintArray(data, bo, e.typ, e.count, e.valField[:]); ok {
				tileOffs = arr
			}
		case 325: // TileByteCounts
			if arr, ok := readBigTIFFUintArray(data, bo, e.typ, e.count, e.valField[:]); ok {
				tileCounts = arr
			}
		}
		entries = append(entries, e)
	}

	var out bytes.Buffer
	if bo == binary.LittleEndian {
		out.Write([]byte{'I', 'I', 0x2A, 0x00, 0, 0, 0, 0})
	} else {
		out.Write([]byte{'M', 'M', 0x00, 0x2A, 0, 0, 0, 0})
	}

	copyChunks := func(offs, counts []uint64) ([]uint32, []uint32, error) {
		if len(offs) != len(counts) {
			return nil, nil, fmt.Errorf("bigtiff: mismatched offset/count arrays (%d vs %d)", len(offs), len(counts))
		}
		newOffs := make([]uint32, len(offs))
		newCounts := make([]uint32, len(counts))
		var totalCopied uint64
		for i := range offs {
			if offs[i] > size || counts[i] > size-offs[i] {
				return nil, nil, fmt.Errorf("bigtiff: strip/tile %d out of bounds", i)
			}
			totalCopied += counts[i]
			if totalCopied > maxDecodeFileBytes {
				return nil, nil, fmt.Errorf("bigtiff: page payload exceeds safe limit")
			}
			if out.Len()&1 == 1 {
				out.WriteByte(0)
			}
			newOffs[i] = uint32(out.Len())
			newCounts[i] = uint32(counts[i])
			out.Write(data[offs[i] : offs[i]+counts[i]])
		}
		return newOffs, newCounts, nil
	}

	var newStripOffs, newStripCounts, newTileOffs, newTileCounts []uint32
	var err error
	if len(stripOffs) > 0 && len(stripCounts) > 0 {
		newStripOffs, newStripCounts, err = copyChunks(stripOffs, stripCounts)
		if err != nil {
			return nil, err
		}
	}
	if len(tileOffs) > 0 && len(tileCounts) > 0 {
		newTileOffs, newTileCounts, err = copyChunks(tileOffs, tileCounts)
		if err != nil {
			return nil, err
		}
	}
	if len(newStripOffs) == 0 && len(newTileOffs) == 0 {
		return nil, fmt.Errorf("bigtiff: page missing strip or tile data")
	}

	type classicEntry struct {
		tag   uint16
		typ   uint16
		count uint32
		val   []byte
	}
	cEntries := make([]classicEntry, 0, len(entries))

	packU32Slice := func(arr []uint32) []byte {
		b := make([]byte, len(arr)*4)
		for i, v := range arr {
			bo.PutUint32(b[i*4:i*4+4], v)
		}
		return b
	}

	for _, e := range entries {
		switch e.tag {
		case 273:
			if len(newStripOffs) > 0 {
				cEntries = append(cEntries, classicEntry{tag: 273, typ: 4, count: uint32(len(newStripOffs)), val: packU32Slice(newStripOffs)})
			}
			continue
		case 279:
			if len(newStripCounts) > 0 {
				cEntries = append(cEntries, classicEntry{tag: 279, typ: 4, count: uint32(len(newStripCounts)), val: packU32Slice(newStripCounts)})
			}
			continue
		case 324:
			if len(newTileOffs) > 0 {
				cEntries = append(cEntries, classicEntry{tag: 324, typ: 4, count: uint32(len(newTileOffs)), val: packU32Slice(newTileOffs)})
			}
			continue
		case 325:
			if len(newTileCounts) > 0 {
				cEntries = append(cEntries, classicEntry{tag: 325, typ: 4, count: uint32(len(newTileCounts)), val: packU32Slice(newTileCounts)})
			}
			continue
		case 330, 34665, 34853, 40965: // SubIFDs / ExifIFD / GPSIFD / InteropIFD file-relative pointers
			continue
		}

		unit := bigTIFFTypeUnitSize(e.typ)
		if unit == 0 || e.count == 0 || e.count > 16<<20 {
			continue
		}
		total := e.count * unit
		if total > 16<<20 {
			continue
		}
		var rawVal []byte
		if total <= 8 {
			rawVal = e.valField[:total]
		} else {
			valOff := bo.Uint64(e.valField[0:8])
			if valOff < 16 || valOff > size || total > size-valOff {
				continue
			}
			rawVal = data[valOff : valOff+total]
		}

		switch e.typ {
		case 16: // LONG8 -> LONG (4)
			b := make([]byte, int(e.count)*4)
			okFit := true
			for k := 0; k < int(e.count); k++ {
				v := bo.Uint64(rawVal[k*8 : k*8+8])
				if v > 0xFFFFFFFF {
					okFit = false
					break
				}
				bo.PutUint32(b[k*4:k*4+4], uint32(v))
			}
			if okFit {
				cEntries = append(cEntries, classicEntry{tag: e.tag, typ: 4, count: uint32(e.count), val: b})
			}
		case 17: // SLONG8 -> SLONG (9)
			b := make([]byte, int(e.count)*4)
			okFit := true
			for k := 0; k < int(e.count); k++ {
				v := int64(bo.Uint64(rawVal[k*8 : k*8+8]))
				if v < -0x80000000 || v > 0x7FFFFFFF {
					okFit = false
					break
				}
				bo.PutUint32(b[k*4:k*4+4], uint32(int32(v)))
			}
			if okFit {
				cEntries = append(cEntries, classicEntry{tag: e.tag, typ: 9, count: uint32(e.count), val: b})
			}
		case 18: // IFD8 -> skip
			continue
		default:
			cEntries = append(cEntries, classicEntry{tag: e.tag, typ: e.typ, count: uint32(e.count), val: bytes.Clone(rawVal)})
		}
	}

	sort.Slice(cEntries, func(i, j int) bool { return cEntries[i].tag < cEntries[j].tag })

	// Emit out-of-line tag values (>4 bytes) first so their uint32 offsets are known.
	valOffs := make([]uint32, len(cEntries))
	for i, ce := range cEntries {
		if len(ce.val) > 4 {
			if out.Len()&1 == 1 {
				out.WriteByte(0)
			}
			valOffs[i] = uint32(out.Len())
			out.Write(ce.val)
		}
	}
	if out.Len()&1 == 1 {
		out.WriteByte(0)
	}
	newIFDOff := uint32(out.Len())
	var u16 [2]byte
	var u32 [4]byte
	bo.PutUint16(u16[:], uint16(len(cEntries)))
	out.Write(u16[:])
	for i, ce := range cEntries {
		var raw [12]byte
		bo.PutUint16(raw[0:2], ce.tag)
		bo.PutUint16(raw[2:4], ce.typ)
		bo.PutUint32(raw[4:8], ce.count)
		if len(ce.val) <= 4 {
			copy(raw[8:12], ce.val)
		} else {
			bo.PutUint32(raw[8:12], valOffs[i])
		}
		out.Write(raw[:])
	}
	bo.PutUint32(u32[:], 0)
	out.Write(u32[:])

	res := out.Bytes()
	bo.PutUint32(res[4:8], newIFDOff)
	return res, nil
}

// tiffPageCountQuick returns the number of IFD pages in either a classic TIFF or BigTIFF buffer.
func tiffPageCountQuick(data []byte) int {
	if bigOffs, _ := listBigTIFFIFDOffsets(data); len(bigOffs) > 0 {
		return len(bigOffs)
	}
	if offs, _ := listTIFFIFDOffsets(data); len(offs) > 0 {
		return len(offs)
	}
	return 1
}

// decodeTIFFFitProxy decodes a large single-page SDR TIFF/BigTIFF (>4.5MP) directly scaled to
// <=maxSide for low-memory neighbor prefetch. Multi-page, HDR float, CMYK-ICC, small, and
// extreme-aspect TIFFs return (nil, nil) so callers use full Decode.
func decodeTIFFFitProxy(path string, data []byte, fileSize int64, modTime time.Time, maxSide int) (*Asset, error) {
	if tiffPageCountQuick(data) > 1 {
		return nil, nil
	}
	workData := data
	pageOrient := 1
	var pageICC []byte
	if bigOffs, bo := listBigTIFFIFDOffsets(data); len(bigOffs) > 0 {
		pageOrient, pageICC = readBigTIFFIFDMetadata(data, bo, bigOffs[0])
		classic, err := buildClassicTIFFFromBigTIFFPage(data, bo, bigOffs[0])
		if err != nil {
			return nil, nil
		}
		workData = classic
	} else if offs, bo := listTIFFIFDOffsets(data); len(offs) > 0 {
		pageOrient, pageICC = readTIFFIFDMetadata(data, bo, offs[0])
	} else {
		pageOrient = readEXIFOrientation(data)
		pageICC = radiance.ExtractICC(data)
	}
	if radiance.ColorManagementEnabled() && len(pageICC) >= 40 && string(pageICC[16:20]) == "CMYK" {
		return nil, nil
	}

	// Fast Windows native WIC path (IWICBitmapScaler Fant + fused orientation).
	if nativeRGBA, hasAlpha, channels, origW, origH, oriented := decodeFastNativeFitProxyOriented(workData, FormatTIFF, pageOrient, maxSide); nativeRGBA != nil {
		colorProf := radiance.ApplyICCBytes(nativeRGBA, pageICC)
		rgba := nativeRGBA
		if pageOrient > 1 && !oriented {
			rgba = orientToRGBA(nativeRGBA, pageOrient)
			if pageOrient >= 5 {
				origW, origH = origH, origW
			}
		}
		return buildFitProxyAsset(path, FormatTIFF, "TIFF", fileSize, modTime, origW, origH, 8, hasAlpha, channels, colorProf, rgba), nil
	}

	// Pure-Go cross-platform fallback for large single-page SDR TIFF/BigTIFF.
	cfg, err := tiff.DecodeConfig(bytes.NewReader(workData))
	if err != nil {
		return nil, nil
	}
	if _, _, ok := fitProxyDims(cfg.Width, cfg.Height, maxSide); !ok {
		return nil, nil
	}
	img, err := tiff.Decode(bytes.NewReader(workData))
	if err != nil || img == nil {
		return nil, nil
	}
	if _, isHDR := img.(*radiance.Image); isHDR {
		return nil, nil
	}
	if _, isCMYK := img.(*image.CMYK); isCMYK {
		return nil, nil
	}
	b := img.Bounds()
	origW, origH := b.Dx(), b.Dy()
	bitDepth, hasAlpha, channels := inspectImageChannels(img, FormatTIFF)
	scaled := MakePreview(img, maxSide)
	img = nil
	if scaled == nil {
		return nil, nil
	}
	var rgba *image.RGBA
	if pageOrient > 1 {
		rgba = orientToRGBA(scaled, pageOrient)
		if pageOrient >= 5 {
			origW, origH = origH, origW
		}
	} else {
		rgba = premulOwnedNRGBAToRGBA(scaled)
	}
	colorProf := radiance.ApplyICCBytes(rgba, pageICC)
	return buildFitProxyAsset(path, FormatTIFF, "TIFF", fileSize, modTime, origW, origH, bitDepth, hasAlpha, channels, colorProf, rgba), nil
}

func decodeTIFFPage(path string, data []byte, size int64, page int) (*Asset, error) {
	if bigOffs, bigBO := listBigTIFFIFDOffsets(data); len(bigOffs) > 0 && bigBO != nil {
		pageCount := len(bigOffs)
		if page < 0 || page >= pageCount {
			page = 0
		}
		pageOrient, pageICC := readBigTIFFIFDMetadata(data, bigBO, bigOffs[page])
		classicPage, err := buildClassicTIFFFromBigTIFFPage(data, bigBO, bigOffs[page])
		if err != nil {
			return nil, fmt.Errorf("bigtiff page %d: %w", page, err)
		}
		asset, err := decodeTIFFPage(path, classicPage, size, 0)
		if err != nil {
			return nil, err
		}
		_, _ = pageOrient, pageICC // already preserved inside classicPage IFD0 tags 274 and 34675
		asset.FormatLabel = "BigTIFF"
		asset.PageIndex = page
		asset.PageCount = pageCount
		if pageCount > 1 {
			rawCopy := data
			asset.pageRawBytes = int64(len(rawCopy))
			asset.loadPage = func(p int) (*Asset, error) {
				return decodeTIFFPage(path, rawCopy, size, p)
			}
		}
		return asset, nil
	}

	offsets, bo := listTIFFIFDOffsets(data)
	pageCount := max(len(offsets), 1)
	if page < 0 || page >= pageCount {
		page = 0
	}

	var pageOrient int = 1
	var pageICC []byte
	if len(offsets) > 0 && bo != nil {
		pageOrient, pageICC = readTIFFIFDMetadata(data, bo, offsets[page])
	} else {
		pageOrient = readEXIFOrientation(data)
		pageICC = radiance.ExtractICC(data)
	}

	skipWICForCMYK := radiance.ColorManagementEnabled() && len(pageICC) >= 40 && string(pageICC[16:20]) == "CMYK"

	buildFromWIC := func() *Asset {
		o := pageOrient
		nativeRGBA, hasAlpha, channels, wicPages, origW, origH, oriented := decodeFastNativePageRGBAOriented(data, page, o)
		if nativeRGBA == nil {
			return nil
		}
		if wicPages > pageCount {
			pageCount = wicPages
		}
		colorProf := radiance.ApplyICCBytes(nativeRGBA, pageICC)
		rgba := nativeRGBA
		if o > 1 && !oriented {
			rgba = orientToRGBA(nativeRGBA, o)
			if o >= 5 {
				origW, origH = origH, origW
			}
		}
		overview, fullRaster, w, h, oversized := attachTiledDisplayRGBA(rgba, origW, origH)
		bmp := ui.NewBitmap(overview)
		a := &Asset{
			Path:         path,
			Format:       FormatTIFF,
			FormatLabel:  "TIFF",
			FileSize:     size,
			Width:        w,
			Height:       h,
			OrigWidth:    origW,
			OrigHeight:   origH,
			Oversized:    oversized,
			BitDepth:     8,
			HasAlpha:     hasAlpha,
			Channels:     channels,
			ColorProfile: colorProf,
			Bitmap:       bmp,
			base:         overview,
			fullRaster:   fullRaster,
		}
		if oversized && fullRaster == nil {
			bw, bh := bmp.Size()
			a.Warnings = append(a.Warnings, fmt.Sprintf("GPU %dx%d", bw, bh))
		}
		return a
	}

	var rdr io.ReadSeeker = bytes.NewReader(data)
	if len(offsets) > 1 && page > 0 && bo != nil {
		rdr = newPatchedTIFFReader(data, bo, offsets[page])
	}
	if err := checkTIFFConfigBounds(rdr); err != nil {
		return nil, err
	}

	var asset *Asset
	if !skipWICForCMYK {
		asset = buildFromWIC()
	}
	if asset == nil {
		img, err := tiff.Decode(rdr)
		if err != nil {
			// Pure-Go x/image/tiff does not support Photometric=5 (CMYK); try raw WIC 32bppCMYK
			// so embedded 4D CMYK ICC profiles are applied accurately instead of failing.
			if cmyk, wicPages := decodeFastNativePageCMYK(data, page); cmyk != nil {
				if wicPages > pageCount {
					pageCount = wicPages
				}
				img = cmyk
				err = nil
			}
		}
		if err != nil {
			// Try 16-bit integer / 32-bit float multi-page TIFF fallback via WIC.
			if hiImg, wicPages := decodeFastNativePageHighDepth(data, page); hiImg != nil {
				if wicPages > pageCount {
					pageCount = wicPages
				}
				img = hiImg
				err = nil
			}
		}
		if err != nil {
			// If we skipped WIC for CMYK ICC and pure-Go tiff.Decode doesn't support the compression, fall back to WIC.
			if skipWICForCMYK {
				asset = buildFromWIC()
			}
			if asset == nil {
				return nil, err
			}
		} else if _, isHDR := img.(*radiance.Image); isHDR {
			if pageOrient > 1 {
				img = orientImage(img, pageOrient)
			}
			asset = buildAssetFromImage(path, FormatTIFF, "TIFF", size, img, false, true, data, pageICC, 0, 0)
		} else {
			o := pageOrient
			var rgba *image.RGBA
			var colorProf string
			if cmyk, isCMYK := img.(*image.CMYK); isCMYK {
				if converted, cp := applyCMYKTIFFICC(cmyk, data, pageICC); converted != nil {
					rgba = converted
					colorProf = cp
					if o > 1 {
						rgba = orientToRGBA(rgba, o)
					}
				}
			} else if is16BitSDRImage(img) {
				rgba, colorProf = convert16BitSDRForDisplay(img, FormatTIFF, data, pageICC, 0, 0, o)
			}
			if rgba == nil {
				rgba = orientToRGBA(img, o)
				colorProf = radiance.ApplyICCBytes(rgba, pageICC)
			}
			origW, origH := rgba.Rect.Dx(), rgba.Rect.Dy()
			overview, fullRaster, w, h, oversized := attachTiledDisplayRGBA(rgba, origW, origH)
			bitDepth, hasAlpha, channels := inspectImageChannels(img, FormatTIFF)
			bmp := ui.NewBitmap(overview)
			asset = &Asset{
				Path:         path,
				Format:       FormatTIFF,
				FormatLabel:  "TIFF",
				FileSize:     size,
				Width:        w,
				Height:       h,
				OrigWidth:    origW,
				OrigHeight:   origH,
				Oversized:    oversized,
				BitDepth:     bitDepth,
				HasAlpha:     hasAlpha,
				Channels:     channels,
				ColorProfile: colorProf,
				Bitmap:       bmp,
				base:         overview,
				fullRaster:   fullRaster,
			}
			if oversized && fullRaster == nil {
				bw, bh := bmp.Size()
				asset.Warnings = append(asset.Warnings, fmt.Sprintf("GPU %dx%d", bw, bh))
			}
		}
	}

	if asset.Preview == nil {
		previewSrc := asset.PrepareDisplayLevels()
		asset.Preview = MakePreview(previewSrc, PreviewMaxSide)
		asset.Thumb = MakePreview(asset.Preview, 128)
	}
	asset.PageIndex = page
	asset.PageCount = pageCount
	if pageCount > 1 {
		rawCopy := data
		asset.pageRawBytes = int64(len(rawCopy))
		asset.loadPage = func(p int) (*Asset, error) {
			return decodeTIFFPage(path, rawCopy, size, p)
		}
	}
	return asset, nil
}

type icoDirEntry struct {
	w, h   int
	bpp    int
	rawDir [16]byte
	payload []byte
}

func parseICOEntries(data []byte) []icoDirEntry {
	if len(data) < 6 || binary.LittleEndian.Uint16(data[0:2]) != 0 {
		return nil
	}
	resType := binary.LittleEndian.Uint16(data[2:4])
	if resType != 1 && resType != 2 { // 1=ICO, 2=CUR
		return nil
	}
	cnt := int(binary.LittleEndian.Uint16(data[4:6]))
	if cnt <= 0 || cnt > 64 || 6+cnt*16 > len(data) {
		return nil
	}
	entries := make([]icoDirEntry, 0, cnt)
	for i := 0; i < cnt; i++ {
		off := 6 + i*16
		w := int(data[off])
		if w == 0 {
			w = 256
		}
		h := int(data[off+1])
		if h == 0 {
			h = 256
		}
		bpp := int(binary.LittleEndian.Uint16(data[off+6 : off+8]))
		if resType == 2 {
			// In CUR files bytes [4:8] store cursor hotspot (X, Y) instead of planes/bpp.
			bpp = 32
		}
		sz := int(binary.LittleEndian.Uint32(data[off+8 : off+12]))
		imgOff := int(binary.LittleEndian.Uint32(data[off+12 : off+16]))
		if sz <= 0 || imgOff < 6+cnt*16 || imgOff+sz > len(data) {
			continue
		}
		var dir [16]byte
		copy(dir[:], data[off:off+16])
		if resType == 2 {
			// Normalize CUR hotspot fields to standard ICO planes=1, bpp=32 so ico.Decode accepts it cleanly.
			binary.LittleEndian.PutUint16(dir[4:6], 1)
			binary.LittleEndian.PutUint16(dir[6:8], 32)
		}
		entries = append(entries, icoDirEntry{
			w:       w,
			h:       h,
			bpp:     bpp,
			rawDir:  dir,
			payload: data[imgOff : imgOff+sz],
		})
	}
	// Sort largest resolution / highest bit depth first so Page 0 is always the crispest icon!
	sort.SliceStable(entries, func(i, j int) bool {
		ai, aj := entries[i].w*entries[i].h, entries[j].w*entries[j].h
		if ai != aj {
			return ai > aj
		}
		return entries[i].bpp > entries[j].bpp
	})
	return entries
}

func buildSingleEntryICO(e icoDirEntry) []byte {
	out := make([]byte, 6+16+len(e.payload))
	binary.LittleEndian.PutUint16(out[0:2], 0)
	binary.LittleEndian.PutUint16(out[2:4], 1)
	binary.LittleEndian.PutUint16(out[4:6], 1)
	copy(out[6:22], e.rawDir[:])
	binary.LittleEndian.PutUint32(out[6+8:6+12], uint32(len(e.payload)))
	binary.LittleEndian.PutUint32(out[6+12:6+16], 22)
	copy(out[22:], e.payload)
	return out
}

func decodeICOBytes(data []byte) (image.Image, error) {
	if entries := parseICOEntries(data); len(entries) > 0 {
		if img, err := ico.Decode(bytes.NewReader(buildSingleEntryICO(entries[0]))); err == nil {
			return unwrapPicsetImage(img), nil
		}
	}
	img, err := ico.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return unwrapPicsetImage(img), nil
}

func decodeICOPage(path string, data []byte, size int64, page int) (*Asset, error) {
	label := "ICO"
	if len(data) >= 4 && binary.LittleEndian.Uint16(data[2:4]) == 2 {
		label = "CUR"
	}
	entries := parseICOEntries(data)
	if len(entries) == 0 {
		img, err := ico.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		return assetFromOwnedImageColorManaged(path, FormatICO, label, size, unwrapPicsetImage(img), nil, nil, 0, 0), nil
	}
	if page < 0 || page >= len(entries) {
		page = 0
	}
	single := buildSingleEntryICO(entries[page])
	img, err := ico.Decode(bytes.NewReader(single))
	if err != nil {
		// Fallback to default multi-icon decode
		img, err = ico.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
	}
	asset := assetFromOwnedImageColorManaged(path, FormatICO, label, size, unwrapPicsetImage(img), nil, nil, 0, 0)
	asset.PageIndex = page
	if len(entries) > 1 {
		asset.PageCount = len(entries)
		rawCopy := data
		asset.pageRawBytes = int64(len(rawCopy))
		asset.loadPage = func(p int) (*Asset, error) {
			return decodeICOPage(path, rawCopy, size, p)
		}
	}
	return asset, nil
}
