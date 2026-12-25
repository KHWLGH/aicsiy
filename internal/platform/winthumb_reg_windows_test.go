//go:build windows

package platform

import (
	"fmt"
	"os"
	"os/exec"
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

	// Simulate a live third-party thumbnail handler on .psd, a dead MysticThumbs CLSID on .dds,
	// and a stale CLSID pointing to a missing DLL on .tga.
	thirdPartyCLSID := "{AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE}"
	thirdPartyDLL := filepath.Join(t.TempDir(), "third-party-thumb.dll")
	if err := os.WriteFile(thirdPartyDLL, []byte("MZ"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := regSetString(hkeyCurrentUser, baseKey+`\CLSID\`+thirdPartyCLSID+`\InprocServer32`, "", thirdPartyDLL); err != nil {
		t.Fatal(err)
	}
	psdKey := baseKey + `\.psd\ShellEx\` + ShellThumbHandlerIID
	if err := regSetString(hkeyCurrentUser, psdKey, "", thirdPartyCLSID); err != nil {
		t.Fatal(err)
	}
	deadCLSID := "{68C300AC-2314-4992-99E3-957A9F6C6D79}"
	ddsKey := baseKey + `\.dds\ShellEx\` + ShellThumbHandlerIID
	if err := regSetString(hkeyCurrentUser, ddsKey, "", deadCLSID); err != nil {
		t.Fatal(err)
	}
	missingDLLCLSID := "{BBBBBBBB-CCCC-DDDD-EEEE-FFFFFFFFFFFF}"
	if err := regSetString(hkeyCurrentUser, baseKey+`\CLSID\`+missingDLLCLSID+`\InprocServer32`, "", filepath.Join(t.TempDir(), "deleted.dll")); err != nil {
		t.Fatal(err)
	}
	tgaKey := baseKey + `\.tga\ShellEx\` + ShellThumbHandlerIID
	if err := regSetString(hkeyCurrentUser, tgaKey, "", missingDLLCLSID); err != nil {
		t.Fatal(err)
	}

	hasExt := func(ext string) bool {
		return existingExternalThumbHandler(hkeyCurrentUser, baseKey, ext)
	}
	// Simulate system WIC / Store extensions installed for .jxl, .webp, .heic, .avif.
	if err := registerShellThumbAt(baseKey, fakeDLL, hasExt, func(string) bool { return true }); err != nil {
		t.Fatalf("registerShellThumbAt failed: %v", err)
	}
	if !isShellThumbRegisteredAt(baseKey, fakeDLL) {
		t.Fatal("expected isShellThumbRegisteredAt=true after registration")
	}
	if isShellThumbRegisteredAt(baseKey, filepath.Join(t.TempDir(), "other.dll")) {
		t.Fatal("expected isShellThumbRegisteredAt=false when DLL path mismatches")
	}

	// Live third-party .psd handler must NOT be clobbered.
	if got, ok := regQueryString(hkeyCurrentUser, psdKey, ""); !ok || got != thirdPartyCLSID {
		t.Fatalf(".psd handler was clobbered: got=%q ok=%v", got, ok)
	}
	// System/Store handlers simulated -> .jxl/.webp/.heic/.avif must NOT be registered or overwritten.
	for _, optExt := range []string{".jxl", ".webp", ".heic", ".avif"} {
		optKey := baseKey + `\` + optExt + `\ShellEx\` + ShellThumbHandlerIID
		if got, ok := regQueryString(hkeyCurrentUser, optKey, ""); ok && got != "" {
			t.Fatalf("%s should be skipped when system/Store handler exists, got=%q", optExt, got)
		}
	}
	// Dead/missing external handlers on .dds/.tga and unowned core extensions must point to ShellThumbCLSID
	// and receive PerceivedType=image.
	for _, ext := range []string{".exr", ".dds", ".tga", ".qoi", ".kra", ".svg"} {
		k := baseKey + `\` + ext + `\ShellEx\` + ShellThumbHandlerIID
		got, ok := regQueryString(hkeyCurrentUser, k, "")
		if !ok || !strings.EqualFold(got, ShellThumbCLSID) {
			t.Fatalf("%s handler mismatch: got=%q ok=%v", ext, got, ok)
		}
		if pt, okPT := regQueryString(hkeyCurrentUser, baseKey+`\`+ext, "PerceivedType"); !okPT || pt != "image" {
			t.Fatalf("%s PerceivedType mismatch: got=%q ok=%v", ext, pt, okPT)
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

	// Idempotent re-register on Win10/LTSC (no system/Store handlers for .jxl/.webp/.heic/.avif)
	// registers optional formats on demand while still skipping formats that have system handlers.
	if err := registerShellThumbAt(baseKey, fakeDLL, hasExt, func(ext string) bool { return ext == ".heic" }); err != nil {
		t.Fatalf("partial optional registerShellThumbAt failed: %v", err)
	}
	if got, ok := regQueryString(hkeyCurrentUser, baseKey+`\.heic\ShellEx\`+ShellThumbHandlerIID, ""); ok && got != "" {
		t.Fatalf("expected .heic to stay skipped when system handler present, got=%q", got)
	}
	for _, optExt := range []string{".jxl", ".webp", ".avif"} {
		k := baseKey + `\` + optExt + `\ShellEx\` + ShellThumbHandlerIID
		if got, ok := regQueryString(hkeyCurrentUser, k, ""); !ok || !strings.EqualFold(got, ShellThumbCLSID) {
			t.Fatalf("expected %s to register when system handler absent, got=%q ok=%v", optExt, got, ok)
		}
	}

	// Register all optional formats when none exist on system (clean Win10/LTSC).
	if err := registerShellThumbAt(baseKey, fakeDLL, hasExt, func(string) bool { return false }); err != nil {
		t.Fatalf("full optional registerShellThumbAt failed: %v", err)
	}
	for _, optExt := range []string{".jxl", ".webp", ".heic", ".avif"} {
		k := baseKey + `\` + optExt + `\ShellEx\` + ShellThumbHandlerIID
		if got, ok := regQueryString(hkeyCurrentUser, k, ""); !ok || !strings.EqualFold(got, ShellThumbCLSID) {
			t.Fatalf("expected %s to register when system handler absent, got=%q ok=%v", optExt, got, ok)
		}
	}

	// Preserve sibling (Default)/PerceivedType values on extension keys during unregister.
	exrKey := baseKey + `\.exr`
	if err := regSetString(hkeyCurrentUser, exrKey, "PerceivedType", "image"); err != nil {
		t.Fatal(err)
	}
	if err := regSetString(hkeyCurrentUser, exrKey, "", "CustomEXR.ProgID"); err != nil {
		t.Fatal(err)
	}

	// Unregister removes only owned entries and leaves third-party .psd intact.
	if err := unregisterShellThumbAt(baseKey); err != nil {
		t.Fatalf("unregisterShellThumbAt failed: %v", err)
	}
	if isShellThumbRegisteredAt(baseKey, fakeDLL) {
		t.Fatal("expected isShellThumbRegisteredAt=false after unregister")
	}
	if got, ok := regQueryString(hkeyCurrentUser, exrKey, "PerceivedType"); !ok || got != "image" {
		t.Fatalf("unregister wiped .exr PerceivedType: got=%q ok=%v", got, ok)
	}
	if got, ok := regQueryString(hkeyCurrentUser, exrKey, ""); !ok || got != "CustomEXR.ProgID" {
		t.Fatalf("unregister wiped .exr default ProgID: got=%q ok=%v", got, ok)
	}
	if got, ok := regQueryString(hkeyCurrentUser, psdKey, ""); !ok || got != thirdPartyCLSID {
		t.Fatalf("unregister touched third-party .psd handler: got=%q ok=%v", got, ok)
	}
	for _, ext := range []string{".exr", ".dds", ".tga", ".qoi", ".kra", ".svg", ".jxl", ".webp", ".heic", ".avif"} {
		k := baseKey + `\` + ext + `\ShellEx\` + ShellThumbHandlerIID
		if got, ok := regQueryString(hkeyCurrentUser, k, ""); ok && got != "" {
			t.Fatalf("unregister left %s handler: %q", ext, got)
		}
	}
}

func TestRegQueryStringExpandsRegExpandSZ(t *testing.T) {
	t.Setenv("AICSIY_REG_TEST_DIR", `C:\AicsiyExpandTest`)
	baseKey := fmt.Sprintf(`Software\aicsiy_test_expand_%d`, os.Getpid())
	t.Cleanup(func() {
		if p, err := syscall.UTF16PtrFromString(baseKey); err == nil {
			procRegDeleteTreeW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(p)))
		}
	})
	subPtr, err := syscall.UTF16PtrFromString(baseKey)
	if err != nil {
		t.Fatal(err)
	}
	var hKey uintptr
	var disp uint32
	if r0, _, _ := procRegCreateKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(subPtr)), 0, 0, 0, keySetValue, 0, uintptr(unsafe.Pointer(&hKey)), uintptr(unsafe.Pointer(&disp))); r0 != 0 {
		t.Fatalf("RegCreateKeyExW failed: %d", r0)
	}
	defer procRegCloseKey.Call(hKey)
	raw, _ := syscall.UTF16FromString(`%AICSIY_REG_TEST_DIR%\aicsiy-thumb.dll`)
	if r1, _, _ := procRegSetValueExW.Call(hKey, 0, 0, regExpandSz, uintptr(unsafe.Pointer(&raw[0])), uintptr(len(raw)*2)); r1 != 0 {
		t.Fatalf("RegSetValueExW failed: %d", r1)
	}
	got, ok := regQueryString(hkeyCurrentUser, baseKey, "")
	want := `C:\AicsiyExpandTest\aicsiy-thumb.dll`
	if !ok || got != want {
		t.Fatalf("regQueryString REG_EXPAND_SZ: got=%q ok=%v, want=%q", got, ok, want)
	}
}

func TestGrantAppContainerReadExec(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "aicsiy-thumb.dll")
	if err := os.WriteFile(tmp, []byte("MZ"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := grantAppContainerReadExec(tmp); err != nil {
		t.Fatalf("grantAppContainerReadExec failed: %v", err)
	}
	out, err := exec.Command("icacls", tmp).CombinedOutput()
	if err != nil {
		t.Fatalf("icacls failed: %v (%s)", err, string(out))
	}
	s := string(out)
	if !strings.Contains(s, "ALL APPLICATION PACKAGES") && !strings.Contains(s, "S-1-15-2-1") {
		t.Fatalf("expected ALL APPLICATION PACKAGES ACE in icacls output:\n%s", s)
	}
	if !strings.Contains(s, "(RX)") {
		t.Fatalf("expected (RX) permission in icacls output:\n%s", s)
	}
}

func TestWin11JXLEmptyWICStubDetection(t *testing.T) {
	if isRegisteredCOMCLSIDLive("{68C300AC-2314-4992-99E3-957A9F6C6D79}") {
		t.Fatal("expected dead MysticThumbs CLSID to report not live")
	}
	if canInstantiateWICDecoder("{00000000-0000-0000-0000-000000000000}") {
		t.Fatal("expected zero CLSID WIC decoder not to instantiate")
	}
	// Single-pass IWICImagingFactory probe detects built-in .png and installed Store codecs without redundant COM activation.
	probed, ok := probeLiveWICDecoderExts([]string{".png", ".aicsiy_nonexistent_ext", ".jxl", ".webp", ".heic", ".avif"})
	if !ok {
		t.Fatal("probeLiveWICDecoderExts failed to initialize IWICImagingFactory")
	}
	if !probed[".png"] {
		t.Fatal("expected IWICImagingFactory to detect built-in .png decoder")
	}
	if probed[".aicsiy_nonexistent_ext"] {
		t.Fatal("expected bogus extension not to match WIC decoder")
	}
	t.Logf("live WIC decoders: .jxl=%v .webp=%v .heic=%v .avif=%v",
		probed[".jxl"], probed[".webp"], probed[".heic"], probed[".avif"])
}
