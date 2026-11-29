package decoder

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"strings"

	"github.com/evanoberholster/imagemeta"
)

const maxRawPreviewBytes = 64 * 1024 * 1024

func init() {
	Register(FormatRAW, decodeRAW, decodeRAWSource)
}

func decodeRAW(_ context.Context, path string, data []byte) (*Asset, error) {
	jpegBytes, err := ExtractRAWPreview(data, path)
	if err != nil {
		return nil, err
	}
	label := rawFormatLabel(path)
	asset, err := decodeStandardBitmap(path, FormatRAW, jpegBytes, int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("decode embedded %s preview: %w", label, err)
	}
	asset.Format = FormatRAW
	asset.FormatLabel = label
	asset.PreviewOnly = true
	return asset, nil
}

func decodeRAWSource(_ context.Context, path string, data []byte) (image.Image, error) {
	jpegBytes, err := ExtractRAWPreview(data, path)
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(jpegBytes))
	return img, err
}

func rawFormatLabel(path string) string {
	ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(path), "."))
	if ext == "" {
		return "RAW"
	}
	return ext + " RAW"
}

// ExtractRAWPreview extracts the largest embedded full-size JPEG preview from camera RAW files
// (Canon CR3/CR2, Nikon NEF, Sony ARW, Adobe DNG, Pentax PEF, Panasonic RW2, Fujifilm RAF, Olympus ORF).
func ExtractRAWPreview(data []byte, path string) ([]byte, error) {
	if len(data) < 16 {
		return nil, errors.New("raw file too short")
	}

	// 1. Fujifilm RAF: 16-byte magic "FUJIFILMCCD-RAW ", big-endian JPEG offset @ 0x54, length @ 0x58.
	if bytes.Equal(data[:16], []byte("FUJIFILMCCD-RAW ")) {
		if b, ok := extractFujifilmRAFPreview(data); ok {
			return b, nil
		}
	}

	// 2. Canon CR3 (ISO-BMFF brand "crx ")
	if bytes.Equal(data[4:8], []byte("ftyp")) && bytes.Equal(data[8:12], []byte("crx ")) {
		if b, err := imagemeta.PreviewCR3(bytes.NewReader(data)); err == nil && len(b) > 0 {
			return b, nil
		}
	}

	// 3. Standard TIFF-based RAWs (CR2, NEF, ARW, DNG, PEF, RW2)
	if b, err := imagemeta.PreviewTIFF(bytes.NewReader(data), imagemeta.WithMaxPreviewLength(maxRawPreviewBytes)); err == nil && len(b) > 0 {
		return b, nil
	}

	// 4. Olympus ORF ("IIRO"/"IIRS") or fallback JPEG SOI..EOI stream scan for largest baseline/progressive JPEG
	if b, ok := scanLargestJPEG(data); ok {
		return b, nil
	}

	return nil, fmt.Errorf("no embedded JPEG preview found in %s", filepath.Base(path))
}

func extractFujifilmRAFPreview(data []byte) ([]byte, bool) {
	if len(data) < 0x5C {
		return nil, false
	}
	offset := uint64(binary.BigEndian.Uint32(data[0x54:0x58]))
	length := uint64(binary.BigEndian.Uint32(data[0x58:0x5C]))
	if offset == 0 || length < 4 || length > maxRawPreviewBytes || offset+length > uint64(len(data)) {
		return nil, false
	}
	slice := data[offset : offset+length]
	if slice[0] != 0xFF || slice[1] != 0xD8 {
		return nil, false
	}
	return slice, true
}

// scanLargestJPEG scans for embedded JPEG streams (e.g., Olympus ORF) and selects the largest valid one.
func scanLargestJPEG(data []byte) ([]byte, bool) {
	var best []byte
	limit := min(len(data), 32*1024*1024)
	for i := 0; i < limit-4; i++ {
		if data[i] != 0xFF || data[i+1] != 0xD8 || data[i+2] != 0xFF {
			continue
		}
		// Ensure JPEG APP0/APP1/DQT/SOF marker immediately follows
		m := data[i+3]
		if m != 0xE0 && m != 0xE1 && m != 0xDB && m != 0xC0 && m != 0xC2 {
			continue
		}
		// Locate matching EOI (FF D9) after minimum plausible preview size
		end := bytes.Index(data[i+4:limit], []byte{0xFF, 0xD9})
		if end < 0 {
			continue
		}
		cand := data[i : i+4+end+2]
		if len(cand) > len(best) {
			// Quickly verify Go's JPEG header parser accepts this stream
			if cfg, _, err := image.DecodeConfig(bytes.NewReader(cand)); err == nil && cfg.Width >= 160 {
				best = cand
			}
		}
		i += 4 + end
	}
	return best, len(best) > 0
}
