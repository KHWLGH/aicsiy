package decoder

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"io"
	"sync"
	"time"

	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/webp"
)

// isAnimatedWebP reports whether a RIFF WEBP buffer declares the VP8X animation flag (bit 1).
func isAnimatedWebP(data []byte) bool {
	if len(data) < 30 || !bytes.Equal(data[:4], []byte("RIFF")) || !bytes.Equal(data[8:12], []byte("WEBP")) {
		return false
	}
	if string(data[12:16]) != "VP8X" {
		return false
	}
	return data[20]&0x02 != 0
}

type webpFrameMeta struct {
	fx, fy, fw, fh int
	dur            time.Duration
	noBlend        bool
	disposeBg      bool
	chunks         []byte
}

func validateWebPAnimDims(w, h int) error {
	if w <= 0 || h <= 0 || w > 16384 || h > 16384 || uint64(w)*uint64(h) > maxDecodePixels {
		return fmt.Errorf("invalid WebP dimensions %dx%d", w, h)
	}
	return nil
}

func parseWebPAnimIndex(data []byte) (canvasW, canvasH, loopCount int, meta []webpFrameMeta, err error) {
	if len(data) < 30 || string(data[12:16]) != "VP8X" {
		return 0, 0, 0, nil, fmt.Errorf("not an extended VP8X WebP")
	}
	canvasW = int(uint32(data[24])|uint32(data[25])<<8|uint32(data[26])<<16) + 1
	canvasH = int(uint32(data[27])|uint32(data[28])<<8|uint32(data[29])<<16) + 1
	if err := validateWebPAnimDims(canvasW, canvasH); err != nil {
		return 0, 0, 0, nil, err
	}
	pos := 12
	for pos+8 <= len(data) {
		fourCC := string(data[pos : pos+4])
		chunkSize := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		pos += 8
		if chunkSize < 0 || pos+chunkSize > len(data) {
			break
		}
		payload := data[pos : pos+chunkSize]
		pos += chunkSize
		if chunkSize&1 == 1 && pos < len(data) {
			pos++
		}
		switch fourCC {
		case "ANIM":
			if len(payload) >= 6 {
				loopCount = int(binary.LittleEndian.Uint16(payload[4:6]))
			}
		case "ANMF":
			if len(payload) < 16 {
				continue
			}
			fx := int(uint32(payload[0])|uint32(payload[1])<<8|uint32(payload[2])<<16) * 2
			fy := int(uint32(payload[3])|uint32(payload[4])<<8|uint32(payload[5])<<16) * 2
			fw := int(uint32(payload[6])|uint32(payload[7])<<8|uint32(payload[8])<<16) + 1
			fh := int(uint32(payload[9])|uint32(payload[10])<<8|uint32(payload[11])<<16) + 1
			if err := validateWebPAnimDims(fw, fh); err != nil {
				return 0, 0, 0, nil, err
			}
			durMs := int(uint32(payload[12]) | uint32(payload[13])<<8 | uint32(payload[14])<<16)
			if durMs == 0 {
				durMs = 100
			}
			flags := payload[15]
			meta = append(meta, webpFrameMeta{
				fx:        fx,
				fy:        fy,
				fw:        fw,
				fh:        fh,
				dur:       time.Duration(durMs) * time.Millisecond,
				noBlend:   flags&0x02 != 0,
				disposeBg: flags&0x01 != 0,
				chunks:    payload[16:],
			})
		}
	}
	return canvasW, canvasH, loopCount, meta, nil
}

const (
	webpKeyframeInterval = 45
	webpKeyframeMaxBytes = 64 << 20
)

// StreamingWebPDecoder plays arbitrarily long high-resolution animated WebP files with bounded RAM
// (zero 8-frame 1080p truncation) while supporting fast backward seeking via periodic keyframes.
type StreamingWebPDecoder struct {
	mu        sync.Mutex
	w, h      int
	loopCount int
	meta      []webpFrameMeta
	starts    []time.Duration
	total     time.Duration
	xf        *radiance.ICCTransform

	canvas        *image.RGBA    // Running composited canvas at state just AFTER compIdx
	outRing       [2]*image.RGBA // 2-slot reusable ICC-adjusted output ring (eliminates per-frame cloneRGBAImage GC churn)
	ringIdx       [2]int         // Frame index currently rendered in each outRing slot (-1 = stale)
	ringSlot      int            // Last slot yielded by Next()
	firstFrame    *image.RGBA    // Frame 0 cached for fast thumbnails / rewind
	compIdx       int            // Last composited frame index (-1 = clean empty canvas)
	cursor        int            // Next frame index to yield from Next()
	anmfBody      bytes.Buffer   // Reused per-frame ANMF chunk staging buffer
	anmfRiff      bytes.Buffer   // Reused per-frame RIFF/WEBP wrapper buffer
	keyframes     map[int][]byte // Periodic canvas snapshots every 45 frames for fast backward seek
	keyframeOrder []int          // Insertion order for bounded eviction
	keyframeBytes int64
}

func newStreamingWebPDecoder(w, h, loopCount int, meta []webpFrameMeta, xf *radiance.ICCTransform) (*StreamingWebPDecoder, error) {
	starts := make([]time.Duration, len(meta))
	var total time.Duration
	for i, m := range meta {
		starts[i] = total
		total += m.dur
	}
	d := &StreamingWebPDecoder{
		w:         w,
		h:         h,
		loopCount: loopCount,
		meta:      meta,
		starts:    starts,
		total:     total,
		xf:        xf,
		canvas:    image.NewRGBA(image.Rect(0, 0, w, h)),
		outRing: [2]*image.RGBA{
			image.NewRGBA(image.Rect(0, 0, w, h)),
			image.NewRGBA(image.Rect(0, 0, w, h)),
		},
		ringIdx: [2]int{-1, -1},
		compIdx: -1,
	}
	if err := d.advanceCanvasToLocked(0); err != nil {
		return nil, err
	}
	d.firstFrame = cloneRGBAImage(d.renderOutSlotLocked(0))
	return d, nil
}

func (d *StreamingWebPDecoder) compositeNextLocked() error {
	nextIdx := d.compIdx + 1
	if nextIdx >= len(d.meta) {
		return io.EOF
	}
	if d.compIdx >= 0 && d.meta[d.compIdx].disposeBg {
		pm := d.meta[d.compIdx]
		prevRect := image.Rect(pm.fx, pm.fy, pm.fx+pm.fw, pm.fy+pm.fh).Intersect(d.canvas.Bounds())
		if !prevRect.Empty() {
			draw.Draw(d.canvas, prevRect, image.Transparent, image.Point{}, draw.Src)
		}
	}
	m := d.meta[nextIdx]
	subImg, err := decodeANMFFrameInto(&d.anmfBody, &d.anmfRiff, m.chunks, m.fw, m.fh)
	if err == nil && subImg != nil {
		subRect := image.Rect(m.fx, m.fy, m.fx+m.fw, m.fy+m.fh).Intersect(d.canvas.Bounds())
		if !subRect.Empty() {
			srcPt := image.Pt(subRect.Min.X-m.fx+subImg.Bounds().Min.X, subRect.Min.Y-m.fy+subImg.Bounds().Min.Y)
			compositeWebPFrame(d.canvas, subRect, subImg, srcPt, m.noBlend)
		}
	}
	d.compIdx = nextIdx
	if nextIdx > 0 && nextIdx%webpKeyframeInterval == 0 {
		d.storeKeyframeLocked(nextIdx)
	}
	return nil
}

func (d *StreamingWebPDecoder) storeKeyframeLocked(idx int) {
	if _, exists := d.keyframes[idx]; exists {
		return
	}
	frameBytes := int64(len(d.canvas.Pix))
	if frameBytes <= 0 || frameBytes > webpKeyframeMaxBytes {
		return
	}
	if d.keyframes == nil {
		d.keyframes = make(map[int][]byte, 8)
	}
	for d.keyframeBytes+frameBytes > webpKeyframeMaxBytes && len(d.keyframeOrder) > 0 {
		evict := d.keyframeOrder[0]
		d.keyframeOrder = d.keyframeOrder[1:]
		if b, ok := d.keyframes[evict]; ok {
			d.keyframeBytes -= int64(len(b))
			delete(d.keyframes, evict)
		}
	}
	snap := make([]byte, len(d.canvas.Pix))
	copy(snap, d.canvas.Pix)
	d.keyframes[idx] = snap
	d.keyframeOrder = append(d.keyframeOrder, idx)
	d.keyframeBytes += frameBytes
}

func compositeWebPFrame(dst *image.RGBA, r image.Rectangle, src image.Image, sp image.Point, noBlend bool) {
	switch s := src.(type) {
	case *image.YCbCr:
		// YCbCr is opaque: always draw.Src without per-pixel Porter-Duff blending.
		bx := sp.X - s.Rect.Min.X
		by := sp.Y - s.Rect.Min.Y
		dx0, dy0 := r.Min.X-dst.Rect.Min.X, r.Min.Y-dst.Rect.Min.Y
		w, h := r.Dx(), r.Dy()
		for y := 0; y < h; y++ {
			drow := dst.Pix[(dy0+y)*dst.Stride+dx0*4:]
			py := s.Rect.Min.Y + by + y
			yiBase := (py-s.Rect.Min.Y)*s.YStride + bx
			for x := 0; x < w; x++ {
				px := s.Rect.Min.X + bx + x
				ci := s.COffset(px, py)
				rr, gg, bb := fastWebPYCbCrToRGB(s.Y[yiBase+x], s.Cb[ci], s.Cr[ci])
				o := x * 4
				drow[o+0], drow[o+1], drow[o+2], drow[o+3] = rr, gg, bb, 255
			}
		}
		return
	case *image.NYCbCrA:
		bx := sp.X - s.Rect.Min.X
		by := sp.Y - s.Rect.Min.Y
		dx0, dy0 := r.Min.X-dst.Rect.Min.X, r.Min.Y-dst.Rect.Min.Y
		w, h := r.Dx(), r.Dy()
		for y := 0; y < h; y++ {
			drow := dst.Pix[(dy0+y)*dst.Stride+dx0*4:]
			py := s.Rect.Min.Y + by + y
			yiBase := (py-s.Rect.Min.Y)*s.YStride + bx
			aiBase := (py-s.Rect.Min.Y)*s.AStride + bx
			for x := 0; x < w; x++ {
				a := s.A[aiBase+x]
				o := x * 4
				if noBlend {
					if a == 0 {
						drow[o+0], drow[o+1], drow[o+2], drow[o+3] = 0, 0, 0, 0
						continue
					}
					px := s.Rect.Min.X + bx + x
					ci := s.COffset(px, py)
					rr, gg, bb := fastWebPYCbCrToRGB(s.Y[yiBase+x], s.Cb[ci], s.Cr[ci])
					if a == 255 {
						drow[o+0], drow[o+1], drow[o+2], drow[o+3] = rr, gg, bb, 255
					} else {
						a32 := uint32(a)
						drow[o+0] = uint8((uint32(rr)*a32 + 127) / 255)
						drow[o+1] = uint8((uint32(gg)*a32 + 127) / 255)
						drow[o+2] = uint8((uint32(bb)*a32 + 127) / 255)
						drow[o+3] = a
					}
					continue
				}
				if a == 0 {
					continue
				}
				px := s.Rect.Min.X + bx + x
				ci := s.COffset(px, py)
				rr, gg, bb := fastWebPYCbCrToRGB(s.Y[yiBase+x], s.Cb[ci], s.Cr[ci])
				if a == 255 {
					drow[o+0], drow[o+1], drow[o+2], drow[o+3] = rr, gg, bb, 255
				} else {
					a32 := uint32(a)
					inv := 255 - a32
					drow[o+0] = uint8(min((uint32(rr)*a32+uint32(drow[o+0])*inv+127)/255, 255))
					drow[o+1] = uint8(min((uint32(gg)*a32+uint32(drow[o+1])*inv+127)/255, 255))
					drow[o+2] = uint8(min((uint32(bb)*a32+uint32(drow[o+2])*inv+127)/255, 255))
					drow[o+3] = uint8(min((a32*255+uint32(drow[o+3])*inv+127)/255, 255))
				}
			}
		}
		return
	}
	op := draw.Over
	if noBlend {
		op = draw.Src
	}
	draw.Draw(dst, r, src, sp, op)
}

func (d *StreamingWebPDecoder) advanceCanvasToLocked(target int) error {
	if target < 0 || target >= len(d.meta) {
		return io.EOF
	}
	if target == d.compIdx {
		return nil
	}
	if target < d.compIdx {
		bestIdx := -1
		var bestSnap []byte
		for k, snap := range d.keyframes {
			if k <= target && k > bestIdx {
				bestIdx = k
				bestSnap = snap
			}
		}
		if bestIdx >= 0 && len(bestSnap) == len(d.canvas.Pix) {
			copy(d.canvas.Pix, bestSnap)
			d.compIdx = bestIdx
		} else {
			clear(d.canvas.Pix)
			d.compIdx = -1
		}
	}
	for d.compIdx < target {
		if err := d.compositeNextLocked(); err != nil {
			return err
		}
	}
	return nil
}

func (d *StreamingWebPDecoder) renderOutSlotLocked(slot int) *image.RGBA {
	buf := d.outRing[slot]
	if d.ringIdx[slot] == d.compIdx {
		return buf
	}
	copy(buf.Pix, d.canvas.Pix)
	if d.xf != nil && !d.xf.IsNoop() {
		d.xf.TransformRGBA(buf)
	}
	d.ringIdx[slot] = d.compIdx
	return buf
}

func (d *StreamingWebPDecoder) Next() (ui.VideoFrame, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cursor >= len(d.meta) {
		return ui.VideoFrame{}, io.EOF
	}
	idx := d.cursor
	if err := d.advanceCanvasToLocked(idx); err != nil {
		return ui.VideoFrame{}, err
	}
	d.ringSlot ^= 1
	buf := d.renderOutSlotLocked(d.ringSlot)
	d.cursor++
	return ui.VideoFrame{
		Image:    buf,
		Duration: d.meta[idx].dur,
	}, nil
}

func (d *StreamingWebPDecoder) Rewind() error {
	d.mu.Lock()
	d.cursor = 0
	d.mu.Unlock()
	return nil
}

func (d *StreamingWebPDecoder) Duration() time.Duration { return d.total }
func (d *StreamingWebPDecoder) LoopCount() int          { return d.loopCount }
func (d *StreamingWebPDecoder) FrameCount() int         { return len(d.meta) }

func (d *StreamingWebPDecoder) FrameStartTime(idx int) time.Duration {
	if len(d.starts) == 0 {
		return 0
	}
	idx = min(max(idx, 0), len(d.starts)-1)
	return d.starts[idx]
}

func (d *StreamingWebPDecoder) frameIndexAtLocked(pos time.Duration) int {
	n := len(d.starts)
	if n == 0 || pos <= 0 {
		return 0
	}
	if d.total > 0 && pos >= d.total {
		pos = pos % d.total
	}
	lo, hi := 0, n-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if d.starts[mid] <= pos {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo
}

func (d *StreamingWebPDecoder) FrameIndexAt(pos time.Duration) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.frameIndexAtLocked(pos)
}

func (d *StreamingWebPDecoder) Seek(pos time.Duration) (time.Duration, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.meta) == 0 {
		return 0, io.EOF
	}
	idx := d.frameIndexAtLocked(pos)
	d.cursor = idx
	return d.starts[idx], nil
}

func (d *StreamingWebPDecoder) FrameImageAt(idx int) image.Image {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.meta) == 0 {
		return nil
	}
	idx = min(max(idx, 0), len(d.meta)-1)
	if idx == 0 && d.firstFrame != nil {
		return d.firstFrame
	}
	if err := d.advanceCanvasToLocked(idx); err != nil {
		return d.firstFrame
	}
	snap := cloneRGBAImage(d.canvas)
	if d.xf != nil && !d.xf.IsNoop() {
		d.xf.TransformRGBA(snap)
	}
	return snap
}

// decodeAnimatedWebP parses an extended WebP (VP8X + ANIM + ANMF) container in pure Go,
// eagerly caching short sequences and streaming long high-res sequences with zero frame truncation.
func decodeAnimatedWebP(ctx context.Context, path string, data []byte, fileSize int64) (*Asset, error) {
	canvasW, canvasH, loopCount, meta, err := parseWebPAnimIndex(data)
	if err != nil {
		return nil, err
	}
	if len(meta) == 0 {
		return nil, fmt.Errorf("animated WebP has no decodable frames")
	}

	iccBytes := radiance.ExtractICC(data)
	var srcProf *radiance.ICCProfile
	var colorProf string
	if len(iccBytes) > 0 {
		if p, ok := radiance.ParseICC(iccBytes); ok {
			srcProf = p
			colorProf = p.Description
		}
	}
	var xf *radiance.ICCTransform
	if radiance.ColorManagementEnabled() {
		xf = radiance.BuildColorTransform(srcProf, radiance.EffectiveDisplayICCProfile())
	}

	if len(meta) == 1 {
		frames, _, _, _, err := decodeWebPAnimationFrames(ctx, data, 1)
		if err != nil || len(frames) == 0 {
			return nil, fmt.Errorf("animated WebP frame decode failed: %w", err)
		}
		return assetFromOwnedImageColorManaged(path, FormatWebP, "WebP", fileSize, frames[0], data, nil, 0, 0), nil
	}

	budget := max(frameBudget(image.Config{Width: canvasW, Height: canvasH}), 2)
	if len(meta) > budget {
		// Stream long / high-res animated WebP on demand so ALL frames play with O(1) RAM!
		streamDec, err := newStreamingWebPDecoder(canvasW, canvasH, loopCount, meta, xf)
		if err != nil {
			return nil, err
		}
		return &Asset{
			Path:         path,
			Format:       FormatWebPAnimated,
			FormatLabel:  "WebP (Anim)",
			FileSize:     fileSize,
			Width:        canvasW,
			Height:       canvasH,
			BitDepth:     8,
			HasAlpha:     true,
			Channels:     4,
			ColorProfile: colorProf,
			AnimDecoder:  streamDec,
			Thumb:        MakeThumbnail(streamDec.firstFrame, 128),
			Preview:      MakePreview(streamDec.firstFrame, PreviewMaxSide),
		}, nil
	}

	frames, delays, canvasW, canvasH, err := decodeWebPAnimationFrames(ctx, data, len(meta))
	if err != nil {
		return nil, err
	}
	if len(frames) == 0 {
		return nil, fmt.Errorf("animated WebP has no decodable frames")
	}
	if xf != nil && !xf.IsNoop() {
		for _, fr := range frames {
			if rgba, ok := fr.(*image.RGBA); ok {
				xf.TransformRGBA(rgba)
			}
		}
	}

	return &Asset{
		Path:         path,
		Format:       FormatWebPAnimated,
		FormatLabel:  "WebP (Anim)",
		FileSize:     fileSize,
		Width:        canvasW,
		Height:       canvasH,
		BitDepth:     8,
		HasAlpha:     true,
		Channels:     4,
		ColorProfile: colorProf,
		AnimDecoder:  NewFrameSequenceDecoder(frames, delays).SetLoopCount(loopCount),
		Thumb:        MakeThumbnail(frames[0], 128),
		Preview:      MakePreview(frames[0], PreviewMaxSide),
	}, nil
}

func decodeWebPAnimationFrames(ctx context.Context, data []byte, limitFrames int) ([]image.Image, []float64, int, int, error) {
	if len(data) < 30 || string(data[12:16]) != "VP8X" {
		return nil, nil, 0, 0, fmt.Errorf("not an extended VP8X WebP")
	}
	canvasW := int(uint32(data[24])|uint32(data[25])<<8|uint32(data[26])<<16) + 1
	canvasH := int(uint32(data[27])|uint32(data[28])<<8|uint32(data[29])<<16) + 1
	if err := validateWebPAnimDims(canvasW, canvasH); err != nil {
		return nil, nil, 0, 0, err
	}

	maxFrames := limitFrames
	if maxFrames <= 0 {
		maxFrames = frameBudget(image.Config{Width: canvasW, Height: canvasH})
		if maxFrames < 2 {
			maxFrames = 2
		}
	}

	canvas := image.NewRGBA(image.Rect(0, 0, canvasW, canvasH))
	var frames []image.Image
	var delays []float64

	pos := 12
	for pos+8 <= len(data) {
		if ctx != nil && ctx.Err() != nil {
			return nil, nil, 0, 0, ctx.Err()
		}
		fourCC := string(data[pos : pos+4])
		chunkSize := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		pos += 8
		if chunkSize < 0 || pos+chunkSize > len(data) {
			break
		}
		payload := data[pos : pos+chunkSize]
		pos += chunkSize
		if chunkSize&1 == 1 && pos < len(data) {
			pos++
		}

		switch fourCC {
		case "ANIM":
			// Per RFC 9649 / libwebp reference decoder, ANIM background color is ignored for frame disposal.
		case "ANMF":
			if len(frames) >= maxFrames {
				return frames, delays, canvasW, canvasH, nil
			}
			if len(payload) < 16 {
				continue
			}
			fx := int(uint32(payload[0])|uint32(payload[1])<<8|uint32(payload[2])<<16) * 2
			fy := int(uint32(payload[3])|uint32(payload[4])<<8|uint32(payload[5])<<16) * 2
			fw := int(uint32(payload[6])|uint32(payload[7])<<8|uint32(payload[8])<<16) + 1
			fh := int(uint32(payload[9])|uint32(payload[10])<<8|uint32(payload[11])<<16) + 1
			if err := validateWebPAnimDims(fw, fh); err != nil {
				return nil, nil, 0, 0, err
			}
			durMs := int(uint32(payload[12]) | uint32(payload[13])<<8 | uint32(payload[14])<<16)
			flags := payload[15]
			noBlend := flags&0x02 != 0
			disposeBg := flags&0x01 != 0

			subImg, err := decodeANMFFrame(payload[16:], fw, fh)
			if err != nil || subImg == nil {
				continue
			}
			subRect := image.Rect(fx, fy, fx+fw, fy+fh).Intersect(canvas.Bounds())
			if !subRect.Empty() {
				srcPt := image.Pt(subRect.Min.X-fx+subImg.Bounds().Min.X, subRect.Min.Y-fy+subImg.Bounds().Min.Y)
				compositeWebPFrame(canvas, subRect, subImg, srcPt, noBlend)
			}

			snap := image.NewRGBA(canvas.Bounds())
			copy(snap.Pix, canvas.Pix)
			frames = append(frames, snap)
			sec := float64(durMs) / 1000.0
			if durMs == 0 {
				sec = 0.1
			}
			delays = append(delays, sec)

			if disposeBg && !subRect.Empty() {
				// Dispose to transparent black (RFC 9649 / libwebp standard behavior).
				draw.Draw(canvas, subRect, image.Transparent, image.Point{}, draw.Src)
			}
		}
	}

	return frames, delays, canvasW, canvasH, nil
}

// decodeANMFFrame wraps the ALPH + VP8/VP8L sub-chunks inside an ANMF frame into a valid
// single-frame RIFF WEBP buffer so golang.org/x/image/webp can decode it directly.
func decodeANMFFrame(frameChunks []byte, fw, fh int) (image.Image, error) {
	var body, riff bytes.Buffer
	return decodeANMFFrameInto(&body, &riff, frameChunks, fw, fh)
}

func decodeANMFFrameInto(body, riff *bytes.Buffer, frameChunks []byte, fw, fh int) (image.Image, error) {
	if err := validateWebPAnimDims(fw, fh); err != nil {
		return nil, err
	}
	var alphChunk, bitChunk []byte
	var bitTag string

	pos := 0
	for pos+8 <= len(frameChunks) {
		tag := string(frameChunks[pos : pos+4])
		sz := int(binary.LittleEndian.Uint32(frameChunks[pos+4 : pos+8]))
		pos += 8
		if sz < 0 || pos+sz > len(frameChunks) {
			break
		}
		payload := frameChunks[pos : pos+sz]
		pos += sz
		if sz&1 == 1 && pos < len(frameChunks) {
			pos++
		}
		switch tag {
		case "ALPH":
			alphChunk = payload
		case "VP8 ", "VP8L":
			bitTag = tag
			bitChunk = payload
		}
	}
	if len(bitChunk) == 0 {
		return nil, fmt.Errorf("ANMF missing VP8/VP8L payload")
	}

	body.Reset()
	writeChunk := func(tag string, p []byte) {
		body.WriteString(tag)
		var u32 [4]byte
		binary.LittleEndian.PutUint32(u32[:], uint32(len(p)))
		body.Write(u32[:])
		body.Write(p)
		if len(p)&1 == 1 {
			body.WriteByte(0)
		}
	}

	if len(alphChunk) > 0 {
		var vp8x [10]byte
		vp8x[0] = 1 << 4 // Alpha flag
		wm1, hm1 := uint32(fw-1), uint32(fh-1)
		vp8x[4], vp8x[5], vp8x[6] = byte(wm1), byte(wm1>>8), byte(wm1>>16)
		vp8x[7], vp8x[8], vp8x[9] = byte(hm1), byte(hm1>>8), byte(hm1>>16)
		writeChunk("VP8X", vp8x[:])
		writeChunk("ALPH", alphChunk)
	}
	writeChunk(bitTag, bitChunk)

	riff.Reset()
	riff.Grow(12 + body.Len())
	riff.WriteString("RIFF")
	var u32 [4]byte
	binary.LittleEndian.PutUint32(u32[:], uint32(4+body.Len()))
	riff.Write(u32[:])
	riff.WriteString("WEBP")
	riff.Write(body.Bytes())
	return webp.Decode(bytes.NewReader(riff.Bytes()))
}
