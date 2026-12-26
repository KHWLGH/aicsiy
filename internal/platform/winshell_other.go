//go:build !windows && !darwin && !linux

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

func OpenExternalURL(rawURL string) error {
	clean, err := validateExternalHTTPSURL(rawURL)
	if err != nil {
		return err
	}
	cmd := exec.Command("xdg-open", clean)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func AllowForegroundRelaunch() {}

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
	cmd := exec.Command("xdg-open", abs)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
