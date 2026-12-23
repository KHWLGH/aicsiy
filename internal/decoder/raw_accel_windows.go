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

const (
	aicsiyRawABIVersionV1 = 1
	aicsiyRawABIVersionV2 = 2
)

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

type aicsiyRawMeta struct {
	width       uint32
	height      uint32
	origWidth   uint32
	origHeight  uint32
	orientation uint32
	errCode     int32
}

type fastRAWBackend struct {
	ok               bool
	abiVer           uint32
	dll              *syscall.LazyDLL
	procDecode       *syscall.LazyProc
	procFree         *syscall.LazyProc
	procOpenFile     *syscall.LazyProc
	procOpenBytes    *syscall.LazyProc
	procDemosaicInto *syscall.LazyProc
	procClose        *syscall.LazyProc
}

var (
	fastRAWOnce         sync.Once
	fastRAWState        fastRAWBackend
	fastRAWDisabledOnce sync.Once
	fastRAWDisabledVal  bool
	procRtlMoveMemory   = syscall.NewLazyDLL("kernel32.dll").NewProc("RtlMoveMemory")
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
		be := fastRAWBackend{
			abiVer:     uint32(ver),
			dll:        dll,
			procDecode: procDecode,
			procFree:   procFree,
		}
		if be.abiVer >= aicsiyRawABIVersionV2 {
			pOpenFile := dll.NewProc("aicsiy_raw_open_file")
			pOpenBytes := dll.NewProc("aicsiy_raw_open_bytes")
			pDemosaic := dll.NewProc("aicsiy_raw_demosaic_into")
			pClose := dll.NewProc("aicsiy_raw_close")
			if pOpenFile.Find() == nil && pOpenBytes.Find() == nil && pDemosaic.Find() == nil && pClose.Find() == nil {
				be.ok = true
				be.procOpenFile = pOpenFile
				be.procOpenBytes = pOpenBytes
				be.procDemosaicInto = pDemosaic
				be.procClose = pClose
			}
		}
		if !be.ok && be.abiVer >= aicsiyRawABIVersionV1 {
			be.ok = true
		}
		fastRAWState = be
	})
	return fastRAWState
}

func isFastRAWDisabled() bool {
	if testing.Testing() {
		return strings.EqualFold(strings.TrimSpace(os.Getenv("AICSIY_RAW_DLL")), "off")
	}
	fastRAWDisabledOnce.Do(func() {
		fastRAWDisabledVal = strings.EqualFold(strings.TrimSpace(os.Getenv("AICSIY_RAW_DLL")), "off")
	})
	return fastRAWDisabledVal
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

func demosaicHandleIntoGoRGBA(ctx context.Context, be fastRAWBackend, handle uintptr, meta aicsiyRawMeta) (*image.RGBA, int, int, bool) {
	if handle == 0 {
		return nil, 0, 0, false
	}
	defer be.procClose.Call(handle)
	if meta.errCode != 0 || meta.width == 0 || meta.height == 0 {
		return nil, 0, 0, false
	}
	pxCount := uint64(meta.width) * uint64(meta.height)
	if pxCount > maxDecodePixels || ctx.Err() != nil {
		return nil, 0, 0, false
	}
	rgba := image.NewRGBA(image.Rect(0, 0, int(meta.width), int(meta.height)))
	rc, _, _ := be.procDemosaicInto.Call(
		handle,
		uintptr(unsafe.Pointer(&rgba.Pix[0])),
		uintptr(len(rgba.Pix)),
	)
	runtime.KeepAlive(rgba)
	if int32(rc) != 0 || ctx.Err() != nil {
		return nil, 0, 0, false
	}
	origW, origH := int(meta.origWidth), int(meta.origHeight)
	if origW <= 0 || origH <= 0 {
		origW, origH = int(meta.width), int(meta.height)
	}
	return rgba, origW, origH, true
}

// decodeFastRAWFile opens a RAW directly via Rust OS mmap (zero Go ReadFile, zero Rust file copy)
// and demosaics+orients directly into Go's *image.RGBA buffer (zero intermediate output buffer).
func decodeFastRAWFile(ctx context.Context, path string, halfSize bool) (*image.RGBA, int, int, bool) {
	if ctx.Err() != nil || path == "" || isFastRAWDisabled() {
		return nil, 0, 0, false
	}
	be := loadFastRAWBackend()
	if !be.ok || be.procOpenFile == nil {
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
	pb := []byte(path)
	var meta aicsiyRawMeta
	handle, _, _ := be.procOpenFile.Call(
		uintptr(unsafe.Pointer(&pb[0])),
		uintptr(len(pb)),
		halfByte,
		uintptr(unsafe.Pointer(&meta)),
	)
	runtime.KeepAlive(pb)
	return demosaicHandleIntoGoRGBA(ctx, be, handle, meta)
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
	if be.procOpenBytes != nil {
		var meta aicsiyRawMeta
		handle, _, _ := be.procOpenBytes.Call(
			uintptr(unsafe.Pointer(&data[0])),
			uintptr(len(data)),
			halfByte,
			uintptr(unsafe.Pointer(&meta)),
		)
		runtime.KeepAlive(data)
		return demosaicHandleIntoGoRGBA(ctx, be, handle, meta)
	}

	// Fallback for legacy ABI v1 DLLs.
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
	if int(out.pixelsLen) < need || ctx.Err() != nil {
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
