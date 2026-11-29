package decoder

import (
	"image"
	"io"
	"time"

	"github.com/egoist/mygo/ui"
)

// FrameSequenceDecoder adapts multi-frame AVIF, HEIC, or JXL sequences to MyGo's ui.VideoDecoder.
type FrameSequenceDecoder struct {
	frames    []image.Image
	durations []time.Duration
	total     time.Duration
	cursor    int
}

// NewFrameSequenceDecoder builds a looping ui.VideoDecoder from decoded frames and second-based delays.
func NewFrameSequenceDecoder(frames []image.Image, delaysSec []float64) *FrameSequenceDecoder {
	durs := make([]time.Duration, len(frames))
	var total time.Duration
	for i := range frames {
		sec := 0.1
		if i < len(delaysSec) && delaysSec[i] > 0.005 {
			sec = delaysSec[i]
		}
		d := time.Duration(sec * float64(time.Second))
		durs[i] = d
		total += d
	}
	return &FrameSequenceDecoder{
		frames:    frames,
		durations: durs,
		total:     total,
	}
}

func (d *FrameSequenceDecoder) Next() (ui.VideoFrame, error) {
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
	d.cursor = 0
	return nil
}

func (d *FrameSequenceDecoder) Duration() time.Duration {
	return d.total
}
