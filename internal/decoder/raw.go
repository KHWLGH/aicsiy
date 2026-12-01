package decoder

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	"aicsiy/internal/imgmeta"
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
	return buildRAWAsset(path, jpegBytes, data, int64(len(data)))
}

func decodeRAWFile(_ context.Context, path string, fileSize int64) (*Asset, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	if jpegBytes, err := imgmeta.ExtractRAWPreviewReader(f, fileSize, maxRawPreviewBytes); err == nil && len(jpegBytes) > 0 {
		var rawOrient int
		if meta, ok := imgmeta.Read(f, fileSize); ok {
			rawOrient = meta.Orientation
		}
		return buildRAWAssetWithOrient(path, jpegBytes, rawOrient, fileSize)
	}

	// Fallback for formats requiring full stream scan (e.g. legacy Olympus ORF without IFD pointers)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	jpegBytes, err := ExtractRAWPreview(data, path)
	if err != nil {
		return nil, err
	}
	return buildRAWAsset(path, jpegBytes, data, fileSize)
}

func buildRAWAsset(path string, jpegBytes, rawData []byte, fileSize int64) (*Asset, error) {
	var rawOrient int
	if len(rawData) > 0 {
		rawOrient = readEXIFOrientation(rawData)
	}
	return buildRAWAssetWithOrient(path, jpegBytes, rawOrient, fileSize)
}

func buildRAWAssetWithOrient(path string, jpegBytes []byte, fallbackOrient int, fileSize int64) (*Asset, error) {
	label := rawFormatLabel(path)
	asset, err := decodeStandardBitmapWithFallbackOrient(path, FormatRAW, jpegBytes, fileSize, fallbackOrient)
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
	if err != nil {
		return nil, err
	}
	if o := readEXIFOrientation(jpegBytes); o > 1 {
		return orientImage(img, o), nil
	}
	if o := readEXIFOrientation(data); o > 1 {
		return orientImage(img, o), nil
	}
	return img, nil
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

	if b, err := imgmeta.ExtractRAWPreviewReader(bytes.NewReader(data), int64(len(data)), maxRawPreviewBytes); err == nil && len(b) > 0 {
		return b, nil
	}

	// Olympus ORF ("IIRO"/"IIRS") or fallback JPEG SOI..EOI stream scan for largest baseline/progressive JPEG
	if b, ok := scanLargestJPEG(data); ok {
		return b, nil
	}

	return nil, fmt.Errorf("no embedded JPEG preview found in %s", filepath.Base(path))
}

// scanLargestJPEG scans for embedded JPEG streams (e.g., Olympus ORF) and selects the largest valid one.
func scanLargestJPEG(data []byte) ([]byte, bool) {
	var best []byte
	for i := 0; i < len(data)-4; i++ {
		if data[i] != 0xFF || data[i+1] != 0xD8 || data[i+2] != 0xFF {
			continue
		}
		m := data[i+3]
		if m != 0xE0 && m != 0xE1 && m != 0xDB && m != 0xC0 && m != 0xC2 {
			continue
		}
		endPos := findJPEGEnd(data, i)
		if endPos <= i+4 {
			continue
		}
		cand := data[i:endPos]
		if len(cand) <= maxRawPreviewBytes && len(cand) > len(best) {
			if cfg, _, err := image.DecodeConfig(bytes.NewReader(cand)); err == nil && cfg.Width >= 160 {
				best = cand
			}
		}
		i = endPos - 1
	}
	if len(best) == 0 {
		return nil, false
	}
	return bytes.Clone(best), true
}

func findJPEGEnd(data []byte, start int) int {
	pos := start + 2
	for pos+1 < len(data) {
		if pos-start > maxRawPreviewBytes {
			return -1
		}
		if data[pos] != 0xFF {
			return -1
		}
		for pos < len(data) && data[pos] == 0xFF {
			pos++
		}
		if pos >= len(data) {
			return -1
		}
		marker := data[pos]
		pos++
		if marker == 0xD9 { // EOI
			return pos
		}
		if marker == 0x00 || marker == 0xD8 {
			return -1
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if pos+2 > len(data) {
			return -1
		}
		segLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		if segLen < 2 || pos+segLen > len(data) {
			return -1
		}
		pos += segLen
		if marker == 0xDA { // SOS
			for pos+1 < len(data) {
				if pos-start > maxRawPreviewBytes {
					return -1
				}
				if data[pos] != 0xFF {
					pos++
					continue
				}
				next := pos + 1
				for next < len(data) && data[next] == 0xFF {
					next++
				}
				if next >= len(data) {
					return -1
				}
				m := data[next]
				if m == 0x00 || (m >= 0xD0 && m <= 0xD7) {
					pos = next + 1
					continue
				}
				pos = next - 1
				break
			}
		}
	}
	return -1
}
