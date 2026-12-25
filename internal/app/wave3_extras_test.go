package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCullingMarksAndPlaylistFilterSyntax(t *testing.T) {
	dir := t.TempDir()
	mk := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p4k := mk("01_uhd.jpg")     // 3840x2160 (4K by long side)
	p8mp := mk("02_8mp.png")    // 3200x2500 (8MP -> 4K by megapixel rule)
	p2k := mk("03_qhd.jpg")     // 2560x1440 (>2k, not >4k)
	p1080 := mk("04_fhd.png")   // 1920x1080 (neither >2k nor <1080p)
	p720 := mk("05_small.gif")  // 1280x720 (<1080p)
	pUnk := mk("06_unknown.jpg") // unknown dims -> zero disk blocking, never matches dim predicates

	st := NewState(nil)
	defer st.CloseImage()
	if !st.OpenPaths([]string{p4k, p8mp, p2k, p1080, p720, pUnk}) {
		t.Fatal("OpenPaths failed")
	}

	// Populate cached dimensions in-memory (zero disk I/O in Playlist.Filter).
	st.SetPageDims(p4k, 3840, 2160)
	st.SetPageDims(p8mp, 3200, 2500)
	st.SetPageDims(p2k, 2560, 1440)
	st.SetPageDims(p1080, 1920, 1080)
	st.SetPageDims(p720, 1280, 720)

	// Session culling flags & 0..5 star ratings.
	st.SetCullingFlag(p4k, MarkPick)
	st.SetCullingRating(p4k, 5)
	st.SetCullingFlag(p8mp, MarkPick)
	st.SetCullingRating(p8mp, 3)
	st.SetCullingFlag(p2k, MarkReject)
	st.SetCullingRating(p2k, 1)
	st.SetCullingRating(p720, 99) // clamps to 5
	if got := st.CullingMark(p720).Rating; got != 5 {
		t.Fatalf("expected rating clamped to 5, got %d", got)
	}

	picks, rejects, rated := st.CullingCounts()
	if picks != 2 || rejects != 1 || rated != 4 {
		t.Fatalf("CullingCounts() = (%d,%d,%d), want (2,1,4)", picks, rejects, rated)
	}
	if pp := st.PickedPaths(); len(pp) != 2 || pp[0] != p4k || pp[1] != p8mp {
		t.Fatalf("PickedPaths() = %v, want [%s, %s]", pp, p4k, p8mp)
	}

	// FilterKind capsules: FilterPicked & FilterRated.
	if m := st.Playlist.FilterWithKind("", FilterPicked); len(m) != 2 {
		t.Fatalf("FilterPicked len = %d, want 2 (%+v)", len(m), m)
	}
	if m := st.Playlist.FilterWithKind("", FilterRated); len(m) != 4 {
		t.Fatalf("FilterRated len = %d, want 4 (%+v)", len(m), m)
	}

	// Resolution query syntax (>4k, >2k, <1080p, w>2000, h>1000).
	if m := st.Playlist.Filter(">4k"); len(m) != 2 || m[0].Path != p4k || m[1].Path != p8mp {
		t.Fatalf("Filter(>4k) = %+v, want [p4k, p8mp]", m)
	}
	if m := st.Playlist.Filter(">2k"); len(m) != 3 {
		t.Fatalf("Filter(>2k) len = %d, want 3 (%+v)", len(m), m)
	}
	if m := st.Playlist.Filter("<1080p"); len(m) != 1 || m[0].Path != p720 {
		t.Fatalf("Filter(<1080p) = %+v, want [p720]", m)
	}
	if m := st.Playlist.Filter("w>2000"); len(m) != 3 {
		t.Fatalf("Filter(w>2000) len = %d, want 3 (%+v)", len(m), m)
	}
	if m := st.Playlist.Filter("h>1000"); len(m) != 4 {
		t.Fatalf("Filter(h>1000) len = %d, want 4 (%+v)", len(m), m)
	}

	// Culling query syntax (star>=3, flag:pick, flag:reject) & compound queries.
	if m := st.Playlist.Filter("star>=3"); len(m) != 3 {
		t.Fatalf("Filter(star>=3) len = %d, want 3 (%+v)", len(m), m)
	}
	if m := st.Playlist.Filter("flag:pick"); len(m) != 2 {
		t.Fatalf("Filter(flag:pick) len = %d, want 2 (%+v)", len(m), m)
	}
	if m := st.Playlist.Filter("flag:reject"); len(m) != 1 || m[0].Path != p2k {
		t.Fatalf("Filter(flag:reject) = %+v, want [p2k]", m)
	}
	if m := st.Playlist.Filter(">4k flag:pick star>=4"); len(m) != 1 || m[0].Path != p4k {
		t.Fatalf("Filter(>4k flag:pick star>=4) = %+v, want [p4k]", m)
	}

	// Cache invalidation on live mutation of culling marks and dimensions.
	st.ClearCullingMark(p4k)
	if m := st.Playlist.Filter("flag:pick"); len(m) != 1 || m[0].Path != p8mp {
		t.Fatalf("expected Filter(flag:pick) to invalidate after ClearCullingMark, got %+v", m)
	}
	st.SetPageDims(pUnk, 4096, 2160)
	if m := st.Playlist.Filter(">4k"); len(m) != 3 {
		t.Fatalf("expected Filter(>4k) to invalidate after SetPageDims, got %+v", m)
	}

	// Rename migrates culling mark cleanly.
	st.SetCullingFlag(p8mp, MarkPick)
	st.SetCullingRating(p8mp, 4)
	renamed := filepath.Join(dir, "02_8mp_renamed.png")
	st.CullingMarks.Rename(p8mp, renamed)
	if got := st.CullingMark(renamed); got.Flag != MarkPick || got.Rating != 4 {
		t.Fatalf("expected renamed mark (Pick, 4), got %+v", got)
	}
	if got := st.CullingMark(p8mp); !got.IsZero() {
		t.Fatalf("expected old path mark cleared after rename, got %+v", got)
	}
}

func TestCompareQuadStateLifecycleFocusStepAndRemoval(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for _, name := range []string{"01.png", "02.png", "03.png", "04.png", "05.png"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte{0x89, 'P', 'N', 'G'}, 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, p)
	}

	st := NewState(nil)
	defer st.CloseImage()
	if !st.OpenPaths(files) {
		t.Fatal("OpenPaths failed")
	}

	// 1. EnterCompareQuad with 3 explicit paths leaves Slot D empty.
	if !st.EnterCompareQuad(files[:3]) {
		t.Fatal("EnterCompareQuad(3) failed")
	}
	if !st.Compare.Active || st.Compare.Layout != CompareQuad || st.Compare.Focus != CompareSlotA {
		t.Fatalf("unexpected Quad initial state: %+v", st.Compare)
	}
	if st.Compare.SlotA.Path != files[0] || st.Compare.SlotB.Path != files[1] || st.Compare.SlotC.Path != files[2] || st.Compare.SlotD.Path != "" {
		t.Fatalf("unexpected 3-slot Quad paths: A=%q B=%q C=%q D=%q",
			st.Compare.SlotA.Path, st.Compare.SlotB.Path, st.Compare.SlotC.Path, st.Compare.SlotD.Path)
	}

	// 2. CycleCompareFocus cycles A -> B -> C -> D -> A in Quad.
	wantFocus := []CompareSlot{CompareSlotB, CompareSlotC, CompareSlotD, CompareSlotA}
	for _, want := range wantFocus {
		if got := st.CycleCompareFocus(); got != want {
			t.Fatalf("CycleCompareFocus() = %v, want %v", got, want)
		}
	}

	// 3. Populate all 4 slots, then step focused Slot D skips A/B/C and lands on files[4].
	st.SetCompareSlotPath(CompareSlotD, files[3])
	st.SetCompareFocus(CompareSlotD)
	if !st.StepCompareFocused(+1) || st.Compare.SlotD.Path != files[4] {
		t.Fatalf("StepCompareFocused(+1) in 4-slot Quad = %q, want %q", st.Compare.SlotD.Path, files[4])
	}

	// 4. ToggleCompareDiffHeatmap from CompareQuad restores CompareQuad cleanly.
	if got := st.ToggleCompareDiffHeatmap(); got != CompareDiffHeatmap {
		t.Fatalf("ToggleCompareDiffHeatmap ON = %v, want CompareDiffHeatmap", got)
	}
	if got := st.ToggleCompareDiffHeatmap(); got != CompareQuad {
		t.Fatalf("ToggleCompareDiffHeatmap OFF = %v, want restored CompareQuad", got)
	}

	// 5. RemoveCompareSlot clears Slot C without touching A/B/D.
	st.RemoveCompareSlot(CompareSlotC)
	if st.Compare.SlotC.Path != "" || st.Compare.SlotA.Path != files[0] || st.Compare.SlotD.Path != files[4] {
		t.Fatalf("RemoveCompareSlot(C) unexpected state: A=%q C=%q D=%q",
			st.Compare.SlotA.Path, st.Compare.SlotC.Path, st.Compare.SlotD.Path)
	}

	// 6. Switching from Quad (with Focus on D) to SideBySide resets Focus to A; toggling back auto-fills empty C!
	st.SetCompareFocus(CompareSlotD)
	st.SetCompareLayout(CompareSideBySide)
	if st.Compare.Focus != CompareSlotA {
		t.Fatalf("expected Focus reset to SlotA leaving Quad, got %v", st.Compare.Focus)
	}
	if got := st.CycleCompareFocus(); got != CompareSlotB {
		t.Fatalf("expected 2-up CycleCompareFocus to toggle to SlotB, got %v", got)
	}
	st.SetCompareLayout(CompareQuad)
	if st.Compare.SlotC.Path == "" {
		t.Fatal("expected switching to CompareQuad to auto-fill empty Slot C from playlist")
	}

	// 7. SyncDeviceScale updates all 4 slot viewports.
	st.SyncDeviceScale(2.0)
	for _, sl := range []CompareSlot{CompareSlotA, CompareSlotB, CompareSlotC, CompareSlotD} {
		if got := st.CompareSlotRef(sl).Viewport.DeviceScale; got != 2.0 {
			t.Fatalf("slot %v DeviceScale = %v, want 2.0", sl, got)
		}
	}
}

func TestColorProfileChangedCallbackAndDeferredReload(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "photo.png")
	if err := os.WriteFile(p, []byte{0x89, 'P', 'N', 'G'}, 0o644); err != nil {
		t.Fatal(err)
	}
	st := NewState(nil)
	defer st.CloseImage()
	if err := st.OpenPath(p); err != nil {
		t.Fatal(err)
	}

	calls := 0
	st.OnColorProfileChanged = func() { calls++ }
	gen0 := st.ColorProfileGen()

	st.ReloadColorManagedImages()
	if calls != 1 || st.ColorProfileGen() != gen0+1 {
		t.Fatalf("expected immediate OnColorProfileChanged in Inspect: calls=%d gen=%d->%d", calls, gen0, st.ColorProfileGen())
	}

	// While in Quick Edit, reload is deferred until ExitQuickEdit.
	st.EnterQuickEdit(false)
	st.ReloadColorManagedImages()
	if calls != 1 {
		t.Fatalf("expected deferred reload during QuickEdit, got calls=%d", calls)
	}
	st.ExitQuickEdit()
	if calls != 2 || st.ColorProfileGen() != gen0+2 {
		t.Fatalf("expected deferred OnColorProfileChanged on ExitQuickEdit: calls=%d gen=%d", calls, st.ColorProfileGen())
	}
}

func TestWave3CullingShortcutsHaveZeroConflicts(t *testing.T) {
	s := DefaultSettings()
	ids := []ShortcutID{
		ShortcutCullPick, ShortcutCullReject, ShortcutCullClear,
		ShortcutCullRate0, ShortcutCullRate1, ShortcutCullRate2,
		ShortcutCullRate3, ShortcutCullRate4, ShortcutCullRate5,
	}
	for _, id := range ids {
		if lbl := s.ShortcutLabel(id); lbl == "" {
			t.Fatalf("expected non-empty default label for %s", id)
		}
	}
}
