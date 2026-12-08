package ui

import (
	"image/color"
	"path/filepath"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/editor"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

// drawStroke drags the pointer through normalized image points inside dst.
func drawStroke(tt *myui.Tester, dst myui.Rect, pts ...[2]float32) {
	at := func(p [2]float32) (float32, float32) { return dst.X + dst.W*p[0], dst.Y + dst.H*p[1] }
	x, y := at(pts[0])
	tt.Press(x, y)
	for i := 1; i < len(pts); i++ {
		x0, y0 := at(pts[i-1])
		x1, y1 := at(pts[i])
		for k := 1; k <= 8; k++ {
			f := float32(k) / 8
			tt.Move(x0+(x1-x0)*f, y0+(y1-y0)*f)
		}
	}
	x, y = at(pts[len(pts)-1])
	tt.Release(x, y)
	tt.Frame()
}

func TestBrushToolsPaintContinuouslyIntoInkLayers(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "ink.png")
	writeTestPNG(t, img, 800, 600, color.RGBA{R: 90, G: 120, B: 160, A: 255})

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	uiApp := NewAppUI(st)
	if err := st.OpenPath(img); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()
	st.EnterAnnotate()
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	uiApp.annotateUI.Tool = editor.AnnotatePen
	uiApp.annotateUI.SelectedIdx = -1
	tt.Frame()
	dst := st.Viewport.DisplayRect(st.StageW, st.StageH, 800, 600, st.ActiveInsets())
	items := func() []editor.Annotation { return uiApp.Annotations.Items }

	// 1. First stroke -> one ink layer, NOT auto-selected.
	drawStroke(tt, dst, [2]float32{0.2, 0.5}, [2]float32{0.8, 0.5})
	if len(items()) != 1 || items()[0].Kind != editor.AnnotatePen || items()[0].InkStrokeCount() != 1 {
		t.Fatalf("expected 1 Pen ink layer with 1 stroke, got %+v", items())
	}
	if uiApp.annotateUI.SelectedIdx != -1 {
		t.Fatalf("brush strokes must not be auto-selected, SelectedIdx=%d", uiApp.annotateUI.SelectedIdx)
	}
	first := append([][2]float64(nil), items()[0].Strokes[0]...)

	// 2. Second stroke STARTING ON the first one paints (never grabs/moves it) and merges.
	drawStroke(tt, dst, [2]float32{0.5, 0.5}, [2]float32{0.5, 0.85})
	if len(items()) != 1 || items()[0].InkStrokeCount() != 2 {
		t.Fatalf("expected the 2nd stroke to merge into the same ink layer, got %d items / %d strokes", len(items()), items()[0].InkStrokeCount())
	}
	for i, p := range items()[0].Strokes[0] {
		if p != first[i] {
			t.Fatalf("drawing over an existing stroke moved it: %v -> %v", first[i], p)
		}
	}
	if uiApp.annotateUI.SelectedIdx != -1 || uiApp.annotateUI.moving {
		t.Fatalf("pen press on an existing stroke must not select/move it")
	}

	// 3. A click leaves a dot in the same layer; Undo peels exactly one stroke off.
	cx, cy := dst.X+dst.W*0.3, dst.Y+dst.H*0.3
	tt.Press(cx, cy)
	tt.Release(cx, cy)
	tt.Frame()
	if items()[0].InkStrokeCount() != 3 {
		t.Fatalf("expected a click to add a dot stroke, got %d strokes", items()[0].InkStrokeCount())
	}
	if !uiApp.performUndo(nil) {
		t.Fatalf("undo failed")
	}
	tt.Frame()
	if len(items()) != 1 || items()[0].InkStrokeCount() != 2 {
		t.Fatalf("expected Undo to remove only the dot, got %d items / %d strokes", len(items()), items()[0].InkStrokeCount())
	}

	// 4. Changing the ink color starts a new ink layer.
	uiApp.annotateUI.UseCustomColor = true
	uiApp.annotateUI.CustomColor = color.NRGBA{R: 30, G: 220, B: 120, A: 255}
	drawStroke(tt, dst, [2]float32{0.2, 0.2}, [2]float32{0.6, 0.3})
	if len(items()) != 2 || items()[1].InkStrokeCount() != 1 {
		t.Fatalf("expected a new ink layer after a color change, got %d items", len(items()))
	}

	// 5. "New Layer" forces a fresh layer for the very next stroke only.
	tr := uiApp.tr()
	if err := tt.Click(tr.AnnNewInkLayer); err != nil {
		t.Fatalf("click New Layer: %v", err)
	}
	tt.Frame()
	drawStroke(tt, dst, [2]float32{0.3, 0.7}, [2]float32{0.7, 0.75})
	drawStroke(tt, dst, [2]float32{0.3, 0.8}, [2]float32{0.7, 0.85})
	if len(items()) != 3 || items()[2].InkStrokeCount() != 2 {
		t.Fatalf("expected New Layer to start layer #3 holding the next 2 strokes, got %d items", len(items()))
	}
	if !tt.HasText("#3 · 2 笔") {
		t.Fatalf("layer list should label the ink layer with its stroke count; texts=%v", tt.Texts())
	}

	// 6. Another annotation on top breaks the run; the Highlighter keeps its own layers.
	uiApp.annotateUI.Tool = editor.AnnotateHighlighter
	drawStroke(tt, dst, [2]float32{0.1, 0.1}, [2]float32{0.4, 0.1})
	drawStroke(tt, dst, [2]float32{0.1, 0.15}, [2]float32{0.4, 0.15})
	if len(items()) != 4 || items()[3].Kind != editor.AnnotateHighlighter || items()[3].InkStrokeCount() != 2 {
		t.Fatalf("expected one Highlighter layer with 2 strokes on top, got %d items", len(items()))
	}

	// 7. The Select tool still grabs & moves a whole ink layer.
	uiApp.annotateUI.Tool = editor.AnnotateSelect
	tt.Frame()
	before := items()[3].Strokes[0][0]
	drawStroke(tt, dst, [2]float32{0.25, 0.1}, [2]float32{0.25, 0.4})
	if uiApp.annotateUI.SelectedIdx != 3 || items()[3].Strokes[0][0][1] <= before[1]+0.1 {
		t.Fatalf("Select tool should move the whole Highlighter layer; sel=%d before=%v after=%v", uiApp.annotateUI.SelectedIdx, before, items()[3].Strokes[0][0])
	}
}

func TestTouchpadFilmstripAccumulatesAndFitScrollNeverZooms(t *testing.T) {
	dir := t.TempDir()
	for i, c := range []color.RGBA{{R: 200, A: 255}, {G: 200, A: 255}, {B: 200, A: 255}, {R: 200, G: 200, A: 255}} {
		writeTestPNG(t, filepath.Join(dir, string(rune('a'+i))+".png"), 640, 480, c)
	}
	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.Settings.ShowFilmstrip = true
	uiApp := NewAppUI(st)
	if err := st.OpenPath(filepath.Join(dir, "a.png")); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if st.Playlist.Len() != 4 || st.Playlist.Index() != 0 {
		t.Fatalf("expected a 4-image playlist at index 0, got len=%d idx=%d", st.Playlist.Len(), st.Playlist.Index())
	}

	// 1. Touchpad two-finger scroll over the image in Fit: never zooms, never flips images.
	tt.Scroll(st.StageW*0.5, st.StageH*0.45, 0, -40)
	tt.Scroll(st.StageW*0.5, st.StageH*0.45, 0, 40)
	tt.Frame()
	if !st.Viewport.FitMode || st.Playlist.Index() != 0 {
		t.Fatalf("touchpad scroll in Fit must not zoom or navigate; fit=%v idx=%d", st.Viewport.FitMode, st.Playlist.Index())
	}

	// 2. A touchpad swipe over the filmstrip: 10 tiny events (80 DIPs) advance exactly ONE image.
	r, ok := tt.Find("Thumb 1")
	if !ok {
		t.Fatalf("filmstrip not found; texts=%v", tt.Texts())
	}
	for i := 0; i < 10; i++ {
		tt.Scroll(r.X+r.W/2, r.Y+r.H/2, 0, 8)
	}
	tt.Frame()
	if st.Playlist.Index() != 1 {
		t.Fatalf("expected 80 DIPs of touchpad travel to advance exactly 1 image, got index %d", st.Playlist.Index())
	}
}

func TestScrollAccumAndStickyPrecise(t *testing.T) {
	t0 := time.Unix(1000, 0)
	ev := func(dt time.Duration, dy float32, precise bool) myui.InputEvent {
		return myui.InputEvent{Kind: myui.InputScroll, DY: dy, Precise: precise, Time: t0.Add(dt)}
	}

	var s scrollAccum
	// Mouse wheel: exactly one step per notch, whatever its size.
	if s.Steps(ev(0, 99, false), 99, 60) != 1 || s.Steps(ev(0, -99, false), -99, 60) != -1 {
		t.Fatalf("a wheel notch must be exactly one step")
	}
	// Touchpad: accumulates; 7×10 DIPs = 1 step with 10 left over.
	total := 0
	for i := 0; i < 7; i++ {
		total += s.Steps(ev(time.Duration(i)*10*time.Millisecond, 10, true), 10, 60)
	}
	if total != 1 {
		t.Fatalf("expected 70 DIPs to yield 1 step, got %d", total)
	}
	// A pause resets the leftover.
	if got := s.Steps(ev(2*time.Second, 55, true), 55, 60); got != 0 {
		t.Fatalf("expected idle reset to drop the leftover, got %d", got)
	}
	// Reversing direction drops the opposite leftover.
	if got := s.Steps(ev(2*time.Second+10*time.Millisecond, -30, true), -30, 60); got != 0 {
		t.Fatalf("expected reversal to restart accumulation, got %d", got)
	}

	// Sticky precise: a whole-notch event right after touchpad events joins the gesture.
	a := &AppUI{}
	a.normalizeScroll(ev(0, 4, true))
	if !a.normalizeScroll(ev(100*time.Millisecond, 120, false)).Precise {
		t.Fatalf("whole-notch event inside a touchpad gesture should be treated as touchpad")
	}
	if a.normalizeScroll(ev(2*time.Second, 120, false)).Precise {
		t.Fatalf("a wheel notch long after the gesture is a real mouse wheel")
	}
}
