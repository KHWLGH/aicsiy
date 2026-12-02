//go:build windows

package decoder

import (
	"bytes"
	"encoding/binary"
	"image"
	"math"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"aicsiy/internal/wincom"
)

var (
	wicPix32bppPRGBA = syscall.GUID{Data1: 0x3cc4a650, Data2: 0xa527, Data3: 0x4d37, Data4: [8]byte{0xa9, 0x16, 0x31, 0x42, 0xc7, 0xeb, 0xed, 0xba}}
	wicPix32bppRGBA  = syscall.GUID{Data1: 0xf5c7ad2d, Data2: 0x6a8d, Data3: 0x43dd, Data4: [8]byte{0xa7, 0xa8, 0xa2, 0x99, 0x35, 0x26, 0x1a, 0xe9}}
	wicPix32bppPBGRA = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x10}}
	wicPix32bppBGRA  = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x0f}}
	wicPix32bppBGR   = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x0e}}
	wicPix8bppGray   = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x08}}
)

type wicJob struct {
	fn   func(factory uintptr)
	done chan struct{}
}

var (
	wicPoolOnce sync.Once
	wicJobs     chan wicJob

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
	if bp != nil && cap(*bp) <= 16<<20 {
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

func isHDRISOBMFF(data []byte) bool {
	if bytes.Contains(data, []byte("tmap")) {
		return true
	}
	off := 0
	for off < len(data) {
		idx := bytes.Index(data[off:], []byte("nclx"))
		if idx < 0 {
			return false
		}
		pos := off + idx + 4
		if pos+4 <= len(data) {
			tr := binary.BigEndian.Uint16(data[pos+2 : pos+4])
			if tr == 16 || tr == 18 {
				return true
			}
		}
		off = pos
	}
	return false
}

func canUseFastNative(data []byte, format Format) bool {
	if len(data) < 16 {
		return false
	}
	switch format {
	case FormatJPEG, FormatJXR:
		return true
	case FormatPNG:
		// Keep 16-bit and sub-8-bit/HDR PNGs on Go stdlib for full 16-bit precision.
		return len(data) >= 26 && data[24] == 8
	case FormatWebP:
		return !bytes.Contains(data[:min(len(data), 128)], []byte("ANIM"))
	case FormatTIFF:
		return true
	case FormatHEIC:
		return !bytes.Contains(data, []byte("moov")) && !isHDRISOBMFF(data)
	default:
		return false
	}
}

func isWICHighBitDepth(pf syscall.GUID) bool {
	// Standard WIC 16bpc/float formats live in the 6fddc324 family with last byte >= 0x15 (48bppRGB/64bppRGBA/etc.)
	// or 16bppGray (0x0b), or 32bppRGBE/128bppRGBAFloat (0x1b..0x3f).
	if pf.Data1 == wicPix48bppRGB.Data1 && pf.Data2 == wicPix48bppRGB.Data2 && pf.Data3 == wicPix48bppRGB.Data3 {
		tag := pf.Data4[7]
		return tag == 0x0b || tag >= 0x15
	}
	return false
}

// decodeFastNativeRGBA decodes 8-bit SDR JPEG / PNG / WebP / TIFF / HEIC / JPEG XR via Windows native
// SIMD WIC straight into premultiplied *image.RGBA (3x-25x faster than pure-Go scalar decoders, zero CGO).
// Returns nil on any unsupported/high-bit-depth/missing-extension input so callers seamlessly fall back.
func decodeFastNativeRGBA(data []byte, format Format) (out *image.RGBA, hasAlpha bool, channels int) {
	if !canUseFastNative(data, format) {
		return nil, false, 0
	}
	defer runtime.KeepAlive(data)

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
		if wincom.Failed(wincom.Call(factory, 4, stream, 0, 0, uintptr(unsafe.Pointer(&dec)))) {
			return
		}
		defer wincom.Release(dec)

		var frame uintptr
		if wincom.Failed(wincom.Call(dec, 13, 0, uintptr(unsafe.Pointer(&frame)))) {
			return
		}
		defer wincom.Release(frame)

		var w, h uint32
		if wincom.Failed(wincom.Call(frame, 3, uintptr(unsafe.Pointer(&w)), uintptr(unsafe.Pointer(&h)))) ||
			w == 0 || h == 0 || uint64(w)*uint64(h) > 128<<20 {
			return
		}

		var pf syscall.GUID
		if wincom.Failed(wincom.Call(frame, 4, uintptr(unsafe.Pointer(&pf)))) {
			return
		}
		if isWICHighBitDepth(pf) {
			return
		}

		var rgba *image.RGBA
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
		if rgba == nil {
			return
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
	return out, hasAlpha, channels
}

// decodeThumbFastNative decodes and scales SDR thumbnails inside WIC using Fant area averaging
// so large images thumbnail in ~8-20ms without allocating full-res Go RGBA buffers.
func decodeThumbFastNative(data []byte, format Format, maxSide, fallbackOrient int) *image.NRGBA {
	if maxSide <= 0 || !canUseFastNative(data, format) {
		return nil
	}
	defer runtime.KeepAlive(data)

	var rgba *image.RGBA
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
		if wincom.Failed(wincom.Call(factory, 4, stream, 0, 0, uintptr(unsafe.Pointer(&dec)))) {
			return
		}
		defer wincom.Release(dec)

		var frame uintptr
		if wincom.Failed(wincom.Call(dec, 13, 0, uintptr(unsafe.Pointer(&frame)))) {
			return
		}
		defer wincom.Release(frame)

		var sw, sh uint32
		if wincom.Failed(wincom.Call(frame, 3, uintptr(unsafe.Pointer(&sw)), uintptr(unsafe.Pointer(&sh)))) || sw == 0 || sh == 0 {
			return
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

		rgba = copyWICSourceToRGBA(factory, src, dw, dh)
	})
	if rgba == nil {
		return nil
	}
	o := 0
	if format != FormatHEIC {
		o = readEXIFOrientation(data)
		if o <= 1 && fallbackOrient > 1 {
			o = fallbackOrient
		}
	}
	return orientToNRGBA(rgba, o)
}

// copyWIC24StripToRGBA streams 24bpp strips through a pooled L3-cache-hot buffer and unpacks
// rows in parallel directly into out.Pix (zero 56MB intermediate allocation on 5K JPEGs!).
func copyWIC24StripToRGBA(frame uintptr, w, h int, isBGR bool) *image.RGBA {
	const stripRows = 256
	rowBytes := (w*3 + 3) &^ 3
	maxRows := min(h, stripRows)
	bp := getStripBuf(rowBytes * maxRows)
	defer putStripBuf(bp)
	strip := *bp

	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y += stripRows {
		rows := min(stripRows, h-y)
		rect := [4]int32{0, int32(y), int32(w), int32(rows)}
		if wincom.Failed(wincom.Call(frame, 7, uintptr(unsafe.Pointer(&rect)), uintptr(rowBytes), uintptr(rowBytes*rows), uintptr(unsafe.Pointer(&strip[0])))) {
			return nil
		}
		dstBase := out.Pix[y*out.Stride:]
		unpack24Strip(strip, dstBase, w, rows, rowBytes, out.Stride, isBGR)
	}
	return out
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

func copyWIC32ToRGBA(frame uintptr, w, h int, pf syscall.GUID) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if wincom.Failed(wincom.Call(frame, 7, 0, uintptr(out.Stride), uintptr(len(out.Pix)), uintptr(unsafe.Pointer(&out.Pix[0])))) {
		return nil
	}
	switch pf {
	case wicPix32bppPRGBA:
		return out
	case wicPix32bppPBGRA:
		runRowsRange(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := out.Pix[y*out.Stride : y*out.Stride+w*4]
				if len(row) < 4 {
					continue
				}
				_ = row[len(row)-1]
				for i := 0; i < len(row); i += 4 {
					row[i+0], row[i+2] = row[i+2], row[i+0]
				}
			}
		})
	case wicPix32bppBGR:
		runRowsRange(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := out.Pix[y*out.Stride : y*out.Stride+w*4]
				if len(row) < 4 {
					continue
				}
				_ = row[len(row)-1]
				for i := 0; i < len(row); i += 4 {
					row[i+0], row[i+2], row[i+3] = row[i+2], row[i+0], 255
				}
			}
		})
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
				row := out.Pix[y*out.Stride : y*out.Stride+w*4]
				for i := 0; i < len(row); i += 4 {
					row[i+0], row[i+2] = row[i+2], row[i+0]
				}
			}
		})
	}
	return out
}
