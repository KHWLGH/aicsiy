//go:build windows

package platform

import (
	"syscall"
	"unsafe"
)

var (
	user32Acrylic                 = syscall.NewLazyDLL("user32.dll")
	dwmapiAcrylic                 = syscall.NewLazyDLL("dwmapi.dll")
	procSetWindowCompositionAttr  = user32Acrylic.NewProc("SetWindowCompositionAttribute")
	procDwmSetWindowAttributeAcr  = dwmapiAcrylic.NewProc("DwmSetWindowAttribute")
)

const (
	wcaAccentPolicy               = 19
	accentDisabled                = 0
	accentEnableAcrylicBlurBehind = 4

	dwmwaWindowCornerPreference = 33
	dwmwcpRound                 = 2
	dwmwaSystemBackdropType     = 38
	dwmsbtNone                  = 1
	dwmsbtTransientWindow       = 3
)

type accentPolicy struct {
	AccentState   uint32
	AccentFlags   uint32
	GradientColor uint32 // AABBGGRR
	AnimationID   uint32
}

type windowCompositionAttribData struct {
	Attrib uint32
	PvData unsafe.Pointer
	CbData uintptr
}

// ApplyWindowAcrylic applies Windows Composition Acrylic blur that stays active in BOTH
// foreground and unfocused background windows (unlike DWMWA_SYSTEMBACKDROP_TYPE=3, which
// turns flat opaque grey when the window loses focus), while preserving Win11 rounded corners.
func ApplyWindowAcrylic(hwnd uintptr, enabled bool) {
	if hwnd == 0 {
		return
	}

	// Preserve native Windows 11 rounded corners cleanly
	cornerPref := uint32(dwmwcpRound)
	_, _, _ = procDwmSetWindowAttributeAcr.Call(
		hwnd,
		dwmwaWindowCornerPreference,
		uintptr(unsafe.Pointer(&cornerPref)),
		unsafe.Sizeof(cornerPref),
	)

	// Clear DWM's focus-sensitive system backdrop so our WCA accent controls blur consistently
	backdrop := uint32(dwmsbtNone)
	_, _, _ = procDwmSetWindowAttributeAcr.Call(
		hwnd,
		dwmwaSystemBackdropType,
		uintptr(unsafe.Pointer(&backdrop)),
		unsafe.Sizeof(backdrop),
	)

	var policy accentPolicy
	if enabled {
		policy = accentPolicy{
			AccentState:   accentEnableAcrylicBlurBehind,
			AccentFlags:   2,
			GradientColor: 0xB8181513, // ~72% deep neutral darkroom charcoal (#131518)
		}
	} else {
		policy = accentPolicy{
			AccentState: accentDisabled,
		}
	}

	data := windowCompositionAttribData{
		Attrib: wcaAccentPolicy,
		PvData: unsafe.Pointer(&policy),
		CbData: unsafe.Sizeof(policy),
	}
	if err := procSetWindowCompositionAttr.Find(); err == nil {
		r, _, _ := procSetWindowCompositionAttr.Call(hwnd, uintptr(unsafe.Pointer(&data)))
		if r != 0 {
			return
		}
	}

	// Fallback if SetWindowCompositionAttribute is unavailable on a future OS build
	if enabled {
		fb := uint32(dwmsbtTransientWindow)
		_, _, _ = procDwmSetWindowAttributeAcr.Call(
			hwnd,
			dwmwaSystemBackdropType,
			uintptr(unsafe.Pointer(&fb)),
			unsafe.Sizeof(fb),
		)
	}
}
