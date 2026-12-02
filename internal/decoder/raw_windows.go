//go:build windows

package decoder

import (
	"context"
	"image"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"aicsiy/internal/wincom"
)

var (
	ole            = wincom.DLL("ole32.dll")
	wicFactory     = syscall.GUID{Data1: 0xcacaf262, Data2: 0x9370, Data3: 0x4615, Data4: [8]byte{0xa1, 0x3b, 0x9f, 0x55, 0x39, 0xda, 0x4c, 0x0a}}
	iidWIC         = syscall.GUID{Data1: 0xec5ec8a9, Data2: 0xc395, Data3: 0x4314, Data4: [8]byte{0x9c, 0x77, 0x54, 0xd7, 0xa9, 0x35, 0xff, 0x70}}
	iidWICDecoder  = syscall.GUID{Data1: 0x9edde9e7, Data2: 0x8dee, Data3: 0x47ea, Data4: [8]byte{0x99, 0xdf, 0xe6, 0xfa, 0xf2, 0xed, 0x44, 0xbf}}
	clsidMSRawDec  = syscall.GUID{Data1: 0x41945702, Data2: 0x8302, Data3: 0x44a6, Data4: [8]byte{0x94, 0x45, 0xac, 0x98, 0xe8, 0xaf, 0xa0, 0x86}}
	wicPix24bppBGR = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x0c}}
	wicPix24bppRGB = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x0d}}
	wicPix48bppRGB = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x15}}

	// rawSem bounds concurrent heavy sensor demosaicing so rapid image scrubbing stays responsive.
	rawSem = make(chan struct{}, 2)
)

func init() { developRAW = developWithWIC }

func developWithWIC(ctx context.Context, path string, data []byte) image.Image {
	if ctx.Err() != nil || (path == "" && len(data) == 0) {
		return nil
	}
	select {
	case rawSem <- struct{}{}:
		defer func() { <-rawSem }()
	case <-ctx.Done():
		return nil
	}

	if len(data) == 0 && path != "" {
		var err error
		data, err = os.ReadFile(path)
		if err != nil || len(data) == 0 || ctx.Err() != nil {
			return nil
		}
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

	dec := openWICRawDecoder(factory, data)
	if dec == 0 {
		return nil
	}
	defer wincom.Release(dec)

	var frame uintptr
	if wincom.Failed(wincom.Call(dec, 13, 0, uintptr(unsafe.Pointer(&frame)))) {
		return nil
	}
	defer wincom.Release(frame)

	var w, h uint32
	if wincom.Failed(wincom.Call(frame, 3, uintptr(unsafe.Pointer(&w)), uintptr(unsafe.Pointer(&h)))) ||
		w == 0 || h == 0 || uint64(w)*uint64(h) > 128<<20 {
		return nil
	}

	var pf syscall.GUID
	if wincom.Failed(wincom.Call(frame, 4, uintptr(unsafe.Pointer(&pf)))) {
		return nil
	}

	// Fast zero-intermediate path for 24bppRGB / 24bppBGR (native output of Microsoft Raw Image Decoder):
	// reads strips directly into premultiplied *image.RGBA wrapped zero-copy by ui.NewBitmap.
	if pf == wicPix24bppRGB || pf == wicPix24bppBGR {
		isBGR := pf == wicPix24bppBGR
		out := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
		const stripRows = 128
		rowBytes := int(w) * 3
		strip := make([]byte, rowBytes*min(int(h), stripRows))
		for y := 0; y < int(h); y += stripRows {
			if ctx.Err() != nil {
				return nil
			}
			rows := min(stripRows, int(h)-y)
			rect := [4]int32{0, int32(y), int32(w), int32(rows)}
			if wincom.Failed(wincom.Call(frame, 7, uintptr(unsafe.Pointer(&rect)), uintptr(rowBytes), uintptr(rowBytes*rows), uintptr(unsafe.Pointer(&strip[0])))) {
				return nil
			}
			dst := out.Pix[y*out.Stride:]
			n := int(w) * rows
			if isBGR {
				for i := 0; i < n; i++ {
					si, di := i*3, i*4
					dst[di+0], dst[di+1], dst[di+2], dst[di+3] = strip[si+2], strip[si+1], strip[si+0], 255
				}
			} else {
				for i := 0; i < n; i++ {
					si, di := i*3, i*4
					dst[di+0], dst[di+1], dst[di+2], dst[di+3] = strip[si+0], strip[si+1], strip[si+2], 255
				}
			}
		}
		return out
	}

	// High-bit-depth path (>=48bpp native WIC codecs) or general format conversion via IWICFormatConverter:
	highDepth := pf.Data1 == wicPix48bppRGB.Data1 && pf.Data2 == wicPix48bppRGB.Data2 && pf.Data4[7] >= 0x15
	var converter uintptr
	if wincom.Failed(wincom.Call(factory, 10, uintptr(unsafe.Pointer(&converter)))) {
		return nil
	}
	defer wincom.Release(converter)

	if highDepth && !wincom.Failed(wincom.Call(converter, 8, frame, uintptr(unsafe.Pointer(&wicPix48bppRGB)), 0, 0, 0, 0)) {
		out := image.NewNRGBA64(image.Rect(0, 0, int(w), int(h)))
		const stripRows = 64
		rowBytes := int(w) * 6
		strip := make([]byte, rowBytes*min(int(h), stripRows))
		for y := 0; y < int(h); y += stripRows {
			if ctx.Err() != nil {
				return nil
			}
			rows := min(stripRows, int(h)-y)
			rect := [4]int32{0, int32(y), int32(w), int32(rows)}
			if wincom.Failed(wincom.Call(converter, 7, uintptr(unsafe.Pointer(&rect)), uintptr(rowBytes), uintptr(rowBytes*rows), uintptr(unsafe.Pointer(&strip[0])))) {
				return nil
			}
			dst := out.Pix[y*out.Stride:]
			n := int(w) * rows
			for i := 0; i < n; i++ {
				si, di := i*6, i*8
				dst[di+0], dst[di+1] = strip[si+1], strip[si+0]
				dst[di+2], dst[di+3] = strip[si+3], strip[si+2]
				dst[di+4], dst[di+5] = strip[si+5], strip[si+4]
				dst[di+6], dst[di+7] = 255, 255
			}
		}
		return out
	}

	if wincom.Failed(wincom.Call(converter, 8, frame, uintptr(unsafe.Pointer(&wicPix24bppRGB)), 0, 0, 0, 0)) {
		return nil
	}
	out := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	const stripRows = 128
	rowBytes := int(w) * 3
	strip := make([]byte, rowBytes*min(int(h), stripRows))
	for y := 0; y < int(h); y += stripRows {
		if ctx.Err() != nil {
			return nil
		}
		rows := min(stripRows, int(h)-y)
		rect := [4]int32{0, int32(y), int32(w), int32(rows)}
		if wincom.Failed(wincom.Call(converter, 7, uintptr(unsafe.Pointer(&rect)), uintptr(rowBytes), uintptr(rowBytes*rows), uintptr(unsafe.Pointer(&strip[0])))) {
			return nil
		}
		dst := out.Pix[y*out.Stride:]
		n := int(w) * rows
		for i := 0; i < n; i++ {
			si, di := i*3, i*4
			dst[di+0], dst[di+1], dst[di+2], dst[di+3] = strip[si+0], strip[si+1], strip[si+2], 255
		}
	}
	return out
}

// openWICRawDecoder initializes WIC from an in-memory buffer (closing the OS file handle
// immediately so Windows never locks RAW files against rename/delete while decoding) and
// prefers Microsoft Raw Image Decoder directly so DNG SubIFD sensor payloads are decoded
// instead of IFD0 reduced previews.
func openWICRawDecoder(factory uintptr, data []byte) uintptr {
	if len(data) == 0 {
		return 0
	}
	var stream uintptr
	if wincom.Failed(wincom.Call(factory, 14, uintptr(unsafe.Pointer(&stream)))) {
		return 0
	}
	defer wincom.Release(stream)

	if wincom.Failed(wincom.Call(stream, 16, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))) {
		return 0
	}

	var dec uintptr
	hr, _, _ := ole.NewProc("CoCreateInstance").Call(
		uintptr(unsafe.Pointer(&clsidMSRawDec)),
		0,
		1,
		uintptr(unsafe.Pointer(&iidWICDecoder)),
		uintptr(unsafe.Pointer(&dec)),
	)
	if !wincom.Failed(hr) {
		if !wincom.Failed(wincom.Call(dec, 4, stream, 0)) {
			return dec
		}
		wincom.Release(dec)
	}

	// Fallback to generic WIC stream decoder discovery for third-party vendor codecs:
	if !wincom.Failed(wincom.Call(factory, 4, stream, 0, 0, uintptr(unsafe.Pointer(&dec)))) {
		return dec
	}
	return 0
}
