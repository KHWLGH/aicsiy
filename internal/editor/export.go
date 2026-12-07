package editor

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"aicsiy/internal/radiance"

	"github.com/gen2brain/gav1d/avif"
	"github.com/gen2brain/h265/heic"
	"github.com/gen2brain/jxl"
	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
)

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

	bounds := image.Rect(0, 0, outW, outH)
	var dst image.Image
	var sample func(x, y float64) (float64, float64, float64, float64)
	var write func(x, y int, r, g, b, a float64)
	var input, out8 *image.NRGBA
	linear, isHDR := src.(*radiance.Image)
	deep := src.ColorModel() == color.NRGBA64Model || src.ColorModel() == color.RGBA64Model || src.ColorModel() == color.Gray16Model
	switch {
	case isHDR:
		out := radiance.New(outW, outH)
		dst = out
		sample = wideSampler(sw, sh, linear.Straight)
		write = func(x, y int, r, g, b, a float64) { out.Set(y*outW+x, r, g, b, a) }
	case deep:
		out := image.NewNRGBA64(bounds)
		dst = out
		read := radiance.StraightSampler(src)
		sample = wideSampler(sw, sh, func(i int) (float64, float64, float64, float64) {
			p := read(sb.Min.X+i%sw, sb.Min.Y+i/sw)
			return float64(p.R) / 65535, float64(p.G) / 65535, float64(p.B) / 65535, float64(p.A) / 65535
		})
		write = func(x, y int, r, g, b, a float64) {
			out.SetNRGBA64(x, y, color.NRGBA64{R: uint16(clamp01(r)*65535 + .5), G: uint16(clamp01(g)*65535 + .5), B: uint16(clamp01(b)*65535 + .5), A: uint16(clamp01(a)*65535 + .5)})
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

	aspect := float64(ow) / float64(oh)
	hasWarp := math.Abs(recipe.StraightenDeg) > 0.005 || recipe.HasPerspectiveEdits()
	h0, h1, h2, _ := BuildUVHomography(recipe.StraightenDeg, recipe.PerspectiveV, recipe.PerspectiveH, aspect)

	hasGrade := recipe.HasColorEdits()
	hasSpatial := recipe.HasSpatialDetailEdits()
	hasSharpness := recipe.Sharpness > 0.05
	hasClarity := math.Abs(recipe.Clarity) > 0.05
	rClar := clampF(math.Min(float64(sw), float64(sh))*0.006, 1.5, 10.0)
	// IsFull also accepts small insets, which still require resampling.
	aligned := out8 != nil && !hasWarp && !recipe.HasResizeEdits() && crop == FullCrop() && outW == ow && outH == oh

	var curveLUT *CurveLUT256
	if hasGrade && recipe.HasCurveEdits() {
		built := BuildCurveLUT256(recipe)
		curveLUT = &built
	}
	var gradeEval GradeEvaluator
	if hasGrade {
		gradeEval = NewGradeEvaluator(recipe, curveLUT)
	}

	sampleLumaAt := func(x, y, headroom float64) float64 {
		nr, ng, nb, na := sample(x, y)
		if na <= 0.0001 {
			return 0
		}
		if isHDR {
			nr, ng, nb = radiance.SRGB(max(0, nr*exposure/headroom)), radiance.SRGB(max(0, ng*exposure/headroom)), radiance.SRGB(max(0, nb*exposure/headroom))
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
				renderAlignedNRGBARows(out8, input, recipe, rotSteps, gradeEval, hasGrade, rClar, y0, y1)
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

					if recipe.FlipH {
						su = 1.0 - su
					}
					if recipe.FlipV {
						sv = 1.0 - sv
					}

					var srcU, srcV float64
					switch rotSteps {
					case 1:
						srcU, srcV = sv, 1.0-su
					case 2:
						srcU, srcV = 1.0-su, 1.0-sv
					case 3:
						srcU, srcV = 1.0-sv, su
					default:
						srcU, srcV = su, sv
					}

					sx := srcU*float64(sw) - 0.5
					sy := srcV*float64(sh) - 0.5
					if out8 != nil {
						var r, g, b, a float64
						if outW < cropW/2 || outH < cropH/2 {
							r, g, b, a = sampleAreaNRGBA(input, sx, sy, float64(cropW)/float64(outW), float64(cropH)/float64(outH))
						} else if recipe.HasResizeEdits() {
							r, g, b, a = sampleCatmullRomNRGBA(input, sx, sy)
						} else {
							r, g, b, a = sampleBilinearNRGBA(input, sx, sy)
						}
						if a > 0.0001 && hasGrade {
							if hasSpatial {
								var lumCross, lumDiag float64
								if hasSharpness {
									lumCross = 0.25 * (sampleExportLuma(input, sx-1, sy) + sampleExportLuma(input, sx+1, sy) + sampleExportLuma(input, sx, sy-1) + sampleExportLuma(input, sx, sy+1))
								}
								if hasClarity {
									lumDiag = sampleExportClarity(input, sx, sy, rClar)
								}
								r, g, b = ApplySpatialDetailSRGB(r, g, b, lumCross, lumDiag, recipe.Clarity, recipe.Sharpness)
							}
							r, g, b = gradeEval.Eval(r, g, b)
							r, g, b = ApplyVignetteSRGB(r, g, b, outU, outV, recipe.Vignette)
						}
						p := row[ox*4:][:4]
						p[0] = uint8(clamp01(r)*255 + .5)
						p[1] = uint8(clamp01(g)*255 + .5)
						p[2] = uint8(clamp01(b)*255 + .5)
						p[3] = uint8(clamp01(a)*255 + .5)
						continue
					}
					r, g, b, a := sample(sx, sy)
					if isHDR {
						r, g, b = r*exposure, g*exposure, b*exposure
					}
					if a > 0.0001 && hasGrade {
						headroom := 1.0
						if isHDR {
							headroom = max(1, r, g, b)
							r, g, b = radiance.SRGB(max(0, r/headroom)), radiance.SRGB(max(0, g/headroom)), radiance.SRGB(max(0, b/headroom))
						}
						if hasSpatial {
							var lumCross, lumDiag float64
							if recipe.Sharpness > 0.05 {
								lumCross = 0.25 * (sampleLumaAt(sx-1, sy, headroom) + sampleLumaAt(sx+1, sy, headroom) + sampleLumaAt(sx, sy-1, headroom) + sampleLumaAt(sx, sy+1, headroom))
							}
							if math.Abs(recipe.Clarity) > 0.05 {
								lumDiag = 0.25 * (sampleLumaAt(sx-rClar, sy-rClar, headroom) + sampleLumaAt(sx+rClar, sy-rClar, headroom) + sampleLumaAt(sx-rClar, sy+rClar, headroom) + sampleLumaAt(sx+rClar, sy+rClar, headroom))
							}
							r, g, b = ApplySpatialDetailSRGB(r, g, b, lumCross, lumDiag, recipe.Clarity, recipe.Sharpness)
						}
						r, g, b = gradeEval.Eval(r, g, b)
						r, g, b = ApplyVignetteSRGB(r, g, b, (float64(ox)+0.5)/float64(outW), (float64(oy)+0.5)/float64(outH), recipe.Vignette)
						if isHDR {
							r, g, b = radiance.Linear(r)*headroom, radiance.Linear(g)*headroom, radiance.Linear(b)*headroom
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

func renderAlignedNRGBARows(dst, input *image.NRGBA, recipe Recipe, rotSteps int, gradeEval GradeEvaluator, hasGrade bool, rClar float64, y0, y1 int) {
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
		for oy := y0; oy < y1; oy++ {
			start := origin.Add(stepY.Mul(oy))
			si := start.Y*input.Stride + start.X*4
			row := dst.Pix[oy*dst.Stride:][:ow*4]
			if step == 4 {
				copy(row, input.Pix[si:si+len(row)])
				continue
			}
			for di := 0; di < len(row); di += 4 {
				copy(row[di:di+4], input.Pix[si:si+4])
				si += step
			}
		}
		return
	}

	hasSharpness := recipe.Sharpness > 0.05
	hasClarity := math.Abs(recipe.Clarity) > 0.05
	for oy := y0; oy < y1; oy++ {
		v := (float64(oy) + 0.5) / float64(oh)
		row := dst.Pix[oy*dst.Stride:][:ow*4]
		start := origin.Add(stepY.Mul(oy))
		for ox, sx, sy := 0, start.X, start.Y; ox < ow; ox, sx, sy = ox+1, sx+stepX.X, sy+stepX.Y {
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
			r, g, b = ApplyVignetteSRGB(r, g, b, (float64(ox)+0.5)/float64(ow), v, recipe.Vignette)
			out := row[ox*4:][:4]
			out[0] = uint8(clamp01(r)*255 + .5)
			out[1] = uint8(clamp01(g)*255 + .5)
			out[2] = uint8(clamp01(b)*255 + .5)
			out[3] = uint8(clamp01(a)*255 + .5)
		}
	}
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
	Quality          int            // 60..100 for lossy codecs (JPEG, AVIF, JXL, HEIC)
	PreserveMetadata bool           // Keep EXIF (Orientation=1), XMP, and ICC profiles
	StripEXIF        bool           // Strip privacy metadata (EXIF & XMP) while keeping ICC color profile
	StripThumbnail   bool           // Scrub embedded EXIF IFD1 thumbnail when pixels were edited (crop/mosaic/grade)
	AlphaMatte       *color.RGBA    // Background matte color when flattening alpha to JPEG/BMP (nil = pure white #FFFFFF)
	Metadata         SourceMetadata // Pre-extracted metadata (if empty and SourcePath != "", extracted automatically)
	SourcePath       string         // Optional source path for metadata extraction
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

	// Resolve source metadata up front so HEIC native options & wide-gamut sRGB safety can use it.
	var meta SourceMetadata
	if opts.PreserveMetadata || opts.StripEXIF || opts.SourcePath != "" || !opts.Metadata.IsEmpty() {
		meta = opts.Metadata
		if meta.IsEmpty() && opts.SourcePath != "" {
			meta = ExtractMetadataFile(opts.SourcePath)
		}
	}
	srcICC := meta.ICC
	keepMeta := opts.PreserveMetadata || opts.StripEXIF
	if keepMeta {
		if opts.StripEXIF {
			// Strip privacy metadata (EXIF & XMP) while keeping ICC color profile for accurate color reproduction.
			meta.EXIF = nil
			meta.XMP = nil
		} else if opts.StripThumbnail && len(meta.EXIF) > 0 {
			// Scrub stale unedited IFD1 thumbnail so cropped/mosaicked exports never leak original imagery.
			meta.EXIF = StripEXIFThumbnail(meta.EXIF)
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

	canEmbedICC := ext == "" || ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".webp" || ext == ".tif" || ext == ".tiff" || ext == ".heic" || ext == ".heif"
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
	heicInjected := false
	switch ext {
	case ".jpg", ".jpeg":
		if err := jpeg.Encode(&buf, flattenForJPEG(img, matte), &jpeg.Options{Quality: quality}); err != nil {
			return nil, err
		}
	case ".webp":
		encoded, err := EncodeWebPLossless(img)
		if err != nil {
			return nil, err
		}
		buf.Write(encoded)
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
		if err := avif.Encode(&buf, img, avif.EncodeOptions{Quality: q, Speed: 6}); err != nil {
			return nil, err
		}
	case ".jxl":
		if err := jxl.Encode(&buf, img, jxl.EncodeOptions{Quality: quality, Effort: 4}); err != nil {
			return nil, err
		}
	case ".heic", ".heif":
		q := clampInt(58+(quality-60), 58, 96)
		hOpts := heic.EncodeOptions{Quality: q}
		if !wide {
			switch img.ColorModel() {
			case color.NRGBA64Model, color.RGBA64Model, color.Gray16Model:
				hOpts.BitDepth = 12
			}
		}
		if !meta.IsEmpty() {
			if len(meta.ICC) > 0 && !wide {
				hOpts.ICC = meta.ICC
			}
			if len(meta.EXIF) > 0 {
				hOpts.Exif = ResetEXIFOrientation(meta.EXIF)
			}
			if len(meta.XMP) > 0 {
				hOpts.XMP = meta.XMP
			}
			heicInjected = true
		}
		if err := heic.Encode(&buf, img, hOpts); err != nil {
			return nil, err
		}
	case "", ".png":
		if err := png.Encode(&buf, img); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported export format %q", ext)
	}
	raw := buf.Bytes()
	if wide && pngOut {
		raw = radiance.TagPNG(raw)
	}
	if !heicInjected && !meta.IsEmpty() {
		raw = InjectMetadata(raw, ext, meta)
	}
	return raw, nil
}

// EncodeClipboardPNG encodes a lossless PNG with a compression level tuned for speed.
func EncodeClipboardPNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	hdr, wide := img.(*radiance.Image)
	if wide {
		img = hdr.PQImage()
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

// SaveCopyAtomic writes data safely to dstPath via a sibling temp file, refusing to overwrite srcPath.
func SaveCopyAtomic(srcPath, dstPath string, data []byte) (string, error) {
	if dstPath == "" {
		return "", fmt.Errorf("empty destination path")
	}
	absSrc, _ := filepath.Abs(srcPath)
	absDst, _ := filepath.Abs(dstPath)
	if absSrc != "" && strings.EqualFold(absSrc, absDst) {
		dstPath = SuggestCopyPathWithFormat(absDst, "")
		absDst = dstPath
	}
	if err := writeAtomic(absDst, data); err != nil {
		return "", err
	}
	return absDst, nil
}

// SaveOverwriteAtomic atomically replaces dstPath via a sibling temp file + sync + rename.
func SaveOverwriteAtomic(dstPath string, data []byte) error {
	if dstPath == "" {
		return fmt.Errorf("empty destination path")
	}
	absDst, err := filepath.Abs(dstPath)
	if err != nil {
		return err
	}
	return writeAtomic(absDst, data)
}

func writeAtomic(absDst string, data []byte) error {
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
	_ = os.Chmod(tmpPath, perm)
	var renameErr error
	for attempt := 0; attempt < 6; attempt++ {
		if renameErr = os.Rename(tmpPath, absDst); renameErr == nil {
			return nil
		}
		time.Sleep(15 * time.Millisecond)
	}
	_ = os.Remove(tmpPath)
	return renameErr
}

// SuggestCopyPath returns a non-colliding sibling output path matching source format.
func SuggestCopyPath(srcPath string) string {
	return SuggestCopyPathWithFormat(srcPath, "")
}

// SuggestCopyPathWithFormat returns a non-colliding sibling path using preferredExt ("auto" or "" follows source).
func SuggestCopyPathWithFormat(srcPath, preferredExt string) string {
	if srcPath == "" {
		return "aicsiy_edited.png"
	}
	dir := filepath.Dir(srcPath)
	ext := strings.ToLower(filepath.Ext(srcPath))
	stem := strings.TrimSuffix(filepath.Base(srcPath), filepath.Ext(srcPath))

	preferredExt = strings.ToLower(strings.TrimSpace(preferredExt))
	outExt := ".png"
	switch preferredExt {
	case ".png", ".jpg", ".webp", ".tif", ".tiff", ".bmp", ".avif", ".jxl", ".heic", ".heif":
		outExt = preferredExt
	case ".jpeg":
		outExt = ".jpg"
	default:
		switch ext {
		case ".jpg", ".jpeg":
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

	cand := filepath.Join(dir, stem+"_edited"+outExt)
	if _, err := os.Stat(cand); os.IsNotExist(err) {
		return cand
	}
	for n := 2; n < 1000; n++ {
		cand = filepath.Join(dir, fmt.Sprintf("%s_edited_%d%s", stem, n, outExt))
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return filepath.Join(dir, stem+"_edited_copy"+outExt)
}

func toNRGBA(src image.Image) *image.NRGBA {
	if m, ok := src.(*image.NRGBA); ok && m.Bounds().Min == (image.Point{}) {
		return m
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

// sampleAreaNRGBA performs box/area-averaged supersampling for sharp, aliasing-free downscaling.
func sampleAreaNRGBA(img *image.NRGBA, cx, cy, scaleX, scaleY float64) (r, g, b, a float64) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	rx := max(scaleX*0.5, 0.5)
	ry := max(scaleY*0.5, 0.5)
	x0 := clampInt(int(math.Floor(cx-rx)), 0, w-1)
	x1 := clampInt(int(math.Ceil(cx+rx)), 0, w-1)
	y0 := clampInt(int(math.Floor(cy-ry)), 0, h-1)
	y1 := clampInt(int(math.Ceil(cy+ry)), 0, h-1)
	// Cap kernel span for ultra-large downsample ratios with uniform stride sampling.
	stepX := max((x1-x0+1)/8, 1)
	stepY := max((y1-y0+1)/8, 1)
	const inv255 = 1.0 / 255.0
	var sr, sg, sb, sa, cnt float64
	for y := y0; y <= y1; y += stepY {
		rowOff := y * img.Stride
		for x := x0; x <= x1; x += stepX {
			p := img.Pix[rowOff+x*4:]
			pa := float64(p[3]) * inv255
			sr += float64(p[0]) * inv255 * pa
			sg += float64(p[1]) * inv255 * pa
			sb += float64(p[2]) * inv255 * pa
			sa += pa
			cnt++
		}
	}
	if cnt <= 0 {
		return 0, 0, 0, 0
	}
	a = clamp01(sa / cnt)
	if sa > 1e-6 {
		r = clamp01(sr / sa)
		g = clamp01(sg / sa)
		b = clamp01(sb / sa)
	}
	return r, g, b, a
}
