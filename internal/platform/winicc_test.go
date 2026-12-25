package platform

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func makeMinimalValidICC(tag byte) []byte {
	raw := make([]byte, 160)
	copy(raw[16:20], "RGB ")
	copy(raw[20:24], "XYZ ")
	copy(raw[36:40], "acsp")
	raw[128] = tag
	return raw
}

func TestIsValidICCProfileAndFileCache(t *testing.T) {
	if isValidICCProfile(nil) || isValidICCProfile(make([]byte, 100)) {
		t.Fatal("expected short/nil ICC to be rejected")
	}
	badSig := make([]byte, 160)
	if isValidICCProfile(badSig) {
		t.Fatal("expected missing acsp signature to be rejected")
	}

	valid1 := makeMinimalValidICC(0x11)
	if !isValidICCProfile(valid1) {
		t.Fatal("expected minimal acsp ICC to be accepted")
	}

	dir := t.TempDir()
	p := filepath.Join(dir, "monitor.icc")
	if err := os.WriteFile(p, valid1, 0o600); err != nil {
		t.Fatal(err)
	}
	got1 := readICCProfileFileCached(p)
	if len(got1) != len(valid1) || got1[128] != 0x11 {
		t.Fatalf("unexpected cached ICC read: len=%d", len(got1))
	}
	// Cache hit returns identical slice.
	got1Again := readICCProfileFileCached(p)
	if len(got1Again) != len(valid1) || got1Again[128] != 0x11 {
		t.Fatalf("cache hit mismatch: len=%d", len(got1Again))
	}

	// Updating file size/mtime refreshes cache cleanly.
	valid2 := append(makeMinimalValidICC(0x22), 0x00, 0x00, 0x00, 0x00)
	if err := os.WriteFile(p, valid2, 0o600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(p, future, future)
	got2 := readICCProfileFileCached(p)
	if len(got2) != len(valid2) || got2[128] != 0x22 {
		t.Fatalf("expected refreshed ICC bytes, got len=%d tag=%#x", len(got2), got2[128])
	}

	if readICCProfileFileCached(filepath.Join(dir, "missing.icc")) != nil {
		t.Fatal("expected nil for missing ICC file")
	}
}

func TestParseColormgrDisplayProfilePath(t *testing.T) {
	sample := `
Object Path:   /org/freedesktop/ColorManager/devices/xrandr_HDMI_1
Owner:         root
Enabled:       No
Profile 1:     icc-disabled
               Filename:      /usr/share/color/icc/disabled.icc

Object Path:   /org/freedesktop/ColorManager/devices/xrandr_eDP_1
Owner:         user
Enabled:       Yes
Profile 1:     icc-active
               Profile Id:    icc-active
               Title:         Calibrated Display P3
               Filename:      /home/user/.local/share/icc/edp1-p3.icc
`
	if got := parseColormgrDisplayProfilePath(sample); got != "/home/user/.local/share/icc/edp1-p3.icc" {
		t.Fatalf("parseColormgrDisplayProfilePath = %q, want /home/user/.local/share/icc/edp1-p3.icc", got)
	}
	if got := parseColormgrDisplayProfilePath("Object Path: /x\nEnabled: Yes\nFilename: (none)\n"); got != "" {
		t.Fatalf("expected empty for (none), got %q", got)
	}
}
