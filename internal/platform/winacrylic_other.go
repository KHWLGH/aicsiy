//go:build !windows

package platform

// ApplyWindowTheme is a Windows-specific DWM dark/light frame helper (no-op on macOS/Linux).
func ApplyWindowTheme(_ uintptr, _ bool) {}

// IsSystemDark reports dark appearance fallback on non-Windows platforms (live theme comes from mygo.Theme).
func IsSystemDark() bool { return true }

// WindowScale returns the initial physical-pixels-per-DIP ratio before the first paint frame.
// Non-Windows platforms sync dynamically from Painter.Scale() on the first draw pass.
func WindowScale(_ uintptr) float32 { return 1.0 }
