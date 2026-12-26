//go:build darwin

package platform

import (
	"bytes"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

// DirChangeKind identifies the kind of filesystem event reported by DirPushWatcher.
type DirChangeKind uint8

const (
	DirChangeCreate DirChangeKind = iota + 1
	DirChangeDelete
	DirChangeRename
	DirChangeUpdate
	DirChangeDirRescan
)

// DirChangeEvent describes a native macOS kqueue filesystem notification.
type DirChangeEvent struct {
	Kind    DirChangeKind
	Path    string
	NewPath string
}

// IsLocalVolumePath reports whether dir resides on a fast local macOS volume
// (skipping /net automounts and SMB/NFS/AFP/WebDAV network filesystems).
func IsLocalVolumePath(dir string) bool {
	if dir == "" {
		return false
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	if abs == "/net" || strings.HasPrefix(abs, "/net/") {
		return false
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(abs, &st); err != nil {
		return false
	}
	var raw [16]byte
	for i, c := range st.Fstypename {
		raw[i] = byte(c)
	}
	if nul := bytes.IndexByte(raw[:], 0); nul >= 0 {
		return isLocalDarwinFSType(string(raw[:nul]))
	}
	return isLocalDarwinFSType(string(raw[:]))
}

// DirPushWatcher uses macOS kqueue EVFILT_VNODE with a self-pipe wake channel (zero CGO).
type DirPushWatcher struct {
	mu         sync.Mutex
	pendingDir string
	stopped    bool
	wakeWrite  int
	onEvent    func(DirChangeEvent)
	doneCh     chan struct{}
}

// NewDirPushWatcher starts a native macOS kqueue directory watcher. Returns nil if unavailable.
func NewDirPushWatcher(onEvent func(DirChangeEvent)) *DirPushWatcher {
	if onEvent == nil {
		return nil
	}
	kq, err := syscall.Kqueue()
	if err != nil {
		return nil
	}
	syscall.CloseOnExec(kq)

	var wakePipe [2]int
	if err := syscall.Pipe(wakePipe[:]); err != nil {
		_ = syscall.Close(kq)
		return nil
	}
	for _, fd := range wakePipe {
		syscall.CloseOnExec(fd)
		_ = syscall.SetNonblock(fd, true)
	}

	wakeChange := []syscall.Kevent_t{{
		Ident:  uint64(wakePipe[0]),
		Filter: syscall.EVFILT_READ,
		Flags:  syscall.EV_ADD | syscall.EV_CLEAR,
	}}
	if _, err := syscall.Kevent(kq, wakeChange, nil, nil); err != nil {
		_ = syscall.Close(wakePipe[0])
		_ = syscall.Close(wakePipe[1])
		_ = syscall.Close(kq)
		return nil
	}

	w := &DirPushWatcher{
		wakeWrite: wakePipe[1],
		onEvent:   onEvent,
		doneCh:    make(chan struct{}),
	}
	go w.loop(kq, wakePipe[0], wakePipe[1])
	return w
}

func (w *DirPushWatcher) signalWake() {
	var b [1]byte
	b[0] = 1
	_, _ = syscall.Write(w.wakeWrite, b[:])
}

// SetDir updates the watched local directory (pass "" to pause watching without stopping).
func (w *DirPushWatcher) SetDir(dir string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.stopped {
		w.mu.Unlock()
		return
	}
	w.pendingDir = dir
	w.mu.Unlock()
	w.signalWake()
}

// Stop terminates the kqueue watcher goroutine and closes all file descriptors cleanly.
func (w *DirPushWatcher) Stop() {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.stopped {
		w.mu.Unlock()
		return
	}
	w.stopped = true
	w.mu.Unlock()
	w.signalWake()
	<-w.doneCh
}

func (w *DirPushWatcher) loop(kq, wakeRead, wakeWrite int) {
	defer close(w.doneCh)
	var dirFD = -1
	defer func() {
		if dirFD >= 0 {
			_ = syscall.Close(dirFD)
		}
		_ = syscall.Close(wakeRead)
		_ = syscall.Close(wakeWrite)
		_ = syscall.Close(kq)
	}()

	const vnodeFlags = syscall.NOTE_WRITE |
		syscall.NOTE_DELETE |
		syscall.NOTE_RENAME |
		syscall.NOTE_EXTEND |
		syscall.NOTE_ATTRIB

	var (
		activeDir string
		events    [8]syscall.Kevent_t
		drainBuf  [64]byte
	)

	syncWatch := func() bool {
		w.mu.Lock()
		stopped := w.stopped
		target := w.pendingDir
		w.mu.Unlock()
		if stopped {
			return false
		}
		if target == activeDir {
			return true
		}
		if dirFD >= 0 {
			_ = syscall.Close(dirFD)
			dirFD = -1
			activeDir = ""
		}
		if target == "" {
			return true
		}
		fd, err := syscall.Open(target, syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
		if err != nil {
			return true
		}
		change := []syscall.Kevent_t{{
			Ident:  uint64(fd),
			Filter: syscall.EVFILT_VNODE,
			Flags:  syscall.EV_ADD | syscall.EV_CLEAR,
			Fflags: vnodeFlags,
		}}
		if _, err := syscall.Kevent(kq, change, nil, nil); err != nil {
			_ = syscall.Close(fd)
			return true
		}
		dirFD = fd
		activeDir = target
		return true
	}

	if !syncWatch() {
		return
	}

	for {
		n, err := syscall.Kevent(kq, nil, events[:], nil)
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			return
		}
		needSync := false
		emitRescan := false
		for i := 0; i < n; i++ {
			ev := events[i]
			if ev.Filter == syscall.EVFILT_READ && int(ev.Ident) == wakeRead {
				for {
					dn, derr := syscall.Read(wakeRead, drainBuf[:])
					if dn <= 0 || derr != nil {
						break
					}
				}
				needSync = true
			} else if ev.Filter == syscall.EVFILT_VNODE && dirFD >= 0 && int(ev.Ident) == dirFD {
				emitRescan = true
			}
		}
		if needSync && !syncWatch() {
			return
		}
		if emitRescan && activeDir != "" {
			w.onEvent(DirChangeEvent{Kind: DirChangeDirRescan, Path: activeDir})
		}
	}
}
