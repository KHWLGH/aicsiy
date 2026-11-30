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

	dwmwaUseImmersiveDarkMode   = 20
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

// ApplyWindowAcrylic enables persistent Windows Dark Acrylic blur that stays active in BOTH
// foreground and unfocused background windows ("后台") — unlike DWMWA_SYSTEMBACKDROP_TYPE=3
// (DWMSBT_TRANSIENTWINDOW), which turns flat opaque grey (#2B2B2B) whenever the window loses focus.
// Preserves immersive dark mode and native Windows 11 rounded corners over MyGo's DirectComposition window.
func ApplyWindowAcrylic(hwnd uintptr, enabled bool) {
	if hwnd == 0 {
		return
	}

	// Ensure DWM dark mode recipe (so borders & fallback surfaces stay deep darkroom)
	darkMode := uint32(1)
	_, _, _ = procDwmSetWindowAttributeAcr.Call(
		hwnd,
		dwmwaUseImmersiveDarkMode,
		uintptr(unsafe.Pointer(&darkMode)),
		unsafe.Sizeof(darkMode),
	)

	// Preserve native Windows 11 rounded corners cleanly
	cornerPref := uint32(dwmwcpRound)
	_, _, _ = procDwmSetWindowAttributeAcr.Call(
		hwnd,
		dwmwaWindowCornerPreference,
		uintptr(unsafe.Pointer(&cornerPref)),
		unsafe.Sizeof(cornerPref),
	)

	// Clear DWM's focus-dropping system backdrop so WCA Acrylic controls blur uniformly
	// across focused foreground and unfocused background states.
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
			GradientColor: 0x4E181512, // ~30.5% alpha neutral charcoal (#121518) -> ~70% live Gaussian blur in foreground & background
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
