package decoder

import (
	"image"
	"io"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// AnimInspector provides frame-level inspection, seeking, and static-frame extraction
// across all animated decoders (GIF, APNG, WebP, AVIF, HEIC, JXL).
type AnimInspector interface {
	ui.VideoDecoder
	FrameCount() int
	FrameStartTime(idx int) time.Duration
	FrameIndexAt(pos time.Duration) int
	FrameImageAt(idx int) image.Image
}

// FrameSequenceDecoder adapts multi-frame GIF, WebP, AVIF, HEIC, or JXL sequences to
// MyGo's ui.VideoDecoder and ui.VideoSeeker with O(1) frame stepping and QuickEdit snapshot support.
type FrameSequenceDecoder struct {
	mu        sync.Mutex
	frames    []image.Image
	durations []time.Duration
	starts    []time.Duration
	total     time.Duration
	cursor    int
	loopCount int // 0 = infinite loop; 1 = play once; >1 = finite loops
}

// SetLoopCount configures the animation loop count (0 = infinite).
func (d *FrameSequenceDecoder) SetLoopCount(n int) *FrameSequenceDecoder {
	if d != nil {
		d.loopCount = n
	}
	return d
}

// LoopCount returns the animation loop count (0 = infinite, 1 = play once).
func (d *FrameSequenceDecoder) LoopCount() int {
	if d == nil {
		return 0
	}
	return d.loopCount
}

// NewFrameSequenceDecoder builds a seekable looping ui.VideoDecoder from decoded frames and second-based delays.
func NewFrameSequenceDecoder(frames []image.Image, delaysSec []float64) *FrameSequenceDecoder {
	durs := make([]time.Duration, len(frames))
	starts := make([]time.Duration, len(frames))
	var total time.Duration
	for i := range frames {
		sec := 0.1
		if i < len(delaysSec) && delaysSec[i] > 0.005 {
			sec = delaysSec[i]
		}
		d := time.Duration(sec * float64(time.Second))
		starts[i] = total
		durs[i] = d
		total += d
	}
	return &FrameSequenceDecoder{
		frames:    frames,
		durations: durs,
		starts:    starts,
		total:     total,
	}
}

func (d *FrameSequenceDecoder) Next() (ui.VideoFrame, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cursor >= len(d.frames) {
		return ui.VideoFrame{}, io.EOF
	}
	idx := d.cursor
	d.cursor++
	return ui.VideoFrame{
		Image:    d.frames[idx],
		Duration: d.durations[idx],
	}, nil
}

func (d *FrameSequenceDecoder) Rewind() error {
	d.mu.Lock()
	d.cursor = 0
	d.mu.Unlock()
	return nil
}

func (d *FrameSequenceDecoder) Duration() time.Duration {
	return d.total
}

// Seek implements ui.VideoSeeker for instantaneous frame stepping and timeline scrubbing.
func (d *FrameSequenceDecoder) Seek(pos time.Duration) (time.Duration, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.frames) == 0 {
		return 0, io.EOF
	}
	idx := d.frameIndexAtLocked(pos)
	d.cursor = idx
	return d.starts[idx], nil
}

func (d *FrameSequenceDecoder) FrameCount() int {
	return len(d.frames)
}

func (d *FrameSequenceDecoder) FrameStartTime(idx int) time.Duration {
	if len(d.starts) == 0 {
		return 0
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= len(d.starts) {
		idx = len(d.starts) - 1
	}
	return d.starts[idx]
}

func (d *FrameSequenceDecoder) FrameIndexAt(pos time.Duration) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.frameIndexAtLocked(pos)
}

func (d *FrameSequenceDecoder) frameIndexAtLocked(pos time.Duration) int {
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

func (d *FrameSequenceDecoder) FrameImageAt(idx int) image.Image {
	if len(d.frames) == 0 {
		return nil
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= len(d.frames) {
		idx = len(d.frames) - 1
	}
	return d.frames[idx]
}

// WrapStreamAnimDecoder pre-indexes a streaming ui.VideoDecoder (such as APNG or giant GIF)
// into a FrameSequenceDecoder when it fits within budget, or wraps it cleanly for playback.
func WrapStreamAnimDecoder(dec ui.VideoDecoder, maxFrames int, loopCount ...int) ui.VideoDecoder {
	if dec == nil {
		return nil
	}
	lc := 0
	if len(loopCount) > 0 && loopCount[0] > 0 {
		lc = loopCount[0]
	}
	if _, ok := dec.(AnimInspector); ok {
		return dec
	}
	if maxFrames < 2 {
		maxFrames = 120
	}
	frames := make([]image.Image, 0, min(maxFrames, 64))
	delays := make([]float64, 0, min(maxFrames, 64))
	for len(frames) < maxFrames {
		fr, err := dec.Next()
		if err != nil {
			if err == io.EOF && len(frames) > 0 {
				return NewFrameSequenceDecoder(frames, delays).SetLoopCount(lc)
			}
			break
		}
		if fr.Image != nil {
			// Clone RGBA frame because streaming decoders often reuse their backing canvas buffer!
			frames = append(frames, cloneRGBAImage(fr.Image))
			delays = append(delays, fr.Duration.Seconds())
		}
	}
	_ = dec.Rewind()
	if len(frames) > 1 {
		// Exceeded budget: keep streaming decoder wrapped with reusable snapshot buffer (zero per-frame GC churn).
		return &trackingAnimDecoder{inner: dec, first: frames[0], loopCount: lc}
	}
	if len(frames) == 1 {
		return NewFrameSequenceDecoder(frames, delays).SetLoopCount(lc)
	}
	return dec
}

func cloneRGBAImage(src image.Image) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	copyIntoRGBA(dst, src)
	return dst
}

func copyIntoRGBA(dst *image.RGBA, src image.Image) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if r, ok := src.(*image.RGBA); ok {
		for y := 0; y < h; y++ {
			srcOff := (b.Min.Y+y-r.Rect.Min.Y)*r.Stride + (b.Min.X-r.Rect.Min.X)*4
			copy(dst.Pix[y*dst.Stride:y*dst.Stride+w*4], r.Pix[srcOff:srcOff+w*4])
		}
		return
	}
	tmp := orientToRGBA(src, 1)
	copy(dst.Pix, tmp.Pix)
}

type trackingAnimDecoder struct {
	mu        sync.Mutex
	inner     ui.VideoDecoder
	first     image.Image
	snapBuf   *image.RGBA
	hasSnap   bool
	loopCount int
}

func (t *trackingAnimDecoder) Next() (ui.VideoFrame, error) {
	fr, err := t.inner.Next()
	if err == nil && fr.Image != nil {
		b := fr.Image.Bounds()
		w, h := b.Dx(), b.Dy()
		if w > 0 && h > 0 {
			t.mu.Lock()
			if t.snapBuf == nil || t.snapBuf.Rect.Dx() != w || t.snapBuf.Rect.Dy() != h {
				t.snapBuf = image.NewRGBA(image.Rect(0, 0, w, h))
			}
			copyIntoRGBA(t.snapBuf, fr.Image)
			t.hasSnap = true
			t.mu.Unlock()
		}
	}
	return fr, err
}

func (t *trackingAnimDecoder) Rewind() error {
	return t.inner.Rewind()
}

func (t *trackingAnimDecoder) LoopCount() int {
	return t.loopCount
}

func (t *trackingAnimDecoder) Duration() time.Duration {
	if d, ok := t.inner.(interface{ Duration() time.Duration }); ok {
		return d.Duration()
	}
	return 0
}

func (t *trackingAnimDecoder) CurrentSnapshot() image.Image {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.hasSnap && t.snapBuf != nil {
		return cloneRGBAImage(t.snapBuf)
	}
	return t.first
}

// parseGIFLoopCount inspects GIF NETSCAPE2.0/ANIMEXTS1.0 extension blocks:
// returns 0 for infinite loop, 1 for play-once (no loop extension), or N+1 for finite repeats.
func parseGIFLoopCount(data []byte) int {
	// Look for Application Extension: 21 FF 0B "NETSCAPE2.0" 03 01 <lo> <hi> 00
	for _, sig := range [][]byte{[]byte("NETSCAPE2.0"), []byte("ANIMEXTS1.0")} {
		idx := 0
		for idx < len(data) {
			pos := bytesIndex(data[idx:], sig)
			if pos < 0 {
				break
			}
			p := idx + pos + len(sig)
			if p+4 <= len(data) && data[p] == 0x03 && data[p+1] == 0x01 {
				rep := int(data[p+2]) | int(data[p+3])<<8
				if rep == 0 {
					return 0 // infinite
				}
				return rep + 1
			}
			idx = p
		}
	}
	return 1 // GIF without NETSCAPE2.0 plays once per GIF89a spec
}

// parseAPNGLoopCount reads num_plays from the PNG acTL chunk (0 = infinite, >0 = exact play count).
func parseAPNGLoopCount(data []byte) int {
	if len(data) < 33 {
		return 0
	}
	i := 8
	for i+12 <= len(data) {
		sz := int(uint32(data[i])<<24 | uint32(data[i+1])<<16 | uint32(data[i+2])<<8 | uint32(data[i+3]))
		typ := string(data[i+4 : i+8])
		if typ == "IDAT" || typ == "IEND" {
			return 0
		}
		if typ == "acTL" && sz >= 8 && i+16 <= len(data) {
			return int(uint32(data[i+12])<<24 | uint32(data[i+13])<<16 | uint32(data[i+14])<<8 | uint32(data[i+15]))
		}
		next := i + 12 + sz
		if next <= i || next > len(data) {
			return 0
		}
		i = next
	}
	return 0
}

func bytesIndex(haystack, needle []byte) int {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return -1
	}
	for i := 0; i <= len(haystack)-len(needle); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}
