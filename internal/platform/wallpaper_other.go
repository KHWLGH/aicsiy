//go:build !windows && !darwin && !linux

package platform

import "fmt"

// DesktopMonitors returns a default 1920×1080 display descriptor on unsupported platforms.
func DesktopMonitors(_ uintptr) []DisplayMonitor {
	return []DisplayMonitor{DefaultDisplayMonitor()}
}

// SetDesktopWallpaperForMonitor is not supported on this OS.
func SetDesktopWallpaperForMonitor(_, _ string) error {
	return fmt.Errorf("set wallpaper not supported on this OS")
}
