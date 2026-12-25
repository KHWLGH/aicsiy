package editor

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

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
	AnnotateEraser                          // Dual-mode non-destructive annotation eraser (Partial & Object)
	AnnotateSpotlight                       // Spotlight focus mask: dims outer canvas, reveals rounded-rect/ellipse focus zone
)

// ToolSpotlight is an ergonomic alias for AnnotateSpotlight (12th annotation tool).
const ToolSpotlight = AnnotateSpotlight

// TextAlign controls horizontal text alignment for AnnotateText callouts (default Left for backward compatibility).
type TextAlign uint8

const (
	TextAlignLeft TextAlign = iota
	TextAlignCenter
	TextAlignRight
)

// SpotlightShape selects the bright cutout geometry for AnnotateSpotlight / ToolSpotlight.
type SpotlightShape uint8

const (
	SpotlightShapeRect    SpotlightShape = iota // Rounded rectangle spotlight focus cutout
	SpotlightShapeEllipse                       // Smooth ellipse / circle spotlight focus cutout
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

// MosaicShape selects the region mask geometry for an AnnotateMosaic layer.
type MosaicShape uint8

const (
	MosaicShapeRect    MosaicShape = iota // Rounded rectangle privacy mask
	MosaicShapeEllipse                    // Smooth ellipse / circle privacy mask
	MosaicShapeBrush                      // Freehand brush capsule stroke mask
)

// MosaicMode selects the privacy filter algorithm for an AnnotateMosaic layer.
type MosaicMode uint8

const (
	MosaicPixelate MosaicMode = iota // Crisp averaged square pixel blocks
	MosaicBlur                       // Smooth 3-pass separable Gaussian frosted glass blur
	MosaicCrystal                    // Staggered hexagonal crystal facets
)

// EraserStroke stores a partial eraser brush path carved out of a Mosaic annotation mask.
type EraserStroke struct {
	Radius float64      // Normalized eraser radius relative to min(imgW, imgH)
	Points [][2]float64 // Normalized [0..1] oriented-image coordinates
}

// Annotation stores one vector, text, step, or mosaic annotation in normalized [0..1] full oriented-image coordinates.
type Annotation struct {
	Kind        AnnotateKind
	X0, Y0      float64        // Start / anchor point in [0..1] of oriented image
	X1, Y1      float64        // End point in [0..1] of oriented image
	Color       color.NRGBA    // Primary ink / badge color
	Width       float64        // Normalized stroke thickness (e.g. 0.0045=S, 0.008=M, 0.013=L)
	Points      [][2]float64   // Freehand polyline for Brush Mosaic, the live Pen/Highlighter draft, or a legacy single-stroke ink item
	Strokes     [][][2]float64 // Photoshop-style ink layer: every freehand Pen/Highlighter stroke merged into this layer
	ErasePaths  []EraserStroke // Partial-eraser cutout strokes for Rect/Ellipse Mosaic masks
	Text        string         // Label content for AnnotateText
	StepNum     int            // Badge index (1, 2, 3...) for AnnotateStep
	TextStyle      TextStyle      // Visual callout style for AnnotateText
	TextFont       TextFont       // Legacy font style preset for AnnotateText
	TextAlign      TextAlign      // Horizontal text alignment (Left/Center/Right, default Left)
	FontFamily     string         // Explicit system/user font family name (overrides TextFont when non-empty)
	TextScale      float64        // Normalized font height relative to image base (0 defaults from Width)
	Bold           bool           // Bold typography weight for AnnotateText
	Italic         bool           // Italic typography style for AnnotateText
	Underline      bool           // Underline decoration for AnnotateText
	FillMode       ShapeFill      // Interior fill mode for Rect & Ellipse
	MosaicShape    MosaicShape    // Mask geometry for AnnotateMosaic
	MosaicMode     MosaicMode     // Privacy filter algorithm for AnnotateMosaic
	SpotlightShape SpotlightShape // Focus cutout geometry for AnnotateSpotlight / ToolSpotlight
	Opacity        float64        // Opacity in [0.15..1.0]; 0 defaults to 1.0
}

// EffectiveSpotlightDim returns the outer canvas dimming opacity for AnnotateSpotlight in [0.15..0.92].
func (a Annotation) EffectiveSpotlightDim() float32 {
	if a.Opacity <= 0 {
		return 0.58
	}
	return float32(clampF(a.Opacity, 0.15, 0.92))
}

// EffectiveOpacity returns the active opacity multiplier in [0.15..1.0].
func (a Annotation) EffectiveOpacity() float32 {
	if a.Opacity <= 0 {
		return 1.0
	}
	return float32(clampF(a.Opacity, 0.15, 1.0))
}

// IsInk reports whether the annotation is a freehand Pen / Highlighter ink layer.
func (a Annotation) IsInk() bool {
	return a.Kind == AnnotatePen || a.Kind == AnnotateHighlighter
}

// InkStrokes returns every freehand stroke of an ink layer (legacy single-stroke Points included).
func (a *Annotation) InkStrokes() [][][2]float64 {
	if len(a.Strokes) > 0 {
		return a.Strokes
	}
	if len(a.Points) > 0 {
		return [][][2]float64{a.Points}
	}
	return nil
}

// TransformPoints applies a normalized [0..1] coordinate transform to every anchor, stroke,
// polyline point, and mosaic erase cutout belonging to this annotation.
func (a *Annotation) TransformPoints(fn func(x, y float64) (float64, float64)) {
	if a == nil || fn == nil {
		return
	}
	a.X0, a.Y0 = fn(a.X0, a.Y0)
	a.X1, a.Y1 = fn(a.X1, a.Y1)
	for i := range a.Points {
		a.Points[i][0], a.Points[i][1] = fn(a.Points[i][0], a.Points[i][1])
	}
	for si := range a.Strokes {
		for pi := range a.Strokes[si] {
			a.Strokes[si][pi][0], a.Strokes[si][pi][1] = fn(a.Strokes[si][pi][0], a.Strokes[si][pi][1])
		}
	}
	for ei := range a.ErasePaths {
		for pi := range a.ErasePaths[ei].Points {
			a.ErasePaths[ei].Points[pi][0], a.ErasePaths[ei].Points[pi][1] = fn(a.ErasePaths[ei].Points[pi][0], a.ErasePaths[ei].Points[pi][1])
		}
	}
}

// RotateCW rotates all annotation coordinates 90° clockwise matching CropRect.RotateCW().
func (s *AnnotationStack) RotateCW() {
	for i := range s.Items {
		s.Items[i].TransformPoints(func(x, y float64) (float64, float64) { return 1.0 - y, x })
	}
}

// RotateCCW rotates all annotation coordinates 90° counter-clockwise matching CropRect.RotateCCW().
func (s *AnnotationStack) RotateCCW() {
	for i := range s.Items {
		s.Items[i].TransformPoints(func(x, y float64) (float64, float64) { return y, 1.0 - x })
	}
}

// FlipHoriz mirrors all annotation coordinates horizontally matching CropRect.FlipHoriz().
func (s *AnnotationStack) FlipHoriz() {
	for i := range s.Items {
		s.Items[i].TransformPoints(func(x, y float64) (float64, float64) { return 1.0 - x, y })
	}
}

// FlipVert mirrors all annotation coordinates vertically matching CropRect.FlipVert().
func (s *AnnotationStack) FlipVert() {
	for i := range s.Items {
		s.Items[i].TransformPoints(func(x, y float64) (float64, float64) { return x, 1.0 - y })
	}
}

// InkStrokeCount returns how many freehand strokes the ink layer holds.
func (a *Annotation) InkStrokeCount() int {
	if len(a.Strokes) > 0 {
		return len(a.Strokes)
	}
	if len(a.Points) > 0 {
		return 1
	}
	return 0
}

// CanMergeInk reports whether a freshly drawn ink stroke o may join this ink layer: same tool and
// identical ink style (color, width & opacity), exactly as Photoshop paints onto the active layer.
func (a *Annotation) CanMergeInk(o Annotation) bool {
	return a.IsInk() && a.Kind == o.Kind && a.Color == o.Color && a.Width == o.Width &&
		a.EffectiveOpacity() == o.EffectiveOpacity() && a.InkStrokeCount() > 0
}

// normalizeInk folds a legacy single-stroke Points polyline into Strokes.
func (a *Annotation) normalizeInk() {
	if len(a.Strokes) == 0 && len(a.Points) > 0 {
		a.Strokes = [][][2]float64{a.Points}
	}
	a.Points = nil
}

// syncInkEndpoints keeps X0/Y0 (first stroke start) and X1/Y1 (last stroke end) in step with Strokes.
func (a *Annotation) syncInkEndpoints() {
	if len(a.Strokes) == 0 {
		return
	}
	first := a.Strokes[0]
	last := a.Strokes[len(a.Strokes)-1]
	if len(first) > 0 {
		a.X0, a.Y0 = first[0][0], first[0][1]
	}
	if len(last) > 0 {
		a.X1, a.Y1 = last[len(last)-1][0], last[len(last)-1][1]
	}
}

// NewInkLayer converts a finished draft stroke (in Points) into a one-stroke ink layer.
func NewInkLayer(draft Annotation) Annotation {
	out := draft
	pts := make([][2]float64, len(draft.Points))
	copy(pts, draft.Points)
	out.Points = nil
	out.Strokes = [][][2]float64{pts}
	out.syncInkEndpoints()
	return out
}

// InkScreenWidth returns the on-screen stroke diameter of a Pen / Highlighter of normalized width
// on a stage whose image base (min-axis pixels per normalized unit) is base.
func InkScreenWidth(kind AnnotateKind, width float64, base float32) float32 {
	strokeW := max(float32(width)*base, 1.2)
	if kind == AnnotateHighlighter {
		return max(strokeW*2.7, base*0.015)
	}
	return strokeW
}

func cloneStrokes(src [][][2]float64) [][][2]float64 {
	if len(src) == 0 {
		return nil
	}
	out := make([][][2]float64, len(src))
	for i, s := range src {
		pts := make([][2]float64, len(s))
		copy(pts, s)
		out[i] = pts
	}
	return out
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

// TextFontFamily returns the CSS/MyGo font family name for a.FontFamily (or legacy a.TextFont).
func (a Annotation) TextFontFamily() string {
	if a.FontFamily != "" {
		return a.FontFamily
	}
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
		// Crisp multi-directional pixel/vector outline is drawn explicitly via PaintAnnotationTextOutline
		// (zero blurry TextShadow).
	case TextStyleHighlight:
		if IsBrightColor(ann.Color) {
			txtCol = ui.RGBA(255, 255, 255, effA)
		} else {
			txtCol = ui.RGBA(248, 250, 252, effA)
		}
	case TextStylePlain:
		// Keep exact pure ink color with zero shadow or halo
	}
	fontFam := ann.TextFontFamily()
	switch fontFam {
	case "":
		fontFam = "Segoe UI Variable Text, Segoe UI, -apple-system, BlinkMacSystemFont, PingFang SC, Microsoft YaHei UI, Noto Sans CJK SC, sans-serif"
	case "monospace":
		fontFam = "Cascadia Mono, SF Mono, Consolas, Menlo, PingFang SC, Microsoft YaHei UI, Noto Sans CJK SC, monospace"
	}
	return ui.Span{
		Text:      ann.Text,
		Font:      fontFam,
		Size:      fontSize,
		Weight:    weight,
		Italic:    ann.Italic,
		Underline: ann.Underline,
		Color:     txtCol,
		Shadow:    sh,
	}
}

// PaintAnnotationTextOutline renders a crisp multi-directional outline around sp (8 cardinal + diagonal
// offsets, plus an inner ring for larger font sizes) with zero blur, followed by the foreground glyph fill.
func PaintAnnotationTextOutline(p *ui.Painter, sp ui.Span, x, y, maxW, fontSize float32, textColor color.NRGBA, effA float32) {
	outlineCol := ui.RGBA(12, 14, 20, 0.96*effA)
	if !IsBrightColor(textColor) {
		outlineCol = ui.RGBA(250, 251, 254, 0.96*effA)
	}
	outSp := sp
	outSp.Color = outlineCol
	outSp.Shadow = ui.TextShadow{}

	d := max(fontSize*0.068, 1.35)
	diag := d * 0.70710678
	// Inner ring prevents corner pinholes when fontSize is large (e.g. high-res export).
	if d >= 2.2 {
		r1 := d * 0.52
		d1 := r1 * 0.70710678
		inner := [8][2]float32{
			{-r1, 0}, {r1, 0}, {0, -r1}, {0, r1},
			{-d1, -d1}, {d1, -d1}, {-d1, d1}, {d1, d1},
		}
		for _, o := range inner {
			p.RichText(x+o[0], y+o[1], maxW, outSp)
		}
	}
	outer := [8][2]float32{
		{-d, 0}, {d, 0}, {0, -d}, {0, d},
		{-diag, -diag}, {diag, -diag}, {-diag, diag}, {diag, diag},
	}
	for _, o := range outer {
		p.RichText(x+o[0], y+o[1], maxW, outSp)
	}
	fgSp := sp
	fgSp.Shadow = ui.TextShadow{}
	p.RichText(x, y, maxW, fgSp)
}

// MeasureAnnotationText measures single- or multi-line annotation text dimensions consistently
// with PaintVectorAnnotation (preserving exact single-line behavior when no newline is present).
func MeasureAnnotationText(p *ui.Painter, ann Annotation, fontSize float32) (float32, float32) {
	sp := BuildAnnotationTextSpan(ann, fontSize)
	if !strings.ContainsRune(ann.Text, '\n') {
		return p.MeasureText(0, sp)
	}
	lines := strings.Split(ann.Text, "\n")
	var maxW, totalH float32
	lineGap := fontSize * 0.16
	for i, line := range lines {
		lsp := sp
		if line == "" {
			lsp.Text = " "
		} else {
			lsp.Text = line
		}
		lw, lh := p.MeasureText(0, lsp)
		if line == "" {
			lw = 0
		}
		if lw > maxW {
			maxW = lw
		}
		totalH += lh
		if i > 0 {
			totalH += lineGap
		}
	}
	return maxW, totalH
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
		found := false
		for _, s := range a.InkStrokes() {
			for _, pt := range s {
				if !found {
					minX, maxX, minY, maxY = pt[0], pt[0], pt[1], pt[1]
					found = true
					continue
				}
				minX = math.Min(minX, pt[0])
				maxX = math.Max(maxX, pt[0])
				minY = math.Min(minY, pt[1])
				maxY = math.Max(maxY, pt[1])
			}
		}
		if found {
			return minX, minY, maxX, maxY
		}
	case AnnotateMosaic:
		if a.MosaicShape == MosaicShapeBrush {
			r := math.Max(a.Width*2.6, 0.018)
			if len(a.Points) > 0 {
				minX, maxX = a.Points[0][0], a.Points[0][0]
				minY, maxY = a.Points[0][1], a.Points[0][1]
				for _, pt := range a.Points[1:] {
					minX = math.Min(minX, pt[0])
					maxX = math.Max(maxX, pt[0])
					minY = math.Min(minY, pt[1])
					maxY = math.Max(maxY, pt[1])
				}
				return math.Max(0, minX-r), math.Max(0, minY-r), math.Min(1, maxX+r), math.Min(1, maxY+r)
			}
			return math.Max(0, math.Min(a.X0, a.X1)-r), math.Max(0, math.Min(a.Y0, a.Y1)-r),
				math.Min(1, math.Max(a.X0, a.X1)+r), math.Min(1, math.Max(a.Y0, a.Y1)+r)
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
	for i := range a.Strokes {
		for j := range a.Strokes[i] {
			a.Strokes[i][j][0] += dx
			a.Strokes[i][j][1] += dy
		}
	}
	for i := range a.ErasePaths {
		for j := range a.ErasePaths[i].Points {
			a.ErasePaths[i].Points[j][0] += dx
			a.ErasePaths[i].Points[j][1] += dy
		}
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
	Items      []Annotation
	StepStart  int // Starting number for AnnotateStep badges (0 defaults to 1)
	history    [][]Annotation
	future     [][]Annotation
	OnSnapshot func() // Optional unified timeline hook used by AppUI
}

func cloneErasePaths(src []EraserStroke) []EraserStroke {
	if len(src) == 0 {
		return nil
	}
	out := make([]EraserStroke, len(src))
	for i, ep := range src {
		out[i].Radius = ep.Radius
		if len(ep.Points) > 0 {
			pts := make([][2]float64, len(ep.Points))
			copy(pts, ep.Points)
			out[i].Points = pts
		}
	}
	return out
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
		if len(a.Strokes) > 0 {
			out[i].Strokes = cloneStrokes(a.Strokes)
		}
		if len(a.ErasePaths) > 0 {
			out[i].ErasePaths = cloneErasePaths(a.ErasePaths)
		}
	}
	return out
}

// EffectiveStepStart returns the active starting badge index (>= 1, default 1).
func (s *AnnotationStack) EffectiveStepStart() int {
	if s == nil || s.StepStart < 1 {
		return 1
	}
	return s.StepStart
}

// SetStepStart updates the starting index for subsequent AnnotateStep badges (>= 1).
func (s *AnnotationStack) SetStepStart(start int) {
	if s == nil {
		return
	}
	if start < 1 {
		start = 1
	}
	s.StepStart = start
}

// RenumberSteps updates StepStart and sequentially renumbers all existing AnnotateStep items from start
// (recording a single undo snapshot when any badge changes).
func (s *AnnotationStack) RenumberSteps(start int) bool {
	if s == nil {
		return false
	}
	if start < 1 {
		start = 1
	}
	s.StepStart = start
	next := start
	changed := false
	for _, it := range s.Items {
		if it.Kind == AnnotateStep {
			if it.StepNum != next {
				changed = true
				break
			}
			next++
		}
	}
	if !changed {
		return false
	}
	s.RecordSnapshot()
	next = start
	for i := range s.Items {
		if s.Items[i].Kind == AnnotateStep {
			s.Items[i].StepNum = next
			next++
		}
	}
	return true
}

// NextStepNumber returns the next sequential step counter starting from EffectiveStepStart().
func (s *AnnotationStack) NextStepNumber() int {
	start := s.EffectiveStepStart()
	maxStep := start - 1
	for _, it := range s.Items {
		if it.Kind == AnnotateStep && it.StepNum > maxStep {
			maxStep = it.StepNum
		}
	}
	return maxStep + 1
}

// RecordSnapshot saves current Items onto the undo stack before an interactive mutation.
func (s *AnnotationStack) RecordSnapshot() {
	if s.OnSnapshot != nil {
		s.OnSnapshot()
		return
	}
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

// AppendInkStroke merges one finished freehand stroke into the ink layer at idx, recording exactly
// one undo step per stroke (so Ctrl+Z peels strokes off one at a time, as in Photoshop).
func (s *AnnotationStack) AppendInkStroke(idx int, pts [][2]float64) bool {
	if idx < 0 || idx >= len(s.Items) || len(pts) == 0 || !s.Items[idx].IsInk() {
		return false
	}
	s.RecordSnapshot()
	it := &s.Items[idx]
	it.normalizeInk()
	cp := make([][2]float64, len(pts))
	copy(cp, pts)
	// Copy-on-write the outer slice so earlier undo snapshots never share its backing array.
	strokes := make([][][2]float64, len(it.Strokes), len(it.Strokes)+1)
	copy(strokes, it.Strokes)
	it.Strokes = append(strokes, cp)
	it.syncInkEndpoints()
	return true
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

// MoveUp shifts annotation at idx one step higher in z-order (closer to front) and returns its new index.
func (s *AnnotationStack) MoveUp(idx int) int {
	if idx < 0 || idx >= len(s.Items)-1 {
		return idx
	}
	s.RecordSnapshot()
	s.Items[idx], s.Items[idx+1] = s.Items[idx+1], s.Items[idx]
	return idx + 1
}

// MoveDown shifts annotation at idx one step lower in z-order (closer to back) and returns its new index.
func (s *AnnotationStack) MoveDown(idx int) int {
	if idx <= 0 || idx >= len(s.Items) {
		return idx
	}
	s.RecordSnapshot()
	s.Items[idx], s.Items[idx-1] = s.Items[idx-1], s.Items[idx]
	return idx - 1
}

// MoveTo moves annotation from index `from` to index `to` in z-order and returns its new index.
func (s *AnnotationStack) MoveTo(from, to int) int {
	n := len(s.Items)
	if from < 0 || from >= n {
		return from
	}
	if to < 0 {
		to = 0
	} else if to >= n {
		to = n - 1
	}
	if from == to {
		return from
	}
	s.RecordSnapshot()
	it := s.Items[from]
	if from < to {
		copy(s.Items[from:to], s.Items[from+1:to+1])
	} else {
		copy(s.Items[to+1:from+1], s.Items[to:from])
	}
	s.Items[to] = it
	return to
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
	if len(cp.Strokes) > 0 {
		cp.Strokes = cloneStrokes(cp.Strokes)
	}
	if len(cp.ErasePaths) > 0 {
		cp.ErasePaths = cloneErasePaths(cp.ErasePaths)
	}
	if cp.Kind == AnnotateStep {
		cp.StepNum = s.NextStepNumber()
	}
	cp.MoveBy(0.025, 0.025)
	s.Items = append(s.Items, cp)
	return len(s.Items) - 1
}

// CanUndo reports whether there is at least one snapshot on the undo history stack.
func (s *AnnotationStack) CanUndo() bool { return len(s.history) > 0 }

// CanRedo reports whether there is at least one snapshot on the redo stack.
func (s *AnnotationStack) CanRedo() bool { return len(s.future) > 0 }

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

// Clone returns an independent deep copy of the stack.
func (s *AnnotationStack) Clone() AnnotationStack {
	return AnnotationStack{
		Items:     cloneAnnotations(s.Items),
		StepStart: s.StepStart,
	}
}

// AnnotationsEqual reports whether two annotation slices are identical across all fields and points.
func nearF64(a, b float64) bool {
	return math.Abs(a-b) <= 1e-6
}

func AnnotationsEqual(a, b []Annotation) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.Kind != y.Kind || !nearF64(x.X0, y.X0) || !nearF64(x.Y0, y.Y0) || !nearF64(x.X1, y.X1) || !nearF64(x.Y1, y.Y1) ||
			x.Color != y.Color || !nearF64(x.Width, y.Width) || x.Text != y.Text || x.StepNum != y.StepNum ||
			x.TextStyle != y.TextStyle || x.TextFont != y.TextFont || x.TextAlign != y.TextAlign || x.FontFamily != y.FontFamily ||
			!nearF64(x.TextScale, y.TextScale) || x.Bold != y.Bold || x.Italic != y.Italic || x.Underline != y.Underline ||
			x.FillMode != y.FillMode || x.MosaicShape != y.MosaicShape || x.MosaicMode != y.MosaicMode ||
			x.SpotlightShape != y.SpotlightShape || !nearF64(x.Opacity, y.Opacity) {
			return false
		}
		if len(x.Points) != len(y.Points) {
			return false
		}
		for j := range x.Points {
			if !nearF64(x.Points[j][0], y.Points[j][0]) || !nearF64(x.Points[j][1], y.Points[j][1]) {
				return false
			}
		}
		if len(x.Strokes) != len(y.Strokes) {
			return false
		}
		for j := range x.Strokes {
			if len(x.Strokes[j]) != len(y.Strokes[j]) {
				return false
			}
			for k := range x.Strokes[j] {
				if !nearF64(x.Strokes[j][k][0], y.Strokes[j][k][0]) || !nearF64(x.Strokes[j][k][1], y.Strokes[j][k][1]) {
					return false
				}
			}
		}
		if len(x.ErasePaths) != len(y.ErasePaths) {
			return false
		}
		for j := range x.ErasePaths {
			epx, epy := x.ErasePaths[j], y.ErasePaths[j]
			if !nearF64(epx.Radius, epy.Radius) || len(epx.Points) != len(epy.Points) {
				return false
			}
			for k := range epx.Points {
				if !nearF64(epx.Points[k][0], epy.Points[k][0]) || !nearF64(epx.Points[k][1], epy.Points[k][1]) {
					return false
				}
			}
		}
	}
	return true
}

// SplitStrokeBySegment partially erases a polyline annotation (Pen, Highlighter, or Brush Mosaic)
// along normalized eraser segment (x0,y0)-(x1,y1) with normalized radius `radius`.
// scaleX and scaleY map normalized deltas to isotropic min-axis space so circular screen brushes
// cut with 0px aspect distortion on non-square and cropped images. Only segments whose bounding box
// overlaps the eraser sweep are subdivided, keeping 120Hz drags free of global vertex bloat.
//
// Pen / Highlighter ink layers stay ONE layer: the surviving pieces of every stroke are kept as
// strokes of the same annotation (nil once nothing remains). Brush Mosaic splits into pieces.
func SplitStrokeBySegment(ann Annotation, x0, y0, x1, y1, radius, scaleX, scaleY float64) ([]Annotation, bool) {
	if scaleX <= 0 {
		scaleX = 1
	}
	if scaleY <= 0 {
		scaleY = 1
	}
	hitR := radius + ann.Width*0.5
	switch ann.Kind {
	case AnnotateHighlighter:
		hitR = radius + ann.Width*1.35
	case AnnotateMosaic:
		hitR = radius + ann.Width*2.60
	}

	if ann.IsInk() && ann.InkStrokeCount() > 0 {
		var kept [][][2]float64
		anyChanged := false
		for _, s := range ann.InkStrokes() {
			runs, changed := splitPolyline(s, x0, y0, x1, y1, radius, hitR, scaleX, scaleY)
			if changed {
				anyChanged = true
			}
			kept = append(kept, runs...)
		}
		if !anyChanged {
			return []Annotation{ann}, false
		}
		if len(kept) == 0 {
			return nil, true
		}
		out := ann
		out.Points = nil
		out.Strokes = kept
		out.syncInkEndpoints()
		return []Annotation{out}, true
	}

	if len(ann.Points) < 2 {
		if len(ann.Points) == 1 {
			if segDistScaledF64(ann.Points[0][0], ann.Points[0][1], x0, y0, x1, y1, scaleX, scaleY) <= hitR {
				return nil, true
			}
			return []Annotation{ann}, false
		}
		if segPairDistScaledF64(ann.X0, ann.Y0, ann.X1, ann.Y1, x0, y0, x1, y1, scaleX, scaleY) <= hitR {
			return nil, true
		}
		return []Annotation{ann}, false
	}

	runs, changed := splitPolyline(ann.Points, x0, y0, x1, y1, radius, hitR, scaleX, scaleY)
	if !changed {
		return []Annotation{ann}, false
	}
	if len(runs) == 0 {
		return nil, true
	}
	out := make([]Annotation, 0, len(runs))
	for _, pts := range runs {
		piece := ann
		piece.Points = pts
		piece.X0, piece.Y0 = pts[0][0], pts[0][1]
		piece.X1, piece.Y1 = pts[len(pts)-1][0], pts[len(pts)-1][1]
		out = append(out, piece)
	}
	return out, true
}

// splitPolyline cuts the isotropic eraser capsule (x0,y0)-(x1,y1) of radius hitR out of polyline
// pts and returns the surviving runs (each >= 2 points; an untouched single-point dot is kept as is).
func splitPolyline(pts [][2]float64, x0, y0, x1, y1, radius, hitR, scaleX, scaleY float64) ([][][2]float64, bool) {
	if len(pts) == 0 {
		return nil, false
	}
	if len(pts) == 1 {
		if segDistScaledF64(pts[0][0], pts[0][1], x0, y0, x1, y1, scaleX, scaleY) <= hitR {
			return nil, true
		}
		return [][][2]float64{pts}, false
	}

	rx := hitR / scaleX
	ry := hitR / scaleY

	// Quick bounding-box reject before inspecting polyline segments
	bMinX, bMinY, bMaxX, bMaxY := pts[0][0], pts[0][1], pts[0][0], pts[0][1]
	for _, pt := range pts[1:] {
		bMinX = math.Min(bMinX, pt[0])
		bMaxX = math.Max(bMaxX, pt[0])
		bMinY = math.Min(bMinY, pt[1])
		bMaxY = math.Max(bMaxY, pt[1])
	}
	eMinX, eMaxX := math.Min(x0, x1)-rx, math.Max(x0, x1)+rx
	eMinY, eMaxY := math.Min(y0, y1)-ry, math.Max(y0, y1)+ry
	if eMaxX < bMinX || eMinX > bMaxX || eMaxY < bMinY || eMinY > bMaxY {
		return [][][2]float64{pts}, false
	}

	// Local-AABB-only subdivision: only the parameter interval overlapping the eraser AABB is subdivided
	maxStep := math.Max(radius*0.30, 0.0025)
	dense := make([][2]float64, 0, len(pts)+16)
	dense = append(dense, pts[0])
	for i := 1; i < len(pts); i++ {
		p0 := pts[i-1]
		p1 := pts[i]
		t0, t1, overlaps := segmentAABBTInterval(p0, p1, eMinX, eMinY, eMaxX, eMaxY)
		if overlaps {
			segL := math.Hypot((p1[0]-p0[0])*scaleX, (p1[1]-p0[1])*scaleY)
			subLen := (t1 - t0) * segL
			if subLen > maxStep {
				steps := int(math.Ceil(subLen / maxStep))
				if steps > 256 {
					steps = 256
				}
				if t0 > 1e-6 {
					dense = append(dense, [2]float64{
						p0[0] + (p1[0]-p0[0])*t0,
						p0[1] + (p1[1]-p0[1])*t0,
					})
				}
				for k := 1; k <= steps; k++ {
					t := t0 + (t1-t0)*(float64(k)/float64(steps))
					dense = append(dense, [2]float64{
						p0[0] + (p1[0]-p0[0])*t,
						p0[1] + (p1[1]-p0[1])*t,
					})
				}
				if t1 < 1.0-1e-6 {
					dense = append(dense, p1)
				}
				continue
			}
		}
		dense = append(dense, p1)
	}

	// Partition vertices outside the isotropic eraser sweep capsule into contiguous remaining runs
	changed := false
	var runs [][][2]float64
	var cur [][2]float64
	for _, pt := range dense {
		if pt[0] >= eMinX && pt[0] <= eMaxX && pt[1] >= eMinY && pt[1] <= eMaxY &&
			segDistScaledF64(pt[0], pt[1], x0, y0, x1, y1, scaleX, scaleY) <= hitR {
			changed = true
			if len(cur) >= 2 {
				runs = append(runs, cur)
			}
			cur = nil
		} else {
			cur = append(cur, pt)
		}
	}
	if len(cur) >= 2 {
		runs = append(runs, cur)
	}
	if !changed {
		return [][][2]float64{pts}, false
	}
	return runs, true
}

// ErasePartialAtSegment partially erases Pen, Highlighter, and Mosaic annotations along normalized
// segment (x0,y0)-(x1,y1) with isotropic radius relative to min-axis (scaleX, scaleY).
// Calls recordOnce before the first mutation.
func (s *AnnotationStack) ErasePartialAtSegment(x0, y0, x1, y1, radius, scaleX, scaleY float64, newStroke bool, recordOnce func()) bool {
	if len(s.Items) == 0 || radius <= 0 {
		return false
	}
	if scaleX <= 0 {
		scaleX = 1
	}
	if scaleY <= 0 {
		scaleY = 1
	}
	anyChanged := false
	next := make([]Annotation, 0, len(s.Items))
	erx := radius / scaleX
	ery := radius / scaleY
	eMinX, eMaxX := math.Min(x0, x1)-erx, math.Max(x0, x1)+erx
	eMinY, eMaxY := math.Min(y0, y1)-ery, math.Max(y0, y1)+ery

	for _, it := range s.Items {
		switch {
		case it.Kind == AnnotatePen || it.Kind == AnnotateHighlighter || (it.Kind == AnnotateMosaic && it.MosaicShape == MosaicShapeBrush):
			pieces, ch := SplitStrokeBySegment(it, x0, y0, x1, y1, radius, scaleX, scaleY)
			if ch {
				if !anyChanged && recordOnce != nil {
					recordOnce()
				}
				anyChanged = true
				next = append(next, pieces...)
			} else {
				next = append(next, it)
			}

		case it.Kind == AnnotateMosaic:
			bMinX, bMinY, bMaxX, bMaxY := it.BoundsNorm()
			if eMaxX >= bMinX && eMinX <= bMaxX && eMaxY >= bMinY && eMinY <= bMaxY {
				if !anyChanged && recordOnce != nil {
					recordOnce()
				}
				anyChanged = true
				it.ErasePaths = cloneErasePaths(it.ErasePaths)
				canContinue := !newStroke && len(it.ErasePaths) > 0 && math.Abs(it.ErasePaths[len(it.ErasePaths)-1].Radius-radius) < 1e-6 && len(it.ErasePaths[len(it.ErasePaths)-1].Points) > 0
				if canContinue {
					lp := it.ErasePaths[len(it.ErasePaths)-1].Points
					prev := lp[len(lp)-1]
					canContinue = math.Hypot((x0-prev[0])*scaleX, (y0-prev[1])*scaleY) <= math.Max(radius*0.5, 0.005)
				}
				if canContinue {
					last := &it.ErasePaths[len(it.ErasePaths)-1]
					pts := last.Points
					if len(pts) == 0 || math.Hypot((x1-pts[len(pts)-1][0])*scaleX, (y1-pts[len(pts)-1][1])*scaleY) > 0.0015 {
						last.Points = append(pts, [2]float64{x1, y1})
					}
				} else {
					pts := [][2]float64{{x0, y0}}
					if math.Hypot((x1-x0)*scaleX, (y1-y0)*scaleY) > 1e-6 {
						pts = append(pts, [2]float64{x1, y1})
					}
					it.ErasePaths = append(it.ErasePaths, EraserStroke{
						Radius: radius,
						Points: pts,
					})
				}
			}
			next = append(next, it)

		default:
			next = append(next, it)
		}
	}
	if anyChanged {
		s.Items = next
	}
	return anyChanged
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
		rad := min(max(base*0.008, 4), min(rect.W, rect.H)*0.2)
		shOff := max(base*0.0014, 1)
		switch ann.FillMode {
		case ShapeFillSoft:
			p.Fill(rect, ui.RGBA(ann.Color.R, ann.Color.G, ann.Color.B, 0.22*effA), rad)
			p.Stroke(ui.Rect{X: rect.X, Y: rect.Y + shOff, W: rect.W, H: rect.H}, shadowCol, rad, strokeW+shOff)
			p.Stroke(rect, col, rad, strokeW)
		case ShapeFillSolid:
			p.Fill(rect, col, rad)
		default:
			p.Stroke(ui.Rect{X: rect.X, Y: rect.Y + shOff, W: rect.W, H: rect.H}, shadowCol, rad, strokeW+shOff)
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
		if strokes := ann.InkStrokes(); len(strokes) > 0 {
			// Every stroke of the ink layer lives in ONE path (one MoveTo sub-path per stroke), so the
			// whole layer is covered by a single mask: overlaps never double-blend.
			sh := buildSmoothInkPath(strokes, toScr, 1)
			path := buildSmoothInkPath(strokes, toScr, 0)
			p.StrokePath(sh, strokeW+1, shadowCol)
			p.StrokePath(path, strokeW, col)
		} else {
			ax0, ay0 := toScr(ann.X0, ann.Y0)
			p.Fill(ui.Rect{X: ax0 - strokeW*0.5, Y: ay0 - strokeW*0.5, W: strokeW, H: strokeW}, col, strokeW*0.5)
		}

	case AnnotateHighlighter:
		hlCol := ui.RGBA(ann.Color.R, ann.Color.G, ann.Color.B, 0.42*effA)
		hlW := InkScreenWidth(AnnotateHighlighter, ann.Width, base)
		if strokes := ann.InkStrokes(); len(strokes) > 0 {
			// Single mask for the whole layer: crossing marker strokes stay one even translucent tint,
			// exactly like a real highlighter / a Photoshop layer with layer opacity.
			p.StrokePath(buildSmoothInkPath(strokes, toScr, 0), hlW, hlCol)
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
		tw, th := MeasureAnnotationText(p, ann, fontSize)
		bgRect, textX, textY, rad := AnnotationTextMetrics(tw, th, tx, ty, fontSize, ann.TextStyle)

		drawLines := func(drawOne func(lx, ly float32, lsp ui.Span)) {
			if !strings.ContainsRune(ann.Text, '\n') {
				drawOne(textX, textY, sp)
				return
			}
			lines := strings.Split(ann.Text, "\n")
			lineGap := fontSize * 0.16
			cy := textY
			for _, line := range lines {
				lsp := sp
				if line == "" {
					lsp.Text = " "
					_, lh := p.MeasureText(0, lsp)
					cy += lh + lineGap
					continue
				}
				lsp.Text = line
				lw, lh := p.MeasureText(0, lsp)
				lx := textX
				switch ann.TextAlign {
				case TextAlignCenter:
					lx = textX + (tw-lw)*0.5
				case TextAlignRight:
					lx = textX + (tw - lw)
				}
				drawOne(lx, cy, lsp)
				cy += lh + lineGap
			}
		}

		switch ann.TextStyle {
		case TextStylePlain:
			// Pure borderless, backgroundless text — zero fill, zero stroke, zero halo
			drawLines(func(lx, ly float32, lsp ui.Span) {
				p.RichText(lx, ly, 0, lsp)
			})
		case TextStyleSolid:
			p.Shadow(bgRect, rad, 0, max(fontSize*0.14, 2), max(fontSize*0.45, 6), 0, ui.RGBA(0, 0, 0, 0.34*effA))
			p.Fill(bgRect, col, rad)
			p.Stroke(bgRect, ui.RGBA(255, 255, 255, 0.24*effA), rad, max(fontSize*0.05, 1.0))
			drawLines(func(lx, ly float32, lsp ui.Span) {
				p.RichText(lx, ly, 0, lsp)
			})
		case TextStyleOutline:
			drawLines(func(lx, ly float32, lsp ui.Span) {
				PaintAnnotationTextOutline(p, lsp, lx, ly, 0, fontSize, ann.Color, effA)
			})
		case TextStyleHighlight:
			p.Fill(bgRect, ui.RGBA(ann.Color.R, ann.Color.G, ann.Color.B, 0.30*effA), rad)
			p.Stroke(bgRect, ui.RGBA(ann.Color.R, ann.Color.G, ann.Color.B, 0.45*effA), rad, max(fontSize*0.045, 0.9))
			drawLines(func(lx, ly float32, lsp ui.Span) {
				p.RichText(lx, ly, 0, lsp)
			})
		default: // TextStyleBadge
			p.Shadow(bgRect, rad, 0, max(fontSize*0.14, 2), max(fontSize*0.45, 6), 0, ui.RGBA(0, 0, 0, 0.38*effA))
			p.Fill(bgRect, ui.RGBA(18, 20, 26, 0.84*effA), rad)
			p.Stroke(bgRect, ui.RGBA(ann.Color.R, ann.Color.G, ann.Color.B, 0.55*effA), rad, max(fontSize*0.055, 1.0))
			drawLines(func(lx, ly float32, lsp ui.Span) {
				p.RichText(lx, ly, 0, lsp)
			})
		}

	case AnnotateSpotlight:
		PaintSpotlightGroup(p, box, visCrop, []Annotation{ann})
	}
}

func appendSpotlightCutoutSubpath(path *ui.Path, x0, y0, x1, y1, base float32, shape SpotlightShape) {
	rw := max(x1-x0, 1)
	rh := max(y1-y0, 1)
	if shape == SpotlightShapeEllipse {
		cx := (x0 + x1) * 0.5
		cy := (y0 + y1) * 0.5
		rx := rw * 0.5
		ry := rh * 0.5
		const segs = 64
		for i := 0; i <= segs; i++ {
			ang := (float64(i) / float64(segs)) * 2.0 * math.Pi
			px := cx + rx*float32(math.Cos(ang))
			py := cy + ry*float32(math.Sin(ang))
			if i == 0 {
				path.MoveTo(px, py)
			} else {
				path.LineTo(px, py)
			}
		}
		path.Close()
		return
	}
	rad := min(max(base*0.014, 6), min(rw, rh)*0.22)
	path.MoveTo(x0+rad, y0).
		LineTo(x1-rad, y0).QuadTo(x1, y0, x1, y0+rad).
		LineTo(x1, y1-rad).QuadTo(x1, y1, x1-rad, y1).
		LineTo(x0+rad, y1).QuadTo(x0, y1, x0, y1-rad).
		LineTo(x0, y0+rad).QuadTo(x0, y0, x0+rad, y0).
		Close()
}

// PaintSpotlightGroup paints one or more AnnotateSpotlight cutouts together using an EvenOdd path
// so the outer canvas dims uniformly while every focus region stays bright and unobstructed.
func PaintSpotlightGroup(p *ui.Painter, box ui.Rect, visCrop CropRect, spotlights []Annotation) {
	if len(spotlights) == 0 || box.W <= 1 || box.H <= 1 {
		return
	}
	cw := visCrop.Width()
	ch := visCrop.Height()
	if cw <= 0 || ch <= 0 {
		return
	}
	toScr := func(nx, ny float64) (float32, float32) {
		tx := (nx - visCrop.Left) / cw
		ty := (ny - visCrop.Top) / ch
		return box.X + float32(tx)*box.W, box.Y + float32(ty)*box.H
	}
	base := float32(math.Min(float64(box.W)/cw, float64(box.H)/ch))

	var maxDim float32
	maskPath := (&ui.Path{}).FillRule(ui.EvenOdd)
	maskPath.MoveTo(box.X, box.Y).
		LineTo(box.X+box.W, box.Y).
		LineTo(box.X+box.W, box.Y+box.H).
		LineTo(box.X, box.Y+box.H).
		Close()

	for _, ann := range spotlights {
		if ann.Kind != AnnotateSpotlight {
			continue
		}
		if d := ann.EffectiveSpotlightDim(); d > maxDim {
			maxDim = d
		}
		x0, y0 := toScr(math.Min(ann.X0, ann.X1), math.Min(ann.Y0, ann.Y1))
		x1, y1 := toScr(math.Max(ann.X0, ann.X1), math.Max(ann.Y0, ann.Y1))
		appendSpotlightCutoutSubpath(maskPath, x0, y0, x1, y1, base, ann.SpotlightShape)
	}
	if maxDim <= 0 {
		return
	}
	p.FillPath(maskPath, ui.RGBA(0, 0, 0, maxDim))

	// Crisp subtle luminous rim around each spotlight focus zone.
	rimW := max(base*0.0022, 1.5)
	for _, ann := range spotlights {
		if ann.Kind != AnnotateSpotlight {
			continue
		}
		x0, y0 := toScr(math.Min(ann.X0, ann.X1), math.Min(ann.Y0, ann.Y1))
		x1, y1 := toScr(math.Max(ann.X0, ann.X1), math.Max(ann.Y0, ann.Y1))
		rimPath := &ui.Path{}
		appendSpotlightCutoutSubpath(rimPath, x0, y0, x1, y1, base, ann.SpotlightShape)
		rimCol := ui.RGBA(255, 255, 255, 0.72)
		if ann.Color.A > 0 && (ann.Color.R != 0 || ann.Color.G != 0 || ann.Color.B != 0) {
			rimCol = ui.RGBA(ann.Color.R, ann.Color.G, ann.Color.B, 0.78)
		}
		p.StrokePath(rimPath, rimW, rimCol)
	}
}

// buildSmoothInkPath builds one round-capped path holding every freehand stroke as its own sub-path,
// smoothed with quadratic Béziers through segment midpoints (control = each sampled vertex), offset
// down by offY screen pixels (for the soft drop shadow). A single-point stroke becomes a round dot.
func buildSmoothInkPath(strokes [][][2]float64, toScr func(nx, ny float64) (float32, float32), offY float32) *ui.Path {
	path := (&ui.Path{}).Cap(ui.RoundCap).Join(ui.RoundJoin)
	for _, s := range strokes {
		n := len(s)
		if n == 0 {
			continue
		}
		x0, y0 := toScr(s[0][0], s[0][1])
		y0 += offY
		path.MoveTo(x0, y0)
		switch n {
		case 1:
			path.LineTo(x0+0.01, y0)
		case 2:
			x1, y1 := toScr(s[1][0], s[1][1])
			path.LineTo(x1, y1+offY)
		default:
			for i := 1; i < n-1; i++ {
				cx, cy := toScr(s[i][0], s[i][1])
				nx, ny := toScr(s[i+1][0], s[i+1][1])
				cy += offY
				ny += offY
				path.QuadTo(cx, cy, (cx+nx)*0.5, (cy+ny)*0.5)
			}
			lx, ly := toScr(s[n-1][0], s[n-1][1])
			path.LineTo(lx, ly+offY)
		}
	}
	return path
}

func rasterizeVectorRunOverlay(w, h int, crop CropRect, run []Annotation) *image.RGBA {
	tt := ui.NewTester(func(c *ui.Context) {
		c.Root().Background(ui.Transparent)
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			for i := 0; i < len(run); {
				if run[i].Kind == AnnotateSpotlight {
					j := i + 1
					for j < len(run) && run[j].Kind == AnnotateSpotlight {
						j++
					}
					PaintSpotlightGroup(p, r, crop, run[i:j])
					i = j
					continue
				}
				PaintVectorAnnotation(p, r, crop, run[i])
				i++
			}
		})
	}, w, h)
	// ui.NewTester settles the initial frame; calling tt.Frame() again would rasterize twice.
	return tt.Image()
}

// RasterizeAnnotations composites all annotations (Mosaic + Vector/Step/Text) onto dst
// in exact z-order (items[0..N-1]), guaranteeing 100% WYSIWYG parity with the live GPU stage.
func RasterizeAnnotations(dst *image.NRGBA, crop CropRect, items []Annotation) {
	if dst == nil || len(items) == 0 {
		return
	}
	w := dst.Bounds().Dx()
	h := dst.Bounds().Dy()
	if w <= 0 || h <= 0 {
		return
	}

	flushVectors := func(run []Annotation) {
		if len(run) == 0 {
			return
		}
		overlay := rasterizeVectorRunOverlay(w, h, crop, run) // premultiplied *image.RGBA
		compositePremulOverNRGBA(dst, overlay)
	}

	var vecRun []Annotation
	for _, item := range items {
		if item.Kind == AnnotateSelect || item.Kind == AnnotateEraser {
			continue
		}
		if item.Kind == AnnotateMosaic {
			if len(vecRun) > 0 {
				flushVectors(vecRun)
				vecRun = vecRun[:0]
			}
			ApplyMosaicAnnotation(dst, crop, item)
			continue
		}
		vecRun = append(vecRun, item)
	}
	if len(vecRun) > 0 {
		flushVectors(vecRun)
	}
}

func compositePremulOverNRGBA(dst *image.NRGBA, overlay *image.RGBA) {
	w := min(dst.Bounds().Dx(), overlay.Bounds().Dx())
	h := min(dst.Bounds().Dy(), overlay.Bounds().Dy())
	if w <= 0 || h <= 0 {
		return
	}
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
				do := dRow + x*4
				if oa == 255 {
					dst.Pix[do+0] = overlay.Pix[oo+0]
					dst.Pix[do+1] = overlay.Pix[oo+1]
					dst.Pix[do+2] = overlay.Pix[oo+2]
					dst.Pix[do+3] = 255
					continue
				}
				sr := exportU8ToF64[overlay.Pix[oo+0]]
				sg := exportU8ToF64[overlay.Pix[oo+1]]
				sb := exportU8ToF64[overlay.Pix[oo+2]]
				sa := exportU8ToF64[oa]

				da := exportU8ToF64[dst.Pix[do+3]]
				dr := exportU8ToF64[dst.Pix[do+0]] * da
				dg := exportU8ToF64[dst.Pix[do+1]] * da
				db := exportU8ToF64[dst.Pix[do+2]] * da

				inv := 1.0 - sa
				outA := sa + da*inv
				if outA <= 1e-6 {
					continue
				}
				invOutA := 1.0 / outA
				dst.Pix[do+0] = uint8(clamp01((sr+dr*inv)*invOutA)*255.0 + 0.5)
				dst.Pix[do+1] = uint8(clamp01((sg+dg*inv)*invOutA)*255.0 + 0.5)
				dst.Pix[do+2] = uint8(clamp01((sb+db*inv)*invOutA)*255.0 + 0.5)
				dst.Pix[do+3] = uint8(clamp01(outA)*255.0 + 0.5)
			}
		}
	})
}

// rasterizeBrushMask computes the 1px anti-aliased brush stroke coverage [0..255] over bounds
// using tight per-segment local AABB iteration parallelized by horizontal bands.
func rasterizeBrushMask(brushPts [][2]float64, brushRadius float64, bounds image.Rectangle) []uint8 {
	bw, bh := bounds.Dx(), bounds.Dy()
	mask := make([]uint8, bw*bh)
	if len(brushPts) == 0 || bw <= 0 || bh <= 0 {
		return mask
	}
	maxR := brushRadius + 0.5
	maxR2 := maxR * maxR
	pad := brushRadius + 1.5

	parallelExportRows(bw, bh, func(y0, y1 int) {
		bandMinY := float64(bounds.Min.Y + y0)
		bandMaxY := float64(bounds.Min.Y + y1)

		stampSeg := func(ax0, ay0, ax1, ay1 float64, isPoint bool) {
			if math.Max(ay0, ay1)+pad < bandMinY || math.Min(ay0, ay1)-pad > bandMaxY {
				return
			}
			lx0 := max(int(math.Floor(math.Min(ax0, ax1)-pad))-bounds.Min.X, 0)
			ly0 := max(int(math.Floor(math.Min(ay0, ay1)-pad))-bounds.Min.Y, y0)
			lx1 := min(int(math.Ceil(math.Max(ax0, ax1)+pad))-bounds.Min.X, bw)
			ly1 := min(int(math.Ceil(math.Max(ay0, ay1)+pad))-bounds.Min.Y, y1)
			if lx1 <= lx0 || ly1 <= ly0 {
				return
			}
			dx, dy := ax1-ax0, ay1-ay0
			l2 := dx*dx + dy*dy
			if l2 < 1e-6 {
				isPoint = true
			}
			for ly := ly0; ly < ly1; ly++ {
				py := float64(bounds.Min.Y+ly) + 0.5
				rowOff := ly * bw
				for lx := lx0; lx < lx1; lx++ {
					if mask[rowOff+lx] == 255 {
						continue
					}
					px := float64(bounds.Min.X+lx) + 0.5
					var d2 float64
					if isPoint {
						ex, ey := px-ax0, py-ay0
						d2 = ex*ex + ey*ey
					} else {
						t := clamp01(((px-ax0)*dx + (py-ay0)*dy) / l2)
						ex, ey := px-(ax0+t*dx), py-(ay0+t*dy)
						d2 = ex*ex + ey*ey
					}
					if d2 >= maxR2 {
						continue
					}
					cov := clamp01(maxR - math.Sqrt(d2))
					c8 := uint8(math.Round(cov * 255.0))
					if c8 > mask[rowOff+lx] {
						mask[rowOff+lx] = c8
					}
				}
			}
		}

		if len(brushPts) == 1 {
			stampSeg(brushPts[0][0], brushPts[0][1], brushPts[0][0], brushPts[0][1], true)
			return
		}
		for i := 1; i < len(brushPts); i++ {
			stampSeg(brushPts[i-1][0], brushPts[i-1][1], brushPts[i][0], brushPts[i][1], false)
		}
	})
	return mask
}

// RenderMosaicBase computes the shape-masked privacy mosaic patch (Rect / Ellipse / Brush ×
// Pixelate / Gaussian Blur / Hexagonal Crystal) sampled from src WITHOUT applying ErasePaths.
// Caching this base patch allows 120Hz partial erasing via ApplyMosaicErasePaths in < 0.15ms.
func RenderMosaicBase(src *image.NRGBA, crop CropRect, ann Annotation) (*image.NRGBA, image.Rectangle) {
	if src == nil || ann.Kind != AnnotateMosaic {
		return nil, image.Rectangle{}
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	cw, ch := crop.Width(), crop.Height()
	if sw <= 0 || sh <= 0 || cw <= 0 || ch <= 0 {
		return nil, image.Rectangle{}
	}

	wf, hf := float64(sw), float64(sh)
	toPX := func(nx, ny float64) (float64, float64) {
		return float64(sb.Min.X) + ((nx-crop.Left)/cw)*wf, float64(sb.Min.Y) + ((ny-crop.Top)/ch)*hf
	}
	baseScale := math.Min(wf/cw, hf/ch)
	mult := 2.2
	if ann.Width > 0 {
		mult = ann.Width * 250.0
	}
	cell := math.Max(baseScale*0.008*mult, 2.0)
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
					fx0, fx1 = px, px
					fy0, fy1 = py, py
				} else {
					fx0 = math.Min(fx0, px)
					fx1 = math.Max(fx1, px)
					fy0 = math.Min(fy0, py)
					fy1 = math.Max(fy1, py)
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
		fx0 -= pad
		fy0 -= pad
		fx1 += pad
		fy1 += pad
	} else {
		p0x, p0y := toPX(ann.X0, ann.Y0)
		p1x, p1y := toPX(ann.X1, ann.Y1)
		fx0, fx1 = math.Min(p0x, p1x), math.Max(p0x, p1x)
		fy0, fy1 = math.Min(p0y, p1y), math.Max(p0y, p1y)
	}

	ix0 := max(int(math.Floor(fx0)), sb.Min.X)
	iy0 := max(int(math.Floor(fy0)), sb.Min.Y)
	ix1 := min(int(math.Ceil(fx1)), sb.Max.X)
	iy1 := min(int(math.Ceil(fy1)), sb.Max.Y)
	if ix1 <= ix0 || iy1 <= iy0 {
		return nil, image.Rectangle{}
	}
	bounds := image.Rect(ix0, iy0, ix1, iy1)
	bw, bh := bounds.Dx(), bounds.Dy()

	// 1. Compute filtered privacy buffer over `bounds` (scale-proportional across 512px preview & 50MP+ export!)
	var filtered *image.NRGBA
	switch ann.MosaicMode {
	case MosaicBlur:
		maxRad := max(int(math.Round(baseScale*0.35)), 64)
		rad := clampInt(int(math.Round(cell*0.85)), 2, maxRad)
		filtered = mosaicFilterBlur(src, bounds, rad)
	case MosaicCrystal:
		filtered = mosaicFilterCrystal(src, bounds, math.Max(cell*1.15, 3.0))
	default: // MosaicPixelate
		block := max(int(math.Round(cell)), 3)
		filtered = mosaicFilterPixelate(src, bounds, block)
	}

	// 2. Apply smooth 1px anti-aliased shape mask (Rect / Ellipse / Brush)
	patch := image.NewNRGBA(image.Rect(0, 0, bw, bh))
	rw := math.Max(fx1-fx0, 1.0)
	rh := math.Max(fy1-fy0, 1.0)
	cx := (fx0 + fx1) * 0.5
	cy := (fy0 + fy1) * 0.5
	halfW := rw * 0.5
	halfH := rh * 0.5
	rectRad := math.Min(math.Min(rw, rh)*0.08, math.Max(baseScale*0.008, 4.0))
	ellRX := math.Max(halfW, 0.5)
	ellRY := math.Max(halfH, 0.5)
	ellMinR := math.Min(ellRX, ellRY)

	if ann.MosaicShape == MosaicShapeBrush {
		brushMask := rasterizeBrushMask(brushPts, brushRadius, bounds)
		parallelExportRows(bw, bh, func(y0, y1 int) {
			for ly := y0; ly < y1; ly++ {
				mRow := ly * bw
				fRow := ly * filtered.Stride
				pRow := ly * patch.Stride
				sRow := (bounds.Min.Y+ly-sb.Min.Y)*src.Stride + (bounds.Min.X-sb.Min.X)*4
				for lx := 0; lx < bw; lx++ {
					m8 := brushMask[mRow+lx]
					if m8 == 0 {
						continue
					}
					fo := fRow + lx*4
					po := pRow + lx*4
					so := sRow + lx*4
					patch.Pix[po+0] = filtered.Pix[fo+0]
					patch.Pix[po+1] = filtered.Pix[fo+1]
					patch.Pix[po+2] = filtered.Pix[fo+2]
					patch.Pix[po+3] = uint8((uint32(src.Pix[so+3])*uint32(m8) + 127) / 255)
				}
			}
		})
		return patch, bounds
	}

	parallelExportRows(bw, bh, func(y0, y1 int) {
		for ly := y0; ly < y1; ly++ {
			py := float64(bounds.Min.Y+ly) + 0.5
			fRow := ly * filtered.Stride
			pRow := ly * patch.Stride
			sRow := (bounds.Min.Y+ly-sb.Min.Y)*src.Stride + (bounds.Min.X-sb.Min.X)*4
			for lx := 0; lx < bw; lx++ {
				px := float64(bounds.Min.X+lx) + 0.5
				var mask float64
				if ann.MosaicShape == MosaicShapeEllipse {
					d := math.Hypot((px-cx)/ellRX, (py-cy)/ellRY)
					mask = clamp01((1.0-d)*ellMinR + 0.5)
				} else {
					qx := math.Abs(px-cx) - (halfW - rectRad)
					qy := math.Abs(py-cy) - (halfH - rectRad)
					sdf := math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - rectRad
					mask = clamp01(0.5 - sdf)
				}
				if mask <= 1e-4 {
					continue
				}
				fo := fRow + lx*4
				po := pRow + lx*4
				so := sRow + lx*4
				srcA := float64(src.Pix[so+3])
				patch.Pix[po+0] = filtered.Pix[fo+0]
				patch.Pix[po+1] = filtered.Pix[fo+1]
				patch.Pix[po+2] = filtered.Pix[fo+2]
				patch.Pix[po+3] = uint8(math.Round(srcA * mask))
			}
		}
	})
	return patch, bounds
}

// ApplyMosaicErasePaths carves partial-eraser strokes out of a cached base mosaic patch using
// tight per-segment local AABB iteration (skipping untouched regions and keeping 120Hz drags instant).
func ApplyMosaicErasePaths(basePatch *image.NRGBA, srcBounds, patchBounds image.Rectangle, crop CropRect, erasePaths []EraserStroke) *image.NRGBA {
	if basePatch == nil || patchBounds.Empty() || len(erasePaths) == 0 {
		return basePatch
	}
	sw, sh := srcBounds.Dx(), srcBounds.Dy()
	cw, ch := crop.Width(), crop.Height()
	if sw <= 0 || sh <= 0 || cw <= 0 || ch <= 0 {
		return basePatch
	}
	bw, bh := patchBounds.Dx(), patchBounds.Dy()
	if bw <= 0 || bh <= 0 {
		return basePatch
	}

	wf, hf := float64(sw), float64(sh)
	toPX := func(nx, ny float64) (float64, float64) {
		return float64(srcBounds.Min.X) + ((nx-crop.Left)/cw)*wf, float64(srcBounds.Min.Y) + ((ny-crop.Top)/ch)*hf
	}
	baseScale := math.Min(wf/cw, hf/ch)

	maxCov := make([]uint8, bw*bh)
	dirtyMinX, dirtyMinY := bw, bh
	dirtyMaxX, dirtyMaxY := -1, -1

	stampSegment := func(ax0, ay0, ax1, ay1, rad float64, isPoint bool) {
		pad := rad + 1.5
		lx0 := max(int(math.Floor(math.Min(ax0, ax1)-pad))-patchBounds.Min.X, 0)
		ly0 := max(int(math.Floor(math.Min(ay0, ay1)-pad))-patchBounds.Min.Y, 0)
		lx1 := min(int(math.Ceil(math.Max(ax0, ax1)+pad))-patchBounds.Min.X, bw)
		ly1 := min(int(math.Ceil(math.Max(ay0, ay1)+pad))-patchBounds.Min.Y, bh)
		if lx1 <= lx0 || ly1 <= ly0 {
			return
		}
		if lx0 < dirtyMinX {
			dirtyMinX = lx0
		}
		if ly0 < dirtyMinY {
			dirtyMinY = ly0
		}
		if lx1 > dirtyMaxX {
			dirtyMaxX = lx1
		}
		if ly1 > dirtyMaxY {
			dirtyMaxY = ly1
		}
		for ly := ly0; ly < ly1; ly++ {
			py := float64(patchBounds.Min.Y+ly) + 0.5
			rowOff := ly * bw
			for lx := lx0; lx < lx1; lx++ {
				if maxCov[rowOff+lx] == 255 {
					continue
				}
				px := float64(patchBounds.Min.X+lx) + 0.5
				var d float64
				if isPoint {
					d = math.Hypot(px-ax0, py-ay0)
				} else {
					d = segDistF64(px, py, ax0, ay0, ax1, ay1)
				}
				cov := clamp01(rad + 0.5 - d)
				if cov <= 0 {
					continue
				}
				c8 := uint8(math.Round(cov * 255.0))
				if c8 > maxCov[rowOff+lx] {
					maxCov[rowOff+lx] = c8
				}
			}
		}
	}

	for _, ep := range erasePaths {
		if len(ep.Points) == 0 {
			continue
		}
		rad := math.Max(baseScale*ep.Radius, 4.0)
		if len(ep.Points) == 1 {
			px, py := toPX(ep.Points[0][0], ep.Points[0][1])
			stampSegment(px, py, px, py, rad, true)
			continue
		}
		p0x, p0y := toPX(ep.Points[0][0], ep.Points[0][1])
		for i := 1; i < len(ep.Points); i++ {
			p1x, p1y := toPX(ep.Points[i][0], ep.Points[i][1])
			stampSegment(p0x, p0y, p1x, p1y, rad, false)
			p0x, p0y = p1x, p1y
		}
	}

	if dirtyMaxX <= dirtyMinX || dirtyMaxY <= dirtyMinY {
		return basePatch
	}

	out := image.NewNRGBA(basePatch.Bounds())
	copy(out.Pix, basePatch.Pix)
	for ly := dirtyMinY; ly < dirtyMaxY; ly++ {
		covRow := ly * bw
		pRow := ly * out.Stride
		for lx := dirtyMinX; lx < dirtyMaxX; lx++ {
			c8 := maxCov[covRow+lx]
			if c8 == 0 {
				continue
			}
			po := pRow + lx*4
			a := out.Pix[po+3]
			if a == 0 {
				continue
			}
			if c8 == 255 {
				out.Pix[po+3] = 0
			} else {
				out.Pix[po+3] = uint8((int(a)*int(255-c8) + 127) / 255)
			}
		}
	}
	return out
}

// RenderMosaicPatch computes a shape-masked privacy mosaic patch (Rect / Ellipse / Brush ×
// Pixelate / Gaussian Blur / Hexagonal Crystal) sampled from src in crop coordinates,
// including any partial-eraser cutouts.
func RenderMosaicPatch(src *image.NRGBA, crop CropRect, ann Annotation) (*image.NRGBA, image.Rectangle) {
	base, bounds := RenderMosaicBase(src, crop, ann)
	if base == nil || bounds.Empty() || len(ann.ErasePaths) == 0 {
		return base, bounds
	}
	return ApplyMosaicErasePaths(base, src.Bounds(), bounds, crop, ann.ErasePaths), bounds
}

// ApplyMosaicAnnotation renders ann onto dst in-place with anti-aliased shape compositing.
func ApplyMosaicAnnotation(dst *image.NRGBA, crop CropRect, ann Annotation) {
	patch, bounds := RenderMosaicPatch(dst, crop, ann)
	if patch == nil || bounds.Empty() {
		return
	}
	bw, bh := bounds.Dx(), bounds.Dy()
	sb := dst.Bounds()
	for ly := 0; ly < bh; ly++ {
		pRow := ly * patch.Stride
		dRow := (bounds.Min.Y+ly-sb.Min.Y)*dst.Stride + (bounds.Min.X-sb.Min.X)*4
		for lx := 0; lx < bw; lx++ {
			po := pRow + lx*4
			pa := patch.Pix[po+3]
			if pa == 0 {
				continue
			}
			do := dRow + lx*4
			srcA := dst.Pix[do+3]
			if srcA == 0 {
				continue
			}
			maskFactor := clamp01(float64(pa) / float64(srcA))
			if maskFactor >= 1.0-1e-4 {
				dst.Pix[do+0] = patch.Pix[po+0]
				dst.Pix[do+1] = patch.Pix[po+1]
				dst.Pix[do+2] = patch.Pix[po+2]
				continue
			}
			inv := 1.0 - maskFactor
			dst.Pix[do+0] = uint8(math.Round(float64(patch.Pix[po+0])*maskFactor + float64(dst.Pix[do+0])*inv))
			dst.Pix[do+1] = uint8(math.Round(float64(patch.Pix[po+1])*maskFactor + float64(dst.Pix[do+1])*inv))
			dst.Pix[do+2] = uint8(math.Round(float64(patch.Pix[po+2])*maskFactor + float64(dst.Pix[do+2])*inv))
		}
	}
}

func mosaicFilterPixelate(src *image.NRGBA, bounds image.Rectangle, block int) *image.NRGBA {
	bw, bh := bounds.Dx(), bounds.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, bw, bh))
	sb := src.Bounds()
	for by := 0; by < bh; by += block {
		ye := min(by+block, bh)
		for bx := 0; bx < bw; bx += block {
			xe := min(bx+block, bw)
			var sr, sg, sbSum, sa, cnt int64
			for ly := by; ly < ye; ly++ {
				sRow := (bounds.Min.Y+ly-sb.Min.Y)*src.Stride + (bounds.Min.X-sb.Min.X)*4
				for lx := bx; lx < xe; lx++ {
					so := sRow + lx*4
					a := int64(src.Pix[so+3])
					sr += int64(src.Pix[so+0]) * a
					sg += int64(src.Pix[so+1]) * a
					sbSum += int64(src.Pix[so+2]) * a
					sa += a
					cnt++
				}
			}
			if cnt == 0 {
				continue
			}
			var r8, g8, b8, a8 uint8
			if sa > 0 {
				r8 = uint8((sr + sa/2) / sa)
				g8 = uint8((sg + sa/2) / sa)
				b8 = uint8((sbSum + sa/2) / sa)
				a8 = uint8((sa + cnt/2) / cnt)
			}
			for ly := by; ly < ye; ly++ {
				oRow := ly * out.Stride
				for lx := bx; lx < xe; lx++ {
					oo := oRow + lx*4
					out.Pix[oo+0] = r8
					out.Pix[oo+1] = g8
					out.Pix[oo+2] = b8
					out.Pix[oo+3] = a8
				}
			}
		}
	}
	return out
}

func mosaicFilterBlur(src *image.NRGBA, bounds image.Rectangle, rad int) *image.NRGBA {
	sb := src.Bounds()
	halo := rad * 2
	px0 := max(bounds.Min.X-halo, sb.Min.X)
	py0 := max(bounds.Min.Y-halo, sb.Min.Y)
	px1 := min(bounds.Max.X+halo, sb.Max.X)
	py1 := min(bounds.Max.Y+halo, sb.Max.Y)
	pw, ph := px1-px0, py1-py0
	bufA := make([]float32, pw*ph*4)
	bufB := make([]float32, pw*ph*4)

	const inv255 = float32(1.0 / 255.0)
	for y := 0; y < ph; y++ {
		sOff := (py0+y-sb.Min.Y)*src.Stride + (px0-sb.Min.X)*4
		dOff := y * pw * 4
		for x := 0; x < pw; x++ {
			so := sOff + x*4
			do := dOff + x*4
			a := float32(src.Pix[so+3]) * inv255
			bufA[do+0] = float32(src.Pix[so+0]) * a
			bufA[do+1] = float32(src.Pix[so+1]) * a
			bufA[do+2] = float32(src.Pix[so+2]) * a
			bufA[do+3] = a
		}
	}

	// 3-pass separable sliding-window box blur approximates true Gaussian blur in O(W*H)
	boxPassH := func(in, out []float32, r int) {
		invWin := float32(1.0) / float32(r*2+1)
		for y := 0; y < ph; y++ {
			row := y * pw * 4
			var sr, sg, sbSum, sa float32
			for k := -r; k <= r; k++ {
				cx := clampInt(k, 0, pw-1)
				o := row + cx*4
				sr += in[o+0]
				sg += in[o+1]
				sbSum += in[o+2]
				sa += in[o+3]
			}
			for x := 0; x < pw; x++ {
				o := row + x*4
				out[o+0] = sr * invWin
				out[o+1] = sg * invWin
				out[o+2] = sbSum * invWin
				out[o+3] = sa * invWin
				rem := clampInt(x-r, 0, pw-1)
				add := clampInt(x+r+1, 0, pw-1)
				ro := row + rem*4
				ao := row + add*4
				sr += in[ao+0] - in[ro+0]
				sg += in[ao+1] - in[ro+1]
				sbSum += in[ao+2] - in[ro+2]
				sa += in[ao+3] - in[ro+3]
			}
		}
	}
	boxPassV := func(in, out []float32, r int) {
		invWin := float32(1.0) / float32(r*2+1)
		stride := pw * 4
		for x := 0; x < pw; x++ {
			col := x * 4
			var sr, sg, sbSum, sa float32
			for k := -r; k <= r; k++ {
				cy := clampInt(k, 0, ph-1)
				o := cy*stride + col
				sr += in[o+0]
				sg += in[o+1]
				sbSum += in[o+2]
				sa += in[o+3]
			}
			for y := 0; y < ph; y++ {
				o := y*stride + col
				out[o+0] = sr * invWin
				out[o+1] = sg * invWin
				out[o+2] = sbSum * invWin
				out[o+3] = sa * invWin
				rem := clampInt(y-r, 0, ph-1)
				add := clampInt(y+r+1, 0, ph-1)
				ro := rem*stride + col
				ao := add*stride + col
				sr += in[ao+0] - in[ro+0]
				sg += in[ao+1] - in[ro+1]
				sbSum += in[ao+2] - in[ro+2]
				sa += in[ao+3] - in[ro+3]
			}
		}
	}

	rPass := max(rad/2, 2)
	for pass := 0; pass < 3; pass++ {
		boxPassH(bufA, bufB, rPass)
		boxPassV(bufB, bufA, rPass)
	}

	bw, bh := bounds.Dx(), bounds.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, bw, bh))
	offX := bounds.Min.X - px0
	offY := bounds.Min.Y - py0
	for ly := 0; ly < bh; ly++ {
		sOff := ((offY+ly)*pw + offX) * 4
		dOff := ly * out.Stride
		for lx := 0; lx < bw; lx++ {
			so := sOff + lx*4
			do := dOff + lx*4
			a := bufA[so+3]
			if a <= 1e-5 {
				continue
			}
			invA := 1.0 / a
			out.Pix[do+0] = uint8(math.Round(clampF(float64(bufA[so+0]*invA), 0, 255)))
			out.Pix[do+1] = uint8(math.Round(clampF(float64(bufA[so+1]*invA), 0, 255)))
			out.Pix[do+2] = uint8(math.Round(clampF(float64(bufA[so+2]*invA), 0, 255)))
			out.Pix[do+3] = uint8(math.Round(clampF(float64(a*255.0), 0, 255)))
		}
	}
	return out
}

func mosaicFilterCrystal(src *image.NRGBA, bounds image.Rectangle, hexW float64) *image.NRGBA {
	bw, bh := bounds.Dx(), bounds.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, bw, bh))
	sb := src.Bounds()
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
		sRow := (bounds.Min.Y+ly-sb.Min.Y)*src.Stride + (bounds.Min.X-sb.Min.X)*4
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
			so := sRow + lx*4
			fa := float64(src.Pix[so+3]) / 255.0
			acc := &grid[bestIdx]
			acc.r += float64(src.Pix[so+0]) * fa
			acc.g += float64(src.Pix[so+1]) * fa
			acc.b += float64(src.Pix[so+2]) * fa
			acc.a += fa
			acc.cnt++
		}
	}

	for ly := 0; ly < bh; ly++ {
		oRow := ly * out.Stride
		for lx := 0; lx < bw; lx++ {
			pixIdx := ly*bw + lx
			acc := grid[assign[pixIdx]]
			if acc.cnt == 0 || acc.a <= 1e-6 {
				continue
			}
			f := 1.0 + float64(facet[pixIdx])
			oo := oRow + lx*4
			out.Pix[oo+0] = uint8(math.Round(clampF((acc.r/acc.a)*f, 0, 255)))
			out.Pix[oo+1] = uint8(math.Round(clampF((acc.g/acc.a)*f, 0, 255)))
			out.Pix[oo+2] = uint8(math.Round(clampF((acc.b/acc.a)*f, 0, 255)))
			out.Pix[oo+3] = uint8(math.Round(clampF((acc.a/float64(acc.cnt))*255.0, 0, 255)))
		}
	}
	return out
}

func segmentAABBTInterval(p0, p1 [2]float64, minX, minY, maxX, maxY float64) (t0, t1 float64, ok bool) {
	t0, t1 = 0.0, 1.0
	dx := p1[0] - p0[0]
	if math.Abs(dx) < 1e-12 {
		if p0[0] < minX || p0[0] > maxX {
			return 0, 0, false
		}
	} else {
		a := (minX - p0[0]) / dx
		b := (maxX - p0[0]) / dx
		if a > b {
			a, b = b, a
		}
		t0 = math.Max(t0, a)
		t1 = math.Min(t1, b)
		if t0 > t1 {
			return 0, 0, false
		}
	}
	dy := p1[1] - p0[1]
	if math.Abs(dy) < 1e-12 {
		if p0[1] < minY || p0[1] > maxY {
			return 0, 0, false
		}
	} else {
		a := (minY - p0[1]) / dy
		b := (maxY - p0[1]) / dy
		if a > b {
			a, b = b, a
		}
		t0 = math.Max(t0, a)
		t1 = math.Min(t1, b)
		if t0 > t1 {
			return 0, 0, false
		}
	}
	return t0, t1, true
}

func segPairDistScaledF64(ax0, ay0, ax1, ay1, bx0, by0, bx1, by1, sx, sy float64) float64 {
	ax0, ay0, ax1, ay1 = ax0*sx, ay0*sy, ax1*sx, ay1*sy
	bx0, by0, bx1, by1 = bx0*sx, by0*sy, bx1*sx, by1*sy
	if segmentsIntersectF64(ax0, ay0, ax1, ay1, bx0, by0, bx1, by1) {
		return 0
	}
	d1 := segDistF64(ax0, ay0, bx0, by0, bx1, by1)
	d2 := segDistF64(ax1, ay1, bx0, by0, bx1, by1)
	d3 := segDistF64(bx0, by0, ax0, ay0, ax1, ay1)
	d4 := segDistF64(bx1, by1, ax0, ay0, ax1, ay1)
	return math.Min(math.Min(d1, d2), math.Min(d3, d4))
}

func segmentsIntersectF64(ax0, ay0, ax1, ay1, bx0, by0, bx1, by1 float64) bool {
	ccw := func(px, py, qx, qy, rx, ry float64) float64 {
		return (qx-px)*(ry-py) - (qy-py)*(rx-px)
	}
	d1 := ccw(bx0, by0, bx1, by1, ax0, ay0)
	d2 := ccw(bx0, by0, bx1, by1, ax1, ay1)
	d3 := ccw(ax0, ay0, ax1, ay1, bx0, by0)
	d4 := ccw(ax0, ay0, ax1, ay1, bx1, by1)
	if ((d1 > 0 && d2 < 0) || (d1 < 0 && d2 > 0)) && ((d3 > 0 && d4 < 0) || (d3 < 0 && d4 > 0)) {
		return true
	}
	onSeg := func(px, py, qx, qy, rx, ry float64) bool {
		return rx >= math.Min(px, qx)-1e-9 && rx <= math.Max(px, qx)+1e-9 &&
			ry >= math.Min(py, qy)-1e-9 && ry <= math.Max(py, qy)+1e-9
	}
	return (math.Abs(d1) < 1e-9 && onSeg(bx0, by0, bx1, by1, ax0, ay0)) ||
		(math.Abs(d2) < 1e-9 && onSeg(bx0, by0, bx1, by1, ax1, ay1)) ||
		(math.Abs(d3) < 1e-9 && onSeg(ax0, ay0, ax1, ay1, bx0, by0)) ||
		(math.Abs(d4) < 1e-9 && onSeg(ax0, ay0, ax1, ay1, bx1, by1))
}

func segDistF64(px, py, x0, y0, x1, y1 float64) float64 {
	dx, dy := x1-x0, y1-y0
	l2 := dx*dx + dy*dy
	if l2 < 1e-6 {
		return math.Hypot(px-x0, py-y0)
	}
	t := clamp01(((px-x0)*dx + (py-y0)*dy) / l2)
	return math.Hypot(px-(x0+t*dx), py-(y0+t*dy))
}

func segDistScaledF64(px, py, x0, y0, x1, y1, sx, sy float64) float64 {
	return segDistF64(px*sx, py*sy, x0*sx, y0*sy, x1*sx, y1*sy)
}
