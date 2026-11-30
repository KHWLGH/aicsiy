package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNaturalLess(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"img2.png", "img10.png", true},
		{"img10.png", "img2.png", false},
		{"IMG_01.jpg", "img_2.jpg", true},
		{"photo_001.png", "photo_1.png", false},
		{"a.png", "b.png", true},
		{"shot-9.webp", "shot-10.webp", true},
	}
	for _, tc := range cases {
		if got := NaturalLess(tc.a, tc.b); got != tc.want {
			t.Errorf("NaturalLess(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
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
