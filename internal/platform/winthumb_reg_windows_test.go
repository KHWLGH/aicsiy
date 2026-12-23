//go:build windows

package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

func TestShellThumbRegistrySafeLifecycle(t *testing.T) {
	baseKey := fmt.Sprintf(`Software\aicsiy_test_shellthumb_%d`, os.Getpid())
	t.Cleanup(func() {
		if p, err := syscall.UTF16PtrFromString(baseKey); err == nil {
			procRegDeleteTreeW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(p)))
		}
	})

	fakeDLL := filepath.Join(t.TempDir(), "aicsiy-thumb.dll")
	if err := os.WriteFile(fakeDLL, []byte("MZ"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Simulate an existing third-party thumbnail handler on .psd and a system JXL handler.
	thirdPartyCLSID := "{AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE}"
	psdKey := baseKey + `\.psd\ShellEx\` + ShellThumbHandlerIID
	if err := regSetString(hkeyCurrentUser, psdKey, "", thirdPartyCLSID); err != nil {
		t.Fatal(err)
	}

	hasExt := func(ext string) bool {
		return existingExternalThumbHandler(hkeyCurrentUser, baseKey, ext)
	}
	if err := registerShellThumbAt(baseKey, fakeDLL, hasExt, func() bool { return true }); err != nil {
		t.Fatalf("registerShellThumbAt failed: %v", err)
	}
	if !isShellThumbRegisteredAt(baseKey) {
		t.Fatal("expected isShellThumbRegisteredAt=true after registration")
	}

	// Third-party .psd handler must NOT be clobbered.
	if got, ok := regQueryString(hkeyCurrentUser, psdKey, ""); !ok || got != thirdPartyCLSID {
		t.Fatalf(".psd handler was clobbered: got=%q ok=%v", got, ok)
	}
	// System JXL handler simulated -> .jxl must NOT be registered.
	jxlKey := baseKey + `\.jxl\ShellEx\` + ShellThumbHandlerIID
	if got, ok := regQueryString(hkeyCurrentUser, jxlKey, ""); ok && got != "" {
		t.Fatalf(".jxl should be skipped when system JXL handler exists, got=%q", got)
	}
	// Core unowned extensions must point to ShellThumbCLSID.
	for _, ext := range []string{".exr", ".dds", ".tga", ".qoi", ".kra", ".svg"} {
		k := baseKey + `\` + ext + `\ShellEx\` + ShellThumbHandlerIID
		got, ok := regQueryString(hkeyCurrentUser, k, "")
		if !ok || !strings.EqualFold(got, ShellThumbCLSID) {
			t.Fatalf("%s handler mismatch: got=%q ok=%v", ext, got, ok)
		}
	}
	// ThreadingModel must be Apartment and DisableProcessIsolation must NOT be set.
	srvKey := baseKey + `\CLSID\` + ShellThumbCLSID + `\InprocServer32`
	if tm, ok := regQueryString(hkeyCurrentUser, srvKey, "ThreadingModel"); !ok || tm != "Apartment" {
		t.Fatalf("ThreadingModel=%q ok=%v", tm, ok)
	}
	if _, hasDisable := regQueryString(hkeyCurrentUser, baseKey+`\CLSID\`+ShellThumbCLSID, "DisableProcessIsolation"); hasDisable {
		t.Fatal("DisableProcessIsolation must not be set (keep dllhost.exe isolation)")
	}

	// Idempotent re-register with no system JXL handler registers .jxl cleanly.
	if err := registerShellThumbAt(baseKey, fakeDLL, hasExt, func() bool { return false }); err != nil {
		t.Fatalf("second registerShellThumbAt failed: %v", err)
	}
	if got, ok := regQueryString(hkeyCurrentUser, jxlKey, ""); !ok || !strings.EqualFold(got, ShellThumbCLSID) {
		t.Fatalf("expected .jxl to register when system handler absent, got=%q ok=%v", got, ok)
	}

	// Unregister removes only owned entries and leaves third-party .psd intact.
	if err := unregisterShellThumbAt(baseKey); err != nil {
		t.Fatalf("unregisterShellThumbAt failed: %v", err)
	}
	if isShellThumbRegisteredAt(baseKey) {
		t.Fatal("expected isShellThumbRegisteredAt=false after unregister")
	}
	if got, ok := regQueryString(hkeyCurrentUser, psdKey, ""); !ok || got != thirdPartyCLSID {
		t.Fatalf("unregister touched third-party .psd handler: got=%q ok=%v", got, ok)
	}
	for _, ext := range []string{".exr", ".dds", ".tga", ".qoi", ".kra", ".svg", ".jxl"} {
		k := baseKey + `\` + ext + `\ShellEx\` + ShellThumbHandlerIID
		if got, ok := regQueryString(hkeyCurrentUser, k, ""); ok && got != "" {
			t.Fatalf("unregister left %s handler: %q", ext, got)
		}
	}
}
