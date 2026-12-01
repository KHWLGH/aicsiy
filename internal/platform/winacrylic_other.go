//go:build !windows

package platform

// ApplyWindowAcrylic is a Windows-specific DWM composition helper (no-op on macOS/Linux).
func ApplyWindowAcrylic(_ uintptr, _ bool) {}

// WindowScale returns the initial physical-pixels-per-DIP ratio before the first paint frame.
// Non-Windows platforms sync dynamically from Painter.Scale() on the first draw pass.
func WindowScale(_ uintptr) float32 { return 1.0 }
