//go:build windows

package platform

import "aicsiy/internal/wincom"

var (
	kernel32Harden               = wincom.DLL("kernel32.dll")
	procSetDefaultDllDirectories = kernel32Harden.NewProc("SetDefaultDllDirectories")
)

const loadLibrarySearchSystem32 = 0x00000800

// HardenDLLSearchPath restricts unqualified Windows DLL lookups to System32
// (LOAD_LIBRARY_SEARCH_SYSTEM32), defending portable binaries in untrusted
// folders (e.g. Downloads) against CWE-427 search-order hijacking without
// affecting absolute-path loads such as aicsiy-raw.dll.
func HardenDLLSearchPath() {
	if procSetDefaultDllDirectories.Find() == nil {
		_, _, _ = procSetDefaultDllDirectories.Call(loadLibrarySearchSystem32)
	}
}
