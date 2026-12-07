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

func decodePSD(ctx context.Context, path string, data []byte) (*Asset, error) {
	var colorProf string
	var cmykManaged bool
	rgba, bitDepth, hasAlpha, channels, err := decodePSDRGBAManaged(ctx, data, &colorProf, &cmykManaged)
	if err != nil {
		return nil, err
	}
	if !cmykManaged {
		colorProf = radiance.ApplyImageICC(rgba, data)
	}
	origW, origH := rgba.Rect.Dx(), rgba.Rect.Dy()
	rgba, oversized := clampDisplayTextureRGBA(rgba)
	bmp := ui.NewBitmap(rgba)
	w, h := bmp.Size()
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
		BitDepth:     bitDepth,
		HasAlpha:     hasAlpha,
		Channels:     channels,
		ColorProfile: colorProf,
		Bitmap:       bmp,
		base:         rgba,
	}
	if oversized {
		asset.Warnings = append(asset.Warnings, fmt.Sprintf("GPU %dx%d", w, h))
	}
	previewSrc := asset.PrepareDisplayLevels()
	asset.Preview = MakePreview(previewSrc, PreviewMaxSide)
	asset.Thumb = MakePreview(asset.Preview, 128)
	return asset, nil
}

func decodePSDSource(ctx context.Context, _ string, data []byte) (image.Image, error) {
	rgba, _, _, _, err := decodePSDRGBA(ctx, data)
	if err != nil {
		return nil, err
	}
	return orientToNRGBA(rgba, 1), nil
}

// decodePSDRGBA parses an Adobe Photoshop PSD (8BPS v1) file's composite Merged Image Data
// supporting Raw, RLE PackBits, ZIP, and ZIP-with-prediction across RGB, Grayscale, Indexed, and CMYK (8/16-bit).
func decodePSDRGBA(ctx context.Context, data []byte) (*image.RGBA, int, bool, int, error) {
	return decodePSDRGBAManaged(ctx, data, nil, nil)
}

func decodePSDRGBAManaged(ctx context.Context, data []byte, colorProfOut *string, cmykManagedOut *bool) (*image.RGBA, int, bool, int, error) {
	if len(data) < 34 || !bytes.Equal(data[:4], []byte("8BPS")) {
		return nil, 0, false, 0, fmt.Errorf("psd: invalid signature")
	}
	ver := binary.BigEndian.Uint16(data[4:6])
	if ver != 1 {
		return nil, 0, false, 0, fmt.Errorf("psd: unsupported version %d (PSB not yet supported)", ver)
	}
	nCh := int(binary.BigEndian.Uint16(data[12:14]))
	height := int(binary.BigEndian.Uint32(data[14:18]))
	width := int(binary.BigEndian.Uint32(data[18:22]))
	depth := int(binary.BigEndian.Uint16(data[22:24]))
	colorMode := int(binary.BigEndian.Uint16(data[24:26]))

	if width <= 0 || height <= 0 || width > 30000 || height > 30000 || uint64(width)*uint64(height) > 128<<20 {
		return nil, 0, false, 0, fmt.Errorf("psd: invalid dimensions %dx%d", width, height)
	}
	if depth != 8 && depth != 16 {
		return nil, 0, false, 0, fmt.Errorf("psd: unsupported bit depth %d", depth)
	}
	if nCh < 1 || nCh > 56 {
		return nil, 0, false, 0, fmt.Errorf("psd: invalid channel count %d", nCh)
	}

	pos := 26
	// 1. Color Mode Data (768-byte RGB palette for Indexed mode = 2)
	if pos+4 > len(data) {
		return nil, 0, false, 0, fmt.Errorf("psd: truncated color mode data")
	}
	colorLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
	pos += 4
	if colorLen < 0 || pos+colorLen > len(data) {
		return nil, 0, false, 0, fmt.Errorf("psd: invalid color mode data length")
	}
	palette := data[pos : pos+colorLen]
	pos += colorLen

	// 2. Image Resources Section
	if pos+4 > len(data) {
		return nil, 0, false, 0, fmt.Errorf("psd: truncated image resources")
	}
	resLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
	pos += 4
	if resLen < 0 || pos+resLen > len(data) {
		return nil, 0, false, 0, fmt.Errorf("psd: invalid image resources length")
	}
	pos += resLen

	// 3. Layer and Mask Information Section
	// Per Adobe PSD spec: when a LayerInfo section exists, a NEGATIVE LayerCount signals that the
	// first alpha channel in merged composite data is real transparency; a positive/zero LayerCount
	// means extra channels are saved selection/spot masks rather than merged transparency.
	if pos+4 > len(data) {
		return nil, 0, false, 0, fmt.Errorf("psd: truncated layer/mask section")
	}
	layerLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
	pos += 4
	if layerLen < 0 || pos+layerLen > len(data) {
		return nil, 0, false, 0, fmt.Errorf("psd: invalid layer/mask section length")
	}
	mergedHasTransparency := true
	if layerLen >= 6 {
		layerInfoLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		if layerInfoLen >= 2 && pos+6 <= len(data) {
			layerCount := int16(binary.BigEndian.Uint16(data[pos+4 : pos+6]))
			mergedHasTransparency = layerCount < 0
		}
	}
	pos += layerLen

	// 4. Composite Image Data Section
	if pos+2 > len(data) {
		return nil, 0, false, 0, fmt.Errorf("psd: missing composite image data")
	}
	comp := binary.BigEndian.Uint16(data[pos : pos+2])
	pos += 2

	bytesPerSample := depth / 8
	rowBytes := width * bytesPerSample
	useCh := min(nCh, 5) // enough for CMYK+A or RGB+A
	planes := make([][]byte, useCh)
	for c := 0; c < useCh; c++ {
		planes[c] = make([]byte, rowBytes*height)
	}

	switch comp {
	case 0: // Raw planar
		for c := 0; c < useCh; c++ {
			need := rowBytes * height
			if pos+need > len(data) {
				return nil, 0, false, 0, fmt.Errorf("psd: truncated raw channel %d", c)
			}
			copy(planes[c], data[pos:pos+need])
			pos += need
		}
	case 1: // RLE PackBits per scanline across all channels
		totalScanlines := nCh * height
		if pos+totalScanlines*2 > len(data) {
			return nil, 0, false, 0, fmt.Errorf("psd: truncated RLE scanline table")
		}
		lineLens := make([]int, totalScanlines)
		for i := 0; i < totalScanlines; i++ {
			lineLens[i] = int(binary.BigEndian.Uint16(data[pos+i*2 : pos+i*2+2]))
		}
		pos += totalScanlines * 2
		for c := 0; c < nCh; c++ {
			if ctx != nil && ctx.Err() != nil {
				return nil, 0, false, 0, ctx.Err()
			}
			for y := 0; y < height; y++ {
				sz := lineLens[c*height+y]
				if pos+sz > len(data) {
					return nil, 0, false, 0, fmt.Errorf("psd: truncated RLE scanline")
				}
				if c < useCh {
					decodePackBits(planes[c][y*rowBytes:(y+1)*rowBytes], data[pos:pos+sz])
				}
				pos += sz
			}
		}
	case 2, 3: // ZIP without/with horizontal differencing prediction
		zr, err := zlib.NewReader(bytes.NewReader(data[pos:]))
		if err != nil {
			return nil, 0, false, 0, fmt.Errorf("psd: zlib open: %w", err)
		}
		raw, err := io.ReadAll(io.LimitReader(zr, int64(useCh)*int64(rowBytes)*int64(height)+1024))
		_ = zr.Close()
		if err != nil {
			return nil, 0, false, 0, fmt.Errorf("psd: zlib read: %w", err)
		}
		planeSz := rowBytes * height
		if len(raw) < useCh*planeSz {
			return nil, 0, false, 0, fmt.Errorf("psd: truncated zip payload")
		}
		for c := 0; c < useCh; c++ {
			copy(planes[c], raw[c*planeSz:(c+1)*planeSz])
			if comp == 3 {
				undoPSDPredictor(planes[c], width, height, bytesPerSample)
			}
		}
	default:
		return nil, 0, false, 0, fmt.Errorf("psd: unsupported compression %d", comp)
	}

	sample8 := func(ch, idx int) uint8 {
		p := planes[ch]
		if bytesPerSample == 2 {
			return p[idx*2]
		}
		return p[idx]
	}

	out := image.NewRGBA(image.Rect(0, 0, width, height))
	hasAlpha := false
	outCh := 3

	switch colorMode {
	case 1: // Grayscale
		outCh = 1
		hasA := mergedHasTransparency && useCh >= 2
		runRowsRange(height, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := out.Pix[y*out.Stride:]
				base := y * width
				for x := 0; x < width; x++ {
					g := sample8(0, base+x)
					a := uint8(255)
					if hasA {
						a = sample8(1, base+x)
					}
					v := g
					if a < 255 {
						v = uint8((uint32(g)*uint32(a) + 127) / 255)
					}
					o := x * 4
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
		if len(palette) < 768 {
			return nil, 0, false, 0, fmt.Errorf("psd: missing indexed palette")
		}
		runRowsRange(height, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := out.Pix[y*out.Stride:]
				base := y * width
				for x := 0; x < width; x++ {
					idx := int(sample8(0, base+x))
					o := x * 4
					row[o] = palette[idx]
					row[o+1] = palette[256+idx]
					row[o+2] = palette[512+idx]
					row[o+3] = 255
				}
			}
		})
	case 3: // RGB
		if useCh < 3 {
			return nil, 0, false, 0, fmt.Errorf("psd: RGB image has only %d channels", useCh)
		}
		hasA := mergedHasTransparency && useCh >= 4
		runRowsRange(height, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := out.Pix[y*out.Stride:]
				base := y * width
				for x := 0; x < width; x++ {
					r := sample8(0, base+x)
					g := sample8(1, base+x)
					b := sample8(2, base+x)
					a := uint8(255)
					if hasA {
						a = sample8(3, base+x)
					}
					o := x * 4
					switch a {
					case 255:
						row[o], row[o+1], row[o+2], row[o+3] = r, g, b, 255
					case 0:
						row[o], row[o+1], row[o+2], row[o+3] = 0, 0, 0, 0
					default:
						a32 := uint32(a)
						row[o] = uint8((uint32(r)*a32 + 127) / 255)
						row[o+1] = uint8((uint32(g)*a32 + 127) / 255)
						row[o+2] = uint8((uint32(b)*a32 + 127) / 255)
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
		if useCh < 4 {
			return nil, 0, false, 0, fmt.Errorf("psd: CMYK image has only %d channels", useCh)
		}
		hasA := mergedHasTransparency && useCh >= 5
		usedCMYKICC := false
		if radiance.ColorManagementEnabled() {
			cmykImg := image.NewCMYK(image.Rect(0, 0, width, height))
			runRowsRange(height, func(y0, y1 int) {
				for y := y0; y < y1; y++ {
					row := cmykImg.Pix[y*cmykImg.Stride:]
					base := y * width
					for x := 0; x < width; x++ {
						o := x * 4
						row[o+0] = 255 - sample8(0, base+x)
						row[o+1] = 255 - sample8(1, base+x)
						row[o+2] = 255 - sample8(2, base+x)
						row[o+3] = 255 - sample8(3, base+x)
					}
				}
			})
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
								a := sample8(4, base+x)
								if a < 255 {
									o := x * 4
									a32 := uint32(a)
									row[o+0] = uint8((uint32(row[o+0])*a32 + 127) / 255)
									row[o+1] = uint8((uint32(row[o+1])*a32 + 127) / 255)
									row[o+2] = uint8((uint32(row[o+2])*a32 + 127) / 255)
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
						c := uint32(sample8(0, base+x))
						m := uint32(sample8(1, base+x))
						yv := uint32(sample8(2, base+x))
						k := uint32(sample8(3, base+x))
						r := uint8((c * k) / 255)
						g := uint8((m * k) / 255)
						b := uint8((yv * k) / 255)
						a := uint8(255)
						if hasA {
							a = sample8(4, base+x)
						}
						o := x * 4
						if a < 255 {
							a32 := uint32(a)
							r = uint8((uint32(r)*a32 + 127) / 255)
							g = uint8((uint32(g)*a32 + 127) / 255)
							b = uint8((uint32(b)*a32 + 127) / 255)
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
		return nil, 0, false, 0, fmt.Errorf("psd: unsupported color mode %d", colorMode)
	}

	return out, depth, hasAlpha, outCh, nil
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
