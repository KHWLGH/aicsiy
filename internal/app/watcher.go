package app

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"aicsiy/internal/platform"
)

// DirWatcher performs zero-handle-locking periodic directory and active-file stat checks
// completely off the UI thread so newly added screenshots, external deletes, and external
// image edits sync automatically without ever locking Explorer folders or stalling 120Hz frames.
type DirWatcher struct {
	mu            sync.Mutex
	dir           string
	activeFile    string
	baselineReady bool
	dirModNano    int64
	fileModNano   int64
	fileSize      int64
	suppressed    map[string]time.Time
	trackCh       chan struct{}
	stopCh        chan struct{}
	stopped       bool
	onDirChanged  func()
	onFileEdited  func(path string)
}

// NewDirWatcher creates and starts a lightweight background folder/file watcher.
func NewDirWatcher(onDirChanged func(), onFileEdited func(path string)) *DirWatcher {
	w := &DirWatcher{
		suppressed:   make(map[string]time.Time),
		trackCh:      make(chan struct{}, 1),
		stopCh:       make(chan struct{}),
		onDirChanged: onDirChanged,
		onFileEdited: onFileEdited,
	}
	go w.loop()
	return w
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
	w.dir = dir
	w.activeFile = activeFile
	w.baselineReady = false
	w.dirModNano = 0
	w.fileModNano = 0
	w.fileSize = 0
	w.mu.Unlock()

	select {
	case w.trackCh <- struct{}{}:
	default:
	}
}

// SuppressPath briefly suppresses self-triggered reload events when aicsiy itself writes or renames path.
// Multiple paths (e.g. both old and new paths during Rename) are tracked simultaneously.
func (w *DirWatcher) SuppressPath(path string, dur time.Duration) {
	if w == nil || path == "" {
		return
	}
	key := platform.PathKey(filepath.Clean(path))
	until := time.Now().Add(dur)
	w.mu.Lock()
	if w.suppressed == nil {
		w.suppressed = make(map[string]time.Time)
	}
	w.suppressed[key] = until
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

// Stop terminates the background watcher goroutine cleanly.
func (w *DirWatcher) Stop() {
	if w == nil {
		return
	}
	w.mu.Lock()
	if !w.stopped {
		w.stopped = true
		close(w.stopCh)
	}
	w.mu.Unlock()
}

func (w *DirWatcher) loop() {
	ticker := time.NewTicker(1200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-w.stopCh:
			return
		case <-w.trackCh:
			w.captureBaseline()
		case <-ticker.C:
			w.pollOnce()
		}
	}
}

func (w *DirWatcher) captureBaseline() {
	w.mu.Lock()
	dir := w.dir
	active := w.activeFile
	w.mu.Unlock()

	var dirMod, fMod, fSz int64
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
	w.mu.Lock()
	if w.dir == dir && w.activeFile == active {
		w.dirModNano = dirMod
		w.fileModNano = fMod
		w.fileSize = fSz
		w.baselineReady = true
	}
	w.mu.Unlock()
}

func (w *DirWatcher) pollOnce() {
	w.mu.Lock()
	dir := w.dir
	active := w.activeFile
	ready := w.baselineReady
	prevDirMod := w.dirModNano
	prevFileMod := w.fileModNano
	prevFileSz := w.fileSize
	w.mu.Unlock()

	if dir == "" {
		return
	}
	if !ready {
		w.captureBaseline()
		return
	}

	dirChanged := false
	if info, err := os.Stat(dir); err == nil {
		mod := info.ModTime().UnixNano()
		if mod != prevDirMod {
			dirChanged = true
			w.mu.Lock()
			if w.dir == dir {
				w.dirModNano = mod
			}
			w.mu.Unlock()
		}
	}

	fileEdited := false
	if active != "" {
		if info, err := os.Stat(active); err == nil {
			mod := info.ModTime().UnixNano()
			sz := info.Size()
			if (mod != prevFileMod || sz != prevFileSz) && prevFileMod != 0 {
				// Debounce external writes (250ms settle window, up to 2 checks) so half-written saves
				// from Photoshop / Snipaste / scripts finish flushing before ReloadCurrentFile runs.
				settledMod, settledSz := mod, sz
				settled := true
				for attempt := 0; attempt < 2; attempt++ {
					select {
					case <-w.stopCh:
						return
					case <-time.After(250 * time.Millisecond):
					}
					info2, err2 := os.Stat(active)
					if err2 != nil {
						settled = false
						break
					}
					m2 := info2.ModTime().UnixNano()
					s2 := info2.Size()
					if m2 == settledMod && s2 == settledSz {
						break
					}
					settledMod, settledSz = m2, s2
				}
				if settled {
					now := time.Now()
					w.mu.Lock()
					stillActive := w.activeFile == active
					suppressed := w.isSuppressedLocked(active, now)
					if stillActive {
						w.fileModNano = settledMod
						w.fileSize = settledSz
					}
					w.mu.Unlock()
					if stillActive && !suppressed {
						fileEdited = true
					}
				}
			}
		} else if os.IsNotExist(err) && prevFileMod != 0 {
			// Active file disappeared even if parent directory mtime wasn't updated (e.g. SMB/cloud mounts).
			now := time.Now()
			w.mu.Lock()
			suppressed := w.isSuppressedLocked(active, now)
			if w.activeFile == active {
				w.fileModNano = 0
				w.fileSize = 0
			}
			w.mu.Unlock()
			if !suppressed {
				dirChanged = true
			}
		}
	}

	if dirChanged && w.onDirChanged != nil {
		w.onDirChanged()
	}
	if fileEdited && w.onFileEdited != nil {
		w.onFileEdited(active)
	}
}
