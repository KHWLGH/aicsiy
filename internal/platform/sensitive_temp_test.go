package platform

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestSensitiveTempFileZeroOverwriteAndCleanup(t *testing.T) {
	dir := t.TempDir()

	// 1. Direct overwriteFileWithZeros verification: confirms every byte on disk is zeroed before removal.
	wipeTarget := filepath.Join(dir, "secret_wipe.png")
	secret := bytes.Repeat([]byte("TOP-SECRET-CLIPBOARD-PNG-BYTES"), 128)
	if err := os.WriteFile(wipeTarget, secret, 0o600); err != nil {
		t.Fatal(err)
	}
	overwriteFileWithZeros(wipeTarget)
	afterWipe, err := os.ReadFile(wipeTarget)
	if err != nil {
		t.Fatalf("ReadFile after overwriteFileWithZeros: %v", err)
	}
	if len(afterWipe) != len(secret) {
		t.Fatalf("size mismatch after wipe: got %d, want %d", len(afterWipe), len(secret))
	}
	for i, b := range afterWipe {
		if b != 0 {
			t.Fatalf("non-zero byte %#x remained at offset %d", b, i)
		}
	}

	// 2. End-to-end RegisterSensitiveTempFile + CleanupSensitiveTempFiles lifecycle.
	p1 := filepath.Join(dir, "enc_clip_1.png")
	p2 := filepath.Join(dir, "enc_clip_2.png")
	if err := os.WriteFile(p1, []byte("secret-png-1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p2, []byte("secret-png-2"), 0o600); err != nil {
		t.Fatal(err)
	}
	subDir := filepath.Join(dir, "keepdir")
	if err := os.MkdirAll(subDir, 0o700); err != nil {
		t.Fatal(err)
	}

	RegisterSensitiveTempFile("")
	RegisterSensitiveTempFile("   ")
	RegisterSensitiveTempFile(p1)
	RegisterSensitiveTempFile(p1) // duplicate registration
	RegisterSensitiveTempFile(p2)
	RegisterSensitiveTempFile(filepath.Join(dir, "already_missing.png"))
	RegisterSensitiveTempFile(subDir) // directories must never be deleted

	CleanupSensitiveTempFiles()
	// Idempotent second call must be safe.
	CleanupSensitiveTempFiles()

	if _, err := os.Stat(p1); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be deleted, err=%v", p1, err)
	}
	if _, err := os.Stat(p2); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be deleted, err=%v", p2, err)
	}
	if _, err := os.Stat(subDir); err != nil {
		t.Fatalf("expected directory %s to remain untouched, err=%v", subDir, err)
	}
}
