package ui

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

func BenchmarkBatchRenamePreview1000(b *testing.B) {
	dir := b.TempDir()
	paths := make([]string, 1000)
	imageBytes := makePNGBytes(8, 8, color.RGBA{A: 255})
	for i := range paths {
		paths[i] = filepath.Join(dir, fmt.Sprintf("in_%04d.png", i))
		if err := os.WriteFile(paths[i], imageBytes, 0600); err != nil {
			b.Fatal(err)
		}
	}
	st := app.NewState(&fakeHost{})
	view := NewAppUI(st)
	defer view.ReleaseResources()
	defer st.CloseImage()
	if err := st.OpenPath(paths[0]); err != nil {
		b.Fatal(err)
	}
	waitReady(b, st)
	view.openBatchRename(paths)
	view.w2b().batch.renamePattern = "export_"
	tester := myui.NewTester(view.View, 1280, 800)
	tester.Frame()
	deadline := time.Now().Add(10 * time.Second)
	for len(view.previewRename()) != len(paths) {
		if time.Now().After(deadline) {
			b.Fatal("preview did not finish")
		}
		time.Sleep(time.Millisecond)
	}
	tester.Frame()
	for b.Loop() {
		tester.Frame()
	}
}

func BenchmarkWorkspaceFrame(b *testing.B) {
	dir := b.TempDir()
	path := filepath.Join(dir, "photo.png")
	if err := os.WriteFile(path, makePNGBytes(640, 480, color.RGBA{30, 100, 200, 255}), 0600); err != nil {
		b.Fatal(err)
	}
	for _, scene := range []string{"viewer", "inspector", "adjust", "crop", "annotate", "gallery", "settings"} {
		b.Run(scene, func(b *testing.B) {
			st := app.NewState(&fakeHost{})
			view := NewAppUI(st)
			defer st.Cache.Clear()
			if err := st.OpenPath(path); err != nil {
				b.Fatal(err)
			}
			waitReady(b, st)
			st.Settings.AutoHideChrome = false
			st.SidebarOpen = scene == "inspector"
			switch scene {
			case "adjust":
				st.SetEditTab(app.EditTabAdjust)
			case "crop":
				st.SetEditTab(app.EditTabCrop)
			case "annotate":
				st.SetEditTab(app.EditTabAnnotate)
			case "gallery":
				st.GalleryOpen = true
			case "settings":
				st.SettingsOpen = true
			}
			tester := myui.NewTester(view.View, 1280, 800)
			tester.Frame()
			for b.Loop() {
				tester.Frame()
			}
		})
	}
}

func TestStartupAndFrameMicroTimings(t *testing.T) {
	t0 := time.Now()
	ensureAcrylicShader()
	dAcrylic := time.Since(t0)

	t1 := time.Now()
	editor.PrecompileShaders()
	dGrade := time.Since(t1)

	t3 := time.Now()
	ensureAlphaGridShader()
	dGrid := time.Since(t3)

	// Measure 64 SVG icon parses
	t5 := time.Now()
	for range 64 {
		_ = strokeIcon(`<rect x="3.5" y="3.5" width="9" height="9" rx="1.5"/>`)
	}
	dIcons := time.Since(t5)

	// Synthetic 128x96 thumbnail for Aura / Palette / Histogram
	thumb := image.NewNRGBA(image.Rect(0, 0, 128, 96))
	for y := 0; y < 96; y++ {
		for x := 0; x < 128; x++ {
			thumb.SetNRGBA(x, y, color.NRGBA{
				R: uint8((x * 2) & 255),
				G: uint8((y*2 + 40) & 255),
				B: uint8(((x + y) * 3) & 255),
				A: 255,
			})
		}
	}

	t7 := time.Now()
	_ = cache.ExtractPalette(thumb, 5)
	dPalette := time.Since(t7)

	t8 := time.Now()
	_ = cache.ComputeHistogram(thumb)
	dHist := time.Since(t8)

	rec := editor.NewRecipe()
	rec.Exposure = 0.45
	rec.Contrast = 18
	rec.Highlights = -25
	rec.Shadows = 30
	rec.Vibrance = 22
	gradeEval := editor.NewGradeEvaluator(rec, nil)
	t9 := time.Now()
	_ = cache.ComputeTransformedHistogram(thumb, func(r, g, b float64) (float64, float64, float64) {
		return gradeEval.Eval(r, g, b)
	})
	dHistGraded := time.Since(t9)

	t.Logf("acrylicShader=%v gradeShader=%v alphaGrid=%v icons64=%v palette=%v hist=%v histGraded=%v",
		dAcrylic, dGrade, dGrid, dIcons, dPalette, dHist, dHistGraded)
}
