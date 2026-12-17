package editor

import (
	"image"
	"image/color"
	"math"
)

// WallpaperMode selects the baseline framing mode for desktop wallpaper composition.
type WallpaperMode uint8

const (
	WallpaperFill    WallpaperMode = iota // Uniform scale to cover entire screen (default)
	WallpaperFit                          // Uniform scale to fit whole image inside screen
	WallpaperCenter                       // 1:1 native pixel scale centered on screen
	WallpaperStretch                      // Non-uniform stretch to exact screen bounds
)

// WallpaperSpec describes an exact desktop wallpaper framing & composition request.
type WallpaperSpec struct {
	TargetW    int
	TargetH    int
	Mode       WallpaperMode
	Scale      float64    // Output desktop pixels per source image pixel (ignored for WallpaperStretch)
	OffsetX    float64    // Image center horizontal offset in desktop pixels (0 = centered)
	OffsetY    float64    // Image center vertical offset in desktop pixels (0 = centered)
	Background color.RGBA // Opaque matte fill behind letterboxed or transparent regions
}

// WallpaperBaseScale returns the baseline uniform scale (desktop px / image px) for mode.
func WallpaperBaseScale(imgW, imgH, screenW, screenH float64, mode WallpaperMode) float64 {
	if imgW <= 0 || imgH <= 0 || screenW <= 0 || screenH <= 0 {
		return 1.0
	}
	switch mode {
	case WallpaperFit:
		return math.Min(screenW/imgW, screenH/imgH)
	case WallpaperCenter:
		return 1.0
	default: // WallpaperFill, WallpaperStretch
		return math.Max(screenW/imgW, screenH/imgH)
	}
}

// WallpaperZoomBounds returns safe interactive zoom scale bounds (desktop px / image px).
func WallpaperZoomBounds(imgW, imgH, screenW, screenH float64) (minScale, maxScale float64) {
	if imgW <= 0 || imgH <= 0 || screenW <= 0 || screenH <= 0 {
		return 0.1, 8.0
	}
	fit := math.Min(screenW/imgW, screenH/imgH)
	fill := math.Max(screenW/imgW, screenH/imgH)
	minScale = math.Max(0.05, math.Min(fit*0.25, 0.5))
	maxScale = math.Max(fill*8.0, 8.0)
	if maxScale < minScale*2 {
		maxScale = minScale * 2
	}
	return minScale, maxScale
}

// ClampWallpaperOffset keeps oversized edges flush with the monitor boundary (zero accidental
// background slivers while panning in Fill/zoomed-in views) and keeps smaller images cleanly
// movable inside the monitor bounds (for Fit/Center placement).
func ClampWallpaperOffset(imgW, imgH, screenW, screenH, scale, offX, offY float64) (float64, float64) {
	if imgW <= 0 || imgH <= 0 || screenW <= 0 || screenH <= 0 || scale <= 0 {
		return 0, 0
	}
	maxOffX := math.Abs(imgW*scale-screenW) * 0.5
	maxOffY := math.Abs(imgH*scale-screenH) * 0.5
	return clampF(offX, -maxOffX, maxOffX), clampF(offY, -maxOffY, maxOffY)
}

// WallpaperImageRect computes the image destination rectangle in target desktop pixel coordinates.
func WallpaperImageRect(imgW, imgH, screenW, screenH float64, mode WallpaperMode, scale, offX, offY float64) (x, y, w, h float64) {
	if screenW <= 0 || screenH <= 0 {
		return 0, 0, 0, 0
	}
	if mode == WallpaperStretch {
		return 0, 0, screenW, screenH
	}
	if imgW <= 0 || imgH <= 0 {
		return 0, 0, screenW, screenH
	}
	if scale <= 0 {
		scale = WallpaperBaseScale(imgW, imgH, screenW, screenH, mode)
	}
	offX, offY = ClampWallpaperOffset(imgW, imgH, screenW, screenH, scale, offX, offY)
	w = imgW * scale
	h = imgH * scale
	x = (screenW-w)*0.5 + offX
	y = (screenH-h)*0.5 + offY
	return x, y, w, h
}

// SampleEdgeBackgroundColor estimates a calm, harmonious opaque backdrop color from the
// image's outer perimeter pixels (falling back to neutral darkroom charcoal for empty/transparent images).
func SampleEdgeBackgroundColor(src image.Image) color.RGBA {
	fallback := color.RGBA{R: 0x18, G: 0x18, B: 0x1A, A: 255}
	if src == nil {
		return fallback
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return fallback
	}
	var sumR, sumG, sumB, sumW float64
	addSample := func(x, y int) {
		c := color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
		if c.A < 16 {
			return
		}
		wt := float64(c.A) / 255.0
		sumR += float64(c.R) * wt
		sumG += float64(c.G) * wt
		sumB += float64(c.B) * wt
		sumW += wt
	}

	const steps = 48
	stepX := max(1, w/steps)
	stepY := max(1, h/steps)
	for x := 0; x < w; x += stepX {
		addSample(x, 0)
		if h > 1 {
			addSample(x, h-1)
		}
	}
	for y := stepY; y < h-1; y += stepY {
		addSample(0, y)
		if w > 1 {
			addSample(w-1, y)
		}
	}
	if sumW < 1e-3 {
		return fallback
	}
	return color.RGBA{
		R: uint8(clampF(math.Round(sumR/sumW), 0, 255)),
		G: uint8(clampF(math.Round(sumG/sumW), 0, 255)),
		B: uint8(clampF(math.Round(sumB/sumW), 0, 255)),
		A: 255,
	}
}

// RenderWallpaperFrame composites src onto an opaque TargetW×TargetH desktop wallpaper frame
// matching WallpaperImageRect exactly, using separable Lanczos-2 / area downscaling and
// Catmull-Rom bicubic upscaling with crisp sub-pixel edge anti-aliasing over spec.Background.
func RenderWallpaperFrame(src image.Image, spec WallpaperSpec) *image.NRGBA {
	targetW := clampInt(spec.TargetW, 1, 16384)
	targetH := clampInt(spec.TargetH, 1, 16384)
	dst := image.NewNRGBA(image.Rect(0, 0, targetW, targetH))
	bgR, bgG, bgB := spec.Background.R, spec.Background.G, spec.Background.B

	if src == nil || src.Bounds().Dx() <= 0 || src.Bounds().Dy() <= 0 {
		fillSolidOpaqueNRGBA(dst, bgR, bgG, bgB)
		return dst
	}

	input := toNRGBA(src)
	sw := input.Bounds().Dx()
	sh := input.Bounds().Dy()
	imgX, imgY, imgW, imgH := WallpaperImageRect(
		float64(sw), float64(sh),
		float64(targetW), float64(targetH),
		spec.Mode, spec.Scale, spec.OffsetX, spec.OffsetY,
	)
	if imgW <= 0 || imgH <= 0 {
		fillSolidOpaqueNRGBA(dst, bgR, bgG, bgB)
		return dst
	}

	scaleX := float64(sw) / imgW
	scaleY := float64(sh) / imgH
	downscale := scaleX > 1.05 || scaleY > 1.05
	exact1to1 := spec.Mode != WallpaperStretch &&
		math.Abs(scaleX-1.0) < 1e-4 && math.Abs(scaleY-1.0) < 1e-4 &&
		math.Abs(imgX-math.Round(imgX)) < 1e-4 && math.Abs(imgY-math.Round(imgY)) < 1e-4
	exactOffX := int(math.Round(imgX))
	exactOffY := int(math.Round(imgY))

	bgRf := float64(bgR) / 255.0
	bgGf := float64(bgG) / 255.0
	bgBf := float64(bgB) / 255.0
	imgRight := imgX + imgW
	imgBottom := imgY + imgH

	parallelExportRows(targetW, targetH, func(y0, y1 int) {
		for oy := y0; oy < y1; oy++ {
			row := dst.Pix[oy*dst.Stride:][:targetW*4]
			oyF := float64(oy)
			covY := clamp01(math.Min(oyF+1.0, imgBottom) - math.Max(oyF, imgY))
			if covY <= 1e-6 {
				for ox := 0; ox < targetW; ox++ {
					di := ox * 4
					row[di+0], row[di+1], row[di+2], row[di+3] = bgR, bgG, bgB, 255
				}
				continue
			}

			sy := (oyF+0.5-imgY)*scaleY - 0.5
			syClamped := clampF(sy, 0, float64(sh-1))

			for ox := 0; ox < targetW; ox++ {
				di := ox * 4
				oxF := float64(ox)
				covX := clamp01(math.Min(oxF+1.0, imgRight) - math.Max(oxF, imgX))
				cov := covX * covY
				if cov <= 1e-6 {
					row[di+0], row[di+1], row[di+2], row[di+3] = bgR, bgG, bgB, 255
					continue
				}

				if exact1to1 {
					sxI := ox - exactOffX
					syI := oy - exactOffY
					if sxI >= 0 && sxI < sw && syI >= 0 && syI < sh {
						si := syI*input.Stride + sxI*4
						sp := input.Pix[si : si+4]
						a := uint32(sp[3])
						if a == 255 {
							row[di+0], row[di+1], row[di+2], row[di+3] = sp[0], sp[1], sp[2], 255
							continue
						}
						inv := 255 - a
						row[di+0] = uint8((uint32(sp[0])*a + uint32(bgR)*inv + 127) / 255)
						row[di+1] = uint8((uint32(sp[1])*a + uint32(bgG)*inv + 127) / 255)
						row[di+2] = uint8((uint32(sp[2])*a + uint32(bgB)*inv + 127) / 255)
						row[di+3] = 255
						continue
					}
				}

				sx := (oxF+0.5-imgX)*scaleX - 0.5
				sxClamped := clampF(sx, 0, float64(sw-1))

				var r, g, b, a float64
				if downscale {
					r, g, b, a = sampleAreaNRGBA(input, sxClamped, syClamped, scaleX, scaleY)
				} else {
					r, g, b, a = sampleCatmullRomNRGBA(input, sxClamped, syClamped)
				}

				effA := clamp01(a * cov)
				if effA >= 0.9995 {
					row[di+0] = uint8(clamp01(r)*255 + 0.5)
					row[di+1] = uint8(clamp01(g)*255 + 0.5)
					row[di+2] = uint8(clamp01(b)*255 + 0.5)
					row[di+3] = 255
					continue
				}
				invA := 1.0 - effA
				row[di+0] = uint8(clamp01(r*effA+bgRf*invA)*255 + 0.5)
				row[di+1] = uint8(clamp01(g*effA+bgGf*invA)*255 + 0.5)
				row[di+2] = uint8(clamp01(b*effA+bgBf*invA)*255 + 0.5)
				row[di+3] = 255
			}
		}
	})
	return dst
}

func fillSolidOpaqueNRGBA(dst *image.NRGBA, r, g, b uint8) {
	w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
	for y := 0; y < h; y++ {
		row := dst.Pix[y*dst.Stride:][:w*4]
		for i := 0; i < len(row); i += 4 {
			row[i+0], row[i+1], row[i+2], row[i+3] = r, g, b, 255
		}
	}
}
