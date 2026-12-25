//go:build !windows

package archive

import (
	"errors"
	"syscall"
)

func currentProcessStartToken() int64 {
	return 0
}

func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func isSpillOwnerAlive(pid int, _ int64) bool {
	return isProcessAlive(pid)
}
