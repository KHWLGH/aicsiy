//go:build windows

package platform

import (
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"aicsiy/internal/wincom"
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

// DirChangeEvent describes a zero-handle-lock filesystem notification from Windows Shell.
type DirChangeEvent struct {
	Kind    DirChangeKind
	Path    string
	NewPath string // Populated for DirChangeRename
}

var (
	kernel32Watch                  = wincom.DLL("kernel32.dll")
	user32Watch                    = wincom.DLL("user32.dll")
	shell32Watch                   = wincom.DLL("shell32.dll")
	ole32Watch                     = wincom.DLL("ole32.dll")
	procGetDriveTypeW              = kernel32Watch.NewProc("GetDriveTypeW")
	procGetModuleHandleWWatch      = kernel32Watch.NewProc("GetModuleHandleW")
	procRegisterClassExWWatch      = user32Watch.NewProc("RegisterClassExW")
	procCreateWindowExWWatch       = user32Watch.NewProc("CreateWindowExW")
	procDestroyWindowWatch         = user32Watch.NewProc("DestroyWindow")
	procDefWindowProcWWatch        = user32Watch.NewProc("DefWindowProcW")
	procGetMessageWWatch           = user32Watch.NewProc("GetMessageW")
	procDispatchMessageWWatch      = user32Watch.NewProc("DispatchMessageW")
	procPostMessageWWatch          = user32Watch.NewProc("PostMessageW")
	procPostQuitMessageWatch       = user32Watch.NewProc("PostQuitMessage")
	procSHParseDisplayName         = shell32Watch.NewProc("SHParseDisplayName")
	procSHChangeNotifyRegister     = shell32Watch.NewProc("SHChangeNotifyRegister")
	procSHChangeNotifyDeregister   = shell32Watch.NewProc("SHChangeNotifyDeregister")
	procSHChangeNotificationLock   = shell32Watch.NewProc("SHChangeNotification_Lock")
	procSHChangeNotificationUnlock = shell32Watch.NewProc("SHChangeNotification_Unlock")
	procSHGetPathFromIDListW       = shell32Watch.NewProc("SHGetPathFromIDListW")
	procCoTaskMemFreeWatch         = ole32Watch.NewProc("CoTaskMemFree")
	procCoInitializeExWatch        = ole32Watch.NewProc("CoInitializeEx")
	procCoUninitializeWatch        = ole32Watch.NewProc("CoUninitialize")
)

const (
	driveFixed   = 3
	driveRemote  = 4
	driveRAMDisk = 6

	hwndMessage      = ^uintptr(2) // HWND_MESSAGE (-3)
	wmDestroy        = 0x0002
	wmAppShellNotify = 0x8011
	wmAppUpdateDir   = 0x8012
	wmAppStopWatcher = 0x8013

	shcnrfInterruptLevel = 0x0001
	shcnrfShellLevel     = 0x0002
	shcnrfNewDelivery    = 0x8000

	shcneRenameItem = 0x00000001
	shcneCreate     = 0x00000002
	shcneDelete     = 0x00000004
	shcneUpdateDir  = 0x00001000
	shcneUpdateItem = 0x00002000
)

// IsLocalVolumePath reports whether dir resides on a fast local fixed/RAM volume
// (returning false for UNC \\server\share paths and mapped network drives so SMB/NAS
// shares never receive aggressive polling or remote interrupt watches).
func IsLocalVolumePath(dir string) bool {
	if dir == "" {
		return false
	}
	clean := filepath.Clean(dir)
	if strings.HasPrefix(clean, `\\?\UNC\`) || (strings.HasPrefix(clean, `\\`) && !strings.HasPrefix(clean, `\\?\`)) {
		return false
	}
	if strings.HasPrefix(clean, `\\?\`) {
		clean = clean[4:]
	}
	vol := filepath.VolumeName(clean)
	if len(vol) < 2 || vol[1] != ':' {
		return false
	}
	root := vol + `\`
	if procGetDriveTypeW.Find() != nil {
		return true
	}
	ptr, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return false
	}
	dt, _, _ := procGetDriveTypeW.Call(uintptr(unsafe.Pointer(ptr)))
	return dt == driveFixed || dt == driveRAMDisk
}

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type winMSG struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	ptX     int32
	ptY     int32
	lPrivate uint32
}

type shChangeNotifyEntry struct {
	pidl       uintptr
	fRecursive int32
}

var (
	watchWndClassOnce sync.Once
	watchWndClassName *uint16
	watchWndClassOK   bool
	watchInstancesMu  sync.RWMutex
	watchInstances    = make(map[uintptr]*DirPushWatcher)
)

func watchWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	watchInstancesMu.RLock()
	w := watchInstances[hwnd]
	watchInstancesMu.RUnlock()

	switch msg {
	case wmAppShellNotify:
		if w != nil {
			w.handleShellNotify(wParam, lParam)
		}
		return 0
	case wmAppUpdateDir:
		if w != nil {
			w.applyPendingDirOnThread(hwnd)
		}
		return 0
	case wmAppStopWatcher:
		if w != nil {
			w.unregisterOnThread()
		}
		_, _, _ = procDestroyWindowWatch.Call(hwnd)
		return 0
	case wmDestroy:
		if w != nil {
			w.unregisterOnThread()
		}
		_, _, _ = procPostQuitMessageWatch.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcWWatch.Call(hwnd, msg, wParam, lParam)
	return r
}

func ensureWatchWindowClass() bool {
	watchWndClassOnce.Do(func() {
		if procRegisterClassExWWatch.Find() != nil ||
			procCreateWindowExWWatch.Find() != nil ||
			procGetMessageWWatch.Find() != nil ||
			procSHParseDisplayName.Find() != nil ||
			procSHChangeNotifyRegister.Find() != nil ||
			procSHChangeNotifyDeregister.Find() != nil ||
			procSHChangeNotificationLock.Find() != nil ||
			procSHChangeNotificationUnlock.Find() != nil ||
			procSHGetPathFromIDListW.Find() != nil {
			return
		}
		cls, err := syscall.UTF16PtrFromString("AicsiyShellDirWatchMsgWindow")
		if err != nil {
			return
		}
		hInst, _, _ := procGetModuleHandleWWatch.Call(0)
		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   syscall.NewCallback(watchWndProc),
			hInstance:     hInst,
			lpszClassName: cls,
		}
		atom, _, _ := procRegisterClassExWWatch.Call(uintptr(unsafe.Pointer(&wc)))
		if atom != 0 {
			watchWndClassName = cls
			watchWndClassOK = true
		}
	})
	return watchWndClassOK
}

// DirPushWatcher uses Windows Shell SHChangeNotifyRegister on a hidden HWND_MESSAGE window
// to receive instant create/delete/rename/update notifications with ZERO open directory handles
// (never locking folders against Explorer rename or deletion).
type DirPushWatcher struct {
	mu          sync.Mutex
	hwnd        uintptr
	regID       uint32
	pendingDir  string
	activeDir   string
	stopped     bool
	onEvent     func(DirChangeEvent)
	readyCh     chan bool
	doneCh      chan struct{}
}

// NewDirPushWatcher starts a Windows Shell push directory watcher. Returns nil if unavailable.
func NewDirPushWatcher(onEvent func(DirChangeEvent)) *DirPushWatcher {
	if onEvent == nil || !ensureWatchWindowClass() {
		return nil
	}
	w := &DirPushWatcher{
		onEvent: onEvent,
		readyCh: make(chan bool, 1),
		doneCh:  make(chan struct{}),
	}
	go w.pump()
	if !<-w.readyCh {
		<-w.doneCh
		return nil
	}
	return w
}

func (w *DirPushWatcher) pump() {
	defer close(w.doneCh)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	comInited := false
	if procCoInitializeExWatch.Find() == nil {
		hr, _, _ := procCoInitializeExWatch.Call(0, coinitApartmentThreaded|coinitDisableOLE1DDE)
		if hr == 0 || hr == 1 {
			comInited = true
		}
	}
	if comInited && procCoUninitializeWatch.Find() == nil {
		defer procCoUninitializeWatch.Call()
	}

	hInst, _, _ := procGetModuleHandleWWatch.Call(0)
	hwnd, _, _ := procCreateWindowExWWatch.Call(
		0,
		uintptr(unsafe.Pointer(watchWndClassName)),
		0,
		0,
		0, 0, 0, 0,
		hwndMessage,
		0,
		hInst,
		0,
	)
	if hwnd == 0 {
		w.readyCh <- false
		return
	}

	w.mu.Lock()
	w.hwnd = hwnd
	w.mu.Unlock()

	watchInstancesMu.Lock()
	watchInstances[hwnd] = w
	watchInstancesMu.Unlock()
	defer func() {
		watchInstancesMu.Lock()
		delete(watchInstances, hwnd)
		watchInstancesMu.Unlock()
	}()

	w.readyCh <- true

	var m winMSG
	for {
		r, _, _ := procGetMessageWWatch.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		_, _, _ = procDispatchMessageWWatch.Call(uintptr(unsafe.Pointer(&m)))
	}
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
	hwnd := w.hwnd
	w.mu.Unlock()
	if hwnd != 0 {
		_, _, _ = procPostMessageWWatch.Call(hwnd, wmAppUpdateDir, 0, 0)
	}
}

// Stop unregisters Shell notifications and terminates the hidden message-pump thread cleanly.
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
	hwnd := w.hwnd
	w.mu.Unlock()
	if hwnd != 0 {
		_, _, _ = procPostMessageWWatch.Call(hwnd, wmAppStopWatcher, 0, 0)
	}
	<-w.doneCh
}

func (w *DirPushWatcher) unregisterOnThread() {
	if w.regID != 0 {
		_, _, _ = procSHChangeNotifyDeregister.Call(uintptr(w.regID))
		w.regID = 0
	}
	w.activeDir = ""
}

func (w *DirPushWatcher) applyPendingDirOnThread(hwnd uintptr) {
	w.mu.Lock()
	target := w.pendingDir
	w.mu.Unlock()

	if EqualPath(target, w.activeDir) {
		return
	}
	w.unregisterOnThread()
	if target == "" {
		return
	}
	shellDir := toShellCompatiblePath(target)
	dirPtr, err := syscall.UTF16PtrFromString(shellDir)
	if err != nil {
		return
	}
	var pidl uintptr
	hr, _, _ := procSHParseDisplayName.Call(
		uintptr(unsafe.Pointer(dirPtr)),
		0,
		uintptr(unsafe.Pointer(&pidl)),
		0,
		0,
	)
	if wincom.Failed(hr) || pidl == 0 {
		return
	}
	defer func() {
		if procCoTaskMemFreeWatch.Find() == nil {
			_, _, _ = procCoTaskMemFreeWatch.Call(pidl)
		}
	}()

	entry := shChangeNotifyEntry{
		pidl:       pidl,
		fRecursive: 0,
	}
	// SHCNRF_ShellLevel + SHCNRF_NewDelivery receives Explorer/Shell change notifications with
	// zero directory handle locks in our process (safe for folder rename/delete in Explorer & tests).
	const sources = shcnrfShellLevel | shcnrfInterruptLevel | shcnrfNewDelivery
	const events = shcneCreate | shcneDelete | shcneRenameItem | shcneUpdateItem | shcneUpdateDir
	reg, _, _ := procSHChangeNotifyRegister.Call(
		hwnd,
		sources,
		events,
		wmAppShellNotify,
		1,
		uintptr(unsafe.Pointer(&entry)),
	)
	runtime.KeepAlive(&entry)
	if reg != 0 {
		w.regID = uint32(reg)
		w.activeDir = target
	}
}

func pidlToPath(pidl uintptr) string {
	if pidl == 0 {
		return ""
	}
	var buf [32768]uint16
	ok, _, _ := procSHGetPathFromIDListW.Call(pidl, uintptr(unsafe.Pointer(&buf[0])))
	if ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:])
}

func (w *DirPushWatcher) handleShellNotify(wParam, lParam uintptr) {
	var ppidl uintptr
	var eventMask int32
	hLock, _, _ := procSHChangeNotificationLock.Call(
		wParam,
		lParam,
		uintptr(unsafe.Pointer(&ppidl)),
		uintptr(unsafe.Pointer(&eventMask)),
	)
	if hLock == 0 {
		return
	}
	var p1, p2 string
	if ppidl != 0 {
		pidls := (*[2]uintptr)(wincom.NativePointer(ppidl))
		p1 = pidlToPath(pidls[0])
		if eventMask&shcneRenameItem != 0 {
			p2 = pidlToPath(pidls[1])
		}
	}
	_, _, _ = procSHChangeNotificationUnlock.Call(hLock)

	var kind DirChangeKind
	switch {
	case eventMask&shcneRenameItem != 0:
		kind = DirChangeRename
	case eventMask&shcneCreate != 0:
		kind = DirChangeCreate
	case eventMask&shcneDelete != 0:
		kind = DirChangeDelete
	case eventMask&shcneUpdateItem != 0:
		kind = DirChangeUpdate
	case eventMask&shcneUpdateDir != 0:
		kind = DirChangeDirRescan
	default:
		return
	}
	if w.onEvent != nil {
		w.onEvent(DirChangeEvent{Kind: kind, Path: p1, NewPath: p2})
	}
}
