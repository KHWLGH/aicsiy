package platform

import (
	"os"
	"strings"
	"testing"
)

func TestCrashReportCreation(t *testing.T) {
	p := WriteCrashReport("synthetic panic test", "0.1.0-test")
	if p == "" {
		t.Fatal("WriteCrashReport returned empty path")
	}
	defer os.Remove(p)
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read crash report: %v", err)
	}
	txt := string(raw)
	if !strings.Contains(txt, "synthetic panic test") || !strings.Contains(txt, "0.1.0-test") {
		t.Fatalf("unexpected crash report content:\n%s", txt)
	}
}

func TestResolveAppDataDirPortableAndStandard(t *testing.T) {
	userCfg := t.TempDir()
	stdExeDir := t.TempDir()

	// Standard install: no portable.txt or settings.json beside executable -> <userCfg>/aicsiy
	dir, portable := resolveAppDataDir(stdExeDir, userCfg)
	if portable {
		t.Fatalf("expected portable=false for clean exe dir, got dir=%q", dir)
	}
	if !strings.HasSuffix(dir, "aicsiy") || !strings.HasPrefix(dir, userCfg) {
		t.Fatalf("expected standard dir under %q, got %q", userCfg, dir)
	}

	// Portable via portable.txt marker -> exe dir directly
	portDir1 := t.TempDir()
	if err := os.WriteFile(portDir1+string(os.PathSeparator)+"portable.txt", []byte("portable"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir, portable = resolveAppDataDir(portDir1, userCfg)
	if !portable || dir != portDir1 {
		t.Fatalf("expected portable dir %q, got portable=%v dir=%q", portDir1, portable, dir)
	}

	// Portable via existing local settings.json beside executable -> exe dir directly
	portDir2 := t.TempDir()
	if err := os.WriteFile(portDir2+string(os.PathSeparator)+"settings.json", []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir, portable = resolveAppDataDir(portDir2, userCfg)
	if !portable || dir != portDir2 {
		t.Fatalf("expected settings.json portable dir %q, got portable=%v dir=%q", portDir2, portable, dir)
	}
}
