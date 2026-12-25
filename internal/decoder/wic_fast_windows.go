//go:build windows

package decoder

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"aicsiy/internal/radiance"
	"aicsiy/internal/wincom"

	"github.com/gen2brain/h265/heic"
)

var (
	wicPix32bppPRGBA = syscall.GUID{Data1: 0x3cc4a650, Data2: 0xa527, Data3: 0x4d37, Data4: [8]byte{0xa9, 0x16, 0x31, 0x42, 0xc7, 0xeb, 0xed, 0xba}}
	wicPix32bppRGBA  = syscall.GUID{Data1: 0xf5c7ad2d, Data2: 0x6a8d, Data3: 0x43dd, Data4: [8]byte{0xa7, 0xa8, 0xa2, 0x99, 0x35, 0x26, 0x1a, 0xe9}}
	wicPix32bppPBGRA = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x10}}
	wicPix32bppBGRA  = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x0f}}
	wicPix32bppBGR   = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x0e}}
	wicPix8bppGray         = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x08}}
	wicPix16bppGray        = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x0b}}
	wicPix64bppRGBA        = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x16}}
	wicPix128bppRGBAFloat  = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x19}}
	wicPix128bppPRGBAFloat = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x1a}}
	wicPix32bppCMYK        = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x1c}}
	wicPix32bppHDR10       = syscall.GUID{Data1: 0x9c215c5d, Data2: 0x1acc, Data3: 0x4f0e, Data4: [8]byte{0xa4, 0xbc, 0x70, 0xfb, 0x3a, 0xe8, 0xfd, 0x28}}
)

type wicJob struct {
	fn   func(factory uintptr)
	done chan struct{}
}

const wicErrComponentNotFound uint32 = 0x88982F50

var (
	wicPoolOnce    sync.Once
	wicJobs        chan wicJob
	wicAVIFMissing atomic.Bool
	wicHEICMissing atomic.Bool

	// wicStripPool reuses L3-cache-hot 24bpp strip scratch buffers to avoid multi-MB GC/page-fault churn.
	wicStripPool sync.Pool
)

func getStripBuf(n int) *[]byte {
	if v := wicStripPool.Get(); v != nil {
		bp := v.(*[]byte)
		if cap(*bp) >= n {
			*bp = (*bp)[:n]
			return bp
		}
	}
	b := make([]byte, n)
	return &b
}

func putStripBuf(bp *[]byte) {
	if bp != nil && cap(*bp) <= 24<<20 {
		wicStripPool.Put(bp)
	}
}

// withWICFactory executes fn on a persistent COM-initialized worker thread holding a cached
// IWICImagingFactory (eliminating per-image CoInitializeEx/CoCreateInstance/LockOSThread overhead).
func withWICFactory(fn func(factory uintptr)) {
	wicPoolOnce.Do(func() {
		workers := min(max(runtime.GOMAXPROCS(0)/2, 4), 6)
		wicJobs = make(chan wicJob, workers*2)
		for range workers {
			go wicWorkerLoop()
		}
	})
	done := make(chan struct{})
	wicJobs <- wicJob{fn: fn, done: done}
	<-done
}

func wicWorkerLoop() {
	runtime.LockOSThread()
	hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 0)
	if wincom.Failed(hr) && uint32(hr) != 0x80010106 {
		for job := range wicJobs {
			close(job.done)
		}
		return
	}
	var factory uintptr
	hr, _, _ = ole.NewProc("CoCreateInstance").Call(
		uintptr(unsafe.Pointer(&wicFactory)),
		0,
		1,
		uintptr(unsafe.Pointer(&iidWIC)),
		uintptr(unsafe.Pointer(&factory)),
	)
	if wincom.Failed(hr) || factory == 0 {
		for job := range wicJobs {
			close(job.done)
		}
		return
	}
	for job := range wicJobs {
		job.fn(factory)
		close(job.done)
	}
}

// walkISOBMFFHeaderBoxes walks top-level ISOBMFF boxes by size, skipping 'mdat' payloads so
// detection never scans megabytes of compressed bitstream bytes or triggers false marker hits.
func walkISOBMFFHeaderBoxes(data []byte, fn func(boxType string, payload []byte) bool) {
	size := uint64(len(data))
	var pos uint64
	for range 1024 {
		if pos+8 > size {
			return
		}
		boxSz := uint64(binary.BigEndian.Uint32(data[pos : pos+4]))
		boxTyp := string(data[pos+4 : pos+8])
		hdrLen := uint64(8)
		if boxSz == 1 {
			if pos+16 > size {
				return
			}
			boxSz = binary.BigEndian.Uint64(data[pos+8 : pos+16])
			hdrLen = 16
		} else if boxSz == 0 {
			boxSz = size - pos
		}
		if boxSz < hdrLen || boxSz > size-pos {
			return
		}
		if boxTyp != "mdat" && boxTyp != "free" && boxTyp != "skip" {
			if !fn(boxTyp, data[pos+hdrLen:pos+boxSz]) {
				return
			}
		}
		pos += boxSz
	}
}

func isHDRISOBMFF(data []byte) bool {
	hdr := false
	walkISOBMFFHeaderBoxes(data, func(boxType string, payload []byte) bool {
		if boxType != "meta" && boxType != "moov" {
			return true
		}
		if bytes.Contains(payload, []byte("tmap")) || bytes.Contains(payload, []byte("hdrgainmap")) || bytes.Contains(payload, []byte("urn:iso:std:iso:ts:21496")) {
			hdr = true
			return false
		}
		off := 0
		for off < len(payload) {
			idx := bytes.Index(payload[off:], []byte("nclx"))
			if idx < 0 {
				break
			}
			pos := off + idx + 4
			if pos+4 <= len(payload) {
				tr := binary.BigEndian.Uint16(payload[pos+2 : pos+4])
				if tr == 16 || tr == 18 {
					hdr = true
					return false
				}
			}
			off = pos
		}
		return true
	})
	return hdr
}

func isAnimatedISOBMFF(data []byte) bool {
	anim := false
	walkISOBMFFHeaderBoxes(data, func(boxType string, payload []byte) bool {
		if boxType == "moov" {
			anim = true
			return false
		}
		if boxType == "ftyp" && bytes.Contains(payload, []byte("avis")) {
			anim = true
			return false
		}
		return true
	})
	return anim
}

func canUseFastNative(data []byte, format Format) bool {
	if len(data) < 16 {
		return false
	}
	switch format {
	case FormatJPEG, FormatJXR:
		return true
	case FormatBMP:
		return len(data) >= 18 && data[0] == 'B' && data[1] == 'M'
	case FormatPNG:
		// Keep 16-bit and sub-8-bit/HDR PNGs on Go stdlib for full 16-bit precision.
		return len(data) >= 26 && data[24] == 8
	case FormatWebP:
		// Extended WebP advertises animation in the VP8X flags.
		return len(data) < 21 || string(data[12:16]) != "VP8X" || data[20]&0x02 == 0
	case FormatTIFF:
		return true
	case FormatHEIC:
		return !wicHEICMissing.Load() && !isAnimatedISOBMFF(data) && !isHDRISOBMFF(data)
	default:
		return false
	}
}

func canUseFastNativeThumb(data []byte, format Format) bool {
	if format == FormatAVIF {
		return !wicAVIFMissing.Load() && len(data) >= 16 && !isAnimatedISOBMFF(data) && !isHDRISOBMFF(data)
	}
	return canUseFastNative(data, format)
}

func isWICHighBitDepth(pf syscall.GUID) bool {
	// Most high-precision formats use the standard WIC GUID family.
	if pf.Data1 == wicPix48bppRGB.Data1 && pf.Data2 == wicPix48bppRGB.Data2 && pf.Data3 == wicPix48bppRGB.Data3 {
		tag := pf.Data4[7]
		return tag == 0x0b || tag >= 0x11
	}
	switch pf.Data1 {
	case 0xe605a384, 0xa1182111, 0x1562ff7c, 0x8c518e8e, // 48bpp BGR and 64bpp RGB/BGRA/PBGRA
		0x49ca140e, 0x356de33c, 0xe3fed78f, 0x58ad26c2, // extended fixed-point and float
		0x25238d72, 0x00de6b9a, 0x604e1bb5, 0x9c215c5d: // packed 10-bit
		return true
	}
	return false
}

func isWICCMYK(pf syscall.GUID) bool {
	if pf.Data1 == wicPix32bppCMYK.Data1 && pf.Data2 == wicPix32bppCMYK.Data2 && pf.Data3 == wicPix32bppCMYK.Data3 {
		tag := pf.Data4[7]
		return tag == 0x1c || tag == 0x1f || tag == 0x2c || tag == 0x2d
	}
	return false
}

func isWICFloatHDR(pf syscall.GUID) (bool, int) {
	if pf.Data1 == wicPix48bppRGB.Data1 && pf.Data2 == wicPix48bppRGB.Data2 && pf.Data3 == wicPix48bppRGB.Data3 {
		switch pf.Data4[7] {
		case 0x11, 0x18, 0x19, 0x1a, 0x1b, 0x1e, 0x3d, 0x3f, 0x41:
			return true, 32
		case 0x12, 0x13, 0x1d, 0x3a, 0x3b, 0x3e, 0x40, 0x42:
			return true, 16
		}
	}
	switch pf.Data1 {
	case 0xe3fed78f: // 96bppRGBFloat
		return true, 32
	case 0x49ca140e, 0x356de33c, 0x58ad26c2, 0x00de6b9a: // 48/64bpp fixed-point, 64bppPRGBAHalf, 32bppRGBA1010102XR
		return true, 16
	}
	return false, 0
}

func extractWICFrameICC(factory, frame uintptr) []byte {
	var count uint32
	if wincom.Failed(wincom.Call(frame, 9, 0, 0, uintptr(unsafe.Pointer(&count)))) || count == 0 {
		return nil
	}
	if count > 8 {
		count = 8
	}
	ctxs := make([]uintptr, count)
	created := 0
	defer func() {
		for i := 0; i < created; i++ {
			wincom.Release(ctxs[i])
		}
	}()
	for i := uint32(0); i < count; i++ {
		var cc uintptr
		if wincom.Failed(wincom.Call(factory, 15, uintptr(unsafe.Pointer(&cc)))) || cc == 0 {
			return nil
		}
		ctxs[i] = cc
		created++
	}
	var actual uint32
	if wincom.Failed(wincom.Call(frame, 9, uintptr(count), uintptr(unsafe.Pointer(&ctxs[0])), uintptr(unsafe.Pointer(&actual)))) {
		return nil
	}
	if actual > count {
		actual = count
	}
	const wicColorContextProfile = 1
	for i := uint32(0); i < actual; i++ {
		var typ uint32
		if wincom.Failed(wincom.Call(ctxs[i], 6, uintptr(unsafe.Pointer(&typ)))) || typ != wicColorContextProfile {
			continue
		}
		var cb uint32
		if wincom.Failed(wincom.Call(ctxs[i], 7, 0, 0, uintptr(unsafe.Pointer(&cb)))) || cb < 128 || cb > 16<<20 {
			continue
		}
		buf := make([]byte, cb)
		var got uint32
		if wincom.Failed(wincom.Call(ctxs[i], 7, uintptr(cb), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&got)))) || got < 128 {
			continue
		}
		return buf[:min(got, cb)]
	}
	return nil
}

// readJXRIFDMetadata reads EXIF Orientation (tag 274) and embedded ICC profile (tag 34675)
// from a JPEG XR (II\xBC\x01) TIFF-style IFD header without allocating.
func readJXRIFDMetadata(data []byte) (orient int, icc []byte) {
	if len(data) < 8 || data[0] != 'I' || data[1] != 'I' || data[2] != 0xBC || data[3] != 0x01 {
		return 1, nil
	}
	ifdOff := binary.LittleEndian.Uint32(data[4:8])
	return readTIFFIFDMetadata(data, binary.LittleEndian, ifdOff)
}

const maxGPUTextureDim = 12288
const maxGPUPixels = 64 << 20 // 64MP cap for safe VRAM usage across GPUs

func computeDisplayCap(w, h int) (dw, dh int, scaled bool) {
	if w <= 0 || h <= 0 {
		return w, h, false
	}
	scale := 1.0
	if w > maxGPUTextureDim {
		scale = min(scale, float64(maxGPUTextureDim)/float64(w))
	}
	if h > maxGPUTextureDim {
		scale = min(scale, float64(maxGPUTextureDim)/float64(h))
	}
	if uint64(w)*uint64(h) > maxGPUPixels {
		scale = min(scale, math.Sqrt(float64(maxGPUPixels)/(float64(w)*float64(h))))
	}
	if scale >= 0.999 {
		return w, h, false
	}
	dw = max(int(math.Round(float64(w)*scale)), 1)
	dh = max(int(math.Round(float64(h)*scale)), 1)
	return dw, dh, true
}

func withWICFrameIndexHR(data []byte, frameIdx uint32, fn func(factory, frame uintptr, frameCount uint32)) uintptr {
	defer runtime.KeepAlive(data)

	var createHR uintptr
	withWICFactory(func(factory uintptr) {
		var stream uintptr
		if wincom.Failed(wincom.Call(factory, 14, uintptr(unsafe.Pointer(&stream)))) {
			return
		}
		defer wincom.Release(stream)

		if wincom.Failed(wincom.Call(stream, 16, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))) {
			return
		}

		var dec uintptr
		createHR = wincom.Call(factory, 4, stream, 0, 0, uintptr(unsafe.Pointer(&dec)))
		if wincom.Failed(createHR) {
			return
		}
		defer wincom.Release(dec)

		var count uint32 = 1
		_ = wincom.Call(dec, 12, uintptr(unsafe.Pointer(&count)))
		if count == 0 {
			count = 1
		}
		if frameIdx >= count {
			return
		}

		var frame uintptr
		if wincom.Failed(wincom.Call(dec, 13, uintptr(frameIdx), uintptr(unsafe.Pointer(&frame)))) {
			return
		}
		defer wincom.Release(frame)
		fn(factory, frame, count)
	})
	return createHR
}

func withWICFrameIndex(data []byte, frameIdx uint32, fn func(factory, frame uintptr, frameCount uint32)) {
	_ = withWICFrameIndexHR(data, frameIdx, fn)
}

func withWICFrameFormat(data []byte, format Format, fn func(factory, frame uintptr)) {
	hr := withWICFrameIndexHR(data, 0, func(factory, frame uintptr, _ uint32) {
		fn(factory, frame)
	})
	if uint32(hr) == wicErrComponentNotFound {
		switch format {
		case FormatAVIF:
			wicAVIFMissing.Store(true)
		case FormatHEIC:
			wicHEICMissing.Store(true)
		}
	}
}

func withWICFrame(data []byte, fn func(factory, frame uintptr)) {
	withWICFrameIndex(data, 0, func(factory, frame uintptr, _ uint32) {
		fn(factory, frame)
	})
}

func withWICSDRFrame(data []byte, format Format, fn func(factory, frame uintptr, w, h int, pf syscall.GUID)) {
	if !canUseFastNative(data, format) {
		return
	}
	withWICFrame(data, func(factory, frame uintptr) {
		var w, h uint32
		if wincom.Failed(wincom.Call(frame, 3, uintptr(unsafe.Pointer(&w)), uintptr(unsafe.Pointer(&h)))) ||
			w == 0 || h == 0 || w > maxDecodeDim || h > maxDecodeDim || uint64(w)*uint64(h) > maxDecodePixels {
			return
		}

		var pf syscall.GUID
		if wincom.Failed(wincom.Call(frame, 4, uintptr(unsafe.Pointer(&pf)))) || isWICHighBitDepth(pf) {
			return
		}
		fn(factory, frame, int(w), int(h), pf)
	})
}

// decodeFastNativeRGBACapped decodes 8-bit SDR images via WIC, automatically streaming-scaling
// oversized images (>12288px or >64MP) through IWICBitmapScaler so GPU textures never fail or OOM.
func decodeFastNativeRGBACapped(data []byte, format Format) (out *image.RGBA, hasAlpha bool, channels, origW, origH int) {
	out, hasAlpha, channels, origW, origH, _ = decodeFastNativeRGBACappedOriented(data, format, 1)
	return
}

// decodeFastNativeFitProxyOriented decodes large (>4.5MP) 8-bit SDR images via WIC directly
// downscaled to <=maxSide through IWICBitmapScaler (Fant) for JPEG/JXR/BMP/TIFF (avoiding WebP/PNG
// multi-pass scaler pathologies) and fuses EXIF orientation in a single pass. Returns nil for small
// images, high-bit-depth/CMYK inputs, WebP/PNG, or extreme aspect ratios so callers decode cleanly.
func decodeFastNativeFitProxyOriented(data []byte, format Format, orient, maxSide int) (out *image.RGBA, hasAlpha bool, channels, origW, origH int, oriented bool) {
	if maxSide <= 0 || !canUseFastNative(data, format) || format == FormatWebP || format == FormatPNG {
		return nil, false, 0, 0, 0, false
	}
	withWICFrame(data, func(factory, frame uintptr) {
		var w, h uint32
		if wincom.Failed(wincom.Call(frame, 3, uintptr(unsafe.Pointer(&w)), uintptr(unsafe.Pointer(&h)))) ||
			w == 0 || h == 0 || w > maxDecodeDim || h > maxDecodeDim || uint64(w)*uint64(h) > maxDecodePixels {
			return
		}
		var pf syscall.GUID
		if wincom.Failed(wincom.Call(frame, 4, uintptr(unsafe.Pointer(&pf)))) || isWICHighBitDepth(pf) || isWICCMYK(pf) {
			return
		}
		iw, ih := int(w), int(h)
		if uint64(iw)*uint64(ih) <= fitProxyMinPixels || max(iw, ih) <= maxSide {
			return
		}
		scale := float64(maxSide) / float64(max(iw, ih))
		dw := max(int(math.Round(float64(iw)*scale)), 1)
		dh := max(int(math.Round(float64(ih)*scale)), 1)
		// Preserve full tiled rendering for extreme panoramas / tall webtoons / long screenshots.
		if min(dw, dh) < 512 && min(iw, ih) >= 512 {
			return
		}
		var scaler uintptr
		if wincom.Failed(wincom.Call(factory, 11, uintptr(unsafe.Pointer(&scaler)))) {
			return
		}
		defer wincom.Release(scaler)
		// WICBitmapInterpolationModeFant (3) unlocks native JPEG DCT downscale (~2x faster than full
		// decode) with proper area anti-aliasing and ~9x lower memory allocation.
		if wincom.Failed(wincom.Call(scaler, 8, frame, uintptr(dw), uintptr(dh), 3)) {
			return
		}
		rgba := copyWICSourceToRGBAOriented(factory, scaler, dw, dh, orient)
		if rgba == nil {
			return
		}
		origW, origH = iw, ih
		if orient >= 2 && orient <= 8 {
			oriented = true
			if orient >= 5 {
				origW, origH = origH, origW
			}
		}
		ch := 3
		alpha := false
		if pf == wicPix8bppGray {
			ch = 1
		} else if format != FormatJPEG && pf != wicPix24bppBGR && pf != wicPix24bppRGB && pf != wicPix32bppBGR {
			alpha = sampleAlphaGrid(rgba, rgba.Bounds())
			if alpha {
				ch = 4
			}
		}
		out, hasAlpha, channels = rgba, alpha, ch
	})
	return out, hasAlpha, channels, origW, origH, oriented
}

// decodeFastNativeRGBACappedOriented decodes 8-bit SDR images via WIC and fuses EXIF orientation
// (orient 2..8) directly while streaming unrotated sequential top-to-bottom strips from WIC into
// the single oriented destination *image.RGBA (1 single codec pass, zero second 92 MiB buffer,
// and immune to WIC's multi-pass re-decoding pathology under IWICBitmapFlipRotator).
func decodeFastNativeRGBACappedOriented(data []byte, format Format, orient int) (out *image.RGBA, hasAlpha bool, channels, origW, origH int, oriented bool) {
	if !canUseFastNative(data, format) {
		return nil, false, 0, 0, 0, false
	}
	if format == FormatHEIC {
		// Some Windows HEIF WIC codecs expose an 8-bit pixel format even for 10/12-bit HEIC sources,
		// silently truncating high-bit-depth SDR photos; fall back to pure-Go h265 when >8-bit.
		cfg, err := heic.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.ColorModel != color.NRGBAModel {
			return nil, false, 0, 0, 0, false
		}
	}
	withWICFrameFormat(data, format, func(factory, frame uintptr) {
		var w, h uint32
		if wincom.Failed(wincom.Call(frame, 3, uintptr(unsafe.Pointer(&w)), uintptr(unsafe.Pointer(&h)))) ||
			w == 0 || h == 0 || w > maxDecodeDim || h > maxDecodeDim || uint64(w)*uint64(h) > maxDecodePixels {
			return
		}
		var pf syscall.GUID
		if wincom.Failed(wincom.Call(frame, 4, uintptr(unsafe.Pointer(&pf)))) || isWICHighBitDepth(pf) {
			return
		}
		origW, origH = int(w), int(h)
		dw, dh, scaled := computeDisplayCap(int(w), int(h))
		// For tall screenshots / panoramas exceeding 12288px on one axis but <=64MP total pixels,
		// decode at full resolution so DrawRasterRegion renders razor-sharp 1:1 viewport tiles!
		if scaled && uint64(w)*uint64(h) <= maxGPUPixels {
			scaled = false
		}

		src := frame
		sw, sh := int(w), int(h)
		if scaled {
			var scaler uintptr
			if wincom.Failed(wincom.Call(factory, 11, uintptr(unsafe.Pointer(&scaler)))) {
				return
			}
			defer wincom.Release(scaler)
			if wincom.Failed(wincom.Call(scaler, 8, frame, uintptr(dw), uintptr(dh), 3)) {
				return
			}
			src = scaler
			sw, sh = dw, dh
		}

		var rgba *image.RGBA
		if scaled {
			rgba = copyWICSourceToRGBAOriented(factory, src, sw, sh, orient)
		} else {
			switch pf {
			case wicPix24bppBGR:
				rgba = copyWIC24StripToRGBAOriented(src, sw, sh, true, orient)
			case wicPix24bppRGB:
				rgba = copyWIC24StripToRGBAOriented(src, sw, sh, false, orient)
			case wicPix32bppPRGBA, wicPix32bppPBGRA, wicPix32bppBGRA, wicPix32bppRGBA, wicPix32bppBGR:
				rgba = copyWIC32ToRGBAOriented(src, sw, sh, pf, orient)
			default:
				rgba = copyWICSourceToRGBAOriented(factory, src, sw, sh, orient)
			}
		}
		if rgba == nil {
			return
		}
		if orient >= 2 && orient <= 8 {
			oriented = true
			if orient >= 5 {
				origW, origH = origH, origW
			}
		}

		ch := 3
		alpha := false
		if pf == wicPix8bppGray {
			ch = 1
		} else if format != FormatJPEG && pf != wicPix24bppBGR && pf != wicPix24bppRGB && pf != wicPix32bppBGR {
			alpha = sampleAlphaGrid(rgba, rgba.Bounds())
			if alpha {
				ch = 4
			}
		}
		out, hasAlpha, channels = rgba, alpha, ch
	})
	return out, hasAlpha, channels, origW, origH, oriented
}

// decodeFastNativePageRGBA decodes a specific 0-based page from a multi-page container (TIFF/ICO) via WIC.
func decodeFastNativePageRGBA(data []byte, page int) (out *image.RGBA, hasAlpha bool, channels, pageCount, origW, origH int) {
	out, hasAlpha, channels, pageCount, origW, origH, _ = decodeFastNativePageRGBAOriented(data, page, 1)
	return
}

// decodeFastNativePageRGBAOriented decodes a multi-page TIFF/ICO page via WIC with fused orientation.
func decodeFastNativePageRGBAOriented(data []byte, page, orient int) (out *image.RGBA, hasAlpha bool, channels, pageCount, origW, origH int, oriented bool) {
	if page < 0 || len(data) < 16 {
		return nil, false, 0, 0, 0, 0, false
	}
	withWICFrameIndex(data, uint32(page), func(factory, frame uintptr, count uint32) {
		pageCount = int(count)
		var w, h uint32
		if wincom.Failed(wincom.Call(frame, 3, uintptr(unsafe.Pointer(&w)), uintptr(unsafe.Pointer(&h)))) ||
			w == 0 || h == 0 || w > maxDecodeDim || h > maxDecodeDim || uint64(w)*uint64(h) > maxDecodePixels {
			return
		}
		var pf syscall.GUID
		if wincom.Failed(wincom.Call(frame, 4, uintptr(unsafe.Pointer(&pf)))) || isWICHighBitDepth(pf) {
			return
		}
		origW, origH = int(w), int(h)
		dw, dh, scaled := computeDisplayCap(int(w), int(h))
		// For tall screenshots / panoramas exceeding 12288px on one axis but <=64MP total pixels,
		// decode at full resolution so DrawRasterRegion renders razor-sharp 1:1 viewport tiles!
		if scaled && uint64(w)*uint64(h) <= maxGPUPixels {
			scaled = false
		}
		src := frame
		sw, sh := int(w), int(h)
		if scaled {
			var scaler uintptr
			if wincom.Failed(wincom.Call(factory, 11, uintptr(unsafe.Pointer(&scaler)))) {
				return
			}
			defer wincom.Release(scaler)
			if wincom.Failed(wincom.Call(scaler, 8, frame, uintptr(dw), uintptr(dh), 3)) {
				return
			}
			src = scaler
			sw, sh = dw, dh
		}
		rgba := copyWICSourceToRGBAOriented(factory, src, sw, sh, orient)
		if rgba == nil {
			return
		}
		if orient >= 2 && orient <= 8 {
			oriented = true
			if orient >= 5 {
				origW, origH = origH, origW
			}
		}
		ch := 3
		alpha := false
		if pf == wicPix8bppGray {
			ch = 1
		} else if pf != wicPix24bppBGR && pf != wicPix24bppRGB && pf != wicPix32bppBGR {
			alpha = sampleAlphaGrid(rgba, rgba.Bounds())
			if alpha {
				ch = 4
			}
		}
		out, hasAlpha, channels = rgba, alpha, ch
	})
	return out, hasAlpha, channels, pageCount, origW, origH, oriented
}

// decodeFastNativeRGBA decodes 8-bit SDR images through WIC into premultiplied RGBA.
func decodeFastNativeRGBA(data []byte, format Format) (out *image.RGBA, hasAlpha bool, channels int) {
	out, hasAlpha, channels, _, _ = decodeFastNativeRGBACapped(data, format)
	return out, hasAlpha, channels
}

// decodeFastNativePageCMYK decodes a CMYK TIFF page directly into raw *image.CMYK via WIC
// without letting WIC perform an unmanaged CMYK->RGB conversion, so radiance.ApplyCMYKICC /
// radiance.ConvertImageToSRGB can apply the embedded 4D CMYK ICC profile accurately.
func decodeFastNativePageCMYK(data []byte, page int) (out *image.CMYK, pageCount int) {
	if page < 0 || len(data) < 16 {
		return nil, 0
	}
	withWICFrameIndex(data, uint32(page), func(factory, frame uintptr, count uint32) {
		pageCount = int(count)
		var w, h uint32
		if wincom.Failed(wincom.Call(frame, 3, uintptr(unsafe.Pointer(&w)), uintptr(unsafe.Pointer(&h)))) ||
			w == 0 || h == 0 || w > maxDecodeDim || h > maxDecodeDim || uint64(w)*uint64(h) > maxDecodePixels {
			return
		}
		var pf syscall.GUID
		if wincom.Failed(wincom.Call(frame, 4, uintptr(unsafe.Pointer(&pf)))) {
			return
		}
		isCMYK := pf.Data1 == wicPix32bppCMYK.Data1 && pf.Data2 == wicPix32bppCMYK.Data2 && pf.Data3 == wicPix32bppCMYK.Data3 &&
			(pf.Data4[7] == 0x1c || pf.Data4[7] == 0x1f || pf.Data4[7] == 0x2c || pf.Data4[7] == 0x2d)
		if !isCMYK {
			return
		}
		src := frame
		if pf != wicPix32bppCMYK {
			var converter uintptr
			if wincom.Failed(wincom.Call(factory, 10, uintptr(unsafe.Pointer(&converter)))) {
				return
			}
			defer wincom.Release(converter)
			if wincom.Failed(wincom.Call(converter, 8, frame, uintptr(unsafe.Pointer(&wicPix32bppCMYK)), 0, 0, 0, 0)) {
				return
			}
			src = converter
		}
		img := image.NewCMYK(image.Rect(0, 0, int(w), int(h)))
		if wincom.Failed(wincom.Call(src, 7, 0, uintptr(img.Stride), uintptr(len(img.Pix)), uintptr(unsafe.Pointer(&img.Pix[0])))) {
			return
		}
		out = img
	})
	return out, pageCount
}

// decodeFastNativePageHighDepth decodes a 16-bit integer (*image.Gray16 / *image.NRGBA64)
// or 16/32-bit float (*radiance.Image) multi-page TIFF page via WIC when pure-Go x/image/tiff
// does not support the pixel format or compression.
func decodeFastNativePageHighDepth(data []byte, page int) (out image.Image, pageCount int) {
	if page < 0 || len(data) < 16 {
		return nil, 0
	}
	withWICFrameIndex(data, uint32(page), func(factory, frame uintptr, count uint32) {
		pageCount = int(count)
		var w, h uint32
		if wincom.Failed(wincom.Call(frame, 3, uintptr(unsafe.Pointer(&w)), uintptr(unsafe.Pointer(&h)))) ||
			w == 0 || h == 0 || w > maxDecodeDim || h > maxDecodeDim || uint64(w)*uint64(h) > maxDecodePixels {
			return
		}
		var pf syscall.GUID
		if wincom.Failed(wincom.Call(frame, 4, uintptr(unsafe.Pointer(&pf)))) {
			return
		}
		if isFloat, depth := isWICFloatHDR(pf); isFloat {
			out = copyWICFrameToRadiance(factory, frame, int(w), int(h), pf, depth)
			return
		}
		if isWICHighBitDepth(pf) && !isWICCMYK(pf) {
			if pf == wicPix16bppGray {
				out = copyWICFrameToGray16(frame, int(w), int(h))
			} else {
				out = copyWICFrameToNRGBA64(factory, frame, int(w), int(h), pf)
			}
		}
	})
	return out, pageCount
}

// decodeFastNativePageNRGBA decodes a specific 0-based page from a multi-page container (e.g. TIFF)
// via WIC into uncapped straight-alpha *image.NRGBA for lossless full-resolution export.
func decodeFastNativePageNRGBA(data []byte, page int) (out *image.NRGBA) {
	if page < 0 || len(data) < 16 {
		return nil
	}
	withWICFrameIndex(data, uint32(page), func(factory, frame uintptr, _ uint32) {
		var w, h uint32
		if wincom.Failed(wincom.Call(frame, 3, uintptr(unsafe.Pointer(&w)), uintptr(unsafe.Pointer(&h)))) ||
			w == 0 || h == 0 || w > maxDecodeDim || h > maxDecodeDim || uint64(w)*uint64(h) > maxDecodePixels {
			return
		}
		var pf syscall.GUID
		if wincom.Failed(wincom.Call(frame, 4, uintptr(unsafe.Pointer(&pf)))) || isWICHighBitDepth(pf) {
			return
		}
		out = copyWICFrameToNRGBA(factory, frame, int(w), int(h), pf)
	})
	return out
}

func copyWICFrameToNRGBA(factory, frame uintptr, w, h int, pf syscall.GUID) *image.NRGBA {
	src := frame
	switch pf {
	case wicPix24bppBGR, wicPix24bppRGB:
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		if copyWIC24Strips(context.Background(), src, img.Pix, w, h, (w*3+3)&^3, img.Stride, pf == wicPix24bppBGR) {
			return img
		}
		return nil
	case wicPix32bppRGBA, wicPix32bppBGRA, wicPix32bppBGR:
	default:
		var converter uintptr
		if wincom.Failed(wincom.Call(factory, 10, uintptr(unsafe.Pointer(&converter)))) {
			return nil
		}
		defer wincom.Release(converter)
		pf = wicPix32bppRGBA
		if wincom.Failed(wincom.Call(converter, 8, src, uintptr(unsafe.Pointer(&wicPix32bppRGBA)), 0, 0, 0, 0)) {
			pf = wicPix32bppBGRA
			if wincom.Failed(wincom.Call(converter, 8, src, uintptr(unsafe.Pointer(&wicPix32bppBGRA)), 0, 0, 0, 0)) {
				return nil
			}
		}
		src = converter
	}

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	if wincom.Failed(wincom.Call(src, 7, 0, uintptr(img.Stride), uintptr(len(img.Pix)), uintptr(unsafe.Pointer(&img.Pix[0])))) {
		return nil
	}
	if pf != wicPix32bppRGBA {
		swapWICRedBlue(img.Pix, img.Stride, h, pf == wicPix32bppBGR)
	}
	return img
}

// decodeFastNativeNRGBA decodes 8-bit SDR images through WIC into straight-alpha NRGBA.
func decodeFastNativeNRGBA(data []byte, format Format) (out *image.NRGBA) {
	if format == FormatPNG {
		if _, transfer := radiance.PNGColor(data); transfer == 16 || transfer == 18 || hasPNGacTL(data) {
			return nil
		}
	}
	withWICSDRFrame(data, format, func(factory, frame uintptr, w, h int, pf syscall.GUID) {
		if format == FormatHEIC {
			// Some WIC codecs expose an 8-bit pixel format for higher-depth HEIF sources.
			cfg, err := heic.DecodeConfig(bytes.NewReader(data))
			if err != nil || cfg.ColorModel != color.NRGBAModel {
				return
			}
		}
		out = copyWICFrameToNRGBA(factory, frame, w, h, pf)
	})
	return out
}

// decodeThumbFastNative decodes and scales SDR thumbnails inside WIC using Fant area averaging
// for JPEG/JXR and single-shot CopyPixels + parallel MakePreview for formats where IWICBitmapScaler
// triggers multi-pass codec re-decoding (WebP/PNG/TIFF/BMP/HEIC/AVIF).
func decodeThumbFastNative(data []byte, format Format, maxSide, fallbackOrient int) *image.NRGBA {
	if maxSide <= 0 || !canUseFastNativeThumb(data, format) {
		return nil
	}
	if (format == FormatJPEG || format == FormatTIFF || format == FormatJXR) && hasEmbeddedCMYKICC(data) {
		return nil
	}
	var rgba *image.RGBA
	var preview *image.NRGBA
	withWICFrameFormat(data, format, func(factory, frame uintptr) {
		var sw, sh uint32
		if wincom.Failed(wincom.Call(frame, 3, uintptr(unsafe.Pointer(&sw)), uintptr(unsafe.Pointer(&sh)))) ||
			sw == 0 || sh == 0 || sw > maxDecodeDim || sh > maxDecodeDim || uint64(sw)*uint64(sh) > maxDecodePixels {
			return
		}
		var pf syscall.GUID
		if !wincom.Failed(wincom.Call(frame, 4, uintptr(unsafe.Pointer(&pf)))) {
			if isFloat, _ := isWICFloatHDR(pf); isFloat || isWICCMYK(pf) || pf == wicPix32bppHDR10 {
				// Let HDR float/half, HDR10, and CMYK sources fall through to color-managed / tone-mapped decode.
				return
			}
		}

		if format == FormatJPEG || format == FormatJXR || format == FormatTIFF {
			var thumbSrc uintptr
			if !wincom.Failed(wincom.Call(frame, 10, uintptr(unsafe.Pointer(&thumbSrc)))) && thumbSrc != 0 {
				defer wincom.Release(thumbSrc)
				var tw, th uint32
				if !wincom.Failed(wincom.Call(thumbSrc, 3, uintptr(unsafe.Pointer(&tw)), uintptr(unsafe.Pointer(&th)))) && tw >= 80 && th >= 80 {
					mainAspect := float64(sw) / float64(sh)
					thumbAspect := float64(tw) / float64(th)
					if math.Abs(mainAspect-thumbAspect)/max(mainAspect, 0.01) < 0.06 &&
						(uint64(tw)*uint64(th)*4 <= uint64(sw)*uint64(sh) || (int(tw) <= maxSide*4 && int(th) <= maxSide*4)) {
						rgba = scaleWICThumbnailDirect(factory, thumbSrc, int(tw), int(th), maxSide)
					}
				}
			}
		}
		if rgba == nil {
			if format == FormatJPEG || format == FormatJXR {
				rgba = scaleWICThumbnailDirect(factory, frame, int(sw), int(sh), maxSide)
			} else {
				preview = copyAndDownsampleWICThumb(factory, frame, int(sw), int(sh), pf, maxSide)
			}
		}
	})
	if preview == nil && rgba == nil {
		return nil
	}
	o := 0
	if format == FormatJXR {
		o, _ = readJXRIFDMetadata(data)
		if o <= 1 && fallbackOrient > 1 {
			o = fallbackOrient
		}
	} else if format != FormatHEIC && format != FormatAVIF {
		o = readEXIFOrientation(data)
		if o <= 1 && fallbackOrient > 1 {
			o = fallbackOrient
		}
	}
	if preview != nil {
		if o > 1 {
			return orientToNRGBA(preview, o)
		}
		return preview
	}
	return orientToNRGBA(rgba, o)
}

func scaleWICThumbnailDirect(factory, src uintptr, sw, sh, maxSide int) *image.RGBA {
	if sw <= maxSide && sh <= maxSide {
		return copyWICSourceToRGBA(factory, src, sw, sh)
	}
	dw, dh := maxSide, maxSide
	if sw >= sh {
		dh = max(int(math.Round(float64(sh)*float64(maxSide)/float64(sw))), 1)
	} else {
		dw = max(int(math.Round(float64(sw)*float64(maxSide)/float64(sh))), 1)
	}
	var scaler uintptr
	if !wincom.Failed(wincom.Call(factory, 11, uintptr(unsafe.Pointer(&scaler)))) {
		defer wincom.Release(scaler)
		// WICBitmapInterpolationModeFant (3) provides area antialiasing.
		if !wincom.Failed(wincom.Call(scaler, 8, src, uintptr(dw), uintptr(dh), 3)) {
			return copyWICSourceToRGBA(factory, scaler, dw, dh)
		}
	}
	return copyWICSourceToRGBA(factory, src, sw, sh)
}

// copyAndDownsampleWICThumb streams sequential <=6 MiB strips from WIC into a pooled buffer and
// downsamples directly to <=maxSide *image.NRGBA, avoiding both IWICBitmapScaler's multi-pass stalls
// and the old 64 MiB (16MP) full-frame buffer cliff while keeping 100% wicStripPool reuse.
func copyAndDownsampleWICThumb(factory, frame uintptr, sw, sh int, pf syscall.GUID, maxSide int) *image.NRGBA {
	if sw <= 0 || sh <= 0 || sw > maxDecodeDim || sh > maxDecodeDim || uint64(sw)*uint64(sh) > maxDecodePixels {
		return nil
	}
	if sw <= maxSide && sh <= maxSide {
		if rgba := copyWICSourceToRGBA(factory, frame, sw, sh); rgba != nil {
			return orientToNRGBA(rgba, 1)
		}
		return nil
	}

	src := frame
	srcPF := pf
	is24 := false
	isBGR24 := false
	var rowBytes int

	switch pf {
	case wicPix24bppBGR, wicPix24bppRGB:
		is24 = true
		isBGR24 = pf == wicPix24bppBGR
		rowBytes = (sw*3 + 3) &^ 3
	case wicPix32bppBGRA, wicPix32bppRGBA, wicPix32bppPBGRA, wicPix32bppPRGBA, wicPix32bppBGR:
		rowBytes = sw * 4
	default:
		var converter uintptr
		if wincom.Failed(wincom.Call(factory, 10, uintptr(unsafe.Pointer(&converter)))) {
			return nil
		}
		defer wincom.Release(converter)
		srcPF = wicPix32bppBGRA
		if wincom.Failed(wincom.Call(converter, 8, frame, uintptr(unsafe.Pointer(&wicPix32bppBGRA)), 0, 0, 0, 0)) {
			srcPF = wicPix32bppPBGRA
			if wincom.Failed(wincom.Call(converter, 8, frame, uintptr(unsafe.Pointer(&wicPix32bppPBGRA)), 0, 0, 0, 0)) {
				return nil
			}
		}
		src = converter
		rowBytes = sw * 4
	}
	if rowBytes <= 0 {
		return nil
	}

	const maxStripBytes = 6 << 20 // always fits inside wicStripPool (<=24 MiB)
	if uint64(rowBytes)*uint64(sh) <= maxStripBytes {
		total := rowBytes * sh
		bp := getStripBuf(total)
		defer putStripBuf(bp)
		buf := (*bp)[:total]
		if wincom.Failed(wincom.Call(src, 7, 0, uintptr(rowBytes), uintptr(total), uintptr(unsafe.Pointer(&buf[0])))) {
			return nil
		}
		if is24 {
			return downsamplePacked24ToNRGBA(buf, sw, sh, rowBytes, isBGR24, maxSide)
		}
		return downsamplePacked32ToNRGBA(buf, sw, sh, rowBytes, srcPF, maxSide)
	}

	return copyAndDownsampleWICThumbStriped(src, sw, sh, rowBytes, is24, isBGR24, srcPF, maxSide, maxStripBytes)
}

func copyAndDownsampleWICThumbStriped(src uintptr, sw, sh, rowBytes int, is24, isBGR24 bool, pf syscall.GUID, maxSide, maxStripBytes int) *image.NRGBA {
	dw, dh := maxSide, maxSide
	if sw >= sh {
		dh = max(int(math.Round(float64(sh)*float64(maxSide)/float64(sw))), 1)
	} else {
		dw = max(int(math.Round(float64(sw)*float64(maxSide)/float64(sh))), 1)
	}
	ratio := math.Max(float64(sw)/float64(dw), float64(sh)/float64(dh))
	k := min(max(int(math.Ceil(ratio)), 1), 4)
	fx, fy := float64(sw)/float64(dw), float64(sh)/float64(dh)
	pixStride := 4
	if is24 {
		pixStride = 3
	}
	cols := make([]int, dw*k)
	for ox := 0; ox < dw; ox++ {
		for i := 0; i < k; i++ {
			x := int((float64(ox) + (float64(i)+0.5)/float64(k)) * fx)
			cols[ox*k+i] = min(x, sw-1) * pixStride
		}
	}
	// Precompute source row indices for every output row oy and sub-sample j.
	sampleY := make([]int, dh*k)
	for oy := 0; oy < dh; oy++ {
		for j := 0; j < k; j++ {
			y := int((float64(oy) + (float64(j)+0.5)/float64(k)) * fy)
			sampleY[oy*k+j] = min(y, sh-1)
		}
	}

	stripRows := min(sh, max(1, maxStripBytes/rowBytes))
	bp := getStripBuf(rowBytes * stripRows)
	defer putStripBuf(bp)

	acc := make([]uint32, dw*dh*4)
	isBGR32 := pf == wicPix32bppBGRA || pf == wicPix32bppPBGRA || pf == wicPix32bppBGR
	isPremul := pf == wicPix32bppPRGBA || pf == wicPix32bppPBGRA
	isOpaque := is24 || pf == wicPix32bppBGR

	// Track which output rows touch the current strip [sy0, sy1) monotonically.
	oyCursor := 0
	for sy0 := 0; sy0 < sh; sy0 += stripRows {
		rows := min(stripRows, sh-sy0)
		sy1 := sy0 + rows
		// Advance cursor past output rows whose last sample row is already < sy0.
		for oyCursor < dh && sampleY[oyCursor*k+k-1] < sy0 {
			oyCursor++
		}
		if oyCursor >= dh {
			break
		}
		// Copy sequential strip from WIC (always top-to-bottom so streaming codecs never seek).
		strip := (*bp)[:rowBytes*rows]
		rect := [4]int32{0, int32(sy0), int32(sw), int32(rows)}
		if wincom.Failed(wincom.Call(src, 7, uintptr(unsafe.Pointer(&rect)), uintptr(rowBytes), uintptr(len(strip)), uintptr(unsafe.Pointer(&strip[0])))) {
			return nil
		}
		oyEnd := oyCursor
		for oyEnd < dh && sampleY[oyEnd*k] < sy1 {
			oyEnd++
		}
		if oyEnd <= oyCursor {
			continue
		}
		process := func(idx0, idx1 int) {
			for oy := oyCursor + idx0; oy < oyCursor+idx1; oy++ {
				aRow := acc[oy*dw*4 : (oy+1)*dw*4]
				for j := 0; j < k; j++ {
					y := sampleY[oy*k+j]
					if y < sy0 || y >= sy1 {
						continue
					}
					rb := (y - sy0) * rowBytes
					if is24 {
						for ox := 0; ox < dw; ox++ {
							var sr, sg, sb uint32
							for _, coff := range cols[ox*k : ox*k+k] {
								off := rb + coff
								if isBGR24 {
									sb += uint32(strip[off+0])
									sg += uint32(strip[off+1])
									sr += uint32(strip[off+2])
								} else {
									sr += uint32(strip[off+0])
									sg += uint32(strip[off+1])
									sb += uint32(strip[off+2])
								}
							}
							o := ox * 4
							aRow[o+0] += sr
							aRow[o+1] += sg
							aRow[o+2] += sb
						}
					} else {
						for ox := 0; ox < dw; ox++ {
							var sr, sg, sb, sa uint32
							for _, coff := range cols[ox*k : ox*k+k] {
								off := rb + coff
								r, g, b := uint32(strip[off+0]), uint32(strip[off+1]), uint32(strip[off+2])
								if isBGR32 {
									r, b = b, r
								}
								if isOpaque {
									sr += r
									sg += g
									sb += b
									continue
								}
								a := uint32(strip[off+3])
								if isPremul {
									sr += r
									sg += g
									sb += b
								} else {
									sr += r * a
									sg += g * a
									sb += b * a
								}
								sa += a
							}
							o := ox * 4
							aRow[o+0] += sr
							aRow[o+1] += sg
							aRow[o+2] += sb
							aRow[o+3] += sa
						}
					}
				}
			}
		}
		nRows := oyEnd - oyCursor
		if nRows*dw >= 32768 {
			runRowsRange(nRows, process)
		} else {
			process(0, nRows)
		}
	}

	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	nSamples := uint32(k * k)
	for oy := 0; oy < dh; oy++ {
		aRow := acc[oy*dw*4 : (oy+1)*dw*4]
		dRow := dst.Pix[oy*dst.Stride : oy*dst.Stride+dw*4]
		for ox := 0; ox < dw; ox++ {
			o := ox * 4
			sr, sg, sb, sa := aRow[o+0], aRow[o+1], aRow[o+2], aRow[o+3]
			if isOpaque {
				dRow[o+0] = uint8((sr + nSamples/2) / nSamples)
				dRow[o+1] = uint8((sg + nSamples/2) / nSamples)
				dRow[o+2] = uint8((sb + nSamples/2) / nSamples)
				dRow[o+3] = 255
				continue
			}
			if sa == 0 {
				continue
			}
			if isPremul {
				dRow[o+0] = uint8(min((sr*255+sa/2)/sa, 255))
				dRow[o+1] = uint8(min((sg*255+sa/2)/sa, 255))
				dRow[o+2] = uint8(min((sb*255+sa/2)/sa, 255))
			} else {
				dRow[o+0] = uint8(min((sr+sa/2)/sa, 255))
				dRow[o+1] = uint8(min((sg+sa/2)/sa, 255))
				dRow[o+2] = uint8(min((sb+sa/2)/sa, 255))
			}
			dRow[o+3] = uint8((sa + nSamples/2) / nSamples)
		}
	}
	return dst
}

func downsamplePacked24ToNRGBA(buf []byte, sw, sh, stride int, isBGR bool, maxSide int) *image.NRGBA {
	dw, dh := maxSide, maxSide
	if sw >= sh {
		dh = max(int(math.Round(float64(sh)*float64(maxSide)/float64(sw))), 1)
	} else {
		dw = max(int(math.Round(float64(sw)*float64(maxSide)/float64(sh))), 1)
	}
	ratio := math.Max(float64(sw)/float64(dw), float64(sh)/float64(dh))
	k := min(max(int(math.Ceil(ratio)), 1), 4)
	fx, fy := float64(sw)/float64(dw), float64(sh)/float64(dh)
	cols := make([]int, dw*k)
	for ox := 0; ox < dw; ox++ {
		for i := 0; i < k; i++ {
			x := int((float64(ox) + (float64(i)+0.5)/float64(k)) * fx)
			cols[ox*k+i] = min(x, sw-1) * 3
		}
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	nSamples := uint32(k * k)
	process := func(y0, y1 int) {
		var rows [4]int
		for oy := y0; oy < y1; oy++ {
			for j := 0; j < k; j++ {
				y := int((float64(oy) + (float64(j)+0.5)/float64(k)) * fy)
				rows[j] = min(y, sh-1) * stride
			}
			dRow := dst.Pix[oy*dst.Stride : oy*dst.Stride+dw*4]
			for ox := 0; ox < dw; ox++ {
				var sr, sg, sb uint32
				cSlice := cols[ox*k : ox*k+k]
				for j := 0; j < k; j++ {
					rb := rows[j]
					for _, coff := range cSlice {
						off := rb + coff
						if isBGR {
							sb += uint32(buf[off+0])
							sg += uint32(buf[off+1])
							sr += uint32(buf[off+2])
						} else {
							sr += uint32(buf[off+0])
							sg += uint32(buf[off+1])
							sb += uint32(buf[off+2])
						}
					}
				}
				o := ox * 4
				dRow[o+0] = uint8((sr + nSamples/2) / nSamples)
				dRow[o+1] = uint8((sg + nSamples/2) / nSamples)
				dRow[o+2] = uint8((sb + nSamples/2) / nSamples)
				dRow[o+3] = 255
			}
		}
	}
	if dw*dh >= 32768 {
		runRowsRange(dh, process)
	} else {
		process(0, dh)
	}
	return dst
}

func downsamplePacked32ToNRGBA(buf []byte, sw, sh, stride int, pf syscall.GUID, maxSide int) *image.NRGBA {
	dw, dh := maxSide, maxSide
	if sw >= sh {
		dh = max(int(math.Round(float64(sh)*float64(maxSide)/float64(sw))), 1)
	} else {
		dw = max(int(math.Round(float64(sw)*float64(maxSide)/float64(sh))), 1)
	}
	ratio := math.Max(float64(sw)/float64(dw), float64(sh)/float64(dh))
	k := min(max(int(math.Ceil(ratio)), 1), 4)
	fx, fy := float64(sw)/float64(dw), float64(sh)/float64(dh)
	cols := make([]int, dw*k)
	for ox := 0; ox < dw; ox++ {
		for i := 0; i < k; i++ {
			x := int((float64(ox) + (float64(i)+0.5)/float64(k)) * fx)
			cols[ox*k+i] = min(x, sw-1) * 4
		}
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	nSamples := uint32(k * k)
	isBGR := pf == wicPix32bppBGRA || pf == wicPix32bppPBGRA || pf == wicPix32bppBGR
	isPremul := pf == wicPix32bppPRGBA || pf == wicPix32bppPBGRA
	isOpaque := pf == wicPix32bppBGR
	process := func(y0, y1 int) {
		var rows [4]int
		for oy := y0; oy < y1; oy++ {
			for j := 0; j < k; j++ {
				y := int((float64(oy) + (float64(j)+0.5)/float64(k)) * fy)
				rows[j] = min(y, sh-1) * stride
			}
			dRow := dst.Pix[oy*dst.Stride : oy*dst.Stride+dw*4]
			for ox := 0; ox < dw; ox++ {
				var sr, sg, sb, sa uint32
				cSlice := cols[ox*k : ox*k+k]
				for j := 0; j < k; j++ {
					rb := rows[j]
					for _, coff := range cSlice {
						off := rb + coff
						r, g, b := uint32(buf[off+0]), uint32(buf[off+1]), uint32(buf[off+2])
						if isBGR {
							r, b = b, r
						}
						if isOpaque {
							sr += r
							sg += g
							sb += b
							sa += 255
							continue
						}
						a := uint32(buf[off+3])
						if isPremul {
							sr += r
							sg += g
							sb += b
						} else {
							sr += r * a
							sg += g * a
							sb += b * a
						}
						sa += a
					}
				}
				o := ox * 4
				if sa == 0 {
					clear(dRow[o : o+4])
					continue
				}
				if isOpaque {
					dRow[o+0] = uint8((sr + nSamples/2) / nSamples)
					dRow[o+1] = uint8((sg + nSamples/2) / nSamples)
					dRow[o+2] = uint8((sb + nSamples/2) / nSamples)
					dRow[o+3] = 255
					continue
				}
				if isPremul {
					dRow[o+0] = uint8(min((sr*255+sa/2)/sa, 255))
					dRow[o+1] = uint8(min((sg*255+sa/2)/sa, 255))
					dRow[o+2] = uint8(min((sb*255+sa/2)/sa, 255))
				} else {
					dRow[o+0] = uint8(min((sr+sa/2)/sa, 255))
					dRow[o+1] = uint8(min((sg+sa/2)/sa, 255))
					dRow[o+2] = uint8(min((sb+sa/2)/sa, 255))
				}
				dRow[o+3] = uint8((sa + nSamples/2) / nSamples)
			}
		}
	}
	if dw*dh >= 32768 {
		runRowsRange(dh, process)
	} else {
		process(0, dh)
	}
	return dst
}

func copyWIC24StripToRGBA(frame uintptr, w, h int, isBGR bool) *image.RGBA {
	return copyWIC24StripToRGBAOriented(frame, w, h, isBGR, 1)
}

func copyWIC24StripToRGBAOriented(frame uintptr, w, h int, isBGR bool, orient int) *image.RGBA {
	if orient < 1 || orient > 8 {
		orient = 1
	}
	dw, dh := w, h
	if orient >= 5 {
		dw, dh = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, dw, dh))
	if orient == 1 {
		if !copyWIC24Strips(context.Background(), frame, out.Pix, w, h, (w*3+3)&^3, out.Stride, isBGR) {
			return nil
		}
		return out
	}
	if !copyWIC24StripsOriented(context.Background(), frame, out.Pix, w, h, (w*3+3)&^3, out.Stride, isBGR, orient) {
		return nil
	}
	return out
}

// copyWIC24StripsOriented streams sequential top-to-bottom 24bpp strips from an unrotated WIC
// frame (1 single codec pass) and overlaps COM CopyPixels with parallel oriented RGB24->RGBA32
// unpacking directly into the rotated/flipped destination buffer (zero second 92 MiB buffer).
func copyWIC24StripsOriented(ctx context.Context, src uintptr, dstPix []byte, sw, sh, rowBytes, dstStride int, isBGR bool, orient int) bool {
	stripRows := min(sh, max(1, min(256, (6<<20)/max(rowBytes, 1))))
	size := rowBytes * stripRows
	bp0 := getStripBuf(size)
	defer putStripBuf(bp0)
	bp1 := bp0
	if sh > stripRows {
		bp1 = getStripBuf(size)
		defer putStripBuf(bp1)
	}
	var wg sync.WaitGroup
	defer wg.Wait()

	bp, next := bp0, bp1
	for y := 0; y < sh; y += stripRows {
		if ctx.Err() != nil {
			return false
		}
		rows := min(stripRows, sh-y)
		strip := (*bp)[:rowBytes*rows]
		rect := [4]int32{0, int32(y), int32(sw), int32(rows)}
		if wincom.Failed(wincom.Call(src, 7, uintptr(unsafe.Pointer(&rect)), uintptr(rowBytes), uintptr(len(strip)), uintptr(unsafe.Pointer(&strip[0])))) {
			return false
		}
		wg.Wait()
		if ctx.Err() != nil {
			return false
		}
		yBase := y
		if y+rows == sh {
			unpack24StripOriented(strip, dstPix, sw, sh, yBase, rows, rowBytes, dstStride, isBGR, orient)
			break
		}
		wg.Go(func() { unpack24StripOriented(strip, dstPix, sw, sh, yBase, rows, rowBytes, dstStride, isBGR, orient) })
		bp, next = next, bp
	}
	return ctx.Err() == nil
}

func unpack24StripOriented(strip, dstPix []byte, sw, sh, yBase, rows, srcStride, dstStride int, isBGR bool, orient int) {
	if sw <= 0 || sh <= 0 || rows <= 0 {
		return
	}
	if orient <= 4 {
		runRowsRange(rows, func(y0, y1 int) {
			for ly := y0; ly < y1; ly++ {
				src := strip[ly*srcStride : ly*srcStride+sw*3]
				dy := yBase + ly
				if orient == 3 || orient == 4 {
					dy = sh - 1 - dy
				}
				dst := dstPix[dy*dstStride : dy*dstStride+sw*4]
				_ = src[sw*3-1]
				_ = dst[sw*4-1]
				if orient == 2 || orient == 3 {
					// Horizontal mirror: write forward into dst for write-combining, read backward from src.
					si := (sw - 1) * 3
					if isBGR {
						for di := 0; di < sw*4; di += 4 {
							v := uint32(src[si+2]) | uint32(src[si+1])<<8 | uint32(src[si+0])<<16 | 0xFF000000
							binary.LittleEndian.PutUint32(dst[di:], v)
							si -= 3
						}
					} else {
						for di := 0; di < sw*4; di += 4 {
							v := uint32(src[si+0]) | uint32(src[si+1])<<8 | uint32(src[si+2])<<16 | 0xFF000000
							binary.LittleEndian.PutUint32(dst[di:], v)
							si -= 3
						}
					}
				} else {
					// orient == 4 (vertical flip only): forward read & write.
					si := 0
					if isBGR {
						for di := 0; di < sw*4; di += 4 {
							v := uint32(src[si+2]) | uint32(src[si+1])<<8 | uint32(src[si+0])<<16 | 0xFF000000
							binary.LittleEndian.PutUint32(dst[di:], v)
							si += 3
						}
					} else {
						for di := 0; di < sw*4; di += 4 {
							v := uint32(src[si+0]) | uint32(src[si+1])<<8 | uint32(src[si+2])<<16 | 0xFF000000
							binary.LittleEndian.PutUint32(dst[di:], v)
							si += 3
						}
					}
				}
			}
		})
		return
	}

	// orient 5..8 (transposed): source strip [yBase, yBase+rows) maps to contiguous destination
	// column range [dxStart, dxEnd) across destination rows dy in [0, sw).
	// 32x32 L1-cache tiling with sequential inner dx writes eliminates cache-line thrashing.
	const tile = 32
	var dxStart, dxEnd int
	flipX := orient == 6 || orient == 7 // dx = sh - 1 - (yBase + ly)
	flipY := orient == 7 || orient == 8 // dy = sw - 1 - sx
	if flipX {
		dxStart = sh - yBase - rows
		dxEnd = sh - yBase
	} else {
		dxStart = yBase
		dxEnd = yBase + rows
	}

	// Partition destination rows dy in [0, sw) across workers on tile boundaries.
	workers := min(runtime.GOMAXPROCS(0), max(1, (sw*rows)/(64*1024)))
	runBands := func(fn func(dy0, dy1 int)) {
		if workers <= 1 {
			fn(0, sw)
			return
		}
		chunk := (sw + workers - 1) / workers
		chunk = ((chunk + tile - 1) / tile) * tile
		var wg sync.WaitGroup
		for dy0 := 0; dy0 < sw; dy0 += chunk {
			dy1 := min(dy0+chunk, sw)
			wg.Add(1)
			go func(a, b int) {
				defer wg.Done()
				fn(a, b)
			}(dy0, dy1)
		}
		wg.Wait()
	}

	runBands(func(dy0, dy1 int) {
		for ty := dy0; ty < dy1; ty += tile {
			tyEnd := min(ty+tile, dy1)
			for tx := dxStart; tx < dxEnd; tx += tile {
				txEnd := min(tx+tile, dxEnd)
				startLy := tx - yBase
				srcStep := srcStride
				if flipX {
					startLy = (sh - 1 - yBase) - tx
					srcStep = -srcStride
				}
				nCols := txEnd - tx
				for dy := ty; dy < tyEnd; dy++ {
					sx := dy
					if flipY {
						sx = sw - 1 - dy
					}
					si := startLy*srcStride + sx*3
					drow := dstPix[dy*dstStride+tx*4 : dy*dstStride+txEnd*4]
					_ = drow[nCols*4-1]
					if isBGR {
						for di := 0; di < nCols*4; di += 4 {
							v := uint32(strip[si+2]) | uint32(strip[si+1])<<8 | uint32(strip[si+0])<<16 | 0xFF000000
							binary.LittleEndian.PutUint32(drow[di:], v)
							si += srcStep
						}
					} else {
						for di := 0; di < nCols*4; di += 4 {
							v := uint32(strip[si+0]) | uint32(strip[si+1])<<8 | uint32(strip[si+2])<<16 | 0xFF000000
							binary.LittleEndian.PutUint32(drow[di:], v)
							si += srcStep
						}
					}
				}
			}
		}
	})
}

// copyWIC24Strips overlaps CopyPixels on the COM thread with unpacking the previous strip.
func copyWIC24Strips(ctx context.Context, src uintptr, pix []byte, w, h, rowBytes, stride int, isBGR bool) bool {
	const stripRows = 256
	size := rowBytes * min(h, stripRows)
	bp0 := getStripBuf(size)
	defer putStripBuf(bp0)
	bp1 := bp0
	if h > stripRows {
		bp1 = getStripBuf(size)
		defer putStripBuf(bp1)
	}
	var wg sync.WaitGroup
	defer wg.Wait()

	bp, next := bp0, bp1
	for y := 0; y < h; y += stripRows {
		if ctx.Err() != nil {
			return false
		}
		rows := min(stripRows, h-y)
		strip := (*bp)[:rowBytes*rows]
		rect := [4]int32{0, int32(y), int32(w), int32(rows)}
		if wincom.Failed(wincom.Call(src, 7, uintptr(unsafe.Pointer(&rect)), uintptr(rowBytes), uintptr(len(strip)), uintptr(unsafe.Pointer(&strip[0])))) {
			return false
		}
		wg.Wait()
		if ctx.Err() != nil {
			return false
		}
		dst := pix[y*stride : (y+rows)*stride]
		if y+rows == h {
			unpack24Strip(strip, dst, w, rows, rowBytes, stride, isBGR)
			break
		}
		wg.Go(func() { unpack24Strip(strip, dst, w, rows, rowBytes, stride, isBGR) })
		bp, next = next, bp
	}
	return ctx.Err() == nil
}

func unpack24Strip(strip, dstBase []byte, w, rows, srcStride, dstStride int, isBGR bool) {
	if w <= 0 || rows <= 0 {
		return
	}
	runRowsRange(rows, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			src := strip[y*srcStride : y*srcStride+w*3]
			dst := dstBase[y*dstStride : y*dstStride+w*4]
			_ = src[w*3-1]
			_ = dst[w*4-1]
			if isBGR {
				si, di := 0, 0
				for x := 0; x < w; x++ {
					v := uint32(src[si+2]) | uint32(src[si+1])<<8 | uint32(src[si+0])<<16 | 0xFF000000
					binary.LittleEndian.PutUint32(dst[di:], v)
					si += 3
					di += 4
				}
			} else {
				si, di := 0, 0
				for x := 0; x < w; x++ {
					v := uint32(src[si+0]) | uint32(src[si+1])<<8 | uint32(src[si+2])<<16 | 0xFF000000
					binary.LittleEndian.PutUint32(dst[di:], v)
					si += 3
					di += 4
				}
			}
		}
	})
}

func copyWIC32ToRGBAOriented(frame uintptr, sw, sh int, pf syscall.GUID, orient int) *image.RGBA {
	if orient <= 1 || orient > 8 {
		return copyWIC32ToRGBA(frame, sw, sh, pf)
	}
	dw, dh := sw, sh
	if orient >= 5 {
		dw, dh = sh, sw
	}
	out := image.NewRGBA(image.Rect(0, 0, dw, dh))
	if !copyWIC32StripsOriented(context.Background(), frame, out.Pix, sw, sh, sw*4, out.Stride, pf, orient) {
		return nil
	}
	return out
}

func copyWIC32StripsOriented(ctx context.Context, src uintptr, dstPix []byte, sw, sh, rowBytes, dstStride int, pf syscall.GUID, orient int) bool {
	stripRows := min(sh, max(1, min(256, (6<<20)/max(rowBytes, 1))))
	size := rowBytes * stripRows
	bp0 := getStripBuf(size)
	defer putStripBuf(bp0)
	bp1 := bp0
	if sh > stripRows {
		bp1 = getStripBuf(size)
		defer putStripBuf(bp1)
	}
	var wg sync.WaitGroup
	defer wg.Wait()

	bp, next := bp0, bp1
	for y := 0; y < sh; y += stripRows {
		if ctx.Err() != nil {
			return false
		}
		rows := min(stripRows, sh-y)
		strip := (*bp)[:rowBytes*rows]
		rect := [4]int32{0, int32(y), int32(sw), int32(rows)}
		if wincom.Failed(wincom.Call(src, 7, uintptr(unsafe.Pointer(&rect)), uintptr(rowBytes), uintptr(len(strip)), uintptr(unsafe.Pointer(&strip[0])))) {
			return false
		}
		wg.Wait()
		if ctx.Err() != nil {
			return false
		}
		yBase := y
		if y+rows == sh {
			unpack32StripOriented(strip, dstPix, sw, sh, yBase, rows, rowBytes, dstStride, pf, orient)
			break
		}
		wg.Go(func() { unpack32StripOriented(strip, dstPix, sw, sh, yBase, rows, rowBytes, dstStride, pf, orient) })
		bp, next = next, bp
	}
	return ctx.Err() == nil
}

func packWIC32Pixel(b0, b1, b2, b3 byte, pf syscall.GUID) uint32 {
	switch pf {
	case wicPix32bppPRGBA:
		return uint32(b0) | uint32(b1)<<8 | uint32(b2)<<16 | uint32(b3)<<24
	case wicPix32bppPBGRA:
		return uint32(b2) | uint32(b1)<<8 | uint32(b0)<<16 | uint32(b3)<<24
	case wicPix32bppBGR:
		return uint32(b2) | uint32(b1)<<8 | uint32(b0)<<16 | 0xFF000000
	case wicPix32bppBGRA:
		switch b3 {
		case 255:
			return uint32(b2) | uint32(b1)<<8 | uint32(b0)<<16 | 0xFF000000
		case 0:
			return 0
		default:
			a32 := uint32(b3)
			r := (uint32(b2)*a32 + 127) / 255
			g := (uint32(b1)*a32 + 127) / 255
			b := (uint32(b0)*a32 + 127) / 255
			return r | g<<8 | b<<16 | a32<<24
		}
	default: // wicPix32bppRGBA
		switch b3 {
		case 255:
			return uint32(b0) | uint32(b1)<<8 | uint32(b2)<<16 | 0xFF000000
		case 0:
			return 0
		default:
			a32 := uint32(b3)
			r := (uint32(b0)*a32 + 127) / 255
			g := (uint32(b1)*a32 + 127) / 255
			b := (uint32(b2)*a32 + 127) / 255
			return r | g<<8 | b<<16 | a32<<24
		}
	}
}

func unpack32StripOriented(strip, dstPix []byte, sw, sh, yBase, rows, srcStride, dstStride int, pf syscall.GUID, orient int) {
	if sw <= 0 || sh <= 0 || rows <= 0 {
		return
	}
	isDirectPRGBA := pf == wicPix32bppPRGBA
	if orient <= 4 {
		runRowsRange(rows, func(y0, y1 int) {
			for ly := y0; ly < y1; ly++ {
				src := strip[ly*srcStride : ly*srcStride+sw*4]
				dy := yBase + ly
				if orient == 3 || orient == 4 {
					dy = sh - 1 - dy
				}
				dst := dstPix[dy*dstStride : dy*dstStride+sw*4]
				_ = src[sw*4-1]
				_ = dst[sw*4-1]
				if orient == 2 || orient == 3 {
					si := (sw - 1) * 4
					if isDirectPRGBA {
						for di := 0; di < sw*4; di += 4 {
							binary.LittleEndian.PutUint32(dst[di:], binary.LittleEndian.Uint32(src[si:]))
							si -= 4
						}
					} else {
						for di := 0; di < sw*4; di += 4 {
							binary.LittleEndian.PutUint32(dst[di:], packWIC32Pixel(src[si], src[si+1], src[si+2], src[si+3], pf))
							si -= 4
						}
					}
				} else {
					if isDirectPRGBA {
						copy(dst, src)
					} else {
						for i := 0; i < sw*4; i += 4 {
							binary.LittleEndian.PutUint32(dst[i:], packWIC32Pixel(src[i], src[i+1], src[i+2], src[i+3], pf))
						}
					}
				}
			}
		})
		return
	}

	const tile = 32
	var dxStart, dxEnd int
	flipX := orient == 6 || orient == 7
	flipY := orient == 7 || orient == 8
	if flipX {
		dxStart = sh - yBase - rows
		dxEnd = sh - yBase
	} else {
		dxStart = yBase
		dxEnd = yBase + rows
	}

	workers := min(runtime.GOMAXPROCS(0), max(1, (sw*rows)/(64*1024)))
	runBands := func(fn func(dy0, dy1 int)) {
		if workers <= 1 {
			fn(0, sw)
			return
		}
		chunk := (sw + workers - 1) / workers
		chunk = ((chunk + tile - 1) / tile) * tile
		var wg sync.WaitGroup
		for dy0 := 0; dy0 < sw; dy0 += chunk {
			dy1 := min(dy0+chunk, sw)
			wg.Add(1)
			go func(a, b int) {
				defer wg.Done()
				fn(a, b)
			}(dy0, dy1)
		}
		wg.Wait()
	}

	runBands(func(dy0, dy1 int) {
		for ty := dy0; ty < dy1; ty += tile {
			tyEnd := min(ty+tile, dy1)
			for tx := dxStart; tx < dxEnd; tx += tile {
				txEnd := min(tx+tile, dxEnd)
				startLy := tx - yBase
				srcStep := srcStride
				if flipX {
					startLy = (sh - 1 - yBase) - tx
					srcStep = -srcStride
				}
				nCols := txEnd - tx
				for dy := ty; dy < tyEnd; dy++ {
					sx := dy
					if flipY {
						sx = sw - 1 - dy
					}
					si := startLy*srcStride + sx*4
					drow := dstPix[dy*dstStride+tx*4 : dy*dstStride+txEnd*4]
					_ = drow[nCols*4-1]
					if isDirectPRGBA {
						for di := 0; di < nCols*4; di += 4 {
							binary.LittleEndian.PutUint32(drow[di:], binary.LittleEndian.Uint32(strip[si:]))
							si += srcStep
						}
					} else {
						for di := 0; di < nCols*4; di += 4 {
							binary.LittleEndian.PutUint32(drow[di:], packWIC32Pixel(strip[si], strip[si+1], strip[si+2], strip[si+3], pf))
							si += srcStep
						}
					}
				}
			}
		}
	})
}

func copyWIC32ToRGBA(frame uintptr, w, h int, pf syscall.GUID) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if wincom.Failed(wincom.Call(frame, 7, 0, uintptr(out.Stride), uintptr(len(out.Pix)), uintptr(unsafe.Pointer(&out.Pix[0])))) {
		return nil
	}
	switch pf {
	case wicPix32bppPRGBA:
		return out
	case wicPix32bppPBGRA, wicPix32bppBGR:
		swapWICRedBlue(out.Pix, out.Stride, h, pf == wicPix32bppBGR)
	case wicPix32bppBGRA:
		runRowsRange(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := out.Pix[y*out.Stride : y*out.Stride+w*4]
				if len(row) < 4 {
					continue
				}
				_ = row[len(row)-1]
				for i := 0; i < len(row); i += 4 {
					b, g, r, a := row[i+0], row[i+1], row[i+2], row[i+3]
					switch a {
					case 255:
						row[i+0], row[i+1], row[i+2], row[i+3] = r, g, b, 255
					case 0:
						row[i+0], row[i+1], row[i+2], row[i+3] = 0, 0, 0, 0
					default:
						a32 := uint32(a)
						row[i+0] = uint8((uint32(r)*a32 + 127) / 255)
						row[i+1] = uint8((uint32(g)*a32 + 127) / 255)
						row[i+2] = uint8((uint32(b)*a32 + 127) / 255)
						row[i+3] = a
					}
				}
			}
		})
	case wicPix32bppRGBA:
		runRowsRange(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := out.Pix[y*out.Stride : y*out.Stride+w*4]
				if len(row) < 4 {
					continue
				}
				_ = row[len(row)-1]
				for i := 0; i < len(row); i += 4 {
					a := row[i+3]
					if a == 255 {
						continue
					}
					if a == 0 {
						row[i+0], row[i+1], row[i+2] = 0, 0, 0
						continue
					}
					a32 := uint32(a)
					row[i+0] = uint8((uint32(row[i+0])*a32 + 127) / 255)
					row[i+1] = uint8((uint32(row[i+1])*a32 + 127) / 255)
					row[i+2] = uint8((uint32(row[i+2])*a32 + 127) / 255)
				}
			}
		})
	}
	return out
}

func swapWICRedBlue(pix []byte, stride, h int, opaque bool) {
	runRowsRange(h, func(y0, y1 int) {
		rows := pix[y0*stride : y1*stride]
		if opaque {
			for len(rows) >= 4 {
				rows[0], rows[2], rows[3] = rows[2], rows[0], 255
				rows = rows[4:]
			}
			return
		}
		for len(rows) >= 4 {
			rows[0], rows[2] = rows[2], rows[0]
			rows = rows[4:]
		}
	})
}

func copyWICSourceToRGBA(factory, src uintptr, w, h int) *image.RGBA {
	return copyWICSourceToRGBAOriented(factory, src, w, h, 1)
}

func copyWICSourceToRGBAOriented(factory, src uintptr, sw, sh, orient int) *image.RGBA {
	var converter uintptr
	if wincom.Failed(wincom.Call(factory, 10, uintptr(unsafe.Pointer(&converter)))) {
		return nil
	}
	defer wincom.Release(converter)

	convPF := wicPix32bppPRGBA
	swapRB := false
	if wincom.Failed(wincom.Call(converter, 8, src, uintptr(unsafe.Pointer(&wicPix32bppPRGBA)), 0, 0, 0, 0)) {
		if wincom.Failed(wincom.Call(converter, 8, src, uintptr(unsafe.Pointer(&wicPix32bppPBGRA)), 0, 0, 0, 0)) {
			return nil
		}
		convPF = wicPix32bppPBGRA
		swapRB = true
	}

	if orient >= 2 && orient <= 8 {
		dw, dh := sw, sh
		if orient >= 5 {
			dw, dh = sh, sw
		}
		out := image.NewRGBA(image.Rect(0, 0, dw, dh))
		if !copyWIC32StripsOriented(context.Background(), converter, out.Pix, sw, sh, sw*4, out.Stride, convPF, orient) {
			return nil
		}
		return out
	}

	out := image.NewRGBA(image.Rect(0, 0, sw, sh))
	if wincom.Failed(wincom.Call(converter, 7, 0, uintptr(out.Stride), uintptr(len(out.Pix)), uintptr(unsafe.Pointer(&out.Pix[0])))) {
		return nil
	}
	if swapRB {
		swapWICRedBlue(out.Pix, out.Stride, sh, false)
	}
	return out
}

func copyWICFrameToRadiance(factory, frame uintptr, w, h int, pf syscall.GUID, depth int) *radiance.Image {
	src := frame
	alreadyPremul := false
	switch pf {
	case wicPix128bppRGBAFloat:
	case wicPix128bppPRGBAFloat:
		alreadyPremul = true
	default:
		var converter uintptr
		if wincom.Failed(wincom.Call(factory, 10, uintptr(unsafe.Pointer(&converter)))) {
			return nil
		}
		defer wincom.Release(converter)
		if wincom.Failed(wincom.Call(converter, 8, frame, uintptr(unsafe.Pointer(&wicPix128bppRGBAFloat)), 0, 0, 0, 0)) {
			if wincom.Failed(wincom.Call(converter, 8, frame, uintptr(unsafe.Pointer(&wicPix128bppPRGBAFloat)), 0, 0, 0, 0)) {
				return nil
			}
			alreadyPremul = true
		}
		src = converter
	}

	im := radiance.New(w, h)
	im.Depth = depth

	rowBytes := w * 16
	stripRows := min(h, max(1, min(64, (4<<20)/max(rowBytes, 1))))
	bp := getStripBuf(rowBytes * stripRows)
	defer putStripBuf(bp)
	strip := *bp

	anyTrans := false
	for y := 0; y < h; y += stripRows {
		rows := min(stripRows, h-y)
		rect := [4]int32{0, int32(y), int32(w), int32(rows)}
		if wincom.Failed(wincom.Call(src, 7, uintptr(unsafe.Pointer(&rect)), uintptr(rowBytes), uintptr(rowBytes*rows), uintptr(unsafe.Pointer(&strip[0])))) {
			return nil
		}
		base := y * w
		n := w * rows
		for i := 0; i < n; i++ {
			off := i * 16
			r := sanitizeWICFloat(math.Float32frombits(binary.LittleEndian.Uint32(strip[off : off+4])))
			g := sanitizeWICFloat(math.Float32frombits(binary.LittleEndian.Uint32(strip[off+4 : off+8])))
			b := sanitizeWICFloat(math.Float32frombits(binary.LittleEndian.Uint32(strip[off+8 : off+12])))
			a := math.Float32frombits(binary.LittleEndian.Uint32(strip[off+12 : off+16]))
			if !(a > 0) {
				a = 0
				anyTrans = true
			} else if a > 1 {
				a = 1
			} else if a < 0.9999 {
				anyTrans = true
			}
			idx := base + i
			if alreadyPremul {
				im.R[idx], im.G[idx], im.B[idx], im.A[idx] = r, g, b, a
			} else {
				im.R[idx], im.G[idx], im.B[idx], im.A[idx] = r*a, g*a, b*a, a
			}
		}
	}
	if !anyTrans {
		im.A = nil
	}
	return im
}

func sanitizeWICFloat(v float32) float32 {
	if !(v >= -math.MaxFloat32 && v <= math.MaxFloat32) {
		return 0
	}
	return v
}

func copyWICFrameToGray16(frame uintptr, w, h int) *image.Gray16 {
	out := image.NewGray16(image.Rect(0, 0, w, h))
	rowBytes := w * 2
	stripRows := min(h, max(1, min(128, (4<<20)/max(rowBytes, 1))))
	bp := getStripBuf(rowBytes * stripRows)
	defer putStripBuf(bp)
	strip := *bp
	for y := 0; y < h; y += stripRows {
		rows := min(stripRows, h-y)
		rect := [4]int32{0, int32(y), int32(w), int32(rows)}
		if wincom.Failed(wincom.Call(frame, 7, uintptr(unsafe.Pointer(&rect)), uintptr(rowBytes), uintptr(rowBytes*rows), uintptr(unsafe.Pointer(&strip[0])))) {
			return nil
		}
		dst := out.Pix[y*out.Stride : (y+rows)*out.Stride]
		n := w * rows
		for i := 0; i < n; i++ {
			off := i * 2
			dst[off], dst[off+1] = strip[off+1], strip[off]
		}
	}
	return out
}

func copyWICFrameToNRGBA64(factory, frame uintptr, w, h int, pf syscall.GUID) *image.NRGBA64 {
	src := frame
	if pf != wicPix64bppRGBA {
		var converter uintptr
		if wincom.Failed(wincom.Call(factory, 10, uintptr(unsafe.Pointer(&converter)))) {
			return nil
		}
		defer wincom.Release(converter)
		if wincom.Failed(wincom.Call(converter, 8, frame, uintptr(unsafe.Pointer(&wicPix64bppRGBA)), 0, 0, 0, 0)) {
			return nil
		}
		src = converter
	}

	out := image.NewNRGBA64(image.Rect(0, 0, w, h))
	rowBytes := w * 8
	stripRows := min(h, max(1, min(64, (4<<20)/max(rowBytes, 1))))
	bp := getStripBuf(rowBytes * stripRows)
	defer putStripBuf(bp)
	strip := *bp
	for y := 0; y < h; y += stripRows {
		rows := min(stripRows, h-y)
		rect := [4]int32{0, int32(y), int32(w), int32(rows)}
		if wincom.Failed(wincom.Call(src, 7, uintptr(unsafe.Pointer(&rect)), uintptr(rowBytes), uintptr(rowBytes*rows), uintptr(unsafe.Pointer(&strip[0])))) {
			return nil
		}
		dst := out.Pix[y*out.Stride : (y+rows)*out.Stride]
		n := w * rows * 4
		for i := 0; i < n; i++ {
			off := i * 2
			dst[off], dst[off+1] = strip[off+1], strip[off]
		}
	}
	return out
}

func copyWICFrameToCMYK(factory, frame uintptr, w, h int, pf syscall.GUID) *image.CMYK {
	src := frame
	if pf != wicPix32bppCMYK {
		var converter uintptr
		if wincom.Failed(wincom.Call(factory, 10, uintptr(unsafe.Pointer(&converter)))) {
			return nil
		}
		defer wincom.Release(converter)
		if wincom.Failed(wincom.Call(converter, 8, frame, uintptr(unsafe.Pointer(&wicPix32bppCMYK)), 0, 0, 0, 0)) {
			return nil
		}
		src = converter
	}
	img := image.NewCMYK(image.Rect(0, 0, w, h))
	if wincom.Failed(wincom.Call(src, 7, 0, uintptr(img.Stride), uintptr(len(img.Pix)), uintptr(unsafe.Pointer(&img.Pix[0])))) {
		return nil
	}
	return img
}

type wicJXRResult struct {
	fastRGBA *image.RGBA
	hasAlpha bool
	channels int
	origW    int
	origH    int
	fullImg  image.Image
	icc      []byte
	hdr10    bool
}

// decodeWICJXR decodes any JPEG XR image via Windows built-in WIC WmpBitmapDecoder:
// 8-bit SDR uses the fast capped RGBA display path (or straight NRGBA when wantSource is true),
// while 16-bit integer, 10-bit HDR10, 64bpp half / 128bpp float HDR, and CMYK preserve full fidelity.
func decodeWICJXR(data []byte, wantSource bool) (wicJXRResult, error) {
	var res wicJXRResult
	if len(data) < 16 {
		return res, errors.New("jpegxr: truncated image data")
	}

	var decodeErr error
	opened := false
	withWICFrame(data, func(factory, frame uintptr) {
		opened = true
		var w, h uint32
		if wincom.Failed(wincom.Call(frame, 3, uintptr(unsafe.Pointer(&w)), uintptr(unsafe.Pointer(&h)))) || w == 0 || h == 0 {
			decodeErr = errors.New("jpegxr: invalid frame dimensions")
			return
		}
		var pf syscall.GUID
		if wincom.Failed(wincom.Call(frame, 4, uintptr(unsafe.Pointer(&pf)))) {
			decodeErr = errors.New("jpegxr: failed to query WIC pixel format")
			return
		}

		res.origW, res.origH = int(w), int(h)
		res.icc = extractWICFrameICC(factory, frame)

		isFloat, floatDepth := isWICFloatHDR(pf)
		isCMYK := isWICCMYK(pf)
		isHigh := isWICHighBitDepth(pf)

		if isFloat || isCMYK || isHigh || wantSource {
			if w > maxDecodeDim || h > maxDecodeDim || uint64(w)*uint64(h) > maxDecodePixels {
				decodeErr = fmt.Errorf("image dimensions %dx%d exceed safe decode limit", w, h)
				return
			}
			switch {
			case isFloat:
				res.fullImg = copyWICFrameToRadiance(factory, frame, int(w), int(h), pf, floatDepth)
			case isCMYK:
				res.fullImg = copyWICFrameToCMYK(factory, frame, int(w), int(h), pf)
			case isHigh:
				res.hdr10 = pf == wicPix32bppHDR10
				if pf == wicPix16bppGray {
					res.fullImg = copyWICFrameToGray16(frame, int(w), int(h))
				} else {
					res.fullImg = copyWICFrameToNRGBA64(factory, frame, int(w), int(h), pf)
				}
			default:
				res.fullImg = copyWICFrameToNRGBA(factory, frame, int(w), int(h), pf)
			}
			if res.fullImg == nil {
				decodeErr = errors.New("jpegxr: WIC pixel conversion failed")
			}
			return
		}

		// Standard 8-bit SDR display fast path with >64MP GPU cap scaling.
		if w > maxDecodeDim || h > maxDecodeDim || uint64(w)*uint64(h) > maxDecodePixels {
			decodeErr = fmt.Errorf("image dimensions %dx%d exceed safe decode limit", w, h)
			return
		}
		dw, dh, scaled := computeDisplayCap(int(w), int(h))
		if scaled && w <= maxDecodeDim && h <= maxDecodeDim && uint64(w)*uint64(h) <= maxGPUPixels {
			scaled = false
		}
		var rgba *image.RGBA
		if scaled {
			var scaler uintptr
			if !wincom.Failed(wincom.Call(factory, 11, uintptr(unsafe.Pointer(&scaler)))) {
				defer wincom.Release(scaler)
				if !wincom.Failed(wincom.Call(scaler, 8, frame, uintptr(dw), uintptr(dh), 3)) {
					rgba = copyWICSourceToRGBA(factory, scaler, dw, dh)
				}
			}
		} else {
			switch pf {
			case wicPix24bppBGR:
				rgba = copyWIC24StripToRGBA(frame, int(w), int(h), true)
			case wicPix24bppRGB:
				rgba = copyWIC24StripToRGBA(frame, int(w), int(h), false)
			case wicPix32bppPRGBA, wicPix32bppPBGRA, wicPix32bppBGRA, wicPix32bppRGBA, wicPix32bppBGR:
				rgba = copyWIC32ToRGBA(frame, int(w), int(h), pf)
			default:
				rgba = copyWICSourceToRGBA(factory, frame, int(w), int(h))
			}
		}
		if rgba == nil {
			decodeErr = errors.New("jpegxr: WIC 8-bit decode failed")
			return
		}

		ch := 3
		alpha := false
		if pf == wicPix8bppGray {
			ch = 1
		} else if pf != wicPix24bppBGR && pf != wicPix24bppRGB && pf != wicPix32bppBGR {
			alpha = sampleAlphaGrid(rgba, rgba.Bounds())
			if alpha {
				ch = 4
			}
		}
		res.fastRGBA = rgba
		res.hasAlpha = alpha
		res.channels = ch
	})

	if !opened {
		return res, errors.New("jpegxr: WIC decoder failed to open stream")
	}
	if decodeErr != nil {
		return res, decodeErr
	}
	return res, nil
}
