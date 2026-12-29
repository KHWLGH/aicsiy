package cache

import (
	"container/list"
	"context"
	"image"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"weak"

	"aicsiy/internal/archive"
	"aicsiy/internal/decoder"

	"github.com/egoist/mygo/ui"
)

const (
	cloudSkipRecheckInterval = 5 * time.Second
	thumbNotifyCoalesce      = 16 * time.Millisecond
	maxThumbChecks           = 8
)

type disposableBitmap interface {
	Dispose()
}

type dropOnUploadEvictableBitmap interface {
	DropOnUploadEvictable()
}

type dropOnUploadBitmap interface {
	DropOnUpload()
}

type evictableCheckBitmap interface {
	Evicted() bool
}

type cpuPixelsBitmap interface {
	CPUPixels() ([]byte, int, int)
}

func disposeBitmap(bmp *ui.Bitmap) {
	if bmp == nil {
		return
	}
	if d, ok := any(bmp).(disposableBitmap); ok {
		d.Dispose()
	}
}

func armThumbDropOnUpload(bmp *ui.Bitmap) bool {
	if bmp == nil {
		return false
	}
	if d, ok := any(bmp).(dropOnUploadEvictableBitmap); ok {
		d.DropOnUploadEvictable()
		return true
	}
	if d, ok := any(bmp).(dropOnUploadBitmap); ok {
		d.DropOnUpload()
		return true
	}
	return false
}

func isThumbBitmapEvicted(bmp *ui.Bitmap) bool {
	if bmp == nil {
		return false
	}
	if e, ok := any(bmp).(evictableCheckBitmap); ok {
		return e.Evicted()
	}
	return false
}

func thumbCPUPixels(bmp *ui.Bitmap) ([]byte, int, int) {
	if bmp == nil {
		return nil, 0, 0
	}
	if c, ok := any(bmp).(cpuPixelsBitmap); ok {
		return c.CPUPixels()
	}
	return nil, 0, 0
}

type thumbEntry struct {
	key            string
	path           string
	seedWeak       weak.Pointer[image.NRGBA] // Zero-pin identity ref for Seed() compatibility
	rgba           *image.RGBA               // Retained only when DropOnUpload is unsupported or RetainCPU is set
	bmp            *ui.Bitmap
	reqSide        int   // Longest-side resolution actually decoded into bmp
	pendingSide    int   // In-flight target resolution during initial load or HiDPI upgrade
	bytes          int64 // Accounted decoded RGBA pixel bytes (w*h*4)
	costly         bool
	extreme        bool
	hasAlpha       bool
	hasAlphaKnown  bool
	fromCloud      bool // 当前位图是否来自云端缩略图回退（可被 Seed 升级为本地高清图）
	loading        bool
	failed         bool
	cloudSkippedAt time.Time
	ctx            context.Context
	cancel         context.CancelFunc
	lruElem        *list.Element
	lruTick        uint64        // Tick at which lruElem was placed in ts.lru (guarded by ts.mu)
	lastTouchTick  atomic.Uint64 // Lazily updated on read hits under RLock (zero write locks!)
}

// Snapshot the UI-provided callbacks when Bitmap requests a check.
type thumbCheck struct {
	entry *thumbEntry
	skip  func(string) bool
	cloud func(context.Context, string, int) (*image.NRGBA, error)
}

// ThumbStore asynchronously loads lightweight thumbnails for the bottom folder filmstrip
// and Gallery grid with a bounded O(1) LRU cap. NRGBA->RGBA conversion and alpha detection
// run completely off the UI thread and outside the store mutex, dropping the temporary NRGBA
// buffer immediately so only one pixel slice is retained per thumbnail.
type ThumbStore struct {
	mu             sync.RWMutex
	entries        map[string]*thumbEntry
	byRaw          map[string]*thumbEntry // exact path fast-path for zero-alloc hits
	lru            list.List
	touchClock     atomic.Uint64   // monotonic tick for lock-free RLock lazy LRU hits
	pending        []*thumbEntry   // Local decodes, newest visible rows first
	visible        map[string]bool // Current viewport, excluding speculative rows
	checks         []thumbCheck    // Cloud checks run independently of local decode slots
	disposed       []*ui.Bitmap    // GPU bitmaps retired by background workers awaiting UI-thread Dispose
	activeChecks   int
	activeWorkers  int
	activeCostly   int
	activeExtreme  int
	maxWorkers     int
	lowResource    bool
	foregroundBusy bool
	targetSide     int
	maxItems       int
	maxBytes       int64
	totalBytes     int64
	onUpdate       func()
	notifyMu       sync.Mutex
	notifyTimer    *time.Timer
	notifyInterval time.Duration
	lastNotify     time.Time
	SkipBackground func(path string) bool // Optional guard (e.g. OneDrive cloud placeholders)

	// RetainCPU optionally keeps *image.RGBA pinned even when DropOnUpload is available
	// (default false in production so GPU upload immediately frees CPU thumbnail RAM).
	RetainCPU bool

	// CloudThumbnail 是可选解耦回调：当 SkipBackground 判定为云端占位文件时，用于获取云端缩略图回退。
	// 回调由调用方自行控制并发，不会占用本地解码信号量 sem；可为 nil 以保持旧的跳过占位逻辑。
	CloudThumbnail func(ctx context.Context, path string, maxSide int) (*image.NRGBA, error)
}

func defaultThumbWorkers(maxItems int, lowResource bool) int {
	if lowResource {
		return 2
	}
	if maxItems >= 200 {
		return min(max(runtime.GOMAXPROCS(0)/2, 2), 4)
	}
	return 2
}

// extremeThumbnail identifies formats with very large transient decode allocations
// or extraction cost (e.g. JXL ~64 MiB/decode, EXR/PSD/KRA, RAW, archives).
// These serialize to 1 concurrent worker even in Normal mode to prevent memory spikes.
func extremeThumbnail(path string) bool {
	if archive.IsVirtualPath(path) {
		return true
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jxl", ".psd", ".exr", ".kra",
		".cr2", ".cr3", ".nef", ".arw", ".dng", ".raf", ".orf", ".rw2", ".pef":
		return true
	}
	return false
}

// Classify before opening the file. Archive extraction and formats that may
// fall back to a full-size decode can dominate peak memory on small machines.
func costlyThumbnail(path string) bool {
	if extremeThumbnail(path) {
		return true
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".avif", ".heic", ".heif", ".jxr", ".wdp", ".hdp",
		".tif", ".tiff", ".dds", ".webp", ".png":
		return true
	}
	return false
}

func bitmapBytes(bmp *ui.Bitmap) int64 {
	if bmp == nil {
		return 0
	}
	w, h := bmp.Size()
	if w <= 0 || h <= 0 {
		return 0
	}
	return int64(w) * int64(h) * 4
}

func snapThumbSide(px int) int {
	switch {
	case px <= 160:
		return 128
	case px <= 280:
		return 256
	default:
		return 384
	}
}

// NewThumbStore creates an async filmstrip/gallery thumbnail cache capped at maxItems.
func NewThumbStore(maxItems int, onUpdate func()) *ThumbStore {
	if maxItems < 12 {
		maxItems = 36
	}
	workers := defaultThumbWorkers(maxItems, false)
	return &ThumbStore{
		entries:        make(map[string]*thumbEntry, maxItems),
		byRaw:          make(map[string]*thumbEntry, maxItems),
		maxWorkers:     workers,
		targetSide:     128,
		maxItems:       maxItems,
		onUpdate:       onUpdate,
		notifyInterval: thumbNotifyCoalesce,
	}
}

// SetLowResourceMode serializes costly local decodes, caps workers to <=2, and coalesces UI updates
// over two frames. Already running decodes count toward the new limit.
func (ts *ThumbStore) SetLowResourceMode(low bool) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.lowResource == low {
		return
	}
	ts.lowResource = low
	ts.maxWorkers = defaultThumbWorkers(ts.maxItems, low)
	ts.notifyMu.Lock()
	ts.notifyInterval = thumbNotifyCoalesce
	if low {
		ts.notifyInterval *= 2
	}
	ts.notifyMu.Unlock()
	if !low {
		ts.startLocalWorkersLocked()
	}
}

// SetMaxBytes updates the soft LRU byte budget (<=0 disables byte capping), immediately
// evicting cold entries and disposing their GPU bitmaps outside the store lock.
func (ts *ThumbStore) SetMaxBytes(maxBytes int64) {
	if maxBytes < 0 {
		maxBytes = 0
	}
	var disposed []*ui.Bitmap
	ts.mu.Lock()
	ts.maxBytes = maxBytes
	disposed = ts.evictOverByteBudgetLocked(disposed, nil)
	ts.mu.Unlock()
	for _, b := range disposed {
		disposeBitmap(b)
	}
}

// TotalBytes returns the accounted decoded RGBA bytes currently retained across cached thumbnails.
func (ts *ThumbStore) TotalBytes() int64 {
	ts.mu.RLock()
	n := ts.totalBytes
	ts.mu.RUnlock()
	return n
}

// SetForegroundBusy pauses admission of new local decodes. Running jobs finish
// normally and cloud previews remain available while the main image loads.
func (ts *ThumbStore) SetForegroundBusy(busy bool) {
	ts.mu.Lock()
	if ts.foregroundBusy != busy {
		ts.foregroundBusy = busy
		if !busy {
			ts.startLocalWorkersLocked()
		}
	}
	ts.mu.Unlock()
}

// SetTargetSide configures the desired longest-edge thumbnail resolution snapped to 128/256/384px.
func (ts *ThumbStore) SetTargetSide(px int) {
	snapped := snapThumbSide(px)
	ts.mu.Lock()
	if ts.targetSide != snapped {
		ts.targetSide = snapped
		// A density change can make an upgrade redundant. Jobs still waiting
		// for a worker can go directly to the newly requested resolution.
		for _, e := range ts.entries {
			if !e.loading {
				continue
			}
			if e.bmp != nil && e.reqSide >= snapped {
				e.cancelLoad()
			} else {
				e.pendingSide = snapped
			}
		}
		ts.pruneQueuesLocked()
	}
	ts.mu.Unlock()
}

// TargetSide returns the currently configured snapped thumbnail side (128/256/384).
func (ts *ThumbStore) TargetSide() int {
	ts.mu.RLock()
	side := ts.targetSide
	ts.mu.RUnlock()
	if side <= 0 {
		return 128
	}
	return side
}

// CancelOutside cancels in-flight uncached thumbnail loads whose normalized path key is not in keep,
// letting rapid Gallery scrolling redirect worker bandwidth immediately to visible rows.
func (ts *ThumbStore) CancelOutside(keep map[string]bool) {
	ts.SetViewport(keep, nil)
}

// SetViewport takes ownership of visible. Queued work in the viewport takes
// priority over overscan, including after reversing the scroll direction.
func (ts *ThumbStore) SetViewport(keep, visible map[string]bool) {
	ts.mu.Lock()
	ts.visible = visible
	for _, ent := range ts.entries {
		if keep[ent.key] {
			// Protect the overlap when scrolling up inserts new rows before
			// the UI gets to the existing rows in a full cache.
			ts.touchLazy(ent)
			continue
		}
		if !ent.loading {
			continue
		}
		ent.cancelLoad()
		if ent.bmp == nil {
			ts.removeEntryLocked(ent)
		}
	}
	ts.pruneQueuesLocked()
	ts.mu.Unlock()
}

func (e *thumbEntry) cancelLoad() {
	e.cancel()
	e.cancel = nil
	e.ctx = nil
	e.loading = false
	e.pendingSide = 0
}

// Prune before releasing mu so a fresh request for the same entry (e.g. an
// interrupted HiDPI upgrade) can never inherit the old job's queue position.
func (ts *ThumbStore) pruneQueuesLocked() {
	ts.pending = slices.DeleteFunc(ts.pending, func(e *thumbEntry) bool { return !e.loading })
	ts.checks = slices.DeleteFunc(ts.checks, func(c thumbCheck) bool { return !c.entry.loading })
}

// nrgbaToPremulRGBAAndAlpha converts src into a contiguous premultiplied *image.RGBA
// suitable for zero-copy ui.NewBitmap wrapping while detecting any non-opaque pixel (A < 255)
// in the same pass.
func nrgbaToPremulRGBAAndAlpha(src *image.NRGBA) (*image.RGBA, bool) {
	if src == nil {
		return nil, false
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if w <= 0 || h <= 0 {
		return dst, false
	}
	hasAlpha := false
	rowBytes := w * 4
	for y := 0; y < h; y++ {
		srow := src.Pix[y*src.Stride : y*src.Stride+rowBytes]
		drow := dst.Pix[y*dst.Stride : y*dst.Stride+rowBytes]
		for x := 0; x < rowBytes; x += 4 {
			a := srow[x+3]
			if a == 255 {
				drow[x+0] = srow[x+0]
				drow[x+1] = srow[x+1]
				drow[x+2] = srow[x+2]
				drow[x+3] = 255
			} else if a == 0 {
				hasAlpha = true
			} else {
				hasAlpha = true
				a32 := uint32(a)
				drow[x+0] = uint8((uint32(srow[x+0])*a32 + 127) / 255)
				drow[x+1] = uint8((uint32(srow[x+1])*a32 + 127) / 255)
				drow[x+2] = uint8((uint32(srow[x+2])*a32 + 127) / 255)
				drow[x+3] = a
			}
		}
	}
	return dst, hasAlpha
}

// nrgbaToPremulRGBAInPlace premultiplies an exclusively owned contiguous *image.NRGBA
// directly in place (zero allocation and zero writes on opaque pixels) and returns an
// *image.RGBA sharing the same backing slice. Falls back to nrgbaToPremulRGBAAndAlpha
// for non-contiguous sub-images.
func nrgbaToPremulRGBAInPlace(src *image.NRGBA) (*image.RGBA, bool) {
	if src == nil {
		return nil, false
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return image.NewRGBA(image.Rect(0, 0, w, h)), false
	}
	rowBytes := w * 4
	if b.Min.X != 0 || b.Min.Y != 0 || src.Stride != rowBytes || len(src.Pix) < h*rowBytes {
		return nrgbaToPremulRGBAAndAlpha(src)
	}
	hasAlpha := false
	pix := src.Pix[:h*rowBytes]
	for off := 0; off < len(pix); off += 4 {
		a := pix[off+3]
		if a == 255 {
			continue
		}
		hasAlpha = true
		if a == 0 {
			pix[off+0] = 0
			pix[off+1] = 0
			pix[off+2] = 0
		} else {
			a32 := uint32(a)
			pix[off+0] = uint8((uint32(pix[off+0])*a32 + 127) / 255)
			pix[off+1] = uint8((uint32(pix[off+1])*a32 + 127) / 255)
			pix[off+2] = uint8((uint32(pix[off+2])*a32 + 127) / 255)
		}
	}
	return &image.RGBA{Pix: pix, Stride: rowBytes, Rect: image.Rect(0, 0, w, h)}, hasAlpha
}

func premulRGBAToNRGBA(src *image.RGBA) *image.NRGBA {
	if src == nil {
		return nil
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	if w <= 0 || h <= 0 {
		return dst
	}
	rowBytes := w * 4
	for y := 0; y < h; y++ {
		srow := src.Pix[y*src.Stride : y*src.Stride+rowBytes]
		drow := dst.Pix[y*dst.Stride : y*dst.Stride+rowBytes]
		for x := 0; x < rowBytes; x += 4 {
			a := srow[x+3]
			if a == 255 {
				drow[x+0] = srow[x+0]
				drow[x+1] = srow[x+1]
				drow[x+2] = srow[x+2]
				drow[x+3] = 255
			} else if a != 0 {
				a32 := uint32(a)
				drow[x+0] = uint8(min((uint32(srow[x+0])*255+a32/2)/a32, 255))
				drow[x+1] = uint8(min((uint32(srow[x+1])*255+a32/2)/a32, 255))
				drow[x+2] = uint8(min((uint32(srow[x+2])*255+a32/2)/a32, 255))
				drow[x+3] = a
			}
		}
	}
	return dst
}

func (ts *ThumbStore) lookupLocked(path string) (*thumbEntry, bool) {
	if e, ok := ts.byRaw[path]; ok {
		return e, true
	}
	e, ok := ts.entries[cachePathKey(path)]
	return e, ok
}

func (ts *ThumbStore) scheduleUpdate() {
	cb := ts.onUpdate
	if cb == nil {
		return
	}
	ts.notifyMu.Lock()
	interval := ts.notifyInterval
	if interval <= 0 {
		ts.lastNotify = time.Now()
		ts.notifyMu.Unlock()
		cb()
		return
	}
	if ts.notifyTimer != nil {
		// Coalesce burst completions into the already-scheduled callback.
		ts.notifyMu.Unlock()
		return
	}
	elapsed := time.Since(ts.lastNotify)
	if elapsed >= interval {
		ts.lastNotify = time.Now()
		ts.notifyMu.Unlock()
		cb()
		return
	}
	wait := interval - elapsed
	ts.notifyTimer = time.AfterFunc(wait, func() {
		ts.notifyMu.Lock()
		ts.notifyTimer = nil
		ts.lastNotify = time.Now()
		ts.notifyMu.Unlock()
		cb()
	})
	ts.notifyMu.Unlock()
}

// Seed populates a thumbnail directly from an already-decoded RingCache asset (zero disk I/O).
func (ts *ThumbStore) Seed(path string, thumb *image.NRGBA) {
	if path == "" || thumb == nil {
		return
	}
	// Zero-alloc RLock fast path with lock-free lazy LRU touch for already-seeded entries.
	// 仅在位图存在、未被显存淘汰且非云端回退图时提前返回，云端缩略图需继续走升级流程。
	ts.mu.RLock()
	if e, ok := ts.byRaw[path]; ok && e.bmp != nil && !e.fromCloud && !isThumbBitmapEvicted(e.bmp) {
		ts.touchLazy(e)
		ts.mu.RUnlock()
		return
	}
	ts.mu.RUnlock()

	key := cachePathKey(path)
	ts.mu.RLock()
	if e, ok := ts.entries[key]; ok && e.bmp != nil && !e.fromCloud && !isThumbBitmapEvicted(e.bmp) {
		ts.touchLazy(e)
		ts.mu.RUnlock()
		return
	}
	ts.mu.RUnlock()

	// Convert off-lock (non-mutating because caller still owns thumb) and arm DropOnUpload.
	rgba, hasAlpha := nrgbaToPremulRGBAAndAlpha(thumb)
	bmp := ui.NewBitmap(rgba)
	dropsCPU := armThumbDropOnUpload(bmp)
	retainedRGBA := rgba
	if dropsCPU && !ts.RetainCPU {
		retainedRGBA = nil
	}
	seedRef := weak.Make(thumb)

	var evictedBmps []*ui.Bitmap
	ts.mu.Lock()
	if e, ok := ts.entries[key]; ok {
		if e.bmp == nil || e.fromCloud || isThumbBitmapEvicted(e.bmp) {
			if e.cancel != nil {
				e.cancelLoad()
				ts.pruneQueuesLocked()
			}
			// 若替换的是云端回退位图，旧位图需在释放锁后统一释放，避免持锁调用 Dispose。
			if e.bmp != nil {
				evictedBmps = append(evictedBmps, e.bmp)
			}
			ts.setEntryBitmapLocked(e, bmp, bitmapBytes(bmp))
			e.rgba = retainedRGBA
			e.seedWeak = seedRef
			e.hasAlpha = hasAlpha
			e.hasAlphaKnown = true
			e.fromCloud = false
			e.failed = false
			e.cloudSkippedAt = time.Time{}
		} else {
			// 已存在本地高清位图：新创建的位图未被采用，同样在锁外释放。
			evictedBmps = append(evictedBmps, bmp)
		}
		ts.touchLRULocked(e)
		evictedBmps = ts.evictOverByteBudgetLocked(evictedBmps, e)
		ts.mu.Unlock()
		for _, b := range evictedBmps {
			disposeBitmap(b)
		}
		return
	}
	evictedBmps = ts.evictIfNeededLocked(evictedBmps)
	ent := &thumbEntry{
		key:           key,
		path:          path,
		seedWeak:      seedRef,
		rgba:          retainedRGBA,
		hasAlpha:      hasAlpha,
		hasAlphaKnown: true,
	}
	ts.setEntryBitmapLocked(ent, bmp, bitmapBytes(bmp))
	ts.pushBackLRULocked(ent)
	ts.entries[key] = ent
	ts.byRaw[path] = ent
	evictedBmps = ts.evictOverByteBudgetLocked(evictedBmps, ent)
	ts.mu.Unlock()

	for _, b := range evictedBmps {
		disposeBitmap(b)
	}
}

// HasAlpha reports whether the cached thumbnail for path contains non-opaque pixels (A < 255).
// Returns (false, false) when the thumbnail is not yet ready or failed.
func (ts *ThumbStore) HasAlpha(path string) (hasAlpha bool, ok bool) {
	if path == "" {
		return false, false
	}
	ts.mu.RLock()
	e, found := ts.lookupLocked(path)
	if !found || e.bmp == nil || !e.hasAlphaKnown {
		ts.mu.RUnlock()
		return false, false
	}
	hasAlpha = e.hasAlpha
	ts.mu.RUnlock()
	return hasAlpha, true
}

// Image returns an *image.NRGBA for path if already loaded (never blocks or triggers decode).
// Production callers should prefer HasAlpha() + Bitmap() to avoid allocating an NRGBA copy.
func (ts *ThumbStore) Image(path string) *image.NRGBA {
	if path == "" {
		return nil
	}
	ts.mu.RLock()
	e, ok := ts.lookupLocked(path)
	if !ok || e.bmp == nil {
		ts.mu.RUnlock()
		return nil
	}
	ts.touchLazy(e)
	seedRef := e.seedWeak
	rgba := e.rgba
	bmp := e.bmp
	ts.mu.RUnlock()

	if orig := seedRef.Value(); orig != nil {
		return orig
	}
	if rgba != nil {
		return premulRGBAToNRGBA(rgba)
	}
	if pix, w, h := thumbCPUPixels(bmp); len(pix) >= w*h*4 && w > 0 && h > 0 {
		return premulRGBAToNRGBA(&image.RGBA{Pix: pix, Stride: w * 4, Rect: image.Rect(0, 0, w, h)})
	}
	return nil
}

// Failed reports whether a background thumbnail decode for path permanently failed.
func (ts *ThumbStore) Failed(path string) bool {
	if path == "" {
		return false
	}
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	if e, ok := ts.lookupLocked(path); ok {
		return e.failed && e.bmp == nil && !e.loading
	}
	return false
}

// PeekBitmap returns a cached thumbnail *ui.Bitmap without triggering any background disk decode.
func (ts *ThumbStore) PeekBitmap(path string) *ui.Bitmap {
	if path == "" {
		return nil
	}
	ts.mu.RLock()
	e, ok := ts.lookupLocked(path)
	if !ok || e.bmp == nil || isThumbBitmapEvicted(e.bmp) {
		ts.mu.RUnlock()
		return nil
	}
	ts.touchLazy(e)
	bmp := e.bmp
	ts.mu.RUnlock()
	return bmp
}

// IsCloudThumb 报告 path 当前缓存的位图是否来自云端缩略图回退（而非本地解码或 Seed 注入）。
// 纯内存 RLock 查询，不触发任何文件 I/O 或分配；仅当条目存在、位图非空且 fromCloud 为 true 时返回 true。
func (ts *ThumbStore) IsCloudThumb(path string) bool {
	if path == "" {
		return false
	}
	ts.mu.RLock()
	e, ok := ts.lookupLocked(path)
	isCloud := ok && e.bmp != nil && e.fromCloud
	ts.mu.RUnlock()
	return isCloud
}

// needsDecode is evaluated after checking for GPU eviction. Pending, failed
// and cooling-down thumbnails are read-only hits on subsequent frames.
func (e *thumbEntry) needsDecode(side int) bool {
	if e.loading || e.failed {
		return false
	}
	if !e.cloudSkippedAt.IsZero() && time.Since(e.cloudSkippedAt) < cloudSkipRecheckInterval {
		return false
	}
	return e.bmp == nil || (!e.fromCloud && e.reqSide > 0 && e.reqSide < side)
}

// Bitmap returns a ready GPU-friendly *ui.Bitmap for path, or triggers an async background decode
// and returns nil until ready. Must be called from the UI thread.
func (ts *ThumbStore) Bitmap(path string) *ui.Bitmap {
	if path == "" {
		return nil
	}
	ts.mu.RLock()
	var key string
	e, ok := ts.byRaw[path]
	if !ok {
		key = cachePathKey(path)
		e, ok = ts.entries[key]
	}
	if ok {
		if !isThumbBitmapEvicted(e.bmp) && !e.needsDecode(ts.targetSide) {
			ts.touchLazy(e)
			bmp := e.bmp
			ts.mu.RUnlock()
			return bmp
		}
		key = e.key
	}
	ts.mu.RUnlock()

	var evictedBmps []*ui.Bitmap
	ts.mu.Lock()
	e, ok = ts.entries[key]
	if !ok {
		evictedBmps = ts.evictIfNeededLocked(evictedBmps)
		e = &thumbEntry{key: key, path: path}
		ts.pushBackLRULocked(e)
		ts.entries[key] = e
		ts.byRaw[path] = e
	} else {
		if isThumbBitmapEvicted(e.bmp) {
			evictedBmps = append(evictedBmps, e.bmp)
			ts.setEntryBitmapLocked(e, nil, 0)
			e.rgba = nil
			e.reqSide = 0
			e.failed = false
		}
		ts.touchLRULocked(e)
	}
	if e.needsDecode(ts.targetSide) {
		// Keep the previous bitmap and its actual resolution until an upgrade succeeds.
		e.ctx, e.cancel = context.WithCancel(context.Background())
		e.loading = true
		e.pendingSide = ts.targetSide
		e.cloudSkippedAt = time.Time{}
		ts.enqueueLocked(e)
	}
	bmp := e.bmp
	ts.mu.Unlock()

	for _, b := range evictedBmps {
		disposeBitmap(b)
	}
	return bmp
}

func (ts *ThumbStore) enqueueLocked(entry *thumbEntry) {
	if ts.SkipBackground == nil {
		ts.pushLocalQueueLocked(entry)
		return
	}
	// Bound goroutines as well as I/O. Queued checks can be canceled and newer
	// visible rows can jump ahead without waiting on a semaphore.
	ts.checks = append(ts.checks, thumbCheck{entry, ts.SkipBackground, ts.CloudThumbnail})
	if ts.activeChecks < maxThumbChecks {
		ts.activeChecks++
		go ts.checkWorkerLoop()
	}
}

func (ts *ThumbStore) checkWorkerLoop() {
	ts.mu.Lock()
	for len(ts.checks) > 0 {
		i := len(ts.checks) - 1
		if len(ts.visible) > 0 {
			for j := i; j >= 0; j-- {
				if ts.visible[ts.checks[j].entry.key] {
					i = j
					break
				}
			}
		}
		check := ts.checks[i]
		ts.checks = slices.Delete(ts.checks, i, i+1)
		entry := check.entry
		ctx, cancel, side := entry.ctx, entry.cancel, entry.pendingSide
		ts.mu.Unlock()

		if ctx.Err() == nil && check.skip(entry.path) {
			ts.runCloudFallback(entry.key, entry.path, ctx, entry, side, check.cloud)
			cancel()
			ts.mu.Lock()
			continue
		}
		ts.mu.Lock()
		// A canceled upgrade may already have a new request on this entry.
		if entry.ctx == ctx && ctx.Err() == nil {
			ts.pushLocalQueueLocked(entry)
		}
	}
	ts.activeChecks--
	ts.mu.Unlock()
}

func (ts *ThumbStore) pushLocalQueueLocked(entry *thumbEntry) {
	entry.extreme = extremeThumbnail(entry.path)
	entry.costly = entry.extreme || costlyThumbnail(entry.path)
	ts.pending = append(ts.pending, entry)
	if (entry.extreme && ts.activeExtreme > 0) || (ts.lowResource && entry.costly && ts.activeCostly > 0) {
		return
	}
	ts.startLocalWorkersLocked()
}

func (ts *ThumbStore) startLocalWorkersLocked() {
	if ts.foregroundBusy {
		return
	}
	for range min(len(ts.pending), ts.maxWorkers-ts.activeWorkers) {
		ts.activeWorkers++
		go ts.localDecodeWorkerLoop()
	}
}

// Skip blocked jobs in place so a JPEG can still use a free worker.
func (ts *ThumbStore) nextLocalLocked() *thumbEntry {
	pick := -1
	for i := len(ts.pending) - 1; i >= 0; i-- {
		entry := ts.pending[i]
		if (entry.extreme && ts.activeExtreme > 0) || (ts.lowResource && entry.costly && ts.activeCostly > 0) {
			continue
		}
		if len(ts.visible) == 0 || ts.visible[entry.key] {
			pick = i
			break
		}
		if pick < 0 {
			pick = i
		}
	}
	if pick < 0 {
		return nil
	}
	entry := ts.pending[pick]
	ts.pending = slices.Delete(ts.pending, pick, pick+1)
	return entry
}

func (ts *ThumbStore) localDecodeWorkerLoop() {
	ts.mu.Lock()
	for !ts.foregroundBusy && ts.activeWorkers <= ts.maxWorkers {
		target := ts.nextLocalLocked()
		if target == nil {
			break
		}
		if target.extreme {
			ts.activeExtreme++
		}
		if target.costly {
			ts.activeCostly++
		}
		ctx, cancel, side := target.ctx, target.cancel, target.pendingSide
		ts.mu.Unlock()

		ts.decodeOneLocal(target.key, target.path, ctx, cancel, target, side)

		ts.mu.Lock()
		if target.extreme {
			ts.activeExtreme--
		}
		if target.costly {
			ts.activeCostly--
		}
	}
	ts.activeWorkers--
	ts.mu.Unlock()
}

func (ts *ThumbStore) decodeOneLocal(k, p string, ctx context.Context, cancel context.CancelFunc, target *thumbEntry, reqSide int) {
	if cancel == nil || ctx == nil || ctx.Err() != nil {
		if cancel != nil {
			cancel()
		}
		return
	}
	defer cancel()
	thumb, err := decoder.DecodeThumbnail(ctx, p, reqSide)
	var rgba *image.RGBA
	var bmp *ui.Bitmap
	var hasAlpha bool
	if err == nil && thumb != nil && ctx.Err() == nil {
		rgba, hasAlpha = nrgbaToPremulRGBAInPlace(thumb)
		bmp = ui.NewBitmap(rgba)
		if armThumbDropOnUpload(bmp) && !ts.RetainCPU {
			rgba = nil
		}
		thumb = nil
	}
	ts.mu.Lock()
	ent, exists := ts.entries[k]
	updated := false
	if exists && ent == target && ent.loading && ent.ctx == ctx && ctx.Err() == nil {
		ent.loading = false
		ent.pendingSide = 0
		ent.ctx = nil
		ent.cancel = nil
		if err != nil || bmp == nil {
			// Keep a usable lower-resolution bitmap without retrying a failed
			// upgrade on every repaint. Invalidation allows a fresh request.
			ent.failed = true
		} else {
			if ent.bmp != nil {
				ts.disposed = append(ts.disposed, ent.bmp)
			}
			ts.setEntryBitmapLocked(ent, bmp, bitmapBytes(bmp))
			ent.rgba = rgba
			ent.reqSide = reqSide
			ent.hasAlpha = hasAlpha
			ent.hasAlphaKnown = true
			ent.fromCloud = false
			ent.failed = false
			ts.disposed = ts.evictOverByteBudgetLocked(ts.disposed, ent)
		}
		updated = true
	} else if bmp != nil {
		ts.disposed = append(ts.disposed, bmp)
	}
	ts.mu.Unlock()
	if updated {
		ts.scheduleUpdate()
	}
}

func (ts *ThumbStore) runCloudFallback(k, p string, ctx context.Context, target *thumbEntry, reqSide int, cloud func(context.Context, string, int) (*image.NRGBA, error)) {
	if ctx.Err() != nil {
		return
	}
	var cloudThumb *image.NRGBA
	var err error
	if cloud != nil {
		cloudThumb, err = cloud(ctx, p, reqSide)
	}
	if err == nil && cloudThumb != nil && ctx.Err() == nil {
		rgb, hasAlpha := nrgbaToPremulRGBAInPlace(cloudThumb)
		bmp := ui.NewBitmap(rgb)
		if armThumbDropOnUpload(bmp) && !ts.RetainCPU {
			rgb = nil
		}
		cloudThumb = nil
		updated := false
		ts.mu.Lock()
		ent, exists := ts.entries[k]
		if exists && ent == target && ent.loading && ent.ctx == ctx && ctx.Err() == nil {
			ent.loading = false
			ent.pendingSide = 0
			ent.ctx = nil
			ent.cancel = nil
			if ent.bmp != nil {
				ts.disposed = append(ts.disposed, ent.bmp)
			}
			ts.setEntryBitmapLocked(ent, bmp, bitmapBytes(bmp))
			ent.rgba = rgb
			ent.hasAlpha = hasAlpha
			ent.hasAlphaKnown = true
			ent.fromCloud = true
			ent.failed = false
			ent.cloudSkippedAt = time.Time{}
			ts.disposed = ts.evictOverByteBudgetLocked(ts.disposed, ent)
			updated = true
		} else {
			ts.disposed = append(ts.disposed, bmp)
		}
		ts.mu.Unlock()
		if updated {
			ts.scheduleUpdate()
		}
		return
	}
	if ctx.Err() == nil {
		ts.mu.Lock()
		if ent, exists := ts.entries[k]; exists && ent == target && ent.loading && ent.ctx == ctx {
			ent.loading = false
			ent.pendingSide = 0
			ent.ctx = nil
			ent.cancel = nil
			ent.cloudSkippedAt = time.Now()
		}
		ts.mu.Unlock()
	}
}

// DrainDisposed disposes any GPU bitmaps retired by background thumbnail workers.
// Must be called on the main UI thread (e.g. at the start of AppUI.View).
func (ts *ThumbStore) DrainDisposed() {
	ts.mu.Lock()
	if len(ts.disposed) == 0 {
		ts.mu.Unlock()
		return
	}
	batch := ts.disposed
	ts.disposed = nil
	ts.mu.Unlock()
	for _, b := range batch {
		disposeBitmap(b)
	}
}

func (ts *ThumbStore) touchLazy(e *thumbEntry) {
	if e != nil {
		e.lastTouchTick.Store(ts.touchClock.Add(1))
	}
}

func (ts *ThumbStore) pushBackLRULocked(e *thumbEntry) {
	tick := ts.touchClock.Add(1)
	e.lruTick = tick
	e.lastTouchTick.Store(tick)
	e.lruElem = ts.lru.PushBack(e)
}

func (ts *ThumbStore) touchLRULocked(e *thumbEntry) {
	if e == nil {
		return
	}
	tick := ts.touchClock.Add(1)
	e.lruTick = tick
	e.lastTouchTick.Store(tick)
	if e.lruElem != nil && e.lruElem != ts.lru.Back() {
		ts.lru.MoveToBack(e.lruElem)
	}
}

func (ts *ThumbStore) setEntryBitmapLocked(e *thumbEntry, bmp *ui.Bitmap, bytes int64) {
	if e.bytes > 0 {
		ts.totalBytes -= e.bytes
		if ts.totalBytes < 0 {
			ts.totalBytes = 0
		}
	}
	e.bmp = bmp
	if bmp == nil || bytes < 0 {
		bytes = 0
	}
	e.bytes = bytes
	ts.totalBytes += bytes
}

func (ts *ThumbStore) evictOverByteBudgetLocked(disposed []*ui.Bitmap, keep *thumbEntry) []*ui.Bitmap {
	if ts.maxBytes <= 0 {
		return disposed
	}
	// Promote lazily touched entries before checking cold candidates if front is stale.
	minLen := 0
	if keep != nil {
		minLen = 1
	}
	for ts.totalBytes > ts.maxBytes && ts.lru.Len() > minLen {
		front := ts.lru.Front()
		if front == nil {
			break
		}
		if keep != nil && front.Value.(*thumbEntry) == keep {
			if next := front.Next(); next != nil {
				cand := next.Value.(*thumbEntry)
				if cand.bmp != nil {
					disposed = append(disposed, cand.bmp)
					ts.setEntryBitmapLocked(cand, nil, 0)
					cand.rgba = nil
				}
				ts.removeEntryLocked(cand)
				continue
			}
			break
		}
		disposed = ts.evictOldestLocked(disposed)
	}
	return disposed
}

func (ts *ThumbStore) evictOldestLocked(disposed []*ui.Bitmap) []*ui.Bitmap {
	front := ts.lru.Front()
	if front == nil {
		return disposed
	}
	ent := front.Value.(*thumbEntry)
	if ent.lastTouchTick.Load() > ent.lruTick {
		type touched struct {
			e    *thumbEntry
			tick uint64
		}
		var promoted []touched
		for elem := ts.lru.Front(); elem != nil; elem = elem.Next() {
			cand := elem.Value.(*thumbEntry)
			if t := cand.lastTouchTick.Load(); t > cand.lruTick {
				promoted = append(promoted, touched{e: cand, tick: t})
			}
		}
		slices.SortFunc(promoted, func(a, b touched) int {
			if a.tick < b.tick {
				return -1
			}
			if a.tick > b.tick {
				return 1
			}
			return 0
		})
		for _, p := range promoted {
			p.e.lruTick = p.tick
			if p.e.lruElem != nil {
				ts.lru.MoveToBack(p.e.lruElem)
			}
		}
		front = ts.lru.Front()
		if front == nil {
			return disposed
		}
		ent = front.Value.(*thumbEntry)
	}
	if ent.bmp != nil {
		disposed = append(disposed, ent.bmp)
		ts.setEntryBitmapLocked(ent, nil, 0)
		ent.rgba = nil
	}
	ts.removeEntryLocked(ent)
	return disposed
}

func (ts *ThumbStore) removeEntryLocked(e *thumbEntry) {
	if e == nil {
		return
	}
	if e.bytes > 0 {
		ts.totalBytes -= e.bytes
		if ts.totalBytes < 0 {
			ts.totalBytes = 0
		}
		e.bytes = 0
	}
	if e.cancel != nil {
		e.cancelLoad()
		ts.pruneQueuesLocked()
	}
	if e.lruElem != nil {
		ts.lru.Remove(e.lruElem)
		e.lruElem = nil
	}
	delete(ts.entries, e.key)
	if ts.byRaw[e.path] == e {
		delete(ts.byRaw, e.path)
	}
}

func (ts *ThumbStore) evictIfNeededLocked(disposed []*ui.Bitmap) []*ui.Bitmap {
	for ts.lru.Len() >= ts.maxItems {
		if ts.lru.Front() == nil {
			break
		}
		disposed = ts.evictOldestLocked(disposed)
	}
	disposed = ts.evictOverByteBudgetLocked(disposed, nil)
	return disposed
}

// Len returns the number of thumbnail entries currently tracked by the store.
func (ts *ThumbStore) Len() int {
	ts.mu.RLock()
	n := len(ts.entries)
	ts.mu.RUnlock()
	return n
}

// SetMaxItems dynamically adjusts the thumbnail LRU capacity (clamped to >=12),
// immediately evicting cold LRU entries and disposing their GPU textures when shrinking.
func (ts *ThumbStore) SetMaxItems(maxItems int) {
	if maxItems < 12 {
		maxItems = 12
	}
	var disposed []*ui.Bitmap
	ts.mu.Lock()
	if ts.maxItems == maxItems {
		ts.mu.Unlock()
		return
	}
	ts.maxItems = maxItems
	previousWorkers := ts.maxWorkers
	ts.maxWorkers = defaultThumbWorkers(maxItems, ts.lowResource)
	for ts.lru.Len() > ts.maxItems {
		if ts.lru.Front() == nil {
			break
		}
		disposed = ts.evictOldestLocked(disposed)
	}
	if ts.maxWorkers > previousWorkers {
		ts.startLocalWorkersLocked()
	}
	ts.mu.Unlock()
	for _, b := range disposed {
		disposeBitmap(b)
	}
}

// ResetGPU clears all cached thumbnail GPU bitmaps after a GPU device reset / TDR so
// DropOnUpload thumbnails (whose CPU pixel storage was freed after first upload) cleanly
// re-decode onto the fresh GPU device instead of rendering blank.
func (ts *ThumbStore) ResetGPU() {
	ts.Clear()
}

// Invalidate removes and cancels a single cached thumbnail entry for path.
func (ts *ThumbStore) Invalidate(path string) {
	if path == "" {
		return
	}
	key := cachePathKey(path)
	var disposed *ui.Bitmap
	ts.mu.Lock()
	if ent, ok := ts.entries[key]; ok {
		disposed = ent.bmp
		ts.setEntryBitmapLocked(ent, nil, 0)
		ent.rgba = nil
		ts.removeEntryLocked(ent)
	}
	ts.mu.Unlock()
	if disposed != nil {
		disposeBitmap(disposed)
	}
}

// Clear drops all cached filmstrip/gallery thumbnails and disposes their GPU textures.
func (ts *ThumbStore) Clear() {
	ts.notifyMu.Lock()
	if ts.notifyTimer != nil {
		ts.notifyTimer.Stop()
		ts.notifyTimer = nil
	}
	ts.notifyMu.Unlock()

	var disposed []*ui.Bitmap
	ts.mu.Lock()
	ts.visible = nil
	if len(ts.disposed) > 0 {
		disposed = append(disposed, ts.disposed...)
		ts.disposed = nil
	}
	for _, ent := range ts.entries {
		if ent.cancel != nil {
			ent.cancelLoad()
		}
		if ent.bmp != nil {
			disposed = append(disposed, ent.bmp)
			ent.bmp = nil
			ent.rgba = nil
		}
	}
	ts.entries = make(map[string]*thumbEntry, ts.maxItems)
	ts.byRaw = make(map[string]*thumbEntry, ts.maxItems)
	ts.totalBytes = 0
	ts.pending = nil
	ts.checks = nil
	ts.lru.Init()
	ts.mu.Unlock()

	for _, b := range disposed {
		disposeBitmap(b)
	}
}
