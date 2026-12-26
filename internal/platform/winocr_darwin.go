//go:build darwin

package platform

import (
	"context"
	"errors"
	"fmt"
	"image"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var (
	visionInitOnce sync.Once
	visionReady    bool

	clsNSAutoreleasePool objc.Class
	clsNSData            objc.Class
	clsNSDictionary      objc.Class
	clsNSArray           objc.Class
	clsVNRequest         objc.Class
	clsVNHandler         objc.Class

	selAlloc                 objc.SEL
	selInit                  objc.SEL
	selRelease               objc.SEL
	selDrain                 objc.SEL
	selDataWithBytesLength   objc.SEL
	selDictionary            objc.SEL
	selArrayWithObject       objc.SEL
	selInitWithDataOptions   objc.SEL
	selSetRecognitionLevel   objc.SEL
	selSetUsesLangCorrection objc.SEL
	selSetAutoDetectsLang    objc.SEL
	selRespondsToSelector    objc.SEL
	selPerformRequestsError  objc.SEL
	selResults               objc.SEL
	selCount                 objc.SEL
	selObjectAtIndex         objc.SEL
	selTopCandidates         objc.SEL
	selFirstObject           objc.SEL
	selString                objc.SEL
	selUTF8String            objc.SEL
	selLocalizedDescription  objc.SEL
)

func initDarwinVision() bool {
	visionInitOnce.Do(func() {
		if _, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_GLOBAL|purego.RTLD_LAZY); err != nil {
			return
		}
		if _, err := purego.Dlopen("/System/Library/Frameworks/Vision.framework/Vision", purego.RTLD_GLOBAL|purego.RTLD_LAZY); err != nil {
			return
		}
		clsNSAutoreleasePool = objc.GetClass("NSAutoreleasePool")
		clsNSData = objc.GetClass("NSData")
		clsNSDictionary = objc.GetClass("NSDictionary")
		clsNSArray = objc.GetClass("NSArray")
		clsVNRequest = objc.GetClass("VNRecognizeTextRequest")
		clsVNHandler = objc.GetClass("VNImageRequestHandler")
		if clsNSAutoreleasePool == 0 || clsNSData == 0 || clsNSDictionary == 0 ||
			clsNSArray == 0 || clsVNRequest == 0 || clsVNHandler == 0 {
			return
		}
		selAlloc = objc.RegisterName("alloc")
		selInit = objc.RegisterName("init")
		selRelease = objc.RegisterName("release")
		selDrain = objc.RegisterName("drain")
		selDataWithBytesLength = objc.RegisterName("dataWithBytes:length:")
		selDictionary = objc.RegisterName("dictionary")
		selArrayWithObject = objc.RegisterName("arrayWithObject:")
		selInitWithDataOptions = objc.RegisterName("initWithData:options:")
		selSetRecognitionLevel = objc.RegisterName("setRecognitionLevel:")
		selSetUsesLangCorrection = objc.RegisterName("setUsesLanguageCorrection:")
		selSetAutoDetectsLang = objc.RegisterName("setAutomaticallyDetectsLanguage:")
		selRespondsToSelector = objc.RegisterName("respondsToSelector:")
		selPerformRequestsError = objc.RegisterName("performRequests:error:")
		selResults = objc.RegisterName("results")
		selCount = objc.RegisterName("count")
		selObjectAtIndex = objc.RegisterName("objectAtIndex:")
		selTopCandidates = objc.RegisterName("topCandidates:")
		selFirstObject = objc.RegisterName("firstObject")
		selString = objc.RegisterName("string")
		selUTF8String = objc.RegisterName("UTF8String")
		selLocalizedDescription = objc.RegisterName("localizedDescription")
		visionReady = true
	})
	return visionReady
}

func nsStringToGo(nsStr objc.ID) string {
	if nsStr == 0 {
		return ""
	}
	cptr := objc.Send[*byte](nsStr, selUTF8String)
	if cptr == nil {
		return ""
	}
	const maxLen = 1 << 20
	base := unsafe.Pointer(cptr)
	var b []byte
	for i := 0; i < maxLen; i++ {
		ch := *(*byte)(unsafe.Add(base, i))
		if ch == 0 {
			break
		}
		b = append(b, ch)
	}
	return string(b)
}

// OCRAvailable reports whether native Apple Vision OCR (or fallback Tesseract CLI) is available.
func OCRAvailable() bool {
	if initDarwinVision() {
		return true
	}
	_, ok := tesseractAvailable()
	return ok
}

// RecognizeImage performs zero-CGO native Apple Vision OCR (`VNRecognizeTextRequest`) on macOS,
// falling back to `tesseract` CLI only if the Vision framework cannot be loaded.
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
	if !initDarwinVision() {
		return recognizeImageTesseract(ctx, img)
	}
	pngData, err := encodeOpaquePNG(img)
	if err != nil {
		return OCRResult{}, err
	}

	type visionOutcome struct {
		res OCRResult
		err error
	}
	done := make(chan visionOutcome, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		res, verr := recognizePNGAppleVision(pngData)
		done <- visionOutcome{res: res, err: verr}
	}()

	select {
	case out := <-done:
		return out.res, out.err
	case <-ctx.Done():
		return OCRResult{}, ctx.Err()
	}
}

func recognizePNGAppleVision(pngData []byte) (OCRResult, error) {
	if len(pngData) == 0 {
		return OCRResult{}, errors.New("empty PNG data for Vision OCR")
	}
	pool := objc.ID(clsNSAutoreleasePool).Send(selAlloc).Send(selInit)
	defer pool.Send(selDrain)

	nsData := objc.Send[objc.ID](objc.ID(clsNSData), selDataWithBytesLength, unsafe.Pointer(&pngData[0]), uint(len(pngData)))
	runtime.KeepAlive(pngData)
	if nsData == 0 {
		return OCRResult{}, errors.New("failed to allocate NSData for Vision OCR")
	}
	emptyDict := objc.ID(clsNSDictionary).Send(selDictionary)
	handler := objc.ID(clsVNHandler).Send(selAlloc).Send(selInitWithDataOptions, nsData, emptyDict)
	if handler == 0 {
		return OCRResult{}, errors.New("failed to create VNImageRequestHandler")
	}
	defer handler.Send(selRelease)

	req := objc.ID(clsVNRequest).Send(selAlloc).Send(selInit)
	if req == 0 {
		return OCRResult{}, errors.New("failed to create VNRecognizeTextRequest")
	}
	defer req.Send(selRelease)

	// VNRequestTextRecognitionLevelAccurate = 0 (1 = Fast)
	const recognitionLevelAccurate = int64(0)
	req.Send(selSetRecognitionLevel, recognitionLevelAccurate)
	req.Send(selSetUsesLangCorrection, true)
	if objc.Send[bool](req, selRespondsToSelector, selSetAutoDetectsLang) {
		req.Send(selSetAutoDetectsLang, true)
	}

	reqArray := objc.ID(clsNSArray).Send(selArrayWithObject, req)
	var nsErr objc.ID
	ok := objc.Send[bool](handler, selPerformRequestsError, reqArray, unsafe.Pointer(&nsErr))
	if !ok {
		if nsErr != 0 {
			desc := nsStringToGo(nsErr.Send(selLocalizedDescription))
			if desc != "" {
				return OCRResult{}, fmt.Errorf("Apple Vision OCR failed: %s", desc)
			}
		}
		return OCRResult{}, errors.New("Apple Vision OCR request failed")
	}

	results := req.Send(selResults)
	if results == 0 {
		return OCRResult{Language: "auto"}, nil
	}
	count := objc.Send[uint](results, selCount)
	lines := make([]string, 0, int(count))
	for i := uint(0); i < count; i++ {
		obs := results.Send(selObjectAtIndex, i)
		if obs == 0 {
			continue
		}
		candidates := obs.Send(selTopCandidates, uint(1))
		if candidates == 0 {
			continue
		}
		top := candidates.Send(selFirstObject)
		if top == 0 {
			continue
		}
		s := strings.TrimSpace(nsStringToGo(top.Send(selString)))
		if s != "" {
			lines = append(lines, s)
		}
	}
	return OCRResult{
		Text:     strings.Join(lines, "\n"),
		Lines:    lines,
		Language: "auto",
	}, nil
}
