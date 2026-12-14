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
	if minimapInnerRadius != minimapOuterRadius-minimapPadding {
		t.Fatalf("minimap breaks concentricity: innerR=%.1f != outerR(%.1f)-pad(%.1f)",
			minimapInnerRadius, minimapOuterRadius, minimapPadding)
	}
	if filmstripThumbRadius != RadiusControl || bottomDockBtnRadius != RadiusControl {
		t.Fatalf("filmstrip thumb (%.1f) and bottom bar buttons (%.1f) must unify at RadiusControl(%.1f)",
			filmstripThumbRadius, bottomDockBtnRadius, RadiusControl)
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
	st.SetThemeMode(app.ThemeDark)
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

	// Active hero frame pops taller & wider than inactive neighbor thumbnails with breathing gap.
	if math.Abs(float64(t3.H-filmstripActiveThumbH)) > 0.5 || math.Abs(float64(t2.H-filmstripThumbH)) > 0.5 {
		t.Fatalf("expected active hero height %.1f and inactive %.1f, got active=%.1f inactive=%.1f",
			filmstripActiveThumbH, filmstripThumbH, t3.H, t2.H)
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

	// Docked filmstrip band sits flush directly above the 40px docked bottom bar (unified bottom deck, zero overlap).
	stripBottom := t3.Y + t3.H + filmstripUniformPadding
	if stripBottom > prevBtn.Y+0.5 {
		t.Fatalf("docked filmstrip band overlaps bottom bar controls: stripBottom=%.1f prevY=%.1f",
			stripBottom, prevBtn.Y)
	}

	// Sample the active thumbnail's top border pixel at horizontal midpoint: must be clean neutral crisp white (zero saturated cyan cast).
	img := tt.Image()
	frameX := int(math.Round(float64(t3.X + t3.W*0.5)))
	frameY := int(math.Round(float64(t3.Y + 0.75)))
	px := pixelNRGBA(img, frameX, frameY)
	if int(px.R) < 160 || int(px.G) < 160 || int(px.B) < 160 || absInt(int(px.R)-int(px.B)) > 16 {
		t.Fatalf("expected neutral crisp white active thumbnail edge at (%d,%d), got RGBA=%v", frameX, frameY, px)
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
			st.SetThemeMode(app.ThemeDark)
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
	st.SetThemeMode(app.ThemeDark)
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
	for _, label := range []string{uiApp.tipSC(tr.PrevImageTip, app.ShortcutPrevImage), uiApp.tipSC(tr.NextImageTip, app.ShortcutNextImage)} {
		if _, ok := tt.Find(label); ok {
			t.Fatalf("adjust dock still shows %q", label)
		}
	}
	dockLabels := []string{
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
	st.SetThemeMode(app.ThemeDark)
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

// TestAnimAndMultiPageHorizontalSideBySideHUD verifies:
//  1. APNG animation micro-capsule renders as a horizontal sibling next to bottom-nav-pill on the exact same Y band
//     (zero vertical 3-tier stacking even with Filmstrip enabled!).
//  2. Starts compact ([ ⏸ 1/N ]) with anim-prev/anim-next/anim-scrubber hidden, expands cleanly on hover,
//     holds across the 320ms debounce window on leave, collapses back cleanly, and omits scrubber when stageW < 640.
//  3. Multi-page ICO/TIFF renders horizontal sibling [ ⇤ 1/N ⇥ ] on the exact same Y band as bottom-nav-pill.
func TestAnimAndMultiPageHorizontalSideBySideHUD(t *testing.T) {
	apngPath, err := filepath.Abs(filepath.Join("..", "..", "testdata", "samples", "08_pluto_rotation_nasa.apng"))
	if err != nil {
		t.Fatal(err)
	}
	icoPath, err := filepath.Abs(filepath.Join("..", "..", "testdata", "samples", "16_ocean_city_multi.ico"))
	if err != nil {
		t.Fatal(err)
	}
	staticPath := filepath.Join(t.TempDir(), "01_neighbor.png")
	writeTestPNG(t, staticPath, 600, 400, color.RGBA{R: 40, G: 60, B: 90, A: 255})

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	st.SetThemeMode(app.ThemeDark)
	st.Settings.ShowFilmstrip = true
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	if !st.OpenPaths([]string{staticPath, apngPath, icoPath}) {
		t.Fatal("OpenPaths failed")
	}
	// 0. Capture locked center navigation & rotation X coordinates on static PNG first!
	st.JumpTo(0) // static PNG
	waitReady(t, st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	tr := uiApp.tr()

	navPrevTip := uiApp.tipSC(tr.PrevImageTip, app.ShortcutPrevImage)
	navNextTip := uiApp.tipSC(tr.NextImageTip, app.ShortcutNextImage)
	rotCCWTip := uiApp.tipSC(tr.RotateCCWTip, app.ShortcutRotateCCW)
	rotCWTip := uiApp.tipSC(tr.RotateCWTip, app.ShortcutRotateCW)
	mustFind := func(label string) myui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		return r
	}
	baseNavPrev := mustFind(navPrevTip)
	baseNavNext := mustFind(navNextTip)
	baseRotCCW := mustFind(rotCCWTip)
	baseRotCW := mustFind(rotCWTip)
	assertCenterLocked := func(phase string) {
		t.Helper()
		for name, pair := range map[string][2]myui.Rect{
			"nav-prev":   {baseNavPrev, mustFind(navPrevTip)},
			"nav-next":   {baseNavNext, mustFind(navNextTip)},
			"rotate-ccw": {baseRotCCW, mustFind(rotCCWTip)},
			"rotate-cw":  {baseRotCW, mustFind(rotCWTip)},
		} {
			if math.Abs(float64(pair[0].X-pair[1].X)) > 0.05 {
				t.Fatalf("%s: %s shifted horizontally from X=%.2f to X=%.2f (must stay 100%% locked!)", phase, name, pair[0].X, pair[1].X)
			}
		}
	}

	// Switch to APNG and verify center nav cluster NEVER shifts!
	st.JumpTo(1) // APNG
	waitReady(t, st)
	_, asset, _ := st.CurrentAsset()
	if asset == nil || asset.AnimDecoder == nil {
		t.Fatal("expected APNG AnimDecoder")
	}
	player := asset.EnsurePlayer()
	player.Play()
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	assertCenterLocked("apng-rest")

	// 1. Compact state at rest: inline anim-play sits in left zone, strictly left of nav-prev, sharing exact Y centerline.
	filmBtn, okFilm := tt.Find(uiApp.tipSC(tr.FilmstripTip, app.ShortcutFilmstrip))
	playBtn, okPlay := tt.Find(tr.AnimPauseTip)
	thumb2, okThumb := tt.Find("Thumb 2")
	if !okFilm || !okPlay || !okThumb {
		t.Fatalf("missing compact APNG elements: film=%v play=%v thumb=%v", okFilm, okPlay, okThumb)
	}
	dockCY := filmBtn.Y + filmBtn.H*0.5
	playCY := playBtn.Y + playBtn.H*0.5
	if math.Abs(float64(dockCY-playCY)) > 0.5 {
		t.Fatalf("inline APNG controls must share exact Y centerline with bottom bar: dockCY=%.2f playCY=%.2f", dockCY, playCY)
	}
	if playBtn.X+playBtn.W >= baseNavPrev.X {
		t.Fatalf("inline APNG controls in left zone must stay strictly left of centered nav-prev: play=%+v navPrev=%+v", playBtn, baseNavPrev)
	}
	// Docked filmstrip band sits cleanly above the 40px bottom bar.
	if thumb2.Y+thumb2.H >= playBtn.Y {
		t.Fatalf("filmstrip overlaps horizontal bottom bar: thumb=%+v play=%+v", thumb2, playBtn)
	}
	if _, hasPrev := tt.Find(tr.AnimPrevFrameTip); hasPrev {
		t.Fatal("compact APNG capsule must hide anim-prev at rest")
	}
	if _, hasNext := tt.Find(tr.AnimNextFrameTip); hasNext {
		t.Fatal("compact APNG capsule must hide anim-next at rest")
	}
	if _, hasScrub := tt.Find("Animation Scrubber"); hasScrub {
		t.Fatal("compact APNG capsule must hide anim-scrubber at rest")
	}

	// 2. Hover anim controls -> expands strictly RIGHT inside left zone without moving anim-play OR centered nav buttons!
	tt.Move(playBtn.X+playBtn.W*0.5, playBtn.Y+playBtn.H*0.5)
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	assertCenterLocked("apng-expanded")

	prevFrameR, okPrevF := tt.Find(tr.AnimPrevFrameTip)
	playExpR, okPlayExp := tt.Find(tr.AnimPauseTip)
	nextFrameR, okNextF := tt.Find(tr.AnimNextFrameTip)
	scrubR, okScrub := tt.Find("Animation Scrubber")
	filmExpR, _ := tt.Find(uiApp.tipSC(tr.FilmstripTip, app.ShortcutFilmstrip))
	if !okPrevF || !okPlayExp || !okNextF || !okScrub {
		t.Fatalf("expanded APNG capsule missing controls: prev=%v play=%v next=%v scrub=%v",
			okPrevF, okPlayExp, okNextF, okScrub)
	}
	if math.Abs(float64(playExpR.X-playBtn.X)) > 0.5 {
		t.Fatalf("anim-play shifted on hover expansion: before=%.2f after=%.2f", playBtn.X, playExpR.X)
	}
	stage := myui.Rect{W: 1280, H: 800}
	assertNarrowDistinct(t, stage, playExpR, prevFrameR, nextFrameR, scrubR, baseNavPrev, filmExpR)
	for name, r := range map[string]myui.Rect{"prev": prevFrameR, "play": playExpR, "next": nextFrameR, "scrub": scrubR} {
		if math.Abs(float64((r.Y+r.H*0.5)-dockCY)) > 0.6 {
			t.Fatalf("expanded APNG control %s off bottom dock centerline %.1f: %+v", name, dockCY, r)
		}
	}
	if !(playExpR.X+playExpR.W < prevFrameR.X && prevFrameR.X+prevFrameR.W <= nextFrameR.X+0.5 && nextFrameR.X+nextFrameR.W < scrubR.X && scrubR.X+scrubR.W < baseNavPrev.X) {
		t.Fatalf("expanded left-zone APNG controls out of order or encroaching center nav: play=%+v prev=%+v next=%+v scrub=%+v navPrev=%+v",
			playExpR, prevFrameR, nextFrameR, scrubR, baseNavPrev)
	}

	// 3. Narrow stage (< 640px): hover-expanded APNG keeps step buttons while omitting scrubber to prevent overflow
	tt.SetSize(560, 640)
	tt.Frame()
	playNarrow, okPN := tt.Find(tr.AnimPauseTip)
	if !okPN {
		t.Fatal("missing anim-play at narrow width")
	}
	tt.Move(playNarrow.X+playNarrow.W*0.5, playNarrow.Y+playNarrow.H*0.5)
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	if _, okN := tt.Find(tr.AnimNextFrameTip); !okN {
		t.Fatal("narrow expanded APNG should still reveal anim-next")
	}
	if _, hasScrubNarrow := tt.Find("Animation Scrubber"); hasScrubNarrow {
		t.Fatal("narrow stage (<640) must omit anim-scrubber to prevent overflow")
	}
	tt.SetSize(1280, 800)
	tt.Frame()

	// 4. Move pointer away -> stays expanded during 320ms debounce, then collapses smoothly
	tt.Move(400, 400)
	tt.Advance(180 * time.Millisecond)
	tt.Frame()
	if _, stillOpen := tt.Find(tr.AnimNextFrameTip); !stillOpen {
		t.Fatal("anim capsule collapsed before 320ms debounce elapsed")
	}
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if _, stillOpen := tt.Find(tr.AnimNextFrameTip); stillOpen {
		t.Fatal("anim capsule did not collapse after debounce + 180ms animation")
	}

	// 5. Multi-page ICO renders in left zone on exact same Y centerline while keeping center nav 100% locked!
	st.JumpTo(2) // multi-page ICO
	waitReady(t, st)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	assertCenterLocked("multi-page-ico")
	pagePrevR, okPP := tt.Find(tr.PagePrevTip)
	pageNextR, okPNxt := tt.Find(tr.PageNextTip)
	filmPageR, okFP := tt.Find(uiApp.tipSC(tr.FilmstripTip, app.ShortcutFilmstrip))
	if !okPP || !okPNxt || !okFP {
		t.Fatalf("missing multi-page left-zone controls: prev=%v next=%v film=%v", okPP, okPNxt, okFP)
	}
	if math.Abs(float64((pagePrevR.Y+pagePrevR.H*0.5)-(filmPageR.Y+filmPageR.H*0.5))) > 0.5 || pageNextR.X+pageNextR.W >= baseNavPrev.X {
		t.Fatalf("inline multi-page controls must sit cleanly inside left zone before nav-prev on same Y band: pagePrev=%+v pageNext=%+v navPrev=%+v",
			pagePrevR, pageNextR, baseNavPrev)
	}
	if err := tt.Click(tr.PageNextTip); err != nil {
		t.Fatalf("click page-next: %v", err)
	}
	tt.Frame()
	_, icoAsset, _ := st.CurrentAsset()
	if icoAsset == nil || icoAsset.PageIndex != 1 {
		t.Fatalf("expected page-next to advance to PageIndex=1, got %+v", icoAsset)
	}
}

// TestCaptureViewerDeclutterScreenshots renders the 4 full-window (1280x800) verification PNGs
// when AICSIY_DECLUTTER_SHOT_DIR is set.
func TestCaptureViewerDeclutterScreenshots(t *testing.T) {
	outDir := os.Getenv("AICSIY_DECLUTTER_SHOT_DIR")
	if outDir == "" {
		t.Skip("set AICSIY_DECLUTTER_SHOT_DIR to capture verification screenshots")
	}

	samplesDir := filepath.Join("..", "..", "testdata", "samples")
	wantFiles := []string{
		"01_polar_lights_5k.jpg",
		"02_mountain_wilderness.png",
		"08_pluto_rotation_nasa.apng",
		"20_canon_eos_1000d.cr2",
	}
	var paths []string
	for _, name := range wantFiles {
		abs, err := filepath.Abs(filepath.Join(samplesDir, name))
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, abs)
	}

	const winW, winH = 1280, 800
	newHarness := func(idx int, sidebar bool) (*app.State, *AppUI, *myui.Tester) {
		st := app.NewState(&fakeHost{})
		st.Lang = i18n.LangZH
		st.Settings.Language = "zh-Hans"
		st.Settings.ShowFilmstrip = false
		st.SetThemeMode(app.ThemeDark)
		uiApp := NewAppUI(st)
		t.Cleanup(func() {
			st.Cache.Clear()
			uiApp.thumbStore.Clear()
		})
		if !st.OpenPaths(paths) {
			t.Fatal("OpenPaths failed")
		}
		st.JumpTo(idx)
		waitReady(t, st)
		st.SidebarOpen = sidebar
		tt := myui.NewTester(uiApp.View, winW, winH)
		tt.SetDark(true)
		tt.Frame()
		tt.Advance(260 * time.Millisecond)
		tt.Frame()
		return st, uiApp, tt
	}

	// 1. Static viewer clean single bottom dock (ShowFilmstrip=false default)
	_, _, ttStatic := newHarness(1, false)
	saveShotPNG(t, outDir, "viewer_static_clean.png", ttStatic)

	// 2. APNG compact side-by-side dock
	stAPNG, uiAPNG, ttAPNG := newHarness(2, false)
	_, apngAsset, _ := stAPNG.CurrentAsset()
	if apngAsset == nil || apngAsset.AnimDecoder == nil {
		t.Fatal("expected APNG asset")
	}
	player := apngAsset.EnsurePlayer()
	ins := apngAsset.AnimInfo()
	if ins != nil && ins.FrameCount() > 5 {
		player.Seek(ins.FrameStartTime(4))
	}
	player.Play()
	ttAPNG.Frame()
	saveShotPNG(t, outDir, "viewer_apng_compact.png", ttAPNG)

	// 3. APNG hover-expanded side-by-side dock (with ceramic-knob scrubber)
	playR, ok := ttAPNG.Find(uiAPNG.tr().AnimPauseTip)
	if !ok {
		t.Fatal("missing APNG play/pause button")
	}
	ttAPNG.Move(playR.X+playR.W*0.5, playR.Y+playR.H*0.5)
	ttAPNG.Advance(220 * time.Millisecond)
	ttAPNG.Frame()
	saveShotPNG(t, outDir, "viewer_apng_expanded.png", ttAPNG)

	// 4. Inspector sidebar open with ⓘ active in top-right action-pill and seamless [ - □ × ] dissolve
	stInsp, uiInsp, ttInsp := newHarness(3, true)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		ttInsp.Advance(60 * time.Millisecond)
		ttInsp.Frame()
		rec := uiInsp.metaStore.Get(stInsp.Playlist.Current(), nil)
		if rec.Hist.Valid && len(rec.Swatches) > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	ttInsp.Advance(260 * time.Millisecond)
	ttInsp.Frame()
	saveShotPNG(t, outDir, "viewer_inspector_open.png", ttInsp)
}

func TestCropSidebarHIGGroupedCardsAndCollapsibleResize(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "crop_subject.png")
	writeTestPNG(t, imgPath, 2048, 1536, color.RGBA{R: 48, G: 76, B: 108, A: 255})

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.Settings.Language = "zh-Hans"
	st.SetThemeMode(app.ThemeDark)
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatalf("OpenPath failed: %v", err)
	}
	waitReady(t, st)
	st.SetEditTab(app.EditTabCrop)

	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(260 * time.Millisecond)
	tt.Frame()
	tr := uiApp.tr()

	// 1. Default Crop sidebar: Output Resize starts collapsed (zero duplicate 2048x1536 boxes & no 50%/4K clutter).
	if uiApp.cropUI.resizeExpanded {
		t.Fatal("expected Output Resize collapsed by default on Crop tab entry")
	}
	if _, has50 := tt.Find("50%"); has50 {
		t.Fatal("expected Output Resize preset 50% hidden while collapsed")
	}
	if _, hasResW := tt.Find(tr.ResizeWidthLabel); hasResW {
		t.Fatal("expected Output Resize width input hidden while collapsed")
	}
	if !tt.HasText(tr.ResizeResetBtn) {
		t.Fatalf("expected collapsed Output Resize summary label %q; texts=%v", tr.ResizeResetBtn, tt.Texts())
	}

	// 2. Symmetrical 3-column Framing strip sits on a single horizontal band inside drawer bounds.
	centerR, okC := tt.Find(tr.CropCenterBtn)
	fillR, okF := tt.Find(tr.CropFillCanvasBtn)
	expandR, okE := tt.Find(tr.ExpandFullCropBtn)
	if !okC || !okF || !okE {
		t.Fatalf("missing framing buttons: center=%v fill=%v expand=%v", okC, okF, okE)
	}
	drawerBounds := myui.Rect{X: 1280 - DrawerExpandedWidth, Y: 0, W: DrawerExpandedWidth, H: 800}
	assertNarrowDistinct(t, drawerBounds, centerR, fillR, expandR)
	centerCY := centerR.Y + centerR.H*0.5
	if math.Abs(float64((fillR.Y+fillR.H*0.5)-centerCY)) > 0.6 || math.Abs(float64((expandR.Y+expandR.H*0.5)-centerCY)) > 0.6 {
		t.Fatalf("expected 3 framing buttons on the same horizontal row: center=%+v fill=%+v expand=%+v", centerR, fillR, expandR)
	}
	if !(centerR.X < fillR.X && fillR.X < expandR.X) {
		t.Fatalf("framing buttons out of left-to-right order: center=%+v fill=%+v expand=%+v", centerR, fillR, expandR)
	}

	// 3. Expand Output Resize -> inputs match Exact Crop input geometry cleanly & presets appear.
	if err := tt.Click(tr.ResizeHeading); err != nil {
		t.Fatalf("Click %q failed: %v", tr.ResizeHeading, err)
	}
	tt.Frame()
	if !uiApp.cropUI.resizeExpanded {
		t.Fatal("expected Output Resize expanded after clicking disclosure header")
	}
	exactWR, okEW := tt.Find("Exact Width")
	exactHR, okEH := tt.Find("Exact Height")
	resWR, okRW := tt.Find(tr.ResizeWidthLabel)
	resHR, okRH := tt.Find(tr.ResizeHeightLabel)
	p50, ok50 := tt.Find("50%")
	p4k, ok4k := tt.Find("4K")
	if !okEW || !okEH || !okRW || !okRH || !ok50 || !ok4k {
		t.Fatalf("expanded Output Resize missing controls: EW=%v EH=%v RW=%v RH=%v 50%%=%v 4K=%v", okEW, okEH, okRW, okRH, ok50, ok4k)
	}
	if math.Abs(float64(exactWR.X-resWR.X)) > 1.0 || math.Abs(float64(exactWR.W-resWR.W)) > 1.0 || math.Abs(float64(exactWR.H-resWR.H)) > 1.0 {
		t.Fatalf("Output Resize W box must align identically with Exact Width: exact=%+v resize=%+v", exactWR, resWR)
	}
	if math.Abs(float64(exactHR.X-resHR.X)) > 1.0 || math.Abs(float64(exactHR.W-resHR.W)) > 1.0 || math.Abs(float64(exactHR.H-resHR.H)) > 1.0 {
		t.Fatalf("Output Resize H box must align identically with Exact Height: exact=%+v resize=%+v", exactHR, resHR)
	}
	if p50.X < drawerBounds.X || p4k.X+p4k.W > drawerBounds.X+drawerBounds.W {
		t.Fatalf("resize preset buttons overflow drawer bounds %+v: p50=%+v p4k=%+v", drawerBounds, p50, p4k)
	}

	// 4. Optional full-window visual screenshot dump (gated behind AICSIY_CROP_SIDEBAR_DUMP).
	if dumpDir := os.Getenv("AICSIY_CROP_SIDEBAR_DUMP"); dumpDir != "" {
		photoPath, err := filepath.Abs(filepath.Join("..", "..", "testdata", "samples", "01_polar_lights_5k.jpg"))
		if err != nil {
			t.Fatal(err)
		}
		makeScene := func(lang i18n.Lang, langCode string) (*app.State, *AppUI, *myui.Tester) {
			sst := app.NewState(&fakeHost{})
			sst.Lang = lang
			sst.Settings.Language = langCode
			sst.SetThemeMode(app.ThemeDark)
			if err := sst.OpenPath(photoPath); err != nil {
				t.Fatalf("OpenPath failed for sample: %v", err)
			}
			waitReady(t, sst)
			sst.SetEditTab(app.EditTabCrop)
			ua := NewAppUI(sst)
			t.Cleanup(func() {
				sst.Cache.Clear()
				ua.thumbStore.Clear()
			})
			ut := myui.NewTester(ua.View, 1280, 800)
			ut.SetDark(true)
			ut.Frame()
			ut.Advance(260 * time.Millisecond)
			ut.Frame()
			return sst, ua, ut
		}

		// ZH default collapsed
		_, uiZH, ttZH := makeScene(i18n.LangZH, "zh-Hans")
		saveShotPNG(t, dumpDir, "crop_sidebar_clean_zh.png", ttZH)

		// ZH expanded Output Resize + active crop (lighting up framing buttons & presets)
		if err := ttZH.Click("16:9"); err != nil {
			t.Fatalf("Click 16:9 failed: %v", err)
		}
		ttZH.Frame()
		if err := ttZH.Click(uiZH.tr().ApplyCropBtn); err != nil {
			t.Fatalf("Click ApplyCropBtn failed: %v", err)
		}
		ttZH.Frame()
		if err := ttZH.Click("1:1"); err != nil {
			t.Fatalf("Click 1:1 failed: %v", err)
		}
		ttZH.Frame()
		if err := ttZH.Click(uiZH.tr().ResizeHeading); err != nil {
			t.Fatalf("Click ResizeHeading failed: %v", err)
		}
		ttZH.Frame()
		ttZH.Advance(180 * time.Millisecond)
		ttZH.Frame()
		saveShotPNG(t, dumpDir, "crop_sidebar_expanded_zh.png", ttZH)

		// EN layout check (verify Fill Canvas / Full Image do not clip)
		_, uiEN, ttEN := makeScene(i18n.LangEN, "en")
		if err := ttEN.Click("16:9"); err != nil {
			t.Fatalf("EN Click 16:9 failed: %v", err)
		}
		ttEN.Frame()
		if err := ttEN.Click(uiEN.tr().ApplyCropBtn); err != nil {
			t.Fatalf("EN Click ApplyCropBtn failed: %v", err)
		}
		ttEN.Frame()
		if err := ttEN.Click("1:1"); err != nil {
			t.Fatalf("EN Click 1:1 failed: %v", err)
		}
		ttEN.Frame()
		ttEN.Advance(180 * time.Millisecond)
		ttEN.Frame()
		saveShotPNG(t, dumpDir, "crop_sidebar_clean_en.png", ttEN)
	}
}
