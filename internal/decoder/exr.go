package decoder

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"aicsiy/internal/radiance"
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
	exrCompB44   = 6
	exrCompB44A  = 7
	exrCompDWAA  = 8
	exrCompDWAB  = 9

	exrMaxDim        = 32768
	exrMaxBytes      = 256 * 1024 * 1024
	exrMaxChannels   = 1024
	exrMaxChunkBytes = 64 << 20 // 64 MiB cap per chunk per worker to block multi-channel OOM bombs
)

type exrChannel struct {
	name      string
	typ       int
	xSampling int
	ySampling int
}

func (c exrChannel) sampleSize() int {
	if c.typ == exrPixelHalf {
		return 2
	}
	return 4
}

func exrFloorDiv(a, b int) int {
	q := a / b
	r := a % b
	if r < 0 {
		q--
	}
	return q
}

func exrMod(a, b int) int {
	r := a % b
	if r < 0 {
		r += b
	}
	return r
}

func exrSubsampledCount(minCoord, maxCoord, sampling int) int {
	if sampling <= 1 {
		return maxCoord - minCoord + 1
	}
	return exrFloorDiv(maxCoord, sampling) - exrFloorDiv(minCoord-1, sampling)
}

type exrBox2i struct {
	minX, minY, maxX, maxY int32
}

type exrHeader struct {
	channels       []exrChannel
	compression    byte
	dataWin        exrBox2i
	hasDataWin     bool
	dispWin        exrBox2i
	hasDispWin     bool
	tiled          bool
	multiPart      bool
	hasSubsampling bool
	isYC           bool
	tileX          uint32
	tileY          uint32
}

func (h *exrHeader) scanlinesPerChunk() int {
	switch h.compression {
	case exrCompNone, exrCompRLE, exrCompZIPS:
		return 1
	case exrCompZIP, exrCompPXR24:
		return 16
	case exrCompPIZ, exrCompB44, exrCompB44A, exrCompDWAA:
		return 32
	case exrCompDWAB:
		return 256
	default:
		return 16
	}
}

// extractEXRPreview extracts an embedded OpenEXR header "preview" attribute (8-bit RGBA preview)
// in O(header size) without decompressing full HDR scanlines or tiles.
func extractEXRPreview(data []byte) (*image.NRGBA, bool) {
	if len(data) < 32 || data[0] != 0x76 || data[1] != 0x2F || data[2] != 0x31 || data[3] != 0x01 {
		return nil, false
	}
	if binary.LittleEndian.Uint32(data[4:8])&0xFF != 2 {
		return nil, false
	}
	pos := 8
	for pos < len(data) {
		if data[pos] == 0 {
			return nil, false
		}
		attrName, nextPos, ok := readCString(data, pos, 256)
		if !ok {
			return nil, false
		}
		attrType, nextPos, ok := readCString(data, nextPos, 256)
		if !ok || nextPos+4 > len(data) {
			return nil, false
		}
		attrSize := int(binary.LittleEndian.Uint32(data[nextPos : nextPos+4]))
		nextPos += 4
		if attrSize < 0 || nextPos+attrSize > len(data) {
			return nil, false
		}
		val := data[nextPos : nextPos+attrSize]
		pos = nextPos + attrSize
		if attrName == "preview" && attrType == "preview" && len(val) >= 8 {
			w := int(binary.LittleEndian.Uint32(val[0:4]))
			h := int(binary.LittleEndian.Uint32(val[4:8]))
			if w <= 0 || h <= 0 || w > 4096 || h > 4096 {
				return nil, false
			}
			need := uint64(w) * uint64(h) * 4
			if uint64(len(val)-8) != need {
				return nil, false
			}
			img := image.NewNRGBA(image.Rect(0, 0, w, h))
			copy(img.Pix, val[8:])
			return img, true
		}
	}
	return nil, false
}

func decodeEXRBytes(ctx context.Context, data []byte) (image.Image, error) {
	if len(data) > exrMaxBytes {
		return nil, errors.New("OpenEXR file exceeds size limit")
	}
	if len(data) < 32 || data[0] != 0x76 || data[1] != 0x2F || data[2] != 0x31 || data[3] != 0x01 {
		return nil, errors.New("not a valid OpenEXR file")
	}
	verFlags := binary.LittleEndian.Uint32(data[4:8])
	if verFlags&0xFF != 2 {
		return nil, fmt.Errorf("unsupported OpenEXR version %d", verFlags&0xFF)
	}
	const (
		flagTiled     = 0x00000200
		flagDeep      = 0x00000800
		flagMultiPart = 0x00001000
	)
	if verFlags&flagDeep != 0 {
		return nil, errors.New("deep OpenEXR not supported")
	}

	var chroma *[8]float64
	var h exrHeader
	h.tiled = verFlags&flagTiled != 0
	h.multiPart = verFlags&flagMultiPart != 0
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
		case "type":
			partType := strings.TrimRight(string(val), "\x00")
			switch partType {
			case "deepscanline", "deeptile":
				return nil, errors.New("deep OpenEXR part not supported")
			case "tiledimage":
				h.tiled = true
			case "scanlineimage":
				h.tiled = false
			}
		case "channels":
			if attrType != "chlist" {
				return nil, errors.New("invalid OpenEXR channels attribute")
			}
			chs, err := parseEXRChannels(val)
			if err != nil {
				return nil, err
			}
			h.channels = chs
			for _, c := range chs {
				if c.xSampling > 1 || c.ySampling > 1 {
					h.hasSubsampling = true
					break
				}
			}
		case "chromaticities":
			if attrType == "chromaticities" && len(val) == 32 {
				chroma = new([8]float64)
				for i := range chroma {
					chroma[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(val[4*i:])))
				}
			}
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
		case "displayWindow":
			if len(val) >= 16 {
				h.dispWin = exrBox2i{
					minX: int32(binary.LittleEndian.Uint32(val[0:4])),
					minY: int32(binary.LittleEndian.Uint32(val[4:8])),
					maxX: int32(binary.LittleEndian.Uint32(val[8:12])),
					maxY: int32(binary.LittleEndian.Uint32(val[12:16])),
				}
				h.hasDispWin = true
			}
		case "tiles":
			if len(val) >= 9 {
				h.tileX = binary.LittleEndian.Uint32(val[0:4])
				h.tileY = binary.LittleEndian.Uint32(val[4:8])
				h.tiled = true
			}
		}
	}

	// For multi-part EXR files, skip headers of Parts 1..N until the empty header terminator (0x00)
	// so pos points directly at Part 0's chunk offset table.
	if h.multiPart {
		for {
			if pos >= len(data) {
				return nil, errors.New("truncated multi-part OpenEXR header list")
			}
			if data[pos] == 0 {
				pos++
				break
			}
			for {
				if pos >= len(data) {
					return nil, errors.New("truncated multi-part OpenEXR header")
				}
				if data[pos] == 0 {
					pos++
					break
				}
				_, nextPos, ok := readCString(data, pos, 256)
				if !ok {
					return nil, errors.New("invalid multi-part OpenEXR attribute name")
				}
				_, nextPos, ok = readCString(data, nextPos, 256)
				if !ok || nextPos+4 > len(data) {
					return nil, errors.New("invalid multi-part OpenEXR attribute type")
				}
				attrSize := int(binary.LittleEndian.Uint32(data[nextPos : nextPos+4]))
				nextPos += 4
				if attrSize < 0 || nextPos+attrSize > len(data) {
					return nil, errors.New("truncated multi-part OpenEXR attribute value")
				}
				pos = nextPos + attrSize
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

	idxR, idxG, idxB, idxA, isYC := selectEXRChannelIndices(h.channels)
	if idxR < 0 && idxG < 0 && idxB < 0 {
		return nil, errors.New("no displayable OpenEXR color channels")
	}
	h.isYC = isYC

	chunkW, chunkH := width, h.scanlinesPerChunk()
	chunkHdrLen := 8
	if h.tiled {
		if h.tileX == 0 || h.tileY == 0 || h.tileX > exrMaxDim || h.tileY > exrMaxDim {
			return nil, errors.New("invalid OpenEXR tile dimensions")
		}
		chunkW, chunkH = int(h.tileX), int(h.tileY)
		chunkHdrLen = 20
	}
	if h.multiPart {
		chunkHdrLen += 4 // leading uint32 partNumber before tile/scanline header
	}

	nxChunks := (width + chunkW - 1) / chunkW
	nyChunks := (height + chunkH - 1) / chunkH
	totalChunks := nxChunks * nyChunks
	if pos+totalChunks*8 > len(data) {
		return nil, errors.New("truncated OpenEXR offset table")
	}

	chunks, overlap, headerErr := readEXRChunks(ctx, data, pos, &h, width, height, chunkW, chunkH, nxChunks, nyChunks, chunkHdrLen)
	if len(chunks) == 0 && headerErr != nil {
		return nil, headerErr
	}

	planeR := make([]float32, width*height)
	planeG := make([]float32, width*height)
	planeB := make([]float32, width*height)
	var planeA []float32
	if idxA >= 0 {
		planeA = make([]float32, width*height)
	}

	indices := [4]int{idxR, idxG, idxB, idxA}
	decoder := exrChunkDecoder{
		header: &h, width: width, height: height, indices: indices,
		planes: [4][]float32{planeR, planeG, planeB, planeA},
	}
	for _, ch := range h.channels {
		decoder.sampleBytes += ch.sampleSize()
		decoder.pxrSampleBytes += ch.sampleSize()
		if ch.typ == exrPixelFloat {
			decoder.pxrSampleBytes--
		}
	}
	if uint64(chunkW)*uint64(chunkH) > exrMaxChunkBytes/uint64(max(decoder.sampleBytes, 1)) {
		return nil, fmt.Errorf("OpenEXR chunk size (%dx%d, %d B/px) exceeds safe memory limit", chunkW, chunkH, decoder.sampleBytes)
	}
	if err := decoder.decodeChunks(ctx, data, chunks, overlap); err != nil {
		return nil, err
	}
	// An earlier chunk's decode error takes precedence over a later malformed header.
	if headerErr != nil {
		return nil, headerErr
	}

	if h.hasSubsampling {
		for k := 0; k < 4; k++ {
			ci := indices[k]
			if ci < 0 || decoder.planes[k] == nil {
				continue
			}
			ch := h.channels[ci]
			if ch.xSampling > 1 || ch.ySampling > 1 {
				upsampleEXRPlane(decoder.planes[k], width, height, int(h.dataWin.minX), int(h.dataWin.minY), ch.xSampling, ch.ySampling)
			}
		}
	}
	if h.isYC {
		yw := exrLuminanceWeights(chroma)
		convertEXRYCToRGB(planeR, planeG, planeB, yw)
	}

	planeA = normalizeEXRAlpha(planeR, planeG, planeB, planeA)

	depth := 16
	for k, i := range indices {
		if k == 3 && planeA == nil {
			continue
		}
		if i >= 0 && h.channels[i].typ != exrPixelHalf {
			depth = 32
		}
	}
	im := &radiance.Image{W: width, H: height, Depth: depth, R: planeR, G: planeG, B: planeB, A: planeA}
	if h.hasDispWin && h.dispWin != h.dataWin {
		im = cropOrPadEXRDisplayWindow(im, h.dataWin, h.dispWin)
	}
	if chroma != nil && !im.ConvertChromaticities(*chroma) {
		return nil, errors.New("invalid EXR chromaticities")
	}
	return im, nil
}

// normalizeEXRAlpha drops an unpopulated all-zero OpenEXR alpha channel when RGB contains visible
// radiance (common in camera/ACES EXR writers such as ASWF ScanLines/Carrots.exr), while keeping
// genuine transparency and truly empty transparent black canvases intact.
func normalizeEXRAlpha(r, g, b, a []float32) []float32 {
	if len(a) == 0 {
		return nil
	}
	for _, av := range a {
		if av > 0 {
			return a
		}
	}
	for i := range r {
		if r[i] > 0 || g[i] > 0 || b[i] > 0 {
			return nil
		}
	}
	return a
}

// cropOrPadEXRDisplayWindow maps a decoded dataWindow radiance.Image onto the file's displayWindow
// (handling VFX overscan crops and padded render regions accurately).
func cropOrPadEXRDisplayWindow(src *radiance.Image, dataWin, dispWin exrBox2i) *radiance.Image {
	dw := int(int64(dispWin.maxX) - int64(dispWin.minX) + 1)
	dh := int(int64(dispWin.maxY) - int64(dispWin.minY) + 1)
	if dw <= 0 || dh <= 0 || dw > exrMaxDim || dh > exrMaxDim || int64(dw)*int64(dh) > 64*1024*1024 {
		return src
	}
	outR := make([]float32, dw*dh)
	outG := make([]float32, dw*dh)
	outB := make([]float32, dw*dh)
	var outA []float32
	if src.A != nil {
		outA = make([]float32, dw*dh)
	}
	offX := int(int64(dataWin.minX) - int64(dispWin.minX))
	offY := int(int64(dataWin.minY) - int64(dispWin.minY))
	for sy := 0; sy < src.H; sy++ {
		dy := sy + offY
		if dy < 0 || dy >= dh {
			continue
		}
		sx0 := max(0, -offX)
		sx1 := min(src.W, dw-offX)
		if sx0 >= sx1 {
			continue
		}
		srcBase := sy*src.W + sx0
		dstBase := dy*dw + (sx0 + offX)
		n := sx1 - sx0
		copy(outR[dstBase:dstBase+n], src.R[srcBase:srcBase+n])
		copy(outG[dstBase:dstBase+n], src.G[srcBase:srcBase+n])
		copy(outB[dstBase:dstBase+n], src.B[srcBase:srcBase+n])
		if outA != nil {
			copy(outA[dstBase:dstBase+n], src.A[srcBase:srcBase+n])
		}
	}
	return &radiance.Image{W: dw, H: dh, Depth: src.Depth, R: outR, G: outG, B: outB, A: outA}
}

type exrChunk struct {
	x, y, w, h uint16
	start, end uint32
}

func readEXRChunks(ctx context.Context, data []byte, pos int, h *exrHeader, width, height, chunkW, chunkH, nx, ny, headerLen int) ([]exrChunk, bool, error) {
	count := nx * ny
	chunks := make([]exrChunk, 0, min(count, 4096))
	// Tiled chunks occupy one fixed grid cell. Scanline chunks can start at any row.
	slots := height
	if h.tiled {
		slots = count
	}
	covered := make([]bool, slots)
	overlap := false
	for i := 0; i < count; i++ {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		off := binary.LittleEndian.Uint64(data[pos+i*8:])
		if off > uint64(len(data)-headerLen) {
			return chunks, overlap, errors.New("OpenEXR chunk offset out of bounds")
		}
		start := int(off) + headerLen
		header := data[int(off):start]
		if h.multiPart {
			partNum := binary.LittleEndian.Uint32(header[0:4])
			if partNum != 0 {
				return chunks, overlap, fmt.Errorf("OpenEXR multi-part chunk references part %d (expected 0)", partNum)
			}
			header = header[4:]
		}
		x, y, slot := 0, i*chunkH, 0
		if h.tiled {
			tx := int(int32(binary.LittleEndian.Uint32(header[0:4])))
			ty := int(int32(binary.LittleEndian.Uint32(header[4:8])))
			lx := int32(binary.LittleEndian.Uint32(header[8:12]))
			ly := int32(binary.LittleEndian.Uint32(header[12:16]))
			if lx != 0 || ly != 0 {
				return chunks, overlap, errors.New("unsupported OpenEXR mip/rip tile level")
			}
			if tx < 0 || ty < 0 || tx >= nx || ty >= ny {
				return chunks, overlap, errors.New("invalid EXR tile coordinates")
			}
			x, y, slot = tx*chunkW, ty*chunkH, ty*nx+tx
		} else {
			line := int64(int32(binary.LittleEndian.Uint32(header[0:4]))) - int64(h.dataWin.minY)
			if line < 0 || line >= int64(height) {
				return chunks, overlap, errors.New("OpenEXR scanline chunk out of bounds")
			}
			y = int(line)
		}
		w, ht := min(chunkW, width-x), min(chunkH, height-y)
		packed := binary.LittleEndian.Uint32(header[len(header)-4:])
		if uint64(packed) > uint64(len(data)-start) {
			return chunks, overlap, errors.New("OpenEXR chunk payload out of bounds")
		}
		chunks = append(chunks, exrChunk{uint16(x), uint16(y), uint16(w), uint16(ht), uint32(start), uint32(start) + packed})
		if !overlap {
			first, last := y, y+ht
			if h.tiled {
				first, last = slot, slot+1
			}
			for j := first; j < last; j++ {
				if covered[j] {
					overlap = true
					break
				}
				covered[j] = true
			}
		}
	}
	return chunks, overlap, nil
}

type exrChunkDecoder struct {
	header                      *exrHeader
	width, height               int
	sampleBytes, pxrSampleBytes int
	indices                     [4]int
	planes                      [4][]float32
}

func (d *exrChunkDecoder) decodeChunks(ctx context.Context, data []byte, chunks []exrChunk, overlap bool) error {
	workers := min(runtime.GOMAXPROCS(0), len(chunks))
	if overlap || workers <= 1 {
		scratch := getEXRScratch()
		defer putEXRScratch(scratch)
		for _, chunk := range chunks {
			if err := d.decodeChunk(ctx, data, chunk, scratch); err != nil {
				return err
			}
		}
		return nil
	}

	type failure struct {
		index int
		err   error
	}
	failures := make([]failure, workers)
	var next atomic.Uint32
	var failed atomic.Bool
	var wg sync.WaitGroup
	for worker := range workers {
		wg.Go(func() {
			scratch := getEXRScratch()
			defer putEXRScratch(scratch)
			for !failed.Load() {
				i := int(next.Add(1) - 1)
				if i >= len(chunks) {
					return
				}
				if err := d.decodeChunk(ctx, data, chunks[i], scratch); err != nil {
					failures[worker] = failure{i, err}
					failed.Store(true)
					return
				}
			}
		})
	}
	wg.Wait()
	// Every earlier chunk was already claimed when a worker reported a failure.
	first := failure{index: len(chunks)}
	for _, f := range failures {
		if f.err != nil && f.index < first.index {
			first = f
		}
	}
	return first.err
}

func (d *exrChunkDecoder) decodeChunk(ctx context.Context, data []byte, c exrChunk, scratch *exrScratch) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	w, ht, x, y := int(c.w), int(c.h), int(c.x), int(c.y)
	if w <= 0 || ht <= 0 || d.sampleBytes <= 0 {
		return errors.New("invalid OpenEXR chunk dimensions")
	}
	var expected64, pxrExpected64 uint64
	if d.header.hasSubsampling {
		minX := int(d.header.dataWin.minX) + x
		maxX := minX + w - 1
		minY := int(d.header.dataWin.minY) + y
		for row := 0; row < ht; row++ {
			absY := minY + row
			for _, ch := range d.header.channels {
				if exrMod(absY, ch.ySampling) != 0 {
					continue
				}
				nx := uint64(exrSubsampledCount(minX, maxX, ch.xSampling))
				expected64 += nx * uint64(ch.sampleSize())
				psz := ch.sampleSize()
				if ch.typ == exrPixelFloat {
					psz--
				}
				pxrExpected64 += nx * uint64(psz)
			}
		}
	} else {
		rowBytes64 := uint64(w) * uint64(d.sampleBytes)
		if rowBytes64 > exrMaxChunkBytes {
			return fmt.Errorf("OpenEXR chunk payload (%d bytes) exceeds safe limit", rowBytes64)
		}
		expected64 = uint64(ht) * rowBytes64
		pxrExpected64 = uint64(w) * uint64(ht) * uint64(d.pxrSampleBytes)
	}
	if expected64 > exrMaxChunkBytes || pxrExpected64 > exrMaxChunkBytes {
		return fmt.Errorf("OpenEXR chunk payload (%d bytes) exceeds safe limit", expected64)
	}
	packed := data[c.start:c.end]
	expected := int(expected64)
	var raw []byte
	var err error
	switch d.header.compression {
	case exrCompPIZ:
		raw, err = unpackEXRPIZ(packed, d.header, x, y, w, ht, expected, scratch)
	case exrCompB44, exrCompB44A:
		raw, err = unpackEXRB44(packed, d.header, x, y, w, ht, expected, scratch)
	case exrCompDWAA, exrCompDWAB:
		raw, err = unpackEXRDWA(packed, d.header, x, y, w, ht, expected, scratch)
	default:
		raw, err = scratch.unpack(packed, d.header.compression, expected, int(pxrExpected64))
	}
	if err != nil {
		return err
	}
	if d.header.compression == exrCompPXR24 && len(packed) != expected {
		idx, p := d.indices, d.planes
		decodeEXRPXR24Chunk(raw, d.header, w, ht, x, y, d.width, idx[0], idx[1], idx[2], idx[3], p[0], p[1], p[2], p[3])
		return nil
	}

	if d.header.hasSubsampling {
		return d.scatterSubsampledChunk(raw, x, y, w, ht)
	}

	rowBytes := w * d.sampleBytes
	chOff := 0
	for ci, ch := range d.header.channels {
		chBytes := w * ch.sampleSize()
		var targets [4][]float32
		n := 0
		for i, idx := range d.indices {
			if idx == ci {
				targets[n] = d.planes[i]
				n++
			}
		}
		if n > 0 {
			var half *[65536]float32
			if ch.typ == exrPixelHalf {
				half = exrHalfToF32LUT()
			}
			for row := 0; row < ht; row++ {
				srcBase, dstBase := row*rowBytes+chOff, (y+row)*d.width+x
				src := raw[srcBase : srcBase+chBytes]
				dst := targets[0][dstBase : dstBase+w]
				switch ch.typ {
				case exrPixelHalf:
					for col := range dst {
						dst[col] = half[binary.LittleEndian.Uint16(src[2*col:])]
					}
				case exrPixelFloat:
					for col := range dst {
						dst[col] = math.Float32frombits(binary.LittleEndian.Uint32(src[4*col:]))
					}
				case exrPixelUint:
					for col := range dst {
						dst[col] = float32(binary.LittleEndian.Uint32(src[4*col:])) / 4294967295.0
					}
				}
				for _, target := range targets[1:n] {
					copy(target[dstBase:dstBase+w], dst)
				}
			}
		}
		chOff += chBytes
	}
	return nil
}

func (d *exrChunkDecoder) scatterSubsampledChunk(raw []byte, x, y, w, ht int) error {
	minX := int(d.header.dataWin.minX) + x
	maxX := minX + w - 1
	minY := int(d.header.dataWin.minY) + y
	half := exrHalfToF32LUT()
	pos := 0
	for row := 0; row < ht; row++ {
		absY := minY + row
		dstRowBase := (y + row) * d.width
		for ci, ch := range d.header.channels {
			if exrMod(absY, ch.ySampling) != 0 {
				continue
			}
			nx := exrSubsampledCount(minX, maxX, ch.xSampling)
			chBytes := nx * ch.sampleSize()
			if pos+chBytes > len(raw) {
				return errors.New("OpenEXR subsampled chunk truncated")
			}
			var targets [4][]float32
			n := 0
			for i, idx := range d.indices {
				if idx == ci && d.planes[i] != nil {
					targets[n] = d.planes[i]
					n++
				}
			}
			if n > 0 && nx > 0 {
				src := raw[pos : pos+chBytes]
				xs := ch.xSampling
				firstX := minX
				if xs > 1 {
					rem := exrMod(minX, xs)
					if rem != 0 {
						firstX += xs - rem
					}
				}
				for col := 0; col < nx; col++ {
					var v float32
					switch ch.typ {
					case exrPixelHalf:
						v = half[binary.LittleEndian.Uint16(src[2*col:])]
					case exrPixelFloat:
						v = math.Float32frombits(binary.LittleEndian.Uint32(src[4*col:]))
					case exrPixelUint:
						v = float32(binary.LittleEndian.Uint32(src[4*col:])) / 4294967295.0
					}
					localX := (firstX + col*xs) - int(d.header.dataWin.minX)
					if localX >= 0 && localX < d.width {
						dstIdx := dstRowBase + localX
						for _, t := range targets[:n] {
							t[dstIdx] = v
						}
					}
				}
			}
			pos += chBytes
		}
	}
	return nil
}

// upsampleEXRPlane bilinearly reconstructs a subsampled (xSampling x ySampling) OpenEXR plane in place.
func upsampleEXRPlane(plane []float32, w, h, minX, minY, xs, ys int) {
	if xs <= 1 && ys <= 1 {
		return
	}
	if xs <= 0 {
		xs = 1
	}
	if ys <= 0 {
		ys = 1
	}
	// First interpolate horizontally on every sampled row.
	firstX := 0
	if rem := exrMod(minX, xs); rem != 0 {
		firstX = xs - rem
	}
	firstY := 0
	if rem := exrMod(minY, ys); rem != 0 {
		firstY = ys - rem
	}
	if xs > 1 {
		for y := firstY; y < h; y += ys {
			row := plane[y*w : (y+1)*w]
			if firstX >= w {
				continue
			}
			for x := 0; x < firstX; x++ {
				row[x] = row[firstX]
			}
			lastX := firstX
			for sx := firstX; sx < w; sx += xs {
				lastX = sx
				nextX := sx + xs
				if nextX < w {
					v0, v1 := row[sx], row[nextX]
					for k := 1; k < xs; k++ {
						t := float32(k) / float32(xs)
						row[sx+k] = v0*(1-t) + v1*t
					}
				}
			}
			for x := lastX + 1; x < w; x++ {
				row[x] = row[lastX]
			}
		}
	}
	// Then interpolate vertically across rows.
	if ys > 1 {
		if firstY >= h {
			return
		}
		for y := 0; y < firstY; y++ {
			copy(plane[y*w:(y+1)*w], plane[firstY*w:(firstY+1)*w])
		}
		lastY := firstY
		for sy := firstY; sy < h; sy += ys {
			lastY = sy
			nextY := sy + ys
			if nextY < h {
				r0 := plane[sy*w : (sy+1)*w]
				r1 := plane[nextY*w : (nextY+1)*w]
				for k := 1; k < ys; k++ {
					t := float32(k) / float32(ys)
					inv := 1 - t
					dst := plane[(sy+k)*w : (sy+k+1)*w]
					for x := 0; x < w; x++ {
						dst[x] = r0[x]*inv + r1[x]*t
					}
				}
			}
		}
		for y := lastY + 1; y < h; y++ {
			copy(plane[y*w:(y+1)*w], plane[lastY*w:(lastY+1)*w])
		}
	}
}

func exrLuminanceWeights(chroma *[8]float64) [3]float32 {
	if chroma != nil {
		rx, ry := chroma[0], chroma[1]
		gx, gy := chroma[2], chroma[3]
		bx, by := chroma[4], chroma[5]
		wx, wy := chroma[6], chroma[7]
		if ry > 1e-6 && gy > 1e-6 && by > 1e-6 && wy > 1e-6 {
			X := wx / wy
			Z := (1 - wx - wy) / wy
			m00, m01, m02 := rx/ry, gx/gy, bx/by
			m10, m11, m12 := 1.0, 1.0, 1.0
			m20, m21, m22 := (1-rx-ry)/ry, (1-gx-gy)/gy, (1-bx-by)/by
			det := m00*(m11*m22-m12*m21) - m01*(m10*m22-m12*m20) + m02*(m10*m21-m11*m20)
			if math.Abs(det) > 1e-9 {
				inv := 1.0 / det
				sr := ((m11*m22-m12*m21)*X + (m02*m21-m01*m22)*1.0 + (m01*m12-m02*m11)*Z) * inv
				sg := ((m12*m20-m10*m22)*X + (m00*m22-m02*m20)*1.0 + (m02*m10-m00*m12)*Z) * inv
				sb := ((m10*m21-m11*m20)*X + (m01*m20-m00*m21)*1.0 + (m00*m11-m01*m10)*Z) * inv
				if sr > 0 && sg > 1e-4 && sb > 0 {
					return [3]float32{float32(sr), float32(sg), float32(sb)}
				}
			}
		}
	}
	return [3]float32{0.2126, 0.7152, 0.0722}
}

// convertEXRYCToRGB converts OpenEXR luminance-chroma planes (Y in planeR, RY in planeG, BY in planeB)
// into linear RGB in-place per OpenEXR ImfRgbaYca::YCAtoRGBA.
func convertEXRYCToRGB(planeY, planeRY, planeBY []float32, yw [3]float32) {
	invYwG := float32(1.0) / yw[1]
	for i := range planeY {
		y := planeY[i]
		ry := planeRY[i]
		by := planeBY[i]
		if y == 0 {
			planeY[i], planeRY[i], planeBY[i] = 0, 0, 0
			continue
		}
		r := (ry + 1) * y
		b := (by + 1) * y
		g := (y - r*yw[0] - b*yw[2]) * invYwG
		planeY[i] = r
		planeRY[i] = g
		planeBY[i] = b
	}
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
		xSamp := int(int32(binary.LittleEndian.Uint32(val[next+8 : next+12])))
		ySamp := int(int32(binary.LittleEndian.Uint32(val[next+12 : next+16])))
		if xSamp <= 0 || ySamp <= 0 || xSamp > 8 || ySamp > 8 {
			return nil, fmt.Errorf("unsupported OpenEXR channel sampling %dx%d", xSamp, ySamp)
		}
		if len(chs) >= exrMaxChannels {
			return nil, fmt.Errorf("OpenEXR channel count exceeds safe limit (%d)", exrMaxChannels)
		}
		chs = append(chs, exrChannel{name: name, typ: pt, xSampling: xSamp, ySampling: ySamp})
		pos = next + 16
	}
	return chs, nil
}

func selectEXRChannelIndices(chs []exrChannel) (idxR, idxG, idxB, idxA int, isYC bool) {
	idxR, idxG, idxB, idxA = -1, -1, -1, -1
	idxY, idxRY, idxBY := -1, -1, -1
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
		case "RY":
			if idxRY < 0 {
				idxRY = i
			}
		case "BY":
			if idxBY < 0 {
				idxBY = i
			}
		}
	}
	if idxR < 0 && idxG < 0 && idxB < 0 {
		if idxY >= 0 && idxRY >= 0 && idxBY >= 0 {
			return idxY, idxRY, idxBY, idxA, true
		}
		if idxY >= 0 {
			return idxY, idxY, idxY, idxA, false
		}
		if len(chs) >= 3 {
			return 0, 1, 2, idxA, false
		}
		if len(chs) >= 1 {
			return 0, 0, 0, idxA, false
		}
		return -1, -1, -1, -1, false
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
	return idxR, idxG, idxB, idxA, false
}

type exrScratch struct {
	pred, raw []byte
}

var exrScratchPool sync.Pool

func getEXRScratch() *exrScratch {
	if s := exrScratchPool.Get(); s != nil {
		return s.(*exrScratch)
	}
	return new(exrScratch)
}

func putEXRScratch(s *exrScratch) {
	const maxPooledBuffer = 16 << 20
	if cap(s.pred) > maxPooledBuffer {
		s.pred = nil
	}
	if cap(s.raw) > maxPooledBuffer {
		s.raw = nil
	}
	exrScratchPool.Put(s)
}

func resizeEXRBuffer(buf []byte, n int) []byte {
	if cap(buf) >= n {
		return buf[:n]
	}
	return make([]byte, n)
}

func (s *exrScratch) unpack(src []byte, compression byte, expected, pxrExpected int) ([]byte, error) {
	if len(src) == expected || compression == exrCompNone {
		if len(src) != expected {
			return nil, errors.New("unexpected OpenEXR uncompressed chunk size")
		}
		return src, nil
	}
	var err error
	switch compression {
	case exrCompRLE:
		s.pred = resizeEXRBuffer(s.pred, expected)
		err = decompressEXRRLE(src, s.pred)
	case exrCompZIPS, exrCompZIP:
		err = decompressEXRZlib(src, &s.pred, expected)
	case exrCompPXR24:
		if err := decompressEXRZlib(src, &s.pred, pxrExpected); err != nil {
			return nil, err
		}
		return s.pred, nil
	default:
		return nil, fmt.Errorf("unsupported OpenEXR compression mode %d", compression)
	}
	if err != nil {
		return nil, err
	}
	s.raw = resizeEXRBuffer(s.raw, expected)
	reconstructEXRBytes(s.pred, s.raw)
	return s.raw, nil
}

func decompressEXRRLE(src, dst []byte) error {
	expected := len(dst)
	out := dst[:0]
	i := 0
	for i < len(src) {
		count := int(int8(src[i]))
		i++
		if count < 0 {
			n := -count
			if i+n > len(src) || len(out)+n > expected {
				return errors.New("corrupt OpenEXR RLE literal run")
			}
			out = append(out, src[i:i+n]...)
			i += n
		} else {
			n := count + 1
			if i >= len(src) || len(out)+n > expected {
				return errors.New("corrupt OpenEXR RLE repeat run")
			}
			b := src[i]
			i++
			for k := 0; k < n; k++ {
				out = append(out, b)
			}
		}
	}
	if len(out) != expected {
		return errors.New("OpenEXR RLE length mismatch")
	}
	return nil
}

type exrZlibReader struct {
	input bytes.Reader
	zlib  io.ReadCloser
}

var exrZlibPool = sync.Pool{New: func() any { return new(exrZlibReader) }}

func decompressEXRZlib(src []byte, dst *[]byte, expected int) error {
	zr := exrZlibPool.Get().(*exrZlibReader)
	zr.input.Reset(src)
	defer func() {
		zr.input.Reset(nil)
		exrZlibPool.Put(zr)
	}()
	if zr.zlib == nil {
		var err error
		zr.zlib, err = zlib.NewReader(&zr.input)
		if err != nil {
			return err
		}
	} else if err := zr.zlib.(zlib.Resetter).Reset(&zr.input, nil); err != nil {
		return err
	}
	defer zr.zlib.Close()
	*dst = resizeEXRBuffer(*dst, expected)
	_, err := io.ReadFull(zr.zlib, *dst)
	return err
}

func reconstructEXRBytes(pred, raw []byte) {
	for i := 1; i < len(pred); i++ {
		pred[i] = pred[i] + pred[i-1] - 128
	}
	split := (len(pred) + 1) / 2
	for i := 0; i < split; i++ {
		raw[2*i] = pred[i]
		if split+i < len(pred) {
			raw[2*i+1] = pred[split+i]
		}
	}
}

func decodeEXRPXR24Chunk(
	raw []byte,
	h *exrHeader,
	w, ht, dstX, dstY, fullW int,
	idxR, idxG, idxB, idxA int,
	planeR, planeG, planeB, planeA []float32,
) {
	var half *[65536]float32
	for _, ch := range h.channels {
		if ch.typ == exrPixelHalf {
			half = exrHalfToF32LUT()
			break
		}
	}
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
						v := half[uint16(acc)]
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

var exrHalfToF32LUT = sync.OnceValue(func() *[65536]float32 {
	table := new([65536]float32)
	for i := range table {
		table[i] = halfToFloat32(uint16(i))
	}
	return table
})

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
