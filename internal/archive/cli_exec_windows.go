//go:build windows

package archive

import (
	"os/exec"
	"syscall"
	"unsafe"

	"aicsiy/internal/wincom"
)

const createNoWindow = 0x08000000

func configureCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}

var (
	modAdvapi32           = wincom.DLL("advapi32.dll")
	modKernel32           = wincom.DLL("kernel32.dll")
	procRegOpenKeyExW     = modAdvapi32.NewProc("RegOpenKeyExW")
	procRegQueryValW      = modAdvapi32.NewProc("RegQueryValueExW")
	procRegCloseKey       = modAdvapi32.NewProc("RegCloseKey")
	procExpandEnvStringsW = modKernel32.NewProc("ExpandEnvironmentStringsW")
)

const (
	hkeyCurrentUser  uintptr = 0x80000001
	hkeyLocalMachine uintptr = 0x80000002
	keyRead          uint32  = 0x20019
	regSZ            uint32  = 1
	regExpandSZ      uint32  = 2
)

func query7ZipRegistryDirs() []string {
	var out []string
	roots := []uintptr{hkeyLocalMachine, hkeyCurrentUser}
	subkeys := []string{`SOFTWARE\7-Zip`, `SOFTWARE\WOW6432Node\7-Zip`}
	valNames := []string{"Path64", "Path"}
	seen := make(map[string]bool)
	for _, root := range roots {
		for _, sub := range subkeys {
			for _, vn := range valNames {
				if v, ok := readRegString(root, sub, vn); ok && v != "" && !seen[v] {
					seen[v] = true
					out = append(out, v)
				}
			}
		}
	}
	return out
}

func readRegString(root uintptr, subKey, valName string) (string, bool) {
	subPtr, err := syscall.UTF16PtrFromString(subKey)
	if err != nil {
		return "", false
	}
	var hKey uintptr
	r1, _, _ := procRegOpenKeyExW.Call(
		root,
		uintptr(unsafe.Pointer(subPtr)),
		0,
		uintptr(keyRead),
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r1 != 0 {
		return "", false
	}
	defer procRegCloseKey.Call(hKey)

	valPtr, err := syscall.UTF16PtrFromString(valName)
	if err != nil {
		return "", false
	}
	var typ uint32
	var bufLen uint32 = 1024
	buf := make([]uint16, bufLen/2)
	r1, _, _ = procRegQueryValW.Call(
		hKey,
		uintptr(unsafe.Pointer(valPtr)),
		0,
		uintptr(unsafe.Pointer(&typ)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&bufLen)),
	)
	if r1 != 0 || (typ != regSZ && typ != regExpandSZ) {
		return "", false
	}
	val := syscall.UTF16ToString(buf)
	if typ == regExpandSZ && val != "" {
		if expanded, ok := expandEnvString(val); ok {
			val = expanded
		}
	}
	return val, true
}

func expandEnvString(s string) (string, bool) {
	src, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		return "", false
	}
	var dst [1024]uint16
	n, _, _ := procExpandEnvStringsW.Call(uintptr(unsafe.Pointer(src)), uintptr(unsafe.Pointer(&dst[0])), uintptr(len(dst)))
	if n == 0 || int(n) > len(dst) {
		return "", false
	}
	return syscall.UTF16ToString(dst[:n]), true
}
