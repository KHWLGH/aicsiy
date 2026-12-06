package cache

import (
	"context"
	"sync"
	"time"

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

	ctx      context.Context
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
	mu          sync.Mutex
	radius      int
	previewGate chan struct{}
	preview     DecodeFunc
	decode      DecodeFunc
	onReady     func(path string)
	sem            chan struct{}
	entries        map[string]*Entry
	evicted        []*decoder.Asset
	SkipBackground func(path string) bool // Optional guard (e.g. OneDrive cloud placeholders) to skip neighbor prefetch
}

// NewRingCache creates a prefetch cache with sliding radius (e.g. 2 for [i-2, i+2])
// and bounded neighbor decode concurrency, plus an optional fast interim preview hook
// (used exclusively for Camera RAW progressive first-paint before sensor development completes).
func NewRingCache(radius, maxWorkers int, decode DecodeFunc, onReady func(path string), preview ...DecodeFunc) *RingCache {
	if radius < 0 {
		radius = 2
	}
	if maxWorkers < 1 {
		maxWorkers = 2
	}
	if decode == nil {
		decode = decoder.Decode
	}
	var first DecodeFunc
	if len(preview) > 0 {
		first = preview[0]
	}
	return &RingCache{
		preview:     first,
		previewGate: make(chan struct{}, 1),
		radius:      radius,
		decode:      decode,
		onReady:     onReady,
		sem:         make(chan struct{}, maxWorkers),
		entries:     make(map[string]*Entry, 2*radius+2),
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
		ctx         context.Context
		entry       *Entry
		waitCh      <-chan struct{}
		prevStarted <-chan struct{}
		started     chan struct{}
		wantPreview bool
	}
	var firstPaint *Entry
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
				if !existing.promoted && existing.Asset == nil {
					firstPaint = existing
				}
				existing.markPromotedLocked()
				primaryDone = existing.done
			}
		} else {
			ctx, cancel := context.WithCancel(context.Background())
			ent := &Entry{
				Path:     primaryPath,
				State:    StateLoading,
				ctx:      ctx,
				cancel:   cancel,
				done:     make(chan struct{}),
				promote:  make(chan struct{}),
				promoted: true,
			}
			close(ent.promote)
			rc.entries[primaryPath] = ent
			firstPaint = ent
			primaryDone = ent.done
			t := pendingTask{ctx: ctx, entry: ent}
			primaryTask = &t
		}
	}

	var prevStarted <-chan struct{}
	neighborOrder := 0
	for _, p := range targetPaths {
		if p == "" || p == primaryPath {
			continue
		}
		if rc.SkipBackground != nil && rc.SkipBackground(p) {
			// Never trigger background network hydration of cloud-only placeholders (e.g. OneDrive Files On-Demand).
			continue
		}
		if _, exists := rc.entries[p]; !exists {
			ctx, cancel := context.WithCancel(context.Background())
			ent := &Entry{
				Path:    p,
				State:   StateLoading,
				ctx:     ctx,
				cancel:  cancel,
				done:    make(chan struct{}),
				promote: make(chan struct{}),
			}
			rc.entries[p] = ent
			started := make(chan struct{})
			neighborTasks = append(neighborTasks, pendingTask{
				ctx:         ctx,
				entry:       ent,
				waitCh:      primaryDone,
				prevStarted: prevStarted,
				started:     started,
				wantPreview: neighborOrder < 2, // +1 and -1 get instant RAW preview prefetch
			})
			prevStarted = started
			neighborOrder++
		}
	}
	rc.mu.Unlock()

	if firstPaint != nil && rc.preview != nil {
		go rc.loadPreview(firstPaint, true, true)
	}
	if primaryTask != nil {
		go rc.loadAsync(primaryTask.ctx, primaryTask.entry, nil, nil, nil)
	}
	if len(neighborTasks) > 0 {
		for _, t := range neighborTasks {
			t := t
			if t.wantPreview && rc.preview != nil {
				go rc.loadPreview(t.entry, false, false)
			}
			go rc.loadAsync(t.ctx, t.entry, t.waitCh, t.prevStarted, t.started)
		}
	}
}

func (rc *RingCache) loadPreview(target *Entry, notify, primary bool) {
	ctx := target.ctx
	if !primary {
		select {
		case rc.previewGate <- struct{}{}:
			defer func() { <-rc.previewGate }()
		case <-target.promote:
			// Promoted to active image: run immediately without waiting behind another neighbor preview.
		case <-ctx.Done():
			return
		case <-target.done:
			return
		}
	}
	if ctx.Err() != nil {
		return
	}
	img, _ := rc.preview(ctx, target.Path)
	if img == nil {
		return
	}
	rc.mu.Lock()
	current := rc.entries[target.Path] == target && target.State == StateLoading && target.Asset == nil && ctx.Err() == nil
	if current {
		target.Asset = img
	} else {
		rc.evicted = append(rc.evicted, img)
	}
	shouldNotify := current && (notify || target.promoted)
	cb := rc.onReady
	rc.mu.Unlock()
	if shouldNotify && cb != nil {
		cb(target.Path)
	}
}

func (rc *RingCache) loadAsync(ctx context.Context, target *Entry, waitCh, prevStarted <-chan struct{}, started chan struct{}) {
	defer close(target.done)
	signalStarted := func() {
		if started != nil {
			close(started)
			started = nil
		}
	}
	defer signalStarted()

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

	// Preserve strict priority order (+1 before -1 before +2 before -2) when claiming prefetch slots.
	if !isPrimary && prevStarted != nil {
		select {
		case <-prevStarted:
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
		// If a neighbor RAW already has an instant preview ready, briefly yield before starting
		// heavy full-sensor demosaicing so rapid scrubbing never clogs workers with canceled RAWs.
		rc.mu.Lock()
		hasPreview := target.Asset != nil
		rc.mu.Unlock()
		if hasPreview {
			timer := time.NewTimer(110 * time.Millisecond)
			select {
			case <-timer.C:
			case <-target.promote:
				isPrimary = true
			case <-ctx.Done():
				timer.Stop()
				return
			}
			timer.Stop()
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
	signalStarted()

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
	if entry.Asset != nil {
		rc.evicted = append(rc.evicted, entry.Asset)
		entry.Asset = nil
	}
	if entry.cancel != nil {
		entry.cancel()
		entry.cancel = nil
	}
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

// ReplaceAsset swaps the cached decoded asset for path (e.g. when flipping pages on a multi-page TIFF/ICO).
func (rc *RingCache) ReplaceAsset(path string, asset *decoder.Asset) {
	if path == "" || asset == nil {
		return
	}
	rc.mu.Lock()
	if ent, ok := rc.entries[path]; ok {
		if ent.Asset != nil && ent.Asset != asset {
			rc.evicted = append(rc.evicted, ent.Asset)
		}
		ent.State = StateReady
		ent.Asset = asset
		ent.Err = nil
	}
	cb := rc.onReady
	rc.mu.Unlock()
	if cb != nil {
		cb(path)
	}
}

// Invalidate removes a single path from the cache so the next SyncWindow re-decodes it from disk.
func (rc *RingCache) Invalidate(path string) {
	if path == "" {
		return
	}
	rc.mu.Lock()
	if ent, ok := rc.entries[path]; ok {
		if ent.cancel != nil {
			ent.cancel()
			ent.cancel = nil
		}
		if ent.Asset != nil {
			rc.evicted = append(rc.evicted, ent.Asset)
		}
		delete(rc.entries, path)
	}
	rc.mu.Unlock()
}

// Len returns the number of tracked slots in the cache.
func (rc *RingCache) Len() int {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return len(rc.entries)
}
