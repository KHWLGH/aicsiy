//go:build windows

package platform

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"runtime"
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
	kernel32IPC              = syscall.NewLazyDLL("kernel32.dll")
	user32IPC                = syscall.NewLazyDLL("user32.dll")
	procCreateNamedPipeW     = kernel32IPC.NewProc("CreateNamedPipeW")
	procConnectNamedPipe     = kernel32IPC.NewProc("ConnectNamedPipe")
	procDisconnectNamedPipe  = kernel32IPC.NewProc("DisconnectNamedPipe")
	procWaitNamedPipeW       = kernel32IPC.NewProc("WaitNamedPipeW")
	procCancelIoEx           = kernel32IPC.NewProc("CancelIoEx")
	procCreateEventW         = kernel32IPC.NewProc("CreateEventW")
	procSetEvent             = kernel32IPC.NewProc("SetEvent")
	procResetEvent           = kernel32IPC.NewProc("ResetEvent")
	procCreateMutexW         = kernel32IPC.NewProc("CreateMutexW")
	procReleaseMutex         = kernel32IPC.NewProc("ReleaseMutex")
	procWaitForSingleObject  = kernel32IPC.NewProc("WaitForSingleObject")
	procWaitForMultiple      = kernel32IPC.NewProc("WaitForMultipleObjects")
	procGetOverlappedResult  = kernel32IPC.NewProc("GetOverlappedResult")
	procOpenProcessIPC       = kernel32IPC.NewProc("OpenProcess")
	procGetExitCodeProcIPC   = kernel32IPC.NewProc("GetExitCodeProcess")
	procGetProcessTimesIPC   = kernel32IPC.NewProc("GetProcessTimes")
	procProcessIdToSessionId = kernel32IPC.NewProc("ProcessIdToSessionId")
	procAllowSetForeground   = user32IPC.NewProc("AllowSetForegroundWindow")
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

func currentSessionID() uint32 {
	if procProcessIdToSessionId.Find() != nil {
		return 0
	}
	var sid uint32
	ok, _, _ := procProcessIdToSessionId.Call(uintptr(os.Getpid()), uintptr(unsafe.Pointer(&sid)))
	if ok == 0 {
		return 0
	}
	return sid
}

// sanitizedIPCUser builds a collision-free ASCII namespace incorporating an FNV-64a hash of the
// full UTF-8 Windows username (supporting CJK/Unicode accounts) AND the Windows Session ID (isolating RDP sessions).
func sanitizedIPCUser() string {
	user := os.Getenv("USERNAME")
	if user == "" {
		user = "default"
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(strings.ToLower(user)))
	return fmt.Sprintf("u%016x-s%d", h.Sum64(), currentSessionID())
}

func defaultInstanceDir() string {
	return filepath.Join(os.TempDir(), "aicsiy-ipc-"+sanitizedIPCUser())
}

func instancePipeNameFor(id string) string {
	return `\\.\pipe\aicsiy-ipc-` + sanitizedIPCUser() + `-` + id
}

func processCreationTime100ns(pid int) uint64 {
	if pid <= 0 || procOpenProcessIPC.Find() != nil || procGetProcessTimesIPC.Find() != nil {
		return 0
	}
	const processQueryLimitedInfo = 0x1000
	h, _, _ := procOpenProcessIPC.Call(processQueryLimitedInfo, 0, uintptr(pid))
	if h == 0 {
		return 0
	}
	defer syscall.CloseHandle(syscall.Handle(h))
	var create, exit, kernel, user syscall.Filetime
	ok, _, _ := procGetProcessTimesIPC.Call(
		h,
		uintptr(unsafe.Pointer(&create)),
		uintptr(unsafe.Pointer(&exit)),
		uintptr(unsafe.Pointer(&kernel)),
		uintptr(unsafe.Pointer(&user)),
	)
	if ok == 0 {
		return 0
	}
	return uint64(create.HighDateTime)<<32 | uint64(create.LowDateTime)
}

func writeInstanceMarker(dir, id string) {
	if dir == "" || id == "" {
		return
	}
	_ = os.MkdirAll(dir, 0o700)
	path := filepath.Join(dir, id+".inst")
	var createTS uint64
	if pid, err := strconv.Atoi(id); err == nil && pid == os.Getpid() {
		createTS = processCreationTime100ns(pid)
	}
	payload := fmt.Sprintf("%d|%d", time.Now().UnixNano(), createTS)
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

// BeginInstanceBootstrap serializes simultaneous cold-start launches (e.g. selecting 5 images
// in Windows Explorer and pressing Enter) via a short-lived per-user named mutex so the first
// process claims the window and processes #2..#5 cleanly forward their files to it instead of
// spawning 5 concurrent GPU processes. Call release() immediately after StartInstanceListener returns.
func BeginInstanceBootstrap(tryForward bool, paths []string, action string) (forwarded bool, release func()) {
	noop := func() {}
	if procCreateMutexW.Find() != nil || procWaitForSingleObject.Find() != nil {
		if tryForward && TryForwardToExistingInstance(paths, action) {
			return true, noop
		}
		return false, noop
	}
	mtxName, err := syscall.UTF16PtrFromString(`Local\aicsiy-launch-` + sanitizedIPCUser())
	if err != nil {
		if tryForward && TryForwardToExistingInstance(paths, action) {
			return true, noop
		}
		return false, noop
	}
	hMtx, _, _ := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(mtxName)))
	if hMtx == 0 {
		if tryForward && TryForwardToExistingInstance(paths, action) {
			return true, noop
		}
		return false, noop
	}
	const (
		waitObject0   = 0
		waitAbandoned = 0x00000080
	)
	wr, _, _ := procWaitForSingleObject.Call(hMtx, 1500)
	held := wr == waitObject0 || wr == waitAbandoned
	var relOnce sync.Once
	rel := func() {
		relOnce.Do(func() {
			if held && procReleaseMutex.Find() == nil {
				_, _, _ = procReleaseMutex.Call(hMtx)
			}
			_ = syscall.CloseHandle(syscall.Handle(hMtx))
		})
	}
	if tryForward && TryForwardToExistingInstance(paths, action) {
		rel()
		return true, noop
	}
	return false, rel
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
		id       string
		path     string
		ts       int64
		createTS uint64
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
		var createTS uint64
		if b, err := os.ReadFile(full); err == nil {
			txt := strings.TrimSpace(string(b))
			if before, after, ok := strings.Cut(txt, "|"); ok {
				ts, _ = strconv.ParseInt(before, 10, 64)
				createTS, _ = strconv.ParseUint(after, 10, 64)
			} else {
				ts, _ = strconv.ParseInt(txt, 10, 64)
			}
		}
		if ts == 0 {
			if info, err := e.Info(); err == nil {
				ts = info.ModTime().UnixNano()
			}
		}
		cands = append(cands, candidate{id: id, path: full, ts: ts, createTS: createTS})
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
		pid, hasPID := 0, false
		if p, perr := strconv.Atoi(c.id); perr == nil && p > 0 {
			pid, hasPID = p, true
			if !isPIDAlive(pid) {
				_ = os.Remove(c.path)
				continue
			}
			// Guard against Windows PID recycling: if creation time mismatches, remove stale marker!
			if c.createTS > 0 {
				if actual := processCreationTime100ns(pid); actual > 0 && actual != c.createTS {
					_ = os.Remove(c.path)
					continue
				}
			}
			// Grant the target process foreground activation rights before handing off the file!
			if procAllowSetForeground.Find() == nil {
				_, _, _ = procAllowSetForeground.Call(uintptr(pid))
			}
		}
		if delivered, notFound := trySendToPipe(instancePipeNameFor(c.id), raw, hasPID); delivered {
			return true
		} else if notFound && hasPID && !isPIDAlive(pid) {
			_ = os.Remove(c.path)
		}
	}
	return false
}

func cancelAndDrainOverlapped(h syscall.Handle, ov *syscall.Overlapped) {
	if procCancelIoEx.Find() == nil {
		_, _, _ = procCancelIoEx.Call(uintptr(h), uintptr(unsafe.Pointer(ov)))
	}
	var transferred uint32
	// bWait=1 (TRUE) is mandatory after CancelIoEx so the kernel finishes touching &ov and
	// any associated I/O buffers before the caller frees or reuses them.
	_, _, _ = procGetOverlappedResult.Call(
		uintptr(h),
		uintptr(unsafe.Pointer(ov)),
		uintptr(unsafe.Pointer(&transferred)),
		1,
	)
}

func trySendToPipe(pipeName string, raw []byte, retryTransient bool) (delivered bool, notFound bool) {
	return trySendToPipeTimeout(pipeName, raw, retryTransient, 1500*time.Millisecond)
}

func trySendToPipeTimeout(pipeName string, raw []byte, retryTransient bool, timeout time.Duration) (delivered bool, notFound bool) {
	namePtr, err := syscall.UTF16PtrFromString(pipeName)
	if err != nil {
		return false, false
	}
	if procCreateEventW.Find() != nil || procWaitForSingleObject.Find() != nil || procGetOverlappedResult.Find() != nil {
		return false, false
	}
	const (
		genericRW          = syscall.GENERIC_READ | syscall.GENERIC_WRITE
		fileFlagOverlapped = 0x40000000
		errFileNotFound    = syscall.Errno(2)
		errPipeBusy        = syscall.Errno(231)
		errorIOPending     = syscall.Errno(997)
		errorMoreData      = syscall.Errno(234)
		waitObject0        = 0
	)
	if timeout <= 0 {
		timeout = 1500 * time.Millisecond
	}
	deadline := time.Now().Add(timeout)
	remainingMs := func() uint32 {
		rem := time.Until(deadline)
		if rem <= 0 {
			return 0
		}
		ms := rem.Milliseconds()
		if ms < 1 {
			return 1
		}
		return uint32(ms)
	}

	var h syscall.Handle
	notFoundRetries := 0
	for {
		h, err = syscall.CreateFile(namePtr, genericRW, 0, nil, syscall.OPEN_EXISTING, fileFlagOverlapped, 0)
		if err == nil {
			break
		}
		rem := remainingMs()
		if rem == 0 {
			break
		}
		if err == errPipeBusy {
			waitMs := min(rem, uint32(150))
			if procWaitNamedPipeW.Find() == nil {
				_, _, _ = procWaitNamedPipeW.Call(uintptr(unsafe.Pointer(namePtr)), uintptr(waitMs))
			} else {
				time.Sleep(time.Duration(min(waitMs, uint32(25))) * time.Millisecond)
			}
			continue
		}
		if err == errFileNotFound && retryTransient && notFoundRetries < 3 {
			notFoundRetries++
			time.Sleep(25 * time.Millisecond)
			continue
		}
		break
	}
	if err != nil {
		return false, err == errFileNotFound
	}
	defer syscall.CloseHandle(h)

	ioEv, _, _ := procCreateEventW.Call(0, 1, 0, 0)
	if ioEv == 0 {
		return false, false
	}
	defer syscall.CloseHandle(syscall.Handle(ioEv))

	// Guard IPC write+ACK with bounded overlapped I/O on the calling goroutine so CloseHandle
	// can never race with an in-flight I/O or orphan a blocked goroutine.
	_, _, _ = procResetEvent.Call(ioEv)
	var ov syscall.Overlapped
	ov.HEvent = syscall.Handle(ioEv)
	var written uint32
	err = syscall.WriteFile(h, raw, &written, &ov)
	switch err {
	case nil:
		if int(written) != len(raw) {
			return false, false
		}
	case errorIOPending:
		wr, _, _ := procWaitForSingleObject.Call(ioEv, uintptr(remainingMs()))
		if wr != waitObject0 {
			cancelAndDrainOverlapped(h, &ov)
			runtime.KeepAlive(raw)
			return false, false
		}
		ok, _, _ := procGetOverlappedResult.Call(uintptr(h), uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&written)), 1)
		runtime.KeepAlive(raw)
		if ok == 0 || int(written) != len(raw) {
			return false, false
		}
	default:
		return false, false
	}

	rem := remainingMs()
	if rem == 0 {
		return false, false
	}
	var ack [8]byte
	var n uint32
	_, _, _ = procResetEvent.Call(ioEv)
	ov = syscall.Overlapped{HEvent: syscall.Handle(ioEv)}
	err = syscall.ReadFile(h, ack[:], &n, &ov)
	switch err {
	case nil, errorMoreData:
	case errorIOPending:
		wr, _, _ := procWaitForSingleObject.Call(ioEv, uintptr(rem))
		if wr != waitObject0 {
			cancelAndDrainOverlapped(h, &ov)
			runtime.KeepAlive(&ack)
			return false, false
		}
		ok, _, gerr := procGetOverlappedResult.Call(uintptr(h), uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&n)), 1)
		runtime.KeepAlive(&ack)
		if ok == 0 && gerr != errorMoreData {
			return false, false
		}
	default:
		return false, false
	}
	return n >= 2 && ack[0] == 'O' && ack[1] == 'K', false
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
		pipeAccessDuplex        = 0x00000003
		fileFlagOverlapped      = 0x40000000
		pipeTypeMessage         = 0x00000004
		pipeReadmodeMessage     = 0x00000002
		pipeWait                = 0x00000000
		pipeRejectRemoteClients = 0x00000008
		errorPipeConnected      = syscall.Errno(535)
		errorIOPending          = syscall.Errno(997)
		waitObject0             = 0
		waitObject1             = 1
		waitInfinite            = 0xFFFFFFFF
		invalidHandleValue      = ^uintptr(0)
	)

	var stopped atomic.Bool
	done := make(chan struct{})
	ready := make(chan struct{})
	writeInstanceMarker(dir, id)

	createPipeInstance := func() uintptr {
		h, _, _ := procCreateNamedPipeW.Call(
			uintptr(unsafe.Pointer(namePtr)),
			pipeAccessDuplex|fileFlagOverlapped,
			pipeTypeMessage|pipeReadmodeMessage|pipeWait|pipeRejectRemoteClients,
			8, // Allow overlapping listener instances so burst forwards never hit ERROR_FILE_NOT_FOUND!
			4096,
			65536,
			0,
			0,
		)
		return h
	}

	go func() {
		defer close(done)
		defer func() {
			removeInstanceMarker(dir, id)
			_ = syscall.CloseHandle(syscall.Handle(ioEv))
			_ = syscall.CloseHandle(syscall.Handle(stopEv))
		}()

		readySignaled := false
		signalReady := func() {
			if !readySignaled {
				readySignaled = true
				close(ready)
			}
		}

		nextH := createPipeInstance()
		for !stopped.Load() {
			h := nextH
			nextH = 0
			if h == 0 || h == invalidHandleValue {
				h = createPipeInstance()
			}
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
				if wr != waitObject1 || stopped.Load() {
					cancelAndDrainOverlapped(syscall.Handle(h), &ov)
					_ = syscall.CloseHandle(syscall.Handle(h))
					return
				}
				var dummy uint32
				ok, _, _ := procGetOverlappedResult.Call(h, uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&dummy)), 1)
				connected = ok != 0
			}

			if stopped.Load() {
				_ = syscall.CloseHandle(syscall.Handle(h))
				return
			}

			// Immediately pre-create the next listening pipe instance BEFORE reading/disconnecting
			// so concurrent burst senders never see a zero-instance gap!
			if !stopped.Load() {
				nextH = createPipeInstance()
			}

			if connected {
				if payload, ok := readOverlappedMessage(syscall.Handle(h), stopEv, ioEv, 600); ok && len(payload) > 0 {
					var msg ipcPayload
					if json.Unmarshal(payload, &msg) == nil && (len(msg.Paths) > 0 || msg.Action != "") {
						ackOK := writeOverlappedBounded(syscall.Handle(h), []byte("OK"), stopEv, ioEv, 300)
						onIncoming(msg.Paths, msg.Action)
						if ackOK {
							waitForPipeClientClose(syscall.Handle(h), stopEv, ioEv, 150)
						}
					}
				}
				_, _, _ = procDisconnectNamedPipe.Call(h)
			}
			_ = syscall.CloseHandle(syscall.Handle(h))
		}
		if nextH != 0 && nextH != invalidHandleValue {
			_ = syscall.CloseHandle(syscall.Handle(nextH))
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

// readOverlappedMessage reads a complete message-mode named pipe payload (handling ERROR_MORE_DATA
// across multiple chunks up to 2 MiB so huge multi-file selections never truncate at 64 KiB).
func readOverlappedMessage(h syscall.Handle, stopEv, ioEv uintptr, timeoutMs uint32) ([]byte, bool) {
	const (
		errorIOPending = syscall.Errno(997)
		errorMoreData  = syscall.Errno(234)
		maxPayloadSize = 2 << 20
	)
	chunk := make([]byte, 32*1024)
	var out []byte
	for len(out) < maxPayloadSize {
		_, _, _ = procResetEvent.Call(ioEv)
		var ov syscall.Overlapped
		ov.HEvent = syscall.Handle(ioEv)
		var n uint32
		err := syscall.ReadFile(h, chunk, &n, &ov)
		switch err {
		case nil:
			out = append(out, chunk[:n]...)
			return out, true
		case errorMoreData:
			if n == 0 {
				_, _, _ = procGetOverlappedResult.Call(uintptr(h), uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&n)), 0)
			}
			if n == 0 && ov.InternalHigh > 0 && ov.InternalHigh <= uintptr(len(chunk)) {
				n = uint32(ov.InternalHigh)
			}
			if n == 0 {
				return nil, false
			}
			out = append(out, chunk[:n]...)
			continue
		case errorIOPending:
			handles := [2]uintptr{stopEv, ioEv}
			wr, _, _ := procWaitForMultiple.Call(2, uintptr(unsafe.Pointer(&handles[0])), 0, uintptr(timeoutMs))
			if wr != 1 {
				cancelAndDrainOverlapped(h, &ov)
				runtime.KeepAlive(chunk)
				return nil, false
			}
			ok, _, gerr := procGetOverlappedResult.Call(uintptr(h), uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&n)), 1)
			runtime.KeepAlive(chunk)
			if ok != 0 {
				if n == 0 && ov.InternalHigh > 0 && ov.InternalHigh <= uintptr(len(chunk)) {
					n = uint32(ov.InternalHigh)
				}
				out = append(out, chunk[:n]...)
				return out, true
			}
			if gerr == errorMoreData {
				if n == 0 && ov.InternalHigh > 0 && ov.InternalHigh <= uintptr(len(chunk)) {
					n = uint32(ov.InternalHigh)
				}
				if n == 0 {
					return nil, false
				}
				out = append(out, chunk[:n]...)
				continue
			}
			return nil, false
		default:
			return nil, false
		}
	}
	return out, len(out) > 0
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
		cancelAndDrainOverlapped(h, &ov)
		runtime.KeepAlive(data)
		return false
	}
	ok, _, _ := procGetOverlappedResult.Call(uintptr(h), uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&n)), 1)
	runtime.KeepAlive(data)
	return ok != 0 && int(n) == len(data)
}

// waitForPipeClientClose performs a bounded overlapped read waiting for the client to read our
// ACK and close its pipe handle (completing immediately with ERROR_BROKEN_PIPE), replacing
// blocking FlushFileBuffers so a stalled client can never wedge the listener or shutdown.
func waitForPipeClientClose(h syscall.Handle, stopEv, ioEv uintptr, timeoutMs uint32) {
	const errorIOPending = syscall.Errno(997)
	_, _, _ = procResetEvent.Call(ioEv)
	var ov syscall.Overlapped
	ov.HEvent = syscall.Handle(ioEv)
	var buf [1]byte
	var n uint32
	err := syscall.ReadFile(h, buf[:], &n, &ov)
	if err != errorIOPending {
		return
	}
	handles := [2]uintptr{stopEv, ioEv}
	wr, _, _ := procWaitForMultiple.Call(2, uintptr(unsafe.Pointer(&handles[0])), 0, uintptr(timeoutMs))
	if wr != 1 {
		cancelAndDrainOverlapped(h, &ov)
		runtime.KeepAlive(&buf)
		return
	}
	_, _, _ = procGetOverlappedResult.Call(uintptr(h), uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&n)), 1)
	runtime.KeepAlive(&buf)
}
