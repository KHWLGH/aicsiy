//go:build windows

package decoder

import (
	"image"
	"math"
	"runtime"
	"syscall"
	"unsafe"

	"aicsiy/internal/wincom"
)

var (
	wicPix32bppPRGBA = syscall.GUID{Data1: 0x3cc4a650, Data2: 0xa527, Data3: 0x4d37, Data4: [8]byte{0xa9, 0x16, 0x31, 0x42, 0xc7, 0xeb, 0xed, 0xba}}
	wicPix32bppPBGRA = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x10}}
	wicPix32bppBGRA  = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x0f}}
	wicPix32bppBGR   = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x0e}}
	wicPix8bppGray   = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x08}}
)

// decodeFastNativeRGBA decodes 8-bit SDR JPEG / PNG / JPEG XR via Windows native SIMD WIC
// straight into premultiplied *image.RGBA (3x-25x faster than pure-Go scalar decoders, zero CGO).
// Returns nil on any unsupported/high-bit-depth input so callers seamlessly fall back to Go codecs.
func decodeFastNativeRGBA(data []byte, format Format) (out *image.RGBA, hasAlpha bool, channels int) {
	if len(data) < 16 {
		return nil, false, 0
	}
	if format == FormatPNG {
		// Keep 16-bit and sub-8-bit/unusual PNGs on Go stdlib for full 16-bit precision & strict ICC/depth handling.
		if len(data) < 26 || data[24] != 8 {
			return nil, false, 0
		}
	} else if format != FormatJPEG && format != FormatJXR {
		return nil, false, 0
	}

	defer runtime.KeepAlive(data)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 0)
	if !wincom.Failed(hr) {
		defer ole.NewProc("CoUninitialize").Call()
	} else if uint32(hr) != 0x80010106 {
		return nil, false, 0
	}

	var factory uintptr
	hr, _, _ = ole.NewProc("CoCreateInstance").Call(
		uintptr(unsafe.Pointer(&wicFactory)),
		0,
		1,
		uintptr(unsafe.Pointer(&iidWIC)),
		uintptr(unsafe.Pointer(&factory)),
	)
	if wincom.Failed(hr) {
		return nil, false, 0
	}
	defer wincom.Release(factory)

	var stream uintptr
	if wincom.Failed(wincom.Call(factory, 14, uintptr(unsafe.Pointer(&stream)))) {
		return nil, false, 0
	}
	defer wincom.Release(stream)

	if wincom.Failed(wincom.Call(stream, 16, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))) {
		return nil, false, 0
	}

	var dec uintptr
	if wincom.Failed(wincom.Call(factory, 4, stream, 0, 0, uintptr(unsafe.Pointer(&dec)))) {
		return nil, false, 0
	}
	defer wincom.Release(dec)

	var frame uintptr
	if wincom.Failed(wincom.Call(dec, 13, 0, uintptr(unsafe.Pointer(&frame)))) {
		return nil, false, 0
	}
	defer wincom.Release(frame)

	var w, h uint32
	if wincom.Failed(wincom.Call(frame, 3, uintptr(unsafe.Pointer(&w)), uintptr(unsafe.Pointer(&h)))) ||
		w == 0 || h == 0 || uint64(w)*uint64(h) > 128<<20 {
		return nil, false, 0
	}

	var pf syscall.GUID
	if wincom.Failed(wincom.Call(frame, 4, uintptr(unsafe.Pointer(&pf)))) {
		return nil, false, 0
	}
	// Bail out to pure-Go high-bit-depth decoder if WIC reports a >8-bit pixel format (e.g. 48bpp/64bpp JXR).
	if pf.Data1 == wicPix48bppRGB.Data1 && pf.Data2 == wicPix48bppRGB.Data2 && pf.Data4[7] >= 0x15 {
		return nil, false, 0
	}

	var rgba *image.RGBA
	if pf == wicPix24bppBGR || pf == wicPix24bppRGB {
		rgba = copyWIC24ToRGBA(frame, int(w), int(h), pf == wicPix24bppBGR)
	} else {
		rgba = copyWICSourceToRGBA(factory, frame, int(w), int(h))
	}
	if rgba == nil {
		return nil, false, 0
	}

	channels = 3
	if pf == wicPix8bppGray {
		channels = 1
	} else if format != FormatJPEG && pf != wicPix24bppBGR && pf != wicPix24bppRGB && pf != wicPix32bppBGR {
		hasAlpha = sampleAlphaGrid(rgba, rgba.Bounds())
		if hasAlpha {
			channels = 4
		}
	}
	return rgba, hasAlpha, channels
}

// decodeThumbFastNative decodes and scales JPEG / 8-bit SDR PNG / JPEG XR thumbnails inside WIC
// using Fant area averaging so large images thumbnail in ~10-20ms without allocating full-res RGBA.
func decodeThumbFastNative(data []byte, format Format, maxSide, fallbackOrient int) *image.NRGBA {
	if len(data) < 16 || maxSide <= 0 {
		return nil
	}
	if format == FormatPNG {
		if len(data) < 26 || data[24] != 8 {
			return nil
		}
	} else if format != FormatJPEG && format != FormatJXR {
		return nil
	}

	defer runtime.KeepAlive(data)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 0)
	if !wincom.Failed(hr) {
		defer ole.NewProc("CoUninitialize").Call()
	} else if uint32(hr) != 0x80010106 {
		return nil
	}

	var factory uintptr
	hr, _, _ = ole.NewProc("CoCreateInstance").Call(
		uintptr(unsafe.Pointer(&wicFactory)),
		0,
		1,
		uintptr(unsafe.Pointer(&iidWIC)),
		uintptr(unsafe.Pointer(&factory)),
	)
	if wincom.Failed(hr) {
		return nil
	}
	defer wincom.Release(factory)

	var stream uintptr
	if wincom.Failed(wincom.Call(factory, 14, uintptr(unsafe.Pointer(&stream)))) {
		return nil
	}
	defer wincom.Release(stream)

	if wincom.Failed(wincom.Call(stream, 16, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))) {
		return nil
	}

	var dec uintptr
	if wincom.Failed(wincom.Call(factory, 4, stream, 0, 0, uintptr(unsafe.Pointer(&dec)))) {
		return nil
	}
	defer wincom.Release(dec)

	var frame uintptr
	if wincom.Failed(wincom.Call(dec, 13, 0, uintptr(unsafe.Pointer(&frame)))) {
		return nil
	}
	defer wincom.Release(frame)

	var sw, sh uint32
	if wincom.Failed(wincom.Call(frame, 3, uintptr(unsafe.Pointer(&sw)), uintptr(unsafe.Pointer(&sh)))) || sw == 0 || sh == 0 {
		return nil
	}

	dw, dh := int(sw), int(sh)
	if dw > maxSide || dh > maxSide {
		if dw >= dh {
			dw = maxSide
			dh = max(int(math.Round(float64(sh)*float64(maxSide)/float64(sw))), 1)
		} else {
			dh = maxSide
			dw = max(int(math.Round(float64(sw)*float64(maxSide)/float64(sh))), 1)
		}
	}

	src := frame
	if dw != int(sw) || dh != int(sh) {
		var scaler uintptr
		if !wincom.Failed(wincom.Call(factory, 11, uintptr(unsafe.Pointer(&scaler)))) {
			defer wincom.Release(scaler)
			// WICBitmapInterpolationModeFant (3) provides box/area antialiasing during downscale.
			if !wincom.Failed(wincom.Call(scaler, 8, frame, uintptr(dw), uintptr(dh), 3)) {
				src = scaler
			} else {
				dw, dh = int(sw), int(sh)
			}
		} else {
			dw, dh = int(sw), int(sh)
		}
	}

	rgba := copyWICSourceToRGBA(factory, src, dw, dh)
	if rgba == nil {
		return nil
	}
	o := readEXIFOrientation(data)
	if o <= 1 && fallbackOrient > 1 {
		o = fallbackOrient
	}
	return orientToNRGBA(rgba, o)
}

func copyWIC24ToRGBA(frame uintptr, w, h int, isBGR bool) *image.RGBA {
	rowBytes := (w*3 + 3) &^ 3
	buf := make([]byte, rowBytes*h)
	if wincom.Failed(wincom.Call(frame, 7, 0, uintptr(rowBytes), uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))) {
		return nil
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	runRowsRange(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			src := buf[y*rowBytes:]
			dst := out.Pix[y*out.Stride:]
			if isBGR {
				for x := 0; x < w; x++ {
					si, di := x*3, x*4
					dst[di+0] = src[si+2]
					dst[di+1] = src[si+1]
					dst[di+2] = src[si+0]
					dst[di+3] = 255
				}
			} else {
				for x := 0; x < w; x++ {
					si, di := x*3, x*4
					dst[di+0] = src[si+0]
					dst[di+1] = src[si+1]
					dst[di+2] = src[si+2]
					dst[di+3] = 255
				}
			}
		}
	})
	return out
}

func copyWICSourceToRGBA(factory, src uintptr, w, h int) *image.RGBA {
	var converter uintptr
	if wincom.Failed(wincom.Call(factory, 10, uintptr(unsafe.Pointer(&converter)))) {
		return nil
	}
	defer wincom.Release(converter)

	swapRB := false
	if wincom.Failed(wincom.Call(converter, 8, src, uintptr(unsafe.Pointer(&wicPix32bppPRGBA)), 0, 0, 0, 0)) {
		if wincom.Failed(wincom.Call(converter, 8, src, uintptr(unsafe.Pointer(&wicPix32bppPBGRA)), 0, 0, 0, 0)) {
			return nil
		}
		swapRB = true
	}

	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if wincom.Failed(wincom.Call(converter, 7, 0, uintptr(out.Stride), uintptr(len(out.Pix)), uintptr(unsafe.Pointer(&out.Pix[0])))) {
		return nil
	}
	if swapRB {
		runRowsRange(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := out.Pix[y*out.Stride:]
				for x := 0; x < w; x++ {
					i := x * 4
					row[i+0], row[i+2] = row[i+2], row[i+0]
				}
			}
		})
	}
	return out
}
