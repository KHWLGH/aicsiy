package decoder

import (
	"bytes"
	"context"
	"image"

	"github.com/gen2brain/gav1d/avif"
	"github.com/gen2brain/h265/heic"
	"github.com/gen2brain/jxl"
)

func init() {
	// L2 Pure-Go SIMD Next-Gen Codecs (AVX2 / AVX-512 / NEON, zero WASM, zero CGo)
	Register(FormatAVIF, decodeAVIF, decodeAVIFSource)
	Register(FormatHEIC, decodeHEIC, decodeHEICSource)
	Register(FormatJXL, decodeJXL, decodeJXLSource)
}

func decodeAVIF(_ context.Context, path string, data []byte) (*Asset, error) {
	opts := avif.Options{AutoRotate: true}
	if seq, err := avif.DecodeAll(bytes.NewReader(data), opts); err == nil && len(seq.Image) > 0 {
		if len(seq.Image) == 1 {
			return AssetFromImage(path, FormatAVIF, "AVIF", int64(len(data)), seq.Image[0]), nil
		}
		b := seq.Image[0].Bounds()
		bitDepth, hasAlpha, channels := inspectImageChannels(seq.Image[0], FormatAVIF)
		return &Asset{
			Path:        path,
			Format:      FormatAVIF,
			FormatLabel: "AVIF (Anim)",
			FileSize:    int64(len(data)),
			Width:       b.Dx(),
			Height:      b.Dy(),
			BitDepth:    bitDepth,
			HasAlpha:    hasAlpha,
			Channels:    channels,
			AnimDecoder: NewFrameSequenceDecoder(seq.Image, seq.Delay),
			Thumb:       MakeThumbnail(seq.Image[0], 128),
			Preview:     MakePreview(seq.Image[0], PreviewMaxSide),
		}, nil
	}
	img, err := avif.Decode(bytes.NewReader(data), opts)
	if err != nil {
		return nil, err
	}
	return AssetFromImage(path, FormatAVIF, "AVIF", int64(len(data)), img), nil
}

func decodeAVIFSource(_ context.Context, _ string, data []byte) (image.Image, error) {
	return avif.Decode(bytes.NewReader(data), avif.Options{AutoRotate: true})
}

func decodeHEIC(_ context.Context, path string, data []byte) (*Asset, error) {
	opts := heic.Options{AutoRotate: true}
	if seq, err := heic.DecodeAll(bytes.NewReader(data), opts); err == nil && len(seq.Image) > 0 {
		if len(seq.Image) == 1 {
			return AssetFromImage(path, FormatHEIC, "HEIC", int64(len(data)), seq.Image[0]), nil
		}
		b := seq.Image[0].Bounds()
		bitDepth, hasAlpha, channels := inspectImageChannels(seq.Image[0], FormatHEIC)
		return &Asset{
			Path:        path,
			Format:      FormatHEIC,
			FormatLabel: "HEIC (Seq)",
			FileSize:    int64(len(data)),
			Width:       b.Dx(),
			Height:      b.Dy(),
			BitDepth:    bitDepth,
			HasAlpha:    hasAlpha,
			Channels:    channels,
			AnimDecoder: NewFrameSequenceDecoder(seq.Image, seq.Delay),
			Thumb:       MakeThumbnail(seq.Image[0], 128),
			Preview:     MakePreview(seq.Image[0], PreviewMaxSide),
		}, nil
	}
	img, err := heic.Decode(bytes.NewReader(data), opts)
	if err != nil {
		return nil, err
	}
	return AssetFromImage(path, FormatHEIC, "HEIC", int64(len(data)), img), nil
}

func decodeHEICSource(_ context.Context, _ string, data []byte) (image.Image, error) {
	return heic.Decode(bytes.NewReader(data), heic.Options{AutoRotate: true})
}

func decodeJXL(_ context.Context, path string, data []byte) (*Asset, error) {
	if seq, err := jxl.DecodeAll(bytes.NewReader(data)); err == nil && len(seq.Image) > 0 {
		if len(seq.Image) == 1 {
			return AssetFromImage(path, FormatJXL, "JPEG XL", int64(len(data)), seq.Image[0]), nil
		}
		b := seq.Image[0].Bounds()
		bitDepth, hasAlpha, channels := inspectImageChannels(seq.Image[0], FormatJXL)
		return &Asset{
			Path:        path,
			Format:      FormatJXL,
			FormatLabel: "JXL (Anim)",
			FileSize:    int64(len(data)),
			Width:       b.Dx(),
			Height:      b.Dy(),
			BitDepth:    bitDepth,
			HasAlpha:    hasAlpha,
			Channels:    channels,
			AnimDecoder: NewFrameSequenceDecoder(seq.Image, seq.Delay),
			Thumb:       MakeThumbnail(seq.Image[0], 128),
			Preview:     MakePreview(seq.Image[0], PreviewMaxSide),
		}, nil
	}
	img, err := jxl.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return AssetFromImage(path, FormatJXL, "JPEG XL", int64(len(data)), img), nil
}

func decodeJXLSource(_ context.Context, _ string, data []byte) (image.Image, error) {
	return jxl.Decode(bytes.NewReader(data))
}
