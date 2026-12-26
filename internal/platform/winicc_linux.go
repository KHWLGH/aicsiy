//go:build linux

package platform

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

var (
	x11ICCOnce         sync.Once
	x11ICCReady        bool
	xOpenDisplay       func(name *byte) uintptr
	xCloseDisplay      func(dpy uintptr) int32
	xDefaultRootWindow func(dpy uintptr) uintptr
	xInternAtom        func(dpy uintptr, name string, onlyIfExists int32) uintptr
	xGetWindowProperty func(
		dpy uintptr,
		w uintptr,
		property uintptr,
		longOffset int,
		longLength int,
		deleteProp int32,
		reqType uintptr,
		actualTypeReturn *uintptr,
		actualFormatReturn *int32,
		nitemsReturn *uintptr,
		bytesAfterReturn *uintptr,
		propReturn **byte,
	) int32
	xFree func(data *byte) int32
)

func initX11ICC() bool {
	x11ICCOnce.Do(func() {
		lib, err := purego.Dlopen("libX11.so.6", purego.RTLD_LAZY)
		if err != nil || lib == 0 {
			lib, err = purego.Dlopen("libX11.so", purego.RTLD_LAZY)
			if err != nil || lib == 0 {
				return
			}
		}
		symOpen, err1 := purego.Dlsym(lib, "XOpenDisplay")
		symClose, err2 := purego.Dlsym(lib, "XCloseDisplay")
		symRoot, err3 := purego.Dlsym(lib, "XDefaultRootWindow")
		symAtom, err4 := purego.Dlsym(lib, "XInternAtom")
		symProp, err5 := purego.Dlsym(lib, "XGetWindowProperty")
		symFree, err6 := purego.Dlsym(lib, "XFree")
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil || err5 != nil || err6 != nil {
			return
		}
		purego.RegisterFunc(&xOpenDisplay, symOpen)
		purego.RegisterFunc(&xCloseDisplay, symClose)
		purego.RegisterFunc(&xDefaultRootWindow, symRoot)
		purego.RegisterFunc(&xInternAtom, symAtom)
		purego.RegisterFunc(&xGetWindowProperty, symProp)
		purego.RegisterFunc(&xFree, symFree)
		x11ICCReady = true
	})
	return x11ICCReady
}

func readLinuxX11ICC() []byte {
	if strings.TrimSpace(os.Getenv("DISPLAY")) == "" {
		return nil
	}
	if !initX11ICC() {
		return nil
	}
	dpy := xOpenDisplay(nil)
	if dpy == 0 {
		return nil
	}
	defer xCloseDisplay(dpy)

	root := xDefaultRootWindow(dpy)
	if root == 0 {
		return nil
	}
	atom := xInternAtom(dpy, "_ICC_PROFILE", 1)
	if atom == 0 {
		return nil
	}

	const xaCardinal = uintptr(6)
	var actualType uintptr
	var actualFormat int32
	var nitems uintptr
	var bytesAfter uintptr
	var prop *byte

	// Read up to maxICCProfileBytes (in 32-bit long chunks).
	rc := xGetWindowProperty(
		dpy,
		root,
		atom,
		0,
		maxICCProfileBytes/4,
		0,
		xaCardinal,
		&actualType,
		&actualFormat,
		&nitems,
		&bytesAfter,
		&prop,
	)
	if prop != nil {
		defer xFree(prop)
	}
	if rc != 0 || prop == nil || bytesAfter != 0 || (actualType != xaCardinal && actualType != 0) ||
		actualFormat != 8 || nitems < minICCProfileBytes || nitems > maxICCProfileBytes {
		return nil
	}
	src := unsafe.Slice(prop, int(nitems))
	if !isValidICCProfile(src) {
		return nil
	}
	out := make([]byte, len(src))
	copy(out, src)
	return out
}

var (
	colordQueryMu     sync.Mutex
	colordLastQuery   time.Time
	colordCachedPath  string
	colordCacheTTL    = 15 * time.Second
)

func queryColordProfilePath() string {
	colordQueryMu.Lock()
	if !colordLastQuery.IsZero() && time.Since(colordLastQuery) < colordCacheTTL {
		p := colordCachedPath
		colordQueryMu.Unlock()
		return p
	}
	colordQueryMu.Unlock()

	bin, err := exec.LookPath("colormgr")
	var found string
	if err == nil && bin != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
		out, cerr := exec.CommandContext(ctx, bin, "get-devices-by-kind", "display").Output()
		cancel()
		if cerr == nil && len(out) > 0 {
			found = parseColormgrDisplayProfilePath(string(out))
		}
	}

	colordQueryMu.Lock()
	colordLastQuery = time.Now()
	colordCachedPath = found
	colordQueryMu.Unlock()
	return found
}

func readLinuxStandardDisplayICC() []byte {
	if p := queryColordProfilePath(); p != "" {
		if raw := readICCProfileFileCached(p); len(raw) > 0 {
			return raw
		}
	}
	// Optional user-configured default display profile in standard XDG/color directories.
	var candidates []string
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		candidates = append(candidates, filepath.Join(xdg, "icc", "display.icc"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".local", "share", "icc", "display.icc"),
			filepath.Join(home, ".color", "icc", "display.icc"),
		)
	}
	for _, p := range candidates {
		if raw := readICCProfileFileCached(p); len(raw) > 0 {
			return raw
		}
	}
	return nil
}

// MonitorDeviceName returns the active Linux display identifier (DISPLAY / WAYLAND_DISPLAY) when set.
func MonitorDeviceName(_ uintptr) string {
	if d := strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")); d != "" {
		return "wayland:" + d
	}
	if d := strings.TrimSpace(os.Getenv("DISPLAY")); d != "" {
		return "x11:" + d
	}
	return ""
}

// MonitorDisplayColorInfo reads the Linux display ICC profile without CGO:
// 1) X11 root-window `_ICC_PROFILE` via purego `libX11.so.6` when DISPLAY is set;
// 2) colord (`colormgr get-devices-by-kind display`) or standard user ICC display profile.
// Gracefully returns nil on Wayland without colord or headless environments.
func MonitorDisplayColorInfo(_ uintptr) (icc []byte, sdrWhiteNits float32, devName string) {
	const defaultSDRWhiteNits = float32(203.0)
	devName = MonitorDeviceName(0)
	if raw := readLinuxX11ICC(); len(raw) > 0 {
		return raw, defaultSDRWhiteNits, devName
	}
	if raw := readLinuxStandardDisplayICC(); len(raw) > 0 {
		return raw, defaultSDRWhiteNits, devName
	}
	return nil, defaultSDRWhiteNits, devName
}

// WatchDisplayChanges is a safe no-op on Linux; periodic topology checks and window events
// in cmd/aicsiy refresh display ICC profiles cleanly across X11 and Wayland.
func WatchDisplayChanges(_ func()) func() {
	return func() {}
}
