package ui

import (
	"image/color"
	"path/filepath"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

func TestCompareHistogramUsesFocusedSlot(t *testing.T) {
	dir := t.TempDir()
	pRed := filepath.Join(dir, "00_red.png")
	pBlue := filepath.Join(dir, "01_blue.png")
	writeTestPNG(t, pRed, 64, 64, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	writeTestPNG(t, pBlue, 64, 64, color.RGBA{R: 0, G: 0, B: 255, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	if !st.OpenPaths([]string{pRed, pBlue}) {
		t.Fatal("OpenPaths failed")
	}
	waitReady(t, st)
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	if !st.EnterCompare() {
		t.Fatal("EnterCompare failed")
	}
	assetA := waitCompareReady(t, st, app.CompareSlotA)
	assetB := waitCompareReady(t, st, app.CompareSlotB)

	// Focus Slot B (blue) while Playlist.Current() stays on pRed.
	st.SetCompareFocus(app.CompareSlotB)
	_ = uiApp.metaStore.Get(pRed, assetA.Thumb)
	_ = uiApp.metaStore.Get(pBlue, assetB.Thumb)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if uiApp.metaStore.Get(pBlue, assetB.Thumb).Hist.Valid {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	uiApp.Recipe.Exposure = 0.01
	tester := myui.NewTester(func(c *myui.Context) {
		uiApp.buildHistogramCardForLayout(c, assetB, histogramInspector)
	}, 1200, 800)
	tester.Frame()
	if !uiApp.histCache.valid || uiApp.histCache.path != pBlue {
		t.Fatalf("expected histogram to use focused compare slot %q, got valid=%v path=%q", pBlue, uiApp.histCache.valid, uiApp.histCache.path)
	}
	blueHist := uiApp.histCache.hist
	if !blueHist.Valid || blueHist.B[len(blueHist.B)-1] <= 0.5 || blueHist.R[len(blueHist.R)-1] > 0.1 {
		t.Fatalf("expected blue slot histogram valid & blue-dominated, got %+v", blueHist)
	}
}

func TestSettingsPanesSettleIdle(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "photo.png")
	writeTestPNG(t, p, 64, 64, color.RGBA{R: 30, G: 100, B: 200, A: 255})

	for _, tc := range []struct {
		name string
		cat  app.SettingsCat
	}{
		{"general", app.SettingsGeneral},
		{"appearance", app.SettingsAppearance},
		{"viewing", app.SettingsViewing},
		{"export", app.SettingsExport},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := app.NewState(&fakeHost{})
			view := NewAppUI(st)
			defer st.Cache.Clear()
			if err := st.OpenPath(p); err != nil {
				t.Fatal(err)
			}
			waitReady(t, st)
			st.SettingsOpen = true
			st.SettingsCat = tc.cat
			tester := myui.NewTester(view.View, 1280, 800)
			tester.Frame()
			tester.Frame()
			if tester.FramePending() {
				t.Fatalf("settings/%s still has pending animation frames after layout settled", tc.name)
			}
		})
	}
}
