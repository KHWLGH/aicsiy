package decoder

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"math"
	"runtime"
	"sync"

	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
)

type gpu16Setter interface {
	SetGPU16(pixels []byte, floatTex bool)
}

func attachGPU16(fallback *image.RGBA, pixels []byte, floatTex bool) *ui.Bitmap {
	bmp := ui.NewBitmap(fallback)
	if s, ok := any(bmp).(gpu16Setter); ok {
		s.SetGPU16(pixels, floatTex)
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

// PrepareDisplayLevels pre-computes fit-view mip levels on the background decode worker
// so DisplayBitmap(shrink) on the main UI thread never blocks running CPU downsampling.
// Returns the smallest pre-built level whose longest side is still >= PreviewMaxSide
// so MakePreview scans 4x-16x fewer pixels.
func (a *Asset) PrepareDisplayLevels() *image.RGBA {
	if a == nil || a.base == nil {
		return nil
	}
	src := a.base
	for max(src.Rect.Dx(), src.Rect.Dy()) > 1600 {
		dst := halveSharpRGBA(src)
		a.levels = append(a.levels, dst)
		a.levelBitmaps = append(a.levelBitmaps, ui.NewBitmap(dst))
		src = dst
	}
	return src
}

// DisplayBitmap selects a sharp Catmull-Rom / Lanczos-2 mip level for shader minification.
// Dimensions passed to the geometry transform remain those of the original document.
func (a *Asset) DisplayBitmap(shrink float64) *ui.Bitmap {
	if a.SVG != nil && shrink > 0 {
		return a.vectorBitmap(shrink)
	}
	if a.base == nil || shrink < 2 {
		return a.Bitmap
	}
	src := a.base
	level := 0
	for shrink >= 2 && (src.Rect.Dx() > 1 || src.Rect.Dy() > 1) {
		if level == len(a.levels) {
			dst := halveSharpRGBA(src)
			a.levels = append(a.levels, dst)
			a.levelBitmaps = append(a.levelBitmaps, ui.NewBitmap(dst))
		}
		src = a.levels[level]
		level++
		shrink /= 2
	}
	if level == 0 {
		return a.Bitmap
	}
	return a.levelBitmaps[level-1]
}

// halveSharpRGBA downsamples src by 2x using an exact separable 6-tap Lanczos-3 kernel
// ([+6, -35, +157, +157, -35, +6] / 256) with a per-worker L2-cache-resident 6-row ring buffer,
// matching desktop Lanczos-3 viewers while preserving premultiplied alpha invariants.
func halveSharpRGBA(src *image.RGBA) *image.RGBA {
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

	filterRow := func(sy int, out []int32) {
		if sy < 0 {
			sy = 0
		} else if sy >= h {
			sy = h - 1
		}
		srow := src.Pix[sy*src.Stride : sy*src.Stride+w*4]
		// Left edge (x = 0)
		for x := 0; x < innerStart; x++ {
			i0 := max(2*x-2, 0) * 4
			i1 := max(2*x-1, 0) * 4
			i2 := min(2*x, w-1) * 4
			i3 := min(2*x+1, w-1) * 4
			i4 := min(2*x+2, w-1) * 4
			i5 := min(2*x+3, w-1) * 4
			d := x * 4
			out[d+0] = 6*(int32(srow[i0+0])+int32(srow[i5+0])) - 35*(int32(srow[i1+0])+int32(srow[i4+0])) + 157*(int32(srow[i2+0])+int32(srow[i3+0]))
			out[d+1] = 6*(int32(srow[i0+1])+int32(srow[i5+1])) - 35*(int32(srow[i1+1])+int32(srow[i4+1])) + 157*(int32(srow[i2+1])+int32(srow[i3+1]))
			out[d+2] = 6*(int32(srow[i0+2])+int32(srow[i5+2])) - 35*(int32(srow[i1+2])+int32(srow[i4+2])) + 157*(int32(srow[i2+2])+int32(srow[i3+2]))
			out[d+3] = 6*(int32(srow[i0+3])+int32(srow[i5+3])) - 35*(int32(srow[i1+3])+int32(srow[i4+3])) + 157*(int32(srow[i2+3])+int32(srow[i3+3]))
		}
		// Unclamped interior fast path: 2*x-2 >= 0 and 2*x+3 < w
		if innerEnd > innerStart {
			_ = out[innerEnd*4-1]
			_ = srow[(2*(innerEnd-1)+3)*4+3]
			for x := innerStart; x < innerEnd; x++ {
				o := (2*x - 2) * 4
				d := x * 4
				out[d+0] = 6*(int32(srow[o+0])+int32(srow[o+20])) - 35*(int32(srow[o+4])+int32(srow[o+16])) + 157*(int32(srow[o+8])+int32(srow[o+12]))
				out[d+1] = 6*(int32(srow[o+1])+int32(srow[o+21])) - 35*(int32(srow[o+5])+int32(srow[o+17])) + 157*(int32(srow[o+9])+int32(srow[o+13]))
				out[d+2] = 6*(int32(srow[o+2])+int32(srow[o+22])) - 35*(int32(srow[o+6])+int32(srow[o+18])) + 157*(int32(srow[o+10])+int32(srow[o+14]))
				out[d+3] = 6*(int32(srow[o+3])+int32(srow[o+23])) - 35*(int32(srow[o+7])+int32(srow[o+19])) + 157*(int32(srow[o+11])+int32(srow[o+15]))
			}
		}
		// Right edge
		for x := innerEnd; x < dw; x++ {
			i0 := max(2*x-2, 0) * 4
			i1 := max(2*x-1, 0) * 4
			i2 := min(2*x, w-1) * 4
			i3 := min(2*x+1, w-1) * 4
			i4 := min(2*x+2, w-1) * 4
			i5 := min(2*x+3, w-1) * 4
			d := x * 4
			out[d+0] = 6*(int32(srow[i0+0])+int32(srow[i5+0])) - 35*(int32(srow[i1+0])+int32(srow[i4+0])) + 157*(int32(srow[i2+0])+int32(srow[i3+0]))
			out[d+1] = 6*(int32(srow[i0+1])+int32(srow[i5+1])) - 35*(int32(srow[i1+1])+int32(srow[i4+1])) + 157*(int32(srow[i2+1])+int32(srow[i3+1]))
			out[d+2] = 6*(int32(srow[i0+2])+int32(srow[i5+2])) - 35*(int32(srow[i1+2])+int32(srow[i4+2])) + 157*(int32(srow[i2+2])+int32(srow[i3+2]))
			out[d+3] = 6*(int32(srow[i0+3])+int32(srow[i5+3])) - 35*(int32(srow[i1+3])+int32(srow[i4+3])) + 157*(int32(srow[i2+3])+int32(srow[i3+3]))
		}
	}

	runRowsRange(dh, func(y0, y1 int) {
		if y0 >= y1 {
			return
		}
		stride32 := dw * 4
		slab := make([]int32, stride32*6)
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
			_ = drow[stride32-1]
			for d := 0; d < stride32; d += 4 {
				a := (6*(r0[d+3]+r5[d+3]) - 35*(r1[d+3]+r4[d+3]) + 157*(r2[d+3]+r3[d+3]) + 32768) >> 16
				if a <= 0 {
					drow[d+0], drow[d+1], drow[d+2], drow[d+3] = 0, 0, 0, 0
					continue
				}
				if a > 255 {
					a = 255
				}
				rv := (6*(r0[d+0]+r5[d+0]) - 35*(r1[d+0]+r4[d+0]) + 157*(r2[d+0]+r3[d+0]) + 32768) >> 16
				gv := (6*(r0[d+1]+r5[d+1]) - 35*(r1[d+1]+r4[d+1]) + 157*(r2[d+1]+r3[d+1]) + 32768) >> 16
				bv := (6*(r0[d+2]+r5[d+2]) - 35*(r1[d+2]+r4[d+2]) + 157*(r2[d+2]+r3[d+2]) + 32768) >> 16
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
				drow[d+0] = byte(rv)
				drow[d+1] = byte(gv)
				drow[d+2] = byte(bv)
				drow[d+3] = byte(a)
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
	gpuSafeMaxDim    = 12288
	gpuSafeMaxPixels = 64 << 20
)

// clampDisplayTextureRGBA guarantees an RGBA image fits safely within hardware GPU texture
// caps (<=12288px per side and <=64MP) using crisp parallel box/bilinear downsampling.
func clampDisplayTextureRGBA(src *image.RGBA) (*image.RGBA, bool) {
	if src == nil {
		return nil, false
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	if w <= gpuSafeMaxDim && h <= gpuSafeMaxDim && uint64(w)*uint64(h) <= gpuSafeMaxPixels {
		return src, false
	}
	scale := 1.0
	if w > gpuSafeMaxDim {
		scale = min(scale, float64(gpuSafeMaxDim)/float64(w))
	}
	if h > gpuSafeMaxDim {
		scale = min(scale, float64(gpuSafeMaxDim)/float64(h))
	}
	if uint64(w)*uint64(h) > gpuSafeMaxPixels {
		scale = min(scale, math.Sqrt(float64(gpuSafeMaxPixels)/(float64(w)*float64(h))))
	}
	dw := max(int(math.Round(float64(w)*scale)), 1)
	dh := max(int(math.Round(float64(h)*scale)), 1)
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	sxScale := float64(w) / float64(dw)
	syScale := float64(h) / float64(dh)
	runRowsRange(dh, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sy0 := int(float64(y) * syScale)
			sy1 := min(max(int(math.Ceil(float64(y+1)*syScale)), sy0+1), h)
			drow := dst.Pix[y*dst.Stride:]
			for x := 0; x < dw; x++ {
				sx0 := int(float64(x) * sxScale)
				sx1 := min(max(int(math.Ceil(float64(x+1)*sxScale)), sx0+1), w)
				var r, g, b, a, cnt uint32
				stepY := max((sy1-sy0)/4, 1)
				stepX := max((sx1-sx0)/4, 1)
				for sy := sy0; sy < sy1; sy += stepY {
					srow := src.Pix[sy*src.Stride:]
					for sx := sx0; sx < sx1; sx += stepX {
						o := sx * 4
						r += uint32(srow[o+0])
						g += uint32(srow[o+1])
						b += uint32(srow[o+2])
						a += uint32(srow[o+3])
						cnt++
					}
				}
				if cnt > 0 {
					do := x * 4
					drow[do+0] = uint8((r + cnt/2) / cnt)
					drow[do+1] = uint8((g + cnt/2) / cnt)
					drow[do+2] = uint8((b + cnt/2) / cnt)
					drow[do+3] = uint8((a + cnt/2) / cnt)
				}
			}
		}
	})
	return dst, true
}

func (a *Asset) vectorBitmap(shrink float64) *ui.Bitmap {
	side := max(a.Width, a.Height)
	target := float64(side) / shrink
	bw, bh := a.Bitmap.Size()
	if target <= float64(max(bw, bh)) {
		return a.Bitmap
	}
	scale := math.Exp2(math.Ceil(math.Log2(target/float64(side))*2) / 2)
	scale = min(scale, 8192/float64(side), math.Sqrt((24<<20)/(float64(a.Width)*float64(a.Height))))
	w, h := max(1, int(math.Ceil(float64(a.Width)*scale))), max(1, int(math.Ceil(float64(a.Height)*scale)))
	if a.svgLevelSide != max(w, h) {
		a.svgLevel = ui.NewBitmap(a.SVG.Image(w, h, color.White))
		a.svgLevelSide = max(w, h)
	}
	return a.svgLevel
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

// DrawVectorRegion draws only visible SVG tiles at the current physical pixel density,
// rasterizing missing tiles asynchronously off the UI thread while showing the cached fallback
// bitmap underneath so deep SVG zoom never stalls the 120Hz frame loop.
func (a *Asset) DrawVectorRegion(p *ui.Painter, dst, visible ui.Rect, onReady ...func()) bool {
	if len(a.svgData) == 0 || dst.W <= 0 || dst.H <= 0 {
		return false
	}
	const side = 768
	scale := float64(max(p.Scale(), 1))
	level := int(math.Ceil(math.Log2(max(float64(dst.W)*scale/float64(a.Width), float64(dst.H)*scale/float64(a.Height))) * 4))
	density := math.Exp2(float64(level) / 4)
	tw, th := float32(side/(density*float64(a.Width)))*dst.W, float32(side/(density*float64(a.Height)))*dst.H
	left, top := max(visible.X, dst.X), max(visible.Y, dst.Y)
	right, bottom := min(visible.X+visible.W, dst.X+dst.W), min(visible.Y+visible.H, dst.Y+dst.H)
	if left >= right || top >= bottom {
		return true
	}

	var notify func()
	if len(onReady) > 0 {
		notify = onReady[0]
	}

	// First pass: inspect cached tiles and check if any visible tile still needs rasterization.
	type tileDraw struct {
		key [3]int
		r   ui.Rect
		bmp *ui.Bitmap
	}
	var draws []tileDraw
	var missing [][3]int

	a.svgTileMu.Lock()
	if a.svgTiles == nil {
		a.svgTiles = make(map[[3]int]*ui.Bitmap)
	}
	if a.svgTilePending == nil {
		a.svgTilePending = make(map[[3]int]bool)
	}
	for y := int(math.Floor(float64((top - dst.Y) / th))); dst.Y+float32(y)*th < bottom; y++ {
		for x := int(math.Floor(float64((left - dst.X) / tw))); dst.X+float32(x)*tw < right; x++ {
			key := [3]int{level, x, y}
			tr := ui.Rect{X: dst.X + float32(x)*tw, Y: dst.Y + float32(y)*th, W: tw, H: th}
			bmp := a.svgTiles[key]
			draws = append(draws, tileDraw{key: key, r: tr, bmp: bmp})
			if bmp == nil && !a.svgTilePending[key] {
				a.svgTilePending[key] = true
				missing = append(missing, key)
			}
		}
	}
	a.svgTileMu.Unlock()

	if len(missing) > 0 {
		innerSVG := stripSVGXMLProlog(a.svgData)
		aw, ah := a.Width, a.Height
		if notify != nil {
			// Rasterize missing SVG tiles off the UI thread to preserve 120Hz responsiveness.
			go func(keys [][3]int) {
				anyReady := false
				for _, key := range keys {
					if a.svgTileClosed.Load() {
						return
					}
					var doc bytes.Buffer
					fmt.Fprintf(&doc, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="%g %g %g %g"><svg width="%d" height="%d">`,
						side, side, float64(key[1]*side)/density, float64(key[2]*side)/density, side/density, side/density, aw, ah)
					doc.Write(innerSVG)
					doc.WriteString("</svg></svg>")
					tile, err := ui.ParseSVG(doc.Bytes())
					var img image.Image
					if err == nil && tile != nil {
						img = tile.WithDark(true).Image(side, side, color.White)
					}
					a.svgTileMu.Lock()
					delete(a.svgTilePending, key)
					if !a.svgTileClosed.Load() && img != nil && a.svgTiles != nil {
						if len(a.tileOrder) >= 64 {
							delete(a.svgTiles, a.tileOrder[0])
							a.tileOrder = a.tileOrder[1:]
						}
						a.svgTiles[key] = ui.NewBitmap(img)
						a.tileOrder = append(a.tileOrder, key)
						anyReady = true
					}
					a.svgTileMu.Unlock()
				}
				if anyReady && !a.svgTileClosed.Load() {
					notify()
				}
			}(missing)
		} else {
			// Synchronous fallback when no async repaint callback is provided (e.g. headless tests).
			for i := range draws {
				if draws[i].bmp != nil {
					continue
				}
				key := draws[i].key
				var doc bytes.Buffer
				fmt.Fprintf(&doc, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="%g %g %g %g"><svg width="%d" height="%d">`,
					side, side, float64(key[1]*side)/density, float64(key[2]*side)/density, side/density, side/density, aw, ah)
				doc.Write(innerSVG)
				doc.WriteString("</svg></svg>")
				tile, err := ui.ParseSVG(doc.Bytes())
				if err != nil {
					a.svgTileMu.Lock()
					delete(a.svgTilePending, key)
					a.svgTileMu.Unlock()
					return false
				}
				bmp := ui.NewBitmap(tile.WithDark(true).Image(side, side, color.White))
				a.svgTileMu.Lock()
				delete(a.svgTilePending, key)
				if a.svgTiles != nil {
					if len(a.tileOrder) >= 64 {
						delete(a.svgTiles, a.tileOrder[0])
						a.tileOrder = a.tileOrder[1:]
					}
					a.svgTiles[key] = bmp
					a.tileOrder = append(a.tileOrder, key)
				}
				a.svgTileMu.Unlock()
				draws[i].bmp = bmp
			}
		}
	}

	// Paint fallback base bitmap underneath if any tile is still pending async rasterization.
	anyMissing := false
	for _, d := range draws {
		if d.bmp == nil {
			anyMissing = true
			break
		}
	}
	if anyMissing && a.Bitmap != nil {
		p.Image(a.Bitmap, dst, ui.FillBox)
	}
	for _, d := range draws {
		if d.bmp != nil {
			p.Image(d.bmp, d.r, ui.FillBox)
		}
	}
	return true
}

// HasRasterTiles reports whether this asset retains full-resolution source pixels for
// razor-sharp viewport tile rendering of tall/wide oversized images (e.g. long screenshots / comics).
func (a *Asset) HasRasterTiles() bool {
	return a != nil && a.fullRaster != nil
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

// DrawRasterRegion draws only visible 1024x1024 full-resolution tiles from fullRaster at 1:1
// sharpness for tall screenshots, comics, and wide panoramas that exceed single-texture GPU caps.
func (a *Asset) DrawRasterRegion(p *ui.Painter, dst, visible ui.Rect) bool {
	return a.DrawRasterRegionTransformed(p, dst, visible, 0, false, false)
}

// DrawRasterRegionTransformed renders visible 1024x1024 full-resolution tiles with 90° rotation
// and horizontal/vertical mirror support so long screenshots remain sharp even when rotated/flipped.
func (a *Asset) DrawRasterRegionTransformed(p *ui.Painter, dst, visible ui.Rect, rot90 int, flipH, flipV bool) bool {
	if a == nil || a.fullRaster == nil || dst.W <= 0 || dst.H <= 0 {
		return false
	}
	fw := a.fullRaster.Rect.Dx()
	fh := a.fullRaster.Rect.Dy()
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
			ok = a.DrawRasterRegionTransformed(p, unrotDst, unrotVis, 0, false, false)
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
	if a.rasterTiles == nil {
		a.rasterTiles = make(map[[2]int]*ui.Bitmap, 16)
	}
	scaleX := dst.W / float32(fw)
	scaleY := dst.H / float32(fh)

	for ty := ty0; ty <= ty1; ty++ {
		py0 := ty * tileSide
		py1 := min(py0+tileSide, fh)
		th := py1 - py0
		for tx := tx0; tx <= tx1; tx++ {
			px0 := tx * tileSide
			px1 := min(px0+tileSide, fw)
			tw := px1 - px0
			key := [2]int{tx, ty}
			bmp := a.rasterTiles[key]
			if bmp == nil {
				tileImg := image.NewRGBA(image.Rect(0, 0, tw, th))
				for row := 0; row < th; row++ {
					srcOff := (py0+row)*a.fullRaster.Stride + px0*4
					dstOff := row * tileImg.Stride
					copy(tileImg.Pix[dstOff:dstOff+tw*4], a.fullRaster.Pix[srcOff:srcOff+tw*4])
				}
				bmp = ui.NewBitmap(tileImg)
				if len(a.rasterOrder) >= maxCachedTiles {
					evict := a.rasterOrder[0]
					a.rasterOrder = a.rasterOrder[1:]
					delete(a.rasterTiles, evict)
				}
				a.rasterTiles[key] = bmp
				a.rasterOrder = append(a.rasterOrder, key)
			}
			tileRect := ui.Rect{
				X: dst.X + float32(px0)*scaleX,
				Y: dst.Y + float32(py0)*scaleY,
				W: float32(tw) * scaleX,
				H: float32(th) * scaleY,
			}
			p.Image(bmp, tileRect, ui.FillBox)
		}
	}
	return true
}

func (a *Asset) HasPrecision() bool { return a.wideSource != nil }

// ProofBitmap provides an 8-bit encoded texture for SDR backends during HDR color edits.
func (a *Asset) ProofBitmap(shrink float64) *ui.Bitmap {
	if a.CICPTransfer == 16 || a.CICPTransfer == 18 {
		return a.rawCICPBitmap(shrink)
	}
	if a.GainMap != nil {
		return a.DisplayBitmap(shrink)
	}
	if a.Linear == nil {
		return a.DisplayBitmap(shrink)
	}
	if a.GradeProxy == nil {
		proxy := a.Linear.PQProxy()
		a.GradeProxy = &Asset{Bitmap: ui.NewBitmap(proxy), base: proxy}
	}
	return a.GradeProxy.DisplayBitmap(shrink)
}

func (a *Asset) rawCICPBitmap(shrink float64) *ui.Bitmap {
	if a.rawCICP == nil && a.wideSource != nil {
		rawRGBA := packRawPremulRGBA8(a.wideSource)
		a.rawCICP = &Asset{Bitmap: ui.NewBitmap(rawRGBA), base: rawRGBA}
	}
	if a.rawCICP != nil {
		return a.rawCICP.DisplayBitmap(shrink)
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
func packCICP16Level0(src image.Image, w, h int) []byte {
	buf := make([]byte, w*h*8)
	origin := src.Bounds().Min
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

// halveRGBA16U downsamples a premultiplied LE RGBA16_UNORM buffer by 2x using separable
// 4-tap Lanczos-2/Catmull-Rom ([-1, 9, 9, -1] / 16) in parallel L2-hot 4-row ring buffers.
func halveRGBA16U(src []byte, w, h int) ([]byte, int, int) {
	dw, dh := (w+1)/2, (h+1)/2
	dst := make([]byte, dw*dh*8)
	if w <= 0 || h <= 0 {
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
	if a == nil || a.BitDepth <= 8 || !hasNativeGPU16(a.Bitmap) || a.wideSource == nil {
		return
	}
	w, h := a.Width, a.Height
	if w <= 0 || h <= 0 {
		return
	}
	if a.floatLevels == nil {
		a.floatLevels = make(map[int]*ui.Bitmap)
	}
	buf := packCICP16Level0(a.wideSource, w, h)
	a.floatLevels[0] = attachGPU16(a.base, buf, false)
	pw, ph := w, h
	for level := 1; max(pw, ph) > 1280 && (pw > 1 || ph > 1); level++ {
		buf, pw, ph = halveRGBA16U(buf, pw, ph)
		fallback := a.cicpFallbackForLevel(level, pw, ph)
		a.floatLevels[level] = attachGPU16(fallback, buf, false)
	}
}

func (a *Asset) cicpFallbackForLevel(level, dw, dh int) *image.RGBA {
	if level > 0 && level-1 < len(a.levels) && a.levels[level-1] != nil &&
		a.levels[level-1].Rect.Dx() == dw && a.levels[level-1].Rect.Dy() == dh {
		return a.levels[level-1]
	}
	return image.NewRGBA(image.Rect(0, 0, dw, dh))
}

// CICPBitmap returns a 16-bit RGBA16_UNORM GPU texture (zero float conversion) when
// SetGPU16 is available and source depth > 8, or the raw 8-bit CICP texture otherwise.
func (a *Asset) CICPBitmap(shrink float64) *ui.Bitmap {
	if a.BitDepth <= 8 || !hasNativeGPU16(a.Bitmap) || a.wideSource == nil {
		return a.rawCICPBitmap(shrink)
	}
	level := 0
	for shrink >= 2 && (a.Width>>level > 1 || a.Height>>level > 1) {
		level++
		shrink /= 2
	}
	if b := a.floatLevels[level]; b != nil {
		return b
	}
	src := a.wideSource
	w, h := a.Width, a.Height
	buf := packCICP16Level0(src, w, h)
	pw, ph := w, h
	if a.floatLevels == nil {
		a.floatLevels = make(map[int]*ui.Bitmap)
	}
	if a.floatLevels[0] == nil {
		a.floatLevels[0] = attachGPU16(a.base, buf, false)
	}
	for l := 1; l <= level; l++ {
		buf, pw, ph = halveRGBA16U(buf, pw, ph)
		if a.floatLevels[l] == nil {
			fallback := a.cicpFallbackForLevel(l, pw, ph)
			a.floatLevels[l] = attachGPU16(fallback, buf, false)
		}
	}
	return a.floatLevels[level]
}

func (a *Asset) rawCICPBitmapFrame(level, step int) *image.RGBA {
	if a.rawCICP == nil && a.wideSource != nil {
		rawRGBA := packRawPremulRGBA8(a.wideSource)
		a.rawCICP = &Asset{Bitmap: ui.NewBitmap(rawRGBA), base: rawRGBA}
	}
	if a.rawCICP == nil {
		return a.base
	}
	if level > 0 {
		a.rawCICP.DisplayBitmap(float64(step))
		if level-1 < len(a.rawCICP.levels) {
			return a.rawCICP.levels[level-1]
		}
	}
	return a.rawCICP.base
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

func halveLinearFloat(sr, sg, sb, sa []float32, w, h int) (dr, dg, db, da []float32, dw, dh int) {
	dw, dh = (w+1)/2, (h+1)/2
	dr = make([]float32, dw*dh)
	dg = make([]float32, dw*dh)
	db = make([]float32, dw*dh)
	hasA := sa != nil
	if hasA {
		da = make([]float32, dw*dh)
	}
	const inv16 = float32(1.0 / 16.0)
	filterPlane := func(src []float32, sy int, out []float32) {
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
			out[x] = (-srow[i0] + 9*(srow[i1]+srow[i2]) - srow[i3]) * inv16
		}
	}
	halveOne := func(src, dst []float32, clampMax1 bool) {
		runRowsRange(dh, func(y0, y1 int) {
			if y0 >= y1 {
				return
			}
			slab := make([]float32, dw*4)
			r0, r1, r2, r3 := slab[0:dw], slab[dw:2*dw], slab[2*dw:3*dw], slab[3*dw:4*dw]
			filterPlane(src, 2*y0-1, r0)
			filterPlane(src, 2*y0, r1)
			filterPlane(src, 2*y0+1, r2)
			filterPlane(src, 2*y0+2, r3)
			for y := y0; y < y1; y++ {
				if y > y0 {
					r0, r1, r2, r3 = r2, r3, r0, r1
					filterPlane(src, 2*y+1, r2)
					filterPlane(src, 2*y+2, r3)
				}
				drow := dst[y*dw : (y+1)*dw]
				for x := 0; x < dw; x++ {
					v := (-r0[x] + 9*(r1[x]+r2[x]) - r3[x]) * inv16
					if v < 0 {
						v = 0
					} else if clampMax1 && v > 1 {
						v = 1
					}
					drow[x] = v
				}
			}
		})
	}
	halveOne(sr, dr, false)
	halveOne(sg, dg, false)
	halveOne(sb, db, false)
	if hasA {
		halveOne(sa, da, true)
	}
	return dr, dg, db, da, dw, dh
}

// PrepareFloatBitmaps pre-packs crisp cascading FP16 mip levels on the background decode worker
// so opening high-resolution OpenEXR files never stalls the UI thread.
func (a *Asset) PrepareFloatBitmaps() {
	if a == nil || a.Linear == nil || !hasNativeGPU16(a.Bitmap) {
		return
	}
	lin := a.Linear
	w, h := a.Width, a.Height
	if w <= 0 || h <= 0 {
		return
	}
	if a.floatLevels == nil {
		a.floatLevels = make(map[int]*ui.Bitmap)
	}
	buf0 := packLinearFP16(lin.R, lin.G, lin.B, lin.A, w, h)
	a.floatLevels[0] = attachGPU16(a.base, buf0, true)
	pr, pg, pb, pa := lin.R, lin.G, lin.B, lin.A
	pw, ph := w, h
	for level := 1; max(pw, ph) > 1280 && (pw > 1 || ph > 1); level++ {
		pr, pg, pb, pa, pw, ph = halveLinearFloat(pr, pg, pb, pa, pw, ph)
		buf := packLinearFP16(pr, pg, pb, pa, pw, ph)
		fallback := a.cicpFallbackForLevel(level, pw, ph)
		a.floatLevels[level] = attachGPU16(fallback, buf, true)
	}
}

// FloatBitmap packs linear FP16 texels (OpenEXR) for the requested mip level.
// Fit levels are pre-packed on the background decode worker so the UI thread never blocks.
func (a *Asset) FloatBitmap(shrink float64) *ui.Bitmap {
	level := 0
	for shrink >= 2 && (a.Width>>level > 1 || a.Height>>level > 1) {
		level++
		shrink /= 2
	}
	if b := a.floatLevels[level]; b != nil {
		return b
	}
	src := a.wideSource
	if src == nil {
		return a.DisplayBitmap(shrink)
	}
	w, h := a.Width, a.Height
	step := 1 << level
	dw, dh := (w+step-1)/step, (h+step-1)/step
	buf := make([]byte, dw*dh*8)
	linear := a.Linear

	if linear != nil && step == 1 {
		hasA := linear.A != nil
		runRowsRange(dh, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				rowOff := y * dw * 8
				baseIdx := y * w
				for x := 0; x < dw; x++ {
					i := baseIdx + x
					off := rowOff + x*8
					aVal := float32(1)
					if hasA {
						aVal = min(max(linear.A[i], 0), 1)
					}
					binary.LittleEndian.PutUint16(buf[off:], radiance.Half(linear.R[i]))
					binary.LittleEndian.PutUint16(buf[off+2:], radiance.Half(linear.G[i]))
					binary.LittleEndian.PutUint16(buf[off+4:], radiance.Half(linear.B[i]))
					binary.LittleEndian.PutUint16(buf[off+6:], radiance.Half(aVal))
				}
			}
		})
	} else {
		read := radiance.StraightSampler(src)
		origin := src.Bounds().Min
		runRowsRange(dh, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				for x := 0; x < dw; x++ {
					var r, g, b, alpha float64
					bottom, right := min((y+1)*step, h), min((x+1)*step, w)
					for sy := y * step; sy < bottom; sy++ {
						for sx := x * step; sx < right; sx++ {
							i := sy*w + sx
							if linear != nil {
								r += float64(linear.R[i])
								g += float64(linear.G[i])
								b += float64(linear.B[i])
								alpha += linear.Alpha(i)
							} else {
								p := read(sx+origin.X, sy+origin.Y)
								av := float64(p.A) / 65535
								r += float64(p.R) / 65535 * av
								g += float64(p.G) / 65535 * av
								b += float64(p.B) / 65535 * av
								alpha += av
							}
						}
					}
					invN := 1.0 / float64((bottom-y*step)*(right-x*step))
					offset := (y*dw + x) * 8
					binary.LittleEndian.PutUint16(buf[offset:], radiance.Half(float32(r*invN)))
					binary.LittleEndian.PutUint16(buf[offset+2:], radiance.Half(float32(g*invN)))
					binary.LittleEndian.PutUint16(buf[offset+4:], radiance.Half(float32(b*invN)))
					binary.LittleEndian.PutUint16(buf[offset+6:], radiance.Half(float32(alpha*invN)))
				}
			}
		})
	}

	fallback := a.base
	if level > 0 {
		a.DisplayBitmap(float64(step))
		if level-1 < len(a.levels) {
			fallback = a.levels[level-1]
		}
	}
	bmp := attachGPU16(fallback, buf, true)
	if a.floatLevels == nil {
		a.floatLevels = make(map[int]*ui.Bitmap)
	}
	a.floatLevels[level] = bmp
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
