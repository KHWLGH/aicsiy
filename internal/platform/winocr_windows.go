//go:build windows

package platform

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/image/draw"

	"aicsiy/internal/wincom"
)

// ErrOCRUnsupported is returned when native OS OCR is unavailable on the current OS build.
var ErrOCRUnsupported = errors.New("native Windows OCR API is unavailable on this OS")

// ErrOCRNoLanguage is returned when no Windows OCR language pack is installed.
var ErrOCRNoLanguage = errors.New("no Windows OCR language pack installed")

// OCRResult holds recognized text and line structure returned by Windows WinRT OcrEngine.
type OCRResult struct {
	Text     string
	Lines    []string
	Language string
}

var (
	combaseOCR                   = wincom.DLL("combase.dll")
	procRoInitializeOCR          = combaseOCR.NewProc("RoInitialize")
	procRoUninitializeOCR        = combaseOCR.NewProc("RoUninitialize")
	procRoGetActivationFactory   = combaseOCR.NewProc("RoGetActivationFactory")
	procWindowsCreateString      = combaseOCR.NewProc("WindowsCreateString")
	procWindowsDeleteString      = combaseOCR.NewProc("WindowsDeleteString")
	procWindowsGetStringRawBuf   = combaseOCR.NewProc("WindowsGetStringRawBuffer")
)

// Verified WinRT interface GUIDs (from Windows 10/11 WinMetadata).
var (
	// Windows.Media.Ocr.IOcrEngineStatics {5BFFA85A-3384-3540-9940-699120D428A8}
	iidIOcrEngineStatics = winGUID{0x5BFFA85A, 0x3384, 0x3540, [8]byte{0x99, 0x40, 0x69, 0x91, 0x20, 0xD4, 0x28, 0xA8}}
	// Windows.Storage.Streams.IBufferFactory {71AF914D-C10F-484B-BC50-14BC623B3A27}
	iidIBufferFactory = winGUID{0x71AF914D, 0xC10F, 0x484B, [8]byte{0xBC, 0x50, 0x14, 0xBC, 0x62, 0x3B, 0x3A, 0x27}}
	// Windows.Storage.Streams.IBufferByteAccess {905A0FEF-BC53-11DF-8C49-001E4FC686DA}
	iidIBufferByteAccess = winGUID{0x905A0FEF, 0xBC53, 0x11DF, [8]byte{0x8C, 0x49, 0x00, 0x1E, 0x4F, 0xC6, 0x86, 0xDA}}
	// Windows.Graphics.Imaging.ISoftwareBitmapStatics {DF0385DB-672F-4A9D-806E-C2442F343E86}
	iidISoftwareBitmapStatics = winGUID{0xDF0385DB, 0x672F, 0x4A9D, [8]byte{0x80, 0x6E, 0xC2, 0x44, 0x2F, 0x34, 0x3E, 0x86}}
	// Windows.Foundation.IAsyncInfo {00000036-0000-0000-C000-000000000046}
	iidIAsyncInfo = winGUID{0x00000036, 0x0000, 0x0000, [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	// Windows.Foundation.IClosable {30D5A829-7FA4-4026-83BB-D75BAE4EA99E}
	iidIClosable = winGUID{0x30D5A829, 0x7FA4, 0x4026, [8]byte{0x83, 0xBB, 0xD7, 0x5B, 0xAE, 0x4E, 0xA9, 0x9E}}
)

const (
	roInitMultithreaded = 1

	winrtBitmapPixelFormatBgra8 = 87
	winrtBitmapAlphaModeIgnore  = 2

	winrtAsyncStarted   = 0
	winrtAsyncCompleted = 1
	winrtAsyncCanceled  = 2
	winrtAsyncError     = 3
)

func winrtAvailable() bool {
	return procRoInitializeOCR.Find() == nil &&
		procRoUninitializeOCR.Find() == nil &&
		procRoGetActivationFactory.Find() == nil &&
		procWindowsCreateString.Find() == nil &&
		procWindowsDeleteString.Find() == nil &&
		procWindowsGetStringRawBuf.Find() == nil
}

// OCRAvailable reports whether Windows 10/11 WinRT OcrEngine and at least one language pack are available.
func OCRAvailable() bool {
	if !winrtAvailable() {
		return false
	}
	resCh := make(chan bool, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		uninit, err := roInitMTA()
		if err != nil {
			resCh <- false
			return
		}
		if uninit {
			defer procRoUninitializeOCR.Call()
		}
		statics, err := roGetFactory("Windows.Media.Ocr.OcrEngine", &iidIOcrEngineStatics)
		if err != nil {
			resCh <- false
			return
		}
		defer wincom.Release(statics)

		eng, err := createOcrEngine(statics)
		if err != nil || eng == 0 {
			resCh <- false
			return
		}
		wincom.Release(eng)
		resCh <- true
	}()
	return <-resCh
}

// RecognizeText runs Windows 10/11 native WinRT OCR on img and returns recognized text.
func RecognizeText(ctx context.Context, img image.Image) (string, error) {
	res, err := RecognizeImage(ctx, img)
	if err != nil {
		return "", err
	}
	return res.Text, nil
}

// RecognizeImage runs Windows 10/11 native WinRT Windows.Media.Ocr.OcrEngine on img asynchronously,
// honoring ctx cancellation and downscaling images larger than OcrEngine.MaxImageDimension.
func RecognizeImage(ctx context.Context, img image.Image) (OCRResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return OCRResult{}, err
	}
	if img == nil {
		return OCRResult{}, errors.New("OCR input image is nil")
	}
	if !winrtAvailable() {
		return OCRResult{}, ErrOCRUnsupported
	}

	type ocrCallResult struct {
		res OCRResult
		err error
	}
	done := make(chan ocrCallResult, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		res, err := recognizeImageWinRT(ctx, img)
		done <- ocrCallResult{res: res, err: err}
	}()

	select {
	case out := <-done:
		return out.res, out.err
	case <-ctx.Done():
		// Wait briefly for worker goroutine to cancel and release COM objects cleanly.
		select {
		case out := <-done:
			if out.err != nil {
				return OCRResult{}, out.err
			}
			return OCRResult{}, ctx.Err()
		case <-time.After(2 * time.Second):
			return OCRResult{}, ctx.Err()
		}
	}
}

func roInitMTA() (needUninit bool, err error) {
	hr, _, _ := procRoInitializeOCR.Call(roInitMultithreaded)
	switch uint32(hr) {
	case 0, 1: // S_OK / S_FALSE
		return true, nil
	case 0x80010106: // RPC_E_CHANGED_MODE (already initialized as STA on this thread; WinRT calls still work)
		return false, nil
	default:
		if wincom.Failed(hr) {
			return false, fmt.Errorf("RoInitialize failed: 0x%08x", uint32(hr))
		}
		return true, nil
	}
}

func makeHString(s string) (uintptr, error) {
	u16, err := syscall.UTF16FromString(s)
	if err != nil {
		return 0, err
	}
	n := len(u16) - 1 // exclude trailing NUL
	var hstr uintptr
	var ptr uintptr
	if n > 0 {
		ptr = uintptr(unsafe.Pointer(&u16[0]))
	}
	hr, _, _ := procWindowsCreateString.Call(ptr, uintptr(uint32(n)), uintptr(unsafe.Pointer(&hstr)))
	runtime.KeepAlive(u16)
	if wincom.Failed(hr) {
		return 0, fmt.Errorf("WindowsCreateString(%q) failed: 0x%08x", s, uint32(hr))
	}
	return hstr, nil
}

func deleteHString(hstr uintptr) {
	if hstr != 0 {
		_, _, _ = procWindowsDeleteString.Call(hstr)
	}
}

func readHString(hstr uintptr) string {
	if hstr == 0 {
		return ""
	}
	var length uint32
	rawPtr, _, _ := procWindowsGetStringRawBuf.Call(hstr, uintptr(unsafe.Pointer(&length)))
	if rawPtr == 0 || length == 0 {
		return ""
	}
	slice := unsafe.Slice((*uint16)(wincom.NativePointer(rawPtr)), int(length))
	return syscall.UTF16ToString(slice)
}

func roGetFactory(className string, iid *winGUID) (uintptr, error) {
	hstr, err := makeHString(className)
	if err != nil {
		return 0, err
	}
	defer deleteHString(hstr)

	var factory uintptr
	hr, _, _ := procRoGetActivationFactory.Call(
		hstr,
		uintptr(unsafe.Pointer(iid)),
		uintptr(unsafe.Pointer(&factory)),
	)
	if wincom.Failed(hr) || factory == 0 {
		return 0, fmt.Errorf("RoGetActivationFactory(%s) failed: 0x%08x", className, uint32(hr))
	}
	return factory, nil
}

func queryInterface(obj uintptr, iid *winGUID) (uintptr, error) {
	var out uintptr
	hr := wincom.Call(obj, 0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	if wincom.Failed(hr) || out == 0 {
		return 0, fmt.Errorf("QueryInterface failed: 0x%08x", uint32(hr))
	}
	return out, nil
}

func closeWinRTObject(obj uintptr) {
	if obj == 0 {
		return
	}
	if closable, err := queryInterface(obj, &iidIClosable); err == nil {
		_ = wincom.Call(closable, 6) // IClosable.Close
		wincom.Release(closable)
	}
}

func createOcrEngine(statics uintptr) (uintptr, error) {
	// Slot 10: IOcrEngineStatics.TryCreateFromUserProfileLanguages(&engine)
	var eng uintptr
	hr := wincom.Call(statics, 10, uintptr(unsafe.Pointer(&eng)))
	if !wincom.Failed(hr) && eng != 0 {
		return eng, nil
	}

	// Fallback: inspect AvailableRecognizerLanguages (slot 7) and pick the first installed language.
	var langList uintptr
	hr = wincom.Call(statics, 7, uintptr(unsafe.Pointer(&langList)))
	if wincom.Failed(hr) || langList == 0 {
		return 0, ErrOCRNoLanguage
	}
	defer wincom.Release(langList)

	var count uint32
	hr = wincom.Call(langList, 7, uintptr(unsafe.Pointer(&count))) // IVectorView.get_Size
	if wincom.Failed(hr) || count == 0 {
		return 0, ErrOCRNoLanguage
	}

	for i := uint32(0); i < count; i++ {
		var lang uintptr
		hr = wincom.Call(langList, 6, uintptr(i), uintptr(unsafe.Pointer(&lang))) // IVectorView.GetAt
		if wincom.Failed(hr) || lang == 0 {
			continue
		}
		var cand uintptr
		hr = wincom.Call(statics, 9, lang, uintptr(unsafe.Pointer(&cand))) // TryCreateFromLanguage
		wincom.Release(lang)
		if !wincom.Failed(hr) && cand != 0 {
			return cand, nil
		}
	}
	return 0, ErrOCRNoLanguage
}

func recognizeImageWinRT(ctx context.Context, img image.Image) (OCRResult, error) {
	uninit, err := roInitMTA()
	if err != nil {
		return OCRResult{}, err
	}
	if uninit {
		defer procRoUninitializeOCR.Call()
	}

	ocrStatics, err := roGetFactory("Windows.Media.Ocr.OcrEngine", &iidIOcrEngineStatics)
	if err != nil {
		return OCRResult{}, fmt.Errorf("%w: %v", ErrOCRUnsupported, err)
	}
	defer wincom.Release(ocrStatics)

	// Slot 6: IOcrEngineStatics.get_MaxImageDimension(&maxDim)
	var maxDim uint32
	if hr := wincom.Call(ocrStatics, 6, uintptr(unsafe.Pointer(&maxDim))); wincom.Failed(hr) || maxDim == 0 {
		maxDim = 2600
	}

	engine, err := createOcrEngine(ocrStatics)
	if err != nil {
		return OCRResult{}, err
	}
	defer wincom.Release(engine)

	langTag := readEngineLanguageTag(engine)

	bgra, w, h := imageToOpaqueBGRA(img, int(maxDim))
	if w <= 0 || h <= 0 || len(bgra) == 0 {
		return OCRResult{}, errors.New("OCR image has empty bounds")
	}

	bitmap, err := createSoftwareBitmapBGRA(bgra, w, h)
	if err != nil {
		return OCRResult{}, err
	}
	defer func() {
		closeWinRTObject(bitmap)
		wincom.Release(bitmap)
	}()

	// Slot 6: IOcrEngine.RecognizeAsync(bitmap, &asyncOp)
	var asyncOp uintptr
	hr := wincom.Call(engine, 6, bitmap, uintptr(unsafe.Pointer(&asyncOp)))
	if wincom.Failed(hr) || asyncOp == 0 {
		return OCRResult{}, fmt.Errorf("OcrEngine.RecognizeAsync failed: 0x%08x", uint32(hr))
	}
	defer wincom.Release(asyncOp)

	asyncInfo, err := queryInterface(asyncOp, &iidIAsyncInfo)
	if err != nil {
		return OCRResult{}, err
	}
	defer func() {
		_ = wincom.Call(asyncInfo, 10) // IAsyncInfo.Close
		wincom.Release(asyncInfo)
	}()

	// Poll IAsyncInfo.get_Status (slot 7) until Completed/Canceled/Error or ctx canceled.
	for {
		var status uint32
		hr = wincom.Call(asyncInfo, 7, uintptr(unsafe.Pointer(&status)))
		if wincom.Failed(hr) {
			return OCRResult{}, fmt.Errorf("IAsyncInfo.get_Status failed: 0x%08x", uint32(hr))
		}
		switch status {
		case winrtAsyncCompleted:
			goto doneWait
		case winrtAsyncCanceled:
			return OCRResult{}, context.Canceled
		case winrtAsyncError:
			var errCode int32
			_ = wincom.Call(asyncInfo, 8, uintptr(unsafe.Pointer(&errCode)))
			return OCRResult{}, fmt.Errorf("Windows OCR async failed: 0x%08x", uint32(errCode))
		}
		select {
		case <-ctx.Done():
			_ = wincom.Call(asyncInfo, 9) // IAsyncInfo.Cancel
			return OCRResult{}, ctx.Err()
		case <-time.After(2 * time.Millisecond):
		}
	}

doneWait:
	// Slot 8: IAsyncOperation<OcrResult>.GetResults(&ocrResult)
	var ocrResObj uintptr
	hr = wincom.Call(asyncOp, 8, uintptr(unsafe.Pointer(&ocrResObj)))
	if wincom.Failed(hr) || ocrResObj == 0 {
		return OCRResult{}, fmt.Errorf("OcrResult GetResults failed: 0x%08x", uint32(hr))
	}
	defer wincom.Release(ocrResObj)

	lines := extractOcrLines(ocrResObj)
	text := strings.Join(lines, "\n")
	if text == "" {
		// Fallback to IOcrResult.get_Text (slot 8).
		var hText uintptr
		if hr := wincom.Call(ocrResObj, 8, uintptr(unsafe.Pointer(&hText))); !wincom.Failed(hr) && hText != 0 {
			text = strings.TrimSpace(readHString(hText))
			deleteHString(hText)
		}
	}
	return OCRResult{
		Text:     text,
		Lines:    lines,
		Language: langTag,
	}, nil
}

func readEngineLanguageTag(engine uintptr) string {
	var langObj uintptr
	hr := wincom.Call(engine, 7, uintptr(unsafe.Pointer(&langObj))) // IOcrEngine.get_RecognizerLanguage
	if wincom.Failed(hr) || langObj == 0 {
		return ""
	}
	defer wincom.Release(langObj)

	var hTag uintptr
	hr = wincom.Call(langObj, 6, uintptr(unsafe.Pointer(&hTag))) // ILanguage.get_LanguageTag
	if wincom.Failed(hr) || hTag == 0 {
		return ""
	}
	defer deleteHString(hTag)
	return readHString(hTag)
}

func extractOcrLines(ocrResObj uintptr) []string {
	var linesVec uintptr
	hr := wincom.Call(ocrResObj, 6, uintptr(unsafe.Pointer(&linesVec))) // IOcrResult.get_Lines
	if wincom.Failed(hr) || linesVec == 0 {
		return nil
	}
	defer wincom.Release(linesVec)

	var count uint32
	hr = wincom.Call(linesVec, 7, uintptr(unsafe.Pointer(&count))) // IVectorView.get_Size
	if wincom.Failed(hr) || count == 0 {
		return nil
	}
	lines := make([]string, 0, int(count))
	for i := uint32(0); i < count; i++ {
		var lineObj uintptr
		hr = wincom.Call(linesVec, 6, uintptr(i), uintptr(unsafe.Pointer(&lineObj))) // IVectorView.GetAt
		if wincom.Failed(hr) || lineObj == 0 {
			continue
		}
		var hLine uintptr
		hr = wincom.Call(lineObj, 7, uintptr(unsafe.Pointer(&hLine))) // IOcrLine.get_Text
		wincom.Release(lineObj)
		if !wincom.Failed(hr) && hLine != 0 {
			s := strings.TrimSpace(readHString(hLine))
			deleteHString(hLine)
			if s != "" {
				lines = append(lines, s)
			}
		}
	}
	return lines
}

func createSoftwareBitmapBGRA(bgra []byte, w, h int) (uintptr, error) {
	bufFactory, err := roGetFactory("Windows.Storage.Streams.Buffer", &iidIBufferFactory)
	if err != nil {
		return 0, err
	}
	defer wincom.Release(bufFactory)

	byteLen := uint32(len(bgra))
	var bufObj uintptr
	// Slot 6: IBufferFactory.Create(capacity, &buffer)
	hr := wincom.Call(bufFactory, 6, uintptr(byteLen), uintptr(unsafe.Pointer(&bufObj)))
	if wincom.Failed(hr) || bufObj == 0 {
		return 0, fmt.Errorf("Buffer.Create failed: 0x%08x", uint32(hr))
	}
	defer wincom.Release(bufObj)

	// Slot 8: IBuffer.put_Length(byteLen)
	if hr := wincom.Call(bufObj, 8, uintptr(byteLen)); wincom.Failed(hr) {
		return 0, fmt.Errorf("IBuffer.put_Length failed: 0x%08x", uint32(hr))
	}

	byteAccess, err := queryInterface(bufObj, &iidIBufferByteAccess)
	if err != nil {
		return 0, err
	}
	defer wincom.Release(byteAccess)

	var rawPtr uintptr
	// Slot 3: IBufferByteAccess.Buffer(&rawPtr) (inherits IUnknown)
	hr = wincom.Call(byteAccess, 3, uintptr(unsafe.Pointer(&rawPtr)))
	if wincom.Failed(hr) || rawPtr == 0 {
		return 0, fmt.Errorf("IBufferByteAccess.Buffer failed: 0x%08x", uint32(hr))
	}
	dst := unsafe.Slice((*byte)(wincom.NativePointer(rawPtr)), int(byteLen))
	copy(dst, bgra)

	sbStatics, err := roGetFactory("Windows.Graphics.Imaging.SoftwareBitmap", &iidISoftwareBitmapStatics)
	if err != nil {
		return 0, err
	}
	defer wincom.Release(sbStatics)

	var bitmap uintptr
	// Slot 10: ISoftwareBitmapStatics.CreateCopyFromBufferWithAlpha(source, format, width, height, alpha, &bitmap)
	hr = wincom.Call(
		sbStatics, 10,
		bufObj,
		uintptr(int32(winrtBitmapPixelFormatBgra8)),
		uintptr(int32(w)),
		uintptr(int32(h)),
		uintptr(int32(winrtBitmapAlphaModeIgnore)),
		uintptr(unsafe.Pointer(&bitmap)),
	)
	if wincom.Failed(hr) || bitmap == 0 {
		return 0, fmt.Errorf("SoftwareBitmap.CreateCopyFromBuffer failed: 0x%08x", uint32(hr))
	}
	return bitmap, nil
}

// imageToOpaqueBGRA converts img into an opaque BGRA8 pixel buffer (compositing alpha over white),
// scaling down proportionally if either dimension exceeds maxDim.
func imageToOpaqueBGRA(img image.Image, maxDim int) ([]byte, int, int) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, 0, 0
	}
	if maxDim > 0 && (w > maxDim || h > maxDim) {
		var dw, dh int
		if w >= h {
			dw = maxDim
			dh = max(int(math.Round(float64(h)*float64(maxDim)/float64(w))), 1)
		} else {
			dh = maxDim
			dw = max(int(math.Round(float64(w)*float64(maxDim)/float64(h))), 1)
		}
		scaled := image.NewNRGBA(image.Rect(0, 0, dw, dh))
		draw.BiLinear.Scale(scaled, scaled.Bounds(), img, b, draw.Src, nil)
		img = scaled
		b = scaled.Bounds()
		w, h = dw, dh
	}

	out := make([]byte, w*h*4)
	switch s := img.(type) {
	case *image.NRGBA:
		for y := 0; y < h; y++ {
			srcRow := y * s.Stride
			dstRow := y * w * 4
			for x := 0; x < w; x++ {
				so := srcRow + x*4
				do := dstRow + x*4
				r, g, bl, a := int(s.Pix[so]), int(s.Pix[so+1]), int(s.Pix[so+2]), int(s.Pix[so+3])
				if a < 255 {
					inv := 255 - a
					r = (r*a + 255*inv) / 255
					g = (g*a + 255*inv) / 255
					bl = (bl*a + 255*inv) / 255
				}
				out[do+0] = byte(bl)
				out[do+1] = byte(g)
				out[do+2] = byte(r)
				out[do+3] = 255
			}
		}
	case *image.RGBA:
		for y := 0; y < h; y++ {
			srcRow := y * s.Stride
			dstRow := y * w * 4
			for x := 0; x < w; x++ {
				so := srcRow + x*4
				do := dstRow + x*4
				r, g, bl, a := int(s.Pix[so]), int(s.Pix[so+1]), int(s.Pix[so+2]), int(s.Pix[so+3])
				if a < 255 {
					inv := 255 - a
					r = min(r+inv, 255)
					g = min(g+inv, 255)
					bl = min(bl+inv, 255)
				}
				out[do+0] = byte(bl)
				out[do+1] = byte(g)
				out[do+2] = byte(r)
				out[do+3] = 255
			}
		}
	default:
		for y := 0; y < h; y++ {
			dstRow := y * w * 4
			for x := 0; x < w; x++ {
				r16, g16, b16, a16 := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				r, g, bl, a := int(r16>>8), int(g16>>8), int(b16>>8), int(a16>>8)
				if a < 255 {
					inv := 255 - a
					r = min(r+inv, 255)
					g = min(g+inv, 255)
					bl = min(bl+inv, 255)
				}
				do := dstRow + x*4
				out[do+0] = byte(bl)
				out[do+1] = byte(g)
				out[do+2] = byte(r)
				out[do+3] = 255
			}
		}
	}
	return out, w, h
}
