package ui

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/i18n"
	"aicsiy/internal/platform"
	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/plugins/glass"
	myui "github.com/egoist/mygo/ui"
)

const (
	DrawerExpandedWidth   = float32(300)
	drawerCardRightInset  = topBarEdgeInset // 12 DIP — aligns flush with win-ctrl-pill right edge
	drawerCardBottomInset = float32(12)
	drawerCardRadius      = float32(16)
)

func drawerCardLeftInset(expandedDrawerW float32) float32 {
	if expandedDrawerW < 268 {
		return 4
	}
	return 6
}

func responsiveDrawerWidth(winW float32) float32 {
	if winW >= 1040 {
		return DrawerExpandedWidth
	}
	return clamp32F(winW*0.32, 236, DrawerExpandedWidth)
}

func drawerSidePadding(drawerW float32) float32 {
	if drawerW < 236 {
		return 10
	}
	if drawerW < 268 {
		return 12
	}
	return 14
}

type imageSession struct {
	recipe      editor.Recipe
	rotation90  int
	annotations editor.AnnotationStack
}

type thumbAlphaEntry struct {
	img      *image.NRGBA
	hasAlpha bool
}

type editSnapshot struct {
	recipe      editor.Recipe
	rotation90  int
	cropActive  bool
	annotations editor.AnnotationStack
}

// AppUI renders the entire aicsiy native GPU interface and dispatches keyboard/pointer interactions.
type AppUI struct {
	State      *app.State
	theme      *myui.Theme
	chrome     ChromeState
	stage      StageState
	metaStore  *cache.MetaStore
	thumbStore *cache.ThumbStore
	minimap    MinimapState
	touchpad   TouchpadState

	// Non-destructive Quick Edit state, full Undo/Redo history & per-image session memory
	Recipe             editor.Recipe
	editRotation90     int // Persistent 90° edit rotation (only modified inside Quick Edit / Annotate; Inspect rotation is view-only)
	Annotations        editor.AnnotationStack
	annotateUI         AnnotateUIState
	grader             *editor.GPUGrader
	dial               DialState
	cropDrag           CropDragState
	activeEditPath     string
	renamedActivePath  string
	sessionEdits       map[string]*imageSession
	editUndo           []editSnapshot
	editRedo           []editSnapshot
	activeSliderDrag   string
	historyPopoverOpen bool
	wasCropActive      bool
	cropUI             CropUIState
	adjustUI           AdjustUIState
	lastCurvePlotW     float32
	copiedRecipe       editor.Recipe
	hasCopiedRecipe    bool

	// Cached graded histogram to avoid recomputing CPU pixel histograms on non-grading frames
	histCache struct {
		path   string
		thumb  *image.NRGBA
		recipe editor.Recipe
		valid  bool
		hist   cache.Histogram
	}

	// Command Palette (Ctrl+K), Right-Click Context Menu, Fine-Zoom Popover, Histogram Channel & Save Sheet state
	paletteQuery        string
	paletteSelected     int
	recordingShortcut   app.ShortcutID
	shortcutFilter      string
	ctxMenuOpen         bool
	zoom                ZoomUIState
	histChannel         uint8 // 0=All(RGB+Luma), 1=Luma, 2=R, 3=G, 4=B
	savePrompt          savePromptMode
	pendingSwitchAction func()
	pendingOpenPaths    []string
	openChoiceRemember  bool

	// Daily-driver modals, Gallery Grid, Slideshow & Output Resize UI state
	renameOpen         bool
	renameTargetPath   string
	renameDraft        string
	renameExt          string
	renameErr          string
	renameInputHandle  myui.Handle
	confirmDeleteOpen  bool
	confirmPermDelete  bool
	confirmDeletePath  string
	deletingPaths      sync.Map
	scrubberDragging   bool
	galleryQuery       string
	gallerySelected    int
	galleryPage        int
	galleryScrollNeed  bool
	paletteScrollNeed  bool
	slideshowLastTick  time.Time
	saveStripEXIF      bool
	saveInFlight       sync.Map
	saveWG             sync.WaitGroup
	resizeWDraft       string
	resizeHDraft       string
	resizeWFocused     bool
	resizeHFocused     bool
	resizeLastW        int
	resizeLastH        int
	resizeLockAspect   bool
	animEditNotedPath  string

	CompareHoldActive bool
	origPillPressed   bool

	// Per-frame backdrop & focus state plus reusable shader uniforms for floating Liquid Glass capsules
	hasOSMaterial    bool
	pureCanvasOpaque bool
	winActive        bool
	pillVals         *uiShaderValues
	viewFrames      uint32
	gpuWarmState    atomic.Uint32 // 0=cold, 1=compiling AST async, 2=ready for 1x1 GPU warmup, 3=warmed
	fileAssocCached bool
	fileAssocValid  bool
	fileAssocBusy   atomic.Bool
	thumbAlphaCache map[string]thumbAlphaEntry

	// Pending toast messages sent from async export/clipboard workers to display on main UI thread
	toastMu       sync.Mutex
	pendingToasts []myui.Toast

	// Manual-only update check state in Settings -> About (never triggered automatically)
	updateMu       sync.Mutex
	updateChecking bool
	updateChecked  bool
	updateInfo     platform.UpdateInfo
	updateErr      string
	copiedToastID string
	copiedToastAt time.Time

	// Extension hooks
	buildQuickEditDrawer func(c *myui.Context, drawerW float32)
	buildQuickEditDock   func(c *myui.Context, stageW, stageH, imgW, imgH float32, insets app.SafeInsets)
	drawImageHook        func(p *myui.Painter, stageRect, dst myui.Rect, asset *decoder.Asset)
	buildStageOverlay    func(c *myui.Context, stageW, stageH float32, dst myui.Rect, asset *decoder.Asset)
	buildAnnotatePanel   func(c *myui.Context)
	buildAnnotateStage   func(c *myui.Context, dst myui.Rect, asset *decoder.Asset)
	buildPaletteHook     func(c *myui.Context)
	buildSettingsHook    func(c *myui.Context)
	onCopyShortcut       func(c *myui.Context)
	onSaveShortcut       func(c *myui.Context)
	onUndoShortcut       func(c *myui.Context)
	onRedoShortcut       func(c *myui.Context)
	hasAnnotationsFn     func() bool
	clearAnnotationsFn   func()
}

// PrecompileStartupShaders kicks off concurrent Kage->HLSL + DXBC disk-cache/D3DCompile
// precompilation for the two lightweight Frame-1 shaders (Liquid Glass pill & viewer presentation)
// on background goroutines so Win32/D3D11 window creation overlaps warmup with zero Frame-1 stall.
func PrecompileStartupShaders() {
	go ensureStagePillShader()
	go editor.PrecompilePresentShader()
}

// NewAppUI creates a new root UI controller bound to state.
func NewAppUI(state *app.State) *AppUI {
	a := &AppUI{
		State:           state,
		theme:           DarkroomTheme(),
		Recipe:          editor.NewRecipe(),
		grader:          editor.NewGPUGrader(),
		sessionEdits:    make(map[string]*imageSession),
		thumbAlphaCache: make(map[string]thumbAlphaEntry),
	}
	a.annotateUI.Tool = editor.AnnotateArrow
	a.annotateUI.SelectedIdx = -1
	a.annotateUI.BrushSize = 12
	a.annotateUI.EraserSize = 26
	a.annotateUI.TextStyle = editor.TextStylePlain
	a.annotateUI.TextScale = 0.036
	a.annotateUI.TextBold = true
	a.annotateUI.Opacity = 1.0
	a.annotateUI.CustomColor = color.NRGBA{R: 0x38, G: 0xBD, B: 0xF8, A: 255}
	a.annotateUI.CustomH = 199
	a.annotateUI.CustomS = 0.77
	a.annotateUI.CustomV = 0.97
	a.annotateUI.HexDraft = "#38BDF8"
	a.adjustUI.curveDragKnot = -1
	a.resizeLockAspect = true
	notify := func() {
		if state.Host != nil {
			state.Host.Update(func() {})
		}
	}
	a.metaStore = cache.NewMetaStore(notify)
	a.thumbStore = cache.NewThumbStore(320, notify)
	a.thumbStore.SkipBackground = platform.IsCloudPlaceholder

	a.drawImageHook = func(p *myui.Painter, _ myui.Rect, dst myui.Rect, asset *decoder.Asset) {
		rec := a.Recipe
		if a.State.Mode != app.ModeQuickEdit {
			rec.SplitCompare = false
		}
		// Render display flip from Viewport so Inspect flip stays ephemeral preview-only while Quick Edit stays synced with Recipe.
		rec.FlipH = a.State.Viewport.FlipH
		rec.FlipV = a.State.Viewport.FlipV
		crop := rec.EffectiveCropBase()
		if a.isCropAppliedOnStage() {
			crop = rec.Crop
		}
		dpi := float64(max(p.Scale(), 1))
		logicalMipShrink := computeLogicalMipShrink(asset.Width, asset.Height, dst, dpi, crop, a.State.Viewport.Rotation90)
		displayMipShrink := computeDisplayMipShrink(asset, dst, dpi, crop, a.State.Viewport.Rotation90)
		a.grader.FloatMode = 0
		a.grader.HDRInput = false
		a.grader.CICPPrimaries = 0
		a.grader.CICPTransfer = 0
		a.grader.GainMap = nil
		a.grader.SDRFallbackBmp = asset.Bitmap
		a.grader.SoftwarePreviewSrc = asset.Preview
		fpCanvas, hdrDisplay := false, false
		if asset.IsHDR() && p.Accelerated() {
			if fc, ok := any(p).(interface{ FloatCanvas() (bool, bool) }); ok {
				prevActiveICC := radiance.HasActiveDisplayICC()
				fpCanvas, hdrDisplay = fc.FloatCanvas()
				if fpCanvas {
					// Once FP16 scRGB swap chain is active, DWM manages display gamut — target scRGB for SDR ICC.
					// Only invalidate cached SDR neighbors (never re-decoding the active HDR asset itself!).
					radiance.SetFloatSwapChainActive(true)
					if prevActiveICC && !radiance.HasActiveDisplayICC() && a.State.Host != nil {
						a.State.Host.Update(func() {
							a.State.Cache.InvalidateSDR()
							if _, curAst, _ := a.State.CurrentAsset(); curAst != nil && !curAst.IsHDR() {
								a.State.ReloadCurrentFile()
							}
						})
					}
				}
			}
		}
		sel := selectGraderInput(asset, rec, p.Accelerated(), fpCanvas, hdrDisplay, a.CompareHoldActive, logicalMipShrink, displayMipShrink)
		a.grader.FloatMode = sel.floatMode
		a.grader.HDRInput = sel.hdrInput
		a.grader.CICPPrimaries = sel.cicpPrimaries
		a.grader.CICPTransfer = sel.cicpTransfer
		a.grader.GainMap = sel.gainMap
		bmp := sel.bmp
		a.grader.DrawBitmap(
			p,
			dst,
			bmp,
			asset.Width,
			asset.Height,
			rec,
			a.State.Viewport.Rotation90,
			a.State.Viewport.Pixelated,
			a.CompareHoldActive,
			a.isCropAppliedOnStage(),
		)
	}
	a.buildQuickEditDock = a.buildQuickEditDockView
	a.buildQuickEditDrawer = a.buildQuickEditDrawerView
	a.buildStageOverlay = a.buildQuickEditStageOverlay
	a.buildAnnotatePanel = a.buildAnnotatePanelView
	a.buildAnnotateStage = a.buildAnnotateStageView
	a.buildPaletteHook = a.buildCommandPalette
	a.buildSettingsHook = a.buildSettingsCenter

	a.Annotations.OnSnapshot = a.recordEditSnapshot
	a.hasAnnotationsFn = func() bool { return len(a.Annotations.Items) > 0 }
	a.clearAnnotationsFn = func() { a.Annotations.Clear() }

	a.onCopyShortcut = a.copyEditedToClipboard
	a.onSaveShortcut = func(c *myui.Context) {
		if a.isEditingMode() || a.hasUnsavedEdits() {
			a.openSaveChoiceModal(c)
			return
		}
		a.saveAsCopyDirect(c)
	}
	a.onUndoShortcut = func(c *myui.Context) {
		a.performUndo(c)
	}
	a.onRedoShortcut = func(c *myui.Context) {
		a.performRedo(c)
	}

	state.RequestExternalOpen = a.guardUnsavedBeforeSwitch
	state.OnOpenTargets = a.requestOpenTargets
	state.OnEnterQuickEdit = func() {
		go editor.PrecompileShaders()
		a.Recipe.SplitCompare = false
		// Sync display rotation & flip strictly to editable state so temporary Inspect preview transforms never leak into Quick Edit.
		state.Viewport.Rotation90 = a.editRotation90
		state.Viewport.FlipH = a.Recipe.FlipH
		state.Viewport.FlipV = a.Recipe.FlipV
		a.stage.lastRotation90 = a.editRotation90
		if _, ast, _ := state.CurrentAsset(); ast != nil && ast.AnimDecoder != nil {
			if p := ast.EnsurePlayer(); p != nil && p.Playing() {
				p.Pause()
			}
			if a.animEditNotedPath != ast.Path {
				a.animEditNotedPath = ast.Path
				a.pushToast(a.tr().ToastAnimStaticNote)
			}
		}
	}
	state.OnExitQuickEdit = func() {
		if a.grader != nil {
			a.grader.ShowClip = false
		}
		state.Viewport.Rotation90 = a.editRotation90
		state.Viewport.FlipH = a.Recipe.FlipH
		state.Viewport.FlipV = a.Recipe.FlipV
		a.stage.lastRotation90 = a.editRotation90
	}
	state.OnNavBoundary = func(wrapped bool, toStart bool) {
		if state.SlideshowActive {
			return
		}
		tr := a.tr()
		switch {
		case wrapped && toStart:
			a.pushToast(tr.ToastWrapToFirst)
		case wrapped && !toStart:
			a.pushToast(tr.ToastWrapToLast)
		case !wrapped && toStart:
			a.pushToast(tr.ToastAtFirstImage)
		default:
			a.pushToast(tr.ToastAtLastImage)
		}
	}
	state.OnFileReloaded = func(path string) {
		a.metaStore.Invalidate(path)
		a.thumbStore.Invalidate(path)
		a.invalidateThumbAlpha(path)
		if a.stage.ambientPath == path {
			a.stage.ambientPath = ""
			a.stage.ambientBmp = nil
			a.stage.prevAmbientBmp = nil
			a.stage.ambientFadeStart = time.Time{}
		}
		a.histCache.valid = false
		a.annotateUI.clearMosaicCache()
	}
	state.OnFileRenamed = func(oldPath, newPath string) {
		if key, sess, ok := a.findSessionEdit(oldPath); ok {
			if key != newPath {
				a.sessionEdits[newPath] = sess
				delete(a.sessionEdits, key)
			}
		}
		if a.activeEditPath != "" && strings.EqualFold(a.activeEditPath, oldPath) {
			if state.Mode == app.ModeQuickEdit && state.CropActive && a.hasPendingCrop() {
				next := a.effectiveDraftCrop()
				a.Recipe.Crop = next
				a.Recipe.CropBase = next
			}
			if a.Recipe.IsModified() || a.editRotation90 != 0 || a.hasAnnotations() {
				a.sessionEdits[newPath] = &imageSession{
					recipe:      a.Recipe,
					rotation90:  a.editRotation90,
					annotations: a.Annotations.Clone(),
				}
			} else {
				a.deleteSessionEdit(newPath)
			}
			a.activeEditPath = newPath
			a.renamedActivePath = newPath
		}
		if a.stage.ambientPath == oldPath {
			a.stage.ambientPath = newPath
		}
		a.metaStore.Invalidate(oldPath)
		a.thumbStore.Invalidate(oldPath)
		a.invalidateThumbAlpha(oldPath)
		a.histCache.valid = false
		a.annotateUI.clearMosaicCache()
	}

	prevHook := state.OnImageChanged
	state.OnImageChanged = func(path string) {
		a.scrubberDragging = false
		if a.renamedActivePath != "" && strings.EqualFold(a.renamedActivePath, path) {
			a.renamedActivePath = ""
			a.activeEditPath = path
			// State.RenameCurrent invokes OnFileRenamed before onActiveChanged (which resets Viewport);
			// preserve live edits, full Undo/Redo history, and persistent orientation seamlessly!
			state.Viewport.Rotation90 = a.editRotation90
			state.Viewport.FlipH = a.Recipe.FlipH
			state.Viewport.FlipV = a.Recipe.FlipV
			a.stage.lastRotation90 = a.editRotation90
			a.histCache.valid = false
			a.annotateUI.clearMosaicCache()
			a.syncCropDraftFromRecipe()
			a.wasCropActive = state.Mode == app.ModeQuickEdit && state.CropActive
			if prevHook != nil {
				prevHook(path)
			}
			return
		}
		a.renamedActivePath = ""
		if a.activeEditPath != "" && !strings.EqualFold(a.activeEditPath, path) {
			if state.Mode == app.ModeQuickEdit && state.CropActive && a.hasPendingCrop() {
				next := a.effectiveDraftCrop()
				a.Recipe.Crop = next
				a.Recipe.CropBase = next
			}
			if a.Recipe.IsModified() || a.editRotation90 != 0 || a.hasAnnotations() {
				a.sessionEdits[a.activeEditPath] = &imageSession{
					recipe:      a.Recipe,
					rotation90:  a.editRotation90,
					annotations: a.Annotations.Clone(),
				}
			} else {
				a.deleteSessionEdit(a.activeEditPath)
			}
		}
		a.pruneStaleSessionEdits()
		a.activeEditPath = path
		a.clearEditHistory()
		a.zoom.closeAll()
		a.historyPopoverOpen = false
		a.cropUI.resetDrafts()
		a.resizeWDraft = ""
		a.resizeHDraft = ""
		a.cropUI.rulerActive = false
		a.cropUI.rulerDragging = false
		a.adjustUI.autoActive = false
		a.adjustUI.resetTransient()
		a.dial.mode = DialModeStraighten
		a.annotateUI.SelectedIdx = -1
		a.annotateUI.EditingText = false
		a.annotateUI.FontPickerOpen = false
		a.annotateUI.FontSearchQuery = ""
		a.annotateUI.resetActiveGestures()
		a.annotateUI.clearMosaicCache()
		a.histCache.valid = false
		if a.grader != nil && (path == "" || state.Mode != app.ModeQuickEdit) {
			a.grader.ShowClip = false
		}
		if path == "" {
			a.Recipe.Reset()
			a.editRotation90 = 0
			state.Viewport.FlipH = false
			state.Viewport.FlipV = false
			a.stage.lastRotation90 = 0
			a.Annotations.ResetHard()
			a.sessionEdits = make(map[string]*imageSession)
			a.thumbStore.Clear()
			clear(a.thumbAlphaCache)
		} else if _, saved, ok := a.findSessionEdit(path); ok {
			a.Recipe = saved.recipe
			a.editRotation90 = saved.rotation90
			state.Viewport.Rotation90 = saved.rotation90
			state.Viewport.FlipH = saved.recipe.FlipH
			state.Viewport.FlipV = saved.recipe.FlipV
			a.stage.lastRotation90 = saved.rotation90
			a.Annotations.ResetHard()
			a.Annotations.Items = saved.annotations.Clone().Items
			if a.Recipe.SplitCompare && (state.Mode != app.ModeQuickEdit || state.CropActive) {
				a.Recipe.SplitCompare = false
			}
		} else {
			a.Recipe.Reset()
			a.editRotation90 = 0
			state.Viewport.FlipH = false
			state.Viewport.FlipV = false
			a.stage.lastRotation90 = 0
			a.Annotations.ResetHard()
		}
		a.syncCropDraftFromRecipe()
		a.wasCropActive = state.Mode == app.ModeQuickEdit && state.CropActive
		if prevHook != nil {
			prevHook(path)
		}
	}
	return a
}

// dismissTransientPopovers closes non-modal popovers/menus before opening a modal overlay.
func (a *AppUI) dismissTransientPopovers() {
	a.zoom.closeAll()
	a.historyPopoverOpen = false
	a.ctxMenuOpen = false
	a.annotateUI.FontPickerOpen = false
	a.annotateUI.FontSearchQuery = ""
}

// setSettingsOpen opens or closes Settings while enforcing mutual exclusion with other overlays.
func (a *AppUI) setSettingsOpen(open bool) {
	st := a.State
	st.SettingsOpen = open
	if open {
		st.PaletteOpen = false
		st.GalleryOpen = false
		a.dismissTransientPopovers()
	} else {
		a.recordingShortcut = ""
	}
}

// setPaletteOpen opens or closes the Command Palette while enforcing mutual exclusion with other overlays.
func (a *AppUI) setPaletteOpen(open bool) {
	st := a.State
	st.PaletteOpen = open
	if open {
		st.SettingsOpen = false
		st.GalleryOpen = false
		a.dismissTransientPopovers()
	} else {
		a.paletteQuery = ""
		a.paletteSelected = 0
	}
}

// isCropAppliedOnStage reports whether the active viewport & GPU shader should frame ONLY the
// cropped sub-region (true in Inspect mode, and in Quick Edit whenever CropActive is toggled off).
func (a *AppUI) isCropAppliedOnStage() bool {
	return !(a.State.Mode == app.ModeQuickEdit && a.State.CropActive)
}

func (a *AppUI) stageDisplayCrop() editor.CropRect {
	if a.isCropAppliedOnStage() {
		c := a.Recipe.Crop
		c.Clamp()
		return c
	}
	return a.Recipe.EffectiveCropBase()
}

func (a *AppUI) effectiveDraftCrop() editor.CropRect {
	if !a.cropUI.draftValid || !a.cropUI.draftCrop.IsValid() {
		c := a.Recipe.Crop
		c.Clamp()
		return c
	}
	c := a.cropUI.draftCrop
	c.Clamp()
	return c
}

func (a *AppUI) setDraftCrop(c editor.CropRect) {
	c.Clamp()
	a.cropUI.draftCrop = c
	a.cropUI.draftValid = true
}

func (a *AppUI) hasPendingCrop() bool {
	return !a.effectiveDraftCrop().EqualApprox(a.Recipe.Crop)
}

func (a *AppUI) syncCropDraftFromRecipe() {
	a.Recipe.Crop.Clamp()
	a.Recipe.CropBase = a.Recipe.Crop
	a.Recipe.Aspect = editor.AspectFree
	a.Recipe.CustomAspect = 0
	a.cropUI.draftCrop = a.Recipe.Crop
	a.cropUI.draftValid = true
	a.cropUI.resetDrafts()
}

// applyCrop commits the pending draft crop box as the active Recipe.Crop and locks CropBase
// to that frame for multi-pass cropping while remaining inside the Crop tab.
func (a *AppUI) applyCrop() bool {
	if !a.hasPendingCrop() {
		return false
	}
	a.commitPendingText()
	a.recordEditSnapshot()
	next := a.effectiveDraftCrop()
	a.Recipe.Crop = next
	a.Recipe.CropBase = next
	a.Recipe.Aspect = editor.AspectFree
	a.Recipe.CustomAspect = 0
	a.cropUI.draftCrop = next
	a.cropUI.draftValid = true
	a.cropUI.resetDrafts()
	a.resizeWDraft = ""
	a.resizeHDraft = ""
	a.State.Viewport.Fit()
	return true
}

func (a *AppUI) rotateCW() {
	a.State.Viewport.RotateCW()
	if !a.isEditingMode() {
		// In Inspect mode, rotation is strictly an ephemeral preview transform (never marks dirty or mutates Recipe).
		return
	}
	a.editRotation90 = a.State.Viewport.Rotation90
	a.stage.lastRotation90 = a.editRotation90
	a.Recipe.RotateCW90()
	// Keep Viewport flip strictly synced to Recipe (idempotent once both Viewport & Recipe apply the D4 swap).
	a.State.Viewport.FlipH = a.Recipe.FlipH
	a.State.Viewport.FlipV = a.Recipe.FlipV
	a.Annotations.RotateCW()
	a.annotateUI.clearMosaicCache()
	if a.cropUI.draftValid {
		a.cropUI.draftCrop = a.cropUI.draftCrop.RotateCW()
	}
	a.resizeWDraft = ""
	a.resizeHDraft = ""
}

func (a *AppUI) rotateCCW() {
	a.State.Viewport.RotateCCW()
	if !a.isEditingMode() {
		// In Inspect mode, rotation is strictly an ephemeral preview transform (never marks dirty or mutates Recipe).
		return
	}
	a.editRotation90 = a.State.Viewport.Rotation90
	a.stage.lastRotation90 = a.editRotation90
	a.Recipe.RotateCCW90()
	a.State.Viewport.FlipH = a.Recipe.FlipH
	a.State.Viewport.FlipV = a.Recipe.FlipV
	a.Annotations.RotateCCW()
	a.annotateUI.clearMosaicCache()
	if a.cropUI.draftValid {
		a.cropUI.draftCrop = a.cropUI.draftCrop.RotateCCW()
	}
	a.resizeWDraft = ""
	a.resizeHDraft = ""
}

func (a *AppUI) toggleFlipH() {
	a.State.Viewport.ToggleFlipH()
	if !a.isEditingMode() {
		// In Inspect mode, flip is strictly an ephemeral preview transform (never marks dirty or mutates Recipe).
		return
	}
	a.Recipe.ToggleFlipH()
	a.State.Viewport.FlipH = a.Recipe.FlipH
	a.State.Viewport.FlipV = a.Recipe.FlipV
	a.Annotations.FlipHoriz()
	a.annotateUI.clearMosaicCache()
	if a.cropUI.draftValid {
		a.cropUI.draftCrop = a.cropUI.draftCrop.FlipHoriz()
	}
}

func (a *AppUI) toggleFlipV() {
	a.State.Viewport.ToggleFlipV()
	if !a.isEditingMode() {
		// In Inspect mode, flip is strictly an ephemeral preview transform (never marks dirty or mutates Recipe).
		return
	}
	a.Recipe.ToggleFlipV()
	a.State.Viewport.FlipH = a.Recipe.FlipH
	a.State.Viewport.FlipV = a.Recipe.FlipV
	a.Annotations.FlipVert()
	a.annotateUI.clearMosaicCache()
	if a.cropUI.draftValid {
		a.cropUI.draftCrop = a.cropUI.draftCrop.FlipVert()
	}
}

// inverseTransformAnnotations maps annotations from a rotated+flipped display coordinate space
// (T = Flip o Rot) cleanly back into the unrotated/unflipped image space (T^-1 = Rot^-1 o Flip^-1).
func (a *AppUI) inverseTransformAnnotations(rot90 int, flipH, flipV bool) {
	if len(a.Annotations.Items) == 0 {
		return
	}
	if flipH {
		a.Annotations.FlipHoriz()
	}
	if flipV {
		a.Annotations.FlipVert()
	}
	switch ((rot90 % 360) + 360) % 360 {
	case 90:
		a.Annotations.RotateCCW()
	case 180:
		a.Annotations.RotateCCW()
		a.Annotations.RotateCCW()
	case 270:
		a.Annotations.RotateCW()
	}
}

// displayedBaseSize returns the pre-rotation (w, h) to feed into Viewport so that when
// Viewport.EffectiveSize applies Rotation90, the resulting oriented dimensions match the active crop.
func (a *AppUI) displayedBaseSize(rawW, rawH float32) (float32, float32) {
	sc := a.stageDisplayCrop()
	if rawW <= 0 || rawH <= 0 || sc.IsFull() {
		return rawW, rawH
	}
	ew, eh := a.State.Viewport.EffectiveSize(rawW, rawH)
	cw := ew * float32(sc.Width())
	ch := eh * float32(sc.Height())
	rot := ((a.State.Viewport.Rotation90 % 360) + 360) % 360
	if rot == 90 || rot == 270 {
		return ch, cw
	}
	return cw, ch
}

func (a *AppUI) tr() *i18n.Strings {
	return a.State.Strings()
}

func (a *AppUI) bgLabel(bg app.BgStyle) string {
	tr := a.tr()
	switch bg {
	case app.BgAmbient:
		return tr.BgAmbient
	case app.BgDarkroom:
		return tr.BgDarkroom
	default:
		return tr.BgMica
	}
}

func (a *AppUI) hasAnnotations() bool {
	return a.hasAnnotationsFn != nil && a.hasAnnotationsFn()
}

func (a *AppUI) clearEditHistory() {
	a.editUndo = nil
	a.editRedo = nil
	a.activeSliderDrag = ""
	a.historyPopoverOpen = false
}

func (a *AppUI) recordEditSnapshot() {
	snap := a.currentEditSnapshot()
	if n := len(a.editUndo); n > 0 {
		if a.snapshotsEqual(a.editUndo[n-1], snap) {
			return
		}
	}
	a.editUndo = append(a.editUndo, snap)
	if len(a.editUndo) > 64 {
		a.editUndo = a.editUndo[1:]
	}
	a.editRedo = nil
}

func (a *AppUI) canUndo() bool {
	if a.State.Mode == app.ModeQuickEdit && a.State.CropActive &&
		(a.hasPendingCrop() || !a.Recipe.EffectiveCropBase().EqualApprox(a.Recipe.Crop)) {
		return true
	}
	return len(a.editUndo) > 0 || a.Annotations.CanUndo()
}

func (a *AppUI) canRedo() bool {
	return len(a.editRedo) > 0 || a.Annotations.CanRedo()
}

func (a *AppUI) performUndo(c *myui.Context) bool {
	a.commitPendingText()
	if a.State.Mode == app.ModeQuickEdit && a.State.CropActive &&
		(a.hasPendingCrop() || !a.Recipe.EffectiveCropBase().EqualApprox(a.Recipe.Crop)) {
		a.syncCropDraftFromRecipe()
		a.State.Viewport.Fit()
		if c != nil {
			c.Toast(a.tr().Undo)
		}
		return true
	}
	if a.State.Mode == app.ModeAnnotate && a.Annotations.Undo() {
		a.annotateUI.SelectedIdx = -1
		if c != nil {
			c.Toast(a.tr().ToastUndoAnn)
		}
		return true
	}
	if len(a.editUndo) > 0 {
		cur := a.currentEditSnapshot()
		a.editRedo = append(a.editRedo, cur)
		last := a.editUndo[len(a.editUndo)-1]
		a.editUndo = a.editUndo[:len(a.editUndo)-1]
		a.applyEditSnapshot(last, true)
		if c != nil {
			if !editor.AnnotationsEqual(cur.annotations.Items, a.Annotations.Items) {
				c.Toast(a.tr().ToastUndoAnn)
			} else {
				c.Toast(a.tr().Undo)
			}
		}
		return true
	}
	if a.Annotations.Undo() {
		a.annotateUI.SelectedIdx = -1
		if c != nil {
			c.Toast(a.tr().ToastUndoAnn)
		}
		return true
	}
	return false
}

func (a *AppUI) performRedo(c *myui.Context) bool {
	a.commitPendingText()
	if a.State.Mode == app.ModeAnnotate && a.Annotations.Redo() {
		a.annotateUI.SelectedIdx = -1
		if c != nil {
			c.Toast(a.tr().ToastRedoAnn)
		}
		return true
	}
	if len(a.editRedo) > 0 {
		cur := a.currentEditSnapshot()
		a.editUndo = append(a.editUndo, cur)
		next := a.editRedo[len(a.editRedo)-1]
		a.editRedo = a.editRedo[:len(a.editRedo)-1]
		a.applyEditSnapshot(next, true)
		if c != nil {
			if !editor.AnnotationsEqual(cur.annotations.Items, a.Annotations.Items) {
				c.Toast(a.tr().ToastRedoAnn)
			} else {
				c.Toast(a.tr().Redo)
			}
		}
		return true
	}
	if a.Annotations.Redo() {
		a.annotateUI.SelectedIdx = -1
		if c != nil {
			c.Toast(a.tr().ToastRedoAnn)
		}
		return true
	}
	return false
}

// View is the root MyGo native GPU view builder invoked every frame.
func (a *AppUI) View(c *myui.Context) {
	c.SetTheme(a.theme)

	// Enable OS IME strictly when a text field (Command Palette, Rename, Gallery Search, or Text Annotation) takes focus;
	// keep IME disabled otherwise so single-key viewer shortcuts work seamlessly under Chinese IMEs!
	c.Root().InputMethod(c.FocusTakesText() || a.annotateUI.EditingText || a.renameOpen)

	st := a.State
	st.ApplyPendingHydration()
	a.tickSlideshow(c)
	a.stage.lastRotation90 = st.Viewport.Rotation90
	if a.activeEditPath == "" && st.Playlist.Current() != "" {
		a.activeEditPath = st.Playlist.Current()
	}

	st.Cache.DrainEvicted()
	if st.Mode == app.ModeQuickEdit && a.Recipe.SplitCompare && st.CropActive {
		st.CropActive = false
	}
	if st.Mode == app.ModeAnnotate {
		st.EditTab = app.EditTabAnnotate
	} else if st.Mode == app.ModeQuickEdit {
		if st.CropActive {
			st.EditTab = app.EditTabCrop
		} else {
			st.EditTab = app.EditTabAdjust
		}
	}
	inCropTab := st.Mode == app.ModeQuickEdit && st.CropActive
	if inCropTab != a.wasCropActive {
		if a.wasCropActive && !inCropTab && a.hasPendingCrop() {
			a.applyCrop()
		} else {
			a.syncCropDraftFromRecipe()
		}
		a.wasCropActive = inCropTab
	}
	if st.PureCanvas || !st.HasImage() {
		a.zoom.closeAll()
	} else if st.Mode == app.ModeInspect {
		a.zoom.quickEditOpen = false
		a.zoom.annotateOpen = false
	} else {
		a.zoom.inspectOpen = false
	}
	if st.Mode != app.ModeQuickEdit && a.grader != nil {
		a.grader.ShowClip = false
	}
	blockingModal := st.SettingsOpen || st.PaletteOpen || st.GalleryOpen ||
		a.renameOpen || a.confirmDeleteOpen || a.savePrompt != savePromptNone || len(a.pendingOpenPaths) > 0
	if !a.isEditingMode() || st.PureCanvas || !st.HasImage() || blockingModal {
		a.origPillPressed = false
		a.historyPopoverOpen = false
	}
	a.CompareHoldActive = a.isEditingMode() && !blockingModal && (a.isHoldOriginalKeyDown(c) || a.origPillPressed)

	a.toastMu.Lock()
	queuedToasts := a.pendingToasts
	a.pendingToasts = nil
	a.toastMu.Unlock()
	for _, qt := range queuedToasts {
		c.AddToast(qt)
	}

	winW, winH := c.Size()

	// Platform-Adaptive System Mica vs Opaque Reference Backdrops:
	// When BgMica is selected AND the OS provides window vibrancy (Windows 11 DWM / macOS Vibrancy),
	// keep Root translucent with a subtle neutral veil (and fade smoothly to cinema obsidian in Pure Canvas).
	hasOSMaterial := st.BgStyle == app.BgMica && c.Vibrancy()
	winActive := c.WindowActive()
	a.hasOSMaterial = hasOSMaterial
	a.winActive = winActive

	_, rootAsset, _ := st.CurrentAsset()
	root := myui.Box(c.Key("aicsiy-root")).Fill()

	pureTarget := float32(0.0)
	if st.PureCanvas && st.HasImage() {
		pureTarget = 1.0
	}
	pureBlackT := root.AnimateTo("pure-black-fade", pureTarget, myui.Animation{Duration: 180 * time.Millisecond, Ease: myui.EaseOut})

	editTarget := float32(0.0)
	if st.BgStyle == app.BgAmbient && st.Mode == app.ModeQuickEdit && st.HasImage() && !st.PureCanvas {
		editTarget = 1.0
	}
	editNeutralT := root.AnimateTo("edit-neutral-fade", editTarget, myui.Animation{Duration: 200 * time.Millisecond, Ease: myui.EaseOut})

	a.pureCanvasOpaque = pureBlackT >= 0.999

	if hasOSMaterial {
		if a.pureCanvasOpaque {
			c.Root().Background(ColorPureCanvasBg)
		} else {
			c.Root().Background(myui.RGBA(14, 14, 16, a.activeRootVeil()))
		}
	} else {
		switch st.BgStyle {
		case app.BgAmbient:
			c.Root().Background(ColorAmbientBaseBg)
			root.Background(ColorAmbientBaseBg)
		default:
			c.Root().Background(ColorDarkroomBg)
			root.Background(ColorDarkroomBg)
		}
	}

	a.viewFrames++
	if a.viewFrames == 1 && a.gpuWarmState.CompareAndSwap(0, 1) {
		go func() {
			// Wait for the lightweight Frame-1 shaders (started before window creation) to finish.
			// If Frame 1 rendered with the bilinear fallback while present.kage was compiling,
			// immediately request one sharp repaint so the opened photo never stays blurry!
			ensureStagePillShader()
			editor.PrecompilePresentShader()
			if a.grader.ConsumeBilinearFallback() && st.Host != nil {
				st.Host.Update(func() {})
			}
			// Defer secondary UI shaders (dial & alphaGrid) until startup decode & +1 prefetch settle.
			// The heavy Quick Edit grading uber-shader compiles on demand when entering Quick Edit or HDR.
			time.Sleep(350 * time.Millisecond)
			ensureDialShader()
			ensureAlphaGridShader()
			a.gpuWarmState.Store(2)
		}()
	}
	// Paint full-window Ambient Glow / Studio Matte across the ENTIRE root (including underneath
	// the right sidebar!) so BgAmbient color wash flows seamlessly behind the blurred neutral drawer,
	// while attenuating cleanly for Quick Edit color accuracy & Pure Canvas cinema obsidian.
	root.Draw(func(p *myui.Painter, r myui.Rect) {
		if st.Viewport.SyncDeviceScale(max(p.Scale(), 1.0)) {
			p.After(0)
		}
		if !hasOSMaterial && !a.pureCanvasOpaque {
			a.drawStageBackdropForm(p, r, rootAsset)
		}
		if editNeutralT > 0.001 {
			p.Fill(r, myui.RGBA(24, 24, 26, 0.68*editNeutralT), 0)
		}
		if pureBlackT > 0.001 {
			p.Fill(r, myui.RGBA(10, 10, 12, pureBlackT), 0)
		}
		if a.gpuWarmState.CompareAndSwap(2, 3) {
			a.grader.WarmupGPU(p)
			_, _ = p.MeasureText(0, myui.Span{
				Text:     "+0.0°",
				Size:     11.5,
				Weight:   600,
				Font:     FontMono,
				Features: "tnum",
				Lang:     "en",
			})
		}
	})

	expandedDrawerW := responsiveDrawerWidth(winW)
	restingDrawerW := float32(0)
	if st.SidebarOpen && !st.PureCanvas {
		restingDrawerW = expandedDrawerW
	}
	drawerW := root.AnimateTo("drawer-width", restingDrawerW, myui.Animation{Duration: 200 * time.Millisecond, Ease: myui.EaseOut})
	stageW := max(winW-drawerW, 240)

	var (
		imgW, imgH float32
		insets     app.SafeInsets
		topHovered bool
		roaming    bool
	)

	root.Children(func() {
		myui.Row(c.Key("main-split")).Fill().AlignItems(myui.Stretch).Children(func() {
			imgW, imgH, insets, topHovered, roaming = a.buildStage(c, stageW, winH)

			if drawerW > 1 {
				drawerSlot := myui.Row(c.Key("right-drawer")).
					Width(drawerW).FillHeight().Shrink(0)
				if drawerW < expandedDrawerW-0.5 {
					drawerSlot.Clip()
				}

				leftInset := drawerCardLeftInset(expandedDrawerW)
				cardW := max(expandedDrawerW-drawerCardRightInset-leftInset, 180)
				cardInnerW := max(cardW-2, 180)
				frosted := st.Settings.GlassPreset == app.GlassFrosted
				var innerTint myui.Color

				borderCol := myui.RGBA(255, 255, 255, 0.095)
				switch {
				case st.Settings.IncreaseContrast:
					borderCol = myui.RGBA(255, 255, 255, 0.26)
				case st.Settings.ReduceTransparency:
					borderCol = myui.RGBA(255, 255, 255, 0.14)
				}
				shadowAlpha := float32(0.30)
				if hasOSMaterial {
					shadowAlpha = 0.22
				}

				drawerSlot.Children(func() {
					// Fixed outer width avoids expensive text/slider reflow squishing while drawerW animates!
					myui.Column(c).Width(expandedDrawerW).FillHeight().MinHeight(0).Shrink(0).Children(func() {
						// Unified transparent top drag band aligned with topBar & win-ctrl-pill (centerline Y=30)
						drag := myui.Box(c.Key("drawer-top-drag")).Height(topStripHeight).FillWidth().Shrink(0).DragWindow()
						if drag.Hovered() {
							topHovered = true
						}
						if st.Mode == app.ModeInspect {
							titleLead := leftInset + 1 + drawerSidePadding(cardInnerW)
							drag.Padding(topBarTop, topControlsReserve, topStripHeight-topBarTop-topBarHeight, titleLead).Children(func() {
								myui.Row(c).FillWidth().Height(topBarHeight).AlignItems(myui.Center).Children(func() {
									myui.Text(c, a.tr().InspectorTitle).FontSize(12.5).FontWeight(600).TextColor(ColorTextSecondary).NoWrap()
								})
							})
						}

						// Apple HIG floating inset rounded sidebar card: canvas breathes naturally around all edges.
						myui.Box(c.Key("right-drawer-inset")).
							Grow(1).Shrink(1).MinHeight(0).FillWidth().
							Padding(0, drawerCardRightInset, drawerCardBottomInset, leftInset).
							Children(func() {
								card := myui.Column(c.Key("right-drawer-card")).
									Fill().MinHeight(0).
									Radius(drawerCardRadius).Clip().
									Border(1, borderCol).
									Shadow(0, 8, 24, 0, myui.RGBA(0, 0, 0, shadowAlpha))
								switch {
								case st.Settings.ReduceTransparency:
									card.Background(myui.Hex("#202023"))
								case hasOSMaterial:
									drawerAlpha := float32(0.62)
									if frosted {
										drawerAlpha = 0.72
									}
									card.Background(myui.RGBA(26, 26, 29, drawerAlpha))
								case st.BgStyle == app.BgAmbient:
									blurR := float32(20)
									alpha := float32(0.62)
									if frosted {
										blurR = 28
										alpha = 0.72
									}
									card.Material(glass.Blur{Radius: blurR})
									innerTint = myui.RGBA(22, 22, 24, alpha)
								default:
									// Studio Matte ("暗房柔灰"): elevated neutral darkroom floating surface
									if frosted {
										card.Material(glass.Blur{Radius: 16})
										innerTint = myui.RGBA(32, 32, 35, 0.86)
									} else {
										card.Background(myui.RGBA(33, 33, 36, 0.92))
									}
								}
								card.Children(func() {
									innerCol := myui.Column(c).Fill().MinHeight(0)
									if innerTint.A > 0 {
										innerCol.Background(innerTint)
									}
									if st.Mode != app.ModeInspect {
										innerCol.Padding(8, 0, 0, 0)
									}
									innerCol.Children(func() {
										a.buildDrawer(c, cardInnerW)
									})
								})
							})
					})
				})
			}
		})

		// Always-visible Liquid Glass window controls [ - | □ | × ] (auto-hide strictly in Pure Canvas)
		winCtrlHot := false
		if st.PureCanvas {
			if px, py, ok := root.PointerPosition(); ok && px >= winW-148 && py <= 56 {
				winCtrlHot = true
			}
		}
		a.buildWindowControls(c, topHovered || winCtrlHot, roaming)

		// Independent Settings Center overlay (Ctrl+, or Gear icon)
		if st.SettingsOpen && a.buildSettingsHook != nil {
			a.buildSettingsHook(c)
		} else {
			a.fileAssocValid = false
			a.recordingShortcut = ""
		}

		// Command Palette overlay (Ctrl+K)
		if st.PaletteOpen && a.buildPaletteHook != nil {
			a.buildPaletteHook(c)
		}

		// Thumbnail Gallery Grid overlay (G)
		if st.GalleryOpen {
			a.buildGalleryOverlay(c)
		}

		// Rename File modal (F2) & Optional Delete Confirmation modal
		if a.renameOpen {
			a.buildRenameModal(c)
		}
		if a.confirmDeleteOpen {
			a.buildConfirmDeleteModal(c)
		}

		// Save / Save As / Don't Save confirmation sheet (on Done, Switch, Close, or Sidebar Save)
		if a.savePrompt != savePromptNone {
			a.buildSaveConfirmModal(c)
		}

		// Open Image Target choice sheet (New Window vs Replace Current when an image is already loaded)
		if len(a.pendingOpenPaths) > 0 {
			a.buildOpenChoiceModal(c)
		}

		// Upper-right Liquid Glass HUD Toast cleanly tucked below the top action bar (Top(58), Right(rightPad))
		// Interactive: hover pauses auto-dismiss, clicking message copies text/error report, clicking × dismisses.
		myui.ToastViewportBase(c, func(viewport myui.Element, toasts []myui.Toast) {
			rightPad := restingDrawerW + topBarStageGap
			topPad := topStripHeight
			if a.zoom.quickEditOpen || a.zoom.annotateOpen {
				topPad = 198
			}
			tr := a.tr()
			viewport.Padding(topPad, rightPad, 0, 16).Gap(6).
				Justify(myui.Start).AlignItems(myui.End).
				PassThrough()
			for _, t := range toasts {
				t := t
				isErr := a.isErrorToast(t)
				fullText := t.Title
				if t.Description != "" {
					fullText += "\n" + t.Description
				}
				justCopied := a.copiedToastID == t.ID && c.Now().Sub(a.copiedToastAt) < 1500*time.Millisecond
				if justCopied {
					if rem := 1550*time.Millisecond - c.Now().Sub(a.copiedToastAt); rem > 0 {
						c.After(rem)
					}
				}

				tp := myui.ToastBase(c, t)
				tp.Root.Row().
					MinHeight(34).MaxWidth(min(388, max(stageW-32, 200))).Padding(6, 7, 6, 12).Gap(6).
					AlignItems(myui.Center)
				a.styleStagePill(tp.Root, 17, roaming, tp.Root.Hovered(), false)
				tp.Root.Children(func() {
					copyRow := myui.Row(c.Key("toast-copy-" + t.ID)).
						Grow(1).Shrink(1).MinWidth(0).Gap(8).
						AlignItems(myui.Center).
						Cursor(myui.CursorPointer).
						Tooltip(tr.ToastClickCopyTip).
						Label(fullText)
					copyHov := copyRow.Hovered()
					copyRow.Children(func() {
						if justCopied {
							myui.Icon(c, IconCheck).Size(12, 12).TextColor(ColorAccentBright).Shrink(0)
						} else {
							dotCol := ColorAccentCyan
							if isErr {
								dotCol = myui.Hex("#F87171")
							}
							myui.Box(c).Size(6.5, 6.5).Radius(3.25).Background(dotCol).Shrink(0)
						}
						myui.Text(c, fullText).Grow(1).Shrink(1).MinWidth(0).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary)
						if justCopied {
							myui.Text(c, tr.ToastCopiedBadge).FontSize(10.5).FontWeight(600).TextColor(ColorAccentBright).NoWrap().Shrink(0)
						} else if copyHov || isErr {
							icoCol := ColorTextMuted
							if copyHov {
								icoCol = ColorTextPrimary
							}
							myui.Icon(c, IconCopy).Size(11.5, 11.5).TextColor(icoCol).Shrink(0)
						}
					})
					if copyRow.Clicked() {
						c.WriteClipboard(fullText)
						a.copiedToastID = t.ID
						a.copiedToastAt = c.Now()
						c.After(1550 * time.Millisecond)
					}

					closeBtn := tp.CloseButton().
						Size(22, 22).Radius(11).Center().Shrink(0).
						Cursor(myui.CursorPointer).
						Tooltip(tr.ToastDismissTip).
						Label(tr.ToastDismissTip + ": " + t.Title)
					closeCol := ColorTextMuted
					if closeBtn.Hovered() {
						closeBtn.Background(ColorPillHover)
						closeCol = ColorTextPrimary
					}
					closeBtn.Children(func() {
						myui.Icon(c, IconWinClose).Size(10, 10).TextColor(closeCol)
					})
				})
			}
		})
	})

	a.handleShortcuts(c, stageW, winH, imgW, imgH, insets)
}

func (a *AppUI) handleShortcuts(c *myui.Context, stageW, stageH, imgW, imgH float32, insets app.SafeInsets) {
	st := a.State
	if a.recordingShortcut != "" {
		return
	}

	// Global / System shortcuts (matchShortcut guards plain single keys & text-editing chords inside text inputs).
	// When a blocking modal is open, only allow toggling that modal, Fullscreen, or Escape below.
	modalOpen := a.renameOpen || a.confirmDeleteOpen || a.savePrompt != savePromptNone ||
		len(a.pendingOpenPaths) > 0 || st.SettingsOpen || st.PaletteOpen || st.GalleryOpen || a.ctxMenuOpen
	if (!modalOpen || st.SettingsOpen) && a.matchShortcut(c, app.ShortcutSettings, false) {
		a.setSettingsOpen(!st.SettingsOpen)
		return
	}
	if a.matchShortcut(c, app.ShortcutFullscreen, false) {
		if st.Host != nil {
			st.Host.ToggleFullScreen()
		}
		return
	}
	if (!modalOpen || st.PaletteOpen) && a.matchShortcut(c, app.ShortcutCommandPalette, false) {
		a.setPaletteOpen(!st.PaletteOpen)
		return
	}
	if !modalOpen {
		if a.matchShortcut(c, app.ShortcutOpenNewWin, false) {
			a.openFilePickerInNewWindow(c)
			return
		}
		if a.matchShortcut(c, app.ShortcutOpenImage, false) {
			a.openFilePicker()
			return
		}
		if a.matchShortcut(c, app.ShortcutNewWindow, false) {
			a.openNewWindow(c)
			return
		}
		if a.isEditingMode() && a.matchShortcut(c, app.ShortcutPasteRecipe, false) {
			a.pasteColorRecipe(c)
			return
		}
		if a.matchShortcut(c, app.ShortcutPasteImage, false) {
			a.pasteFromClipboard(c)
			return
		}
		if a.matchShortcut(c, app.ShortcutCloseWindow, false) {
			if st.Host != nil {
				a.guardUnsavedBeforeSwitch(func() { st.Host.Close() })
			}
			return
		}
		if a.isEditingMode() && a.matchShortcut(c, app.ShortcutCopyRecipe, false) {
			a.copyColorRecipe(c)
			return
		}
		if a.matchShortcut(c, app.ShortcutCopyFile, false) {
			a.copyCurrentFileToClipboard(c)
			return
		}
		if a.matchShortcut(c, app.ShortcutPrint, false) {
			a.printCurrentImage(c)
			return
		}
		if a.matchShortcut(c, app.ShortcutCopyImage, false) {
			if a.onCopyShortcut != nil {
				a.onCopyShortcut(c)
			}
			return
		}
		if a.isEditingMode() && a.matchShortcut(c, app.ShortcutSaveOverwrite, false) {
			a.saveOverwriteCurrent(c)
			return
		}
		if a.matchShortcut(c, app.ShortcutSave, false) {
			if a.onSaveShortcut != nil {
				a.onSaveShortcut(c)
			}
			return
		}
		if a.isEditingMode() && a.matchShortcut(c, app.ShortcutUndo, false) {
			if a.onUndoShortcut != nil {
				a.onUndoShortcut(c)
			}
			return
		}
		if a.isEditingMode() && a.matchShortcut(c, app.ShortcutRedo, false) {
			if a.onRedoShortcut != nil {
				a.onRedoShortcut(c)
			}
			return
		}
	}

	// Escape cleanly unwinds one level up (always dismissing topmost modals/popovers before slideshow/mode)
	if c.Shortcut(0, myui.KeyEscape) && !c.ShortcutRepeated() {
		switch {
		case a.renameOpen:
			a.renameOpen = false
			a.renameTargetPath = ""
			a.renameErr = ""
		case a.confirmDeleteOpen:
			a.confirmDeleteOpen = false
			a.confirmPermDelete = false
			a.confirmDeletePath = ""
		case len(a.pendingOpenPaths) > 0:
			a.pendingOpenPaths = nil
			a.openChoiceRemember = false
		case a.savePrompt != savePromptNone:
			a.clearSavePrompt()
		case a.zoom.closeAll():
			// Closed Fine-Zoom Popover cleanly without unwinding editing mode
		case a.historyPopoverOpen:
			a.historyPopoverOpen = false
		case a.ctxMenuOpen:
			a.ctxMenuOpen = false
		case a.annotateUI.FontPickerOpen:
			a.annotateUI.FontPickerOpen = false
			a.annotateUI.FontSearchQuery = ""
		case a.annotateUI.EditingText:
			a.annotateUI.EditingText = false
			a.annotateUI.TextDraft = ""
		case st.SettingsOpen:
			st.SettingsOpen = false
		case st.PaletteOpen:
			st.PaletteOpen = false
		case st.GalleryOpen:
			st.GalleryOpen = false
		case st.SlideshowActive:
			st.SlideshowActive = false
			st.SlideshowPaused = false
		case st.PureCanvas:
			st.PureCanvas = false
		case st.Host != nil && st.Host.IsFullScreen():
			st.Host.ToggleFullScreen()
		case a.adjustUI.wbPickerActive:
			a.adjustUI.wbPickerActive = false
			a.adjustUI.wbHoverValid = false
		case a.cropUI.rulerActive:
			a.cropUI.rulerActive = false
			a.cropUI.rulerDragging = false
		case st.Mode == app.ModeAnnotate && a.annotateUI.hasActiveGesture():
			a.annotateUI.resetActiveGestures()
		case st.Mode == app.ModeAnnotate && a.annotateUI.SelectedIdx >= 0:
			a.annotateUI.SelectedIdx = -1
		case st.Mode == app.ModeAnnotate:
			a.commitPendingText()
			st.ExitAnnotate()
		case st.Mode == app.ModeQuickEdit && st.CropActive:
			if a.hasPendingCrop() || !a.Recipe.EffectiveCropBase().EqualApprox(a.Recipe.Crop) {
				a.syncCropDraftFromRecipe()
				st.Viewport.Fit()
			} else {
				st.SetEditTab(app.EditTabAdjust)
			}
		case st.Mode == app.ModeQuickEdit:
			a.requestFinishEditing()
		}
		return
	}

	// Never hijack stage/workspace shortcuts while typing inside a text field or browsing modal screens
	if c.FocusTakesText() || a.annotateUI.EditingText || a.renameOpen || a.confirmDeleteOpen || st.GalleryOpen || st.PaletteOpen || st.SettingsOpen || a.ctxMenuOpen || a.savePrompt != savePromptNone || len(a.pendingOpenPaths) > 0 {
		return
	}

	// Inspector drawer toggle (supports both configured key and default Alt+Enter)
	if a.matchShortcut(c, app.ShortcutInspector, false) {
		st.ToggleSidebar()
		return
	}

	// Enter inside Crop tab commits the pending crop frame when cropped
	if c.Shortcut(0, myui.KeyEnter) && !c.ShortcutRepeated() && st.Mode == app.ModeQuickEdit && st.CropActive {
		a.applyCrop()
		return
	}

	// Clipping Zebra Warning inside Quick Edit
	if st.Mode == app.ModeQuickEdit && a.grader != nil && a.matchShortcut(c, app.ShortcutClipWarn, false) {
		a.grader.ShowClip = !a.grader.ShowClip
		return
	}

	// Crop-specific precision shortcuts: Swap Orientation, Cycle Grid / Flip Spiral, Arrow Keys (Nudge Crop Box)
	if st.Mode == app.ModeQuickEdit && st.CropActive {
		if a.matchShortcut(c, app.ShortcutSwapAspect, false) {
			a.swapCropAspectOrientation()
			return
		}
		if a.matchCycleGridReverse(c) {
			a.cycleCropGridOverlay(true)
			return
		}
		if a.matchShortcut(c, app.ShortcutCycleGrid, false) {
			a.cycleCropGridOverlay(false)
			return
		}
		step := 0.0025
		if c.Shortcut(myui.Shift, myui.KeyLeft) {
			if a.nudgeDraftCrop(-step*5, 0) {
				return
			}
		} else if c.Shortcut(0, myui.KeyLeft) {
			if a.nudgeDraftCrop(-step, 0) {
				return
			}
		}
		if c.Shortcut(myui.Shift, myui.KeyRight) {
			if a.nudgeDraftCrop(step*5, 0) {
				return
			}
		} else if c.Shortcut(0, myui.KeyRight) {
			if a.nudgeDraftCrop(step, 0) {
				return
			}
		}
		if c.Shortcut(myui.Shift, myui.KeyUp) {
			if a.nudgeDraftCrop(0, -step*5) {
				return
			}
		} else if c.Shortcut(0, myui.KeyUp) {
			if a.nudgeDraftCrop(0, -step) {
				return
			}
		}
		if c.Shortcut(myui.Shift, myui.KeyDown) {
			if a.nudgeDraftCrop(0, step*5) {
				return
			}
		} else if c.Shortcut(0, myui.KeyDown) {
			if a.nudgeDraftCrop(0, step) {
				return
			}
		}
	}

	// Delete selected annotation in Annotate, or Trash file via configured ShortcutTrashFile in Inspect mode
	if st.Mode == app.ModeAnnotate && a.annotateUI.SelectedIdx >= 0 &&
		(c.Shortcut(0, myui.KeyDelete) || c.Shortcut(0, myui.KeyBackspace)) && !c.ShortcutRepeated() {
		if a.Annotations.DeleteAt(a.annotateUI.SelectedIdx) {
			a.annotateUI.SelectedIdx = -1
			c.Toast(a.tr().ToastDeletedAnn)
		}
		return
	}
	if st.Mode == app.ModeInspect && a.matchShortcut(c, app.ShortcutPermDelete, false) {
		a.requestPermDeleteCurrent(c)
		return
	}
	if st.Mode == app.ModeInspect && a.matchShortcut(c, app.ShortcutTrashFile, false) {
		a.requestTrashCurrent(c)
		return
	}
	if st.Mode == app.ModeInspect && a.matchShortcut(c, app.ShortcutRenameFile, false) {
		a.openRenameModal()
		return
	}
	if st.Mode == app.ModeInspect && a.matchShortcut(c, app.ShortcutRefresh, false) {
		a.refreshFolderAndCurrent(c)
		return
	}
	if st.Mode == app.ModeInspect && a.matchShortcut(c, app.ShortcutGallery, false) && st.HasImage() {
		a.openGallery()
		return
	}
	if st.Mode == app.ModeInspect && a.matchShortcut(c, app.ShortcutSlideshow, false) && st.HasImage() {
		a.toggleSlideshow(c)
		return
	}
	if st.Mode == app.ModeInspect && a.matchShortcut(c, app.ShortcutTogglePlay, false) {
		if a.togglePlayPause(c) {
			return
		}
	}
	if st.Mode == app.ModeInspect && a.matchShortcut(c, app.ShortcutPrevFrame, true) {
		if a.stepAnimOrPage(-1) {
			return
		}
	}
	if st.Mode == app.ModeInspect && a.matchShortcut(c, app.ShortcutNextFrame, true) {
		if a.stepAnimOrPage(+1) {
			return
		}
	}

	// [ and ]: step active Brush / Eraser size by ±2 in Annotation Workspace
	if st.Mode == app.ModeAnnotate {
		if c.Shortcut(0, myui.KeyBracketLeft) {
			a.stepActiveAnnotateSize(-2)
			return
		}
		if c.Shortcut(0, myui.KeyBracketRight) {
			a.stepActiveAnnotateSize(+2)
			return
		}
	}

	// Toggle bottom folder thumbnail filmstrip (in Inspect mode)
	if st.Mode == app.ModeInspect && a.matchShortcut(c, app.ShortcutFilmstrip, false) {
		st.Settings.ShowFilmstrip = !st.Settings.ShowFilmstrip
		st.PersistSettings()
		return
	}

	// Pure Canvas mode
	if a.matchShortcut(c, app.ShortcutPureCanvas, false) {
		st.TogglePureCanvas()
		return
	}

	// Toggle window AlwaysOnTop pin (in Inspect mode)
	if st.Mode == app.ModeInspect && a.matchShortcut(c, app.ShortcutPin, false) {
		st.TogglePin()
		if st.Pinned {
			c.Toast(a.tr().ToastPinned)
		} else {
			c.Toast(a.tr().ToastUnpinned)
		}
		return
	}

	// Toggle Quick Edit mode (prompt to save when finishing with unsaved edits)
	if a.matchShortcut(c, app.ShortcutQuickEdit, false) {
		if a.isEditingMode() {
			a.requestFinishEditing()
		} else {
			st.ToggleQuickEdit()
		}
		return
	}

	// Editing workspace tab switches (Crop & Annotate), auto-committing pending crops
	if a.isEditingMode() {
		if a.matchShortcut(c, app.ShortcutCropTab, false) {
			a.commitPendingText()
			a.adjustUI.wbPickerActive = false
			a.adjustUI.wbHoverValid = false
			a.cropUI.rulerActive = false
			a.cropUI.rulerDragging = false
			if st.Mode == app.ModeQuickEdit && st.CropActive {
				if a.hasPendingCrop() {
					a.applyCrop()
				}
				st.SetEditTab(app.EditTabAdjust)
			} else {
				a.Recipe.SplitCompare = false
				st.SetEditTab(app.EditTabCrop)
			}
			return
		}
		if st.Mode != app.ModeAnnotate && a.matchShortcut(c, app.ShortcutAnnotateTab, false) {
			a.commitPendingText()
			a.adjustUI.wbPickerActive = false
			a.adjustUI.wbHoverValid = false
			a.cropUI.rulerActive = false
			a.cropUI.rulerDragging = false
			if st.Mode == app.ModeQuickEdit && st.CropActive && a.hasPendingCrop() {
				a.applyCrop()
			}
			a.Recipe.SplitCompare = false
			st.SetEditTab(app.EditTabAnnotate)
			return
		}
	}

	// Toggle crisp Pixelated scaling
	if a.matchShortcut(c, app.ShortcutPixelZoom, false) {
		st.Viewport.Pixelated = !st.Viewport.Pixelated
		st.Settings.Pixelated = st.Viewport.Pixelated
		st.PersistSettings()
		if st.Viewport.Pixelated {
			c.Toast(a.tr().ToastPixelOn)
		} else {
			c.Toast(a.tr().ToastPixelOff)
		}
		return
	}

	// Rotate 90° CW / CCW
	if st.HasImage() && a.matchShortcut(c, app.ShortcutRotateCW, false) {
		if a.isEditingMode() {
			a.commitPendingText()
			a.recordEditSnapshot()
		}
		a.rotateCW()
		return
	}
	if st.HasImage() && a.matchShortcut(c, app.ShortcutRotateCCW, false) {
		if a.isEditingMode() {
			a.commitPendingText()
			a.recordEditSnapshot()
		}
		a.rotateCCW()
		return
	}
	if st.HasImage() && a.matchShortcut(c, app.ShortcutFlipH, false) {
		if a.isEditingMode() {
			a.commitPendingText()
			a.recordEditSnapshot()
		}
		a.toggleFlipH()
		return
	}
	if st.HasImage() && a.matchShortcut(c, app.ShortcutFlipV, false) {
		if a.isEditingMode() {
			a.commitPendingText()
			a.recordEditSnapshot()
		}
		a.toggleFlipV()
		return
	}

	// Cycle darkroom backdrop
	if a.matchShortcut(c, app.ShortcutCycleBackdrop, false) {
		st.CycleBgStyle()
		c.Toast(fmt.Sprintf(a.tr().ToastBackdropFmt, a.bgLabel(st.BgStyle)))
		return
	}

	// Fit / 1:1 Actual Size / Fit Width / Lock Zoom / Alpha Grid Light / Zoom In / Zoom Out
	if a.matchShortcut(c, app.ShortcutFitStage, false) {
		st.Viewport.Fit()
		return
	}
	if imgW > 0 && a.matchShortcut(c, app.ShortcutActualSize, false) {
		st.Viewport.SetActualSize(-1, -1, stageW, stageH, imgW, imgH, insets)
		return
	}
	if imgW > 0 && a.matchShortcut(c, app.ShortcutFitWidth, false) {
		st.Viewport.FitWidth(stageW, stageH, imgW, imgH, insets)
		c.Toast(a.tr().ToastFitWidthOn)
		return
	}
	if st.Mode == app.ModeInspect && a.matchShortcut(c, app.ShortcutLockZoom, false) {
		st.Settings.LockZoom = !st.Settings.LockZoom
		st.PersistSettings()
		if st.Settings.LockZoom {
			c.Toast(a.tr().ToastLockZoomOn)
		} else {
			c.Toast(a.tr().ToastLockZoomOff)
		}
		return
	}
	if a.matchShortcut(c, app.ShortcutAlphaGridMode, false) {
		st.Settings.ShowAlphaGrid = true
		st.Settings.AlphaGridCustomized = true
		st.Settings.AlphaGridLight = !st.Settings.AlphaGridLight
		st.PersistSettings()
		if st.Settings.AlphaGridLight {
			c.Toast(a.tr().ToastAlphaLightOn)
		} else {
			c.Toast(a.tr().ToastAlphaLightOff)
		}
		return
	}
	if imgW > 0 && a.matchShortcut(c, app.ShortcutZoomIn, true) {
		cx, cy := st.Viewport.AnchorCenter(stageW, stageH, imgW, imgH, insets)
		st.Viewport.ZoomAt(cx, cy, stageW, stageH, imgW, imgH, 1.25, insets)
		return
	}
	if imgW > 0 && a.matchShortcut(c, app.ShortcutZoomOut, true) {
		cx, cy := st.Viewport.AnchorCenter(stageW, stageH, imgW, imgH, insets)
		st.Viewport.ZoomAt(cx, cy, stageW, stageH, imgW, imgH, 0.8, insets)
		return
	}

	// Image Navigation (Inspect mode): Prev / Next (plus Home/End)
	if st.Mode == app.ModeInspect {
		if a.matchShortcut(c, app.ShortcutNextImage, true) {
			st.NextImage()
			return
		}
		if a.matchShortcut(c, app.ShortcutPrevImage, true) {
			st.PrevImage()
			return
		}
		if c.Shortcut(0, myui.KeyHome) && !c.ShortcutRepeated() {
			st.FirstImage()
			return
		}
		if c.Shortcut(0, myui.KeyEnd) && !c.ShortcutRepeated() {
			st.LastImage()
			return
		}
	}
}

func (a *AppUI) pasteFromClipboard(c *myui.Context) {
	if a.State.Host == nil {
		return
	}
	paths, ok := a.State.MaterializeClipboardTargets()
	if !ok || len(paths) == 0 {
		c.Toast(a.tr().ToastClipboardEmpty)
		return
	}
	if !a.State.HasImage() {
		a.openTargetsInCurrentWindow(paths)
		c.Toast(a.tr().ToastPastedImg)
		return
	}
	a.requestOpenTargets(paths)
}

func (a *AppUI) openTargetsInCurrentWindow(paths []string) {
	if len(paths) == 0 {
		return
	}
	a.State.OpenPathsFast(paths)
}

func (a *AppUI) replaceCurrentWithTargets(paths []string) {
	if len(paths) == 0 {
		return
	}
	a.guardUnsavedBeforeSwitch(func() {
		if a.isEditingMode() {
			a.State.ExitQuickEdit()
		}
		a.openTargetsInCurrentWindow(paths)
	})
}

func (a *AppUI) requestOpenTargets(paths []string) {
	if len(paths) == 0 {
		return
	}
	if !a.State.HasImage() {
		a.openTargetsInCurrentWindow(paths)
		return
	}
	switch a.State.Settings.OpenTarget {
	case app.OpenInNewWindow:
		a.openNewWindow(nil, paths...)
	case app.OpenReplaceCurrent:
		a.replaceCurrentWithTargets(paths)
	default: // app.OpenAskEveryTime
		// Coalesce burst multi-file forwards (e.g. Explorer opening several files back-to-back) instead of overwriting.
		if len(a.pendingOpenPaths) == 0 {
			a.openChoiceRemember = false
		}
		for _, p := range paths {
			if p == "" {
				continue
			}
			dup := false
			for _, ex := range a.pendingOpenPaths {
				if strings.EqualFold(ex, p) {
					dup = true
					break
				}
			}
			if !dup {
				a.pendingOpenPaths = append(a.pendingOpenPaths, p)
			}
		}
	}
}

func (a *AppUI) openFilePicker() {
	if a.State.Host == nil {
		return
	}
	a.State.Host.OpenFileDialog(func(paths []string) {
		if len(paths) > 0 {
			a.requestOpenTargets(paths)
		}
	})
}

func (a *AppUI) openFilePickerInNewWindow(_ *myui.Context) {
	if a.State.Host == nil {
		return
	}
	a.State.Host.OpenFileDialog(func(paths []string) {
		if len(paths) > 0 {
			a.openNewWindow(nil, paths...)
		}
	})
}

func (a *AppUI) openFolderPicker() {
	if a.State.Host == nil {
		return
	}
	a.State.Host.OpenFolderDialog(func(dir string) {
		if dir != "" {
			a.requestOpenTargets([]string{dir})
		}
	})
}

func (a *AppUI) openNewWindow(c *myui.Context, paths ...string) {
	if a.State.Host == nil {
		return
	}
	if err := a.State.Host.SpawnNewWindow(paths...); err != nil {
		a.toastError(c, a.tr().ToastNewWinFailed+err.Error())
	}
}

func (a *AppUI) buildOpenChoiceModal(c *myui.Context) {
	st := a.State
	tr := a.tr()
	winW, _ := c.Size()
	paths := append([]string(nil), a.pendingOpenPaths...)
	if len(paths) == 0 {
		return
	}

	var desc string
	if len(paths) == 1 {
		desc = fmt.Sprintf(tr.OpenChoiceDescFmt, filepath.Base(paths[0]))
	} else {
		desc = fmt.Sprintf(tr.OpenChoiceMultiFmt, len(paths))
	}

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("open-choice-backdrop")).
			Absolute().Fill().Center().Padding(24).
			Background(myui.RGBA(0, 0, 0, 0.56)).
			Transition(myui.ElementTransition{
				Duration: 130 * time.Millisecond,
				Enter:    &myui.Motion{Opacity: 0},
			}).
			Modal()

		backdrop.Children(func() {
			panel := myui.Column(c.Key("open-choice-panel")).
				Width(min(388, max(winW-32, 280))).Padding(20, 20, 18, 20).Gap(14).
				Transition(myui.ElementTransition{
					Duration: 140 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6, Scale: 0.98, Opacity: 0},
				}).
				Role(myui.RoleDialog).
				Label(tr.OpenChoiceTitle)
			a.styleFloatingMenuPanel(panel, 16)

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside() {
				a.pendingOpenPaths = nil
				a.openChoiceRemember = false
				return
			}

			panel.Children(func() {
				myui.Column(c).FillWidth().Gap(5).Children(func() {
					myui.Text(c, tr.OpenChoiceTitle).FontSize(15).FontWeight(600).TextColor(ColorTextPrimary)
					myui.Text(c, desc).FontSize(12).TextColor(myui.Hex("#94A3B8"))
				})

				myui.Column(c).FillWidth().Gap(8).Children(func() {
					// Option 1: Open in New Window
					newWinBtn := myui.Row(c.Key("open-choice-newwin")).
						FillWidth().MinHeight(52).Padding(10, 13).Gap(11).
						AlignItems(myui.Center).Radius(10).
						Background(myui.RGBA(255, 255, 255, 0.11)).
						Border(1, myui.RGBA(255, 255, 255, 0.18)).
						Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
						Cursor(myui.CursorPointer).
						Label(tr.OpenChoiceNewWinBtn)
					if newWinBtn.Hovered() {
						newWinBtn.Background(myui.RGBA(255, 255, 255, 0.17)).Border(1, myui.RGBA(255, 255, 255, 0.28))
					}
					newWinBtn.Children(func() {
						myui.Icon(c, IconNewWindow).Size(16, 16).TextColor(ColorTextPrimary).Shrink(0)
						myui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							myui.Text(c, tr.OpenChoiceNewWinBtn).FontSize(13).FontWeight(600).TextColor(ColorTextPrimary).SingleLine()
							myui.Text(c, tr.OpenChoiceNewWinDesc).FontSize(11).TextColor(myui.Hex("#94A3B8")).SingleLine()
						})
					})
					if newWinBtn.Clicked() {
						if a.openChoiceRemember {
							st.Settings.OpenTarget = app.OpenInNewWindow
							st.PersistSettings()
						}
						a.pendingOpenPaths = nil
						a.openChoiceRemember = false
						a.openNewWindow(c, paths...)
						return
					}

					// Option 2: Replace Current Image
					replaceBtn := myui.Row(c.Key("open-choice-replace")).
						FillWidth().MinHeight(52).Padding(10, 13).Gap(11).
						AlignItems(myui.Center).Radius(10).
						Background(myui.RGBA(255, 255, 255, 0.045)).
						Border(1, myui.RGBA(255, 255, 255, 0.09)).
						Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
						Cursor(myui.CursorPointer).
						Label(tr.OpenChoiceReplaceBtn)
					if replaceBtn.Hovered() {
						replaceBtn.Background(myui.RGBA(255, 255, 255, 0.10)).Border(1, myui.RGBA(255, 255, 255, 0.18))
					}
					replaceBtn.Children(func() {
						myui.Icon(c, IconImageFrame).Size(16, 16).TextColor(myui.Hex("#CBD5E1")).Shrink(0)
						myui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							myui.Text(c, tr.OpenChoiceReplaceBtn).FontSize(13).FontWeight(500).TextColor(ColorTextPrimary).SingleLine()
							myui.Text(c, tr.OpenChoiceReplaceDesc).FontSize(11).TextColor(myui.Hex("#94A3B8")).SingleLine()
						})
					})
					if replaceBtn.Clicked() {
						if a.openChoiceRemember {
							st.Settings.OpenTarget = app.OpenReplaceCurrent
							st.PersistSettings()
						}
						a.pendingOpenPaths = nil
						a.openChoiceRemember = false
						a.replaceCurrentWithTargets(paths)
						return
					}
				})

				// Remember my choice checkbox + Cancel row
				myui.Row(c).FillWidth().AlignItems(myui.Center).Gap(8).Children(func() {
					remRow := myui.Row(c.Key("open-choice-remember")).
						Grow(1).MinWidth(0).Height(28).Gap(8).
						AlignItems(myui.Center).
						Cursor(myui.CursorPointer).
						Label(tr.OpenChoiceRemember)
					remRow.Children(func() {
						cb := myui.Box(c).Size(15, 15).Center().Radius(4).Shrink(0)
						if a.openChoiceRemember {
							cb.Background(myui.Hex("#0EA5E9"))
						} else {
							cb.Background(myui.RGBA(255, 255, 255, 0.06)).Border(1, myui.RGBA(255, 255, 255, 0.22))
						}
						cb.Children(func() {
							if a.openChoiceRemember {
								myui.Icon(c, IconCheck).Size(10.5, 10.5).TextColor(myui.RGB(255, 255, 255))
							}
						})
						myui.Text(c, tr.OpenChoiceRemember).Grow(1).MinWidth(0).FontSize(11.5).TextColor(myui.Hex("#94A3B8")).SingleLine().TruncateMiddle()
					})
					if remRow.Clicked() {
						a.openChoiceRemember = !a.openChoiceRemember
					}

					cancelBtn := settingsNeutralBtn(c, "open-choice-cancel", nil, tr.CancelBtn, 28)
					if cancelBtn.Clicked() {
						a.pendingOpenPaths = nil
						a.openChoiceRemember = false
					}
				})
			})
		})
	})
}

func (a *AppUI) trashCurrentImage(c *myui.Context) {
	a.trashImagePath(c, a.State.Playlist.Current())
}

func (a *AppUI) trashImagePath(c *myui.Context, cur string) {
	if cur == "" || a.State.Host == nil {
		return
	}
	key := strings.ToLower(cur)
	if _, busy := a.deletingPaths.LoadOrStore(key, struct{}{}); busy {
		return
	}
	if a.State.Watcher != nil {
		a.State.Watcher.SuppressPath(cur, 2*time.Second)
	}
	name := filepath.Base(cur)
	tr := a.tr()
	finishOK := func(ctx *myui.Context) {
		a.thumbStore.Invalidate(cur)
		a.metaStore.Invalidate(cur)
		a.invalidateThumbAlpha(cur)
		a.deleteSessionEdit(cur)
		if a.activeEditPath != "" && strings.EqualFold(a.activeEditPath, cur) {
			// Clear activeEditPath & live edits BEFORE RemovePathFromPlaylist fires OnImageChanged
			// so OnImageChanged(nextPath) never resurrects a zombie sessionEdits[cur] entry!
			a.activeEditPath = ""
			a.resetLiveEditState()
		}
		a.State.RemovePathFromPlaylist(cur)
		if ctx != nil {
			ctx.Toast(fmt.Sprintf(tr.ToastTrashedFmt, name))
		} else {
			a.pushToast(fmt.Sprintf(tr.ToastTrashedFmt, name))
		}
	}
	// Run Recycle Bin I/O off the UI thread on real desktop hosts (where ShellExtras is present)
	// while keeping headless unit-test hosts deterministic & synchronous.
	if a.shellExtras() == nil {
		defer a.deletingPaths.Delete(key)
		if err := a.State.Host.TrashFile(cur); err != nil {
			a.toastError(c, tr.ToastTrashFailed+err.Error())
			return
		}
		finishOK(c)
		return
	}
	host := a.State.Host
	go func() {
		defer a.deletingPaths.Delete(key)
		err := host.TrashFile(cur)
		host.Update(func() {
			if err != nil {
				a.pushToastError(tr.ToastTrashFailed + err.Error())
				return
			}
			finishOK(nil)
		})
	}()
}

func (a *AppUI) permDeleteCurrentImage(c *myui.Context) {
	a.permDeleteImagePath(c, a.State.Playlist.Current())
}

func (a *AppUI) permDeleteImagePath(c *myui.Context, cur string) {
	if cur == "" || a.State.Host == nil {
		return
	}
	key := strings.ToLower(cur)
	if _, busy := a.deletingPaths.LoadOrStore(key, struct{}{}); busy {
		return
	}
	if a.State.Watcher != nil {
		a.State.Watcher.SuppressPath(cur, 2*time.Second)
	}
	name := filepath.Base(cur)
	tr := a.tr()
	finishOK := func(ctx *myui.Context) {
		a.thumbStore.Invalidate(cur)
		a.metaStore.Invalidate(cur)
		a.invalidateThumbAlpha(cur)
		a.deleteSessionEdit(cur)
		if a.activeEditPath != "" && strings.EqualFold(a.activeEditPath, cur) {
			a.activeEditPath = ""
			a.resetLiveEditState()
		}
		a.State.RemovePathFromPlaylist(cur)
		if ctx != nil {
			ctx.Toast(fmt.Sprintf(tr.ToastPermDeletedFmt, name))
		} else {
			a.pushToast(fmt.Sprintf(tr.ToastPermDeletedFmt, name))
		}
	}
	if a.shellExtras() == nil {
		defer a.deletingPaths.Delete(key)
		if err := os.Remove(cur); err != nil {
			a.toastError(c, tr.ToastPermDelFail+err.Error())
			return
		}
		finishOK(c)
		return
	}
	host := a.State.Host
	go func() {
		defer a.deletingPaths.Delete(key)
		err := os.Remove(cur)
		host.Update(func() {
			if err != nil {
				a.pushToastError(tr.ToastPermDelFail + err.Error())
				return
			}
			finishOK(nil)
		})
	}()
}

func (a *AppUI) pushToast(msg string) {
	if msg == "" {
		return
	}
	a.toastMu.Lock()
	a.pendingToasts = append(a.pendingToasts, myui.Toast{ID: msg, Title: msg})
	a.toastMu.Unlock()
	if a.State.Host != nil {
		a.State.Host.Update(func() {})
	}
}

func (a *AppUI) pushToastError(msg string) {
	if msg == "" {
		return
	}
	a.toastMu.Lock()
	a.pendingToasts = append(a.pendingToasts, myui.Toast{
		ID:      msg,
		Title:   msg,
		Type:    "error",
		Timeout: 9 * time.Second,
	})
	a.toastMu.Unlock()
	if a.State.Host != nil {
		a.State.Host.Update(func() {})
	}
}

func (a *AppUI) toastError(c *myui.Context, msg string) {
	if msg == "" {
		return
	}
	if c == nil {
		a.pushToastError(msg)
		return
	}
	c.AddToast(myui.Toast{
		ID:      msg,
		Title:   msg,
		Type:    "error",
		Timeout: 9 * time.Second,
	})
}

func (a *AppUI) isErrorToast(t myui.Toast) bool {
	if t.Type == "error" {
		return true
	}
	tr := a.tr()
	for _, pfx := range []string{tr.ToastSaveFailed, tr.ToastCopyFailed, tr.ToastTrashFailed, tr.ToastAssocFailed, tr.ToastNewWinFailed} {
		if pfx != "" && strings.HasPrefix(t.Title, pfx) {
			return true
		}
	}
	return false
}

func (a *AppUI) commitPendingCropIfActive() {
	if a.State.Mode == app.ModeQuickEdit && a.State.CropActive && a.hasPendingCrop() {
		a.applyCrop()
	}
}

func (a *AppUI) currentPageIndex() int {
	if a.State == nil {
		return 0
	}
	_, asset, _ := a.State.CurrentAsset()
	if asset != nil && asset.PageCount > 1 && asset.PageIndex > 0 {
		return asset.PageIndex
	}
	return 0
}

func (a *AppUI) beginSaveJob(path string) (func(), bool) {
	key := strings.ToLower(filepath.Clean(path))
	if key == "" || key == "." {
		key = "__unnamed__"
	}
	if _, loaded := a.saveInFlight.LoadOrStore(key, struct{}{}); loaded {
		return nil, false
	}
	a.saveWG.Add(1)
	var once sync.Once
	return func() {
		once.Do(func() {
			a.saveInFlight.Delete(key)
			a.saveWG.Done()
		})
	}, true
}

// WaitForPendingSaves blocks up to timeout until all in-flight atomic export writes finish cleanly.
func (a *AppUI) WaitForPendingSaves(timeout time.Duration) bool {
	done := make(chan struct{})
	go func() {
		a.saveWG.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

func (a *AppUI) copyEditedToClipboard(c *myui.Context) {
	a.commitPendingCropIfActive()
	curPath := a.State.Playlist.Current()
	if curPath == "" || a.State.Host == nil {
		return
	}
	recipe := a.Recipe
	rot90 := a.editRotation90
	anns := a.Annotations.Clone().Items
	tr := a.tr()
	animFrame := a.captureCurrentAnimFrame()
	pageIdx := a.currentPageIndex()

	c.Toast(tr.ToastCopyingImg)
	go func() {
		var src image.Image
		var err error
		if animFrame != nil {
			src = animFrame
		} else {
			src, _, err = decoder.DecodeSourcePage(context.Background(), curPath, pageIdx)
			if err != nil {
				a.pushToastError(tr.ToastCopyFailed + err.Error())
				return
			}
		}
		rendered := editor.RenderOutput(src, recipe, rot90, anns)
		pngBytes, err := editor.EncodeClipboardPNG(rendered)
		if err != nil {
			a.pushToastError(tr.ToastCopyFailed + err.Error())
			return
		}
		if err := a.State.Host.WriteClipboardImage(pngBytes); err != nil {
			a.pushToastError(tr.ToastCopyFailed + err.Error())
			return
		}
		a.pushToast(tr.ToastCopiedImg)
	}()
}

func (a *AppUI) saveEditedCopy(c *myui.Context) {
	a.saveEditedCopyWithOpts(c, !a.State.Settings.PreserveMetadata)
}

func (a *AppUI) saveEditedCopyWithOpts(_ *myui.Context, stripEXIF bool) {
	a.commitPendingCropIfActive()
	curPath := a.State.Playlist.Current()
	if curPath == "" || a.State.Host == nil {
		return
	}
	recipe := a.Recipe
	rot90 := a.editRotation90
	anns := a.Annotations.Clone().Items
	jpegQ := a.State.Settings.JPEGQuality
	visualEdited := recipe.HasColorEdits() || recipe.HasGeometryEdits() || recipe.HasResizeEdits() || len(anns) > 0
	suggested := a.suggestCopyPath(curPath)
	tr := a.tr()
	animFrame := a.captureCurrentAnimFrame()
	pageIdx := a.currentPageIndex()

	a.State.Host.SaveFileDialog(suggested, func(dstPath string) {
		if dstPath == "" {
			return
		}
		release, ok := a.beginSaveJob(dstPath)
		if !ok {
			a.pushToast(tr.SaveInProgressToast)
			return
		}
		a.pushToast(tr.ToastSavingCopy)
		go func() {
			defer release()
			dstExt := strings.ToLower(filepath.Ext(dstPath))
			srcExt := strings.ToLower(filepath.Ext(curPath))
			// Bit-exact lossless JPEG rotation/flip when saving JPEG -> JPEG with only discrete orientation edits
			// and the user did not opt to strip EXIF metadata.
			if !stripEXIF && animFrame == nil && pageIdx == 0 && (srcExt == ".jpg" || srcExt == ".jpeg") && (dstExt == ".jpg" || dstExt == ".jpeg") &&
				recipe.CanLosslessRotateFlip(rot90, len(anns)) {
				if rawSrc, rerr := os.ReadFile(curPath); rerr == nil {
					if rotated, ok := editor.TryLosslessJPEGRotate(rawSrc, rot90, recipe.FlipH, recipe.FlipV); ok {
						savedPath, err := editor.SaveCopyAtomic(curPath, dstPath, rotated)
						if err != nil {
							a.pushToastError(tr.ToastSaveFailed + err.Error())
							return
						}
						a.pushToast(fmt.Sprintf(tr.ToastLosslessRotFmt, filepath.Base(savedPath)))
						return
					}
				}
			}

			var src image.Image
			var err error
			if animFrame != nil {
				src = animFrame
			} else {
				src, _, err = decoder.DecodeSourcePage(context.Background(), curPath, pageIdx)
				if err != nil {
					a.pushToastError(tr.ToastSaveFailed + err.Error())
					return
				}
			}
			rendered := editor.RenderOutput(src, recipe, rot90, anns)
			data, err := editor.EncodeWithOptions(rendered, filepath.Ext(dstPath), editor.ExportOptions{
				Quality:          jpegQ,
				PreserveMetadata: !stripEXIF,
				StripEXIF:        stripEXIF,
				StripThumbnail:   visualEdited,
				SourcePath:       curPath,
			})
			if err != nil {
				a.pushToastError(tr.ToastSaveFailed + err.Error())
				return
			}
			savedPath, err := editor.SaveCopyAtomic(curPath, dstPath, data)
			if err != nil {
				a.pushToastError(tr.ToastSaveFailed + err.Error())
				return
			}
			a.pushToast(fmt.Sprintf(tr.ToastSavedCopyFmt, filepath.Base(savedPath)))
		}()
	})
}

func (a *AppUI) saveOverwriteCurrent(c *myui.Context) {
	if ok, reason := a.canOverwriteCurrent(); !ok {
		if reason != "" {
			if c != nil {
				c.Toast(reason)
			} else {
				a.pushToast(reason)
			}
		}
		a.saveEditedCopy(c)
		return
	}
	a.saveOverwriteCurrentWithOpts(c, nil, !a.State.Settings.PreserveMetadata)
}

func (a *AppUI) saveOverwriteCurrentThen(c *myui.Context, onDone func()) {
	a.saveOverwriteCurrentWithOpts(c, onDone, !a.State.Settings.PreserveMetadata)
}

func (a *AppUI) saveOverwriteCurrentWithOpts(c *myui.Context, onDone func(), stripEXIF bool) {
	a.commitPendingCropIfActive()
	curPath := a.State.Playlist.Current()
	if curPath == "" {
		if onDone != nil {
			onDone()
		}
		return
	}
	tr := a.tr()
	if ok, reason := a.canOverwriteCurrent(); !ok {
		if reason != "" {
			if c != nil {
				c.Toast(reason)
			} else {
				a.pushToast(reason)
			}
		}
		a.pendingSwitchAction = onDone
		a.saveAsCopyAndFinish(c)
		return
	}
	release, ok := a.beginSaveJob(curPath)
	if !ok {
		if c != nil {
			c.Toast(tr.SaveInProgressToast)
		} else {
			a.pushToast(tr.SaveInProgressToast)
		}
		return
	}

	ext := filepath.Ext(curPath)
	savedSnap := a.currentEditSnapshot()
	recipe := a.Recipe
	rot90 := a.editRotation90
	anns := a.Annotations.Clone().Items
	jpegQ := a.State.Settings.JPEGQuality
	visualEdited := recipe.HasColorEdits() || recipe.HasGeometryEdits() || recipe.HasResizeEdits() || len(anns) > 0
	animFrame := a.captureCurrentAnimFrame()
	pageIdx := a.currentPageIndex()

	if c != nil {
		c.Toast(tr.ToastSavingCopy)
	} else {
		a.pushToast(tr.ToastSavingCopy)
	}
	go func() {
		defer release()
		var data []byte
		var lossless bool
		extLow := strings.ToLower(ext)
		if !stripEXIF && animFrame == nil && pageIdx == 0 && (extLow == ".jpg" || extLow == ".jpeg") && recipe.CanLosslessRotateFlip(rot90, len(anns)) {
			if rawSrc, rerr := os.ReadFile(curPath); rerr == nil {
				if rotated, ok := editor.TryLosslessJPEGRotate(rawSrc, rot90, recipe.FlipH, recipe.FlipV); ok {
					data = rotated
					lossless = true
				}
			}
		}
		if data == nil {
			var src image.Image
			var err error
			if animFrame != nil {
				src = animFrame
			} else {
				src, _, err = decoder.DecodeSourcePage(context.Background(), curPath, pageIdx)
				if err != nil {
					a.pushToastError(tr.ToastSaveFailed + err.Error())
					return
				}
			}
			if _, hdr := src.(*radiance.Image); hdr && !strings.EqualFold(ext, ".png") {
				a.pushToastError(tr.SaveNoOverwriteHDR)
				return
			}
			rendered := editor.RenderOutput(src, recipe, rot90, anns)
			data, err = editor.EncodeWithOptions(rendered, ext, editor.ExportOptions{
				Quality:          jpegQ,
				PreserveMetadata: !stripEXIF,
				StripEXIF:        stripEXIF,
				StripThumbnail:   visualEdited,
				SourcePath:       curPath,
			})
			if err != nil {
				a.pushToastError(tr.ToastSaveFailed + err.Error())
				return
			}
		}
		if a.State.Watcher != nil {
			a.State.Watcher.SuppressPath(curPath, 2*time.Second)
		}
		if err := editor.SaveOverwriteAtomic(curPath, data); err != nil {
			a.pushToastError(tr.ToastSaveFailed + err.Error())
			return
		}
		finish := func() {
			a.metaStore.Invalidate(curPath)
			a.thumbStore.Invalidate(curPath)
			a.invalidateThumbAlpha(curPath)
			if a.stage.ambientPath == curPath {
				a.stage.ambientPath = ""
				a.stage.ambientBmp = nil
			}
			a.histCache.valid = false
			a.annotateUI.clearMosaicCache()
			if strings.EqualFold(a.State.Playlist.Current(), curPath) {
				// Protect any newer edits the user made while the async export was running!
				if !a.hasPendingCrop() && a.snapshotsEqual(savedSnap, a.currentEditSnapshot()) {
					a.deleteSessionEdit(curPath)
					a.Recipe.Reset()
					a.Annotations.ResetHard()
					a.editRotation90 = 0
					a.State.Viewport.Rotation90 = 0
					a.State.Viewport.FlipH = false
					a.State.Viewport.FlipV = false
					a.stage.lastRotation90 = 0
					a.clearEditHistory()
					a.syncCropDraftFromRecipe()
					if a.isEditingMode() {
						a.State.ExitQuickEdit()
					}
					if onDone != nil {
						a.State.Cache.Invalidate(curPath)
						if a.HasAnyUnsavedEdits() {
							a.continueNextUnsavedAfterSave(onDone)
						} else {
							onDone()
						}
					} else {
						a.State.ReloadCurrentFile()
					}
				} else if onDone != nil {
					a.continueNextUnsavedAfterSave(onDone)
				}
			} else {
				_, sess, hasSess := a.findSessionEdit(curPath)
				unchanged := !hasSess || a.snapshotsEqual(savedSnap, editSnapshot{
					recipe:      sess.recipe,
					rotation90:  sess.rotation90,
					annotations: sess.annotations,
				})
				if unchanged {
					a.deleteSessionEdit(curPath)
					a.State.Cache.Invalidate(curPath)
				}
				if onDone != nil {
					if a.HasAnyUnsavedEdits() {
						a.continueNextUnsavedAfterSave(onDone)
					} else {
						onDone()
					}
				}
			}
		}
		if a.State.Host != nil {
			a.State.Host.Update(finish)
		} else {
			finish()
		}
		if lossless {
			a.pushToast(fmt.Sprintf(tr.ToastLosslessRotFmt, filepath.Base(curPath)))
		} else {
			a.pushToast(fmt.Sprintf(tr.ToastSavedOrigFmt, filepath.Base(curPath)))
		}
	}()
}

func (a *AppUI) captureCurrentAnimFrame() image.Image {
	_, asset, _ := a.State.CurrentAsset()
	if asset == nil || asset.AnimDecoder == nil {
		return nil
	}
	var pos time.Duration
	if asset.Player != nil {
		pos = asset.Player.Position()
	}
	return asset.CurrentAnimFrame(pos)
}

type graderInputSelection struct {
	floatMode     int
	hdrInput      bool
	cicpPrimaries uint16
	cicpTransfer  uint16
	gainMap       *decoder.GainMapSpec
	bmp           *myui.Bitmap
}

func computeLogicalMipShrink(rawW, rawH int, dst myui.Rect, dpi float64, crop editor.CropRect, rot90 int) float64 {
	w, h := float64(rawW), float64(rawH)
	if rot90%180 != 0 {
		w, h = h, w
	}
	shrink := min(w*crop.Width()/max(1, float64(dst.W)*dpi), h*crop.Height()/max(1, float64(dst.H)*dpi))
	// Keep full-resolution source pixels straight into the 16-tap Lanczos-3 GPU pass up to
	// ~2.5x downscale (covering 1080p/2K/4K/5K on HiDPI displays with zero intermediate mip
	// softening), and step into the 6-tap Lanczos-3 mip pyramid above 2.5x.
	return shrink / 1.25
}

// computeDisplayMipShrink measures mip downscale against the actual GPU overview texture dimensions
// for raster assets so oversized tiled images (e.g. 1080x35000 with a 379x12288 overview texture)
// never double-count the overview clamp and select blurry half/quarter mip levels.
func computeDisplayMipShrink(asset *decoder.Asset, dst myui.Rect, dpi float64, crop editor.CropRect, rot90 int) float64 {
	if asset == nil {
		return 0
	}
	if asset.SVG == nil && asset.Bitmap != nil {
		if bw, bh := asset.Bitmap.Size(); bw > 0 && bh > 0 {
			return computeLogicalMipShrink(bw, bh, dst, dpi, crop, rot90)
		}
	}
	return computeLogicalMipShrink(asset.Width, asset.Height, dst, dpi, crop, rot90)
}

// selectGraderInput chooses GPU shader mode & bitmap for SDR and HDR assets.
// On SDR monitors (!hdrDisplay), Gain-Map AVIF images stay on their camera-tonemapped SDR base
// (FloatMode=0, HDRInput=false, GainMap=nil) both unedited and during color editing so global
// Reinhard tone mapping never collapses SDR white (~40% darker) or breaks Hold-Original.
func selectGraderInput(
	asset *decoder.Asset,
	rec editor.Recipe,
	accelerated bool,
	floatCanvas bool,
	hdrDisplay bool,
	compareHold bool,
	logicalMipShrink float64,
	displayMipShrink float64,
) graderInputSelection {
	var sel graderInputSelection
	if asset == nil {
		return sel
	}
	if asset.IsHDR() && accelerated && floatCanvas {
		mode := 3
		if hdrDisplay {
			mode = 2
		}
		switch {
		case asset.Linear != nil:
			sel.floatMode = mode
			sel.bmp = asset.FloatBitmap(logicalMipShrink)
		case asset.CICPTransfer != 0:
			sel.floatMode = mode
			sel.cicpPrimaries = asset.CICPPrimaries
			sel.cicpTransfer = asset.CICPTransfer
			sel.bmp = asset.CICPBitmap(logicalMipShrink)
		case asset.GainMap != nil:
			if hdrDisplay {
				asset.EnsureGainMapBitmap()
				sel.floatMode = mode
				sel.gainMap = asset.GainMap
			}
			sel.bmp = asset.DisplayBitmap(displayMipShrink)
		}
	}
	if sel.bmp == nil {
		if asset.IsHDR() && asset.GainMap == nil && rec.HasColorEdits() && !compareHold && accelerated {
			sel.hdrInput = true
			sel.cicpPrimaries = asset.CICPPrimaries
			sel.cicpTransfer = asset.CICPTransfer
			sel.bmp = asset.ProofBitmap(logicalMipShrink)
		} else {
			sel.bmp = asset.DisplayBitmap(displayMipShrink)
		}
	}
	return sel
}

func (a *AppUI) findSessionEdit(path string) (string, *imageSession, bool) {
	if path == "" || len(a.sessionEdits) == 0 {
		return "", nil, false
	}
	if sess, ok := a.sessionEdits[path]; ok {
		return path, sess, true
	}
	for k, sess := range a.sessionEdits {
		if strings.EqualFold(k, path) {
			return k, sess, true
		}
	}
	return "", nil, false
}

func (a *AppUI) deleteSessionEdit(path string) {
	if path == "" || len(a.sessionEdits) == 0 {
		return
	}
	delete(a.sessionEdits, path)
	for k := range a.sessionEdits {
		if strings.EqualFold(k, path) {
			delete(a.sessionEdits, k)
		}
	}
}

func (a *AppUI) pruneStaleSessionEdits() {
	if len(a.sessionEdits) == 0 || a.State == nil || a.State.Playlist == nil {
		return
	}
	files := a.State.Playlist.Files()
	if len(files) == 0 {
		clear(a.sessionEdits)
		return
	}
	remaining := make(map[string]string, len(a.sessionEdits))
	for p := range a.sessionEdits {
		remaining[strings.ToLower(p)] = p
	}
	for _, f := range files {
		if len(remaining) == 0 {
			return
		}
		delete(remaining, strings.ToLower(f))
	}
	for _, staleKey := range remaining {
		delete(a.sessionEdits, staleKey)
	}
}

func (a *AppUI) resetLiveEditState() {
	a.Recipe.Reset()
	a.adjustUI.autoActive = false
	a.adjustUI.resetTransient()
	a.cropUI.rulerActive = false
	a.cropUI.rulerDragging = false
	a.dial.mode = DialModeStraighten
	a.editRotation90 = 0
	a.State.Viewport.Rotation90 = 0
	a.State.Viewport.FlipH = false
	a.State.Viewport.FlipV = false
	a.stage.lastRotation90 = 0
	a.Annotations.ResetHard()
	a.annotateUI.SelectedIdx = -1
	a.annotateUI.EditingText = false
	a.annotateUI.TextDraft = ""
	a.annotateUI.resetActiveGestures()
	a.annotateUI.clearMosaicCache()
	a.histCache.valid = false
	a.clearEditHistory()
	a.syncCropDraftFromRecipe()
	a.resizeWDraft = ""
	a.resizeHDraft = ""
	a.resizeLastW = 0
	a.resizeLastH = 0
}

func (a *AppUI) invalidateThumbAlpha(path string) {
	if path == "" || len(a.thumbAlphaCache) == 0 {
		return
	}
	delete(a.thumbAlphaCache, strings.ToLower(path))
}
