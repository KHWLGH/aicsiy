//go:build darwin

package platform

// IsCloudPlaceholder detects unhydrated macOS iCloud Drive placeholder files (.icloud stubs).
func IsCloudPlaceholder(path string) bool {
	return isICloudPlaceholderPath(path)
}
