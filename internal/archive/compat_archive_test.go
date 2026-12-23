package archive

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestCompatArchivesOpenAndRead(t *testing.T) {
	compatDir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "compat"))
	if err != nil {
		t.Fatal(err)
	}
	archives := []string{
		"19_album.zip",
		"20_comic.cbz",
		"21_bundle.tar",
		"22_bundle.tar.gz",
		"23_bundle.tgz",
		"24_bundle.tar.bz2",
		"25_bundle.tbz2",
	}
	mgr := NewManager()
	for _, name := range archives {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(compatDir, name)
			sess, err := mgr.Open(context.Background(), p, "", func(string) bool { return true })
			if err != nil {
				t.Fatalf("Open(%s) failed: %v", name, err)
			}
			defer mgr.CloseSession(p)
			if len(sess.Entries()) < 2 {
				t.Fatalf("expected >= 2 image entries in %s, got %d", name, len(sess.Entries()))
			}
			data, err := mgr.ReadEntry(context.Background(), JoinVirtualPath(p, sess.Entries()[0].Path), 16<<20)
			if err != nil || len(data) == 0 {
				t.Fatalf("ReadEntry(%s, %s) failed: len=%d err=%v", name, sess.Entries()[0].Path, len(data), err)
			}
		})
	}

	// Malformed archive must fail gracefully without panicking.
	corrupt := filepath.Join(compatDir, "malformed", "corrupt_zip.cbz")
	if _, err := os.Stat(corrupt); err == nil {
		if _, err := mgr.Open(context.Background(), corrupt, "", func(string) bool { return true }); err == nil {
			t.Fatal("expected corrupt_zip.cbz to return error")
		}
	}
}
