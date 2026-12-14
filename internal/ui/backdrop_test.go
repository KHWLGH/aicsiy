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

// TestThemeModesDarkLightSystemAndPureCanvas verifies:
//  1. ThemeDark renders strict achromatic deep charcoal (#18181A) and dark Pure Canvas (#121214).
//  2. ThemeLight renders soft neutral daylight (#F3F3F5), crisp white sidebar card (#FFFFFF),
//     light Pure Canvas (#EFEFF2), and WCAG-contrasting dark text & deep accent.
//  3. ThemeSystem dynamically follows State.SetSystemDark(true/false) and notifies WindowHost.
func TestThemeModesDarkLightSystemAndPureCanvas(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "sample.png")
	if err := os.WriteFile(imgPath, []byte{1}, 0o644); err != nil {
		t.Fatal(err)
	}
	raw := image.NewNRGBA(image.Rect(0, 0, 128, 96))
	for y := 0; y < 96; y++ {
		for x := 0; x < 128; x++ {
			raw.SetNRGBA(x, y, color.NRGBA{R: 64, G: 120, B: 196, A: 255})
		}
	}
	asset := decoder.AssetFromImage(imgPath, decoder.FormatPNG, "PNG", 1024, raw)

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	st.Cache = cache.NewRingCache(2, 1, func(_ context.Context, _ string) (*decoder.Asset, error) {
		return asset, nil
	}, nil)
	if !st.OpenPaths([]string{imgPath}) {
		t.Fatal("failed to open sample image")
	}
	waitReady(t, st)

	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 960, 620)

	// 1. Dark theme: neutral deep charcoal floor (#18181A) + elevated dark sidebar card (#202023)
	st.SetThemeMode(app.ThemeDark)
	st.SidebarOpen = true
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	darkImg := tt.Image()
	darkFloor := pixelNRGBA(darkImg, 8, 60)
	if darkFloor.A != 255 || absInt(int(darkFloor.R)-0x18) > 3 || absInt(int(darkFloor.G)-0x18) > 3 || absInt(int(darkFloor.B)-0x1A) > 3 {
		t.Fatalf("expected ThemeDark floor ~#18181A, got %v", darkFloor)
	}
	darkCard := pixelNRGBA(darkImg, 960-160, 560)
	if darkCard.R <= darkFloor.R+3 || darkCard.R > 42 {
		t.Fatalf("expected ThemeDark floating card ~#202023 slightly lifted above floor %v, got %v", darkFloor, darkCard)
	}

	// Dark Pure Canvas follows dark theme (#121214)
	st.PureCanvas = true
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	pureDark := pixelNRGBA(tt.Image(), 8, 60)
	if pureDark.A != 255 || pureDark.R > 26 || pureDark.G > 26 || pureDark.B > 28 {
		t.Fatalf("expected Dark Pure Canvas floor ~#121214, got %v", pureDark)
	}
	st.PureCanvas = false

	// 2. Light theme: soft neutral daylight floor (#F3F3F5) + pure white sidebar card (#FFFFFF)
	st.SetThemeMode(app.ThemeLight)
	if host.themeMode != app.ThemeLight || host.themeDark {
		t.Fatalf("expected host.SetWindowTheme(ThemeLight, false), got mode=%v dark=%v", host.themeMode, host.themeDark)
	}
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	lightImg := tt.Image()
	lightFloor := pixelNRGBA(lightImg, 8, 60)
	if lightFloor.A != 255 || absInt(int(lightFloor.R)-0xF3) > 3 || absInt(int(lightFloor.G)-0xF3) > 3 || absInt(int(lightFloor.B)-0xF5) > 3 {
		t.Fatalf("expected ThemeLight floor ~#F3F3F5, got %v", lightFloor)
	}
	lightCard := pixelNRGBA(lightImg, 960-160, 560)
	if lightCard.R < 250 || lightCard.G < 250 || lightCard.B < 250 {
		t.Fatalf("expected ThemeLight floating card pure white #FFFFFF, got %v", lightCard)
	}
	if uiApp.theme.Inverse.R < 245 || uiApp.theme.InverseText.R > 48 {
		t.Fatalf("expected Light theme tooltips to use crisp white surface & dark text, got Inverse=%+v InverseText=%+v",
			uiApp.theme.Inverse, uiApp.theme.InverseText)
	}
	// Primary text & accent contrast in Light theme must meet WCAG AA
	if cr := wcagContrast(color.NRGBA{R: ColorTextPrimary.R, G: ColorTextPrimary.G, B: ColorTextPrimary.B, A: 255}, lightCard); cr < 7.0 {
		t.Fatalf("ThemeLight primary text contrast too low: %.2f", cr)
	}
	if cr := wcagContrast(color.NRGBA{R: ColorAccentBtnBg.R, G: ColorAccentBtnBg.G, B: ColorAccentBtnBg.B, A: 255}, color.NRGBA{R: ColorAccentText.R, G: ColorAccentText.G, B: ColorAccentText.B, A: 255}); cr < 4.5 {
		t.Fatalf("ThemeLight accent button contrast %.2f < 4.5 (bg=%v fg=%v)", cr, ColorAccentBtnBg, ColorAccentText)
	}

	// Light Pure Canvas follows light theme (#EFEFF2)
	st.PureCanvas = true
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	pureLight := pixelNRGBA(tt.Image(), 8, 60)
	if pureLight.A != 255 || pureLight.R < 230 || pureLight.G < 230 || pureLight.B < 234 {
		t.Fatalf("expected Light Pure Canvas floor ~#EFEFF2, got %v", pureLight)
	}
	st.PureCanvas = false

	// 3. Follow System tracks SystemDark live
	st.SetThemeMode(app.ThemeSystem)
	st.SetSystemDark(false)
	tt.Frame()
	if IsDarkTheme || host.themeDark {
		t.Fatalf("expected ThemeSystem with SystemDark=false to apply Light theme")
	}
	st.SetSystemDark(true)
	tt.Frame()
	if !IsDarkTheme || !host.themeDark {
		t.Fatalf("expected ThemeSystem with SystemDark=true to apply Dark theme")
	}
}
