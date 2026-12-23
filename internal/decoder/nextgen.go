package decoder

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/draw"
	"math"
	"runtime"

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
			return assetFromOwnedImageColorManaged(path, FormatAVIF, "AVIF", int64(len(data)), baseImg, data, nil, basePrim, 13), nil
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

// decodeNextGenThumb decodes and downsamples a single AVIF/HEIC/JXL thumbnail directly from
// YCbCr (AVIF/HEIC) or native float samples (JXL) without allocating full-resolution NRGBA buffers.
func decodeNextGenThumb(format Format, data []byte, maxSide int) (*image.NRGBA, uint16, uint16, error) {
	threads := min(runtime.GOMAXPROCS(0), 6)
	switch format {
	case FormatJXL:
		if fl, err := jxl.DecodeFloat(bytes.NewReader(data), jxl.Options{MaxFrames: 1, Threads: threads}); err == nil && fl != nil && len(fl.Frames) > 0 && (fl.Channels == 1 || fl.Channels == 3) {
			if fl.Color.Transfer == 16 || fl.Color.Transfer == 18 {
				small16 := downsampleJXLFloatToNRGBA64(fl.Frames[0], fl.Width, fl.Height, fl.Channels, maxSide)
				if small16 != nil {
					return orientToNRGBA(radiance.CICPToSDRRGBA(small16, fl.Color.Primaries, fl.Color.Transfer), 1), fl.Color.Primaries, fl.Color.Transfer, nil
				}
			} else if small := downsampleJXLFloatToNRGBA(fl.Frames[0], fl.Width, fl.Height, fl.Channels, maxSide); small != nil {
				return small, fl.Color.Primaries, fl.Color.Transfer, nil
			}
		}
		img, ci, err := jxl.DecodeColor(bytes.NewReader(data), jxl.Options{Threads: threads})
		if err != nil {
			return nil, 0, 0, err
		}
		if ci.Transfer == 16 || ci.Transfer == 18 {
			return MakePreview(radiance.CICPToSDRRGBA(MakePreview(img, maxSide), ci.Primaries, ci.Transfer), maxSide), ci.Primaries, ci.Transfer, nil
		}
		return MakePreview(img, maxSide), ci.Primaries, ci.Transfer, nil
	case FormatAVIF:
		img, ci, err := avif.DecodeColor(bytes.NewReader(data), avif.Options{AutoRotate: true, ToYCbCr: true})
		if err != nil {
			return nil, 0, 0, err
		}
		if ci.Transfer == 16 || ci.Transfer == 18 {
			return MakePreview(radiance.CICPToSDRRGBA(MakePreview(img, maxSide), ci.Primaries, ci.Transfer), maxSide), ci.Primaries, ci.Transfer, nil
		}
		if _, isY := img.(*image.YCbCr); isY && !isSupportedYCbCrMatrix(ci.Matrix) {
			img, ci, err = avif.DecodeColor(bytes.NewReader(data), avif.Options{AutoRotate: true})
			if err != nil {
				return nil, 0, 0, err
			}
			return MakePreview(img, maxSide), ci.Primaries, ci.Transfer, nil
		}
		if _, isYA := img.(*image.NYCbCrA); isYA && !isSupportedYCbCrMatrix(ci.Matrix) {
			img, ci, err = avif.DecodeColor(bytes.NewReader(data), avif.Options{AutoRotate: true})
			if err != nil {
				return nil, 0, 0, err
			}
			return MakePreview(img, maxSide), ci.Primaries, ci.Transfer, nil
		}
		return makeYCbCrPreview(img, ci.Matrix, ci.FullRange, maxSide), ci.Primaries, ci.Transfer, nil
	case FormatHEIC:
		img, ci, err := heic.DecodeColor(bytes.NewReader(data), heic.Options{AutoRotate: true, ToYCbCr: true, Threads: threads})
		if err != nil {
			return nil, 0, 0, err
		}
		if ci.Transfer == 16 || ci.Transfer == 18 {
			return MakePreview(radiance.CICPToSDRRGBA(MakePreview(img, maxSide), ci.Primaries, ci.Transfer), maxSide), ci.Primaries, ci.Transfer, nil
		}
		if _, isY := img.(*image.YCbCr); isY && !isSupportedYCbCrMatrix(ci.Matrix) {
			img, ci, err = heic.DecodeColor(bytes.NewReader(data), heic.Options{AutoRotate: true, Threads: threads})
			if err != nil {
				return nil, 0, 0, err
			}
			return MakePreview(img, maxSide), ci.Primaries, ci.Transfer, nil
		}
		if _, isYA := img.(*image.NYCbCrA); isYA && !isSupportedYCbCrMatrix(ci.Matrix) {
			img, ci, err = heic.DecodeColor(bytes.NewReader(data), heic.Options{AutoRotate: true, Threads: threads})
			if err != nil {
				return nil, 0, 0, err
			}
			return MakePreview(img, maxSide), ci.Primaries, ci.Transfer, nil
		}
		return makeYCbCrPreview(img, ci.Matrix, ci.FullRange, maxSide), ci.Primaries, ci.Transfer, nil
	default:
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, 0, 0, err
		}
		return MakePreview(img, maxSide), 0, 0, nil
	}
}

func isSupportedYCbCrMatrix(m uint16) bool {
	return m == 1 || m == 2 || m == 5 || m == 6 || m == 9
}

func downsampleJXLFloatToNRGBA(samples []float32, sw, sh, ch, maxSide int) *image.NRGBA {
	if sw <= 0 || sh <= 0 || (ch != 1 && ch != 3) || len(samples) < sw*sh*ch {
		return nil
	}
	dw, dh := sw, sh
	if sw > maxSide || sh > maxSide {
		if sw >= sh {
			dw = maxSide
			dh = max(int(math.Round(float64(sh)*float64(maxSide)/float64(sw))), 1)
		} else {
			dh = maxSide
			dw = max(int(math.Round(float64(sw)*float64(maxSide)/float64(sh))), 1)
		}
	}
	ratio := math.Max(float64(sw)/float64(dw), float64(sh)/float64(dh))
	k := min(max(int(math.Ceil(ratio)), 1), 4)
	fx, fy := float64(sw)/float64(dw), float64(sh)/float64(dh)
	cols := make([]int, dw*k)
	for ox := 0; ox < dw; ox++ {
		for i := 0; i < k; i++ {
			cols[ox*k+i] = min(int((float64(ox)+(float64(i)+0.5)/float64(k))*fx), sw-1) * ch
		}
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	inv := float32(255.0 / float64(k*k))
	process := func(y0, y1 int) {
		var rows [4]int
		for oy := y0; oy < y1; oy++ {
			for j := 0; j < k; j++ {
				rows[j] = min(int((float64(oy)+(float64(j)+0.5)/float64(k))*fy), sh-1) * sw * ch
			}
			dRow := dst.Pix[oy*dst.Stride : oy*dst.Stride+dw*4]
			for ox := 0; ox < dw; ox++ {
				cSlice := cols[ox*k : ox*k+k]
				o := ox * 4
				if ch == 1 {
					var sv float32
					for j := 0; j < k; j++ {
						rb := rows[j]
						for _, coff := range cSlice {
							v := samples[rb+coff]
							if v > 0 {
								if v > 1 {
									v = 1
								}
								sv += v
							}
						}
					}
					g := uint8(min(sv*inv+0.5, 255))
					dRow[o+0], dRow[o+1], dRow[o+2], dRow[o+3] = g, g, g, 255
					continue
				}
				var sr, sg, sb float32
				for j := 0; j < k; j++ {
					rb := rows[j]
					for _, coff := range cSlice {
						off := rb + coff
						r, g, b := samples[off], samples[off+1], samples[off+2]
						if r > 0 {
							if r > 1 {
								r = 1
							}
							sr += r
						}
						if g > 0 {
							if g > 1 {
								g = 1
							}
							sg += g
						}
						if b > 0 {
							if b > 1 {
								b = 1
							}
							sb += b
						}
					}
				}
				dRow[o+0] = uint8(min(sr*inv+0.5, 255))
				dRow[o+1] = uint8(min(sg*inv+0.5, 255))
				dRow[o+2] = uint8(min(sb*inv+0.5, 255))
				dRow[o+3] = 255
			}
		}
	}
	if dw*dh >= 32768 {
		runRowsRange(dh, process)
	} else {
		process(0, dh)
	}
	return dst
}

func downsampleJXLFloatToNRGBA64(samples []float32, sw, sh, ch, maxSide int) *image.NRGBA64 {
	if sw <= 0 || sh <= 0 || (ch != 1 && ch != 3) || len(samples) < sw*sh*ch {
		return nil
	}
	dw, dh := sw, sh
	if sw > maxSide || sh > maxSide {
		if sw >= sh {
			dw = maxSide
			dh = max(int(math.Round(float64(sh)*float64(maxSide)/float64(sw))), 1)
		} else {
			dh = maxSide
			dw = max(int(math.Round(float64(sw)*float64(maxSide)/float64(sh))), 1)
		}
	}
	ratio := math.Max(float64(sw)/float64(dw), float64(sh)/float64(dh))
	k := min(max(int(math.Ceil(ratio)), 1), 4)
	fx, fy := float64(sw)/float64(dw), float64(sh)/float64(dh)
	cols := make([]int, dw*k)
	for ox := 0; ox < dw; ox++ {
		for i := 0; i < k; i++ {
			cols[ox*k+i] = min(int((float64(ox)+(float64(i)+0.5)/float64(k))*fx), sw-1) * ch
		}
	}
	dst := image.NewNRGBA64(image.Rect(0, 0, dw, dh))
	inv := float32(65535.0 / float64(k*k))
	process := func(y0, y1 int) {
		var rows [4]int
		for oy := y0; oy < y1; oy++ {
			for j := 0; j < k; j++ {
				rows[j] = min(int((float64(oy)+(float64(j)+0.5)/float64(k))*fy), sh-1) * sw * ch
			}
			dRow := dst.Pix[oy*dst.Stride : oy*dst.Stride+dw*8]
			for ox := 0; ox < dw; ox++ {
				cSlice := cols[ox*k : ox*k+k]
				o := ox * 8
				var sr, sg, sb float32
				for j := 0; j < k; j++ {
					rb := rows[j]
					for _, coff := range cSlice {
						off := rb + coff
						r := samples[off]
						g, b := r, r
						if ch == 3 {
							g, b = samples[off+1], samples[off+2]
						}
						if r > 0 {
							sr += min(r, 1)
						}
						if g > 0 {
							sg += min(g, 1)
						}
						if b > 0 {
							sb += min(b, 1)
						}
					}
				}
				r16 := uint16(min(sr*inv+0.5, 65535))
				g16 := uint16(min(sg*inv+0.5, 65535))
				b16 := uint16(min(sb*inv+0.5, 65535))
				dRow[o+0], dRow[o+1] = uint8(r16>>8), uint8(r16)
				dRow[o+2], dRow[o+3] = uint8(g16>>8), uint8(g16)
				dRow[o+4], dRow[o+5] = uint8(b16>>8), uint8(b16)
				dRow[o+6], dRow[o+7] = 0xFF, 0xFF
			}
		}
	}
	if dw*dh >= 32768 {
		runRowsRange(dh, process)
	} else {
		process(0, dh)
	}
	return dst
}

func frameBudget(cfg image.Config) int {
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return 1
	}
	return int(max(1, min(1024, (128<<20)/int64(cfg.Width)/int64(cfg.Height)/8)))
}
