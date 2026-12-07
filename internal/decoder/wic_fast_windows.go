//go:build windows

package decoder

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"math"
	"runtime"
	"sync"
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
	wicPix8bppGray   = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x08}}
	wicPix32bppCMYK  = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x1c}}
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
		return !bytes.Contains(data, []byte("moov")) && !isHDRISOBMFF(data)
	default:
		return false
	}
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

func withWICFrameIndex(data []byte, frameIdx uint32, fn func(factory, frame uintptr, frameCount uint32)) {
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
			w == 0 || h == 0 || uint64(w)*uint64(h) > 128<<20 {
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
	if !canUseFastNative(data, format) {
		return nil, false, 0, 0, 0
	}
	if format == FormatHEIC {
		// Some Windows HEIF WIC codecs expose an 8-bit pixel format even for 10/12-bit HEIC sources,
		// silently truncating high-bit-depth SDR photos; fall back to pure-Go h265 when >8-bit.
		cfg, err := heic.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.ColorModel != color.NRGBAModel {
			return nil, false, 0, 0, 0
		}
	}
	withWICFrame(data, func(factory, frame uintptr) {
		var w, h uint32
		if wincom.Failed(wincom.Call(frame, 3, uintptr(unsafe.Pointer(&w)), uintptr(unsafe.Pointer(&h)))) || w == 0 || h == 0 {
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
	return out, hasAlpha, channels, origW, origH
}

// decodeFastNativePageRGBA decodes a specific 0-based page from a multi-page container (TIFF/ICO) via WIC.
func decodeFastNativePageRGBA(data []byte, page int) (out *image.RGBA, hasAlpha bool, channels, pageCount, origW, origH int) {
	if page < 0 || len(data) < 16 {
		return nil, false, 0, 0, 0, 0
	}
	withWICFrameIndex(data, uint32(page), func(factory, frame uintptr, count uint32) {
		pageCount = int(count)
		var w, h uint32
		if wincom.Failed(wincom.Call(frame, 3, uintptr(unsafe.Pointer(&w)), uintptr(unsafe.Pointer(&h)))) || w == 0 || h == 0 {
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
			rgba = copyWICSourceToRGBA(factory, frame, int(w), int(h))
		}
		if rgba == nil {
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
		out, hasAlpha, channels = rgba, alpha, ch
	})
	return out, hasAlpha, channels, pageCount, origW, origH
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

// decodeFastNativePageNRGBA decodes a specific 0-based page from a multi-page container (e.g. TIFF)
// via WIC into uncapped straight-alpha *image.NRGBA for lossless full-resolution export.
func decodeFastNativePageNRGBA(data []byte, page int) (out *image.NRGBA) {
	if page < 0 || len(data) < 16 {
		return nil
	}
	withWICFrameIndex(data, uint32(page), func(factory, frame uintptr, _ uint32) {
		var w, h uint32
		if wincom.Failed(wincom.Call(frame, 3, uintptr(unsafe.Pointer(&w)), uintptr(unsafe.Pointer(&h)))) ||
			w == 0 || h == 0 || uint64(w)*uint64(h) > maxDecodePixels {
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
// so large images thumbnail in ~8-20ms without allocating full-res Go RGBA buffers.
func decodeThumbFastNative(data []byte, format Format, maxSide, fallbackOrient int) *image.NRGBA {
	if maxSide <= 0 || !canUseFastNative(data, format) {
		return nil
	}
	var rgba *image.RGBA
	withWICFrame(data, func(factory, frame uintptr) {
		var sw, sh uint32
		if wincom.Failed(wincom.Call(frame, 3, uintptr(unsafe.Pointer(&sw)), uintptr(unsafe.Pointer(&sh)))) || sw == 0 || sh == 0 {
			return
		}

		var thumbSrc uintptr
		if !wincom.Failed(wincom.Call(frame, 10, uintptr(unsafe.Pointer(&thumbSrc)))) && thumbSrc != 0 {
			defer wincom.Release(thumbSrc)
			var tw, th uint32
			if !wincom.Failed(wincom.Call(thumbSrc, 3, uintptr(unsafe.Pointer(&tw)), uintptr(unsafe.Pointer(&th)))) && tw >= 80 && th >= 80 {
				mainAspect := float64(sw) / float64(sh)
				thumbAspect := float64(tw) / float64(th)
				if math.Abs(mainAspect-thumbAspect)/max(mainAspect, 0.01) < 0.06 {
					rgba = scaleWICThumbnail(factory, thumbSrc, int(tw), int(th), maxSide)
				}
			}
		}
		if rgba == nil {
			rgba = scaleWICThumbnail(factory, frame, int(sw), int(sh), maxSide)
		}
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

func scaleWICThumbnail(factory, src uintptr, sw, sh, maxSide int) *image.RGBA {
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

func copyWIC24StripToRGBA(frame uintptr, w, h int, isBGR bool) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if !copyWIC24Strips(context.Background(), frame, out.Pix, w, h, (w*3+3)&^3, out.Stride, isBGR) {
		return nil
	}
	return out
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
		swapWICRedBlue(out.Pix, out.Stride, h, false)
	}
	return out
}
