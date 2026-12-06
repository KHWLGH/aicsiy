//go:build windows

package platform

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	user32ICC          = syscall.NewLazyDLL("user32.dll")
	gdi32ICC           = syscall.NewLazyDLL("gdi32.dll")
	procMonitorFromWin = user32ICC.NewProc("MonitorFromWindow")
	procGetMonitorInfo = user32ICC.NewProc("GetMonitorInfoW")
	procCreateDCW      = gdi32ICC.NewProc("CreateDCW")
	procDeleteDC       = gdi32ICC.NewProc("DeleteDC")
	procGetICMProfileW = gdi32ICC.NewProc("GetICMProfileW")
)

type monitorInfoExW struct {
	cbSize    uint32
	rcMonitor [4]int32
	rcWork    [4]int32
	dwFlags   uint32
	szDevice  [32]uint16
}

// MonitorICCProfile reads the active Windows ICC/ICM color profile bytes for the monitor
// hosting hwnd (or the primary monitor when hwnd == 0). Returns nil if none or unreadable.
func MonitorICCProfile(hwnd uintptr) []byte {
	const monitorDefaultToPrimary = 1
	var hdc uintptr
	if hwnd != 0 && procMonitorFromWin.Find() == nil && procGetMonitorInfo.Find() == nil && procCreateDCW.Find() == nil {
		hmon, _, _ := procMonitorFromWin.Call(hwnd, monitorDefaultToPrimary)
		if hmon != 0 {
			var mi monitorInfoExW
			mi.cbSize = uint32(unsafe.Sizeof(mi))
			ok, _, _ := procGetMonitorInfo.Call(hmon, uintptr(unsafe.Pointer(&mi)))
			if ok != 0 {
				driver, _ := syscall.UTF16PtrFromString("DISPLAY")
				hdc, _, _ = procCreateDCW.Call(
					uintptr(unsafe.Pointer(driver)),
					uintptr(unsafe.Pointer(&mi.szDevice[0])),
					0,
					0,
				)
			}
		}
	}
	if hdc == 0 && procCreateDCW.Find() == nil {
		driver, _ := syscall.UTF16PtrFromString("DISPLAY")
		hdc, _, _ = procCreateDCW.Call(uintptr(unsafe.Pointer(driver)), 0, 0, 0)
	}
	if hdc == 0 {
		return nil
	}
	defer procDeleteDC.Call(hdc)

	if procGetICMProfileW.Find() != nil {
		return nil
	}
	var buf [520]uint16
	sz := uint32(len(buf))
	ok, _, _ := procGetICMProfileW.Call(hdc, uintptr(unsafe.Pointer(&sz)), uintptr(unsafe.Pointer(&buf[0])))
	if ok == 0 {
		return nil
	}
	profPath := syscall.UTF16ToString(buf[:])
	if profPath == "" {
		return nil
	}
	raw, err := os.ReadFile(profPath)
	if err != nil || len(raw) < 132 {
		return nil
	}
	return raw
}
