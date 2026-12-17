//go:build !windows

package platform

import "fmt"

// DesktopMonitors returns a default 1920×1080 display descriptor on non-Windows platforms.
func DesktopMonitors(_ uintptr) []DisplayMonitor {
	return []DisplayMonitor{DefaultDisplayMonitor()}
}

// SetDesktopWallpaperForMonitor is only supported on Windows.
func SetDesktopWallpaperForMonitor(_, _ string) error {
	return fmt.Errorf("set wallpaper not supported on this OS")
}
