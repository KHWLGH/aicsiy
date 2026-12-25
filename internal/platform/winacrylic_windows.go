//go:build windows

package platform

import (
	"sync"
	"syscall"
	"unsafe"

	"aicsiy/internal/wincom"
)

var (
	user32Acrylic                = wincom.DLL("user32.dll")
	dwmapiAcrylic                = wincom.DLL("dwmapi.dll")
	ntdllAcrylic                 = wincom.DLL("ntdll.dll")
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
	dwmwaUseImmersiveDarkModeOld = 19
	dwmwaUseImmersiveDarkMode    = 20
	dwmwaWindowCornerPreference  = 33
	dwmwcpRound                  = 2
	dwmwaSystemBackdropType      = 38
	dwmsbtNone                   = 1
)

// ApplyWindowTheme configures native Windows 11 DWM frame dark/light appearance,
// native rounded corners, and opaque matte composition (zero Mica wallpaper bleed).
func ApplyWindowTheme(hwnd uintptr, dark bool) {
	if hwnd == 0 {
		return
	}

	// Sync DWM immersive dark mode so the native rounded window border & title frame match Dark/Light cleanly
	// (tries attribute 20 for Win10 20H1+/Win11, then falls back to attribute 19 for Win10 1809–1909).
	darkMode := uint32(0)
	if dark {
		darkMode = 1
	}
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

	// Explicitly disable OS Mica/Acrylic backdrop on Windows 11 22H2+ (build >= 22621).
	if windowsBuildNumber() >= 22621 {
		backdrop := uint32(dwmsbtNone)
		_, _, _ = procDwmSetWindowAttributeAcr.Call(
			hwnd,
			dwmwaSystemBackdropType,
			uintptr(unsafe.Pointer(&backdrop)),
			unsafe.Sizeof(backdrop),
		)
	}
}

// IsSystemDark reports whether Windows is currently configured for Dark app mode
// (HKCU\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize\AppsUseLightTheme == 0).
func IsSystemDark() bool {
	subKey, err := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`)
	if err != nil {
		return true
	}
	valName, err := syscall.UTF16PtrFromString("AppsUseLightTheme")
	if err != nil {
		return true
	}
	var hKey uintptr
	r, _, _ := procRegOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(subKey)),
		0,
		keyRead,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r != 0 {
		return true
	}
	defer procRegCloseKey.Call(hKey)

	var typ uint32
	var data uint32
	dataSize := uint32(unsafe.Sizeof(data))
	r, _, _ = procRegQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(valName)),
		0,
		uintptr(unsafe.Pointer(&typ)),
		uintptr(unsafe.Pointer(&data)),
		uintptr(unsafe.Pointer(&dataSize)),
	)
	if r != 0 {
		return true
	}
	return data == 0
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
