package app

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/platform"
)

func TestRefreshKeepsResolvedDatesAndExplicitOrder(t *testing.T) {
	dir := t.TempDir()
	first, second := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png")
	base := time.Unix(1_700_000_000, 0)
	for i, path := range []string{first, second} {
		writeTestPNG(t, path, 20, 20, color.RGBA{A: 255})
		stamp := base.Add(time.Duration(i) * time.Hour)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	pl := NewPlaylist()
	if _, err := pl.Open(first); err != nil {
		t.Fatal(err)
	}
	pl.SetSort(SortByDateTaken, false)
	pl.ApplyDateTaken(map[string]int64{first: 2, second: 1})
	for _, desc := range []bool{false, true} {
		pl.SetSort(SortByDateTaken, desc)
		for range 2 {
			pl.Refresh()
			if (pl.At(0) == first) != desc || pl.Current() != first || len(pl.PendingDateTakenPaths()) != 0 {
				t.Fatalf("lost date order on refresh: desc=%v files=%v current=%s", desc, pl.files, pl.Current())
			}
		}
	}
	pl.OpenList([]string{first, second})
	pl.SetSort(SortByModTime, false)
	pl.Jump(pl.IndexOf(first))
	writeTestPNG(t, filepath.Join(dir, "other.png"), 20, 20, color.RGBA{A: 255})
	later := base.Add(2 * time.Hour)
	if err := os.Chtimes(first, later, later); err != nil {
		t.Fatal(err)
	}
	pl.Refresh()
	if pl.Len() != 2 || pl.At(0) != second || pl.Current() != first {
		t.Fatalf("explicit refresh: files=%v current=%s", pl.files, pl.Current())
	}
}

// Regression for #6 and the cache reuse and replacement cases from PR #9.
func TestGalleryWebPAfterPrefetchReopenAndReplacement(t *testing.T) {
	dir := t.TempDir()
	still := filepath.Join(dir, "a.webp")
	movie := filepath.Join(dir, "b.webp")
	writeSample := func(path, sample string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "compat", sample))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeSample(still, "16_alpha_transparent.webp")
	writeSample(movie, "11_animated_vp8x.webp")

	updates := make(chan func(), 16)
	ready := make(chan string, 16)
	st := NewState(&asyncQueueHost{enqueue: func(fn func()) { updates <- fn }})
	defer st.CloseImage()
	st.Settings.ShowFilmstrip = false
	st.OnAssetReady = func(path string) { ready <- path }
	waitFor := func(paths ...string) {
		t.Helper()
		pending := make(map[string]bool, len(paths))
		for _, path := range paths {
			pending[path] = true
		}
		timeout := time.After(5 * time.Second)
		for len(pending) > 0 {
			select {
			case fn := <-updates:
				fn()
			case got := <-ready:
				delete(pending, got)
			case <-timeout:
				t.Fatalf("timed out decoding %v", pending)
			}
		}
	}
	check := func(wantAnimated int) {
		t.Helper()
		p := st.Playlist
		p.SetFilterKind(FilterAnimated)
		if matches := p.Filter(""); len(matches) != wantAnimated || (wantAnimated == 1 && matches[0].Path != movie) {
			t.Fatalf("animated filter returned %+v, want %d", matches, wantAnimated)
		}
		for query, want := range map[string]int{"type:animated": wantAnimated, "type:static": 2 - wantAnimated} {
			if got := len(p.FilterWithKind(query, FilterAll)); got != want {
				t.Fatalf("%s returned %d, want %d", query, got, want)
			}
		}
	}
	if err := st.OpenPath(still); err != nil {
		t.Fatal(err)
	}
	waitFor(still, movie)
	status, cached, err := st.Cache.Get(movie)
	if status != cache.StateReady || err != nil || cached == nil || cached.Format != decoder.FormatWebPAnimated {
		t.Fatalf("expected a prefetched animated WebP, got %v, %v", status, err)
	}
	check(1)
	done := false
	if !st.OpenAsyncPath(movie, func(ok bool) { done = ok }) {
		t.Fatal("reopen did not start")
	}
	timeout := time.After(5 * time.Second)
	for !done {
		select {
		case fn := <-updates:
			fn()
		case <-timeout:
			t.Fatal("reopen did not complete")
		}
	}
	if _, reopened, _ := st.Cache.Get(movie); reopened != cached {
		t.Fatal("expected to reuse the prefetched image")
	}
	check(1)
	writeSample(movie, "16_alpha_transparent.webp")
	st.ReloadCurrentFile()
	waitFor(movie)
	check(0)

	// A refresh must also invalidate a replaced neighbor when the order is unchanged.
	if !st.JumpTo(st.Playlist.IndexOf(still)) {
		t.Fatal("could not select the still image")
	}
	writeSample(movie, "11_animated_vp8x.webp")
	stamp := time.Unix(1_700_000_000, 0)
	if err := os.Chtimes(movie, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	st.RefreshFolder()
	waitFor(movie)
	check(1)
}

func TestNaturalLess(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"img2.png", "img10.png", true},
		{"img10.png", "img2.png", false},
		{"IMG_01.jpg", "img_2.jpg", true},
		{"photo_001.png", "photo_1.png", true},
		{"photo_1.png", "photo_001.png", false},
		{"a.png", "b.png", true},
		{"shot-9.webp", "shot-10.webp", true},
	}
	for _, tc := range cases {
		if got := NaturalLess(tc.a, tc.b); got != tc.want {
			t.Errorf("NaturalLess(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func BenchmarkGalleryFilter(b *testing.B) {
	p := NewPlaylist()
	for i := range 10000 {
		p.files = append(p.files, fmt.Sprintf("photos/IMG_%05d_旅行.JPG", i))
	}
	for _, query := range []string{"", "im78旅"} {
		b.Run(fmt.Sprintf("query=%s", query), func(b *testing.B) {
			for b.Loop() {
				p.filterCache = nil // time the first frame after the query changes
				p.Filter(query)
			}
		})
	}
}

func TestPlaylistDistinctCaseOnDisk(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "A.png"), filepath.Join(dir, "a.png")
	if err := os.WriteFile(a, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(b); err == nil {
		t.Skip("filesystem aliases these names")
	}
	if err := os.WriteFile(b, nil, 0600); err != nil {
		t.Fatal(err)
	}
	p := NewPlaylist()
	if p.OpenList([]string{a, b}) == "" || p.Len() != 2 {
		t.Fatal("case-distinct files merged")
	}
	if _, err := p.Open(a); err != nil || p.Current() != a {
		t.Fatalf("opening %q selected %q: %v", a, p.Current(), err)
	}
	p.RemovePath(b)
	if p.Current() != a || p.Len() != 1 {
		t.Fatal("removed the wrong directory entry")
	}
}

func TestPlaylistOpenAndNavigation(t *testing.T) {
	dir := t.TempDir()
	names := []string{"shot10.png", "shot2.jpg", "shot1.webp", "notes.txt", "raw01.cr3"}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	pl := NewPlaylist()
	cur, err := pl.Open(filepath.Join(dir, "shot2.jpg"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	if pl.Len() != 4 {
		t.Fatalf("Len() = %d, want 4 (ignoring notes.txt)", pl.Len())
	}
	if filepath.Base(cur) != "shot2.jpg" {
		t.Fatalf("Current = %s, want shot2.jpg", filepath.Base(cur))
	}

	// Natural order: raw01.cr3, shot1.webp, shot2.jpg, shot10.png -> index 2
	if pl.Index() != 2 {
		t.Fatalf("Index = %d, want 2", pl.Index())
	}

	next, ok := pl.Next()
	if !ok || filepath.Base(next) != "shot10.png" {
		t.Fatalf("Next = %s (%v), want shot10.png", filepath.Base(next), ok)
	}
	// Wrap around to start
	next, ok = pl.Next()
	if !ok || filepath.Base(next) != "raw01.cr3" {
		t.Fatalf("Wrapped Next = %s (%v), want raw01.cr3", filepath.Base(next), ok)
	}
	prev, ok := pl.Prev()
	if !ok || filepath.Base(prev) != "shot10.png" {
		t.Fatalf("Wrapped Prev = %s (%v), want shot10.png", filepath.Base(prev), ok)
	}

	// WindowIndices ordering around index 3 (shot10.png): 3, 0, 2, 1
	win := pl.WindowIndices(2)
	want := []int{3, 0, 2, 1}
	if len(win) != len(want) {
		t.Fatalf("WindowIndices len = %d, want %d (%v)", len(win), len(want), win)
	}
	for i := range want {
		if win[i] != want[i] {
			t.Errorf("WindowIndices[%d] = %d, want %d (got %v)", i, win[i], want[i], win)
		}
	}

	// Fuzzy filter
	matches := pl.Filter("s10")
	if len(matches) != 1 || matches[0].Name != "shot10.png" {
		t.Fatalf("Filter(s10) = %+v, want shot10.png", matches)
	}
}

func TestPlaylistEmptyDirPreservesExistingAndSingleItemOpenList(t *testing.T) {
	dirA := t.TempDir()
	a1 := filepath.Join(dirA, "a.png")
	a2 := filepath.Join(dirA, "b.png")
	emptyDir := t.TempDir()
	for _, p := range []string{a1, a2} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(emptyDir, "readme.txt"), []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}

	pl := NewPlaylist()
	if _, err := pl.Open(a2); err != nil {
		t.Fatal(err)
	}
	cur, err := pl.Open(emptyDir)
	if err != nil {
		t.Fatalf("Open empty dir failed: %v", err)
	}
	if cur != "" {
		t.Fatalf("expected empty cur from empty dir, got %q", cur)
	}
	if pl.Dir() != dirA || pl.Len() != 2 || filepath.Base(pl.Current()) != "b.png" {
		t.Fatalf("Open empty dir mutated existing playlist: dir=%q len=%d cur=%q", pl.Dir(), pl.Len(), pl.Current())
	}

	pl.OpenList([]string{a1})
	if pl.Len() != 1 || pl.Current() != a1 {
		t.Fatalf("OpenList single item expanded siblings: len=%d cur=%q", pl.Len(), pl.Current())
	}
}

func TestPlaylistWindowIndicesDir(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for i := 1; i <= 10; i++ {
		p := filepath.Join(dir, fmt.Sprintf("img_%02d.png", i))
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	pl := NewPlaylist()
	if _, err := pl.Open(paths[4]); err != nil { // index 4
		t.Fatal(err)
	}
	gotFwd := pl.WindowIndicesDir(4, 2, +1)
	wantFwd := []int{4, 5, 6, 3, 7, 8, 2}
	if !reflect.DeepEqual(gotFwd, wantFwd) {
		t.Fatalf("WindowIndicesDir(+1) = %v, want %v", gotFwd, wantFwd)
	}
	gotRev := pl.WindowIndicesDir(4, 2, -1)
	wantRev := []int{4, 3, 2, 5, 1, 0, 6}
	if !reflect.DeepEqual(gotRev, wantRev) {
		t.Fatalf("WindowIndicesDir(-1) = %v, want %v", gotRev, wantRev)
	}

	// Non-loop WindowIndicesDirLoop must NOT wrap modulo n at start/end boundaries.
	if _, ok := pl.Jump(0); !ok {
		t.Fatal("failed to jump to index 0")
	}
	gotStartNoLoop := pl.WindowIndicesDirLoop(2, 1, +1, false)
	wantStartNoLoop := []int{0, 1, 2}
	if !reflect.DeepEqual(gotStartNoLoop, wantStartNoLoop) {
		t.Fatalf("WindowIndicesDirLoop(start, loop=false) = %v, want %v", gotStartNoLoop, wantStartNoLoop)
	}
	gotStartLoop := pl.WindowIndicesDirLoop(2, 1, +1, true)
	wantStartLoop := []int{0, 1, 2, 9}
	if !reflect.DeepEqual(gotStartLoop, wantStartLoop) {
		t.Fatalf("WindowIndicesDirLoop(start, loop=true) = %v, want %v", gotStartLoop, wantStartLoop)
	}

	if _, ok := pl.Jump(9); !ok {
		t.Fatal("failed to jump to index 9")
	}
	gotEndNoLoop := pl.WindowIndicesDirLoop(2, 1, +1, false)
	wantEndNoLoop := []int{9, 8}
	if !reflect.DeepEqual(gotEndNoLoop, wantEndNoLoop) {
		t.Fatalf("WindowIndicesDirLoop(end, loop=false) = %v, want %v", gotEndNoLoop, wantEndNoLoop)
	}
}

type stubUpdateHost struct {
	WindowHost
	updates atomic.Int32
}

func (h *stubUpdateHost) Update(fn func()) {
	h.updates.Add(1)
	if fn != nil {
		fn()
	}
}
func (h *stubUpdateHost) SetTitle(string) {}

func TestStatePrefetchWindowSizeAndOffscreenNotifySuppression(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for i := 1; i <= 10; i++ {
		p := filepath.Join(dir, fmt.Sprintf("pic_%02d.png", i))
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}

	host := &stubUpdateHost{}
	st := NewState(host)
	defer st.Cache.Clear()
	st.Settings.ShowFilmstrip = false
	st.Settings.LoopNavigation = false
	st.syncNotifyMirrors()

	// Replace decode func to inspect exact prefetch window & notification suppression.
	var readyCount atomic.Int32
	st.Cache = cache.NewRingCache(2, 2, func(_ context.Context, path string) (*decoder.Asset, error) {
		return &decoder.Asset{Path: path, Width: 32, Height: 32}, nil
	}, func(path string) {
		readyCount.Add(1)
		if st.Host != nil && st.shouldNotifyAssetReady(path) {
			st.Host.Update(func() {})
		}
	})

	if err := st.OpenPath(paths[0]); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && readyCount.Load() < 3 {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(40 * time.Millisecond)
	// Index 0 with ahead=2, behind=1, loop=false => ONLY [0, 1, 2] (3 slots, NOT 7 and NOT wrapping to 9!).
	if got := st.Cache.Len(); got != 3 {
		t.Fatalf("Cache.Len() at index 0 with loop=false = %d, want 3", got)
	}
	if stLast, _, _ := st.Cache.Get(paths[9]); stLast != cache.StateEmpty {
		t.Fatalf("expected tail image not prefetched when LoopNavigation=false, got state=%v", stLast)
	}
	// With ShowFilmstrip=false, ONLY the active image (paths[0]) should trigger Host.Update, not neighbors 1 & 2!
	if got := host.updates.Load(); got != 1 {
		t.Fatalf("Host.Update calls with ShowFilmstrip=false = %d, want 1 (offscreen neighbor redraws must be suppressed)", got)
	}

	// Enabling ShowFilmstrip allows neighbor ready events to notify the UI.
	st.Settings.ShowFilmstrip = true
	st.syncNotifyMirrors()
	if !st.shouldNotifyAssetReady(paths[1]) {
		t.Fatal("expected shouldNotifyAssetReady(neighbor)=true when ShowFilmstrip=true")
	}
}

func TestResourceModeNavigationAndPrefetch(t *testing.T) {
	dir := t.TempDir()
	paths := make([]string, 6)
	for i := range paths {
		paths[i] = filepath.Join(dir, fmt.Sprintf("%d.png", i))
		writeTestPNG(t, paths[i], 16, 32, color.RGBA{A: 255})
	}
	st := NewState(nil)
	defer st.Cache.Clear()
	st.Settings.DefaultActual = true
	st.Settings.LoopNavigation = true
	st.Settings.ShowFilmstrip = false
	st.SyncFitProxyHint(1440, 900, 2)
	waitPage := func(p string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for {
			status, asset, err := st.Cache.Get(p)
			if status == cache.StateReady && asset != nil {
				return
			}
			if status != cache.StateLoading || time.Now().After(deadline) {
				t.Fatalf("missing visible page: %s state=%v err=%v", p, status, err)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	if !st.OpenPaths(paths) {
		t.Fatal("failed to open playlist")
	}
	waitPage(paths[0])
	if !st.NextImage() || !st.Cache.FullPrimaryMode() || !st.Cache.FullNeighborMode() {
		t.Fatal("normal mode should open and single-step at actual size")
	}
	now := time.Now()
	st.recordNavigation(now)
	st.recordNavigation(now.Add(25 * time.Millisecond))
	st.syncPrefetch()
	if st.Cache.FullPrimaryMode() || st.Cache.FullNeighborMode() || st.Cache.Len() != 3 || st.FitProxyMaxSide() != 1280 {
		t.Fatalf("fast navigation: full=%v neighbors=%v entries=%d side=%d", st.Cache.FullPrimaryMode(), st.Cache.FullNeighborMode(), st.Cache.Len(), st.FitProxyMaxSide())
	}
	st.Viewport.Fit()
	st.syncDecodePolicy()
	if st.FitProxyMaxSide() != 2880 || st.Cache.FullPrimaryMode() {
		t.Fatal("Fit should keep its full viewport hint even during a burst")
	}
	st.Viewport.FitMode = false
	st.Viewport.Scale = st.Viewport.ActualScale()
	past := now.Add(-time.Second)
	st.navigationUntil.Store(&past)
	st.syncDecodePolicy()
	if !st.Cache.FullPrimaryMode() || st.NavigationSettleRemaining() != 0 {
		t.Fatal("actual-size display should recover after settling")
	}

	st.Settings.LockZoom = true
	st.Viewport.Scale = 2
	st.Settings.LowResourceMode = true
	st.ApplySettings()
	if st.Cache.FullNeighborMode() || st.FitProxyMaxSide() != 1920 {
		t.Fatal("low resource mode should constrain prefetch and preview size immediately")
	}
	if !st.PrevImage() || st.Cache.FullPrimaryMode() || st.Viewport.Scale != 2 {
		t.Fatal("low resource stepping must defer full pixels and retain locked zoom")
	}
	if state, _, _ := st.Cache.Get(paths[5]); st.Cache.Len() != 2 || state == cache.StateEmpty {
		t.Fatalf("expected a single backward neighbor across the loop boundary, got %v entries, last=%v", st.Cache.Len(), state)
	}
	st.Settings.LowResourceMode = false
	st.ApplySettings()
	if st.NavigationSettleRemaining() != 0 || !st.Cache.FullNeighborMode() || st.FitProxyMaxSide() != 2880 || st.Cache.Len() != 4 {
		t.Fatal("turning low resource mode off should restore normal prefetch immediately")
	}

	st.Settings.LowResourceMode = true
	st.ApplySettings()
	st.Cache.SetMaxBytes(1)
	st.SetReadingLayout(ReadingDualRTL)
	if !st.shouldNotifyAssetReady(paths[1]) || st.shouldNotifyAssetReady(paths[2]) {
		t.Fatal("the visible second page must be able to wake the viewer")
	}
	waitPage(paths[0])
	waitPage(paths[1])
}

func TestOpenPathsFastAsyncHydration(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for i := 1; i <= 10; i++ {
		p := filepath.Join(dir, fmt.Sprintf("photo_%02d.png", i))
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}

	st := NewState(nil)
	if !st.OpenPathsFast([]string{paths[4]}) {
		t.Fatalf("OpenPathsFast returned false")
	}
	if st.Playlist.Current() != paths[4] {
		t.Fatalf("immediate Current() = %q, want %q", st.Playlist.Current(), paths[4])
	}

	// Wait for background sibling directory hydration to complete and apply on UI thread.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st.ApplyPendingHydration()
		if st.Playlist.Len() == 10 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if st.Playlist.Len() != 10 {
		t.Fatalf("hydrated Len() = %d, want 10", st.Playlist.Len())
	}
	if st.Playlist.Current() != paths[4] || st.Playlist.Index() != 4 {
		t.Fatalf("hydrated Current()=%q Index()=%d, want %q (4)", st.Playlist.Current(), st.Playlist.Index(), paths[4])
	}
	if !st.NextImage() || st.Playlist.Current() != paths[5] {
		t.Fatalf("NextImage() after hydration -> %q, want %q", st.Playlist.Current(), paths[5])
	}
}

func TestPlaylistLogicalSortOpenListExpandAndFilterCache(t *testing.T) {
	if runtime.GOOS == "windows" {
		// NaturalLess must match Windows Explorer's StrCmpLogicalW under the active OS locale
		// (Pinyin order on zh-CN locales, locale-native collation on en-US runners).
		for _, pair := range [][2]string{
			{"img2.png", "img10.png"},
			{"安徽.png", "北京.png"},
			{"北京.png", "上海.png"},
		} {
			cmp, ok := platform.CompareLogicalNames(pair[0], pair[1])
			if !ok {
				t.Fatalf("CompareLogicalNames unavailable on Windows")
			}
			if got, want := NaturalLess(pair[0], pair[1]), cmp < 0; got != want {
				t.Fatalf("NaturalLess(%q, %q) = %v, want %v (StrCmpLogicalW=%d)", pair[0], pair[1], got, want, cmp)
			}
		}
		if !NaturalLess("img2.png", "img10.png") {
			t.Fatalf("expected natural numeric sort order img2.png < img10.png")
		}
	}

	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	p1 := filepath.Join(root, "a.png")
	p2 := filepath.Join(sub, "b.jpg")
	pTxt := filepath.Join(root, "notes.txt")
	for _, f := range []string{p1, p2, pTxt} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	pl := NewPlaylist()
	pl.SetSort(SortByName, true) // Descending
	first := pl.OpenList([]string{p1, pTxt, sub, p1})
	if pl.Len() != 2 {
		t.Fatalf("OpenList should expand folders, dedup, and filter non-images: got len=%d files=%v", pl.Len(), pl.Files())
	}
	if filepath.Base(first) != "b.jpg" {
		t.Fatalf("OpenList should honor SortDesc (b.jpg before a.png), got %q", first)
	}

	m1 := pl.Filter("b")
	m2 := pl.Filter("b")
	if len(m1) != 1 || len(m2) != 1 || m1[0].Path != p2 {
		t.Fatalf("cached Filter mismatch: %+v / %+v", m1, m2)
	}
	// RemovePath must invalidate filter cache and update index cleanly.
	cur, hasMore, activeRemoved := pl.RemovePath(p2)
	if !hasMore || !activeRemoved || cur != p1 || len(pl.Filter("b")) != 0 {
		t.Fatalf("RemovePath failed: cur=%q hasMore=%v activeRemoved=%v filter=%v", cur, hasMore, activeRemoved, pl.Filter("b"))
	}
}

func TestNaturalLessStrictWeakOrderingMixedASCIICJK(t *testing.T) {
	vals := []string{
		"_a.png", "_1.png", "0.png", "1.png", "2.png", "10.png",
		"01.png", "001.png", "a.png", "A.png", "a_1.png", "a-1.png",
		"a 1.png", "a.1.png", "a0.png", "a1.png",
		"_中.png", "0中.png", "1_中.png", "a_中.png",
		"安徽.png", "北京.png", "上海.png",
		"photo_001.png", "photo_01.png", "photo_1.png",
	}
	for i, a := range vals {
		if NaturalLess(a, a) {
			t.Fatalf("irreflexivity failed: NaturalLess(%q, %q) == true", a, a)
		}
		for j, b := range vals {
			ab := NaturalLess(a, b)
			ba := NaturalLess(b, a)
			if ab && ba {
				t.Fatalf("antisymmetry failed: %q < %q and %q < %q", a, b, b, a)
			}
			if i != j && !ab && !ba {
				t.Fatalf("incomparable distinct strings: %q vs %q", a, b)
			}
			if !ab {
				continue
			}
			for _, c := range vals {
				if NaturalLess(b, c) && !NaturalLess(a, c) {
					t.Fatalf("transitivity cycle: %q < %q < %q but !(%q < %q)", a, b, c, a, c)
				}
			}
		}
	}
}

func TestSortPlaylistEntriesDescendingEqualBasenames(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "dirA")
	dirB := filepath.Join(root, "dirB")
	dirC := filepath.Join(root, "dirC")
	for _, d := range []string{dirA, dirB, dirC} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pA := filepath.Join(dirA, "same.png")
	pB := filepath.Join(dirB, "same.png")
	pC := filepath.Join(dirC, "same.png")
	ts := time.Now().Add(-time.Hour)
	for _, p := range []string{pA, pB, pC} {
		if err := os.WriteFile(p, []byte("same"), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(p, ts, ts)
	}

	for _, mode := range []SortMode{SortByName, SortByModTime, SortBySize, SortByType} {
		pl := NewPlaylist()
		pl.SetSort(mode, true)
		pl.OpenList([]string{pB, pA, pC})
		files := pl.Files()
		wantDesc := []string{pC, pB, pA}
		if !reflect.DeepEqual(files, wantDesc) {
			t.Fatalf("mode=%v desc=true: got %v, want %v", mode, files, wantDesc)
		}

		pl.SetSort(mode, false)
		filesAsc := pl.Files()
		wantAsc := []string{pA, pB, pC}
		if !reflect.DeepEqual(filesAsc, wantAsc) {
			t.Fatalf("mode=%v desc=false: got %v, want %v", mode, filesAsc, wantAsc)
		}
	}
}

func TestPlaylistOpenAndSnapshotPopulateMetaForSetSort(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	pSmall := filepath.Join(dir, "a_small.png")
	pMid := filepath.Join(dir, "b_mid.png")
	pBig := filepath.Join(dir, "c_big.png")
	if err := os.WriteFile(pSmall, make([]byte, 100), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pMid, make([]byte, 500), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pBig, make([]byte, 2000), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(pSmall, now.Add(-1*time.Hour), now.Add(-1*time.Hour))
	_ = os.Chtimes(pMid, now.Add(-3*time.Hour), now.Add(-3*time.Hour))
	_ = os.Chtimes(pBig, now.Add(-2*time.Hour), now.Add(-2*time.Hour))

	// Open under default SortByName: meta MUST already be populated (zero os.Stat later on SetSort).
	pl := NewPlaylist()
	if _, err := pl.Open(pSmall); err != nil {
		t.Fatal(err)
	}
	if len(pl.meta) != 3 {
		t.Fatalf("expected pl.meta populated during SortByName Open, got len=%d", len(pl.meta))
	}

	// Verify ScanDirectorySnapshot under SortByName also populates Meta.
	snap, ok := ScanDirectorySnapshot(pl.ScanConfig())
	if !ok || len(snap.Meta) != 3 {
		t.Fatalf("expected ScanDirectorySnapshot to populate Meta under SortByName, ok=%v len=%d", ok, len(snap.Meta))
	}

	// Remove files from disk before switching sort mode: SetSort MUST rely on cached meta without os.Stat!
	_ = os.Remove(pSmall)
	_ = os.Remove(pMid)
	_ = os.Remove(pBig)

	pl.SetSort(SortBySize, true)
	if filepath.Base(pl.Files()[0]) != "c_big.png" || filepath.Base(pl.Files()[2]) != "a_small.png" {
		t.Fatalf("SetSort(SortBySize, true) failed to use cached meta: %v", pl.Files())
	}
	pl.SetSort(SortByModTime, true)
	if filepath.Base(pl.Files()[0]) != "a_small.png" || filepath.Base(pl.Files()[2]) != "b_mid.png" {
		t.Fatalf("SetSort(SortByModTime, true) failed to use cached meta: %v", pl.Files())
	}

	// ApplySnapshot with empty directory clears stale meta.
	changed, activeRemoved := pl.ApplySnapshot(PlaylistSnapshot{Files: nil, Meta: map[string]fileMeta{}})
	if !changed || !activeRemoved || len(pl.meta) != 0 {
		t.Fatalf("ApplySnapshot empty dir should clear stale meta: changed=%v activeRemoved=%v metaLen=%d", changed, activeRemoved, len(pl.meta))
	}
}

func TestSupportedFormatGroupsAndExportExts(t *testing.T) {
	groups := SupportedFormatGroups()
	wantIDs := []string{"common", "nextgen", "pro", "raw"}
	wantCounts := []int{13, 4, 11, 9}
	if len(groups) != len(wantIDs) {
		t.Fatalf("SupportedFormatGroups() len = %d, want %d", len(groups), len(wantIDs))
	}

	seen := make(map[string]string, len(supportedExts))
	total := 0
	for i, g := range groups {
		if g.ID != wantIDs[i] {
			t.Fatalf("group[%d].ID = %q, want %q", i, g.ID, wantIDs[i])
		}
		if len(g.Exts) != wantCounts[i] {
			t.Fatalf("group %q len = %d, want %d", g.ID, len(g.Exts), wantCounts[i])
		}
		for _, ext := range g.Exts {
			if prev, dup := seen[ext]; dup {
				t.Fatalf("duplicate extension %q in groups %q and %q", ext, prev, g.ID)
			}
			if !supportedExts[ext] {
				t.Fatalf("group %q contains unsupported extension %q", g.ID, ext)
			}
			seen[ext] = g.ID
			total++
		}
	}
	if total != 37 || len(supportedExts) != 37 {
		t.Fatalf("format count mismatch: groups=%d supportedExts=%d want=37", total, len(supportedExts))
	}
	for ext := range supportedExts {
		if _, ok := seen[ext]; !ok {
			t.Fatalf("supportedExts extension %q missing from SupportedFormatGroups()", ext)
		}
	}

	exportExts := SupportedExportExts()
	exportSet := make(map[string]bool, len(exportExts))
	for _, ext := range exportExts {
		if exportSet[ext] {
			t.Fatalf("duplicate extension %q in SupportedExportExts()", ext)
		}
		if !supportedExts[ext] {
			t.Fatalf("export extension %q not in supportedExts", ext)
		}
		if !editor.SupportsEncodeExt(ext) {
			t.Fatalf("SupportedExportExts() lists %q, but editor.SupportsEncodeExt(%q) == false", ext, ext)
		}
		exportSet[ext] = true
	}
	for ext := range supportedExts {
		if editor.SupportsEncodeExt(ext) && !exportSet[ext] {
			t.Fatalf("editor.SupportsEncodeExt(%q) == true, but missing from SupportedExportExts()", ext)
		}
	}
	if len(exportExts) != 11 {
		t.Fatalf("SupportedExportExts() len = %d, want 11 (%v)", len(exportExts), exportExts)
	}
}

func TestPlaylistAsyncOpenSortAndSymlinkHandling(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "img10.png")
	p2 := filepath.Join(dir, "img2.png")
	if err := os.WriteFile(p1, make([]byte, 1200), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p2, make([]byte, 300), 0o644); err != nil {
		t.Fatal(err)
	}

	pl, cur, err := OpenAsync(context.Background(), dir, SortByName, false)
	if err != nil || cur == "" || pl == nil || pl.Len() != 2 {
		t.Fatalf("OpenAsync(dir) = (%v, %q, %v)", pl, cur, err)
	}
	if filepath.Base(pl.Files()[0]) != "img2.png" || filepath.Base(pl.Files()[1]) != "img10.png" {
		t.Fatalf("OpenAsync natural order mismatch: %v", pl.Files())
	}

	// OpenListAsync honors cancellation and sorting.
	plList, first := OpenListAsync(context.Background(), []string{dir}, SortBySize, true)
	if plList == nil || filepath.Base(first) != "img10.png" {
		t.Fatalf("OpenListAsync(SortBySize, desc) = %q, want img10.png", first)
	}

	// SortSnapshotAsync re-sorts off UI thread without mutating original slice.
	snap, ok := SortSnapshotAsync(context.Background(), pl.Files(), pl.meta, SortBySize, true)
	if !ok || len(snap.Files) != 2 || filepath.Base(snap.Files[0]) != "img10.png" {
		t.Fatalf("SortSnapshotAsync(SortBySize, desc) = (%v, %v)", snap.Files, ok)
	}

	// Broken symlink & valid file symlink handling (best-effort on Windows without Developer Mode).
	linkValid := filepath.Join(dir, "z_link.png")
	linkBroken := filepath.Join(dir, "z_broken.png")
	if err := os.Symlink(p1, linkValid); err == nil {
		_ = os.Symlink(filepath.Join(dir, "does_not_exist.png"), linkBroken)
		plSym := NewPlaylist()
		if _, err := plSym.Open(dir); err != nil {
			t.Fatal(err)
		}
		if plSym.IndexOf(linkBroken) >= 0 {
			t.Fatalf("broken symlink %s should be filtered out", linkBroken)
		}
		if plSym.IndexOf(linkValid) < 0 {
			t.Fatalf("valid symlink %s should be included", linkValid)
		}
		if fm := plSym.meta[linkValid]; fm.size != 1200 {
			t.Fatalf("symlink size = %d, want target size 1200", fm.size)
		}
	}
}

func TestPlaylistRenameRemoveAnimAndDimsAndMalformedSettings(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "a.webp")
	p2 := filepath.Join(dir, "b.webp")
	if err := os.WriteFile(p1, []byte("RIFF"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p2, []byte("RIFF"), 0o644); err != nil {
		t.Fatal(err)
	}

	st := NewState(nil)
	defer st.Cache.Clear()
	if err := st.OpenPath(p1); err != nil {
		t.Fatal(err)
	}
	st.Playlist.SetAnimated(p1, true)
	st.Playlist.SetDimensions(p1, 4000, 2000)
	st.SetPageDims(p1, 4000, 2000)
	if len(st.Playlist.FilterWithKind("", FilterAnimated)) != 1 {
		t.Fatalf("expected 1 animated item before rename")
	}

	dst, err := st.RenameCurrent("renamed.webp")
	if err != nil {
		t.Fatalf("RenameCurrent failed: %v", err)
	}
	if len(st.Playlist.FilterWithKind("", FilterAnimated)) != 1 {
		t.Fatalf("expected animated flag to survive RenameCurrent to %s", dst)
	}
	if _, _, ok := st.Playlist.lookupDimensions(p1); ok {
		t.Fatalf("expected old dims key removed after RenamePath")
	}
	if w, h, ok := st.Playlist.lookupDimensions(dst); !ok || w != 4000 || h != 2000 {
		t.Fatalf("expected dims migrated after RenamePath, got (%d,%d,%v)", w, h, ok)
	}
	st.pageDimsMu.RLock()
	_, oldPageOk := st.pageDims[platform.PathKey(p1)]
	newPageDims, newPageOk := st.pageDims[platform.PathKey(dst)]
	st.pageDimsMu.RUnlock()
	if oldPageOk || !newPageOk || newPageDims != [2]int{4000, 2000} {
		t.Fatalf("expected pageDims migrated on RenameCurrent: oldOk=%v newOk=%v dims=%v", oldPageOk, newPageOk, newPageDims)
	}

	st.RemovePathFromPlaylist(dst)
	if len(st.Playlist.dims) != 0 {
		t.Fatalf("expected Playlist.dims cleaned on RemovePath, got %v", st.Playlist.dims)
	}
	if _, _, ok := st.Playlist.lookupDimensions(dst); ok {
		t.Fatalf("expected dims cleaned on RemovePathFromPlaylist")
	}
	if len(st.Playlist.animatedPaths) != 0 {
		t.Fatalf("expected animatedPaths cleaned on RemovePath, got %v", st.Playlist.animatedPaths)
	}
	st.pageDimsMu.RLock()
	_, stillHasPageDims := st.pageDims[platform.PathKey(dst)]
	st.pageDimsMu.RUnlock()
	if stillHasPageDims {
		t.Fatalf("expected pageDims cleaned on RemovePathFromPlaylist")
	}

	badCfg := filepath.Join(dir, "bad_settings.json")
	if err := os.WriteFile(badCfg, []byte(`{"jpeg_quality": 77, "broken`), 0o644); err != nil {
		t.Fatal(err)
	}
	got := LoadSettings(badCfg)
	if got.JPEGQuality != DefaultSettings().JPEGQuality {
		t.Fatalf("malformed settings JSON leaked partial JPEGQuality=%d, want default %d", got.JPEGQuality, DefaultSettings().JPEGQuality)
	}
}

func TestStateLowResourceMemoryHookBackgroundPauseAndFolderReset(t *testing.T) {
	st := NewState(nil)
	defer st.Cache.Clear()

	var seenLimits []int64
	st.SetMemoryLimitHook(func(lim int64) {
		seenLimits = append(seenLimits, lim)
	})
	if len(seenLimits) != 1 || seenLimits[0] != NormalMemoryLimitBytes {
		t.Fatalf("initial memory limit hook = %v, want [%d]", seenLimits, NormalMemoryLimitBytes)
	}
	st.Settings.LowResourceMode = true
	st.ApplySettings()
	if len(seenLimits) != 2 || seenLimits[1] != LowResourceMemoryLimitBytes {
		t.Fatalf("low-resource memory limit hook = %v, want trailing %d", seenLimits, LowResourceMemoryLimitBytes)
	}

	// Single-step Low-Res delay is 120ms (>100ms flip cadence, <150ms burst delay); Normal single-step is 0.
	base := time.Now()
	st.recordNavigation(base)
	if rem := st.NavigationSettleRemaining(); rem <= 0 || rem > lowResourceSingleSettleDelay+5*time.Millisecond {
		t.Fatalf("low-res single-step settle = %v, want (0..%v]", rem, lowResourceSingleSettleDelay)
	}
	st.recordNavigation(base.Add(50 * time.Millisecond))
	if rem := st.NavigationSettleRemaining(); rem < 120*time.Millisecond {
		t.Fatalf("low-res burst settle = %v, want ~150ms burst window", rem)
	}
	st.Settings.LowResourceMode = false
	st.ApplySettings()
	st.recordNavigation(base.Add(time.Second))
	if rem := st.NavigationSettleRemaining(); rem != 0 {
		t.Fatalf("normal single-step settle = %v, want 0", rem)
	}

	// Background pause/resume toggles cleanly without deadlock.
	st.SetBackgroundPaused(true)
	if !st.BackgroundPaused() {
		t.Fatal("expected BackgroundPaused() == true")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan bool, 1)
	go func() {
		done <- st.waitWhileBackgroundPaused(ctx)
	}()
	time.Sleep(20 * time.Millisecond)
	select {
	case <-done:
		t.Fatal("waitWhileBackgroundPaused returned while still paused")
	default:
	}
	st.SetBackgroundPaused(false)
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("waitWhileBackgroundPaused returned false on resume")
		}
	case <-time.After(time.Second):
		t.Fatal("waitWhileBackgroundPaused did not wake on resume")
	}
	cancel()

	// Switching folders clears stale pageDims and Playlist dims/animatedPaths.
	dirA, dirB := t.TempDir(), t.TempDir()
	imgA := filepath.Join(dirA, "a.png")
	imgB := filepath.Join(dirB, "b.png")
	if err := os.WriteFile(imgA, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imgB, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.OpenPath(imgA); err != nil {
		t.Fatal(err)
	}
	st.SetPageDims(imgA, 1000, 800)
	st.Playlist.SetDimensions(imgA, 1000, 800)
	st.Playlist.SetAnimated(imgA, true)
	if err := st.OpenPath(imgB); err != nil {
		t.Fatal(err)
	}
	st.pageDimsMu.RLock()
	nPageDims := len(st.pageDims)
	st.pageDimsMu.RUnlock()
	if nPageDims != 0 || len(st.Playlist.dims) != 0 || len(st.Playlist.animatedPaths) != 0 {
		t.Fatalf("folder switch leaked derived caches: pageDims=%d dims=%d anim=%d", nPageDims, len(st.Playlist.dims), len(st.Playlist.animatedPaths))
	}
}

func TestPlaylistFuzzyMatchASCIIUnicodeParity(t *testing.T) {
	cases := []struct {
		text, query string
		want        bool
	}{
		{"IMG_00078_旅行.JPG", "im78旅", true},
		{"IMG_00078_旅行.JPG", "img_00078", true},
		{"IMG_00078_旅行.JPG", "行旅", false},
		{"abc_ÄÖÜ.png", "äö", true},
		{"photos/2026.webp", "", true},
	}
	for _, tc := range cases {
		if got := fuzzyMatch(tc.text, []rune(strings.ToLower(tc.query))); got != tc.want {
			t.Errorf("fuzzyMatch(%q, %q) = %v, want %v", tc.text, tc.query, got, tc.want)
		}
	}
}
