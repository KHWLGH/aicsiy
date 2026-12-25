//go:build windows

package platform

import (
	"image"
	"runtime"
	"syscall"
	"unsafe"

	"aicsiy/internal/wincom"
)

func renderOCRTestTextImage(lines []string) *image.NRGBA {
	gdi32 := wincom.DLL("gdi32.dll")
	procCreateCompatibleDC := gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC := gdi32.NewProc("DeleteDC")
	procCreateDIBSection := gdi32.NewProc("CreateDIBSection")
	procSelectObject := gdi32.NewProc("SelectObject")
	procDeleteObject := gdi32.NewProc("DeleteObject")
	procCreateFontW := gdi32.NewProc("CreateFontW")
	procSetTextColor := gdi32.NewProc("SetTextColor")
	procSetBkMode := gdi32.NewProc("SetBkMode")
	procTextOutW := gdi32.NewProc("TextOutW")

	const w, h = 640, 220
	hdc, _, _ := procCreateCompatibleDC.Call(0)
	if hdc == 0 {
		return nil
	}
	defer procDeleteDC.Call(hdc)

	var bi bitmapInfo
	bi.bmiHeader.biSize = uint32(unsafe.Sizeof(bi.bmiHeader))
	bi.bmiHeader.biWidth = w
	bi.bmiHeader.biHeight = -h
	bi.bmiHeader.biPlanes = 1
	bi.bmiHeader.biBitCount = 32
	bi.bmiHeader.biCompression = 0

	var bitsPtr uintptr
	hbm, _, _ := procCreateDIBSection.Call(hdc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bitsPtr)), 0, 0)
	if hbm == 0 || bitsPtr == 0 {
		return nil
	}
	defer procDeleteObject.Call(hbm)

	oldBmp, _, _ := procSelectObject.Call(hdc, hbm)
	defer procSelectObject.Call(hdc, oldBmp)

	pix := unsafe.Slice((*byte)(wincom.NativePointer(bitsPtr)), w*h*4)
	for i := 0; i < len(pix); i += 4 {
		pix[i+0], pix[i+1], pix[i+2], pix[i+3] = 255, 255, 255, 255
	}

	face, _ := syscall.UTF16PtrFromString("Segoe UI")
	// Height=-56 (~42pt), Weight=600 (Semibold), Antialiased quality=4
	hFont, _, _ := procCreateFontW.Call(
		uintptr(uint32(0xFFFFFFC8)), // -56
		0, 0, 0,
		600,
		0, 0, 0,
		1, // DEFAULT_CHARSET
		0, 0,
		4, // ANTIALIASED_QUALITY
		0,
		uintptr(unsafe.Pointer(face)),
	)
	runtime.KeepAlive(face)
	if hFont != 0 {
		oldFont, _, _ := procSelectObject.Call(hdc, hFont)
		defer func() {
			procSelectObject.Call(hdc, oldFont)
			procDeleteObject.Call(hFont)
		}()
	}

	procSetBkMode.Call(hdc, 1)    // TRANSPARENT
	procSetTextColor.Call(hdc, 0) // Pure black RGB(0,0,0)

	for i, line := range lines {
		u16, err := syscall.UTF16FromString(line)
		if err != nil || len(u16) <= 1 {
			continue
		}
		procTextOutW.Call(hdc, 40, uintptr(36+i*76), uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)-1))
		runtime.KeepAlive(u16)
	}

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		o := i * 4
		img.Pix[o+0] = pix[o+2]
		img.Pix[o+1] = pix[o+1]
		img.Pix[o+2] = pix[o+0]
		img.Pix[o+3] = 255
	}
	return img
}
