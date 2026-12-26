//go:build linux

package platform

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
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

// DirChangeEvent describes a native inotify filesystem notification on Linux.
type DirChangeEvent struct {
	Kind    DirChangeKind
	Path    string
	NewPath string
}

// IsLocalVolumePath reports whether dir resides on a fast local Linux filesystem
// (skipping NFS, CIFS/SMB, 9P, autofs, sshfs/rclone/gvfs FUSE mounts, etc.).
func IsLocalVolumePath(dir string) bool {
	if dir == "" {
		return false
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	if raw, err := os.ReadFile("/proc/self/mountinfo"); err == nil {
		if fsType, ok := longestMountFSType(string(raw), abs); ok {
			if !isLocalLinuxMountFSType(fsType) {
				return false
			}
			// Explicitly allow local FUSE filesystems (e.g. fuseblk / ntfs-3g / exfat-fuse)
			// once mountinfo confirmed they are not network mounts.
			return true
		}
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(abs, &st); err != nil {
		return false
	}
	return isLocalLinuxFSTypeMagic(int64(st.Type))
}

// DirPushWatcher uses Linux inotify + epoll with a non-blocking self-pipe wake channel (zero CGO).
type DirPushWatcher struct {
	mu         sync.Mutex
	pendingDir string
	stopped    bool
	wakeWrite  int
	onEvent    func(DirChangeEvent)
	doneCh     chan struct{}
}

// NewDirPushWatcher starts a native Linux inotify directory watcher. Returns nil if unavailable.
func NewDirPushWatcher(onEvent func(DirChangeEvent)) *DirPushWatcher {
	if onEvent == nil {
		return nil
	}
	inFD, err := syscall.InotifyInit1(syscall.IN_CLOEXEC | syscall.IN_NONBLOCK)
	if err != nil {
		return nil
	}
	epFD, err := syscall.EpollCreate1(syscall.EPOLL_CLOEXEC)
	if err != nil {
		_ = syscall.Close(inFD)
		return nil
	}
	var wakePipe [2]int
	if err := syscall.Pipe2(wakePipe[:], syscall.O_CLOEXEC|syscall.O_NONBLOCK); err != nil {
		_ = syscall.Close(epFD)
		_ = syscall.Close(inFD)
		return nil
	}
	inEv := syscall.EpollEvent{Events: syscall.EPOLLIN, Fd: int32(inFD)}
	wakeEv := syscall.EpollEvent{Events: syscall.EPOLLIN, Fd: int32(wakePipe[0])}
	if err := syscall.EpollCtl(epFD, syscall.EPOLL_CTL_ADD, inFD, &inEv); err != nil {
		_ = syscall.Close(wakePipe[0])
		_ = syscall.Close(wakePipe[1])
		_ = syscall.Close(epFD)
		_ = syscall.Close(inFD)
		return nil
	}
	if err := syscall.EpollCtl(epFD, syscall.EPOLL_CTL_ADD, wakePipe[0], &wakeEv); err != nil {
		_ = syscall.Close(wakePipe[0])
		_ = syscall.Close(wakePipe[1])
		_ = syscall.Close(epFD)
		_ = syscall.Close(inFD)
		return nil
	}

	w := &DirPushWatcher{
		wakeWrite: wakePipe[1],
		onEvent:   onEvent,
		doneCh:    make(chan struct{}),
	}
	go w.loop(inFD, epFD, wakePipe[0], wakePipe[1])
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

// Stop terminates the inotify watcher goroutine and closes all file descriptors cleanly.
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

func (w *DirPushWatcher) loop(inFD, epFD, wakeRead, wakeWrite int) {
	defer close(w.doneCh)
	defer func() {
		_ = syscall.Close(wakeRead)
		_ = syscall.Close(wakeWrite)
		_ = syscall.Close(epFD)
		_ = syscall.Close(inFD)
	}()

	const watchMask = syscall.IN_CREATE |
		syscall.IN_DELETE |
		syscall.IN_MOVED_FROM |
		syscall.IN_MOVED_TO |
		syscall.IN_CLOSE_WRITE |
		syscall.IN_DELETE_SELF |
		syscall.IN_MOVE_SELF

	var (
		wd        int = -1
		activeDir string
		epollEvs  [8]syscall.EpollEvent
		inBuf     [16384]byte
		drainBuf  [64]byte
	)

	syncWatch := func() bool {
		w.mu.Lock()
		stopped := w.stopped
		target := w.pendingDir
		w.mu.Unlock()
		if stopped {
			if wd >= 0 {
				_, _ = syscall.InotifyRmWatch(inFD, uint32(wd))
				wd = -1
			}
			return false
		}
		if target == activeDir {
			return true
		}
		if wd >= 0 {
			_, _ = syscall.InotifyRmWatch(inFD, uint32(wd))
			wd = -1
			activeDir = ""
		}
		if target == "" {
			return true
		}
		newWD, err := syscall.InotifyAddWatch(inFD, target, watchMask)
		if err == nil && newWD >= 0 {
			wd = newWD
			activeDir = target
		}
		return true
	}

	if !syncWatch() {
		return
	}

	for {
		n, err := syscall.EpollWait(epFD, epollEvs[:], -1)
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			return
		}
		needSync := false
		readInotify := false
		for i := 0; i < n; i++ {
			fd := int(epollEvs[i].Fd)
			if fd == wakeRead {
				for {
					dn, derr := syscall.Read(wakeRead, drainBuf[:])
					if dn <= 0 || derr != nil {
						break
					}
				}
				needSync = true
			} else if fd == inFD {
				readInotify = true
			}
		}
		if needSync && !syncWatch() {
			return
		}
		if !readInotify {
			continue
		}
		for {
			rn, rerr := syscall.Read(inFD, inBuf[:])
			if rn <= 0 || rerr != nil {
				break
			}
			w.dispatchInotifyBytes(inBuf[:rn], activeDir, wd)
		}
	}
}

func (w *DirPushWatcher) dispatchInotifyBytes(buf []byte, activeDir string, activeWD int) {
	const headerSize = 16 // wd(4) + mask(4) + cookie(4) + len(4)
	off := 0
	for off+headerSize <= len(buf) {
		wd := int(int32(binary.NativeEndian.Uint32(buf[off : off+4])))
		mask := binary.NativeEndian.Uint32(buf[off+4 : off+8])
		nameLen := int(binary.NativeEndian.Uint32(buf[off+12 : off+16]))
		off += headerSize
		if nameLen < 0 || off+nameLen > len(buf) {
			return
		}
		rawName := buf[off : off+nameLen]
		off += nameLen

		if mask&syscall.IN_Q_OVERFLOW != 0 {
			w.onEvent(DirChangeEvent{Kind: DirChangeDirRescan, Path: activeDir})
			continue
		}
		if activeWD < 0 || wd != activeWD {
			continue
		}
		var fullPath string
		if nameLen > 0 {
			if nul := bytes.IndexByte(rawName, 0); nul >= 0 {
				rawName = rawName[:nul]
			}
			if len(rawName) > 0 {
				fullPath = filepath.Join(activeDir, string(rawName))
			}
		}
		switch {
		case mask&(syscall.IN_DELETE_SELF|syscall.IN_MOVE_SELF|syscall.IN_IGNORED) != 0:
			w.onEvent(DirChangeEvent{Kind: DirChangeDirRescan, Path: activeDir})
		case mask&syscall.IN_CREATE != 0:
			w.onEvent(DirChangeEvent{Kind: DirChangeCreate, Path: fullPath})
		case mask&syscall.IN_DELETE != 0:
			w.onEvent(DirChangeEvent{Kind: DirChangeDelete, Path: fullPath})
		case mask&(syscall.IN_MOVED_FROM|syscall.IN_MOVED_TO) != 0:
			w.onEvent(DirChangeEvent{Kind: DirChangeRename, Path: fullPath})
		case mask&syscall.IN_CLOSE_WRITE != 0:
			w.onEvent(DirChangeEvent{Kind: DirChangeUpdate, Path: fullPath})
		}
	}
}
