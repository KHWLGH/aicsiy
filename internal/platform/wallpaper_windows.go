//go:build windows

package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"aicsiy/internal/wincom"
)

var (
	procEnumDisplayMonitors = user32ICC.NewProc("EnumDisplayMonitors")
	procCoCreateInstanceWP  = ole32Shell.NewProc("CoCreateInstance")
	procCoTaskMemFreeWP     = ole32Shell.NewProc("CoTaskMemFree")

	enumMonitorsMu     sync.Mutex
	enumMonitorsList   []DisplayMonitor
	enumMonitorsTarget uintptr

	enumMonitorsCallbackOnce sync.Once
	enumMonitorsCallbackPtr  uintptr
)

type winGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

var (
	// CLSID_DesktopWallpaper {C2CF3110-460E-4fc1-B9D0-8A1C0C9CC4BD}
	clsidDesktopWallpaper = winGUID{
		Data1: 0xC2CF3110,
		Data2: 0x460E,
		Data3: 0x4FC1,
		Data4: [8]byte{0xB9, 0xD0, 0x8A, 0x1C, 0x0C, 0x9C, 0xC4, 0xBD},
	}
	// IID_IDesktopWallpaper {B92B56A9-8B55-4E14-9A89-0199BBB6F93B}
	iidIDesktopWallpaper = winGUID{
		Data1: 0xB92B56A9,
		Data2: 0x8B55,
		Data3: 0x4E14,
		Data4: [8]byte{0x9A, 0x89, 0x01, 0x99, 0xBB, 0xB6, 0xF9, 0x3B},
	}
)

const (
	clsctxAll = 0x17
	dwposFill = 4 // DWPOS_FILL
)

func getEnumMonitorsCallback() uintptr {
	enumMonitorsCallbackOnce.Do(func() {
		enumMonitorsCallbackPtr = syscall.NewCallback(func(hMon, _, _, _ uintptr) uintptr {
			var mi monitorInfoExW
			mi.cbSize = uint32(unsafe.Sizeof(mi))
			ok, _, _ := procGetMonitorInfo.Call(hMon, uintptr(unsafe.Pointer(&mi)))
			if ok == 0 {
				return 1
			}
			w := int(mi.rcMonitor[2] - mi.rcMonitor[0])
			h := int(mi.rcMonitor[3] - mi.rcMonitor[1])
			if w <= 0 || h <= 0 {
				return 1
			}
			wl := clampIntWP(int(mi.rcWork[0]-mi.rcMonitor[0]), 0, w)
			wt := clampIntWP(int(mi.rcWork[1]-mi.rcMonitor[1]), 0, h)
			wr := clampIntWP(int(mi.rcWork[2]-mi.rcMonitor[0]), wl, w)
			wb := clampIntWP(int(mi.rcWork[3]-mi.rcMonitor[1]), wt, h)
			enumMonitorsList = append(enumMonitorsList, DisplayMonitor{
				DeviceName: syscall.UTF16ToString(mi.szDevice[:]),
				Left:       int(mi.rcMonitor[0]),
				Top:        int(mi.rcMonitor[1]),
				Width:      w,
				Height:     h,
				WorkLeft:   wl,
				WorkTop:    wt,
				WorkRight:  wr,
				WorkBottom: wb,
				Primary:    mi.dwFlags&1 != 0,
				Current:    enumMonitorsTarget != 0 && hMon == enumMonitorsTarget,
			})
			return 1
		})
	})
	return enumMonitorsCallbackPtr
}

func clampIntWP(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// DesktopMonitors enumerates active Windows physical displays along with their taskbar-free
// work areas and IDesktopWallpaper device IDs, flagging the display hosting hwnd as Current.
func DesktopMonitors(hwnd uintptr) []DisplayMonitor {
	if procEnumDisplayMonitors.Find() != nil || procGetMonitorInfo.Find() != nil {
		return []DisplayMonitor{DefaultDisplayMonitor()}
	}
	var targetHMon uintptr
	if procMonitorFromWin.Find() == nil {
		const monitorDefaultToPrimary = 1
		targetHMon, _, _ = procMonitorFromWin.Call(hwnd, monitorDefaultToPrimary)
	}

	enumMonitorsMu.Lock()
	enumMonitorsList = enumMonitorsList[:0]
	enumMonitorsTarget = targetHMon
	_, _, _ = procEnumDisplayMonitors.Call(0, 0, getEnumMonitorsCallback(), 0)
	mons := append([]DisplayMonitor(nil), enumMonitorsList...)
	enumMonitorsMu.Unlock()

	if len(mons) == 0 {
		return []DisplayMonitor{DefaultDisplayMonitor()}
	}

	sort.SliceStable(mons, func(i, j int) bool {
		if mons[i].Primary != mons[j].Primary {
			return mons[i].Primary
		}
		if mons[i].Left != mons[j].Left {
			return mons[i].Left < mons[j].Left
		}
		return mons[i].Top < mons[j].Top
	})
	hasCurrent := false
	for i := range mons {
		mons[i].Index = i + 1
		if mons[i].Current {
			hasCurrent = true
		}
	}
	if !hasCurrent {
		mons[0].Current = true
	}

	if len(mons) > 1 {
		attachDesktopWallpaperIDs(mons)
	}
	return mons
}

func withDesktopWallpaperCOM(fn func(wp uintptr) error) error {
	if procCoCreateInstanceWP.Find() != nil || procCoInitializeExShell.Find() != nil {
		return fmt.Errorf("COM unavailable")
	}
	errCh := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		comInited := false
		hr, _, _ := procCoInitializeExShell.Call(0, coinitApartmentThreaded|coinitDisableOLE1DDE)
		if hr == 0 || hr == 1 {
			comInited = true
		} else if wincom.Failed(hr) {
			errCh <- fmt.Errorf("CoInitializeEx failed: 0x%08x", uint32(hr))
			return
		}
		if comInited && procCoUninitializeShell.Find() == nil {
			defer procCoUninitializeShell.Call()
		}

		var wp uintptr
		hr, _, _ = procCoCreateInstanceWP.Call(
			uintptr(unsafe.Pointer(&clsidDesktopWallpaper)),
			0,
			clsctxAll,
			uintptr(unsafe.Pointer(&iidIDesktopWallpaper)),
			uintptr(unsafe.Pointer(&wp)),
		)
		if wincom.Failed(hr) || wp == 0 {
			errCh <- fmt.Errorf("CoCreateInstance(DesktopWallpaper) failed: 0x%08x", uint32(hr))
			return
		}
		defer wincom.Release(wp)
		errCh <- fn(wp)
	}()
	return <-errCh
}

func utf16PtrToString(ptr uintptr) string {
	if ptr == 0 {
		return ""
	}
	var buf []uint16
	for i := uintptr(0); i < 1024; i++ {
		ch := *(*uint16)(unsafe.Add(wincom.NativePointer(ptr), i*2))
		if ch == 0 {
			break
		}
		buf = append(buf, ch)
	}
	return syscall.UTF16ToString(buf)
}

func attachDesktopWallpaperIDs(mons []DisplayMonitor) {
	_ = withDesktopWallpaperCOM(func(wp uintptr) error {
		var count uint32
		// Slot 6: GetMonitorDevicePathCount(UINT *count)
		if hr := wincom.Call(wp, 6, uintptr(unsafe.Pointer(&count))); wincom.Failed(hr) || count == 0 || count > 64 {
			return nil
		}
		for idx := uint32(0); idx < count; idx++ {
			var idPtr uintptr
			// Slot 5: GetMonitorDevicePathAt(UINT monitorIndex, LPWSTR *monitorID)
			if hr := wincom.Call(wp, 5, uintptr(idx), uintptr(unsafe.Pointer(&idPtr))); wincom.Failed(hr) || idPtr == 0 {
				continue
			}
			var rc winRect
			// Slot 7: GetMonitorRECT(LPCWSTR monitorID, RECT *displayRect)
			hrRect := wincom.Call(wp, 7, idPtr, uintptr(unsafe.Pointer(&rc)))
			idStr := utf16PtrToString(idPtr)
			if procCoTaskMemFreeWP.Find() == nil {
				_, _, _ = procCoTaskMemFreeWP.Call(idPtr)
			}
			if wincom.Failed(hrRect) || idStr == "" {
				continue
			}
			rw := int(rc.Right - rc.Left)
			rh := int(rc.Bottom - rc.Top)
			for i := range mons {
				if mons[i].ID == "" && mons[i].Left == int(rc.Left) && mons[i].Top == int(rc.Top) && mons[i].Width == rw && mons[i].Height == rh {
					mons[i].ID = idStr
					break
				}
			}
		}
		return nil
	})
}

// SetDesktopWallpaperForMonitor applies imagePath as the Windows desktop wallpaper with
// Fill (1:1 exact frame) positioning. When monitorID is non-empty and IDesktopWallpaper is
// available, only that monitor is updated; when monitorID is empty, all monitors are updated.
func SetDesktopWallpaperForMonitor(monitorID, imagePath string) error {
	abs, err := filepath.Abs(strings.TrimSpace(imagePath))
	if err != nil {
		return err
	}
	if _, err := os.Stat(abs); err != nil {
		return err
	}
	shellPath := toShellCompatiblePath(abs)
	pathPtr, err := syscall.UTF16PtrFromString(shellPath)
	if err != nil {
		return err
	}
	var monPtr *uint16
	if strings.TrimSpace(monitorID) != "" {
		monPtr, err = syscall.UTF16PtrFromString(monitorID)
		if err != nil {
			return err
		}
	}

	comErr := withDesktopWallpaperCOM(func(wp uintptr) error {
		// Slot 10: SetPosition(DWPOS_FILL) so the pre-framed exact-resolution image renders 1:1.
		_ = wincom.Call(wp, 10, dwposFill)
		var monArg uintptr
		if monPtr != nil {
			monArg = uintptr(unsafe.Pointer(monPtr))
		}
		// Slot 3: SetWallpaper(LPCWSTR monitorID, LPCWSTR wallpaper)
		hr := wincom.Call(wp, 3, monArg, uintptr(unsafe.Pointer(pathPtr)))
		if wincom.Failed(hr) {
			return fmt.Errorf("IDesktopWallpaper.SetWallpaper failed: 0x%08x", uint32(hr))
		}
		return nil
	})
	if comErr == nil {
		return nil
	}

	// Fallback to classic registry Fill style + SystemParametersInfoW(SPI_SETDESKWALLPAPER).
	_ = regSetString(hkeyCurrentUser, `Control Panel\Desktop`, "WallpaperStyle", "10")
	_ = regSetString(hkeyCurrentUser, `Control Panel\Desktop`, "TileWallpaper", "0")
	return SetDesktopWallpaper(abs)
}
