//go:build windows

package platform

func isCrashPIDAlive(pid int) bool {
	return isPIDAlive(pid)
}
