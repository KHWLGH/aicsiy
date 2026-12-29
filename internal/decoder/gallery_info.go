package decoder

import (
	"bytes"
	"context"
	"image"
	"io"
	"os"

	"aicsiy/internal/archive"
	"aicsiy/internal/imgmeta"
)

// GalleryInfo uses the file header for common still images. A truncated GIF
// or a format with container-specific orientation needs the regular decoder.
func GalleryInfo(ctx context.Context, path string) (int, int, bool) {
	const limit = 64 << 10
	var data []byte
	var err error
	var local *os.File
	if archive.IsVirtualPath(path) {
		data, err = archive.ReadEntryHeader(ctx, path, limit)
	} else {
		local, err = os.Open(path)
		if err != nil {
			return 0, 0, false
		}
		defer local.Close()
		var header [limit]byte
		n, readErr := io.ReadFull(local, header[:])
		if readErr != nil && readErr != io.ErrUnexpectedEOF {
			return 0, 0, false
		}
		data = header[:n]
	}
	if err != nil || ctx.Err() != nil {
		return 0, 0, false
	}
	format := Sniff(data, path)
	switch format {
	case FormatJPEG, FormatPNG, FormatAPNG, FormatBMP, FormatGIF, FormatGIFAnimated, FormatWebP, FormatWebPAnimated:
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		truncated := len(data) == limit
		// acTL must be before IDAT. A long profile can push both beyond the header.
		incomplete := truncated && (format == FormatGIF || (format == FormatPNG && !bytes.Contains(data, []byte("IDAT"))))
		if err == nil && checkDecodeDimensions(cfg) == nil && !incomplete {
			w, h := cfg.Width, cfg.Height
			orientation := imgmeta.ReadOrientation(data)
			// WebP in particular can store EXIF after the compressed image.
			if truncated && local != nil && orientation == 0 &&
				(format == FormatWebP || format == FormatWebPAnimated || format == FormatPNG || format == FormatAPNG) {
				if fields, ok := imgmeta.Read(local, 0); ok {
					orientation = fields.Orientation
				}
			}
			if orientation >= 5 && orientation <= 8 {
				w, h = h, w
			}
			return w, h, format == FormatAPNG || format == FormatGIFAnimated || format == FormatWebPAnimated
		}
	}
	asset, err := DecodeForDisplay(ctx, path, 256)
	if err != nil || asset == nil {
		return 0, 0, false
	}
	defer asset.Close()
	w, h := asset.SourceDimensions()
	return w, h, asset.AnimDecoder != nil
}
