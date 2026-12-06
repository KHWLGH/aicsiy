//go:build !windows

package platform

// MonitorICCProfile returns nil on non-Windows platforms (target defaults cleanly to sRGB).
func MonitorICCProfile(_ uintptr) []byte {
	return nil
}
