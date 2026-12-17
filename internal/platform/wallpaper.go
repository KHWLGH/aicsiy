package platform

import "fmt"

// DisplayMonitor describes an active physical display monitor and its taskbar-free work area.
type DisplayMonitor struct {
	ID         string // OS wallpaper monitor device path (IDesktopWallpaper on Windows)
	DeviceName string // GDI display device name (e.g. `\\.\DISPLAY1`)
	Index      int    // 1-based display index
	Left       int    // Virtual desktop origin X (physical pixels)
	Top        int    // Virtual desktop origin Y (physical pixels)
	Width      int    // Physical pixel width
	Height     int    // Physical pixel height
	WorkLeft   int    // Taskbar-free work area left relative to monitor origin [0..Width]
	WorkTop    int    // Taskbar-free work area top relative to monitor origin [0..Height]
	WorkRight  int    // Taskbar-free work area right relative to monitor origin [0..Width]
	WorkBottom int    // Taskbar-free work area bottom relative to monitor origin [0..Height]
	Primary    bool
	Current    bool
}

// ResolutionLabel returns a concise "W × H" pixel dimension string.
func (m DisplayMonitor) ResolutionLabel() string {
	return fmt.Sprintf("%d × %d", m.Width, m.Height)
}

// DefaultDisplayMonitor returns a clean 1920×1080 fallback monitor when OS enumeration is unavailable.
func DefaultDisplayMonitor() DisplayMonitor {
	return DisplayMonitor{
		Index:      1,
		Width:      1920,
		Height:     1080,
		WorkLeft:   0,
		WorkTop:    0,
		WorkRight:  1920,
		WorkBottom: 1032,
		Primary:    true,
		Current:    true,
	}
}
