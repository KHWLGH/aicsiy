//go:build ignore

package main

import (
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
)

const size = 1024

func sdRoundRect(px, py, hx, hy, r float64) float64 {
	qx := math.Abs(px) - hx + r
	qy := math.Abs(py) - hy + r
	out := math.Hypot(math.Max(qx, 0), math.Max(qy, 0))
	in := math.Min(math.Max(qx, qy), 0)
	return out + in - r
}

func smoothstep(e0, e1, x float64) float64 {
	t := math.Max(0, math.Min(1, (x-e0)/(e1-e0)))
	return t * t * (3 - 2*t)
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func main() {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	cx, cy := float64(size)/2.0, float64(size)/2.0

	// Tilted backlight plate transform (-6.5 deg)
	ang := -6.5 * math.Pi / 180.0
	cosA, sinA := math.Cos(ang), math.Sin(ang)

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			px := float64(x) + 0.5 - cx
			py := float64(y) + 0.5 - cy

			// 1. Base rounded square container (transparent outside!)
			dBase := sdRoundRect(px, py, 444, 444, 196)
			baseCov := 1.0 - smoothstep(-1.2, 1.2, dBase)
			if baseCov <= 0.0005 {
				continue
			}

			// Obsidian dark graphite base gradient
			ny := (py + 444) / 888.0
			nx := (px + 444) / 888.0
			r := lerp(0.115, 0.048, ny)
			g := lerp(0.125, 0.054, ny)
			b := lerp(0.155, 0.070, ny)

			// 2. Tilted self-emitting ice-cyan backlight plate
			bx := px + 68
			by := py + 62
			rbx := bx*cosA - by*sinA
			rby := bx*sinA + by*cosA
			dBack := sdRoundRect(rbx, rby, 240, 240, 54)

			// Soft volumetric ambient cyan bloom around the backlight plate
			if dBack < 220 {
				bloom := math.Exp(-math.Max(dBack, 0) / 58.0)
				r += 0.14 * bloom
				g += 0.52 * bloom
				b += 0.68 * bloom
			}

			// Direct bright cyan backlight panel body + radiant top-left edge
			backCov := 1.0 - smoothstep(-1.5, 1.5, dBack)
			if backCov > 0 {
				tGrad := clamp01((rbx + rby + 420) / 840.0)
				// Intense luminous ice-white-cyan top-left fading to rich azure
				edgeBoost := 1.0 - smoothstep(0, 42, -dBack)
				br := lerp(0.76, 0.12, tGrad) + 0.24*edgeBoost
				bg := lerp(0.96, 0.66, tGrad) + 0.08*edgeBoost
				bb := lerp(1.00, 0.94, tGrad)
				r = lerp(r, clamp01(br), backCov)
				g = lerp(g, clamp01(bg), backCov)
				b = lerp(b, clamp01(bb), backCov)
			}

			// 3. Front deep smoked neutral-density frosted glass square (offset bottom-right)
			fx := px - 56
			fy := py - 56
			dFront := sdRoundRect(fx, fy, 250, 250, 62)

			// Soft cast shadow behind front smoked glass
			if dFront > -10 && dFront < 72 {
				sh := math.Exp(-math.Max(dFront, 0)/24.0) * 0.45
				r *= (1.0 - sh)
				g *= (1.0 - sh)
				b *= (1.0 - sh)
			}

			frontCov := 1.0 - smoothstep(-1.5, 1.5, dFront)
			if frontCov > 0 {
				// Frosted transmission: attenuate & soften backlight bleeding through the smoked glass
				frostR := r*0.32 + 0.095
				frostG := g*0.36 + 0.105
				frostB := b*0.42 + 0.130

				// Subtle diagonal sheen across smoked glass face
				sheen := math.Max(0, 1.0-math.Abs((fx+fy+120)/280.0)) * 0.075
				frostR += sheen
				frostG += sheen * 1.15
				frostB += sheen * 1.3

				// Crisp luminous rim bevel (stronger along top-left catching the cyan backlight)
				rimDist := math.Abs(dFront + 2.5)
				rimMask := 1.0 - smoothstep(0, 4.5, rimDist)
				topLeftBias := clamp01(0.75 - (fx+fy)/520.0)
				frostR += rimMask * (0.14 + 0.36*topLeftBias)
				frostG += rimMask * (0.24 + 0.50*topLeftBias)
				frostB += rimMask * (0.30 + 0.56*topLeftBias)

				r = lerp(r, frostR, frontCov*0.92)
				g = lerp(g, frostG, frontCov*0.92)
				b = lerp(b, frostB, frontCov*0.92)
			}

			// 4. Subtle outer obsidian container specular hairline rim
			baseRim := 1.0 - smoothstep(0, 4.0, math.Abs(dBase+3.0))
			rimBias := clamp01(0.65 - (nx+ny)*0.35)
			r += baseRim * 0.16 * rimBias
			g += baseRim * 0.18 * rimBias
			b += baseRim * 0.22 * rimBias

			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(math.Round(clamp01(r) * 255)),
				G: uint8(math.Round(clamp01(g) * 255)),
				B: uint8(math.Round(clamp01(b) * 255)),
				A: uint8(math.Round(clamp01(baseCov) * 255)),
			})
		}
	}

	outPath := filepath.Join("resources", "icon.png")
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		log.Fatal(err)
	}
	f, err := os.Create(outPath)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		log.Fatal(err)
	}
	log.Printf("Generated %s (%dx%d)", outPath, size, size)
}
