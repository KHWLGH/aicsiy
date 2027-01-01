package ui

import (
	"fmt"
	"image/color"
	"path/filepath"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/i18n"
	myui "github.com/egoist/mygo/ui"
)

func TestPureCanvasNavigationBoundariesAndPan(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "a.png")
	second := filepath.Join(dir, "b.png")
	writeTestPNG(t, first, 900, 700, color.RGBA{R: 80, A: 255})
	st := app.NewState(&fakeHost{})
	st.SettingsPath = filepath.Join(t.TempDir(), "settings.json")
	a := NewAppUI(st)
	t.Cleanup(func() { st.Cache.Clear(); a.thumbStore.Clear() })
	if err := st.OpenPath(first); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	st.SetPureCanvas(true)
	tt := myui.NewTester(a.View, 720, 480)
	tt.SetScale(1.5)
	frame := func() { tt.Frame(); tt.Advance(300 * time.Millisecond); tt.Frame() }
	frame()
	tt.Move(684, 240)
	frame()
	next := a.tipSC(a.tr().NextImageTip, app.ShortcutNextImage)
	if _, ok := tt.Find(next); ok {
		t.Fatal("single-image folder has a next button")
	}
	writeTestPNG(t, second, 900, 700, color.RGBA{G: 80, A: 255})
	if !st.OpenPaths([]string{first, second}) {
		t.Fatal("replace playlist")
	}
	waitReady(t, st)
	st.SetPureCanvas(true)
	frame()
	tt.Move(360, 240)
	frame()
	// An edge-adjacent click outside the button cannot navigate, even when the reveal is hot.
	tt.Move(650, 240)
	frame()
	tt.ClickAt(650, 240)
	frame()
	if st.Playlist.Index() != 0 {
		t.Fatal("reveal zone captured click outside button")
	}
	st.Settings.LoopNavigation = false
	st.JumpTo(1)
	frame()
	tt.Move(684, 240)
	frame()
	if err := tt.Click(next); err != nil || st.Playlist.Index() != 1 {
		t.Fatalf("nonloop end: %v", err)
	}
	st.Settings.LoopNavigation = true
	if err := tt.Click(next); err != nil || st.Playlist.Index() != 0 {
		t.Fatalf("wrap failed: %v", err)
	}
	waitReady(t, st)
	st.Viewport.ZoomAt(360, 240, 720, 480, 900, 700, 3, st.ActiveInsets())
	tt.Move(360, 240)
	frame()
	tt.Press(360, 240)
	tt.Move(680, 240)
	frame()
	if !a.stage.panning || st.Playlist.Index() != 0 || st.Viewport.OffsetX == 0 {
		t.Fatal("drag crossing edge did not keep panning")
	}
	tt.Release(680, 240)
	frame()
	vp := st.Viewport
	tt.Key(0, myui.KeyI)
	frame()
	if !st.PureInspectorOpen || st.Viewport != vp || st.StageW != 720 {
		t.Fatal("opening overlay changed zoom/pan")
	}
	tt.Key(0, myui.KeyEscape)
	frame()
	if st.PureInspectorOpen || st.Viewport != vp || st.StageW != 720 {
		t.Fatal("closing overlay changed zoom/pan")
	}
}

func TestPureCanvasControls(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h float32
		dark bool
	}{{"desktop-dark", 1280, 800, true}, {"compact-light", 680, 420, false}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			var paths []string
			for i := 0; i < 4; i++ {
				path := filepath.Join(dir, fmt.Sprintf("%02d.png", i))
				writeTestPNG(t, path, 60, 100, color.RGBA{R: uint8(40 * i), A: 255})
				paths = append(paths, path)
			}
			st := app.NewState(&fakeHost{})
			st.SettingsPath = filepath.Join(t.TempDir(), "settings.json")
			st.Lang = i18n.LangEN
			a := NewAppUI(st)
			t.Cleanup(func() { st.Cache.Clear(); a.thumbStore.Clear() })
			if !st.OpenPaths(paths) {
				t.Fatal("open fixtures")
			}
			waitReady(t, st)
			st.SidebarOpen = true
			tt := myui.NewTester(a.View, int(tc.w), int(tc.h))
			if tc.dark {
				st.SetThemeMode(app.ThemeDark)
			} else {
				st.SetThemeMode(app.ThemeLight)
			}
			tt.SetDark(tc.dark)
			frame := func() { tt.Frame(); tt.Advance(300 * time.Millisecond); tt.Frame() }
			frame()
			tt.Key(0, myui.KeyTab)
			frame()
			stage := st.StageW
			if !st.PureCanvas || stage != tc.w {
				t.Fatalf("not full width: %v", stage)
			}
			tr := a.tr()
			next := a.tipSC(tr.NextImageTip, app.ShortcutNextImage)
			info := a.tipSC(tr.InspectorTip, app.ShortcutInspector)
			tt.Move(tc.w-36, tc.h/2)
			frame()
			if st.Playlist.Index() != 0 {
				t.Fatal("hover navigated")
			}
			b, ok := tt.Find(next)
			if !ok || b.W != 48 || b.H != 48 || b.X != tc.w-60 || b.Y != tc.h/2-24 {
				t.Fatalf("wrong side button %+v", b)
			}
			if err := tt.Click(next); err != nil || st.Playlist.Index() != 1 {
				t.Fatalf("side click: %v, index %d", err, st.Playlist.Index())
			}
			tt.Move(tc.w/2, tc.h-24)
			frame()
			if err := tt.Click(info); err != nil {
				t.Fatal(err)
			}
			frame()
			vp := st.Viewport
			if !st.PureInspectorOpen || !st.SidebarOpen || st.StageW != stage {
				t.Fatal("inspector resized stage or changed sidebar")
			}
			if _, ok := tt.Find(next); ok {
				t.Fatal("next overlaps Inspector")
			}
			tt.Key(0, myui.KeyRight)
			frame()
			if !st.PureInspectorOpen || a.activeTargetPath() != paths[2] {
				t.Fatal("inspector did not follow navigation")
			}
			tt.Key(0, myui.KeyEscape)
			frame()
			if st.PureInspectorOpen || !st.PureCanvas || st.Viewport != vp {
				t.Fatal("first Esc must only close inspector")
			}
			tt.Key(myui.Alt, myui.KeyEnter)
			frame()
			if !st.PureInspectorOpen {
				t.Fatal("Alt+Enter did not open pure inspector")
			}
			tt.Key(0, myui.KeyI)
			frame()
			if st.PureInspectorOpen {
				t.Fatal("I did not close pure inspector")
			}
			chord, _, _ := app.ParseKeySpec("Shift+J")
			st.Settings.SetShortcut(app.ShortcutInspector, chord)
			tt.Key(myui.Shift, myui.KeyJ)
			frame()
			if !st.PureInspectorOpen {
				t.Fatal("rebound key did not open inspector")
			}
			tt.Key(0, myui.KeyTab)
			frame()
			if st.PureCanvas || st.PureInspectorOpen || !st.SidebarOpen {
				t.Fatal("Tab did not restore ordinary sidebar")
			}
			st.SidebarOpen = false
			tt.Key(0, myui.KeyTab)
			frame()
			for _, cmd := range a.buildPaletteEntries() {
				if cmd.id == "cmd-info" {
					cmd.run(nil)
					break
				}
			}
			frame()
			if !st.PureInspectorOpen || st.SidebarOpen || st.StageW != stage {
				t.Fatal("palette changed the normal sidebar")
			}
			tt.Key(0, myui.KeyEscape)
			frame()
			st.SetReadingLayout(app.ReadingDualLTR)
			st.JumpTo(0)
			frame()
			tt.Move(tc.w-36, tc.h/2)
			frame()
			if err := tt.Click(next); err != nil || st.Playlist.Index() != 2 {
				t.Fatalf("dual page click: %v, index %d", err, st.Playlist.Index())
			}
			st.SetReadingLayout(app.ReadingSingle)
			st.JumpTo(0)
			if !st.EnterCompare() {
				t.Fatal("enter compare")
			}
			st.SetCompareFocus(app.CompareSlotB)
			frame()
			prevA := st.Compare.SlotA.Path
			tt.Move(tc.w/2-24, tc.h/2)
			frame()
			if a.chrome.pureNavSide != 0 {
				t.Fatal("pane divider is not a navigation edge")
			}
			tt.Move(tc.w-36, tc.h/2)
			frame()
			if err := tt.Click(next); err != nil || st.Compare.SlotA.Path != prevA || st.Compare.SlotB.Path != paths[2] {
				t.Fatalf("compare focus not respected: %v %s/%s", err, st.Compare.SlotA.Path, st.Compare.SlotB.Path)
			}
			tt.Key(myui.Shift, myui.KeyJ)
			frame()
			if !st.PureInspectorOpen || a.activeTargetPath() != paths[2] {
				t.Fatal("inspector not following compare focus")
			}
		})
	}
}
