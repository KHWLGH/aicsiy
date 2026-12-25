package decoder

import (
	"bytes"
	"encoding/binary"
	"path/filepath"
	"strings"
)

// Sniff inspects magic bytes (and extension fallback for headerless formats like TGA)
// to identify the exact format without decoding pixels.
func Sniff(data []byte, path string) Format {
	ext := strings.ToLower(filepath.Ext(path))

	// PNG / APNG
	if len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		if hasPNGacTL(data) {
			return FormatAPNG
		}
		return FormatPNG
	}

	// JPEG
	if len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF {
		return FormatJPEG
	}

	// GIF (static vs animated)
	if len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a"))) {
		if isAnimatedGIF(data) {
			return FormatGIFAnimated
		}
		return FormatGIF
	}

	// WebP (RIFF....WEBP — static vs animated VP8X)
	if len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		if isAnimatedWebP(data) {
			return FormatWebPAnimated
		}
		return FormatWebP
	}

	// Adobe Photoshop PSD ("8BPS")
	if len(data) >= 4 && bytes.Equal(data[:4], []byte("8BPS")) {
		return FormatPSD
	}

	// BMP
	if len(data) >= 2 && data[0] == 'B' && data[1] == 'M' {
		return FormatBMP
	}

	// ISO-BMFF container: AVIF, HEIC/HEIF, Canon CR3, JXL container
	if len(data) >= 12 && bytes.Equal(data[4:8], []byte("ftyp")) {
		brand := string(data[8:12])
		switch brand {
		case "avif", "avis":
			return FormatAVIF
		case "heic", "heix", "hevc", "hevx", "mif1", "msf1":
			// Inspect 4-byte aligned compatible brands inside the ftyp box for avif / avis.
			ftypSize := int(binary.BigEndian.Uint32(data[0:4]))
			if ftypSize < 16 {
				ftypSize = 16
			}
			limit := min(len(data), min(ftypSize, 512))
			for off := 16; off+4 <= limit; off += 4 {
				compat := string(data[off : off+4])
				if compat == "avif" || compat == "avis" {
					return FormatAVIF
				}
			}
			return FormatHEIC
		case "crx ":
			return FormatRAW
		}
	}

	// JPEG XL (raw codestream FF 0A or ISOBMFF box 00 00 00 0C 'J' 'X' 'L' ' ')
	if (len(data) >= 2 && data[0] == 0xFF && data[1] == 0x0A) ||
		(len(data) >= 12 && bytes.Equal(data[:12], []byte{0x00, 0x00, 0x00, 0x0C, 'J', 'X', 'L', ' ', 0x0D, 0x0A, 0x87, 0x0A})) {
		return FormatJXL
	}

	// OpenEXR (76 2F 31 01)
	if len(data) >= 4 && data[0] == 0x76 && data[1] == 0x2F && data[2] == 0x31 && data[3] == 0x01 {
		return FormatEXR
	}

	// DDS ("DDS ")
	if len(data) >= 4 && bytes.Equal(data[:4], []byte("DDS ")) {
		return FormatDDS
	}

	// QOI ("qoif")
	if len(data) >= 4 && bytes.Equal(data[:4], []byte("qoif")) {
		return FormatQOI
	}

	// Fujifilm RAF ("FUJIFILMCCD-RAW ")
	if len(data) >= 16 && bytes.Equal(data[:16], []byte("FUJIFILMCCD-RAW ")) {
		return FormatRAW
	}

	// Olympus ORF ("IIRO" / "IIRS") & Panasonic RW2 ("IIU\0")
	if len(data) >= 4 && (bytes.Equal(data[:4], []byte{'I', 'I', 'R', 'O'}) ||
		bytes.Equal(data[:4], []byte{'I', 'I', 'R', 'S'}) ||
		bytes.Equal(data[:4], []byte{'I', 'I', 'U', 0x00})) {
		return FormatRAW
	}

	// JPEG XR (II BC 01)
	if len(data) >= 4 && data[0] == 'I' && data[1] == 'I' && data[2] == 0xBC && data[3] == 0x01 {
		return FormatJXR
	}

	// Classic TIFF (0x002A), BigTIFF (0x002B), & TIFF-based camera RAWs (CR2, NEF, ARW, DNG, PEF)
	isClassicTIFF := len(data) >= 4 && (bytes.Equal(data[:4], []byte{'I', 'I', 0x2A, 0x00}) ||
		bytes.Equal(data[:4], []byte{'M', 'M', 0x00, 0x2A}))
	isBigTIFFMagic := len(data) >= 8 && ((bytes.Equal(data[:4], []byte{'I', 'I', 0x2B, 0x00}) && data[4] == 8 && data[5] == 0 && data[6] == 0 && data[7] == 0) ||
		(bytes.Equal(data[:4], []byte{'M', 'M', 0x00, 0x2B}) && data[4] == 0 && data[5] == 8 && data[6] == 0 && data[7] == 0))
	if isClassicTIFF || isBigTIFFMagic {
		switch ext {
		case ".cr2", ".nef", ".arw", ".dng", ".pef", ".rw2", ".orf":
			return FormatRAW
		}
		// Canon CR2 signature at bytes 8..10 ("CR")
		if isClassicTIFF && len(data) >= 10 && data[8] == 'C' && data[9] == 'R' {
			return FormatRAW
		}
		return FormatTIFF
	}

	// Krita .kra (ZIP container with .kra extension)
	if len(data) >= 4 && bytes.Equal(data[:4], []byte{'P', 'K', 0x03, 0x04}) && ext == ".kra" {
		return FormatKRA
	}

	// Windows ICO (00 00 01 00) & CUR (00 00 02 00 — guarded against TGA uncompressed true-color 00 00 02 00!)
	if len(data) >= 4 && data[0] == 0x00 && data[1] == 0x00 && data[3] == 0x00 {
		if data[2] == 0x01 || (data[2] == 0x02 && ext != ".tga" && looksLikeCURContainer(data)) {
			return FormatICO
		}
	}

	// Headerless Windows DIB (BITMAPINFOHEADER / BITMAPV4HEADER / BITMAPV5HEADER without 14-byte "BM" file header)
	if looksLikeHeaderlessDIB(data) {
		return FormatBMP
	}

	// SVG (XML/svg prefix)
	if ext == ".svg" || looksLikeSVG(data) {
		return FormatSVG
	}

	// TGA has no reliable magic header; check extension & footer/header sanity.
	if ext == ".tga" {
		return FormatTGA
	}

	return FormatUnknown
}

func looksLikeCURContainer(data []byte) bool {
	if len(data) < 22 {
		return false
	}
	cnt := int(binary.LittleEndian.Uint16(data[4:6]))
	if cnt <= 0 || cnt > 64 || 6+cnt*16 > len(data) {
		return false
	}
	// Reserved byte in ICONDIRENTRY must be 0, and first payload offset/size must fall inside buffer.
	if data[9] != 0 {
		return false
	}
	sz := uint64(binary.LittleEndian.Uint32(data[14:18]))
	off := uint64(binary.LittleEndian.Uint32(data[18:22]))
	return sz > 0 && off >= uint64(6+cnt*16) && off+sz <= uint64(len(data))
}

func looksLikeHeaderlessDIB(data []byte) bool {
	if len(data) < 40 {
		return false
	}
	hdrSz := binary.LittleEndian.Uint32(data[0:4])
	switch hdrSz {
	case 40, 52, 56, 108, 124:
	default:
		return false
	}
	w := int32(binary.LittleEndian.Uint32(data[4:8]))
	h := int32(binary.LittleEndian.Uint32(data[8:12]))
	planes := binary.LittleEndian.Uint16(data[12:14])
	bpp := binary.LittleEndian.Uint16(data[14:16])
	if w <= 0 || w > 32768 || h == 0 || h > 32768 || h < -32768 || planes != 1 {
		return false
	}
	switch bpp {
	case 1, 4, 8, 16, 24, 32:
		return int(hdrSz) <= len(data)
	default:
		return false
	}
}

// hasPNGacTL scans PNG chunks before the first IDAT for an acTL (APNG) chunk with num_frames > 1.
func hasPNGacTL(data []byte) bool {
	i := 8 // skip PNG signature
	for i+12 <= len(data) {
		chunkLen := int(binary.BigEndian.Uint32(data[i : i+4]))
		chunkType := string(data[i+4 : i+8])
		if chunkType == "IDAT" || chunkType == "IEND" {
			return false
		}
		if chunkType == "acTL" && chunkLen >= 8 && i+12 <= len(data) {
			frames := binary.BigEndian.Uint32(data[i+8 : i+12])
			return frames > 1
		}
		next := i + 12 + chunkLen
		if next <= i || next > len(data) {
			return false
		}
		i = next
	}
	return false
}

// isAnimatedGIF walks GIF blocks quickly to determine whether there are >= 2 image descriptors.
func isAnimatedGIF(data []byte) bool {
	if len(data) < 13 {
		return false
	}
	packed := data[10]
	i := 13
	if packed&0x80 != 0 {
		gctSize := 3 * (1 << ((packed & 0x07) + 1))
		i += gctSize
	}
	frames := 0
	for i < len(data) {
		b := data[i]
		i++
		switch b {
		case 0x3B: // Trailer
			return frames > 1
		case 0x2C: // Image Descriptor
			frames++
			if frames > 1 {
				return true
			}
			if i+9 > len(data) {
				return false
			}
			imgPacked := data[i+8]
			i += 9
			if imgPacked&0x80 != 0 {
				lctSize := 3 * (1 << ((imgPacked & 0x07) + 1))
				i += lctSize
			}
			if i >= len(data) {
				return false
			}
			i++ // LZW minimum code size
			i = skipGIFSubBlocks(data, i)
		case 0x21: // Extension
			if i >= len(data) {
				return false
			}
			i++ // Extension label
			i = skipGIFSubBlocks(data, i)
		default:
			return frames > 1
		}
	}
	return frames > 1
}

func skipGIFSubBlocks(data []byte, i int) int {
	for i < len(data) {
		sz := int(data[i])
		i++
		if sz == 0 {
			return i
		}
		i += sz
	}
	return len(data)
}

func looksLikeSVG(data []byte) bool {
	head := data[:min(len(data), 512)]
	// Strip UTF-8 BOM before trimming whitespace so BOM + whitespace + <svg still matches.
	trimmed := bytes.TrimPrefix(head, []byte{0xEF, 0xBB, 0xBF})
	trimmed = bytes.TrimSpace(trimmed)
	lower := bytes.ToLower(trimmed)
	return bytes.HasPrefix(lower, []byte("<svg")) ||
		(bytes.HasPrefix(lower, []byte("<?xml")) && bytes.Contains(lower, []byte("<svg")))
}
