//go:build darwin

package platform

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

var (
	darwinICCOnce           sync.Once
	darwinICCReady          bool
	cgMainDisplayID         func() uint32
	cgDisplayCopyColorSpace func(display uint32) uintptr
	cgColorSpaceCopyICCData func(space uintptr) uintptr
	cgColorSpaceRelease     func(space uintptr)
	cfDataGetLength         func(data uintptr) int64
	cfDataGetBytePtr        func(data uintptr) *byte
	cfRelease               func(cf uintptr)
)

func initDarwinICC() bool {
	darwinICCOnce.Do(func() {
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY)
		if err != nil || cg == 0 {
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY)
		if err != nil || cf == 0 {
			return
		}

		symMain, err1 := purego.Dlsym(cg, "CGMainDisplayID")
		symCS, err2 := purego.Dlsym(cg, "CGDisplayCopyColorSpace")
		symICC, err3 := purego.Dlsym(cg, "CGColorSpaceCopyICCData")
		if err3 != nil || symICC == 0 {
			// Fallback for older macOS SDK symbols if CGColorSpaceCopyICCData is absent.
			symICC, err3 = purego.Dlsym(cg, "CGColorSpaceCopyICCProfile")
		}
		symCSRel, err4 := purego.Dlsym(cg, "CGColorSpaceRelease")
		symLen, err5 := purego.Dlsym(cf, "CFDataGetLength")
		symPtr, err6 := purego.Dlsym(cf, "CFDataGetBytePtr")
		symCFRel, err7 := purego.Dlsym(cf, "CFRelease")
		if err1 != nil || err2 != nil || err3 != nil || err5 != nil || err6 != nil || err7 != nil {
			return
		}

		purego.RegisterFunc(&cgMainDisplayID, symMain)
		purego.RegisterFunc(&cgDisplayCopyColorSpace, symCS)
		purego.RegisterFunc(&cgColorSpaceCopyICCData, symICC)
		if err4 == nil && symCSRel != 0 {
			purego.RegisterFunc(&cgColorSpaceRelease, symCSRel)
		}
		purego.RegisterFunc(&cfDataGetLength, symLen)
		purego.RegisterFunc(&cfDataGetBytePtr, symPtr)
		purego.RegisterFunc(&cfRelease, symCFRel)
		darwinICCReady = true
	})
	return darwinICCReady
}

func readDarwinDisplayICC(displayID uint32) []byte {
	if !initDarwinICC() || displayID == 0 {
		return nil
	}
	cs := cgDisplayCopyColorSpace(displayID)
	if cs == 0 {
		return nil
	}
	defer func() {
		if cgColorSpaceRelease != nil {
			cgColorSpaceRelease(cs)
		} else {
			cfRelease(cs)
		}
	}()

	data := cgColorSpaceCopyICCData(cs)
	if data == 0 {
		return nil
	}
	defer cfRelease(data)

	n := cfDataGetLength(data)
	if n < minICCProfileBytes || n > maxICCProfileBytes {
		return nil
	}
	ptr := cfDataGetBytePtr(data)
	if ptr == nil {
		return nil
	}
	src := unsafe.Slice(ptr, int(n))
	if !isValidICCProfile(src) {
		return nil
	}
	out := make([]byte, len(src))
	copy(out, src)
	return out
}

// MonitorDeviceName returns a stable display identifier for the active macOS monitor.
func MonitorDeviceName(_ uintptr) string {
	if !initDarwinICC() {
		return ""
	}
	id := cgMainDisplayID()
	if id == 0 {
		return ""
	}
	return fmt.Sprintf("cg:%d", id)
}

// MonitorDisplayColorInfo queries the active macOS display's ICC profile via zero-CGO
// CoreGraphics / CoreFoundation bindings.
func MonitorDisplayColorInfo(_ uintptr) (icc []byte, sdrWhiteNits float32, devName string) {
	const defaultSDRWhiteNits = float32(203.0)
	if !initDarwinICC() {
		return nil, defaultSDRWhiteNits, ""
	}
	id := cgMainDisplayID()
	if id == 0 {
		return nil, defaultSDRWhiteNits, ""
	}
	return readDarwinDisplayICC(id), defaultSDRWhiteNits, fmt.Sprintf("cg:%d", id)
}

// WatchDisplayChanges is a safe no-op on macOS; window moves, focus changes, and periodic
// topology checks in cmd/aicsiy refresh display ICC profiles off the AppKit main thread.
func WatchDisplayChanges(_ func()) func() {
	return func() {}
}
