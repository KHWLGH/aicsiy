//go:build !windows

package platform

const (
	WindowBackdropNone uint8 = 0
	WindowBackdropMica uint8 = 1
)

// ApplyWindowBackdrop is a Windows-specific DWM composition helper (no-op on macOS/Linux).
func ApplyWindowBackdrop(_ uintptr, _ uint8) {}

// WindowScale returns the initial physical-pixels-per-DIP ratio before the first paint frame.
// Non-Windows platforms sync dynamically from Painter.Scale() on the first draw pass.
func WindowScale(_ uintptr) float32 { return 1.0 }
