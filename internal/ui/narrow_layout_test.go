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
	"aicsiy/internal/decoder"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

func TestNarrowWindowZeroOverlapAndZeroOverflow(t *testing.T) {
	dir := t.TempDir()
	paths := make([]string, 28)
	for i := range paths {
		paths[i] = filepath.Join(dir, fmt.Sprintf("%02d-a-long-photograph-filename-for-middle-truncation.png", i))
		writeTestPNG(t, paths[i], 600, 820, color.RGBA{R: 52, G: 98, B: 144, A: 255})
	}

	for _, size := range []struct{ w, h int }{{760, 520}, {640, 480}, {1280, 800}} {
		for _, locale := range []struct {
			name string
			lang i18n.Lang
		}{{"ZH", i18n.LangZH}, {"EN", i18n.LangEN}} {
			wide := size.w == 1280
			if wide && (os.Getenv("AICSIY_DUMP_NARROW_SHOTS") == "" || locale.lang != i18n.LangZH) {
				continue
			}
			t.Run(fmt.Sprintf("%dx%d/%s", size.w, size.h, locale.name), func(t *testing.T) {
				st := app.NewState(&fakeHost{})
				st.Lang = locale.lang
				st.Settings.ShowFilmstrip = true
				st.Settings.ShowMinimap = true
				uiApp := NewAppUI(st)
				tr := uiApp.tr()
				var photo myui.Rect
				drawPhoto := uiApp.drawImageHook
				uiApp.drawImageHook = func(p *myui.Painter, canvas, dst myui.Rect, asset *decoder.Asset) {
					photo = dst
					drawPhoto(p, canvas, dst, asset)
				}
				tt := myui.NewTester(uiApp.View, size.w, size.h)
				settle := func() {
					tt.Frame()
					tt.Advance(240 * time.Millisecond)
					tt.Frame()
				}
				find := func(label string) myui.Rect {
					t.Helper()
					r, ok := tt.Find(label)
					if !ok {
						t.Fatalf("missing %q", label)
					}
					return r
				}
				group := func(padX, height float32, labels ...string) myui.Rect {
					t.Helper()
					r := find(labels[0])
					left, right := r.X, r.X+r.W
					for _, label := range labels[1:] {
						child := find(label)
						left, right = min(left, child.X), max(right, child.X+child.W)
					}
					return myui.Rect{X: left - padX, Y: r.Y + (r.H-height)/2, W: right - left + 2*padX, H: height}
				}
				click := func(label string) {
					t.Helper()
					if err := tt.Click(label); err != nil {
						t.Fatalf("click %q: %v", label, err)
					}
					settle()
				}
				dump := func(name string) {
					t.Helper()
					if locale.lang != i18n.LangZH || (size.w == 640 && name != "crop" && name != "adjust") {
						return
					}
					prefix := "narrow"
					if wide {
						prefix = "wide"
					}
					dumpNarrowLayout(t, tt, fmt.Sprintf("%s_%d_%s.png", prefix, size.w, name))
				}
				win := myui.Rect{W: float32(size.w), H: float32(size.h)}
				windowControls := func() myui.Rect { return group(5, 36, tr.WinMinimize, tr.WinClose) }

				if !wide {
					for _, bg := range []app.BgStyle{app.BgAmbient, app.BgDarkroom} {
						st.SetBgStyle(bg)
						settle()
						brand := find("aicsiy")
						utility := group(6, 36, uiApp.tipSC(tr.NewWindowTip, app.ShortcutNewWindow), uiApp.tipSC(tr.SettingsTip, app.ShortcutSettings))
						welcome := group(6, 54, tr.WelcomeOpenBtn, tr.OpenFolderBtn, tr.PasteBtn)
						assertNarrowDistinct(t, win, brand, utility, windowControls(), welcome)
						if math.Abs(float64(welcome.X+welcome.W/2-win.W/2)) > 0.5 {
							t.Fatalf("welcome actions off-center: %+v", welcome)
						}
						if bg == app.BgAmbient {
							dump("welcome_ambient")
						}
					}
				}

				if !st.OpenPaths(paths) {
					t.Fatal("could not open the photo playlist")
				}
				st.JumpTo(len(paths) - 1)
				waitReady(t, st)
				st.Viewport.FitMode, st.Viewport.Scale = false, 3
				st.SetBgStyle(app.BgAmbient)
				for _, open := range []bool{false, true} {
					st.SidebarOpen = open
					settle()
					stage := myui.Rect{W: st.StageW, H: win.H}
					if open && math.Abs(float64(stage.W-(win.W-responsiveDrawerWidth(win.W)))) > 0.5 {
						t.Fatalf("incorrect stage width with drawer open: %.1f", stage.W)
					}
					title := find(st.Playlist.Current())
					gal := find(uiApp.tipSC(tr.MenuGallery, app.ShortcutGallery))
					titlePill := myui.Rect{
						X: gal.X - 4,
						Y: title.Y,
						W: (title.X + title.W) - (gal.X - 4),
						H: title.H,
					}
					if _, hasHome := tt.Find(tr.BackToHome); hasHome {
						t.Fatalf("Inspect mode must omit standalone top-home-btn")
					}
					editBtn := find(tr.Edit)
					if stage.W < 520 && (math.Abs(float64(editBtn.W-28)) > 0.5 || math.Abs(float64(editBtn.H-28)) > 0.5) {
						t.Fatalf("expected btn-edit to collapse to 28x28 icon-only when stageW=%.1f < 520, got %+v", stage.W, editBtn)
					}
					infoBtn := find(uiApp.tipSC(tr.InspectorTip, app.ShortcutInspector))
					action := group(5, 36, tr.Edit, uiApp.tipSC(tr.InspectorTip, app.ShortcutInspector), uiApp.tipSC(tr.SettingsTip, app.ShortcutSettings))
					if infoBtn.X < editBtn.X+editBtn.W-0.5 {
						t.Fatalf("expected toggle-info after btn-edit inside action-pill: edit=%+v info=%+v", editBtn, infoBtn)
					}
					assertNarrowDistinct(t, stage, titlePill, action)
					assertNarrowDistinct(t, win, titlePill, action, windowControls())
					if open {
						label := find(tr.InspectorTitle)
						assertNarrowDistinct(t, win, titlePill, action, label, windowControls())
						if math.Abs(float64(label.Y+label.H/2-30)) > 1 {
							t.Fatalf("inspector title is off the top bar centerline: %+v", label)
						}
					}
					dockH := bottomDockHeight
					if stage.W < 420 {
						dockH = bottomDockCompactH
					}
					dock := group(bottomDockPadding, dockH, uiApp.tipSC(tr.PrevImageTip, app.ShortcutPrevImage), uiApp.tipSC(tr.FilmstripTip, app.ShortcutFilmstrip))
					first := len(paths) - filmstripVisibleCount(stage.W, len(paths)) + 1
					strip := group(8, 48, fmt.Sprintf("Thumb %d", first), fmt.Sprintf("Thumb %d", len(paths)))
					assertNarrowDistinct(t, stage, dock, strip, find(tr.SetMinimapTitle))
					if open {
						if wide {
							dump("inspect")
						} else {
							dump("inspect_sidebar")
						}
					}
				}

				st.Viewport.Fit()
				st.SetEditTab(app.EditTabAdjust)
				settle()
				stage := myui.Rect{W: st.StageW, H: win.H}
				checkEditTop := func() myui.Rect {
					t.Helper()
					pad := float32(6)
					if stage.W < 620 {
						pad = 5
					}
					pct := st.Viewport.Percent(stage.W, stage.H, 600, 820, st.ActiveInsets())
					right := group(pad, 36, fmt.Sprintf("%d%%", pct), uiApp.tipSC(tr.SettingsTip, app.ShortcutSettings))
					title := find(st.Playlist.Current())
					assertNarrowDistinct(t, stage, find(tr.BackToInspect), title, right)
					assertNarrowDistinct(t, win, title, right, windowControls())
					return find(tr.Undo)
				}
				undo := checkEditTop()
				adjust := group(8, 40, uiApp.tipSC(tr.PrevImageTip, app.ShortcutPrevImage), tr.PasteRecipeBtn)
				assertNarrowDistinct(t, stage, adjust)
				dump("adjust")
				click(tr.CompareTool)
				if !uiApp.Recipe.SplitCompare {
					t.Fatal("adjust compare control did not toggle")
				}
				click(tr.CropTool)
				if got := checkEditTop(); got != undo {
					t.Fatalf("Undo moved when switching to Crop: %+v to %+v", undo, got)
				}
				dial := find("Straighten Dial")
				if math.Abs(float64(dial.X+dial.W/2-stage.W/2)) > 0.5 || math.Abs(float64(dial.Y+dial.H-stage.H)) > 0.5 {
					t.Fatalf("dial is off-center or above the stage bottom: %+v in %+v", dial, stage)
				}
				if !wide {
					tools := group(0, 36, tr.RotateCCW, tr.ApplyCropBtn)
					tools.X -= 5 // The transform capsule starts 5px before its first button.
					tools.W += 5 // Apply Crop is its own capsule and defines the right edge.
					assertNarrowDistinct(t, stage, dial, tools, photo)
					if math.Abs(float64(tools.X+tools.W/2-stage.W/2)) > 0.5 {
						t.Fatalf("crop tools off-center: %+v in %+v", tools, stage)
					}
				}
				dump("crop")
				if wide {
					return
				}
				click(tr.AnnotateTool)
				if got := checkEditTop(); got != undo {
					t.Fatalf("Undo moved when switching to Annotate: %+v to %+v", undo, got)
				}
				tools := []string{tr.ToolSelect, tr.ToolArrow, tr.ToolLine, tr.ToolBox, tr.ToolEllipse, tr.ToolPen, tr.ToolMarker, tr.ToolStep, tr.ToolText, tr.ToolMosaic, tr.ToolEraser}
				pad, height := float32(8), float32(40)
				if stage.W < 440 {
					pad, height = 6, 36
				}
				ann := group(pad, height, tools...)
				assertNarrowDistinct(t, stage, ann)
				var buttons []myui.Rect
				for _, label := range tools {
					buttons = append(buttons, find(label))
				}
				assertNarrowDistinct(t, ann, buttons...)
				dump("annotate")

				st.SettingsOpen = true
				settle()
				panel := find(tr.SettingsTitle)
				assertNarrowDistinct(t, win, panel)
				rail := []myui.Rect{find(tr.CatGeneral), find(tr.CatAppearance), find(tr.CatViewing), find(tr.CatExport), find(tr.CatShortcuts), find(tr.CatAbout)}
				assertNarrowDistinct(t, panel, rail...)
				for _, page := range []struct {
					label string
					cat   app.SettingsCat
					items []string
				}{
					{tr.CatGeneral, app.SettingsGeneral, []string{tr.SetLangTitle, tr.SetOpenTargetTitle, tr.SetPinTitle}},
					{tr.CatAppearance, app.SettingsAppearance, []string{tr.BgMica, tr.SetGlassModeTitle}},
					{tr.CatViewing, app.SettingsViewing, []string{tr.SetOpenViewTitle, tr.SetAutoHideChromeTitle, tr.SetDefZoomTitle}},
					{tr.CatExport, app.SettingsExport, []string{tr.SetExportFmtTitle, "PNG", "JPEG", "WebP", "AVIF", "JXL", "HEIC"}},
					{tr.CatShortcuts, app.SettingsShortcuts, []string{tr.ScSearchHint, tr.ScResetAllBtn}},
					{tr.CatAbout, app.SettingsAbout, []string{app.VersionTag, tr.AboutCheckUpdateBtn}},
				} {
					click(page.label)
					if st.SettingsCat != page.cat {
						t.Fatalf("settings rail did not switch to %q", page.label)
					}
					items := append([]myui.Rect(nil), rail...)
					for _, label := range page.items {
						items = append(items, find(label))
					}
					assertNarrowDistinct(t, panel, items...)
					if page.cat == app.SettingsAppearance {
						dump("settings")
					}
				}
			})
		}
	}
}

func assertNarrowDistinct(t *testing.T, bounds myui.Rect, rects ...myui.Rect) {
	t.Helper()
	const tolerance = 0.05
	for i, r := range rects {
		if r.W <= 0 || r.H <= 0 || r.X < bounds.X-tolerance || r.Y < bounds.Y-tolerance || r.X+r.W > bounds.X+bounds.W+tolerance || r.Y+r.H > bounds.Y+bounds.H+tolerance {
			t.Errorf("element %+v exceeds bounds %+v", r, bounds)
		}
		for _, other := range rects[:i] {
			overlapW := min(r.X+r.W, other.X+other.W) - max(r.X, other.X)
			overlapH := min(r.Y+r.H, other.Y+other.H) - max(r.Y, other.Y)
			if overlapW > tolerance && overlapH > tolerance {
				t.Errorf("element %+v overlaps %+v", r, other)
			}
		}
	}
}

func dumpNarrowLayout(t *testing.T, tt *myui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("AICSIY_DUMP_NARROW_SHOTS")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
