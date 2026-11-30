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
	comctl32Acrylic              = syscall.NewLazyDLL("comctl32.dll")
	procSetWindowCompositionAttr = user32Acrylic.NewProc("SetWindowCompositionAttribute")
	procSendMessageWAcrylic      = user32Acrylic.NewProc("SendMessageW")
	procDwmSetWindowAttributeAcr = dwmapiAcrylic.NewProc("DwmSetWindowAttribute")
	procSetWindowSubclassAcr     = comctl32Acrylic.NewProc("SetWindowSubclass")
	procDefSubclassProcAcr       = comctl32Acrylic.NewProc("DefSubclassProc")

	acrylicSubMu       sync.Mutex
	acrylicActiveHWNDs = map[uintptr]bool{}
	acrylicSubclassPtr = syscall.NewCallback(acrylicKeepActiveSubclassProc)
)

const (
	wcaAccentPolicy               = 19
	accentDisabled                = 0
	accentEnableAcrylicBlurBehind = 4

	wmNCDestroy       = 0x0082
	wmNCActivate      = 0x0086
	acrylicSubclassID = uintptr(0xA1C517)

	dwmwaUseImmersiveDarkMode   = 20
	dwmwaWindowCornerPreference = 33
	dwmwcpRound                 = 2
	dwmwaSystemBackdropType     = 38
	dwmsbtNone                  = 1
	dwmsbtTransientWindow       = 3
)

func isAcrylicActiveHWND(hwnd uintptr) bool {
	acrylicSubMu.Lock()
	active := acrylicActiveHWNDs[hwnd]
	acrylicSubMu.Unlock()
	return active
}

// acrylicKeepActiveSubclassProc intercepts WM_NCACTIVATE(wParam=0) while OS Acrylic is enabled
// and forwards it framed active (wParam=1, lParam=-1), matching Windows popup/flyout mechanics:
// DWM keeps rendering genuine Dark Acrylic blur even when the window is in the background instead
// of dropping to a flat opaque grey/black fallback, while normal WM_ACTIVATE focus still works.
func acrylicKeepActiveSubclassProc(hwnd, uMsg, wParam, lParam, uIdSubclass, dwRefData uintptr) uintptr {
	switch uMsg {
	case wmNCActivate:
		if wParam == 0 && isAcrylicActiveHWND(hwnd) {
			r, _, _ := procDefSubclassProcAcr.Call(hwnd, uMsg, 1, ^uintptr(0))
			return r
		}
	case wmNCDestroy:
		acrylicSubMu.Lock()
		delete(acrylicActiveHWNDs, hwnd)
		acrylicSubMu.Unlock()
	}
	r, _, _ := procDefSubclassProcAcr.Call(hwnd, uMsg, wParam, lParam)
	return r
}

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

// ApplyWindowAcrylic enables genuine native Windows 11 DWM Dark Acrylic (DWMSBT_TRANSIENTWINDOW=3)
// with immersive dark mode and rounded corners over MyGo's WS_EX_NOREDIRECTIONBITMAP window,
// falling back to WCA Acrylic strictly on legacy Windows 10 builds (< 22621) where DWMWA_SYSTEMBACKDROP_TYPE is unsupported.
func ApplyWindowAcrylic(hwnd uintptr, enabled bool) {
	if hwnd == 0 {
		return
	}

	// Ensure DWM dark mode recipe so native Acrylic renders deep darkroom charcoal glass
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

	if enabled {
		acrylicSubMu.Lock()
		acrylicActiveHWNDs[hwnd] = true
		acrylicSubMu.Unlock()
		if err := procSetWindowSubclassAcr.Find(); err == nil {
			_, _, _ = procSetWindowSubclassAcr.Call(hwnd, acrylicSubclassPtr, acrylicSubclassID, 0)
		}

		// Clear any stale legacy WCA policy first so DWM system backdrop composes cleanly
		off := accentPolicy{AccentState: accentDisabled}
		offData := windowCompositionAttribData{
			Attrib: wcaAccentPolicy,
			PvData: unsafe.Pointer(&off),
			CbData: unsafe.Sizeof(off),
		}
		if err := procSetWindowCompositionAttr.Find(); err == nil {
			_, _, _ = procSetWindowCompositionAttr.Call(hwnd, uintptr(unsafe.Pointer(&offData)))
		}

		backdrop := uint32(dwmsbtTransientWindow)
		hr, _, _ := procDwmSetWindowAttributeAcr.Call(
			hwnd,
			dwmwaSystemBackdropType,
			uintptr(unsafe.Pointer(&backdrop)),
			unsafe.Sizeof(backdrop),
		)
		// S_OK (0): native Windows 11 DWM Dark Acrylic is active — keep frame active even when unfocused!
		if hr == 0 {
			_, _, _ = procSendMessageWAcrylic.Call(hwnd, wmNCActivate, 1, ^uintptr(0))
			return
		}

		// Legacy Windows 10 fallback when DWMWA_SYSTEMBACKDROP_TYPE is unsupported
		policy := accentPolicy{
			AccentState:   accentEnableAcrylicBlurBehind,
			AccentFlags:   2,
			GradientColor: 0x52181512,
		}
		data := windowCompositionAttribData{
			Attrib: wcaAccentPolicy,
			PvData: unsafe.Pointer(&policy),
			CbData: unsafe.Sizeof(policy),
		}
		if err := procSetWindowCompositionAttr.Find(); err == nil {
			_, _, _ = procSetWindowCompositionAttr.Call(hwnd, uintptr(unsafe.Pointer(&data)))
		}
		return
	}

	acrylicSubMu.Lock()
	acrylicActiveHWNDs[hwnd] = false
	acrylicSubMu.Unlock()

	backdrop := uint32(dwmsbtNone)
	_, _, _ = procDwmSetWindowAttributeAcr.Call(
		hwnd,
		dwmwaSystemBackdropType,
		uintptr(unsafe.Pointer(&backdrop)),
		unsafe.Sizeof(backdrop),
	)
	policy := accentPolicy{
		AccentState: accentDisabled,
	}
	data := windowCompositionAttribData{
		Attrib: wcaAccentPolicy,
		PvData: unsafe.Pointer(&policy),
		CbData: unsafe.Sizeof(policy),
	}
	if err := procSetWindowCompositionAttr.Find(); err == nil {
		_, _, _ = procSetWindowCompositionAttr.Call(hwnd, uintptr(unsafe.Pointer(&data)))
	}
}
