package ui

import (
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"

	"aicsiy/internal/app"
	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

func TestWave2BRootIntegrationWiring(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "01_alpha.png")
	p2 := filepath.Join(dir, "02_beta.png")
	writeTestPNG(t, p1, 120, 80, color.RGBA{R: 180, G: 90, B: 60, A: 255})
	writeTestPNG(t, p2, 120, 80, color.RGBA{R: 60, G: 140, B: 200, A: 255})
	triageDest := filepath.Join(t.TempDir(), "sorted")
	if err := os.MkdirAll(triageDest, 0o755); err != nil {
		t.Fatal(err)
	}

	_, st, ui := newWave2BApp(t, p1)
	st.Settings.TriageFolders = []string{triageDest}
	tt := myui.NewTester(ui.View, 1280, 800)
	tt.Frame()

	// 1. Inspect mode ShortcutQuickTriage (M) opens triage modal rendered via root.View,
	//    and Escape cleanly dismisses it via root.go.
	tt.Key(0, myui.KeyM)
	tt.Frame()
	if !ui.triageModalOpen() {
		t.Fatal("expected M in Inspect mode to open quick triage modal")
	}
	if _, ok := tt.Find(ui.tr().TriageTitle); !ok {
		t.Fatal("expected quick triage modal to render inside root.View")
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if ui.triageModalOpen() {
		t.Fatal("expected Escape to dismiss quick triage modal")
	}

	// 2. Quick Triage move + non-edit Ctrl+Z invokes undoLastTriage() via root.go.
	tt.Key(0, myui.KeyM)
	tt.Frame()
	if !ui.handleTriageKey(myui.Key1, 0) {
		t.Fatal("expected slot 1 key to triage current file")
	}
	tt.Frame()
	movedDst := filepath.Join(triageDest, filepath.Base(p1))
	if _, err := os.Stat(movedDst); err != nil {
		t.Fatalf("expected triaged file at %s: %v", movedDst, err)
	}
	tt.Key(myui.Ctrl, myui.KeyZ)
	tt.Frame()
	if _, err := os.Stat(p1); err != nil {
		t.Fatalf("expected non-edit Ctrl+Z to undo last triage back to %s: %v", p1, err)
	}

	// 3. Batch modal renders via root.View and Escape dismisses it.
	if !ui.openBatchRename([]string{p1, p2}) {
		t.Fatal("expected openBatchRename to succeed")
	}
	tt.Frame()
	if !ui.batchModalOpen() {
		t.Fatal("expected batchModalOpen() == true")
	}
	if _, ok := tt.Find(ui.tr().BatchRenameTitle); !ok {
		t.Fatal("expected batch rename modal to render inside root.View")
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if ui.batchModalOpen() {
		t.Fatal("expected Escape to dismiss batch modal")
	}

	// 4. Slideshow with SlideshowPureCanvas enabled restores PureCanvas when dismissed via Escape.
	st.Settings.SlideshowPureCanvas = true
	st.PureCanvas = false
	ui.toggleSlideshow(nil)
	tt.Frame()
	if !st.SlideshowActive || !st.PureCanvas {
		t.Fatalf("expected slideshow to activate PureCanvas, active=%v pure=%v", st.SlideshowActive, st.PureCanvas)
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if st.SlideshowActive || st.PureCanvas {
		t.Fatalf("expected Escape to call stopSlideshow and restore PureCanvas=false, active=%v pure=%v", st.SlideshowActive, st.PureCanvas)
	}

	// 5. Annotate mode: ScopeAnnotate 12-tool shortcuts (including G for Spotlight without opening Gallery!),
	//    selected annotation 1px/5px nudge, and Ctrl+D duplicate routed through root.go.
	st.EnterAnnotate()
	tt.Frame()
	tt.Key(0, myui.KeyG)
	tt.Frame()
	if st.GalleryOpen {
		t.Fatal("pressing G in Annotate mode must select Spotlight, not open Gallery")
	}
	if ui.annotateUI.Tool != editor.AnnotateSpotlight {
		t.Fatalf("expected G in Annotate mode to select AnnotateSpotlight, got %v", ui.annotateUI.Tool)
	}
	tt.Key(0, myui.KeyW)
	tt.Frame()
	if ui.annotateUI.Tool != editor.AnnotateArrow {
		t.Fatalf("expected W in Annotate mode to select AnnotateArrow, got %v", ui.annotateUI.Tool)
	}
	ui.Annotations.Items = append(ui.Annotations.Items, editor.Annotation{Kind: editor.AnnotateRect, X0: 0.2, Y0: 0.2, X1: 0.4, Y1: 0.4})
	ui.annotateUI.SelectedIdx = 0
	origX1 := ui.Annotations.Items[0].X1
	tt.Key(0, myui.KeyRight)
	tt.Frame()
	if ui.Annotations.Items[0].X1 <= origX1 {
		t.Fatalf("expected Right arrow in Annotate mode to nudge selected annotation right: %.6f -> %.6f", origX1, ui.Annotations.Items[0].X1)
	}
	after1 := ui.Annotations.Items[0].X1
	tt.Key(myui.Shift, myui.KeyRight)
	tt.Frame()
	if (ui.Annotations.Items[0].X1 - after1) < (after1-origX1)*4.0 {
		t.Fatalf("expected Shift+Right to nudge 5px vs 1px: d1=%.6f d5=%.6f", after1-origX1, ui.Annotations.Items[0].X1-after1)
	}
	tt.Key(myui.Ctrl, myui.KeyD)
	tt.Frame()
	if len(ui.Annotations.Items) != 2 {
		t.Fatalf("expected Ctrl+D in Annotate mode to duplicate selected annotation, got %d items", len(ui.Annotations.Items))
	}
	st.ExitAnnotate()
	tt.Frame()

	// 6. QuickEdit Spot Heal tool: [ / ] adjusts brush radius, Escape exits Spot Heal before leaving Quick Edit.
	st.EnterQuickEdit(false)
	ui.editExtra().spotHealActive = true
	tt.Frame()
	if !ui.spotHealActive() {
		t.Fatal("expected spotHealActive() == true in QuickEdit")
	}
	r0 := ui.spotHealRadius()
	tt.Key(0, myui.KeyBracketRight)
	tt.Frame()
	r1 := ui.spotHealRadius()
	if r1 <= r0 || math.Abs(r1-r0) < 1e-6 {
		t.Fatalf("expected ] to grow Spot Heal radius: %.4f -> %.4f", r0, r1)
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if ui.spotHealActive() {
		t.Fatal("expected Escape to deactivate Spot Heal")
	}
	if st.Mode != app.ModeQuickEdit {
		t.Fatalf("expected first Escape to keep QuickEdit active after exiting Spot Heal, got mode=%v", st.Mode)
	}
	st.ExitQuickEdit()
	tt.Frame()

	// 7. Command Palette exposes Quick Triage, Export with Options, Date Taken & Shuffle sort,
	//    and executing cmd-export-options opens the unified export options dialog.
	entries := ui.buildPaletteEntries()
	byID := make(map[string]paletteEntry, len(entries))
	for _, e := range entries {
		byID[e.id] = e
	}
	for _, wantID := range []string{"cmd-quick-triage", "cmd-export-options", "cmd-sort-date-taken", "cmd-sort-shuffle"} {
		if _, ok := byID[wantID]; !ok {
			t.Fatalf("expected Command Palette to expose %q", wantID)
		}
	}
	byID["cmd-export-options"].run(nil)
	tt.Frame()
	if ui.savePrompt == savePromptNone || !ui.saveExtra().exportOptionsOnly {
		t.Fatalf("expected cmd-export-options to open export options modal, prompt=%v exportOnly=%v", ui.savePrompt, ui.saveExtra().exportOptionsOnly)
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
}
