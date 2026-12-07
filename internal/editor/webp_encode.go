package editor

import (
	"encoding/binary"
	"fmt"
	"image"
	"sort"
	"sync/atomic"
)

func vp8lFindMatch(res []uint32, i, w int) (bestLen int, bestDistSym uint8) {
	maxLen := min(4096, len(res)-i)
	if maxLen < 3 {
		return 0, 0
	}
	if i >= 1 && res[i] == res[i-1] && res[i+1] == res[i] && res[i+2] == res[i+1] {
		l := 3
		for l < maxLen && res[i+l] == res[i+l-1] {
			l++
		}
		bestLen = l
		bestDistSym = 1 // distanceMap(w, 2) == 1
	}
	if i >= w && bestLen < maxLen && res[i] == res[i-w] && res[i+1] == res[i+1-w] && res[i+2] == res[i+2-w] {
		l := 3
		for l < maxLen && res[i+l] == res[i+l-w] {
			l++
		}
		if l > bestLen {
			bestLen = l
			bestDistSym = 0 // distanceMap(w, 1) == w
		}
	}
	return bestLen, bestDistSym
}

// EncodeWebPLossless encodes src as a spec-compliant pure-Go lossless WebP (VP8L) image.
// Supports arbitrary dimensions up to 16384x16384, full 8-bit RGBA transparency,
// SubtractGreen + Select spatial predictor decorrelation, LZ77 RLE/row-copy back-references,
// and canonical Huffman coding with zero CGO dependencies.
func EncodeWebPLossless(src image.Image) ([]byte, error) {
	if src == nil {
		return nil, fmt.Errorf("webp: nil image")
	}
	nrgba := toNRGBA(src)
	w, h := nrgba.Rect.Dx(), nrgba.Rect.Dy()
	if w <= 0 || h <= 0 || w > 16384 || h > 16384 {
		return nil, fmt.Errorf("webp: unsupported dimensions %dx%d", w, h)
	}

	nPix := w * h
	var hasAlpha atomic.Bool
	// Step 1 + 2 (fused & parallelized): SubtractGreen + Spatial Predictor (mode 11 = Select)
	// directly into packed uint32 residuals using 2-row per-worker scratch buffers (no full-image sg copy).
	res := make([]uint32, nPix)
	parallelExportRows(w, h, func(y0, y1 int) {
		localAlpha := false
		rowBytes := w * 4
		prevRow := make([]byte, rowBytes)
		curRow := make([]byte, rowBytes)
		subGreenRow := func(y int, dst []byte) {
			srow := nrgba.Pix[y*nrgba.Stride : y*nrgba.Stride+rowBytes]
			for i := 0; i < rowBytes; i += 4 {
				r, g, b, a := srow[i], srow[i+1], srow[i+2], srow[i+3]
				if a != 0xFF {
					localAlpha = true
				}
				dst[i+0] = uint8(r - g)
				dst[i+1] = g
				dst[i+2] = uint8(b - g)
				dst[i+3] = a
			}
		}
		if y0 > 0 {
			subGreenRow(y0-1, prevRow)
		}
		for y := y0; y < y1; y++ {
			subGreenRow(y, curRow)
			outRow := res[y*w : (y+1)*w]
			if y == 0 {
				outRow[0] = uint32(curRow[0]) | uint32(curRow[1])<<8 | uint32(curRow[2])<<16 | uint32(uint8(curRow[3]-0xFF))<<24
				for x := 1; x < w; x++ {
					p := x * 4
					rr := uint8(curRow[p+0] - curRow[p-4])
					rg := uint8(curRow[p+1] - curRow[p-3])
					rb := uint8(curRow[p+2] - curRow[p-2])
					ra := uint8(curRow[p+3] - curRow[p-1])
					outRow[x] = uint32(rr) | uint32(rg)<<8 | uint32(rb)<<16 | uint32(ra)<<24
				}
			} else {
				outRow[0] = uint32(uint8(curRow[0]-prevRow[0])) |
					uint32(uint8(curRow[1]-prevRow[1]))<<8 |
					uint32(uint8(curRow[2]-prevRow[2]))<<16 |
					uint32(uint8(curRow[3]-prevRow[3]))<<24
				for x := 1; x < w; x++ {
					p := x * 4
					l0, l1, l2, l3 := int32(curRow[p-4]), int32(curRow[p-3]), int32(curRow[p-2]), int32(curRow[p-1])
					c0, c1, c2, c3 := int32(prevRow[p-4]), int32(prevRow[p-3]), int32(prevRow[p-2]), int32(prevRow[p-1])
					t0, t1, t2, t3 := int32(prevRow[p+0]), int32(prevRow[p+1]), int32(prevRow[p+2]), int32(prevRow[p+3])
					dl := absI32(c0-t0) + absI32(c1-t1) + absI32(c2-t2) + absI32(c3-t3)
					dt := absI32(c0-l0) + absI32(c1-l1) + absI32(c2-l2) + absI32(c3-l3)
					var pr, pg, pb, pa uint8
					if dl < dt {
						pr, pg, pb, pa = uint8(l0), uint8(l1), uint8(l2), uint8(l3)
					} else {
						pr, pg, pb, pa = uint8(t0), uint8(t1), uint8(t2), uint8(t3)
					}
					rr := uint8(curRow[p+0] - pr)
					rg := uint8(curRow[p+1] - pg)
					rb := uint8(curRow[p+2] - pb)
					ra := uint8(curRow[p+3] - pa)
					outRow[x] = uint32(rr) | uint32(rg)<<8 | uint32(rb)<<16 | uint32(ra)<<24
				}
			}
			prevRow, curRow = curRow, prevRow
		}
		if localAlpha {
			hasAlpha.Store(true)
		}
	})

	// Step 3 (Pass 1): Count symbol frequencies directly over res without allocating a token slice.
	var freqG [280]int
	var freqR, freqB, freqA [256]int
	var freqD [40]int

	for i := 0; i < nPix; {
		if bestLen, bestDistSym := vp8lFindMatch(res, i, w); bestLen >= 3 {
			lenSym, _, _ := vp8lEncodePrefixVal(bestLen)
			freqG[256+lenSym]++
			freqD[bestDistSym]++
			i += bestLen
			continue
		}
		px := res[i]
		freqR[uint8(px)]++
		freqG[uint8(px>>8)]++
		freqB[uint8(px>>16)]++
		freqA[uint8(px>>24)]++
		i++
	}

	codeG := buildVP8LPrefixCode(freqG[:])
	codeR := buildVP8LPrefixCode(freqR[:])
	codeB := buildVP8LPrefixCode(freqB[:])
	codeA := buildVP8LPrefixCode(freqA[:])
	codeD := buildVP8LPrefixCode(freqD[:])

	// Reserve 20 bytes upfront for the RIFF/WEBP/VP8L container header (zero final payload copy).
	initCap := min(nPix/2+1024, 4<<20) + 20
	buf := make([]byte, 20, initCap)
	bw := vp8lBitWriter{buf: buf}
	// VP8L signature byte 0x2F
	bw.writeBits(0x2F, 8)
	// Image size header: (w-1) [14b], (h-1) [14b], alpha_is_used [1b], version=0 [3b]
	bw.writeBits(uint64(w-1), 14)
	bw.writeBits(uint64(h-1), 14)
	if hasAlpha.Load() {
		bw.writeBits(1, 1)
	} else {
		bw.writeBits(0, 1)
	}
	bw.writeBits(0, 3)

	// Transforms (applied in reverse by decoder: first Undo Predictor, then Undo SubtractGreen):
	// 1. SubtractGreen (2)
	bw.writeBits(1, 1)
	bw.writeBits(2, 2)
	// 2. Predictor Transform (0), size_bits = 7 (+2 = 9 -> 512x512 blocks), uniform mode 11 (Select):
	bw.writeBits(1, 1)
	bw.writeBits(0, 2)
	bw.writeBits(7, 3)         // size_bits_raw = 7 => bits = 9
	bw.writeBits(0, 1)         // sub-image: no color cache (no meta-prefix bit since topLevel=false)
	writeVP8LSimple1(&bw, 11)  // Green = predictor mode 11 (Select)
	writeVP8LSimple1(&bw, 0)   // Red = 0
	writeVP8LSimple1(&bw, 0)   // Blue = 0
	writeVP8LSimple1(&bw, 255) // Alpha = 255
	writeVP8LSimple1(&bw, 0)   // Distance = 0
	// End of transforms
	bw.writeBits(0, 1)

	// No color cache, no meta prefix codes.
	bw.writeBits(0, 1)
	bw.writeBits(0, 1)

	// Write the 5 prefix codes: Green, Red, Blue, Alpha, Distance.
	writeVP8LPrefixCode(&bw, &codeG)
	writeVP8LPrefixCode(&bw, &codeR)
	writeVP8LPrefixCode(&bw, &codeB)
	writeVP8LPrefixCode(&bw, &codeA)
	writeVP8LPrefixCode(&bw, &codeD)

	// Step 4 (Pass 2): Encode literals & LZ77 backward references directly from res.
	gBits, gLens := codeG.revCodes, codeG.lengths
	rBits, rLens := codeR.revCodes, codeR.lengths
	bBits, bLens := codeB.revCodes, codeB.lengths
	aBits, aLens := codeA.revCodes, codeA.lengths
	dBits, dLens := codeD.revCodes, codeD.lengths

	for i := 0; i < nPix; {
		if bestLen, bestDistSym := vp8lFindMatch(res, i, w); bestLen >= 3 {
			lenSym, extra, nExtra := vp8lEncodePrefixVal(bestLen)
			gSym := 256 + lenSym
			if l := gLens[gSym]; l > 0 {
				bw.writeBits(uint64(gBits[gSym]), l)
			}
			if nExtra > 0 {
				bw.writeBits(extra, nExtra)
			}
			if l := dLens[bestDistSym]; l > 0 {
				bw.writeBits(uint64(dBits[bestDistSym]), l)
			}
			i += bestLen
			continue
		}
		px := res[i]
		r, g, b, a := uint8(px), uint8(px>>8), uint8(px>>16), uint8(px>>24)
		if l := gLens[g]; l > 0 {
			bw.writeBits(uint64(gBits[g]), l)
		}
		if l := rLens[r]; l > 0 {
			bw.writeBits(uint64(rBits[r]), l)
		}
		if l := bLens[b]; l > 0 {
			bw.writeBits(uint64(bBits[b]), l)
		}
		if l := aLens[a]; l > 0 {
			bw.writeBits(uint64(aBits[a]), l)
		}
		i++
	}
	out := bw.finish()
	payloadLen := len(out) - 20
	paddedLen := payloadLen
	if payloadLen&1 == 1 {
		out = append(out, 0)
		paddedLen++
	}
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(4+8+paddedLen))
	copy(out[8:12], "WEBP")
	copy(out[12:16], "VP8L")
	binary.LittleEndian.PutUint32(out[16:20], uint32(payloadLen))
	return out, nil
}

func absI32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func writeVP8LSimple1(bw *vp8lBitWriter, sym uint8) {
	bw.writeBits(1, 1) // simple code
	bw.writeBits(0, 1) // 1 symbol
	if sym <= 1 {
		bw.writeBits(0, 1)
		bw.writeBits(uint64(sym), 1)
	} else {
		bw.writeBits(1, 1)
		bw.writeBits(uint64(sym), 8)
	}
}

// vp8lEncodePrefixVal encodes a VP8L LZ77 length (1..4096) into (prefixSym [0..23], extraVal, extraBits).
func vp8lEncodePrefixVal(val int) (sym int, extra uint64, extraBits uint) {
	if val <= 4 {
		return val - 1, 0, 0
	}
	v := val - 1
	// Find highest set bit position hb (for v >= 4, hb >= 2).
	hb := uint(0)
	for t := v; t > 1; t >>= 1 {
		hb++
	}
	extraBits = hb - 1
	secondBit := (v >> extraBits) & 1
	sym = int(2*hb) + secondBit
	base := (2 + secondBit) << extraBits
	extra = uint64(v - base)
	return sym, extra, extraBits
}

type vp8lBitWriter struct {
	buf  []byte
	acc  uint64
	bits uint
}

func (w *vp8lBitWriter) writeBits(val uint64, n uint) {
	if n == 0 {
		return
	}
	w.acc |= (val & ((uint64(1) << n) - 1)) << w.bits
	w.bits += n
	for w.bits >= 8 {
		w.buf = append(w.buf, byte(w.acc))
		w.acc >>= 8
		w.bits -= 8
	}
}

func (w *vp8lBitWriter) finish() []byte {
	if w.bits > 0 {
		w.buf = append(w.buf, byte(w.acc))
		w.acc = 0
		w.bits = 0
	}
	return w.buf
}

type vp8lPrefixCode struct {
	alphabetSize int
	isSimple     bool
	simpleCount  int
	simpleSyms   [2]int
	lengths      []uint
	revCodes     []uint32
}

func buildVP8LPrefixCode(freqs []int) vp8lPrefixCode {
	n := len(freqs)
	pc := vp8lPrefixCode{
		alphabetSize: n,
		lengths:      make([]uint, n),
		revCodes:     make([]uint32, n),
	}
	var nonZero []int
	for i, f := range freqs {
		if f > 0 {
			nonZero = append(nonZero, i)
		}
	}
	if len(nonZero) == 0 {
		pc.isSimple = true
		pc.simpleCount = 1
		pc.simpleSyms[0] = 0
		return pc
	}
	if len(nonZero) == 1 && nonZero[0] < 256 {
		pc.isSimple = true
		pc.simpleCount = 1
		pc.simpleSyms[0] = nonZero[0]
		return pc
	}
	if len(nonZero) == 2 && nonZero[0] < 256 && nonZero[1] < 256 {
		pc.isSimple = true
		pc.simpleCount = 2
		s0, s1 := nonZero[0], nonZero[1]
		if freqs[s1] > freqs[s0] {
			s0, s1 = s1, s0
		}
		pc.simpleSyms[0] = s0
		pc.simpleSyms[1] = s1
		pc.lengths[s0] = 1
		pc.revCodes[s0] = 0
		pc.lengths[s1] = 1
		pc.revCodes[s1] = 1
		return pc
	}

	lens := computeLengthLimitedHuffman(freqs, 15)
	pc.lengths = lens
	assignCanonicalReversedCodes(lens, pc.revCodes)
	return pc
}

func writeVP8LPrefixCode(bw *vp8lBitWriter, pc *vp8lPrefixCode) {
	if pc.isSimple {
		bw.writeBits(1, 1) // simple code
		if pc.simpleCount == 1 {
			bw.writeBits(0, 1) // 1 symbol
			if pc.simpleSyms[0] <= 1 {
				bw.writeBits(0, 1)
				bw.writeBits(uint64(pc.simpleSyms[0]), 1)
			} else {
				bw.writeBits(1, 1)
				bw.writeBits(uint64(pc.simpleSyms[0]), 8)
			}
			return
		}
		bw.writeBits(1, 1) // 2 symbols
		if pc.simpleSyms[0] <= 1 {
			bw.writeBits(0, 1)
			bw.writeBits(uint64(pc.simpleSyms[0]), 1)
		} else {
			bw.writeBits(1, 1)
			bw.writeBits(uint64(pc.simpleSyms[0]), 8)
		}
		bw.writeBits(uint64(pc.simpleSyms[1]), 8)
		return
	}

	bw.writeBits(0, 1) // normal code

	// RLE-encode pc.lengths into code-length symbols [0..18].
	type clToken struct {
		sym   int
		extra uint64
		nbits uint
	}
	tokens := make([]clToken, 0, len(pc.lengths))
	var clFreq [19]int
	lens := pc.lengths
	for i := 0; i < len(lens); {
		l := lens[i]
		origRun := 1
		for i+origRun < len(lens) && lens[i+origRun] == l {
			origRun++
		}
		run := origRun
		if l == 0 {
			for run > 0 {
				switch {
				case run >= 11:
					c := min(run, 138)
					tokens = append(tokens, clToken{sym: 18, extra: uint64(c - 11), nbits: 7})
					clFreq[18]++
					run -= c
				case run >= 3:
					c := min(run, 10)
					tokens = append(tokens, clToken{sym: 17, extra: uint64(c - 3), nbits: 3})
					clFreq[17]++
					run -= c
				default:
					tokens = append(tokens, clToken{sym: 0})
					clFreq[0]++
					run--
				}
			}
		} else {
			tokens = append(tokens, clToken{sym: int(l)})
			clFreq[l]++
			run--
			for run >= 3 {
				c := min(run, 6)
				tokens = append(tokens, clToken{sym: 16, extra: uint64(c - 3), nbits: 2})
				clFreq[16]++
				run -= c
			}
			for run > 0 {
				tokens = append(tokens, clToken{sym: int(l)})
				clFreq[l]++
				run--
			}
		}
		i += origRun
	}

	clLens := computeLengthLimitedHuffman(clFreq[:], 7)
	// Guarantee a complete Kraft tree even when only 1 code-length symbol occurred.
	nonZeroCL := 0
	lastCL := 0
	for s, f := range clFreq {
		if f > 0 {
			nonZeroCL++
			lastCL = s
		}
	}
	if nonZeroCL == 1 {
		clLens[lastCL] = 1
		clLens[(lastCL+1)%19] = 1
	}
	clRev := make([]uint32, 19)
	assignCanonicalReversedCodes(clLens, clRev)

	kOrder := [19]int{17, 18, 0, 1, 2, 3, 4, 5, 16, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	numCL := 19
	for numCL > 4 && clLens[kOrder[numCL-1]] == 0 {
		numCL--
	}
	bw.writeBits(uint64(numCL-4), 4)
	for i := 0; i < numCL; i++ {
		bw.writeBits(uint64(clLens[kOrder[i]]), 3)
	}

	// use_max_symbol = 0 -> read full alphabetSize lengths
	bw.writeBits(0, 1)
	for _, tok := range tokens {
		bw.writeBits(uint64(clRev[tok.sym]), clLens[tok.sym])
		if tok.nbits > 0 {
			bw.writeBits(tok.extra, tok.nbits)
		}
	}
}

// computeLengthLimitedHuffman computes valid canonical Huffman bit lengths <= maxBits
// satisfying the Kraft inequality exactly (sum 2^-L == 1 for >=2 symbols).
func computeLengthLimitedHuffman(freqs []int, maxBits uint) []uint {
	n := len(freqs)
	lens := make([]uint, n)

	type node struct {
		freq   int
		sym    int
		left   *node
		right  *node
		length uint
	}
	var active []*node
	for sym, f := range freqs {
		if f > 0 {
			active = append(active, &node{freq: f, sym: sym})
		}
	}
	if len(active) == 0 {
		return lens
	}
	if len(active) == 1 {
		lens[active[0].sym] = 1
		return lens
	}

	// Build standard Huffman tree first.
	pool := make([]*node, len(active))
	copy(pool, active)
	for len(pool) > 1 {
		sort.Slice(pool, func(i, j int) bool {
			if pool[i].freq != pool[j].freq {
				return pool[i].freq < pool[j].freq
			}
			return pool[i].sym < pool[j].sym
		})
		a, b := pool[0], pool[1]
		parent := &node{freq: a.freq + b.freq, sym: min(a.sym, b.sym), left: a, right: b}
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

	// Sort leaves by (length desc, freq asc) and clamp to maxBits preserving Kraft sum == 1<<maxBits.
	sort.Slice(active, func(i, j int) bool {
		if active[i].length != active[j].length {
			return active[i].length > active[j].length
		}
		return active[i].freq < active[j].freq
	})

	overflow := false
	for _, nd := range active {
		if nd.length > maxBits {
			nd.length = maxBits
			overflow = true
		}
	}
	if overflow {
		kraftMax := uint64(1) << maxBits
		var kraft uint64
		for _, nd := range active {
			kraft += uint64(1) << (maxBits - nd.length)
		}
		// While over-subscribed (kraft > kraftMax), lengthen codes from lowest-frequency end
		// (active is sorted by length desc, freq asc: index 0 is lowest frequency).
		for kraft > kraftMax {
			for i := 0; i < len(active) && kraft > kraftMax; i++ {
				if active[i].length < maxBits {
					kraft -= uint64(1) << (maxBits - active[i].length - 1)
					active[i].length++
				}
			}
		}
		// While under-subscribed (kraft < kraftMax), shorten highest-frequency codes.
		for kraft < kraftMax {
			progressed := false
			for i := len(active) - 1; i >= 0 && kraft < kraftMax; i-- {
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

	for _, nd := range active {
		lens[nd.sym] = nd.length
	}
	return lens
}

func assignCanonicalReversedCodes(lens []uint, out []uint32) {
	var blCount [16]int
	var maxL uint
	for _, l := range lens {
		if l > 0 && l < 16 {
			blCount[l]++
			if l > maxL {
				maxL = l
			}
		}
	}
	var nextCode [16]uint32
	var code uint32
	for bits := uint(1); bits <= maxL; bits++ {
		code = (code + uint32(blCount[bits-1])) << 1
		nextCode[bits] = code
	}
	for sym, l := range lens {
		if l > 0 && l < 16 {
			c := nextCode[l]
			nextCode[l]++
			out[sym] = reverseBits(c, l)
		}
	}
}

func reverseBits(v uint32, n uint) uint32 {
	var r uint32
	for i := uint(0); i < n; i++ {
		r = (r << 1) | (v & 1)
		v >>= 1
	}
	return r
}
