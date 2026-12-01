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
	procIsIconicAcr              = user32Acrylic.NewProc("IsIconic")
	procGetDpiForWindowAcr       = user32Acrylic.NewProc("GetDpiForWindow")
	procGetDpiForSystemAcr       = user32Acrylic.NewProc("GetDpiForSystem")
	procDwmSetWindowAttributeAcr = dwmapiAcrylic.NewProc("DwmSetWindowAttribute")
	procSetWindowSubclassAcr     = comctl32Acrylic.NewProc("SetWindowSubclass")
	procRemoveWindowSubclassAcr  = comctl32Acrylic.NewProc("RemoveWindowSubclass")
	procDefSubclassProcAcr       = comctl32Acrylic.NewProc("DefSubclassProc")

	acrylicSubMu       sync.Mutex
	acrylicStates      = map[uintptr]*acrylicHWNDState{}
	acrylicSubclassPtr uintptr
)

func init() {
	acrylicSubclassPtr = syscall.NewCallback(acrylicKeepActiveSubclassProc)
}

type acrylicHWNDState struct {
	enabled    bool
	minimizing bool
	wasIconic  bool
}

const (
	wcaAccentPolicy               = 19
	accentDisabled                = 0
	accentEnableAcrylicBlurBehind = 4

	wmSize            = 0x0005
	wmNCDestroy       = 0x0082
	wmNCActivate      = 0x0086
	wmSysCommand      = 0x0112
	scMinimize        = 0xF020
	sizeMinimized     = 1
	acrylicSubclassID = uintptr(0xA1C517)

	dwmwaUseImmersiveDarkMode   = 20
	dwmwaWindowCornerPreference = 33
	dwmwcpRound                 = 2
	dwmwaSystemBackdropType     = 38
	dwmsbtNone                  = 1
	dwmsbtTransientWindow       = 3
)

func getAcrylicState(hwnd uintptr, create bool) *acrylicHWNDState {
	acrylicSubMu.Lock()
	defer acrylicSubMu.Unlock()
	st := acrylicStates[hwnd]
	if st == nil && create {
		st = &acrylicHWNDState{}
		acrylicStates[hwnd] = st
	}
	return st
}

func isWindowIconic(hwnd uintptr) bool {
	if err := procIsIconicAcr.Find(); err != nil {
		return false
	}
	r, _, _ := procIsIconicAcr.Call(hwnd)
	return r != 0
}

// acrylicKeepActiveSubclassProc intercepts WM_NCACTIVATE(wParam=0) while OS Acrylic is enabled
// and forwards it framed active (wParam=1, lParam=-1), matching Windows popup/flyout mechanics so
// DWM keeps rendering genuine Dark Acrylic blur in unfocused background windows.
// Crucially, it steps aside cleanly during SC_MINIMIZE and while minimized (IsIconic) so Windows'
// native minimize/restore animation runs smoothly without DWM state jumps.
func acrylicKeepActiveSubclassProc(hwnd, uMsg, wParam, lParam, uIdSubclass, dwRefData uintptr) uintptr {
	switch uMsg {
	case wmSysCommand:
		if wParam&0xFFF0 == scMinimize {
			if st := getAcrylicState(hwnd, false); st != nil {
				acrylicSubMu.Lock()
				st.minimizing = true
				acrylicSubMu.Unlock()
				r, _, _ := procDefSubclassProcAcr.Call(hwnd, uMsg, wParam, lParam)
				acrylicSubMu.Lock()
				st.minimizing = false
				acrylicSubMu.Unlock()
				return r
			}
		}
	case wmSize:
		if st := getAcrylicState(hwnd, false); st != nil {
			acrylicSubMu.Lock()
			st.wasIconic = wParam == sizeMinimized
			acrylicSubMu.Unlock()
		}
	case wmNCActivate:
		if wParam == 0 {
			acrylicSubMu.Lock()
			st := acrylicStates[hwnd]
			keepActive := st != nil && st.enabled && !st.minimizing && !st.wasIconic
			acrylicSubMu.Unlock()
			if keepActive && !isWindowIconic(hwnd) {
				r, _, _ := procDefSubclassProcAcr.Call(hwnd, uMsg, 1, ^uintptr(0))
				return r
			}
		}
	case wmNCDestroy:
		acrylicSubMu.Lock()
		delete(acrylicStates, hwnd)
		acrylicSubMu.Unlock()
		if err := procRemoveWindowSubclassAcr.Find(); err == nil {
			_, _, _ = procRemoveWindowSubclassAcr.Call(hwnd, acrylicSubclassPtr, acrylicSubclassID)
		}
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
		st := getAcrylicState(hwnd, true)
		acrylicSubMu.Lock()
		st.enabled = true
		acrylicSubMu.Unlock()
		if err := procSetWindowSubclassAcr.Find(); err == nil {
			_, _, _ = procSetWindowSubclassAcr.Call(hwnd, acrylicSubclassPtr, acrylicSubclassID, 0)
		}

		// Try native Windows 11 DWM Dark Acrylic first WITHOUT touching legacy SetWindowCompositionAttribute
		// (calling undocumented WCA on Windows 11 22H2+ disturbs DWM's live resize/minimize backdrop state).
		backdrop := uint32(dwmsbtTransientWindow)
		hr, _, _ := procDwmSetWindowAttributeAcr.Call(
			hwnd,
			dwmwaSystemBackdropType,
			uintptr(unsafe.Pointer(&backdrop)),
			unsafe.Sizeof(backdrop),
		)
		if hr == 0 {
			if !isWindowIconic(hwnd) {
				_, _, _ = procSendMessageWAcrylic.Call(hwnd, wmNCActivate, 1, ^uintptr(0))
			}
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

	if st := getAcrylicState(hwnd, false); st != nil {
		acrylicSubMu.Lock()
		st.enabled = false
		acrylicSubMu.Unlock()
	}
	if err := procRemoveWindowSubclassAcr.Find(); err == nil {
		_, _, _ = procRemoveWindowSubclassAcr.Call(hwnd, acrylicSubclassPtr, acrylicSubclassID)
	}

	backdrop := uint32(dwmsbtNone)
	hr, _, _ := procDwmSetWindowAttributeAcr.Call(
		hwnd,
		dwmwaSystemBackdropType,
		uintptr(unsafe.Pointer(&backdrop)),
		unsafe.Sizeof(backdrop),
	)
	if hr == 0 {
		return
	}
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
