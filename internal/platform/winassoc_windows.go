//go:build windows

package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"aicsiy/internal/wincom"
)

const (
	hkeyCurrentUser   = uintptr(0x80000001)
	hkeyLocalMachine  = uintptr(0x80000002)
	keyWow6464Key     = 0x0100
	keyRead           = 0x20019 | keyWow6464Key
	keySetValue       = 0x0002 | keyWow6464Key
	errorFileNotFound = 2
	errorAccessDenied = 5
	errorMoreData     = 234
	regSz             = 1
	regExpandSz       = 2
	regNone           = 0
	shcneAssocChg     = 0x08000000
	shcnfIdList       = 0x0000
)

var (
	modAdvapi32                  = wincom.DLL("advapi32.dll")
	modShell32                   = wincom.DLL("shell32.dll")
	procExpandEnvironmentStrings = wincom.DLL("kernel32.dll").NewProc("ExpandEnvironmentStringsW")
	procRegCreateKeyExW          = modAdvapi32.NewProc("RegCreateKeyExW")
	procRegOpenKeyExW            = modAdvapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueExW         = modAdvapi32.NewProc("RegQueryValueExW")
	procRegSetValueExW           = modAdvapi32.NewProc("RegSetValueExW")
	procRegDeleteValueW          = modAdvapi32.NewProc("RegDeleteValueW")
	procRegDeleteTreeW           = modAdvapi32.NewProc("RegDeleteTreeW")
	procRegCloseKey              = modAdvapi32.NewProc("RegCloseKey")
	procSHChangeNotify           = modShell32.NewProc("SHChangeNotify")
	supportedImageExtsWin        = []string{
		".png", ".jpg", ".jpeg", ".jpe", ".jfif", ".webp", ".bmp", ".dib", ".tif", ".tiff", ".gif", ".apng", ".svg",
		".avif", ".heic", ".heif", ".jxl",
		".exr", ".psd", ".dds", ".tga", ".ico", ".cur", ".qoi", ".kra", ".jxr", ".wdp", ".hdp",
		".cr2", ".cr3", ".nef", ".arw", ".dng", ".raf", ".orf", ".rw2", ".pef",
	}
	// Comic book archive formats registered in OpenWithProgids so users can open CBZ/CBR/CB7 from Explorer "Open With".
	supportedComicArchiveExtsWin = []string{".cbz", ".cbr", ".cb7"}
)

// SupportedImageExtensionsWindows returns a copy of the 37 image extensions registered on Windows.
func SupportedImageExtensionsWindows() []string {
	out := make([]string, len(supportedImageExtsWin))
	copy(out, supportedImageExtsWin)
	return out
}

const (
	progID                = "aicsiy.ImageFile"
	legacyProgID          = "aicsiy.Image" // Cleaned up during register/unregister to eliminate historical installer ProgID splits
	capKeyPath            = `Software\aicsiy\Capabilities`
	regAppsKey            = `Software\RegisteredApplications`
	regAppValKey          = "aicsiy"
	shellThumbExKey       = `ShellEx\{E357FCCD-A995-4576-B01F-234630154E96}`
	photoThumbProviderID  = "{C7657C4A-9F68-40fa-A4DF-96BC08EB3551}"
)

var builtinPhotoThumbExts = []string{".apng", ".dib"}

func regDeleteEmptySubKey(root uintptr, subKey string) {
	if p, err := syscall.UTF16PtrFromString(subKey); err == nil {
		// RegDeleteKeyW only deletes empty keys, so non-empty sibling ShellEx keys stay untouched.
		modAdvapi32.NewProc("RegDeleteKeyW").Call(root, uintptr(unsafe.Pointer(p)))
	}
}

func registerBuiltinPhotoThumbIfMissing(ext string) {
	exKey := `Software\Classes\` + ext + `\` + shellThumbExKey
	ensureExtPerceivedTypeImageAt(`Software\Classes`, ext)
	if val, ok := regQueryString(hkeyCurrentUser, exKey, ""); ok {
		val = strings.TrimSpace(val)
		if val != "" && (strings.EqualFold(val, photoThumbProviderID) || isRegisteredCOMCLSIDLive(val)) {
			return
		}
	}
	if val, ok := regQueryString(hkeyLocalMachine, exKey, ""); ok {
		val = strings.TrimSpace(val)
		if val != "" && isRegisteredCOMCLSIDLive(val) {
			return
		}
	}
	_ = regSetString(hkeyCurrentUser, exKey, "", photoThumbProviderID)
}

func unregisterBuiltinPhotoThumb(ext string) {
	exKey := `Software\Classes\` + ext + `\` + shellThumbExKey
	val, ok := regQueryString(hkeyCurrentUser, exKey, "")
	if !ok || !strings.EqualFold(strings.TrimSpace(val), photoThumbProviderID) {
		return
	}
	regDeleteEmptySubKey(hkeyCurrentUser, exKey)
	regDeleteEmptySubKey(hkeyCurrentUser, `Software\Classes\`+ext+`\ShellEx`)
}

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
		keySetValue,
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

func regQueryString(root uintptr, subKey, valueName string) (string, bool) {
	subPtr, err := syscall.UTF16PtrFromString(subKey)
	if err != nil {
		return "", false
	}
	var hKey uintptr
	r0, _, _ := procRegOpenKeyExW.Call(
		root,
		uintptr(unsafe.Pointer(subPtr)),
		0,
		keyRead,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r0 != 0 {
		return "", false
	}
	defer procRegCloseKey.Call(hKey)

	var namePtr *uint16
	if valueName != "" {
		namePtr, err = syscall.UTF16PtrFromString(valueName)
		if err != nil {
			return "", false
		}
	}
	var typ uint32
	var buf [1024]uint16
	cb := uint32(len(buf) * 2)
	r1, _, _ := procRegQueryValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(namePtr)),
		0,
		uintptr(unsafe.Pointer(&typ)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&cb)),
	)
	var data []uint16
	if r1 == errorMoreData && cb >= 2 && cb <= 1<<20 {
		big := make([]uint16, (cb+1)/2)
		cb2 := uint32(len(big) * 2)
		r1, _, _ = procRegQueryValueExW.Call(
			hKey,
			uintptr(unsafe.Pointer(namePtr)),
			0,
			uintptr(unsafe.Pointer(&typ)),
			uintptr(unsafe.Pointer(&big[0])),
			uintptr(unsafe.Pointer(&cb2)),
		)
		if r1 == 0 {
			cb = cb2
			data = big
		}
	} else if r1 == 0 {
		data = buf[:]
	}
	if r1 != 0 || (typ != regSz && typ != regExpandSz) || cb < 2 {
		return "", false
	}
	val := syscall.UTF16ToString(data[:cb/2])
	if typ == regExpandSz && strings.ContainsRune(val, '%') {
		if expanded, ok := expandEnvString(val); ok {
			return expanded, true
		}
	}
	return val, true
}

func expandEnvString(s string) (string, bool) {
	inPtr, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		return s, false
	}
	var out [1024]uint16
	n, _, _ := procExpandEnvironmentStrings.Call(
		uintptr(unsafe.Pointer(inPtr)),
		uintptr(unsafe.Pointer(&out[0])),
		uintptr(len(out)),
	)
	if n == 0 {
		return s, false
	}
	if int(n) > len(out) {
		big := make([]uint16, n)
		n2, _, _ := procExpandEnvironmentStrings.Call(
			uintptr(unsafe.Pointer(inPtr)),
			uintptr(unsafe.Pointer(&big[0])),
			uintptr(len(big)),
		)
		if n2 == 0 || int(n2) > len(big) {
			return s, false
		}
		return syscall.UTF16ToString(big[:n2]), true
	}
	return syscall.UTF16ToString(out[:n]), true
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
		keySetValue,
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

func isFileAssociatedInRoot(root uintptr, wantCmd string) bool {
	cmdVal, ok := regQueryString(root, `Software\Classes\`+progID+`\shell\open\command`, "")
	if !ok || cmdVal == "" {
		return false
	}
	if _, hasCap := regQueryString(root, regAppsKey, regAppValKey); !hasCap {
		return false
	}
	if wantCmd == "" {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(cmdVal), wantCmd)
}

// IsFileAssociated reports whether aicsiy is registered in HKCU or HKLM (/ALLUSERS) for both
// "Open With" and Windows Default Apps, pointing to the current executable path.
func IsFileAssociated() bool {
	wantCmd := ""
	if exePath, err := os.Executable(); err == nil {
		if abs, err := filepath.Abs(exePath); err == nil {
			wantCmd = fmt.Sprintf(`"%s" "%%1"`, abs)
		}
	}
	return isFileAssociatedInRoot(hkeyCurrentUser, wantCmd) || isFileAssociatedInRoot(hkeyLocalMachine, wantCmd)
}

// RegisterFileAssociations registers the current executable in HKCU (zero admin UAC) for:
//  1. ProgID + Applications\<exe> ("Open With")
//  2. RegisteredApplications + Capabilities\FileAssociations (Windows 10/11 Settings -> Default Apps)
//  3. Per-extension OpenWithProgids across all 30+ supported image & RAW formats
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
	// Preserve Windows native / Store WIC thumbnails when aicsiy is chosen as default viewer.
	_ = regSetString(hkeyCurrentUser, `Software\Classes\`+progID, "PerceivedType", "image")
	if err := regSetString(hkeyCurrentUser, `Software\Classes\`+progID+`\DefaultIcon`, "", ico); err != nil {
		return err
	}
	if err := regSetString(hkeyCurrentUser, `Software\Classes\`+progID+`\shell\open`, "FriendlyAppName", "aicsiy"); err != nil {
		return err
	}
	if err := regSetString(hkeyCurrentUser, `Software\Classes\`+progID+`\shell\open\command`, "", cmd); err != nil {
		return err
	}
	printCmd := fmt.Sprintf(`"%s" --print "%%1"`, exePath)
	printToCmd := fmt.Sprintf(`"%s" --print-to "%%1" "%%2"`, exePath)
	_ = regSetString(hkeyCurrentUser, `Software\Classes\`+progID+`\shell\print\command`, "", printCmd)
	_ = regSetString(hkeyCurrentUser, `Software\Classes\`+progID+`\shell\printto\command`, "", printToCmd)

	// 2. Register Applications\<exeName> entry
	exeName := filepath.Base(exePath)
	if exeName == "" || exeName == "." || exeName == string(filepath.Separator) {
		exeName = "aicsiy.exe"
	}
	appKey := `Software\Classes\Applications\` + exeName
	if err := regSetString(hkeyCurrentUser, appKey, "FriendlyAppName", "aicsiy — All I Can See Is You"); err != nil {
		return err
	}
	if err := regSetString(hkeyCurrentUser, appKey+`\DefaultIcon`, "", ico); err != nil {
		return err
	}
	if err := regSetString(hkeyCurrentUser, appKey+`\shell\open\command`, "", cmd); err != nil {
		return err
	}
	_ = regSetString(hkeyCurrentUser, appKey+`\shell\print\command`, "", printCmd)

	// 3. Register Windows Default Apps Capabilities & RegisteredApplications (HKCU, zero UAC!)
	if err := regSetString(hkeyCurrentUser, capKeyPath, "ApplicationName", "aicsiy"); err != nil {
		return err
	}
	if err := regSetString(hkeyCurrentUser, capKeyPath, "ApplicationDescription", "Pure-Go Native GPU Darkroom Image Viewer & 120Hz Quick-Edit Studio"); err != nil {
		return err
	}
	if err := regSetString(hkeyCurrentUser, capKeyPath, "ApplicationIcon", ico); err != nil {
		return err
	}
	if err := regSetString(hkeyCurrentUser, regAppsKey, regAppValKey, capKeyPath); err != nil {
		return err
	}

	// 4. Add to SupportedTypes, Capabilities\FileAssociations, & per-extension OpenWithProgids
	for _, ext := range supportedImageExtsWin {
		if err := regSetString(hkeyCurrentUser, appKey+`\SupportedTypes`, ext, ""); err != nil {
			return err
		}
		if err := regSetString(hkeyCurrentUser, capKeyPath+`\FileAssociations`, ext, progID); err != nil {
			return err
		}
		if err := regSetEmptyNone(hkeyCurrentUser, `Software\Classes\`+ext+`\OpenWithProgids`, progID); err != nil {
			return err
		}
	}
	// Register comic archive formats (.cbz/.cbr/.cb7) in OpenWithProgids so Explorer "Open With" lists aicsiy.
	for _, ext := range supportedComicArchiveExtsWin {
		_ = regSetEmptyNone(hkeyCurrentUser, `Software\Classes\`+ext+`\OpenWithProgids`, progID)
	}

	// Enable Windows built-in PhotoThumbnailProvider for .apng (first frame) and .dib when unset.
	for _, ext := range builtinPhotoThumbExts {
		registerBuiltinPhotoThumbIfMissing(ext)
	}

	// Best-effort cleanup of legacy installer ProgID so Windows Default Apps sees a single unified ProgID.
	if kPtr, err := syscall.UTF16PtrFromString(`Software\Classes\` + legacyProgID); err == nil {
		procRegDeleteTreeW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(kPtr)))
	}

	notifyShellAssocChanged()
	return nil
}

// UnregisterFileAssociations cleanly removes aicsiy's "Open With" and Default Apps registration.
// Handles both HKCU per-user registrations and HKLM (/ALLUSERS) machine-wide registrations cleanly
// (returning an explicit permission error if HKLM removal requires elevation).
func UnregisterFileAssociations() error {
	wantCmd := ""
	if exePath, err := os.Executable(); err == nil {
		if abs, err := filepath.Abs(exePath); err == nil {
			wantCmd = fmt.Sprintf(`"%s" "%%1"`, abs)
		}
	}
	hasHKLM := isFileAssociatedInRoot(hkeyLocalMachine, wantCmd)
	errUser := unregisterFileAssociationsInRoot(hkeyCurrentUser)
	var errMachine error
	if hasHKLM {
		errMachine = unregisterFileAssociationsInRoot(hkeyLocalMachine)
	}
	notifyShellAssocChanged()
	if errMachine != nil {
		if errMachine == syscall.Errno(errorAccessDenied) {
			return fmt.Errorf("machine-wide (/ALLUSERS) file associations require administrator privileges to remove: %w", errMachine)
		}
		return errMachine
	}
	return errUser
}

func unregisterFileAssociationsInRoot(root uintptr) error {
	var firstErr error
	recordErr := func(r uintptr) {
		if r != 0 && r != errorFileNotFound && firstErr == nil {
			firstErr = syscall.Errno(r)
		}
	}

	valPtr, _ := syscall.UTF16PtrFromString(progID)
	legacyValPtr, _ := syscall.UTF16PtrFromString(legacyProgID)
	allOpenWith := append(append([]string(nil), supportedImageExtsWin...), supportedComicArchiveExtsWin...)
	for _, ext := range allOpenWith {
		openWithKey := `Software\Classes\` + ext + `\OpenWithProgids`
		subPtr, err := syscall.UTF16PtrFromString(openWithKey)
		if err != nil {
			continue
		}
		var hKey uintptr
		r0, _, _ := procRegOpenKeyExW.Call(root, uintptr(unsafe.Pointer(subPtr)), 0, keySetValue, uintptr(unsafe.Pointer(&hKey)))
		if r0 == 0 {
			r1, _, _ := procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(valPtr)))
			recordErr(r1)
			if legacyValPtr != nil {
				procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(legacyValPtr)))
			}
			procRegCloseKey.Call(hKey)
			if regKeyIsEmpty(root, openWithKey) {
				regDeleteEmptySubKey(root, openWithKey)
			}
		} else {
			recordErr(r0)
		}
	}

	if root == hkeyCurrentUser {
		for _, ext := range builtinPhotoThumbExts {
			unregisterBuiltinPhotoThumb(ext)
		}
	}

	// Remove RegisteredApplications\aicsiy value
	if regAppsPtr, err := syscall.UTF16PtrFromString(regAppsKey); err == nil {
		var hKey uintptr
		if r0, _, _ := procRegOpenKeyExW.Call(root, uintptr(unsafe.Pointer(regAppsPtr)), 0, keySetValue, uintptr(unsafe.Pointer(&hKey))); r0 == 0 {
			if namePtr, err := syscall.UTF16PtrFromString(regAppValKey); err == nil {
				r1, _, _ := procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(namePtr)))
				recordErr(r1)
			}
			procRegCloseKey.Call(hKey)
		} else {
			recordErr(r0)
		}
	}

	keys := []string{
		`Software\Classes\` + progID,
		`Software\Classes\` + legacyProgID,
		`Software\aicsiy`,
	}
	if exePath, err := os.Executable(); err == nil {
		if exeName := filepath.Base(exePath); exeName != "" && exeName != "." && exeName != "aicsiy.exe" {
			keys = append(keys, `Software\Classes\Applications\`+exeName)
		}
	}
	keys = append(keys, `Software\Classes\Applications\aicsiy.exe`)

	for _, key := range keys {
		if kPtr, err := syscall.UTF16PtrFromString(key); err == nil {
			r2, _, _ := procRegDeleteTreeW.Call(root, uintptr(unsafe.Pointer(kPtr)))
			recordErr(r2)
		}
	}
	return firstErr
}
