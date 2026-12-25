//go:build !windows

package platform

// ShellThumbCLSID identifies aicsiy's Windows Explorer thumbnail provider COM class.
const ShellThumbCLSID = "{7C4A9D21-6E3B-4A8F-9B12-A1C517000001}"

// ShellThumbDLLPath returns "" on non-Windows platforms.
func ShellThumbDLLPath() string { return "" }

// IsShellThumbAvailable reports false on non-Windows platforms.
func IsShellThumbAvailable() bool { return false }

// IsShellThumbRegistered reports false on non-Windows platforms.
func IsShellThumbRegistered() bool { return false }

// RegisterShellThumb is a no-op on non-Windows platforms.
func RegisterShellThumb() error { return nil }

// RegisterShellThumbForScope is a no-op on non-Windows platforms.
func RegisterShellThumbForScope(_ string) error { return nil }

// UnregisterShellThumb is a no-op on non-Windows platforms.
func UnregisterShellThumb() error { return nil }

// UnregisterShellThumbForScope is a no-op on non-Windows platforms.
func UnregisterShellThumbForScope(_ string) error { return nil }
