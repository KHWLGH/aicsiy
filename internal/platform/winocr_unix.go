//go:build darwin || linux

package platform

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ErrOCRUnsupported is returned when native or CLI OCR is unavailable on this machine.
var ErrOCRUnsupported = errors.New("OCR engine is unavailable on this system (requires Apple Vision on macOS or tesseract on Linux)")

// ErrOCRNoLanguage is returned when no OCR language pack is installed.
var ErrOCRNoLanguage = errors.New("no OCR language data installed")

// OCRResult holds recognized text and line structure returned by macOS Vision or Linux Tesseract OCR.
type OCRResult struct {
	Text     string
	Lines    []string
	Language string
}

// RecognizeText extracts plain text from img via the OS OCR backend.
func RecognizeText(ctx context.Context, img image.Image) (string, error) {
	res, err := RecognizeImage(ctx, img)
	if err != nil {
		return "", err
	}
	return res.Text, nil
}

// encodeOpaquePNG flattens alpha onto a white background and encodes img as PNG bytes.
func encodeOpaquePNG(img image.Image) ([]byte, error) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, errors.New("OCR image has empty bounds")
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	switch s := img.(type) {
	case *image.NRGBA:
		for y := 0; y < h; y++ {
			srcRow := y * s.Stride
			dstRow := y * dst.Stride
			for x := 0; x < w; x++ {
				so := srcRow + x*4
				do := dstRow + x*4
				r, g, bl, a := int(s.Pix[so]), int(s.Pix[so+1]), int(s.Pix[so+2]), int(s.Pix[so+3])
				if a < 255 {
					inv := 255 - a
					r = (r*a + 255*inv) / 255
					g = (g*a + 255*inv) / 255
					bl = (bl*a + 255*inv) / 255
				}
				dst.Pix[do+0] = byte(r)
				dst.Pix[do+1] = byte(g)
				dst.Pix[do+2] = byte(bl)
				dst.Pix[do+3] = 255
			}
		}
	case *image.RGBA:
		for y := 0; y < h; y++ {
			srcRow := y * s.Stride
			dstRow := y * dst.Stride
			for x := 0; x < w; x++ {
				so := srcRow + x*4
				do := dstRow + x*4
				r, g, bl, a := int(s.Pix[so]), int(s.Pix[so+1]), int(s.Pix[so+2]), int(s.Pix[so+3])
				if a < 255 {
					inv := 255 - a
					r = min(r+inv, 255)
					g = min(g+inv, 255)
					bl = min(bl+inv, 255)
				}
				dst.Pix[do+0] = byte(r)
				dst.Pix[do+1] = byte(g)
				dst.Pix[do+2] = byte(bl)
				dst.Pix[do+3] = 255
			}
		}
	default:
		for y := 0; y < h; y++ {
			dstRow := y * dst.Stride
			for x := 0; x < w; x++ {
				r16, g16, b16, a16 := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				r, g, bl, a := int(r16>>8), int(g16>>8), int(b16>>8), int(a16>>8)
				if a < 255 {
					inv := 255 - a
					r = min(r+inv, 255)
					g = min(g+inv, 255)
					bl = min(bl+inv, 255)
				}
				do := dstRow + x*4
				dst.Pix[do+0] = byte(r)
				dst.Pix[do+1] = byte(g)
				dst.Pix[do+2] = byte(bl)
				dst.Pix[do+3] = 255
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

var (
	tessLangMu     sync.Mutex
	tessLangCached string
	tessLangPath   string
	tessLangAt     time.Time
)

func tesseractAvailable() (string, bool) {
	p, err := exec.LookPath("tesseract")
	if err != nil || p == "" {
		return "", false
	}
	return p, true
}

func resolveTesseractLang(ctx context.Context, bin string) string {
	tessLangMu.Lock()
	if tessLangPath == bin && !tessLangAt.IsZero() && time.Since(tessLangAt) < 30*time.Second {
		lang := tessLangCached
		tessLangMu.Unlock()
		return lang
	}
	tessLangMu.Unlock()

	lctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	out, err := exec.CommandContext(lctx, bin, "--list-langs").CombinedOutput()
	lerr := lctx.Err()
	cancel()
	if err != nil || lerr != nil {
		return ""
	}
	lang := pickTesseractLangs(string(out))

	tessLangMu.Lock()
	tessLangPath = bin
	tessLangCached = lang
	tessLangAt = time.Now()
	tessLangMu.Unlock()
	return lang
}

func recognizeImageTesseract(ctx context.Context, img image.Image) (OCRResult, error) {
	bin, ok := tesseractAvailable()
	if !ok {
		return OCRResult{}, ErrOCRUnsupported
	}
	lang := resolveTesseractLang(ctx, bin)
	if err := ctx.Err(); err != nil {
		return OCRResult{}, err
	}
	if lang == "" {
		return OCRResult{}, ErrOCRNoLanguage
	}
	pngData, err := encodeOpaquePNG(img)
	if err != nil {
		return OCRResult{}, err
	}
	tmpDir, err := os.MkdirTemp("", "aicsiy-ocr-*")
	if err != nil {
		return OCRResult{}, err
	}
	defer os.RemoveAll(tmpDir)
	_ = os.Chmod(tmpDir, 0o700)

	tmpPNG := filepath.Join(tmpDir, "input.png")
	if err := os.WriteFile(tmpPNG, pngData, 0o600); err != nil {
		return OCRResult{}, err
	}

	cmd := exec.CommandContext(ctx, bin, tmpPNG, "stdout", "-l", lang, "--psm", "3")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return OCRResult{}, ctx.Err()
		}
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return OCRResult{}, errors.New("tesseract failed: " + msg)
		}
		return OCRResult{}, err
	}
	text, lines := splitOCRLines(stdout.String())
	return OCRResult{
		Text:     text,
		Lines:    lines,
		Language: lang,
	}, nil
}
