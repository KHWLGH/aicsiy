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
