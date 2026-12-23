//go:build windows

package decoder

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"unsafe"

	"aicsiy/internal/archive"
)

const aicsiyRawABIVersion = 1

type aicsiyRawOutput struct {
	pixels      uintptr
	pixelsLen   uintptr
	width       uint32
	height      uint32
	origWidth   uint32
	origHeight  uint32
	orientation uint32
	errCode     int32
}

type fastRAWBackend struct {
	ok         bool
	dll        *syscall.LazyDLL
	procDecode *syscall.LazyProc
	procFree   *syscall.LazyProc
}

var (
	fastRAWOnce       sync.Once
	fastRAWState      fastRAWBackend
	procRtlMoveMemory = syscall.NewLazyDLL("kernel32.dll").NewProc("RtlMoveMemory")
)

func findFastRAWDLL() string {
	if env := strings.TrimSpace(os.Getenv("AICSIY_RAW_DLL")); env != "" {
		if strings.EqualFold(env, "off") {
			return ""
		}
		if fi, err := os.Stat(env); err == nil && !fi.IsDir() {
			return env
		}
		return ""
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		cand := filepath.Join(filepath.Dir(exe), "aicsiy-raw.dll")
		if fi, serr := os.Stat(cand); serr == nil && !fi.IsDir() {
			return cand
		}
	}
	if testing.Testing() {
		if wd, err := os.Getwd(); err == nil && wd != "" {
			dir := wd
			for range 6 {
				for _, rel := range []string{
					filepath.Join("build", "aicsiy-raw.dll"),
					filepath.Join("tools", "winraw", "target", "x86_64-pc-windows-gnullvm", "release", "aicsiy_raw.dll"),
					filepath.Join("tools", "winraw", "target", "release", "aicsiy_raw.dll"),
				} {
					cand := filepath.Join(dir, rel)
					if fi, serr := os.Stat(cand); serr == nil && !fi.IsDir() {
						return cand
					}
				}
				parent := filepath.Dir(dir)
				if parent == dir {
					break
				}
				dir = parent
			}
		}
	}
	return ""
}

func loadFastRAWBackend() fastRAWBackend {
	fastRAWOnce.Do(func() {
		path := findFastRAWDLL()
		if path == "" {
			return
		}
		dll := syscall.NewLazyDLL(path)
		if err := dll.Load(); err != nil {
			return
		}
		procVer := dll.NewProc("aicsiy_raw_abi_version")
		procDecode := dll.NewProc("aicsiy_raw_decode")
		procFree := dll.NewProc("aicsiy_raw_free")
		if procVer.Find() != nil || procDecode.Find() != nil || procFree.Find() != nil {
			return
		}
		ver, _, _ := procVer.Call()
		if uint32(ver) != aicsiyRawABIVersion {
			return
		}
		fastRAWState = fastRAWBackend{
			ok:         true,
			dll:        dll,
			procDecode: procDecode,
			procFree:   procFree,
		}
	})
	return fastRAWState
}

func isFastRAWDisabled() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("AICSIY_RAW_DLL")), "off")
}

// HasFastRAWBackend reports whether the pure-Rust multi-core true-RAW companion DLL is active.
func HasFastRAWBackend() bool {
	if isFastRAWDisabled() {
		return false
	}
	return loadFastRAWBackend().ok
}

// RAWBackendName returns the human-readable active RAW development engine label.
func RAWBackendName() string {
	if HasFastRAWBackend() {
		return "Rust Multi-Core RAW"
	}
	return "Windows WIC"
}

// IsRAWFastProxyCandidate reports whether path should use fast half-size true-RAW first-paint.
func IsRAWFastProxyCandidate(path string) bool {
	return path != "" && HasFastRAWBackend() && !archive.IsVirtualPath(path) && isRAWCandidateExt(path)
}

func decodeFastRAW(ctx context.Context, data []byte, halfSize bool) (*image.RGBA, int, int, bool) {
	if ctx.Err() != nil || len(data) == 0 || isFastRAWDisabled() {
		return nil, 0, 0, false
	}
	be := loadFastRAWBackend()
	if !be.ok {
		return nil, 0, 0, false
	}
	select {
	case rawSem <- struct{}{}:
		defer func() { <-rawSem }()
	case <-ctx.Done():
		return nil, 0, 0, false
	}
	if ctx.Err() != nil {
		return nil, 0, 0, false
	}

	var halfByte uintptr
	if halfSize {
		halfByte = 1
	}
	var out aicsiyRawOutput
	rc, _, _ := be.procDecode.Call(
		uintptr(unsafe.Pointer(&data[0])),
		uintptr(len(data)),
		halfByte,
		uintptr(unsafe.Pointer(&out)),
	)
	runtime.KeepAlive(data)
	if out.pixels != 0 && out.pixelsLen != 0 {
		defer be.procFree.Call(out.pixels, out.pixelsLen)
	}
	if int32(rc) != 0 || out.errCode != 0 || out.pixels == 0 || out.width == 0 || out.height == 0 {
		return nil, 0, 0, false
	}
	pxCount := uint64(out.width) * uint64(out.height)
	if pxCount > maxDecodePixels {
		return nil, 0, 0, false
	}
	need := int(pxCount) * 4
	if int(out.pixelsLen) < need {
		return nil, 0, 0, false
	}
	if ctx.Err() != nil {
		return nil, 0, 0, false
	}

	rgba := image.NewRGBA(image.Rect(0, 0, int(out.width), int(out.height)))
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&rgba.Pix[0])), out.pixels, uintptr(need))
	origW, origH := int(out.origWidth), int(out.origHeight)
	if origW <= 0 || origH <= 0 {
		origW, origH = int(out.width), int(out.height)
	}
	return rgba, origW, origH, true
}
