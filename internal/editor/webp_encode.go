package editor

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"math"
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

// ============================================================================
// Pure-Go RFC 6386 Lossy VP8 Keyframe WebP Encoder (with VP8X+ALPH Alpha)
// ============================================================================

const (
	vp8PredDC = iota
	vp8PredTM
	vp8PredVE
	vp8PredHE
	vp8PredRD
	vp8PredVR
	vp8PredLD
	vp8PredVL
	vp8PredHD
	vp8PredHU
)

const (
	vp8PlaneY1WithY2 = 0
	vp8PlaneY2       = 1
	vp8PlaneUV       = 2
	vp8PlaneY1SansY2 = 3
)

var (
	vp8Zigzag = [16]uint8{0, 1, 4, 8, 5, 2, 3, 6, 9, 12, 13, 10, 7, 11, 14, 15}
	vp8Bands  = [17]uint8{0, 1, 2, 3, 6, 4, 5, 6, 6, 6, 6, 6, 6, 6, 6, 7, 0}

	vp8Cat3456 = [4][12]uint8{
		{173, 148, 140, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		{176, 155, 140, 135, 0, 0, 0, 0, 0, 0, 0, 0},
		{180, 157, 141, 134, 130, 0, 0, 0, 0, 0, 0, 0},
		{254, 254, 243, 230, 196, 177, 153, 140, 133, 130, 129, 0},
	}
	vp8CatBits = [4]int{3, 4, 5, 11}

	// RFC 6386 Section 14.1 dequantization tables.
	vp8DequantDC = [128]uint16{
		4, 5, 6, 7, 8, 9, 10, 10,
		11, 12, 13, 14, 15, 16, 17, 17,
		18, 19, 20, 20, 21, 21, 22, 22,
		23, 23, 24, 25, 25, 26, 27, 28,
		29, 30, 31, 32, 33, 34, 35, 36,
		37, 37, 38, 39, 40, 41, 42, 43,
		44, 45, 46, 46, 47, 48, 49, 50,
		51, 52, 53, 54, 55, 56, 57, 58,
		59, 60, 61, 62, 63, 64, 65, 66,
		67, 68, 69, 70, 71, 72, 73, 74,
		75, 76, 76, 77, 78, 79, 80, 81,
		82, 83, 84, 85, 86, 87, 88, 89,
		91, 93, 95, 96, 98, 100, 101, 102,
		104, 106, 108, 110, 112, 114, 116, 118,
		122, 124, 126, 128, 130, 132, 134, 136,
		138, 140, 143, 145, 148, 151, 154, 157,
	}
	vp8DequantAC = [128]uint16{
		4, 5, 6, 7, 8, 9, 10, 11,
		12, 13, 14, 15, 16, 17, 18, 19,
		20, 21, 22, 23, 24, 25, 26, 27,
		28, 29, 30, 31, 32, 33, 34, 35,
		36, 37, 38, 39, 40, 41, 42, 43,
		44, 45, 46, 47, 48, 49, 50, 51,
		52, 53, 54, 55, 56, 57, 58, 60,
		62, 64, 66, 68, 70, 72, 74, 76,
		78, 80, 82, 84, 86, 88, 90, 92,
		94, 96, 98, 100, 102, 104, 106, 108,
		110, 112, 114, 116, 119, 122, 125, 128,
		131, 134, 137, 140, 143, 146, 149, 152,
		155, 158, 161, 164, 167, 170, 173, 177,
		181, 185, 189, 193, 197, 201, 205, 209,
		213, 217, 221, 225, 229, 234, 239, 245,
		249, 254, 259, 264, 269, 274, 279, 284,
	}

	// RFC 6386 Section 11.5 I4x4 intra-mode context probabilities.
	vp8Pred4Prob = [10][10][9]uint8{
		{
			{231, 120, 48, 89, 115, 113, 120, 152, 112},
			{152, 179, 64, 126, 170, 118, 46, 70, 95},
			{175, 69, 143, 80, 85, 82, 72, 155, 103},
			{56, 58, 10, 171, 218, 189, 17, 13, 152},
			{114, 26, 17, 163, 44, 195, 21, 10, 173},
			{121, 24, 80, 195, 26, 62, 44, 64, 85},
			{144, 71, 10, 38, 171, 213, 144, 34, 26},
			{170, 46, 55, 19, 136, 160, 33, 206, 71},
			{63, 20, 8, 114, 114, 208, 12, 9, 226},
			{81, 40, 11, 96, 182, 84, 29, 16, 36},
		},
		{
			{134, 183, 89, 137, 98, 101, 106, 165, 148},
			{72, 187, 100, 130, 157, 111, 32, 75, 80},
			{66, 102, 167, 99, 74, 62, 40, 234, 128},
			{41, 53, 9, 178, 241, 141, 26, 8, 107},
			{74, 43, 26, 146, 73, 166, 49, 23, 157},
			{65, 38, 105, 160, 51, 52, 31, 115, 128},
			{104, 79, 12, 27, 217, 255, 87, 17, 7},
			{87, 68, 71, 44, 114, 51, 15, 186, 23},
			{47, 41, 14, 110, 182, 183, 21, 17, 194},
			{66, 45, 25, 102, 197, 189, 23, 18, 22},
		},
		{
			{88, 88, 147, 150, 42, 46, 45, 196, 205},
			{43, 97, 183, 117, 85, 38, 35, 179, 61},
			{39, 53, 200, 87, 26, 21, 43, 232, 171},
			{56, 34, 51, 104, 114, 102, 29, 93, 77},
			{39, 28, 85, 171, 58, 165, 90, 98, 64},
			{34, 22, 116, 206, 23, 34, 43, 166, 73},
			{107, 54, 32, 26, 51, 1, 81, 43, 31},
			{68, 25, 106, 22, 64, 171, 36, 225, 114},
			{34, 19, 21, 102, 132, 188, 16, 76, 124},
			{62, 18, 78, 95, 85, 57, 50, 48, 51},
		},
		{
			{193, 101, 35, 159, 215, 111, 89, 46, 111},
			{60, 148, 31, 172, 219, 228, 21, 18, 111},
			{112, 113, 77, 85, 179, 255, 38, 120, 114},
			{40, 42, 1, 196, 245, 209, 10, 25, 109},
			{88, 43, 29, 140, 166, 213, 37, 43, 154},
			{61, 63, 30, 155, 67, 45, 68, 1, 209},
			{100, 80, 8, 43, 154, 1, 51, 26, 71},
			{142, 78, 78, 16, 255, 128, 34, 197, 171},
			{41, 40, 5, 102, 211, 183, 4, 1, 221},
			{51, 50, 17, 168, 209, 192, 23, 25, 82},
		},
		{
			{138, 31, 36, 171, 27, 166, 38, 44, 229},
			{67, 87, 58, 169, 82, 115, 26, 59, 179},
			{63, 59, 90, 180, 59, 166, 93, 73, 154},
			{40, 40, 21, 116, 143, 209, 34, 39, 175},
			{47, 15, 16, 183, 34, 223, 49, 45, 183},
			{46, 17, 33, 183, 6, 98, 15, 32, 183},
			{57, 46, 22, 24, 128, 1, 54, 17, 37},
			{65, 32, 73, 115, 28, 128, 23, 128, 205},
			{40, 3, 9, 115, 51, 192, 18, 6, 223},
			{87, 37, 9, 115, 59, 77, 64, 21, 47},
		},
		{
			{104, 55, 44, 218, 9, 54, 53, 130, 226},
			{64, 90, 70, 205, 40, 41, 23, 26, 57},
			{54, 57, 112, 184, 5, 41, 38, 166, 213},
			{30, 34, 26, 133, 152, 116, 10, 32, 134},
			{39, 19, 53, 221, 26, 114, 32, 73, 255},
			{31, 9, 65, 234, 2, 15, 1, 118, 73},
			{75, 32, 12, 51, 192, 255, 160, 43, 51},
			{88, 31, 35, 67, 102, 85, 55, 186, 85},
			{56, 21, 23, 111, 59, 205, 45, 37, 192},
			{55, 38, 70, 124, 73, 102, 1, 34, 98},
		},
		{
			{125, 98, 42, 88, 104, 85, 117, 175, 82},
			{95, 84, 53, 89, 128, 100, 113, 101, 45},
			{75, 79, 123, 47, 51, 128, 81, 171, 1},
			{57, 17, 5, 71, 102, 57, 53, 41, 49},
			{38, 33, 13, 121, 57, 73, 26, 1, 85},
			{41, 10, 67, 138, 77, 110, 90, 47, 114},
			{115, 21, 2, 10, 102, 255, 166, 23, 6},
			{101, 29, 16, 10, 85, 128, 101, 196, 26},
			{57, 18, 10, 102, 102, 213, 34, 20, 43},
			{117, 20, 15, 36, 163, 128, 68, 1, 26},
		},
		{
			{102, 61, 71, 37, 34, 53, 31, 243, 192},
			{69, 60, 71, 38, 73, 119, 28, 222, 37},
			{68, 45, 128, 34, 1, 47, 11, 245, 171},
			{62, 17, 19, 70, 146, 85, 55, 62, 70},
			{37, 43, 37, 154, 100, 163, 85, 160, 1},
			{63, 9, 92, 136, 28, 64, 32, 201, 85},
			{75, 15, 9, 9, 64, 255, 184, 119, 16},
			{86, 6, 28, 5, 64, 255, 25, 248, 1},
			{56, 8, 17, 132, 137, 255, 55, 116, 128},
			{58, 15, 20, 82, 135, 57, 26, 121, 40},
		},
		{
			{164, 50, 31, 137, 154, 133, 25, 35, 218},
			{51, 103, 44, 131, 131, 123, 31, 6, 158},
			{86, 40, 64, 135, 148, 224, 45, 183, 128},
			{22, 26, 17, 131, 240, 154, 14, 1, 209},
			{45, 16, 21, 91, 64, 222, 7, 1, 197},
			{56, 21, 39, 155, 60, 138, 23, 102, 213},
			{83, 12, 13, 54, 192, 255, 68, 47, 28},
			{85, 26, 85, 85, 128, 128, 32, 146, 171},
			{18, 11, 7, 63, 144, 171, 4, 4, 246},
			{35, 27, 10, 146, 174, 171, 12, 26, 128},
		},
		{
			{190, 80, 35, 99, 180, 80, 126, 54, 45},
			{85, 126, 47, 87, 176, 51, 41, 20, 32},
			{101, 75, 128, 139, 118, 146, 116, 128, 85},
			{56, 41, 15, 176, 236, 85, 37, 9, 62},
			{71, 30, 17, 119, 118, 255, 17, 18, 138},
			{101, 38, 60, 138, 55, 70, 43, 26, 142},
			{146, 36, 19, 30, 171, 255, 97, 27, 20},
			{138, 45, 61, 62, 219, 1, 81, 188, 64},
			{32, 41, 20, 117, 151, 142, 20, 21, 163},
			{112, 19, 12, 61, 195, 128, 48, 4, 24},
		},
	}

	// RFC 6386 Section 13.4 coefficient probability update probabilities.
	vp8CoeffUpdateProbs = [4][8][3][11]uint8{
		{
			{{255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{176, 246, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {223, 241, 252, 255, 255, 255, 255, 255, 255, 255, 255}, {249, 253, 253, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 244, 252, 255, 255, 255, 255, 255, 255, 255, 255}, {234, 254, 254, 255, 255, 255, 255, 255, 255, 255, 255}, {253, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 246, 254, 255, 255, 255, 255, 255, 255, 255, 255}, {239, 253, 254, 255, 255, 255, 255, 255, 255, 255, 255}, {254, 255, 254, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 248, 254, 255, 255, 255, 255, 255, 255, 255, 255}, {251, 255, 254, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 253, 254, 255, 255, 255, 255, 255, 255, 255, 255}, {251, 254, 254, 255, 255, 255, 255, 255, 255, 255, 255}, {254, 255, 254, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 254, 253, 255, 254, 255, 255, 255, 255, 255, 255}, {250, 255, 254, 255, 254, 255, 255, 255, 255, 255, 255}, {254, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
		},
		{
			{{217, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {225, 252, 241, 253, 255, 255, 254, 255, 255, 255, 255}, {234, 250, 241, 250, 253, 255, 253, 254, 255, 255, 255}},
			{{255, 254, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {223, 254, 254, 255, 255, 255, 255, 255, 255, 255, 255}, {238, 253, 254, 254, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 248, 254, 255, 255, 255, 255, 255, 255, 255, 255}, {249, 254, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 253, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {247, 254, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 253, 254, 255, 255, 255, 255, 255, 255, 255, 255}, {252, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 254, 254, 255, 255, 255, 255, 255, 255, 255, 255}, {253, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 254, 253, 255, 255, 255, 255, 255, 255, 255, 255}, {250, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {254, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
		},
		{
			{{186, 251, 250, 255, 255, 255, 255, 255, 255, 255, 255}, {234, 251, 244, 254, 255, 255, 255, 255, 255, 255, 255}, {251, 251, 243, 253, 254, 255, 254, 255, 255, 255, 255}},
			{{255, 253, 254, 255, 255, 255, 255, 255, 255, 255, 255}, {236, 253, 254, 255, 255, 255, 255, 255, 255, 255, 255}, {251, 253, 253, 254, 254, 255, 255, 255, 255, 255, 255}},
			{{255, 254, 254, 255, 255, 255, 255, 255, 255, 255, 255}, {254, 254, 254, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 254, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {254, 254, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {254, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {254, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
		},
		{
			{{248, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {250, 254, 252, 254, 255, 255, 255, 255, 255, 255, 255}, {248, 254, 249, 253, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 253, 253, 255, 255, 255, 255, 255, 255, 255, 255}, {246, 253, 253, 255, 255, 255, 255, 255, 255, 255, 255}, {252, 254, 251, 254, 254, 255, 255, 255, 255, 255, 255}},
			{{255, 254, 252, 255, 255, 255, 255, 255, 255, 255, 255}, {248, 254, 253, 255, 255, 255, 255, 255, 255, 255, 255}, {253, 255, 254, 254, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 251, 254, 255, 255, 255, 255, 255, 255, 255, 255}, {245, 251, 254, 255, 255, 255, 255, 255, 255, 255, 255}, {253, 253, 254, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 251, 253, 255, 255, 255, 255, 255, 255, 255, 255}, {252, 253, 254, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 254, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 252, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {249, 255, 254, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 254, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 255, 253, 255, 255, 255, 255, 255, 255, 255, 255}, {250, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
			{{255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {254, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}, {255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255}},
		},
	}

	// RFC 6386 Section 13.5 default coefficient token probabilities.
	vp8CoeffProbs = [4][8][3][11]uint8{
		{
			{{128, 128, 128, 128, 128, 128, 128, 128, 128, 128, 128}, {128, 128, 128, 128, 128, 128, 128, 128, 128, 128, 128}, {128, 128, 128, 128, 128, 128, 128, 128, 128, 128, 128}},
			{{253, 136, 254, 255, 228, 219, 128, 128, 128, 128, 128}, {189, 129, 242, 255, 227, 213, 255, 219, 128, 128, 128}, {106, 126, 227, 252, 214, 209, 255, 255, 128, 128, 128}},
			{{1, 98, 248, 255, 236, 226, 255, 255, 128, 128, 128}, {181, 133, 238, 254, 221, 234, 255, 154, 128, 128, 128}, {78, 134, 202, 247, 198, 180, 255, 219, 128, 128, 128}},
			{{1, 185, 249, 255, 243, 255, 128, 128, 128, 128, 128}, {184, 150, 247, 255, 236, 224, 128, 128, 128, 128, 128}, {77, 110, 216, 255, 236, 230, 128, 128, 128, 128, 128}},
			{{1, 101, 251, 255, 241, 255, 128, 128, 128, 128, 128}, {170, 139, 241, 252, 236, 209, 255, 255, 128, 128, 128}, {37, 116, 196, 243, 228, 255, 255, 255, 128, 128, 128}},
			{{1, 204, 254, 255, 245, 255, 128, 128, 128, 128, 128}, {207, 160, 250, 255, 238, 128, 128, 128, 128, 128, 128}, {102, 103, 231, 255, 211, 171, 128, 128, 128, 128, 128}},
			{{1, 152, 252, 255, 240, 255, 128, 128, 128, 128, 128}, {177, 135, 243, 255, 234, 225, 128, 128, 128, 128, 128}, {80, 129, 211, 255, 194, 224, 128, 128, 128, 128, 128}},
			{{1, 1, 255, 128, 128, 128, 128, 128, 128, 128, 128}, {246, 1, 255, 128, 128, 128, 128, 128, 128, 128, 128}, {255, 128, 128, 128, 128, 128, 128, 128, 128, 128, 128}},
		},
		{
			{{198, 35, 237, 223, 193, 187, 162, 160, 145, 155, 62}, {131, 45, 198, 221, 172, 176, 220, 157, 252, 221, 1}, {68, 47, 146, 208, 149, 167, 221, 162, 255, 223, 128}},
			{{1, 149, 241, 255, 221, 224, 255, 255, 128, 128, 128}, {184, 141, 234, 253, 222, 220, 255, 199, 128, 128, 128}, {81, 99, 181, 242, 176, 190, 249, 202, 255, 255, 128}},
			{{1, 129, 232, 253, 214, 197, 242, 196, 255, 255, 128}, {99, 121, 210, 250, 201, 198, 255, 202, 128, 128, 128}, {23, 91, 163, 242, 170, 187, 247, 210, 255, 255, 128}},
			{{1, 200, 246, 255, 234, 255, 128, 128, 128, 128, 128}, {109, 178, 241, 255, 231, 245, 255, 255, 128, 128, 128}, {44, 130, 201, 253, 205, 192, 255, 255, 128, 128, 128}},
			{{1, 132, 239, 251, 219, 209, 255, 165, 128, 128, 128}, {94, 136, 225, 251, 218, 190, 255, 255, 128, 128, 128}, {22, 100, 174, 245, 186, 161, 255, 199, 128, 128, 128}},
			{{1, 182, 249, 255, 232, 235, 128, 128, 128, 128, 128}, {124, 143, 241, 255, 227, 234, 128, 128, 128, 128, 128}, {35, 77, 181, 251, 193, 211, 255, 205, 128, 128, 128}},
			{{1, 157, 247, 255, 236, 231, 255, 255, 128, 128, 128}, {121, 141, 235, 255, 225, 227, 255, 255, 128, 128, 128}, {45, 99, 188, 251, 195, 217, 255, 224, 128, 128, 128}},
			{{1, 1, 251, 255, 213, 255, 128, 128, 128, 128, 128}, {203, 1, 248, 255, 255, 128, 128, 128, 128, 128, 128}, {137, 1, 177, 255, 224, 255, 128, 128, 128, 128, 128}},
		},
		{
			{{253, 9, 248, 251, 207, 208, 255, 192, 128, 128, 128}, {175, 13, 224, 243, 193, 185, 249, 198, 255, 255, 128}, {73, 17, 171, 221, 161, 179, 236, 167, 255, 234, 128}},
			{{1, 95, 247, 253, 212, 183, 255, 255, 128, 128, 128}, {239, 90, 244, 250, 211, 209, 255, 255, 128, 128, 128}, {155, 77, 195, 248, 188, 195, 255, 255, 128, 128, 128}},
			{{1, 24, 239, 251, 218, 219, 255, 205, 128, 128, 128}, {201, 51, 219, 255, 196, 186, 128, 128, 128, 128, 128}, {69, 46, 190, 239, 201, 218, 255, 228, 128, 128, 128}},
			{{1, 191, 251, 255, 255, 128, 128, 128, 128, 128, 128}, {223, 165, 249, 255, 213, 255, 128, 128, 128, 128, 128}, {141, 124, 248, 255, 255, 128, 128, 128, 128, 128, 128}},
			{{1, 16, 248, 255, 255, 128, 128, 128, 128, 128, 128}, {190, 36, 230, 255, 236, 255, 128, 128, 128, 128, 128}, {149, 1, 255, 128, 128, 128, 128, 128, 128, 128, 128}},
			{{1, 226, 255, 128, 128, 128, 128, 128, 128, 128, 128}, {247, 192, 255, 128, 128, 128, 128, 128, 128, 128, 128}, {240, 128, 255, 128, 128, 128, 128, 128, 128, 128, 128}},
			{{1, 134, 252, 255, 255, 128, 128, 128, 128, 128, 128}, {213, 62, 250, 255, 255, 128, 128, 128, 128, 128, 128}, {55, 93, 255, 128, 128, 128, 128, 128, 128, 128, 128}},
			{{128, 128, 128, 128, 128, 128, 128, 128, 128, 128, 128}, {128, 128, 128, 128, 128, 128, 128, 128, 128, 128, 128}, {128, 128, 128, 128, 128, 128, 128, 128, 128, 128, 128}},
		},
		{
			{{202, 24, 213, 235, 186, 191, 220, 160, 240, 175, 255}, {126, 38, 182, 232, 169, 184, 228, 174, 255, 187, 128}, {61, 46, 138, 219, 151, 178, 240, 170, 255, 216, 128}},
			{{1, 112, 230, 250, 199, 191, 247, 159, 255, 255, 128}, {166, 109, 228, 252, 211, 215, 255, 174, 128, 128, 128}, {39, 77, 162, 232, 172, 180, 245, 178, 255, 255, 128}},
			{{1, 52, 220, 246, 198, 199, 249, 220, 255, 255, 128}, {124, 74, 191, 243, 183, 193, 250, 221, 255, 255, 128}, {24, 71, 130, 219, 154, 170, 243, 182, 255, 255, 128}},
			{{1, 182, 225, 249, 219, 240, 255, 224, 128, 128, 128}, {149, 150, 226, 252, 216, 205, 255, 171, 128, 128, 128}, {28, 108, 170, 242, 183, 194, 254, 223, 255, 255, 128}},
			{{1, 81, 230, 252, 204, 203, 255, 192, 128, 128, 128}, {123, 102, 209, 247, 188, 196, 255, 233, 128, 128, 128}, {20, 95, 153, 243, 164, 173, 255, 203, 128, 128, 128}},
			{{1, 222, 248, 255, 216, 213, 128, 128, 128, 128, 128}, {168, 175, 246, 252, 235, 205, 255, 255, 128, 128, 128}, {47, 116, 215, 255, 211, 212, 255, 255, 128, 128, 128}},
			{{1, 121, 236, 253, 212, 214, 255, 255, 128, 128, 128}, {141, 84, 213, 252, 201, 202, 255, 219, 128, 128, 128}, {42, 80, 160, 240, 162, 185, 255, 205, 128, 128, 128}},
			{{1, 1, 255, 128, 128, 128, 128, 128, 128, 128, 128}, {244, 1, 255, 128, 128, 128, 128, 128, 128, 128, 128}, {238, 1, 255, 128, 128, 128, 128, 128, 128, 128, 128}},
		},
	}
)

type vp8BoolEncoder struct {
	buf      []byte
	rangeVal uint32
	bottom   uint32
	bitCount int
}

func newVP8BoolEncoder(initCap int) vp8BoolEncoder {
	return vp8BoolEncoder{
		buf:      make([]byte, 0, initCap),
		rangeVal: 255,
		bottom:   0,
		bitCount: 24,
	}
}

func (e *vp8BoolEncoder) addCarry() {
	for i := len(e.buf) - 1; i >= 0; i-- {
		e.buf[i]++
		if e.buf[i] != 0 {
			break
		}
	}
}

func (e *vp8BoolEncoder) writeBit(bit uint8, prob uint8) {
	split := 1 + (((e.rangeVal - 1) * uint32(prob)) >> 8)
	if bit != 0 {
		e.bottom += split
		e.rangeVal -= split
	} else {
		e.rangeVal = split
	}
	for e.rangeVal < 128 {
		e.rangeVal <<= 1
		if e.bottom&(1<<31) != 0 {
			e.addCarry()
		}
		e.bottom <<= 1
		e.bitCount--
		if e.bitCount == 0 {
			e.buf = append(e.buf, byte(e.bottom>>24))
			e.bottom &= (1 << 24) - 1
			e.bitCount = 8
		}
	}
}

func (e *vp8BoolEncoder) writeUint(val uint32, n uint8) {
	for i := int(n) - 1; i >= 0; i-- {
		e.writeBit(uint8((val>>uint(i))&1), 128)
	}
}

func (e *vp8BoolEncoder) flush() []byte {
	c := e.bitCount
	v := e.bottom
	if v&(1<<uint(32-c)) != 0 {
		e.addCarry()
	}
	v <<= uint(c & 7)
	c >>= 3
	for c > 0 {
		v <<= 8
		c--
	}
	for i := 0; i < 4; i++ {
		e.buf = append(e.buf, byte(v>>24))
		v <<= 8
	}
	return e.buf
}

func vp8Clip8(v int32) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

// vp8ForwardDCT4 computes the integer 4x4 forward DCT matching RFC 6386 / libwebp.
func vp8ForwardDCT4(res *[16]int32, out *[16]int32) {
	var tmp [16]int32
	for i := 0; i < 4; i++ {
		r := res[i*4 : i*4+4]
		a0 := r[0] + r[3]
		a1 := r[1] + r[2]
		a2 := r[1] - r[2]
		a3 := r[0] - r[3]
		tmp[i*4+0] = (a0 + a1) * 8
		tmp[i*4+1] = (a2*2217 + a3*5352 + 1812) >> 9
		tmp[i*4+2] = (a0 - a1) * 8
		tmp[i*4+3] = (a3*2217 - a2*5352 + 937) >> 9
	}
	for i := 0; i < 4; i++ {
		a0 := tmp[0+i] + tmp[12+i]
		a1 := tmp[4+i] + tmp[8+i]
		a2 := tmp[4+i] - tmp[8+i]
		a3 := tmp[0+i] - tmp[12+i]
		out[0+i] = (a0 + a1 + 7) >> 4
		c1 := (a2*2217 + a3*5352 + 12000) >> 16
		if a3 != 0 {
			c1++
		}
		out[4+i] = c1
		out[8+i] = (a0 - a1 + 7) >> 4
		out[12+i] = (a3*2217 - a2*5352 + 51000) >> 16
	}
}

// vp8InverseDCT4 adds the RFC 6386 Section 14.3 exact inverse 4x4 DCT of dequantized
// coefficients onto ybr[y..y+3][x..x+3].
func vp8InverseDCT4(ybr *[26][32]uint8, y, x int, deq *[16]int32) {
	const (
		c1 = 85627
		c2 = 35468
	)
	var m [4][4]int32
	for i := 0; i < 4; i++ {
		a := deq[i+0] + deq[i+8]
		b := deq[i+0] - deq[i+8]
		c := (deq[i+4]*c2)>>16 - (deq[i+12]*c1)>>16
		d := (deq[i+4]*c1)>>16 + (deq[i+12]*c2)>>16
		m[i][0] = a + d
		m[i][1] = b + c
		m[i][2] = b - c
		m[i][3] = a - d
	}
	for j := 0; j < 4; j++ {
		dc := m[0][j] + 4
		a := dc + m[2][j]
		b := dc - m[2][j]
		c := (m[1][j]*c2)>>16 - (m[3][j]*c1)>>16
		d := (m[1][j]*c1)>>16 + (m[3][j]*c2)>>16
		ybr[y+j][x+0] = vp8Clip8(int32(ybr[y+j][x+0]) + (a+d)>>3)
		ybr[y+j][x+1] = vp8Clip8(int32(ybr[y+j][x+1]) + (b+c)>>3)
		ybr[y+j][x+2] = vp8Clip8(int32(ybr[y+j][x+2]) + (b-c)>>3)
		ybr[y+j][x+3] = vp8Clip8(int32(ybr[y+j][x+3]) + (a-d)>>3)
	}
}

// vp8ForwardWHT16 computes the 2nd-order 4x4 Walsh-Hadamard transform over 16 Y1 DC values.
func vp8ForwardWHT16(in *[16]int32, out *[16]int32) {
	var m [16]int32
	for i := 0; i < 4; i++ {
		r := in[i*4 : i*4+4]
		a0 := r[0] + r[3]
		a1 := r[1] + r[2]
		a2 := r[1] - r[2]
		a3 := r[0] - r[3]
		m[i*4+0] = a0 + a1
		m[i*4+1] = a3 + a2
		m[i*4+2] = a0 - a1
		m[i*4+3] = a3 - a2
	}
	roundDiv2 := func(v int32) int32 {
		if v >= 0 {
			return (v + 1) >> 1
		}
		return -((-v + 1) >> 1)
	}
	for i := 0; i < 4; i++ {
		a0 := m[0+i] + m[12+i]
		a1 := m[4+i] + m[8+i]
		a2 := m[4+i] - m[8+i]
		a3 := m[0+i] - m[12+i]
		out[0+i] = roundDiv2(a0 + a1)
		out[4+i] = roundDiv2(a3 + a2)
		out[8+i] = roundDiv2(a0 - a1)
		out[12+i] = roundDiv2(a3 - a2)
	}
}

// vp8InverseWHT16 matches RFC 6386 Section 14.4 / golang.org/x/image/vp8 inverseWHT16 bit-for-bit.
func vp8InverseWHT16(deq *[16]int32, outDC *[16]int32) {
	var m [16]int32
	for i := 0; i < 4; i++ {
		a0 := deq[0+i] + deq[12+i]
		a1 := deq[4+i] + deq[8+i]
		a2 := deq[4+i] - deq[8+i]
		a3 := deq[0+i] - deq[12+i]
		m[0+i] = a0 + a1
		m[8+i] = a0 - a1
		m[4+i] = a3 + a2
		m[12+i] = a3 - a2
	}
	for i := 0; i < 4; i++ {
		dc := m[0+i*4] + 3
		a0 := dc + m[3+i*4]
		a1 := m[1+i*4] + m[2+i*4]
		a2 := m[1+i*4] - m[2+i*4]
		a3 := dc - m[3+i*4]
		outDC[i*4+0] = int32(int16((a0 + a1) >> 3))
		outDC[i*4+1] = int32(int16((a3 + a2) >> 3))
		outDC[i*4+2] = int32(int16((a0 - a1) >> 3))
		outDC[i*4+3] = int32(int16((a3 - a2) >> 3))
	}
}

func vp8QuantizeBlock(coeff *[16]int32, qDC, qAC int32, skipDC bool, levels *[16]int16, deq *[16]int32) {
	start := 0
	if skipDC {
		start = 1
		levels[0] = 0
	}
	for i := start; i < 16; i++ {
		q := qAC
		bias := (q * 3) / 8
		if i == 0 {
			q = qDC
			bias = q / 2
		}
		c := coeff[i]
		sign := int32(1)
		if c < 0 {
			sign = -1
			c = -c
		}
		lvl := (c + bias) / q
		if lvl > 2047 {
			lvl = 2047
		}
		levels[i] = int16(sign * lvl)
		deq[i] = sign * lvl * q
	}
}

func vp8EncodeResiduals4(enc *vp8BoolEncoder, plane int, ctx uint8, levels *[16]int16, skipFirst bool) uint8 {
	start := 0
	if skipFirst {
		start = 1
	}
	lastNZ := -1
	for n := 15; n >= start; n-- {
		if levels[vp8Zigzag[n]] != 0 {
			lastNZ = n
			break
		}
	}
	prob := &vp8CoeffProbs[plane]
	if lastNZ < 0 {
		enc.writeBit(0, prob[vp8Bands[start]][ctx][0])
		return 0
	}

	prevCtx := ctx
	prevZero := false
	for n := start; n <= lastNZ; n++ {
		p := &prob[vp8Bands[n]][prevCtx]
		if !prevZero {
			enc.writeBit(1, p[0])
		}
		v := int32(levels[vp8Zigzag[n]])
		if v == 0 {
			enc.writeBit(0, p[1])
			prevCtx = 0
			prevZero = true
			continue
		}
		enc.writeBit(1, p[1])
		prevZero = false
		sign := uint8(0)
		if v < 0 {
			sign = 1
			v = -v
		}
		if v == 1 {
			enc.writeBit(0, p[2])
			prevCtx = 1
		} else {
			enc.writeBit(1, p[2])
			if v <= 4 {
				enc.writeBit(0, p[3])
				if v == 2 {
					enc.writeBit(0, p[4])
				} else {
					enc.writeBit(1, p[4])
					enc.writeBit(uint8(v-3), p[5])
				}
			} else if v <= 10 {
				enc.writeBit(1, p[3])
				enc.writeBit(0, p[6])
				if v <= 6 {
					enc.writeBit(0, p[7])
					enc.writeBit(uint8(v-5), 159)
				} else {
					enc.writeBit(1, p[7])
					rem := uint32(v - 7)
					enc.writeBit(uint8((rem>>1)&1), 165)
					enc.writeBit(uint8(rem&1), 145)
				}
			} else {
				enc.writeBit(1, p[3])
				enc.writeBit(1, p[6])
				var cat uint32
				switch {
				case v <= 18:
					cat = 0
				case v <= 34:
					cat = 1
				case v <= 66:
					cat = 2
				default:
					cat = 3
				}
				b1 := uint8((cat >> 1) & 1)
				b0 := uint8(cat & 1)
				enc.writeBit(b1, p[8])
				enc.writeBit(b0, p[9+b1])
				base := int32(3 + (8 << cat))
				rem := uint32(v - base)
				tab := &vp8Cat3456[cat]
				nb := vp8CatBits[cat]
				for i := 0; i < nb; i++ {
					enc.writeBit(uint8((rem>>uint(nb-1-i))&1), tab[i])
				}
			}
			prevCtx = 2
		}
		enc.writeBit(sign, 128)
	}
	if lastNZ < 15 {
		enc.writeBit(0, prob[vp8Bands[lastNZ+1]][prevCtx][0])
	}
	return 1
}

func vp8Predict16(ybr *[26][32]uint8, mbx, mby int, mode uint8) {
	const y, x = 1, 8
	switch mode {
	case vp8PredDC:
		var avg uint8
		switch {
		case mbx == 0 && mby == 0:
			avg = 0x80
		case mbx == 0:
			sum := uint32(8)
			for i := 0; i < 16; i++ {
				sum += uint32(ybr[y-1][x+i])
			}
			avg = uint8(sum / 16)
		case mby == 0:
			sum := uint32(8)
			for j := 0; j < 16; j++ {
				sum += uint32(ybr[y+j][x-1])
			}
			avg = uint8(sum / 16)
		default:
			sum := uint32(16)
			for i := 0; i < 16; i++ {
				sum += uint32(ybr[y-1][x+i])
			}
			for j := 0; j < 16; j++ {
				sum += uint32(ybr[y+j][x-1])
			}
			avg = uint8(sum / 32)
		}
		for j := 0; j < 16; j++ {
			for i := 0; i < 16; i++ {
				ybr[y+j][x+i] = avg
			}
		}
	case vp8PredTM:
		delta0 := -int32(ybr[y-1][x-1])
		for j := 0; j < 16; j++ {
			delta1 := delta0 + int32(ybr[y+j][x-1])
			for i := 0; i < 16; i++ {
				ybr[y+j][x+i] = vp8Clip8(delta1 + int32(ybr[y-1][x+i]))
			}
		}
	case vp8PredVE:
		for j := 0; j < 16; j++ {
			copy(ybr[y+j][x:x+16], ybr[y-1][x:x+16])
		}
	case vp8PredHE:
		for j := 0; j < 16; j++ {
			v := ybr[y+j][x-1]
			for i := 0; i < 16; i++ {
				ybr[y+j][x+i] = v
			}
		}
	}
}

func vp8Predict8(ybr *[26][32]uint8, y, x, mbx, mby int, mode uint8) {
	switch mode {
	case vp8PredDC:
		var avg uint8
		switch {
		case mbx == 0 && mby == 0:
			avg = 0x80
		case mbx == 0:
			sum := uint32(4)
			for i := 0; i < 8; i++ {
				sum += uint32(ybr[y-1][x+i])
			}
			avg = uint8(sum / 8)
		case mby == 0:
			sum := uint32(4)
			for j := 0; j < 8; j++ {
				sum += uint32(ybr[y+j][x-1])
			}
			avg = uint8(sum / 8)
		default:
			sum := uint32(8)
			for i := 0; i < 8; i++ {
				sum += uint32(ybr[y-1][x+i])
			}
			for j := 0; j < 8; j++ {
				sum += uint32(ybr[y+j][x-1])
			}
			avg = uint8(sum / 16)
		}
		for j := 0; j < 8; j++ {
			for i := 0; i < 8; i++ {
				ybr[y+j][x+i] = avg
			}
		}
	case vp8PredTM:
		delta0 := -int32(ybr[y-1][x-1])
		for j := 0; j < 8; j++ {
			delta1 := delta0 + int32(ybr[y+j][x-1])
			for i := 0; i < 8; i++ {
				ybr[y+j][x+i] = vp8Clip8(delta1 + int32(ybr[y-1][x+i]))
			}
		}
	case vp8PredVE:
		for j := 0; j < 8; j++ {
			copy(ybr[y+j][x:x+8], ybr[y-1][x:x+8])
		}
	case vp8PredHE:
		for j := 0; j < 8; j++ {
			v := ybr[y+j][x-1]
			for i := 0; i < 8; i++ {
				ybr[y+j][x+i] = v
			}
		}
	}
}

func vp8Predict4(ybr *[26][32]uint8, y, x int, mode uint8) {
	switch mode {
	case vp8PredDC:
		sum := uint32(4)
		for i := 0; i < 4; i++ {
			sum += uint32(ybr[y-1][x+i])
		}
		for j := 0; j < 4; j++ {
			sum += uint32(ybr[y+j][x-1])
		}
		avg := uint8(sum / 8)
		for j := 0; j < 4; j++ {
			for i := 0; i < 4; i++ {
				ybr[y+j][x+i] = avg
			}
		}
	case vp8PredTM:
		delta0 := -int32(ybr[y-1][x-1])
		for j := 0; j < 4; j++ {
			delta1 := delta0 + int32(ybr[y+j][x-1])
			for i := 0; i < 4; i++ {
				ybr[y+j][x+i] = vp8Clip8(delta1 + int32(ybr[y-1][x+i]))
			}
		}
	case vp8PredVE:
		a := int32(ybr[y-1][x-1])
		b := int32(ybr[y-1][x+0])
		c := int32(ybr[y-1][x+1])
		d := int32(ybr[y-1][x+2])
		e := int32(ybr[y-1][x+3])
		f := int32(ybr[y-1][x+4])
		abc := uint8((a + 2*b + c + 2) / 4)
		bcd := uint8((b + 2*c + d + 2) / 4)
		cde := uint8((c + 2*d + e + 2) / 4)
		def := uint8((d + 2*e + f + 2) / 4)
		for j := 0; j < 4; j++ {
			ybr[y+j][x+0], ybr[y+j][x+1], ybr[y+j][x+2], ybr[y+j][x+3] = abc, bcd, cde, def
		}
	case vp8PredHE:
		s := int32(ybr[y+3][x-1])
		r := int32(ybr[y+2][x-1])
		q := int32(ybr[y+1][x-1])
		p := int32(ybr[y+0][x-1])
		a := int32(ybr[y-1][x-1])
		apq := uint8((a + 2*p + q + 2) / 4)
		rqp := uint8((r + 2*q + p + 2) / 4)
		srq := uint8((s + 2*r + q + 2) / 4)
		ssr := uint8((s + 2*s + r + 2) / 4)
		for i := 0; i < 4; i++ {
			ybr[y+0][x+i] = apq
			ybr[y+1][x+i] = rqp
			ybr[y+2][x+i] = srq
			ybr[y+3][x+i] = ssr
		}
	case vp8PredRD:
		s := int32(ybr[y+3][x-1])
		r := int32(ybr[y+2][x-1])
		q := int32(ybr[y+1][x-1])
		p := int32(ybr[y+0][x-1])
		a := int32(ybr[y-1][x-1])
		b := int32(ybr[y-1][x+0])
		c := int32(ybr[y-1][x+1])
		d := int32(ybr[y-1][x+2])
		e := int32(ybr[y-1][x+3])
		srq := uint8((s + 2*r + q + 2) / 4)
		rqp := uint8((r + 2*q + p + 2) / 4)
		qpa := uint8((q + 2*p + a + 2) / 4)
		pab := uint8((p + 2*a + b + 2) / 4)
		abc := uint8((a + 2*b + c + 2) / 4)
		bcd := uint8((b + 2*c + d + 2) / 4)
		cde := uint8((c + 2*d + e + 2) / 4)
		ybr[y+0][x+0], ybr[y+0][x+1], ybr[y+0][x+2], ybr[y+0][x+3] = pab, abc, bcd, cde
		ybr[y+1][x+0], ybr[y+1][x+1], ybr[y+1][x+2], ybr[y+1][x+3] = qpa, pab, abc, bcd
		ybr[y+2][x+0], ybr[y+2][x+1], ybr[y+2][x+2], ybr[y+2][x+3] = rqp, qpa, pab, abc
		ybr[y+3][x+0], ybr[y+3][x+1], ybr[y+3][x+2], ybr[y+3][x+3] = srq, rqp, qpa, pab
	case vp8PredVR:
		r := int32(ybr[y+2][x-1])
		q := int32(ybr[y+1][x-1])
		p := int32(ybr[y+0][x-1])
		a := int32(ybr[y-1][x-1])
		b := int32(ybr[y-1][x+0])
		c := int32(ybr[y-1][x+1])
		d := int32(ybr[y-1][x+2])
		e := int32(ybr[y-1][x+3])
		ab := uint8((a + b + 1) / 2)
		bc := uint8((b + c + 1) / 2)
		cd := uint8((c + d + 1) / 2)
		de := uint8((d + e + 1) / 2)
		rqp := uint8((r + 2*q + p + 2) / 4)
		qpa := uint8((q + 2*p + a + 2) / 4)
		pab := uint8((p + 2*a + b + 2) / 4)
		abc := uint8((a + 2*b + c + 2) / 4)
		bcd := uint8((b + 2*c + d + 2) / 4)
		cde := uint8((c + 2*d + e + 2) / 4)
		ybr[y+0][x+0], ybr[y+0][x+1], ybr[y+0][x+2], ybr[y+0][x+3] = ab, bc, cd, de
		ybr[y+1][x+0], ybr[y+1][x+1], ybr[y+1][x+2], ybr[y+1][x+3] = pab, abc, bcd, cde
		ybr[y+2][x+0], ybr[y+2][x+1], ybr[y+2][x+2], ybr[y+2][x+3] = qpa, ab, bc, cd
		ybr[y+3][x+0], ybr[y+3][x+1], ybr[y+3][x+2], ybr[y+3][x+3] = rqp, pab, abc, bcd
	case vp8PredLD:
		a := int32(ybr[y-1][x+0])
		b := int32(ybr[y-1][x+1])
		c := int32(ybr[y-1][x+2])
		d := int32(ybr[y-1][x+3])
		e := int32(ybr[y-1][x+4])
		f := int32(ybr[y-1][x+5])
		g := int32(ybr[y-1][x+6])
		h := int32(ybr[y-1][x+7])
		abc := uint8((a + 2*b + c + 2) / 4)
		bcd := uint8((b + 2*c + d + 2) / 4)
		cde := uint8((c + 2*d + e + 2) / 4)
		def := uint8((d + 2*e + f + 2) / 4)
		efg := uint8((e + 2*f + g + 2) / 4)
		fgh := uint8((f + 2*g + h + 2) / 4)
		ghh := uint8((g + 2*h + h + 2) / 4)
		ybr[y+0][x+0], ybr[y+0][x+1], ybr[y+0][x+2], ybr[y+0][x+3] = abc, bcd, cde, def
		ybr[y+1][x+0], ybr[y+1][x+1], ybr[y+1][x+2], ybr[y+1][x+3] = bcd, cde, def, efg
		ybr[y+2][x+0], ybr[y+2][x+1], ybr[y+2][x+2], ybr[y+2][x+3] = cde, def, efg, fgh
		ybr[y+3][x+0], ybr[y+3][x+1], ybr[y+3][x+2], ybr[y+3][x+3] = def, efg, fgh, ghh
	case vp8PredVL:
		a := int32(ybr[y-1][x+0])
		b := int32(ybr[y-1][x+1])
		c := int32(ybr[y-1][x+2])
		d := int32(ybr[y-1][x+3])
		e := int32(ybr[y-1][x+4])
		f := int32(ybr[y-1][x+5])
		g := int32(ybr[y-1][x+6])
		h := int32(ybr[y-1][x+7])
		ab := uint8((a + b + 1) / 2)
		bc := uint8((b + c + 1) / 2)
		cd := uint8((c + d + 1) / 2)
		de := uint8((d + e + 1) / 2)
		abc := uint8((a + 2*b + c + 2) / 4)
		bcd := uint8((b + 2*c + d + 2) / 4)
		cde := uint8((c + 2*d + e + 2) / 4)
		def := uint8((d + 2*e + f + 2) / 4)
		efg := uint8((e + 2*f + g + 2) / 4)
		fgh := uint8((f + 2*g + h + 2) / 4)
		ybr[y+0][x+0], ybr[y+0][x+1], ybr[y+0][x+2], ybr[y+0][x+3] = ab, bc, cd, de
		ybr[y+1][x+0], ybr[y+1][x+1], ybr[y+1][x+2], ybr[y+1][x+3] = abc, bcd, cde, def
		ybr[y+2][x+0], ybr[y+2][x+1], ybr[y+2][x+2], ybr[y+2][x+3] = bc, cd, de, efg
		ybr[y+3][x+0], ybr[y+3][x+1], ybr[y+3][x+2], ybr[y+3][x+3] = bcd, cde, def, fgh
	case vp8PredHD:
		s := int32(ybr[y+3][x-1])
		r := int32(ybr[y+2][x-1])
		q := int32(ybr[y+1][x-1])
		p := int32(ybr[y+0][x-1])
		a := int32(ybr[y-1][x-1])
		b := int32(ybr[y-1][x+0])
		c := int32(ybr[y-1][x+1])
		d := int32(ybr[y-1][x+2])
		sr := uint8((s + r + 1) / 2)
		rq := uint8((r + q + 1) / 2)
		qp := uint8((q + p + 1) / 2)
		pa := uint8((p + a + 1) / 2)
		srq := uint8((s + 2*r + q + 2) / 4)
		rqp := uint8((r + 2*q + p + 2) / 4)
		qpa := uint8((q + 2*p + a + 2) / 4)
		pab := uint8((p + 2*a + b + 2) / 4)
		abc := uint8((a + 2*b + c + 2) / 4)
		bcd := uint8((b + 2*c + d + 2) / 4)
		ybr[y+0][x+0], ybr[y+0][x+1], ybr[y+0][x+2], ybr[y+0][x+3] = pa, pab, abc, bcd
		ybr[y+1][x+0], ybr[y+1][x+1], ybr[y+1][x+2], ybr[y+1][x+3] = qp, qpa, pa, pab
		ybr[y+2][x+0], ybr[y+2][x+1], ybr[y+2][x+2], ybr[y+2][x+3] = rq, rqp, qp, qpa
		ybr[y+3][x+0], ybr[y+3][x+1], ybr[y+3][x+2], ybr[y+3][x+3] = sr, srq, rq, rqp
	case vp8PredHU:
		s := int32(ybr[y+3][x-1])
		r := int32(ybr[y+2][x-1])
		q := int32(ybr[y+1][x-1])
		p := int32(ybr[y+0][x-1])
		pq := uint8((p + q + 1) / 2)
		qr := uint8((q + r + 1) / 2)
		rs := uint8((r + s + 1) / 2)
		pqr := uint8((p + 2*q + r + 2) / 4)
		qrs := uint8((q + 2*r + s + 2) / 4)
		rss := uint8((r + 2*s + s + 2) / 4)
		sss := uint8(s)
		ybr[y+0][x+0], ybr[y+0][x+1], ybr[y+0][x+2], ybr[y+0][x+3] = pq, pqr, qr, qrs
		ybr[y+1][x+0], ybr[y+1][x+1], ybr[y+1][x+2], ybr[y+1][x+3] = qr, qrs, rs, rss
		ybr[y+2][x+0], ybr[y+2][x+1], ybr[y+2][x+2], ybr[y+2][x+3] = rs, rss, sss, sss
		ybr[y+3][x+0], ybr[y+3][x+1], ybr[y+3][x+2], ybr[y+3][x+3] = sss, sss, sss, sss
	}
}

func vp8WriteModeY16(enc *vp8BoolEncoder, mode uint8) {
	switch mode {
	case vp8PredDC:
		enc.writeBit(0, 156)
		enc.writeBit(0, 163)
	case vp8PredVE:
		enc.writeBit(0, 156)
		enc.writeBit(1, 163)
	case vp8PredHE:
		enc.writeBit(1, 156)
		enc.writeBit(0, 128)
	case vp8PredTM:
		enc.writeBit(1, 156)
		enc.writeBit(1, 128)
	}
}

func vp8WriteModeC8(enc *vp8BoolEncoder, mode uint8) {
	switch mode {
	case vp8PredDC:
		enc.writeBit(0, 142)
	case vp8PredVE:
		enc.writeBit(1, 142)
		enc.writeBit(0, 114)
	case vp8PredHE:
		enc.writeBit(1, 142)
		enc.writeBit(1, 114)
		enc.writeBit(0, 183)
	case vp8PredTM:
		enc.writeBit(1, 142)
		enc.writeBit(1, 114)
		enc.writeBit(1, 183)
	}
}

func vp8WriteModeY4(enc *vp8BoolEncoder, prob *[9]uint8, mode uint8) {
	switch mode {
	case vp8PredDC:
		enc.writeBit(0, prob[0])
	case vp8PredTM:
		enc.writeBit(1, prob[0])
		enc.writeBit(0, prob[1])
	case vp8PredVE:
		enc.writeBit(1, prob[0])
		enc.writeBit(1, prob[1])
		enc.writeBit(0, prob[2])
	case vp8PredHE:
		enc.writeBit(1, prob[0])
		enc.writeBit(1, prob[1])
		enc.writeBit(1, prob[2])
		enc.writeBit(0, prob[3])
		enc.writeBit(0, prob[4])
	case vp8PredRD:
		enc.writeBit(1, prob[0])
		enc.writeBit(1, prob[1])
		enc.writeBit(1, prob[2])
		enc.writeBit(0, prob[3])
		enc.writeBit(1, prob[4])
		enc.writeBit(0, prob[5])
	case vp8PredVR:
		enc.writeBit(1, prob[0])
		enc.writeBit(1, prob[1])
		enc.writeBit(1, prob[2])
		enc.writeBit(0, prob[3])
		enc.writeBit(1, prob[4])
		enc.writeBit(1, prob[5])
	case vp8PredLD:
		enc.writeBit(1, prob[0])
		enc.writeBit(1, prob[1])
		enc.writeBit(1, prob[2])
		enc.writeBit(1, prob[3])
		enc.writeBit(0, prob[6])
	case vp8PredVL:
		enc.writeBit(1, prob[0])
		enc.writeBit(1, prob[1])
		enc.writeBit(1, prob[2])
		enc.writeBit(1, prob[3])
		enc.writeBit(1, prob[6])
		enc.writeBit(0, prob[7])
	case vp8PredHD:
		enc.writeBit(1, prob[0])
		enc.writeBit(1, prob[1])
		enc.writeBit(1, prob[2])
		enc.writeBit(1, prob[3])
		enc.writeBit(1, prob[6])
		enc.writeBit(1, prob[7])
		enc.writeBit(0, prob[8])
	case vp8PredHU:
		enc.writeBit(1, prob[0])
		enc.writeBit(1, prob[1])
		enc.writeBit(1, prob[2])
		enc.writeBit(1, prob[3])
		enc.writeBit(1, prob[6])
		enc.writeBit(1, prob[7])
		enc.writeBit(1, prob[8])
	}
}

func vp8PrepareYBR(ybr *[26][32]uint8, reconY, reconU, reconV []uint8, padW, cPadW, mbw, mbx, mby int) {
	if mbx == 0 {
		for y := 0; y < 17; y++ {
			ybr[y][7] = 0x81
		}
		for y := 17; y < 26; y++ {
			ybr[y][7] = 0x81
			ybr[y][23] = 0x81
		}
	} else {
		for y := 0; y < 17; y++ {
			ybr[y][7] = ybr[y][7+16]
		}
		for y := 17; y < 26; y++ {
			ybr[y][7] = ybr[y][15]
			ybr[y][23] = ybr[y][31]
		}
	}
	if mby == 0 {
		for x := 7; x < 28; x++ {
			ybr[0][x] = 0x7f
		}
		for x := 7; x < 16; x++ {
			ybr[17][x] = 0x7f
		}
		for x := 23; x < 32; x++ {
			ybr[17][x] = 0x7f
		}
	} else {
		yTop := (16*mby - 1) * padW
		for i := 0; i < 16; i++ {
			ybr[0][8+i] = reconY[yTop+16*mbx+i]
		}
		cTop := (8*mby - 1) * cPadW
		for i := 0; i < 8; i++ {
			ybr[17][8+i] = reconU[cTop+8*mbx+i]
			ybr[17][24+i] = reconV[cTop+8*mbx+i]
		}
		if mbx == mbw-1 {
			edge := reconY[yTop+16*mbx+15]
			for i := 16; i < 20; i++ {
				ybr[0][8+i] = edge
			}
		} else {
			for i := 16; i < 20; i++ {
				ybr[0][8+i] = reconY[yTop+16*mbx+i]
			}
		}
	}
	for y := 4; y < 16; y += 4 {
		ybr[y][24] = ybr[0][24]
		ybr[y][25] = ybr[0][25]
		ybr[y][26] = ybr[0][26]
		ybr[y][27] = ybr[0][27]
	}
}

// encodeWebPAlphaChunk builds a spec-compliant WebP ALPH chunk payload (1-byte header +
// either VP8L-compressed or raw uncompressed alpha plane, picking whichever is smaller).
func encodeWebPAlphaChunk(nrgba *image.NRGBA) []byte {
	w, h := nrgba.Rect.Dx(), nrgba.Rect.Dy()
	rawLen := w * h
	// Build an opaque grayscale NRGBA with R=G=B=alpha so SubtractGreen zeros R/B and VP8L
	// compresses only the green channel (which webp.Decode reads back as alpha).
	aImg := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		srow := nrgba.Pix[y*nrgba.Stride : y*nrgba.Stride+w*4]
		drow := aImg.Pix[y*aImg.Stride : y*aImg.Stride+w*4]
		for x := 0; x < w; x++ {
			a := srow[x*4+3]
			o := x * 4
			drow[o+0], drow[o+1], drow[o+2], drow[o+3] = a, a, a, 255
		}
	}
	if vp8lWebP, err := EncodeWebPLossless(aImg); err == nil && len(vp8lWebP) >= 25 {
		vp8lSize := int(binary.LittleEndian.Uint32(vp8lWebP[16:20]))
		if vp8lSize > 5 && 20+vp8lSize <= len(vp8lWebP) {
			compressed := vp8lWebP[25 : 20+vp8lSize]
			if len(compressed) < rawLen {
				out := make([]byte, 1+len(compressed))
				out[0] = 0x01 // preprocessing=0, filter=0 (none), compression=1 (VP8L)
				copy(out[1:], compressed)
				return out
			}
		}
	}
	out := make([]byte, 1+rawLen)
	out[0] = 0x00 // preprocessing=0, filter=0 (none), compression=0 (uncompressed)
	dst := out[1:]
	for y := 0; y < h; y++ {
		srow := nrgba.Pix[y*nrgba.Stride : y*nrgba.Stride+w*4]
		for x := 0; x < w; x++ {
			dst[y*w+x] = srow[x*4+3]
		}
	}
	return out
}

// EncodeWebPLossy encodes src as a spec-compliant pure-Go lossy WebP (RFC 6386 VP8 keyframe)
// image with quality in [1..99] (values outside are clamped to [1..100]).
// Uses BT.601 YUV 4:2:0 conversion, adaptive I16x16 (DC/V/H/TM) + I4x4 (10 directional modes) +
// 8x8 chroma intra prediction with exact reconstruction loop, 4x4 integer DCT + 2nd-order WHT,
// and RFC 6386 boolean arithmetic coding. Non-opaque images are automatically packaged in a
// VP8X + ALPH + VP8 extended WebP container with lossless alpha.
func EncodeWebPLossy(src image.Image, quality int) ([]byte, error) {
	if src == nil {
		return nil, fmt.Errorf("webp: nil image")
	}
	nrgba := toNRGBA(src)
	w, h := nrgba.Rect.Dx(), nrgba.Rect.Dy()
	if w <= 0 || h <= 0 || w > 16383 || h > 16383 {
		return nil, fmt.Errorf("webp: unsupported VP8 dimensions %dx%d", w, h)
	}
	if quality < 1 {
		quality = 1
	} else if quality > 100 {
		quality = 100
	}

	opaque := isOpaque8BitAlpha(nrgba.Pix, nrgba.Stride, w, h)
	mbw := (w + 15) >> 4
	mbh := (h + 15) >> 4
	padW := mbw * 16
	padH := mbh * 16
	cPadW := mbw * 8
	cPadH := mbh * 8

	// Step 1: Convert RGB -> full-range BT.601 YUV 4:2:0 with edge replication padding.
	yPlane := make([]uint8, padW*padH)
	uPlane := make([]uint8, cPadW*cPadH)
	vPlane := make([]uint8, cPadW*cPadH)

	for y := 0; y < padH; y++ {
		sy := min(y, h-1)
		srow := nrgba.Pix[sy*nrgba.Stride:]
		yDst := yPlane[y*padW : (y+1)*padW]
		for x := 0; x < padW; x++ {
			sx := min(x, w-1)
			o := sx * 4
			yy, _, _ := color.RGBToYCbCr(srow[o], srow[o+1], srow[o+2])
			yDst[x] = yy
		}
	}
	for cy := 0; cy < cPadH; cy++ {
		y0 := min(cy*2, h-1)
		y1 := min(cy*2+1, h-1)
		row0 := nrgba.Pix[y0*nrgba.Stride:]
		row1 := nrgba.Pix[y1*nrgba.Stride:]
		uDst := uPlane[cy*cPadW : (cy+1)*cPadW]
		vDst := vPlane[cy*cPadW : (cy+1)*cPadW]
		for cx := 0; cx < cPadW; cx++ {
			x0 := min(cx*2, w-1) * 4
			x1 := min(cx*2+1, w-1) * 4
			r := uint8((int(row0[x0+0]) + int(row0[x1+0]) + int(row1[x0+0]) + int(row1[x1+0]) + 2) >> 2)
			g := uint8((int(row0[x0+1]) + int(row0[x1+1]) + int(row1[x0+1]) + int(row1[x1+1]) + 2) >> 2)
			b := uint8((int(row0[x0+2]) + int(row0[x1+2]) + int(row1[x0+2]) + int(row1[x1+2]) + 2) >> 2)
			_, cb, cr := color.RGBToYCbCr(r, g, b)
			uDst[cx] = cb
			vDst[cx] = cr
		}
	}

	// Step 2: Quantization parameters from quality [1..100] -> qindex [127..0].
	qindex := clampInt(int(math.Round(127.0*float64(100-quality)/99.0)), 0, 127)
	qY1DC := int32(vp8DequantDC[qindex])
	qY1AC := int32(vp8DequantAC[qindex])
	qY2DC := int32(vp8DequantDC[qindex]) * 2
	qY2AC := int32(vp8DequantAC[qindex]) * 155 / 100
	if qY2AC < 8 {
		qY2AC = 8
	}
	qUVDC := int32(vp8DequantDC[min(qindex, 117)])
	qUVAC := int32(vp8DequantAC[qindex])

	// Choose 1 token partition for <=4MP images, 8 partitions for huge images (>4MP) to stay <16MiB/partition.
	numPartLog2 := uint32(0)
	if mbw*mbh > 16384 {
		numPartLog2 = 3
	}
	nOP := 1 << numPartLog2

	// Step 3: Initialize Partition 0 (frame header + MB modes) and Token Partition(s).
	part0 := newVP8BoolEncoder(max(1024, mbw*mbh*2))
	// Keyframe Partition 0 header (RFC 6386 Section 9.2 - 9.9):
	part0.writeBit(0, 128) // color_space = 0
	part0.writeBit(0, 128) // clamping_type = 0
	part0.writeBit(0, 128) // use_segment = 0
	// Filter header: simple=0, level=0 (no blurring, exact match to encoder reconstruction), sharpness=0, use_lf_delta=0
	part0.writeBit(0, 128)
	part0.writeUint(0, 6)
	part0.writeUint(0, 3)
	part0.writeBit(0, 128)
	// Token partition count log2 (0 -> 1 partition, 3 -> 8 partitions)
	part0.writeUint(numPartLog2, 2)
	// Quantization header: base_q0 (7 bits) + 5 optional delta flags (all 0)
	part0.writeUint(uint32(qindex), 7)
	part0.writeBit(0, 128) // dqy1DC
	part0.writeBit(0, 128) // dqy2DC
	part0.writeBit(0, 128) // dqy2AC
	part0.writeBit(0, 128) // dquvDC
	part0.writeBit(0, 128) // dquvAC
	// refresh_entropy_probs = 0
	part0.writeBit(0, 128)
	// Token probability updates: keep RFC 6386 default probabilities (all 0 flags).
	for i := 0; i < 4; i++ {
		for j := 0; j < 8; j++ {
			for k := 0; k < 3; k++ {
				for l := 0; l < 11; l++ {
					part0.writeBit(0, vp8CoeffUpdateProbs[i][j][k][l])
				}
			}
		}
	}
	// use_skip_prob = 0
	part0.writeBit(0, 128)

	tokEncs := make([]vp8BoolEncoder, nOP)
	for i := range tokEncs {
		tokEncs[i] = newVP8BoolEncoder(max(1024, (padW*padH)/(4*nOP)))
	}

	type mbCtx struct {
		pred   [4]uint8
		nzY    [4]uint8
		nzU    [2]uint8
		nzV    [2]uint8
		nzY16  uint8
	}
	upMB := make([]mbCtx, mbw)
	var leftMB mbCtx

	reconY := make([]uint8, padW*padH)
	reconU := make([]uint8, cPadW*cPadH)
	reconV := make([]uint8, cPadW*cPadH)

	var ybr [26][32]uint8
	var ybrI16 [26][32]uint8
	var ybrI4 [26][32]uint8
	var ybrTry [26][32]uint8

	i4Penalty := int64(qY1AC) * int64(qY1AC) * 6

	// Step 4: Macroblock encoding loop (raster order, exact decoder-matched reconstruction).
	for mby := 0; mby < mbh; mby++ {
		leftMB = mbCtx{}
		tokEnc := &tokEncs[mby&(nOP-1)]

		for mbx := 0; mbx < mbw; mbx++ {
			vp8PrepareYBR(&ybr, reconY, reconU, reconV, padW, cPadW, mbw, mbx, mby)

			// ---- Evaluate I16x16 (best of DC, TM, VE, HE) ----
			bestMode16 := uint8(vp8PredDC)
			bestPredSSE16 := int64(1 << 62)
			for _, m := range [4]uint8{vp8PredDC, vp8PredTM, vp8PredVE, vp8PredHE} {
				ybrTry = ybr
				vp8Predict16(&ybrTry, mbx, mby, m)
				var sse int64
				for r := 0; r < 16; r++ {
					srow := yPlane[(mby*16+r)*padW+mbx*16:]
					prow := ybrTry[1+r][8 : 8+16]
					for c := 0; c < 16; c++ {
						d := int64(srow[c]) - int64(prow[c])
						sse += d * d
					}
				}
				if sse < bestPredSSE16 {
					bestPredSSE16 = sse
					bestMode16 = m
				}
			}

			// Transform, quantize, and reconstruct best I16x16 candidate.
			ybrI16 = ybr
			vp8Predict16(&ybrI16, mbx, mby, bestMode16)
			var y1DCs [16]int32
			var y1ACLevels [16][16]int16
			var y1Deq [16][16]int32
			for bj := 0; bj < 4; bj++ {
				for bi := 0; bi < 4; bi++ {
					bIdx := bj*4 + bi
					var res, coeff [16]int32
					for r := 0; r < 4; r++ {
						srow := yPlane[(mby*16+bj*4+r)*padW+mbx*16+bi*4:]
						prow := ybrI16[1+bj*4+r][8+bi*4:]
						for c := 0; c < 4; c++ {
							res[r*4+c] = int32(srow[c]) - int32(prow[c])
						}
					}
					vp8ForwardDCT4(&res, &coeff)
					y1DCs[bIdx] = coeff[0]
					vp8QuantizeBlock(&coeff, qY1DC, qY1AC, true, &y1ACLevels[bIdx], &y1Deq[bIdx])
				}
			}
			var whtCoeff, whtDeq, reconDCs [16]int32
			var y2Levels [16]int16
			vp8ForwardWHT16(&y1DCs, &whtCoeff)
			vp8QuantizeBlock(&whtCoeff, qY2DC, qY2AC, false, &y2Levels, &whtDeq)
			vp8InverseWHT16(&whtDeq, &reconDCs)
			for bj := 0; bj < 4; bj++ {
				for bi := 0; bi < 4; bi++ {
					bIdx := bj*4 + bi
					y1Deq[bIdx][0] = reconDCs[bIdx]
					vp8InverseDCT4(&ybrI16, 1+bj*4, 8+bi*4, &y1Deq[bIdx])
				}
			}
			var reconSSE16 int64
			for r := 0; r < 16; r++ {
				srow := yPlane[(mby*16+r)*padW+mbx*16:]
				rrow := ybrI16[1+r][8 : 8+16]
				for c := 0; c < 16; c++ {
					d := int64(srow[c]) - int64(rrow[c])
					reconSSE16 += d * d
				}
			}

			// ---- Evaluate I4x4 (10 directional modes per 4x4 subblock) ----
			useY16 := true
			var modes4 [4][4]uint8
			var y4Levels [16][16]int16
			if reconSSE16 > i4Penalty {
				ybrI4 = ybr
				var reconSSE4 int64
				for bj := 0; bj < 4; bj++ {
					for bi := 0; bi < 4; bi++ {
						by, bx := 1+bj*4, 8+bi*4
						bestM := uint8(vp8PredDC)
						bestS := int64(1 << 62)
						for m := uint8(0); m < 10; m++ {
							vp8Predict4(&ybrI4, by, bx, m)
							var sse int64
							for r := 0; r < 4; r++ {
								srow := yPlane[(mby*16+bj*4+r)*padW+mbx*16+bi*4:]
								prow := ybrI4[by+r][bx : bx+4]
								for c := 0; c < 4; c++ {
									d := int64(srow[c]) - int64(prow[c])
									sse += d * d
								}
							}
							if sse < bestS {
								bestS = sse
								bestM = m
							}
						}
						modes4[bj][bi] = bestM
						vp8Predict4(&ybrI4, by, bx, bestM)
						var res, coeff, deq [16]int32
						for r := 0; r < 4; r++ {
							srow := yPlane[(mby*16+bj*4+r)*padW+mbx*16+bi*4:]
							prow := ybrI4[by+r][bx : bx+4]
							for c := 0; c < 4; c++ {
								res[r*4+c] = int32(srow[c]) - int32(prow[c])
							}
						}
						bIdx := bj*4 + bi
						vp8ForwardDCT4(&res, &coeff)
						vp8QuantizeBlock(&coeff, qY1DC, qY1AC, false, &y4Levels[bIdx], &deq)
						vp8InverseDCT4(&ybrI4, by, bx, &deq)
						for r := 0; r < 4; r++ {
							srow := yPlane[(mby*16+bj*4+r)*padW+mbx*16+bi*4:]
							rrow := ybrI4[by+r][bx : bx+4]
							for c := 0; c < 4; c++ {
								d := int64(srow[c]) - int64(rrow[c])
								reconSSE4 += d * d
							}
						}
					}
				}
				if reconSSE4+i4Penalty < reconSSE16 {
					useY16 = false
				}
			}

			// ---- Evaluate Chroma C8 (best of DC, TM, VE, HE across U+V) ----
			bestModeC8 := uint8(vp8PredDC)
			bestSSEUV := int64(1 << 62)
			for _, m := range [4]uint8{vp8PredDC, vp8PredTM, vp8PredVE, vp8PredHE} {
				ybrTry = ybr
				vp8Predict8(&ybrTry, 18, 8, mbx, mby, m)
				vp8Predict8(&ybrTry, 18, 24, mbx, mby, m)
				var sse int64
				for r := 0; r < 8; r++ {
					uRow := uPlane[(mby*8+r)*cPadW+mbx*8:]
					vRow := vPlane[(mby*8+r)*cPadW+mbx*8:]
					pu := ybrTry[18+r][8 : 8+8]
					pv := ybrTry[18+r][24 : 24+8]
					for c := 0; c < 8; c++ {
						du := int64(uRow[c]) - int64(pu[c])
						dv := int64(vRow[c]) - int64(pv[c])
						sse += du*du + dv*dv
					}
				}
				if sse < bestSSEUV {
					bestSSEUV = sse
					bestModeC8 = m
				}
			}

			// Commit winning luma workspace.
			if useY16 {
				ybr = ybrI16
			} else {
				ybr = ybrI4
			}

			// Predict, transform, quantize, and reconstruct Chroma U & V.
			vp8Predict8(&ybr, 18, 8, mbx, mby, bestModeC8)
			vp8Predict8(&ybr, 18, 24, mbx, mby, bestModeC8)
			var uLevels, vLevels [4][16]int16
			for bj := 0; bj < 2; bj++ {
				for bi := 0; bi < 2; bi++ {
					idx := bj*2 + bi
					var resU, coeffU, deqU [16]int32
					var resV, coeffV, deqV [16]int32
					for r := 0; r < 4; r++ {
						uRow := uPlane[(mby*8+bj*4+r)*cPadW+mbx*8+bi*4:]
						vRow := vPlane[(mby*8+bj*4+r)*cPadW+mbx*8+bi*4:]
						pu := ybr[18+bj*4+r][8+bi*4:]
						pv := ybr[18+bj*4+r][24+bi*4:]
						for c := 0; c < 4; c++ {
							resU[r*4+c] = int32(uRow[c]) - int32(pu[c])
							resV[r*4+c] = int32(vRow[c]) - int32(pv[c])
						}
					}
					vp8ForwardDCT4(&resU, &coeffU)
					vp8QuantizeBlock(&coeffU, qUVDC, qUVAC, false, &uLevels[idx], &deqU)
					vp8InverseDCT4(&ybr, 18+bj*4, 8+bi*4, &deqU)

					vp8ForwardDCT4(&resV, &coeffV)
					vp8QuantizeBlock(&coeffV, qUVDC, qUVAC, false, &vLevels[idx], &deqV)
					vp8InverseDCT4(&ybr, 18+bj*4, 24+bi*4, &deqV)
				}
			}

			// Copy reconstructed pixels into reconY / reconU / reconV for subsequent macroblock rows.
			for r := 0; r < 16; r++ {
				copy(reconY[(mby*16+r)*padW+mbx*16:], ybr[1+r][8:8+16])
			}
			for r := 0; r < 8; r++ {
				copy(reconU[(mby*8+r)*cPadW+mbx*8:], ybr[18+r][8:8+8])
				copy(reconV[(mby*8+r)*cPadW+mbx*8:], ybr[18+r][24:24+8])
			}

			// ---- Emit Partition 0 macroblock prediction modes ----
			if useY16 {
				part0.writeBit(1, 145)
				vp8WriteModeY16(&part0, bestMode16)
				for i := 0; i < 4; i++ {
					upMB[mbx].pred[i] = bestMode16
					leftMB.pred[i] = bestMode16
				}
			} else {
				part0.writeBit(0, 145)
				for bj := 0; bj < 4; bj++ {
					p := leftMB.pred[bj]
					for bi := 0; bi < 4; bi++ {
						m := modes4[bj][bi]
						vp8WriteModeY4(&part0, &vp8Pred4Prob[upMB[mbx].pred[bi]][p], m)
						upMB[mbx].pred[bi] = m
						p = m
					}
					leftMB.pred[bj] = p
				}
			}
			vp8WriteModeC8(&part0, bestModeC8)

			// ---- Emit Token Partition residual coefficients ----
			if useY16 {
				nzY2 := vp8EncodeResiduals4(tokEnc, vp8PlaneY2, leftMB.nzY16+upMB[mbx].nzY16, &y2Levels, false)
				leftMB.nzY16 = nzY2
				upMB[mbx].nzY16 = nzY2
				for bj := 0; bj < 4; bj++ {
					nz := leftMB.nzY[bj]
					for bi := 0; bi < 4; bi++ {
						nz = vp8EncodeResiduals4(tokEnc, vp8PlaneY1WithY2, nz+upMB[mbx].nzY[bi], &y1ACLevels[bj*4+bi], true)
						upMB[mbx].nzY[bi] = nz
					}
					leftMB.nzY[bj] = nz
				}
			} else {
				for bj := 0; bj < 4; bj++ {
					nz := leftMB.nzY[bj]
					for bi := 0; bi < 4; bi++ {
						nz = vp8EncodeResiduals4(tokEnc, vp8PlaneY1SansY2, nz+upMB[mbx].nzY[bi], &y4Levels[bj*4+bi], false)
						upMB[mbx].nzY[bi] = nz
					}
					leftMB.nzY[bj] = nz
				}
			}
			for bj := 0; bj < 2; bj++ {
				nz := leftMB.nzU[bj]
				for bi := 0; bi < 2; bi++ {
					nz = vp8EncodeResiduals4(tokEnc, vp8PlaneUV, nz+upMB[mbx].nzU[bi], &uLevels[bj*2+bi], false)
					upMB[mbx].nzU[bi] = nz
				}
				leftMB.nzU[bj] = nz
			}
			for bj := 0; bj < 2; bj++ {
				nz := leftMB.nzV[bj]
				for bi := 0; bi < 2; bi++ {
					nz = vp8EncodeResiduals4(tokEnc, vp8PlaneUV, nz+upMB[mbx].nzV[bi], &vLevels[bj*2+bi], false)
					upMB[mbx].nzV[bi] = nz
				}
				leftMB.nzV[bj] = nz
			}
		}
	}

	part0Bytes := part0.flush()
	if len(part0Bytes) >= 1<<19 {
		return nil, fmt.Errorf("webp: VP8 first partition exceeds 19-bit limit (%d bytes)", len(part0Bytes))
	}
	tokParts := make([][]byte, nOP)
	tokTotalLen := 0
	for i := 0; i < nOP; i++ {
		tokParts[i] = tokEncs[i].flush()
		if len(tokParts[i]) >= 1<<24 {
			return nil, fmt.Errorf("webp: VP8 token partition %d exceeds 24-bit limit (%d bytes)", i, len(tokParts[i]))
		}
		tokTotalLen += len(tokParts[i])
	}

	// Step 5: Assemble VP8 keyframe payload.
	vp8Len := 10 + len(part0Bytes) + 3*(nOP-1) + tokTotalLen
	vp8Payload := make([]byte, 0, vp8Len)
	frameTag := uint32(0) | (0 << 1) | (1 << 4) | (uint32(len(part0Bytes)) << 5)
	vp8Payload = append(vp8Payload,
		byte(frameTag), byte(frameTag>>8), byte(frameTag>>16),
		0x9D, 0x01, 0x2A, // VP8 keyframe magic sync code
		byte(w), byte(w>>8),
		byte(h), byte(h>>8),
	)
	vp8Payload = append(vp8Payload, part0Bytes...)
	for i := 0; i < nOP-1; i++ {
		pl := uint32(len(tokParts[i]))
		vp8Payload = append(vp8Payload, byte(pl), byte(pl>>8), byte(pl>>16))
	}
	for i := 0; i < nOP; i++ {
		vp8Payload = append(vp8Payload, tokParts[i]...)
	}

	// Step 6: Package into RIFF WEBP container (simple VP8 for opaque, VP8X+ALPH+VP8 for alpha).
	if opaque {
		paddedVP8 := len(vp8Payload)
		if paddedVP8&1 == 1 {
			paddedVP8++
		}
		out := make([]byte, 20+paddedVP8)
		copy(out[0:4], "RIFF")
		binary.LittleEndian.PutUint32(out[4:8], uint32(4+8+paddedVP8))
		copy(out[8:12], "WEBP")
		copy(out[12:16], "VP8 ")
		binary.LittleEndian.PutUint32(out[16:20], uint32(len(vp8Payload)))
		copy(out[20:], vp8Payload)
		return out, nil
	}

	alphPayload := encodeWebPAlphaChunk(nrgba)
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
	wMinus1 := uint32(w - 1)
	hMinus1 := uint32(h - 1)
	var vp8x [10]byte
	vp8x[0] = 1 << 4 // Alpha flag
	vp8x[4] = byte(wMinus1)
	vp8x[5] = byte(wMinus1 >> 8)
	vp8x[6] = byte(wMinus1 >> 16)
	vp8x[7] = byte(hMinus1)
	vp8x[8] = byte(hMinus1 >> 8)
	vp8x[9] = byte(hMinus1 >> 16)
	writeChunk("VP8X", vp8x[:])
	writeChunk("ALPH", alphPayload)
	writeChunk("VP8 ", vp8Payload)

	out := make([]byte, 12+body.Len())
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(4+body.Len()))
	copy(out[8:12], "WEBP")
	copy(out[12:], body.Bytes())
	return out, nil
}
