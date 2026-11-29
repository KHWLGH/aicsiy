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

	"github.com/gen2brain/gav1d/avif"
	"github.com/gen2brain/h265/heic"
	"github.com/gen2brain/jxl"
)

// RenderEdited synthesizes the final high-resolution output image using the exact
// same rotation, anti-black-corner straighten transform, crop, and EvalPixelSRGB
// transfer curve as our 120Hz Kage GPU shader, plus any non-destructive annotations.
func RenderEdited(src image.Image, recipe Recipe, rotation90 int, annotations []Annotation) *image.NRGBA {
	if src == nil {
		return nil
	}
	nrgba := toNRGBA(src)
	sb := nrgba.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return nrgba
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

	dst := image.NewNRGBA(image.Rect(0, 0, outW, outH))

	aspect := float64(ow) / float64(oh)
	autoZoom := StraightenZoom(recipe.StraightenDeg, aspect)
	invZoom := 1.0 / math.Max(autoZoom, 1.0)
	rad := -recipe.StraightenDeg * math.Pi / 180.0
	hasStraighten := math.Abs(recipe.StraightenDeg) > 0.005
	cs, sn := math.Cos(rad), math.Sin(rad)
	hasGrade := recipe.HasColorEdits()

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
				rowOff := oy * dst.Stride
				for ox := 0; ox < outW; ox++ {
					u := crop.Left + ((float64(ox)+0.5)/float64(outW))*crop.Width()

					su, sv := u, v
					if hasStraighten {
						dx := (su - 0.5) * aspect * invZoom
						dy := (sv - 0.5) * invZoom
						rx := dx*cs - dy*sn
						ry := dx*sn + dy*cs
						su = rx/aspect + 0.5
						sv = ry + 0.5
					}

					if su < 0 || su > 1 || sv < 0 || sv > 1 {
						continue
					}

					// Inverse discrete 90° rotation matching gradeShader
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

					r, g, b, a := sampleBilinearNRGBA(nrgba, srcU*float64(sw)-0.5, srcV*float64(sh)-0.5)
					if a > 0.0001 && hasGrade {
						r, g, b = EvalPixelSRGB(r, g, b, recipe.Exposure, recipe.Contrast, recipe.Warmth)
					}

					off := rowOff + ox*4
					dst.Pix[off+0] = uint8(math.Round(clamp01(r) * 255.0))
					dst.Pix[off+1] = uint8(math.Round(clamp01(g) * 255.0))
					dst.Pix[off+2] = uint8(math.Round(clamp01(b) * 255.0))
					dst.Pix[off+3] = uint8(math.Round(clamp01(a) * 255.0))
				}
			}
		}(yStart, yEnd)
	}
	wg.Wait()

	if len(annotations) > 0 {
		RasterizeAnnotations(dst, crop, annotations)
	}
	return dst
}

// EncodeBytes encodes img into PNG, JPEG, AVIF, JPEG XL, or HEIC based on file extension.
func EncodeBytes(img image.Image, ext string) ([]byte, error) {
	var buf bytes.Buffer
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".jpg", ".jpeg":
		if err := jpeg.Encode(&buf, flattenForJPEG(img), &jpeg.Options{Quality: 94}); err != nil {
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
		if err := heic.Encode(&buf, img, heic.EncodeOptions{Quality: 82}); err != nil {
			return nil, err
		}
	default:
		if err := png.Encode(&buf, img); err != nil {
			return nil, err
		}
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
		// Strictly non-destructive guarantee: never overwrite the original file.
		dstPath = SuggestCopyPath(absDst)
		absDst = dstPath
	}

	dir := filepath.Dir(absDst)
	tmp, err := os.CreateTemp(dir, ".aicsiy-export-*.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := os.Rename(tmpPath, absDst); err != nil {
		// On Windows, Rename fails if target already exists; remove existing destination copy first.
		_ = os.Remove(absDst)
		if err2 := os.Rename(tmpPath, absDst); err2 != nil {
			_ = os.Remove(tmpPath)
			return "", err2
		}
	}
	return absDst, nil
}

// SuggestCopyPath returns a non-colliding sibling output path (e.g. photo_edited.png).
func SuggestCopyPath(srcPath string) string {
	if srcPath == "" {
		return "aicsiy_edited.png"
	}
	dir := filepath.Dir(srcPath)
	ext := strings.ToLower(filepath.Ext(srcPath))
	stem := strings.TrimSuffix(filepath.Base(srcPath), filepath.Ext(srcPath))

	outExt := ".png"
	switch ext {
	case ".jpg", ".jpeg":
		outExt = ".jpg"
	case ".avif":
		outExt = ".avif"
	case ".jxl":
		outExt = ".jxl"
	case ".heic":
		outExt = ".heic"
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
	r = (float64(img.Pix[p00+0])*w00 + float64(img.Pix[p10+0])*w10 + float64(img.Pix[p01+0])*w01 + float64(img.Pix[p11+0])*w11) * inv255
	g = (float64(img.Pix[p00+1])*w00 + float64(img.Pix[p10+1])*w10 + float64(img.Pix[p01+1])*w01 + float64(img.Pix[p11+1])*w11) * inv255
	b = (float64(img.Pix[p00+2])*w00 + float64(img.Pix[p10+2])*w10 + float64(img.Pix[p01+2])*w01 + float64(img.Pix[p11+2])*w11) * inv255
	a = (float64(img.Pix[p00+3])*w00 + float64(img.Pix[p10+3])*w10 + float64(img.Pix[p01+3])*w01 + float64(img.Pix[p11+3])*w11) * inv255
	return
}

func flattenForJPEG(src image.Image) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			c := color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			a := float64(c.A) / 255.0
			// Composite over neutral darkroom #161618 when exporting alpha image to JPEG
			dst.SetRGBA(x, y, color.RGBA{
				R: uint8(math.Round(float64(c.R)*a + 22*(1-a))),
				G: uint8(math.Round(float64(c.G)*a + 22*(1-a))),
				B: uint8(math.Round(float64(c.B)*a + 24*(1-a))),
				A: 255,
			})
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
