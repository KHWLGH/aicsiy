//go:build darwin

package platform

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ebitengine/purego"
)

type cgPoint struct {
	X, Y float64
}

type cgSize struct {
	Width, Height float64
}

type cgRect struct {
	Origin cgPoint
	Size   cgSize
}

var (
	darwinDisplayOnce   sync.Once
	darwinDisplayReady  bool
	cgGetActiveDisplays func(maxDisplays uint32, activeDisplays *uint32, displayCount *uint32) int32
	cgDisplayBounds     func(display uint32) cgRect
	cgMainDisplayIDWP   func() uint32
)

func initDarwinDisplayEnum() bool {
	darwinDisplayOnce.Do(func() {
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY)
		if err != nil || cg == 0 {
			return
		}
		symList, e1 := purego.Dlsym(cg, "CGGetActiveDisplayList")
		symBounds, e2 := purego.Dlsym(cg, "CGDisplayBounds")
		symMain, e3 := purego.Dlsym(cg, "CGMainDisplayID")
		if e1 != nil || e2 != nil || e3 != nil {
			return
		}
		purego.RegisterFunc(&cgGetActiveDisplays, symList)
		purego.RegisterFunc(&cgDisplayBounds, symBounds)
		purego.RegisterFunc(&cgMainDisplayIDWP, symMain)
		darwinDisplayReady = true
	})
	return darwinDisplayReady
}

// DesktopMonitors enumerates active macOS displays via zero-CGO CoreGraphics bindings.
func DesktopMonitors(_ uintptr) []DisplayMonitor {
	if !initDarwinDisplayEnum() {
		return []DisplayMonitor{DefaultDisplayMonitor()}
	}
	var count uint32
	if rc := cgGetActiveDisplays(0, nil, &count); rc != 0 || count == 0 {
		return []DisplayMonitor{DefaultDisplayMonitor()}
	}
	if count > 64 {
		count = 64
	}
	ids := make([]uint32, count)
	if rc := cgGetActiveDisplays(count, &ids[0], &count); rc != 0 || count == 0 {
		return []DisplayMonitor{DefaultDisplayMonitor()}
	}
	mainID := cgMainDisplayIDWP()
	mons := make([]DisplayMonitor, 0, count)
	for _, id := range ids[:count] {
		rect := cgDisplayBounds(id)
		w := int(rect.Size.Width)
		h := int(rect.Size.Height)
		if w <= 0 || h <= 0 {
			continue
		}
		isMain := id == mainID
		mons = append(mons, DisplayMonitor{
			ID:         fmt.Sprintf("cg:%d", id),
			DeviceName: fmt.Sprintf("Display %d", id),
			Left:       int(rect.Origin.X),
			Top:        int(rect.Origin.Y),
			Width:      w,
			Height:     h,
			WorkLeft:   0,
			WorkTop:    0,
			WorkRight:  w,
			WorkBottom: h,
			Primary:    isMain,
			Current:    isMain,
		})
	}
	if len(mons) == 0 {
		return []DisplayMonitor{DefaultDisplayMonitor()}
	}
	return sortAndIndexMonitors(mons)
}

// SetDesktopWallpaperForMonitor sets imagePath as the macOS desktop wallpaper using `osascript`
// with `on run argv` argument passing so paths with quotes, spaces, or special characters are safe.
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

	desktopIdx := 0
	if id := strings.TrimSpace(monitorID); id != "" {
		for _, m := range DesktopMonitors(0) {
			if m.ID == id {
				desktopIdx = m.Index
				break
			}
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if desktopIdx > 0 {
		const scriptOne = `on run argv
	set imgPath to item 1 of argv
	set idx to (item 2 of argv) as integer
	tell application "System Events"
		if idx <= (count of desktops) then
			set picture of desktop idx to (POSIX file imgPath)
		else
			tell every desktop to set picture to (POSIX file imgPath)
		end if
	end tell
end run`
		cmd := exec.CommandContext(ctx, "osascript", "-", abs, strconv.Itoa(desktopIdx))
		cmd.Stdin = strings.NewReader(scriptOne)
		if out, err := cmd.CombinedOutput(); err == nil {
			return nil
		} else if ctx.Err() != nil {
			return fmt.Errorf("osascript wallpaper timed out: %w", ctx.Err())
		} else {
			_ = out
		}
	}

	const scriptAll = `on run argv
	set imgPath to item 1 of argv
	tell application "System Events"
		tell every desktop to set picture to (POSIX file imgPath)
	end tell
end run`
	cmd := exec.CommandContext(ctx, "osascript", "-", abs)
	cmd.Stdin = strings.NewReader(scriptAll)
	if out, err := cmd.CombinedOutput(); err == nil {
		return nil
	} else {
		// Fallback via Finder for environments where System Events automation is restricted.
		const finderScript = `on run argv
	set imgPath to item 1 of argv
	tell application "Finder" to set desktop picture to (POSIX file imgPath)
end run`
		fcmd := exec.CommandContext(ctx, "osascript", "-", abs)
		fcmd.Stdin = strings.NewReader(finderScript)
		if fout, ferr := fcmd.CombinedOutput(); ferr == nil {
			return nil
		} else {
			msg := strings.TrimSpace(string(out))
			fmsg := strings.TrimSpace(string(fout))
			return fmt.Errorf("failed to set macOS wallpaper: %v (%s / %s)", err, msg, fmsg)
		}
	}
}
