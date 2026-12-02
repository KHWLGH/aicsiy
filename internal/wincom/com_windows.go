//go:build windows

package wincom

import (
	"fmt"
	"path/filepath"
	"syscall"
	"unsafe"
)

// NativePointer reads a pointer-sized return register containing an address owned
// by a native library. The caller must keep the corresponding native owner alive.
func NativePointer(register uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&register))
}

// Call dispatches an IUnknown-derived interface through its Windows SDK vtable.
//
//go:uintptrescapes
func Call(obj uintptr, slot int, args ...uintptr) uintptr {
	vt := *(*unsafe.Pointer)(NativePointer(obj))
	fn := *(*uintptr)(unsafe.Add(vt, uintptr(slot)*unsafe.Sizeof(obj)))
	var a [18]uintptr
	a[0] = obj
	n := copy(a[1:], args)
	r, _, _ := syscall.SyscallN(fn, a[:n+1]...)
	return r
}
func Release(obj uintptr) {
	if obj != 0 {
		Call(obj, 2)
	}
}
func Failed(hr uintptr) bool            { return int32(hr) < 0 }
func Error(op string, hr uintptr) error { return fmt.Errorf("%s: HRESULT 0x%08x", op, uint32(hr)) }
func DLL(name string) *syscall.LazyDLL {
	var path [260]uint16
	n, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&path[0])), 260)
	if n == 0 || n >= 260 {
		panic("Windows system directory unavailable")
	}
	return syscall.NewLazyDLL(filepath.Join(syscall.UTF16ToString(path[:]), name))
}
