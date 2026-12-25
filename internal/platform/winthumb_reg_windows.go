//go:build windows

package platform

import (
	"aicsiy/internal/wincom"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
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

	kernel32ThumbReg           = wincom.DLL("kernel32.dll")
	procRegEnumKeyExW          = modAdvapi32.NewProc("RegEnumKeyExW")
	procRegQueryInfoKey        = modAdvapi32.NewProc("RegQueryInfoKeyW")
	procCLSIDFromString        = ole32Shell.NewProc("CLSIDFromString")
	procGetSystemDirectoryW    = kernel32ThumbReg.NewProc("GetSystemDirectoryW")
	procLocalFree              = kernel32ThumbReg.NewProc("LocalFree")
	procConvertStringSidToSidW = modAdvapi32.NewProc("ConvertStringSidToSidW")
	procGetNamedSecurityInfoW  = modAdvapi32.NewProc("GetNamedSecurityInfoW")
	procSetEntriesInAclW       = modAdvapi32.NewProc("SetEntriesInAclW")
	procSetNamedSecurityInfoW  = modAdvapi32.NewProc("SetNamedSecurityInfoW")
)

const (
	clsctxInprocServer      = 1
	seFileObject            = 1
	daclSecurityInformation = 4
	genericReadAccess       = 0x80000000
	genericExecuteAccess    = 0x20000000
	grantAccess             = 1
	trusteeIsSID            = 0
	trusteeIsWellKnownGroup = 5
	allAppPackagesSID       = "S-1-15-2-1"
)

var iidIWICBitmapDecoder = [16]byte{
	0xe7, 0xe9, 0xdd, 0x9e,
	0xee, 0x8d,
	0xea, 0x47,
	0x99, 0xdf, 0xe6, 0xfa, 0xf2, 0xed, 0x44, 0xbf,
}

type trusteeW struct {
	multipleTrustee          uintptr
	multipleTrusteeOperation uint32
	trusteeForm              uint32
	trusteeType              uint32
	_                        uint32
	ptstrName                uintptr
}

type explicitAccessW struct {
	grfAccessPermissions uint32
	grfAccessMode        uint32
	grfInheritance       uint32
	_                    uint32
	trustee              trusteeW
}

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

// IsShellThumbRegistered reports whether HKCU or HKLM (/ALLUSERS) registers our CLSID pointing at
// the active aicsiy-thumb.dll beside the executable and at least one core/optional extension points to ShellThumbCLSID.
func IsShellThumbRegistered() bool {
	want := ShellThumbDLLPath()
	return isShellThumbRegisteredAtRoot(hkeyCurrentUser, `Software\Classes`, want) ||
		isShellThumbRegisteredAtRoot(hkeyLocalMachine, `Software\Classes`, want)
}

func isShellThumbRegisteredAt(classesBase, wantDLL string) bool {
	return isShellThumbRegisteredAtRoot(hkeyCurrentUser, classesBase, wantDLL)
}

func isShellThumbRegisteredAtRoot(root uintptr, classesBase, wantDLL string) bool {
	srvKey := classesBase + `\CLSID\` + ShellThumbCLSID + `\InprocServer32`
	dllPath, ok := regQueryString(root, srvKey, "")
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
		if val, ok := regQueryString(root, exKey, ""); ok && strings.EqualFold(strings.TrimSpace(val), ShellThumbCLSID) {
			return true
		}
	}
	for _, ext := range ShellThumbOptionalExts {
		exKey := classesBase + `\` + ext + `\ShellEx\` + ShellThumbHandlerIID
		if val, ok := regQueryString(root, exKey, ""); ok && strings.EqualFold(strings.TrimSpace(val), ShellThumbCLSID) {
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

func regKeyExists(root uintptr, subKey string) bool {
	subPtr, err := syscall.UTF16PtrFromString(subKey)
	if err != nil {
		return false
	}
	var hKey uintptr
	if r0, _, _ := procRegOpenKeyExW.Call(root, uintptr(unsafe.Pointer(subPtr)), 0, keyRead, uintptr(unsafe.Pointer(&hKey))); r0 != 0 {
		return false
	}
	procRegCloseKey.Call(hKey)
	return true
}

func systemDirectory() string {
	var buf [260]uint16
	n, _, _ := procGetSystemDirectoryW.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || int(n) >= len(buf) {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

func isCOMCLSIDLiveAt(root uintptr, classesPrefix, clsid string, checkPackagedCom bool) bool {
	clsid = strings.TrimSpace(clsid)
	if clsid == "" {
		return false
	}
	srvKey := `CLSID\` + clsid + `\InprocServer32`
	if classesPrefix != "" {
		srvKey = classesPrefix + `\` + srvKey
	}
	if dllPath, ok := regQueryString(root, srvKey, ""); ok {
		dllPath = strings.Trim(strings.TrimSpace(dllPath), `"`)
		if dllPath != "" {
			if fi, err := os.Stat(dllPath); err == nil && !fi.IsDir() {
				return true
			}
			if !filepath.IsAbs(dllPath) && !strings.ContainsAny(dllPath, `\/`) {
				if sysDir := systemDirectory(); sysDir != "" {
					if fi, err := os.Stat(filepath.Join(sysDir, dllPath)); err == nil && !fi.IsDir() {
						return true
					}
				}
			}
		}
	}
	if checkPackagedCom {
		if regKeyExists(hkeyLocalMachine, `SOFTWARE\Classes\PackagedCom\ClassIndex\`+clsid) ||
			regKeyExists(hkeyCurrentUser, `SOFTWARE\Classes\PackagedCom\ClassIndex\`+clsid) {
			return true
		}
	}
	return false
}

func isRegisteredCOMCLSIDLive(clsid string) bool {
	return isCOMCLSIDLiveAt(hkeyClassesRoot, "", clsid, true)
}

func canInstantiateWICDecoder(clsidStr string) bool {
	clsidStr = strings.TrimSpace(clsidStr)
	if clsidStr == "" {
		return false
	}
	if procCLSIDFromString.Find() != nil || procCoInitializeExShell.Find() != nil || procCoCreateInstanceWP.Find() != nil {
		return false
	}
	resCh := make(chan bool, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		clsidPtr, err := syscall.UTF16PtrFromString(clsidStr)
		if err != nil {
			resCh <- false
			return
		}
		var clsid [16]byte
		if hr, _, _ := procCLSIDFromString.Call(uintptr(unsafe.Pointer(clsidPtr)), uintptr(unsafe.Pointer(&clsid[0]))); wincom.Failed(hr) {
			resCh <- false
			return
		}

		hr, _, _ := procCoInitializeExShell.Call(0, coinitApartmentThreaded|coinitDisableOLE1DDE)
		needUninit := hr == 0 || hr == 1
		if !needUninit && uint32(hr) != rpcEChangedMode && wincom.Failed(hr) {
			resCh <- false
			return
		}
		if needUninit && procCoUninitializeShell.Find() == nil {
			defer procCoUninitializeShell.Call()
		}

		var obj uintptr
		hr, _, _ = procCoCreateInstanceWP.Call(
			uintptr(unsafe.Pointer(&clsid[0])),
			0,
			clsctxInprocServer,
			uintptr(unsafe.Pointer(&iidIWICBitmapDecoder[0])),
			uintptr(unsafe.Pointer(&obj)),
		)
		if !wincom.Failed(hr) && obj != 0 {
			wincom.Release(obj)
			resCh <- true
			return
		}
		resCh <- false
	}()
	return <-resCh
}

func isLiveThirdPartyJXLHandler(key string) bool {
	val, ok := regQueryString(hkeyClassesRoot, key, "")
	if !ok {
		return false
	}
	val = strings.TrimSpace(val)
	if val == "" || strings.EqualFold(val, ShellThumbCLSID) || strings.EqualFold(val, photoThumbProviderID) {
		return false
	}
	return isRegisteredCOMCLSIDLive(val)
}

// hasSystemJXLHandler reports whether Windows or a third-party package provides a live
// Explorer thumbnail handler or an actually instantiable WIC decoder for .jxl files.
func hasSystemJXLHandler() bool {
	if isLiveThirdPartyJXLHandler(`.jxl\ShellEx\` + ShellThumbHandlerIID) {
		return true
	}
	if isLiveThirdPartyJXLHandler(`SystemFileAssociations\.jxl\ShellEx\` + ShellThumbHandlerIID) {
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
				if canInstantiateWICDecoder(strings.TrimSpace(clsid)) {
					return true
				}
				break
			}
		}
	}
	return false
}

func ensureExtPerceivedTypeImageAt(classesBase, ext string) {
	ensureExtPerceivedTypeImageAtRoot(hkeyCurrentUser, classesBase, ext)
}

func ensureExtPerceivedTypeImageAtRoot(root uintptr, classesBase, ext string) {
	key := classesBase + `\` + ext
	if val, ok := regQueryString(root, key, "PerceivedType"); ok && strings.TrimSpace(val) != "" {
		return
	}
	if classesBase == `Software\Classes` {
		other := hkeyLocalMachine
		if root == hkeyLocalMachine {
			other = hkeyCurrentUser
		}
		if val, ok := regQueryString(other, `Software\Classes\`+ext, "PerceivedType"); ok && strings.TrimSpace(val) != "" {
			return
		}
	}
	_ = regSetString(root, key, "PerceivedType", "image")
}

func grantAppContainerReadExec(filePath string) error {
	if filePath == "" {
		return fmt.Errorf("empty file path")
	}
	sidStrPtr, err := syscall.UTF16PtrFromString(allAppPackagesSID)
	if err != nil {
		return err
	}
	var sid uintptr
	if r0, _, callErr := procConvertStringSidToSidW.Call(uintptr(unsafe.Pointer(sidStrPtr)), uintptr(unsafe.Pointer(&sid))); r0 == 0 {
		return callErr
	}
	defer procLocalFree.Call(sid)

	filePtr, err := syscall.UTF16PtrFromString(filePath)
	if err != nil {
		return err
	}
	var oldDACL, sd uintptr
	r1, _, _ := procGetNamedSecurityInfoW.Call(
		uintptr(unsafe.Pointer(filePtr)),
		seFileObject,
		daclSecurityInformation,
		0, 0,
		uintptr(unsafe.Pointer(&oldDACL)),
		0,
		uintptr(unsafe.Pointer(&sd)),
	)
	if r1 != 0 {
		return syscall.Errno(r1)
	}
	if sd != 0 {
		defer procLocalFree.Call(sd)
	}

	ea := explicitAccessW{
		grfAccessPermissions: genericReadAccess | genericExecuteAccess,
		grfAccessMode:        grantAccess,
		grfInheritance:       0,
		trustee: trusteeW{
			trusteeForm: trusteeIsSID,
			trusteeType: trusteeIsWellKnownGroup,
			ptstrName:   sid,
		},
	}
	var newDACL uintptr
	r2, _, _ := procSetEntriesInAclW.Call(
		1,
		uintptr(unsafe.Pointer(&ea)),
		oldDACL,
		uintptr(unsafe.Pointer(&newDACL)),
	)
	if r2 != 0 {
		return syscall.Errno(r2)
	}
	if newDACL != 0 {
		defer procLocalFree.Call(newDACL)
	}

	r3, _, _ := procSetNamedSecurityInfoW.Call(
		uintptr(unsafe.Pointer(filePtr)),
		seFileObject,
		daclSecurityInformation,
		0, 0,
		newDACL,
		0,
	)
	if r3 != 0 {
		return syscall.Errno(r3)
	}
	return nil
}

// RegisterShellThumb safely registers aicsiy-thumb.dll per-extension under HKCU (never attached
// to aicsiy.ImageFile ProgID and never clobbering live third-party/system handlers).
// Process isolation via dllhost.exe is preserved (no DisableProcessIsolation value).
func RegisterShellThumb() error {
	return RegisterShellThumbForScope("user")
}

// RegisterShellThumbForScope registers aicsiy-thumb.dll under HKCU ("user") or HKLM ("machine",
// used by Inno Setup /ALLUSERS installs so .jxl and AppContainer ACLs apply system-wide).
func RegisterShellThumbForScope(scope string) error {
	dllPath := ShellThumbDLLPath()
	if dllPath == "" {
		return fmt.Errorf("aicsiy-thumb.dll not found next to executable")
	}
	_ = grantAppContainerReadExec(dllPath)
	root := hkeyCurrentUser
	if strings.EqualFold(strings.TrimSpace(scope), "machine") {
		root = hkeyLocalMachine
	}
	err := registerShellThumbAtRoot(root, `Software\Classes`, dllPath, func(ext string) bool {
		return existingExternalThumbHandlerFor(hkeyClassesRoot, "", ext, strings.EqualFold(ext, ".jxl"))
	}, hasSystemJXLHandler)
	if err == nil {
		notifyShellAssocChanged()
	}
	return err
}

func existingExternalThumbHandler(root uintptr, classesPrefix, ext string) bool {
	return existingExternalThumbHandlerFor(root, classesPrefix, ext, false)
}

func existingExternalThumbHandlerFor(root uintptr, classesPrefix, ext string, ignorePhotoProvider bool) bool {
	key := ext + `\ShellEx\` + ShellThumbHandlerIID
	if classesPrefix != "" {
		key = classesPrefix + `\` + key
	}
	val, ok := regQueryString(root, key, "")
	if !ok {
		return false
	}
	val = strings.TrimSpace(val)
	if val == "" || strings.EqualFold(val, ShellThumbCLSID) {
		return false
	}
	if ignorePhotoProvider && strings.EqualFold(val, photoThumbProviderID) {
		return false
	}
	return isCOMCLSIDLiveAt(root, classesPrefix, val, root == hkeyClassesRoot && classesPrefix == "")
}

func registerShellThumbAt(classesBase, dllPath string, hasExternal func(ext string) bool, hasSystemJXL func() bool) error {
	return registerShellThumbAtRoot(hkeyCurrentUser, classesBase, dllPath, hasExternal, hasSystemJXL)
}

func registerShellThumbAtRoot(root uintptr, classesBase, dllPath string, hasExternal func(ext string) bool, hasSystemJXL func() bool) error {
	clsidKey := classesBase + `\CLSID\` + ShellThumbCLSID
	if err := regSetString(root, clsidKey, "", "aicsiy Explorer Thumbnail Provider"); err != nil {
		return err
	}
	srvKey := clsidKey + `\InprocServer32`
	if err := regSetString(root, srvKey, "", dllPath); err != nil {
		return err
	}
	if err := regSetString(root, srvKey, "ThreadingModel", "Apartment"); err != nil {
		return err
	}
	for _, ext := range ShellThumbCoreExts {
		if hasExternal != nil && hasExternal(ext) {
			continue
		}
		exKey := classesBase + `\` + ext + `\ShellEx\` + ShellThumbHandlerIID
		if err := regSetString(root, exKey, "", ShellThumbCLSID); err != nil {
			return err
		}
		ensureExtPerceivedTypeImageAtRoot(root, classesBase, ext)
	}
	for _, ext := range ShellThumbOptionalExts {
		if hasExternal != nil && hasExternal(ext) {
			continue
		}
		if ext == ".jxl" && hasSystemJXL != nil && hasSystemJXL() {
			continue
		}
		exKey := classesBase + `\` + ext + `\ShellEx\` + ShellThumbHandlerIID
		if err := regSetString(root, exKey, "", ShellThumbCLSID); err != nil {
			return err
		}
		ensureExtPerceivedTypeImageAtRoot(root, classesBase, ext)
	}
	return nil
}

// UnregisterShellThumb removes Explorer thumbnail entries owned by ShellThumbCLSID across HKCU
// and, if registered machine-wide (/ALLUSERS), HKLM as well (reporting permission error if non-elevated).
func UnregisterShellThumb() error {
	return UnregisterShellThumbForScope("auto")
}

// UnregisterShellThumbForScope removes ShellThumbCLSID entries from "user" (HKCU), "machine" (HKLM),
// or "auto" (HKCU plus HKLM if currently registered there).
func UnregisterShellThumbForScope(scope string) error {
	s := strings.ToLower(strings.TrimSpace(scope))
	var firstErr error
	switch s {
	case "user":
		firstErr = unregisterShellThumbAtRoot(hkeyCurrentUser, `Software\Classes`)
	case "machine":
		firstErr = unregisterShellThumbAtRoot(hkeyLocalMachine, `Software\Classes`)
	default:
		firstErr = unregisterShellThumbAtRoot(hkeyCurrentUser, `Software\Classes`)
		if isShellThumbRegisteredAtRoot(hkeyLocalMachine, `Software\Classes`, "") {
			if mErr := unregisterShellThumbAtRoot(hkeyLocalMachine, `Software\Classes`); mErr != nil && firstErr == nil {
				firstErr = mErr
			}
		}
	}
	notifyShellAssocChanged()
	return firstErr
}

func unregisterShellThumbAt(classesBase string) error {
	return unregisterShellThumbAtRoot(hkeyCurrentUser, classesBase)
}

func unregisterShellThumbAtRoot(root uintptr, classesBase string) error {
	var firstErr error
	recordErr := func(r uintptr) {
		if r != 0 && r != errorFileNotFound && firstErr == nil {
			firstErr = syscall.Errno(r)
		}
	}
	allExts := append(append([]string(nil), ShellThumbCoreExts...), ShellThumbOptionalExts...)
	for _, ext := range allExts {
		exKey := classesBase + `\` + ext + `\ShellEx\` + ShellThumbHandlerIID
		val, ok := regQueryString(root, exKey, "")
		if ok && strings.EqualFold(strings.TrimSpace(val), ShellThumbCLSID) {
			if p, err := syscall.UTF16PtrFromString(exKey); err == nil {
				r, _, _ := modAdvapi32.NewProc("RegDeleteKeyW").Call(root, uintptr(unsafe.Pointer(p)))
				recordErr(r)
			}
			shellExKey := classesBase + `\` + ext + `\ShellEx`
			if regKeyIsEmpty(root, shellExKey) {
				regDeleteEmptySubKey(root, shellExKey)
			}
			// Never delete classesBase+"\\"+ext if it has any sibling values (e.g. PerceivedType/Default) or subkeys.
			extKey := classesBase + `\` + ext
			if regKeyIsEmpty(root, extKey) {
				regDeleteEmptySubKey(root, extKey)
			}
		}
	}
	clsidKey := classesBase + `\CLSID\` + ShellThumbCLSID
	if p, err := syscall.UTF16PtrFromString(clsidKey); err == nil {
		r, _, _ := procRegDeleteTreeW.Call(root, uintptr(unsafe.Pointer(p)))
		recordErr(r)
	}
	clsidRoot := classesBase + `\CLSID`
	if regKeyIsEmpty(root, clsidRoot) {
		regDeleteEmptySubKey(root, clsidRoot)
	}
	if firstErr == syscall.Errno(errorAccessDenied) && root == hkeyLocalMachine {
		return fmt.Errorf("machine-wide (/ALLUSERS) Explorer thumbnail handler requires administrator privileges to unregister: %w", firstErr)
	}
	return firstErr
}
