package ui

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/editor"
	"aicsiy/internal/i18n"
	"aicsiy/internal/platform"

	myui "github.com/egoist/mygo/ui"
)

type wallpaperAppliedCall struct {
	monitorID string
	path      string
}

type wallpaperTestHost struct {
	asyncShellHost
	monitors []platform.DisplayMonitor
	applied  chan wallpaperAppliedCall
}

func (h *wallpaperTestHost) DesktopMonitors() []platform.DisplayMonitor {
	return append([]platform.DisplayMonitor(nil), h.monitors...)
}

func (h *wallpaperTestHost) SetWallpaperForMonitor(monitorID, path string) error {
	if h.applied != nil {
		h.applied <- wallpaperAppliedCall{monitorID: monitorID, path: path}
	}
	return nil
}

func writeQuadrantWallpaperPNG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var c color.NRGBA
			switch {
			case x < w/2 && y < h/2:
				c = color.NRGBA{R: 220, G: 50, B: 60, A: 255} // Top-Left: Red
			case x >= w/2 && y < h/2:
				c = color.NRGBA{R: 50, G: 200, B: 85, A: 255} // Top-Right: Green
			case x < w/2 && y >= h/2:
				c = color.NRGBA{R: 55, G: 115, B: 230, A: 255} // Bottom-Left: Blue
			default:
				c = color.NRGBA{R: 240, G: 195, B: 50, A: 255} // Bottom-Right: Yellow
			}
			img.SetNRGBA(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestWallpaperModalInteractiveZoomPanAndApply(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "quad.png")
	writeQuadrantWallpaperPNG(t, imgPath, 400, 400)

	host := &wallpaperTestHost{
		monitors: []platform.DisplayMonitor{
			{
				Index:      1,
				Width:      640,
				Height:     360,
				WorkLeft:   0,
				WorkTop:    0,
				WorkRight:  640,
				WorkBottom: 342,
				Primary:    true,
				Current:    true,
			},
		},
		applied: make(chan wallpaperAppliedCall, 2),
	}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	st.ThemeMode = app.ThemeDark
	t.Cleanup(func() { st.Cache.Clear() })
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	uiApp := NewAppUI(st)
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	tt.Frame()

	// Open wallpaper crop modal
	uiApp.openWallpaperModal(nil)
	tt.Advance(150 * time.Millisecond)
	tt.Frame()

	if !uiApp.wallpaper.open {
		t.Fatal("expected wallpaper modal to be open")
	}
	wantFill := float64(640) / 400.0
	if math.Abs(uiApp.wallpaper.scale-wantFill) > 1e-4 {
		t.Fatalf("initial Fill scale = %v, want %v", uiApp.wallpaper.scale, wantFill)
	}

	// Switch to Fit mode, verify scale drops to 360/400 = 0.9, then back to Fill.
	tr := uiApp.tr()
	fitRect, ok := tt.Find(tr.WallpaperModeFit)
	if !ok {
		t.Fatalf("missing mode button %q", tr.WallpaperModeFit)
	}
	tt.ClickAt(fitRect.X+fitRect.W*0.5, fitRect.Y+fitRect.H*0.5)
	tt.Frame()
	if uiApp.wallpaper.mode != editor.WallpaperFit || math.Abs(uiApp.wallpaper.scale-0.9) > 1e-4 {
		t.Fatalf("after Fit click: mode=%v scale=%v, want Fit/0.9", uiApp.wallpaper.mode, uiApp.wallpaper.scale)
	}

	fillRect, ok := tt.Find(tr.WallpaperModeFill)
	if !ok {
		t.Fatalf("missing mode button %q", tr.WallpaperModeFill)
	}
	tt.ClickAt(fillRect.X+fillRect.W*0.5, fillRect.Y+fillRect.H*0.5)
	tt.Frame()

	// Zoom in with + key, verify scale increases.
	scaleBefore := uiApp.wallpaper.scale
	tt.Key(0, myui.KeyEqual)
	tt.Frame()
	if uiApp.wallpaper.scale <= scaleBefore {
		t.Fatalf("expected + key to zoom in: before=%v after=%v", scaleBefore, uiApp.wallpaper.scale)
	}

	// Reset back to Fill baseline with 0 key.
	tt.Key(0, myui.Key0)
	tt.Frame()
	if math.Abs(uiApp.wallpaper.scale-wantFill) > 1e-4 {
		t.Fatalf("expected 0 key to reset scale to %v, got %v", wantFill, uiApp.wallpaper.scale)
	}

	// Locate preview well, test wheel zoom + drag pan.
	var prevWell myui.Rect
	foundWell := false
	for _, info := range tt.AccessAll() {
		if info.Name == tr.WallpaperModalTitle && info.Bounds.H > 120 && info.Bounds.W > 200 {
			prevWell = info.Bounds
			foundWell = true
			break
		}
	}
	if !foundWell {
		t.Fatal("could not locate wallpaper preview well")
	}
	cx := prevWell.X + prevWell.W*0.5
	cy := prevWell.Y + prevWell.H*0.5
	tt.Wheel(cx, cy, 0, -2)
	tt.Frame()
	if uiApp.wallpaper.scale <= wantFill {
		t.Fatalf("expected scroll wheel up to zoom in: scale=%v want > %v", uiApp.wallpaper.scale, wantFill)
	}
	// Reset to Fill baseline before drag-to-top verification.
	tt.Key(0, myui.Key0)
	tt.Frame()

	tt.Press(cx, cy)
	tt.Move(cx, cy+160)
	tt.Release(cx, cy+160)
	tt.Frame()

	if uiApp.wallpaper.offsetY <= 10 {
		t.Fatalf("expected downward drag to produce positive offsetY, got %v", uiApp.wallpaper.offsetY)
	}

	// Click Apply ("设为壁纸") and verify exact rendered wallpaper PNG!
	applyBtn, ok := tt.Find(tr.WallpaperApplyBtn)
	if !ok {
		t.Fatalf("missing apply button %q", tr.WallpaperApplyBtn)
	}
	tt.ClickAt(applyBtn.X+applyBtn.W*0.5, applyBtn.Y+applyBtn.H*0.5)

	select {
	case call := <-host.applied:
		if call.monitorID != "" {
			t.Fatalf("single-monitor apply should pass empty monitorID, got %q", call.monitorID)
		}
		f, err := os.Open(call.path)
		if err != nil {
			t.Fatalf("open applied wallpaper %q: %v", call.path, err)
		}
		defer f.Close()
		dec, err := png.Decode(f)
		if err != nil {
			t.Fatalf("decode applied wallpaper PNG: %v", err)
		}
		if dec.Bounds().Dx() != 640 || dec.Bounds().Dy() != 360 {
			t.Fatalf("applied wallpaper size = %dx%d, want 640x360", dec.Bounds().Dx(), dec.Bounds().Dy())
		}
		// Since we panned downward, top half (Red on left, Green on right) fills the 640x360 frame!
		tl := color.NRGBAModel.Convert(dec.At(80, 180)).(color.NRGBA)
		trCol := color.NRGBAModel.Convert(dec.At(560, 180)).(color.NRGBA)
		if tl.R < 190 || tl.G > 80 || tl.A != 255 {
			t.Fatalf("expected red left pixel in top-cropped wallpaper, got %+v", tl)
		}
		if trCol.G < 180 || trCol.R > 80 || trCol.A != 255 {
			t.Fatalf("expected green right pixel in top-cropped wallpaper, got %+v", trCol)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for wallpaper modal apply")
	}

	tt.Frame()
	if uiApp.wallpaper.open {
		t.Fatal("expected wallpaper modal to close after successful apply")
	}
}

func TestWallpaperModalMultiMonitorBackdropAndEscape(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "quad2.png")
	writeQuadrantWallpaperPNG(t, imgPath, 300, 300)

	host := &wallpaperTestHost{
		monitors: []platform.DisplayMonitor{
			{
				ID:         `\\?\DISPLAY#MON1`,
				Index:      1,
				Width:      640,
				Height:     360,
				WorkRight:  640,
				WorkBottom: 342,
				Primary:    true,
				Current:    true,
			},
			{
				ID:         `\\?\DISPLAY#MON2`,
				Index:      2,
				Width:      360,
				Height:     640,
				WorkRight:  360,
				WorkBottom: 622,
			},
		},
		applied: make(chan wallpaperAppliedCall, 2),
	}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	st.ThemeMode = app.ThemeLight
	t.Cleanup(func() { st.Cache.Clear() })
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	uiApp := NewAppUI(st)
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(false)
	tt.Frame()

	uiApp.openWallpaperModal(nil)
	tt.Advance(150 * time.Millisecond)
	tt.Frame()

	// Switch to Display 2 (vertical 360x640), switch to Fit mode, pick White backdrop, apply!
	mon2Lbl := "Display 2 · 360 × 640"
	mon2Btn, ok := tt.Find(mon2Lbl)
	if !ok {
		t.Fatalf("missing multi-monitor button %q", mon2Lbl)
	}
	tt.ClickAt(mon2Btn.X+mon2Btn.W*0.5, mon2Btn.Y+mon2Btn.H*0.5)
	tt.Frame()
	if uiApp.wallpaper.monitorIdx != 1 {
		t.Fatalf("monitorIdx = %d, want 1", uiApp.wallpaper.monitorIdx)
	}

	tr := uiApp.tr()
	fitBtn, ok := tt.Find(tr.WallpaperModeFit)
	if !ok {
		t.Fatalf("missing Fit button")
	}
	tt.ClickAt(fitBtn.X+fitBtn.W*0.5, fitBtn.Y+fitBtn.H*0.5)
	tt.Frame()

	whiteBtn, ok := tt.Find("Pure White")
	if !ok {
		t.Fatalf("missing Pure White backdrop swatch")
	}
	tt.ClickAt(whiteBtn.X+whiteBtn.W*0.5, whiteBtn.Y+whiteBtn.H*0.5)
	tt.Frame()
	if uiApp.wallpaper.bgColor != (color.RGBA{R: 255, G: 255, B: 255, A: 255}) {
		t.Fatalf("bgColor = %+v, want pure white", uiApp.wallpaper.bgColor)
	}

	// Toggle taskbar preview off & back on
	tbBtn, ok := tt.Find(tr.WallpaperTaskbarTip)
	if !ok {
		t.Fatalf("missing taskbar toggle button")
	}
	tt.ClickAt(tbBtn.X+tbBtn.W*0.5, tbBtn.Y+tbBtn.H*0.5)
	tt.Frame()
	if uiApp.wallpaper.showTaskbar {
		t.Fatal("expected showTaskbar=false after click")
	}

	// Apply to Display 2 -> must pass MON2 ID, wallpaper-2.png filename, 360x640 dimensions, white letterbox top/bottom!
	applyBtn, ok := tt.Find(tr.WallpaperApplyBtn)
	if !ok {
		t.Fatalf("missing apply button")
	}
	tt.ClickAt(applyBtn.X+applyBtn.W*0.5, applyBtn.Y+applyBtn.H*0.5)

	select {
	case call := <-host.applied:
		if call.monitorID != `\\?\DISPLAY#MON2` {
			t.Fatalf("monitorID = %q, want %q", call.monitorID, `\\?\DISPLAY#MON2`)
		}
		if !strings.HasSuffix(strings.ToLower(call.path), "wallpaper-2.png") {
			t.Fatalf("expected monitor-specific filename wallpaper-2.png, got %q", call.path)
		}
		f, err := os.Open(call.path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		dec, err := png.Decode(f)
		if err != nil {
			t.Fatal(err)
		}
		if dec.Bounds().Dx() != 360 || dec.Bounds().Dy() != 640 {
			t.Fatalf("Display 2 wallpaper size = %dx%d, want 360x640", dec.Bounds().Dx(), dec.Bounds().Dy())
		}
		topBar := color.NRGBAModel.Convert(dec.At(180, 10)).(color.NRGBA)
		if topBar.R != 255 || topBar.G != 255 || topBar.B != 255 {
			t.Fatalf("expected white letterbox at top of vertical Fit wallpaper, got %+v", topBar)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for Display 2 wallpaper apply")
	}

	// Reopen and verify Escape closes cleanly without invoking SetWallpaper.
	uiApp.openWallpaperModal(nil)
	tt.Frame()
	if !uiApp.wallpaper.open {
		t.Fatal("expected modal reopened")
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if uiApp.wallpaper.open {
		t.Fatal("expected Escape to close wallpaper modal")
	}
}

func TestWallpaperModalVisualDump(t *testing.T) {
	outDir := os.Getenv("AICSIY_DUMP_WALLPAPER_SHOTS")
	if outDir == "" {
		return
	}
	samplePath := filepath.Join("..", "..", "testdata", "samples", "01_polar_lights_5k.jpg")
	if _, err := os.Stat(samplePath); err != nil {
		dir := t.TempDir()
		samplePath = filepath.Join(dir, "sample.png")
		writeQuadrantWallpaperPNG(t, samplePath, 1200, 1600)
	}

	renderCase := func(name string, dark bool, lang i18n.Lang, w, h int, mons []platform.DisplayMonitor, mode editor.WallpaperMode) {
		host := &wallpaperTestHost{monitors: mons}
		st := app.NewState(host)
		st.Lang = lang
		if dark {
			st.ThemeMode = app.ThemeDark
		} else {
			st.ThemeMode = app.ThemeLight
		}
		defer st.Cache.Clear()
		if err := st.OpenPath(samplePath); err != nil {
			t.Fatal(err)
		}
		uiApp := NewAppUI(st)
		waitReady(t, st)
		tt := myui.NewTester(uiApp.View, w, h)
		tt.SetDark(dark)
		tt.Frame()
		uiApp.openWallpaperModal(nil)
		_, asset, _ := st.CurrentAsset()
		imgW, imgH := uiApp.wallpaperOrientedSize(asset)
		uiApp.wallpaper.resetFramingForMode(mode, imgW, imgH)
		for range 5 {
			tt.Advance(60 * time.Millisecond)
			tt.Frame()
		}
		dumpSettingsHIGPNG(t, tt, outDir, name)
	}

	singleMon := []platform.DisplayMonitor{{Index: 1, Width: 2560, Height: 1440, WorkRight: 2560, WorkBottom: 1392, Primary: true, Current: true}}
	dualMon := []platform.DisplayMonitor{
		{ID: "M1", Index: 1, Width: 2560, Height: 1440, WorkRight: 2560, WorkBottom: 1392, Primary: true, Current: true},
		{ID: "M2", Index: 2, Width: 1080, Height: 1920, WorkRight: 1080, WorkBottom: 1872},
	}

	renderCase("wp_dark_zh_fill.png", true, i18n.LangZH, 1280, 820, singleMon, editor.WallpaperFill)
	renderCase("wp_light_zh_fit.png", false, i18n.LangZH, 1280, 820, dualMon, editor.WallpaperFit)
	renderCase("wp_dark_en_compact.png", true, i18n.LangEN, 640, 460, singleMon, editor.WallpaperFill)
}
