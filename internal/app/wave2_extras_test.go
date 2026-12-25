package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aicsiy/internal/archive"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/platform"
)

func buildMinimalTIFFWithDateTime(t *testing.T, dateStr string) []byte {
	t.Helper()
	var buf bytes.Buffer
	var pool bytes.Buffer
	const (
		exifOff = 26
		poolOff = 26 + 2 + 12 + 4 // 44
	)
	u32v := func(v uint32) [4]byte {
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], v)
		return b
	}
	raw := append([]byte(dateStr), 0)
	dateOff := uint32(poolOff + pool.Len())
	pool.Write(raw)

	buf.Write([]byte{'I', 'I'})
	_ = binary.Write(&buf, binary.LittleEndian, uint16(42))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(8))
	// IFD0: 1 entry -> ExifIFD pointer (0x8769)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0x8769))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(4))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
	v := u32v(exifOff)
	buf.Write(v[:])
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	// ExifIFD: 1 entry -> DateTimeOriginal (0x9003)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0x9003))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(raw)))
	v = u32v(dateOff)
	buf.Write(v[:])
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	buf.Write(pool.Bytes())
	return buf.Bytes()
}

func TestPlaylistSortByDateTakenShuffleAndFilterSyntax(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()

	// a_old_exif.tif has newest ModTime but oldest EXIF DateTimeOriginal (2020-01-01).
	pExifOld := filepath.Join(dir, "a_old_exif.tif")
	// b_new_exif.tif has oldest ModTime but newest EXIF DateTimeOriginal (2025-06-15).
	pExifNew := filepath.Join(dir, "b_new_exif.tif")
	// c_no_exif.png has no EXIF, falls back to ModTime (2023-03-01).
	pNoExif := filepath.Join(dir, "c_no_exif.png")
	pRaw := filepath.Join(dir, "d_camera.cr3")
	pAnim := filepath.Join(dir, "e_loop.gif")

	if err := os.WriteFile(pExifOld, buildMinimalTIFFWithDateTime(t, "2020:01:01 10:00:00"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pExifNew, buildMinimalTIFFWithDateTime(t, "2025:06:15 12:30:00"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pNoExif, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pRaw, []byte("cr3"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pAnim, []byte("gif"), 0o644); err != nil {
		t.Fatal(err)
	}

	tOld := time.Date(2019, 1, 1, 0, 0, 0, 0, time.UTC)
	tMid := time.Date(2023, 3, 1, 0, 0, 0, 0, time.UTC)
	tNew := now
	_ = os.Chtimes(pExifOld, tNew, tNew)
	_ = os.Chtimes(pExifNew, tOld, tOld)
	_ = os.Chtimes(pNoExif, tMid, tMid)
	_ = os.Chtimes(pRaw, tOld.Add(time.Hour), tOld.Add(time.Hour))
	_ = os.Chtimes(pAnim, tOld.Add(2*time.Hour), tOld.Add(2*time.Hour))

	pl := NewPlaylist()
	if _, err := pl.Open(pNoExif); err != nil {
		t.Fatal(err)
	}

	// 1. SortByDateTaken falls back to ModTime immediately (zero UI stall), then reorders once EXIF is scanned.
	pl.SetSort(SortByDateTaken, false)
	if filepath.Base(pl.Files()[0]) != "b_new_exif.tif" {
		t.Fatalf("before EXIF scan expected ModTime fallback (b_new_exif.tif first), got %v", pl.Files())
	}
	found := pl.ScanDateTaken(context.Background())
	if found != 2 {
		t.Fatalf("ScanDateTaken found %d EXIF timestamps, want 2", found)
	}
	// Ascending DateTaken: pRaw(2019), pAnim(2019+2h), pExifOld(2020), pNoExif(2023 ModTime), pExifNew(2025).
	gotNames := make([]string, pl.Len())
	for i, f := range pl.Files() {
		gotNames[i] = filepath.Base(f)
	}
	wantAsc := []string{"d_camera.cr3", "e_loop.gif", "a_old_exif.tif", "c_no_exif.png", "b_new_exif.tif"}
	if !reflect.DeepEqual(gotNames, wantAsc) {
		t.Fatalf("SortByDateTaken ASC = %v, want %v", gotNames, wantAsc)
	}
	if filepath.Base(pl.Current()) != "c_no_exif.png" {
		t.Fatalf("active file drifted after DateTaken re-sort: %q", pl.Current())
	}

	// 2. SortByShuffle + Reshuffle changes order and preserves active selection.
	pl.SetSort(SortByShuffle, false)
	seed1 := pl.ShuffleSeed()
	order1 := pl.Files()
	if seed1 == 0 {
		t.Fatal("expected non-zero shuffle seed")
	}
	pl.Reshuffle()
	if pl.ShuffleSeed() == seed1 || reflect.DeepEqual(order1, pl.Files()) {
		t.Fatalf("Reshuffle failed to produce new order: seed1=%d seed2=%d order=%v", seed1, pl.ShuffleSeed(), pl.Files())
	}
	if filepath.Base(pl.Current()) != "c_no_exif.png" {
		t.Fatalf("active file drifted after Reshuffle: %q", pl.Current())
	}

	// 3. FilterKind + light query syntax (ext:cr3, ext:tif,png, -ext:gif, type:raw).
	if m := pl.FilterWithKind("", FilterRAW); len(m) != 1 || m[0].Name != "d_camera.cr3" {
		t.Fatalf("FilterRAW = %+v, want [d_camera.cr3]", m)
	}
	if m := pl.FilterWithKind("", FilterAnimated); len(m) != 1 || m[0].Name != "e_loop.gif" {
		t.Fatalf("FilterAnimated = %+v, want [e_loop.gif]", m)
	}
	if m := pl.FilterWithKind("", FilterStatic); len(m) != 3 {
		t.Fatalf("FilterStatic len = %d, want 3 (%+v)", len(m), m)
	}
	if m := pl.Filter("ext:cr3"); len(m) != 1 || m[0].Name != "d_camera.cr3" {
		t.Fatalf("Filter(ext:cr3) = %+v, want [d_camera.cr3]", m)
	}
	if m := pl.Filter("ext:tif,png old"); len(m) != 1 || m[0].Name != "a_old_exif.tif" {
		t.Fatalf("Filter(ext:tif,png old) = %+v, want [a_old_exif.tif]", m)
	}
	if m := pl.Filter("-ext:tif -ext:gif"); len(m) != 2 {
		t.Fatalf("Filter(-ext:tif -ext:gif) len = %d, want 2 (%+v)", len(m), m)
	}
	if m := pl.Filter("type:animated"); len(m) != 1 || m[0].Name != "e_loop.gif" {
		t.Fatalf("Filter(type:animated) = %+v, want [e_loop.gif]", m)
	}
}

func TestDualPagePairWideSpreadAndReadingLayout(t *testing.T) {
	dir := t.TempDir()
	p0 := filepath.Join(dir, "01.png")
	p1 := filepath.Join(dir, "02.png")
	p2 := filepath.Join(dir, "03_spread.png")
	p3 := filepath.Join(dir, "04.png")
	p4 := filepath.Join(dir, "05.png")
	for _, p := range []string{p0, p1, p2, p3, p4} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	st := NewState(nil)
	defer st.CloseImage()
	if !st.OpenPaths([]string{p0, p1, p2, p3, p4}) {
		t.Fatal("OpenPaths failed")
	}
	// Portrait pages (800x1200) and one wide spread at index 2 (1800x1200).
	st.SetPageDims(p0, 800, 1200)
	st.SetPageDims(p1, 800, 1200)
	st.SetPageDims(p2, 1800, 1200) // w > h -> auto solo!
	st.SetPageDims(p3, 800, 1200)
	st.SetPageDims(p4, 800, 1200)

	// Single mode always solo.
	if sp := st.DualPagePair(0); sp.IsPaired || sp.LeftIdx != 0 || sp.RightIdx != -1 {
		t.Fatalf("ReadingSingle spread mismatch: %+v", sp)
	}

	// Dual LTR: (0,1) paired L=0 R=1; (1,2) solo because 2 is wide; (2) solo wide; (3,4) paired L=3 R=4; (4) trailing solo.
	st.SetReadingLayout(ReadingDualLTR)
	if sp := st.DualPagePair(0); !sp.IsPaired || sp.LeftIdx != 0 || sp.RightIdx != 1 || sp.PartnerIdx != 1 {
		t.Fatalf("LTR pair(0) mismatch: %+v", sp)
	}
	if sp := st.DualPagePair(1); sp.IsPaired || sp.LeftIdx != 1 || sp.PartnerIdx != -1 {
		t.Fatalf("LTR pair(1) before wide spread should be solo: %+v", sp)
	}
	if sp := st.DualPagePair(2); sp.IsPaired || !sp.IsWideSolo || sp.LeftIdx != 2 {
		t.Fatalf("LTR pair(2) wide spread should be IsWideSolo: %+v", sp)
	}
	if sp := st.DualPagePair(3); !sp.IsPaired || sp.LeftIdx != 3 || sp.RightIdx != 4 {
		t.Fatalf("LTR pair(3) mismatch: %+v", sp)
	}
	if sp := st.DualPagePair(4); sp.IsPaired || sp.LeftIdx != 4 || sp.PartnerIdx != -1 {
		t.Fatalf("LTR trailing pair(4) mismatch: %+v", sp)
	}

	// Dual RTL (manga): (0,1) puts index 0 on Right and index 1 on Left!
	st.SetReadingLayout(ReadingDualRTL)
	if sp := st.DualPagePair(0); !sp.IsPaired || sp.RightIdx != 0 || sp.LeftIdx != 1 {
		t.Fatalf("RTL pair(0) mismatch: %+v", sp)
	}

	// StepDualPage advances by 2 on paired spreads (0 -> 2), then 1 on wide spread (2 -> 3).
	if !st.StepDualPage(+1) || st.Playlist.Index() != 2 {
		t.Fatalf("StepDualPage(+1) from 0 got idx=%d, want 2", st.Playlist.Index())
	}
	if !st.StepDualPage(+1) || st.Playlist.Index() != 3 {
		t.Fatalf("StepDualPage(+1) from wide spread 2 got idx=%d, want 3", st.Playlist.Index())
	}
}

func TestCompareTopBottomDiffHeatmapAndWatcherSlotBWiring(t *testing.T) {
	dir := t.TempDir()
	pA := filepath.Join(dir, "a.png")
	pB := filepath.Join(dir, "b.png")
	pC := filepath.Join(dir, "c.png")
	writeTestPNG(t, pA, 16, 16, color.RGBA{R: 200, A: 255})
	writeTestPNG(t, pB, 16, 16, color.RGBA{G: 200, A: 255})
	writeTestPNG(t, pC, 16, 16, color.RGBA{B: 200, A: 255})

	host := &stubUpdateHost{}
	st := NewState(host)
	defer st.CloseImage()
	st.StartWatcher()
	defer st.Watcher.Stop()

	if !st.OpenPaths([]string{pA, pB, pC}) {
		t.Fatal("OpenPaths failed")
	}

	// Enter Compare -> Watcher.secondaryFile automatically tracks Slot B (pB)!
	if !st.EnterCompare() {
		t.Fatal("EnterCompare failed")
	}
	st.Watcher.mu.Lock()
	sec := st.Watcher.secondaryFile
	st.Watcher.mu.Unlock()
	if !platform.EqualPath(sec, pB) {
		t.Fatalf("expected Watcher.secondaryFile == %q, got %q", pB, sec)
	}

	// Switching Slot B updates Watcher.secondaryFile automatically.
	st.SetCompareSlotPath(CompareSlotB, pC)
	st.Watcher.mu.Lock()
	sec = st.Watcher.secondaryFile
	st.Watcher.mu.Unlock()
	if !platform.EqualPath(sec, pC) {
		t.Fatalf("expected Watcher.secondaryFile updated to %q, got %q", pC, sec)
	}

	// Compare layouts: TopBottom & DiffHeatmap toggle/restore.
	st.SetCompareLayout(CompareTopBottom)
	if st.Compare.Layout != CompareTopBottom {
		t.Fatalf("expected CompareTopBottom, got %v", st.Compare.Layout)
	}
	if got := st.ToggleCompareDiffHeatmap(); got != CompareDiffHeatmap || st.Compare.Layout != CompareDiffHeatmap {
		t.Fatalf("ToggleCompareDiffHeatmap ON = %v, want CompareDiffHeatmap", got)
	}
	if got := st.ToggleCompareDiffHeatmap(); got != CompareTopBottom || st.Compare.Layout != CompareTopBottom {
		t.Fatalf("ToggleCompareDiffHeatmap OFF = %v, want restored CompareTopBottom", got)
	}

	// External edit to Slot B triggers OnFileReloaded for Slot B path!
	reloadedCh := make(chan string, 4)
	st.OnFileReloaded = func(p string) { reloadedCh <- p }
	st.Watcher.captureBaseline()
	time.Sleep(30 * time.Millisecond)
	writeTestPNG(t, pC, 20, 20, color.RGBA{R: 10, G: 20, B: 250, A: 255})
	st.Watcher.pollOnce()
	select {
	case got := <-reloadedCh:
		if !platform.EqualPath(got, pC) {
			t.Fatalf("expected Slot B reload for %q, got %q", pC, got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Compare Slot B external edit reload")
	}

	// ExitCompare clears Watcher.secondaryFile.
	st.ExitCompare(false)
	st.Watcher.mu.Lock()
	secAfter := st.Watcher.secondaryFile
	st.Watcher.mu.Unlock()
	if secAfter != "" {
		t.Fatalf("expected Watcher.secondaryFile cleared after ExitCompare, got %q", secAfter)
	}
}

func TestWave2SettingsAnimSpeedArchiveEncodingAndAsyncOpen(t *testing.T) {
	// 1. New Settings fields round-trip & sanitize cleanly.
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	cfg := DefaultSettings()
	if cfg.MapProvider != "osm" || cfg.CropGrid != "thirds" {
		t.Fatalf("unexpected Wave 2 defaults: map=%q grid=%q", cfg.MapProvider, cfg.CropGrid)
	}
	cfg.TriageFolders = []string{
		`C:\Photos\Pick`, `C:\Photos\Pick`, "",
		`C:\Photos\2`, `C:\Photos\3`, `C:\Photos\4`, `C:\Photos\5`,
		`C:\Photos\6`, `C:\Photos\7`, `C:\Photos\8`, `C:\Photos\9`, `C:\Photos\10_over_limit`,
	}
	cfg.MapProvider = "amap"
	cfg.CropGrid = "golden"
	cfg.CustomCropRatio = "2.39:1"
	cfg.SlideshowShuffle = true
	cfg.SlideshowPureCanvas = true
	cfg.ArchiveEncoding = "SHIFT-JIS"
	cfg.SortMode = SortByDateTaken
	if err := SaveSettings(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	got := LoadSettings(cfgPath)
	if len(got.TriageFolders) != MaxTriageFolders {
		t.Fatalf("TriageFolders len = %d, want %d (%v)", len(got.TriageFolders), MaxTriageFolders, got.TriageFolders)
	}
	if got.MapProvider != "amap" || got.CropGrid != "golden" || got.CustomCropRatio != "2.39:1" ||
		!got.SlideshowShuffle || !got.SlideshowPureCanvas || got.ArchiveEncoding != "shift-jis" || got.SortMode != SortByDateTaken {
		t.Fatalf("Wave 2 settings mismatch after reload: %+v", got)
	}

	// 2. ApplySettings forwards ArchiveEncoding to archive.SetEncodingOverride.
	st := NewState(nil)
	defer func() {
		archive.SetEncodingOverride("")
		st.CloseImage()
	}()
	st.LoadUserSettings(cfgPath, nil)
	if enc := archive.EncodingOverride(); enc != "shift-jis" {
		t.Fatalf("archive.EncodingOverride() = %q, want shift-jis", enc)
	}
	st.SetArchiveEncoding("auto")
	if enc := archive.EncodingOverride(); enc != "" {
		t.Fatalf("archive.EncodingOverride() after auto = %q, want empty", enc)
	}

	// 3. AnimSpeed presets & cycling.
	if st.EffectiveAnimSpeed() != 1.0 {
		t.Fatalf("default EffectiveAnimSpeed = %v, want 1.0", st.EffectiveAnimSpeed())
	}
	wantCycle := []float64{1.5, 2.0, 0.25, 0.5, 1.0}
	for _, want := range wantCycle {
		if sp := st.CycleAnimSpeed(); sp != want {
			t.Fatalf("CycleAnimSpeed() = %v, want %v", sp, want)
		}
	}

	// 4. OpenPathsFast with Host != nil uses OpenAsync for folders & OpenListAsync for multi-select.
	dir := t.TempDir()
	f1 := filepath.Join(dir, "01.png")
	f2 := filepath.Join(dir, "02.png")
	writeTestPNG(t, f1, 8, 8, color.RGBA{R: 100, A: 255})
	writeTestPNG(t, f2, 8, 8, color.RGBA{G: 100, A: 255})

	var asyncMu sync.Mutex
	var queued []func()
	host := &asyncQueueHost{
		enqueue: func(fn func()) {
			asyncMu.Lock()
			queued = append(queued, fn)
			asyncMu.Unlock()
		},
	}
	drain := func() {
		asyncMu.Lock()
		batch := queued
		queued = nil
		asyncMu.Unlock()
		for _, fn := range batch {
			fn()
		}
	}

	stAsync := NewState(host)
	defer stAsync.CloseImage()
	stAsync.Cache = cache.NewRingCache(2, 1, func(_ context.Context, p string) (*decoder.Asset, error) {
		return &decoder.Asset{Path: p, Width: 8, Height: 8}, nil
	}, nil)

	// Empty dir returns false synchronously without breaking existing behavior.
	if stAsync.OpenPathsFast([]string{t.TempDir()}) {
		t.Fatal("expected empty dir to return false")
	}

	// Folder open runs asynchronously via OpenAsync.
	if !stAsync.OpenPathsFast([]string{dir}) {
		t.Fatal("OpenPathsFast(dir) returned false")
	}
	deadline := time.Now().Add(2 * time.Second)
	for stAsync.Playlist.Len() != 2 && time.Now().Before(deadline) {
		drain()
		time.Sleep(5 * time.Millisecond)
	}
	if stAsync.Playlist.Len() != 2 {
		t.Fatalf("async folder open Len = %d, want 2", stAsync.Playlist.Len())
	}

	// Multi-select open runs asynchronously via OpenListAsync.
	if !stAsync.OpenPathsFast([]string{f2, f1}) {
		t.Fatal("OpenPathsFast(multi) returned false")
	}
	deadline = time.Now().Add(2 * time.Second)
	for !stAsync.Playlist.IsExplicitList() && time.Now().Before(deadline) {
		drain()
		time.Sleep(5 * time.Millisecond)
	}
	if !stAsync.Playlist.IsExplicitList() || stAsync.Playlist.Len() != 2 {
		t.Fatalf("async multi-select failed: explicit=%v len=%d", stAsync.Playlist.IsExplicitList(), stAsync.Playlist.Len())
	}

	// DeleteCurrent permanent + MarkDirSynced.
	stAsync.StartWatcher()
	defer stAsync.Watcher.Stop()
	var dirEvents atomic.Int32
	stAsync.Watcher.onDirChanged = func() { dirEvents.Add(1) }
	if _, err := stAsync.DeleteCurrent(true); err != nil {
		t.Fatalf("DeleteCurrent(true) failed: %v", err)
	}
	if stAsync.Playlist.Len() != 1 {
		t.Fatalf("expected 1 item left after DeleteCurrent, got %d", stAsync.Playlist.Len())
	}
	stAsync.Watcher.pollOnce()
	if dirEvents.Load() != 0 {
		t.Fatalf("DeleteCurrent should suppress spurious dirChanged via MarkDirSynced, got %d", dirEvents.Load())
	}
}

type asyncQueueHost struct {
	WindowHost
	enqueue func(fn func())
}

func (h *asyncQueueHost) Update(fn func()) {
	if fn != nil && h.enqueue != nil {
		h.enqueue(fn)
	}
}
func (h *asyncQueueHost) SetTitle(string) {}

func TestAllDefaultShortcutsHaveZeroOverlapConflicts(t *testing.T) {
	defs := AllShortcutDefs()
	s := DefaultSettings()

	// 1. Every default ShortcutDef must parse cleanly and never conflict with another in an overlapping scope.
	for i := 0; i < len(defs); i++ {
		di := defs[i]
		kci, ubi, validI := ParseKeySpec(di.DefaultSpec)
		if !validI || ubi || kci.IsEmpty() {
			t.Fatalf("invalid default shortcut %s=%q", di.ID, di.DefaultSpec)
		}
		for j := i + 1; j < len(defs); j++ {
			dj := defs[j]
			if !scopesOverlap(di.Scope, dj.Scope) {
				continue
			}
			kcj, _, _ := ParseKeySpec(dj.DefaultSpec)
			if kci == kcj {
				t.Fatalf("default shortcut conflict in overlapping scopes: %s (%s, scope %d) vs %s (%s, scope %d)",
					di.ID, di.DefaultSpec, di.Scope, dj.ID, dj.DefaultSpec, dj.Scope)
			}
		}
		// Must not shadow any active ergonomic secondary alias in overlapping scopes.
		if aliasConflict := s.FindActiveAliasConflict(di.ID, kci); aliasConflict != "" {
			t.Fatalf("default shortcut %s (%s, scope %d) conflicts with active alias for %s",
				di.ID, di.DefaultSpec, di.Scope, aliasConflict)
		}
	}

	// 2. Verify all 12 ScopeAnnotate tool shortcuts + 4 new Wave 2 shortcuts exist and have non-empty labels.
	required := []ShortcutID{
		ShortcutPixelInspector, ShortcutQuickTriage, ShortcutToggleDualPage, ShortcutCompareDiff,
		ShortcutAnnSelect, ShortcutAnnArrow, ShortcutAnnLine, ShortcutAnnRect,
		ShortcutAnnEllipse, ShortcutAnnPen, ShortcutAnnMarker, ShortcutAnnStep,
		ShortcutAnnText, ShortcutAnnMosaic, ShortcutAnnEraser, ShortcutAnnSpotlight,
	}
	for _, id := range required {
		if lbl := s.ShortcutLabel(id); lbl == "" {
			t.Fatalf("expected non-empty default label for %s", id)
		}
	}
}
