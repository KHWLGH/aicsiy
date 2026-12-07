package decoder

import (
	"image"
	"sync"
	"sync/atomic"
	"time"

	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
)

// Format identifies a sniffed image container/codec.
type Format string

const (
	FormatUnknown      Format = "unknown"
	FormatPNG          Format = "PNG"
	FormatAPNG         Format = "APNG"
	FormatJPEG         Format = "JPEG"
	FormatGIF          Format = "GIF"
	FormatGIFAnimated  Format = "GIF (Anim)"
	FormatWebP         Format = "WebP"
	FormatWebPAnimated Format = "WebP (Anim)"
	FormatBMP          Format = "BMP"
	FormatTIFF         Format = "TIFF"
	FormatSVG          Format = "SVG"
	FormatAVIF         Format = "AVIF"
	FormatHEIC         Format = "HEIC"
	FormatJXL          Format = "JPEG XL"
	FormatEXR          Format = "OpenEXR"
	FormatPSD          Format = "PSD"
	FormatDDS          Format = "DDS"
	FormatTGA          Format = "TGA"
	FormatICO          Format = "ICO"
	FormatQOI          Format = "QOI"
	FormatKRA          Format = "Krita"
	FormatJXR          Format = "JPEG XR"
	FormatRAW          Format = "RAW"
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
	ColorProfile   string // Embedded ICC profile description (e.g. "Display P3", "Adobe RGB (1998)")
	SVGUnsupported []string
	Warnings       []string
	PreviewOnly    bool // True when decoded from embedded RAW JPEG preview

	// Multi-page / multi-frame static container support (multi-page TIFF, multi-size ICO)
	PageIndex int
	PageCount int
	PageDatas [][]byte // Optional per-page payloads or lazy page decoder hook
	loadPage  func(page int) (*Asset, error)

	// True source dimensions when Oversized display downsampling is active (DisplayW/H <= GPU cap)
	OrigWidth  int
	OrigHeight int
	Oversized  bool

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
	svgTileMu      sync.Mutex
	svgTiles       map[[3]int]*ui.Bitmap
	svgTilePending map[[3]int]bool
	svgTileClosed  atomic.Bool
	tileOrder      [][3]int
	svgLevel       *ui.Bitmap
	svgLevelSide   int
	fullRaster     *image.RGBA          // Full-resolution pixel buffer for tall/wide oversized images (>12288px, <=64MP)
	rasterTiles    map[[2]int]*ui.Bitmap // Bounded LRU cache of 1024x1024 GPU tiles sliced from fullRaster on demand
	rasterOrder    [][2]int
	animSnapIdx    int
	animSnapBmp    *ui.Bitmap
	pixelsReleased atomic.Bool
}

// SourceDimensions returns the original full-resolution pixel dimensions (even if GPU display was safely capped).
func (a *Asset) SourceDimensions() (int, int) {
	if a == nil {
		return 0, 0
	}
	if a.OrigWidth > 0 && a.OrigHeight > 0 {
		return a.OrigWidth, a.OrigHeight
	}
	return a.Width, a.Height
}

// AnimInfo returns the frame-level AnimInspector if supported by this asset's animated decoder.
func (a *Asset) AnimInfo() AnimInspector {
	if a == nil || a.AnimDecoder == nil {
		return nil
	}
	ins, _ := a.AnimDecoder.(AnimInspector)
	return ins
}

// CurrentAnimFrame returns the image.Image of the active frame at playback timestamp pos.
func (a *Asset) CurrentAnimFrame(pos time.Duration) image.Image {
	if a == nil || a.AnimDecoder == nil {
		return nil
	}
	if ins, ok := a.AnimDecoder.(AnimInspector); ok {
		return ins.FrameImageAt(ins.FrameIndexAt(pos))
	}
	if tr, ok := a.AnimDecoder.(*trackingAnimDecoder); ok {
		return tr.CurrentSnapshot()
	}
	return a.Preview
}

// EnsureAnimStaticBitmap returns a GPU Bitmap of the current animated frame so Quick Edit /
// Annotate shaders render live on paused animated GIF/APNG/WebP/AVIF/JXL frames.
func (a *Asset) EnsureAnimStaticBitmap(pos time.Duration) *ui.Bitmap {
	if a == nil {
		return nil
	}
	if a.AnimDecoder == nil {
		return a.Bitmap
	}
	idx := -1
	if ins, ok := a.AnimDecoder.(AnimInspector); ok {
		idx = ins.FrameIndexAt(pos)
		if a.animSnapBmp != nil && a.animSnapIdx == idx {
			return a.animSnapBmp
		}
		if fr := ins.FrameImageAt(idx); fr != nil {
			a.animSnapBmp = ui.NewBitmap(orientToRGBA(fr, 1))
			a.animSnapIdx = idx
			return a.animSnapBmp
		}
	}
	if a.animSnapBmp != nil {
		return a.animSnapBmp
	}
	if fr := a.CurrentAnimFrame(pos); fr != nil {
		a.animSnapBmp = ui.NewBitmap(orientToRGBA(fr, 1))
		a.animSnapIdx = idx
		return a.animSnapBmp
	}
	return a.EnsurePreviewBitmap()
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
	p.SetMuted(true)
	if lc, ok := a.AnimDecoder.(interface{ LoopCount() int }); ok && lc.LoopCount() == 1 {
		p.SetLoop(false)
	} else {
		p.SetLoop(true)
	}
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

// EstimatedBytes returns a conservative estimate of CPU/GPU pixel bytes retained by this Asset
// so RingCache can enforce a deterministic memory budget under GOMEMLIMIT.
func (a *Asset) EstimatedBytes() int64 {
	if a == nil {
		return 0
	}
	var total int64
	if a.base != nil {
		total += int64(len(a.base.Pix))
	} else if a.Bitmap != nil {
		bw, bh := a.Bitmap.Size()
		if bw > 0 && bh > 0 {
			total += int64(bw) * int64(bh) * 4
		}
	}
	for _, lvl := range a.levels {
		if lvl != nil {
			total += int64(len(lvl.Pix))
		}
	}
	if a.fullRaster != nil {
		total += int64(len(a.fullRaster.Pix))
	}
	if a.Linear != nil {
		total += int64(a.Linear.W) * int64(a.Linear.H) * 16
	}
	if a.wideSource != nil {
		b := a.wideSource.Bounds()
		total += int64(b.Dx()) * int64(b.Dy()) * 8
	}
	if a.Thumb != nil {
		total += int64(len(a.Thumb.Pix))
	}
	if a.Preview != nil {
		total += int64(len(a.Preview.Pix))
	}
	if a.GainMap != nil && a.GainMap.Image != nil {
		b := a.GainMap.Image.Bounds()
		total += int64(b.Dx()) * int64(b.Dy()) * 4
	}
	total += int64(len(a.svgData))
	for _, pd := range a.PageDatas {
		total += int64(len(pd))
	}
	if a.AnimDecoder != nil && total == 0 && a.Width > 0 && a.Height > 0 {
		frames := 4
		if ins := a.AnimInfo(); ins != nil && ins.FrameCount() > 0 {
			frames = min(ins.FrameCount(), 64)
		}
		total += int64(a.Width) * int64(a.Height) * 4 * int64(frames)
	}
	if total == 0 && a.Width > 0 && a.Height > 0 {
		total = int64(a.Width) * int64(a.Height) * 4
	}
	return total
}

// Close releases active resources (such as an animated VideoPlayer, pixel pyramids, and oversized tile buffers) on eviction.
// Must be called on the main UI thread if Player != nil.
func (a *Asset) Close() {
	if a == nil {
		return
	}
	if a.Player != nil {
		a.Player.Close()
		a.Player = nil
	}
	if a.Bitmap != nil {
		a.Bitmap.ReleasePixels()
	}
	a.base = nil
	a.levels = nil
	a.levelBitmaps = nil
	a.wideSource = nil
	a.Linear = nil
	a.floatLevels = nil
	a.rawCICP = nil
	a.GradeProxy = nil
	a.GainMap = nil
	a.svgTileClosed.Store(true)
	a.svgTileMu.Lock()
	a.svgTiles = nil
	a.svgTilePending = nil
	a.tileOrder = nil
	a.svgTileMu.Unlock()
	a.svgData = nil
	a.svgLevel = nil
	a.fullRaster = nil
	a.rasterTiles = nil
	a.rasterOrder = nil
	a.loadPage = nil
	a.PageDatas = nil
	a.animSnapBmp = nil
}
