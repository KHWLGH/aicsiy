package platform

import (
	"runtime"
	"strings"
)

// PathKey preserves distinct directory entries on case-sensitive desktop filesystems.
func PathKey(path string) string {
	if runtime.GOOS == "windows" {
		if split := strings.IndexByte(path, '|'); split >= 0 {
			return strings.ToLower(path[:split]) + path[split:]
		}
		return strings.ToLower(path)
	}
	return path
}

func EqualPath(a, b string) bool {
	return a == b || (runtime.GOOS == "windows" && PathKey(a) == PathKey(b))
}
