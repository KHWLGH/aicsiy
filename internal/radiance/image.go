// Package radiance stores scene-linear RGB in sRGB primaries. One unit is
// reference white (203 cd/m² for PQ/HLG interchange).
package radiance

import (
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"math"
	"runtime"
	"sync"
)

const White = 203.0

// Image planes hold premultiplied light. An absent alpha plane means opaque.
type Image struct {
	W, H, Depth int
	R, G, B, A  []float32
	SDRSource   bool
}

func New(w, h int) *Image {
	n := w * h
	return &Image{
		W: w, H: h, Depth: 32,
		R: make([]float32, n),
		G: make([]float32, n),
		B: make([]float32, n),
		A: make([]float32, n),
	}
}

func (im *Image) Bounds() image.Rectangle { return image.Rect(0, 0, im.W, im.H) }
func (im *Image) ColorModel() color.Model { return color.NRGBA64Model }

func (im *Image) Alpha(i int) float64 {
	if im.A == nil {
		return 1
	}
	return Clamp(float64(im.A[i]))
}

func (im *Image) Straight(i int) (r, g, b, a float64) {
	a = im.Alpha(i)
	if a == 0 {
		return
	}
	return float64(im.R[i]) / a, float64(im.G[i]) / a, float64(im.B[i]) / a, a
}

func (im *Image) Set(i int, r, g, b, a float64) {
	im.R[i], im.G[i], im.B[i] = float32(r*a), float32(g*a), float32(b*a)
	if im.A == nil {
		if a == 1 {
			return
		}
		im.A = make([]float32, len(im.R))
		for j := range im.A {
			im.A[j] = 1
		}
	}
	im.A[i] = float32(a)
}

func Clamp(v float64) float64 {
	if !(v > 0) {
		return 0
	}
	return min(v, 1)
}

func SRGB(v float64) float64 {
	if v <= 0.0031308 {
		return 12.92 * v
	}
	return 1.055*math.Pow(v, 1/2.4) - 0.055
}

func Linear(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func sanitizeHDRF64(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, -1) {
		return 0
	}
	if v > 1e15 {
		return 1e15
	}
	return v
}

func sanitizeHDRF32(v float32) float32 {
	if !(v > 0) {
		return 0
	}
	if v > 1e15 {
		return 1e15
	}
	return v
}

// LinearToSRGBByte maps linear [0..1] light to an 8-bit sRGB byte via the cached 8193-entry LUT.
func LinearToSRGBByte(v float32) uint8 {
	return srgbByteLUT()[srgbByteLUTIdx(v)]
}

func srgbByteLUTIdx(v float32) int {
	if !(v > 0) {
		return 0
	}
	if v >= 1 {
		return 8192
	}
	return int(v*8192 + 0.5)
}

// SDR maps scene-linear sRGB to [0..1] sRGB with a luminance-preserving Reinhard shoulder.
func SDR(r, g, b float64) (float64, float64, float64) {
	r, g, b = sanitizeHDRF64(r), sanitizeHDRF64(g), sanitizeHDRF64(b)
	k := 1 / (1 + max(0, 0.2126*r+0.7152*g+0.0722*b))
	return Clamp(SRGB(r * k)), Clamp(SRGB(g * k)), Clamp(SRGB(b * k))
}

func u16(v float64) uint16                { return uint16(Clamp(v)*65535 + 0.5) }
func (im *Image) At(x, y int) color.Color { return im.NRGBA64At(x, y) }

func (im *Image) RGBA64At(x, y int) color.RGBA64 {
	r, g, b, a := im.NRGBA64At(x, y).RGBA()
	return color.RGBA64{R: uint16(r), G: uint16(g), B: uint16(b), A: uint16(a)}
}

func (im *Image) NRGBA64At(x, y int) color.NRGBA64 {
	if !image.Pt(x, y).In(im.Bounds()) {
		return color.NRGBA64{}
	}
	r, g, b, a := im.Straight(y*im.W + x)
	r, g, b = SDR(r, g, b)
	return color.NRGBA64{R: u16(r), G: u16(g), B: u16(b), A: u16(a)}
}

// compressNegativeGamutRGB softly compresses out-of-gamut negative RGB channels toward the
// neutral luminance axis before clamping, preserving luminance and hue angle instead of hard clipping.
func compressNegativeGamutRGB(r, g, b float32) (float32, float32, float32) {
	minC := r
	if g < minC {
		minC = g
	}
	if b < minC {
		minC = b
	}
	if minC >= 0 {
		return r, g, b
	}
	lum := 0.2126*r + 0.7152*g + 0.0722*b
	if lum <= 0 {
		return 0, 0, 0
	}
	t := lum / (lum - minC)
	return max(float32(0), lum+(r-lum)*t), max(float32(0), lum+(g-lum)*t), max(float32(0), lum+(b-lum)*t)
}

func sanitizeHDRSignedF32(v float32) float32 {
	if math.IsNaN(float64(v)) {
		return 0
	}
	if math.IsInf(float64(v), 1) {
		return 65504
	}
	if math.IsInf(float64(v), -1) {
		return -65504
	}
	return v
}

// ToSDRNRGBA tone-maps a linear HDR Image into a standard 8-bit straight-alpha sRGB *image.NRGBA
// suitable for SDR-only OS targets such as Windows Desktop Wallpaper and the Photo Printing Wizard.
func (im *Image) ToSDRNRGBA() *image.NRGBA {
	if im == nil || im.W <= 0 || im.H <= 0 {
		return image.NewNRGBA(image.Rectangle{})
	}
	w, h := im.W, im.H
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	lut := srgbByteLUT()
	if im.A == nil {
		parallelRows(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				drow := out.Pix[y*out.Stride : y*out.Stride+w*4]
				base := y * w
				for x := 0; x < w; x++ {
					i := base + x
					r, g, b := compressNegativeGamutRGB(sanitizeHDRSignedF32(im.R[i]), sanitizeHDRSignedF32(im.G[i]), sanitizeHDRSignedF32(im.B[i]))
					k := 1 / (1 + 0.2126*r + 0.7152*g + 0.0722*b)
					o := x * 4
					drow[o+0] = lut[srgbByteLUTIdx(r*k)]
					drow[o+1] = lut[srgbByteLUTIdx(g*k)]
					drow[o+2] = lut[srgbByteLUTIdx(b*k)]
					drow[o+3] = 255
				}
			}
		})
		return out
	}
	parallelRows(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			drow := out.Pix[y*out.Stride : y*out.Stride+w*4]
			base := y * w
			for x := 0; x < w; x++ {
				i := base + x
				rawA := im.A[i]
				if !(rawA > 0) {
					continue
				}
				a := rawA
				if a > 1 {
					a = 1
				}
				invA := 1 / a
				r, g, b := compressNegativeGamutRGB(sanitizeHDRSignedF32(im.R[i]*invA), sanitizeHDRSignedF32(im.G[i]*invA), sanitizeHDRSignedF32(im.B[i]*invA))
				k := 1 / (1 + 0.2126*r + 0.7152*g + 0.0722*b)
				o := x * 4
				drow[o+0] = lut[srgbByteLUTIdx(r*k)]
				drow[o+1] = lut[srgbByteLUTIdx(g*k)]
				drow[o+2] = lut[srgbByteLUTIdx(b*k)]
				if a >= 0.9999 {
					drow[o+3] = 255
				} else {
					drow[o+3] = uint8(a*255 + 0.5)
				}
			}
		}
	})
	return out
}

// ToSDRPreview tone-maps and box-downsamples a linear HDR Image directly into a <=maxSide
// straight-alpha 8-bit sRGB *image.NRGBA without allocating a full-resolution 8-bit SDR buffer.
func ToSDRPreview(im *Image, maxSide int) *image.NRGBA {
	if im == nil || im.W <= 0 || im.H <= 0 {
		return image.NewNRGBA(image.Rectangle{})
	}
	if maxSide <= 0 || (im.W <= maxSide && im.H <= maxSide) {
		return im.ToSDRNRGBA()
	}
	var dw, dh int
	if im.W >= im.H {
		dw = maxSide
		dh = max(1, (im.H*maxSide+im.W/2)/im.W)
	} else {
		dh = maxSide
		dw = max(1, (im.W*maxSide+im.H/2)/im.H)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	lut := srgbByteLUT()
	scaleX := float64(im.W) / float64(dw)
	scaleY := float64(im.H) / float64(dh)
	parallelRows(dh, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sy0 := int(float64(y) * scaleY)
			sy1 := min(im.H, max(sy0+1, int(float64(y+1)*scaleY)))
			stepY := max(1, (sy1-sy0)/4)
			drow := dst.Pix[y*dst.Stride : y*dst.Stride+dw*4]
			for x := 0; x < dw; x++ {
				sx0 := int(float64(x) * scaleX)
				sx1 := min(im.W, max(sx0+1, int(float64(x+1)*scaleX)))
				stepX := max(1, (sx1-sx0)/4)
				var sr, sg, sb, sa float32
				var cnt float32
				for sy := sy0; sy < sy1; sy += stepY {
					rowOff := sy * im.W
					for sx := sx0; sx < sx1; sx += stepX {
						i := rowOff + sx
						sr += sanitizeHDRSignedF32(im.R[i])
						sg += sanitizeHDRSignedF32(im.G[i])
						sb += sanitizeHDRSignedF32(im.B[i])
						if im.A != nil {
							a := im.A[i]
							if a > 0 {
								if a > 1 {
									a = 1
								}
								sa += a
							}
						} else {
							sa += 1
						}
						cnt++
					}
				}
				if cnt <= 0 || sa <= 0 {
					continue
				}
				invA := 1.0 / sa
				r, g, b := compressNegativeGamutRGB(sr*invA, sg*invA, sb*invA)
				k := 1 / (1 + 0.2126*r + 0.7152*g + 0.0722*b)
				o := x * 4
				drow[o+0] = lut[srgbByteLUTIdx(r*k)]
				drow[o+1] = lut[srgbByteLUTIdx(g*k)]
				drow[o+2] = lut[srgbByteLUTIdx(b*k)]
				avgA := sa / cnt
				if avgA >= 0.9999 {
					drow[o+3] = 255
				} else {
					drow[o+3] = uint8(avgA*255 + 0.5)
				}
			}
		}
	})
	return dst
}

const (
	m1 = 2610.0 / 16384
	m2 = 2523.0 / 32
	c1 = 3424.0 / 4096
	c2 = 2413.0 / 128
	c3 = 2392.0 / 128
)

func PQToLinear(v float64) float64 {
	p := math.Pow(Clamp(v), 1/m2)
	return 10000 / White * math.Pow(max(p-c1, 0)/(c2-c3*p), 1/m1)
}

func ToPQ(v float64) float64 {
	p := math.Pow(Clamp(v*White/10000), m1)
	return math.Pow((c1+c2*p)/(1+c3*p), m2)
}

func hlgInvOETF(v float64) float64 {
	if v <= 0.5 {
		return v * v / 3
	}
	return (math.Exp((v-0.55991073)/0.17883277) + 0.28466892) / 12
}

var decodePQTable = sync.OnceValue(func() *[65536]float32 {
	var table [65536]float32
	for i := range table {
		table[i] = float32(PQToLinear(float64(i) / 65535))
	}
	return &table
})

var decodeHLGTable = sync.OnceValue(func() *[65536]float32 {
	var table [65536]float32
	for i := range table {
		table[i] = float32(hlgInvOETF(float64(i) / 65535))
	}
	return &table
})

// srgbByteLUT maps linear [0..1] (quantized to 8192 steps) to 8-bit sRGB with zero math.Pow calls.
var srgbByteLUT = sync.OnceValue(func() *[8193]uint8 {
	var lut [8193]uint8
	for i := range lut {
		lut[i] = uint8(Clamp(SRGB(float64(i)/8192.0))*255.0 + 0.5)
	}
	return &lut
})

var hlgScaleTable = sync.OnceValue(func() *[4097]float32 {
	var table [4097]float32
	for i := range table {
		table[i] = float32((1000.0 / White) * math.Pow(float64(i)/4096.0, 0.2))
	}
	return &table
})

var pqEncode16Table = sync.OnceValue(func() *[65536]uint16 {
	var table [65536]uint16
	for i := range table {
		v := float64(i) / 65535.0
		table[i] = u16(ToPQ(v * v * (10000.0 / White)))
	}
	return &table
})

var proxyPQTable = sync.OnceValue(func() *[65536]float32 {
	var table [65536]float32
	for i := range table {
		v := float64(i) / 65535
		table[i] = float32(ToPQ(v * v * (10000 / White)))
	}
	return &table
})

func parallelRows(h int, fn func(y0, y1 int)) {
	if h <= 0 {
		return
	}
	workers := min(runtime.GOMAXPROCS(0), max(1, h/32))
	if workers <= 1 {
		fn(0, h)
		return
	}
	rows := (h + workers - 1) / workers
	var wg sync.WaitGroup
	for y0 := 0; y0 < h; y0 += rows {
		y1 := min(h, y0+rows)
		wg.Add(1)
		go func(a, b int) {
			defer wg.Done()
			fn(a, b)
		}(y0, y1)
	}
	wg.Wait()
}

// ToSDRRGBA tone-maps a linear radiance.Image into a premultiplied 8-bit RGBA buffer
// in parallel using LUTs (zero per-pixel math.Pow calls).
func ToSDRRGBA(im *Image) *image.RGBA {
	if im == nil {
		return nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, im.W, im.H))
	return ToSDRRGBAInto(im, dst)
}

// ToSDRRGBAInto tone-maps im into a pre-allocated zero-origin *image.RGBA matching im's size.
func ToSDRRGBAInto(im *Image, dst *image.RGBA) *image.RGBA {
	if im == nil || dst == nil {
		return nil
	}
	w, h := im.W, im.H
	lut := srgbByteLUT()
	if im.A == nil {
		parallelRows(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := dst.Pix[y*dst.Stride : y*dst.Stride+w*4]
				base := y * w
				for x := 0; x < w; x++ {
					i := base + x
					r, g, b := compressNegativeGamutRGB(sanitizeHDRSignedF32(im.R[i]), sanitizeHDRSignedF32(im.G[i]), sanitizeHDRSignedF32(im.B[i]))
					k := 1 / (1 + 0.2126*r + 0.7152*g + 0.0722*b)
					o := x * 4
					row[o+0] = lut[srgbByteLUTIdx(r*k)]
					row[o+1] = lut[srgbByteLUTIdx(g*k)]
					row[o+2] = lut[srgbByteLUTIdx(b*k)]
					row[o+3] = 255
				}
			}
		})
		return dst
	}

	parallelRows(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row := dst.Pix[y*dst.Stride : y*dst.Stride+w*4]
			base := y * w
			for x := 0; x < w; x++ {
				i := base + x
				rawA := im.A[i]
				if !(rawA > 0) {
					clear(row[4*x : 4*x+4])
					continue
				}
				a := rawA
				if a > 1 {
					a = 1
				}
				invA := 1 / a
				r, g, b := compressNegativeGamutRGB(sanitizeHDRSignedF32(im.R[i]*invA), sanitizeHDRSignedF32(im.G[i]*invA), sanitizeHDRSignedF32(im.B[i]*invA))
				k := 1 / (1 + 0.2126*r + 0.7152*g + 0.0722*b)
				sr := lut[srgbByteLUTIdx(r*k)]
				sg := lut[srgbByteLUTIdx(g*k)]
				sb := lut[srgbByteLUTIdx(b*k)]
				if a >= 0.9999 {
					row[4*x], row[4*x+1], row[4*x+2], row[4*x+3] = sr, sg, sb, 255
				} else {
					ab := uint8(a*255 + 0.5)
					row[4*x] = uint8((uint32(sr)*uint32(ab) + 127) / 255)
					row[4*x+1] = uint8((uint32(sg)*uint32(ab) + 127) / 255)
					row[4*x+2] = uint8((uint32(sb)*uint32(ab) + 127) / 255)
					row[4*x+3] = ab
				}
			}
		}
	})
	return dst
}

// CICPToSDRRGBA tone-maps a PQ (transfer=16) or HLG (transfer=18) image directly to
// premultiplied 8-bit SDR RGBA in parallel using LUTs without allocating float32 planes.
func CICPToSDRRGBA(src image.Image, primaries, transfer uint16) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if w <= 0 || h <= 0 {
		return dst
	}
	var trLUT *[65536]float32
	if transfer == 16 {
		trLUT = decodePQTable()
	} else {
		trLUT = decodeHLGTable()
	}
	srgbLUT := srgbByteLUT()
	isHLG := transfer == 18
	var hlgScale *[4097]float32
	if isHLG {
		hlgScale = hlgScaleTable()
	}

	toneMapPixel := func(r16, g16, b16, a16 uint16, row []byte, off int) {
		if a16 == 0 {
			clear(row[off : off+4])
			return
		}
		r, g, bl := trLUT[r16], trLUT[g16], trLUT[b16]
		switch primaries {
		case 9:
			r, g, bl = 1.660491*r-.587641*g-.072850*bl, -.124550*r+1.132900*g-.008349*bl, -.018151*r-.100579*g+1.118730*bl
		case 12:
			r, g, bl = 1.22494018*r-.22494018*g, -.04205695*r+1.04205695*g, -.01963755*r-.07863605*g+1.09827360*bl
		}
		if isHLG {
			lum := max(float32(0), 0.2126*r+0.7152*g+0.0722*bl)
			if lum > 0 {
				var scale float32
				if lum <= 1 {
					scale = hlgScale[int(lum*4096.0+0.5)]
				} else {
					scale = float32((1000.0 / White) * math.Pow(float64(lum), 0.2))
				}
				r, g, bl = r*scale, g*scale, bl*scale
			}
		}
		r, g, bl = compressNegativeGamutRGB(r, g, bl)
		k := 1 / (1 + 0.2126*r + 0.7152*g + 0.0722*bl)
		sr := srgbLUT[min(int(r*k*8192+0.5), 8192)]
		sg := srgbLUT[min(int(g*k*8192+0.5), 8192)]
		sb := srgbLUT[min(int(bl*k*8192+0.5), 8192)]
		if a16 == 65535 {
			row[off], row[off+1], row[off+2], row[off+3] = sr, sg, sb, 255
		} else {
			ab := uint8((uint32(a16) + 128) / 257)
			row[off] = uint8((uint32(sr)*uint32(ab) + 127) / 255)
			row[off+1] = uint8((uint32(sg)*uint32(ab) + 127) / 255)
			row[off+2] = uint8((uint32(sb)*uint32(ab) + 127) / 255)
			row[off+3] = ab
		}
	}

	switch im := src.(type) {
	case *image.NRGBA64:
		baseX, baseY := b.Min.X-im.Rect.Min.X, b.Min.Y-im.Rect.Min.Y
		parallelRows(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				srow := im.Pix[(baseY+y)*im.Stride+baseX*8:]
				drow := dst.Pix[y*dst.Stride:]
				_ = srow[w*8-1]
				_ = drow[w*4-1]
				for x := 0; x < w; x++ {
					si := x * 8
					r16 := uint16(srow[si])<<8 | uint16(srow[si+1])
					g16 := uint16(srow[si+2])<<8 | uint16(srow[si+3])
					b16 := uint16(srow[si+4])<<8 | uint16(srow[si+5])
					a16 := uint16(srow[si+6])<<8 | uint16(srow[si+7])
					toneMapPixel(r16, g16, b16, a16, drow, x*4)
				}
			}
		})
	case *image.RGBA64:
		baseX, baseY := b.Min.X-im.Rect.Min.X, b.Min.Y-im.Rect.Min.Y
		parallelRows(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				srow := im.Pix[(baseY+y)*im.Stride+baseX*8:]
				drow := dst.Pix[y*dst.Stride:]
				_ = srow[w*8-1]
				_ = drow[w*4-1]
				for x := 0; x < w; x++ {
					si := x * 8
					r16 := uint32(srow[si])<<8 | uint32(srow[si+1])
					g16 := uint32(srow[si+2])<<8 | uint32(srow[si+3])
					b16 := uint32(srow[si+4])<<8 | uint32(srow[si+5])
					a16 := uint32(srow[si+6])<<8 | uint32(srow[si+7])
					if a16 > 0 && a16 < 65535 {
						r16 = min((r16*65535+a16/2)/a16, 65535)
						g16 = min((g16*65535+a16/2)/a16, 65535)
						b16 = min((b16*65535+a16/2)/a16, 65535)
					}
					toneMapPixel(uint16(r16), uint16(g16), uint16(b16), uint16(a16), drow, x*4)
				}
			}
		})
	default:
		read := StraightSampler(src)
		parallelRows(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				sy := b.Min.Y + y
				for x := 0; x < w; x++ {
					p := read(b.Min.X+x, sy)
					toneMapPixel(p.R, p.G, p.B, p.A, drow, x*4)
				}
			}
		})
	}
	return dst
}

func (im *Image) PQProxy() *image.RGBA {
	dst := image.NewRGBA(im.Bounds())
	table := proxyPQTable()
	w := im.W
	parallelRows(im.H, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			for x := 0; x < w; x++ {
				i := y*w + x
				r, g, b, a := im.Straight(i)
				r, g, b = toBT2020(r, g, b)
				a255 := a * 255
				code := func(light float64) byte {
					idx := int(math.Sqrt(Clamp(light*(White/10000)))*65535 + 0.5)
					return byte(float64(table[idx])*a255 + 0.5)
				}
				dst.Pix[4*i] = code(r)
				dst.Pix[4*i+1] = code(g)
				dst.Pix[4*i+2] = code(b)
				dst.Pix[4*i+3] = byte(a255 + 0.5)
			}
		}
	})
	return dst
}

func toBT2020(r, g, b float64) (float64, float64, float64) {
	return .627404*r + .329283*g + .043313*b, .069097*r + .919540*g + .011362*b, .016391*r + .088013*g + .895595*b
}

// StraightSampler avoids boxing each high-depth pixel through color.Color.
func StraightSampler(src image.Image) func(int, int) color.NRGBA64 {
	switch im := src.(type) {
	case *image.NRGBA64:
		return im.NRGBA64At
	case *image.RGBA64:
		return func(x, y int) color.NRGBA64 {
			c := im.RGBA64At(x, y)
			if c.A == 0 {
				return color.NRGBA64{}
			}
			if c.A == 65535 {
				return color.NRGBA64{R: c.R, G: c.G, B: c.B, A: 65535}
			}
			a := uint32(c.A)
			return color.NRGBA64{
				R: uint16(min((uint32(c.R)*65535+a/2)/a, 65535)),
				G: uint16(min((uint32(c.G)*65535+a/2)/a, 65535)),
				B: uint16(min((uint32(c.B)*65535+a/2)/a, 65535)),
				A: c.A,
			}
		}
	case *image.NRGBA:
		return func(x, y int) color.NRGBA64 {
			c := im.NRGBAAt(x, y)
			return color.NRGBA64{
				R: uint16(c.R) * 257,
				G: uint16(c.G) * 257,
				B: uint16(c.B) * 257,
				A: uint16(c.A) * 257,
			}
		}
	case *image.RGBA:
		return func(x, y int) color.NRGBA64 {
			c := im.RGBAAt(x, y)
			if c.A == 0 {
				return color.NRGBA64{}
			}
			if c.A == 255 {
				return color.NRGBA64{R: uint16(c.R) * 257, G: uint16(c.G) * 257, B: uint16(c.B) * 257, A: 65535}
			}
			a := uint32(c.A)
			return color.NRGBA64{
				R: uint16(min((uint32(c.R)*65535+a/2)/a, 65535)),
				G: uint16(min((uint32(c.G)*65535+a/2)/a, 65535)),
				B: uint16(min((uint32(c.B)*65535+a/2)/a, 65535)),
				A: uint16(a * 257),
			}
		}
	case *image.Gray16:
		return func(x, y int) color.NRGBA64 {
			v := im.Gray16At(x, y).Y
			return color.NRGBA64{R: v, G: v, B: v, A: 65535}
		}
	case interface{ NRGBA64At(int, int) color.NRGBA64 }:
		return im.NRGBA64At
	}
	return func(x, y int) color.NRGBA64 {
		return color.NRGBA64Model.Convert(src.At(x, y)).(color.NRGBA64)
	}
}

// FromCICP converts a PQ (16) or HLG (18) image into scene-linear sRGB for high-precision export.
func FromCICP(src image.Image, primaries, transfer uint16) image.Image {
	if transfer != 16 && transfer != 18 {
		return src
	}
	b := src.Bounds()
	im := New(b.Dx(), b.Dy())
	im.Depth = 8
	switch src.ColorModel() {
	case color.NRGBA64Model, color.RGBA64Model, color.Gray16Model:
		im.Depth = 16
	}
	read := StraightSampler(src)
	var pq *[65536]float32
	var hlg *[65536]float32
	if transfer == 16 {
		pq = decodePQTable()
	} else {
		hlg = decodeHLGTable()
	}

	var anyTransparent bool
	var mu sync.Mutex
	parallelRows(im.H, func(y0, y1 int) {
		localTrans := false
		for y := y0; y < y1; y++ {
			for x := 0; x < im.W; x++ {
				p := read(b.Min.X+x, b.Min.Y+y)
				if p.A != 65535 {
					localTrans = true
				}
				var r, g, bl float64
				if transfer == 16 {
					r, g, bl = float64(pq[p.R]), float64(pq[p.G]), float64(pq[p.B])
				} else {
					r, g, bl = float64(hlg[p.R]), float64(hlg[p.G]), float64(hlg[p.B])
				}
				switch primaries {
				case 9:
					r, g, bl = 1.660491*r-.587641*g-.072850*bl, -.124550*r+1.132900*g-.008349*bl, -.018151*r-.100579*g+1.118730*bl
				case 12:
					r, g, bl = 1.22494018*r-.22494018*g, -.04205695*r+1.04205695*g, -.01963755*r-.07863605*g+1.09827360*bl
				}
				if transfer == 18 {
					k := 1000 / White * math.Pow(max(0, .2126*r+.7152*g+.0722*bl), .2)
					r, g, bl = r*k, g*k, bl*k
				}
				a := float64(p.A) / 65535
				i := y*im.W + x
				im.R[i], im.G[i], im.B[i] = float32(r*a), float32(g*a), float32(bl*a)
				im.A[i] = float32(a)
			}
		}
		if localTrans {
			mu.Lock()
			anyTransparent = true
			mu.Unlock()
		}
	})
	if !anyTransparent {
		im.A = nil
	}
	return im
}

// PQImage is a straight-alpha, BT.2020/PQ 16-bit interchange image.
func (im *Image) PQImage() *image.NRGBA64 {
	dst := image.NewNRGBA64(im.Bounds())
	table := pqEncode16Table()
	const scale = White / 10000.0
	w := im.W
	encode16 := func(light float64) uint16 {
		if !(light > 0) {
			return 0
		}
		n := light * scale
		if n >= 1 {
			return 65535
		}
		return table[int(math.Sqrt(n)*65535.0+0.5)]
	}
	parallelRows(im.H, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row := dst.Pix[y*dst.Stride:]
			for x := 0; x < w; x++ {
				r, g, b, a := im.Straight(y*w + x)
				r, g, b = toBT2020(r, g, b)
				rq, gq, bq, aq := encode16(r), encode16(g), encode16(b), u16(a)
				i := x * 8
				row[i], row[i+1] = uint8(rq>>8), uint8(rq)
				row[i+2], row[i+3] = uint8(gq>>8), uint8(gq)
				row[i+4], row[i+5] = uint8(bq>>8), uint8(bq)
				row[i+6], row[i+7] = uint8(aq>>8), uint8(aq)
			}
		}
	})
	return dst
}

func TagPNG(data []byte) []byte {
	if len(data) < 33 {
		return data
	}
	chunk := []byte{0, 0, 0, 4, 'c', 'I', 'C', 'P', 9, 16, 0, 1, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(chunk[12:], crc32.ChecksumIEEE(chunk[4:12]))
	out := make([]byte, 0, len(data)+16)
	out = append(out, data[:33]...)
	out = append(out, chunk...)
	return append(out, data[33:]...)
}

func PNGColor(data []byte) (uint16, uint16) {
	for p := 8; p+12 <= len(data); {
		n := int64(binary.BigEndian.Uint32(data[p:]))
		if n > int64(len(data)-p-12) {
			break
		}
		switch string(data[p+4 : p+8]) {
		case "IDAT":
			return 0, 0
		case "cICP":
			if n == 4 && data[p+10] == 0 && data[p+11] == 1 && crc32.ChecksumIEEE(data[p+4:p+12]) == binary.BigEndian.Uint32(data[p+12:]) {
				return uint16(data[p+8]), uint16(data[p+9])
			}
		}
		p += int(n) + 12
	}
	return 0, 0
}
