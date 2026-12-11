package cache

import (
	"container/list"
	"context"
	"image"
	"runtime"
	"sync"
	"time"

	"aicsiy/internal/decoder"

	"github.com/egoist/mygo/ui"
)

const cloudSkipRecheckInterval = 5 * time.Second

type thumbEntry struct {
	key            string
	path           string
	img            *image.NRGBA
	bmp            *ui.Bitmap
	loading        bool
	failed         bool
	cloudSkippedAt time.Time
	cancel         context.CancelFunc
	lruElem        *list.Element
}

// ThumbStore asynchronously loads lightweight thumbnails for the bottom folder filmstrip
// with a bounded O(1) LRU in-memory cap so scrolling through large directories stays 120Hz-fast.
type ThumbStore struct {
	mu             sync.Mutex
	entries        map[string]*thumbEntry
	lru            list.List
	maxItems       int
	sem            chan struct{}
	onUpdate       func()
	SkipBackground func(path string) bool // Optional guard (e.g. OneDrive cloud placeholders)
}

// NewThumbStore creates an async filmstrip thumbnail cache capped at maxItems.
func NewThumbStore(maxItems int, onUpdate func()) *ThumbStore {
	if maxItems < 12 {
		maxItems = 36
	}
	return &ThumbStore{
		entries:  make(map[string]*thumbEntry, maxItems),
		maxItems: maxItems,
		sem:      make(chan struct{}, min(max(runtime.GOMAXPROCS(0)/4, 2), 3)),
		onUpdate: onUpdate,
	}
}

// Seed populates a thumbnail directly from an already-decoded RingCache asset (zero disk I/O).
func (ts *ThumbStore) Seed(path string, thumb *image.NRGBA) {
	if path == "" || thumb == nil {
		return
	}
	key := cachePathKey(path)
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if e, ok := ts.entries[key]; ok {
		if e.img == nil {
			if e.cancel != nil {
				e.cancel()
				e.cancel = nil
			}
			e.img = thumb
			e.loading = false
			e.failed = false
			e.cloudSkippedAt = time.Time{}
		}
		ts.touchLRULocked(e)
		return
	}
	ts.evictIfNeededLocked()
	ent := &thumbEntry{key: key, path: path, img: thumb}
	ent.lruElem = ts.lru.PushBack(ent)
	ts.entries[key] = ent
}

// Image returns the cached *image.NRGBA thumbnail for path if already loaded (never blocks or triggers decode).
func (ts *ThumbStore) Image(path string) *image.NRGBA {
	if path == "" {
		return nil
	}
	key := cachePathKey(path)
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if e, ok := ts.entries[key]; ok {
		ts.touchLRULocked(e)
		return e.img
	}
	return nil
}

// Failed reports whether a background thumbnail decode for path permanently failed.
func (ts *ThumbStore) Failed(path string) bool {
	if path == "" {
		return false
	}
	key := cachePathKey(path)
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if e, ok := ts.entries[key]; ok {
		return e.failed && e.img == nil && !e.loading
	}
	return false
}

// PeekBitmap returns a cached thumbnail *ui.Bitmap without triggering any background disk decode.
func (ts *ThumbStore) PeekBitmap(path string) *ui.Bitmap {
	if path == "" {
		return nil
	}
	key := cachePathKey(path)
	ts.mu.Lock()
	defer ts.mu.Unlock()
	e, ok := ts.entries[key]
	if !ok {
		return nil
	}
	ts.touchLRULocked(e)
	if e.bmp != nil {
		return e.bmp
	}
	if e.img != nil {
		e.bmp = ui.NewBitmap(e.img)
		return e.bmp
	}
	return nil
}

// Bitmap returns a ready GPU-friendly *ui.Bitmap for path, or triggers an async background decode
// and returns nil until ready. Must be called from the UI thread.
func (ts *ThumbStore) Bitmap(path string) *ui.Bitmap {
	if path == "" {
		return nil
	}

	key := cachePathKey(path)
	ts.mu.Lock()
	e, ok := ts.entries[key]
	if ok {
		// Pure in-memory TTL check (zero UI-thread filesystem I/O): once cooldown expires, drop the
		// placeholder slot so the background worker re-checks hydration asynchronously.
		if !e.cloudSkippedAt.IsZero() && e.img == nil && !e.loading {
			if time.Since(e.cloudSkippedAt) < cloudSkipRecheckInterval {
				ts.mu.Unlock()
				return nil
			}
			e.cloudSkippedAt = time.Time{}
			ts.removeEntryLocked(e)
		} else {
			ts.touchLRULocked(e)
			if e.bmp != nil {
				ts.mu.Unlock()
				return e.bmp
			}
			if e.img != nil {
				e.bmp = ui.NewBitmap(e.img)
				bmp := e.bmp
				ts.mu.Unlock()
				return bmp
			}
			ts.mu.Unlock()
			return nil
		}
	}

	skipBg := ts.SkipBackground
	ts.evictIfNeededLocked()
	ctx, cancel := context.WithCancel(context.Background())
	entry := &thumbEntry{key: key, path: path, loading: true, cancel: cancel}
	entry.lruElem = ts.lru.PushBack(entry)
	ts.entries[key] = entry
	ts.mu.Unlock()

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
		ts.mu.Lock()
		ent, exists := ts.entries[k]
		updated := false
		if exists && ent == target && ent.loading && ctx.Err() == nil {
			ent.loading = false
			ent.cancel = nil
			if err != nil || thumb == nil {
				ent.failed = true
			} else {
				ent.img = thumb
			}
			updated = true
		}
		cb := ts.onUpdate
		ts.mu.Unlock()
		if updated && cb != nil {
			cb()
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
}

func (ts *ThumbStore) evictIfNeededLocked() {
	for ts.lru.Len() >= ts.maxItems {
		front := ts.lru.Front()
		if front == nil {
			break
		}
		ent := front.Value.(*thumbEntry)
		if ent.cancel != nil {
			ent.cancel()
		}
		ts.removeEntryLocked(ent)
	}
}

// Invalidate removes and cancels a single cached thumbnail entry for path.
func (ts *ThumbStore) Invalidate(path string) {
	if path == "" {
		return
	}
	key := cachePathKey(path)
	ts.mu.Lock()
	if ent, ok := ts.entries[key]; ok {
		if ent.cancel != nil {
			ent.cancel()
		}
		ts.removeEntryLocked(ent)
	}
	ts.mu.Unlock()
}

// Clear drops all cached filmstrip thumbnails.
func (ts *ThumbStore) Clear() {
	ts.mu.Lock()
	for _, ent := range ts.entries {
		if ent.cancel != nil {
			ent.cancel()
		}
	}
	ts.entries = make(map[string]*thumbEntry, ts.maxItems)
	ts.lru.Init()
	ts.mu.Unlock()
}
