package cache

import (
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
	img            *image.NRGBA
	bmp            *ui.Bitmap
	loading        bool
	failed         bool
	cloudSkippedAt time.Time
	cancel         context.CancelFunc
}

// ThumbStore asynchronously loads lightweight thumbnails for the bottom folder filmstrip
// with a bounded in-memory cap so scrolling through large directories stays fast and lean.
type ThumbStore struct {
	mu             sync.Mutex
	entries        map[string]*thumbEntry
	order          []string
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
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if e, ok := ts.entries[path]; ok {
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
		ts.touchLRULocked(path)
		return
	}
	ts.evictIfNeededLocked()
	ts.entries[path] = &thumbEntry{img: thumb}
	ts.order = append(ts.order, path)
}

// Image returns the cached *image.NRGBA thumbnail for path if already loaded (never blocks or triggers decode).
func (ts *ThumbStore) Image(path string) *image.NRGBA {
	if path == "" {
		return nil
	}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if e, ok := ts.entries[path]; ok {
		ts.touchLRULocked(path)
		return e.img
	}
	return nil
}

// Failed reports whether a background thumbnail decode for path permanently failed.
func (ts *ThumbStore) Failed(path string) bool {
	if path == "" {
		return false
	}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if e, ok := ts.entries[path]; ok {
		return e.failed && e.img == nil && !e.loading
	}
	return false
}

// PeekBitmap returns a GPU-ready *ui.Bitmap if already cached without scheduling a new background decode.
func (ts *ThumbStore) PeekBitmap(path string) *ui.Bitmap {
	if path == "" {
		return nil
	}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	e, ok := ts.entries[path]
	if !ok {
		return nil
	}
	ts.touchLRULocked(path)
	if e.bmp != nil {
		return e.bmp
	}
	if e.img != nil {
		e.bmp = ui.NewBitmap(e.img)
		return e.bmp
	}
	return nil
}

// Bitmap returns a GPU-ready *ui.Bitmap on the main UI thread if available, or schedules
// a background thumbnail decode and returns nil until ready.
func (ts *ThumbStore) Bitmap(path string) *ui.Bitmap {
	if path == "" {
		return nil
	}
	ts.mu.Lock()
	e, ok := ts.entries[path]
	if ok {
		// If a previously cloud-only placeholder cooled down, re-check whether OneDrive hydrated it!
		if !e.cloudSkippedAt.IsZero() && e.img == nil && !e.loading {
			if time.Since(e.cloudSkippedAt) < cloudSkipRecheckInterval {
				ts.mu.Unlock()
				return nil
			}
			if ts.SkipBackground != nil && ts.SkipBackground(path) {
				e.cloudSkippedAt = time.Now()
				ts.mu.Unlock()
				return nil
			}
			// File is now locally hydrated -> promote to normal thumbnail decode.
			e.cloudSkippedAt = time.Time{}
			delete(ts.entries, path)
			ts.removeFromOrderLocked(path)
		} else {
			ts.touchLRULocked(path)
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

	if ts.SkipBackground != nil && ts.SkipBackground(path) {
		// Record a TTL-bounded placeholder slot so Gallery/Filmstrip never triggers mass OneDrive downloads,
		// while still recovering automatically once the user hydrates the file locally.
		ts.evictIfNeededLocked()
		ts.entries[path] = &thumbEntry{cloudSkippedAt: time.Now()}
		ts.order = append(ts.order, path)
		ts.mu.Unlock()
		return nil
	}

	ts.evictIfNeededLocked()
	ctx, cancel := context.WithCancel(context.Background())
	entry := &thumbEntry{loading: true, cancel: cancel}
	ts.entries[path] = entry
	ts.order = append(ts.order, path)
	ts.mu.Unlock()

	go func(p string, ctx context.Context, target *thumbEntry) {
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
		ent, exists := ts.entries[p]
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
	}(path, ctx, entry)

	return nil
}

func (ts *ThumbStore) touchLRULocked(path string) {
	n := len(ts.order)
	if n <= 1 || ts.order[n-1] == path {
		return
	}
	for i := n - 2; i >= 0; i-- {
		if ts.order[i] == path {
			copy(ts.order[i:], ts.order[i+1:])
			ts.order[n-1] = path
			return
		}
	}
}

func (ts *ThumbStore) removeFromOrderLocked(path string) {
	for i, p := range ts.order {
		if p == path {
			ts.order = append(ts.order[:i], ts.order[i+1:]...)
			return
		}
	}
}

func (ts *ThumbStore) evictIfNeededLocked() {
	for len(ts.order) >= ts.maxItems {
		oldest := ts.order[0]
		ts.order = ts.order[1:]
		if ent, ok := ts.entries[oldest]; ok && ent.cancel != nil {
			ent.cancel()
		}
		delete(ts.entries, oldest)
	}
}

// Invalidate removes and cancels a single cached thumbnail entry for path.
func (ts *ThumbStore) Invalidate(path string) {
	if path == "" {
		return
	}
	ts.mu.Lock()
	if ent, ok := ts.entries[path]; ok {
		if ent.cancel != nil {
			ent.cancel()
		}
		delete(ts.entries, path)
	}
	for i, p := range ts.order {
		if p == path {
			ts.order = append(ts.order[:i], ts.order[i+1:]...)
			break
		}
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
	ts.order = ts.order[:0]
	ts.mu.Unlock()
}
