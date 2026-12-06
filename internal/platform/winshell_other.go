//go:build !windows

package platform

import "fmt"

func CopyFilesToClipboard(_ []string) error {
	return fmt.Errorf("copy file to clipboard not supported on this OS")
}

func SetDesktopWallpaper(_ string) error {
	return fmt.Errorf("set wallpaper not supported on this OS")
}

func PrintImageFile(_ string) error {
	return fmt.Errorf("print not supported on this OS")
}

func ShowOpenWithDialog(_ uintptr, _ string) error {
	return fmt.Errorf("open-with dialog not supported on this OS")
}

func OpenDefaultAppsSettings() error {
	return fmt.Errorf("default apps settings shortcut not supported on this OS")
}
