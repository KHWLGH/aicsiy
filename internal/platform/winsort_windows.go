//go:build windows

package platform

import (
	"syscall"
	"unicode/utf16"
	"unsafe"

	"aicsiy/internal/wincom"
)

var (
	shlwapiDLL          = wincom.DLL("shlwapi.dll")
	kernel32Sort        = wincom.DLL("kernel32.dll")
	procStrCmpLogicalW  = shlwapiDLL.NewProc("StrCmpLogicalW")
	procLCMapStringEx   = kernel32Sort.NewProc("LCMapStringEx")
)

const (
	lcmapSortKey        = 0x00000400
	sortDigitsAsNumbers = 0x00000008
	normIgnoreCase      = 0x00000001
)

// LogicalSortKey generates an O(1) binary collation sort key via Windows LCMapStringEx
// (LOCALE_NAME_USER_DEFAULT, LCMAP_SORTKEY | SORT_DIGITSASNUMBERS | NORM_IGNORECASE)
// so O(N log N) playlist sorting performs pure-Go bytes.Compare instead of O(N log N)
// Win32 StrCmpLogicalW syscalls. Returns (nil, false) if unavailable.
func LogicalSortKey(s string) ([]byte, bool) {
	if procLCMapStringEx.Find() != nil {
		return nil, false
	}
	if s == "" {
		return []byte{}, true
	}
	var stackBuf [128]uint16
	var srcPtr *uint16
	var srcLen int
	if p, n, ok := encodeUTF16StackLen(s, &stackBuf); ok {
		srcPtr, srcLen = p, n
	} else {
		u16 := utf16.Encode([]rune(s))
		if len(u16) == 0 {
			return []byte{}, true
		}
		srcPtr, srcLen = &u16[0], len(u16)
	}
	const flags = lcmapSortKey | sortDigitsAsNumbers | normIgnoreCase
	// First probe with a stack buffer to avoid two syscalls for normal filenames (<128 chars).
	var outStack [256]byte
	r, _, _ := procLCMapStringEx.Call(
		0, // LOCALE_NAME_USER_DEFAULT
		flags,
		uintptr(unsafe.Pointer(srcPtr)),
		uintptr(srcLen),
		uintptr(unsafe.Pointer(&outStack[0])),
		uintptr(len(outStack)),
		0, 0, 0,
	)
	if r > 0 && int(r) <= len(outStack) {
		key := make([]byte, int(r))
		copy(key, outStack[:r])
		return key, true
	}
	need, _, _ := procLCMapStringEx.Call(
		0,
		flags,
		uintptr(unsafe.Pointer(srcPtr)),
		uintptr(srcLen),
		0, 0,
		0, 0, 0,
	)
	if need == 0 || need > 64*1024 {
		return nil, false
	}
	key := make([]byte, int(need))
	r2, _, _ := procLCMapStringEx.Call(
		0,
		flags,
		uintptr(unsafe.Pointer(srcPtr)),
		uintptr(srcLen),
		uintptr(unsafe.Pointer(&key[0])),
		need,
		0, 0, 0,
	)
	if r2 == 0 || int(r2) > len(key) {
		return nil, false
	}
	return key[:r2], true
}

func encodeUTF16StackLen(s string, buf *[128]uint16) (*uint16, int, bool) {
	n := 0
	for _, r := range s {
		if r == 0 {
			return nil, 0, false
		}
		if r <= 0xFFFF {
			if n+1 >= len(buf) {
				return nil, 0, false
			}
			buf[n] = uint16(r)
			n++
		} else {
			if n+2 >= len(buf) {
				return nil, 0, false
			}
			r1, r2 := utf16.EncodeRune(r)
			buf[n] = uint16(r1)
			buf[n+1] = uint16(r2)
			n += 2
		}
	}
	buf[n] = 0
	return &buf[0], n, true
}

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
