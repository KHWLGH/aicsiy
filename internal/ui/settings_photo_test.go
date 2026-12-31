package ui

import (
	"path/filepath"
	"testing"

	"aicsiy/internal/app"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

func TestSettingsPhotoAndWheelControls(t *testing.T) {
	st := app.NewState(&fakeHost{})
	st.SettingsPath = filepath.Join(t.TempDir(), "settings.json")
	t.Cleanup(app.FlushPendingSettings)
	st.Lang = i18n.LangZH
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsViewing
	view := NewAppUI(st)
	t.Cleanup(view.ReleaseResources)
	tt := myui.NewTester(view.View, 1280, 800)
	tr := view.tr()
	scrollToBottom := func() {
		tt.Frame()
		tt.Scroll(380, 350, 0, 2000)
		settleAudit(tt)
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	scrollToBottom()
	for _, tc := range []struct {
		label string
		mode  app.WheelBehavior
	}{
		{tr.WheelOptNav, app.WheelNavigate},
		{tr.WheelOptZoom, app.WheelZoom},
		{tr.WheelOptPan, app.WheelPan},
	} {
		click(tc.label)
		if st.Settings.WheelMode != tc.mode || app.LoadSettings(st.SettingsPath).WheelMode != tc.mode {
			t.Fatalf("wheel selection %q did not persist", tc.label)
		}
	}
	st.SettingsCat = app.SettingsShortcuts
	view.shortcutFilter = tr.SetWheelTitle
	tt.Frame()
	if !tt.HasText(formatPlatformShortcutText(tr.SetWheelSub)) {
		t.Fatal("wheel gesture help missing from shortcut search")
	}
	st.SettingsCat = app.SettingsAppearance
	scrollToBottom()
	check := func(radius int, shadow app.PhotoShadowLevel, rim bool) {
		t.Helper()
		for _, s := range []app.Settings{st.Settings, app.LoadSettings(st.SettingsPath)} {
			if s.PhotoRadius != radius || s.PhotoShadow != shadow || s.PhotoRim != rim || s.WheelMode != app.WheelPan {
				t.Fatalf("radius/shadow/rim/wheel = %d/%d/%v/%d, want %d/%d/%v/%d",
					s.PhotoRadius, s.PhotoShadow, s.PhotoRim, s.WheelMode, radius, shadow, rim, app.WheelPan)
			}
		}
	}
	click(tr.PhotoPresetSoft)
	check(8, app.PhotoShadowSoft, true)
	click(tr.PhotoPresetNative)
	check(0, app.PhotoShadowStandard, true)
	click(tr.PhotoPresetFloating)
	check(16, app.PhotoShadowStandard, true)
	click(tr.PhotoShadowStrong)
	click(tr.SetPhotoRimTitle)
	check(16, app.PhotoShadowStrong, false)

	click(tr.PhotoShadowOff)
	check(16, app.PhotoShadowOff, false)
	readout, ok := tt.Find("16 px")
	if !ok {
		t.Fatal("missing photo radius readout")
	}
	tt.ClickAt(readout.X+readout.W/2, readout.Y+readout.H/2)
	tt.ClickAt(readout.X+readout.W/2, readout.Y+readout.H/2)
	tt.Frame()
	app.FlushPendingSettings()
	check(0, app.PhotoShadowOff, false)
	click(tr.PhotoResetBtn)
	check(0, app.PhotoShadowStandard, true)
	click(tr.SetResetDefaults)
	if app.LoadSettings(st.SettingsPath).WheelMode != app.WheelZoom {
		t.Fatal("global reset did not restore wheel zoom")
	}
}

func TestSettingsPhotoPreviewAndSliderLayout(t *testing.T) {
	for _, size := range []struct {
		name          string
		width, height int
		previewWidth  float32
	}{
		{"wide", 1280, 800, 270},
		{"narrow", 640, 480, 216},
	} {
		t.Run(size.name, func(t *testing.T) {
			st := app.NewState(&fakeHost{})
			st.SettingsOpen = true
			st.SettingsCat = app.SettingsAppearance
			view := NewAppUI(st)
			t.Cleanup(view.ReleaseResources)
			tt := myui.NewTester(view.View, size.width, size.height)
			tr := view.tr()
			tt.Frame()
			tt.Scroll(float32(size.width)*0.5, 300, 0, 2000)
			settleAudit(tt)
			preview, ok := tt.Find(tr.PhotoPreview)
			if !ok || preview.W != size.previewWidth || preview.H != size.previewWidth/1.8 || preview.Y < topBarHeight {
				t.Fatalf("expected visible 9:5 preview at width %.0f, got %+v", size.previewWidth, preview)
			}
			slider, ok := tt.AccessByRole(myui.RoleSlider, tr.SetPhotoRadiusTitle)
			if !ok || slider.Offscreen {
				t.Fatal("missing visible photo radius slider")
			}
			r := slider.Bounds
			if preview.X+preview.W > r.X && preview.Y+preview.H > r.Y {
				t.Fatalf("preview %+v overlaps slider %+v", preview, r)
			}
			y := r.Y + r.H/2
			tt.Press(r.X+r.W/2, y)
			tt.Move(r.X+r.W-1, y)
			tt.Frame()
			moved, ok := tt.AccessByRole(myui.RoleSlider, tr.SetPhotoRadiusTitle)
			if !ok || moved.Bounds != r || st.Settings.PhotoRadius != 32 {
				t.Fatalf("dragging to maximum: radius=%d, slider %+v -> %+v", st.Settings.PhotoRadius, r, moved.Bounds)
			}
			tt.Release(r.X+r.W-1, y)
			tt.ClickAt(r.X+r.W/3, y)
			tt.ClickAt(r.X+r.W/3, y)
			tt.Frame()
			if st.Settings.PhotoRadius != 0 {
				t.Fatalf("double-clicking slider left radius at %d", st.Settings.PhotoRadius)
			}
		})
	}
}
