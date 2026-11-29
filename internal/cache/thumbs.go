package cache

import (
	"context"
	"image"
	"sync"

	"aicsiy/internal/decoder"

	"github.com/egoist/mygo/ui"
)

type thumbEntry struct {
	img     *image.NRGBA
	bmp     *ui.Bitmap
	loading bool
	failed  bool
}

// ThumbStore asynchronously loads lightweight thumbnails for the bottom folder filmstrip
// with a bounded in-memory cap so scrolling through large directories stays fast and lean.
type ThumbStore struct {
	mu       sync.Mutex
	entries  map[string]*thumbEntry
	order    []string
	maxItems int
	sem      chan struct{}
	onUpdate func()
}

// NewThumbStore creates an async filmstrip thumbnail cache capped at maxItems.
func NewThumbStore(maxItems int, onUpdate func()) *ThumbStore {
	if maxItems < 12 {
		maxItems = 36
	}
	return &ThumbStore{
		entries:  make(map[string]*thumbEntry, maxItems),
		maxItems: maxItems,
		sem:      make(chan struct{}, 2), // at most 2 background thumb decodes at once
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
			e.img = thumb
			e.loading = false
		}
		return
	}
	ts.evictIfNeededLocked()
	ts.entries[path] = &thumbEntry{img: thumb}
	ts.order = append(ts.order, path)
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

	ts.evictIfNeededLocked()
	ts.entries[path] = &thumbEntry{loading: true}
	ts.order = append(ts.order, path)
	ts.mu.Unlock()

	go func(p string) {
		ts.sem <- struct{}{}
		defer func() { <-ts.sem }()

		asset, err := decoder.Decode(context.Background(), p)
		ts.mu.Lock()
		ent, exists := ts.entries[p]
		if exists {
			ent.loading = false
			if err != nil || asset == nil || asset.Thumb == nil {
				ent.failed = true
			} else {
				ent.img = asset.Thumb
			}
		}
		cb := ts.onUpdate
		ts.mu.Unlock()
		if cb != nil {
			cb()
		}
	}(path)

	return nil
}

func (ts *ThumbStore) evictIfNeededLocked() {
	for len(ts.order) >= ts.maxItems {
		oldest := ts.order[0]
		ts.order = ts.order[1:]
		delete(ts.entries, oldest)
	}
}

// Clear drops all cached filmstrip thumbnails.
func (ts *ThumbStore) Clear() {
	ts.mu.Lock()
	ts.entries = make(map[string]*thumbEntry, ts.maxItems)
	ts.order = ts.order[:0]
	ts.mu.Unlock()
}
