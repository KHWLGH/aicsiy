package ui

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

func pixelNRGBA(img *image.RGBA, x, y int) color.NRGBA {
	return color.NRGBAModel.Convert(img.RGBAAt(x, y)).(color.NRGBA)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func srgbRelLuma(c color.NRGBA) float64 {
	lin := func(u uint8) float64 {
		v := float64(u) / 255.0
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

func wcagContrast(a, b color.NRGBA) float64 {
	la, lb := srgbRelLuma(a), srgbRelLuma(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// TestEmptyCanvasNoWelcomeCard verifies the chrome-less empty state: no Welcome card or action
// buttons, only a centered quiet hint, while the brand pill still opens the file dialog.
func TestEmptyCanvasNoWelcomeCard(t *testing.T) {
	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	uiApp := NewAppUI(st)

	for _, size := range [][2]int{{1120, 720}, {560, 480}} {
		tt := myui.NewTester(uiApp.View, size[0], size[1])
		tt.Frame()
		for _, gone := range []string{"打开图片", "打开文件夹", "粘贴"} {
			if tt.HasText(gone) {
				t.Fatalf("%v: empty canvas must not render Welcome action %q", size, gone)
			}
		}
		hint, ok := tt.Find(emptyStateHint(i18n.LangZH))
		if !ok {
			t.Fatalf("%v: missing empty-canvas hint; texts=%v", size, tt.Texts())
		}
		if hint.X < 0 || hint.X+hint.W > float32(size[0]) ||
			math.Abs(float64(hint.X+hint.W/2-float32(size[0])/2)) > 1 {
			t.Fatalf("%v: hint not centered inside window: %+v", size, hint)
		}
		if size[0] == 1120 {
			brandRect, okBrand := tt.Find("aicsiy")
			if !okBrand || brandRect.X > 80 || brandRect.Y > 40 {
				t.Fatalf("brand pill not in top-left corner: ok=%v %+v", okBrand, brandRect)
			}
			tt.ClickAt(brandRect.X+brandRect.W*0.5, brandRect.Y+brandRect.H*0.5)
			if host.openFileCalled != 1 {
				t.Fatalf("expected clicking top-left brand pill to open file dialog, got %d", host.openFileCalled)
			}
		}
	}
}

// TestWelcomeStaticAmbientSilkAndNoSwitchFlash verifies that:
//  1. BgAmbient ("氛围流光") on the Welcome screen renders an opaque, softly diffused color wash
//     with darkroom text contrast.
//  2. Switching from one image to a still-loading image in BgAmbient holds the previous photo's
//     ambient aura (or uses the cached filmstrip thumbnail) and NEVER flashes back to the Welcome backdrop.
func TestWelcomeStaticAmbientSilkAndNoSwitchFlash(t *testing.T) {
	// 1. Static Welcome ambient wash
	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	st.BgStyle = app.BgAmbient
	uiAmb := NewAppUI(st)
	ttAmb := myui.NewTester(uiAmb.View, 960, 620)
	ttAmb.Frame()
	ambImg := ttAmb.Image()

	outsideBar := func(x, y int) bool {
		return x <= 236 || x >= 724 || y <= 170 || y >= 470
	}
	lumaAt := func(x, y int) float64 {
		px := pixelNRGBA(ambImg, x, y)
		return (0.2126*float64(px.R) + 0.7152*float64(px.G) + 0.0722*float64(px.B)) / 255.0
	}
	const stepX, stepY = 16, 12
	minLuma, maxLuma := 1.0, 0.0
	for y := 70; y < 560; y += stepY {
		for x := 40; x < 920; x += stepX {
			if !outsideBar(x, y) {
				continue
			}
			px := pixelNRGBA(ambImg, x, y)
			if px.A != 255 {
				t.Fatalf("expected opaque static ambient backdrop at (%d,%d), got %v", x, y, px)
			}
			luma := lumaAt(x, y)
			minLuma, maxLuma = min(minLuma, luma), max(maxLuma, luma)
			for _, neighbor := range [2]image.Point{{X: x + stepX, Y: y}, {X: x, Y: y + stepY}} {
				if neighbor.X >= 920 || neighbor.Y >= 560 || !outsideBar(neighbor.X, neighbor.Y) {
					continue
				}
				if jump := math.Abs(lumaAt(neighbor.X, neighbor.Y) - luma); jump > 0.018 {
					t.Fatalf("expected a smooth ambient wash at (%d,%d) to %v, got luminance step %.3f", x, y, neighbor, jump)
				}
			}
		}
	}
	if span := maxLuma - minLuma; span < 0.035 || span > 0.24 {
		t.Fatalf("expected subtle ambient luminance variation, got span=%.3f (min=%.3f max=%.3f)", span, minLuma, maxLuma)
	}
	if maxLuma > 0.30 {
		t.Fatalf("static ambient backdrop too bright for darkroom text legibility: maxLuma=%.3f", maxLuma)
	}

	stDark := app.NewState(&fakeHost{})
	stDark.Lang = i18n.LangZH
	stDark.BgStyle = app.BgDarkroom
	uiDark := NewAppUI(stDark)
	ttDark := myui.NewTester(uiDark.View, 960, 620)
	ttDark.Frame()
	darkImg := ttDark.Image()

	chromaMean := func(im *image.RGBA) float64 {
		var sum float64
		var n int
		for y := 80; y < 540; y += 20 {
			for x := 80; x < 880; x += 24 {
				if !outsideBar(x, y) {
					continue
				}
				px := pixelNRGBA(im, x, y)
				mx := max(max(int(px.R), int(px.G)), int(px.B))
				mn := min(min(int(px.R), int(px.G)), int(px.B))
				sum += float64(mx - mn)
				n++
			}
		}
		return sum / float64(n)
	}
	if ambC, darkC := chromaMean(ambImg), chromaMean(darkImg); ambC <= darkC+1.5 || ambC >= 16.0 {
		t.Fatalf("expected restrained atmospheric chroma on Welcome BgAmbient vs achromatic BgDarkroom: amb=%.1f dark=%.1f", ambC, darkC)
	}

	// 2. Switching from a warm red-orange photo to a still-loading next photo must NEVER flash Welcome backdrop!
	dir := t.TempDir()
	pathA := filepath.Join(dir, "photoA.png")
	pathB := filepath.Join(dir, "photoB.png")
	if err := os.WriteFile(pathA, []byte{1}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pathB, []byte{1}, 0o644); err != nil {
		t.Fatal(err)
	}
	warmImg := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			warmImg.SetNRGBA(x, y, color.NRGBA{R: 230, G: 70, B: 20, A: 255})
		}
	}
	warmAsset := decoder.AssetFromImage(pathA, decoder.FormatPNG, "PNG", 1024, warmImg)

	blockNext := make(chan struct{})
	defer close(blockNext)
	readyA := make(chan struct{}, 1)
	stSwitch := app.NewState(&fakeHost{})
	stSwitch.BgStyle = app.BgAmbient
	stSwitch.Cache = cache.NewRingCache(1, 1, func(ctx context.Context, p string) (*decoder.Asset, error) {
		if p == pathA {
			return warmAsset, nil
		}
		select {
		case <-blockNext:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return warmAsset, nil
	}, func(p string) {
		if p == pathA {
			select {
			case readyA <- struct{}{}:
			default:
			}
		}
	})
	stSwitch.OpenPaths([]string{pathA, pathB})
	<-readyA

	uiSw := NewAppUI(stSwitch)
	ttSw := myui.NewTester(uiSw.View, 640, 400)
	ttSw.Frame()
	if uiSw.stage.ambientBmp == nil {
		t.Fatal("expected photoA warm ambient aura to be cached")
	}

	stSwitch.NextImage()
	ttSw.Frame()
	loadingImg := ttSw.Image()
	bgPx := pixelNRGBA(loadingImg, 24, 120)
	if int(bgPx.R) <= int(bgPx.B)+15 {
		t.Fatalf("switching to loading photo flashed cool Welcome backdrop instead of holding previous warm aura: px=%v", bgPx)
	}
}

func TestSettingsResponsiveExportSegments(t *testing.T) {
	for _, lc := range []struct {
		name string
		lang i18n.Lang
	}{
		{"zh", i18n.LangZH},
		{"en", i18n.LangEN},
	} {
		for _, tc := range []struct {
			width, height int
		}{
			{960, 680},
			{760, 520},
			{640, 480},
			{540, 420},
		} {
			t.Run(fmt.Sprintf("%s_%dx%d", lc.name, tc.width, tc.height), func(t *testing.T) {
				st := app.NewState(&fakeHost{})
				st.Lang = lc.lang
				st.SettingsOpen = true
				st.SettingsCat = app.SettingsExport
				uiApp := NewAppUI(st)
				tr := uiApp.tr()
				tt := myui.NewTester(uiApp.View, tc.width, tc.height)
				tt.Frame()
				tt.Advance(150 * time.Millisecond)
				tt.Frame()

				find := func(label string) myui.Rect {
					t.Helper()
					r, ok := tt.Find(label)
					if !ok {
						t.Fatalf("missing %q", label)
					}
					return r
				}
				panel := find(tr.SettingsTitle)
				if panel.W != float32(tc.width) || panel.H != float32(tc.height) || panel.X != 0 || panel.Y != 0 {
					t.Fatalf("expected full-window Settings bounds %dx%d, got %+v", tc.width, tc.height, panel)
				}
				title := find(tr.SetExportFmtTitle)
				row1Labels := []string{tr.ExportFmtAuto, "PNG", "JPEG", "WebP"}
				row2Labels := []string{"AVIF", "JXL", "HEIC"}
				cardRight := float32(tc.width) - 16
				row1 := make([]myui.Rect, len(row1Labels))
				for i, label := range row1Labels {
					option := find(label)
					row1[i] = option
					if option.W <= 0 || option.X+option.W > cardRight-settingsRowPadX+1 {
						t.Fatalf("row 1 format %q exceeds settings section right edge %.1f: %+v", label, cardRight-settingsRowPadX, option)
					}
					if i == 0 {
						if option.Y < title.Y+title.H {
							t.Fatalf("expected 2-row format chip grid stacked cleanly below title: title=%+v option=%+v", title, option)
						}
						if lc.lang == i18n.LangZH && option.W < 60 {
							t.Fatalf("expected %q chip to have comfortable width (>=60px), got %+v", label, option)
						}
					} else {
						if math.Abs(float64(option.Y-row1[0].Y)) > 1.0 {
							t.Fatalf("row 1 format %q Y misaligned: got %.1f want %.1f", label, option.Y, row1[0].Y)
						}
						if option.X < row1[i-1].X+row1[i-1].W {
							t.Fatalf("row 1 format %q overlaps previous element: prev=%+v option=%+v", label, row1[i-1], option)
						}
					}
				}
				row2 := make([]myui.Rect, len(row2Labels))
				for i, label := range row2Labels {
					option := find(label)
					row2[i] = option
					if option.W <= 0 || option.X+option.W > cardRight-16 {
						t.Fatalf("row 2 format %q exceeds settings card inner right edge %.1f: %+v", label, cardRight-16, option)
					}
					if option.Y < row1[0].Y+row1[0].H {
						t.Fatalf("row 2 format %q does not sit below row 1: row1=%+v option=%+v", label, row1[0], option)
					}
					if i > 0 {
						if math.Abs(float64(option.Y-row2[0].Y)) > 1.0 {
							t.Fatalf("row 2 format %q Y misaligned: got %.1f want %.1f", label, option.Y, row2[0].Y)
						}
						if option.X < row2[i-1].X+row2[i-1].W {
							t.Fatalf("row 2 format %q overlaps previous element: prev=%+v option=%+v", label, row2[i-1], option)
						}
					}
					if math.Abs(float64(option.X-row1[i].X)) > 1.5 || math.Abs(float64(option.W-row1[i].W)) > 1.5 {
						t.Fatalf("row 2 col %d (%q) not aligned with row 1 col %d: row1=%+v row2=%+v", i, label, i, row1[i], option)
					}
				}
				dumpNarrowLayout(t, tt, fmt.Sprintf("export_%s_%dx%d.png", lc.name, tc.width, tc.height))
			})
		}
	}
}

func TestStudioDarkroomBackgroundModes(t *testing.T) {
	// 1. BgDarkroom strict achromatic neutrality & smooth radial falloff
	stDark := app.NewState(&fakeHost{})
	stDark.Lang = i18n.LangZH
	stDark.BgStyle = app.BgDarkroom
	uiDark := NewAppUI(stDark)
	ttDark := myui.NewTester(uiDark.View, 960, 620)
	ttDark.Frame()
	darkImg := ttDark.Image()
	for y := 80; y < 540; y += 24 {
		for x := 40; x < 920; x += 24 {
			if x > 236 && x < 724 && y > 170 && y < 470 {
				continue
			}
			px := pixelNRGBA(darkImg, x, y)
			if absInt(int(px.R)-int(px.B)) > 3 || absInt(int(px.R)-int(px.G)) > 3 {
				t.Fatalf("BgDarkroom not achromatic at (%d,%d): RGBA=%v", x, y, px)
			}
		}
	}
	centerDark := pixelNRGBA(darkImg, 480, 210)
	cornerDark := pixelNRGBA(darkImg, 24, 590)
	if centerDark.B < cornerDark.B {
		t.Fatalf("expected smooth radial darkroom falloff center >= corner: center=%v corner=%v", centerDark, cornerDark)
	}

	// 2. BgAmbient Oklab perceptual restraint (split sky/grass) + 260ms crossfade + Quick Edit neutralization
	dir := t.TempDir()
	splitPath := filepath.Join(dir, "01_split_sky_grass.png")
	warmPath := filepath.Join(dir, "02_warm_sunset.png")
	if err := os.WriteFile(splitPath, []byte{1}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(warmPath, []byte{1}, 0o644); err != nil {
		t.Fatal(err)
	}
	splitRaw := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	warmRaw := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			if y < 32 {
				splitRaw.SetNRGBA(x, y, color.NRGBA{R: 50, G: 135, B: 235, A: 255})
			} else {
				splitRaw.SetNRGBA(x, y, color.NRGBA{R: 45, G: 185, B: 45, A: 255})
			}
			warmRaw.SetNRGBA(x, y, color.NRGBA{R: 235, G: 95, B: 30, A: 255})
		}
	}
	splitAsset := decoder.AssetFromImage(splitPath, decoder.FormatPNG, "PNG", 1024, splitRaw)
	warmAsset := decoder.AssetFromImage(warmPath, decoder.FormatPNG, "PNG", 1024, warmRaw)

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangZH
	st.BgStyle = app.BgAmbient
	st.Cache = cache.NewRingCache(2, 1, func(_ context.Context, p string) (*decoder.Asset, error) {
		if p == splitPath {
			return splitAsset, nil
		}
		return warmAsset, nil
	}, nil)
	if !st.OpenPaths([]string{splitPath, warmPath}) {
		t.Fatal("failed to open test paths")
	}
	waitReady(t, st)

	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 960, 620)
	tt.Frame()
	splitImg := tt.Image()
	topMargin := pixelNRGBA(splitImg, 24, 150)
	midMargin := pixelNRGBA(splitImg, 24, 310)
	botMargin := pixelNRGBA(splitImg, 24, 470)
	if absInt(int(topMargin.G)-int(botMargin.G)) > 24 || absInt(int(midMargin.B)-int(botMargin.B)) > 24 {
		t.Fatalf("expected wide diffused Oklab ambient margin without sharp horizon jump: top=%v mid=%v bot=%v", topMargin, midMargin, botMargin)
	}
	for _, px := range []color.NRGBA{topMargin, midMargin, botMargin} {
		cSpan := max(max(int(px.R), int(px.G)), int(px.B)) - min(min(int(px.R), int(px.G)), int(px.B))
		if cSpan > 48 {
			t.Fatalf("expected bounded Oklab ambient chroma <= 48, got span=%d px=%v", cSpan, px)
		}
	}

	// Switch to warm sunset photo and check 260ms crossfade progression
	st.NextImage()
	waitReady(t, st)
	tt.Frame()
	atStart := pixelNRGBA(tt.Image(), 24, 240)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	atMid := pixelNRGBA(tt.Image(), 24, 240)
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	atEnd := pixelNRGBA(tt.Image(), 24, 240)
	if !(atStart.R < atMid.R && atMid.R < atEnd.R) || int(atEnd.R) <= int(atEnd.B)+10 {
		t.Fatalf("expected smooth 260ms crossfade toward warm aura: start=%v mid=%v end=%v", atStart, atMid, atEnd)
	}

	// Quick Edit mode attenuates ambient chroma (~68% toward neutral #18181A)
	spanBefore := max(max(int(atEnd.R), int(atEnd.G)), int(atEnd.B)) - min(min(int(atEnd.R), int(atEnd.G)), int(atEnd.B))
	st.EnterQuickEdit(false)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	qePx := pixelNRGBA(tt.Image(), 24, 240)
	spanQE := max(max(int(qePx.R), int(qePx.G)), int(qePx.B)) - min(min(int(qePx.R), int(qePx.G)), int(qePx.B))
	if spanQE >= spanBefore {
		t.Fatalf("expected Quick Edit to attenuate ambient chroma: before=%d (%v) after=%d (%v)", spanBefore, atEnd, spanQE, qePx)
	}
	st.ExitQuickEdit()
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	// 3. Pure Canvas fades smoothly to deep obsidian (#0A0A0C) in BgAmbient
	st.PureCanvas = true
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	pureAmb := pixelNRGBA(tt.Image(), 24, 240)
	if pureAmb.R > 16 || pureAmb.G > 16 || pureAmb.B > 16 || absInt(int(pureAmb.R)-int(pureAmb.B)) > 3 {
		t.Fatalf("expected Pure Canvas obsidian in BgAmbient, got %v", pureAmb)
	}

	// 4. BgMica uniform root veil (Welcome == Photo) & Pure Canvas obsidian in BgMica
	stMica := app.NewState(&fakeHost{})
	stMica.BgStyle = app.BgMica
	uiMica := NewAppUI(stMica)
	ttMica := myui.NewTester(uiMica.View, 960, 620)
	ttMica.SetVibrancy(true)
	ttMica.Frame()
	welcomeVeil := uiMica.activeRootVeil()
	welcomeMicaPx := pixelNRGBA(ttMica.Image(), 24, 240)

	stMica.Cache = cache.NewRingCache(1, 1, func(_ context.Context, _ string) (*decoder.Asset, error) {
		return warmAsset, nil
	}, nil)
	stMica.OpenPaths([]string{warmPath})
	waitReady(t, stMica)
	ttMica.Frame()
	photoVeil := uiMica.activeRootVeil()
	photoMicaPx := pixelNRGBA(ttMica.Image(), 24, 240)
	if math.Abs(float64(welcomeVeil-photoVeil)) > 1e-4 || welcomeMicaPx.A != photoMicaPx.A {
		t.Fatalf("expected uniform BgMica root veil across Welcome & photo: welcome=%.3f (%v) photo=%.3f (%v)",
			welcomeVeil, welcomeMicaPx, photoVeil, photoMicaPx)
	}

	stMica.PureCanvas = true
	ttMica.Frame()
	ttMica.Advance(250 * time.Millisecond)
	ttMica.Frame()
	pureMica := pixelNRGBA(ttMica.Image(), 24, 240)
	if pureMica.R > 16 || pureMica.G > 16 || pureMica.B > 16 || absInt(int(pureMica.R)-int(pureMica.B)) > 3 || pureMica.A != 255 {
		t.Fatalf("expected Pure Canvas opaque obsidian in BgMica, got %v", pureMica)
	}
}
