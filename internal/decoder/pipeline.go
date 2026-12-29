package decoder

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"math/bits"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"aicsiy/internal/archive"
	"aicsiy/internal/imgmeta"
	"aicsiy/internal/radiance"

	"codeberg.org/rabenauge/picsetgo/formats/dds"
	"github.com/egoist/mygo/ui"
	"github.com/gen2brain/gav1d/avif"
	"github.com/gen2brain/h265/heic"
	_ "golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// Handler decodes a specific Format into an Asset (or source image.Image).
type Handler func(ctx context.Context, path string, data []byte) (*Asset, error)

// SourceHandler decodes a specific Format into a standard Go image.Image for export.
type SourceHandler func(ctx context.Context, path string, data []byte) (image.Image, error)

var (
	registryMu     sync.RWMutex
	extraDecoders  = map[Format]Handler{}
	sourceDecoders = map[Format]SourceHandler{}
)

// Register registers a pluggable decoder for L2/L3/L4 formats.
func Register(f Format, h Handler, src SourceHandler) {
	registryMu.Lock()
	defer registryMu.Unlock()
	if h != nil {
		extraDecoders[f] = h
	}
	if src != nil {
		sourceDecoders[f] = src
	}
}

const (
	maxDecodeFileBytes = 256 << 20 // 256 MiB cap for non-RAW file reads to prevent OOM on corrupt/huge files
	maxDecodeDim       = 65535     // Allows tall screenshots / webtoons (e.g. 1080x50000) while maxDecodePixels guards OOM
	maxDecodePixels    = 128 << 20 // 128MP cap before allocating full decoded RGBA buffers
)

// checkImageConfigBounds validates image dimensions via DecodeConfig before full pixel decoding
// so decompression bombs (e.g. 50KB 40000x40000 PNG) fail cleanly instead of triggering OOM.
func checkImageConfigBounds(data []byte) error {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil // Let the actual decoder report format-specific errors or fallbacks.
	}
	return checkDecodeDimensions(cfg)
}

func checkDecodeDimensions(cfg image.Config) error {
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxDecodeDim || cfg.Height > maxDecodeDim ||
		uint64(cfg.Width)*uint64(cfg.Height) > maxDecodePixels {
		return fmt.Errorf("image dimensions %dx%d exceed safe decode limit", cfg.Width, cfg.Height)
	}
	return nil
}

// Decode loads and decodes an image file at path into an Asset ready for GPU display.
// It is safe to call from background goroutines.
func Decode(ctx context.Context, path string) (decoded *Asset, decodeErr error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var (
		data     []byte
		fileSize int64
		err      error
	)
	if archive.IsVirtualPath(path) {
		data, err = archive.ReadEntry(ctx, path, maxDecodeFileBytes)
		if err != nil {
			return nil, err
		}
		fileSize = int64(len(data))
	} else {
		info, statErr := os.Stat(path)
		if statErr != nil {
			return nil, statErr
		}
		defer func() {
			if decoded != nil {
				decoded.SourceModified = info.ModTime()
			}
		}()

		// Fast-path Camera RAW files via seekable stream so 40-100MB sensor payloads are never read into RAM.
		if isRAWCandidateExt(path) || info.Size() > 8*1024*1024 {
			if f, openErr := os.Open(path); openErr == nil {
				var head [32]byte
				n, _ := io.ReadFull(f, head[:])
				_ = f.Close()
				if n > 0 && Sniff(head[:n], path) == FormatRAW {
					return decodeRAWFile(ctx, path, info.Size())
				}
			}
		}

		if info.Size() > maxDecodeFileBytes {
			return nil, fmt.Errorf("image file size %d MB exceeds safe limit (%d MB)", info.Size()>>20, maxDecodeFileBytes>>20)
		}

		data, err = os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		fileSize = info.Size()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	format := Sniff(data, path)
	return decodeBytes(ctx, path, format, data, fileSize)
}

func decodeBytes(ctx context.Context, path string, format Format, data []byte, fileSize int64) (*Asset, error) {
	// Check registered L2/L3/L4 decoders first.
	registryMu.RLock()
	extHandler := extraDecoders[format]
	registryMu.RUnlock()
	if extHandler != nil {
		asset, err := extHandler(ctx, path, data)
		if err == nil && asset != nil {
			asset.Path = path
			asset.FileSize = fileSize
			if asset.Format == "" {
				asset.Format = format
			}
			if asset.FormatLabel == "" {
				asset.FormatLabel = string(asset.Format)
			}
			return asset, nil
		}
		if format != FormatUnknown {
			return nil, fmt.Errorf("decode %s (%s): %w", format, path, err)
		}
	}

	switch format {
	case FormatSVG:
		return decodeSVG(path, data, fileSize)
	case FormatGIFAnimated:
		return decodeAnimatedGIF(path, data, fileSize)
	case FormatAPNG:
		return decodeAnimatedPNG(path, data, fileSize)
	case FormatWebPAnimated:
		return decodeAnimatedWebP(ctx, path, data, fileSize)
	case FormatTIFF:
		return decodeTIFFPage(path, data, fileSize, 0)
	case FormatPNG, FormatJPEG, FormatWebP, FormatBMP, FormatGIF:
		return decodeStandardBitmapWithFallbackOrient(ctx, path, format, data, fileSize, 0)
	default:
		if asset, err := decodeStandardBitmap(path, format, data, fileSize); err == nil {
			return asset, nil
		}
		return nil, fmt.Errorf("unsupported image format %q: %s", format, path)
	}
}

// DecodeForDisplay decodes path in a single disk read: when maxSide > 0 and the image qualifies
// as a large static 8-bit SDR image (>4.5MP), it returns a fast screen-fit FitProxy Asset;
// otherwise it falls straight through to full-resolution decode on the already-read byte buffer
// without re-reading disk or re-probing WIC.
func DecodeForDisplay(ctx context.Context, path string, maxSide int) (decoded *Asset, decodeErr error) {
	if maxSide <= 0 {
		return Decode(ctx, path)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var (
		data     []byte
		fileSize int64
		modTime  time.Time
		err      error
	)
	if archive.IsVirtualPath(path) {
		data, err = archive.ReadEntry(ctx, path, maxDecodeFileBytes)
		if err != nil {
			return nil, err
		}
		fileSize = int64(len(data))
	} else {
		info, statErr := os.Stat(path)
		if statErr != nil {
			return nil, statErr
		}
		modTime = info.ModTime()
		defer func() {
			if decoded != nil && decoded.SourceModified.IsZero() {
				decoded.SourceModified = modTime
			}
		}()

		// Fast-path Camera RAW files via seekable stream so 40-100MB sensor payloads are never read into RAM.
		if isRAWCandidateExt(path) || info.Size() > 8*1024*1024 {
			if f, openErr := os.Open(path); openErr == nil {
				var head [32]byte
				n, _ := io.ReadFull(f, head[:])
				_ = f.Close()
				if n > 0 && Sniff(head[:n], path) == FormatRAW {
					if IsRAWFastProxyCandidate(path) {
						if proxy, perr := decodeRAWFitProxy(ctx, path, info, false); perr != nil || proxy != nil {
							return proxy, perr
						}
					}
					return decodeRAWFile(ctx, path, info.Size())
				}
			}
		}

		if info.Size() > maxDecodeFileBytes {
			return nil, fmt.Errorf("image file size %d MB exceeds safe limit (%d MB)", info.Size()>>20, maxDecodeFileBytes>>20)
		}
		data, err = os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		fileSize = info.Size()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	format := Sniff(data, path)
	if proxy, perr := decodeFitProxyBytes(ctx, path, format, data, fileSize, modTime, maxSide, false); perr != nil || proxy != nil {
		return proxy, perr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return decodeBytes(ctx, path, format, data, fileSize)
}

// peekLocalFileFitProxyEligible checks image dimensions directly from an open local file header
// so DecodeFitProxy can reject small images before reading the payload.
func peekLocalFileFitProxyEligible(f *os.File, format Format, maxSide int) bool {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return true
	}
	var (
		cfg image.Config
		err error
	)
	switch format {
	case FormatJPEG, FormatPNG, FormatWebP, FormatBMP:
		cfg, _, err = image.DecodeConfig(f)
	case FormatHEIC:
		cfg, err = heic.DecodeConfig(f)
	case FormatAVIF:
		cfg, err = avif.DecodeConfig(f)
	default:
		return true
	}
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return true
	}
	_, _, ok := fitProxyDims(cfg.Width, cfg.Height, maxSide)
	return ok
}

// DecodeFitProxy decodes a large static 8-bit SDR image (>4.5MP) directly scaled to <=maxSide
// with full EXIF orientation and ICC color management so background neighbor prefetch uses
// ~10-20 MiB instead of 90-122 MiB while preserving 0ms Fit-mode stepping.
// Returns (nil, nil) when the image is small, HDR, animated, multi-page, or unsupported
// for scaled decode, signaling the caller to fall back to standard Decode.
func DecodeFitProxy(ctx context.Context, path string, maxSide int) (*Asset, error) {
	return decodeFitProxy(ctx, path, maxSide, false)
}

// DecodeForPrefetch loads a speculative local neighbor. Large SDR images require
// native scaling to maxSide. RAW uses the backend's fixed half-size output.
// Small ordinary SDR rasters can return a full asset. A (nil, nil) result defers
// decoding to promotion.
func DecodeForPrefetch(ctx context.Context, path string, maxSide int) (*Asset, error) {
	asset, err := decodeFitProxy(ctx, path, maxSide, true)
	if cancelErr := ctx.Err(); cancelErr != nil {
		asset.Close()
		return nil, cancelErr
	}
	return asset, err
}

// Bound the encoded buffer as well as the output pixels for speculative reads.
const maxPrefetchFileBytes = 32 << 20

func decodeFitProxy(ctx context.Context, path string, maxSide int, prefetch bool) (*Asset, error) {
	if maxSide <= 0 {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var (
		data     []byte
		cfg      image.Config
		cfgOK    bool
		fileSize int64
		modTime  time.Time
		err      error
	)
	if archive.IsVirtualPath(path) {
		if prefetch {
			// Extracting a single neighbor can require expanding a solid archive.
			return nil, nil
		}
		data, err = archive.ReadEntry(ctx, path, maxDecodeFileBytes)
		if err != nil {
			return nil, err
		}
		fileSize = int64(len(data))
	} else {
		info, statErr := os.Stat(path)
		if statErr != nil {
			return nil, statErr
		}
		modTime = info.ModTime()
		if isRAWCandidateExt(path) {
			if IsRAWFastProxyCandidate(path) {
				return decodeRAWFitProxy(ctx, path, info, prefetch)
			}
			return nil, nil
		}
		fileSize = info.Size()
		if fileSize <= 0 || fileSize > maxDecodeFileBytes || (prefetch && fileSize > maxPrefetchFileBytes) {
			return nil, nil
		}
		data, cfg, cfgOK, err = readFitProxyFileWithConfig(ctx, path, fileSize, maxSide, prefetch)
		if err != nil || data == nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return decodeFitProxyBytesWithConfig(ctx, path, Sniff(data, path), data, fileSize, modTime, maxSide, prefetch, cfg, cfgOK)
}

func readFitProxyFile(ctx context.Context, path string, size int64, maxSide int, prefetch bool) ([]byte, error) {
	data, _, _, err := readFitProxyFileWithConfig(ctx, path, size, maxSide, prefetch)
	return data, err
}

func readFitProxyFileWithConfig(ctx context.Context, path string, size int64, maxSide int, prefetch bool) ([]byte, image.Config, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, image.Config{}, false, err
	}
	defer f.Close()
	var head [128]byte
	n, err := io.ReadFull(f, head[:min(size, int64(len(head)))])
	if err != nil {
		return nil, image.Config{}, false, err
	}
	format := Sniff(head[:n], path)
	switch format {
	case FormatJPEG, FormatPNG, FormatWebP, FormatBMP:
		if prefetch {
			if format == FormatPNG && n > 24 && head[24] > 8 {
				return nil, image.Config{}, false, nil
			}
			return readPrefetchRaster(ctx, f, size, head[:n], format, maxSide)
		}
	case FormatHEIC, FormatAVIF:
	case FormatTIFF:
		if _, big := isBigTIFF(head[:n]); prefetch && big {
			return nil, image.Config{}, false, nil
		}
	case FormatJXL, FormatPSD:
		// Even the fit paths materialize full-size float frames or channel planes.
		if prefetch {
			return nil, image.Config{}, false, nil
		}
	default:
		return nil, image.Config{}, false, nil
	}
	if !prefetch && !peekLocalFileFitProxyEligible(f, format, maxSide) {
		return nil, image.Config{}, false, nil
	}
	data, err := readOpenImage(ctx, f, size)
	return data, image.Config{}, false, err
}

func readPrefetchRaster(ctx context.Context, f *os.File, size int64, head []byte, format Format, maxSide int) ([]byte, image.Config, bool, error) {
	// Let DecodeConfig pull more bytes only if the sniff buffer is too short.
	// Keep the original prefix so accepted files can continue without a seek.
	prefix := bytes.NewBuffer(head)
	more := io.LimitReader(f, min(size, 4<<10)-int64(len(head)))
	if format == FormatBMP {
		head = wrapHeaderlessDIB(head)
	}
	cfg, _, err := image.DecodeConfig(io.MultiReader(bytes.NewReader(head), io.TeeReader(more, prefix)))
	cfgOK := err == nil
	// A short header is inconclusive, and small images can be prefetched at full size.
	if cfgOK && uint64(cfg.Width)*uint64(cfg.Height) > fitProxyMinPixels {
		if _, _, ok := fitProxyDims(cfg.Width, cfg.Height, maxSide); !ok {
			return nil, cfg, true, checkDecodeDimensions(cfg)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, image.Config{}, false, err
	}
	data, err := readImageWithPrefix(ctx, f, size, prefix.Bytes())
	return data, cfg, cfgOK, err
}

// readOpenImage reuses the handle from a header or thumbnail probe. Callers have
// already checked the size limit. Stop between chunks when navigation moves on.
func readOpenImage(ctx context.Context, f *os.File, size int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return readImageWithPrefix(ctx, f, size, nil)
}

func readImageWithPrefix(ctx context.Context, f *os.File, size int64, prefix []byte) ([]byte, error) {
	if prefix != nil && int64(len(prefix)) == size {
		return prefix, nil
	}
	data := make([]byte, size)
	const chunkSize = 1 << 20
	for pos := copy(data, prefix); pos < len(data); {
		end := min(pos+chunkSize, len(data))
		if _, err := io.ReadFull(f, data[pos:end]); err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		pos = end
	}
	return data, nil
}

func decodeFitProxyBytes(ctx context.Context, path string, format Format, data []byte, fileSize int64, modTime time.Time, maxSide int, prefetch bool) (*Asset, error) {
	return decodeFitProxyBytesWithConfig(ctx, path, format, data, fileSize, modTime, maxSide, prefetch, image.Config{}, false)
}

func decodeFitProxyBytesWithConfig(ctx context.Context, path string, format Format, data []byte, fileSize int64, modTime time.Time, maxSide int, prefetch bool, cfg image.Config, cfgOK bool) (*Asset, error) {
	switch format {
	case FormatHEIC, FormatAVIF, FormatJXL:
		return decodeNextGenFitProxy(ctx, path, format, data, fileSize, modTime, maxSide, prefetch)
	case FormatTIFF:
		return decodeTIFFFitProxy(ctx, path, data, fileSize, modTime, maxSide, prefetch)
	case FormatPSD:
		if prefetch {
			return nil, nil
		}
		return decodePSDFitProxy(ctx, path, data, fileSize, modTime, maxSide)
	case FormatJPEG, FormatPNG, FormatWebP, FormatBMP:
	default:
		return nil, nil
	}
	if format == FormatBMP {
		data = wrapHeaderlessDIB(data)
	}
	var cfgErr error
	if !cfgOK {
		cfg, _, cfgErr = image.DecodeConfig(bytes.NewReader(data))
	}
	small := false
	if cfgErr == nil {
		if err := checkDecodeDimensions(cfg); err != nil {
			return nil, err
		}
		// Only a verified small, untiled raster may bypass native scaling.
		small = prefetch && uint64(cfg.Width)*uint64(cfg.Height) <= fitProxyMinPixels &&
			max(cfg.Width, cfg.Height) <= GPUSafeMaxDim()
		if _, _, ok := fitProxyDims(cfg.Width, cfg.Height, maxSide); !ok && !small {
			return nil, nil
		}
	} else if prefetch {
		return nil, nil
	}
	if format == FormatJPEG && (isUltraHDRJPEGCandidate(data) || (prefetch && cfg.ColorModel == color.CMYKModel)) {
		return nil, nil
	}
	if format == FormatPNG {
		if prefetch && (len(data) <= 24 || data[24] > 8) {
			return nil, nil
		}
		if _, tr := radiance.PNGColor(data); tr == 16 || tr == 18 {
			return nil, nil
		}
	}

	embeddedICC := radiance.ExtractICC(data)
	if format == FormatJPEG && radiance.ColorManagementEnabled() && isCMYKICC(embeddedICC) {
		return nil, nil
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if small {
		asset, err := decodeCheckedBitmap(ctx, path, format, data, fileSize, 0, embeddedICC)
		if asset != nil {
			asset.SourceModified = modTime
		}
		return asset, err
	}
	o := readEXIFOrientation(data)
	nativeRGBA, hasAlpha, channels, origW, origH, oriented := decodeFastNativeFitProxyOriented(ctx, data, format, o, maxSide)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if nativeRGBA == nil {
		if prefetch || cfgErr != nil {
			return nil, nil
		}
		return decodeRasterFitProxyFallback(ctx, path, format, data, fileSize, modTime, o, maxSide, embeddedICC)
	}
	colorProf := applyRGBAImageColorWithICC(nativeRGBA, format, data, embeddedICC)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rgba := nativeRGBA
	if o > 1 && !oriented {
		rgba = orientToRGBA(nativeRGBA, o)
		if o >= 5 {
			origW, origH = origH, origW
		}
	}
	return buildFitProxyAsset(path, format, string(format), fileSize, modTime, origW, origH, 8, hasAlpha, channels, colorProf, rgba), nil
}

// The caller has already checked the configuration and fit eligibility. This
// fallback allocates the full source image, so it is excluded from prefetch.
func decodeRasterFitProxyFallback(ctx context.Context, path string, format Format, data []byte, fileSize int64, modTime time.Time, orient, maxSide int, embeddedICC []byte) (*Asset, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil || img == nil {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b := img.Bounds()
	origW, origH := b.Dx(), b.Dy()
	if _, _, ok := fitProxyDims(origW, origH, maxSide); !ok {
		return nil, nil
	}
	bitDepth, hasAlpha, channels := inspectImageChannels(img, format)
	scaled := MakePreview(img, maxSide)
	img = nil
	if scaled == nil {
		return nil, nil
	}
	rgba := premulOwnedNRGBAToRGBA(scaled)
	colorProf := applyRGBAImageColorWithICC(rgba, format, data, embeddedICC)
	if orient > 1 {
		rgba = orientToRGBA(rgba, orient)
		if orient >= 5 {
			origW, origH = origH, origW
		}
	}
	return buildFitProxyAsset(path, format, string(format), fileSize, modTime, origW, origH, bitDepth, hasAlpha, channels, colorProf, rgba), nil
}

func buildFitProxyAsset(path string, format Format, label string, fileSize int64, modTime time.Time, origW, origH, bitDepth int, hasAlpha bool, channels int, colorProf string, rgba *image.RGBA) *Asset {
	bmp := ui.NewBitmap(rgba)
	asset := &Asset{
		Path:           path,
		Format:         format,
		FormatLabel:    label,
		FileSize:       fileSize,
		SourceModified: modTime,
		Width:          origW,
		Height:         origH,
		OrigWidth:      origW,
		OrigHeight:     origH,
		BitDepth:       bitDepth,
		HasAlpha:       hasAlpha,
		Channels:       channels,
		ColorProfile:   colorProf,
		Bitmap:         bmp,
		base:           rgba,
	}
	asset.fitProxy.Store(true)
	previewSrc := asset.PrepareDisplayLevels()
	asset.Preview = MakePreview(previewSrc, PreviewMaxSide)
	asset.Thumb = MakePreview(asset.Preview, 128)
	return asset
}

// DecodeThumbnail decodes a lightweight <=maxSide thumbnail without allocating a full-resolution
// GPU ui.Bitmap or 512px Preview, using embedded EXIF/RAW thumbnails when valid.
func DecodeThumbnail(ctx context.Context, path string, maxSide int) (*image.NRGBA, error) {
	thumb, data, sdrPrimaries, err := decodeThumbnailWithRaw(ctx, path, maxSide)
	if err != nil || thumb == nil {
		return thumb, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var icc []byte
	if len(data) > 0 {
		icc = radiance.ExtractICC(data)
	}
	if len(icc) > 0 {
		radiance.ApplyNRGBAICCBytes(thumb, icc)
	} else if sdrPrimaries == 12 || sdrPrimaries == 9 {
		if radiance.ColorManagementEnabled() {
			radiance.ApplyNRGBASDRCICP(thumb, sdrPrimaries, 13)
		}
	} else {
		radiance.ApplyNRGBAICCBytes(thumb, nil)
	}
	return thumb, nil
}

// readJPEGHeaderForICC scans a seekable JPEG stream before SOS and extracts only APP2 ICC_PROFILE
// segments wrapped with an SOI marker so embedded IFD1 thumbnails inherit the main JPEG's ICC profile
// without reading multi-MB image payloads or large APP1/XMP headers.
func readJPEGHeaderForICC(r io.ReadSeeker, size int64) []byte {
	if size < 4 {
		return nil
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil
	}
	var soi [2]byte
	if _, err := io.ReadFull(r, soi[:]); err != nil || soi[0] != 0xFF || soi[1] != 0xD8 {
		return nil
	}
	var out bytes.Buffer
	pos := int64(2)
	var hdr [4]byte
	for segs := 0; segs < 128 && pos+4 <= size; segs++ {
		if _, err := io.ReadFull(r, hdr[:2]); err != nil {
			break
		}
		pos += 2
		if hdr[0] != 0xFF {
			break
		}
		m := hdr[1]
		for m == 0xFF && pos < size {
			if _, err := io.ReadFull(r, hdr[1:2]); err != nil {
				return out.Bytes()
			}
			pos++
			m = hdr[1]
		}
		if m == 0xDA || m == 0xD9 {
			break
		}
		if m == 0x00 || m == 0x01 || (m >= 0xD0 && m <= 0xD8) {
			continue
		}
		if _, err := io.ReadFull(r, hdr[2:4]); err != nil {
			break
		}
		pos += 2
		segLen := int64(binary.BigEndian.Uint16(hdr[2:4]))
		if segLen < 2 || pos+segLen-2 > size {
			break
		}
		payloadLen := segLen - 2
		if m == 0xE2 && payloadLen > 14 && payloadLen <= 65533 {
			seg := make([]byte, payloadLen)
			if _, err := io.ReadFull(r, seg); err != nil {
				break
			}
			pos += payloadLen
			if bytes.Equal(seg[:12], []byte("ICC_PROFILE\x00")) {
				if out.Len() == 0 {
					out.Write([]byte{0xFF, 0xD8})
				}
				out.Write([]byte{0xFF, 0xE2, hdr[2], hdr[3]})
				out.Write(seg)
			}
			continue
		}
		pos += payloadLen
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			break
		}
	}
	return out.Bytes()
}

// extractISOBMFFSDRPrimaries returns Display P3 (12) or BT.2020 (9) primaries from a colr 'nclx' box
// strictly when the transfer characteristics are SDR (not PQ=16 or HLG=18).
func extractISOBMFFSDRPrimaries(data []byte) uint16 {
	limit := min(len(data), 2<<20)
	off := 0
	for off+16 <= limit {
		idx := bytes.Index(data[off:limit], []byte("colr"))
		if idx < 0 {
			return 0
		}
		pos := off + idx
		if pos >= 4 && pos+15 <= len(data) {
			boxSize := int(binary.BigEndian.Uint32(data[pos-4 : pos]))
			if boxSize >= 18 && pos-4+boxSize <= len(data) && string(data[pos+4:pos+8]) == "nclx" {
				prim := binary.BigEndian.Uint16(data[pos+8 : pos+10])
				tr := binary.BigEndian.Uint16(data[pos+10 : pos+12])
				if tr == 16 || tr == 18 {
					return 0
				}
				if prim == 12 || prim == 9 {
					return prim
				}
			}
		}
		off = pos + 4
	}
	return 0
}

// readISOBMFFColorHeader reads only the top-level 'meta' box of an AVIF/HEIC container (via Seek,
// skipping multi-MB 'mdat' boxes) so embedded thumbnails inherit container ICC or SDR nclx primaries.
func readISOBMFFColorHeader(r io.ReadSeeker, size int64) (iccContainer []byte, sdrPrimaries uint16) {
	pos := int64(0)
	var hdr [8]byte
	for boxes := 0; boxes < 1024 && pos+8 <= size; boxes++ {
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			return nil, 0
		}
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return nil, 0
		}
		boxSz := int64(binary.BigEndian.Uint32(hdr[0:4]))
		boxTyp := string(hdr[4:8])
		hdrLen := int64(8)
		if boxSz == 1 {
			var ext [8]byte
			if _, err := io.ReadFull(r, ext[:]); err != nil {
				return nil, 0
			}
			u64 := binary.BigEndian.Uint64(ext[:])
			if u64 > uint64(size-pos) {
				return nil, 0
			}
			boxSz = int64(u64)
			hdrLen = 16
		} else if boxSz == 0 {
			boxSz = size - pos
		}
		if boxSz < hdrLen || boxSz > size-pos {
			return nil, 0
		}
		if boxTyp == "meta" && boxSz <= 2<<20 {
			// Prefix a synthetic 12-byte ftyp header so radiance.ExtractICC routes to extractISOBMFFICC.
			buf := make([]byte, 12+boxSz)
			copy(buf[:12], []byte{0x00, 0x00, 0x00, 0x0C, 'f', 't', 'y', 'p', 'm', 'i', 'f', '1'})
			if _, err := r.Seek(pos, io.SeekStart); err != nil {
				return nil, 0
			}
			if _, err := io.ReadFull(r, buf[12:]); err != nil {
				return nil, 0
			}
			if len(radiance.ExtractICC(buf)) > 0 {
				return buf, 0
			}
			return nil, extractISOBMFFSDRPrimaries(buf)
		}
		pos += boxSz
	}
	return nil, 0
}

func tryEmbeddedThumbFromReader(r io.ReadSeeker, size int64, format Format, maxSide int) (*image.NRGBA, []byte, uint16, bool) {
	switch format {
	case FormatAVIF, FormatHEIC:
		_, _ = r.Seek(0, io.SeekStart)
		var embedded image.Image
		var err error
		if format == FormatHEIC {
			embedded, err = heic.DecodeThumbnail(r, heic.Options{AutoRotate: true})
		} else {
			embedded, err = avif.DecodeThumbnail(r, avif.Options{AutoRotate: true})
		}
		if err == nil && embedded != nil {
			iccBuf, sdrPrim := readISOBMFFColorHeader(r, size)
			return MakePreview(embedded, maxSide), iccBuf, sdrPrim, true
		}
	case FormatJPEG:
		if thumbBytes, mainOrient := imgmeta.ExtractEmbeddedThumbReader(r, size); len(thumbBytes) > 0 {
			if checkImageConfigBounds(thumbBytes) == nil {
				_, _ = r.Seek(0, io.SeekStart)
				mainCfg, _, errMain := image.DecodeConfig(r)
				thumbImg, _, errThumb := image.Decode(bytes.NewReader(thumbBytes))
				if errMain == nil && errThumb == nil && mainCfg.Width > 0 && mainCfg.Height > 0 {
					tb := thumbImg.Bounds()
					tw, th := tb.Dx(), tb.Dy()
					if tw >= 80 && th >= 80 {
						mainAspect := float64(mainCfg.Width) / float64(mainCfg.Height)
						thumbAspect := float64(tw) / float64(th)
						if math.Abs(mainAspect-thumbAspect)/max(mainAspect, 0.01) < 0.06 {
							iccData := readJPEGHeaderForICC(r, size)
							if len(iccData) == 0 {
								iccData = thumbBytes
							}
							o := readEXIFOrientation(thumbBytes)
							if o <= 1 {
								o = mainOrient
							}
							if o > 1 {
								thumbImg = orientToNRGBA(thumbImg, o)
							}
							return MakePreview(thumbImg, maxSide), iccData, 0, true
						}
					}
				}
			}
		}
	}
	return nil, nil, 0, false
}

func extractKRAPreviewThumbReader(r io.ReaderAt, size int64, maxSide int) *image.NRGBA {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil
	}
	for _, f := range zr.File {
		if f.Name == "preview.png" {
			rc, err := f.Open()
			if err != nil {
				return nil
			}
			pngBytes, err := io.ReadAll(io.LimitReader(rc, 8<<20))
			_ = rc.Close()
			if err != nil || len(pngBytes) == 0 || checkImageConfigBounds(pngBytes) != nil {
				return nil
			}
			if fast := decodeThumbFastNative(pngBytes, FormatPNG, maxSide, 0); fast != nil {
				return fast
			}
			if img, _, err := image.Decode(bytes.NewReader(pngBytes)); err == nil && img != nil {
				return MakePreview(img, maxSide)
			}
		}
	}
	return nil
}

func extractKRAPreviewThumb(data []byte, maxSide int) *image.NRGBA {
	return extractKRAPreviewThumbReader(bytes.NewReader(data), int64(len(data)), maxSide)
}

func maskShiftBits(mask uint32) (shift int, maxVal uint32) {
	if mask == 0 {
		return 0, 0
	}
	shift = bits.TrailingZeros32(mask)
	return shift, mask >> shift
}

func decodeDDSThumb(data []byte, maxSide int) *image.NRGBA {
	if len(data) < 128 || string(data[0:4]) != "DDS " {
		return nil
	}
	sh := int(binary.LittleEndian.Uint32(data[12:16]))
	sw := int(binary.LittleEndian.Uint32(data[16:20]))
	mipCount := int(binary.LittleEndian.Uint32(data[28:32]))
	pfFlags := binary.LittleEndian.Uint32(data[80:84])
	bpp := int(binary.LittleEndian.Uint32(data[88:92]))
	if sw <= 0 || sh <= 0 || max(sw, sh) <= maxSide {
		return nil
	}
	if mipCount > 1 {
		// Select the smallest existing mip level whose longest side is still >= maxSide.
		w, h := sw, sh
		bestLevel := 0
		for lvl := 1; lvl < mipCount && lvl < 16; lvl++ {
			nw, nh := max(w>>1, 1), max(h>>1, 1)
			if max(nw, nh) < maxSide {
				break
			}
			w, h = nw, nh
			bestLevel = lvl
		}
		if bestLevel > 0 {
			if pi, err := (dds.Decoder{}).DecodeMipLevel(data, bestLevel); err == nil && pi != nil {
				return MakePreview(unwrapPicsetImage(pi), maxSide)
			}
		}
	}
	// Fast direct box-sampling for single-mip uncompressed 24/32bpp DDS (avoids full-res decode).
	if pfFlags&0x40 != 0 && pfFlags&0x04 == 0 && (bpp == 24 || bpp == 32) {
		bytesPerPx := bpp / 8
		if len(data) >= 128+sw*sh*bytesPerPx {
			rMask := binary.LittleEndian.Uint32(data[92:96])
			gMask := binary.LittleEndian.Uint32(data[96:100])
			bMask := binary.LittleEndian.Uint32(data[100:104])
			aMask := binary.LittleEndian.Uint32(data[104:108])
			rSh, rMax := maskShiftBits(rMask)
			gSh, gMax := maskShiftBits(gMask)
			bSh, bMax := maskShiftBits(bMask)
			hasA := pfFlags&0x01 != 0 && aMask != 0
			aSh, aMax := maskShiftBits(aMask)
			if rMax > 0 && gMax > 0 && bMax > 0 {
				dw, dh := maxSide, maxSide
				if sw >= sh {
					dh = max(int(math.Round(float64(sh)*float64(maxSide)/float64(sw))), 1)
				} else {
					dw = max(int(math.Round(float64(sw)*float64(maxSide)/float64(sh))), 1)
				}
				ratio := math.Max(float64(sw)/float64(dw), float64(sh)/float64(dh))
				k := min(max(int(math.Ceil(ratio)), 1), 4)
				fx, fy := float64(sw)/float64(dw), float64(sh)/float64(dh)
				cols := make([]int, dw*k)
				for ox := 0; ox < dw; ox++ {
					for i := 0; i < k; i++ {
						cols[ox*k+i] = min(int((float64(ox)+(float64(i)+0.5)/float64(k))*fx), sw-1) * bytesPerPx
					}
				}
				pix := data[128:]
				stride := sw * bytesPerPx
				dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
				nSamples := uint64(k * k)
				process := func(y0, y1 int) {
					var rows [4]int
					for oy := y0; oy < y1; oy++ {
						for j := 0; j < k; j++ {
							rows[j] = min(int((float64(oy)+(float64(j)+0.5)/float64(k))*fy), sh-1) * stride
						}
						dRow := dst.Pix[oy*dst.Stride : oy*dst.Stride+dw*4]
						for ox := 0; ox < dw; ox++ {
							var sr, sg, sb, sa uint64
							cSlice := cols[ox*k : ox*k+k]
							for j := 0; j < k; j++ {
								rb := rows[j]
								for _, coff := range cSlice {
									off := rb + coff
									var px uint32
									if bytesPerPx == 4 {
										px = binary.LittleEndian.Uint32(pix[off:])
									} else {
										px = uint32(pix[off]) | uint32(pix[off+1])<<8 | uint32(pix[off+2])<<16
									}
									r := ((px & rMask) >> rSh) * 255 / rMax
									g := ((px & gMask) >> gSh) * 255 / gMax
									b := ((px & bMask) >> bSh) * 255 / bMax
									a := uint32(255)
									if hasA {
										a = ((px & aMask) >> aSh) * 255 / aMax
									}
									sr += uint64(r) * uint64(a)
									sg += uint64(g) * uint64(a)
									sb += uint64(b) * uint64(a)
									sa += uint64(a)
								}
							}
							o := ox * 4
							if sa == 0 {
								clear(dRow[o : o+4])
							} else {
								dRow[o+0] = uint8(min((sr+sa/2)/sa, 255))
								dRow[o+1] = uint8(min((sg+sa/2)/sa, 255))
								dRow[o+2] = uint8(min((sb+sa/2)/sa, 255))
								dRow[o+3] = uint8((sa + nSamples/2) / nSamples)
							}
						}
					}
				}
				if dw*dh >= 32768 {
					runRowsRange(dh, process)
				} else {
					process(0, dh)
				}
				return dst
			}
		}
	}
	return nil
}

func decodeThumbnailWithRaw(ctx context.Context, path string, maxSide int) (*image.NRGBA, []byte, uint16, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, 0, err
	}
	if maxSide <= 0 {
		maxSide = 128
	}
	var (
		data   []byte
		format Format
	)
	if archive.IsVirtualPath(path) {
		var err error
		data, err = archive.ReadEntry(ctx, path, maxDecodeFileBytes)
		if err != nil {
			return nil, nil, 0, err
		}
		format = Sniff(data, path)
		if th, iccBuf, sdrPrim, ok := tryEmbeddedThumbFromReader(bytes.NewReader(data), int64(len(data)), format, maxSide); ok {
			return th, iccBuf, sdrPrim, nil
		}
	} else {
		f, err := os.Open(path)
		if err != nil {
			return nil, nil, 0, err
		}
		info, statErr := f.Stat()
		if statErr != nil {
			_ = f.Close()
			return nil, nil, 0, statErr
		}
		size := info.Size()
		var head [32]byte
		n, _ := io.ReadFull(f, head[:])
		format = Sniff(head[:n], path)

		if format == FormatRAW {
			if jpgBytes, err := imgmeta.ExtractRAWPreviewReader(f, size, maxRawPreviewBytes); err == nil && len(jpgBytes) > 0 {
				var rawOrient int
				if meta, ok := imgmeta.Read(f, size); ok {
					rawOrient = meta.Orientation
				}
				_ = f.Close()
				th, terr := decodeRAWPreviewThumb(jpgBytes, maxSide, rawOrient)
				return th, jpgBytes, 0, terr
			}
		} else if format == FormatKRA {
			if th := extractKRAPreviewThumbReader(f, size, maxSide); th != nil {
				_ = f.Close()
				return th, nil, 0, nil
			}
		} else if th, iccBuf, sdrPrim, ok := tryEmbeddedThumbFromReader(f, size, format, maxSide); ok {
			_ = f.Close()
			return th, iccBuf, sdrPrim, nil
		}

		if size > maxDecodeFileBytes {
			_ = f.Close()
			return nil, nil, 0, fmt.Errorf("image file size %d MB exceeds safe limit (%d MB)", size>>20, maxDecodeFileBytes>>20)
		}
		data, err = readOpenImage(ctx, f, size)
		_ = f.Close()
		if err != nil {
			return nil, nil, 0, err
		}
		format = Sniff(data, path)
	}

	if err := ctx.Err(); err != nil {
		return nil, nil, 0, err
	}
	if format == FormatPSD {
		if jpg, ok := extractPSDThumbnailJPEG(data); ok && checkImageConfigBounds(jpg) == nil {
			if fast := decodeThumbFastNative(jpg, FormatJPEG, maxSide, 0); fast != nil {
				return fast, data, 0, nil
			}
			if img, _, err := image.Decode(bytes.NewReader(jpg)); err == nil && img != nil {
				return MakePreview(img, maxSide), data, 0, nil
			}
		}
	}
	if format == FormatEXR {
		if prev, ok := extractEXRPreview(data); ok && prev != nil {
			return MakePreview(prev, maxSide), nil, 0, nil
		}
	}
	if format == FormatKRA {
		if th := extractKRAPreviewThumb(data, maxSide); th != nil {
			return th, nil, 0, nil
		}
	}
	if format == FormatDDS {
		if th := decodeDDSThumb(data, maxSide); th != nil {
			return th, data, 0, nil
		}
	}

	if format == FormatRAW {
		// Some RAW files keep the embedded JPEG outside the offsets the reader knows about.
		if jpgBytes, err := ExtractRAWPreview(data, path); err == nil && len(jpgBytes) > 0 {
			var rawOrient int
			if meta, ok := imgmeta.ReadBytes(data); ok {
				rawOrient = meta.Orientation
			}
			if rawOrient <= 1 {
				rawOrient = readEXIFOrientation(data)
			}
			if thumb, err := decodeRAWPreviewThumb(jpgBytes, maxSide, rawOrient); err == nil && thumb != nil {
				return thumb, jpgBytes, 0, nil
			}
		}
	}

	if format == FormatSVG {
		svg, err := ui.ParseSVG(normalizeSVGData(data))
		if err != nil {
			return nil, nil, 0, err
		}
		darkSVG := svg.WithDark(true)
		w, h := ui.ImageSize(darkSVG)
		if w <= 0 || h <= 0 {
			w, h = 512, 512
		}
		tw, th := maxSide, maxSide
		if w >= h {
			th = max(int(math.Round(float64(maxSide)*float64(h)/float64(w))), 1)
		} else {
			tw = max(int(math.Round(float64(maxSide)*float64(w)/float64(h))), 1)
		}
		if rendered := darkSVG.Image(tw, th, color.White); rendered != nil {
			return toNRGBAFast(rendered), nil, 0, nil
		}
		return nil, nil, 0, fmt.Errorf("render SVG thumbnail failed: %s", path)
	}

	if format == FormatTIFF {
		tiffData := data
		if bigOffs, bigBO := listBigTIFFIFDOffsets(data); len(bigOffs) > 0 && bigBO != nil {
			if classic, cerr := buildClassicTIFFFromBigTIFFPage(data, bigBO, bigOffs[0]); cerr == nil {
				tiffData = classic
			}
		}
		if fast := decodeThumbFastNative(tiffData, FormatTIFF, maxSide, 0); fast != nil {
			return fast, tiffData, 0, nil
		}
		if err := checkImageConfigBounds(tiffData); err != nil {
			return nil, nil, 0, err
		}
		img, err := tiff.Decode(bytes.NewReader(tiffData))
		if err != nil {
			return nil, nil, 0, err
		}
		if o := readEXIFOrientation(tiffData); o > 1 {
			img = orientToNRGBA(img, o)
		}
		return MakePreview(img, maxSide), tiffData, 0, nil
	}

	switch format {
	case FormatAVIF, FormatHEIC, FormatJXL:
		if format == FormatHEIC || format == FormatAVIF {
			if fast := decodeThumbFastNative(data, format, maxSide, 0); fast != nil {
				return fast, data, extractISOBMFFSDRPrimaries(data), nil
			}
			if err := ctx.Err(); err != nil {
				return nil, nil, 0, err
			}
		}
		th, prim, tr, err := decodeNextGenThumb(format, data, maxSide)
		if err != nil {
			return nil, nil, 0, err
		}
		if tr == 16 || tr == 18 {
			return th, nil, 0, nil
		}
		var sdrPrim uint16
		if prim == 12 || prim == 9 {
			sdrPrim = prim
		}
		return th, data, sdrPrim, nil
	}

	if format == FormatWebPAnimated {
		if frames, _, _, _, err := decodeWebPAnimationFrames(ctx, data, 1); err == nil && len(frames) > 0 {
			return MakePreview(frames[0], maxSide), data, 0, nil
		}
	}

	if format == FormatJPEG || format == FormatJXR || format == FormatWebP || format == FormatBMP {
		bmpData := data
		if format == FormatBMP {
			bmpData = wrapHeaderlessDIB(data)
		}
		if fast := decodeThumbFastNative(bmpData, format, maxSide, 0); fast != nil {
			return fast, bmpData, 0, nil
		}
	}
	if format == FormatPNG {
		if prim, tr := radiance.PNGColor(data); tr != 16 && tr != 18 {
			if fast := decodeThumbFastNative(data, FormatPNG, maxSide, 0); fast != nil {
				var sdrPrim uint16
				if prim == 12 || prim == 9 {
					sdrPrim = prim
				}
				return fast, data, sdrPrim, nil
			}
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, nil, 0, err
	}
	registryMu.RLock()
	sh := sourceDecoders[format]
	registryMu.RUnlock()
	if sh != nil {
		img, err := sh(ctx, path, data)
		if err != nil {
			return nil, nil, 0, err
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, 0, err
		}
		return MakePreview(img, maxSide), data, 0, nil
	}

	if format == FormatBMP {
		data = wrapHeaderlessDIB(data)
	}
	if err := checkImageConfigBounds(data); err != nil {
		return nil, nil, 0, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, nil, 0, err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, 0, err
	}
	img = applyEXIFOrientation(img, data)
	if format == FormatPNG {
		if prim, tr := radiance.PNGColor(data); tr == 16 || tr == 18 {
			return MakePreview(radiance.CICPToSDRRGBA(MakePreview(img, maxSide), prim, tr), maxSide), nil, 0, nil
		} else if prim == 12 || prim == 9 {
			return MakePreview(img, maxSide), data, prim, nil
		}
	}
	return MakePreview(img, maxSide), data, 0, nil
}

func decodeRAWPreviewThumb(jpgBytes []byte, maxSide, rawOrient int) (*image.NRGBA, error) {
	if fast := decodeThumbFastNative(jpgBytes, FormatJPEG, maxSide, rawOrient); fast != nil {
		return fast, nil
	}
	if err := checkImageConfigBounds(jpgBytes); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(jpgBytes))
	if err != nil {
		return nil, err
	}
	orient := readEXIFOrientation(jpgBytes)
	if orient <= 1 {
		orient = rawOrient
	}
	if orient > 1 {
		img = orientToNRGBA(img, orient)
	}
	return MakePreview(img, maxSide), nil
}

// DecodeSource decodes an image file into a standard Go image.Image for high-fidelity
// non-destructive export or clipboard synthesis.
func DecodeSource(ctx context.Context, path string) (image.Image, Format, error) {
	return DecodeSourcePage(ctx, path, 0)
}

// DecodeSourcePage decodes a specific 0-based page from a static or multi-page image container
// (e.g. multi-page TIFF or multi-size ICO) into a full-resolution Go image.Image for export.
func DecodeSourcePage(ctx context.Context, path string, page int) (image.Image, Format, error) {
	return decodeSourcePage(ctx, path, page, false)
}

// ErrSequence marks an input that would lose frames or pages during still export.
var ErrSequence = errors.New("animation or multi-page image")

// DecodeBatchSource returns the original archive entry alongside the decoded
// pixels so that metadata and pixels come from a single decompression.
func DecodeBatchSource(ctx context.Context, path string, firstOnly bool) (image.Image, []byte, error) {
	if !archive.IsVirtualPath(path) {
		img, _, err := decodeSourcePage(ctx, path, 0, !firstOnly)
		return img, nil, err
	}
	data, err := archive.ReadEntry(ctx, path, maxDecodeFileBytes)
	if err != nil {
		return nil, nil, err
	}
	img, _, err := decodeSourceData(ctx, path, 0, data, !firstOnly)
	return img, data, err
}

func decodeSourcePage(ctx context.Context, path string, page int, singleOnly bool) (image.Image, Format, error) {
	if err := ctx.Err(); err != nil {
		return nil, FormatUnknown, err
	}
	if page < 0 {
		page = 0
	}
	var data []byte
	if archive.IsVirtualPath(path) {
		var err error
		data, err = archive.ReadEntry(ctx, path, maxDecodeFileBytes)
		if err != nil {
			return nil, FormatUnknown, err
		}
	} else if isRAWCandidateExt(path) {
		if HasFastRAWBackend() {
			if img16, ok := decodeFastRAWFile16(ctx, path); ok && img16 != nil {
				return img16, FormatRAW, ctx.Err()
			}
		}
		img, rawData, err := developFileWithData(ctx, path)
		if err != nil {
			return nil, FormatRAW, err
		}
		if img != nil {
			return img, FormatRAW, nil
		}
		if len(rawData) > 0 {
			if Sniff(rawData, path) == FormatRAW {
				// WIC already attempted and returned nil on rawData; extract embedded preview directly
				// without re-reading disk or invoking WIC a second time.
				previewImg, perr := decodeRAWPreviewSource(rawData, path)
				if perr != nil {
					return nil, FormatRAW, fmt.Errorf("decode %s (%s): %w", FormatRAW, path, perr)
				}
				return previewImg, FormatRAW, nil
			}
			data = rawData
		}
	}
	if len(data) == 0 {
		if info, err := os.Stat(path); err == nil && info.Size() > maxDecodeFileBytes {
			return nil, FormatUnknown, fmt.Errorf("image file size %d MB exceeds safe limit (%d MB)", info.Size()>>20, maxDecodeFileBytes>>20)
		}
		var err error
		data, err = os.ReadFile(path)
		if err != nil {
			return nil, FormatUnknown, err
		}
	}
	return decodeSourceData(ctx, path, page, data, singleOnly)
}

func decodeSourceData(ctx context.Context, path string, page int, data []byte, singleOnly bool) (image.Image, Format, error) {
	if err := ctx.Err(); err != nil {
		return nil, FormatUnknown, err
	}
	format := Sniff(data, path)
	if singleOnly {
		switch format {
		case FormatGIFAnimated, FormatAPNG, FormatWebPAnimated:
			return nil, format, ErrSequence
		case FormatTIFF:
			offsets, _ := listTIFFIFDOffsets(data)
			big, _ := listBigTIFFIFDOffsets(data)
			if len(offsets) > 1 || len(big) > 1 {
				return nil, format, ErrSequence
			}
		case FormatICO:
			if len(parseICOEntries(data)) > 1 {
				return nil, format, ErrSequence
			}
		case FormatAVIF, FormatHEIC:
			if isAnimatedISOBMFFContainer(data) {
				return nil, format, ErrSequence
			}
		case FormatJXL:
			if !isJXLStaticDefaultHeader(data) {
				asset, err := decodeJXL(ctx, path, data)
				if err != nil {
					return nil, format, err
				}
				animated := asset.AnimDecoder != nil
				asset.Close()
				if animated {
					return nil, format, ErrSequence
				}
			}
		}
	}

	// BigTIFF single/multi-page translation for DecodeSourcePage (both page 0 and page > 0).
	if format == FormatTIFF {
		if bigOffs, bigBO := listBigTIFFIFDOffsets(data); len(bigOffs) > 0 && bigBO != nil {
			idx := page
			if idx < 0 || idx >= len(bigOffs) {
				idx = 0
			}
			classic, cerr := buildClassicTIFFFromBigTIFFPage(data, bigBO, bigOffs[idx])
			if cerr != nil {
				return nil, format, cerr
			}
			data = classic
			page = 0
		}
	}

	// Multi-page container page-specific extraction (prevents always exporting page 0).
	if page > 0 {
		switch format {
		case FormatTIFF:
			offsets, bo := listTIFFIFDOffsets(data)
			var rdr io.ReadSeeker = bytes.NewReader(data)
			pageOrient := 1
			var pageICC []byte
			if page < len(offsets) && bo != nil {
				rdr = newPatchedTIFFReader(data, bo, offsets[page])
				pageOrient, pageICC = readTIFFIFDMetadata(data, bo, offsets[page])
			} else {
				pageOrient = readEXIFOrientation(data)
				pageICC = radiance.ExtractICC(data)
			}
			if err := checkTIFFConfigBounds(rdr); err != nil {
				return nil, format, err
			}
			if img, err := tiff.Decode(rdr); err == nil && img != nil {
				if cm, ok := img.(*image.CMYK); ok {
					icc := pageICC
					if len(icc) == 0 {
						icc = radiance.ExtractICC(data)
					}
					img = radiance.ConvertImageToSRGB(cm, icc)
				}
				return orientImage(img, pageOrient), format, nil
			}
			if cm, _ := decodeFastNativePageCMYK(data, page); cm != nil {
				icc := pageICC
				if len(icc) == 0 {
					icc = radiance.ExtractICC(data)
				}
				img := radiance.ConvertImageToSRGB(cm, icc)
				return orientImage(img, pageOrient), format, nil
			}
			if hiImg, _ := decodeFastNativePageHighDepth(data, page); hiImg != nil {
				return orientImage(hiImg, pageOrient), format, nil
			}
			if nrgba := decodeFastNativePageNRGBA(data, page); nrgba != nil {
				if pageOrient > 1 {
					return orientToNRGBA(nrgba, pageOrient), format, nil
				}
				return nrgba, format, nil
			}
		case FormatICO:
			if entries := parseICOEntries(data); page < len(entries) {
				single := buildSingleEntryICO(entries[page])
				if img, err := decodeICOBytes(single); err == nil && img != nil {
					return img, format, nil
				}
			}
		}
	}

	registryMu.RLock()
	sh := sourceDecoders[format]
	registryMu.RUnlock()
	if sh != nil {
		img, err := sh(ctx, path, data)
		if err == nil && img != nil {
			return img, format, nil
		}
		if format != FormatUnknown {
			return nil, format, fmt.Errorf("decode %s (%s): %w", format, path, err)
		}
	}

	switch format {
	case FormatTIFF, FormatJPEG, FormatWebP, FormatPNG:
		// Skip WIC for CMYK JPEGs/TIFFs carrying a CMYK ICC profile so pure-Go decode retains CMYK channels for accurate sRGB conversion.
		if !((format == FormatJPEG || format == FormatTIFF) && hasEmbeddedCMYKICC(data)) {
			if img := decodeFastNativeNRGBA(data, format); img != nil {
				if o := readEXIFOrientation(data); o > 1 {
					img = orientToNRGBA(img, o)
				}
				return img, format, nil
			}
		}
	}

	switch format {
	case FormatWebPAnimated:
		frames, _, _, _, err := decodeWebPAnimationFrames(ctx, data, 1)
		if err != nil || len(frames) == 0 {
			return nil, format, fmt.Errorf("decode animated WebP frame: %w", err)
		}
		return orientToNRGBA(frames[0], 1), format, nil
	case FormatSVG:
		svg, err := ui.ParseSVG(normalizeSVGData(data))
		if err != nil {
			return nil, format, err
		}
		w, h := ui.ImageSize(svg)
		if w <= 0 || h <= 0 {
			w, h = 1024, 1024
		}
		const minSVGSide = 1024.0
		const maxSVGSide = 8192.0
		fw, fh := float64(w), float64(h)
		if max(fw, fh) < minSVGSide {
			scale := minSVGSide / max(fw, fh)
			fw *= scale
			fh *= scale
		}
		if fw > maxSVGSide || fh > maxSVGSide {
			scale := maxSVGSide / max(fw, fh)
			fw *= scale
			fh *= scale
		}
		iw := max(int(math.Ceil(fw)), 1)
		ih := max(int(math.Ceil(fh)), 1)
		img := svg.WithDark(true).Image(iw, ih, color.White)
		return img, format, nil
	case FormatTIFF:
		if err := checkImageConfigBounds(data); err != nil {
			return nil, format, err
		}
		img, err := tiff.Decode(bytes.NewReader(data))
		if err != nil {
			if cm, _ := decodeFastNativePageCMYK(data, 0); cm != nil {
				img = cm
				err = nil
			}
		}
		if err != nil {
			if hiImg, _ := decodeFastNativePageHighDepth(data, 0); hiImg != nil {
				img = hiImg
				err = nil
			}
		}
		if err != nil {
			return nil, format, err
		}
		if cm, ok := img.(*image.CMYK); ok {
			img = radiance.ConvertImageToSRGB(cm, radiance.ExtractICC(data))
		}
		return applyEXIFOrientation(img, data), format, nil
	default:
		if format == FormatBMP {
			data = wrapHeaderlessDIB(data)
		}
		if err := checkImageConfigBounds(data); err != nil {
			return nil, format, err
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, format, err
		}
		if format == FormatWebP {
			switch img.(type) {
			case *image.YCbCr, *image.NYCbCrA:
				img = webpYCbCrToNRGBA(img)
			}
		}
		if cm, ok := img.(*image.CMYK); ok && format == FormatJPEG {
			img = radiance.ConvertImageToSRGB(cm, radiance.ExtractICC(data))
		}
		img = applyEXIFOrientation(img, data)
		if format == FormatPNG {
			prim, tr := radiance.PNGColor(data)
			img = radiance.FromCICP(img, prim, tr)
		}
		return img, format, nil
	}
}

func decodeStandardBitmap(path string, format Format, data []byte, size int64) (*Asset, error) {
	return decodeStandardBitmapWithFallbackOrient(context.Background(), path, format, data, size, 0)
}

func decodeStandardBitmapWithFallbackOrient(ctx context.Context, path string, format Format, data []byte, size int64, fallbackOrient int) (*Asset, error) {
	if format == FormatUnknown {
		format = FormatPNG
	}

	if format == FormatBMP {
		data = wrapHeaderlessDIB(data)
	}
	// Guard against compressed decompression bombs BEFORE any pixel decoding (including HDR PNG cICP and WIC).
	if err := checkImageConfigBounds(data); err != nil {
		return nil, err
	}
	if format == FormatPNG {
		if prim, tr := radiance.PNGColor(data); tr == 16 || tr == 18 {
			src, _, err := image.Decode(bytes.NewReader(data))
			if cancelErr := ctx.Err(); cancelErr != nil {
				return nil, cancelErr
			}
			if err == nil {
				return AssetFromCICP(path, format, string(format), size, applyEXIFOrientation(src, data), prim, tr), nil
			}
		}
	}

	return decodeCheckedBitmap(ctx, path, format, data, size, fallbackOrient, radiance.ExtractICC(data))
}

// Both ordinary display and small prefetch already checked dimensions and HDR.
// Reuse the same orientation and ICC bytes if the native codec declines the image.
func decodeCheckedBitmap(ctx context.Context, path string, format Format, data []byte, size int64, fallbackOrient int, embeddedICC []byte) (*Asset, error) {
	o := readEXIFOrientation(data)
	if o <= 1 && fallbackOrient > 1 {
		o = fallbackOrient
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	skipWICForCMYK := format == FormatJPEG && radiance.ColorManagementEnabled() && isCMYKICC(embeddedICC)
	if !skipWICForCMYK && (format == FormatJPEG || format == FormatPNG || format == FormatWebP || format == FormatBMP) {
		nativeRGBA, hasAlpha, channels, origW, origH, oriented := decodeFastNativeRGBACappedOriented(ctx, data, format, o)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if nativeRGBA != nil {
			colorProf := applyRGBAImageColorWithICC(nativeRGBA, format, data, embeddedICC)
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			rgba := nativeRGBA
			if o > 1 && !oriented {
				rgba = orientToRGBA(nativeRGBA, o)
				if o >= 5 {
					origW, origH = origH, origW
				}
			}
			overview, fullRaster, w, h, oversized := attachTiledDisplayRGBA(rgba, origW, origH)
			bmp := ui.NewBitmap(overview)
			asset := &Asset{
				Path:         path,
				Format:       format,
				FormatLabel:  string(format),
				FileSize:     size,
				Width:        w,
				Height:       h,
				OrigWidth:    origW,
				OrigHeight:   origH,
				Oversized:    oversized,
				BitDepth:     8,
				HasAlpha:     hasAlpha,
				Channels:     channels,
				ColorProfile: colorProf,
				Bitmap:       bmp,
				base:         overview,
				fullRaster:   fullRaster,
			}
			if oversized && fullRaster == nil {
				bw, bh := bmp.Size()
				asset.Warnings = append(asset.Warnings, fmt.Sprintf("GPU %dx%d", bw, bh))
			}
			previewSrc := asset.PrepareDisplayLevels()
			asset.Preview = MakePreview(previewSrc, PreviewMaxSide)
			asset.Thumb = MakePreview(asset.Preview, 128)
			if format == FormatJPEG && isUltraHDRJPEGCandidate(data) {
				basePrim := inferJPEGPrimaries(embeddedICC)
				if spec, ok := extractUltraHDRJPEG(data, o, basePrim); ok && spec != nil {
					if radiance.ColorManagementEnabled() && radiance.EffectiveDisplayICCProfile() == nil && colorProf != "" && basePrim != 1 {
						spec.BasePrimaries = 1
					}
					asset.GainMap = spec
					asset.EnsureGainMapBitmap()
				}
			}
			return asset, nil
		}
	}

	// Single-decode pipeline: decode once via Go stdlib/x-image, orient & convert in parallel to
	// premultiplied *image.RGBA, wrap zero-copy in ui.NewBitmap, and downsample Preview + Thumb in integer math.
	src, _, err := image.Decode(bytes.NewReader(data))
	if cancelErr := ctx.Err(); cancelErr != nil {
		return nil, cancelErr
	}
	if err != nil {
		bmp, berr := ui.DecodeBitmap(data)
		if berr != nil {
			return nil, err
		}
		w, h := bmp.Size()
		return &Asset{
			Path:        path,
			Format:      format,
			FormatLabel: string(format),
			FileSize:    size,
			Width:       w,
			Height:      h,
			BitDepth:    8,
			Channels:    3,
			Bitmap:      bmp,
		}, nil
	}

	bitDepth, hasAlpha, channels := inspectImageChannels(src, format)

	var rgba *image.RGBA
	var colorProf string
	if cmyk, isCMYK := src.(*image.CMYK); isCMYK {
		if converted, cp := radiance.ApplyCMYKICC(cmyk, data); converted != nil {
			rgba = converted
			colorProf = cp
			if o > 1 {
				rgba = orientToRGBA(rgba, o)
			}
		}
	}
	if rgba == nil {
		if format == FormatWebP {
			rgba = orientWebPToRGBA(src, o)
			colorProf = applyRGBAImageColorWithICC(rgba, format, data, embeddedICC)
		} else if is16BitSDRImage(src) {
			rgba, colorProf = convert16BitSDRForDisplay(src, format, data, embeddedICC, 0, 0, o)
		} else {
			rgba = orientToRGBA(src, o)
			colorProf = applyRGBAImageColorWithICC(rgba, format, data, embeddedICC)
		}
	}
	origW, origH := rgba.Rect.Dx(), rgba.Rect.Dy()
	overview, fullRaster, w, h, oversized := attachTiledDisplayRGBA(rgba, origW, origH)
	bmp := ui.NewBitmap(overview)

	asset := &Asset{
		Path:         path,
		Format:       format,
		FormatLabel:  string(format),
		FileSize:     size,
		Width:        w,
		Height:       h,
		OrigWidth:    origW,
		OrigHeight:   origH,
		Oversized:    oversized,
		BitDepth:     bitDepth,
		HasAlpha:     hasAlpha,
		Channels:     channels,
		ColorProfile: colorProf,
		Bitmap:       bmp,
		base:         overview,
		fullRaster:   fullRaster,
	}
	if oversized && fullRaster == nil {
		bw, bh := bmp.Size()
		asset.Warnings = append(asset.Warnings, fmt.Sprintf("GPU %dx%d", bw, bh))
	}
	previewSrc := asset.PrepareDisplayLevels()
	asset.Preview = MakePreview(previewSrc, PreviewMaxSide)
	asset.Thumb = MakePreview(asset.Preview, 128)
	if format == FormatJPEG && isUltraHDRJPEGCandidate(data) {
		basePrim := inferJPEGPrimaries(embeddedICC)
		if spec, ok := extractUltraHDRJPEG(data, o, basePrim); ok && spec != nil {
			if radiance.ColorManagementEnabled() && radiance.EffectiveDisplayICCProfile() == nil && colorProf != "" && basePrim != 1 {
				spec.BasePrimaries = 1
			}
			asset.GainMap = spec
			asset.EnsureGainMapBitmap()
		}
	}
	return asset, nil
}

func decodeSVG(path string, data []byte, size int64) (*Asset, error) {
	if err := validateSVGLimits(data); err != nil {
		return nil, err
	}
	normalized := normalizeSVGData(data)
	svg, err := ui.ParseSVG(normalized)
	if err != nil {
		return nil, err
	}
	darkSVG := svg.WithDark(true)
	w, h := ui.ImageSize(darkSVG)
	if w <= 0 || h <= 0 {
		w, h = 512, 512
	}
	// Rasterize ONCE at high resolution (1024..2560px) and fast-downsample Preview & Thumb from it
	// (3x faster open than re-rasterizing the SVG DOM three separate times!).
	const maxRasterSide = 2560.0
	rw, rh := float64(w), float64(h)
	if rw > maxRasterSide || rh > maxRasterSide {
		scale := maxRasterSide / max(rw, rh)
		rw *= scale
		rh *= scale
	} else if max(rw, rh) < 1024.0 {
		scale := 1024.0 / max(rw, rh)
		rw *= scale
		rh *= scale
	}
	var bmp *ui.Bitmap
	var thumb, preview *image.NRGBA
	if raster := darkSVG.Image(max(int(math.Round(rw)), 1), max(int(math.Round(rh)), 1), color.White); raster != nil {
		bmp = ui.NewBitmap(raster)
		preview = MakePreview(raster, PreviewMaxSide)
		thumb = MakePreview(preview, 128)
	}
	return &Asset{
		Path:           path,
		Format:         FormatSVG,
		FormatLabel:    "SVG",
		FileSize:       size,
		Width:          max(int(math.Ceil(float64(w))), 1),
		Height:         max(int(math.Ceil(float64(h))), 1),
		BitDepth:       8,
		HasAlpha:       true,
		Channels:       4,
		Bitmap:         bmp,
		SVG:            darkSVG,
		svgData:        normalized,
		SVGUnsupported: svg.Unsupported(),
		Thumb:          thumb,
		Preview:        preview,
	}, nil
}

// wrapHeaderlessDIB prepends a standard 14-byte BITMAPFILEHEADER when data is a raw headerless .dib
// (starting directly with a 40/52/56/108/124-byte BITMAPINFOHEADER) so both WIC and x/image/bmp decode it cleanly.
func wrapHeaderlessDIB(data []byte) []byte {
	if len(data) < 40 || (data[0] == 'B' && data[1] == 'M') || !looksLikeHeaderlessDIB(data) {
		return data
	}
	hdrSz := binary.LittleEndian.Uint32(data[0:4])
	bpp := binary.LittleEndian.Uint16(data[14:16])
	comp := binary.LittleEndian.Uint32(data[16:20])
	clrUsed := binary.LittleEndian.Uint32(data[32:36])
	paletteBytes := uint32(0)
	if bpp <= 8 {
		colors := clrUsed
		if colors == 0 {
			colors = 1 << bpp
		}
		paletteBytes = colors * 4
	} else if hdrSz == 40 && comp == 3 { // BI_BITFIELDS masks follow 40-byte header
		paletteBytes = 12
	}
	pixOff := uint32(14) + hdrSz + paletteBytes
	if int(pixOff) > 14+len(data) {
		pixOff = uint32(14) + hdrSz
	}
	out := make([]byte, 14+len(data))
	out[0], out[1] = 'B', 'M'
	binary.LittleEndian.PutUint32(out[2:6], uint32(len(out)))
	binary.LittleEndian.PutUint32(out[10:14], pixOff)
	copy(out[14:], data)
	return out
}

const maxGIFDecompressedBytes = 256 << 20 // 256 MiB cap on gif.DecodeAll paletted frame bombs

func decodeAnimatedGIF(path string, data []byte, size int64) (*Asset, error) {
	if err := checkImageConfigBounds(data); err != nil {
		return nil, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	nFrames := countGIFFrames(data)
	if nFrames > 0 && cfg.Width > 0 && cfg.Height > 0 {
		if uint64(nFrames)*uint64(cfg.Width)*uint64(cfg.Height) > maxGIFDecompressedBytes {
			return nil, fmt.Errorf("gif: %d frames at %dx%d exceed safe memory limit (%d MB)", nFrames, cfg.Width, cfg.Height, maxGIFDecompressedBytes>>20)
		}
	}
	dec, err := ui.NewGIFDecoder(data)
	if err != nil {
		return decodeStandardBitmap(path, FormatGIF, data, size)
	}
	// ui.NewGIFDecoder calls gif.DecodeAll, retaining all paletted frames (~1 B/px each) in RAM.
	var hiddenGIFBytes int64
	if nFrames > 0 && cfg.Width > 0 && cfg.Height > 0 {
		hiddenGIFBytes = int64(nFrames) * int64(cfg.Width) * int64(cfg.Height)
	}
	var gifXF *radiance.ICCTransform
	if radiance.ColorManagementEnabled() && radiance.HasActiveDisplayICC() {
		gifXF = radiance.BuildColorTransform(nil, radiance.EffectiveDisplayICCProfile())
	}
	wrapped := wrapStreamAnimDecoderWithColor(dec, max(frameBudget(cfg), 2), nFrames, hiddenGIFBytes, parseGIFLoopCount(data), gifXF)
	var thumb, preview *image.NRGBA
	bitDepth, hasAlpha, channels := 8, true, 4
	if ins, ok := wrapped.(AnimInspector); ok && ins.FrameCount() > 0 {
		if first := ins.FrameImageAt(0); first != nil {
			rgba := orientToRGBA(first, 1)
			preview = MakePreview(rgba, PreviewMaxSide)
			thumb = MakePreview(preview, 128)
		}
	} else if tr, ok := wrapped.(*trackingAnimDecoder); ok && tr.first != nil {
		rgba := orientToRGBA(tr.first, 1)
		preview = MakePreview(rgba, PreviewMaxSide)
		thumb = MakePreview(preview, 128)
	}
	if thumb == nil {
		if first, _, err := image.Decode(bytes.NewReader(data)); err == nil {
			bitDepth, hasAlpha, channels = inspectImageChannels(first, FormatGIFAnimated)
			rgba := orientToRGBA(first, 1)
			preview = MakePreview(rgba, PreviewMaxSide)
			thumb = MakePreview(preview, 128)
		}
	}
	return &Asset{
		Path:        path,
		Format:      FormatGIFAnimated,
		FormatLabel: "GIF",
		FileSize:    size,
		Width:       cfg.Width,
		Height:      cfg.Height,
		BitDepth:    bitDepth,
		HasAlpha:    hasAlpha,
		Channels:    channels,
		AnimDecoder: wrapped,
		Thumb:       thumb,
		Preview:     preview,
	}, nil
}

func decodeAnimatedPNG(path string, data []byte, size int64) (*Asset, error) {
	if err := checkImageConfigBounds(data); err != nil {
		return nil, err
	}
	dec, err := ui.NewAPNGDecoder(data)
	if err != nil {
		return decodeStandardBitmap(path, FormatPNG, data, size)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	nFrames, apngPlays := parseAPNGActl(data)
	apngSrcProf, apngColorProf := resolveSDRSourceProfile(FormatPNG, data, nil, 0, 0)
	var apngXF *radiance.ICCTransform
	if radiance.ColorManagementEnabled() {
		apngXF = radiance.BuildColorTransform(apngSrcProf, radiance.EffectiveDisplayICCProfile())
	}
	wrapped := wrapStreamAnimDecoderWithColor(dec, max(frameBudget(cfg), 2), nFrames, 0, apngPlays, apngXF)
	var thumb, preview *image.NRGBA
	bitDepth, hasAlpha, channels := 8, true, 4
	if ins, ok := wrapped.(AnimInspector); ok && ins.FrameCount() > 0 {
		if first := ins.FrameImageAt(0); first != nil {
			rgba := orientToRGBA(first, 1)
			preview = MakePreview(rgba, PreviewMaxSide)
			thumb = MakePreview(preview, 128)
		}
	} else if tr, ok := wrapped.(*trackingAnimDecoder); ok && tr.first != nil {
		rgba := orientToRGBA(tr.first, 1)
		preview = MakePreview(rgba, PreviewMaxSide)
		thumb = MakePreview(preview, 128)
	}
	if thumb == nil {
		if first, _, err := image.Decode(bytes.NewReader(data)); err == nil {
			bitDepth, hasAlpha, channels = inspectImageChannels(first, FormatAPNG)
			rgba := orientToRGBA(first, 1)
			if apngXF != nil && !apngXF.IsNoop() {
				apngXF.TransformRGBA(rgba)
			}
			preview = MakePreview(rgba, PreviewMaxSide)
			thumb = MakePreview(preview, 128)
		}
	}
	return &Asset{
		Path:         path,
		Format:       FormatAPNG,
		FormatLabel:  "APNG",
		FileSize:     size,
		Width:        cfg.Width,
		Height:       cfg.Height,
		BitDepth:     bitDepth,
		HasAlpha:     hasAlpha,
		Channels:     channels,
		ColorProfile: apngColorProf,
		AnimDecoder:  wrapped,
		Thumb:        thumb,
		Preview:      preview,
	}, nil
}

// AssetFromImage wraps any decoded image.Image into an Asset with a zero-copy GPU bitmap and thumbnail.
func AssetFromImage(path string, format Format, label string, size int64, img image.Image) *Asset {
	return buildAssetFromImage(path, format, label, size, img, false, false, nil, nil, 0, 0)
}

// assetFromImageColorManaged applies ICC / SDR CICP / active monitor color management BEFORE
// attachTiledDisplayRGBA and BEFORE building mipmaps, Preview, and Thumb so oversized fullRaster
// zoom tiles maintain exact ICC parity and mipmaps/previews are never built twice.
func assetFromImageColorManaged(path string, format Format, label string, size int64, img image.Image, rawData, explicitICC []byte, cicpPrimaries, cicpTransfer uint16) *Asset {
	return buildAssetFromImage(path, format, label, size, img, true, false, rawData, explicitICC, cicpPrimaries, cicpTransfer)
}

// assetFromOwnedImageColorManaged is identical to assetFromImageColorManaged except callers transfer
// ownership of img so an *image.NRGBA can be premultiplied in-place and wrapped zero-copy as *image.RGBA.
func assetFromOwnedImageColorManaged(path string, format Format, label string, size int64, img image.Image, rawData, explicitICC []byte, cicpPrimaries, cicpTransfer uint16) *Asset {
	return buildAssetFromImage(path, format, label, size, img, true, true, rawData, explicitICC, cicpPrimaries, cicpTransfer)
}

func assetFromCICPColorManaged(path string, format Format, label string, size int64, img image.Image, rawData, explicitICC []byte, primaries, transfer uint16) *Asset {
	if transfer == 16 || transfer == 18 {
		return AssetFromCICP(path, format, label, size, img, primaries, transfer)
	}
	return assetFromOwnedImageColorManaged(path, format, label, size, img, rawData, explicitICC, primaries, transfer)
}

func premulOwnedNRGBAToRGBA(n *image.NRGBA) *image.RGBA {
	w, h := n.Rect.Dx(), n.Rect.Dy()
	if h > 0 && w > 0 {
		runRowsRange(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := n.Pix[y*n.Stride : y*n.Stride+w*4]
				for i := 0; i < len(row); i += 4 {
					a := row[i+3]
					if a == 255 {
						continue
					}
					if a == 0 {
						row[i+0], row[i+1], row[i+2] = 0, 0, 0
						continue
					}
					a32 := uint32(a)
					row[i+0] = uint8((uint32(row[i+0])*a32 + 127) / 255)
					row[i+1] = uint8((uint32(row[i+1])*a32 + 127) / 255)
					row[i+2] = uint8((uint32(row[i+2])*a32 + 127) / 255)
				}
			}
		})
	}
	return &image.RGBA{Pix: n.Pix, Stride: n.Stride, Rect: n.Rect}
}

func applyRGBAColorManagement(rgba *image.RGBA, rawData, explicitICC []byte, cicpPrimaries, cicpTransfer uint16) (colorProf string, changed bool) {
	if rgba == nil {
		return "", false
	}
	iccBytes := explicitICC
	if len(iccBytes) == 0 && len(rawData) > 0 {
		iccBytes = radiance.ExtractICC(rawData)
	}
	if len(iccBytes) > 0 {
		return radiance.ApplyICCBytesChecked(rgba, iccBytes)
	}
	if (cicpPrimaries == 12 || cicpPrimaries == 9) && cicpTransfer != 16 && cicpTransfer != 18 {
		return radiance.ApplySDRCICP(rgba, cicpPrimaries, cicpTransfer)
	}
	if len(rawData) > 0 {
		if fb := radiance.FallbackProfileFromRawData(rawData); fb != nil {
			xf := radiance.BuildColorTransform(fb, radiance.EffectiveDisplayICCProfile())
			if !xf.IsNoop() {
				xf.TransformRGBA(rgba)
				return fb.Description, true
			}
			return fb.Description, false
		}
	}
	if radiance.HasActiveDisplayICC() {
		return radiance.ApplyICCBytesChecked(rgba, nil)
	}
	return "", false
}

func is16BitSDRImage(img image.Image) bool {
	if img == nil {
		return false
	}
	if _, isLin := img.(*radiance.Image); isLin {
		return false
	}
	switch img.(type) {
	case *image.NRGBA64, *image.RGBA64, *image.Gray16:
		return true
	}
	return false
}

func resolveSDRSourceProfile(format Format, rawData, explicitICC []byte, cicpPrimaries, cicpTransfer uint16) (*radiance.ICCProfile, string) {
	iccBytes := explicitICC
	if len(iccBytes) == 0 && len(rawData) > 0 {
		iccBytes = radiance.ExtractICC(rawData)
	}
	if len(iccBytes) >= 132 {
		if p, ok := radiance.ParseICC(iccBytes); ok && p.ColorSpace != "CMYK" {
			return p, p.Description
		}
	}
	if (cicpPrimaries == 12 || cicpPrimaries == 9) && cicpTransfer != 16 && cicpTransfer != 18 {
		if p, name := radiance.SyntheticCICPProfile(cicpPrimaries); p != nil {
			return p, name
		}
	}
	if format == FormatPNG && len(rawData) > 0 {
		if prim, tr := radiance.PNGColor(rawData); (prim == 12 || prim == 9) && tr != 16 && tr != 18 {
			if p, name := radiance.SyntheticCICPProfile(prim); p != nil {
				return p, name
			}
		}
	}
	if len(rawData) > 0 {
		if fb := radiance.FallbackProfileFromRawData(rawData); fb != nil {
			return fb, fb.Description
		}
	}
	return nil, ""
}

func convert16BitSDRForDisplay(src image.Image, format Format, rawData, explicitICC []byte, cicpPrimaries, cicpTransfer uint16, orient int) (*image.RGBA, string) {
	srcProf, colorProf := resolveSDRSourceProfile(format, rawData, explicitICC, cicpPrimaries, cicpTransfer)
	rgba := radiance.Convert16BitToDisplayRGBA(src, srcProf, radiance.EffectiveDisplayICCProfile())
	if orient > 1 {
		rgba = orientToRGBA(rgba, orient)
	}
	return rgba, colorProf
}

func buildAssetFromImage(path string, format Format, label string, size int64, img image.Image, manageColor, ownsImg bool, rawData, explicitICC []byte, cicpPrimaries, cicpTransfer uint16) *Asset {
	wide, _ := img.(*radiance.Image)
	bitDepth, hasAlpha, channels := inspectImageChannels(img, format)

	// Fast GPU16 path for linear float HDR sources (OpenEXR / 32-bit float PSD):
	// skip allocating full-resolution 8-bit SDR L0 + 8-bit mip pyramid (saves 64-120+ MiB per EXR),
	// mirroring AssetFromCICP while keeping a lightweight <=512px tone-mapped preview for UI/fallback.
	if wide != nil && wide.W > 0 && wide.H > 0 && hasNativeGPU16(ui.NewBitmap(gpu16StubRGBA(1, 1))) {
		origW, origH := wide.W, wide.H
		w, h, oversized := gpuSafeDims(origW, origH)
		preview := radiance.ToSDRPreview(wide, PreviewMaxSide)
		previewRGBA := orientToRGBA(preview, 1)
		bmp := ui.NewBitmap(previewRGBA)
		asset := &Asset{
			Path:        path,
			Format:      format,
			FormatLabel: label,
			FileSize:    size,
			Width:       w,
			Height:      h,
			OrigWidth:   origW,
			OrigHeight:  origH,
			Oversized:   oversized,
			BitDepth:    bitDepth,
			HasAlpha:    hasAlpha,
			Channels:    channels,
			Bitmap:      bmp,
			Preview:     preview,
			Thumb:       MakePreview(preview, 128),
			Linear:      wide,
			wideSource:  img,
		}
		if oversized {
			asset.Warnings = append(asset.Warnings, fmt.Sprintf("GPU %dx%d", w, h))
		}
		asset.PrepareFloatBitmaps()
		return asset
	}

	var rgba *image.RGBA
	var colorProf string
	if manageColor && wide == nil && is16BitSDRImage(img) {
		rgba, colorProf = convert16BitSDRForDisplay(img, format, rawData, explicitICC, cicpPrimaries, cicpTransfer, 1)
	} else {
		if ownsImg && wide == nil {
			if n, ok := img.(*image.NRGBA); ok && n.Rect.Min == (image.Point{}) && n.Stride == 4*n.Rect.Dx() {
				rgba = premulOwnedNRGBAToRGBA(n)
			}
		}
		if rgba == nil {
			rgba = orientToRGBA(img, 1)
		}
		if manageColor && wide == nil {
			colorProf, _ = applyRGBAColorManagement(rgba, rawData, explicitICC, cicpPrimaries, cicpTransfer)
		}
	}
	origW, origH := rgba.Rect.Dx(), rgba.Rect.Dy()
	overview, fullRaster, w, h, oversized := attachTiledDisplayRGBA(rgba, origW, origH)
	bmp := ui.NewBitmap(overview)
	asset := &Asset{
		Path:         path,
		Format:       format,
		FormatLabel:  label,
		FileSize:     size,
		Width:        w,
		Height:       h,
		OrigWidth:    origW,
		OrigHeight:   origH,
		Oversized:    oversized,
		BitDepth:     bitDepth,
		HasAlpha:     hasAlpha,
		Channels:     channels,
		ColorProfile: colorProf,
		Bitmap:       bmp,
		base:         overview,
		fullRaster:   fullRaster,
		Linear:       wide,
	}
	if oversized && fullRaster == nil {
		bw, bh := bmp.Size()
		asset.Warnings = append(asset.Warnings, fmt.Sprintf("GPU %dx%d", bw, bh))
	}
	previewSrc := asset.PrepareDisplayLevels()
	asset.Preview = MakePreview(previewSrc, PreviewMaxSide)
	asset.Thumb = MakePreview(asset.Preview, 128)
	if wide != nil || cicpTransfer == 16 || cicpTransfer == 18 {
		asset.wideSource = img
	}
	// Pre-pack fit-view FP16 levels on background worker so UI thread never stalls on EXR open.
	if wide != nil && hasNativeGPU16(bmp) {
		asset.PrepareFloatBitmaps()
	}
	return asset
}

// applyRGBAImageColorWithICC applies embedded ICC, or PNG SDR CICP wide gamut (Display P3 / BT.2020),
// or untagged sRGB -> active monitor ICC without ever double-transforming pixels.
func applyRGBAImageColorWithICC(rgba *image.RGBA, format Format, data, icc []byte) string {
	if len(icc) > 0 {
		return radiance.ApplyICCBytes(rgba, icc)
	}
	if format == FormatPNG {
		if prim, tr := radiance.PNGColor(data); (prim == 12 || prim == 9) && tr != 16 && tr != 18 {
			if name, _ := radiance.ApplySDRCICP(rgba, prim, tr); name != "" {
				return name
			}
		}
	}
	if len(data) > 0 && (format == FormatPNG || format == FormatJPEG) {
		if fb := radiance.FallbackProfileFromRawData(data); fb != nil {
			if radiance.ColorManagementEnabled() {
				xf := radiance.BuildColorTransform(fb, radiance.EffectiveDisplayICCProfile())
				if !xf.IsNoop() {
					xf.TransformRGBA(rgba)
				}
			}
			return fb.Description
		}
	}
	return radiance.ApplyICCBytes(rgba, nil)
}

// AssetFromCICP wraps a PQ (transfer=16) or HLG (transfer=18) image without CPU float32 planes:
// GPU shader decodes PQ/HLG directly from the integer texture; SDR fallback uses fast LUTs.
func AssetFromCICP(path string, format Format, label string, size int64, img image.Image, primaries, transfer uint16) *Asset {
	if transfer != 16 && transfer != 18 {
		return AssetFromImage(path, format, label, size, img)
	}
	bitDepth, hasAlpha, channels := inspectImageChannels(img, format)
	rgba := radiance.CICPToSDRRGBA(img, primaries, transfer)
	origW, origH := rgba.Rect.Dx(), rgba.Rect.Dy()
	rgba, oversized := clampDisplayTextureRGBA(rgba)
	bmp := ui.NewBitmap(rgba)
	w, h := bmp.Size()
	asset := &Asset{
		Path:          path,
		Format:        format,
		FormatLabel:   label,
		FileSize:      size,
		Width:         w,
		Height:        h,
		OrigWidth:     origW,
		OrigHeight:    origH,
		Oversized:     oversized,
		BitDepth:      bitDepth,
		HasAlpha:      hasAlpha,
		Channels:      channels,
		Bitmap:        bmp,
		base:          rgba,
		CICPPrimaries: primaries,
		CICPTransfer:  transfer,
		wideSource:    img,
	}
	if oversized {
		asset.Warnings = append(asset.Warnings, fmt.Sprintf("GPU %dx%d", w, h))
	}
	if hasNativeGPU16(bmp) && bitDepth > 8 {
		// On GPU16 backends D3D11 renders directly from 16-bit RGBA16_UNORM levels;
		// pre-pack crisp cascading 16-bit mip levels and build Preview directly via MakePreview's
		// fast k<=4 sampler without wasting CPU work building an unused 8-bit SDR mip pyramid.
		asset.Preview = MakePreview(rgba, PreviewMaxSide)
		asset.Thumb = MakePreview(asset.Preview, 128)
		asset.PrepareCICPBitmaps()
	} else {
		previewSrc := asset.PrepareDisplayLevels()
		asset.Preview = MakePreview(previewSrc, PreviewMaxSide)
		asset.Thumb = MakePreview(asset.Preview, 128)
	}
	return asset
}

func inspectImageChannels(src image.Image, format Format) (bitDepth int, hasAlpha bool, channels int) {
	bitDepth = 8
	channels = 3
	if wide, ok := src.(*radiance.Image); ok {
		return wide.Depth, wide.A != nil, 3 + btoi(wide.A != nil)
	}
	if src == nil {
		return bitDepth, false, channels
	}
	switch src.ColorModel() {
	case color.RGBA64Model, color.NRGBA64Model:
		if bitDepth < 16 {
			bitDepth = 16
		}
	case color.Gray16Model:
		if bitDepth < 16 {
			bitDepth = 16
		}
		channels = 1
	case color.GrayModel:
		channels = 1
	}
	if format == FormatJPEG || format == FormatBMP || format == FormatRAW {
		return bitDepth, false, channels
	}
	if op, ok := src.(interface{ Opaque() bool }); ok {
		b := src.Bounds()
		if b.Dx() > 0 && b.Dy() > 0 {
			switch s := src.(type) {
			case *image.RGBA:
				hasAlpha = !isOpaque8BitAlpha(s.Pix[s.PixOffset(b.Min.X, b.Min.Y):], s.Stride, b.Dx(), b.Dy())
			case *image.NRGBA:
				hasAlpha = !isOpaque8BitAlpha(s.Pix[s.PixOffset(b.Min.X, b.Min.Y):], s.Stride, b.Dx(), b.Dy())
			default:
				if b.Dx()*b.Dy() > 512*512 && sampleAlphaGrid(src, b) {
					hasAlpha = true
				} else {
					hasAlpha = !op.Opaque()
				}
			}
		}
	} else if format == FormatPNG || format == FormatAPNG || format == FormatWebP || format == FormatGIF || format == FormatGIFAnimated || format == FormatICO || format == FormatSVG {
		hasAlpha = sampleAlphaGrid(src, src.Bounds())
	}
	if hasAlpha && channels == 3 {
		channels = 4
	}
	return bitDepth, hasAlpha, channels
}

// isOpaque8BitAlpha checks whether all w*h pixels in an 8-bit RGBA/NRGBA buffer have alpha == 255.
// Caller must pass pix starting at the top-left pixel (PixOffset(Rect.Min.X, Rect.Min.Y)).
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
	if w*h < 262144 {
		rowBytes := w * 4
		for y := range h {
			if !checkRow(pix[y*stride : y*stride+rowBytes]) {
				return false
			}
		}
		return true
	}
	var notOpaque atomic.Bool
	rowBytes := w * 4
	runRowsRange(h, func(y0, y1 int) {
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

func sampleAlphaGrid(src image.Image, b image.Rectangle) bool {
	stepX := max(b.Dx()/64, 1)
	stepY := max(b.Dy()/64, 1)
	switch s := src.(type) {
	case *image.NRGBA:
		for y := b.Min.Y; y < b.Max.Y; y += stepY {
			row := s.Pix[(y-s.Rect.Min.Y)*s.Stride:]
			for x := b.Min.X; x < b.Max.X; x += stepX {
				if row[(x-s.Rect.Min.X)*4+3] < 0xFF {
					return true
				}
			}
		}
		return false
	case *image.RGBA:
		for y := b.Min.Y; y < b.Max.Y; y += stepY {
			row := s.Pix[(y-s.Rect.Min.Y)*s.Stride:]
			for x := b.Min.X; x < b.Max.X; x += stepX {
				if row[(x-s.Rect.Min.X)*4+3] < 0xFF {
					return true
				}
			}
		}
		return false
	default:
		for y := b.Min.Y; y < b.Max.Y; y += stepY {
			for x := b.Min.X; x < b.Max.X; x += stepX {
				if _, _, _, a := src.At(x, y).RGBA(); a < 0xFFFF {
					return true
				}
			}
		}
		return false
	}
}

func isRAWCandidateExt(path string) bool {
	if len(path) < 4 {
		return false
	}
	for i := len(path) - 1; i >= 0 && i >= len(path)-6; i-- {
		if path[i] == '.' {
			ext := path[i:]
			switch ext {
			case ".cr2", ".CR2", ".cr3", ".CR3", ".nef", ".NEF", ".arw", ".ARW",
				".dng", ".DNG", ".raf", ".RAF", ".orf", ".ORF", ".rw2", ".RW2", ".pef", ".PEF":
				return true
			}
			return false
		}
	}
	return false
}

// MakeThumbnail creates a compact <= maxSide NRGBA thumbnail using area/box sampling.
func MakeThumbnail(src image.Image, maxSide int) *image.NRGBA {
	return MakePreview(src, maxSide)
}

func btoi(v bool) int {
	if v {
		return 1
	}
	return 0
}

func hasEmbeddedCMYKICC(data []byte) bool {
	return radiance.ColorManagementEnabled() && isCMYKICC(radiance.ExtractICC(data))
}

func isCMYKICC(icc []byte) bool {
	return len(icc) >= 40 && string(icc[16:20]) == "CMYK"
}
