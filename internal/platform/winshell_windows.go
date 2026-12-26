//go:build windows

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"aicsiy/internal/wincom"
)

var (
	user32Shell                    = wincom.DLL("user32.dll")
	kernel32Shell                  = wincom.DLL("kernel32.dll")
	shell32Shell                   = wincom.DLL("shell32.dll")
	ole32Shell                     = wincom.DLL("ole32.dll")
	winspoolShell                  = wincom.DLL("winspool.drv")
	procOpenClipboard              = user32Shell.NewProc("OpenClipboard")
	procCloseClipboard             = user32Shell.NewProc("CloseClipboard")
	procEmptyClipboard             = user32Shell.NewProc("EmptyClipboard")
	procSetClipboardData           = user32Shell.NewProc("SetClipboardData")
	procRegisterClipboardFormatW   = user32Shell.NewProc("RegisterClipboardFormatW")
	procSystemParametersInfoW      = user32Shell.NewProc("SystemParametersInfoW")
	procAllowSetForegroundWin      = user32Shell.NewProc("AllowSetForegroundWindow")
	procGlobalAlloc                = kernel32Shell.NewProc("GlobalAlloc")
	procGlobalLock                 = kernel32Shell.NewProc("GlobalLock")
	procGlobalUnlock               = kernel32Shell.NewProc("GlobalUnlock")
	procGlobalFree                 = kernel32Shell.NewProc("GlobalFree")
	procRtlMoveMemory              = kernel32Shell.NewProc("RtlMoveMemory")
	procShellExecuteW              = shell32Shell.NewProc("ShellExecuteW")
	procShellExecuteExW            = shell32Shell.NewProc("ShellExecuteExW")
	procSHOpenWithDialog           = shell32Shell.NewProc("SHOpenWithDialog")
	procCoInitializeExShell        = ole32Shell.NewProc("CoInitializeEx")
	procCoUninitializeShell        = ole32Shell.NewProc("CoUninitialize")
	procGetDefaultPrinterW         = winspoolShell.NewProc("GetDefaultPrinterW")
)

type dropFilesHeader struct {
	pFiles uint32
	ptX    int32
	ptY    int32
	fNC    int32
	fWide  int32
}

// CopyFilesToClipboard places file paths on the Windows clipboard as CF_HDROP along with
// Preferred DropEffect (DROPEFFECT_COPY) so users can paste image files directly into
// Explorer, WeChat, Discord, Slack, or browsers.
func CopyFilesToClipboard(paths []string) error {
	return CopyFilesToClipboardWithOwner(0, paths)
}

// CopyFilesToClipboardWithOwner places file paths on the Windows clipboard associated with hwnd.
func CopyFilesToClipboardWithOwner(hwnd uintptr, paths []string) error {
	if len(paths) == 0 {
		return fmt.Errorf("no files to copy")
	}
	var utf16Payload []uint16
	for _, p := range paths {
		if p == "" {
			continue
		}
		shellPath := toShellCompatiblePath(p)
		u, err := syscall.UTF16FromString(shellPath)
		if err != nil {
			return err
		}
		utf16Payload = append(utf16Payload, u...)
	}
	if len(utf16Payload) == 0 {
		return fmt.Errorf("no valid file paths")
	}
	// Double null-terminator required by CF_HDROP.
	utf16Payload = append(utf16Payload, 0)

	hdrSize := unsafe.Sizeof(dropFilesHeader{})
	totalBytes := hdrSize + uintptr(len(utf16Payload))*2

	const gmemMoveableZeroInit = 0x0042
	hMem, _, err := procGlobalAlloc.Call(gmemMoveableZeroInit, totalBytes)
	if hMem == 0 {
		return fmt.Errorf("GlobalAlloc failed: %w", err)
	}
	ptr, _, err := procGlobalLock.Call(hMem)
	if ptr == 0 {
		procGlobalFree.Call(hMem)
		return fmt.Errorf("GlobalLock failed: %w", err)
	}
	hdr := dropFilesHeader{
		pFiles: uint32(hdrSize),
		fWide:  1,
	}
	_, _, _ = procRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&hdr)), hdrSize)
	_, _, _ = procRtlMoveMemory.Call(ptr+hdrSize, uintptr(unsafe.Pointer(&utf16Payload[0])), uintptr(len(utf16Payload))*2)
	procGlobalUnlock.Call(hMem)

	// Prepare Preferred DropEffect (DROPEFFECT_COPY = 1) so Shell/Electron targets know this is a Copy.
	var hEffect uintptr
	var dropEffectFmt uintptr
	if procRegisterClipboardFormatW.Find() == nil {
		if fmtPtr, ferr := syscall.UTF16PtrFromString("Preferred DropEffect"); ferr == nil {
			dropEffectFmt, _, _ = procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(fmtPtr)))
		}
	}
	if dropEffectFmt != 0 {
		hEffect, _, _ = procGlobalAlloc.Call(gmemMoveableZeroInit, 4)
		if hEffect != 0 {
			if ePtr, _, _ := procGlobalLock.Call(hEffect); ePtr != 0 {
				dropEffectCopy := uint32(1)
				_, _, _ = procRtlMoveMemory.Call(ePtr, uintptr(unsafe.Pointer(&dropEffectCopy)), 4)
				procGlobalUnlock.Call(hEffect)
			} else {
				procGlobalFree.Call(hEffect)
				hEffect = 0
			}
		}
	}

	var openOK uintptr
	var openErr error
	retryBackoffs := [...]time.Duration{
		2 * time.Millisecond,
		4 * time.Millisecond,
		8 * time.Millisecond,
		12 * time.Millisecond,
	}
	for attempt := 0; attempt <= len(retryBackoffs); attempt++ {
		openOK, _, openErr = procOpenClipboard.Call(hwnd)
		if openOK != 0 {
			break
		}
		if attempt < len(retryBackoffs) {
			time.Sleep(retryBackoffs[attempt])
		}
	}
	if openOK == 0 {
		procGlobalFree.Call(hMem)
		if hEffect != 0 {
			procGlobalFree.Call(hEffect)
		}
		return fmt.Errorf("OpenClipboard failed: %w", openErr)
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()

	const cfHDrop = 15
	r, _, err := procSetClipboardData.Call(cfHDrop, hMem)
	if r == 0 {
		procGlobalFree.Call(hMem)
		if hEffect != 0 {
			procGlobalFree.Call(hEffect)
		}
		return fmt.Errorf("SetClipboardData failed: %w", err)
	}
	if hEffect != 0 && dropEffectFmt != 0 {
		if r2, _, _ := procSetClipboardData.Call(dropEffectFmt, hEffect); r2 == 0 {
			procGlobalFree.Call(hEffect)
		}
	}
	// Ownership of hMem (and hEffect on success) transfers to Windows.
	return nil
}

// SetDesktopWallpaper sets imagePath (JPEG/PNG/BMP) as the Windows desktop wallpaper immediately.
func SetDesktopWallpaper(imagePath string) error {
	abs, err := filepath.Abs(imagePath)
	if err != nil {
		return err
	}
	uPtr, err := syscall.UTF16PtrFromString(toShellCompatiblePath(abs))
	if err != nil {
		return err
	}
	const (
		spiSetDeskWallpaper = 0x0014
		spifUpdateIniFile   = 0x01
		spifSendChange      = 0x02
	)
	r, _, callErr := procSystemParametersInfoW.Call(
		spiSetDeskWallpaper,
		0,
		uintptr(unsafe.Pointer(uPtr)),
		spifUpdateIniFile|spifSendChange,
	)
	if r == 0 {
		return fmt.Errorf("SystemParametersInfoW failed: %w", callErr)
	}
	return nil
}

type shellExecuteInfoW struct {
	cbSize         uint32
	fMask          uint32
	hwnd           uintptr
	lpVerb         *uint16
	lpFile         *uint16
	lpParameters   *uint16
	lpDirectory    *uint16
	nShow          int32
	hInstApp       uintptr
	lpIDList       uintptr
	lpClass        *uint16
	hkeyClass      uintptr
	dwHotKey       uint32
	hIconOrMonitor uintptr
	hProcess       uintptr
}

const (
	hkeyClassesRoot         = uintptr(0x80000000)
	seeMaskClassName        = 0x00000001
	seeMaskNoAsync          = 0x00000100
	seeMaskFlagNoUI         = 0x00000400
	coinitApartmentThreaded = 0x2
	coinitDisableOLE1DDE    = 0x4
)

// hasSystemImagePrintHandler reports whether Windows' built-in Photo Printing Wizard
// DropTarget handler is registered under HKCR\SystemFileAssociations\image\shell\print\DropTarget.
func hasSystemImagePrintHandler() bool {
	if procShellExecuteExW.Find() != nil {
		return false
	}
	clsid, ok := regQueryString(hkeyClassesRoot, `SystemFileAssociations\image\shell\print\DropTarget`, "Clsid")
	return ok && strings.TrimSpace(clsid) != ""
}

// execSystemImagePrintWizard invokes Windows' built-in Photo Printing Wizard directly via
// SEE_MASK_CLASSNAME ("SystemFileAssociations\image"), completely bypassing file extension
// UserChoice / ProgID lookup so aicsiy being the default app for .jpg/.png can NEVER recurse!
func execSystemImagePrintWizard(abs string) error {
	return execSystemImagePrintWizardMode(abs, true)
}

func execSystemImagePrintWizardMode(abs string, waitComplete bool) error {
	if procShellExecuteExW.Find() != nil {
		return fmt.Errorf("ShellExecuteExW unavailable")
	}
	verb, err := syscall.UTF16PtrFromString("print")
	if err != nil {
		return err
	}
	file, err := syscall.UTF16PtrFromString(toShellCompatiblePath(abs))
	if err != nil {
		return err
	}
	className, err := syscall.UTF16PtrFromString(`SystemFileAssociations\image`)
	if err != nil {
		return err
	}

	errCh := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		comInited := false
		if procCoInitializeExShell.Find() == nil {
			hr, _, _ := procCoInitializeExShell.Call(0, coinitApartmentThreaded|coinitDisableOLE1DDE)
			// S_OK (0) or S_FALSE (1) require matching CoUninitialize on this STA thread.
			if hr == 0 || hr == 1 {
				comInited = true
			} else if uint32(hr) == rpcEChangedMode {
				errCh <- fmt.Errorf("COM STA unavailable for print wizard (RPC_E_CHANGED_MODE)")
				return
			}
		}
		if comInited && procCoUninitializeShell.Find() == nil {
			defer procCoUninitializeShell.Call()
		}

		sei := shellExecuteInfoW{
			cbSize:  uint32(unsafe.Sizeof(shellExecuteInfoW{})),
			fMask:   seeMaskClassName | seeMaskNoAsync | seeMaskFlagNoUI,
			lpVerb:  verb,
			lpFile:  file,
			lpClass: className,
			nShow:   1, // SW_SHOWNORMAL
		}
		ok, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
		if ok == 0 {
			if callErr != nil && callErr != syscall.Errno(0) {
				errCh <- fmt.Errorf("ShellExecuteExW print wizard failed: %w", callErr)
			} else {
				errCh <- fmt.Errorf("ShellExecuteExW print wizard failed (hInst=%d)", sei.hInstApp)
			}
			return
		}
		errCh <- nil
	}()
	if waitComplete {
		return <-errCh
	}
	// Capture immediate COM/ShellExecuteExW launch errors synchronously (typically <50ms)
	// while not blocking GUI feedback while the user interacts with the Photo Printing Wizard.
	select {
	case err := <-errCh:
		return err
	case <-time.After(300 * time.Millisecond):
		return nil
	}
}

func runShimgvwPrintToPrinter(abs, printer string, wait bool) error {
	printer = strings.TrimSpace(printer)
	if printer == "" {
		printer = defaultWindowsPrinter()
	}
	if printer == "" {
		return fmt.Errorf("no Windows print handler or default printer available")
	}
	cmd := exec.Command("rundll32.exe", "shimgvw.dll,ImageView_PrintTo", toShellCompatiblePath(abs), printer)
	if wait {
		return cmd.Run()
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func runShimgvwPrintTo(abs string, wait bool) error {
	return runShimgvwPrintToPrinter(abs, "", wait)
}

// PrintImageFile invokes Windows' native Photo Printing Wizard directly without recursing through
// the file extension's shell "print" verb (preventing infinite self-invocation when aicsiy is default).
// Synchronously captures launch failures (falling back to shimgvw PrintTo and surfacing errors)
// without blocking the caller while the print dialog remains open.
func PrintImageFile(imagePath string) error {
	if strings.TrimSpace(imagePath) == "" {
		return fmt.Errorf("empty image path")
	}
	abs, err := filepath.Abs(imagePath)
	if err != nil {
		return err
	}
	if _, err := os.Stat(abs); err != nil {
		return err
	}
	if hasSystemImagePrintHandler() {
		if err := execSystemImagePrintWizardMode(abs, false); err == nil {
			return nil
		}
	}
	return runShimgvwPrintTo(abs, false)
}

// PrintImageFileWait invokes Windows' native Photo Printing Wizard synchronously until the wizard
// finishes or closes. Intended for short-lived CLI --print processes so exiting main() does not
// tear down the in-process photowiz.dll COM DropTarget dialog prematurely.
func PrintImageFileWait(imagePath string) error {
	if strings.TrimSpace(imagePath) == "" {
		return fmt.Errorf("empty image path")
	}
	abs, err := filepath.Abs(imagePath)
	if err != nil {
		return err
	}
	if _, err := os.Stat(abs); err != nil {
		return err
	}
	if hasSystemImagePrintHandler() {
		if err := execSystemImagePrintWizard(abs); err == nil {
			return nil
		}
	}
	return runShimgvwPrintTo(abs, true)
}

// PrintImageFileToPrinterWait sends imagePath directly to printerName via shimgvw ImageView_PrintTo
// and waits for completion (used by CLI --print-to after color-managed sRGB PNG conversion).
func PrintImageFileToPrinterWait(imagePath, printerName string) error {
	if strings.TrimSpace(imagePath) == "" {
		return fmt.Errorf("empty image path")
	}
	abs, err := filepath.Abs(imagePath)
	if err != nil {
		return err
	}
	if _, err := os.Stat(abs); err != nil {
		return err
	}
	return runShimgvwPrintToPrinter(abs, printerName, true)
}

func defaultWindowsPrinter() string {
	if procGetDefaultPrinterW.Find() != nil {
		return ""
	}
	var buf [512]uint16
	sz := uint32(len(buf))
	ok, _, _ := procGetDefaultPrinterW.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&sz)))
	if ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:])
}

type openAsInfo struct {
	pcszFile  *uint16
	pcszClass *uint16
	oaifFlags uint32
}

// ShowOpenWithDialog opens the native Windows "Open With" application picker for imagePath.
func ShowOpenWithDialog(hwnd uintptr, imagePath string) error {
	abs, err := filepath.Abs(imagePath)
	if err != nil {
		return err
	}
	shellPath := toShellCompatiblePath(abs)
	filePtr, err := syscall.UTF16PtrFromString(shellPath)
	if err != nil {
		return err
	}
	if procSHOpenWithDialog.Find() == nil {
		const (
			oaifAllowRegistration = 0x00000001
			oaifExec              = 0x00000004
		)
		info := openAsInfo{
			pcszFile:  filePtr,
			oaifFlags: oaifAllowRegistration | oaifExec,
		}
		hr, _, _ := procSHOpenWithDialog.Call(hwnd, uintptr(unsafe.Pointer(&info)))
		// S_OK (0) or HRESULT_FROM_WIN32(ERROR_CANCELLED) (0x800704C7) are both clean outcomes.
		if hr == 0 || uint32(hr) == 0x800704C7 {
			return nil
		}
	}
	cmd := exec.Command("rundll32.exe", "shell32.dll,OpenAs_RunDLL", shellPath)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// defaultAppsSettingsURI chooses the Win11 22H2+ app-specific Default Apps deep link when aicsiy
// is registered in HKCU or HKLM, falling back to generic ms-settings:defaultapps on Win10.
func defaultAppsSettingsURI(build uint32, hasUserReg, hasMachineReg bool) string {
	if build >= 22621 {
		if hasUserReg {
			return "ms-settings:defaultapps?registeredAppUser=" + regAppValKey
		}
		if hasMachineReg {
			return "ms-settings:defaultapps?registeredAppMachine=" + regAppValKey
		}
	}
	return "ms-settings:defaultapps"
}

// OpenDefaultAppsSettings opens Windows Settings -> Apps -> Default apps, jumping directly to
// aicsiy's registered page on Windows 11 22H2+ so users do not need to search manually.
func OpenDefaultAppsSettings() error {
	verb, _ := syscall.UTF16PtrFromString("open")
	_, hasUser := regQueryString(hkeyCurrentUser, regAppsKey, regAppValKey)
	_, hasMachine := regQueryString(hkeyLocalMachine, regAppsKey, regAppValKey)
	target := defaultAppsSettingsURI(windowsBuildNumber(), hasUser, hasMachine)
	if uri, err := syscall.UTF16PtrFromString(target); err == nil {
		r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(uri)), 0, 0, 1)
		if r > 32 {
			return nil
		}
	}
	if target != "ms-settings:defaultapps" {
		uri, _ := syscall.UTF16PtrFromString("ms-settings:defaultapps")
		r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(uri)), 0, 0, 1)
		if r > 32 {
			return nil
		}
	}
	return fmt.Errorf("failed to open Windows Default Apps settings")
}

// OpenExternalURL opens a verified https:// URL in the user's default web browser.
func OpenExternalURL(rawURL string) error {
	rawURL = strings.TrimSpace(rawURL)
	if !strings.HasPrefix(rawURL, "https://") {
		return fmt.Errorf("refusing to open non-HTTPS URL")
	}
	verb, _ := syscall.UTF16PtrFromString("open")
	uri, err := syscall.UTF16PtrFromString(rawURL)
	if err != nil {
		return err
	}
	r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(uri)), 0, 0, 1)
	if r <= 32 {
		return fmt.Errorf("failed to open browser URL")
	}
	return nil
}

// AllowForegroundRelaunch grants any child process spawned during relaunch permission to take
// foreground focus cleanly on Windows after the current window closes.
func AllowForegroundRelaunch() {
	if procAllowSetForegroundWin.Find() == nil {
		const asfwAny = ^uintptr(0) // ASFW_ANY (0xFFFFFFFF)
		_, _, _ = procAllowSetForegroundWin.Call(asfwAny)
	}
}

// OpenLocalFile launches an existing local file (e.g. a downloaded installer)
// using the OS default handler.
func OpenLocalFile(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("empty file path")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("path is a directory")
	}
	verb, _ := syscall.UTF16PtrFromString("open")
	filePtr, err := syscall.UTF16PtrFromString(toShellCompatiblePath(abs))
	if err != nil {
		return err
	}
	var paramsPtr uintptr
	if scopeArg := innoInstallerScopeArgsForFile(abs); scopeArg != "" {
		if p, perr := syscall.UTF16PtrFromString(scopeArg); perr == nil {
			paramsPtr = uintptr(unsafe.Pointer(p))
		}
	}
	r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(filePtr)), paramsPtr, 0, 1)
	if r <= 32 {
		return fmt.Errorf("failed to open local file (code %d)", r)
	}
	return nil
}
