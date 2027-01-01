//go:build ignore

// gen_screenshots renders the aicsiy documentation screenshots completely headlessly
// via Direct3D 11 offscreen rendering and MyGo's interactive tester for scrolled settings —
// never opening a visible window, never stealing foreground focus, and never moving the cursor.
//
// Usage:
//
//	go run -modfile build/go.hdr.mod -tags aicsiy_precompiled_shaders ./scripts/gen_screenshots.go -out <dir>
package main

import (
	"archive/zip"
	"context"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/editor"
	"aicsiy/internal/i18n"
	appUI "aicsiy/internal/ui"
	"aicsiy/resources"

	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/plugins/render"
	"github.com/egoist/mygo/ui"
)

const (
	shotWidth    = 2560
	shotHeight   = 1600
	shotScale    = float32(2.0) // 1280x800 DIPs @ 200% Retina scaling
	shotFPS      = 30.0
	warmupFrames = 6
	settleFrames = 20 // ~667ms virtual timeline per scene so 120-260ms UI animations settle
)

// headlessHost implements app.WindowHost without creating an OS window or touching %APPDATA%.
type headlessHost struct {
	mu             sync.Mutex
	pending        []func()
	updateCount    atomic.Uint64
	lastUpdateNano atomic.Int64
}

func (h *headlessHost) Minimize()                                     {}
func (h *headlessHost) ToggleMaximize()                               {}
func (h *headlessHost) IsMaximized() bool                             { return false }
func (h *headlessHost) Close()                                        {}
func (h *headlessHost) SetAlwaysOnTop(bool)                           {}
func (h *headlessHost) SetTitle(string)                               {}
func (h *headlessHost) OpenFileDialog(func([]string))                 {}
func (h *headlessHost) OpenFolderDialog(func(string))                 {}
func (h *headlessHost) SaveFileDialog(string, func(string))           {}
func (h *headlessHost) WriteClipboardImage([]byte) error              { return nil }
func (h *headlessHost) ReadClipboardImageOrFiles() ([]byte, []string) { return nil, nil }
func (h *headlessHost) ShowInFolder(string)                           {}
func (h *headlessHost) TrashFile(string) error                        { return nil }
func (h *headlessHost) ToggleFullScreen()                             {}
func (h *headlessHost) IsFullScreen() bool                            { return false }
func (h *headlessHost) SetWindowTheme(app.ThemeMode, bool)            {}
func (h *headlessHost) IsFileAssociated() bool                        { return false }
func (h *headlessHost) RegisterFileAssociations() error               { return nil }
func (h *headlessHost) UnregisterFileAssociations() error             { return nil }
func (h *headlessHost) SpawnNewWindow(...string) error                { return nil }

func (h *headlessHost) Update(fn func()) {
	if fn != nil {
		h.mu.Lock()
		h.pending = append(h.pending, fn)
		h.mu.Unlock()
	}
	h.updateCount.Add(1)
	h.lastUpdateNano.Store(time.Now().UnixNano())
}

func (h *headlessHost) Drain() int {
	h.mu.Lock()
	if len(h.pending) == 0 {
		h.mu.Unlock()
		return 0
	}
	fns := h.pending
	h.pending = nil
	h.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
	return len(fns)
}

func (h *headlessHost) waitQuiet(minWait, quietWindow, maxWait time.Duration) {
	start := time.Now()
	h.lastUpdateNano.Store(start.UnixNano())
	for {
		h.Drain()
		now := time.Now()
		elapsed := now.Sub(start)
		if elapsed >= maxWait {
			h.Drain()
			return
		}
		last := time.Unix(0, h.lastUpdateNano.Load())
		if elapsed >= minWait && now.Sub(last) >= quietWindow {
			h.Drain()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func waitForActiveAsset(st *app.State, host *headlessHost, wantFullRAW bool, maxWait time.Duration) {
	deadline := time.Now().Add(maxWait)
	for time.Now().Before(deadline) {
		host.Drain()
		entry, asset, err := st.CurrentAsset()
		if entry == cache.StateError || err != nil {
			return
		}
		if entry == cache.StateReady && asset != nil {
			if !wantFullRAW || !asset.PreviewOnly {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func waitForCompareAssets(st *app.State, host *headlessHost, maxWait time.Duration) {
	deadline := time.Now().Add(maxWait)
	for time.Now().Before(deadline) {
		host.Drain()
		sA, aA, errA := st.CompareAsset(app.CompareSlotA)
		sB, aB, errB := st.CompareAsset(app.CompareSlotB)
		aDone := (sA == cache.StateReady && aA != nil) || sA == cache.StateError || errA != nil
		bDone := (sB == cache.StateReady && aB != nil) || sB == cache.StateError || errB != nil || st.Compare.SlotB.Path == ""
		if aDone && bDone {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func saveOpaquePNG(outPath string, img *image.RGBA) error {
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	opaque := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		srow := img.Pix[y*img.Stride : y*img.Stride+w*4]
		drow := opaque.Pix[y*opaque.Stride : y*opaque.Stride+w*4]
		for x := 0; x < w*4; x += 4 {
			drow[x+0] = srow[x+0]
			drow[x+1] = srow[x+1]
			drow[x+2] = srow[x+2]
			drow[x+3] = 255
		}
	}
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, opaque)
}

type shotScene struct {
	name       string
	imageRel   string
	wantRAW    bool
	quietMin   time.Duration
	quietWin   time.Duration
	quietMax   time.Duration
	apply      func(st *app.State, ui *appUI.AppUI, lang i18n.Lang)
	afterFirst func(st *app.State, ui *appUI.AppUI)
}

func makeScenesForLang(langCode string, includePureCanvas bool, album string) []shotScene {
	prefix := "en/"
	if langCode == "zh-Hans" {
		prefix = "zh/"
	}

	var scenes []shotScene
	if includePureCanvas {
		scenes = append(scenes, shotScene{
			name:     "pure-canvas",
			imageRel: "testdata/samples/01_polar_lights_5k.jpg",
			apply: func(st *app.State, _ *appUI.AppUI, _ i18n.Lang) {
				st.Mode = app.ModeInspect
				st.CropActive = false
				st.AnnotateOpen = false
				st.GalleryOpen = false
				st.SettingsOpen = false
				st.SidebarOpen = false
				st.Settings.ShowFilmstrip = false
				st.PureCanvas = true
			},
		})
	}

	scenes = append(scenes,
		shotScene{
			name:     prefix + "viewer",
			imageRel: "testdata/samples/01_polar_lights_5k.jpg",
			quietMin: 350 * time.Millisecond,
			quietWin: 600 * time.Millisecond,
			quietMax: 6 * time.Second,
			apply: func(st *app.State, _ *appUI.AppUI, _ i18n.Lang) {
				st.Mode = app.ModeInspect
				st.CropActive = false
				st.AnnotateOpen = false
				st.GalleryOpen = false
				st.SettingsOpen = false
				st.PureCanvas = false
				st.SidebarOpen = false
				st.Settings.ShowFilmstrip = true
				st.Settings.PhotoRadius = 16 // Floating preset
			},
		},
		shotScene{
			name:     prefix + "compare",
			imageRel: "testdata/samples/10_ocean_shore_waves.heic",
			quietMin: 350 * time.Millisecond,
			quietWin: 650 * time.Millisecond,
			quietMax: 6 * time.Second,
			apply: func(st *app.State, _ *appUI.AppUI, _ i18n.Lang) {
				st.Mode = app.ModeInspect
				st.CropActive = false
				st.AnnotateOpen = false
				st.GalleryOpen = false
				st.SettingsOpen = false
				st.PureCanvas = false
				st.Settings.ShowFilmstrip = true
				st.Settings.PhotoRadius = app.DefaultSettings().PhotoRadius
				st.SidebarOpen = true
				deadline := time.Now().Add(3 * time.Second)
				for st.Playlist.Len() < 2 && time.Now().Before(deadline) {
					time.Sleep(15 * time.Millisecond)
				}
				st.EnterCompare()
			},
		},
		shotScene{
			name:     prefix + "archive",
			imageRel: album,
			quietMin: 350 * time.Millisecond,
			quietWin: 600 * time.Millisecond,
			quietMax: 6 * time.Second,
			apply: func(st *app.State, _ *appUI.AppUI, _ i18n.Lang) {
				st.Mode = app.ModeInspect
				st.CropActive = false
				st.AnnotateOpen = false
				st.GalleryOpen = false
				st.SettingsOpen = false
				st.PureCanvas = false
				st.SidebarOpen = false
				st.Settings.ShowFilmstrip = true
			},
		},
		shotScene{
			name:     prefix + "inspector",
			imageRel: "testdata/samples/20_canon_eos_1000d.cr2",
			wantRAW:  true,
			quietMin: 350 * time.Millisecond,
			quietWin: 650 * time.Millisecond,
			quietMax: 6 * time.Second,
			apply: func(st *app.State, _ *appUI.AppUI, _ i18n.Lang) {
				st.Mode = app.ModeInspect
				st.CropActive = false
				st.AnnotateOpen = false
				st.GalleryOpen = false
				st.SettingsOpen = false
				st.PureCanvas = false
				st.Settings.ShowFilmstrip = false
				st.SidebarOpen = true
			},
		},
		shotScene{
			name:     prefix + "quickedit",
			imageRel: "testdata/samples/09_sea_of_clouds_peaks.avif",
			apply: func(st *app.State, rui *appUI.AppUI, _ i18n.Lang) {
				st.GalleryOpen = false
				st.SettingsOpen = false
				st.PureCanvas = false
				st.Settings.ShowFilmstrip = false
				st.SetEditTab(app.EditTabAdjust)
				st.SidebarOpen = true
				rui.Recipe.Exposure = 0.35
				rui.Recipe.Contrast = 24
				rui.Recipe.Highlights = -28
				rui.Recipe.Shadows = 36
				rui.Recipe.Warmth = 22
				rui.Recipe.Vibrance = 28
				rui.Recipe.Clarity = 18
				rui.Recipe.Dehaze = 16
				rui.Recipe.Vignette = 22
				rui.Recipe.SplitCompare = true
				rui.Recipe.SplitPos = 0.52
			},
			afterFirst: func(_ *app.State, _ *appUI.AppUI) {
				// Ensure grade.kage has completed DXBC loading/compilation before settle frames.
				deadline := time.Now().Add(4 * time.Second)
				for time.Now().Before(deadline) && !editor.GradeShaderReady() {
					time.Sleep(20 * time.Millisecond)
				}
				time.Sleep(500 * time.Millisecond)
			},
		},
		shotScene{
			name:     prefix + "crop",
			imageRel: "testdata/samples/05_lions_head_dusk.tif",
			apply: func(st *app.State, _ *appUI.AppUI, _ i18n.Lang) {
				st.GalleryOpen = false
				st.SettingsOpen = false
				st.PureCanvas = false
				st.Settings.ShowFilmstrip = false
				st.SetEditTab(app.EditTabCrop)
				st.SidebarOpen = true
			},
			afterFirst: func(_ *app.State, rui *appUI.AppUI) {
				// Applied after frame 0 transitions wasCropActive=true so syncCropDraftFromRecipe won't reset Aspect.
				rui.Recipe.Aspect = editor.Aspect3x2
				rui.Recipe.StraightenDeg = -2.4
			},
		},
		shotScene{
			name:     prefix + "annotate",
			imageRel: "testdata/samples/02_mountain_wilderness.png",
			quietMin: 200 * time.Millisecond,
			quietWin: 350 * time.Millisecond,
			quietMax: 3 * time.Second,
			apply: func(st *app.State, rui *appUI.AppUI, l i18n.Lang) {
				st.GalleryOpen = false
				st.SettingsOpen = false
				st.PureCanvas = false
				st.Settings.ShowFilmstrip = false
				st.SetEditTab(app.EditTabAnnotate)
				st.SidebarOpen = true

				label := "Peak Ridge · 120Hz Markup"
				if l == i18n.LangZH {
					label = "山脊焦点 · 120Hz 标注"
				}
				rui.Annotations.Items = []editor.Annotation{
					{
						Kind:        editor.AnnotateMosaic,
						X0:          0.06,
						Y0:          0.72,
						X1:          0.27,
						Y1:          0.90,
						Width:       0.008,
						MosaicShape: editor.MosaicShapeRect,
						MosaicMode:  editor.MosaicPixelate,
					},
					{
						Kind:     editor.AnnotateRect,
						X0:       0.42,
						Y0:       0.20,
						X1:       0.70,
						Y1:       0.56,
						Color:    color.NRGBA{R: 0x34, G: 0xD3, B: 0x99, A: 255},
						Width:    0.006,
						FillMode: editor.ShapeFillSoft,
					},
					{
						Kind:  editor.AnnotateArrow,
						X0:    0.26,
						Y0:    0.34,
						X1:    0.45,
						Y1:    0.31,
						Color: color.NRGBA{R: 0xF5, G: 0x9E, B: 0x0B, A: 255},
						Width: 0.007,
					},
					{
						Kind:    editor.AnnotateStep,
						X0:      0.24,
						Y0:      0.34,
						Color:   color.NRGBA{R: 0x38, G: 0xBD, B: 0xF8, A: 255},
						Width:   0.008,
						StepNum: 1,
					},
					{
						Kind:      editor.AnnotateText,
						X0:        0.56,
						Y0:        0.65,
						Color:     color.NRGBA{R: 0x38, G: 0xBD, B: 0xF8, A: 255},
						Width:     0.008,
						Text:      label,
						TextStyle: editor.TextStyleBadge,
						TextScale: 0.036,
						Bold:      true,
					},
				}
			},
		},
		shotScene{
			name:     prefix + "gallery",
			imageRel: "testdata/samples/01_polar_lights_5k.jpg",
			quietMin: 600 * time.Millisecond,
			quietWin: 850 * time.Millisecond,
			quietMax: 12 * time.Second,
			apply: func(st *app.State, _ *appUI.AppUI, _ i18n.Lang) {
				st.Mode = app.ModeInspect
				st.CropActive = false
				st.AnnotateOpen = false
				st.PureCanvas = false
				st.SettingsOpen = false
				st.SidebarOpen = false
				st.Settings.ShowFilmstrip = false
				st.GalleryOpen = true
			},
		},
		shotScene{
			name:     prefix + "settings",
			imageRel: "",
			apply: func(st *app.State, _ *appUI.AppUI, _ i18n.Lang) {
				st.CloseImage()
				st.GalleryOpen = false
				st.SidebarOpen = false
				st.PureCanvas = false
				st.Settings.ShowFilmstrip = false
				st.SettingsCat = app.SettingsAppearance
				st.SettingsOpen = true
			},
		},
	)
	return scenes
}

func makeLightScenesForLang(langCode string) []shotScene {
	prefix := "en/"
	if langCode == "zh-Hans" {
		prefix = "zh/"
	}
	return []shotScene{
		{
			name:     prefix + "viewer-light",
			imageRel: "testdata/samples/02_mountain_wilderness.png",
			quietMin: 350 * time.Millisecond,
			quietWin: 600 * time.Millisecond,
			quietMax: 6 * time.Second,
			apply: func(st *app.State, _ *appUI.AppUI, _ i18n.Lang) {
				st.Mode = app.ModeInspect
				st.CropActive = false
				st.AnnotateOpen = false
				st.GalleryOpen = false
				st.SettingsOpen = false
				st.PureCanvas = false
				st.SidebarOpen = false
				st.Settings.ShowFilmstrip = true
				st.Settings.PhotoRadius = 16 // Floating preset
			},
		},
	}
}

func renderPass(wd, outDir, langCode string, dark bool, scenes []shotScene) error {
	host := &headlessHost{}
	state := app.NewState(host)
	state.SettingsPath = ""
	state.Settings = app.DefaultSettings()
	state.Settings.Language = langCode
	if dark {
		state.Settings.ThemeMode = app.ThemeDark
	} else {
		state.Settings.ThemeMode = app.ThemeLight
	}
	state.Settings.ReduceTransparency = false
	state.Settings.IncreaseContrast = false
	state.Settings.AutoHideChrome = false
	state.Settings.ShowFilmstrip = false
	state.ApplySettings()
	state.SyncDeviceScale(shotScale)

	lang := i18n.LangEN
	if langCode == "zh-Hans" {
		lang = i18n.LangZH
	}

	rootUI := appUI.NewAppUI(state)
	defer state.Cache.Clear()

	totalFrames := warmupFrames + len(scenes)*settleFrames
	var reportedRenderer atomic.Bool

	comp := render.Composition{
		Width:  shotWidth,
		Height: shotHeight,
		FPS:    shotFPS,
		Frames: totalFrames,
		Scale:  shotScale,
		Dark:   dark,
		Locale: langCode,
		View: func(c *ui.Context, f render.Frame) {
			if f.Index < warmupFrames {
				host.Drain()
				rootUI.View(c)
				if f.Index == 0 {
					// Give rootUI's startup shader goroutine (350ms sleep + acrylic/alphaGrid compile) time to settle.
					host.waitQuiet(550*time.Millisecond, 150*time.Millisecond, 3*time.Second)
				}
				return
			}

			rel := f.Index - warmupFrames
			sceneIdx := rel / settleFrames
			subFrame := rel % settleFrames
			sc := scenes[sceneIdx]

			if subFrame == 0 {
				if sc.imageRel == "" {
					state.CloseImage()
				} else {
					absPath := filepath.FromSlash(sc.imageRel)
					if !filepath.IsAbs(absPath) {
						absPath = filepath.Join(wd, absPath)
					}
					if err := state.OpenPath(absPath); err != nil {
						log.Fatalf("scene %s: OpenPath(%s): %v", sc.name, absPath, err)
					}
					waitForActiveAsset(state, host, sc.wantRAW, 8*time.Second)
				}
				sc.apply(state, rootUI, lang)
				if state.Compare.Active {
					waitForCompareAssets(state, host, 8*time.Second)
				}
			} else if subFrame == 1 && sc.afterFirst != nil {
				sc.afterFirst(state, rootUI)
			}

			host.Drain()
			rootUI.View(c)

			if subFrame == 0 && sc.quietMax > 0 {
				host.waitQuiet(sc.quietMin, sc.quietWin, sc.quietMax)
			}
		},
	}

	opts := render.Options{
		Renderer: render.GPU,
		Progress: func(p render.Progress) {
			if reportedRenderer.CompareAndSwap(false, true) {
				log.Printf("[%s] Active headless renderer: %s", langCode, p.Renderer)
			}
		},
	}

	return render.Frames(context.Background(), comp, opts, func(frameIdx int, img *image.RGBA) error {
		if frameIdx < warmupFrames {
			return nil
		}
		rel := frameIdx - warmupFrames
		if rel%settleFrames != settleFrames-1 {
			return nil
		}
		sc := scenes[rel/settleFrames]
		dst := filepath.Join(outDir, filepath.FromSlash(sc.name)+".png")
		if err := saveOpaquePNG(dst, img); err != nil {
			return fmt.Errorf("save %s: %w", sc.name, err)
		}
		log.Printf("[%s] Captured %-16s (%dx%d) -> %s", langCode, sc.name, img.Bounds().Dx(), img.Bounds().Dy(), dst)
		return nil
	})
}

func writeSampleAlbum(file *os.File) error {
	album := zip.NewWriter(file)
	for _, name := range []string{"02_mountain_wilderness.png", "03_clouds_ocean_drone.webp", "04_pine_forest_fog.bmp", "05_lions_head_dusk.tif"} {
		entry, err := album.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			return err
		}
		data, err := os.ReadFile(filepath.Join("testdata", "samples", name))
		if err != nil {
			return err
		}
		if _, err := entry.Write(data); err != nil {
			return err
		}
	}
	return album.Close()
}

// Exercise the same scrolling and preset selection as a user. The offscreen
// video renderer cannot dispatch pointer events to the settings panels.
func captureSettings(outDir, lang string) error {
	st := app.NewState(&headlessHost{})
	defer st.Cache.Clear()
	st.Settings.Language = lang
	st.Settings.ThemeMode = app.ThemeDark
	st.ApplySettings()
	st.SettingsOpen = true
	view := appUI.NewAppUI(st)
	defer view.ReleaseResources()
	const width, height = shotWidth / shotScale, shotHeight / shotScale
	tt := ui.NewTester(view.View, int(width), int(height))
	tt.SetDark(true)
	tt.SetLocale(lang)
	tt.SetScale(shotScale)
	tr := st.Strings()
	for _, page := range []struct {
		cat   app.SettingsCat
		name  string
		label string
	}{
		{app.SettingsAppearance, "photo-appearance", tr.PhotoPresetFloating},
		{app.SettingsViewing, "scroll-wheel", tr.WheelOptPan},
	} {
		st.SettingsCat = page.cat
		tt.Frame()
		tt.Scroll(width/2, height/2, 0, 2000)
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		if page.cat == app.SettingsAppearance {
			// Leave the first visible scale control entirely below the title bar.
			tt.Scroll(width/2, height/2, 0, -26)
			tt.Advance(300 * time.Millisecond)
			tt.Frame()
		}
		if err := tt.Click(page.label); err != nil {
			return fmt.Errorf("%s: %w", page.name, err)
		}
		tt.Move(0, 0)
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		dst := filepath.Join(outDir, lang[:2], page.name+".png")
		if err := saveOpaquePNG(dst, tt.Image()); err != nil {
			return err
		}
		log.Printf("[%s] Captured %s", lang, dst)
	}
	return nil
}

// capturePureControls uses actual pointer/keyboard input to show transient chrome.
func capturePureControls(wd, outDir, lang string) error {
	host := &headlessHost{}
	st := app.NewState(host)
	st.SettingsPath = ""
	st.Settings = app.DefaultSettings()
	st.Settings.Language = lang
	st.Settings.ThemeMode = app.ThemeDark
	st.ApplySettings()
	if err := st.OpenPath(filepath.Join(wd, "testdata", "samples", "01_polar_lights_5k.jpg")); err != nil {
		return err
	}
	waitForActiveAsset(st, host, false, 8*time.Second)
	st.SetPureCanvas(true)
	view := appUI.NewAppUI(st)
	defer st.Cache.Clear()
	defer view.ReleaseResources()
	const width, height = shotWidth / shotScale, shotHeight / shotScale
	tt := ui.NewTester(view.View, int(width), int(height))
	tt.SetDark(true)
	tt.SetLocale(lang)
	tt.SetScale(shotScale)
	settle := func() {
		host.Drain()
		tt.Frame()
		tt.Advance(350 * time.Millisecond)
		tt.Frame()
	}
	settle()
	tt.Move(width-36, height/2)
	settle()
	if err := saveOpaquePNG(filepath.Join(outDir, lang[:2], "pure-navigation.png"), tt.Image()); err != nil {
		return err
	}
	tt.Key(0, ui.KeyI)
	if !st.PureInspectorOpen {
		return fmt.Errorf("could not open Pure Canvas Inspector")
	}
	host.waitQuiet(400*time.Millisecond, 150*time.Millisecond, 3*time.Second)
	tt.Move(width/2, height-30)
	settle()
	host.waitQuiet(300*time.Millisecond, 150*time.Millisecond, 2*time.Second)
	settle()
	return saveOpaquePNG(filepath.Join(outDir, lang[:2], "pure-inspector.png"), tt.Image())
}

func captureScreenshots(wd, outDir string) error {
	file, err := os.CreateTemp("", "aicsiy-*.cbz")
	if err != nil {
		return err
	}
	album := file.Name()
	defer os.Remove(album)
	err = writeSampleAlbum(file)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	for _, lang := range []string{"en", "zh-Hans"} {
		log.Printf("Starting headless D3D11 GPU capture (%s, dark)...", lang)
		if err := renderPass(wd, outDir, lang, true, makeScenesForLang(lang, lang == "en", album)); err != nil {
			return fmt.Errorf("%s dark pass failed: %w", lang, err)
		}
		log.Printf("Starting headless D3D11 GPU capture (%s, light)...", lang)
		if err := renderPass(wd, outDir, lang, false, makeLightScenesForLang(lang)); err != nil {
			return fmt.Errorf("%s light pass failed: %w", lang, err)
		}
		if err := capturePureControls(wd, outDir, lang); err != nil {
			return err
		}
		if err := captureSettings(outDir, lang); err != nil {
			return fmt.Errorf("%s settings: %w", lang, err)
		}
	}
	return nil
}

func main() {
	outDir := flag.String("out", "", "output directory for raw 2560x1600 PNG screenshots")
	pureOnly := flag.Bool("pure-only", false, "capture only the Pure Canvas controls")
	flag.Parse()
	if *outDir == "" {
		log.Fatal("usage: gen_screenshots.go -out <dir>")
	}

	wd, err := os.Getwd()
	if err != nil {
		log.Fatal(err)
	}

	if len(resources.IconPNG) == 0 {
		if b, rerr := os.ReadFile(filepath.Join(wd, "resources", "icon.png")); rerr == nil {
			resources.IconPNG = b
		}
	}

	// Precompile all shaders up front and wait briefly so DXBC disk cache / D3DCompile completes headlessly.
	appUI.PrecompileStartupShaders()
	go editor.PrecompileShaders()
	go editor.PrecompileHDRPresentShader()

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if editor.PresentShaderReady() && editor.GradeShaderReady() && editor.HDRPresentShaderReady() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(250 * time.Millisecond)

	if *pureOnly {
		for _, lang := range []string{"en", "zh-Hans"} {
			if err := capturePureControls(wd, *outDir, lang); err != nil {
				log.Fatal(err)
			}
		}
		return
	}
	if err := captureScreenshots(wd, *outDir); err != nil {
		log.Fatal(err)
	}

	log.Println("All screenshots captured headlessly.")
}
