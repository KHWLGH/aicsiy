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

	key                 string
	ctx                 context.Context
	cancel              context.CancelFunc
	done                chan struct{}
	promote             chan struct{}
	promoted            bool
	bgChecked           bool
	previewDone         bool
	previewStarted      bool
	yielding            bool
	decoding            bool
	upgrading           bool
	upgradeDecoding     bool
	upgradeGen          uint64
	upgradeCancel       context.CancelFunc
	upgradeUrgent       chan struct{}
	upgradeUrgentClosed bool
	fullResRequested    bool
}

func (e *Entry) markPromotedLocked() {
	if !e.promoted {
		e.promoted = true
		close(e.promote)
	}
}

func (e *Entry) cancelUpgradeLocked() {
	if e.upgradeCancel != nil {
		e.upgradeCancel()
		e.upgradeCancel = nil
	}
	e.upgradeGen++
	e.upgrading = false
	e.upgradeDecoding = false
	e.upgradeUrgent = nil
	e.upgradeUrgentClosed = false
}

func (e *Entry) cancelAllLocked() {
	if e.cancel != nil {
		e.cancel()
		e.cancel = nil
	}
	e.cancelUpgradeLocked()
}

func (e *Entry) markUpgradeUrgentLocked() {
	if e.upgradeUrgent != nil && !e.upgradeUrgentClosed {
		e.upgradeUrgentClosed = true
		close(e.upgradeUrgent)
	}
}

// DecodeFunc decodes a file path into an Asset. Defaults to decoder.Decode.
type DecodeFunc func(ctx context.Context, path string) (*decoder.Asset, error)

// FitDecodeFunc decodes a scaled screen-fit proxy Asset (<= maxSide) for background neighbors.
type FitDecodeFunc func(ctx context.Context, path string, maxSide int) (*decoder.Asset, error)

const (
	fitProxyUpgradeDebounce    = 90 * time.Millisecond
	rawFitProxyUpgradeDebounce = 150 * time.Millisecond
)

// DefaultMaxCacheBytes caps total RingCache retained memory safely beneath GOMEMLIMIT (384 MiB).
// With FitProxy neighbor prefetch (~10-23 MiB per neighbor) and single-active full-res L0, 192 MiB
// keeps the active full-res 24MP photo plus 3-4 FitProxy neighbors cache-resident for 0ms stepping.
const DefaultMaxCacheBytes int64 = 192 << 20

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
	pinnedKey      string          // Optional secondary slot pinned during Dual-Image Compare
	budgetEvicted  map[string]bool // neighbors already evicted for budget under current primary
	previewGate    chan struct{}
	primarySem     chan struct{}
	preview        DecodeFunc
	decode         DecodeFunc
	onReady        func(path string)
	entries        map[string]*Entry
	byRaw          map[string]*Entry // exact path fast-path for zero-alloc Get() hits
	evicted           []*decoder.Asset
	SkipBackground     func(path string) bool // Optional guard (e.g. OneDrive cloud placeholders) to skip neighbor prefetch
	PrimaryFitDecode   FitDecodeFunc          // Optional fast same-source FitProxy decode for cold primary opens (e.g. true-RAW half-size)
	NeighborFitDecode  FitDecodeFunc          // Optional scaled FitProxy decode for neighbor slots
	FitProxyMaxSide    func() int             // Optional physical viewport longest side for FitProxy scaling/demotion
	FullNeighborMode   func() bool            // Optional predicate; when true (1:1 / locked zoom), neighbors decode full-res
	PrimaryFitOnDemand bool                   // When true, default Fit primary opens >4.5MP SDR via FitProxy and only upgrades L0 on RequestFullRes
}

func (rc *RingCache) fitProxyMaxSide() int {
	if rc.FitProxyMaxSide == nil {
		return 0
	}
	return rc.FitProxyMaxSide()
}

func (rc *RingCache) isFullNeighborMode() bool {
	return rc.FullNeighborMode != nil && rc.FullNeighborMode()
}

func fitProxyEstBytes(maxSide int) int64 {
	if maxSide <= 0 {
		return 0
	}
	// Typical 3:2 photo at maxSide (~0.67 * maxSide^2 * 4 bytes * 1.33 mip pyramid ≈ 3.55 * maxSide^2).
	est := int64(maxSide) * int64(maxSide) * 7 / 2
	if est < 8<<20 {
		return 8 << 20
	}
	return est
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
	return ok && (ent.State == StateLoading || ent.upgradeDecoding)
}

func (rc *RingCache) isPrimaryOrPinnedLocked(k string) bool {
	return k != "" && (k == rc.lastPrimaryKey || k == rc.pinnedKey)
}

// SetPinnedPath pins an optional secondary image path (e.g. Dual-Image Compare partner slot)
// so it stays fast-lane decoded, resists byte-budget eviction, and retains full-res upgrades.
func (rc *RingCache) SetPinnedPath(path string) {
	key := ""
	if path != "" {
		key = cachePathKey(path)
	}
	rc.mu.Lock()
	rc.pinnedKey = key
	if key != "" && rc.budgetEvicted != nil {
		delete(rc.budgetEvicted, key)
	}
	rc.cond.Broadcast()
	rc.mu.Unlock()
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
		if ent, ok := rc.entries[k]; ok && ent.State == StateLoading && ent.bgChecked && ent.previewDone && !ent.yielding && !ent.decoding && !ent.promoted {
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

// collectEvictedLocked routes an evicted asset: static non-Player assets are returned
// to be closed immediately off-lock, while animated VideoPlayer assets remain in
// rc.evicted so DrainEvicted closes them on the main UI thread.
func (rc *RingCache) collectEvictedLocked(offLock []*decoder.Asset, a *decoder.Asset) []*decoder.Asset {
	if a == nil {
		return offLock
	}
	if a.Player == nil {
		return append(offLock, a)
	}
	rc.evicted = append(rc.evicted, a)
	return offLock
}

func closeAssetsOffLock(assets []*decoder.Asset) {
	for _, a := range assets {
		if a != nil {
			a.Close()
		}
	}
}

// SetMaxBytes updates the soft byte budget enforced across cached neighbor slots (<=0 disables the byte cap).
func (rc *RingCache) SetMaxBytes(limit int64) {
	var offLock []*decoder.Asset
	rc.mu.Lock()
	if limit <= 0 || limit > rc.maxBytes {
		clear(rc.budgetEvicted)
	}
	rc.maxBytes = limit
	_, offLock = rc.enforceByteBudgetLocked(nil, offLock)
	rc.cond.Broadcast()
	rc.mu.Unlock()
	closeAssetsOffLock(offLock)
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
// omitted from offLock/rc.evicted and evictedFresh is returned true so the caller can close it off-lock.
func (rc *RingCache) enforceByteBudgetLocked(fresh *decoder.Asset, offLock []*decoder.Asset) (evictedFresh bool, out []*decoder.Asset) {
	out = offLock
	if rc.maxBytes <= 0 || len(rc.entries) <= 1 {
		return false, out
	}
	total := rc.totalBytesLocked()
	if total <= rc.maxBytes {
		return false, out
	}
	primary := ""
	if len(rc.windowOrder) > 0 {
		primary = rc.windowOrder[0]
	}
	// Evict in reverse window priority order (furthest neighbor first), never evicting primary or pinned compare slot.
	for i := len(rc.windowOrder) - 1; i >= 1 && total > rc.maxBytes; i-- {
		k := rc.windowOrder[i]
		if k == "" || k == primary || k == rc.pinnedKey {
			continue
		}
		if ent, ok := rc.entries[k]; ok {
			ent.cancelAllLocked()
			if ent.Asset != nil {
				total -= ent.Asset.EstimatedBytes()
				if fresh != nil && ent.Asset == fresh {
					evictedFresh = true
				} else {
					out = rc.collectEvictedLocked(out, ent.Asset)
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
	return evictedFresh, out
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
	var pinnedFirstPaint *Entry
	var pinnedTask *pendingTask
	var upgradeEntry *Entry
	var upgradeCtx context.Context
	var upgradeUrgent <-chan struct{}
	var upgradeGen uint64
	var neighborTasks []pendingTask

	fullNeighbors := rc.isFullNeighborMode()
	fitMax := rc.fitProxyMaxSide()

	// Pre-demote any former primary moving into a neighbor slot completely off rc.mu so
	// DemoteToFitProxy (which calls Dispose/PostMessageW) never runs under the exclusive cache lock,
	// while still shrinking EstimatedBytes() before byte-budget enforcement below.
	if !fullNeighbors && fitMax > 0 && len(keep) > 0 {
		var preDemote []*decoder.Asset
		rc.mu.RLock()
		for k, entry := range rc.entries {
			if !keep[k] || k == primaryKey || k == rc.pinnedKey {
				continue
			}
			if entry.State == StateReady && entry.Asset != nil && !entry.Asset.IsFitProxy() {
				preDemote = append(preDemote, entry.Asset)
			}
		}
		rc.mu.RUnlock()
		for _, a := range preDemote {
			a.DemoteToFitProxy(fitMax)
		}
	}

	var offLockEvicted []*decoder.Asset
	var postDemote []*decoder.Asset

	rc.mu.Lock()
	if primaryKey != rc.lastPrimaryKey {
		rc.lastPrimaryKey = primaryKey
		clear(rc.budgetEvicted)
	}
	rc.windowOrder = append(rc.windowOrder[:0], orderedKeys...)
	for k, entry := range rc.entries {
		if !keep[k] {
			entry.cancelAllLocked()
			if entry.Asset != nil {
				offLockEvicted = rc.collectEvictedLocked(offLockEvicted, entry.Asset)
				entry.Asset = nil
			}
			rc.deleteEntryLocked(k)
		}
	}
	// Cancel neighbor upgrades and collect any entry that became ready between RLock and Lock
	// for off-lock FitProxy demotion. Pinned compare partner slots keep full-res & upgrades intact.
	for k, entry := range rc.entries {
		if k == primaryKey || k == rc.pinnedKey {
			continue
		}
		entry.cancelUpgradeLocked()
		entry.fullResRequested = false
		if !fullNeighbors && fitMax > 0 && entry.State == StateReady && entry.Asset != nil && !entry.Asset.IsFitProxy() {
			postDemote = append(postDemote, entry.Asset)
		}
	}
	_, offLockEvicted = rc.enforceByteBudgetLocked(nil, offLockEvicted)

	if primaryKey != "" {
		if existing, ok := rc.entries[primaryKey]; ok {
			if existing.State == StateLoading {
				if !existing.promoted && !existing.previewStarted && existing.Asset == nil {
					existing.previewStarted = true
					firstPaint = existing
				}
				existing.markPromotedLocked()
			} else if existing.State == StateReady && existing.Asset != nil && existing.Asset.IsFitProxy() {
				autoUpgrade := !rc.PrimaryFitOnDemand || fullNeighbors || existing.fullResRequested
				if autoUpgrade {
					if !existing.upgrading {
						upCtx, upCancel := context.WithCancel(context.Background())
						urg := make(chan struct{})
						existing.upgradeGen++
						existing.upgrading = true
						existing.upgradeCancel = upCancel
						existing.upgradeUrgent = urg
						existing.upgradeUrgentClosed = false
						if fullNeighbors || existing.fullResRequested {
							existing.markUpgradeUrgentLocked()
						}
						upgradeEntry = existing
						upgradeCtx = upCtx
						upgradeUrgent = urg
						upgradeGen = existing.upgradeGen
					} else if fullNeighbors || existing.fullResRequested {
						existing.markUpgradeUrgentLocked()
					}
				}
			}
		} else {
			ctx, cancel := context.WithCancel(context.Background())
			ent := &Entry{
				Path:           primaryPath,
				key:            primaryKey,
				State:          StateLoading,
				ctx:            ctx,
				cancel:         cancel,
				done:           make(chan struct{}),
				promote:        make(chan struct{}),
				promoted:       true,
				bgChecked:      true,
				previewDone:    true,
				previewStarted: rc.preview != nil,
			}
			close(ent.promote)
			rc.putEntryLocked(ent)
			firstPaint = ent
			t := pendingTask{ctx: ctx, entry: ent}
			primaryTask = &t
		}
	}

	budgetAlreadyFull := rc.maxBytes > 0 && rc.totalBytesLocked()+rc.inflightBytes >= rc.maxBytes
	skipBg := rc.SkipBackground
	for i, k := range orderedKeys {
		if k == "" || k == primaryKey {
			continue
		}
		isPinned := k == rc.pinnedKey
		if existing, exists := rc.entries[k]; exists {
			if isPinned && existing.State == StateLoading && !existing.promoted {
				if !existing.previewStarted && existing.Asset == nil {
					existing.previewStarted = true
					pinnedFirstPaint = existing
				}
				existing.markPromotedLocked()
			}
			continue
		}
		if !isPinned && (budgetAlreadyFull || rc.budgetEvicted[k]) {
			// Already at/over byte budget or previously evicted under current primary: do not thrash.
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		if isPinned {
			ent := &Entry{
				Path:           orderedPaths[i],
				key:            k,
				State:          StateLoading,
				ctx:            ctx,
				cancel:         cancel,
				done:           make(chan struct{}),
				promote:        make(chan struct{}),
				promoted:       true,
				bgChecked:      true,
				previewDone:    true,
				previewStarted: rc.preview != nil,
			}
			close(ent.promote)
			rc.putEntryLocked(ent)
			pinnedFirstPaint = ent
			t := pendingTask{ctx: ctx, entry: ent}
			pinnedTask = &t
			continue
		}
		wantPreview := rc.preview != nil
		ent := &Entry{
			Path:           orderedPaths[i],
			key:            k,
			State:          StateLoading,
			ctx:            ctx,
			cancel:         cancel,
			done:           make(chan struct{}),
			promote:        make(chan struct{}),
			bgChecked:      skipBg == nil,
			previewDone:    !wantPreview,
			previewStarted: wantPreview,
		}
		rc.putEntryLocked(ent)
		neighborTasks = append(neighborTasks, pendingTask{
			ctx:         ctx,
			entry:       ent,
			wantPreview: wantPreview, // All 3 neighbors (+1, +2, -1) get instant RAW preview prefetch
		})
	}
	rc.cond.Broadcast()
	rc.mu.Unlock()

	closeAssetsOffLock(offLockEvicted)
	for _, a := range postDemote {
		a.DemoteToFitProxy(fitMax)
	}

	if firstPaint != nil && rc.preview != nil {
		go rc.loadPreview(firstPaint, true, true, nil)
	}
	if primaryTask != nil {
		go rc.loadAsync(primaryTask.ctx, primaryTask.entry, nil)
	}
	if pinnedFirstPaint != nil && rc.preview != nil {
		go rc.loadPreview(pinnedFirstPaint, true, true, nil)
	}
	if pinnedTask != nil {
		go rc.loadAsync(pinnedTask.ctx, pinnedTask.entry, nil)
	}
	if upgradeEntry != nil {
		go rc.upgradeFitProxy(upgradeCtx, upgradeEntry, upgradeUrgent, upgradeGen)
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
	markDone := func() {
		rc.mu.Lock()
		if !target.previewDone {
			target.previewDone = true
			rc.cond.Broadcast()
		}
		rc.mu.Unlock()
	}
	defer markDone()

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
	if !primary && !rc.isFullNeighborMode() {
		if fitMax := rc.fitProxyMaxSide(); fitMax > 0 {
			select {
			case <-target.promote:
				primary = true
			default:
				img.DemoteToFitProxy(fitMax)
			}
		}
	}
	rc.mu.Lock()
	current := rc.entries[target.key] == target && target.State == StateLoading && target.Asset == nil && ctx.Err() == nil
	if current {
		target.Asset = img
	}
	target.previewDone = true
	rc.cond.Broadcast()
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
			var skippedAsset *decoder.Asset
			if rc.entries[target.key] == target {
				if target.Asset != nil {
					if target.Asset.Player == nil {
						skippedAsset = target.Asset
					} else {
						rc.evicted = append(rc.evicted, target.Asset)
					}
					target.Asset = nil
				}
				rc.deleteEntryLocked(target.key)
				rc.cond.Broadcast()
			}
			rc.mu.Unlock()
			if skippedAsset != nil {
				skippedAsset.Close()
			}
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
		// Wait briefly for the fast RAW preview check (~50ns for non-RAW, ~5ms for RAW) before
		// committing a neighbor worker slot so RAW neighbors stay on their embedded JPEG preview.
		if !target.previewDone {
			rc.cond.Wait()
			continue
		}
		// If a neighbor RAW already has an instant embedded preview ready, hold off heavy
		// full-sensor demosaicing until the user navigates to it (target.promoted) or the
		// entry is canceled. Wait off-lock on target.promote / ctx.Done() instead of looping
		// on rc.cond.Broadcast()+Wait(), preventing >=2 RAW neighbors from spinning at 100% CPU.
		if target.Asset != nil && target.Asset.PreviewOnly {
			target.yielding = true
			rc.cond.Broadcast()
			rc.mu.Unlock()
			select {
			case <-target.promote:
			case <-ctx.Done():
			}
			rc.mu.Lock()
			target.yielding = false
			continue
		}
		// Pre-flight byte reservation check: prevent concurrent neighbor workers from stampeding past maxBytes.
		est := rc.estimateNextLocked()
		if rc.NeighborFitDecode != nil && !rc.isFullNeighborMode() {
			if fitEst := fitProxyEstBytes(rc.fitProxyMaxSide()); fitEst > 0 && (est <= 0 || est > fitEst) {
				est = fitEst
			}
		}
		if rc.maxBytes > 0 {
			cached := rc.totalBytesLocked()
			used := cached + rc.inflightBytes
			if used >= rc.maxBytes || (est > 0 && used+est > rc.maxBytes) {
				// If in-flight decodes could settle smaller and leave headroom, wait for them first.
				if rc.inflightBytes > 0 && cached+est <= rc.maxBytes {
					rc.cond.Wait()
					continue
				}
				var evictedAsset *decoder.Asset
				if target.Asset != nil {
					if target.Asset.Player == nil {
						evictedAsset = target.Asset
					} else {
						rc.evicted = append(rc.evicted, target.Asset)
					}
					target.Asset = nil
				}
				rc.deleteEntryLocked(target.key)
				if rc.budgetEvicted == nil {
					rc.budgetEvicted = make(map[string]bool)
				}
				rc.budgetEvicted[target.key] = true
				rc.cond.Broadcast()
				rc.mu.Unlock()
				if evictedAsset != nil {
					evictedAsset.Close()
				}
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

	var fullResReq bool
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
		fullResReq = target.fullResRequested
		est := rc.estimateNextLocked()
		if rc.PrimaryFitOnDemand && !rc.isFullNeighborMode() && !fullResReq && (rc.NeighborFitDecode != nil || rc.PrimaryFitDecode != nil) {
			if fitEst := fitProxyEstBytes(rc.fitProxyMaxSide()); fitEst > 0 && (est <= 0 || est > fitEst) {
				est = fitEst
			}
		}
		reserved = est
		rc.inflightBytes += reserved
		target.decoding = true
		rc.cond.Broadcast()
	}
	rc.mu.Unlock()

	if ctx.Err() != nil {
		return
	}

	var (
		asset *decoder.Asset
		err   error
	)
	fitMax := 0
	fullMode := rc.isFullNeighborMode()
	usePrimaryOnDemand := isPrimary && rc.PrimaryFitOnDemand && !fullMode && !fullResReq
	usePrimaryFit := isPrimary && !fullMode && (rc.PrimaryFitDecode != nil || (usePrimaryOnDemand && rc.NeighborFitDecode != nil))
	if usePrimaryFit {
		fitMax = rc.fitProxyMaxSide()
		usePrimaryFit = fitMax > 0
	}
	useFit := !isPrimary && rc.NeighborFitDecode != nil && !fullMode
	if useFit {
		fitMax = rc.fitProxyMaxSide()
		useFit = fitMax > 0
	}
	if usePrimaryFit {
		if rc.PrimaryFitDecode != nil {
			asset, err = rc.PrimaryFitDecode(ctx, target.Path, fitMax)
		}
		if err == nil && asset == nil && ctx.Err() == nil && usePrimaryOnDemand && rc.NeighborFitDecode != nil {
			rc.mu.RLock()
			wantFull := target.fullResRequested
			rc.mu.RUnlock()
			if !wantFull {
				asset, err = rc.NeighborFitDecode(ctx, target.Path, fitMax)
			}
		}
		if err == nil && asset == nil && ctx.Err() == nil {
			asset, err = rc.decode(ctx, target.Path)
		}
	} else if useFit {
		asset, err = rc.NeighborFitDecode(ctx, target.Path, fitMax)
		if err == nil && asset == nil && ctx.Err() == nil {
			asset, err = rc.decode(ctx, target.Path)
			if err == nil && asset != nil && !rc.isFullNeighborMode() {
				select {
				case <-target.promote:
				default:
					asset.DemoteToFitProxy(fitMax)
				}
			}
		}
	} else {
		asset, err = rc.decode(ctx, target.Path)
	}

	fullNeighbors := rc.isFullNeighborMode()
	demoteMax := rc.fitProxyMaxSide()

	var offLockEvicted []*decoder.Asset
	rc.mu.Lock()
	if reserved > 0 {
		rc.inflightBytes -= reserved
		reserved = 0
	}
	if usedNeighborSlot {
		rc.activeWorkers--
		usedNeighborSlot = false
	}
	// If a full-res primary stepped into a neighbor slot while decoding, demote off-lock
	// before publishing to avoid running DemoteToFitProxy/Dispose under rc.mu.Lock.
	if err == nil && asset != nil && !asset.IsFitProxy() && !fullNeighbors && demoteMax > 0 {
		if entry, ok := rc.entries[target.key]; ok && entry == target && ctx.Err() == nil && !rc.isPrimaryOrPinnedLocked(target.key) {
			rc.mu.Unlock()
			asset.DemoteToFitProxy(demoteMax)
			rc.mu.Lock()
		}
	}
	entry, ok := rc.entries[target.key]
	if !ok || entry != target || ctx.Err() != nil {
		rc.cond.Broadcast()
		rc.mu.Unlock()
		rc.closeDetachedAsset(asset)
		return
	}
	if entry.Asset != nil {
		offLockEvicted = rc.collectEvictedLocked(offLockEvicted, entry.Asset)
		entry.Asset = nil
	}
	if entry.cancel != nil {
		entry.cancel()
		entry.cancel = nil
	}
	var evictedFresh bool
	var upgradeCtx context.Context
	var upgradeUrgent <-chan struct{}
	var upgradeGen uint64
	var upgradeEntry *Entry
	if err != nil {
		entry.State = StateError
		entry.Err = err
	} else {
		isCurrentPrimary := rc.isPrimaryOrPinnedLocked(target.key)
		entry.State = StateReady
		entry.Asset = asset
		if asset != nil && !asset.IsFitProxy() {
			rc.recordDecodedSizeLocked(asset.EstimatedBytes())
		}
		evictedFresh, offLockEvicted = rc.enforceByteBudgetLocked(asset, offLockEvicted)
		autoUpgrade := !rc.PrimaryFitOnDemand || fullNeighbors || entry.fullResRequested
		if !evictedFresh && isCurrentPrimary && asset != nil && asset.IsFitProxy() && !entry.upgrading && autoUpgrade {
			upCtx, upCancel := context.WithCancel(context.Background())
			urg := make(chan struct{})
			entry.upgradeGen++
			entry.upgrading = true
			entry.upgradeCancel = upCancel
			entry.upgradeUrgent = urg
			entry.upgradeUrgentClosed = false
			if fullNeighbors || entry.fullResRequested {
				entry.markUpgradeUrgentLocked()
			}
			upgradeCtx = upCtx
			upgradeUrgent = urg
			upgradeGen = entry.upgradeGen
			upgradeEntry = entry
		}
	}
	stillCached := rc.entries[target.key] == target
	cb := rc.onReady
	rc.cond.Broadcast()
	rc.mu.Unlock()

	closeAssetsOffLock(offLockEvicted)
	if evictedFresh {
		rc.closeDetachedAsset(asset)
	}
	if upgradeEntry != nil {
		go rc.upgradeFitProxy(upgradeCtx, upgradeEntry, upgradeUrgent, upgradeGen)
	}
	if stillCached && cb != nil {
		cb(target.Path)
	}
}

// RequestFullRes requests a smooth, flicker-free background upgrade from a FitProxy
// to full-resolution L0 for path (or marks an in-flight load to decode/upgrade to L0).
// Call when zooming past FitProxy resolution, switching to 1:1, or entering Quick Edit /
// Annotate / Pixel Inspector while PrimaryFitOnDemand is enabled.
func (rc *RingCache) RequestFullRes(path string) {
	if path == "" {
		return
	}
	key := cachePathKey(path)
	var upEntry *Entry
	var upCtx context.Context
	var upUrgent <-chan struct{}
	var upGen uint64
	rc.mu.Lock()
	if ent, ok := rc.entries[key]; ok {
		ent.fullResRequested = true
		if ent.State == StateReady && ent.Asset != nil && ent.Asset.IsFitProxy() {
			if ent.upgrading {
				ent.markUpgradeUrgentLocked()
			} else {
				ctx, cancel := context.WithCancel(context.Background())
				urg := make(chan struct{})
				ent.upgradeGen++
				ent.upgrading = true
				ent.upgradeCancel = cancel
				ent.upgradeUrgent = urg
				ent.upgradeUrgentClosed = false
				ent.markUpgradeUrgentLocked()
				upEntry = ent
				upCtx = ctx
				upUrgent = urg
				upGen = ent.upgradeGen
			}
		}
	}
	rc.mu.Unlock()
	if upEntry != nil {
		go rc.upgradeFitProxy(upCtx, upEntry, upUrgent, upGen)
	}
}

// EnsureFullRes immediately promotes a cached FitProxy entry for path to full resolution
// without waiting for the settle debounce (used when zooming in, viewing 1:1, or editing).
func (rc *RingCache) EnsureFullRes(path string) {
	rc.RequestFullRes(path)
}

func (rc *RingCache) upgradeFitProxy(ctx context.Context, target *Entry, urgent <-chan struct{}, gen uint64) {
	debounce := fitProxyUpgradeDebounce
	rc.mu.RLock()
	if target.Asset != nil && target.Asset.Format == decoder.FormatRAW {
		debounce = rawFitProxyUpgradeDebounce
	}
	rc.mu.RUnlock()
	timer := time.NewTimer(debounce)
	select {
	case <-timer.C:
	case <-urgent:
	case <-ctx.Done():
		timer.Stop()
		return
	}
	timer.Stop()
	if ctx.Err() != nil {
		return
	}

	var reserved int64
	var accounted bool
	rc.mu.Lock()
	if ctx.Err() != nil || rc.entries[target.key] != target || target.upgradeGen != gen || !rc.isPrimaryOrPinnedLocked(target.key) {
		rc.mu.Unlock()
		return
	}
	est := rc.estimateNextLocked()
	if est <= 0 && target.Asset != nil && target.Asset.Width > 0 && target.Asset.Height > 0 {
		est = int64(target.Asset.Width) * int64(target.Asset.Height) * 4
	}
	reserved = est
	rc.inflightBytes += reserved
	target.upgradeDecoding = true
	accounted = true
	rc.cond.Broadcast()
	rc.mu.Unlock()

	releaseUpgradeAccounting := func() {
		if !accounted {
			return
		}
		accounted = false
		rc.mu.Lock()
		if reserved > 0 {
			rc.inflightBytes -= reserved
			reserved = 0
		}
		if rc.entries[target.key] == target && target.upgradeGen == gen {
			target.upgradeDecoding = false
		}
		rc.cond.Broadcast()
		rc.mu.Unlock()
	}
	defer releaseUpgradeAccounting()

	select {
	case rc.primarySem <- struct{}{}:
		defer func() { <-rc.primarySem }()
	case <-ctx.Done():
		return
	}
	if ctx.Err() != nil {
		return
	}
	asset, err := rc.decode(ctx, target.Path)
	if err != nil || asset == nil {
		rc.closeDetachedAsset(asset)
		rc.mu.Lock()
		if accounted {
			accounted = false
			if reserved > 0 {
				rc.inflightBytes -= reserved
				reserved = 0
			}
		}
		if rc.entries[target.key] == target && target.upgradeGen == gen {
			target.upgrading = false
			target.upgradeDecoding = false
			target.upgradeCancel = nil
			target.upgradeUrgent = nil
			target.upgradeUrgentClosed = false
			target.fullResRequested = false
		}
		rc.cond.Broadcast()
		rc.mu.Unlock()
		return
	}
	var offLockEvicted []*decoder.Asset
	rc.mu.Lock()
	if accounted {
		accounted = false
		if reserved > 0 {
			rc.inflightBytes -= reserved
			reserved = 0
		}
	}
	entry, ok := rc.entries[target.key]
	stillPrimary := ok && entry == target && entry.upgradeGen == gen && ctx.Err() == nil && rc.isPrimaryOrPinnedLocked(target.key)
	if !stillPrimary {
		if ok && entry == target && entry.upgradeGen == gen {
			target.upgrading = false
			target.upgradeDecoding = false
			target.upgradeCancel = nil
			target.upgradeUrgent = nil
			target.upgradeUrgentClosed = false
		}
		rc.cond.Broadcast()
		rc.mu.Unlock()
		rc.closeDetachedAsset(asset)
		return
	}
	oldAsset := entry.Asset
	entry.Asset = asset
	entry.upgrading = false
	entry.upgradeDecoding = false
	entry.upgradeCancel = nil
	entry.upgradeUrgent = nil
	entry.upgradeUrgentClosed = false
	if oldAsset != nil {
		offLockEvicted = rc.collectEvictedLocked(offLockEvicted, oldAsset)
	}
	rc.recordDecodedSizeLocked(asset.EstimatedBytes())
	_, offLockEvicted = rc.enforceByteBudgetLocked(nil, offLockEvicted)
	cb := rc.onReady
	rc.cond.Broadcast()
	rc.mu.Unlock()
	closeAssetsOffLock(offLockEvicted)
	if cb != nil {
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
	var offLockEvicted []*decoder.Asset
	rc.mu.Lock()
	clear(rc.budgetEvicted)
	for k, ent := range rc.entries {
		if k == keepKey || (rc.pinnedKey != "" && k == rc.pinnedKey) {
			continue
		}
		ent.cancelAllLocked()
		if ent.Asset != nil {
			offLockEvicted = rc.collectEvictedLocked(offLockEvicted, ent.Asset)
			ent.Asset = nil
		}
		rc.deleteEntryLocked(k)
	}
	rc.windowOrder = rc.windowOrder[:0]
	if _, kept := rc.entries[keepKey]; kept {
		rc.windowOrder = append(rc.windowOrder, keepKey)
		rc.lastPrimaryKey = keepKey
	} else {
		rc.lastPrimaryKey = ""
	}
	if rc.pinnedKey != "" && rc.pinnedKey != keepKey {
		if _, kept := rc.entries[rc.pinnedKey]; kept {
			rc.windowOrder = append(rc.windowOrder, rc.pinnedKey)
		}
	}
	rc.cond.Broadcast()
	rc.mu.Unlock()
	closeAssetsOffLock(offLockEvicted)
}

// Clear cancels all in-flight tasks and queues all assets for eviction.
func (rc *RingCache) Clear() {
	rc.SyncWindow(nil)
}

// InvalidateSDR evicts only cached SDR entries (preserving decoded HDR assets) so
// enabling the FP16 scRGB swap chain on the first HDR image never forces a double-decode.
func (rc *RingCache) InvalidateSDR() {
	var offLockEvicted []*decoder.Asset
	rc.mu.Lock()
	clear(rc.budgetEvicted)
	for k, ent := range rc.entries {
		if ent.Asset != nil && ent.Asset.IsHDR() {
			continue
		}
		ent.cancelAllLocked()
		if ent.Asset != nil {
			offLockEvicted = rc.collectEvictedLocked(offLockEvicted, ent.Asset)
			ent.Asset = nil
		}
		rc.deleteEntryLocked(k)
	}
	rc.cond.Broadcast()
	rc.mu.Unlock()
	closeAssetsOffLock(offLockEvicted)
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
	var offLockEvicted []*decoder.Asset
	rc.mu.Lock()
	ent, ok := rc.entries[key]
	if !ok {
		rc.mu.Unlock()
		rc.closeDetachedAsset(asset)
		return
	}
	ent.cancelAllLocked()
	if ent.Asset != nil && ent.Asset != asset {
		offLockEvicted = rc.collectEvictedLocked(offLockEvicted, ent.Asset)
	}
	ent.State = StateReady
	ent.Asset = asset
	ent.Err = nil
	rc.recordDecodedSizeLocked(asset.EstimatedBytes())
	evictedFresh, offLockEvicted := rc.enforceByteBudgetLocked(asset, offLockEvicted)
	stillCached := rc.entries[key] == ent
	cb := rc.onReady
	rc.cond.Broadcast()
	rc.mu.Unlock()
	closeAssetsOffLock(offLockEvicted)
	if evictedFresh {
		rc.closeDetachedAsset(asset)
	}
	if stillCached && cb != nil {
		cb(path)
	}
}

func (rc *RingCache) RenameReady(oldPath, newPath string) {
	oldKey, newKey := cachePathKey(oldPath), cachePathKey(newPath)
	var offLockEvicted []*decoder.Asset
	rc.mu.Lock()
	entry := rc.entries[oldKey]
	if entry == nil || entry.State != StateReady || entry.Asset == nil {
		rc.mu.Unlock()
		return
	}
	entry.cancelUpgradeLocked()
	if oldKey != newKey {
		delete(rc.budgetEvicted, newKey)
		if existing := rc.entries[newKey]; existing != nil {
			existing.cancelAllLocked()
			if existing.Asset != nil && existing.Asset != entry.Asset {
				offLockEvicted = rc.collectEvictedLocked(offLockEvicted, existing.Asset)
			}
			rc.deleteEntryLocked(newKey)
		}
	}
	rc.deleteEntryLocked(oldKey)
	if rc.lastPrimaryKey == oldKey {
		rc.lastPrimaryKey = newKey
	}
	if rc.pinnedKey == oldKey {
		rc.pinnedKey = newKey
	}
	for i, wk := range rc.windowOrder {
		if wk == oldKey {
			rc.windowOrder[i] = newKey
		}
	}
	entry.Asset.Path = newPath
	rc.putEntryLocked(&Entry{Path: newPath, key: newKey, State: StateReady, Asset: entry.Asset, bgChecked: true})
	rc.cond.Broadcast()
	rc.mu.Unlock()
	closeAssetsOffLock(offLockEvicted)
}

// Invalidate removes a single path from the cache so the next SyncWindow re-decodes it from disk.
func (rc *RingCache) Invalidate(path string) {
	if path == "" {
		return
	}
	key := cachePathKey(path)
	var offLockEvicted []*decoder.Asset
	rc.mu.Lock()
	delete(rc.budgetEvicted, key)
	if ent, ok := rc.entries[key]; ok {
		ent.cancelAllLocked()
		if ent.Asset != nil {
			offLockEvicted = rc.collectEvictedLocked(offLockEvicted, ent.Asset)
			ent.Asset = nil
		}
		rc.deleteEntryLocked(key)
		rc.cond.Broadcast()
	}
	rc.mu.Unlock()
	closeAssetsOffLock(offLockEvicted)
}

// Len returns the number of tracked slots in the cache.
func (rc *RingCache) Len() int {
	rc.mu.RLock()
	defer rc.mu.RUnlock()
	return len(rc.entries)
}
