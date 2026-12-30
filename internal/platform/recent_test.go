package platform

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestRecentPersistenceDedupCapPruneAndClear(t *testing.T) {
	dir := t.TempDir()
	store := filepath.Join(dir, "recent.json")

	// Create 12 files + 1 subdirectory.
	var files []string
	for i := 0; i < 12; i++ {
		p := filepath.Join(dir, fmt.Sprintf("img_%02d.png", i))
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, p)
	}
	subDir := filepath.Join(dir, "album")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Record all 12 files -> capped at MaxRecentItems (10), newest on top.
	for _, f := range files {
		if _, err := RecordRecentAt(store, f); err != nil {
			t.Fatalf("RecordRecentAt(%s) failed: %v", f, err)
		}
	}
	got := LoadRecentAt(store)
	if len(got) != MaxRecentItems {
		t.Fatalf("len(LoadRecentAt) = %d, want %d", len(got), MaxRecentItems)
	}
	if !EqualPath(got[0].Path, files[11]) || !EqualPath(got[9].Path, files[2]) {
		t.Fatalf("unexpected recent ordering: top=%q bottom=%q", got[0].Path, got[9].Path)
	}

	// Re-recording an existing file deduplicates and promotes it to index 0.
	items, err := RecordRecentAt(store, files[5])
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != MaxRecentItems || !EqualPath(items[0].Path, files[5]) {
		t.Fatalf("dedup/promote failed: len=%d top=%q", len(items), items[0].Path)
	}

	// Recording a directory marks IsDir=true and caps to 10.
	items, err = RecordRecentAt(store, subDir)
	if err != nil {
		t.Fatal(err)
	}
	if !items[0].IsDir || !EqualPath(items[0].Path, subDir) {
		t.Fatalf("expected dir entry at top with IsDir=true, got %+v", items[0])
	}

	// Deleting a file on disk causes LoadRecentAt to automatically filter it out.
	if err := os.Remove(files[5]); err != nil {
		t.Fatal(err)
	}
	pruned := LoadRecentAt(store)
	for _, it := range pruned {
		if EqualPath(it.Path, files[5]) {
			t.Fatalf("deleted file %q was not pruned from recent list", files[5])
		}
	}
	if len(pruned) != MaxRecentItems-1 {
		t.Fatalf("expected %d items after deleting one, got %d", MaxRecentItems-1, len(pruned))
	}

	// Recording virtual archive path strips "|inner" to record container file.
	arcFile := filepath.Join(dir, "book.cbz")
	if err := os.WriteFile(arcFile, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	items, err = RecordRecentAt(store, arcFile+"|page01.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if !EqualPath(items[0].Path, arcFile) {
		t.Fatalf("virtual archive path not normalized: got %q want %q", items[0].Path, arcFile)
	}

	// ClearRecentAt empties persisted recent list.
	if err := ClearRecentAt(store); err != nil {
		t.Fatal(err)
	}
	if after := LoadRecentAt(store); len(after) != 0 {
		t.Fatalf("expected 0 items after ClearRecentAt, got %d", len(after))
	}
}

func TestRecentDelayedPageAndBookmarkEdits(t *testing.T) {
	dir := t.TempDir()
	store := filepath.Join(dir, "recent.json")
	book := filepath.Join(dir, "book.cbz")
	if err := os.WriteFile(book, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	save := func(entry string, when int64, bookmarks, edited []string) {
		t.Helper()
		progress := &ReadingProgress{Entry: entry, UpdatedAt: when, Bookmarks: bookmarks, EditedBookmarks: edited}
		if _, err := RecordRecentBatchAt(store, []RecentItem{{Path: book, Reading: progress}}, false); err != nil {
			t.Fatal(err)
		}
	}
	save("3.png", 30, []string{"3.png"}, []string{"3.png"})
	save("2.png", 20, []string{"1.png", "2.png"}, []string{"2.png"})
	got := RecentReadingAt(store, book)
	if got == nil || got.Entry != "3.png" || !slices.Equal(got.Bookmarks, []string{"3.png", "2.png"}) {
		t.Fatalf("late flush lost the latest page or the other window's bookmarks: %+v", got)
	}
	if err := ClearRecentAt(store); err != nil {
		t.Fatal(err)
	}
	save("1.png", 40, got.Bookmarks, nil)
	if got := RecentReadingAt(store, book); got == nil || len(got.Bookmarks) != 0 {
		t.Fatalf("page turn restored cleared bookmarks: %+v", got)
	}
}

func TestRecentBatchMergesInDisplayOrder(t *testing.T) {
	dir := t.TempDir()
	store := filepath.Join(dir, "recent.json")
	book := filepath.Join(dir, "book.cbz")
	image := filepath.Join(dir, "last.png")
	missing := filepath.Join(dir, "gone.png")
	for _, path := range []string{book, image} {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	legacy, err := json.Marshal([]string{missing, book, dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	opened := []RecentItem{
		{Path: missing},
		{Path: book + "|002.png", OpenedAt: 5},
		{Path: image, OpenedAt: 5},
		{Path: book + "|001.png", OpenedAt: 4},
	}
	got, err := RecordRecentBatchAt(store, opened, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []RecentItem{{Path: book, OpenedAt: 5}, {Path: image, OpenedAt: 5}, {Path: dir, IsDir: true}}
	if !slices.Equal(got, want) || !slices.Equal(LoadRecentAt(store), want) {
		t.Fatalf("merged history = %+v, want %+v", got, want)
	}
}
