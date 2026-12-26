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
	"aicsiy/internal/archive"
	"aicsiy/internal/i18n"
	"aicsiy/internal/platform"

	myui "github.com/egoist/mygo/ui"
)

// galleryPageSize is kept well below ThumbStore capacity (320) so switching pages or scrolling
// never triggers cache eviction thrashing even on 10,000+ photo directories.
const galleryPageSize = 120

// galleryToolbarHeight is the slim Light Table toolbar (filters · selection · density) docked under the top bar.
const galleryToolbarHeight = float32(36)

// galleryFilterInTopBarMinW is the window width from which the filter capsule sits beside the search box.
const galleryFilterInTopBarMinW = float32(1100)

// gallerySortTrackMinW is the window width from which every sort mode is shown as a segmented track.
const gallerySortTrackMinW = float32(1100)

// gallerySortTopBarMinW is the window width from which the 6-item sort segmented track fits comfortably
// inside the 40px top bar right zone without encroaching on the dead-center [Gallery | View | Edit] tabs.
// Between gallerySortTrackMinW and gallerySortTopBarMinW (e.g. 1280x800), the full sort track docks cleanly
// on the right end of the Light Table toolbar row below the top bar.
const gallerySortTopBarMinW = float32(1520)

// galleryDensity selects the Light Table thumbnail size.
type galleryDensity uint8

const (
	galleryDensityCompact galleryDensity = iota
	galleryDensityStandard
	galleryDensityLarge
)

// galleryDensityTileW maps each density to its target tile width (DIPs).
var galleryDensityTileW = [...]float32{120, 164, 228}

// galleryGeom snapshots the card grid geometry of the visible page so pointer hit-testing
// (marquee selection) never depends on per-element layout queries.
type galleryGeom struct {
	padX, topPad, gap float32
	cardH, rowStride  float32
	cols              int
	startIdx, count   int
}

// galleryMarquee tracks an in-progress rubber-band (框选) drag inside the Light Table content.
type galleryMarquee struct {
	active         bool
	x0, y0, x1, y1 float32
	additive       bool
	base           map[string]string
}

// gallerySelection is the multi-select set keyed by platform.PathKey so it survives re-sorting and filtering.
type gallerySelection struct {
	keys    map[string]string
	anchor  int
	pruneAt uint64
}

// wave2bUIState holds every Wave 2B UI-only state (gallery multi-select, density, marquee, triage and
// batch modals, slideshow/animation extras) outside the AppUI struct so root.go stays untouched.
type wave2bUIState struct {
	sel         gallerySelection
	density     galleryDensity
	marquee     galleryMarquee
	zoomAccum   float32
	triage      triageModalState
	batch       batchModalState
	play        playbackW2BState
	lastFilterK app.FilterKind
}

var wave2bStates sync.Map // *AppUI -> *wave2bUIState

func newWave2BUIState() *wave2bUIState {
	return &wave2bUIState{
		sel:     gallerySelection{keys: make(map[string]string), anchor: -1},
		density: galleryDensityStandard,
	}
}

// w2b returns the per-window Wave 2B UI state (lazily created, keyed by *AppUI).
func (a *AppUI) w2b() *wave2bUIState {
	if v, ok := wave2bStates.Load(a); ok {
		return v.(*wave2bUIState)
	}
	v, _ := wave2bStates.LoadOrStore(a, newWave2BUIState())
	return v.(*wave2bUIState)
}

// releaseWave2BState drops the per-window Wave 2B UI state (call when a window is destroyed).
func (a *AppUI) releaseWave2BState() {
	if s, ok := wave2bStates.LoadAndDelete(a); ok {
		st := s.(*wave2bUIState)
		st.batch.cancelRunning()
	}
}

func (a *AppUI) ToggleGallery() {
	a.guardUnsavedBeforeSwitch(a.toggleGallery)
}

func (a *AppUI) toggleGallery() {
	st := a.State
	if !st.HasImage() {
		return
	}
	st.GalleryOpen = !st.GalleryOpen
	if st.GalleryOpen {
		if st.Compare.Active {
			st.ExitCompare(true)
		}
		st.SettingsOpen = false
		st.PaletteOpen = false
		a.dismissTransientPopovers()
		a.trimCacheToActive(nil, false)
		idx := max(st.Playlist.Index(), 0)
		a.gallerySelected = idx
		a.galleryPage = idx / galleryPageSize
		a.galleryQuery = ""
		a.galleryScroll = myui.ScrollState{}
		a.galleryScrollGen++
		a.galleryScrollNeed = true
		a.galleryClearSelection()
		a.w2b().marquee = galleryMarquee{}
	}
}

// ---------------------------------------------------------------------------
// Multi-select model
// ---------------------------------------------------------------------------

// galleryClearSelection empties the multi-select set.
func (a *AppUI) galleryClearSelection() {
	s := a.w2b()
	clear(s.sel.keys)
	s.sel.anchor = -1
}

// gallerySelectedCount returns the number of multi-selected gallery items.
func (a *AppUI) gallerySelectedCount() int {
	return len(a.w2b().sel.keys)
}

// galleryIsSelected reports whether path is part of the multi-select set.
func (a *AppUI) galleryIsSelected(path string) bool {
	if path == "" {
		return false
	}
	_, ok := a.w2b().sel.keys[platform.PathKey(path)]
	return ok
}

func (a *AppUI) gallerySetSelected(path string, on bool) {
	if path == "" {
		return
	}
	s := a.w2b()
	key := platform.PathKey(path)
	if on {
		s.sel.keys[key] = path
	} else {
		delete(s.sel.keys, key)
	}
}

// galleryToggleSelect flips the multi-select membership of path.
func (a *AppUI) galleryToggleSelect(path string) {
	a.gallerySetSelected(path, !a.galleryIsSelected(path))
}

// gallerySelectRange selects matches[from..to] (inclusive, any order); additive keeps the existing set.
func (a *AppUI) gallerySelectRange(matches []app.FilterMatch, from, to int, additive bool) {
	if len(matches) == 0 {
		return
	}
	if !additive {
		clear(a.w2b().sel.keys)
	}
	lo, hi := min(from, to), max(from, to)
	lo = max(lo, 0)
	hi = min(hi, len(matches)-1)
	for i := lo; i <= hi; i++ {
		a.gallerySetSelected(matches[i].Path, true)
	}
}

// gallerySelectAll selects every currently filtered match (Ctrl+A).
func (a *AppUI) gallerySelectAll(matches []app.FilterMatch) {
	a.gallerySelectRange(matches, 0, len(matches)-1, false)
}

// gallerySelectPaths replaces the multi-select set with the given paths.
func (a *AppUI) gallerySelectPaths(paths []string) {
	a.galleryClearSelection()
	for _, p := range paths {
		a.gallerySetSelected(p, true)
	}
}

// galleryCullingTargets returns the multi-selected paths when >=1 is selected,
// otherwise the currently focused match path.
func (a *AppUI) galleryCullingTargets(matches []app.FilterMatch) []string {
	if sel := a.gallerySelectionPaths(); len(sel) > 0 {
		return sel
	}
	if a.gallerySelected >= 0 && a.gallerySelected < len(matches) {
		return []string{matches[a.gallerySelected].Path}
	}
	return nil
}

// gallerySelectionPaths returns the multi-selected paths in playlist order.
func (a *AppUI) gallerySelectionPaths() []string {
	s := a.w2b()
	if len(s.sel.keys) == 0 {
		return nil
	}
	pl := a.State.Playlist
	out := make([]string, 0, len(s.sel.keys))
	for i := 0; i < pl.Len(); i++ {
		p := pl.At(i)
		if _, ok := s.sel.keys[platform.PathKey(p)]; ok {
			out = append(out, p)
		}
	}
	return out
}

// galleryPruneSelection drops selected paths no longer present in the playlist (moved, trashed, renamed).
func (a *AppUI) galleryPruneSelection() {
	s := a.w2b()
	gen := a.State.Playlist.Gen()
	if s.sel.pruneAt == gen {
		return
	}
	s.sel.pruneAt = gen
	if len(s.sel.keys) == 0 {
		return
	}
	for key, p := range s.sel.keys {
		if a.State.Playlist.IndexOf(p) < 0 {
			delete(s.sel.keys, key)
		}
	}
}

// galleryClickItem applies Ctrl (toggle) / Shift (range) / plain click semantics and reports whether
// the plain click should open the image.
func (a *AppUI) galleryClickItem(matches []app.FilterMatch, absPos int, mods myui.Modifiers) bool {
	if absPos < 0 || absPos >= len(matches) {
		return false
	}
	s := a.w2b()
	switch {
	case mods&(myui.Ctrl|myui.Cmd|myui.Super) != 0 && mods&myui.Shift == 0:
		a.galleryToggleSelect(matches[absPos].Path)
		s.sel.anchor = absPos
		a.gallerySelected = absPos
		return false
	case mods&myui.Shift != 0:
		anchor := s.sel.anchor
		if anchor < 0 || anchor >= len(matches) {
			anchor = a.gallerySelected
		}
		additive := mods&(myui.Ctrl|myui.Cmd|myui.Super) != 0
		a.gallerySelectRange(matches, anchor, absPos, additive)
		s.sel.anchor = anchor
		a.gallerySelected = absPos
		return false
	default:
		a.galleryClearSelection()
		s.sel.anchor = absPos
		a.gallerySelected = absPos
		return true
	}
}

// openGalleryItem leaves the Light Table and jumps to playlist index idx.
func (a *AppUI) openGalleryItem(idx int) {
	st := a.State
	if idx < 0 || idx >= st.Playlist.Len() {
		return
	}
	a.galleryClearSelection()
	st.GalleryOpen = false
	st.JumpTo(idx)
}

// ---------------------------------------------------------------------------
// Density, filters & sort helpers
// ---------------------------------------------------------------------------

// galleryTileWidth returns the active Light Table tile width (compact 120 / standard 164 / large 228).
func (a *AppUI) galleryTileWidth() float32 {
	d := a.w2b().density
	if int(d) >= len(galleryDensityTileW) {
		d = galleryDensityStandard
	}
	return galleryDensityTileW[d]
}

// setGalleryDensity switches the Light Table thumbnail density and keeps the focused tile visible.
func (a *AppUI) setGalleryDensity(d galleryDensity) bool {
	if int(d) >= len(galleryDensityTileW) {
		return false
	}
	s := a.w2b()
	if s.density == d {
		return false
	}
	s.density = d
	a.galleryScrollNeed = true
	return true
}

// stepGalleryDensity grows (+1) or shrinks (-1) the thumbnail density (Ctrl+wheel).
func (a *AppUI) stepGalleryDensity(delta int) bool {
	cur := int(a.w2b().density)
	next := min(max(cur+delta, 0), len(galleryDensityTileW)-1)
	return a.setGalleryDensity(galleryDensity(next))
}

// setGalleryFilterKind applies a media-type filter capsule (All / RAW / Animated / Static).
func (a *AppUI) setGalleryFilterKind(kind app.FilterKind) {
	st := a.State
	if st.Playlist.FilterKind() == kind {
		return
	}
	st.Playlist.SetFilterKind(kind)
	a.galleryPage = 0
	a.gallerySelected = 0
	a.galleryScroll = myui.ScrollState{}
	a.galleryScrollGen++
}

type gallerySortOpt struct {
	mode  app.SortMode
	label string
}

func gallerySortModes(tr *i18n.Strings) []gallerySortOpt {
	return []gallerySortOpt{
		{app.SortByName, tr.SortByName},
		{app.SortByModTime, tr.SortByModTime},
		{app.SortByDateTaken, tr.SortByDateTaken},
		{app.SortBySize, tr.SortBySize},
		{app.SortByType, tr.SortByType},
		{app.SortByShuffle, tr.SortByShuffle},
	}
}

// gallerySortDefaultDesc reports the natural direction of a freshly picked sort mode (newest / largest first).
func gallerySortDefaultDesc(mode app.SortMode) bool {
	return mode == app.SortByModTime || mode == app.SortBySize || mode == app.SortByDateTaken
}

// applyGallerySort selects a sort mode from the Light Table, toggling direction when re-picked
// (re-picking Shuffle re-rolls the order instead).
func (a *AppUI) applyGallerySort(c *myui.Context, mode app.SortMode) {
	st := a.State
	if st.Settings.SortMode == mode {
		if mode == app.SortByShuffle {
			a.reshuffleGallery(c)
			return
		}
		st.SetSort(mode, !st.Settings.SortDesc)
		return
	}
	st.SetSort(mode, gallerySortDefaultDesc(mode))
}

func (a *AppUI) reshuffleGallery(c *myui.Context) {
	a.State.Reshuffle()
	a.galleryScrollNeed = true
	if c != nil {
		c.Toast(a.tr().ToastReshuffled)
	}
}

func gallerySortLabel(tr *i18n.Strings, mode app.SortMode) string {
	for _, o := range gallerySortModes(tr) {
		if o.mode == mode {
			return o.label
		}
	}
	return tr.SortByName
}

// buildGalleryFilterSegment renders the compact media-type filter capsule (全部 / RAW / 动图 / 静图).
func (a *AppUI) buildGalleryFilterSegment(c *myui.Context, tr *i18n.Strings, keyPrefix string) {
	st := a.State
	opts := []struct {
		kind  app.FilterKind
		label string
	}{
		{app.FilterAll, tr.FilterAll},
		{app.FilterRAW, tr.FilterRAW},
		{app.FilterAnimated, tr.FilterAnimated},
		{app.FilterStatic, tr.FilterStatic},
	}
	track := myui.Row(c.Key(keyPrefix+"-filter-track")).
		Height(26).Padding(2).Gap(2).Shrink(0).AlignItems(myui.Center).
		Radius(RadiusControl).Background(ColorMatteTrackBg).Border(1, ColorControlBorder)
	track.Children(func() {
		for _, o := range opts {
			o := o
			act := st.Playlist.FilterKind() == o.kind
			btn := myui.Box(c.Key(keyPrefix+"-filter-"+strconv.Itoa(int(o.kind)))).
				Height(20).Padding(0, 8).Center().Cursor(myui.CursorPointer).
				Radius(RadiusSubControl).Label(o.label)
			if act {
				btn.Background(ColorSegmentedThumbBg)
			} else if btn.Hovered() {
				btn.Background(ColorChromeHoverBg)
			}
			fg := ColorTextMuted
			weight := 500
			if act || btn.Hovered() {
				fg = ColorTextPrimary
			}
			if act {
				weight = 600
			}
			btn.Children(func() {
				myui.Text(c, o.label).FontSize(11).FontWeight(weight).TextColor(fg).NoWrap()
			})
			if btn.Clicked() {
				a.setGalleryFilterKind(o.kind)
			}
		}
	})
}

// buildTopBarGalleryLeft renders Gallery search and match count inside the left zone of the 44px top bar.
func (a *AppUI) buildTopBarGalleryLeft(c *myui.Context, winW float32, tr *i18n.Strings) {
	st := a.State
	prevQuery := a.galleryQuery
	matches := st.Playlist.Filter(a.galleryQuery)

	myui.Box(c).Padding(2, 7).Radius(RadiusControl).Background(ColorControlFillBg).Border(1, ColorControlBorder).Shrink(0).Children(func() {
		myui.Text(c, fmt.Sprintf(tr.GalleryCountFmt, len(matches))).
			FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextSecondary).NoWrap()
	})

	searchMaxW := float32(230)
	if winW < 820 {
		searchMaxW = 136
	}
	searchBox := myui.Row(c.Key("gallery-search-box")).
		Grow(1).MinWidth(80).MaxWidth(searchMaxW).Height(26).Padding(0, 8).Gap(6).
		AlignItems(myui.Center).Radius(RadiusControl).
		Background(ColorControlFillBg).Border(1, ColorControlBorder).
		Tooltip(tr.GalleryFilterHint)
	searchFocused := false
	searchBox.Children(func() {
		myui.Icon(c, IconSearch).Size(12, 12).TextColor(ColorTextMuted).Shrink(0)
		inp := myui.TextInputBase(c.Key("gallery-search-inp"), &a.galleryQuery).
			Grow(1).MinWidth(0).FontSize(11.5).Padding(0).
			Background(myui.Transparent).Border(0, myui.Transparent).
			FocusRingColor(myui.Transparent).TextColor(ColorTextPrimary).
			Placeholder(tr.GalleryFilterHint).Label(tr.GallerySearchHint)
		searchFocused = inp.Focused()
		if inp.Submitted() && len(matches) > 0 {
			sel := max(min(a.gallerySelected, len(matches)-1), 0)
			a.openGalleryItem(matches[sel].Index)
		}
		if a.galleryQuery != "" {
			clr := myui.Box(c.Key("gallery-search-clr")).
				Size(18, 18).Radius(RadiusSubControl).Center().Shrink(0).
				Cursor(myui.CursorPointer).Label(tr.CancelBtn)
			if clr.Hovered() {
				clr.Background(ColorChromeHoverBg)
			}
			clr.Children(func() {
				myui.Icon(c, IconWinClose).Size(9, 9).TextColor(ColorTextMuted)
			})
			if clr.Clicked() {
				a.galleryQuery = ""
				a.galleryPage = 0
				a.gallerySelected = 0
			}
		}
	})
	if searchFocused {
		searchBox.Border(1, ColorAccentBorder)
	}
	if winW >= galleryFilterInTopBarMinW {
		a.buildGalleryFilterSegment(c, tr, "gtop")
	}
	if a.galleryQuery != prevQuery {
		a.galleryPage = 0
		a.gallerySelected = 0
		a.galleryScroll = myui.ScrollState{}
		a.galleryScrollGen++
	}
}

// buildTopBarGalleryRight renders compact sort controls inside the right zone of the 44px top bar
// when wide enough to clear the centered workspace tabs (winW >= gallerySortTopBarMinW) or as a compact
// cycle pill on narrow windows (winW < gallerySortTrackMinW). At mid-desktop widths (1100..1519 DIPs),
// the full sort track docks cleanly on the right of gallery-toolbar below the top bar.
func (a *AppUI) buildTopBarGalleryRight(c *myui.Context, winW float32, tr *i18n.Strings) {
	if winW >= gallerySortTopBarMinW {
		a.buildGallerySortControls(c, winW, tr, true)
	} else if winW < gallerySortTrackMinW {
		a.buildGallerySortControls(c, winW, tr, false)
	}
}

func (a *AppUI) buildGallerySortControls(c *myui.Context, winW float32, tr *i18n.Strings, fullTrack bool) {
	st := a.State
	shuffleActive := st.Settings.SortMode == app.SortByShuffle

	if fullTrack {
		track := myui.Row(c.Key("gallery-sort-track")).
			Height(26).Padding(2).Gap(2).Shrink(0).AlignItems(myui.Center).
			Radius(RadiusControl).Background(ColorMatteTrackBg).Border(1, ColorControlBorder)
		track.Children(func() {
			for _, sm := range gallerySortModes(tr) {
				sm := sm
				act := st.Settings.SortMode == sm.mode
				btn := myui.Box(c.Key("gsort-"+strconv.Itoa(int(sm.mode)))).
					Height(20).Padding(0, 7).Center().Cursor(myui.CursorPointer).Label(sm.label)
				btn.Radius(RadiusSubControl)
				if act {
					btn.Background(ColorSegmentedThumbBg)
				} else if btn.Hovered() {
					btn.Background(ColorChromeHoverBg)
				}
				fg := ColorTextMuted
				weight := 500
				if act {
					fg = ColorTextPrimary
					weight = 600
				} else if btn.Hovered() {
					fg = ColorTextPrimary
				}
				btn.Children(func() {
					myui.Text(c, sm.label).FontSize(11).FontWeight(weight).TextColor(fg).NoWrap()
				})
				if btn.Clicked() {
					a.applyGallerySort(c, sm.mode)
				}
			}
		})
	} else {
		curSortLbl := gallerySortLabel(tr, st.Settings.SortMode)
		cycBtn := myui.Row(c.Key("gallery-sort-compact")).
			Height(26).Padding(0, 8).Gap(4).AlignItems(myui.Center).Shrink(0).
			Cursor(myui.CursorPointer).Label(curSortLbl)
		StyleSubtleBtn(cycBtn, RadiusControl, false, cycBtn.Hovered())
		cycBtn.Children(func() {
			myui.Text(c, curSortLbl).FontSize(11).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()
		})
		if cycBtn.Clicked() {
			modes := gallerySortModes(tr)
			next := modes[0].mode
			for i, o := range modes {
				if o.mode == st.Settings.SortMode {
					next = modes[(i+1)%len(modes)].mode
					break
				}
			}
			st.SetSort(next, gallerySortDefaultDesc(next))
		}
	}

	if shuffleActive {
		reBtn := myui.Row(c.Key("gallery-reshuffle")).
			Height(26).Padding(0, 9).Gap(5).AlignItems(myui.Center).Shrink(0).
			Cursor(myui.CursorPointer).Tooltip(tr.ReshuffleBtn).Label(tr.ReshuffleBtn)
		StyleSubtleBtn(reBtn, RadiusControl, false, reBtn.Hovered())
		reBtn.Children(func() {
			myui.Icon(c, IconReset).Size(11.5, 11.5).TextColor(ColorTextPrimary)
			if winW >= 900 {
				myui.Text(c, tr.ReshuffleBtn).FontSize(11).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()
			}
		})
		if reBtn.Clicked() {
			a.reshuffleGallery(c)
		}
		return
	}

	dirSym := "↑"
	if st.Settings.SortDesc {
		dirSym = "↓"
	}
	dirBtn := myui.Box(c.Key("gallery-sort-dir")).
		Size(26, 26).Center().Shrink(0).Cursor(myui.CursorPointer).
		Tooltip(tr.SortAsc + " / " + tr.SortDesc).Label(dirSym)
	StyleSubtleBtn(dirBtn, RadiusControl, false, dirBtn.Hovered())
	dirBtn.Children(func() {
		myui.Text(c, dirSym).FontSize(11.5).Font(FontMono).Bold().TextColor(ColorTextPrimary)
	})
	if dirBtn.Clicked() {
		st.SetSort(st.Settings.SortMode, !st.Settings.SortDesc)
	}
}

// ---------------------------------------------------------------------------
// Light Table workspace
// ---------------------------------------------------------------------------

// buildGalleryOverlay renders a full-window first-class Light Table workspace (G) directly
// below the 44px unified top bar — zero floating modal box, zero peeking chrome.
func (a *AppUI) buildGalleryOverlay(c *myui.Context) {
	st := a.State
	if !st.GalleryOpen || !st.HasImage() {
		return
	}
	tr := a.tr()
	winW, winH := c.Size()
	ws := a.w2b()
	a.galleryPruneSelection()

	matches := st.Playlist.Filter(a.galleryQuery)
	if a.gallerySelected >= len(matches) {
		a.gallerySelected = max(len(matches)-1, 0)
	}
	if a.gallerySelected < 0 {
		a.gallerySelected = 0
	}

	totalPages := max((len(matches)+galleryPageSize-1)/galleryPageSize, 1)
	if a.galleryPage >= totalPages {
		a.galleryPage = totalPages - 1
	}
	if a.galleryPage < 0 {
		a.galleryPage = 0
	}

	padX := float32(20)
	if winW < 720 {
		padX = 12
	}
	innerW := max(winW-padX*2, 240)
	tileW := a.galleryTileWidth()
	if innerW < 560 {
		tileW = min(tileW, 120)
	}
	gap := float32(10)
	cols := max(int((innerW+gap)/(tileW+gap)), 2)

	selectItem := func(idx int) {
		if len(matches) == 0 {
			a.gallerySelected = 0
			a.galleryPage = 0
			return
		}
		if idx < 0 {
			idx = 0
		}
		if idx >= len(matches) {
			idx = len(matches) - 1
		}
		a.gallerySelected = idx
		a.galleryPage = idx / galleryPageSize
		a.galleryScrollNeed = true
	}

	setPage := func(page int) {
		if page < 0 {
			page = 0
		}
		if page >= totalPages {
			page = totalPages - 1
		}
		a.galleryPage = page
		a.galleryScroll = myui.ScrollState{}
		a.galleryScrollGen++
		start := page * galleryPageSize
		end := min(start+galleryPageSize, len(matches))
		if a.gallerySelected < start || a.gallerySelected >= end {
			a.gallerySelected = start
		}
	}

	extend := func(next int, shift bool) {
		next = min(max(next, 0), len(matches)-1)
		if shift {
			anchor := ws.sel.anchor
			if anchor < 0 || anchor >= len(matches) {
				anchor = a.gallerySelected
				ws.sel.anchor = anchor
			}
			a.gallerySelectRange(matches, anchor, next, false)
		}
		selectItem(next)
	}

	galleryModalBlocked := a.confirmDeleteOpen || a.confirmStripMetaOpen || a.renameOpen || a.archivePwdOpen ||
		a.exifEditModalOpen() || a.ocrQRModalOpen() || a.wallpaper.open || a.savePrompt != savePromptNone ||
		len(a.pendingOpenPaths) > 0 || st.SettingsOpen || st.PaletteOpen || a.triageModalOpen() || a.batchModalOpen()
	if !galleryModalBlocked && !c.FocusTakesText() && len(matches) > 0 {
		if c.Shortcut(myui.Cmd, myui.KeyA) || (myui.Cmd != myui.Ctrl && c.Shortcut(myui.Ctrl, myui.KeyA)) {
			a.gallerySelectAll(matches)
		}
		switch {
		case c.Shortcut(myui.Shift, myui.KeyRight):
			extend(a.gallerySelected+1, true)
		case c.Shortcut(0, myui.KeyRight):
			extend(a.gallerySelected+1, false)
		case c.Shortcut(myui.Shift, myui.KeyLeft):
			extend(a.gallerySelected-1, true)
		case c.Shortcut(0, myui.KeyLeft):
			extend(a.gallerySelected-1, false)
		case c.Shortcut(myui.Shift, myui.KeyDown):
			extend(a.gallerySelected+cols, true)
		case c.Shortcut(0, myui.KeyDown):
			extend(a.gallerySelected+cols, false)
		case c.Shortcut(myui.Shift, myui.KeyUp):
			extend(a.gallerySelected-cols, true)
		case c.Shortcut(0, myui.KeyUp):
			extend(a.gallerySelected-cols, false)
		case c.Shortcut(myui.Shift, myui.KeyHome):
			extend(0, true)
		case c.Shortcut(0, myui.KeyHome):
			extend(0, false)
		case c.Shortcut(myui.Shift, myui.KeyEnd):
			extend(len(matches)-1, true)
		case c.Shortcut(0, myui.KeyEnd):
			extend(len(matches)-1, false)
		case c.Shortcut(0, myui.KeyPageDown):
			setPage(a.galleryPage + 1)
		case c.Shortcut(0, myui.KeyPageUp):
			setPage(a.galleryPage - 1)
		}
		if !c.ShortcutRepeated() {
			for rating := 0; rating <= 5; rating++ {
				k := myui.Key0 + myui.Key(rating)
				if c.Shortcut(0, k) || c.Shortcut(myui.Cmd, k) || (myui.Cmd != myui.Ctrl && c.Shortcut(myui.Ctrl, k)) {
					a.applyCullingRating(c, a.galleryCullingTargets(matches), rating)
					break
				}
			}
			switch {
			case c.Shortcut(0, myui.KeyP) || a.matchShortcut(c, app.ShortcutCullPick, false):
				a.applyCullingFlag(c, a.galleryCullingTargets(matches), app.MarkPick)
			case c.Shortcut(0, myui.KeyX) || a.matchShortcut(c, app.ShortcutCullReject, false):
				a.applyCullingFlag(c, a.galleryCullingTargets(matches), app.MarkReject)
			case c.Shortcut(0, myui.KeyU) || a.matchShortcut(c, app.ShortcutCullClear, false):
				a.clearCullingOnPaths(c, a.galleryCullingTargets(matches))
			}
		}
	}

	panel := myui.Box(c.Key("gallery-panel")).
		Fill().Padding(topBarHeight, 0, 0, 0).
		Label(tr.GalleryTitle).
		ObserveInput(func(ev myui.InputEvent) {
			if galleryModalBlocked {
				return
			}
			if ev.Kind == myui.InputKeyDown && len(matches) > 0 && !c.FocusTakesText() {
				switch ev.Key {
				case myui.KeyEnter:
					a.openGalleryItem(matches[a.gallerySelected].Index)
				case myui.KeyDelete:
					if sel := a.gallerySelectionPaths(); len(sel) >= 2 && ev.Mods&myui.Shift == 0 {
						a.openBatchTrash(sel)
						return
					}
					target := matches[a.gallerySelected].Index
					st.JumpTo(target)
					if ev.Mods&myui.Shift != 0 {
						a.requestPermDeleteCurrent(c)
					} else {
						a.requestTrashCurrent(c)
					}
				case myui.KeyF2:
					if sel := a.gallerySelectionPaths(); len(sel) >= 2 {
						a.openBatchRename(sel)
						return
					}
					target := matches[a.gallerySelected].Index
					a.openGalleryItem(target)
					a.openRenameModal()
				}
			}
		})
	if a.effectiveReduceTransparency() {
		panel.Background(ColorDarkroomBg)
	}

	panel.Children(func() {
		startIdx := a.galleryPage * galleryPageSize
		if startIdx > len(matches) {
			startIdx = 0
		}
		visible := matches[startIdx:min(startIdx+galleryPageSize, len(matches))]
		curPath := st.Playlist.Current()
		selCount := len(ws.sel.keys)

		bottomPad := float32(20)
		if totalPages > 1 {
			bottomPad = bottomBarHeight + 20
		}
		if selCount >= 2 {
			bottomPad += 56
		}
		const (
			topPad       = float32(10)
			cardPad      = float32(6)
			cardGap      = float32(6)
			cardLabelH   = float32(16)
			cardBorderSl = float32(4)
		)
		thumbH := float32(math.Round(float64(tileW * 0.70)))
		cardH := thumbH + cardGap + cardLabelH + cardPad*2 + cardBorderSl
		rowStride := cardH + gap

		scrollKey := fmt.Sprintf("gallery-scroll-%d-%d", a.galleryPage, a.galleryScrollGen)
		viewH := max(winH-topBarHeight-galleryToolbarHeight, 240)

		totalRows := (len(visible) + cols - 1) / cols
		if a.galleryScrollNeed && totalRows > 0 {
			selRel := a.gallerySelected - startIdx
			if selRel >= 0 && selRel < len(visible) {
				selRow := selRel / cols
				rowTop := topPad + float32(selRow)*rowStride
				rowBot := rowTop + cardH
				visTop := max(a.galleryScroll.Y, 0)
				visBot := visTop + max(viewH-bottomPad, cardH)
				if rowTop < visTop {
					a.galleryScroll.Y = max(rowTop-topPad, 0)
				} else if rowBot > visBot {
					a.galleryScroll.Y = max(rowBot-max(viewH-bottomPad, cardH), 0)
				}
			}
		}

		geom := galleryGeom{
			padX: padX, topPad: topPad, gap: gap,
			cardH: cardH, rowStride: rowStride,
			cols: cols, startIdx: startIdx, count: len(visible),
		}

		myui.Column(c.Key("gallery-body")).Fill().Children(func() {
			a.buildGalleryToolbar(c, tr, winW, padX, matches)

			scrollBox := myui.Scroll(c.Key(scrollKey)).FillWidth().Grow(1).Basis(0).MinHeight(0).Clip().TrackScroll(&a.galleryScroll)
			if lbH := scrollBox.LayoutBounds().H; lbH > 1 {
				viewH = lbH
			}

			startRow, endRow := galleryVisibleRowWindow(a.galleryScroll.Y, viewH, topPad, rowStride, totalRows)

			if a.thumbStore != nil {
				dpi := float32(max(st.Viewport.DeviceRatio(), 1))
				wantSide := int(math.Round(float64(tileW * dpi)))
				a.thumbStore.SetTargetSide(wantSide)
				if len(visible) > 0 {
					ck := &a.galleryCancelKey
					pGen := st.Playlist.Gen()
					if !ck.valid || ck.startRow != startRow || ck.endRow != endRow ||
						ck.page != a.galleryPage || ck.query != a.galleryQuery ||
						ck.playlistGen != pGen || ck.cols != cols || ck.curPath != curPath {
						keep := make(map[string]bool, (endRow-startRow)*cols+2)
						if curPath != "" {
							keep[platform.PathKey(curPath)] = true
						}
						for rowIdx := startRow; rowIdx < endRow; rowIdx++ {
							r := rowIdx * cols
							rowEnd := min(r+cols, len(visible))
							for i := r; i < rowEnd; i++ {
								keep[platform.PathKey(visible[i].Path)] = true
							}
						}
						a.thumbStore.CancelOutside(keep)
						ck.valid = true
						ck.startRow = startRow
						ck.endRow = endRow
						ck.page = a.galleryPage
						ck.query = a.galleryQuery
						ck.playlistGen = pGen
						ck.cols = cols
						ck.curPath = curPath
					}
				}
			}

			scrollBox.Children(func() {
				content := myui.Column(c.Key("gallery-content")).
					FillWidth().MinHeight(viewH).Padding(topPad, padX, bottomPad, padX).Gap(gap)
				contentW := winW
				if lbW := content.LayoutBounds().W; lbW > 1 {
					contentW = lbW
				}
				content.HandleInput(func(ev myui.InputEvent) bool {
					return a.galleryContentInput(ev, geom, contentW, matches)
				})
				content.Children(func() {
					if len(visible) == 0 {
						myui.Box(c).FillWidth().Padding(48).Center().Children(func() {
							myui.Text(c, tr.CmdNoResults).FontSize(13).TextColor(ColorTextMuted)
						})
						return
					}
					if startRow > 0 {
						topSpacerH := max(float32(startRow)*rowStride-gap, 0)
						if topSpacerH > 0 {
							myui.Box(c.Key("g-top-spacer")).FillWidth().Height(topSpacerH).Shrink(0)
						}
					}
					for rowIdx := startRow; rowIdx < endRow; rowIdx++ {
						r := rowIdx * cols
						rowEnd := min(r+cols, len(visible))
						myui.Row(c.Key("grow-" + strconv.Itoa(startIdx+r))).FillWidth().Height(cardH).Gap(gap).Shrink(0).Children(func() {
							for i := r; i < rowEnd; i++ {
								a.buildGalleryCard(c, matches, visible[i], startIdx+i, curPath, cardH, thumbH, cardPad, cardGap, cardLabelH)
							}
							for pad := rowEnd - r; pad < cols; pad++ {
								myui.Box(c).Grow(1).Basis(0).MinWidth(0)
							}
						})
					}
					if remRows := totalRows - endRow; remRows > 0 {
						botSpacerH := max(float32(remRows)*rowStride-gap, 0)
						if botSpacerH > 0 {
							myui.Box(c.Key("g-bot-spacer")).FillWidth().Height(botSpacerH).Shrink(0)
						}
					}
					if mq := ws.marquee; mq.active {
						x0, x1 := min(mq.x0, mq.x1), max(mq.x0, mq.x1)
						y0, y1 := min(mq.y0, mq.y1), max(mq.y0, mq.y1)
						myui.Box(c.Key("g-marquee")).
							Absolute().Left(x0).Top(y0).Size(max(x1-x0, 1), max(y1-y0, 1)).
							Radius(2).Background(ColorAccentCyan.Alpha(0.12)).Border(1, ColorAccentCyan).
							PassThrough()
					}
				})
			})
		})

		barBottom := float32(16)
		if totalPages > 1 {
			barBottom = bottomBarHeight + 10
		}
		if selCount >= 2 {
			a.buildGalleryBatchBar(c, tr, winW, barBottom)
		}

		// Clean full-width docked pagination bar floating over the bottom edge of the gallery scroll
		if totalPages > 1 {
			pager := myui.Row(c.Key("gallery-pager")).
				Absolute().Bottom(0).Left(0).Right(0).
				Height(bottomBarHeight).Padding(0, padX).Gap(6).
				Justify(myui.Center).AlignItems(myui.Center)
			a.styleScrollChromeBar(pager)
			pager.Children(func() {
				prevBtn := myui.Box(c.Key("gpage-prev")).Size(28, 28).Center().Label(tr.GalleryPrevPage)
				if a.galleryPage > 0 {
					prevBtn.Cursor(myui.CursorPointer)
					StyleMattePill(prevBtn, RadiusControl, false, prevBtn.Hovered())
				} else {
					prevBtn.Opacity(0.35)
				}
				prevBtn.Children(func() {
					myui.Icon(c, IconChevronLeft).Size(12.5, 12.5).TextColor(ColorTextPrimary)
				})
				if a.galleryPage > 0 && prevBtn.Clicked() {
					setPage(a.galleryPage - 1)
				}

				myui.Text(c, fmt.Sprintf(tr.GalleryPageFmt, a.galleryPage+1, totalPages)).
					Padding(0, 8).FontSize(11.5).Font(FontMono).FontFeatures("tnum").
					TextColor(ColorTextSecondary).NoWrap().Shrink(0)

				nextBtn := myui.Box(c.Key("gpage-next")).Size(28, 28).Center().Label(tr.GalleryNextPage)
				if a.galleryPage < totalPages-1 {
					nextBtn.Cursor(myui.CursorPointer)
					StyleMattePill(nextBtn, RadiusControl, false, nextBtn.Hovered())
				} else {
					nextBtn.Opacity(0.35)
				}
				nextBtn.Children(func() {
					myui.Icon(c, IconChevronRight).Size(12.5, 12.5).TextColor(ColorTextPrimary)
				})
				if a.galleryPage < totalPages-1 && nextBtn.Clicked() {
					setPage(a.galleryPage + 1)
				}
			})
		}
	})
}

// buildGalleryCard renders one Light Table tile with current / focus / multi-select states,
// Ctrl / Shift click selection and the per-item quick context menu.
func (a *AppUI) buildGalleryCard(
	c *myui.Context,
	matches []app.FilterMatch,
	m app.FilterMatch,
	absPos int,
	curPath string,
	cardH, thumbH, cardPad, cardGap, cardLabelH float32,
) {
	st := a.State
	isCurrent := platform.EqualPath(m.Path, curPath)
	isFocus := absPos == a.gallerySelected
	isMulti := a.galleryIsSelected(m.Path)
	cullMark := st.CullingMark(m.Path)

	card := myui.Column(c.Key("gtile-" + strconv.Itoa(m.Index))).
		Grow(1).Basis(0).MinWidth(0).Height(cardH).Padding(cardPad).Gap(cardGap).
		Radius(RadiusContainer).Cursor(myui.CursorPointer).
		Tooltip(fmt.Sprintf("#%d · %s", m.Index+1, m.Name)).
		Label(m.Name)
	hov := card.Hovered()
	switch {
	case isMulti:
		card.Background(ColorSurfaceCardHover).Border(2, ColorAccentCyan)
	case isCurrent:
		card.Background(ColorSurfaceCardItem).Border(1.5, ColorAccentCyan)
	case isFocus || hov:
		card.Background(ColorSurfaceCardHover).Border(1, ColorControlHoverBorder)
	default:
		card.Background(ColorSettingsCardBg).Border(1, ColorSettingsCardBorder)
	}
	if cullMark.Flag == app.MarkReject && !isMulti && !isFocus && !hov {
		card.Opacity(0.62)
	}

	if isFocus && a.galleryScrollNeed {
		card.ScrollIntoView()
		a.galleryScrollNeed = false
	}

	bmp := a.thumbStore.Bitmap(m.Path)
	failed := bmp == nil && a.thumbStore.Failed(m.Path)
	drawAlphaGrid := false
	if st.Settings.ShowAlphaGrid && bmp != nil && !formatIsAlwaysOpaque(filepath.Ext(m.Path)) {
		if hasAlpha, known := a.thumbStore.HasAlpha(m.Path); known {
			drawAlphaGrid = hasAlpha
		}
	}
	card.Children(func() {
		thumbBox := myui.Box(c).FillWidth().Height(thumbH).Radius(RadiusControl).Shrink(0)
		thumbBox.Draw(func(p *myui.Painter, rect myui.Rect) {
			if bmp != nil {
				p.Clip(rect, RadiusControl, func() {
					if drawAlphaGrid {
						a.drawInBoundsAlphaGrid(p, rect)
					}
					p.Image(bmp, rect, myui.Cover)
				})
			} else {
				p.Fill(rect, ColorControlFillBg, RadiusControl)
			}
		})
		if failed {
			thumbBox.Center().Children(func() {
				myui.Icon(c, IconClipWarn).Size(18, 18).TextColor(ColorTextMuted)
			})
		}
		myui.Row(c).FillWidth().Height(cardLabelH).AlignItems(myui.Center).Gap(4).Shrink(0).Children(func() {
			myui.Text(c, filepath.Base(m.Name)).
				Grow(1).MinWidth(0).FontSize(11).TextColor(ColorTextPrimary).
				SingleLine().TruncateMiddle()
		})
		if cullMark.Flag == app.MarkPick {
			myui.Box(c.Key("gcull-flag-"+strconv.Itoa(m.Index))).
				Absolute().Top(cardPad+5).Left(cardPad+5).Size(17, 17).
				Radius(5).Background(colorCullPickBg).Border(1, myui.RGBA(255, 255, 255, 0.35)).
				Center().PassThrough().
				Children(func() {
					myui.Icon(c, IconCheck).Size(10, 10).TextColor(myui.Hex("#FFFFFF"))
				})
		} else if cullMark.Flag == app.MarkReject {
			myui.Box(c.Key("gcull-flag-"+strconv.Itoa(m.Index))).
				Absolute().Top(cardPad+5).Left(cardPad+5).Size(17, 17).
				Radius(5).Background(colorCullRejectBg).Border(1, myui.RGBA(255, 255, 255, 0.35)).
				Center().PassThrough().
				Children(func() {
					myui.Icon(c, IconWinClose).Size(9, 9).TextColor(myui.Hex("#FFFFFF"))
				})
		}
		if cullMark.Rating > 0 {
			myui.Box(c.Key("gcull-star-"+strconv.Itoa(m.Index))).
				Absolute().Bottom(cardPad+cardLabelH+cardGap+4).Left(cardPad+5).
				Height(16).Padding(0, 5).Radius(4).
				Background(colorCullPillBg).Border(1, myui.RGBA(255, 255, 255, 0.14)).
				Center().PassThrough().
				Children(func() {
					myui.Text(c, "★"+strconv.Itoa(int(cullMark.Rating))).
						FontSize(9.5).Font(FontMono).FontWeight(700).TextColor(colorCullStarFg).NoWrap()
				})
		}
		if isMulti {
			myui.Box(c.Key("gsel-badge-"+strconv.Itoa(m.Index))).
				Absolute().Top(cardPad+5).Right(cardPad+5).Size(18, 18).
				Radius(9).Background(ColorAccentBtnBg).Border(1, myui.RGBA(255, 255, 255, 0.55)).
				Center().PassThrough().
				Children(func() {
					myui.Icon(c, IconCheck).Size(11, 11).TextColor(ColorAccentText)
				})
		}
	})

	if card.Clicked() {
		if a.galleryClickItem(matches, absPos, c.Modifiers()) {
			a.openGalleryItem(m.Index)
		}
	}
	gMenu := myui.ContextMenuBase(c, card, a.compareUI.itemCtxOpenPtr("gal:"+m.Path))
	gMenu.Popup(func(panel myui.Element) {
		panel.Width(232).Padding(ctxMenuPanelPad).Gap(1)
		a.styleAcrylicPopover(panel, ctxMenuPanelRadius)
		a.buildItemQuickMenu(c, gMenu, m.Path, true)
	})
}

func (a *AppUI) buildGalleryCullingFilterSegment(c *myui.Context, tr *i18n.Strings, picks, rated int) {
	st := a.State
	curKind := st.Playlist.FilterKind()
	track := myui.Row(c.Key("gtool-cull-filter-track")).
		Height(26).Padding(2).Gap(2).Shrink(0).AlignItems(myui.Center).
		Radius(RadiusControl).Background(ColorMatteTrackBg).Border(1, ColorControlBorder)
	track.Children(func() {
		opts := []struct {
			kind  app.FilterKind
			key   string
			label string
			count int
			dot   myui.Color
		}{
			{app.FilterPicked, "gtool-filter-picked", tr.FilterPicked, picks, colorCullPickDot},
			{app.FilterRated, "gtool-filter-rated", tr.FilterRated, rated, colorCullStarFg},
		}
		for _, o := range opts {
			o := o
			act := curKind == o.kind
			btn := myui.Row(c.Key(o.key)).
				Height(20).Padding(0, 8).Gap(4).AlignItems(myui.Center).Justify(myui.Center).
				Cursor(myui.CursorPointer).Radius(RadiusSubControl).Label(o.label)
			if act {
				btn.Background(ColorSegmentedThumbBg)
			} else if btn.Hovered() {
				btn.Background(ColorChromeHoverBg)
			}
			fg := ColorTextMuted
			weight := 500
			if act || btn.Hovered() {
				fg = ColorTextPrimary
			}
			if act {
				weight = 600
			}
			btn.Children(func() {
				myui.Box(c).Size(5.5, 5.5).Radius(3).Background(o.dot).Shrink(0)
				txt := o.label
				if o.count > 0 {
					txt = fmt.Sprintf("%s %d", o.label, o.count)
				}
				myui.Text(c, txt).FontSize(11).FontWeight(weight).TextColor(fg).NoWrap()
			})
			if btn.Clicked() {
				if act {
					a.setGalleryFilterKind(app.FilterAll)
				} else {
					a.setGalleryFilterKind(o.kind)
				}
			}
		}
	})
}

// buildGalleryToolbar renders the slim Light Table toolbar: filter capsule (narrow windows),
// culling filter capsules (Picked / Rated), one-click Picked -> Triage/Batch actions,
// compact · standard · large density segmented control, and selection summary / select-all
// (kept left-aligned so upper-right HUD toasts never occlude interactive controls).
func (a *AppUI) buildGalleryToolbar(c *myui.Context, tr *i18n.Strings, winW, padX float32, matches []app.FilterMatch) {
	st := a.State
	selCount := a.gallerySelectedCount()
	picks, _, rated := st.CullingCounts()
	bar := myui.Row(c.Key("gallery-toolbar")).
		FillWidth().Height(galleryToolbarHeight).Padding(6, padX, 4, padX).Gap(8).
		AlignItems(myui.Center).Shrink(0)
	bar.Children(func() {
		if winW < galleryFilterInTopBarMinW {
			a.buildGalleryFilterSegment(c, tr, "gtool")
		}
		a.buildGalleryCullingFilterSegment(c, tr, picks, rated)
		a.buildGalleryDensitySegment(c)
		if picks > 0 {
			if !st.Playlist.IsArchive() {
				if galleryToolbarBtn(c, "gallery-triage-picks", fmt.Sprintf("%s (%d)", tr.GalleryTriagePicksBtn, picks), "M").Clicked() {
					a.openTriageModalForPaths(st.PickedPaths())
				}
			}
			if galleryToolbarBtn(c, "gallery-select-picks", tr.GallerySelectPicksBtn, "").Clicked() {
				a.gallerySelectPaths(st.PickedPaths())
			}
		}
		if selCount > 0 {
			myui.Text(c.Key("gallery-sel-count"), fmt.Sprintf(tr.GallerySelectedFmt, selCount)).
				FontSize(11.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
		}
		if len(matches) > 0 && selCount < len(matches) {
			if galleryToolbarBtn(c, "gallery-select-all", tr.GallerySelectAll, cmdKeySymbol()+"A").Clicked() {
				a.gallerySelectAll(matches)
			}
		}
		if selCount > 0 {
			if galleryToolbarBtn(c, "gallery-clear-sel", tr.GalleryClearSelection, "").Clicked() {
				a.galleryClearSelection()
			}
		}
		myui.Spacer(c)
		if winW >= gallerySortTrackMinW && winW < gallerySortTopBarMinW {
			a.buildGallerySortControls(c, winW, tr, true)
		}
	})
}

func galleryToolbarBtn(c *myui.Context, key, label, tip string) myui.Element {
	btn := myui.Box(c.Key(key)).Height(24).Padding(0, 9).Center().Shrink(0).
		Cursor(myui.CursorPointer).Label(label)
	if tip != "" {
		btn.Tooltip(label + " (" + tip + ")")
	}
	hov := btn.Hovered()
	StyleSubtleBtn(btn, RadiusControl, false, hov)
	fg := ColorTextSecondary
	if hov {
		fg = ColorTextPrimary
	}
	btn.Children(func() {
		myui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(fg).NoWrap()
	})
	return btn
}

// buildGalleryDensitySegment renders three glyph buttons (dense grid / standard / large tiles).
func (a *AppUI) buildGalleryDensitySegment(c *myui.Context) {
	cur := a.w2b().density
	densityTip := "Ctrl + Wheel"
	if ActiveLook() == LookMacOS {
		densityTip = "⌘ + Scroll"
	}
	track := myui.Row(c.Key("gallery-density-track")).
		Height(26).Padding(2).Gap(2).Shrink(0).AlignItems(myui.Center).
		Radius(RadiusControl).Background(ColorMatteTrackBg).Border(1, ColorControlBorder).
		Tooltip(densityTip)
	track.Children(func() {
		for d := galleryDensityCompact; d <= galleryDensityLarge; d++ {
			d := d
			act := cur == d
			px := int(galleryDensityTileW[d])
			btn := myui.Box(c.Key("gallery-density-"+strconv.Itoa(int(d)))).
				Size(26, 20).Center().Radius(RadiusSubControl).Cursor(myui.CursorPointer).
				Label(strconv.Itoa(px) + " px")
			hov := btn.Hovered()
			if act {
				btn.Background(ColorSegmentedThumbBg)
			} else if hov {
				btn.Background(ColorChromeHoverBg)
			}
			col := ColorTextMuted
			if act || hov {
				col = ColorTextPrimary
			}
			n := 3 - int(d) // 3×3, 2×2, 1×1 glyph
			btn.Draw(func(p *myui.Painter, r myui.Rect) {
				const glyph = float32(11)
				gx := r.X + (r.W-glyph)*0.5
				gy := r.Y + (r.H-glyph)*0.5
				g := float32(1.5)
				cell := (glyph - g*float32(n-1)) / float32(n)
				for yy := 0; yy < n; yy++ {
					for xx := 0; xx < n; xx++ {
						p.Fill(myui.Rect{
							X: gx + float32(xx)*(cell+g),
							Y: gy + float32(yy)*(cell+g),
							W: cell, H: cell,
						}, col, min(cell*0.3, 1.5))
					}
				}
			})
			if btn.Clicked() {
				a.setGalleryDensity(d)
			}
		}
	})
}

// galleryHitCard returns the visible-relative index of the card under (x, y) in content coordinates, or -1.
func galleryHitCard(g galleryGeom, contentW, x, y float32) int {
	if g.cols <= 0 || g.count <= 0 {
		return -1
	}
	for i := 0; i < g.count; i++ {
		if galleryCardRect(g, contentW, i).contains(x, y) {
			return i
		}
	}
	return -1
}

type galleryRect struct{ x0, y0, x1, y1 float32 }

func (r galleryRect) contains(x, y float32) bool {
	return x >= r.x0 && x <= r.x1 && y >= r.y0 && y <= r.y1
}

func (r galleryRect) intersects(o galleryRect) bool {
	return r.x0 <= o.x1 && o.x0 <= r.x1 && r.y0 <= o.y1 && o.y0 <= r.y1
}

// galleryCardRect computes the content-space rectangle of visible card i.
func galleryCardRect(g galleryGeom, contentW float32, i int) galleryRect {
	rowW := max(contentW-2*g.padX, 1)
	cardW := (rowW - g.gap*float32(g.cols-1)) / float32(g.cols)
	row, col := i/g.cols, i%g.cols
	x := g.padX + float32(col)*(cardW+g.gap)
	y := g.topPad + float32(row)*g.rowStride
	return galleryRect{x, y, x + cardW, y + g.cardH}
}

// galleryMarqueeHits returns visible-relative indices of cards intersecting the rubber band.
func galleryMarqueeHits(g galleryGeom, contentW float32, band galleryRect) []int {
	var out []int
	for i := 0; i < g.count; i++ {
		if galleryCardRect(g, contentW, i).intersects(band) {
			out = append(out, i)
		}
	}
	return out
}

func (a *AppUI) applyGalleryMarquee(g galleryGeom, contentW float32, matches []app.FilterMatch) {
	s := a.w2b()
	mq := &s.marquee
	band := galleryRect{min(mq.x0, mq.x1), min(mq.y0, mq.y1), max(mq.x0, mq.x1), max(mq.y0, mq.y1)}
	clear(s.sel.keys)
	for k, v := range mq.base {
		s.sel.keys[k] = v
	}
	for _, i := range galleryMarqueeHits(g, contentW, band) {
		abs := g.startIdx + i
		if abs >= 0 && abs < len(matches) {
			a.gallerySetSelected(matches[abs].Path, true)
		}
	}
}

// galleryContentInput handles Ctrl+wheel / pinch density zoom and rubber-band marquee selection
// started on the empty space between Light Table tiles.
func (a *AppUI) galleryContentInput(ev myui.InputEvent, g galleryGeom, contentW float32, matches []app.FilterMatch) bool {
	s := a.w2b()
	switch ev.Kind {
	case myui.InputScroll:
		if ev.Mods&(myui.Ctrl|myui.Cmd|myui.Super) == 0 {
			return false
		}
		dy := ev.DY
		if dy == 0 {
			dy = ev.DX
		}
		if ev.Precise {
			s.zoomAccum += dy
			if math.Abs(float64(s.zoomAccum)) < 40 {
				return true
			}
			dy = s.zoomAccum
			s.zoomAccum = 0
		}
		switch {
		case dy < 0:
			a.stepGalleryDensity(+1)
		case dy > 0:
			a.stepGalleryDensity(-1)
		}
		return true
	case myui.InputZoom:
		switch {
		case ev.Scale > 1.04:
			a.stepGalleryDensity(+1)
		case ev.Scale > 0 && ev.Scale < 0.96:
			a.stepGalleryDensity(-1)
		}
		return true
	case myui.InputPointerDown:
		if ev.Button != 0 || g.count == 0 {
			return false
		}
		if galleryHitCard(g, contentW, ev.X, ev.Y) >= 0 {
			return false
		}
		additive := ev.Mods&(myui.Ctrl|myui.Cmd|myui.Super|myui.Shift) != 0
		var base map[string]string
		if additive {
			base = make(map[string]string, len(s.sel.keys))
			for k, v := range s.sel.keys {
				base[k] = v
			}
		} else {
			clear(s.sel.keys)
		}
		s.marquee = galleryMarquee{active: true, x0: ev.X, y0: ev.Y, x1: ev.X, y1: ev.Y, additive: additive, base: base}
		return true
	case myui.InputPointerMove:
		if !s.marquee.active {
			return false
		}
		if ev.Button < 0 {
			s.marquee.active = false
			s.marquee.base = nil
			return false
		}
		s.marquee.x1, s.marquee.y1 = ev.X, ev.Y
		a.applyGalleryMarquee(g, contentW, matches)
		return true
	case myui.InputPointerUp:
		if !s.marquee.active {
			return false
		}
		if !ev.Canceled {
			s.marquee.x1, s.marquee.y1 = ev.X, ev.Y
			a.applyGalleryMarquee(g, contentW, matches)
		}
		s.marquee.active = false
		s.marquee.base = nil
		return true
	}
	return false
}

// ---------------------------------------------------------------------------
// Floating batch action bar (>= 2 selected)
// ---------------------------------------------------------------------------

func (a *AppUI) buildGalleryBatchBar(c *myui.Context, tr *i18n.Strings, winW, bottom float32) {
	st := a.State
	paths := a.gallerySelectionPaths()
	if len(paths) < 2 {
		return
	}
	readOnly := st.Playlist.IsArchive()
	showLabels := winW >= 960
	wrap := myui.Row(c.Key("gallery-batch-wrap")).
		Absolute().Bottom(bottom).Left(0).Right(0).
		Justify(myui.Center).PassThrough()
	wrap.Children(func() {
		bar := myui.Row(c.Key("gallery-batch-bar")).
			Height(40).Padding(0, 6, 0, 12).Gap(4).AlignItems(myui.Center).
			Label(fmt.Sprintf(tr.GallerySelectedFmt, len(paths)))
		a.styleAcrylicDock(bar, RadiusContainer, false, false)
		bar.Children(func() {
			myui.Text(c, fmt.Sprintf(tr.GallerySelectedFmt, len(paths))).
				FontSize(11.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
			pillDivider(c, 4)
			if len(paths) == 2 {
				if galleryBatchBtn(c, "gbatch-compare", IconCompare, tr.GalleryBatchCompare, showLabels, false).Clicked() {
					a.compareGallerySelection(paths)
					return
				}
			} else if len(paths) >= 3 && len(paths) <= 4 {
				if galleryBatchBtn(c, "gbatch-compare-quad", iconQuadGrid, tr.GalleryBatchCompareQuad, showLabels, false).Clicked() {
					if a.compareGalleryQuad(paths) {
						c.Toast(tr.ToastCompareQuadEntered)
					}
					return
				}
			}
			if !readOnly {
				if galleryBatchBtn(c, "gbatch-triage", IconFolder, tr.TriageTitle, showLabels, false).Clicked() {
					a.openTriageModalForPaths(paths)
				}
			}
			if galleryBatchBtn(c, "gbatch-convert", IconSave, tr.GalleryBatchConvert, showLabels, false).Clicked() {
				a.openBatchConvert(paths)
			}
			if !readOnly {
				if galleryBatchBtn(c, "gbatch-rename", IconEditPen, tr.GalleryBatchRename, showLabels, false).Clicked() {
					a.openBatchRename(paths)
				}
				if galleryBatchBtn(c, "gbatch-trash", IconTrash, tr.GalleryBatchTrash, showLabels, true).Clicked() {
					a.openBatchTrash(paths)
				}
			}
			pillDivider(c, 4)
			clr := myui.Box(c.Key("gbatch-clear")).Size(28, 28).Center().Shrink(0).
				Cursor(myui.CursorPointer).Tooltip(tr.GalleryClearSelection).Label(tr.GalleryClearSelection)
			StyleMattePill(clr, RadiusControl, false, clr.Hovered())
			clr.Children(func() {
				myui.Icon(c, IconWinClose).Size(9.5, 9.5).TextColor(ColorTextSecondary)
			})
			if clr.Clicked() {
				a.galleryClearSelection()
			}
		})
	})
}

func galleryBatchBtn(c *myui.Context, key string, ico *myui.SVG, label string, showLabel, danger bool) myui.Element {
	btn := myui.Row(c.Key(key)).Height(28).Padding(0, 9).Gap(6).AlignItems(myui.Center).Shrink(0).
		Radius(RadiusControl).Cursor(myui.CursorPointer).Tooltip(label).Label(label).
		Transition(myui.ElementTransition{Duration: 90 * time.Millisecond, Colors: true})
	hov := btn.Hovered()
	fg := ColorTextPrimary
	if danger {
		fg = ColorDangerText
		if hov {
			btn.Background(ColorDangerSoft)
		}
	} else if hov {
		btn.Background(ColorPillHover)
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(13, 13).TextColor(fg)
		if showLabel {
			myui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(fg).NoWrap()
		}
	})
	return btn
}

// compareGallerySelection opens exactly two selected images in Dual Compare (A = first, B = second).
func (a *AppUI) compareGallerySelection(paths []string) bool {
	st := a.State
	if len(paths) != 2 {
		return false
	}
	idx := st.Playlist.IndexOf(paths[0])
	if idx < 0 {
		return false
	}
	a.galleryClearSelection()
	st.GalleryOpen = false
	st.JumpTo(idx)
	return st.EnterCompareWith(paths[1])
}

// compareGalleryQuad opens 3 or 4 selected images directly in 2×2 Quad Compare mode.
func (a *AppUI) compareGalleryQuad(paths []string) bool {
	st := a.State
	if len(paths) < 3 || len(paths) > 4 {
		return false
	}
	idx := st.Playlist.IndexOf(paths[0])
	if idx >= 0 {
		st.JumpTo(idx)
	}
	a.galleryClearSelection()
	st.GalleryOpen = false
	return st.EnterCompareQuad(paths)
}

// ---------------------------------------------------------------------------
// Per-item quick context menu (gallery tiles & filmstrip thumbnails)
// ---------------------------------------------------------------------------

// itemQuickTargets returns the multi-selection when path is part of a >= 2 selection, else just path.
func (a *AppUI) itemQuickTargets(path string) []string {
	if a.State.GalleryOpen && a.galleryIsSelected(path) && a.gallerySelectedCount() >= 2 {
		return a.gallerySelectionPaths()
	}
	return []string{path}
}

// buildItemQuickMenu fills a right-click menu for a single gallery / filmstrip item:
// Open · Compare with current · Copy file · Quick triage · Rename · Show in Explorer · Move to Recycle Bin.
func (a *AppUI) buildItemQuickMenu(c *myui.Context, menu myui.MenuParts, path string, inGallery bool) {
	st := a.State
	tr := a.tr()
	idx := st.Playlist.IndexOf(path)
	isCurrent := platform.EqualPath(path, st.Playlist.Current())
	virtual := st.Playlist.IsArchive() || archive.IsVirtualPath(path) || app.IsTempClipboardPath(path)

	if ctxMenuItem(c, menu.Item(), IconImageFrame, tr.OpenImageAction, "Enter", false, false).Clicked() {
		if inGallery {
			a.openGalleryItem(idx)
		} else if idx >= 0 {
			st.JumpTo(idx)
		}
	}
	if !isCurrent {
		if ctxMenuItem(c, menu.Item(), IconCompare, tr.MenuCompareWithCur, "", false, false).Clicked() {
			a.galleryClearSelection()
			st.GalleryOpen = false
			if st.EnterCompareWith(path) {
				c.Toast(tr.ToastCompareEntered)
			}
		}
	}
	a.buildCullingSubmenu(c, menu, a.itemQuickTargets(path))
	ctxMenuSep(c)
	if !virtual {
		if ctxMenuItem(c, menu.Item(), IconCopy, tr.MenuCopyFile, "", false, false).Clicked() {
			if ex := a.shellExtras(); ex != nil {
				targets := a.itemQuickTargets(path)
				if err := ex.CopyFilesToClipboard(targets); err != nil {
					a.toastError(c, tr.ToastCopyFailed+err.Error())
				} else {
					st.MarkClipboardNonSensitive()
					c.Toast(tr.ToastCopyFileClip)
				}
			} else {
				if idx >= 0 && !isCurrent {
					st.JumpTo(idx)
				}
				a.copyEditedToClipboard(c)
			}
		}
	}
	if !virtual {
		if ctxMenuItem(c, menu.Item(), IconFolder, tr.MenuQuickTriage, a.scLabel(app.ShortcutQuickTriage), false, false).Clicked() {
			a.openTriageModalForPaths(a.itemQuickTargets(path))
		}
		if ctxMenuItem(c, menu.Item(), IconEditPen, tr.MenuRenameFile, a.scLabel(app.ShortcutRenameFile), false, false).Clicked() {
			if targets := a.itemQuickTargets(path); len(targets) >= 2 {
				a.openBatchRename(targets)
			} else if idx >= 0 {
				if inGallery {
					a.openGalleryItem(idx)
				} else {
					st.JumpTo(idx)
				}
				a.openRenameModal()
			}
		}
	}
	revealLbl := tr.MenuShowInFolder
	revealTarget := path
	if virtual && archive.IsVirtualPath(path) {
		revealLbl = tr.MenuShowArchiveInFolder
		revealTarget = archive.ContainerPath(path)
	}
	if ctxMenuItem(c, menu.Item(), IconFolder, revealLbl, "", false, false).Clicked() {
		if st.Host != nil && revealTarget != "" {
			st.Host.ShowInFolder(revealTarget)
		}
	}
	if !virtual {
		ctxMenuSep(c)
		if ctxMenuItem(c, menu.Item(), IconTrash, tr.MenuMoveToTrash, a.scLabel(app.ShortcutTrashFile), false, true).Clicked() {
			if targets := a.itemQuickTargets(path); len(targets) >= 2 {
				a.openBatchTrash(targets)
			} else if idx >= 0 {
				st.JumpTo(idx)
				a.requestTrashCurrent(c)
			}
		}
	}
}

func galleryVisibleRowWindow(scrollY, viewH, topPad, rowStride float32, totalRows int) (startRow, endRow int) {
	if totalRows <= 0 {
		return 0, 0
	}
	if rowStride <= 1 {
		return 0, totalRows
	}
	y := max(scrollY, 0)
	vh := max(viewH, rowStride)
	firstVis := int(math.Floor(float64(max(y-topPad, 0)) / float64(rowStride)))
	lastVis := int(math.Floor(float64(max(y+vh-topPad, 0)) / float64(rowStride)))
	startRow = max(firstVis-1, 0)
	endRow = min(lastVis+2, totalRows) // +1 inclusive +1 row bottom overscan
	if startRow >= totalRows {
		startRow = totalRows - 1
	}
	if endRow <= startRow {
		endRow = min(startRow+1, totalRows)
	}
	return startRow, endRow
}

func formatIsAlwaysOpaque(ext string) bool {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg", ".jpe", ".jfif",
		".cr2", ".cr3", ".nef", ".arw", ".dng", ".raf", ".orf", ".rw2", ".pef":
		return true
	default:
		return false
	}
}

func imageNRGBAHasTransparency(img *image.NRGBA) bool {
	if img == nil {
		return false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return false
	}
	for y := 0; y < h; y++ {
		row := img.Pix[y*img.Stride : y*img.Stride+w*4]
		for x := 3; x < len(row); x += 4 {
			if row[x] < 255 {
				return true
			}
		}
	}
	return false
}

func (a *AppUI) thumbHasAlpha(path string, img *image.NRGBA) bool {
	if path == "" || formatIsAlwaysOpaque(filepath.Ext(path)) || img == nil {
		return false
	}
	key := platform.PathKey(path)
	if a.thumbAlphaCache == nil {
		a.thumbAlphaCache = make(map[string]thumbAlphaEntry)
	}
	if ent, ok := a.thumbAlphaCache[key]; ok && ent.img == img {
		return ent.hasAlpha
	}
	if len(a.thumbAlphaCache) >= 512 {
		clear(a.thumbAlphaCache)
	}
	hasAlpha := imageNRGBAHasTransparency(img)
	a.thumbAlphaCache[key] = thumbAlphaEntry{img: img, hasAlpha: hasAlpha}
	return hasAlpha
}
