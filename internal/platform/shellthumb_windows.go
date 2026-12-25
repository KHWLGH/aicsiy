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

	// shellThumbWorkerCount 是每个独立 STA COM 工作池的协程数量。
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
	// cloudBreakerThreshold 是同一目录连续云缩略图超时触发短时熔断的次数阈值。
	cloudBreakerThreshold = 3
	// cloudBreakerCooldown 是云目录熔断冷却时长，避免断网/卡死云盘耗尽工作线程。
	cloudBreakerCooldown = 30 * time.Second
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

// shellThumbPool 封装独立的 STA COM 工作池，使本地缓存查询与慢速云占位图拉取彼此隔离，
// 防止断网 OneDrive/iCloud/SMB 卡死饿死快速本地缩略图缓存。
type shellThumbPool struct {
	once sync.Once
	jobs chan shellThumbJob
}

func (p *shellThumbPool) ensure() chan shellThumbJob {
	p.once.Do(func() {
		p.jobs = make(chan shellThumbJob, shellThumbQueueCap)
		for i := 0; i < shellThumbWorkerCount; i++ {
			go p.worker(0)
		}
	})
	return p.jobs
}

type dirCircuitEntry struct {
	consecutiveTimeouts int
	openUntil           time.Time
}

type dirCircuitBreaker struct {
	mu      sync.Mutex
	entries map[string]*dirCircuitEntry
}

func (b *dirCircuitBreaker) isOpen(dir string, now time.Time) bool {
	if dir == "" {
		return false
	}
	key := PathKey(dir)
	b.mu.Lock()
	defer b.mu.Unlock()
	ent, ok := b.entries[key]
	if !ok {
		return false
	}
	if !ent.openUntil.IsZero() && now.Before(ent.openUntil) {
		return true
	}
	if !ent.openUntil.IsZero() {
		// Cooldown expired: half-open reset.
		ent.openUntil = time.Time{}
		ent.consecutiveTimeouts = 0
	}
	return false
}

func (b *dirCircuitBreaker) recordSuccess(dir string) {
	if dir == "" {
		return
	}
	key := PathKey(dir)
	b.mu.Lock()
	delete(b.entries, key)
	b.mu.Unlock()
}

func (b *dirCircuitBreaker) recordTimeout(dir string, now time.Time) {
	if dir == "" {
		return
	}
	key := PathKey(dir)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.entries == nil {
		b.entries = make(map[string]*dirCircuitEntry)
	}
	ent, ok := b.entries[key]
	if !ok {
		if len(b.entries) > 256 {
			for k, v := range b.entries {
				if v.openUntil.IsZero() || !now.Before(v.openUntil) {
					delete(b.entries, k)
				}
			}
		}
		ent = &dirCircuitEntry{}
		b.entries[key] = ent
	}
	ent.consecutiveTimeouts++
	if ent.consecutiveTimeouts >= cloudBreakerThreshold {
		ent.openUntil = now.Add(cloudBreakerCooldown)
	}
}

var (
	cachedThumbPool shellThumbPool
	cloudThumbPool  shellThumbPool
	cloudDirBreaker dirCircuitBreaker
)

// isProNonCloudNativeExt 报告扩展名是否为 OneDrive/iCloud 服务端通常不提供云缩略图的专业格式。
// 若这类文件处于云占位状态且本机注册了自定义 IThumbnailProvider（如 aicsiy-thumb.dll），
// 不加 SIIGBF_INCACHEONLY 会导致 Shell 打开 IStream 并反向触发整份大文件全量云端下载。
func isProNonCloudNativeExt(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".psd", ".psb", ".exr", ".dds", ".kra", ".jxl", ".tga", ".qoi", ".svg":
		return true
	default:
		return false
	}
}

// CloudPlaceholderThumbnail 使用 Windows Shell 的 IID_IShellItemImageFactory 为云占位符
// （OneDrive / iCloud 等按需文件）生成不超过 maxSide 的缩略图。
// 内部使用独立 STA COM 工作池与目录级短时熔断器，对纯离线及专业格式强制仅读本地缓存，绝不触发误下载。
// ctx 为 nil 时使用 context.Background()；path 为空时返回 (nil, nil)；maxSide <= 0 时默认 128。
func CloudPlaceholderThumbnail(ctx context.Context, path string, maxSide int) (*image.NRGBA, error) {
	return requestShellThumbnail(ctx, path, maxSide, false)
}

// CachedShellThumbnail 仅查询 Windows 资源管理器本地缩略图缓存（强制 SIIGBF_INCACHEONLY），
// 绝不触发后台重新解码或云端文件下载；缓存未命中时返回错误。运行于独立快速 STA COM 池，不受云端阻塞影响。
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

	normPath := normalizeShellPath(path)
	dir := filepath.Dir(normPath)
	if !forceCacheOnly && cloudDirBreaker.isOpen(dir, time.Now()) {
		return nil, fmt.Errorf("cloud thumbnail circuit open for %s", dir)
	}

	// 将排队等待与单次 COM 执行超时分离：图库首屏并发入队时不会误触发执行超时，
	// 而调用方取消或任一超时都会立即取消 jobCtx，让工作协程在 O(1) 内跳过已放弃任务。
	jobCtx, cancelJob := context.WithCancel(ctx)
	defer cancelJob()

	var jobs chan shellThumbJob
	if forceCacheOnly {
		jobs = cachedThumbPool.ensure()
	} else {
		jobs = cloudThumbPool.ensure()
	}

	started := make(chan struct{})
	done := make(chan shellThumbResult, 1)
	job := shellThumbJob{
		ctx:            jobCtx,
		path:           normPath,
		maxSide:        maxSide,
		forceCacheOnly: forceCacheOnly,
		started:        started,
		done:           done,
	}

	queueTimer := time.NewTimer(shellThumbQueueTimeout)
	defer queueTimer.Stop()

	// 入队阶段检查取消信号；队列满时也能被取消或排队超时快速打断。
	select {
	case jobs <- job:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-queueTimer.C:
		if !forceCacheOnly {
			cloudDirBreaker.recordTimeout(dir, time.Now())
		}
		return nil, context.DeadlineExceeded
	}

	// 阶段 1：等待工作协程取走任务（排队时间不计入 shellThumbTimeout）。
	select {
	case res := <-done:
		if !forceCacheOnly && res.err == nil && res.img != nil {
			cloudDirBreaker.recordSuccess(dir)
		}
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
		if !forceCacheOnly {
			cloudDirBreaker.recordTimeout(dir, time.Now())
		}
		return nil, context.DeadlineExceeded
	}

	// 阶段 2：工作协程已开始执行，应用单次 COM/Shell 执行超时。
	execTimer := time.NewTimer(shellThumbTimeout)
	defer execTimer.Stop()
	select {
	case res := <-done:
		if !forceCacheOnly && res.err == nil && res.img != nil {
			cloudDirBreaker.recordSuccess(dir)
		}
		return res.img, res.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-execTimer.C:
		if !forceCacheOnly {
			cloudDirBreaker.recordTimeout(dir, time.Now())
		}
		return nil, context.DeadlineExceeded
	}
}

// worker 是常驻工作协程：锁定 OS 线程并初始化为 STA 单线程套间。
// 若当前 OS 线程曾被初始化为 MTA（RPC_E_CHANGED_MODE），严禁在其上继续调用 STA Shell COM：
// 直接不解锁退出该协程（由 Go 运行时销毁该被污染的 OS 线程）并按上限拉起全新干净线程。
func (p *shellThumbPool) worker(retry int) {
	runtime.LockOSThread()
	initErr, changedMode := initShellThumbCOM()
	if changedMode && retry < 3 {
		// Deliberately exit without UnlockOSThread so Go runtime retires the MTA OS thread
		// and spawns a pristine OS thread for true STA initialization.
		go p.worker(retry + 1)
		return
	}
	defer runtime.UnlockOSThread()

	for job := range p.jobs {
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

// initShellThumbCOM 在当前工作线程上严格初始化 STA COM。
// 遇到 RPC_E_CHANGED_MODE（线程已为 MTA）时拒绝放行，返回 (err, true) 交由 worker 重建干净线程。
func initShellThumbCOM() (error, bool) {
	if procCoInitializeExThumb.Find() != nil {
		return nil, false
	}
	hr, _, _ := procCoInitializeExThumb.Call(0, coinitApartmentThreaded|coinitDisableOLE1DDE)
	switch uint32(hr) {
	case 0, 1:
		// S_OK / S_FALSE：本线程成功处于 STA 套间（工作协程常驻不退出）。
		return nil, false
	case rpcEChangedMode:
		return fmt.Errorf("CoInitializeEx 返回 RPC_E_CHANGED_MODE（拒绝在 MTA 线程执行 STA Shell 调用）"), true
	default:
		if wincom.Failed(hr) {
			return fmt.Errorf("CoInitializeEx 失败: 0x%08x", uint32(hr)), false
		}
		return nil, false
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

	// 读取文件属性以决定是否需要限制为仅缓存（纯离线占位符、非云原生专业格式占位符或 forceCacheOnly 绝不触发召回）。
	var flags uint32
	if forceCacheOnly {
		flags = uint32(siigbfThumbnailOnly | siigbfBiggerSizeOK | siigbfInCacheOnly)
	} else {
		attrs, _ := fileAttributes(path)
		flags = shellThumbFlagsForPathAttr(path, attrs)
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

// normalizeShellPath 去除 \\?\ 与 \\?\UNC\ 扩展长度前缀并清理为绝对路径；
// 超过 248 字符时自动尝试 8.3 短路径回退，因为 SHCreateItemFromParsingName 不接受 \\?\ 前缀。
func normalizeShellPath(path string) string {
	return toShellCompatiblePath(path)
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

// shellThumbFlagsForPathAttr 在 shellThumbFlagsForAttr 基础上增加专业格式保护：
// 对 OneDrive/iCloud 中未水化的专业格式（.psd/.exr/.dds/.kra/.jxl/.tga/.qoi/.svg）强制 SIIGBF_INCACHEONLY，
// 防止 Shell 回落调用本地 IThumbnailProvider::IInitializeWithStream 反向触发整份大文件云端下载。
func shellThumbFlagsForPathAttr(path string, attrs uint32) uint32 {
	flags := shellThumbFlagsForAttr(attrs)
	if isCloudPlaceholderAttr(attrs) && isProNonCloudNativeExt(path) {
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
			}
			// In valid premultiplied PARGB32, R/G/B can never exceed A (including A==0 pixels).
			// Checking across all pixels catches straight-alpha DIBs that preserve RGB under A==0.
			if r > a || g > a || b > a {
				straightAlpha = true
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
