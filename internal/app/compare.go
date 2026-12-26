package app

import (
	"math"

	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/platform"
)

// CompareLayout selects how Dual-Image Compare arranges Slots A and B.
type CompareLayout uint8

const (
	CompareSideBySide CompareLayout = iota
	CompareSplit
	CompareTopBottom
	CompareDiffHeatmap
)

// CompareSlot identifies one image slot inside Dual-Image Compare (A or B).
type CompareSlot uint8

const (
	CompareSlotA CompareSlot = iota
	CompareSlotB
)

// CompareSlotState holds the path and independent viewport of a single compare slot.
type CompareSlotState struct {
	Path     string
	Viewport Viewport
}

// CompareState tracks the read-only Dual-Image Compare view inside Inspect mode.
type CompareState struct {
	Active     bool
	Layout     CompareLayout
	PrevLayout CompareLayout // Last non-heatmap layout restored when toggling off CompareDiffHeatmap
	Focus      CompareSlot
	SyncLock   bool
	SplitPos   float64
	SlotA      CompareSlotState
	SlotB      CompareSlotState
}

func newCompareViewport(base Viewport) Viewport {
	vp := NewViewport()
	vp.DeviceScale = base.DeviceScale
	vp.Pixelated = base.Pixelated
	vp.NoUpscaleFit = base.NoUpscaleFit
	return vp
}

func (s *State) clearCompareState() {
	wasActive := s.Compare.Active
	s.Compare.Active = false
	s.Compare.SlotA.Path = ""
	s.Compare.SlotB.Path = ""
	if s.Cache != nil {
		s.Cache.SetPinnedPath("")
	}
	if wasActive {
		s.syncWatcher()
	}
}

// EnterCompare enters read-only Dual-Image Compare with Slot A = current image and Slot B = next distinct image.
func (s *State) EnterCompare() bool {
	if !s.HasImage() || s.Mode != ModeInspect {
		return false
	}
	cur := s.Playlist.Current()
	idx := s.Playlist.Index()
	n := s.Playlist.Len()
	pathB := ""
	if idx >= 0 && idx+1 < n {
		pathB = s.Playlist.At(idx + 1)
	} else if idx > 0 {
		pathB = s.Playlist.At(idx - 1)
	}
	if pathB != "" && platform.EqualPath(pathB, cur) {
		pathB = ""
	}
	s.SlideshowActive = false
	s.SlideshowPaused = false
	s.GalleryOpen = false
	s.Compare = CompareState{
		Active:     true,
		Layout:     CompareSideBySide,
		PrevLayout: CompareSideBySide,
		Focus:      CompareSlotA,
		SyncLock:   true,
		SplitPos:   0.5,
		SlotA:      CompareSlotState{Path: cur, Viewport: newCompareViewport(s.Viewport)},
		SlotB:      CompareSlotState{Path: pathB, Viewport: newCompareViewport(s.Viewport)},
	}
	s.syncPrefetch()
	s.syncWatcher()
	return true
}

// EnterCompareWith enters read-only Dual-Image Compare with Slot A = current image and Slot B = pathB (focused).
func (s *State) EnterCompareWith(pathB string) bool {
	if !s.HasImage() || s.Mode != ModeInspect || pathB == "" {
		return false
	}
	cur := s.Playlist.Current()
	s.SlideshowActive = false
	s.SlideshowPaused = false
	s.GalleryOpen = false
	s.Compare = CompareState{
		Active:     true,
		Layout:     CompareSideBySide,
		PrevLayout: CompareSideBySide,
		Focus:      CompareSlotB,
		SyncLock:   true,
		SplitPos:   0.5,
		SlotA:      CompareSlotState{Path: cur, Viewport: newCompareViewport(s.Viewport)},
		SlotB:      CompareSlotState{Path: pathB, Viewport: newCompareViewport(s.Viewport)},
	}
	s.syncPrefetch()
	s.syncWatcher()
	return true
}

// ExitCompare leaves Dual-Image Compare, optionally committing the focused slot's image back to the main viewer.
func (s *State) ExitCompare(commitFocused bool) {
	if !s.Compare.Active {
		return
	}
	target := s.CompareFocusedPath()
	s.clearCompareState()
	if commitFocused && target != "" {
		if idx := s.Playlist.IndexOf(target); idx >= 0 {
			if idx != s.Playlist.Index() {
				s.JumpTo(idx)
				return
			}
			s.syncPrefetch()
			return
		}
		if !s.OpenPathsFast([]string{target}) {
			_ = s.OpenPath(target)
		}
		return
	}
	s.syncPrefetch()
}

// ToggleCompare toggles Dual-Image Compare mode on or off.
func (s *State) ToggleCompare() bool {
	if s.Compare.Active {
		s.ExitCompare(true)
		return false
	}
	return s.EnterCompare()
}

// CompareActiveSlots returns the active slots for Dual-Image Compare (A and B).
func (s *State) CompareActiveSlots() []CompareSlot {
	return []CompareSlot{CompareSlotA, CompareSlotB}
}

// CompareSlotRef returns a mutable pointer to the requested slot state.
func (s *State) CompareSlotRef(slot CompareSlot) *CompareSlotState {
	if slot == CompareSlotB {
		return &s.Compare.SlotB
	}
	return &s.Compare.SlotA
}

// CompareFocusedSlot returns the currently focused slot state.
func (s *State) CompareFocusedSlot() *CompareSlotState {
	return s.CompareSlotRef(s.Compare.Focus)
}

// CompareOtherSlot returns the non-focused partner slot state (A<->B).
func (s *State) CompareOtherSlot() *CompareSlotState {
	if s.Compare.Focus == CompareSlotA {
		return &s.Compare.SlotB
	}
	return &s.Compare.SlotA
}

// CycleCompareFocus toggles focus between Slot A and Slot B.
func (s *State) CycleCompareFocus() CompareSlot {
	if !s.Compare.Active {
		return s.Compare.Focus
	}
	next := CompareSlotB
	if s.Compare.Focus == CompareSlotB {
		next = CompareSlotA
	}
	s.SetCompareFocus(next)
	return next
}

// RemoveCompareSlot clears the image assigned to slot and resets its viewport to Fit.
func (s *State) RemoveCompareSlot(slot CompareSlot) {
	s.SetCompareSlotPath(slot, "")
}

// CompareFocusedPath returns the path loaded in the focused slot.
func (s *State) CompareFocusedPath() string {
	return s.CompareFocusedSlot().Path
}

// CompareOtherPath returns the path loaded in the non-focused partner slot.
func (s *State) CompareOtherPath() string {
	return s.CompareOtherSlot().Path
}

// CompareAsset looks up the cache entry and decoded asset for the given compare slot.
func (s *State) CompareAsset(slot CompareSlot) (cache.EntryState, *decoder.Asset, error) {
	p := s.CompareSlotRef(slot).Path
	if p == "" || s.Cache == nil {
		return cache.StateEmpty, nil, nil
	}
	return s.Cache.Get(p)
}

// SetCompareLayout updates the active Compare layout while remembering the last non-heatmap layout.
func (s *State) SetCompareLayout(layout CompareLayout) {
	if !s.Compare.Active || layout > CompareDiffHeatmap {
		return
	}
	if s.Compare.Layout != CompareDiffHeatmap {
		s.Compare.PrevLayout = s.Compare.Layout
	}
	s.Compare.Layout = layout
	if layout != CompareDiffHeatmap {
		s.Compare.PrevLayout = layout
	}
	if s.Compare.Focus > CompareSlotB {
		s.Compare.Focus = CompareSlotA
		s.syncPrefetch()
		s.syncWatcher()
	}
}

// ToggleCompareDiffHeatmap toggles CompareDiffHeatmap on/off, restoring the previous non-heatmap layout.
func (s *State) ToggleCompareDiffHeatmap() CompareLayout {
	if !s.Compare.Active {
		return s.Compare.Layout
	}
	if s.Compare.Layout == CompareDiffHeatmap {
		prev := s.Compare.PrevLayout
		if prev == CompareDiffHeatmap || prev > CompareDiffHeatmap {
			prev = CompareSideBySide
		}
		s.SetCompareLayout(prev)
		return prev
	}
	s.Compare.PrevLayout = s.Compare.Layout
	s.SetCompareLayout(CompareDiffHeatmap)
	return CompareDiffHeatmap
}

// CycleCompareLayout cycles Compare layouts: SideBySide -> Split -> TopBottom -> DiffHeatmap -> SideBySide.
func (s *State) CycleCompareLayout() CompareLayout {
	if !s.Compare.Active {
		return s.Compare.Layout
	}
	next := CompareLayout((uint8(s.Compare.Layout) + 1) % 4)
	s.SetCompareLayout(next)
	return next
}

// SetCompareFocus switches active focus between Slot A and Slot B.
func (s *State) SetCompareFocus(slot CompareSlot) {
	if !s.Compare.Active || s.Compare.Focus == slot {
		return
	}
	s.Compare.Focus = slot
	s.syncPrefetch()
	s.syncWatcher()
}

// SetCompareSlotPath replaces the image in slot and resets its viewport to Fit.
func (s *State) SetCompareSlotPath(slot CompareSlot, path string) {
	if !s.Compare.Active {
		return
	}
	ref := s.CompareSlotRef(slot)
	ref.Path = path
	ref.Viewport = newCompareViewport(s.Viewport)
	s.syncPrefetch()
	s.syncWatcher()
}

// SetCompareBothPaths replaces both slots simultaneously and resets both viewports to Fit.
func (s *State) SetCompareBothPaths(pathA, pathB string) {
	if !s.Compare.Active {
		return
	}
	s.Compare.SlotA = CompareSlotState{Path: pathA, Viewport: newCompareViewport(s.Viewport)}
	s.Compare.SlotB = CompareSlotState{Path: pathB, Viewport: newCompareViewport(s.Viewport)}
	s.syncPrefetch()
	s.syncWatcher()
}

// SwapCompareSlots exchanges Slots A and B (both paths and viewports).
func (s *State) SwapCompareSlots() {
	if !s.Compare.Active {
		return
	}
	s.Compare.SlotA, s.Compare.SlotB = s.Compare.SlotB, s.Compare.SlotA
	s.syncPrefetch()
	s.syncWatcher()
}

// StepCompareFocused steps the focused slot along the playlist by delta (+1 or -1),
// skipping the partner slot when the playlist holds more than 2 images.
func (s *State) StepCompareFocused(delta int) bool {
	if !s.Compare.Active || delta == 0 {
		return false
	}
	n := s.Playlist.Len()
	if n == 0 {
		return false
	}
	curPath := s.CompareFocusedPath()
	otherPath := s.CompareOtherPath()
	startIdx := s.Playlist.IndexOf(curPath)
	if startIdx < 0 {
		startIdx = s.Playlist.Index()
	}
	if startIdx < 0 {
		startIdx = s.Playlist.IndexOf(otherPath)
	}
	if startIdx < 0 {
		startIdx = 0
	}

	step := 1
	if delta < 0 {
		step = -1
	}
	loop := s.Settings.LoopNavigation
	advance := func(idx int) (int, bool) {
		next := idx + step
		if loop {
			next = ((next % n) + n) % n
			return next, true
		}
		if next < 0 || next >= n {
			return idx, false
		}
		return next, true
	}

	nextIdx, ok := advance(startIdx)
	if !ok {
		return false
	}
	activeSlots := s.CompareActiveSlots()
	occupiedByOther := func(p string) bool {
		if p == "" {
			return false
		}
		for _, sl := range activeSlots {
			if sl == s.Compare.Focus {
				continue
			}
			if op := s.CompareSlotRef(sl).Path; op != "" && platform.EqualPath(op, p) {
				return true
			}
		}
		return false
	}
	if n > len(activeSlots) {
		for tries := 0; tries < len(activeSlots) && occupiedByOther(s.Playlist.At(nextIdx)); tries++ {
			altIdx, okAlt := advance(nextIdx)
			if !okAlt {
				return false
			}
			nextIdx = altIdx
		}
	}
	nextPath := s.Playlist.At(nextIdx)
	if nextPath == "" || platform.EqualPath(nextPath, curPath) {
		return false
	}
	s.navDir = step
	s.SetCompareSlotPath(s.Compare.Focus, nextPath)
	return true
}

// JumpCompareFocused loads the playlist entry at idx into the focused slot.
func (s *State) JumpCompareFocused(idx int) bool {
	if !s.Compare.Active {
		return false
	}
	p := s.Playlist.At(idx)
	if p == "" {
		return false
	}
	s.SetCompareSlotPath(s.Compare.Focus, p)
	return true
}

// SyncDeviceScale updates DeviceScale across the primary viewport and both compare slot viewports.
func (s *State) SyncDeviceScale(scale float32) bool {
	c0 := s.Viewport.SyncDeviceScale(scale)
	c1 := s.Compare.SlotA.Viewport.SyncDeviceScale(scale)
	c2 := s.Compare.SlotB.Viewport.SyncDeviceScale(scale)
	return c0 || c1 || c2
}

// SyncCompareViewport synchronizes dst to match src's normalized Fit-relative zoom and center offset
// so images of differing pixel resolutions (e.g. 4000x3000 vs 2000x1500) stay locked on the same region.
func SyncCompareViewport(
	src *Viewport, srcPaneW, srcPaneH, srcImgW, srcImgH float32,
	dst *Viewport, dstPaneW, dstPaneH, dstImgW, dstImgH float32,
	insets SafeInsets,
) {
	if src == nil || dst == nil ||
		!isFinitePos32(srcImgW) || !isFinitePos32(srcImgH) || !isFinitePos32(dstImgW) || !isFinitePos32(dstImgH) ||
		!isFinitePos32(srcPaneW) || !isFinitePos32(srcPaneH) || !isFinitePos32(dstPaneW) || !isFinitePos32(dstPaneH) {
		return
	}
	if src.FitMode {
		dst.Fit()
		return
	}
	srcFit := src.FitScale(srcPaneW, srcPaneH, srcImgW, srcImgH, insets)
	dstFit := dst.FitScale(dstPaneW, dstPaneH, dstImgW, dstImgH, insets)
	srcScale := src.EffectiveScale(srcPaneW, srcPaneH, srcImgW, srcImgH, insets)
	relZoom := srcScale / max(srcFit, 1e-6)
	srcEW, srcEH := src.EffectiveSize(srcImgW, srcImgH)
	srcDispW, srcDispH := srcEW*srcScale, srcEH*srcScale
	normOffX := src.OffsetX / max(srcDispW, 1)
	normOffY := src.OffsetY / max(srcDispH, 1)

	dstLo, dstHi := dst.scaleBounds(dstPaneW, dstPaneH, dstImgW, dstImgH, insets)
	dstScale := clamp32(dstFit*relZoom, dstLo, dstHi)
	dstEW, dstEH := dst.EffectiveSize(dstImgW, dstImgH)
	dstDispW, dstDispH := dstEW*dstScale, dstEH*dstScale

	dst.FitMode = false
	dst.FitWidthMode = false
	dst.FitHeightMode = false
	dst.FitWidthAlignPending = 0
	dst.Scale = dstScale
	dst.OffsetX = normOffX * dstDispW
	dst.OffsetY = normOffY * dstDispH
	dst.ClampPan(dstPaneW, dstPaneH, dstImgW, dstImgH, insets)
}

// TransferCompareLayout preserves FitMode or normalized Fit-relative zoom/pan when switching pane geometry.
func TransferCompareLayout(v *Viewport, oldW, oldH, newW, newH, imgW, imgH float32, oldInsets, newInsets SafeInsets) {
	if v == nil || !isFinitePos32(imgW) || !isFinitePos32(imgH) || !isFinitePos32(oldW) || !isFinitePos32(oldH) || !isFinitePos32(newW) || !isFinitePos32(newH) {
		return
	}
	if v.FitMode {
		v.Fit()
		return
	}
	oldFit := v.FitScale(oldW, oldH, imgW, imgH, oldInsets)
	newFit := v.FitScale(newW, newH, imgW, imgH, newInsets)
	oldScale := v.EffectiveScale(oldW, oldH, imgW, imgH, oldInsets)
	relZoom := oldScale / max(oldFit, 1e-6)
	ew, eh := v.EffectiveSize(imgW, imgH)
	oldDispW, oldDispH := ew*oldScale, eh*oldScale
	normOffX := v.OffsetX / max(oldDispW, 1)
	normOffY := v.OffsetY / max(oldDispH, 1)

	lo, hi := v.scaleBounds(newW, newH, imgW, imgH, newInsets)
	newScale := clamp32(newFit*relZoom, lo, hi)
	if math.Abs(float64(relZoom-1.0)) <= 0.015 {
		v.Fit()
		return
	}
	v.FitMode = false
	v.FitWidthMode = false
	v.FitHeightMode = false
	v.FitWidthAlignPending = 0
	v.Scale = newScale
	v.OffsetX = normOffX * ew * newScale
	v.OffsetY = normOffY * eh * newScale
	v.ClampPan(newW, newH, imgW, imgH, newInsets)
}
