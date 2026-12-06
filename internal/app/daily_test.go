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
