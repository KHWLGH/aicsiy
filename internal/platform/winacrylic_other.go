//go:build !windows && !darwin && !linux

package platform

// ApplyWindowTheme is a no-op on unsupported platforms.
func ApplyWindowTheme(_ uintptr, _ bool) {}

// IsSystemDark reports dark appearance fallback on unsupported platforms.
func IsSystemDark() bool { return true }

// WindowScale returns the initial physical-pixels-per-DIP ratio before the first paint frame.
func WindowScale(_ uintptr) float32 { return 1.0 }
