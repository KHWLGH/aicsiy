//go:build windows

package platform

import (
	"encoding/json"
	"os"
	"strings"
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
)

type ipcPayload struct {
	Paths  []string `json:"paths,omitempty"`
	Action string   `json:"action,omitempty"`
}

func instancePipeName() string {
	user := os.Getenv("USERNAME")
	if user == "" {
		user = "default"
	}
	var b strings.Builder
	b.WriteString(`\\.\pipe\aicsiy-ipc-`)
	for _, r := range strings.ToLower(user) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// TryForwardToExistingInstance attempts to send CLI open targets to an already-running
// aicsiy instance over a per-user Windows Named Pipe. Returns true if the message was delivered.
func TryForwardToExistingInstance(paths []string, action string) bool {
	if len(paths) == 0 && action == "" {
		return false
	}
	namePtr, err := syscall.UTF16PtrFromString(instancePipeName())
	if err != nil {
		return false
	}
	const genericRW = syscall.GENERIC_READ | syscall.GENERIC_WRITE
	h, err := syscall.CreateFile(namePtr, genericRW, 0, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		// Brief retry if server is momentarily recycling the pipe handle.
		if procWaitNamedPipeW.Find() == nil {
			ok, _, _ := procWaitNamedPipeW.Call(uintptr(unsafe.Pointer(namePtr)), 80)
			if ok != 0 {
				h, err = syscall.CreateFile(namePtr, genericRW, 0, nil, syscall.OPEN_EXISTING, 0, 0)
			}
		}
		if err != nil {
			return false
		}
	}
	defer syscall.CloseHandle(h)

	raw, err := json.Marshal(ipcPayload{Paths: paths, Action: action})
	if err != nil {
		return false
	}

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
		return ok
	case <-time.After(600 * time.Millisecond):
		if procCancelIoEx.Find() == nil {
			_, _, _ = procCancelIoEx.Call(uintptr(h), 0)
		}
		return false
	}
}

// StartInstanceListener listens on a per-user Windows Named Pipe so subsequent Explorer
// double-clicks can route cleanly into this window when configured to reuse/ask.
func StartInstanceListener(onIncoming func(paths []string, action string)) func() {
	if onIncoming == nil || procCreateNamedPipeW.Find() != nil {
		return func() {}
	}
	pipeName := instancePipeName()
	namePtr, err := syscall.UTF16PtrFromString(pipeName)
	if err != nil {
		return func() {}
	}
	var stopped atomic.Bool

	const (
		pipeAccessDuplex      = 0x00000003
		pipeTypeMessage       = 0x00000004
		pipeReadmodeMessage   = 0x00000002
		pipeWait              = 0x00000000
		pipeUnlimitedInst     = 255
		errorPipeConnected    = 535
		invalidHandleValue    = ^uintptr(0)
	)

	go func() {
		buf := make([]byte, 64*1024)
		for !stopped.Load() {
			h, _, _ := procCreateNamedPipeW.Call(
				uintptr(unsafe.Pointer(namePtr)),
				pipeAccessDuplex,
				pipeTypeMessage|pipeReadmodeMessage|pipeWait,
				pipeUnlimitedInst,
				4096,
				65536,
				0,
				0,
			)
			if h == 0 || h == invalidHandleValue {
				return
			}
			r, _, callErr := procConnectNamedPipe.Call(h, 0)
			connected := r != 0 || callErr == syscall.Errno(errorPipeConnected)
			if stopped.Load() {
				_ = syscall.CloseHandle(syscall.Handle(h))
				return
			}
			if connected {
				var n uint32
				if err := syscall.ReadFile(syscall.Handle(h), buf, &n, nil); err == nil && n > 0 {
					var msg ipcPayload
					if json.Unmarshal(buf[:n], &msg) == nil && (len(msg.Paths) > 0 || msg.Action != "") {
						var w uint32
						_ = syscall.WriteFile(syscall.Handle(h), []byte("OK"), &w, nil)
						onIncoming(msg.Paths, msg.Action)
					}
				}
				_, _, _ = procDisconnectNamedPipe.Call(h)
			}
			_ = syscall.CloseHandle(syscall.Handle(h))
		}
	}()

	return func() {
		stopped.Store(true)
		// Wake blocked ConnectNamedPipe cleanly by touching the pipe once.
		if h, err := syscall.CreateFile(namePtr, syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING, 0, 0); err == nil {
			_ = syscall.CloseHandle(h)
		}
	}
}
