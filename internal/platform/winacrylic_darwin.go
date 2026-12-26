//go:build darwin

package platform

import (
	"context"
	"errors"
	"os/exec"
	"sync"
	"time"
)

// ApplyWindowTheme is a no-op on macOS (mygo configures NSWindow appearance and traffic-light buttons).
func ApplyWindowTheme(_ uintptr, _ bool) {}

var (
	darwinThemeMu     sync.Mutex
	darwinThemeDark   = true
	darwinThemeCached time.Time
)

// IsSystemDark reports whether macOS is currently configured for Dark appearance
// by querying `defaults read -g AppleInterfaceStyle` (cached for 2 seconds).
func IsSystemDark() bool {
	darwinThemeMu.Lock()
	if !darwinThemeCached.IsZero() && time.Since(darwinThemeCached) < 2*time.Second {
		val := darwinThemeDark
		darwinThemeMu.Unlock()
		return val
	}
	darwinThemeMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 1000*time.Millisecond)
	out, err := exec.CommandContext(ctx, "defaults", "read", "-g", "AppleInterfaceStyle").Output()
	cancel()
	dark := true
	if err == nil {
		dark = parseMacOSInterfaceStyle(string(out))
	} else {
		var exitErr *exec.ExitError
		// macOS deletes AppleInterfaceStyle when Light mode is active (exit status 1).
		if errors.As(err, &exitErr) && ctx.Err() == nil {
			dark = false
		}
	}

	darwinThemeMu.Lock()
	darwinThemeDark = dark
	darwinThemeCached = time.Now()
	darwinThemeMu.Unlock()
	return dark
}

// WindowScale returns 1.0 before the first paint frame; Retina scale syncs from Painter.Scale().
func WindowScale(_ uintptr) float32 { return 1.0 }
