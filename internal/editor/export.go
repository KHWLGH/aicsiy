package editor

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"aicsiy/internal/platform"
	"aicsiy/internal/radiance"

	"github.com/gen2brain/gav1d/avif"
	"github.com/gen2brain/h265/heic"
	"github.com/gen2brain/h265/hevc"
	"github.com/gen2brain/jxl"
	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
)

var (
	exportLumaPool sync.Pool
	fastPNGZPool     sync.Pool
	fastPNGBufPool   sync.Pool
	fastPNGStripPool sync.Pool
	pngIDATTag     = []byte("IDAT")
	pngIDATCRC     = crc32.ChecksumIEEE(pngIDATTag)
	pngSignature   = []byte{137, 80, 78, 71, 13, 10, 26, 10}
	pngIENDChunk   = []byte{0, 0, 0, 0, 'I', 'E', 'N', 'D', 0xAE, 0x42, 0x60, 0x82}
)

func getExportLumaPlane(n int) *[]float32 {
	if v := exportLumaPool.Get(); v != nil {
		p := v.(*[]float32)
		if cap(*p) >= n {
			*p = (*p)[:n]
			return p
		}
	}
	s := make([]float32, n)
	return &s
}

func putExportLumaPlane(p *[]float32) {
	if p != nil && cap(*p) <= 32<<20 {
		exportLumaPool.Put(p)
	}
}

func isOpaque8BitAlpha(pix []byte, stride, w, h int) bool {
	if w <= 0 || h <= 0 {
		return true
	}
	const alphaMask = uint64(0xFF000000FF000000)
	checkRow := func(row []byte) bool {
		x := 0
		for ; x+8 <= w; x += 8 {
			o := x * 4
			v0 := binary.LittleEndian.Uint64(row[o:])
			v1 := binary.LittleEndian.Uint64(row[o+8:])
			v2 := binary.LittleEndian.Uint64(row[o+16:])
			v3 := binary.LittleEndian.Uint64(row[o+24:])
			if (v0 & v1 & v2 & v3 & alphaMask) != alphaMask {
				return false
			}
		}
		for ; x+2 <= w; x += 2 {
			if (binary.LittleEndian.Uint64(row[x*4:]) & alphaMask) != alphaMask {
				return false
			}
		}
		if x < w && row[x*4+3] != 0xFF {
			return false
		}
		return true
	}
	rowBytes := w * 4
	if w*h < 262144 {
		for y := range h {
			if !checkRow(pix[y*stride : y*stride+rowBytes]) {
				return false
			}
		}
		return true
	}
	var notOpaque atomic.Bool
	parallelExportRows(w, h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			if notOpaque.Load() {
				return
			}
			if !checkRow(pix[y*stride : y*stride+rowBytes]) {
				notOpaque.Store(true)
				return
			}
		}
	})
	return !notOpaque.Load()
}

var exportU8ToF64 = func() [256]float64 {
	var lut [256]float64
	for i := range lut {
		lut[i] = float64(i) / 255.0
	}
	return lut
}()

// RenderEdited synthesizes the final high-resolution output image using the exact
// same discrete rotation, mirror flip, anti-black-corner homography (straighten + perspective),
// crop, spatial detail (clarity/sharpness), and EvalGradeSRGBWithLUT pipeline as our 120Hz Kage GPU shader.
func RenderEdited(src image.Image, recipe Recipe, rotation90 int, annotations []Annotation) *image.NRGBA {
	if src == nil {
		return nil
	}
	return toNRGBA(RenderOutput(src, recipe, rotation90, annotations))
}

func srgbToBT2020F64(r, g, b float64) (float64, float64, float64) {
	return 0.627404*r + 0.329283*g + 0.043313*b,
		0.069097*r + 0.919540*g + 0.011362*b,
		0.016391*r + 0.088013*g + 0.895595*b
}

func bt2020ToSRGBF64(r, g, b float64) (float64, float64, float64) {
	return 1.660491*r - 0.587641*g - 0.072850*b,
		-0.124550*r + 1.132900*g - 0.008349*b,
		-0.018151*r - 0.100579*g + 1.118730*b
}

// RenderOutput retains the working precision through geometry, grading and export.
func RenderOutput(src image.Image, recipe Recipe, rotation90 int, annotations []Annotation) image.Image {
	if src == nil {
		return nil
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return src
	}
	if rotation90%360 == 0 && !recipe.IsModified() && len(annotations) == 0 {
		return src
	}
	rot := ((rotation90 % 360) + 360) % 360
	rotSteps := rot / 90

	// Oriented image dimensions before cropping
	ow, oh := sw, sh
	if rotSteps == 1 || rotSteps == 3 {
		ow, oh = sh, sw
	}

	crop := recipe.Crop
	crop.Clamp()
	cropW := max(int(math.Round(float64(ow)*crop.Width())), 1)
	cropH := max(int(math.Round(float64(oh)*crop.Height())), 1)
	outW, outH := recipe.EffectiveOutputSize(cropW, cropH)

	// Source-space downscale ratios (swapped on 90/270 deg rotation to align with source axes).
	scaleX := float64(cropW) / float64(outW)
	scaleY := float64(cropH) / float64(outH)
	if rotSteps == 1 || rotSteps == 3 {
		scaleX, scaleY = scaleY, scaleX
	}
	aspect := float64(ow) / float64(oh)
	hasWarp := math.Abs(recipe.StraightenDeg) > 0.005 || recipe.HasPerspectiveEdits()
	useNearest := recipe.ResizeNearest && (recipe.HasResizeEdits() || !crop.IsFull() || hasWarp)
	downscale := !useNearest && (scaleX > 1.05 || scaleY > 1.05)
	useCatmullRom := !useNearest && !downscale && (recipe.HasResizeEdits() || hasWarp)

	bounds := image.Rect(0, 0, outW, outH)
	var dst image.Image
	var sample, sampleBilin func(x, y float64) (float64, float64, float64, float64)
	var write func(x, y int, r, g, b, a float64)
	var input, out8 *image.NRGBA
	linear, isHDR := src.(*radiance.Image)
	deep := src.ColorModel() == color.NRGBA64Model || src.ColorModel() == color.RGBA64Model || src.ColorModel() == color.Gray16Model
	switch {
	case isHDR:
		out := radiance.New(outW, outH)
		dst = out
		sampleBilin = wideSampler(sw, sh, linear.Straight)
		switch {
		case useNearest:
			sample = wideNearestSampler(sw, sh, linear.Straight)
		case downscale:
			sample = wideDownscaleSampler(sw, sh, linear.Straight, scaleX, scaleY, true)
		case useCatmullRom:
			sample = wideCatmullRomSampler(sw, sh, linear.Straight, true)
		default:
			sample = sampleBilin
		}
		write = func(x, y int, r, g, b, a float64) { out.Set(y*outW+x, r, g, b, a) }
	case deep:
		out := image.NewNRGBA64(bounds)
		dst = out
		read := radiance.StraightSampler(src)
		readPix := func(i int) (float64, float64, float64, float64) {
			p := read(sb.Min.X+i%sw, sb.Min.Y+i/sw)
			return float64(p.R) / 65535, float64(p.G) / 65535, float64(p.B) / 65535, float64(p.A) / 65535
		}
		sampleBilin = wideSampler(sw, sh, readPix)
		switch {
		case useNearest:
			sample = wideNearestSampler(sw, sh, readPix)
		case downscale:
			sample = wideDownscaleSampler(sw, sh, readPix, scaleX, scaleY, false)
		case useCatmullRom:
			sample = wideCatmullRomSampler(sw, sh, readPix, false)
		default:
			sample = sampleBilin
		}
		write = func(x, y int, r, g, b, a float64) {
			o := y*out.Stride + x*8
			r16 := uint16(clamp01(r)*65535 + .5)
			g16 := uint16(clamp01(g)*65535 + .5)
			b16 := uint16(clamp01(b)*65535 + .5)
			a16 := uint16(clamp01(a)*65535 + .5)
			out.Pix[o+0], out.Pix[o+1] = uint8(r16>>8), uint8(r16)
			out.Pix[o+2], out.Pix[o+3] = uint8(g16>>8), uint8(g16)
			out.Pix[o+4], out.Pix[o+5] = uint8(b16>>8), uint8(b16)
			out.Pix[o+6], out.Pix[o+7] = uint8(a16>>8), uint8(a16)
		}
	default:
		input = toNRGBA(src)
		out8 = image.NewNRGBA(bounds)
		dst = out8
	}
	exposure := math.Exp2(recipe.Exposure)
	if isHDR {
		recipe.Exposure = 0
	}

	h0, h1, h2, _ := BuildUVHomography(recipe.StraightenDeg, recipe.PerspectiveV, recipe.PerspectiveH, aspect)

	hasGrade := recipe.HasColorEdits()
	hasSpotHeals := recipe.HasSpotHeals()
	hasDenoise := recipe.Denoise > 0.05
	hasGrain := recipe.Grain > 0.05
	hasSpatial := recipe.HasSpatialDetailEdits()
	hasSharpness := recipe.Sharpness > 0.05
	hasClarity := math.Abs(recipe.Clarity) > 0.05
	rClar := clampF(math.Min(float64(sw), float64(sh))*0.006, 1.5, 10.0)
	// IsFull also accepts small insets, which still require resampling.
	aligned := out8 != nil && !hasWarp && !hasSpotHeals && !hasDenoise && !hasGrain && !recipe.HasResizeEdits() && crop == FullCrop() && outW == ow && outH == oh

	var gradeEval GradeEvaluator
	if hasGrade {
		if out8 == nil {
			var curveLUT16 *CurveLUT16
			if recipe.HasCurveEdits() {
				built := BuildCurveLUT16(recipe)
				curveLUT16 = &built
			}
			gradeEval = NewGradeEvaluator16(recipe, curveLUT16)
		} else {
			var curveLUT *CurveLUT256
			if recipe.HasCurveEdits() {
				built := BuildCurveLUT256(recipe)
				curveLUT = &built
			}
			gradeEval = NewGradeEvaluator(recipe, curveLUT)
		}
	}

	mapOrientedToSrc := func(ou, ov float64) (float64, float64) {
		if recipe.FlipH {
			ou = 1.0 - ou
		}
		if recipe.FlipV {
			ov = 1.0 - ov
		}
		var srcU, srcV float64
		switch rotSteps {
		case 1:
			srcU, srcV = ov, 1.0-ou
		case 2:
			srcU, srcV = 1.0-ou, 1.0-ov
		case 3:
			srcU, srcV = 1.0-ov, ou
		default:
			srcU, srcV = ou, ov
		}
		return srcU*float64(sw) - 0.5, srcV*float64(sh) - 0.5
	}
	sampleOriented := func(ou, ov float64) (float64, float64, float64, float64) {
		sx, sy := mapOrientedToSrc(ou, ov)
		if out8 != nil {
			return sampleBilinearNRGBA(input, sx, sy)
		}
		return sampleBilin(sx, sy)
	}
	sampleRGBForDenoise := func(x, y, headroom float64) [3]float64 {
		var nr, ng, nb, na float64
		if out8 != nil {
			nr, ng, nb, na = sampleBilinearNRGBA(input, x, y)
		} else {
			nr, ng, nb, na = sampleBilin(x, y)
		}
		if na <= 0.0001 {
			return [3]float64{}
		}
		if isHDR {
			nr, ng, nb = srgbToBT2020F64(nr*exposure, ng*exposure, nb*exposure)
			nr, ng, nb = radiance.SRGB(max(0, nr/headroom)), radiance.SRGB(max(0, ng/headroom)), radiance.SRGB(max(0, nb/headroom))
		}
		return [3]float64{nr, ng, nb}
	}
	sampleLumaAt := func(x, y, headroom float64) float64 {
		nr, ng, nb, na := sampleBilin(x, y)
		if na <= 0.0001 {
			return 0
		}
		if isHDR {
			nr, ng, nb = srgbToBT2020F64(nr*exposure, ng*exposure, nb*exposure)
			nr, ng, nb = radiance.SRGB(max(0, nr/headroom)), radiance.SRGB(max(0, ng/headroom)), radiance.SRGB(max(0, nb/headroom))
		}
		return 0.2126*nr + 0.7152*ng + 0.0722*nb
	}

	workers := runtime.GOMAXPROCS(0)
	if workers > outH {
		workers = outH
	}
	if workers < 1 {
		workers = 1
	}

	// When downscaling with Sharpness/Clarity active, run spatial detail on the downscaled output
	// grid so center and neighbors share the exact same filter footprint (zero scale-mismatch halos).
	if downscale && hasGrade && hasSpatial {
		downBuf := make([]float32, outW*outH*4)
		var wg sync.WaitGroup
		rowsPerWorker := (outH + workers - 1) / workers
		for wi := 0; wi < workers; wi++ {
			yStart := wi * rowsPerWorker
			yEnd := min(yStart+rowsPerWorker, outH)
			if yStart >= yEnd {
				break
			}
			wg.Add(1)
			go func(y0, y1 int) {
				defer wg.Done()
				for oy := y0; oy < y1; oy++ {
					outV := (float64(oy) + 0.5) / float64(outH)
					v := crop.Top + outV*crop.Height()
					for ox := 0; ox < outW; ox++ {
						outU := (float64(ox) + 0.5) / float64(outW)
						u := crop.Left + outU*crop.Width()
						su, sv := u, v
						if hasWarp {
							su, sv = EvalUVHomography(h0, h1, h2, su, sv)
						}
						if su < 0 || su > 1 || sv < 0 || sv > 1 {
							continue
						}
						origSU, origSV := su, sv
						sx, sy := mapOrientedToSrc(origSU, origSV)
						var r, g, b, a float64
						if out8 != nil {
							r, g, b, a = sampleAreaNRGBA(input, sx, sy, scaleX, scaleY)
						} else {
							r, g, b, a = sample(sx, sy)
						}
						if hasSpotHeals {
							r, g, b, a = evalSpotHealsOriented(origSU, origSV, aspect, r, g, b, a, recipe.SpotHeals, sampleOriented, isHDR)
						}
						if isHDR {
							r, g, b = srgbToBT2020F64(r*exposure, g*exposure, b*exposure)
						}
						o := (oy*outW + ox) * 4
						downBuf[o+0], downBuf[o+1], downBuf[o+2], downBuf[o+3] = float32(r), float32(g), float32(b), float32(a)
					}
				}
			}(yStart, yEnd)
		}
		wg.Wait()

		rClarOut := clampF(math.Min(float64(outW), float64(outH))*0.006, 1.5, 10.0)
		downLumaAt := func(fx, fy, headroom float64) float64 {
			x0 := int(math.Floor(fx))
			y0 := int(math.Floor(fy))
			tx := fx - float64(x0)
			ty := fy - float64(y0)
			x1 := clampInt(x0+1, 0, outW-1)
			y1 := clampInt(y0+1, 0, outH-1)
			x0 = clampInt(x0, 0, outW-1)
			y0 = clampInt(y0, 0, outH-1)
			samplePt := func(px, py int) (float64, float64, float64, float64) {
				o := (py*outW + px) * 4
				return float64(downBuf[o]), float64(downBuf[o+1]), float64(downBuf[o+2]), float64(downBuf[o+3])
			}
			var r, g, b, a float64
			if tx == 0 && ty == 0 {
				r, g, b, a = samplePt(x0, y0)
			} else {
				r00, g00, b00, a00 := samplePt(x0, y0)
				r10, g10, b10, a10 := samplePt(x1, y0)
				r01, g01, b01, a01 := samplePt(x0, y1)
				r11, g11, b11, a11 := samplePt(x1, y1)
				w00 := (1 - tx) * (1 - ty) * a00
				w10 := tx * (1 - ty) * a10
				w01 := (1 - tx) * ty * a01
				w11 := tx * ty * a11
				a = w00 + w10 + w01 + w11
				if a > 1e-6 {
					invA := 1.0 / a
					r = (r00*w00 + r10*w10 + r01*w01 + r11*w11) * invA
					g = (g00*w00 + g10*w10 + g01*w01 + g11*w11) * invA
					b = (b00*w00 + b10*w10 + b01*w01 + b11*w11) * invA
				}
			}
			if a <= 0.0001 {
				return 0
			}
			if isHDR {
				r = radiance.SRGB(max(0, r/headroom))
				g = radiance.SRGB(max(0, g/headroom))
				b = radiance.SRGB(max(0, b/headroom))
			}
			return 0.2126*r + 0.7152*g + 0.0722*b
		}

		for wi := 0; wi < workers; wi++ {
			yStart := wi * rowsPerWorker
			yEnd := min(yStart+rowsPerWorker, outH)
			if yStart >= yEnd {
				break
			}
			wg.Add(1)
			go func(y0, y1 int) {
				defer wg.Done()
				for oy := y0; oy < y1; oy++ {
					outV := (float64(oy) + 0.5) / float64(outH)
					var row []byte
					if out8 != nil {
						row = out8.Pix[oy*out8.Stride:][:outW*4]
					}
					for ox := 0; ox < outW; ox++ {
						o := (oy*outW + ox) * 4
						r, g, b, a := float64(downBuf[o]), float64(downBuf[o+1]), float64(downBuf[o+2]), float64(downBuf[o+3])
						if a > 0.0001 {
							headroom := 1.0
							if isHDR {
								headroom = max(1, r, g, b)
								r = radiance.SRGB(max(0, r/headroom))
								g = radiance.SRGB(max(0, g/headroom))
								b = radiance.SRGB(max(0, b/headroom))
							}
							var lumCross, lumDiag float64
							fx, fy := float64(ox), float64(oy)
							if hasDenoise {
								readDownRGB := func(px, py int) [3]float64 {
									px = clampInt(px, 0, outW-1)
									py = clampInt(py, 0, outH-1)
									idx := (py*outW + px) * 4
									dr, dg, db, da := float64(downBuf[idx]), float64(downBuf[idx+1]), float64(downBuf[idx+2]), float64(downBuf[idx+3])
									if da <= 0.0001 {
										return [3]float64{}
									}
									if isHDR {
										return [3]float64{radiance.SRGB(max(0, dr/headroom)), radiance.SRGB(max(0, dg/headroom)), radiance.SRGB(max(0, db/headroom))}
									}
									return [3]float64{dr, dg, db}
								}
								nb := [8][3]float64{
									readDownRGB(ox-1, oy), readDownRGB(ox+1, oy),
									readDownRGB(ox, oy-1), readDownRGB(ox, oy+1),
									readDownRGB(ox-1, oy-1), readDownRGB(ox+1, oy-1),
									readDownRGB(ox-1, oy+1), readDownRGB(ox+1, oy+1),
								}
								r, g, b = ApplyDenoiseBilateralSRGB(r, g, b, nb, recipe.Denoise)
							}
							if hasSharpness {
								lumCross = 0.25 * (downLumaAt(fx-1, fy, headroom) + downLumaAt(fx+1, fy, headroom) + downLumaAt(fx, fy-1, headroom) + downLumaAt(fx, fy+1, headroom))
							}
							if hasClarity {
								lumDiag = 0.25 * (downLumaAt(fx-rClarOut, fy-rClarOut, headroom) + downLumaAt(fx+rClarOut, fy-rClarOut, headroom) + downLumaAt(fx-rClarOut, fy+rClarOut, headroom) + downLumaAt(fx+rClarOut, fy+rClarOut, headroom))
							}
							r, g, b = ApplySpatialDetailSRGB(r, g, b, lumCross, lumDiag, recipe.Clarity, recipe.Sharpness)
							r, g, b = gradeEval.Eval(r, g, b)
							r, g, b = ApplyVignetteSRGB(r, g, b, (float64(ox)+0.5)/float64(outW), outV, recipe.Vignette)
							if hasGrain {
								r, g, b = ApplyGrainSRGB(r, g, b, fx, fy, recipe.Grain)
							}
							if isHDR {
								r, g, b = bt2020ToSRGBF64(radiance.Linear(r)*headroom, radiance.Linear(g)*headroom, radiance.Linear(b)*headroom)
							}
						} else if isHDR {
							r, g, b = 0, 0, 0
						}
						if out8 != nil {
							p := row[ox*4:][:4]
							p[0] = uint8(clamp01(r)*255 + .5)
							p[1] = uint8(clamp01(g)*255 + .5)
							p[2] = uint8(clamp01(b)*255 + .5)
							p[3] = uint8(clamp01(a)*255 + .5)
						} else {
							write(ox, oy, r, g, b, a)
						}
					}
				}
			}(yStart, yEnd)
		}
		wg.Wait()
		if len(annotations) > 0 {
			applyOutputAnnotations(dst, crop, annotations)
		}
		return dst
	}

	var (
		lumaPlanePtr *[]float32
		lumaPlane    []float32
		allOpaque    bool
	)
	if aligned && hasGrade && hasSpatial {
		lumaPlanePtr = getExportLumaPlane(sw * sh)
		defer putExportLumaPlane(lumaPlanePtr)
		lumaPlane = *lumaPlanePtr
		var hasTrans atomic.Bool
		parallelExportRows(sw, sh, func(y0, y1 int) {
			localTrans := false
			for y := y0; y < y1; y++ {
				srow := input.Pix[y*input.Stride : y*input.Stride+sw*4]
				lrow := lumaPlane[y*sw : (y+1)*sw]
				for x := range sw {
					p := srow[x*4 : x*4+4]
					a := p[3]
					if a == 255 {
						lrow[x] = float32(0.2126*exportU8ToF64[p[0]] + 0.7152*exportU8ToF64[p[1]] + 0.0722*exportU8ToF64[p[2]])
					} else {
						localTrans = true
						if a == 0 {
							lrow[x] = 0
						} else {
							lrow[x] = float32(0.2126*exportU8ToF64[p[0]] + 0.7152*exportU8ToF64[p[1]] + 0.0722*exportU8ToF64[p[2]])
						}
					}
				}
			}
			if localTrans {
				hasTrans.Store(true)
			}
		})
		allOpaque = !hasTrans.Load()
	}

	var wg sync.WaitGroup
	rowsPerWorker := (outH + workers - 1) / workers

	for wi := 0; wi < workers; wi++ {
		yStart := wi * rowsPerWorker
		yEnd := min(yStart+rowsPerWorker, outH)
		if yStart >= yEnd {
			break
		}
		wg.Add(1)
		go func(y0, y1 int) {
			defer wg.Done()
			if aligned {
				renderAlignedNRGBARows(out8, input, recipe, rotSteps, gradeEval, hasGrade, rClar, lumaPlane, allOpaque, y0, y1)
				return
			}
			for oy := y0; oy < y1; oy++ {
				outV := (float64(oy) + 0.5) / float64(outH)
				v := crop.Top + outV*crop.Height()
				var row []byte
				if out8 != nil {
					row = out8.Pix[oy*out8.Stride:][:outW*4]
				}

				for ox := 0; ox < outW; ox++ {
					outU := (float64(ox) + 0.5) / float64(outW)
					u := crop.Left + outU*crop.Width()

					su, sv := u, v
					if hasWarp {
						su, sv = EvalUVHomography(h0, h1, h2, su, sv)
					}

					if su < 0 || su > 1 || sv < 0 || sv > 1 {
						continue
					}
					origSU, origSV := su, sv
					sx, sy := mapOrientedToSrc(origSU, origSV)
					if out8 != nil {
						var r, g, b, a float64
						if useNearest {
							r, g, b, a = sampleNearestNRGBA(input, sx, sy)
						} else if downscale {
							r, g, b, a = sampleAreaNRGBA(input, sx, sy, scaleX, scaleY)
						} else if useCatmullRom {
							r, g, b, a = sampleCatmullRomNRGBA(input, sx, sy)
						} else {
							r, g, b, a = sampleBilinearNRGBA(input, sx, sy)
						}
						if hasSpotHeals {
							r, g, b, a = evalSpotHealsOriented(origSU, origSV, aspect, r, g, b, a, recipe.SpotHeals, sampleOriented, false)
						}
						if a > 0.0001 && hasGrade {
							if hasDenoise {
								nb := [8][3]float64{
									sampleRGBForDenoise(sx-1, sy, 1), sampleRGBForDenoise(sx+1, sy, 1),
									sampleRGBForDenoise(sx, sy-1, 1), sampleRGBForDenoise(sx, sy+1, 1),
									sampleRGBForDenoise(sx-1, sy-1, 1), sampleRGBForDenoise(sx+1, sy-1, 1),
									sampleRGBForDenoise(sx-1, sy+1, 1), sampleRGBForDenoise(sx+1, sy+1, 1),
								}
								r, g, b = ApplyDenoiseBilateralSRGB(r, g, b, nb, recipe.Denoise)
							}
							if hasSharpness || hasClarity {
								var lumCross, lumDiag float64
								if hasSharpness {
									lumCross = 0.25 * (sampleExportLuma(input, sx-1, sy) + sampleExportLuma(input, sx+1, sy) + sampleExportLuma(input, sx, sy-1) + sampleExportLuma(input, sx, sy+1))
								}
								if hasClarity {
									lumDiag = sampleExportClarity(input, sx, sy, rClar)
								}
								if useCatmullRom {
									lum0 := 0.2126*r + 0.7152*g + 0.0722*b
									lumCenter := sampleExportLuma(input, sx, sy)
									r, g, b = applySpatialDetailWithCenterSRGB(r, g, b, lum0, lumCenter, lumCross, lumDiag, recipe.Clarity, recipe.Sharpness)
								} else {
									r, g, b = ApplySpatialDetailSRGB(r, g, b, lumCross, lumDiag, recipe.Clarity, recipe.Sharpness)
								}
							}
							r, g, b = gradeEval.Eval(r, g, b)
							r, g, b = ApplyVignetteSRGB(r, g, b, outU, outV, recipe.Vignette)
							if hasGrain {
								r, g, b = ApplyGrainSRGB(r, g, b, sx+0.5, sy+0.5, recipe.Grain)
							}
						}
						p := row[ox*4:][:4]
						p[0] = uint8(clamp01(r)*255 + .5)
						p[1] = uint8(clamp01(g)*255 + .5)
						p[2] = uint8(clamp01(b)*255 + .5)
						p[3] = uint8(clamp01(a)*255 + .5)
						continue
					}
					r, g, b, a := sample(sx, sy)
					if hasSpotHeals {
						r, g, b, a = evalSpotHealsOriented(origSU, origSV, aspect, r, g, b, a, recipe.SpotHeals, sampleOriented, isHDR)
					}
					if isHDR {
						r, g, b = r*exposure, g*exposure, b*exposure
					}
					if a > 0.0001 && hasGrade {
						headroom := 1.0
						if isHDR {
							r, g, b = srgbToBT2020F64(r, g, b)
							headroom = max(1, r, g, b)
							r, g, b = radiance.SRGB(max(0, r/headroom)), radiance.SRGB(max(0, g/headroom)), radiance.SRGB(max(0, b/headroom))
						}
						if hasDenoise {
							nb := [8][3]float64{
								sampleRGBForDenoise(sx-1, sy, headroom), sampleRGBForDenoise(sx+1, sy, headroom),
								sampleRGBForDenoise(sx, sy-1, headroom), sampleRGBForDenoise(sx, sy+1, headroom),
								sampleRGBForDenoise(sx-1, sy-1, headroom), sampleRGBForDenoise(sx+1, sy-1, headroom),
								sampleRGBForDenoise(sx-1, sy+1, headroom), sampleRGBForDenoise(sx+1, sy+1, headroom),
							}
							r, g, b = ApplyDenoiseBilateralSRGB(r, g, b, nb, recipe.Denoise)
						}
						if hasSharpness || hasClarity {
							var lumCross, lumDiag float64
							if hasSharpness {
								lumCross = 0.25 * (sampleLumaAt(sx-1, sy, headroom) + sampleLumaAt(sx+1, sy, headroom) + sampleLumaAt(sx, sy-1, headroom) + sampleLumaAt(sx, sy+1, headroom))
							}
							if hasClarity {
								lumDiag = 0.25 * (sampleLumaAt(sx-rClar, sy-rClar, headroom) + sampleLumaAt(sx+rClar, sy-rClar, headroom) + sampleLumaAt(sx-rClar, sy+rClar, headroom) + sampleLumaAt(sx+rClar, sy+rClar, headroom))
							}
							if useCatmullRom {
								lum0 := 0.2126*r + 0.7152*g + 0.0722*b
								lumCenter := sampleLumaAt(sx, sy, headroom)
								r, g, b = applySpatialDetailWithCenterSRGB(r, g, b, lum0, lumCenter, lumCross, lumDiag, recipe.Clarity, recipe.Sharpness)
							} else {
								r, g, b = ApplySpatialDetailSRGB(r, g, b, lumCross, lumDiag, recipe.Clarity, recipe.Sharpness)
							}
						}
						r, g, b = gradeEval.Eval(r, g, b)
						r, g, b = ApplyVignetteSRGB(r, g, b, outU, outV, recipe.Vignette)
						if hasGrain {
							r, g, b = ApplyGrainSRGB(r, g, b, sx+0.5, sy+0.5, recipe.Grain)
						}
						if isHDR {
							r, g, b = bt2020ToSRGBF64(radiance.Linear(r)*headroom, radiance.Linear(g)*headroom, radiance.Linear(b)*headroom)
						}
					}
					write(ox, oy, r, g, b, a)
				}
			}
		}(yStart, yEnd)
	}
	wg.Wait()

	if len(annotations) > 0 {
		applyOutputAnnotations(dst, crop, annotations)
	}
	return dst
}

func renderAlignedNRGBARows(dst, input *image.NRGBA, recipe Recipe, rotSteps int, gradeEval GradeEvaluator, hasGrade bool, rClar float64, lumaPlane []float32, allOpaque bool, y0, y1 int) {
	sw, sh := input.Rect.Dx(), input.Rect.Dy()
	ow, oh := dst.Rect.Dx(), dst.Rect.Dy()
	// Map output (0, 0) and the two output axes into source pixel coordinates.
	origin, stepX, stepY := image.Pt(0, 0), image.Pt(1, 0), image.Pt(0, 1)
	switch rotSteps {
	case 1:
		origin, stepX, stepY = image.Pt(0, sh-1), image.Pt(0, -1), image.Pt(1, 0)
	case 2:
		origin, stepX, stepY = image.Pt(sw-1, sh-1), image.Pt(-1, 0), image.Pt(0, -1)
	case 3:
		origin, stepX, stepY = image.Pt(sw-1, 0), image.Pt(0, 1), image.Pt(-1, 0)
	}
	if recipe.FlipH {
		origin = origin.Add(stepX.Mul(ow - 1))
		stepX = stepX.Mul(-1)
	}
	if recipe.FlipV {
		origin = origin.Add(stepY.Mul(oh - 1))
		stepY = stepY.Mul(-1)
	}
	hasSpatial := recipe.HasSpatialDetailEdits()
	if !hasGrade && !hasSpatial {
		step := stepX.X*4 + stepX.Y*input.Stride
		if stepX.Y != 0 {
			// A quarter turn reads down source columns. Tile both axes in 32x32 blocks
			// so both source columns and destination rows stay L1-cache-hot.
			const block = 32
			for ty := y0; ty < y1; ty += block {
				tyEnd := min(ty+block, y1)
				for tx := 0; tx < ow; tx += block {
					txEnd := min(tx+block, ow)
					for oy := ty; oy < tyEnd; oy++ {
						start := origin.Add(stepY.Mul(oy))
						si := start.Y*input.Stride + start.X*4 + tx*step
						row := dst.Pix[oy*dst.Stride+tx*4 : oy*dst.Stride+txEnd*4]
						for di := 0; di < len(row); di += 4 {
							binary.LittleEndian.PutUint32(row[di:], binary.LittleEndian.Uint32(input.Pix[si:]))
							si += step
						}
					}
				}
			}
			return
		}
		for oy := y0; oy < y1; oy++ {
			start := origin.Add(stepY.Mul(oy))
			si := start.Y*input.Stride + start.X*4
			row := dst.Pix[oy*dst.Stride : oy*dst.Stride+ow*4]
			if step == 4 {
				copy(row, input.Pix[si:si+len(row)])
				continue
			}
			for di := 0; di < len(row); di += 4 {
				binary.LittleEndian.PutUint32(row[di:], binary.LittleEndian.Uint32(input.Pix[si:]))
				si += step
			}
		}
		return
	}

	hasSharpness := recipe.Sharpness > 0.05
	hasClarity := math.Abs(recipe.Clarity) > 0.05
	hasVignette := math.Abs(recipe.Vignette) > 0.05
	invOW := 1.0 / float64(ow)

	tileH, tileW := y1-y0, ow
	if stepX.Y != 0 {
		// Quarter turns stride by full source rows; tile in 32x32 blocks so input.Pix and lumaPlane stay L1-hot.
		tileH, tileW = 32, 32
	}

	if hasSpatial && allOpaque && len(lumaPlane) >= sw*sh {
		sharpScale := (recipe.Sharpness / 100.0) * 1.35
		clarScale := (recipe.Clarity / 50.0) * 0.72
		vigScale := (recipe.Vignette / 50.0) * 0.65
		d := int(math.Floor(rClar))
		f := float32(rClar - float64(d))
		mOff, fxm := -d, float32(0)
		if f > 0 {
			mOff = -d - 1
			fxm = 1.0 - f
		}
		pOff, fxp := d, f
		wMM00, wMM10, wMM01, wMM11 := (1-fxm)*(1-fxm), fxm*(1-fxm), (1-fxm)*fxm, fxm*fxm
		wPM00, wPM10, wPM01, wPM11 := (1-fxp)*(1-fxm), fxp*(1-fxm), (1-fxp)*fxm, fxp*fxm
		wMP00, wMP10, wMP01, wMP11 := (1-fxm)*(1-fxp), fxm*(1-fxp), (1-fxm)*fxp, fxm*fxp
		wPP00, wPP10, wPP01, wPP11 := (1-fxp)*(1-fxp), fxp*(1-fxp), (1-fxp)*fxp, fxp*fxp
		mmIdx := mOff*sw + mOff
		pmIdx := mOff*sw + pOff
		mpIdx := pOff*sw + mOff
		ppIdx := pOff*sw + pOff
		pad := d + 1
		for ty := y0; ty < y1; ty += tileH {
			tyEnd := min(ty+tileH, y1)
			for tx := 0; tx < ow; tx += tileW {
				txEnd := min(tx+tileW, ow)
				for oy := ty; oy < tyEnd; oy++ {
					v := (float64(oy) + 0.5) / float64(oh)
					dy := (v - 0.5) * 2.0
					dy2 := dy * dy
					row := dst.Pix[oy*dst.Stride:][:ow*4]
					start := origin.Add(stepY.Mul(oy))
					sx := start.X + tx*stepX.X
					sy := start.Y + tx*stepX.Y
					for ox := tx; ox < txEnd; ox, sx, sy = ox+1, sx+stepX.X, sy+stepX.Y {
						si := sy*input.Stride + sx*4
						p := input.Pix[si : si+4]
						r, g, b := exportU8ToF64[p[0]], exportU8ToF64[p[1]], exportU8ToF64[p[2]]
						li := sy*sw + sx
						lum0 := float64(lumaPlane[li])
						var lumCross, lumDiag float64
						if d >= 1 && sx >= pad && sx < sw-pad && sy >= pad && sy < sh-pad {
							if hasSharpness {
								lumCross = 0.25 * float64(lumaPlane[li-1]+lumaPlane[li+1]+lumaPlane[li-sw]+lumaPlane[li+sw])
							}
							if hasClarity {
								i0 := li + mmIdx
								lMM := lumaPlane[i0]*wMM00 + lumaPlane[i0+1]*wMM10 + lumaPlane[i0+sw]*wMM01 + lumaPlane[i0+sw+1]*wMM11
								i1 := li + pmIdx
								lPM := lumaPlane[i1]*wPM00 + lumaPlane[i1+1]*wPM10 + lumaPlane[i1+sw]*wPM01 + lumaPlane[i1+sw+1]*wPM11
								i2 := li + mpIdx
								lMP := lumaPlane[i2]*wMP00 + lumaPlane[i2+1]*wMP10 + lumaPlane[i2+sw]*wMP01 + lumaPlane[i2+sw+1]*wMP11
								i3 := li + ppIdx
								lPP := lumaPlane[i3]*wPP00 + lumaPlane[i3+1]*wPP10 + lumaPlane[i3+sw]*wPP01 + lumaPlane[i3+sw+1]*wPP11
								lumDiag = 0.25 * float64(lMM+lPM+lMP+lPP)
							}
						} else {
							if hasSharpness {
								lumCross = 0.25 * float64(lumaPlane[sy*sw+max(sx-1, 0)]+lumaPlane[sy*sw+min(sx+1, sw-1)]+lumaPlane[max(sy-1, 0)*sw+sx]+lumaPlane[min(sy+1, sh-1)*sw+sx])
							}
							if hasClarity {
								fsx, fsy := float64(sx), float64(sy)
								lumDiag = 0.25 * (sampleLumaPlaneBilinear(lumaPlane, sw, sh, fsx-rClar, fsy-rClar) +
									sampleLumaPlaneBilinear(lumaPlane, sw, sh, fsx+rClar, fsy-rClar) +
									sampleLumaPlaneBilinear(lumaPlane, sw, sh, fsx-rClar, fsy+rClar) +
									sampleLumaPlaneBilinear(lumaPlane, sw, sh, fsx+rClar, fsy+rClar))
							}
						}
						var delta float64
						if hasSharpness {
							hp := lum0 - lumCross
							core := smoothstepF(0.006, 0.032, math.Abs(hp))
							haloGuard := 1.0 - 0.55*smoothstepF(0.85, 1.0, lum0)
							delta += hp * sharpScale * core * haloGuard
						}
						if hasClarity {
							midMask := 4.0 * lum0 * (1.0 - lum0)
							delta += (lum0 - lumDiag) * clarScale * midMask
						}
						if delta > 1e-6 || delta < -1e-6 {
							r = clamp01(r + delta)
							g = clamp01(g + delta)
							b = clamp01(b + delta)
						}
						r, g, b = gradeEval.Eval(r, g, b)
						if hasVignette {
							dx := ((float64(ox)+0.5)*invOW - 0.5) * 2.0
							d2 := dx*dx + dy2
							if d2 > 0.42*0.42 {
								dist := math.Sqrt(d2)
								t := clamp01((dist - 0.42) / 1.00)
								amount := vigScale * t * t * (3.0 - 2.0*t)
								if amount < 0 {
									scale := clamp01(1.0 + amount)
									r *= scale
									g *= scale
									b *= scale
								} else {
									k := amount * 0.75
									r = clamp01(r + (1.0-r)*k)
									g = clamp01(g + (1.0-g)*k)
									b = clamp01(b + (1.0-b)*k)
								}
							}
						}
						rb := uint32(clamp01(r)*255 + .5)
						gb := uint32(clamp01(g)*255 + .5)
						bb := uint32(clamp01(b)*255 + .5)
						binary.LittleEndian.PutUint32(row[ox*4:], rb|gb<<8|bb<<16|0xFF000000)
					}
				}
			}
		}
		return
	}

	for ty := y0; ty < y1; ty += tileH {
		tyEnd := min(ty+tileH, y1)
		for tx := 0; tx < ow; tx += tileW {
			txEnd := min(tx+tileW, ow)
			for oy := ty; oy < tyEnd; oy++ {
				v := (float64(oy) + 0.5) / float64(oh)
				row := dst.Pix[oy*dst.Stride:][:ow*4]
				start := origin.Add(stepY.Mul(oy))
				sx := start.X + tx*stepX.X
				sy := start.Y + tx*stepX.Y
				for ox := tx; ox < txEnd; ox, sx, sy = ox+1, sx+stepX.X, sy+stepX.Y {
					si := sy*input.Stride + sx*4
					p := input.Pix[si : si+4]
					if p[3] == 0 {
						continue
					}
					r, g, b, a := exportU8ToF64[p[0]], exportU8ToF64[p[1]], exportU8ToF64[p[2]], exportU8ToF64[p[3]]
					if hasSpatial {
						var lumCross, lumDiag float64
						if hasSharpness {
							lumCross = 0.25 * (alignedExportLuma(input, max(sx-1, 0), sy) + alignedExportLuma(input, min(sx+1, sw-1), sy) + alignedExportLuma(input, sx, max(sy-1, 0)) + alignedExportLuma(input, sx, min(sy+1, sh-1)))
						}
						if hasClarity {
							lumDiag = sampleExportClarity(input, float64(sx), float64(sy), rClar)
						}
						r, g, b = ApplySpatialDetailSRGB(r, g, b, lumCross, lumDiag, recipe.Clarity, recipe.Sharpness)
					}
					r, g, b = gradeEval.Eval(r, g, b)
					if hasVignette {
						r, g, b = ApplyVignetteSRGB(r, g, b, (float64(ox)+0.5)*invOW, v, recipe.Vignette)
					}
					out := row[ox*4:][:4]
					out[0] = uint8(clamp01(r)*255 + .5)
					out[1] = uint8(clamp01(g)*255 + .5)
					out[2] = uint8(clamp01(b)*255 + .5)
					out[3] = uint8(clamp01(a)*255 + .5)
				}
			}
		}
	}
}

func sampleLumaPlaneBilinear(luma []float32, sw, sh int, fx, fy float64) float64 {
	x0 := int(math.Floor(fx))
	y0 := int(math.Floor(fy))
	tx := float32(fx - float64(x0))
	ty := float32(fy - float64(y0))
	x1 := clampInt(x0+1, 0, sw-1)
	y1 := clampInt(y0+1, 0, sh-1)
	x0 = clampInt(x0, 0, sw-1)
	y0 = clampInt(y0, 0, sh-1)
	r0 := y0 * sw
	r1 := y1 * sw
	itx := 1.0 - tx
	ity := 1.0 - ty
	return float64(luma[r0+x0]*itx*ity + luma[r0+x1]*tx*ity + luma[r1+x0]*itx*ty + luma[r1+x1]*tx*ty)
}

func alignedExportLuma(input *image.NRGBA, x, y int) float64 {
	i := y*input.Stride + x*4
	p := input.Pix[i : i+4]
	if p[3] == 0 {
		return 0
	}
	return 0.2126*exportU8ToF64[p[0]] + 0.7152*exportU8ToF64[p[1]] + 0.0722*exportU8ToF64[p[2]]
}

func sampleExportLuma(input *image.NRGBA, x, y float64) float64 {
	r, g, b, a := sampleBilinearNRGBA(input, x, y)
	if a <= 0.0001 {
		return 0
	}
	return 0.2126*r + 0.7152*g + 0.0722*b
}

func sampleExportClarity(input *image.NRGBA, x, y, radius float64) float64 {
	return 0.25 * (sampleExportLuma(input, x-radius, y-radius) + sampleExportLuma(input, x+radius, y-radius) + sampleExportLuma(input, x-radius, y+radius) + sampleExportLuma(input, x+radius, y+radius))
}

// ExportOptions configures fidelity-preserving image export.
type ExportOptions struct {
	Quality             int              // 1..100 for WebP (100 = lossless), 60..100 for other lossy codecs (JPEG, AVIF, JXL, HEIC)
	Lossless            bool             // Prefer lossless encoding when supported (e.g. WebP VP8L)
	PreserveMetadata    bool             // Keep EXIF (Orientation=1), XMP, IPTC, ICC, and HDR cLLI/mDCV metadata
	StripEXIF           bool             // Strip privacy metadata (EXIF, XMP, IPTC) while keeping ICC & HDR display metadata
	StripThumbnail      bool             // Scrub embedded EXIF IFD1 thumbnail when pixels were edited (crop/mosaic/grade)
	AlphaMatte          *color.RGBA      // Background matte color when flattening alpha to JPEG/BMP (nil = pure white #FFFFFF)
	Metadata            SourceMetadata   // Pre-extracted metadata (if empty and SourcePath != "", extracted automatically)
	SourcePath          string           // Optional source path for metadata extraction
	SourceCICPPrimaries uint16           // Optional CICP primaries override (e.g. 12 = Display P3 SDR) when source lacks ICC
	Frame               FrameOptions     // Optional minimalist gallery/darkroom EXIF photo border (zero overhead when Style == FrameNone)
	Watermark           WatermarkOptions // Optional corner plain-text watermark (zero overhead when !Enabled)
}

// SupportsEncodeExt reports whether ext can be encoded cleanly by EncodeBytesWithQuality.
func SupportsEncodeExt(ext string) bool {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case "", ".png", ".jpg", ".jpeg", ".webp", ".tif", ".tiff", ".bmp", ".avif", ".jxl", ".heic", ".heif":
		return true
	default:
		return false
	}
}

// EncodeBytes encodes img into PNG, JPEG, WebP, TIFF, BMP, AVIF, JPEG XL, or HEIC using default quality (94).
func EncodeBytes(img image.Image, ext string) ([]byte, error) {
	return EncodeBytesWithQuality(img, ext, 94)
}

// EncodeBytesWithQuality encodes img with customizable quality [60..100] across lossy formats.
func EncodeBytesWithQuality(img image.Image, ext string, quality int) ([]byte, error) {
	return EncodeWithOptions(img, ext, ExportOptions{Quality: quality})
}

// EncodeWithOptions encodes img and optionally re-injects preserved EXIF, XMP, and ICC metadata.
// When targeting a format that cannot carry an ICC profile (AVIF/JXL/BMP) or when ICC is not embedded,
// wide-gamut SDR pixels are converted cleanly to sRGB so exported photos never wash out.
func EncodeWithOptions(img image.Image, ext string, opts ExportOptions) ([]byte, error) {
	quality := opts.Quality
	if quality < 60 || quality > 100 {
		quality = 92
	}
	var buf bytes.Buffer
	hdr, wide := img.(*radiance.Image)
	ext = strings.ToLower(strings.TrimSpace(ext))
	pngOut := ext == "" || ext == ".png"

	// Resolve source metadata up front so HEIC native options, EXIF photo frame, & wide-gamut sRGB safety can use it.
	var meta SourceMetadata
	needFrameOrWM := opts.Frame.Style != FrameNone || (opts.Watermark.Enabled && strings.TrimSpace(opts.Watermark.Text) != "")
	if opts.PreserveMetadata || opts.StripEXIF || opts.SourcePath != "" || !opts.Metadata.IsEmpty() || opts.Metadata.CICPPrimaries != 0 {
		meta = opts.Metadata
		if meta.IsEmpty() && meta.CICPPrimaries == 0 && opts.SourcePath != "" {
			meta = ExtractMetadataFile(opts.SourcePath)
		}
	}
	rawEXIFForFrame := meta.EXIF
	if needFrameOrWM {
		img = ApplyFrameAndWatermark(img, opts.Frame, opts.Watermark, rawEXIFForFrame)
		hdr, wide = img.(*radiance.Image)
	}
	srcICC := meta.ICC
	cicpPrim := opts.SourceCICPPrimaries
	if cicpPrim == 0 && meta.CICPTransfer != 16 && meta.CICPTransfer != 18 {
		cicpPrim = meta.CICPPrimaries
	}
	keepMeta := opts.PreserveMetadata || opts.StripEXIF
	if keepMeta {
		if opts.StripEXIF {
			// Strip privacy metadata (EXIF, XMP, ExtendedXMP, IPTC) while keeping ICC & HDR display metadata.
			meta.EXIF = nil
			meta.XMP = nil
			meta.ExtendedXMP = nil
			meta.IPTC = nil
		} else {
			if (opts.StripThumbnail || needFrameOrWM) && len(meta.EXIF) > 0 {
				// Scrub stale unedited IFD1 thumbnail so cropped/mosaicked exports never leak original imagery.
				meta.EXIF = StripEXIFThumbnail(meta.EXIF)
			}
			if len(meta.EXIF) > 0 {
				b := img.Bounds()
				meta.EXIF = PatchEXIFDimensions(meta.EXIF, b.Dx(), b.Dy())
			}
			if len(meta.XMP) > 0 {
				meta.XMP = ResetXMPOrientation(meta.XMP)
			}
			if len(meta.ExtendedXMP) > 0 {
				meta.ExtendedXMP = ResetXMPOrientation(meta.ExtendedXMP)
			}
		}
	} else {
		meta = SourceMetadata{}
	}

	// Never embed a CMYK/Lab ICC profile into an RGB output container!
	if len(srcICC) >= 20 {
		cs := string(srcICC[16:20])
		if cs == "CMYK" || cs == "Lab " {
			if !wide {
				if cm, ok := img.(*image.CMYK); ok {
					img = radiance.ConvertImageToSRGB(cm, srcICC)
				}
			}
			srcICC = nil
			meta.ICC = nil
		}
	}

	// Pure-CICP Display P3 SDR source (no embedded ICC): synthesize a Display P3 ICC profile so
	// formats supporting ICC embed accurate P3 color and non-ICC targets convert cleanly to sRGB
	// instead of exporting washed-out untagged Display P3 pixels.
	if !wide && len(srcICC) == 0 && cicpPrim == 12 {
		p3ICC := radiance.DisplayP3ICCBytes()
		srcICC = p3ICC
		if keepMeta {
			meta.ICC = p3ICC
		}
	}

	if wide {
		// *radiance.Image is already in scene-linear sRGB/scRGB and encodes as BT.2020 PQ
		// (PNG/AVIF/JXL/HEIC) or tone-mapped sRGB (JPEG/WebP/TIFF/BMP), so SDR ICC must never be attached.
		meta.ICC = nil
	}

	canEmbedICC := ext == "" || ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".jpe" || ext == ".jfif" || ext == ".webp" ||
		ext == ".tif" || ext == ".tiff" || ext == ".heic" || ext == ".heif" || ext == ".avif" || ext == ".jxl"
	if !wide && len(srcICC) > 0 && (!canEmbedICC || len(meta.ICC) == 0) {
		// Target container won't carry the source wide-gamut ICC -> convert pixels cleanly into sRGB.
		img = radiance.ConvertImageToSRGB(img, srcICC)
		meta.ICC = nil
	}

	matte := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	if opts.AlphaMatte != nil {
		matte = *opts.AlphaMatte
	}

	if wide && pngOut {
		img = hdr.PQImage()
	}
	metaInjected := false
	switch ext {
	case ".jpg", ".jpeg", ".jpe", ".jfif":
		if err := jpeg.Encode(&buf, flattenForJPEG(img, matte), &jpeg.Options{Quality: quality}); err != nil {
			return nil, err
		}
	case ".webp":
		webpQuality := opts.Quality
		if webpQuality <= 0 || webpQuality > 100 {
			webpQuality = 92
		}
		var (
			encoded []byte
			err     error
		)
		if opts.Lossless || webpQuality >= 100 {
			encoded, err = EncodeWebPLossless(img)
		} else {
			encoded, err = EncodeWebPLossy(img, webpQuality)
		}
		if err != nil {
			return nil, err
		}
		if !meta.IsEmpty() {
			encoded = InjectMetadata(encoded, ext, meta)
		}
		return encoded, nil
	case ".tif", ".tiff":
		if err := tiff.Encode(&buf, img, &tiff.Options{Compression: tiff.Deflate, Predictor: true}); err != nil {
			return nil, err
		}
	case ".bmp":
		if err := bmp.Encode(&buf, flattenForJPEG(img, matte)); err != nil {
			return nil, err
		}
	case ".avif":
		// Map UI quality [60..100] cleanly onto AVIF quality [55..95].
		q := clampInt(55+(quality-60), 55, 95)
		if wide {
			yccImg := pqImageToBT2020YCbCr420(hdr.PQImage())
			if err := avif.Encode(&buf, yccImg, avif.EncodeOptions{Quality: q, Speed: 6}); err != nil {
				return nil, err
			}
			raw := patchISOBMFFNCLX(buf.Bytes(), 9, 16, 9, true)
			if !meta.IsEmpty() {
				raw = injectAVIFMetadata(raw, meta)
			}
			return raw, nil
		}
		if err := avif.Encode(&buf, img, avif.EncodeOptions{Quality: q, Speed: 6}); err != nil {
			return nil, err
		}
	case ".jxl":
		if wide {
			if err := jxl.Encode(&buf, hdr.PQImage(), jxl.EncodeOptions{Lossless: true, Effort: 4}); err != nil {
				return nil, err
			}
			cs := patchJXLCodestreamBT2100PQ(buf.Bytes())
			return injectJXLMetadata(cs, meta, true), nil
		}
		if err := jxl.Encode(&buf, img, jxl.EncodeOptions{Quality: quality, Effort: 4}); err != nil {
			return nil, err
		}
	case ".heic", ".heif":
		q := clampInt(58+(quality-60), 58, 96)
		if wide {
			return encodeHDRHEIC10(hdr, q, meta)
		}
		hOpts := heic.EncodeOptions{Quality: q}
		switch img.ColorModel() {
		case color.NRGBA64Model, color.RGBA64Model, color.Gray16Model:
			hOpts.BitDepth = 12
		}
		if !meta.IsEmpty() {
			if len(meta.ICC) > 0 {
				hOpts.ICC = meta.ICC
			}
			if len(meta.EXIF) > 0 {
				hOpts.Exif = ResetEXIFOrientation(meta.EXIF)
			}
			if len(meta.XMP) > 0 {
				hOpts.XMP = ResetXMPOrientation(meta.XMP)
			} else if len(meta.ExtendedXMP) > 0 {
				hOpts.XMP = ResetXMPOrientation(meta.ExtendedXMP)
			}
			metaInjected = true
		}
		if err := heic.Encode(&buf, img, hOpts); err != nil {
			return nil, err
		}
	case "", ".png":
		if ok, err := encodeFastLosslessPNG(&buf, img); err != nil {
			return nil, err
		} else if !ok {
			if err := png.Encode(&buf, img); err != nil {
				return nil, err
			}
		}
	default:
		return nil, fmt.Errorf("unsupported export format %q", ext)
	}
	raw := buf.Bytes()
	if wide && pngOut {
		raw = radiance.TagPNG(raw)
	}
	if !metaInjected && !meta.IsEmpty() {
		raw = InjectMetadata(raw, ext, meta)
	}
	return raw, nil
}

// pqImageToBT2020YCbCr420 converts a 16-bit BT.2020 PQ *image.NRGBA64 into full-range
// BT.2020-NCL (CICP Matrix=9) 4:2:0 *image.YCbCr (or *image.NYCbCrA if non-opaque) with
// 4x4 Bayer dithering so AVIF HDR exports carry true BT.2020 PQ + nclx(9,16,9,full) planes.
func pqImageToBT2020YCbCr420(pq *image.NRGBA64) image.Image {
	b := pq.Bounds()
	w, h := b.Dx(), b.Dy()
	cw, ch := (w+1)/2, (h+1)/2
	ycc := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio420)
	opaque := isOpaque16BitAlpha(pq.Pix, pq.Stride, w, h)
	var alpha []byte
	if !opaque {
		alpha = make([]byte, w*h)
	}

	// BT.2020-NCL luma coefficients (ITU-R BT.2020-2): Kr=0.2627, Kg=0.6780, Kb=0.0593
	const (
		kr = 0.2627
		kg = 0.6780
		kb = 0.0593
		invCb = 1.0 / (2.0 * (1.0 - kb))
		invCr = 1.0 / (2.0 * (1.0 - kr))
		inv65535 = 1.0 / 65535.0
	)
	cbRow := make([]float64, w*2)
	crRow := make([]float64, w*2)
	clamp8 := func(v float64) uint8 {
		if v <= 0 {
			return 0
		}
		if v >= 255 {
			return 255
		}
		return uint8(v)
	}

	for y := 0; y < h; y++ {
		srow := pq.Pix[y*pq.Stride : y*pq.Stride+w*8]
		yDst := ycc.Y[y*ycc.YStride : y*ycc.YStride+w]
		bufRow := (y & 1) * w
		cbCur := cbRow[bufRow : bufRow+w]
		crCur := crRow[bufRow : bufRow+w]
		for x := 0; x < w; x++ {
			o := x * 8
			r := float64(uint16(srow[o+0])<<8|uint16(srow[o+1])) * inv65535
			g := float64(uint16(srow[o+2])<<8|uint16(srow[o+3])) * inv65535
			bl := float64(uint16(srow[o+4])<<8|uint16(srow[o+5])) * inv65535
			yf := kr*r + kg*g + kb*bl
			dith := (float64(exportBayer4x4[y&3][x&3])+0.5)/16.0 - 0.5
			yDst[x] = clamp8(math.Floor(yf*255.0 + 0.5 + dith))
			cbCur[x] = (bl - yf) * invCb
			crCur[x] = (r - yf) * invCr
			if alpha != nil {
				a16 := uint32(srow[o+6])<<8 | uint32(srow[o+7])
				alpha[y*w+x] = uint8((a16*255 + 32767) / 65535)
			}
		}
		if y&1 == 1 || y == h-1 {
			cy := y / 2
			rows := 2
			if y&1 == 0 {
				rows = 1
			}
			cbDst := ycc.Cb[cy*ycc.CStride : cy*ycc.CStride+cw]
			crDst := ycc.Cr[cy*ycc.CStride : cy*ycc.CStride+cw]
			invN := 1.0 / float64(rows*2)
			for cx := 0; cx < cw; cx++ {
				x0, x1 := cx*2, min(cx*2+1, w-1)
				sb := cbRow[x0] + cbRow[x1]
				sr := crRow[x0] + crRow[x1]
				if rows == 2 {
					sb += cbRow[w+x0] + cbRow[w+x1]
					sr += crRow[w+x0] + crRow[w+x1]
				}
				dith := (float64(exportBayer4x4[cy&3][cx&3])+0.5)/16.0 - 0.5
				cbDst[cx] = clamp8(math.Floor((sb*invN*255.0 + 128.0) + 0.5 + dith))
				crDst[cx] = clamp8(math.Floor((sr*invN*255.0 + 128.0) + 0.5 + dith))
			}
		}
	}
	_ = ch
	if alpha != nil {
		return &image.NYCbCrA{YCbCr: *ycc, A: alpha, AStride: w}
	}
	return ycc
}

// encodeHDRHEIC10 encodes a linear HDR *radiance.Image directly as 10-bit HEVC Main 10
// carrying BT.2020 primaries (9), PQ transfer (16), BT.2020-NCL matrix (9), and full range
// in BOTH the HEVC SPS VUI and the HEIF container colr/nclx(9,16,9,full) box.
func encodeHDRHEIC10(hdr *radiance.Image, quality int, meta SourceMetadata) ([]byte, error) {
	pq := hdr.PQImage()
	b := pq.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("heic hdr: invalid dimensions %dx%d", w, h)
	}
	const depth = 10
	sw, sh := 2, 2 // 4:2:0
	evenW := (w + sw - 1) &^ (sw - 1)
	evenH := (h + sh - 1) &^ (sh - 1)
	cw, ch := evenW/sw, evenH/sh

	y16 := make([]uint16, evenW*evenH)
	cb16 := make([]uint16, cw*ch)
	cr16 := make([]uint16, cw*ch)
	opaque := isOpaque16BitAlpha(pq.Pix, pq.Stride, w, h)
	var a16 []uint16
	if !opaque {
		a16 = make([]uint16, evenW*evenH)
	}

	const (
		kr       = 0.2627
		kg       = 0.6780
		kb       = 0.0593
		invCb    = 1.0 / (2.0 * (1.0 - kb))
		invCr    = 1.0 / (2.0 * (1.0 - kr))
		inv65535 = 1.0 / 65535.0
		top10    = 1023.0
	)
	clamp10 := func(v float64) uint16 {
		if v <= 0 {
			return 0
		}
		if v >= top10 {
			return 1023
		}
		return uint16(v + 0.5)
	}

	for cy := 0; cy < ch; cy++ {
		for cx := 0; cx < cw; cx++ {
			var sumCb, sumCr float64
			for dy := 0; dy < 2; dy++ {
				ey := cy*2 + dy
				sy := min(ey, h-1)
				srow := pq.Pix[sy*pq.Stride:]
				for dx := 0; dx < 2; dx++ {
					ex := cx*2 + dx
					sx := min(ex, w-1)
					o := sx * 8
					r := float64(uint16(srow[o+0])<<8|uint16(srow[o+1])) * inv65535
					g := float64(uint16(srow[o+2])<<8|uint16(srow[o+3])) * inv65535
					bl := float64(uint16(srow[o+4])<<8|uint16(srow[o+5])) * inv65535
					yf := kr*r + kg*g + kb*bl
					y16[ey*evenW+ex] = clamp10(yf * top10)
					sumCb += (bl - yf) * invCb
					sumCr += (r - yf) * invCr
					if a16 != nil {
						av := uint16(srow[o+6])<<8 | uint16(srow[o+7])
						a16[ey*evenW+ex] = av >> (16 - depth)
					}
				}
			}
			cb16[cy*cw+cx] = clamp10(sumCb*0.25*top10 + 512.0)
			cr16[cy*cw+cx] = clamp10(sumCr*0.25*top10 + 512.0)
		}
	}

	qp := 51 - clampInt(quality, 1, 100)*50/100
	baseOpts := hevc.EncoderOptions{
		Chroma:   hevc.Chroma420,
		BitDepth: depth,
		Color: hevc.ColorDescription{
			Primaries: 9,  // BT.2020
			Transfer:  16, // SMPTE ST 2084 PQ
			Matrix:    9,  // BT.2020-NCL
			FullRange: true,
		},
		QP: qp,
	}

	encodeHEVCItem := func(opts hevc.EncoderOptions, fr hevc.Frame) ([]byte, []byte, error) {
		enc, err := hevc.NewEncoder(opts)
		if err != nil {
			return nil, nil, err
		}
		nals, err := enc.Encode(fr)
		if err != nil || len(nals) != 4 {
			return nil, nil, fmt.Errorf("hevc hdr encode failed: %v", err)
		}
		sample := hevc.MarshalNAL(nals[3])
		data := make([]byte, 4+len(sample))
		binary.BigEndian.PutUint32(data[0:4], uint32(len(sample)))
		copy(data[4:], sample)

		// Build hvcC configuration record from VPS/SPS/PPS NALs.
		var ptl, sps []byte
		for _, nal := range nals[:3] {
			if nal.Type == hevc.NALSPS {
				var ok bool
				ptl, ok = hevc.ProfileTierLevel(nal.RBSP)
				if !ok {
					return nil, nil, fmt.Errorf("hevc hdr invalid SPS PTL")
				}
				sps = nal.RBSP
			}
		}
		chroma, depthY, depthC, ok := hevc.SPSFormat(sps)
		if !ok || len(ptl) == 0 {
			return nil, nil, fmt.Errorf("hevc hdr invalid SPS format")
		}
		hvcc := append([]byte{1}, ptl...)
		hvcc = append(hvcc, 0xf0, 0, 0xfc,
			0xfc|byte(chroma),
			0xf8|byte(depthY-8),
			0xf8|byte(depthC-8),
			0, 0, 0x0f, 3)
		for _, nal := range nals[:3] {
			nb := hevc.MarshalNAL(nal)
			hvcc = append(hvcc, 0x80|byte(nal.Type), 0, 1, byte(len(nb)>>8), byte(len(nb)))
			hvcc = append(hvcc, nb...)
		}
		return data, hvcc, nil
	}

	cutTile16 := func(src []uint16, srcW, srcH, x0, y0, tw, th int) []uint16 {
		out := make([]uint16, tw*th)
		for ty := 0; ty < th; ty++ {
			sy := min(y0+ty, srcH-1)
			for tx := 0; tx < tw; tx++ {
				sx := min(x0+tx, srcW-1)
				out[ty*tw+tx] = src[sy*srcW+sx]
			}
		}
		return out
	}

	type hItem struct {
		id     uint16
		typ    string
		name   string
		mime   string
		hidden bool
		data   []byte
		assoc  []byte
		ref    string
		to     []uint16
	}
	var items []hItem
	var ipco bytes.Buffer
	nProps := byte(0)
	sharedProps := map[string]byte{}
	addProp := func(boxBytes []byte, essential bool) byte {
		if idx, ok := sharedProps[string(boxBytes)]; ok {
			return idx
		}
		ipco.Write(boxBytes)
		nProps++
		idx := nProps
		if essential {
			idx |= 0x80
		}
		sharedProps[string(boxBytes)] = idx
		return idx
	}
	ispeBox := func(pw, ph int) byte {
		var b [8]byte
		binary.BigEndian.PutUint32(b[0:4], uint32(pw))
		binary.BigEndian.PutUint32(b[4:8], uint32(ph))
		return addProp(makeISOBMFFFullBox("ispe", 0, 0, b[:]), true)
	}
	pixi3 := addProp(makeISOBMFFFullBox("pixi", 0, 0, []byte{3, depth, depth, depth}), true)
	var nclxBody [11]byte
	copy(nclxBody[0:4], "nclx")
	binary.BigEndian.PutUint16(nclxBody[4:6], 9)
	binary.BigEndian.PutUint16(nclxBody[6:8], 16)
	binary.BigEndian.PutUint16(nclxBody[8:10], 9)
	nclxBody[10] = 0x80
	colrIdx := addProp(makeISOBMFFBox("colr", nclxBody[:]), false)
	var extraHDRProps []byte
	if clli4 := encodeISOBMFFCLLI(meta.CLLI); len(clli4) == 4 {
		extraHDRProps = append(extraHDRProps, addProp(makeISOBMFFBox("clli", clli4), false))
	}
	if len(meta.MDCV) == 24 {
		extraHDRProps = append(extraHDRProps, addProp(makeISOBMFFBox("mdcv", meta.MDCV), false))
	}

	useGrid := evenW*evenH > hevc.MaxLumaSamples
	if !useGrid {
		opts := baseOpts
		opts.Width, opts.Height = evenW, evenH
		sample, hvcc, err := encodeHEVCItem(opts, hevc.Frame{
			Y16: y16, Cb16: cb16, Cr16: cr16, StrideY: evenW, StrideC: cw,
		})
		if err != nil {
			return nil, err
		}
		assoc := []byte{ispeBox(evenW, evenH), pixi3, addProp(makeISOBMFFBox("hvcC", hvcc), true), colrIdx}
		assoc = append(assoc, extraHDRProps...)
		if evenW != w || evenH != h {
			var clap [32]byte
			vals := [8]int32{int32(w), 1, int32(h), 1, -int32(evenW - w), 2, -int32(evenH - h), 2}
			for i, v := range vals {
				binary.BigEndian.PutUint32(clap[i*4:], uint32(v))
			}
			assoc = append(assoc, addProp(makeISOBMFFBox("clap", clap[:]), false))
		}
		items = append(items, hItem{id: 1, typ: "hvc1", name: "image", data: sample, assoc: assoc})
		if a16 != nil {
			aOpts := opts
			aOpts.Chroma = hevc.ChromaMono
			aSample, aHVCC, err := encodeHEVCItem(aOpts, hevc.Frame{Y16: a16, StrideY: evenW})
			if err != nil {
				return nil, err
			}
			pixi1 := addProp(makeISOBMFFFullBox("pixi", 0, 0, []byte{1, depth}), true)
			auxC := addProp(makeISOBMFFFullBox("auxC", 0, 0, append([]byte("urn:mpeg:hevc:2015:auxid:1"), 0)), true)
			items = append(items, hItem{
				id: 2, typ: "hvc1", name: "alpha", hidden: true, data: aSample,
				assoc: []byte{ispeBox(evenW, evenH), pixi1, addProp(makeISOBMFFBox("hvcC", aHVCC), true), auxC},
				ref: "auxl", to: []uint16{1},
			})
		}
	} else {
		const tile = 512
		cols := (evenW + tile - 1) / tile
		rows := (evenH + tile - 1) / tile
		desc := []byte{0, 1, byte(rows - 1), byte(cols - 1),
			byte(w >> 24), byte(w >> 16), byte(w >> 8), byte(w),
			byte(h >> 24), byte(h >> 16), byte(h >> 8), byte(h)}
		gridItem := hItem{
			id: 1, typ: "grid", name: "grid", data: desc,
			assoc: append([]byte{ispeBox(w, h), pixi3, colrIdx}, extraHDRProps...),
			ref:   "dimg",
		}
		items = append(items, gridItem)
		tOpts := baseOpts
		tOpts.Width, tOpts.Height = tile, tile
		tIspe := ispeBox(tile, tile)
		for i := 0; i < rows*cols; i++ {
			tx, ty := (i%cols)*tile, (i/cols)*tile
			fr := hevc.Frame{
				Y16:     cutTile16(y16, evenW, evenH, tx, ty, tile, tile),
				Cb16:    cutTile16(cb16, cw, ch, tx/2, ty/2, tile/2, tile/2),
				Cr16:    cutTile16(cr16, cw, ch, tx/2, ty/2, tile/2, tile/2),
				StrideY: tile,
				StrideC: tile / 2,
			}
			sample, hvcc, err := encodeHEVCItem(tOpts, fr)
			if err != nil {
				return nil, err
			}
			id := uint16(2 + i)
			items[0].to = append(items[0].to, id)
			items = append(items, hItem{
				id: id, typ: "hvc1", name: "tile", hidden: true, data: sample,
				assoc: []byte{tIspe, pixi3, addProp(makeISOBMFFBox("hvcC", hvcc), true)},
			})
		}
		if a16 != nil {
			aOpts := tOpts
			aOpts.Chroma = hevc.ChromaMono
			pixi1 := addProp(makeISOBMFFFullBox("pixi", 0, 0, []byte{1, depth}), true)
			auxC := addProp(makeISOBMFFFullBox("auxC", 0, 0, append([]byte("urn:mpeg:hevc:2015:auxid:1"), 0)), true)
			for i := 0; i < rows*cols; i++ {
				tx, ty := (i%cols)*tile, (i/cols)*tile
				fr := hevc.Frame{Y16: cutTile16(a16, evenW, evenH, tx, ty, tile, tile), StrideY: tile}
				aSample, aHVCC, err := encodeHEVCItem(aOpts, fr)
				if err != nil {
					return nil, err
				}
				id := uint16(2 + rows*cols + i)
				items = append(items, hItem{
					id: id, typ: "hvc1", name: "alpha", hidden: true, data: aSample,
					assoc: []byte{tIspe, pixi1, addProp(makeISOBMFFBox("hvcC", aHVCC), true), auxC},
					ref: "auxl", to: []uint16{uint16(2 + i)},
				})
			}
		}
	}

	if len(meta.EXIF) > 0 {
		exifData := make([]byte, 4+len(meta.EXIF))
		copy(exifData[4:], ResetEXIFOrientation(meta.EXIF))
		items = append(items, hItem{
			id: uint16(len(items) + 1), typ: "Exif", name: "exif", data: exifData,
			ref: "cdsc", to: []uint16{1},
		})
	}
	if len(meta.XMP) > 0 {
		items = append(items, hItem{
			id: uint16(len(items) + 1), typ: "mime", name: "xmp", mime: "application/rdf+xml",
			data: ResetXMPOrientation(meta.XMP), ref: "cdsc", to: []uint16{1},
		})
	}

	ftyp := makeISOBMFFBox("ftyp", []byte("heic\x00\x00\x00\x00mif1heic"))
	buildMeta := func(baseOff uint32) []byte {
		hdlr := makeISOBMFFFullBox("hdlr", 0, 0, append([]byte("\x00\x00\x00\x00pict"), make([]byte, 13)...))
		pitm := makeISOBMFFFullBox("pitm", 0, 0, []byte{0, 1})
		var infes, ilocs, irefs, ipmas bytes.Buffer
		assocCount := uint32(0)
		off := baseOff
		for _, it := range items {
			var flags uint32
			if it.hidden {
				flags = 1
			}
			var e bytes.Buffer
			_ = binary.Write(&e, binary.BigEndian, it.id)
			_ = binary.Write(&e, binary.BigEndian, uint16(0))
			e.WriteString(it.typ)
			e.WriteString(it.name)
			e.WriteByte(0)
			if it.typ == "mime" {
				e.WriteString(it.mime)
				e.Write([]byte{0, 0})
			}
			infes.Write(makeISOBMFFFullBox("infe", 2, flags, e.Bytes()))

			_ = binary.Write(&ilocs, binary.BigEndian, it.id)
			_ = binary.Write(&ilocs, binary.BigEndian, uint16(0))
			_ = binary.Write(&ilocs, binary.BigEndian, uint16(1))
			_ = binary.Write(&ilocs, binary.BigEndian, off)
			_ = binary.Write(&ilocs, binary.BigEndian, uint32(len(it.data)))
			off += uint32(len(it.data))

			if it.ref != "" {
				var rb bytes.Buffer
				_ = binary.Write(&rb, binary.BigEndian, it.id)
				_ = binary.Write(&rb, binary.BigEndian, uint16(len(it.to)))
				for _, tid := range it.to {
					_ = binary.Write(&rb, binary.BigEndian, tid)
				}
				irefs.Write(makeISOBMFFBox(it.ref, rb.Bytes()))
			}
			if len(it.assoc) > 0 {
				_ = binary.Write(&ipmas, binary.BigEndian, it.id)
				ipmas.WriteByte(byte(len(it.assoc)))
				ipmas.Write(it.assoc)
				assocCount++
			}
		}
		var iinfBody bytes.Buffer
		_ = binary.Write(&iinfBody, binary.BigEndian, uint16(len(items)))
		iinfBody.Write(infes.Bytes())
		iinf := makeISOBMFFFullBox("iinf", 0, 0, iinfBody.Bytes())

		var ilocBody bytes.Buffer
		ilocBody.Write([]byte{0x44, 0x00})
		_ = binary.Write(&ilocBody, binary.BigEndian, uint16(len(items)))
		ilocBody.Write(ilocs.Bytes())
		iloc := makeISOBMFFFullBox("iloc", 0, 0, ilocBody.Bytes())

		var ipmaBody bytes.Buffer
		_ = binary.Write(&ipmaBody, binary.BigEndian, assocCount)
		ipmaBody.Write(ipmas.Bytes())
		iprp := makeISOBMFFBox("iprp", append(makeISOBMFFBox("ipco", ipco.Bytes()), makeISOBMFFFullBox("ipma", 0, 0, ipmaBody.Bytes())...))

		var mb bytes.Buffer
		mb.Write(hdlr)
		mb.Write(pitm)
		mb.Write(iinf)
		mb.Write(iloc)
		if irefs.Len() > 0 {
			mb.Write(makeISOBMFFFullBox("iref", 0, 0, irefs.Bytes()))
		}
		mb.Write(iprp)
		return makeISOBMFFFullBox("meta", 0, 0, mb.Bytes())
	}

	meta1 := buildMeta(0)
	metaFinal := buildMeta(uint32(len(ftyp) + len(meta1) + 8))
	var mdatPayload bytes.Buffer
	for _, it := range items {
		mdatPayload.Write(it.data)
	}
	mdat := makeISOBMFFBox("mdat", mdatPayload.Bytes())
	out := make([]byte, 0, len(ftyp)+len(metaFinal)+len(mdat))
	out = append(out, ftyp...)
	out = append(out, metaFinal...)
	out = append(out, mdat...)
	return out, nil
}

// EncodeClipboardPNG encodes a lossless PNG with a compression level tuned for speed.
func EncodeClipboardPNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	hdr, wide := img.(*radiance.Image)
	if wide {
		img = hdr.PQImage()
	}
	if ok, err := encodeFastLosslessPNG(&buf, img); err != nil {
		return nil, err
	} else if ok {
		if wide {
			return radiance.TagPNG(buf.Bytes()), nil
		}
		return buf.Bytes(), nil
	}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	if wide {
		return radiance.TagPNG(buf.Bytes()), nil
	}
	return buf.Bytes(), nil
}

func writeFastPNGChunk(w io.Writer, tag []byte, payload []byte) error {
	var hdr [8]byte
	binary.BigEndian.PutUint32(hdr[0:4], uint32(len(payload)))
	copy(hdr[4:8], tag)
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if len(payload) > 0 {
		if _, err := w.Write(payload); err != nil {
			return err
		}
	}
	crc := crc32.Update(crc32.ChecksumIEEE(tag), crc32.IEEETable, payload)
	var tail [4]byte
	binary.BigEndian.PutUint32(tail[:], crc)
	_, err := w.Write(tail[:])
	return err
}

func isOpaque16BitAlpha(pix []byte, stride, w, h int) bool {
	if w <= 0 || h <= 0 {
		return true
	}
	checkRow := func(row []byte) bool {
		for x := 0; x < w; x++ {
			o := x * 8
			if row[o+6] != 0xFF || row[o+7] != 0xFF {
				return false
			}
		}
		return true
	}
	rowBytes := w * 8
	if w*h < 131072 {
		for y := 0; y < h; y++ {
			if !checkRow(pix[y*stride : y*stride+rowBytes]) {
				return false
			}
		}
		return true
	}
	var notOpaque atomic.Bool
	parallelExportRows(w, h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			if notOpaque.Load() {
				return
			}
			if !checkRow(pix[y*stride : y*stride+rowBytes]) {
				notOpaque.Store(true)
				return
			}
		}
	})
	return !notOpaque.Load()
}

func encodeFastLosslessPNG(w io.Writer, img image.Image) (bool, error) {
	var (
		pix      []byte
		stride   int
		b        image.Rectangle
		isPremul bool
		bitDepth byte = 8
		isGray16 bool
	)
	switch s := img.(type) {
	case *image.NRGBA:
		b = s.Rect
		if b.Dx() <= 0 || b.Dy() <= 0 {
			return false, nil
		}
		pix = s.Pix[s.PixOffset(b.Min.X, b.Min.Y):]
		stride = s.Stride
	case *image.RGBA:
		b = s.Rect
		if b.Dx() <= 0 || b.Dy() <= 0 {
			return false, nil
		}
		pix = s.Pix[s.PixOffset(b.Min.X, b.Min.Y):]
		stride = s.Stride
		isPremul = true
	case *image.NRGBA64:
		b = s.Rect
		if b.Dx() <= 0 || b.Dy() <= 0 {
			return false, nil
		}
		pix = s.Pix[s.PixOffset(b.Min.X, b.Min.Y):]
		stride = s.Stride
		bitDepth = 16
	case *image.RGBA64:
		b = s.Rect
		if b.Dx() <= 0 || b.Dy() <= 0 {
			return false, nil
		}
		pix = s.Pix[s.PixOffset(b.Min.X, b.Min.Y):]
		stride = s.Stride
		bitDepth = 16
		isPremul = true
	case *image.Gray16:
		b = s.Rect
		if b.Dx() <= 0 || b.Dy() <= 0 {
			return false, nil
		}
		pix = s.Pix[s.PixOffset(b.Min.X, b.Min.Y):]
		stride = s.Stride
		bitDepth = 16
		isGray16 = true
	default:
		return false, nil
	}
	width, height := b.Dx(), b.Dy()
	var (
		opaque    bool
		bpp       int
		colorType byte
	)
	if isGray16 {
		opaque = true
		bpp = 2
		colorType = 0 // 16-bit Grayscale
	} else if bitDepth == 16 {
		opaque = isOpaque16BitAlpha(pix, stride, width, height)
		if opaque {
			bpp = 6
			colorType = 2 // 48-bit RGB
		} else {
			bpp = 8
			colorType = 6 // 64-bit RGBA
		}
	} else {
		opaque = isOpaque8BitAlpha(pix, stride, width, height)
		if opaque {
			bpp = 3
			colorType = 2
		} else {
			bpp = 4
			colorType = 6
		}
	}

	var zbuf *bytes.Buffer
	if v := fastPNGBufPool.Get(); v != nil {
		zbuf = v.(*bytes.Buffer)
		zbuf.Reset()
	} else {
		zbuf = new(bytes.Buffer)
	}
	defer func() {
		if zbuf.Cap() <= 16<<20 {
			fastPNGBufPool.Put(zbuf)
		}
	}()

	var zw *zlib.Writer
	if v := fastPNGZPool.Get(); v != nil {
		zw = v.(*zlib.Writer)
		zw.Reset(zbuf)
	} else {
		var err error
		zw, err = zlib.NewWriterLevel(zbuf, zlib.BestSpeed)
		if err != nil {
			return false, err
		}
	}
	defer fastPNGZPool.Put(zw)

	rowLen := 1 + width*bpp
	stripRows := min(64, height)
	stripRows = max(1, min(stripRows, (2<<20)/max(rowLen, 1)))
	stripBytes := stripRows * rowLen

	getStrip := func() *[]byte {
		if v := fastPNGStripPool.Get(); v != nil {
			p := v.(*[]byte)
			if cap(*p) >= stripBytes {
				*p = (*p)[:stripBytes]
				return p
			}
		}
		s := make([]byte, stripBytes)
		return &s
	}
	putStrip := func(p *[]byte) {
		if p != nil && cap(*p) <= 4<<20 {
			fastPNGStripPool.Put(p)
		}
	}

	filterStrip := func(dst []byte, y0, y1 int) {
		if bitDepth == 16 {
			filterPNGSubRows16(dst, pix, stride, width, y0, y1, bpp, opaque, isPremul, isGray16)
		} else {
			filterPNGSubRows(dst, pix, stride, width, y0, y1, bpp, opaque, isPremul)
		}
	}

	if height <= stripRows || width*height < 65536 {
		stripPtr := getStrip()
		defer putStrip(stripPtr)
		strip := *stripPtr
		for y := 0; y < height; y += stripRows {
			yEnd := min(y+stripRows, height)
			nBytes := (yEnd - y) * rowLen
			filterStrip(strip[:nBytes], y, yEnd)
			if _, err := zw.Write(strip[:nBytes]); err != nil {
				return false, err
			}
		}
	} else {
		curPtr := getStrip()
		nextPtr := getStrip()
		defer putStrip(curPtr)
		defer putStrip(nextPtr)

		firstEnd := min(stripRows, height)
		filterStrip((*curPtr)[:firstEnd*rowLen], 0, firstEnd)

		type pngStripJob struct {
			dst []byte
			y0  int
			y1  int
		}
		reqCh := make(chan pngStripJob, 1)
		doneCh := make(chan struct{}, 1)
		workerDone := make(chan struct{})
		go func() {
			defer close(workerDone)
			for job := range reqCh {
				filterStrip(job.dst, job.y0, job.y1)
				doneCh <- struct{}{}
			}
		}()
		// Deferred AFTER putStrip so LIFO shuts down the worker BEFORE buffers return to the pool.
		defer func() {
			close(reqCh)
			<-workerDone
		}()

		for y := 0; y < height; y += stripRows {
			curEnd := min(y+stripRows, height)
			pending := false
			if curEnd < height {
				nextEnd := min(curEnd+stripRows, height)
				reqCh <- pngStripJob{
					dst: (*nextPtr)[:(nextEnd-curEnd)*rowLen],
					y0:  curEnd,
					y1:  nextEnd,
				}
				pending = true
			}
			_, writeErr := zw.Write((*curPtr)[:(curEnd-y)*rowLen])
			if pending {
				<-doneCh
			}
			if writeErr != nil {
				return false, writeErr
			}
			curPtr, nextPtr = nextPtr, curPtr
		}
	}
	if err := zw.Close(); err != nil {
		return false, err
	}

	if _, err := w.Write(pngSignature); err != nil {
		return false, err
	}
	var ihdr [13]byte
	binary.BigEndian.PutUint32(ihdr[0:4], uint32(width))
	binary.BigEndian.PutUint32(ihdr[4:8], uint32(height))
	ihdr[8] = bitDepth
	ihdr[9] = colorType
	if err := writeFastPNGChunk(w, []byte("IHDR"), ihdr[:]); err != nil {
		return false, err
	}
	// Write IDAT using precomputed CRC-32("IDAT").
	payload := zbuf.Bytes()
	var hdr [8]byte
	binary.BigEndian.PutUint32(hdr[0:4], uint32(len(payload)))
	copy(hdr[4:8], pngIDATTag)
	if _, err := w.Write(hdr[:]); err != nil {
		return false, err
	}
	if _, err := w.Write(payload); err != nil {
		return false, err
	}
	var tail [4]byte
	binary.BigEndian.PutUint32(tail[:], crc32.Update(pngIDATCRC, crc32.IEEETable, payload))
	if _, err := w.Write(tail[:]); err != nil {
		return false, err
	}
	if _, err := w.Write(pngIENDChunk); err != nil {
		return false, err
	}
	return true, nil
}

// filterPNGSubRows16 applies the PNG Sub filter (byte stride = bpp: 2 for Gray16, 6 for RGB16, 8 for RGBA16)
// across rows [y0, y1) of a 16-bit big-endian source buffer.
func filterPNGSubRows16(dst, pix []byte, stride, width, y0, y1, bpp int, opaque, isPremul, isGray16 bool) {
	rowLen := 1 + width*bpp
	for y := y0; y < y1; y++ {
		row := dst[(y-y0)*rowLen : (y-y0+1)*rowLen]
		row[0] = 1 // PNG Sub filter
		if isGray16 {
			srow := pix[y*stride : y*stride+width*2]
			var p0, p1 byte
			di := 1
			for si := 0; si < width*2; si += 2 {
				c0, c1 := srow[si], srow[si+1]
				row[di], row[di+1] = c0-p0, c1-p1
				p0, p1 = c0, c1
				di += 2
			}
			continue
		}
		srow := pix[y*stride : y*stride+width*8]
		if opaque {
			var p0, p1, p2, p3, p4, p5 byte
			di := 1
			for si := 0; si < width*8; si += 8 {
				c0, c1, c2, c3, c4, c5 := srow[si+0], srow[si+1], srow[si+2], srow[si+3], srow[si+4], srow[si+5]
				row[di+0] = c0 - p0
				row[di+1] = c1 - p1
				row[di+2] = c2 - p2
				row[di+3] = c3 - p3
				row[di+4] = c4 - p4
				row[di+5] = c5 - p5
				p0, p1, p2, p3, p4, p5 = c0, c1, c2, c3, c4, c5
				di += 6
			}
		} else if isPremul {
			var prev [8]byte
			di := 1
			for si := 0; si < width*8; si += 8 {
				r := uint32(srow[si+0])<<8 | uint32(srow[si+1])
				g := uint32(srow[si+2])<<8 | uint32(srow[si+3])
				b := uint32(srow[si+4])<<8 | uint32(srow[si+5])
				a := uint32(srow[si+6])<<8 | uint32(srow[si+7])
				switch a {
				case 0xFFFF:
				case 0:
					r, g, b = 0, 0, 0
				default:
					r = min((r*0xFFFF)/a, 0xFFFF)
					g = min((g*0xFFFF)/a, 0xFFFF)
					b = min((b*0xFFFF)/a, 0xFFFF)
				}
				cur := [8]byte{
					byte(r >> 8), byte(r),
					byte(g >> 8), byte(g),
					byte(b >> 8), byte(b),
					byte(a >> 8), byte(a),
				}
				for k := 0; k < 8; k++ {
					row[di+k] = cur[k] - prev[k]
				}
				prev = cur
				di += 8
			}
		} else {
			var prev [8]byte
			di := 1
			for si := 0; si < width*8; si += 8 {
				for k := 0; k < 8; k++ {
					c := srow[si+k]
					row[di+k] = c - prev[k]
					prev[k] = c
				}
				di += 8
			}
		}
	}
}

func filterPNGSubRows(dst, pix []byte, stride, width, y0, y1, bpp int, opaque, isPremul bool) {
	rowLen := 1 + width*bpp
	for y := y0; y < y1; y++ {
		srow := pix[y*stride : y*stride+width*4]
		row := dst[(y-y0)*rowLen : (y-y0+1)*rowLen]
		row[0] = 1 // PNG Sub filter
		if opaque {
			var pr, pg, pb byte
			di := 1
			for si := 0; si < width*4; si += 4 {
				r, g, bl := srow[si+0], srow[si+1], srow[si+2]
				row[di+0] = r - pr
				row[di+1] = g - pg
				row[di+2] = bl - pb
				pr, pg, pb = r, g, bl
				di += 3
			}
		} else if isPremul {
			var pr, pg, pb, pa byte
			di := 1
			for si := 0; si < width*4; si += 4 {
				r, g, bl, a := srow[si+0], srow[si+1], srow[si+2], srow[si+3]
				switch a {
				case 255:
				case 0:
					r, g, bl = 0, 0, 0
				default:
					// Match Go stdlib image/png writer & color.NRGBAModel.Convert bit-for-bit.
					const m = 0x101 * 0xffff
					a16 := uint32(a) * 0x101
					r = uint8((uint32(r) * m / a16) >> 8)
					g = uint8((uint32(g) * m / a16) >> 8)
					bl = uint8((uint32(bl) * m / a16) >> 8)
				}
				row[di+0] = r - pr
				row[di+1] = g - pg
				row[di+2] = bl - pb
				row[di+3] = a - pa
				pr, pg, pb, pa = r, g, bl, a
				di += 4
			}
		} else {
			var pr, pg, pb, pa byte
			di := 1
			for si := 0; si < width*4; si += 4 {
				r, g, bl, a := srow[si+0], srow[si+1], srow[si+2], srow[si+3]
				row[di+0] = r - pr
				row[di+1] = g - pg
				row[di+2] = bl - pb
				row[di+3] = a - pa
				pr, pg, pb, pa = r, g, bl, a
				di += 4
			}
		}
	}
}

// SaveCopyAtomic writes data safely to dstPath via a sibling temp file, refusing to overwrite srcPath.
func SaveCopyAtomic(srcPath, dstPath string, data []byte) (string, error) {
	if dstPath == "" {
		return "", fmt.Errorf("empty destination path")
	}
	absDst, err := filepath.Abs(dstPath)
	if err != nil {
		return "", err
	}
	absSrc, _ := filepath.Abs(srcPath)
	same := absSrc == absDst
	// Directory links can point two unrelated paths at the same original.
	if !same && srcPath != "" {
		if dst, err := os.Stat(absDst); err == nil {
			src, err := os.Stat(absSrc)
			same = err == nil && os.SameFile(src, dst)
		}
	}
	if absSrc != "" && same {
		candidate := SuggestCopyPathWithFormat(absSrc, "")
		for {
			err := SaveNewAtomic(context.Background(), candidate, data)
			if err == nil {
				return candidate, nil
			}
			if !os.IsExist(err) {
				return "", err
			}
			next := SuggestCopyPathWithFormat(absSrc, "")
			if candidate == next {
				return "", err
			}
			candidate = next
		}
	}
	if err := writeAtomic(absDst, data, nil, false); err != nil {
		return "", err
	}
	return absDst, nil
}

// SaveOverwriteAtomic atomically replaces dstPath via a sibling temp file + sync + rename.
func SaveOverwriteAtomic(dstPath string, data []byte) error {
	return SaveOverwriteChecked(dstPath, data, nil)
}

// SaveOverwriteChecked revalidates the source after staging the bytes, before each replacement.
func SaveOverwriteChecked(dstPath string, data []byte, check func() error) error {
	if dstPath == "" {
		return fmt.Errorf("empty destination path")
	}
	absDst, err := filepath.Abs(dstPath)
	if err != nil {
		return err
	}
	return writeAtomic(absDst, data, check, false)
}

// SaveNewAtomic commits a generated filename only if it is still free.
func SaveNewAtomic(ctx context.Context, path string, data []byte) error {
	return writeAtomic(path, data, ctx.Err, true)
}

func writeAtomic(absDst string, data []byte, check func() error, exclusive bool) error {
	dir := filepath.Dir(absDst)
	perm := os.FileMode(0o644)
	if info, err := os.Stat(absDst); err == nil {
		perm = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(dir, ".aicsiy-export-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(tmpPath, perm)
	}
	if exclusive {
		err := check()
		if err == nil {
			err = platform.MoveNewFile(tmpPath, absDst)
		}
		if err != nil {
			_ = os.Remove(tmpPath)
		}
		return err
	}
	var renameErr error
	for attempt := 0; attempt < 6; attempt++ {
		if check != nil {
			if err := check(); err != nil {
				_ = os.Remove(tmpPath)
				return err
			}
		}
		if renameErr = os.Rename(tmpPath, absDst); renameErr == nil {
			if runtime.GOOS == "windows" {
				_ = os.Chmod(absDst, perm)
			}
			return nil
		}
		time.Sleep(15 * time.Millisecond)
	}
	_ = os.Chmod(tmpPath, 0o600)
	_ = os.Remove(tmpPath)
	return renameErr
}

// SameFormatFamily reports whether two file extensions denote the same image container format
// (treating .jpg/.jpeg/.jpe/.jfif, .png/.apng, and .tif/.tiff as equivalent).
func SameFormatFamily(extA, extB string) bool {
	norm := func(ext string) string {
		e := strings.ToLower(strings.TrimSpace(ext))
		switch e {
		case ".jpeg", ".jpe", ".jfif":
			return ".jpg"
		case ".apng":
			return ".png"
		case ".tiff":
			return ".tif"
		default:
			return e
		}
	}
	return norm(extA) == norm(extB)
}

// SuggestCopyPathWithFormat returns a non-colliding sibling path using preferredExt ("auto" or "" follows source).
func SuggestCopyPathWithFormat(srcPath, preferredExt string) string {
	return SuggestCopyPathWithSuffix(srcPath, "_edited", preferredExt)
}

// SuggestCopyPathWithSuffix returns a non-colliding sibling path using the provided filename suffix
// (defaulting to "_edited" when empty) and preferredExt ("auto" or "" follows source).
func SuggestCopyPathWithSuffix(srcPath, suffix, preferredExt string) string {
	if suffix == "" {
		suffix = "_edited"
	}
	if srcPath == "" {
		return "aicsiy" + suffix + ".png"
	}
	dir := filepath.Dir(srcPath)
	ext := strings.ToLower(filepath.Ext(srcPath))
	stem := strings.TrimSuffix(filepath.Base(srcPath), filepath.Ext(srcPath))

	preferredExt = strings.ToLower(strings.TrimSpace(preferredExt))
	outExt := ".png"
	switch preferredExt {
	case ".png", ".apng", ".jpg", ".webp", ".tif", ".tiff", ".bmp", ".avif", ".jxl", ".heic", ".heif":
		outExt = preferredExt
	case ".jpeg", ".jpe", ".jfif":
		outExt = ".jpg"
	default:
		switch ext {
		case ".jpg", ".jpeg", ".jpe", ".jfif":
			outExt = ".jpg"
		case ".webp":
			outExt = ".webp"
		case ".tif", ".tiff":
			outExt = ".tif"
		case ".bmp":
			outExt = ".bmp"
		case ".avif":
			outExt = ".avif"
		case ".jxl":
			outExt = ".jxl"
		case ".heic", ".heif":
			outExt = ext
		}
	}

	cand := filepath.Join(dir, stem+suffix+outExt)
	if _, err := os.Lstat(cand); os.IsNotExist(err) {
		return cand
	}
	for n := 2; n < 1000; n++ {
		cand = filepath.Join(dir, fmt.Sprintf("%s%s_%d%s", stem, suffix, n, outExt))
		if _, err := os.Lstat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return filepath.Join(dir, stem+suffix+"_copy"+outExt)
}

var exportBayer4x4 = [4][4]uint32{
	{0, 8, 2, 10},
	{12, 4, 14, 6},
	{3, 11, 1, 9},
	{15, 7, 13, 5},
}

// dither16To8 converts a 16-bit channel value [0..65535] to 8-bit [0..255] using 4x4 Bayer ordered dithering,
// preventing smooth-gradient posterization when exporting 16-bit RAW/PNG/TIFF down to 8-bit JPEG/PNG/WebP.
func dither16To8(v16 uint32, bayer uint32) uint8 {
	if v16 == 0 {
		return 0
	}
	if v16 >= 65535 {
		return 255
	}
	// Exact fixed-point: round((v16*255)/65535 + (bayer+0.5)/16 - 0.5)
	// Scaled by 65535*32: v16*255*32 + (2*bayer + 1)*65535 = v16*8160 + (2*bayer+1)*65535
	num := v16*8160 + (2*bayer+1)*65535
	q := num / (65535 * 32)
	if q > 255 {
		return 255
	}
	return uint8(q)
}

func toNRGBA(src image.Image) *image.NRGBA {
	if m, ok := src.(*image.NRGBA); ok && m.Bounds().Min == (image.Point{}) {
		return m
	}
	if rad, ok := src.(*radiance.Image); ok {
		return rad.ToSDRNRGBA()
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	parallelExportRows(w, h, func(y0, y1 int) {
		switch s := src.(type) {
		case *image.NRGBA:
			for y := y0; y < y1; y++ {
				copy(dst.Pix[y*dst.Stride:][:w*4], s.Pix[y*s.Stride:][:w*4])
			}
		case *image.RGBA:
			for y := y0; y < y1; y++ {
				srow := s.Pix[y*s.Stride:][:w*4]
				drow := dst.Pix[y*dst.Stride:][:w*4]
				for i := 0; i < len(drow); i += 4 {
					_ = srow[i+3]
					_ = drow[i+3]
					r, g, bl, a := srow[i], srow[i+1], srow[i+2], srow[i+3]
					switch a {
					case 0xFF:
						drow[i], drow[i+1], drow[i+2], drow[i+3] = r, g, bl, a
					case 0:
						// The destination already contains a transparent black pixel.
					default:
						a32 := uint32(a)
						drow[i] = uint8(min((uint32(r)*255+a32/2)/a32, 255))
						drow[i+1] = uint8(min((uint32(g)*255+a32/2)/a32, 255))
						drow[i+2] = uint8(min((uint32(bl)*255+a32/2)/a32, 255))
						drow[i+3] = a
					}
				}
			}
		case *image.NRGBA64:
			for y := y0; y < y1; y++ {
				srow := s.Pix[y*s.Stride:][:w*8]
				drow := dst.Pix[y*dst.Stride:][:w*4]
				brow := exportBayer4x4[y&3]
				for x := 0; x < w; x++ {
					si := x * 8
					di := x * 4
					bv := brow[x&3]
					r16 := uint32(srow[si])<<8 | uint32(srow[si+1])
					g16 := uint32(srow[si+2])<<8 | uint32(srow[si+3])
					b16 := uint32(srow[si+4])<<8 | uint32(srow[si+5])
					a16 := uint32(srow[si+6])<<8 | uint32(srow[si+7])
					drow[di+0] = dither16To8(r16, bv)
					drow[di+1] = dither16To8(g16, bv)
					drow[di+2] = dither16To8(b16, bv)
					drow[di+3] = uint8((a16*255 + 32767) / 65535)
				}
			}
		case *image.RGBA64:
			for y := y0; y < y1; y++ {
				srow := s.Pix[y*s.Stride:][:w*8]
				drow := dst.Pix[y*dst.Stride:][:w*4]
				brow := exportBayer4x4[y&3]
				for x := 0; x < w; x++ {
					si := x * 8
					di := x * 4
					a16 := uint32(srow[si+6])<<8 | uint32(srow[si+7])
					if a16 == 0 {
						continue
					}
					bv := brow[x&3]
					r16 := uint32(srow[si])<<8 | uint32(srow[si+1])
					g16 := uint32(srow[si+2])<<8 | uint32(srow[si+3])
					b16 := uint32(srow[si+4])<<8 | uint32(srow[si+5])
					if a16 == 65535 {
						drow[di+0] = dither16To8(r16, bv)
						drow[di+1] = dither16To8(g16, bv)
						drow[di+2] = dither16To8(b16, bv)
						drow[di+3] = 255
					} else {
						ur := min((r16*65535+a16/2)/a16, 65535)
						ug := min((g16*65535+a16/2)/a16, 65535)
						ub := min((b16*65535+a16/2)/a16, 65535)
						drow[di+0] = dither16To8(ur, bv)
						drow[di+1] = dither16To8(ug, bv)
						drow[di+2] = dither16To8(ub, bv)
						drow[di+3] = uint8((a16*255 + 32767) / 65535)
					}
				}
			}
		case *image.Gray16:
			for y := y0; y < y1; y++ {
				srow := s.Pix[y*s.Stride:][:w*2]
				drow := dst.Pix[y*dst.Stride:][:w*4]
				brow := exportBayer4x4[y&3]
				for x := 0; x < w; x++ {
					v16 := uint32(srow[x*2])<<8 | uint32(srow[x*2+1])
					v8 := dither16To8(v16, brow[x&3])
					di := x * 4
					drow[di+0], drow[di+1], drow[di+2], drow[di+3] = v8, v8, v8, 255
				}
			}
		case *image.YCbCr:
			for y := y0; y < y1; y++ {
				py := b.Min.Y + y
				yrow := s.Y[y*s.YStride:][:w]
				drow := dst.Pix[y*dst.Stride:][:w*4]
				for x, luma := range yrow {
					ci := s.COffset(b.Min.X+x, py)
					r, g, bl := color.YCbCrToRGB(luma, s.Cb[ci], s.Cr[ci])
					i := x * 4
					_ = drow[i+3]
					drow[i], drow[i+1], drow[i+2], drow[i+3] = r, g, bl, 0xFF
				}
			}
		case *image.NYCbCrA:
			for y := y0; y < y1; y++ {
				py := b.Min.Y + y
				yrow := s.Y[y*s.YStride:][:w]
				arow := s.A[y*s.AStride:][:w]
				drow := dst.Pix[y*dst.Stride:][:w*4]
				for x, luma := range yrow {
					ci := s.COffset(b.Min.X+x, py)
					r, g, bl := color.YCbCrToRGB(luma, s.Cb[ci], s.Cr[ci])
					i := x * 4
					_ = drow[i+3]
					drow[i], drow[i+1], drow[i+2], drow[i+3] = r, g, bl, arow[x]
				}
			}
		default:
			for y := y0; y < y1; y++ {
				for x := 0; x < w; x++ {
					dst.SetNRGBA(x, y, color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA))
				}
			}
		}
	})
	return dst
}

func parallelExportRows(w, h int, run func(y0, y1 int)) {
	workers := min(runtime.GOMAXPROCS(0), max(1, h/32))
	if w*h < 262144 || workers == 1 {
		run(0, h)
		return
	}
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		y0, y1 := i*h/workers, (i+1)*h/workers
		wg.Go(func() { run(y0, y1) })
	}
	wg.Wait()
}

func sampleNearestNRGBA(img *image.NRGBA, x, y float64) (r, g, b, a float64) {
	w := img.Bounds().Dx()
	h := img.Bounds().Dy()
	ix := clampInt(int(math.Floor(x+0.5)), 0, w-1)
	iy := clampInt(int(math.Floor(y+0.5)), 0, h-1)
	p := img.PixOffset(ix, iy)
	c := img.Pix[p : p+4]
	const inv255 = 1.0 / 255.0
	return float64(c[0]) * inv255, float64(c[1]) * inv255, float64(c[2]) * inv255, float64(c[3]) * inv255
}

func sampleBilinearNRGBA(img *image.NRGBA, x, y float64) (r, g, b, a float64) {
	w := img.Bounds().Dx()
	h := img.Bounds().Dy()
	x0 := int(math.Floor(x))
	y0 := int(math.Floor(y))
	fx := x - float64(x0)
	fy := y - float64(y0)

	x1 := clampInt(x0+1, 0, w-1)
	y1 := clampInt(y0+1, 0, h-1)
	x0 = clampInt(x0, 0, w-1)
	y0 = clampInt(y0, 0, h-1)

	p00 := img.PixOffset(x0, y0)
	p10 := img.PixOffset(x1, y0)
	p01 := img.PixOffset(x0, y1)
	p11 := img.PixOffset(x1, y1)
	c00 := img.Pix[p00 : p00+4]
	c10 := img.Pix[p10 : p10+4]
	c01 := img.Pix[p01 : p01+4]
	c11 := img.Pix[p11 : p11+4]

	w00 := (1 - fx) * (1 - fy)
	w10 := fx * (1 - fy)
	w01 := (1 - fx) * fy
	w11 := fx * fy

	const inv255 = 1.0 / 255.0
	a00, a10, a01, a11 := c00[3], c10[3], c01[3], c11[3]
	if a00&a10&a01&a11 == 255 {
		r = (float64(c00[0])*w00 + float64(c10[0])*w10 + float64(c01[0])*w01 + float64(c11[0])*w11) * inv255
		g = (float64(c00[1])*w00 + float64(c10[1])*w10 + float64(c01[1])*w01 + float64(c11[1])*w11) * inv255
		b = (float64(c00[2])*w00 + float64(c10[2])*w10 + float64(c01[2])*w01 + float64(c11[2])*w11) * inv255
		return r, g, b, 1
	}

	wa00 := w00 * (float64(a00) * inv255)
	wa10 := w10 * (float64(a10) * inv255)
	wa01 := w01 * (float64(a01) * inv255)
	wa11 := w11 * (float64(a11) * inv255)
	a = wa00 + wa10 + wa01 + wa11
	if a <= 1e-6 {
		return 0, 0, 0, 0
	}
	invA := inv255 / a
	r = (float64(c00[0])*wa00 + float64(c10[0])*wa10 + float64(c01[0])*wa01 + float64(c11[0])*wa11) * invA
	g = (float64(c00[1])*wa00 + float64(c10[1])*wa10 + float64(c01[1])*wa01 + float64(c11[1])*wa11) * invA
	b = (float64(c00[2])*wa00 + float64(c10[2])*wa10 + float64(c01[2])*wa01 + float64(c11[2])*wa11) * invA
	return
}

func flattenForJPEG(src image.Image, matte color.RGBA) *image.RGBA {
	// JPEG and BMP encoders only read the result. Opaque straight and
	// premultiplied pixels have identical bytes, including in strided subimages.
	switch m := src.(type) {
	case *image.RGBA:
		b := m.Rect
		if b.Dx() > 0 && b.Dy() > 0 && isOpaque8BitAlpha(m.Pix[m.PixOffset(b.Min.X, b.Min.Y):], m.Stride, b.Dx(), b.Dy()) {
			return m
		}
	case *image.NRGBA:
		b := m.Rect
		if b.Dx() > 0 && b.Dy() > 0 && isOpaque8BitAlpha(m.Pix[m.PixOffset(b.Min.X, b.Min.Y):], m.Stride, b.Dx(), b.Dy()) {
			return &image.RGBA{Pix: m.Pix, Stride: m.Stride, Rect: m.Rect}
		}
	}
	nrgba := toNRGBA(src)
	w, h := nrgba.Rect.Dx(), nrgba.Rect.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	mr, mg, mb := uint32(matte.R), uint32(matte.G), uint32(matte.B)
	parallelExportRows(w, h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			srow := nrgba.Pix[y*nrgba.Stride:][:w*4]
			drow := dst.Pix[y*dst.Stride:][:w*4]
			for i := 0; i < len(drow); i += 4 {
				_ = srow[i+3]
				_ = drow[i+3]
				a := uint32(srow[i+3])
				if a == 0xFF {
					drow[i], drow[i+1], drow[i+2], drow[i+3] = srow[i], srow[i+1], srow[i+2], 0xFF
					continue
				}
				inv := 255 - a
				drow[i] = uint8((uint32(srow[i])*a + mr*inv + 127) / 255)
				drow[i+1] = uint8((uint32(srow[i+1])*a + mg*inv + 127) / 255)
				drow[i+2] = uint8((uint32(srow[i+2])*a + mb*inv + 127) / 255)
				drow[i+3] = 0xFF
			}
		}
	})
	return dst
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func catmullRomWeight(t float64) float64 {
	t = math.Abs(t)
	if t <= 1 {
		return (1.5*t-2.5)*t*t + 1.0
	}
	if t < 2 {
		return ((-0.5*t+2.5)*t-4.0)*t + 2.0
	}
	return 0
}

func sampleCatmullRomNRGBA(img *image.NRGBA, x, y float64) (r, g, b, a float64) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	ix := int(math.Floor(x))
	iy := int(math.Floor(y))
	fx := x - float64(ix)
	fy := y - float64(iy)

	var wx, wy [4]float64
	for i := 0; i < 4; i++ {
		wx[i] = catmullRomWeight(float64(i-1) - fx)
		wy[i] = catmullRomWeight(float64(i-1) - fy)
	}
	const inv255 = 1.0 / 255.0
	var wr, wg, wb, wa, wsum float64
	for j := 0; j < 4; j++ {
		sy := clampInt(iy+j-1, 0, h-1)
		rowOff := sy * img.Stride
		for i := 0; i < 4; i++ {
			sx := clampInt(ix+i-1, 0, w-1)
			wt := wx[i] * wy[j]
			p := img.Pix[rowOff+sx*4:]
			pa := float64(p[3]) * inv255
			wa += wt * pa
			wsum += wt
			wr += wt * pa * float64(p[0]) * inv255
			wg += wt * pa * float64(p[1]) * inv255
			wb += wt * pa * float64(p[2]) * inv255
		}
	}
	if wsum != 0 {
		a = clamp01(wa / wsum)
	}
	if wa > 1e-6 {
		r = clamp01(wr / wa)
		g = clamp01(wg / wa)
		b = clamp01(wb / wa)
	}
	return r, g, b, a
}

// sampleAreaNRGBA performs crisp separable Lanczos-2 downscaling for moderate ratios (<= 2.5x)
// and exact fractional area-overlap supersampling for larger ratios (> 2.5x).
func sampleAreaNRGBA(img *image.NRGBA, cx, cy, scaleX, scaleY float64) (r, g, b, a float64) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	sxScale := max(scaleX, 1.0)
	syScale := max(scaleY, 1.0)
	const inv255 = 1.0 / 255.0

	if sxScale <= 2.5 && syScale <= 2.5 {
		rx := 2.0 * sxScale
		ry := 2.0 * syScale
		invSX := 1.0 / sxScale
		invSY := 1.0 / syScale
		x0 := max(int(math.Ceil(cx-rx)), 0)
		x1 := min(int(math.Floor(cx+rx)), w-1)
		y0 := max(int(math.Ceil(cy-ry)), 0)
		y1 := min(int(math.Floor(cy+ry)), h-1)
		if x0 > x1 {
			x0 = clampInt(int(math.Round(cx)), 0, w-1)
			x1 = x0
		}
		if y0 > y1 {
			y0 = clampInt(int(math.Round(cy)), 0, h-1)
			y1 = y0
		}
		var wxBuf [16]float64
		nx := x1 - x0 + 1
		var wxSum float64
		for i := 0; i < nx; i++ {
			wt := lanczos2Weight((float64(x0+i) - cx) * invSX)
			wxBuf[i] = wt
			wxSum += wt
		}
		if wxSum == 0 {
			wxBuf[0] = 1
			wxSum = 1
		}
		var wr, wg, wb, wa, wsum float64
		for y := y0; y <= y1; y++ {
			wy := lanczos2Weight((float64(y) - cy) * invSY)
			if wy == 0 {
				continue
			}
			rowOff := y * img.Stride
			for i := 0; i < nx; i++ {
				x := x0 + i
				p := img.Pix[rowOff+x*4:]
				pa := float64(p[3]) * inv255
				wt := wxBuf[i] * wy
				wa += wt * pa
				wsum += wt
				wr += wt * pa * float64(p[0]) * inv255
				wg += wt * pa * float64(p[1]) * inv255
				wb += wt * pa * float64(p[2]) * inv255
			}
		}
		if wsum != 0 {
			a = clamp01(wa / wsum)
		}
		if wa > 1e-6 {
			r = clamp01(wr / wa)
			g = clamp01(wg / wa)
			b = clamp01(wb / wa)
		}
		return r, g, b, a
	}

	rx := sxScale * 0.5
	ry := syScale * 0.5
	loX, hiX := cx-rx, cx+rx
	loY, hiY := cy-ry, cy+ry
	x0 := clampInt(int(math.Floor(loX+0.5)), 0, w-1)
	x1 := clampInt(int(math.Ceil(hiX-0.5)), 0, w-1)
	y0 := clampInt(int(math.Floor(loY+0.5)), 0, h-1)
	y1 := clampInt(int(math.Ceil(hiY-0.5)), 0, h-1)
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	// Cap kernel span for ultra-large downsample ratios with uniform stride sampling.
	stepX := max((x1-x0+1)/12, 1)
	stepY := max((y1-y0+1)/12, 1)
	var sr, sg, sb, sa, wsum float64
	for y := y0; y <= y1; y += stepY {
		wy := 1.0
		if stepY == 1 {
			wy = min(float64(y)+0.5, hiY) - max(float64(y)-0.5, loY)
			if wy <= 0 {
				continue
			}
		}
		rowOff := y * img.Stride
		for x := x0; x <= x1; x += stepX {
			wx := 1.0
			if stepX == 1 {
				wx = min(float64(x)+0.5, hiX) - max(float64(x)-0.5, loX)
				if wx <= 0 {
					continue
				}
			}
			wt := wx * wy
			p := img.Pix[rowOff+x*4:]
			pa := float64(p[3]) * inv255
			wa := wt * pa
			sr += float64(p[0]) * inv255 * wa
			sg += float64(p[1]) * inv255 * wa
			sb += float64(p[2]) * inv255 * wa
			sa += wa
			wsum += wt
		}
	}
	if wsum <= 0 {
		return 0, 0, 0, 0
	}
	a = clamp01(sa / wsum)
	if sa > 1e-6 {
		r = clamp01(sr / sa)
		g = clamp01(sg / sa)
		b = clamp01(sb / sa)
	}
	return r, g, b, a
}
