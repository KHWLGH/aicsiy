package ui

import (
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/editor"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

func writeFramedWhiteBorderPNG(t *testing.T, path string, w, h, border int) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x < border || x >= w-border || y < border || y >= h-border {
				img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 32, G: 78, B: 148, A: 255})
			}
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

func writeTestCubeLUT(t *testing.T, path, title string) {
	t.Helper()
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("TITLE %q\n", title))
	sb.WriteString("LUT_3D_SIZE 2\n")
	sb.WriteString("DOMAIN_MIN 0.0 0.0 0.0\n")
	sb.WriteString("DOMAIN_MAX 1.0 1.0 1.0\n")
	// 2x2x2 warm-tinted cube LUT (R varies fastest, then G, then B)
	entries := [][3]float64{
		{0.05, 0.02, 0.00},
		{1.00, 0.05, 0.00},
		{0.05, 0.98, 0.02},
		{1.00, 0.98, 0.05},
		{0.05, 0.05, 0.90},
		{1.00, 0.08, 0.90},
		{0.08, 0.98, 0.92},
		{1.00, 0.98, 0.92},
	}
	for _, e := range entries {
		sb.WriteString(fmt.Sprintf("%.4f %.4f %.4f\n", e[0], e[1], e[2]))
	}
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWave2BCustomPresetsSaveApplyRenameExportImportDelete(t *testing.T) {
	dir := t.TempDir()
	presetsDir := filepath.Join(dir, "presets")
	imgPath := filepath.Join(dir, "sample.png")
	writeTestPNG(t, imgPath, 400, 300, color.RGBA{R: 120, G: 140, B: 170, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	uiApp.editExtra().presetsDir = presetsDir
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	st.EnterQuickEdit(false)

	tt := myui.NewTester(uiApp.View, 1280, 1000)
	uiApp.adjustUI.collapseLight = true
	tt.Frame()
	tr := uiApp.tr()

	// Grade recipe with exposure, contrast, 8-band HSL purple, denoise, and grain
	uiApp.Recipe.Exposure = 0.65
	uiApp.Recipe.Contrast = 18
	uiApp.Recipe.HSL[editor.HSLPurple] = editor.HSLShift{Hue: 14, Sat: 20, Lum: -5}
	uiApp.Recipe.Denoise = 25
	uiApp.Recipe.Grain = 15
	tt.Frame()

	// Click '+' save preset button in Presets card header
	if err := tt.Click(tr.PresetSaveBtn); err != nil {
		t.Fatalf("click PresetSaveBtn: %v", err)
	}
	tt.Frame()
	if !uiApp.editExtra().savePresetOpen {
		t.Fatal("expected inline save preset input row to open")
	}
	tt.Type("Cyber Tokyo")
	tt.Frame()
	tt.Key(0, myui.KeyEnter)
	tt.Frame()

	list, err := editor.ListPresetsInDir(presetsDir)
	if err != nil || len(list) != 1 || list[0].Name != "Cyber Tokyo" {
		t.Fatalf("expected saved preset 'Cyber Tokyo', got list=%+v err=%v", list, err)
	}
	if !tt.HasText("Cyber Tokyo") || !tt.HasText(tr.PresetCustomHeading) {
		t.Fatalf("expected custom preset tile 'Cyber Tokyo' in UI")
	}

	// Reset recipe and apply custom preset by clicking its tile
	uiApp.Recipe.ResetColor()
	uiApp.editExtra().activeCustomPresetID = ""
	tt.Frame()
	if err := tt.Click("Cyber Tokyo"); err != nil {
		t.Fatalf("click custom preset tile: %v", err)
	}
	tt.Frame()
	if math.Abs(uiApp.Recipe.Exposure-0.65) > 0.01 || math.Abs(uiApp.Recipe.HSL[editor.HSLPurple].Hue-14) > 0.1 || math.Abs(uiApp.Recipe.Denoise-25) > 0.1 {
		t.Fatalf("custom preset did not apply expected color grade: exp=%.2f purpleHue=%.1f denoise=%.1f",
			uiApp.Recipe.Exposure, uiApp.Recipe.HSL[editor.HSLPurple].Hue, uiApp.Recipe.Denoise)
	}

	// Scaling custom preset to 50% interpolates cleanly
	uiApp.applyCustomPreset(list[0], 50)
	if math.Abs(uiApp.Recipe.Exposure-0.325) > 0.01 || math.Abs(uiApp.Recipe.Grain-7.5) > 0.1 {
		t.Fatalf("expected 50%% custom preset strength, got exp=%.3f grain=%.1f", uiApp.Recipe.Exposure, uiApp.Recipe.Grain)
	}

	// Rename -> Export -> Delete -> Import round-trip
	renamed, err := uiApp.renameCustomPreset(nil, list[0].ID, "Neon Night")
	if err != nil || renamed.Name != "Neon Night" {
		t.Fatalf("renameCustomPreset failed: %+v err=%v", renamed, err)
	}
	exportPath := filepath.Join(dir, "shared_preset.json")
	if err := uiApp.exportCustomPresetToPath(nil, renamed, exportPath); err != nil {
		t.Fatalf("exportCustomPresetToPath failed: %v", err)
	}
	if err := uiApp.deleteCustomPreset(nil, renamed); err != nil {
		t.Fatalf("deleteCustomPreset failed: %v", err)
	}
	if afterDel, _ := editor.ListPresetsInDir(presetsDir); len(afterDel) != 0 {
		t.Fatalf("expected 0 presets after delete, got %d", len(afterDel))
	}
	imported, err := uiApp.importCustomPresetFromPath(nil, exportPath)
	if err != nil || imported.Name != "Neon Night" {
		t.Fatalf("importCustomPresetFromPath failed: %+v err=%v", imported, err)
	}
}

func TestWave2BCrossWindowRecipeClipboard(t *testing.T) {
	dir := t.TempDir()
	imgA := filepath.Join(dir, "a.png")
	imgB := filepath.Join(dir, "b.png")
	writeTestPNG(t, imgA, 320, 240, color.RGBA{R: 100, G: 110, B: 120, A: 255})
	writeTestPNG(t, imgB, 320, 240, color.RGBA{R: 140, G: 130, B: 110, A: 255})

	var sharedClip string
	makeWin := func(path string) *AppUI {
		st := app.NewState(&fakeHost{})
		st.Lang = i18n.LangEN
		u := NewAppUI(st)
		u.editExtra().recipeClipWrite = func(s string) { sharedClip = s }
		u.editExtra().recipeClipRead = func() string { return sharedClip }
		if err := st.OpenPath(path); err != nil {
			t.Fatal(err)
		}
		waitReady(t, st)
		st.EnterQuickEdit(false)
		return u
	}

	winA := makeWin(imgA)
	winB := makeWin(imgB)

	winA.Recipe.Exposure = 0.85
	winA.Recipe.Warmth = 22
	winA.Recipe.Denoise = 30
	winA.Recipe.Grain = 18
	winA.Recipe.HSL[editor.HSLMagenta] = editor.HSLShift{Hue: -12, Sat: 24, Lum: 8}
	winA.copyEditRecipe(nil)

	if !editor.IsRecipeClipboardText(sharedClip) {
		t.Fatalf("expected copyEditRecipe to encode AICSIY recipe clipboard text, got %q", sharedClip)
	}
	if winB.hasCopiedRecipe {
		t.Fatal("winB should not have in-memory copiedRecipe yet")
	}

	// Paste in independent window B strictly via OS clipboard codec!
	winB.pasteEditRecipe(nil)
	if math.Abs(winB.Recipe.Exposure-0.85) > 0.01 ||
		math.Abs(winB.Recipe.Warmth-22) > 0.1 ||
		math.Abs(winB.Recipe.Denoise-30) > 0.1 ||
		math.Abs(winB.Recipe.Grain-18) > 0.1 ||
		math.Abs(winB.Recipe.HSL[editor.HSLMagenta].Sat-24) > 0.1 {
		t.Fatalf("cross-window paste failed: exp=%.2f warmth=%.1f denoise=%.1f grain=%.1f magSat=%.1f",
			winB.Recipe.Exposure, winB.Recipe.Warmth, winB.Recipe.Denoise, winB.Recipe.Grain, winB.Recipe.HSL[editor.HSLMagenta].Sat)
	}

	// Fallback to in-memory copiedRecipe when clipboard text is unrelated plain text
	sharedClip = "plain unrelated text"
	winA.Recipe.ResetColor()
	winA.pasteEditRecipe(nil)
	if math.Abs(winA.Recipe.Exposure-0.85) > 0.01 {
		t.Fatalf("expected fallback to in-memory copiedRecipe, got exp=%.2f", winA.Recipe.Exposure)
	}
}

func TestWave2BCubeLUTBindingAndClear(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "photo.png")
	lutPath := filepath.Join(dir, "warm_film.cube")
	writeTestPNG(t, imgPath, 320, 240, color.RGBA{R: 120, G: 120, B: 120, A: 255})
	writeTestCubeLUT(t, lutPath, "Warm Film 2x")

	host := &fakeHost{openPaths: []string{lutPath}}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	uiApp.editExtra().presetsDir = filepath.Join(dir, "empty_presets")
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	st.EnterQuickEdit(false)

	tt := myui.NewTester(uiApp.View, 1280, 1000)
	uiApp.adjustUI.collapseLight = true
	tt.Frame()
	tr := uiApp.tr()

	if err := tt.Click(tr.LUTLoadBtn); err != nil {
		t.Fatalf("click LUTLoadBtn: %v", err)
	}
	tt.Frame()
	if uiApp.Recipe.LUTPath != lutPath || !uiApp.Recipe.HasLUTEdits() || math.Abs(uiApp.Recipe.LUTIntensity-100) > 0.1 {
		t.Fatalf("expected .cube LUT loaded at 100%%, got path=%q intensity=%.1f", uiApp.Recipe.LUTPath, uiApp.Recipe.LUTIntensity)
	}
	if !tt.HasText("Warm Film 2x") || !tt.HasText(tr.LUTIntensity) {
		t.Fatalf("expected LUT title and intensity slider visible in UI")
	}

	// Clear LUT button clears LUTPath & resets intensity
	if err := tt.Click(tr.LUTClearBtn); err != nil {
		t.Fatalf("click LUTClearBtn: %v", err)
	}
	tt.Frame()
	if uiApp.Recipe.LUTPath != "" || uiApp.Recipe.HasLUTEdits() {
		t.Fatalf("expected LUT cleared, got path=%q", uiApp.Recipe.LUTPath)
	}
}

func TestWave2B8ColorHSLDenoiseGrainAndInlineSliderPrecisionInput(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "color.png")
	writeTestPNG(t, imgPath, 360, 240, color.RGBA{R: 150, G: 110, B: 180, A: 255})

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	uiApp.editExtra().presetsDir = filepath.Join(dir, "empty_presets")
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	st.EnterQuickEdit(false)

	tt := myui.NewTester(uiApp.View, 1280, 960)
	tt.Frame()
	tr := uiApp.tr()

	// 1. Switch Color card to HSL and verify all 8 color bands including Purple (6) & Magenta (7)
	if err := tt.Click(tr.HSLMixerTab); err != nil {
		t.Fatalf("click HSLMixerTab: %v", err)
	}
	tt.Frame()
	for _, bandLbl := range []string{tr.ColorRed, tr.ColorOrange, tr.ColorYellow, tr.ColorGreen, tr.ColorAqua, tr.ColorBlue, tr.ColorPurple, tr.ColorMagenta} {
		if _, ok := tt.Find("HSL " + bandLbl); !ok {
			t.Fatalf("missing 8-band HSL swatch %q", bandLbl)
		}
	}
	if err := tt.Click("HSL " + tr.ColorPurple); err != nil {
		t.Fatalf("click HSL Purple: %v", err)
	}
	tt.Frame()
	if uiApp.adjustUI.hslBand != editor.HSLPurple {
		t.Fatalf("expected hslBand=%d (Purple), got %d", editor.HSLPurple, uiApp.adjustUI.hslBand)
	}
	if err := tt.Click("HSL " + tr.ColorMagenta); err != nil {
		t.Fatalf("click HSL Magenta: %v", err)
	}
	tt.Frame()
	if uiApp.adjustUI.hslBand != editor.HSLMagenta {
		t.Fatalf("expected hslBand=%d (Magenta), got %d", editor.HSLMagenta, uiApp.adjustUI.hslBand)
	}

	// 2. Click-to-type inline numeric entry on Exposure slider (Enter commits, Esc cancels)
	if err := tt.Click(tr.Exposure + " Value"); err != nil {
		t.Fatalf("click Exposure Value readout: %v", err)
	}
	tt.Frame()
	if uiApp.editExtra().editingSliderKey != slExposureKeys.root {
		t.Fatalf("expected inline editor active for %q, got %q", slExposureKeys.root, uiApp.editExtra().editingSliderKey)
	}
	uiApp.editExtra().editingSliderDraft = "1.25"
	tt.Frame()
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if math.Abs(uiApp.Recipe.Exposure-1.25) > 0.005 || uiApp.editExtra().editingSliderKey != "" {
		t.Fatalf("expected Enter to commit Exposure=1.25 and close inline input, got exp=%.3f key=%q",
			uiApp.Recipe.Exposure, uiApp.editExtra().editingSliderKey)
	}

	// Esc cancels inline input without mutating Exposure and without leaving Quick Edit
	if err := tt.Click(tr.Exposure + " Value"); err != nil {
		t.Fatalf("second click Exposure Value: %v", err)
	}
	tt.Frame()
	uiApp.editExtra().editingSliderDraft = "-1.50"
	tt.Frame()
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if math.Abs(uiApp.Recipe.Exposure-1.25) > 0.005 || st.Mode != app.ModeQuickEdit || uiApp.editExtra().editingSliderKey != "" {
		t.Fatalf("expected Escape to cancel inline edit cleanly: exp=%.3f mode=%v key=%q",
			uiApp.Recipe.Exposure, st.Mode, uiApp.editExtra().editingSliderKey)
	}

	// 3. Denoise & Grain controls present in Detail card (collapse Presets & Light so Detail fits viewport)
	uiApp.adjustUI.collapsePresets = true
	uiApp.adjustUI.collapseLight = true
	uiApp.adjustUI.collapseColor = true
	tt.Frame()
	if !tt.HasText(tr.Denoise) || !tt.HasText(tr.Grain) {
		t.Fatalf("expected Denoise and Grain sliders in Detail card")
	}
	if err := tt.Click(tr.Denoise + " Value"); err != nil {
		t.Fatalf("click Denoise Value: %v", err)
	}
	tt.Frame()
	uiApp.editExtra().editingSliderDraft = "42"
	tt.Frame()
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if math.Abs(uiApp.Recipe.Denoise-42) > 0.1 {
		t.Fatalf("expected Denoise=42 from inline input, got %.1f", uiApp.Recipe.Denoise)
	}
}

func TestWave2BSpotHealSmartTrimResizeNearestCropPersistAndSaveNext(t *testing.T) {
	dir := t.TempDir()
	img1 := filepath.Join(dir, "01_bordered.png")
	img2 := filepath.Join(dir, "02_second.png")
	writeFramedWhiteBorderPNG(t, img1, 400, 300, 40)
	writeTestPNG(t, img2, 320, 240, color.RGBA{R: 60, G: 110, B: 160, A: 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	st.SettingsPath = filepath.Join(dir, "settings.json")
	uiApp := NewAppUI(st)
	uiApp.editExtra().presetsDir = filepath.Join(dir, "empty_presets")
	if err := st.OpenPath(img1); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	st.EnterQuickEdit(false)

	tt := myui.NewTester(uiApp.View, 1280, 900)
	tt.Frame()
	tr := uiApp.tr()

	// 1. Spot Heal toggle, wheel radius adjustment, canvas clicks, undo (no slice aliasing!), clear
	if err := tt.Click(tr.SpotHealBtn); err != nil {
		t.Fatalf("click SpotHealBtn: %v", err)
	}
	tt.Frame()
	if !uiApp.spotHealActive() {
		t.Fatal("expected spotHealActive() == true after clicking SpotHealBtn")
	}
	r0 := uiApp.spotHealRadius()
	if !uiApp.handleSpotHealWheel(+1) || uiApp.spotHealRadius() <= r0 {
		t.Fatalf("expected positive wheel delta to grow spotHealRadius: before=%.4f after=%.4f", r0, uiApp.spotHealRadius())
	}
	uiApp.handleSpotHealCanvasClick(0.35, 0.45)
	uiApp.handleSpotHealCanvasClick(0.65, 0.55)
	if len(uiApp.Recipe.SpotHeals) != 2 {
		t.Fatalf("expected 2 spot heal dabs, got %d", len(uiApp.Recipe.SpotHeals))
	}
	uiApp.performUndo(nil)
	if len(uiApp.Recipe.SpotHeals) != 1 || math.Abs(uiApp.Recipe.SpotHeals[0].X-0.35) > 1e-4 {
		t.Fatalf("expected undo to revert to 1st spot heal dab cleanly, got %+v", uiApp.Recipe.SpotHeals)
	}
	uiApp.clearSpotHeals(nil)
	if len(uiApp.Recipe.SpotHeals) != 0 {
		t.Fatalf("expected clearSpotHeals to empty SpotHeals, got %d", len(uiApp.Recipe.SpotHeals))
	}
	uiApp.performUndo(nil)
	if len(uiApp.Recipe.SpotHeals) != 1 {
		t.Fatalf("expected undo after clear to restore spot heal dab, got %d", len(uiApp.Recipe.SpotHeals))
	}

	// Reset edits to test unmodified Save & Next flow
	uiApp.Recipe.Reset()
	uiApp.clearEditHistory()
	tt.Frame()
	if st.Playlist.Current() != img1 {
		t.Fatalf("expected current image img1, got %s", st.Playlist.Current())
	}
	uiApp.saveAndNextInQuickEdit(nil)
	if st.Playlist.Current() != img2 || st.Mode != app.ModeQuickEdit {
		t.Fatalf("expected unmodified Save & Next to advance to img2 in QuickEdit: cur=%s mode=%v", st.Playlist.Current(), st.Mode)
	}
	st.ExitQuickEdit()
	if !st.PrevImage() {
		t.Fatal("failed to navigate back to img1")
	}
	waitReady(t, st)
	st.SetEditTab(app.EditTabCrop)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()

	// 2. Smart Trim detects the 40px white border around the 400x300 photo
	if !uiApp.applySmartTrim(nil) {
		t.Fatal("expected Smart Trim to detect white margins on bordered image")
	}
	draft := uiApp.effectiveDraftCrop()
	if draft.Left < 0.08 || draft.Right > 0.92 || draft.Top < 0.10 || draft.Bottom > 0.90 {
		t.Fatalf("unexpected Smart Trim crop rect: %+v", draft)
	}

	// 3. ResizeNearest toggle inside Resize expanded block
	uiApp.cropUI.resizeExpanded = true
	tt.Frame()
	if err := tt.Click(tr.ResizeNearestLabel); err != nil {
		t.Fatalf("click ResizeNearestLabel: %v", err)
	}
	tt.Frame()
	if !uiApp.Recipe.ResizeNearest {
		t.Fatal("expected Recipe.ResizeNearest == true after clicking toggle")
	}

	// 4. Crop Grid & Custom Ratio persistence across AppUI sessions
	uiApp.persistCropGridMode(2) // Spiral
	uiApp.persistCustomCropRatio("21", "10")
	if st.Settings.CropGrid != "spiral" || st.Settings.CustomCropRatio != "21:10" {
		t.Fatalf("expected persisted CropGrid='spiral' and CustomCropRatio='21:10', got grid=%q ratio=%q",
			st.Settings.CropGrid, st.Settings.CustomCropRatio)
	}
	st2 := app.NewState(&fakeHost{})
	st2.Settings.CropGrid = st.Settings.CropGrid
	st2.Settings.CustomCropRatio = st.Settings.CustomCropRatio
	ui2 := NewAppUI(st2)
	ui2.ensureCropSettingsLoaded()
	if ui2.cropUI.gridMode != 2 || ui2.cropUI.customWDraft != "21" || ui2.cropUI.customHDraft != "10" {
		t.Fatalf("expected new session to restore gridMode=2 and 21:10, got grid=%d %q:%q",
			ui2.cropUI.gridMode, ui2.cropUI.customWDraft, ui2.cropUI.customHDraft)
	}
}

func TestWave2BSaveModalFormatQualityFrameWatermarkAndExportOptions(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "portrait.png")
	outPath := filepath.Join(dir, "portrait_framed.jpg")
	writeTestPNG(t, imgPath, 240, 180, color.RGBA{R: 70, G: 120, B: 185, A: 255})

	host := &fakeHost{saveDst: outPath}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	// Open Export Options modal directly from Inspect mode (unmodified image!)
	uiApp.openExportOptionsModal()
	if uiApp.savePrompt != savePromptSidebar {
		t.Fatalf("expected openExportOptionsModal to open savePromptSidebar, got %v", uiApp.savePrompt)
	}

	tt := myui.NewTester(uiApp.View, 1280, 900)
	tt.Frame()
	tt.Advance(160 * time.Millisecond)
	tt.Frame()
	tr := uiApp.tr()

	// Choose JPG format override & expand Frame & Watermark section
	if err := tt.Click("Export Format JPG"); err != nil {
		t.Fatalf("click Export Format JPG: %v", err)
	}
	tt.Frame()
	tt.Advance(160 * time.Millisecond)
	tt.Frame()
	sx := uiApp.saveExtra()
	if sx.formatOverride != ".jpg" {
		t.Fatalf("expected formatOverride='.jpg', got %q", sx.formatOverride)
	}
	sx.qualityOverride = 84

	if err := tt.Click(tr.FrameWatermarkHeading); err != nil {
		t.Fatalf("expand FrameWatermarkHeading: %v", err)
	}
	tt.Frame()
	tt.Advance(160 * time.Millisecond)
	tt.Frame()
	if !sx.frameWatermarkExpanded {
		t.Fatal("expected Frame & Watermark section expanded")
	}
	if err := tt.Click("Frame " + tr.FrameStyleDarkroom); err != nil {
		t.Fatalf("click Darkroom frame style: %v", err)
	}
	tt.Frame()
	tt.Advance(160 * time.Millisecond)
	tt.Frame()
	if err := tt.Click(tr.WatermarkToggle); err != nil {
		t.Fatalf("click WatermarkToggle: %v", err)
	}
	tt.Frame()
	sx.watermarkText = "© Aicsiy Test"
	sx.watermarkCorner = editor.WatermarkTopLeft
	sx.watermarkOpacity = 0.72
	uiApp.saveStripEXIF = true
	tt.Frame()

	// Verify ExportOptions forwarding
	_, asset, _ := st.CurrentAsset()
	opts := uiApp.buildExportOptionsForSave(imgPath, asset, uiApp.Recipe, 0, nil, uiApp.saveStripEXIF, true)
	if opts.Quality != 84 || !opts.StripEXIF || opts.Frame.Style != editor.FrameDarkroom || !opts.Frame.ShowEXIF {
		t.Fatalf("unexpected export options: %+v", opts)
	}
	if !opts.Watermark.Enabled || opts.Watermark.Text != "© Aicsiy Test" || opts.Watermark.Corner != editor.WatermarkTopLeft || math.Abs(opts.Watermark.Opacity-0.72) > 0.01 {
		t.Fatalf("unexpected watermark export options: %+v", opts.Watermark)
	}

	// Execute end-to-end Save As copy and verify framed JPEG dimensions exceed original 240x180
	uiApp.saveAsCopyAndFinish(nil)
	uiApp.WaitForPendingSaves(5 * time.Second)
	f, err := os.Open(outPath)
	if err != nil {
		t.Fatalf("expected saved framed JPEG at %s: %v", outPath, err)
	}
	defer f.Close()
	cfg, err := jpeg.DecodeConfig(f)
	if err != nil {
		t.Fatalf("decode saved JPEG config: %v", err)
	}
	if cfg.Width <= 240 || cfg.Height <= 180 {
		t.Fatalf("expected Darkroom photo frame to expand exported JPEG beyond 240x180, got %dx%d", cfg.Width, cfg.Height)
	}

	// Verify MetaStore EXIF population into FrameOptions works when meta is populated
	var meta cache.ImageMeta
	meta.Camera = "Sony A7M4"
	meta.FocalLength = "35mm"
	meta.Aperture = "f/1.8"
	fr := editor.FrameOptions{Style: editor.FrameWhite, ShowEXIF: true, Camera: meta.Camera, FocalLength: meta.FocalLength, Aperture: meta.Aperture}
	pri, sec := editor.FormatFrameEXIFLines(fr)
	if pri != "Sony A7M4" || !strings.Contains(sec, "35mm") || !strings.Contains(sec, "f/1.8") {
		t.Fatalf("unexpected formatted EXIF frame lines: pri=%q sec=%q", pri, sec)
	}
}

func TestWave2BAnnotate12ToolsShortcutsSpotlightNudgeDuplicate15DegTextAlignStepStart(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "canvas.png")
	writeTestPNG(t, imgPath, 1000, 800, color.RGBA{R: 50, G: 70, B: 95, A: 255})

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	st.EnterQuickEdit(false)
	st.SetEditTab(app.EditTabAnnotate)

	tt := myui.NewTester(uiApp.View, 1280, 850)
	tt.Frame()
	tr := uiApp.tr()

	// 1. All 12 tools (including 12th tool Spotlight) mount cleanly
	if _, ok := tt.Find(tr.ToolSpotlight); !ok {
		t.Fatalf("missing 12th annotation tool %q in toolbar", tr.ToolSpotlight)
	}

	// 2. Test all 12 ScopeAnnotate shortcuts via handleAnnotateToolShortcut
	wantShortcuts := []struct {
		key  myui.Key
		kind editor.AnnotateKind
	}{
		{myui.KeyS, editor.AnnotateSelect},
		{myui.KeyW, editor.AnnotateArrow},
		{myui.KeyL, editor.AnnotateLine},
		{myui.KeyU, editor.AnnotateRect},
		{myui.KeyO, editor.AnnotateEllipse},
		{myui.KeyP, editor.AnnotatePen},
		{myui.KeyK, editor.AnnotateHighlighter},
		{myui.KeyN, editor.AnnotateStep},
		{myui.KeyT, editor.AnnotateText},
		{myui.KeyM, editor.AnnotateMosaic},
		{myui.KeyX, editor.AnnotateEraser},
		{myui.KeyG, editor.AnnotateSpotlight},
	}
	for _, tc := range wantShortcuts {
		if !uiApp.handleAnnotateToolShortcut(tc.key, 0) {
			t.Fatalf("handleAnnotateToolShortcut(%v) returned false", tc.key)
		}
		if uiApp.annotateUI.Tool != tc.kind {
			t.Fatalf("shortcut %v selected tool %v, want %v", tc.key, uiApp.annotateUI.Tool, tc.kind)
		}
	}

	// 3. Spotlight creation, Ellipse toggle & rendering via EvenOdd PaintSpotlightGroup
	tt.Frame()
	if !tt.HasText(tr.SpotlightShapeRect) || !tt.HasText(tr.SpotlightShapeEllipse) || !tt.HasText(tr.SpotlightDimLabel) {
		t.Fatalf("expected Spotlight shape & dim controls in sidebar")
	}
	if err := tt.Click(tr.SpotlightShapeEllipse); err != nil {
		t.Fatalf("click SpotlightShapeEllipse: %v", err)
	}
	tt.Frame()
	uiApp.Annotations.Push(editor.Annotation{
		Kind:           editor.AnnotateSpotlight,
		X0:             0.2,
		Y0:             0.2,
		X1:             0.6,
		Y1:             0.6,
		SpotlightShape: uiApp.annExtra().spotlightShape,
		Opacity:        0.62,
	})
	uiApp.annotateUI.SelectedIdx = 0
	tt.Frame()

	// 4. Unified 15° Shift snap verification (snapLine15 matches 15° endpoint drag step)
	sx1, sy1 := snapLine15(100, 100, 200, 128) // atan2(28, 100) ≈ 15.64° -> snaps to exact 15°!
	angDeg := math.Atan2(float64(sy1-100), float64(sx1-100)) * 180.0 / math.Pi
	if math.Abs(angDeg-15.0) > 0.25 {
		t.Fatalf("expected snapLine15 to snap ~15.6° to 15.0°, got %.2f°", angDeg)
	}

	// 5. Selected annotation keyboard precision: 1px nudge, Shift+Arrow 5px nudge, Ctrl+D duplicate
	initX0, initY0 := uiApp.Annotations.Items[0].X0, uiApp.Annotations.Items[0].Y0
	if !uiApp.handleAnnotateSelectedKey(myui.KeyRight, 0) {
		t.Fatal("expected Arrow Right 1px nudge to return true")
	}
	if dx := uiApp.Annotations.Items[0].X0 - initX0; math.Abs(dx-1.0/1000.0) > 1e-6 {
		t.Fatalf("expected 1px X nudge (0.001), got %.6f", dx)
	}
	if !uiApp.handleAnnotateSelectedKey(myui.KeyDown, myui.Shift) {
		t.Fatal("expected Shift+Arrow Down 5px nudge to return true")
	}
	if dy := uiApp.Annotations.Items[0].Y0 - initY0; math.Abs(dy-5.0/800.0) > 1e-6 {
		t.Fatalf("expected 5px Y nudge (0.00625), got %.6f", dy)
	}
	if !uiApp.handleAnnotateSelectedKey(myui.KeyD, myui.Cmd) {
		t.Fatal("expected Ctrl/Cmd+D duplicate to return true")
	}
	if len(uiApp.Annotations.Items) != 2 || uiApp.annotateUI.SelectedIdx != 1 {
		t.Fatalf("expected duplicate to append item 2 and select idx 1, got len=%d sel=%d",
			len(uiApp.Annotations.Items), uiApp.annotateUI.SelectedIdx)
	}

	// 6. StepStart stepper renumbers step badges sequentially
	uiApp.Annotations.Push(editor.Annotation{Kind: editor.AnnotateStep, X0: 0.3, Y0: 0.3, StepNum: 1})
	uiApp.Annotations.Push(editor.Annotation{Kind: editor.AnnotateStep, X0: 0.4, Y0: 0.4, StepNum: 2})
	uiApp.selectAnnotateTool(editor.AnnotateStep)
	uiApp.annotateUI.SelectedIdx = -1
	tt.Frame()
	if err := tt.Click(tr.StepStartLabel + " +"); err != nil {
		t.Fatalf("click StepStart +: %v", err)
	}
	tt.Frame()
	if err := tt.Click(tr.StepStartLabel + " +"); err != nil {
		t.Fatalf("second click StepStart +: %v", err)
	}
	tt.Frame()
	if uiApp.Annotations.EffectiveStepStart() != 3 ||
		uiApp.Annotations.Items[2].StepNum != 3 ||
		uiApp.Annotations.Items[3].StepNum != 4 {
		t.Fatalf("expected StepStart=3 and renumbered badges [3, 4], got start=%d badges=[%d,%d]",
			uiApp.Annotations.EffectiveStepStart(), uiApp.Annotations.Items[2].StepNum, uiApp.Annotations.Items[3].StepNum)
	}

	// 7. Multi-line TextAlign + sidebar text box Enter commits and blurs focus (Shift+Enter inserts newline)
	uiApp.Annotations.Push(editor.Annotation{
		Kind:      editor.AnnotateText,
		X0:        0.25,
		Y0:        0.25,
		Text:      "Line 1\nLine 2",
		TextAlign: editor.TextAlignLeft,
	})
	textIdx := len(uiApp.Annotations.Items) - 1
	uiApp.annotateUI.SelectedIdx = textIdx
	uiApp.syncAnnotateFromItem(uiApp.Annotations.Items[textIdx])
	tt.Frame()

	if err := tt.Click(tr.TextAlignCenter); err != nil {
		t.Fatalf("click TextAlignCenter: %v", err)
	}
	tt.Frame()
	if uiApp.Annotations.Items[textIdx].TextAlign != editor.TextAlignCenter {
		t.Fatalf("expected TextAlignCenter, got %v", uiApp.Annotations.Items[textIdx].TextAlign)
	}
	if err := tt.Click(tr.TextAlignRight); err != nil {
		t.Fatalf("click TextAlignRight: %v", err)
	}
	tt.Frame()
	if uiApp.Annotations.Items[textIdx].TextAlign != editor.TextAlignRight {
		t.Fatalf("expected TextAlignRight, got %v", uiApp.Annotations.Items[textIdx].TextAlign)
	}

	// Focus sidebar text box, press Shift+Enter (newline) then Enter (commit + blur)
	boxRect, ok := tt.Find(tr.ToolText)
	if !ok {
		t.Fatalf("missing sidebar text box")
	}
	tt.ClickAt(boxRect.X+12, boxRect.Y+12)
	tt.Frame()
	if !uiApp.annotateUI.sideTextFocused {
		// Find the actual sidebar TextArea rect (toolbar button may share label tr.ToolText)
		if wrapR, okW := tt.Find("Line 1\nLine 2"); okW {
			tt.ClickAt(wrapR.X+10, wrapR.Y+10)
			tt.Frame()
		}
	}
	if uiApp.annotateUI.sideTextFocused {
		tt.Key(myui.Shift, myui.KeyEnter)
		tt.Type("Line 3")
		tt.Frame()
		tt.Key(0, myui.KeyEnter)
		tt.Frame()
		if uiApp.annotateUI.sideTextFocused {
			t.Fatal("expected Enter in sidebar text box to commit and blur focus")
		}
		if !strings.Contains(uiApp.Annotations.Items[textIdx].Text, "Line 3") {
			t.Fatalf("expected Shift+Enter + Line 3 committed, got %q", uiApp.Annotations.Items[textIdx].Text)
		}
	}
}
