//go:build windows

package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

const (
	// ShellThumbCLSID identifies aicsiy's pure-Rust Explorer IThumbnailProvider COM server.
	ShellThumbCLSID = "{7C4A9D21-6E3B-4A8F-9B12-A1C517000001}"
	// ShellThumbHandlerIID is the Windows Shell IThumbnailProvider handler interface GUID.
	ShellThumbHandlerIID = "{E357FCCD-A995-4576-B01F-234630154E96}"

	wicDecodersCLSIDKey = `CLSID\{7ED96837-96F0-4812-B211-F13C24117ED3}\Instance`
)

var (
	// ShellThumbCoreExts are the 7 formats Windows 11 lacks native Explorer thumbnail handlers for.
	ShellThumbCoreExts = []string{".psd", ".exr", ".dds", ".tga", ".qoi", ".kra", ".svg"}
	// ShellThumbOptionalExts are registered only when no OS or third-party WIC/Shell handler exists.
	ShellThumbOptionalExts = []string{".jxl"}

	procRegEnumKeyExW   = modAdvapi32.NewProc("RegEnumKeyExW")
	procRegQueryInfoKey = modAdvapi32.NewProc("RegQueryInfoKeyW")
)

// ShellThumbDLLPath returns the full path to aicsiy-thumb.dll beside the running executable, or "".
func ShellThumbDLLPath() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return ""
	}
	cand := filepath.Join(filepath.Dir(exe), "aicsiy-thumb.dll")
	if fi, serr := os.Stat(cand); serr == nil && !fi.IsDir() {
		return cand
	}
	return ""
}

// IsShellThumbAvailable reports whether the companion Explorer thumbnail DLL is installed beside the app.
func IsShellThumbAvailable() bool {
	return ShellThumbDLLPath() != ""
}

// IsShellThumbRegistered reports whether HKCU registers our CLSID pointing at the active
// aicsiy-thumb.dll beside the executable and at least one core/optional extension points to ShellThumbCLSID.
func IsShellThumbRegistered() bool {
	return isShellThumbRegisteredAt(`Software\Classes`, ShellThumbDLLPath())
}

func isShellThumbRegisteredAt(classesBase, wantDLL string) bool {
	srvKey := classesBase + `\CLSID\` + ShellThumbCLSID + `\InprocServer32`
	dllPath, ok := regQueryString(hkeyCurrentUser, srvKey, "")
	if !ok || strings.TrimSpace(dllPath) == "" {
		return false
	}
	dllPath = strings.TrimSpace(dllPath)
	if fi, err := os.Stat(dllPath); err != nil || fi.IsDir() {
		return false
	}
	if wantDLL != "" && !strings.EqualFold(filepath.Clean(dllPath), filepath.Clean(wantDLL)) {
		return false
	}
	for _, ext := range ShellThumbCoreExts {
		exKey := classesBase + `\` + ext + `\ShellEx\` + ShellThumbHandlerIID
		if val, ok := regQueryString(hkeyCurrentUser, exKey, ""); ok && strings.EqualFold(strings.TrimSpace(val), ShellThumbCLSID) {
			return true
		}
	}
	for _, ext := range ShellThumbOptionalExts {
		exKey := classesBase + `\` + ext + `\ShellEx\` + ShellThumbHandlerIID
		if val, ok := regQueryString(hkeyCurrentUser, exKey, ""); ok && strings.EqualFold(strings.TrimSpace(val), ShellThumbCLSID) {
			return true
		}
	}
	return false
}

func regKeyIsEmpty(root uintptr, subKey string) bool {
	subPtr, err := syscall.UTF16PtrFromString(subKey)
	if err != nil {
		return false
	}
	var hKey uintptr
	if r0, _, _ := procRegOpenKeyExW.Call(root, uintptr(unsafe.Pointer(subPtr)), 0, keyRead, uintptr(unsafe.Pointer(&hKey))); r0 != 0 {
		return false
	}
	defer procRegCloseKey.Call(hKey)
	var subKeys, values uint32
	r1, _, _ := procRegQueryInfoKey.Call(
		hKey,
		0, 0, 0,
		uintptr(unsafe.Pointer(&subKeys)),
		0, 0,
		uintptr(unsafe.Pointer(&values)),
		0, 0, 0, 0,
	)
	return r1 == 0 && subKeys == 0 && values == 0
}

// hasSystemJXLHandler reports whether Windows or a third-party package already provides
// native Explorer thumbnailing or a WIC decoder for .jxl files.
func hasSystemJXLHandler() bool {
	if val, ok := regQueryString(hkeyClassesRoot, `.jxl\ShellEx\`+ShellThumbHandlerIID, ""); ok && strings.TrimSpace(val) != "" && !strings.EqualFold(strings.TrimSpace(val), ShellThumbCLSID) {
		return true
	}
	if val, ok := regQueryString(hkeyClassesRoot, `SystemFileAssociations\.jxl\ShellEx\`+ShellThumbHandlerIID, ""); ok && strings.TrimSpace(val) != "" && !strings.EqualFold(strings.TrimSpace(val), ShellThumbCLSID) {
		return true
	}
	return hasWICDecoderForExt(".jxl")
}

func hasWICDecoderForExt(ext string) bool {
	extLower := strings.ToLower(ext)
	subPtr, err := syscall.UTF16PtrFromString(wicDecodersCLSIDKey)
	if err != nil {
		return false
	}
	var hKey uintptr
	if r0, _, _ := procRegOpenKeyExW.Call(hkeyClassesRoot, uintptr(unsafe.Pointer(subPtr)), 0, keyRead, uintptr(unsafe.Pointer(&hKey))); r0 != 0 {
		return false
	}
	defer procRegCloseKey.Call(hKey)

	var nameBuf [256]uint16
	for idx := uint32(0); ; idx++ {
		nameLen := uint32(len(nameBuf))
		r0, _, _ := procRegEnumKeyExW.Call(
			hKey,
			uintptr(idx),
			uintptr(unsafe.Pointer(&nameBuf[0])),
			uintptr(unsafe.Pointer(&nameLen)),
			0, 0, 0, 0,
		)
		if r0 != 0 {
			break
		}
		instanceKey := wicDecodersCLSIDKey + `\` + syscall.UTF16ToString(nameBuf[:nameLen])
		clsid, ok := regQueryString(hkeyClassesRoot, instanceKey, "CLSID")
		if !ok || strings.TrimSpace(clsid) == "" {
			continue
		}
		exts, ok := regQueryString(hkeyClassesRoot, `CLSID\`+strings.TrimSpace(clsid), "FileExtensions")
		if !ok {
			continue
		}
		for _, tok := range strings.Split(strings.ToLower(exts), ",") {
			if strings.TrimSpace(tok) == extLower {
				return true
			}
		}
	}
	return false
}

// RegisterShellThumb safely registers aicsiy-thumb.dll per-extension under HKCU (never attached
// to aicsiy.ImageFile ProgID and never clobbering existing third-party/system handlers).
// Process isolation via dllhost.exe is preserved (no DisableProcessIsolation value).
func RegisterShellThumb() error {
	dllPath := ShellThumbDLLPath()
	if dllPath == "" {
		return fmt.Errorf("aicsiy-thumb.dll not found next to executable")
	}
	err := registerShellThumbAt(`Software\Classes`, dllPath, func(ext string) bool {
		return existingExternalThumbHandler(hkeyClassesRoot, "", ext)
	}, hasSystemJXLHandler)
	if err == nil {
		notifyShellAssocChanged()
	}
	return err
}

func existingExternalThumbHandler(root uintptr, classesPrefix, ext string) bool {
	key := ext + `\ShellEx\` + ShellThumbHandlerIID
	if classesPrefix != "" {
		key = classesPrefix + `\` + key
	}
	val, ok := regQueryString(root, key, "")
	if !ok {
		return false
	}
	val = strings.TrimSpace(val)
	return val != "" && !strings.EqualFold(val, ShellThumbCLSID)
}

func registerShellThumbAt(classesBase, dllPath string, hasExternal func(ext string) bool, hasSystemJXL func() bool) error {
	clsidKey := classesBase + `\CLSID\` + ShellThumbCLSID
	if err := regSetString(hkeyCurrentUser, clsidKey, "", "aicsiy Explorer Thumbnail Provider"); err != nil {
		return err
	}
	srvKey := clsidKey + `\InprocServer32`
	if err := regSetString(hkeyCurrentUser, srvKey, "", dllPath); err != nil {
		return err
	}
	if err := regSetString(hkeyCurrentUser, srvKey, "ThreadingModel", "Apartment"); err != nil {
		return err
	}
	for _, ext := range ShellThumbCoreExts {
		if hasExternal != nil && hasExternal(ext) {
			continue
		}
		exKey := classesBase + `\` + ext + `\ShellEx\` + ShellThumbHandlerIID
		if err := regSetString(hkeyCurrentUser, exKey, "", ShellThumbCLSID); err != nil {
			return err
		}
	}
	for _, ext := range ShellThumbOptionalExts {
		if hasExternal != nil && hasExternal(ext) {
			continue
		}
		if ext == ".jxl" && hasSystemJXL != nil && hasSystemJXL() {
			continue
		}
		exKey := classesBase + `\` + ext + `\ShellEx\` + ShellThumbHandlerIID
		if err := regSetString(hkeyCurrentUser, exKey, "", ShellThumbCLSID); err != nil {
			return err
		}
	}
	return nil
}

// UnregisterShellThumb removes only Explorer thumbnail entries owned by ShellThumbCLSID.
func UnregisterShellThumb() error {
	err := unregisterShellThumbAt(`Software\Classes`)
	if err == nil {
		notifyShellAssocChanged()
	}
	return err
}

func unregisterShellThumbAt(classesBase string) error {
	allExts := append(append([]string(nil), ShellThumbCoreExts...), ShellThumbOptionalExts...)
	for _, ext := range allExts {
		exKey := classesBase + `\` + ext + `\ShellEx\` + ShellThumbHandlerIID
		val, ok := regQueryString(hkeyCurrentUser, exKey, "")
		if ok && strings.EqualFold(strings.TrimSpace(val), ShellThumbCLSID) {
			regDeleteEmptySubKey(hkeyCurrentUser, exKey)
			shellExKey := classesBase + `\` + ext + `\ShellEx`
			if regKeyIsEmpty(hkeyCurrentUser, shellExKey) {
				regDeleteEmptySubKey(hkeyCurrentUser, shellExKey)
			}
			// Never delete classesBase+"\\"+ext if it has any sibling values (e.g. PerceivedType/Default) or subkeys.
			extKey := classesBase + `\` + ext
			if regKeyIsEmpty(hkeyCurrentUser, extKey) {
				regDeleteEmptySubKey(hkeyCurrentUser, extKey)
			}
		}
	}
	clsidKey := classesBase + `\CLSID\` + ShellThumbCLSID
	if p, err := syscall.UTF16PtrFromString(clsidKey); err == nil {
		procRegDeleteTreeW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(p)))
	}
	clsidRoot := classesBase + `\CLSID`
	if regKeyIsEmpty(hkeyCurrentUser, clsidRoot) {
		regDeleteEmptySubKey(hkeyCurrentUser, clsidRoot)
	}
	return nil
}
