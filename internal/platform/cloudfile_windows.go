//go:build windows

package platform

import (
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32Cloud          = syscall.NewLazyDLL("kernel32.dll")
	procGetFileAttributesW = kernel32Cloud.NewProc("GetFileAttributesW")
)

const (
	invalidFileAttributes      = ^uint32(0)
	fileAttrOffline            = 0x00001000
	fileAttrRecallOnOpen       = 0x00040000
	fileAttrRecallOnDataAccess = 0x00400000
)

func isCloudPlaceholderAttr(attrs uint32) bool {
	if attrs == invalidFileAttributes {
		return false
	}
	return attrs&(fileAttrRecallOnDataAccess|fileAttrRecallOnOpen|fileAttrOffline) != 0
}

// toWin32LongPath adds the \\?\ or \\?\UNC\ extended-length prefix for paths >= 248 chars
// so Win32 APIs such as GetFileAttributesW work beyond MAX_PATH (260 chars).
func toWin32LongPath(path string) string {
	if len(path) < 248 || strings.HasPrefix(path, `\\?\`) {
		return path
	}
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) {
		abs, err := filepath.Abs(clean)
		if err != nil {
			return path
		}
		clean = abs
	}
	if strings.HasPrefix(clean, `\\`) {
		return `\\?\UNC\` + strings.TrimPrefix(clean, `\\`)
	}
	return `\\?\` + clean
}

// IsCloudPlaceholder reports whether path is an unhydrated cloud-only placeholder file
// (such as OneDrive / iCloud Drive Files On-Demand) whose read would trigger a network download.
// Background thumbnail & neighbor prefetch workers skip these files until explicitly opened by the user.
func IsCloudPlaceholder(path string) bool {
	if path == "" || procGetFileAttributesW.Find() != nil {
		return false
	}
	p, err := syscall.UTF16PtrFromString(toWin32LongPath(path))
	if err != nil {
		return false
	}
	r, _, _ := procGetFileAttributesW.Call(uintptr(unsafe.Pointer(p)))
	return isCloudPlaceholderAttr(uint32(r))
}
