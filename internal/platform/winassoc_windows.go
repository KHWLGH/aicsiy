//go:build windows

package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

const (
	hkeyCurrentUser = uintptr(0x80000001)
	keyRead         = 0x20019
	keyAllAccess    = 0xF003F
	regSz           = 1
	regNone         = 0
	shcneAssocChg   = 0x08000000
	shcnfIdList     = 0x0000
)

var (
	modAdvapi32           = syscall.NewLazyDLL("advapi32.dll")
	modShell32            = syscall.NewLazyDLL("shell32.dll")
	procRegCreateKeyExW   = modAdvapi32.NewProc("RegCreateKeyExW")
	procRegOpenKeyExW     = modAdvapi32.NewProc("RegOpenKeyExW")
	procRegSetValueExW    = modAdvapi32.NewProc("RegSetValueExW")
	procRegDeleteValueW   = modAdvapi32.NewProc("RegDeleteValueW")
	procRegDeleteTreeW    = modAdvapi32.NewProc("RegDeleteTreeW")
	procRegCloseKey       = modAdvapi32.NewProc("RegCloseKey")
	procSHChangeNotify    = modShell32.NewProc("SHChangeNotify")
	supportedImageExtsWin = []string{
		".png", ".jpg", ".jpeg", ".webp", ".bmp", ".tif", ".tiff", ".gif", ".apng", ".svg",
		".avif", ".heic", ".heif", ".jxl",
		".exr", ".dds", ".tga", ".ico", ".qoi", ".kra", ".jxr",
		".cr2", ".cr3", ".nef", ".arw", ".dng", ".raf", ".orf", ".rw2", ".pef",
	}
)

const progID = "aicsiy.ImageFile"

func regSetString(root uintptr, subKey, valueName, data string) error {
	subPtr, err := syscall.UTF16PtrFromString(subKey)
	if err != nil {
		return err
	}
	var hKey uintptr
	var disp uint32
	r0, _, _ := procRegCreateKeyExW.Call(
		root,
		uintptr(unsafe.Pointer(subPtr)),
		0,
		0,
		0,
		keyAllAccess,
		0,
		uintptr(unsafe.Pointer(&hKey)),
		uintptr(unsafe.Pointer(&disp)),
	)
	if r0 != 0 {
		return syscall.Errno(r0)
	}
	defer procRegCloseKey.Call(hKey)

	var namePtr *uint16
	if valueName != "" {
		namePtr, err = syscall.UTF16PtrFromString(valueName)
		if err != nil {
			return err
		}
	}
	utf16Val, err := syscall.UTF16FromString(data)
	if err != nil {
		return err
	}
	r1, _, _ := procRegSetValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(namePtr)),
		0,
		regSz,
		uintptr(unsafe.Pointer(&utf16Val[0])),
		uintptr(len(utf16Val)*2),
	)
	if r1 != 0 {
		return syscall.Errno(r1)
	}
	return nil
}

func regSetEmptyNone(root uintptr, subKey, valueName string) error {
	subPtr, err := syscall.UTF16PtrFromString(subKey)
	if err != nil {
		return err
	}
	var hKey uintptr
	var disp uint32
	r0, _, _ := procRegCreateKeyExW.Call(
		root,
		uintptr(unsafe.Pointer(subPtr)),
		0, 0, 0,
		keyAllAccess,
		0,
		uintptr(unsafe.Pointer(&hKey)),
		uintptr(unsafe.Pointer(&disp)),
	)
	if r0 != 0 {
		return syscall.Errno(r0)
	}
	defer procRegCloseKey.Call(hKey)

	namePtr, err := syscall.UTF16PtrFromString(valueName)
	if err != nil {
		return err
	}
	r1, _, _ := procRegSetValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(namePtr)),
		0,
		regNone,
		0,
		0,
	)
	if r1 != 0 {
		return syscall.Errno(r1)
	}
	return nil
}

func notifyShellAssocChanged() {
	procSHChangeNotify.Call(shcneAssocChg, shcnfIdList, 0, 0)
}

// IsFileAssociated reports whether aicsiy is registered in HKCU\Software\Classes for Windows "Open With".
func IsFileAssociated() bool {
	subPtr, err := syscall.UTF16PtrFromString(`Software\Classes\` + progID + `\shell\open\command`)
	if err != nil {
		return false
	}
	var hKey uintptr
	r0, _, _ := procRegOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(subPtr)),
		0,
		keyRead,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r0 != 0 {
		return false
	}
	procRegCloseKey.Call(hKey)
	return true
}

// RegisterFileAssociations registers the current executable in HKCU\Software\Classes (user-scope, zero admin UAC)
// so Windows 11 "Open With (打开方式)" and Explorer context menus recognize aicsiy across all 28 image formats.
func RegisterFileAssociations() error {
	exePath, err := os.Executable()
	if err != nil {
		return err
	}
	exePath, err = filepath.Abs(exePath)
	if err != nil {
		return err
	}
	cmd := fmt.Sprintf(`"%s" "%%1"`, exePath)
	ico := fmt.Sprintf(`"%s",0`, exePath)

	// 1. Register ProgID
	if err := regSetString(hkeyCurrentUser, `Software\Classes\`+progID, "", "aicsiy Image"); err != nil {
		return err
	}
	if err := regSetString(hkeyCurrentUser, `Software\Classes\`+progID, "FriendlyTypeName", "aicsiy Image"); err != nil {
		return err
	}
	if err := regSetString(hkeyCurrentUser, `Software\Classes\`+progID+`\DefaultIcon`, "", ico); err != nil {
		return err
	}
	if err := regSetString(hkeyCurrentUser, `Software\Classes\`+progID+`\shell\open`, "FriendlyAppName", "aicsiy"); err != nil {
		return err
	}
	if err := regSetString(hkeyCurrentUser, `Software\Classes\`+progID+`\shell\open\command`, "", cmd); err != nil {
		return err
	}

	// 2. Register Applications\aicsiy.exe entry
	appKey := `Software\Classes\Applications\aicsiy.exe`
	_ = regSetString(hkeyCurrentUser, appKey, "FriendlyAppName", "aicsiy — All I Can See Is You")
	_ = regSetString(hkeyCurrentUser, appKey+`\DefaultIcon`, "", ico)
	_ = regSetString(hkeyCurrentUser, appKey+`\shell\open\command`, "", cmd)

	// 3. Add to SupportedTypes & per-extension OpenWithProgids
	for _, ext := range supportedImageExtsWin {
		_ = regSetString(hkeyCurrentUser, appKey+`\SupportedTypes`, ext, "")
		_ = regSetEmptyNone(hkeyCurrentUser, `Software\Classes\`+ext+`\OpenWithProgids`, progID)
	}

	notifyShellAssocChanged()
	return nil
}

// UnregisterFileAssociations cleanly removes aicsiy's HKCU "Open With" registration.
func UnregisterFileAssociations() error {
	valPtr, _ := syscall.UTF16PtrFromString(progID)
	for _, ext := range supportedImageExtsWin {
		subPtr, err := syscall.UTF16PtrFromString(`Software\Classes\` + ext + `\OpenWithProgids`)
		if err != nil {
			continue
		}
		var hKey uintptr
		if r0, _, _ := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(subPtr)), 0, keyAllAccess, uintptr(unsafe.Pointer(&hKey))); r0 == 0 {
			procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(valPtr)))
			procRegCloseKey.Call(hKey)
		}
	}

	for _, key := range []string{
		`Software\Classes\` + progID,
		`Software\Classes\Applications\aicsiy.exe`,
	} {
		if kPtr, err := syscall.UTF16PtrFromString(key); err == nil {
			procRegDeleteTreeW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(kPtr)))
		}
	}
	notifyShellAssocChanged()
	return nil
}
