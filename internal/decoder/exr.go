package decoder

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"strings"
)

const (
	exrPixelUint  = 0
	exrPixelHalf  = 1
	exrPixelFloat = 2

	exrCompNone  = 0
	exrCompRLE   = 1
	exrCompZIPS  = 2
	exrCompZIP   = 3
	exrCompPIZ   = 4
	exrCompPXR24 = 5

	exrMaxDim   = 32768
	exrMaxBytes = 256 * 1024 * 1024
)

type exrChannel struct {
	name string
	typ  int
}

func (c exrChannel) sampleSize() int {
	if c.typ == exrPixelHalf {
		return 2
	}
	return 4
}

type exrBox2i struct {
	minX, minY, maxX, maxY int32
}

type exrHeader struct {
	channels    []exrChannel
	compression byte
	dataWin     exrBox2i
	hasDataWin  bool
	tiled       bool
	tileX       uint32
	tileY       uint32
}

func (h *exrHeader) scanlinesPerChunk() int {
	switch h.compression {
	case exrCompNone, exrCompRLE, exrCompZIPS:
		return 1
	case exrCompZIP, exrCompPXR24:
		return 16
	case exrCompPIZ:
		return 32
	default:
		return 16
	}
}

func decodeEXR(r io.Reader) (image.Image, error) {
	data, err := io.ReadAll(io.LimitReader(r, exrMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > exrMaxBytes {
		return nil, errors.New("OpenEXR file exceeds size limit")
	}
	return decodeEXRBytes(data)
}

func decodeEXRBytes(data []byte) (image.Image, error) {
	if len(data) < 32 || data[0] != 0x76 || data[1] != 0x2F || data[2] != 0x31 || data[3] != 0x01 {
		return nil, errors.New("not a valid OpenEXR file")
	}
	verFlags := binary.LittleEndian.Uint32(data[4:8])
	if verFlags&0xFF != 2 {
		return nil, fmt.Errorf("unsupported OpenEXR version %d", verFlags&0xFF)
	}
	const (
		flagTiled     = 0x00000200
		flagLongNames = 0x00000400
		flagDeep      = 0x00000800
		flagMultiPart = 0x00001000
	)
	if verFlags&(flagDeep|flagMultiPart) != 0 {
		return nil, errors.New("deep or multi-part OpenEXR not supported")
	}
	_ = flagLongNames

	var h exrHeader
	h.tiled = verFlags&flagTiled != 0
	pos := 8
	for {
		if pos >= len(data) {
			return nil, errors.New("truncated OpenEXR header")
		}
		if data[pos] == 0 {
			pos++
			break
		}
		attrName, nextPos, ok := readCString(data, pos, 256)
		if !ok {
			return nil, errors.New("invalid OpenEXR attribute name")
		}
		attrType, nextPos, ok := readCString(data, nextPos, 256)
		if !ok || nextPos+4 > len(data) {
			return nil, errors.New("invalid OpenEXR attribute type")
		}
		attrSize := int(binary.LittleEndian.Uint32(data[nextPos : nextPos+4]))
		nextPos += 4
		if attrSize < 0 || nextPos+attrSize > len(data) {
			return nil, errors.New("truncated OpenEXR attribute value")
		}
		val := data[nextPos : nextPos+attrSize]
		pos = nextPos + attrSize

		switch attrName {
		case "channels":
			if attrType != "chlist" {
				return nil, errors.New("invalid OpenEXR channels attribute")
			}
			chs, err := parseEXRChannels(val)
			if err != nil {
				return nil, err
			}
			h.channels = chs
		case "compression":
			if len(val) >= 1 {
				h.compression = val[0]
			}
		case "dataWindow":
			if len(val) >= 16 {
				h.dataWin = exrBox2i{
					minX: int32(binary.LittleEndian.Uint32(val[0:4])),
					minY: int32(binary.LittleEndian.Uint32(val[4:8])),
					maxX: int32(binary.LittleEndian.Uint32(val[8:12])),
					maxY: int32(binary.LittleEndian.Uint32(val[12:16])),
				}
				h.hasDataWin = true
			}
		case "tiles":
			if len(val) >= 9 {
				h.tileX = binary.LittleEndian.Uint32(val[0:4])
				h.tileY = binary.LittleEndian.Uint32(val[4:8])
				h.tiled = true
			}
		}
	}

	if !h.hasDataWin || len(h.channels) == 0 {
		return nil, errors.New("OpenEXR missing dataWindow or channels")
	}
	width := int(int64(h.dataWin.maxX) - int64(h.dataWin.minX) + 1)
	height := int(int64(h.dataWin.maxY) - int64(h.dataWin.minY) + 1)
	if width <= 0 || height <= 0 || width > exrMaxDim || height > exrMaxDim || int64(width)*int64(height) > 64*1024*1024 {
		return nil, fmt.Errorf("invalid OpenEXR dimensions %dx%d", width, height)
	}

	idxR, idxG, idxB, idxA := selectEXRChannelIndices(h.channels)
	if idxR < 0 && idxG < 0 && idxB < 0 {
		return nil, errors.New("no displayable OpenEXR color channels")
	}

	chunkW, chunkH := width, h.scanlinesPerChunk()
	chunkHdrLen := 8
	if h.tiled {
		if h.tileX == 0 || h.tileY == 0 || h.tileX > exrMaxDim || h.tileY > exrMaxDim {
			return nil, errors.New("invalid OpenEXR tile dimensions")
		}
		chunkW, chunkH = int(h.tileX), int(h.tileY)
		chunkHdrLen = 20
	}

	nxChunks := (width + chunkW - 1) / chunkW
	nyChunks := (height + chunkH - 1) / chunkH
	totalChunks := nxChunks * nyChunks
	if pos+totalChunks*8 > len(data) {
		return nil, errors.New("truncated OpenEXR offset table")
	}

	planeR := make([]float32, width*height)
	planeG := make([]float32, width*height)
	planeB := make([]float32, width*height)
	var planeA []float32
	if idxA >= 0 {
		planeA = make([]float32, width*height)
	}

	chunkIdx := 0
	for cy := 0; cy < height; cy += chunkH {
		for cx := 0; cx < width; cx += chunkW {
			off := uint64(binary.LittleEndian.Uint64(data[pos+chunkIdx*8:]))
			chunkIdx++
			if off > uint64(len(data)) || int(off)+chunkHdrLen > len(data) {
				return nil, errors.New("OpenEXR chunk offset out of bounds")
			}
			hdrSlice := data[int(off) : int(off)+chunkHdrLen]
			dstX, dstY := cx, cy
			if h.tiled {
				tx := int(int32(binary.LittleEndian.Uint32(hdrSlice[0:4])))
				ty := int(int32(binary.LittleEndian.Uint32(hdrSlice[4:8])))
				dstX = tx * chunkW
				dstY = ty * chunkH
			} else {
				lineY := int(int32(binary.LittleEndian.Uint32(hdrSlice[0:4])) - h.dataWin.minY)
				if lineY >= 0 && lineY < height {
					dstY = lineY
				}
			}
			w := min(chunkW, width-dstX)
			ht := min(chunkH, height-dstY)
			if w <= 0 || ht <= 0 {
				continue
			}

			packedSz := int(binary.LittleEndian.Uint32(hdrSlice[chunkHdrLen-4 : chunkHdrLen]))
			payloadPos := int(off) + chunkHdrLen
			if packedSz < 0 || payloadPos+packedSz > len(data) {
				return nil, errors.New("OpenEXR chunk payload out of bounds")
			}
			packed := data[payloadPos : payloadPos+packedSz]

			raw, err := unpackEXRChunk(packed, &h, w, ht)
			if err != nil {
				return nil, err
			}

			if h.compression == exrCompPXR24 && len(packed) != len(raw) {
				decodeEXRPXR24Chunk(raw, &h, w, ht, dstX, dstY, width, idxR, idxG, idxB, idxA, planeR, planeG, planeB, planeA)
				continue
			}

			rowBytes := 0
			for _, ch := range h.channels {
				rowBytes += w * ch.sampleSize()
			}
			chOff := 0
			for ci, ch := range h.channels {
				ss := ch.sampleSize()
				var target []float32
				isR, isG, isB, isA := ci == idxR, ci == idxG, ci == idxB, ci == idxA
				if isR || isG || isB || isA {
					for row := 0; row < ht; row++ {
						srcBase := row*rowBytes + chOff
						dstBase := (dstY+row)*width + dstX
						for col := 0; col < w; col++ {
							v := decodeEXRSample(raw[srcBase+col*ss:], ch.typ)
							if isR {
								planeR[dstBase+col] = v
							}
							if isG {
								planeG[dstBase+col] = v
							}
							if isB {
								planeB[dstBase+col] = v
							}
							if isA && planeA != nil {
								planeA[dstBase+col] = v
							}
						}
					}
				}
				_ = target
				chOff += w * ss
			}
		}
	}

	out := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		drow := out.Pix[y*out.Stride:]
		pOff := y * width
		for x := 0; x < width; x++ {
			a := float32(1.0)
			if planeA != nil {
				a = sanitizeEXRAlpha(planeA[pOff+x])
			}
			r := tonemapEXRToSRGB8(planeR[pOff+x], a)
			g := tonemapEXRToSRGB8(planeG[pOff+x], a)
			b := tonemapEXRToSRGB8(planeB[pOff+x], a)
			doff := x * 4
			drow[doff+0] = r
			drow[doff+1] = g
			drow[doff+2] = b
			drow[doff+3] = uint8(math.Round(float64(a) * 255.0))
		}
	}
	return out, nil
}

func readCString(b []byte, pos, maxLen int) (string, int, bool) {
	limit := min(len(b), pos+maxLen)
	for i := pos; i < limit; i++ {
		if b[i] == 0 {
			return string(b[pos:i]), i + 1, true
		}
	}
	return "", pos, false
}

func parseEXRChannels(val []byte) ([]exrChannel, error) {
	var chs []exrChannel
	pos := 0
	for pos < len(val) {
		if val[pos] == 0 {
			break
		}
		name, next, ok := readCString(val, pos, 255)
		if !ok || next+16 > len(val) {
			return nil, errors.New("truncated OpenEXR channel entry")
		}
		pt := int(binary.LittleEndian.Uint32(val[next : next+4]))
		if pt != exrPixelUint && pt != exrPixelHalf && pt != exrPixelFloat {
			return nil, fmt.Errorf("unsupported OpenEXR pixel type %d", pt)
		}
		chs = append(chs, exrChannel{name: name, typ: pt})
		pos = next + 16
	}
	return chs, nil
}

func selectEXRChannelIndices(chs []exrChannel) (idxR, idxG, idxB, idxA int) {
	idxR, idxG, idxB, idxA = -1, -1, -1, -1
	idxY := -1
	for i, c := range chs {
		short := c.name
		if dot := strings.LastIndexByte(short, '.'); dot >= 0 {
			short = short[dot+1:]
		}
		switch strings.ToUpper(short) {
		case "R":
			if idxR < 0 {
				idxR = i
			}
		case "G":
			if idxG < 0 {
				idxG = i
			}
		case "B":
			if idxB < 0 {
				idxB = i
			}
		case "A":
			if idxA < 0 {
				idxA = i
			}
		case "Y":
			if idxY < 0 {
				idxY = i
			}
		}
	}
	if idxR < 0 && idxG < 0 && idxB < 0 {
		if idxY >= 0 {
			return idxY, idxY, idxY, idxA
		}
		if len(chs) >= 3 {
			return 0, 1, 2, idxA
		}
		if len(chs) >= 1 {
			return 0, 0, 0, idxA
		}
		return -1, -1, -1, -1
	}
	fallback := max(idxR, max(idxG, idxB))
	if idxR < 0 {
		idxR = fallback
	}
	if idxG < 0 {
		idxG = fallback
	}
	if idxB < 0 {
		idxB = fallback
	}
	return idxR, idxG, idxB, idxA
}

func unpackEXRChunk(src []byte, h *exrHeader, w, ht int) ([]byte, error) {
	expected := 0
	for _, ch := range h.channels {
		expected += w * ht * ch.sampleSize()
	}
	if len(src) == expected || h.compression == exrCompNone {
		if len(src) != expected {
			return nil, errors.New("unexpected OpenEXR uncompressed chunk size")
		}
		return src, nil
	}
	switch h.compression {
	case exrCompRLE:
		pred, err := decompressEXRRLE(src, expected)
		if err != nil {
			return nil, err
		}
		return reconstructEXRBytes(pred), nil
	case exrCompZIPS, exrCompZIP:
		pred, err := decompressEXRZlib(src, expected)
		if err != nil {
			return nil, err
		}
		return reconstructEXRBytes(pred), nil
	case exrCompPXR24:
		pxrExpected := 0
		for _, ch := range h.channels {
			if ch.typ == exrPixelFloat {
				pxrExpected += w * ht * 3
			} else {
				pxrExpected += w * ht * ch.sampleSize()
			}
		}
		return decompressEXRZlib(src, pxrExpected)
	default:
		return nil, fmt.Errorf("unsupported OpenEXR compression mode %d", h.compression)
	}
}

func decompressEXRRLE(src []byte, expected int) ([]byte, error) {
	out := make([]byte, 0, expected)
	i := 0
	for i < len(src) {
		count := int(int8(src[i]))
		i++
		if count < 0 {
			n := -count
			if i+n > len(src) || len(out)+n > expected {
				return nil, errors.New("corrupt OpenEXR RLE literal run")
			}
			out = append(out, src[i:i+n]...)
			i += n
		} else {
			n := count + 1
			if i >= len(src) || len(out)+n > expected {
				return nil, errors.New("corrupt OpenEXR RLE repeat run")
			}
			b := src[i]
			i++
			for k := 0; k < n; k++ {
				out = append(out, b)
			}
		}
	}
	if len(out) != expected {
		return nil, errors.New("OpenEXR RLE length mismatch")
	}
	return out, nil
}

func decompressEXRZlib(src []byte, expected int) ([]byte, error) {
	zr, err := zlib.NewReader(bytes.NewReader(src))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	out := make([]byte, expected)
	if _, err := io.ReadFull(zr, out); err != nil {
		return nil, err
	}
	return out, nil
}

func reconstructEXRBytes(pred []byte) []byte {
	for i := 1; i < len(pred); i++ {
		pred[i] = pred[i] + pred[i-1] - 128
	}
	raw := make([]byte, len(pred))
	split := (len(pred) + 1) / 2
	for i := 0; i < split; i++ {
		raw[2*i] = pred[i]
		if split+i < len(pred) {
			raw[2*i+1] = pred[split+i]
		}
	}
	return raw
}

func decodeEXRPXR24Chunk(
	raw []byte,
	h *exrHeader,
	w, ht, dstX, dstY, fullW int,
	idxR, idxG, idxB, idxA int,
	planeR, planeG, planeB, planeA []float32,
) {
	pos := 0
	for row := 0; row < ht; row++ {
		dstBase := (dstY+row)*fullW + dstX
		for ci, ch := range h.channels {
			isR, isG, isB, isA := ci == idxR, ci == idxG, ci == idxB, ci == idxA
			switch ch.typ {
			case exrPixelHalf:
				if pos+w*2 > len(raw) {
					return
				}
				p0, p1 := raw[pos:pos+w], raw[pos+w:pos+2*w]
				pos += 2 * w
				var acc uint32
				for x := 0; x < w; x++ {
					acc += uint32(p0[x])<<8 | uint32(p1[x])
					if isR || isG || isB || isA {
						v := halfToFloat32(uint16(acc))
						if isR {
							planeR[dstBase+x] = v
						}
						if isG {
							planeG[dstBase+x] = v
						}
						if isB {
							planeB[dstBase+x] = v
						}
						if isA && planeA != nil {
							planeA[dstBase+x] = v
						}
					}
				}
			case exrPixelFloat:
				if pos+w*3 > len(raw) {
					return
				}
				p0, p1, p2 := raw[pos:pos+w], raw[pos+w:pos+2*w], raw[pos+2*w:pos+3*w]
				pos += 3 * w
				var acc uint32
				for x := 0; x < w; x++ {
					acc += uint32(p0[x])<<16 | uint32(p1[x])<<8 | uint32(p2[x])
					if isR || isG || isB || isA {
						v := math.Float32frombits(acc << 8)
						if isR {
							planeR[dstBase+x] = v
						}
						if isG {
							planeG[dstBase+x] = v
						}
						if isB {
							planeB[dstBase+x] = v
						}
						if isA && planeA != nil {
							planeA[dstBase+x] = v
						}
					}
				}
			default:
				if pos+w*4 > len(raw) {
					return
				}
				p0, p1, p2, p3 := raw[pos:pos+w], raw[pos+w:pos+2*w], raw[pos+2*w:pos+3*w], raw[pos+3*w:pos+4*w]
				pos += 4 * w
				var acc uint32
				for x := 0; x < w; x++ {
					acc += uint32(p0[x])<<24 | uint32(p1[x])<<16 | uint32(p2[x])<<8 | uint32(p3[x])
					if isR || isG || isB || isA {
						v := float32(acc) / 4294967295.0
						if isR {
							planeR[dstBase+x] = v
						}
						if isG {
							planeG[dstBase+x] = v
						}
						if isB {
							planeB[dstBase+x] = v
						}
						if isA && planeA != nil {
							planeA[dstBase+x] = v
						}
					}
				}
			}
		}
	}
}

func decodeEXRSample(b []byte, typ int) float32 {
	switch typ {
	case exrPixelHalf:
		return halfToFloat32(binary.LittleEndian.Uint16(b[:2]))
	case exrPixelFloat:
		return math.Float32frombits(binary.LittleEndian.Uint32(b[:4]))
	case exrPixelUint:
		return float32(binary.LittleEndian.Uint32(b[:4])) / 4294967295.0
	default:
		return 0
	}
}

func halfToFloat32(h uint16) float32 {
	sign := uint32(h&0x8000) << 16
	exp := uint32(h>>10) & 0x1F
	mant := uint32(h & 0x03FF)
	switch exp {
	case 0:
		if mant == 0 {
			return math.Float32frombits(sign)
		}
		// Subnormal half -> normalized float32
		e := uint32(127 - 14)
		for mant&0x0400 == 0 {
			mant <<= 1
			e--
		}
		mant &= 0x03FF
		return math.Float32frombits(sign | (e << 23) | (mant << 13))
	case 31:
		return math.Float32frombits(sign | 0x7F800000 | (mant << 13))
	default:
		return math.Float32frombits(sign | ((exp + (127 - 15)) << 23) | (mant << 13))
	}
}

func sanitizeEXRAlpha(a float32) float32 {
	if math.IsNaN(float64(a)) || a < 0 {
		return 0
	}
	if a > 1 || math.IsInf(float64(a), 1) {
		return 1
	}
	return a
}

// tonemapEXRToSRGB8 converts premultiplied linear HDR OpenEXR channel v to unpremultiplied 8-bit sRGB
// via Reinhard tonemapping + exact sRGB transfer curve.
func tonemapEXRToSRGB8(v, alpha float32) uint8 {
	fv := float64(v)
	if math.IsNaN(fv) || fv <= 0 {
		return 0
	}
	if math.IsInf(fv, 1) {
		return 255
	}
	if alpha > 1e-5 && alpha < 1.0 {
		fv /= float64(alpha)
	}
	mapped := fv / (1.0 + fv)
	var srgb float64
	if mapped <= 0.0031308 {
		srgb = 12.92 * mapped
	} else {
		srgb = 1.055*math.Pow(mapped, 1.0/2.4) - 0.055
	}
	if srgb <= 0 {
		return 0
	}
	if srgb >= 1 {
		return 255
	}
	return uint8(srgb*255.0 + 0.5)
}
