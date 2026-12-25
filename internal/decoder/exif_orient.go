package decoder

import (
	"image"
	"image/color"
	"runtime"
	"sync"

	"aicsiy/internal/imgmeta"
	"aicsiy/internal/radiance"
)

func readEXIFOrientation(data []byte) int {
	return imgmeta.ReadOrientation(data)
}

func applyEXIFOrientation(img image.Image, data []byte) image.Image {
	if img == nil {
		return nil
	}
	o := readEXIFOrientation(data)
	return orientImage(img, o)
}

func orientImage(img image.Image, o int) image.Image {
	if img == nil || o <= 1 || o > 8 {
		return img
	}
	switch img.ColorModel() {
	case color.NRGBA64Model, color.RGBA64Model, color.Gray16Model:
		b := img.Bounds()
		w, h := b.Dx(), b.Dy()
		dw, dh := w, h
		if o >= 5 {
			dw, dh = h, w
		}
		out := image.NewNRGBA64(image.Rect(0, 0, dw, dh))
		read := radiance.StraightSampler(img)
		runRowsRange(dh, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := out.Pix[y*out.Stride:]
				for x := 0; x < dw; x++ {
					sx, sy := mapOrientCoord(x, y, w, h, o)
					p := read(b.Min.X+sx, b.Min.Y+sy)
					i := x * 8
					row[i+0], row[i+1] = uint8(p.R>>8), uint8(p.R)
					row[i+2], row[i+3] = uint8(p.G>>8), uint8(p.G)
					row[i+4], row[i+5] = uint8(p.B>>8), uint8(p.B)
					row[i+6], row[i+7] = uint8(p.A>>8), uint8(p.A)
				}
			}
		})
		return out
	}
	return orientToNRGBA(img, o)
}

// orientToRGBA converts any image.Image and applies EXIF orientation o (1..8) in a single
// multi-core pass directly into premultiplied *image.RGBA (which ui.NewBitmap wraps with zero copy).
func orientToRGBA(img image.Image, o int) *image.RGBA {
	if img == nil {
		return nil
	}
	img = unwrapPicsetImage(img)
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return image.NewRGBA(image.Rect(0, 0, 0, 0))
	}
	if o < 1 || o > 8 {
		o = 1
	}
	if rad, ok := img.(*radiance.Image); ok {
		sdr := radiance.ToSDRRGBA(rad)
		if o == 1 {
			return sdr
		}
		return orientToRGBA(sdr, o)
	}
	if o == 1 {
		if rgba, ok := img.(*image.RGBA); ok && b.Min.X == 0 && b.Min.Y == 0 && rgba.Stride == 4*w {
			return rgba
		}
	}
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	return orientIntoRGBA(dst, img, o)
}

// dst is a zero-origin buffer sized for the oriented frame.
func orientIntoRGBA(dst *image.RGBA, img image.Image, o int) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := dst.Rect.Dx(), dst.Rect.Dy()
	workers := runtime.GOMAXPROCS(0)
	if dw*dh < 262144 {
		workers = 1
	} else if workers > dh {
		workers = dh
	}
	if workers < 1 {
		workers = 1
	}

	const orientTile = 32
	runRows := func(fn func(y0, y1 int)) {
		if workers == 1 {
			fn(0, dh)
			return
		}
		var wg sync.WaitGroup
		chunk := (dh + workers - 1) / workers
		if o >= 5 && chunk > orientTile {
			chunk = ((chunk + orientTile - 1) / orientTile) * orientTile
		}
		for wi := 0; wi < workers; wi++ {
			y0 := wi * chunk
			y1 := min(y0+chunk, dh)
			if y0 >= y1 {
				break
			}
			wg.Add(1)
			go func(a, b int) {
				defer wg.Done()
				fn(a, b)
			}(y0, y1)
		}
		wg.Wait()
	}
	runTiles := func(fn func(x0, y0, x1, y1 int)) {
		if o < 5 {
			runRows(func(y0, y1 int) { fn(0, y0, dw, y1) })
			return
		}
		// 32x32 block tiling keeps both source columns and destination rows L1-cache-hot
		// during 90/270-degree portrait transposes (o = 5..8).
		runRows(func(y0, y1 int) {
			for ty := y0; ty < y1; ty += orientTile {
				ty1 := min(ty+orientTile, y1)
				for tx := 0; tx < dw; tx += orientTile {
					tx1 := min(tx+orientTile, dw)
					fn(tx, ty, tx1, ty1)
				}
			}
		})
	}

	switch s := img.(type) {
	case *image.RGBA:
		baseX := b.Min.X - s.Rect.Min.X
		baseY := b.Min.Y - s.Rect.Min.Y
		if o == 1 {
			runRows(func(y0, y1 int) {
				for y := y0; y < y1; y++ {
					srcOff := (baseY+y)*s.Stride + baseX*4
					dstOff := y * dst.Stride
					copy(dst.Pix[dstOff:dstOff+dw*4], s.Pix[srcOff:srcOff+dw*4])
				}
			})
			return dst
		}
		runTiles(func(x0, y0, x1, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := x0; x < x1; x++ {
					sx, sy := mapOrientCoord(x, y, w, h, o)
					soff := (baseY+sy)*s.Stride + (baseX+sx)*4
					doff := x * 4
					drow[doff+0] = s.Pix[soff+0]
					drow[doff+1] = s.Pix[soff+1]
					drow[doff+2] = s.Pix[soff+2]
					drow[doff+3] = s.Pix[soff+3]
				}
			}
		})
		return dst

	case *image.NRGBA:
		baseX := b.Min.X - s.Rect.Min.X
		baseY := b.Min.Y - s.Rect.Min.Y
		runTiles(func(x0, y0, x1, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := x0; x < x1; x++ {
					sx, sy := x, y
					if o > 1 {
						sx, sy = mapOrientCoord(x, y, w, h, o)
					}
					soff := (baseY+sy)*s.Stride + (baseX+sx)*4
					r, g, bl, a := s.Pix[soff+0], s.Pix[soff+1], s.Pix[soff+2], s.Pix[soff+3]
					doff := x * 4
					switch a {
					case 0xFF:
						drow[doff+0] = r
						drow[doff+1] = g
						drow[doff+2] = bl
						drow[doff+3] = 0xFF
					case 0:
						drow[doff+0] = 0
						drow[doff+1] = 0
						drow[doff+2] = 0
						drow[doff+3] = 0
					default:
						a32 := uint32(a)
						drow[doff+0] = uint8((uint32(r)*a32 + 127) / 255)
						drow[doff+1] = uint8((uint32(g)*a32 + 127) / 255)
						drow[doff+2] = uint8((uint32(bl)*a32 + 127) / 255)
						drow[doff+3] = a
					}
				}
			}
		})
		return dst

	case *image.YCbCr:
		if o == 1 {
			ratio := s.SubsampleRatio
			minX, minY := b.Min.X, b.Min.Y
			sMinX, sMinY := s.Rect.Min.X, s.Rect.Min.Y
			runRows(func(y0, y1 int) {
				for y := y0; y < y1; y++ {
					drow := dst.Pix[y*dst.Stride : y*dst.Stride+dw*4]
					py := minY + y
					yiBase := (py-sMinY)*s.YStride + (minX - sMinX)
					switch ratio {
					case image.YCbCrSubsampleRatio444:
						ciBase := (py-sMinY)*s.CStride + (minX - sMinX)
						for x := 0; x < dw; x++ {
							r, g, bl := fastYCbCrToRGB(s.Y[yiBase+x], s.Cb[ciBase+x], s.Cr[ciBase+x])
							doff := x * 4
							drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 0xFF
						}
					case image.YCbCrSubsampleRatio422:
						ciRow := (py - sMinY) * s.CStride
						cxOff := sMinX / 2
						for x := 0; x < dw; x++ {
							ci := ciRow + (minX+x)/2 - cxOff
							r, g, bl := fastYCbCrToRGB(s.Y[yiBase+x], s.Cb[ci], s.Cr[ci])
							doff := x * 4
							drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 0xFF
						}
					case image.YCbCrSubsampleRatio420:
						ciRow := (py/2 - sMinY/2) * s.CStride
						cxOff := sMinX / 2
						for x := 0; x < dw; x++ {
							ci := ciRow + (minX+x)/2 - cxOff
							r, g, bl := fastYCbCrToRGB(s.Y[yiBase+x], s.Cb[ci], s.Cr[ci])
							doff := x * 4
							drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 0xFF
						}
					case image.YCbCrSubsampleRatio440:
						ciRow := (py/2 - sMinY/2) * s.CStride
						cxOff := minX - sMinX
						for x := 0; x < dw; x++ {
							ci := ciRow + cxOff + x
							r, g, bl := fastYCbCrToRGB(s.Y[yiBase+x], s.Cb[ci], s.Cr[ci])
							doff := x * 4
							drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 0xFF
						}
					default:
						for x := 0; x < dw; x++ {
							ci := s.COffset(minX+x, py)
							r, g, bl := fastYCbCrToRGB(s.Y[yiBase+x], s.Cb[ci], s.Cr[ci])
							doff := x * 4
							drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 0xFF
						}
					}
				}
			})
			return dst
		}
		runTiles(func(x0, y0, x1, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := x0; x < x1; x++ {
					sx, sy := mapOrientCoord(x, y, w, h, o)
					px, py := b.Min.X+sx, b.Min.Y+sy
					yi := s.YOffset(px, py)
					ci := s.COffset(px, py)
					r, g, bl := fastYCbCrToRGB(s.Y[yi], s.Cb[ci], s.Cr[ci])
					doff := x * 4
					drow[doff+0] = r
					drow[doff+1] = g
					drow[doff+2] = bl
					drow[doff+3] = 0xFF
				}
			}
		})
		return dst

	case *image.NYCbCrA:
		if o == 1 {
			runRows(func(y0, y1 int) {
				for y := y0; y < y1; y++ {
					drow := dst.Pix[y*dst.Stride:]
					py := b.Min.Y + y
					yiBase := (py-s.Rect.Min.Y)*s.YStride + (b.Min.X - s.Rect.Min.X)
					aiBase := (py-s.Rect.Min.Y)*s.AStride + (b.Min.X - s.Rect.Min.X)
					for x := 0; x < dw; x++ {
						px := b.Min.X + x
						a := s.A[aiBase+x]
						doff := x * 4
						if a == 0 {
							clear(drow[doff : doff+4])
							continue
						}
						ci := s.COffset(px, py)
						r, g, bl := fastYCbCrToRGB(s.Y[yiBase+x], s.Cb[ci], s.Cr[ci])
						if a == 0xFF {
							drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 0xFF
						} else {
							a32 := uint32(a)
							drow[doff+0] = uint8((uint32(r)*a32 + 127) / 255)
							drow[doff+1] = uint8((uint32(g)*a32 + 127) / 255)
							drow[doff+2] = uint8((uint32(bl)*a32 + 127) / 255)
							drow[doff+3] = a
						}
					}
				}
			})
			return dst
		}
		runTiles(func(x0, y0, x1, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := x0; x < x1; x++ {
					sx, sy := mapOrientCoord(x, y, w, h, o)
					px, py := b.Min.X+sx, b.Min.Y+sy
					a := s.A[s.AOffset(px, py)]
					doff := x * 4
					if a == 0 {
						clear(drow[doff : doff+4])
						continue
					}
					yi := s.YOffset(px, py)
					ci := s.COffset(px, py)
					r, g, bl := fastYCbCrToRGB(s.Y[yi], s.Cb[ci], s.Cr[ci])
					if a == 0xFF {
						drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 0xFF
					} else {
						a32 := uint32(a)
						drow[doff+0] = uint8((uint32(r)*a32 + 127) / 255)
						drow[doff+1] = uint8((uint32(g)*a32 + 127) / 255)
						drow[doff+2] = uint8((uint32(bl)*a32 + 127) / 255)
						drow[doff+3] = a
					}
				}
			}
		})
		return dst

	case *image.CMYK:
		baseX := b.Min.X - s.Rect.Min.X
		baseY := b.Min.Y - s.Rect.Min.Y
		runTiles(func(x0, y0, x1, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := x0; x < x1; x++ {
					sx, sy := x, y
					if o > 1 {
						sx, sy = mapOrientCoord(x, y, w, h, o)
					}
					soff := (baseY+sy)*s.Stride + (baseX+sx)*4
					r, g, bl := fastCMYKToRGB(s.Pix[soff+0], s.Pix[soff+1], s.Pix[soff+2], s.Pix[soff+3])
					doff := x * 4
					drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 0xFF
				}
			}
		})
		return dst

	case *image.Gray:
		baseX := b.Min.X - s.Rect.Min.X
		baseY := b.Min.Y - s.Rect.Min.Y
		runTiles(func(x0, y0, x1, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := x0; x < x1; x++ {
					sx, sy := x, y
					if o > 1 {
						sx, sy = mapOrientCoord(x, y, w, h, o)
					}
					v := s.Pix[(baseY+sy)*s.Stride+(baseX+sx)]
					doff := x * 4
					drow[doff+0] = v
					drow[doff+1] = v
					drow[doff+2] = v
					drow[doff+3] = 0xFF
				}
			}
		})
		return dst

	case *image.Paletted:
		var lut [256][4]uint8
		for i, c := range s.Palette {
			if i >= 256 {
				break
			}
			rc := color.RGBAModel.Convert(c).(color.RGBA)
			lut[i] = [4]uint8{rc.R, rc.G, rc.B, rc.A}
		}
		baseX := b.Min.X - s.Rect.Min.X
		baseY := b.Min.Y - s.Rect.Min.Y
		runRows(func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := 0; x < dw; x++ {
					sx, sy := x, y
					if o > 1 {
						sx, sy = mapOrientCoord(x, y, w, h, o)
					}
					px := lut[s.Pix[(baseY+sy)*s.Stride+(baseX+sx)]]
					doff := x * 4
					drow[doff+0] = px[0]
					drow[doff+1] = px[1]
					drow[doff+2] = px[2]
					drow[doff+3] = px[3]
				}
			}
		})
		return dst

	case *radiance.Image:
		if o <= 1 {
			return radiance.ToSDRRGBAInto(s, dst)
		}
		return orientIntoRGBA(dst, radiance.ToSDRRGBA(s), o)

	case *image.NRGBA64:
		baseX := b.Min.X - s.Rect.Min.X
		baseY := b.Min.Y - s.Rect.Min.Y
		runRows(func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := 0; x < dw; x++ {
					sx, sy := x, y
					if o > 1 {
						sx, sy = mapOrientCoord(x, y, w, h, o)
					}
					soff := (baseY+sy)*s.Stride + (baseX+sx)*8
					r16 := uint32(s.Pix[soff])<<8 | uint32(s.Pix[soff+1])
					g16 := uint32(s.Pix[soff+2])<<8 | uint32(s.Pix[soff+3])
					b16 := uint32(s.Pix[soff+4])<<8 | uint32(s.Pix[soff+5])
					a16 := uint32(s.Pix[soff+6])<<8 | uint32(s.Pix[soff+7])
					d := bayer4[(sy&3)*4+(sx&3)]
					doff := x * 4
					switch a16 {
					case 0xFFFF:
						drow[doff+0] = quantize16(r16, d)
						drow[doff+1] = quantize16(g16, d)
						drow[doff+2] = quantize16(b16, d)
						drow[doff+3] = 0xFF
					case 0:
						clear(drow[doff : doff+4])
					default:
						alpha := uint8((a16 + 128) / 257)
						drow[doff+0] = min(quantize16((r16*a16+32767)/65535, d), alpha)
						drow[doff+1] = min(quantize16((g16*a16+32767)/65535, d), alpha)
						drow[doff+2] = min(quantize16((b16*a16+32767)/65535, d), alpha)
						drow[doff+3] = alpha
					}
				}
			}
		})
		return dst

	case *image.RGBA64:
		baseX := b.Min.X - s.Rect.Min.X
		baseY := b.Min.Y - s.Rect.Min.Y
		runRows(func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := 0; x < dw; x++ {
					sx, sy := x, y
					if o > 1 {
						sx, sy = mapOrientCoord(x, y, w, h, o)
					}
					soff := (baseY+sy)*s.Stride + (baseX+sx)*8
					r16 := uint32(s.Pix[soff])<<8 | uint32(s.Pix[soff+1])
					g16 := uint32(s.Pix[soff+2])<<8 | uint32(s.Pix[soff+3])
					b16 := uint32(s.Pix[soff+4])<<8 | uint32(s.Pix[soff+5])
					a16 := uint32(s.Pix[soff+6])<<8 | uint32(s.Pix[soff+7])
					d := bayer4[(sy&3)*4+(sx&3)]
					alpha := uint8((a16 + 128) / 257)
					doff := x * 4
					drow[doff+0] = min(quantize16(r16, d), alpha)
					drow[doff+1] = min(quantize16(g16, d), alpha)
					drow[doff+2] = min(quantize16(b16, d), alpha)
					drow[doff+3] = alpha
				}
			}
		})
		return dst

	case *image.Gray16:
		baseX := b.Min.X - s.Rect.Min.X
		baseY := b.Min.Y - s.Rect.Min.Y
		runRows(func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := 0; x < dw; x++ {
					sx, sy := x, y
					if o > 1 {
						sx, sy = mapOrientCoord(x, y, w, h, o)
					}
					soff := (baseY+sy)*s.Stride + (baseX+sx)*2
					v16 := uint32(s.Pix[soff])<<8 | uint32(s.Pix[soff+1])
					v := quantize16(v16, bayer4[(sy&3)*4+(sx&3)])
					doff := x * 4
					drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = v, v, v, 0xFF
				}
			}
		})
		return dst
	}

	deep := img.ColorModel() == color.NRGBA64Model || img.ColorModel() == color.RGBA64Model || img.ColorModel() == color.Gray16Model
	highRes, _ := img.(image.RGBA64Image)
	runRows(func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			drow := dst.Pix[y*dst.Stride:]
			for x := 0; x < dw; x++ {
				sx, sy := x, y
				if o > 1 {
					sx, sy = mapOrientCoord(x, y, w, h, o)
				}
				var r16, g16, b16, a16 uint32
				if deep && highRes != nil {
					r16, g16, b16, a16 = highRes.RGBA64At(b.Min.X+sx, b.Min.Y+sy).RGBA()
				} else {
					r16, g16, b16, a16 = img.At(b.Min.X+sx, b.Min.Y+sy).RGBA()
				}
				doff := x * 4
				if deep {
					d := bayer4[(sy&3)*4+(sx&3)]
					alpha := uint8((a16 + 128) / 257)
					drow[doff], drow[doff+1], drow[doff+2], drow[doff+3] = min(quantize16(r16, d), alpha), min(quantize16(g16, d), alpha), min(quantize16(b16, d), alpha), alpha
					continue
				}
				drow[doff+0] = uint8(r16 >> 8)
				drow[doff+1] = uint8(g16 >> 8)
				drow[doff+2] = uint8(b16 >> 8)
				drow[doff+3] = uint8(a16 >> 8)
			}
		}
	})
	return dst
}

// toNRGBAFast converts any image.Image to *image.NRGBA with zero per-pixel interface boxing
// on common pixel types (*image.NRGBA, *image.RGBA, *image.YCbCr, *image.Gray, *image.Paletted).
func toNRGBAFast(img image.Image) *image.NRGBA {
	if img == nil {
		return nil
	}
	b := img.Bounds()
	if n, ok := img.(*image.NRGBA); ok && b.Min.X == 0 && b.Min.Y == 0 {
		return n
	}
	return orientToNRGBA(img, 1)
}

func orientToNRGBA(img image.Image, o int) *image.NRGBA {
	img = unwrapPicsetImage(img)
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return image.NewNRGBA(image.Rect(0, 0, 0, 0))
	}
	if o < 1 || o > 8 {
		o = 1
	}
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))

	workers := runtime.GOMAXPROCS(0)
	if dw*dh < 262144 {
		workers = 1
	} else if workers > dh {
		workers = dh
	}
	if workers < 1 {
		workers = 1
	}

	const orientTile = 32
	runRows := func(fn func(y0, y1 int)) {
		if workers == 1 {
			fn(0, dh)
			return
		}
		var wg sync.WaitGroup
		chunk := (dh + workers - 1) / workers
		if o >= 5 && chunk > orientTile {
			chunk = ((chunk + orientTile - 1) / orientTile) * orientTile
		}
		for wi := 0; wi < workers; wi++ {
			y0 := wi * chunk
			y1 := min(y0+chunk, dh)
			if y0 >= y1 {
				break
			}
			wg.Add(1)
			go func(a, b int) {
				defer wg.Done()
				fn(a, b)
			}(y0, y1)
		}
		wg.Wait()
	}
	runTiles := func(fn func(x0, y0, x1, y1 int)) {
		if o < 5 {
			runRows(func(y0, y1 int) { fn(0, y0, dw, y1) })
			return
		}
		runRows(func(y0, y1 int) {
			for ty := y0; ty < y1; ty += orientTile {
				ty1 := min(ty+orientTile, y1)
				for tx := 0; tx < dw; tx += orientTile {
					tx1 := min(tx+orientTile, dw)
					fn(tx, ty, tx1, ty1)
				}
			}
		})
	}

	switch s := img.(type) {
	case *image.NRGBA:
		if o == 1 {
			runRows(func(y0, y1 int) {
				for y := y0; y < y1; y++ {
					srcOff := (b.Min.Y+y-s.Rect.Min.Y)*s.Stride + (b.Min.X-s.Rect.Min.X)*4
					dstOff := y * dst.Stride
					copy(dst.Pix[dstOff:dstOff+dw*4], s.Pix[srcOff:srcOff+dw*4])
				}
			})
			return dst
		}
		baseX := b.Min.X - s.Rect.Min.X
		baseY := b.Min.Y - s.Rect.Min.Y
		runTiles(func(x0, y0, x1, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := x0; x < x1; x++ {
					sx, sy := mapOrientCoord(x, y, w, h, o)
					soff := (baseY+sy)*s.Stride + (baseX+sx)*4
					doff := x * 4
					drow[doff+0] = s.Pix[soff+0]
					drow[doff+1] = s.Pix[soff+1]
					drow[doff+2] = s.Pix[soff+2]
					drow[doff+3] = s.Pix[soff+3]
				}
			}
		})
		return dst

	case *image.RGBA:
		baseX := b.Min.X - s.Rect.Min.X
		baseY := b.Min.Y - s.Rect.Min.Y
		runTiles(func(x0, y0, x1, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := x0; x < x1; x++ {
					sx, sy := x, y
					if o > 1 {
						sx, sy = mapOrientCoord(x, y, w, h, o)
					}
					soff := (baseY+sy)*s.Stride + (baseX+sx)*4
					r, g, bl, a := s.Pix[soff+0], s.Pix[soff+1], s.Pix[soff+2], s.Pix[soff+3]
					doff := x * 4
					switch a {
					case 0xFF:
						drow[doff+0] = r
						drow[doff+1] = g
						drow[doff+2] = bl
						drow[doff+3] = 0xFF
					case 0:
						drow[doff+0] = 0
						drow[doff+1] = 0
						drow[doff+2] = 0
						drow[doff+3] = 0
					default:
						a32 := uint32(a)
						drow[doff+0] = uint8(min((uint32(r)*255+a32/2)/a32, 255))
						drow[doff+1] = uint8(min((uint32(g)*255+a32/2)/a32, 255))
						drow[doff+2] = uint8(min((uint32(bl)*255+a32/2)/a32, 255))
						drow[doff+3] = a
					}
				}
			}
		})
		return dst

	case *image.YCbCr:
		if o == 1 {
			ratio := s.SubsampleRatio
			minX, minY := b.Min.X, b.Min.Y
			sMinX, sMinY := s.Rect.Min.X, s.Rect.Min.Y
			runRows(func(y0, y1 int) {
				for y := y0; y < y1; y++ {
					drow := dst.Pix[y*dst.Stride : y*dst.Stride+dw*4]
					py := minY + y
					yiBase := (py-sMinY)*s.YStride + (minX - sMinX)
					switch ratio {
					case image.YCbCrSubsampleRatio444:
						ciBase := (py-sMinY)*s.CStride + (minX - sMinX)
						for x := 0; x < dw; x++ {
							r, g, bl := fastYCbCrToRGB(s.Y[yiBase+x], s.Cb[ciBase+x], s.Cr[ciBase+x])
							doff := x * 4
							drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 0xFF
						}
					case image.YCbCrSubsampleRatio422:
						ciRow := (py - sMinY) * s.CStride
						cxOff := sMinX / 2
						for x := 0; x < dw; x++ {
							ci := ciRow + (minX+x)/2 - cxOff
							r, g, bl := fastYCbCrToRGB(s.Y[yiBase+x], s.Cb[ci], s.Cr[ci])
							doff := x * 4
							drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 0xFF
						}
					case image.YCbCrSubsampleRatio420:
						ciRow := (py/2 - sMinY/2) * s.CStride
						cxOff := sMinX / 2
						for x := 0; x < dw; x++ {
							ci := ciRow + (minX+x)/2 - cxOff
							r, g, bl := fastYCbCrToRGB(s.Y[yiBase+x], s.Cb[ci], s.Cr[ci])
							doff := x * 4
							drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 0xFF
						}
					case image.YCbCrSubsampleRatio440:
						ciRow := (py/2 - sMinY/2) * s.CStride
						cxOff := minX - sMinX
						for x := 0; x < dw; x++ {
							ci := ciRow + cxOff + x
							r, g, bl := fastYCbCrToRGB(s.Y[yiBase+x], s.Cb[ci], s.Cr[ci])
							doff := x * 4
							drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 0xFF
						}
					default:
						for x := 0; x < dw; x++ {
							ci := s.COffset(minX+x, py)
							r, g, bl := fastYCbCrToRGB(s.Y[yiBase+x], s.Cb[ci], s.Cr[ci])
							doff := x * 4
							drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 0xFF
						}
					}
				}
			})
			return dst
		}
		runTiles(func(x0, y0, x1, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := x0; x < x1; x++ {
					sx, sy := mapOrientCoord(x, y, w, h, o)
					px, py := b.Min.X+sx, b.Min.Y+sy
					yi := s.YOffset(px, py)
					ci := s.COffset(px, py)
					r, g, bl := fastYCbCrToRGB(s.Y[yi], s.Cb[ci], s.Cr[ci])
					doff := x * 4
					drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 0xFF
				}
			}
		})
		return dst

	case *image.NYCbCrA:
		runRows(func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				if o == 1 {
					py := b.Min.Y + y
					yiBase := (py-s.Rect.Min.Y)*s.YStride + (b.Min.X - s.Rect.Min.X)
					aiBase := (py-s.Rect.Min.Y)*s.AStride + (b.Min.X - s.Rect.Min.X)
					for x := 0; x < dw; x++ {
						px := b.Min.X + x
						ci := s.COffset(px, py)
						r, g, bl := fastYCbCrToRGB(s.Y[yiBase+x], s.Cb[ci], s.Cr[ci])
						doff := x * 4
						drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, s.A[aiBase+x]
					}
					continue
				}
				for x := 0; x < dw; x++ {
					sx, sy := mapOrientCoord(x, y, w, h, o)
					px, py := b.Min.X+sx, b.Min.Y+sy
					yi := s.YOffset(px, py)
					ci := s.COffset(px, py)
					r, g, bl := fastYCbCrToRGB(s.Y[yi], s.Cb[ci], s.Cr[ci])
					doff := x * 4
					drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, s.A[s.AOffset(px, py)]
				}
			}
		})
		return dst

	case *image.CMYK:
		baseX := b.Min.X - s.Rect.Min.X
		baseY := b.Min.Y - s.Rect.Min.Y
		runRows(func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := 0; x < dw; x++ {
					sx, sy := x, y
					if o > 1 {
						sx, sy = mapOrientCoord(x, y, w, h, o)
					}
					soff := (baseY+sy)*s.Stride + (baseX+sx)*4
					r, g, bl := fastCMYKToRGB(s.Pix[soff+0], s.Pix[soff+1], s.Pix[soff+2], s.Pix[soff+3])
					doff := x * 4
					drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 0xFF
				}
			}
		})
		return dst

	case *image.Gray:
		baseX := b.Min.X - s.Rect.Min.X
		baseY := b.Min.Y - s.Rect.Min.Y
		runRows(func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := 0; x < dw; x++ {
					sx, sy := x, y
					if o > 1 {
						sx, sy = mapOrientCoord(x, y, w, h, o)
					}
					v := s.Pix[(baseY+sy)*s.Stride+(baseX+sx)]
					doff := x * 4
					drow[doff+0] = v
					drow[doff+1] = v
					drow[doff+2] = v
					drow[doff+3] = 0xFF
				}
			}
		})
		return dst

	case *image.Paletted:
		var lut [256][4]uint8
		for i, c := range s.Palette {
			if i >= 256 {
				break
			}
			nc := color.NRGBAModel.Convert(c).(color.NRGBA)
			lut[i] = [4]uint8{nc.R, nc.G, nc.B, nc.A}
		}
		baseX := b.Min.X - s.Rect.Min.X
		baseY := b.Min.Y - s.Rect.Min.Y
		runRows(func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := 0; x < dw; x++ {
					sx, sy := x, y
					if o > 1 {
						sx, sy = mapOrientCoord(x, y, w, h, o)
					}
					px := lut[s.Pix[(baseY+sy)*s.Stride+(baseX+sx)]]
					doff := x * 4
					drow[doff+0] = px[0]
					drow[doff+1] = px[1]
					drow[doff+2] = px[2]
					drow[doff+3] = px[3]
				}
			}
		})
		return dst

	case *radiance.Image:
		return orientToNRGBA(radiance.ToSDRRGBA(s), o)

	case *image.NRGBA64:
		baseX := b.Min.X - s.Rect.Min.X
		baseY := b.Min.Y - s.Rect.Min.Y
		runRows(func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := 0; x < dw; x++ {
					sx, sy := x, y
					if o > 1 {
						sx, sy = mapOrientCoord(x, y, w, h, o)
					}
					soff := (baseY+sy)*s.Stride + (baseX+sx)*8
					r16 := uint32(s.Pix[soff])<<8 | uint32(s.Pix[soff+1])
					g16 := uint32(s.Pix[soff+2])<<8 | uint32(s.Pix[soff+3])
					b16 := uint32(s.Pix[soff+4])<<8 | uint32(s.Pix[soff+5])
					a16 := uint32(s.Pix[soff+6])<<8 | uint32(s.Pix[soff+7])
					d := bayer4[(sy&3)*4+(sx&3)]
					doff := x * 4
					drow[doff+0] = quantize16(r16, d)
					drow[doff+1] = quantize16(g16, d)
					drow[doff+2] = quantize16(b16, d)
					drow[doff+3] = uint8((a16 + 128) / 257)
				}
			}
		})
		return dst

	case *image.RGBA64:
		baseX := b.Min.X - s.Rect.Min.X
		baseY := b.Min.Y - s.Rect.Min.Y
		runTiles(func(x0, y0, x1, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := x0; x < x1; x++ {
					sx, sy := x, y
					if o > 1 {
						sx, sy = mapOrientCoord(x, y, w, h, o)
					}
					soff := (baseY+sy)*s.Stride + (baseX+sx)*8
					r16 := uint32(s.Pix[soff])<<8 | uint32(s.Pix[soff+1])
					g16 := uint32(s.Pix[soff+2])<<8 | uint32(s.Pix[soff+3])
					b16 := uint32(s.Pix[soff+4])<<8 | uint32(s.Pix[soff+5])
					a16 := uint32(s.Pix[soff+6])<<8 | uint32(s.Pix[soff+7])
					doff := x * 4
					if a16 == 0 {
						clear(drow[doff : doff+4])
						continue
					}
					d := bayer4[(sy&3)*4+(sx&3)]
					if a16 == 0xFFFF {
						drow[doff+0] = quantize16(r16, d)
						drow[doff+1] = quantize16(g16, d)
						drow[doff+2] = quantize16(b16, d)
						drow[doff+3] = 0xFF
						continue
					}
					r16 = min((r16*65535+a16/2)/a16, 65535)
					g16 = min((g16*65535+a16/2)/a16, 65535)
					b16 = min((b16*65535+a16/2)/a16, 65535)
					drow[doff+0] = quantize16(r16, d)
					drow[doff+1] = quantize16(g16, d)
					drow[doff+2] = quantize16(b16, d)
					drow[doff+3] = uint8((a16 + 128) / 257)
				}
			}
		})
		return dst

	case *image.Gray16:
		baseX := b.Min.X - s.Rect.Min.X
		baseY := b.Min.Y - s.Rect.Min.Y
		runRows(func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := 0; x < dw; x++ {
					sx, sy := x, y
					if o > 1 {
						sx, sy = mapOrientCoord(x, y, w, h, o)
					}
					soff := (baseY+sy)*s.Stride + (baseX+sx)*2
					v16 := uint32(s.Pix[soff])<<8 | uint32(s.Pix[soff+1])
					v := quantize16(v16, bayer4[(sy&3)*4+(sx&3)])
					doff := x * 4
					drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = v, v, v, 0xFF
				}
			}
		})
		return dst
	}

	runRows(func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			drow := dst.Pix[y*dst.Stride:]
			for x := 0; x < dw; x++ {
				sx, sy := x, y
				if o > 1 {
					sx, sy = mapOrientCoord(x, y, w, h, o)
				}
				c := color.NRGBAModel.Convert(img.At(b.Min.X+sx, b.Min.Y+sy)).(color.NRGBA)
				doff := x * 4
				drow[doff+0] = c.R
				drow[doff+1] = c.G
				drow[doff+2] = c.B
				drow[doff+3] = c.A
			}
		}
	})
	return dst
}

func mapOrientCoord(x, y, w, h, o int) (int, int) {
	switch o {
	case 2:
		return w - 1 - x, y
	case 3:
		return w - 1 - x, h - 1 - y
	case 4:
		return x, h - 1 - y
	case 5:
		return y, x
	case 6:
		return y, h - 1 - x
	case 7:
		return w - 1 - y, h - 1 - x
	case 8:
		return w - 1 - y, x
	default:
		return x, y
	}
}

func fastYCbCrToRGB(y, cb, cr uint8) (uint8, uint8, uint8) {
	yy1 := int32(y) * 0x10101
	cb1 := int32(cb) - 128
	cr1 := int32(cr) - 128

	r := yy1 + 91881*cr1
	if uint32(r)&0xff000000 == 0 {
		r >>= 16
	} else {
		r = ^(r >> 31) & 0xff
	}

	g := yy1 - 22554*cb1 - 46802*cr1
	if uint32(g)&0xff000000 == 0 {
		g >>= 16
	} else {
		g = ^(g >> 31) & 0xff
	}

	b := yy1 + 116130*cb1
	if uint32(b)&0xff000000 == 0 {
		b >>= 16
	} else {
		b = ^(b >> 31) & 0xff
	}
	return uint8(r), uint8(g), uint8(b)
}

// fastWebPYCbCrToRGB converts VP8/WebP studio-range BT.601 YCbCr (Y in [16..235], Cb/Cr in [16..240])
// to full-range sRGB [0..255], eliminating the +15 black-level lift produced by JPEG full-range math.
func fastWebPYCbCrToRGB(y, cb, cr uint8) (uint8, uint8, uint8) {
	yy := (int32(y) - 16) * 76284
	cb1 := int32(cb) - 128
	cr1 := int32(cr) - 128

	r := (yy + 104595*cr1 + 32768) >> 16
	if r < 0 {
		r = 0
	} else if r > 255 {
		r = 255
	}
	g := (yy - 25675*cb1 - 53279*cr1 + 32768) >> 16
	if g < 0 {
		g = 0
	} else if g > 255 {
		g = 255
	}
	b := (yy + 132201*cb1 + 32768) >> 16
	if b < 0 {
		b = 0
	} else if b > 255 {
		b = 255
	}
	return uint8(r), uint8(g), uint8(b)
}

// orientWebPToRGBA converts a WebP decoded image (handling VP8 studio-range *image.YCbCr and
// *image.NYCbCrA accurately) into premultiplied *image.RGBA with EXIF orientation o applied.
func orientWebPToRGBA(img image.Image, o int) *image.RGBA {
	if o < 1 || o > 8 {
		o = 1
	}
	switch s := img.(type) {
	case *image.YCbCr:
		b := s.Bounds()
		w, h := b.Dx(), b.Dy()
		dw, dh := w, h
		if o >= 5 {
			dw, dh = h, w
		}
		dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
		runRowsRange(dh, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := 0; x < dw; x++ {
					sx, sy := x, y
					if o > 1 {
						sx, sy = mapOrientCoord(x, y, w, h, o)
					}
					px, py := b.Min.X+sx, b.Min.Y+sy
					yi := s.YOffset(px, py)
					ci := s.COffset(px, py)
					r, g, bl := fastWebPYCbCrToRGB(s.Y[yi], s.Cb[ci], s.Cr[ci])
					doff := x * 4
					drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 0xFF
				}
			}
		})
		return dst
	case *image.NYCbCrA:
		b := s.Bounds()
		w, h := b.Dx(), b.Dy()
		dw, dh := w, h
		if o >= 5 {
			dw, dh = h, w
		}
		dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
		runRowsRange(dh, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				for x := 0; x < dw; x++ {
					sx, sy := x, y
					if o > 1 {
						sx, sy = mapOrientCoord(x, y, w, h, o)
					}
					px, py := b.Min.X+sx, b.Min.Y+sy
					a := s.A[s.AOffset(px, py)]
					doff := x * 4
					if a == 0 {
						continue
					}
					yi := s.YOffset(px, py)
					ci := s.COffset(px, py)
					r, g, bl := fastWebPYCbCrToRGB(s.Y[yi], s.Cb[ci], s.Cr[ci])
					if a == 255 {
						drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 255
					} else {
						a32 := uint32(a)
						drow[doff+0] = uint8((uint32(r)*a32 + 127) / 255)
						drow[doff+1] = uint8((uint32(g)*a32 + 127) / 255)
						drow[doff+2] = uint8((uint32(bl)*a32 + 127) / 255)
						drow[doff+3] = a
					}
				}
			}
		})
		return dst
	default:
		return orientToRGBA(img, o)
	}
}

// webpYCbCrToNRGBA converts studio-range VP8 *image.YCbCr / *image.NYCbCrA to straight-alpha *image.NRGBA
// for export/DecodeSource without black-level lift. Non-YCbCr WebP (lossless VP8L) is returned as-is.
func webpYCbCrToNRGBA(img image.Image) image.Image {
	switch s := img.(type) {
	case *image.YCbCr:
		b := s.Bounds()
		w, h := b.Dx(), b.Dy()
		dst := image.NewNRGBA(image.Rect(0, 0, w, h))
		runRowsRange(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				py := b.Min.Y + y
				yiBase := (py-s.Rect.Min.Y)*s.YStride + (b.Min.X - s.Rect.Min.X)
				for x := 0; x < w; x++ {
					ci := s.COffset(b.Min.X+x, py)
					r, g, bl := fastWebPYCbCrToRGB(s.Y[yiBase+x], s.Cb[ci], s.Cr[ci])
					doff := x * 4
					drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, 255
				}
			}
		})
		return dst
	case *image.NYCbCrA:
		b := s.Bounds()
		w, h := b.Dx(), b.Dy()
		dst := image.NewNRGBA(image.Rect(0, 0, w, h))
		runRowsRange(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				drow := dst.Pix[y*dst.Stride:]
				py := b.Min.Y + y
				yiBase := (py-s.Rect.Min.Y)*s.YStride + (b.Min.X - s.Rect.Min.X)
				aiBase := (py-s.Rect.Min.Y)*s.AStride + (b.Min.X - s.Rect.Min.X)
				for x := 0; x < w; x++ {
					ci := s.COffset(b.Min.X+x, py)
					r, g, bl := fastWebPYCbCrToRGB(s.Y[yiBase+x], s.Cb[ci], s.Cr[ci])
					doff := x * 4
					drow[doff+0], drow[doff+1], drow[doff+2], drow[doff+3] = r, g, bl, s.A[aiBase+x]
				}
			}
		})
		return dst
	default:
		return img
	}
}

func fastCMYKToRGB(c, m, y, k uint8) (uint8, uint8, uint8) {
	w := 0xffff - uint32(k)*0x101
	r := (0xffff - uint32(c)*0x101) * w / 0xffff
	g := (0xffff - uint32(m)*0x101) * w / 0xffff
	b := (0xffff - uint32(y)*0x101) * w / 0xffff
	return uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)
}

// Ordered dithering preserves local average intensity on the SDR display surface.
var bayer4 = [16]uint32{0, 8, 2, 10, 12, 4, 14, 6, 3, 11, 1, 9, 15, 7, 13, 5}

func quantize16(v, threshold uint32) uint8 { return uint8(min(255, (v+(threshold*16+8))/257)) }
