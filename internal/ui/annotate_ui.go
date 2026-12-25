package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"runtime"
	"strings"
	"sync"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

// Fixed curated set of 8 high-contrast basic annotation colors (custom hues live in CustomColors / HSV picker).
var annotateSwatches = []color.NRGBA{
	{R: 0xEF, G: 0x44, B: 0x44, A: 255}, // Red
	{R: 0xF9, G: 0x73, B: 0x16, A: 255}, // Orange
	{R: 0xFA, G: 0xCC, B: 0x15, A: 255}, // Yellow
	{R: 0x22, G: 0xC5, B: 0x5E, A: 255}, // Green
	{R: 0x3B, G: 0x82, B: 0xF6, A: 255}, // Blue
	{R: 0xA8, G: 0x55, B: 0xF7, A: 255}, // Purple
	{R: 0xFF, G: 0xFF, B: 0xFF, A: 255}, // White
	{R: 0x11, G: 0x13, B: 0x18, A: 255}, // Black
}

var iconToolSpotlight = strokeIcon(`<rect x="2.2" y="2.8" width="11.6" height="10.4" rx="2" stroke-opacity="0.45"/><circle cx="8" cy="8" r="2.8"/><path d="M8 2.8v1.2M8 12v1.2M2.2 8h1.2M12.6 8h1.2"/>`)

// annotateExtraState isolates Wave 2B Annotation UI state per *AppUI via sync.Map (zero root.go conflict).
type annotateExtraState struct {
	textAlign      editor.TextAlign
	spotlightShape editor.SpotlightShape
	spotlightDim   float64 // [0.15..0.92], default 0.58
	sideTextHandle myui.Handle
}

var annotateExtraMap sync.Map // map[*AppUI]*annotateExtraState

func (a *AppUI) annExtra() *annotateExtraState {
	if v, ok := annotateExtraMap.Load(a); ok {
		return v.(*annotateExtraState)
	}
	st := &annotateExtraState{
		textAlign:      editor.TextAlignLeft,
		spotlightShape: editor.SpotlightShapeRect,
		spotlightDim:   0.58,
	}
	actual, _ := annotateExtraMap.LoadOrStore(a, st)
	return actual.(*annotateExtraState)
}

func (s *annotateExtraState) effectiveSpotlightDim() float64 {
	if s.spotlightDim <= 0.05 {
		return 0.58
	}
	return clampF64(s.spotlightDim, 0.15, 0.92)
}

// snapLine15 snaps (x1, y1) relative to (x0, y0) to the nearest 15° increment in screen space
// (unified across new Line/Arrow creation and endpoint handle dragging).
func snapLine15(x0, y0, x1, y1 float32) (float32, float32) {
	dx := float64(x1 - x0)
	dy := float64(y1 - y0)
	dist := math.Hypot(dx, dy)
	if dist < 1e-3 {
		return x1, y1
	}
	const step = math.Pi / 12.0 // 15°
	snapped := math.Round(math.Atan2(dy, dx)/step) * step
	return x0 + float32(dist*math.Cos(snapped)), y0 + float32(dist*math.Sin(snapped))
}

func (a *AppUI) selectAnnotateTool(kind editor.AnnotateKind) {
	a.commitPendingText()
	a.annotateUI.Tool = kind
	if kind == editor.AnnotatePen || kind == editor.AnnotateHighlighter {
		a.annotateUI.SelectedIdx = -1
	}
	if kind == editor.AnnotateEraser {
		a.annotateUI.SelectedIdx = -1
		if !a.annotateUI.EraserModeCustomized {
			hasPartialTarget := false
			for _, it := range a.Annotations.Items {
				if it.Kind == editor.AnnotatePen || it.Kind == editor.AnnotateHighlighter || it.Kind == editor.AnnotateMosaic {
					hasPartialTarget = true
					break
				}
			}
			a.annotateUI.EraserObjectMode = len(a.Annotations.Items) > 0 && !hasPartialTarget
		}
	}
}

func (a *AppUI) syncAnnotateFromItem(it editor.Annotation) {
	a.annotateUI.syncFromItem(it)
	ex := a.annExtra()
	if it.Kind == editor.AnnotateText {
		ex.textAlign = it.TextAlign
	}
	if it.Kind == editor.AnnotateSpotlight {
		ex.spotlightShape = it.SpotlightShape
		ex.spotlightDim = float64(it.EffectiveSpotlightDim())
	}
}

type annToolShortcutBinding struct {
	id   app.ShortcutID
	kind editor.AnnotateKind
}

var annotateToolShortcutBindings = []annToolShortcutBinding{
	{app.ShortcutAnnSelect, editor.AnnotateSelect},
	{app.ShortcutAnnArrow, editor.AnnotateArrow},
	{app.ShortcutAnnLine, editor.AnnotateLine},
	{app.ShortcutAnnRect, editor.AnnotateRect},
	{app.ShortcutAnnEllipse, editor.AnnotateEllipse},
	{app.ShortcutAnnPen, editor.AnnotatePen},
	{app.ShortcutAnnMarker, editor.AnnotateHighlighter},
	{app.ShortcutAnnStep, editor.AnnotateStep},
	{app.ShortcutAnnText, editor.AnnotateText},
	{app.ShortcutAnnMosaic, editor.AnnotateMosaic},
	{app.ShortcutAnnEraser, editor.AnnotateEraser},
	{app.ShortcutAnnSpotlight, editor.AnnotateSpotlight},
}

// handleAnnotateToolShortcut dispatches ScopeAnnotate 12-tool keyboard shortcuts cleanly.
// Intended to be wired from root.go when State.Mode == app.ModeAnnotate and no text field is focused.
func (a *AppUI) handleAnnotateToolShortcut(key myui.Key, mod myui.Modifiers) bool {
	if a == nil || a.State == nil || a.State.Mode != app.ModeAnnotate {
		return false
	}
	if a.annotateUI.EditingText || a.annotateUI.FontPickerOpen || a.annotateUI.sideTextFocused {
		return false
	}
	for _, b := range annotateToolShortcutBindings {
		kc, unbound, _ := a.State.Settings.ShortcutChord(b.id)
		if unbound || kc.IsEmpty() {
			continue
		}
		if kc.Key == key && kc.Mods == mod {
			a.selectAnnotateTool(b.kind)
			return true
		}
	}
	return false
}

// handleAnnotateSelectedKey handles precision keyboard actions on the currently selected annotation:
//   - Arrow keys: 1px nudge (Shift+Arrow: 5px nudge)
//   - Ctrl+D / Cmd+D: duplicate selected annotation
func (a *AppUI) handleAnnotateSelectedKey(key myui.Key, mod myui.Modifiers) bool {
	if a == nil || a.State == nil || a.State.Mode != app.ModeAnnotate {
		return false
	}
	if a.annotateUI.EditingText || a.annotateUI.FontPickerOpen || a.annotateUI.sideTextFocused {
		return false
	}
	idx := a.annotateUI.SelectedIdx
	if idx < 0 || idx >= len(a.Annotations.Items) {
		return false
	}

	// Ctrl+D / Cmd+D duplicates the selected annotation
	if key == myui.KeyD && (mod == myui.Cmd || mod == myui.Ctrl) {
		if ni := a.Annotations.DuplicateAt(idx); ni >= 0 {
			a.annotateUI.SelectedIdx = ni
			a.syncAnnotateFromItem(a.Annotations.Items[ni])
			return true
		}
		return false
	}

	// Arrow keys: 1px nudge, Shift+Arrow: 5px nudge
	if mod != 0 && mod != myui.Shift {
		return false
	}
	var pxDX, pxDY float64
	stepPx := 1.0
	if mod == myui.Shift {
		stepPx = 5.0
	}
	switch key {
	case myui.KeyLeft:
		pxDX = -stepPx
	case myui.KeyRight:
		pxDX = stepPx
	case myui.KeyUp:
		pxDY = -stepPx
	case myui.KeyDown:
		pxDY = stepPx
	default:
		return false
	}

	imgW, imgH := 1000.0, 1000.0
	if _, asset, _ := a.State.CurrentAsset(); asset != nil {
		sw, sh := asset.SourceDimensions()
		ew, eh := a.State.Viewport.EffectiveSize(float32(sw), float32(sh))
		if ew > 0 && eh > 0 {
			imgW, imgH = float64(ew), float64(eh)
		}
	}
	dxNorm := pxDX / imgW
	dyNorm := pxDY / imgH

	a.Annotations.RecordSnapshot()
	a.Annotations.Items[idx].MoveBy(dxNorm, dyNorm)
	return true
}

type layerDragIdx int

type mosaicThumbKey struct {
	path      string
	thumbPtr  *image.NRGBA
	tw, th    int
	maxSide   int
	rot90     int
	flipH     bool
	flipV     bool
	strDeg    float64
	perspV    float64
	perspH    float64
	hasGrade  bool
	gradeHash uint64
	vigCrop   editor.CropRect
}

const (
	mosaicFullMaxSide  = 512
	mosaicDragMaxSide  = 160
	mosaicDragThrottle = 33 * time.Millisecond
)

type mosaicBaseKey struct {
	thumbGen uint64
	shape    editor.MosaicShape
	mode     editor.MosaicMode
	x0, y0   float64
	x1, y1   float64
	width    float64
	ptsLen   int
	ptsHash  uint64
}

type cachedMosaicPatch struct {
	baseKey   mosaicBaseKey
	eraseHash uint64
	baseImg   *image.NRGBA
	bmp       *myui.Bitmap
	bounds    image.Rectangle
	tw, th    int
}

// AnnotateUIState tracks active tool, ink color, custom brush/eraser sizes, searchable system fonts,
// text/shape/mosaic styles, selection, endpoint/scale resizing, canvas panning, layer menus, live
// 2-stage mosaic caches, and WYSIWYG inline text entry.
type AnnotateUIState struct {
	Tool        editor.AnnotateKind
	ColorIdx    int
	BrushSize   float64 // Continuous custom brush / stroke / mosaic size [2..64], default 12
	EraserSize  float64 // Continuous custom eraser radius size [6..80], default 26
	SelectedIdx int     // -1 when none selected

	// Custom HSV / Hex ink color picker state
	UseCustomColor  bool
	CustomColor     color.NRGBA
	ColorPickerOpen bool
	CustomH         float64 // 0..360
	CustomS         float64 // 0..1
	CustomV         float64 // 0..1
	HexDraft        string
	draggingSV      bool
	draggingHue     bool
	svPadW          float32
	svPadH          float32
	hueBarW         float32

	// Rich Text, Shape & Mosaic Style controls synced with Right Sidebar
	TextStyle       editor.TextStyle
	TextFont        editor.TextFont
	TextFontFamily  string // Explicit system/user font family ("" = system default)
	FontPickerOpen  bool
	FontSearchQuery string
	TextScale       float64 // Normalized font height relative to image base [0.016..0.095]
	TextBold        bool
	TextItalic      bool
	TextUnderline   bool
	FillMode        editor.ShapeFill
	MosaicShape     editor.MosaicShape
	MosaicMode      editor.MosaicMode
	Opacity         float64 // [0.20..1.0]

	// Per-layer right-click context menu open flags (pre-sized before row iteration so pointers never dangle)
	layerMenuOpen []bool

	// Cached oriented+graded thumbnail and reusable per-item live mosaic bitmaps (zero GPU leak)
	mosaicThumbKey  mosaicThumbKey
	mosaicThumbGen  uint64
	mosaicLastBuild time.Time
	gradedThumb     *image.NRGBA
	mosaicPatches   []cachedMosaicPatch
	draftPatch      cachedMosaicPatch
	retiredBmps     []*myui.Bitmap

	EditingText bool
	EditingIdx  int // -1 for new text, >=0 when editing existing text item
	TextAnchorX float64
	TextAnchorY float64
	TextDraft   string

	drawing         bool
	moving          bool
	panningCanvas   bool
	panLastX        float32
	panLastY        float32
	resizing        string // "", "p0", "p1", "text-scale"
	resizeStartX    float32
	resizeStartY    float32
	resizeInitScale float64
	moveRecorded    bool
	moveLastNX      float64
	moveLastNY      float64
	draft           editor.Annotation
	inkForceNew     bool // "New Layer": the next Pen / Highlighter stroke starts a fresh ink layer

	// Dual-mode non-destructive Eraser (Partial stroke/mosaic cutout vs Object sweep delete)
	EraserObjectMode     bool
	EraserModeCustomized bool
	erasing              bool
	eraseRecorded        bool
	eraseNewStroke       bool
	erasePartialHit      bool
	eraseLastNX          float64
	eraseLastNY          float64
	eraseLastSX          float32
	eraseLastSY          float32
	sideTextSnapIdx      int
	sideTextSnapInit     bool
	sideTextFocused      bool
	sideTextDraft        string
}

func (s *AnnotateUIState) hasActiveGesture() bool {
	return s.drawing || s.erasing || s.moving || s.resizing != "" || s.panningCanvas
}

func (s *AnnotateUIState) resetActiveGestures() {
	s.drawing = false
	s.erasing = false
	s.eraseRecorded = false
	s.eraseNewStroke = false
	s.erasePartialHit = false
	s.moving = false
	s.moveRecorded = false
	s.panningCanvas = false
	s.resizing = ""
	s.draggingSV = false
	s.draggingHue = false
	s.sideTextFocused = false
	s.sideTextSnapInit = false
	s.sideTextSnapIdx = -1
}

func (s *AnnotateUIState) clearMosaicCache() {
	s.gradedThumb = nil
	s.mosaicThumbKey = mosaicThumbKey{}
	s.mosaicLastBuild = time.Time{}
	for _, mp := range s.mosaicPatches {
		if mp.bmp != nil {
			s.retiredBmps = append(s.retiredBmps, mp.bmp)
		}
	}
	if s.draftPatch.bmp != nil {
		s.retiredBmps = append(s.retiredBmps, s.draftPatch.bmp)
	}
	s.mosaicPatches = nil
	s.draftPatch = cachedMosaicPatch{}
}

func (a *AppUI) isInteractiveEditDragging() bool {
	return a.activeSliderDrag != "" ||
		a.dial.dragging ||
		a.adjustUI.curveDragKnot >= 0 ||
		strings.HasPrefix(a.cropDrag.handle, "rot-")
}

func (s *AnnotateUIState) effectiveBrushSize() float64 {
	if s.BrushSize <= 0 {
		return 12
	}
	return clampF64(s.BrushSize, 2, 64)
}

func (s *AnnotateUIState) effectiveEraserSize() float64 {
	if s.EraserSize <= 0 {
		return 26
	}
	return clampF64(s.EraserSize, 6, 80)
}

func (s *AnnotateUIState) eraserRadiusNorm() float64 {
	return s.effectiveEraserSize() * 0.00095
}

func (s *AnnotateUIState) strokeWidthNorm() float64 {
	return s.effectiveBrushSize() * 0.00065
}

func (a *AppUI) recordAnnotateSliderSnapshot(key string, pressed, canMutate bool) {
	if canMutate && (!pressed || a.activeSliderDrag != key) {
		a.Annotations.RecordSnapshot()
	}
	if pressed {
		a.activeSliderDrag = key
	}
}

func (a *AppUI) stepActiveAnnotateSize(delta float64) {
	if a.annotateUI.Tool == editor.AnnotateEraser {
		a.annotateUI.EraserSize = clampF64(math.Round(a.annotateUI.effectiveEraserSize()+delta), 6, 80)
		return
	}
	next := clampF64(math.Round(a.annotateUI.effectiveBrushSize()+delta), 2, 64)
	if next == a.annotateUI.BrushSize {
		return
	}
	a.annotateUI.BrushSize = next
	if idx := a.annotateUI.SelectedIdx; idx >= 0 && idx < len(a.Annotations.Items) && a.Annotations.Items[idx].Kind != editor.AnnotateText {
		a.Annotations.RecordSnapshot()
		a.Annotations.Items[idx].Width = a.annotateUI.strokeWidthNorm()
	}
}

func (s *AnnotateUIState) effectiveTextScale() float64 {
	if s.TextScale <= 0.005 {
		return 0.036
	}
	return clampF64(s.TextScale, 0.016, 0.095)
}

func (s *AnnotateUIState) effectiveOpacity() float64 {
	if s.Opacity <= 0.05 {
		return 1.0
	}
	return clampF64(s.Opacity, 0.20, 1.0)
}

func (s *AnnotateUIState) currentColor() color.NRGBA {
	if s.UseCustomColor {
		c := s.CustomColor
		if c.A == 0 {
			c = color.NRGBA{R: 0x38, G: 0xBD, B: 0xF8, A: 255}
		}
		c.A = 255
		return c
	}
	if s.ColorIdx < 0 || s.ColorIdx >= len(annotateSwatches) {
		return annotateSwatches[0]
	}
	return annotateSwatches[s.ColorIdx]
}

func (s *AnnotateUIState) setCustomColor(col color.NRGBA) {
	col.A = 255
	s.UseCustomColor = true
	s.CustomColor = col
	s.CustomH, s.CustomS, s.CustomV = nrgbaToHSV(col)
	s.HexDraft = fmt.Sprintf("#%02X%02X%02X", col.R, col.G, col.B)
}

func (s *AnnotateUIState) setHSV(h, sat, val float64) {
	s.CustomH = clampF64(h, 0, 360)
	s.CustomS = clampF64(sat, 0, 1)
	s.CustomV = clampF64(val, 0, 1)
	col := hsvToNRGBA(s.CustomH, s.CustomS, s.CustomV)
	s.UseCustomColor = true
	s.CustomColor = col
	s.HexDraft = fmt.Sprintf("#%02X%02X%02X", col.R, col.G, col.B)
}

func hsvToNRGBA(h, s, v float64) color.NRGBA {
	h = math.Mod(h, 360.0)
	if h < 0 {
		h += 360.0
	}
	s = clampF64(s, 0, 1)
	v = clampF64(v, 0, 1)
	c := v * s
	x := c * (1.0 - math.Abs(math.Mod(h/60.0, 2.0)-1.0))
	m := v - c
	var rf, gf, bf float64
	switch {
	case h < 60:
		rf, gf, bf = c, x, 0
	case h < 120:
		rf, gf, bf = x, c, 0
	case h < 180:
		rf, gf, bf = 0, c, x
	case h < 240:
		rf, gf, bf = 0, x, c
	case h < 300:
		rf, gf, bf = x, 0, c
	default:
		rf, gf, bf = c, 0, x
	}
	return color.NRGBA{
		R: uint8(math.Round(clampF64(rf+m, 0, 1) * 255.0)),
		G: uint8(math.Round(clampF64(gf+m, 0, 1) * 255.0)),
		B: uint8(math.Round(clampF64(bf+m, 0, 1) * 255.0)),
		A: 255,
	}
}

func nrgbaToHSV(col color.NRGBA) (h, s, v float64) {
	rf := float64(col.R) / 255.0
	gf := float64(col.G) / 255.0
	bf := float64(col.B) / 255.0
	mx := math.Max(rf, math.Max(gf, bf))
	mn := math.Min(rf, math.Min(gf, bf))
	d := mx - mn
	v = mx
	if mx > 1e-6 {
		s = d / mx
	}
	if d > 1e-6 {
		switch mx {
		case rf:
			h = 60.0 * math.Mod((gf-bf)/d, 6.0)
		case gf:
			h = 60.0 * (((bf - rf) / d) + 2.0)
		default:
			h = 60.0 * (((rf - gf) / d) + 4.0)
		}
		if h < 0 {
			h += 360.0
		}
	}
	return h, s, v
}

func parseHexColor(raw string) (color.NRGBA, bool) {
	r, g, b, _, ok := app.NormalizeHexColor(raw)
	if !ok {
		return color.NRGBA{}, false
	}
	return color.NRGBA{R: r, G: g, B: b, A: 255}, true
}

func basicSwatchIndex(col color.NRGBA) int {
	for i, sw := range annotateSwatches {
		if sw.R == col.R && sw.G == col.G && sw.B == col.B {
			return i
		}
	}
	return -1
}

func (s *AnnotateUIState) syncFromItem(it editor.Annotation) {
	matched := false
	for i, sw := range annotateSwatches {
		if sw.R == it.Color.R && sw.G == it.Color.G && sw.B == it.Color.B {
			s.ColorIdx = i
			s.UseCustomColor = false
			s.CustomColor = sw
			s.CustomH, s.CustomS, s.CustomV = nrgbaToHSV(sw)
			s.HexDraft = fmt.Sprintf("#%02X%02X%02X", sw.R, sw.G, sw.B)
			matched = true
			break
		}
	}
	if !matched && it.Color.A > 0 {
		s.setCustomColor(it.Color)
	}
	if it.Width > 0 {
		s.BrushSize = clampF64(math.Round(it.Width/0.00065), 2, 64)
	}
	if it.Opacity > 0 {
		s.Opacity = clampF64(it.Opacity, 0.20, 1.0)
	} else {
		s.Opacity = 1.0
	}
	if it.Kind == editor.AnnotateText {
		s.TextStyle = it.TextStyle
		s.TextFont = it.TextFont
		s.TextFontFamily = it.TextFontFamily()
		s.TextScale = it.EffectiveTextScale()
		s.TextBold = it.Bold
		s.TextItalic = it.Italic
		s.TextUnderline = it.Underline
	}
	if it.Kind == editor.AnnotateRect || it.Kind == editor.AnnotateEllipse {
		s.FillMode = it.FillMode
	}
	if it.Kind == editor.AnnotateMosaic {
		s.MosaicShape = it.MosaicShape
		s.MosaicMode = it.MosaicMode
	}
}

func (s *AnnotateUIState) ensureLayerMenuCap(n int) {
	if len(s.layerMenuOpen) < n {
		next := make([]bool, max(n, 16))
		copy(next, s.layerMenuOpen)
		s.layerMenuOpen = next
	}
	for i := n; i < len(s.layerMenuOpen); i++ {
		s.layerMenuOpen[i] = false
	}
}

// buildAnnotatePanelView renders the dedicated Bottom Dock of the Annotation Workspace (at Bottom(14)).
func (a *AppUI) buildAnnotatePanelView(c *myui.Context) {
	st := a.State
	tr := a.tr()
	if a.annotateUI.SelectedIdx >= len(a.Annotations.Items) {
		a.annotateUI.SelectedIdx = -1
	}

	toolSize := float32(30)
	gap := float32(3)
	padX := float32(10)
	divM := float32(3)
	if st.StageW < 420 {
		toolSize, gap, padX, divM = 24, 2, 6, 2
	} else if st.StageW < 480 {
		toolSize, gap, padX, divM = 26, 2, 8, 2
	}
	wrap := myui.Row(c.Key("ann-bottom-wrap")).
		Absolute().Bottom(0).Left(0).Right(0).
		Height(editBottomBarHeight).
		Justify(myui.Center).AlignItems(myui.Center).PassThrough()
	wrap.Children(func() {
		bar := myui.Row(c.Key("ann-bottom-dock")).
			Height(editBottomBarHeight).Padding(0, padX).Gap(gap).
			Justify(myui.Center).AlignItems(myui.Center)

		tools := []struct {
			kind  editor.AnnotateKind
			key   string
			ico   *myui.SVG
			label string
			scID  app.ShortcutID
		}{
			{editor.AnnotateSelect, "select", IconToolSelect, tr.ToolSelect, app.ShortcutAnnSelect},
			{editor.AnnotateArrow, "arrow", IconToolArrow, tr.ToolArrow, app.ShortcutAnnArrow},
			{editor.AnnotateLine, "line", IconToolLine, tr.ToolLine, app.ShortcutAnnLine},
			{editor.AnnotateRect, "box", IconToolRect, tr.ToolBox, app.ShortcutAnnRect},
			{editor.AnnotateEllipse, "ellipse", IconToolEllipse, tr.ToolEllipse, app.ShortcutAnnEllipse},
			{editor.AnnotatePen, "pen", IconToolPen, tr.ToolPen, app.ShortcutAnnPen},
			{editor.AnnotateHighlighter, "marker", IconToolMarker, tr.ToolMarker, app.ShortcutAnnMarker},
			{editor.AnnotateStep, "step", IconToolStep, tr.ToolStep, app.ShortcutAnnStep},
			{editor.AnnotateText, "text", IconToolText, tr.ToolText, app.ShortcutAnnText},
			{editor.AnnotateMosaic, "mosaic", IconToolMosaic, tr.ToolMosaic, app.ShortcutAnnMosaic},
			{editor.AnnotateSpotlight, "spotlight", iconToolSpotlight, tr.ToolSpotlight, app.ShortcutAnnSpotlight},
			{editor.AnnotateEraser, "eraser", IconToolEraser, tr.ToolEraser, app.ShortcutAnnEraser},
		}

		bar.Children(func() {
			for idx, item := range tools {
				item := item
				// Logical Fluent toolbar clusters: [Select] | [Arrow Line Box Ellipse] | [Pen Marker] | [Step Text] | [Mosaic Spotlight Eraser]
				if idx == 1 || idx == 5 || idx == 7 || idx == 9 {
					pillDivider(c, divM)
				}
				active := a.annotateUI.Tool == item.kind
				btn := myui.Box(c.Key("anntool-" + item.key)).
					Size(toolSize, toolSize).Center().
					Cursor(myui.CursorPointer).
					Tooltip(a.tipSC(item.label, item.scID)).
					Label(item.label)
				btn.Radius(bottomDockBtnRadius).Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true})
				if active {
					btn.Background(ColorActiveNeutralBg)
				} else if btn.Hovered() {
					btn.Background(ColorChromeHoverBg)
				}
				fg := ColorTextSecondary
				if active {
					fg = ColorAccentCyan
				} else if btn.Hovered() {
					fg = ColorTextPrimary
				}
				icoSz := float32(16)
				if toolSize < 26 {
					icoSz = 14
				}
				btn.Children(func() {
					myui.Icon(c, item.ico).Size(icoSz, icoSz).TextColor(fg)
				})
				if btn.Clicked() {
					a.selectAnnotateTool(item.kind)
				}
			}
		})
	})
}

// buildAnnotateDrawerView renders the dedicated Right Sidebar of the Annotation Workspace:
//   - Canvas Zoom & Pan controls
//   - 8 Curated Ink Color Swatches
//   - Contextual Text Style / Font / Bold-Italic-Underline / Size / Inline Content Editor
//   - Contextual Shape Fill Mode (Outline / Soft Fill / Solid Redact)
//   - Stroke / Mosaic Size & Opacity Sliders
//   - Live Clickable Annotation Layers + Layer Quick Actions (Front / Back / Clone / Delete)
func (a *AppUI) buildAnnotateDrawerView(c *myui.Context, drawerW float32) {
	sidePad := drawerSidePadding(drawerW)
	dotSize := float32(23)
	innerDot := float32(15)
	if drawerW < 268 {
		dotSize = 20
		innerDot = 13
	}
	st := a.State
	tr := a.tr()

	selIdx := a.annotateUI.SelectedIdx
	hasSel := selIdx >= 0 && selIdx < len(a.Annotations.Items) && !(a.annotateUI.EditingText && a.annotateUI.EditingIdx < 0)
	var selItem *editor.Annotation
	if hasSel {
		selItem = &a.Annotations.Items[selIdx]
	}
	activeKind := a.annotateUI.Tool
	if selItem != nil {
		activeKind = selItem.Kind
	}
	isEraser := a.annotateUI.Tool == editor.AnnotateEraser
	showColorInspector := !isEraser && ((activeKind != editor.AnnotateSelect && activeKind != editor.AnnotateMosaic) || a.annotateUI.EditingText)
	showTextInspector := !isEraser && (activeKind == editor.AnnotateText || a.annotateUI.EditingText)
	showFillInspector := !isEraser && (activeKind == editor.AnnotateRect || activeKind == editor.AnnotateEllipse)
	showMosaicInspector := !isEraser && activeKind == editor.AnnotateMosaic
	showSpotlightInspector := !isEraser && activeKind == editor.AnnotateSpotlight
	showStepInspector := !isEraser && activeKind == editor.AnnotateStep
	showOpacity := !isEraser && activeKind != editor.AnnotateMosaic && !showSpotlightInspector && (activeKind != editor.AnnotateSelect || a.annotateUI.EditingText)

	myui.Column(c.Key("ann-drawer-root")).
		Grow(1).Shrink(1).MinHeight(0).FillWidth().
		Children(func() {
			a.buildEditSidebarTabs(c, drawerW)

			myui.Scroll(c.Key("ann-drawer-scroll")).
				Grow(1).Shrink(1).MinHeight(0).FillWidth().
				Children(func() {
					myui.Column(c).FillWidth().Padding(12, sidePad, 16, sidePad).Gap(14).Children(func() {
					// 1. Contextual Ink Color Swatches (8 curated colors + Custom HSV/Hex picker)
					if showColorInspector {
						myui.Column(c.Key("ann-sec-color")).FillWidth().Gap(8).Children(func() {
							curSw := a.annotateUI.currentColor()
							applyColorToSelection := func(col color.NRGBA, record bool) {
								if idx := a.annotateUI.SelectedIdx; idx >= 0 && idx < len(a.Annotations.Items) {
									if a.Annotations.Items[idx].Kind != editor.AnnotateMosaic {
										if record {
											a.Annotations.RecordSnapshot()
										}
										a.Annotations.Items[idx].Color = col
									}
								}
							}
							myui.Row(c).FillWidth().AlignItems(myui.Center).Gap(6).Children(func() {
								myui.Text(c, tr.AnnColorHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
								myui.Spacer(c)
								myui.Text(c, fmt.Sprintf("#%02X%02X%02X", curSw.R, curSw.G, curSw.B)).FontSize(10.5).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextMuted).NoWrap().Shrink(0)
								customBtn := myui.Box(c.Key("ann-col-custom-toggle")).
									Height(21).Padding(0, 7).Center().Shrink(0).
									Cursor(myui.CursorPointer).Label(tr.CustomColorBtn)
								StyleMattePill(customBtn, 6, a.annotateUI.ColorPickerOpen || a.annotateUI.UseCustomColor, customBtn.Hovered())
								fg := ColorTextSecondary
								if a.annotateUI.ColorPickerOpen || a.annotateUI.UseCustomColor {
									fg = ColorTextPrimary
								}
								customBtn.Children(func() {
									myui.Text(c, tr.CustomColorBtn).FontSize(10).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
								})
								if customBtn.Clicked() {
									a.annotateUI.ColorPickerOpen = !a.annotateUI.ColorPickerOpen
									if a.annotateUI.ColorPickerOpen && a.annotateUI.HexDraft == "" {
										a.annotateUI.CustomColor = curSw
										a.annotateUI.CustomH, a.annotateUI.CustomS, a.annotateUI.CustomV = nrgbaToHSV(curSw)
										a.annotateUI.HexDraft = fmt.Sprintf("#%02X%02X%02X", curSw.R, curSw.G, curSw.B)
									}
								}
							})

							swatchCard := myui.Column(c).FillWidth()
							swatchCard.Children(func() {
								basicRow := myui.Row(c).FillWidth().Padding(4, 0).Justify(myui.SpaceBetween).AlignItems(myui.Center)
								basicRow.Children(func() {
									for i, sw := range annotateSwatches {
										i, sw := i, sw
										sel := !a.annotateUI.UseCustomColor && a.annotateUI.ColorIdx == i
										ring := myui.Box(c.Key(fmt.Sprintf("ann-col-%d", i))).
											Size(dotSize, dotSize).Radius(dotSize / 2).Center().
											Cursor(myui.CursorPointer)
										if sel {
											ring.Border(1.75, ColorTextPrimary)
										} else if ring.Hovered() {
											ring.Border(1.25, ColorSwatchHoverRing)
										}
										ring.Children(func() {
											dot := myui.Box(c).Size(innerDot, innerDot).Radius(innerDot / 2).
												Background(myui.RGB(sw.R, sw.G, sw.B))
											if !sel {
												dot.Border(1, ColorSwatchRim)
											}
										})
										if ring.Clicked() {
											a.annotateUI.UseCustomColor = false
											a.annotateUI.ColorIdx = i
											a.annotateUI.CustomColor = sw
											a.annotateUI.CustomH, a.annotateUI.CustomS, a.annotateUI.CustomV = nrgbaToHSV(sw)
											a.annotateUI.HexDraft = fmt.Sprintf("#%02X%02X%02X", sw.R, sw.G, sw.B)
											applyColorToSelection(sw, true)
										}
									}

									// 9th swatch: Spectrum custom picker disc (concentric ring when active, matching HSL swatches)
									custDot := myui.Box(c.Key("ann-col-custom")).
										Size(dotSize, dotSize).Radius(dotSize / 2).Center().
										Cursor(myui.CursorPointer).
										Tooltip(tr.CustomSwatchDotLabel).
										Label(tr.CustomSwatchDotLabel)
									custCol := a.annotateUI.CustomColor
									if custCol.A == 0 {
										custCol = color.NRGBA{R: 0x38, G: 0xBD, B: 0xF8, A: 255}
									}
									useCust := a.annotateUI.UseCustomColor
									if useCust {
										custDot.Border(1.75, ColorTextPrimary)
									} else if custDot.Hovered() {
										custDot.Border(1.25, ColorSwatchHoverRing)
									}
									custDot.Children(func() {
										disc := myui.Box(c).Size(innerDot, innerDot).Radius(innerDot / 2)
										disc.Draw(func(p *myui.Painter, r myui.Rect) {
											rad := r.W * 0.5
											if useCust {
												p.Fill(r, myui.RGB(custCol.R, custCol.G, custCol.B), rad)
											} else {
												p.Clip(r, rad, func() {
													p.FillGradient(r, myui.LinearGradient{
														Angle: 135,
														From:  myui.RGB(244, 63, 94),
														To:    myui.RGB(56, 189, 248),
													}, rad)
													p.FillGradient(r, myui.LinearGradient{
														Angle: 225,
														From:  myui.RGBA(250, 204, 21, 0.85),
														To:    myui.RGBA(168, 85, 247, 0.65),
													}, rad)
												})
												p.Stroke(r, ColorSwatchRim, rad, 1.0)
											}
										})
									})
									if custDot.Clicked() {
										if !a.annotateUI.UseCustomColor {
											a.annotateUI.setCustomColor(custCol)
											a.annotateUI.ColorPickerOpen = true
											applyColorToSelection(a.annotateUI.CustomColor, true)
										} else {
											a.annotateUI.ColorPickerOpen = !a.annotateUI.ColorPickerOpen
										}
									}
								})

								if len(st.Settings.CustomColors) > 0 {
									myui.Box(c).FillWidth().Padding(0, 8).Children(func() {
										myui.Box(c).FillWidth().Height(1).Background(ColorSettingsDivider)
									})
									curHex := fmt.Sprintf("#%02X%02X%02X", curSw.R, curSw.G, curSw.B)
									activeSavedIdx := -1
									removeIdx := -1
									custRow := myui.Row(c.Key("ann-saved-custom-row")).
										FillWidth().Padding(6, 8, 8, 8).Gap(5).AlignItems(myui.Center)
									custRow.Children(func() {
										myui.Text(c, tr.CustomSwatchesLabel).FontSize(10).FontWeight(500).TextColor(ColorTextMuted).NoWrap().Shrink(0)
										for ci, hexStr := range st.Settings.CustomColors {
											ci, hexStr := ci, hexStr
											cc, ok := parseHexColor(hexStr)
											if !ok {
												continue
											}
											isAct := a.annotateUI.UseCustomColor && strings.EqualFold(curHex, hexStr)
											if isAct {
												activeSavedIdx = ci
											}
											sdot := myui.Box(c.Key(fmt.Sprintf("ann-saved-col-%d", ci))).
												Size(20, 20).Radius(10).Center().
												Cursor(myui.CursorPointer).
												Tooltip(hexStr)
											if isAct {
												sdot.Border(1.75, ColorTextPrimary)
											} else if sdot.Hovered() {
												sdot.Border(1.25, ColorSwatchHoverRing)
											}
											sdot.Children(func() {
												inner := myui.Box(c).Size(13, 13).Radius(6.5).Background(myui.RGB(cc.R, cc.G, cc.B))
												if !isAct {
													inner.Border(1, ColorSwatchRim)
												}
											})
											if sdot.RightClicked() {
												removeIdx = ci
											}
											if sdot.Clicked() {
												a.annotateUI.setCustomColor(cc)
												applyColorToSelection(cc, true)
											}
										}
										myui.Spacer(c)
										if activeSavedIdx >= 0 {
											delBtn := myui.Box(c.Key("ann-col-del-custom")).
												Size(18, 18).Radius(9).Center().Shrink(0).
												Cursor(myui.CursorPointer).
												Tooltip(tr.RemoveCustomColorTip).
												Label(tr.RemoveCustomColorTip)
											delFg := ColorTextMuted
											if delBtn.Hovered() {
												delBtn.Background(ColorDangerSoft)
												delFg = ColorDangerText
											}
											delBtn.Children(func() {
												myui.Icon(c, IconWinClose).Size(9, 9).TextColor(delFg)
											})
											if delBtn.Clicked() {
												removeIdx = activeSavedIdx
											}
										}
									})
									if removeIdx >= 0 && removeIdx < len(st.Settings.CustomColors) {
										st.Settings.CustomColors = append(st.Settings.CustomColors[:removeIdx], st.Settings.CustomColors[removeIdx+1:]...)
										st.PersistSettings()
									}
								}
							})

							if a.annotateUI.ColorPickerOpen {
								pickerCard := myui.Column(c.Key("ann-color-picker-card")).
									FillWidth().Padding(10).Gap(8)
								StyleMatteCard(pickerCard, RadiusControl)
								pickerCard.Children(func() {
									// 2D Saturation x Value gradient pad
									svPad := myui.Box(c.Key("ann-hsv-sv-pad")).
										FillWidth().Height(112).Radius(RadiusControl).
										Cursor(myui.CursorCrosshair).
										Label(tr.CustomColorBtn)
									svPad.HandleInput(func(ev myui.InputEvent) bool {
										w := a.annotateUI.svPadW
										h := a.annotateUI.svPadH
										if w <= 1 {
											w = 208
										}
										if h <= 1 {
											h = 112
										}
										switch ev.Kind {
										case myui.InputPointerDown:
											if ev.Button != 0 {
												return false
											}
											a.annotateUI.draggingSV = true
											sat := clampF64(float64(ev.X/w), 0, 1)
											val := clampF64(1.0-float64(ev.Y/h), 0, 1)
											a.annotateUI.setHSV(a.annotateUI.CustomH, sat, val)
											applyColorToSelection(a.annotateUI.CustomColor, true)
											return true
										case myui.InputPointerMove:
											if !a.annotateUI.draggingSV {
												return false
											}
											if ev.Button < 0 {
												a.annotateUI.draggingSV = false
												return false
											}
											sat := clampF64(float64(ev.X/w), 0, 1)
											val := clampF64(1.0-float64(ev.Y/h), 0, 1)
											a.annotateUI.setHSV(a.annotateUI.CustomH, sat, val)
											applyColorToSelection(a.annotateUI.CustomColor, false)
											return true
										case myui.InputPointerUp:
											if a.annotateUI.draggingSV {
												a.annotateUI.draggingSV = false
												return true
											}
										}
										return false
									})
									pureHue := hsvToNRGBA(a.annotateUI.CustomH, 1.0, 1.0)
									curS := float32(clampF64(a.annotateUI.CustomS, 0, 1))
									curV := float32(clampF64(a.annotateUI.CustomV, 0, 1))
									svPad.Draw(func(p *myui.Painter, r myui.Rect) {
										a.annotateUI.svPadW = r.W
										a.annotateUI.svPadH = r.H
										p.Clip(r, 7, func() {
											p.FillGradient(r, myui.LinearGradient{
												Angle: 90,
												From:  myui.RGB(255, 255, 255),
												To:    myui.RGB(pureHue.R, pureHue.G, pureHue.B),
											}, 7)
											p.FillGradient(r, myui.LinearGradient{
												Angle: 180,
												From:  myui.RGBA(0, 0, 0, 0),
												To:    myui.RGB(0, 0, 0),
											}, 7)
										})
										p.Stroke(r, ColorSwatchRim, 7, 1)
										kx := r.X + curS*r.W
										ky := r.Y + (1.0-curV)*r.H
										p.Fill(myui.Rect{X: kx - 6, Y: ky - 6, W: 12, H: 12}, myui.RGBA(0, 0, 0, 0.45), 6)
										p.Stroke(myui.Rect{X: kx - 5.5, Y: ky - 5.5, W: 11, H: 11}, myui.RGB(255, 255, 255), 5.5, 1.8)
									})

									// Horizontal 0..360 Hue Rainbow Bar
									hueBar := myui.Box(c.Key("ann-hsv-hue-bar")).
										FillWidth().Height(14).Radius(7).
										Cursor(myui.CursorPointer).
										Label("Hue")
									hueBar.HandleInput(func(ev myui.InputEvent) bool {
										w := a.annotateUI.hueBarW
										if w <= 1 {
											w = 208
										}
										switch ev.Kind {
										case myui.InputPointerDown:
											if ev.Button != 0 {
												return false
											}
											a.annotateUI.draggingHue = true
											hue := clampF64(float64(ev.X/w)*360.0, 0, 359.9)
											a.annotateUI.setHSV(hue, a.annotateUI.CustomS, a.annotateUI.CustomV)
											applyColorToSelection(a.annotateUI.CustomColor, true)
											return true
										case myui.InputPointerMove:
											if !a.annotateUI.draggingHue {
												return false
											}
											if ev.Button < 0 {
												a.annotateUI.draggingHue = false
												return false
											}
											hue := clampF64(float64(ev.X/w)*360.0, 0, 359.9)
											a.annotateUI.setHSV(hue, a.annotateUI.CustomS, a.annotateUI.CustomV)
											applyColorToSelection(a.annotateUI.CustomColor, false)
											return true
										case myui.InputPointerUp:
											if a.annotateUI.draggingHue {
												a.annotateUI.draggingHue = false
												return true
											}
										}
										return false
									})
									curHFrac := float32(clampF64(a.annotateUI.CustomH/360.0, 0, 1))
									hueBar.Draw(func(p *myui.Painter, r myui.Rect) {
										a.annotateUI.hueBarW = r.W
										stops := []myui.Color{
											myui.RGB(255, 0, 0),
											myui.RGB(255, 255, 0),
											myui.RGB(0, 255, 0),
											myui.RGB(0, 255, 255),
											myui.RGB(0, 0, 255),
											myui.RGB(255, 0, 255),
											myui.RGB(255, 0, 0),
										}
										p.Clip(r, 7, func() {
											segW := r.W / 6.0
											for i := 0; i < 6; i++ {
												seg := myui.Rect{X: r.X + float32(i)*segW, Y: r.Y, W: segW + 0.6, H: r.H}
												p.FillGradient(seg, myui.LinearGradient{
													Angle: 90,
													From:  stops[i],
													To:    stops[i+1],
												}, 0)
											}
										})
										p.Stroke(r, ColorSwatchRim, 7, 1)
										tx := clamp32F(r.X+curHFrac*r.W, r.X+5, r.X+r.W-5)
										p.Fill(myui.Rect{X: tx - 4.5, Y: r.Y + 1.5, W: 9, H: r.H - 3}, myui.RGB(255, 255, 255), 4.5)
										p.Stroke(myui.Rect{X: tx - 4.5, Y: r.Y + 1.5, W: 9, H: r.H - 3}, myui.RGBA(0, 0, 0, 0.55), 4.5, 1)
									})

									// Live Hex input row
									prevHex := a.annotateUI.HexDraft
									hexRow := myui.Row(c.Key("ann-hex-row")).FillWidth().Gap(8).AlignItems(myui.Center)
									hexRow.Children(func() {
										previewCol := a.annotateUI.currentColor()
										myui.Box(c).Size(18, 18).Radius(9).Shrink(0).
											Background(myui.RGB(previewCol.R, previewCol.G, previewCol.B)).
											Border(1, ColorSwatchHoverRing)
										myui.Text(c, tr.HexColorLabel).FontSize(10.5).FontWeight(500).TextColor(ColorTextMuted).NoWrap().Shrink(0)
										inpBox := myui.Row(c).Grow(1).Height(26).Padding(0, 8).AlignItems(myui.Center)
										StyleSegmentedTrack(inpBox, 7)
										inpBox.Children(func() {
											hexInp := myui.TextInputBase(c.Key("ann-hex-input"), &a.annotateUI.HexDraft).
												Grow(1).FontSize(11).Font(FontMono).
												Background(myui.Transparent).
												Border(0, myui.Transparent).
												Padding(0).
												FocusRingColor(myui.Transparent).
												TextColor(ColorTextPrimary).
												Placeholder("#38BDF8").
												Label(tr.HexColorLabel)
											submitted := hexInp.Submitted()
											if a.annotateUI.HexDraft != prevHex || submitted {
												if parsed, ok := parseHexColor(a.annotateUI.HexDraft); ok {
													a.annotateUI.UseCustomColor = true
													a.annotateUI.CustomColor = parsed
													a.annotateUI.CustomH, a.annotateUI.CustomS, a.annotateUI.CustomV = nrgbaToHSV(parsed)
													if submitted {
														a.annotateUI.HexDraft = fmt.Sprintf("#%02X%02X%02X", parsed.R, parsed.G, parsed.B)
													}
													applyColorToSelection(parsed, true)
												}
											}
										})
										saveBtn := myui.Box(c.Key("ann-col-save-custom")).
											Size(26, 26).Center().Shrink(0).
											Cursor(myui.CursorPointer).
											Tooltip(tr.SaveCustomColorTip).
											Label(tr.SaveCustomColorTip)
										curHex := fmt.Sprintf("#%02X%02X%02X", previewCol.R, previewCol.G, previewCol.B)
										alreadySaved := basicSwatchIndex(previewCol) >= 0
										if !alreadySaved {
											for _, h := range st.Settings.CustomColors {
												if strings.EqualFold(h, curHex) {
													alreadySaved = true
													break
												}
											}
										}
										StyleMattePill(saveBtn, 7, alreadySaved, saveBtn.Hovered())
										saveIco := IconPlus
										saveFg := ColorTextPrimary
										if alreadySaved {
											saveIco = IconCheck
											saveFg = ColorAccentBright
										}
										saveBtn.Children(func() {
											myui.Icon(c, saveIco).Size(12.5, 12.5).TextColor(saveFg)
										})
										if saveBtn.Clicked() && !alreadySaved {
											if len(st.Settings.CustomColors) >= 6 {
												st.Settings.CustomColors = append(st.Settings.CustomColors[1:], curHex)
											} else {
												st.Settings.CustomColors = append(st.Settings.CustomColors, curHex)
											}
											a.annotateUI.setCustomColor(previewCol)
											st.Settings.Sanitize()
											st.PersistSettings()
										}
									})
								})
							}
						})
					}

					// 3. Contextual Text Style, Typography & Direct Text Editor (Right Sidebar!)
					if showTextInspector {
						a.buildAnnotateTextSidebarSection(c, selItem)
					}

					// 4. Contextual Shape Fill Mode (Outline / Soft Fill / Solid Redact)
					if showFillInspector {
						myui.Column(c.Key("ann-sec-fill")).FillWidth().Gap(7).Children(func() {
							myui.Text(c, tr.FillHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)
							fTrack := myui.Row(c).FillWidth().Padding(2).Gap(2)
							StyleSegmentedTrack(fTrack, RadiusControl)
							curFill := a.annotateUI.FillMode
							if selItem != nil && (selItem.Kind == editor.AnnotateRect || selItem.Kind == editor.AnnotateEllipse) {
								curFill = selItem.FillMode
							}
							fills := []struct {
								mode  editor.ShapeFill
								key   string
								label string
							}{
								{editor.ShapeFillNone, "none", tr.FillOutline},
								{editor.ShapeFillSoft, "soft", tr.FillSoft},
								{editor.ShapeFillSolid, "solid", tr.FillSolid},
							}
							fTrack.Children(func() {
								for _, opt := range fills {
									opt := opt
									act := curFill == opt.mode
									b := myui.Box(c.Key("ann-fill-" + opt.key)).Grow(1).Height(26).Center().Cursor(myui.CursorPointer).Label(opt.label)
									StyleMattePill(b, RadiusSubControl, act, b.Hovered())
									fg := ColorTextSecondary
									if act {
										fg = ColorTextPrimary
									}
									b.Children(func() {
										myui.Text(c, opt.label).FontSize(11).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
									})
									if b.Clicked() {
										a.annotateUI.FillMode = opt.mode
										if selItem != nil && (selItem.Kind == editor.AnnotateRect || selItem.Kind == editor.AnnotateEllipse) {
											a.Annotations.RecordSnapshot()
											a.Annotations.Items[selIdx].FillMode = opt.mode
										}
									}
								}
							})
						})
					}

					// 4b. Contextual Mosaic Shape & Style Controls (Rect/Ellipse/Brush x Pixelate/Blur/Crystal)
					if showMosaicInspector {
						curShape := a.annotateUI.MosaicShape
						curMode := a.annotateUI.MosaicMode
						if selItem != nil && selItem.Kind == editor.AnnotateMosaic {
							curShape = selItem.MosaicShape
							curMode = selItem.MosaicMode
						}
						myui.Column(c.Key("ann-sec-mosaic")).FillWidth().Gap(9).Children(func() {
							myui.Column(c).FillWidth().Gap(6).Children(func() {
								myui.Text(c, tr.MosaicShapeHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
								shTrack := myui.Row(c.Key("ann-mosaic-shape-bar")).FillWidth().Padding(2).Gap(2)
								StyleSegmentedTrack(shTrack, RadiusControl)
								shapes := []struct {
									sh    editor.MosaicShape
									key   string
									label string
								}{
									{editor.MosaicShapeRect, "rect", tr.MosaicShapeRect},
									{editor.MosaicShapeEllipse, "ellipse", tr.MosaicShapeEllipse},
									{editor.MosaicShapeBrush, "brush", tr.MosaicShapeBrush},
								}
								shTrack.Children(func() {
									for _, opt := range shapes {
										opt := opt
										act := curShape == opt.sh
										b := myui.Box(c.Key("ann-mshape-" + opt.key)).Grow(1).Height(26).Center().Cursor(myui.CursorPointer).Label(opt.label)
										StyleMattePill(b, RadiusSubControl, act, b.Hovered())
										fg := ColorTextSecondary
										if act {
											fg = ColorTextPrimary
										}
										b.Children(func() {
											myui.Text(c, opt.label).FontSize(11).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
										})
										if b.Clicked() {
											a.annotateUI.MosaicShape = opt.sh
											if selItem != nil && selItem.Kind == editor.AnnotateMosaic {
												a.Annotations.RecordSnapshot()
												it := &a.Annotations.Items[selIdx]
												if it.MosaicShape == editor.MosaicShapeBrush && opt.sh != editor.MosaicShapeBrush {
													it.X0, it.Y0, it.X1, it.Y1 = it.BoundsNorm()
												}
												it.MosaicShape = opt.sh
												if opt.sh == editor.MosaicShapeBrush && len(it.Points) < 2 {
													it.Points = [][2]float64{{it.X0, it.Y0}, {it.X1, it.Y1}}
												}
											}
										}
									}
								})
							})

							myui.Column(c).FillWidth().Gap(6).Children(func() {
								myui.Text(c, tr.MosaicModeHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
								mdTrack := myui.Row(c.Key("ann-mosaic-mode-bar")).FillWidth().Padding(2).Gap(2)
								StyleSegmentedTrack(mdTrack, RadiusControl)
								modes := []struct {
									md    editor.MosaicMode
									key   string
									label string
								}{
									{editor.MosaicPixelate, "pixel", tr.MosaicModePixel},
									{editor.MosaicBlur, "blur", tr.MosaicModeBlur},
									{editor.MosaicCrystal, "crystal", tr.MosaicModeCrystal},
								}
								mdTrack.Children(func() {
									for _, opt := range modes {
										opt := opt
										act := curMode == opt.md
										b := myui.Box(c.Key("ann-mmode-" + opt.key)).Grow(1).Height(26).Center().Cursor(myui.CursorPointer).Label(opt.label)
										StyleMattePill(b, RadiusSubControl, act, b.Hovered())
										fg := ColorTextSecondary
										if act {
											fg = ColorTextPrimary
										}
										b.Children(func() {
											myui.Text(c, opt.label).FontSize(10.5).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
										})
										if b.Clicked() {
											a.annotateUI.MosaicMode = opt.md
											if selItem != nil && selItem.Kind == editor.AnnotateMosaic {
												a.Annotations.RecordSnapshot()
												a.Annotations.Items[selIdx].MosaicMode = opt.md
											}
										}
									}
								})
							})
						})
					}

					// 4c. Contextual Spotlight Focus Cutout Shape & Dimming Controls
					if showSpotlightInspector {
						ex := a.annExtra()
						curSpShape := ex.spotlightShape
						curSpDim := ex.effectiveSpotlightDim() * 100.0
						if selItem != nil && selItem.Kind == editor.AnnotateSpotlight {
							curSpShape = selItem.SpotlightShape
							curSpDim = float64(selItem.EffectiveSpotlightDim()) * 100.0
						}
						myui.Column(c.Key("ann-sec-spotlight")).FillWidth().Gap(9).Children(func() {
							myui.Column(c).FillWidth().Gap(6).Children(func() {
								myui.Text(c, tr.ToolSpotlight).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
								spTrack := myui.Row(c.Key("ann-spotlight-shape-bar")).FillWidth().Padding(2).Gap(2)
								StyleSegmentedTrack(spTrack, RadiusControl)
								spShapes := []struct {
									sh    editor.SpotlightShape
									key   string
									label string
								}{
									{editor.SpotlightShapeRect, "rect", tr.SpotlightShapeRect},
									{editor.SpotlightShapeEllipse, "ellipse", tr.SpotlightShapeEllipse},
								}
								spTrack.Children(func() {
									for _, opt := range spShapes {
										opt := opt
										act := curSpShape == opt.sh
										b := myui.Box(c.Key("ann-spshape-" + opt.key)).Grow(1).Height(26).Center().Cursor(myui.CursorPointer).Label(opt.label)
										StyleMattePill(b, RadiusSubControl, act, b.Hovered())
										fg := ColorTextSecondary
										if act {
											fg = ColorTextPrimary
										}
										b.Children(func() {
											myui.Text(c, opt.label).FontSize(11).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
										})
										if b.Clicked() {
											ex.spotlightShape = opt.sh
											if selItem != nil && selItem.Kind == editor.AnnotateSpotlight {
												a.Annotations.RecordSnapshot()
												a.Annotations.Items[selIdx].SpotlightShape = opt.sh
											}
										}
									}
								})
							})

							prevDim := curSpDim
							myui.Column(c.Key("ann-spotlight-dim-sec")).FillWidth().Gap(4).Children(func() {
								myui.Row(c).FillWidth().AlignItems(myui.Center).Children(func() {
									myui.Text(c, tr.SpotlightDimLabel).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)
									myui.Spacer(c)
									myui.Text(c, fmt.Sprintf("%d%%", int(math.Round(curSpDim)))).
										FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorAccentBright)
								})
								sl := myui.SliderBase(c.Key("ann-spotlight-dim-slider"), &curSpDim, 15, 92).
									FillWidth().Height(20).Padding(0, 6).Cursor(myui.CursorPointer).Label(tr.SpotlightDimLabel)
								if !sl.Pressed() && a.activeSliderDrag == "ann-spotlight-dim-slider" {
									a.activeSliderDrag = ""
								}
								hot := sl.Hovered() || sl.Pressed()
								sl.Draw(func(p *myui.Painter, r myui.Rect) {
									midY := r.Y + r.H/2
									pad := float32(6)
									tw := max(r.W-2*pad, 1)
									tx := r.X + pad
									p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: tw, H: 3.0}, ColorSliderTrack, 1.5)
									t := clamp01F32(float32((curSpDim - 15.0) / 77.0))
									kx := tx + t*tw
									p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: kx - tx, H: 3.0}, ColorAccentCyan, 1.5)
									drawFluentSliderThumb(p, kx, midY, 6.2, hot, sl.Pressed())
								})
								if math.Abs(curSpDim-prevDim) > 0.2 {
									ex.spotlightDim = clampF64(curSpDim/100.0, 0.15, 0.92)
									canMutate := hasSel && selItem != nil && selItem.Kind == editor.AnnotateSpotlight
									a.recordAnnotateSliderSnapshot("ann-spotlight-dim-slider", sl.Pressed(), canMutate)
									if canMutate {
										a.Annotations.Items[selIdx].Opacity = ex.spotlightDim
									}
								}
							})
						})
					}

					// 4d. Contextual Step Badge Start Number Stepper
					if showStepInspector {
						stepStart := a.Annotations.EffectiveStepStart()
						myui.Row(c.Key("ann-sec-step-start")).FillWidth().Height(28).Gap(8).AlignItems(myui.Center).Children(func() {
							myui.Text(c, tr.StepStartLabel).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
							myui.Spacer(c)
							stepCtrl := myui.Row(c.Key("ann-step-start-ctrl")).Height(26).Padding(2).Gap(4).AlignItems(myui.Center)
							StyleSegmentedTrack(stepCtrl, RadiusControl)
							stepCtrl.Children(func() {
								decBtn := myui.Box(c.Key("ann-step-start-dec")).Size(22, 22).Center().Radius(RadiusSubControl).
									Cursor(myui.CursorPointer).Label(tr.StepStartLabel + " -")
								if stepStart > 1 && decBtn.Hovered() {
									decBtn.Background(ColorChromeHoverBg)
								}
								decCol := ColorTextMuted
								if stepStart > 1 {
									decCol = ColorTextPrimary
								}
								decBtn.Children(func() { myui.Icon(c, IconMinus).Size(10, 10).TextColor(decCol) })
								if stepStart > 1 && decBtn.Clicked() {
									a.Annotations.RenumberSteps(stepStart - 1)
								}

								myui.Text(c, fmt.Sprintf("%d", stepStart)).
									MinWidth(22).FontSize(11).Font(FontMono).FontWeight(600).FontFeatures("tnum").
									TextColor(ColorAccentBright).NoWrap()

								incBtn := myui.Box(c.Key("ann-step-start-inc")).Size(22, 22).Center().Radius(RadiusSubControl).
									Cursor(myui.CursorPointer).Label(tr.StepStartLabel + " +")
								if stepStart < 99 && incBtn.Hovered() {
									incBtn.Background(ColorChromeHoverBg)
								}
								incCol := ColorTextMuted
								if stepStart < 99 {
									incCol = ColorTextPrimary
								}
								incBtn.Children(func() { myui.Icon(c, IconPlus).Size(10, 10).TextColor(incCol) })
								if stepStart < 99 && incBtn.Clicked() {
									a.Annotations.RenumberSteps(stepStart + 1)
								}
							})
						})
					}

					// 4e. Contextual Dual-Mode Eraser Controls (Partial stroke/mosaic vs Object sweep)
					if isEraser {
						myui.Column(c.Key("ann-sec-eraser")).FillWidth().Gap(7).Children(func() {
							myui.Text(c, tr.EraserModeHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
							erTrack := myui.Row(c.Key("ann-eraser-mode-bar")).FillWidth().Padding(2).Gap(2)
							StyleSegmentedTrack(erTrack, RadiusControl)
							erModes := []struct {
								obj   bool
								key   string
								label string
							}{
								{false, "partial", tr.EraserModePartial},
								{true, "object", tr.EraserModeObject},
							}
							erTrack.Children(func() {
								for _, opt := range erModes {
									opt := opt
									act := a.annotateUI.EraserObjectMode == opt.obj
									b := myui.Box(c.Key("ann-ermode-" + opt.key)).Grow(1).Height(26).Center().Cursor(myui.CursorPointer).Label(opt.label)
									StyleMattePill(b, RadiusSubControl, act, b.Hovered())
									fg := ColorTextSecondary
									if act {
										fg = ColorTextPrimary
									}
									b.Children(func() {
										myui.Text(c, opt.label).FontSize(11).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
									})
									if b.Clicked() {
										a.annotateUI.EraserObjectMode = opt.obj
										a.annotateUI.EraserModeCustomized = true
									}
								}
							})
						})
					}

					// 5. Continuous Stroke / Mosaic / Eraser Size Slider (Mosaic omits ink color dot; Spotlight omits stroke size)
					if !showTextInspector && !showSpotlightInspector {
						isMosaic := !isEraser && activeKind == editor.AnnotateMosaic
						sizeHeading := tr.AnnSizeHeading
						minSz, maxSz := 2.0, 64.0
						szVal := a.annotateUI.effectiveBrushSize()
						if isEraser {
							sizeHeading = tr.EraserSizeHeading
							minSz, maxSz = 6.0, 80.0
							szVal = a.annotateUI.effectiveEraserSize()
						} else if isMosaic {
							curMosaicShape := a.annotateUI.MosaicShape
							if selItem != nil && selItem.Kind == editor.AnnotateMosaic {
								curMosaicShape = selItem.MosaicShape
							}
							if curMosaicShape == editor.MosaicShapeBrush {
								sizeHeading = tr.MosaicBrushHeading
							} else {
								sizeHeading = tr.MosaicGrainHeading
							}
						}
						if !isEraser && selItem != nil && selItem.Width > 0 {
							szVal = clampF64(math.Round(selItem.Width/0.00065), minSz, maxSz)
						}
						prevSz := szVal
						dotD := clamp32F(float32(4.0+((szVal-minSz)/(maxSz-minSz))*11.0), 4.0, 15.0)
						myui.Column(c.Key("ann-sec-size")).FillWidth().Gap(5).Children(func() {
							myui.Row(c).FillWidth().AlignItems(myui.Center).Gap(6).Children(func() {
								myui.Text(c, sizeHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
								myui.Spacer(c)
								if !isMosaic {
									previewWrap := myui.Box(c).Size(16, 16).Center().Shrink(0)
									previewWrap.Children(func() {
										dot := myui.Box(c).Size(dotD, dotD).Radius(dotD * 0.5)
										if isEraser {
											dot.Background(ColorControlFillBg).Border(1.2, ColorTextPrimary)
										} else {
											sw := a.annotateUI.currentColor()
											dot.Background(myui.RGB(sw.R, sw.G, sw.B)).Border(1, ColorSwatchRim)
										}
									})
								}
								myui.Text(c, fmt.Sprintf("%d px", int(math.Round(szVal)))).
									FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorAccentBright).NoWrap().Shrink(0)
							})
							sl := myui.SliderBase(c.Key("ann-size-slider"), &szVal, minSz, maxSz).
								FillWidth().Height(20).Padding(0, 6).Cursor(myui.CursorPointer).Label(sizeHeading)
							if !sl.Pressed() && a.activeSliderDrag == "ann-size-slider" {
								a.activeSliderDrag = ""
							}
							hot := sl.Hovered() || sl.Pressed()
							sl.Draw(func(p *myui.Painter, r myui.Rect) {
								midY := r.Y + r.H/2
								pad := float32(6)
								tw := max(r.W-2*pad, 1)
								tx := r.X + pad
								p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: tw, H: 3.0}, ColorSliderTrack, 1.5)
								t := float32((szVal - minSz) / (maxSz - minSz))
								kx := tx + t*tw
								p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: kx - tx, H: 3.0}, ColorAccentCyan, 1.5)
								drawFluentSliderThumb(p, kx, midY, 6.2, hot, sl.Pressed())
							})
							if math.Abs(szVal-prevSz) > 0.15 {
								rounded := math.Round(szVal)
								if isEraser {
									a.annotateUI.EraserSize = clampF64(rounded, minSz, maxSz)
								} else {
									a.annotateUI.BrushSize = clampF64(rounded, minSz, maxSz)
									canMutate := hasSel && selItem != nil && selItem.Kind != editor.AnnotateText
									a.recordAnnotateSliderSnapshot("ann-size-slider", sl.Pressed(), canMutate)
									if canMutate {
										a.Annotations.Items[selIdx].Width = a.annotateUI.strokeWidthNorm()
									}
								}
							}
						})
					}

					// 6. Opacity Slider (20%..100%)
					if showOpacity {
						opVal := a.annotateUI.effectiveOpacity() * 100.0
						if selItem != nil {
							opVal = float64(selItem.EffectiveOpacity()) * 100.0
						}
						prevOp := opVal
						myui.Column(c.Key("ann-sec-opacity")).FillWidth().Gap(4).Children(func() {
							myui.Row(c).FillWidth().AlignItems(myui.Center).Children(func() {
								myui.Text(c, tr.OpacityLabel).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)
								myui.Spacer(c)
								myui.Text(c, fmt.Sprintf("%d%%", int(math.Round(opVal)))).
									FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorAccentBright)
							})
							sl := myui.SliderBase(c.Key("ann-opacity-slider"), &opVal, 20, 100).
								FillWidth().Height(20).Padding(0, 6).Cursor(myui.CursorPointer).Label(tr.OpacityLabel)
							if !sl.Pressed() && a.activeSliderDrag == "ann-opacity-slider" {
								a.activeSliderDrag = ""
							}
							hot := sl.Hovered() || sl.Pressed()
							sl.Draw(func(p *myui.Painter, r myui.Rect) {
								midY := r.Y + r.H/2
								pad := float32(6)
								tw := max(r.W-2*pad, 1)
								tx := r.X + pad
								p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: tw, H: 3.0}, ColorSliderTrack, 1.5)
								t := float32((opVal - 20) / 80.0)
								kx := tx + t*tw
								p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: kx - tx, H: 3.0}, ColorAccentCyan, 1.5)
								drawFluentSliderThumb(p, kx, midY, 6.2, hot, sl.Pressed())
							})
							if math.Abs(opVal-prevOp) > 0.2 {
								a.annotateUI.Opacity = clampF64(opVal/100.0, 0.20, 1.0)
								a.recordAnnotateSliderSnapshot("ann-opacity-slider", sl.Pressed(), hasSel)
								if hasSel {
									a.Annotations.Items[selIdx].Opacity = a.annotateUI.Opacity
								}
							}
						})
					}

					// 6b. Photoshop-style "New Layer" for freehand ink (next stroke starts a fresh ink layer)
					if !hasSel && (a.annotateUI.Tool == editor.AnnotatePen || a.annotateUI.Tool == editor.AnnotateHighlighter) {
						pending := a.annotateUI.inkForceNew
						nlBtn := myui.Row(c.Key("ann-ink-new-layer")).FillWidth().Height(28).Gap(6).
							AlignItems(myui.Center).Justify(myui.Center).Cursor(myui.CursorPointer).
							Label(tr.AnnNewInkLayer).Tooltip(tr.AnnNewInkLayerTip)
						StyleMattePill(nlBtn, 8, pending, nlBtn.Hovered())
						nlBtn.Children(func() {
							fg := ColorTextSecondary
							if pending {
								fg = ColorAccentBright
							}
							myui.Text(c, "+").FontSize(13).FontWeight(600).TextColor(fg).NoWrap().Shrink(0)
							myui.Text(c, tr.AnnNewInkLayer).FontSize(11).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
						})
						if nlBtn.Clicked() {
							a.annotateUI.inkForceNew = !pending
						}
					}

					myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

					// 7. Placed Annotation Layers List (Up/Down Reorder + Drag-Drop + Right-Click Context Menu)
					myui.Column(c.Key("ann-sec-layers")).FillWidth().Gap(8).Children(func() {
						count := len(a.Annotations.Items)
						a.annotateUI.ensureLayerMenuCap(count)
						var pendingLayerOp func()

						myui.Row(c).FillWidth().AlignItems(myui.Center).Gap(6).Children(func() {
							myui.Text(c, tr.AnnLayersHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
							if count > 0 {
								myui.Box(c).Padding(1, 6).Radius(RadiusSubControl).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Shrink(0).Children(func() {
									myui.Text(c, fmt.Sprintf("%d", count)).FontSize(10).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextPrimary).NoWrap().Shrink(0)
								})
							}
							myui.Spacer(c)
							if count > 0 {
								clrBtn := myui.Box(c.Key("ann-drawer-clear-all")).Height(22).Padding(0, 8).Center().Shrink(0).Cursor(myui.CursorPointer).Label(tr.Clear)
								StyleMattePill(clrBtn, 6, false, clrBtn.Hovered())
								clrBtn.Children(func() {
									myui.Text(c, tr.Clear).FontSize(10.5).FontWeight(500).TextColor(ColorDangerText).NoWrap().Shrink(0)
								})
								if clrBtn.Clicked() {
									pendingLayerOp = func() {
										a.commitPendingText()
										a.Annotations.Clear()
										a.annotateUI.SelectedIdx = -1
										for i := range a.annotateUI.layerMenuOpen {
											a.annotateUI.layerMenuOpen[i] = false
										}
									}
								}
							}
						})

						if count == 0 {
							emptyBox := myui.Box(c).FillWidth().Padding(14, 12)
							StyleMatteCard(emptyBox, RadiusControl)
							emptyBox.Children(func() {
								myui.Text(c, tr.AnnLayersEmpty).FontSize(11).TextColor(ColorTextMuted)
							})
						} else {
							listCard := myui.Column(c.Key("ann-layers-card")).FillWidth().Clip()
							listCard.Children(func() {
								for i := count - 1; i >= 0; i-- {
									idx := i
									if i < count-1 {
										inspectorInsetDivider(c, 4)
									}
									it := a.Annotations.Items[idx]
									sel := a.annotateUI.SelectedIdx == idx
									kindBadge, detail := a.annotationItemParts(idx, it)
									canMoveUp := idx < count-1
									canMoveDown := idx > 0

									row := myui.Row(c.Key(fmt.Sprintf("ann-layer-row-%d", idx))).
										FillWidth().Height(33).Padding(0, 6, 0, 8).Gap(6).
										Radius(RadiusControl).
										AlignItems(myui.Center).
										Cursor(myui.CursorPointer)
									row.Drag(layerDragIdx(idx))
									dragOver := false
									if from, ok := myui.DragOver[layerDragIdx](row); ok && int(from) != idx {
										dragOver = true
									}
									if from, ok := myui.Drop[layerDragIdx](row); ok && int(from) != idx {
										srcIdx, dstIdx := int(from), idx
										pendingLayerOp = func() {
											a.annotateUI.SelectedIdx = a.Annotations.MoveTo(srcIdx, dstIdx)
										}
									}
									if sel {
										row.Background(ColorActiveNeutralBg)
									} else if row.Hovered() {
										row.Background(ColorChromeHoverBg)
									}
									if dragOver {
										row.Border(1.5, ColorAccentCyan)
									}

									row.Children(func() {
										if sel {
											myui.Box(c).Absolute().Left(0).Top(7).Bottom(7).Width(2.5).Radius(1.25).Background(ColorAccentCyan)
										}
										if it.Kind == editor.AnnotateMosaic {
											dot := myui.Box(c).Size(9, 9).Radius(3).Shrink(0)
											dot.Draw(func(p *myui.Painter, r myui.Rect) {
												p.Clip(r, 2.5, func() {
													hw, hh := r.W*0.5, r.H*0.5
													p.Fill(myui.Rect{X: r.X, Y: r.Y, W: hw, H: hh}, ColorAccentCyan, 0)
													p.Fill(myui.Rect{X: r.X + hw, Y: r.Y, W: hw, H: hh}, myui.RGB(48, 56, 70), 0)
													p.Fill(myui.Rect{X: r.X, Y: r.Y + hh, W: hw, H: hh}, myui.RGB(48, 56, 70), 0)
													p.Fill(myui.Rect{X: r.X + hw, Y: r.Y + hh, W: hw, H: hh}, ColorAccentCyan, 0)
												})
												p.Stroke(r, ColorSwatchRim, 2.5, 0.8)
											})
										} else {
											myui.Box(c).Size(9, 9).Radius(4.5).Background(myui.RGB(it.Color.R, it.Color.G, it.Color.B)).Border(1, ColorSwatchRim).Shrink(0)
										}
										myui.Box(c).Padding(1, 5).Radius(4).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Shrink(0).Children(func() {
											myui.Text(c, kindBadge).FontSize(9.5).FontWeight(500).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
										})
										myui.Text(c, detail).FontSize(11).TextColor(ColorTextPrimary).SingleLine().TruncateMiddle().Grow(1)

										upBtn := myui.Box(c.Key(fmt.Sprintf("ann-layer-up-%d", idx))).Size(18, 18).Center().Radius(5).Shrink(0).Tooltip(tr.LayerMoveUp).Label(tr.LayerMoveUp)
										if canMoveUp {
											upBtn.Cursor(myui.CursorPointer)
											if upBtn.Hovered() {
												upBtn.Background(ColorPillHover)
											}
										}
										upFg := ColorTextMuted
										if canMoveUp {
											upFg = ColorTextSecondary
											if upBtn.Hovered() {
												upFg = ColorTextPrimary
											}
										}
										upBtn.Children(func() {
											myui.Icon(c, IconChevronUp).Size(10, 10).TextColor(upFg)
										})
										if canMoveUp && upBtn.Clicked() {
											cur := idx
											pendingLayerOp = func() {
												a.annotateUI.SelectedIdx = a.Annotations.MoveUp(cur)
											}
										}

										dnBtn := myui.Box(c.Key(fmt.Sprintf("ann-layer-down-%d", idx))).Size(18, 18).Center().Radius(5).Shrink(0).Tooltip(tr.LayerMoveDown).Label(tr.LayerMoveDown)
										if canMoveDown {
											dnBtn.Cursor(myui.CursorPointer)
											if dnBtn.Hovered() {
												dnBtn.Background(ColorPillHover)
											}
										}
										dnFg := ColorTextMuted
										if canMoveDown {
											dnFg = ColorTextSecondary
											if dnBtn.Hovered() {
												dnFg = ColorTextPrimary
											}
										}
										dnBtn.Children(func() {
											myui.Icon(c, IconChevronDown).Size(10, 10).TextColor(dnFg)
										})
										if canMoveDown && dnBtn.Clicked() {
											cur := idx
											pendingLayerOp = func() {
												a.annotateUI.SelectedIdx = a.Annotations.MoveDown(cur)
											}
										}

										delIco := myui.Box(c.Key(fmt.Sprintf("ann-layer-del-%d", idx))).Size(18, 18).Center().Radius(9).Shrink(0).Cursor(myui.CursorPointer).Tooltip(tr.LayerMenuDelete).Label(tr.LayerMenuDelete)
										if delIco.Hovered() {
											delIco.Background(ColorDangerSoft)
										}
										delFg := ColorTextSecondary
										if delIco.Hovered() {
											delFg = ColorDangerText
										}
										delIco.Children(func() {
											myui.Icon(c, IconWinClose).Size(9, 9).TextColor(delFg)
										})
										if delIco.Clicked() {
											cur := idx
											pendingLayerOp = func() {
												a.Annotations.DeleteAt(cur)
												if a.annotateUI.SelectedIdx == cur {
													a.annotateUI.SelectedIdx = -1
												} else if a.annotateUI.SelectedIdx > cur {
													a.annotateUI.SelectedIdx--
												}
											}
										}
									})

									if row.Clicked() {
										a.commitPendingText()
										if idx >= 0 && idx < len(a.Annotations.Items) {
											a.annotateUI.SelectedIdx = idx
											a.syncAnnotateFromItem(a.Annotations.Items[idx])
										}
									}

									// Liquid Glass right-click context menu on every layer row
									menuOpen := &a.annotateUI.layerMenuOpen[idx]
									menu := myui.ContextMenuBase(c, row, menuOpen)
									if *menuOpen {
										a.commitPendingText()
										a.annotateUI.SelectedIdx = idx
									}
									menu.Popup(func(panel myui.Element) {
										panel.Width(196).Padding(ctxMenuPanelPad).Gap(1)
										a.styleAcrylicPopover(panel, ctxMenuPanelRadius)

										if ctxMenuItem(c, menu.Item(), IconChevronUp, tr.LayerMoveUp, "", false, false).Clicked() {
											cur := idx
											pendingLayerOp = func() {
												a.annotateUI.SelectedIdx = a.Annotations.MoveUp(cur)
											}
										}
										if ctxMenuItem(c, menu.Item(), IconChevronDown, tr.LayerMoveDown, "", false, false).Clicked() {
											cur := idx
											pendingLayerOp = func() {
												a.annotateUI.SelectedIdx = a.Annotations.MoveDown(cur)
											}
										}
										if ctxMenuItem(c, menu.Item(), IconBringFront, tr.LayerFront, "", false, false).Clicked() {
											cur := idx
											pendingLayerOp = func() {
												a.annotateUI.SelectedIdx = a.Annotations.BringToFront(cur)
											}
										}
										if ctxMenuItem(c, menu.Item(), IconSendBack, tr.LayerBack, "", false, false).Clicked() {
											cur := idx
											pendingLayerOp = func() {
												a.annotateUI.SelectedIdx = a.Annotations.SendToBack(cur)
											}
										}

										ctxMenuSep(c)

										if it.Kind == editor.AnnotateText {
											if ctxMenuItem(c, menu.Item(), IconToolText, tr.LayerEditText, "", false, false).Clicked() {
												cur := idx
												pendingLayerOp = func() {
													if cur < 0 || cur >= len(a.Annotations.Items) {
														return
													}
													curIt := a.Annotations.Items[cur]
													a.annotateUI.SelectedIdx = cur
													a.syncAnnotateFromItem(curIt)
													a.annotateUI.EditingText = true
													a.annotateUI.EditingIdx = cur
													a.annotateUI.TextAnchorX = curIt.X0
													a.annotateUI.TextAnchorY = curIt.Y0
													a.annotateUI.TextDraft = curIt.Text
												}
											}
										}
										if ctxMenuItem(c, menu.Item(), IconCopy, tr.LayerDuplicate, "", false, false).Clicked() {
											cur := idx
											pendingLayerOp = func() {
												if ni := a.Annotations.DuplicateAt(cur); ni >= 0 {
													a.annotateUI.SelectedIdx = ni
												}
											}
										}

										ctxMenuSep(c)

										if ctxMenuItem(c, menu.Item(), IconTrash, tr.LayerMenuDelete, "Del", false, true).Clicked() {
											cur := idx
											pendingLayerOp = func() {
												a.Annotations.DeleteAt(cur)
												if a.annotateUI.SelectedIdx == cur {
													a.annotateUI.SelectedIdx = -1
												} else if a.annotateUI.SelectedIdx > cur {
													a.annotateUI.SelectedIdx--
												}
												if cur < len(a.annotateUI.layerMenuOpen) {
													a.annotateUI.layerMenuOpen[cur] = false
												}
											}
										}
									})
								}
							})
						}

						if pendingLayerOp != nil {
							a.commitPendingText()
							pendingLayerOp()
						}
					})
				})
			})

			a.buildEditSidebarFooter(c, drawerW)
		})
}

type fontOption struct {
	Name      string
	DisplayZH string
	Aliases   []string
}

var curatedFontOptions = []fontOption{
	{Name: "Microsoft YaHei", DisplayZH: "微软雅黑", Aliases: []string{"微软雅黑", "雅黑", "yahei", "msyh", "sans", "无衬线"}},
	{Name: "SimHei", DisplayZH: "黑体", Aliases: []string{"黑体", "heiti", "sans"}},
	{Name: "SimSun", DisplayZH: "宋体", Aliases: []string{"宋体", "songti", "serif", "衬线"}},
	{Name: "KaiTi", DisplayZH: "楷体", Aliases: []string{"楷体", "kaiti", "kai", "书法"}},
	{Name: "FangSong", DisplayZH: "仿宋", Aliases: []string{"仿宋", "fangsong"}},
	{Name: "DengXian", DisplayZH: "等线", Aliases: []string{"等线", "dengxian"}},
	{Name: "PingFang SC", DisplayZH: "苹方", Aliases: []string{"苹方", "pingfang"}},
	{Name: "Source Han Sans SC", DisplayZH: "思源黑体", Aliases: []string{"思源黑体", "思源", "siyuan", "noto"}},
	{Name: "Source Han Serif SC", DisplayZH: "思源宋体", Aliases: []string{"思源宋体", "思源", "siyuan"}},
	{Name: "Segoe UI", DisplayZH: "Segoe UI", Aliases: []string{"segoe", "无衬线", "sans"}},
	{Name: "Arial", DisplayZH: "Arial", Aliases: []string{"arial", "sans", "无衬线"}},
	{Name: "Georgia", DisplayZH: "Georgia", Aliases: []string{"georgia", "serif", "衬线"}},
	{Name: "Times New Roman", DisplayZH: "Times New Roman", Aliases: []string{"times", "serif", "衬线"}},
	{Name: "Consolas", DisplayZH: "Consolas", Aliases: []string{"consolas", "mono", "等宽", "代码"}},
	{Name: "Cascadia Mono", DisplayZH: "Cascadia Mono", Aliases: []string{"cascadia", "mono", "等宽", "代码"}},
	{Name: "Courier New", DisplayZH: "Courier New", Aliases: []string{"courier", "mono", "等宽"}},
	{Name: "Impact", DisplayZH: "Impact", Aliases: []string{"impact", "海报", "粗体"}},
}

var fontAliasLookup = map[string]fontOption{
	"microsoft yahei":     {Name: "Microsoft YaHei", DisplayZH: "微软雅黑", Aliases: []string{"微软雅黑", "雅黑", "yahei", "msyh"}},
	"microsoft yahei ui":  {Name: "Microsoft YaHei UI", DisplayZH: "微软雅黑 UI", Aliases: []string{"微软雅黑", "雅黑", "yahei"}},
	"simhei":              {Name: "SimHei", DisplayZH: "黑体", Aliases: []string{"黑体", "heiti"}},
	"simsun":              {Name: "SimSun", DisplayZH: "宋体", Aliases: []string{"宋体", "songti"}},
	"nsimsun":             {Name: "NSimSun", DisplayZH: "新宋体", Aliases: []string{"新宋体", "宋体", "songti"}},
	"kaiti":               {Name: "KaiTi", DisplayZH: "楷体", Aliases: []string{"楷体", "kaiti"}},
	"fangsong":            {Name: "FangSong", DisplayZH: "仿宋", Aliases: []string{"仿宋", "fangsong"}},
	"dengxian":            {Name: "DengXian", DisplayZH: "等线", Aliases: []string{"等线", "dengxian"}},
	"youyuan":             {Name: "YouYuan", DisplayZH: "幼圆", Aliases: []string{"幼圆", "youyuan"}},
	"stsong":              {Name: "STSong", DisplayZH: "华文宋体", Aliases: []string{"华文宋体", "宋体"}},
	"stkaiti":             {Name: "STKaiti", DisplayZH: "华文楷体", Aliases: []string{"华文楷体", "楷体"}},
	"stheiti":             {Name: "STHeiti", DisplayZH: "华文黑体", Aliases: []string{"华文黑体", "黑体"}},
	"stfangsong":          {Name: "STFangsong", DisplayZH: "华文仿宋", Aliases: []string{"华文仿宋", "仿宋"}},
	"pingfang sc":         {Name: "PingFang SC", DisplayZH: "苹方", Aliases: []string{"苹方", "pingfang"}},
	"source han sans sc":  {Name: "Source Han Sans SC", DisplayZH: "思源黑体", Aliases: []string{"思源黑体", "思源"}},
	"source han serif sc": {Name: "Source Han Serif SC", DisplayZH: "思源宋体", Aliases: []string{"思源宋体", "思源"}},
	"noto sans sc":        {Name: "Noto Sans SC", DisplayZH: "思源黑体 (Noto)", Aliases: []string{"思源黑体", "思源", "noto"}},
	"noto serif sc":       {Name: "Noto Serif SC", DisplayZH: "思源宋体 (Noto)", Aliases: []string{"思源宋体", "思源", "noto"}},
	"georgia":             {Name: "Georgia", DisplayZH: "Georgia", Aliases: []string{"serif", "衬线"}},
	"times new roman":     {Name: "Times New Roman", DisplayZH: "Times New Roman", Aliases: []string{"serif", "衬线"}},
	"consolas":            {Name: "Consolas", DisplayZH: "Consolas", Aliases: []string{"mono", "等宽"}},
	"cascadia mono":       {Name: "Cascadia Mono", DisplayZH: "Cascadia Mono", Aliases: []string{"mono", "等宽"}},
	"cascadia code":       {Name: "Cascadia Code", DisplayZH: "Cascadia Code", Aliases: []string{"mono", "等宽"}},
	"jetbrains mono":      {Name: "JetBrains Mono", DisplayZH: "JetBrains Mono", Aliases: []string{"mono", "等宽"}},
	"courier new":         {Name: "Courier New", DisplayZH: "Courier New", Aliases: []string{"mono", "等宽"}},
}

var (
	sysFontsOnce sync.Once
	sysFontsMu   sync.RWMutex
	sysFontsList []fontOption
)

func loadSystemFontCatalog(notify func()) []fontOption {
	sysFontsOnce.Do(func() {
		go func() {
			fams := myui.FontFamilies()
			if len(fams) == 0 {
				return
			}
			merged := make([]fontOption, 0, len(curatedFontOptions)+len(fams))
			seen := make(map[string]bool, len(curatedFontOptions)+len(fams))
			for _, cur := range curatedFontOptions {
				key := strings.ToLower(cur.Name)
				if !seen[key] {
					seen[key] = true
					merged = append(merged, cur)
				}
			}
			for _, f := range fams {
				name := strings.TrimSpace(f.Name)
				if name == "" {
					continue
				}
				key := strings.ToLower(name)
				if seen[key] {
					continue
				}
				seen[key] = true
				opt := fontOption{Name: name}
				if meta, ok := fontAliasLookup[key]; ok {
					opt.DisplayZH = meta.DisplayZH
					opt.Aliases = meta.Aliases
				}
				if f.Monospaced {
					opt.Aliases = append(opt.Aliases, "mono", "等宽")
				}
				merged = append(merged, opt)
			}
			sysFontsMu.Lock()
			sysFontsList = merged
			sysFontsMu.Unlock()
			if notify != nil {
				notify()
			}
		}()
	})
	sysFontsMu.RLock()
	list := sysFontsList
	sysFontsMu.RUnlock()
	if len(list) > 0 {
		return list
	}
	return curatedFontOptions
}

func fontOptionLabel(opt fontOption, isZH bool) string {
	if isZH && opt.DisplayZH != "" && !strings.EqualFold(opt.DisplayZH, opt.Name) {
		return fmt.Sprintf("%s (%s)", opt.DisplayZH, opt.Name)
	}
	return opt.Name
}

func fontFamilyDisplay(family string, defaultLbl string, isZH bool) string {
	if strings.TrimSpace(family) == "" {
		return defaultLbl
	}
	if isZH {
		if meta, ok := fontAliasLookup[strings.ToLower(family)]; ok && meta.DisplayZH != "" {
			return meta.DisplayZH
		}
	}
	return family
}

func matchesFontOption(opt fontOption, q string) bool {
	if q == "" {
		return true
	}
	if strings.Contains(strings.ToLower(opt.Name), q) {
		return true
	}
	if opt.DisplayZH != "" && strings.Contains(strings.ToLower(opt.DisplayZH), q) {
		return true
	}
	for _, al := range opt.Aliases {
		if strings.Contains(strings.ToLower(al), q) {
			return true
		}
	}
	return false
}

func (a *AppUI) buildAnnotateTextSidebarSection(c *myui.Context, selItem *editor.Annotation) {
	tr := a.tr()
	ex := a.annExtra()
	isZH := a.State.Lang == i18n.LangZH
	selIdx := a.annotateUI.SelectedIdx
	isSelText := selItem != nil && selItem.Kind == editor.AnnotateText

	curStyle := a.annotateUI.TextStyle
	curFontFamily := a.annotateUI.TextFontFamily
	curScale := a.annotateUI.effectiveTextScale()
	curBold := a.annotateUI.TextBold
	curItalic := a.annotateUI.TextItalic
	curUnderline := a.annotateUI.TextUnderline
	curAlign := ex.textAlign
	if isSelText {
		curStyle = selItem.TextStyle
		curFontFamily = selItem.TextFontFamily()
		curScale = selItem.EffectiveTextScale()
		curBold = selItem.Bold
		curItalic = selItem.Italic
		curUnderline = selItem.Underline
		curAlign = selItem.TextAlign
	}

	myui.Column(c.Key("ann-sec-text-style")).FillWidth().Gap(9).Children(func() {
		myui.Text(c, tr.TextStyleHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)

		// Direct sidebar text content box when a Text annotation is selected or actively being typed
		if isSelText && !a.annotateUI.EditingText {
			if !a.annotateUI.sideTextFocused || a.annotateUI.sideTextSnapIdx != selIdx {
				a.annotateUI.sideTextSnapIdx = selIdx
				a.annotateUI.sideTextSnapInit = false
				a.annotateUI.sideTextDraft = a.Annotations.Items[selIdx].Text
			}
			prevDraft := a.annotateUI.sideTextDraft
			box := myui.Row(c.Key("ann-side-text-wrap")).FillWidth().MinHeight(34).MaxHeight(92).Padding(6, 9).AlignItems(myui.Start)
			StyleMatteCard(box, 8)
			var inp myui.Element
			box.Children(func() {
				inp = myui.TextAreaBase(c.Key("ann-side-text-input"), &a.annotateUI.sideTextDraft).
					Bind(&ex.sideTextHandle).
					Grow(1).MinHeight(20).MaxHeight(78).Padding(0).
					Background(myui.Transparent).
					Border(0, myui.Transparent).
					FocusRingColor(myui.Transparent).
					TextColor(ColorTextPrimary).
					Placeholder(tr.TextPlaceholder).
					Tooltip(tr.TextMultilineHint).
					Label(tr.ToolText).
					OnTextKey(func(k myui.TextKey) bool {
						if k.Key == myui.KeyEnter && k.Mods&myui.Shift == 0 {
							committed := strings.TrimSpace(k.Text())
							if committed != "" {
								if committed != a.Annotations.Items[selIdx].Text {
									if !a.annotateUI.sideTextSnapInit {
										a.Annotations.RecordSnapshot()
									}
									a.Annotations.Items[selIdx].Text = committed
								}
								a.annotateUI.sideTextDraft = committed
							} else {
								a.annotateUI.sideTextDraft = a.Annotations.Items[selIdx].Text
							}
							a.annotateUI.sideTextSnapInit = false
							a.annotateUI.sideTextFocused = false
							ex.sideTextHandle.CancelFocus(c)
							return true
						}
						return false
					})
			})
			trimmed := strings.TrimSpace(a.annotateUI.sideTextDraft)
			if a.annotateUI.sideTextDraft != prevDraft && trimmed != "" {
				if !a.annotateUI.sideTextSnapInit {
					a.Annotations.RecordSnapshot()
					a.annotateUI.sideTextSnapInit = true
				}
				a.Annotations.Items[selIdx].Text = a.annotateUI.sideTextDraft
			}
			focused := inp.Focused()
			if a.annotateUI.sideTextFocused && !focused {
				if trimmed == "" {
					a.annotateUI.sideTextDraft = a.Annotations.Items[selIdx].Text
				} else {
					if trimmed != a.Annotations.Items[selIdx].Text {
						if !a.annotateUI.sideTextSnapInit {
							a.Annotations.RecordSnapshot()
						}
						a.Annotations.Items[selIdx].Text = trimmed
					}
					a.annotateUI.sideTextDraft = trimmed
				}
				a.annotateUI.sideTextSnapInit = false
			}
			a.annotateUI.sideTextFocused = focused
		} else {
			a.annotateUI.sideTextFocused = false
			a.annotateUI.sideTextSnapInit = false
			a.annotateUI.sideTextSnapIdx = -1
		}

		// 1. 5 Visual Callout Styles: [Plain | Card | Solid | Outline | Ribbon]
		stTrack := myui.Row(c.Key("ann-text-style-bar")).FillWidth().Padding(2).Gap(2)
		StyleSegmentedTrack(stTrack, RadiusControl)
		styles := []struct {
			st    editor.TextStyle
			key   string
			label string
		}{
			{editor.TextStylePlain, "plain", tr.StylePlain},
			{editor.TextStyleBadge, "badge", tr.StyleBadge},
			{editor.TextStyleSolid, "solid", tr.StyleSolid},
			{editor.TextStyleOutline, "outline", tr.StyleOutline},
			{editor.TextStyleHighlight, "ribbon", tr.StyleHighlight},
		}
		stTrack.Children(func() {
			for _, opt := range styles {
				opt := opt
				act := curStyle == opt.st
				b := myui.Box(c.Key("ann-tstyle-" + opt.key)).Grow(1).Height(26).Center().Cursor(myui.CursorPointer).Label(opt.label)
				StyleMattePill(b, RadiusSubControl, act, b.Hovered())
				fg := ColorTextSecondary
				if act {
					fg = ColorTextPrimary
				}
				b.Children(func() {
					myui.Text(c, opt.label).FontSize(10.5).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
				})
				if b.Clicked() {
					a.annotateUI.TextStyle = opt.st
					if isSelText {
						a.Annotations.RecordSnapshot()
						a.Annotations.Items[selIdx].TextStyle = opt.st
					}
				}
			}
		})

		// 2. Searchable System Font Picker Dropdown + Format toggles [B | I | U]
		var fontBtn myui.Element
		myui.Row(c).FillWidth().Gap(6).AlignItems(myui.Center).Children(func() {
			activeFontLbl := fontFamilyDisplay(curFontFamily, tr.FontDefault, isZH)
			fontBtn = myui.Row(c.Key("ann-font-picker-btn")).
				Grow(1).Height(30).Padding(0, 9).Gap(6).
				AlignItems(myui.Center).
				Cursor(myui.CursorPointer).
				Tooltip(tr.FontLabel).
				Label(activeFontLbl)
			StyleSubtleBtn(fontBtn, RadiusControl, a.annotateUI.FontPickerOpen, fontBtn.Hovered())
			fontBtn.Children(func() {
				ft := myui.Text(c, activeFontLbl).
					FontSize(11).FontWeight(500).TextColor(ColorTextPrimary).
					SingleLine().Grow(1)
				if curFontFamily != "" {
					ft.Font(curFontFamily)
				}
				myui.Icon(c, IconChevronDown).Size(11, 11).TextColor(ColorTextSecondary).Shrink(0)
			})
			if fontBtn.Clicked() {
				a.annotateUI.FontPickerOpen = !a.annotateUI.FontPickerOpen
				if a.annotateUI.FontPickerOpen {
					a.annotateUI.FontSearchQuery = ""
				}
			}

			fmtTrack := myui.Row(c.Key("ann-text-fmt-bar")).Padding(2).Gap(2).Shrink(0)
			StyleSegmentedTrack(fmtTrack, RadiusControl)
			fmtTrack.Children(func() {
				bBtn := myui.Box(c.Key("ann-tfmt-b")).Size(24, 24).Center().Cursor(myui.CursorPointer).Label(tr.AnnBold)
				StyleMattePill(bBtn, RadiusSubControl, curBold, bBtn.Hovered())
				bBtn.Children(func() {
					myui.Text(c, "B").FontSize(11.5).Bold().TextColor(ColorTextPrimary).NoWrap().Shrink(0)
				})
				if bBtn.Clicked() {
					a.annotateUI.TextBold = !curBold
					if isSelText {
						a.Annotations.RecordSnapshot()
						a.Annotations.Items[selIdx].Bold = !curBold
					}
				}

				iBtn := myui.Box(c.Key("ann-tfmt-i")).Size(24, 24).Center().Cursor(myui.CursorPointer).Label(tr.AnnItalic)
				StyleMattePill(iBtn, RadiusSubControl, curItalic, iBtn.Hovered())
				iBtn.Children(func() {
					myui.Text(c, "I").FontSize(11.5).Italic().TextColor(ColorTextPrimary).NoWrap().Shrink(0)
				})
				if iBtn.Clicked() {
					a.annotateUI.TextItalic = !curItalic
					if isSelText {
						a.Annotations.RecordSnapshot()
						a.Annotations.Items[selIdx].Italic = !curItalic
					}
				}

				uBtn := myui.Box(c.Key("ann-tfmt-u")).Size(24, 24).Center().Cursor(myui.CursorPointer).Label(tr.AnnUnderline)
				StyleMattePill(uBtn, RadiusSubControl, curUnderline, uBtn.Hovered())
				uBtn.Children(func() {
					myui.Text(c, "U").FontSize(11.5).Underline().TextColor(ColorTextPrimary).NoWrap().Shrink(0)
				})
				if uBtn.Clicked() {
					a.annotateUI.TextUnderline = !curUnderline
					if isSelText {
						a.Annotations.RecordSnapshot()
						a.Annotations.Items[selIdx].Underline = !curUnderline
					}
				}
			})
		})

		// Anchored Liquid Glass Searchable Font Picker Popover
		myui.PopoverBase(c, fontBtn, &a.annotateUI.FontPickerOpen, func(panel myui.Element) {
			notify := func() {
				if a.State.Host != nil {
					a.State.Host.Update(func() {})
				}
			}
			catalog := loadSystemFontCatalog(notify)

			q := strings.ToLower(strings.TrimSpace(a.annotateUI.FontSearchQuery))
			showDefault := q == "" || strings.Contains(strings.ToLower(tr.FontDefault), q) || strings.Contains("default", q) || strings.Contains("默认", q)
			filtered := make([]fontOption, 0, 32)
			maxShow := 80
			if q != "" {
				maxShow = 120
			}
			for _, opt := range catalog {
				if matchesFontOption(opt, q) {
					filtered = append(filtered, opt)
					if len(filtered) >= maxShow {
						break
					}
				}
			}
			rowCount := len(filtered)
			if showDefault {
				rowCount++
			}
			if rowCount == 0 {
				rowCount = 2
			}
			panelH := clamp32F(float32(rowCount)*30+54, 96, 304)

			panel.AttachTo(fontBtn, myui.AnchorBottom, myui.AnchorTop).
				Margin(6, 0, 0, 0).
				Width(252).Height(panelH).Padding(8).Gap(6).
				Label(tr.FontLabel)
			a.styleAcrylicPopover(panel, RadiusModal)

			// Search Input Row
			searchWrap := myui.Row(c.Key("ann-font-search-wrap")).
				FillWidth().Height(30).Padding(0, 8).Gap(6).AlignItems(myui.Center).Shrink(0)
			StyleSegmentedTrack(searchWrap, RadiusInput)
			searchWrap.Children(func() {
				myui.Icon(c, IconSearch).Size(12.5, 12.5).TextColor(ColorTextMuted).Shrink(0)
				myui.TextInputBase(c.Key("ann-font-search-input"), &a.annotateUI.FontSearchQuery).
					Grow(1).AutoFocus().
					FontSize(11.5).Padding(0).
					Background(myui.Transparent).
					Border(0, myui.Transparent).
					FocusRingColor(myui.Transparent).
					TextColor(ColorTextPrimary).
					Placeholder(tr.FontSearchPlaceholder).
					Label(tr.FontSearchPlaceholder)
				if a.annotateUI.FontSearchQuery != "" {
					clr := myui.Box(c.Key("ann-font-search-clear")).Size(18, 18).Radius(9).Center().Cursor(myui.CursorPointer).Label(tr.AnnClear)
					if clr.Hovered() {
						clr.Background(ColorPillHover)
					}
					clr.Children(func() {
						myui.Icon(c, IconWinClose).Size(9, 9).TextColor(ColorTextSecondary)
					})
					if clr.Clicked() {
						a.annotateUI.FontSearchQuery = ""
					}
				}
			})

			applyFont := func(fam string) {
				a.annotateUI.TextFontFamily = fam
				a.annotateUI.TextFont = editor.TextFontSans
				if isSelText {
					a.Annotations.RecordSnapshot()
					a.Annotations.Items[selIdx].FontFamily = fam
					a.Annotations.Items[selIdx].TextFont = editor.TextFontSans
				}
				a.annotateUI.FontPickerOpen = false
				a.annotateUI.FontSearchQuery = ""
			}

			myui.Scroll(c.Key("ann-font-list-scroll")).Grow(1).Shrink(1).MinHeight(0).FillWidth().Children(func() {
				myui.Column(c).FillWidth().Gap(2).Children(func() {
					if !showDefault && len(filtered) == 0 {
						myui.Box(c).FillWidth().Padding(14, 8).Center().Children(func() {
							myui.Text(c, tr.FontNoMatch).FontSize(11).TextColor(ColorTextMuted)
						})
						return
					}
					if showDefault {
						act := curFontFamily == ""
						row := myui.Row(c.Key("ann-font-opt-default")).
							FillWidth().Height(28).Padding(0, 8).Gap(6).AlignItems(myui.Center).
							Cursor(myui.CursorPointer).Label(tr.FontDefault)
						StyleMattePill(row, 8, act, row.Hovered())
						row.Children(func() {
							myui.Text(c, tr.FontDefault).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary).SingleLine().Grow(1)
							if act {
								myui.Icon(c, IconCheck).Size(12, 12).TextColor(ColorAccentBright).Shrink(0)
							}
						})
						if row.Clicked() {
							applyFont("")
						}
					}
					for _, opt := range filtered {
						opt := opt
						act := strings.EqualFold(curFontFamily, opt.Name)
						lbl := fontOptionLabel(opt, isZH)
						row := myui.Row(c.Key("ann-font-opt-" + opt.Name)).
							FillWidth().Height(28).Padding(0, 8).Gap(6).AlignItems(myui.Center).
							Cursor(myui.CursorPointer).Label(lbl)
						StyleMattePill(row, 8, act, row.Hovered())
						row.Children(func() {
							myui.Text(c, lbl).
								Font(opt.Name).FontSize(12).TextColor(ColorTextPrimary).
								SingleLine().Grow(1)
							if act {
								myui.Icon(c, IconCheck).Size(12, 12).TextColor(ColorAccentBright).Shrink(0)
							}
						})
						if row.Clicked() {
							applyFont(opt.Name)
						}
					}
				})
			})
		})

		// 2b. Multi-line Text Alignment [Left | Center | Right]
		myui.Row(c.Key("ann-text-align-row")).FillWidth().AlignItems(myui.Center).Gap(8).Children(func() {
			myui.Text(c, tr.TextAlignHeading).FontSize(11).TextColor(ColorTextMuted).NoWrap().Shrink(0)
			alTrack := myui.Row(c.Key("ann-text-align-bar")).Grow(1).Padding(2).Gap(2)
			StyleSegmentedTrack(alTrack, RadiusControl)
			aligns := []struct {
				al    editor.TextAlign
				key   string
				label string
			}{
				{editor.TextAlignLeft, "left", tr.TextAlignLeft},
				{editor.TextAlignCenter, "center", tr.TextAlignCenter},
				{editor.TextAlignRight, "right", tr.TextAlignRight},
			}
			alTrack.Children(func() {
				for _, opt := range aligns {
					opt := opt
					act := curAlign == opt.al
					b := myui.Box(c.Key("ann-talign-" + opt.key)).Grow(1).Height(22).Center().
						Cursor(myui.CursorPointer).Label(opt.label)
					StyleMattePill(b, RadiusSubControl, act, b.Hovered())
					fg := ColorTextSecondary
					if act {
						fg = ColorTextPrimary
					}
					b.Children(func() {
						myui.Text(c, opt.label).FontSize(10.5).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
					})
					if b.Clicked() {
						ex.textAlign = opt.al
						if isSelText {
							a.Annotations.RecordSnapshot()
							a.Annotations.Items[selIdx].TextAlign = opt.al
						}
					}
				}
			})
		})

		// 3. Continuous Font Size Slider (16..95 scaled to image base so zoom & export stay 100% locked!)
		szVal := curScale * 1000.0
		prevSz := szVal
		myui.Column(c.Key("ann-text-size-wrap")).FillWidth().Gap(3).Children(func() {
			myui.Row(c).FillWidth().AlignItems(myui.Center).Children(func() {
				myui.Text(c, tr.TextSizeLabel).FontSize(11).TextColor(ColorTextMuted)
				myui.Spacer(c)
				myui.Text(c, fmt.Sprintf("%d", int(math.Round(szVal)))).
					FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorAccentBright)
			})
			sl := myui.SliderBase(c.Key("ann-text-size-slider"), &szVal, 16, 95).
				FillWidth().Height(20).Padding(0, 6).Cursor(myui.CursorPointer).Label(tr.TextSizeLabel)
			if !sl.Pressed() && a.activeSliderDrag == "ann-text-size-slider" {
				a.activeSliderDrag = ""
			}
			hot := sl.Hovered() || sl.Pressed()
			sl.Draw(func(p *myui.Painter, r myui.Rect) {
				midY := r.Y + r.H/2
				pad := float32(6)
				tw := max(r.W-2*pad, 1)
				tx := r.X + pad
				p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: tw, H: 3.0}, ColorSliderTrack, 1.5)
				t := float32((szVal - 16) / 79.0)
				kx := tx + t*tw
				p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: kx - tx, H: 3.0}, ColorAccentCyan, 1.5)
				drawFluentSliderThumb(p, kx, midY, 6.2, hot, sl.Pressed())
			})
			if math.Abs(szVal-prevSz) > 0.15 {
				ns := clampF64(szVal/1000.0, 0.016, 0.095)
				a.annotateUI.TextScale = ns
				a.recordAnnotateSliderSnapshot("ann-text-size-slider", sl.Pressed(), isSelText)
				if isSelText {
					a.Annotations.Items[selIdx].TextScale = ns
				}
			}
		})
	})
}

func (a *AppUI) annotationItemParts(idx int, it editor.Annotation) (badge, detail string) {
	tr := a.tr()
	num := fmt.Sprintf("#%d", idx+1)
	switch it.Kind {
	case editor.AnnotateArrow:
		return tr.ToolArrow, num
	case editor.AnnotateLine:
		return tr.ToolLine, num
	case editor.AnnotateRect:
		return tr.ToolBox, num
	case editor.AnnotateEllipse:
		return tr.ToolEllipse, num
	case editor.AnnotatePen:
		return tr.ToolPen, fmt.Sprintf("%s · "+tr.AnnInkStrokes, num, it.InkStrokeCount())
	case editor.AnnotateHighlighter:
		return tr.ToolMarker, fmt.Sprintf("%s · "+tr.AnnInkStrokes, num, it.InkStrokeCount())
	case editor.AnnotateStep:
		return tr.ToolStep, fmt.Sprintf("%s (%d)", num, it.StepNum)
	case editor.AnnotateText:
		return tr.ToolText, it.Text
	case editor.AnnotateMosaic:
		shapeName := tr.MosaicShapeRect
		switch it.MosaicShape {
		case editor.MosaicShapeEllipse:
			shapeName = tr.MosaicShapeEllipse
		case editor.MosaicShapeBrush:
			shapeName = tr.MosaicShapeBrush
		}
		modeName := tr.MosaicModePixel
		switch it.MosaicMode {
		case editor.MosaicBlur:
			modeName = tr.MosaicModeBlur
		case editor.MosaicCrystal:
			modeName = tr.MosaicModeCrystal
		}
		return tr.ToolMosaic, fmt.Sprintf("%s · %s", shapeName, modeName)
	case editor.AnnotateSpotlight:
		shapeName := tr.SpotlightShapeRect
		if it.SpotlightShape == editor.SpotlightShapeEllipse {
			shapeName = tr.SpotlightShapeEllipse
		}
		return tr.ToolSpotlight, fmt.Sprintf("%s · %s", num, shapeName)
	default:
		return tr.AnnotateHeading, num
	}
}

func (a *AppUI) commitPendingText() {
	if !a.annotateUI.EditingText {
		return
	}
	ex := a.annExtra()
	txt := strings.TrimSpace(a.annotateUI.TextDraft)
	if txt != "" {
		if a.annotateUI.EditingIdx >= 0 && a.annotateUI.EditingIdx < len(a.Annotations.Items) {
			a.Annotations.RecordSnapshot()
			it := &a.Annotations.Items[a.annotateUI.EditingIdx]
			it.Text = txt
			it.Color = a.annotateUI.currentColor()
			it.TextStyle = a.annotateUI.TextStyle
			it.TextFont = a.annotateUI.TextFont
			it.TextAlign = ex.textAlign
			it.FontFamily = a.annotateUI.TextFontFamily
			it.TextScale = a.annotateUI.effectiveTextScale()
			it.Bold = a.annotateUI.TextBold
			it.Italic = a.annotateUI.TextItalic
			it.Underline = a.annotateUI.TextUnderline
			it.Opacity = a.annotateUI.effectiveOpacity()
			a.annotateUI.SelectedIdx = a.annotateUI.EditingIdx
		} else {
			a.Annotations.Push(editor.Annotation{
				Kind:       editor.AnnotateText,
				X0:         a.annotateUI.TextAnchorX,
				Y0:         a.annotateUI.TextAnchorY,
				X1:         a.annotateUI.TextAnchorX,
				Y1:         a.annotateUI.TextAnchorY,
				Color:      a.annotateUI.currentColor(),
				Width:      a.annotateUI.strokeWidthNorm(),
				Text:       txt,
				TextStyle:  a.annotateUI.TextStyle,
				TextFont:   a.annotateUI.TextFont,
				TextAlign:  ex.textAlign,
				FontFamily: a.annotateUI.TextFontFamily,
				TextScale:  a.annotateUI.effectiveTextScale(),
				Bold:       a.annotateUI.TextBold,
				Italic:     a.annotateUI.TextItalic,
				Underline:  a.annotateUI.TextUnderline,
				Opacity:    a.annotateUI.effectiveOpacity(),
			})
			a.annotateUI.SelectedIdx = len(a.Annotations.Items) - 1
		}
	}
	a.annotateUI.EditingText = false
	a.annotateUI.EditingIdx = -1
	a.annotateUI.TextDraft = ""
}

// measureTextBoxScr computes the exact screen-space bounding box of an AnnotateText annotation
// using the exact same text shaping & padding metrics as PaintVectorAnnotation (0px misalignment!).
func measureTextBoxScr(c *myui.Context, box myui.Rect, visCrop editor.CropRect, ann editor.Annotation) myui.Rect {
	cw := visCrop.Width()
	ch := visCrop.Height()
	if cw <= 0 || ch <= 0 || box.W <= 1 || box.H <= 1 {
		return myui.Rect{}
	}
	tx := box.X + float32((ann.X0-visCrop.Left)/cw)*box.W
	ty := box.Y + float32((ann.Y0-visCrop.Top)/ch)*box.H
	base := float32(math.Min(float64(box.W)/cw, float64(box.H)/ch))
	fontSize := max(float32(ann.EffectiveTextScale())*base, 2.0)
	sp := editor.BuildAnnotationTextSpan(ann, fontSize)
	var tw, th float32
	if !strings.ContainsRune(ann.Text, '\n') {
		if sp.Text == "" {
			sp.Text = "A"
		}
		tw, th = c.MeasureText(0, sp)
	} else {
		lines := strings.Split(ann.Text, "\n")
		lineGap := fontSize * 0.16
		for i, line := range lines {
			lsp := sp
			if line == "" {
				lsp.Text = " "
			} else {
				lsp.Text = line
			}
			lw, lh := c.MeasureText(0, lsp)
			if line == "" {
				lw = 0
			}
			if lw > tw {
				tw = lw
			}
			th += lh
			if i > 0 {
				th += lineGap
			}
		}
	}
	bgRect, _, _, _ := editor.AnnotationTextMetrics(tw, th, tx, ty, fontSize, ann.TextStyle)
	return bgRect
}

// buildAnnotateStageView renders all annotations (Vector, Step Counter, Styled CJK Text & Optimized Live Mosaic)
// and handles interactive drawing, selection, resizing, WYSIWYG inline text editing, and Figma-style Zoom & Pan.
func (a *AppUI) buildAnnotateStageView(c *myui.Context, dst myui.Rect, asset *decoder.Asset) {
	if asset == nil || dst.W <= 2 || dst.H <= 2 || a.CompareHoldActive {
		return
	}
	st := a.State
	interactive := st.Mode == app.ModeAnnotate
	if !interactive && len(a.Annotations.Items) == 0 {
		return
	}

	imgW, imgH := a.displayedBaseSize(float32(asset.Width), float32(asset.Height))
	insets := st.ActiveInsets()
	spaceHeld := c.KeyDown(myui.KeySpace) && !a.annotateUI.EditingText && !c.FocusTakesText()

	visCrop := a.stageDisplayCrop()
	visCrop.Clamp()
	base := float32(math.Min(float64(dst.W)/visCrop.Width(), float64(dst.H)/visCrop.Height()))

	toNorm := func(x, y float32) (float64, float64) {
		tx := clampF64(float64((x-dst.X)/max(dst.W, 1)), 0, 1)
		ty := clampF64(float64((y-dst.Y)/max(dst.H, 1)), 0, 1)
		return visCrop.Left + tx*visCrop.Width(), visCrop.Top + ty*visCrop.Height()
	}
	toLocalScr := func(nx, ny float64) (float32, float32) {
		tx := (nx - visCrop.Left) / visCrop.Width()
		ty := (ny - visCrop.Top) / visCrop.Height()
		return dst.X + float32(tx)*dst.W, dst.Y + float32(ty)*dst.H
	}

	// Pre-measure exact screen boxes for all text annotations once per frame (used by hit-testing & selection draw)
	textRects := make(map[int]myui.Rect, 8)
	rebuildTextRects := func() {
		clear(textRects)
		for i, it := range a.Annotations.Items {
			if it.Kind == editor.AnnotateText {
				textRects[i] = measureTextBoxScr(c, dst, visCrop, it)
			}
		}
	}
	rebuildTextRects()

	hitObjectWithRadius := func(lx, ly, extra float32) int {
		for i := len(a.Annotations.Items) - 1; i >= 0; i-- {
			it := a.Annotations.Items[i]
			x0, y0 := toLocalScr(it.X0, it.Y0)
			x1, y1 := toLocalScr(it.X1, it.Y1)
			minX, maxX := min(x0, x1), max(x0, x1)
			minY, maxY := min(y0, y1), max(y0, y1)
			switch it.Kind {
			case editor.AnnotateArrow, editor.AnnotateLine:
				if segDist(lx, ly, x0, y0, x1, y1) <= 10+extra {
					return i
				}
			case editor.AnnotateRect, editor.AnnotateEllipse, editor.AnnotateSpotlight:
				if lx >= minX-8-extra && lx <= maxX+8+extra && ly >= minY-8-extra && ly <= maxY+8+extra {
					inInterior := lx > minX+8+extra && lx < maxX-8-extra && ly > minY+8+extra && ly < maxY-8-extra
					if !inInterior || it.FillMode != editor.ShapeFillNone || a.annotateUI.Tool == editor.AnnotateSelect || extra > 0 {
						return i
					}
				}
			case editor.AnnotateMosaic:
				switch it.MosaicShape {
				case editor.MosaicShapeEllipse:
					cx, cy := (minX+maxX)*0.5, (minY+maxY)*0.5
					rx, ry := max((maxX-minX)*0.5+extra, 6), max((maxY-minY)*0.5+extra, 6)
					if math.Hypot(float64((lx-cx)/rx), float64((ly-cy)/ry)) <= 1.08 {
						return i
					}
				case editor.MosaicShapeBrush:
					br := max(float32(it.Width)*base*2.6, 12.0) + extra
					if len(it.Points) >= 2 {
						for j := 1; j < len(it.Points); j++ {
							px0, py0 := toLocalScr(it.Points[j-1][0], it.Points[j-1][1])
							px1, py1 := toLocalScr(it.Points[j][0], it.Points[j][1])
							if segDist(lx, ly, px0, py0, px1, py1) <= br {
								return i
							}
						}
					} else if segDist(lx, ly, x0, y0, x1, y1) <= br {
						return i
					}
				default:
					if lx >= minX-4-extra && lx <= maxX+4+extra && ly >= minY-4-extra && ly <= maxY+4+extra {
						return i
					}
				}
			case editor.AnnotateStep:
				stepR := max(float32(it.Width)*base*2.6, 12.0) + extra
				if dist2D(lx, ly, x0, y0) <= stepR+6 {
					return i
				}
			case editor.AnnotateText:
				tr := textRects[i]
				if lx >= tr.X-4-extra && lx <= tr.X+tr.W+4+extra && ly >= tr.Y-4-extra && ly <= tr.Y+tr.H+4+extra {
					return i
				}
			case editor.AnnotatePen, editor.AnnotateHighlighter:
				inkR := float32(12)
				if it.Kind == editor.AnnotateHighlighter {
					inkR = max(inkR, editor.InkScreenWidth(it.Kind, it.Width, base)*0.5+4)
				}
				strokes := it.InkStrokes()
				if len(strokes) == 0 {
					if segDist(lx, ly, x0, y0, x1, y1) <= inkR+extra {
						return i
					}
					continue
				}
				for _, s := range strokes {
					if len(s) == 1 {
						px, py := toLocalScr(s[0][0], s[0][1])
						if dist2D(lx, ly, px, py) <= inkR+extra {
							return i
						}
						continue
					}
					for j := 1; j < len(s); j++ {
						px0, py0 := toLocalScr(s[j-1][0], s[j-1][1])
						px1, py1 := toLocalScr(s[j][0], s[j][1])
						if segDist(lx, ly, px0, py0, px1, py1) <= inkR+extra {
							return i
						}
					}
				}
			}
		}
		return -1
	}
	hitExisting := func(lx, ly float32) int { return hitObjectWithRadius(lx, ly, 0) }
	eraserScrRad := max(float32(a.annotateUI.eraserRadiusNorm())*base, 6.0)
	scaleX := float64(dst.W) / (visCrop.Width() * float64(max(base, 1)))
	scaleY := float64(dst.H) / (visCrop.Height() * float64(max(base, 1)))

	applyEraserSegment := func(nx0, ny0, nx1, ny1 float64, sx0, sy0, sx1, sy1 float32) {
		recordOnce := func() {
			if !a.annotateUI.eraseRecorded {
				a.Annotations.RecordSnapshot()
				a.annotateUI.eraseRecorded = true
			}
		}
		if a.annotateUI.EraserObjectMode {
			dist := dist2D(sx0, sy0, sx1, sy1)
			steps := max(int(math.Ceil(float64(dist)/max(float64(eraserScrRad)*0.45, 4.0))), 1)
			if steps > 32 {
				steps = 32
			}
			for k := 0; k <= steps; k++ {
				t := float32(k) / float32(steps)
				px := sx0 + (sx1-sx0)*t
				py := sy0 + (sy1-sy0)*t
				for {
					idx := hitObjectWithRadius(px, py, eraserScrRad*0.75)
					if idx < 0 {
						break
					}
					recordOnce()
					a.Annotations.Items = append(a.Annotations.Items[:idx], a.Annotations.Items[idx+1:]...)
					rebuildTextRects()
					a.annotateUI.SelectedIdx = -1
				}
			}
			return
		}
		if a.Annotations.ErasePartialAtSegment(nx0, ny0, nx1, ny1, a.annotateUI.eraserRadiusNorm(), scaleX, scaleY, a.annotateUI.eraseNewStroke, recordOnce) {
			rebuildTextRects()
			a.annotateUI.SelectedIdx = -1
			a.annotateUI.erasePartialHit = true
		} else if !a.annotateUI.erasePartialHit {
			// Smart direct-object fallback: if clicking/rubbing an atomic vector shape directly with no brush/mosaic hit
			idx := hitObjectWithRadius(sx1, sy1, eraserScrRad*0.65)
			if idx >= 0 && idx < len(a.Annotations.Items) {
				k := a.Annotations.Items[idx].Kind
				if k != editor.AnnotatePen && k != editor.AnnotateHighlighter && k != editor.AnnotateMosaic {
					recordOnce()
					a.Annotations.Items = append(a.Annotations.Items[:idx], a.Annotations.Items[idx+1:]...)
					rebuildTextRects()
					a.annotateUI.SelectedIdx = -1
				}
			}
		}
		a.annotateUI.eraseNewStroke = false
	}

	hitResizeHandle := func(lx, ly float32) (string, myui.Cursor) {
		selIdx := a.annotateUI.SelectedIdx
		if selIdx < 0 || selIdx >= len(a.Annotations.Items) {
			return "", myui.CursorDefault
		}
		sel := a.Annotations.Items[selIdx]
		switch sel.Kind {
		case editor.AnnotateArrow, editor.AnnotateLine:
			p0x, p0y := toLocalScr(sel.X0, sel.Y0)
			p1x, p1y := toLocalScr(sel.X1, sel.Y1)
			if dist2D(lx, ly, p0x, p0y) <= 11 {
				return "p0", myui.CursorMove
			}
			if dist2D(lx, ly, p1x, p1y) <= 11 {
				return "p1", myui.CursorMove
			}
		case editor.AnnotateRect, editor.AnnotateEllipse, editor.AnnotateMosaic, editor.AnnotateSpotlight:
			if sel.Kind == editor.AnnotateMosaic && sel.MosaicShape == editor.MosaicShapeBrush {
				return "", myui.CursorDefault
			}
			minNX, maxNX := math.Min(sel.X0, sel.X1), math.Max(sel.X0, sel.X1)
			minNY, maxNY := math.Min(sel.Y0, sel.Y1), math.Max(sel.Y0, sel.Y1)
			sx0, sy0 := toLocalScr(minNX, minNY)
			sx1, sy1 := toLocalScr(maxNX, maxNY)
			if dist2D(lx, ly, sx0, sy0) <= 11 {
				return "tl", myui.CursorResizeNWSE
			}
			if dist2D(lx, ly, sx1, sy1) <= 11 {
				return "br", myui.CursorResizeNWSE
			}
			if dist2D(lx, ly, sx1, sy0) <= 11 {
				return "tr", myui.CursorResizeNESW
			}
			if dist2D(lx, ly, sx0, sy1) <= 11 {
				return "bl", myui.CursorResizeNESW
			}
		case editor.AnnotateText:
			tr := textRects[selIdx]
			hx, hy := tr.X+tr.W+4, tr.Y+tr.H+4
			if dist2D(lx, ly, hx, hy) <= 11 {
				return "text-scale", myui.CursorResizeNWSE
			}
		}
		return "", myui.CursorDefault
	}

	cursorForResize := func(part string) myui.Cursor {
		switch part {
		case "tl", "br", "text-scale":
			return myui.CursorResizeNWSE
		case "tr", "bl":
			return myui.CursorResizeNESW
		case "p0", "p1":
			return myui.CursorMove
		default:
			return myui.CursorDefault
		}
	}

	layer := myui.Box(c.Key("annotate-stage-layer")).Absolute().Fill()
	pureInkTool := a.annotateUI.Tool == editor.AnnotatePen || a.annotateUI.Tool == editor.AnnotateHighlighter
	mosaicBrushTool := a.annotateUI.Tool == editor.AnnotateMosaic && a.annotateUI.MosaicShape == editor.MosaicShapeBrush
	brushToolActive := pureInkTool || mosaicBrushTool
	brushScrDiam := editor.InkScreenWidth(a.annotateUI.Tool, a.annotateUI.strokeWidthNorm(), base)
	if mosaicBrushTool {
		brushScrDiam = max(base*float32(a.annotateUI.strokeWidthNorm())*5.2, 16.0)
	}
	var ptrX, ptrY float32
	var overLayer, overImage bool
	if interactive {
		ptrX, ptrY, overLayer = layer.PointerPosition()
		overImage = overLayer && ptrX >= dst.X && ptrX <= dst.X+dst.W && ptrY >= dst.Y && ptrY <= dst.Y+dst.H
	}
	var useCustomReticle bool
	if !interactive {
		a.annotateUI.resetActiveGestures()
		a.annotateUI.SelectedIdx = -1
		layer.PassThrough()
	} else {
		var hovHandle string
		var hovHandleCur myui.Cursor
		hovExisting := false
		if overLayer && a.annotateUI.Tool != editor.AnnotateEraser && !pureInkTool && !a.annotateUI.EditingText {
			hovHandle, hovHandleCur = hitResizeHandle(ptrX, ptrY)
			if hovHandle == "" && overImage && !a.annotateUI.drawing {
				hovExisting = hitExisting(ptrX, ptrY) >= 0
			}
		}
		switch {
		case a.annotateUI.panningCanvas:
			layer.Cursor(myui.CursorGrabbing)
		case spaceHeld && !st.Viewport.FitMode:
			layer.Cursor(myui.CursorGrab)
		case a.annotateUI.resizing != "":
			layer.Cursor(cursorForResize(a.annotateUI.resizing))
		case a.annotateUI.moving:
			layer.Cursor(myui.CursorMove)
		case hovHandle != "":
			layer.Cursor(hovHandleCur)
		case hovExisting && a.annotateUI.Tool == editor.AnnotateSelect:
			layer.Cursor(myui.CursorMove)
		case a.annotateUI.Tool == editor.AnnotateEraser:
			if overImage || a.annotateUI.erasing {
				layer.Cursor(myui.CursorNone)
			} else {
				layer.Cursor(myui.CursorDefault)
			}
		case a.annotateUI.Tool == editor.AnnotateSelect:
			if !st.Viewport.FitMode {
				layer.Cursor(myui.CursorGrab)
			} else {
				layer.Cursor(myui.CursorDefault)
			}
		case a.annotateUI.Tool == editor.AnnotateText:
			if overImage {
				layer.Cursor(myui.CursorText)
			} else {
				layer.Cursor(myui.CursorDefault)
			}
		case brushToolActive:
			if overImage || a.annotateUI.drawing {
				// Single-layer vector brush ring painted in layer.Draw (OS cursor hidden cleanly)
				layer.Cursor(myui.CursorNone)
			} else {
				layer.Cursor(myui.CursorDefault)
			}
		default:
			if hovExisting {
				layer.Cursor(myui.CursorMove)
			} else if overImage || a.annotateUI.drawing {
				// Single-layer antialiased hairline reticle without Win32 IDC_CROSS center-dot artifacts
				useCustomReticle = true
				layer.Cursor(myui.CursorNone)
			} else {
				layer.Cursor(myui.CursorDefault)
			}
		}

		layer.HitTest(func(x, y float32, r myui.Rect) bool {
			if a.annotateUI.drawing || a.annotateUI.erasing || a.annotateUI.moving || a.annotateUI.panningCanvas || a.annotateUI.resizing != "" || a.annotateUI.EditingText {
				return true
			}
			return x >= r.X+dst.X && x <= r.X+dst.X+dst.W && y >= r.Y+dst.Y && y <= r.Y+dst.Y+dst.H
		})

		layer.HandleInput(func(ev myui.InputEvent) bool {
			switch ev.Kind {
			case myui.InputZoom:
				if ev.Scale > 0 && imgW > 0 {
					st.Viewport.ZoomAt(ev.X, ev.Y, st.StageW, st.StageH, imgW, imgH, ev.Scale, insets)
				}
				return true

			case myui.InputScroll:
				if imgW <= 0 || imgH <= 0 {
					return false
				}
				ev = a.normalizeScroll(ev)
				ctrlHeld := ev.Mods&myui.Cmd != 0 || ev.Mods&myui.Ctrl != 0
				altHeld := ev.Mods&myui.Alt != 0
				if !ev.Precise || ctrlHeld || altHeld {
					a.handleCanvasWheelZoom(ev, st.StageW, st.StageH, imgW, imgH, insets)
					return true
				}
				if st.Viewport.FitMode {
					return true // touchpad two-finger scroll never zooms in Fit (pinch zooms)
				}
				st.Viewport.Pan(-ev.DX, -ev.DY, st.StageW, st.StageH, imgW, imgH, insets)
				return true

			case myui.InputPointerDown:
				// Middle-mouse OR Space+Left-Drag pans the zoomed canvas immediately!
				if ev.Button == 2 || (ev.Button == 0 && spaceHeld) {
					a.annotateUI.panningCanvas = true
					a.annotateUI.panLastX = ev.X
					a.annotateUI.panLastY = ev.Y
					return true
				}
				if ev.Button != 0 {
					return false
				}
				if a.annotateUI.EditingText {
					a.commitPendingText()
					return true
				}

				nx, ny := toNorm(ev.X, ev.Y)

				// Conflict-free Dual-Mode Eraser: NEVER hijacks clicks to select/move existing items!
				if a.annotateUI.Tool == editor.AnnotateEraser {
					a.annotateUI.SelectedIdx = -1
					a.annotateUI.erasing = true
					a.annotateUI.eraseRecorded = false
					a.annotateUI.eraseNewStroke = true
					a.annotateUI.erasePartialHit = false
					a.annotateUI.eraseLastNX = nx
					a.annotateUI.eraseLastNY = ny
					a.annotateUI.eraseLastSX = ev.X
					a.annotateUI.eraseLastSY = ev.Y
					applyEraserSegment(nx, ny, nx, ny, ev.X, ev.Y, ev.X, ev.Y)
					return true
				}

				// Brush tools (Pen / Highlighter) ALWAYS paint, as in Photoshop, Snagit, CleanShot & Markup:
				// a press never grabs, resizes or selects an existing annotation.
				brushTool := a.annotateUI.Tool == editor.AnnotatePen || a.annotateUI.Tool == editor.AnnotateHighlighter

				// Check endpoint/corner/scale resize handles on currently selected annotation first!
				if handle, _ := hitResizeHandle(ev.X, ev.Y); handle != "" && !brushTool {
					selIdx := a.annotateUI.SelectedIdx
					sel := &a.Annotations.Items[selIdx]
					a.Annotations.RecordSnapshot()
					a.annotateUI.resizing = handle
					if handle == "text-scale" {
						a.annotateUI.resizeStartX = ev.X
						a.annotateUI.resizeStartY = ev.Y
						a.annotateUI.resizeInitScale = sel.EffectiveTextScale()
					} else if handle == "tl" || handle == "tr" || handle == "bl" || handle == "br" {
						minNX, maxNX := math.Min(sel.X0, sel.X1), math.Max(sel.X0, sel.X1)
						minNY, maxNY := math.Min(sel.Y0, sel.Y1), math.Max(sel.Y0, sel.Y1)
						sel.X0, sel.Y0 = minNX, minNY
						sel.X1, sel.Y1 = maxNX, maxNY
					}
					return true
				}

				// Only grab/move existing annotations when using Select tool, holding Alt, or double-clicking
				// an existing Text callout with the Text tool. Drawing new shapes (Arrow/Line/Rect/Ellipse/Step/Mosaic)
				// starts cleanly on top without hijacking annotations underneath!
				allowPickExisting := a.annotateUI.Tool == editor.AnnotateSelect || ev.Mods&myui.Alt != 0
				if hitIdx := hitExisting(ev.X, ev.Y); hitIdx >= 0 && !brushTool {
					it := a.Annotations.Items[hitIdx]
					if ev.Clicks >= 2 && it.Kind == editor.AnnotateText && (allowPickExisting || a.annotateUI.Tool == editor.AnnotateText) {
						a.annotateUI.SelectedIdx = hitIdx
						a.syncAnnotateFromItem(it)
						a.annotateUI.EditingText = true
						a.annotateUI.EditingIdx = hitIdx
						a.annotateUI.TextAnchorX = it.X0
						a.annotateUI.TextAnchorY = it.Y0
						a.annotateUI.TextDraft = it.Text
						return true
					}
					if allowPickExisting {
						a.annotateUI.SelectedIdx = hitIdx
						a.syncAnnotateFromItem(it)
						a.annotateUI.moving = true
						a.annotateUI.moveRecorded = false
						a.annotateUI.moveLastNX = nx
						a.annotateUI.moveLastNY = ny
						return true
					}
				}

				// Select / Pan tool on empty canvas: deselect, double-click toggles Fit↔1:1, drag pans when zoomed!
				if a.annotateUI.Tool == editor.AnnotateSelect {
					a.annotateUI.SelectedIdx = -1
					if ev.Clicks >= 2 && imgW > 0 {
						st.Viewport.ToggleFitOrActual(ev.X, ev.Y, st.StageW, st.StageH, imgW, imgH, insets)
						return true
					}
					if !st.Viewport.FitMode {
						a.annotateUI.panningCanvas = true
						a.annotateUI.panLastX = ev.X
						a.annotateUI.panLastY = ev.Y
					}
					return true
				}

				// 1-Click Step Counter Badge!
				if a.annotateUI.Tool == editor.AnnotateStep {
					step := a.Annotations.NextStepNumber()
					a.Annotations.Push(editor.Annotation{
						Kind:    editor.AnnotateStep,
						X0:      nx,
						Y0:      ny,
						X1:      nx,
						Y1:      ny,
						Color:   a.annotateUI.currentColor(),
						Width:   a.annotateUI.strokeWidthNorm(),
						StepNum: step,
						Opacity: a.annotateUI.effectiveOpacity(),
					})
					a.annotateUI.SelectedIdx = len(a.Annotations.Items) - 1
					return true
				}

				// 1-Click WYSIWYG Inline Text Callout (0px anchor mismatch between editor & committed render!)
				if a.annotateUI.Tool == editor.AnnotateText {
					fontSize := max(float32(a.annotateUI.effectiveTextScale())*base, 2.0)
					sampleSp := editor.BuildAnnotationTextSpan(editor.Annotation{
						Kind:       editor.AnnotateText,
						Text:       "Ag",
						Color:      a.annotateUI.currentColor(),
						TextStyle:  a.annotateUI.TextStyle,
						TextFont:   a.annotateUI.TextFont,
						FontFamily: a.annotateUI.TextFontFamily,
						TextScale:  a.annotateUI.effectiveTextScale(),
						Bold:       a.annotateUI.TextBold,
						Italic:     a.annotateUI.TextItalic,
						Underline:  a.annotateUI.TextUnderline,
						Opacity:    a.annotateUI.effectiveOpacity(),
					}, fontSize)
					_, sampleH := c.MeasureText(0, sampleSp)
					estRect, _, _, _ := editor.AnnotationTextMetrics(fontSize*3, sampleH, 0, 0, fontSize, a.annotateUI.TextStyle)
					estH := estRect.H
					// Anchor vertically centered on cursor click and clamp inside image so inline box == committed box!
					axScr := clamp32F(ev.X, dst.X+4, max(dst.X+dst.W-48, dst.X+4))
					ayScr := clamp32F(ev.Y-estH*0.5, dst.Y+4, max(dst.Y+dst.H-estH-4, dst.Y+4))
					anx, any := toNorm(axScr, ayScr)
					a.annotateUI.SelectedIdx = -1
					a.annotateUI.EditingText = true
					a.annotateUI.EditingIdx = -1
					a.annotateUI.TextAnchorX = anx
					a.annotateUI.TextAnchorY = any
					a.annotateUI.TextDraft = ""
					return true
				}

				// Drag-to-draw geometric shape / pen / highlighter / mosaic / spotlight
				a.annotateUI.SelectedIdx = -1
				a.annotateUI.drawing = true
				ex := a.annExtra()
				draftOpacity := a.annotateUI.effectiveOpacity()
				if a.annotateUI.Tool == editor.AnnotateSpotlight {
					draftOpacity = ex.effectiveSpotlightDim()
				}
				a.annotateUI.draft = editor.Annotation{
					Kind:           a.annotateUI.Tool,
					X0:             nx,
					Y0:             ny,
					X1:             nx,
					Y1:             ny,
					Color:          a.annotateUI.currentColor(),
					Width:          a.annotateUI.strokeWidthNorm(),
					FillMode:       a.annotateUI.FillMode,
					MosaicShape:    a.annotateUI.MosaicShape,
					MosaicMode:     a.annotateUI.MosaicMode,
					SpotlightShape: ex.spotlightShape,
					Opacity:        draftOpacity,
				}
				if a.annotateUI.Tool == editor.AnnotateHighlighter || a.annotateUI.Tool == editor.AnnotatePen ||
					(a.annotateUI.Tool == editor.AnnotateMosaic && a.annotateUI.MosaicShape == editor.MosaicShapeBrush) {
					a.annotateUI.draft.Points = [][2]float64{{nx, ny}}
				}
				return true

			case myui.InputPointerMove:
				if ev.Button < 0 && a.annotateUI.hasActiveGesture() {
					a.annotateUI.resetActiveGestures()
					return false
				}
				if a.annotateUI.erasing {
					nx, ny := toNorm(ev.X, ev.Y)
					applyEraserSegment(a.annotateUI.eraseLastNX, a.annotateUI.eraseLastNY, nx, ny, a.annotateUI.eraseLastSX, a.annotateUI.eraseLastSY, ev.X, ev.Y)
					a.annotateUI.eraseLastNX = nx
					a.annotateUI.eraseLastNY = ny
					a.annotateUI.eraseLastSX = ev.X
					a.annotateUI.eraseLastSY = ev.Y
					return true
				}
				if a.annotateUI.panningCanvas {
					dx := ev.X - a.annotateUI.panLastX
					dy := ev.Y - a.annotateUI.panLastY
					a.annotateUI.panLastX = ev.X
					a.annotateUI.panLastY = ev.Y
					if imgW > 0 {
						st.Viewport.Pan(dx, dy, st.StageW, st.StageH, imgW, imgH, insets)
					}
					return true
				}
				if a.annotateUI.resizing != "" {
					idx := a.annotateUI.SelectedIdx
					if idx < 0 || idx >= len(a.Annotations.Items) {
						a.annotateUI.resizing = ""
						return false
					}
					if a.annotateUI.resizing == "text-scale" {
						delta := float64((ev.X-a.annotateUI.resizeStartX)*0.45+(ev.Y-a.annotateUI.resizeStartY)*0.85) / float64(max(base, 120))
						ns := clampF64(a.annotateUI.resizeInitScale+delta, 0.016, 0.095)
						a.Annotations.Items[idx].TextScale = ns
						a.annotateUI.TextScale = ns
						return true
					}
					nx, ny := toNorm(ev.X, ev.Y)
					it := &a.Annotations.Items[idx]
					oldX0, oldY0, oldX1, oldY1 := it.X0, it.Y0, it.X1, it.Y1
					shiftHeld := ev.Mods&myui.Shift != 0
					if shiftHeld {
						if it.Kind == editor.AnnotateArrow || it.Kind == editor.AnnotateLine {
							ax, ay := it.X0, it.Y0
							if a.annotateUI.resizing == "p0" {
								ax, ay = it.X1, it.Y1
							}
							dxPx := (nx - ax) * float64(max(dst.W, 1))
							dyPx := (ny - ay) * float64(max(dst.H, 1))
							dist := math.Hypot(dxPx, dyPx)
							if dist > 1e-4 {
								ang := math.Round(math.Atan2(dyPx, dxPx)/(math.Pi/12.0)) * (math.Pi / 12.0)
								nx = clampF64(ax+(dist*math.Cos(ang))/float64(max(dst.W, 1)), 0, 1)
								ny = clampF64(ay+(dist*math.Sin(ang))/float64(max(dst.H, 1)), 0, 1)
							}
						} else if a.annotateUI.resizing == "tl" || a.annotateUI.resizing == "tr" || a.annotateUI.resizing == "bl" || a.annotateUI.resizing == "br" {
							var ax, ay float64
							switch a.annotateUI.resizing {
							case "tl":
								ax, ay = it.X1, it.Y1
							case "tr":
								ax, ay = it.X0, it.Y1
							case "bl":
								ax, ay = it.X1, it.Y0
							default: // "br"
								ax, ay = it.X0, it.Y0
							}
							dxPx := (nx - ax) * float64(max(dst.W, 1))
							dyPx := (ny - ay) * float64(max(dst.H, 1))
							side := math.Max(math.Abs(dxPx), math.Abs(dyPx))
							sxSign, sySign := 1.0, 1.0
							if dxPx < 0 {
								sxSign = -1.0
							}
							if dyPx < 0 {
								sySign = -1.0
							}
							nx = clampF64(ax+(sxSign*side)/float64(max(dst.W, 1)), 0, 1)
							ny = clampF64(ay+(sySign*side)/float64(max(dst.H, 1)), 0, 1)
						}
					}
					switch a.annotateUI.resizing {
					case "p0", "tl":
						it.X0 = nx
						it.Y0 = ny
					case "tr":
						it.X1 = nx
						it.Y0 = ny
					case "bl":
						it.X0 = nx
						it.Y1 = ny
					default: // "p1", "br"
						it.X1 = nx
						it.Y1 = ny
					}
					// Remap Rect/Ellipse Mosaic erase paths proportionally so erased holes stay aligned with resized bounds!
					if it.Kind == editor.AnnotateMosaic && len(it.ErasePaths) > 0 && it.MosaicShape != editor.MosaicShapeBrush {
						oldMinX, oldMaxX := math.Min(oldX0, oldX1), math.Max(oldX0, oldX1)
						oldMinY, oldMaxY := math.Min(oldY0, oldY1), math.Max(oldY0, oldY1)
						newMinX, newMaxX := math.Min(it.X0, it.X1), math.Max(it.X0, it.X1)
						newMinY, newMaxY := math.Min(it.Y0, it.Y1), math.Max(it.Y0, it.Y1)
						ow, oh := oldMaxX-oldMinX, oldMaxY-oldMinY
						nw, nh := newMaxX-newMinX, newMaxY-newMinY
						if ow > 1e-6 && oh > 1e-6 && nw > 1e-6 && nh > 1e-6 {
							for si := range it.ErasePaths {
								for pi := range it.ErasePaths[si].Points {
									pt := &it.ErasePaths[si].Points[pi]
									pt[0] = newMinX + ((pt[0]-oldMinX)/ow)*nw
									pt[1] = newMinY + ((pt[1]-oldMinY)/oh)*nh
								}
							}
						}
					}
					return true
				}
				if a.annotateUI.moving {
					idx := a.annotateUI.SelectedIdx
					if idx < 0 || idx >= len(a.Annotations.Items) {
						a.annotateUI.moving = false
						return false
					}
					nx, ny := toNorm(ev.X, ev.Y)
					dx, dy := nx-a.annotateUI.moveLastNX, ny-a.annotateUI.moveLastNY
					if math.Hypot(dx, dy) > 0.0005 {
						if !a.annotateUI.moveRecorded {
							a.Annotations.RecordSnapshot()
							a.annotateUI.moveRecorded = true
						}
						it := &a.Annotations.Items[idx]
						if it.Kind == editor.AnnotateText {
							// Clamp using exact measured screen size converted back to normalized space!
							tr := textRects[idx]
							nw := float64(tr.W/max(dst.W, 1)) * visCrop.Width()
							nh := float64(tr.H/max(dst.H, 1)) * visCrop.Height()
							it.X0 = clampF64(it.X0+dx, 0, max(1.0-nw, 0))
							it.Y0 = clampF64(it.Y0+dy, 0, max(1.0-nh, 0))
							it.X1, it.Y1 = it.X0, it.Y0
						} else {
							it.MoveBy(dx, dy)
						}
						a.annotateUI.moveLastNX = nx
						a.annotateUI.moveLastNY = ny
					}
					return true
				}
				if !a.annotateUI.drawing {
					return false
				}

				sx1, sy1 := ev.X, ev.Y
				if ev.Mods&myui.Shift != 0 {
					sx0, sy0 := toLocalScr(a.annotateUI.draft.X0, a.annotateUI.draft.Y0)
					switch a.annotateUI.draft.Kind {
					case editor.AnnotateLine, editor.AnnotateArrow:
						sx1, sy1 = snapLine15(sx0, sy0, sx1, sy1)
					case editor.AnnotateRect, editor.AnnotateEllipse, editor.AnnotateSpotlight:
						sx1, sy1 = editor.SnapSquareBox(sx0, sy0, sx1, sy1)
					case editor.AnnotateMosaic:
						if a.annotateUI.draft.MosaicShape != editor.MosaicShapeBrush {
							sx1, sy1 = editor.SnapSquareBox(sx0, sy0, sx1, sy1)
						}
					}
				}
				nx, ny := toNorm(sx1, sy1)
				a.annotateUI.draft.X1 = nx
				a.annotateUI.draft.Y1 = ny
				if a.annotateUI.draft.Kind == editor.AnnotateHighlighter || a.annotateUI.draft.Kind == editor.AnnotatePen {
					// Sample freehand ink by SCREEN distance (1.5px) so strokes stay silky at any zoom level
					pts := a.annotateUI.draft.Points
					if len(pts) == 0 {
						a.annotateUI.draft.Points = append(pts, [2]float64{nx, ny})
					} else {
						lx, ly := toLocalScr(pts[len(pts)-1][0], pts[len(pts)-1][1])
						if dist2D(sx1, sy1, lx, ly) >= 1.5 {
							a.annotateUI.draft.Points = append(pts, [2]float64{nx, ny})
						}
					}
				} else if a.annotateUI.draft.Kind == editor.AnnotateMosaic && a.annotateUI.draft.MosaicShape == editor.MosaicShapeBrush {
					pts := a.annotateUI.draft.Points
					if len(pts) == 0 || math.Hypot(nx-pts[len(pts)-1][0], ny-pts[len(pts)-1][1]) > 0.002 {
						a.annotateUI.draft.Points = append(pts, [2]float64{nx, ny})
					}
				}
				return true

			case myui.InputPointerUp:
				if a.annotateUI.erasing {
					a.annotateUI.erasing = false
					a.annotateUI.eraseRecorded = false
					a.annotateUI.eraseNewStroke = false
					return true
				}
				if a.annotateUI.panningCanvas {
					a.annotateUI.panningCanvas = false
					return true
				}
				if a.annotateUI.resizing != "" {
					a.annotateUI.resizing = ""
					return true
				}
				if a.annotateUI.moving {
					a.annotateUI.moving = false
					return true
				}
				if !a.annotateUI.drawing {
					return false
				}
				a.annotateUI.drawing = false
				if !ev.Canceled {
					d := a.annotateUI.draft
					sx0, sy0 := toLocalScr(d.X0, d.Y0)
					sx1, sy1 := toLocalScr(d.X1, d.Y1)
					span := math.Hypot(float64(sx1-sx0), float64(sy1-sy0))
					isBrushStroke := d.Kind == editor.AnnotatePen || d.Kind == editor.AnnotateHighlighter ||
						(d.Kind == editor.AnnotateMosaic && d.MosaicShape == editor.MosaicShapeBrush)
					if isBrushStroke && span >= 4 && len(d.Points) < 2 {
						d.Points = append(d.Points, [2]float64{d.X1, d.Y1})
					}
					if d.Kind == editor.AnnotatePen || d.Kind == editor.AnnotateHighlighter {
						// Photoshop-style ink layer: a click leaves a dot, and consecutive same-style strokes
						// merge into the topmost ink layer. Never auto-select, so painting just continues.
						if len(d.Points) > 0 {
							top := len(a.Annotations.Items) - 1
							if !a.annotateUI.inkForceNew && top >= 0 && a.Annotations.Items[top].CanMergeInk(d) {
								a.Annotations.AppendInkStroke(top, d.Points)
							} else {
								a.Annotations.Push(editor.NewInkLayer(d))
							}
							a.annotateUI.inkForceNew = false
						}
						a.annotateUI.SelectedIdx = -1
					} else if span >= 4 || len(d.Points) >= 2 {
						a.Annotations.Push(d)
						a.annotateUI.SelectedIdx = len(a.Annotations.Items) - 1
					}
				}
				return true
			}
			return false
		})
	}

	// Mount WYSIWYG inline text editor positioned at EXACT (sx, sy) with matching font, size, padding & style!
	// Uses TextInputBase (zero hidden padding/border) + custom Draw backdrop (zero layout border inset)
	// so the live glyph origin (sx+padX, sy+padY) matches committed PaintVectorAnnotation with 0.00px drift.
	if interactive && a.annotateUI.EditingText {
		layer.Children(func() {
			sx, sy := toLocalScr(a.annotateUI.TextAnchorX, a.annotateUI.TextAnchorY)
			col := a.annotateUI.currentColor()
			fontSize := max(float32(a.annotateUI.effectiveTextScale())*base, 2.0)
			previewAnn := editor.Annotation{
				Kind:       editor.AnnotateText,
				X0:         a.annotateUI.TextAnchorX,
				Y0:         a.annotateUI.TextAnchorY,
				Color:      col,
				Text:       a.annotateUI.TextDraft,
				TextStyle:  a.annotateUI.TextStyle,
				TextFont:   a.annotateUI.TextFont,
				FontFamily: a.annotateUI.TextFontFamily,
				TextScale:  a.annotateUI.effectiveTextScale(),
				Bold:       a.annotateUI.TextBold,
				Italic:     a.annotateUI.TextItalic,
				Underline:  a.annotateUI.TextUnderline,
				Opacity:    a.annotateUI.effectiveOpacity(),
			}
			sp := editor.BuildAnnotationTextSpan(previewAnn, fontSize)
			measSp := sp
			if measSp.Text == "" {
				measSp.Text = a.tr().TextPlaceholder
			}
			tw, th := c.MeasureText(0, measSp)
			bgRect, textX, textY, rad := editor.AnnotationTextMetrics(tw, th, sx, sy, fontSize, previewAnn.TextStyle)
			padX := textX - sx
			padY := textY - sy
			maxBoxW := max(st.StageW-24, 128)
			boxW := clamp32F(bgRect.W+24, 128, maxBoxW)
			boxLeft := clamp32F(sx, 8, max(st.StageW-boxW-12, 8))
			boxH := max(bgRect.H, fontSize*1.35+padY*2)
			effA := previewAnn.EffectiveOpacity()

			editorBox := myui.Row(c.Key("ann-inline-text-box")).
				Absolute().Left(boxLeft).Top(sy).
				Width(boxW).MinHeight(boxH).
				Padding(padY, padX).
				AlignItems(myui.Start)

			styleKind := previewAnn.TextStyle
			editorBox.Draw(func(p *myui.Painter, r myui.Rect) {
				switch styleKind {
				case editor.TextStylePlain:
					// Pure borderless/backgroundless text: only paint a hair-thin focus guide outside the glyph box while editing
					p.Stroke(myui.Rect{X: r.X - 1, Y: r.Y - 1, W: r.W + 2, H: r.H + 2}, ColorAccentCyan.Alpha(0.55), 4, 1.0)
				case editor.TextStyleSolid:
					p.Fill(r, myui.RGBA(col.R, col.G, col.B, effA), rad)
					p.Stroke(r, myui.RGBA(255, 255, 255, 0.30*effA), rad, max(fontSize*0.05, 1.0))
				case editor.TextStyleOutline:
					p.Stroke(myui.Rect{X: r.X - 1, Y: r.Y - 1, W: r.W + 2, H: r.H + 2}, ColorAccentBorder, 4, 1.0)
				case editor.TextStyleHighlight:
					p.Fill(r, myui.RGBA(col.R, col.G, col.B, 0.30*effA), rad)
					p.Stroke(r, myui.RGBA(col.R, col.G, col.B, 0.45*effA), rad, max(fontSize*0.045, 0.9))
				default: // TextStyleBadge
					p.Fill(r, myui.RGBA(18, 20, 26, 0.84*effA), rad)
					p.Stroke(r, myui.RGBA(col.R, col.G, col.B, 0.55*effA), rad, max(fontSize*0.055, 1.0))
				}
			})

			editorBox.Children(func() {
				inp := myui.TextAreaBase(c.Key("ann-inline-text-input"), &a.annotateUI.TextDraft).
					Grow(1).AutoFocus().
					MinHeight(max(th, fontSize*1.25)).
					FontSize(fontSize).
					FontWeight(sp.Weight).
					Padding(0).
					Background(myui.Transparent).
					Border(0, myui.Transparent).
					FocusRingColor(myui.Transparent).
					TextColor(sp.Color).
					Placeholder(a.tr().TextPlaceholder).
					Tooltip(a.tr().TextMultilineHint).
					Label(a.tr().ToolText).
					OnTextKey(func(k myui.TextKey) bool {
						if k.Key == myui.KeyEnter && k.Mods&myui.Shift == 0 {
							a.commitPendingText()
							return true
						}
						return false
					})
				if sp.Font != "" {
					inp.Font(sp.Font)
				} else if previewAnn.TextFontFamily() != "" {
					inp.Font(previewAnn.TextFontFamily())
				}
				if previewAnn.Italic {
					inp.Italic()
				}
				if previewAnn.Underline {
					inp.Underline()
				}
			})
		})
	}

	rot90 := st.Viewport.Rotation90
	rec := a.Recipe
	// Sync display flip from Viewport so Inspect ephemeral flip matches GPU stage rendering.
	rec.FlipH = st.Viewport.FlipH
	rec.FlipV = st.Viewport.FlipV
	rawAspect := float64(max(asset.Width, 1)) / float64(max(asset.Height, 1))
	if rot90 == 90 || rot90 == 270 {
		rawAspect = 1.0 / rawAspect
	}

	// Ensure cached oriented+graded mosaic source buffer whenever any mosaic is visible or being drawn.
	var gradedThumb *image.NRGBA
	hasMosaic := a.annotateUI.drawing && a.annotateUI.draft.Kind == editor.AnnotateMosaic
	if !hasMosaic {
		for _, it := range a.Annotations.Items {
			if it.Kind == editor.AnnotateMosaic {
				hasMosaic = true
				break
			}
		}
	}
	mosaicSrc := asset.Preview
	if mosaicSrc == nil || mosaicSrc.Bounds().Dx() <= 0 || mosaicSrc.Bounds().Dy() <= 0 {
		mosaicSrc = asset.Thumb
	}
	if hasMosaic && mosaicSrc != nil && mosaicSrc.Bounds().Dx() > 0 && mosaicSrc.Bounds().Dy() > 0 {
		interactiveDrag := a.isInteractiveEditDragging()
		targetMaxSide := mosaicFullMaxSide
		if interactiveDrag {
			targetMaxSide = mosaicDragMaxSide
		}
		gradedThumb = a.ensureGradedMosaicThumb(c, asset.Path, mosaicSrc, rec, rot90, rawAspect, visCrop, targetMaxSide, interactiveDrag)
	}

	layer.Draw(func(p *myui.Painter, r myui.Rect) {
		fullBox := myui.Rect{X: r.X + dst.X, Y: r.Y + dst.Y, W: dst.W, H: dst.H}
		clipBox := intersectRectUI(fullBox, r)
		if st.Mode == app.ModeQuickEdit && a.Recipe.SplitCompare && !a.CompareHoldActive {
			splitOffset := dst.W * float32(clampF64(a.Recipe.SplitPos, 0, 1))
			rightHalf := myui.Rect{
				X: fullBox.X + splitOffset,
				Y: fullBox.Y,
				W: max(fullBox.W-splitOffset, 0),
				H: fullBox.H,
			}
			clipBox = intersectRectUI(rightHalf, r)
		}
		if clipBox.W <= 0 || clipBox.H <= 0 {
			return
		}
		p.Clip(clipBox, 0, func() {
			// Group all Spotlight cutouts into one EvenOdd dimming pass so multiple focus zones combine cleanly.
			var spotlights []editor.Annotation
			for _, item := range a.Annotations.Items {
				if item.Kind == editor.AnnotateSpotlight {
					spotlights = append(spotlights, item)
				}
			}
			if interactive && a.annotateUI.drawing && a.annotateUI.draft.Kind == editor.AnnotateSpotlight {
				spotlights = append(spotlights, a.annotateUI.draft)
			}
			if len(spotlights) > 0 {
				editor.PaintSpotlightGroup(p, fullBox, visCrop, spotlights)
			}

			mosaicSlot := 0
			for i, item := range a.Annotations.Items {
				if interactive && a.annotateUI.EditingText && i == a.annotateUI.EditingIdx {
					continue
				}
				selected := interactive && i == a.annotateUI.SelectedIdx
				if item.Kind == editor.AnnotateSpotlight {
					if selected {
						paintAnnotationLive(p, fullBox, visCrop, item, nil, true, false, myui.Rect{})
					}
					continue
				}
				var exactTextRect myui.Rect
				if item.Kind == editor.AnnotateText {
					tr := textRects[i]
					exactTextRect = myui.Rect{X: r.X + tr.X, Y: r.Y + tr.Y, W: tr.W, H: tr.H}
				}
				var patch *cachedMosaicPatch
				if item.Kind == editor.AnnotateMosaic {
					patch = a.getCachedMosaicPatch(mosaicSlot, item, false, gradedThumb)
					mosaicSlot++
				}
				paintAnnotationLive(p, fullBox, visCrop, item, patch, selected, false, exactTextRect)
			}
			if mosaicSlot < len(a.annotateUI.mosaicPatches) {
				var retired []*myui.Bitmap
				for j := mosaicSlot; j < len(a.annotateUI.mosaicPatches); j++ {
					if a.annotateUI.mosaicPatches[j].bmp != nil {
						retired = append(retired, a.annotateUI.mosaicPatches[j].bmp)
					}
					a.annotateUI.mosaicPatches[j] = cachedMosaicPatch{}
				}
				a.annotateUI.mosaicPatches = a.annotateUI.mosaicPatches[:mosaicSlot]
				a.deferDisposeBitmaps(retired...)
			}
			if interactive && a.annotateUI.drawing && a.annotateUI.draft.Kind != editor.AnnotateSpotlight {
				var draftPatch *cachedMosaicPatch
				if a.annotateUI.draft.Kind == editor.AnnotateMosaic {
					draftPatch = a.getCachedMosaicPatch(-1, a.annotateUI.draft, true, gradedThumb)
				}
				paintAnnotationLive(p, fullBox, visCrop, a.annotateUI.draft, draftPatch, false, true, myui.Rect{})
			}
			// Crisp auto-hiding circular Eraser ring (appears ONLY while pointer is over the image or actively erasing!)
			if interactive && a.annotateUI.Tool == editor.AnnotateEraser && (overImage || a.annotateUI.erasing) {
				ex := r.X + ptrX
				ey := r.Y + ptrY
				if !overLayer {
					ex = r.X + a.annotateUI.eraseLastSX
					ey = r.Y + a.annotateUI.eraseLastSY
				}
				er := eraserScrRad
				ringRect := myui.Rect{X: ex - er, Y: ey - er, W: er * 2, H: er * 2}
				fillCol := myui.RGBA(255, 255, 255, 0.08)
				strokeCol := myui.RGBA(255, 255, 255, 0.88)
				if a.annotateUI.EraserObjectMode {
					fillCol = myui.RGBA(248, 113, 113, 0.10)
					strokeCol = myui.RGBA(252, 165, 165, 0.92)
				}
				p.Fill(ringRect, fillCol, er)
				p.Stroke(myui.Rect{X: ex - er - 1, Y: ey - er - 1, W: (er + 1) * 2, H: (er + 1) * 2}, myui.RGBA(0, 0, 0, 0.45), er+1, 1)
				p.Stroke(ringRect, strokeCol, er, 1.3)
			}
			// Single-layer brush-size ring for Pen / Highlighter / Mosaic Brush (zero extra center dot)
			if interactive && brushToolActive && (overImage || a.annotateUI.drawing) && overLayer &&
				!a.annotateUI.panningCanvas && !(spaceHeld && !st.Viewport.FitMode) && a.annotateUI.resizing == "" && !a.annotateUI.moving {
				bx, by := r.X+ptrX, r.Y+ptrY
				br := max(brushScrDiam*0.5, 3.5)
				ringCol := myui.RGBA(255, 255, 255, 0.92)
				if !mosaicBrushTool {
					ink := a.annotateUI.currentColor()
					ringCol = myui.RGBA(ink.R, ink.G, ink.B, 0.95)
				} else {
					p.Fill(myui.Rect{X: bx - br, Y: by - br, W: br * 2, H: br * 2}, myui.RGBA(255, 255, 255, 0.07), br)
				}
				p.Stroke(myui.Rect{X: bx - br - 1, Y: by - br - 1, W: (br + 1) * 2, H: (br + 1) * 2}, myui.RGBA(0, 0, 0, 0.48), br+1, 1)
				p.Stroke(myui.Rect{X: bx - br, Y: by - br, W: br * 2, H: br * 2}, ringCol, br, 1.3)
			} else if interactive && useCustomReticle && overLayer &&
				!a.annotateUI.panningCanvas && !(spaceHeld && !st.Viewport.FitMode) {
				drawPrecisionReticle(p, r.X+ptrX, r.Y+ptrY)
			}
		})
	})
}

func intersectRectUI(a, b myui.Rect) myui.Rect {
	x0 := max(a.X, b.X)
	y0 := max(a.Y, b.Y)
	x1 := min(a.X+a.W, b.X+b.W)
	y1 := min(a.Y+a.H, b.Y+b.H)
	if x1 <= x0 || y1 <= y0 {
		return myui.Rect{}
	}
	return myui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

func recipeGradeHash(rec editor.Recipe) uint64 {
	var h uint64 = 1469598103934665603
	mix := func(v uint64) {
		h ^= v
		h *= 1099511628211
	}
	mix(math.Float64bits(rec.Exposure))
	mix(math.Float64bits(rec.Contrast))
	mix(math.Float64bits(rec.Highlights))
	mix(math.Float64bits(rec.Shadows))
	mix(math.Float64bits(rec.Whites))
	mix(math.Float64bits(rec.Blacks))
	mix(math.Float64bits(rec.Warmth))
	mix(math.Float64bits(rec.Tint))
	mix(math.Float64bits(rec.Vibrance))
	mix(math.Float64bits(rec.Saturation))
	mix(math.Float64bits(rec.Clarity))
	mix(math.Float64bits(rec.Dehaze))
	mix(math.Float64bits(rec.Sharpness))
	mix(math.Float64bits(rec.Vignette))
	mix(math.Float64bits(rec.Denoise))
	mix(math.Float64bits(rec.Grain))
	mix(math.Float64bits(rec.LUTIntensity))
	for i := 0; i < len(rec.LUTPath); i++ {
		mix(uint64(rec.LUTPath[i]))
	}
	mixCurve := func(ch editor.CurveChannel) {
		knots := ch.NormalizedKnots()
		mix(uint64(len(knots)))
		for _, k := range knots {
			mix(uint64(math.Float32bits(k.X)))
			mix(uint64(math.Float32bits(k.Y)))
		}
	}
	mixCurve(rec.CurveMaster)
	mixCurve(rec.CurveR)
	mixCurve(rec.CurveG)
	mixCurve(rec.CurveB)
	for _, band := range rec.HSL {
		mix(math.Float64bits(band.Hue))
		mix(math.Float64bits(band.Sat))
		mix(math.Float64bits(band.Lum))
	}
	return h
}

func pointsHash(pts [][2]float64) uint64 {
	var h uint64 = 1469598103934665603
	for _, pt := range pts {
		h ^= math.Float64bits(pt[0])
		h *= 1099511628211
		h ^= math.Float64bits(pt[1])
		h *= 1099511628211
	}
	return h
}

func erasePathsHash(eps []editor.EraserStroke) uint64 {
	if len(eps) == 0 {
		return 0
	}
	var h uint64 = 1469598103934665603
	for _, ep := range eps {
		h ^= math.Float64bits(ep.Radius)
		h *= 1099511628211
		h ^= pointsHash(ep.Points)
		h *= 1099511628211
	}
	return h
}

func (a *AppUI) ensureGradedMosaicThumb(
	c *myui.Context,
	path string,
	thumb *image.NRGBA,
	rec editor.Recipe,
	rot90 int,
	fullAspect float64,
	visCrop editor.CropRect,
	targetMaxSide int,
	interactiveDrag bool,
) *image.NRGBA {
	tb := thumb.Bounds()
	tw, th := tb.Dx(), tb.Dy()
	if targetMaxSide <= 0 {
		targetMaxSide = mosaicFullMaxSide
	}
	hasGrade := rec.HasColorEdits()
	gHash := uint64(0)
	if hasGrade {
		gHash = recipeGradeHash(rec)
	}
	hasVig := math.Abs(rec.Vignette) > 0.05
	visCrop.Clamp()
	keyVigCrop := editor.FullCrop()
	if hasVig {
		keyVigCrop = visCrop
	}
	key := mosaicThumbKey{
		path:      path,
		thumbPtr:  thumb,
		tw:        tw,
		th:        th,
		maxSide:   targetMaxSide,
		rot90:     rot90,
		flipH:     rec.FlipH,
		flipV:     rec.FlipV,
		strDeg:    rec.StraightenDeg,
		perspV:    rec.PerspectiveV,
		perspH:    rec.PerspectiveH,
		hasGrade:  hasGrade,
		gradeHash: gHash,
		vigCrop:   keyVigCrop,
	}
	if a.annotateUI.gradedThumb != nil && a.annotateUI.mosaicThumbKey == key {
		return a.annotateUI.gradedThumb
	}

	// During active 120Hz slider/dial/curve drags, throttle CPU mosaic re-grading & re-filtering to ~30Hz
	// on a fast 160px proxy so the main GPU stage stays silky smooth at 120fps, then immediately
	// restore full 512px quality on pointer release (when interactiveDrag becomes false).
	if interactiveDrag && a.annotateUI.gradedThumb != nil {
		prev := a.annotateUI.mosaicThumbKey
		if prev.path == key.path && prev.thumbPtr == key.thumbPtr &&
			prev.rot90 == key.rot90 && prev.flipH == key.flipH && prev.flipV == key.flipV &&
			!a.annotateUI.mosaicLastBuild.IsZero() {
			if elapsed := time.Since(a.annotateUI.mosaicLastBuild); elapsed < mosaicDragThrottle {
				if c != nil {
					c.After(mosaicDragThrottle - elapsed)
				}
				return a.annotateUI.gradedThumb
			}
		}
	}

	rotSteps := (((rot90 % 360) + 360) % 360) / 90
	ow, oh := tw, th
	if rotSteps == 1 || rotSteps == 3 {
		ow, oh = th, tw
	}
	// Scale working canvas to targetMaxSide (512px crisp resting, 160px fast interactive drag proxy).
	maxSide := max(ow, oh)
	if maxSide > 0 {
		if interactiveDrag {
			if maxSide > targetMaxSide {
				scale := float64(targetMaxSide) / float64(maxSide)
				ow = max(int(math.Round(float64(ow)*scale)), 1)
				oh = max(int(math.Round(float64(oh)*scale)), 1)
			}
		} else if maxSide != targetMaxSide {
			scale := float64(targetMaxSide) / float64(maxSide)
			ow = max(int(math.Round(float64(ow)*scale)), 1)
			oh = max(int(math.Round(float64(oh)*scale)), 1)
		}
	}

	out := image.NewNRGBA(image.Rect(0, 0, ow, oh))
	hasWarp := math.Abs(rec.StraightenDeg) > 0.005 || rec.HasPerspectiveEdits()
	h0, h1, h2, _ := editor.BuildUVHomography(rec.StraightenDeg, rec.PerspectiveV, rec.PerspectiveH, fullAspect)

	var gradeEval editor.GradeEvaluator
	if hasGrade {
		var lutPtr *editor.CurveLUT256
		if rec.HasCurveEdits() {
			built := editor.BuildCurveLUT256(rec)
			lutPtr = &built
		}
		gradeEval = editor.NewGradeEvaluator(rec, lutPtr)
	}
	hasSharpness := hasGrade && rec.Sharpness > 0.05
	hasClarity := hasGrade && math.Abs(rec.Clarity) > 0.05
	hasSpatial := hasSharpness || hasClarity
	cropW := max(visCrop.Width(), 1e-6)
	cropH := max(visCrop.Height(), 1e-6)

	var lumaBuf []float64
	if hasSpatial {
		lumaBuf = make([]float64, ow*oh)
	}

	runMosaicRows := func(fn func(oy0, oy1 int)) {
		workers := min(runtime.GOMAXPROCS(0), max(1, oh/32))
		if workers <= 1 || ow*oh < 32768 {
			fn(0, oh)
			return
		}
		chunk := (oh + workers - 1) / workers
		var wg sync.WaitGroup
		for y0 := 0; y0 < oh; y0 += chunk {
			y1 := min(y0+chunk, oh)
			wg.Add(1)
			go func(yA, yB int) {
				defer wg.Done()
				fn(yA, yB)
			}(y0, y1)
		}
		wg.Wait()
	}

	tPix := thumb.Pix
	tStride := thumb.Stride
	twF := float64(tw)
	thF := float64(th)
	maxX := float64(tw - 1)
	maxY := float64(th - 1)
	twM1 := tw - 1
	thM1 := th - 1

	runMosaicRows(func(oy0, oy1 int) {
		for oy := oy0; oy < oy1; oy++ {
			v := (float64(oy) + 0.5) / float64(oh)
			outV := (v - visCrop.Top) / cropH
			dRow := oy * out.Stride
			lRow := oy * ow
			for ox := 0; ox < ow; ox++ {
				u := (float64(ox) + 0.5) / float64(ow)
				su, sv := u, v
				if hasWarp {
					su, sv = editor.EvalUVHomography(h0, h1, h2, su, sv)
				}
				if rec.FlipH {
					su = 1.0 - su
				}
				if rec.FlipV {
					sv = 1.0 - sv
				}
				var srcU, srcV float64
				switch rotSteps {
				case 1:
					srcU, srcV = sv, 1.0-su
				case 2:
					srcU, srcV = 1.0-su, 1.0-sv
				case 3:
					srcU, srcV = 1.0-sv, su
				default:
					srcU, srcV = su, sv
				}
				fx := srcU*twF - 0.5
				if fx < 0 {
					fx = 0
				} else if fx > maxX {
					fx = maxX
				}
				fy := srcV*thF - 0.5
				if fy < 0 {
					fy = 0
				} else if fy > maxY {
					fy = maxY
				}
				x0 := int(fx)
				y0 := int(fy)
				x1 := min(x0+1, twM1)
				y1 := min(y0+1, thM1)
				tx := fx - float64(x0)
				ty := fy - float64(y0)
				itx := 1.0 - tx
				ity := 1.0 - ty
				w00 := itx * ity
				w10 := tx * ity
				w01 := itx * ty
				w11 := tx * ty
				o00 := y0*tStride + x0*4
				o10 := y0*tStride + x1*4
				o01 := y1*tStride + x0*4
				o11 := y1*tStride + x1*4
				r8 := uint8(float64(tPix[o00+0])*w00 + float64(tPix[o10+0])*w10 + float64(tPix[o01+0])*w01 + float64(tPix[o11+0])*w11 + 0.5)
				g8 := uint8(float64(tPix[o00+1])*w00 + float64(tPix[o10+1])*w10 + float64(tPix[o01+1])*w01 + float64(tPix[o11+1])*w11 + 0.5)
				b8 := uint8(float64(tPix[o00+2])*w00 + float64(tPix[o10+2])*w10 + float64(tPix[o01+2])*w01 + float64(tPix[o11+2])*w11 + 0.5)
				a8 := uint8(float64(tPix[o00+3])*w00 + float64(tPix[o10+3])*w10 + float64(tPix[o01+3])*w01 + float64(tPix[o11+3])*w11 + 0.5)
				if hasSpatial {
					do := dRow + ox*4
					out.Pix[do+0] = r8
					out.Pix[do+1] = g8
					out.Pix[do+2] = b8
					out.Pix[do+3] = a8
					if a8 > 0 {
						lumaBuf[lRow+ox] = (0.2126*float64(r8) + 0.7152*float64(g8) + 0.0722*float64(b8)) / 255.0
					}
					continue
				}
				if hasGrade {
					rf, gf, bf := gradeEval.Eval(float64(r8)/255.0, float64(g8)/255.0, float64(b8)/255.0)
					if hasVig {
						outU := (u - visCrop.Left) / cropW
						rf, gf, bf = editor.ApplyVignetteSRGB(rf, gf, bf, outU, outV, rec.Vignette)
					}
					r8 = uint8(math.Round(clampF64(rf, 0, 1) * 255))
					g8 = uint8(math.Round(clampF64(gf, 0, 1) * 255))
					b8 = uint8(math.Round(clampF64(bf, 0, 1) * 255))
				}
				do := dRow + ox*4
				out.Pix[do+0] = r8
				out.Pix[do+1] = g8
				out.Pix[do+2] = b8
				out.Pix[do+3] = a8
			}
		}
	})

	if hasSpatial {
		rClar := max(int(math.Round(clampF64(float64(min(ow, oh))*0.006, 1.5, 10.0))), 1)
		lumAt := func(x, y int) float64 {
			if x < 0 {
				x = 0
			} else if x >= ow {
				x = ow - 1
			}
			if y < 0 {
				y = 0
			} else if y >= oh {
				y = oh - 1
			}
			return lumaBuf[y*ow+x]
		}
		runMosaicRows(func(oy0, oy1 int) {
			for oy := oy0; oy < oy1; oy++ {
				v := (float64(oy) + 0.5) / float64(oh)
				outV := (v - visCrop.Top) / cropH
				dRow := oy * out.Stride
				for ox := 0; ox < ow; ox++ {
					do := dRow + ox*4
					if out.Pix[do+3] == 0 {
						continue
					}
					rf := float64(out.Pix[do+0]) / 255.0
					gf := float64(out.Pix[do+1]) / 255.0
					bf := float64(out.Pix[do+2]) / 255.0
					var lumCross, lumDiag float64
					if hasSharpness {
						lumCross = 0.25 * (lumAt(ox-1, oy) + lumAt(ox+1, oy) + lumAt(ox, oy-1) + lumAt(ox, oy+1))
					}
					if hasClarity {
						lumDiag = 0.25 * (lumAt(ox-rClar, oy-rClar) + lumAt(ox+rClar, oy-rClar) + lumAt(ox-rClar, oy+rClar) + lumAt(ox+rClar, oy+rClar))
					}
					rf, gf, bf = editor.ApplySpatialDetailSRGB(rf, gf, bf, lumCross, lumDiag, rec.Clarity, rec.Sharpness)
					rf, gf, bf = gradeEval.Eval(rf, gf, bf)
					if hasVig {
						u := (float64(ox) + 0.5) / float64(ow)
						outU := (u - visCrop.Left) / cropW
						rf, gf, bf = editor.ApplyVignetteSRGB(rf, gf, bf, outU, outV, rec.Vignette)
					}
					out.Pix[do+0] = uint8(math.Round(clampF64(rf, 0, 1) * 255))
					out.Pix[do+1] = uint8(math.Round(clampF64(gf, 0, 1) * 255))
					out.Pix[do+2] = uint8(math.Round(clampF64(bf, 0, 1) * 255))
				}
			}
		})
	}

	a.annotateUI.mosaicThumbKey = key
	a.annotateUI.mosaicThumbGen++
	a.annotateUI.mosaicLastBuild = time.Now()
	a.annotateUI.gradedThumb = out
	return out
}

func (a *AppUI) getCachedMosaicPatch(slot int, ann editor.Annotation, isDraft bool, gradedThumb *image.NRGBA) *cachedMosaicPatch {
	if gradedThumb == nil || ann.Kind != editor.AnnotateMosaic {
		return nil
	}
	var entry *cachedMosaicPatch
	if isDraft {
		entry = &a.annotateUI.draftPatch
	} else {
		for len(a.annotateUI.mosaicPatches) <= slot {
			a.annotateUI.mosaicPatches = append(a.annotateUI.mosaicPatches, cachedMosaicPatch{})
		}
		entry = &a.annotateUI.mosaicPatches[slot]
	}

	bKey := mosaicBaseKey{
		thumbGen: a.annotateUI.mosaicThumbGen,
		shape:    ann.MosaicShape,
		mode:     ann.MosaicMode,
		x0:       ann.X0,
		y0:       ann.Y0,
		x1:       ann.X1,
		y1:       ann.Y1,
		width:    ann.Width,
		ptsLen:   len(ann.Points),
		ptsHash:  pointsHash(ann.Points),
	}
	eHash := erasePathsHash(ann.ErasePaths)
	if entry.bmp != nil && entry.baseKey == bKey && entry.eraseHash == eHash && !entry.bounds.Empty() {
		return entry
	}

	if entry.baseImg == nil || entry.baseKey != bKey || entry.bounds.Empty() {
		baseImg, bounds := editor.RenderMosaicBase(gradedThumb, editor.FullCrop(), ann)
		entry.baseKey = bKey
		entry.baseImg = baseImg
		entry.bounds = bounds
		entry.tw = gradedThumb.Bounds().Dx()
		entry.th = gradedThumb.Bounds().Dy()
	}
	if entry.baseImg == nil || entry.bounds.Empty() {
		entry.eraseHash = eHash
		return nil
	}

	patch := editor.ApplyMosaicErasePaths(entry.baseImg, gradedThumb.Bounds(), entry.bounds, editor.FullCrop(), ann.ErasePaths)
	pb := patch.Bounds()
	if entry.bmp == nil {
		entry.bmp = myui.NewBitmap(patch)
	} else if bw, bh := entry.bmp.Size(); bw != pb.Dx() || bh != pb.Dy() {
		a.deferDisposeBitmaps(entry.bmp)
		entry.bmp = myui.NewBitmap(patch)
	} else {
		entry.bmp.Update(patch)
	}
	entry.eraseHash = eHash
	return entry
}

func paintAnnotationLive(
	p *myui.Painter,
	box myui.Rect,
	visCrop editor.CropRect,
	ann editor.Annotation,
	mosaicPatch *cachedMosaicPatch,
	selected bool,
	isDraft bool,
	exactTextRect myui.Rect,
) {
	cw := visCrop.Width()
	ch := visCrop.Height()
	toScr := func(nx, ny float64) (float32, float32) {
		tx := (nx - visCrop.Left) / cw
		ty := (ny - visCrop.Top) / ch
		return box.X + float32(tx)*box.W, box.Y + float32(ty)*box.H
	}
	base := float32(math.Min(float64(box.W)/cw, float64(box.H)/ch))

	if ann.Kind == editor.AnnotateMosaic {
		x0, y0 := toScr(math.Min(ann.X0, ann.X1), math.Min(ann.Y0, ann.Y1))
		x1, y1 := toScr(math.Max(ann.X0, ann.X1), math.Max(ann.Y0, ann.Y1))
		rect := myui.Rect{X: x0, Y: y0, W: max(x1-x0, 1), H: max(y1-y0, 1)}

		if mosaicPatch != nil && mosaicPatch.bmp != nil && !mosaicPatch.bounds.Empty() && mosaicPatch.tw > 0 && mosaicPatch.th > 0 {
			nL := float64(mosaicPatch.bounds.Min.X) / float64(mosaicPatch.tw)
			nT := float64(mosaicPatch.bounds.Min.Y) / float64(mosaicPatch.th)
			nR := float64(mosaicPatch.bounds.Max.X) / float64(mosaicPatch.tw)
			nB := float64(mosaicPatch.bounds.Max.Y) / float64(mosaicPatch.th)
			px0, py0 := toScr(nL, nT)
			px1, py1 := toScr(nR, nB)
			dstRect := myui.Rect{X: px0, Y: py0, W: max(px1-px0, 1), H: max(py1-py0, 1)}
			bw, bh := mosaicPatch.bmp.Size()
			p.ImageRegion(mosaicPatch.bmp, myui.Rect{X: 0, Y: 0, W: float32(bw), H: float32(bh)}, dstRect, myui.ImageOptions{})
		} else {
			p.Fill(rect, myui.RGBA(24, 28, 36, 0.78), 4)
		}

		switch ann.MosaicShape {
		case editor.MosaicShapeEllipse:
			if selected || isDraft {
				var ep myui.Path
				cx, cy := rect.X+rect.W*0.5, rect.Y+rect.H*0.5
				rx, ry := rect.W*0.5, rect.H*0.5
				const segs = 40
				for i := 0; i <= segs; i++ {
					th := float64(i) * (2.0 * math.Pi / segs)
					ex := cx + rx*float32(math.Cos(th))
					ey := cy + ry*float32(math.Sin(th))
					if i == 0 {
						ep.MoveTo(ex, ey)
					} else {
						ep.LineTo(ex, ey)
					}
				}
				ep.Close()
				col := myui.RGBA(255, 255, 255, 0.36)
				w := float32(1.0)
				if selected {
					col = ColorAccentCyan
					w = 1.6
				}
				p.StrokePath(&ep, w, col)
			}
		case editor.MosaicShapeBrush:
			// Selection bounding box below shows outline when selected
		default: // MosaicShapeRect
			if selected {
				p.Stroke(rect, ColorAccentCyan, 4, 1.6)
			} else {
				p.Stroke(rect, myui.RGBA(255, 255, 255, 0.24), 4, 1)
			}
		}
	} else if ann.Kind != editor.AnnotateSpotlight {
		editor.PaintVectorAnnotation(p, box, visCrop, ann)
	}

	if !selected {
		return
	}

	drawHandleDot := func(hx, hy float32) {
		p.Fill(myui.Rect{X: hx - 4.5, Y: hy - 4.5, W: 9, H: 9}, ColorTextPrimary, 4.5)
		p.Stroke(myui.Rect{X: hx - 4.5, Y: hy - 4.5, W: 9, H: 9}, ColorAccentCyan, 4.5, 1.5)
	}

	switch ann.Kind {
	case editor.AnnotateArrow, editor.AnnotateLine:
		ax0, ay0 := toScr(ann.X0, ann.Y0)
		ax1, ay1 := toScr(ann.X1, ann.Y1)
		drawHandleDot(ax0, ay0)
		drawHandleDot(ax1, ay1)
	case editor.AnnotateStep:
		cx, cy := toScr(ann.X0, ann.Y0)
		r := max(float32(ann.Width)*base*2.6, 4.0) + 4
		p.Stroke(myui.Rect{X: cx - r, Y: cy - r, W: r * 2, H: r * 2}, ColorAccentCyan, r, 1.4)
	case editor.AnnotateText:
		if exactTextRect.W > 0 && exactTextRect.H > 0 {
			pad := float32(4)
			selRect := myui.Rect{
				X: exactTextRect.X - pad,
				Y: exactTextRect.Y - pad,
				W: exactTextRect.W + pad*2,
				H: exactTextRect.H + pad*2,
			}
			p.Stroke(selRect, ColorAccentCyan, 2, 1.2)
			drawHandleDot(selRect.X+selRect.W, selRect.Y+selRect.H)
		}
	case editor.AnnotateRect, editor.AnnotateEllipse, editor.AnnotateSpotlight:
		sx0, sy0 := toScr(math.Min(ann.X0, ann.X1), math.Min(ann.Y0, ann.Y1))
		sx1, sy1 := toScr(math.Max(ann.X0, ann.X1), math.Max(ann.Y0, ann.Y1))
		selRect := myui.Rect{X: sx0, Y: sy0, W: max(sx1-sx0, 2), H: max(sy1-sy0, 2)}
		p.Stroke(selRect, ColorAccentCyan, 2, 1.2)
		drawHandleDot(selRect.X, selRect.Y)
		drawHandleDot(selRect.X+selRect.W, selRect.Y)
		drawHandleDot(selRect.X, selRect.Y+selRect.H)
		drawHandleDot(selRect.X+selRect.W, selRect.Y+selRect.H)
	default:
		if ann.Kind == editor.AnnotateMosaic && ann.MosaicShape != editor.MosaicShapeBrush {
			sx0, sy0 := toScr(math.Min(ann.X0, ann.X1), math.Min(ann.Y0, ann.Y1))
			sx1, sy1 := toScr(math.Max(ann.X0, ann.X1), math.Max(ann.Y0, ann.Y1))
			selRect := myui.Rect{X: sx0, Y: sy0, W: max(sx1-sx0, 2), H: max(sy1-sy0, 2)}
			p.Stroke(selRect, ColorAccentCyan, 2, 1.2)
			drawHandleDot(selRect.X, selRect.Y)
			drawHandleDot(selRect.X+selRect.W, selRect.Y)
			drawHandleDot(selRect.X, selRect.Y+selRect.H)
			drawHandleDot(selRect.X+selRect.W, selRect.Y+selRect.H)
		} else {
			bMinX, bMinY, bMaxX, bMaxY := ann.BoundsNorm()
			sx0, sy0 := toScr(bMinX, bMinY)
			sx1, sy1 := toScr(bMaxX, bMaxY)
			pad := float32(5)
			selRect := myui.Rect{X: sx0 - pad, Y: sy0 - pad, W: max(sx1-sx0, 4) + pad*2, H: max(sy1-sy0, 4) + pad*2}
			p.Stroke(selRect, ColorAccentCyan, 4, 1.2)
		}
	}
}

func segDist(px, py, x0, y0, x1, y1 float32) float32 {
	dx, dy := x1-x0, y1-y0
	l2 := dx*dx + dy*dy
	if l2 < 1e-4 {
		return dist2D(px, py, x0, y0)
	}
	t := clamp01F32(((px-x0)*dx + (py-y0)*dy) / l2)
	return dist2D(px, py, x0+t*dx, y0+t*dy)
}

func clampF64(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clamp32F(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampIntUI(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
