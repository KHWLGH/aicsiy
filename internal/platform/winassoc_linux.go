//go:build linux

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"aicsiy/resources"
)

func xdgDataHome() string {
	if v := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); v != "" && filepath.IsAbs(v) {
		return v
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".local", "share")
	}
	return ""
}

func linuxDesktopEntryPath() string {
	data := xdgDataHome()
	if data == "" {
		return ""
	}
	return filepath.Join(data, "applications", "aicsiy.desktop")
}

func linuxDesktopIconPath() string {
	data := xdgDataHome()
	if data == "" {
		return ""
	}
	return filepath.Join(data, "icons", "hicolor", "256x256", "apps", "aicsiy.png")
}

func linuxCurrentExecutable() (string, error) {
	exePath, err := os.Executable()
	if err != nil {
		exePath = ""
	}
	resolved := resolveLinuxExecutablePath(os.Getenv("APPIMAGE"), exePath)
	if resolved == "" {
		if err != nil {
			return "", err
		}
		return "", fmt.Errorf("cannot determine executable path for desktop integration")
	}
	return filepath.Abs(resolved)
}

// IsFileAssociated reports whether aicsiy.desktop exists in XDG applications and points to the current executable
// (preferring $APPIMAGE when running inside an AppImage).
func IsFileAssociated() bool {
	desktopPath := linuxDesktopEntryPath()
	if desktopPath == "" {
		return false
	}
	raw, err := os.ReadFile(desktopPath)
	if err != nil {
		return false
	}
	execPath := parseDesktopExecPath(string(raw))
	if execPath == "" {
		return false
	}
	curExe, err := linuxCurrentExecutable()
	if err != nil {
		return true
	}
	absCur, _ := filepath.Abs(curExe)
	absExec, _ := filepath.Abs(execPath)
	return absCur != "" && absExec == absCur
}

// RegisterFileAssociations installs aicsiy.desktop and the 256x256 icon into $XDG_DATA_HOME
// and refreshes the desktop database when `update-desktop-database` is available.
func RegisterFileAssociations() error {
	exePath, err := linuxCurrentExecutable()
	if err != nil {
		return err
	}
	desktopPath := linuxDesktopEntryPath()
	iconPath := linuxDesktopIconPath()
	if desktopPath == "" || iconPath == "" {
		return fmt.Errorf("cannot resolve XDG_DATA_HOME for desktop integration")
	}
	if err := os.MkdirAll(filepath.Dir(desktopPath), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(iconPath), 0o755); err != nil {
		return err
	}
	if len(resources.IconPNG) > 0 {
		if err := os.WriteFile(iconPath, resources.IconPNG, 0o644); err != nil {
			return err
		}
	}
	entry := formatLinuxDesktopEntry(exePath)
	if err := os.WriteFile(desktopPath, []byte(entry), 0o644); err != nil {
		return err
	}
	if bin, err := exec.LookPath("update-desktop-database"); err == nil {
		_ = exec.Command(bin, filepath.Dir(desktopPath)).Run()
	}
	if bin, err := exec.LookPath("gtk-update-icon-cache"); err == nil {
		iconRoot := filepath.Join(xdgDataHome(), "icons", "hicolor")
		_ = exec.Command(bin, "-f", "-t", iconRoot).Run()
	}
	return nil
}

// UnregisterFileAssociations removes aicsiy.desktop and the installed hicolor icon from $XDG_DATA_HOME.
func UnregisterFileAssociations() error {
	desktopPath := linuxDesktopEntryPath()
	iconPath := linuxDesktopIconPath()
	var firstErr error
	for _, p := range []string{desktopPath, iconPath} {
		if p == "" {
			continue
		}
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) && firstErr == nil {
			firstErr = err
		}
	}
	if desktopPath != "" {
		if bin, err := exec.LookPath("update-desktop-database"); err == nil {
			_ = exec.Command(bin, filepath.Dir(desktopPath)).Run()
		}
	}
	return firstErr
}

// SupportedImageExtensionsWindows returns nil on Linux.
func SupportedImageExtensionsWindows() []string { return nil }
