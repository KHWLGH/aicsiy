package cache

import (
	"container/list"
	"context"
	"image"
	"runtime"
	"sync"
	"time"
	"weak"

	"aicsiy/internal/decoder"

	"github.com/egoist/mygo/ui"
)

const (
	cloudSkipRecheckInterval = 5 * time.Second
	thumbNotifyCoalesce      = 16 * time.Millisecond
)

type disposableBitmap interface {
	Dispose()
}

func disposeBitmap(bmp *ui.Bitmap) {
	if bmp == nil {
		return
	}
	if d, ok := any(bmp).(disposableBitmap); ok {
		d.Dispose()
	}
}

type thumbEntry struct {
	key            string
	path           string
	seedWeak       weak.Pointer[image.NRGBA] // Zero-pin identity ref for Seed() compatibility
	rgba           *image.RGBA               // Shares backing Pix slice zero-copy with bmp
	bmp            *ui.Bitmap
	hasAlpha       bool
	hasAlphaKnown  bool
	loading        bool
	failed         bool
	cloudSkippedAt time.Time
	cancel         context.CancelFunc
	lruElem        *list.Element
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
	maxItems       int
	sem            chan struct{}
	onUpdate       func()
	notifyMu       sync.Mutex
	notifyTimer    *time.Timer
	notifyInterval time.Duration
	lastNotify     time.Time
	SkipBackground func(path string) bool // Optional guard (e.g. OneDrive cloud placeholders)
}

// NewThumbStore creates an async filmstrip/gallery thumbnail cache capped at maxItems.
func NewThumbStore(maxItems int, onUpdate func()) *ThumbStore {
	if maxItems < 12 {
		maxItems = 36
	}
	return &ThumbStore{
		entries:        make(map[string]*thumbEntry, maxItems),
		byRaw:          make(map[string]*thumbEntry, maxItems),
		maxItems:       maxItems,
		sem:            make(chan struct{}, min(max(runtime.GOMAXPROCS(0)/4, 2), 3)),
		onUpdate:       onUpdate,
		notifyInterval: thumbNotifyCoalesce,
	}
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
	// Zero-alloc RLock fast path for already-seeded hot entries (e.g. active stage or filmstrip).
	ts.mu.RLock()
	if e, ok := ts.byRaw[path]; ok && e.bmp != nil && e.lruElem == ts.lru.Back() {
		ts.mu.RUnlock()
		return
	}
	ts.mu.RUnlock()

	key := cachePathKey(path)
	ts.mu.RLock()
	if e, ok := ts.entries[key]; ok && e.bmp != nil {
		alreadyBack := e.lruElem == ts.lru.Back()
		ts.mu.RUnlock()
		if !alreadyBack {
			ts.mu.Lock()
			if cur, exists := ts.entries[key]; exists {
				ts.touchLRULocked(cur)
			}
			ts.mu.Unlock()
		}
		return
	}
	ts.mu.RUnlock()

	// Convert off-lock so we never hold ts.mu during pixel premultiplication or bitmap creation.
	rgba, hasAlpha := nrgbaToPremulRGBAAndAlpha(thumb)
	bmp := ui.NewBitmap(rgba)
	seedRef := weak.Make(thumb)

	var evictedBmps []*ui.Bitmap
	ts.mu.Lock()
	if e, ok := ts.entries[key]; ok {
		if e.bmp == nil {
			if e.cancel != nil {
				e.cancel()
				e.cancel = nil
			}
			e.bmp = bmp
			e.rgba = rgba
			e.seedWeak = seedRef
			e.hasAlpha = hasAlpha
			e.hasAlphaKnown = true
			e.loading = false
			e.failed = false
			e.cloudSkippedAt = time.Time{}
		} else {
			evictedBmps = append(evictedBmps, bmp)
		}
		ts.touchLRULocked(e)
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
		rgba:          rgba,
		bmp:           bmp,
		hasAlpha:      hasAlpha,
		hasAlphaKnown: true,
	}
	ent.lruElem = ts.lru.PushBack(ent)
	ts.entries[key] = ent
	ts.byRaw[path] = ent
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
	seedRef := e.seedWeak
	rgba := e.rgba
	alreadyBack := e.lruElem == ts.lru.Back()
	key := e.key
	ts.mu.RUnlock()

	if !alreadyBack {
		ts.mu.Lock()
		if cur, exists := ts.entries[key]; exists {
			ts.touchLRULocked(cur)
		}
		ts.mu.Unlock()
	}
	if orig := seedRef.Value(); orig != nil {
		return orig
	}
	return premulRGBAToNRGBA(rgba)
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
	if !ok {
		ts.mu.RUnlock()
		return nil
	}
	bmp := e.bmp
	alreadyBack := e.lruElem == ts.lru.Back()
	key := e.key
	ts.mu.RUnlock()

	if !alreadyBack {
		ts.mu.Lock()
		if cur, exists := ts.entries[key]; exists {
			ts.touchLRULocked(cur)
			bmp = cur.bmp
		}
		ts.mu.Unlock()
	}
	return bmp
}

// Bitmap returns a ready GPU-friendly *ui.Bitmap for path, or triggers an async background decode
// and returns nil until ready. Must be called from the UI thread.
func (ts *ThumbStore) Bitmap(path string) *ui.Bitmap {
	if path == "" {
		return nil
	}
	// Fast RLock hit when bitmap is ready and already at MRU back (zero allocations, no write lock).
	ts.mu.RLock()
	if e, ok := ts.byRaw[path]; ok && e.bmp != nil && e.lruElem == ts.lru.Back() {
		bmp := e.bmp
		ts.mu.RUnlock()
		return bmp
	}
	ts.mu.RUnlock()

	key := cachePathKey(path)
	var evictedBmps []*ui.Bitmap
	ts.mu.Lock()
	e, ok := ts.entries[key]
	if ok {
		// Pure in-memory TTL check (zero UI-thread filesystem I/O): once cooldown expires, drop the
		// placeholder slot so the background worker re-checks hydration asynchronously.
		if !e.cloudSkippedAt.IsZero() && e.bmp == nil && !e.loading {
			if time.Since(e.cloudSkippedAt) < cloudSkipRecheckInterval {
				ts.mu.Unlock()
				return nil
			}
			e.cloudSkippedAt = time.Time{}
			ts.removeEntryLocked(e)
		} else {
			ts.touchLRULocked(e)
			bmp := e.bmp
			ts.mu.Unlock()
			return bmp
		}
	}

	skipBg := ts.SkipBackground
	evictedBmps = ts.evictIfNeededLocked(evictedBmps)
	ctx, cancel := context.WithCancel(context.Background())
	entry := &thumbEntry{key: key, path: path, loading: true, cancel: cancel}
	entry.lruElem = ts.lru.PushBack(entry)
	ts.entries[key] = entry
	ts.byRaw[path] = entry
	ts.mu.Unlock()

	for _, b := range evictedBmps {
		disposeBitmap(b)
	}

	go func(k, p string, ctx context.Context, cancel context.CancelFunc, target *thumbEntry, skip func(string) bool) {
		defer cancel()
		if ctx.Err() != nil {
			return
		}
		if skip != nil && skip(p) {
			// Record TTL-bounded cloud placeholder completely off the UI thread so Filmstrip/Gallery
			// never block on Win32 GetFileAttributesW syscalls or trigger mass OneDrive downloads.
			ts.mu.Lock()
			if ent, exists := ts.entries[k]; exists && ent == target && ent.loading {
				ent.loading = false
				ent.cancel = nil
				ent.cloudSkippedAt = time.Now()
			}
			ts.mu.Unlock()
			return
		}
		select {
		case ts.sem <- struct{}{}:
			defer func() { <-ts.sem }()
		case <-ctx.Done():
			return
		}
		if ctx.Err() != nil {
			return
		}

		thumb, err := decoder.DecodeThumbnail(ctx, p, 128)
		var rgba *image.RGBA
		var bmp *ui.Bitmap
		var hasAlpha bool
		if err == nil && thumb != nil && ctx.Err() == nil {
			// Perform NRGBA->RGBA conversion, alpha scan, and zero-copy ui.NewBitmap OFF lock & OFF UI thread,
			// then immediately drop the temporary NRGBA buffer.
			rgba, hasAlpha = nrgbaToPremulRGBAAndAlpha(thumb)
			bmp = ui.NewBitmap(rgba)
			thumb = nil
		}

		var unusedBmp *ui.Bitmap
		ts.mu.Lock()
		ent, exists := ts.entries[k]
		updated := false
		if exists && ent == target && ent.loading && ctx.Err() == nil {
			ent.loading = false
			ent.cancel = nil
			if err != nil || bmp == nil {
				ent.failed = true
			} else {
				ent.bmp = bmp
				ent.rgba = rgba
				ent.hasAlpha = hasAlpha
				ent.hasAlphaKnown = true
			}
			updated = true
		} else if bmp != nil {
			unusedBmp = bmp
		}
		ts.mu.Unlock()

		if unusedBmp != nil {
			disposeBitmap(unusedBmp)
		}
		if updated {
			ts.scheduleUpdate()
		}
	}(key, path, ctx, cancel, entry, skipBg)

	return nil
}

func (ts *ThumbStore) touchLRULocked(e *thumbEntry) {
	if e != nil && e.lruElem != nil && e.lruElem != ts.lru.Back() {
		ts.lru.MoveToBack(e.lruElem)
	}
}

func (ts *ThumbStore) removeEntryLocked(e *thumbEntry) {
	if e == nil {
		return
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
		front := ts.lru.Front()
		if front == nil {
			break
		}
		ent := front.Value.(*thumbEntry)
		if ent.cancel != nil {
			ent.cancel()
			ent.cancel = nil
		}
		if ent.bmp != nil {
			disposed = append(disposed, ent.bmp)
			ent.bmp = nil
			ent.rgba = nil
		}
		ts.removeEntryLocked(ent)
	}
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
	ts.maxItems = maxItems
	for ts.lru.Len() > ts.maxItems {
		front := ts.lru.Front()
		if front == nil {
			break
		}
		ent := front.Value.(*thumbEntry)
		if ent.cancel != nil {
			ent.cancel()
			ent.cancel = nil
		}
		if ent.bmp != nil {
			disposed = append(disposed, ent.bmp)
			ent.bmp = nil
			ent.rgba = nil
		}
		ts.removeEntryLocked(ent)
	}
	ts.mu.Unlock()
	for _, b := range disposed {
		disposeBitmap(b)
	}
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
		if ent.cancel != nil {
			ent.cancel()
			ent.cancel = nil
		}
		disposed = ent.bmp
		ent.bmp = nil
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
	for _, ent := range ts.entries {
		if ent.cancel != nil {
			ent.cancel()
			ent.cancel = nil
		}
		if ent.bmp != nil {
			disposed = append(disposed, ent.bmp)
			ent.bmp = nil
			ent.rgba = nil
		}
	}
	ts.entries = make(map[string]*thumbEntry, ts.maxItems)
	ts.byRaw = make(map[string]*thumbEntry, ts.maxItems)
	ts.lru.Init()
	ts.mu.Unlock()

	for _, b := range disposed {
		disposeBitmap(b)
	}
}
