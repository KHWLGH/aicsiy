package cache

import (
	"context"
	"sync"
	"time"

	"aicsiy/internal/decoder"
	"aicsiy/internal/platform"
)

func cachePathKey(path string) string {
	return platform.PathKey(path)
}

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

	key       string
	ctx       context.Context
	cancel    context.CancelFunc
	done      chan struct{}
	promote   chan struct{}
	promoted  bool
	bgChecked bool
	yielding  bool
	decoding  bool
}

func (e *Entry) markPromotedLocked() {
	if !e.promoted {
		e.promoted = true
		close(e.promote)
	}
}

// DecodeFunc decodes a file path into an Asset. Defaults to decoder.Decode.
type DecodeFunc func(ctx context.Context, path string) (*decoder.Asset, error)

// DefaultMaxCacheBytes caps total RingCache retained memory safely beneath GOMEMLIMIT (768 MiB)
// while keeping 3-6+ high-resolution photos cache-resident for instant 0ms stepping.
const DefaultMaxCacheBytes int64 = 384 << 20

// primaryFastLaneCap bounds concurrent active-image decodes during rapid key-hold scrubbing so
// canceled non-abortable decodes never cause 10-way CPU/RAM storms while keeping latest image fast.
const primaryFastLaneCap = 2

// RingCache maintains a sliding prefetch pool bounded by both slot count and an adaptive byte budget
// with in-flight byte reservation. The active primary slot (targetPaths[0]) runs on a dedicated
// bounded fast lane and dynamically gates background neighbor workers whenever it is loading.
type RingCache struct {
	mu             sync.RWMutex
	cond           *sync.Cond
	radius         int
	maxBytes       int64
	maxWorkers     int
	activeWorkers  int
	inflightBytes  int64
	estBytesAvg    int64
	windowOrder    []string // normalized cache keys in priority order (primary first)
	lastPrimaryKey string
	budgetEvicted  map[string]bool // neighbors already evicted for budget under current primary
	previewGate    chan struct{}
	primarySem     chan struct{}
	preview        DecodeFunc
	decode         DecodeFunc
	onReady        func(path string)
	entries        map[string]*Entry
	byRaw          map[string]*Entry // exact path fast-path for zero-alloc Get() hits
	evicted        []*decoder.Asset
	SkipBackground func(path string) bool // Optional guard (e.g. OneDrive cloud placeholders) to skip neighbor prefetch
}

// NewRingCache creates a prefetch cache with sliding radius (e.g. 2)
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
	capHint := 2*radius + 2
	rc := &RingCache{
		preview:       first,
		previewGate:   make(chan struct{}, 1),
		primarySem:    make(chan struct{}, primaryFastLaneCap),
		radius:        radius,
		maxBytes:      DefaultMaxCacheBytes,
		maxWorkers:    maxWorkers,
		budgetEvicted: make(map[string]bool),
		decode:        decode,
		onReady:       onReady,
		entries:       make(map[string]*Entry, capHint),
		byRaw:         make(map[string]*Entry, capHint),
	}
	rc.cond = sync.NewCond(&rc.mu)
	return rc
}

func (rc *RingCache) putEntryLocked(ent *Entry) {
	if old, ok := rc.entries[ent.key]; ok {
		if rc.byRaw[old.Path] == old {
			delete(rc.byRaw, old.Path)
		}
	}
	rc.entries[ent.key] = ent
	if ent.Path != "" {
		rc.byRaw[ent.Path] = ent
	}
}

func (rc *RingCache) deleteEntryLocked(key string) {
	if ent, ok := rc.entries[key]; ok {
		delete(rc.entries, key)
		if rc.byRaw[ent.Path] == ent {
			delete(rc.byRaw, ent.Path)
		}
	}
}

func (rc *RingCache) recordDecodedSizeLocked(bytes int64) {
	if bytes <= 0 {
		return
	}
	if rc.estBytesAvg <= 0 {
		rc.estBytesAvg = bytes
		return
	}
	if bytes < rc.estBytesAvg/2 {
		// Decay quickly when stepping from huge HDR/EXR/panoramas back to regular photos.
		rc.estBytesAvg = (rc.estBytesAvg + 7*bytes) / 8
	} else {
		rc.estBytesAvg = (rc.estBytesAvg + 3*bytes) / 4
	}
}

func (rc *RingCache) estimateNextLocked() int64 {
	return rc.estBytesAvg
}

func (rc *RingCache) isPrimaryLoadingLocked() bool {
	if rc.lastPrimaryKey == "" {
		return false
	}
	ent, ok := rc.entries[rc.lastPrimaryKey]
	return ok && ent.State == StateLoading
}

// hasHigherPriorityReadyLocked reports whether any higher-priority neighbor in windowOrder
// has already finished its SkipBackground check and is waiting to claim a worker slot.
// Entries still running SkipBackground or yielding for RAW preview never head-of-line block
// ready local neighbors.
func (rc *RingCache) hasHigherPriorityReadyLocked(key string) bool {
	for i := 1; i < len(rc.windowOrder); i++ {
		k := rc.windowOrder[i]
		if k == key {
			return false
		}
		if ent, ok := rc.entries[k]; ok && ent.State == StateLoading && ent.bgChecked && !ent.yielding && !ent.decoding && !ent.promoted {
			return true
		}
	}
	return false
}

// closeDetachedAsset immediately closes an unpublished non-Player asset off the UI thread so
// cancelled or budget-rejected decodes never pin RAM in rc.evicted while the app is idle.
func (rc *RingCache) closeDetachedAsset(a *decoder.Asset) {
	if a == nil {
		return
	}
	if a.Player == nil {
		a.Close()
		return
	}
	rc.mu.Lock()
	rc.evicted = append(rc.evicted, a)
	rc.mu.Unlock()
}

// SetMaxBytes updates the soft byte budget enforced across cached neighbor slots (<=0 disables the byte cap).
func (rc *RingCache) SetMaxBytes(limit int64) {
	rc.mu.Lock()
	if limit <= 0 || limit > rc.maxBytes {
		clear(rc.budgetEvicted)
	}
	rc.maxBytes = limit
	rc.enforceByteBudgetLocked(nil)
	rc.cond.Broadcast()
	rc.mu.Unlock()
}

// TotalBytes returns the estimated bytes currently held across all ready/preview entries.
func (rc *RingCache) TotalBytes() int64 {
	rc.mu.RLock()
	defer rc.mu.RUnlock()
	return rc.totalBytesLocked()
}

// InFlightBytes returns the estimated bytes currently reserved by active in-flight decodes.
func (rc *RingCache) InFlightBytes() int64 {
	rc.mu.RLock()
	defer rc.mu.RUnlock()
	return rc.inflightBytes
}

func (rc *RingCache) totalBytesLocked() int64 {
	var total int64
	for _, ent := range rc.entries {
		if ent.Asset != nil {
			total += ent.Asset.EstimatedBytes()
		}
	}
	return total
}

// enforceByteBudgetLocked trims lowest-priority cached neighbors whenever total retained bytes
// exceed maxBytes, always preserving the active primary slot (windowOrder[0]).
// If fresh is non-nil and gets evicted immediately before becoming visible to any caller, it is
// omitted from rc.evicted and evictedFresh is returned true so the caller can close it off-UI-thread.
func (rc *RingCache) enforceByteBudgetLocked(fresh *decoder.Asset) (evictedFresh bool) {
	if rc.maxBytes <= 0 || len(rc.entries) <= 1 {
		return false
	}
	total := rc.totalBytesLocked()
	if total <= rc.maxBytes {
		return false
	}
	primary := ""
	if len(rc.windowOrder) > 0 {
		primary = rc.windowOrder[0]
	}
	// Evict in reverse window priority order (furthest neighbor first).
	for i := len(rc.windowOrder) - 1; i >= 1 && total > rc.maxBytes; i-- {
		k := rc.windowOrder[i]
		if k == "" || k == primary {
			continue
		}
		if ent, ok := rc.entries[k]; ok {
			if ent.cancel != nil {
				ent.cancel()
				ent.cancel = nil
			}
			if ent.Asset != nil {
				total -= ent.Asset.EstimatedBytes()
				if fresh != nil && ent.Asset == fresh {
					evictedFresh = true
				} else {
					rc.evicted = append(rc.evicted, ent.Asset)
				}
				ent.Asset = nil
			}
			rc.deleteEntryLocked(k)
			if rc.budgetEvicted == nil {
				rc.budgetEvicted = make(map[string]bool)
			}
			rc.budgetEvicted[k] = true
		}
	}
	return evictedFresh
}

// Radius returns the prefetch radius.
func (rc *RingCache) Radius() int { return rc.radius }

// SyncWindow updates the active prefetch set to targetPaths (ordered by priority:
// current first, then +1, +2, -1). Any cached or loading paths outside
// targetPaths are canceled and evicted.
func (rc *RingCache) SyncWindow(targetPaths []string) {
	keep := make(map[string]bool, len(targetPaths))
	orderedKeys := make([]string, 0, len(targetPaths))
	orderedPaths := make([]string, 0, len(targetPaths))
	var primaryPath, primaryKey string
	for _, p := range targetPaths {
		if p == "" {
			continue
		}
		k := cachePathKey(p)
		if keep[k] {
			continue
		}
		keep[k] = true
		orderedKeys = append(orderedKeys, k)
		orderedPaths = append(orderedPaths, p)
		if primaryKey == "" {
			primaryPath = p
			primaryKey = k
		}
	}

	type pendingTask struct {
		ctx         context.Context
		entry       *Entry
		wantPreview bool
	}
	var firstPaint *Entry
	var primaryTask *pendingTask
	var neighborTasks []pendingTask

	rc.mu.Lock()
	if primaryKey != rc.lastPrimaryKey {
		rc.lastPrimaryKey = primaryKey
		clear(rc.budgetEvicted)
	}
	rc.windowOrder = append(rc.windowOrder[:0], orderedKeys...)
	for k, entry := range rc.entries {
		if !keep[k] {
			if entry.cancel != nil {
				entry.cancel()
				entry.cancel = nil
			}
			if entry.Asset != nil {
				rc.evicted = append(rc.evicted, entry.Asset)
			}
			rc.deleteEntryLocked(k)
		}
	}
	rc.enforceByteBudgetLocked(nil)

	if primaryKey != "" {
		if existing, ok := rc.entries[primaryKey]; ok {
			if existing.State == StateLoading {
				if !existing.promoted && existing.Asset == nil {
					firstPaint = existing
				}
				existing.markPromotedLocked()
			}
		} else {
			ctx, cancel := context.WithCancel(context.Background())
			ent := &Entry{
				Path:      primaryPath,
				key:       primaryKey,
				State:     StateLoading,
				ctx:       ctx,
				cancel:    cancel,
				done:      make(chan struct{}),
				promote:   make(chan struct{}),
				promoted:  true,
				bgChecked: true,
			}
			close(ent.promote)
			rc.putEntryLocked(ent)
			firstPaint = ent
			t := pendingTask{ctx: ctx, entry: ent}
			primaryTask = &t
		}
	}

	neighborOrder := 0
	budgetAlreadyFull := rc.maxBytes > 0 && rc.totalBytesLocked()+rc.inflightBytes >= rc.maxBytes
	skipBg := rc.SkipBackground
	for i, k := range orderedKeys {
		if k == "" || k == primaryKey {
			continue
		}
		if budgetAlreadyFull || rc.budgetEvicted[k] {
			// Already at/over byte budget or previously evicted under current primary: do not thrash.
			continue
		}
		if _, exists := rc.entries[k]; !exists {
			ctx, cancel := context.WithCancel(context.Background())
			ent := &Entry{
				Path:      orderedPaths[i],
				key:       k,
				State:     StateLoading,
				ctx:       ctx,
				cancel:    cancel,
				done:      make(chan struct{}),
				promote:   make(chan struct{}),
				bgChecked: skipBg == nil,
			}
			rc.putEntryLocked(ent)
			neighborTasks = append(neighborTasks, pendingTask{
				ctx:         ctx,
				entry:       ent,
				wantPreview: neighborOrder < 2, // +1 and next neighbor get instant RAW preview prefetch
			})
			neighborOrder++
		}
	}
	rc.cond.Broadcast()
	rc.mu.Unlock()

	if firstPaint != nil && rc.preview != nil {
		go rc.loadPreview(firstPaint, true, true, nil)
	}
	if primaryTask != nil {
		go rc.loadAsync(primaryTask.ctx, primaryTask.entry, nil)
	}
	if len(neighborTasks) > 0 {
		for _, t := range neighborTasks {
			t := t
			if t.wantPreview && rc.preview != nil {
				go rc.loadPreview(t.entry, false, false, skipBg)
			}
			go rc.loadAsync(t.ctx, t.entry, skipBg)
		}
	}
}

func (rc *RingCache) loadPreview(target *Entry, notify, primary bool, skipBg func(string) bool) {
	ctx := target.ctx
	if !primary {
		select {
		case rc.previewGate <- struct{}{}:
			defer func() { <-rc.previewGate }()
		case <-target.promote:
			primary = true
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
	if !primary && skipBg != nil && skipBg(target.Path) {
		select {
		case <-target.promote:
			primary = true
		default:
			return
		}
	}
	img, _ := rc.preview(ctx, target.Path)
	if img == nil {
		return
	}
	rc.mu.Lock()
	current := rc.entries[target.key] == target && target.State == StateLoading && target.Asset == nil && ctx.Err() == nil
	if current {
		target.Asset = img
	}
	shouldNotify := current && (notify || target.promoted)
	cb := rc.onReady
	rc.mu.Unlock()
	if !current {
		rc.closeDetachedAsset(img)
		return
	}
	if shouldNotify && cb != nil {
		cb(target.Path)
	}
}

func (rc *RingCache) loadAsync(ctx context.Context, target *Entry, skipBg func(string) bool) {
	defer close(target.done)

	isPrimary := false
	select {
	case <-target.promote:
		isPrimary = true
	default:
	}

	// Run cloud-placeholder check off-lock and in parallel across neighbors so a slow
	// OneDrive/SMB GetFileAttributesW stat never head-of-line blocks local neighbors.
	if !isPrimary && skipBg != nil {
		if ctx.Err() != nil {
			return
		}
		skipped := skipBg(target.Path)
		rc.mu.Lock()
		if target.promoted {
			isPrimary = true
			target.bgChecked = true
			rc.cond.Broadcast()
			rc.mu.Unlock()
		} else if skipped {
			if rc.entries[target.key] == target {
				if target.Asset != nil {
					rc.evicted = append(rc.evicted, target.Asset)
					target.Asset = nil
				}
				rc.deleteEntryLocked(target.key)
				rc.cond.Broadcast()
			}
			rc.mu.Unlock()
			return
		} else {
			target.bgChecked = true
			rc.cond.Broadcast()
			rc.mu.Unlock()
		}
	}

	var reserved int64
	var usedNeighborSlot bool
	defer func() {
		if reserved > 0 || usedNeighborSlot {
			rc.mu.Lock()
			if reserved > 0 {
				rc.inflightBytes -= reserved
				reserved = 0
			}
			if usedNeighborSlot {
				rc.activeWorkers--
				usedNeighborSlot = false
			}
			rc.cond.Broadcast()
			rc.mu.Unlock()
		}
	}()

	didRawYield := false
	rc.mu.Lock()
	for {
		if ctx.Err() != nil || rc.entries[target.key] != target {
			rc.mu.Unlock()
			return
		}
		if target.promoted {
			isPrimary = true
			break
		}
		// Dynamic primary-first gate: always yield whenever the active primary slot is loading.
		if rc.isPrimaryLoadingLocked() {
			rc.cond.Wait()
			continue
		}
		// If a neighbor RAW already has an instant preview ready, briefly yield before starting
		// heavy full-sensor demosaicing so rapid scrubbing never clogs workers with canceled RAWs.
		if target.Asset != nil && !didRawYield {
			didRawYield = true
			target.yielding = true
			rc.cond.Broadcast()
			rc.mu.Unlock()
			timer := time.NewTimer(110 * time.Millisecond)
			select {
			case <-timer.C:
			case <-target.promote:
			case <-ctx.Done():
				timer.Stop()
				rc.mu.Lock()
				target.yielding = false
				rc.cond.Broadcast()
				rc.mu.Unlock()
				return
			}
			timer.Stop()
			rc.mu.Lock()
			target.yielding = false
			rc.cond.Broadcast()
			continue
		}
		// Pre-flight byte reservation check: prevent concurrent neighbor workers from stampeding past maxBytes.
		est := rc.estimateNextLocked()
		if rc.maxBytes > 0 {
			cached := rc.totalBytesLocked()
			used := cached + rc.inflightBytes
			if used >= rc.maxBytes || (est > 0 && used+est > rc.maxBytes) {
				// If in-flight decodes could settle smaller and leave headroom, wait for them first.
				if rc.inflightBytes > 0 && cached+est <= rc.maxBytes {
					rc.cond.Wait()
					continue
				}
				if target.Asset != nil {
					rc.evicted = append(rc.evicted, target.Asset)
					target.Asset = nil
				}
				rc.deleteEntryLocked(target.key)
				if rc.budgetEvicted == nil {
					rc.budgetEvicted = make(map[string]bool)
				}
				rc.budgetEvicted[target.key] = true
				rc.cond.Broadcast()
				rc.mu.Unlock()
				return
			}
		}
		// Enforce neighbor concurrency cap and strict window priority order among ready neighbors.
		if rc.activeWorkers >= rc.maxWorkers || rc.hasHigherPriorityReadyLocked(target.key) {
			rc.cond.Wait()
			continue
		}
		rc.activeWorkers++
		usedNeighborSlot = true
		reserved = est
		rc.inflightBytes += reserved
		target.decoding = true
		rc.cond.Broadcast()
		break
	}

	if isPrimary {
		rc.mu.Unlock()
		// Bounded primary fast-lane (2 slots): rapid scrubbing stays fast for the latest image
		// without spawning 6+ simultaneous dead native decodes.
		select {
		case rc.primarySem <- struct{}{}:
			defer func() { <-rc.primarySem }()
		case <-ctx.Done():
			return
		}
		rc.mu.Lock()
		if ctx.Err() != nil || rc.entries[target.key] != target {
			rc.mu.Unlock()
			return
		}
		est := rc.estimateNextLocked()
		reserved = est
		rc.inflightBytes += reserved
		target.decoding = true
		rc.cond.Broadcast()
	}
	rc.mu.Unlock()

	if ctx.Err() != nil {
		return
	}

	asset, err := rc.decode(ctx, target.Path)

	rc.mu.Lock()
	if reserved > 0 {
		rc.inflightBytes -= reserved
		reserved = 0
	}
	if usedNeighborSlot {
		rc.activeWorkers--
		usedNeighborSlot = false
	}
	entry, ok := rc.entries[target.key]
	if !ok || entry != target || ctx.Err() != nil {
		rc.cond.Broadcast()
		rc.mu.Unlock()
		rc.closeDetachedAsset(asset)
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
	var evictedFresh bool
	if err != nil {
		entry.State = StateError
		entry.Err = err
	} else {
		entry.State = StateReady
		entry.Asset = asset
		if asset != nil {
			rc.recordDecodedSizeLocked(asset.EstimatedBytes())
		}
		evictedFresh = rc.enforceByteBudgetLocked(asset)
	}
	stillCached := rc.entries[target.key] == target
	cb := rc.onReady
	rc.cond.Broadcast()
	rc.mu.Unlock()

	if evictedFresh {
		rc.closeDetachedAsset(asset)
	}
	if stillCached && cb != nil {
		cb(target.Path)
	}
}

// Get returns a snapshot of the entry for path using a lock-shared zero-alloc fast path on exact hits.
func (rc *RingCache) Get(path string) (EntryState, *decoder.Asset, error) {
	if path == "" {
		return StateEmpty, nil, nil
	}
	rc.mu.RLock()
	if e, ok := rc.byRaw[path]; ok {
		st, ast, err := e.State, e.Asset, e.Err
		rc.mu.RUnlock()
		return st, ast, err
	}
	rc.mu.RUnlock()

	key := cachePathKey(path)
	rc.mu.RLock()
	e, ok := rc.entries[key]
	if !ok {
		rc.mu.RUnlock()
		return StateEmpty, nil, nil
	}
	st, ast, err := e.State, e.Asset, e.Err
	rc.mu.RUnlock()
	return st, ast, err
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

// TrimTo evicts all cached and loading entries except keepPath (if non-empty),
// canceling in-flight neighbor decodes without starting new loads.
func (rc *RingCache) TrimTo(keepPath string) {
	if keepPath == "" {
		rc.Clear()
		return
	}
	keepKey := cachePathKey(keepPath)
	rc.mu.Lock()
	clear(rc.budgetEvicted)
	for k, ent := range rc.entries {
		if k == keepKey {
			continue
		}
		if ent.cancel != nil {
			ent.cancel()
			ent.cancel = nil
		}
		if ent.Asset != nil {
			rc.evicted = append(rc.evicted, ent.Asset)
		}
		rc.deleteEntryLocked(k)
	}
	if _, kept := rc.entries[keepKey]; kept {
		rc.windowOrder = append(rc.windowOrder[:0], keepKey)
		rc.lastPrimaryKey = keepKey
	} else {
		rc.windowOrder = rc.windowOrder[:0]
		rc.lastPrimaryKey = ""
	}
	rc.cond.Broadcast()
	rc.mu.Unlock()
}

// Clear cancels all in-flight tasks and queues all assets for eviction.
func (rc *RingCache) Clear() {
	rc.SyncWindow(nil)
}

// InvalidateSDR evicts only cached SDR entries (preserving decoded HDR assets) so
// enabling the FP16 scRGB swap chain on the first HDR image never forces a double-decode.
func (rc *RingCache) InvalidateSDR() {
	rc.mu.Lock()
	clear(rc.budgetEvicted)
	for k, ent := range rc.entries {
		if ent.Asset != nil && ent.Asset.IsHDR() {
			continue
		}
		if ent.cancel != nil {
			ent.cancel()
			ent.cancel = nil
		}
		if ent.Asset != nil {
			rc.evicted = append(rc.evicted, ent.Asset)
		}
		rc.deleteEntryLocked(k)
	}
	rc.cond.Broadcast()
	rc.mu.Unlock()
}

// ReplaceAsset swaps the cached decoded asset for path (e.g. when flipping pages on a multi-page TIFF/ICO).
func (rc *RingCache) ReplaceAsset(path string, asset *decoder.Asset) {
	if asset == nil {
		return
	}
	if path == "" {
		rc.closeDetachedAsset(asset)
		return
	}
	key := cachePathKey(path)
	rc.mu.Lock()
	ent, ok := rc.entries[key]
	if !ok {
		rc.mu.Unlock()
		rc.closeDetachedAsset(asset)
		return
	}
	if ent.cancel != nil {
		ent.cancel()
		ent.cancel = nil
	}
	if ent.Asset != nil && ent.Asset != asset {
		rc.evicted = append(rc.evicted, ent.Asset)
	}
	ent.State = StateReady
	ent.Asset = asset
	ent.Err = nil
	rc.recordDecodedSizeLocked(asset.EstimatedBytes())
	evictedFresh := rc.enforceByteBudgetLocked(asset)
	stillCached := rc.entries[key] == ent
	cb := rc.onReady
	rc.cond.Broadcast()
	rc.mu.Unlock()
	if evictedFresh {
		rc.closeDetachedAsset(asset)
	}
	if stillCached && cb != nil {
		cb(path)
	}
}

func (rc *RingCache) RenameReady(oldPath, newPath string) {
	oldKey, newKey := cachePathKey(oldPath), cachePathKey(newPath)
	rc.mu.Lock()
	defer rc.mu.Unlock()
	entry := rc.entries[oldKey]
	if entry == nil || entry.State != StateReady || entry.Asset == nil {
		return
	}
	if oldKey != newKey {
		delete(rc.budgetEvicted, newKey)
		if existing := rc.entries[newKey]; existing != nil {
			if existing.cancel != nil {
				existing.cancel()
				existing.cancel = nil
			}
			if existing.Asset != nil && existing.Asset != entry.Asset {
				rc.evicted = append(rc.evicted, existing.Asset)
			}
			rc.deleteEntryLocked(newKey)
		}
	}
	rc.deleteEntryLocked(oldKey)
	entry.Asset.Path = newPath
	rc.putEntryLocked(&Entry{Path: newPath, key: newKey, State: StateReady, Asset: entry.Asset, bgChecked: true})
	rc.cond.Broadcast()
}

// Invalidate removes a single path from the cache so the next SyncWindow re-decodes it from disk.
func (rc *RingCache) Invalidate(path string) {
	if path == "" {
		return
	}
	key := cachePathKey(path)
	rc.mu.Lock()
	delete(rc.budgetEvicted, key)
	if ent, ok := rc.entries[key]; ok {
		if ent.cancel != nil {
			ent.cancel()
			ent.cancel = nil
		}
		if ent.Asset != nil {
			rc.evicted = append(rc.evicted, ent.Asset)
		}
		rc.deleteEntryLocked(key)
		rc.cond.Broadcast()
	}
	rc.mu.Unlock()
}

// Len returns the number of tracked slots in the cache.
func (rc *RingCache) Len() int {
	rc.mu.RLock()
	defer rc.mu.RUnlock()
	return len(rc.entries)
}
