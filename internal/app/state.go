package app

import (
	"errors"
	"fmt"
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
	Version    = "1.0.0"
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

// WindowBackdrop selects the OS-level translucent/tinted window material.
type WindowBackdrop uint8

const (
	BackdropNone WindowBackdrop = iota
	BackdropMica
)

// BgStyle selects the canvas presentation style behind images.
type BgStyle uint8

const (
	BgMica     BgStyle = iota // 0: Native System Mica / Desktop Tinting (default; seamlessly migrates legacy 0=Acrylic)
	BgDarkroom                // 1: Neutral Apple Studio Matte
	BgAmbient                 // 2: Oklab Atmospheric Ambient Glow
)

var bgCycleOrder = [...]BgStyle{
	BgMica,
	BgAmbient,
	BgDarkroom,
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
	SetWindowBackdrop(mode WindowBackdrop)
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

// State holds the complete application state of an aicsiy window.
type State struct {
	Host     WindowHost
	Playlist *Playlist
	Viewport Viewport
	Cache    *cache.RingCache

	Mode               Mode
	EditTab            EditTab
	CropActive         bool // True when the 8-handle Crop framing overlay is active in Quick Edit (EditTabCrop)
	AnnotateOpen       bool // True when the Annotation tab is active
	PureCanvas         bool
	SidebarOpen        bool
	preEditSidebarOpen bool // Remembers Inspect mode sidebar state so ExitQuickEdit restores it faithfully
	Pinned             bool
	BgStyle            BgStyle
	PaletteOpen        bool
	SettingsOpen       bool
	GalleryOpen        bool
	SettingsCat        SettingsCat
	Lang               i18n.Lang
	Settings           Settings
	SettingsPath       string
	OSLangTags         []string

	// Daily-driver browsing modes: Slideshow and Live Directory Watcher
	SlideshowActive bool
	SlideshowPaused bool
	Watcher         *DirWatcher
	OnFileReloaded  func(path string)
	OnFileRenamed   func(oldPath, newPath string)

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

	navDir            int // +1 forward / -1 backward browsing momentum for asymmetric prefetch
	openGen           atomic.Uint64
	pageGen           atomic.Uint64
	refreshBusy       atomic.Bool
	openHydrating     atomic.Bool
	hasPendingHydrate atomic.Bool
	hydrateMu         sync.Mutex
	pendingHydrate    *Playlist
	pendingHydrateGen uint64
}

// NewState initializes a new State with a directional momentum prefetch pool (4 ahead, 2 behind).
func NewState(host WindowHost) *State {
	defCfg := DefaultSettings()
	s := &State{
		Host:       host,
		Playlist:   NewPlaylist(),
		Viewport:   NewViewport(),
		Mode:       ModeInspect,
		EditTab:    EditTabAdjust,
		CropActive: false,
		BgStyle:    defCfg.BgStyle,
		Settings:   defCfg,
		navDir:     1,
	}
	workers := min(max(runtime.GOMAXPROCS(0)/2, 2), 4)
	s.Cache = cache.NewRingCache(2, workers, decoder.Decode, func(path string) {
		if s.OnAssetReady != nil {
			s.OnAssetReady(path)
		}
		if s.Host != nil {
			s.Host.Update(func() {})
		}
	}, decoder.OpenRAWPreview)
	s.Cache.SkipBackground = func(path string) bool {
		if archive.IsVirtualPath(path) {
			return false
		}
		return platform.IsCloudPlaceholder(path)
	}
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
	s.BgStyle = s.Settings.BgStyle
	s.Pinned = s.Settings.AlwaysOnTop
	s.Viewport.Pixelated = s.Settings.Pixelated
	s.Viewport.NoUpscaleFit = s.Settings.FitNoUpscale
	radiance.SetColorManagementEnabled(s.Settings.ColorManagement)
	archive.SetCustomCLI(s.Settings.ArchiveCLIPath)
	archive.SetSpillQuotaMB(s.Settings.ArchiveSpillQuotaMB)
	s.Playlist.SetSort(s.Settings.SortMode, s.Settings.SortDesc)
	if s.Host != nil {
		s.Host.SetWindowBackdrop(s.WindowBackdrop())
		s.Host.SetAlwaysOnTop(s.Pinned)
	}
	switch s.Settings.Language {
	case "zh-Hans":
		s.Lang = i18n.LangZH
	case "en":
		s.Lang = i18n.LangEN
	default:
		s.Lang = i18n.DetectFromTags(s.OSLangTags)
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
					s.RefreshFolderAsync()
				})
			}
		},
		func(path string) {
			if s.Host != nil {
				s.Host.Update(func() {
					if platform.EqualPath(s.Playlist.Current(), path) {
						s.ReloadCurrentFile()
					}
				})
			}
		},
	)
	s.syncWatcher()
}

func (s *State) syncWatcher() {
	if s.Watcher == nil {
		return
	}
	if s.Playlist.IsArchive() {
		arc := s.Playlist.ArchivePath()
		s.Watcher.Track(filepath.Dir(arc), arc)
		return
	}
	s.Watcher.Track(s.Playlist.Dir(), s.Playlist.Current())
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
func (s *State) SetSort(mode SortMode, desc bool) {
	if mode > SortByType {
		mode = SortByName
	}
	s.Settings.SortMode = mode
	s.Settings.SortDesc = desc
	s.Playlist.SetSort(mode, desc)
	s.syncPrefetch()
	s.PersistSettings()
}

// RefreshFolder re-scans the active folder synchronously (preserving explicit multi-file lists).
func (s *State) RefreshFolder() bool {
	if s.Playlist.IsArchive() {
		return false
	}
	changed, activeRemoved := s.Playlist.Refresh()
	return s.finishRefresh(changed, activeRemoved)
}

// RefreshFolderAsync scans the active folder completely off the UI thread and applies the resulting
// snapshot back on the UI thread with zero frame drops even in 10k+ image directories.
func (s *State) RefreshFolderAsync() {
	if s.Playlist.IsArchive() {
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
			changed, activeRemoved := s.Playlist.ApplySnapshot(fresh)
			s.finishRefresh(changed, activeRemoved)
		})
	}()
}

func (s *State) finishRefresh(changed, activeRemoved bool) bool {
	if !changed {
		return false
	}
	if s.Playlist.Len() == 0 {
		s.CloseImage()
		return true
	}
	if activeRemoved {
		s.onActiveChanged()
	} else {
		s.syncPrefetch()
		s.syncWatcher()
	}
	return true
}

// ReloadCurrentFile invalidates the active image from cache and re-decodes it cleanly from disk.
func (s *State) ReloadCurrentFile() {
	cur := s.Playlist.Current()
	if cur == "" {
		return
	}
	s.pageGen.Add(1)
	s.Cache.Invalidate(cur)
	s.syncPrefetch()
	s.syncWatcher()
	if s.OnFileReloaded != nil {
		s.OnFileReloaded(cur)
	}
}

// StepPage advances or rewinds a multi-page TIFF or multi-size ICO asset cleanly,
// decoding multi-page TIFF pages asynchronously off the UI thread with stale-generation guards.
func (s *State) StepPage(delta int) bool {
	cur := s.Playlist.Current()
	if cur == "" || delta == 0 {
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
				s.Cache.ReplaceAsset(cur, nextAsset)
			})
		}()
		return true
	}
	nextAsset, err := asset.LoadPage(next)
	if err != nil || nextAsset == nil {
		return false
	}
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
	s.Cache.Invalidate(cur)
	var renameErr error
	retryBackoffs := [...]time.Duration{
		2 * time.Millisecond,
		4 * time.Millisecond,
		6 * time.Millisecond,
		8 * time.Millisecond,
		10 * time.Millisecond,
	}
	for attempt := 0; attempt <= len(retryBackoffs); attempt++ {
		renameErr = os.Rename(cur, dst)
		if renameErr == nil || os.IsNotExist(renameErr) || os.IsExist(renameErr) {
			break
		}
		if attempt < len(retryBackoffs) {
			time.Sleep(retryBackoffs[attempt])
		}
	}
	if renameErr != nil {
		s.syncPrefetch()
		return "", renameErr
	}
	wasHydrating := s.openHydrating.Load()
	s.openGen.Add(1)
	s.pageGen.Add(1)
	s.clearPendingHydration()
	s.Playlist.RenamePath(cur, dst)
	if s.OnFileRenamed != nil {
		s.OnFileRenamed(cur, dst)
	}
	s.onActiveChanged()
	if wasHydrating && s.Host != nil && !s.Playlist.IsExplicitList() {
		s.RefreshFolderAsync()
	}
	return dst, nil
}

// PersistSettings saves s.Settings asynchronously to s.SettingsPath if configured.
func (s *State) PersistSettings() {
	if s.SettingsPath != "" {
		SaveSettingsAsync(s.SettingsPath, s.Settings)
	}
}

// WindowBackdrop returns the OS window material matching the active BgStyle.
func (s *State) WindowBackdrop() WindowBackdrop {
	if s.BgStyle == BgMica {
		return BackdropMica
	}
	return BackdropNone
}

// SetBgStyle sets the canvas presentation style, updates platform backdrop vibrancy live, and persists.
func (s *State) SetBgStyle(bg BgStyle) {
	if bg > BgAmbient {
		bg = BgMica
	}
	s.BgStyle = bg
	s.Settings.BgStyle = bg
	if s.Host != nil {
		s.Host.SetWindowBackdrop(s.WindowBackdrop())
	}
	s.PersistSettings()
}

// CycleBgStyle cycles through all 3 canvas presentation forms and persists.
func (s *State) CycleBgStyle() {
	for i, b := range bgCycleOrder {
		if b == s.BgStyle {
			s.SetBgStyle(bgCycleOrder[(i+1)%len(bgCycleOrder)])
			return
		}
	}
	s.SetBgStyle(BgMica)
}

// ActiveInsets returns the Safe Stage Inset margins for the current mode.
func (s *State) ActiveInsets() SafeInsets {
	if s.PureCanvas {
		return PureCanvasInsets()
	}
	insets := DefaultInspectInsets()
	cropping := s.Mode == ModeQuickEdit && s.CropActive
	if cropping {
		insets = QuickEditInsets()
	} else if s.Mode == ModeInspect {
		if s.Settings.ShowFilmstrip && s.Playlist.Len() > 1 {
			insets.Bottom = 112 // 40px bottom bar + 8px gap + 54px acrylic filmstrip + 10px breathing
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
	if target == "" {
		return nil
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	s.openGen.Add(1)
	s.clearPendingHydration()

	next := NewPlaylist()
	next.SetSort(s.Settings.SortMode, s.Settings.SortDesc)
	cur, err := next.OpenArchive(abs, password)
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
	if cur == "" {
		return nil
	}
	s.closeActiveArchiveIfDifferent(abs)
	s.Playlist = next
	s.Cache.Clear()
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
		return s.OpenArchive(archivePath, password)
	}
	archive.UpdatePassword(archivePath, password)
	s.pageGen.Add(1)
	s.Cache.Clear()
	s.syncPrefetch()
	return nil
}

// OpenPath opens a file, archive container, or folder, scans sibling images, and primes the directional prefetch window.
// When opening a single file, primary image decoding starts immediately in parallel with directory scanning.
func (s *State) OpenPath(target string) error {
	if archive.IsArchiveExt(target) {
		if info, err := os.Stat(target); err != nil || !info.IsDir() {
			return s.OpenArchive(target, "")
		}
	}
	s.openGen.Add(1)
	s.clearPendingHydration()
	if target != "" {
		if abs, err := filepath.Abs(target); err == nil {
			if info, err := os.Stat(abs); err == nil && !info.IsDir() {
				s.Cache.SyncWindow([]string{abs})
			}
		}
	}
	previousArchive := s.Playlist.ArchivePath()
	cur, err := s.Playlist.Open(target)
	if err != nil {
		return err
	}
	if cur == "" {
		return nil
	}
	if previousArchive != "" {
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

// OpenPathsFast opens target paths with zero directory-scan stall on single-file launch:
// it starts decoding the selected file in <0.1ms and hydrates sibling directory entries asynchronously.
func (s *State) OpenPathsFast(paths []string) bool {
	if len(paths) == 0 {
		return false
	}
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
			return s.OpenArchive(abs, "") == nil && s.Playlist.Current() != ""
		}
		if !info.IsDir() {
			gen := s.openGen.Add(1)
			s.clearPendingHydration()
			s.closeActiveArchiveIfDifferent("")
			s.openHydrating.Store(true)
			s.navDir = 1
			s.SlideshowActive = false
			s.SlideshowPaused = false
			s.GalleryOpen = false
			s.Playlist.OpenSingle(abs)
			s.applyOpenViewMode()
			s.onActiveChanged()

			go func(target string, expectGen uint64, mode SortMode, desc bool) {
				scanned := NewPlaylist()
				scanned.SetSort(mode, desc)
				if cur, err := scanned.Open(target); err != nil || cur == "" {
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
	if len(paths) == 1 && !IsTempClipboardPath(paths[0]) {
		if err := s.OpenPath(paths[0]); err != nil || s.Playlist.Current() == "" {
			return false
		}
		return true
	}
	s.openGen.Add(1)
	s.clearPendingHydration()
	previousArchive := s.Playlist.ArchivePath()
	cur := s.Playlist.OpenList(paths)
	if cur == "" {
		return false
	}
	if previousArchive != "" {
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
	s.PureCanvas = s.Settings.OpenView == OpenViewPureCanvas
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
		pruneTempClipboardDirAsync(dir, 23, dst)
		return []string{dst}, true
	}
	return nil, false
}

// NextImage advances to the next image in the folder (respecting Settings.LoopNavigation).
func (s *State) NextImage() bool {
	if s.Playlist.Len() <= 1 {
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
	s.onActiveChanged()
	if wrapped && s.OnNavBoundary != nil {
		s.OnNavBoundary(true, true)
	}
	return true
}

// PrevImage moves to the previous image in the folder (respecting Settings.LoopNavigation).
func (s *State) PrevImage() bool {
	if s.Playlist.Len() <= 1 {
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
	s.onActiveChanged()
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
	prev := s.Playlist.Index()
	if _, ok := s.Playlist.Jump(idx); !ok {
		return false
	}
	if idx < prev {
		s.navDir = -1
	} else {
		s.navDir = 1
	}
	s.onActiveChanged()
	return true
}

func (s *State) onActiveChanged() {
	s.pageGen.Add(1)
	if s.Settings.LockZoom {
		// Preserve zoom scale, Fit/FitWidth mode, and pan offset across image switches; reset ephemeral rotation/flip.
		s.Viewport.Rotation90 = 0
		s.Viewport.FlipH = false
		s.Viewport.FlipV = false
		s.Viewport.Pixelated = s.Settings.Pixelated
		s.Viewport.NoUpscaleFit = s.Settings.FitNoUpscale
	} else {
		s.Viewport.Reset()
		s.Viewport.Pixelated = s.Settings.Pixelated
		s.Viewport.NoUpscaleFit = s.Settings.FitNoUpscale
		if s.Settings.DefaultActual {
			s.Viewport.FitMode = false
			s.Viewport.Scale = s.Viewport.ActualScale()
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
	r := s.Cache.Radius()
	var indices []int
	if r <= 0 {
		indices = s.Playlist.WindowIndices(0)
	} else {
		// Directional momentum window: keep 4 ahead in travel direction + 2 behind for 0ms rapid scrubbing.
		ahead := max(r*2, 4)
		behind := max(r, 2)
		indices = s.Playlist.WindowIndicesDir(ahead, behind, s.navDir)
	}
	paths := make([]string, 0, len(indices))
	for _, idx := range indices {
		if p := s.Playlist.At(idx); p != "" {
			paths = append(paths, p)
		}
	}
	s.Cache.SyncWindow(paths)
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
	s.PureCanvas = !s.PureCanvas
}

// ToggleSidebar toggles the right collapsible inspector/edit drawer.
func (s *State) ToggleSidebar() {
	s.SidebarOpen = !s.SidebarOpen
}

// SetEditTab switches cleanly between Adjust (调色), Crop (裁剪), and Annotate (标注) tabs inside the unified editor.
func (s *State) SetEditTab(tab EditTab) {
	if s.Playlist.Current() == "" {
		return
	}
	if s.Mode == ModeInspect {
		s.preEditSidebarOpen = s.SidebarOpen
	}
	wasCrop := s.Mode == ModeQuickEdit && s.CropActive
	wasInspect := s.Mode == ModeInspect

	s.PureCanvas = false
	s.SettingsOpen = false
	s.PaletteOpen = false
	s.GalleryOpen = false
	s.SlideshowActive = false
	s.SlideshowPaused = false
	s.SidebarOpen = true
	s.EditTab = tab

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
	s.openGen.Add(1)
	s.pageGen.Add(1)
	s.clearPendingHydration()
	s.closeActiveArchiveIfDifferent("")
	s.Mode = ModeInspect
	s.EditTab = EditTabAdjust
	s.CropActive = false
	s.AnnotateOpen = false
	s.PureCanvas = false
	s.SidebarOpen = false
	s.preEditSidebarOpen = false
	s.PaletteOpen = false
	s.GalleryOpen = false
	s.SlideshowActive = false
	s.SlideshowPaused = false
	s.Playlist = NewPlaylist()
	s.Playlist.SetSort(s.Settings.SortMode, s.Settings.SortDesc)
	s.syncWatcher()
	s.Viewport.Reset()
	s.Viewport.Pixelated = s.Settings.Pixelated
	s.Viewport.NoUpscaleFit = s.Settings.FitNoUpscale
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
	}
}

// ToggleLang toggles UI language between Simplified Chinese and English and persists.
func (s *State) ToggleLang() i18n.Lang {
	s.Lang = s.Lang.Next()
	s.Settings.Language = s.Lang.Code()
	s.PersistSettings()
	return s.Lang
}

// RemovePathFromPlaylist deletes a specific file path (e.g. from an async Trash/Delete completion)
// and updates the active view safely even if the user switched images while the operation was in flight.
func (s *State) RemovePathFromPlaylist(path string) {
	_, hasMore, activeRemoved := s.Playlist.RemovePath(path)
	if !hasMore {
		s.CloseImage()
		return
	}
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
