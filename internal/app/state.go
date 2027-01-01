package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"aicsiy/internal/archive"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/i18n"
	"aicsiy/internal/platform"
	"aicsiy/internal/radiance"
)

// Version and VersionTag identify the current aicsiy application release.
const (
	Version    = "1.5.3"
	VersionTag = "v" + Version
)

// Mode represents the primary workspace mode.
type Mode uint8

const (
	ModeInspect Mode = iota
	ModeQuickEdit
	ModeAnnotate
)

// EditTab identifies the active tool tab inside the unified editing workspace.
type EditTab uint8

const (
	EditTabAdjust   EditTab = iota // Default: Light, Color & Film Presets (clean stage, zero crop clutter)
	EditTabCrop                    // Crop, Aspect Ratio, Rotate, Flip & Straighten Dial
	EditTabAnnotate                // Vector, Step, Text, Mosaic & Eraser Annotations
)

// ThemeMode selects the application appearance (Follow System, Dark, or Light).
type ThemeMode uint8

const (
	ThemeSystem ThemeMode = iota // 0: Follow OS light/dark appearance (default)
	ThemeDark                    // 1: Neutral Deep Charcoal Dark
	ThemeLight                   // 2: Neutral Soft Daylight Light
)

// ReadingLayout selects single-page vs dual-page manga/comic spread viewing in Inspect mode.
type ReadingLayout uint8

const (
	ReadingSingle  ReadingLayout = iota // Standard single-page view (default)
	ReadingDualLTR                      // Two-page spread, left-to-right
	ReadingDualRTL                      // Two-page spread, right-to-left (Japanese manga)
)

// DualPageSpread describes the rendered page pair for a given playlist index in dual-page reading mode.
// PartnerIdx / RightIdx is -1 when only one page is shown (single mode, wide spread w > h, or trailing odd page).
type DualPageSpread struct {
	PrimaryIdx int
	PartnerIdx int
	LeftIdx    int
	RightIdx   int
	IsPaired   bool
	IsWideSolo bool
}

// IsWideSpread reports whether an image's natural dimensions represent a horizontal double-page spread (w > h).
func IsWideSpread(w, h int) bool {
	return w > 0 && h > 0 && w > h
}

// AnimSpeedPresets lists the supported animated image playback speed multipliers.
var AnimSpeedPresets = []float64{0.25, 0.5, 1.0, 1.5, 2.0}

var themeCycleOrder = [...]ThemeMode{
	ThemeSystem,
	ThemeDark,
	ThemeLight,
}

// WindowHost abstracts OS window and system dialog operations so the entire
// UI can be tested headlessly under ui.Tester as well as driven by *mygo.Window.
type WindowHost interface {
	Minimize()
	ToggleMaximize()
	IsMaximized() bool
	Close()
	SetAlwaysOnTop(v bool)
	SetTitle(title string)
	Update(fn func())
	OpenFileDialog(onPicked func(paths []string))
	OpenFolderDialog(onPicked func(dir string))
	SaveFileDialog(defaultPath string, onPicked func(dstPath string))
	WriteClipboardImage(pngBytes []byte) error
	ReadClipboardImageOrFiles() (pngBytes []byte, filePaths []string)
	ShowInFolder(path string)
	TrashFile(path string) error
	ToggleFullScreen()
	IsFullScreen() bool
	SetWindowTheme(mode ThemeMode, dark bool)
	IsFileAssociated() bool
	RegisterFileAssociations() error
	UnregisterFileAssociations() error
	SpawnNewWindow(paths ...string) error
}

// ShellExtras is an optional WindowHost extension for desktop shell power actions
// (copying actual file objects, wallpaper, print, Open With, and Windows Default Apps).
type ShellExtras interface {
	CopyFilesToClipboard(paths []string) error
	SetWallpaper(path string) error
	PrintFile(path string) error
	ShowOpenWith(path string) error
	OpenDefaultApps() error
}

// ShellCapabilities optionally declares which platform-specific ShellExtras actions
// are supported on the current OS so unsupported entries are hidden cleanly.
type ShellCapabilities interface {
	SupportsOpenWith() bool
	SupportsPrint() bool
	SupportsWallpaper() bool
	SupportsDefaultApps() bool
}

// WallpaperHost is an optional WindowHost extension providing physical monitor geometry
// (including taskbar work area) and per-monitor desktop wallpaper placement.
type WallpaperHost interface {
	DesktopMonitors() []platform.DisplayMonitor
	SetWallpaperForMonitor(monitorID, path string) error
}

// UpdateHost is an optional WindowHost extension enabling process relaunch
// or graceful quit when applying updates in Settings -> About.
type UpdateHost interface {
	RelaunchApp()
	QuitApp()
}

// ShellThumbHost is an optional WindowHost extension managing Windows Explorer
// thumbnail handler registration for formats Windows lacks native handlers for.
type ShellThumbHost interface {
	IsShellThumbAvailable() bool
	IsShellThumbRegistered() bool
	RegisterShellThumb() error
	UnregisterShellThumb() error
}

// State holds the complete application state of an aicsiy window.
type State struct {
	Host     WindowHost
	Playlist *Playlist
	Viewport Viewport
	Compare  CompareState
	Cache    *cache.RingCache

	Mode               Mode
	EditTab            EditTab
	CropActive         bool // True when the 8-handle Crop framing overlay is active in Quick Edit (EditTabCrop)
	AnnotateOpen       bool // True when the Annotation tab is active
	PureCanvas         bool
	PureInspectorOpen  bool // Transient overlay; never reserves stage width or changes SidebarOpen.
	SidebarOpen        bool
	preEditSidebarOpen bool // Remembers Inspect mode sidebar state so ExitQuickEdit restores it faithfully
	Pinned             bool
	ThemeMode          ThemeMode
	SystemDark         bool // Tracks live OS dark/light preference (defaults to true in headless hosts)
	PaletteOpen        bool
	SettingsOpen       bool
	GalleryOpen        bool
	SettingsCat        SettingsCat
	Lang               i18n.Lang
	Settings           Settings
	SettingsPath       string
	OSLangTags         []string

	// Daily-driver browsing modes: Slideshow, Reading Layout, Animation Speed & Live Directory Watcher
	SlideshowActive       bool
	SlideshowPaused       bool
	ReadingLayout         ReadingLayout
	AnimSpeed             float64
	Watcher               *DirWatcher
	OnFileReloaded        func(path string)
	OnFilesRenamed        func(previousActive string, mapping map[string]string)
	OnColorProfileChanged func()

	// Last stage dimensions (DIPs) captured during render for keyboard-triggered zooms.
	StageW float32
	StageH float32

	// Optional hook invoked whenever the active image changes (used by metadata/palette & editor).
	OnImageChanged func(path string)
	// Optional hook invoked when an asset finishes decoding in the prefetch cache.
	OnAssetReady func(path string)
	// Optional guard invoked before external open/drop actions replace the active image while editing.
	RequestExternalOpen func(proceed func())
	// Optional dispatcher invoked when external open/drop paths arrive (enables New Window vs Replace choice).
	OnOpenTargets func(paths []string)
	// Optional hook invoked when transitioning into Quick Edit / Annotate so overlay modes & view rotation sync cleanly.
	OnEnterQuickEdit func()
	// Optional hook invoked when leaving Quick Edit / Annotate back to Inspect mode.
	OnExitQuickEdit func()
	// Optional hook invoked when Prev/Next wraps around folder boundaries or stops at first/last image.
	OnNavBoundary func(wrapped bool, toStart bool)
	// Optional hook invoked when opening or reading an encrypted archive requires a password.
	OnArchivePasswordRequired func(archivePath, entryPath string, wrongPassword bool)
	OnArchiveOpenError        func(error)
	OnArchiveReloaded         func()
	OnArchiveOpened           func(*Playlist)
	OnLanguageChanged         func(i18n.Lang)
	archiveCancel             context.CancelFunc
	openCancel                context.CancelFunc
	dateTakenCancel           context.CancelFunc
	pendingColorReload        bool
	pendingFolderRefresh      bool
	pendingFileReload         bool

	navDir              int // +1 forward / -1 backward browsing momentum for asymmetric prefetch
	lastNavigation      time.Time
	navigationUntil     atomic.Pointer[time.Time] // also read by the EXIF directory scanner
	lowResourceMode     bool
	backgroundPaused    atomic.Bool
	bgResumeMu          sync.Mutex
	bgResumeCh          chan struct{}
	memLimitHook        func(int64)
	openGen             atomic.Uint64
	pageGen             atomic.Uint64
	colorProfileGen     atomic.Uint64
	refreshBusy         atomic.Bool
	openHydrating       atomic.Bool
	hasPendingHydrate   atomic.Bool
	showFilmstripMirror atomic.Bool
	activePathKey       atomic.Pointer[string]
	compareOtherPathKey atomic.Pointer[string]
	fitMaxSide          atomic.Int32
	previewLimit        atomic.Int32
	fullNeighbor        atomic.Bool
	fullPrimary         atomic.Bool
	hydrateMu           sync.Mutex
	pendingHydrate      *Playlist
	pendingHydrateGen   uint64
	pageDimsMu           sync.RWMutex
	pageDims             map[string][2]int
	pageDimsGen          atomic.Uint64
	pageAnimated         map[string]bool
	galleryScan          galleryScan
	sensitiveClipMu      sync.Mutex
	sensitiveClipActive  bool
	sensitiveClipDigests map[[32]byte]struct{}
}

// A single step keeps the normal mode's immediate full-resolution behavior.
// Only navigation (never opening a file, reloading it, or repainting) extends the delay.
// Low Resource Mode uses a shorter single-step delay (still >100ms flip cadence) and keeps
// the full 150ms delay during continuous bursts.
const (
	navigationSettleDelay          = 150 * time.Millisecond
	lowResourceSingleSettleDelay   = 120 * time.Millisecond
	lowResourceCacheBytes          = 96 << 20
	lowResourceFitSide             = 1920
	navigationPreviewSide          = 1280
	NormalMemoryLimitBytes   int64 = 384 << 20
	LowResourceMemoryLimitBytes int64 = 224 << 20
)

// MemoryLimitForMode returns the recommended Go soft memory limit for the active mode.
func MemoryLimitForMode(lowResource bool) int64 {
	if lowResource {
		return LowResourceMemoryLimitBytes
	}
	return NormalMemoryLimitBytes
}

// SetMemoryLimitHook registers a callback invoked with MemoryLimitForMode(lowResource)
// immediately on registration and whenever Settings.LowResourceMode changes in ApplySettings.
func (s *State) SetMemoryLimitHook(fn func(int64)) {
	s.memLimitHook = fn
	if fn != nil {
		fn(MemoryLimitForMode(s.Settings.LowResourceMode))
	}
}

// BackgroundPaused reports whether background maintenance work is paused (e.g. window minimized).
func (s *State) BackgroundPaused() bool {
	return s != nil && s.backgroundPaused.Load()
}

// SetBackgroundPaused pauses or resumes non-essential background work (EXIF directory scans
// and frequent watcher fallback polls) when the window is minimized or hidden. Safe from any goroutine.
func (s *State) SetBackgroundPaused(paused bool) {
	if s == nil {
		return
	}
	prev := s.backgroundPaused.Swap(paused)
	if prev == paused {
		return
	}
	s.bgResumeMu.Lock()
	if paused {
		if s.bgResumeCh == nil {
			s.bgResumeCh = make(chan struct{})
		}
	} else if s.bgResumeCh != nil {
		close(s.bgResumeCh)
		s.bgResumeCh = nil
	}
	s.bgResumeMu.Unlock()
	if s.Watcher != nil {
		s.Watcher.SetBackgroundPaused(paused)
	}
}

func (s *State) waitWhileBackgroundPaused(ctx context.Context) bool {
	for s.backgroundPaused.Load() {
		s.bgResumeMu.Lock()
		ch := s.bgResumeCh
		if !s.backgroundPaused.Load() || ch == nil {
			s.bgResumeMu.Unlock()
			return ctx.Err() == nil
		}
		s.bgResumeMu.Unlock()
		select {
		case <-ctx.Done():
			return false
		case <-ch:
		}
	}
	return ctx.Err() == nil
}

func (s *State) clearPageDims() {
	s.StopGalleryScan()
	s.pageDimsMu.Lock()
	if len(s.pageDims) > 0 || len(s.pageAnimated) > 0 {
		s.pageAnimated = nil
		s.pageDims = nil
		s.pageDimsGen.Add(1)
	}
	s.pageDimsMu.Unlock()
}

func (s *State) recordNavigation(now time.Time) {
	burst := now.Sub(s.lastNavigation) < navigationSettleDelay
	if burst {
		until := now.Add(navigationSettleDelay)
		s.navigationUntil.Store(&until)
	} else if s.Settings.LowResourceMode {
		until := now.Add(lowResourceSingleSettleDelay)
		s.navigationUntil.Store(&until)
	} else {
		s.navigationUntil.Store(nil)
	}
	s.lastNavigation = now
}

func (s *State) resetNavigation() {
	s.lastNavigation = time.Time{}
	s.navigationUntil.Store(nil)
}

// NavigationSettleRemaining is a hint for work that can wait until
// the user stops stepping through pictures. Explicit pixel operations bypass it.
func (s *State) NavigationSettleRemaining() time.Duration {
	until := s.navigationUntil.Load()
	if until == nil {
		return 0
	}
	return max(0, time.Until(*until))
}

func (s *State) syncDecodePolicy() {
	vp := &s.Viewport
	full := (s.Settings.DefaultActual || s.Settings.LockZoom) && !vp.FitMode && !vp.FitWidthMode && !vp.FitHeightMode
	if s.Compare.Active {
		full = !s.Compare.SlotA.Viewport.FitMode || !s.Compare.SlotB.Viewport.FitMode
	}
	// During a burst the draw path rechecks the live viewport after settling.
	// Compare slots have independent zoom levels, so let each slot request its
	// own full-resolution pixels when memory is tight.
	eager := full && s.NavigationSettleRemaining() == 0
	s.fullNeighbor.Store(eager && !s.Settings.LowResourceMode)
	s.fullPrimary.Store(eager && !(s.Settings.LowResourceMode && s.Compare.Active))

	limit := 0
	if s.Settings.LowResourceMode {
		limit = lowResourceFitSide
	}
	// Only reduce the transient image when the settled view will ask for
	// original pixels. Fit views keep their normal screen-resolution target.
	if !s.Compare.Active && full && !eager && vp.Scale >= vp.ActualScale()*0.98 {
		limit = navigationPreviewSide
	}
	s.previewLimit.Store(int32(limit))
}

func (s *State) syncNotifyMirrors() {
	s.showFilmstripMirror.Store(s.Settings.ShowFilmstrip)
	s.syncDecodePolicy()
	if s.Compare.Active {
		k1 := platform.PathKey(s.CompareFocusedPath())
		k2 := platform.PathKey(s.CompareOtherPath())
		s.activePathKey.Store(&k1)
		s.compareOtherPathKey.Store(&k2)
		return
	}
	k := platform.PathKey(s.Playlist.Current())
	empty := ""
	s.activePathKey.Store(&k)
	s.compareOtherPathKey.Store(&empty)
}

// SyncFitProxyHint updates the physical viewport longest-side hint used for FitProxy neighbor
// scaling and full-res neighbor policy (safe to call on every UI frame).
func (s *State) SyncFitProxyHint(stageW, stageH float32, dpi float64) {
	if s == nil {
		return
	}
	if dpi <= 0 {
		dpi = 1
	}
	phys := int(math.Ceil(max(float64(stageW), float64(stageH)) * dpi))
	if phys > 0 {
		phys = min(max(phys, 1440), 3840)
		s.fitMaxSide.Store(int32(phys))
	}
	s.syncDecodePolicy()
}

// FitProxyMaxSide returns the current physical viewport longest-side hint for FitProxy scaling/demotion.
func (s *State) FitProxyMaxSide() int {
	side := int(s.fitMaxSide.Load())
	if side <= 0 {
		side = 2048
	}
	if limit := int(s.previewLimit.Load()); limit > 0 {
		return min(side, limit)
	}
	return side
}

func (s *State) shouldNotifyAssetReady(path string) bool {
	if s.showFilmstripMirror.Load() {
		return true
	}
	pk := platform.PathKey(path)
	if p := s.activePathKey.Load(); p != nil && *p != "" {
		if *p == pk {
			return true
		}
		if o := s.compareOtherPathKey.Load(); o != nil && *o != "" && *o == pk {
			return true
		}
		return false
	}
	return true
}

func (s *State) bindPlaylistHooks() {
	if s == nil || s.Playlist == nil {
		return
	}
	s.StopGalleryScan()
	s.Playlist.DimsLookup = s.lookupPathDims
	s.Playlist.animationLookup = s.lookupAnimation
	s.Playlist.invalidateInfo = func(path string) {
		s.invalidateGalleryInfo(path)
		if s.OnFileReloaded != nil {
			s.OnFileReloaded(path)
		}
	}
	s.Playlist.DimsGen = func() uint64 {
		return s.pageDimsGen.Load()
	}
}

// NewState initializes a new State with a directional momentum prefetch pool (2 ahead, 1 behind).
func NewState(host WindowHost) *State {
	defCfg := DefaultSettings()
	s := &State{
		Host:       host,
		Playlist:   NewPlaylist(),
		Viewport:   NewViewport(),
		Mode:       ModeInspect,
		EditTab:    EditTabAdjust,
		CropActive: false,
		ThemeMode:  defCfg.ThemeMode,
		SystemDark: true,
		Settings:   defCfg,
		AnimSpeed:  1.0,
		navDir:     1,
	}
	s.bindPlaylistHooks()
	s.showFilmstripMirror.Store(defCfg.ShowFilmstrip)
	workers := min(max(runtime.GOMAXPROCS(0)/4, 1), 2)
	rawPreview := func(ctx context.Context, path string) (*decoder.Asset, error) {
		if decoder.IsRAWFastProxyCandidate(path) {
			// Skip color-mismatched embedded JPEG preview when fast same-source true-RAW backend is active.
			// Uses IsRAWFastProxyCandidate so non-RAW opens never eagerly load aicsiy-raw.dll.
			return nil, nil
		}
		return decoder.OpenRAWPreview(ctx, path)
	}
	s.Cache = cache.NewRingCache(2, workers, decoder.Decode, func(path string) {
		s.rememberCachedGalleryInfo(path)
		if s.OnAssetReady != nil {
			s.OnAssetReady(path)
		}
		if s.Host != nil && s.shouldNotifyAssetReady(path) {
			s.Host.Update(func() {})
		}
	}, rawPreview)
	s.Cache.SkipBackground = skipCloudFile
	s.Cache.PrimaryFitDecode = func(ctx context.Context, path string, maxSide int) (*decoder.Asset, error) {
		if !decoder.IsRAWFastProxyCandidate(path) {
			return nil, nil
		}
		return decoder.DecodeRAWFitProxy(ctx, path)
	}
	s.Cache.NeighborFitDecode = decoder.DecodeFitProxy
	s.Cache.FitOrFullDecode = decoder.DecodeForDisplay
	s.Cache.FitProxyMaxSide = s.FitProxyMaxSide
	s.Cache.FullNeighborMode = s.fullNeighbor.Load
	s.Cache.FullPrimaryMode = s.fullPrimary.Load
	s.Cache.PrimaryFitOnDemand = true
	return s
}

// LoadUserSettings loads persisted preferences from path and applies them to State.
func (s *State) LoadUserSettings(path string, osTags []string) {
	s.SettingsPath = path
	s.OSLangTags = append([]string(nil), osTags...)
	s.Settings = LoadSettings(path)
	s.ApplySettings()
}

// ApplySettings synchronizes runtime State fields from s.Settings.
func (s *State) ApplySettings() {
	s.Settings.Sanitize()
	s.ThemeMode = s.Settings.ThemeMode
	s.Pinned = s.Settings.AlwaysOnTop
	s.Viewport.Pixelated = s.Settings.Pixelated
	s.Viewport.NoUpscaleFit = s.Settings.FitNoUpscale
	s.Compare.SlotA.Viewport.Pixelated = s.Settings.Pixelated
	s.Compare.SlotA.Viewport.NoUpscaleFit = s.Settings.FitNoUpscale
	s.Compare.SlotB.Viewport.Pixelated = s.Settings.Pixelated
	s.Compare.SlotB.Viewport.NoUpscaleFit = s.Settings.FitNoUpscale
	radiance.SetColorManagementEnabled(s.Settings.ColorManagement)
	archive.SetCustomCLI(s.Settings.ArchiveCLIPath)
	archive.SetEncodingOverride(s.Settings.ArchiveEncoding)
	archive.SetSpillQuotaMB(s.Settings.ArchiveSpillQuotaMB)
	sortChanged := s.Playlist.SortMode() != s.Settings.SortMode || s.Playlist.SortDesc() != s.Settings.SortDesc
	if sortChanged {
		s.Playlist.SetSort(s.Settings.SortMode, s.Settings.SortDesc)
	}
	resourceChanged := s.lowResourceMode != s.Settings.LowResourceMode
	if resourceChanged {
		s.lowResourceMode = s.Settings.LowResourceMode
		s.resetNavigation()
		s.syncDecodePolicy()
		budget := cache.DefaultMaxCacheBytes
		if s.Settings.LowResourceMode {
			budget = lowResourceCacheBytes
		}
		s.Cache.SetLowResourceMode(s.Settings.LowResourceMode)
		s.Cache.SetMaxBytes(budget)
		if s.memLimitHook != nil {
			s.memLimitHook(MemoryLimitForMode(s.Settings.LowResourceMode))
		}
	}
	if sortChanged || resourceChanged {
		s.RestorePrefetch()
	}
	if s.Settings.SortMode == SortByDateTaken {
		if sortChanged || resourceChanged || s.dateTakenCancel == nil {
			s.scheduleDateTakenScan()
		}
	} else {
		s.cancelDateTakenScan()
	}
	s.showFilmstripMirror.Store(s.Settings.ShowFilmstrip)
	if s.Host != nil {
		s.Host.SetWindowTheme(s.ThemeMode, s.EffectiveDark())
		s.Host.SetAlwaysOnTop(s.Pinned)
	}
	prevLang := s.Lang
	if s.Settings.Language == "auto" {
		s.Lang = i18n.DetectFromTags(s.OSLangTags)
	} else if lang, ok := i18n.ParseLangCode(s.Settings.Language); ok {
		s.Lang = lang
	} else {
		s.Lang = i18n.DetectFromTags(s.OSLangTags)
	}
	if s.Lang != prevLang && s.OnLanguageChanged != nil {
		s.OnLanguageChanged(s.Lang)
	}
}

// StartWatcher enables live directory & active-file change detection without locking folder handles
// or executing synchronous os.ReadDir / os.Stat on the UI thread.
func (s *State) StartWatcher() {
	if s.Watcher != nil {
		return
	}
	s.Watcher = NewDirWatcher(
		func() {
			if s.Host != nil {
				s.Host.Update(func() {
					if s.Playlist.IsArchive() {
						if arc := s.Playlist.ArchivePath(); arc != "" {
							gen := s.openGen.Load()
							go func(arcPath string, expectGen uint64) {
								if _, err := os.Stat(arcPath); errors.Is(err, os.ErrNotExist) {
									s.Host.Update(func() {
										if s.openGen.Load() != expectGen || !s.Playlist.IsArchive() || !platform.EqualPath(s.Playlist.ArchivePath(), arcPath) {
											return
										}
										if s.Mode == ModeInspect {
											s.CloseImage()
										} else {
											s.pendingFolderRefresh = true
										}
									})
								}
							}(arc, gen)
						}
						return
					}
					s.RefreshFolderAsync()
				})
			}
		},
		func(path string) {
			if s.Host != nil {
				s.Host.Update(func() {
					if platform.EqualPath(archive.ContainerPath(s.Playlist.Current()), path) {
						s.reloadWatchedFile()
						return
					}
					if s.Compare.Active && (platform.EqualPath(s.Compare.SlotA.Path, path) || platform.EqualPath(s.Compare.SlotB.Path, path)) {
						s.reloadWatchedCompareSlot(path)
					}
				})
			}
		},
	)
	s.syncWatcher()
	if s.backgroundPaused.Load() && s.Watcher != nil {
		s.Watcher.SetBackgroundPaused(true)
	}
}

func (s *State) syncWatcher() {
	if s.Watcher == nil {
		return
	}
	if s.Playlist.IsArchive() {
		arc := s.Playlist.ArchivePath()
		s.Watcher.Track(filepath.Dir(arc), arc)
		s.Watcher.SetSecondaryPath("")
		return
	}
	if s.Compare.Active {
		primary := s.Compare.SlotA.Path
		if primary == "" {
			primary = s.Playlist.Current()
		}
		secondary := s.Compare.SlotB.Path
		if archive.IsVirtualPath(secondary) {
			secondary = ""
		}
		dir := s.Playlist.Dir()
		if dir == "" && primary != "" && !archive.IsVirtualPath(primary) {
			dir = filepath.Dir(primary)
		}
		s.Watcher.Track(dir, primary)
		s.Watcher.SetSecondaryPath(secondary)
		return
	}
	s.Watcher.Track(s.Playlist.Dir(), s.Playlist.Current())
	s.Watcher.SetSecondaryPath("")
}

func (s *State) reloadWatchedCompareSlot(path string) {
	if s.Mode != ModeInspect {
		s.pendingFileReload = true
		return
	}
	if path != "" && s.Cache != nil {
		s.Cache.Invalidate(path)
	}
	s.syncPrefetch()
	s.syncWatcher()
	if path != "" && s.OnFileReloaded != nil {
		s.OnFileReloaded(path)
	}
}

func (s *State) closeActiveArchiveIfDifferent(nextArchive string) {
	if !s.Playlist.IsArchive() {
		return
	}
	prev := s.Playlist.ArchivePath()
	if prev == "" {
		return
	}
	if nextArchive != "" && platform.EqualPath(prev, nextArchive) {
		return
	}
	archive.CloseSession(prev)
}

// SetSort updates the playlist sort order, persists it to settings, and refreshes prefetch.
// When SortByDateTaken is chosen, EXIF DateTimeOriginal timestamps are populated asynchronously off the UI thread.
func (s *State) SetSort(mode SortMode, desc bool) {
	if mode > SortByShuffle {
		mode = SortByName
	}
	s.Settings.SortMode = mode
	s.Settings.SortDesc = desc
	s.Playlist.SetSort(mode, desc)
	if mode == SortByDateTaken {
		s.scheduleDateTakenScan()
	} else {
		s.cancelDateTakenScan()
	}
	s.syncPrefetch()
	s.PersistSettings()
}

// Reshuffle re-rolls the playlist shuffle order, activates SortByShuffle, updates prefetch, and persists.
func (s *State) Reshuffle() {
	s.cancelDateTakenScan()
	s.Settings.SortMode = SortByShuffle
	s.Playlist.Reshuffle()
	s.syncPrefetch()
	s.PersistSettings()
}

// SetArchiveEncoding updates the archive filename encoding override, forwards it to archive.SetEncodingOverride,
// and persists it to settings.json.
func (s *State) SetArchiveEncoding(enc string) {
	s.Settings.ArchiveEncoding = sanitizeArchiveEncoding(enc)
	archive.SetEncodingOverride(s.Settings.ArchiveEncoding)
	s.PersistSettings()
}

func (s *State) cancelDateTakenScan() {
	if s.dateTakenCancel != nil {
		s.dateTakenCancel()
		s.dateTakenCancel = nil
	}
}

func (s *State) scheduleDateTakenScan() {
	s.cancelDateTakenScan()
	if s.Host == nil || s.Playlist.SortMode() != SortByDateTaken {
		return
	}
	pending := s.Playlist.PendingDateTakenPaths()
	if len(pending) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.dateTakenCancel = cancel
	gen := s.openGen.Load()
	host := s.Host
	// Applying dates sorts the entire playlist. Batch more of a large directory
	// at once and bound the time to the first visible result on slow disks.
	batchCap := min(512, max(32, len(pending)/32))
	flushInterval := 80 * time.Millisecond
	if s.Settings.LowResourceMode {
		flushInterval *= 2
	}
	go func() {
		batch := make(map[string]int64, batchCap)
		lastFlush := time.Now()
		flush := func() {
			if len(batch) == 0 || ctx.Err() != nil {
				return
			}
			send := batch
			batch = make(map[string]int64, batchCap)
			lastFlush = time.Now()
			host.Update(func() {
				if ctx.Err() != nil || s.openGen.Load() != gen || s.Playlist.SortMode() != SortByDateTaken {
					return
				}
				if s.Playlist.ApplyDateTaken(send) {
					s.syncPrefetch()
				}
			})
		}
		for _, p := range pending {
			if !s.waitWhileBackgroundPaused(ctx) {
				return
			}
			for delay := s.NavigationSettleRemaining(); delay > 0; delay = s.NavigationSettleRemaining() {
				select {
				case <-ctx.Done():
					return
				case <-time.After(delay):
				}
			}
			if !s.waitWhileBackgroundPaused(ctx) || s.openGen.Load() != gen {
				return
			}
			if skipCloudFile(p) {
				continue
			}
			if ts, ok := ReadDateTakenUnix(ctx, p); ok {
				batch[p] = ts
			} else {
				batch[p] = 0
			}
			if len(batch) >= batchCap || time.Since(lastFlush) >= flushInterval {
				flush()
			}
		}
		flush()
	}()
}

// EffectiveAnimSpeed returns the active animated image playback speed multiplier (default 1.0, clamped [0.25..2.0]).
func (s *State) EffectiveAnimSpeed() float64 {
	if s.AnimSpeed <= 0 {
		return 1.0
	}
	if s.AnimSpeed < 0.25 {
		return 0.25
	}
	if s.AnimSpeed > 2.0 {
		return 2.0
	}
	return s.AnimSpeed
}

// SetAnimSpeed sets the animated image playback speed multiplier (clamped to [0.25, 2.0], <=0 resets to 1.0).
func (s *State) SetAnimSpeed(speed float64) float64 {
	if speed <= 0 {
		speed = 1.0
	} else if speed < 0.25 {
		speed = 0.25
	} else if speed > 2.0 {
		speed = 2.0
	}
	s.AnimSpeed = speed
	return s.AnimSpeed
}

// CycleAnimSpeed advances AnimSpeed through AnimSpeedPresets (0.25 -> 0.5 -> 1.0 -> 1.5 -> 2.0 -> 0.25).
func (s *State) CycleAnimSpeed() float64 {
	cur := s.EffectiveAnimSpeed()
	for i, v := range AnimSpeedPresets {
		if cur < v-1e-6 {
			return s.SetAnimSpeed(v)
		}
		if math.Abs(cur-v) <= 1e-6 {
			return s.SetAnimSpeed(AnimSpeedPresets[(i+1)%len(AnimSpeedPresets)])
		}
	}
	return s.SetAnimSpeed(AnimSpeedPresets[0])
}

// SetReadingLayout switches between Single, Dual LTR, and Dual RTL reading layouts and syncs prefetch.
func (s *State) SetReadingLayout(layout ReadingLayout) {
	if layout > ReadingDualRTL {
		layout = ReadingSingle
	}
	if s.ReadingLayout == layout {
		return
	}
	s.ReadingLayout = layout
	s.syncPrefetch()
}

// CycleReadingLayout cycles ReadingSingle -> ReadingDualLTR -> ReadingDualRTL -> ReadingSingle.
func (s *State) CycleReadingLayout() ReadingLayout {
	next := ReadingLayout((uint8(s.ReadingLayout) + 1) % 3)
	s.SetReadingLayout(next)
	return next
}

// ToggleDualPage toggles between ReadingSingle and ReadingDualLTR (or exits Dual back to Single).
func (s *State) ToggleDualPage() ReadingLayout {
	if s.ReadingLayout == ReadingSingle {
		s.SetReadingLayout(ReadingDualLTR)
	} else {
		s.SetReadingLayout(ReadingSingle)
	}
	return s.ReadingLayout
}

// SetPageDims records known natural pixel dimensions for path (optional fast hint for DualPagePair & resolution filters).
func (s *State) SetPageDims(path string, w, h int) {
	if path == "" || w <= 0 || h <= 0 {
		return
	}
	key := platform.PathKey(path)
	want := [2]int{w, h}
	s.pageDimsMu.Lock()
	if s.pageDims == nil {
		s.pageDims = make(map[string][2]int)
	}
	if prev, ok := s.pageDims[key]; !ok || prev != want {
		s.pageDims[key] = want
		s.pageDimsGen.Add(1)
	}
	s.pageDimsMu.Unlock()
}

func (s *State) lookupPathDims(p string) (w, h int, ok bool) {
	if p == "" {
		return 0, 0, false
	}
	s.pageDimsMu.RLock()
	dims, found := s.pageDims[platform.PathKey(p)]
	s.pageDimsMu.RUnlock()
	if found && dims[0] > 0 && dims[1] > 0 {
		return dims[0], dims[1], true
	}
	if s.Cache != nil {
		if st, asset, _ := s.Cache.Get(p); st == cache.StateReady && asset != nil {
			if sw, sh := asset.SourceDimensions(); sw > 0 && sh > 0 {
				return sw, sh, true
			}
			if asset.Width > 0 && asset.Height > 0 {
				return asset.Width, asset.Height, true
			}
		}
	}
	return 0, 0, false
}

func (s *State) lookupPageDims(index int) (w, h int, ok bool) {
	return s.lookupPathDims(s.Playlist.At(index))
}

// DualPagePair computes the left/right playlist indices to render for playlist index in dual-page mode.
// Wide double-page spreads (w > h) automatically display solo (IsWideSolo=true), and a portrait page
// preceding a wide spread is also displayed solo so the spread starts cleanly on its own view.
func (s *State) DualPagePair(index int) DualPageSpread {
	n := s.Playlist.Len()
	if index < 0 || index >= n {
		return DualPageSpread{PrimaryIdx: -1, PartnerIdx: -1, LeftIdx: -1, RightIdx: -1}
	}
	if s.ReadingLayout == ReadingSingle || n <= 1 {
		return DualPageSpread{PrimaryIdx: index, PartnerIdx: -1, LeftIdx: index, RightIdx: -1}
	}
	if w, h, ok := s.lookupPageDims(index); ok && IsWideSpread(w, h) {
		return DualPageSpread{PrimaryIdx: index, PartnerIdx: -1, LeftIdx: index, RightIdx: -1, IsWideSolo: true}
	}
	partner := index + 1
	if partner >= n {
		return DualPageSpread{PrimaryIdx: index, PartnerIdx: -1, LeftIdx: index, RightIdx: -1}
	}
	if pw, ph, ok := s.lookupPageDims(partner); ok && IsWideSpread(pw, ph) {
		return DualPageSpread{PrimaryIdx: index, PartnerIdx: -1, LeftIdx: index, RightIdx: -1}
	}
	if s.ReadingLayout == ReadingDualRTL {
		return DualPageSpread{
			PrimaryIdx: index,
			PartnerIdx: partner,
			LeftIdx:    partner,
			RightIdx:   index,
			IsPaired:   true,
		}
	}
	return DualPageSpread{
		PrimaryIdx: index,
		PartnerIdx: partner,
		LeftIdx:    index,
		RightIdx:   partner,
		IsPaired:   true,
	}
}

// StepDualPage advances (+1) or rewinds (-1) by one spread (2 pages when paired, 1 page for wide spreads or single mode).
func (s *State) StepDualPage(delta int) bool {
	if s.Mode != ModeInspect || delta == 0 || s.Playlist.Len() <= 1 {
		return false
	}
	if s.ReadingLayout == ReadingSingle {
		if delta > 0 {
			return s.NextImage()
		}
		return s.PrevImage()
	}
	cur := s.Playlist.Index()
	n := s.Playlist.Len()
	if delta > 0 {
		spread := s.DualPagePair(cur)
		step := 1
		if spread.IsPaired {
			step = 2
		}
		next := cur + step
		if next >= n {
			if !s.Settings.LoopNavigation {
				if s.OnNavBoundary != nil {
					s.OnNavBoundary(false, false)
				}
				return false
			}
			next = 0
			if s.JumpTo(next) {
				if s.OnNavBoundary != nil {
					s.OnNavBoundary(true, true)
				}
				return true
			}
			return false
		}
		return s.JumpTo(next)
	}
	// Stepping backward: step 2 pages unless cur-1 or cur-2 is a wide solo spread.
	if cur <= 0 {
		if !s.Settings.LoopNavigation {
			if s.OnNavBoundary != nil {
				s.OnNavBoundary(false, true)
			}
			return false
		}
		last := n - 1
		if last > 0 && s.DualPagePair(last-1).IsPaired {
			last--
		}
		if s.JumpTo(last) {
			if s.OnNavBoundary != nil {
				s.OnNavBoundary(true, false)
			}
			return true
		}
		return false
	}
	target := cur - 2
	if target < 0 || !s.DualPagePair(target).IsPaired {
		target = cur - 1
	}
	return s.JumpTo(target)
}

// RefreshFolder re-scans the active folder synchronously (preserving explicit multi-file lists).
func (s *State) RefreshFolder() bool {
	if s.Mode != ModeInspect {
		s.pendingFolderRefresh = true
		return false
	}
	if s.Playlist.IsArchive() {
		arc := s.Playlist.ArchivePath()
		return s.OpenArchive(arc, archive.ActivePassword(arc)) == nil
	}
	previous := s.comparePlaylistSlots()
	changed, activeRemoved := s.Playlist.Refresh()
	return s.finishRefresh(changed, activeRemoved, previous)
}

// RefreshFolderAsync scans the active folder completely off the UI thread and applies the resulting
// snapshot back on the UI thread with zero frame drops even in 10k+ image directories.
func (s *State) RefreshFolderAsync() {
	if s.Mode != ModeInspect {
		s.pendingFolderRefresh = true
		return
	}
	if s.Playlist.IsArchive() {
		arc := s.Playlist.ArchivePath()
		s.requestArchive(arc, archive.ActivePassword(arc), nil)
		return
	}
	if s.Host == nil {
		s.RefreshFolder()
		return
	}
	if !s.refreshBusy.CompareAndSwap(false, true) {
		return
	}
	cfg := s.Playlist.ScanConfig()
	gen := s.openGen.Load()
	go func() {
		defer s.refreshBusy.Store(false)
		fresh, ok := ScanDirectorySnapshot(cfg)
		if !ok || s.openGen.Load() != gen {
			return
		}
		s.Host.Update(func() {
			if s.openGen.Load() != gen {
				return
			}
			if s.Mode != ModeInspect {
				s.pendingFolderRefresh = true
				return
			}
			previous := s.comparePlaylistSlots()
			changed, activeRemoved := s.Playlist.ApplySnapshot(fresh)
			if cfg.SortMode != s.Settings.SortMode || cfg.SortDesc != s.Settings.SortDesc ||
				s.Playlist.SortMode() != s.Settings.SortMode || s.Playlist.SortDesc() != s.Settings.SortDesc ||
				(cfg.SortMode == SortByShuffle && cfg.ShuffleSeed != s.Playlist.ShuffleSeed()) {
				s.Playlist.SetSort(s.Settings.SortMode, s.Settings.SortDesc)
				changed = true
			}
			s.finishRefresh(changed, activeRemoved, previous)
		})
	}()
}

// Picked or dropped images can live outside the playlist. Only replace slots
// whose files actually disappeared from the list during this update.
func (s *State) comparePlaylistSlots() [2]bool {
	if !s.Compare.Active {
		return [2]bool{}
	}
	return [2]bool{s.Playlist.IndexOf(s.Compare.SlotA.Path) >= 0, s.Playlist.IndexOf(s.Compare.SlotB.Path) >= 0}
}

func (s *State) reconcileCompareSlotsAfterPlaylistChange(previous [2]bool) {
	if !s.Compare.Active {
		return
	}
	if s.Playlist.Len() == 0 {
		s.clearCompareState()
		return
	}
	if previous[CompareSlotA] && s.Playlist.IndexOf(s.Compare.SlotA.Path) < 0 {
		s.Compare.SlotA.Path = s.Playlist.Current()
		s.Compare.SlotA.Viewport = newCompareViewport(s.Viewport)
	}
	if previous[CompareSlotB] && s.Playlist.IndexOf(s.Compare.SlotB.Path) < 0 {
		alt := s.Playlist.Current()
		if idx := s.Playlist.IndexOf(s.Compare.SlotA.Path); idx >= 0 {
			alt = ""
			if s.Playlist.Len() > 1 {
				alt = s.Playlist.At((idx + 1) % s.Playlist.Len())
			}
		}
		s.Compare.SlotB.Path = alt
		s.Compare.SlotB.Viewport = newCompareViewport(s.Viewport)
	}
}

func (s *State) finishRefresh(changed, activeRemoved bool, previous [2]bool) bool {
	s.StopGalleryScan()
	if s.Playlist.SortMode() == SortByDateTaken {
		s.scheduleDateTakenScan()
	}
	if !changed {
		return false
	}
	if s.Playlist.Len() == 0 {
		s.CloseImage()
		return true
	}
	s.reconcileCompareSlotsAfterPlaylistChange(previous)
	if activeRemoved {
		s.onActiveChanged()
	} else {
		s.syncPrefetch()
		s.syncWatcher()
	}
	return true
}

func (s *State) reloadWatchedFile() {
	if s.Mode != ModeInspect {
		s.pendingFileReload = true
	} else if s.Playlist.IsArchive() {
		s.RefreshFolderAsync()
	} else {
		s.ReloadCurrentFile()
	}
}

// ColorProfileGen returns a monotonically increasing generation bumped whenever display ICC / color management reloads.
func (s *State) ColorProfileGen() uint64 {
	if s == nil {
		return 0
	}
	return s.colorProfileGen.Load()
}

func (s *State) ReloadColorManagedImages() {
	if s.Mode != ModeInspect {
		s.pendingColorReload = true
		return
	}
	s.colorProfileGen.Add(1)
	s.Cache.Clear()
	if s.OnColorProfileChanged != nil {
		s.OnColorProfileChanged()
	}
	s.ReloadCurrentFile()
}

func (s *State) ReloadCurrentFile() {
	cur := s.Playlist.Current()
	if cur == "" && !s.Compare.Active {
		return
	}
	s.pageGen.Add(1)
	if s.Compare.Active {
		for _, sl := range s.CompareActiveSlots() {
			if p := s.CompareSlotRef(sl).Path; p != "" {
				s.Cache.Invalidate(p)
			}
		}
	}
	if cur != "" {
		s.invalidateGalleryInfo(cur)
	}
	s.syncPrefetch()
	s.syncWatcher()
	if cur != "" && s.OnFileReloaded != nil {
		s.OnFileReloaded(cur)
	}
}

// RestorePrefetch re-synchronizes the cache prefetch window for the active or compare slots.
func (s *State) RestorePrefetch() {
	if s.HasImage() {
		s.syncPrefetch()
	}
}

// ReloadSDRCache evicts SDR entries while preserving HDR entries, then restores active/compare prefetch slots.
func (s *State) ReloadSDRCache() {
	s.colorProfileGen.Add(1)
	if s.Cache != nil {
		s.Cache.InvalidateSDR()
	}
	if s.OnColorProfileChanged != nil {
		s.OnColorProfileChanged()
	}
	s.syncPrefetch()
}

// StepPage advances or rewinds a multi-page TIFF or multi-size ICO asset cleanly,
// decoding multi-page TIFF pages asynchronously off the UI thread with stale-generation guards.
func (s *State) StepPage(delta int) bool {
	cur := s.Playlist.Current()
	if s.Mode != ModeInspect || cur == "" || delta == 0 {
		return false
	}
	_, asset, _ := s.CurrentAsset()
	if asset == nil || !asset.HasPages() {
		return false
	}
	next := (asset.PageIndex + delta) % asset.PageCount
	if next < 0 {
		next += asset.PageCount
	}
	if next == asset.PageIndex {
		return false
	}
	if s.Host != nil && asset.Format == decoder.FormatTIFF {
		gen := s.pageGen.Add(1)
		openGen := s.openGen.Load()
		host := s.Host
		go func() {
			nextAsset, err := asset.LoadPage(next)
			if err != nil || nextAsset == nil {
				return
			}
			host.Update(func() {
				if s.pageGen.Load() != gen || s.openGen.Load() != openGen || !platform.EqualPath(s.Playlist.Current(), cur) {
					nextAsset.Close()
					return
				}
				nextAsset.Path = cur
				s.Cache.ReplaceAsset(cur, nextAsset)
			})
		}()
		return true
	}
	nextAsset, err := asset.LoadPage(next)
	if err != nil || nextAsset == nil {
		return false
	}
	nextAsset.Path = cur
	s.Cache.ReplaceAsset(cur, nextAsset)
	return true
}

// RenameCurrent renames the active image file on disk cleanly and updates playlist & cache.
func (s *State) RenameCurrent(newBaseName string) (string, error) {
	cur := s.Playlist.Current()
	if cur == "" {
		return "", fmt.Errorf("no active image")
	}
	if s.Playlist.IsArchive() || archive.IsVirtualPath(cur) {
		return "", fmt.Errorf("cannot rename files inside an archive")
	}
	name := strings.TrimSpace(newBaseName)
	if name == "" || strings.ContainsAny(name, `/\:*?"<>|`) {
		return "", fmt.Errorf("invalid filename %q", name)
	}
	if filepath.Ext(name) == "" {
		name += filepath.Ext(cur)
	}
	dst := filepath.Join(filepath.Dir(cur), name)
	if dst == cur {
		return cur, nil
	}
	if existing, err := os.Lstat(dst); err == nil {
		source, err := os.Lstat(cur)
		if err != nil || !strings.EqualFold(dst, cur) || !os.SameFile(source, existing) {
			return "", fmt.Errorf("file already exists: %s", name)
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if s.Watcher != nil {
		s.Watcher.SuppressPath(cur, 2*time.Second)
		s.Watcher.SuppressPath(dst, 2*time.Second)
	}
	hadInFlight := false
	if status, _, _ := s.CurrentAsset(); status != cache.StateReady {
		s.Cache.Invalidate(cur)
		hadInFlight = true
	}
	var renameErr error
	var retryBackoffs []time.Duration
	if hadInFlight {
		// Give a just-canceled background decode goroutine a brief chance to close its file handle on Windows.
		retryBackoffs = []time.Duration{0, time.Millisecond, 2 * time.Millisecond, 3 * time.Millisecond}
	} else {
		retryBackoffs = []time.Duration{time.Millisecond}
	}
	for attempt := 0; attempt <= len(retryBackoffs); attempt++ {
		renameErr = os.Rename(cur, dst)
		if renameErr == nil || os.IsNotExist(renameErr) || os.IsExist(renameErr) {
			break
		}
		if attempt < len(retryBackoffs) {
			if d := retryBackoffs[attempt]; d <= 0 {
				runtime.Gosched()
			} else {
				time.Sleep(d)
			}
		}
	}
	if renameErr != nil {
		s.syncPrefetch()
		return "", renameErr
	}
	if s.Watcher != nil {
		s.Watcher.MarkDirSynced(2 * time.Second)
	}
	wasHydrating := s.openHydrating.Load()
	s.openGen.Add(1)
	s.pageGen.Add(1)
	s.clearPendingHydration()
	s.Cache.RenameReady(cur, dst)
	s.Playlist.RenamePath(cur, dst)
	s.pageDimsMu.Lock()
	if s.pageDims != nil {
		oldKey := platform.PathKey(cur)
		if anim, ok := s.pageAnimated[oldKey]; ok {
			delete(s.pageAnimated, oldKey)
			s.pageAnimated[platform.PathKey(dst)] = anim
		}
		if d, ok := s.pageDims[oldKey]; ok {
			delete(s.pageDims, oldKey)
			s.pageDims[platform.PathKey(dst)] = d
			s.pageDimsGen.Add(1)
		}
	}
	s.pageDimsMu.Unlock()
	if s.OnFilesRenamed != nil {
		s.OnFilesRenamed(cur, map[string]string{platform.PathKey(cur): dst})
	}
	s.onActiveChanged()
	if wasHydrating && s.Host != nil && !s.Playlist.IsExplicitList() {
		s.RefreshFolderAsync()
	}
	return dst, nil
}

// DeleteCurrent moves the active image to the Recycle Bin (permanent=false) or deletes it permanently
// (permanent=true), suppressing and syncing the directory watcher baseline via MarkDirSynced.
func (s *State) DeleteCurrent(permanent bool) (string, error) {
	cur := s.Playlist.Current()
	if cur == "" {
		return "", fmt.Errorf("no active image")
	}
	if s.Playlist.IsArchive() || archive.IsVirtualPath(cur) {
		return "", fmt.Errorf("cannot delete files inside an archive")
	}
	if s.Watcher != nil {
		s.Watcher.SuppressPath(cur, 2*time.Second)
	}
	if permanent {
		if err := os.Remove(cur); err != nil {
			return "", err
		}
	} else {
		if s.Host == nil {
			return "", fmt.Errorf("trash requires a desktop window host")
		}
		if err := s.Host.TrashFile(cur); err != nil {
			return "", err
		}
	}
	if s.Watcher != nil {
		s.Watcher.MarkDirSynced(2 * time.Second)
	}
	if s.Cache != nil {
		s.Cache.Invalidate(cur)
	}
	s.RemovePathFromPlaylist(cur)
	return cur, nil
}

// PersistSettings saves s.Settings asynchronously to s.SettingsPath if configured.
func (s *State) PersistSettings() {
	s.showFilmstripMirror.Store(s.Settings.ShowFilmstrip)
	if s.SettingsPath != "" {
		SaveSettingsAsync(s.SettingsPath, s.Settings)
	}
}

// EffectiveDark reports whether the active UI appearance is dark (resolving ThemeSystem via SystemDark).
func (s *State) EffectiveDark() bool {
	switch s.ThemeMode {
	case ThemeDark:
		return true
	case ThemeLight:
		return false
	default:
		return s.SystemDark
	}
}

// SetSystemDark updates the live OS dark/light preference and syncs the host window if ThemeSystem is active.
func (s *State) SetSystemDark(dark bool) {
	if s.SystemDark == dark {
		return
	}
	s.SystemDark = dark
	if s.ThemeMode == ThemeSystem && s.Host != nil {
		s.Host.SetWindowTheme(s.ThemeMode, s.EffectiveDark())
	}
}

// SetThemeMode updates the application theme mode, syncs native OS window framing live, and persists.
func (s *State) SetThemeMode(mode ThemeMode) {
	if mode > ThemeLight {
		mode = ThemeSystem
	}
	s.ThemeMode = mode
	s.Settings.ThemeMode = mode
	if s.Host != nil {
		s.Host.SetWindowTheme(mode, s.EffectiveDark())
	}
	s.PersistSettings()
}

// CycleThemeMode cycles Follow System -> Dark -> Light and persists.
func (s *State) CycleThemeMode() {
	for i, m := range themeCycleOrder {
		if m == s.ThemeMode {
			s.SetThemeMode(themeCycleOrder[(i+1)%len(themeCycleOrder)])
			return
		}
	}
	s.SetThemeMode(ThemeSystem)
}

// ActiveInsets returns the Safe Stage Inset margins for the current mode.
func (s *State) ActiveInsets() SafeInsets {
	s.showFilmstripMirror.Store(s.Settings.ShowFilmstrip)
	if s.PureCanvas {
		return PureCanvasInsets()
	}
	insets := DefaultInspectInsets()
	editing := s.Mode == ModeQuickEdit || s.Mode == ModeAnnotate
	cropping := s.Mode == ModeQuickEdit && s.CropActive
	if editing {
		insets = QuickEditInsets()
	} else if s.Mode == ModeInspect {
		if s.Settings.ShowFilmstrip && s.Playlist.Len() > 1 {
			insets.Bottom = 108 // 40px bottom strip + 6px gap + 50px floating filmstrip + 12px breathing
		}
	}
	if s.StageW > 0 && s.StageW < 660 {
		insets.Left, insets.Right = 14, 14
		if cropping {
			insets.Bottom = 94 // two-row compact crop console at narrow widths
		}
	}
	return insets
}

// RunExternalOpen routes OS open-file, second-instance, JumpList, and window file-drop requests
// through RequestExternalOpen so active editor sessions can prompt to save unsaved edits first.
func (s *State) RunExternalOpen(proceed func()) {
	if proceed == nil {
		return
	}
	if s.RequestExternalOpen != nil {
		s.RequestExternalOpen(proceed)
		return
	}
	proceed()
}

// OpenArchive opens an archive container (zip, cbz, 7z, cb7, rar, cbr, tar*) in read-only mode.
func (s *State) OpenArchive(target, password string) error {
	s.CancelArchiveOpen()
	if target == "" {
		return nil
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	next := NewPlaylist()
	next.SetSort(s.Settings.SortMode, s.Settings.SortDesc)
	session, err := next.prepareArchive(context.Background(), abs, password)
	return s.finishArchiveOpen(abs, next, session, err)
}

func (s *State) ArchiveOpening() bool {
	return s.archiveCancel != nil
}

func (s *State) CancelArchiveOpen() bool {
	if s.archiveCancel == nil {
		return false
	}
	s.archiveCancel()
	s.archiveCancel = nil
	return true
}

func (s *State) requestArchive(target, password string, onSuccess func()) bool {
	if target == "" {
		return false
	}
	if abs, err := filepath.Abs(target); err == nil {
		target = abs
	}
	if s.Host == nil {
		if s.OpenArchive(target, password) != nil {
			return false
		}
		if onSuccess != nil {
			onSuccess()
		}
		return true
	}
	s.CancelArchiveOpen()
	ctx, cancel := context.WithCancel(context.Background())
	s.archiveCancel = cancel
	next := NewPlaylist()
	next.SetSort(s.Settings.SortMode, s.Settings.SortDesc)
	host := s.Host
	go func() {
		session, err := next.prepareArchive(ctx, target, password)
		stopCleanup := context.AfterFunc(ctx, func() { _ = session.Close() })
		host.Update(func() {
			if !stopCleanup() {
				return
			}
			if ctx.Err() != nil {
				_ = session.Close()
				return
			}
			s.archiveCancel = nil
			cancel()
			if next.SortMode() != s.Settings.SortMode || next.SortDesc() != s.Settings.SortDesc {
				next.SetSort(s.Settings.SortMode, s.Settings.SortDesc)
			}
			if s.finishArchiveOpen(target, next, session, err) == nil && onSuccess != nil {
				onSuccess()
			}
		})
	}()
	return true
}

func (s *State) RefreshArchive(onSuccess func()) {
	if s.Playlist.IsArchive() && s.Mode == ModeInspect {
		arc := s.Playlist.ArchivePath()
		s.requestArchive(arc, archive.ActivePassword(arc), onSuccess)
	}
}

func (s *State) finishArchiveOpen(abs string, next *Playlist, session *archive.Session, err error) error {
	if err != nil {
		if errors.Is(err, archive.ErrPasswordRequired) || errors.Is(err, archive.ErrWrongPassword) {
			if s.OnArchivePasswordRequired != nil {
				s.OnArchivePasswordRequired(abs, "", errors.Is(err, archive.ErrWrongPassword))
			}
			return err
		}
		if s.OnArchiveOpenError != nil {
			s.OnArchiveOpenError(err)
		}
		return err
	}
	s.openGen.Add(1)
	s.clearPendingHydration()
	s.clearCompareState()
	sameArchive := platform.EqualPath(abs, s.Playlist.ArchivePath())
	s.clearPageDims()
	if sameArchive {
		next.SetFilterKind(s.Playlist.FilterKind())
		current := s.Playlist.Current()
		for index, path := range next.files {
			if platform.EqualPath(path, current) {
				next.index = index
				break
			}
		}
	}
	// Cancel in-flight cache/thumbnail readers before closing old archive sessions & temp spill dirs.
	s.Cache.Clear()
	if s.OnArchiveReloaded != nil {
		s.OnArchiveReloaded()
	}
	s.closeActiveArchiveIfDifferent(abs)
	archive.DefaultManager.Activate(session)
	s.Playlist = next
	s.bindPlaylistHooks()
	if !sameArchive && s.OnArchiveOpened != nil {
		s.OnArchiveOpened(next)
	}
	s.navDir = 1
	s.SlideshowActive = false
	s.SlideshowPaused = false
	s.GalleryOpen = false
	s.applyOpenViewMode()
	s.onActiveChanged()
	return nil
}

// SubmitArchivePassword supplies a user-entered password either to open a header-encrypted archive
// (entryPath == "") or to unlock a content-encrypted entry inside an already-open archive.
func (s *State) SubmitArchivePassword(archivePath, entryPath, password string) error {
	if entryPath == "" {
		if s.Host != nil {
			s.requestArchive(archivePath, password, nil)
			return nil
		}
		return s.OpenArchive(archivePath, password)
	}
	if !platform.EqualPath(s.Playlist.ArchivePath(), archivePath) {
		return archive.ErrEntryNotFound
	}
	archive.UpdatePassword(archivePath, password)
	s.pageGen.Add(1)
	s.Cache.Clear()
	if s.OnArchiveReloaded != nil {
		s.OnArchiveReloaded()
	}
	s.syncPrefetch()
	return nil
}

// OpenPath opens a file, archive container, or folder, scans sibling images, and primes the directional prefetch window.
func (s *State) OpenPath(target string) error {
	s.CancelArchiveOpen()
	if archive.IsArchiveExt(target) {
		if info, err := os.Stat(target); err != nil || !info.IsDir() {
			return s.OpenArchive(target, "")
		}
	}
	previousArchive := s.Playlist.ArchivePath()
	previousDir := s.Playlist.Dir()
	cur, err := s.Playlist.Open(target)
	if err != nil {
		return err
	}
	if cur == "" {
		return nil
	}
	s.openGen.Add(1)
	s.clearPendingHydration()
	s.clearCompareState()
	if previousArchive != "" || !platform.EqualPath(previousDir, s.Playlist.Dir()) {
		s.clearPageDims()
	}
	if previousArchive != "" {
		s.Cache.Clear()
		if s.OnArchiveReloaded != nil {
			s.OnArchiveReloaded()
		}
		archive.CloseSession(previousArchive)
	}
	s.navDir = 1
	s.SlideshowActive = false
	s.SlideshowPaused = false
	s.GalleryOpen = false
	s.applyOpenViewMode()
	s.onActiveChanged()
	return nil
}

// CancelPendingOpen cancels any in-flight asynchronous folder or multi-file scan.
func (s *State) CancelPendingOpen() {
	if s.openCancel != nil {
		s.openCancel()
		s.openCancel = nil
	}
}

// OpenAsyncPath scans a file or folder completely off the UI thread via OpenAsync and adopts it when ready.
func (s *State) OpenAsyncPath(target string, onDone func(loaded bool)) bool {
	if target == "" {
		return false
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return false
	}
	info, err := os.Stat(abs)
	if err != nil {
		return false
	}
	if !info.IsDir() && archive.IsArchiveExt(abs) {
		return s.requestArchive(abs, "", func() {
			if onDone != nil {
				onDone(true)
			}
		})
	}
	if s.Host == nil {
		err := s.OpenPath(abs)
		ok := err == nil && s.HasImage()
		if onDone != nil {
			onDone(ok)
		}
		return ok
	}
	if info.IsDir() && !dirHasPotentialImages(abs) {
		if onDone != nil {
			onDone(false)
		}
		return false
	}
	s.CancelArchiveOpen()
	s.CancelPendingOpen()
	ctx, cancel := context.WithCancel(context.Background())
	s.openCancel = cancel
	gen := s.openGen.Add(1)
	mode, desc := s.Settings.SortMode, s.Settings.SortDesc
	host := s.Host
	go func() {
		scanned, cur, err := OpenAsync(ctx, abs, mode, desc)
		host.Update(func() {
			if ctx.Err() != nil || s.openGen.Load() != gen {
				return
			}
			s.openCancel = nil
			cancel()
			if err != nil || cur == "" || scanned == nil {
				if onDone != nil {
					onDone(false)
				}
				return
			}
			s.adoptOpenedPlaylist(scanned)
			if onDone != nil {
				onDone(true)
			}
		})
	}()
	return true
}

// OpenListAsyncPaths scans an explicit list of files/folders off the UI thread via OpenListAsync.
func (s *State) OpenListAsyncPaths(paths []string, onDone func(loaded bool)) bool {
	if len(paths) == 0 {
		return false
	}
	if s.Host == nil {
		ok := s.OpenPaths(paths)
		if onDone != nil {
			onDone(ok)
		}
		return ok
	}
	hasValidCandidate := false
	for _, raw := range paths {
		if raw == "" {
			continue
		}
		abs, err := filepath.Abs(raw)
		if err != nil {
			continue
		}
		info, err := os.Stat(abs)
		if err != nil {
			continue
		}
		if !info.IsDir() || dirHasPotentialImages(abs) {
			hasValidCandidate = true
			break
		}
	}
	if !hasValidCandidate {
		if onDone != nil {
			onDone(false)
		}
		return false
	}
	s.CancelArchiveOpen()
	s.CancelPendingOpen()
	ctx, cancel := context.WithCancel(context.Background())
	s.openCancel = cancel
	gen := s.openGen.Add(1)
	mode, desc := s.Settings.SortMode, s.Settings.SortDesc
	pathsCopy := append([]string(nil), paths...)
	host := s.Host
	go func() {
		scanned, cur := OpenListAsync(ctx, pathsCopy, mode, desc)
		host.Update(func() {
			if ctx.Err() != nil || s.openGen.Load() != gen {
				return
			}
			s.openCancel = nil
			cancel()
			if cur == "" || scanned == nil {
				if onDone != nil {
					onDone(false)
				}
				return
			}
			s.adoptOpenedPlaylist(scanned)
			if onDone != nil {
				onDone(true)
			}
		})
	}()
	return true
}

func (s *State) adoptOpenedPlaylist(scanned *Playlist) {
	previousArchive := s.Playlist.ArchivePath()
	previousDir := s.Playlist.Dir()
	s.clearPendingHydration()
	s.clearCompareState()
	if previousArchive != "" || !platform.EqualPath(previousDir, scanned.Dir()) {
		s.clearPageDims()
	}
	if previousArchive != "" {
		s.Cache.Clear()
		if s.OnArchiveReloaded != nil {
			s.OnArchiveReloaded()
		}
		archive.CloseSession(previousArchive)
	}
	s.Playlist = scanned
	s.bindPlaylistHooks()
	if s.Playlist.SortMode() != s.Settings.SortMode || s.Playlist.SortDesc() != s.Settings.SortDesc {
		s.Playlist.SetSort(s.Settings.SortMode, s.Settings.SortDesc)
	}
	s.navDir = 1
	s.SlideshowActive = false
	s.SlideshowPaused = false
	s.GalleryOpen = false
	s.applyOpenViewMode()
	s.onActiveChanged()
	if s.Playlist.SortMode() == SortByDateTaken {
		s.scheduleDateTakenScan()
	}
}

// dirHasPotentialImages performs an O(1) bounded peek (at most 64 entries) so empty directories
// fail immediately without scanning 10k+ folders synchronously on the UI thread.
func dirHasPotentialImages(dir string) bool {
	f, err := os.Open(dir)
	if err != nil {
		return false
	}
	defer f.Close()
	entries, err := f.ReadDir(64)
	if len(entries) == 0 {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && IsSupportedExt(e.Name()) {
			return true
		}
	}
	// If we hit EOF within 64 entries and found zero supported images, the folder has no images.
	if err != nil || len(entries) < 64 {
		return false
	}
	// Large directory (>64 entries): defer full scan to OpenAsync off the UI thread.
	return true
}

// OpenPathsFast opens target paths with zero directory-scan stall on single-file launch,
// large directory opens (via OpenAsync), and multi-file/folder selections (via OpenListAsync).
func (s *State) OpenPathsFast(paths []string) bool {
	if len(paths) == 0 {
		return false
	}
	s.CancelArchiveOpen()
	s.CancelPendingOpen()
	if len(paths) == 1 && !IsTempClipboardPath(paths[0]) {
		abs, err := filepath.Abs(paths[0])
		if err != nil {
			return false
		}
		info, err := os.Stat(abs)
		if err != nil {
			return false
		}
		if !info.IsDir() && archive.IsArchiveExt(abs) {
			return s.requestArchive(abs, "", nil)
		}
		if info.IsDir() {
			if s.Host != nil {
				return s.OpenAsyncPath(abs, nil)
			}
			return s.OpenPath(abs) == nil && s.HasImage()
		}
		gen := s.openGen.Add(1)
		s.clearPendingHydration()
		s.clearCompareState()
		if s.Playlist.IsArchive() || !platform.EqualPath(s.Playlist.Dir(), filepath.Dir(abs)) {
			s.clearPageDims()
		}
		if s.Playlist.IsArchive() {
			s.Cache.Clear()
			if s.OnArchiveReloaded != nil {
				s.OnArchiveReloaded()
			}
		}
		s.closeActiveArchiveIfDifferent("")
		s.openHydrating.Store(true)
		s.navDir = 1
		s.SlideshowActive = false
		s.SlideshowPaused = false
		s.GalleryOpen = false
		s.Playlist.OpenSingle(abs)
		s.applyOpenViewMode()
		s.onActiveChanged()

		ctx, cancel := context.WithCancel(context.Background())
		s.openCancel = cancel
		go func(target string, expectGen uint64, mode SortMode, desc bool) {
			scanned, cur, err := OpenAsync(ctx, target, mode, desc)
			if err != nil || cur == "" || scanned == nil || ctx.Err() != nil {
				if s.openGen.Load() == expectGen {
					s.openHydrating.Store(false)
				}
				return
			}
			if s.openGen.Load() != expectGen {
				return
			}
			s.hydrateMu.Lock()
			if s.openGen.Load() == expectGen {
				s.pendingHydrate = scanned
				s.pendingHydrateGen = expectGen
				s.hasPendingHydrate.Store(true)
			}
			s.hydrateMu.Unlock()
			if s.Host != nil {
				s.Host.Update(func() {
					s.ApplyPendingHydration()
				})
			}
		}(abs, gen, s.Settings.SortMode, s.Settings.SortDesc)
		return true
	}
	if s.Host != nil && len(paths) > 1 {
		return s.OpenListAsyncPaths(paths, nil)
	}
	return s.OpenPaths(paths)
}

func (s *State) clearPendingHydration() {
	s.openHydrating.Store(false)
	s.hasPendingHydrate.Store(false)
	s.hydrateMu.Lock()
	s.pendingHydrate = nil
	s.pendingHydrateGen = 0
	s.hydrateMu.Unlock()
}

// ApplyPendingHydration applies any completed background sibling-directory scan on the UI thread.
func (s *State) ApplyPendingHydration() {
	if !s.hasPendingHydrate.Load() {
		return
	}
	s.hydrateMu.Lock()
	scanned := s.pendingHydrate
	gen := s.pendingHydrateGen
	s.pendingHydrate = nil
	s.pendingHydrateGen = 0
	s.hasPendingHydrate.Store(false)
	s.hydrateMu.Unlock()

	if scanned == nil || s.openGen.Load() != gen {
		return
	}
	s.openHydrating.Store(false)
	s.Playlist.Adopt(scanned)
	if s.Playlist.SortMode() != s.Settings.SortMode || s.Playlist.SortDesc() != s.Settings.SortDesc {
		s.Playlist.SetSort(s.Settings.SortMode, s.Settings.SortDesc)
	}
	if s.Playlist.SortMode() == SortByDateTaken {
		s.scheduleDateTakenScan()
	}
	s.syncPrefetch()
}

func tempClipboardDir() string {
	return filepath.Clean(filepath.Join(os.TempDir(), "aicsiy-clipboard"))
}

// IsTempClipboardPath reports whether p is inside the temporary clipboard PNG directory.
func IsTempClipboardPath(p string) bool {
	p = strings.TrimSpace(p)
	if p == "" {
		return false
	}
	dir := filepath.Clean(filepath.Dir(filepath.Clean(p)))
	clipDir := tempClipboardDir()
	if runtime.GOOS == "windows" {
		return strings.EqualFold(dir, clipDir)
	}
	return dir == clipDir
}

var clipPruneBusy atomic.Bool

func pruneTempClipboardDirAsync(dir string, maxKeep int, excludePath string) {
	if !clipPruneBusy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer clipPruneBusy.Store(false)
		pruneTempClipboardDir(dir, maxKeep, excludePath)
	}()
}

func pruneTempClipboardDir(dir string, maxKeep int, excludePath string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type clipFile struct {
		path string
		mod  time.Time
	}
	cleanExclude := ""
	if excludePath != "" {
		cleanExclude = filepath.Clean(excludePath)
	}
	cutoff := time.Now().Add(-24 * time.Hour)
	var kept []clipFile
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, "clipboard-") || !strings.HasSuffix(name, ".png") {
			continue
		}
		full := filepath.Join(dir, name)
		if cleanExclude != "" {
			if (runtime.GOOS == "windows" && strings.EqualFold(full, cleanExclude)) || full == cleanExclude {
				continue
			}
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(full)
			continue
		}
		kept = append(kept, clipFile{path: full, mod: info.ModTime()})
	}
	if len(kept) <= maxKeep {
		return
	}
	sort.Slice(kept, func(i, j int) bool {
		return kept[i].mod.After(kept[j].mod)
	})
	for _, old := range kept[maxKeep:] {
		_ = os.Remove(old.path)
	}
}

// OpenPaths opens one or more dropped/selected file paths and returns whether an active image was loaded.
func (s *State) OpenPaths(paths []string) bool {
	if len(paths) == 0 {
		return false
	}
	s.CancelArchiveOpen()
	if len(paths) == 1 && !IsTempClipboardPath(paths[0]) {
		previous := s.openGen.Load()
		return s.OpenPath(paths[0]) == nil && s.openGen.Load() != previous
	}
	previousArchive := s.Playlist.ArchivePath()
	previousDir := s.Playlist.Dir()
	cur := s.Playlist.OpenList(paths)
	if cur == "" {
		return false
	}
	s.openGen.Add(1)
	s.clearPendingHydration()
	s.clearCompareState()
	if previousArchive != "" || !platform.EqualPath(previousDir, s.Playlist.Dir()) {
		s.clearPageDims()
	}
	if previousArchive != "" {
		s.Cache.Clear()
		if s.OnArchiveReloaded != nil {
			s.OnArchiveReloaded()
		}
		archive.CloseSession(previousArchive)
	}
	s.navDir = 1
	s.SlideshowActive = false
	s.SlideshowPaused = false
	s.GalleryOpen = false
	s.applyOpenViewMode()
	s.onActiveChanged()
	return true
}

// applyOpenViewMode applies the user's configured OpenView (Standard Viewing vs Pure Canvas)
// when opening images in Inspect mode, without disturbing active editing or folder navigation.
func (s *State) applyOpenViewMode() {
	if s.Mode != ModeInspect {
		return
	}
	s.SetPureCanvas(s.Settings.OpenView == OpenViewPureCanvas)
}

// MarkClipboardFromEncryptedArchive records that the clipboard image originated from an
// encrypted archive so any temporary PNG materialized during paste is registered for secure
// zero-wipe deletion on process exit.
func (s *State) MarkClipboardFromEncryptedArchive(pngBytes []byte) {
	if s == nil {
		return
	}
	s.sensitiveClipMu.Lock()
	s.sensitiveClipActive = true
	if len(pngBytes) > 0 {
		if s.sensitiveClipDigests == nil {
			s.sensitiveClipDigests = make(map[[32]byte]struct{}, 8)
		} else if len(s.sensitiveClipDigests) >= 16 {
			clear(s.sensitiveClipDigests)
		}
		s.sensitiveClipDigests[sha256.Sum256(pngBytes)] = struct{}{}
	}
	s.sensitiveClipMu.Unlock()
}

// MarkClipboardNonSensitive clears the active encrypted-archive clipboard flag after a
// non-encrypted image or file is written to the clipboard.
func (s *State) MarkClipboardNonSensitive() {
	if s == nil {
		return
	}
	s.sensitiveClipMu.Lock()
	s.sensitiveClipActive = false
	s.sensitiveClipMu.Unlock()
}

// IsClipboardImageSensitive reports whether materialized clipboard PNG bytes should be treated
// as sensitive encrypted-archive plaintext and wiped on process exit.
func (s *State) IsClipboardImageSensitive(pngBytes []byte) bool {
	if s == nil {
		return false
	}
	if s.Playlist != nil && s.Playlist.IsArchiveEncrypted() {
		return true
	}
	s.sensitiveClipMu.Lock()
	defer s.sensitiveClipMu.Unlock()
	if s.sensitiveClipActive {
		return true
	}
	if len(pngBytes) > 0 && len(s.sensitiveClipDigests) > 0 {
		_, ok := s.sensitiveClipDigests[sha256.Sum256(pngBytes)]
		return ok
	}
	return false
}

// MaterializeClipboardTargets reads image files or writes clipboard PNG bytes to a temp file,
// returning local file paths that can be opened either in the current window or in a spawned window.
func (s *State) MaterializeClipboardTargets() ([]string, bool) {
	if s.Host == nil {
		return nil, false
	}
	pngBytes, files := s.Host.ReadClipboardImageOrFiles()
	if len(files) > 0 {
		return files, true
	}
	if len(pngBytes) > 0 {
		dir := tempClipboardDir()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, false
		}
		f, err := os.CreateTemp(dir, "clipboard-*.png")
		if err != nil {
			return nil, false
		}
		dst := f.Name()
		if _, err := f.Write(pngBytes); err != nil {
			_ = f.Close()
			_ = os.Remove(dst)
			return nil, false
		}
		if err := f.Close(); err != nil {
			_ = os.Remove(dst)
			return nil, false
		}
		if s.IsClipboardImageSensitive(pngBytes) {
			platform.RegisterSensitiveTempFile(dst)
		}
		pruneTempClipboardDirAsync(dir, 23, dst)
		return []string{dst}, true
	}
	return nil, false
}

// NextImage advances to the next image in the folder (respecting Settings.LoopNavigation).
func (s *State) NextImage() bool {
	if s.Mode != ModeInspect || s.Playlist.Len() <= 1 {
		return false
	}
	_, ok, wrapped := s.Playlist.NextWithLoop(s.Settings.LoopNavigation)
	if !ok {
		if s.OnNavBoundary != nil {
			s.OnNavBoundary(false, false)
		}
		return false
	}
	s.navDir = 1
	s.onNavigated()
	if wrapped && s.OnNavBoundary != nil {
		s.OnNavBoundary(true, true)
	}
	return true
}

// PrevImage moves to the previous image in the folder (respecting Settings.LoopNavigation).
func (s *State) PrevImage() bool {
	if s.Mode != ModeInspect || s.Playlist.Len() <= 1 {
		return false
	}
	_, ok, wrapped := s.Playlist.PrevWithLoop(s.Settings.LoopNavigation)
	if !ok {
		if s.OnNavBoundary != nil {
			s.OnNavBoundary(false, true)
		}
		return false
	}
	s.navDir = -1
	s.onNavigated()
	if wrapped && s.OnNavBoundary != nil {
		s.OnNavBoundary(true, false)
	}
	return true
}

// FirstImage jumps to the first image in the playlist (Home key).
func (s *State) FirstImage() bool {
	return s.JumpTo(0)
}

// LastImage jumps to the last image in the playlist (End key).
func (s *State) LastImage() bool {
	if s.Playlist.Len() == 0 {
		return false
	}
	return s.JumpTo(s.Playlist.Len() - 1)
}

// JumpTo switches directly to playlist index idx.
func (s *State) JumpTo(idx int) bool {
	if s.Mode != ModeInspect {
		return false
	}
	prev := s.Playlist.Index()
	if _, ok := s.Playlist.Jump(idx); !ok {
		return false
	}
	if idx < prev {
		s.navDir = -1
	} else {
		s.navDir = 1
	}
	s.onNavigated()
	return true
}

func (s *State) onActiveChanged() {
	s.resetNavigation()
	s.applyActiveImage()
}

func (s *State) onNavigated() {
	s.recordNavigation(time.Now())
	s.applyActiveImage()
}

func (s *State) applyActiveImage() {
	s.pageGen.Add(1)
	if s.Settings.LockZoom {
		// Preserve zoom scale, Fit/FitWidth/FitHeight mode, and pan offset across image switches; reset ephemeral rotation/flip.
		s.Viewport.Rotation90 = 0
		s.Viewport.FlipH = false
		s.Viewport.FlipV = false
		s.Viewport.Pixelated = s.Settings.Pixelated
		s.Viewport.NoUpscaleFit = s.Settings.FitNoUpscale
		if s.Viewport.FitWidthMode {
			// In Fit-Width long-image / manga reading mode, avoid inheriting the previous page's bottom OffsetY:
			// advancing forward lands cleanly at the top of the new page, while stepping backward lands at the bottom.
			s.Viewport.OffsetX = 0
			s.Viewport.OffsetY = 0
			if s.navDir < 0 {
				s.Viewport.FitWidthAlignPending = -1
			} else {
				s.Viewport.FitWidthAlignPending = 1
			}
		}
	} else {
		s.Viewport.Reset()
		s.Viewport.Pixelated = s.Settings.Pixelated
		s.Viewport.NoUpscaleFit = s.Settings.FitNoUpscale
		if s.Settings.DefaultActual {
			s.Viewport.FitMode = false
			s.Viewport.Scale = s.Viewport.ActualScale()
		} else if s.Settings.DefaultFitWidth {
			s.Viewport.FitMode = false
			s.Viewport.FitWidthMode = true
			s.Viewport.FitWidthAlignPending = 1
		}
	}
	s.syncPrefetch()
	s.syncWatcher()
	cur := s.Playlist.Current()
	if s.Host != nil && cur != "" {
		if s.Playlist.IsArchive() {
			s.Host.SetTitle(fmt.Sprintf("aicsiy — %s · %s", filepath.Base(s.Playlist.ArchivePath()), archive.DisplayName(cur)))
		} else {
			s.Host.SetTitle(fmt.Sprintf("aicsiy — %s", filepath.Base(cur)))
		}
	}
	if s.OnImageChanged != nil {
		s.OnImageChanged(cur)
	}
}

func (s *State) syncPrefetch() {
	s.syncNotifyMirrors()
	var prefetch cache.FitDecodeFunc
	if s.Settings.LowResourceMode || s.NavigationSettleRemaining() > 0 {
		prefetch = decoder.DecodeForPrefetch
	}
	if s.Compare.Active {
		focusedPath := s.CompareFocusedPath()
		otherPath := s.CompareOtherPath()
		s.Cache.SetPinnedPath(otherPath)
		paths := make([]string, 0, 8)
		addUnique := func(p string) {
			if p == "" {
				return
			}
			for _, ex := range paths {
				if platform.EqualPath(ex, p) {
					return
				}
			}
			paths = append(paths, p)
		}
		addUnique(focusedPath)
		addUnique(otherPath)
		anchorIdx := s.Playlist.IndexOf(focusedPath)
		if anchorIdx < 0 {
			anchorIdx = s.Playlist.Index()
		}
		if anchorIdx >= 0 {
			n := s.Playlist.Len()
			offsets := []int{s.navDir, 2 * s.navDir, -s.navDir}
			if prefetch != nil {
				offsets = offsets[:2]
			}
			visible := len(paths)
			for _, off := range offsets {
				idx := anchorIdx + off
				if s.Settings.LoopNavigation && n > 0 {
					idx = ((idx % n) + n) % n
				}
				if p := s.Playlist.At(idx); p != "" {
					addUnique(p)
					if prefetch != nil && len(paths) > visible {
						break
					}
				}
			}
		}
		s.Cache.SyncWindowWithPrefetch(paths, prefetch)
		return
	}
	r := s.Cache.Radius()
	var indices []int
	if r <= 0 {
		indices = s.Playlist.WindowIndices(0)
	} else {
		// Directional momentum window: keep 2 ahead in travel direction + 1 behind (4 slots total)
		// for 0ms forward/backward stepping without blowing RAM on 7 concurrent full-res photos.
		ahead := min(r, 2)
		behind := 1
		if prefetch != nil && (s.Settings.LowResourceMode || !s.Viewport.FitMode) {
			ahead = 1
		}
		if s.Settings.LowResourceMode {
			behind = 0
		}
		indices = s.Playlist.WindowIndicesDirLoop(ahead, behind, s.navDir, s.Settings.LoopNavigation)
	}
	paths := make([]string, 0, len(indices)+1)
	for _, idx := range indices {
		if p := s.Playlist.At(idx); p != "" {
			paths = append(paths, p)
		}
	}
	// Both pages are visible. Treat the partner like a compare slot so even a
	// tight byte budget or a preview-only miss cannot leave the second page blank.
	var partnerPath string
	if s.ReadingLayout != ReadingSingle {
		if spread := s.DualPagePair(s.Playlist.Index()); spread.IsPaired && spread.PartnerIdx >= 0 {
			partnerPath = s.Playlist.At(spread.PartnerIdx)
			if partnerPath != "" {
				key := platform.PathKey(partnerPath)
				s.compareOtherPathKey.Store(&key)
				paths = append(paths, partnerPath) // SyncWindow deduplicates paths.
			}
		}
	}
	s.Cache.SetPinnedPath(partnerPath)
	s.Cache.SyncWindowWithPrefetch(paths, prefetch)
}

// CurrentAsset returns the cache state and decoded asset for the active image.
func (s *State) CurrentAsset() (cache.EntryState, *decoder.Asset, error) {
	cur := s.Playlist.Current()
	if cur == "" {
		return cache.StateEmpty, nil, nil
	}
	return s.Cache.Get(cur)
}

// TogglePin toggles AlwaysOnTop on the host window and persists it in settings.
func (s *State) TogglePin() {
	s.Pinned = !s.Pinned
	s.Settings.AlwaysOnTop = s.Pinned
	if s.Host != nil {
		s.Host.SetAlwaysOnTop(s.Pinned)
	}
	s.PersistSettings()
}

// TogglePureCanvas toggles Tab pure-canvas mode ("All I Can See Is You").
func (s *State) TogglePureCanvas() {
	s.SetPureCanvas(!s.PureCanvas)
}

// SetPureCanvas starts/ends a pure-canvas session with its temporary inspector closed.
func (s *State) SetPureCanvas(on bool) {
	s.PureCanvas = on
	s.PureInspectorOpen = false
}

// ToggleSidebar toggles the temporary pure inspector or the regular docked drawer.
func (s *State) ToggleSidebar() {
	if s.PureCanvas {
		if s.HasImage() {
			s.PureInspectorOpen = !s.PureInspectorOpen
		}
		return
	}
	s.SidebarOpen = !s.SidebarOpen
}

// SetEditTab switches cleanly between Adjust (调色), Crop (裁剪), and Annotate (标注) tabs inside the unified editor.
func (s *State) SetEditTab(tab EditTab) {
	if s.Playlist.Current() == "" {
		return
	}
	if s.Mode == ModeInspect {
		s.CancelArchiveOpen()
		s.pageGen.Add(1)
		s.preEditSidebarOpen = s.SidebarOpen
	}
	wasCrop := s.Mode == ModeQuickEdit && s.CropActive
	wasInspect := s.Mode == ModeInspect

	s.SetPureCanvas(false)
	s.clearCompareState()
	s.SettingsOpen = false
	s.PaletteOpen = false
	s.GalleryOpen = false
	s.SlideshowActive = false
	s.SlideshowPaused = false
	s.SidebarOpen = true
	s.EditTab = tab
	if s.Cache != nil {
		s.Cache.RequestFullRes(s.Playlist.Current())
	}

	switch tab {
	case EditTabCrop:
		s.Mode = ModeQuickEdit
		s.CropActive = true
		s.AnnotateOpen = false
		if s.OnEnterQuickEdit != nil {
			s.OnEnterQuickEdit()
		}
		s.Viewport.Fit()
	case EditTabAnnotate:
		s.Mode = ModeAnnotate
		s.CropActive = false
		s.AnnotateOpen = true
		if s.OnEnterQuickEdit != nil {
			s.OnEnterQuickEdit()
		}
		if wasInspect || wasCrop {
			s.Viewport.Fit()
		}
	default: // EditTabAdjust
		s.Mode = ModeQuickEdit
		s.CropActive = false
		s.AnnotateOpen = false
		if wasInspect && s.OnEnterQuickEdit != nil {
			s.OnEnterQuickEdit()
		}
		if wasInspect || wasCrop {
			s.Viewport.Fit()
		}
	}
}

// ToggleQuickEdit morphs between Inspect and QuickEdit (defaulting cleanly to Adjust tab without auto-triggering Crop).
func (s *State) ToggleQuickEdit() {
	if s.Playlist.Current() == "" {
		return
	}
	if s.Mode == ModeQuickEdit || s.Mode == ModeAnnotate {
		s.ExitQuickEdit()
		return
	}
	s.SetEditTab(EditTabAdjust)
}

// EnterQuickEdit opens Quick Edit cleanly in Adjust tab (or switches directly into Annotate tab when openAnnotate is true).
func (s *State) EnterQuickEdit(openAnnotate bool) {
	if s.Playlist.Current() == "" {
		return
	}
	if openAnnotate {
		s.SetEditTab(EditTabAnnotate)
		return
	}
	s.SetEditTab(EditTabAdjust)
}

// EnterAnnotate switches into the Annotation tab inside the unified editing workspace.
func (s *State) EnterAnnotate() {
	s.SetEditTab(EditTabAnnotate)
}

// ExitAnnotate returns from the Annotation tab back to the Adjust tab (preserving annotations).
func (s *State) ExitAnnotate() {
	if s.Mode == ModeAnnotate {
		s.SetEditTab(EditTabAdjust)
	}
}

// CloseImage closes the active image/folder and returns cleanly to the Welcome screen.
func (s *State) CloseImage() {
	s.StopGalleryScan()
	s.resetNavigation()
	s.CancelArchiveOpen()
	s.CancelPendingOpen()
	s.cancelDateTakenScan()
	s.pendingFileReload, s.pendingFolderRefresh, s.pendingColorReload = false, false, false
	s.openGen.Add(1)
	s.pageGen.Add(1)
	s.clearPendingHydration()
	s.clearCompareState()
	s.pageDimsMu.Lock()
	s.pageDims = nil
	s.pageAnimated = nil
	s.pageDimsGen.Add(1)
	s.pageDimsMu.Unlock()
	s.Cache.Clear()
	if s.OnArchiveReloaded != nil {
		s.OnArchiveReloaded()
	}
	s.closeActiveArchiveIfDifferent("")
	s.Mode = ModeInspect
	s.EditTab = EditTabAdjust
	s.CropActive = false
	s.AnnotateOpen = false
	s.SetPureCanvas(false)
	s.SidebarOpen = false
	s.preEditSidebarOpen = false
	s.PaletteOpen = false
	s.GalleryOpen = false
	s.SlideshowActive = false
	s.SlideshowPaused = false
	s.Playlist = NewPlaylist()
	s.bindPlaylistHooks()
	s.Playlist.SetSort(s.Settings.SortMode, s.Settings.SortDesc)
	s.syncNotifyMirrors()
	s.syncWatcher()
	s.Viewport.Reset()
	s.Viewport.Pixelated = s.Settings.Pixelated
	s.Viewport.NoUpscaleFit = s.Settings.FitNoUpscale
	s.Compare.SlotA.Viewport.Pixelated = s.Settings.Pixelated
	s.Compare.SlotA.Viewport.NoUpscaleFit = s.Settings.FitNoUpscale
	s.Compare.SlotB.Viewport.Pixelated = s.Settings.Pixelated
	s.Compare.SlotB.Viewport.NoUpscaleFit = s.Settings.FitNoUpscale
	s.Cache.Clear()
	if s.Host != nil {
		s.Host.SetTitle("aicsiy — All I Can See Is You")
	}
	if s.OnImageChanged != nil {
		s.OnImageChanged("")
	}
}

// ExitQuickEdit leaves Quick Edit / Annotate mode cleanly back to Inspect mode,
// faithfully restoring the prior Inspect sidebar open/closed state.
func (s *State) ExitQuickEdit() {
	if s.Mode == ModeQuickEdit || s.Mode == ModeAnnotate {
		s.Mode = ModeInspect
		s.EditTab = EditTabAdjust
		s.CropActive = false
		s.AnnotateOpen = false
		s.SidebarOpen = s.preEditSidebarOpen
		if s.OnExitQuickEdit != nil {
			s.OnExitQuickEdit()
		}
		s.Viewport.Fit()
		if s.pendingColorReload {
			s.pendingColorReload = false
			s.ReloadColorManagedImages()
		}
		if s.pendingFileReload {
			s.pendingFileReload = false
			s.reloadWatchedFile()
		}
		if s.pendingFolderRefresh {
			s.pendingFolderRefresh = false
			s.RefreshFolderAsync()
		}
	}
}

// ToggleLang cycles UI language through all supported languages and persists.
func (s *State) ToggleLang() {
	s.SetLanguage(s.Lang.Next().Code())
}

// SetLanguage sets the UI language preference ("auto", "zh-Hans", "zh-Hant", "en", "ja",
// or normalized alias), persists it, and notifies OnLanguageChanged if the active Lang changed.
func (s *State) SetLanguage(code string) {
	if strings.EqualFold(strings.TrimSpace(code), "auto") || strings.TrimSpace(code) == "" {
		s.Settings.Language = "auto"
	} else if lang, ok := i18n.ParseLangCode(code); ok {
		s.Settings.Language = lang.Code()
	} else {
		s.Settings.Language = "auto"
	}
	prevLang := s.Lang
	if s.Settings.Language == "auto" {
		s.Lang = i18n.DetectFromTags(s.OSLangTags)
	} else if lang, ok := i18n.ParseLangCode(s.Settings.Language); ok {
		s.Lang = lang
	}
	s.PersistSettings()
	if s.Lang != prevLang && s.OnLanguageChanged != nil {
		s.OnLanguageChanged(s.Lang)
	}
}

// RemovePathFromPlaylist deletes a specific file path (e.g. from an async Trash/Delete completion)
// and updates the active view safely even if the user switched images while the operation was in flight.
func (s *State) RemovePathFromPlaylist(path string) {
	if s.Watcher != nil {
		s.Watcher.MarkDirSynced(2 * time.Second)
	}
	s.invalidateGalleryInfo(path)
	previous := s.comparePlaylistSlots()
	_, hasMore, activeRemoved := s.Playlist.RemovePath(path)
	if !hasMore {
		s.CloseImage()
		return
	}
	s.reconcileCompareSlotsAfterPlaylistChange(previous)
	if activeRemoved {
		s.onActiveChanged()
	} else {
		s.syncPrefetch()
		s.syncWatcher()
	}
}

// Strings returns the active localized UI string table.
func (s *State) Strings() *i18n.Strings {
	return i18n.Get(s.Lang)
}

// HasImage reports whether a file is loaded in the playlist.
func (s *State) HasImage() bool {
	return s.Playlist.Current() != ""
}
