package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPlaylistSortingModesAndDirection(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()

	files := []struct {
		name string
		size int
		age  time.Duration
	}{
		{"beta.png", 400, 3 * time.Hour},
		{"alpha.jpg", 100, 1 * time.Hour},
		{"gamma.webp", 800, 2 * time.Hour},
	}
	for _, f := range files {
		p := filepath.Join(dir, f.name)
		if err := os.WriteFile(p, make([]byte, f.size), 0o644); err != nil {
			t.Fatal(err)
		}
		mt := now.Add(-f.age)
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}

	pl := NewPlaylist()
	if _, err := pl.Open(filepath.Join(dir, "beta.png")); err != nil {
		t.Fatalf("failed to open playlist: %v", err)
	}
	if pl.Len() != 3 {
		t.Fatalf("expected 3 files, got %d", pl.Len())
	}

	// Default SortByName ascending: alpha.jpg, beta.png, gamma.webp
	got := []string{
		filepath.Base(pl.Files()[0]),
		filepath.Base(pl.Files()[1]),
		filepath.Base(pl.Files()[2]),
	}
	if got[0] != "alpha.jpg" || got[1] != "beta.png" || got[2] != "gamma.webp" {
		t.Fatalf("unexpected name-asc order: %v", got)
	}
	// Active file must still be beta.png
	if filepath.Base(pl.Current()) != "beta.png" {
		t.Fatalf("active file drifted: %s", pl.Current())
	}

	// SortBySize descending: gamma (800), beta (400), alpha (100)
	pl.SetSort(SortBySize, true)
	if filepath.Base(pl.Files()[0]) != "gamma.webp" || filepath.Base(pl.Files()[2]) != "alpha.jpg" {
		t.Fatalf("unexpected size-desc order: %v", pl.Files())
	}
	if filepath.Base(pl.Current()) != "beta.png" {
		t.Fatalf("active file drifted after size sort: %s", pl.Current())
	}

	// SortByModTime descending (newest first): alpha (1h), gamma (2h), beta (3h)
	pl.SetSort(SortByModTime, true)
	if filepath.Base(pl.Files()[0]) != "alpha.jpg" || filepath.Base(pl.Files()[2]) != "beta.png" {
		t.Fatalf("unexpected modtime-desc order: %v", pl.Files())
	}

	// SortByType ascending: .jpg, .png, .webp
	pl.SetSort(SortByType, false)
	if filepath.Base(pl.Files()[0]) != "alpha.jpg" || filepath.Base(pl.Files()[1]) != "beta.png" || filepath.Base(pl.Files()[2]) != "gamma.webp" {
		t.Fatalf("unexpected type-asc order: %v", pl.Files())
	}
}

func TestPlaylistRefreshAndRename(t *testing.T) {
	dir := t.TempDir()

	p1 := filepath.Join(dir, "01.png")
	p2 := filepath.Join(dir, "02.png")
	_ = os.WriteFile(p1, []byte("png1"), 0o644)
	_ = os.WriteFile(p2, []byte("png2"), 0o644)

	st := NewState(nil)
	if !st.OpenPaths([]string{p1}) {
		t.Fatal("OpenPaths failed")
	}

	// External addition picked up by RefreshFolder
	p3 := filepath.Join(dir, "03.png")
	_ = os.WriteFile(p3, []byte("png3"), 0o644)
	if !st.RefreshFolder() {
		t.Fatal("expected RefreshFolder to detect new file")
	}
	if st.Playlist.Len() != 3 {
		t.Fatalf("expected 3 files after refresh, got %d", st.Playlist.Len())
	}

	// Rename current file (without typing extension -> preserves .png)
	renamed, err := st.RenameCurrent("hero_shot")
	if err != nil {
		t.Fatalf("RenameCurrent failed: %v", err)
	}
	if filepath.Base(renamed) != "hero_shot.png" {
		t.Fatalf("expected hero_shot.png, got %s", renamed)
	}
	if _, err := os.Stat(renamed); err != nil {
		t.Fatalf("renamed file missing on disk: %v", err)
	}
	if filepath.Base(st.Playlist.Current()) != "hero_shot.png" {
		t.Fatalf("playlist current not updated after rename: %s", st.Playlist.Current())
	}
}

func TestSettingsDailyDriverPersistence(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	st := NewState(nil)
	// ConfirmDelete must default to true for safe daily use.
	if !st.Settings.ConfirmDelete {
		t.Fatal("expected DefaultSettings().ConfirmDelete == true")
	}
	st.SettingsPath = cfgPath
	st.Settings.SortMode = SortByModTime
	st.Settings.SortDesc = true
	st.Settings.ColorManagement = false
	st.Settings.PreserveMetadata = false
	st.Settings.ConfirmDelete = false
	st.Settings.ConfirmDeleteCustomized = true
	st.Settings.SlideshowInterval = 7
	st.Settings.ExportFormat = ".webp"
	if err := SaveSettings(cfgPath, st.Settings); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}

	loaded := LoadSettings(cfgPath)
	if loaded.SortMode != SortByModTime || !loaded.SortDesc {
		t.Fatalf("sort settings lost: %+v", loaded)
	}
	if loaded.ColorManagement {
		t.Fatal("expected ColorManagement=false to persist")
	}
	if loaded.PreserveMetadata {
		t.Fatal("expected PreserveMetadata=false to persist")
	}
	if loaded.ConfirmDelete {
		t.Fatal("expected explicit ConfirmDelete=false to persist")
	}
	if loaded.SlideshowInterval != 7 {
		t.Fatalf("expected SlideshowInterval=7, got %d", loaded.SlideshowInterval)
	}
	if loaded.ExportFormat != ".webp" {
		t.Fatalf("expected ExportFormat=.webp, got %s", loaded.ExportFormat)
	}
}

func TestExplicitMultiSelectListPreservedOnRefreshAndMultiSuppress(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "01.png")
	p2 := filepath.Join(dir, "02.png")
	p3 := filepath.Join(dir, "03.png")
	_ = os.WriteFile(p1, []byte("a"), 0o644)
	_ = os.WriteFile(p2, []byte("b"), 0o644)
	_ = os.WriteFile(p3, []byte("c"), 0o644)

	// Open explicit 2-file selection (01 & 02); 03 is an unrelated sibling in the same folder.
	pl := NewPlaylist()
	if cur := pl.OpenList([]string{p1, p2}); cur == "" || pl.Len() != 2 || !pl.IsExplicitList() {
		t.Fatalf("expected explicit 2-item playlist, got len=%d explicit=%v", pl.Len(), pl.IsExplicitList())
	}

	// Adding another file in parent folder must NOT hijack the explicit selection!
	_ = os.WriteFile(filepath.Join(dir, "04.png"), []byte("d"), 0o644)
	if changed, _ := pl.Refresh(); changed || pl.Len() != 2 {
		t.Fatalf("Refresh over explicit multi-file list must not pull sibling files: changed=%v len=%d", changed, pl.Len())
	}

	// Deleting one selected file cleanly prunes only that file.
	_ = os.Remove(p2)
	if changed, _ := pl.Refresh(); !changed || pl.Len() != 1 || filepath.Base(pl.Current()) != "01.png" {
		t.Fatalf("expected deleted item pruned from explicit list: changed=%v len=%d cur=%s", changed, pl.Len(), pl.Current())
	}

	// DirWatcher.SuppressPath tracks multiple paths concurrently (e.g. old & new path during rename).
	w := NewDirWatcher(nil, nil)
	defer w.Stop()
	w.SuppressPath(p1, 2*time.Second)
	w.SuppressPath(p2, 2*time.Second)
	now := time.Now()
	w.mu.Lock()
	sup1 := w.isSuppressedLocked(p1, now)
	sup2 := w.isSuppressedLocked(p2, now)
	sup3 := w.isSuppressedLocked(p3, now)
	w.mu.Unlock()
	if !sup1 || !sup2 || sup3 {
		t.Fatalf("expected p1 & p2 both suppressed and p3 unsuppressed, got (%v,%v,%v)", sup1, sup2, sup3)
	}
}

func TestLoopNavigationToggleAndBoundaryCallback(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "01.png")
	p2 := filepath.Join(dir, "02.png")
	_ = os.WriteFile(p1, []byte("a"), 0o644)
	_ = os.WriteFile(p2, []byte("b"), 0o644)

	st := NewState(nil)
	if !st.Settings.LoopNavigation {
		t.Fatal("expected LoopNavigation to default to true")
	}
	if !st.OpenPaths([]string{p1}) {
		t.Fatal("OpenPaths failed")
	}

	type boundaryEv struct {
		wrapped bool
		atFirst bool
	}
	var events []boundaryEv
	st.OnNavBoundary = func(wrapped, atFirst bool) {
		events = append(events, boundaryEv{wrapped: wrapped, atFirst: atFirst})
	}

	// Loop ON: Next -> p2 (no boundary), Next -> wraps to p1 (wrapped=true, atFirst=true)
	if !st.NextImage() || filepath.Base(st.Playlist.Current()) != "02.png" {
		t.Fatalf("expected 02.png, got %s", st.Playlist.Current())
	}
	if len(events) != 0 {
		t.Fatalf("unexpected boundary event on non-boundary move: %+v", events)
	}
	if !st.NextImage() || filepath.Base(st.Playlist.Current()) != "01.png" {
		t.Fatalf("expected wrap to 01.png, got %s", st.Playlist.Current())
	}
	if len(events) != 1 || !events[0].wrapped || !events[0].atFirst {
		t.Fatalf("expected wrapped-to-first boundary event, got %+v", events)
	}

	// Loop OFF: Prev from 01.png stops at first (wrapped=false, atFirst=true)
	st.Settings.LoopNavigation = false
	st.Settings.LoopNavCustomized = true
	if st.PrevImage() {
		t.Fatal("expected PrevImage at index 0 with LoopNavigation=false to stop")
	}
	if len(events) != 2 || events[1].wrapped || !events[1].atFirst {
		t.Fatalf("expected stopped-at-first boundary event, got %+v", events)
	}

	// Next -> 02.png, then Next stops at last (wrapped=false, atFirst=false)
	if !st.NextImage() || st.NextImage() {
		t.Fatal("expected stop at last image when LoopNavigation=false")
	}
	if len(events) != 3 || events[2].wrapped || events[2].atFirst {
		t.Fatalf("expected stopped-at-last boundary event, got %+v", events)
	}

	// Persist explicit LoopNavigation=false across save/load
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	if err := SaveSettings(cfgPath, st.Settings); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	loaded := LoadSettings(cfgPath)
	if loaded.LoopNavigation {
		t.Fatal("expected explicit LoopNavigation=false to persist")
	}
}
