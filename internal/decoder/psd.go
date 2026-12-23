package decoder

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"io"

	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
)

func init() {
	Register(FormatPSD, decodePSD, decodePSDSource)
}

// extractPSDThumbnailJPEG extracts the embedded JPEG preview from Photoshop Image Resource
// ID 1036 (0x040C, kJpegRGB, 28-byte header) without decompressing full merged layers.
func extractPSDThumbnailJPEG(data []byte) ([]byte, bool) {
	if len(data) < 34 || !bytes.Equal(data[:4], []byte("8BPS")) || binary.BigEndian.Uint16(data[4:6]) != 1 {
		return nil, false
	}
	pos := 26
	if pos+4 > len(data) {
		return nil, false
	}
	colorLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
	pos += 4
	if colorLen < 0 || pos+colorLen+4 > len(data) {
		return nil, false
	}
	pos += colorLen
	resLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
	pos += 4
	if resLen <= 0 || pos+resLen > len(data) {
		return nil, false
	}
	end := pos + resLen
	for pos+12 <= end {
		if !bytes.Equal(data[pos:pos+4], []byte("8BIM")) {
			return nil, false
		}
		resID := binary.BigEndian.Uint16(data[pos+4 : pos+6])
		nameLen := int(data[pos+6])
		pos += 7 + nameLen
		// Pascal string length + content is padded to even bytes.
		if (1+nameLen)%2 != 0 {
			pos++
		}
		if pos+4 > end {
			return nil, false
		}
		blockLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		pos += 4
		if blockLen < 0 || pos+blockLen > end {
			return nil, false
		}
		block := data[pos : pos+blockLen]
		pos += blockLen
		if blockLen%2 != 0 {
			pos++
		}
		if resID == 1036 && len(block) > 28 {
			fmtCode := binary.BigEndian.Uint32(block[0:4])
			// Format 1 == kJpegRGB; skip 28-byte Photoshop thumbnail header.
			if fmtCode == 1 {
				jpg := block[28:]
				if len(jpg) >= 4 && jpg[0] == 0xFF && jpg[1] == 0xD8 && jpg[2] == 0xFF {
					return jpg, true
				}
			}
		}
	}
	return nil, false
}

func decodePSD(ctx context.Context, path string, data []byte) (*Asset, error) {
	parsed, err := parsePSDPlanes(ctx, data)
	if err != nil {
		return nil, err
	}
	var colorProf string
	var cmykManaged bool
	rgba, hasAlpha, channels, err := psdPlanesToRGBA(parsed, data, &colorProf, &cmykManaged)
	if err != nil {
		return nil, err
	}
	if !cmykManaged {
		colorProf = radiance.ApplyImageICC(rgba, data)
	}
	origW, origH := rgba.Rect.Dx(), rgba.Rect.Dy()
	overview, fullRaster, w, h, oversized := attachTiledDisplayRGBA(rgba, origW, origH)
	bmp := ui.NewBitmap(overview)
	asset := &Asset{
		Path:         path,
		Format:       FormatPSD,
		FormatLabel:  "PSD",
		FileSize:     int64(len(data)),
		Width:        w,
		Height:       h,
		OrigWidth:    origW,
		OrigHeight:   origH,
		Oversized:    oversized,
		BitDepth:     parsed.depth,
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

func decodePSDSource(ctx context.Context, _ string, data []byte) (image.Image, error) {
	parsed, err := parsePSDPlanes(ctx, data)
	if err != nil {
		return nil, err
	}
	return psdPlanesToSourceImage(parsed, data)
}

// decodePSDRGBA parses an Adobe Photoshop PSD (8BPS v1) file's composite Merged Image Data
// supporting Raw, RLE PackBits, ZIP, and ZIP-with-prediction across RGB, Grayscale, Indexed, and CMYK (8/16-bit).
func decodePSDRGBA(ctx context.Context, data []byte) (*image.RGBA, int, bool, int, error) {
	parsed, err := parsePSDPlanes(ctx, data)
	if err != nil {
		return nil, 0, false, 0, err
	}
	rgba, hasAlpha, outCh, err := psdPlanesToRGBA(parsed, data, nil, nil)
	if err != nil {
		return nil, 0, false, 0, err
	}
	return rgba, parsed.depth, hasAlpha, outCh, nil
}

type psdDecoded struct {
	width, height         int
	depth                 int
	colorMode             int
	useCh                 int
	bytesPerSample        int
	mergedHasTransparency bool
	isWhiteMatted         bool
	palette               []byte
	planes                [][]byte
}

func (p *psdDecoded) sample8(ch, idx int) uint8 {
	pl := p.planes[ch]
	if p.bytesPerSample == 2 {
		v16 := uint32(pl[idx*2])<<8 | uint32(pl[idx*2+1])
		return uint8((v16 + 128) / 257)
	}
	return pl[idx]
}

func (p *psdDecoded) sample16(ch, idx int) uint32 {
	pl := p.planes[ch]
	if p.bytesPerSample == 2 {
		return uint32(pl[idx*2])<<8 | uint32(pl[idx*2+1])
	}
	return uint32(pl[idx]) * 257
}

// psdUnmattePremul8 converts a PSD merged composite sample into premultiplied 8-bit RGB.
// Per Adobe PSD spec, when layerCount < 0 (whiteMatted), merged RGB is pre-composited over white:
// stored = premul + (255 - a), so premul = clamp(stored - (255 - a), 0, a).
func psdUnmattePremul8(stored, a uint8, whiteMatted bool) uint8 {
	if a == 255 {
		return stored
	}
	if a == 0 {
		return 0
	}
	if whiteMatted {
		v := int(stored) - (255 - int(a))
		if v <= 0 {
			return 0
		}
		if v >= int(a) {
			return a
		}
		return uint8(v)
	}
	return uint8((uint32(stored)*uint32(a) + 127) / 255)
}

func psdUnmatteStraight8(stored, a uint8, whiteMatted bool) uint8 {
	if a == 255 {
		return stored
	}
	if a == 0 {
		return 0
	}
	if whiteMatted {
		pm := int(stored) - (255 - int(a))
		if pm <= 0 {
			return 0
		}
		if pm >= int(a) {
			return 255
		}
		return uint8((uint32(pm)*255 + uint32(a)/2) / uint32(a))
	}
	return stored
}

func psdUnmattePremul16(stored, a uint32, whiteMatted bool) uint32 {
	if a == 65535 {
		return stored
	}
	if a == 0 {
		return 0
	}
	if whiteMatted {
		v := int(stored) - (65535 - int(a))
		if v <= 0 {
			return 0
		}
		if v >= int(a) {
			return a
		}
		return uint32(v)
	}
	return (stored*a + 32767) / 65535
}

func psdUnmatteStraight16(stored, a uint32, whiteMatted bool) uint16 {
	if a == 65535 {
		return uint16(stored)
	}
	if a == 0 {
		return 0
	}
	if whiteMatted {
		pm := int(stored) - (65535 - int(a))
		if pm <= 0 {
			return 0
		}
		if pm >= int(a) {
			return 65535
		}
		return uint16((uint64(pm)*65535 + uint64(a)/2) / uint64(a))
	}
	return uint16(stored)
}

func parsePSDPlanes(ctx context.Context, data []byte) (*psdDecoded, error) {
	if len(data) < 34 || !bytes.Equal(data[:4], []byte("8BPS")) {
		return nil, fmt.Errorf("psd: invalid signature")
	}
	ver := binary.BigEndian.Uint16(data[4:6])
	if ver != 1 {
		return nil, fmt.Errorf("psd: unsupported version %d (PSB not yet supported)", ver)
	}
	nCh := int(binary.BigEndian.Uint16(data[12:14]))
	height := int(binary.BigEndian.Uint32(data[14:18]))
	width := int(binary.BigEndian.Uint32(data[18:22]))
	depth := int(binary.BigEndian.Uint16(data[22:24]))
	colorMode := int(binary.BigEndian.Uint16(data[24:26]))

	if width <= 0 || height <= 0 || width > 30000 || height > 30000 || uint64(width)*uint64(height) > 128<<20 {
		return nil, fmt.Errorf("psd: invalid dimensions %dx%d", width, height)
	}
	if depth != 8 && depth != 16 {
		return nil, fmt.Errorf("psd: unsupported bit depth %d", depth)
	}
	if nCh < 1 || nCh > 56 {
		return nil, fmt.Errorf("psd: invalid channel count %d", nCh)
	}

	pos := 26
	// 1. Color Mode Data (768-byte RGB palette for Indexed mode = 2)
	if pos+4 > len(data) {
		return nil, fmt.Errorf("psd: truncated color mode data")
	}
	colorLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
	pos += 4
	if colorLen < 0 || pos+colorLen > len(data) {
		return nil, fmt.Errorf("psd: invalid color mode data length")
	}
	palette := data[pos : pos+colorLen]
	pos += colorLen

	// 2. Image Resources Section
	if pos+4 > len(data) {
		return nil, fmt.Errorf("psd: truncated image resources")
	}
	resLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
	pos += 4
	if resLen < 0 || pos+resLen > len(data) {
		return nil, fmt.Errorf("psd: invalid image resources length")
	}
	pos += resLen

	// 3. Layer and Mask Information Section
	// Per Adobe PSD spec: when a LayerInfo section exists, a NEGATIVE LayerCount signals that the
	// first alpha channel in merged composite data is real transparency (matted over white); a
	// positive/zero LayerCount means extra channels are saved selection/spot masks.
	if pos+4 > len(data) {
		return nil, fmt.Errorf("psd: truncated layer/mask section")
	}
	layerLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
	pos += 4
	if layerLen < 0 || pos+layerLen > len(data) {
		return nil, fmt.Errorf("psd: invalid layer/mask section length")
	}
	mergedHasTransparency := true
	isWhiteMatted := false
	if layerLen >= 6 {
		layerInfoLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		if layerInfoLen >= 2 && pos+6 <= len(data) {
			layerCount := int16(binary.BigEndian.Uint16(data[pos+4 : pos+6]))
			mergedHasTransparency = layerCount < 0
			isWhiteMatted = layerCount < 0
		}
	}
	pos += layerLen

	// 4. Composite Image Data Section
	if pos+2 > len(data) {
		return nil, fmt.Errorf("psd: missing composite image data")
	}
	comp := binary.BigEndian.Uint16(data[pos : pos+2])
	pos += 2

	bytesPerSample := depth / 8
	rowBytes := width * bytesPerSample
	planeSz := rowBytes * height
	useCh := min(nCh, 5) // enough for CMYK+A or RGB+A
	planes := make([][]byte, useCh)

	switch comp {
	case 0: // Raw planar
		for c := 0; c < useCh; c++ {
			planes[c] = make([]byte, planeSz)
			if pos+planeSz > len(data) {
				return nil, fmt.Errorf("psd: truncated raw channel %d", c)
			}
			copy(planes[c], data[pos:pos+planeSz])
			pos += planeSz
		}
	case 1: // RLE PackBits per scanline across all channels (parallelized per row)
		for c := 0; c < useCh; c++ {
			planes[c] = make([]byte, planeSz)
		}
		totalScanlines := nCh * height
		if pos+totalScanlines*2 > len(data) {
			return nil, fmt.Errorf("psd: truncated RLE scanline table")
		}
		lineOffs := make([]int, useCh*height)
		lineLens := make([]int, useCh*height)
		cur := pos + totalScanlines*2
		for c := 0; c < nCh; c++ {
			for y := 0; y < height; y++ {
				i := c*height + y
				sz := int(binary.BigEndian.Uint16(data[pos+i*2 : pos+i*2+2]))
				if cur+sz > len(data) {
					return nil, fmt.Errorf("psd: truncated RLE scanline")
				}
				if c < useCh {
					lineOffs[i] = cur
					lineLens[i] = sz
				}
				cur += sz
			}
		}
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		for c := 0; c < useCh; c++ {
			if ctx != nil && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			dstPlane := planes[c]
			baseIdx := c * height
			runRowsRange(height, func(y0, y1 int) {
				for y := y0; y < y1; y++ {
					i := baseIdx + y
					off := lineOffs[i]
					sz := lineLens[i]
					decodePackBits(dstPlane[y*rowBytes:(y+1)*rowBytes], data[off:off+sz])
				}
			})
		}
	case 2, 3: // ZIP without/with horizontal differencing prediction (single slab, zero double copy)
		zr, err := zlib.NewReader(bytes.NewReader(data[pos:]))
		if err != nil {
			return nil, fmt.Errorf("psd: zlib open: %w", err)
		}
		slab := make([]byte, useCh*planeSz)
		_, err = io.ReadFull(zr, slab)
		_ = zr.Close()
		if err != nil {
			return nil, fmt.Errorf("psd: truncated zip payload: %w", err)
		}
		for c := 0; c < useCh; c++ {
			planes[c] = slab[c*planeSz : (c+1)*planeSz]
			if comp == 3 {
				undoPSDPredictor(planes[c], width, height, bytesPerSample)
			}
		}
	default:
		return nil, fmt.Errorf("psd: unsupported compression %d", comp)
	}

	return &psdDecoded{
		width:                 width,
		height:                height,
		depth:                 depth,
		colorMode:             colorMode,
		useCh:                 useCh,
		bytesPerSample:        bytesPerSample,
		mergedHasTransparency: mergedHasTransparency,
		isWhiteMatted:         isWhiteMatted,
		palette:               palette,
		planes:                planes,
	}, nil
}

func psdPlanesToRGBA(p *psdDecoded, data []byte, colorProfOut *string, cmykManagedOut *bool) (*image.RGBA, bool, int, error) {
	width, height := p.width, p.height
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	hasAlpha := false
	outCh := 3

	switch p.colorMode {
	case 1: // Grayscale
		outCh = 1
		hasA := p.mergedHasTransparency && p.useCh >= 2
		runRowsRange(height, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := out.Pix[y*out.Stride:]
				base := y * width
				for x := 0; x < width; x++ {
					o := x * 4
					if p.bytesPerSample == 2 {
						g16 := p.sample16(0, base+x)
						a16 := uint32(65535)
						if hasA {
							a16 = p.sample16(1, base+x)
						}
						if a16 == 0 {
							clear(row[o : o+4])
							continue
						}
						d := bayer4[(y&3)*4+(x&3)]
						a := uint8((a16 + 128) / 257)
						pm := psdUnmattePremul16(g16, a16, p.isWhiteMatted)
						v := min(quantize16(pm, d), a)
						row[o], row[o+1], row[o+2], row[o+3] = v, v, v, a
						continue
					}
					g := p.sample8(0, base+x)
					a := uint8(255)
					if hasA {
						a = p.sample8(1, base+x)
					}
					v := psdUnmattePremul8(g, a, p.isWhiteMatted)
					row[o], row[o+1], row[o+2], row[o+3] = v, v, v, a
				}
			}
		})
		if hasA {
			hasAlpha = sampleAlphaGrid(out, out.Bounds())
			if hasAlpha {
				outCh = 4
			}
		}
	case 2: // Indexed
		if len(p.palette) < 768 {
			return nil, false, 0, fmt.Errorf("psd: missing indexed palette")
		}
		runRowsRange(height, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := out.Pix[y*out.Stride:]
				base := y * width
				for x := 0; x < width; x++ {
					idx := int(p.sample8(0, base+x))
					o := x * 4
					row[o] = p.palette[idx]
					row[o+1] = p.palette[256+idx]
					row[o+2] = p.palette[512+idx]
					row[o+3] = 255
				}
			}
		})
	case 3: // RGB
		if p.useCh < 3 {
			return nil, false, 0, fmt.Errorf("psd: RGB image has only %d channels", p.useCh)
		}
		hasA := p.mergedHasTransparency && p.useCh >= 4
		runRowsRange(height, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := out.Pix[y*out.Stride:]
				base := y * width
				for x := 0; x < width; x++ {
					o := x * 4
					if p.bytesPerSample == 2 {
						r16 := p.sample16(0, base+x)
						g16 := p.sample16(1, base+x)
						b16 := p.sample16(2, base+x)
						a16 := uint32(65535)
						if hasA {
							a16 = p.sample16(3, base+x)
						}
						if a16 == 0 {
							clear(row[o : o+4])
							continue
						}
						d := bayer4[(y&3)*4+(x&3)]
						a := uint8((a16 + 128) / 257)
						row[o+0] = min(quantize16(psdUnmattePremul16(r16, a16, p.isWhiteMatted), d), a)
						row[o+1] = min(quantize16(psdUnmattePremul16(g16, a16, p.isWhiteMatted), d), a)
						row[o+2] = min(quantize16(psdUnmattePremul16(b16, a16, p.isWhiteMatted), d), a)
						row[o+3] = a
						continue
					}
					r := p.sample8(0, base+x)
					g := p.sample8(1, base+x)
					b := p.sample8(2, base+x)
					a := uint8(255)
					if hasA {
						a = p.sample8(3, base+x)
					}
					switch a {
					case 255:
						row[o], row[o+1], row[o+2], row[o+3] = r, g, b, 255
					case 0:
						row[o], row[o+1], row[o+2], row[o+3] = 0, 0, 0, 0
					default:
						row[o+0] = psdUnmattePremul8(r, a, p.isWhiteMatted)
						row[o+1] = psdUnmattePremul8(g, a, p.isWhiteMatted)
						row[o+2] = psdUnmattePremul8(b, a, p.isWhiteMatted)
						row[o+3] = a
					}
				}
			}
		})
		if hasA {
			hasAlpha = sampleAlphaGrid(out, out.Bounds())
			if hasAlpha {
				outCh = 4
			}
		}
	case 4: // CMYK (inverted 0..255 where 255 = 0% ink in PSD!)
		if p.useCh < 4 {
			return nil, false, 0, fmt.Errorf("psd: CMYK image has only %d channels", p.useCh)
		}
		hasA := p.mergedHasTransparency && p.useCh >= 5
		usedCMYKICC := false
		if radiance.ColorManagementEnabled() {
			cmykImg := buildPSDCMYKImage(p)
			if converted, cp := radiance.ApplyCMYKICC(cmykImg, data); converted != nil {
				out = converted
				usedCMYKICC = true
				if colorProfOut != nil {
					*colorProfOut = cp
				}
				if cmykManagedOut != nil {
					*cmykManagedOut = true
				}
				if hasA {
					runRowsRange(height, func(y0, y1 int) {
						for y := y0; y < y1; y++ {
							row := out.Pix[y*out.Stride:]
							base := y * width
							for x := 0; x < width; x++ {
								a := p.sample8(4, base+x)
								if a < 255 {
									o := x * 4
									row[o+0] = psdUnmattePremul8(row[o+0], a, p.isWhiteMatted)
									row[o+1] = psdUnmattePremul8(row[o+1], a, p.isWhiteMatted)
									row[o+2] = psdUnmattePremul8(row[o+2], a, p.isWhiteMatted)
									row[o+3] = a
								}
							}
						}
					})
				}
			}
		}
		if !usedCMYKICC {
			runRowsRange(height, func(y0, y1 int) {
				for y := y0; y < y1; y++ {
					row := out.Pix[y*out.Stride:]
					base := y * width
					for x := 0; x < width; x++ {
						c := uint32(p.sample8(0, base+x))
						m := uint32(p.sample8(1, base+x))
						yv := uint32(p.sample8(2, base+x))
						k := uint32(p.sample8(3, base+x))
						r := uint8((c*k + 127) / 255)
						g := uint8((m*k + 127) / 255)
						b := uint8((yv*k + 127) / 255)
						a := uint8(255)
						if hasA {
							a = p.sample8(4, base+x)
						}
						o := x * 4
						if a < 255 {
							r = psdUnmattePremul8(r, a, p.isWhiteMatted)
							g = psdUnmattePremul8(g, a, p.isWhiteMatted)
							b = psdUnmattePremul8(b, a, p.isWhiteMatted)
						}
						row[o], row[o+1], row[o+2], row[o+3] = r, g, b, a
					}
				}
			})
		}
		if hasA {
			hasAlpha = sampleAlphaGrid(out, out.Bounds())
			if hasAlpha {
				outCh = 4
			}
		}
	default:
		return nil, false, 0, fmt.Errorf("psd: unsupported color mode %d", p.colorMode)
	}

	return out, hasAlpha, outCh, nil
}

func buildPSDCMYKImage(p *psdDecoded) *image.CMYK {
	width, height := p.width, p.height
	cmykImg := image.NewCMYK(image.Rect(0, 0, width, height))
	runRowsRange(height, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row := cmykImg.Pix[y*cmykImg.Stride:]
			base := y * width
			for x := 0; x < width; x++ {
				o := x * 4
				row[o+0] = 255 - p.sample8(0, base+x)
				row[o+1] = 255 - p.sample8(1, base+x)
				row[o+2] = 255 - p.sample8(2, base+x)
				row[o+3] = 255 - p.sample8(3, base+x)
			}
		}
	})
	return cmykImg
}

// psdPlanesToSourceImage builds a high-fidelity export image from parsed PSD planes:
// - 16-bit RGB / Grayscale preserve full 16-bit precision (*image.NRGBA64).
// - Merged transparency (layerCount < 0) is cleanly unmatted from white into straight alpha.
// - CMYK converts to standard sRGB via radiance.ConvertImageToSRGB (never baking monitor ICC).
func psdPlanesToSourceImage(p *psdDecoded, data []byte) (image.Image, error) {
	width, height := p.width, p.height
	switch p.colorMode {
	case 1: // Grayscale
		hasA := p.mergedHasTransparency && p.useCh >= 2
		if p.bytesPerSample == 2 {
			out := image.NewNRGBA64(image.Rect(0, 0, width, height))
			runRowsRange(height, func(y0, y1 int) {
				for y := y0; y < y1; y++ {
					row := out.Pix[y*out.Stride:]
					base := y * width
					for x := 0; x < width; x++ {
						g16 := p.sample16(0, base+x)
						a16 := uint32(65535)
						if hasA {
							a16 = p.sample16(1, base+x)
						}
						v := psdUnmatteStraight16(g16, a16, p.isWhiteMatted)
						o := x * 8
						binary.BigEndian.PutUint16(row[o+0:], v)
						binary.BigEndian.PutUint16(row[o+2:], v)
						binary.BigEndian.PutUint16(row[o+4:], v)
						binary.BigEndian.PutUint16(row[o+6:], uint16(a16))
					}
				}
			})
			return out, nil
		}
		out := image.NewNRGBA(image.Rect(0, 0, width, height))
		runRowsRange(height, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := out.Pix[y*out.Stride:]
				base := y * width
				for x := 0; x < width; x++ {
					g := p.sample8(0, base+x)
					a := uint8(255)
					if hasA {
						a = p.sample8(1, base+x)
					}
					v := psdUnmatteStraight8(g, a, p.isWhiteMatted)
					o := x * 4
					row[o], row[o+1], row[o+2], row[o+3] = v, v, v, a
				}
			}
		})
		return out, nil

	case 2: // Indexed
		if len(p.palette) < 768 {
			return nil, fmt.Errorf("psd: missing indexed palette")
		}
		out := image.NewNRGBA(image.Rect(0, 0, width, height))
		runRowsRange(height, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := out.Pix[y*out.Stride:]
				base := y * width
				for x := 0; x < width; x++ {
					idx := int(p.sample8(0, base+x))
					o := x * 4
					row[o] = p.palette[idx]
					row[o+1] = p.palette[256+idx]
					row[o+2] = p.palette[512+idx]
					row[o+3] = 255
				}
			}
		})
		return out, nil

	case 3: // RGB
		if p.useCh < 3 {
			return nil, fmt.Errorf("psd: RGB image has only %d channels", p.useCh)
		}
		hasA := p.mergedHasTransparency && p.useCh >= 4
		if p.bytesPerSample == 2 {
			out := image.NewNRGBA64(image.Rect(0, 0, width, height))
			runRowsRange(height, func(y0, y1 int) {
				for y := y0; y < y1; y++ {
					row := out.Pix[y*out.Stride:]
					base := y * width
					for x := 0; x < width; x++ {
						r16 := p.sample16(0, base+x)
						g16 := p.sample16(1, base+x)
						b16 := p.sample16(2, base+x)
						a16 := uint32(65535)
						if hasA {
							a16 = p.sample16(3, base+x)
						}
						o := x * 8
						binary.BigEndian.PutUint16(row[o+0:], psdUnmatteStraight16(r16, a16, p.isWhiteMatted))
						binary.BigEndian.PutUint16(row[o+2:], psdUnmatteStraight16(g16, a16, p.isWhiteMatted))
						binary.BigEndian.PutUint16(row[o+4:], psdUnmatteStraight16(b16, a16, p.isWhiteMatted))
						binary.BigEndian.PutUint16(row[o+6:], uint16(a16))
					}
				}
			})
			return out, nil
		}
		out := image.NewNRGBA(image.Rect(0, 0, width, height))
		runRowsRange(height, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := out.Pix[y*out.Stride:]
				base := y * width
				for x := 0; x < width; x++ {
					r := p.sample8(0, base+x)
					g := p.sample8(1, base+x)
					b := p.sample8(2, base+x)
					a := uint8(255)
					if hasA {
						a = p.sample8(3, base+x)
					}
					o := x * 4
					row[o+0] = psdUnmatteStraight8(r, a, p.isWhiteMatted)
					row[o+1] = psdUnmatteStraight8(g, a, p.isWhiteMatted)
					row[o+2] = psdUnmatteStraight8(b, a, p.isWhiteMatted)
					row[o+3] = a
				}
			}
		})
		return out, nil

	case 4: // CMYK -> standard sRGB (never baking active monitor ICC!)
		if p.useCh < 4 {
			return nil, fmt.Errorf("psd: CMYK image has only %d channels", p.useCh)
		}
		hasA := p.mergedHasTransparency && p.useCh >= 5
		cmykImg := buildPSDCMYKImage(p)
		var out *image.NRGBA
		if converted, ok := radiance.ConvertImageToSRGB(cmykImg, radiance.ExtractICC(data)).(*image.NRGBA); ok {
			out = converted
		} else {
			out = orientToNRGBA(cmykImg, 1)
		}
		if hasA {
			runRowsRange(height, func(y0, y1 int) {
				for y := y0; y < y1; y++ {
					row := out.Pix[y*out.Stride:]
					base := y * width
					for x := 0; x < width; x++ {
						a := p.sample8(4, base+x)
						if a < 255 {
							o := x * 4
							row[o+0] = psdUnmatteStraight8(row[o+0], a, p.isWhiteMatted)
							row[o+1] = psdUnmatteStraight8(row[o+1], a, p.isWhiteMatted)
							row[o+2] = psdUnmatteStraight8(row[o+2], a, p.isWhiteMatted)
							row[o+3] = a
						}
					}
				}
			})
		}
		return out, nil

	default:
		return nil, fmt.Errorf("psd: unsupported color mode %d", p.colorMode)
	}
}

func decodePackBits(dst, src []byte) {
	di, si := 0, 0
	for si < len(src) && di < len(dst) {
		n := int(int8(src[si]))
		si++
		switch {
		case n >= 0:
			cnt := n + 1
			if si+cnt > len(src) {
				cnt = len(src) - si
			}
			if di+cnt > len(dst) {
				cnt = len(dst) - di
			}
			copy(dst[di:di+cnt], src[si:si+cnt])
			si += cnt
			di += cnt
		case n != -128:
			if si >= len(src) {
				return
			}
			val := src[si]
			si++
			cnt := 1 - n
			if di+cnt > len(dst) {
				cnt = len(dst) - di
			}
			for i := 0; i < cnt; i++ {
				dst[di+i] = val
			}
			di += cnt
		}
	}
}

func undoPSDPredictor(plane []byte, width, height, bytesPerSample int) {
	rowBytes := width * bytesPerSample
	for y := 0; y < height; y++ {
		row := plane[y*rowBytes : (y+1)*rowBytes]
		if bytesPerSample == 1 {
			for x := 1; x < width; x++ {
				row[x] += row[x-1]
			}
		} else {
			for x := 1; x < width; x++ {
				prev := binary.BigEndian.Uint16(row[(x-1)*2 : x*2])
				cur := binary.BigEndian.Uint16(row[x*2 : (x+1)*2])
				binary.BigEndian.PutUint16(row[x*2:(x+1)*2], prev+cur)
			}
		}
	}
}
