package editor

import (
	"image"
	"math"

	"aicsiy/internal/radiance"
)

type pixelReader func(int) (float64, float64, float64, float64)

func wideSampler(w, h int, read pixelReader) func(float64, float64) (float64, float64, float64, float64) {
	return func(x, y float64) (r, g, b, a float64) {
		x = max(0, min(x, float64(w-1)))
		y = max(0, min(y, float64(h-1)))
		ix, iy := int(x), int(y)
		fx, fy := x-math.Floor(x), y-math.Floor(y)
		if fx == 0 && fy == 0 {
			return read(iy*w + ix)
		}
		for j, wy := range [2]float64{1 - fy, fy} {
			for k, wx := range [2]float64{1 - fx, fx} {
				cr, cg, cb, ca := read(min(iy+j, h-1)*w + min(ix+k, w-1))
				weight := wx * wy * ca
				r += cr * weight
				g += cg * weight
				b += cb * weight
				a += weight
			}
		}
		if a > 0 {
			r /= a
			g /= a
			b /= a
		}
		return
	}
}

func wideCatmullRomSampler(w, h int, read pixelReader, isHDR bool) func(float64, float64) (float64, float64, float64, float64) {
	return func(x, y float64) (r, g, b, a float64) {
		ix := int(math.Floor(x))
		iy := int(math.Floor(y))
		fx := x - float64(ix)
		fy := y - float64(iy)
		if fx == 0 && fy == 0 && ix >= 0 && ix < w && iy >= 0 && iy < h {
			return read(iy*w + ix)
		}
		var wx, wy [4]float64
		for i := 0; i < 4; i++ {
			wx[i] = catmullRomWeight(float64(i-1) - fx)
			wy[i] = catmullRomWeight(float64(i-1) - fy)
		}
		var wr, wg, wb, wa, wsum float64
		var loR, loG, loB, hiR, hiG, hiB float64
		firstInner := true
		for j := 0; j < 4; j++ {
			sy := clampInt(iy+j-1, 0, h-1)
			rowOff := sy * w
			for i := 0; i < 4; i++ {
				sx := clampInt(ix+i-1, 0, w-1)
				cr, cg, cb, ca := read(rowOff + sx)
				if (i == 1 || i == 2) && (j == 1 || j == 2) && ca > 1e-6 {
					if firstInner {
						loR, hiR = cr, cr
						loG, hiG = cg, cg
						loB, hiB = cb, cb
						firstInner = false
					} else {
						loR, hiR = min(loR, cr), max(hiR, cr)
						loG, hiG = min(loG, cg), max(hiG, cg)
						loB, hiB = min(loB, cb), max(hiB, cb)
					}
				}
				wt := wx[i] * wy[j]
				wa += wt * ca
				wsum += wt
				wr += wt * ca * cr
				wg += wt * ca * cg
				wb += wt * ca * cb
			}
		}
		if wsum != 0 {
			a = clamp01(wa / wsum)
		}
		if wa > 1e-6 {
			r = wr / wa
			g = wg / wa
			b = wb / wa
			if !firstInner {
				if isHDR {
					r = clampF(r, loR, hiR)
					g = clampF(g, loG, hiG)
					b = clampF(b, loB, hiB)
				} else {
					r = clamp01(r)
					g = clamp01(g)
					b = clamp01(b)
				}
			} else if !isHDR {
				r, g, b = clamp01(r), clamp01(g), clamp01(b)
			}
		}
		return r, g, b, a
	}
}

func lanczos2Weight(t float64) float64 {
	t = math.Abs(t)
	if t < 1e-9 {
		return 1.0
	}
	if t >= 2.0 {
		return 0.0
	}
	pt := math.Pi * t
	return (math.Sin(pt) / pt) * (math.Sin(pt*0.5) / (pt * 0.5))
}

func wideDownscaleSampler(w, h int, read pixelReader, scaleX, scaleY float64, isHDR bool) func(float64, float64) (float64, float64, float64, float64) {
	sxScale := max(scaleX, 1.0)
	syScale := max(scaleY, 1.0)
	// Moderate downscales (<= 2.5x): separable scaled Lanczos-2 with local anti-ringing.
	if sxScale <= 2.5 && syScale <= 2.5 {
		rx := 2.0 * sxScale
		ry := 2.0 * syScale
		invSX := 1.0 / sxScale
		invSY := 1.0 / syScale
		return func(cx, cy float64) (r, g, b, a float64) {
			x0 := max(int(math.Ceil(cx-rx)), 0)
			x1 := min(int(math.Floor(cx+rx)), w-1)
			y0 := max(int(math.Ceil(cy-ry)), 0)
			y1 := min(int(math.Floor(cy+ry)), h-1)
			if x0 > x1 {
				x0 = clampInt(int(math.Round(cx)), 0, w-1)
				x1 = x0
			}
			if y0 > y1 {
				y0 = clampInt(int(math.Round(cy)), 0, h-1)
				y1 = y0
			}
			var wxBuf [16]float64
			nx := x1 - x0 + 1
			var wxSum float64
			for i := 0; i < nx; i++ {
				wt := lanczos2Weight((float64(x0+i) - cx) * invSX)
				wxBuf[i] = wt
				wxSum += wt
			}
			if wxSum == 0 {
				wxBuf[0] = 1
				wxSum = 1
			}
			var wr, wg, wb, wa, wsum float64
			var loR, loG, loB, hiR, hiG, hiB float64
			firstInner := true
			for y := y0; y <= y1; y++ {
				dy := float64(y) - cy
				wy := lanczos2Weight(dy * invSY)
				if wy == 0 {
					continue
				}
				rowOff := y * w
				inMainY := math.Abs(dy) <= syScale
				for i := 0; i < nx; i++ {
					x := x0 + i
					cr, cg, cb, ca := read(rowOff + x)
					if inMainY && math.Abs(float64(x)-cx) <= sxScale && ca > 1e-6 {
						if firstInner {
							loR, hiR = cr, cr
							loG, hiG = cg, cg
							loB, hiB = cb, cb
							firstInner = false
						} else {
							loR, hiR = min(loR, cr), max(hiR, cr)
							loG, hiG = min(loG, cg), max(hiG, cg)
							loB, hiB = min(loB, cb), max(hiB, cb)
						}
					}
					wt := wxBuf[i] * wy
					wa += wt * ca
					wsum += wt
					wr += wt * ca * cr
					wg += wt * ca * cg
					wb += wt * ca * cb
				}
			}
			if wsum != 0 {
				a = clamp01(wa / wsum)
			}
			if wa > 1e-6 {
				r = wr / wa
				g = wg / wa
				b = wb / wa
				if !firstInner {
					if isHDR {
						// Preserve genuine negative scRGB while bounding negative ringing.
						r = max(clampF(r, min(loR, 0), max(hiR, loR)), min(loR, 0))
						g = max(clampF(g, min(loG, 0), max(hiG, loG)), min(loG, 0))
						b = max(clampF(b, min(loB, 0), max(hiB, loB)), min(loB, 0))
					} else {
						r = clamp01(r)
						g = clamp01(g)
						b = clamp01(b)
					}
				} else if !isHDR {
					r, g, b = clamp01(r), clamp01(g), clamp01(b)
				}
			}
			return r, g, b, a
		}
	}

	// Larger downscales (> 2.5x): exact fractional area-overlap integration (with stride cap for huge ratios).
	rx := sxScale * 0.5
	ry := syScale * 0.5
	return func(cx, cy float64) (r, g, b, a float64) {
		loX, hiX := cx-rx, cx+rx
		loY, hiY := cy-ry, cy+ry
		x0 := clampInt(int(math.Floor(loX+0.5)), 0, w-1)
		x1 := clampInt(int(math.Ceil(hiX-0.5)), 0, w-1)
		y0 := clampInt(int(math.Floor(loY+0.5)), 0, h-1)
		y1 := clampInt(int(math.Ceil(hiY-0.5)), 0, h-1)
		if x0 > x1 {
			x0, x1 = x1, x0
		}
		if y0 > y1 {
			y0, y1 = y1, y0
		}
		stepX := max((x1-x0+1)/12, 1)
		stepY := max((y1-y0+1)/12, 1)
		var sr, sg, sb, sa, wsum float64
		for y := y0; y <= y1; y += stepY {
			wy := 1.0
			if stepY == 1 {
				wy = min(float64(y)+0.5, hiY) - max(float64(y)-0.5, loY)
				if wy <= 0 {
					continue
				}
			}
			rowOff := y * w
			for x := x0; x <= x1; x += stepX {
				wx := 1.0
				if stepX == 1 {
					wx = min(float64(x)+0.5, hiX) - max(float64(x)-0.5, loX)
					if wx <= 0 {
						continue
					}
				}
				wt := wx * wy
				cr, cg, cb, ca := read(rowOff + x)
				wa := wt * ca
				sr += cr * wa
				sg += cg * wa
				sb += cb * wa
				sa += wa
				wsum += wt
			}
		}
		if wsum <= 0 {
			return 0, 0, 0, 0
		}
		a = clamp01(sa / wsum)
		if sa > 1e-6 {
			r = sr / sa
			g = sg / sa
			b = sb / sa
			if !isHDR {
				r, g, b = clamp01(r), clamp01(g), clamp01(b)
			}
		}
		return r, g, b, a
	}
}

func compositePremulOverNRGBA64(dst *image.NRGBA64, overlay *image.RGBA) {
	w := min(dst.Bounds().Dx(), overlay.Bounds().Dx())
	h := min(dst.Bounds().Dy(), overlay.Bounds().Dy())
	if w <= 0 || h <= 0 {
		return
	}
	const inv65535 = 1.0 / 65535.0
	parallelExportRows(w, h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			oRow := y * overlay.Stride
			dRow := y * dst.Stride
			for x := 0; x < w; x++ {
				oo := oRow + x*4
				oa := overlay.Pix[oo+3]
				if oa == 0 {
					continue
				}
				do := dRow + x*8
				if oa == 255 {
					r16 := uint16(overlay.Pix[oo+0]) * 257
					g16 := uint16(overlay.Pix[oo+1]) * 257
					b16 := uint16(overlay.Pix[oo+2]) * 257
					dst.Pix[do+0], dst.Pix[do+1] = uint8(r16>>8), uint8(r16)
					dst.Pix[do+2], dst.Pix[do+3] = uint8(g16>>8), uint8(g16)
					dst.Pix[do+4], dst.Pix[do+5] = uint8(b16>>8), uint8(b16)
					dst.Pix[do+6], dst.Pix[do+7] = 0xFF, 0xFF
					continue
				}
				sr := exportU8ToF64[overlay.Pix[oo+0]]
				sg := exportU8ToF64[overlay.Pix[oo+1]]
				sb := exportU8ToF64[overlay.Pix[oo+2]]
				sa := exportU8ToF64[oa]

				dr16 := uint16(dst.Pix[do+0])<<8 | uint16(dst.Pix[do+1])
				dg16 := uint16(dst.Pix[do+2])<<8 | uint16(dst.Pix[do+3])
				db16 := uint16(dst.Pix[do+4])<<8 | uint16(dst.Pix[do+5])
				da16 := uint16(dst.Pix[do+6])<<8 | uint16(dst.Pix[do+7])
				da := float64(da16) * inv65535
				dr := float64(dr16) * inv65535 * da
				dg := float64(dg16) * inv65535 * da
				db := float64(db16) * inv65535 * da

				inv := 1.0 - sa
				outA := sa + da*inv
				if outA <= 1e-6 {
					continue
				}
				invOutA := 1.0 / outA
				r16 := uint16(clamp01((sr+dr*inv)*invOutA)*65535.0 + 0.5)
				g16 := uint16(clamp01((sg+dg*inv)*invOutA)*65535.0 + 0.5)
				b16 := uint16(clamp01((sb+db*inv)*invOutA)*65535.0 + 0.5)
				a16 := uint16(clamp01(outA)*65535.0 + 0.5)
				dst.Pix[do+0], dst.Pix[do+1] = uint8(r16>>8), uint8(r16)
				dst.Pix[do+2], dst.Pix[do+3] = uint8(g16>>8), uint8(g16)
				dst.Pix[do+4], dst.Pix[do+5] = uint8(b16>>8), uint8(b16)
				dst.Pix[do+6], dst.Pix[do+7] = uint8(a16>>8), uint8(a16)
			}
		}
	})
}

func compositePremulOverRadiance(linear *radiance.Image, overlay *image.RGBA) {
	w := min(linear.W, overlay.Bounds().Dx())
	h := min(linear.H, overlay.Bounds().Dy())
	if w <= 0 || h <= 0 {
		return
	}
	// Pre-allocate alpha plane on linear if overlay may write alpha != 1, avoiding races in parallelRows.
	if linear.A == nil {
		// Check if any overlay pixel has partial alpha over a transparent pixel? linear is opaque (a=1),
		// so outA = sa + 1*(1-sa) == 1 everywhere! linear.A stays nil and Set never allocates.
	}
	parallelExportRows(w, h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			oRow := y * overlay.Stride
			base := y * linear.W
			for x := 0; x < w; x++ {
				oo := oRow + x*4
				oa := overlay.Pix[oo+3]
				if oa == 0 {
					continue
				}
				pa := exportU8ToF64[oa]
				var pr, pg, pb float64
				if oa == 255 {
					pr = radiance.Linear(exportU8ToF64[overlay.Pix[oo+0]])
					pg = radiance.Linear(exportU8ToF64[overlay.Pix[oo+1]])
					pb = radiance.Linear(exportU8ToF64[overlay.Pix[oo+2]])
				} else {
					invPA := 1.0 / pa
					pr = radiance.Linear(clamp01(exportU8ToF64[overlay.Pix[oo+0]] * invPA))
					pg = radiance.Linear(clamp01(exportU8ToF64[overlay.Pix[oo+1]] * invPA))
					pb = radiance.Linear(clamp01(exportU8ToF64[overlay.Pix[oo+2]] * invPA))
				}
				idx := base + x
				r, g, b, a := linear.Straight(idx)
				var alpha float64
				if a >= 1.0 {
					alpha = 1.0
				} else {
					alpha = pa + a*(1.0-pa)
				}
				if alpha <= 1e-6 {
					continue
				}
				weight := pa / alpha
				invW := 1.0 - weight
				linear.Set(idx, pr*weight+r*invW, pg*weight+g*invW, pb*weight+b*invW, alpha)
			}
		}
	})
}

func applyOutputAnnotations(dst image.Image, crop CropRect, items []Annotation) {
	if out, ok := dst.(*image.NRGBA); ok {
		RasterizeAnnotations(out, crop, items)
		return
	}
	linear, wide := dst.(*radiance.Image)
	dst64, is64 := dst.(*image.NRGBA64)
	if !wide && !is64 {
		return
	}
	bounds := dst.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return
	}

	// Track the last mosaic index so 16-bit base8 proxy is only maintained while needed.
	lastMosaicIdx := -1
	if is64 {
		for i, it := range items {
			if it.Kind == AnnotateMosaic {
				lastMosaicIdx = i
			}
		}
	}
	var base8 *image.NRGBA

	flushVectors := func(run []Annotation, idxAfter int) {
		if len(run) == 0 {
			return
		}
		overlay := rasterizeVectorRunOverlay(w, h, crop, run)
		if wide {
			compositePremulOverRadiance(linear, overlay)
			return
		}
		compositePremulOverNRGBA64(dst64, overlay)
		if base8 != nil && idxAfter <= lastMosaicIdx {
			compositePremulOverNRGBA(base8, overlay)
		}
	}

	var vecRun []Annotation
	for idx, item := range items {
		if item.Kind == AnnotateSelect || item.Kind == AnnotateEraser {
			continue
		}
		if item.Kind != AnnotateMosaic {
			vecRun = append(vecRun, item)
			continue
		}
		if len(vecRun) > 0 {
			flushVectors(vecRun, idx)
			vecRun = vecRun[:0]
		}
		if wide {
			applyHDRMosaicAnnotation(linear, crop, item)
			continue
		}
		if base8 == nil {
			base8 = toNRGBA(dst64)
		}
		overlay, rect := RenderMosaicPatch(base8, crop, item)
		if overlay == nil || rect.Empty() {
			continue
		}
		bw, bh := rect.Dx(), rect.Dy()
		const inv65535 = 1.0 / 65535.0
		updateBase := idx < lastMosaicIdx
		parallelExportRows(bw, bh, func(y0, y1 int) {
			for ly := y0; ly < y1; ly++ {
				y := rect.Min.Y + ly
				oRow := ly * overlay.Stride
				dRow := (y-dst64.Rect.Min.Y)*dst64.Stride + (rect.Min.X-dst64.Rect.Min.X)*8
				var bRow int
				if updateBase {
					bRow = (y-base8.Rect.Min.Y)*base8.Stride + (rect.Min.X-base8.Rect.Min.X)*4
				}
				for lx := 0; lx < bw; lx++ {
					oo := oRow + lx*4
					pa8 := overlay.Pix[oo+3]
					if pa8 == 0 {
						continue
					}
					do := dRow + lx*8
					da16 := uint16(dst64.Pix[do+6])<<8 | uint16(dst64.Pix[do+7])
					if da16 == 0 {
						continue
					}
					pr := exportU8ToF64[overlay.Pix[oo+0]]
					pg := exportU8ToF64[overlay.Pix[oo+1]]
					pb := exportU8ToF64[overlay.Pix[oo+2]]
					pa := exportU8ToF64[pa8]
					a := float64(da16) * inv65535
					r := float64(uint16(dst64.Pix[do+0])<<8|uint16(dst64.Pix[do+1])) * inv65535
					g := float64(uint16(dst64.Pix[do+2])<<8|uint16(dst64.Pix[do+3])) * inv65535
					b := float64(uint16(dst64.Pix[do+4])<<8|uint16(dst64.Pix[do+5])) * inv65535
					weight := min(pa/a, 1.0)
					invW := 1.0 - weight
					nr := pr*weight + r*invW
					ng := pg*weight + g*invW
					nb := pb*weight + b*invW
					r16 := uint16(clamp01(nr)*65535.0 + 0.5)
					g16 := uint16(clamp01(ng)*65535.0 + 0.5)
					b16 := uint16(clamp01(nb)*65535.0 + 0.5)
					dst64.Pix[do+0], dst64.Pix[do+1] = uint8(r16>>8), uint8(r16)
					dst64.Pix[do+2], dst64.Pix[do+3] = uint8(g16>>8), uint8(g16)
					dst64.Pix[do+4], dst64.Pix[do+5] = uint8(b16>>8), uint8(b16)
					if updateBase {
						bo := bRow + lx*4
						base8.Pix[bo+0] = uint8(clamp01(nr)*255.0 + 0.5)
						base8.Pix[bo+1] = uint8(clamp01(ng)*255.0 + 0.5)
						base8.Pix[bo+2] = uint8(clamp01(nb)*255.0 + 0.5)
					}
				}
			}
		})
	}
	if len(vecRun) > 0 {
		flushVectors(vecRun, len(items))
	}
}

// applyHDRMosaicAnnotation computes mosaic filtering directly on scene-linear HDR float pixels
// inside the patch bounding box — preserving >1.0 HDR highlights without Reinhard SDR crushing or
// full-image 8-bit allocations.
func applyHDRMosaicAnnotation(linear *radiance.Image, crop CropRect, ann Annotation) {
	if linear == nil || ann.Kind != AnnotateMosaic {
		return
	}
	sw, sh := linear.W, linear.H
	cw, ch := crop.Width(), crop.Height()
	if sw <= 0 || sh <= 0 || cw <= 0 || ch <= 0 {
		return
	}
	wf, hf := float64(sw), float64(sh)
	baseScale := math.Min(wf/cw, hf/ch)
	mult := 2.2
	if ann.Width > 0 {
		mult = ann.Width * 250.0
	}
	cell := math.Max(baseScale*0.008*mult, 2.0)

	// Generate the exact anti-aliased shape + erase mask using an opaque white dummy patch
	// sized strictly to the annotation's bounding box (via RenderMosaicPatch on a minimal proxy?
	// No: compute mask bounds directly and reuse ApplyMosaicErasePaths on a small mask buffer!).
	toPX := func(nx, ny float64) (float64, float64) {
		return ((nx - crop.Left) / cw) * wf, ((ny - crop.Top) / ch) * hf
	}
	brushRadius := math.Max(baseScale*ann.Width*2.6, 4.0)
	var fx0, fy0, fx1, fy1 float64
	var brushPts [][2]float64
	if ann.MosaicShape == MosaicShapeBrush {
		if len(ann.Points) > 0 {
			brushPts = make([][2]float64, len(ann.Points))
			for i, pt := range ann.Points {
				px, py := toPX(pt[0], pt[1])
				brushPts[i] = [2]float64{px, py}
				if i == 0 {
					fx0, fx1, fy0, fy1 = px, px, py, py
				} else {
					fx0, fx1 = math.Min(fx0, px), math.Max(fx1, px)
					fy0, fy1 = math.Min(fy0, py), math.Max(fy1, py)
				}
			}
		} else {
			p0x, p0y := toPX(ann.X0, ann.Y0)
			p1x, p1y := toPX(ann.X1, ann.Y1)
			brushPts = [][2]float64{{p0x, p0y}, {p1x, p1y}}
			fx0, fx1 = math.Min(p0x, p1x), math.Max(p0x, p1x)
			fy0, fy1 = math.Min(p0y, p1y), math.Max(p0y, p1y)
		}
		pad := brushRadius + 2.0
		fx0, fy0, fx1, fy1 = fx0-pad, fy0-pad, fx1+pad, fy1+pad
	} else {
		p0x, p0y := toPX(ann.X0, ann.Y0)
		p1x, p1y := toPX(ann.X1, ann.Y1)
		fx0, fx1 = math.Min(p0x, p1x), math.Max(p0x, p1x)
		fy0, fy1 = math.Min(p0y, p1y), math.Max(p0y, p1y)
	}
	ix0, iy0 := max(int(math.Floor(fx0)), 0), max(int(math.Floor(fy0)), 0)
	ix1, iy1 := min(int(math.Ceil(fx1)), sw), min(int(math.Ceil(fy1)), sh)
	if ix1 <= ix0 || iy1 <= iy0 {
		return
	}
	bounds := image.Rect(ix0, iy0, ix1, iy1)
	bw, bh := bounds.Dx(), bounds.Dy()

	// Build local coverage mask [0..255] and apply any ErasePaths cleanly.
	var maskAlpha []uint8
	if ann.MosaicShape == MosaicShapeBrush {
		maskAlpha = rasterizeBrushMask(brushPts, brushRadius, bounds)
	} else {
		maskAlpha = make([]uint8, bw*bh)
		rw, rh := math.Max(fx1-fx0, 1.0), math.Max(fy1-fy0, 1.0)
		cx, cy := (fx0+fx1)*0.5, (fy0+fy1)*0.5
		halfW, halfH := rw*0.5, rh*0.5
		rectRad := math.Min(math.Min(rw, rh)*0.08, math.Max(baseScale*0.008, 4.0))
		ellRX, ellRY := math.Max(halfW, 0.5), math.Max(halfH, 0.5)
		ellMinR := math.Min(ellRX, ellRY)
		parallelExportRows(bw, bh, func(y0, y1 int) {
			for ly := y0; ly < y1; ly++ {
				py := float64(iy0+ly) + 0.5
				row := ly * bw
				for lx := 0; lx < bw; lx++ {
					px := float64(ix0+lx) + 0.5
					var m float64
					if ann.MosaicShape == MosaicShapeEllipse {
						d := math.Hypot((px-cx)/ellRX, (py-cy)/ellRY)
						m = clamp01((1.0-d)*ellMinR + 0.5)
					} else {
						qx := math.Abs(px-cx) - (halfW - rectRad)
						qy := math.Abs(py-cy) - (halfH - rectRad)
						sdf := math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - rectRad
						m = clamp01(0.5 - sdf)
					}
					if m > 1e-4 {
						maskAlpha[row+lx] = uint8(math.Round(m * 255.0))
					}
				}
			}
		})
	}
	if len(ann.ErasePaths) > 0 {
		maskImg := image.NewNRGBA(image.Rect(0, 0, bw, bh))
		for ly := 0; ly < bh; ly++ {
			mRow := ly * bw
			iRow := ly * maskImg.Stride
			for lx := 0; lx < bw; lx++ {
				if a8 := maskAlpha[mRow+lx]; a8 > 0 {
					o := iRow + lx*4
					maskImg.Pix[o+0], maskImg.Pix[o+1], maskImg.Pix[o+2], maskImg.Pix[o+3] = 255, 255, 255, a8
				}
			}
		}
		erased := ApplyMosaicErasePaths(maskImg, image.Rect(0, 0, sw, sh), bounds, crop, ann.ErasePaths)
		for ly := 0; ly < bh; ly++ {
			mRow := ly * bw
			iRow := ly * erased.Stride
			for lx := 0; lx < bw; lx++ {
				maskAlpha[mRow+lx] = erased.Pix[iRow+lx*4+3]
			}
		}
	}

	// Filter directly in scene-linear HDR float64 inside `bounds` (with halo for blur).
	filtered := make([][3]float64, bw*bh)
	switch ann.MosaicMode {
	case MosaicBlur:
		maxRad := max(int(math.Round(baseScale*0.35)), 64)
		rad := clampInt(int(math.Round(cell*0.85)), 2, maxRad)
		rPass := max(rad/2, 2)
		halo := rad * 2
		px0, py0 := max(ix0-halo, 0), max(iy0-halo, 0)
		px1, py1 := min(ix1+halo, sw), min(iy1+halo, sh)
		pw, ph := px1-px0, py1-py0
		bufA := make([]float64, pw*ph*4)
		bufB := make([]float64, pw*ph*4)
		for y := 0; y < ph; y++ {
			for x := 0; x < pw; x++ {
				r, g, b, a := linear.Straight((py0+y)*sw + (px0 + x))
				o := (y*pw + x) * 4
				bufA[o+0], bufA[o+1], bufA[o+2], bufA[o+3] = r*a, g*a, b*a, a
			}
		}
		boxH := func(in, out []float64, r int) {
			inv := 1.0 / float64(r*2+1)
			for y := 0; y < ph; y++ {
				row := y * pw * 4
				var sr, sg, sb, sa float64
				for k := -r; k <= r; k++ {
					o := row + clampInt(k, 0, pw-1)*4
					sr += in[o]
					sg += in[o+1]
					sb += in[o+2]
					sa += in[o+3]
				}
				for x := 0; x < pw; x++ {
					o := row + x*4
					out[o], out[o+1], out[o+2], out[o+3] = sr*inv, sg*inv, sb*inv, sa*inv
					ro := row + clampInt(x-r, 0, pw-1)*4
					ao := row + clampInt(x+r+1, 0, pw-1)*4
					sr += in[ao] - in[ro]
					sg += in[ao+1] - in[ro+1]
					sb += in[ao+2] - in[ro+2]
					sa += in[ao+3] - in[ro+3]
				}
			}
		}
		boxV := func(in, out []float64, r int) {
			inv := 1.0 / float64(r*2+1)
			st := pw * 4
			for x := 0; x < pw; x++ {
				col := x * 4
				var sr, sg, sb, sa float64
				for k := -r; k <= r; k++ {
					o := clampInt(k, 0, ph-1)*st + col
					sr += in[o]
					sg += in[o+1]
					sb += in[o+2]
					sa += in[o+3]
				}
				for y := 0; y < ph; y++ {
					o := y*st + col
					out[o], out[o+1], out[o+2], out[o+3] = sr*inv, sg*inv, sb*inv, sa*inv
					ro := clampInt(y-r, 0, ph-1)*st + col
					ao := clampInt(y+r+1, 0, ph-1)*st + col
					sr += in[ao] - in[ro]
					sg += in[ao+1] - in[ro+1]
					sb += in[ao+2] - in[ro+2]
					sa += in[ao+3] - in[ro+3]
				}
			}
		}
		for pass := 0; pass < 3; pass++ {
			boxH(bufA, bufB, rPass)
			boxV(bufB, bufA, rPass)
		}
		ox, oy := ix0-px0, iy0-py0
		for ly := 0; ly < bh; ly++ {
			for lx := 0; lx < bw; lx++ {
				o := ((oy+ly)*pw + (ox + lx)) * 4
				if a := bufA[o+3]; a > 1e-6 {
					filtered[ly*bw+lx] = [3]float64{bufA[o] / a, bufA[o+1] / a, bufA[o+2] / a}
				}
			}
		}
	case MosaicCrystal:
		hexW := math.Max(cell*1.15, 3.0)
		hexH := hexW * 0.8660254037844386
		cols := int(math.Ceil(float64(bw)/hexW)) + 4
		rows := int(math.Ceil(float64(bh)/hexH)) + 4
		type hexAccum struct {
			r, g, b, a float64
			cnt        int64
		}
		grid := make([]hexAccum, rows*cols)
		assign := make([]int32, bw*bh)
		facet := make([]float32, bw*bh)
		for ly := 0; ly < bh; ly++ {
			fy := float64(ly) + 0.5
			baseR := int(math.Floor(fy / hexH))
			for lx := 0; lx < bw; lx++ {
				fx := float64(lx) + 0.5
				bestD2 := math.MaxFloat64
				bestIdx := 0
				var bestDX, bestDY float64
				for dr := -1; dr <= 1; dr++ {
					rr := baseR + dr
					cy := (float64(rr) + 0.5) * hexH
					shift := 0.0
					if rr&1 != 0 {
						shift = hexW * 0.5
					}
					baseC := int(math.Floor((fx - shift) / hexW))
					for dc := -1; dc <= 1; dc++ {
						cc := baseC + dc
						cx := (float64(cc)+0.5)*hexW + shift
						dx := fx - cx
						dy := fy - cy
						d2 := dx*dx + dy*dy
						if d2 < bestD2 {
							bestD2 = d2
							gr := clampInt(rr+1, 0, rows-1)
							gc := clampInt(cc+1, 0, cols-1)
							bestIdx = gr*cols + gc
							bestDX, bestDY = dx, dy
						}
					}
				}
				pixIdx := ly*bw + lx
				assign[pixIdx] = int32(bestIdx)
				facet[pixIdx] = float32(clampF((bestDX+bestDY)/(hexW*0.75), -1.0, 1.0) * 0.055)
				r, g, b, a := linear.Straight((iy0+ly)*sw + (ix0 + lx))
				acc := &grid[bestIdx]
				acc.r += r * a
				acc.g += g * a
				acc.b += b * a
				acc.a += a
				acc.cnt++
			}
		}
		for ly := 0; ly < bh; ly++ {
			for lx := 0; lx < bw; lx++ {
				pixIdx := ly*bw + lx
				acc := grid[assign[pixIdx]]
				if acc.cnt == 0 || acc.a <= 1e-6 {
					continue
				}
				f := 1.0 + float64(facet[pixIdx])
				invA := f / acc.a
				filtered[pixIdx] = [3]float64{acc.r * invA, acc.g * invA, acc.b * invA}
			}
		}
	default: // Pixelate -> scene-linear block averaging
		block := max(int(math.Round(cell)), 3)
		for by := 0; by < bh; by += block {
			ye := min(by+block, bh)
			for bx := 0; bx < bw; bx += block {
				xe := min(bx+block, bw)
				var sr, sg, sb, sa float64
				for ly := by; ly < ye; ly++ {
					for lx := bx; lx < xe; lx++ {
						r, g, b, a := linear.Straight((iy0+ly)*sw + (ix0 + lx))
						sr += r * a
						sg += g * a
						sb += b * a
						sa += a
					}
				}
				var avg [3]float64
				if sa > 1e-6 {
					avg = [3]float64{sr / sa, sg / sa, sb / sa}
				}
				for ly := by; ly < ye; ly++ {
					for lx := bx; lx < xe; lx++ {
						filtered[ly*bw+lx] = avg
					}
				}
			}
		}
	}

	parallelExportRows(bw, bh, func(y0, y1 int) {
		for ly := y0; ly < y1; ly++ {
			mRow := ly * bw
			for lx := 0; lx < bw; lx++ {
				ma := maskAlpha[mRow+lx]
				if ma == 0 {
					continue
				}
				w := exportU8ToF64[ma]
				idx := (iy0+ly)*sw + (ix0 + lx)
				r, g, b, a := linear.Straight(idx)
				if a <= 0 {
					continue
				}
				f := filtered[mRow+lx]
				invW := 1.0 - w
				linear.Set(idx, f[0]*w+r*invW, f[1]*w+g*invW, f[2]*w+b*invW, a)
			}
		}
	})
}
