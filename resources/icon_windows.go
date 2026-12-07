//go:build windows

package resources

import (
	"syscall"
	"unsafe"
)

// IconPNG holds the highest-resolution PNG application icon loaded from the executable's
// Windows PE .rsrc RT_GROUP_ICON / RT_ICON resources, avoiding duplicating icon.png in .data.
// When no icon resource is linked into the running binary (e.g. under go test), IconPNG is nil.
var IconPNG []byte

func init() {
	IconPNG = loadModuleIconPNG()
}

const (
	rtIcon      = 3
	rtGroupIcon = 14
)

var (
	kernel32            = syscall.NewLazyDLL("kernel32.dll")
	ntdll               = syscall.NewLazyDLL("ntdll.dll")
	procGetModuleHandle = kernel32.NewProc("GetModuleHandleW")
	procFindResourceW   = kernel32.NewProc("FindResourceW")
	procLoadResource    = kernel32.NewProc("LoadResource")
	procLockResource    = kernel32.NewProc("LockResource")
	procSizeofResource  = kernel32.NewProc("SizeofResource")
	procRtlMoveMemory   = ntdll.NewProc("RtlMoveMemory")
)

func loadModuleIconPNG() []byte {
	hMod, _, _ := procGetModuleHandle.Call(0)
	if hMod == 0 {
		return nil
	}
	groupRaw := loadResourceBytes(hMod, rtGroupIcon, 1)
	if len(groupRaw) == 0 {
		return nil
	}
	return pickBestPNGIcon(groupRaw, func(id uint16) []byte {
		return loadResourceBytes(hMod, rtIcon, uintptr(id))
	})
}

func loadResourceBytes(hMod, resType, resID uintptr) []byte {
	hRes, _, _ := procFindResourceW.Call(hMod, resID, resType)
	if hRes == 0 {
		return nil
	}
	size, _, _ := procSizeofResource.Call(hMod, hRes)
	if size == 0 || size > 16<<20 {
		return nil
	}
	hData, _, _ := procLoadResource.Call(hMod, hRes)
	if hData == 0 {
		return nil
	}
	ptr, _, _ := procLockResource.Call(hData)
	if ptr == 0 {
		return nil
	}
	out := make([]byte, int(size))
	_, _, _ = procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&out[0])), ptr, size)
	return out
}
