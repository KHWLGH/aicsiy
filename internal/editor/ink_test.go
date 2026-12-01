package editor

import (
	"image"
	"image/color"
	"math"
	"testing"
)

func inkDraft(kind AnnotateKind, c color.NRGBA, w float64, pts ...[2]float64) Annotation {
	return Annotation{Kind: kind, Color: c, Width: w, Points: pts}
}

func TestInkLayerMergeUndoCloneAndGeometry(t *testing.T) {
	red := color.NRGBA{R: 240, G: 60, B: 60, A: 255}
	var s AnnotationStack

	s.Push(NewInkLayer(inkDraft(AnnotatePen, red, 0.006, [2]float64{0.1, 0.1}, [2]float64{0.3, 0.2})))
	if len(s.Items) != 1 || s.Items[0].InkStrokeCount() != 1 || len(s.Items[0].Points) != 0 {
		t.Fatalf("NewInkLayer should hold exactly 1 stroke in Strokes, got %+v", s.Items)
	}

	second := inkDraft(AnnotatePen, red, 0.006, [2]float64{0.6, 0.7}, [2]float64{0.8, 0.9})
	if !s.Items[0].CanMergeInk(second) {
		t.Fatalf("same tool + same style should merge into the ink layer")
	}
	if !s.AppendInkStroke(0, second.Points) {
		t.Fatalf("AppendInkStroke failed")
	}
	if got := s.Items[0].InkStrokeCount(); got != 2 {
		t.Fatalf("expected 2 strokes after merge, got %d", got)
	}
	if s.Items[0].X1 != 0.8 || s.Items[0].Y1 != 0.9 {
		t.Fatalf("expected X1/Y1 to track the last stroke end, got %v,%v", s.Items[0].X1, s.Items[0].Y1)
	}

	// Bounds span every stroke; MoveBy shifts every stroke.
	minX, minY, maxX, maxY := s.Items[0].BoundsNorm()
	if minX != 0.1 || minY != 0.1 || maxX != 0.8 || maxY != 0.9 {
		t.Fatalf("BoundsNorm should cover all strokes, got %v %v %v %v", minX, minY, maxX, maxY)
	}

	// Deep clone: mutating the clone never touches the live stack.
	cl := s.Clone()
	cl.Items[0].Strokes[1][0][0] = 0.99
	if s.Items[0].Strokes[1][0][0] != 0.6 {
		t.Fatalf("Clone must deep-copy Strokes")
	}
	if !AnnotationsEqual(s.Items, s.Clone().Items) || AnnotationsEqual(s.Items, cl.Items) {
		t.Fatalf("AnnotationsEqual must compare Strokes")
	}

	it := s.Items[0]
	it.Strokes = cloneStrokes(it.Strokes)
	it.MoveBy(0.05, 0.05)
	near := func(p [2]float64, x, y float64) bool { return math.Abs(p[0]-x) < 1e-9 && math.Abs(p[1]-y) < 1e-9 }
	if !near(it.Strokes[0][0], 0.15, 0.15) || !near(it.Strokes[1][1], 0.85, 0.95) {
		t.Fatalf("MoveBy must shift every stroke, got %+v", it.Strokes)
	}

	// Undo peels exactly one stroke off.
	if !s.Undo() || s.Items[0].InkStrokeCount() != 1 {
		t.Fatalf("expected Undo to remove only the last stroke, got %d strokes", s.Items[0].InkStrokeCount())
	}
	if !s.Redo() || s.Items[0].InkStrokeCount() != 2 {
		t.Fatalf("expected Redo to restore the stroke")
	}

	// Style or tool changes never merge.
	blue := color.NRGBA{R: 40, G: 80, B: 250, A: 255}
	cases := []Annotation{
		inkDraft(AnnotatePen, blue, 0.006, [2]float64{0.5, 0.5}),
		inkDraft(AnnotatePen, red, 0.009, [2]float64{0.5, 0.5}),
		inkDraft(AnnotateHighlighter, red, 0.006, [2]float64{0.5, 0.5}),
		{Kind: AnnotatePen, Color: red, Width: 0.006, Opacity: 0.5, Points: [][2]float64{{0.5, 0.5}}},
	}
	for i, c := range cases {
		if s.Items[0].CanMergeInk(c) {
			t.Fatalf("case %d: different tool/style must not merge", i)
		}
	}
	if (&Annotation{Kind: AnnotateArrow}).CanMergeInk(second) {
		t.Fatalf("non-ink items never accept ink strokes")
	}
}

func TestInkPartialEraseKeepsOneLayer(t *testing.T) {
	var s AnnotationStack
	layer := NewInkLayer(inkDraft(AnnotateHighlighter, color.NRGBA{R: 250, G: 220, B: 40, A: 255}, 0.006,
		[2]float64{0.1, 0.3}, [2]float64{0.5, 0.3}, [2]float64{0.9, 0.3}))
	s.Push(layer)
	s.AppendInkStroke(0, [][2]float64{{0.1, 0.7}, {0.9, 0.7}})

	recorded := 0
	// Vertical cut through both strokes at x=0.5
	if !s.ErasePartialAtSegment(0.5, 0.1, 0.5, 0.9, 0.02, 1, 1, true, func() { recorded++ }) {
		t.Fatalf("expected the eraser to hit the ink layer")
	}
	if recorded != 1 || len(s.Items) != 1 || s.Items[0].InkStrokeCount() != 4 {
		t.Fatalf("expected 1 layer with 4 stroke pieces (recorded=%d), got items=%d strokes=%d",
			recorded, len(s.Items), s.Items[0].InkStrokeCount())
	}

	// Erasing everything removes the layer.
	s.ErasePartialAtSegment(0.0, 0.3, 1.0, 0.3, 0.05, 1, 1, true, nil)
	s.ErasePartialAtSegment(0.0, 0.7, 1.0, 0.7, 0.05, 1, 1, true, nil)
	if len(s.Items) != 0 {
		t.Fatalf("expected a fully erased ink layer to disappear, got %d items", len(s.Items))
	}
}

// A real highlighter (and a Photoshop layer with layer opacity) never darkens where its own strokes
// cross: the whole ink layer is one path, covered by one mask, tinted once.
func TestHighlighterLayerOverlapDoesNotDarken(t *testing.T) {
	const W, H = 200, 200
	newWhite := func() *image.NRGBA {
		dst := image.NewNRGBA(image.Rect(0, 0, W, H))
		for i := range dst.Pix {
			dst.Pix[i] = 255
		}
		return dst
	}
	blue := color.NRGBA{R: 20, G: 60, B: 240, A: 255}
	h := inkDraft(AnnotateHighlighter, blue, 0.01, [2]float64{0.1, 0.5}, [2]float64{0.9, 0.5})
	v := inkDraft(AnnotateHighlighter, blue, 0.01, [2]float64{0.5, 0.1}, [2]float64{0.5, 0.9})

	var s AnnotationStack
	s.Push(NewInkLayer(h))
	s.AppendInkStroke(0, v.Points)
	merged := newWhite()
	RasterizeAnnotations(merged, FullCrop(), s.Items)

	single := merged.NRGBAAt(30, 100) // horizontal stroke only
	cross := merged.NRGBAAt(100, 100) // both strokes
	if single.R > 200 {
		t.Fatalf("expected the highlighter to tint the stroke, got %+v", single)
	}
	if d := int(single.R) - int(cross.R); d > 3 || d < -3 {
		t.Fatalf("highlighter layer darkened at its own crossing: single=%+v cross=%+v", single, cross)
	}

	// Contrast: two separate layers DO stack (proves the test can see darkening).
	separate := newWhite()
	RasterizeAnnotations(separate, FullCrop(), []Annotation{NewInkLayer(h), NewInkLayer(v)})
	if c2 := separate.NRGBAAt(100, 100); int(single.R)-int(c2.R) < 10 {
		t.Fatalf("expected two separate highlighter layers to stack darker, single=%+v separate-cross=%+v", single, c2)
	}
}
