package ui

import (
	"fmt"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

func saveShotPNG(t *testing.T, dir, name string, tt *myui.Tester) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatalf("encode %s: %v", name, err)
	}
}

// TestFilmstripHIGConcentricityAndNeutralSelection verifies:
//  1. Strict Apple Concentricity (innerRadius == outerRadius - uniformPadding) for filmstrip, minimap, and bottom dock.
//  2. Cohesive non-overlapping vertical rhythm between the matte filmstrip tray and the sole floating Liquid Glass bottom dock.
//  3. Neutral crisp white active thumbnail selection frame with zero saturated cyan cast next to the photograph.
func TestFilmstripHIGConcentricityAndNeutralSelection(t *testing.T) {
	if filmstripThumbRadius != filmstripOuterRadius-filmstripUniformPadding {
		t.Fatalf("filmstrip breaks concentricity: thumbR=%.1f != outerR(%.1f)-pad(%.1f)",
			filmstripThumbRadius, filmstripOuterRadius, filmstripUniformPadding)
	}
	if minimapInnerRadius != minimapOuterRadius-minimapPadding {
		t.Fatalf("minimap breaks concentricity: innerR=%.1f != outerR(%.1f)-pad(%.1f)",
			minimapInnerRadius, minimapOuterRadius, minimapPadding)
	}
	if bottomDockIconSize/2 != bottomDockRadius-bottomDockPadding {
		t.Fatalf("bottom dock breaks concentricity: btnR=%.1f != pillR(%.1f)-pad(%.1f)",
			bottomDockIconSize/2, bottomDockRadius, bottomDockPadding)
	}
	if bottomDockCompactIcon/2 != bottomDockCompactR-bottomDockCompactPad {
		t.Fatalf("compact bottom dock breaks concentricity: btnR=%.1f != pillR(%.1f)-pad(%.1f)",
			bottomDockCompactIcon/2, bottomDockCompactR, bottomDockCompactPad)
	}

	dir := t.TempDir()
	var paths []string
	// Dark neutral photos so the active selection frame stroke is sampled cleanly without image-highlight confusion.
	for i := 0; i < 5; i++ {
		p := filepath.Join(dir, fmt.Sprintf("%02d_darkroom.png", i+1))
		writeTestPNG(t, p, 600, 400, color.RGBA{R: 28, G: 30, B: 32, A: 255})
		paths = append(paths, p)
	}

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	st.SetBgStyle(app.BgDarkroom)
	st.Settings.ShowFilmstrip = true
	if !st.OpenPaths(paths) {
		t.Fatal("OpenPaths failed")
	}
	st.JumpTo(2) // Middle thumbnail active
	waitReady(t, st)

	uiApp := NewAppUI(st)
	t.Cleanup(uiApp.thumbStore.Clear)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	settle := func() {
		tt.Frame()
		tt.Advance(240 * time.Millisecond)
		tt.Frame()
	}
	settle()

	tr := uiApp.tr()
	find := func(label string) myui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		return r
	}

	t1 := find("Thumb 1")
	t2 := find("Thumb 2")
	t3 := find("Thumb 3") // active
	t4 := find("Thumb 4")
	prevBtn := find(uiApp.tipSC(tr.PrevImageTip, app.ShortcutPrevImage))

	// Uniform concentric height across active & inactive thumbnails; active thumbnail widens with neighbor breathing gap.
	if math.Abs(float64(t3.H-filmstripThumbH)) > 0.5 || math.Abs(float64(t2.H-filmstripThumbH)) > 0.5 {
		t.Fatalf("expected uniform thumb height %.1f, got active=%.1f inactive=%.1f", filmstripThumbH, t3.H, t2.H)
	}
	if t3.W <= t2.W {
		t.Fatalf("expected active thumb wider than inactive: active=%.1f inactive=%.1f", t3.W, t2.W)
	}
	wantActiveGap := filmstripThumbGap + filmstripActiveExtraGap
	if got := t3.X - (t2.X + t2.W); math.Abs(float64(got-wantActiveGap)) > 0.5 {
		t.Fatalf("expected active thumb left breathing gap %.1f, got %.1f", wantActiveGap, got)
	}
	if got := t4.X - (t3.X + t3.W); math.Abs(float64(got-wantActiveGap)) > 0.5 {
		t.Fatalf("expected active thumb right breathing gap %.1f, got %.1f", wantActiveGap, got)
	}
	if got := t2.X - (t1.X + t1.W); math.Abs(float64(got-filmstripThumbGap)) > 0.5 {
		t.Fatalf("expected inactive thumb gap %.1f, got %.1f", filmstripThumbGap, got)
	}

	// Vertical separation between filmstrip tray bottom and bottom-nav-pill top should be a calm 12px.
	stripBottom := t3.Y + t3.H + filmstripUniformPadding
	dockTop := prevBtn.Y - bottomDockPadding
	vertGap := dockTop - stripBottom
	if vertGap < 10 || vertGap > 16 {
		t.Fatalf("expected calm 10..16px vertical separation between filmstrip and bottom dock, got %.1f (stripBottom=%.1f dockTop=%.1f)",
			vertGap, stripBottom, dockTop)
	}

	// Sample the active thumbnail's top border pixel at horizontal midpoint: must be crisp neutral white, zero cyan!
	img := tt.Image()
	frameX := int(math.Round(float64(t3.X + t3.W*0.5)))
	frameY := int(math.Round(float64(t3.Y + 1.0)))
	px := pixelNRGBA(img, frameX, frameY)
	if px.R < 180 || px.G < 180 || px.B < 180 {
		t.Fatalf("expected crisp bright white active thumbnail frame at (%d,%d), got RGBA=%v", frameX, frameY, px)
	}
	if absInt(int(px.R)-int(px.B)) > 12 || absInt(int(px.G)-int(px.B)) > 12 {
		t.Fatalf("active thumbnail frame has chromatic cast (expected neutral white, zero cyan): RGBA=%v", px)
	}
}

// TestQuickEditCropConsolidatedDockCapsules verifies that Quick Edit Crop consolidates its
// flanking controls into balanced, aligned grouped toolbar capsules across wide and narrow viewports,
// with zero overlap against StraightenDial and a crisp high-contrast studio CTA when a crop is pending.
func TestQuickEditCropConsolidatedDockCapsules(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "crop_scene.png")
	writeTestPNG(t, imgPath, 1200, 800, color.RGBA{R: 42, G: 76, B: 64, A: 255})

	for _, tc := range []struct {
		name string
		w, h int
		lang i18n.Lang
		wide bool
	}{
		{"wide_1280_zh", 1280, 800, i18n.LangZH, true},
		{"wide_1280_en", 1280, 800, i18n.LangEN, true},
		{"tight_wide_960_en", 960, 680, i18n.LangEN, true},
		{"narrow_760_zh", 760, 520, i18n.LangZH, false},
		{"narrow_640_en", 640, 480, i18n.LangEN, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := app.NewState(&fakeHost{})
			st.Lang = tc.lang
			st.SetBgStyle(app.BgDarkroom)
			if err := st.OpenPath(imgPath); err != nil {
				t.Fatal(err)
			}
			waitReady(t, st)

			uiApp := NewAppUI(st)
			t.Cleanup(uiApp.thumbStore.Clear)
			st.SetEditTab(app.EditTabCrop)

			tt := myui.NewTester(uiApp.View, tc.w, tc.h)
			tt.Frame()
			tt.Advance(240 * time.Millisecond)
			tt.Frame()

			tr := uiApp.tr()
			stage := myui.Rect{W: st.StageW, H: float32(tc.h)}
			find := func(label string) myui.Rect {
				t.Helper()
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("missing crop dock control %q", label)
				}
				return r
			}

			dial := find("Straighten Dial")
			if math.Abs(float64(dial.X+dial.W*0.5-stage.W*0.5)) > 0.5 {
				t.Fatalf("Straighten Dial off-center: dial=%+v stageW=%.1f", dial, stage.W)
			}

			leftCtrls := []myui.Rect{
				find(tr.RotateCCW),
				find(tr.RotateCW),
				find(tr.FlipH),
				find(tr.FlipV),
				find(tr.StraightenHeading),
				find(tr.PerspectiveVTitle),
				find(tr.PerspectiveHTitle),
			}
			rightCtrls := []myui.Rect{
				find(tr.RulerToolBtn),
				find(tr.ResetCropBtn),
				find(tr.ApplyCropBtn),
			}

			all := append(append([]myui.Rect(nil), leftCtrls...), rightCtrls...)
			all = append(all, dial)
			assertNarrowDistinct(t, stage, all...)

			// Verify every control in each wing shares a unified horizontal centerline & strictly ordered X positions.
			baseCY := leftCtrls[0].Y + leftCtrls[0].H*0.5
			for i, r := range leftCtrls {
				if math.Abs(float64((r.Y+r.H*0.5)-baseCY)) > 0.5 {
					t.Fatalf("left crop control %d off centerline: %+v vs cy=%.1f", i, r, baseCY)
				}
				if i > 0 && r.X < leftCtrls[i-1].X+leftCtrls[i-1].W {
					t.Fatalf("left crop controls out of order or overlapping: %+v then %+v", leftCtrls[i-1], r)
				}
			}
			for i, r := range rightCtrls {
				if math.Abs(float64((r.Y+r.H*0.5)-baseCY)) > 0.5 {
					t.Fatalf("right crop control %d off centerline: %+v vs cy=%.1f", i, r, baseCY)
				}
				if i > 0 && r.X < rightCtrls[i-1].X+rightCtrls[i-1].W {
					t.Fatalf("right crop controls out of order or overlapping: %+v then %+v", rightCtrls[i-1], r)
				}
			}

			if tc.wide {
				// Wide triad: single left capsule strictly left of dial, single right capsule strictly right of dial.
				leftEnd := leftCtrls[len(leftCtrls)-1]
				if leftEnd.X+leftEnd.W >= dial.X {
					t.Fatalf("left capsule encroaches on dial: leftEnd=%+v dial=%+v", leftEnd, dial)
				}
				if rightCtrls[0].X <= dial.X+dial.W {
					t.Fatalf("right capsule encroaches on dial: rightStart=%+v dial=%+v", rightCtrls[0], dial)
				}
				// Verify ApplyCropBtn shares inner height with Reset/Ruler inside the consolidated right capsule.
				if math.Abs(float64(rightCtrls[2].H-rightCtrls[1].H)) > 0.5 {
					t.Fatalf("expected ApplyCropBtn height (%.1f) to match sibling Reset height (%.1f) inside unified right capsule",
						rightCtrls[2].H, rightCtrls[1].H)
				}
			}

			// Selecting 16:9 creates a pending crop and elevates ApplyCropBtn to a luminous translucent Apple accent CTA.
			if tc.name == "wide_1280_zh" {
				if err := tt.Click("16:9"); err != nil {
					t.Fatalf("click 16:9: %v", err)
				}
				tt.Advance(160 * time.Millisecond)
				tt.Frame()
				if !uiApp.hasPendingCrop() {
					t.Fatal("expected pending crop after selecting 16:9")
				}
				applyR := find(tr.ApplyCropBtn)
				// Sample pill fill near top-center inside ApplyCropBtn (away from centered icon/text).
				px := pixelNRGBA(tt.Image(), int(applyR.X+applyR.W*0.5), int(applyR.Y+3))
				if int(px.B) <= int(px.R)+12 || int(px.B) < 58 {
					t.Fatalf("expected luminous translucent Apple accent elevation on Apply Crop CTA when pending, got RGBA=%v", px)
				}
				if err := tt.Click(tr.ApplyCropBtn); err != nil {
					t.Fatalf("click ApplyCropBtn: %v", err)
				}
				tt.Frame()
				if uiApp.hasPendingCrop() || uiApp.Recipe.Crop.IsFull() {
					t.Fatalf("expected ApplyCropBtn to commit pending crop, pending=%v crop=%+v", uiApp.hasPendingCrop(), uiApp.Recipe.Crop)
				}
			}
		})
	}
}

// TestQuickEditAdjustDockAndSaveCTAHierarchy verifies:
//  1. Uniform height, centerline alignment, and non-overlapping grouping across all Adjust dock controls.
//  2. Clean 3-tier sidebar footer CTA hierarchy where modified Save upgrades to a crisp neutral primary pill.
func TestQuickEditAdjustDockAndSaveCTAHierarchy(t *testing.T) {
	dir := t.TempDir()
	img1 := filepath.Join(dir, "01.png")
	img2 := filepath.Join(dir, "02.png")
	writeTestPNG(t, img1, 1000, 700, color.RGBA{R: 50, G: 80, B: 110, A: 255})
	writeTestPNG(t, img2, 1000, 700, color.RGBA{R: 90, G: 70, B: 50, A: 255})

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.SetBgStyle(app.BgDarkroom)
	if !st.OpenPaths([]string{img1, img2}) {
		t.Fatal("OpenPaths failed")
	}
	waitReady(t, st)

	uiApp := NewAppUI(st)
	t.Cleanup(uiApp.thumbStore.Clear)
	st.SetEditTab(app.EditTabAdjust)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	settle := func() {
		tt.Frame()
		tt.Advance(220 * time.Millisecond)
		tt.Frame()
	}
	settle()

	tr := uiApp.tr()
	find := func(label string) myui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		return r
	}

	// Verify all Adjust bottom dock controls share identical height (30px) and horizontal centerline.
	dockLabels := []string{
		uiApp.tipSC(tr.PrevImageTip, app.ShortcutPrevImage),
		uiApp.tipSC(tr.NextImageTip, app.ShortcutNextImage),
		tr.AutoEnhanceBtn,
		tr.WBEyedropperBtn,
		tr.RotateCCW,
		tr.RotateCW,
		tr.ClipWarnBtn,
		tr.CompareTool,
		tr.CopyRecipeBtn,
		tr.PasteRecipeBtn,
	}
	var rects []myui.Rect
	for _, lbl := range dockLabels {
		rects = append(rects, find(lbl))
	}
	stage := myui.Rect{W: st.StageW, H: 800}
	assertNarrowDistinct(t, stage, rects...)

	baseCY := rects[0].Y + rects[0].H*0.5
	for i, r := range rects {
		if math.Abs(float64(r.H-bottomDockIconSize)) > 0.5 {
			t.Fatalf("adjust dock item %q height=%.1f, want uniform %.1f", dockLabels[i], r.H, bottomDockIconSize)
		}
		if math.Abs(float64((r.Y+r.H*0.5)-baseCY)) > 0.5 {
			t.Fatalf("adjust dock item %q off centerline: %+v vs cy=%.1f", dockLabels[i], r, baseCY)
		}
		if i > 0 && r.X < rects[i-1].X+rects[i-1].W {
			t.Fatalf("adjust dock item %q overlaps previous: prev=%+v cur=%+v", dockLabels[i], rects[i-1], r)
		}
	}

	// Unmodified Save CTA fill and top hairline edge (calm darkroom neutral).
	saveR := find(tr.SaveActionBtn)
	lumaAt := func(img *myui.Tester, x, y int) (float64, color.NRGBA) {
		px := pixelNRGBA(img.Image(), x, y)
		return 0.2126*float64(px.R) + 0.7152*float64(px.G) + 0.0722*float64(px.B), px
	}
	sampleX := int(saveR.X + saveR.W*0.5)
	sampleY := int(saveR.Y + 3)
	borderY := int(saveR.Y)
	_, unmodPx := lumaAt(tt, sampleX, sampleY)
	unmodBorderLuma, unmodBorderPx := lumaAt(tt, sampleX, borderY)
	if absInt(int(unmodPx.R)-int(unmodPx.B)) > 6 {
		t.Fatalf("expected unmodified Save CTA interior neutral, got RGBA=%v", unmodPx)
	}

	// Apply an edit -> Save CTA must transition to luminous translucent accent fill + glowing top accent border.
	uiApp.Recipe.Contrast = 20
	settle()
	_, modPx := lumaAt(tt, sampleX, sampleY)
	modBorderLuma, modBorderPx := lumaAt(tt, sampleX, borderY)
	if int(modPx.B) <= int(modPx.R)+18 {
		t.Fatalf("expected luminous translucent accent elevation on Save CTA fill, got RGBA=%v", modPx)
	}
	if modBorderLuma <= unmodBorderLuma+15 && int(modBorderPx.B) <= int(unmodBorderPx.B)+35 {
		t.Fatalf("expected elevated accent border on modified Save CTA: unmod=%.1f (%v) mod=%.1f (%v)",
			unmodBorderLuma, unmodBorderPx, modBorderLuma, modBorderPx)
	}
}

func TestCaptureDockHIGShots(t *testing.T) {
	outDir := os.Getenv("AICSIY_DOCK_SHOT_DIR")
	if outDir == "" {
		t.Skip("set AICSIY_DOCK_SHOT_DIR to capture before/after screenshots")
	}
	prefix := os.Getenv("AICSIY_DOCK_SHOT_PREFIX")
	if prefix == "" {
		prefix = "shot"
	}

	samplesDir := filepath.Join("..", "..", "testdata", "samples")
	sampleFiles := []string{
		"01_polar_lights_5k.jpg",
		"02_mountain_wilderness.png",
		"03_clouds_ocean_drone.webp",
	}
	tmpDir := t.TempDir()
	var paths []string
	names := []string{
		"01_polar_lights_5k.jpg",
		"02_mountain_wilderness.png",
		"03_clouds_ocean_drone.webp",
		"04_polar_lights_alt.jpg",
		"05_mountain_alt.png",
		"06_ocean_alt.webp",
		"07_aurora_dusk.jpg",
	}
	for i, name := range names {
		src := filepath.Join(samplesDir, sampleFiles[i%len(sampleFiles)])
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatalf("read sample %s: %v", src, err)
		}
		dst := filepath.Join(tmpDir, name)
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			t.Fatalf("write sample %s: %v", dst, err)
		}
		paths = append(paths, dst)
	}

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.SetBgStyle(app.BgAmbient)
	st.Settings.ShowFilmstrip = true
	st.Settings.ShowMinimap = false
	if !st.OpenPaths(paths) {
		t.Fatal("OpenPaths failed")
	}
	st.JumpTo(1) // 02_mountain_wilderness.png
	waitReady(t, st)

	uiApp := NewAppUI(st)
	t.Cleanup(uiApp.thumbStore.Clear)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	settle := func() {
		tt.Frame()
		tt.Advance(260 * time.Millisecond)
		tt.Frame()
	}
	settle()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		ready := true
		for _, p := range paths {
			if uiApp.thumbStore.PeekBitmap(p) == nil {
				ready = false
				break
			}
		}
		if ready {
			break
		}
		tt.Frame()
		time.Sleep(25 * time.Millisecond)
	}
	settle()
	saveShotPNG(t, outDir, prefix+"_viewer_filmstrip.png", tt)

	// Quick Edit: Adjust tab (modified state with split compare active on ocean drone photo).
	st.JumpTo(2) // 03_clouds_ocean_drone.webp
	waitReady(t, st)
	st.SetEditTab(app.EditTabAdjust)
	uiApp.Recipe.Contrast = 18
	uiApp.Recipe.Highlights = -16
	uiApp.Recipe.Shadows = 10
	uiApp.Recipe.SplitCompare = true
	uiApp.Recipe.SplitPos = 0.5
	settle()
	saveShotPNG(t, outDir, prefix+"_quickedit_adjust.png", tt)

	// Quick Edit: Crop tab (on aurora photo, matching docs/screenshots/zh/crop.webp).
	st.JumpTo(0) // 01_polar_lights_5k.jpg
	waitReady(t, st)
	uiApp.Recipe.Reset()
	st.SetEditTab(app.EditTabCrop)
	settle()
	saveShotPNG(t, outDir, prefix+"_quickedit_crop.png", tt)

	// Quick Edit: Crop tab with pending 16:9 crop (shows elevated Apply Crop & Save CTAs).
	if err := tt.Click("16:9"); err != nil {
		t.Fatalf("click 16:9: %v", err)
	}
	settle()
	saveShotPNG(t, outDir, prefix+"_quickedit_crop_pending.png", tt)
}
