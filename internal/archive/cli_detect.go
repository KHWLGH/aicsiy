package archive

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// CLIInfo describes a discovered external 7-Zip or NanaZip command-line executable.
type CLIInfo struct {
	Path string
	Kind string // "nanazip", "7zip", "custom"
}

// DetectCLI locates NanaZipC.exe or 7z.exe (or 7zz/7z on non-Windows) using customPath first,
// then PATH, WindowsApps AppExecutionAlias, Windows registry, and standard install locations.
func DetectCLI(customPath string) (CLIInfo, bool) {
	if custom := strings.TrimSpace(customPath); custom != "" {
		if isExecutableFile(custom) {
			return CLIInfo{Path: custom, Kind: classifyCLIKind(custom)}, true
		}
	}

	if runtime.GOOS == "windows" {
		// 1. Prefer NanaZipC.exe (MSIX AppExecutionAlias in WindowsApps / PATH)
		if p, err := exec.LookPath("NanaZipC.exe"); err == nil && isExecutableFile(p) {
			return CLIInfo{Path: p, Kind: "nanazip"}, true
		}
		if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
			alias := filepath.Join(localApp, "Microsoft", "WindowsApps", "NanaZipC.exe")
			if isExecutableFile(alias) {
				return CLIInfo{Path: alias, Kind: "nanazip"}, true
			}
		}

		// 2. 7z.exe in PATH
		if p, err := exec.LookPath("7z.exe"); err == nil && isExecutableFile(p) {
			return CLIInfo{Path: p, Kind: classifyCLIKind(p)}, true
		}

		// 3. 7-Zip registry paths (HKLM / HKCU)
		for _, dir := range query7ZipRegistryDirs() {
			cand := filepath.Join(dir, "7z.exe")
			if isExecutableFile(cand) {
				return CLIInfo{Path: cand, Kind: "7zip"}, true
			}
		}

		// 4. Standard Windows installation directories
		for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
			if base := os.Getenv(env); base != "" {
				cand := filepath.Join(base, "7-Zip", "7z.exe")
				if isExecutableFile(cand) {
					return CLIInfo{Path: cand, Kind: "7zip"}, true
				}
			}
		}
		return CLIInfo{}, false
	}

	// macOS / Linux: 7zz / 7zzs (official 7-Zip) or 7z / 7za (p7zip)
	binNames := []string{"7zz", "7zzs", "7z", "7za"}
	for _, name := range binNames {
		if p, err := exec.LookPath(name); err == nil && isExecutableFile(p) {
			return CLIInfo{Path: p, Kind: "7zip"}, true
		}
	}
	var fallbackDirs []string
	if runtime.GOOS == "darwin" {
		// GUI apps launched from Finder/Dock do not inherit Homebrew or MacPorts PATH.
		fallbackDirs = []string{"/opt/homebrew/bin", "/usr/local/bin", "/opt/local/bin"}
	} else {
		fallbackDirs = []string{"/usr/bin", "/usr/local/bin", "/snap/bin"}
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			fallbackDirs = append(fallbackDirs, filepath.Join(home, ".local", "bin"))
		}
	}
	for _, dir := range fallbackDirs {
		for _, name := range binNames {
			cand := filepath.Join(dir, name)
			if isExecutableFile(cand) {
				return CLIInfo{Path: cand, Kind: "7zip"}, true
			}
		}
	}
	return CLIInfo{}, false
}

func classifyCLIKind(p string) string {
	low := strings.ToLower(filepath.Base(p))
	if strings.Contains(low, "nanazip") {
		return "nanazip"
	}
	if strings.Contains(low, "7z") {
		return "7zip"
	}
	return "custom"
}

func isExecutableFile(p string) bool {
	info, err := os.Stat(p)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
		return false
	}
	return true
}
