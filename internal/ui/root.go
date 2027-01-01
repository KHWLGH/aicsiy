package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/i18n"
	"aicsiy/internal/platform"
	"aicsiy/internal/radiance"

	myui "github.com/egoist/mygo/ui"
)

const DrawerExpandedWidth = float32(318)

func responsiveDrawerWidth(winW float32) float32 {
	if winW >= 1040 {
		return DrawerExpandedWidth
	}
	return clamp32F(winW*0.33, 248, DrawerExpandedWidth)
}

func drawerSidePadding(drawerW float32) float32 {
	if drawerW < 268 {
		return 12
	}
	return 16
}

type thumbAlphaEntry struct {
	img      *image.NRGBA
	hasAlpha bool
}

type editSnapshot struct {
	recipe      editor.Recipe
	rotation90  int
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
	wheelPan   wheelPanAnimation

	// Non-destructive Quick Edit state and Undo/Redo history
	Recipe             editor.Recipe
	editRotation90     int // Persistent 90° edit rotation (only modified inside Quick Edit / Annotate; Inspect rotation is view-only)
	Annotations        editor.AnnotationStack
	annotateUI         AnnotateUIState
	grader             *editor.GPUGrader
	compareGrader      *editor.GPUGrader
	displayLUTKeys     map[*editor.GPUGrader]displayICCLUTKey
	compareUI          CompareUIState
	dial               DialState
	cropDrag           CropDragState
	renamedActivePath  string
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

	// Cached graded histogram to avoid recomputing CPU pixel histograms on non-grading frames.
	// histCache is strictly UI-thread-only; histAsync holds off-thread slider-drag computations.
	histCache struct {
		path   string
		thumb  *image.NRGBA
		recipe editor.Recipe
		valid  bool
		hist   cache.Histogram
	}
	histPathCaches       [3]histPathCache
	histStatCache        histStatStrCache
	paradeCache          paradeCache
	histHoverValid       bool
	histHoverLevel       int
	histHoverLayout      histogramLayout
	inspSpecCache        inspectorSpecCache
	topBarIDCache        topBarIDCache
	pixelInsp            PixelInspectorState
	ocrQR                OCRQRModalState
	confirmStripMetaOpen   bool
	confirmStripMetaPath   string
	confirmStripVersion    editor.SourceVersion
	confirmStripMetaSaving bool
	exifEdit             exifEditModalState
	exifExtraCache       map[string]editableEXIFValues
	lastColorProfileGen  uint64
	recentBatch          recentBatch
	pageBookmarks        []string
	bookSize, bookModified int64
	draft                *draftSession
	recentStorePath      string
	histMu               sync.Mutex
	histAsync            struct {
		computing    bool
		pendingValid bool
		pendingPath  string
		pendingThumb *image.NRGBA
		pendingRec   editor.Recipe
		readyValid   bool
		readyPath    string
		readyThumb   *image.NRGBA
		readyRec     editor.Recipe
		readyHist    cache.Histogram
	}

	// Command Palette (Ctrl+K), Right-Click Context Menu, Fine-Zoom Popover, Histogram Channel & Save Sheet state
	paletteQuery            string
	palettePrevQuery        string
	paletteSelected         int
	recordingShortcut       app.ShortcutID
	shortcutFilter          string
	shortcutAliasesExpanded bool
	settingsLangDropOpen    bool
	settingsArcEncDropOpen  bool
	scrollUndoKey           string
	scrollUndoAt            time.Time
	ctxMenuOpen             bool
	zoom                    ZoomUIState
	histChannel             uint8 // 0=All(RGB+Luma), 1=Luma, 2=R, 3=G, 4=B
	savePrompt              savePromptMode
	pendingSwitchAction     func()
	pendingOpenPaths        []string
	queuedOpenPaths         []string
	openChoiceRemember      bool

	// Daily-driver modals, Gallery Grid, Slideshow & Output Resize UI state
	renameOpen        bool
	renameTargetPath  string
	renameDraft       string
	renameExt         string
	renameErr         string
	renameInputHandle myui.Handle
	archivePwdOpen    bool
	archivePwdPath    string
	archivePwdEntry   string
	archivePwdDraft   string
	archivePwdErr     string
	archivePwdReveal  bool
	archivePwdHandle  myui.Handle
	archivePwdLastErr string

	archiveEngineName    string
	archiveEngineChecked time.Time
	archiveCLIDraft      string
	archiveCLIDraftInit  bool
	archiveCLIErr        string

	confirmDeleteOpen bool
	confirmPermDelete bool
	confirmDeletePath string
	wallpaper         WallpaperModalState
	deletingPaths     sync.Map
	scrubberDragging  bool
	animHUD           AnimHUDState
	galleryQuery      string
	gallerySource     string
	galleryList       *app.Playlist
	gallerySelected   int
	galleryPage       int
	galleryScrollNeed bool
	galleryScroll     myui.ScrollState
	galleryScrollGen  uint32
	galleryCancelKey  struct {
		valid       bool
		startRow    int
		endRow      int
		firstVisible int
		endVisible   int
		filterGen    uint64
		page        int
		query       string
		playlistGen uint64
		cols        int
		curPath     string
	}
	paletteScrollNeed bool
	slideshowLastTick time.Time
	saveStripEXIF     bool
	saveInFlight      atomic.Bool
	saveWG            sync.WaitGroup
	saveFinishMu      sync.Mutex
	pendingSaveFinish func()
	lastWasEncArchive bool
	archiveEngineBusy atomic.Bool
	resizeWDraft      string
	resizeHDraft      string
	resizeWFocused    bool
	resizeHFocused    bool
	resizeLastW       int
	resizeLastH       int
	resizeLastWStr    string
	resizeLastHStr    string
	resizeLockAspect  bool
	animEditNotedPath string

	CompareHoldActive    bool
	CompareFlickerActive bool
	origPillPressed      bool

	// Per-frame accessibility, material telemetry & custom accent draft plus reusable shader uniforms
	sysReduceTrans     bool
	sysIncContrast     bool
	telemetry          MaterialTelemetry
	accentHexDraft     string
	uiScaleDraft       string
	uiScaleFocused     bool
	uiScaleScrollNeed  bool
	lastAppliedUIScale float32
	acrylicVals        *uiShaderValues
	acrylicFallback    atomic.Bool
	viewFrames         uint32
	gpuWarmState       atomic.Uint32 // 0=cold, 1=compiling AST async, 2=ready for 1x1 GPU warmup, 3=warmed
	fileAssocCached    bool
	fileAssocValid     bool
	fileAssocBusy      atomic.Bool
	shellThumbValid    bool
	shellThumbAvail    bool
	shellThumbCached   bool
	shellThumbBusy     atomic.Bool
	thumbAlphaCache    map[string]thumbAlphaEntry

	// Pending toast messages sent from async export/clipboard workers to display on main UI thread
	toastMu       sync.Mutex
	pendingToasts []myui.Toast

	// Software update state in Settings -> About (automatic checks strictly opt-in, default OFF)
	updateMu             sync.Mutex
	updateChecking       bool
	updateChecked        bool
	updateManualCheck    bool
	updateInfo           platform.UpdateInfo
	updateErr            string
	updateDownloading    bool
	updateDownBytes      int64
	updateTotalBytes     int64
	updateCancel         context.CancelFunc
	updateDownloadedPath string
	updateDownloadErr    string
	updateReplaceErr     string
	updateAutoScheduled  bool
	copiedToastID        string
	copiedToastAt        time.Time

	// Memoized theme/accent sync state (only recomputes palette/theme when inputs change)
	themeSyncKey   themeSyncKey
	themeSyncValid bool
	themeSyncCount uint64

	// Dynamic interactive gesture tracking + settle timer for fast bilinear resampling during motion
	lastFrameNow            time.Time
	gestureUntil            time.Time
	lastWinW                float32
	lastWinH                float32
	interactiveFastResample bool
	wasWindowHidden         bool
	wasHasImage             bool
	wasGalleryOpen          bool
	lastThumbCap            int
	lastThumbBytes          int64
	thumbLowResource        bool
	thumbForegroundBusy     bool
	settleWakeScheduled     bool
	osHidden                atomic.Bool
	wantHiddenTrim          atomic.Bool
	wantIdleTrim            atomic.Bool
	wantGPUTrim             atomic.Bool
	wantGalleryEnterTrim    atomic.Bool
	lastFolderKey           string
	idleMemMu               sync.Mutex
	idleMemTimer            *time.Timer
	lastOSFreeNano          atomic.Int64

	// HDR FP16 swapchain SDR cooldown (reclaims FP16 VRAM after staying on SDR for hdrFloatCooldown)
	floatCanvasActive      bool
	sdrSince               time.Time
	wantDisableFloatCanvas bool
	lastGPUGen             uint64

	// Off-UI-thread preparation caches for HDR ProofBitmap & zoomed SVG rasterization
	asyncPrepMu            sync.Mutex
	proofReadyAsset        *decoder.Asset
	proofInFlightAsset     *decoder.Asset
	svgRasterAsset         *decoder.Asset
	svgRasterSide          int
	svgRasterBmp           *myui.Bitmap
	svgRasterInFlightAsset *decoder.Asset
	svgRasterInFlightSide  int
	deferredDispose        []*myui.Bitmap
	asyncOffloadForce      bool // test hook to exercise async offload even with fake hosts

	// Synchronized anti-jitter sidebar transition state
	drawerAnimating    bool
	stableStageW       float32
	restingStageW      float32
	lastOpenDrawerMode app.Mode
	lastOpenCropActive bool

	drawImageHook func(p *myui.Painter, dst myui.Rect, asset *decoder.Asset)
}

const (
	stageTransitionDuration     = 180 * time.Millisecond
	interactiveSettleDelay      = 70 * time.Millisecond
	hdrFloatCooldown            = 20 * time.Second
	mipOversampleBias           = 1.02
	fitProxyUpscalePromoteRatio = 1.08
	thumbCapDefault             = 112
	thumbCapGallery             = 144
	thumbCapHidden              = 48
	thumbCapDefaultLow          = 48
	thumbCapGalleryLow          = 96
	thumbCapHiddenLow           = 16
	thumbBytesDefault           = int64(32 << 20)
	thumbBytesGallery           = int64(64 << 20)
	thumbBytesHidden            = int64(12 << 20)
	thumbBytesDefaultLow        = int64(16 << 20)
	thumbBytesGalleryLow        = int64(24 << 20)
	thumbBytesHiddenLow         = int64(8 << 20)
	idleMemorySettleDelay       = 3500 * time.Millisecond
	idleOSFreeMinInterval       = 3 * time.Second
	idleOSFreeMinDeadBytes      = 24 << 20
	scrollUndoCoalesceWindow    = 400 * time.Millisecond
)

func (a *AppUI) eventNow(evTime time.Time) time.Time {
	if !evTime.IsZero() {
		return evTime
	}
	if !a.lastFrameNow.IsZero() {
		return a.lastFrameNow
	}
	return time.Now()
}

func (a *AppUI) noteInteractiveGesture(evTime time.Time) {
	now := a.eventNow(evTime)
	until := now.Add(interactiveSettleDelay)
	if until.After(a.gestureUntil) {
		a.gestureUntil = until
	}
}

func (a *AppUI) isNonPanDragActive() bool {
	return a.zoom.scrubbing ||
		a.zoom.dialDragging ||
		a.activeSliderDrag != "" ||
		a.adjustUI.curveDragKnot >= 0 ||
		a.dial.dragging ||
		a.cropDrag.handle != "" ||
		a.minimap.dragging ||
		a.scrubberDragging ||
		a.wallpaper.dragging
}

func (a *AppUI) isStagePanning() bool {
	return a.stage.panning || a.pixelInsp.panning
}

func (a *AppUI) isContinuousDragActive() bool {
	return a.isStagePanning() || a.isNonPanDragActive()
}

func (a *AppUI) isContinuousGestureActive() bool {
	return a.interactiveFastResample
}

func (a *AppUI) updateInteractiveGesture(c *myui.Context, winW, winH float32, drawerAnimating bool) {
	now := c.Now()
	if a.lastWinW > 0 && a.lastWinH > 0 &&
		(math.Abs(float64(winW-a.lastWinW)) > 0.5 || math.Abs(float64(winH-a.lastWinH)) > 0.5) {
		a.noteInteractiveGesture(now)
	}
	a.lastWinW = winW
	a.lastWinH = winH

	active := a.isContinuousDragActive() || drawerAnimating
	if !a.gestureUntil.IsZero() {
		rem := a.gestureUntil.Sub(now)
		if rem > 0 {
			active = true
			c.After(rem)
		} else {
			a.gestureUntil = time.Time{}
		}
	}
	a.interactiveFastResample = active
}

func (a *AppUI) updateHDRFloatCooldown(c *myui.Context, entryState cache.EntryState, curAsset *decoder.Asset) {
	if !a.floatCanvasActive {
		a.sdrSince = time.Time{}
		a.wantDisableFloatCanvas = false
		return
	}
	if curAsset != nil && curAsset.IsHDR() {
		a.sdrSince = time.Time{}
		a.wantDisableFloatCanvas = false
		return
	}
	// Do not start or advance the SDR cooldown while the next photo is still decoding.
	if a.State.HasImage() && curAsset == nil && entryState == cache.StateLoading {
		return
	}
	now := c.Now()
	if a.sdrSince.IsZero() {
		a.sdrSince = now
		c.After(hdrFloatCooldown)
		return
	}
	elapsed := now.Sub(a.sdrSince)
	if elapsed >= hdrFloatCooldown {
		a.wantDisableFloatCanvas = true
		return
	}
	c.After(hdrFloatCooldown - elapsed)
}

func tryDisableFloatCanvas(target any) (supported bool, disabled bool) {
	if target == nil {
		return false, false
	}
	switch dc := target.(type) {
	case interface{ DisableFloatCanvas() bool }:
		return true, dc.DisableFloatCanvas()
	case interface{ DisableFloatCanvas() }:
		dc.DisableFloatCanvas()
		return true, true
	default:
		return false, false
	}
}

func gpuGenerationOf(target any) uint64 {
	if target == nil {
		return 0
	}
	if g, ok := target.(interface{ GPUGeneration() uint64 }); ok {
		return g.GPUGeneration()
	}
	return 0
}

// handleGPUGeneration detects GPU device resets / TDR / sleep-wake / RDP software fallback
// via mygo's monotonically increasing GPUGeneration counter. Because DropOnUpload releases CPU
// pixels after first upload, a fresh GPU renderer needs cached assets re-decoded from disk
// and HDR FP16 / display ICC state reset back to SDR defaults.
func (a *AppUI) handleGPUGeneration(gen uint64) bool {
	if gen == 0 {
		return false
	}
	if a.lastGPUGen == 0 {
		a.lastGPUGen = gen
		return false
	}
	if gen == a.lastGPUGen {
		return false
	}
	a.lastGPUGen = gen
	a.floatCanvasActive = false
	a.sdrSince = time.Time{}
	a.wantDisableFloatCanvas = false
	radiance.SetFloatSwapChainActive(false)
	a.stage.drawnFrames = 0
	a.clearGraderAssetRefs()
	a.clearStageAsyncCaches()
	if a.thumbStore != nil {
		a.thumbStore.ResetGPU()
	}
	if a.State != nil {
		if a.State.Cache != nil {
			a.State.Cache.Clear()
			a.State.Cache.DrainEvicted()
		}
		if a.State.Compare.Active {
			for _, sl := range a.State.CompareActiveSlots() {
				if p := a.State.CompareSlotRef(sl).Path; p != "" {
					a.State.Cache.Invalidate(p)
				}
			}
			a.State.ReloadCurrentFile()
			a.State.RestorePrefetch()
			if a.State.OnFileReloaded != nil {
				seen := make(map[string]bool, 4)
				for _, sl := range a.State.CompareActiveSlots() {
					if p := a.State.CompareSlotRef(sl).Path; p != "" {
						k := platform.PathKey(p)
						if !seen[k] {
							seen[k] = true
							a.State.OnFileReloaded(p)
						}
					}
				}
			}
		} else {
			a.State.ReloadCurrentFile()
		}
	}
	return true
}

func disposeBitmapIfSupported(bmp *myui.Bitmap) {
	if bmp == nil {
		return
	}
	if d, ok := any(bmp).(interface{ Dispose() }); ok {
		d.Dispose()
	}
}

func armDropOnUploadIfSupported(bmp *myui.Bitmap) {
	if bmp == nil {
		return
	}
	if bw, bh := bmp.Size(); bw*bh <= 256*256 {
		return
	}
	if d, ok := any(bmp).(interface{ DropOnUpload() }); ok {
		d.DropOnUpload()
	}
}

func (a *AppUI) clearGraderAssetRefs() {
	if a.grader != nil {
		a.grader.ClearAssetRefs()
	}
	if a.compareGrader != nil {
		a.compareGrader.ClearAssetRefs()
	}
}

func (a *AppUI) deferDisposeBitmaps(bmps ...*myui.Bitmap) {
	if len(bmps) == 0 {
		return
	}
	a.asyncPrepMu.Lock()
	for _, b := range bmps {
		if b != nil {
			a.deferredDispose = append(a.deferredDispose, b)
		}
	}
	a.asyncPrepMu.Unlock()
}

func (a *AppUI) drainDeferredDisposals() {
	a.asyncPrepMu.Lock()
	batch := a.deferredDispose
	a.deferredDispose = nil
	a.asyncPrepMu.Unlock()
	if len(a.annotateUI.retiredBmps) > 0 {
		batch = append(batch, a.annotateUI.retiredBmps...)
		a.annotateUI.retiredBmps = nil
	}
	for _, bmp := range batch {
		disposeBitmapIfSupported(bmp)
	}
}

func (a *AppUI) clearStageAsyncCaches() {
	a.asyncPrepMu.Lock()
	oldSVG := a.svgRasterBmp
	deferred := a.deferredDispose
	a.proofReadyAsset = nil
	a.proofInFlightAsset = nil
	a.svgRasterAsset = nil
	a.svgRasterSide = 0
	a.svgRasterBmp = nil
	a.svgRasterInFlightAsset = nil
	a.svgRasterInFlightSide = 0
	a.deferredDispose = nil
	a.asyncPrepMu.Unlock()
	disposeBitmapIfSupported(oldSVG)
	for _, bmp := range deferred {
		disposeBitmapIfSupported(bmp)
	}
}

func tryTrimGPU(target any) {
	if target == nil {
		return
	}
	if t, ok := target.(interface{ TrimGPU() }); ok {
		t.TrimGPU()
	}
}

// committedHeapBytesFromSamples sums the zero-STW runtime/metrics heap classes that
// match (runtime.MemStats.HeapSys - runtime.MemStats.HeapReleased) 1:1 without a STW pause:
//   - /memory/classes/heap/objects:bytes  (live + not-yet-GC'd dead heap objects)
//   - /memory/classes/heap/unused:bytes   (span fragmentation / unused heap memory)
//   - /memory/classes/heap/free:bytes     (free spans not yet scavenged back to the OS)
func committedHeapBytesFromSamples(samples []metrics.Sample) (uint64, bool) {
	var total uint64
	valid := false
	for _, s := range samples {
		if s.Value.Kind() != metrics.KindUint64 {
			continue
		}
		total += s.Value.Uint64()
		valid = true
	}
	return total, valid
}

func readCommittedHeapBytes() (uint64, bool) {
	samples := [3]metrics.Sample{
		{Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/memory/classes/heap/unused:bytes"},
		{Name: "/memory/classes/heap/free:bytes"},
	}
	metrics.Read(samples[:])
	return committedHeapBytesFromSamples(samples[:])
}

func (a *AppUI) triggerIdleMemoryReturn(force bool) {
	now := time.Now().UnixNano()
	prev := a.lastOSFreeNano.Load()
	if !force && now-prev < int64(idleOSFreeMinInterval) {
		return
	}
	if !a.lastOSFreeNano.CompareAndSwap(prev, now) {
		return
	}
	go func() {
		if !force {
			// Zero-STW heap query via runtime/metrics (1:1 equivalent to
			// runtime.MemStats.HeapSys - runtime.MemStats.HeapReleased without STW pause).
			if committed, ok := readCommittedHeapBytes(); ok && committed <= idleOSFreeMinDeadBytes*2 {
				return
			}
		}
		debug.FreeOSMemory()
	}()
}

func (a *AppUI) armIdleMemorySettle() {
	if a == nil || a.State == nil || a.State.Host == nil {
		return
	}
	a.idleMemMu.Lock()
	if a.idleMemTimer != nil {
		a.idleMemTimer.Reset(idleMemorySettleDelay)
	} else {
		a.idleMemTimer = time.AfterFunc(idleMemorySettleDelay, func() {
			a.wantIdleTrim.Store(true)
			if a.State != nil && a.State.Host != nil {
				a.State.Host.Update(func() {})
			} else {
				a.triggerIdleMemoryReturn(false)
			}
		})
	}
	a.idleMemMu.Unlock()
}

func (a *AppUI) stopIdleMemorySettle() {
	if a == nil {
		return
	}
	a.idleMemMu.Lock()
	if a.idleMemTimer != nil {
		a.idleMemTimer.Stop()
	}
	a.idleMemMu.Unlock()
}

func thumbnailCapacity(low, gallery, hidden bool) int {
	if low {
		switch {
		case hidden:
			return thumbCapHiddenLow
		case gallery:
			return thumbCapGalleryLow
		default:
			return thumbCapDefaultLow
		}
	}
	if hidden {
		return thumbCapHidden
	}
	if gallery {
		return thumbCapGallery
	}
	return thumbCapDefault
}

func thumbnailMaxBytes(low, gallery, hidden bool) int64 {
	if low {
		switch {
		case hidden:
			return thumbBytesHiddenLow
		case gallery:
			return thumbBytesGalleryLow
		default:
			return thumbBytesDefaultLow
		}
	}
	if hidden {
		return thumbBytesHidden
	}
	if gallery {
		return thumbBytesGallery
	}
	return thumbBytesDefault
}

func (a *AppUI) syncThumbnailCapacity(hidden bool) {
	if !a.State.GalleryOpen && a.galleryCancelKey.valid {
		a.State.StopGalleryScan()
		a.thumbStore.CancelOutside(nil)
		a.galleryCancelKey.valid = false
	}
	low := a.State.Settings.LowResourceMode
	if a.thumbLowResource != low {
		a.thumbStore.SetLowResourceMode(low)
		a.thumbLowResource = low
	}
	capacity := thumbnailCapacity(low, a.State.GalleryOpen, hidden)
	if capacity != a.lastThumbCap {
		a.thumbStore.SetMaxItems(capacity)
		a.lastThumbCap = capacity
	}
	maxBytes := thumbnailMaxBytes(low, a.State.GalleryOpen, hidden)
	if maxBytes != a.lastThumbBytes {
		a.thumbStore.SetMaxBytes(maxBytes)
		a.lastThumbBytes = maxBytes
	}
}

func (a *AppUI) onGalleryClosed() {
	a.State.StopGalleryScan()
	a.wantGalleryEnterTrim.Store(false)
	a.wantGPUTrim.Store(true)
}

func (a *AppUI) clearHistAndParadeRefs() {
	a.histCache.valid = false
	a.histCache.path = ""
	a.histCache.thumb = nil
	a.paradeCache.valid = false
	a.paradeCache.path = ""
	a.paradeCache.thumb = nil
	a.histMu.Lock()
	a.histAsync.pendingValid = false
	a.histAsync.pendingPath = ""
	a.histAsync.pendingThumb = nil
	a.histAsync.readyValid = false
	a.histAsync.readyPath = ""
	a.histAsync.readyThumb = nil
	a.histMu.Unlock()
}

func (a *AppUI) clearCompareGraderResources() {
	if a.compareGrader == nil {
		return
	}
	a.compareGrader.ClearAssetRefs()
	a.compareGrader.ClearLUTCache()
	a.compareGrader.ClearDisplayICCLUT()
	if a.displayLUTKeys != nil {
		delete(a.displayLUTKeys, a.compareGrader)
	}
}

func (a *AppUI) exitCompareCleanup(commitFocus bool) {
	if a == nil || a.State == nil {
		return
	}
	a.State.ExitCompare(commitFocus)
	a.compareUI.resetLoadingTimers()
	a.clearCompareGraderResources()
	if a.State.Cache != nil {
		a.State.Cache.SetPinnedPath("")
		a.State.Cache.TrimTo(a.State.Playlist.Current())
	}
	a.wantGPUTrim.Store(true)
}

// SetWindowHidden wires native OS minimize/hide/restore events so reclamation
// executes promptly even when the OS suspends rendering frames under SW_MINIMIZE.
func (a *AppUI) SetWindowHidden(hidden bool) {
	if a == nil {
		return
	}
	if hidden {
		a.osHidden.Store(true)
		a.wantHiddenTrim.Store(true)
		if a.State != nil {
			a.State.SetBackgroundPaused(true)
		}
		if a.metaStore != nil {
			a.metaStore.CancelInFlight()
		}
		if a.State != nil && a.State.Host != nil {
			a.State.Host.Update(func() {})
		}
		return
	}
	wasHidden := a.osHidden.Swap(false)
	a.wantHiddenTrim.Store(false)
	if a.State != nil {
		a.State.SetBackgroundPaused(false)
	}
	if wasHidden && a.State != nil && a.State.Host != nil {
		a.State.Host.Update(func() {})
	}
}

// ReleaseResources releases per-window GPU caches, bitmaps, and global map entries on window teardown.
func (a *AppUI) ReleaseResources() {
	if a == nil {
		return
	}
	a.stopIdleMemorySettle()
	if a.State != nil {
		a.State.StopGalleryScan()
	}
	a.releasePresetThumbCaches()
	a.releaseCustomPresetThumbCaches()
	a.releaseEditExtra()
	annotateExtraMap.Delete(a)
	if value, ok := saveModalExtraMap.LoadAndDelete(a); ok {
		sx := value.(*saveModalExtraState)
		sx.estMu.Lock()
		sx.estGen++
		sx.estMu.Unlock()
	}
	a.releaseWave2BState()
	a.clearHistAndParadeRefs()
	a.clearPixelInspectorSource()
	a.disposeLoupeBitmap()
	a.clearStageAsyncCaches()
	a.clearGraderAssetRefs()
	a.clearAllGraderDisplayICCLUTs()
	if a.grader != nil {
		a.grader.ClearLUTCache()
	}
	if a.compareGrader != nil {
		a.compareGrader.ClearLUTCache()
	}
	a.drainDeferredDisposals()
}

func (a *AppUI) trimCacheToActive(c *myui.Context, shrinkThumbs bool) {
	a.trimCacheToActiveMode(c, shrinkThumbs, shrinkThumbs)
}

func (a *AppUI) trimCacheToActiveMode(c *myui.Context, shrinkStage, shrinkThumbs bool) {
	trulyHidden := a.osHidden.Load() || (c != nil && c.WindowHidden()) || c == nil
	demoteAny := shrinkStage && !a.isEditingMode() &&
		((a.State != nil && a.State.GalleryOpen && !shrinkThumbs) ||
			(a.State != nil && a.State.Settings.LowResourceMode && trulyHidden))

	if a.State != nil && a.State.Cache != nil {
		if a.State.Compare.Active {
			keepPrimary := a.State.CompareFocusedPath()
			keepPinned := a.State.CompareOtherPath()
			if keepPrimary == "" {
				keepPrimary = keepPinned
				keepPinned = ""
			}
			if shrinkStage && !a.isEditingMode() {
				maxSide := a.State.FitProxyMaxSide()
				for _, slot := range a.State.CompareActiveSlots() {
					if a.State.CompareSlotRef(slot).Viewport.FitMode || demoteAny {
						if _, asset, _ := a.State.CompareAsset(slot); asset != nil {
							if !asset.IsFitProxy() {
								asset.DemoteToFitProxy(maxSide)
							} else if asset.Bitmap != nil && asset.SVG == nil {
								asset.MarkDisplayed()
							}
						}
					}
				}
			}
			a.State.Cache.SetPinnedPath(keepPinned)
			if shrinkThumbs {
				a.State.Cache.TrimToIdle(keepPrimary, true)
			} else {
				a.State.Cache.TrimTo(keepPrimary)
			}
			a.State.Cache.DrainEvicted()
			a.clearGraderAssetRefs()
		} else {
			if shrinkStage && !a.isEditingMode() && (a.State.Viewport.FitMode || demoteAny) {
				if _, curAsset, _ := a.State.CurrentAsset(); curAsset != nil {
					if !curAsset.IsFitProxy() {
						curAsset.DemoteToFitProxy(a.State.FitProxyMaxSide())
					} else if curAsset.Bitmap != nil && curAsset.SVG == nil {
						curAsset.MarkDisplayed()
					}
				}
			}
			if shrinkThumbs {
				a.State.Cache.TrimToIdle(a.State.Playlist.Current(), true)
			} else {
				a.State.Cache.TrimTo(a.State.Playlist.Current())
			}
			a.State.Cache.DrainEvicted()
			a.clearGraderAssetRefs()
			a.clearCompareGraderResources()
		}
	}
	if shrinkStage {
		decoder.ClearPreparedRAWCache()
		a.clearStageAsyncCaches()
		a.clearHistAndParadeRefs()
		if !a.isEditingMode() || shrinkThumbs {
			a.releasePresetThumbCaches()
			a.releaseCustomPresetThumbCaches()
		}
		if (!a.isEditingMode() && !a.Recipe.HasLUTEdits()) && a.grader != nil {
			a.grader.ClearLUTCache()
		}
		if !a.pixelInsp.active {
			a.clearPixelInspectorSource()
		} else if shrinkThumbs {
			a.releasePixelInspectorBuffers()
		}
		a.drainDeferredDisposals()
	}
	if shrinkThumbs {
		if a.metaStore != nil {
			a.metaStore.CancelInFlight()
		}
		if a.thumbStore != nil {
			a.syncThumbnailCapacity(true)
			a.thumbStore.DrainDisposed()
		}
	}
	tryTrimGPU(c)
	a.stopIdleMemorySettle()
	a.triggerIdleMemoryReturn(shrinkThumbs)
}

func folderKeyForPath(path string) string {
	if path == "" {
		return ""
	}
	if archive.IsVirtualPath(path) {
		return platform.PathKey(archive.ContainerPath(path))
	}
	return platform.PathKey(filepath.Dir(path))
}

func (a *AppUI) warmProofBitmapAsync(asset *decoder.Asset, shrink float64) {
	if asset == nil || !asset.IsHDR() || asset.GainMap != nil {
		return
	}
	host := a.State.Host
	a.asyncPrepMu.Lock()
	if a.proofReadyAsset == asset || a.proofInFlightAsset == asset {
		a.asyncPrepMu.Unlock()
		return
	}
	a.proofInFlightAsset = asset
	a.asyncPrepMu.Unlock()

	go func() {
		_ = asset.ProofBitmap(shrink)
		a.asyncPrepMu.Lock()
		if a.proofInFlightAsset == asset {
			a.proofInFlightAsset = nil
			a.proofReadyAsset = asset
		}
		a.asyncPrepMu.Unlock()
		if host != nil {
			host.Update(func() {})
		}
	}()
}

func (a *AppUI) asyncSVGRasterBitmap(asset *decoder.Asset, shrink float64) *myui.Bitmap {
	if asset == nil || asset.SVG == nil || asset.Bitmap == nil || shrink <= 0 {
		if asset != nil {
			return asset.Bitmap
		}
		return nil
	}
	side := max(asset.Width, asset.Height)
	if side <= 0 {
		return asset.Bitmap
	}
	target := float64(side) / shrink
	bw, bh := asset.Bitmap.Size()
	if target <= float64(max(bw, bh)) {
		return asset.Bitmap
	}
	scale := math.Exp2(math.Ceil(math.Log2(target/float64(side))*2) / 2)
	scale = min(scale, 8192/float64(side), math.Sqrt((24<<20)/(float64(asset.Width)*float64(asset.Height))))
	w := max(1, int(math.Ceil(float64(asset.Width)*scale)))
	h := max(1, int(math.Ceil(float64(asset.Height)*scale)))
	wantSide := max(w, h)

	a.asyncPrepMu.Lock()
	if a.svgRasterAsset == asset && a.svgRasterSide == wantSide && a.svgRasterBmp != nil {
		bmp := a.svgRasterBmp
		a.asyncPrepMu.Unlock()
		return bmp
	}
	fallback := asset.Bitmap
	if a.svgRasterAsset == asset && a.svgRasterBmp != nil {
		fallback = a.svgRasterBmp
	}
	shouldStart := a.svgRasterInFlightAsset != asset || a.svgRasterInFlightSide != wantSide
	if shouldStart {
		a.svgRasterInFlightAsset = asset
		a.svgRasterInFlightSide = wantSide
	}
	a.asyncPrepMu.Unlock()

	if shouldStart {
		host := a.State.Host
		svgDoc := asset.SVG
		go func() {
			img := svgDoc.Image(w, h, color.White)
			bmp := myui.NewBitmap(img)
			armDropOnUploadIfSupported(bmp)
			var dropNew *myui.Bitmap
			a.asyncPrepMu.Lock()
			if a.svgRasterInFlightAsset == asset && a.svgRasterInFlightSide == wantSide {
				if a.svgRasterBmp != nil {
					// Defer disposal of previously published SVG bitmap to the UI thread
					// so an in-flight scene frame never sees a disposed texture (zero flash).
					a.deferredDispose = append(a.deferredDispose, a.svgRasterBmp)
				}
				a.svgRasterAsset = asset
				a.svgRasterSide = wantSide
				a.svgRasterBmp = bmp
				a.svgRasterInFlightAsset = nil
				a.svgRasterInFlightSide = 0
			} else {
				dropNew = bmp
			}
			a.asyncPrepMu.Unlock()
			disposeBitmapIfSupported(dropNew)
			if dropNew == nil && host != nil {
				host.Update(func() {})
			}
		}()
	}
	return fallback
}

// effectiveLayoutStageW returns a steady width for discrete responsive breakpoints
// (filmstrip count, bottom metadata visibility, zoom slider width, compact dock labels)
// so opening/closing the right sidebar never triggers mid-animation layout pops or flickering.
func (a *AppUI) effectiveLayoutStageW(stageW float32) float32 {
	if a.drawerAnimating && a.stableStageW > 0 {
		return a.stableStageW
	}
	return stageW
}

var (
	startupShadersOnce     sync.Once
	startupShadersDone     = make(chan struct{})
	acrylicCompiledCheckFn = acrylicShaderCompiled
)

// PrecompileStartupShaders kicks off concurrent shader initialization for the two lightweight
// Frame-1 shaders (Fluent 2 acrylic & viewer presentation) on background goroutines and closes
// startupShadersDone immediately when done (zero polling on precompiled DXBC hits).
func PrecompileStartupShaders() {
	startupShadersOnce.Do(func() {
		go func() {
			var wg sync.WaitGroup
			wg.Add(2)
			go func() {
				defer wg.Done()
				ensureAcrylicShader()
			}()
			go func() {
				defer wg.Done()
				editor.PrecompilePresentShader()
			}()
			wg.Wait()
			close(startupShadersDone)
		}()
	})
}

// waitForStartupShaders waits on startupShadersDone without fixed 10ms polling loops;
// returns immediately when precompiled DXBC or Kage shaders are already compiled.
func waitForStartupShaders(timeout time.Duration) bool {
	PrecompileStartupShaders()
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	select {
	case <-startupShadersDone:
	default:
		timer := time.NewTimer(timeout)
		select {
		case <-startupShadersDone:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-timer.C:
			return acrylicCompiledCheckFn()
		}
	}
	if acrylicCompiledCheckFn() {
		return true
	}
	// Rare fallback when precompiled DXBC missed and an async HLSL compiler is still finishing.
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	tick := time.NewTicker(4 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-timer.C:
			return acrylicCompiledCheckFn()
		case <-tick.C:
			if acrylicCompiledCheckFn() {
				return true
			}
		}
	}
}

// NewAppUI creates a new root UI controller bound to state.
func NewAppUI(state *app.State) *AppUI {
	a := &AppUI{
		State:           state,
		theme:           DarkroomTheme(),
		Recipe:          editor.NewRecipe(),
		grader:          editor.NewGPUGrader(),
		compareGrader:   editor.NewGPUGrader(),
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
	a.lastThumbCap = thumbnailCapacity(state.Settings.LowResourceMode, state.GalleryOpen, false)
	a.thumbStore = cache.NewThumbStore(a.lastThumbCap, notify)
	a.syncThumbnailCapacity(false)
	a.thumbStore.SkipBackground = func(p string) bool {
		return !archive.IsVirtualPath(p) && platform.IsCloudPlaceholder(p)
	}
	// 云端占位文件回退：从云端加载轻量缩略图占位，虚拟归档路径直接跳过。
	a.thumbStore.CloudThumbnail = func(ctx context.Context, p string, maxSide int) (*image.NRGBA, error) {
		if archive.IsVirtualPath(p) {
			return nil, nil
		}
		return platform.CloudPlaceholderThumbnail(ctx, p, maxSide)
	}

	a.drawImageHook = func(p *myui.Painter, dst myui.Rect, asset *decoder.Asset) {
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
		dpi := float64(safePixelScale(p.Scale()))
		logicalMipShrink := computeLogicalMipShrink(asset.Width, asset.Height, dst, dpi, crop, a.State.Viewport.Rotation90)
		displayMipShrink := computeDisplayMipShrink(asset, dst, dpi, crop, a.State.Viewport.Rotation90)
		if fitProxyNeedsFullRes(asset, a.State.Viewport, dst, dpi, crop, a.isEditingMode(), a.pixelInsp.active) {
			a.requestDisplayPixels(p, asset.Path, a.isEditingMode() || a.pixelInsp.active)
		}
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
					a.floatCanvasActive = true
					a.sdrSince = time.Time{}
					a.wantDisableFloatCanvas = false
					// Once FP16 scRGB swap chain is active, DWM manages display gamut — target scRGB for SDR ICC.
					// Only invalidate cached SDR neighbors (never re-decoding the active HDR asset itself!).
					radiance.SetFloatSwapChainActive(true)
					if prevActiveICC && !radiance.HasActiveDisplayICC() && a.State.Host != nil {
						a.State.Host.Update(func() {
							if _, current, _ := a.State.CurrentAsset(); current != nil && current.IsHDR() {
								a.State.ReloadSDRCache()
							} else {
								a.State.ReloadColorManagedImages()
							}
						})
					}
				}
			}
		}
		var sel graderInputSelection
		canAsync := a.State.Host != nil && (a.shellExtras() != nil || a.asyncOffloadForce)
		needsProof := !fpCanvas && asset.IsHDR() && asset.GainMap == nil && rec.HasColorEdits() && !a.CompareHoldActive && p.Accelerated()
		if canAsync && needsProof {
			a.asyncPrepMu.Lock()
			proofReady := a.proofReadyAsset == asset
			a.asyncPrepMu.Unlock()
			if !proofReady {
				a.warmProofBitmapAsync(asset, logicalMipShrink)
				sel.bmp = asset.DisplayBitmap(displayMipShrink)
			} else {
				sel = selectGraderInput(asset, rec, p.Accelerated(), fpCanvas, hdrDisplay, a.CompareHoldActive, logicalMipShrink, displayMipShrink)
			}
		} else if canAsync && asset.SVG != nil && displayMipShrink > 0 {
			sel.bmp = a.asyncSVGRasterBitmap(asset, displayMipShrink)
		} else {
			sel = selectGraderInput(asset, rec, p.Accelerated(), fpCanvas, hdrDisplay, a.CompareHoldActive, logicalMipShrink, displayMipShrink)
		}
		a.grader.FloatMode = sel.floatMode
		a.grader.HDRInput = sel.hdrInput
		a.grader.CICPPrimaries = sel.cicpPrimaries
		a.grader.CICPTransfer = sel.cicpTransfer
		a.grader.GainMap = sel.gainMap
		a.grader.DisplayHeadroom = computeDisplayHeadroom(p, hdrDisplay)
		a.syncGraderDisplayICCLUT(a.grader, asset, sel)
		// Engage fast bilinear resampling during interactive motion, while preserving exact
		// 1-tap crispness for Pixelated mode and snapped 1:1 physical panning.
		fastResample := a.interactiveFastResample &&
			!a.State.Viewport.Pixelated &&
			!(a.stage.panning && a.stage.snapDst && !a.isNonPanDragActive() && !a.drawerAnimating)
		a.grader.SetFastResample(fastResample)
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
		if asset.SVG == nil && p.Accelerated() && decoder.SupportsDropOnUpload(asset.Bitmap) {
			asset.MarkDisplayed()
		}
		if a.lastGPUGen == 0 {
			decoder.SyncGPUMaxTextureDim(p)
			if gen := gpuGenerationOf(p); gen != 0 {
				a.lastGPUGen = gen
			}
		}
	}
	a.Annotations.OnSnapshot = a.recordEditSnapshot

	state.RequestExternalOpen = a.guardUnsavedBeforeSwitch
	state.OnOpenTargets = a.requestOpenTargets
	state.OnEnterQuickEdit = func() {
		go editor.PrecompileShaders()
		a.Recipe.SplitCompare = false
		vpRot := ((state.Viewport.Rotation90 % 360) + 360) % 360
		if vpRot != a.editRotation90 || state.Viewport.FlipH != a.Recipe.FlipH || state.Viewport.FlipV != a.Recipe.FlipV {
			// Inherit non-zero Inspect preview rotation/flip seamlessly into Quick Edit
			// and record an undoable baseline snapshot so Ctrl+Z cleanly restores 0°/unflipped.
			a.recordEditSnapshot()
			a.editRotation90 = vpRot
			a.Recipe.FlipH = state.Viewport.FlipH
			a.Recipe.FlipV = state.Viewport.FlipV
			a.resizeWDraft = ""
			a.resizeHDraft = ""
		}
		state.Viewport.Rotation90 = a.editRotation90
		state.Viewport.FlipH = a.Recipe.FlipH
		state.Viewport.FlipV = a.Recipe.FlipV
		if _, ast, _ := state.CurrentAsset(); ast != nil {
			if ast.IsHDR() && ast.GainMap == nil && !a.floatCanvasActive {
				a.warmProofBitmapAsync(ast, 1.0)
			}
			if ast.AnimDecoder != nil {
				if p := ast.EnsurePlayer(); p != nil && p.Playing() {
					p.Pause()
				}
			}
		}
	}
	state.OnExitQuickEdit = func() {
		a.draft = nil
		a.wakeChrome()
		a.clearClipWarnings()
		state.Viewport.Rotation90 = a.editRotation90
		state.Viewport.FlipH = a.Recipe.FlipH
		state.Viewport.FlipV = a.Recipe.FlipV
		a.releasePresetThumbCaches()
		a.releaseCustomPresetThumbCaches()
		a.clearHistAndParadeRefs()
		if !a.Recipe.HasLUTEdits() && a.grader != nil {
			a.grader.ClearLUTCache()
		}
		a.wantGPUTrim.Store(true)
	}
	state.OnNavBoundary = nil
	state.OnFileReloaded = func(path string) {
		a.metaStore.Invalidate(path)
		a.thumbStore.Invalidate(path)
		a.invalidateThumbAlpha(path)
		a.invalidateEXIFExtra(path)
		a.stage.seededThumbPath = ""
		a.histCache.valid = false
		a.histCache.thumb = nil
		a.paradeCache.valid = false
		a.paradeCache.thumb = nil
		a.clearPixelInspectorSource()
		a.annotateUI.clearMosaicCache()
	}
	prevColorChanged := state.OnColorProfileChanged
	state.OnColorProfileChanged = func() {
		a.lastColorProfileGen = state.ColorProfileGen()
		if a.thumbStore != nil {
			a.thumbStore.Clear()
		}
		clear(a.thumbAlphaCache)
		a.stage.seededThumbPath = ""
		a.inspSpecCache.valid = false
		a.histCache.valid = false
		a.histCache.thumb = nil
		a.paradeCache.valid = false
		a.paradeCache.thumb = nil
		a.clearGraderAssetRefs()
		a.clearAllGraderDisplayICCLUTs()
		a.clearStageAsyncCaches()
		a.clearPixelInspectorSource()
		if prevColorChanged != nil {
			prevColorChanged()
		}
	}
	state.OnFilesRenamed = func(oldPath string, mapping map[string]string) {
		if err := a.renameDrafts(mapping); err != nil {
			a.pushToastError(a.tr().ToastSaveFailed + err.Error())
		}
		newPath, moved := mapping[platform.PathKey(oldPath)]
		if !moved {
			return
		}
		a.commitPendingCropIfActive()
		a.renamedActivePath = newPath
		a.metaStore.Invalidate(oldPath)
		a.thumbStore.Invalidate(oldPath)
		a.invalidateThumbAlpha(oldPath)
		a.invalidateEXIFExtra(oldPath)
		a.stage.seededThumbPath = ""
		a.histCache.valid = false
		a.histCache.thumb = nil
		a.paradeCache.valid = false
		a.paradeCache.thumb = nil
		a.clearPixelInspectorSource()
		a.annotateUI.clearMosaicCache()
	}

	prevReady := state.OnAssetReady
	state.OnAssetReady = func(path string) {
		a.armIdleMemorySettle()
		if prevReady != nil {
			prevReady(path)
		}
	}
	prevHook := state.OnImageChanged
	state.OnImageChanged = func(path string) {
		a.wheelPan = wheelPanAnimation{}
		if a.galleryList != state.Playlist {
			a.galleryList = nil
		}
		a.armIdleMemorySettle()
		a.scrubberDragging = false
		a.animHUD.expanded = false
		a.animHUD.lastHot = time.Time{}
		a.wakeChrome()
		if a.renamedActivePath != "" && platform.EqualPath(a.renamedActivePath, path) {
			a.renamedActivePath = ""
			// onActiveChanged resets the viewport. Keep the same edit and draft session.
			state.Viewport.Rotation90 = a.editRotation90
			state.Viewport.FlipH = a.Recipe.FlipH
			state.Viewport.FlipV = a.Recipe.FlipV
			a.histCache.valid = false
			a.annotateUI.clearMosaicCache()
			a.syncCropDraftFromRecipe()
			a.wasCropActive = state.Mode == app.ModeQuickEdit && state.CropActive
			if prevHook != nil {
				prevHook(path)
			}
			return
		}
		a.draft = nil
		a.renamedActivePath = ""
		a.zoom.closeAll()
		a.historyPopoverOpen = false
		a.cropUI.resetDrafts()
		a.annotateUI.FontPickerOpen = false
		a.annotateUI.FontSearchQuery = ""
		a.resetLiveEditState()
		a.clearPixelInspectorSource()
		a.histHoverValid = false
		a.paradeCache.valid = false
		a.paradeCache.thumb = nil
		if path != "" && !app.IsTempClipboardPath(path) {
			a.recordRecentAsync(path)
		}
		if path == "" || state.Mode == app.ModeAnnotate {
			a.clearClipWarnings()
		}
		if a.archivePwdOpen {
			if path == "" || !platform.EqualPath(archive.ContainerPath(path), a.archivePwdPath) {
				a.closeArchivePasswordModal()
			}
		}
		if a.wallpaper.open {
			if path == "" || !platform.EqualPath(path, a.wallpaper.targetPath) {
				a.closeWallpaperModal()
			}
		}
		wasEncArc := a.lastWasEncArchive
		a.lastWasEncArchive = state.Playlist.IsArchiveEncrypted()
		nextFolderKey := folderKeyForPath(path)
		folderChanged := a.lastFolderKey != "" && nextFolderKey != a.lastFolderKey
		a.lastFolderKey = nextFolderKey
		a.stage.seededThumbPath = ""
		if path == "" || folderChanged || (wasEncArc && !a.lastWasEncArchive) {
			a.thumbStore.Clear()
			a.metaStore.Clear()
			clear(a.thumbAlphaCache)
			clear(a.exifExtraCache)
		}
		a.wasCropActive = state.Mode == app.ModeQuickEdit && state.CropActive
		a.archivePwdLastErr = ""
		if prevHook != nil {
			prevHook(path)
		}
	}
	state.OnArchiveOpened = a.resumeArchive
	state.OnArchiveReloaded = func() {
		a.archivePwdLastErr = ""
		a.thumbStore.Clear()
		a.metaStore.Clear()
		clear(a.thumbAlphaCache)
	}
	state.OnArchivePasswordRequired = func(archivePath, entryPath string, wrongPassword bool) {
		a.openArchivePasswordModal(archivePath, entryPath, wrongPassword)
	}
	state.OnArchiveOpenError = func(err error) {
		switch {
		case errors.Is(err, archive.ErrBackendNotFound):
			a.pushToastError(a.tr().ToastArchiveBackendMiss)
		case errors.Is(err, archive.ErrNoImages):
			a.pushToastError(a.tr().ToastArchiveEmpty)
		default:
			a.pushToastError(a.tr().ToastArchiveOpenFailed)
		}
	}
	return a
}

// dismissTransientPopovers closes non-modal popovers/menus before opening a modal overlay.
func (a *AppUI) dismissTransientPopovers() {
	a.zoom.closeAll()
	a.historyPopoverOpen = false
	a.ctxMenuOpen = false
	a.settingsLangDropOpen = false
	a.settingsArcEncDropOpen = false
	a.annotateUI.FontPickerOpen = false
	a.annotateUI.FontSearchQuery = ""
	if ws := a.w2b(); ws != nil {
		ws.filterPopoverOpen = false
		ws.sortPopoverOpen = false
	}
}

// ToggleSettings opens or closes Settings using the same mutual-exclusion path as Ctrl+,.
func (a *AppUI) ToggleSettings() {
	a.setSettingsOpen(!a.State.SettingsOpen)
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
		a.settingsLangDropOpen = false
		a.settingsArcEncDropOpen = false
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
		a.palettePrevQuery = ""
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
func (a *AppUI) applyCrop() {
	if !a.hasPendingCrop() {
		return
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
}

// activeTargetPath returns the active image path, respecting Dual-Image Compare focus.
func (a *AppUI) activeTargetPath() string {
	if a == nil || a.State == nil {
		return ""
	}
	if a.State.Compare.Active {
		return a.State.CompareFocusedPath()
	}
	return a.State.Playlist.Current()
}

// activeAsset returns the decoded asset for the active image, respecting Dual-Image Compare focus.
func (a *AppUI) activeAsset() (cache.EntryState, *decoder.Asset, error) {
	if a == nil || a.State == nil {
		return cache.StateEmpty, nil, nil
	}
	if a.State.Compare.Active {
		return a.State.CompareAsset(a.State.Compare.Focus)
	}
	return a.State.CurrentAsset()
}

// activeViewport returns the active viewport (focused Compare slot when Compare is active, else main Viewport).
func (a *AppUI) activeViewport() *app.Viewport {
	if a == nil || a.State == nil {
		return nil
	}
	if a.State.Compare.Active {
		return &a.State.CompareFocusedSlot().Viewport
	}
	return &a.State.Viewport
}

// effectiveExportState returns the recipe, 90° rotation, and annotations to render for export/copy/print/wallpaper.
// In Dual-Image Compare it uses only the focused slot's preview orientation; in Inspect mode it honors
// the visible viewport rotation/flip consistently with Wallpaper Preview and Quick Edit inheritance.
func (a *AppUI) effectiveExportState() (editor.Recipe, int, []editor.Annotation) {
	if a.State.Compare.Active {
		rec := editor.NewRecipe()
		vp := a.activeViewport()
		if vp == nil {
			return rec, 0, nil
		}
		rec.FlipH = vp.FlipH
		rec.FlipV = vp.FlipV
		return rec, ((vp.Rotation90 % 360) + 360) % 360, nil
	}
	rec := a.Recipe
	rot := a.editRotation90
	anns := a.Annotations.Clone().Items
	if !a.isEditingMode() && !a.hasUnsavedEdits() {
		rot = ((a.State.Viewport.Rotation90 % 360) + 360) % 360
		rec.FlipH = a.State.Viewport.FlipH
		rec.FlipV = a.State.Viewport.FlipV
	}
	return rec, rot, anns
}

func (a *AppUI) rotateCW() {
	if a.State.Compare.Active && !a.isEditingMode() {
		a.State.CompareFocusedSlot().Viewport.RotateCW()
		return
	}
	a.State.Viewport.RotateCW()
	if !a.isEditingMode() {
		// In Inspect mode, rotation is strictly an ephemeral preview transform (never marks dirty or mutates Recipe).
		return
	}
	a.editRotation90 = a.State.Viewport.Rotation90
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
	if a.State.Compare.Active && !a.isEditingMode() {
		a.State.CompareFocusedSlot().Viewport.RotateCCW()
		return
	}
	a.State.Viewport.RotateCCW()
	if !a.isEditingMode() {
		// In Inspect mode, rotation is strictly an ephemeral preview transform (never marks dirty or mutates Recipe).
		return
	}
	a.editRotation90 = a.State.Viewport.Rotation90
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
	if a.State.Compare.Active && !a.isEditingMode() {
		a.State.CompareFocusedSlot().Viewport.ToggleFlipH()
		return
	}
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
	if a.State.Compare.Active && !a.isEditingMode() {
		a.State.CompareFocusedSlot().Viewport.ToggleFlipV()
		return
	}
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

func (a *AppUI) themeLabel(mode app.ThemeMode) string {
	tr := a.tr()
	switch mode {
	case app.ThemeDark:
		return tr.ThemeDark
	case app.ThemeLight:
		return tr.ThemeLight
	default:
		return tr.ThemeSystem
	}
}

func (a *AppUI) hasAnnotations() bool {
	return len(a.Annotations.Items) > 0
}

func (a *AppUI) clearEditHistory() {
	a.editUndo = nil
	a.editRedo = nil
	a.activeSliderDrag = ""
	a.scrollUndoKey = ""
	a.scrollUndoAt = time.Time{}
	a.historyPopoverOpen = false
}

func (a *AppUI) recordEditSnapshot() {
	a.scrollUndoKey = ""
	a.scrollUndoAt = time.Time{}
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

// recordScrollEditSnapshot coalesces rapid scroll-wheel nudges on the same edit control within 400ms
// into a single Undo snapshot so fine-stepping never exhausts the 64-step Undo history.
func (a *AppUI) recordScrollEditSnapshot(controlKey string, evTime time.Time) {
	now := a.eventNow(evTime)
	if controlKey != "" && a.scrollUndoKey == controlKey && !a.scrollUndoAt.IsZero() {
		if d := now.Sub(a.scrollUndoAt); d >= 0 && d <= scrollUndoCoalesceWindow {
			a.scrollUndoAt = now
			return
		}
	}
	a.recordEditSnapshot()
	a.scrollUndoKey = controlKey
	a.scrollUndoAt = now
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

func (a *AppUI) performUndo(_ *myui.Context) bool {
	a.scrollUndoKey = ""
	a.scrollUndoAt = time.Time{}
	a.commitPendingText()
	if a.State.Mode == app.ModeQuickEdit && a.State.CropActive &&
		(a.hasPendingCrop() || !a.Recipe.EffectiveCropBase().EqualApprox(a.Recipe.Crop)) {
		a.syncCropDraftFromRecipe()
		a.State.Viewport.Fit()
		return true
	}
	if a.State.Mode == app.ModeAnnotate && a.Annotations.Undo() {
		a.annotateUI.SelectedIdx = -1
		return true
	}
	if len(a.editUndo) > 0 {
		cur := a.currentEditSnapshot()
		a.editRedo = append(a.editRedo, cur)
		last := a.editUndo[len(a.editUndo)-1]
		a.editUndo = a.editUndo[:len(a.editUndo)-1]
		a.applyEditSnapshot(last)
		return true
	}
	if a.Annotations.Undo() {
		a.annotateUI.SelectedIdx = -1
		return true
	}
	return false
}

func (a *AppUI) performRedo(_ *myui.Context) bool {
	a.scrollUndoKey = ""
	a.scrollUndoAt = time.Time{}
	a.commitPendingText()
	if a.State.Mode == app.ModeAnnotate && a.Annotations.Redo() {
		a.annotateUI.SelectedIdx = -1
		return true
	}
	if len(a.editRedo) > 0 {
		cur := a.currentEditSnapshot()
		a.editUndo = append(a.editUndo, cur)
		next := a.editRedo[len(a.editRedo)-1]
		a.editRedo = a.editRedo[:len(a.editRedo)-1]
		a.applyEditSnapshot(next)
		return true
	}
	if a.Annotations.Redo() {
		a.annotateUI.SelectedIdx = -1
		return true
	}
	return false
}

func safePixelScale(s float32) float32 {
	if s <= 0 || math.IsNaN(float64(s)) || math.IsInf(float64(s), 0) {
		return 1.0
	}
	return max(s, 0.25)
}

func (a *AppUI) syncUIScale(c *myui.Context) {
	if a == nil || a.State == nil {
		return
	}
	target := a.State.Settings.EffectiveUIScale()
	if a.lastAppliedUIScale > 0 && math.Abs(float64(target-a.lastAppliedUIScale)) > 1e-4 && a.State.Viewport.DeviceScale > 0 {
		a.State.SyncDeviceScale(a.State.Viewport.DeviceScale * (target / a.lastAppliedUIScale))
	}
	a.lastAppliedUIScale = target
	if c != nil {
		c.SetZoom(target)
	}
}

func (a *AppUI) setUIScalePct(c *myui.Context, pct int) {
	if a == nil || a.State == nil {
		return
	}
	pct = app.ClampUIScale(pct)
	a.uiScaleDraft = strconv.Itoa(pct)
	if a.State.Settings.UIScale != pct {
		a.State.Settings.UIScale = pct
		a.State.PersistSettings()
		if a.State.SettingsOpen && a.State.SettingsCat == app.SettingsAppearance {
			a.uiScaleScrollNeed = true
		}
	}
	if c != nil {
		a.syncUIScale(c)
	}
}

func parseUIScaleInput(raw string) (int, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimSpace(strings.TrimSuffix(s, "%"))
	if s == "" {
		return 0, false
	}
	v, err := strconv.Atoi(s)
	if err != nil || v <= 0 {
		return 0, false
	}
	return app.ClampUIScale(v), true
}

// View is the root MyGo native GPU view builder invoked every frame.
func (a *AppUI) View(c *myui.Context) {
	prefs := c.Preferences()
	a.sysReduceTrans = prefs.ReduceTransparency
	a.sysIncContrast = prefs.HighContrast
	a.telemetry = MaterialTelemetry{}
	a.syncActiveAccent(c)
	c.SetTheme(a.theme)
	a.syncUIScale(c)

	// Enable OS IME strictly when a text field (Command Palette, Rename, Password, Gallery Search, or Text Annotation) takes focus;
	// keep IME disabled otherwise so single-key viewer shortcuts work seamlessly under Chinese IMEs!
	c.Root().InputMethod(c.FocusTakesText() || a.annotateUI.EditingText || a.renameOpen || a.archivePwdOpen)

	st := a.State
	st.ApplyPendingHydration()
	a.tickSlideshow(c)
	if a.isEditingMode() && st.Settings.AutoDrafts {
		a.prepareDraft()
		defer a.tickDraft(c)
	}

	st.Cache.DrainEvicted()
	if a.thumbStore != nil {
		a.thumbStore.DrainDisposed()
	}
	a.drainDeferredDisposals()
	gen := gpuGenerationOf(c)
	if gen == 0 && st.Host != nil {
		gen = gpuGenerationOf(st.Host)
	}
	a.handleGPUGeneration(gen)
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
		if st.Compare.Active {
			a.zoom.inspectOpen = false
		} else {
			a.zoom.compareOpen = false
		}
	} else {
		a.zoom.inspectOpen = false
		a.zoom.compareOpen = false
	}
	if st.Mode == app.ModeAnnotate {
		a.clearClipWarnings()
	}
	if a.pixelInsp.active && (!st.HasImage() || st.Mode != app.ModeInspect || st.Compare.Active) {
		a.setPixelInspectorActive(nil, false)
	}
	blockingModal := st.SettingsOpen || st.PaletteOpen || st.GalleryOpen ||
		a.renameOpen || a.archivePwdOpen || a.confirmDeleteOpen || a.confirmStripMetaOpen ||
		a.ocrQRModalOpen() || a.wallpaper.open || a.batchModalOpen() ||
		a.savePrompt != savePromptNone || len(a.pendingOpenPaths) > 0
	if !a.isEditingMode() || st.PureCanvas || !st.HasImage() || blockingModal {
		a.origPillPressed = false
		a.historyPopoverOpen = false
	}
	a.CompareHoldActive = a.isEditingMode() && !blockingModal && (a.isHoldOriginalKeyDown(c) || a.origPillPressed)
	a.CompareFlickerActive = st.Mode == app.ModeInspect && st.Compare.Active && !blockingModal && a.isHoldOriginalKeyDown(c)

	a.toastMu.Lock()
	queuedToasts := a.pendingToasts
	a.pendingToasts = nil
	a.toastMu.Unlock()
	for _, qt := range queuedToasts {
		a.copiedToastID = ""
		c.AddToast(qt)
	}

	winW, winH := c.Size()
	a.lastFrameNow = c.Now()
	st.SyncFitProxyHint(winW, winH, float64(st.Viewport.DeviceRatio()))

	hidden := c.WindowHidden() || a.osHidden.Load()
	hasImg := st.HasImage()
	galleryOpen := st.GalleryOpen
	galleryEntered := (galleryOpen && !a.wasGalleryOpen) || (a.wantGalleryEnterTrim.Swap(false) && galleryOpen)
	galleryExited := !galleryOpen && a.wasGalleryOpen
	hiddenTrim := a.wantHiddenTrim.Swap(false)
	a.settleWakeScheduled = false
	if (hidden && !a.wasWindowHidden) || hiddenTrim {
		st.SetBackgroundPaused(true)
		a.trimCacheToActive(c, true)
	} else if !hasImg && a.wasHasImage {
		a.trimCacheToActive(c, true)
	} else if !hidden {
		if a.wasWindowHidden {
			st.SetBackgroundPaused(false)
			if hasImg {
				st.RestorePrefetch()
			}
		}
		if galleryEntered {
			a.trimCacheToActiveMode(c, true, false)
		} else if galleryExited {
			a.onGalleryClosed()
		}
		if a.thumbStore != nil {
			a.syncThumbnailCapacity(false)
			if !galleryOpen && a.thumbStore.TargetSide() != 128 {
				a.thumbStore.SetTargetSide(128)
			}
		}
	}
	a.wasWindowHidden = hidden
	a.wasHasImage = hasImg
	a.wasGalleryOpen = galleryOpen

	curState, curAsset, _ := st.CurrentAsset()
	if st.Compare.Active {
		var hdrAsset *decoder.Asset
		var hdrState cache.EntryState
		anyLoading := false
		for _, sl := range st.CompareActiveSlots() {
			sSl, aSl, _ := st.CompareAsset(sl)
			if aSl != nil && aSl.IsHDR() {
				hdrState, hdrAsset = sSl, aSl
			}
			if st.CompareSlotRef(sl).Path != "" && sSl == cache.StateLoading {
				anyLoading = true
			}
		}
		sA, aA, _ := st.CompareAsset(app.CompareSlotA)
		switch {
		case hdrAsset != nil:
			curState, curAsset = hdrState, hdrAsset
		case anyLoading:
			curState, curAsset = cache.StateLoading, nil
		default:
			curState, curAsset = sA, aA
		}
	}
	if gen := st.ColorProfileGen(); gen != a.lastColorProfileGen {
		a.lastColorProfileGen = gen
		if a.thumbStore != nil {
			a.thumbStore.Clear()
		}
	}
	if a.thumbStore != nil {
		remaining := st.NavigationSettleRemaining()
		busy := hidden || (!st.GalleryOpen && (curState == cache.StateLoading || remaining > 0))
		if busy != a.thumbForegroundBusy {
			a.thumbStore.SetForegroundBusy(busy)
			a.thumbForegroundBusy = busy
		}
		if remaining > 0 && !hidden && !st.GalleryOpen {
			a.settleWakeScheduled = true
			c.After(remaining)
		}
	}
	if !hidden && !a.isContinuousGestureActive() && curState != cache.StateLoading && st.NavigationSettleRemaining() == 0 {
		gpuTrim := a.wantGPUTrim.Swap(false)
		idleTrim := a.wantIdleTrim.Swap(false)
		if idleTrim {
			if !st.Compare.Active {
				a.clearCompareGraderResources()
			}
			if !a.isEditingMode() {
				a.releasePresetThumbCaches()
				a.releaseCustomPresetThumbCaches()
			}
		}
		if gpuTrim || idleTrim {
			st.Cache.DrainEvicted()
			if a.thumbStore != nil {
				a.thumbStore.DrainDisposed()
			}
			a.drainDeferredDisposals()
			tryTrimGPU(c)
		}
		if idleTrim {
			a.triggerIdleMemoryReturn(false)
		}
	}
	a.updateHDRFloatCooldown(c, curState, curAsset)

	root := myui.Box(c.Key("aicsiy-root")).Fill()
	root.HandleInput(func(ev myui.InputEvent) bool {
		if ev.Kind == myui.InputPointerMove {
			return a.handleStagePointerMove(ev, winW, winH)
		}
		return false
	})
	a.updateIdleChrome(c, root)

	pureTarget := float32(0.0)
	if st.PureCanvas && st.HasImage() {
		pureTarget = 1.0
	}
	pureFadeT := root.AnimateTo("pure-canvas-fade", pureTarget, myui.Animation{Duration: stageTransitionDuration, Ease: myui.EaseOut})

	canvasBg := ColorDarkroomBg
	if pureFadeT > 0.001 {
		canvasBg = ColorDarkroomBg.Mix(ColorPureCanvasBg, pureFadeT)
	}
	c.Root().Background(canvasBg)
	root.Background(canvasBg)

	a.viewFrames++
	if a.viewFrames == 1 && a.gpuWarmState.CompareAndSwap(0, 1) {
		PrecompileStartupShaders()
		readyNow := false
		select {
		case <-startupShadersDone:
			readyNow = acrylicCompiledCheckFn()
		default:
		}
		if readyNow {
			a.gpuWarmState.Store(2)
			if (a.grader.ConsumeBilinearFallback() || a.acrylicFallback.Swap(false)) && st.Host != nil {
				st.Host.Update(func() {})
			}
		} else {
			go func() {
				// Wake immediately via channel once Frame-1 startup shaders finish initializing
				// (zero 10ms polling on precompiled DXBC hit), then advance gpuWarmState so GPU warmup runs cleanly.
				waitForStartupShaders(2 * time.Second)
				a.gpuWarmState.Store(2)
				if (a.grader.ConsumeBilinearFallback() || a.acrylicFallback.Swap(false)) && st.Host != nil {
					st.Host.Update(func() {})
				}
			}()
		}
	}
	// Paint clean solid neutral theme floor (Dark or Light; Pure Canvas follows active theme).
	root.Draw(func(p *myui.Painter, r myui.Rect) {
		if st.SyncDeviceScale(safePixelScale(p.Scale())) {
			p.After(0)
		}
		decoder.SyncGPUMaxTextureDim(p)
		if gen := gpuGenerationOf(p); gen != 0 {
			if a.lastGPUGen == 0 {
				a.lastGPUGen = gen
			} else if gen != a.lastGPUGen && st.Host != nil {
				st.Host.Update(func() {})
			}
		}
		if a.wantDisableFloatCanvas {
			a.wantDisableFloatCanvas = false
			supported, disabled := false, false
			if p.Accelerated() {
				supported, disabled = tryDisableFloatCanvas(p)
			}
			if !supported && st.Host != nil {
				supported, disabled = tryDisableFloatCanvas(st.Host)
			}
			if supported && disabled {
				a.floatCanvasActive = false
				a.sdrSince = time.Time{}
				prevActiveICC := radiance.HasActiveDisplayICC()
				radiance.SetFloatSwapChainActive(false)
				if !prevActiveICC && radiance.HasActiveDisplayICC() && st.Host != nil {
					st.Host.Update(func() {
						st.ReloadColorManagedImages()
					})
				}
			} else if !supported {
				a.floatCanvasActive = false
				a.sdrSince = time.Time{}
			}
		}
		p.Fill(r, canvasBg, 0)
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

	expandedDrawerW := min(responsiveDrawerWidth(winW), max(winW-240, 0))
	restingDrawerW := float32(0)
	if st.SidebarOpen && !st.PureCanvas {
		restingDrawerW = expandedDrawerW
		a.lastOpenDrawerMode = st.Mode
		a.lastOpenCropActive = st.CropActive
	}
	rawDrawerW := root.AnimateTo("drawer-width", restingDrawerW, myui.Animation{Duration: stageTransitionDuration, Ease: myui.EaseOut})
	drawerAnimating := math.Abs(float64(rawDrawerW-restingDrawerW)) > 0.5
	drawerW := restingDrawerW
	if drawerAnimating {
		// Snap animated width to even integer logical pixels so stageW and stageW/2 stay
		// strictly whole-pixel aligned (eliminating 1px subpixel shimmer across icons & borders).
		drawerW = clamp32F(float32(math.Round(float64(rawDrawerW)/2.0)*2.0), 0, expandedDrawerW)
	}
	stageW := max(winW-drawerW, 240)
	restingStageW := max(winW-restingDrawerW, 240)
	a.drawerAnimating = drawerAnimating
	a.restingStageW = restingStageW
	if drawerAnimating {
		a.stableStageW = max(winW-expandedDrawerW, 240)
	} else {
		a.stableStageW = stageW
	}
	a.tickWheelPan(c, blockingModal || hidden || stageW != st.StageW || winH != st.StageH)
	a.updateInteractiveGesture(c, winW, winH, drawerAnimating)

	var (
		imgW, imgH    float32
		insets        app.SafeInsets
		topHovered    bool
		chromeHovered bool
	)

	root.Children(func() {
		switch {
		case st.SettingsOpen:
			// First-class full-window Settings Studio directly below the unified 44px top bar (zero modal chrome overlap)
			a.buildSettingsCenter(c)
		case st.GalleryOpen:
			// First-class full-window Light Table Gallery directly below the unified 44px top bar
			a.buildGalleryOverlay(c)
		default:
			a.fileAssocValid = false
			a.shellThumbValid = false
			a.recordingShortcut = ""
			a.settingsLangDropOpen = false
			a.settingsArcEncDropOpen = false
			myui.Row(c.Key("main-split")).Fill().AlignItems(myui.Stretch).Children(func() {
				imgW, imgH, insets, topHovered, chromeHovered = a.buildStage(c, stageW, winH)

				// Pure flex reservation spacer (zero padding / zero clipping collision) keeping
				// stageW in lockstep while the full-width floating card slides smoothly on the GPU.
				if drawerW > 0.5 {
					myui.Box(c.Key("right-drawer")).
						Width(drawerW).FillHeight().Shrink(0)
				}
			})

			if st.PureCanvas && st.PureInspectorOpen && st.HasImage() {
				// Overlay only: do not change the spacer, stage metrics, fit, or pan.
				cardW := min(responsiveDrawerWidth(winW)-20, max(winW-24, 1))
				card := myui.Column(c.Key("pure-inspector-card")).Absolute().
					Top(topBarHeight + 12).Right(12).Bottom(64).Width(cardW).Clip()
				a.styleFloatingPanelCard(card)
				card.Children(func() { a.buildInspectDrawer(c, cardW) })
			} else if drawerW > 0.5 {
				// Authentic Windows 11 Photos floating inset rounded card: constant fixed width
				// translated on the GPU compositor so internal text, sliders, histogram, corners,
				// and shadow glide rigidly without ever squashing, reflowing, or popping.
				const cardInsetL = float32(8)
				const cardInsetR = float32(12)
				const cardInsetB = float32(12)
				cardW := max(expandedDrawerW-cardInsetR-cardInsetL, 220)
				slideX := float32(math.Round(float64(expandedDrawerW - drawerW)))
				layer := myui.Box(c.Key("right-drawer-layer")).
					Absolute().Top(topBarHeight).Bottom(0).Left(0).Right(0).
					Clip().PassThrough()
				layer.Children(func() {
					card := myui.Column(c.Key("right-drawer-card")).
						Absolute().Top(0).Right(cardInsetR).Bottom(cardInsetB).
						Width(cardW).Clip()
					if slideX > 0.5 {
						card.Translate(slideX, 0)
					}
					if drawerW < expandedDrawerW-0.5 && expandedDrawerW > 1 {
						card.Opacity(clamp32F(drawerW/(expandedDrawerW*0.55), 0, 1))
					}
					if !st.SidebarOpen {
						card.IgnoreInput(true)
					}
					a.styleFloatingPanelCard(card)
					card.Children(func() {
						a.buildDrawer(c, cardW)
					})
				})
			}
		}

		// Unified full-width 44px desktop top bar (spanning 0..winW across all workspaces; hidden in Pure Canvas)
		if a.buildUnifiedTopBar(c, winW, stageW, imgW, imgH, insets) {
			chromeHovered = true
		}

		// Minimal hover-reveal corner window controls strictly in Pure Canvas mode
		if st.PureCanvas {
			winCtrlHot := topHovered || a.chrome.pureTopHot
			a.buildPureCanvasWindowControls(c, winCtrlHot)
		}

		// Compact interruptive overlays ONLY (Command Palette, Save Confirm, Rename, Delete, Open Choice)
		if st.PaletteOpen {
			a.buildCommandPalette(c)
		}
		if a.renameOpen {
			a.buildRenameModal(c)
		}
		if a.archivePwdOpen {
			a.buildArchivePasswordModal(c)
		}
		if a.confirmDeleteOpen {
			a.buildConfirmDeleteModal(c)
		}
		if a.confirmStripMetaOpen {
			a.buildConfirmStripMetaModal(c)
		}
		if a.exifEditModalOpen() {
			a.buildEXIFEditModal(c)
		}
		if a.ocrQRModalOpen() {
			a.buildOCRQRModal(c)
		}
		if a.wallpaper.open {
			a.buildWallpaperModal(c)
		}
		if a.batchModalOpen() {
			a.buildBatchModal(c)
		}
		if a.draftOffered() {
			a.buildDraftPrompt(c)
		} else if a.savePrompt != savePromptNone {
			a.buildSaveConfirmModal(c)
		} else if len(a.pendingOpenPaths) > 0 {
			a.buildOpenChoiceModal(c)
		}
		if a.saveInFlight.Load() {
			myui.Overlay(c, func() {
				myui.Box(c.Key("saving")).Absolute().Fill().Modal().Center().Background(ColorModalScrim).Children(func() {
					myui.Text(c, a.tr().SaveInProgressToast).TextColor(ColorTextPrimary)
				})
			})
		} else if st.ArchiveOpening() {
			myui.Row(c.Key("archive-opening")).Absolute().Top(52).Left(0).Right(0).Justify(myui.Center).PassThrough().Children(func() {
				pill := myui.Box(c).Padding(8, 12)
				a.styleAcrylicPopover(pill, RadiusControl)
				pill.Children(func() {
					myui.Text(c, a.tr().ArchiveOpening).FontSize(12).TextColor(ColorTextPrimary)
				})
			})
		}

		// Quiet bottom-center single-slot HUD pill (never stacks; normal notices pass through clicks)
		myui.ToastViewportBase(c, func(viewport myui.Element, toasts []myui.Toast) {
			if len(toasts) == 0 {
				return
			}
			// Always show only the latest single notification (zero stacking).
			t := toasts[len(toasts)-1]
			rightPad := drawerW + 16
			if st.SettingsOpen || st.GalleryOpen {
				rightPad = 16
			}
			bottomPad := float32(16)
			switch {
			case st.PureCanvas || st.SettingsOpen:
				bottomPad = 16
			case st.GalleryOpen:
				if a.gallerySelectedCount() >= 2 || st.Playlist.Len() > galleryPageSize {
					bottomPad = 68
				}
			case st.Mode == app.ModeQuickEdit || st.Mode == app.ModeAnnotate:
				bottomPad = editBottomBarHeight + 12
			case st.Mode == app.ModeInspect:
				bottomPad = bottomBarHeight + 12
				if st.Playlist.Len() > 1 && st.Settings.ShowFilmstrip && !st.Compare.Active && a.inspectChromeAlpha() > 0.05 {
					bottomPad += filmstripBarHeight
				}
				if a.pixelInsp.active && !st.Compare.Active {
					bottomPad += 40
				}
			}
			tr := a.tr()
			viewport.Padding(16, rightPad, bottomPad, 16).
				Justify(myui.End).AlignItems(myui.Center).
				PassThrough()

			isErr := a.isErrorToast(t)
			fullText := t.Title
			if t.Description != "" {
				fullText += "\n" + t.Description
			}
			if !isErr {
				// Quiet lightweight pill: no dot, no copy icon, no close button, click pass-through.
				tp := myui.ToastBase(c, t)
				tp.Root.Row().
					Height(28).MaxWidth(min(340, max(stageW-32, 180))).Padding(0, 13).
					AlignItems(myui.Center).PassThrough()
				a.styleAcrylicPopover(tp.Root, 14)
				tp.Root.Children(func() {
					myui.Text(c, fullText).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary).
						SingleLine().TruncateMiddle().Shrink(1).MinWidth(0)
				})
				return
			}

			justCopied := a.copiedToastID == t.ID && c.Now().Sub(a.copiedToastAt) < 1500*time.Millisecond
			if justCopied {
				if rem := 1550*time.Millisecond - c.Now().Sub(a.copiedToastAt); rem > 0 {
					c.After(rem)
				}
			}
			tp := myui.ToastBase(c, t)
			tp.Root.Row().
				MinHeight(30).MaxWidth(min(400, max(stageW-32, 200))).Padding(5, 6, 5, 11).Gap(7).
				AlignItems(myui.Center)
			a.styleAcrylicPopover(tp.Root, 15)
			tp.Root.Children(func() {
				copyRow := myui.Row(c.Key("toast-copy-" + t.ID)).
					Grow(1).Shrink(1).MinWidth(0).Gap(7).
					AlignItems(myui.Center).
					Cursor(myui.CursorPointer).
					Tooltip(tr.ToastClickCopyTip).
					Label(fullText)
				copyHov := copyRow.Hovered()
				copyRow.Children(func() {
					if justCopied {
						myui.Icon(c, IconCheck).Size(11.5, 11.5).TextColor(ColorAccentBright).Shrink(0)
					} else {
						myui.Box(c).Size(6, 6).Radius(3).Background(myui.Hex("#F87171")).Shrink(0)
					}
					myui.Text(c, fullText).Grow(1).Shrink(1).MinWidth(0).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary)
					if justCopied {
						myui.Text(c, tr.ToastCopiedBadge).FontSize(10.5).FontWeight(600).TextColor(ColorAccentBright).NoWrap().Shrink(0)
					} else if copyHov {
						myui.Icon(c, IconCopy).Size(11, 11).TextColor(ColorTextPrimary).Shrink(0)
					}
				})
				if copyRow.Clicked() {
					c.WriteClipboard(fullText)
					a.copiedToastID = t.ID
					a.copiedToastAt = c.Now()
					c.After(1550 * time.Millisecond)
				}

				closeBtn := tp.CloseButton().
					Size(20, 20).Radius(10).Center().Shrink(0).
					Cursor(myui.CursorPointer).
					Tooltip(tr.ToastDismissTip).
					Label(tr.ToastDismissTip + ": " + t.Title)
				closeCol := ColorTextMuted
				if closeBtn.Hovered() {
					closeBtn.Background(ColorPillHover)
					closeCol = ColorTextPrimary
				}
				closeBtn.Children(func() {
					myui.Icon(c, IconWinClose).Size(9.5, 9.5).TextColor(closeCol)
				})
			})
		})
	})

	a.handleShortcuts(c, stageW, winH, imgW, imgH, insets)
	a.finishIdleChromeFrame(c, chromeHovered)
}

func (a *AppUI) handleShortcuts(c *myui.Context, stageW, stageH, imgW, imgH float32, insets app.SafeInsets) {
	st := a.State
	if a.saveInFlight.Load() || a.recordingShortcut != "" || a.draftOffered() {
		return
	}

	// Global / System shortcuts (matchShortcut guards plain single keys & text-editing chords inside text inputs).
	// When a blocking modal is open, only allow toggling that modal, Fullscreen, or Escape below.
	modalOpen := a.renameOpen || a.archivePwdOpen || a.confirmDeleteOpen || a.confirmStripMetaOpen ||
		a.exifEditModalOpen() || a.ocrQRModalOpen() || a.wallpaper.open || a.batchModalOpen() ||
		a.savePrompt != savePromptNone || len(a.pendingOpenPaths) > 0 ||
		st.SettingsOpen || st.PaletteOpen || st.GalleryOpen || a.ctxMenuOpen || a.compareUI.anyCtxOpen()
	if (!modalOpen || st.SettingsOpen) && a.matchShortcut(c, app.ShortcutSettings, false) {
		a.setSettingsOpen(!st.SettingsOpen)
		return
	}
	if ((!modalOpen && st.Mode == app.ModeInspect) || st.GalleryOpen) && !c.FocusTakesText() && st.Playlist.Len() > 1 && a.matchShortcut(c, app.ShortcutGallery, false) {
		if st.GalleryOpen {
			st.GalleryOpen = false
			a.onGalleryClosed()
		} else {
			a.ToggleGallery()
		}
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
		if a.canPrintImage() && a.matchShortcut(c, app.ShortcutPrint, false) {
			a.printCurrentImage(c)
			return
		}
		if a.matchShortcut(c, app.ShortcutCopyImage, false) {
			a.copyEditedToClipboard(c)
			return
		}
		if a.isEditingMode() && a.matchShortcut(c, app.ShortcutSaveOverwrite, false) {
			a.saveOverwriteAndFinish(c)
			return
		}
		if a.matchShortcut(c, app.ShortcutSave, false) {
			a.requestSave(c)
			return
		}
		if a.isEditingMode() && a.matchShortcut(c, app.ShortcutUndo, false) {
			a.performUndo(c)
			return
		}
		if a.isEditingMode() && a.matchShortcut(c, app.ShortcutRedo, false) {
			a.performRedo(c)
			return
		}
	}

	// Escape cleanly unwinds one level up (always dismissing topmost modals/popovers before slideshow/mode)
	if c.Shortcut(0, myui.KeyEscape) && !c.ShortcutRepeated() {
		switch {
		case st.CancelArchiveOpen():
			return
		case a.archivePwdOpen:
			a.closeArchivePasswordModal()
		case a.renameOpen:
			a.renameOpen = false
			a.renameTargetPath = ""
			a.renameErr = ""
		case a.confirmDeleteOpen:
			a.confirmDeleteOpen = false
			a.confirmPermDelete = false
			a.confirmDeletePath = ""
		case a.confirmStripMetaOpen:
			if !a.confirmStripMetaSaving {
				a.confirmStripMetaOpen = false
				a.confirmStripMetaPath = ""
			}
		case a.exifEditModalOpen():
			a.closeEXIFEditModal()
		case a.ocrQRModalOpen():
			a.closeOCRQRModal()
		case a.wallpaper.open:
			if !a.wallpaper.applying.Load() {
				a.closeWallpaperModal()
			}
		case a.batchModalOpen():
			a.handleBatchModalKey(myui.KeyEscape, 0)
		case len(a.pendingOpenPaths) > 0:
			a.pendingOpenPaths = nil
			a.openChoiceRemember = false
		case a.savePrompt != savePromptNone:
			a.dismissSavePrompt()
		case a.zoom.closeAll():
			// Closed Fine-Zoom Popover cleanly without unwinding editing mode
		case a.historyPopoverOpen:
			a.historyPopoverOpen = false
		case a.w2b().filterPopoverOpen || a.w2b().sortPopoverOpen:
			a.w2b().filterPopoverOpen = false
			a.w2b().sortPopoverOpen = false
		case a.ctxMenuOpen:
			a.ctxMenuOpen = false
		case a.compareUI.anyCtxOpen():
			a.compareUI.closeAllCtxMenus()
		case a.annotateUI.FontPickerOpen:
			a.annotateUI.FontPickerOpen = false
			a.annotateUI.FontSearchQuery = ""
		case a.annotateUI.EditingText:
			a.annotateUI.EditingText = false
			a.annotateUI.TextDraft = ""
		case st.SettingsOpen:
			if a.recordingShortcut != "" {
				a.recordingShortcut = ""
			} else if a.settingsLangDropOpen || a.settingsArcEncDropOpen {
				a.settingsLangDropOpen = false
				a.settingsArcEncDropOpen = false
			} else {
				st.SettingsOpen = false
			}
		case st.PaletteOpen:
			a.setPaletteOpen(false)
		case st.GalleryOpen:
			st.GalleryOpen = false
			a.onGalleryClosed()
			a.w2b().marquee = galleryMarquee{}
		case st.PureCanvas && st.PureInspectorOpen:
			st.PureInspectorOpen = false
		case st.SlideshowActive:
			a.stopSlideshow()
		case st.PureCanvas:
			st.SetPureCanvas(false)
		case st.Host != nil && st.Host.IsFullScreen():
			st.Host.ToggleFullScreen()
		case st.Compare.Active:
			a.exitCompareCleanup(true)
		case a.pixelInsp.active:
			a.setPixelInspectorActive(c, false)
		case a.adjustUI.wbPickerActive:
			a.adjustUI.wbPickerActive = false
			a.adjustUI.wbHoverValid = false
		case a.spotHealActive():
			a.editExtra().spotHealActive = false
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
	if c.FocusTakesText() || a.annotateUI.EditingText || a.renameOpen || a.archivePwdOpen || a.confirmDeleteOpen || a.confirmStripMetaOpen || a.exifEditModalOpen() || a.ocrQRModalOpen() || a.wallpaper.open || a.batchModalOpen() || st.GalleryOpen || st.PaletteOpen || st.SettingsOpen || a.ctxMenuOpen || a.compareUI.anyCtxOpen() || a.savePrompt != savePromptNone || len(a.pendingOpenPaths) > 0 {
		return
	}

	// Eyedropper 1px/10px keyboard nudge + Enter copy; Ruler Backspace/Delete clear measurement.
	if a.pixelInsp.active && !st.PureCanvas && st.Mode == app.ModeInspect && !st.Compare.Active && st.HasImage() {
		if a.pixelInsp.tool == PixelToolEyedropper {
			step := 1
			if c.Modifiers()&myui.Shift != 0 {
				step = 10
			}
			dx, dy := 0, 0
			switch {
			case c.Shortcut(0, myui.KeyLeft) || c.Shortcut(myui.Shift, myui.KeyLeft):
				dx = -step
			case c.Shortcut(0, myui.KeyRight) || c.Shortcut(myui.Shift, myui.KeyRight):
				dx = step
			case c.Shortcut(0, myui.KeyUp) || c.Shortcut(myui.Shift, myui.KeyUp):
				dy = -step
			case c.Shortcut(0, myui.KeyDown) || c.Shortcut(myui.Shift, myui.KeyDown):
				dy = step
			case c.Shortcut(0, myui.KeyEnter) && !c.ShortcutRepeated() && a.pixelInsp.hoverValid:
				val := formatPixelCopyValue(a.pixelInsp.copyFormat, a.pixelInsp.r8, a.pixelInsp.g8, a.pixelInsp.b8, a.pixelInsp.a8, a.pixelInsp.hasAlpha)
				c.WriteClipboard(val)
				a.notify(c, fmt.Sprintf(a.tr().ToastCopiedFmt, val))
				return
			}
			if dx != 0 || dy != 0 {
				if _, ast, _ := st.CurrentAsset(); ast != nil {
					dispRect := st.Viewport.DisplayRect(stageW, stageH, imgW, imgH, insets)
					a.nudgePixelInspector(ast, dispRect, dx, dy)
				}
				return
			}
		} else if a.pixelInsp.rulerActive && !c.ShortcutRepeated() {
			if c.Shortcut(0, myui.KeyEnter) {
				val := formatPixelRulerCopy(a.pixelInsp.startImgX, a.pixelInsp.startImgY, a.pixelInsp.endImgX, a.pixelInsp.endImgY)
				c.WriteClipboard(val)
				a.notify(c, fmt.Sprintf(a.tr().ToastCopiedFmt, val))
				return
			}
			if c.Shortcut(0, myui.KeyBackspace) || c.Shortcut(0, myui.KeyDelete) {
				a.pixelInsp.rulerActive = false
				a.pixelInsp.rulerHoverHandle = 0
				return
			}
		}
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

	// Clipping Zebra Warning (available in both Quick Edit and Inspect Inspector)
	if (st.Mode == app.ModeQuickEdit || (st.Mode == app.ModeInspect && !st.Compare.Active && st.HasImage())) && a.grader != nil && a.matchShortcut(c, app.ShortcutClipWarn, false) {
		if a.anyClipWarningActive() {
			a.clearClipWarnings()
		} else {
			a.grader.ShowClip = true
		}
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
		}
		return
	}
	// Read-only Dual-Image Compare strictly disables Delete / Shift+Delete / Rename / Slideshow.
	if st.Mode == app.ModeInspect && !st.Compare.Active && a.matchShortcut(c, app.ShortcutPermDelete, false) {
		a.requestPermDeleteCurrent(c)
		return
	}
	if st.Mode == app.ModeInspect && !st.Compare.Active && a.matchShortcut(c, app.ShortcutTrashFile, false) {
		a.requestTrashCurrent(c)
		return
	}
	if st.Mode == app.ModeInspect && !st.Compare.Active && a.matchShortcut(c, app.ShortcutRenameFile, false) {
		a.openRenameModal()
		return
	}
	if st.Mode == app.ModeInspect && a.matchShortcut(c, app.ShortcutRefresh, false) {
		a.refreshFolderAndCurrent(c)
		return
	}
	if st.Mode == app.ModeInspect && a.matchShortcut(c, app.ShortcutGallery, false) && st.HasImage() {
		a.ToggleGallery()
		return
	}
	if st.Mode == app.ModeInspect && st.HasImage() && a.matchShortcut(c, app.ShortcutDualCompare, false) {
		st.ToggleCompare()
		a.wakeChrome()
		return
	}
	if st.Mode == app.ModeInspect && !st.Compare.Active && st.HasImage() {
		if a.matchShortcut(c, app.ShortcutPixelInspector, false) {
			a.togglePixelInspector(c)
			a.wakeChrome()
			return
		}
		if a.matchShortcut(c, app.ShortcutToggleDualPage, false) {
			st.ToggleDualPage()
			a.wakeChrome()
			return
		}
	}
	if st.Mode == app.ModeInspect && st.Compare.Active {
		if a.matchShortcut(c, app.ShortcutCompareDiff, false) {
			a.toggleCompareDiffHeatmap(c, stageW, stageH, insets)
			a.wakeChrome()
			return
		}
		if a.matchShortcut(c, app.ShortcutCompareFocus, false) {
			st.CycleCompareFocus()
			a.wakeChrome()
			return
		}
		if a.matchShortcut(c, app.ShortcutCompareSwap, false) {
			st.SwapCompareSlots()
			a.wakeChrome()
			return
		}
		if a.matchShortcut(c, app.ShortcutCompareLayout, false) {
			a.toggleCompareLayout(stageW, stageH, insets)
			a.wakeChrome()
			return
		}
		if a.matchShortcut(c, app.ShortcutCompareSync, false) {
			st.Compare.SyncLock = !st.Compare.SyncLock
			if st.Compare.SyncLock {
				pW, pH, pIns := a.currentComparePaneMetrics(stageW, stageH, insets)
				a.syncComparePartner(st.Compare.Focus, pW, pH, pIns)
			}
			a.wakeChrome()
			return
		}
	}
	if st.Mode == app.ModeInspect && !st.Compare.Active && a.matchShortcut(c, app.ShortcutSlideshow, false) && st.HasImage() {
		a.toggleSlideshow(c)
		return
	}
	if st.Mode == app.ModeInspect && !(a.pixelInsp.active && !st.PureCanvas) && a.matchShortcut(c, app.ShortcutTogglePlay, false) {
		if a.togglePlayPause() {
			a.wakeChrome()
			return
		}
	}
	if st.Mode == app.ModeInspect && a.matchShortcut(c, app.ShortcutPrevFrame, true) {
		if a.stepAnimOrPage(-1) {
			a.wakeChrome()
			return
		}
	}
	if st.Mode == app.ModeInspect && a.matchShortcut(c, app.ShortcutNextFrame, true) {
		if a.stepAnimOrPage(+1) {
			a.wakeChrome()
			return
		}
	}

	// ScopeAnnotate 12-tool shortcuts, selected annotation nudge/duplicate, and [ / ] brush size stepping
	if st.Mode == app.ModeAnnotate {
		if a.annotateUI.SelectedIdx >= 0 {
			if (c.Shortcut(myui.Cmd, myui.KeyD) || c.Shortcut(myui.Ctrl, myui.KeyD)) && !c.ShortcutRepeated() {
				if a.handleAnnotateSelectedKey(myui.KeyD, myui.Cmd) {
					return
				}
			}
			for _, dirKey := range [4]myui.Key{myui.KeyLeft, myui.KeyRight, myui.KeyUp, myui.KeyDown} {
				if c.Shortcut(myui.Shift, dirKey) {
					if a.handleAnnotateSelectedKey(dirKey, myui.Shift) {
						return
					}
				} else if c.Shortcut(0, dirKey) {
					if a.handleAnnotateSelectedKey(dirKey, 0) {
						return
					}
				}
			}
		}
		for _, b := range annotateToolShortcutBindings {
			if a.matchShortcut(c, b.id, false) {
				kc, _, _ := st.Settings.ShortcutChord(b.id)
				if a.handleAnnotateToolShortcut(kc.Key, kc.Mods) {
					return
				}
			}
		}
		if c.Shortcut(0, myui.KeyBracketLeft) {
			a.stepActiveAnnotateSize(-2)
			return
		}
		if c.Shortcut(0, myui.KeyBracketRight) {
			a.stepActiveAnnotateSize(+2)
			return
		}
	}
	// QuickEdit Spot Heal brush radius stepping with [ and ]
	if a.spotHealActive() {
		if c.Shortcut(0, myui.KeyBracketLeft) {
			if a.handleSpotHealWheel(-1) {
				return
			}
		}
		if c.Shortcut(0, myui.KeyBracketRight) {
			if a.handleSpotHealWheel(+1) {
				return
			}
		}
	}

	// Toggle bottom folder thumbnail filmstrip (in Inspect mode)
	if st.Mode == app.ModeInspect && a.matchShortcut(c, app.ShortcutFilmstrip, false) {
		st.Settings.ShowFilmstrip = !st.Settings.ShowFilmstrip
		st.Settings.FilmstripCustomized = true
		st.PersistSettings()
		a.wakeChrome()
		return
	}

	// Pure Canvas mode
	if a.matchShortcut(c, app.ShortcutPureCanvas, false) {
		st.TogglePureCanvas()
		return
	}

	// Toggle window AlwaysOnTop pin (in Inspect mode)
	if st.Mode == app.ModeInspect && a.matchShortcut(c, app.ShortcutPin, false) {
		a.togglePin(c)
		return
	}

	// Toggle Quick Edit mode (prompt to save when finishing with unsaved edits)
	if a.matchShortcut(c, app.ShortcutQuickEdit, false) {
		a.ToggleQuickEdit()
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
		st.Compare.SlotA.Viewport.Pixelated = st.Settings.Pixelated
		st.Compare.SlotB.Viewport.Pixelated = st.Settings.Pixelated
		st.PersistSettings()
		return
	}

	// Rotate 90° CW / CCW
	if st.HasImage() && a.matchShortcut(c, app.ShortcutRotateCW, false) {
		if a.isEditingMode() {
			a.commitPendingText()
			a.recordEditSnapshot()
		}
		a.rotateCW()
		a.wakeChrome()
		return
	}
	if st.HasImage() && a.matchShortcut(c, app.ShortcutRotateCCW, false) {
		if a.isEditingMode() {
			a.commitPendingText()
			a.recordEditSnapshot()
		}
		a.rotateCCW()
		a.wakeChrome()
		return
	}
	if st.HasImage() && a.matchShortcut(c, app.ShortcutFlipH, false) {
		if a.isEditingMode() {
			a.commitPendingText()
			a.recordEditSnapshot()
		}
		a.toggleFlipH()
		a.wakeChrome()
		return
	}
	if st.HasImage() && a.matchShortcut(c, app.ShortcutFlipV, false) {
		if a.isEditingMode() {
			a.commitPendingText()
			a.recordEditSnapshot()
		}
		a.toggleFlipV()
		a.wakeChrome()
		return
	}

	// Cycle theme mode (Follow System -> Dark -> Light)
	if a.matchShortcut(c, app.ShortcutCycleBackdrop, false) {
		st.CycleThemeMode()
		a.wakeChrome()
		return
	}

	// Fit / 1:1 Actual Size / Fit Width / Lock Zoom / Alpha Grid Light / Zoom In / Zoom Out
	if a.matchShortcut(c, app.ShortcutFitStage, false) {
		if st.Compare.Active {
			pW, pH, pIns := a.currentComparePaneMetrics(stageW, stageH, insets)
			st.CompareFocusedSlot().Viewport.Fit()
			a.syncComparePartner(st.Compare.Focus, pW, pH, pIns)
		} else {
			st.Viewport.Fit()
		}
		a.wakeChrome()
		return
	}
	if st.Compare.Active && a.matchShortcut(c, app.ShortcutActualSize, false) {
		pW, pH, pIns := a.currentComparePaneMetrics(stageW, stageH, insets)
		_, fAsset, _ := st.CompareAsset(st.Compare.Focus)
		if fw, fh := compareAssetDims(fAsset); fw > 0 && fh > 0 {
			st.CompareFocusedSlot().Viewport.SetActualSize(-1, -1, pW, pH, fw, fh, pIns)
			a.syncComparePartner(st.Compare.Focus, pW, pH, pIns)
			a.requestFullResIfNeeded(st.CompareFocusedPath(), st.CompareFocusedSlot().Viewport, true)
		}
		a.wakeChrome()
		return
	}
	if imgW > 0 && a.matchShortcut(c, app.ShortcutActualSize, false) {
		st.Viewport.SetActualSize(-1, -1, stageW, stageH, imgW, imgH, insets)
		a.requestFullResIfNeeded(st.Playlist.Current(), st.Viewport, true)
		a.wakeChrome()
		return
	}
	if st.Compare.Active && a.matchShortcut(c, app.ShortcutFitWidth, false) {
		pW, pH, pIns := a.currentComparePaneMetrics(stageW, stageH, insets)
		_, fAsset, _ := st.CompareAsset(st.Compare.Focus)
		if fw, fh := compareAssetDims(fAsset); fw > 0 && fh > 0 {
			st.CompareFocusedSlot().Viewport.FitWidth(pW, pH, fw, fh, pIns)
			a.syncComparePartner(st.Compare.Focus, pW, pH, pIns)
		}
		a.wakeChrome()
		return
	}
	if imgW > 0 && a.matchShortcut(c, app.ShortcutFitWidth, false) {
		st.Viewport.FitWidth(stageW, stageH, imgW, imgH, insets)
		a.wakeChrome()
		return
	}
	if st.Mode == app.ModeInspect && a.matchShortcut(c, app.ShortcutLockZoom, false) {
		st.Settings.LockZoom = !st.Settings.LockZoom
		st.PersistSettings()
		a.wakeChrome()
		return
	}
	if a.matchShortcut(c, app.ShortcutAlphaGridMode, false) {
		st.Settings.ShowAlphaGrid = true
		st.Settings.AlphaGridCustomized = true
		st.Settings.AlphaGridLight = !st.Settings.AlphaGridLight
		st.PersistSettings()
		a.wakeChrome()
		return
	}
	if st.Compare.Active && a.matchShortcut(c, app.ShortcutZoomIn, true) {
		pW, pH, pIns := a.currentComparePaneMetrics(stageW, stageH, insets)
		_, fAsset, _ := st.CompareAsset(st.Compare.Focus)
		if fw, fh := compareAssetDims(fAsset); fw > 0 && fh > 0 {
			cx, cy := app.AnchorCenter(pW, pH, pIns)
			st.CompareFocusedSlot().Viewport.ZoomAt(cx, cy, pW, pH, fw, fh, 1.25, pIns)
			a.syncComparePartner(st.Compare.Focus, pW, pH, pIns)
			a.requestFullResIfNeeded(st.CompareFocusedPath(), st.CompareFocusedSlot().Viewport, false)
		}
		a.wakeChrome()
		return
	}
	if imgW > 0 && a.matchShortcut(c, app.ShortcutZoomIn, true) {
		cx, cy := app.AnchorCenter(stageW, stageH, insets)
		st.Viewport.ZoomAt(cx, cy, stageW, stageH, imgW, imgH, 1.25, insets)
		a.requestFullResIfNeeded(st.Playlist.Current(), st.Viewport, false)
		a.wakeChrome()
		return
	}
	if st.Compare.Active && a.matchShortcut(c, app.ShortcutZoomOut, true) {
		pW, pH, pIns := a.currentComparePaneMetrics(stageW, stageH, insets)
		_, fAsset, _ := st.CompareAsset(st.Compare.Focus)
		if fw, fh := compareAssetDims(fAsset); fw > 0 && fh > 0 {
			cx, cy := app.AnchorCenter(pW, pH, pIns)
			st.CompareFocusedSlot().Viewport.ZoomAt(cx, cy, pW, pH, fw, fh, 0.8, pIns)
			a.syncComparePartner(st.Compare.Focus, pW, pH, pIns)
		}
		a.wakeChrome()
		return
	}
	if imgW > 0 && a.matchShortcut(c, app.ShortcutZoomOut, true) {
		cx, cy := app.AnchorCenter(stageW, stageH, insets)
		st.Viewport.ZoomAt(cx, cy, stageW, stageH, imgW, imgH, 0.8, insets)
		a.wakeChrome()
		return
	}

	// Image Navigation (Inspect mode): Prev / Next (plus Home/End), auto-stepping dual spreads when active
	if st.Mode == app.ModeInspect {
		if a.matchShortcut(c, app.ShortcutNextImage, true) {
			a.stepViewer(+1)
			return
		}
		if a.matchShortcut(c, app.ShortcutPrevImage, true) {
			a.stepViewer(-1)
			return
		}
		if c.Shortcut(0, myui.KeyHome) && !c.ShortcutRepeated() {
			if st.Compare.Active {
				st.JumpCompareFocused(0)
			} else {
				st.FirstImage()
			}
			return
		}
		if c.Shortcut(0, myui.KeyEnd) && !c.ShortcutRepeated() {
			if st.Compare.Active {
				st.JumpCompareFocused(st.Playlist.Len() - 1)
			} else {
				st.LastImage()
			}
			return
		}
	}
}

func (a *AppUI) pasteFromClipboard(c *myui.Context) {
	if a.State.Host == nil {
		return
	}
	if a.State.Compare.Active {
		a.pasteIntoCompare(c)
		return
	}
	paths, ok := a.State.MaterializeClipboardTargets()
	if !ok || len(paths) == 0 {
		a.notify(c, a.tr().ToastClipboardEmpty)
		return
	}
	if !a.State.HasImage() {
		a.openTargetsInCurrentWindow(paths)
		a.notify(c, a.tr().ToastPastedImg)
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
	a.guardUnsavedBeforeSwitch(func() { a.openTargetsInCurrentWindow(paths) })
}

func appendUniquePaths(dst, src []string) []string {
	for _, p := range src {
		if p == "" {
			continue
		}
		dup := false
		for _, ex := range dst {
			if platform.EqualPath(ex, p) {
				dup = true
				break
			}
		}
		if !dup {
			dst = append(dst, p)
		}
	}
	return dst
}

func (a *AppUI) drainQueuedOpenPaths() {
	if len(a.queuedOpenPaths) == 0 || a.savePrompt != savePromptNone || a.saveInFlight.Load() {
		return
	}
	queued := a.queuedOpenPaths
	a.queuedOpenPaths = nil
	a.requestOpenTargets(queued)
}

func (a *AppUI) requestOpenTargets(paths []string) {
	if len(paths) == 0 {
		return
	}
	if a.State.Settings.OpenTarget == app.OpenInNewWindow && a.State.HasImage() {
		a.openNewWindow(nil, paths...)
		return
	}
	if a.saveInFlight.Load() {
		a.queuedOpenPaths = appendUniquePaths(a.queuedOpenPaths, paths)
		a.pushToast(a.tr().SaveInProgressToast)
		return
	}
	if a.savePrompt != savePromptNone {
		a.queuedOpenPaths = appendUniquePaths(a.queuedOpenPaths, paths)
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
		a.pendingOpenPaths = appendUniquePaths(a.pendingOpenPaths, paths)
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
			a.recordRecentAsync(dir)
			a.requestOpenTargets([]string{dir})
		}
	})
}

func (a *AppUI) effectiveRecentPath() string {
	if a.recentStorePath != "" {
		return a.recentStorePath
	}
	if a.State != nil && a.State.SettingsPath != "" {
		if def := app.DefaultSettingsPath(); !platform.EqualPath(a.State.SettingsPath, def) {
			return filepath.Join(filepath.Dir(a.State.SettingsPath), "recent.json")
		}
	}
	// On real desktop hosts (ShellExtras present), use the standard persistent recent.json path;
	// on headless unit-test hosts without an explicit path, avoid polluting real user AppData.
	if a.shellExtras() != nil {
		return platform.DefaultRecentPath()
	}
	return ""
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
			Background(ColorModalScrim).
			Transition(myui.ElementTransition{
				Duration: 130 * time.Millisecond,
				Enter:    &myui.Motion{Opacity: 0},
			}).
			Modal()

		backdrop.Children(func() {
			panel := myui.Column(c.Key("open-choice-panel")).
				Width(min(432, max(winW-32, 300))).Clip().
				Transition(myui.ElementTransition{
					Duration: 120 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6, Opacity: 0},
				}).
				Role(myui.RoleDialog).
				Label(tr.OpenChoiceTitle)
			a.styleAcrylicSheet(panel, RadiusModal)

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside() {
				a.pendingOpenPaths = nil
				a.openChoiceRemember = false
				return
			}
			confirmNewWin := func() {
				if a.openChoiceRemember {
					st.Settings.OpenTarget = app.OpenInNewWindow
					st.PersistSettings()
				}
				a.pendingOpenPaths = nil
				a.openChoiceRemember = false
				a.openNewWindow(c, paths...)
			}
			if backdrop.OverlayShortcut(0, myui.KeyEnter) {
				confirmNewWin()
				return
			}

			panel.Children(func() {
				myui.Column(c).FillWidth().Padding(20, 22, 18, 22).Gap(12).Children(func() {
					myui.Column(c).FillWidth().Gap(5).Children(func() {
						myui.Text(c, tr.OpenChoiceTitle).FontSize(14.5).FontWeight(600).TextColor(ColorTextPrimary)
						myui.Text(c, desc).FontSize(12).LineHeight(1.4).TextColor(ColorTextSecondary)
					})

					remRow := myui.Row(c.Key("open-choice-remember")).
						FillWidth().Padding(4, 0).Gap(9).
						AlignItems(myui.Center).
						Cursor(myui.CursorPointer).
						Label(tr.OpenChoiceRemember)
					remRow.Children(func() {
						cb := myui.Box(c).Size(15, 15).Center().Radius(4).Shrink(0)
						if a.openChoiceRemember {
							cb.Background(ColorAccentCyan)
						} else {
							cb.Background(ColorCheckboxOffBg).Border(1, ColorCheckboxOffBorder)
						}
						cb.Children(func() {
							if a.openChoiceRemember {
								myui.Icon(c, IconCheck).Size(10.5, 10.5).TextColor(ColorAccentText)
							}
						})
						myui.Text(c, tr.OpenChoiceRemember).Grow(1).MinWidth(0).FontSize(12).TextColor(ColorTextSecondary).SingleLine().TruncateMiddle()
					})
					if remRow.Clicked() {
						a.openChoiceRemember = !a.openChoiceRemember
					}
				})

				myui.Box(c).FillWidth().Height(1).Background(ColorHairline).Shrink(0)

				myui.Row(c).FillWidth().MinHeight(52).Padding(10, 18).Gap(8).
					AlignItems(myui.Center).
					Background(ColorSheetFooterBg).
					Children(func() {
						myui.Spacer(c)
						if studioDialogBtn(c, "open-choice-cancel", tr.CancelBtn, "Esc", dialogBtnGhost).Clicked() {
							a.pendingOpenPaths = nil
							a.openChoiceRemember = false
							return
						}
						if studioDialogBtn(c, "open-choice-replace", tr.OpenChoiceReplaceBtn, "", dialogBtnSecondary).Clicked() {
							if a.openChoiceRemember {
								st.Settings.OpenTarget = app.OpenReplaceCurrent
								st.PersistSettings()
							}
							a.pendingOpenPaths = nil
							a.openChoiceRemember = false
							a.replaceCurrentWithTargets(paths)
							return
						}
						if studioDialogBtn(c, "open-choice-newwin", tr.OpenChoiceNewWinBtn, "Enter", dialogBtnPrimary).Clicked() {
							confirmNewWin()
							return
						}
					})
			})
		})
	})
}

func (a *AppUI) trashImagePath(c *myui.Context, cur string) {
	if cur == "" || a.State.Host == nil {
		return
	}
	key := platform.PathKey(cur)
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
		a.State.RemovePathFromPlaylist(cur)
		a.notify(ctx, fmt.Sprintf(tr.ToastTrashedFmt, name))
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

func (a *AppUI) permDeleteImagePath(c *myui.Context, cur string) {
	if cur == "" || a.State.Host == nil {
		return
	}
	key := platform.PathKey(cur)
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
		a.State.RemovePathFromPlaylist(cur)
		a.notify(ctx, fmt.Sprintf(tr.ToastPermDeletedFmt, name))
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

const (
	hudToastSlotID        = "hud-notice"
	hudToastNormalTimeout = 1600 * time.Millisecond
	hudToastErrorTimeout  = 5 * time.Second
)

func (a *AppUI) notify(c *myui.Context, msg string) {
	if msg == "" {
		return
	}
	if c == nil {
		a.pushToast(msg)
		return
	}
	a.copiedToastID = ""
	c.AddToast(myui.Toast{
		ID:      hudToastSlotID,
		Title:   msg,
		Timeout: hudToastNormalTimeout,
	})
}

func (a *AppUI) pushToast(msg string) {
	if msg == "" {
		return
	}
	a.toastMu.Lock()
	a.pendingToasts = []myui.Toast{{
		ID:      hudToastSlotID,
		Title:   msg,
		Timeout: hudToastNormalTimeout,
	}}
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
	a.pendingToasts = []myui.Toast{{
		ID:      hudToastSlotID,
		Title:   msg,
		Type:    "error",
		Timeout: hudToastErrorTimeout,
	}}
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
	a.copiedToastID = ""
	c.AddToast(myui.Toast{
		ID:      hudToastSlotID,
		Title:   msg,
		Type:    "error",
		Timeout: hudToastErrorTimeout,
	})
}

func (a *AppUI) isErrorToast(t myui.Toast) bool {
	if t.Type == "error" {
		return true
	}
	tr := a.tr()
	for _, pfx := range []string{
		tr.ToastSaveFailed, tr.ToastCopyFailed, tr.ToastTrashFailed, tr.ToastAssocFailed, tr.ToastNewWinFailed,
		tr.ToastPrintFailed, tr.ToastWallpaperFail, tr.ToastOpenWithFail, tr.ToastRenameFailed,
		tr.ToastPermDelFail, tr.ToastMetadataStripFailed, tr.ToastExifSaveFailed,
	} {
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

func assetPageIndex(asset *decoder.Asset) int {
	if asset != nil && asset.PageCount > 1 && asset.PageIndex > 0 {
		return asset.PageIndex
	}
	return 0
}

func (a *AppUI) currentPageIndex() int {
	if a.State == nil {
		return 0
	}
	_, asset, _ := a.activeAsset()
	return assetPageIndex(asset)
}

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
		a.pushToastError(a.tr().SaveTimeout)
		return false
	}
}

// FlushCompletedSaves runs any finished background save's UI completion callback
// synchronously on the calling UI thread (safe to call from OnBeforeQuit after WaitForPendingSaves).
func (a *AppUI) FlushCompletedSaves() {
	a.saveFinishMu.Lock()
	fn := a.pendingSaveFinish
	a.pendingSaveFinish = nil
	a.saveFinishMu.Unlock()
	if fn != nil {
		fn()
	}
}

func (a *AppUI) copyEditedToClipboard(c *myui.Context) {
	a.commitPendingText()
	a.commitPendingCropIfActive()
	curPath := a.activeTargetPath()
	if curPath == "" || a.State.Host == nil {
		return
	}
	recipe, rot90, anns := a.effectiveExportState()
	tr := a.tr()
	_, asset, _ := a.activeAsset()
	animFrame := captureAssetAnimFrame(asset)
	pageIdx := assetPageIndex(asset)
	fromEncryptedArchive := archive.IsVirtualPath(curPath) && a.State.Playlist.IsArchiveEncrypted()

	_ = c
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
		if fromEncryptedArchive {
			a.State.MarkClipboardFromEncryptedArchive(pngBytes)
		} else {
			a.State.MarkClipboardNonSensitive()
		}
		a.pushToast(tr.ToastCopiedImg)
	}()
}

func captureAssetAnimFrame(asset *decoder.Asset) image.Image {
	if asset == nil || asset.AnimDecoder == nil {
		return nil
	}
	var pos time.Duration
	if asset.Player != nil {
		pos = asset.Player.Position()
	}
	return asset.CurrentAnimFrame(pos)
}

func (a *AppUI) captureCurrentAnimFrame() image.Image {
	_, asset, _ := a.activeAsset()
	return captureAssetAnimFrame(asset)
}

type displayICCLUTKey struct {
	active  bool
	dstProf *radiance.ICCProfile
	intent  radiance.RenderIntent
}

// shouldApplyGPUDisplayICCLUT reports whether GPU 33^3 Display ICC 3D LUT proofing should be
// enabled for this draw call. Standard SDR assets and Gain-Map SDR base layers already have
// EffectiveDisplayICCProfile() baked during CPU decoding, so enabling the GPU LUT for them
// would double-apply monitor ICC color management! Only non-GainMap HDR assets (Linear float
// or CICP PQ/HLG) rendered onto SDR proof paths (floatMode != 2) safely apply the GPU LUT.
func shouldApplyGPUDisplayICCLUT(asset *decoder.Asset, sel graderInputSelection) bool {
	if asset == nil || !asset.IsHDR() || asset.GainMap != nil {
		return false
	}
	if sel.floatMode == 2 {
		return false
	}
	return true
}

func (a *AppUI) clearAllGraderDisplayICCLUTs() {
	if a == nil {
		return
	}
	if a.grader != nil {
		a.grader.ClearDisplayICCLUT()
	}
	if a.compareGrader != nil {
		a.compareGrader.ClearDisplayICCLUT()
	}
	clear(a.displayLUTKeys)
}

func (a *AppUI) syncGraderDisplayICCLUT(grader *editor.GPUGrader, asset *decoder.Asset, sel graderInputSelection) {
	if grader == nil {
		return
	}
	if !shouldApplyGPUDisplayICCLUT(asset, sel) {
		grader.ClearDisplayICCLUT()
		if a != nil && a.displayLUTKeys != nil {
			delete(a.displayLUTKeys, grader)
		}
		return
	}
	if !radiance.ColorManagementEnabled() {
		grader.ClearDisplayICCLUT()
		if a != nil && a.displayLUTKeys != nil {
			delete(a.displayLUTKeys, grader)
		}
		return
	}
	dstProf := radiance.EffectiveDisplayICCProfile()
	if dstProf == nil || dstProf.IsSRGB() {
		grader.ClearDisplayICCLUT()
		if a != nil && a.displayLUTKeys != nil {
			delete(a.displayLUTKeys, grader)
		}
		return
	}
	key := displayICCLUTKey{
		active:  true,
		dstProf: dstProf,
		intent:  radiance.ActiveRenderIntent(),
	}
	if a != nil && grader.HasDisplayICCLUT() && a.displayLUTKeys[grader] == key {
		return
	}
	if rgba, w, h, n, ok := radiance.BuildDisplayICCLUT33Slice(); ok {
		grader.SetDisplayICCLUT(rgba, w, h, n)
		if a != nil {
			if a.displayLUTKeys == nil {
				a.displayLUTKeys = make(map[*editor.GPUGrader]displayICCLUTKey, 4)
			}
			a.displayLUTKeys[grader] = key
		}
	} else {
		grader.ClearDisplayICCLUT()
		if a != nil && a.displayLUTKeys != nil {
			delete(a.displayLUTKeys, grader)
		}
	}
}

// fitProxyNeedsFullRes reports whether a FitProxy asset should upgrade to full-resolution L0
// for the current draw call. Default Fit view stays strictly on FitProxy (never false-triggering
// from mipOversampleBias=1.02 rounding near 1.0x). Promotion triggers only on editing/Pixel Inspector,
// explicit >=1:1 scale, or after leaving FitMode when the rendered physical destination exceeds
// the FitProxy bitmap resolution by >8% (dstPhysW > availW*1.08 || dstPhysH > availH*1.08).
func fitProxyNeedsFullRes(
	asset *decoder.Asset,
	vp app.Viewport,
	dst myui.Rect,
	dpi float64,
	crop editor.CropRect,
	editing bool,
	pixelInspect bool,
) bool {
	if asset == nil || !asset.IsFitProxy() {
		return false
	}
	if editing || pixelInspect {
		return true
	}
	if vp.FitMode {
		return false
	}
	if !vp.FitWidthMode && !vp.FitHeightMode && vp.Scale >= vp.ActualScale()*0.98 {
		return true
	}
	if asset.SVG != nil || asset.Bitmap == nil {
		return false
	}
	bw, bh := asset.Bitmap.Size()
	if bw <= 0 || bh <= 0 {
		return false
	}
	if dpi <= 0 {
		dpi = 1
	}
	visW, visH := float64(bw), float64(bh)
	if vp.Rotation90%180 != 0 {
		visW, visH = visH, visW
	}
	availW := visW * crop.Width()
	availH := visH * crop.Height()
	dstPhysW := float64(dst.W) * dpi
	dstPhysH := float64(dst.H) * dpi
	return (availW > 0 && dstPhysW > availW*fitProxyUpscalePromoteRatio) ||
		(availH > 0 && dstPhysH > availH*fitProxyUpscalePromoteRatio)
}

// Recheck the live viewport after navigation settles. A new step, a return to
// Fit or closing the image invalidates the old request without a background timer.
func (a *AppUI) requestDisplayPixels(p *myui.Painter, path string, immediate bool) {
	if !immediate {
		if a.wasWindowHidden || a.osHidden.Load() {
			return
		}
		if remaining := a.State.NavigationSettleRemaining(); remaining > 0 {
			if !a.settleWakeScheduled {
				a.settleWakeScheduled = true
				p.After(remaining)
			}
			return
		}
	}
	a.State.Cache.RequestFullRes(path)
}

// requestFullResIfNeeded promotes a cached FitProxy asset to full-resolution L0 whenever
// the user switches to 1:1, zooms past the FitProxy bitmap resolution, or enters Quick Edit,
// Annotate, or Pixel Inspector.
func (a *AppUI) requestFullResIfNeeded(path string, vp app.Viewport, force bool) {
	if a == nil || a.State == nil || a.State.Cache == nil || path == "" {
		return
	}
	if force || a.isEditingMode() || a.pixelInsp.active {
		a.State.Cache.RequestFullRes(path)
		return
	}
	_, asset, _ := a.State.Cache.Get(path)
	if asset == nil || !asset.IsFitProxy() || vp.FitMode {
		return
	}
	if !vp.FitWidthMode && !vp.FitHeightMode && vp.Scale >= vp.ActualScale()*0.98 {
		a.State.Cache.RequestFullRes(path)
		return
	}
	if asset.Bitmap != nil && asset.Width > 0 && asset.Height > 0 {
		bw, bh := asset.Bitmap.Size()
		dpi := float64(vp.DeviceRatio())
		if float64(vp.Scale)*dpi*float64(asset.Width) > float64(bw)*fitProxyUpscalePromoteRatio ||
			float64(vp.Scale)*dpi*float64(asset.Height) > float64(bh)*fitProxyUpscalePromoteRatio {
			a.State.Cache.RequestFullRes(path)
		}
	}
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
	// Step cleanly into the 6-tap Lanczos-3 mip pyramid once L1 already meets/exceeds viewport
	// pixel density (~2% oversample guardband), avoiding needless full-res L0 GPU uploads on
	// 1440p/4K Fit views while keeping 16-tap Lanczos-3 strictly downscaling (zero softening).
	return shrink / mipOversampleBias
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

func (a *AppUI) resetLiveEditState() {
	a.Recipe.Reset()
	a.adjustUI.autoActive = false
	a.adjustUI.resetTransient()
	a.cropUI.rulerActive = false
	a.cropUI.rulerDragging = false
	a.cropUI.resizeExpanded = false
	a.dial.mode = DialModeStraighten
	a.editRotation90 = 0
	a.State.Viewport.Rotation90 = 0
	a.State.Viewport.FlipH = false
	a.State.Viewport.FlipV = false
	a.Annotations.ResetHard()
	a.annotateUI.SelectedIdx = -1
	a.annotateUI.EditingText = false
	a.annotateUI.TextDraft = ""
	a.annotateUI.resetActiveGestures()
	a.annotateUI.clearMosaicCache()
	a.clearGraderAssetRefs()
	a.clearStageAsyncCaches()
	a.histCache.valid = false
	a.histCache.path = ""
	a.histCache.thumb = nil
	a.histMu.Lock()
	a.histAsync.pendingValid = false
	a.histAsync.pendingPath = ""
	a.histAsync.pendingThumb = nil
	a.histAsync.readyValid = false
	a.histAsync.readyPath = ""
	a.histAsync.readyThumb = nil
	a.histMu.Unlock()
	a.adjustUI.presetCache.valid = false
	a.adjustUI.presetCache.path = ""
	a.adjustUI.presetCache.thumb = nil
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
	delete(a.thumbAlphaCache, platform.PathKey(path))
}
