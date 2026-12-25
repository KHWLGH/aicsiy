//go:build windows

package platform

import (
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"aicsiy/internal/wincom"
)

var (
	user32ICC                      = wincom.DLL("user32.dll")
	gdi32ICC                       = wincom.DLL("gdi32.dll")
	mscmsICC                       = wincom.DLL("mscms.dll")
	kernel32ICC                    = wincom.DLL("kernel32.dll")
	procMonitorFromWin             = user32ICC.NewProc("MonitorFromWindow")
	procGetMonitorInfo             = user32ICC.NewProc("GetMonitorInfoW")
	procEnumDisplayDevicesW        = user32ICC.NewProc("EnumDisplayDevicesW")
	procGetDisplayConfigBufSizes   = user32ICC.NewProc("GetDisplayConfigBufferSizes")
	procQueryDisplayConfig         = user32ICC.NewProc("QueryDisplayConfig")
	procDisplayConfigGetDeviceInfo = user32ICC.NewProc("DisplayConfigGetDeviceInfo")
	procRegisterClassExW           = user32ICC.NewProc("RegisterClassExW")
	procCreateWindowExW            = user32ICC.NewProc("CreateWindowExW")
	procDestroyWindow              = user32ICC.NewProc("DestroyWindow")
	procDefWindowProcW             = user32ICC.NewProc("DefWindowProcW")
	procGetMessageW                = user32ICC.NewProc("GetMessageW")
	procDispatchMessageW           = user32ICC.NewProc("DispatchMessageW")
	procPostMessageW               = user32ICC.NewProc("PostMessageW")
	procPostQuitMessage            = user32ICC.NewProc("PostQuitMessage")
	procGetModuleHandleWICC        = kernel32ICC.NewProc("GetModuleHandleW")
	procCreateDCW                  = gdi32ICC.NewProc("CreateDCW")
	procDeleteDC                   = gdi32ICC.NewProc("DeleteDC")
	procGetICMProfileW             = gdi32ICC.NewProc("GetICMProfileW")
	procWcsGetUsePerUserProfiles   = mscmsICC.NewProc("WcsGetUsePerUserProfiles")
	procWcsGetDefaultColorProfSize = mscmsICC.NewProc("WcsGetDefaultColorProfileSize")
	procWcsGetDefaultColorProfile  = mscmsICC.NewProc("WcsGetDefaultColorProfile")
	procGetColorDirectoryW         = mscmsICC.NewProc("GetColorDirectoryW")
)

const (
	wcsClassMonitor                  = 0x6D6E7472 // 'mntr' (CLASS_MONITOR)
	wcsScopeSystemWide               = 0          // WCS_PROFILE_MANAGEMENT_SCOPE_SYSTEM_WIDE
	wcsScopeCurrentUser              = 1          // WCS_PROFILE_MANAGEMENT_SCOPE_CURRENT_USER
	wcsCPTICC                        = 0          // CPT_ICC
	wcsCPSTNone                      = 4          // CPST_NONE
	wcsCPSTStandardDisplayColorMode  = 7          // CPST_STANDARD_DISPLAY_COLOR_MODE
	displayDeviceActive              = 0x00000001
	displayDevicePrimaryDevice       = 0x00000004
	wmDispDestroy                    = 0x0002
	wmDispClose                      = 0x0010
	wmDisplayChange                  = 0x007E
	wsDispPopup                      = 0x80000000
)

type monitorInfoExW struct {
	cbSize    uint32
	rcMonitor [4]int32
	rcWork    [4]int32
	dwFlags   uint32
	szDevice  [32]uint16
}

type displayDeviceW struct {
	cb           uint32
	deviceName   [32]uint16
	deviceString [128]uint16
	stateFlags   uint32
	deviceID     [128]uint16
	deviceKey    [128]uint16
}

type winLUID struct {
	LowPart  uint32
	HighPart int32
}

type displayConfigPathSourceInfo struct {
	AdapterID   winLUID
	ID          uint32
	ModeInfoIdx uint32
	StatusFlags uint32
}

type displayConfigRational struct {
	Numerator   uint32
	Denominator uint32
}

type displayConfigPathTargetInfo struct {
	AdapterID        winLUID
	ID               uint32
	ModeInfoIdx      uint32
	OutputTechnology uint32
	Rotation         uint32
	Scaling          uint32
	RefreshRate      displayConfigRational
	ScanLineOrdering uint32
	TargetAvailable  int32
	StatusFlags      uint32
}

type displayConfigPathInfo struct {
	SourceInfo displayConfigPathSourceInfo
	TargetInfo displayConfigPathTargetInfo
	Flags      uint32
}

type displayConfigModeInfo struct {
	InfoType  uint32
	ID        uint32
	AdapterID winLUID
	Data      [48]byte
}

type displayConfigDeviceInfoHeader struct {
	Type      uint32
	Size      uint32
	AdapterID winLUID
	ID        uint32
}

type displayConfigSourceDeviceName struct {
	Header            displayConfigDeviceInfoHeader
	ViewGdiDeviceName [32]uint16
}

type displayConfigGetAdvancedColorInfo struct {
	Header              displayConfigDeviceInfoHeader
	Value               uint32 // bit 0: supported, bit 1: advancedColorEnabled (HDR or Win11 ACM)
	ColorEncoding       uint32
	BitsPerColorChannel uint32
}

type displayConfigSDRWhiteLevel struct {
	Header        displayConfigDeviceInfoHeader
	SDRWhiteLevel uint32 // in units of 0.08 nits (value * 80 / 1000 == nits; 1000 = 80 nits, 2500 = 200 nits)
}

func monitorDeviceName(hwnd uintptr) string {
	const monitorDefaultToPrimary = 1
	if procMonitorFromWin.Find() != nil || procGetMonitorInfo.Find() != nil {
		return ""
	}
	hmon, _, _ := procMonitorFromWin.Call(hwnd, monitorDefaultToPrimary)
	if hmon == 0 {
		return ""
	}
	var mi monitorInfoExW
	mi.cbSize = uint32(unsafe.Sizeof(mi))
	ok, _, _ := procGetMonitorInfo.Call(hmon, uintptr(unsafe.Pointer(&mi)))
	if ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(mi.szDevice[:])
}

// MonitorDeviceName returns the GDI display device name (e.g. `\\.\DISPLAY1`) for hwnd (or primary when hwnd == 0).
func MonitorDeviceName(hwnd uintptr) string {
	return monitorDeviceName(hwnd)
}

// MonitorDisplayColorInfo fetches the monitor's ICC profile (preferring WCS per-user calibrated
// profiles via mscms.dll WcsGetDefaultColorProfile and falling back to GDI GetICMProfileW;
// nil when Windows HDR/ACM is active), HDR SDR-content white level in nits, and device name
// in a single QueryDisplayConfig round-trip.
func MonitorDisplayColorInfo(hwnd uintptr) (icc []byte, sdrWhiteNits float32, devName string) {
	const defaultSDRWhiteNits = float32(203.0)
	sdrWhiteNits = defaultSDRWhiteNits
	devName = monitorDeviceName(hwnd)
	sysCM := false

	if procGetDisplayConfigBufSizes.Find() == nil &&
		procQueryDisplayConfig.Find() == nil &&
		procDisplayConfigGetDeviceInfo.Find() == nil {
		const (
			qdcOnlyActivePaths            = 0x00000002
			deviceInfoGetSourceName       = 1
			deviceInfoGetAdvancedColorInf = 9
			deviceInfoGetSDRWhite         = 11
			errInsufficientBuffer         = 122
		)
		var paths []displayConfigPathInfo
		var numPaths uint32
		// Retry up to 3 times if a display hot-plug changes topology between buffer-size query and read.
		for attempt := 0; attempt < 3; attempt++ {
			var numModes uint32
			r, _, _ := procGetDisplayConfigBufSizes.Call(
				qdcOnlyActivePaths,
				uintptr(unsafe.Pointer(&numPaths)),
				uintptr(unsafe.Pointer(&numModes)),
			)
			if r != 0 || numPaths == 0 || numPaths > 128 {
				paths = nil
				break
			}
			candPaths := make([]displayConfigPathInfo, numPaths)
			candModes := make([]displayConfigModeInfo, max(numModes, 1))
			qr, _, _ := procQueryDisplayConfig.Call(
				qdcOnlyActivePaths,
				uintptr(unsafe.Pointer(&numPaths)),
				uintptr(unsafe.Pointer(&candPaths[0])),
				uintptr(unsafe.Pointer(&numModes)),
				uintptr(unsafe.Pointer(&candModes[0])),
				0,
			)
			if qr == 0 {
				paths = candPaths[:numPaths]
				break
			}
			if qr != errInsufficientBuffer {
				paths = nil
				break
			}
		}
		for i := range paths {
			p := paths[i]
			if devName != "" {
				var srcName displayConfigSourceDeviceName
				srcName.Header.Type = deviceInfoGetSourceName
				srcName.Header.Size = uint32(unsafe.Sizeof(srcName))
				srcName.Header.AdapterID = p.SourceInfo.AdapterID
				srcName.Header.ID = p.SourceInfo.ID
				if rr, _, _ := procDisplayConfigGetDeviceInfo.Call(uintptr(unsafe.Pointer(&srcName))); rr != 0 {
					continue
				}
				if syscall.UTF16ToString(srcName.ViewGdiDeviceName[:]) != devName {
					continue
				}
			}
			var adv displayConfigGetAdvancedColorInfo
			adv.Header.Type = deviceInfoGetAdvancedColorInf
			adv.Header.Size = uint32(unsafe.Sizeof(adv))
			adv.Header.AdapterID = p.TargetInfo.AdapterID
			adv.Header.ID = p.TargetInfo.ID
			if rr, _, _ := procDisplayConfigGetDeviceInfo.Call(uintptr(unsafe.Pointer(&adv))); rr == 0 {
				if adv.Value&0x2 != 0 {
					sysCM = true
				}
			}
			var sdr displayConfigSDRWhiteLevel
			sdr.Header.Type = deviceInfoGetSDRWhite
			sdr.Header.Size = uint32(unsafe.Sizeof(sdr))
			sdr.Header.AdapterID = p.TargetInfo.AdapterID
			sdr.Header.ID = p.TargetInfo.ID
			if rr, _, _ := procDisplayConfigGetDeviceInfo.Call(uintptr(unsafe.Pointer(&sdr))); rr == 0 && sdr.SDRWhiteLevel > 0 {
				nits := float32(sdr.SDRWhiteLevel) * 80.0 / 1000.0
				if nits >= 80.0 && nits <= 600.0 {
					sdrWhiteNits = nits
				}
			}
			if devName != "" {
				break
			}
		}
	}
	if !sysCM {
		icc = readMonitorICCForDevice(devName)
	}
	return icc, sdrWhiteNits, devName
}

func readMonitorICCForDevice(devName string) []byte {
	if raw := readMonitorWCSICCForDevice(devName); len(raw) > 0 {
		return raw
	}
	return readMonitorGDIICCForDevice(devName)
}

func monitorWCSDeviceKey(devName string) string {
	if procEnumDisplayDevicesW.Find() != nil {
		return ""
	}
	adapterName := strings.TrimSpace(devName)
	if adapterName == "" {
		for idx := uint32(0); idx < 16; idx++ {
			var ad displayDeviceW
			ad.cb = uint32(unsafe.Sizeof(ad))
			ok, _, _ := procEnumDisplayDevicesW.Call(0, uintptr(idx), uintptr(unsafe.Pointer(&ad)), 0)
			if ok == 0 {
				break
			}
			if ad.stateFlags&displayDevicePrimaryDevice != 0 {
				adapterName = syscall.UTF16ToString(ad.deviceName[:])
				break
			}
			if adapterName == "" && ad.stateFlags&displayDeviceActive != 0 {
				adapterName = syscall.UTF16ToString(ad.deviceName[:])
			}
		}
	}
	if adapterName == "" {
		return ""
	}
	adapterPtr, err := syscall.UTF16PtrFromString(adapterName)
	if err != nil {
		return ""
	}
	var fallbackKey string
	for idx := uint32(0); idx < 8; idx++ {
		var mon displayDeviceW
		mon.cb = uint32(unsafe.Sizeof(mon))
		ok, _, _ := procEnumDisplayDevicesW.Call(
			uintptr(unsafe.Pointer(adapterPtr)),
			uintptr(idx),
			uintptr(unsafe.Pointer(&mon)),
			0,
		)
		if ok == 0 {
			break
		}
		key := strings.TrimSpace(syscall.UTF16ToString(mon.deviceKey[:]))
		if key == "" {
			continue
		}
		if mon.stateFlags&displayDeviceActive != 0 {
			return key
		}
		if fallbackKey == "" {
			fallbackKey = key
		}
	}
	return fallbackKey
}

func windowsColorDirectory() string {
	if procGetColorDirectoryW.Find() != nil {
		return ""
	}
	var buf [520]uint16
	cb := uint32(len(buf) * 2)
	ok, _, _ := procGetColorDirectoryW.Call(0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&cb)))
	if ok == 0 {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf[:]))
}

func queryWCSDefaultProfilePath(devKey string, scope uint32, subtype uint32) string {
	if devKey == "" || procWcsGetDefaultColorProfSize.Find() != nil || procWcsGetDefaultColorProfile.Find() != nil {
		return ""
	}
	devPtr, err := syscall.UTF16PtrFromString(devKey)
	if err != nil {
		return ""
	}
	var cbBytes uint32
	ok, _, _ := procWcsGetDefaultColorProfSize.Call(
		uintptr(scope),
		uintptr(unsafe.Pointer(devPtr)),
		wcsCPTICC,
		uintptr(subtype),
		0,
		uintptr(unsafe.Pointer(&cbBytes)),
	)
	if ok == 0 || cbBytes < 2 || cbBytes > 65536 {
		return ""
	}
	buf := make([]uint16, (cbBytes+1)/2+1)
	ok, _, _ = procWcsGetDefaultColorProfile.Call(
		uintptr(scope),
		uintptr(unsafe.Pointer(devPtr)),
		wcsCPTICC,
		uintptr(subtype),
		0,
		uintptr(cbBytes),
		uintptr(unsafe.Pointer(&buf[0])),
	)
	if ok == 0 {
		return ""
	}
	name := strings.TrimSpace(syscall.UTF16ToString(buf))
	if name == "" {
		return ""
	}
	if !filepath.IsAbs(name) {
		if colorDir := windowsColorDirectory(); colorDir != "" {
			name = filepath.Join(colorDir, name)
		}
	}
	return name
}

// readMonitorWCSICCForDevice queries Windows Color System (WCS) via mscms.dll, preferring
// per-user display calibration profiles when enabled for the target monitor.
func readMonitorWCSICCForDevice(devName string) []byte {
	devKey := monitorWCSDeviceKey(devName)
	if devKey == "" {
		return nil
	}
	usePerUser := false
	if procWcsGetUsePerUserProfiles.Find() == nil {
		if devPtr, err := syscall.UTF16PtrFromString(devKey); err == nil {
			var flag int32
			ok, _, _ := procWcsGetUsePerUserProfiles.Call(
				uintptr(unsafe.Pointer(devPtr)),
				wcsClassMonitor,
				uintptr(unsafe.Pointer(&flag)),
			)
			if ok != 0 && flag != 0 {
				usePerUser = true
			}
		}
	}

	scopes := []uint32{wcsScopeSystemWide}
	if usePerUser {
		scopes = []uint32{wcsScopeCurrentUser, wcsScopeSystemWide}
	}
	subtypes := []uint32{wcsCPSTNone, wcsCPSTStandardDisplayColorMode}
	for _, scope := range scopes {
		for _, subtype := range subtypes {
			if p := queryWCSDefaultProfilePath(devKey, scope, subtype); p != "" {
				if raw := readICCProfileFileCached(p); len(raw) > 0 {
					return raw
				}
			}
		}
	}
	return nil
}

func readMonitorGDIICCForDevice(devName string) []byte {
	var hdc uintptr
	if procCreateDCW.Find() == nil {
		driver, _ := syscall.UTF16PtrFromString("DISPLAY")
		if devName != "" {
			if devPtr, err := syscall.UTF16PtrFromString(devName); err == nil {
				hdc, _, _ = procCreateDCW.Call(
					uintptr(unsafe.Pointer(driver)),
					uintptr(unsafe.Pointer(devPtr)),
					0,
					0,
				)
			}
		}
		if hdc == 0 {
			hdc, _, _ = procCreateDCW.Call(uintptr(unsafe.Pointer(driver)), 0, 0, 0)
		}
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
	return readICCProfileFileCached(profPath)
}

type dispWndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type dispWinMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      [2]int32
}

var (
	dispWatchClassOnce sync.Once
	dispWatchClassName *uint16
	dispWatchClassOK   bool
	dispWatchMu        sync.Mutex
	dispWatchHandlers  = make(map[uintptr]func())
	dispWatchWndProc   uintptr
)

func displayWatcherWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmDisplayChange:
		dispWatchMu.Lock()
		cb := dispWatchHandlers[hwnd]
		dispWatchMu.Unlock()
		if cb != nil {
			go cb()
		}
		return 0
	case wmDispClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDispDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func ensureDisplayWatcherClass() bool {
	dispWatchClassOnce.Do(func() {
		if procRegisterClassExW.Find() != nil ||
			procCreateWindowExW.Find() != nil ||
			procDestroyWindow.Find() != nil ||
			procDefWindowProcW.Find() != nil ||
			procGetMessageW.Find() != nil ||
			procDispatchMessageW.Find() != nil ||
			procPostMessageW.Find() != nil ||
			procPostQuitMessage.Find() != nil {
			return
		}
		cls, err := syscall.UTF16PtrFromString("aicsiyDisplayChangeWatcher")
		if err != nil {
			return
		}
		hInst, _, _ := procGetModuleHandleWICC.Call(0)
		dispWatchWndProc = syscall.NewCallback(displayWatcherWndProc)
		wc := dispWndClassExW{
			cbSize:        uint32(unsafe.Sizeof(dispWndClassExW{})),
			lpfnWndProc:   dispWatchWndProc,
			hInstance:     hInst,
			lpszClassName: cls,
		}
		atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		if atom != 0 {
			dispWatchClassName = cls
			dispWatchClassOK = true
		}
	})
	return dispWatchClassOK
}

// WatchDisplayChanges listens for OS display topology changes (WM_DISPLAYCHANGE) on a
// hidden top-level helper window without touching or subclassing the main UI HWND.
// The returned stop function terminates the listener cleanly and is safe to call multiple times.
func WatchDisplayChanges(onChange func()) func() {
	if onChange == nil || !ensureDisplayWatcherClass() {
		return func() {}
	}
	ready := make(chan uintptr, 1)
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)

		hInst, _, _ := procGetModuleHandleWICC.Call(0)
		hwnd, _, _ := procCreateWindowExW.Call(
			0,
			uintptr(unsafe.Pointer(dispWatchClassName)),
			0,
			wsDispPopup,
			0, 0, 0, 0,
			0, // top-level (not HWND_MESSAGE) so broadcast WM_DISPLAYCHANGE is delivered
			0,
			hInst,
			0,
		)
		if hwnd == 0 {
			ready <- 0
			return
		}
		dispWatchMu.Lock()
		dispWatchHandlers[hwnd] = onChange
		dispWatchMu.Unlock()
		ready <- hwnd

		var m dispWinMsg
		for {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
		dispWatchMu.Lock()
		delete(dispWatchHandlers, hwnd)
		dispWatchMu.Unlock()
	}()

	hwnd := <-ready
	if hwnd == 0 {
		return func() {}
	}

	var stopOnce sync.Once
	return func() {
		stopOnce.Do(func() {
			dispWatchMu.Lock()
			delete(dispWatchHandlers, hwnd)
			dispWatchMu.Unlock()
			procPostMessageW.Call(hwnd, wmDispClose, 0, 0)
			select {
			case <-done:
			case <-time.After(500 * time.Millisecond):
			}
		})
	}
}
