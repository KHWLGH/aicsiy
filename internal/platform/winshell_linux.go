//go:build linux

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// SetDesktopWallpaper sets imagePath as the Linux desktop wallpaper using the active DE/WM backend.
func SetDesktopWallpaper(imagePath string) error {
	return SetDesktopWallpaperForMonitor("", imagePath)
}

// ShowOpenWithDialog opens imagePath via the desktop's application launcher (`gio open` / `xdg-open`).
// Linux does not have a universal headless/CLI cross-DE "Open With" dialog independent of GTK/Qt portals.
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
	if gio, err := exec.LookPath("gio"); err == nil {
		cmd := exec.Command(gio, "open", abs)
		if err := cmd.Start(); err == nil {
			go func() { _ = cmd.Wait() }()
			return nil
		}
	}
	xdg, err := exec.LookPath("xdg-open")
	if err != nil {
		return fmt.Errorf("neither gio nor xdg-open is installed")
	}
	cmd := exec.Command(xdg, abs)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// OpenDefaultAppsSettings opens the active Linux desktop environment's default applications settings pane.
func OpenDefaultAppsSettings() error {
	candidates := [][]string{
		{"gnome-control-center", "default-apps"},
		{"kcmshell6", "kcm_componentchooser"},
		{"kcmshell5", "kcm_componentchooser"},
		{"xfce4-mime-settings"},
		{"mate-default-applications-properties"},
		{"cinnamon-settings", "default"},
	}
	desktop := strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP"))
	// Prioritize the active desktop's native settings tool first.
	ordered := make([][]string, 0, len(candidates))
	prioritize := func(prefix string) {
		for _, c := range candidates {
			if strings.HasPrefix(c[0], prefix) {
				ordered = append(ordered, c)
			}
		}
	}
	switch {
	case strings.Contains(desktop, "kde"):
		prioritize("kcmshell")
	case strings.Contains(desktop, "xfce"):
		prioritize("xfce4")
	case strings.Contains(desktop, "mate"):
		prioritize("mate")
	case strings.Contains(desktop, "cinnamon"):
		prioritize("cinnamon")
	case strings.Contains(desktop, "gnome"):
		prioritize("gnome")
	}
	for _, c := range candidates {
		seen := false
		for _, o := range ordered {
			if o[0] == c[0] {
				seen = true
				break
			}
		}
		if !seen {
			ordered = append(ordered, c)
		}
	}

	for _, c := range ordered {
		bin, err := exec.LookPath(c[0])
		if err != nil {
			continue
		}
		cmd := exec.Command(bin, c[1:]...)
		if err := cmd.Start(); err == nil {
			go func() { _ = cmd.Wait() }()
			return nil
		}
	}
	return fmt.Errorf("no supported Default Applications settings tool found")
}
