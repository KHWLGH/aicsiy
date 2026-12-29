package app

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"aicsiy/internal/platform"
)

const (
	watchPollActiveInterval = 1200 * time.Millisecond
	watchPollMaxIdleBackoff = 4800 * time.Millisecond
	watchPollPausedInterval = 30 * time.Second
	watchPushDebounce       = 140 * time.Millisecond
)

// DirWatcher tracks directory and active-file changes completely off the UI thread with ZERO
// directory handle locks (never blocking Explorer folder rename/delete):
//   - On local Windows fixed drives: uses Shell SHChangeNotifyRegister push events coalesced with
//     debounce plus lightweight fallback stat checks for non-Shell writes.
//   - On SMB/NAS network shares and non-Windows OSes: uses adaptive-backoff stat polling so idle
//     NAS volumes can spin down cleanly while active edits stay responsive.
//   - Also supports a secondary watched path via SetSecondaryPath (e.g. Compare Mode Slot B).
type DirWatcher struct {
	mu            sync.Mutex
	dir           string
	activeFile    string
	secondaryFile string
	isLocalVol    bool
	baselineReady bool
	dirModNano    int64
	fileModNano   int64
	fileSize      int64
	secModNano    int64
	secSize       int64
	suppressed    map[string]time.Time
	dirSuppressTo time.Time

	trackCh       chan struct{}
	pauseCh       chan struct{}
	resumeCh      chan struct{}
	pushDirCh     chan struct{}
	pushEditCh    chan string
	stopCh        chan struct{}
	stopped       bool
	paused        bool

	pushWatcher   *platform.DirPushWatcher
	onDirChanged  func()
	onFileEdited  func(path string)
	onEntryEvent  func(ev platform.DirChangeEvent)
}

// NewDirWatcher creates and starts a lightweight background folder/file watcher.
func NewDirWatcher(onDirChanged func(), onFileEdited func(path string)) *DirWatcher {
	w := &DirWatcher{
		suppressed:   make(map[string]time.Time),
		trackCh:      make(chan struct{}, 1),
		pauseCh:      make(chan struct{}, 1),
		resumeCh:     make(chan struct{}, 1),
		pushDirCh:    make(chan struct{}, 1),
		pushEditCh:   make(chan string, 4),
		stopCh:       make(chan struct{}),
		onDirChanged: onDirChanged,
		onFileEdited: onFileEdited,
	}
	w.pushWatcher = platform.NewDirPushWatcher(w.handlePushEvent)
	go w.loop()
	return w
}

// SetOnEntryEvent registers an optional callback invoked with raw Windows Shell incremental
// directory change events (create/delete/rename/update) for incremental playlist patching.
func (w *DirWatcher) SetOnEntryEvent(fn func(ev platform.DirChangeEvent)) {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.onEntryEvent = fn
	w.mu.Unlock()
}

// Track updates the watched directory and active file asynchronously (zero synchronous disk I/O
// on the UI thread, so rapid image switching over NAS/OneDrive/large folders stays 0ms).
func (w *DirWatcher) Track(dir, activeFile string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.dir == dir && w.activeFile == activeFile && w.baselineReady {
		w.mu.Unlock()
		return
	}
	dirChanged := !platform.EqualPath(w.dir, dir)
	w.dir = dir
	w.activeFile = activeFile
	if dirChanged {
		w.dirModNano = 0
		w.isLocalVol = platform.IsLocalVolumePath(dir)
	}
	w.baselineReady = false
	w.fileModNano = 0
	w.fileSize = 0
	w.mu.Unlock()

	if dirChanged && w.pushWatcher != nil {
		if platform.IsLocalVolumePath(dir) {
			w.pushWatcher.SetDir(dir)
		} else {
			w.pushWatcher.SetDir("")
		}
	}

	select {
	case w.trackCh <- struct{}{}:
	default:
	}
}

// SetSecondaryPath updates an optional second watched file path (e.g. Compare Mode Slot B)
// so external edits to Slot B trigger onFileEdited without requiring it to be Playlist.Current().
func (w *DirWatcher) SetSecondaryPath(path string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	if platform.EqualPath(w.secondaryFile, path) {
		w.mu.Unlock()
		return
	}
	w.secondaryFile = path
	w.secModNano = 0
	w.secSize = 0
	w.baselineReady = false
	w.mu.Unlock()

	select {
	case w.trackCh <- struct{}{}:
	default:
	}
}

// MarkDirSynced refreshes the cached parent-directory mtime baseline after aicsiy itself
// performs an in-memory synced mutation (rename/save/delete), preventing a redundant folder rescan.
func (w *DirWatcher) MarkDirSynced(dur time.Duration) {
	if w == nil {
		return
	}
	w.mu.Lock()
	if dur > 0 {
		exp := time.Now().Add(dur)
		if exp.After(w.dirSuppressTo) {
			w.dirSuppressTo = exp
		}
	}
	dir := w.dir
	w.mu.Unlock()
	if dir != "" {
		if info, err := os.Stat(dir); err == nil {
			mod := info.ModTime().UnixNano()
			w.mu.Lock()
			if platform.EqualPath(w.dir, dir) {
				w.dirModNano = mod
			}
			w.mu.Unlock()
		}
	}
}

// SuppressPath briefly suppresses self-triggered reload events when aicsiy itself writes or renames path.
// Multiple paths (e.g. both old and new paths during Rename) are tracked simultaneously, and when path
// resides inside the watched directory its parent-dir mtime change is suppressed for the same window.
func (w *DirWatcher) SuppressPath(path string, dur time.Duration) {
	if w == nil || path == "" {
		return
	}
	clean := filepath.Clean(path)
	key := platform.PathKey(clean)
	until := time.Now().Add(dur)
	w.mu.Lock()
	if w.suppressed == nil {
		w.suppressed = make(map[string]time.Time)
	}
	w.suppressed[key] = until
	if w.dir != "" && platform.EqualPath(filepath.Dir(clean), w.dir) {
		if until.After(w.dirSuppressTo) {
			w.dirSuppressTo = until
		}
	}
	w.mu.Unlock()
}

func (w *DirWatcher) isSuppressedLocked(path string, now time.Time) bool {
	if len(w.suppressed) == 0 {
		return false
	}
	for k, exp := range w.suppressed {
		if !now.Before(exp) {
			delete(w.suppressed, k)
		}
	}
	key := platform.PathKey(filepath.Clean(path))
	exp, ok := w.suppressed[key]
	return ok && now.Before(exp)
}

// Stop terminates the background watcher goroutine and Windows Shell push listener cleanly.
func (w *DirWatcher) Stop() {
	if w == nil {
		return
	}
	w.mu.Lock()
	if !w.stopped {
		w.stopped = true
		close(w.stopCh)
	}
	pw := w.pushWatcher
	w.mu.Unlock()
	if pw != nil {
		pw.Stop()
	}
}

func (w *DirWatcher) handlePushEvent(ev platform.DirChangeEvent) {
	now := time.Now()
	w.mu.Lock()
	dir := w.dir
	active := w.activeFile
	secondary := w.secondaryFile
	entryCb := w.onEntryEvent
	dirSuppressed := now.Before(w.dirSuppressTo)
	pathSuppressed := (ev.Path != "" && w.isSuppressedLocked(ev.Path, now)) ||
		(ev.NewPath != "" && w.isSuppressedLocked(ev.NewPath, now))
	w.mu.Unlock()

	if dir == "" {
		return
	}
	if entryCb != nil && !pathSuppressed {
		entryCb(ev)
	}

	switch ev.Kind {
	case platform.DirChangeUpdate:
		if pathSuppressed {
			return
		}
		if active != "" && platform.EqualPath(ev.Path, active) {
			select {
			case w.pushEditCh <- active:
			default:
			}
		} else if secondary != "" && platform.EqualPath(ev.Path, secondary) {
			select {
			case w.pushEditCh <- secondary:
			default:
			}
		}
	case platform.DirChangeCreate, platform.DirChangeDelete, platform.DirChangeRename, platform.DirChangeDirRescan:
		if dirSuppressed || pathSuppressed {
			// Refresh dirModNano baseline so the poll timer doesn't re-trigger after suppression expires.
			if info, err := os.Stat(dir); err == nil {
				mod := info.ModTime().UnixNano()
				w.mu.Lock()
				if platform.EqualPath(w.dir, dir) {
					w.dirModNano = mod
				}
				w.mu.Unlock()
			}
			return
		}
		select {
		case w.pushDirCh <- struct{}{}:
		default:
		}
	}
}

// SetBackgroundPaused relaxes fallback stat polling to 30s (or stops local fallback polls
// when Windows Shell push notifications are active) while minimized/hidden, and performs an
// immediate catch-up poll once resumed. Safe from any goroutine.
func (w *DirWatcher) SetBackgroundPaused(paused bool) {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.paused == paused || w.stopped {
		w.mu.Unlock()
		return
	}
	w.paused = paused
	w.mu.Unlock()
	if paused {
		select {
		case w.pauseCh <- struct{}{}:
		default:
		}
		return
	}
	select {
	case w.resumeCh <- struct{}{}:
	default:
	}
}

func (w *DirWatcher) loop() {
	pollDelay := watchPollActiveInterval
	timer := time.NewTimer(pollDelay)
	defer timer.Stop()

	var pushDebounceTimer *time.Timer
	var pushDebounceC <-chan time.Time
	resetPushDebounce := func() {
		if pushDebounceTimer == nil {
			pushDebounceTimer = time.NewTimer(watchPushDebounce)
			pushDebounceC = pushDebounceTimer.C
			return
		}
		if !pushDebounceTimer.Stop() {
			select {
			case <-pushDebounceTimer.C:
			default:
			}
		}
		pushDebounceTimer.Reset(watchPushDebounce)
		pushDebounceC = pushDebounceTimer.C
	}
	defer func() {
		if pushDebounceTimer != nil {
			pushDebounceTimer.Stop()
		}
	}()

	stopPoll := func() {
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
	}
	resetPoll := func(d time.Duration) {
		stopPoll()
		timer.Reset(d)
	}
	pausedDelay := func() (time.Duration, bool) {
		w.mu.Lock()
		isLocal := w.isLocalVol && w.pushWatcher != nil
		w.mu.Unlock()
		if isLocal {
			return 0, false
		}
		return watchPollPausedInterval, true
	}

	for {
		select {
		case <-w.stopCh:
			return
		case <-w.pauseCh:
			w.mu.Lock()
			isPaused := w.paused
			w.mu.Unlock()
			if !isPaused {
				continue
			}
			if d, ok := pausedDelay(); ok {
				pollDelay = d
				resetPoll(pollDelay)
			} else {
				stopPoll()
			}
		case <-w.resumeCh:
			w.mu.Lock()
			isPaused := w.paused
			w.mu.Unlock()
			if isPaused {
				continue
			}
			_ = w.pollOnce()
			pollDelay = watchPollActiveInterval
			resetPoll(pollDelay)
		case <-w.trackCh:
			w.captureBaseline()
			w.mu.Lock()
			isPaused := w.paused
			w.mu.Unlock()
			if isPaused {
				if d, ok := pausedDelay(); ok {
					pollDelay = d
					resetPoll(pollDelay)
				} else {
					stopPoll()
				}
			} else {
				pollDelay = watchPollActiveInterval
				resetPoll(pollDelay)
			}
		case <-w.pushDirCh:
			resetPushDebounce()
		case <-pushDebounceC:
			pushDebounceC = nil
			w.handleCoalescedDirPush()
			w.mu.Lock()
			isPaused := w.paused
			w.mu.Unlock()
			if isPaused {
				if d, ok := pausedDelay(); ok {
					pollDelay = d
					resetPoll(pollDelay)
				} else {
					stopPoll()
				}
			} else {
				pollDelay = watchPollActiveInterval
				resetPoll(pollDelay)
			}
		case editedPath := <-w.pushEditCh:
			if w.verifyAndNotifyFileEdit(editedPath) {
				w.mu.Lock()
				isPaused := w.paused
				w.mu.Unlock()
				if !isPaused {
					pollDelay = watchPollActiveInterval
					resetPoll(pollDelay)
				}
			}
		case <-timer.C:
			changed := w.pollOnce()
			w.mu.Lock()
			isLocal := w.isLocalVol && w.pushWatcher != nil
			isPaused := w.paused
			w.mu.Unlock()
			if isPaused {
				if !isLocal {
					pollDelay = watchPollPausedInterval
					resetPoll(pollDelay)
				}
			} else if changed {
				pollDelay = watchPollActiveInterval
				resetPoll(pollDelay)
			} else if !isLocal {
				// Adaptive idle backoff for SMB/NAS/remote mounts & non-Windows polling so NAS disks can spin down.
				pollDelay = min(pollDelay+600*time.Millisecond, watchPollMaxIdleBackoff)
				resetPoll(pollDelay)
			} else {
				// Local Windows volume already has SHChangeNotifyRegister push; relax fallback poll to 2.4s.
				pollDelay = 2400 * time.Millisecond
				resetPoll(pollDelay)
			}
		}
	}
}

func (w *DirWatcher) handleCoalescedDirPush() {
	w.mu.Lock()
	dir := w.dir
	now := time.Now()
	suppressed := now.Before(w.dirSuppressTo)
	w.mu.Unlock()
	if dir == "" {
		return
	}
	if info, err := os.Stat(dir); err == nil {
		mod := info.ModTime().UnixNano()
		w.mu.Lock()
		if platform.EqualPath(w.dir, dir) {
			w.dirModNano = mod
		}
		w.mu.Unlock()
	}
	if !suppressed && w.onDirChanged != nil {
		w.onDirChanged()
	}
}

func (w *DirWatcher) captureBaseline() {
	w.mu.Lock()
	dir := w.dir
	active := w.activeFile
	secondary := w.secondaryFile
	w.mu.Unlock()

	var dirMod, fMod, fSz, sMod, sSz int64
	if dir != "" {
		if info, err := os.Stat(dir); err == nil {
			dirMod = info.ModTime().UnixNano()
		}
	}
	if active != "" {
		if info, err := os.Stat(active); err == nil {
			fMod = info.ModTime().UnixNano()
			fSz = info.Size()
		}
	}
	if secondary != "" {
		if info, err := os.Stat(secondary); err == nil {
			sMod = info.ModTime().UnixNano()
			sSz = info.Size()
		}
	}
	w.mu.Lock()
	// A poll and a queued track event can both capture the same paths.
	// Keep the first baseline so the next poll still sees intervening edits.
	if !w.baselineReady && w.dir == dir && w.activeFile == active && w.secondaryFile == secondary {
		w.dirModNano = dirMod
		w.fileModNano = fMod
		w.fileSize = fSz
		w.secModNano = sMod
		w.secSize = sSz
		w.baselineReady = true
	}
	w.mu.Unlock()
}

func (w *DirWatcher) settleFileStat(path string, initMod, initSz int64) (settledMod, settledSz int64, ok bool) {
	settledMod, settledSz = initMod, initSz
	for attempt := 0; attempt < 2; attempt++ {
		select {
		case <-w.stopCh:
			return 0, 0, false
		case <-time.After(250 * time.Millisecond):
		}
		info2, err2 := os.Stat(path)
		if err2 != nil {
			return 0, 0, false
		}
		m2 := info2.ModTime().UnixNano()
		s2 := info2.Size()
		if m2 == settledMod && s2 == settledSz {
			break
		}
		settledMod, settledSz = m2, s2
	}
	return settledMod, settledSz, true
}

func (w *DirWatcher) verifyAndNotifyFileEdit(target string) bool {
	if target == "" {
		return false
	}
	info, err := os.Stat(target)
	if err != nil {
		return false
	}
	mod := info.ModTime().UnixNano()
	sz := info.Size()

	w.mu.Lock()
	isPrimary := platform.EqualPath(w.activeFile, target)
	isSecondary := !isPrimary && platform.EqualPath(w.secondaryFile, target)
	var prevMod, prevSz int64
	if isPrimary {
		prevMod, prevSz = w.fileModNano, w.fileSize
	} else if isSecondary {
		prevMod, prevSz = w.secModNano, w.secSize
	}
	w.mu.Unlock()

	if !isPrimary && !isSecondary {
		return false
	}
	if prevMod == mod && prevSz == sz {
		return false
	}
	settledMod, settledSz, ok := w.settleFileStat(target, mod, sz)
	if !ok {
		return false
	}
	now := time.Now()
	w.mu.Lock()
	stillTracked := (isPrimary && platform.EqualPath(w.activeFile, target)) ||
		(isSecondary && platform.EqualPath(w.secondaryFile, target))
	suppressed := w.isSuppressedLocked(target, now)
	alreadyNotified := false
	if stillTracked {
		if isPrimary {
			alreadyNotified = w.fileModNano == settledMod && w.fileSize == settledSz
			w.fileModNano = settledMod
			w.fileSize = settledSz
		} else {
			alreadyNotified = w.secModNano == settledMod && w.secSize == settledSz
			w.secModNano = settledMod
			w.secSize = settledSz
		}
	}
	w.mu.Unlock()
	if stillTracked && !suppressed && !alreadyNotified && w.onFileEdited != nil {
		w.onFileEdited(target)
		return true
	}
	return false
}

func (w *DirWatcher) pollWatchedFile(target string, isPrimary bool, prevMod, prevSz int64) (edited bool, disappeared bool) {
	if target == "" {
		return false, false
	}
	info, err := os.Stat(target)
	if err == nil {
		mod := info.ModTime().UnixNano()
		sz := info.Size()
		if prevMod == 0 {
			// Fix permanent-miss bug: if initial baseline stat failed (file transiently locked/absent),
			// adopt the first observed stat as the baseline so subsequent external edits are detected!
			w.mu.Lock()
			if isPrimary && platform.EqualPath(w.activeFile, target) {
				w.fileModNano = mod
				w.fileSize = sz
			} else if !isPrimary && platform.EqualPath(w.secondaryFile, target) {
				w.secModNano = mod
				w.secSize = sz
			}
			w.mu.Unlock()
			return false, false
		}
		if mod != prevMod || sz != prevSz {
			settledMod, settledSz, ok := w.settleFileStat(target, mod, sz)
			if !ok {
				return false, false
			}
			now := time.Now()
			w.mu.Lock()
			stillTracked := (isPrimary && platform.EqualPath(w.activeFile, target)) ||
				(!isPrimary && platform.EqualPath(w.secondaryFile, target))
			suppressed := w.isSuppressedLocked(target, now)
			alreadyNotified := false
			if stillTracked {
				if isPrimary {
					alreadyNotified = w.fileModNano == settledMod && w.fileSize == settledSz
					w.fileModNano = settledMod
					w.fileSize = settledSz
				} else {
					alreadyNotified = w.secModNano == settledMod && w.secSize == settledSz
					w.secModNano = settledMod
					w.secSize = settledSz
				}
			}
			w.mu.Unlock()
			if stillTracked && !suppressed && !alreadyNotified {
				return true, false
			}
		}
		return false, false
	}

	if os.IsNotExist(err) && prevMod != 0 {
		// Watched file disappeared even if parent directory mtime wasn't updated (e.g. SMB/cloud mounts).
		now := time.Now()
		w.mu.Lock()
		suppressed := w.isSuppressedLocked(target, now)
		if isPrimary && platform.EqualPath(w.activeFile, target) {
			w.fileModNano = 0
			w.fileSize = 0
		} else if !isPrimary && platform.EqualPath(w.secondaryFile, target) {
			w.secModNano = 0
			w.secSize = 0
		}
		w.mu.Unlock()
		if !suppressed {
			return false, true
		}
	}
	return false, false
}

func (w *DirWatcher) pollOnce() bool {
	w.mu.Lock()
	dir := w.dir
	active := w.activeFile
	secondary := w.secondaryFile
	ready := w.baselineReady
	prevDirMod := w.dirModNano
	prevFileMod := w.fileModNano
	prevFileSz := w.fileSize
	prevSecMod := w.secModNano
	prevSecSz := w.secSize
	w.mu.Unlock()

	if dir == "" {
		return false
	}
	if !ready {
		w.captureBaseline()
		return false
	}

	dirChanged := false
	if info, err := os.Stat(dir); err == nil {
		mod := info.ModTime().UnixNano()
		if prevDirMod == 0 {
			w.mu.Lock()
			if platform.EqualPath(w.dir, dir) {
				w.dirModNano = mod
			}
			w.mu.Unlock()
		} else if mod != prevDirMod {
			now := time.Now()
			w.mu.Lock()
			suppressed := now.Before(w.dirSuppressTo)
			if platform.EqualPath(w.dir, dir) {
				w.dirModNano = mod
			}
			w.mu.Unlock()
			if !suppressed {
				dirChanged = true
			}
		}
	}

	primaryEdited, primaryGone := w.pollWatchedFile(active, true, prevFileMod, prevFileSz)
	if primaryGone {
		dirChanged = true
	}

	var secEdited bool
	if secondary != "" && !platform.EqualPath(secondary, active) {
		var secGone bool
		secEdited, secGone = w.pollWatchedFile(secondary, false, prevSecMod, prevSecSz)
		if secGone {
			dirChanged = true
		}
	}

	anyChange := dirChanged || primaryEdited || secEdited
	if dirChanged && w.onDirChanged != nil {
		w.onDirChanged()
	}
	if primaryEdited && w.onFileEdited != nil {
		w.onFileEdited(active)
	}
	if secEdited && w.onFileEdited != nil {
		w.onFileEdited(secondary)
	}
	return anyChange
}
