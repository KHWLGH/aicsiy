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
)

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
	outW := max(int(math.Round(float64(ow)*crop.Width())), 1)
	outH := max(int(math.Round(float64(oh)*crop.Height())), 1)

	bounds := image.Rect(0, 0, outW, outH)
	var dst image.Image
	var sample func(x, y float64) (float64, float64, float64, float64)
	var write func(x, y int, r, g, b, a float64)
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
		out := image.NewNRGBA(bounds)
		dst = out
		input := toNRGBA(src)
		sample = func(x, y float64) (float64, float64, float64, float64) { return sampleBilinearNRGBA(input, x, y) }
		write = func(x, y int, r, g, b, a float64) {
			out.SetNRGBA(x, y, color.NRGBA{R: uint8(clamp01(r)*255 + .5), G: uint8(clamp01(g)*255 + .5), B: uint8(clamp01(b)*255 + .5), A: uint8(clamp01(a)*255 + .5)})
		}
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
	rClar := clampF(math.Min(float64(sw), float64(sh))*0.006, 1.5, 10.0)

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
			for oy := y0; oy < y1; oy++ {
				v := crop.Top + ((float64(oy)+0.5)/float64(outH))*crop.Height()

				for ox := 0; ox < outW; ox++ {
					u := crop.Left + ((float64(ox)+0.5)/float64(outW))*crop.Width()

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

// SupportsEncodeExt reports whether ext can be encoded cleanly by EncodeBytesWithQuality.
func SupportsEncodeExt(ext string) bool {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case "", ".png", ".jpg", ".jpeg", ".avif", ".jxl", ".heic", ".heif":
		return true
	default:
		return false
	}
}

// EncodeBytes encodes img into PNG, JPEG, AVIF, JPEG XL, or HEIC using default quality (94 for JPEG).
func EncodeBytes(img image.Image, ext string) ([]byte, error) {
	return EncodeBytesWithQuality(img, ext, 94)
}

// EncodeBytesWithQuality encodes img with customizable JPEG quality [60..100].
func EncodeBytesWithQuality(img image.Image, ext string, jpegQuality int) ([]byte, error) {
	if jpegQuality < 60 || jpegQuality > 100 {
		jpegQuality = 92
	}
	var buf bytes.Buffer
	hdr, wide := img.(*radiance.Image)
	ext = strings.ToLower(strings.TrimSpace(ext))
	pngOut := ext == "" || ext == ".png"
	if wide && pngOut {
		img = hdr.PQImage()
	}
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".jpg", ".jpeg":
		if err := jpeg.Encode(&buf, flattenForJPEG(img), &jpeg.Options{Quality: jpegQuality}); err != nil {
			return nil, err
		}
	case ".avif":
		if err := avif.Encode(&buf, img, avif.EncodeOptions{Quality: 80, Speed: 6}); err != nil {
			return nil, err
		}
	case ".jxl":
		if err := jxl.Encode(&buf, img, jxl.EncodeOptions{Quality: 92}); err != nil {
			return nil, err
		}
	case ".heic", ".heif":
		opts := heic.EncodeOptions{Quality: 82}
		switch img.ColorModel() {
		case color.NRGBA64Model, color.RGBA64Model, color.Gray16Model:
			opts.BitDepth = 12
		}
		if err := heic.Encode(&buf, img, opts); err != nil {
			return nil, err
		}
	case "", ".png":
		if err := png.Encode(&buf, img); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported export format %q", ext)
	}
	if wide && pngOut {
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
	case ".png", ".jpg", ".avif", ".jxl", ".heic", ".heif":
		outExt = preferredExt
	case ".jpeg":
		outExt = ".jpg"
	default:
		switch ext {
		case ".jpg", ".jpeg":
			outExt = ".jpg"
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
	switch s := src.(type) {
	case *image.NRGBA:
		for y := 0; y < h; y++ {
			soff := (b.Min.Y+y-s.Rect.Min.Y)*s.Stride + (b.Min.X-s.Rect.Min.X)*4
			copy(dst.Pix[y*dst.Stride:y*dst.Stride+w*4], s.Pix[soff:soff+w*4])
		}
		return dst
	case *image.RGBA:
		for y := 0; y < h; y++ {
			srow := s.Pix[(b.Min.Y+y-s.Rect.Min.Y)*s.Stride:]
			drow := dst.Pix[y*dst.Stride:]
			for x := 0; x < w; x++ {
				soff := (b.Min.X + x - s.Rect.Min.X) * 4
				r, g, bl, a := srow[soff+0], srow[soff+1], srow[soff+2], srow[soff+3]
				doff := x * 4
				switch a {
				case 0xFF:
					drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 0xFF
				case 0:
					drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = 0, 0, 0, 0
				default:
					a32 := uint32(a)
					drow[doff+0] = uint8(min((uint32(r)*255+a32/2)/a32, 255))
					drow[doff+1] = uint8(min((uint32(g)*255+a32/2)/a32, 255))
					drow[doff+2] = uint8(min((uint32(bl)*255+a32/2)/a32, 255))
					drow[doff+3] = a
				}
			}
		}
		return dst
	case *image.YCbCr:
		for y := 0; y < h; y++ {
			py := b.Min.Y + y
			yiBase := (py-s.Rect.Min.Y)*s.YStride + (b.Min.X - s.Rect.Min.X)
			drow := dst.Pix[y*dst.Stride:]
			for x := 0; x < w; x++ {
				px := b.Min.X + x
				ci := s.COffset(px, py)
				r, g, bl := color.YCbCrToRGB(s.Y[yiBase+x], s.Cb[ci], s.Cr[ci])
				doff := x * 4
				drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 0xFF
			}
		}
		return dst
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.SetNRGBA(x, y, color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA))
		}
	}
	return dst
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

	w00 := (1 - fx) * (1 - fy)
	w10 := fx * (1 - fy)
	w01 := (1 - fx) * fy
	w11 := fx * fy

	const inv255 = 1.0 / 255.0
	a00 := float64(img.Pix[p00+3]) * inv255
	a10 := float64(img.Pix[p10+3]) * inv255
	a01 := float64(img.Pix[p01+3]) * inv255
	a11 := float64(img.Pix[p11+3]) * inv255

	wa00 := w00 * a00
	wa10 := w10 * a10
	wa01 := w01 * a01
	wa11 := w11 * a11
	a = wa00 + wa10 + wa01 + wa11
	if a <= 1e-6 {
		return 0, 0, 0, 0
	}
	invA := inv255 / a
	r = (float64(img.Pix[p00+0])*wa00 + float64(img.Pix[p10+0])*wa10 + float64(img.Pix[p01+0])*wa01 + float64(img.Pix[p11+0])*wa11) * invA
	g = (float64(img.Pix[p00+1])*wa00 + float64(img.Pix[p10+1])*wa10 + float64(img.Pix[p01+1])*wa01 + float64(img.Pix[p11+1])*wa11) * invA
	b = (float64(img.Pix[p00+2])*wa00 + float64(img.Pix[p10+2])*wa10 + float64(img.Pix[p01+2])*wa01 + float64(img.Pix[p11+2])*wa11) * invA
	return
}

func flattenForJPEG(src image.Image) *image.RGBA {
	nrgba := toNRGBA(src)
	b := nrgba.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		srow := nrgba.Pix[(b.Min.Y+y-nrgba.Rect.Min.Y)*nrgba.Stride:]
		drow := dst.Pix[y*dst.Stride:]
		for x := 0; x < w; x++ {
			soff := (b.Min.X + x - nrgba.Rect.Min.X) * 4
			r, g, bl, a := uint32(srow[soff+0]), uint32(srow[soff+1]), uint32(srow[soff+2]), uint32(srow[soff+3])
			doff := x * 4
			if a == 0xFF {
				drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = uint8(r), uint8(g), uint8(bl), 0xFF
				continue
			}
			inv := 255 - a
			drow[doff+0] = uint8((r*a + 22*inv + 127) / 255)
			drow[doff+1] = uint8((g*a + 22*inv + 127) / 255)
			drow[doff+2] = uint8((bl*a + 24*inv + 127) / 255)
			drow[doff+3] = 0xFF
		}
	}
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
