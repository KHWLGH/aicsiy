package decoder

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"io"
	"math"

	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
)

func init() {
	Register(FormatPSD, decodePSD, decodePSDSource)
}

// extractPSDThumbnailJPEG extracts the embedded JPEG preview from Photoshop PSD/PSB Image Resource
// ID 1036 (0x040C, kJpegRGB, 28-byte header) without decompressing full merged layers.
func extractPSDThumbnailJPEG(data []byte) ([]byte, bool) {
	if len(data) < 34 || !bytes.Equal(data[:4], []byte("8BPS")) {
		return nil, false
	}
	ver := binary.BigEndian.Uint16(data[4:6])
	if ver != 1 && ver != 2 {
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
	label := "PSD"
	if parsed.version == 2 {
		label = "PSB"
	}
	if parsed.depth == 32 {
		radImg, err := psdPlanesToRadiance(parsed)
		if err != nil {
			return nil, err
		}
		return buildAssetFromImage(path, FormatPSD, label, int64(len(data)), radImg, false, true, nil, nil, 0, 0), nil
	}
	var colorProf string
	var cmykManaged bool
	var rgba *image.RGBA
	var hasAlpha bool
	var channels int
	if parsed.bytesPerSample == 2 && (parsed.colorMode == 1 || parsed.colorMode == 3 || parsed.colorMode == 8) {
		src16, serr := psdPlanesToSourceImage(parsed, data)
		if serr != nil {
			return nil, serr
		}
		rgba, colorProf = convert16BitSDRForDisplay(src16, FormatPSD, data, nil, 0, 0, 1)
		cmykManaged = true // ICC already applied in 16-bit space with Bayer dithering
		_, hasAlpha, channels = inspectImageChannels(src16, FormatPSD)
		if parsed.colorMode == 1 || parsed.colorMode == 8 {
			if !hasAlpha {
				channels = 1
			}
		}
	} else {
		rgba, hasAlpha, channels, err = psdPlanesToRGBA(parsed, data, &colorProf, &cmykManaged)
		if err != nil {
			return nil, err
		}
		if !cmykManaged {
			colorProf = radiance.ApplyImageICC(rgba, data)
		}
	}
	origW, origH := rgba.Rect.Dx(), rgba.Rect.Dy()
	overview, fullRaster, w, h, oversized := attachTiledDisplayRGBA(rgba, origW, origH)
	bmp := ui.NewBitmap(overview)
	asset := &Asset{
		Path:         path,
		Format:       FormatPSD,
		FormatLabel:  label,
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
	if parsed.depth == 32 {
		return psdPlanesToRadiance(parsed)
	}
	return psdPlanesToSourceImage(parsed, data)
}

// decodePSDRGBA parses an Adobe Photoshop PSD/PSB (8BPS v1/v2) file's composite Merged Image Data
// supporting Raw, RLE PackBits, ZIP, and ZIP-with-prediction across RGB, Grayscale, Duotone,
// Indexed, Lab, and CMYK (8/16/32-bit).
func decodePSDRGBA(ctx context.Context, data []byte) (*image.RGBA, int, bool, int, error) {
	parsed, err := parsePSDPlanes(ctx, data)
	if err != nil {
		return nil, 0, false, 0, err
	}
	if parsed.depth == 32 {
		radImg, err := psdPlanesToRadiance(parsed)
		if err != nil {
			return nil, 0, false, 0, err
		}
		sdr := radImg.ToSDRNRGBA()
		rgba := orientToRGBA(sdr, 1)
		hasAlpha := radImg.A != nil
		outCh := 3
		if hasAlpha {
			outCh = 4
		}
		return rgba, 32, hasAlpha, outCh, nil
	}
	rgba, hasAlpha, outCh, err := psdPlanesToRGBA(parsed, data, nil, nil)
	if err != nil {
		return nil, 0, false, 0, err
	}
	return rgba, parsed.depth, hasAlpha, outCh, nil
}

const psdMaxPlanesBytes = 384 << 20 // 384 MiB cap across all decoded planar buffers

type psdDecoded struct {
	version               int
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

func (p *psdDecoded) sampleFloat32(ch, idx int) float32 {
	pl := p.planes[ch]
	v := math.Float32frombits(binary.BigEndian.Uint32(pl[idx*4 : idx*4+4]))
	if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
		return 0
	}
	return v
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
	ver := int(binary.BigEndian.Uint16(data[4:6]))
	if ver != 1 && ver != 2 {
		return nil, fmt.Errorf("psd: unsupported version %d", ver)
	}
	nCh := int(binary.BigEndian.Uint16(data[12:14]))
	height := int(binary.BigEndian.Uint32(data[14:18]))
	width := int(binary.BigEndian.Uint32(data[18:22]))
	depth := int(binary.BigEndian.Uint16(data[22:24]))
	colorMode := int(binary.BigEndian.Uint16(data[24:26]))

	maxDim := 30000
	if ver == 2 {
		maxDim = maxDecodeDim
	}
	if width <= 0 || height <= 0 || width > maxDim || height > maxDim || uint64(width)*uint64(height) > maxDecodePixels {
		return nil, fmt.Errorf("psd: invalid dimensions %dx%d", width, height)
	}
	if depth != 8 && depth != 16 && depth != 32 {
		return nil, fmt.Errorf("psd: unsupported bit depth %d", depth)
	}
	if nCh < 1 || nCh > 56 {
		return nil, fmt.Errorf("psd: invalid channel count %d", nCh)
	}

	pos := 26
	// 1. Color Mode Data (768-byte RGB palette for Indexed mode = 2; duotone curve data for mode = 8)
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

	// 3. Layer and Mask Information Section (4-byte length in PSD v1, 8-byte length in PSB v2).
	// Per Adobe PSD spec: when a LayerInfo section exists, a NEGATIVE LayerCount signals that the
	// first alpha channel in merged composite data is real transparency (matted over white); a
	// positive/zero LayerCount means extra channels are saved selection/spot masks.
	lenSize := 4
	if ver == 2 {
		lenSize = 8
	}
	if pos+lenSize > len(data) {
		return nil, fmt.Errorf("psd: truncated layer/mask section")
	}
	var layerLen uint64
	if ver == 2 {
		layerLen = binary.BigEndian.Uint64(data[pos : pos+8])
	} else {
		layerLen = uint64(binary.BigEndian.Uint32(data[pos : pos+4]))
	}
	pos += lenSize
	if layerLen > uint64(len(data)-pos) {
		return nil, fmt.Errorf("psd: invalid layer/mask section length")
	}
	mergedHasTransparency := true
	isWhiteMatted := false
	if layerLen >= uint64(lenSize+2) {
		var layerInfoLen uint64
		if ver == 2 {
			layerInfoLen = binary.BigEndian.Uint64(data[pos : pos+8])
		} else {
			layerInfoLen = uint64(binary.BigEndian.Uint32(data[pos : pos+4]))
		}
		if layerInfoLen >= 2 && pos+lenSize+2 <= len(data) {
			layerCount := int16(binary.BigEndian.Uint16(data[pos+lenSize : pos+lenSize+2]))
			mergedHasTransparency = layerCount < 0
			isWhiteMatted = layerCount < 0
		}
	}
	pos += int(layerLen)

	// 4. Composite Image Data Section
	if pos+2 > len(data) {
		return nil, fmt.Errorf("psd: missing composite image data")
	}
	comp := binary.BigEndian.Uint16(data[pos : pos+2])
	pos += 2

	bytesPerSample := depth / 8
	rowBytes := width * bytesPerSample
	planeSz64 := uint64(rowBytes) * uint64(height)
	useCh := min(nCh, 5) // enough for CMYK+A or RGB+A
	totalPlanes64 := uint64(useCh) * planeSz64
	if planeSz64 == 0 || totalPlanes64 > psdMaxPlanesBytes {
		return nil, fmt.Errorf("psd: decoded planar size %d MB exceeds safe memory limit (%d MB)", totalPlanes64>>20, psdMaxPlanesBytes>>20)
	}
	planeSz := int(planeSz64)
	planes := make([][]byte, useCh)

	switch comp {
	case 0: // Raw planar (zero-copy slice directly over input data)
		if totalPlanes64 > uint64(len(data)-pos) {
			return nil, fmt.Errorf("psd: truncated raw channel data")
		}
		for c := 0; c < useCh; c++ {
			planes[c] = data[pos : pos+planeSz]
			pos += planeSz
		}
	case 1: // RLE PackBits per scanline across all channels (validate table BEFORE allocating planes)
		rowCountBytes := 2
		if ver == 2 {
			rowCountBytes = 4
		}
		totalScanlines64 := uint64(nCh) * uint64(height)
		tableBytes64 := totalScanlines64 * uint64(rowCountBytes)
		if tableBytes64 > uint64(len(data)-pos) {
			return nil, fmt.Errorf("psd: truncated RLE scanline table")
		}
		lineOffs := make([]int, useCh*height)
		lineLens := make([]int, useCh*height)
		cur := pos + int(tableBytes64)
		for c := 0; c < nCh; c++ {
			for y := 0; y < height; y++ {
				i := c*height + y
				var sz64 uint64
				if ver == 2 {
					sz64 = uint64(binary.BigEndian.Uint32(data[pos+i*4 : pos+i*4+4]))
				} else {
					sz64 = uint64(binary.BigEndian.Uint16(data[pos+i*2 : pos+i*2+2]))
				}
				if sz64 > uint64(len(data)-cur) {
					return nil, fmt.Errorf("psd: truncated RLE scanline")
				}
				if c < useCh {
					lineOffs[i] = cur
					lineLens[i] = int(sz64)
				}
				cur += int(sz64)
			}
		}
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		slab := make([]byte, int(totalPlanes64))
		for c := 0; c < useCh; c++ {
			planes[c] = slab[c*planeSz : (c+1)*planeSz]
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
		slab := make([]byte, int(totalPlanes64))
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
		version:               ver,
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

// psdPlanesToRadiance converts a 32-bit float HDR PSD/PSB (RGB or Grayscale/Duotone)
// into a linear *radiance.Image preserving full scene-referred dynamic range.
func psdPlanesToRadiance(p *psdDecoded) (*radiance.Image, error) {
	if p.depth != 32 || p.bytesPerSample != 4 {
		return nil, fmt.Errorf("psd: expected 32-bit float planes")
	}
	w, h := p.width, p.height
	switch p.colorMode {
	case 1, 8: // 32-bit Grayscale / Duotone
		hasA := p.mergedHasTransparency && p.useCh >= 2
		im := radiance.New(w, h)
		im.Depth = 32
		anyTrans := false
		for i := 0; i < w*h; i++ {
			v := p.sampleFloat32(0, i)
			a := float32(1)
			if hasA {
				a = clamp01F32(p.sampleFloat32(1, i))
				if a < 0.9999 {
					anyTrans = true
				}
			}
			if p.isWhiteMatted && a < 1 {
				if a <= 0 {
					v = 0
				} else {
					v = max(v-(1-a), 0)
				}
			} else if a < 1 {
				v *= a
			}
			im.R[i], im.G[i], im.B[i], im.A[i] = v, v, v, a
		}
		if !anyTrans {
			im.A = nil
		}
		return im, nil
	case 3: // 32-bit RGB
		if p.useCh < 3 {
			return nil, fmt.Errorf("psd: 32-bit RGB image has only %d channels", p.useCh)
		}
		hasA := p.mergedHasTransparency && p.useCh >= 4
		im := radiance.New(w, h)
		im.Depth = 32
		anyTrans := false
		for i := 0; i < w*h; i++ {
			r := p.sampleFloat32(0, i)
			g := p.sampleFloat32(1, i)
			b := p.sampleFloat32(2, i)
			a := float32(1)
			if hasA {
				a = clamp01F32(p.sampleFloat32(3, i))
				if a < 0.9999 {
					anyTrans = true
				}
			}
			if p.isWhiteMatted && a < 1 {
				if a <= 0 {
					r, g, b = 0, 0, 0
				} else {
					r = max(r-(1-a), 0)
					g = max(g-(1-a), 0)
					b = max(b-(1-a), 0)
				}
			} else if a < 1 {
				r *= a
				g *= a
				b *= a
			}
			im.R[i], im.G[i], im.B[i], im.A[i] = r, g, b, a
		}
		if !anyTrans {
			im.A = nil
		}
		return im, nil
	default:
		return nil, fmt.Errorf("psd: unsupported 32-bit color mode %d", p.colorMode)
	}
}

// labD50ToSRGBFloat converts CIELAB D50 (L in [0..100], a/b in [-128..127]) to sRGB [0..1].
func labD50ToSRGBFloat(L, a, b float64) (float64, float64, float64) {
	fy := (L + 16.0) / 116.0
	fx := fy + a/500.0
	fz := fy - b/200.0
	inv := func(t float64) float64 {
		if t > 6.0/29.0 {
			return t * t * t
		}
		return (t - 16.0/116.0) * (108.0 / 841.0)
	}
	X := inv(fx) * 0.96422
	Y := inv(fy) * 1.00000
	Z := inv(fz) * 0.82521
	// D50 XYZ -> linear sRGB (Bradford adapted D50->D65 * XYZ->sRGB)
	lr := 3.1338561*X - 1.6168667*Y - 0.4906146*Z
	lg := -0.9787684*X + 1.9161415*Y + 0.0334540*Z
	lb := 0.0719453*X - 0.2289914*Y + 1.4052427*Z
	enc := func(c float64) float64 {
		if c <= 0 {
			return 0
		}
		if c >= 1 {
			return 1
		}
		if c <= 0.0031308 {
			return 12.92 * c
		}
		return 1.055*math.Pow(c, 1.0/2.4) - 0.055
	}
	return enc(lr), enc(lg), enc(lb)
}

func psdPlanesToRGBA(p *psdDecoded, data []byte, colorProfOut *string, cmykManagedOut *bool) (*image.RGBA, bool, int, error) {
	width, height := p.width, p.height
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	hasAlpha := false
	outCh := 3

	switch p.colorMode {
	case 1, 8: // Grayscale / Duotone (Adobe PSD spec stores Duotone image data as grayscale)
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
	case 4: // CMYK (inverted 0..255 or 0..65535 where max = 0% ink in PSD!)
		if p.useCh < 4 {
			return nil, false, 0, fmt.Errorf("psd: CMYK image has only %d channels", p.useCh)
		}
		hasA := p.mergedHasTransparency && p.useCh >= 5
		usedCMYKICC := false
		if radiance.ColorManagementEnabled() {
			var converted *image.RGBA
			var cp string
			if p.bytesPerSample == 2 {
				cmyk16 := buildPSDCMYK16(p)
				converted, cp = radiance.ApplyCMYK16ICC(cmyk16, width, height, data)
			} else {
				cmykImg := buildPSDCMYKImage(p)
				converted, cp = radiance.ApplyCMYKICC(cmykImg, data)
			}
			if converted != nil {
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
						o := x * 4
						if p.bytesPerSample == 2 {
							c := p.sample16(0, base+x)
							m := p.sample16(1, base+x)
							yv := p.sample16(2, base+x)
							k := p.sample16(3, base+x)
							r16 := (c*k + 32767) / 65535
							g16 := (m*k + 32767) / 65535
							b16 := (yv*k + 32767) / 65535
							a16 := uint32(65535)
							if hasA {
								a16 = p.sample16(4, base+x)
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
	case 9: // Lab (CIELAB D50: L*, a*, b* + optional alpha)
		if p.useCh < 3 {
			return nil, false, 0, fmt.Errorf("psd: Lab image has only %d channels", p.useCh)
		}
		hasA := p.mergedHasTransparency && p.useCh >= 4
		runRowsRange(height, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := out.Pix[y*out.Stride:]
				base := y * width
				for x := 0; x < width; x++ {
					var L, aCh, bCh float64
					if p.bytesPerSample == 2 {
						L = float64(p.sample16(0, base+x)) * (100.0 / 65535.0)
						aCh = float64(p.sample16(1, base+x))/256.0 - 128.0
						bCh = float64(p.sample16(2, base+x))/256.0 - 128.0
					} else {
						L = float64(p.sample8(0, base+x)) * (100.0 / 255.0)
						aCh = float64(p.sample8(1, base+x)) - 128.0
						bCh = float64(p.sample8(2, base+x)) - 128.0
					}
					sr, sg, sb := labD50ToSRGBFloat(L, aCh, bCh)
					d := float64(bayer4[(y&3)*4+(x&3)])/16.0 - 0.5
					r := uint8(min(max(math.Floor(sr*255.0+0.5+d), 0), 255))
					g := uint8(min(max(math.Floor(sg*255.0+0.5+d), 0), 255))
					b := uint8(min(max(math.Floor(sb*255.0+0.5+d), 0), 255))
					a := uint8(255)
					if hasA {
						a = p.sample8(3, base+x)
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

func buildPSDCMYK16(p *psdDecoded) []uint16 {
	width, height := p.width, p.height
	out := make([]uint16, width*height*4)
	runRowsRange(height, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row := out[y*width*4 : (y+1)*width*4]
			base := y * width
			for x := 0; x < width; x++ {
				o := x * 4
				row[o+0] = uint16(65535 - p.sample16(0, base+x))
				row[o+1] = uint16(65535 - p.sample16(1, base+x))
				row[o+2] = uint16(65535 - p.sample16(2, base+x))
				row[o+3] = uint16(65535 - p.sample16(3, base+x))
			}
		}
	})
	return out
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
	case 1, 8: // Grayscale / Duotone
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
		if p.bytesPerSample == 2 {
			cmyk16 := buildPSDCMYK16(p)
			out := radiance.ConvertCMYK16ToSRGB16(cmyk16, width, height, radiance.ExtractICC(data))
			if out == nil {
				out = image.NewNRGBA64(image.Rect(0, 0, width, height))
				runRowsRange(height, func(y0, y1 int) {
					for y := y0; y < y1; y++ {
						row := out.Pix[y*out.Stride:]
						base := y * width
						for x := 0; x < width; x++ {
							c := p.sample16(0, base+x)
							m := p.sample16(1, base+x)
							yv := p.sample16(2, base+x)
							k := p.sample16(3, base+x)
							o := x * 8
							binary.BigEndian.PutUint16(row[o+0:], uint16((c*k+32767)/65535))
							binary.BigEndian.PutUint16(row[o+2:], uint16((m*k+32767)/65535))
							binary.BigEndian.PutUint16(row[o+4:], uint16((yv*k+32767)/65535))
							binary.BigEndian.PutUint16(row[o+6:], 65535)
						}
					}
				})
			}
			if hasA {
				runRowsRange(height, func(y0, y1 int) {
					for y := y0; y < y1; y++ {
						row := out.Pix[y*out.Stride:]
						base := y * width
						for x := 0; x < width; x++ {
							a16 := p.sample16(4, base+x)
							if a16 < 65535 {
								o := x * 8
								r16 := uint32(binary.BigEndian.Uint16(row[o+0:]))
								g16 := uint32(binary.BigEndian.Uint16(row[o+2:]))
								b16 := uint32(binary.BigEndian.Uint16(row[o+4:]))
								binary.BigEndian.PutUint16(row[o+0:], psdUnmatteStraight16(r16, a16, p.isWhiteMatted))
								binary.BigEndian.PutUint16(row[o+2:], psdUnmatteStraight16(g16, a16, p.isWhiteMatted))
								binary.BigEndian.PutUint16(row[o+4:], psdUnmatteStraight16(b16, a16, p.isWhiteMatted))
								binary.BigEndian.PutUint16(row[o+6:], uint16(a16))
							}
						}
					}
				})
			}
			return out, nil
		}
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

	case 9: // Lab -> sRGB (preserving 16-bit precision for 16-bit Lab PSDs)
		if p.useCh < 3 {
			return nil, fmt.Errorf("psd: Lab image has only %d channels", p.useCh)
		}
		hasA := p.mergedHasTransparency && p.useCh >= 4
		if p.bytesPerSample == 2 {
			out := image.NewNRGBA64(image.Rect(0, 0, width, height))
			runRowsRange(height, func(y0, y1 int) {
				for y := y0; y < y1; y++ {
					row := out.Pix[y*out.Stride:]
					base := y * width
					for x := 0; x < width; x++ {
						L := float64(p.sample16(0, base+x)) * (100.0 / 65535.0)
						aCh := float64(p.sample16(1, base+x))/256.0 - 128.0
						bCh := float64(p.sample16(2, base+x))/256.0 - 128.0
						sr, sg, sb := labD50ToSRGBFloat(L, aCh, bCh)
						r16 := uint32(min(max(math.Round(sr*65535.0), 0), 65535))
						g16 := uint32(min(max(math.Round(sg*65535.0), 0), 65535))
						b16 := uint32(min(max(math.Round(sb*65535.0), 0), 65535))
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
					L := float64(p.sample8(0, base+x)) * (100.0 / 255.0)
					aCh := float64(p.sample8(1, base+x)) - 128.0
					bCh := float64(p.sample8(2, base+x)) - 128.0
					sr, sg, sb := labD50ToSRGBFloat(L, aCh, bCh)
					r := uint8(min(max(math.Round(sr*255.0), 0), 255))
					g := uint8(min(max(math.Round(sg*255.0), 0), 255))
					b := uint8(min(max(math.Round(sb*255.0), 0), 255))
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
	var tmp []byte
	if bytesPerSample == 4 {
		tmp = make([]byte, rowBytes)
	}
	for y := 0; y < height; y++ {
		row := plane[y*rowBytes : (y+1)*rowBytes]
		switch bytesPerSample {
		case 1:
			for x := 1; x < width; x++ {
				row[x] += row[x-1]
			}
		case 2:
			for x := 1; x < width; x++ {
				prev := binary.BigEndian.Uint16(row[(x-1)*2 : x*2])
				cur := binary.BigEndian.Uint16(row[x*2 : (x+1)*2])
				binary.BigEndian.PutUint16(row[x*2:(x+1)*2], prev+cur)
			}
		case 4:
			// Photoshop 32-bit ZIP+Prediction stores byte-lane de-interleaved big-endian float32s
			// with horizontal byte delta coding across the entire row.
			for i := 1; i < rowBytes; i++ {
				row[i] += row[i-1]
			}
			copy(tmp, row)
			for x := 0; x < width; x++ {
				row[x*4+0] = tmp[x]
				row[x*4+1] = tmp[width+x]
				row[x*4+2] = tmp[2*width+x]
				row[x*4+3] = tmp[3*width+x]
			}
		}
	}
}
