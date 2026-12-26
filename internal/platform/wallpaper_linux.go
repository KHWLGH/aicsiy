//go:build linux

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

// DesktopMonitors enumerates connected Linux displays via `xrandr --query`, falling back cleanly
// to DefaultDisplayMonitor() on pure Wayland or headless sessions.
func DesktopMonitors(_ uintptr) []DisplayMonitor {
	bin, err := exec.LookPath("xrandr")
	if err != nil {
		return []DisplayMonitor{DefaultDisplayMonitor()}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "--query").Output()
	if err != nil || len(out) == 0 {
		return []DisplayMonitor{DefaultDisplayMonitor()}
	}
	if mons := parseXRandrMonitors(string(out)); len(mons) > 0 {
		return mons
	}
	return []DisplayMonitor{DefaultDisplayMonitor()}
}

func runQuick(name string, args ...string) error {
	bin, err := exec.LookPath(name)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, bin, args...).Run()
}

// SetDesktopWallpaperForMonitor sets imagePath as the Linux desktop wallpaper, auto-detecting
// GNOME, Cinnamon, MATE, KDE Plasma, XFCE, Hyprland, Sway, and X11 fallback utilities.
func SetDesktopWallpaperForMonitor(monitorID, imagePath string) error {
	if strings.TrimSpace(imagePath) == "" {
		return fmt.Errorf("empty image path")
	}
	abs, err := filepath.Abs(strings.TrimSpace(imagePath))
	if err != nil {
		return err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("wallpaper path is a directory")
	}
	uri := filePathToURI(abs)
	de := strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP") + " " + os.Getenv("DESKTOP_SESSION"))

	// 1. Hyprland (swww or hyprctl hyprpaper)
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" || strings.Contains(de, "hyprland") {
		if err := setWallpaperSwww(monitorID, abs); err == nil {
			return nil
		}
		if hyprctl, err := exec.LookPath("hyprctl"); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			_ = exec.CommandContext(ctx, hyprctl, "hyprpaper", "preload", abs).Run()
			target := "," + abs
			if monitorID != "" && !strings.ContainsAny(monitorID, ",\n\r") {
				target = monitorID + "," + abs
			}
			err = exec.CommandContext(ctx, hyprctl, "hyprpaper", "wallpaper", target).Run()
			cancel()
			if err == nil {
				return nil
			}
		}
	}

	// 2. Sway / wlroots (swww or swaymsg)
	if os.Getenv("SWAYSOCK") != "" || strings.Contains(de, "sway") {
		if err := setWallpaperSwww(monitorID, abs); err == nil {
			return nil
		}
		if swaymsg, err := exec.LookPath("swaymsg"); err == nil {
			output := "*"
			if monitorID != "" && !strings.HasPrefix(monitorID, "-") {
				output = monitorID
			}
			if runQuick(swaymsg, "output", output, "bg", abs, "fill") == nil {
				return nil
			}
		}
	}

	// 3. KDE Plasma 5/6
	if strings.Contains(de, "kde") || strings.Contains(de, "plasma") {
		if err := setWallpaperKDE(abs); err == nil {
			return nil
		}
	}

	// 4. Cinnamon / MATE / GNOME
	if strings.Contains(de, "cinnamon") {
		if runQuick("gsettings", "set", "org.cinnamon.desktop.background", "picture-uri", uri) == nil {
			return nil
		}
	}
	if strings.Contains(de, "mate") {
		if runQuick("gsettings", "set", "org.mate.desktop.background", "picture-filename", abs) == nil {
			return nil
		}
	}
	if strings.Contains(de, "gnome") || strings.Contains(de, "unity") || strings.Contains(de, "budgie") || strings.Contains(de, "pop") || strings.Contains(de, "zorin") {
		if err := setWallpaperGNOME(uri); err == nil {
			return nil
		}
	}

	// 5. XFCE
	if strings.Contains(de, "xfce") {
		if err := setWallpaperXFCE(monitorID, abs); err == nil {
			return nil
		}
	}

	// 6. Generic fallback probe across installed desktop tools.
	if err := setWallpaperSwww(monitorID, abs); err == nil {
		return nil
	}
	if err := setWallpaperKDE(abs); err == nil {
		return nil
	}
	if err := setWallpaperGNOME(uri); err == nil {
		return nil
	}
	if err := setWallpaperXFCE(monitorID, abs); err == nil {
		return nil
	}
	if runQuick("feh", "--bg-fill", "--", abs) == nil {
		return nil
	}
	if runQuick("nitrogen", "--set-zoom-fill", "--save", abs) == nil {
		return nil
	}
	if swaybg, err := exec.LookPath("swaybg"); err == nil && os.Getenv("WAYLAND_DISPLAY") != "" {
		cmd := exec.Command(swaybg, "-i", abs, "-m", "fill")
		if err := cmd.Start(); err == nil {
			go func() { _ = cmd.Wait() }()
			return nil
		}
	}

	return fmt.Errorf("no supported Linux wallpaper backend found (tried gsettings, plasma-apply-wallpaperimage/qdbus, xfconf-query, swww/hyprctl/swaymsg, feh, nitrogen)")
}

func setWallpaperGNOME(uri string) error {
	if _, err := exec.LookPath("gsettings"); err != nil {
		return err
	}
	errLight := runQuick("gsettings", "set", "org.gnome.desktop.background", "picture-uri", uri)
	errDark := runQuick("gsettings", "set", "org.gnome.desktop.background", "picture-uri-dark", uri)
	if errLight != nil && errDark != nil {
		return errLight
	}
	_ = runQuick("gsettings", "set", "org.gnome.desktop.background", "picture-options", "zoom")
	return nil
}

func setWallpaperKDE(abs string) error {
	if _, err := exec.LookPath("plasma-apply-wallpaperimage"); err == nil {
		if runQuick("plasma-apply-wallpaperimage", abs) == nil {
			return nil
		}
	}
	script := kdeWallpaperScript(abs)
	for _, bin := range []string{"qdbus6", "qdbus"} {
		if _, err := exec.LookPath(bin); err != nil {
			continue
		}
		if runQuick(bin, "org.kde.plasmashell", "/PlasmaShell", "org.kde.PlasmaShell.evaluateScript", script) == nil {
			return nil
		}
	}
	return fmt.Errorf("KDE wallpaper backend unavailable")
}

func setWallpaperXFCE(monitorID, abs string) error {
	bin, err := exec.LookPath("xfconf-query")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	out, err := exec.CommandContext(ctx, bin, "-c", "xfce4-desktop", "-l").Output()
	cancel()
	if err != nil {
		return err
	}
	props := parseXFCEWallpaperProps(string(out), monitorID)
	if len(props) == 0 {
		return fmt.Errorf("no xfce4-desktop last-image properties found")
	}
	var setAny bool
	for _, p := range props {
		if runQuick(bin, "-c", "xfce4-desktop", "-p", p, "-s", abs) == nil {
			setAny = true
		}
	}
	if !setAny {
		return fmt.Errorf("xfconf-query failed to set wallpaper")
	}
	return nil
}

func setWallpaperSwww(monitorID, abs string) error {
	if _, err := exec.LookPath("swww"); err != nil {
		return err
	}
	args := []string{"img"}
	if monitorID != "" && !strings.HasPrefix(monitorID, "-") {
		args = append(args, "-o", monitorID)
	}
	args = append(args, abs)
	return runQuick("swww", args...)
}
