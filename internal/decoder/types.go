package decoder

import (
	"image"
	"sync/atomic"

	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
)

// Format identifies a sniffed image container/codec.
type Format string

const (
	FormatUnknown     Format = "unknown"
	FormatPNG         Format = "PNG"
	FormatAPNG        Format = "APNG"
	FormatJPEG        Format = "JPEG"
	FormatGIF         Format = "GIF"
	FormatGIFAnimated Format = "GIF (Anim)"
	FormatWebP        Format = "WebP"
	FormatBMP         Format = "BMP"
	FormatTIFF        Format = "TIFF"
	FormatSVG         Format = "SVG"
	FormatAVIF        Format = "AVIF"
	FormatHEIC        Format = "HEIC"
	FormatJXL         Format = "JPEG XL"
	FormatEXR         Format = "OpenEXR"
	FormatDDS         Format = "DDS"
	FormatTGA         Format = "TGA"
	FormatICO         Format = "ICO"
	FormatQOI         Format = "QOI"
	FormatKRA         Format = "Krita"
	FormatJXR         Format = "JPEG XR"
	FormatRAW         Format = "RAW"
)

// GainMapSpec holds ISO 21496-1 gain map metadata and GPU texture for live HDR reconstruction.
type GainMapSpec struct {
	Image         image.Image
	Bitmap        *ui.Bitmap
	Headroom      float32 // AlternateHDRHeadroom in log2 stops above SDR white
	Min           [3]float32
	Max           [3]float32
	GammaInv      [3]float32
	BaseOffset    [3]float32
	AltOffset     [3]float32
	BasePrimaries uint16
	MathPrimaries uint16
}

// Asset holds a decoded image ready for GPU presentation in aicsiy.
type Asset struct {
	Path        string
	Format      Format
	FormatLabel string
	FileSize    int64
	Width       int
	Height      int
	BitDepth    int  // Bits per channel (8, 16, or 32)
	HasAlpha    bool // True when image contains transparency / alpha channel
	Channels    int  // Channel count (3=RGB, 4=RGBA)

	// Exactly one primary visual representation is populated:
	Bitmap      *ui.Bitmap      // Static raster image (GPU uploaded on first draw)
	SVG         *ui.SVG         // Vector SVG (atlas-cached by MyGo)
	AnimDecoder ui.VideoDecoder // Animated decoder (GIF/APNG/JXL/etc.); turned into Player on main thread
	Player      *ui.VideoPlayer // Lazily initialized on main UI thread from AnimDecoder

	// Optional metadata / diagnostics
	SVGUnsupported []string
	Warnings       []string
	PreviewOnly    bool // True when decoded from embedded RAW JPEG preview

	// Small downsampled thumbnail (<=128px) retained for fast Oklab palette extraction,
	// live histograms, filmstrip, and live mosaic preview without keeping multi-MB buffers alive.
	Thumb       *image.NRGBA
	ThumbBitmap *ui.Bitmap

	// Antialiased <=512px overview (MakePreview) for the crisp corner zoom minimap.
	Preview       *image.NRGBA
	PreviewBitmap *ui.Bitmap

	// HDR & high-depth presentation metadata (evaluated in GPU shader without CPU float planes):
	CICPPrimaries uint16          // 1=BT.709/sRGB, 9=BT.2020, 12=Display P3
	CICPTransfer  uint16          // 16=SMPTE ST 2084 (PQ), 18=ARIB STD-B67 (HLG)
	GainMap       *GainMapSpec    // Non-nil for Gain-Map HDR AVIF
	Linear        *radiance.Image // Non-nil for linear float sources (OpenEXR)

	wideSource     image.Image
	floatLevels    map[int]*ui.Bitmap
	rawCICP        *Asset
	GradeProxy     *Asset // PQ-encoded GPU input for interactive SDR proofing of linear EXR edits.
	base           *image.RGBA
	levels         []*image.RGBA
	levelBitmaps   []*ui.Bitmap
	svgData        []byte
	svgTiles       map[[3]int]*ui.Bitmap
	tileOrder      [][3]int
	svgLevel       *ui.Bitmap
	svgLevelSide   int
	pixelsReleased atomic.Bool
}

// IsHDR reports whether this asset carries scene-linear, PQ/HLG, or Gain-Map HDR dynamic range.
func (a *Asset) IsHDR() bool {
	return a != nil && (a.Linear != nil || a.CICPTransfer == 16 || a.CICPTransfer == 18 || a.GainMap != nil)
}

// EnsureGainMapBitmap lazily uploads GainMap.Image into a reusable GPU Bitmap.
func (a *Asset) EnsureGainMapBitmap() *ui.Bitmap {
	if a == nil || a.GainMap == nil {
		return nil
	}
	if a.GainMap.Bitmap != nil {
		return a.GainMap.Bitmap
	}
	if a.GainMap.Image != nil {
		a.GainMap.Bitmap = ui.NewBitmap(a.GainMap.Image)
		return a.GainMap.Bitmap
	}
	return nil
}

// EnsurePreviewBitmap lazily uploads Preview into a reusable GPU Bitmap on the main UI thread,
// falling back to the small thumbnail when no preview exists.
func (a *Asset) EnsurePreviewBitmap() *ui.Bitmap {
	if a == nil {
		return nil
	}
	if a.PreviewBitmap != nil {
		return a.PreviewBitmap
	}
	if a.Preview != nil {
		a.PreviewBitmap = ui.NewBitmap(a.Preview)
		return a.PreviewBitmap
	}
	return a.EnsureThumbBitmap()
}

// EnsureThumbBitmap lazily uploads Thumb into a reusable GPU Bitmap on the main UI thread.
func (a *Asset) EnsureThumbBitmap() *ui.Bitmap {
	if a == nil {
		return nil
	}
	if a.ThumbBitmap != nil {
		return a.ThumbBitmap
	}
	if a.Thumb != nil {
		a.ThumbBitmap = ui.NewBitmap(a.Thumb)
		return a.ThumbBitmap
	}
	return a.Bitmap
}

// EnsurePlayer creates the ui.VideoPlayer on the main UI thread if this asset is animated.
func (a *Asset) EnsurePlayer() *ui.VideoPlayer {
	if a == nil {
		return nil
	}
	if a.Player != nil {
		return a.Player
	}
	if a.AnimDecoder == nil {
		return nil
	}
	p, err := ui.NewVideoPlayer(a.AnimDecoder)
	if err != nil {
		a.AnimDecoder = nil
		return nil
	}
	p.SetLoop(true).SetMuted(true)
	a.Player = p
	return p
}

// MarkDisplayed releases redundant CPU pixel copies once the bitmap has uploaded to GPU.
// Must be called on the main UI thread after at least one rendered frame.
func (a *Asset) MarkDisplayed() {
	if a == nil || a.Bitmap == nil {
		return
	}
	if a.pixelsReleased.CompareAndSwap(false, true) {
		// Bitmaps wrapped around a.base share its RGBA backing slice without copying; calling
		// ReleasePixels on them while a.base is still alive promotes the weak reference into a
		// permanent closure and forces a Restore() copy on zoom-in without freeing any RAM.
		// Only release bitmaps backed by compressed data or separate GPU16 staging buffers.
		if a.base == nil {
			a.Bitmap.ReleasePixels()
		}
		if b0 := a.floatLevels[0]; b0 != nil {
			b0.ReleasePixels()
		}
	}
}

// Close releases active resources (such as an animated VideoPlayer) on eviction.
// Must be called on the main UI thread if Player != nil.
func (a *Asset) Close() {
	if a == nil {
		return
	}
	if a.Player != nil {
		a.Player.Close()
		a.Player = nil
	}
}
