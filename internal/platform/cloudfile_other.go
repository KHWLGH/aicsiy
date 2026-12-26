//go:build !windows && !darwin

package platform

// IsCloudPlaceholder reports whether path is an unhydrated cloud-only placeholder file.
func IsCloudPlaceholder(_ string) bool { return false }
