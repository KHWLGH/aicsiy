//go:build windows

package archive

import (
	"errors"
	"sync"
	"syscall"
	"unsafe"
)

const processQueryLimitedInfo = 0x1000

var (
	procGetProcessTimes = modKernel32.NewProc("GetProcessTimes")

	selfStartOnce  sync.Once
	selfStartToken int64
)

func getHandleCreationTime100ns(h syscall.Handle) (int64, bool) {
	var creation, exit, kernel, user syscall.Filetime
	r1, _, _ := procGetProcessTimes.Call(
		uintptr(h),
		uintptr(unsafe.Pointer(&creation)),
		uintptr(unsafe.Pointer(&exit)),
		uintptr(unsafe.Pointer(&kernel)),
		uintptr(unsafe.Pointer(&user)),
	)
	if r1 == 0 {
		return 0, false
	}
	ts := int64(uint64(creation.HighDateTime)<<32 | uint64(creation.LowDateTime))
	if ts <= 0 {
		return 0, false
	}
	return ts, true
}

func currentProcessStartToken() int64 {
	selfStartOnce.Do(func() {
		h, err := syscall.GetCurrentProcess()
		if err != nil {
			return
		}
		if ts, ok := getHandleCreationTime100ns(h); ok {
			selfStartToken = ts
		}
	})
	return selfStartToken
}

func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := syscall.OpenProcess(processQueryLimitedInfo, false, uint32(pid))
	if err != nil {
		return errors.Is(err, syscall.ERROR_ACCESS_DENIED)
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	const stillActive = 259
	return code == stillActive
}

// isSpillOwnerAlive reports whether the process that created a spill directory is still
// running and matches expectedStart (Windows 100ns creation FILETIME), preventing
// Windows PID recycling from leaving stale crash directories behind forever.
func isSpillOwnerAlive(pid int, expectedStart int64) bool {
	if pid <= 0 {
		return false
	}
	if expectedStart <= 0 {
		return isProcessAlive(pid)
	}
	h, err := syscall.OpenProcess(processQueryLimitedInfo, false, uint32(pid))
	if err != nil {
		// If Windows denied even PROCESS_QUERY_LIMITED_INFORMATION (e.g. PPL/System process
		// recycled our old user-mode PID), it cannot be our user-mode instance.
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	const stillActive = 259
	if code != stillActive {
		return false
	}
	actualStart, ok := getHandleCreationTime100ns(h)
	if !ok {
		// Process is alive and accessible, but creation time query failed: err on the safe side.
		return true
	}
	return actualStart == expectedStart
}
