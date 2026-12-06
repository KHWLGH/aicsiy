package app

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// DirWatcher performs zero-handle-locking periodic directory and active-file stat checks
// so newly added screenshots, external deletes, and external image edits sync automatically
// without ever locking Windows Explorer folders against rename/delete.
type DirWatcher struct {
	mu           sync.Mutex
	dir          string
	activeFile   string
	dirModNano   int64
	fileModNano  int64
	fileSize     int64
	ignorePath   string
	ignoreUntil  time.Time
	stopCh       chan struct{}
	stopped      bool
	onDirChanged func()
	onFileEdited func(path string)
}

// NewDirWatcher creates and starts a lightweight background folder/file watcher.
func NewDirWatcher(onDirChanged func(), onFileEdited func(path string)) *DirWatcher {
	w := &DirWatcher{
		stopCh:       make(chan struct{}),
		onDirChanged: onDirChanged,
		onFileEdited: onFileEdited,
	}
	go w.loop()
	return w
}

// Track updates the watched directory and active file snapshot using O(1) stat calls only
// (never calling os.ReadDir synchronously on image switch so 10k+ folders stay instant).
func (w *DirWatcher) Track(dir, activeFile string) {
	if w == nil {
		return
	}
	var dirMod int64
	if dir != "" {
		if info, err := os.Stat(dir); err == nil {
			dirMod = info.ModTime().UnixNano()
		}
	}
	var fMod, fSz int64
	if activeFile != "" {
		if info, err := os.Stat(activeFile); err == nil {
			fMod = info.ModTime().UnixNano()
			fSz = info.Size()
		}
	}
	w.mu.Lock()
	w.dir = dir
	w.activeFile = activeFile
	w.dirModNano = dirMod
	w.fileModNano = fMod
	w.fileSize = fSz
	w.mu.Unlock()
}

// SuppressPath briefly suppresses self-triggered reload events when aicsiy itself writes path.
func (w *DirWatcher) SuppressPath(path string, dur time.Duration) {
	if w == nil || path == "" {
		return
	}
	w.mu.Lock()
	w.ignorePath = filepath.Clean(path)
	w.ignoreUntil = time.Now().Add(dur)
	w.mu.Unlock()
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
		case <-ticker.C:
			w.pollOnce()
		}
	}
}

func (w *DirWatcher) pollOnce() {
	w.mu.Lock()
	dir := w.dir
	active := w.activeFile
	prevDirMod := w.dirModNano
	prevFileMod := w.fileModNano
	prevFileSz := w.fileSize
	ignorePath := w.ignorePath
	ignoreUntil := w.ignoreUntil
	w.mu.Unlock()

	if dir == "" {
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
				suppressed := time.Now().Before(ignoreUntil) && strings.EqualFold(filepath.Clean(active), ignorePath)
				w.mu.Lock()
				if w.activeFile == active {
					w.fileModNano = mod
					w.fileSize = sz
				}
				w.mu.Unlock()
				if !suppressed {
					fileEdited = true
				}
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
