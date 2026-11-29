package cache

import (
	"context"
	"sync"

	"aicsiy/internal/decoder"
)

// EntryState describes the lifecycle state of a cached image slot.
type EntryState uint8

const (
	StateEmpty EntryState = iota
	StateLoading
	StateReady
	StateError
)

// Entry holds the decoded asset and error status for a single path.
type Entry struct {
	Path  string
	State EntryState
	Asset *decoder.Asset
	Err   error

	cancel context.CancelFunc
}

// DecodeFunc decodes a file path into an Asset. Defaults to decoder.Decode.
type DecodeFunc func(ctx context.Context, path string) (*decoder.Asset, error)

// RingCache maintains a sliding [i-radius, i+radius] GPU-ready prefetch pool.
// Entries outside the window have their in-flight decodes canceled and their
// assets queued for main-thread cleanup.
type RingCache struct {
	mu      sync.Mutex
	radius  int
	decode  DecodeFunc
	onReady func(path string)
	sem     chan struct{}
	entries map[string]*Entry
	evicted []*decoder.Asset
}

// NewRingCache creates a prefetch cache with sliding radius (e.g. 2 for [i-2, i+2])
// and bounded decode concurrency.
func NewRingCache(radius, maxWorkers int, decode DecodeFunc, onReady func(path string)) *RingCache {
	if radius < 0 {
		radius = 2
	}
	if maxWorkers < 1 {
		maxWorkers = 2
	}
	if decode == nil {
		decode = decoder.Decode
	}
	return &RingCache{
		radius:  radius,
		decode:  decode,
		onReady: onReady,
		sem:     make(chan struct{}, maxWorkers),
		entries: make(map[string]*Entry, 2*radius+2),
	}
}

// Radius returns the prefetch radius.
func (rc *RingCache) Radius() int { return rc.radius }

// SyncWindow updates the active prefetch set to targetPaths (ordered by priority:
// current first, then +1, -1, +2, -2). Any cached or loading paths outside
// targetPaths are canceled and evicted.
func (rc *RingCache) SyncWindow(targetPaths []string) {
	keep := make(map[string]bool, len(targetPaths))
	for _, p := range targetPaths {
		if p != "" {
			keep[p] = true
		}
	}

	rc.mu.Lock()
	for p, entry := range rc.entries {
		if !keep[p] {
			if entry.cancel != nil {
				entry.cancel()
				entry.cancel = nil
			}
			if entry.Asset != nil {
				rc.evicted = append(rc.evicted, entry.Asset)
			}
			delete(rc.entries, p)
		}
	}

	var toStart []string
	for _, p := range targetPaths {
		if p == "" {
			continue
		}
		if _, exists := rc.entries[p]; !exists {
			ctx, cancel := context.WithCancel(context.Background())
			rc.entries[p] = &Entry{
				Path:   p,
				State:  StateLoading,
				cancel: cancel,
			}
			toStart = append(toStart, p)
			go rc.loadAsync(ctx, p)
		}
	}
	rc.mu.Unlock()
	_ = toStart
}

func (rc *RingCache) loadAsync(ctx context.Context, path string) {
	select {
	case rc.sem <- struct{}{}:
		defer func() { <-rc.sem }()
	case <-ctx.Done():
		return
	}
	if ctx.Err() != nil {
		return
	}

	asset, err := rc.decode(ctx, path)

	rc.mu.Lock()
	entry, ok := rc.entries[path]
	if !ok || ctx.Err() != nil {
		// Evicted while decoding
		if asset != nil {
			rc.evicted = append(rc.evicted, asset)
		}
		rc.mu.Unlock()
		return
	}
	entry.cancel = nil
	if err != nil {
		entry.State = StateError
		entry.Err = err
	} else {
		entry.State = StateReady
		entry.Asset = asset
	}
	cb := rc.onReady
	rc.mu.Unlock()

	if cb != nil {
		cb(path)
	}
}

// Get returns a snapshot of the entry for path.
func (rc *RingCache) Get(path string) (EntryState, *decoder.Asset, error) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	e, ok := rc.entries[path]
	if !ok {
		return StateEmpty, nil, nil
	}
	return e.State, e.Asset, e.Err
}

// DrainEvicted closes any evicted assets (such as animated VideoPlayers).
// Must be called on the main UI thread (e.g. at the start of view build).
func (rc *RingCache) DrainEvicted() {
	rc.mu.Lock()
	if len(rc.evicted) == 0 {
		rc.mu.Unlock()
		return
	}
	batch := rc.evicted
	rc.evicted = nil
	rc.mu.Unlock()

	for _, a := range batch {
		a.Close()
	}
}

// Clear cancels all in-flight tasks and queues all assets for eviction.
func (rc *RingCache) Clear() {
	rc.SyncWindow(nil)
}

// Len returns the number of tracked slots in the cache.
func (rc *RingCache) Len() int {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return len(rc.entries)
}
