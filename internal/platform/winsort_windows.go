//go:build windows

package platform

import (
	"syscall"
	"unsafe"
)

var (
	shlwapiDLL          = syscall.NewLazyDLL("shlwapi.dll")
	procStrCmpLogicalW  = shlwapiDLL.NewProc("StrCmpLogicalW")
)

// CompareLogicalNames compares two filenames using Windows Explorer's native StrCmpLogicalW,
// matching CJK Pinyin collation, locale punctuation ordering, and natural numeric sorting.
func CompareLogicalNames(a, b string) (int, bool) {
	if err := procStrCmpLogicalW.Find(); err != nil {
		return 0, false
	}
	pa, err := syscall.UTF16PtrFromString(a)
	if err != nil {
		return 0, false
	}
	pb, err := syscall.UTF16PtrFromString(b)
	if err != nil {
		return 0, false
	}
	r, _, _ := procStrCmpLogicalW.Call(uintptr(unsafe.Pointer(pa)), uintptr(unsafe.Pointer(pb)))
	return int(int32(r)), true
}
