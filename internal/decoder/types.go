package decoder

import (
	"image"
	"os"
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

// GainMapSpec holds ISO 21496-1 / UltraHDR / Apple HDR gain map metadata and GPU texture for live HDR reconstruction.
type GainMapSpec struct {
	Image         image.Image
	Bitmap        *ui.Bitmap
	Min           [3]float32
	Max           [3]float32
	GammaInv      [3]float32
	BaseOffset    [3]float32
	AltOffset     [3]float32
	BasePrimaries uint16
	MathPrimaries uint16
	BaseHeadroom  float32 // log2(base HDR headroom); 0 for SDR base, >0 for HDR base
	AltHeadroom   float32 // log2(alternate HDR headroom); >0 for HDR alternate, 0 for SDR alternate
	BaseIsHDR     bool    // True when BaseHeadroom > AltHeadroom (HDR base + SDR alternate)
}

// Asset holds a decoded image ready for GPU presentation in aicsiy.
type Asset struct {
	Path           string
	Format         Format
	FormatLabel    string
	FileSize       int64
	SourceInfo     os.FileInfo // Handle-based identity for local files, nil for archive entries.
	SourceModified time.Time
	Width          int
	Height         int
	BitDepth       int  // Bits per channel (8, 16, or 32)
	HasAlpha       bool // True when image contains transparency / alpha channel
	Channels       int  // Channel count (3=RGB, 4=RGBA)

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
	PageIndex    int
	PageCount    int
	PageDatas    [][]byte // Optional per-page payloads or lazy page decoder hook
	loadPage     func(page int) (*Asset, error)
	pageRawBytes int64 // Retained backing container bytes closed over by loadPage (e.g. multi-page TIFF/ICO)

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

	mu             sync.RWMutex
	wideSource     image.Image
	floatLevels    map[int]*ui.Bitmap
	cicpTailBuf    []byte
	cicpTailW      int
	cicpTailH      int
	cicpTailLevel  int
	floatTailR     []float32
	floatTailG     []float32
	floatTailB     []float32
	floatTailA     []float32
	floatTailW     int
	floatTailH     int
	floatTailLevel int
	rawCICP        *Asset
	GradeProxy     *Asset // PQ-encoded GPU input for interactive SDR proofing of linear EXR edits.
	base           *image.RGBA
	levels         []*image.RGBA
	levelBitmaps   []*ui.Bitmap
	svgData        []byte
	svgTileMu      sync.Mutex
	svgTiles       map[[3]int]*ui.Bitmap
	svgTilePending map[[3]int]bool
	svgTileEvicted []*ui.Bitmap
	svgTileClosed  atomic.Bool
	tileOrder      [][3]int
	svgLevel       *ui.Bitmap
	svgLevelSide   int
	fullRaster     *image.RGBA           // Full-resolution pixel buffer for tall/wide oversized images (>12288px, <=64MP)
	rasterTiles    map[[2]int]*ui.Bitmap // Bounded LRU cache of 1024x1024 GPU tiles sliced from fullRaster on demand
	rasterOrder    [][2]int
	animSnapIdx    int
	animSnapBmp    *ui.Bitmap
	fitProxy       atomic.Bool
	pixelsReleased atomic.Bool
	closed         atomic.Bool
}

type disposableBitmap interface {
	Dispose()
}

type dropOnUploadBitmap interface {
	DropOnUpload()
}

// dropOnUploadMinPixels preserves tiny test/icon bitmaps (such as 24x24 HDR readback
// fixtures reused across multiple D3D11 test renderers) while freeing all real photo mips.
const dropOnUploadMinPixels = 256 * 256

var (
	testOnDispose      func(*ui.Bitmap)
	testOnDropOnUpload func(*ui.Bitmap)
)

func disposeBitmap(b *ui.Bitmap) {
	if b == nil {
		return
	}
	if fn := testOnDispose; fn != nil {
		fn(b)
	}
	if d, ok := any(b).(disposableBitmap); ok {
		d.Dispose()
	}
}

func armDropOnUpload(b *ui.Bitmap) {
	if b == nil {
		return
	}
	if bw, bh := b.Size(); bw*bh <= dropOnUploadMinPixels {
		return
	}
	if fn := testOnDropOnUpload; fn != nil {
		fn(b)
	}
	if d, ok := any(b).(dropOnUploadBitmap); ok {
		d.DropOnUpload()
	}
}

func supportsDropOnUpload(b *ui.Bitmap) bool {
	if b == nil {
		return false
	}
	_, ok := any(b).(dropOnUploadBitmap)
	return ok
}

// SupportsDropOnUpload reports whether b supports releasing CPU pixels automatically after GPU upload.
func SupportsDropOnUpload(b *ui.Bitmap) bool {
	return supportsDropOnUpload(b)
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

// fitProxyMinPixels keeps small/medium images (<=4.5MP, ~18 MiB RGBA) full-resolution everywhere
// while letting large multi-megapixel SDR photos use FitProxy in neighbor slots.
const fitProxyMinPixels = 4_500_000

// IsFitProxy reports whether a currently holds a screen-fit scaled proxy bitmap rather than
// full-resolution L0 pixels (used for low-memory neighbor prefetch with 0ms Fit stepping).
func (a *Asset) IsFitProxy() bool {
	return a != nil && a.fitProxy.Load()
}

// DemoteToFitProxy drops full-resolution L0 (and levels larger than the selected Fit level)
// from a large static single-page SDR raster Asset, promoting its already-computed Lanczos-3
// mip level (>= minSide on longest axis) to Bitmap without re-decoding. True logical dimensions
// (Width/Height/OrigWidth/OrigHeight) stay intact and existing VRAM residency is preserved.
func (a *Asset) DemoteToFitProxy(minSide int) bool {
	if a == nil || a.closed.Load() || a.fitProxy.Load() || minSide <= 0 {
		return false
	}
	a.mu.Lock()
	if a.Bitmap == nil || a.SVG != nil || a.AnimDecoder != nil || a.Player != nil ||
		a.PageCount > 1 || a.Oversized || a.Linear != nil || a.CICPTransfer != 0 ||
		a.GainMap != nil || a.wideSource != nil || len(a.levelBitmaps) == 0 {
		a.mu.Unlock()
		return false
	}
	bw, bh := a.Bitmap.Size()
	if max(bw, bh) <= minSide || uint64(bw)*uint64(bh) <= fitProxyMinPixels {
		a.mu.Unlock()
		return false
	}
	keepIdx := -1
	for i, lb := range a.levelBitmaps {
		if lb == nil {
			continue
		}
		lw, lh := lb.Size()
		if max(lw, lh) >= minSide {
			keepIdx = i
		} else {
			break
		}
	}
	if keepIdx < 0 {
		a.mu.Unlock()
		return false
	}
	promoted := a.levelBitmaps[keepIdx]
	toDispose := make([]*ui.Bitmap, 0, keepIdx+1+len(a.rasterTiles))
	toDispose = append(toDispose, a.Bitmap)
	for i := 0; i < keepIdx; i++ {
		if a.levelBitmaps[i] != nil {
			toDispose = append(toDispose, a.levelBitmaps[i])
		}
	}
	for _, rt := range a.rasterTiles {
		if rt != nil {
			toDispose = append(toDispose, rt)
		}
	}
	a.Bitmap = promoted
	a.base = nil
	a.fullRaster = nil
	a.rasterTiles = nil
	a.rasterOrder = nil
	if keepIdx+1 < len(a.levelBitmaps) {
		remBmps := a.levelBitmaps[keepIdx+1:]
		newBmps := make([]*ui.Bitmap, len(remBmps))
		copy(newBmps, remBmps)
		a.levelBitmaps = newBmps
	} else {
		a.levelBitmaps = nil
	}
	if keepIdx+1 < len(a.levels) {
		remLvls := a.levels[keepIdx+1:]
		newLvls := make([]*image.RGBA, len(remLvls))
		copy(newLvls, remLvls)
		a.levels = newLvls
	} else {
		a.levels = nil
	}
	a.fitProxy.Store(true)
	a.mu.Unlock()

	for _, b := range toDispose {
		disposeBitmap(b)
	}
	return true
}

// IsAnimated is safe to call while the UI is retiring a cached decoder.
func (a *Asset) IsAnimated() bool {
	a.mu.RLock()
	animated := a.AnimDecoder != nil
	a.mu.RUnlock()
	return animated
}

// AnimInfo returns the frame-level AnimInspector if supported by this asset's animated decoder.
func (a *Asset) AnimInfo() AnimInspector {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	dec := a.AnimDecoder
	a.mu.RUnlock()
	if dec == nil {
		return nil
	}
	ins, _ := dec.(AnimInspector)
	return ins
}

// CurrentAnimFrame returns the image.Image of the active frame at playback timestamp pos.
func (a *Asset) CurrentAnimFrame(pos time.Duration) image.Image {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	dec := a.AnimDecoder
	a.mu.RUnlock()
	if dec == nil {
		return nil
	}
	if ins, ok := dec.(AnimInspector); ok {
		return ins.FrameImageAt(ins.FrameIndexAt(pos))
	}
	if tr, ok := dec.(*trackingAnimDecoder); ok {
		return tr.CurrentSnapshot()
	}
	return a.Preview
}

// EnsureAnimStaticBitmap returns a GPU Bitmap of the current animated frame so Quick Edit /
// Annotate shaders render live on paused animated GIF/APNG/WebP/AVIF/JXL frames.
func (a *Asset) EnsureAnimStaticBitmap(pos time.Duration) *ui.Bitmap {
	if a == nil || a.closed.Load() {
		return nil
	}
	a.mu.RLock()
	dec := a.AnimDecoder
	snapBmp := a.animSnapBmp
	snapIdx := a.animSnapIdx
	a.mu.RUnlock()
	if dec == nil {
		return a.Bitmap
	}
	storeSnap := func(bmp *ui.Bitmap, idx int) *ui.Bitmap {
		armDropOnUpload(bmp)
		var discard *ui.Bitmap
		a.mu.Lock()
		if a.closed.Load() {
			discard = bmp
			bmp = nil
		} else {
			discard = a.animSnapBmp
			a.animSnapBmp = bmp
			a.animSnapIdx = idx
		}
		a.mu.Unlock()
		disposeBitmap(discard)
		return bmp
	}
	idx := -1
	if ins, ok := dec.(AnimInspector); ok {
		idx = ins.FrameIndexAt(pos)
		if snapBmp != nil && snapIdx == idx {
			return snapBmp
		}
		if fr := ins.FrameImageAt(idx); fr != nil {
			return storeSnap(ui.NewBitmap(orientToRGBA(fr, 1)), idx)
		}
	}
	if snapBmp != nil {
		return snapBmp
	}
	if fr := a.CurrentAnimFrame(pos); fr != nil {
		return storeSnap(ui.NewBitmap(orientToRGBA(fr, 1)), idx)
	}
	return a.EnsurePreviewBitmap()
}

// IsHDR reports whether this asset carries scene-linear, PQ/HLG, or Gain-Map HDR dynamic range.
func (a *Asset) IsHDR() bool {
	if a == nil {
		return false
	}
	a.mu.RLock()
	hdr := a.Linear != nil || a.CICPTransfer == 16 || a.CICPTransfer == 18 || a.GainMap != nil
	a.mu.RUnlock()
	return hdr
}

// EnsureGainMapBitmap lazily uploads GainMap.Image into a reusable GPU Bitmap.
func (a *Asset) EnsureGainMapBitmap() {
	if a == nil {
		return
	}
	a.mu.Lock()
	if a.GainMap != nil && a.GainMap.Bitmap == nil && a.GainMap.Image != nil {
		bmp := ui.NewBitmap(a.GainMap.Image)
		armDropOnUpload(bmp)
		a.GainMap.Bitmap = bmp
	}
	a.mu.Unlock()
}

// EnsurePreviewBitmap lazily uploads Preview into a reusable GPU Bitmap on the main UI thread,
// falling back to the small thumbnail when no preview exists.
func (a *Asset) EnsurePreviewBitmap() *ui.Bitmap {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	if a.PreviewBitmap != nil {
		bmp := a.PreviewBitmap
		a.mu.Unlock()
		return bmp
	}
	if a.Preview != nil {
		bmp := ui.NewBitmap(a.Preview)
		a.PreviewBitmap = bmp
		a.mu.Unlock()
		return bmp
	}
	a.mu.Unlock()
	return a.EnsureThumbBitmap()
}

// EnsureThumbBitmap lazily uploads Thumb into a reusable GPU Bitmap on the main UI thread.
func (a *Asset) EnsureThumbBitmap() *ui.Bitmap {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	if a.ThumbBitmap != nil {
		bmp := a.ThumbBitmap
		a.mu.Unlock()
		return bmp
	}
	if a.Thumb != nil {
		bmp := ui.NewBitmap(a.Thumb)
		a.ThumbBitmap = bmp
		a.mu.Unlock()
		return bmp
	}
	bmp := a.Bitmap
	a.mu.Unlock()
	return bmp
}

// EnsurePlayer creates the ui.VideoPlayer on the main UI thread if this asset is animated.
func (a *Asset) EnsurePlayer() *ui.VideoPlayer {
	if a == nil {
		return nil
	}
	if a.Player != nil {
		return a.Player
	}
	a.mu.RLock()
	dec := a.AnimDecoder
	a.mu.RUnlock()
	if dec == nil {
		return nil
	}
	loopCount := 0
	if lc, ok := dec.(interface{ LoopCount() int }); ok {
		loopCount = lc.LoopCount()
	}
	playDec := dec
	if loopCount > 1 {
		playDec = wrapFiniteLoopDecoder(dec, loopCount)
	}
	p, err := ui.NewVideoPlayer(playDec)
	if err != nil {
		a.mu.Lock()
		a.AnimDecoder = nil
		a.mu.Unlock()
		return nil
	}
	p.SetMuted(true)
	if loopCount >= 1 {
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
	if a == nil || a.closed.Load() {
		return
	}
	if a.pixelsReleased.CompareAndSwap(false, true) {
		a.mu.Lock()
		bmp := a.Bitmap
		hasBase := a.base != nil
		// When mygo supports DropOnUpload, clear a.base once either SDR mips are prebuilt
		// down to <=256px OR this is a FitProxy whose GPU texture is already uploaded
		// (reclaiming the redundant CPU RGBA buffer immediately while Preview handles deep zoom-out).
		if bmp != nil && supportsDropOnUpload(bmp) && (len(a.levelBitmaps) > 0 || a.IsFitProxy()) {
			a.base = nil
			if a.IsFitProxy() {
				getAssetTileAux(a).subMipsDeferred.Store(false)
			}
		}
		var floatBmps []*ui.Bitmap
		for _, fb := range a.floatLevels {
			if fb != nil {
				floatBmps = append(floatBmps, fb)
			}
		}
		a.mu.Unlock()
		if bmp == nil {
			return
		}
		// Only call legacy ReleasePixels when not backed by a.base (e.g. compressed DecodeBitmap)
		// so we never promote a weak a.base reference into a permanent strong closure.
		if !hasBase && !supportsDropOnUpload(bmp) {
			bmp.ReleasePixels()
		}
		for _, fb := range floatBmps {
			armDropOnUpload(fb)
		}
	}
}

func estimateImageBytes(img image.Image) int64 {
	if img == nil {
		return 0
	}
	switch m := img.(type) {
	case *image.RGBA:
		return int64(len(m.Pix))
	case *image.NRGBA:
		return int64(len(m.Pix))
	case *image.RGBA64:
		return int64(len(m.Pix))
	case *image.NRGBA64:
		return int64(len(m.Pix))
	case *image.Paletted:
		return int64(len(m.Pix))
	case *image.Gray:
		return int64(len(m.Pix))
	case *image.Gray16:
		return int64(len(m.Pix))
	case *image.YCbCr:
		return int64(len(m.Y) + len(m.Cb) + len(m.Cr))
	case *image.NYCbCrA:
		return int64(len(m.Y) + len(m.Cb) + len(m.Cr) + len(m.A))
	case *image.CMYK:
		return int64(len(m.Pix))
	default:
		b := img.Bounds()
		if b.Dx() > 0 && b.Dy() > 0 {
			return int64(b.Dx()) * int64(b.Dy()) * 4
		}
		return 0
	}
}

func estimateAnimDecoderBytes(dec ui.VideoDecoder, w, h int, fileSize int64) int64 {
	if dec == nil {
		return 0
	}
	switch d := dec.(type) {
	case *FrameSequenceDecoder:
		d.mu.Lock()
		var sum int64
		for _, fr := range d.frames {
			sum += estimateImageBytes(fr)
		}
		d.mu.Unlock()
		return sum
	case *StreamingWebPDecoder:
		var sum int64
		if d.w > 0 && d.h > 0 {
			// canvas + 2-slot outRing + firstFrame RGBA working buffers
			sum += int64(d.w) * int64(d.h) * 4 * 4
		}
		if fileSize > 0 {
			sum += fileSize
		}
		return sum
	case *trackingAnimDecoder:
		var sum int64
		if w > 0 && h > 0 {
			// first + snapBuf + underlying decoder working canvas
			sum += int64(w) * int64(h) * 4 * 3
		}
		if d.hiddenBytes > 0 {
			// Account for full-sequence paletted frames retained inside gif.DecodeAll.
			sum += d.hiddenBytes
		}
		if fileSize > 0 {
			sum += fileSize
		}
		return sum
	default:
		if w <= 0 || h <= 0 {
			return 0
		}
		frames := 4
		if ins, ok := dec.(AnimInspector); ok && ins.FrameCount() > 0 {
			frames = min(ins.FrameCount(), 64)
		}
		return int64(w) * int64(h) * 4 * int64(frames)
	}
}

// EstimatedBytes returns a conservative estimate of CPU/GPU pixel bytes retained by this Asset
// so RingCache can enforce a deterministic memory budget under GOMEMLIMIT.
func (a *Asset) EstimatedBytes() int64 {
	if a == nil || a.closed.Load() {
		return 0
	}
	a.mu.RLock()
	var total int64
	if a.base != nil {
		total += int64(len(a.base.Pix))
	} else if a.Bitmap != nil {
		bw, bh := a.Bitmap.Size()
		if bw > 0 && bh > 0 {
			total += int64(bw) * int64(bh) * 4
		}
	}
	nLevels := max(len(a.levels), len(a.levelBitmaps))
	for i := 0; i < nLevels; i++ {
		if i < len(a.levels) && a.levels[i] != nil {
			total += int64(len(a.levels[i].Pix))
		} else if i < len(a.levelBitmaps) && a.levelBitmaps[i] != nil {
			bw, bh := a.levelBitmaps[i].Size()
			if bw > 0 && bh > 0 {
				total += int64(bw) * int64(bh) * 4
			}
		}
	}
	if a.fullRaster != nil {
		total += int64(len(a.fullRaster.Pix))
	}
	for _, tile := range a.rasterTiles {
		if tile != nil {
			bw, bh := tile.Size()
			if bw > 0 && bh > 0 {
				total += int64(bw) * int64(bh) * 4
			}
		}
	}
	for _, fb := range a.floatLevels {
		if fb != nil {
			bw, bh := fb.Size()
			if bw > 0 && bh > 0 {
				total += int64(bw) * int64(bh) * 8
			}
		}
	}
	// cicpTailBuf aliases floatLevels[cicpTailLevel] when present; avoid double-counting.
	if len(a.cicpTailBuf) > 0 && a.floatLevels[a.cicpTailLevel] == nil {
		total += int64(len(a.cicpTailBuf))
	}
	if len(a.floatTailR) > 0 && (a.Linear == nil || len(a.Linear.R) == 0 || &a.floatTailR[0] != &a.Linear.R[0]) {
		total += int64(len(a.floatTailR)+len(a.floatTailG)+len(a.floatTailB)+len(a.floatTailA)) * 4
	}
	if a.Linear != nil {
		planes := int64(3)
		if a.Linear.A != nil {
			planes = 4
		}
		total += int64(a.Linear.W) * int64(a.Linear.H) * planes * 4
	}
	if a.wideSource != nil {
		// Avoid double-counting when wideSource aliases a.Linear.
		if _, isLin := a.wideSource.(*radiance.Image); !isLin || a.Linear == nil {
			b := a.wideSource.Bounds()
			total += int64(b.Dx()) * int64(b.Dy()) * 8
		}
	}
	if a.Thumb != nil {
		total += int64(len(a.Thumb.Pix))
	}
	if a.ThumbBitmap != nil {
		bw, bh := a.ThumbBitmap.Size()
		if bw > 0 && bh > 0 {
			total += int64(bw) * int64(bh) * 4
		}
	}
	if a.Preview != nil {
		total += int64(len(a.Preview.Pix))
	}
	if a.PreviewBitmap != nil {
		bw, bh := a.PreviewBitmap.Size()
		if bw > 0 && bh > 0 {
			total += int64(bw) * int64(bh) * 4
		}
	}
	if a.GainMap != nil && a.GainMap.Image != nil {
		b := a.GainMap.Image.Bounds()
		total += int64(b.Dx()) * int64(b.Dy()) * 4
	}
	if a.animSnapBmp != nil {
		bw, bh := a.animSnapBmp.Size()
		if bw > 0 && bh > 0 {
			total += int64(bw) * int64(bh) * 4
		}
	}
	if a.svgLevel != nil {
		bw, bh := a.svgLevel.Size()
		if bw > 0 && bh > 0 {
			total += int64(bw) * int64(bh) * 4
		}
	}
	total += int64(len(a.svgData))
	for _, pd := range a.PageDatas {
		total += int64(len(pd))
	}
	total += a.pageRawBytes
	dec := a.AnimDecoder
	hasPlayer := a.Player != nil
	rawCICP := a.rawCICP
	gradeProxy := a.GradeProxy
	w, h, fsz := a.Width, a.Height, a.FileSize
	a.mu.RUnlock()

	if dec != nil {
		total += estimateAnimDecoderBytes(dec, w, h, fsz)
	}
	if hasPlayer && w > 0 && h > 0 {
		// VideoPlayer holds 4 pooled RGBA frame buffers (first + videoAhead+2).
		total += int64(w) * int64(h) * 4 * 4
	}
	if rawCICP != nil {
		total += rawCICP.EstimatedBytes()
	}
	if gradeProxy != nil {
		total += gradeProxy.EstimatedBytes()
	}
	a.svgTileMu.Lock()
	for _, tb := range a.svgTiles {
		if tb != nil {
			bw, bh := tb.Size()
			if bw > 0 && bh > 0 {
				total += int64(bw) * int64(bh) * 4
			}
		}
	}
	a.svgTileMu.Unlock()

	if total == 0 && w > 0 && h > 0 {
		total = int64(w) * int64(h) * 4
	}
	return total
}

// IsClosed reports whether Close has been called on this asset. Safe for concurrent use.
func (a *Asset) IsClosed() bool {
	return a == nil || a.closed.Load()
}

// Close releases active resources (such as an animated VideoPlayer, GPU bitmaps, pixel pyramids,
// and oversized tile buffers) on eviction. Safe to call from any goroutine when Player == nil;
// must be called on the main UI thread if Player != nil.
func (a *Asset) Close() {
	if a == nil {
		return
	}
	a.closed.Store(true)
	a.svgTileClosed.Store(true)

	a.svgTileMu.Lock()
	svgTiles := a.svgTiles
	svgTileEvicted := a.svgTileEvicted
	a.svgTiles = nil
	a.svgTilePending = nil
	a.svgTileEvicted = nil
	a.tileOrder = nil
	a.svgTileMu.Unlock()

	a.mu.Lock()
	player := a.Player
	a.Player = nil
	bmp := a.Bitmap
	a.Bitmap = nil
	thumbBmp := a.ThumbBitmap
	a.ThumbBitmap = nil
	// Keep the tiny <=128px CPU Thumb pointer intact until GC reclaims the Asset shell
	// because ThumbStore.Seed callers/tests compare previewA.Thumb identity after eviction.
	previewBmp := a.PreviewBitmap
	a.PreviewBitmap = nil
	a.Preview = nil
	levelBmps := a.levelBitmaps
	a.base = nil
	a.levels = nil
	a.levelBitmaps = nil
	a.wideSource = nil
	a.Linear = nil
	floatLevels := a.floatLevels
	a.floatLevels = nil
	a.cicpTailBuf = nil
	a.cicpTailW, a.cicpTailH, a.cicpTailLevel = 0, 0, 0
	a.floatTailR, a.floatTailG, a.floatTailB, a.floatTailA = nil, nil, nil, nil
	a.floatTailW, a.floatTailH, a.floatTailLevel = 0, 0, 0
	rawCICP := a.rawCICP
	a.rawCICP = nil
	gradeProxy := a.GradeProxy
	a.GradeProxy = nil
	var gainBmp *ui.Bitmap
	if a.GainMap != nil {
		gainBmp = a.GainMap.Bitmap
		a.GainMap.Bitmap = nil
		a.GainMap.Image = nil
	}
	a.GainMap = nil
	a.svgData = nil
	svgLevel := a.svgLevel
	a.svgLevel = nil
	a.svgLevelSide = 0
	a.fullRaster = nil
	rasterTiles := a.rasterTiles
	a.rasterTiles = nil
	a.rasterOrder = nil
	a.loadPage = nil
	a.PageDatas = nil
	a.pageRawBytes = 0
	a.AnimDecoder = nil
	animSnapBmp := a.animSnapBmp
	a.animSnapBmp = nil
	a.animSnapIdx = 0
	a.mu.Unlock()

	if player != nil {
		player.Close()
	}
	disposeBitmap(bmp)
	disposeBitmap(thumbBmp)
	disposeBitmap(previewBmp)
	disposeBitmap(svgLevel)
	disposeBitmap(animSnapBmp)
	disposeBitmap(gainBmp)
	for _, lb := range levelBmps {
		disposeBitmap(lb)
	}
	for _, fb := range floatLevels {
		disposeBitmap(fb)
	}
	for _, rt := range rasterTiles {
		disposeBitmap(rt)
	}
	for _, st := range svgTiles {
		disposeBitmap(st)
	}
	for _, st := range svgTileEvicted {
		disposeBitmap(st)
	}
	if rawCICP != nil {
		rawCICP.Close()
	}
	if gradeProxy != nil {
		gradeProxy.Close()
	}
}
