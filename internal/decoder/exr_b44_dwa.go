package decoder

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
)

// b44ToHalf converts a B44 monotonic unsigned 16-bit sample back to IEEE 754 binary16.
func b44ToHalf(t uint16) uint16 {
	if t&0x8000 != 0 {
		return t & 0x7FFF
	}
	return ^t
}

// b44Unpack3 decodes a 3-byte B44A flat-field 4x4 half-float block (b[2] == 0xFC).
func b44Unpack3(b []byte, s *[16]uint16) {
	v := b44ToHalf(uint16(b[0])<<8 | uint16(b[1]))
	for i := range s {
		s[i] = v
	}
}

// b44Unpack14 decodes a 14-byte B44 4x4 half-float block following OpenEXR ImfB44Compressor::unpack14
// with unsigned masking to guard against malformed shift amounts (CVE-2021-3476 safe).
func b44Unpack14(b []byte, s *[16]uint16) {
	s[0] = uint16(b[0])<<8 | uint16(b[1])
	shift := uint(b[2] >> 2)
	if shift > 15 {
		shift = 15
	}
	bias := uint32(0x20) << shift

	// Column 0: s[0] -> s[4] -> s[8] -> s[12]
	s[4] = uint16(uint32(s[0]) + (((uint32(b[2])<<4)|(uint32(b[3])>>4))&0x3F)<<shift - bias)
	s[8] = uint16(uint32(s[4]) + (((uint32(b[3])<<2)|(uint32(b[4])>>6))&0x3F)<<shift - bias)
	s[12] = uint16(uint32(s[8]) + (uint32(b[4])&0x3F)<<shift - bias)

	// Column 1: s[0..12] -> s[1, 5, 9, 13]
	s[1] = uint16(uint32(s[0]) + (uint32(b[5])>>2)<<shift - bias)
	s[5] = uint16(uint32(s[4]) + (((uint32(b[5])<<4)|(uint32(b[6])>>4))&0x3F)<<shift - bias)
	s[9] = uint16(uint32(s[8]) + (((uint32(b[6])<<2)|(uint32(b[7])>>6))&0x3F)<<shift - bias)
	s[13] = uint16(uint32(s[12]) + (uint32(b[7])&0x3F)<<shift - bias)

	// Column 2: s[1..13] -> s[2, 6, 10, 14]
	s[2] = uint16(uint32(s[1]) + (uint32(b[8])>>2)<<shift - bias)
	s[6] = uint16(uint32(s[5]) + (((uint32(b[8])<<4)|(uint32(b[9])>>4))&0x3F)<<shift - bias)
	s[10] = uint16(uint32(s[9]) + (((uint32(b[9])<<2)|(uint32(b[10])>>6))&0x3F)<<shift - bias)
	s[14] = uint16(uint32(s[13]) + (uint32(b[10])&0x3F)<<shift - bias)

	// Column 3: s[2..14] -> s[3, 7, 11, 15]
	s[3] = uint16(uint32(s[2]) + (uint32(b[11])>>2)<<shift - bias)
	s[7] = uint16(uint32(s[6]) + (((uint32(b[11])<<4)|(uint32(b[12])>>4))&0x3F)<<shift - bias)
	s[11] = uint16(uint32(s[10]) + (((uint32(b[12])<<2)|(uint32(b[13])>>6))&0x3F)<<shift - bias)
	s[15] = uint16(uint32(s[14]) + (uint32(b[13])&0x3F)<<shift - bias)

	for i := range s {
		s[i] = b44ToHalf(s[i])
	}
}

// unpackEXRB44 decompresses an OpenEXR B44 or B44A chunk (channel-major 4x4 half-float blocks
// and verbatim FLOAT/UINT channels) into scanline-interleaved little-endian raw bytes.
func unpackEXRB44(src []byte, h *exrHeader, dstX, dstY, w, ht int, expectedBytes int, scratch *exrScratch) ([]byte, error) {
	if expectedBytes == 0 {
		return nil, nil
	}
	if len(src) == expectedBytes {
		return src, nil
	}
	scratch.raw = resizeEXRBuffer(scratch.raw, expectedBytes)
	raw := scratch.raw

	minX := int(h.dataWin.minX) + dstX
	maxX := minX + w - 1
	minY := int(h.dataWin.minY) + dstY
	maxY := minY + ht - 1

	// Precompute per-scanline destination byte offsets for each channel in scanline-interleaved raw.
	nCh := len(h.channels)
	chNX := make([]int, nCh)
	chNY := make([]int, nCh)
	chRowOffs := make([][]int, nCh)
	for ci, ch := range h.channels {
		chNX[ci] = exrSubsampledCount(minX, maxX, ch.xSampling)
		chNY[ci] = exrSubsampledCount(minY, maxY, ch.ySampling)
		chRowOffs[ci] = make([]int, 0, chNY[ci])
	}
	scanOff := 0
	for row := 0; row < ht; row++ {
		absY := minY + row
		for ci, ch := range h.channels {
			if exrMod(absY, ch.ySampling) != 0 {
				continue
			}
			chRowOffs[ci] = append(chRowOffs[ci], scanOff)
			scanOff += chNX[ci] * ch.sampleSize()
		}
	}
	if scanOff != expectedBytes {
		return nil, errors.New("OpenEXR B44 expected byte size mismatch")
	}

	inPos := 0
	var block [16]uint16
	for ci, ch := range h.channels {
		nx, ny := chNX[ci], chNY[ci]
		if nx <= 0 || ny <= 0 {
			continue
		}
		if ch.typ != exrPixelHalf {
			rowBytes := nx * ch.sampleSize()
			need := rowBytes * ny
			if inPos+need > len(src) {
				return nil, errors.New("OpenEXR B44 truncated non-half channel")
			}
			for r := 0; r < ny; r++ {
				dstOff := chRowOffs[ci][r]
				copy(raw[dstOff:dstOff+rowBytes], src[inPos:inPos+rowBytes])
				inPos += rowBytes
			}
			continue
		}

		// HALF channel: 4x4 blocks, row-major in block coordinates.
		for by := 0; by < ny; by += 4 {
			bh := min(4, ny-by)
			for bx := 0; bx < nx; bx += 4 {
				bw := min(4, nx-bx)
				if inPos+3 > len(src) {
					return nil, errors.New("OpenEXR B44 truncated 4x4 block")
				}
				if src[inPos+2] == 0xFC {
					b44Unpack3(src[inPos:inPos+3], &block)
					inPos += 3
				} else {
					if inPos+14 > len(src) {
						return nil, errors.New("OpenEXR B44 truncated 14-byte block")
					}
					b44Unpack14(src[inPos:inPos+14], &block)
					inPos += 14
				}
				for ry := 0; ry < bh; ry++ {
					dstOff := chRowOffs[ci][by+ry] + bx*2
					for rx := 0; rx < bw; rx++ {
						binary.LittleEndian.PutUint16(raw[dstOff+rx*2:], block[ry*4+rx])
					}
				}
			}
		}
	}
	return raw, nil
}

// --- OpenEXR DWAA / DWAB (DreamWorks Animation lossy/lossless DCT+RLE+Zlib) ---

const (
	dwaHeaderFields = 11
	dwaHeaderBytes  = dwaHeaderFields * 8 // 88 bytes

	dwaSchemeUnknown  = 0
	dwaSchemeLossyDCT = 1
	dwaSchemeRLE      = 2

	dwaACStaticHuffman = 0
	dwaACDeflate       = 1
)

var dwaZigZag = [64]uint8{
	0, 1, 8, 16, 9, 2, 3, 10,
	17, 24, 32, 25, 18, 11, 4, 5,
	12, 19, 26, 33, 40, 48, 41, 34,
	27, 20, 13, 6, 7, 14, 21, 28,
	35, 42, 49, 56, 57, 50, 43, 36,
	29, 22, 15, 23, 30, 37, 44, 51,
	58, 59, 52, 45, 38, 31, 39, 46,
	53, 60, 61, 54, 47, 55, 62, 63,
}

type dwaClassifier struct {
	suffix          string
	scheme          int
	cscIdx          int8
	caseInsensitive bool
}

func defaultDWAClassifiers() []dwaClassifier {
	return []dwaClassifier{
		{suffix: "R", scheme: dwaSchemeLossyDCT, cscIdx: 0, caseInsensitive: true},
		{suffix: "G", scheme: dwaSchemeLossyDCT, cscIdx: 1, caseInsensitive: true},
		{suffix: "B", scheme: dwaSchemeLossyDCT, cscIdx: 2, caseInsensitive: true},
		{suffix: "Y", scheme: dwaSchemeLossyDCT, cscIdx: -1, caseInsensitive: true},
		{suffix: "RY", scheme: dwaSchemeLossyDCT, cscIdx: -1, caseInsensitive: true},
		{suffix: "BY", scheme: dwaSchemeLossyDCT, cscIdx: -1, caseInsensitive: true},
		{suffix: "A", scheme: dwaSchemeRLE, cscIdx: -1, caseInsensitive: true},
	}
}

func parseDWAClassifiers(buf []byte) ([]dwaClassifier, error) {
	var out []dwaClassifier
	pos := 0
	for pos < len(buf) {
		nul := bytes.IndexByte(buf[pos:], 0)
		if nul < 0 || pos+nul+3 > len(buf) {
			return nil, errors.New("OpenEXR DWA malformed channel rule table")
		}
		name := string(buf[pos : pos+nul])
		val := buf[pos+nul+1]
		csc := int8(buf[pos+nul+2])
		pos += nul + 3
		if name == "" {
			continue
		}
		scheme := int((val >> 2) & 0x03)
		caseInsens := (val & 0x01) != 0
		out = append(out, dwaClassifier{
			suffix:          name,
			scheme:          scheme,
			cscIdx:          csc,
			caseInsensitive: caseInsens,
		})
	}
	return out, nil
}

func matchDWAClassifier(chName string, rules []dwaClassifier) (scheme int, cscIdx int8) {
	suffix := chName
	if dot := strings.LastIndexByte(chName, '.'); dot >= 0 {
		suffix = chName[dot+1:]
	}
	for _, r := range rules {
		if r.caseInsensitive {
			if strings.EqualFold(suffix, r.suffix) {
				return r.scheme, r.cscIdx
			}
		} else if suffix == r.suffix {
			return r.scheme, r.cscIdx
		}
	}
	return dwaSchemeUnknown, -1
}

// dwaToLinearLUT maps OpenEXR DWA nonlinear half-float bit patterns to linear IEEE binary16 bits
// per OpenEXR dwaLookups.cpp: sign(y) * (|y|^2.2 if |y|<=1 else exp(2.2*(|y|-1))).
var dwaToLinearLUT = sync.OnceValue(func() *[65536]uint16 {
	tbl := new([65536]uint16)
	for i := 0; i < 65536; i++ {
		h := uint16(i)
		expBits := h & 0x7C00
		if expBits == 0x7C00 {
			// NaN / Inf preserved as 0 (DWA spec clamps non-finite)
			tbl[i] = 0
			continue
		}
		if h&0x7FFF == 0 {
			tbl[i] = h
			continue
		}
		v := float64(halfToFloat32(h))
		neg := v < 0
		av := math.Abs(v)
		var lin float64
		if av <= 1.0 {
			lin = math.Pow(av, 2.2)
		} else {
			lin = math.Exp(2.2 * (av - 1.0))
		}
		if neg {
			lin = -lin
		}
		tbl[i] = float32ToHalf(float32(lin))
	}
	return tbl
})

func float32ToHalf(f float32) uint16 {
	bits := math.Float32bits(f)
	sign := uint16((bits >> 16) & 0x8000)
	exp := int((bits>>23)&0xFF) - 127
	mant := bits & 0x7FFFFF
	if exp == 128 {
		if mant != 0 {
			return sign | 0x7E00
		}
		return sign | 0x7C00
	}
	if exp > 15 {
		return sign | 0x7BFF // clamp finite overflow to max half (65504)
	}
	if exp < -24 {
		return sign
	}
	if exp < -14 {
		// Subnormal half
		mant |= 0x800000
		shift := uint(-14 - exp + 13)
		round := uint32(1) << (shift - 1)
		return sign | uint16((mant+round)>>shift)
	}
	hExp := uint16(exp+15) << 10
	hMant := uint16((mant + 0x1000) >> 13)
	if hMant == 0x0400 {
		hMant = 0
		hExp += 0x0400
		if hExp >= 0x7C00 {
			return sign | 0x7BFF
		}
	}
	return sign | hExp | hMant
}

// dctInverse8x8 performs OpenEXR DWA's exact separable orthonormal 8x8 Type-III IDCT in place.
func dctInverse8x8(data *[64]float32) {
	const (
		a = 0.35355339059327373 // 0.5 * cos(pi/4)
		b = 0.49039264020161522 // 0.5 * cos(pi/16)
		c = 0.46193976625564337 // 0.5 * cos(pi/8)
		d = 0.41573480615127262 // 0.5 * cos(3*pi/16)
		e = 0.27778511650980114 // 0.5 * cos(5*pi/16)
		f = 0.19134171618254492 // 0.5 * cos(3*pi/8)
		g = 0.09754516100806417 // 0.5 * cos(7*pi/16)
	)
	// Row pass
	for row := 0; row < 8; row++ {
		p := row * 8
		x0, x1, x2, x3 := data[p+0], data[p+1], data[p+2], data[p+3]
		x4, x5, x6, x7 := data[p+4], data[p+5], data[p+6], data[p+7]

		alpha0 := c * x2
		alpha1 := f * x2
		alpha2 := c * x6
		alpha3 := f * x6

		beta0 := b*x1 + d*x3 + e*x5 + g*x7
		beta1 := d*x1 - g*x3 - b*x5 - e*x7
		beta2 := e*x1 - b*x3 + g*x5 + d*x7
		beta3 := g*x1 - e*x3 + d*x5 - b*x7

		theta0 := a * (x0 + x4)
		theta3 := a * (x0 - x4)
		theta1 := alpha0 + alpha3
		theta2 := alpha1 - alpha2

		gamma0 := theta0 + theta1
		gamma1 := theta3 + theta2
		gamma2 := theta3 - theta2
		gamma3 := theta0 - theta1

		data[p+0] = gamma0 + beta0
		data[p+1] = gamma1 + beta1
		data[p+2] = gamma2 + beta2
		data[p+3] = gamma3 + beta3
		data[p+4] = gamma3 - beta3
		data[p+5] = gamma2 - beta2
		data[p+6] = gamma1 - beta1
		data[p+7] = gamma0 - beta0
	}
	// Column pass
	for col := 0; col < 8; col++ {
		x0, x1, x2, x3 := data[col+0], data[col+8], data[col+16], data[col+24]
		x4, x5, x6, x7 := data[col+32], data[col+40], data[col+48], data[col+56]

		alpha0 := c * x2
		alpha1 := f * x2
		alpha2 := c * x6
		alpha3 := f * x6

		beta0 := b*x1 + d*x3 + e*x5 + g*x7
		beta1 := d*x1 - g*x3 - b*x5 - e*x7
		beta2 := e*x1 - b*x3 + g*x5 + d*x7
		beta3 := g*x1 - e*x3 + d*x5 - b*x7

		theta0 := a * (x0 + x4)
		theta3 := a * (x0 - x4)
		theta1 := alpha0 + alpha3
		theta2 := alpha1 - alpha2

		gamma0 := theta0 + theta1
		gamma1 := theta3 + theta2
		gamma2 := theta3 - theta2
		gamma3 := theta0 - theta1

		data[col+0] = gamma0 + beta0
		data[col+8] = gamma1 + beta1
		data[col+16] = gamma2 + beta2
		data[col+24] = gamma3 + beta3
		data[col+32] = gamma3 - beta3
		data[col+40] = gamma2 - beta2
		data[col+48] = gamma1 - beta1
		data[col+56] = gamma0 - beta0
	}
}

func dwaCSC709Inverse(yBlk, cbBlk, crBlk *[64]float32) {
	for i := 0; i < 64; i++ {
		y, cb, cr := yBlk[i], cbBlk[i], crBlk[i]
		yBlk[i] = y + 1.5747*cr
		cbBlk[i] = y - 0.1873*cb - 0.4682*cr
		crBlk[i] = y + 1.8556*cb
	}
}

// unpackEXRDWA decompresses an OpenEXR DWAA or DWAB chunk (88-byte header + optional v2 rules +
// UNKNOWN zlib + LOSSY_DCT AC/DC + RLE zlib+RLE streams) into scanline-interleaved raw bytes.
func unpackEXRDWA(src []byte, h *exrHeader, dstX, dstY, w, ht int, expectedBytes int, scratch *exrScratch) ([]byte, error) {
	if expectedBytes == 0 {
		return nil, nil
	}
	if len(src) == expectedBytes {
		return src, nil
	}
	if len(src) < dwaHeaderBytes {
		return nil, errors.New("OpenEXR DWA chunk truncated before header")
	}

	readI64 := func(idx int) int64 {
		return int64(binary.LittleEndian.Uint64(src[idx*8 : idx*8+8]))
	}
	version := readI64(0)
	unknownUncompSize := readI64(1)
	unknownCompSize := readI64(2)
	acCompSize := readI64(3)
	dcCompSize := readI64(4)
	rleCompSize := readI64(5)
	rleUncompSize := readI64(6)
	rleRawSize := readI64(7)
	acUncompCount := readI64(8)
	dcUncompCount := readI64(9)
	acCompression := readI64(10)

	if version < 0 || version > 2 {
		return nil, fmt.Errorf("OpenEXR DWA unsupported header version %d", version)
	}
	if unknownUncompSize < 0 || unknownCompSize < 0 || acCompSize < 0 || dcCompSize < 0 ||
		rleCompSize < 0 || rleUncompSize < 0 || rleRawSize < 0 || acUncompCount < 0 || dcUncompCount < 0 {
		return nil, errors.New("OpenEXR DWA negative header size")
	}
	if unknownUncompSize > exrMaxChunkBytes || rleUncompSize > exrMaxChunkBytes || rleRawSize > exrMaxChunkBytes ||
		acUncompCount*2 > exrMaxChunkBytes || dcUncompCount*2 > exrMaxChunkBytes {
		return nil, errors.New("OpenEXR DWA uncompressed payload exceeds safe limit")
	}

	pos := dwaHeaderBytes
	var rules []dwaClassifier
	if version < 2 {
		rules = defaultDWAClassifiers()
	} else {
		if pos+2 > len(src) {
			return nil, errors.New("OpenEXR DWA v2 truncated rule size")
		}
		ruleSize := int(binary.LittleEndian.Uint16(src[pos : pos+2]))
		if ruleSize < 2 || pos+ruleSize > len(src) {
			return nil, errors.New("OpenEXR DWA v2 invalid rule table size")
		}
		var err error
		rules, err = parseDWAClassifiers(src[pos+2 : pos+ruleSize])
		if err != nil {
			return nil, err
		}
		pos += ruleSize
	}

	needTotal := uint64(unknownCompSize) + uint64(acCompSize) + uint64(dcCompSize) + uint64(rleCompSize)
	if needTotal > uint64(len(src)-pos) {
		return nil, errors.New("OpenEXR DWA compressed substreams exceed chunk length")
	}
	unknownSrc := src[pos : pos+int(unknownCompSize)]
	pos += int(unknownCompSize)
	acSrc := src[pos : pos+int(acCompSize)]
	pos += int(acCompSize)
	dcSrc := src[pos : pos+int(dcCompSize)]
	pos += int(dcCompSize)
	rleSrc := src[pos : pos+int(rleCompSize)]

	// Classify each header channel and compute scanline-interleaved output offsets.
	minX := int(h.dataWin.minX) + dstX
	maxX := minX + w - 1
	minY := int(h.dataWin.minY) + dstY
	maxY := minY + ht - 1

	type dwaChInfo struct {
		idx       int
		ch        exrChannel
		layer     string
		shortName string
		scheme    int
		cscIdx    int8
		nx, ny    int
		rowOffs   []int
		nonlinear bool
	}

	nCh := len(h.channels)
	chInfos := make([]dwaChInfo, nCh)
	for ci, ch := range h.channels {
		scheme, cscIdx := matchDWAClassifier(ch.name, rules)
		// Per OpenEXR DWA spec, LOSSY_DCT applies only to HALF channels; non-HALF falls back to UNKNOWN.
		if scheme == dwaSchemeLossyDCT && ch.typ != exrPixelHalf {
			scheme = dwaSchemeUnknown
			cscIdx = -1
		}
		layer, shortName := "", ch.name
		if dot := strings.LastIndexByte(ch.name, '.'); dot >= 0 {
			layer = ch.name[:dot]
			shortName = ch.name[dot+1:]
		}
		nx := exrSubsampledCount(minX, maxX, ch.xSampling)
		ny := exrSubsampledCount(minY, maxY, ch.ySampling)
		// R, G, B, Y channels use DWA nonlinear half mapping; RY/BY chroma stay linear.
		nl := !strings.EqualFold(shortName, "RY") && !strings.EqualFold(shortName, "BY")
		chInfos[ci] = dwaChInfo{
			idx:       ci,
			ch:        ch,
			layer:     layer,
			shortName: shortName,
			scheme:    scheme,
			cscIdx:    cscIdx,
			nx:        nx,
			ny:        ny,
			rowOffs:   make([]int, 0, ny),
			nonlinear: nl,
		}
	}

	scanOff := 0
	for row := 0; row < ht; row++ {
		absY := minY + row
		for ci := range chInfos {
			if exrMod(absY, chInfos[ci].ch.ySampling) != 0 {
				continue
			}
			chInfos[ci].rowOffs = append(chInfos[ci].rowOffs, scanOff)
			scanOff += chInfos[ci].nx * chInfos[ci].ch.sampleSize()
		}
	}
	if scanOff != expectedBytes {
		return nil, errors.New("OpenEXR DWA expected byte size mismatch")
	}

	scratch.raw = resizeEXRBuffer(scratch.raw, expectedBytes)
	raw := scratch.raw
	clear(raw)

	// 1. Decompress UNKNOWN stream (zlib -> scanline-interleaved bytes for UNKNOWN channels).
	if unknownUncompSize > 0 {
		var unkBuf []byte
		if unknownCompSize == 0 {
			return nil, errors.New("OpenEXR DWA missing UNKNOWN payload")
		}
		if err := decompressEXRZlib(unknownSrc, &unkBuf, int(unknownUncompSize)); err != nil {
			return nil, fmt.Errorf("OpenEXR DWA UNKNOWN zlib: %w", err)
		}
		uPos := 0
		for row := 0; row < ht; row++ {
			absY := minY + row
			for ci := range chInfos {
				info := &chInfos[ci]
				if info.scheme != dwaSchemeUnknown || exrMod(absY, info.ch.ySampling) != 0 {
					continue
				}
				nBytes := info.nx * info.ch.sampleSize()
				if uPos+nBytes > len(unkBuf) {
					return nil, errors.New("OpenEXR DWA UNKNOWN buffer underflow")
				}
				// Find which sampled row index this absY corresponds to.
				rIdx := exrSubsampledCount(minY, absY, info.ch.ySampling) - 1
				if rIdx >= 0 && rIdx < len(info.rowOffs) {
					dstOff := info.rowOffs[rIdx]
					copy(raw[dstOff:dstOff+nBytes], unkBuf[uPos:uPos+nBytes])
				}
				uPos += nBytes
			}
		}
	}

	// 2. Decompress RLE stream (zlib -> OpenEXR RLE -> per-channel byte-lane planar data).
	if rleRawSize > 0 {
		if rleCompSize == 0 || rleUncompSize == 0 {
			return nil, errors.New("OpenEXR DWA missing RLE payload")
		}
		var rleZ []byte
		if err := decompressEXRZlib(rleSrc, &rleZ, int(rleUncompSize)); err != nil {
			return nil, fmt.Errorf("OpenEXR DWA RLE zlib: %w", err)
		}
		rleRaw := make([]byte, int(rleRawSize))
		if err := decompressEXRRLE(rleZ, rleRaw); err != nil {
			return nil, fmt.Errorf("OpenEXR DWA RLE unpack: %w", err)
		}
		rPos := 0
		for ci := range chInfos {
			info := &chInfos[ci]
			if info.scheme != dwaSchemeRLE || info.nx <= 0 || info.ny <= 0 {
				continue
			}
			sz := info.ch.sampleSize()
			nPx := info.nx * info.ny
			if rPos+nPx*sz > len(rleRaw) {
				return nil, errors.New("OpenEXR DWA RLE channel underflow")
			}
			lanes := make([][]byte, sz)
			for b := 0; b < sz; b++ {
				lanes[b] = rleRaw[rPos+b*nPx : rPos+(b+1)*nPx]
			}
			rPos += nPx * sz
			for ry := 0; ry < info.ny; ry++ {
				dstOff := info.rowOffs[ry]
				rowBase := ry * info.nx
				for rx := 0; rx < info.nx; rx++ {
					for b := 0; b < sz; b++ {
						raw[dstOff+rx*sz+b] = lanes[b][rowBase+rx]
					}
				}
			}
		}
	}

	// 3. Decompress LOSSY_DCT AC & DC streams and reconstruct 8x8 DCT channel sets.
	hasDCT := false
	for i := range chInfos {
		if chInfos[i].scheme == dwaSchemeLossyDCT && chInfos[i].nx > 0 && chInfos[i].ny > 0 {
			hasDCT = true
			break
		}
	}
	if !hasDCT {
		return raw, nil
	}

	var acBuf []uint16
	if acUncompCount > 0 {
		acBuf = make([]uint16, int(acUncompCount))
		switch acCompression {
		case dwaACStaticHuffman:
			if err := hufUncompress(acSrc, acBuf); err != nil {
				return nil, fmt.Errorf("OpenEXR DWA AC huffman: %w", err)
			}
		case dwaACDeflate:
			var acBytes []byte
			if err := decompressEXRZlib(acSrc, &acBytes, int(acUncompCount)*2); err != nil {
				return nil, fmt.Errorf("OpenEXR DWA AC deflate: %w", err)
			}
			for i := range acBuf {
				acBuf[i] = binary.LittleEndian.Uint16(acBytes[i*2:])
			}
		default:
			return nil, fmt.Errorf("OpenEXR DWA unsupported AC compression %d", acCompression)
		}
	}

	var dcBuf []uint16
	if dcUncompCount > 0 {
		var dcPred []byte
		dcByteLen := int(dcUncompCount) * 2
		if err := decompressEXRZlib(dcSrc, &dcPred, dcByteLen); err != nil {
			return nil, fmt.Errorf("OpenEXR DWA DC zlib: %w", err)
		}
		dcRaw := make([]byte, dcByteLen)
		reconstructEXRBytes(dcPred, dcRaw)
		dcBuf = make([]uint16, int(dcUncompCount))
		for i := range dcBuf {
			dcBuf[i] = binary.LittleEndian.Uint16(dcRaw[i*2:])
		}
	}

	// Group LOSSY_DCT channels into 3-channel CSC sets (R,G,B per layer) and single-channel sets,
	// matching OpenEXR's deterministic layer-ordered grouping.
	type dwaChSet struct {
		channels [3]int // channel indices; count is 1 or 3
		count    int
	}
	consumed := make([]bool, nCh)
	var sets []dwaChSet

	// First form R+G+B CSC triplets per layer (same dimensions & sampling).
	for ci := range chInfos {
		if consumed[ci] || chInfos[ci].scheme != dwaSchemeLossyDCT || chInfos[ci].cscIdx < 0 {
			continue
		}
		layer := chInfos[ci].layer
		triplet := [3]int{-1, -1, -1}
		for cj := range chInfos {
			if consumed[cj] || chInfos[cj].scheme != dwaSchemeLossyDCT || chInfos[cj].layer != layer {
				continue
			}
			cIdx := chInfos[cj].cscIdx
			if cIdx >= 0 && cIdx < 3 && triplet[cIdx] < 0 {
				triplet[cIdx] = cj
			}
		}
		if triplet[0] >= 0 && triplet[1] >= 0 && triplet[2] >= 0 &&
			chInfos[triplet[0]].nx == chInfos[triplet[1]].nx && chInfos[triplet[0]].nx == chInfos[triplet[2]].nx &&
			chInfos[triplet[0]].ny == chInfos[triplet[1]].ny && chInfos[triplet[0]].ny == chInfos[triplet[2]].ny {
			sets = append(sets, dwaChSet{channels: triplet, count: 3})
			consumed[triplet[0]] = true
			consumed[triplet[1]] = true
			consumed[triplet[2]] = true
		}
	}
	// Remaining LOSSY_DCT channels decode individually.
	for ci := range chInfos {
		if consumed[ci] || chInfos[ci].scheme != dwaSchemeLossyDCT {
			continue
		}
		sets = append(sets, dwaChSet{channels: [3]int{ci, -1, -1}, count: 1})
		consumed[ci] = true
	}

	halfLUT := exrHalfToF32LUT()
	toLin := dwaToLinearLUT()
	acPos := 0
	dcPos := 0

	decodeBlock := func(dcVal uint16, blk *[64]float32) error {
		clear(blk[:])
		blk[0] = halfLUT[dcVal]
		// Read RLE-coded AC coefficients (zigzag indices 1..63).
		for idx := 1; idx < 64; {
			if acPos >= len(acBuf) {
				return errors.New("OpenEXR DWA AC stream underflow")
			}
			v := acBuf[acPos]
			acPos++
			if v == 0xFF00 {
				break // end of block: remaining zigzag coeffs are 0
			}
			if v&0xFF00 == 0xFF00 {
				run := int(v & 0x00FF)
				if run == 0 {
					break
				}
				idx += run
				continue
			}
			blk[dwaZigZag[idx]] = halfLUT[v]
			idx++
		}
		dctInverse8x8(blk)
		return nil
	}

	for _, cs := range sets {
		c0 := &chInfos[cs.channels[0]]
		nx, ny := c0.nx, c0.ny
		if nx <= 0 || ny <= 0 {
			continue
		}
		nbx := (nx + 7) / 8
		nby := (ny + 7) / 8
		nBlocks := nbx * nby
		if dcPos+cs.count*nBlocks > len(dcBuf) {
			return nil, errors.New("OpenEXR DWA DC stream underflow")
		}
		// DC values are stored per component (all blocks of comp 0, then comp 1, then comp 2),
		// while AC blocks are interleaved per (by, bx) block across components (comp 0, 1, 2).
		dcBase := [3]int{dcPos, dcPos + nBlocks, dcPos + 2*nBlocks}
		dcPos += cs.count * nBlocks

		var blks [3][64]float32
		for by := 0; by < nby; by++ {
			for bx := 0; bx < nbx; bx++ {
				bIdx := by*nbx + bx
				for comp := 0; comp < cs.count; comp++ {
					if err := decodeBlock(dcBuf[dcBase[comp]+bIdx], &blks[comp]); err != nil {
						return nil, err
					}
				}
				if cs.count == 3 {
					dwaCSC709Inverse(&blks[0], &blks[1], &blks[2])
				}
				y0 := by * 8
				x0 := bx * 8
				bh := min(8, ny-y0)
				bw := min(8, nx-x0)
				for comp := 0; comp < cs.count; comp++ {
					info := &chInfos[cs.channels[comp]]
					for ry := 0; ry < bh; ry++ {
						dstOff := info.rowOffs[y0+ry] + x0*2
						srcRow := ry * 8
						for rx := 0; rx < bw; rx++ {
							hBits := float32ToHalf(blks[comp][srcRow+rx])
							if info.nonlinear {
								hBits = toLin[hBits]
							}
							binary.LittleEndian.PutUint16(raw[dstOff+rx*2:], hBits)
						}
					}
				}
			}
		}
	}

	return raw, nil
}
