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
	AnnotateEllipse
	AnnotateHighlighter
	AnnotateMosaic
)

// Annotation stores one vector or regional annotation in normalized [0..1] full oriented-image coordinates.
type Annotation struct {
	Kind   AnnotateKind
	X0, Y0 float64      // Start point in [0..1] of oriented image
	X1, Y1 float64      // End point in [0..1] of oriented image
	Color  color.NRGBA  // Ink color
	Width  float64      // Stroke thickness in normalized units (or mosaic block scale)
	Points [][2]float64 // Freehand polyline for highlighter strokes
}

// MoveBy shifts an annotation by (dx, dy) in normalized [0..1] oriented coordinates, clamped cleanly.
func (a *Annotation) MoveBy(dx, dy float64) {
	minX := math.Min(a.X0, a.X1)
	maxX := math.Max(a.X0, a.X1)
	minY := math.Min(a.Y0, a.Y1)
	maxY := math.Max(a.Y0, a.Y1)
	if len(a.Points) > 0 {
		for _, pt := range a.Points {
			minX = math.Min(minX, pt[0])
			maxX = math.Max(maxX, pt[0])
			minY = math.Min(minY, pt[1])
			maxY = math.Max(maxY, pt[1])
		}
	}
	if minX+dx < 0 {
		dx = -minX
	}
	if maxX+dx > 1 {
		dx = 1 - maxX
	}
	if minY+dy < 0 {
		dy = -minY
	}
	if maxY+dy > 1 {
		dy = 1 - maxY
	}
	a.X0 += dx
	a.X1 += dx
	a.Y0 += dy
	a.Y1 += dy
	for i := range a.Points {
		a.Points[i][0] += dx
		a.Points[i][1] += dy
	}
}

// AnnotationStack manages non-destructive annotations with full snapshot Undo/Redo history.
type AnnotationStack struct {
	Items   []Annotation
	history [][]Annotation
	future  [][]Annotation
}

func cloneAnnotations(src []Annotation) []Annotation {
	if len(src) == 0 {
		return nil
	}
	out := make([]Annotation, len(src))
	for i, a := range src {
		out[i] = a
		if len(a.Points) > 0 {
			pts := make([][2]float64, len(a.Points))
			copy(pts, a.Points)
			out[i].Points = pts
		}
	}
	return out
}

// RecordSnapshot saves current Items onto the undo stack before an interactive mutation (move/delete/clear).
func (s *AnnotationStack) RecordSnapshot() {
	s.history = append(s.history, cloneAnnotations(s.Items))
	if len(s.history) > 64 {
		s.history = s.history[1:]
	}
	s.future = nil
}

// Push appends a completed annotation and records undo history.
func (s *AnnotationStack) Push(a Annotation) {
	s.RecordSnapshot()
	s.Items = append(s.Items, a)
}

// DeleteAt removes annotation at idx with full Undo support.
func (s *AnnotationStack) DeleteAt(idx int) bool {
	if idx < 0 || idx >= len(s.Items) {
		return false
	}
	s.RecordSnapshot()
	s.Items = append(s.Items[:idx], s.Items[idx+1:]...)
	return true
}

// Undo reverts the most recent annotation change.
func (s *AnnotationStack) Undo() bool {
	if len(s.history) == 0 {
		return false
	}
	s.future = append(s.future, cloneAnnotations(s.Items))
	last := s.history[len(s.history)-1]
	s.history = s.history[:len(s.history)-1]
	s.Items = last
	return true
}

// Redo restores the most recently undone annotation state.
func (s *AnnotationStack) Redo() bool {
	if len(s.future) == 0 {
		return false
	}
	s.history = append(s.history, cloneAnnotations(s.Items))
	next := s.future[len(s.future)-1]
	s.future = s.future[:len(s.future)-1]
	s.Items = next
	return true
}

// Clear removes all annotations (recording Undo if non-empty).
func (s *AnnotationStack) Clear() {
	if len(s.Items) > 0 {
		s.RecordSnapshot()
	}
	s.Items = nil
}

// ResetHard wipes all items and history (used when closing image).
func (s *AnnotationStack) ResetHard() {
	s.Items = nil
	s.history = nil
	s.future = nil
}

// Clone returns an independent deep copy of the stack for per-image session persistence.
func (s *AnnotationStack) Clone() AnnotationStack {
	return AnnotationStack{
		Items: cloneAnnotations(s.Items),
	}
}

// RasterizeAnnotations composites all annotations onto dst, transforming normalized
// full-oriented coordinates into the cropped output pixel rectangle.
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
			mult := 2.2
			if a.Width > 0 {
				mult = a.Width * 250.0
			}
			block := max(int(math.Round(baseScale*0.008*mult)), 8)
			applyMosaic(dst, int(x0), int(y0), int(x1), int(y1), block)

		case AnnotateRect:
			x0, y0 := toPX(math.Min(a.X0, a.X1), math.Min(a.Y0, a.Y1))
			x1, y1 := toPX(math.Max(a.X0, a.X1), math.Max(a.Y0, a.Y1))
			drawThickSegment(dst, x0, y0, x1, y0, strokePx, a.Color)
			drawThickSegment(dst, x1, y0, x1, y1, strokePx, a.Color)
			drawThickSegment(dst, x1, y1, x0, y1, strokePx, a.Color)
			drawThickSegment(dst, x0, y1, x0, y0, strokePx, a.Color)

		case AnnotateEllipse:
			x0, y0 := toPX(math.Min(a.X0, a.X1), math.Min(a.Y0, a.Y1))
			x1, y1 := toPX(math.Max(a.X0, a.X1), math.Max(a.Y0, a.Y1))
			drawThickEllipse(dst, x0, y0, x1, y1, strokePx, a.Color)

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

func drawThickEllipse(dst *image.NRGBA, x0, y0, x1, y1, width float64, col color.NRGBA) {
	cx := (x0 + x1) * 0.5
	cy := (y0 + y1) * 0.5
	rx := (x1 - x0) * 0.5
	ry := (y1 - y0) * 0.5
	if rx < 1 || ry < 1 {
		return
	}
	const segs = 72
	prevX := cx + rx
	prevY := cy
	for i := 1; i <= segs; i++ {
		ang := (float64(i) / float64(segs)) * 2.0 * math.Pi
		nx := cx + rx*math.Cos(ang)
		ny := cy + ry*math.Sin(ang)
		drawThickSegment(dst, prevX, prevY, nx, ny, width, col)
		prevX, prevY = nx, ny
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
