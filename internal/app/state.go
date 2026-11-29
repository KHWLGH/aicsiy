package app

import (
	"fmt"
	"path/filepath"

	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/i18n"
)

// Mode represents the primary workspace mode.
type Mode uint8

const (
	ModeInspect Mode = iota
	ModeQuickEdit
)

// BgStyle selects the darkroom canvas backdrop behind images.
type BgStyle uint8

const (
	BgAmbientDarkroom BgStyle = iota // #161618 charcoal with ultra-subtle image chromatic aura for rich Liquid Glass optics
	BgDarkroom                       // Strict color-neutral #161618 charcoal
	BgPureBlack                      // OLED pure black #0A0A0C
	BgChecker                        // Dark transparency checkerboard
)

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
	ShowInFolder(path string)
	TrashFile(path string) error
}

// State holds the complete application state of an aicsiy window.
type State struct {
	Host     WindowHost
	Playlist *Playlist
	Viewport Viewport
	Cache    *cache.RingCache

	Mode        Mode
	PureCanvas  bool
	SidebarOpen bool
	Pinned      bool
	BgStyle     BgStyle
	PaletteOpen bool
	Lang        i18n.Lang

	// Last stage dimensions (DIPs) captured during render for keyboard-triggered zooms.
	StageW float32
	StageH float32

	// Optional hook invoked whenever the active image changes (used by metadata/palette & editor).
	OnImageChanged func(path string)
	// Optional hook invoked when an asset finishes decoding in the prefetch cache.
	OnAssetReady func(path string)
}

// NewState initializes a new State with a sliding [i-2, i+2] prefetch pool.
func NewState(host WindowHost) *State {
	s := &State{
		Host:     host,
		Playlist: NewPlaylist(),
		Viewport: NewViewport(),
		Mode:     ModeInspect,
	}
	s.Cache = cache.NewRingCache(2, 2, decoder.Decode, func(path string) {
		if s.OnAssetReady != nil {
			s.OnAssetReady(path)
		}
		if s.Host != nil {
			s.Host.Update(func() {})
		}
	})
	return s
}

// ActiveInsets returns the Safe Stage Inset margins for the current mode.
func (s *State) ActiveInsets() SafeInsets {
	if s.PureCanvas {
		return PureCanvasInsets()
	}
	if s.Mode == ModeQuickEdit {
		return QuickEditInsets()
	}
	return DefaultInspectInsets()
}

// OpenPath opens a file or folder, scans sibling images, and primes [i-2, i+2].
func (s *State) OpenPath(target string) error {
	cur, err := s.Playlist.Open(target)
	if err != nil {
		return err
	}
	if cur == "" {
		return nil
	}
	s.onActiveChanged()
	return nil
}

// OpenPaths opens one or more dropped/selected file paths.
func (s *State) OpenPaths(paths []string) {
	if len(paths) == 0 {
		return
	}
	if len(paths) == 1 {
		_ = s.OpenPath(paths[0])
		return
	}
	cur := s.Playlist.OpenList(paths)
	if cur != "" {
		s.onActiveChanged()
	}
}

// NextImage advances to the next image in the folder.
func (s *State) NextImage() bool {
	if _, ok := s.Playlist.Next(); !ok {
		return false
	}
	s.onActiveChanged()
	return true
}

// PrevImage moves to the previous image in the folder.
func (s *State) PrevImage() bool {
	if _, ok := s.Playlist.Prev(); !ok {
		return false
	}
	s.onActiveChanged()
	return true
}

// JumpTo switches directly to playlist index idx.
func (s *State) JumpTo(idx int) bool {
	if _, ok := s.Playlist.Jump(idx); !ok {
		return false
	}
	s.onActiveChanged()
	return true
}

func (s *State) onActiveChanged() {
	s.Viewport.Reset()
	s.syncPrefetch()
	cur := s.Playlist.Current()
	if s.Host != nil && cur != "" {
		s.Host.SetTitle(fmt.Sprintf("aicsiy — %s", filepath.Base(cur)))
	}
	if s.OnImageChanged != nil {
		s.OnImageChanged(cur)
	}
}

func (s *State) syncPrefetch() {
	indices := s.Playlist.WindowIndices(s.Cache.Radius())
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

// TogglePin toggles AlwaysOnTop on the host window.
func (s *State) TogglePin() {
	s.Pinned = !s.Pinned
	if s.Host != nil {
		s.Host.SetAlwaysOnTop(s.Pinned)
	}
}

// TogglePureCanvas toggles Tab pure-canvas mode ("All I Can See Is You").
func (s *State) TogglePureCanvas() {
	s.PureCanvas = !s.PureCanvas
}

// ToggleSidebar toggles the right collapsible inspector/edit drawer.
func (s *State) ToggleSidebar() {
	s.SidebarOpen = !s.SidebarOpen
}

// ToggleQuickEdit switches between Inspect and QuickEdit in place.
func (s *State) ToggleQuickEdit() {
	if s.Playlist.Current() == "" {
		return
	}
	if s.Mode == ModeQuickEdit {
		s.Mode = ModeInspect
		return
	}
	s.PureCanvas = false
	s.Mode = ModeQuickEdit
	s.SidebarOpen = true
	s.Viewport.Fit()
}

// CycleBgStyle cycles ambient darkroom -> strict charcoal -> pure black -> checkerboard.
func (s *State) CycleBgStyle() {
	s.BgStyle = (s.BgStyle + 1) % 4
}

// CloseImage closes the active image/folder and returns cleanly to the Welcome screen.
func (s *State) CloseImage() {
	s.Mode = ModeInspect
	s.PureCanvas = false
	s.SidebarOpen = false
	s.PaletteOpen = false
	s.Playlist = NewPlaylist()
	s.Viewport.Reset()
	s.Cache.Clear()
	if s.Host != nil {
		s.Host.SetTitle("aicsiy — All I Can See Is You")
	}
	if s.OnImageChanged != nil {
		s.OnImageChanged("")
	}
}

// ExitQuickEdit leaves Quick Edit mode cleanly back to Inspect mode.
func (s *State) ExitQuickEdit() {
	if s.Mode == ModeQuickEdit {
		s.Mode = ModeInspect
	}
}

// RemoveCurrentFromPlaylist deletes the active index after sending a file to Trash and advances cleanly.
func (s *State) RemoveCurrentFromPlaylist() {
	n := s.Playlist.Len()
	idx := s.Playlist.Index()
	if n == 0 || idx < 0 {
		return
	}
	if n == 1 {
		s.CloseImage()
		return
	}
	files := s.Playlist.Files()
	remaining := append(files[:idx], files[idx+1:]...)
	nextIdx := idx
	if nextIdx >= len(remaining) {
		nextIdx = len(remaining) - 1
	}
	s.Playlist = NewPlaylist()
	s.Playlist.OpenList(remaining)
	s.Playlist.Jump(nextIdx)
	s.onActiveChanged()
}

// ToggleLang toggles UI language between Simplified Chinese and English.
func (s *State) ToggleLang() i18n.Lang {
	s.Lang = s.Lang.Next()
	return s.Lang
}

// Strings returns the active localized UI string table.
func (s *State) Strings() *i18n.Strings {
	return i18n.Get(s.Lang)
}

// HasImage reports whether a file is loaded in the playlist.
func (s *State) HasImage() bool {
	return s.Playlist.Current() != ""
}
