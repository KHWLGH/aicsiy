//go:build darwin

package platform

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// SetDesktopWallpaper sets imagePath as the macOS desktop wallpaper across all spaces/displays.
func SetDesktopWallpaper(imagePath string) error {
	return SetDesktopWallpaperForMonitor("", imagePath)
}

// ShowOpenWithDialog prompts the user to choose an application via AppleScript and opens imagePath with it.
// Canceling the dialog returns nil cleanly.
func ShowOpenWithDialog(_ uintptr, imagePath string) error {
	if strings.TrimSpace(imagePath) == "" {
		return fmt.Errorf("empty image path")
	}
	abs, err := filepath.Abs(imagePath)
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

	const script = `try
	set chosenApp to choose application with prompt "Open with:"
	return POSIX path of (path to chosenApp)
on error number -128
	return ""
end try`

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "osascript", "-e", script).Output()
	if err != nil {
		return fmt.Errorf("open-with picker failed: %w", err)
	}
	appPath := strings.TrimSpace(string(out))
	if appPath == "" {
		// User canceled picker.
		return nil
	}
	cmd := exec.Command("open", "-a", appPath, "--", abs)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to launch %s: %w", filepath.Base(appPath), err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// OpenDefaultAppsSettings refreshes Launch Services for the enclosing .app bundle and reveals it
// in Finder so the user can configure default handlers via Get Info -> Open with -> Change All.
// Outside a .app bundle, it falls back to opening System Settings.
func OpenDefaultAppsSettings() error {
	if exe, err := os.Executable(); err == nil {
		if bundle, ok := findMacAppBundle(exe); ok {
			_ = RegisterFileAssociations()
			cmd := exec.Command("open", "-R", "--", bundle)
			if err := cmd.Start(); err == nil {
				go func() { _ = cmd.Wait() }()
				return nil
			}
		}
	}
	const paneURL = "x-apple.systempreferences:com.apple.Desktop-Settings.extension"
	if err := exec.Command("open", paneURL).Run(); err == nil {
		return nil
	}
	cmd := exec.Command("open", "-a", "System Settings")
	if err := cmd.Start(); err == nil {
		go func() { _ = cmd.Wait() }()
		return nil
	}
	cmd = exec.Command("open", "-a", "System Preferences")
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
