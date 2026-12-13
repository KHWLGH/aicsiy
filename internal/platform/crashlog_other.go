//go:build !windows

package platform

import (
	"errors"
	"syscall"
)

func isCrashPIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
