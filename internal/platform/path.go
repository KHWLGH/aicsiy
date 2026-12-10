package platform

import (
	"runtime"
	"strings"
)

// PathKey preserves distinct directory entries on case-sensitive desktop filesystems.
func PathKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

func EqualPath(a, b string) bool {
	return a == b || (runtime.GOOS == "windows" && strings.EqualFold(a, b))
}
