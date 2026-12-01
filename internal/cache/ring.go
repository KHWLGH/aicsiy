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

	cancel   context.CancelFunc
	done     chan struct{}
	promote  chan struct{}
	promoted bool
}

func (e *Entry) markPromotedLocked() {
	if !e.promoted {
		e.promoted = true
		close(e.promote)
	}
}

// DecodeFunc decodes a file path into an Asset. Defaults to decoder.Decode.
type DecodeFunc func(ctx context.Context, path string) (*decoder.Asset, error)

// RingCache maintains a sliding [i-radius, i+radius] GPU-ready prefetch pool.
// The active primary slot (targetPaths[0]) always executes immediately on an uncontended
// fast lane before neighbor prefetches (+1, -1, +2, -2) consume worker slots.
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
// and bounded neighbor decode concurrency.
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
	var primaryPath string
	for _, p := range targetPaths {
		if p != "" {
			keep[p] = true
			if primaryPath == "" {
				primaryPath = p
			}
		}
	}

	type pendingTask struct {
		ctx    context.Context
		entry  *Entry
		waitCh <-chan struct{}
	}
	var primaryTask *pendingTask
	var neighborTasks []pendingTask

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

	var primaryDone <-chan struct{}
	if primaryPath != "" {
		if existing, ok := rc.entries[primaryPath]; ok {
			if existing.State == StateLoading {
				existing.markPromotedLocked()
				primaryDone = existing.done
			}
		} else {
			ctx, cancel := context.WithCancel(context.Background())
			ent := &Entry{
				Path:     primaryPath,
				State:    StateLoading,
				cancel:   cancel,
				done:     make(chan struct{}),
				promote:  make(chan struct{}),
				promoted: true,
			}
			close(ent.promote)
			rc.entries[primaryPath] = ent
			primaryDone = ent.done
			t := pendingTask{ctx: ctx, entry: ent}
			primaryTask = &t
		}
	}

	for _, p := range targetPaths {
		if p == "" || p == primaryPath {
			continue
		}
		if _, exists := rc.entries[p]; !exists {
			ctx, cancel := context.WithCancel(context.Background())
			ent := &Entry{
				Path:    p,
				State:   StateLoading,
				cancel:  cancel,
				done:    make(chan struct{}),
				promote: make(chan struct{}),
			}
			rc.entries[p] = ent
			neighborTasks = append(neighborTasks, pendingTask{
				ctx:    ctx,
				entry:  ent,
				waitCh: primaryDone,
			})
		}
	}
	rc.mu.Unlock()

	if primaryTask != nil {
		go rc.loadAsync(primaryTask.ctx, primaryTask.entry, nil)
	}
	if len(neighborTasks) > 0 {
		go func(tasks []pendingTask) {
			for _, t := range tasks {
				go rc.loadAsync(t.ctx, t.entry, t.waitCh)
			}
		}(neighborTasks)
	}
}

func (rc *RingCache) loadAsync(ctx context.Context, target *Entry, waitCh <-chan struct{}) {
	defer close(target.done)

	isPrimary := false
	select {
	case <-target.promote:
		isPrimary = true
	default:
	}

	if !isPrimary && waitCh != nil {
		select {
		case <-waitCh:
		case <-target.promote:
			isPrimary = true
		case <-ctx.Done():
			return
		}
	}

	if !isPrimary {
		select {
		case <-target.promote:
			isPrimary = true
		default:
		}
	}

	if !isPrimary {
		select {
		case rc.sem <- struct{}{}:
			defer func() { <-rc.sem }()
		case <-target.promote:
		case <-ctx.Done():
			return
		}
	}

	if ctx.Err() != nil {
		return
	}

	asset, err := rc.decode(ctx, target.Path)

	rc.mu.Lock()
	entry, ok := rc.entries[target.Path]
	if !ok || entry != target || ctx.Err() != nil {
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
		cb(target.Path)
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
