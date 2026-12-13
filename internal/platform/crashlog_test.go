package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPromoteLeftoverRuntimeCrashesSkipsLivePID(t *testing.T) {
	dir := t.TempDir()
	liveName := fmt.Sprintf("crash-runtime-%d.log", os.Getpid())
	livePath := filepath.Join(dir, liveName)
	if err := os.WriteFile(livePath, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	deadEmpty := filepath.Join(dir, "crash-runtime-99999998.log")
	deadCrash := filepath.Join(dir, "crash-runtime-99999999.log")
	if err := os.WriteFile(deadEmpty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(deadCrash, []byte("fatal error: simulated crash\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	promoteLeftoverRuntimeCrashes(dir)

	if _, err := os.Stat(livePath); err != nil {
		t.Fatalf("live process runtime crash log was removed/moved: %v", err)
	}
	if _, err := os.Stat(deadEmpty); !os.IsNotExist(err) {
		t.Fatalf("dead process 0-byte runtime log should be removed, err=%v", err)
	}
	if _, err := os.Stat(deadCrash); !os.IsNotExist(err) {
		t.Fatalf("dead process non-empty runtime log should be promoted, err=%v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	promoted := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "crash-") && !strings.HasPrefix(e.Name(), "crash-runtime-") {
			promoted++
		}
	}
	if promoted != 1 {
		t.Fatalf("expected 1 promoted crash log, found %d", promoted)
	}
}
