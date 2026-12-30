package platform

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

// Each --new-window process has its own recentMu. Keep the read, merge and
// atomic replacement together across processes in the same desktop session.
func lockRecentStore(_ string) (func(), error) {
	name, err := syscall.UTF16PtrFromString(`Local\aicsiy-recent-` + sanitizedIPCUser())
	if err != nil {
		return nil, err
	}
	handle, _, err := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if handle == 0 {
		return nil, err
	}
	// A Win32 mutex must be released by the thread that acquired it.
	runtime.LockOSThread()
	result, err := syscall.WaitForSingleObject(syscall.Handle(handle), 1500)
	if err != nil || (result != syscall.WAIT_OBJECT_0 && result != syscall.WAIT_ABANDONED) {
		runtime.UnlockOSThread()
		syscall.CloseHandle(syscall.Handle(handle))
		return nil, fmt.Errorf("cannot lock recent history (wait result %d)", result)
	}
	return func() {
		procReleaseMutex.Call(handle)
		runtime.UnlockOSThread()
		syscall.CloseHandle(syscall.Handle(handle))
	}, nil
}
