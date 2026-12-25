package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTriageMoveCopyCollisionIncrementAndUndo(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "inbox")
	destDir := filepath.Join(root, "favorites")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}

	p1 := filepath.Join(srcDir, "shot.jpg")
	p2 := filepath.Join(srcDir, "raw.cr3")
	if err := os.WriteFile(p1, []byte("jpg-v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p2, []byte("cr3-data"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Pre-populate destDir with colliding "shot.jpg" to verify non-overwriting auto-increment!
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(destDir, "shot.jpg")
	if err := os.WriteFile(existing, []byte("keep-me"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Move batch with collision -> creates "shot (1).jpg" and "raw.cr3".
	rec, err := MoveOrCopyToFolder([]string{p1, p2, p1}, destDir, false)
	if err != nil {
		t.Fatalf("MoveOrCopyToFolder(move) failed: %v", err)
	}
	if len(rec.Items) != 2 || rec.CopyMode {
		t.Fatalf("unexpected move record: %+v", rec)
	}
	if filepath.Base(rec.Items[0].DstPath) != "shot (1).jpg" {
		t.Fatalf("expected auto-incremented 'shot (1).jpg', got %q", rec.Items[0].DstPath)
	}
	if data, err := os.ReadFile(existing); err != nil || string(data) != "keep-me" {
		t.Fatalf("pre-existing destination file was modified: data=%q err=%v", string(data), err)
	}
	if _, err := os.Stat(p1); !os.IsNotExist(err) {
		t.Fatalf("source %q should have been moved away", p1)
	}

	// Push to TriageUndoStack and undo via Ctrl+Z path.
	stack := NewTriageUndoStack(4)
	stack.Push(rec)
	popped, ok := stack.Pop()
	if !ok || stack.Len() != 0 {
		t.Fatalf("TriageUndoStack Pop failed: ok=%v len=%d", ok, stack.Len())
	}
	if err := UndoTriageBatch(popped); err != nil {
		t.Fatalf("UndoTriageBatch(move) failed: %v", err)
	}
	if data, err := os.ReadFile(p1); err != nil || string(data) != "jpg-v2" {
		t.Fatalf("undo did not restore %q: data=%q err=%v", p1, string(data), err)
	}
	if data, err := os.ReadFile(p2); err != nil || string(data) != "cr3-data" {
		t.Fatalf("undo did not restore %q: data=%q err=%v", p2, string(data), err)
	}
	if _, err := os.Stat(rec.Items[0].DstPath); !os.IsNotExist(err) {
		t.Fatalf("moved destination %q still exists after undo", rec.Items[0].DstPath)
	}

	// 2. Copy batch + Undo removes only the copies and preserves sources.
	copyRec, err := MoveOrCopyToFolder([]string{p1}, destDir, true)
	if err != nil {
		t.Fatalf("MoveOrCopyToFolder(copy) failed: %v", err)
	}
	if !copyRec.CopyMode || len(copyRec.Items) != 1 || filepath.Base(copyRec.Items[0].DstPath) != "shot (1).jpg" {
		t.Fatalf("unexpected copy record: %+v", copyRec)
	}
	if _, err := os.Stat(p1); err != nil {
		t.Fatalf("copy mode removed source %q", p1)
	}
	if err := UndoTriageBatch(copyRec); err != nil {
		t.Fatalf("UndoTriageBatch(copy) failed: %v", err)
	}
	if _, err := os.Stat(copyRec.Items[0].DstPath); !os.IsNotExist(err) {
		t.Fatalf("undo copy did not remove %q", copyRec.Items[0].DstPath)
	}
	if _, err := os.Stat(p1); err != nil {
		t.Fatalf("undo copy unexpectedly removed source %q", p1)
	}

	// 3. Direct test of cross-volume fallback helper (copy+fsync+remove).
	xvDst := filepath.Join(destDir, "crossvol.cr3")
	info, err := os.Stat(p2)
	if err != nil {
		t.Fatal(err)
	}
	if err := moveFileCrossVolume(p2, xvDst, info); err != nil {
		t.Fatalf("moveFileCrossVolume failed: %v", err)
	}
	if _, err := os.Stat(p2); !os.IsNotExist(err) {
		t.Fatalf("cross-volume move left source %q behind", p2)
	}
	if data, err := os.ReadFile(xvDst); err != nil || string(data) != "cr3-data" {
		t.Fatalf("cross-volume destination mismatch: data=%q err=%v", string(data), err)
	}
}
