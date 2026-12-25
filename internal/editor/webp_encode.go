package editor

import (
	"encoding/binary"
	"fmt"
	"image"
	"math/bits"
	"sort"
	"sync/atomic"
)

const (
	vp8lColorCacheBits = 6
	vp8lColorCacheSize = 1 << vp8lColorCacheBits // 64
	vp8lColorCacheMul  = 0x1e35a7bd
	vp8lHashBits       = 14
	vp8lHashSize       = 1 << vp8lHashBits
	vp8lWindowSize     = 1 << 15 // 32768-pixel LZ77 search window
	vp8lWindowMask     = vp8lWindowSize - 1
	vp8lMaxChainDepth  = 16
)

var vp8lDistanceMapTable = [120]uint8{
	0x18, 0x07, 0x17, 0x19, 0x28, 0x06, 0x27, 0x29, 0x16, 0x1a,
	0x26, 0x2a, 0x38, 0x05, 0x37, 0x39, 0x15, 0x1b, 0x36, 0x3a,
	0x25, 0x2b, 0x48, 0x04, 0x47, 0x49, 0x14, 0x1c, 0x35, 0x3b,
	0x46, 0x4a, 0x24, 0x2c, 0x58, 0x45, 0x4b, 0x34, 0x3c, 0x03,
	0x57, 0x59, 0x13, 0x1d, 0x56, 0x5a, 0x23, 0x2d, 0x44, 0x4c,
	0x55, 0x5b, 0x33, 0x3d, 0x68, 0x02, 0x67, 0x69, 0x12, 0x1e,
	0x66, 0x6a, 0x22, 0x2e, 0x54, 0x5c, 0x43, 0x4d, 0x65, 0x6b,
	0x32, 0x3e, 0x78, 0x01, 0x77, 0x79, 0x53, 0x5d, 0x11, 0x1f,
	0x64, 0x6c, 0x42, 0x4e, 0x76, 0x7a, 0x21, 0x2f, 0x75, 0x7b,
	0x31, 0x3f, 0x63, 0x6d, 0x52, 0x5e, 0x00, 0x74, 0x7c, 0x41,
	0x4f, 0x10, 0x20, 0x62, 0x6e, 0x30, 0x73, 0x7d, 0x51, 0x5f,
	0x40, 0x72, 0x7e, 0x61, 0x6f, 0x50, 0x71, 0x7f, 0x60, 0x70,
}

// vp8lDist2D maps (dy [0..7], dx+7 [0..15]) -> 1-based VP8L 2D distance plane code [1..120].
var vp8lDist2D = func() [8][16]uint8 {
	var m [8][16]uint8
	for idx, v := range vp8lDistanceMapTable {
		dy := int(v >> 4)
		dx := 8 - int(v&0x0F)
		if dy >= 0 && dy < 8 && dx >= -7 && dx <= 8 {
			m[dy][dx+7] = uint8(idx + 1)
		}
	}
	return m
}()

func vp8lDistToPlaneCode(dist, w int) int {
	if dist <= 0 {
		return 1
	}
	if w > 0 {
		dy := (dist + 7) / w
		if dy >= 0 && dy < 8 {
			dx := dist - dy*w
			if dx >= -7 && dx <= 8 {
				if pc := vp8lDist2D[dy][dx+7]; pc != 0 && dy*w+dx == dist {
					return int(pc)
				}
			}
		}
	}
	return dist + 120
}

// vp8lResToARGB converts our internal packed ABGR residual (R|G<<8|B<<16|A<<24) to VP8L ARGB order.
func vp8lResToARGB(px uint32) uint32 {
	r := px & 0xFF
	g := (px >> 8) & 0xFF
	b := (px >> 16) & 0xFF
	a := px >> 24
	return a<<24 | r<<16 | g<<8 | b
}

func vp8lColorCacheHash(argb uint32) uint32 {
	return (argb * vp8lColorCacheMul) >> (32 - vp8lColorCacheBits)
}

func vp8lPairHash(a, b uint32) uint32 {
	h := (a * 0x1e35a7bd) ^ (b * 0x9e3779b1)
	return (h ^ (h >> 15)) & (vp8lHashSize - 1)
}

// vp8lToken packs a Pass-1 encoding decision:
//   - kind 0 (literal):     val = raw packed residual uint32
//   - kind 1 (color cache): val = cache index [0..63]
//   - kind 2 (LZ77 match):  val = uint32(length-1) | (uint32(planeCode) << 12)
type vp8lToken struct {
	kind uint8
	val  uint32
}

// EncodeWebPLossless encodes src as a spec-compliant pure-Go lossless WebP (VP8L) image.
// Supports arbitrary dimensions up to 16384x16384, full 8-bit RGBA transparency,
// SubtractGreen + Select spatial predictor decorrelation, hash-chain LZ77 with 2D distance map,
// 6-bit Color Cache, and canonical Huffman coding with zero CGO dependencies.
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

	// Step 3 (Pass 1): Hash-chain LZ77 + 6-bit Color Cache tokenization and symbol frequency counting.
	var freqG [256 + 24 + vp8lColorCacheSize]int
	var freqR, freqB, freqA [256]int
	var freqD [40]int

	var ccEntries [vp8lColorCacheSize]uint32
	var ccValid [vp8lColorCacheSize]bool

	head := make([]int32, vp8lHashSize)
	for k := range head {
		head[k] = -1
	}
	prev := make([]int32, vp8lWindowSize)
	for k := range prev {
		prev[k] = -1
	}

	insertHash := func(pos int) {
		if pos+1 >= nPix {
			return
		}
		h := vp8lPairHash(res[pos], res[pos+1])
		prev[pos&vp8lWindowMask] = head[h]
		head[h] = int32(pos)
	}

	tokens := make([]vp8lToken, 0, min(nPix, nPix/2+64))

	// Check high-value 2D neighbor distances (dist=1, w, w-1, w+1, 2, 2w) plus hash chain candidates.
	var quickDists [6]int
	nQuick := 0
	addQuick := func(d int) {
		if d <= 0 || d > vp8lWindowSize {
			return
		}
		for k := 0; k < nQuick; k++ {
			if quickDists[k] == d {
				return
			}
		}
		quickDists[nQuick] = d
		nQuick++
	}
	addQuick(1)
	addQuick(w)
	if w > 1 {
		addQuick(w - 1)
	}
	addQuick(w + 1)
	addQuick(2)
	addQuick(2 * w)

	for i := 0; i < nPix; {
		bestLen := 0
		bestDist := 0
		maxLen := min(4096, nPix-i)

		if maxLen >= 2 {
			p0, p1 := res[i], res[i+1]
			// 1. Check nearby 2D spatial distances first (cheapest plane codes).
			for q := 0; q < nQuick; q++ {
				d := quickDists[q]
				if i < d {
					continue
				}
				srcPos := i - d
				if res[srcPos] != p0 || res[srcPos+1] != p1 {
					continue
				}
				l := 2
				for l < maxLen && res[srcPos+l] == res[i+l] {
					l++
				}
				if l > bestLen {
					bestLen = l
					bestDist = d
					if bestLen == maxLen {
						break
					}
				}
			}

			// 2. Walk hash chain for longer or non-local matches (skip if already very long or at maxLen).
			if bestLen < 64 && bestLen < maxLen && maxLen >= 3 {
				h := vp8lPairHash(p0, p1)
				cand := int(head[h])
				minPos := max(0, i-vp8lWindowSize)
				steps := 0
				for cand >= minPos && steps < vp8lMaxChainDepth {
					d := i - cand
					if d > 0 && res[cand] == p0 && res[cand+1] == p1 {
						// Quick-reject using bestLen probe before full scan.
						if bestLen < 3 || (cand+bestLen < nPix && i+bestLen < nPix && res[cand+bestLen] == res[i+bestLen]) {
							l := 2
							for l < maxLen && res[cand+l] == res[i+l] {
								l++
							}
							if l >= 3 && (l > bestLen || (l == bestLen && d < bestDist)) {
								bestLen = l
								bestDist = d
								if bestLen >= 128 || bestLen == maxLen {
									break
								}
							}
						}
					}
					next := int(prev[cand&vp8lWindowMask])
					if next >= cand {
						break
					}
					cand = next
					steps++
				}
			}
		}

		// Accept a length-2 match only when it maps to a very compact 2D plane code (<=12),
		// otherwise require length >= 3 so literals/color cache win on random textures.
		useMatch := bestLen >= 3
		if !useMatch && bestLen == 2 && vp8lDistToPlaneCode(bestDist, w) <= 12 {
			useMatch = true
		}

		if useMatch {
			planeCode := vp8lDistToPlaneCode(bestDist, w)
			lenSym, _, _ := vp8lEncodePrefixVal(bestLen)
			distSym, _, _ := vp8lEncodePrefixVal(planeCode)
			freqG[256+lenSym]++
			freqD[distSym]++
			tokens = append(tokens, vp8lToken{
				kind: 2,
				val:  uint32(bestLen-1) | (uint32(planeCode) << 12),
			})
			// Update hash chain and color cache for every pixel covered by the match.
			for k := 0; k < bestLen; k++ {
				pos := i + k
				insertHash(pos)
				argb := vp8lResToARGB(res[pos])
				cIdx := vp8lColorCacheHash(argb)
				ccEntries[cIdx] = argb
				ccValid[cIdx] = true
			}
			i += bestLen
			continue
		}

		px := res[i]
		insertHash(i)
		argb := vp8lResToARGB(px)
		cIdx := vp8lColorCacheHash(argb)
		if ccValid[cIdx] && ccEntries[cIdx] == argb {
			freqG[280+int(cIdx)]++
			tokens = append(tokens, vp8lToken{kind: 1, val: cIdx})
		} else {
			ccEntries[cIdx] = argb
			ccValid[cIdx] = true
			freqR[uint8(px)]++
			freqG[uint8(px>>8)]++
			freqB[uint8(px>>16)]++
			freqA[uint8(px>>24)]++
			tokens = append(tokens, vp8lToken{kind: 0, val: px})
		}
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

	// 6-bit Color Cache enabled, no meta prefix codes.
	bw.writeBits(1, 1)
	bw.writeBits(vp8lColorCacheBits, 4)
	bw.writeBits(0, 1)

	// Write the 5 prefix codes: Green (256+24+64=344), Red, Blue, Alpha, Distance.
	writeVP8LPrefixCode(&bw, &codeG)
	writeVP8LPrefixCode(&bw, &codeR)
	writeVP8LPrefixCode(&bw, &codeB)
	writeVP8LPrefixCode(&bw, &codeA)
	writeVP8LPrefixCode(&bw, &codeD)

	// Step 4 (Pass 2): Emit cached literals, color-cache hits, and LZ77 backward references.
	gBits, gLens := codeG.revCodes, codeG.lengths
	rBits, rLens := codeR.revCodes, codeR.lengths
	bBits, bLens := codeB.revCodes, codeB.lengths
	aBits, aLens := codeA.revCodes, codeA.lengths
	dBits, dLens := codeD.revCodes, codeD.lengths

	for _, tok := range tokens {
		switch tok.kind {
		case 0: // Literal ARGB
			px := tok.val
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
		case 1: // Color cache hit
			gSym := 280 + int(tok.val)
			if l := gLens[gSym]; l > 0 {
				bw.writeBits(uint64(gBits[gSym]), l)
			}
		case 2: // LZ77 backward reference
			length := int(tok.val&0xFFF) + 1
			planeCode := int(tok.val >> 12)
			lenSym, lenExtra, lenExtraBits := vp8lEncodePrefixVal(length)
			gSym := 256 + lenSym
			if l := gLens[gSym]; l > 0 {
				bw.writeBits(uint64(gBits[gSym]), l)
			}
			if lenExtraBits > 0 {
				bw.writeBits(lenExtra, lenExtraBits)
			}
			distSym, distExtra, distExtraBits := vp8lEncodePrefixVal(planeCode)
			if l := dLens[distSym]; l > 0 {
				bw.writeBits(uint64(dBits[distSym]), l)
			}
			if distExtraBits > 0 {
				bw.writeBits(distExtra, distExtraBits)
			}
		}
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
	hb := uint(bits.Len(uint(v)) - 1)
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
	if w.bits >= 32 {
		w.buf = binary.LittleEndian.AppendUint32(w.buf, uint32(w.acc))
		w.acc >>= 32
		w.bits -= 32
	}
}

func (w *vp8lBitWriter) finish() []byte {
	for w.bits > 0 {
		w.buf = append(w.buf, byte(w.acc))
		w.acc >>= 8
		if w.bits >= 8 {
			w.bits -= 8
		} else {
			w.bits = 0
		}
	}
	w.acc = 0
	return w.buf
}

type vp8lPrefixCode struct {
	isSimple     bool
	simpleCount  int
	simpleSyms   [2]int
	lengths      []uint
	revCodes     []uint32
}

func buildVP8LPrefixCode(freqs []int) vp8lPrefixCode {
	n := len(freqs)
	pc := vp8lPrefixCode{
		lengths:  make([]uint, n),
		revCodes: make([]uint32, n),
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
	if n == 0 {
		return 0
	}
	return bits.Reverse32(v) >> (32 - n)
}
