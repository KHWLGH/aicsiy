package editor

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSaveOverwriteAtomicReadOnlyNoTempLeak(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows read-only overwrite refusal test")
	}
	dir := t.TempDir()
	dst := filepath.Join(dir, "locked.png")
	if err := os.WriteFile(dst, []byte("orig"), 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dst, 0o644) })

	if err := SaveOverwriteAtomic(dst, []byte("new-data")); err == nil {
		t.Fatal("expected SaveOverwriteAtomic to fail on Windows read-only target")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".aicsiy-export-") {
			t.Fatalf("leaked temp file after failed read-only overwrite: %s", e.Name())
		}
	}
}
