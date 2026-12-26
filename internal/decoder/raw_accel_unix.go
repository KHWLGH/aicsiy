//go:build darwin || linux

package decoder

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
)

var rawSem = make(chan struct{}, 2)

func platformFallbackBackendName() string {
	return "Embedded Preview"
}

func unixRAWLibNames() []string {
	if runtime.GOOS == "darwin" {
		return []string{"libaicsiy_raw.dylib", "libaicsiy-raw.dylib"}
	}
	return []string{"libaicsiy_raw.so", "libaicsiy-raw.so"}
}

func findFastRAWUnixLib() string {
	if env := strings.TrimSpace(os.Getenv("AICSIY_RAW_DLL")); env != "" {
		if strings.EqualFold(env, "off") {
			return ""
		}
		if fi, err := os.Stat(env); err == nil && !fi.IsDir() {
			return env
		}
		return ""
	}
	names := unixRAWLibNames()
	if exe, err := os.Executable(); err == nil && exe != "" {
		exeDir := filepath.Dir(exe)
		searchDirs := []string{
			exeDir,
			filepath.Join(exeDir, "..", "lib"),
			filepath.Join(exeDir, "..", "lib", "aicsiy"),
			filepath.Join(exeDir, "..", "Frameworks"),
		}
		if runtime.GOOS == "linux" {
			if appDir := strings.TrimSpace(os.Getenv("APPDIR")); appDir != "" && filepath.IsAbs(appDir) {
				searchDirs = append(searchDirs,
					filepath.Join(appDir, "usr", "lib"),
					filepath.Join(appDir, "usr", "lib", "aicsiy"),
				)
			}
		}
		for _, dir := range searchDirs {
			for _, name := range names {
				cand := filepath.Join(dir, name)
				if fi, serr := os.Stat(cand); serr == nil && !fi.IsDir() {
					return cand
				}
			}
		}
	}
	if testing.Testing() {
		if wd, err := os.Getwd(); err == nil && wd != "" {
			dir := wd
			for range 6 {
				for _, name := range names {
					for _, rel := range []string{
						filepath.Join("build", name),
						filepath.Join("tools", "winraw", "target", "release", name),
					} {
						cand := filepath.Join(dir, rel)
						if fi, serr := os.Stat(cand); serr == nil && !fi.IsDir() {
							return cand
						}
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
	path := findFastRAWUnixLib()
	if path == "" {
		return fastRAWBackend{}
	}
	lib, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil || lib == 0 {
		return fastRAWBackend{}
	}
	symVer, errV := purego.Dlsym(lib, "aicsiy_raw_abi_version")
	symDecode, errD := purego.Dlsym(lib, "aicsiy_raw_decode")
	symFree, errF := purego.Dlsym(lib, "aicsiy_raw_free")
	if errV != nil || errD != nil || errF != nil {
		return fastRAWBackend{}
	}
	var fnVer func() uint32
	var fnDecode func(uintptr, uintptr, uint8, *aicsiyRawOutput) int32
	var fnFree func(uintptr, uintptr)
	purego.RegisterFunc(&fnVer, symVer)
	purego.RegisterFunc(&fnDecode, symDecode)
	purego.RegisterFunc(&fnFree, symFree)

	var fnMemcpy func(dst, src, n uintptr) uintptr
	symMemcpy, errM := purego.Dlsym(purego.RTLD_DEFAULT, "memcpy")
	if errM != nil || symMemcpy == 0 {
		libcName := "libc.so.6"
		if runtime.GOOS == "darwin" {
			libcName = "/usr/lib/libSystem.B.dylib"
		}
		if libc, lerr := purego.Dlopen(libcName, purego.RTLD_LAZY); lerr == nil && libc != 0 {
			symMemcpy, errM = purego.Dlsym(libc, "memcpy")
		}
	}
	if errM != nil || symMemcpy == 0 {
		return fastRAWBackend{}
	}
	purego.RegisterFunc(&fnMemcpy, symMemcpy)

	ver := fnVer()
	be := fastRAWBackend{
		abiVer:   ver,
		decodeV1: fnDecode,
		freeV1:   fnFree,
		copyNativeBytes: func(dst []byte, src uintptr, n int) {
			if n <= 0 || len(dst) < n || src == 0 {
				return
			}
			fnMemcpy(uintptr(unsafe.Pointer(&dst[0])), src, uintptr(n))
		},
	}

	if be.abiVer >= aicsiyRawABIVersionV2 {
		sOpenFile, e1 := purego.Dlsym(lib, "aicsiy_raw_open_file")
		sOpenBytes, e2 := purego.Dlsym(lib, "aicsiy_raw_open_bytes")
		sDemosaic, e3 := purego.Dlsym(lib, "aicsiy_raw_demosaic_into")
		sClose, e4 := purego.Dlsym(lib, "aicsiy_raw_close")
		if e1 == nil && e2 == nil && e3 == nil && e4 == nil {
			be.ok = true
			var fnOpenFile func(uintptr, uintptr, uint8, *aicsiyRawMeta) uintptr
			var fnOpenBytes func(uintptr, uintptr, uint8, *aicsiyRawMeta) uintptr
			var fnDemosaic func(uintptr, uintptr, uintptr) int32
			var fnClose func(uintptr)
			purego.RegisterFunc(&fnOpenFile, sOpenFile)
			purego.RegisterFunc(&fnOpenBytes, sOpenBytes)
			purego.RegisterFunc(&fnDemosaic, sDemosaic)
			purego.RegisterFunc(&fnClose, sClose)
			be.openFileV2 = fnOpenFile
			be.openBytesV2 = fnOpenBytes
			be.demosaicIntoV2 = fnDemosaic
			be.closeHandle = fnClose

			if be.abiVer >= aicsiyRawABIVersionV3 {
				if sGamut, err := purego.Dlsym(lib, "aicsiy_raw_demosaic_into_gamut"); err == nil {
					var fnGamut func(uintptr, uintptr, uintptr, uint32) int32
					purego.RegisterFunc(&fnGamut, sGamut)
					be.demosaicGamutV3 = fnGamut
				}
				if s16, err := purego.Dlsym(lib, "aicsiy_raw_demosaic_16_into"); err == nil {
					var fn16 func(uintptr, uintptr, uintptr, uint32) int32
					purego.RegisterFunc(&fn16, s16)
					be.demosaic16V3 = fn16
				}
			}
			if be.abiVer >= aicsiyRawABIVersionV4 {
				sOF4, e1 := purego.Dlsym(lib, "aicsiy_raw_open_file_v4")
				sOB4, e2 := purego.Dlsym(lib, "aicsiy_raw_open_bytes_v4")
				sQD4, e3 := purego.Dlsym(lib, "aicsiy_raw_query_dims")
				sDM4, e4 := purego.Dlsym(lib, "aicsiy_raw_demosaic_v4")
				if e1 == nil && e2 == nil && e3 == nil && e4 == nil {
					var fnOF4 func(uintptr, uintptr, *uint32, *aicsiyRawMeta) uintptr
					var fnOB4 func(uintptr, uintptr, *uint32, *aicsiyRawMeta) uintptr
					var fnQD4 func(uintptr, uint8, *aicsiyRawMeta) int32
					var fnDM4 func(uintptr, uint8, uint32, uint32, uint32, *uint32, uintptr, uintptr) int32
					purego.RegisterFunc(&fnOF4, sOF4)
					purego.RegisterFunc(&fnOB4, sOB4)
					purego.RegisterFunc(&fnQD4, sQD4)
					purego.RegisterFunc(&fnDM4, sDM4)
					be.openFileV4 = fnOF4
					be.openBytesV4 = fnOB4
					be.queryDimsV4 = fnQD4
					be.demosaicV4 = fnDM4
				}
			}
		}
	}
	if !be.ok && be.abiVer >= aicsiyRawABIVersionV1 {
		be.ok = true
	}
	return be
}
