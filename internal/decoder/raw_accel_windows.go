//go:build windows

package decoder

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"aicsiy/internal/wincom"
)

var procRtlMoveMemory = wincom.DLL("kernel32.dll").NewProc("RtlMoveMemory")

func platformFallbackBackendName() string {
	return "Windows WIC"
}

func findFastRAWDLL() string {
	if env := strings.TrimSpace(os.Getenv("AICSIY_RAW_DLL")); env != "" {
		if strings.EqualFold(env, "off") {
			return ""
		}
		if !filepath.IsAbs(env) {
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

func platformLoadFastRAWBackend() fastRAWBackend {
	path := findFastRAWDLL()
	if path == "" {
		return fastRAWBackend{}
	}
	dll := syscall.NewLazyDLL(path)
	if err := dll.Load(); err != nil {
		return fastRAWBackend{}
	}
	procVer := dll.NewProc("aicsiy_raw_abi_version")
	procDecode := dll.NewProc("aicsiy_raw_decode")
	procFree := dll.NewProc("aicsiy_raw_free")
	if procVer.Find() != nil || procDecode.Find() != nil || procFree.Find() != nil {
		return fastRAWBackend{}
	}
	ver, _, _ := procVer.Call()
	be := fastRAWBackend{
		abiVer: uint32(ver),
		decodeV1: func(dataPtr, dataLen uintptr, half uint8, out *aicsiyRawOutput) int32 {
			rc, _, _ := procDecode.Call(dataPtr, dataLen, uintptr(half), uintptr(unsafe.Pointer(out)))
			return int32(rc)
		},
		freeV1: func(pixels, pixelsLen uintptr) {
			procFree.Call(pixels, pixelsLen)
		},
		copyNativeBytes: func(dst []byte, src uintptr, n int) {
			if n > 0 && len(dst) >= n {
				procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&dst[0])), src, uintptr(n))
			}
		},
	}
	if be.abiVer >= aicsiyRawABIVersionV2 {
		pOpenFile := dll.NewProc("aicsiy_raw_open_file")
		pOpenBytes := dll.NewProc("aicsiy_raw_open_bytes")
		pDemosaic := dll.NewProc("aicsiy_raw_demosaic_into")
		pClose := dll.NewProc("aicsiy_raw_close")
		if pOpenFile.Find() == nil && pOpenBytes.Find() == nil && pDemosaic.Find() == nil && pClose.Find() == nil {
			be.ok = true
			be.openFileV2 = func(pathPtr, pathLen uintptr, half uint8, meta *aicsiyRawMeta) uintptr {
				h, _, _ := pOpenFile.Call(pathPtr, pathLen, uintptr(half), uintptr(unsafe.Pointer(meta)))
				return h
			}
			be.openBytesV2 = func(dataPtr, dataLen uintptr, half uint8, meta *aicsiyRawMeta) uintptr {
				h, _, _ := pOpenBytes.Call(dataPtr, dataLen, uintptr(half), uintptr(unsafe.Pointer(meta)))
				return h
			}
			be.demosaicIntoV2 = func(handle, dstPtr, dstLen uintptr) int32 {
				rc, _, _ := pDemosaic.Call(handle, dstPtr, dstLen)
				return int32(rc)
			}
			be.closeHandle = func(handle uintptr) {
				pClose.Call(handle)
			}
			if be.abiVer >= aicsiyRawABIVersionV3 {
				pGamut := dll.NewProc("aicsiy_raw_demosaic_into_gamut")
				if pGamut.Find() == nil {
					be.demosaicGamutV3 = func(handle, dstPtr, dstLen uintptr, gamut uint32) int32 {
						rc, _, _ := pGamut.Call(handle, dstPtr, dstLen, uintptr(gamut))
						return int32(rc)
					}
				}
				p16 := dll.NewProc("aicsiy_raw_demosaic_16_into")
				if p16.Find() == nil {
					be.demosaic16V3 = func(handle, dstPtr, dstLen uintptr, gamut uint32) int32 {
						rc, _, _ := p16.Call(handle, dstPtr, dstLen, uintptr(gamut))
						return int32(rc)
					}
				}
			}
			if be.abiVer >= aicsiyRawABIVersionV4 {
				pOpenFileV4 := dll.NewProc("aicsiy_raw_open_file_v4")
				pOpenBytesV4 := dll.NewProc("aicsiy_raw_open_bytes_v4")
				pQueryDims := dll.NewProc("aicsiy_raw_query_dims")
				pDemosaicV4 := dll.NewProc("aicsiy_raw_demosaic_v4")
				if pOpenFileV4.Find() == nil && pOpenBytesV4.Find() == nil && pQueryDims.Find() == nil && pDemosaicV4.Find() == nil {
					be.openFileV4 = func(pathPtr, pathLen uintptr, cancelPtr *uint32, meta *aicsiyRawMeta) uintptr {
						h, _, _ := pOpenFileV4.Call(pathPtr, pathLen, uintptr(unsafe.Pointer(cancelPtr)), uintptr(unsafe.Pointer(meta)))
						return h
					}
					be.openBytesV4 = func(dataPtr, dataLen uintptr, cancelPtr *uint32, meta *aicsiyRawMeta) uintptr {
						h, _, _ := pOpenBytesV4.Call(dataPtr, dataLen, uintptr(unsafe.Pointer(cancelPtr)), uintptr(unsafe.Pointer(meta)))
						return h
					}
					be.queryDimsV4 = func(handle uintptr, half uint8, meta *aicsiyRawMeta) int32 {
						rc, _, _ := pQueryDims.Call(handle, uintptr(half), uintptr(unsafe.Pointer(meta)))
						return int32(rc)
					}
					be.demosaicV4 = func(handle uintptr, half uint8, gamut, bits, quality uint32, cancelPtr *uint32, dstPtr, dstLen uintptr) int32 {
						rc, _, _ := pDemosaicV4.Call(
							handle,
							uintptr(half),
							uintptr(gamut),
							uintptr(bits),
							uintptr(quality),
							uintptr(unsafe.Pointer(cancelPtr)),
							dstPtr,
							dstLen,
						)
						return int32(rc)
					}
				}
			}
		}
	}
	if !be.ok && be.abiVer >= aicsiyRawABIVersionV1 {
		be.ok = true
	}
	return be
}
