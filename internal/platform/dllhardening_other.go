//go:build !windows

package platform

// HardenDLLSearchPath is a no-op on non-Windows platforms.
func HardenDLLSearchPath() {}
