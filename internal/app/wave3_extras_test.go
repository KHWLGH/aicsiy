package app

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestPlaylistResolutionFilterSyntax(t *testing.T) {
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

	// Cache invalidation on live dimension updates.
	st.SetPageDims(pUnk, 4096, 2160)
	if m := st.Playlist.Filter(">4k"); len(m) != 3 {
		t.Fatalf("expected Filter(>4k) to invalidate after SetPageDims, got %+v", m)
	}
}

func TestCompareDualLayoutsAndCycle(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for _, name := range []string{"01.png", "02.png", "03.png"} {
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
	if !st.EnterCompare() {
		t.Fatal("EnterCompare failed")
	}
	if got := st.CycleCompareLayout(); got != CompareSplit {
		t.Fatalf("Cycle 1 = %v, want CompareSplit", got)
	}
	if got := st.CycleCompareLayout(); got != CompareTopBottom {
		t.Fatalf("Cycle 2 = %v, want CompareTopBottom", got)
	}
	if got := st.CycleCompareLayout(); got != CompareDiffHeatmap {
		t.Fatalf("Cycle 3 = %v, want CompareDiffHeatmap", got)
	}
	if got := st.CycleCompareLayout(); got != CompareSideBySide {
		t.Fatalf("Cycle 4 = %v, want CompareSideBySide", got)
	}
	if got := st.CycleCompareFocus(); got != CompareSlotB {
		t.Fatalf("CycleCompareFocus = %v, want CompareSlotB", got)
	}
	st.SyncDeviceScale(2.0)
	for _, sl := range []CompareSlot{CompareSlotA, CompareSlotB} {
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

func TestSetPageDimsConcurrentWithFilterAndClose(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "01.png")
	p2 := filepath.Join(dir, "02.png")
	for _, p := range []string{p1, p2} {
		if err := os.WriteFile(p, []byte{0x89, 'P', 'N', 'G'}, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	st := NewState(nil)
	defer st.CloseImage()
	if !st.OpenPaths([]string{p1, p2}) {
		t.Fatal("OpenPaths failed")
	}

	var wg sync.WaitGroup
	stop := make(chan struct{})
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				dim := 1000 + ((i + id) % 4000)
				st.SetPageDims(p1, dim, dim)
				st.SetPageDims(p2, dim, dim/2)
			}
		}(w)
	}

	for i := 0; i < 100; i++ {
		_ = st.Playlist.Filter(">4k")
		st.CloseImage()
		_ = st.OpenPaths([]string{p1, p2})
		_ = st.Playlist.Filter(">4k")
	}
	close(stop)
	wg.Wait()
}

