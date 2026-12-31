package ui

import (
	"image/color"
	"path/filepath"
	"testing"
	"time"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

// The checkerboard, graded bitmap and video player have separate paint paths.
// All three must leave the same corner pixels clear, including after rotation.
func TestPhotoFrameClipsCanvasLayers(t *testing.T) {
	const w, h = 320, 180
	red := color.RGBA{R: 245, A: 255}
	for _, name := range []string{"photo.png", "transparent.png", "animated.gif"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), name)
			switch name {
			case "animated.gif":
				writeTestAnimGIF(t, path, w, h, []color.RGBA{red, {R: 230, A: 255}})
			case "transparent.png":
				writeTestPNG(t, path, w, h, color.RGBA{})
			default:
				writeTestPNG(t, path, w, h, red)
			}
			st := app.NewState(&fakeHost{})
			st.ThemeMode = app.ThemeDark
			st.Settings.ShowAlphaGrid = true
			st.Settings.AlphaGridLight = true
			st.Settings.PhotoRadius = 28
			st.Settings.PhotoShadow = app.PhotoShadowOff
			st.Settings.PhotoRim = false
			if err := st.OpenPath(path); err != nil {
				t.Fatal(err)
			}
			waitReady(t, st)
			view := NewAppUI(st)
			t.Cleanup(func() {
				st.Cache.Clear()
				view.thumbStore.Clear()
			})
			tt := myui.NewTester(view.View, 1000, 720)
			tt.SetDark(true)
			tt.Frame()
			tt.Advance(250 * time.Millisecond)
			check := func(rounded bool) {
				t.Helper()
				tt.Frame()
				img := tt.Image()
				r := st.Viewport.DisplayRect(st.StageW, st.StageH, w, h, st.ActiveInsets())
				corner := img.RGBAAt(int(r.X)+2, int(r.Y)+2)
				center := img.RGBAAt(int(r.X+r.W/2), int(r.Y+r.H/2))
				if center.R < 180 || (corner.R < 100) != rounded {
					t.Fatalf("rounded=%v rotation=%d rect=%v corner=%v center=%v", rounded, st.Viewport.Rotation90, r, corner, center)
				}
			}
			check(true)
			st.Viewport.Rotation90 = 90
			check(true)
			st.Viewport.Pixelated = true
			check(true)
			st.Settings.PhotoRadius = 0
			check(false)
		})
	}
}

func TestPhotoPresetOnCanvasWithPixelatedZoom(t *testing.T) {
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.json")
	cfg := app.DefaultSettings()
	cfg.Pixelated = true
	cfg.ThemeMode = app.ThemeDark
	if err := app.SaveSettings(settingsPath, cfg); err != nil {
		t.Fatal(err)
	}
	st := app.NewState(&fakeHost{})
	t.Cleanup(st.Cache.Clear)
	t.Cleanup(app.FlushPendingSettings)
	st.LoadUserSettings(settingsPath, nil)
	const size = 900
	path := filepath.Join(dir, "photo.png")
	writeTestPNG(t, path, size, size, color.RGBA{R: 245, A: 255})
	if err := st.OpenPath(path); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	view := NewAppUI(st)
	t.Cleanup(view.ReleaseResources)
	tt := myui.NewTester(view.View, 1280, 800)
	tt.SetDark(true)
	settleAudit(tt)
	view.ToggleSettings()
	tt.Frame()
	if err := tt.Click(view.tr().CatAppearance); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Scroll(380, 350, 0, 2000)
	settleAudit(tt)
	if err := tt.Click(view.tr().PhotoPresetFloating); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, myui.KeyEscape)
	settleAudit(tt)
	if st.SettingsOpen || !st.Viewport.Pixelated || st.Settings.PhotoRadius != 16 {
		t.Fatalf("settings open=%v pixelated=%v radius=%d", st.SettingsOpen, st.Viewport.Pixelated, st.Settings.PhotoRadius)
	}

	img := tt.Image()
	r := st.Viewport.DisplayRect(st.StageW, st.StageH, size, size, st.ActiveInsets())
	x, y := int(r.X), int(r.Y+r.H/2)
	corner := img.RGBAAt(x+2, int(r.Y)+2)
	inside := img.RGBAAt(x+2, y)
	if corner.R >= 100 || inside.R < 180 {
		t.Errorf("expected rounded red photo after closing settings: corner=%v inside=%v", corner, inside)
	}
	shadow, background := img.RGBAAt(x-3, y), img.RGBAAt(x-60, y)
	if shadow.R >= background.R {
		t.Errorf("missing shadow outside photo: shadow=%v background=%v", shadow, background)
	}
}

func TestPhotoFrameFollowsZoomAndTools(t *testing.T) {
	st := app.NewState(&fakeHost{})
	st.Settings.PhotoRadius = 32
	view := NewAppUI(st)
	var frame photoFrame
	var roaming bool
	tt := myui.NewTester(func(c *myui.Context) {
		frame = view.stagePhotoFrame(myui.Box(c.Key("canvas")).Fill(), myui.Rect{W: 160, H: 60}, roaming)
	}, 320, 240)
	tt.Frame()
	if frame.radius != 20 || frame.rim.A == 0 || frame.shadow != app.PhotoShadowStandard {
		t.Fatalf("unexpected small-photo frame: %+v", frame)
	}
	roaming = true
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if frame != (photoFrame{}) {
		t.Fatalf("roaming should show the entire photo: %+v", frame)
	}
	roaming = false
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if frame.radius != 20 {
		t.Fatalf("returning to fit should restore the frame: %+v", frame)
	}
	view.pixelInsp.active = true
	tt.Frame()
	if frame != (photoFrame{}) {
		t.Fatalf("pixel inspection should expose corners immediately: %+v", frame)
	}
}
