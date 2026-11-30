package editor

import (
	"fmt"
	"image"
	"image/color"
	"math"

	"github.com/egoist/mygo/ui"
)

// AnnotateKind identifies a CleanShot X / Apple Markup inspired non-destructive annotation tool.
type AnnotateKind uint8

const (
	AnnotateSelect      AnnotateKind = iota // Pointer tool: select, drag-move, or drag handles to resize
	AnnotateArrow                           // Tapered directional arrow
	AnnotateLine                            // Straight geometric line (Shift snaps to 45° increments)
	AnnotateRect                            // Rounded rectangle (Shift snaps to square)
	AnnotateEllipse                         // Smooth ellipse / circle (Shift snaps to circle)
	AnnotatePen                             // Smooth opaque freehand ink stroke
	AnnotateHighlighter                     // Translucent wide chisel highlighter stroke
	AnnotateStep                            // Auto-incrementing numbered step badge (1, 2, 3...)
	AnnotateText                            // Crisp inline text label (full Unicode / CJK support)
	AnnotateMosaic                          // Real pixel-sampled privacy mosaic
)

// TextStyle controls the visual presentation of an AnnotateText callout.
type TextStyle uint8

const (
	TextStyleBadge     TextStyle = iota // Dark smoked rounded callout card + colored border
	TextStyleSolid                      // Solid accent-colored tag pill + high-contrast text
	TextStyleOutline                    // Pure floating text with contrasting outline halo & drop shadow
	TextStyleHighlight                  // Soft translucent color-tinted ribbon behind crisp text
	TextStylePlain                      // Pure floating text with zero background, zero border, and zero halo
)

// TextFont selects the font family of an AnnotateText callout.
type TextFont uint8

const (
	TextFontSans  TextFont = iota // Clean system sans-serif
	TextFontSerif                 // Classic editorial serif
	TextFontMono                  // Technical monospace
)

// ShapeFill controls interior fill for Rectangle and Ellipse annotations.
type ShapeFill uint8

const (
	ShapeFillNone  ShapeFill = iota // Crisp outline only
	ShapeFillSoft                   // Translucent 22% fill + crisp outline
	ShapeFillSolid                  // Solid opaque fill (ideal for redaction / masking)
)

// Annotation stores one vector, text, step, or mosaic annotation in normalized [0..1] full oriented-image coordinates.
type Annotation struct {
	Kind      AnnotateKind
	X0, Y0    float64      // Start / anchor point in [0..1] of oriented image
	X1, Y1    float64      // End point in [0..1] of oriented image
	Color     color.NRGBA  // Primary ink / badge color
	Width     float64      // Normalized stroke thickness (e.g. 0.0045=S, 0.008=M, 0.013=L)
	Points    [][2]float64 // Freehand polyline for Pen & Highlighter
	Text      string       // Label content for AnnotateText
	StepNum   int          // Badge index (1, 2, 3...) for AnnotateStep
	TextStyle TextStyle    // Visual callout style for AnnotateText
	TextFont  TextFont     // Font family for AnnotateText
	TextScale float64      // Normalized font height relative to image base (0 defaults from Width)
	Bold      bool         // Bold typography weight for AnnotateText
	Italic    bool         // Italic typography style for AnnotateText
	Underline bool         // Underline decoration for AnnotateText
	FillMode  ShapeFill    // Interior fill mode for Rect & Ellipse
	Opacity   float64      // Opacity in [0.15..1.0]; 0 defaults to 1.0
}

// EffectiveOpacity returns the active opacity multiplier in [0.15..1.0].
func (a Annotation) EffectiveOpacity() float32 {
	if a.Opacity <= 0 {
		return 1.0
	}
	return float32(clampF(a.Opacity, 0.15, 1.0))
}

// EffectiveTextScale returns the normalized font height relative to min(imgW, imgH).
func (a Annotation) EffectiveTextScale() float64 {
	if a.TextScale > 0.005 {
		return clampF(a.TextScale, 0.014, 0.14)
	}
	switch {
	case a.Width > 0 && a.Width <= 0.0055:
		return 0.025
	case a.Width >= 0.011:
		return 0.050
	default:
		return 0.036
	}
}

// TextFontFamily returns the CSS/MyGo font family name for a.TextFont.
func (a Annotation) TextFontFamily() string {
	switch a.TextFont {
	case TextFontSerif:
		return "Georgia"
	case TextFontMono:
		return "monospace"
	default:
		return ""
	}
}

// IsBrightColor reports whether c has high perceptual luminance (> 186/255).
func IsBrightColor(c color.NRGBA) bool {
	return int(c.R)*299+int(c.G)*587+int(c.B)*114 > 186000
}

// BuildAnnotationTextSpan constructs the exact ui.Span shared between hit-testing,
// inline editing, live GPU stage painting, and high-res export rasterization.
func BuildAnnotationTextSpan(ann Annotation, fontSize float32) ui.Span {
	effA := ann.EffectiveOpacity() * (float32(ann.Color.A) / 255.0)
	if ann.Color.A == 0 {
		effA = ann.EffectiveOpacity()
	}
	txtCol := ui.RGBA(ann.Color.R, ann.Color.G, ann.Color.B, effA)
	weight := 500
	if ann.Bold || ann.TextStyle == TextStyleSolid {
		weight = 700
	}
	var sh ui.TextShadow
	switch ann.TextStyle {
	case TextStyleSolid:
		if IsBrightColor(ann.Color) {
			txtCol = ui.RGBA(18, 20, 26, effA)
		} else {
			txtCol = ui.RGBA(255, 255, 255, effA)
		}
	case TextStyleOutline:
		if IsBrightColor(ann.Color) {
			sh = ui.NewTextShadow(0, max(fontSize*0.06, 1), max(fontSize*0.18, 2.5), ui.RGBA(0, 0, 0, 0.78*effA))
		} else {
			sh = ui.NewTextShadow(0, max(fontSize*0.05, 1), max(fontSize*0.16, 2.5), ui.RGBA(255, 255, 255, 0.72*effA))
		}
	case TextStyleHighlight:
		if IsBrightColor(ann.Color) {
			txtCol = ui.RGBA(255, 255, 255, effA)
		} else {
			txtCol = ui.RGBA(248, 250, 252, effA)
		}
	case TextStylePlain:
		// Keep exact pure ink color with zero shadow or halo
	}
	return ui.Span{
		Text:      ann.Text,
		Font:      ann.TextFontFamily(),
		Size:      fontSize,
		Weight:    weight,
		Italic:    ann.Italic,
		Underline: ann.Underline,
		Color:     txtCol,
		Shadow:    sh,
	}
}

// AnnotationTextMetrics computes the exact outer bounding box, glyph origin, and corner radius
// for a text annotation of measured text size (tw, th) anchored at (tx, ty).
func AnnotationTextMetrics(tw, th, tx, ty, fontSize float32, style TextStyle) (bgRect ui.Rect, textX, textY, radius float32) {
	padX, padY := fontSize*0.48, fontSize*0.24
	if style == TextStyleOutline || style == TextStylePlain {
		padX, padY = fontSize*0.12, fontSize*0.08
	}
	bgRect = ui.Rect{X: tx, Y: ty, W: tw + padX*2, H: th + padY*2}
	textX = tx + padX
	textY = ty + padY
	radius = min(fontSize*0.42, bgRect.H*0.32)
	return
}

// BoundsNorm returns the normalized [minX, minY, maxX, maxY] bounding box of an annotation.
func (a *Annotation) BoundsNorm() (minX, minY, maxX, maxY float64) {
	switch a.Kind {
	case AnnotateStep:
		r := math.Max(a.Width*2.2, 0.018)
		return a.X0 - r, a.Y0 - r, a.X0 + r, a.Y0 + r
	case AnnotateText:
		// Fallback normalized bounds estimate (stage UI uses exact MeasureText via AnnotationTextMetrics)
		h := a.EffectiveTextScale()
		runes := max(len([]rune(a.Text)), 2)
		w := float64(runes) * h * 0.72
		return a.X0, a.Y0, math.Min(1, a.X0+w), math.Min(1, a.Y0+h*1.45)
	case AnnotatePen, AnnotateHighlighter:
		if len(a.Points) > 0 {
			minX, maxX = a.Points[0][0], a.Points[0][0]
			minY, maxY = a.Points[0][1], a.Points[0][1]
			for _, pt := range a.Points[1:] {
				minX = math.Min(minX, pt[0])
				maxX = math.Max(maxX, pt[0])
				minY = math.Min(minY, pt[1])
				maxY = math.Max(maxY, pt[1])
			}
			return minX, minY, maxX, maxY
		}
	}
	return math.Min(a.X0, a.X1), math.Min(a.Y0, a.Y1), math.Max(a.X0, a.X1), math.Max(a.Y0, a.Y1)
}

// MoveBy shifts an annotation by (dx, dy) in normalized [0..1] oriented coordinates, clamped cleanly.
func (a *Annotation) MoveBy(dx, dy float64) {
	minX, minY, maxX, maxY := a.BoundsNorm()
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

// SnapLine45 snaps (x1, y1) relative to (x0, y0) to the nearest 45° angle in screen pixel space.
func SnapLine45(x0, y0, x1, y1 float32) (float32, float32) {
	dx := float64(x1 - x0)
	dy := float64(y1 - y0)
	dist := math.Hypot(dx, dy)
	if dist < 1e-3 {
		return x1, y1
	}
	ang := math.Atan2(dy, dx)
	step := math.Pi / 4.0
	snapped := math.Round(ang/step) * step
	return x0 + float32(dist*math.Cos(snapped)), y0 + float32(dist*math.Sin(snapped))
}

// SnapSquareBox constrains (x1, y1) relative to (x0, y0) so |x1-x0| == |y1-y0| in screen space.
func SnapSquareBox(x0, y0, x1, y1 float32) (float32, float32) {
	dx := x1 - x0
	dy := y1 - y0
	side := max(float32(math.Abs(float64(dx))), float32(math.Abs(float64(dy))))
	var sx, sy float32 = 1, 1
	if dx < 0 {
		sx = -1
	}
	if dy < 0 {
		sy = -1
	}
	return x0 + sx*side, y0 + sy*side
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

// NextStepNumber returns the next sequential step counter (1, 2, 3...).
func (s *AnnotationStack) NextStepNumber() int {
	maxStep := 0
	for _, it := range s.Items {
		if it.Kind == AnnotateStep && it.StepNum > maxStep {
			maxStep = it.StepNum
		}
	}
	return maxStep + 1
}

// RecordSnapshot saves current Items onto the undo stack before an interactive mutation.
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

// BringToFront moves annotation at idx to the topmost z-order slot and returns its new index.
func (s *AnnotationStack) BringToFront(idx int) int {
	if idx < 0 || idx >= len(s.Items)-1 {
		return idx
	}
	s.RecordSnapshot()
	it := s.Items[idx]
	copy(s.Items[idx:], s.Items[idx+1:])
	s.Items[len(s.Items)-1] = it
	return len(s.Items) - 1
}

// SendToBack moves annotation at idx to the bottommost z-order slot and returns its new index.
func (s *AnnotationStack) SendToBack(idx int) int {
	if idx <= 0 || idx >= len(s.Items) {
		return idx
	}
	s.RecordSnapshot()
	it := s.Items[idx]
	copy(s.Items[1:idx+1], s.Items[:idx])
	s.Items[0] = it
	return 0
}

// DuplicateAt clones annotation at idx, nudges it slightly, and returns the new item's index.
func (s *AnnotationStack) DuplicateAt(idx int) int {
	if idx < 0 || idx >= len(s.Items) {
		return -1
	}
	s.RecordSnapshot()
	cp := s.Items[idx]
	if len(cp.Points) > 0 {
		pts := make([][2]float64, len(cp.Points))
		copy(pts, cp.Points)
		cp.Points = pts
	}
	if cp.Kind == AnnotateStep {
		cp.StepNum = s.NextStepNumber()
	}
	cp.MoveBy(0.025, 0.025)
	s.Items = append(s.Items, cp)
	return len(s.Items) - 1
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

// PaintVectorAnnotation draws any non-mosaic Annotation using MyGo's native Painter (shared identically
// between the 120Hz live GPU stage and high-resolution CPU export!).
func PaintVectorAnnotation(p *ui.Painter, box ui.Rect, visCrop CropRect, ann Annotation) {
	cw := visCrop.Width()
	ch := visCrop.Height()
	if cw <= 0 || ch <= 0 || box.W <= 1 || box.H <= 1 {
		return
	}
	toScr := func(nx, ny float64) (float32, float32) {
		tx := (nx - visCrop.Left) / cw
		ty := (ny - visCrop.Top) / ch
		return box.X + float32(tx)*box.W, box.Y + float32(ty)*box.H
	}
	base := float32(math.Min(float64(box.W)/cw, float64(box.H)/ch))
	strokeW := max(float32(ann.Width)*base, 1.2)
	effA := ann.EffectiveOpacity() * (float32(ann.Color.A) / 255.0)
	if ann.Color.A == 0 {
		effA = ann.EffectiveOpacity()
	}
	col := ui.RGBA(ann.Color.R, ann.Color.G, ann.Color.B, effA)
	shadowCol := ui.RGBA(0, 0, 0, 0.28*effA)

	x0, y0 := toScr(math.Min(ann.X0, ann.X1), math.Min(ann.Y0, ann.Y1))
	x1, y1 := toScr(math.Max(ann.X0, ann.X1), math.Max(ann.Y0, ann.Y1))

	switch ann.Kind {
	case AnnotateRect:
		rect := ui.Rect{X: x0, Y: y0, W: max(x1-x0, 1), H: max(y1-y0, 1)}
		rad := min(float32(6), min(rect.W, rect.H)*0.2)
		switch ann.FillMode {
		case ShapeFillSoft:
			p.Fill(rect, ui.RGBA(ann.Color.R, ann.Color.G, ann.Color.B, 0.22*effA), rad)
			p.Stroke(ui.Rect{X: rect.X, Y: rect.Y + 1, W: rect.W, H: rect.H}, shadowCol, rad, strokeW+1)
			p.Stroke(rect, col, rad, strokeW)
		case ShapeFillSolid:
			p.Fill(rect, col, rad)
		default:
			p.Stroke(ui.Rect{X: rect.X, Y: rect.Y + 1, W: rect.W, H: rect.H}, shadowCol, rad, strokeW+1)
			p.Stroke(rect, col, rad, strokeW)
		}

	case AnnotateEllipse:
		cx := (x0 + x1) * 0.5
		cy := (y0 + y1) * 0.5
		rx := max((x1-x0)*0.5, 1)
		ry := max((y1-y0)*0.5, 1)
		buildEllipse := func(offY float32) *ui.Path {
			ep := &ui.Path{}
			const segs = 64
			for i := 0; i <= segs; i++ {
				ang := (float64(i) / float64(segs)) * 2.0 * math.Pi
				px := cx + rx*float32(math.Cos(ang))
				py := cy + offY + ry*float32(math.Sin(ang))
				if i == 0 {
					ep.MoveTo(px, py)
				} else {
					ep.LineTo(px, py)
				}
			}
			ep.Close()
			return ep
		}
		switch ann.FillMode {
		case ShapeFillSoft:
			p.FillPath(buildEllipse(0), ui.RGBA(ann.Color.R, ann.Color.G, ann.Color.B, 0.22*effA))
			p.StrokePath(buildEllipse(1), strokeW+1, shadowCol)
			p.StrokePath(buildEllipse(0), strokeW, col)
		case ShapeFillSolid:
			p.FillPath(buildEllipse(0), col)
		default:
			p.StrokePath(buildEllipse(1), strokeW+1, shadowCol)
			p.StrokePath(buildEllipse(0), strokeW, col)
		}

	case AnnotateLine:
		ax0, ay0 := toScr(ann.X0, ann.Y0)
		ax1, ay1 := toScr(ann.X1, ann.Y1)
		sh := (&ui.Path{}).MoveTo(ax0, ay0+1).LineTo(ax1, ay1+1).Cap(ui.RoundCap)
		ln := (&ui.Path{}).MoveTo(ax0, ay0).LineTo(ax1, ay1).Cap(ui.RoundCap)
		p.StrokePath(sh, strokeW+1, shadowCol)
		p.StrokePath(ln, strokeW, col)

	case AnnotateArrow:
		ax0, ay0 := toScr(ann.X0, ann.Y0)
		ax1, ay1 := toScr(ann.X1, ann.Y1)
		ang := math.Atan2(float64(ay1-ay0), float64(ax1-ax0))
		headLen := math.Max(float64(strokeW)*4.2, float64(base)*0.014)
		hx0 := ax1 + float32(headLen*math.Cos(ang+2.60))
		hy0 := ay1 + float32(headLen*math.Sin(ang+2.60))
		hx1 := ax1 + float32(headLen*math.Cos(ang-2.60))
		hy1 := ay1 + float32(headLen*math.Sin(ang-2.60))

		shShaft := (&ui.Path{}).MoveTo(ax0, ay0+1).LineTo(ax1, ay1+1).Cap(ui.RoundCap)
		shHead := (&ui.Path{}).MoveTo(hx0, hy0+1).LineTo(ax1, ay1+1).LineTo(hx1, hy1+1).Cap(ui.RoundCap).Join(ui.RoundJoin)
		p.StrokePath(shShaft, strokeW+1, shadowCol)
		p.StrokePath(shHead, strokeW+1, shadowCol)

		shaft := (&ui.Path{}).MoveTo(ax0, ay0).LineTo(ax1, ay1).Cap(ui.RoundCap)
		head := (&ui.Path{}).MoveTo(hx0, hy0).LineTo(ax1, ay1).LineTo(hx1, hy1).Cap(ui.RoundCap).Join(ui.RoundJoin)
		p.StrokePath(shaft, strokeW, col)
		p.StrokePath(head, strokeW, col)

	case AnnotatePen:
		if len(ann.Points) >= 2 {
			path := (&ui.Path{}).Cap(ui.RoundCap).Join(ui.RoundJoin)
			sh := (&ui.Path{}).Cap(ui.RoundCap).Join(ui.RoundJoin)
			for i, pt := range ann.Points {
				px, py := toScr(pt[0], pt[1])
				if i == 0 {
					path.MoveTo(px, py)
					sh.MoveTo(px, py+1)
				} else {
					path.LineTo(px, py)
					sh.LineTo(px, py+1)
				}
			}
			p.StrokePath(sh, strokeW+1, shadowCol)
			p.StrokePath(path, strokeW, col)
		} else {
			ax0, ay0 := toScr(ann.X0, ann.Y0)
			p.Fill(ui.Rect{X: ax0 - strokeW*0.5, Y: ay0 - strokeW*0.5, W: strokeW, H: strokeW}, col, strokeW*0.5)
		}

	case AnnotateHighlighter:
		hlCol := ui.RGBA(ann.Color.R, ann.Color.G, ann.Color.B, 0.42*effA)
		hlW := max(strokeW*2.7, base*0.015)
		if len(ann.Points) >= 2 {
			path := (&ui.Path{}).Cap(ui.RoundCap).Join(ui.RoundJoin)
			for i, pt := range ann.Points {
				px, py := toScr(pt[0], pt[1])
				if i == 0 {
					path.MoveTo(px, py)
				} else {
					path.LineTo(px, py)
				}
			}
			p.StrokePath(path, hlW, hlCol)
		} else {
			ax0, ay0 := toScr(ann.X0, ann.Y0)
			ax1, ay1 := toScr(ann.X1, ann.Y1)
			seg := (&ui.Path{}).MoveTo(ax0, ay0).LineTo(ax1, ay1).Cap(ui.RoundCap)
			p.StrokePath(seg, hlW, hlCol)
		}

	case AnnotateStep:
		cx, cy := toScr(ann.X0, ann.Y0)
		r := max(float32(ann.Width)*base*2.6, 4.0)
		num := max(ann.StepNum, 1)
		badgeRect := ui.Rect{X: cx - r, Y: cy - r, W: r * 2, H: r * 2}
		p.Shadow(badgeRect, r, 0, r*0.18, r*0.65, 0, ui.RGBA(0, 0, 0, 0.42*effA))
		p.Fill(badgeRect, col, r)
		p.Stroke(badgeRect, ui.RGBA(255, 255, 255, 0.92*effA), r, max(1.2, r*0.10))

		txtCol := ui.RGBA(255, 255, 255, effA)
		if IsBrightColor(ann.Color) {
			txtCol = ui.RGBA(20, 22, 28, effA)
		}
		sp := ui.Span{
			Text:   fmt.Sprintf("%d", num),
			Size:   max(r*1.05, 5),
			Weight: 700,
			Color:  txtCol,
			Lang:   "en",
		}
		tw, th := p.MeasureText(0, sp)
		p.RichText(cx-tw*0.5, cy-th*0.5, 0, sp)

	case AnnotateText:
		if ann.Text == "" {
			return
		}
		tx, ty := toScr(ann.X0, ann.Y0)
		fontSize := max(float32(ann.EffectiveTextScale())*base, 2.0)
		sp := BuildAnnotationTextSpan(ann, fontSize)
		tw, th := p.MeasureText(0, sp)
		bgRect, textX, textY, rad := AnnotationTextMetrics(tw, th, tx, ty, fontSize, ann.TextStyle)

		switch ann.TextStyle {
		case TextStylePlain:
			// Pure borderless, backgroundless text — zero fill, zero stroke, zero halo
			p.RichText(textX, textY, 0, sp)
		case TextStyleSolid:
			p.Shadow(bgRect, rad, 0, max(fontSize*0.14, 2), max(fontSize*0.45, 6), 0, ui.RGBA(0, 0, 0, 0.34*effA))
			p.Fill(bgRect, col, rad)
			p.Stroke(bgRect, ui.RGBA(255, 255, 255, 0.24*effA), rad, max(fontSize*0.05, 1.0))
			p.RichText(textX, textY, 0, sp)
		case TextStyleOutline:
			// 4-way crisp contrasting halo so floating text pops legibly on both bright & dark scenes
			haloCol := ui.RGBA(12, 14, 18, 0.88*effA)
			if !IsBrightColor(ann.Color) {
				haloCol = ui.RGBA(248, 250, 252, 0.88*effA)
			}
			haloSp := sp
			haloSp.Color = haloCol
			haloSp.Shadow = ui.TextShadow{}
			d := max(fontSize*0.055, 1.0)
			p.RichText(textX-d, textY, 0, haloSp)
			p.RichText(textX+d, textY, 0, haloSp)
			p.RichText(textX, textY-d, 0, haloSp)
			p.RichText(textX, textY+d, 0, haloSp)
			p.RichText(textX, textY, 0, sp)
		case TextStyleHighlight:
			p.Fill(bgRect, ui.RGBA(ann.Color.R, ann.Color.G, ann.Color.B, 0.30*effA), rad)
			p.Stroke(bgRect, ui.RGBA(ann.Color.R, ann.Color.G, ann.Color.B, 0.45*effA), rad, max(fontSize*0.045, 0.9))
			p.RichText(textX, textY, 0, sp)
		default: // TextStyleBadge
			p.Shadow(bgRect, rad, 0, max(fontSize*0.14, 2), max(fontSize*0.45, 6), 0, ui.RGBA(0, 0, 0, 0.38*effA))
			p.Fill(bgRect, ui.RGBA(18, 20, 26, 0.84*effA), rad)
			p.Stroke(bgRect, ui.RGBA(ann.Color.R, ann.Color.G, ann.Color.B, 0.55*effA), rad, max(fontSize*0.055, 1.0))
			p.RichText(textX, textY, 0, sp)
		}
	}
}

// RasterizeAnnotations composites all annotations (Mosaic + Vector/Step/Text) onto dst,
// guaranteeing 100% WYSIWYG parity with the live GPU stage.
func RasterizeAnnotations(dst *image.NRGBA, crop CropRect, items []Annotation) {
	if dst == nil || len(items) == 0 {
		return
	}
	w := dst.Bounds().Dx()
	h := dst.Bounds().Dy()
	if w <= 0 || h <= 0 {
		return
	}

	cw := crop.Width()
	ch := crop.Height()
	wf, hf := float64(w), float64(h)
	toPX := func(nx, ny float64) (float64, float64) {
		return ((nx - crop.Left) / cw) * wf, ((ny - crop.Top) / ch) * hf
	}
	baseScale := math.Min(wf/cw, hf/ch)

	// 1. Apply regional pixel-sampled Mosaic directly onto graded dst pixels in z-order,
	// and collect vector/step/text annotations onto a transparent MyGo raster layer.
	hasVector := false
	for _, a := range items {
		if a.Kind == AnnotateMosaic {
			x0, y0 := toPX(math.Min(a.X0, a.X1), math.Min(a.Y0, a.Y1))
			x1, y1 := toPX(math.Max(a.X0, a.X1), math.Max(a.Y0, a.Y1))
			mult := 2.2
			if a.Width > 0 {
				mult = a.Width * 250.0
			}
			block := max(int(math.Round(baseScale*0.008*mult)), 8)
			applyMosaic(dst, int(x0), int(y0), int(x1), int(y1), block)
		} else if a.Kind != AnnotateSelect {
			hasVector = true
		}
	}

	if !hasVector {
		return
	}

	// 2. Render all vector shapes, step counters, and Unicode/CJK text via MyGo's native rasterizer.
	tt := ui.NewTester(func(c *ui.Context) {
		c.Root().Background(ui.Transparent)
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			for _, a := range items {
				if a.Kind != AnnotateMosaic && a.Kind != AnnotateSelect {
					PaintVectorAnnotation(p, r, crop, a)
				}
			}
		})
	}, w, h)
	tt.Frame()
	overlay := tt.Image() // premultiplied *image.RGBA

	// 3. Premultiplied Porter-Duff SrcOver composite onto non-premultiplied dst *image.NRGBA
	for y := 0; y < h; y++ {
		oRow := y * overlay.Stride
		dRow := (dst.Bounds().Min.Y+y)*dst.Stride + dst.Bounds().Min.X*4
		for x := 0; x < w; x++ {
			oo := oRow + x*4
			oa := overlay.Pix[oo+3]
			if oa == 0 {
				continue
			}
			sr := float64(overlay.Pix[oo+0]) / 255.0
			sg := float64(overlay.Pix[oo+1]) / 255.0
			sb := float64(overlay.Pix[oo+2]) / 255.0
			sa := float64(oa) / 255.0

			do := dRow + x*4
			da := float64(dst.Pix[do+3]) / 255.0
			dr := (float64(dst.Pix[do+0]) / 255.0) * da
			dg := (float64(dst.Pix[do+1]) / 255.0) * da
			db := (float64(dst.Pix[do+2]) / 255.0) * da

			inv := 1.0 - sa
			outA := sa + da*inv
			if outA <= 1e-6 {
				continue
			}
			outR := (sr + dr*inv) / outA
			outG := (sg + dg*inv) / outA
			outB := (sb + db*inv) / outA

			dst.Pix[do+0] = uint8(math.Round(clamp01(outR) * 255.0))
			dst.Pix[do+1] = uint8(math.Round(clamp01(outG) * 255.0))
			dst.Pix[do+2] = uint8(math.Round(clamp01(outB) * 255.0))
			dst.Pix[do+3] = uint8(math.Round(clamp01(outA) * 255.0))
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
