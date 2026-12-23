package decoder

import (
	"image"
	"image/color"
	"math"

	"aicsiy/internal/radiance"
)

// PreviewMaxSide is the longest side of Asset.Preview, the antialiased overview used by the corner
// zoom minimap (132×96 DIPs: crisp up to 3× displays; MyGo mipmaps it down on lower densities).
const PreviewMaxSide = 512

// MakePreview creates a high-quality antialiased <= maxSide NRGBA overview of src. Each output pixel
// averages a k×k grid (k <= 4) of premultiplied samples spread evenly across its source footprint, so
// downscaled detail blends smoothly instead of aliasing like nearest-neighbor point sampling.
// Fast paths read *image.YCbCr, *image.NRGBA, *image.RGBA and *image.Gray directly.
func MakePreview(src image.Image, maxSide int) *image.NRGBA {
	if src == nil || maxSide <= 0 {
		return nil
	}
	src = unwrapPicsetImage(src)
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return nil
	}
	dw, dh := sw, sh
	if sw > maxSide || sh > maxSide {
		if sw >= sh {
			dw = maxSide
			dh = max(int(math.Round(float64(sh)*float64(maxSide)/float64(sw))), 1)
		} else {
			dh = maxSide
			dw = max(int(math.Round(float64(sw)*float64(maxSide)/float64(sh))), 1)
		}
	}
	ratio := math.Max(float64(sw)/float64(dw), float64(sh)/float64(dh))
	k := int(math.Ceil(ratio))
	if k < 1 {
		k = 1
	}
	if k > 4 {
		k = 4
	}
	fx := float64(sw) / float64(dw)
	fy := float64(sh) / float64(dh)
	inv := 1.0 / float64(k*k)

	// Precompute the source columns sampled for every output column.
	cols := make([]int, dw*k)
	for ox := 0; ox < dw; ox++ {
		for i := 0; i < k; i++ {
			x := int((float64(ox) + (float64(i)+0.5)/float64(k)) * fx)
			cols[ox*k+i] = b.Min.X + min(x, sw-1)
		}
	}

	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))

	// Ultra-fast parallel integer direct slice path for premultiplied *image.RGBA (zero closures, zero float divides per pixel).
	if rgba, ok := src.(*image.RGBA); ok {
		nSamples := uint32(k * k)
		opaqueTarget := 255 * nSamples
		for i, sx := range cols {
			cols[i] = (sx - rgba.Rect.Min.X) * 4
		}
		processRows := func(y0, y1 int) {
			var rows [4]int
			pix := rgba.Pix
			for oy := y0; oy < y1; oy++ {
				for j := 0; j < k; j++ {
					y := int((float64(oy) + (float64(j)+0.5)/float64(k)) * fy)
					rows[j] = (b.Min.Y + min(y, sh-1) - rgba.Rect.Min.Y) * rgba.Stride
				}
				dRow := dst.Pix[oy*dst.Stride : oy*dst.Stride+dw*4]
				for ox := 0; ox < dw; ox++ {
					var sr, sg, sb, sa uint32
					cSlice := cols[ox*k : ox*k+k]
					for j := 0; j < k; j++ {
						rBase := rows[j]
						for _, coff := range cSlice {
							off := rBase + coff
							sr += uint32(pix[off+0])
							sg += uint32(pix[off+1])
							sb += uint32(pix[off+2])
							sa += uint32(pix[off+3])
						}
					}
					o := ox * 4
					if sa == 0 {
						dRow[o+0], dRow[o+1], dRow[o+2], dRow[o+3] = 0, 0, 0, 0
						continue
					}
					if sa == opaqueTarget {
						dRow[o+0] = uint8((sr + nSamples/2) / nSamples)
						dRow[o+1] = uint8((sg + nSamples/2) / nSamples)
						dRow[o+2] = uint8((sb + nSamples/2) / nSamples)
						dRow[o+3] = 255
						continue
					}
					dRow[o+0] = uint8(min((sr*255+sa/2)/sa, 255))
					dRow[o+1] = uint8(min((sg*255+sa/2)/sa, 255))
					dRow[o+2] = uint8(min((sb*255+sa/2)/sa, 255))
					dRow[o+3] = uint8((sa + nSamples/2) / nSamples)
				}
			}
		}
		if dw*dh >= 32768 {
			runRowsRange(dh, processRows)
		} else {
			processRows(0, dh)
		}
		return dst
	}

	if nrgba, ok := src.(*image.NRGBA); ok {
		for i, sx := range cols {
			cols[i] = (sx - b.Min.X) * 4
		}
		preview := nrgbaPreview{src: nrgba, dst: dst, colOffs: cols, k: k, fy: fy}
		if dw*dh >= 32768 {
			runRowsRange(dh, preview.rows)
		} else {
			preview.rows(0, dh)
		}
		return dst
	}

	if rad, ok := src.(*radiance.Image); ok {
		colXs := make([]int, dw*k)
		for i, sx := range cols {
			colXs[i] = sx - b.Min.X
		}
		hasA := rad.A != nil
		processRad := func(y0, y1 int) {
			var rows [4]int
			for oy := y0; oy < y1; oy++ {
				for j := 0; j < k; j++ {
					y := int((float64(oy) + (float64(j)+0.5)/float64(k)) * fy)
					rows[j] = min(y, sh-1) * rad.W
				}
				dRow := dst.Pix[oy*dst.Stride : oy*dst.Stride+dw*4]
				for ox := 0; ox < dw; ox++ {
					var sr, sg, sb, sa float32
					cSlice := colXs[ox*k : ox*k+k]
					if !hasA {
						for j := 0; j < k; j++ {
							rBase := rows[j]
							for _, sx := range cSlice {
								idx := rBase + sx
								if rv := rad.R[idx]; rv > 0 {
									sr += min(rv, 1e15)
								}
								if gv := rad.G[idx]; gv > 0 {
									sg += min(gv, 1e15)
								}
								if bv := rad.B[idx]; bv > 0 {
									sb += min(bv, 1e15)
								}
							}
						}
						scale := float32(inv)
						r, g, bl := sr*scale, sg*scale, sb*scale
						rk := float32(1) / (1 + 0.2126*r + 0.7152*g + 0.0722*bl)
						o := ox * 4
						dRow[o+0] = radiance.LinearToSRGBByte(r * rk)
						dRow[o+1] = radiance.LinearToSRGBByte(g * rk)
						dRow[o+2] = radiance.LinearToSRGBByte(bl * rk)
						dRow[o+3] = 255
						continue
					}
					for j := 0; j < k; j++ {
						rBase := rows[j]
						for _, sx := range cSlice {
							idx := rBase + sx
							a := rad.A[idx]
							if !(a > 0) {
								continue
							}
							if a > 1 {
								a = 1
							}
							if rv := rad.R[idx]; rv > 0 {
								sr += min(rv, 1e15)
							}
							if gv := rad.G[idx]; gv > 0 {
								sg += min(gv, 1e15)
							}
							if bv := rad.B[idx]; bv > 0 {
								sb += min(bv, 1e15)
							}
							sa += a
						}
					}
					o := ox * 4
					if !(sa > 0) {
						clear(dRow[o : o+4])
						continue
					}
					invA := float32(1) / sa
					r, g, bl := sr*invA, sg*invA, sb*invA
					rk := float32(1) / (1 + 0.2126*r + 0.7152*g + 0.0722*bl)
					dRow[o+0] = radiance.LinearToSRGBByte(r * rk)
					dRow[o+1] = radiance.LinearToSRGBByte(g * rk)
					dRow[o+2] = radiance.LinearToSRGBByte(bl * rk)
					af := sa * float32(inv)
					if af >= 0.9999 {
						dRow[o+3] = 255
					} else {
						dRow[o+3] = uint8(af*255 + 0.5)
					}
				}
			}
		}
		if dw*dh >= 32768 {
			runRowsRange(dh, processRad)
		} else {
			processRad(0, dh)
		}
		return dst
	}

	if nrgba64, ok := src.(*image.NRGBA64); ok {
		for i, sx := range cols {
			cols[i] = (sx - nrgba64.Rect.Min.X) * 8
		}
		nSamples := uint64(k * k)
		process := func(y0, y1 int) {
			var rows [4]int
			pix := nrgba64.Pix
			for oy := y0; oy < y1; oy++ {
				for j := 0; j < k; j++ {
					y := int((float64(oy) + (float64(j)+0.5)/float64(k)) * fy)
					rows[j] = (b.Min.Y + min(y, sh-1) - nrgba64.Rect.Min.Y) * nrgba64.Stride
				}
				dRow := dst.Pix[oy*dst.Stride : oy*dst.Stride+dw*4]
				for ox := 0; ox < dw; ox++ {
					var sr, sg, sb, sa uint64
					cSlice := cols[ox*k : ox*k+k]
					for j := 0; j < k; j++ {
						rBase := rows[j]
						for _, coff := range cSlice {
							off := rBase + coff
							a := uint64(pix[off+6])<<8 | uint64(pix[off+7])
							if a == 0 {
								continue
							}
							r := uint64(pix[off+0])<<8 | uint64(pix[off+1])
							g := uint64(pix[off+2])<<8 | uint64(pix[off+3])
							bl := uint64(pix[off+4])<<8 | uint64(pix[off+5])
							sr += r * a
							sg += g * a
							sb += bl * a
							sa += a
						}
					}
					o := ox * 4
					if sa == 0 {
						clear(dRow[o : o+4])
						continue
					}
					dRow[o+0] = uint8(min((sr+sa*128)/(sa*257), 255))
					dRow[o+1] = uint8(min((sg+sa*128)/(sa*257), 255))
					dRow[o+2] = uint8(min((sb+sa*128)/(sa*257), 255))
					dRow[o+3] = uint8(min((sa+nSamples*128)/(nSamples*257), 255))
				}
			}
		}
		if dw*dh >= 32768 {
			runRowsRange(dh, process)
		} else {
			process(0, dh)
		}
		return dst
	}

	if rgba64, ok := src.(*image.RGBA64); ok {
		for i, sx := range cols {
			cols[i] = (sx - rgba64.Rect.Min.X) * 8
		}
		nSamples := uint64(k * k)
		process := func(y0, y1 int) {
			var rows [4]int
			pix := rgba64.Pix
			for oy := y0; oy < y1; oy++ {
				for j := 0; j < k; j++ {
					y := int((float64(oy) + (float64(j)+0.5)/float64(k)) * fy)
					rows[j] = (b.Min.Y + min(y, sh-1) - rgba64.Rect.Min.Y) * rgba64.Stride
				}
				dRow := dst.Pix[oy*dst.Stride : oy*dst.Stride+dw*4]
				for ox := 0; ox < dw; ox++ {
					var sr, sg, sb, sa uint64
					cSlice := cols[ox*k : ox*k+k]
					for j := 0; j < k; j++ {
						rBase := rows[j]
						for _, coff := range cSlice {
							off := rBase + coff
							sr += uint64(pix[off+0])<<8 | uint64(pix[off+1])
							sg += uint64(pix[off+2])<<8 | uint64(pix[off+3])
							sb += uint64(pix[off+4])<<8 | uint64(pix[off+5])
							sa += uint64(pix[off+6])<<8 | uint64(pix[off+7])
						}
					}
					o := ox * 4
					if sa == 0 {
						clear(dRow[o : o+4])
						continue
					}
					dRow[o+0] = uint8(min((sr*255+sa/2)/sa, 255))
					dRow[o+1] = uint8(min((sg*255+sa/2)/sa, 255))
					dRow[o+2] = uint8(min((sb*255+sa/2)/sa, 255))
					dRow[o+3] = uint8(min((sa+nSamples*128)/(nSamples*257), 255))
				}
			}
		}
		if dw*dh >= 32768 {
			runRowsRange(dh, process)
		} else {
			process(0, dh)
		}
		return dst
	}

	if gray16, ok := src.(*image.Gray16); ok {
		for i, sx := range cols {
			cols[i] = (sx - gray16.Rect.Min.X) * 2
		}
		nSamples := uint64(k * k)
		process := func(y0, y1 int) {
			var rows [4]int
			pix := gray16.Pix
			for oy := y0; oy < y1; oy++ {
				for j := 0; j < k; j++ {
					y := int((float64(oy) + (float64(j)+0.5)/float64(k)) * fy)
					rows[j] = (b.Min.Y + min(y, sh-1) - gray16.Rect.Min.Y) * gray16.Stride
				}
				dRow := dst.Pix[oy*dst.Stride : oy*dst.Stride+dw*4]
				for ox := 0; ox < dw; ox++ {
					var sv uint64
					cSlice := cols[ox*k : ox*k+k]
					for j := 0; j < k; j++ {
						rBase := rows[j]
						for _, coff := range cSlice {
							off := rBase + coff
							sv += uint64(pix[off])<<8 | uint64(pix[off+1])
						}
					}
					v := uint8(min((sv+nSamples*128)/(nSamples*257), 255))
					o := ox * 4
					dRow[o+0], dRow[o+1], dRow[o+2], dRow[o+3] = v, v, v, 255
				}
			}
		}
		if dw*dh >= 32768 {
			runRowsRange(dh, process)
		} else {
			process(0, dh)
		}
		return dst
	}

	if pal, ok := src.(*image.Paletted); ok {
		var lut [256][4]uint32
		for i, c := range pal.Palette {
			if i >= 256 {
				break
			}
			rc := color.RGBAModel.Convert(c).(color.RGBA)
			lut[i] = [4]uint32{uint32(rc.R), uint32(rc.G), uint32(rc.B), uint32(rc.A)}
		}
		for i, sx := range cols {
			cols[i] = sx - pal.Rect.Min.X
		}
		nSamples := uint32(k * k)
		process := func(y0, y1 int) {
			var rows [4]int
			pix := pal.Pix
			for oy := y0; oy < y1; oy++ {
				for j := 0; j < k; j++ {
					y := int((float64(oy) + (float64(j)+0.5)/float64(k)) * fy)
					rows[j] = (b.Min.Y + min(y, sh-1) - pal.Rect.Min.Y) * pal.Stride
				}
				dRow := dst.Pix[oy*dst.Stride : oy*dst.Stride+dw*4]
				for ox := 0; ox < dw; ox++ {
					var sr, sg, sb, sa uint32
					cSlice := cols[ox*k : ox*k+k]
					for j := 0; j < k; j++ {
						rBase := rows[j]
						for _, coff := range cSlice {
							px := lut[pix[rBase+coff]]
							sr += px[0]
							sg += px[1]
							sb += px[2]
							sa += px[3]
						}
					}
					o := ox * 4
					if sa == 0 {
						clear(dRow[o : o+4])
						continue
					}
					dRow[o+0] = uint8(min((sr*255+sa/2)/sa, 255))
					dRow[o+1] = uint8(min((sg*255+sa/2)/sa, 255))
					dRow[o+2] = uint8(min((sb*255+sa/2)/sa, 255))
					dRow[o+3] = uint8((sa + nSamples/2) / nSamples)
				}
			}
		}
		if dw*dh >= 32768 {
			runRowsRange(dh, process)
		} else {
			process(0, dh)
		}
		return dst
	}

	sample := previewSampler(src)
	processRows := func(y0, y1 int) {
		var rows [4]int
		for oy := y0; oy < y1; oy++ {
			for j := 0; j < k; j++ {
				y := int((float64(oy) + (float64(j)+0.5)/float64(k)) * fy)
				rows[j] = b.Min.Y + min(y, sh-1)
			}
			dRow := dst.Pix[oy*dst.Stride:]
			for ox := 0; ox < dw; ox++ {
				var r, g, bl, a float64
				for _, sy := range rows[:k] {
					for _, sx := range cols[ox*k : ox*k+k] {
						pr, pg, pb, pa := sample(sx, sy)
						r += pr
						g += pg
						bl += pb
						a += pa
					}
				}
				a *= inv
				o := ox * 4
				if a <= 0 {
					dRow[o+0], dRow[o+1], dRow[o+2], dRow[o+3] = 0, 0, 0, 0
					continue
				}
				// Un-premultiply the averaged color back to straight NRGBA.
				s := inv / a
				dRow[o+0] = to8(r * s)
				dRow[o+1] = to8(g * s)
				dRow[o+2] = to8(bl * s)
				dRow[o+3] = to8(a)
			}
		}
	}
	// Library pixel buffers support concurrent reads. Keep arbitrary Image.At implementations serial.
	switch src.(type) {
	case *image.YCbCr, *image.NYCbCrA, *image.Gray, *image.CMYK:
		if dw*dh >= 32768 {
			runRowsRange(dh, processRows)
			return dst
		}
	}
	processRows(0, dh)
	return dst
}

type nrgbaPreview struct {
	src, dst *image.NRGBA
	colOffs  []int
	k        int
	fy       float64
}

func (p nrgbaPreview) rows(y0, y1 int) {
	var rows [4]int
	k := p.k
	nSamples := uint32(k * k)
	w, h := p.dst.Rect.Dx(), p.src.Rect.Dy()
	pix := p.src.Pix
	for oy := y0; oy < y1; oy++ {
		for j := 0; j < k; j++ {
			y := int((float64(oy) + (float64(j)+0.5)/float64(k)) * p.fy)
			rows[j] = min(y, h-1) * p.src.Stride
		}
		dst := p.dst.Pix[oy*p.dst.Stride : oy*p.dst.Stride+w*4]
		for ox := 0; ox < w; ox++ {
			var sr, sg, sb, sa uint32
			cols := p.colOffs[ox*k : ox*k+k]
			for _, row := range rows[:k] {
				for _, col := range cols {
					off := row + col
					px := pix[off : off+4]
					a := uint32(px[3])
					sr += uint32(px[0]) * a
					sg += uint32(px[1]) * a
					sb += uint32(px[2]) * a
					sa += a
				}
			}
			out := dst[ox*4 : ox*4+4]
			if sa == 0 {
				clear(out)
				continue
			}
			out[0] = uint8(min((sr+sa/2)/sa, 255))
			out[1] = uint8(min((sg+sa/2)/sa, 255))
			out[2] = uint8(min((sb+sa/2)/sa, 255))
			out[3] = uint8((sa + nSamples/2) / nSamples)
		}
	}
}

func to8(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 255
	}
	return uint8(v*255 + 0.5)
}

// previewSampler returns a premultiplied [0..1] RGBA reader for src, with fast paths for the pixel
// layouts decoders produce most.
// makeYCbCrPreview downsamples *image.YCbCr or *image.NYCbCrA into an <=maxSide *image.NRGBA
// applying exact ITU-R BT.601 (5/6), BT.709 (1/2), or BT.2020 (9) matrix and limited/full range.
func makeYCbCrPreview(src image.Image, matrixCode uint16, fullRange bool, maxSide int) *image.NRGBA {
	if src == nil || maxSide <= 0 {
		return nil
	}
	var (
		yc  *image.YCbCr
		nya *image.NYCbCrA
	)
	switch s := src.(type) {
	case *image.YCbCr:
		yc = s
	case *image.NYCbCrA:
		nya = s
		yc = &s.YCbCr
	default:
		return MakePreview(src, maxSide)
	}
	b := yc.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return nil
	}
	dw, dh := sw, sh
	if sw > maxSide || sh > maxSide {
		if sw >= sh {
			dw = maxSide
			dh = max(int(math.Round(float64(sh)*float64(maxSide)/float64(sw))), 1)
		} else {
			dh = maxSide
			dw = max(int(math.Round(float64(sw)*float64(maxSide)/float64(sh))), 1)
		}
	}
	ratio := math.Max(float64(sw)/float64(dw), float64(sh)/float64(dh))
	k := min(max(int(math.Ceil(ratio)), 1), 4)
	fx, fy := float64(sw)/float64(dw), float64(sh)/float64(dh)
	cols := make([]int, dw*k)
	for ox := 0; ox < dw; ox++ {
		for i := 0; i < k; i++ {
			x := int((float64(ox) + (float64(i)+0.5)/float64(k)) * fx)
			cols[ox*k+i] = b.Min.X + min(x, sw-1)
		}
	}

	// Matrix coefficients (Kr, Kb) per ISO/IEC 23091-2 / ITU-T H.273.
	var kr, kb float32
	switch matrixCode {
	case 1, 2: // BT.709 (default when unspecified)
		kr, kb = 0.2126, 0.0722
	case 9: // BT.2020 non-constant luminance
		kr, kb = 0.2627, 0.0593
	default: // 5, 6: BT.601
		kr, kb = 0.299, 0.114
	}
	kg := 1 - kr - kb
	var yOff, yScale, cScale float32
	if fullRange {
		yOff, yScale, cScale = 0, 1, 1
	} else {
		yOff, yScale, cScale = 16, 255.0/219.0, 255.0/224.0
	}
	crToR := (2 - 2*kr) * cScale
	cbToG := -(2 * kb * (1 - kb) / kg) * cScale
	crToG := -(2 * kr * (1 - kr) / kg) * cScale
	cbToB := (2 - 2*kb) * cScale

	toRGB := func(yv, cbv, crv uint8) (float32, float32, float32) {
		y := (float32(yv) - yOff) * yScale
		cb := float32(cbv) - 128
		cr := float32(crv) - 128
		r := y + crToR*cr
		g := y + cbToG*cb + crToG*cr
		bl := y + cbToB*cb
		if r < 0 {
			r = 0
		} else if r > 255 {
			r = 255
		}
		if g < 0 {
			g = 0
		} else if g > 255 {
			g = 255
		}
		if bl < 0 {
			bl = 0
		} else if bl > 255 {
			bl = 255
		}
		return r, g, bl
	}

	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	invN := float32(1.0 / float64(k*k))
	hasA := nya != nil
	process := func(y0, y1 int) {
		var rows [4]int
		for oy := y0; oy < y1; oy++ {
			for j := 0; j < k; j++ {
				y := int((float64(oy) + (float64(j)+0.5)/float64(k)) * fy)
				rows[j] = b.Min.Y + min(y, sh-1)
			}
			dRow := dst.Pix[oy*dst.Stride : oy*dst.Stride+dw*4]
			for ox := 0; ox < dw; ox++ {
				cSlice := cols[ox*k : ox*k+k]
				var sr, sg, sb, sa float32
				for j := 0; j < k; j++ {
					py := rows[j]
					yRow := (py - yc.Rect.Min.Y) * yc.YStride
					var aRow int
					if hasA {
						aRow = (py - nya.Rect.Min.Y) * nya.AStride
					}
					for _, px := range cSlice {
						yi := yRow + (px - yc.Rect.Min.X)
						ci := yc.COffset(px, py)
						r, g, bl := toRGB(yc.Y[yi], yc.Cb[ci], yc.Cr[ci])
						if !hasA {
							sr += r
							sg += g
							sb += bl
						} else {
							a := float32(nya.A[aRow+(px-nya.Rect.Min.X)]) * (1.0 / 255.0)
							sr += r * a
							sg += g * a
							sb += bl * a
							sa += a
						}
					}
				}
				o := ox * 4
				if !hasA {
					dRow[o+0] = uint8(sr*invN + 0.5)
					dRow[o+1] = uint8(sg*invN + 0.5)
					dRow[o+2] = uint8(sb*invN + 0.5)
					dRow[o+3] = 255
				} else if sa <= 0 {
					clear(dRow[o : o+4])
				} else {
					invA := 1 / sa
					dRow[o+0] = uint8(min(sr*invA+0.5, 255))
					dRow[o+1] = uint8(min(sg*invA+0.5, 255))
					dRow[o+2] = uint8(min(sb*invA+0.5, 255))
					dRow[o+3] = uint8(min(sa*invN*255+0.5, 255))
				}
			}
		}
	}
	if dw*dh >= 32768 {
		runRowsRange(dh, process)
	} else {
		process(0, dh)
	}
	return dst
}

func previewSampler(src image.Image) func(x, y int) (r, g, b, a float64) {
	const n8 = 1.0 / 255.0
	switch m := src.(type) {
	case *image.YCbCr:
		return func(x, y int) (float64, float64, float64, float64) {
			yi := m.YOffset(x, y)
			ci := m.COffset(x, y)
			rr, gg, bb := fastYCbCrToRGB(m.Y[yi], m.Cb[ci], m.Cr[ci])
			return float64(rr) * n8, float64(gg) * n8, float64(bb) * n8, 1
		}
	case *image.NYCbCrA:
		return func(x, y int) (float64, float64, float64, float64) {
			a := m.A[m.AOffset(x, y)]
			if a == 0 {
				return 0, 0, 0, 0
			}
			yi := m.YOffset(x, y)
			ci := m.COffset(x, y)
			rr, gg, bb := fastYCbCrToRGB(m.Y[yi], m.Cb[ci], m.Cr[ci])
			af := float64(a) * n8
			return float64(rr) * n8 * af, float64(gg) * n8 * af, float64(bb) * n8 * af, af
		}
	case *image.CMYK:
		return func(x, y int) (float64, float64, float64, float64) {
			p := m.Pix[m.PixOffset(x, y):]
			rr, gg, bb := fastCMYKToRGB(p[0], p[1], p[2], p[3])
			return float64(rr) * n8, float64(gg) * n8, float64(bb) * n8, 1
		}
	case *image.RGBA:
		return func(x, y int) (float64, float64, float64, float64) {
			p := m.Pix[m.PixOffset(x, y):]
			return float64(p[0]) * n8, float64(p[1]) * n8, float64(p[2]) * n8, float64(p[3]) * n8
		}
	case *image.Gray:
		return func(x, y int) (float64, float64, float64, float64) {
			v := float64(m.Pix[m.PixOffset(x, y)]) * n8
			return v, v, v, 1
		}
	default:
		const n16 = 1.0 / 65535.0
		return func(x, y int) (float64, float64, float64, float64) {
			r, g, b, a := src.At(x, y).RGBA() // premultiplied 16-bit
			return float64(r) * n16, float64(g) * n16, float64(b) * n16, float64(a) * n16
		}
	}
}
