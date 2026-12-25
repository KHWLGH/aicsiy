package decoder

import (
	"bytes"
	"context"
	"encoding/binary"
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
	opts := avif.Options{AutoRotate: true, FrameSizeLimit: maxDecodePixels}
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
				// Preserve embedded ICC / Display P3 color management on the SDR base image so
				// SDR monitors render accurate P3 colors instead of washed-out untagged RGB.
				asset := assetFromOwnedImageColorManaged(path, FormatAVIF, "AVIF", int64(len(data)), baseImg, data, nil, basePrim, 13)
				if radiance.ColorManagementEnabled() && radiance.EffectiveDisplayICCProfile() == nil && asset.ColorProfile != "" && basePrim != 1 {
					// Base pixels have been transformed into sRGB/scRGB; update BasePrimaries so
					// the HDR shader never double-applies P3/BT.2020 -> sRGB gamut conversion.
					spec.BasePrimaries = 1
				}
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
			colorProf := applyAnimFramesColorManagement(seq.Image, data, nil, seq.Color.Primaries, seq.Color.Transfer)
			loopCnt := 0
			if seq.LoopCount < 0 {
				loopCnt = 1
			} else if seq.LoopCount > 0 {
				loopCnt = seq.LoopCount + 1
			}
			return &Asset{
				Path:         path,
				Format:       FormatAVIF,
				FormatLabel:  "AVIF (Anim)",
				FileSize:     int64(len(data)),
				Width:        b.Dx(),
				Height:       b.Dy(),
				BitDepth:     bitDepth,
				HasAlpha:     hasAlpha,
				Channels:     channels,
				ColorProfile: colorProf,
				AnimDecoder:  NewFrameSequenceDecoder(seq.Image, seq.Delay).SetLoopCount(loopCnt),
				Thumb:        MakeThumbnail(seq.Image[0], 128),
				Preview:      MakePreview(seq.Image[0], PreviewMaxSide),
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
	opts := avif.Options{AutoRotate: true, FrameSizeLimit: maxDecodePixels}
	if bytes.Contains(data, []byte("tmap")) {
		baseImg, gm, err := avif.DecodeGainMap(bytes.NewReader(data), opts)
		if err == nil && baseImg != nil && gm != nil {
			var baseHead, altHead float64
			if gm.BaseHDRHeadroom.D != 0 {
				baseHead = gm.BaseHDRHeadroom.Float()
			}
			if gm.AlternateHDRHeadroom.D != 0 {
				altHead = gm.AlternateHDRHeadroom.Float()
			}
			targetHead := max(baseHead, altHead)
			if targetHead > 0 && !math.IsInf(targetHead, 0) && math.Abs(altHead-baseHead) > 1e-4 {
				b := baseImg.Bounds()
				base64 := image.NewNRGBA64(b)
				draw.Draw(base64, b, baseImg, b.Min, draw.Src)
				out := avif.ColorInfo{Primaries: 9, Transfer: 16, FullRange: true}
				basePrim := radiance.ExtractISOBMFFPrimaries(data)
				if basePrim == 0 {
					basePrim = 1
				}
				baseCI := avif.ColorInfo{Primaries: basePrim, Transfer: 13, FullRange: true}
				if mapped, err := avif.ApplyGainMap(base64, baseCI, gm, targetHead, out); err == nil {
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
	if gm == nil || gm.Image == nil {
		return nil
	}
	var baseHead, altHead float64
	if gm.BaseHDRHeadroom.D != 0 {
		baseHead = gm.BaseHDRHeadroom.Float()
	}
	if gm.AlternateHDRHeadroom.D != 0 {
		altHead = gm.AlternateHDRHeadroom.Float()
	}
	if math.IsNaN(baseHead) || math.IsInf(baseHead, 0) || math.IsNaN(altHead) || math.IsInf(altHead, 0) {
		return nil
	}
	// Accept both SDR-base + HDR-alternate (altHead > baseHead) and HDR-base + SDR-alternate (baseHead > altHead).
	if math.Abs(altHead-baseHead) < 1e-4 {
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
		BaseHeadroom:  float32(baseHead),
		AltHeadroom:   float32(altHead),
		BaseIsHDR:     baseHead > altHead,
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
	opts := heic.Options{AutoRotate: true, FrameSizeLimit: maxDecodePixels}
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
			colorProf := applyAnimFramesColorManagement(seq.Image, data, nil, seq.Color.Primaries, seq.Color.Transfer)
			loopCnt := 0
			if seq.LoopCount < 0 {
				loopCnt = 1
			} else if seq.LoopCount > 0 {
				loopCnt = seq.LoopCount + 1
			}
			return &Asset{
				Path:         path,
				Format:       FormatHEIC,
				FormatLabel:  "HEIC (Seq)",
				FileSize:     int64(len(data)),
				Width:        b.Dx(),
				Height:       b.Dy(),
				BitDepth:     bitDepth,
				HasAlpha:     hasAlpha,
				Channels:     channels,
				ColorProfile: colorProf,
				AnimDecoder:  NewFrameSequenceDecoder(seq.Image, seq.Delay).SetLoopCount(loopCnt),
				Thumb:        MakeThumbnail(seq.Image[0], 128),
				Preview:      MakePreview(seq.Image[0], PreviewMaxSide),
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
	asset := assetFromCICPColorManaged(path, FormatHEIC, "HEIC", int64(len(data)), img, data, nil, ci.Primaries, ci.Transfer)
	if asset.CICPTransfer == 0 && isAppleHDRHEICCandidate(data) {
		basePrim := ci.Primaries
		if basePrim == 0 || basePrim == 2 {
			basePrim = radiance.ExtractISOBMFFPrimaries(data)
		}
		if basePrim == 0 {
			basePrim = 12
		}
		if spec, ok := extractAppleHDRHEIC(ctx, data, basePrim); ok && spec != nil {
			if radiance.ColorManagementEnabled() && radiance.EffectiveDisplayICCProfile() == nil && asset.ColorProfile != "" && basePrim != 1 {
				spec.BasePrimaries = 1
			}
			asset.GainMap = spec
			asset.EnsureGainMapBitmap()
		}
	}
	return asset, nil
}

func decodeHEICSource(_ context.Context, _ string, data []byte) (image.Image, error) {
	if img := decodeFastNativeNRGBA(data, FormatHEIC); img != nil {
		return img, nil // The Windows HEIF codec applies the container orientation.
	}
	img, ci, err := heic.DecodeColor(bytes.NewReader(data), heic.Options{AutoRotate: true, FrameSizeLimit: maxDecodePixels})
	if err != nil {
		return nil, err
	}
	return radiance.FromCICP(img, ci.Primaries, ci.Transfer), nil
}

// isJXLStaticDefaultHeader peeks into a bare JPEG XL codestream (0xFF 0x0A) or ISOBMFF JXL container
// (jxlc / first jxlp) and parses the SizeHeader + ImageMetadata animation flag in O(1) bytes.
// Returns true ONLY when the header proves the codestream is non-animated (have_animation == 0),
// allowing still JXL images to bypass jxl.DecodeAll's multi-frame setup.
func isJXLStaticDefaultHeader(data []byte) bool {
	cs := extractJXLCodestreamPrefix(data)
	if len(cs) < 4 || cs[0] != 0xFF || cs[1] != 0x0A {
		return false
	}
	br := jxlBitReader{b: cs[2:]}
	if !br.skipSizeHeader() {
		return false
	}
	allDefault, ok := br.readBits(1)
	if !ok {
		return false
	}
	if allDefault == 1 {
		return true
	}
	extraFields, ok := br.readBits(1)
	if !ok {
		return false
	}
	if extraFields == 0 {
		return true
	}
	// orientation_minus_1 (3 bits)
	if _, ok := br.readBits(3); !ok {
		return false
	}
	// have_intrinsic_size (1 bit)
	haveIntrinsic, ok := br.readBits(1)
	if !ok {
		return false
	}
	if haveIntrinsic == 1 && !br.skipSizeHeader() {
		return false
	}
	// have_preview (1 bit): bail conservatively if a preview header is present
	havePreview, ok := br.readBits(1)
	if !ok || havePreview == 1 {
		return false
	}
	// have_animation (1 bit)
	haveAnim, ok := br.readBits(1)
	return ok && haveAnim == 0
}

func extractJXLCodestreamPrefix(data []byte) []byte {
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0x0A {
		return data
	}
	// ISOBMFF JXL container starts with 00 00 00 0C 'J' 'X' 'L' ' ' 0D 0A 87 0A
	if len(data) < 12 || !bytes.Equal(data[4:8], []byte("JXL ")) {
		return nil
	}
	pos := 0
	for pos+8 <= len(data) {
		sz := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		typ := string(data[pos+4 : pos+8])
		hdr := 8
		if sz == 1 {
			if pos+16 > len(data) {
				return nil
			}
			sz64 := binary.BigEndian.Uint64(data[pos+8 : pos+16])
			if sz64 > uint64(len(data)-pos) {
				return nil
			}
			sz = int(sz64)
			hdr = 16
		} else if sz == 0 {
			sz = len(data) - pos
		}
		if sz < hdr || pos+sz > len(data) {
			return nil
		}
		payload := data[pos+hdr : pos+sz]
		switch typ {
		case "jxlc":
			return payload
		case "jxlp":
			if len(payload) > 4 {
				// First partial codestream box (index & 0x7FFFFFFF == 0) starts with the header.
				idx := binary.BigEndian.Uint32(payload[0:4]) & 0x7FFFFFFF
				if idx == 0 {
					return payload[4:]
				}
			}
		}
		pos += sz
	}
	return nil
}

type jxlBitReader struct {
	b   []byte
	pos int // bit offset
}

func (r *jxlBitReader) readBits(n int) (uint32, bool) {
	if n < 0 || n > 32 || r.pos+n > len(r.b)*8 {
		return 0, false
	}
	var v uint32
	for i := 0; i < n; i++ {
		bp := r.pos + i
		if (r.b[bp>>3]>>(bp&7))&1 != 0 {
			v |= 1 << uint(i)
		}
	}
	r.pos += n
	return v, true
}

func (r *jxlBitReader) skipU32(b0, b1, b2, b3 int) bool {
	sel, ok := r.readBits(2)
	if !ok {
		return false
	}
	bits := [4]int{b0, b1, b2, b3}[sel]
	_, ok = r.readBits(bits)
	return ok
}

func (r *jxlBitReader) skipSizeHeader() bool {
	div8, ok := r.readBits(1)
	if !ok {
		return false
	}
	if div8 == 1 {
		if _, ok := r.readBits(5); !ok {
			return false
		}
	} else {
		if !r.skipU32(9, 13, 18, 30) {
			return false
		}
	}
	ratio, ok := r.readBits(3)
	if !ok {
		return false
	}
	if ratio == 0 {
		if div8 == 1 {
			if _, ok := r.readBits(5); !ok {
				return false
			}
		} else {
			if !r.skipU32(9, 13, 18, 30) {
				return false
			}
		}
	}
	return true
}

func decodeJXL(ctx context.Context, path string, data []byte) (*Asset, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !isJXLStaticDefaultHeader(data) {
		cfg, _ := jxl.DecodeConfig(bytes.NewReader(data))
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		opts := jxl.Options{MaxFrames: max(frameBudget(cfg), 2), FrameSizeLimit: maxDecodePixels}
		if seq, err := jxl.DecodeAll(bytes.NewReader(data), opts); err == nil && len(seq.Image) > 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if len(seq.Image) == 1 {
				return assetFromCICPColorManaged(path, FormatJXL, "JPEG XL", int64(len(data)), seq.Image[0], data, seq.Color.ICCP, seq.Color.Primaries, seq.Color.Transfer), nil
			}
			b := seq.Image[0].Bounds()
			bitDepth, hasAlpha, channels := inspectImageChannels(seq.Image[0], FormatJXL)
			colorProf := applyAnimFramesColorManagement(seq.Image, data, seq.Color.ICCP, seq.Color.Primaries, seq.Color.Transfer)
			return &Asset{
				Path:         path,
				Format:       FormatJXL,
				FormatLabel:  "JXL (Anim)",
				FileSize:     int64(len(data)),
				Width:        b.Dx(),
				Height:       b.Dy(),
				BitDepth:     bitDepth,
				HasAlpha:     hasAlpha,
				Channels:     channels,
				ColorProfile: colorProf,
				AnimDecoder:  NewFrameSequenceDecoder(seq.Image, seq.Delay).SetLoopCount(seq.Loops),
				Thumb:        MakeThumbnail(seq.Image[0], 128),
				Preview:      MakePreview(seq.Image[0], PreviewMaxSide),
			}, nil
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	img, ci, err := jxl.DecodeColor(bytes.NewReader(data), jxl.Options{FrameSizeLimit: maxDecodePixels})
	if err != nil {
		return nil, err
	}
	return assetFromCICPColorManaged(path, FormatJXL, "JPEG XL", int64(len(data)), img, data, ci.ICCP, ci.Primaries, ci.Transfer), nil
}

func decodeJXLSource(_ context.Context, _ string, data []byte) (image.Image, error) {
	img, ci, err := jxl.DecodeColor(bytes.NewReader(data), jxl.Options{FrameSizeLimit: maxDecodePixels})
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
		if fl, err := jxl.DecodeFloat(bytes.NewReader(data), jxl.Options{MaxFrames: 1, Threads: threads, FrameSizeLimit: maxDecodePixels}); err == nil && fl != nil && len(fl.Frames) > 0 && fl.Channels >= 1 && fl.Channels <= 4 {
			if fl.Color.Transfer == 16 || fl.Color.Transfer == 18 {
				small16 := downsampleJXLFloatToNRGBA64(fl.Frames[0], fl.Width, fl.Height, fl.Channels, maxSide)
				if small16 != nil {
					return orientToNRGBA(radiance.CICPToSDRRGBA(small16, fl.Color.Primaries, fl.Color.Transfer), 1), fl.Color.Primaries, fl.Color.Transfer, nil
				}
			} else if small := downsampleJXLFloatToNRGBA(fl.Frames[0], fl.Width, fl.Height, fl.Channels, maxSide); small != nil {
				return small, fl.Color.Primaries, fl.Color.Transfer, nil
			}
		}
		img, ci, err := jxl.DecodeColor(bytes.NewReader(data), jxl.Options{Threads: threads, FrameSizeLimit: maxDecodePixels})
		if err != nil {
			return nil, 0, 0, err
		}
		if ci.Transfer == 16 || ci.Transfer == 18 {
			return MakePreview(radiance.CICPToSDRRGBA(MakePreview(img, maxSide), ci.Primaries, ci.Transfer), maxSide), ci.Primaries, ci.Transfer, nil
		}
		return MakePreview(img, maxSide), ci.Primaries, ci.Transfer, nil
	case FormatAVIF:
		img, ci, err := avif.DecodeColor(bytes.NewReader(data), avif.Options{AutoRotate: true, ToYCbCr: true, FrameSizeLimit: maxDecodePixels})
		if err != nil {
			return nil, 0, 0, err
		}
		if ci.Transfer == 16 || ci.Transfer == 18 {
			return MakePreview(radiance.CICPToSDRRGBA(MakePreview(img, maxSide), ci.Primaries, ci.Transfer), maxSide), ci.Primaries, ci.Transfer, nil
		}
		if _, isY := img.(*image.YCbCr); isY && !isSupportedYCbCrMatrix(ci.Matrix) {
			img, ci, err = avif.DecodeColor(bytes.NewReader(data), avif.Options{AutoRotate: true, FrameSizeLimit: maxDecodePixels})
			if err != nil {
				return nil, 0, 0, err
			}
			return MakePreview(img, maxSide), ci.Primaries, ci.Transfer, nil
		}
		if _, isYA := img.(*image.NYCbCrA); isYA && !isSupportedYCbCrMatrix(ci.Matrix) {
			img, ci, err = avif.DecodeColor(bytes.NewReader(data), avif.Options{AutoRotate: true, FrameSizeLimit: maxDecodePixels})
			if err != nil {
				return nil, 0, 0, err
			}
			return MakePreview(img, maxSide), ci.Primaries, ci.Transfer, nil
		}
		return makeYCbCrPreview(img, ci.Matrix, ci.FullRange, maxSide), ci.Primaries, ci.Transfer, nil
	case FormatHEIC:
		img, ci, err := heic.DecodeColor(bytes.NewReader(data), heic.Options{AutoRotate: true, ToYCbCr: true, Threads: threads, FrameSizeLimit: maxDecodePixels})
		if err != nil {
			return nil, 0, 0, err
		}
		if ci.Transfer == 16 || ci.Transfer == 18 {
			return MakePreview(radiance.CICPToSDRRGBA(MakePreview(img, maxSide), ci.Primaries, ci.Transfer), maxSide), ci.Primaries, ci.Transfer, nil
		}
		if _, isY := img.(*image.YCbCr); isY && !isSupportedYCbCrMatrix(ci.Matrix) {
			img, ci, err = heic.DecodeColor(bytes.NewReader(data), heic.Options{AutoRotate: true, Threads: threads, FrameSizeLimit: maxDecodePixels})
			if err != nil {
				return nil, 0, 0, err
			}
			return MakePreview(img, maxSide), ci.Primaries, ci.Transfer, nil
		}
		if _, isYA := img.(*image.NYCbCrA); isYA && !isSupportedYCbCrMatrix(ci.Matrix) {
			img, ci, err = heic.DecodeColor(bytes.NewReader(data), heic.Options{AutoRotate: true, Threads: threads, FrameSizeLimit: maxDecodePixels})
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

func clamp01F32(v float32) float32 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	return v
}

func downsampleJXLFloatToNRGBA(samples []float32, sw, sh, ch, maxSide int) *image.NRGBA {
	if sw <= 0 || sh <= 0 || ch < 1 || ch > 4 || len(samples) < sw*sh*ch {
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
				switch ch {
				case 1:
					var sv float32
					for j := 0; j < k; j++ {
						rb := rows[j]
						for _, coff := range cSlice {
							sv += clamp01F32(samples[rb+coff])
						}
					}
					g := uint8(min(sv*inv+0.5, 255))
					dRow[o+0], dRow[o+1], dRow[o+2], dRow[o+3] = g, g, g, 255
				case 2:
					var sv, sa float32
					for j := 0; j < k; j++ {
						rb := rows[j]
						for _, coff := range cSlice {
							off := rb + coff
							a := clamp01F32(samples[off+1])
							sv += clamp01F32(samples[off]) * a
							sa += a
						}
					}
					if sa <= 1e-6 {
						clear(dRow[o : o+4])
						continue
					}
					g := uint8(min((sv/sa)*255.0+0.5, 255))
					dRow[o+0], dRow[o+1], dRow[o+2], dRow[o+3] = g, g, g, uint8(min(sa*inv+0.5, 255))
				case 3:
					var sr, sg, sb float32
					for j := 0; j < k; j++ {
						rb := rows[j]
						for _, coff := range cSlice {
							off := rb + coff
							sr += clamp01F32(samples[off])
							sg += clamp01F32(samples[off+1])
							sb += clamp01F32(samples[off+2])
						}
					}
					dRow[o+0] = uint8(min(sr*inv+0.5, 255))
					dRow[o+1] = uint8(min(sg*inv+0.5, 255))
					dRow[o+2] = uint8(min(sb*inv+0.5, 255))
					dRow[o+3] = 255
				default: // 4 (RGBA)
					var sr, sg, sb, sa float32
					for j := 0; j < k; j++ {
						rb := rows[j]
						for _, coff := range cSlice {
							off := rb + coff
							a := clamp01F32(samples[off+3])
							sr += clamp01F32(samples[off]) * a
							sg += clamp01F32(samples[off+1]) * a
							sb += clamp01F32(samples[off+2]) * a
							sa += a
						}
					}
					if sa <= 1e-6 {
						clear(dRow[o : o+4])
						continue
					}
					invA := float32(255.0) / sa
					dRow[o+0] = uint8(min(sr*invA+0.5, 255))
					dRow[o+1] = uint8(min(sg*invA+0.5, 255))
					dRow[o+2] = uint8(min(sb*invA+0.5, 255))
					dRow[o+3] = uint8(min(sa*inv+0.5, 255))
				}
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
	if sw <= 0 || sh <= 0 || ch < 1 || ch > 4 || len(samples) < sw*sh*ch {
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
	hasAlpha := ch == 2 || ch == 4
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
				var sr, sg, sb, sa float32
				for j := 0; j < k; j++ {
					rb := rows[j]
					for _, coff := range cSlice {
						off := rb + coff
						r := clamp01F32(samples[off])
						g, b := r, r
						a := float32(1)
						switch ch {
						case 2:
							a = clamp01F32(samples[off+1])
						case 3:
							g, b = clamp01F32(samples[off+1]), clamp01F32(samples[off+2])
						case 4:
							g, b = clamp01F32(samples[off+1]), clamp01F32(samples[off+2])
							a = clamp01F32(samples[off+3])
						}
						if hasAlpha {
							sr += r * a
							sg += g * a
							sb += b * a
							sa += a
						} else {
							sr += r
							sg += g
							sb += b
						}
					}
				}
				var r16, g16, b16, a16 uint16
				if hasAlpha {
					if sa <= 1e-6 {
						clear(dRow[o : o+8])
						continue
					}
					invA := float32(65535.0) / sa
					r16 = uint16(min(sr*invA+0.5, 65535))
					g16 = uint16(min(sg*invA+0.5, 65535))
					b16 = uint16(min(sb*invA+0.5, 65535))
					a16 = uint16(min(sa*inv+0.5, 65535))
				} else {
					r16 = uint16(min(sr*inv+0.5, 65535))
					g16 = uint16(min(sg*inv+0.5, 65535))
					b16 = uint16(min(sb*inv+0.5, 65535))
					a16 = 0xFFFF
				}
				dRow[o+0], dRow[o+1] = uint8(r16>>8), uint8(r16)
				dRow[o+2], dRow[o+3] = uint8(g16>>8), uint8(g16)
				dRow[o+4], dRow[o+5] = uint8(b16>>8), uint8(b16)
				dRow[o+6], dRow[o+7] = uint8(a16>>8), uint8(a16)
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
