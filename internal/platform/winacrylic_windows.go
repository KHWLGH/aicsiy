//go:build windows

package platform

import (
	"sync"
	"syscall"
	"unsafe"
)

var (
	user32Acrylic                = syscall.NewLazyDLL("user32.dll")
	dwmapiAcrylic                = syscall.NewLazyDLL("dwmapi.dll")
	ntdllAcrylic                 = syscall.NewLazyDLL("ntdll.dll")
	procGetDpiForWindowAcr       = user32Acrylic.NewProc("GetDpiForWindow")
	procGetDpiForSystemAcr       = user32Acrylic.NewProc("GetDpiForSystem")
	procDwmSetWindowAttributeAcr = dwmapiAcrylic.NewProc("DwmSetWindowAttribute")
	procRtlGetVersionAcr         = ntdllAcrylic.NewProc("RtlGetVersion")

	winBuildOnce   sync.Once
	winBuildNumber uint32
)

type rtlOSVersionInfoW struct {
	OSVersionInfoSize uint32
	MajorVersion      uint32
	MinorVersion      uint32
	BuildNumber       uint32
	PlatformID        uint32
	CSDVersion        [128]uint16
}

func windowsBuildNumber() uint32 {
	winBuildOnce.Do(func() {
		if procRtlGetVersionAcr.Find() != nil {
			return
		}
		var info rtlOSVersionInfoW
		info.OSVersionInfoSize = uint32(unsafe.Sizeof(info))
		r, _, _ := procRtlGetVersionAcr.Call(uintptr(unsafe.Pointer(&info)))
		if r == 0 {
			winBuildNumber = info.BuildNumber
		}
	})
	return winBuildNumber
}

const (
	WindowBackdropNone uint8 = 0
	WindowBackdropMica uint8 = 1
)

const (
	dwmwaUseImmersiveDarkModeOld = 19
	dwmwaUseImmersiveDarkMode    = 20
	dwmwaWindowCornerPreference  = 33
	dwmwcpRound                  = 2
	dwmwaSystemBackdropType      = 38
	dwmsbtNone                   = 1
	dwmsbtMainWindow             = 2
	dwmsbtTabbedWindow           = 4 // Mica Alt: deeper dark-charcoal wallpaper tinting
)

// ApplyWindowBackdrop configures native Windows 11 DWM backdrop materials:
//   - WindowBackdropMica: DWMSBT_TABBEDWINDOW (4, Mica Alt) — deep darkroom wallpaper tinting
//   - WindowBackdropNone: DWMSBT_NONE (1) — opaque darkroom canvas
func ApplyWindowBackdrop(hwnd uintptr, mode uint8) {
	if hwnd == 0 {
		return
	}

	// Ensure DWM dark mode recipe so native Mica/titlebar renders deep neutral darkroom charcoal
	// (tries attribute 20 for Win10 20H1+/Win11, then falls back to attribute 19 for Win10 1809–1909).
	darkMode := uint32(1)
	if hr, _, _ := procDwmSetWindowAttributeAcr.Call(
		hwnd,
		dwmwaUseImmersiveDarkMode,
		uintptr(unsafe.Pointer(&darkMode)),
		unsafe.Sizeof(darkMode),
	); hr != 0 {
		_, _, _ = procDwmSetWindowAttributeAcr.Call(
			hwnd,
			dwmwaUseImmersiveDarkModeOld,
			uintptr(unsafe.Pointer(&darkMode)),
			unsafe.Sizeof(darkMode),
		)
	}

	// Preserve native Windows 11 rounded corners cleanly
	cornerPref := uint32(dwmwcpRound)
	_, _, _ = procDwmSetWindowAttributeAcr.Call(
		hwnd,
		dwmwaWindowCornerPreference,
		uintptr(unsafe.Pointer(&cornerPref)),
		unsafe.Sizeof(cornerPref),
	)

	// Native DWM System Backdrops require Windows 11 22H2+ (build >= 22621).
	if windowsBuildNumber() < 22621 {
		return
	}

	backdrop := uint32(dwmsbtNone)
	if mode == WindowBackdropMica {
		backdrop = dwmsbtTabbedWindow
	}
	_, _, _ = procDwmSetWindowAttributeAcr.Call(
		hwnd,
		dwmwaSystemBackdropType,
		uintptr(unsafe.Pointer(&backdrop)),
		unsafe.Sizeof(backdrop),
	)
}

// WindowScale queries the Win32 Per-Monitor v2 DPI of hwnd (or system DPI when hwnd == 0)
// and returns physical pixels per DIP (e.g. 2.0 on 192 DPI / 200% scaling).
func WindowScale(hwnd uintptr) float32 {
	if hwnd != 0 {
		if err := procGetDpiForWindowAcr.Find(); err == nil {
			dpi, _, _ := procGetDpiForWindowAcr.Call(hwnd)
			if dpi >= 48 && dpi <= 960 {
				return float32(dpi) / 96.0
			}
		}
	}
	if err := procGetDpiForSystemAcr.Find(); err == nil {
		dpi, _, _ := procGetDpiForSystemAcr.Call()
		if dpi >= 48 && dpi <= 960 {
			return float32(dpi) / 96.0
		}
	}
	return 1.0
}
