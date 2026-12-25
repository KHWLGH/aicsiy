//go:build windows

package platform

import (
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"aicsiy/internal/wincom"
)

var (
	kernel32Cloud          = wincom.DLL("kernel32.dll")
	procGetFileAttributesW = kernel32Cloud.NewProc("GetFileAttributesW")
	procGetShortPathNameW  = kernel32Cloud.NewProc("GetShortPathNameW")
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

// toShellCompatiblePath converts a path for legacy Win32 Shell APIs (SHCreateItemFromParsingName,
// ShellExecuteExW, SystemParametersInfoW, CF_HDROP, IDesktopWallpaper) that reject \\?\ prefixes
// and fail past MAX_PATH when LongPathsEnabled=0. For paths >= 248 chars, it attempts to resolve
// a Windows 8.3 short path via GetShortPathNameW so existing deep paths work reliably.
func toShellCompatiblePath(path string) string {
	if path == "" {
		return ""
	}
	p := path
	const uncPrefix = `\\?\UNC\`
	const longPrefix = `\\?\`
	if len(p) >= len(uncPrefix) && strings.EqualFold(p[:len(uncPrefix)], uncPrefix) {
		p = `\\` + p[len(uncPrefix):]
	} else if strings.HasPrefix(p, longPrefix) {
		p = p[len(longPrefix):]
	}
	p = filepath.Clean(p)
	if !filepath.IsAbs(p) {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
	}
	if len(p) < 248 || procGetShortPathNameW.Find() != nil {
		return p
	}
	srcPtr, err := syscall.UTF16PtrFromString(toWin32LongPath(p))
	if err != nil {
		return p
	}
	var buf [320]uint16
	n, _, _ := procGetShortPathNameW.Call(
		uintptr(unsafe.Pointer(srcPtr)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	if n == 0 {
		return p
	}
	var short string
	if int(n) < len(buf) {
		short = syscall.UTF16ToString(buf[:n])
	} else if n < 32768 {
		big := make([]uint16, n+1)
		n2, _, _ := procGetShortPathNameW.Call(
			uintptr(unsafe.Pointer(srcPtr)),
			uintptr(unsafe.Pointer(&big[0])),
			uintptr(len(big)),
		)
		if n2 == 0 || int(n2) >= len(big) {
			return p
		}
		short = syscall.UTF16ToString(big[:n2])
	} else {
		return p
	}
	if len(short) >= len(uncPrefix) && strings.EqualFold(short[:len(uncPrefix)], uncPrefix) {
		short = `\\` + short[len(uncPrefix):]
	} else if strings.HasPrefix(short, longPrefix) {
		short = short[len(longPrefix):]
	}
	if short != "" && len(short) < len(p) {
		return short
	}
	return p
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
