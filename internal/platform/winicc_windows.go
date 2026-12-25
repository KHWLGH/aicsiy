//go:build windows

package platform

import (
	"os"
	"syscall"
	"unsafe"

	"aicsiy/internal/wincom"
)

var (
	user32ICC                       = wincom.DLL("user32.dll")
	gdi32ICC                        = wincom.DLL("gdi32.dll")
	procMonitorFromWin              = user32ICC.NewProc("MonitorFromWindow")
	procGetMonitorInfo              = user32ICC.NewProc("GetMonitorInfoW")
	procGetDisplayConfigBufSizes    = user32ICC.NewProc("GetDisplayConfigBufferSizes")
	procQueryDisplayConfig          = user32ICC.NewProc("QueryDisplayConfig")
	procDisplayConfigGetDeviceInfo  = user32ICC.NewProc("DisplayConfigGetDeviceInfo")
	procCreateDCW                   = gdi32ICC.NewProc("CreateDCW")
	procDeleteDC                    = gdi32ICC.NewProc("DeleteDC")
	procGetICMProfileW              = gdi32ICC.NewProc("GetICMProfileW")
)

type monitorInfoExW struct {
	cbSize    uint32
	rcMonitor [4]int32
	rcWork    [4]int32
	dwFlags   uint32
	szDevice  [32]uint16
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

// MonitorDisplayColorInfo fetches the monitor's GDI ICC profile (nil when Windows HDR/ACM is active),
// HDR SDR-content white level in nits, and device name in a single QueryDisplayConfig round-trip.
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
		icc = readMonitorGDIICCForDevice(devName)
	}
	return icc, sdrWhiteNits, devName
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
	raw, err := os.ReadFile(profPath)
	if err != nil || len(raw) < 132 {
		return nil
	}
	return raw
}
