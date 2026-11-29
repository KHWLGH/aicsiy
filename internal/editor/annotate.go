package editor

import (
	"image"
	"image/color"
	"math"
)

// AnnotateKind identifies a lightweight non-destructive annotation tool (CleanShot X inspired).
type AnnotateKind uint8

const (
	AnnotateArrow AnnotateKind = iota
	AnnotateRect
	AnnotateHighlighter
	AnnotateMosaic
)

// Annotation stores one vector or regional annotation in normalized [0..1] oriented-image coordinates.
type Annotation struct {
	Kind   AnnotateKind
	X0, Y0 float64 // Start point in [0..1]
	X1, Y1 float64 // End point in [0..1]
	Color  color.NRGBA
	Width  float64 // Stroke thickness in normalized units (fraction of min(w,h), e.g. 0.008)
	Points [][2]float64 // Freehand polyline for highlighter strokes
}

// AnnotationStack manages non-destructive annotations with full Undo/Redo history.
type AnnotationStack struct {
	Items  []Annotation
	undone []Annotation
}

// Push appends a completed annotation and clears the redo stack.
func (s *AnnotationStack) Push(a Annotation) {
	s.Items = append(s.Items, a)
	s.undone = nil
}

// Undo pops the most recent annotation onto the redo stack.
func (s *AnnotationStack) Undo() bool {
	if len(s.Items) == 0 {
		return false
	}
	last := s.Items[len(s.Items)-1]
	s.Items = s.Items[:len(s.Items)-1]
	s.undone = append(s.undone, last)
	return true
}

// Redo restores the most recently undone annotation.
func (s *AnnotationStack) Redo() bool {
	if len(s.undone) == 0 {
		return false
	}
	last := s.undone[len(s.undone)-1]
	s.undone = s.undone[:len(s.undone)-1]
	s.Items = append(s.Items, last)
	return true
}

// Clear removes all annotations and undo history.
func (s *AnnotationStack) Clear() {
	s.Items = nil
	s.undone = nil
}

// RasterizeAnnotations composites all annotations onto dst, transforming normalized
// full-image coordinates into the cropped output pixel rectangle.
func RasterizeAnnotations(dst *image.NRGBA, crop CropRect, items []Annotation) {
	if dst == nil || len(items) == 0 {
		return
	}
	w := float64(dst.Bounds().Dx())
	h := float64(dst.Bounds().Dy())
	if w <= 0 || h <= 0 {
		return
	}

	cw := crop.Width()
	ch := crop.Height()
	toPX := func(nx, ny float64) (float64, float64) {
		return ((nx - crop.Left) / cw) * w, ((ny - crop.Top) / ch) * h
	}
	baseScale := math.Min(w/cw, h/ch)

	for _, a := range items {
		strokePx := math.Max(2.0, a.Width*baseScale)
		switch a.Kind {
		case AnnotateMosaic:
			x0, y0 := toPX(math.Min(a.X0, a.X1), math.Min(a.Y0, a.Y1))
			x1, y1 := toPX(math.Max(a.X0, a.X1), math.Max(a.Y0, a.Y1))
			block := max(int(math.Round(baseScale*0.018)), 8)
			applyMosaic(dst, int(x0), int(y0), int(x1), int(y1), block)

		case AnnotateRect:
			x0, y0 := toPX(math.Min(a.X0, a.X1), math.Min(a.Y0, a.Y1))
			x1, y1 := toPX(math.Max(a.X0, a.X1), math.Max(a.Y0, a.Y1))
			drawThickSegment(dst, x0, y0, x1, y0, strokePx, a.Color)
			drawThickSegment(dst, x1, y0, x1, y1, strokePx, a.Color)
			drawThickSegment(dst, x1, y1, x0, y1, strokePx, a.Color)
			drawThickSegment(dst, x0, y1, x0, y0, strokePx, a.Color)

		case AnnotateArrow:
			x0, y0 := toPX(a.X0, a.Y0)
			x1, y1 := toPX(a.X1, a.Y1)
			drawThickSegment(dst, x0, y0, x1, y1, strokePx, a.Color)
			ang := math.Atan2(y1-y0, x1-x0)
			headLen := math.Max(14.0, strokePx*4.2)
			for _, delta := range []float64{2.62, -2.62} {
				hx := x1 + headLen*math.Cos(ang+delta)
				hy := y1 + headLen*math.Sin(ang+delta)
				drawThickSegment(dst, x1, y1, hx, hy, strokePx, a.Color)
			}

		case AnnotateHighlighter:
			hl := a.Color
			if hl.A == 255 {
				hl.A = 115
			}
			hlWidth := math.Max(10.0, strokePx*2.6)
			if len(a.Points) >= 2 {
				for i := 1; i < len(a.Points); i++ {
					px0, py0 := toPX(a.Points[i-1][0], a.Points[i-1][1])
					px1, py1 := toPX(a.Points[i][0], a.Points[i][1])
					drawThickSegment(dst, px0, py0, px1, py1, hlWidth, hl)
				}
			} else {
				x0, y0 := toPX(a.X0, a.Y0)
				x1, y1 := toPX(a.X1, a.Y1)
				drawThickSegment(dst, x0, y0, x1, y1, hlWidth, hl)
			}
		}
	}
}

func applyMosaic(dst *image.NRGBA, x0, y0, x1, y1, block int) {
	b := dst.Bounds()
	x0 = max(x0, b.Min.X)
	y0 = max(y0, b.Min.Y)
	x1 = min(x1, b.Max.X)
	y1 = min(y1, b.Max.Y)
	if x1 <= x0 || y1 <= y0 || block < 2 {
		return
	}
	for by := y0; by < y1; by += block {
		ye := min(by+block, y1)
		for bx := x0; bx < x1; bx += block {
			xe := min(bx+block, x1)
			var sr, sg, sb, sa, cnt int64
			for y := by; y < ye; y++ {
				for x := bx; x < xe; x++ {
					c := dst.NRGBAAt(x, y)
					sr += int64(c.R)
					sg += int64(c.G)
					sb += int64(c.B)
					sa += int64(c.A)
					cnt++
				}
			}
			if cnt == 0 {
				continue
			}
			avg := color.NRGBA{
				R: uint8(sr / cnt),
				G: uint8(sg / cnt),
				B: uint8(sb / cnt),
				A: uint8(sa / cnt),
			}
			for y := by; y < ye; y++ {
				for x := bx; x < xe; x++ {
					dst.SetNRGBA(x, y, avg)
				}
			}
		}
	}
}

func drawThickSegment(dst *image.NRGBA, x0, y0, x1, y1, width float64, col color.NRGBA) {
	b := dst.Bounds()
	rad := width / 2.0
	minX := max(b.Min.X, int(math.Floor(math.Min(x0, x1)-rad-1)))
	maxX := min(b.Max.X-1, int(math.Ceil(math.Max(x0, x1)+rad+1)))
	minY := max(b.Min.Y, int(math.Floor(math.Min(y0, y1)-rad-1)))
	maxY := min(b.Max.Y-1, int(math.Ceil(math.Max(y0, y1)+rad+1)))

	dx, dy := x1-x0, y1-y0
	len2 := dx*dx + dy*dy

	for y := minY; y <= maxY; y++ {
		py := float64(y) + 0.5
		for x := minX; x <= maxX; x++ {
			px := float64(x) + 0.5
			var dist float64
			if len2 < 1e-6 {
				dist = math.Hypot(px-x0, py-y0)
			} else {
				t := clamp01(((px-x0)*dx + (py-y0)*dy) / len2)
				cx := x0 + t*dx
				cy := y0 + t*dy
				dist = math.Hypot(px-cx, py-cy)
			}
			// Smooth 1px anti-aliased edge coverage
			cov := clamp01(rad + 0.5 - dist)
			if cov <= 0 {
				continue
			}
			alpha := (float64(col.A) / 255.0) * cov
			blendPixel(dst, x, y, col.R, col.G, col.B, alpha)
		}
	}
}

func blendPixel(dst *image.NRGBA, x, y int, r, g, b uint8, a float64) {
	if a <= 0 {
		return
	}
	cur := dst.NRGBAAt(x, y)
	inv := 1.0 - a
	outR := uint8(math.Round(float64(r)*a + float64(cur.R)*inv))
	outG := uint8(math.Round(float64(g)*a + float64(cur.G)*inv))
	outB := uint8(math.Round(float64(b)*a + float64(cur.B)*inv))
	outA := uint8(math.Round(clamp01(a+float64(cur.A)/255.0*inv) * 255.0))
	dst.SetNRGBA(x, y, color.NRGBA{R: outR, G: outG, B: outB, A: outA})
}
