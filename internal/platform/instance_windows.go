//go:build windows

package platform

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32IPC             = syscall.NewLazyDLL("kernel32.dll")
	procCreateNamedPipeW    = kernel32IPC.NewProc("CreateNamedPipeW")
	procConnectNamedPipe    = kernel32IPC.NewProc("ConnectNamedPipe")
	procDisconnectNamedPipe = kernel32IPC.NewProc("DisconnectNamedPipe")
	procWaitNamedPipeW      = kernel32IPC.NewProc("WaitNamedPipeW")
	procCancelIoEx          = kernel32IPC.NewProc("CancelIoEx")
	procCreateEventW        = kernel32IPC.NewProc("CreateEventW")
	procSetEvent            = kernel32IPC.NewProc("SetEvent")
	procResetEvent          = kernel32IPC.NewProc("ResetEvent")
	procWaitForMultiple     = kernel32IPC.NewProc("WaitForMultipleObjects")
	procGetOverlappedResult = kernel32IPC.NewProc("GetOverlappedResult")
	procFlushFileBuffers    = kernel32IPC.NewProc("FlushFileBuffers")
	procOpenProcessIPC      = kernel32IPC.NewProc("OpenProcess")
	procGetExitCodeProcIPC  = kernel32IPC.NewProc("GetExitCodeProcess")
)

type ipcPayload struct {
	Paths  []string `json:"paths,omitempty"`
	Action string   `json:"action,omitempty"`
}

var (
	activeInstMu  sync.Mutex
	activeInstDir string
	activeInstID  string
)

func sanitizedIPCUser() string {
	user := os.Getenv("USERNAME")
	if user == "" {
		user = "default"
	}
	var b strings.Builder
	for _, r := range strings.ToLower(user) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "default"
	}
	return b.String()
}

func defaultInstanceDir() string {
	return filepath.Join(os.TempDir(), "aicsiy-ipc-"+sanitizedIPCUser())
}

func instancePipeNameFor(id string) string {
	return `\\.\pipe\aicsiy-ipc-` + sanitizedIPCUser() + `-` + id
}

func writeInstanceMarker(dir, id string) {
	if dir == "" || id == "" {
		return
	}
	_ = os.MkdirAll(dir, 0o700)
	path := filepath.Join(dir, id+".inst")
	payload := strconv.FormatInt(time.Now().UnixNano(), 10)
	_ = os.WriteFile(path, []byte(payload), 0o600)
}

func removeInstanceMarker(dir, id string) {
	if dir == "" || id == "" {
		return
	}
	_ = os.Remove(filepath.Join(dir, id+".inst"))
}

// MarkInstanceActive records that the current process window just gained focus so subsequent
// Explorer double-clicks route cleanly to the most-recently-focused window in multi-instance setups.
func MarkInstanceActive() {
	activeInstMu.Lock()
	dir, id := activeInstDir, activeInstID
	activeInstMu.Unlock()
	if dir != "" && id != "" {
		writeInstanceMarker(dir, id)
	}
}

func isPIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	const processQueryLimitedInfo = 0x1000
	const stillActive = 259
	h, _, _ := procOpenProcessIPC.Call(processQueryLimitedInfo, 0, uintptr(pid))
	if h == 0 {
		return false
	}
	defer syscall.CloseHandle(syscall.Handle(h))
	var code uint32
	ok, _, _ := procGetExitCodeProcIPC.Call(h, uintptr(unsafe.Pointer(&code)))
	return ok != 0 && code == stillActive
}

// TryForwardToExistingInstance attempts to send CLI open targets to the most-recently-focused
// already-running aicsiy instance over its per-instance Windows Named Pipe.
func TryForwardToExistingInstance(paths []string, action string) bool {
	return tryForwardInDir(defaultInstanceDir(), strconv.Itoa(os.Getpid()), paths, action)
}

func tryForwardInDir(dir, skipID string, paths []string, action string) bool {
	if len(paths) == 0 && action == "" {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		return false
	}
	type candidate struct {
		id   string
		path string
		ts   int64
	}
	cands := make([]candidate, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".inst") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".inst")
		if id == "" || id == skipID {
			continue
		}
		full := filepath.Join(dir, e.Name())
		var ts int64
		if b, err := os.ReadFile(full); err == nil {
			ts, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		}
		if ts == 0 {
			if info, err := e.Info(); err == nil {
				ts = info.ModTime().UnixNano()
			}
		}
		cands = append(cands, candidate{id: id, path: full, ts: ts})
	}
	if len(cands) == 0 {
		return false
	}
	// Route to the most-recently-focused window first.
	sort.Slice(cands, func(i, j int) bool {
		return cands[i].ts > cands[j].ts
	})

	raw, err := json.Marshal(ipcPayload{Paths: paths, Action: action})
	if err != nil {
		return false
	}
	for _, c := range cands {
		if delivered, notFound := trySendToPipe(instancePipeNameFor(c.id), raw); delivered {
			return true
		} else if notFound {
			// Prune dead PID markers cleanly so stale crashed instances never linger.
			if pid, perr := strconv.Atoi(c.id); perr == nil && !isPIDAlive(pid) {
				_ = os.Remove(c.path)
			}
		}
	}
	return false
}

func trySendToPipe(pipeName string, raw []byte) (delivered bool, notFound bool) {
	namePtr, err := syscall.UTF16PtrFromString(pipeName)
	if err != nil {
		return false, false
	}
	const genericRW = syscall.GENERIC_READ | syscall.GENERIC_WRITE
	const errFileNotFound = syscall.Errno(2)
	h, err := syscall.CreateFile(namePtr, genericRW, 0, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		if err == errFileNotFound {
			return false, true
		}
		// Brief retry if server is momentarily cycling between connections.
		if procWaitNamedPipeW.Find() == nil {
			ok, _, _ := procWaitNamedPipeW.Call(uintptr(unsafe.Pointer(namePtr)), 80)
			if ok != 0 {
				h, err = syscall.CreateFile(namePtr, genericRW, 0, nil, syscall.OPEN_EXISTING, 0, 0)
			}
		}
		if err != nil {
			return false, err == errFileNotFound
		}
	}
	defer syscall.CloseHandle(h)

	// Guard IPC write+ACK with a tight timeout so a hung existing window can never freeze a new launch.
	resultCh := make(chan bool, 1)
	go func() {
		var written uint32
		if err := syscall.WriteFile(h, raw, &written, nil); err != nil || int(written) != len(raw) {
			resultCh <- false
			return
		}
		var ack [8]byte
		var n uint32
		if err := syscall.ReadFile(h, ack[:], &n, nil); err != nil {
			resultCh <- false
			return
		}
		resultCh <- (n >= 2 && ack[0] == 'O' && ack[1] == 'K')
	}()

	select {
	case ok := <-resultCh:
		return ok, false
	case <-time.After(600 * time.Millisecond):
		if procCancelIoEx.Find() == nil {
			_, _, _ = procCancelIoEx.Call(uintptr(h), 0)
		}
		return false, false
	}
}

// StartInstanceListener listens on a unique per-instance Windows Named Pipe using overlapped I/O
// and a dedicated stop event, so multiple concurrent windows never race on pipe ownership or
// accidentally wake each other on shutdown.
func StartInstanceListener(onIncoming func(paths []string, action string)) func() {
	dir := defaultInstanceDir()
	id := strconv.Itoa(os.Getpid())
	activeInstMu.Lock()
	activeInstDir = dir
	activeInstID = id
	activeInstMu.Unlock()
	return startInstanceListenerWithID(dir, id, onIncoming)
}

func startInstanceListenerWithID(dir, id string, onIncoming func(paths []string, action string)) func() {
	if onIncoming == nil || procCreateNamedPipeW.Find() != nil || procCreateEventW.Find() != nil {
		return func() {}
	}
	pipeName := instancePipeNameFor(id)
	namePtr, err := syscall.UTF16PtrFromString(pipeName)
	if err != nil {
		return func() {}
	}

	stopEv, _, _ := procCreateEventW.Call(0, 1, 0, 0) // manual-reset stop event
	ioEv, _, _ := procCreateEventW.Call(0, 1, 0, 0)   // manual-reset overlapped I/O event
	if stopEv == 0 || ioEv == 0 {
		if stopEv != 0 {
			_ = syscall.CloseHandle(syscall.Handle(stopEv))
		}
		if ioEv != 0 {
			_ = syscall.CloseHandle(syscall.Handle(ioEv))
		}
		return func() {}
	}

	const (
		pipeAccessDuplex    = 0x00000003
		fileFlagOverlapped  = 0x40000000
		pipeTypeMessage     = 0x00000004
		pipeReadmodeMessage = 0x00000002
		pipeWait            = 0x00000000
		errorPipeConnected  = syscall.Errno(535)
		errorIOPending      = syscall.Errno(997)
		waitObject0         = 0
		waitObject1         = 1
		waitInfinite        = 0xFFFFFFFF
		invalidHandleValue  = ^uintptr(0)
	)

	var stopped atomic.Bool
	done := make(chan struct{})
	ready := make(chan struct{})
	writeInstanceMarker(dir, id)

	go func() {
		defer close(done)
		defer func() {
			removeInstanceMarker(dir, id)
			_ = syscall.CloseHandle(syscall.Handle(ioEv))
			_ = syscall.CloseHandle(syscall.Handle(stopEv))
		}()

		buf := make([]byte, 64*1024)
		readySignaled := false
		signalReady := func() {
			if !readySignaled {
				readySignaled = true
				close(ready)
			}
		}

		for !stopped.Load() {
			h, _, _ := procCreateNamedPipeW.Call(
				uintptr(unsafe.Pointer(namePtr)),
				pipeAccessDuplex|fileFlagOverlapped,
				pipeTypeMessage|pipeReadmodeMessage|pipeWait,
				1, // Strictly 1 instance per unique per-PID pipe: zero cross-process contention
				4096,
				65536,
				0,
				0,
			)
			if h == 0 || h == invalidHandleValue {
				signalReady()
				return
			}
			signalReady()

			_, _, _ = procResetEvent.Call(ioEv)
			var ov syscall.Overlapped
			ov.HEvent = syscall.Handle(ioEv)
			r, _, callErr := procConnectNamedPipe.Call(h, uintptr(unsafe.Pointer(&ov)))

			connected := false
			if r != 0 || callErr == errorPipeConnected {
				connected = true
			} else if callErr == errorIOPending {
				handles := [2]uintptr{stopEv, ioEv}
				wr, _, _ := procWaitForMultiple.Call(2, uintptr(unsafe.Pointer(&handles[0])), 0, waitInfinite)
				if wr == waitObject0 || stopped.Load() {
					if procCancelIoEx.Find() == nil {
						_, _, _ = procCancelIoEx.Call(h, uintptr(unsafe.Pointer(&ov)))
					}
					_ = syscall.CloseHandle(syscall.Handle(h))
					return
				}
				if wr == waitObject1 {
					var dummy uint32
					ok, _, _ := procGetOverlappedResult.Call(h, uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&dummy)), 0)
					connected = ok != 0
				}
			}

			if stopped.Load() {
				_ = syscall.CloseHandle(syscall.Handle(h))
				return
			}

			if connected {
				if n, ok := readOverlappedBounded(syscall.Handle(h), buf, stopEv, ioEv, 500); ok && n > 0 {
					var msg ipcPayload
					if json.Unmarshal(buf[:n], &msg) == nil && (len(msg.Paths) > 0 || msg.Action != "") {
						_ = writeOverlappedBounded(syscall.Handle(h), []byte("OK"), stopEv, ioEv, 300)
						_, _, _ = procFlushFileBuffers.Call(h)
						onIncoming(msg.Paths, msg.Action)
					}
				}
				_, _, _ = procDisconnectNamedPipe.Call(h)
			}
			_ = syscall.CloseHandle(syscall.Handle(h))
		}
	}()

	<-ready

	var stopOnce sync.Once
	return func() {
		stopOnce.Do(func() {
			stopped.Store(true)
			removeInstanceMarker(dir, id)
			_, _, _ = procSetEvent.Call(stopEv)
			select {
			case <-done:
			case <-time.After(300 * time.Millisecond):
			}
		})
	}
}

func readOverlappedBounded(h syscall.Handle, buf []byte, stopEv, ioEv uintptr, timeoutMs uint32) (uint32, bool) {
	const errorIOPending = syscall.Errno(997)
	_, _, _ = procResetEvent.Call(ioEv)
	var ov syscall.Overlapped
	ov.HEvent = syscall.Handle(ioEv)
	var n uint32
	err := syscall.ReadFile(h, buf, &n, &ov)
	if err == nil {
		return n, true
	}
	if err != errorIOPending {
		return 0, false
	}
	handles := [2]uintptr{stopEv, ioEv}
	wr, _, _ := procWaitForMultiple.Call(2, uintptr(unsafe.Pointer(&handles[0])), 0, uintptr(timeoutMs))
	if wr != 1 {
		if procCancelIoEx.Find() == nil {
			_, _, _ = procCancelIoEx.Call(uintptr(h), uintptr(unsafe.Pointer(&ov)))
		}
		return 0, false
	}
	ok, _, _ := procGetOverlappedResult.Call(uintptr(h), uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&n)), 0)
	return n, ok != 0
}

func writeOverlappedBounded(h syscall.Handle, data []byte, stopEv, ioEv uintptr, timeoutMs uint32) bool {
	const errorIOPending = syscall.Errno(997)
	_, _, _ = procResetEvent.Call(ioEv)
	var ov syscall.Overlapped
	ov.HEvent = syscall.Handle(ioEv)
	var n uint32
	err := syscall.WriteFile(h, data, &n, &ov)
	if err == nil {
		return int(n) == len(data)
	}
	if err != errorIOPending {
		return false
	}
	handles := [2]uintptr{stopEv, ioEv}
	wr, _, _ := procWaitForMultiple.Call(2, uintptr(unsafe.Pointer(&handles[0])), 0, uintptr(timeoutMs))
	if wr != 1 {
		if procCancelIoEx.Find() == nil {
			_, _, _ = procCancelIoEx.Call(uintptr(h), uintptr(unsafe.Pointer(&ov)))
		}
		return false
	}
	ok, _, _ := procGetOverlappedResult.Call(uintptr(h), uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&n)), 0)
	return ok != 0 && int(n) == len(data)
}

var _ = fmt.Sprintf
