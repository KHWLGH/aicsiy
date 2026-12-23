package decoder

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func FuzzSniff(f *testing.F) {
	for _, name := range []string{"01_layered_rgba.psd", "03_cursor_multi.cur", "04_headerless_32bpp.dib", "11_animated_vp8x.webp", "17_exr_preview.exr"} {
		if b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "compat", name)); err == nil {
			f.Add(b, name)
		}
	}
	f.Fuzz(func(t *testing.T, data []byte, path string) {
		_ = Sniff(data, path)
	})
}

func FuzzDecodePSD(f *testing.F) {
	if b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "compat", "01_layered_rgba.psd")); err == nil {
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 4<<20 {
			return
		}
		_, _ = extractPSDThumbnailJPEG(data)
		_, _, _, _, _ = decodePSDRGBA(context.Background(), data)
	})
}

func FuzzDecodeEXR(f *testing.F) {
	if b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "compat", "17_exr_preview.exr")); err == nil {
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 4<<20 {
			return
		}
		_, _ = extractEXRPreview(data)
		_, _ = decodeEXRBytes(context.Background(), data)
	})
}

func FuzzDecodeWebPAnim(f *testing.F) {
	if b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "compat", "11_animated_vp8x.webp")); err == nil {
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 4<<20 {
			return
		}
		_, _, _, _, _ = parseWebPAnimIndex(data)
	})
}
