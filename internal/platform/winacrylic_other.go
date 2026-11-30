//go:build !windows

package platform

// ApplyWindowAcrylic is a Windows-specific DWM composition helper (no-op on macOS/Linux).
func ApplyWindowAcrylic(_ uintptr, _ bool) {}
