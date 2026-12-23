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

// isCloudRecallAttr 报告属性是否包含按需召回标志（打开或数据访问时触发云端回调）。
func isCloudRecallAttr(attrs uint32) bool {
	if attrs == invalidFileAttributes {
		return false
	}
	return attrs&(fileAttrRecallOnDataAccess|fileAttrRecallOnOpen) != 0
}

// isOfflineOnlyAttr 报告属性是否为纯离线占位符：带有 FILE_ATTRIBUTE_OFFLINE 且不含任何召回标志。
// 对这类文件请求缩略图只允许命中本地缓存，绝不能触发旧式离线召回下载。
func isOfflineOnlyAttr(attrs uint32) bool {
	if attrs == invalidFileAttributes || isCloudRecallAttr(attrs) {
		return false
	}
	return attrs&fileAttrOffline != 0
}

// fileAttributes 通过 GetFileAttributesW 读取路径属性，失败时返回 (invalidFileAttributes, false)。
func fileAttributes(path string) (uint32, bool) {
	if path == "" || procGetFileAttributesW.Find() != nil {
		return invalidFileAttributes, false
	}
	p, err := syscall.UTF16PtrFromString(toWin32LongPath(path))
	if err != nil {
		return invalidFileAttributes, false
	}
	r, _, _ := procGetFileAttributesW.Call(uintptr(unsafe.Pointer(p)))
	attrs := uint32(r)
	return attrs, attrs != invalidFileAttributes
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
	attrs, ok := fileAttributes(path)
	if !ok {
		return false
	}
	return isCloudPlaceholderAttr(attrs)
}
