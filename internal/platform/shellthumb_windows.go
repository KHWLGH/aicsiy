//go:build windows

package platform

import (
	"context"
	"fmt"
	"image"
	"math"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/image/draw"

	"aicsiy/internal/wincom"
)

var (
	shell32Thumb                    = wincom.DLL("shell32.dll")
	ole32Thumb                      = wincom.DLL("ole32.dll")
	gdi32Thumb                      = wincom.DLL("gdi32.dll")
	procSHCreateItemFromParsingName = shell32Thumb.NewProc("SHCreateItemFromParsingName")
	procCoInitializeExThumb         = ole32Thumb.NewProc("CoInitializeEx")
	procGetObjectWThumb             = gdi32Thumb.NewProc("GetObjectW")
	procCreateCompatibleDCThumb     = gdi32Thumb.NewProc("CreateCompatibleDC")
	procDeleteDCThumb               = gdi32Thumb.NewProc("DeleteDC")
	procGetDIBitsThumb              = gdi32Thumb.NewProc("GetDIBits")
	procDeleteObjectThumb           = gdi32Thumb.NewProc("DeleteObject")
)

// IID_IShellItemImageFactory {BCC18B79-BA16-442F-80C4-8A59C30C463B}
var iidIShellItemImageFactory = winGUID{
	Data1: 0xBCC18B79,
	Data2: 0xBA16,
	Data3: 0x442F,
	Data4: [8]byte{0x80, 0xC4, 0x8A, 0x59, 0xC3, 0x0C, 0x46, 0x3B},
}

const (
	// siigbfBiggerSizeOK 允许返回比请求尺寸更大的缩略图。
	siigbfBiggerSizeOK = 0x00000001
	// siigbfThumbnailOnly 只返回缩略图，不回退到通用图标。
	siigbfThumbnailOnly = 0x00000008
	// siigbfInCacheOnly 只允许使用本地缓存，绝不触发在线/离线回调。
	siigbfInCacheOnly = 0x00000010

	// rpcEChangedMode 对应 RPC_E_CHANGED_MODE (0x80010106)。
	rpcEChangedMode = 0x80010106

	// shellThumbWorkerCount 是 STA COM 工作协程数量。
	shellThumbWorkerCount = 4
	// shellThumbQueueCap 是任务队列缓冲容量（大于等于单页图库数量，避免首屏阻塞）。
	shellThumbQueueCap = 128
	// shellThumbDefaultMaxSide 是未指定最大边长时的默认缩略图边长。
	shellThumbDefaultMaxSide = 128
	// shellThumbQueueTimeout 是排队等待空闲 STA 线程的安全上限。
	shellThumbQueueTimeout = 30 * time.Second
	// shellThumbTimeout 是单个任务被 STA 线程取走执行后的最长等待时间。
	shellThumbTimeout = 5 * time.Second
	// shellThumbMinRequest / shellThumbMaxRequest 限制向 Shell 请求的尺寸范围。
	shellThumbMinRequest = 32
	shellThumbMaxRequest = 512
	// shellThumbMaxDim 限制 GDI 位图解码的最大宽高，防止异常位图导致巨量内存分配。
	shellThumbMaxDim = 4096
)

// gdiBitmap 对应 Win32 BITMAP 结构体，用于 GetObjectW 查询 HBITMAP 尺寸。
type gdiBitmap struct {
	bmType       int32
	bmWidth      int32
	bmHeight     int32
	bmWidthBytes int32
	bmPlanes     uint16
	bmBitsPixel  uint16
	bmBits       uintptr
}

// bitmapInfoHeader 对应 Win32 BITMAPINFOHEADER 结构体。
type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

// bitmapInfo 对应 Win32 BITMAPINFO 结构体（仅使用 RGB 模式，颜色表留空位）。
type bitmapInfo struct {
	bmiHeader bitmapInfoHeader
	bmiColors [1]uint32
}

// shellThumbJob 表示一次投递到 STA 工作池的缩略图任务。
type shellThumbJob struct {
	ctx            context.Context
	path           string
	maxSide        int
	forceCacheOnly bool
	started        chan struct{}
	done           chan shellThumbResult
}

// shellThumbResult 是工作协程返回的缩略图结果。
type shellThumbResult struct {
	img *image.NRGBA
	err error
}

var (
	shellThumbPoolOnce sync.Once
	shellThumbJobs     chan shellThumbJob
)

// CloudPlaceholderThumbnail 使用 Windows Shell 的 IID_IShellItemImageFactory 为云占位符
// （OneDrive / iCloud 等按需文件）生成不超过 maxSide 的缩略图。
// 该实现完全基于纯 Go 系统调用（零 CGO），内部维护 4 个 STA COM 工作协程，
// 对纯离线占位符只读取本地缓存，避免触发网络下载。
// ctx 为 nil 时使用 context.Background()；path 为空时返回 (nil, nil)；maxSide <= 0 时默认 128。
func CloudPlaceholderThumbnail(ctx context.Context, path string, maxSide int) (*image.NRGBA, error) {
	return requestShellThumbnail(ctx, path, maxSide, false)
}

// CachedShellThumbnail 仅查询 Windows 资源管理器本地缩略图缓存（强制 SIIGBF_INCACHEONLY），
// 绝不触发后台重新解码或云端文件下载；缓存未命中时返回错误。复用 CloudPlaceholderThumbnail 的 STA COM 池。
func CachedShellThumbnail(ctx context.Context, path string, maxSide int) (*image.NRGBA, error) {
	return requestShellThumbnail(ctx, path, maxSide, true)
}

func requestShellThumbnail(ctx context.Context, path string, maxSide int, forceCacheOnly bool) (*image.NRGBA, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if path == "" {
		return nil, nil
	}
	if maxSide <= 0 {
		maxSide = shellThumbDefaultMaxSide
	}

	// 将排队等待与单次 COM 执行超时分离：图库首屏并发入队时不会误触发执行超时，
	// 而调用方取消或任一超时都会立即取消 jobCtx，让工作协程在 O(1) 内跳过已放弃任务。
	jobCtx, cancelJob := context.WithCancel(ctx)
	defer cancelJob()

	ensureShellThumbPool()

	started := make(chan struct{})
	done := make(chan shellThumbResult, 1)
	job := shellThumbJob{
		ctx:            jobCtx,
		path:           normalizeShellPath(path),
		maxSide:        maxSide,
		forceCacheOnly: forceCacheOnly,
		started:        started,
		done:           done,
	}

	queueTimer := time.NewTimer(shellThumbQueueTimeout)
	defer queueTimer.Stop()

	// 入队阶段检查取消信号；队列满时也能被取消或排队超时快速打断。
	select {
	case shellThumbJobs <- job:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-queueTimer.C:
		return nil, context.DeadlineExceeded
	}

	// 阶段 1：等待工作协程取走任务（排队时间不计入 shellThumbTimeout）。
	select {
	case res := <-done:
		return res.img, res.err
	case <-started:
		if !queueTimer.Stop() {
			select {
			case <-queueTimer.C:
			default:
			}
		}
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-queueTimer.C:
		return nil, context.DeadlineExceeded
	}

	// 阶段 2：工作协程已开始执行，应用单次 COM/Shell 执行超时。
	execTimer := time.NewTimer(shellThumbTimeout)
	defer execTimer.Stop()
	select {
	case res := <-done:
		return res.img, res.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-execTimer.C:
		return nil, context.DeadlineExceeded
	}
}

// ensureShellThumbPool 惰性启动固定数量的 STA COM 工作协程。
func ensureShellThumbPool() {
	shellThumbPoolOnce.Do(func() {
		shellThumbJobs = make(chan shellThumbJob, shellThumbQueueCap)
		for i := 0; i < shellThumbWorkerCount; i++ {
			go shellThumbWorker()
		}
	})
}

// shellThumbWorker 是常驻工作协程：锁定 OS 线程并初始化为 STA 单线程套间，
// 以便安全调用需要 STA 的 Shell / COM 组件。
func shellThumbWorker() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	initErr := initShellThumbCOM()

	for job := range shellThumbJobs {
		// 出队后、调用任何 COM/Shell API 之前立即检查取消信号，
		// 让已取消的相册/文件夹批量任务在 O(1) 内被丢弃。
		if err := job.ctx.Err(); err != nil {
			job.done <- shellThumbResult{err: err}
			continue
		}
		if initErr != nil {
			job.done <- shellThumbResult{err: initErr}
			continue
		}
		close(job.started)
		img, err := shellThumbFetch(job.ctx, job.path, job.maxSide, job.forceCacheOnly)
		job.done <- shellThumbResult{img: img, err: err}
	}
}

// initShellThumbCOM 在当前工作线程上初始化 STA COM。
// 返回 nil 表示线程已可用于 Shell 调用（含线程此前已以其他模式初始化的情况）。
func initShellThumbCOM() error {
	if procCoInitializeExThumb.Find() != nil {
		return nil
	}
	hr, _, _ := procCoInitializeExThumb.Call(0, coinitApartmentThreaded|coinitDisableOLE1DDE)
	switch uint32(hr) {
	case 0, 1:
		// S_OK / S_FALSE：本线程成功初始化，后续可配对 CoUninitialize（工作协程常驻不退出）。
		return nil
	case rpcEChangedMode:
		// RPC_E_CHANGED_MODE：线程已被初始化为其他套间模式，容忍并直接继续。
		return nil
	default:
		if wincom.Failed(hr) {
			return fmt.Errorf("CoInitializeEx 失败: 0x%08x", uint32(hr))
		}
		return nil
	}
}

// shellThumbFetch 在 STA 线程上同步执行一次 Shell 缩略图提取与像素转换。
func shellThumbFetch(ctx context.Context, path string, maxSide int, forceCacheOnly bool) (*image.NRGBA, error) {
	if procSHCreateItemFromParsingName.Find() != nil ||
		procGetObjectWThumb.Find() != nil ||
		procCreateCompatibleDCThumb.Find() != nil ||
		procGetDIBitsThumb.Find() != nil {
		return nil, fmt.Errorf("shell 缩略图相关 Win32 API 不可用")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// SHCreateItemFromParsingName 不接受 \\?\ 长路径前缀，必须先规范化。
	pathPtr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}

	// 读取文件属性以决定是否需要限制为仅缓存（纯离线占位符或 forceCacheOnly 绝不触发召回）。
	var flags uint32
	if forceCacheOnly {
		flags = uint32(siigbfThumbnailOnly | siigbfBiggerSizeOK | siigbfInCacheOnly)
	} else {
		attrs, _ := fileAttributes(path)
		flags = shellThumbFlagsForAttr(attrs)
	}

	var factory uintptr
	hr, _, _ := procSHCreateItemFromParsingName.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		0,
		uintptr(unsafe.Pointer(&iidIShellItemImageFactory)),
		uintptr(unsafe.Pointer(&factory)),
	)
	if wincom.Failed(hr) || factory == 0 {
		return nil, fmt.Errorf("SHCreateItemFromParsingName 失败: 0x%08x", uint32(hr))
	}
	defer wincom.Release(factory)

	req := maxSide
	if req < shellThumbMinRequest {
		req = shellThumbMinRequest
	}
	if req > shellThumbMaxRequest {
		req = shellThumbMaxRequest
	}

	var hbm uintptr
	var hrImage uintptr
	if unsafe.Sizeof(uintptr(0)) == 8 {
		// 64 位 ABI：8 字节的 SIZE{cx, cy} 按值通过单个寄存器传递，需打包为 uintptr。
		packed := uintptr(uint64(uint32(int32(req))) | (uint64(uint32(int32(req))) << 32))
		hrImage = wincom.Call(factory, 3, packed, uintptr(flags), uintptr(unsafe.Pointer(&hbm)))
	} else {
		// 32 位回退：SIZE 拆为两个 4 字节参数依次入栈。
		hrImage = wincom.Call(factory, 3,
			uintptr(uint32(int32(req))),
			uintptr(uint32(int32(req))),
			uintptr(flags),
			uintptr(unsafe.Pointer(&hbm)),
		)
	}
	if wincom.Failed(hrImage) || hbm == 0 {
		return nil, fmt.Errorf("IShellItemImageFactory.GetImage 失败: 0x%08x", uint32(hrImage))
	}
	defer deleteObject(hbm)
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return hbitmapToNRGBA(hbm, maxSide)
}

// normalizeShellPath 去除 \\?\ 与 \\?\UNC\ 扩展长度前缀，并清理为绝对路径，
// 因为 SHCreateItemFromParsingName 不接受 \\?\ 前缀。
func normalizeShellPath(path string) string {
	if path == "" {
		return ""
	}
	p := path
	const uncPrefix = `\\?\UNC\`
	const longPrefix = `\\?\`
	if len(p) >= len(uncPrefix) && strings.EqualFold(p[:len(uncPrefix)], uncPrefix) {
		p = `\\` + p[len(uncPrefix):]
	} else if strings.HasPrefix(p, longPrefix) {
		p = p[len(longPrefix):]
	}
	p = filepath.Clean(p)
	if !filepath.IsAbs(p) {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
	}
	return p
}

// shellThumbFlagsForAttr 根据文件属性选择 SIIGBF 标志：
// 纯离线占位符强制仅使用缓存（SIIGBF_INCACHEONLY），避免触发旧式离线召回下载。
func shellThumbFlagsForAttr(attrs uint32) uint32 {
	flags := uint32(siigbfThumbnailOnly | siigbfBiggerSizeOK)
	if isOfflineOnlyAttr(attrs) {
		flags |= siigbfInCacheOnly
	}
	return flags
}

// hbitmapToNRGBA 将 Shell 返回的 HBITMAP 读取为 32 位自上而下 DIB 并转换为 NRGBA 缩略图。
func hbitmapToNRGBA(hbm uintptr, maxSide int) (*image.NRGBA, error) {
	if procGetObjectWThumb.Find() != nil ||
		procCreateCompatibleDCThumb.Find() != nil ||
		procGetDIBitsThumb.Find() != nil ||
		procDeleteDCThumb.Find() != nil {
		return nil, fmt.Errorf("GDI 位图转换 API 不可用")
	}

	var bm gdiBitmap
	got, _, _ := procGetObjectWThumb.Call(hbm, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm)))
	if got == 0 {
		return nil, fmt.Errorf("GetObjectW 读取 HBITMAP 失败")
	}
	w := int(bm.bmWidth)
	h := int(bm.bmHeight)
	if h < 0 {
		h = -h
	}
	if w <= 0 || h <= 0 || w > shellThumbMaxDim || h > shellThumbMaxDim {
		return nil, fmt.Errorf("位图尺寸无效: %dx%d", w, h)
	}

	hdc, _, _ := procCreateCompatibleDCThumb.Call(0)
	if hdc == 0 {
		return nil, fmt.Errorf("CreateCompatibleDC 失败")
	}
	defer func() { _, _, _ = procDeleteDCThumb.Call(hdc) }()

	var bi bitmapInfo
	bi.bmiHeader.biSize = uint32(unsafe.Sizeof(bi.bmiHeader))
	bi.bmiHeader.biWidth = int32(w)
	// 负高度表示请求自上而下的 DIB 行顺序。
	bi.bmiHeader.biHeight = -int32(h)
	bi.bmiHeader.biPlanes = 1
	bi.bmiHeader.biBitCount = 32
	bi.bmiHeader.biCompression = 0 // BI_RGB

	pix := make([]byte, w*h*4)
	lines, _, _ := procGetDIBitsThumb.Call(
		hdc,
		hbm,
		0,
		uintptr(h),
		uintptr(unsafe.Pointer(unsafe.SliceData(pix))),
		uintptr(unsafe.Pointer(&bi)),
		0, // DIB_RGB_COLORS
	)
	runtime.KeepAlive(pix)
	if lines == 0 {
		return nil, fmt.Errorf("GetDIBits 读取位图失败")
	}

	nrgba := bgraDIBToNRGBAWithOpaque(pix, w, h, bm.bmBitsPixel > 0 && bm.bmBitsPixel < 32)
	return downscaleNRGBA(nrgba, maxSide), nil
}

// deleteObject 释放 GDI 对象句柄。
func deleteObject(hbm uintptr) {
	if hbm == 0 || procDeleteObjectThumb.Find() != nil {
		return
	}
	_, _, _ = procDeleteObjectThumb.Call(hbm)
}

// bgraDIBToNRGBA 将 32 位 BGRA DIB 像素数据转换为 NRGBA。
// 自动识别三种 Windows Shell 常见格式：
//  1. 全零 alpha 的不透明位图（GDI 默认），强制 A=255；
//  2. 直通 alpha（通道值可大于 alpha）；
//  3. 预乘 PARGB32（标准 Shell 透明缩略图），需反预乘还原。
func bgraDIBToNRGBA(pix []byte, w, h int) *image.NRGBA {
	return bgraDIBToNRGBAWithOpaque(pix, w, h, false)
}

// bgraDIBToNRGBAWithOpaque 将 32 位 BGRA/BGRX DIB 像素数据转换为 NRGBA。
// 当 forceOpaque 为 true（如原始 HBITMAP 位深小于 32bpp）时直接忽略第 4 字节并强制 A=255。
func bgraDIBToNRGBAWithOpaque(pix []byte, w, h int, forceOpaque bool) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	n := w * h
	hasNonZeroAlpha := false
	straightAlpha := false
	if !forceOpaque {
		for i := 0; i < n; i++ {
			o := i * 4
			if o+3 >= len(pix) {
				break
			}
			b, g, r, a := int(pix[o]), int(pix[o+1]), int(pix[o+2]), int(pix[o+3])
			if a != 0 {
				hasNonZeroAlpha = true
				if r > a || g > a || b > a {
					straightAlpha = true
				}
			}
		}
	}

	switch {
	case forceOpaque || !hasNonZeroAlpha:
		// 不透明位图：alpha 全为 0，按 GDI 约定视为完全不透明。
		for i := 0; i < n; i++ {
			o := i * 4
			if o+3 >= len(pix) {
				break
			}
			d := out.Pix[i*4:]
			d[0] = pix[o+2]
			d[1] = pix[o+1]
			d[2] = pix[o]
			d[3] = 255
		}
	case straightAlpha:
		// 直通 alpha：仅交换 B/R 并保留原始通道与 alpha。
		for i := 0; i < n; i++ {
			o := i * 4
			if o+3 >= len(pix) {
				break
			}
			d := out.Pix[i*4:]
			d[0] = pix[o+2]
			d[1] = pix[o+1]
			d[2] = pix[o]
			d[3] = pix[o+3]
		}
	default:
		// 预乘 PARGB32：按 alpha 反预乘还原直通通道。
		for i := 0; i < n; i++ {
			o := i * 4
			if o+3 >= len(pix) {
				break
			}
			d := out.Pix[i*4:]
			a := int(pix[o+3])
			switch a {
			case 0:
				d[0], d[1], d[2], d[3] = 0, 0, 0, 0
			case 255:
				d[0] = pix[o+2]
				d[1] = pix[o+1]
				d[2] = pix[o]
				d[3] = 255
			default:
				d[0] = unpremultiplyChannel(int(pix[o+2]), a)
				d[1] = unpremultiplyChannel(int(pix[o+1]), a)
				d[2] = unpremultiplyChannel(int(pix[o]), a)
				d[3] = byte(a)
			}
		}
	}
	return out
}

// unpremultiplyChannel 执行 (c*255 + a/2)/a 的整数反预乘并钳制到 255。
func unpremultiplyChannel(c, a int) byte {
	v := (c*255 + a/2) / a
	if v > 255 {
		v = 255
	}
	if v < 0 {
		v = 0
	}
	return byte(v)
}

// downscaleNRGBA 在保持宽高比的前提下将图像缩小到最长边不超过 maxSide；
// 若已满足尺寸要求则原样返回 src。
func downscaleNRGBA(src *image.NRGBA, maxSide int) *image.NRGBA {
	if src == nil || maxSide <= 0 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || (w <= maxSide && h <= maxSide) {
		return src
	}
	var dw, dh int
	if w >= h {
		dw = maxSide
		dh = int(math.Round(float64(h) * float64(maxSide) / float64(w)))
	} else {
		dh = maxSide
		dw = int(math.Round(float64(w) * float64(maxSide) / float64(h)))
	}
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	draw.BiLinear.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	return dst
}
