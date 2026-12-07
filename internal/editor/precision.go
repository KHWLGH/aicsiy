package editor

import (
	"image"
	"image/color"
	"image/draw"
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

func applyOutputAnnotations(dst image.Image, crop CropRect, items []Annotation) {
	if out, ok := dst.(*image.NRGBA); ok {
		RasterizeAnnotations(out, crop, items)
		return
	}
	linear, wide := dst.(*radiance.Image)
	var base8 *image.NRGBA
	for _, item := range items {
		if item.Kind == AnnotateMosaic && wide {
			applyHDRMosaicAnnotation(linear, crop, item)
			continue
		}
		var overlay *image.NRGBA
		rect := dst.Bounds()
		mosaic := item.Kind == AnnotateMosaic
		if mosaic {
			if base8 == nil {
				base8 = toNRGBA(dst)
			}
			overlay, rect = RenderMosaicPatch(base8, crop, item)
		} else {
			overlay = image.NewNRGBA(rect)
			RasterizeAnnotations(overlay, crop, []Annotation{item})
		}
		if overlay == nil {
			continue
		}
		if !wide && !mosaic {
			draw.Draw(dst.(*image.NRGBA64), rect, overlay, overlay.Bounds().Min, draw.Over)
			if base8 != nil {
				draw.Draw(base8, rect, overlay, overlay.Bounds().Min, draw.Over)
			}
			continue
		}
		for y := rect.Min.Y; y < rect.Max.Y; y++ {
			for x := rect.Min.X; x < rect.Max.X; x++ {
				p := overlay.NRGBAAt(x-rect.Min.X, y-rect.Min.Y)
				if p.A == 0 {
					continue
				}
				pr, pg, pb, pa := float64(p.R)/255, float64(p.G)/255, float64(p.B)/255, float64(p.A)/255
				var r, g, b, a float64
				i := y*dst.Bounds().Dx() + x
				if wide {
					r, g, b, a = linear.Straight(i)
					pr, pg, pb = radiance.Linear(pr), radiance.Linear(pg), radiance.Linear(pb)
				} else {
					c := dst.(*image.NRGBA64).NRGBA64At(x, y)
					r, g, b, a = float64(c.R)/65535, float64(c.G)/65535, float64(c.B)/65535, float64(c.A)/65535
				}
				weight := pa
				alpha := pa + a*(1-pa)
				if mosaic {
					if a == 0 {
						continue
					}
					weight = min(pa/a, 1)
					alpha = a
				} else {
					weight = pa / alpha
				}
				r, g, b = pr*weight+r*(1-weight), pg*weight+g*(1-weight), pb*weight+b*(1-weight)
				if wide {
					linear.Set(i, r, g, b, alpha)
				} else {
					dst.(*image.NRGBA64).SetNRGBA64(x, y, color.NRGBA64{R: uint16(r*65535 + .5), G: uint16(g*65535 + .5), B: uint16(b*65535 + .5), A: uint16(alpha*65535 + .5)})
					if base8 != nil {
						base8.SetNRGBA(x, y, color.NRGBA{R: uint8(clamp01(r)*255 + .5), G: uint8(clamp01(g)*255 + .5), B: uint8(clamp01(b)*255 + .5), A: uint8(clamp01(alpha)*255 + .5)})
					}
				}
			}
		}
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

	// Build local mask buffer (R=G=B=255, A=shape mask) and apply any ErasePaths cleanly.
	maskImg := image.NewNRGBA(image.Rect(0, 0, bw, bh))
	rw, rh := math.Max(fx1-fx0, 1.0), math.Max(fy1-fy0, 1.0)
	cx, cy := (fx0+fx1)*0.5, (fy0+fy1)*0.5
	halfW, halfH := rw*0.5, rh*0.5
	rectRad := math.Min(math.Min(rw, rh)*0.08, math.Max(baseScale*0.008, 4.0))
	ellRX, ellRY := math.Max(halfW, 0.5), math.Max(halfH, 0.5)
	ellMinR := math.Min(ellRX, ellRY)
	for ly := 0; ly < bh; ly++ {
		py := float64(iy0+ly) + 0.5
		row := ly * maskImg.Stride
		for lx := 0; lx < bw; lx++ {
			px := float64(ix0+lx) + 0.5
			var m float64
			switch ann.MosaicShape {
			case MosaicShapeEllipse:
				d := math.Hypot((px-cx)/ellRX, (py-cy)/ellRY)
				m = clamp01((1.0-d)*ellMinR + 0.5)
			case MosaicShapeBrush:
				minD := math.MaxFloat64
				if len(brushPts) == 1 {
					minD = math.Hypot(px-brushPts[0][0], py-brushPts[0][1])
				} else {
					for i := 1; i < len(brushPts); i++ {
						if d := segDistF64(px, py, brushPts[i-1][0], brushPts[i-1][1], brushPts[i][0], brushPts[i][1]); d < minD {
							minD = d
						}
					}
				}
				m = clamp01(brushRadius + 0.5 - minD)
			default:
				qx := math.Abs(px-cx) - (halfW - rectRad)
				qy := math.Abs(py-cy) - (halfH - rectRad)
				sdf := math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - rectRad
				m = clamp01(0.5 - sdf)
			}
			a8 := uint8(math.Round(m * 255.0))
			if a8 > 0 {
				o := row + lx*4
				maskImg.Pix[o+0], maskImg.Pix[o+1], maskImg.Pix[o+2], maskImg.Pix[o+3] = 255, 255, 255, a8
			}
		}
	}
	if len(ann.ErasePaths) > 0 {
		maskImg = ApplyMosaicErasePaths(maskImg, image.Rect(0, 0, sw, sh), bounds, crop, ann.ErasePaths)
	}

	// Filter directly in scene-linear HDR float32 inside `bounds` (with halo for blur).
	filtered := make([][3]float64, bw*bh)
	switch ann.MosaicMode {
	case MosaicBlur:
		maxRad := max(int(math.Round(baseScale*0.35)), 64)
		rad := clampInt(int(math.Round(cell*0.85)), 2, maxRad)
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
		boxH := func(in, out []float64) {
			inv := 1.0 / float64(rad*2+1)
			for y := 0; y < ph; y++ {
				row := y * pw * 4
				var sr, sg, sb, sa float64
				for k := -rad; k <= rad; k++ {
					o := row + clampInt(k, 0, pw-1)*4
					sr += in[o]
					sg += in[o+1]
					sb += in[o+2]
					sa += in[o+3]
				}
				for x := 0; x < pw; x++ {
					o := row + x*4
					out[o], out[o+1], out[o+2], out[o+3] = sr*inv, sg*inv, sb*inv, sa*inv
					ro := row + clampInt(x-rad, 0, pw-1)*4
					ao := row + clampInt(x+rad+1, 0, pw-1)*4
					sr += in[ao] - in[ro]
					sg += in[ao+1] - in[ro+1]
					sb += in[ao+2] - in[ro+2]
					sa += in[ao+3] - in[ro+3]
				}
			}
		}
		boxV := func(in, out []float64) {
			inv := 1.0 / float64(rad*2+1)
			st := pw * 4
			for x := 0; x < pw; x++ {
				col := x * 4
				var sr, sg, sb, sa float64
				for k := -rad; k <= rad; k++ {
					o := clampInt(k, 0, ph-1)*st + col
					sr += in[o]
					sg += in[o+1]
					sb += in[o+2]
					sa += in[o+3]
				}
				for y := 0; y < ph; y++ {
					o := y*st + col
					out[o], out[o+1], out[o+2], out[o+3] = sr*inv, sg*inv, sb*inv, sa*inv
					ro := clampInt(y-rad, 0, ph-1)*st + col
					ao := clampInt(y+rad+1, 0, ph-1)*st + col
					sr += in[ao] - in[ro]
					sg += in[ao+1] - in[ro+1]
					sb += in[ao+2] - in[ro+2]
					sa += in[ao+3] - in[ro+3]
				}
			}
		}
		for pass := 0; pass < 3; pass++ {
			boxH(bufA, bufB)
			boxV(bufB, bufA)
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
	default: // Pixelate & Crystal -> scene-linear block averaging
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

	for ly := 0; ly < bh; ly++ {
		mRow := ly * maskImg.Stride
		for lx := 0; lx < bw; lx++ {
			ma := maskImg.Pix[mRow+lx*4+3]
			if ma == 0 {
				continue
			}
			w := float64(ma) / 255.0
			idx := (iy0+ly)*sw + (ix0 + lx)
			r, g, b, a := linear.Straight(idx)
			if a <= 0 {
				continue
			}
			f := filtered[ly*bw+lx]
			linear.Set(idx, f[0]*w+r*(1-w), f[1]*w+g*(1-w), f[2]*w+b*(1-w), a)
		}
	}
}
