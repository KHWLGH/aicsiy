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
func WrapStreamAnimDecoder(dec ui.VideoDecoder, maxFrames int) ui.VideoDecoder {
	if dec == nil {
		return nil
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
				return NewFrameSequenceDecoder(frames, delays)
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
		// Exceeded budget: keep streaming decoder wrapped with snapshot tracking.
		return &trackingAnimDecoder{inner: dec, first: frames[0]}
	}
	if len(frames) == 1 {
		return NewFrameSequenceDecoder(frames, delays)
	}
	return dec
}

func cloneRGBAImage(src image.Image) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if r, ok := src.(*image.RGBA); ok {
		for y := 0; y < h; y++ {
			srcOff := (b.Min.Y+y-r.Rect.Min.Y)*r.Stride + (b.Min.X-r.Rect.Min.X)*4
			copy(dst.Pix[y*dst.Stride:y*dst.Stride+w*4], r.Pix[srcOff:srcOff+w*4])
		}
		return dst
	}
	return orientToRGBA(src, 1)
}

type trackingAnimDecoder struct {
	mu    sync.Mutex
	inner ui.VideoDecoder
	first image.Image
	last  image.Image
}

func (t *trackingAnimDecoder) Next() (ui.VideoFrame, error) {
	fr, err := t.inner.Next()
	if err == nil && fr.Image != nil {
		t.mu.Lock()
		t.last = cloneRGBAImage(fr.Image)
		t.mu.Unlock()
	}
	return fr, err
}

func (t *trackingAnimDecoder) Rewind() error {
	return t.inner.Rewind()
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
	if t.last != nil {
		return t.last
	}
	return t.first
}
