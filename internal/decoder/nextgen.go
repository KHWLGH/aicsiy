package decoder

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/draw"
	"math"

	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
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

func decodeAVIF(ctx context.Context, path string, data []byte) (*Asset, error) {
	opts := avif.Options{AutoRotate: true}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Fast single-decode path for Gain-Map HDR AVIF (avoids decoding the AV1 base image twice
	// and moves ISO 21496-1 gain map reconstruction into the 120Hz GPU shader).
	if bytes.Contains(data, []byte("tmap")) {
		baseImg, gm, err := avif.DecodeGainMap(bytes.NewReader(data), opts)
		if err == nil && baseImg != nil {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			basePrim := radiance.ExtractISOBMFFPrimaries(data)
			if basePrim == 0 {
				basePrim = 1
			}
			if spec := buildGainMapSpec(gm, basePrim); spec != nil {
				asset := AssetFromImage(path, FormatAVIF, "AVIF", int64(len(data)), baseImg)
				asset.GainMap = spec
				asset.EnsureGainMapBitmap()
				return asset, nil
			}
			return assetFromImageColorManaged(path, FormatAVIF, "AVIF", int64(len(data)), baseImg, data, nil, basePrim, 13), nil
		}
	}

	// Animated AVIF container ("avis" / "moov")
	if bytes.Contains(data, []byte("avis")) || bytes.Contains(data, []byte("moov")) {
		cfg, _ := avif.DecodeConfig(bytes.NewReader(data))
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		opts.MaxFrames = frameBudget(cfg)
		if seq, err := avif.DecodeAll(bytes.NewReader(data), opts); err == nil && len(seq.Image) > 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if len(seq.Image) == 1 {
				return assetFromCICPColorManaged(path, FormatAVIF, "AVIF", int64(len(data)), seq.Image[0], data, nil, seq.Color.Primaries, seq.Color.Transfer), nil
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
	}

	img, ci, err := avif.DecodeColor(bytes.NewReader(data), opts)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return assetFromCICPColorManaged(path, FormatAVIF, "AVIF", int64(len(data)), img, data, nil, ci.Primaries, ci.Transfer), nil
}

func decodeAVIFSource(_ context.Context, _ string, data []byte) (image.Image, error) {
	opts := avif.Options{AutoRotate: true}
	if bytes.Contains(data, []byte("tmap")) {
		baseImg, gm, err := avif.DecodeGainMap(bytes.NewReader(data), opts)
		if err == nil && baseImg != nil && gm != nil && gm.AlternateHDRHeadroom.D != 0 {
			head := gm.AlternateHDRHeadroom.Float()
			if head > 0 && !math.IsInf(head, 0) {
				b := baseImg.Bounds()
				base64 := image.NewNRGBA64(b)
				draw.Draw(base64, b, baseImg, b.Min, draw.Src)
				out := avif.ColorInfo{Primaries: 9, Transfer: 16, FullRange: true}
				basePrim := radiance.ExtractISOBMFFPrimaries(data)
				if basePrim == 0 {
					basePrim = 1
				}
				baseCI := avif.ColorInfo{Primaries: basePrim, Transfer: 13, FullRange: true}
				if mapped, err := avif.ApplyGainMap(base64, baseCI, gm, head, out); err == nil {
					return radiance.FromCICP(mapped, 9, 16), nil
				}
			}
		}
		if err == nil && baseImg != nil {
			return baseImg, nil
		}
	}
	img, ci, err := avif.DecodeColor(bytes.NewReader(data), opts)
	if err != nil {
		return nil, err
	}
	return radiance.FromCICP(img, ci.Primaries, ci.Transfer), nil
}

func buildGainMapSpec(gm *avif.GainMap, basePrimaries uint16) *GainMapSpec {
	if gm == nil || gm.Image == nil || gm.AlternateHDRHeadroom.D == 0 {
		return nil
	}
	head := gm.AlternateHDRHeadroom.Float()
	if !(head > 0) || math.IsInf(head, 0) {
		return nil
	}
	mathPrim := basePrimaries
	if !gm.UseBaseColorSpace && gm.Alt.Primaries != 0 && gm.Alt.Primaries != 2 {
		mathPrim = gm.Alt.Primaries
	}
	spec := &GainMapSpec{
		Image:         gm.Image,
		Headroom:      float32(head),
		BasePrimaries: basePrimaries,
		MathPrimaries: mathPrim,
	}
	for c := 0; c < 3; c++ {
		g := gm.Gamma[c].Float()
		if g <= 0 {
			return nil
		}
		spec.GammaInv[c] = float32(1.0 / g)
		spec.Min[c] = float32(gm.Min[c].Float())
		spec.Max[c] = float32(gm.Max[c].Float())
		spec.BaseOffset[c] = float32(gm.BaseOffset[c].Float())
		spec.AltOffset[c] = float32(gm.AlternateOffset[c].Float())
	}
	return spec
}

func decodeHEIC(ctx context.Context, path string, data []byte) (*Asset, error) {
	opts := heic.Options{AutoRotate: true}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if bytes.Contains(data, []byte("hevc")) && bytes.Contains(data, []byte("moov")) {
		cfg, _ := heic.DecodeConfig(bytes.NewReader(data))
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		opts.MaxFrames = frameBudget(cfg)
		if seq, err := heic.DecodeAll(bytes.NewReader(data), opts); err == nil && len(seq.Image) > 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if len(seq.Image) == 1 {
				return assetFromCICPColorManaged(path, FormatHEIC, "HEIC", int64(len(data)), seq.Image[0], data, nil, seq.Color.Primaries, seq.Color.Transfer), nil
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
	}
	// Fast Windows native hardware/SIMD WIC path for single-frame 8-bit SDR HEIC/HEIF
	// (when Windows HEIF Image Extensions are installed; HDR PQ/HLG, >8-bit & sequences stay on pure-Go h265).
	if nativeRGBA, hasAlpha, channels, origW, origH := decodeFastNativeRGBACapped(data, FormatHEIC); nativeRGBA != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var colorProf string
		if icc := radiance.ExtractICC(data); len(icc) > 0 {
			colorProf = radiance.ApplyICCBytes(nativeRGBA, icc)
		} else if prim := radiance.ExtractISOBMFFPrimaries(data); prim == 12 || prim == 9 {
			colorProf, _ = radiance.ApplySDRCICP(nativeRGBA, prim, 13)
		} else {
			colorProf = radiance.ApplyICCBytes(nativeRGBA, nil)
		}
		overview, fullRaster, w, h, oversized := attachTiledDisplayRGBA(nativeRGBA, origW, origH)
		bmp := ui.NewBitmap(overview)
		asset := &Asset{
			Path:         path,
			Format:       FormatHEIC,
			FormatLabel:  "HEIC",
			FileSize:     int64(len(data)),
			Width:        w,
			Height:       h,
			OrigWidth:    origW,
			OrigHeight:   origH,
			Oversized:    oversized,
			BitDepth:     8,
			HasAlpha:     hasAlpha,
			Channels:     channels,
			ColorProfile: colorProf,
			Bitmap:       bmp,
			base:         overview,
			fullRaster:   fullRaster,
		}
		if oversized && fullRaster == nil {
			bw, bh := bmp.Size()
			asset.Warnings = append(asset.Warnings, fmt.Sprintf("GPU %dx%d", bw, bh))
		}
		previewSrc := asset.PrepareDisplayLevels()
		asset.Preview = MakePreview(previewSrc, PreviewMaxSide)
		asset.Thumb = MakePreview(asset.Preview, 128)
		return asset, nil
	}
	img, ci, err := heic.DecodeColor(bytes.NewReader(data), opts)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return assetFromCICPColorManaged(path, FormatHEIC, "HEIC", int64(len(data)), img, data, nil, ci.Primaries, ci.Transfer), nil
}

func decodeHEICSource(_ context.Context, _ string, data []byte) (image.Image, error) {
	if img := decodeFastNativeNRGBA(data, FormatHEIC); img != nil {
		return img, nil // The Windows HEIF codec applies the container orientation.
	}
	img, ci, err := heic.DecodeColor(bytes.NewReader(data), heic.Options{AutoRotate: true})
	if err != nil {
		return nil, err
	}
	return radiance.FromCICP(img, ci.Primaries, ci.Transfer), nil
}

func decodeJXL(ctx context.Context, path string, data []byte) (*Asset, error) {
	cfg, _ := jxl.DecodeConfig(bytes.NewReader(data))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	opts := jxl.Options{MaxFrames: max(frameBudget(cfg), 2)}
	if seq, err := jxl.DecodeAll(bytes.NewReader(data), opts); err == nil && len(seq.Image) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(seq.Image) == 1 {
			return assetFromCICPColorManaged(path, FormatJXL, "JPEG XL", int64(len(data)), seq.Image[0], data, seq.Color.ICCP, seq.Color.Primaries, seq.Color.Transfer), nil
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
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	img, ci, err := jxl.DecodeColor(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return assetFromCICPColorManaged(path, FormatJXL, "JPEG XL", int64(len(data)), img, data, ci.ICCP, ci.Primaries, ci.Transfer), nil
}

func decodeJXLSource(_ context.Context, _ string, data []byte) (image.Image, error) {
	img, ci, err := jxl.DecodeColor(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return radiance.FromCICP(img, ci.Primaries, ci.Transfer), nil
}

// decodeNextGenThumbSource decodes a single frame without running full-image HDR float or gain-map math.
func decodeNextGenThumbSource(format Format, data []byte) (image.Image, uint16, uint16, error) {
	switch format {
	case FormatAVIF:
		img, ci, err := avif.DecodeColor(bytes.NewReader(data), avif.Options{AutoRotate: true})
		return img, ci.Primaries, ci.Transfer, err
	case FormatHEIC:
		img, ci, err := heic.DecodeColor(bytes.NewReader(data), heic.Options{AutoRotate: true})
		return img, ci.Primaries, ci.Transfer, err
	case FormatJXL:
		img, ci, err := jxl.DecodeColor(bytes.NewReader(data))
		return img, ci.Primaries, ci.Transfer, err
	default:
		img, _, err := image.Decode(bytes.NewReader(data))
		return img, 0, 0, err
	}
}

func frameBudget(cfg image.Config) int {
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return 1
	}
	return int(max(1, min(1024, (128<<20)/int64(cfg.Width)/int64(cfg.Height)/8)))
}
