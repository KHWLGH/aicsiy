//go:build !windows

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
)

func CopyFilesToClipboard(paths []string) error {
	return mygo.Clipboard.WriteFiles(paths...)
}

func SetDesktopWallpaper(_ string) error {
	return fmt.Errorf("set wallpaper not supported on this OS")
}

func PrintImageFile(_ string) error {
	return fmt.Errorf("print not supported on this OS")
}

func PrintImageFileWait(_ string) error {
	return fmt.Errorf("print not supported on this OS")
}

func PrintImageFileToPrinterWait(_, _ string) error {
	return fmt.Errorf("print not supported on this OS")
}

func ShowOpenWithDialog(_ uintptr, _ string) error {
	return fmt.Errorf("open-with dialog not supported on this OS")
}

func OpenDefaultAppsSettings() error {
	return fmt.Errorf("default apps settings shortcut not supported on this OS")
}

// OpenExternalURL opens a verified https:// URL in the user's default web browser.
func OpenExternalURL(rawURL string) error {
	rawURL = strings.TrimSpace(rawURL)
	if !strings.HasPrefix(rawURL, "https://") {
		return fmt.Errorf("refusing to open non-HTTPS URL")
	}
	bin := "xdg-open"
	if runtime.GOOS == "darwin" {
		bin = "open"
	}
	cmd := exec.Command(bin, rawURL)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// AllowForegroundRelaunch is a Windows-specific foreground permission hint (no-op on macOS/Linux).
func AllowForegroundRelaunch() {}

// OpenLocalFile opens an existing local file (e.g. a downloaded release archive or DMG)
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
	bin := "xdg-open"
	if runtime.GOOS == "darwin" {
		bin = "open"
	}
	cmd := exec.Command(bin, abs)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
