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
	for _, item := range items {
		var overlay *image.NRGBA
		rect := dst.Bounds()
		mosaic := item.Kind == AnnotateMosaic
		if mosaic {
			overlay, rect = RenderMosaicPatch(toNRGBA(dst), crop, item)
		} else {
			overlay = image.NewNRGBA(rect)
			RasterizeAnnotations(overlay, crop, []Annotation{item})
		}
		if overlay == nil {
			continue
		}
		linear, wide := dst.(*radiance.Image)
		if !wide && !mosaic {
			draw.Draw(dst.(*image.NRGBA64), rect, overlay, overlay.Bounds().Min, draw.Over)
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
				}
			}
		}
	}
}
