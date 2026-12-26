//go:build windows || darwin || linux

package decoder

import (
	"context"
	"image"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"aicsiy/internal/archive"
	"aicsiy/internal/radiance"
)

const (
	aicsiyRawABIVersionV1 = 1
	aicsiyRawABIVersionV2 = 2
	aicsiyRawABIVersionV3 = 3
	aicsiyRawABIVersionV4 = 4
	aicsiyRawErrCancelled = -100

	// ABI v4 high-bit flags passed in quality parameter of aicsiy_raw_demosaic_v4.
	RAWFlagDisableAutoExposure uint32 = 1 << 8
	RAWFlagChromaDenoise       uint32 = 1 << 9
)

var (
	rawDisableAutoExposure atomic.Bool
	rawChromaDenoise       atomic.Bool
)

// SetRAWDisableAutoExposure controls whether the Rust RAW backend skips automatic p99 exposure
// lifting to preserve original dark/night-scene tones (default false = backward-compatible).
func SetRAWDisableAutoExposure(disable bool) { rawDisableAutoExposure.Store(disable) }

// RAWDisableAutoExposure reports whether automatic RAW exposure gain lifting is disabled.
func RAWDisableAutoExposure() bool { return rawDisableAutoExposure.Load() }

// SetRAWChromaDenoise controls whether the Rust RAW backend applies optional light 5x5 YCbCr
// chroma denoising during demosaic output (default false).
func SetRAWChromaDenoise(enable bool) { rawChromaDenoise.Store(enable) }

// RAWChromaDenoise reports whether optional light RAW chroma denoising is enabled.
func RAWChromaDenoise() bool { return rawChromaDenoise.Load() }

func rawDemosaicQualityFlags(baseQuality uint32) uint32 {
	q := baseQuality & 0xFF
	if rawDisableAutoExposure.Load() {
		q |= RAWFlagDisableAutoExposure
	}
	if rawChromaDenoise.Load() {
		q |= RAWFlagChromaDenoise
	}
	return q
}

type aicsiyRawOutput struct {
	pixels      uintptr
	pixelsLen   uintptr
	width       uint32
	height      uint32
	origWidth   uint32
	origHeight  uint32
	orientation uint32
	errCode     int32
}

type aicsiyRawMeta struct {
	width       uint32
	height      uint32
	origWidth   uint32
	origHeight  uint32
	orientation uint32
	errCode     int32
}

type fastRAWBackend struct {
	ok              bool
	abiVer          uint32
	decodeV1        func(data uintptr, dataLen uintptr, half uint8, out *aicsiyRawOutput) int32
	freeV1          func(pixels uintptr, pixelsLen uintptr)
	copyNativeBytes func(dst []byte, src uintptr, n int)
	openFileV2      func(pathPtr uintptr, pathLen uintptr, half uint8, meta *aicsiyRawMeta) uintptr
	openBytesV2     func(dataPtr uintptr, dataLen uintptr, half uint8, meta *aicsiyRawMeta) uintptr
	demosaicIntoV2  func(handle uintptr, dstPtr uintptr, dstLen uintptr) int32
	demosaicGamutV3 func(handle uintptr, dstPtr uintptr, dstLen uintptr, gamut uint32) int32
	demosaic16V3    func(handle uintptr, dstPtr uintptr, dstLen uintptr, gamut uint32) int32
	openFileV4      func(pathPtr uintptr, pathLen uintptr, cancelPtr *uint32, meta *aicsiyRawMeta) uintptr
	openBytesV4     func(dataPtr uintptr, dataLen uintptr, cancelPtr *uint32, meta *aicsiyRawMeta) uintptr
	queryDimsV4     func(handle uintptr, half uint8, meta *aicsiyRawMeta) int32
	demosaicV4      func(handle uintptr, half uint8, gamut uint32, bits uint32, quality uint32, cancelPtr *uint32, dstPtr uintptr, dstLen uintptr) int32
	closeHandle     func(handle uintptr)
}

var (
	fastRAWOnce         sync.Once
	fastRAWState        fastRAWBackend
	fastRAWDisabledOnce sync.Once
	fastRAWDisabledVal  bool
)

func loadFastRAWBackend() fastRAWBackend {
	fastRAWOnce.Do(func() {
		fastRAWState = platformLoadFastRAWBackend()
	})
	return fastRAWState
}

func isFastRAWDisabled() bool {
	if testing.Testing() {
		return strings.EqualFold(strings.TrimSpace(os.Getenv("AICSIY_RAW_DLL")), "off")
	}
	fastRAWDisabledOnce.Do(func() {
		fastRAWDisabledVal = strings.EqualFold(strings.TrimSpace(os.Getenv("AICSIY_RAW_DLL")), "off")
	})
	return fastRAWDisabledVal
}

// HasFastRAWBackend reports whether the pure-Rust multi-core true-RAW companion library is active.
func HasFastRAWBackend() bool {
	if isFastRAWDisabled() {
		return false
	}
	return loadFastRAWBackend().ok
}

// RAWBackendName returns the human-readable active RAW development engine label.
func RAWBackendName() string {
	if HasFastRAWBackend() {
		return "Rust Multi-Core RAW"
	}
	return platformFallbackBackendName()
}

// IsRAWFastProxyCandidate reports whether path should use fast half-size true-RAW first-paint.
// Checks extension before HasFastRAWBackend so non-RAW folders never eagerly load aicsiy-raw.dll.
func IsRAWFastProxyCandidate(path string) bool {
	return path != "" && !archive.IsVirtualPath(path) && isRAWCandidateExt(path) && HasFastRAWBackend()
}

// rawDisplayGamut selects Adobe RGB (2) when the active monitor ICC matches Adobe RGB,
// Display P3 (1) for other wide-gamut displays, or sRGB (0) otherwise.
func rawDisplayGamut() uint32 {
	if !radiance.HasActiveDisplayICC() {
		return 0
	}
	be := loadFastRAWBackend()
	if be.demosaicGamutV3 == nil && be.demosaicV4 == nil {
		return 0
	}
	if prof := radiance.EffectiveDisplayICCProfile(); prof != nil {
		if isAdobeRGBDisplayProfile(prof) {
			return 2
		}
	}
	return 1
}

func isAdobeRGBDisplayProfile(p *radiance.ICCProfile) bool {
	if p == nil {
		return false
	}
	desc := strings.ToLower(p.Description)
	if strings.Contains(desc, "adobe rgb") || strings.Contains(desc, "adobergb") || strings.Contains(desc, "argb") {
		return true
	}
	if p.HasMatrix {
		// Adobe RGB (1998) D50-adapted column primaries:
		// R ≈ (0.6097, 0.3111, 0.0195), G ≈ (0.2053, 0.6257, 0.0609)
		// Display P3 D50-adapted column primaries:
		// R ≈ (0.5151, 0.2412, -0.0011), G ≈ (0.2920, 0.6922, 0.0419)
		rX := p.ToXYZD50[0][0]
		gX := p.ToXYZD50[0][1]
		gY := p.ToXYZD50[1][1]
		if rX > 0.56 && rX < 0.66 && gX > 0.16 && gX < 0.25 && gY > 0.58 && gY < 0.665 {
			return true
		}
	}
	return false
}

// 1-slot idle-expiring PreparedRaw handle cache (FitProxy -> Full / 16-bit Export zero re-decompress).
const rawHandleIdleTTL = 5 * time.Second

type rawHandleKey struct {
	path    string
	size    int64
	modNano int64
}

type rawPreparedSlot struct {
	mu      sync.Mutex
	key     rawHandleKey
	handle  uintptr
	closeFn func(uintptr)
	timer   *time.Timer
	gen     uint64
	hits    atomic.Int64 // diagnostic/test counter
}

var rawHandleCache rawPreparedSlot

func statRAWHandleKey(path string) (rawHandleKey, bool) {
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() || fi.Size() <= 0 {
		return rawHandleKey{}, false
	}
	return rawHandleKey{
		path:    path,
		size:    fi.Size(),
		modNano: fi.ModTime().UnixNano(),
	}, true
}

func (c *rawPreparedSlot) checkout(key rawHandleKey) uintptr {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.handle == 0 {
		return 0
	}
	if c.key == key {
		h := c.handle
		c.handle = 0
		c.key = rawHandleKey{}
		if c.timer != nil {
			c.timer.Stop()
			c.timer = nil
		}
		c.gen++
		c.hits.Add(1)
		return h
	}
	return 0
}

func (c *rawPreparedSlot) put(key rawHandleKey, handle uintptr, closeFn func(uintptr)) {
	if handle == 0 {
		return
	}
	if closeFn == nil {
		return
	}
	var evict uintptr
	var evictClose func(uintptr)
	c.mu.Lock()
	if c.handle != 0 {
		evict = c.handle
		evictClose = c.closeFn
	}
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	c.gen++
	gen := c.gen
	c.key = key
	c.handle = handle
	c.closeFn = closeFn
	c.timer = time.AfterFunc(rawHandleIdleTTL, func() {
		c.expire(gen)
	})
	c.mu.Unlock()
	if evict != 0 && evictClose != nil {
		evictClose(evict)
	}
}

func (c *rawPreparedSlot) expire(gen uint64) {
	var evict uintptr
	var evictClose func(uintptr)
	c.mu.Lock()
	if c.gen == gen && c.handle != 0 {
		evict = c.handle
		evictClose = c.closeFn
		c.handle = 0
		c.key = rawHandleKey{}
		c.timer = nil
	}
	c.mu.Unlock()
	if evict != 0 && evictClose != nil {
		evictClose(evict)
	}
}

func (c *rawPreparedSlot) clear() {
	var evict uintptr
	var evictClose func(uintptr)
	c.mu.Lock()
	if c.handle != 0 {
		evict = c.handle
		evictClose = c.closeFn
		c.handle = 0
		c.key = rawHandleKey{}
	}
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	c.gen++
	c.mu.Unlock()
	if evict != 0 && evictClose != nil {
		evictClose(evict)
	}
}

// ClearPreparedRAWCache immediately closes any idle-cached ABI v4 PreparedRaw native handle
// and OS file mapping (e.g. on window minimize or image close) instead of waiting for TTL expiry.
func ClearPreparedRAWCache() {
	rawHandleCache.clear()
}

func bindRAWCancel(ctx context.Context) (*uint32, func()) {
	flag := new(uint32)
	if ctx.Err() != nil {
		atomic.StoreUint32(flag, 1)
		return flag, func() {}
	}
	stop := context.AfterFunc(ctx, func() {
		atomic.StoreUint32(flag, 1)
	})
	return flag, func() { _ = stop() }
}

func demosaicHandleIntoGoRGBA(ctx context.Context, be fastRAWBackend, handle uintptr, meta aicsiyRawMeta, gamut uint32) (*image.RGBA, int, int, uint32, bool) {
	if handle == 0 {
		return nil, 0, 0, 0, false
	}
	defer be.closeHandle(handle)
	if meta.errCode != 0 || meta.width == 0 || meta.height == 0 {
		return nil, 0, 0, 0, false
	}
	pxCount := uint64(meta.width) * uint64(meta.height)
	if pxCount > maxDecodePixels || ctx.Err() != nil {
		return nil, 0, 0, 0, false
	}
	rgba := image.NewRGBA(image.Rect(0, 0, int(meta.width), int(meta.height)))
	usedGamut := uint32(0)
	var rc int32
	if gamut != 0 && be.demosaicGamutV3 != nil {
		rc = be.demosaicGamutV3(handle, uintptr(unsafe.Pointer(&rgba.Pix[0])), uintptr(len(rgba.Pix)), gamut)
		usedGamut = gamut
	} else {
		rc = be.demosaicIntoV2(handle, uintptr(unsafe.Pointer(&rgba.Pix[0])), uintptr(len(rgba.Pix)))
	}
	runtime.KeepAlive(rgba)
	if rc != 0 || ctx.Err() != nil {
		return nil, 0, 0, 0, false
	}
	origW, origH := int(meta.origWidth), int(meta.origHeight)
	if origW <= 0 || origH <= 0 {
		origW, origH = int(meta.width), int(meta.height)
	}
	return rgba, origW, origH, usedGamut, true
}

func demosaicHandleIntoGoNRGBA64(ctx context.Context, be fastRAWBackend, handle uintptr, meta aicsiyRawMeta) (*image.NRGBA64, bool) {
	if handle == 0 {
		return nil, false
	}
	defer be.closeHandle(handle)
	if be.demosaic16V3 == nil || meta.errCode != 0 || meta.width == 0 || meta.height == 0 {
		return nil, false
	}
	pxCount := uint64(meta.width) * uint64(meta.height)
	if pxCount > maxDecodePixels || ctx.Err() != nil {
		return nil, false
	}
	img16 := image.NewNRGBA64(image.Rect(0, 0, int(meta.width), int(meta.height)))
	rc := be.demosaic16V3(handle, uintptr(unsafe.Pointer(&img16.Pix[0])), uintptr(len(img16.Pix)), 0)
	runtime.KeepAlive(img16)
	if rc != 0 || ctx.Err() != nil {
		return nil, false
	}
	return img16, true
}

func demosaicV4HandleRGBA(ctx context.Context, be fastRAWBackend, handle uintptr, halfSize bool, gamut uint32, cancelPtr *uint32) (*image.RGBA, int, int, uint32, bool) {
	var halfByte uint8
	if halfSize {
		halfByte = 1
	}
	var meta aicsiyRawMeta
	if rc := be.queryDimsV4(handle, halfByte, &meta); rc != 0 || meta.width == 0 || meta.height == 0 {
		return nil, 0, 0, 0, false
	}
	pxCount := uint64(meta.width) * uint64(meta.height)
	if pxCount > maxDecodePixels || ctx.Err() != nil {
		return nil, 0, 0, 0, false
	}
	rgba := image.NewRGBA(image.Rect(0, 0, int(meta.width), int(meta.height)))
	rc := be.demosaicV4(handle, halfByte, gamut, 8, rawDemosaicQualityFlags(0), cancelPtr, uintptr(unsafe.Pointer(&rgba.Pix[0])), uintptr(len(rgba.Pix)))
	runtime.KeepAlive(rgba)
	runtime.KeepAlive(cancelPtr)
	if rc != 0 || ctx.Err() != nil {
		return nil, 0, 0, 0, false
	}
	origW, origH := int(meta.origWidth), int(meta.origHeight)
	if origW <= 0 || origH <= 0 {
		origW, origH = int(meta.width), int(meta.height)
	}
	return rgba, origW, origH, gamut, true
}

func demosaicV4HandleNRGBA64(ctx context.Context, be fastRAWBackend, handle uintptr, cancelPtr *uint32) (*image.NRGBA64, bool) {
	var meta aicsiyRawMeta
	if rc := be.queryDimsV4(handle, 0, &meta); rc != 0 || meta.width == 0 || meta.height == 0 {
		return nil, false
	}
	pxCount := uint64(meta.width) * uint64(meta.height)
	if pxCount > maxDecodePixels || ctx.Err() != nil {
		return nil, false
	}
	img16 := image.NewNRGBA64(image.Rect(0, 0, int(meta.width), int(meta.height)))
	rc := be.demosaicV4(handle, 0, 0, 16, rawDemosaicQualityFlags(2), cancelPtr, uintptr(unsafe.Pointer(&img16.Pix[0])), uintptr(len(img16.Pix)))
	runtime.KeepAlive(img16)
	runtime.KeepAlive(cancelPtr)
	if rc != 0 || ctx.Err() != nil {
		return nil, false
	}
	return img16, true
}

// decodeFastRAWFile opens a RAW directly via Rust OS mmap (zero Go ReadFile, zero Rust file copy)
// and demosaics+orients directly into Go's *image.RGBA buffer (zero intermediate output buffer).
// On ABI v4, reuses the 1-slot idle-expiring PreparedRaw handle across FitProxy -> Full -> 16-bit.
func decodeFastRAWFile(ctx context.Context, path string, halfSize bool) (*image.RGBA, int, int, uint32, bool) {
	return decodeFastRAWFileWithGamut(ctx, path, halfSize, rawDisplayGamut())
}

func decodeFastRAWFileWithGamut(ctx context.Context, path string, halfSize bool, gamut uint32) (*image.RGBA, int, int, uint32, bool) {
	if ctx.Err() != nil || path == "" || isFastRAWDisabled() {
		return nil, 0, 0, 0, false
	}
	be := loadFastRAWBackend()
	if !be.ok || (be.openFileV4 == nil && be.openFileV2 == nil) {
		return nil, 0, 0, 0, false
	}
	select {
	case rawSem <- struct{}{}:
		defer func() { <-rawSem }()
	case <-ctx.Done():
		return nil, 0, 0, 0, false
	}
	if ctx.Err() != nil {
		return nil, 0, 0, 0, false
	}

	if be.openFileV4 != nil && be.queryDimsV4 != nil && be.demosaicV4 != nil {
		cancelPtr, stopCancel := bindRAWCancel(ctx)
		defer stopCancel()

		key, hasKey := statRAWHandleKey(path)
		var handle uintptr
		if hasKey {
			handle = rawHandleCache.checkout(key)
		}
		if handle == 0 {
			pb := []byte(path)
			var meta aicsiyRawMeta
			handle = be.openFileV4(uintptr(unsafe.Pointer(&pb[0])), uintptr(len(pb)), cancelPtr, &meta)
			runtime.KeepAlive(pb)
			runtime.KeepAlive(cancelPtr)
			if handle == 0 || meta.errCode != 0 {
				if handle != 0 {
					be.closeHandle(handle)
				}
				return nil, 0, 0, 0, false
			}
		}
		rgba, ow, oh, usedGamut, ok := demosaicV4HandleRGBA(ctx, be, handle, halfSize, gamut, cancelPtr)
		if ok && hasKey {
			rawHandleCache.put(key, handle, be.closeHandle)
		} else {
			be.closeHandle(handle)
		}
		return rgba, ow, oh, usedGamut, ok
	}

	var halfByte uint8
	if halfSize {
		halfByte = 1
	}
	pb := []byte(path)
	var meta aicsiyRawMeta
	handle := be.openFileV2(uintptr(unsafe.Pointer(&pb[0])), uintptr(len(pb)), halfByte, &meta)
	runtime.KeepAlive(pb)
	return demosaicHandleIntoGoRGBA(ctx, be, handle, meta, gamut)
}

func decodeFastRAW(ctx context.Context, data []byte, halfSize bool) (*image.RGBA, int, int, uint32, bool) {
	return decodeFastRAWWithGamut(ctx, data, halfSize, rawDisplayGamut())
}

func decodeFastRAWWithGamut(ctx context.Context, data []byte, halfSize bool, gamut uint32) (*image.RGBA, int, int, uint32, bool) {
	if ctx.Err() != nil || len(data) == 0 || isFastRAWDisabled() {
		return nil, 0, 0, 0, false
	}
	be := loadFastRAWBackend()
	if !be.ok {
		return nil, 0, 0, 0, false
	}
	select {
	case rawSem <- struct{}{}:
		defer func() { <-rawSem }()
	case <-ctx.Done():
		return nil, 0, 0, 0, false
	}
	if ctx.Err() != nil {
		return nil, 0, 0, 0, false
	}

	if be.openBytesV4 != nil && be.queryDimsV4 != nil && be.demosaicV4 != nil {
		cancelPtr, stopCancel := bindRAWCancel(ctx)
		defer stopCancel()
		var meta aicsiyRawMeta
		handle := be.openBytesV4(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), cancelPtr, &meta)
		runtime.KeepAlive(data)
		runtime.KeepAlive(cancelPtr)
		if handle == 0 || meta.errCode != 0 {
			if handle != 0 {
				be.closeHandle(handle)
			}
			return nil, 0, 0, 0, false
		}
		defer be.closeHandle(handle)
		return demosaicV4HandleRGBA(ctx, be, handle, halfSize, gamut, cancelPtr)
	}

	var halfByte uint8
	if halfSize {
		halfByte = 1
	}
	if be.openBytesV2 != nil {
		var meta aicsiyRawMeta
		handle := be.openBytesV2(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), halfByte, &meta)
		runtime.KeepAlive(data)
		return demosaicHandleIntoGoRGBA(ctx, be, handle, meta, gamut)
	}

	// Fallback for legacy ABI v1 libraries.
	if be.decodeV1 == nil || be.freeV1 == nil || be.copyNativeBytes == nil {
		return nil, 0, 0, 0, false
	}
	var out aicsiyRawOutput
	rc := be.decodeV1(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), halfByte, &out)
	runtime.KeepAlive(data)
	if out.pixels != 0 && out.pixelsLen != 0 {
		defer be.freeV1(out.pixels, out.pixelsLen)
	}
	if rc != 0 || out.errCode != 0 || out.pixels == 0 || out.width == 0 || out.height == 0 {
		return nil, 0, 0, 0, false
	}
	pxCount := uint64(out.width) * uint64(out.height)
	if pxCount > maxDecodePixels {
		return nil, 0, 0, 0, false
	}
	need := int(pxCount) * 4
	if int(out.pixelsLen) < need || ctx.Err() != nil {
		return nil, 0, 0, 0, false
	}
	rgba := image.NewRGBA(image.Rect(0, 0, int(out.width), int(out.height)))
	be.copyNativeBytes(rgba.Pix, out.pixels, need)
	origW, origH := int(out.origWidth), int(out.origHeight)
	if origW <= 0 || origH <= 0 {
		origW, origH = int(out.width), int(out.height)
	}
	return rgba, origW, origH, 0, true
}

func decodeFastRAW16(ctx context.Context, data []byte) (*image.NRGBA64, bool) {
	if ctx.Err() != nil || len(data) == 0 || isFastRAWDisabled() {
		return nil, false
	}
	be := loadFastRAWBackend()
	if !be.ok {
		return nil, false
	}
	select {
	case rawSem <- struct{}{}:
		defer func() { <-rawSem }()
	case <-ctx.Done():
		return nil, false
	}
	if ctx.Err() != nil {
		return nil, false
	}
	if be.openBytesV4 != nil && be.queryDimsV4 != nil && be.demosaicV4 != nil {
		cancelPtr, stopCancel := bindRAWCancel(ctx)
		defer stopCancel()
		var meta aicsiyRawMeta
		handle := be.openBytesV4(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), cancelPtr, &meta)
		runtime.KeepAlive(data)
		runtime.KeepAlive(cancelPtr)
		if handle == 0 || meta.errCode != 0 {
			if handle != 0 {
				be.closeHandle(handle)
			}
			return nil, false
		}
		defer be.closeHandle(handle)
		return demosaicV4HandleNRGBA64(ctx, be, handle, cancelPtr)
	}
	if be.openBytesV2 == nil || be.demosaic16V3 == nil {
		return nil, false
	}
	var meta aicsiyRawMeta
	handle := be.openBytesV2(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 0, &meta)
	runtime.KeepAlive(data)
	return demosaicHandleIntoGoNRGBA64(ctx, be, handle, meta)
}

func decodeFastRAWFile16(ctx context.Context, path string) (*image.NRGBA64, bool) {
	if ctx.Err() != nil || path == "" || isFastRAWDisabled() {
		return nil, false
	}
	be := loadFastRAWBackend()
	if !be.ok {
		return nil, false
	}
	select {
	case rawSem <- struct{}{}:
		defer func() { <-rawSem }()
	case <-ctx.Done():
		return nil, false
	}
	if ctx.Err() != nil {
		return nil, false
	}
	if be.openFileV4 != nil && be.queryDimsV4 != nil && be.demosaicV4 != nil {
		cancelPtr, stopCancel := bindRAWCancel(ctx)
		defer stopCancel()

		key, hasKey := statRAWHandleKey(path)
		var handle uintptr
		if hasKey {
			handle = rawHandleCache.checkout(key)
		}
		if handle == 0 {
			pb := []byte(path)
			var meta aicsiyRawMeta
			handle = be.openFileV4(uintptr(unsafe.Pointer(&pb[0])), uintptr(len(pb)), cancelPtr, &meta)
			runtime.KeepAlive(pb)
			runtime.KeepAlive(cancelPtr)
			if handle == 0 || meta.errCode != 0 {
				if handle != 0 {
					be.closeHandle(handle)
				}
				return nil, false
			}
		}
		img16, ok := demosaicV4HandleNRGBA64(ctx, be, handle, cancelPtr)
		if ok && hasKey {
			rawHandleCache.put(key, handle, be.closeHandle)
		} else {
			be.closeHandle(handle)
		}
		return img16, ok
	}
	if be.openFileV2 == nil || be.demosaic16V3 == nil {
		return nil, false
	}
	pb := []byte(path)
	var meta aicsiyRawMeta
	handle := be.openFileV2(uintptr(unsafe.Pointer(&pb[0])), uintptr(len(pb)), 0, &meta)
	runtime.KeepAlive(pb)
	return demosaicHandleIntoGoNRGBA64(ctx, be, handle, meta)
}
