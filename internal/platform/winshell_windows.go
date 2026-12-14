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
)

var (
	user32Shell               = syscall.NewLazyDLL("user32.dll")
	kernel32Shell             = syscall.NewLazyDLL("kernel32.dll")
	shell32Shell              = syscall.NewLazyDLL("shell32.dll")
	ole32Shell                = syscall.NewLazyDLL("ole32.dll")
	winspoolShell             = syscall.NewLazyDLL("winspool.drv")
	procOpenClipboard         = user32Shell.NewProc("OpenClipboard")
	procCloseClipboard        = user32Shell.NewProc("CloseClipboard")
	procEmptyClipboard        = user32Shell.NewProc("EmptyClipboard")
	procSetClipboardData      = user32Shell.NewProc("SetClipboardData")
	procSystemParametersInfoW   = user32Shell.NewProc("SystemParametersInfoW")
	procAllowSetForegroundWin   = user32Shell.NewProc("AllowSetForegroundWindow")
	procGlobalAlloc           = kernel32Shell.NewProc("GlobalAlloc")
	procGlobalLock            = kernel32Shell.NewProc("GlobalLock")
	procGlobalUnlock          = kernel32Shell.NewProc("GlobalUnlock")
	procGlobalFree            = kernel32Shell.NewProc("GlobalFree")
	procRtlMoveMemory         = kernel32Shell.NewProc("RtlMoveMemory")
	procShellExecuteW         = shell32Shell.NewProc("ShellExecuteW")
	procShellExecuteExW       = shell32Shell.NewProc("ShellExecuteExW")
	procSHOpenWithDialog      = shell32Shell.NewProc("SHOpenWithDialog")
	procCoInitializeExShell   = ole32Shell.NewProc("CoInitializeEx")
	procCoUninitializeShell   = ole32Shell.NewProc("CoUninitialize")
	procGetDefaultPrinterW    = winspoolShell.NewProc("GetDefaultPrinterW")
)

type dropFilesHeader struct {
	pFiles uint32
	ptX    int32
	ptY    int32
	fNC    int32
	fWide  int32
}

// CopyFilesToClipboard places file paths on the Windows clipboard as CF_HDROP so users can
// paste the actual image files directly into Explorer, WeChat, Discord, Slack, or browsers.
func CopyFilesToClipboard(paths []string) error {
	if len(paths) == 0 {
		return fmt.Errorf("no files to copy")
	}
	var utf16Payload []uint16
	for _, p := range paths {
		if p == "" {
			continue
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			abs = p
		}
		u, err := syscall.UTF16FromString(abs)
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

	var openOK uintptr
	var openErr error
	retryBackoffs := [...]time.Duration{
		2 * time.Millisecond,
		4 * time.Millisecond,
		8 * time.Millisecond,
		12 * time.Millisecond,
	}
	for attempt := 0; attempt <= len(retryBackoffs); attempt++ {
		openOK, _, openErr = procOpenClipboard.Call(0)
		if openOK != 0 {
			break
		}
		if attempt < len(retryBackoffs) {
			time.Sleep(retryBackoffs[attempt])
		}
	}
	if openOK == 0 {
		procGlobalFree.Call(hMem)
		return fmt.Errorf("OpenClipboard failed: %w", openErr)
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()

	const cfHDrop = 15
	r, _, err := procSetClipboardData.Call(cfHDrop, hMem)
	if r == 0 {
		procGlobalFree.Call(hMem)
		return fmt.Errorf("SetClipboardData failed: %w", err)
	}
	// Ownership of hMem transfers to Windows on success.
	return nil
}

// SetDesktopWallpaper sets imagePath (JPEG/PNG/BMP) as the Windows desktop wallpaper immediately.
func SetDesktopWallpaper(imagePath string) error {
	abs, err := filepath.Abs(imagePath)
	if err != nil {
		return err
	}
	uPtr, err := syscall.UTF16PtrFromString(abs)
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
	if procShellExecuteExW.Find() != nil {
		return fmt.Errorf("ShellExecuteExW unavailable")
	}
	verb, err := syscall.UTF16PtrFromString("print")
	if err != nil {
		return err
	}
	file, err := syscall.UTF16PtrFromString(abs)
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
	return <-errCh
}

func runShimgvwPrintTo(abs string, wait bool) error {
	printer := defaultWindowsPrinter()
	if printer == "" {
		return fmt.Errorf("no Windows print handler or default printer available")
	}
	cmd := exec.Command("rundll32.exe", "shimgvw.dll,ImageView_PrintTo", abs, printer)
	if wait {
		return cmd.Run()
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// PrintImageFile invokes Windows' native Photo Printing Wizard directly without recursing through
// the file extension's shell "print" verb (preventing infinite self-invocation when aicsiy is default).
// Non-blocking for GUI callers; runs the COM STA print wizard safely on a dedicated thread.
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
		go func() {
			if err := execSystemImagePrintWizard(abs); err != nil {
				_ = runShimgvwPrintTo(abs, false)
			}
		}()
		return nil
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
	filePtr, err := syscall.UTF16PtrFromString(abs)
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
	cmd := exec.Command("rundll32.exe", "shell32.dll,OpenAs_RunDLL", abs)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// OpenDefaultAppsSettings opens Windows Settings -> Apps -> Default apps so users can assign aicsiy in one place.
func OpenDefaultAppsSettings() error {
	verb, _ := syscall.UTF16PtrFromString("open")
	uri, _ := syscall.UTF16PtrFromString("ms-settings:defaultapps")
	r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(uri)), 0, 0, 1)
	if r <= 32 {
		return fmt.Errorf("failed to open Windows Default Apps settings")
	}
	return nil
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
	filePtr, err := syscall.UTF16PtrFromString(abs)
	if err != nil {
		return err
	}
	r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(filePtr)), 0, 0, 1)
	if r <= 32 {
		return fmt.Errorf("failed to open local file (code %d)", r)
	}
	return nil
}
