package decoder

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	hufEncBits          = 16
	hufEncSize          = (1 << hufEncBits) + 1 // 65537
	hufDecBits          = 14
	hufDecSize          = 1 << hufDecBits
	hufDecMask          = hufDecSize - 1
	hufShortZeroCodeRun = 59
	hufLongZeroCodeRun  = 63
	hufShortestLongRun  = 2 + hufLongZeroCodeRun - hufShortZeroCodeRun // 6
)

type hufDecEntry struct {
	len int32
	lit uint32
	p   []int32 // fallback symbol list for codes > 14 bits
}

type pizChannelDesc struct {
	nx   int
	ny   int
	size int // uint16 count per sample: 1 for HALF, 2 for FLOAT/UINT
}

// unpackEXRPIZ decompresses an OpenEXR PIZ chunk (bitmap + canonical 16-bit Huffman + 2D Haar
// wavelet inverse + reverse LUT) into standard scanline-interleaved little-endian raw bytes.
func unpackEXRPIZ(src []byte, h *exrHeader, dstX, dstY, w, ht int, expectedBytes int, scratch *exrScratch) ([]byte, error) {
	if expectedBytes == 0 {
		return nil, nil
	}
	if len(src) == expectedBytes {
		return src, nil
	}
	if expectedBytes%2 != 0 {
		return nil, errors.New("OpenEXR PIZ expected byte size not even")
	}
	if len(src) < 8 {
		return nil, errors.New("OpenEXR PIZ chunk truncated")
	}

	minNonZero := int(binary.LittleEndian.Uint16(src[0:2]))
	maxNonZero := int(binary.LittleEndian.Uint16(src[2:4]))
	if maxNonZero >= 8192 {
		return nil, errors.New("OpenEXR PIZ bitmap range invalid")
	}

	var bitmap [8192]byte
	pos := 4
	if minNonZero <= maxNonZero {
		bmLen := maxNonZero - minNonZero + 1
		if pos+bmLen > len(src) {
			return nil, errors.New("OpenEXR PIZ bitmap truncated")
		}
		copy(bitmap[minNonZero:maxNonZero+1], src[pos:pos+bmLen])
		pos += bmLen
	}

	var lut [65536]uint16
	maxVal := pizReverseLutFromBitmap(&bitmap, &lut)

	if pos+4 > len(src) {
		return nil, errors.New("OpenEXR PIZ huffman length truncated")
	}
	hufLen := int(binary.LittleEndian.Uint32(src[pos : pos+4]))
	pos += 4
	if hufLen < 0 || pos+hufLen > len(src) {
		return nil, errors.New("OpenEXR PIZ huffman payload out of bounds")
	}

	totalU16 := expectedBytes / 2
	outU16 := make([]uint16, totalU16)
	if err := hufUncompress(src[pos:pos+hufLen], outU16); err != nil {
		return nil, err
	}

	// Build per-channel dimensions for this chunk in header channel order.
	minX := int(h.dataWin.minX) + dstX
	maxX := minX + w - 1
	minY := int(h.dataWin.minY) + dstY
	maxY := minY + ht - 1

	descs := make([]pizChannelDesc, len(h.channels))
	chOff := 0
	for ci, ch := range h.channels {
		nx := exrSubsampledCount(minX, maxX, ch.xSampling)
		ny := exrSubsampledCount(minY, maxY, ch.ySampling)
		sz := ch.sampleSize() / 2
		descs[ci] = pizChannelDesc{nx: nx, ny: ny, size: sz}
		chU16 := nx * ny * sz
		if chOff+chU16 > totalU16 {
			return nil, errors.New("OpenEXR PIZ channel layout overflow")
		}
		if nx > 0 && ny > 0 {
			for j := 0; j < sz; j++ {
				wav2Decode(outU16[chOff+j:], nx, sz, ny, nx*sz, maxVal)
			}
		}
		chOff += chU16
	}
	if chOff != totalU16 {
		return nil, errors.New("OpenEXR PIZ channel sample count mismatch")
	}

	// Apply reverse bitmap LUT to restore original 16-bit sample values.
	for i, v := range outU16 {
		outU16[i] = lut[v]
	}

	// Re-interleave channel-planar uint16s into scanline-interleaved raw bytes.
	scratch.raw = resizeEXRBuffer(scratch.raw, expectedBytes)
	raw := scratch.raw
	chBase := make([]int, len(h.channels))
	chRowCursor := make([]int, len(h.channels))
	acc := 0
	for ci, d := range descs {
		chBase[ci] = acc
		acc += d.nx * d.ny * d.size
	}
	outPos := 0
	for row := 0; row < ht; row++ {
		absY := minY + row
		for ci, ch := range h.channels {
			if exrMod(absY, ch.ySampling) != 0 {
				continue
			}
			d := descs[ci]
			rowU16 := d.nx * d.size
			srcOff := chBase[ci] + chRowCursor[ci]*rowU16
			chRowCursor[ci]++
			for k := 0; k < rowU16; k++ {
				binary.LittleEndian.PutUint16(raw[outPos:], outU16[srcOff+k])
				outPos += 2
			}
		}
	}
	if outPos != expectedBytes {
		return nil, errors.New("OpenEXR PIZ re-interleave length mismatch")
	}
	return raw, nil
}

func pizReverseLutFromBitmap(bitmap *[8192]byte, lut *[65536]uint16) uint16 {
	k := 0
	for i := 0; i < 65536; i++ {
		if i == 0 || (bitmap[i>>3]&(1<<uint(i&7))) != 0 {
			lut[k] = uint16(i)
			k++
		}
	}
	maxVal := uint16(k - 1)
	for ; k < 65536; k++ {
		lut[k] = 0
	}
	return maxVal
}

func wdec14(l, h uint16) (uint16, uint16) {
	ls := int(int16(l))
	hi := int(int16(h))
	ai := ls + (hi & 1) + (hi >> 1)
	return uint16(ai), uint16(ai - hi)
}

func wdec16(l, h uint16) (uint16, uint16) {
	const modMask = 0xFFFF
	const aOffset = 1 << 15
	m := int(l)
	d := int(h)
	bb := (m - (d >> 1)) & modMask
	aa := (d + bb - aOffset) & modMask
	return uint16(aa), uint16(bb)
}

// wav2Decode performs OpenEXR's exact in-place 2D Haar wavelet inverse transform.
func wav2Decode(in []uint16, nx, ox, ny, oy int, mx uint16) {
	w14 := mx < (1 << 14)
	n := min(nx, ny)
	p := 1
	for p <= n {
		p <<= 1
	}
	p >>= 1
	p2 := p
	p >>= 1

	for p >= 1 {
		py := 0
		ey := oy * (ny - p2)
		oy1 := oy * p
		oy2 := oy * p2
		ox1 := ox * p
		ox2 := ox * p2

		for ; py <= ey; py += oy2 {
			px := py
			ex := py + ox*(nx-p2)
			for ; px <= ex; px += ox2 {
				p01 := px + ox1
				p10 := px + oy1
				p11 := p10 + ox1
				if w14 {
					i00, i10 := wdec14(in[px], in[p10])
					i01, i11 := wdec14(in[p01], in[p11])
					in[px], in[p01] = wdec14(i00, i01)
					in[p10], in[p11] = wdec14(i10, i11)
				} else {
					i00, i10 := wdec16(in[px], in[p10])
					i01, i11 := wdec16(in[p01], in[p11])
					in[px], in[p01] = wdec16(i00, i01)
					in[p10], in[p11] = wdec16(i10, i11)
				}
			}
			if nx&p != 0 {
				p10 := px + oy1
				if w14 {
					in[px], in[p10] = wdec14(in[px], in[p10])
				} else {
					in[px], in[p10] = wdec16(in[px], in[p10])
				}
			}
		}
		if ny&p != 0 {
			px := py
			ex := py + ox*(nx-p2)
			for ; px <= ex; px += ox2 {
				p01 := px + ox1
				if w14 {
					in[px], in[p01] = wdec14(in[px], in[p01])
				} else {
					in[px], in[p01] = wdec16(in[px], in[p01])
				}
			}
		}
		p2 = p
		p >>= 1
	}
}

func hufUncompress(compressed []byte, raw []uint16) error {
	if len(compressed) == 0 {
		if len(raw) != 0 {
			return errors.New("OpenEXR PIZ empty huffman stream for non-empty chunk")
		}
		return nil
	}
	if len(compressed) < 20 {
		return errors.New("OpenEXR PIZ huffman header truncated")
	}
	im := int(binary.LittleEndian.Uint32(compressed[0:4]))
	iM := int(binary.LittleEndian.Uint32(compressed[4:8]))
	// tableLength := binary.LittleEndian.Uint32(compressed[8:12]) // unused by reference decoder
	nBits := int(binary.LittleEndian.Uint32(compressed[12:16]))
	if im < 0 || im >= hufEncSize || iM < 0 || iM >= hufEncSize || im > iM {
		return errors.New("OpenEXR PIZ invalid huffman symbol range")
	}

	var freq [hufEncSize]uint64
	dataPos, err := hufUnpackEncTable(compressed, 20, im, iM, &freq)
	if err != nil {
		return err
	}
	if nBits < 0 || uint64(nBits) > uint64(len(compressed)-dataPos)*8 {
		return errors.New("OpenEXR PIZ huffman bitstream truncated")
	}

	hufCanonicalCodeTable(&freq)
	decTable, err := hufBuildDecTable(&freq, im, iM)
	if err != nil {
		return err
	}
	return hufDecode(&freq, decTable, compressed[dataPos:], nBits, iM, raw)
}

func hufUnpackEncTable(buf []byte, pos, im, iM int, hcode *[hufEncSize]uint64) (int, error) {
	var c uint64
	lc := 0
	p := pos
	readBits := func(n int) (uint64, error) {
		for lc < n {
			if p >= len(buf) {
				return 0, errors.New("OpenEXR PIZ truncated huffman code table")
			}
			c = (c << 8) | uint64(buf[p])
			p++
			lc += 8
		}
		lc -= n
		return (c >> uint(lc)) & ((uint64(1) << uint(n)) - 1), nil
	}

	for sym := im; sym <= iM; sym++ {
		l, err := readBits(6)
		if err != nil {
			return 0, err
		}
		switch {
		case l == hufLongZeroCodeRun:
			zerun, err := readBits(8)
			if err != nil {
				return 0, err
			}
			zerun += hufShortestLongRun
			if sym+int(zerun) > iM+1 {
				return 0, errors.New("OpenEXR PIZ invalid long zero run in huffman table")
			}
			for z := 0; z < int(zerun); z++ {
				hcode[sym] = 0
				sym++
			}
			sym--
		case l >= hufShortZeroCodeRun:
			zerun := int(l) - hufShortZeroCodeRun + 2
			if sym+zerun > iM+1 {
				return 0, errors.New("OpenEXR PIZ invalid short zero run in huffman table")
			}
			for z := 0; z < zerun; z++ {
				hcode[sym] = 0
				sym++
			}
			sym--
		default:
			hcode[sym] = l
		}
	}
	return p, nil
}

func hufCanonicalCodeTable(hcode *[hufEncSize]uint64) {
	var n [59]uint64
	for i := 0; i < hufEncSize; i++ {
		if hcode[i] < 59 {
			n[hcode[i]]++
		}
	}
	var c uint64
	for i := 58; i > 0; i-- {
		nc := (c + n[i]) >> 1
		n[i] = c
		c = nc
	}
	for i := 0; i < hufEncSize; i++ {
		l := hcode[i]
		if l > 0 && l < 59 {
			hcode[i] = l | (n[l] << 6)
			n[l]++
		}
	}
}

func hufBuildDecTable(hcode *[hufEncSize]uint64, im, iM int) ([]hufDecEntry, error) {
	table := make([]hufDecEntry, hufDecSize)
	for sym := im; sym <= iM; sym++ {
		code := hcode[sym]
		l := int(code & 63)
		c := code >> 6
		if l == 0 {
			continue
		}
		if c >= (uint64(1) << uint(l)) {
			return nil, errors.New("OpenEXR PIZ invalid canonical huffman code")
		}
		if l > hufDecBits {
			idx := c >> uint(l-hufDecBits)
			if table[idx].len != 0 {
				return nil, errors.New("OpenEXR PIZ conflicting huffman prefix")
			}
			table[idx].p = append(table[idx].p, int32(sym))
		} else {
			shift := uint(hufDecBits - l)
			start := int(c << shift)
			count := 1 << shift
			for k := 0; k < count; k++ {
				if table[start+k].len != 0 || len(table[start+k].p) != 0 {
					return nil, errors.New("OpenEXR PIZ overlapping huffman code")
				}
				table[start+k].len = int32(l)
				table[start+k].lit = uint32(sym)
			}
		}
	}
	return table, nil
}

func hufDecode(hcode *[hufEncSize]uint64, table []hufDecEntry, in []byte, nBits, rlc int, out []uint16) error {
	var c uint64
	lc := 0
	p := 0
	inBytes := (nBits + 7) / 8
	if inBytes > len(in) {
		return errors.New("OpenEXR PIZ huffman input truncated")
	}
	outIdx := 0

	emitSymbol := func(s int) error {
		if s == rlc {
			if lc < 8 {
				if p >= inBytes {
					return errors.New("OpenEXR PIZ truncated huffman RLE count")
				}
				c = (c << 8) | uint64(in[p])
				p++
				lc += 8
			}
			lc -= 8
			cs := int((c >> uint(lc)) & 0xFF)
			if outIdx == 0 || outIdx+cs > len(out) {
				return errors.New("OpenEXR PIZ invalid huffman RLE run")
			}
			prev := out[outIdx-1]
			for k := 0; k < cs; k++ {
				out[outIdx] = prev
				outIdx++
			}
		} else {
			if outIdx >= len(out) {
				return errors.New("OpenEXR PIZ huffman output overflow")
			}
			out[outIdx] = uint16(s)
			outIdx++
		}
		return nil
	}

	// Fast loop while whole bytes remain in the input slice.
	for p < inBytes {
		c = (c << 8) | uint64(in[p])
		p++
		lc += 8
		for lc >= hufDecBits {
			idx := int((c >> uint(lc-hufDecBits)) & hufDecMask)
			pl := &table[idx]
			if pl.len != 0 {
				lc -= int(pl.len)
				if err := emitSymbol(int(pl.lit)); err != nil {
					return err
				}
			} else {
				if len(pl.p) == 0 {
					return errors.New("OpenEXR PIZ invalid huffman code")
				}
				found := false
				for _, sym := range pl.p {
					code := hcode[sym]
					l := int(code & 63)
					for lc < l && p < inBytes {
						c = (c << 8) | uint64(in[p])
						p++
						lc += 8
					}
					if lc >= l && (code>>6) == ((c>>uint(lc-l))&((uint64(1)<<uint(l))-1)) {
						lc -= l
						if err := emitSymbol(int(sym)); err != nil {
							return err
						}
						found = true
						break
					}
				}
				if !found {
					return errors.New("OpenEXR PIZ invalid long huffman code")
				}
			}
		}
	}

	// Drain remaining bits (excluding padding bits beyond nBits).
	padBits := (8 - nBits) & 7
	c >>= uint(padBits)
	lc -= padBits
	for lc > 0 {
		idx := int((c << uint(hufDecBits-lc)) & hufDecMask)
		pl := &table[idx]
		if pl.len != 0 && int(pl.len) <= lc {
			lc -= int(pl.len)
			if err := emitSymbol(int(pl.lit)); err != nil {
				return err
			}
		} else {
			return errors.New("OpenEXR PIZ corrupt trailing huffman bits")
		}
	}

	if outIdx != len(out) {
		return fmt.Errorf("OpenEXR PIZ huffman decoded %d/%d samples", outIdx, len(out))
	}
	return nil
}
