package ui

import (
	"fmt"
	"image"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

var (
	iconSpotHeal   = strokeIcon(`<circle cx="8" cy="8" r="5.2" stroke-dasharray="2.2 1.6"/><circle cx="8" cy="8" r="1.8" fill="currentColor" stroke="none"/>`)
	iconSmartTrim  = strokeIcon(`<path d="M2.2 5.5V2.2h3.3M13.8 5.5V2.2h-3.3M2.2 10.5v3.3h3.3M13.8 10.5v3.3h-3.3"/><rect x="5" y="5" width="6" height="6" rx="1"/>`)
	iconImportFile = strokeIcon(`<path d="M8 2.5v7.5M5.2 7.2L8 10l2.8-2.8"/><path d="M3 11.5v1.8A1 1 0 0 0 4 14.3h8a1 1 0 0 0 1-1v-1.8"/>`)
	iconExportFile = strokeIcon(`<path d="M8 10V2.5M5.2 5.3L8 2.5l2.8 2.8"/><path d="M3 11.5v1.8A1 1 0 0 0 4 14.3h8a1 1 0 0 0 1-1v-1.8"/>`)
	iconLUTCube    = strokeIcon(`<path d="M8 2.2L13.2 5.2v5.6L8 13.8 2.8 10.8V5.2L8 2.2z"/><path d="M8 8v5.8M8 8l5.2-2.8M8 8L2.8 5.2"/>`)
)

// editExtraState holds Wave 2B Quick Edit state isolated per *AppUI via sync.Map (zero root.go churn).
type editExtraState struct {
	// Custom presets management & cached 96x64 live preview bitmaps
	presetsLoaded         bool
	presetsDir            string // Optional test override; empty = editor.UserPresetsDir()
	customPresets         []editor.CustomPreset
	activeCustomPresetID  string
	customPresetBmps      map[string]*myui.Bitmap
	customPresetStamp     map[string]string
	customPresetThumbPath string
	customPresetThumbSrc  *image.NRGBA
	savePresetOpen        bool
	savePresetName        string
	savePresetHandle      myui.Handle
	renamingPresetID      string
	renamePresetDraft     string
	renamePresetHandle    myui.Handle

	// Spot Heal non-destructive blemish removal tool state
	spotHealActive bool
	spotHealRadius float64 // Normalized radius relative to min(W, H), default 0.025

	// Inline numeric slider click-to-type editor state
	editingSliderKey        string
	editingSliderDraft      string
	editingSliderOrig       float64
	editingSliderHandle     myui.Handle
	editingSliderJustOpened bool

	// Crop grid & custom aspect ratio persistence sync
	cropSettingsLoaded bool

	// Optional clipboard text hooks for deterministic cross-window unit tests
	recipeClipWrite func(string)
	recipeClipRead  func() string
}

var editExtraMap sync.Map // map[*AppUI]*editExtraState

func (a *AppUI) editExtra() *editExtraState {
	if v, ok := editExtraMap.Load(a); ok {
		return v.(*editExtraState)
	}
	st := &editExtraState{
		spotHealRadius:    0.025,
		customPresetBmps:  make(map[string]*myui.Bitmap),
		customPresetStamp: make(map[string]string),
	}
	actual, _ := editExtraMap.LoadOrStore(a, st)
	return actual.(*editExtraState)
}

func (a *AppUI) releaseCustomPresetThumbCaches() {
	v, ok := editExtraMap.Load(a)
	if !ok {
		return
	}
	ex := v.(*editExtraState)
	for id, bmp := range ex.customPresetBmps {
		if bmp != nil {
			a.deferDisposeBitmaps(bmp)
		}
		delete(ex.customPresetBmps, id)
	}
	clear(ex.customPresetStamp)
	ex.customPresetThumbPath = ""
	ex.customPresetThumbSrc = nil
}

func (a *AppUI) releaseEditExtra() {
	v, ok := editExtraMap.LoadAndDelete(a)
	if !ok {
		return
	}
	ex := v.(*editExtraState)
	for id, bmp := range ex.customPresetBmps {
		if bmp != nil {
			a.deferDisposeBitmaps(bmp)
		}
		delete(ex.customPresetBmps, id)
	}
	clear(ex.customPresetStamp)
	ex.customPresetThumbPath = ""
	ex.customPresetThumbSrc = nil
	ex.customPresets = nil
}

func (a *AppUI) spotHealRadius() float64 {
	ex := a.editExtra()
	if ex.spotHealRadius <= 0 {
		ex.spotHealRadius = 0.025
	}
	return clampF64(ex.spotHealRadius, 0.005, 0.12)
}

// spotHealActive reports whether the Quick Edit Spot Heal tool is actively capturing canvas clicks.
func (a *AppUI) spotHealActive() bool {
	if a == nil || a.State == nil {
		return false
	}
	return a.State.Mode == app.ModeQuickEdit && !a.State.CropActive && a.editExtra().spotHealActive
}

// handleSpotHealCanvasClick appends a non-destructive spot heal dab at normalized [0..1] oriented image coordinates.
func (a *AppUI) handleSpotHealCanvasClick(normX, normY float64) {
	if a == nil || a.State == nil || !a.State.HasImage() {
		return
	}
	a.commitPendingText()
	a.recordEditSnapshot()
	dab := editor.SpotHeal{
		X:       clampF64(normX, 0, 1),
		Y:       clampF64(normY, 0, 1),
		Radius:  a.spotHealRadius(),
		Feather: 0.5,
		Opacity: 1.0,
		Mode:    editor.SpotHealPatch,
	}
	// Allocate a fresh backing slice so any shallow snapshot copy of Recipe stays strictly immutable.
	next := make([]editor.SpotHeal, len(a.Recipe.SpotHeals)+1)
	copy(next, a.Recipe.SpotHeals)
	next[len(next)-1] = dab
	a.Recipe.SpotHeals = next
	a.histCache.valid = false
}

// handleSpotHealWheel adjusts the active Spot Heal brush radius smoothly on scroll wheel input.
func (a *AppUI) handleSpotHealWheel(delta float32) bool {
	if !a.spotHealActive() || delta == 0 {
		return false
	}
	ex := a.editExtra()
	r := a.spotHealRadius()
	step := 0.004
	if delta < 0 {
		r -= step
	} else {
		r += step
	}
	ex.spotHealRadius = clampF64(r, 0.005, 0.12)
	return true
}

func (a *AppUI) clearSpotHeals(c *myui.Context) {
	if len(a.Recipe.SpotHeals) == 0 {
		return
	}
	a.commitPendingText()
	a.recordEditSnapshot()
	a.Recipe.SpotHeals = nil
	a.histCache.valid = false
	if c != nil {
		a.notify(c, a.tr().SpotHealClear)
	}
}

func (a *AppUI) presetDir() string {
	ex := a.editExtra()
	if strings.TrimSpace(ex.presetsDir) != "" {
		return ex.presetsDir
	}
	return editor.UserPresetsDir()
}

func (a *AppUI) reloadCustomPresets() {
	ex := a.editExtra()
	list, err := editor.ListPresetsInDir(a.presetDir())
	if err == nil {
		ex.customPresets = list
	} else {
		ex.customPresets = nil
	}
	ex.presetsLoaded = true
}

func (a *AppUI) ensureCustomPresetsLoaded() {
	ex := a.editExtra()
	if !ex.presetsLoaded {
		a.reloadCustomPresets()
	}
}

func (a *AppUI) findActiveCustomPreset() *editor.CustomPreset {
	ex := a.editExtra()
	if ex.activeCustomPresetID == "" {
		return nil
	}
	for i := range ex.customPresets {
		if ex.customPresets[i].ID == ex.activeCustomPresetID {
			return &ex.customPresets[i]
		}
	}
	ex.activeCustomPresetID = ""
	return nil
}

func (a *AppUI) ensureCustomPresetThumb(path string, thumb *image.NRGBA, cp editor.CustomPreset) *myui.Bitmap {
	if thumb == nil || cp.ID == "" {
		return nil
	}
	ex := a.editExtra()
	if ex.customPresetThumbPath != path || ex.customPresetThumbSrc != thumb {
		ex.customPresetThumbPath = path
		ex.customPresetThumbSrc = thumb
		clear(ex.customPresetStamp)
	}
	stamp := fmt.Sprintf("%s|%d", cp.FilePath, cp.UpdatedAt.UnixNano())
	if ex.customPresetStamp[cp.ID] == stamp && ex.customPresetBmps[cp.ID] != nil {
		return ex.customPresetBmps[cp.ID]
	}
	base := resampleCoverNRGBA(thumb, presetPreviewW, presetPreviewH)
	if base == nil {
		return nil
	}
	graded := renderPresetPreviewNRGBA(base, cp.Recipe)
	if graded == nil {
		return nil
	}
	if bmp := ex.customPresetBmps[cp.ID]; bmp != nil {
		bmp.Update(graded)
	} else {
		ex.customPresetBmps[cp.ID] = myui.NewBitmap(graded)
	}
	ex.customPresetStamp[cp.ID] = stamp
	return ex.customPresetBmps[cp.ID]
}

func (a *AppUI) saveCurrentAsCustomPreset(c *myui.Context, name string) (editor.CustomPreset, error) {
	tr := a.tr()
	name = strings.TrimSpace(name)
	if name == "" {
		return editor.CustomPreset{}, fmt.Errorf("empty preset name")
	}
	saved, err := editor.SavePresetInDir(a.presetDir(), name, a.Recipe)
	if err != nil {
		if c != nil {
			a.toastError(c, tr.ToastPresetFailed+": "+err.Error())
		}
		return editor.CustomPreset{}, err
	}
	ex := a.editExtra()
	ex.savePresetOpen = false
	ex.savePresetName = ""
	ex.activeCustomPresetID = saved.ID
	a.reloadCustomPresets()
	if c != nil {
		a.notify(c, fmt.Sprintf(tr.ToastPresetSavedFmt, saved.Name))
	}
	return saved, nil
}

func (a *AppUI) applyCustomPreset(cp editor.CustomPreset, amount float64) {
	a.commitPendingText()
	a.recordEditSnapshot()
	a.adjustUI.autoActive = false
	a.Recipe.ApplyCustomPreset(cp, amount)
	a.editExtra().activeCustomPresetID = cp.ID
	a.histCache.valid = false
}

func (a *AppUI) renameCustomPreset(c *myui.Context, idOrPath, newName string) (editor.CustomPreset, error) {
	tr := a.tr()
	renamed, err := editor.RenamePresetInDir(a.presetDir(), idOrPath, newName)
	if err != nil {
		if c != nil {
			a.toastError(c, tr.ToastPresetFailed+": "+err.Error())
		}
		return editor.CustomPreset{}, err
	}
	ex := a.editExtra()
	ex.renamingPresetID = ""
	ex.renamePresetDraft = ""
	ex.activeCustomPresetID = renamed.ID
	a.reloadCustomPresets()
	return renamed, nil
}

func (a *AppUI) deleteCustomPreset(c *myui.Context, cp editor.CustomPreset) error {
	tr := a.tr()
	idOrPath := cp.ID
	if idOrPath == "" {
		idOrPath = cp.FilePath
	}
	if err := editor.DeletePresetInDir(a.presetDir(), idOrPath); err != nil {
		if c != nil {
			a.toastError(c, tr.ToastPresetFailed+": "+err.Error())
		}
		return err
	}
	ex := a.editExtra()
	if ex.activeCustomPresetID == cp.ID {
		ex.activeCustomPresetID = ""
	}
	if bmp := ex.customPresetBmps[cp.ID]; bmp != nil {
		a.deferDisposeBitmaps(bmp)
		delete(ex.customPresetBmps, cp.ID)
	}
	delete(ex.customPresetStamp, cp.ID)
	a.reloadCustomPresets()
	if c != nil {
		a.notify(c, fmt.Sprintf(tr.ToastPresetDeletedFmt, cp.Name))
	}
	return nil
}

func (a *AppUI) importCustomPresetFromPath(c *myui.Context, srcPath string) (editor.CustomPreset, error) {
	tr := a.tr()
	imported, err := editor.ImportPresetFileToDir(a.presetDir(), srcPath)
	if err != nil {
		if c != nil {
			a.toastError(c, tr.ToastPresetFailed+": "+err.Error())
		}
		return editor.CustomPreset{}, err
	}
	a.reloadCustomPresets()
	if c != nil {
		a.notify(c, tr.ToastPresetImported)
	}
	return imported, nil
}

func (a *AppUI) exportCustomPresetToPath(c *myui.Context, cp editor.CustomPreset, dstPath string) error {
	tr := a.tr()
	if err := editor.ExportPresetFile(cp, dstPath); err != nil {
		if c != nil {
			a.toastError(c, tr.ToastPresetFailed+": "+err.Error())
		}
		return err
	}
	if c != nil {
		a.notify(c, tr.ToastPresetExported)
	}
	return nil
}

func (a *AppUI) loadCubeLUTFromPath(c *myui.Context, path string) error {
	tr := a.tr()
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	lut, err := editor.LoadCubeLUTCached(path)
	if err != nil {
		if c != nil {
			a.toastError(c, tr.ToastLUTFailed+": "+err.Error())
		}
		return err
	}
	a.commitPendingText()
	a.recordEditSnapshot()
	a.Recipe.LUTPath = path
	if a.Recipe.LUTIntensity <= 0.05 {
		a.Recipe.LUTIntensity = 100
	}
	a.Recipe.ActivePreset = editor.FilmOriginal
	a.editExtra().activeCustomPresetID = ""
	a.adjustUI.autoActive = false
	a.histCache.valid = false
	name := strings.TrimSpace(lut.Title)
	if name == "" {
		name = filepath.Base(path)
	}
	if c != nil {
		a.notify(c, fmt.Sprintf(tr.ToastLUTLoadedFmt, name))
	}
	return nil
}

func (a *AppUI) clearCubeLUT() {
	if a.Recipe.LUTPath == "" {
		return
	}
	a.commitPendingText()
	a.recordEditSnapshot()
	a.Recipe.LUTPath = ""
	a.Recipe.LUTIntensity = 100
	if a.grader != nil {
		a.grader.ClearLUTCache()
	}
	a.histCache.valid = false
}

func cropGridModeToSetting(m uint8) string {
	switch m {
	case 1:
		return "golden"
	case 2:
		return "spiral"
	case 3:
		return "diag"
	case 4:
		return "center"
	case 5:
		return "none"
	default:
		return "thirds"
	}
}

func settingToCropGridMode(s string) uint8 {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "golden":
		return 1
	case "spiral":
		return 2
	case "diag":
		return 3
	case "center":
		return 4
	case "none":
		return 5
	default:
		return 0
	}
}

func parseCustomRatioSetting(s string) (wStr, hStr string, ratio float64, ok bool) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return "", "", 0, false
	}
	ws := strings.TrimSpace(parts[0])
	hs := strings.TrimSpace(parts[1])
	rw, e1 := strconv.ParseFloat(ws, 64)
	rh, e2 := strconv.ParseFloat(hs, 64)
	if e1 != nil || e2 != nil || rw <= 0.01 || rh <= 0.01 {
		return "", "", 0, false
	}
	return ws, hs, clampF64(rw/rh, 0.05, 20.0), true
}

func (a *AppUI) ensureCropSettingsLoaded() {
	if a == nil || a.State == nil {
		return
	}
	ex := a.editExtra()
	if ex.cropSettingsLoaded {
		return
	}
	ex.cropSettingsLoaded = true
	if strings.TrimSpace(a.State.Settings.CropGrid) != "" {
		a.cropUI.gridMode = settingToCropGridMode(a.State.Settings.CropGrid)
	}
	if ws, hs, ratio, ok := parseCustomRatioSetting(a.State.Settings.CustomCropRatio); ok {
		if a.cropUI.customWDraft == "" && a.cropUI.customHDraft == "" {
			a.cropUI.customWDraft = ws
			a.cropUI.customHDraft = hs
		}
		if a.Recipe.CustomAspect <= 0 {
			a.Recipe.CustomAspect = ratio
		}
	}
}

func (a *AppUI) persistCropGridMode(m uint8) {
	if a == nil || a.State == nil {
		return
	}
	a.cropUI.gridMode = m % 6
	a.State.Settings.CropGrid = cropGridModeToSetting(a.cropUI.gridMode)
	a.State.PersistSettings()
}

func (a *AppUI) persistCustomCropRatio(wStr, hStr string) {
	if a == nil || a.State == nil {
		return
	}
	ws := strings.TrimSpace(wStr)
	hs := strings.TrimSpace(hStr)
	if ws == "" || hs == "" {
		return
	}
	a.State.Settings.CustomCropRatio = ws + ":" + hs
	a.State.PersistSettings()
}

func orientNRGBAForTrim(src *image.NRGBA, rot90 int, flipH, flipV bool) *image.NRGBA {
	if src == nil {
		return nil
	}
	rot := ((rot90 % 360) + 360) % 360
	if rot == 0 && !flipH && !flipV {
		return src
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	ow, oh := sw, sh
	if rot == 90 || rot == 270 {
		ow, oh = sh, sw
	}
	out := image.NewNRGBA(image.Rect(0, 0, ow, oh))
	for y := 0; y < oh; y++ {
		for x := 0; x < ow; x++ {
			ox, oy := x, y
			if flipH {
				ox = ow - 1 - ox
			}
			if flipV {
				oy = oh - 1 - oy
			}
			var sx, sy int
			switch rot {
			case 90:
				sx, sy = oy, sh-1-ox
			case 180:
				sx, sy = sw-1-ox, sh-1-oy
			case 270:
				sx, sy = sw-1-oy, ox
			default:
				sx, sy = ox, oy
			}
			sOff := (b.Min.Y+sy-b.Min.Y)*src.Stride + (b.Min.X+sx-b.Min.X)*4
			dOff := y*out.Stride + x*4
			copy(out.Pix[dOff:dOff+4], src.Pix[sOff:sOff+4])
		}
	}
	return out
}

func (a *AppUI) applySmartTrim(c *myui.Context) bool {
	if a == nil || a.State == nil {
		return false
	}
	tr := a.tr()
	_, asset, _ := a.State.CurrentAsset()
	if asset == nil {
		if c != nil {
			a.notify(c, tr.ToastSmartTrimNone)
		}
		return false
	}
	src := asset.Preview
	if src == nil {
		src = asset.Thumb
	}
	if src == nil {
		if c != nil {
			a.notify(c, tr.ToastSmartTrimNone)
		}
		return false
	}
	oriented := orientNRGBAForTrim(src, a.State.Viewport.Rotation90, a.Recipe.FlipH, a.Recipe.FlipV)
	trimmed, ok := editor.SmartTrimCropRect(oriented, 18)
	if !ok || trimmed.IsFull() {
		if c != nil {
			a.notify(c, tr.ToastSmartTrimNone)
		}
		return false
	}
	a.commitPendingText()
	a.Recipe.Aspect = editor.AspectFree
	a.Recipe.CustomAspect = 0
	a.Recipe.CropBase = editor.FullCrop()
	a.setDraftCrop(trimmed)
	a.cropUI.resetDrafts()
	a.State.Viewport.Fit()
	return true
}

func (a *AppUI) saveAndNextInQuickEdit(c *myui.Context) {
	if a == nil || a.State == nil || a.State.Playlist.Len() <= 1 || a.saveInFlight.Load() {
		return
	}
	a.commitPendingText()
	prevTab := a.State.EditTab
	restoreQuickEdit := func() {
		a.State.SetEditTab(prevTab)
	}
	if !a.hasUnsavedEdits() {
		a.State.ExitQuickEdit()
		_ = a.State.NextImage()
		restoreQuickEdit()
		return
	}
	a.pendingSwitchAction = func() {
		if a.State.NextImage() {
			restoreQuickEdit()
		}
	}
	a.initSaveModalOpts()
	a.savePrompt = savePromptSwitch
}

// CropUIState stores transient Crop sidebar, straighten ruler & pending crop box state.
type CropUIState struct {
	draftValid      bool
	draftCrop       editor.CropRect
	wDraft          string
	hDraft          string
	lastSyncOutW    int
	lastSyncOutH    int
	lastSyncOutWStr string
	lastSyncOutHStr string
	wFocused        bool
	hFocused        bool
	lockExactAspect bool
	customWDraft    string
	customHDraft    string
	customWFocused  bool
	customHFocused  bool
	gridMode        uint8 // 0=Thirds, 1=Golden, 2=Spiral, 3=Diagonal, 4=CenterCross, 5=None
	spiralFlip      uint8 // 0..3 quadrant orientation (Shift+O)
	resizeExpanded  bool

	rulerActive   bool
	rulerDragging bool
	rulerX0       float32
	rulerY0       float32
	rulerX1       float32
	rulerY1       float32
}

func (s *CropUIState) resetDrafts() {
	s.wDraft = ""
	s.hDraft = ""
	s.lastSyncOutW = 0
	s.lastSyncOutH = 0
	s.lastSyncOutWStr = ""
	s.lastSyncOutHStr = ""
	s.wFocused = false
	s.hFocused = false
}

type sliderKeySet struct {
	root string
	hdr  string
	rst  string
	base string
}

func makeSliderKeys(root string) sliderKeySet {
	return sliderKeySet{root: root, hdr: root + "-hdr", rst: root + "-rst", base: root + "-base"}
}

type adjustCardKeySet struct {
	root   string
	hdr    string
	toggle string
	rst    string
	body   string
}

func makeAdjustCardKeys(root string) adjustCardKeySet {
	return adjustCardKeySet{root: root, hdr: root + "-hdr", toggle: root + "-toggle", rst: root + "-rst", body: root + "-body"}
}

var (
	signedIntReadouts [101]string
	pctIntReadouts    [101]string

	cardPresetsKeys = makeAdjustCardKeys("qe-presets-sec")
	cardLightKeys   = makeAdjustCardKeys("grp-light")
	cardColorKeys   = makeAdjustCardKeys("grp-color")
	cardOpticsKeys  = makeAdjustCardKeys("grp-optics")

	slExposureKeys   = makeSliderKeys("sl-exposure")
	slContrastKeys   = makeSliderKeys("sl-contrast")
	slHighlightsKeys = makeSliderKeys("sl-highlights")
	slShadowsKeys    = makeSliderKeys("sl-shadows")
	slWhitesKeys     = makeSliderKeys("sl-whites")
	slBlacksKeys     = makeSliderKeys("sl-blacks")
	slWarmthKeys     = makeSliderKeys("sl-warmth")
	slTintKeys       = makeSliderKeys("sl-tint")
	slVibranceKeys   = makeSliderKeys("sl-vibrance")
	slSaturationKeys = makeSliderKeys("sl-saturation")
	slClarityKeys    = makeSliderKeys("sl-clarity")
	slDehazeKeys     = makeSliderKeys("sl-dehaze")
	slSharpnessKeys    = makeSliderKeys("sl-sharpness")
	slVignetteKeys     = makeSliderKeys("sl-vignette")
	slDenoiseKeys      = makeSliderKeys("sl-denoise")
	slGrainKeys        = makeSliderKeys("sl-grain")
	slLUTIntensityKeys = makeSliderKeys("sl-lut-intensity")

	hslHueSliderKeys = [editor.HSLBandCount]sliderKeySet{
		makeSliderKeys("sl-hsl-hue-0"), makeSliderKeys("sl-hsl-hue-1"), makeSliderKeys("sl-hsl-hue-2"),
		makeSliderKeys("sl-hsl-hue-3"), makeSliderKeys("sl-hsl-hue-4"), makeSliderKeys("sl-hsl-hue-5"),
		makeSliderKeys("sl-hsl-hue-6"), makeSliderKeys("sl-hsl-hue-7"),
	}
	hslSatSliderKeys = [editor.HSLBandCount]sliderKeySet{
		makeSliderKeys("sl-hsl-sat-0"), makeSliderKeys("sl-hsl-sat-1"), makeSliderKeys("sl-hsl-sat-2"),
		makeSliderKeys("sl-hsl-sat-3"), makeSliderKeys("sl-hsl-sat-4"), makeSliderKeys("sl-hsl-sat-5"),
		makeSliderKeys("sl-hsl-sat-6"), makeSliderKeys("sl-hsl-sat-7"),
	}
	hslLumSliderKeys = [editor.HSLBandCount]sliderKeySet{
		makeSliderKeys("sl-hsl-lum-0"), makeSliderKeys("sl-hsl-lum-1"), makeSliderKeys("sl-hsl-lum-2"),
		makeSliderKeys("sl-hsl-lum-3"), makeSliderKeys("sl-hsl-lum-4"), makeSliderKeys("sl-hsl-lum-5"),
		makeSliderKeys("sl-hsl-lum-6"), makeSliderKeys("sl-hsl-lum-7"),
	}

	filmPresetBarKeys = [2]string{"film-preset-bar-0", "film-preset-bar-1"}
)

func init() {
	for i := range 101 {
		v := i - 50
		if v > 0 {
			signedIntReadouts[i] = "+" + strconv.Itoa(v)
		} else {
			signedIntReadouts[i] = strconv.Itoa(v)
		}
		pctIntReadouts[i] = strconv.Itoa(i)
	}
}

func formatEVReadout(v float64) string {
	if math.Abs(v) < 0.02 {
		return "0.0"
	}
	if v > 0 {
		return fmt.Sprintf("+%.2f", v)
	}
	return fmt.Sprintf("%.2f", v)
}

func formatSignedInt(v float64) string {
	iv := int(math.Round(v))
	if iv >= -50 && iv <= 50 {
		return signedIntReadouts[iv+50]
	}
	if iv > 0 {
		return fmt.Sprintf("+%d", iv)
	}
	return fmt.Sprintf("%d", iv)
}

func formatPctInt(v float64) string {
	iv := int(math.Round(v))
	if iv >= 0 && iv <= 100 {
		return pctIntReadouts[iv]
	}
	return fmt.Sprintf("%d", iv)
}

func cropHitKey(part string) string {
	switch part {
	case "tl":
		return "crop-hit-tl"
	case "tr":
		return "crop-hit-tr"
	case "bl":
		return "crop-hit-bl"
	case "br":
		return "crop-hit-br"
	case "l":
		return "crop-hit-l"
	case "r":
		return "crop-hit-r"
	case "t":
		return "crop-hit-t"
	case "b":
		return "crop-hit-b"
	case "move":
		return "crop-hit-move"
	case "rot-tl":
		return "crop-hit-rot-tl"
	case "rot-tr":
		return "crop-hit-rot-tr"
	case "rot-bl":
		return "crop-hit-rot-bl"
	case "rot-br":
		return "crop-hit-rot-br"
	default:
		return "crop-hit-" + part
	}
}

// CropDragState tracks active dragging of crop handles, outer-corner freehand rotation, or split curtain.
type CropDragState struct {
	handle     string // "", "tl", "tr", "bl", "br", "l", "r", "t", "b", "move", "rot", "split"
	startX     float32
	startY     float32
	startCrop  editor.CropRect
	startAngle float64
	startRad   float64
}

// toggleAutoEnhance analyzes the active image's luminance percentiles & neutral cast in <1ms,
// writing balanced non-destructive sliders into Recipe (or restoring pre-Auto sliders when clicked again).
func (a *AppUI) toggleAutoEnhance(c *myui.Context) {
	a.commitPendingText()
	if a.adjustUI.autoActive {
		a.recordEditSnapshot()
		a.Recipe.CopyColorGradeFrom(a.adjustUI.preAutoRecipe)
		a.adjustUI.autoActive = false
		a.histCache.valid = false
		return
	}
	_, asset, _ := a.State.CurrentAsset()
	if asset == nil || asset.Thumb == nil {
		return
	}
	a.recordEditSnapshot()
	a.adjustUI.preAutoRecipe = a.Recipe
	enhanced := editor.AnalyzeAutoEnhance(asset.Thumb, a.Recipe)
	a.Recipe.CopyColorGradeFrom(enhanced)
	a.adjustUI.autoActive = true
	a.adjustUI.wbPickerActive = false
	a.histCache.valid = false
}

func (a *AppUI) writeRecipeClipboardText(c *myui.Context, text string) {
	ex := a.editExtra()
	if ex.recipeClipWrite != nil {
		ex.recipeClipWrite(text)
		return
	}
	if c != nil {
		c.WriteClipboard(text)
	}
}

func (a *AppUI) readRecipeClipboardText(c *myui.Context) string {
	ex := a.editExtra()
	if ex.recipeClipRead != nil {
		return ex.recipeClipRead()
	}
	if c != nil {
		return c.ReadClipboard()
	}
	return ""
}

func (a *AppUI) copyEditRecipe(c *myui.Context) {
	a.copyColorRecipe(c)
}

func (a *AppUI) pasteEditRecipe(c *myui.Context) {
	a.pasteColorRecipe(c)
}

func (a *AppUI) copyColorRecipe(c *myui.Context) {
	if !a.State.HasImage() {
		return
	}
	a.commitPendingText()
	a.copiedRecipe = a.Recipe.Clone()
	a.hasCopiedRecipe = true
	if encoded, err := editor.EncodeRecipeClipboard(a.Recipe); err == nil {
		a.writeRecipeClipboardText(c, encoded)
	}
	if c != nil {
		a.notify(c, a.tr().ToastCopiedRecipe)
	}
}

func (a *AppUI) pasteColorRecipe(c *myui.Context) {
	if !a.State.HasImage() {
		return
	}
	var src editor.Recipe
	var ok bool
	if clip := a.readRecipeClipboardText(c); clip != "" {
		if decoded, valid := editor.DecodeRecipeClipboard(clip); valid {
			src = decoded
			ok = true
		}
	}
	if !ok && a.hasCopiedRecipe {
		src = a.copiedRecipe.Clone()
		ok = true
	}
	if !ok {
		return
	}
	a.commitPendingText()
	if !a.Recipe.ColorEqualApprox(src) {
		a.recordEditSnapshot()
		a.Recipe.CopyColorGradeFrom(src)
		a.adjustUI.autoActive = false
		a.adjustUI.wbPickerActive = false
		a.editExtra().activeCustomPresetID = ""
		a.histCache.valid = false
	}
	if c != nil {
		a.notify(c, a.tr().ToastPastedRecipe)
	}
}

func (a *AppUI) swapCropAspectOrientation() {
	st := a.State
	_, asset, _ := st.CurrentAsset()
	var imgW, imgH float64 = 1600, 1000
	if asset != nil {
		srcW, srcH := asset.SourceDimensions()
		ew, eh := st.Viewport.EffectiveSize(float32(srcW), float32(srcH))
		imgW, imgH = float64(ew), float64(eh)
	}
	base := a.Recipe.EffectiveCropBase()
	draft := a.effectiveDraftCrop()
	baseW := imgW * base.Width()
	baseH := imgH * base.Height()

	a.commitPendingText()
	a.cropUI.rulerActive = false
	a.cropUI.rulerDragging = false
	a.adjustUI.wbPickerActive = false
	a.adjustUI.wbHoverValid = false
	st.SetEditTab(app.EditTabCrop)
	a.Recipe.SplitCompare = false
	if a.Recipe.Aspect == editor.AspectCustom && a.Recipe.CustomAspect > 0 {
		a.Recipe.CustomAspect = 1.0 / a.Recipe.CustomAspect
		a.cropUI.customWDraft, a.cropUI.customHDraft = a.cropUI.customHDraft, a.cropUI.customWDraft
		a.persistCustomCropRatio(a.cropUI.customWDraft, a.cropUI.customHDraft)
		fitted := editor.FitCropToAspect(baseW, baseH, a.Recipe.CustomAspect)
		a.setDraftCrop(base.SubCrop(fitted))
	} else {
		swapped := a.Recipe.Aspect.SwapOrientation()
		if swapped != a.Recipe.Aspect {
			a.Recipe.Aspect = swapped
			ratio := swapped.RatioFor(baseW, baseH)
			if swapped == editor.AspectOriginal && imgH > 0 {
				ratio = imgW / imgH
			}
			fitted := editor.FitCropToAspect(baseW, baseH, ratio)
			a.setDraftCrop(base.SubCrop(fitted))
		} else if baseW > 0 && baseH > 0 {
			curW := imgW * draft.Width()
			curH := imgH * draft.Height()
			if curW > 0 && curH > 0 {
				fitted := editor.FitCropToAspect(baseW, baseH, curH/curW)
				a.setDraftCrop(base.SubCrop(fitted))
			}
		}
	}
	a.cropUI.resetDrafts()
	st.Viewport.Fit()
}

func (a *AppUI) cycleCropGridOverlay(flipSpiral bool) {
	a.ensureCropSettingsLoaded()
	if flipSpiral {
		if a.cropUI.gridMode != 2 {
			a.persistCropGridMode(2)
		} else {
			a.cropUI.spiralFlip = (a.cropUI.spiralFlip + 1) % 4
		}
		return
	}
	a.persistCropGridMode((a.cropUI.gridMode + 1) % 6)
}

func (a *AppUI) nudgeDraftCrop(dxNorm, dyNorm float64) bool {
	base := a.Recipe.EffectiveCropBase()
	draft := a.effectiveDraftCrop()
	local := base.Relativize(draft)
	if local.IsFull() {
		return false
	}
	w, h := local.Width(), local.Height()
	nl := clampF64(local.Left+dxNorm, 0, 1-w)
	nt := clampF64(local.Top+dyNorm, 0, 1-h)
	a.setDraftCrop(base.SubCrop(editor.CropRect{Left: nl, Top: nt, Right: nl + w, Bottom: nt + h}))
	return true
}

// buildEditSidebarTabs renders the fixed 3-step workspace switcher [ 调色 | 裁剪 | 标注 ] at the top of
// the right editing drawer. Leaving Crop automatically commits any pending crop box so edits are never lost.
func (a *AppUI) buildEditSidebarTabs(c *myui.Context, drawerW float32) {
	fontSize := float32(11.5)
	if drawerW < 260 {
		fontSize = 10.5
	}
	st := a.State
	tr := a.tr()

	curTab := app.EditTabAdjust
	if st.Mode == app.ModeAnnotate {
		curTab = app.EditTabAnnotate
	} else if st.CropActive {
		curTab = app.EditTabCrop
	}

	hasGeo := a.Recipe.HasGeometryEdits() || a.hasPendingCrop() || a.editRotation90 != 0
	hasColor := a.Recipe.HasColorEdits()
	hasAnn := a.hasAnnotations()

	tabs := [3]struct {
		tab      app.EditTab
		key      string
		ico      *myui.SVG
		label    string
		tip      string
		modified bool
	}{
		{app.EditTabAdjust, "edtab-adjust", IconSliders, tr.EditTabAdjust, tr.AdjustTabTip, hasColor},
		{app.EditTabCrop, "edtab-crop", IconCrop, tr.CropTool, a.tipSC(tr.CropTabTip, app.ShortcutCropTab), hasGeo},
		{app.EditTabAnnotate, "edtab-annotate", IconAnnotate, tr.AnnotateTool, a.tipSC(tr.AnnotateTabTip, app.ShortcutAnnotateTab), hasAnn},
	}

	// Authentic Windows 11 Photos stacked icon-over-label borderless Editor tabs
	// (clean icon above text + short centered accent pill underline, zero heavy segmented track).
	sidePad := drawerSidePadding(drawerW)
	myui.Column(c.Key("qe-sidebar-tabs-hdr")).FillWidth().Shrink(0).Children(func() {
		myui.Row(c.Key("qe-sidebar-tabs-track")).
			FillWidth().Height(54).Padding(4, sidePad, 0, sidePad).Gap(4).
			AlignItems(myui.Stretch).
			Children(func() {
				for _, item := range tabs {
					item := item
					act := curTab == item.tab
					btn := myui.Box(c.Key(item.key)).
						Grow(1).FillHeight().
						Radius(RadiusControl).
						Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
						Cursor(myui.CursorPointer).
						Tooltip(item.tip).
						Label(item.label)
					hov := btn.Hovered()
					fg := ColorTextMuted
					icoCol := ColorTextMuted
					weight := 500
					if act {
						fg = ColorTextPrimary
						icoCol = ColorTextPrimary
						weight = 600
					} else if hov {
						btn.Background(ColorChromeHoverBg)
						fg = ColorTextSecondary
						icoCol = ColorTextSecondary
					}
					btn.Children(func() {
						myui.Column(c).Fill().Padding(0, 0, 4, 0).Gap(4).
							AlignItems(myui.Center).Justify(myui.Center).
							Children(func() {
								myui.Icon(c, item.ico).Size(16, 16).TextColor(icoCol).Shrink(0)
								myui.Row(c).Gap(3).AlignItems(myui.Center).Children(func() {
									myui.Text(c, item.label).FontSize(fontSize-0.5).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
									if !act && item.modified {
										myui.Box(c).Size(4.5, 4.5).Radius(2.25).Background(ColorAccentCyan).Shrink(0)
									}
								})
							})
						if act {
							myui.Row(c).Absolute().Bottom(2).Left(0).Right(0).Justify(myui.Center).PassThrough().Children(func() {
								myui.Box(c).Width(20).Height(3).Radius(1.5).Background(ColorAccentCyan)
							})
						}
					})
					if btn.Clicked() && !act {
						a.commitPendingText()
						a.adjustUI.wbPickerActive = false
						a.editExtra().spotHealActive = false
						a.cropUI.rulerActive = false
						a.cropUI.rulerDragging = false
						if curTab == app.EditTabCrop && item.tab != app.EditTabCrop {
							if a.hasPendingCrop() {
								a.applyCrop()
							} else {
								a.syncCropDraftFromRecipe()
							}
						}
						if item.tab != app.EditTabAdjust {
							a.Recipe.SplitCompare = false
						}
						st.SetEditTab(item.tab)
					}
				}
			})
		myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
	})
}

// buildEditSidebarFooter renders the persistent 48px bottom action bar [Reset] [❐] [Save Ctrl+S]
// aligned strictly along the same horizontal 1px bottom horizon as the stage's 48px docked bar.
func (a *AppUI) buildEditSidebarFooter(c *myui.Context, drawerW float32) {
	sidePad := drawerSidePadding(drawerW)
	st := a.State
	tr := a.tr()
	modified := a.hasUnsavedEdits()

	const footerBtnH = float32(32)
	const footerBtnR = RadiusInput // 6: crisp desktop button aligned with studio geometry

	// Exact 52px height + BorderWidth(1,0,0,0) aligns pixel-for-pixel with the stage's 52px docked bar!
	myui.Row(c.Key("qe-footer")).FillWidth().Height(editBottomBarHeight).
		BorderWidth(1, 0, 0, 0).BorderColor(ColorHairline).
		Padding(9, sidePad, 10, sidePad).Gap(8).AlignItems(myui.Center).Shrink(0).Children(func() {
		resetBtn := myui.Row(c.Key("qe-reset")).
			Height(footerBtnH).Padding(0, 13).Center().Radius(footerBtnR).
			Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
			Label(tr.Reset)
		resetCol := ColorTextDisabled
		if modified {
			resetBtn.Cursor(myui.CursorPointer)
			resetCol = ColorTextPrimary
			if resetBtn.Hovered() {
				resetBtn.Background(ColorControlHoverBg).Border(1, ColorControlHoverBorder)
			} else {
				resetBtn.Background(ColorControlFillBg).Border(1, ColorControlBorder)
			}
		} else {
			resetBtn.Background(ColorSurfaceSubtle).Border(1, ColorHairline)
		}
		resetBtn.Children(func() {
			myui.Text(c, tr.Reset).FontSize(12).FontWeight(500).TextColor(resetCol).NoWrap().Shrink(0)
		})
		if resetBtn.Clicked() && modified {
			a.commitPendingText()
			a.recordEditSnapshot()
			a.Recipe.Reset()
			a.adjustUI.autoActive = false
			a.adjustUI.resetTransient()
			ex := a.editExtra()
			ex.spotHealActive = false
			ex.activeCustomPresetID = ""
			ex.editingSliderKey = ""
			if a.grader != nil {
				a.grader.ClearLUTCache()
			}
			a.cropUI.rulerActive = false
			a.cropUI.rulerDragging = false
			a.dial.mode = DialModeStraighten
			a.editRotation90 = 0
			st.Viewport.Rotation90 = 0
			st.Viewport.FlipH = false
			st.Viewport.FlipV = false
			a.syncCropDraftFromRecipe()
			a.Annotations.Items = nil
			a.annotateUI.SelectedIdx = -1
			a.annotateUI.clearMosaicCache()
			a.resizeWDraft = ""
			a.resizeHDraft = ""
			a.resizeLastW = 0
			a.resizeLastH = 0
			a.histCache.valid = false
			if st.Mode == app.ModeQuickEdit {
				st.CropActive = st.EditTab == app.EditTabCrop
			}
			st.Viewport.Fit()
		}

		copyBtn := myui.Box(c.Key("qe-copy")).
			Size(footerBtnH, footerBtnH).Center().Shrink(0).Radius(footerBtnR).
			Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
			Cursor(myui.CursorPointer).
			Tooltip(a.tipSC(tr.MenuCopyImage+" ("+cmdKeySymbol()+"C)", app.ShortcutCopyImage)).
			Label(tr.MenuCopyImage)
		if copyBtn.Hovered() {
			copyBtn.Background(ColorControlHoverBg).Border(1, ColorControlHoverBorder)
		} else {
			copyBtn.Background(ColorControlFillBg).Border(1, ColorControlBorder)
		}
		copyBtn.Children(func() {
			myui.Icon(c, IconCopy).Size(14, 14).TextColor(ColorTextPrimary)
		})
		if copyBtn.Clicked() {
			a.commitPendingText()
			if st.Mode == app.ModeQuickEdit && st.CropActive && a.hasPendingCrop() {
				a.applyCrop()
			}
			a.copyEditedToClipboard(c)
		}

		saveBtn := myui.Row(c.Key("qe-save-copy")).
			Grow(1).Height(footerBtnH).Padding(0, 14).Gap(6).
			Center().Radius(footerBtnR).
			Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
			Cursor(myui.CursorPointer).
			Tooltip(a.tipSC(tr.SaveActionTip, app.ShortcutSave)).
			Label(tr.SaveActionBtn)
		saveFg := ColorTextPrimary
		if modified {
			// Authentic Windows 11 Photos primary CTA: bright luminous accent fill + crisp WCAG-contrasting text
			saveFg = ColorAccentText
			switch {
			case saveBtn.Pressed():
				saveBtn.Background(ColorAccentBtnPressed).Border(1, ColorAccentBtnPressed)
			case saveBtn.Hovered():
				saveBtn.Background(ColorAccentBtnHover).Border(1, ColorAccentBtnHover)
			default:
				saveBtn.Background(ColorAccentBtnBg).Border(1, ColorAccentBtnBg)
			}
		} else {
			if saveBtn.Hovered() {
				saveBtn.Background(ColorControlHoverBg).Border(1, ColorControlHoverBorder)
			} else {
				saveBtn.Background(ColorControlFillBg).Border(1, ColorControlBorder)
			}
		}
		saveBtn.Children(func() {
			myui.Text(c, tr.SaveActionBtn).FontSize(12.5).FontWeight(600).TextColor(saveFg).NoWrap().Shrink(0)
		})
		if saveBtn.Clicked() {
			a.openSaveChoiceModal(c)
		}

		// Convenient Save & Next (or instant Next when unmodified) for rapid multi-photo grading flow
		if st.Playlist.Len() > 1 {
			nextLabel := stripTrailingShortcutSuffix(tr.NextImageTip)
			nextTip := tr.NextImageTip
			if modified {
				nextLabel = tr.SaveActionBtn + " → " + nextLabel
				nextTip = nextLabel
			}
			nextBtn := myui.Box(c.Key("qe-save-next")).
				Size(footerBtnH, footerBtnH).Center().Shrink(0).Radius(footerBtnR).
				Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
				Cursor(myui.CursorPointer).
				Tooltip(nextTip).
				Label(nextLabel)
			if nextBtn.Hovered() {
				nextBtn.Background(ColorControlHoverBg).Border(1, ColorControlHoverBorder)
			} else {
				nextBtn.Background(ColorControlFillBg).Border(1, ColorControlBorder)
			}
			nextIcoCol := ColorTextPrimary
			if !modified {
				nextIcoCol = ColorTextSecondary
			}
			nextBtn.Children(func() {
				myui.Icon(c, IconChevronRight).Size(14, 14).TextColor(nextIcoCol)
			})
			if nextBtn.Clicked() {
				a.saveAndNextInQuickEdit(c)
			}
		}
	})
}

// buildQuickEditDockView renders the contextual bottom stage dock for Quick Edit:
//   - Crop tab: balanced 2-capsule triad flanking StraightenDial:
//     Wide:   [ ↺ ↻ | ⇆ ⇅ | ⟲ ⏢ ⏥ ] · ( Dial ) · [ 📏 拉直  ↺ | ✓ 应用裁剪 ]
//     Narrow: [ ↺ ↻ | ⇆ ⇅ | ⟲ ⏢ ⏥ | 📏 ↺ ]  [ ✓ 应用裁剪 ] above ( Dial )
func (a *AppUI) buildQuickEditDockView(c *myui.Context, stageW float32) {
	st := a.State
	tr := a.tr()

	// Adjust tools sit directly as a frameless, centered bare toolbar on the continuous window floor
	// (matching the bare top bar and Viewer bottom bar — zero boxed pill clutter).
	if !st.CropActive {
		clipOn := a.grader != nil && a.grader.ShowClip
		compact := a.effectiveLayoutStageW(stageW) < 620
		iconSize, gap, dividerMargin := bottomDockIconSize, float32(3), float32(4)
		if compact {
			iconSize, gap, dividerMargin = bottomDockCompactIcon, 2, 2
		}

		wrap := myui.Row(c.Key("qe-adjust-dock-wrap")).
			Absolute().Bottom(0).Left(0).Right(0).
			Height(editBottomBarHeight).
			Justify(myui.Center).AlignItems(myui.Center).PassThrough()
		wrap.Children(func() {
			bar := myui.Row(c.Key("qe-adjust-dock-pill")).
				Height(editBottomBarHeight).Padding(0, 10).Gap(gap).
				AlignItems(myui.Center)

			bar.Children(func() {
				if qeDockLabeledBtn(c, "qe-btn-auto", IconWand, iconSize, compact, tr.AutoEnhanceBtn, tr.AutoEnhanceTip, a.adjustUI.autoActive).Clicked() {
					a.toggleAutoEnhance(c)
				}
				if qeDockLabeledBtn(c, "qe-btn-wb-picker", IconEyedropper, iconSize, compact, tr.WBEyedropperBtn, tr.WBEyedropperTip, a.adjustUI.wbPickerActive).Clicked() {
					a.commitPendingText()
					a.adjustUI.wbPickerActive = !a.adjustUI.wbPickerActive
					if a.adjustUI.wbPickerActive {
						a.editExtra().spotHealActive = false
						a.Recipe.SplitCompare = false
					}
				}
				if qeDockPillSubBtn(c, "qe-btn-spot-heal", iconSpotHeal, iconSize, tr.SpotHealBtn, tr.SpotHealTip, a.spotHealActive()).Clicked() {
					a.commitPendingText()
					ex := a.editExtra()
					ex.spotHealActive = !ex.spotHealActive
					if ex.spotHealActive {
						a.adjustUI.wbPickerActive = false
						a.adjustUI.wbHoverValid = false
						a.Recipe.SplitCompare = false
					}
				}
				pillDivider(c, dividerMargin)
				if qeDockPillSubBtn(c, "qe-btn-rot-ccw", IconRotateCCW, iconSize, tr.RotateCCW, a.tipSC(tr.RotateCCWTip, app.ShortcutRotateCCW), false).Clicked() {
					a.commitPendingText()
					a.recordEditSnapshot()
					a.rotateCCW()
				}
				if qeDockPillSubBtn(c, "qe-btn-rot-cw", IconRotate, iconSize, tr.RotateCW, a.tipSC(tr.RotateCWTip, app.ShortcutRotateCW), false).Clicked() {
					a.commitPendingText()
					a.recordEditSnapshot()
					a.rotateCW()
				}
				pillDivider(c, dividerMargin)
				if qeDockPillSubBtn(c, "qe-btn-clip-warn", IconClipWarn, iconSize, tr.ClipWarnBtn, a.tipSC(tr.ClipWarnTip, app.ShortcutClipWarn), clipOn).Clicked() && a.grader != nil {
					a.grader.ShowClip = !a.grader.ShowClip
				}
				if qeDockLabeledBtn(c, "qe-btn-compare", IconCompare, iconSize, compact, tr.CompareTool, tr.CompareToolTip, a.Recipe.SplitCompare).Clicked() {
					a.commitPendingText()
					a.adjustUI.wbPickerActive = false
					a.editExtra().spotHealActive = false
					a.Recipe.SplitCompare = !a.Recipe.SplitCompare
					if a.Recipe.SplitCompare && (a.Recipe.SplitPos < 0.05 || a.Recipe.SplitPos > 0.95) {
						a.Recipe.SplitPos = 0.5
					}
					st.Viewport.Fit()
				}
				pillDivider(c, dividerMargin)
				if qeDockPillSubBtn(c, "qe-btn-copy-recipe", IconCopy, iconSize, tr.CopyRecipeBtn, a.tipSC(tr.CopyRecipeTip, app.ShortcutCopyRecipe), false).Clicked() {
					a.copyColorRecipe(c)
				}
				if qeDockPillSubBtn(c, "qe-btn-paste-recipe", IconPasteGrade, iconSize, tr.PasteRecipeBtn, a.tipSC(tr.PasteRecipeTip, app.ShortcutPasteRecipe), false).Clicked() {
					a.pasteColorRecipe(c)
				}
			})
		})
		return
	}

	// Crop mode: Floating rounded console with centered iOS Camera-style Horizontal Vernier Ruler!
	layoutW := a.effectiveLayoutStageW(stageW)
	narrow := layoutW < 640
	compactRight := layoutW < 780
	iconSize, btnGap, divM := bottomDockIconSize, float32(2), float32(3)
	if narrow || layoutW < 740 {
		iconSize, btnGap, divM = bottomDockCompactIcon, 1, 2
	}

	buildTransformAndDialControls := func() {
		if qeDockPillSubBtn(c, "qe-btn-rot-ccw", IconRotateCCW, iconSize, tr.RotateCCW, a.tipSC(tr.RotateCCWTip, app.ShortcutRotateCCW), false).Clicked() {
			a.commitPendingText()
			a.recordEditSnapshot()
			a.rotateCCW()
		}
		if qeDockPillSubBtn(c, "qe-btn-rot-cw", IconRotate, iconSize, tr.RotateCW, a.tipSC(tr.RotateCWTip, app.ShortcutRotateCW), false).Clicked() {
			a.commitPendingText()
			a.recordEditSnapshot()
			a.rotateCW()
		}
		pillDivider(c, divM)
		if qeDockPillSubBtn(c, "qe-btn-fliph", IconFlipH, iconSize, tr.FlipH, a.tipSC(tr.FlipH, app.ShortcutFlipH), a.Recipe.FlipH).Clicked() {
			a.commitPendingText()
			a.recordEditSnapshot()
			a.toggleFlipH()
		}
		if qeDockPillSubBtn(c, "qe-btn-flipv", IconFlipV, iconSize, tr.FlipV, a.tipSC(tr.FlipV, app.ShortcutFlipV), a.Recipe.FlipV).Clicked() {
			a.commitPendingText()
			a.recordEditSnapshot()
			a.toggleFlipV()
		}
		pillDivider(c, divM)
		modes := []struct {
			mode       DialMode
			key        string
			icon       *myui.SVG
			label, tip string
			modified   bool
		}{
			{DialModeStraighten, "qe-dmode-level", IconStraighten, tr.StraightenHeading, tr.DialModeLevelTip, math.Abs(a.Recipe.StraightenDeg) > 0.05},
			{DialModePerspV, "qe-dmode-pv", IconPerspV, tr.PerspectiveVTitle, tr.DialModePerspVTip, math.Abs(a.Recipe.PerspectiveV) > 0.05},
			{DialModePerspH, "qe-dmode-ph", IconPerspH, tr.PerspectiveHTitle, tr.DialModePerspHTip, math.Abs(a.Recipe.PerspectiveH) > 0.05},
		}
		for _, mode := range modes {
			active := a.dial.mode == mode.mode
			btn := qeDockPillSubBtn(c, mode.key, mode.icon, iconSize, mode.label, mode.tip, active)
			if !active && mode.modified {
				btn.Children(func() {
					myui.Box(c).Absolute().Bottom(2).Left(iconSize/2-2).Size(4, 4).Radius(2).Background(ColorAccentCyan).PassThrough()
				})
			}
			if btn.Clicked() {
				a.dial.mode = mode.mode
				a.dial.dragging = false
			}
		}
	}

	buildRuler := func() {
		active := a.cropUI.rulerActive
		iconOnly := narrow || compactRight
		btn := qeDockLabeledBtn(c, "qe-ruler-btn", IconRuler, iconSize, iconOnly, tr.RulerToolBtn, tr.RulerToolTip, active)
		if btn.Clicked() {
			a.commitPendingText()
			a.cropUI.rulerActive = !active
			a.cropUI.rulerDragging = false
			if a.cropUI.rulerActive {
				a.dial.mode = DialModeStraighten
			}
		}
	}

	buildReset := func() {
		committed := a.Recipe.HasGeometryEdits() || a.editRotation90 != 0
		canReset := committed || a.hasPendingCrop() || !a.Recipe.EffectiveCropBase().EqualApprox(a.Recipe.Crop)
		btn := qeDockPillSubBtnDisabled(c, "qe-reset-crop", IconReset, iconSize, tr.ResetCropBtn, tr.ResetCropBtn, false, !canReset)
		if canReset && btn.Clicked() {
			a.commitPendingText()
			a.cropUI.rulerActive = false
			a.cropUI.rulerDragging = false
			if committed {
				a.recordEditSnapshot()
				prevRot := a.editRotation90
				prevFlipH := a.Recipe.FlipH
				prevFlipV := a.Recipe.FlipV
				a.Recipe.ResetGeometry()
				a.editRotation90 = 0
				st.Viewport.Rotation90 = 0
				st.Viewport.FlipH = false
				st.Viewport.FlipV = false
				a.inverseTransformAnnotations(prevRot, prevFlipH, prevFlipV)
				a.annotateUI.clearMosaicCache()
				a.resizeWDraft = ""
				a.resizeHDraft = ""
				a.resizeLastW = 0
				a.resizeLastH = 0
			}
			a.syncCropDraftFromRecipe()
			st.Viewport.Fit()
		}
	}

	buildApply := func() {
		canApply := a.hasPendingCrop()
		iconOnly := stageW < 450
		apply := myui.Row(c.Key("qe-btn-apply-crop")).
			Height(iconSize).Center().Shrink(0).Radius(bottomDockBtnRadius).
			Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
			Tooltip(tr.ApplyCropTip).Label(tr.ApplyCropBtn)
		if iconOnly {
			apply.Width(iconSize)
		} else {
			apply.Padding(0, 10).Gap(5)
		}
		fg := ColorTextDisabled
		iconColor := fg
		if canApply {
			apply.Cursor(myui.CursorPointer)
			fg = ColorAccentText
			iconColor = ColorAccentText
			switch {
			case apply.Pressed():
				apply.Background(ColorAccentBtnPressed).Border(1, ColorAccentBtnPressed)
			case apply.Hovered():
				apply.Background(ColorAccentBtnHover).Border(1, ColorAccentBtnHover)
			default:
				apply.Background(ColorAccentBtnBg).Border(1, ColorAccentBtnBg)
			}
		} else {
			apply.Background(ColorControlFillBg)
		}
		apply.Children(func() {
			myui.Icon(c, IconCheck).Size(14, 14).TextColor(iconColor).Shrink(0)
			if !iconOnly {
				myui.Text(c, tr.ApplyCropBtn).FontSize(12).FontWeight(600).TextColor(fg).NoWrap().Shrink(0)
			}
		})
		if canApply && apply.Clicked() {
			a.applyCrop()
		}
	}

	if narrow {
		deck := myui.Column(c.Key("quickedit-dock-wrap")).
			Absolute().Bottom(0).Left(8).Right(8).
			AlignItems(myui.Stretch)
		deck.Children(func() {
			myui.Row(c.Key("qe-crop-tools-capsule")).
				FillWidth().Height(36).Padding(0, 8).Gap(btnGap).
				Justify(myui.Center).AlignItems(myui.Center).Children(func() {
				buildTransformAndDialControls()
				pillDivider(c, divM)
				buildRuler()
				buildReset()
				pillDivider(c, divM)
				buildApply()
			})
			myui.Row(c).FillWidth().Height(48).Justify(myui.Center).AlignItems(myui.Center).Children(func() {
				a.buildStraightenDial(c, stageW)
			})
		})
		return
	}

	bar := myui.Row(c.Key("quickedit-dock-wrap")).
		Absolute().Bottom(0).Left(12).Right(12).
		Height(editBottomBarHeight).Padding(0, 8).Gap(8).
		AlignItems(myui.Center)
	bar.Children(func() {
		myui.Row(c.Key("qe-crop-left-capsule")).Grow(1).MinWidth(0).Gap(btnGap).AlignItems(myui.Center).Children(buildTransformAndDialControls)
		a.buildStraightenDial(c, stageW)
		myui.Row(c.Key("qe-crop-right-capsule")).Grow(1).MinWidth(0).Justify(myui.End).Gap(btnGap).AlignItems(myui.Center).Children(func() {
			buildRuler()
			buildReset()
			pillDivider(c, divM)
			buildApply()
		})
	})
}

func qeDockPillSubBtn(c *myui.Context, key string, ico *myui.SVG, size float32, label, tip string, active bool) myui.Element {
	return qeDockPillSubBtnDisabled(c, key, ico, size, label, tip, active, false)
}

func qeDockPillSubBtnDisabled(c *myui.Context, key string, ico *myui.SVG, size float32, label, tip string, active, disabled bool) myui.Element {
	btn := myui.Box(c.Key(key)).
		Size(size, size).Center().Shrink(0).
		Tooltip(tip).
		Label(label)
	if !disabled {
		btn.Cursor(myui.CursorPointer)
	}
	hovered := !disabled && btn.Hovered()
	if disabled {
		btn.Radius(bottomDockBtnRadius)
	} else {
		btn.Radius(bottomDockBtnRadius).Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true})
		if active {
			btn.Background(ColorActiveNeutralBg)
		} else if hovered {
			btn.Background(ColorChromeHoverBg)
		}
	}
	icoCol := ColorIconPrimary
	if disabled {
		icoCol = ColorTextDisabled
	} else if active {
		icoCol = ColorAccentCyan
	} else if hovered {
		icoCol = ColorTextPrimary
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(14, 14).TextColor(icoCol)
	})
	return btn
}

func qeDockLabeledBtn(c *myui.Context, key string, ico *myui.SVG, size float32, compact bool, label, tip string, active bool) myui.Element {
	if compact {
		return qeDockPillSubBtn(c, key, ico, size, label, tip, active)
	}
	btn := myui.Row(c.Key(key)).
		Height(size).Padding(0, 10).Gap(5).
		AlignItems(myui.Center).Shrink(0).
		Cursor(myui.CursorPointer).
		Tooltip(tip).
		Label(label)
	hov := btn.Hovered()
	btn.Radius(bottomDockBtnRadius).Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true})
	fg := ColorIconPrimary
	icoCol := ColorTextSecondary
	weight := 500
	if active {
		btn.Background(ColorActiveNeutralBg)
		fg = ColorTextPrimary
		icoCol = ColorAccentCyan
		weight = 600
	} else if hov {
		btn.Background(ColorChromeHoverBg)
		fg = ColorTextPrimary
		icoCol = ColorTextPrimary
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(14, 14).TextColor(icoCol).Shrink(0)
		myui.Text(c, label).FontSize(12).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
	})
	return btn
}

// buildQuickEditDrawerView renders the calm, parameter-focused right editing sidebar:
//   - Fixed top [ 调色 | 裁剪 | 标注 ] workspace switcher
//   - Adjust panel (Histogram + 2x4 Presets w/ Dynamic Intensity + Collapsible Darkroom Accordions)
//   - Crop panel (Aspect w/ Orientation Swap & Custom Ratio + Exact Size w/ Lock + Framing + Grid w/ Spiral)
//   - Persistent bottom [Reset] [❐] [Save Ctrl+S] footer
func (a *AppUI) buildQuickEditDrawerView(c *myui.Context, drawerW float32) {
	sidePad := drawerSidePadding(drawerW)
	st := a.State
	_, asset, _ := st.CurrentAsset()

	var fullOrientedW, fullOrientedH float64 = 1600, 1000
	if asset != nil {
		srcW, srcH := asset.SourceDimensions()
		ew, eh := st.Viewport.EffectiveSize(float32(srcW), float32(srcH))
		fullOrientedW, fullOrientedH = float64(ew), float64(eh)
	}

	cropTab := st.CropActive
	if !st.SidebarOpen {
		cropTab = a.lastOpenCropActive
	}

	myui.Column(c.Key("qe-drawer-root")).
		Grow(1).Shrink(1).MinHeight(0).FillWidth().
		Children(func() {
			a.buildEditSidebarTabs(c, drawerW)

			// Pin the live Histogram cleanly beneath the top tabs in Adjust mode so it stays
			// visible as a live optical meter while scrolling Light, Color, or Detail cards below.
			if !cropTab && asset != nil {
				myui.Box(c.Key("qe-hist-pinned")).
					FillWidth().Padding(8, sidePad, 9, sidePad).Shrink(0).
					Children(func() {
						a.buildHistogramCard(c, asset, true)
					})
				myui.Box(c).FillWidth().Height(1).Background(ColorHairline).Shrink(0)
			}

			scrollKey := "qe-scroll-adjust"
			if cropTab {
				scrollKey = "qe-scroll-crop"
			}
			myui.Scroll(c.Key(scrollKey)).
				Grow(1).Shrink(1).MinHeight(0).FillWidth().
				Children(func() {
					if cropTab {
						myui.Column(c).FillWidth().Padding(12, sidePad, 16, sidePad).Gap(12).Children(func() {
							a.buildCropDrawerBody(c, drawerW, fullOrientedW, fullOrientedH)
						})
					} else {
						myui.Column(c).FillWidth().Padding(10, sidePad, 14, sidePad).Gap(9).Children(func() {
							a.buildAdjustmentsSection(c, asset, drawerW)
						})
					}
				})

			a.buildEditSidebarFooter(c, drawerW)
		})
}

func (a *AppUI) buildCropDrawerBody(c *myui.Context, drawerW float32, fullOrientedW, fullOrientedH float64) {
	a.ensureCropSettingsLoaded()
	a.buildAspectSection(c, fullOrientedW, fullOrientedH)
	myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
	a.buildCropDimensionsCard(c, fullOrientedW, fullOrientedH)
	myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
	a.buildCropComposeCard(c, drawerW)
}

func styleCropTonalChip(elem myui.Element, active, hovered, incContrast bool, _ float32) {
	elem.Radius(RadiusControl).Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true})
	switch {
	case active:
		// Authentic Windows 11 Photos single active tile outline (like Freeform): clean crisp accent border, quiet fill
		elem.Background(ColorControlFillBg).Border(1.5, ColorAccentCyan)
	case hovered:
		elem.Background(ColorChromeHoverBg)
		if incContrast {
			elem.Border(1, ColorHighContrastBorder)
		}
	default:
		// Completely borderless & box-free unselected tiles (zero wireframe grid clutter!)
		if incContrast {
			elem.Border(1, ColorControlBorder)
		}
	}
}

func cropLockBtn(c *myui.Context, key string, locked, incContrast bool, tip string) myui.Element {
	btn := myui.Box(c.Key(key)).
		Size(24, 24).Radius(6).Center().
		Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Tooltip(tip).
		Label(tip)
	hovered := btn.Hovered()
	lockIco := IconUnlock
	lockCol := ColorTextMuted
	switch {
	case locked:
		bdr := ColorActiveNeutralBorder
		if incContrast {
			bdr = ColorHighContrastBorder
		}
		btn.Background(ColorActiveNeutralBg).Border(1, bdr)
		lockIco = IconLock
		lockCol = ColorTextPrimary
	case hovered:
		btn.Background(ColorChromeHoverBg)
		lockCol = ColorTextSecondary
		if incContrast {
			btn.Border(1, ColorHighContrastBorder)
		}
	}
	btn.Children(func() {
		myui.Icon(c, lockIco).Size(12.5, 12.5).TextColor(lockCol)
	})
	return btn
}

func cropRecessedWell(c *myui.Context, boxKey, inpKey, prefix, label string, draft *string, height, padX, gap, radius float32, incContrast bool) (sub, foc bool) {
	box := myui.Row(c.Key(boxKey)).
		Grow(1).Basis(0).MinWidth(0).Height(height).Padding(0, padX).Gap(gap).
		AlignItems(myui.Center).
		Radius(radius).
		Background(ColorMatteTrackBg)
	box.Children(func() {
		if prefix != "" {
			myui.Text(c, prefix).FontSize(10.5).Font(FontMono).FontWeight(600).TextColor(ColorTextMuted).NoWrap().Shrink(0)
		}
		inp := myui.TextInputBase(c.Key(inpKey), draft).
			Grow(1).MinWidth(0).FontSize(11.5).Font(FontMono).Padding(0).
			Background(myui.Transparent).
			Border(0, myui.Transparent).
			FocusRingColor(myui.Transparent).
			TextColor(ColorTextPrimary).
			Label(label)
		sub = inp.Submitted()
		foc = inp.Focused()
	})
	bdr := ColorMatteBorder
	if foc {
		bdr = ColorAccentBorder
	} else if incContrast {
		bdr = ColorHighContrastBorder
	}
	box.Border(1, bdr)
	return sub, foc
}

func cropDimInputRow(
	c *myui.Context,
	rowKey string,
	wBoxKey, wInpKey, wLabel string, wDraft *string,
	hBoxKey, hInpKey, hLabel string, hDraft *string,
	applyKey, applyLabel, applyTip string,
	applyDirty, incContrast bool,
) (subW, subH, focW, focH, clicked bool) {
	myui.Row(c.Key(rowKey)).FillWidth().Height(32).Gap(6).AlignItems(myui.Center).Children(func() {
		subW, focW = cropRecessedWell(c, wBoxKey, wInpKey, "W", wLabel, wDraft, 32, 9, 5, RadiusControl, incContrast)
		myui.Text(c, "×").FontSize(11.5).Font(FontMono).TextColor(ColorTextMuted).NoWrap().Shrink(0)
		subH, focH = cropRecessedWell(c, hBoxKey, hInpKey, "H", hLabel, hDraft, 32, 9, 5, RadiusControl, incContrast)

		applyBtn := myui.Box(c.Key(applyKey)).
			Size(32, 32).Center().Shrink(0).Radius(RadiusControl).
			Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
			Cursor(myui.CursorPointer).
			Tooltip(applyTip).
			Label(applyLabel)
		hov := applyBtn.Hovered()
		icoCol := ColorTextSecondary
		switch {
		case applyDirty:
			icoCol = ColorAccentBright
			if hov {
				applyBtn.Background(ColorAccentHover).Border(1, ColorAccentBorderStrong)
			} else {
				applyBtn.Background(ColorAccentSoft).Border(1, ColorAccentBorder)
			}
		case hov:
			icoCol = ColorTextPrimary
			applyBtn.Background(ColorControlHoverBg).Border(1, ColorControlHoverBorder)
		default:
			applyBtn.Background(ColorControlFillBg)
			if incContrast {
				applyBtn.Border(1, ColorHighContrastBorder)
			} else {
				applyBtn.Border(1, ColorControlBorder)
			}
		}
		applyBtn.Children(func() {
			myui.Icon(c, IconCheck).Size(14, 14).TextColor(icoCol)
		})
		clicked = applyBtn.Clicked()
	})
	return subW, subH, focW, focH, clicked
}

func (a *AppUI) buildAspectSection(c *myui.Context, imgW, imgH float64) {
	st := a.State
	tr := a.tr()
	incContrast := a.effectiveIncreaseContrast()

	base := a.Recipe.EffectiveCropBase()
	draft := a.effectiveDraftCrop()
	baseW := imgW * base.Width()
	baseH := imgH * base.Height()
	outW := max(int(math.Round(imgW*draft.Width())), 1)
	outH := max(int(math.Round(imgH*draft.Height())), 1)
	isPortrait := outH > outW

	myui.Column(c.Key("qe-aspect-sec")).FillWidth().Gap(7).Children(func() {
		myui.Row(c).FillWidth().Padding(0, 2, 0, 0).AlignItems(myui.Center).Gap(6).Children(func() {
			inspectorSectionHeading(c, tr.AspectHeading)
			myui.Spacer(c)

			dimCol := ColorTextMuted
			if a.hasPendingCrop() || !draft.IsFull() {
				dimCol = ColorAccentBright
			}
			myui.Text(c, fmt.Sprintf(tr.CroppedSizeFmt, outW, outH)).
				FontSize(11).Font(FontMono).FontFeatures("tnum").
				TextColor(dimCol).NoWrap().Shrink(0)

			swapTip := a.tipSC(tr.SwapAspectTip, app.ShortcutSwapAspect)
			swapActive := isPortrait && a.Recipe.Aspect != editor.AspectFree && a.Recipe.Aspect != editor.AspectOriginal && a.Recipe.Aspect != editor.Aspect1x1
			swapBtn := myui.Box(c.Key("qe-swap-aspect")).Size(22, 22).Radius(6).Center().
				Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
				Cursor(myui.CursorPointer).Tooltip(swapTip).Label(swapTip)
			swapHov := swapBtn.Hovered()
			swapCol := ColorTextSecondary
			if swapActive {
				swapBtn.Background(ColorActiveNeutralBg)
				if incContrast {
					swapBtn.Border(1, ColorHighContrastBorder)
				}
				swapCol = ColorTextPrimary
			} else if swapHov {
				swapBtn.Background(ColorChromeHoverBg)
				swapCol = ColorTextPrimary
			}
			swapBtn.Children(func() { myui.Icon(c, IconSwapAspect).Size(12.5, 12.5).TextColor(swapCol) })
			if swapBtn.Clicked() {
				a.swapCropAspectOrientation()
			}
		})

		type aspectItem struct {
			preset editor.AspectPreset
			alt    editor.AspectPreset
			label  string
		}
		// Zero-duplicate 3x4 borderless tonal matrix: SwapOrientation (X) toggles landscape/portrait cleanly!
		rows := [][]aspectItem{
			{
				{editor.AspectFree, editor.AspectFree, tr.AspectFree},
				{editor.AspectOriginal, editor.AspectOriginal, tr.AspectOrig},
				{editor.Aspect1x1, editor.Aspect1x1, "1:1"},
				{editor.Aspect16x9, editor.Aspect9x16, "16:9"},
			},
			{
				{editor.Aspect4x3, editor.Aspect3x4, "4:3"},
				{editor.Aspect3x2, editor.Aspect2x3, "3:2"},
				{editor.Aspect4x5, editor.Aspect5x4, "4:5"},
				{editor.Aspect5x4, editor.Aspect4x5, "5:4"},
			},
			{
				{editor.Aspect21x9, editor.Aspect9x21, "21:9"},
				{editor.Aspect235, editor.Aspect100x235, "2.35:1"},
				{editor.AspectA4, editor.AspectA4Portrait, "A4"},
				{editor.AspectCustom, editor.AspectCustom, tr.AspectCustomLbl},
			},
		}

		aspectCard := myui.Column(c.Key("qe-aspect-card")).FillWidth().Gap(6)
		aspectCard.Children(func() {
			grid := myui.Column(c.Key("aspect-segmented-grid")).FillWidth().Gap(4)
			grid.Children(func() {
				for ri, items := range rows {
					track := myui.Row(c.Key(fmt.Sprintf("aspect-seg-%d", ri))).FillWidth().Gap(4)
					track.Children(func() {
						for _, item := range items {
							item := item
							active := a.Recipe.Aspect == item.preset || (item.alt != item.preset && item.preset != editor.Aspect4x5 && item.preset != editor.Aspect5x4 && a.Recipe.Aspect == item.alt)
							dispLabel := item.label
							if a.Recipe.Aspect == item.alt && item.alt != item.preset && item.preset != editor.Aspect4x5 && item.preset != editor.Aspect5x4 {
								switch item.alt {
								case editor.Aspect9x16:
									dispLabel = "9:16"
								case editor.Aspect3x4:
									dispLabel = "3:4"
								case editor.Aspect2x3:
									dispLabel = "2:3"
								case editor.Aspect9x21:
									dispLabel = "9:21"
								case editor.Aspect100x235:
									dispLabel = "1:2.35"
								case editor.AspectA4Portrait:
									dispLabel = tr.AspectA4Portrait
								}
							}
							btn := myui.Box(c.Key("asp-" + item.label)).
								Grow(1).Basis(0).MinWidth(0).Height(28).Center().
								Cursor(myui.CursorPointer).
								Label(dispLabel)
							hov := btn.Hovered()
							styleCropTonalChip(btn, active, hov, incContrast, 0.032)
							fg, weight := ColorTextSecondary, 500
							if active {
								fg, weight = ColorTextPrimary, 600
							} else if hov {
								fg = ColorTextPrimary
							}
							btn.Children(func() {
								myui.Text(c, dispLabel).FontSize(11).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
							})
							if btn.Clicked() {
								a.commitPendingText()
								st.CropActive = true
								st.AnnotateOpen = false
								a.Recipe.SplitCompare = false
								if item.preset == editor.AspectCustom {
									a.Recipe.Aspect = editor.AspectCustom
									if a.Recipe.CustomAspect <= 0 {
										if a.cropUI.customWDraft == "" {
											a.cropUI.customWDraft = "16"
											a.cropUI.customHDraft = "10"
										}
										a.Recipe.CustomAspect = 1.6
									}
									fitted := editor.FitCropToAspect(baseW, baseH, a.Recipe.CustomAspect)
									a.setDraftCrop(base.SubCrop(fitted))
								} else {
									a.Recipe.Aspect = item.preset
									a.Recipe.CustomAspect = 0
									if item.preset != editor.AspectFree {
										ratio := item.preset.RatioFor(baseW, baseH)
										if item.preset == editor.AspectOriginal && imgH > 0 {
											ratio = imgW / imgH
										}
										fitted := editor.FitCropToAspect(baseW, baseH, ratio)
										a.setDraftCrop(base.SubCrop(fitted))
									}
								}
								a.cropUI.resetDrafts()
								st.Viewport.Fit()
							}
						}
					})
				}
			})

			// Contextual Custom Ratio W : H input row (only unfolds inside the card when AspectCustom is active!)
			if a.Recipe.Aspect == editor.AspectCustom {
				if !a.cropUI.customWFocused && !a.cropUI.customHFocused && (a.cropUI.customWDraft == "" || a.cropUI.customHDraft == "") {
					a.cropUI.customWDraft = "16"
					a.cropUI.customHDraft = "10"
				}
				inspectorInsetDivider(c, 2)
				var subCW, subCH, focCW, focCH bool
				var applyCustom myui.Element
				myui.Row(c.Key("qe-custom-aspect-row")).FillWidth().Gap(6).AlignItems(myui.Center).Children(func() {
					subCW, focCW = cropRecessedWell(c, "qe-cust-wbox", "qe-cust-w", "", "Custom Ratio W", &a.cropUI.customWDraft, 30, 9, 4, RadiusControl, incContrast)
					myui.Text(c, ":").FontSize(12).Font(FontMono).FontWeight(600).TextColor(ColorTextMuted).NoWrap().Shrink(0)
					subCH, focCH = cropRecessedWell(c, "qe-cust-hbox", "qe-cust-h", "", "Custom Ratio H", &a.cropUI.customHDraft, 30, 9, 4, RadiusControl, incContrast)
					applyCustom = myui.Box(c.Key("qe-cust-apply")).
						Size(30, 30).Radius(RadiusControl).Center().Shrink(0).
						Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
						Cursor(myui.CursorPointer).
						Tooltip(tr.CustomRatioApply).
						Label(tr.CustomRatioApply)
					hov := applyCustom.Hovered()
					icoCol := ColorTextSecondary
					if hov {
						icoCol = ColorTextPrimary
						applyCustom.Background(ColorControlHoverBg).Border(1, ColorControlHoverBorder)
					} else {
						applyCustom.Background(ColorControlFillBg)
						if incContrast {
							applyCustom.Border(1, ColorHighContrastBorder)
						} else {
							applyCustom.Border(1, ColorControlBorder)
						}
					}
					applyCustom.Children(func() {
						myui.Icon(c, IconCheck).Size(13.5, 13.5).TextColor(icoCol)
					})
				})
				a.cropUI.customWFocused = focCW
				a.cropUI.customHFocused = focCH
				if applyCustom.Clicked() || subCW || subCH {
					rw, e1 := strconv.ParseFloat(strings.TrimSpace(a.cropUI.customWDraft), 64)
					rh, e2 := strconv.ParseFloat(strings.TrimSpace(a.cropUI.customHDraft), 64)
					if e1 == nil && e2 == nil && rw > 0.01 && rh > 0.01 {
						a.Recipe.Aspect = editor.AspectCustom
						a.Recipe.CustomAspect = clampF64(rw/rh, 0.05, 20.0)
						a.persistCustomCropRatio(a.cropUI.customWDraft, a.cropUI.customHDraft)
						fitted := editor.FitCropToAspect(baseW, baseH, a.Recipe.CustomAspect)
						a.setDraftCrop(base.SubCrop(fitted))
						a.cropUI.resetDrafts()
						st.Viewport.Fit()
					}
				}
			}
		})
	})
}

func (a *AppUI) buildCropDimensionsCard(c *myui.Context, imgW, imgH float64) {
	st := a.State
	tr := a.tr()
	incContrast := a.effectiveIncreaseContrast()

	base := a.Recipe.EffectiveCropBase()
	draft := a.effectiveDraftCrop()
	outW := max(int(math.Round(imgW*draft.Width())), 1)
	outH := max(int(math.Round(imgH*draft.Height())), 1)
	effW, effH := a.Recipe.EffectiveOutputSize(outW, outH)

	if !a.cropUI.wFocused && !a.cropUI.hFocused &&
		(a.cropUI.wDraft == "" || a.cropUI.hDraft == "" || outW != a.cropUI.lastSyncOutW || outH != a.cropUI.lastSyncOutH) {
		a.cropUI.lastSyncOutWStr = strconv.Itoa(outW)
		a.cropUI.lastSyncOutHStr = strconv.Itoa(outH)
		a.cropUI.wDraft = a.cropUI.lastSyncOutWStr
		a.cropUI.hDraft = a.cropUI.lastSyncOutHStr
		a.cropUI.lastSyncOutW = outW
		a.cropUI.lastSyncOutH = outH
	}
	if !a.resizeWFocused && !a.resizeHFocused &&
		(a.resizeWDraft == "" || a.resizeHDraft == "" || effW != a.resizeLastW || effH != a.resizeLastH) {
		a.resizeLastWStr = strconv.Itoa(effW)
		a.resizeLastHStr = strconv.Itoa(effH)
		a.resizeWDraft = a.resizeLastWStr
		a.resizeHDraft = a.resizeLastHStr
		a.resizeLastW = effW
		a.resizeLastH = effH
	}

	myui.Column(c.Key("qe-dims-sec")).FillWidth().Gap(7).Children(func() {
		myui.Row(c).FillWidth().Padding(0, 2, 0, 0).AlignItems(myui.Center).Children(func() {
			inspectorSectionHeading(c, tr.ExactCropHeading)
			myui.Spacer(c)
			lockBtn := cropLockBtn(c, "qe-exact-lock", a.cropUI.lockExactAspect, incContrast, tr.LockAspectTip)
			if lockBtn.Clicked() {
				a.cropUI.lockExactAspect = !a.cropUI.lockExactAspect
			}
		})

		dimsCard := myui.Column(c.Key("qe-dims-card")).FillWidth().Gap(9)
		dimsCard.Children(func() {
			// Upper block: Exact Pixel Crop
			prevWDraft := a.cropUI.wDraft
			prevHDraft := a.cropUI.hDraft
			outWStr := a.cropUI.lastSyncOutWStr
			if outW != a.cropUI.lastSyncOutW || outWStr == "" {
				outWStr = strconv.Itoa(outW)
			}
			outHStr := a.cropUI.lastSyncOutHStr
			if outH != a.cropUI.lastSyncOutH || outHStr == "" {
				outHStr = strconv.Itoa(outH)
			}
			exactDirty := strings.TrimSpace(a.cropUI.wDraft) != outWStr ||
				strings.TrimSpace(a.cropUI.hDraft) != outHStr

			submittedW, submittedH, focusedW, focusedH, exactClicked := cropDimInputRow(
				c, "qe-exact-row",
				"qe-exact-wbox", "qe-exact-w-px", "Exact Width", &a.cropUI.wDraft,
				"qe-exact-hbox", "qe-exact-h-px", "Exact Height", &a.cropUI.hDraft,
				"qe-exact-apply", tr.ExactApplyBtn, tr.ExactApplyTip,
				exactDirty, incContrast,
			)

			// Live proportional sync when aspect lock is active
			if a.cropUI.lockExactAspect && outW > 0 && outH > 0 {
				curRatio := float64(outW) / float64(outH)
				if a.cropUI.wDraft != prevWDraft {
					if tw, err := strconv.Atoi(strings.TrimSpace(a.cropUI.wDraft)); err == nil && tw >= 1 {
						a.cropUI.hDraft = strconv.Itoa(max(int(math.Round(float64(tw)/curRatio)), 1))
					}
				} else if a.cropUI.hDraft != prevHDraft {
					if th, err := strconv.Atoi(strings.TrimSpace(a.cropUI.hDraft)); err == nil && th >= 1 {
						a.cropUI.wDraft = strconv.Itoa(max(int(math.Round(float64(th)*curRatio)), 1))
					}
				}
			}

			a.cropUI.wFocused = focusedW
			a.cropUI.hFocused = focusedH
			if exactClicked || submittedW || submittedH {
				tw, err1 := strconv.Atoi(strings.TrimSpace(a.cropUI.wDraft))
				th, err2 := strconv.Atoi(strings.TrimSpace(a.cropUI.hDraft))
				if err1 == nil && err2 == nil && tw >= 1 && th >= 1 && imgW > 0 && imgH > 0 {
					tw = min(tw, max(int(math.Round(imgW)), 1))
					th = min(th, max(int(math.Round(imgH)), 1))
					nw := clampF64(float64(tw)/imgW, 0.005, 1.0)
					nh := clampF64(float64(th)/imgH, 0.005, 1.0)
					cx := (draft.Left + draft.Right) * 0.5
					cy := (draft.Top + draft.Bottom) * 0.5
					nl := clampF64(cx-nw*0.5, 0, 1.0-nw)
					nt := clampF64(cy-nh*0.5, 0, 1.0-nh)
					next := editor.CropRect{Left: nl, Top: nt, Right: nl + nw, Bottom: nt + nh}
					next.Clamp()

					a.Recipe.Aspect = editor.AspectFree
					a.Recipe.CustomAspect = 0
					if next.Left < base.Left-0.001 || next.Top < base.Top-0.001 || next.Right > base.Right+0.001 || next.Bottom > base.Bottom+0.001 {
						a.Recipe.CropBase = editor.FullCrop()
					}
					a.setDraftCrop(next)
					a.cropUI.lastSyncOutW = tw
					a.cropUI.lastSyncOutH = th
					a.cropUI.lastSyncOutWStr = strconv.Itoa(tw)
					a.cropUI.lastSyncOutHStr = strconv.Itoa(th)
					a.cropUI.wDraft = a.cropUI.lastSyncOutWStr
					a.cropUI.hDraft = a.cropUI.lastSyncOutHStr
					a.cropUI.wFocused = false
					a.cropUI.hFocused = false
					st.Viewport.Fit()
				}
			}

			inspectorInsetDivider(c, 0)

			// Lower block: Collapsible Output Size (Resize)
			expanded := a.cropUI.resizeExpanded || a.Recipe.HasResizeEdits()
			myui.Row(c.Key("qe-resize-hdr")).FillWidth().Height(24).Gap(6).AlignItems(myui.Center).Children(func() {
				toggle := myui.Row(c.Key("qe-resize-toggle")).
					Grow(1).MinWidth(0).FillHeight().Padding(0, 4).Gap(5).Radius(6).
					AlignItems(myui.Center).
					Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
					Cursor(myui.CursorPointer).
					Label(tr.ResizeHeading)
				hov := toggle.Hovered()
				if hov {
					toggle.Background(ColorChromeHoverBg)
				}
				chev := IconChevronRight
				if expanded {
					chev = IconChevronDown
				}
				titleCol := ColorTextSecondary
				if hov || expanded {
					titleCol = ColorTextPrimary
				}
				toggle.Children(func() {
					myui.Icon(c, chev).Size(11, 11).TextColor(ColorTextMuted).Shrink(0)
					myui.Text(c, tr.ResizeHeading).FontSize(11.5).FontWeight(500).TextColor(titleCol).NoWrap().Shrink(0)
					myui.Spacer(c)
					if !expanded {
						myui.Text(c, tr.ResizeResetBtn).FontSize(11).TextColor(ColorTextMuted).NoWrap().Shrink(0)
					}
				})
				if toggle.Clicked() {
					a.cropUI.resizeExpanded = !expanded
				}

				if expanded {
					if a.Recipe.HasResizeEdits() {
						rst := myui.Box(c.Key("qe-resize-reset")).
							Height(20).Padding(0, 7).Radius(5).Center().Shrink(0).
							Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
							Cursor(myui.CursorPointer).Label(tr.ResizeResetBtn)
						if rst.Hovered() {
							rst.Background(ColorControlHoverBg)
						} else {
							rst.Background(ColorControlFillBg)
						}
						rst.Children(func() {
							myui.Text(c, tr.ResizeResetBtn).FontSize(10).TextColor(ColorAccentBright).NoWrap()
						})
						if rst.Clicked() {
							a.recordEditSnapshot()
							a.Recipe.ResizeW = 0
							a.Recipe.ResizeH = 0
							a.resizeWDraft = strconv.Itoa(outW)
							a.resizeHDraft = strconv.Itoa(outH)
						}
					}
					resLock := cropLockBtn(c, "qe-resize-lock", a.resizeLockAspect, incContrast, tr.LockAspectTip)
					if resLock.Clicked() {
						a.resizeLockAspect = !a.resizeLockAspect
					}
				}
			})

			if expanded {
				prevW, prevH := a.resizeWDraft, a.resizeHDraft
				effWStr := a.resizeLastWStr
				if effW != a.resizeLastW || effWStr == "" {
					effWStr = strconv.Itoa(effW)
				}
				effHStr := a.resizeLastHStr
				if effH != a.resizeLastH || effHStr == "" {
					effHStr = strconv.Itoa(effH)
				}
				resizeDirty := strings.TrimSpace(a.resizeWDraft) != effWStr ||
					strings.TrimSpace(a.resizeHDraft) != effHStr

				subW, subH, focW, focH, resClicked := cropDimInputRow(
					c, "qe-resize-inputs",
					"qe-res-wbox", "qe-res-w", tr.ResizeWidthLabel, &a.resizeWDraft,
					"qe-res-hbox", "qe-res-h", tr.ResizeHeightLabel, &a.resizeHDraft,
					"qe-resize-apply", tr.ResizeApplyTip, tr.ResizeApplyTip,
					resizeDirty, incContrast,
				)
				a.resizeWFocused = focW
				a.resizeHFocused = focH

				if a.resizeLockAspect && outW > 0 && outH > 0 {
					ratio := float64(outW) / float64(outH)
					if a.resizeWDraft != prevW {
						if tw, err := strconv.Atoi(strings.TrimSpace(a.resizeWDraft)); err == nil && tw >= 1 {
							a.resizeHDraft = strconv.Itoa(max(int(math.Round(float64(tw)/ratio)), 1))
						}
					} else if a.resizeHDraft != prevH {
						if th, err := strconv.Atoi(strings.TrimSpace(a.resizeHDraft)); err == nil && th >= 1 {
							a.resizeWDraft = strconv.Itoa(max(int(math.Round(float64(th)*ratio)), 1))
						}
					}
				}

				if resClicked || subW || subH {
					tw, e1 := strconv.Atoi(strings.TrimSpace(a.resizeWDraft))
					th, e2 := strconv.Atoi(strings.TrimSpace(a.resizeHDraft))
					if e1 == nil && e2 == nil && tw >= 1 && th >= 1 {
						tw = min(tw, 32768)
						th = min(th, 32768)
						a.recordEditSnapshot()
						if tw == outW && th == outH {
							a.Recipe.ResizeW = 0
							a.Recipe.ResizeH = 0
						} else {
							a.Recipe.ResizeW = tw
							a.Recipe.ResizeH = th
							a.cropUI.resizeExpanded = true
						}
						a.resizeWDraft = strconv.Itoa(tw)
						a.resizeHDraft = strconv.Itoa(th)
					}
				}

				// Quick preset pills: 50% | 75% | 1920 | 4K
				type resPreset struct {
					key   string
					label string
					tw    int
					th    int
				}
				tw1920, th1920 := fitLongEdge(outW, outH, 1920)
				tw3840, th3840 := fitLongEdge(outW, outH, 3840)
				presets := [4]resPreset{
					{"qe-res-pre-50p", "50%", max(outW/2, 1), max(outH/2, 1)},
					{"qe-res-pre-75p", "75%", max(outW*3/4, 1), max(outH*3/4, 1)},
					{"qe-res-pre-1920", "1920", tw1920, th1920},
					{"qe-res-pre-3840", "4K", tw3840, th3840},
				}
				myui.Row(c.Key("qe-resize-presets")).FillWidth().Gap(4).Children(func() {
					for _, p := range presets {
						tw, th := p.tw, p.th
						act := a.Recipe.ResizeW == tw && a.Recipe.ResizeH == th && a.Recipe.HasResizeEdits()
						btn := myui.Box(c.Key(p.key)).
							Grow(1).Basis(0).MinWidth(0).Height(26).Center().
							Cursor(myui.CursorPointer).Label(p.label)
						hov := btn.Hovered()
						styleCropTonalChip(btn, act, hov, incContrast, 0.04)
						fg, weight := ColorTextSecondary, 500
						if act {
							fg, weight = ColorTextPrimary, 600
						} else if hov {
							fg = ColorTextPrimary
						}
						btn.Children(func() {
							myui.Text(c, p.label).FontSize(10.5).Font(FontMono).FontWeight(weight).TextColor(fg).NoWrap()
						})
						if btn.Clicked() {
							a.recordEditSnapshot()
							a.Recipe.ResizeW = tw
							a.Recipe.ResizeH = th
							a.cropUI.resizeExpanded = true
							a.resizeWDraft = strconv.Itoa(tw)
							a.resizeHDraft = strconv.Itoa(th)
						}
					}
				})

				// Pixel-art crisp nearest-neighbor scaling toggle
				nnRow := myui.Row(c.Key("qe-resize-nearest")).
					FillWidth().Height(26).Padding(0, 4).Gap(8).AlignItems(myui.Center).
					Radius(RadiusSubControl).
					Cursor(myui.CursorPointer).
					Tooltip(tr.ResizeNearestTip).
					Label(tr.ResizeNearestLabel)
				if nnRow.Hovered() {
					nnRow.Background(ColorChromeHoverBg)
				}
				nnRow.Children(func() {
					cb := myui.Box(c).Size(14, 14).Center().Radius(3.5).Shrink(0)
					if a.Recipe.ResizeNearest {
						cb.Background(ColorAccentCyan)
					} else {
						cb.Background(ColorCheckboxOffBg).Border(1, ColorCheckboxOffBorder)
					}
					cb.Children(func() {
						if a.Recipe.ResizeNearest {
							myui.Icon(c, IconCheck).Size(9.5, 9.5).TextColor(ColorAccentText)
						}
					})
					myui.Text(c, tr.ResizeNearestLabel).FontSize(11).FontWeight(500).TextColor(ColorTextSecondary).SingleLine().Grow(1)
				})
				if nnRow.Clicked() {
					a.recordEditSnapshot()
					a.Recipe.ResizeNearest = !a.Recipe.ResizeNearest
				}
			}
		})
	})
}

func fitLongEdge(w, h, target int) (int, int) {
	if w <= 0 || h <= 0 || target <= 0 {
		return max(w, 1), max(h, 1)
	}
	if w >= h {
		return target, max(int(math.Round(float64(h)*float64(target)/float64(w))), 1)
	}
	return max(int(math.Round(float64(w)*float64(target)/float64(h))), 1), target
}

func (a *AppUI) buildCropComposeCard(c *myui.Context, drawerW float32) {
	st := a.State
	tr := a.tr()
	incContrast := a.effectiveIncreaseContrast()

	base := a.Recipe.EffectiveCropBase()
	draft := a.effectiveDraftCrop()
	local := base.Relativize(draft)
	canMove := !local.IsFull()
	canExpand := !base.IsFull()

	composeCard := myui.Column(c.Key("qe-compose-card")).FillWidth().Gap(10)
	composeCard.Children(func() {
		// Upper block: Composition Grid Overlay
		myui.Column(c.Key("qe-grid-sec")).FillWidth().Gap(7).Children(func() {
			myui.Row(c).FillWidth().AlignItems(myui.Center).Children(func() {
				myui.Text(c, tr.CropGridLabel).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)
				myui.Spacer(c)
				if gridSC := a.scLabel(app.ShortcutCycleGrid); gridSC != "" {
					myui.Box(c).
						MinWidth(20).Height(18).Padding(0, 5).Center().
						Radius(RadiusSubControl).
						Background(ColorKeyCapBg).
						Border(1, ColorKeyCapBorder).
						Shrink(0).
						Children(func() {
							myui.Text(c, gridSC).FontSize(10).Font(FontMono).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
						})
				}
			})
			track := myui.Column(c.Key("qe-grid-track")).
				FillWidth().Padding(2).Gap(2).
				Radius(RadiusControl).
				Background(ColorMatteTrackBg).
				Border(1, ColorMatteBorder)
			track.Children(func() {
				grids := []struct {
					m   uint8
					lbl string
				}{
					{0, tr.GridThirds},
					{1, tr.GridGolden},
					{2, tr.GridSpiral},
					{3, tr.GridDiag},
					{4, tr.GridCenter},
					{5, tr.GridNone},
				}
				columns := len(grids)
				if drawerW < 272 {
					columns = 3
				}
				for start := 0; start < len(grids); start += columns {
					myui.Row(c.Key(start)).FillWidth().Gap(2).Children(func() {
						for _, g := range grids[start:min(start+columns, len(grids))] {
							g := g
							act := a.cropUI.gridMode == g.m
							b := myui.Box(c.Key(fmt.Sprintf("qe-grid-%d", g.m))).
								Grow(1).Basis(0).MinWidth(0).Height(26).Center().
								Cursor(myui.CursorPointer).Label(g.lbl)
							hov := b.Hovered()
							b.Radius(RadiusSubControl).Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true})
							switch {
							case act:
								borderCol := ColorSegmentedThumbBorder
								if incContrast {
									borderCol = ColorHighContrastBorder
								}
								b.Background(ColorSegmentedThumbBg).Border(1, borderCol)
							case hov:
								b.Background(ColorChromeHoverBg)
							}
							fg, weight := ColorTextMuted, 500
							if act {
								fg, weight = ColorTextPrimary, 600
							} else if hov {
								fg = ColorTextPrimary
							}
							gridFont := float32(10.5)
							if columns == len(grids) && len(tr.GridThirds) > 0 && tr.GridThirds[0] < 0x80 {
								gridFont = 9.75
							}
							b.Children(func() {
								myui.Text(c, g.lbl).FontSize(gridFont).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
							})
							if b.Clicked() {
								if a.cropUI.gridMode == 2 && g.m == 2 {
									a.cropUI.spiralFlip = (a.cropUI.spiralFlip + 1) % 4
								}
								a.persistCropGridMode(g.m)
							}
						}
					})
				}
			})
		})

		inspectorInsetDivider(c, 0)

		// Lower block: Symmetrical 3-column Framing Actions strip
		cropActionBtn := func(key string, ico *myui.SVG, label, tip string, enabled bool) bool {
			btn := myui.Row(c.Key(key)).
				Grow(1).Basis(0).MinWidth(0).Height(30).Padding(0, 5).Gap(4).
				AlignItems(myui.Center).Justify(myui.Center).
				Radius(RadiusControl).
				Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
				Tooltip(tip).
				Label(label)
			hov := enabled && btn.Hovered()
			txtCol := ColorTextDisabled
			icoCol := txtCol
			if enabled {
				btn.Cursor(myui.CursorPointer)
				txtCol = ColorTextPrimary
				icoCol = ColorTextSecondary
				if hov {
					btn.Background(ColorControlHoverBg).Border(1, ColorControlHoverBorder)
					icoCol = ColorTextPrimary
				} else {
					btn.Background(ColorControlFillBg).Border(1, ColorControlBorder)
				}
				if incContrast {
					btn.Border(1, ColorHighContrastBorder)
				}
			} else {
				btn.Background(ColorSurfaceSubtle).Border(1, ColorHairline)
			}
			showIcon := drawerW >= 268
			btn.Children(func() {
				if showIcon {
					myui.Icon(c, ico).Size(12.5, 12.5).TextColor(icoCol).Shrink(0)
				}
				myui.Text(c, label).FontSize(11).FontWeight(500).TextColor(txtCol).SingleLine().MinWidth(0)
			})
			return enabled && btn.Clicked()
		}

		myui.Column(c.Key("qe-framing-sec")).FillWidth().Gap(7).Children(func() {
			myui.Text(c, tr.CropAlignHeading).FontSize(11.5).FontWeight(500).TextColor(ColorTextSecondary)
			myui.Row(c.Key("qe-framing-row")).FillWidth().Gap(5).Children(func() {
				if cropActionBtn("qe-align-center", IconAlignCenter, tr.CropCenterBtn, tr.CropCenterBtn, canMove) {
					tl := 0.5 * (1.0 - local.Width())
					tt := 0.5 * (1.0 - local.Height())
					a.setDraftCrop(base.SubCrop(editor.CropRect{
						Left:   tl,
						Top:    tt,
						Right:  tl + local.Width(),
						Bottom: tt + local.Height(),
					}))
					st.Viewport.Fit()
				}
				if cropActionBtn("qe-fill-canvas", IconFullscreen, tr.CropFillCanvasBtn, tr.CropFillCanvasBtn, canMove) {
					a.Recipe.Aspect = editor.AspectFree
					a.Recipe.CustomAspect = 0
					a.setDraftCrop(base)
					st.Viewport.Fit()
				}
				if cropActionBtn("qe-expand-crop-base", IconImageFrame, tr.ExpandFullCropBtn, tr.ExpandFullCropTip, canExpand) {
					a.Recipe.ExpandCropBaseToFull()
					a.setDraftCrop(draft)
					st.Viewport.Fit()
				}
			})
			myui.Row(c.Key("qe-smart-trim-row")).FillWidth().Children(func() {
				if cropActionBtn("qe-smart-trim", iconSmartTrim, tr.SmartTrimBtn, tr.SmartTrimTip, st.HasImage()) {
					a.applySmartTrim(c)
				}
			})
		})
	})
}

func (a *AppUI) buildAdjustmentsSection(c *myui.Context, asset *decoder.Asset, drawerW float32) {
	tr := a.tr()

	var curHist cache.Histogram
	if a.histCache.valid && asset != nil && a.histCache.thumb == asset.Thumb && a.histCache.path == a.State.Playlist.Current() {
		curHist = a.histCache.hist
	} else if asset != nil {
		curHist = a.metaStore.GetForAsset(a.State.Playlist.Current(), asset, cache.MetaHistogram).Hist
	}

	var presetBmps *[presetCount]*myui.Bitmap
	if asset != nil && asset.Thumb != nil {
		presetBmps = a.ensurePresetThumbs(a.State.Playlist.Current(), asset.Thumb)
	}

	a.ensureCustomPresetsLoaded()
	ex := a.editExtra()
	activeCustom := a.findActiveCustomPreset()

	// 4 semantic Windows 11 Fluent 2 module cards:
	//   1. Filters (2×4 live graded presets + User Custom Presets + .cube 3D LUT + contextual Strength slider)
	//   2. Light   (inline [ Sliders | Curve ] switch fusing Exposure..Blacks + RGB Tone Curve)
	//   3. Color   (inline [ Global  | HSL   ] switch fusing WB/Sat + 8-Band HSL Color Mixer)
	//   4. Detail  (Clarity / Dehaze / Sharpness / Vignette / Denoise / Grain + Spot Heal)
	myui.Column(c.Key("qe-adjust-sec")).FillWidth().Gap(9).Children(func() {
		// Card 1: Live Thumbnail Filter Presets + Custom Presets + .cube 3D LUT
		presetCardMod := a.Recipe.ActivePreset != editor.FilmOriginal || activeCustom != nil || a.Recipe.HasLUTEdits()
		a.buildSemanticAdjustCardKeys(c, cardPresetsKeys, tr.PresetsHeading,
			!a.adjustUI.collapsePresets,
			presetCardMod,
			func() { a.adjustUI.collapsePresets = !a.adjustUI.collapsePresets },
			func() {
				a.recordEditSnapshot()
				a.adjustUI.autoActive = false
				ex.activeCustomPresetID = ""
				a.Recipe.ApplyPreset(editor.FilmOriginal)
				if a.grader != nil {
					a.grader.ClearLUTCache()
				}
			},
			func() {
				myui.Row(c.Key("qe-presets-hdr-actions")).Gap(3).AlignItems(myui.Center).Shrink(0).Children(func() {
					addBtn := myui.Box(c.Key("qe-preset-save-btn")).
						Size(20, 20).Radius(RadiusSubControl).Center().Shrink(0).
						Cursor(myui.CursorPointer).
						Tooltip(tr.PresetSaveBtn).
						Label(tr.PresetSaveBtn)
					if ex.savePresetOpen {
						addBtn.Background(ColorActiveNeutralBg)
					} else if addBtn.Hovered() {
						addBtn.Background(ColorChromeHoverBg)
					}
					addCol := ColorTextSecondary
					if ex.savePresetOpen {
						addCol = ColorAccentBright
					} else if addBtn.Hovered() {
						addCol = ColorTextPrimary
					}
					addBtn.Children(func() {
						myui.Icon(c, IconPlus).Size(11, 11).TextColor(addCol)
					})
					if addBtn.Clicked() {
						ex.savePresetOpen = !ex.savePresetOpen
						if ex.savePresetOpen {
							a.adjustUI.collapsePresets = false
							ex.savePresetName = ""
						}
					}

					impBtn := myui.Box(c.Key("qe-preset-import-btn")).
						Size(20, 20).Radius(RadiusSubControl).Center().Shrink(0).
						Cursor(myui.CursorPointer).
						Tooltip(tr.PresetImportBtn).
						Label(tr.PresetImportBtn)
					if impBtn.Hovered() {
						impBtn.Background(ColorChromeHoverBg)
					}
					impCol := ColorTextSecondary
					if impBtn.Hovered() {
						impCol = ColorTextPrimary
					}
					impBtn.Children(func() {
						myui.Icon(c, iconImportFile).Size(11, 11).TextColor(impCol)
					})
					if impBtn.Clicked() && a.State.Host != nil {
						a.openDataFile(tr.FilePreset, "json", func(paths []string) {
							if len(paths) > 0 && strings.TrimSpace(paths[0]) != "" {
								_, _ = a.importCustomPresetFromPath(c, paths[0])
							}
						})
					}
				})
			},
			func() {
				// Inline Save Preset Naming Row (toggled by '+' button in header)
				if ex.savePresetOpen {
					myui.Row(c.Key("qe-preset-save-row")).FillWidth().Height(28).Gap(5).AlignItems(myui.Center).Children(func() {
						inpWrap := myui.Row(c.Key("qe-preset-save-wrap")).
							Grow(1).MinWidth(0).FillHeight().Padding(0, 7).AlignItems(myui.Center).
							Radius(RadiusSubControl).Background(ColorMatteTrackBg).Border(1, ColorAccentBorder)
						var submitted bool
						inpWrap.Children(func() {
							inp := myui.TextInputBase(c.Key("qe-preset-save-input"), &ex.savePresetName).
								Bind(&ex.savePresetHandle).
								Grow(1).MinWidth(0).AutoFocus().Padding(0).FontSize(11).
								Background(myui.Transparent).Border(0, myui.Transparent).
								FocusRingColor(myui.Transparent).TextColor(ColorTextPrimary).
								Placeholder(tr.PresetNamePlaceholder).
								Label(tr.PresetSaveTitle).
								OnTextKey(func(k myui.TextKey) bool {
									if k.Key == myui.KeyEscape {
										ex.savePresetOpen = false
										ex.savePresetName = ""
										ex.savePresetHandle.CancelFocus(c)
										return true
									}
									return false
								})
							submitted = inp.Submitted()
						})
						okBtn := myui.Box(c.Key("qe-preset-save-confirm")).
							Size(26, 26).Radius(RadiusSubControl).Center().Shrink(0).
							Cursor(myui.CursorPointer).Tooltip(tr.PresetSaveBtn).Label(tr.PresetSaveTitle + " Confirm")
						if okBtn.Hovered() {
							okBtn.Background(ColorAccentHover)
						} else {
							okBtn.Background(ColorAccentSoft).Border(1, ColorAccentBorder)
						}
						okBtn.Children(func() {
							myui.Icon(c, IconCheck).Size(12, 12).TextColor(ColorAccentBright)
						})
						cancelBtn := myui.Box(c.Key("qe-preset-save-cancel")).
							Size(24, 24).Radius(RadiusSubControl).Center().Shrink(0).
							Cursor(myui.CursorPointer).Tooltip(tr.CancelBtn).Label(tr.CancelBtn)
						if cancelBtn.Hovered() {
							cancelBtn.Background(ColorChromeHoverBg)
						}
						cancelBtn.Children(func() {
							myui.Icon(c, IconWinClose).Size(10, 10).TextColor(ColorTextMuted)
						})
						if submitted || okBtn.Clicked() {
							if strings.TrimSpace(ex.savePresetName) != "" {
								_, _ = a.saveCurrentAsCustomPreset(c, ex.savePresetName)
							}
						} else if cancelBtn.Clicked() {
							ex.savePresetOpen = false
							ex.savePresetName = ""
						}
					})
				}

				type filmItem struct {
					p       editor.FilmPreset
					tileKey string
					prevKey string
					lbl     string
					c0      myui.Color
					c1      myui.Color
				}
				presetRows := [2][4]filmItem{
					{
						{editor.FilmOriginal, "preset-none", "preset-prev-none", tr.PresetOrig, myui.Hex("#64748B"), myui.Hex("#334155")},
						{editor.FilmVivid, "preset-vivid", "preset-prev-vivid", tr.PresetVivid, myui.Hex("#38BDF8"), myui.Hex("#10B981")},
						{editor.FilmGolden, "preset-warm", "preset-prev-warm", tr.PresetWarm, myui.Hex("#F59E0B"), myui.Hex("#B45309")},
						{editor.FilmNordic, "preset-cool", "preset-prev-cool", tr.PresetCool, myui.Hex("#60A5FA"), myui.Hex("#1E3A5F")},
					},
					{
						{editor.FilmSilverBW, "preset-mono", "preset-prev-mono", tr.PresetMono, myui.Hex("#CBD5E1"), myui.Hex("#27272A")},
						{editor.FilmPunchy, "preset-punch", "preset-prev-punch", tr.PresetPunch, myui.Hex("#F97316"), myui.Hex("#18181B")},
						{editor.FilmFuji, "preset-fuji", "preset-prev-fuji", tr.PresetFuji, myui.Hex("#6EE7B7"), myui.Hex("#3B5E54")},
						{editor.FilmCinemaTeal, "preset-cinema", "preset-prev-cinema", tr.PresetCinema, myui.Hex("#06B6D4"), myui.Hex("#C2410C")},
					},
				}

				myui.Column(c.Key("film-preset-grid")).FillWidth().Gap(6).Children(func() {
					for ri, rowItems := range presetRows {
						myui.Row(c.Key(filmPresetBarKeys[ri])).FillWidth().Gap(6).Children(func() {
							for _, fp := range rowItems {
								fp := fp
								active := activeCustom == nil && a.isPresetActive(fp.p)
								var thumbBmp *myui.Bitmap
								if presetBmps != nil && int(fp.p) < len(presetBmps) {
									thumbBmp = presetBmps[fp.p]
								}

								tile := myui.Column(c.Key(fp.tileKey)).
									Grow(1).Basis(0).MinWidth(0).Gap(3).
									AlignItems(myui.Center).
									Cursor(myui.CursorPointer).
									Label(fp.lbl)
								hov := tile.Hovered()

								fg, weight := ColorTextSecondary, 500
								if active {
									fg, weight = ColorTextPrimary, 600
								} else if hov {
									fg = ColorTextPrimary
								}

								tile.Children(func() {
									preview := myui.Box(c.Key(fp.prevKey)).
										FillWidth().Height(36).Radius(5).Clip()
									preview.Draw(func(p *myui.Painter, r myui.Rect) {
										if thumbBmp != nil {
											p.Clip(r, 5, func() {
												p.Image(thumbBmp, r, myui.Cover)
											})
										} else {
											p.FillGradient(r, myui.LinearGradient{
												Angle: 135,
												From:  fp.c0,
												To:    fp.c1,
											}, 5)
										}
										if active {
											in := myui.Rect{X: r.X + 0.75, Y: r.Y + 0.75, W: max(r.W-1.5, 1), H: max(r.H-1.5, 1)}
											p.Stroke(in, ColorAccentCyan, 4.25, 1.8)
										} else if hov {
											in := myui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: max(r.W-1, 1), H: max(r.H-1, 1)}
											p.Stroke(in, ColorControlHoverBorder, 4.5, 1.0)
										} else {
											in := myui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: max(r.W-1, 1), H: max(r.H-1, 1)}
											p.Stroke(in, ColorPhotoRim, 4.5, 1.0)
										}
									})
									myui.Text(c, fp.lbl).FontSize(10).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
								})
								if tile.Clicked() {
									a.recordEditSnapshot()
									a.adjustUI.autoActive = false
									ex.activeCustomPresetID = ""
									a.Recipe.ApplyPreset(fp.p)
								}
							}
						})
					}
				})

				// User Custom Presets Section (96x64 live graded preview tiles + Rename / Export / Delete)
				if len(ex.customPresets) > 0 {
					myui.Box(c).FillWidth().Height(1).Margin(2, 0, 0, 0).Background(ColorHairline)
					myui.Row(c.Key("qe-custom-presets-hdr")).FillWidth().AlignItems(myui.Center).Gap(6).Children(func() {
						myui.Text(c, tr.PresetCustomHeading).FontSize(10.5).FontWeight(600).TextColor(ColorTextMuted).NoWrap().Shrink(0)
						myui.Spacer(c)
						if activeCustom != nil {
							cpAct := *activeCustom
							cpActionBtn := func(key string, ico *myui.SVG, tip string, danger bool) bool {
								b := myui.Box(c.Key(key)).Size(19, 19).Radius(4).Center().Shrink(0).
									Cursor(myui.CursorPointer).Tooltip(tip).Label(tip)
								col := ColorTextSecondary
								if b.Hovered() {
									if danger {
										b.Background(ColorDangerSoft)
										col = ColorDangerText
									} else {
										b.Background(ColorChromeHoverBg)
										col = ColorTextPrimary
									}
								}
								b.Children(func() {
									myui.Icon(c, ico).Size(10.5, 10.5).TextColor(col)
								})
								return b.Clicked()
							}
							if cpActionBtn("qe-cp-rename", IconEditPen, tr.PresetRenameBtn, false) {
								if ex.renamingPresetID == cpAct.ID {
									ex.renamingPresetID = ""
								} else {
									ex.renamingPresetID = cpAct.ID
									ex.renamePresetDraft = cpAct.Name
								}
							}
							if cpActionBtn("qe-cp-export", iconExportFile, tr.PresetExportBtn, false) && a.State.Host != nil {
								defName := cpAct.Name + ".json"
								a.State.Host.SaveFileDialog(defName, func(dst string) {
									if strings.TrimSpace(dst) != "" {
										_ = a.exportCustomPresetToPath(c, cpAct, dst)
									}
								})
							}
							if cpActionBtn("qe-cp-delete", IconTrash, tr.PresetDeleteBtn, true) {
								_ = a.deleteCustomPreset(c, cpAct)
							}
						}
					})

					if activeCustom != nil && ex.renamingPresetID == activeCustom.ID {
						cpTarget := *activeCustom
						myui.Row(c.Key("qe-cp-rename-row")).FillWidth().Height(26).Gap(4).AlignItems(myui.Center).Children(func() {
							wrap := myui.Row(c).Grow(1).MinWidth(0).FillHeight().Padding(0, 6).AlignItems(myui.Center).
								Radius(RadiusSubControl).Background(ColorMatteTrackBg).Border(1, ColorAccentBorder)
							var sub bool
							wrap.Children(func() {
								inp := myui.TextInputBase(c.Key("qe-cp-rename-inp"), &ex.renamePresetDraft).
									Bind(&ex.renamePresetHandle).
									Grow(1).MinWidth(0).AutoFocus().Padding(0).FontSize(11).
									Background(myui.Transparent).Border(0, myui.Transparent).
									FocusRingColor(myui.Transparent).TextColor(ColorTextPrimary).
									Label(tr.PresetRenameBtn).
									OnTextKey(func(k myui.TextKey) bool {
										if k.Key == myui.KeyEscape {
											ex.renamingPresetID = ""
											ex.renamePresetHandle.CancelFocus(c)
											return true
										}
										return false
									})
								sub = inp.Submitted()
							})
							okB := myui.Box(c.Key("qe-cp-rename-ok")).Size(24, 24).Radius(4).Center().Shrink(0).
								Cursor(myui.CursorPointer).Label(tr.PresetRenameBtn + " OK")
							if okB.Hovered() {
								okB.Background(ColorAccentHover)
							} else {
								okB.Background(ColorAccentSoft)
							}
							okB.Children(func() { myui.Icon(c, IconCheck).Size(11, 11).TextColor(ColorAccentBright) })
							if sub || okB.Clicked() {
								if strings.TrimSpace(ex.renamePresetDraft) != "" {
									_, _ = a.renameCustomPreset(c, cpTarget.ID, ex.renamePresetDraft)
								}
							}
						})
					}

					const cols = 4
					curPath := a.State.Playlist.Current()
					var curThumb *image.NRGBA
					if asset != nil {
						curThumb = asset.Thumb
					}
					myui.Column(c.Key("qe-custom-preset-grid")).FillWidth().Gap(6).Children(func() {
						for start := 0; start < len(ex.customPresets); start += cols {
							end := min(start+cols, len(ex.customPresets))
							rowSlice := ex.customPresets[start:end]
							myui.Row(c.Key(fmt.Sprintf("qe-cp-row-%d", start))).FillWidth().Gap(6).Children(func() {
								for _, cp := range rowSlice {
									cp := cp
									act := ex.activeCustomPresetID == cp.ID
									thumbBmp := a.ensureCustomPresetThumb(curPath, curThumb, cp)
									tile := myui.Column(c.Key("cp-tile-" + cp.ID)).
										Grow(1).Basis(0).MinWidth(0).Gap(3).
										AlignItems(myui.Center).
										Cursor(myui.CursorPointer).
										Tooltip(cp.Name).
										Label(cp.Name)
									hov := tile.Hovered()
									fg, weight := ColorTextSecondary, 500
									if act {
										fg, weight = ColorTextPrimary, 600
									} else if hov {
										fg = ColorTextPrimary
									}
									tile.Children(func() {
										preview := myui.Box(c.Key("cp-prev-" + cp.ID)).FillWidth().Height(36).Radius(5).Clip()
										preview.Draw(func(p *myui.Painter, r myui.Rect) {
											if thumbBmp != nil {
												p.Clip(r, 5, func() { p.Image(thumbBmp, r, myui.Cover) })
											} else {
												p.FillGradient(r, myui.LinearGradient{
													Angle: 135, From: myui.Hex("#38BDF8"), To: myui.Hex("#6366F1"),
												}, 5)
											}
											if act {
												in := myui.Rect{X: r.X + 0.75, Y: r.Y + 0.75, W: max(r.W-1.5, 1), H: max(r.H-1.5, 1)}
												p.Stroke(in, ColorAccentCyan, 4.25, 1.8)
											} else if hov {
												in := myui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: max(r.W-1, 1), H: max(r.H-1, 1)}
												p.Stroke(in, ColorControlHoverBorder, 4.5, 1.0)
											} else {
												in := myui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: max(r.W-1, 1), H: max(r.H-1, 1)}
												p.Stroke(in, ColorPhotoRim, 4.5, 1.0)
											}
										})
										myui.Text(c, cp.Name).FontSize(10).FontWeight(weight).TextColor(fg).SingleLine().TruncateMiddle()
									})
									if tile.Clicked() {
										a.applyCustomPreset(cp, 100)
									}
								}
								for pad := len(rowSlice); pad < cols; pad++ {
									myui.Box(c).Grow(1).Basis(0).MinWidth(0)
								}
							})
						}
					})
				}

				if a.Recipe.ActivePreset != editor.FilmOriginal || activeCustom != nil {
					myui.Box(c).FillWidth().Height(1).Margin(2, 0, 0, 0).Background(ColorHairline)
					prevAmt := a.Recipe.PresetAmount
					a.presetStrengthSlider(c, "sl-preset-amt", tr.PresetStrength, &a.Recipe.PresetAmount)
					if math.Abs(a.Recipe.PresetAmount-prevAmt) > 0.05 {
						if activeCustom != nil {
							a.Recipe.ApplyCustomPreset(*activeCustom, a.Recipe.PresetAmount)
							a.histCache.valid = false
						} else {
							a.Recipe.ApplyPresetWithAmount(a.Recipe.ActivePreset, a.Recipe.PresetAmount)
						}
					}
				}
			},
		)

		// Card 2: Light — Semantic Fusion of Tonal Sliders & RGB Tone Curve
		lightExpanded := !a.adjustUI.collapseLight
		lightHasSliders := a.Recipe.HasLightEdits()
		lightHasCurve := a.Recipe.HasCurveEdits()
		lightModified := lightHasSliders || lightHasCurve
		if lightExpanded {
			if a.adjustUI.lightMode == 1 {
				lightModified = lightHasCurve
			} else {
				lightModified = lightHasSliders
			}
		}
		a.buildSemanticAdjustCardKeys(c, cardLightKeys, tr.LightGroupHeading,
			lightExpanded,
			lightModified,
			func() { a.adjustUI.collapseLight = !a.adjustUI.collapseLight },
			func() {
				a.recordEditSnapshot()
				if !lightExpanded || a.adjustUI.lightMode == 0 {
					a.Recipe.ResetLight()
				}
				if !lightExpanded || a.adjustUI.lightMode == 1 {
					a.Recipe.CurveMaster.Reset()
					a.Recipe.CurveR.Reset()
					a.Recipe.CurveG.Reset()
					a.Recipe.CurveB.Reset()
					a.Recipe.ActivePreset = editor.FilmOriginal
					a.adjustUI.curveDragKnot = -1
				}
				a.adjustUI.autoActive = false
			},
			func() {
				a.buildCardModeSwitch(c, "qe-light-mode-switch", a.adjustUI.lightMode, [2]cardModeOpt{
					{0, "qe-sub-sliders", tr.LightSlidersTab, lightHasSliders},
					{1, "qe-sub-curve", tr.ToneCurveTab, lightHasCurve},
				}, func(mode uint8) {
					a.adjustUI.lightMode = mode
					a.adjustUI.collapseLight = false
					a.adjustUI.curveDragKnot = -1
				})
			},
			func() {
				if a.adjustUI.lightMode == 1 {
					a.buildToneCurveEditor(c, curHist, drawerW)
					return
				}
				a.darkroomSliderKeys(c, slExposureKeys, tr.Exposure, tr.SliderResetTip, &a.Recipe.Exposure, -2.0, 2.0, formatEVReadout)
				a.darkroomSliderKeys(c, slContrastKeys, tr.Contrast, tr.SliderResetTip, &a.Recipe.Contrast, -50, 50, formatSignedInt)
				a.darkroomSliderKeys(c, slHighlightsKeys, tr.Highlights, tr.SliderResetTip, &a.Recipe.Highlights, -50, 50, formatSignedInt)
				a.darkroomSliderKeys(c, slShadowsKeys, tr.Shadows, tr.SliderResetTip, &a.Recipe.Shadows, -50, 50, formatSignedInt)
				a.darkroomSliderKeys(c, slWhitesKeys, tr.Whites, tr.SliderResetTip, &a.Recipe.Whites, -50, 50, formatSignedInt)
				a.darkroomSliderKeys(c, slBlacksKeys, tr.Blacks, tr.SliderResetTip, &a.Recipe.Blacks, -50, 50, formatSignedInt)
			},
		)

		// Card 3: Color — Semantic Fusion of Global Color & 6-Band HSL Color Mixer
		colorExpanded := !a.adjustUI.collapseColor
		colorHasGlobal := a.Recipe.HasColorGroupEdits()
		colorHasHSL := a.Recipe.HasHSLEdits()
		colorModified := colorHasGlobal || colorHasHSL
		if colorExpanded {
			if a.adjustUI.colorMode == 1 {
				colorModified = colorHasHSL
			} else {
				colorModified = colorHasGlobal
			}
		}
		a.buildSemanticAdjustCardKeys(c, cardColorKeys, tr.ColorGroupHeading,
			colorExpanded,
			colorModified,
			func() { a.adjustUI.collapseColor = !a.adjustUI.collapseColor },
			func() {
				a.recordEditSnapshot()
				if !colorExpanded || a.adjustUI.colorMode == 0 {
					a.Recipe.ResetColorGroup()
				}
				if !colorExpanded || a.adjustUI.colorMode == 1 {
					a.Recipe.HSL = [editor.HSLBandCount]editor.HSLShift{}
					a.Recipe.ActivePreset = editor.FilmOriginal
				}
				a.adjustUI.autoActive = false
			},
			func() {
				a.buildCardModeSwitch(c, "qe-color-mode-switch", a.adjustUI.colorMode, [2]cardModeOpt{
					{0, "qe-sub-color-global", tr.ColorGlobalTab, colorHasGlobal},
					{1, "qe-sub-hsl", tr.HSLMixerTab, colorHasHSL},
				}, func(mode uint8) {
					a.adjustUI.colorMode = mode
					a.adjustUI.collapseColor = false
				})
			},
			func() {
				if a.adjustUI.colorMode == 1 {
					a.buildHSLMixerEditor(c)
					return
				}
				a.darkroomSliderTintedKeys(c, slWarmthKeys, tr.Warmth, tr.SliderResetTip, &a.Recipe.Warmth, -50, 50, formatSignedInt,
					myui.RGBA(56, 189, 248, 0.28), myui.RGBA(251, 191, 36, 0.30))
				a.darkroomSliderTintedKeys(c, slTintKeys, tr.Tint, tr.SliderResetTip, &a.Recipe.Tint, -50, 50, formatSignedInt,
					myui.RGBA(52, 211, 153, 0.28), myui.RGBA(232, 121, 249, 0.28))
				a.darkroomSliderKeys(c, slVibranceKeys, tr.Vibrance, tr.SliderResetTip, &a.Recipe.Vibrance, -50, 50, formatSignedInt)
				a.darkroomSliderKeys(c, slSaturationKeys, tr.Saturation, tr.SliderResetTip, &a.Recipe.Saturation, -50, 50, formatSignedInt)

				// Compact .cube 3D LUT Loader + Live Intensity Row (lives inside Color card keeping Presets->Light compact)
				myui.Box(c).FillWidth().Height(1).Margin(2, 0, 0, 0).Background(ColorHairline)
				myui.Column(c.Key("qe-lut-sec")).FillWidth().Gap(5).Children(func() {
					lutName := tr.LUTNone
					hasLUT := a.Recipe.LUTPath != ""
					if hasLUT {
						lutName = filepath.Base(a.Recipe.LUTPath)
						if lut, err := editor.LoadCubeLUTCached(a.Recipe.LUTPath); err == nil && lut != nil && strings.TrimSpace(lut.Title) != "" {
							lutName = strings.TrimSpace(lut.Title)
						}
					}
					myui.Row(c.Key("qe-lut-row")).FillWidth().Height(24).Gap(5).AlignItems(myui.Center).Children(func() {
						myui.Icon(c, iconLUTCube).Size(12, 12).TextColor(ColorTextSecondary).Shrink(0)
						myui.Text(c, tr.LUTHeading).FontSize(11).FontWeight(600).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
						nameCol := ColorTextMuted
						if hasLUT {
							nameCol = ColorAccentBright
						}
						myui.Text(c, lutName).FontSize(10.5).TextColor(nameCol).SingleLine().TruncateMiddle().Grow(1).MinWidth(0)

						loadBtn := myui.Box(c.Key("qe-lut-load")).
							Height(22).Padding(0, 7).Radius(RadiusSubControl).Center().Shrink(0).
							Cursor(myui.CursorPointer).Label(tr.LUTLoadBtn)
						if loadBtn.Hovered() {
							loadBtn.Background(ColorControlHoverBg).Border(1, ColorControlHoverBorder)
						} else {
							loadBtn.Background(ColorControlFillBg).Border(1, ColorControlBorder)
						}
						loadBtn.Children(func() {
							myui.Text(c, tr.LUTLoadBtn).FontSize(10).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()
						})
						if loadBtn.Clicked() && a.State.Host != nil {
							a.openDataFile(tr.FileLUT, "cube", func(paths []string) {
								if len(paths) > 0 && strings.TrimSpace(paths[0]) != "" {
									_ = a.loadCubeLUTFromPath(c, paths[0])
								}
							})
						}

						if hasLUT {
							clrBtn := myui.Box(c.Key("qe-lut-clear")).
								Size(22, 22).Radius(RadiusSubControl).Center().Shrink(0).
								Cursor(myui.CursorPointer).Tooltip(tr.LUTClearBtn).Label(tr.LUTClearBtn)
							clrCol := ColorTextSecondary
							if clrBtn.Hovered() {
								clrBtn.Background(ColorDangerSoft)
								clrCol = ColorDangerText
							}
							clrBtn.Children(func() {
								myui.Icon(c, IconWinClose).Size(9.5, 9.5).TextColor(clrCol)
							})
							if clrBtn.Clicked() {
								a.clearCubeLUT()
							}
						}
					})
					if hasLUT {
						prevLUT := a.Recipe.LUTIntensity
						a.presetStrengthSlider(c, slLUTIntensityKeys.root, tr.LUTIntensity, &a.Recipe.LUTIntensity)
						if math.Abs(a.Recipe.LUTIntensity-prevLUT) > 0.05 {
							a.histCache.valid = false
						}
					}
				})
			},
		)

		// Card 4: Detail & Optics (+ Denoise, Grain & Spot Heal)
		a.buildSemanticAdjustCardKeys(c, cardOpticsKeys, tr.OpticsGroupHeading,
			!a.adjustUI.collapseDetail,
			a.Recipe.HasDetailEdits() || a.Recipe.HasSpotHeals(),
			func() { a.adjustUI.collapseDetail = !a.adjustUI.collapseDetail },
			func() {
				a.recordEditSnapshot()
				a.Recipe.ResetDetailOptics()
				a.Recipe.ResetSpotHeals()
				a.adjustUI.autoActive = false
			},
			nil,
			func() {
				a.darkroomSliderKeys(c, slClarityKeys, tr.Clarity, tr.SliderResetTip, &a.Recipe.Clarity, -50, 50, formatSignedInt)
				a.darkroomSliderKeys(c, slDehazeKeys, tr.Dehaze, tr.SliderResetTip, &a.Recipe.Dehaze, -50, 50, formatSignedInt)
				a.darkroomSliderKeys(c, slSharpnessKeys, tr.Sharpness, tr.SliderResetTip, &a.Recipe.Sharpness, 0, 100, formatPctInt)
				a.darkroomSliderKeys(c, slVignetteKeys, tr.Vignette, tr.SliderResetTip, &a.Recipe.Vignette, -50, 50, formatSignedInt)
				a.darkroomSliderKeys(c, slDenoiseKeys, tr.Denoise, tr.SliderResetTip, &a.Recipe.Denoise, 0, 100, formatPctInt)
				a.darkroomSliderKeys(c, slGrainKeys, tr.Grain, tr.SliderResetTip, &a.Recipe.Grain, 0, 100, formatPctInt)

				// Compact Spot Heal toggle & dab management strip
				myui.Box(c).FillWidth().Height(1).Margin(2, 0, 0, 0).Background(ColorHairline)
				myui.Column(c.Key("qe-spot-heal-sec")).FillWidth().Gap(5).Children(func() {
					shActive := a.spotHealActive()
					dabCount := len(a.Recipe.SpotHeals)
					myui.Row(c.Key("qe-spot-heal-row")).FillWidth().Height(26).Gap(6).AlignItems(myui.Center).Children(func() {
						shBtn := myui.Row(c.Key("qe-sidebar-spot-heal")).
							Grow(1).FillHeight().Padding(0, 8).Gap(5).
							AlignItems(myui.Center).Justify(myui.Center).
							Radius(RadiusSubControl).
							Cursor(myui.CursorPointer).
							Tooltip(tr.SpotHealTip).
							Label(tr.SpotHealBtn + " Toggle")
						StyleMattePill(shBtn, RadiusSubControl, shActive, shBtn.Hovered())
						fg := ColorTextSecondary
						if shActive {
							fg = ColorAccentBright
						} else if shBtn.Hovered() {
							fg = ColorTextPrimary
						}
						shBtn.Children(func() {
							myui.Icon(c, iconSpotHeal).Size(12, 12).TextColor(fg).Shrink(0)
							myui.Text(c, tr.SpotHealBtn).FontSize(11).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
							if dabCount > 0 {
								myui.Text(c, fmt.Sprintf("(%d)", dabCount)).FontSize(10).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextMuted).NoWrap().Shrink(0)
							}
						})
						if shBtn.Clicked() {
							a.commitPendingText()
							ex.spotHealActive = !ex.spotHealActive
							if ex.spotHealActive {
								a.adjustUI.wbPickerActive = false
								a.adjustUI.wbHoverValid = false
								a.Recipe.SplitCompare = false
							}
						}

						if dabCount > 0 {
							clr := myui.Box(c.Key("qe-spot-heal-clear")).
								Height(26).Padding(0, 8).Radius(RadiusSubControl).Center().Shrink(0).
								Cursor(myui.CursorPointer).Label(tr.SpotHealClear)
							if clr.Hovered() {
								clr.Background(ColorDangerSoft)
							} else {
								clr.Background(ColorControlFillBg).Border(1, ColorControlBorder)
							}
							clr.Children(func() {
								myui.Text(c, tr.SpotHealClear).FontSize(10.5).FontWeight(500).TextColor(ColorDangerText).NoWrap()
							})
							if clr.Clicked() {
								a.clearSpotHeals(c)
							}
						}
					})
					if shActive {
						radPct := a.spotHealRadius() * 1000.0
						prevR := radPct
						myui.Row(c.Key("qe-spot-heal-size-row")).FillWidth().AlignItems(myui.Center).Gap(6).Children(func() {
							myui.Text(c, tr.SpotHealSize).FontSize(10.5).TextColor(ColorTextMuted).NoWrap().Shrink(0)
							sl := myui.SliderBase(c.Key("qe-spot-heal-size-sl"), &radPct, 5, 120).
								Grow(1).Height(16).Padding(0, 4).Cursor(myui.CursorPointer).Label(tr.SpotHealSize)
							hot := sl.Hovered() || sl.Pressed()
							sl.Draw(func(p *myui.Painter, r myui.Rect) {
								midY := r.Y + r.H/2
								pad := float32(4)
								tw := max(r.W-2*pad, 1)
								tx := r.X + pad
								p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: tw, H: 3.0}, ColorSliderTrack, 1.5)
								t := clamp01F32(float32((radPct - 5.0) / 115.0))
								kx := tx + t*tw
								p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: kx - tx, H: 3.0}, ColorAccentCyan, 1.5)
								drawFluentSliderThumb(p, kx, midY, 5.2, hot, sl.Pressed())
							})
							if math.Abs(radPct-prevR) > 0.1 {
								ex.spotHealRadius = clampF64(radPct/1000.0, 0.005, 0.12)
							}
							myui.Text(c, fmt.Sprintf("%d", int(math.Round(radPct)))).FontSize(10).Font(FontMono).FontFeatures("tnum").TextColor(ColorAccentBright).NoWrap().Shrink(0)
						})
					}
				})
			},
		)
	})
}

func (a *AppUI) buildSemanticAdjustCard(
	c *myui.Context,
	key, title string,
	expanded, modified bool,
	onToggle func(),
	onReset func(),
	headerRight func(),
	body func(),
) {
	a.buildSemanticAdjustCardKeys(c, makeAdjustCardKeys(key), title, expanded, modified, onToggle, onReset, headerRight, body)
}

func (a *AppUI) buildSemanticAdjustCardKeys(
	c *myui.Context,
	keys adjustCardKeySet,
	title string,
	expanded, modified bool,
	onToggle func(),
	onReset func(),
	headerRight func(),
	body func(),
) {
	tr := a.tr()
	card := myui.Column(c.Key(keys.root)).
		FillWidth().Padding(9, 10, 10, 10).Gap(8).
		Radius(RadiusContainer).
		Background(ColorAdjustCardBg)
	bdr := ColorAdjustCardBorder
	if a.effectiveIncreaseContrast() {
		bdr = ColorHighContrastBorder
	}
	card.Border(1, bdr)

	card.Children(func() {
		hdr := myui.Row(c.Key(keys.hdr)).
			FillWidth().Height(22).AlignItems(myui.Center).Gap(5)
		hdrHov := hdr.Hovered()

		hdr.Children(func() {
			toggleHit := myui.Row(c.Key(keys.toggle)).
				Grow(1).FillHeight().AlignItems(myui.Center).Gap(5).
				Cursor(myui.CursorPointer).
				Label(title)
			chev := IconChevronRight
			if expanded {
				chev = IconChevronDown
			}
			titleCol := ColorTextPrimary
			if !expanded && !toggleHit.Hovered() {
				titleCol = ColorTextSecondary
			}
			toggleHit.Children(func() {
				myui.Icon(c, chev).Size(10.5, 10.5).TextColor(ColorTextMuted).Shrink(0)
				myui.Text(c, title).FontSize(12).FontWeight(600).TextColor(titleCol).NoWrap().Shrink(0)
				if modified {
					myui.Box(c).Size(5, 5).Radius(2.5).Background(ColorAccentCyan).Shrink(0)
				}
				myui.Spacer(c)
			})
			if toggleHit.Clicked() && onToggle != nil {
				onToggle()
			}

			if modified && (hdrHov || !expanded || headerRight == nil) {
				rst := myui.Box(c.Key(keys.rst)).
					Size(20, 20).Radius(RadiusSubControl).Center().Shrink(0).
					Cursor(myui.CursorPointer).
					Tooltip(tr.ResetGroupTip).
					Label(tr.ResetGroupTip)
				if rst.Hovered() {
					rst.Background(ColorChromeHoverBg)
				}
				rst.Children(func() {
					myui.Icon(c, IconReset).Size(10.5, 10.5).TextColor(ColorTextSecondary)
				})
				if rst.Clicked() && onReset != nil {
					onReset()
				}
			}

			if headerRight != nil {
				headerRight()
			}
		})

		if expanded && body != nil {
			myui.Column(c.Key(keys.body)).FillWidth().Gap(6).Children(body)
		}
	})
}

func (a *AppUI) isPresetActive(p editor.FilmPreset) bool {
	if p == editor.FilmOriginal {
		return !a.Recipe.HasColorEdits() && a.Recipe.ActivePreset == editor.FilmOriginal
	}
	if a.Recipe.ActivePreset == p {
		return true
	}
	ref := editor.PresetBaseRecipe(p)
	return a.Recipe.ColorEqualApprox(ref)
}

func (a *AppUI) buildInlineSliderReadout(
	c *myui.Context,
	key, label string,
	value *float64,
	lo, hi float64,
	displayText string,
	valColor myui.Color,
	onCommit func(float64),
) {
	ex := a.editExtra()
	if ex.editingSliderKey == key {
		wrap := myui.Row(c.Key(key+"-val-wrap")).
			Width(52).Height(18).Padding(0, 4).
			AlignItems(myui.Center).Shrink(0).
			Radius(4).Background(ColorMatteTrackBg).Border(1, ColorAccentBorder)
		commit := func() {
			raw := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(ex.editingSliderDraft, "%"), "°"))
			if v, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
				clamped := clampF64(v, lo, hi)
				if math.Abs(clamped-*value) > 1e-6 {
					a.recordEditSnapshot()
					*value = clamped
					if onCommit != nil {
						onCommit(clamped)
					}
				}
			}
			ex.editingSliderKey = ""
			ex.editingSliderDraft = ""
		}
		cancel := func() {
			ex.editingSliderKey = ""
			ex.editingSliderDraft = ""
			ex.editingSliderHandle.CancelFocus(c)
		}
		cancelled := false
		ex.editingSliderHandle.OnShortcut(c, 0, myui.KeyEscape, func() {
			cancelled = true
			cancel()
		})
		if !cancelled && c.Shortcut(0, myui.KeyEscape) {
			cancelled = true
			cancel()
		}
		wrap.Children(func() {
			inp := myui.TextInputBase(c.Key(key+"-val-inp"), &ex.editingSliderDraft).
				Bind(&ex.editingSliderHandle).
				Grow(1).MinWidth(0).AutoFocus().Padding(0).
				FontSize(10.5).Font(FontMono).FontFeatures("tnum").
				Background(myui.Transparent).Border(0, myui.Transparent).
				FocusRingColor(myui.Transparent).TextColor(ColorTextPrimary).
				Label(label + " Input").
				OnTextKey(func(k myui.TextKey) bool {
					if k.Key == myui.KeyEscape {
						cancelled = true
						cancel()
						return true
					}
					return false
				})
			if cancelled {
				return
			}
			if inp.Submitted() {
				commit()
				ex.editingSliderHandle.CancelFocus(c)
			} else if ex.editingSliderJustOpened {
				ex.editingSliderJustOpened = false
			} else if !inp.Focused() {
				commit()
			}
		})
		return
	}

	pill := myui.Box(c.Key(key+"-val-btn")).
		Padding(0, 3).Radius(3).Center().Shrink(0).
		Cursor(myui.CursorText).
		Label(label + " Value")
	if pill.Hovered() {
		pill.Background(ColorChromeHoverBg)
	}
	pill.Children(func() {
		myui.Text(c, displayText).FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(valColor).NoWrap().Shrink(0)
	})
	if pill.Clicked() {
		ex.editingSliderKey = key
		ex.editingSliderOrig = *value
		if hi-lo <= 10 {
			ex.editingSliderDraft = fmt.Sprintf("%.2f", *value)
		} else {
			ex.editingSliderDraft = fmt.Sprintf("%d", int(math.Round(*value)))
		}
		ex.editingSliderJustOpened = true
	}
}

func (a *AppUI) presetStrengthSlider(c *myui.Context, key, label string, value *float64) {
	col := myui.Column(c.Key(key)).FillWidth().Gap(1)
	col.Children(func() {
		var labelText myui.Element
		nonZero := math.Abs(*value) >= 0.5
		valueColor := ColorTextMuted
		if nonZero {
			valueColor = ColorAccentBright
		}
		myui.Row(c.Key(key + "-hdr")).FillWidth().AlignItems(myui.Center).Children(func() {
			labelText = myui.Text(c, label).FontSize(11.5).NoWrap().Shrink(0)
			myui.Spacer(c)
			a.buildInlineSliderReadout(c, key, label, value, 0, 100, fmt.Sprintf("%d%%", int(math.Round(*value))), valueColor, nil)
		})
		prevVal := *value
		sl := myui.SliderBase(c.Key(key+"-base"), value, 0, 100).
			FillWidth().Height(16).Padding(0, 6).
			Cursor(myui.CursorPointer).
			Label(label)
		if sl.Pressed() {
			if a.activeSliderDrag != key {
				cur := *value
				*value = prevVal
				a.recordEditSnapshot()
				*value = cur
				a.activeSliderDrag = key
			}
		} else if a.activeSliderDrag == key {
			a.activeSliderDrag = ""
			a.pruneNoopTopSnapshot()
		}
		if sl.DoubleClicked() {
			a.recordEditSnapshot()
			*value = 100
		}
		hot := sl.Hovered() || sl.Pressed()
		labelColor := ColorTextSecondary
		if nonZero || hot || col.Hovered() {
			labelColor = ColorTextPrimary
		}
		labelText.TextColor(labelColor)
		sl.Draw(func(p *myui.Painter, r myui.Rect) {
			midY := r.Y + r.H/2
			trackH := float32(3.0)
			pad := float32(6)
			trackW := max(r.W-2*pad, 1)
			trackX := r.X + pad
			p.Fill(myui.Rect{X: trackX, Y: midY - trackH/2, W: trackW, H: trackH}, ColorSliderTrack, trackH/2)
			valT := clamp01F32(float32(*value / 100.0))
			thumbX := trackX + valT*trackW
			if thumbX-trackX > 0.5 {
				p.Fill(myui.Rect{X: trackX, Y: midY - trackH/2, W: thumbX - trackX, H: trackH}, ColorAccentCyan, trackH/2)
			}
			drawFluentSliderThumb(p, thumbX, midY, 5.8, hot, sl.Pressed())
		})
	})
}

func (a *AppUI) darkroomSlider(c *myui.Context, key, label, resetTip string, value *float64, lo, hi float64, format func(float64) string) {
	a.darkroomSliderTintedKeys(c, makeSliderKeys(key), label, resetTip, value, lo, hi, format, myui.Transparent, myui.Transparent)
}

func (a *AppUI) darkroomSliderKeys(c *myui.Context, keys sliderKeySet, label, resetTip string, value *float64, lo, hi float64, format func(float64) string) {
	a.darkroomSliderTintedKeys(c, keys, label, resetTip, value, lo, hi, format, myui.Transparent, myui.Transparent)
}

func (a *AppUI) darkroomSliderTinted(
	c *myui.Context,
	key, label, resetTip string,
	value *float64,
	lo, hi float64,
	format func(float64) string,
	leftTint, rightTint myui.Color,
) {
	a.darkroomSliderTintedKeys(c, makeSliderKeys(key), label, resetTip, value, lo, hi, format, leftTint, rightTint)
}

func (a *AppUI) darkroomSliderTintedKeys(
	c *myui.Context,
	keys sliderKeySet,
	label, resetTip string,
	value *float64,
	lo, hi float64,
	format func(float64) string,
	leftTint, rightTint myui.Color,
) {
	key := keys.root
	col := myui.Column(c.Key(keys.root)).FillWidth().Gap(1)
	nonZero := math.Abs(*value) > (hi-lo)*0.005

	col.Children(func() {
		var labelText myui.Element
		hdr := myui.Row(c.Key(keys.hdr)).FillWidth().AlignItems(myui.Center).Gap(5)
		hdr.Children(func() {
			labelText = myui.Text(c, label).FontSize(11.5).NoWrap().Shrink(0)
			myui.Spacer(c)

			// Place inline reset button to the LEFT of the numeric readout so all numbers stay
			// razor-aligned down the right margin whether 0 or modified!
			if nonZero {
				rst := myui.Box(c.Key(keys.rst)).
					Size(15, 15).Radius(RadiusSubControl).Center().
					Cursor(myui.CursorPointer).
					Tooltip(resetTip)
				if rst.Hovered() {
					rst.Background(ColorPillHover)
				}
				rst.Children(func() {
					myui.Icon(c, IconReset).Size(9.5, 9.5).TextColor(ColorTextSecondary)
				})
				if rst.Clicked() {
					a.recordEditSnapshot()
					*value = 0
					a.Recipe.ActivePreset = editor.FilmOriginal
					a.adjustUI.autoActive = false
				}
			}

			valColor := ColorTextMuted
			if nonZero {
				valColor = ColorAccentBright
			}
			a.buildInlineSliderReadout(c, key, label, value, lo, hi, format(*value), valColor, func(float64) {
				a.Recipe.ActivePreset = editor.FilmOriginal
				a.editExtra().activeCustomPresetID = ""
				a.adjustUI.autoActive = false
				a.histCache.valid = false
			})
		})
		if hdr.DoubleClicked() && nonZero {
			a.recordEditSnapshot()
			*value = 0
			a.Recipe.ActivePreset = editor.FilmOriginal
			a.adjustUI.autoActive = false
		}

		prevVal := *value
		sl := myui.SliderBase(c.Key(keys.base), value, lo, hi).
			FillWidth().Height(16).Padding(0, 6).
			Cursor(myui.CursorPointer).
			Label(label)
		if sl.Pressed() {
			if a.activeSliderDrag != key {
				cur := *value
				*value = prevVal
				a.recordEditSnapshot()
				*value = cur
				a.activeSliderDrag = key
			}
			if math.Abs(*value-prevVal) > 1e-6 {
				a.Recipe.ActivePreset = editor.FilmOriginal
				a.editExtra().activeCustomPresetID = ""
				a.adjustUI.autoActive = false
			}
		} else if a.activeSliderDrag == key {
			a.activeSliderDrag = ""
			a.pruneNoopTopSnapshot()
		}
		if sl.DoubleClicked() && math.Abs(*value) > (hi-lo)*0.001 {
			a.recordEditSnapshot()
			*value = 0
			a.Recipe.ActivePreset = editor.FilmOriginal
			a.adjustUI.autoActive = false
		}
		sl.HandleInput(func(ev myui.InputEvent) bool {
			if ev.Kind == myui.InputScroll {
				ev = a.normalizeScroll(ev)
				f := preciseSliderFactor(ev, dominantScroll(ev, -1))
				if f == 0 {
					return true
				}
				a.recordScrollEditSnapshot(key, ev.Time)
				step := (hi - lo) * 0.02
				*value = clampF64(*value-step*f, lo, hi)
				a.Recipe.ActivePreset = editor.FilmOriginal
				a.adjustUI.autoActive = false
				return true
			}
			return false
		})

		hot := sl.Hovered() || sl.Pressed()
		labelColor := ColorTextSecondary
		if nonZero || hot || hdr.Hovered() {
			labelColor = ColorTextPrimary
		}
		labelText.TextColor(labelColor)
		hasTrackGrad := leftTint.A > 0 || rightTint.A > 0
		sl.Draw(func(p *myui.Painter, r myui.Rect) {
			midY := r.Y + r.H/2
			trackH := float32(3.0)
			pad := float32(6)
			trackW := max(r.W-2*pad, 1)
			trackX := r.X + pad
			trackRect := myui.Rect{X: trackX, Y: midY - trackH/2, W: trackW, H: trackH}

			if hasTrackGrad {
				p.FillGradient(trackRect, myui.LinearGradient{
					Angle: 90,
					From:  leftTint,
					To:    rightTint,
				}, trackH/2)
			} else {
				p.Fill(trackRect, ColorSliderTrack, trackH/2)
			}

			zeroT := clamp01F32(float32((0 - lo) / (hi - lo)))
			zeroX := trackX + zeroT*trackW
			if lo < 0 && hi > 0 {
				p.Fill(myui.Rect{X: zeroX - 0.75, Y: midY - 3.2, W: 1.5, H: 6.4}, ColorSliderTick, 0.75)
			}

			valT := clamp01F32(float32((*value - lo) / (hi - lo)))
			thumbX := trackX + valT*trackW
			fillLeft := min(zeroX, thumbX)
			fillRight := max(zeroX, thumbX)
			if fillRight-fillLeft > 0.5 {
				p.Fill(myui.Rect{X: fillLeft, Y: midY - trackH/2, W: fillRight - fillLeft, H: trackH}, ColorAccentCyan, trackH/2)
			}

			drawFluentSliderThumb(p, thumbX, midY, 5.8, hot, sl.Pressed())
		})
	})
}

func drawDarkroomSliderThumb(p *myui.Painter, x, y float32, hot bool) {
	drawFluentSliderThumb(p, x, y, 6.2, hot, false)
}

// buildQuickEditStageOverlay mounts the clean non-overlapping stage layers:
//   - WB Eyedropper interactive loupe (when Adjust tab && wbPickerActive)
//   - Straighten Ruler reference line OR Crop 9-zone + 4 outer-corner rotation handles (when CropActive)
//   - Vector/Step/Text/Mosaic Annotation layer
//   - Split Compare draggable curtain
func (a *AppUI) buildQuickEditStageOverlay(c *myui.Context, dst myui.Rect, asset *decoder.Asset) {
	if asset == nil || dst.W <= 2 || dst.H <= 2 {
		a.cropDrag.handle = ""
		return
	}
	if a.State.Mode == app.ModeAnnotate {
		a.cropDrag.handle = ""
		a.buildAnnotateStageView(c, dst, asset)
		return
	}
	if a.State.PureCanvas {
		a.cropDrag.handle = ""
		return
	}
	if a.State.Mode != app.ModeQuickEdit {
		a.cropDrag.handle = ""
		if a.hasAnnotations() {
			a.buildAnnotateStageView(c, dst, asset)
		}
		return
	}

	if a.CompareHoldActive {
		a.cropDrag.handle = ""
	}
	if a.Recipe.SplitCompare && !a.CompareHoldActive {
		a.State.CropActive = false
	}
	if !a.State.CropActive && a.cropDrag.handle != "split" {
		a.cropDrag.handle = ""
	}
	if !a.Recipe.SplitCompare && a.cropDrag.handle == "split" {
		a.cropDrag.handle = ""
	}

	if a.State.CropActive && !a.Recipe.SplitCompare && !a.CompareHoldActive {
		if a.cropUI.rulerActive {
			a.buildCropRulerOverlay(c, dst)
		} else {
			a.buildCropInteractiveOverlay(c, dst, asset)
		}
	} else if !a.State.CropActive && a.adjustUI.wbPickerActive && !a.CompareHoldActive {
		a.buildWBEyedropperOverlay(c, dst, asset)
	} else if !a.State.CropActive && a.spotHealActive() && !a.CompareHoldActive {
		a.buildSpotHealOverlay(c, dst, asset)
	}

	a.buildAnnotateStageView(c, dst, asset)

	if a.Recipe.SplitCompare && !a.CompareHoldActive {
		a.buildSplitCompareOverlay(c, dst)
	}
}

func (a *AppUI) sampleSourceThumbAtStagePos(dst myui.Rect, asset *decoder.Asset, localX, localY float32) (r, g, b float64, r8, g8, b8 uint8, ok bool) {
	if asset == nil || asset.Thumb == nil || dst.W <= 1 || dst.H <= 1 {
		return 0, 0, 0, 0, 0, 0, false
	}
	uvX := clampF64(float64((localX-dst.X)/dst.W), 0, 1)
	uvY := clampF64(float64((localY-dst.Y)/dst.H), 0, 1)

	crop := a.stageDisplayCrop()
	su := crop.Left + uvX*crop.Width()
	sv := crop.Top + uvY*crop.Height()

	rot := ((a.State.Viewport.Rotation90 % 360) + 360) % 360
	rotSteps := rot / 90
	ow, oh := float64(max(asset.Width, 1)), float64(max(asset.Height, 1))
	if rotSteps == 1 || rotSteps == 3 {
		ow, oh = oh, ow
	}
	if math.Abs(a.Recipe.StraightenDeg) > 0.005 || a.Recipe.HasPerspectiveEdits() {
		h0, h1, h2, _ := editor.BuildUVHomography(a.Recipe.StraightenDeg, a.Recipe.PerspectiveV, a.Recipe.PerspectiveH, ow/oh)
		su, sv = editor.EvalUVHomography(h0, h1, h2, su, sv)
	}
	if su < 0 || su > 1 || sv < 0 || sv > 1 {
		return 0, 0, 0, 0, 0, 0, false
	}
	if a.Recipe.FlipH {
		su = 1.0 - su
	}
	if a.Recipe.FlipV {
		sv = 1.0 - sv
	}
	var srcU, srcV float64
	switch rotSteps {
	case 1:
		srcU, srcV = sv, 1.0-su
	case 2:
		srcU, srcV = 1.0-su, 1.0-sv
	case 3:
		srcU, srcV = 1.0-sv, su
	default:
		srcU, srcV = su, sv
	}

	tb := asset.Thumb.Bounds()
	tw, th := tb.Dx(), tb.Dy()
	if tw <= 0 || th <= 0 {
		return 0, 0, 0, 0, 0, 0, false
	}
	cx := clampIntUI(int(math.Round(srcU*float64(tw-1))), 0, tw-1)
	cy := clampIntUI(int(math.Round(srcV*float64(th-1))), 0, th-1)

	// 3x3 spatial average suppresses ISO grain for rock-steady White Balance sampling
	var sr, sg, sb, cnt float64
	for dy := -1; dy <= 1; dy++ {
		py := tb.Min.Y + clampIntUI(cy+dy, 0, th-1)
		for dx := -1; dx <= 1; dx++ {
			px := tb.Min.X + clampIntUI(cx+dx, 0, tw-1)
			c := asset.Thumb.NRGBAAt(px, py)
			if c.A < 16 {
				continue
			}
			sr += float64(c.R)
			sg += float64(c.G)
			sb += float64(c.B)
			cnt++
		}
	}
	if cnt == 0 {
		return 0, 0, 0, 0, 0, 0, false
	}
	mr, mg, mb := sr/cnt, sg/cnt, sb/cnt
	return mr / 255.0, mg / 255.0, mb / 255.0, uint8(math.Round(mr)), uint8(math.Round(mg)), uint8(math.Round(mb)), true
}

// drawCrispLine renders an antialiased line segment at ANY angle (horizontal, vertical, or slanted).
// Note: myui.Painter.Line strictly paints axis-aligned H/V segments; StrokePath must be used for diagonals.
func drawCrispLine(p *myui.Painter, x0, y0, x1, y1, width float32, col myui.Color) {
	seg := (&myui.Path{}).MoveTo(x0, y0).LineTo(x1, y1).Cap(myui.RoundCap)
	p.StrokePath(seg, width, col)
}

// drawPrecisionReticle paints a single-layer Apple/Figma-style open-center hairline crosshair
// with zero center dot and zero Win32 monochrome cursor inversion artifacts.
func drawPrecisionReticle(p *myui.Painter, cx, cy float32) {
	const gap = float32(3.5)
	const arm = float32(6.0)
	var path myui.Path
	path.MoveTo(cx-gap-arm, cy).LineTo(cx-gap, cy)
	path.MoveTo(cx+gap, cy).LineTo(cx+gap+arm, cy)
	path.MoveTo(cx, cy-gap-arm).LineTo(cx, cy-gap)
	path.MoveTo(cx, cy+gap).LineTo(cx, cy+gap+arm)
	path.Cap(myui.RoundCap)
	p.StrokePath(&path, 2.6, myui.RGBA(0, 0, 0, 0.52))
	p.StrokePath(&path, 1.25, myui.RGBA(255, 255, 255, 0.95))
}

// drawOpticalSamplerLoupe paints a single-layer concentric color sampler ring with an unobstructed
// optical center window and live sampled color collar (zero duplicate OS crosshair or offset dot).
func drawOpticalSamplerLoupe(p *myui.Painter, cx, cy float32, swCol myui.Color) {
	// Outer contrast shadow + crisp white bezel
	p.Stroke(myui.Rect{X: cx - 14.5, Y: cy - 14.5, W: 29, H: 29}, myui.RGBA(0, 0, 0, 0.45), 14.5, 1.4)
	p.Stroke(myui.Rect{X: cx - 13.3, Y: cy - 13.3, W: 26.6, H: 26.6}, myui.RGBA(255, 255, 255, 0.95), 13.3, 1.3)
	// Concentric live-sampled color collar
	p.Stroke(myui.Rect{X: cx - 10.6, Y: cy - 10.6, W: 21.2, H: 21.2}, swCol, 10.6, 3.8)
	// Inner aperture rim keeping the exact center pixel crystal clear
	p.Stroke(myui.Rect{X: cx - 8.2, Y: cy - 8.2, W: 16.4, H: 16.4}, myui.RGBA(0, 0, 0, 0.42), 8.2, 1.0)
	p.Stroke(myui.Rect{X: cx - 7.4, Y: cy - 7.4, W: 14.8, H: 14.8}, myui.RGBA(255, 255, 255, 0.72), 7.4, 0.9)
	// Delicate outer cardinal alignment ticks
	var ticks myui.Path
	ticks.MoveTo(cx-18.0, cy).LineTo(cx-15.2, cy)
	ticks.MoveTo(cx+15.2, cy).LineTo(cx+18.0, cy)
	ticks.MoveTo(cx, cy-18.0).LineTo(cx, cy-15.2)
	ticks.MoveTo(cx, cy+15.2).LineTo(cx, cy+18.0)
	ticks.Cap(myui.RoundCap)
	p.StrokePath(&ticks, 2.2, myui.RGBA(0, 0, 0, 0.45))
	p.StrokePath(&ticks, 1.1, myui.RGBA(255, 255, 255, 0.90))
}

func (a *AppUI) buildWBEyedropperOverlay(c *myui.Context, dst myui.Rect, asset *decoder.Asset) {
	tr := a.tr()
	layer := myui.Box(c.Key("wb-picker-overlay")).
		Absolute().Fill().
		Label("WB Picker Overlay")

	ptrX, ptrY, overLayer := layer.PointerPosition()
	overImage := overLayer && ptrX >= dst.X && ptrX <= dst.X+dst.W && ptrY >= dst.Y && ptrY <= dst.Y+dst.H
	if overImage {
		layer.Cursor(myui.CursorNone)
		_, _, _, r8, g8, b8, ok := a.sampleSourceThumbAtStagePos(dst, asset, ptrX, ptrY)
		a.adjustUI.wbHoverValid = ok
		a.adjustUI.wbHoverR, a.adjustUI.wbHoverG, a.adjustUI.wbHoverB = r8, g8, b8
	} else {
		layer.Cursor(myui.CursorDefault)
		a.adjustUI.wbHoverValid = false
	}

	layer.HitTest(func(x, y float32, r myui.Rect) bool {
		return x >= r.X+dst.X && x <= r.X+dst.X+dst.W && y >= r.Y+dst.Y && y <= r.Y+dst.Y+dst.H
	})

	layer.HandleInput(func(ev myui.InputEvent) bool {
		switch ev.Kind {
		case myui.InputPointerMove:
			_, _, _, r8, g8, b8, ok := a.sampleSourceThumbAtStagePos(dst, asset, ev.X, ev.Y)
			a.adjustUI.wbHoverValid = ok
			a.adjustUI.wbHoverR, a.adjustUI.wbHoverG, a.adjustUI.wbHoverB = r8, g8, b8
			return true
		case myui.InputPointerDown:
			if ev.Button == 0 {
				rf, gf, bf, _, _, _, ok := a.sampleSourceThumbAtStagePos(dst, asset, ev.X, ev.Y)
				if ok {
					wSolve, tSolve := editor.SolveWhiteBalanceEyedropper(rf, gf, bf)
					a.recordEditSnapshot()
					a.Recipe.Warmth = wSolve
					a.Recipe.Tint = tSolve
					a.Recipe.ActivePreset = editor.FilmOriginal
					a.adjustUI.autoActive = false
					a.adjustUI.wbPickerActive = false
					a.adjustUI.wbHoverValid = false
					a.histCache.valid = false
					a.notify(c, fmt.Sprintf(tr.ToastWBPicked, int(math.Round(wSolve)), int(math.Round(tSolve))))
				}
				return true
			}
			if ev.Button == 2 {
				a.adjustUI.wbPickerActive = false
				a.adjustUI.wbHoverValid = false
				return true
			}
		}
		return false
	})

	layer.Draw(func(p *myui.Painter, r myui.Rect) {
		if overImage && a.adjustUI.wbHoverValid {
			hx := r.X + ptrX
			hy := r.Y + ptrY
			swCol := myui.RGB(a.adjustUI.wbHoverR, a.adjustUI.wbHoverG, a.adjustUI.wbHoverB)
			drawOpticalSamplerLoupe(p, hx, hy, swCol)
		}
	})
}

func (a *AppUI) buildSpotHealOverlay(c *myui.Context, dst myui.Rect, asset *decoder.Asset) {
	tr := a.tr()
	layer := myui.Box(c.Key("spot-heal-overlay")).
		Absolute().Fill().
		Label("Spot Heal Overlay")

	visCrop := a.stageDisplayCrop()
	visCrop.Clamp()
	base := float32(math.Min(float64(dst.W)/visCrop.Width(), float64(dst.H)/visCrop.Height()))
	radScr := max(float32(a.spotHealRadius())*base, 5.0)

	ptrX, ptrY, overLayer := layer.PointerPosition()
	overImage := overLayer && ptrX >= dst.X && ptrX <= dst.X+dst.W && ptrY >= dst.Y && ptrY <= dst.Y+dst.H
	if overImage {
		layer.Cursor(myui.CursorNone)
	} else {
		layer.Cursor(myui.CursorDefault)
	}

	layer.HitTest(func(x, y float32, r myui.Rect) bool {
		return x >= r.X+dst.X && x <= r.X+dst.X+dst.W && y >= r.Y+dst.Y && y <= r.Y+dst.Y+dst.H
	})

	layer.HandleInput(func(ev myui.InputEvent) bool {
		switch ev.Kind {
		case myui.InputPointerDown:
			if ev.Button == 0 {
				tx := clampF64(float64((ev.X-dst.X)/max(dst.W, 1)), 0, 1)
				ty := clampF64(float64((ev.Y-dst.Y)/max(dst.H, 1)), 0, 1)
				nx := visCrop.Left + tx*visCrop.Width()
				ny := visCrop.Top + ty*visCrop.Height()
				a.handleSpotHealCanvasClick(nx, ny)
				a.notify(c, tr.ToastSpotHealApplied)
				return true
			}
			if ev.Button == 2 {
				a.editExtra().spotHealActive = false
				return true
			}
		case myui.InputScroll:
			ev = a.normalizeScroll(ev)
			delta := dominantScroll(ev, -1)
			if delta != 0 {
				return a.handleSpotHealWheel(delta)
			}
		}
		return false
	})

	layer.Draw(func(p *myui.Painter, r myui.Rect) {
		cw, ch := visCrop.Width(), visCrop.Height()
		for _, dab := range a.Recipe.SpotHeals {
			sx := r.X + dst.X + float32((dab.X-visCrop.Left)/cw)*dst.W
			sy := r.Y + dst.Y + float32((dab.Y-visCrop.Top)/ch)*dst.H
			sr := max(float32(dab.Radius)*base, 4.0)
			ring := myui.Rect{X: sx - sr, Y: sy - sr, W: sr * 2, H: sr * 2}
			p.Stroke(ring, myui.RGBA(255, 255, 255, 0.38), sr, 1.0)
		}
		if overImage {
			hx, hy := r.X+ptrX, r.Y+ptrY
			p.Stroke(myui.Rect{X: hx - radScr - 1, Y: hy - radScr - 1, W: (radScr + 1) * 2, H: (radScr + 1) * 2}, myui.RGBA(0, 0, 0, 0.50), radScr+1, 1.1)
			p.Stroke(myui.Rect{X: hx - radScr, Y: hy - radScr, W: radScr * 2, H: radScr * 2}, ColorAccentCyan.Alpha(0.92), radScr, 1.4)
			p.Fill(myui.Rect{X: hx - 1.5, Y: hy - 1.5, W: 3, H: 3}, myui.RGBA(255, 255, 255, 0.85), 1.5)
		}
	})
}

func (a *AppUI) cropOverlayStageYBounds() (minY, maxY float32) {
	minY = topBarHeight
	dockH := editBottomBarHeight
	if a.effectiveLayoutStageW(a.State.StageW) < 640 {
		dockH = 84 // narrow 2-row crop console (36px tools + 48px dial)
	}
	maxY = max(a.State.StageH-dockH, minY+20)
	return minY, maxY
}

func (a *AppUI) buildCropRulerOverlay(c *myui.Context, dst myui.Rect) {
	layer := myui.Box(c.Key("crop-ruler-overlay")).
		Absolute().Fill().
		Label("Straighten Ruler Overlay")

	minStageY, maxStageY := a.cropOverlayStageYBounds()

	ptrX, ptrY, overLayer := layer.PointerPosition()
	overImage := overLayer && ptrY >= minStageY && ptrY <= maxStageY &&
		ptrX >= dst.X && ptrX <= dst.X+dst.W && ptrY >= dst.Y && ptrY <= dst.Y+dst.H
	if overImage || a.cropUI.rulerDragging {
		layer.Cursor(myui.CursorNone)
	} else {
		layer.Cursor(myui.CursorDefault)
	}

	layer.HitTest(func(x, y float32, r myui.Rect) bool {
		if a.cropUI.rulerDragging {
			return true
		}
		ly := y - r.Y
		if ly < minStageY || ly > maxStageY {
			return false
		}
		return x >= r.X+dst.X && x <= r.X+dst.X+dst.W && y >= r.Y+dst.Y && y <= r.Y+dst.Y+dst.H
	})

	layer.HandleInput(func(ev myui.InputEvent) bool {
		switch ev.Kind {
		case myui.InputPointerDown:
			if ev.Button == 0 {
				a.cropUI.rulerDragging = true
				a.cropUI.rulerX0, a.cropUI.rulerY0 = ev.X, ev.Y
				a.cropUI.rulerX1, a.cropUI.rulerY1 = ev.X, ev.Y
				return true
			}
			if ev.Button == 2 {
				a.cropUI.rulerActive = false
				a.cropUI.rulerDragging = false
				return true
			}
		case myui.InputPointerMove:
			if a.cropUI.rulerDragging {
				if ev.Button < 0 {
					a.cropUI.rulerDragging = false
					return false
				}
				a.cropUI.rulerX1, a.cropUI.rulerY1 = ev.X, ev.Y
				return true
			}
		case myui.InputPointerUp:
			if a.cropUI.rulerDragging {
				a.cropUI.rulerDragging = false
				dx := float64(a.cropUI.rulerX1 - a.cropUI.rulerX0)
				dy := float64(a.cropUI.rulerY1 - a.cropUI.rulerY0)
				if math.Hypot(dx, dy) >= 12.0 {
					delta := editor.AngleFromRulerLine(dx, dy)
					next := editor.SnapStraighten(a.Recipe.StraightenDeg + delta)
					a.recordEditSnapshot()
					a.Recipe.StraightenDeg = next
					a.dial.mode = DialModeStraighten
					a.cropUI.rulerActive = false
				}
				return true
			}
		}
		return false
	})

	layer.Draw(func(p *myui.Painter, r myui.Rect) {
		// Subtle 6x6 leveling reference grid across photo
		gx0, gy0 := r.X+dst.X, r.Y+dst.Y
		for i := 1; i < 6; i++ {
			f := float32(i) / 6.0
			p.Line(gx0+dst.W*f, gy0, gx0+dst.W*f, gy0+dst.H, 1, myui.RGBA(255, 255, 255, 0.14))
			p.Line(gx0, gy0+dst.H*f, gx0+dst.W, gy0+dst.H*f, 1, myui.RGBA(255, 255, 255, 0.14))
		}

		if a.cropUI.rulerDragging {
			x0, y0 := r.X+a.cropUI.rulerX0, r.Y+a.cropUI.rulerY0
			x1, y1 := r.X+a.cropUI.rulerX1, r.Y+a.cropUI.rulerY1
			drawCrispLine(p, x0, y0, x1, y1, 3.4, myui.RGBA(0, 0, 0, 0.42))
			drawCrispLine(p, x0, y0, x1, y1, 1.7, myui.RGBA(255, 255, 255, 0.96))
			for _, pt := range [][2]float32{{x0, y0}, {x1, y1}} {
				p.Fill(myui.Rect{X: pt[0] - 4.0, Y: pt[1] - 4.0, W: 8, H: 8}, myui.Hex("#141720"), 4)
				p.Stroke(myui.Rect{X: pt[0] - 4.0, Y: pt[1] - 4.0, W: 8, H: 8}, myui.RGBA(255, 255, 255, 0.96), 4, 1.6)
			}

			dx, dy := float64(x1-x0), float64(y1-y0)
			if math.Hypot(dx, dy) >= 8 {
				delta := editor.AngleFromRulerLine(dx, dy)
				angSp := myui.Span{Text: fmt.Sprintf("%+.1f°", delta), Size: 11, Weight: 600, Font: FontMono, Color: myui.Hex("#F3F3F3")}
				aw, ah := p.MeasureText(0, angSp)
				mx, my := (x0+x1)*0.5+10, (y0+y1)*0.5-ah-12
				ab := myui.Rect{X: mx, Y: my, W: aw + 14, H: ah + 7}
				p.Fill(ab, myui.RGBA(18, 20, 26, 0.84), ab.H*0.5)
				p.Stroke(ab, myui.RGBA(255, 255, 255, 0.14), ab.H*0.5, 1)
				p.RichText(mx+7, my+3.5, 0, angSp)
			}
		} else if overImage {
			drawPrecisionReticle(p, r.X+ptrX, r.Y+ptrY)
		}
	})
}

func cursorForCropHandle(part string) myui.Cursor {
	switch part {
	case "tl", "br":
		return myui.CursorResizeNWSE
	case "tr", "bl":
		return myui.CursorResizeNESW
	case "l", "r":
		return myui.CursorResizeEW
	case "t", "b":
		return myui.CursorResizeNS
	case "move":
		return myui.CursorMove
	case "rot":
		return myui.CursorGrab
	default:
		return myui.CursorDefault
	}
}

// buildCropInteractiveOverlay renders the crop mask, composition guide lines (including Golden Spiral),
// 8 visual handles, 9 cursor-aware resize/move zones, AND 4 outer-corner freehand rotation zones!
func (a *AppUI) buildCropInteractiveOverlay(c *myui.Context, dst myui.Rect, asset *decoder.Asset) {
	base := a.Recipe.EffectiveCropBase()
	draft := a.effectiveDraftCrop()
	cr := base.Relativize(draft)
	cx0 := dst.X + float32(cr.Left)*dst.W
	cy0 := dst.Y + float32(cr.Top)*dst.H
	cx1 := dst.X + float32(cr.Right)*dst.W
	cy1 := dst.Y + float32(cr.Bottom)*dst.H
	cw := max(cx1-cx0, 4)
	ch := max(cy1-cy0, 4)

	srcW, srcH := asset.SourceDimensions()
	ew, eh := a.State.Viewport.EffectiveSize(float32(srcW), float32(srcH))
	baseW := float64(ew) * base.Width()
	baseH := float64(eh) * base.Height()
	targetRatio := a.Recipe.EffectiveAspectRatio(baseW, baseH, float64(ew), float64(eh))

	cropLayer := myui.Box(c.Key("crop-overlay")).Absolute().Fill().PassThrough()

	applyCropDrag := func(winX, winY float32, mods myui.Modifiers) {
		dx := float64(winX-a.cropDrag.startX) / float64(max(dst.W, 1))
		dy := float64(winY-a.cropDrag.startY) / float64(max(dst.H, 1))
		next := a.cropDrag.startCrop
		switch a.cropDrag.handle {
		case "tl":
			next.Left += dx
			next.Top += dy
		case "tr":
			next.Right += dx
			next.Top += dy
		case "bl":
			next.Left += dx
			next.Bottom += dy
		case "br":
			next.Right += dx
			next.Bottom += dy
		case "l":
			next.Left += dx
		case "r":
			next.Right += dx
		case "t":
			next.Top += dy
		case "b":
			next.Bottom += dy
		case "move":
			w, h := next.Width(), next.Height()
			nl := clampF64(next.Left+dx, 0, 1-w)
			nt := clampF64(next.Top+dy, 0, 1-h)
			a.setDraftCrop(base.SubCrop(editor.CropRect{Left: nl, Top: nt, Right: nl + w, Bottom: nt + h}))
			return
		}

		effRatio := targetRatio
		// Holding Shift in Free aspect temporarily locks the starting crop's pixel aspect ratio
		if effRatio <= 0 && (mods&myui.Shift != 0) && dst.H > 0 {
			sw := a.cropDrag.startCrop.Width() * float64(dst.W)
			sh := a.cropDrag.startCrop.Height() * float64(dst.H)
			if sh > 1 {
				effRatio = sw / sh
			}
		}
		symmetric := mods&myui.Alt != 0
		constrained := editor.ConstrainCropResizeSymmetric(
			next, a.cropDrag.startCrop, a.cropDrag.handle,
			float64(dst.W), float64(dst.H), effRatio, symmetric,
		)
		a.setDraftCrop(base.SubCrop(constrained))
	}

	minStageY, maxStageY := a.cropOverlayStageYBounds()
	maxStageX := max(a.State.StageW, 120)

	mountZone := func(part string, x, y, w, h float32) {
		isActive := a.cropDrag.handle == part
		x0 := clamp32F(x, 0, maxStageX)
		y0 := clamp32F(y, minStageY, maxStageY)
		x1 := clamp32F(x+w, 0, maxStageX)
		y1 := clamp32F(y+h, minStageY, maxStageY)
		w, h = x1-x0, y1-y0
		if w <= 1 || h <= 1 {
			if !isActive {
				return
			}
			if x0 > maxStageX-2 {
				x0 = maxStageX - 2
			}
			if y0 > maxStageY-2 {
				y0 = maxStageY - 2
			}
			w = max(w, 2)
			h = max(h, 2)
		}
		cur := cursorForCropHandle(part)
		zone := myui.Box(c.Key(cropHitKey(part))).
			Absolute().Left(x0).Top(y0).Size(w, h).
			Cursor(cur)
		zone.HandleInput(func(ev myui.InputEvent) bool {
			switch ev.Kind {
			case myui.InputPointerDown:
				if ev.Button == 0 {
					a.cropDrag.handle = part
					a.cropDrag.startX = x0 + ev.X
					a.cropDrag.startY = y0 + ev.Y
					a.cropDrag.startCrop = base.Relativize(a.effectiveDraftCrop())
					return true
				}
			case myui.InputPointerMove:
				if a.cropDrag.handle == part {
					if ev.Button < 0 {
						a.cropDrag.handle = ""
						return false
					}
					applyCropDrag(x0+ev.X, y0+ev.Y, ev.Mods)
					return true
				}
			case myui.InputPointerUp:
				if a.cropDrag.handle == part {
					a.cropDrag.handle = ""
					return true
				}
			}
			return false
		})
	}

	// Capture One / Lightroom style outer-corner freehand rotation zones (strictly outside corner handles!)
	pivotX := dst.X + dst.W*0.5
	pivotY := dst.Y + dst.H*0.5
	mountOuterRotZone := func(key string, x, y, w, h float32) {
		activeKey := "rot-" + key
		isActive := a.cropDrag.handle == activeKey
		x0 := clamp32F(x, 0, maxStageX)
		y0 := clamp32F(y, minStageY, maxStageY)
		x1 := clamp32F(x+w, 0, maxStageX)
		y1 := clamp32F(y+h, minStageY, maxStageY)
		zw, zh := x1-x0, y1-y0
		if zw <= 2 || zh <= 2 {
			if !isActive {
				return
			}
			zw, zh = max(zw, 2), max(zh, 2)
		}
		cur := myui.CursorGrab
		if isActive {
			cur = myui.CursorGrabbing
		}
		zone := myui.Box(c.Key("crop-rot-"+key)).
			Absolute().Left(x0).Top(y0).Size(zw, zh).
			Cursor(cur).
			Tooltip(a.tr().StraightenDialTip)
		zone.HandleInput(func(ev myui.InputEvent) bool {
			switch ev.Kind {
			case myui.InputPointerDown:
				if ev.Button == 0 {
					a.recordEditSnapshot()
					a.cropDrag.handle = activeKey
					wx, wy := x0+ev.X, y0+ev.Y
					a.cropDrag.startAngle = a.Recipe.StraightenDeg
					a.cropDrag.startRad = math.Atan2(float64(wy-pivotY), float64(wx-pivotX))
					a.dial.mode = DialModeStraighten
					return true
				}
			case myui.InputPointerMove:
				if a.cropDrag.handle == activeKey {
					if ev.Button < 0 {
						a.cropDrag.handle = ""
						a.pruneNoopTopSnapshot()
						return false
					}
					wx, wy := x0+ev.X, y0+ev.Y
					curRad := math.Atan2(float64(wy-pivotY), float64(wx-pivotX))
					dDeg := (curRad - a.cropDrag.startRad) * 180.0 / math.Pi
					if dDeg > 180 {
						dDeg -= 360
					} else if dDeg < -180 {
						dDeg += 360
					}
					a.Recipe.StraightenDeg = editor.SnapStraighten(a.cropDrag.startAngle + dDeg)
					return true
				}
			case myui.InputPointerUp:
				if a.cropDrag.handle == activeKey {
					a.cropDrag.handle = ""
					a.pruneNoopTopSnapshot()
					return true
				}
			}
			return false
		})
	}

	cropLayer.Children(func() {
		const cornerSz = float32(28)
		const halfCorner = cornerSz * 0.5
		const edgeThick = float32(18)
		const halfEdge = edgeThick * 0.5
		const rotSz = float32(24)

		// 0. Four outer-corner freehand rotation zones (non-overlapping outside [cx0-halfCorner .. cx1+halfCorner])
		mountOuterRotZone("tl", cx0-halfCorner-rotSz, cy0-halfCorner-rotSz, rotSz, rotSz)
		mountOuterRotZone("tr", cx1+halfCorner, cy0-halfCorner-rotSz, rotSz, rotSz)
		mountOuterRotZone("bl", cx0-halfCorner-rotSz, cy1+halfCorner, rotSz, rotSz)
		mountOuterRotZone("br", cx1+halfCorner, cy1+halfCorner, rotSz, rotSz)

		// 1. Interior move zone
		if !cr.IsFull() && ((cw > 32 && ch > 32) || a.cropDrag.handle == "move") {
			mountZone("move", cx0+12, cy0+12, max(cw-24, 4), max(ch-24, 4))
		}
		// 2. Four edge resize bars
		if cw > cornerSz || a.cropDrag.handle == "t" {
			mountZone("t", cx0+halfCorner, cy0-halfEdge, max(cw-cornerSz, 4), edgeThick)
		}
		if cw > cornerSz || a.cropDrag.handle == "b" {
			mountZone("b", cx0+halfCorner, cy1-halfEdge, max(cw-cornerSz, 4), edgeThick)
		}
		if ch > cornerSz || a.cropDrag.handle == "l" {
			mountZone("l", cx0-halfEdge, cy0+halfCorner, edgeThick, max(ch-cornerSz, 4))
		}
		if ch > cornerSz || a.cropDrag.handle == "r" {
			mountZone("r", cx1-halfEdge, cy0+halfCorner, edgeThick, max(ch-cornerSz, 4))
		}
		// 3. Four corner L-bracket boxes (highest z-priority)
		mountZone("tl", cx0-halfCorner, cy0-halfCorner, cornerSz, cornerSz)
		mountZone("tr", cx1-halfCorner, cy0-halfCorner, cornerSz, cornerSz)
		mountZone("bl", cx0-halfCorner, cy1-halfCorner, cornerSz, cornerSz)
		mountZone("br", cx1-halfCorner, cy1-halfCorner, cornerSz, cornerSz)
	})

	cropLayer.Draw(func(p *myui.Painter, r myui.Rect) {
		p.Clip(r, 0, func() {
			x0, y0 := r.X+cx0, r.Y+cy0
			x1, y1 := r.X+cx1, r.Y+cy1
			dx0, dy0 := r.X+dst.X, r.Y+dst.Y
			dx1, dy1 := dx0+dst.W, dy0+dst.H

			// Dimmed outer crop mask
			if y0 > dy0 {
				p.Fill(myui.Rect{X: dx0, Y: dy0, W: dst.W, H: y0 - dy0}, ColorCropMask, 0)
			}
			if dy1 > y1 {
				p.Fill(myui.Rect{X: dx0, Y: y1, W: dst.W, H: dy1 - y1}, ColorCropMask, 0)
			}
			if x0 > dx0 {
				p.Fill(myui.Rect{X: dx0, Y: y0, W: x0 - dx0, H: y1 - y0}, ColorCropMask, 0)
			}
			if dx1 > x1 {
				p.Fill(myui.Rect{X: x1, Y: y0, W: dx1 - x1, H: y1 - y0}, ColorCropMask, 0)
			}

			// Crisp perimeter + selectable viewfinder composition guide lines
			p.Stroke(myui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, myui.RGBA(255, 255, 255, 0.45), 0, 1)
			activelyAdjusting := (a.cropDrag.handle != "" && a.cropDrag.handle != "split") || a.dial.dragging
			gridAlpha := float32(0.18)
			if activelyAdjusting {
				gridAlpha = 0.36
			}
			gridCol := myui.RGBA(255, 255, 255, gridAlpha)
			switch a.cropUI.gridMode {
			case 0: // Rule of thirds (plus fine horizon sub-grid when actively rotating/persp scrubbing!)
				p.Line(x0+cw/3, y0, x0+cw/3, y1, 1, gridCol)
				p.Line(x0+2*cw/3, y0, x0+2*cw/3, y1, 1, gridCol)
				p.Line(x0, y0+ch/3, x1, y0+ch/3, 1, gridCol)
				p.Line(x0, y0+2*ch/3, x1, y0+2*ch/3, 1, gridCol)
				if a.dial.dragging || strings.HasPrefix(a.cropDrag.handle, "rot-") {
					subCol := myui.RGBA(255, 255, 255, 0.12)
					for k := 1; k < 9; k++ {
						if k%3 == 0 {
							continue
						}
						fk := float32(k) / 9.0
						p.Line(x0+cw*fk, y0, x0+cw*fk, y1, 1, subCol)
						p.Line(x0, y0+ch*fk, x1, y0+ch*fk, 1, subCol)
					}
				}
			case 1: // Golden ratio (phi ~ 0.382 / 0.618)
				const phi1, phi2 = float32(0.381966), float32(0.618034)
				p.Line(x0+cw*phi1, y0, x0+cw*phi1, y1, 1, gridCol)
				p.Line(x0+cw*phi2, y0, x0+cw*phi2, y1, 1, gridCol)
				p.Line(x0, y0+ch*phi1, x1, y0+ch*phi1, 1, gridCol)
				p.Line(x0, y0+ch*phi2, x1, y0+ch*phi2, 1, gridCol)
			case 2: // Fibonacci Golden Spiral (4-orientation Shift+O support)
				drawGoldenSpiralOverlay(p, x0, y0, cw, ch, a.cropUI.spiralFlip, gridCol)
			case 3: // Diagonals (corner-to-corner X + subtle dark shadow for readability over bright highlights)
				diagShadow := myui.RGBA(0, 0, 0, gridAlpha*0.65)
				diagCol := myui.RGBA(255, 255, 255, min(gridAlpha+0.08, 0.52))
				drawCrispLine(p, x0, y0, x1, y1, 2.2, diagShadow)
				drawCrispLine(p, x0, y1, x1, y0, 2.2, diagShadow)
				drawCrispLine(p, x0, y0, x1, y1, 1.15, diagCol)
				drawCrispLine(p, x0, y1, x1, y0, 1.15, diagCol)
			case 4: // Center crosshair + reticle
				mx, my := (x0+x1)*0.5, (y0+y1)*0.5
				p.Line(mx, y0, mx, y1, 1, gridCol)
				p.Line(x0, my, x1, my, 1, gridCol)
				p.Stroke(myui.Rect{X: mx - 6, Y: my - 6, W: 12, H: 12}, gridCol, 6, 1)
			}

			// 4 Corner L-brackets + 4 Edge Midpoint Handles
			arm := min(float32(20), min(cw/3, ch/3))
			bw := float32(3.0)
			tl := (&myui.Path{}).MoveTo(x0, y0+arm).LineTo(x0, y0).LineTo(x0+arm, y0).Cap(myui.SquareCap).Join(myui.MiterJoin)
			trp := (&myui.Path{}).MoveTo(x1-arm, y0).LineTo(x1, y0).LineTo(x1, y0+arm).Cap(myui.SquareCap).Join(myui.MiterJoin)
			bl := (&myui.Path{}).MoveTo(x0, y1-arm).LineTo(x0, y1).LineTo(x0+arm, y1).Cap(myui.SquareCap).Join(myui.MiterJoin)
			br := (&myui.Path{}).MoveTo(x1-arm, y1).LineTo(x1, y1).LineTo(x1, y1-arm).Cap(myui.SquareCap).Join(myui.MiterJoin)
			p.StrokePath(tl, bw, ColorCropBorder)
			p.StrokePath(trp, bw, ColorCropBorder)
			p.StrokePath(bl, bw, ColorCropBorder)
			p.StrokePath(br, bw, ColorCropBorder)

			if cw > 76 {
				mx := (x0 + x1) * 0.5
				p.Fill(myui.Rect{X: mx - 11, Y: y0 - 2, W: 22, H: 4}, ColorCropBorder, 2)
				p.Fill(myui.Rect{X: mx - 11, Y: y1 - 2, W: 22, H: 4}, ColorCropBorder, 2)
			}
			if ch > 76 {
				my := (y0 + y1) * 0.5
				p.Fill(myui.Rect{X: x0 - 2, Y: my - 11, W: 4, H: 22}, ColorCropBorder, 2)
				p.Fill(myui.Rect{X: x1 - 2, Y: my - 11, W: 4, H: 22}, ColorCropBorder, 2)
			}

			// Compact resolution pill badge inside top-left of crop box when actively cropped
			if (!cr.IsFull() || !base.IsFull()) && cw > 110 && ch > 44 {
				outW := max(int(math.Round(float64(ew)*draft.Width())), 1)
				outH := max(int(math.Round(float64(eh)*draft.Height())), 1)
				txt := fmt.Sprintf("%d × %d", outW, outH)
				sp := myui.Span{Text: txt, Size: 10.5, Weight: 600, Color: myui.Hex("#F3F3F3"), Font: FontMono}
				tw, th := p.MeasureText(0, sp)
				br := myui.Rect{X: x0 + 8, Y: y0 + 8, W: tw + 14, H: th + 6}
				p.Fill(br, myui.RGBA(18, 18, 20, 0.80), br.H/2)
				p.Stroke(br, myui.RGBA(255, 255, 255, 0.14), br.H/2, 1)
				p.RichText(br.X+7, br.Y+3, 0, sp)
			}
		})
	})
}

// drawGoldenSpiralOverlay renders a C¹ tangent-continuous 8-stage Fibonacci Golden Spiral
// and its golden subdivision rectangles across any crop frame, supporting 4 quadrant orientations.
func drawGoldenSpiralOverlay(p *myui.Painter, x0, y0, cw, ch float32, flip uint8, col myui.Color) {
	if cw < 8 || ch < 8 {
		return
	}
	mapPt := func(u, v float64) (float32, float32) {
		switch flip % 4 {
		case 1:
			u = 1.0 - u
		case 2:
			u, v = 1.0-u, 1.0-v
		case 3:
			v = 1.0 - v
		}
		return x0 + float32(u)*cw, y0 + float32(v)*ch
	}

	const phi = 0.61803398875
	u0, v0, uw, vh := 0.0, 0.0, 1.0, 1.0
	subCol := myui.Color{R: col.R, G: col.G, B: col.B, A: uint8(float32(col.A) * 0.52)}

	var spiral myui.Path
	started := false

	addQuarterArc := func(cx, cy, rx, ry, aStart, aEnd float64) {
		const segs = 14
		for s := 0; s <= segs; s++ {
			t := float64(s) / float64(segs)
			ang := aStart + (aEnd-aStart)*t
			px, py := mapPt(cx+rx*math.Cos(ang), cy+ry*math.Sin(ang))
			if !started {
				spiral.MoveTo(px, py)
				started = true
			} else {
				spiral.LineTo(px, py)
			}
		}
	}

	for step := 0; step < 8; step++ {
		switch step % 4 {
		case 0:
			wCut := uw * phi
			sx0, sy0 := mapPt(u0+wCut, v0)
			sx1, sy1 := mapPt(u0+wCut, v0+vh)
			p.Line(sx0, sy0, sx1, sy1, 1, subCol)
			addQuarterArc(u0+wCut, v0+vh, wCut, vh, math.Pi, 1.5*math.Pi)
			u0 += wCut
			uw -= wCut
		case 1:
			hCut := vh * phi
			sx0, sy0 := mapPt(u0, v0+hCut)
			sx1, sy1 := mapPt(u0+uw, v0+hCut)
			p.Line(sx0, sy0, sx1, sy1, 1, subCol)
			addQuarterArc(u0, v0+hCut, uw, hCut, 1.5*math.Pi, 2.0*math.Pi)
			v0 += hCut
			vh -= hCut
		case 2:
			wCut := uw * phi
			rem := uw - wCut
			sx0, sy0 := mapPt(u0+rem, v0)
			sx1, sy1 := mapPt(u0+rem, v0+vh)
			p.Line(sx0, sy0, sx1, sy1, 1, subCol)
			addQuarterArc(u0+rem, v0, wCut, vh, 0, 0.5*math.Pi)
			uw = rem
		case 3:
			hCut := vh * phi
			rem := vh - hCut
			sx0, sy0 := mapPt(u0, v0+rem)
			sx1, sy1 := mapPt(u0+uw, v0+rem)
			p.Line(sx0, sy0, sx1, sy1, 1, subCol)
			addQuarterArc(u0+uw, v0+rem, uw, hCut, 0.5*math.Pi, math.Pi)
			vh = rem
		}
	}

	spiral.Cap(myui.RoundCap).Join(myui.RoundJoin)
	p.StrokePath(&spiral, 1.35, col)
}

func (a *AppUI) buildSplitCompareOverlay(c *myui.Context, dst myui.Rect) {
	splitX := dst.X + dst.W*float32(a.Recipe.SplitPos)
	overlay := myui.Box(c.Key("split-overlay")).Absolute().Fill().Cursor(myui.CursorResizeEW)
	overlay.HitTest(func(x, y float32, r myui.Rect) bool {
		if a.cropDrag.handle == "split" {
			return true
		}
		inPhoto := x >= r.X+dst.X && x <= r.X+dst.X+dst.W && y >= r.Y+dst.Y && y <= r.Y+dst.Y+dst.H
		if !inPhoto {
			return false
		}
		if a.State.AnnotateOpen {
			return math.Abs(float64(x-(r.X+splitX))) <= 22
		}
		return true
	})
	overlay.HandleInput(func(ev myui.InputEvent) bool {
		switch ev.Kind {
		case myui.InputPointerDown:
			if ev.Button == 0 {
				a.cropDrag.handle = "split"
				ratio := float64((ev.X - dst.X) / max(dst.W, 1))
				a.Recipe.SplitPos = clampF64(ratio, 0.05, 0.95)
				return true
			}
		case myui.InputPointerMove:
			if a.cropDrag.handle == "split" {
				if ev.Button < 0 {
					a.cropDrag.handle = ""
					return false
				}
				ratio := float64((ev.X - dst.X) / max(dst.W, 1))
				a.Recipe.SplitPos = clampF64(ratio, 0.05, 0.95)
				return true
			}
		case myui.InputPointerUp:
			if a.cropDrag.handle == "split" {
				a.cropDrag.handle = ""
				return true
			}
		}
		return false
	})
	overlay.Draw(func(p *myui.Painter, r myui.Rect) {
		x := r.X + splitX
		p.Line(x, r.Y+dst.Y, x, r.Y+dst.Y+dst.H, 1.5, myui.RGBA(255, 255, 255, 0.88))
		hy := r.Y + dst.Y + dst.H/2
		p.Fill(myui.Rect{X: x - 14, Y: hy - 14, W: 28, H: 28}, myui.RGBA(22, 22, 24, 0.92), 14)
		p.Stroke(myui.Rect{X: x - 14, Y: hy - 14, W: 28, H: 28}, myui.RGBA(255, 255, 255, 0.22), 14, 1.0)
		hudLightFg := myui.Hex("#F3F3F3")
		hudAccentFg := ensureAccentContrast(ColorAccentCyan, true).Mix(myui.RGB(255, 255, 255), 0.28)
		leftChev := (&myui.Path{}).MoveTo(x-2.5, hy-3.5).LineTo(x-6.5, hy).LineTo(x-2.5, hy+3.5).Cap(myui.RoundCap).Join(myui.RoundJoin)
		rightChev := (&myui.Path{}).MoveTo(x+2.5, hy-3.5).LineTo(x+6.5, hy).LineTo(x+2.5, hy+3.5).Cap(myui.RoundCap).Join(myui.RoundJoin)
		p.StrokePath(leftChev, 1.4, hudLightFg)
		p.StrokePath(rightChev, 1.4, hudLightFg)

		drawBadge := func(bx, by float32, text string, accent bool) {
			fg := hudLightFg
			if accent {
				fg = hudAccentFg
			}
			sp := myui.Span{Text: text, Font: FontUI, Size: 10.5, Weight: 600, Color: fg}
			tw, th := p.MeasureText(0, sp)
			rect := myui.Rect{X: bx, Y: by, W: tw + 12, H: th + 7}
			p.Fill(rect, myui.RGBA(22, 22, 24, 0.84), RadiusSubControl)
			p.Stroke(rect, myui.RGBA(255, 255, 255, 0.14), RadiusSubControl, 1)
			p.RichText(bx+6, by+3.5, 0, sp)
		}
		tr := a.tr()
		if splitX-dst.X > 76 {
			drawBadge(r.X+dst.X+10, r.Y+dst.Y+10, tr.OriginalBadge, false)
		}
		if (dst.X+dst.W)-splitX > 76 {
			sp := myui.Span{Text: tr.EditedBadgeShort, Font: FontUI, Size: 10.5, Weight: 600, Color: hudAccentFg}
			tw, _ := p.MeasureText(0, sp)
			drawBadge(r.X+dst.X+dst.W-tw-22, r.Y+dst.Y+10, tr.EditedBadgeShort, true)
		}
	})
}

func dist2D(x0, y0, x1, y1 float32) float32 {
	return float32(math.Hypot(float64(x0-x1), float64(y0-y1)))
}

func (a *AppUI) openDataFile(label, extension string, picked func([]string)) {
	if host, ok := a.State.Host.(interface {
		OpenDataFileDialog(string, string, func([]string))
	}); ok {
		host.OpenDataFileDialog(label, extension, picked)
		return
	}
	a.State.Host.OpenFileDialog(picked)
}
