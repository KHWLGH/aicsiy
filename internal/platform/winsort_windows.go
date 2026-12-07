//go:build windows

package platform

import (
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	shlwapiDLL         = syscall.NewLazyDLL("shlwapi.dll")
	procStrCmpLogicalW = shlwapiDLL.NewProc("StrCmpLogicalW")
)

// encodeUTF16Stack encodes s as a NUL-terminated UTF-16 sequence into buf when it fits,
// avoiding heap allocations during O(N log N) directory sorting of non-ASCII filenames.
func encodeUTF16Stack(s string, buf *[128]uint16) (*uint16, bool) {
	n := 0
	for _, r := range s {
		if r == 0 {
			return nil, false
		}
		if r <= 0xFFFF {
			if n+1 >= len(buf) {
				return nil, false
			}
			buf[n] = uint16(r)
			n++
		} else {
			if n+2 >= len(buf) {
				return nil, false
			}
			r1, r2 := utf16.EncodeRune(r)
			buf[n] = uint16(r1)
			buf[n+1] = uint16(r2)
			n += 2
		}
	}
	buf[n] = 0
	return &buf[0], true
}

// CompareLogicalNames compares two filenames using Windows Explorer's native StrCmpLogicalW,
// matching CJK Pinyin collation, locale punctuation ordering, and natural numeric sorting.
func CompareLogicalNames(a, b string) (int, bool) {
	if err := procStrCmpLogicalW.Find(); err != nil {
		return 0, false
	}
	var ba, bb [128]uint16
	pa, okA := encodeUTF16Stack(a, &ba)
	if !okA {
		var err error
		pa, err = syscall.UTF16PtrFromString(a)
		if err != nil {
			return 0, false
		}
	}
	pb, okB := encodeUTF16Stack(b, &bb)
	if !okB {
		var err error
		pb, err = syscall.UTF16PtrFromString(b)
		if err != nil {
			return 0, false
		}
	}
	r, _, _ := procStrCmpLogicalW.Call(uintptr(unsafe.Pointer(pa)), uintptr(unsafe.Pointer(pb)))
	return int(int32(r)), true
}
