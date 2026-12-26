//go:build windows

package platform

import (
	"path/filepath"
	"testing"
)

func TestInnoInstallerScopeAndPathGating(t *testing.T) {
	updDir := filepath.Join(t.TempDir(), "updates")
	if !isAicsiyUpdateInstallerPath(filepath.Join(updDir, "aicsiy-v1.3.0-windows-arm64-setup.exe"), updDir) {
		t.Fatal("expected aicsiy arm64 setup in updateDir to match")
	}
	if isAicsiyUpdateInstallerPath(filepath.Join(t.TempDir(), "aicsiy-v1.3.0-windows-arm64-setup.exe"), updDir) {
		t.Fatal("expected installer outside updateDir to be rejected")
	}
	if isAicsiyUpdateInstallerPath(filepath.Join(updDir, "other-setup.exe"), updDir) {
		t.Fatal("expected unrelated setup.exe to be rejected")
	}
	if got := resolveInnoScopeFromState(`C:\Program Files\aicsiy`, true, `C:\Program Files\aicsiy\`, true, `C:\Users\me\AppData\Local\Programs\aicsiy`); got != "/ALLUSERS" {
		t.Fatalf("expected /ALLUSERS when running from machine install dir, got %q", got)
	}
	if got := resolveInnoScopeFromState(`C:\Users\me\AppData\Local\Programs\aicsiy`, true, `C:\Program Files\aicsiy`, true, `C:\Users\me\AppData\Local\Programs\aicsiy\`); got != "/CURRENTUSER" {
		t.Fatalf("expected /CURRENTUSER when running from user install dir, got %q", got)
	}
	if got := resolveInnoScopeFromState(`D:\Other`, true, `C:\Program Files\aicsiy`, false, ""); got != "/ALLUSERS" {
		t.Fatalf("expected /ALLUSERS fallback for sole HKLM entry, got %q", got)
	}
	if got := resolveInnoScopeFromState(`D:\Other`, false, "", true, `C:\Users\me\AppData\Local\Programs\aicsiy`); got != "/CURRENTUSER" {
		t.Fatalf("expected /CURRENTUSER fallback for sole HKCU entry, got %q", got)
	}
	if got := resolveInnoScopeFromState(`D:\Other`, false, "", false, ""); got != "" {
		t.Fatalf("expected empty scope when uninstalled, got %q", got)
	}
}
