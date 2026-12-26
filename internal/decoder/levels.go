package decoder

import (
	"bytes"
	"container/list"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"weak"

	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
)

type gpu16Setter interface {
	SetGPU16(pixels []byte, floatTex bool)
}

type dropOnUploadEvictableBitmap interface {
	DropOnUploadEvictable()
}

type evictedBitmap interface {
	Evicted() bool
}

func armEvictableDropOnUpload(b *ui.Bitmap) {
	if b == nil {
		return
	}
	if bw, bh := b.Size(); bw*bh <= dropOnUploadMinPixels {
		return
	}
	if fn := testOnDropOnUpload; fn != nil {
		fn(b)
	}
	if d, ok := any(b).(dropOnUploadEvictableBitmap); ok {
		d.DropOnUploadEvictable()
		return
	}
	if d, ok := any(b).(dropOnUploadBitmap); ok {
		d.DropOnUpload()
	}
}

func isBitmapEvicted(b *ui.Bitmap) bool {
	if b == nil {
		return false
	}
	if e, ok := any(b).(evictedBitmap); ok {
		return e.Evicted()
	}
	return false
}

type rasterTileBounds struct {
	gx0, gy0, gx1, gy1 int
}

type rasterTileJob struct {
	key  [2]int
	meta rasterTileBounds
}

// TileDrawFunc draws a single tile (or overview fallback) bitmap into expandedRect.
// The caller clips p to tileRect and applies any active rotation/flip transform before invoking it.
type TileDrawFunc func(p *ui.Painter, bmp *ui.Bitmap, tileRect, expandedRect ui.Rect)

// RasterRegionOptions configures background async tile slicing and optional shader rendering
// for oversized raster (DrawRasterRegionTransformed) and deep vector (DrawVectorRegionWith) tiles.
type RasterRegionOptions struct {
	// OnReady is invoked from the background single worker once pending tiles finish slicing/rasterizing.
	// When nil on non-accelerated painters, missing tiles execute synchronously for deterministic tests.
	OnReady func()
	// DrawTile optionally replaces default p.Image(bmp, expandedRect, ui.FillBox) so tiles
	// render through GPUGrader (present/grade shaders, Display ICC 3D LUT, live edits).
	DrawTile TileDrawFunc
}

type regionSVGRenderer interface {
	ImageRegion(w, h int, vx, vy, vw, vh, docW, docH float64, current color.Color) *image.RGBA
}

var (
	deferFitProxySubMips       atomic.Bool
	testOnSVGTileFallbackParse func()
)

func init() {
	deferFitProxySubMips.Store(true)
}

// SetDeferFitProxySubMips controls whether neighbor FitProxy assets defer building
// sub-mips (shrink >= 2) until promoted or first drawn with shrink >= 2. Enabled by default.
func SetDeferFitProxySubMips(deferMips bool) {
	deferFitProxySubMips.Store(deferMips)
}

// DeferFitProxySubMips reports whether FitProxy assets defer building sub-mips by default.
func DeferFitProxySubMips() bool {
	return deferFitProxySubMips.Load()
}

type assetTileAux struct {
	// Sub-mip deferral controls (atomic; safe without a.mu):
	// deferSubMips: 0 = auto (defer when FitProxy && DeferFitProxySubMips), 1 = force defer, -1 = force eager.
	deferSubMips    atomic.Int32
	subMipsDeferred atomic.Bool

	// Guarded by a.mu:
	rasterLRU           list.List
	rasterElems         map[[2]int]*list.Element
	rasterMeta          map[[2]int]rasterTileBounds
	rasterQueue         []rasterTileJob
	rasterQueuedKeys    map[[2]int]bool
	rasterActiveKey     [2]int
	rasterHasActive     bool
	rasterWorkerRunning bool
	rasterNotify        func()
	rasterEvicted       []*ui.Bitmap

	// svgGen is atomic; all other svg* fields are guarded by a.svgTileMu.
	svgGen           atomic.Uint64
	svgLastLevel     int
	svgHasLevel      bool
	svgWorkerRunning bool
	svgQueue         [][3]int
	svgQueueGen      uint64
	svgQueueDensity  float64
	svgNotify        func()
	svgCachedDoc     *ui.SVG
	svgCachedLen     int
	svgCachedHash    uint64
	svgCachedInner   []byte
}

var (
	tileAuxMu  sync.Mutex
	tileAuxMap = map[weak.Pointer[Asset]]*assetTileAux{}
)

func getAssetTileAux(a *Asset) *assetTileAux {
	wk := weak.Make(a)
	tileAuxMu.Lock()
	aux := tileAuxMap[wk]
	if aux == nil {
		aux = &assetTileAux{}
		tileAuxMap[wk] = aux
		runtime.AddCleanup(a, func(k weak.Pointer[Asset]) {
			tileAuxMu.Lock()
			delete(tileAuxMap, k)
			tileAuxMu.Unlock()
		}, wk)
	}
	tileAuxMu.Unlock()
	return aux
}

// gpu16StubPix is a 1-byte non-nil sentinel slice passed to ui.NewBitmap when native GPU16
// payloads (RGBA16F/RGBA16U) are attached. D3D11 checks pix != nil and immediately replaces
// it with RGBA16F/RGBA16U, avoiding 30+ MiB of unused 4 B/px RGBA fallback allocations.
var gpu16StubPix = []byte{0}

func gpu16StubRGBA(dw, dh int) *image.RGBA {
	return &image.RGBA{
		Pix:    gpu16StubPix,
		Stride: 4 * dw,
		Rect:   image.Rect(0, 0, dw, dh),
	}
}

func attachGPU16(fallback *image.RGBA, pixels []byte, floatTex bool) *ui.Bitmap {
	bmp := ui.NewBitmap(fallback)
	if s, ok := any(bmp).(gpu16Setter); ok {
		s.SetGPU16(pixels, floatTex)
		armEvictableDropOnUpload(bmp)
	}
	return bmp
}

func hasNativeGPU16(bmp *ui.Bitmap) bool {
	if bmp == nil {
		return false
	}
	_, ok := any(bmp).(gpu16Setter)
	return ok
}

const prebuiltMipMaxSide = 256

// SetDeferSubMips overrides whether a defers building sub-mips (shrink >= 2) during PrepareDisplayLevels.
// Call SetDeferSubMips(false) before PrepareDisplayLevels() to force eager sub-mip generation.
func (a *Asset) SetDeferSubMips(deferMips bool) {
	if a == nil {
		return
	}
	aux := getAssetTileAux(a)
	if deferMips {
		aux.deferSubMips.Store(1)
	} else {
		aux.deferSubMips.Store(-1)
	}
}

// HasDeferredSubMips reports whether a deferred building sub-mips and still has unbuilt sub-levels.
func (a *Asset) HasDeferredSubMips() bool {
	if a == nil {
		return false
	}
	aux := getAssetTileAux(a)
	if !aux.subMipsDeferred.Load() {
		return false
	}
	a.mu.RLock()
	deferred := len(a.levelBitmaps) == 0 && a.base != nil
	a.mu.RUnlock()
	return deferred
}

func (a *Asset) shouldDeferSubMips() bool {
	aux := getAssetTileAux(a)
	switch aux.deferSubMips.Load() {
	case 1:
		return true
	case -1:
		return false
	default:
		return a.IsFitProxy() && deferFitProxySubMips.Load()
	}
}

// PrepareDisplayLevels pre-computes display mip levels down to <=256px on the background decode
// worker so DisplayBitmap(shrink) on the main UI thread never blocks running CPU downsampling.
// Intermediate CPU RGBA slices are dropped after wrapping in levelBitmaps (which release CPU
// pixels upon D3D11 upload via DropOnUpload), keeping only the tiny <=256px tail for deeper zoom-out.
// For FitProxy neighbors with deferred sub-mips enabled, sub-level construction is deferred until
// first draw requiring shrink >= 2 or explicit SetDeferSubMips(false)+PrepareDisplayLevels().
// Returns the smallest pre-built level whose longest side is still >= PreviewMaxSide so MakePreview
// scans 4x-16x fewer pixels.
func (a *Asset) PrepareDisplayLevels() *image.RGBA {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	src := a.base
	baseBmp := a.Bitmap
	a.mu.RUnlock()
	if src == nil {
		return nil
	}
	armDropOnUpload(baseBmp)

	aux := getAssetTileAux(a)
	if a.shouldDeferSubMips() {
		aux.subMipsDeferred.Store(true)
		return src
	}

	previewSrc := src
	opaque := !a.HasAlpha
	var built []*image.RGBA
	var builtBmps []*ui.Bitmap
	for max(src.Rect.Dx(), src.Rect.Dy()) > prebuiltMipMaxSide {
		dst := halveSharpRGBAWithMode(src, opaque)
		bmp := ui.NewBitmap(dst)
		armDropOnUpload(bmp)
		built = append(built, dst)
		builtBmps = append(builtBmps, bmp)
		src = dst
		if max(dst.Rect.Dx(), dst.Rect.Dy()) >= PreviewMaxSide {
			previewSrc = dst
		}
	}
	if len(built) > 0 {
		// Drop intermediate CPU slices so levelBitmaps are the sole owners and D3D11
		// DropOnUpload immediately reclaims RAM after upload; keep only the tiny <=256px tail.
		for i := 0; i < len(built)-1; i++ {
			built[i] = nil
		}
		var discard []*ui.Bitmap
		a.mu.Lock()
		if !a.closed.Load() && a.base != nil && len(a.levels) == 0 && len(a.levelBitmaps) == 0 {
			a.levels = built
			a.levelBitmaps = builtBmps
			if a.pixelsReleased.Load() && supportsDropOnUpload(baseBmp) {
				a.base = nil
			}
		} else {
			discard = builtBmps
		}
		a.mu.Unlock()
		for _, bmp := range discard {
			disposeBitmap(bmp)
		}
	}
	aux.subMipsDeferred.Store(false)
	return previewSrc
}

// DisplayBitmap selects a sharp Catmull-Rom / Lanczos-2 mip level for shader minification.
// Dimensions passed to the geometry transform remain those of the original document.
func (a *Asset) DisplayBitmap(shrink float64) *ui.Bitmap {
	if a == nil {
		return nil
	}
	if a.SVG != nil && shrink > 0 {
		return a.vectorBitmap(shrink)
	}
	a.mu.RLock()
	baseBmp := a.Bitmap
	a.mu.RUnlock()
	if shrink < 2 || baseBmp == nil {
		return baseBmp
	}
	if a.HasDeferredSubMips() {
		a.SetDeferSubMips(false)
		a.PrepareDisplayLevels()
	}
	bw, bh := baseBmp.Size()
	if bw <= 1 && bh <= 1 {
		return baseBmp
	}
	target := 0
	rem := shrink
	tw, th := bw, bh
	for rem >= 2 && (tw > 1 || th > 1) {
		target++
		rem /= 2
		tw = (tw + 1) / 2
		th = (th + 1) / 2
	}
	if target == 0 {
		return baseBmp
	}
	idx := target - 1

	a.mu.RLock()
	if idx < len(a.levelBitmaps) && a.levelBitmaps[idx] != nil && !isBitmapEvicted(a.levelBitmaps[idx]) {
		bmp := a.levelBitmaps[idx]
		a.mu.RUnlock()
		return bmp
	}
	tailIdx := -1
	var tailSrc *image.RGBA
	for i := len(a.levels) - 1; i >= 0; i-- {
		if a.levels[i] != nil {
			tailIdx = i
			tailSrc = a.levels[i]
			break
		}
	}
	if tailSrc == nil {
		tailSrc = a.base
	}
	if tailSrc == nil && len(a.levelBitmaps) > 0 {
		bmp := a.levelBitmaps[len(a.levelBitmaps)-1]
		a.mu.RUnlock()
		if bmp != nil {
			return bmp
		}
		return baseBmp
	}
	a.mu.RUnlock()
	if tailSrc == nil {
		if a.Preview != nil && float64(max(bw, bh))/shrink <= float64(PreviewMaxSide)*1.05 {
			if pb := a.EnsurePreviewBitmap(); pb != nil {
				return pb
			}
		}
		return baseBmp
	}

	cur := tailSrc
	var lastBmp *ui.Bitmap
	for lvl := tailIdx + 1; lvl <= idx; lvl++ {
		a.mu.RLock()
		if lvl < len(a.levelBitmaps) && a.levelBitmaps[lvl] != nil {
			lastBmp = a.levelBitmaps[lvl]
			if lvl < len(a.levels) && a.levels[lvl] != nil {
				cur = a.levels[lvl]
			}
			a.mu.RUnlock()
			continue
		}
		a.mu.RUnlock()

		dst := halveSharpRGBAWithMode(cur, !a.HasAlpha)
		bmp := ui.NewBitmap(dst)
		armDropOnUpload(bmp)
		a.mu.Lock()
		if a.Bitmap == nil {
			a.mu.Unlock()
			disposeBitmap(bmp)
			return nil
		}
		if lvl < len(a.levelBitmaps) && a.levelBitmaps[lvl] != nil {
			lastBmp = a.levelBitmaps[lvl]
			if lvl < len(a.levels) && a.levels[lvl] != nil {
				cur = a.levels[lvl]
			} else {
				cur = dst
			}
			a.mu.Unlock()
			disposeBitmap(bmp)
			continue
		}
		for len(a.levels) < lvl {
			a.levels = append(a.levels, nil)
		}
		for len(a.levelBitmaps) < lvl {
			a.levelBitmaps = append(a.levelBitmaps, nil)
		}
		if lvl == len(a.levels) {
			a.levels = append(a.levels, dst)
		} else {
			a.levels[lvl] = dst
		}
		if lvl == len(a.levelBitmaps) {
			a.levelBitmaps = append(a.levelBitmaps, bmp)
		} else {
			a.levelBitmaps[lvl] = bmp
		}
		cur = dst
		lastBmp = bmp
		a.mu.Unlock()
	}
	if lastBmp == nil {
		return baseBmp
	}
	return lastBmp
}

var (
	sharpSlabPool sync.Pool
	srgbToLin14   [256]uint16
	lin14ToSrgb   [16384]uint8
)

func init() {
	for i := range 256 {
		srgbToLin14[i] = uint16(math.Round(radiance.Linear(float64(i)/255.0) * 16383.0))
	}
	for i := range 16384 {
		lin14ToSrgb[i] = uint8(math.Round(radiance.SRGB(float64(i)/16383.0) * 255.0))
	}
}

func getSharpSlab(n int) *[]int32 {
	if v := sharpSlabPool.Get(); v != nil {
		sp := v.(*[]int32)
		if cap(*sp) >= n {
			*sp = (*sp)[:n]
			return sp
		}
	}
	s := make([]int32, n)
	return &s
}

func putSharpSlab(sp *[]int32) {
	if sp != nil && cap(*sp) <= 1<<20 {
		sharpSlabPool.Put(sp)
	}
}

// halveSharpRGBA downsamples src by 2x using an exact separable 6-tap Lanczos-3 kernel
// ([+6, -35, +157, +157, -35, +6] / 256) in linear light with a per-worker L2-cache-resident
// 6-row ring buffer, conserving optical energy while preserving premultiplied alpha invariants.
func halveSharpRGBA(src *image.RGBA) *image.RGBA {
	return halveSharpRGBAWithMode(src, false)
}

func halveSharpRGBAWithMode(src *image.RGBA, opaque bool) *image.RGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := (w+1)/2, (h+1)/2
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	if w <= 0 || h <= 0 {
		return dst
	}
	innerStart := min(1, dw)
	innerEnd := max((w-3)/2, innerStart)
	if innerEnd > dw {
		innerEnd = dw
	}

	if opaque {
		stride32 := dw * 3
		filterRowRGB := func(sy int, out []int32) {
			if sy < 0 {
				sy = 0
			} else if sy >= h {
				sy = h - 1
			}
			srow := src.Pix[sy*src.Stride : sy*src.Stride+w*4]
			loadAt := func(o int) (int32, int32, int32) {
				return int32(srgbToLin14[srow[o]]), int32(srgbToLin14[srow[o+1]]), int32(srgbToLin14[srow[o+2]])
			}
			for x := 0; x < innerStart; x++ {
				r0, g0, b0 := loadAt(max(2*x-2, 0) * 4)
				r1, g1, b1 := loadAt(max(2*x-1, 0) * 4)
				r2, g2, b2 := loadAt(min(2*x, w-1) * 4)
				r3, g3, b3 := loadAt(min(2*x+1, w-1) * 4)
				r4, g4, b4 := loadAt(min(2*x+2, w-1) * 4)
				r5, g5, b5 := loadAt(min(2*x+3, w-1) * 4)
				d := x * 3
				out[d+0] = 6*(r0+r5) - 35*(r1+r4) + 157*(r2+r3)
				out[d+1] = 6*(g0+g5) - 35*(g1+g4) + 157*(g2+g3)
				out[d+2] = 6*(b0+b5) - 35*(b1+b4) + 157*(b2+b3)
			}
			if innerEnd > innerStart {
				n := innerEnd - innerStart
				s := srow[(2*innerStart-2)*4 : (2*(innerEnd-1)+3)*4+4]
				dstOut := out[innerStart*3 : innerEnd*3]
				_ = s[n*8+15]
				_ = dstOut[n*3-1]
				r0, g0, b0 := int32(srgbToLin14[s[0]]), int32(srgbToLin14[s[1]]), int32(srgbToLin14[s[2]])
				r1, g1, b1 := int32(srgbToLin14[s[4]]), int32(srgbToLin14[s[5]]), int32(srgbToLin14[s[6]])
				r2, g2, b2 := int32(srgbToLin14[s[8]]), int32(srgbToLin14[s[9]]), int32(srgbToLin14[s[10]])
				r3, g3, b3 := int32(srgbToLin14[s[12]]), int32(srgbToLin14[s[13]]), int32(srgbToLin14[s[14]])
				so := 16
				d := 0
				for range n {
					r4, g4, b4 := int32(srgbToLin14[s[so+0]]), int32(srgbToLin14[s[so+1]]), int32(srgbToLin14[s[so+2]])
					r5, g5, b5 := int32(srgbToLin14[s[so+4]]), int32(srgbToLin14[s[so+5]]), int32(srgbToLin14[s[so+6]])
					dstOut[d+0] = 6*(r0+r5) - 35*(r1+r4) + 157*(r2+r3)
					dstOut[d+1] = 6*(g0+g5) - 35*(g1+g4) + 157*(g2+g3)
					dstOut[d+2] = 6*(b0+b5) - 35*(b1+b4) + 157*(b2+b3)
					r0, g0, b0 = r2, g2, b2
					r1, g1, b1 = r3, g3, b3
					r2, g2, b2 = r4, g4, b4
					r3, g3, b3 = r5, g5, b5
					so += 8
					d += 3
				}
			}
			for x := innerEnd; x < dw; x++ {
				r0, g0, b0 := loadAt(max(2*x-2, 0) * 4)
				r1, g1, b1 := loadAt(max(2*x-1, 0) * 4)
				r2, g2, b2 := loadAt(min(2*x, w-1) * 4)
				r3, g3, b3 := loadAt(min(2*x+1, w-1) * 4)
				r4, g4, b4 := loadAt(min(2*x+2, w-1) * 4)
				r5, g5, b5 := loadAt(min(2*x+3, w-1) * 4)
				d := x * 3
				out[d+0] = 6*(r0+r5) - 35*(r1+r4) + 157*(r2+r3)
				out[d+1] = 6*(g0+g5) - 35*(g1+g4) + 157*(g2+g3)
				out[d+2] = 6*(b0+b5) - 35*(b1+b4) + 157*(b2+b3)
			}
		}
		runRowsRange(dh, func(y0, y1 int) {
			if y0 >= y1 {
				return
			}
			sp := getSharpSlab(stride32 * 6)
			defer putSharpSlab(sp)
			slab := *sp
			r0 := slab[0:stride32]
			r1 := slab[stride32 : 2*stride32]
			r2 := slab[2*stride32 : 3*stride32]
			r3 := slab[3*stride32 : 4*stride32]
			r4 := slab[4*stride32 : 5*stride32]
			r5 := slab[5*stride32 : 6*stride32]

			filterRowRGB(2*y0-2, r0)
			filterRowRGB(2*y0-1, r1)
			filterRowRGB(2*y0, r2)
			filterRowRGB(2*y0+1, r3)
			filterRowRGB(2*y0+2, r4)
			filterRowRGB(2*y0+3, r5)

			for y := y0; y < y1; y++ {
				if y > y0 {
					r0, r1, r2, r3, r4, r5 = r2, r3, r4, r5, r0, r1
					filterRowRGB(2*y+2, r4)
					filterRowRGB(2*y+3, r5)
				}
				drow := dst.Pix[y*dst.Stride : y*dst.Stride+dw*4]
				_ = r0[stride32-1]
				_ = r1[stride32-1]
				_ = r2[stride32-1]
				_ = r3[stride32-1]
				_ = r4[stride32-1]
				_ = r5[stride32-1]
				_ = drow[dw*4-1]
				for x := 0; x < dw; x++ {
					i := x * 3
					rv := (6*(r0[i+0]+r5[i+0]) - 35*(r1[i+0]+r4[i+0]) + 157*(r2[i+0]+r3[i+0]) + 32768) >> 16
					gv := (6*(r0[i+1]+r5[i+1]) - 35*(r1[i+1]+r4[i+1]) + 157*(r2[i+1]+r3[i+1]) + 32768) >> 16
					bv := (6*(r0[i+2]+r5[i+2]) - 35*(r1[i+2]+r4[i+2]) + 157*(r2[i+2]+r3[i+2]) + 32768) >> 16
					if rv < 0 {
						rv = 0
					} else if rv > 16383 {
						rv = 16383
					}
					if gv < 0 {
						gv = 0
					} else if gv > 16383 {
						gv = 16383
					}
					if bv < 0 {
						bv = 0
					} else if bv > 16383 {
						bv = 16383
					}
					binary.LittleEndian.PutUint32(drow[x*4:], uint32(lin14ToSrgb[rv])|uint32(lin14ToSrgb[gv])<<8|uint32(lin14ToSrgb[bv])<<16|0xFF000000)
				}
			}
		})
		return dst
	}

	// Alpha path: unpremultiply straight sRGB, linearize to 14-bit, re-premultiply by alpha,
	// filter (lr, lg, lb, a) in int32, then unpremultiply linear -> sRGB -> premultiply sRGB.
	loadPremulLin := func(r, g, b, a uint8) (int32, int32, int32, int32) {
		if a == 0 {
			return 0, 0, 0, 0
		}
		if a == 255 {
			return int32(srgbToLin14[r]), int32(srgbToLin14[g]), int32(srgbToLin14[b]), 255
		}
		ai := int32(a)
		sr := (int32(min(r, a))*255 + ai/2) / ai
		sg := (int32(min(g, a))*255 + ai/2) / ai
		sb := (int32(min(b, a))*255 + ai/2) / ai
		if sr > 255 {
			sr = 255
		}
		if sg > 255 {
			sg = 255
		}
		if sb > 255 {
			sb = 255
		}
		lr := (int32(srgbToLin14[sr])*ai + 127) / 255
		lg := (int32(srgbToLin14[sg])*ai + 127) / 255
		lb := (int32(srgbToLin14[sb])*ai + 127) / 255
		return lr, lg, lb, ai
	}
	stride32 := dw * 4
	filterRow := func(sy int, out []int32) {
		if sy < 0 {
			sy = 0
		} else if sy >= h {
			sy = h - 1
		}
		srow := src.Pix[sy*src.Stride : sy*src.Stride+w*4]
		loadAt := func(o int) (int32, int32, int32, int32) {
			return loadPremulLin(srow[o], srow[o+1], srow[o+2], srow[o+3])
		}
		for x := 0; x < innerStart; x++ {
			r0, g0, b0, a0 := loadAt(max(2*x-2, 0) * 4)
			r1, g1, b1, a1 := loadAt(max(2*x-1, 0) * 4)
			r2, g2, b2, a2 := loadAt(min(2*x, w-1) * 4)
			r3, g3, b3, a3 := loadAt(min(2*x+1, w-1) * 4)
			r4, g4, b4, a4 := loadAt(min(2*x+2, w-1) * 4)
			r5, g5, b5, a5 := loadAt(min(2*x+3, w-1) * 4)
			d := x * 4
			out[d+0] = 6*(r0+r5) - 35*(r1+r4) + 157*(r2+r3)
			out[d+1] = 6*(g0+g5) - 35*(g1+g4) + 157*(g2+g3)
			out[d+2] = 6*(b0+b5) - 35*(b1+b4) + 157*(b2+b3)
			out[d+3] = 6*(a0+a5) - 35*(a1+a4) + 157*(a2+a3)
		}
		if innerEnd > innerStart {
			n := innerEnd - innerStart
			s := srow[(2*innerStart-2)*4 : (2*(innerEnd-1)+3)*4+4]
			dstOut := out[innerStart*4 : innerEnd*4]
			_ = s[n*8+15]
			_ = dstOut[n*4-1]
			r0, g0, b0, a0 := loadPremulLin(s[0], s[1], s[2], s[3])
			r1, g1, b1, a1 := loadPremulLin(s[4], s[5], s[6], s[7])
			r2, g2, b2, a2 := loadPremulLin(s[8], s[9], s[10], s[11])
			r3, g3, b3, a3 := loadPremulLin(s[12], s[13], s[14], s[15])
			so := 16
			d := 0
			for range n {
				r4, g4, b4, a4 := loadPremulLin(s[so+0], s[so+1], s[so+2], s[so+3])
				r5, g5, b5, a5 := loadPremulLin(s[so+4], s[so+5], s[so+6], s[so+7])
				dstOut[d+0] = 6*(r0+r5) - 35*(r1+r4) + 157*(r2+r3)
				dstOut[d+1] = 6*(g0+g5) - 35*(g1+g4) + 157*(g2+g3)
				dstOut[d+2] = 6*(b0+b5) - 35*(b1+b4) + 157*(b2+b3)
				dstOut[d+3] = 6*(a0+a5) - 35*(a1+a4) + 157*(a2+a3)
				r0, g0, b0, a0 = r2, g2, b2, a2
				r1, g1, b1, a1 = r3, g3, b3, a3
				r2, g2, b2, a2 = r4, g4, b4, a4
				r3, g3, b3, a3 = r5, g5, b5, a5
				so += 8
				d += 4
			}
		}
		for x := innerEnd; x < dw; x++ {
			r0, g0, b0, a0 := loadAt(max(2*x-2, 0) * 4)
			r1, g1, b1, a1 := loadAt(max(2*x-1, 0) * 4)
			r2, g2, b2, a2 := loadAt(min(2*x, w-1) * 4)
			r3, g3, b3, a3 := loadAt(min(2*x+1, w-1) * 4)
			r4, g4, b4, a4 := loadAt(min(2*x+2, w-1) * 4)
			r5, g5, b5, a5 := loadAt(min(2*x+3, w-1) * 4)
			d := x * 4
			out[d+0] = 6*(r0+r5) - 35*(r1+r4) + 157*(r2+r3)
			out[d+1] = 6*(g0+g5) - 35*(g1+g4) + 157*(g2+g3)
			out[d+2] = 6*(b0+b5) - 35*(b1+b4) + 157*(b2+b3)
			out[d+3] = 6*(a0+a5) - 35*(a1+a4) + 157*(a2+a3)
		}
	}

	runRowsRange(dh, func(y0, y1 int) {
		if y0 >= y1 {
			return
		}
		sp := getSharpSlab(stride32 * 6)
		defer putSharpSlab(sp)
		slab := *sp
		r0 := slab[0:stride32]
		r1 := slab[stride32 : 2*stride32]
		r2 := slab[2*stride32 : 3*stride32]
		r3 := slab[3*stride32 : 4*stride32]
		r4 := slab[4*stride32 : 5*stride32]
		r5 := slab[5*stride32 : 6*stride32]

		filterRow(2*y0-2, r0)
		filterRow(2*y0-1, r1)
		filterRow(2*y0, r2)
		filterRow(2*y0+1, r3)
		filterRow(2*y0+2, r4)
		filterRow(2*y0+3, r5)

		for y := y0; y < y1; y++ {
			if y > y0 {
				r0, r1, r2, r3, r4, r5 = r2, r3, r4, r5, r0, r1
				filterRow(2*y+2, r4)
				filterRow(2*y+3, r5)
			}
			drow := dst.Pix[y*dst.Stride : y*dst.Stride+dw*4]
			_ = r0[stride32-1]
			_ = r1[stride32-1]
			_ = r2[stride32-1]
			_ = r3[stride32-1]
			_ = r4[stride32-1]
			_ = r5[stride32-1]
			_ = drow[dw*4-1]
			for x := 0; x < dw; x++ {
				i := x * 4
				a := (6*(r0[i+3]+r5[i+3]) - 35*(r1[i+3]+r4[i+3]) + 157*(r2[i+3]+r3[i+3]) + 32768) >> 16
				if a <= 0 {
					binary.LittleEndian.PutUint32(drow[i:], 0)
					continue
				}
				if a > 255 {
					a = 255
				}
				lvR := (6*(r0[i+0]+r5[i+0]) - 35*(r1[i+0]+r4[i+0]) + 157*(r2[i+0]+r3[i+0]) + 32768) >> 16
				lvG := (6*(r0[i+1]+r5[i+1]) - 35*(r1[i+1]+r4[i+1]) + 157*(r2[i+1]+r3[i+1]) + 32768) >> 16
				lvB := (6*(r0[i+2]+r5[i+2]) - 35*(r1[i+2]+r4[i+2]) + 157*(r2[i+2]+r3[i+2]) + 32768) >> 16
				uR := (lvR*255 + a/2) / a
				uG := (lvG*255 + a/2) / a
				uB := (lvB*255 + a/2) / a
				if uR < 0 {
					uR = 0
				} else if uR > 16383 {
					uR = 16383
				}
				if uG < 0 {
					uG = 0
				} else if uG > 16383 {
					uG = 16383
				}
				if uB < 0 {
					uB = 0
				} else if uB > 16383 {
					uB = 16383
				}
				rv := (int32(lin14ToSrgb[uR])*a + 127) / 255
				gv := (int32(lin14ToSrgb[uG])*a + 127) / 255
				bv := (int32(lin14ToSrgb[uB])*a + 127) / 255
				binary.LittleEndian.PutUint32(drow[i:], uint32(rv)|uint32(gv)<<8|uint32(bv)<<16|uint32(a)<<24)
			}
		}
	})
	return dst
}

func halveRGBA(src *image.RGBA) *image.RGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := (w+1)/2, (h+1)/2
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	evenW := w / 2
	runRowsRange(dh, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			a := src.Pix[2*y*src.Stride : 2*y*src.Stride+w*4]
			bY := min(2*y+1, h-1)
			b := src.Pix[bY*src.Stride : bY*src.Stride+w*4]
			row := dst.Pix[y*dst.Stride : y*dst.Stride+dw*4]
			if evenW > 0 {
				_ = a[evenW*8-1]
				_ = b[evenW*8-1]
				_ = row[evenW*4-1]
			}
			for x := 0; x < evenW; x++ {
				i := x * 8
				d := x * 4
				ap := binary.LittleEndian.Uint64(a[i:])
				bp := binary.LittleEndian.Uint64(b[i:])
				// Sum each byte in a 16-bit lane, leaving room for the carries.
				const mask = 0x00FF00FF
				a0, a1 := uint32(ap), uint32(ap>>32)
				b0, b1 := uint32(bp), uint32(bp>>32)
				rb := ((a0 & mask) + (a1 & mask) + (b0 & mask) + (b1 & mask) + 0x00020002) >> 2
				ga := ((a0 >> 8 & mask) + (a1 >> 8 & mask) + (b0 >> 8 & mask) + (b1 >> 8 & mask) + 0x00020002) >> 2
				binary.LittleEndian.PutUint32(row[d:], (rb&mask)|((ga&mask)<<8))
			}
			if evenW < dw {
				i := evenW * 8
				d := evenW * 4
				row[d+0] = byte((uint32(a[i+0]) + uint32(b[i+0]) + 1) >> 1)
				row[d+1] = byte((uint32(a[i+1]) + uint32(b[i+1]) + 1) >> 1)
				row[d+2] = byte((uint32(a[i+2]) + uint32(b[i+2]) + 1) >> 1)
				row[d+3] = byte((uint32(a[i+3]) + uint32(b[i+3]) + 1) >> 1)
			}
		}
	})
	return dst
}

const (
	defaultGPUSafeMaxDim = 12288
	gpuSafeMaxDim        = defaultGPUSafeMaxDim
	minGPUSafeMaxDim     = 4096
	gpuSafeMaxPixels     = 64 << 20
)

var gpuMaxTextureDim atomic.Int32

// GPUSafeMaxDim returns the active maximum 2D GPU texture dimension enforced for display
// clamping, dynamically capped to the active GPU renderer's feature-level limit (e.g. 8192
// on D3D11 FL 10_0/10_1, up to 12288 on FL 11_0+).
func GPUSafeMaxDim() int {
	if v := int(gpuMaxTextureDim.Load()); v >= minGPUSafeMaxDim {
		return v
	}
	return defaultGPUSafeMaxDim
}

// SetGPUMaxTextureDim updates the runtime GPU maximum 2D texture dimension cap (clamped to
// [4096, 12288]; passing <=0 resets to default 12288).
func SetGPUMaxTextureDim(dim int) {
	if dim <= 0 {
		gpuMaxTextureDim.Store(defaultGPUSafeMaxDim)
		return
	}
	if dim < minGPUSafeMaxDim {
		dim = minGPUSafeMaxDim
	} else if dim > defaultGPUSafeMaxDim {
		dim = defaultGPUSafeMaxDim
	}
	gpuMaxTextureDim.Store(int32(dim))
}

// SyncGPUMaxTextureDim queries a renderer/painter/context implementing MaxTextureDim() int
// and updates the runtime GPU texture cap accordingly.
func SyncGPUMaxTextureDim(target any) int {
	if target != nil {
		if q, ok := target.(interface{ MaxTextureDim() int }); ok {
			if dim := q.MaxTextureDim(); dim > 0 {
				SetGPUMaxTextureDim(dim)
			}
		}
	}
	return GPUSafeMaxDim()
}

// gpuSafeDims computes GPU-safe dimensions fitting within hardware texture limits
// (<=GPUSafeMaxDim() per side and <=64MP total pixels).
func gpuSafeDims(w, h int) (dw, dh int, clamped bool) {
	if w <= 0 || h <= 0 {
		return w, h, false
	}
	maxDim := GPUSafeMaxDim()
	if w <= maxDim && h <= maxDim && uint64(w)*uint64(h) <= gpuSafeMaxPixels {
		return w, h, false
	}
	scale := 1.0
	if w > maxDim {
		scale = min(scale, float64(maxDim)/float64(w))
	}
	if h > maxDim {
		scale = min(scale, float64(maxDim)/float64(h))
	}
	if uint64(w)*uint64(h) > gpuSafeMaxPixels {
		scale = min(scale, math.Sqrt(float64(gpuSafeMaxPixels)/(float64(w)*float64(h))))
	}
	return max(int(math.Round(float64(w)*scale)), 1), max(int(math.Round(float64(h)*scale)), 1), true
}

type boxAxisSpan struct {
	i0, i1 int
	w0, w1 float64
}

func buildBoxSpans(srcLen, dstLen int) []boxAxisSpan {
	scale := float64(srcLen) / float64(dstLen)
	spans := make([]boxAxisSpan, dstLen)
	for i := range dstLen {
		f0 := float64(i) * scale
		f1 := float64(i+1) * scale
		if f1 > float64(srcLen) {
			f1 = float64(srcLen)
		}
		i0 := int(math.Floor(f0))
		i1 := min(max(int(math.Ceil(f1)), i0+1), srcLen)
		var w0, w1 float64
		if i1-i0 == 1 {
			w0 = f1 - f0
			w1 = 0
		} else {
			w0 = float64(i0+1) - f0
			w1 = f1 - float64(i1-1)
		}
		spans[i] = boxAxisSpan{i0: i0, i1: i1, w0: w0, w1: w1}
	}
	return spans
}

// clampDisplayTextureRGBA guarantees an RGBA image fits safely within hardware GPU texture
// caps (<=GPUSafeMaxDim() per side and <=64MP) using full-support parallel area-weighted
// box downsampling (zero strided subsampling aliasing).
func clampDisplayTextureRGBA(src *image.RGBA) (*image.RGBA, bool) {
	if src == nil {
		return nil, false
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dw, dh, clamped := gpuSafeDims(w, h)
	if !clamped {
		return src, false
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	xSpans := buildBoxSpans(w, dw)
	ySpans := buildBoxSpans(h, dh)
	runRowsRange(dh, func(y0, y1 int) {
		acc := make([]float64, dw*4)
		for y := y0; y < y1; y++ {
			clear(acc)
			ys := ySpans[y]
			var yWeightSum float64
			for sy := ys.i0; sy < ys.i1; sy++ {
				wy := 1.0
				if sy == ys.i0 {
					wy = ys.w0
				} else if sy == ys.i1-1 {
					wy = ys.w1
				}
				yWeightSum += wy
				srow := src.Pix[sy*src.Stride:]
				for x := 0; x < dw; x++ {
					xs := xSpans[x]
					var r, g, b, a float64
					// First pixel with fractional left overlap w0.
					o0 := xs.i0 * 4
					r += float64(srow[o0+0]) * xs.w0
					g += float64(srow[o0+1]) * xs.w0
					b += float64(srow[o0+2]) * xs.w0
					a += float64(srow[o0+3]) * xs.w0
					// Interior full-coverage pixels (weight 1.0).
					for sx := xs.i0 + 1; sx < xs.i1-1; sx++ {
						o := sx * 4
						r += float64(srow[o+0])
						g += float64(srow[o+1])
						b += float64(srow[o+2])
						a += float64(srow[o+3])
					}
					// Last pixel with fractional right overlap w1 (when span covers >=2 source pixels).
					if xs.i1-1 > xs.i0 && xs.w1 > 0 {
						o1 := (xs.i1 - 1) * 4
						r += float64(srow[o1+0]) * xs.w1
						g += float64(srow[o1+1]) * xs.w1
						b += float64(srow[o1+2]) * xs.w1
						a += float64(srow[o1+3]) * xs.w1
					}
					ao := x * 4
					acc[ao+0] += r * wy
					acc[ao+1] += g * wy
					acc[ao+2] += b * wy
					acc[ao+3] += a * wy
				}
			}
			drow := dst.Pix[y*dst.Stride:]
			for x := 0; x < dw; x++ {
				xs := xSpans[x]
				xWeightSum := xs.w0 + xs.w1 + float64(max(xs.i1-xs.i0-2, 0))
				area := xWeightSum * yWeightSum
				if area <= 0 {
					continue
				}
				inv := 1.0 / area
				ao := x * 4
				do := x * 4
				drow[do+0] = uint8(min(max(int(math.Round(acc[ao+0]*inv)), 0), 255))
				drow[do+1] = uint8(min(max(int(math.Round(acc[ao+1]*inv)), 0), 255))
				drow[do+2] = uint8(min(max(int(math.Round(acc[ao+2]*inv)), 0), 255))
				drow[do+3] = uint8(min(max(int(math.Round(acc[ao+3]*inv)), 0), 255))
			}
		}
	})
	return dst, true
}

func (a *Asset) vectorBitmap(shrink float64) *ui.Bitmap {
	a.mu.RLock()
	baseBmp := a.Bitmap
	a.mu.RUnlock()
	if baseBmp == nil || a.SVG == nil {
		return baseBmp
	}
	side := max(a.Width, a.Height)
	target := float64(side) / shrink
	bw, bh := baseBmp.Size()
	if target <= float64(max(bw, bh)) {
		return baseBmp
	}
	scale := math.Exp2(math.Ceil(math.Log2(target/float64(side))*2) / 2)
	scale = min(scale, 8192/float64(side), math.Sqrt((24<<20)/(float64(a.Width)*float64(a.Height))))
	w, h := max(1, int(math.Ceil(float64(a.Width)*scale))), max(1, int(math.Ceil(float64(a.Height)*scale)))
	sideKey := max(w, h)
	a.mu.RLock()
	curSide := a.svgLevelSide
	curLvl := a.svgLevel
	a.mu.RUnlock()
	if curSide != sideKey || curLvl == nil {
		bmp := ui.NewBitmap(a.SVG.Image(w, h, color.White))
		armDropOnUpload(bmp)
		var discard *ui.Bitmap
		a.mu.Lock()
		if a.closed.Load() {
			discard = bmp
			bmp = nil
		} else if a.svgLevelSide != sideKey || a.svgLevel == nil {
			discard = a.svgLevel
			a.svgLevel = bmp
			a.svgLevelSide = sideKey
		} else {
			discard = bmp
			bmp = a.svgLevel
		}
		a.mu.Unlock()
		disposeBitmap(discard)
		return bmp
	}
	return curLvl
}

// stripSVGXMLProlog removes leading UTF-8 BOM, <?xml ...?> processing instructions, <!DOCTYPE ...>,
// and HTML/XML comments before the root <svg> element so nested SVG viewport wrappers parse cleanly.
func stripSVGXMLProlog(data []byte) []byte {
	b := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	for {
		b = bytes.TrimSpace(b)
		switch {
		case bytes.HasPrefix(b, []byte("<?")):
			end := bytes.Index(b, []byte("?>"))
			if end < 0 {
				return b
			}
			b = b[end+2:]
		case bytes.HasPrefix(b, []byte("<!--")):
			end := bytes.Index(b, []byte("-->"))
			if end < 0 {
				return b
			}
			b = b[end+3:]
		case bytes.HasPrefix(b, []byte("<!DOCTYPE")) || bytes.HasPrefix(b, []byte("<!doctype")):
			// Handle optional internal subset [...]
			depth := 0
			inBracket := false
			end := -1
			for i := 0; i < len(b); i++ {
				switch b[i] {
				case '[':
					inBracket = true
				case ']':
					inBracket = false
				case '<':
					if !inBracket {
						depth++
					}
				case '>':
					if !inBracket {
						depth--
						if depth <= 0 {
							end = i
						}
					}
				}
				if end >= 0 {
					break
				}
			}
			if end < 0 {
				return b
			}
			b = b[end+1:]
		default:
			return b
		}
	}
}

func hashSVGData(data []byte) uint64 {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	h := uint64(offset64)
	for _, b := range data {
		h ^= uint64(b)
		h *= prime64
	}
	return h
}

// cachedSVGDoc returns the cached parsed *ui.SVG document (dark scheme) for a.svgData so
// 768x768 deep-zoom SVG tiles never re-parse XML/CSS from scratch per tile.
func (a *Asset) cachedSVGDoc(aux *assetTileAux) (*ui.SVG, []byte, error) {
	data := a.svgData
	if len(data) == 0 {
		return a.SVG, nil, nil
	}
	h := hashSVGData(data)
	n := len(data)

	a.svgTileMu.Lock()
	if aux.svgCachedDoc != nil && aux.svgCachedLen == n && aux.svgCachedHash == h {
		doc, inner := aux.svgCachedDoc, aux.svgCachedInner
		a.svgTileMu.Unlock()
		return doc, inner, nil
	}
	hadCached := aux.svgCachedDoc != nil
	a.svgTileMu.Unlock()

	var doc *ui.SVG
	if a.SVG != nil && !hadCached {
		// Reuse the already-parsed SVG DOM produced by decodeSVG(data).
		doc = a.SVG.WithDark(true)
	} else {
		parsed, err := ui.ParseSVG(data)
		if err != nil {
			return nil, nil, err
		}
		doc = parsed.WithDark(true)
	}

	var inner []byte
	if _, ok := any(doc).(regionSVGRenderer); !ok {
		inner = stripSVGXMLProlog(data)
	}

	a.svgTileMu.Lock()
	aux.svgCachedDoc = doc
	aux.svgCachedLen = n
	aux.svgCachedHash = h
	aux.svgCachedInner = inner
	a.svgTileMu.Unlock()
	return doc, inner, nil
}

func renderSVGTile(doc *ui.SVG, innerSVG []byte, aw, ah, side int, key [3]int, density float64) (image.Image, error) {
	vx := float64(key[1]*side) / density
	vy := float64(key[2]*side) / density
	vw := float64(side) / density
	if rr, ok := any(doc).(regionSVGRenderer); ok && doc != nil {
		return rr.ImageRegion(side, side, vx, vy, vw, vw, float64(aw), float64(ah), color.White), nil
	}
	if fn := testOnSVGTileFallbackParse; fn != nil {
		fn()
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="%g %g %g %g"><svg width="%d" height="%d">`,
		side, side, vx, vy, vw, vw, aw, ah)
	buf.Write(innerSVG)
	buf.WriteString("</svg></svg>")
	tile, err := ui.ParseSVG(buf.Bytes())
	if err != nil {
		return nil, err
	}
	return tile.WithDark(true).Image(side, side, color.White), nil
}

// DrawVectorRegion draws only visible SVG tiles at the current physical pixel density,
// rasterizing missing tiles asynchronously off the UI thread while showing the cached fallback
// bitmap underneath so deep SVG zoom never stalls the 120Hz frame loop.
// A monotonic tileGen cancels stale zoom-level rasterization jobs and a single worker cap
// prevents CPU storms during continuous pinch/wheel zooming.
func (a *Asset) DrawVectorRegion(p *ui.Painter, dst, visible ui.Rect, onReady ...func()) bool {
	var opt RasterRegionOptions
	if len(onReady) > 0 {
		opt.OnReady = onReady[0]
	}
	return a.DrawVectorRegionWith(p, dst, visible, opt)
}

// DrawVectorRegionWith is DrawVectorRegion with optional custom shader tile drawing (DrawTile).
func (a *Asset) DrawVectorRegionWith(p *ui.Painter, dst, visible ui.Rect, opt RasterRegionOptions) bool {
	if len(a.svgData) == 0 || dst.W <= 0 || dst.H <= 0 {
		return false
	}
	SyncGPUMaxTextureDim(p)
	const side = 768
	ps := p.Scale()
	if ps <= 0 {
		ps = 1
	}
	scale := float64(max(ps, 0.25))
	level := int(math.Ceil(math.Log2(max(float64(dst.W)*scale/float64(a.Width), float64(dst.H)*scale/float64(a.Height))) * 4))
	density := math.Exp2(float64(level) / 4)
	tw, th := float32(side/(density*float64(a.Width)))*dst.W, float32(side/(density*float64(a.Height)))*dst.H
	left, top := max(visible.X, dst.X), max(visible.Y, dst.Y)
	right, bottom := min(visible.X+visible.W, dst.X+dst.W), min(visible.Y+visible.H, dst.Y+dst.H)
	if left >= right || top >= bottom {
		return true
	}

	notify := opt.OnReady

	type tileDraw struct {
		key [3]int
		r   ui.Rect
		bmp *ui.Bitmap
	}
	var draws []tileDraw
	var missing [][3]int
	var evictedToDispose []*ui.Bitmap
	var spawnWorker bool

	aux := getAssetTileAux(a)
	a.svgTileMu.Lock()
	if len(a.svgTileEvicted) > 0 {
		evictedToDispose = a.svgTileEvicted
		a.svgTileEvicted = nil
	}
	if a.svgTiles == nil {
		a.svgTiles = make(map[[3]int]*ui.Bitmap)
	}
	if a.svgTilePending == nil {
		a.svgTilePending = make(map[[3]int]bool)
	}
	// Advance monotonic tileGen whenever the requested zoom level changes so any in-flight
	// worker immediately cancels stale zoom-level tiles instead of wasting CPU.
	if !aux.svgHasLevel || aux.svgLastLevel != level {
		aux.svgHasLevel = true
		aux.svgLastLevel = level
		gen := aux.svgGen.Add(1)
		clear(a.svgTilePending)
		aux.svgQueue = aux.svgQueue[:0]
		aux.svgQueueGen = gen
	}
	curGen := aux.svgGen.Load()
	for y := int(math.Floor(float64((top - dst.Y) / th))); dst.Y+float32(y)*th < bottom; y++ {
		for x := int(math.Floor(float64((left - dst.X) / tw))); dst.X+float32(x)*tw < right; x++ {
			key := [3]int{level, x, y}
			tr := ui.Rect{X: dst.X + float32(x)*tw, Y: dst.Y + float32(y)*th, W: tw, H: th}
			bmp := a.svgTiles[key]
			if bmp != nil && isBitmapEvicted(bmp) {
				evictedToDispose = append(evictedToDispose, bmp)
				delete(a.svgTiles, key)
				bmp = nil
			}
			draws = append(draws, tileDraw{key: key, r: tr, bmp: bmp})
			if bmp == nil && !a.svgTilePending[key] {
				a.svgTilePending[key] = true
				missing = append(missing, key)
			}
		}
	}
	if len(missing) > 0 && notify != nil {
		if aux.svgQueueGen != curGen {
			aux.svgQueue = append(aux.svgQueue[:0], missing...)
			aux.svgQueueGen = curGen
		} else {
			aux.svgQueue = append(aux.svgQueue, missing...)
		}
		aux.svgQueueDensity = density
		aux.svgNotify = notify
		if !aux.svgWorkerRunning {
			aux.svgWorkerRunning = true
			spawnWorker = true
		}
	}
	a.svgTileMu.Unlock()
	for _, ev := range evictedToDispose {
		disposeBitmap(ev)
	}

	if spawnWorker {
		doc, innerSVG, err := a.cachedSVGDoc(aux)
		if err != nil {
			a.svgTileMu.Lock()
			aux.svgWorkerRunning = false
			aux.svgQueue = nil
			clear(a.svgTilePending)
			a.svgTileMu.Unlock()
			return false
		}
		aw, ah := a.Width, a.Height
		go a.runSVGTileWorker(aux, doc, innerSVG, aw, ah, side)
	} else if len(missing) > 0 && notify == nil {
		// Synchronous fallback when no async repaint callback is provided (e.g. headless tests).
		doc, innerSVG, err := a.cachedSVGDoc(aux)
		if err != nil {
			a.svgTileMu.Lock()
			for _, k := range missing {
				delete(a.svgTilePending, k)
			}
			a.svgTileMu.Unlock()
			return false
		}
		aw, ah := a.Width, a.Height
		for i := range draws {
			if draws[i].bmp != nil {
				continue
			}
			key := draws[i].key
			img, err := renderSVGTile(doc, innerSVG, aw, ah, side, key, density)
			if err != nil || img == nil {
				a.svgTileMu.Lock()
				delete(a.svgTilePending, key)
				a.svgTileMu.Unlock()
				return false
			}
			bmp := ui.NewBitmap(img)
			armEvictableDropOnUpload(bmp)
			var evicted *ui.Bitmap
			a.svgTileMu.Lock()
			delete(a.svgTilePending, key)
			if a.svgTiles != nil {
				if len(a.tileOrder) >= 64 {
					evicted = a.svgTiles[a.tileOrder[0]]
					delete(a.svgTiles, a.tileOrder[0])
					a.tileOrder = a.tileOrder[1:]
				}
				a.svgTiles[key] = bmp
				a.tileOrder = append(a.tileOrder, key)
			}
			a.svgTileMu.Unlock()
			disposeBitmap(evicted)
			draws[i].bmp = bmp
		}
	}

	drawTile := func(bmp *ui.Bitmap, tileRect, expandedRect ui.Rect) {
		if opt.DrawTile != nil {
			opt.DrawTile(p, bmp, tileRect, expandedRect)
			return
		}
		p.Image(bmp, expandedRect, ui.FillBox)
	}

	// Paint fallback base bitmap underneath if any tile is still pending async rasterization.
	anyMissing := false
	for _, d := range draws {
		if d.bmp == nil {
			anyMissing = true
			break
		}
	}
	if anyMissing {
		a.mu.RLock()
		fallbackBmp := a.Bitmap
		a.mu.RUnlock()
		if fallbackBmp != nil {
			drawTile(fallbackBmp, dst, dst)
		}
	}
	for _, d := range draws {
		if d.bmp != nil {
			drawTile(d.bmp, d.r, d.r)
		}
	}
	return true
}

func (a *Asset) runSVGTileWorker(aux *assetTileAux, doc *ui.SVG, innerSVG []byte, aw, ah, side int) {
	for {
		a.svgTileMu.Lock()
		if a.svgTileClosed.Load() || len(aux.svgQueue) == 0 {
			aux.svgWorkerRunning = false
			aux.svgQueue = nil
			a.svgTileMu.Unlock()
			return
		}
		key := aux.svgQueue[0]
		aux.svgQueue = aux.svgQueue[1:]
		jobGen := aux.svgQueueGen
		density := aux.svgQueueDensity
		notify := aux.svgNotify
		curGen := aux.svgGen.Load()
		a.svgTileMu.Unlock()

		if jobGen != curGen {
			continue
		}

		img, err := renderSVGTile(doc, innerSVG, aw, ah, side, key, density)
		if a.svgTileClosed.Load() || aux.svgGen.Load() != jobGen {
			continue
		}
		if err != nil {
			img = nil
		}

		shouldNotify := false
		a.svgTileMu.Lock()
		delete(a.svgTilePending, key)
		if !a.svgTileClosed.Load() && aux.svgGen.Load() == jobGen && img != nil && a.svgTiles != nil {
			if len(a.tileOrder) >= 64 {
				if ev := a.svgTiles[a.tileOrder[0]]; ev != nil {
					a.svgTileEvicted = append(a.svgTileEvicted, ev)
				}
				delete(a.svgTiles, a.tileOrder[0])
				a.tileOrder = a.tileOrder[1:]
			}
			bmp := ui.NewBitmap(img)
			armEvictableDropOnUpload(bmp)
			a.svgTiles[key] = bmp
			a.tileOrder = append(a.tileOrder, key)
			// Notify when the current batch drains or immediately for responsive progressive fill.
			shouldNotify = len(aux.svgQueue) == 0 || aux.svgQueueGen != jobGen
		}
		a.svgTileMu.Unlock()
		if shouldNotify && notify != nil && !a.svgTileClosed.Load() {
			notify()
		}
	}
}

// HasRasterTiles reports whether this asset retains full-resolution source pixels for
// razor-sharp viewport tile rendering of tall/wide oversized images (e.g. long screenshots / comics).
func (a *Asset) HasRasterTiles() bool {
	if a == nil {
		return false
	}
	a.mu.RLock()
	ok := a.fullRaster != nil
	a.mu.RUnlock()
	return ok
}

// attachTiledDisplayRGBA configures asset.Bitmap / asset.base with a GPU-safe overview texture
// (<=12288px & <=64MP), while preserving fullRaster for on-demand 1024px tile rendering whenever
// a tall/wide image exceeds 12288px on one axis but stays within the 64MP RAM budget.
func attachTiledDisplayRGBA(rgba *image.RGBA, origW, origH int) (overview *image.RGBA, full *image.RGBA, dispW, dispH int, oversized bool) {
	if rgba == nil {
		return nil, nil, origW, origH, false
	}
	rw, rh := rgba.Rect.Dx(), rgba.Rect.Dy()
	if origW <= 0 || origH <= 0 {
		origW, origH = rw, rh
	}
	capped, wasCapped := clampDisplayTextureRGBA(rgba)
	if wasCapped && uint64(rw)*uint64(rh) <= gpuSafeMaxPixels {
		// Tall/wide image (e.g. 1080x35000 long screenshot): keep fullRaster for crisp tiles and
		// report true source dimensions so 100% (1:1) zoom maps 1:1 to real screenshot pixels!
		return capped, rgba, rw, rh, true
	}
	cw, ch := capped.Rect.Dx(), capped.Rect.Dy()
	return capped, nil, cw, ch, wasCapped || origW > cw || origH > ch
}

func sliceRasterTileBitmap(full *image.RGBA, meta rasterTileBounds) *ui.Bitmap {
	gw, gh := meta.gx1-meta.gx0, meta.gy1-meta.gy0
	tileImg := image.NewRGBA(image.Rect(0, 0, gw, gh))
	for row := 0; row < gh; row++ {
		srcOff := (meta.gy0+row)*full.Stride + meta.gx0*4
		dstOff := row * tileImg.Stride
		copy(tileImg.Pix[dstOff:dstOff+gw*4], full.Pix[srcOff:srcOff+gw*4])
	}
	bmp := ui.NewBitmap(tileImg)
	armEvictableDropOnUpload(bmp)
	return bmp
}

func (a *Asset) insertRasterTileLocked(aux *assetTileAux, key [2]int, meta rasterTileBounds, bmp *ui.Bitmap, maxCachedTiles int) (stored *ui.Bitmap, toDispose []*ui.Bitmap) {
	if a.fullRaster == nil || a.closed.Load() {
		return nil, append(toDispose, bmp)
	}
	if a.rasterTiles == nil {
		a.rasterTiles = make(map[[2]int]*ui.Bitmap, 16)
	}
	if aux.rasterElems == nil {
		aux.rasterElems = make(map[[2]int]*list.Element, 16)
	}
	if aux.rasterMeta == nil {
		aux.rasterMeta = make(map[[2]int]rasterTileBounds, 16)
	}
	if existing := a.rasterTiles[key]; existing != nil && !isBitmapEvicted(existing) {
		if elem := aux.rasterElems[key]; elem != nil {
			aux.rasterLRU.MoveToBack(elem)
		}
		return existing, append(toDispose, bmp)
	} else if existing != nil {
		toDispose = append(toDispose, existing)
		delete(a.rasterTiles, key)
		if elem := aux.rasterElems[key]; elem != nil {
			aux.rasterLRU.Remove(elem)
			delete(aux.rasterElems, key)
		}
	}
	for aux.rasterLRU.Len() >= maxCachedTiles {
		front := aux.rasterLRU.Front()
		if front == nil {
			break
		}
		evKey := front.Value.([2]int)
		aux.rasterLRU.Remove(front)
		delete(aux.rasterElems, evKey)
		delete(aux.rasterMeta, evKey)
		if evBmp := a.rasterTiles[evKey]; evBmp != nil {
			toDispose = append(toDispose, evBmp)
		}
		delete(a.rasterTiles, evKey)
	}
	a.rasterTiles[key] = bmp
	aux.rasterElems[key] = aux.rasterLRU.PushBack(key)
	aux.rasterMeta[key] = meta
	// Keep legacy a.rasterOrder empty/bounded; a.rasterTiles stays authoritative for Close()/EstimatedBytes().
	a.rasterOrder = nil
	return bmp, toDispose
}

func (a *Asset) runRasterTileWorker(aux *assetTileAux, full *image.RGBA, maxCachedTiles int) {
	processedSinceNotify := 0
	for {
		a.mu.Lock()
		if a.closed.Load() || a.fullRaster == nil || len(aux.rasterQueue) == 0 {
			aux.rasterWorkerRunning = false
			aux.rasterHasActive = false
			aux.rasterQueue = nil
			clear(aux.rasterQueuedKeys)
			a.mu.Unlock()
			return
		}
		job := aux.rasterQueue[0]
		aux.rasterQueue = aux.rasterQueue[1:]
		delete(aux.rasterQueuedKeys, job.key)
		// Skip if already resident and non-evicted.
		if existing := a.rasterTiles[job.key]; existing != nil && !isBitmapEvicted(existing) {
			a.mu.Unlock()
			continue
		}
		aux.rasterActiveKey = job.key
		aux.rasterHasActive = true
		notify := aux.rasterNotify
		a.mu.Unlock()

		bmp := sliceRasterTileBitmap(full, job.meta)

		var toDispose []*ui.Bitmap
		shouldNotify := false
		a.mu.Lock()
		aux.rasterHasActive = false
		if a.closed.Load() || a.fullRaster == nil {
			toDispose = append(toDispose, bmp)
		} else {
			_, toDispose = a.insertRasterTileLocked(aux, job.key, job.meta, bmp, maxCachedTiles)
			processedSinceNotify++
			if len(aux.rasterQueue) == 0 || processedSinceNotify >= 4 {
				shouldNotify = true
				processedSinceNotify = 0
			}
		}
		a.mu.Unlock()

		for _, ev := range toDispose {
			disposeBitmap(ev)
		}
		if shouldNotify && notify != nil && !a.closed.Load() {
			notify()
		}
	}
}

// DrawRasterRegionTransformed renders visible 1024x1024 full-resolution tiles with 90° rotation,
// horizontal/vertical mirror support, true O(1) LRU eviction, a 1px sampling gutter on
// interior tile edges, and single-worker background slicing so scrolling long screenshots stays
// butter-smooth without blocking the UI thread (missing tiles smoothly fall back to the overview).
func (a *Asset) DrawRasterRegionTransformed(p *ui.Painter, dst, visible ui.Rect, rot90 int, flipH, flipV bool, opts ...RasterRegionOptions) bool {
	if a == nil || dst.W <= 0 || dst.H <= 0 {
		return false
	}
	var opt RasterRegionOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	SyncGPUMaxTextureDim(p)
	a.mu.RLock()
	full := a.fullRaster
	overview := a.Bitmap
	a.mu.RUnlock()
	if full == nil {
		return false
	}
	fw := full.Rect.Dx()
	fh := full.Rect.Dy()
	if fw <= 0 || fh <= 0 {
		return false
	}
	rot := ((rot90 % 360) + 360) % 360
	if rot != 0 || flipH || flipV {
		cx := dst.X + dst.W*0.5
		cy := dst.Y + dst.H*0.5
		unrotW, unrotH := dst.W, dst.H
		if rot == 90 || rot == 270 {
			unrotW, unrotH = dst.H, dst.W
		}
		unrotDst := ui.Rect{X: cx - unrotW*0.5, Y: cy - unrotH*0.5, W: unrotW, H: unrotH}
		// Map the 4 corners of visible through the inverse of Rotation(rot).Then(Scaling(sx, sy)) about (cx, cy).
		sx, sy := float32(1.0), float32(1.0)
		if flipH {
			sx = -1.0
		}
		if flipV {
			sy = -1.0
		}
		invPt := func(px, py float32) (float32, float32) {
			dx, dy := (px-cx)*sx, (py-cy)*sy
			var rx, ry float32
			switch rot {
			case 90:
				rx, ry = dy, -dx
			case 180:
				rx, ry = -dx, -dy
			case 270:
				rx, ry = -dy, dx
			default:
				rx, ry = dx, dy
			}
			return cx + rx, cy + ry
		}
		corners := [4][2]float32{
			{visible.X, visible.Y},
			{visible.X + visible.W, visible.Y},
			{visible.X, visible.Y + visible.H},
			{visible.X + visible.W, visible.Y + visible.H},
		}
		minX, minY := float32(math.MaxFloat32), float32(math.MaxFloat32)
		maxX, maxY := float32(-math.MaxFloat32), float32(-math.MaxFloat32)
		for _, pt := range corners {
			ux, uy := invPt(pt[0], pt[1])
			if ux < minX {
				minX = ux
			}
			if uy < minY {
				minY = uy
			}
			if ux > maxX {
				maxX = ux
			}
			if uy > maxY {
				maxY = uy
			}
		}
		unrotVis := ui.Rect{X: minX, Y: minY, W: max(maxX-minX, 0), H: max(maxY-minY, 0)}
		xform := ui.Rotation(float32(rot)).Then(ui.Scaling(sx, sy))
		ok := false
		p.Transform(xform, cx, cy, func() {
			ok = a.DrawRasterRegionTransformed(p, unrotDst, unrotVis, 0, false, false, opts...)
		})
		return ok
	}
	left := max(visible.X, dst.X)
	top := max(visible.Y, dst.Y)
	right := min(visible.X+visible.W, dst.X+dst.W)
	bottom := min(visible.Y+visible.H, dst.Y+dst.H)
	if left >= right || top >= bottom {
		return true
	}

	const tileSide = 1024
	const maxCachedTiles = 48

	sx0 := max(int(math.Floor(float64(left-dst.X)/float64(dst.W)*float64(fw))), 0)
	sy0 := max(int(math.Floor(float64(top-dst.Y)/float64(dst.H)*float64(fh))), 0)
	sx1 := min(int(math.Ceil(float64(right-dst.X)/float64(dst.W)*float64(fw))), fw)
	sy1 := min(int(math.Ceil(float64(bottom-dst.Y)/float64(dst.H)*float64(fh))), fh)
	if sx0 >= sx1 || sy0 >= sy1 {
		return true
	}

	tx0, ty0 := sx0/tileSide, sy0/tileSide
	tx1, ty1 := (sx1-1)/tileSide, (sy1-1)/tileSide
	scaleX := dst.W / float32(fw)
	scaleY := dst.H / float32(fh)
	aux := getAssetTileAux(a)

	type rasterTileDraw struct {
		key          [2]int
		meta         rasterTileBounds
		tileRect     ui.Rect
		expandedRect ui.Rect
		bmp          *ui.Bitmap
	}

	async := opt.OnReady != nil || (p != nil && p.Accelerated())
	draws := make([]rasterTileDraw, 0, (ty1-ty0+1)*(tx1-tx0+1))
	var missing []rasterTileJob
	var toDispose []*ui.Bitmap
	var spawnWorker bool

	a.mu.Lock()
	if a.fullRaster == nil || a.closed.Load() {
		a.mu.Unlock()
		return false
	}
	if len(aux.rasterEvicted) > 0 {
		toDispose = append(toDispose, aux.rasterEvicted...)
		aux.rasterEvicted = nil
	}
	for ty := ty0; ty <= ty1; ty++ {
		py0 := ty * tileSide
		py1 := min(py0+tileSide, fh)
		for tx := tx0; tx <= tx1; tx++ {
			px0 := tx * tileSide
			px1 := min(px0+tileSide, fw)
			gx0 := max(px0-1, 0)
			gy0 := max(py0-1, 0)
			gx1 := min(px1+1, fw)
			gy1 := min(py1+1, fh)
			key := [2]int{tx, ty}
			meta := rasterTileBounds{gx0: gx0, gy0: gy0, gx1: gx1, gy1: gy1}

			var bmp *ui.Bitmap
			if existing := a.rasterTiles[key]; existing != nil {
				if isBitmapEvicted(existing) {
					toDispose = append(toDispose, existing)
					delete(a.rasterTiles, key)
					if elem := aux.rasterElems[key]; elem != nil {
						aux.rasterLRU.Remove(elem)
						delete(aux.rasterElems, key)
					}
					delete(aux.rasterMeta, key)
				} else {
					bmp = existing
					if elem := aux.rasterElems[key]; elem != nil {
						aux.rasterLRU.MoveToBack(elem)
					} else {
						if aux.rasterElems == nil {
							aux.rasterElems = make(map[[2]int]*list.Element, 16)
						}
						aux.rasterElems[key] = aux.rasterLRU.PushBack(key)
					}
					if m, ok := aux.rasterMeta[key]; ok {
						meta = m
					}
				}
			}

			tileRect := ui.Rect{
				X: dst.X + float32(px0)*scaleX,
				Y: dst.Y + float32(py0)*scaleY,
				W: float32(px1-px0) * scaleX,
				H: float32(py1-py0) * scaleY,
			}
			expandedRect := ui.Rect{
				X: dst.X + float32(meta.gx0)*scaleX,
				Y: dst.Y + float32(meta.gy0)*scaleY,
				W: float32(meta.gx1-meta.gx0) * scaleX,
				H: float32(meta.gy1-meta.gy0) * scaleY,
			}
			draws = append(draws, rasterTileDraw{
				key:          key,
				meta:         meta,
				tileRect:     tileRect,
				expandedRect: expandedRect,
				bmp:          bmp,
			})
			if bmp == nil {
				missing = append(missing, rasterTileJob{key: key, meta: meta})
			}
		}
	}
	if async && len(missing) > 0 {
		// Prioritize only currently visible missing tiles so rapid scrolling never builds a stale backlog.
		aux.rasterQueue = aux.rasterQueue[:0]
		if aux.rasterQueuedKeys == nil {
			aux.rasterQueuedKeys = make(map[[2]int]bool, len(missing))
		} else {
			clear(aux.rasterQueuedKeys)
		}
		for _, job := range missing {
			if aux.rasterHasActive && aux.rasterActiveKey == job.key {
				continue
			}
			if !aux.rasterQueuedKeys[job.key] {
				aux.rasterQueuedKeys[job.key] = true
				aux.rasterQueue = append(aux.rasterQueue, job)
			}
		}
		aux.rasterNotify = opt.OnReady
		if len(aux.rasterQueue) > 0 && !aux.rasterWorkerRunning {
			aux.rasterWorkerRunning = true
			spawnWorker = true
		}
	}
	a.mu.Unlock()
	for _, ev := range toDispose {
		disposeBitmap(ev)
	}

	if spawnWorker {
		go a.runRasterTileWorker(aux, full, maxCachedTiles)
	} else if !async && len(missing) > 0 {
		// Synchronous slicing for headless/non-accelerated callers without an async OnReady callback.
		for i := range draws {
			if draws[i].bmp != nil {
				continue
			}
			bmp := sliceRasterTileBitmap(full, draws[i].meta)
			var disp []*ui.Bitmap
			a.mu.Lock()
			bmp, disp = a.insertRasterTileLocked(aux, draws[i].key, draws[i].meta, bmp, maxCachedTiles)
			a.mu.Unlock()
			for _, ev := range disp {
				disposeBitmap(ev)
			}
			if bmp == nil {
				return false
			}
			draws[i].bmp = bmp
		}
	}

	drawTile := func(bmp *ui.Bitmap, tileRect, expandedRect ui.Rect) {
		if opt.DrawTile != nil {
			opt.DrawTile(p, bmp, tileRect, expandedRect)
			return
		}
		p.Image(bmp, expandedRect, ui.FillBox)
	}

	anyMissing := false
	for _, d := range draws {
		if d.bmp == nil {
			anyMissing = true
			break
		}
	}
	if anyMissing {
		if overview != nil {
			drawTile(overview, dst, dst)
		}
		if opt.OnReady == nil && p != nil && p.Accelerated() {
			p.After(16 * time.Millisecond)
		}
	}
	for _, d := range draws {
		if d.bmp == nil {
			continue
		}
		d := d
		p.Clip(d.tileRect, 0, func() {
			drawTile(d.bmp, d.tileRect, d.expandedRect)
		})
	}
	return true
}

func (a *Asset) HasPrecision() bool {
	if a == nil {
		return false
	}
	a.mu.RLock()
	ok := a.wideSource != nil
	a.mu.RUnlock()
	return ok
}

// ProofBitmap provides an 8-bit encoded texture for SDR backends during HDR color edits.
func (a *Asset) ProofBitmap(shrink float64) *ui.Bitmap {
	if a.CICPTransfer == 16 || a.CICPTransfer == 18 {
		return a.rawCICPBitmap(shrink)
	}
	a.mu.RLock()
	hasGM := a.GainMap != nil
	lin := a.Linear
	proxyAsset := a.GradeProxy
	a.mu.RUnlock()
	if hasGM || lin == nil {
		return a.DisplayBitmap(shrink)
	}
	if proxyAsset == nil {
		proxy, _ := clampDisplayTextureRGBA(lin.PQProxy())
		proxyAsset = &Asset{Bitmap: ui.NewBitmap(proxy), base: proxy}
		proxyAsset.PrepareDisplayLevels()
		var discarded *Asset
		a.mu.Lock()
		if a.closed.Load() {
			discarded = proxyAsset
			proxyAsset = nil
		} else if a.GradeProxy == nil {
			a.GradeProxy = proxyAsset
		} else {
			discarded = proxyAsset
			proxyAsset = a.GradeProxy
		}
		a.mu.Unlock()
		if discarded != nil {
			discarded.Close()
		}
		if proxyAsset == nil {
			return nil
		}
	}
	return proxyAsset.DisplayBitmap(shrink)
}

func (a *Asset) rawCICPBitmap(shrink float64) *ui.Bitmap {
	a.mu.RLock()
	rc := a.rawCICP
	src := a.wideSource
	a.mu.RUnlock()
	if rc == nil && src != nil {
		rawRGBA, _ := clampDisplayTextureRGBA(packRawPremulRGBA8(src))
		rc = &Asset{Bitmap: ui.NewBitmap(rawRGBA), base: rawRGBA}
		rc.PrepareDisplayLevels()
		var discarded *Asset
		a.mu.Lock()
		if a.closed.Load() {
			discarded = rc
			rc = nil
		} else if a.rawCICP == nil {
			a.rawCICP = rc
		} else {
			discarded = rc
			rc = a.rawCICP
		}
		a.mu.Unlock()
		if discarded != nil {
			discarded.Close()
		}
		if rc == nil {
			return nil
		}
	}
	if rc != nil {
		return rc.DisplayBitmap(shrink)
	}
	return a.DisplayBitmap(shrink)
}

func packRawPremulRGBA8(src image.Image) *image.RGBA {
	if m, ok := src.(*image.RGBA); ok && m.Rect.Min == (image.Point{}) {
		return m
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	read := radiance.StraightSampler(src)
	runRowsRange(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row := dst.Pix[y*dst.Stride:]
			for x := 0; x < w; x++ {
				p := read(b.Min.X+x, b.Min.Y+y)
				a := uint32(p.A)
				if a == 0 {
					clear(row[4*x : 4*x+4])
					continue
				}
				ab := uint8((a + 128) / 257)
				row[4*x+0] = uint8((uint32(p.R)*uint32(ab) + 32767) / 65535)
				row[4*x+1] = uint8((uint32(p.G)*uint32(ab) + 32767) / 65535)
				row[4*x+2] = uint8((uint32(p.B)*uint32(ab) + 32767) / 65535)
				row[4*x+3] = ab
			}
		}
	})
	return dst
}

// packCICP16Level0 packs src into premultiplied little-endian RGBA16_UNORM bytes (8 bytes/px).
// When (w, h) differs from src.Bounds() (e.g. >12288px oversized HDR clamped to GPU-safe size),
// it area-averages src cleanly into (w, h) instead of cropping.
func packCICP16Level0(src image.Image, w, h int) []byte {
	buf := make([]byte, w*h*8)
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 || w <= 0 || h <= 0 {
		return buf
	}
	origin := b.Min
	if sw != w || sh != h {
		read := radiance.StraightSampler(src)
		sxScale := float64(sw) / float64(w)
		syScale := float64(sh) / float64(h)
		runRowsRange(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				sy0 := int(float64(y) * syScale)
				sy1 := min(max(int(math.Ceil(float64(y+1)*syScale)), sy0+1), sh)
				stepY := max((sy1-sy0)/4, 1)
				drow := buf[y*w*8:]
				for x := 0; x < w; x++ {
					sx0 := int(float64(x) * sxScale)
					sx1 := min(max(int(math.Ceil(float64(x+1)*sxScale)), sx0+1), sw)
					stepX := max((sx1-sx0)/4, 1)
					var sr, sg, sb, sa, cnt uint64
					for sy := sy0; sy < sy1; sy += stepY {
						for sx := sx0; sx < sx1; sx += stepX {
							p := read(origin.X+sx, origin.Y+sy)
							a := uint64(p.A)
							sr += (uint64(p.R)*a + 32767) / 65535
							sg += (uint64(p.G)*a + 32767) / 65535
							sb += (uint64(p.B)*a + 32767) / 65535
							sa += a
							cnt++
						}
					}
					if cnt > 0 {
						off := x * 8
						a16 := uint16(min((sa+cnt/2)/cnt, 65535))
						r16 := uint16(min((sr+cnt/2)/cnt, uint64(a16)))
						g16 := uint16(min((sg+cnt/2)/cnt, uint64(a16)))
						b16 := uint16(min((sb+cnt/2)/cnt, uint64(a16)))
						binary.LittleEndian.PutUint16(drow[off:], r16)
						binary.LittleEndian.PutUint16(drow[off+2:], g16)
						binary.LittleEndian.PutUint16(drow[off+4:], b16)
						binary.LittleEndian.PutUint16(drow[off+6:], a16)
					}
				}
			}
		})
		return buf
	}
	switch im := src.(type) {
	case *image.NRGBA64:
		baseX, baseY := origin.X-im.Rect.Min.X, origin.Y-im.Rect.Min.Y
		runRowsRange(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				srow := im.Pix[(baseY+y)*im.Stride+baseX*8:]
				drow := buf[y*w*8:]
				_ = srow[w*8-1]
				_ = drow[w*8-1]
				for x := 0; x < w; x++ {
					si := x * 8
					r16 := uint32(srow[si])<<8 | uint32(srow[si+1])
					g16 := uint32(srow[si+2])<<8 | uint32(srow[si+3])
					b16 := uint32(srow[si+4])<<8 | uint32(srow[si+5])
					a16 := uint32(srow[si+6])<<8 | uint32(srow[si+7])
					if a16 < 65535 {
						r16 = (r16*a16 + 32767) / 65535
						g16 = (g16*a16 + 32767) / 65535
						b16 = (b16*a16 + 32767) / 65535
					}
					binary.LittleEndian.PutUint16(drow[si:], uint16(r16))
					binary.LittleEndian.PutUint16(drow[si+2:], uint16(g16))
					binary.LittleEndian.PutUint16(drow[si+4:], uint16(b16))
					binary.LittleEndian.PutUint16(drow[si+6:], uint16(a16))
				}
			}
		})
	case *image.RGBA64:
		baseX, baseY := origin.X-im.Rect.Min.X, origin.Y-im.Rect.Min.Y
		runRowsRange(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				srow := im.Pix[(baseY+y)*im.Stride+baseX*8:]
				drow := buf[y*w*8:]
				_ = srow[w*8-1]
				_ = drow[w*8-1]
				for x := 0; x < w; x++ {
					si := x * 8
					// image.RGBA64 is already premultiplied big-endian; byte-swap directly to LE.
					drow[si+0], drow[si+1] = srow[si+1], srow[si+0]
					drow[si+2], drow[si+3] = srow[si+3], srow[si+2]
					drow[si+4], drow[si+5] = srow[si+5], srow[si+4]
					drow[si+6], drow[si+7] = srow[si+7], srow[si+6]
				}
			}
		})
	default:
		read := radiance.StraightSampler(src)
		runRowsRange(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				drow := buf[y*w*8:]
				for x := 0; x < w; x++ {
					p := read(x+origin.X, y+origin.Y)
					a := uint32(p.A)
					r16 := (uint32(p.R)*a + 32767) / 65535
					g16 := (uint32(p.G)*a + 32767) / 65535
					b16 := (uint32(p.B)*a + 32767) / 65535
					off := x * 8
					binary.LittleEndian.PutUint16(drow[off:], uint16(r16))
					binary.LittleEndian.PutUint16(drow[off+2:], uint16(g16))
					binary.LittleEndian.PutUint16(drow[off+4:], uint16(b16))
					binary.LittleEndian.PutUint16(drow[off+6:], uint16(a))
				}
			}
		})
	}
	return buf
}

func hlgInvOETF01(v float64) float64 {
	if v <= 0 {
		return 0
	}
	if v <= 0.5 {
		return v * v / 3.0
	}
	return (math.Exp((v-0.55991073)/0.17883277) + 0.28466892) / 12.0
}

func hlgOETF01(lin float64) float64 {
	if lin <= 0 {
		return 0
	}
	if lin >= 1 {
		return 1
	}
	if lin <= 1.0/12.0 {
		return math.Sqrt(3.0 * lin)
	}
	return 0.17883277*math.Log(12.0*lin-0.28466892) + 0.55991073
}

const hdrOETFLUTSteps = 16384

var (
	pq16ToLin01LUT = sync.OnceValue(func() *[65536]float32 {
		var tbl [65536]float32
		const scale = radiance.White / 10000.0
		for i := range tbl {
			tbl[i] = float32(radiance.PQToLinear(float64(i)/65535.0) * scale)
		}
		return &tbl
	})

	hlg16ToLin01LUT = sync.OnceValue(func() *[65536]float32 {
		var tbl [65536]float32
		for i := range tbl {
			tbl[i] = float32(hlgInvOETF01(float64(i) / 65535.0))
		}
		return &tbl
	})

	// Indexed by v^(1/8) = sqrt(sqrt(sqrt(v))) so shadows down to 0.0001 nits achieve <=1 LSB precision.
	pqOETFRoot8LUT = sync.OnceValue(func() *[hdrOETFLUTSteps + 1]float32 {
		var tbl [hdrOETFLUTSteps + 1]float32
		const invScale = 10000.0 / radiance.White
		for i := range tbl {
			t := float64(i) / hdrOETFLUTSteps
			t2 := t * t
			t4 := t2 * t2
			lin01 := t4 * t4
			tbl[i] = float32(radiance.ToPQ(lin01*invScale) * 65535.0)
		}
		return &tbl
	})

	// Indexed by sqrt(v) (exact linear domain for HLG v <= 1/12, ultra-smooth above).
	hlgOETFRoot2LUT = sync.OnceValue(func() *[hdrOETFLUTSteps + 1]float32 {
		var tbl [hdrOETFLUTSteps + 1]float32
		for i := range tbl {
			t := float64(i) / hdrOETFLUTSteps
			tbl[i] = float32(hlgOETF01(t*t) * 65535.0)
		}
		return &tbl
	})
)

func lin01ToPQ16(v float32, lut *[hdrOETFLUTSteps + 1]float32) uint16 {
	if !(v > 0) {
		return 0
	}
	if v >= 1 {
		return 65535
	}
	t := math.Sqrt(math.Sqrt(math.Sqrt(float64(v))))
	pos := t * hdrOETFLUTSteps
	lo := int(pos)
	if lo >= hdrOETFLUTSteps {
		return 65535
	}
	frac := float32(pos - float64(lo))
	code := lut[lo]*(1-frac) + lut[lo+1]*frac
	if code <= 0 {
		return 0
	}
	if code >= 65535 {
		return 65535
	}
	return uint16(code + 0.5)
}

func lin01ToHLG16(v float32, lut *[hdrOETFLUTSteps + 1]float32) uint16 {
	if !(v > 0) {
		return 0
	}
	if v >= 1 {
		return 65535
	}
	t := math.Sqrt(float64(v))
	pos := t * hdrOETFLUTSteps
	lo := int(pos)
	if lo >= hdrOETFLUTSteps {
		return 65535
	}
	frac := float32(pos - float64(lo))
	code := lut[lo]*(1-frac) + lut[lo+1]*frac
	if code <= 0 {
		return 0
	}
	if code >= 65535 {
		return 65535
	}
	return uint16(code + 0.5)
}

// halveRGBA16U downsamples a premultiplied LE RGBA16_UNORM buffer by 2x using separable
// 4-tap Lanczos-2/Catmull-Rom ([-1, 9, 9, -1] / 16) in parallel L2-hot 4-row ring buffers.
// Pass cicpTransfer via halveRGBA16UWithTransfer for linear-light PQ (16) or HLG (18) filtering.
func halveRGBA16U(src []byte, w, h int) ([]byte, int, int) {
	return halveRGBA16UWithTransfer(src, w, h, 0)
}

// halveRGBA16UWithTransfer downsamples a premultiplied LE RGBA16_UNORM buffer by 2x.
// When cicpTransfer is 16 (PQ) or 18 (HLG), pixels are linearized via EOTF LUTs, filtered in
// optical linear light with separable 4-tap Catmull-Rom ([-1, 9, 9, -1] / 16), and encoded
// back to uint16 via fast OETF LUTs, preserving optical energy without HDR highlight darkening.
func halveRGBA16UWithTransfer(src []byte, w, h int, cicpTransfer uint16) ([]byte, int, int) {
	dw, dh := (w+1)/2, (h+1)/2
	dst := make([]byte, dw*dh*8)
	if w <= 0 || h <= 0 {
		return dst, dw, dh
	}
	if cicpTransfer == 16 || cicpTransfer == 18 {
		isPQ := cicpTransfer == 16
		var inLUT *[65536]float32
		var outLUT *[hdrOETFLUTSteps + 1]float32
		if isPQ {
			inLUT = pq16ToLin01LUT()
			outLUT = pqOETFRoot8LUT()
		} else {
			inLUT = hlg16ToLin01LUT()
			outLUT = hlgOETFRoot2LUT()
		}
		const inv65535 = float32(1.0 / 65535.0)
		const inv16 = float32(1.0 / 16.0)
		filterRowLin := func(sy int, out []float32) {
			if sy < 0 {
				sy = 0
			} else if sy >= h {
				sy = h - 1
			}
			srow := src[sy*w*8 : (sy+1)*w*8]
			readLin := func(px int) (float32, float32, float32, float32) {
				o := px * 8
				a16 := binary.LittleEndian.Uint16(srow[o+6:])
				if a16 == 0 {
					return 0, 0, 0, 0
				}
				r16 := binary.LittleEndian.Uint16(srow[o:])
				g16 := binary.LittleEndian.Uint16(srow[o+2:])
				b16 := binary.LittleEndian.Uint16(srow[o+4:])
				if a16 == 65535 {
					return inLUT[r16], inLUT[g16], inLUT[b16], 1.0
				}
				ai := uint32(a16)
				sr := min((uint32(min(r16, a16))*65535+ai/2)/ai, 65535)
				sg := min((uint32(min(g16, a16))*65535+ai/2)/ai, 65535)
				sb := min((uint32(min(b16, a16))*65535+ai/2)/ai, 65535)
				af := float32(a16) * inv65535
				return inLUT[sr] * af, inLUT[sg] * af, inLUT[sb] * af, af
			}
			for x := 0; x < dw; x++ {
				r0, g0, b0, a0 := readLin(max(2*x-1, 0))
				r1, g1, b1, a1 := readLin(min(2*x, w-1))
				r2, g2, b2, a2 := readLin(min(2*x+1, w-1))
				r3, g3, b3, a3 := readLin(min(2*x+2, w-1))
				d := x * 4
				out[d+0] = (-r0 + 9*(r1+r2) - r3) * inv16
				out[d+1] = (-g0 + 9*(g1+g2) - g3) * inv16
				out[d+2] = (-b0 + 9*(b1+b2) - b3) * inv16
				out[d+3] = (-a0 + 9*(a1+a2) - a3) * inv16
			}
		}
		runRowsRange(dh, func(y0, y1 int) {
			if y0 >= y1 {
				return
			}
			stride := dw * 4
			slab := make([]float32, stride*4)
			r0, r1, r2, r3 := slab[0:stride], slab[stride:2*stride], slab[2*stride:3*stride], slab[3*stride:4*stride]
			filterRowLin(2*y0-1, r0)
			filterRowLin(2*y0, r1)
			filterRowLin(2*y0+1, r2)
			filterRowLin(2*y0+2, r3)
			for y := y0; y < y1; y++ {
				if y > y0 {
					r0, r1, r2, r3 = r2, r3, r0, r1
					filterRowLin(2*y+1, r2)
					filterRowLin(2*y+2, r3)
				}
				drow := dst[y*dw*8 : (y+1)*dw*8]
				for x := 0; x < dw; x++ {
					d := x * 4
					a := (-r0[d+3] + 9*(r1[d+3]+r2[d+3]) - r3[d+3]) * inv16
					if !(a > 1e-6) {
						continue
					}
					if a > 1 {
						a = 1
					}
					invA := float32(1.0) / a
					lr := (-r0[d+0] + 9*(r1[d+0]+r2[d+0]) - r3[d+0]) * inv16 * invA
					lg := (-r0[d+1] + 9*(r1[d+1]+r2[d+1]) - r3[d+1]) * inv16 * invA
					lb := (-r0[d+2] + 9*(r1[d+2]+r2[d+2]) - r3[d+2]) * inv16 * invA
					var r16, g16, b16 uint16
					if isPQ {
						r16 = lin01ToPQ16(lr, outLUT)
						g16 = lin01ToPQ16(lg, outLUT)
						b16 = lin01ToPQ16(lb, outLUT)
					} else {
						r16 = lin01ToHLG16(lr, outLUT)
						g16 = lin01ToHLG16(lg, outLUT)
						b16 = lin01ToHLG16(lb, outLUT)
					}
					a16 := uint16(min(max(int(a*65535.0+0.5), 0), 65535))
					if a16 < 65535 {
						ai := uint32(a16)
						r16 = uint16(min((uint32(r16)*ai+32767)/65535, ai))
						g16 = uint16(min((uint32(g16)*ai+32767)/65535, ai))
						b16 = uint16(min((uint32(b16)*ai+32767)/65535, ai))
					}
					o := x * 8
					binary.LittleEndian.PutUint16(drow[o:], r16)
					binary.LittleEndian.PutUint16(drow[o+2:], g16)
					binary.LittleEndian.PutUint16(drow[o+4:], b16)
					binary.LittleEndian.PutUint16(drow[o+6:], a16)
				}
			}
		})
		return dst, dw, dh
	}

	filterRow := func(sy int, out []int32) {
		if sy < 0 {
			sy = 0
		} else if sy >= h {
			sy = h - 1
		}
		srow := src[sy*w*8 : (sy+1)*w*8]
		read16 := func(px int) (int32, int32, int32, int32) {
			o := px * 8
			return int32(binary.LittleEndian.Uint16(srow[o:])),
				int32(binary.LittleEndian.Uint16(srow[o+2:])),
				int32(binary.LittleEndian.Uint16(srow[o+4:])),
				int32(binary.LittleEndian.Uint16(srow[o+6:]))
		}
		for x := 0; x < dw; x++ {
			r0, g0, b0, a0 := read16(max(2*x-1, 0))
			r1, g1, b1, a1 := read16(min(2*x, w-1))
			r2, g2, b2, a2 := read16(min(2*x+1, w-1))
			r3, g3, b3, a3 := read16(min(2*x+2, w-1))
			d := x * 4
			out[d+0] = -r0 + 9*(r1+r2) - r3
			out[d+1] = -g0 + 9*(g1+g2) - g3
			out[d+2] = -b0 + 9*(b1+b2) - b3
			out[d+3] = -a0 + 9*(a1+a2) - a3
		}
	}
	runRowsRange(dh, func(y0, y1 int) {
		if y0 >= y1 {
			return
		}
		stride := dw * 4
		slab := make([]int32, stride*4)
		r0, r1, r2, r3 := slab[0:stride], slab[stride:2*stride], slab[2*stride:3*stride], slab[3*stride:4*stride]
		filterRow(2*y0-1, r0)
		filterRow(2*y0, r1)
		filterRow(2*y0+1, r2)
		filterRow(2*y0+2, r3)
		for y := y0; y < y1; y++ {
			if y > y0 {
				r0, r1, r2, r3 = r2, r3, r0, r1
				filterRow(2*y+1, r2)
				filterRow(2*y+2, r3)
			}
			drow := dst[y*dw*8 : (y+1)*dw*8]
			for x := 0; x < dw; x++ {
				d := x * 4
				a := (-r0[d+3] + 9*(r1[d+3]+r2[d+3]) - r3[d+3] + 128) >> 8
				o := x * 8
				if a <= 0 {
					continue
				}
				if a > 65535 {
					a = 65535
				}
				rv := (-r0[d+0] + 9*(r1[d+0]+r2[d+0]) - r3[d+0] + 128) >> 8
				gv := (-r0[d+1] + 9*(r1[d+1]+r2[d+1]) - r3[d+1] + 128) >> 8
				bv := (-r0[d+2] + 9*(r1[d+2]+r2[d+2]) - r3[d+2] + 128) >> 8
				if rv < 0 {
					rv = 0
				} else if rv > a {
					rv = a
				}
				if gv < 0 {
					gv = 0
				} else if gv > a {
					gv = a
				}
				if bv < 0 {
					bv = 0
				} else if bv > a {
					bv = a
				}
				binary.LittleEndian.PutUint16(drow[o:], uint16(rv))
				binary.LittleEndian.PutUint16(drow[o+2:], uint16(gv))
				binary.LittleEndian.PutUint16(drow[o+4:], uint16(bv))
				binary.LittleEndian.PutUint16(drow[o+6:], uint16(a))
			}
		}
	})
	return dst, dw, dh
}

// PrepareCICPBitmaps pre-builds crisp cascading 16-bit RGBA16_UNORM mip levels on the
// background decode worker so opening HDR PQ/HLG photos of any resolution never stalls the UI thread.
func (a *Asset) PrepareCICPBitmaps() {
	if a == nil || a.BitDepth <= 8 || !hasNativeGPU16(a.Bitmap) {
		return
	}
	a.mu.RLock()
	src := a.wideSource
	a.mu.RUnlock()
	if src == nil {
		return
	}
	w, h, _ := gpuSafeDims(a.Width, a.Height)
	if w <= 0 || h <= 0 {
		return
	}
	buf := packCICP16Level0(src, w, h)
	built := make(map[int]*ui.Bitmap, 4)
	a.mu.RLock()
	fb0 := a.gpu16FallbackForLevelLocked(0, w, h)
	a.mu.RUnlock()
	built[0] = attachGPU16(fb0, buf, false)
	pw, ph := w, h
	tailLevel := 0
	for level := 1; max(pw, ph) > prebuiltMipMaxSide && (pw > 1 || ph > 1); level++ {
		buf, pw, ph = halveRGBA16UWithTransfer(buf, pw, ph, a.CICPTransfer)
		a.mu.RLock()
		fallback := a.gpu16FallbackForLevelLocked(level, pw, ph)
		a.mu.RUnlock()
		built[level] = attachGPU16(fallback, buf, false)
		tailLevel = level
	}
	var discard []*ui.Bitmap
	a.mu.Lock()
	if !a.closed.Load() && a.wideSource != nil {
		if a.floatLevels == nil {
			a.floatLevels = make(map[int]*ui.Bitmap, len(built))
		}
		for lvl, bmp := range built {
			if a.floatLevels[lvl] == nil {
				a.floatLevels[lvl] = bmp
			} else {
				discard = append(discard, bmp)
			}
		}
		a.cicpTailBuf = buf
		a.cicpTailW = pw
		a.cicpTailH = ph
		a.cicpTailLevel = tailLevel
	} else {
		for _, bmp := range built {
			discard = append(discard, bmp)
		}
	}
	a.mu.Unlock()
	for _, bmp := range discard {
		disposeBitmap(bmp)
	}
}

// gpu16FallbackForLevelLocked returns an RGBA fallback whose dimensions strictly equal (dw, dh)
// so ui.Bitmap.SetGPU16 never silently no-ops on dimension mismatch. When native GPU16 is active,
// it returns a zero-allocation stub backed by a shared 1-byte sentinel (avoiding 30+ MiB of
// unused 4 B/px RGBA fallback allocations). Caller must hold a.mu.
func (a *Asset) gpu16FallbackForLevelLocked(level, dw, dh int) *image.RGBA {
	if hasNativeGPU16(a.Bitmap) {
		return gpu16StubRGBA(dw, dh)
	}
	if level == 0 {
		if a.base != nil && a.base.Rect.Dx() == dw && a.base.Rect.Dy() == dh {
			return a.base
		}
		return image.NewRGBA(image.Rect(0, 0, dw, dh))
	}
	if level > 0 && level-1 < len(a.levels) && a.levels[level-1] != nil &&
		a.levels[level-1].Rect.Dx() == dw && a.levels[level-1].Rect.Dy() == dh {
		return a.levels[level-1]
	}
	return image.NewRGBA(image.Rect(0, 0, dw, dh))
}

// CICPBitmap returns a 16-bit RGBA16_UNORM GPU texture (zero float conversion) when
// SetGPU16 is available and source depth > 8, or the raw 8-bit CICP texture otherwise.
func (a *Asset) CICPBitmap(shrink float64) *ui.Bitmap {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	src := a.wideSource
	a.mu.RUnlock()
	if a.BitDepth <= 8 || !hasNativeGPU16(a.Bitmap) || src == nil {
		return a.rawCICPBitmap(shrink)
	}
	w, h, _ := gpuSafeDims(a.Width, a.Height)
	if w <= 0 || h <= 0 {
		return a.rawCICPBitmap(shrink)
	}
	level := 0
	for shrink >= 2 && (w>>level > 1 || h>>level > 1) {
		level++
		shrink /= 2
	}
	a.mu.RLock()
	if b := a.floatLevels[level]; b != nil && !isBitmapEvicted(b) {
		a.mu.RUnlock()
		return b
	}
	tailBuf, tailW, tailH, tailLevel := a.cicpTailBuf, a.cicpTailW, a.cicpTailH, a.cicpTailLevel
	a.mu.RUnlock()

	var buf []byte
	var pw, ph, startLevel int
	built := make(map[int]*ui.Bitmap, 2)
	if len(tailBuf) > 0 && tailW > 0 && tailH > 0 && tailLevel < level {
		// Cascade directly from the smallest retained mip tail (<=1280px) instead of re-packing full-res level 0.
		buf, pw, ph, startLevel = tailBuf, tailW, tailH, tailLevel
	} else {
		buf = packCICP16Level0(src, w, h)
		pw, ph, startLevel = w, h, 0
		a.mu.RLock()
		need0 := a.floatLevels[0] == nil
		fb0 := a.gpu16FallbackForLevelLocked(0, w, h)
		a.mu.RUnlock()
		if need0 {
			built[0] = attachGPU16(fb0, buf, false)
		}
	}
	for l := startLevel + 1; l <= level; l++ {
		buf, pw, ph = halveRGBA16UWithTransfer(buf, pw, ph, a.CICPTransfer)
		a.mu.RLock()
		need := a.floatLevels[l] == nil
		fb := a.gpu16FallbackForLevelLocked(l, pw, ph)
		a.mu.RUnlock()
		if need {
			built[l] = attachGPU16(fb, buf, false)
		}
	}
	var discard []*ui.Bitmap
	a.mu.Lock()
	if a.closed.Load() {
		for _, bmp := range built {
			discard = append(discard, bmp)
		}
		a.mu.Unlock()
		for _, bmp := range discard {
			disposeBitmap(bmp)
		}
		return nil
	}
	if a.floatLevels == nil {
		a.floatLevels = make(map[int]*ui.Bitmap, len(built))
	}
	for l, bmp := range built {
		if existing := a.floatLevels[l]; existing == nil || isBitmapEvicted(existing) {
			if existing != nil {
				discard = append(discard, existing)
			}
			a.floatLevels[l] = bmp
		} else {
			discard = append(discard, bmp)
		}
	}
	if level >= a.cicpTailLevel && len(buf) > 0 {
		a.cicpTailBuf = buf
		a.cicpTailW = pw
		a.cicpTailH = ph
		a.cicpTailLevel = level
	}
	res := a.floatLevels[level]
	a.mu.Unlock()
	for _, bmp := range discard {
		disposeBitmap(bmp)
	}
	return res
}

func packLinearFP16(r, g, b, al []float32, w, h int) []byte {
	buf := make([]byte, w*h*8)
	hasA := al != nil
	runRowsRange(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			rowOff := y * w * 8
			baseIdx := y * w
			for x := 0; x < w; x++ {
				i := baseIdx + x
				off := rowOff + x*8
				aVal := float32(1)
				if hasA {
					aVal = min(max(al[i], 0), 1)
				}
				binary.LittleEndian.PutUint16(buf[off:], radiance.Half(r[i]))
				binary.LittleEndian.PutUint16(buf[off+2:], radiance.Half(g[i]))
				binary.LittleEndian.PutUint16(buf[off+4:], radiance.Half(b[i]))
				binary.LittleEndian.PutUint16(buf[off+6:], radiance.Half(aVal))
			}
		}
	})
	return buf
}

func clampF32(v, lo, hi float32) float32 {
	if v != v { // NaN
		return 0
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// downsampleLinearFloat area-averages linear premultiplied float planes from (sw, sh) to GPU-safe (dw, dh),
// using exact full-support box weights while preserving valid negative scRGB chromaticities and premul alpha.
func downsampleLinearFloat(sr, sg, sb, sa []float32, sw, sh, dw, dh int) (dr, dg, db, da []float32) {
	dr = make([]float32, dw*dh)
	dg = make([]float32, dw*dh)
	db = make([]float32, dw*dh)
	hasA := sa != nil
	if hasA {
		da = make([]float32, dw*dh)
	}
	xSpans := buildBoxSpans(sw, dw)
	ySpans := buildBoxSpans(sh, dh)
	runRowsRange(dh, func(y0, y1 int) {
		rAcc := make([]float64, dw)
		gAcc := make([]float64, dw)
		bAcc := make([]float64, dw)
		aAcc := make([]float64, dw)
		wAcc := make([]float64, dw)
		for y := y0; y < y1; y++ {
			clear(rAcc)
			clear(gAcc)
			clear(bAcc)
			clear(aAcc)
			clear(wAcc)
			ys := ySpans[y]
			for sy := ys.i0; sy < ys.i1; sy++ {
				wy := 1.0
				if sy == ys.i0 {
					wy = ys.w0
				} else if sy == ys.i1-1 {
					wy = ys.w1
				}
				sBase := sy * sw
				for x := 0; x < dw; x++ {
					xs := xSpans[x]
					var rSum, gSum, bSum, aSum, xwSum float64
					for sx := xs.i0; sx < xs.i1; sx++ {
						wx := 1.0
						if sx == xs.i0 {
							wx = xs.w0
						} else if sx == xs.i1-1 {
							wx = xs.w1
						}
						si := sBase + sx
						rv, gv, bv := float64(sr[si]), float64(sg[si]), float64(sb[si])
						if !math.IsNaN(rv) && !math.IsInf(rv, 0) {
							rSum += rv * wx
						}
						if !math.IsNaN(gv) && !math.IsInf(gv, 0) {
							gSum += gv * wx
						}
						if !math.IsNaN(bv) && !math.IsInf(bv, 0) {
							bSum += bv * wx
						}
						if hasA {
							av := float64(sa[si])
							if !math.IsNaN(av) && !math.IsInf(av, 0) {
								aSum += min(max(av, 0), 1) * wx
							}
						}
						xwSum += wx
					}
					rAcc[x] += rSum * wy
					gAcc[x] += gSum * wy
					bAcc[x] += bSum * wy
					if hasA {
						aAcc[x] += aSum * wy
					}
					wAcc[x] += xwSum * wy
				}
			}
			dBase := y * dw
			for x := 0; x < dw; x++ {
				if wAcc[x] <= 0 {
					continue
				}
				inv := 1.0 / wAcc[x]
				di := dBase + x
				if hasA {
					a := float32(aAcc[x] * inv)
					if a <= 1e-4 {
						continue
					}
					da[di] = min(a, 1)
				}
				dr[di] = float32(rAcc[x] * inv)
				dg[di] = float32(gAcc[x] * inv)
				db[di] = float32(bAcc[x] * inv)
			}
		}
	})
	return dr, dg, db, da
}

func floatLevel0Planes(lin *radiance.Image) (r, g, b, al []float32, w, h int) {
	fw, fh, clamped := gpuSafeDims(lin.W, lin.H)
	if !clamped {
		return lin.R, lin.G, lin.B, lin.A, lin.W, lin.H
	}
	dr, dg, db, da := downsampleLinearFloat(lin.R, lin.G, lin.B, lin.A, lin.W, lin.H, fw, fh)
	return dr, dg, db, da, fw, fh
}

// halveLinearFloat downsamples linear premultiplied float planes by 2x using separable 4-tap
// Catmull-Rom ([-1, 9, 9, -1] / 16) with anti-ringing preservation of wide-gamut negative scRGB
// and straight-color envelope clamping on transparent alpha edges to prevent HDR halo explosions.
func halveLinearFloat(sr, sg, sb, sa []float32, w, h int) (dr, dg, db, da []float32, dw, dh int) {
	dw, dh = (w+1)/2, (h+1)/2
	dr = make([]float32, dw*dh)
	dg = make([]float32, dw*dh)
	db = make([]float32, dw*dh)
	hasA := sa != nil
	if hasA {
		da = make([]float32, dw*dh)
	}
	if w <= 0 || h <= 0 {
		return dr, dg, db, da, dw, dh
	}
	const inv16 = float32(1.0 / 16.0)
	filterPlane := func(src []float32, sy int, out []float32, clampAlpha bool) {
		if sy < 0 {
			sy = 0
		} else if sy >= h {
			sy = h - 1
		}
		srow := src[sy*w : (sy+1)*w]
		for x := 0; x < dw; x++ {
			i0 := max(2*x-1, 0)
			i1 := min(2*x, w-1)
			i2 := min(2*x+1, w-1)
			i3 := min(2*x+2, w-1)
			v0, v1, v2, v3 := srow[i0], srow[i1], srow[i2], srow[i3]
			if clampAlpha {
				v0 = clampF32(v0, 0, 1)
				v1 = clampF32(v1, 0, 1)
				v2 = clampF32(v2, 0, 1)
				v3 = clampF32(v3, 0, 1)
			}
			out[x] = (-v0 + 9*(v1+v2) - v3) * inv16
		}
	}
	halveRaw := func(src, dst []float32, clampAlpha bool) {
		runRowsRange(dh, func(y0, y1 int) {
			if y0 >= y1 {
				return
			}
			slab := make([]float32, dw*4)
			r0, r1, r2, r3 := slab[0:dw], slab[dw:2*dw], slab[2*dw:3*dw], slab[3*dw:4*dw]
			filterPlane(src, 2*y0-1, r0, clampAlpha)
			filterPlane(src, 2*y0, r1, clampAlpha)
			filterPlane(src, 2*y0+1, r2, clampAlpha)
			filterPlane(src, 2*y0+2, r3, clampAlpha)
			for y := y0; y < y1; y++ {
				if y > y0 {
					r0, r1, r2, r3 = r2, r3, r0, r1
					filterPlane(src, 2*y+1, r2, clampAlpha)
					filterPlane(src, 2*y+2, r3, clampAlpha)
				}
				drow := dst[y*dw : (y+1)*dw]
				for x := 0; x < dw; x++ {
					drow[x] = (-r0[x] + 9*(r1[x]+r2[x]) - r3[x]) * inv16
				}
			}
		})
	}
	halveRaw(sr, dr, false)
	halveRaw(sg, dg, false)
	halveRaw(sb, db, false)
	if hasA {
		halveRaw(sa, da, true)
	}

	const alphaEps = float32(1e-4)
	runRowsRange(dh, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			base := y * dw
			sy0 := max(2*y-1, 0)
			sy1 := min(2*y+2, h-1)
			for x := 0; x < dw; x++ {
				idx := base + x
				rv, gv, bv := dr[idx], dg[idx], db[idx]
				if hasA {
					rawA := da[idx]
					if !(rawA > alphaEps) {
						dr[idx], dg[idx], db[idx], da[idx] = 0, 0, 0, 0
						continue
					}
					a := min(rawA, float32(1))
					da[idx] = a
					if rawA < 0.9999 || rawA > 1.0001 {
						// Near alpha transitions or semi-transparent pixels, bound premultiplied RGB by
						// the local 4x4 straight-color envelope [a*minStraight, a*maxStraight] so r/a
						// cannot explode into HDR halos while still preserving negative wide-gamut scRGB.
						sx0 := max(2*x-1, 0)
						sx1 := min(2*x+2, w-1)
						var minSR, maxSR, minSG, maxSG, minSB, maxSB float32
						hasValidR, hasValidG, hasValidB := false, false, false
						for sy := sy0; sy <= sy1; sy++ {
							sRow := sy * w
							for sx := sx0; sx <= sx1; sx++ {
								si := sRow + sx
								srcA := clampF32(sa[si], 0, 1)
								if srcA <= alphaEps {
									continue
								}
								invA := float32(1) / srcA
								if tr := sr[si] * invA; tr == tr {
									if !hasValidR {
										minSR, maxSR, hasValidR = tr, tr, true
									} else {
										if tr < minSR {
											minSR = tr
										}
										if tr > maxSR {
											maxSR = tr
										}
									}
								}
								if tg := sg[si] * invA; tg == tg {
									if !hasValidG {
										minSG, maxSG, hasValidG = tg, tg, true
									} else {
										if tg < minSG {
											minSG = tg
										}
										if tg > maxSG {
											maxSG = tg
										}
									}
								}
								if tb := sb[si] * invA; tb == tb {
									if !hasValidB {
										minSB, maxSB, hasValidB = tb, tb, true
									} else {
										if tb < minSB {
											minSB = tb
										}
										if tb > maxSB {
											maxSB = tb
										}
									}
								}
							}
						}
						if hasValidR {
							dr[idx] = clampF32(rv, a*minSR, a*maxSR)
						} else {
							dr[idx] = 0
						}
						if hasValidG {
							dg[idx] = clampF32(gv, a*minSG, a*maxSG)
						} else {
							dg[idx] = 0
						}
						if hasValidB {
							db[idx] = clampF32(bv, a*minSB, a*maxSB)
						} else {
							db[idx] = 0
						}
						continue
					}
				}
				// Opaque pixel fast path: only inspect local 4x4 support when a channel is negative or NaN,
				// clamping ringing to min(0, localMin) while preserving valid negative scRGB gamut values.
				if rv < 0 || gv < 0 || bv < 0 || rv != rv || gv != gv || bv != bv {
					sx0 := max(2*x-1, 0)
					sx1 := min(2*x+2, w-1)
					var minR, minG, minB float32
					for sy := sy0; sy <= sy1; sy++ {
						sRow := sy * w
						for sx := sx0; sx <= sx1; sx++ {
							si := sRow + sx
							if v := sr[si]; v < minR {
								minR = v
							}
							if v := sg[si]; v < minG {
								minG = v
							}
							if v := sb[si]; v < minB {
								minB = v
							}
						}
					}
					if rv != rv {
						dr[idx] = 0
					} else if rv < minR {
						dr[idx] = minR
					}
					if gv != gv {
						dg[idx] = 0
					} else if gv < minG {
						dg[idx] = minG
					}
					if bv != bv {
						db[idx] = 0
					} else if bv < minB {
						db[idx] = minB
					}
				}
			}
		}
	})
	return dr, dg, db, da, dw, dh
}

// PrepareFloatBitmaps pre-packs crisp cascading FP16 mip levels on the background decode worker
// so opening high-resolution OpenEXR files never stalls the UI thread.
func (a *Asset) PrepareFloatBitmaps() {
	if a == nil || !hasNativeGPU16(a.Bitmap) {
		return
	}
	a.mu.RLock()
	lin := a.Linear
	a.mu.RUnlock()
	if lin == nil || lin.W <= 0 || lin.H <= 0 {
		return
	}
	pr, pg, pb, pa, pw, ph := floatLevel0Planes(lin)
	buf0 := packLinearFP16(pr, pg, pb, pa, pw, ph)
	built := make(map[int]*ui.Bitmap, 4)
	a.mu.RLock()
	fb0 := a.gpu16FallbackForLevelLocked(0, pw, ph)
	a.mu.RUnlock()
	built[0] = attachGPU16(fb0, buf0, true)
	tailLevel := 0
	for level := 1; max(pw, ph) > prebuiltMipMaxSide && (pw > 1 || ph > 1); level++ {
		pr, pg, pb, pa, pw, ph = halveLinearFloat(pr, pg, pb, pa, pw, ph)
		buf := packLinearFP16(pr, pg, pb, pa, pw, ph)
		a.mu.RLock()
		fallback := a.gpu16FallbackForLevelLocked(level, pw, ph)
		a.mu.RUnlock()
		built[level] = attachGPU16(fallback, buf, true)
		tailLevel = level
	}
	var discard []*ui.Bitmap
	a.mu.Lock()
	if !a.closed.Load() && a.Linear != nil {
		if a.floatLevels == nil {
			a.floatLevels = make(map[int]*ui.Bitmap, len(built))
		}
		for lvl, bmp := range built {
			if a.floatLevels[lvl] == nil {
				a.floatLevels[lvl] = bmp
			} else {
				discard = append(discard, bmp)
			}
		}
		a.floatTailR, a.floatTailG, a.floatTailB, a.floatTailA = pr, pg, pb, pa
		a.floatTailW, a.floatTailH, a.floatTailLevel = pw, ph, tailLevel
	} else {
		for _, bmp := range built {
			discard = append(discard, bmp)
		}
	}
	a.mu.Unlock()
	for _, bmp := range discard {
		disposeBitmap(bmp)
	}
}

// FloatBitmap packs linear FP16 texels (OpenEXR) for the requested mip level.
// Fit levels are pre-packed on the background decode worker and deeper zoom-out levels cascade
// directly from the smallest retained float mip tail so the UI thread never rescans full-res planes.
func (a *Asset) FloatBitmap(shrink float64) *ui.Bitmap {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	lin := a.Linear
	src := a.wideSource
	a.mu.RUnlock()

	if lin != nil && lin.W > 0 && lin.H > 0 {
		fw, fh, _ := gpuSafeDims(lin.W, lin.H)
		level := 0
		for shrink >= 2 && (fw>>level > 1 || fh>>level > 1) {
			level++
			shrink /= 2
		}
		a.mu.RLock()
		if b := a.floatLevels[level]; b != nil && !isBitmapEvicted(b) {
			a.mu.RUnlock()
			return b
		}
		tr, tg, tb, ta, tw, th, tLevel := a.floatTailR, a.floatTailG, a.floatTailB, a.floatTailA, a.floatTailW, a.floatTailH, a.floatTailLevel
		a.mu.RUnlock()

		var pr, pg, pb, pa []float32
		var pw, ph, startLevel int
		built := make(map[int]*ui.Bitmap, 2)
		if len(tr) > 0 && tw > 0 && th > 0 && tLevel < level {
			pr, pg, pb, pa, pw, ph, startLevel = tr, tg, tb, ta, tw, th, tLevel
		} else {
			pr, pg, pb, pa, pw, ph = floatLevel0Planes(lin)
			startLevel = 0
			a.mu.RLock()
			need0 := a.floatLevels[0] == nil
			fb0 := a.gpu16FallbackForLevelLocked(0, pw, ph)
			a.mu.RUnlock()
			if need0 {
				built[0] = attachGPU16(fb0, packLinearFP16(pr, pg, pb, pa, pw, ph), true)
			}
		}
		for l := startLevel + 1; l <= level; l++ {
			pr, pg, pb, pa, pw, ph = halveLinearFloat(pr, pg, pb, pa, pw, ph)
			a.mu.RLock()
			need := a.floatLevels[l] == nil
			fb := a.gpu16FallbackForLevelLocked(l, pw, ph)
			a.mu.RUnlock()
			if need {
				built[l] = attachGPU16(fb, packLinearFP16(pr, pg, pb, pa, pw, ph), true)
			}
		}
		var discard []*ui.Bitmap
		a.mu.Lock()
		if a.closed.Load() {
			for _, bmp := range built {
				discard = append(discard, bmp)
			}
			a.mu.Unlock()
			for _, bmp := range discard {
				disposeBitmap(bmp)
			}
			return nil
		}
		if a.floatLevels == nil {
			a.floatLevels = make(map[int]*ui.Bitmap, len(built))
		}
		for l, bmp := range built {
			if a.floatLevels[l] == nil {
				a.floatLevels[l] = bmp
			} else {
				discard = append(discard, bmp)
			}
		}
		if level >= a.floatTailLevel && len(pr) > 0 {
			a.floatTailR, a.floatTailG, a.floatTailB, a.floatTailA = pr, pg, pb, pa
			a.floatTailW, a.floatTailH, a.floatTailLevel = pw, ph, level
		}
		res := a.floatLevels[level]
		a.mu.Unlock()
		for _, bmp := range discard {
			disposeBitmap(bmp)
		}
		return res
	}

	if src == nil {
		return a.DisplayBitmap(shrink)
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	fw, fh, _ := gpuSafeDims(sw, sh)
	level := 0
	for shrink >= 2 && (fw>>level > 1 || fh>>level > 1) {
		level++
		shrink /= 2
	}
	a.mu.RLock()
	if b := a.floatLevels[level]; b != nil && !isBitmapEvicted(b) {
		a.mu.RUnlock()
		return b
	}
	a.mu.RUnlock()

	step := 1 << level
	dw, dh := max((fw+step-1)/step, 1), max((fh+step-1)/step, 1)
	buf := make([]byte, dw*dh*8)
	read := radiance.StraightSampler(src)
	origin := sb.Min
	sxScale := float64(sw) / float64(dw)
	syScale := float64(sh) / float64(dh)
	runRowsRange(dh, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sy0 := int(float64(y) * syScale)
			sy1 := min(max(int(math.Ceil(float64(y+1)*syScale)), sy0+1), sh)
			stepY := max((sy1-sy0)/4, 1)
			for x := 0; x < dw; x++ {
				sx0 := int(float64(x) * sxScale)
				sx1 := min(max(int(math.Ceil(float64(x+1)*sxScale)), sx0+1), sw)
				stepX := max((sx1-sx0)/4, 1)
				var r, g, b, alpha float64
				var cnt int
				for sy := sy0; sy < sy1; sy += stepY {
					for sx := sx0; sx < sx1; sx += stepX {
						p := read(sx+origin.X, sy+origin.Y)
						av := float64(p.A) / 65535
						r += float64(p.R) / 65535 * av
						g += float64(p.G) / 65535 * av
						b += float64(p.B) / 65535 * av
						alpha += av
						cnt++
					}
				}
				if cnt > 0 {
					invN := 1.0 / float64(cnt)
					offset := (y*dw + x) * 8
					binary.LittleEndian.PutUint16(buf[offset:], radiance.Half(float32(r*invN)))
					binary.LittleEndian.PutUint16(buf[offset+2:], radiance.Half(float32(g*invN)))
					binary.LittleEndian.PutUint16(buf[offset+4:], radiance.Half(float32(b*invN)))
					binary.LittleEndian.PutUint16(buf[offset+6:], radiance.Half(float32(alpha*invN)))
				}
			}
		}
	})

	a.mu.RLock()
	fallback := a.gpu16FallbackForLevelLocked(level, dw, dh)
	a.mu.RUnlock()
	bmp := attachGPU16(fallback, buf, true)
	var discard *ui.Bitmap
	a.mu.Lock()
	if a.closed.Load() {
		discard = bmp
		bmp = nil
	} else {
		if a.floatLevels == nil {
			a.floatLevels = make(map[int]*ui.Bitmap)
		}
		if a.floatLevels[level] == nil {
			a.floatLevels[level] = bmp
		} else {
			discard = bmp
			bmp = a.floatLevels[level]
		}
	}
	a.mu.Unlock()
	disposeBitmap(discard)
	return bmp
}

func runRowsRange(h int, fn func(y0, y1 int)) {
	if h <= 0 {
		return
	}
	workers := min(runtime.GOMAXPROCS(0), max(1, h/32))
	if workers <= 1 {
		fn(0, h)
		return
	}
	rows := (h + workers - 1) / workers
	var wg sync.WaitGroup
	for first := 0; first < h; first += rows {
		last := min(h, first+rows)
		wg.Add(1)
		go func(y0, y1 int) {
			defer wg.Done()
			fn(y0, y1)
		}(first, last)
	}
	wg.Wait()
}
