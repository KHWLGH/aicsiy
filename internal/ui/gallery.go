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

const (
	galleryPageSize    = 120
	galleryThumbSettle = 48 * time.Millisecond
)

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

// wave2bUIState holds every Wave 2B UI-only state (gallery multi-select, density, marquee,
// popover toggles, batch modal, slideshow/animation extras) outside the AppUI struct.
type wave2bUIState struct {
	sel               gallerySelection
	density           galleryDensity
	marquee           galleryMarquee
	zoomAccum         float32
	filterPopoverOpen bool
	sortPopoverOpen   bool
	batch             batchModalState
	play              playbackW2BState
	lastFilterK       app.FilterKind
	thumbScrollY      float32
	thumbResumeAt     time.Time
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
		st.batch.resetPreview()
		if st.play.cancelExport != nil {
			st.play.cancelExport()
		}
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
			a.exitCompareCleanup(true)
		}
		st.SettingsOpen = false
		st.PaletteOpen = false
		a.dismissTransientPopovers()
		a.wantGalleryEnterTrim.Store(true)
		source := st.Playlist.Dir()
		if st.Playlist.IsArchive() {
			source = st.Playlist.ArchivePath()
		}
		if !platform.EqualPath(a.gallerySource, source) || st.Playlist.IsExplicitList() && a.galleryList != st.Playlist {
			a.galleryQuery = ""
			a.galleryScroll = myui.ScrollState{}
			a.galleryScrollGen++
		}
		a.gallerySource, a.galleryList = source, st.Playlist
		a.gallerySelected = 0
		for i, match := range st.Playlist.Filter(a.galleryQuery) {
			if match.Index == st.Playlist.Index() {
				a.gallerySelected = i
				break
			}
		}
		a.galleryPage = a.gallerySelected / galleryPageSize
		a.galleryScrollNeed = true
		a.galleryCancelKey.valid = false
		a.galleryClearSelection()
		ws := a.w2b()
		ws.marquee = galleryMarquee{}
		ws.filterPopoverOpen = false
		ws.sortPopoverOpen = false
	} else {
		ws := a.w2b()
		ws.filterPopoverOpen = false
		ws.sortPopoverOpen = false
		a.onGalleryClosed()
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
	a.onGalleryClosed()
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

func (a *AppUI) reshuffleGallery(_ *myui.Context) {
	a.State.Reshuffle()
	a.galleryScrollNeed = true
}

func gallerySortLabel(tr *i18n.Strings, mode app.SortMode) string {
	for _, o := range gallerySortModes(tr) {
		if o.mode == mode {
			return o.label
		}
	}
	return tr.SortByName
}

// buildTopBarGalleryLeft renders the clean minimal search box and subtle match count on the left of the 40px top bar.
func (a *AppUI) buildTopBarGalleryLeft(c *myui.Context, winW float32, tr *i18n.Strings) {
	st := a.State
	prevQuery := a.galleryQuery
	searchMaxW := float32(210)
	if winW < 820 {
		searchMaxW = 130
	}
	searchBox := myui.Row(c.Key("gallery-search-box")).
		Grow(1).MinWidth(80).MaxWidth(searchMaxW).Height(26).Padding(0, 8).Gap(6).
		AlignItems(myui.Center).Radius(RadiusControl).
		Background(ColorControlFillBg).Border(1, ColorControlBorder)
	searchFocused := false
	searchBox.Children(func() {
		myui.Icon(c, IconSearch).Size(12, 12).TextColor(ColorTextMuted).Shrink(0)
		inp := myui.TextInputBase(c.Key("gallery-search-inp"), &a.galleryQuery).
			Grow(1).MinWidth(0).FontSize(11.5).Padding(0).
			Background(myui.Transparent).Border(0, myui.Transparent).
			FocusRingColor(myui.Transparent).TextColor(ColorTextPrimary).
			Placeholder(tr.GallerySearchHint).Label(tr.GallerySearchHint)
		searchFocused = inp.Focused()
		if inp.Submitted() {
			if matches := st.Playlist.Filter(a.galleryQuery); len(matches) > 0 {
				sel := max(min(a.gallerySelected, len(matches)-1), 0)
				a.openGalleryItem(matches[sel].Index)
			}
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
	if !st.GalleryOpen {
		return
	}
	pending, invalid := st.GalleryFilterStatus(a.galleryQuery)
	result := strconv.Itoa(len(st.Playlist.Filter(a.galleryQuery)))
	color := ColorTextMuted
	canSuggest := strings.HasPrefix(invalid, "type:") || strings.HasPrefix(invalid, "is:")
	if invalid != "" {
		result = fmt.Sprintf(tr.GalleryBadTypeFmt, invalid)
		color = ColorDangerText
		if canSuggest {
			result += " → type:static"
		}
	} else if pending > 0 {
		result += " · " + fmt.Sprintf(tr.GalleryUnknownFmt, pending)
	}
	status := myui.Text(c, result).FontSize(11).TextColor(color).MinWidth(0).SingleLine().Tooltip(result)
	if canSuggest && status.Cursor(myui.CursorPointer).Clicked() {
		tokens := strings.Fields(a.galleryQuery)
		for i, token := range tokens {
			if strings.EqualFold(token, invalid) {
				tokens[i] = "type:static"
			}
		}
		a.galleryQuery = strings.Join(tokens, " ")
	}
	if a.galleryQuery != prevQuery {
		a.galleryPage = 0
		a.gallerySelected = 0
		a.galleryScroll = myui.ScrollState{}
		a.galleryScrollGen++
	}
}

// buildTopBarGalleryRight renders exactly two compact dropdown buttons (Filter & Sort) on the right
// side of the single 40px Gallery top bar, keeping the grid clean and uncluttered across all widths.
func (a *AppUI) buildTopBarGalleryRight(c *myui.Context, winW float32, tr *i18n.Strings) {
	st := a.State
	ws := a.w2b()
	matches := st.Playlist.Filter(a.galleryQuery)
	curKind := st.Playlist.FilterKind()
	filtered := curKind != app.FilterAll

	// 1. Filter dropdown button (Type filter + Thumbnail size + Select all / Clear)
	filterLabel := tr.GalleryFilterBtn
	if filtered {
		switch curKind {
		case app.FilterRAW:
			filterLabel = tr.FilterRAW
		case app.FilterAnimated:
			filterLabel = tr.FilterAnimated
		case app.FilterStatic:
			filterLabel = tr.FilterStatic
		}
	}
	filterBtn := myui.Row(c.Key("gallery-filter-btn")).
		Height(26).Padding(0, 8).Gap(4).AlignItems(myui.Center).Shrink(0).
		Cursor(myui.CursorPointer).Label(filterLabel).Tooltip(tr.GalleryFilterBtn)
	StyleSubtleBtn(filterBtn, RadiusControl, ws.filterPopoverOpen || filtered, filterBtn.Hovered())
	filterFg := ColorTextSecondary
	if ws.filterPopoverOpen || filtered || filterBtn.Hovered() {
		filterFg = ColorTextPrimary
	}
	filterBtn.Children(func() {
		if filtered {
			myui.Box(c).Size(5, 5).Radius(2.5).Background(ColorAccentCyan).Shrink(0)
		}
		myui.Text(c, filterLabel).FontSize(11.5).FontWeight(500).TextColor(filterFg).NoWrap()
		myui.Icon(c, IconChevronDown).Size(10, 10).TextColor(ColorTextMuted).Shrink(0)
	})
	if filterBtn.Clicked() {
		want := !ws.filterPopoverOpen
		if want {
			ws.sortPopoverOpen = false
			a.dismissTransientPopovers()
		}
		ws.filterPopoverOpen = want
	}
	myui.PopoverBase(c, filterBtn, &ws.filterPopoverOpen, func(panel myui.Element) {
		panel.AttachTo(filterBtn, myui.AnchorBottom, myui.AnchorTop).Margin(8, 0, 0, 0)
		panel.Width(212).Padding(8).Gap(6).Label(tr.GalleryFilterBtn)
		a.styleAcrylicPopover(panel, RadiusModal)

		myui.Text(c, tr.GalleryTypeHeading).Padding(2, 6, 0, 6).FontSize(10.5).FontWeight(600).TextColor(ColorTextMuted).NoWrap()
		typeOpts := []struct {
			kind  app.FilterKind
			label string
		}{
			{app.FilterAll, tr.FilterAll},
			{app.FilterRAW, tr.FilterRAW},
			{app.FilterAnimated, tr.FilterAnimated},
			{app.FilterStatic, tr.FilterStatic},
		}
		myui.Column(c.Key("gpop-types")).FillWidth().Gap(1).Children(func() {
			for _, o := range typeOpts {
				o := o
				act := curKind == o.kind
				row := myui.Row(c.Key("gpop-type-"+strconv.Itoa(int(o.kind)))).
					FillWidth().Height(28).Padding(0, 8).Gap(8).AlignItems(myui.Center).
					Radius(RadiusControl).Cursor(myui.CursorPointer).Label(o.label)
				if act {
					row.Background(ColorActiveNeutralBg)
				} else if row.Hovered() {
					row.Background(ColorChromeHoverBg)
				}
				fg := ColorTextSecondary
				weight := 500
				if act || row.Hovered() {
					fg = ColorTextPrimary
				}
				if act {
					weight = 600
				}
				row.Children(func() {
					myui.Box(c).Size(12, 12).Center().Shrink(0).Children(func() {
						if act {
							myui.Icon(c, IconCheck).Size(11, 11).TextColor(ColorAccentBright)
						}
					})
					myui.Text(c, o.label).Grow(1).MinWidth(0).FontSize(12).FontWeight(weight).TextColor(fg).NoWrap()
				})
				if row.Clicked() {
					a.setGalleryFilterKind(o.kind)
				}
			}
		})

		myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
		myui.Text(c, tr.GalleryDensityHeading).Padding(0, 6).FontSize(10.5).FontWeight(600).TextColor(ColorTextMuted).NoWrap()
		densTrack := myui.Row(c.Key("gpop-density-track")).
			FillWidth().Height(28).Padding(2).Gap(2).AlignItems(myui.Center).
			Radius(RadiusControl).Background(ColorMatteTrackBg).Border(1, ColorControlBorder)
		densLabels := [...]string{tr.GalleryDensityCompact, tr.GalleryDensityStandard, tr.GalleryDensityLarge}
		densTrack.Children(func() {
			for d := galleryDensityCompact; d <= galleryDensityLarge; d++ {
				d := d
				act := ws.density == d
				btn := myui.Box(c.Key("gallery-density-"+strconv.Itoa(int(d)))).
					Grow(1).Basis(0).Height(22).Center().Radius(RadiusSubControl).
					Cursor(myui.CursorPointer).Label(densLabels[d])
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
					myui.Text(c, densLabels[d]).FontSize(11.5).FontWeight(weight).TextColor(fg).NoWrap()
				})
				if btn.Clicked() {
					a.setGalleryDensity(d)
				}
			}
		})

		if len(matches) > 0 {
			selCount := a.gallerySelectedCount()
			myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
			myui.Row(c.Key("gpop-sel-actions")).FillWidth().Gap(4).Children(func() {
				selAllBtn := myui.Row(c.Key("gallery-select-all")).
					Grow(1).Basis(0).Height(26).Padding(0, 8).Gap(4).Center().
					Radius(RadiusControl).Cursor(myui.CursorPointer).Label(tr.GallerySelectAll)
				StyleSubtleBtn(selAllBtn, RadiusControl, false, selAllBtn.Hovered())
				selAllBtn.Children(func() {
					myui.Text(c, tr.GallerySelectAll).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()
				})
				if selAllBtn.Clicked() {
					a.gallerySelectAll(matches)
					ws.filterPopoverOpen = false
				}
				if selCount > 0 {
					clrBtn := myui.Row(c.Key("gallery-clear-sel")).
						Grow(1).Basis(0).Height(26).Padding(0, 8).Gap(4).Center().
						Radius(RadiusControl).Cursor(myui.CursorPointer).Label(tr.GalleryClearSelection)
					StyleSubtleBtn(clrBtn, RadiusControl, false, clrBtn.Hovered())
					clrBtn.Children(func() {
						myui.Text(c, tr.GalleryClearSelection).FontSize(11.5).FontWeight(500).TextColor(ColorTextSecondary).NoWrap()
					})
					if clrBtn.Clicked() {
						a.galleryClearSelection()
						ws.filterPopoverOpen = false
					}
				}
			})
		}
	})

	// 2. Sort dropdown button (6 sort modes + Asc/Desc or Reshuffle)
	dirSym := "↑"
	if st.Settings.SortDesc {
		dirSym = "↓"
	}
	sortBtnText := tr.GallerySortBtn
	if winW >= 1080 {
		sortBtnText = gallerySortLabel(tr, st.Settings.SortMode)
	}
	if st.Settings.SortMode != app.SortByShuffle {
		sortBtnText += " " + dirSym
	}
	sortBtn := myui.Row(c.Key("gallery-sort-btn")).
		Height(26).Padding(0, 8).Gap(4).AlignItems(myui.Center).Shrink(0).
		Cursor(myui.CursorPointer).Label(sortBtnText).Tooltip(tr.GallerySortBtn)
	StyleSubtleBtn(sortBtn, RadiusControl, ws.sortPopoverOpen, sortBtn.Hovered())
	sortFg := ColorTextSecondary
	if ws.sortPopoverOpen || sortBtn.Hovered() {
		sortFg = ColorTextPrimary
	}
	sortBtn.Children(func() {
		myui.Text(c, sortBtnText).FontSize(11.5).FontWeight(500).TextColor(sortFg).NoWrap()
		myui.Icon(c, IconChevronDown).Size(10, 10).TextColor(ColorTextMuted).Shrink(0)
	})
	if sortBtn.Clicked() {
		want := !ws.sortPopoverOpen
		if want {
			ws.filterPopoverOpen = false
			a.dismissTransientPopovers()
		}
		ws.sortPopoverOpen = want
	}
	myui.PopoverBase(c, sortBtn, &ws.sortPopoverOpen, func(panel myui.Element) {
		panel.AttachTo(sortBtn, myui.AnchorBottom, myui.AnchorTop).Margin(8, 0, 0, 0)
		panel.Width(204).Padding(8).Gap(6).Label(tr.GallerySortBtn)
		a.styleAcrylicPopover(panel, RadiusModal)

		myui.Text(c, tr.GallerySortBtn).Padding(2, 6, 0, 6).FontSize(10.5).FontWeight(600).TextColor(ColorTextMuted).NoWrap()
		myui.Column(c.Key("gpop-sorts")).FillWidth().Gap(1).Children(func() {
			for _, sm := range gallerySortModes(tr) {
				sm := sm
				act := st.Settings.SortMode == sm.mode
				row := myui.Row(c.Key("gsort-"+strconv.Itoa(int(sm.mode)))).
					FillWidth().Height(28).Padding(0, 8).Gap(8).AlignItems(myui.Center).
					Radius(RadiusControl).Cursor(myui.CursorPointer).Label(sm.label)
				if act {
					row.Background(ColorActiveNeutralBg)
				} else if row.Hovered() {
					row.Background(ColorChromeHoverBg)
				}
				fg := ColorTextSecondary
				weight := 500
				if act || row.Hovered() {
					fg = ColorTextPrimary
				}
				if act {
					weight = 600
				}
				row.Children(func() {
					myui.Box(c).Size(12, 12).Center().Shrink(0).Children(func() {
						if act {
							myui.Icon(c, IconCheck).Size(11, 11).TextColor(ColorAccentBright)
						}
					})
					myui.Text(c, sm.label).Grow(1).MinWidth(0).FontSize(12).FontWeight(weight).TextColor(fg).NoWrap()
				})
				if row.Clicked() {
					if act {
						if sm.mode == app.SortByShuffle {
							a.reshuffleGallery(c)
						} else {
							st.SetSort(sm.mode, !st.Settings.SortDesc)
						}
					} else {
						st.SetSort(sm.mode, gallerySortDefaultDesc(sm.mode))
					}
					ws.sortPopoverOpen = false
				}
			}
		})

		myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
		if st.Settings.SortMode == app.SortByShuffle {
			reBtn := myui.Row(c.Key("gallery-reshuffle")).
				FillWidth().Height(28).Padding(0, 8).Gap(6).Center().
				Radius(RadiusControl).Cursor(myui.CursorPointer).Label(tr.ReshuffleBtn)
			StyleSubtleBtn(reBtn, RadiusControl, false, reBtn.Hovered())
			reBtn.Children(func() {
				myui.Icon(c, IconReset).Size(12, 12).TextColor(ColorTextPrimary)
				myui.Text(c, tr.ReshuffleBtn).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()
			})
			if reBtn.Clicked() {
				a.reshuffleGallery(c)
				ws.sortPopoverOpen = false
			}
		} else {
			myui.Text(c, tr.GalleryOrderHeading).Padding(0, 6).FontSize(10.5).FontWeight(600).TextColor(ColorTextMuted).NoWrap()
			ordTrack := myui.Row(c.Key("gpop-order-track")).
				FillWidth().Height(28).Padding(2).Gap(2).AlignItems(myui.Center).
				Radius(RadiusControl).Background(ColorMatteTrackBg).Border(1, ColorControlBorder)
			ordTrack.Children(func() {
				ascAct := !st.Settings.SortDesc
				ascBtn := myui.Box(c.Key("gallery-sort-asc")).Grow(1).Basis(0).Height(22).Center().
					Radius(RadiusSubControl).Cursor(myui.CursorPointer).Label(tr.SortAsc)
				if ascAct {
					ascBtn.Background(ColorSegmentedThumbBg)
				} else if ascBtn.Hovered() {
					ascBtn.Background(ColorChromeHoverBg)
				}
				ascBtn.Children(func() {
					fg := ColorTextMuted
					if ascAct || ascBtn.Hovered() {
						fg = ColorTextPrimary
					}
					myui.Text(c, tr.SortAsc+" ↑").FontSize(11.5).FontWeight(500).TextColor(fg).NoWrap()
				})
				if ascBtn.Clicked() {
					st.SetSort(st.Settings.SortMode, false)
				}

				descAct := st.Settings.SortDesc
				descBtn := myui.Box(c.Key("gallery-sort-desc")).Grow(1).Basis(0).Height(22).Center().
					Radius(RadiusSubControl).Cursor(myui.CursorPointer).Label(tr.SortDesc)
				if descAct {
					descBtn.Background(ColorSegmentedThumbBg)
				} else if descBtn.Hovered() {
					descBtn.Background(ColorChromeHoverBg)
				}
				descBtn.Children(func() {
					fg := ColorTextMuted
					if descAct || descBtn.Hovered() {
						fg = ColorTextPrimary
					}
					myui.Text(c, tr.SortDesc+" ↓").FontSize(11.5).FontWeight(500).TextColor(fg).NoWrap()
				})
				if descBtn.Clicked() {
					st.SetSort(st.Settings.SortMode, true)
				}
			})
		}
	})
}

// ---------------------------------------------------------------------------
// Light Table workspace
// ---------------------------------------------------------------------------

// buildGalleryOverlay renders a full-window first-class Light Table workspace (G) directly
// below the 44px unified top bar — zero floating modal box, zero peeking chrome.
func (a *AppUI) buildGalleryOverlay(c *myui.Context) {
	st := a.State
	if !st.GalleryOpen || !st.HasImage() || c.WindowHidden() {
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
		len(a.pendingOpenPaths) > 0 || st.SettingsOpen || st.PaletteOpen || a.batchModalOpen()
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
		viewH := max(winH-topBarHeight, 240)

		totalRows := (len(visible) + cols - 1) / cols
		if a.galleryScrollNeed && totalRows > 0 {
			selRel := a.gallerySelected - startIdx
			if selRel >= 0 && selRel < len(visible) {
				selRow := selRel / cols
				rowTop := topPad + float32(selRow)*rowStride
				rowBot := rowTop + cardH
				visTop := max(a.galleryScroll.Y, 0)
				visBot := visTop + max(viewH-bottomPad, cardH)
				if rowTop-topPad < visTop {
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
			scrollBox := myui.Scroll(c.Key(scrollKey)).FillWidth().Grow(1).Basis(0).MinHeight(0).Clip().TrackScroll(&a.galleryScroll)
			if lbH := scrollBox.LayoutBounds().H; lbH > 1 {
				viewH = lbH
			}

			startRow, endRow := galleryVisibleRowWindow(a.galleryScroll.Y, viewH, topPad, rowStride, totalRows)

			dpi := float32(max(st.Viewport.DeviceRatio(), 1))
			a.thumbStore.SetTargetSide(int(math.Round(float64(tileW * dpi))))
			thumbStart, thumbEnd, cacheOnly := a.galleryThumbRows(c, geom, viewH, visible, startRow, endRow)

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
						showThumb := rowIdx >= thumbStart && rowIdx < thumbEnd
						myui.Row(c.Key("grow-" + strconv.Itoa(startIdx+r))).FillWidth().Height(cardH).Gap(gap).Shrink(0).Children(func() {
							for i := r; i < rowEnd; i++ {
								// Uniform unpadded/borderless flex slots keep flex-basis strictly 0 across
								// populated tiles, variable selection borders, and trailing empty cells on
								// incomplete last rows so every column aligns identically down the grid.
								myui.Box(c.Key("gslot-" + strconv.Itoa(visible[i].Index))).
									Grow(1).Basis(0).MinWidth(0).FillHeight().
									Children(func() {
										a.buildGalleryCard(c, matches, visible[i], startIdx+i, curPath, cardH, thumbH, cardPad, cardGap, cardLabelH, showThumb, cacheOnly)
									})
							}
							for pad := rowEnd - r; pad < cols; pad++ {
								myui.Box(c).Grow(1).Basis(0).MinWidth(0).FillHeight()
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

// galleryThumbRows keeps layout overscan independent of decode requests. During
// a fast scroll keep work shared with the new viewport and paint cache hits.
func (a *AppUI) galleryThumbRows(c *myui.Context, g galleryGeom, viewH float32, page []app.FilterMatch, start, end int) (int, int, bool) {
	st, ws := a.State, a.w2b()
	ck := &a.galleryCancelKey
	curPath := st.Playlist.Current()
	samePage := ck.valid && ck.page == a.galleryPage && ck.query == a.galleryQuery &&
		ck.playlistGen == st.Playlist.Gen() && ck.cols == g.cols && ck.curPath == curPath &&
		ws.lastFilterK == st.Playlist.FilterKind()

	y := max(a.galleryScroll.Y, 0)
	now := c.Now()
	if !samePage || a.galleryScrollNeed {
		ws.thumbResumeAt = time.Time{}
	} else if math.Abs(float64(y-ws.thumbScrollY)) >= float64(g.rowStride)/4 {
		ws.thumbResumeAt = now.Add(galleryThumbSettle)
	}
	ws.thumbScrollY = y
	moving := now.Before(ws.thumbResumeAt)
	first, last := start, end
	for first < last && g.topPad+float32(first)*g.rowStride+g.cardH <= y {
		first++
	}
	for last > first && g.topPad+float32(last-1)*g.rowStride >= y+viewH {
		last--
	}
	if st.Settings.LowResourceMode || moving {
		start, end = first, last
	}

	lo, hi := min(start*g.cols, len(page)), min(end*g.cols, len(page))
	filterGen := st.Playlist.FilterGeneration()
	if !samePage || ck.startRow != start || ck.endRow != end || ck.firstVisible != first ||
		ck.endVisible != last || ck.filterGen != filterGen {
		keep := make(map[string]bool, hi-lo+1)
		visible := make(map[string]bool, hi-lo)
		if curPath != "" && hi > lo && !st.Settings.LowResourceMode {
			keep[platform.PathKey(curPath)] = true
		}
		for i := lo; i < hi; i++ {
			key := platform.PathKey(page[i].Path)
			keep[key] = true
			if i >= first*g.cols && i < last*g.cols {
				visible[key] = true
			}
		}
		a.thumbStore.SetViewport(keep, visible)
		ck.valid = true
		ck.startRow, ck.endRow = start, end
		ck.firstVisible, ck.endVisible, ck.filterGen = first, last, filterGen
		ck.page, ck.query = a.galleryPage, a.galleryQuery
		ck.playlistGen, ck.cols, ck.curPath = st.Playlist.Gen(), g.cols, curPath
		ws.lastFilterK = st.Playlist.FilterKind()
	}
	if st.Settings.LowResourceMode {
		// Root tracks the base cap. Only the visible grid can raise it temporarily.
		a.thumbStore.SetMaxItems(max(thumbCapGalleryLow, hi-lo))
	}
	if moving {
		c.After(ws.thumbResumeAt.Sub(now))
	}
	return start, end, moving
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
	showThumb, cacheOnly bool,
) {
	st := a.State
	isCurrent := platform.EqualPath(m.Path, curPath)
	isFocus := absPos == a.gallerySelected
	isMulti := a.galleryIsSelected(m.Path)

	card := myui.Column(c.Key("gtile-" + strconv.Itoa(m.Index))).
		FillWidth().Height(cardH).Gap(cardGap).
		Radius(RadiusContainer).Cursor(myui.CursorPointer).
		Label(m.Name)
	hov := card.Hovered()
	borderW := float32(1)
	switch {
	case isMulti:
		borderW = 2
		card.Background(ColorSurfaceCardHover).Border(borderW, ColorAccentCyan)
	case isCurrent:
		borderW = 1.5
		card.Background(ColorSurfaceCardItem).Border(borderW, ColorAccentCyan)
	case isFocus || hov:
		card.Background(ColorSurfaceCardHover).Border(borderW, ColorControlHoverBorder)
	default:
		card.Background(ColorSettingsCardBg).Border(borderW, ColorSettingsCardBorder)
	}
	// Keep border + padding constant across normal/current/multi-select states so
	// thumbnails and labels stay pixel-locked when selection or focus changes.
	innerPad := max(cardPad+(1-borderW), 0)
	card.Padding(innerPad)

	if isFocus && a.galleryScrollNeed {
		card.ScrollIntoView()
		a.galleryScrollNeed = false
	}

	var bmp *myui.Bitmap
	failed := false
	if showThumb && cacheOnly {
		bmp = a.thumbStore.PeekBitmap(m.Path)
	} else if showThumb {
		bmp = a.thumbStore.Bitmap(m.Path)
		failed = bmp == nil && a.thumbStore.Failed(m.Path)
	}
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
		if isMulti {
			myui.Box(c.Key("gsel-badge-"+strconv.Itoa(m.Index))).
				Absolute().Top(innerPad+5).Right(innerPad+5).Size(18, 18).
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
	label := fmt.Sprintf(tr.GallerySelectedFmt, len(paths))
	if hidden := len(paths) - len(a.visibleBatchPaths(paths)); hidden > 0 {
		label = fmt.Sprintf(tr.GalleryHiddenFmt, len(paths), hidden)
	}
	wrap := myui.Row(c.Key("gallery-batch-wrap")).
		Absolute().Bottom(bottom).Left(0).Right(0).
		Justify(myui.Center).PassThrough()
	wrap.Children(func() {
		bar := myui.Row(c.Key("gallery-batch-bar")).
			Height(40).Padding(0, 6, 0, 12).Gap(4).AlignItems(myui.Center).
			Label(label)
		a.styleAcrylicDock(bar, RadiusContainer, false, false)
		bar.Children(func() {
			myui.Text(c, label).
				FontSize(11.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
			pillDivider(c, 4)
			if len(paths) == 2 {
				if galleryBatchBtn(c, "gbatch-compare", IconCompare, tr.GalleryBatchCompare, showLabels, false).Clicked() {
					a.compareGallerySelection(paths)
					return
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
	a.onGalleryClosed()
	st.JumpTo(idx)
	return st.EnterCompareWith(paths[1])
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
// Open · Compare with current · Copy file · Rename · Show in Explorer · Move to Recycle Bin.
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
			a.onGalleryClosed()
			st.EnterCompareWith(path)
		}
	}
	ctxMenuSep(c)
	if !virtual {
		if ctxMenuItem(c, menu.Item(), IconCopy, tr.MenuCopyFile, "", false, false).Clicked() {
			if ex := a.shellExtras(); ex != nil {
				targets := a.itemQuickTargets(path)
				if err := ex.CopyFilesToClipboard(targets); err != nil {
					a.toastError(c, tr.ToastCopyFailed+err.Error())
				} else {
					st.MarkClipboardNonSensitive()
					a.notify(c, tr.ToastCopyFileClip)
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
