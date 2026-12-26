//go:build linux

package platform

import (
	"context"
	"os"
	"os/exec"
	"sync"
	"time"
)

// ApplyWindowTheme is a no-op on Linux (mygo handles GTK/Wayland/X11 window styling).
func ApplyWindowTheme(_ uintptr, _ bool) {}

var (
	linuxThemeMu     sync.Mutex
	linuxThemeDark   = true
	linuxThemeCached time.Time
)

// IsSystemDark queries the Linux desktop's color-scheme preference via:
//  1. XDG Desktop Portal (`gdbus` / `dbus-send` org.freedesktop.appearance color-scheme)
//  2. GNOME `gsettings` (`org.gnome.desktop.interface color-scheme`)
//  3. `GTK_THEME` environment variable fallback
// Defaults to true (darkroom default) when no preference is reported.
func IsSystemDark() bool {
	linuxThemeMu.Lock()
	if !linuxThemeCached.IsZero() && time.Since(linuxThemeCached) < 2*time.Second {
		val := linuxThemeDark
		linuxThemeMu.Unlock()
		return val
	}
	linuxThemeMu.Unlock()

	dark := detectLinuxSystemDark()

	linuxThemeMu.Lock()
	linuxThemeDark = dark
	linuxThemeCached = time.Now()
	linuxThemeMu.Unlock()
	return dark
}

func detectLinuxSystemDark() bool {
	if gdbus, err := exec.LookPath("gdbus"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 1000*time.Millisecond)
		out, err := exec.CommandContext(ctx, gdbus, "call", "--session",
			"--dest", "org.freedesktop.portal.Desktop",
			"--object-path", "/org/freedesktop/portal/desktop",
			"--method", "org.freedesktop.portal.Settings.Read",
			"org.freedesktop.appearance", "color-scheme").Output()
		cancel()
		if err == nil {
			if dark, ok := parsePortalColorScheme(string(out)); ok {
				return dark
			}
		}
	}
	if dbusSend, err := exec.LookPath("dbus-send"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 1000*time.Millisecond)
		out, err := exec.CommandContext(ctx, dbusSend, "--session", "--print-reply",
			"--dest=org.freedesktop.portal.Desktop",
			"/org/freedesktop/portal/desktop",
			"org.freedesktop.portal.Settings.Read",
			"string:org.freedesktop.appearance",
			"string:color-scheme").Output()
		cancel()
		if err == nil {
			if dark, ok := parsePortalColorScheme(string(out)); ok {
				return dark
			}
		}
	}
	if gsettings, err := exec.LookPath("gsettings"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 1000*time.Millisecond)
		out, err := exec.CommandContext(ctx, gsettings, "get", "org.gnome.desktop.interface", "color-scheme").Output()
		cancel()
		if err == nil {
			if dark, ok := parseGnomeColorScheme(string(out)); ok {
				return dark
			}
		}
	}
	if dark, ok := parseGTKThemeDark(os.Getenv("GTK_THEME")); ok {
		return dark
	}
	return true
}

// WindowScale returns 1.0 before the first paint frame; HiDPI scale syncs from Painter.Scale().
func WindowScale(_ uintptr) float32 { return 1.0 }
