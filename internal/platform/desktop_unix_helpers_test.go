package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateExternalHTTPSURL(t *testing.T) {
	if got, err := validateExternalHTTPSURL("https://github.com/KHWLGH/aicsiy/releases"); err != nil || got != "https://github.com/KHWLGH/aicsiy/releases" {
		t.Fatalf("unexpected result: %q, %v", got, err)
	}
	for _, bad := range []string{
		"",
		"http://example.com",
		"file:///etc/passwd",
		"javascript:alert(1)",
		"https://",
		"https://example.com/a\nb",
		"https://example.com/a b",
	} {
		if _, err := validateExternalHTTPSURL(bad); err == nil {
			t.Errorf("expected error for invalid URL %q", bad)
		}
	}
}

func TestValidatePrinterName(t *testing.T) {
	if got, err := validatePrinterName(""); err != nil || got != "" {
		t.Fatalf("empty printer should pass: %q, %v", got, err)
	}
	if got, err := validatePrinterName("  HP_LaserJet_Pro  "); err != nil || got != "HP_LaserJet_Pro" {
		t.Fatalf("valid printer failed: %q, %v", got, err)
	}
	for _, bad := range []string{"-o", "--help", "-d", "PRINTER\nEVIL", "A\x00B"} {
		if _, err := validatePrinterName(bad); err == nil {
			t.Errorf("expected error for printer %q", bad)
		}
	}
}

func TestFilePathToURIAndKDEEscape(t *testing.T) {
	got := filePathToURI("/home/user/My Photos/图片 100% #1?.png")
	wantPrefix := "file:///home/user/My%20Photos/"
	if !strings.HasPrefix(got, wantPrefix) || !strings.Contains(got, "%25") || !strings.Contains(got, "%23") || !strings.Contains(got, "%3F") {
		t.Fatalf("unexpected file URI: %q", got)
	}
	script := kdeWallpaperScript(`/tmp/a"b\c.png`)
	if !strings.Contains(script, `writeConfig("Image", "file:///tmp/a%22b%5Cc.png")`) {
		t.Fatalf("expected JSON/URI escaped KDE script, got: %s", script)
	}
}

func TestParseXRandrMonitors(t *testing.T) {
	sample := `Screen 0: minimum 320 x 200, current 4480 x 1440, maximum 16384 x 16384
HDMI-1 connected 1920x1080+2560+180 (normal left inverted right x axis y axis) 527mm x 296mm
DP-1 connected primary 2560x1440+0+0 (normal left inverted right x axis y axis) 597mm x 336mm
DP-2 disconnected (normal left inverted right x axis y axis)
`
	mons := parseXRandrMonitors(sample)
	if len(mons) != 2 {
		t.Fatalf("got %d monitors, want 2: %+v", len(mons), mons)
	}
	if !mons[0].Primary || mons[0].ID != "DP-1" || mons[0].Index != 1 || mons[0].Width != 2560 || mons[0].Height != 1440 || !mons[0].Current {
		t.Fatalf("unexpected primary monitor: %+v", mons[0])
	}
	if mons[1].Primary || mons[1].ID != "HDMI-1" || mons[1].Index != 2 || mons[1].Left != 2560 || mons[1].Top != 180 {
		t.Fatalf("unexpected secondary monitor: %+v", mons[1])
	}
	if got := parseXRandrMonitors("no connected displays"); got != nil {
		t.Fatalf("expected nil for empty output, got %+v", got)
	}
}

func TestParseXFCEWallpaperProps(t *testing.T) {
	sample := `
/backdrop/screen0/monitorDP-1/workspace0/last-image
/backdrop/screen0/monitorDP-1/workspace0/image-style
/backdrop/screen0/monitorHDMI-1/workspace0/last-image
`
	matched := parseXFCEWallpaperProps(sample, "HDMI-1")
	if len(matched) != 1 || matched[0] != "/backdrop/screen0/monitorHDMI-1/workspace0/last-image" {
		t.Fatalf("unexpected HDMI-1 match: %v", matched)
	}
	all := parseXFCEWallpaperProps(sample, "")
	if len(all) != 2 {
		t.Fatalf("expected 2 properties for empty monitorID, got %v", all)
	}
}

func TestSystemDarkParsers(t *testing.T) {
	if !parseMacOSInterfaceStyle("Dark\n") || parseMacOSInterfaceStyle("") {
		t.Fatal("parseMacOSInterfaceStyle failed")
	}
	if dark, ok := parsePortalColorScheme("(<uint32 1>,)"); !ok || !dark {
		t.Fatalf("gdbus dark failed: dark=%v ok=%v", dark, ok)
	}
	if dark, ok := parsePortalColorScheme("method return ...\n   variant       uint32 2\n"); !ok || dark {
		t.Fatalf("dbus-send light failed: dark=%v ok=%v", dark, ok)
	}
	if _, ok := parsePortalColorScheme("(<uint32 0>,)"); ok {
		t.Fatal("uint32 0 should be no preference")
	}
	if dark, ok := parseGnomeColorScheme("'prefer-dark'\n"); !ok || !dark {
		t.Fatal("gsettings prefer-dark failed")
	}
	if dark, ok := parseGnomeColorScheme("'prefer-light'"); !ok || dark {
		t.Fatal("gsettings prefer-light failed")
	}
	if dark, ok := parseGTKThemeDark("Adwaita:dark"); !ok || !dark {
		t.Fatal("GTK_THEME dark failed")
	}
	if dark, ok := parseGTKThemeDark("Yaru-light"); !ok || dark {
		t.Fatal("GTK_THEME light failed")
	}
}

func TestPickTesseractLangsAndSplitLines(t *testing.T) {
	if got := pickTesseractLangs("List of available languages (3):\nchi_sim\neng\nosd\n"); got != "chi_sim+eng" {
		t.Fatalf("got %q, want chi_sim+eng", got)
	}
	if got := pickTesseractLangs("List of available languages (2):\nchi_tra\neng\n"); got != "chi_tra+eng" {
		t.Fatalf("got %q, want chi_tra+eng", got)
	}
	if got := pickTesseractLangs("List of available languages (1):\neng\n"); got != "eng" {
		t.Fatalf("got %q, want eng", got)
	}
	if got := pickTesseractLangs("List of available languages (1):\njpn\n"); got != "jpn" {
		t.Fatalf("got %q, want jpn", got)
	}
	if got := pickTesseractLangs("List of available languages (1):\nosd\n"); got != "" {
		t.Fatalf("osd-only should return empty, got %q", got)
	}
	txt, lines := splitOCRLines("  HELLO \r\n\r\n  WORLD  \n")
	if txt != "HELLO\nWORLD" || len(lines) != 2 || lines[0] != "HELLO" || lines[1] != "WORLD" {
		t.Fatalf("splitOCRLines got txt=%q lines=%v", txt, lines)
	}
}

func TestLocalFSTypeHelpers(t *testing.T) {
	if !isLocalLinuxFSTypeMagic(0xEF53) { // ext4
		t.Fatal("ext4 should be local")
	}
	for _, remote := range []int64{0x6969, 0xff534d42, 0xfe534d42, 0x65735546, 0x01021997} {
		if isLocalLinuxFSTypeMagic(remote) {
			t.Errorf("magic 0x%x should be remote", remote)
		}
	}
	mountInfo := `
24 1 8:2 / / rw,relatime shared:1 - ext4 /dev/sda2 rw
42 24 0:39 / /mnt/My\040NAS rw,relatime - cifs //server/share rw
55 24 0:45 / /mnt/ssh rw,nosuid,nodev - fuse.sshfs user@host:/data rw
60 24 8:17 / /mnt/win rw,relatime - fuseblk /dev/sdb1 rw
`
	if fs, ok := longestMountFSType(mountInfo, "/mnt/My NAS/pics/a.jpg"); !ok || fs != "cifs" || isLocalLinuxMountFSType(fs) {
		t.Fatalf("expected cifs remote mount, got fs=%q ok=%v", fs, ok)
	}
	if fs, ok := longestMountFSType(mountInfo, "/mnt/ssh/img.png"); !ok || fs != "fuse.sshfs" || isLocalLinuxMountFSType(fs) {
		t.Fatalf("expected fuse.sshfs remote mount, got fs=%q ok=%v", fs, ok)
	}
	if fs, ok := longestMountFSType(mountInfo, "/mnt/win/img.png"); !ok || fs != "fuseblk" || !isLocalLinuxMountFSType(fs) {
		t.Fatalf("expected fuseblk local mount, got fs=%q ok=%v", fs, ok)
	}
	if !isLocalDarwinFSType("apfs") || isLocalDarwinFSType("smbfs") || isLocalDarwinFSType("nfs") || isLocalDarwinFSType("afpfs") {
		t.Fatal("isLocalDarwinFSType classification failed")
	}
}

func TestICloudPlaceholderAndMacAppBundle(t *testing.T) {
	if !isICloudPlaceholderPath("/Users/a/Desktop/.IMG_001.JPG.icloud") {
		t.Fatal("expected .icloud placeholder detection")
	}
	if isICloudPlaceholderPath("/Users/a/Desktop/IMG_001.JPG") || isICloudPlaceholderPath(".icloud") {
		t.Fatal("false positive on non-placeholder")
	}
	if bundle, ok := findMacAppBundle("/Applications/aicsiy.app/Contents/MacOS/aicsiy"); !ok || !strings.HasSuffix(strings.ReplaceAll(bundle, `\`, "/"), "/Applications/aicsiy.app") {
		t.Fatalf("unexpected macOS bundle: %q, %v", bundle, ok)
	}
	if _, ok := findMacAppBundle("/usr/local/bin/aicsiy"); ok {
		t.Fatal("bare binary must not match .app bundle")
	}
}

func TestLinuxDesktopEntryRoundTrip(t *testing.T) {
	for _, exe := range []string{
		"/usr/bin/aicsiy",
		`/home/alice/My Apps/aicsiy 100% "pro" $1`,
	} {
		entry := formatLinuxDesktopEntry(exe)
		if !strings.Contains(entry, "StartupWMClass=aicsiy\n") || !strings.Contains(entry, "image/jxl;") {
			t.Fatalf("desktop entry missing expected fields:\n%s", entry)
		}
		parsed := parseDesktopExecPath(entry)
		if parsed != exe {
			t.Fatalf("round-trip Exec mismatch: got %q, want %q\nentry:\n%s", parsed, exe, entry)
		}
	}
}

func TestResolveLinuxExecutablePath(t *testing.T) {
	dir := t.TempDir()
	appImg := filepath.Join(dir, "aicsiy.AppImage")
	if err := os.WriteFile(appImg, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	const fallbackExe = "/tmp/.mount_abc/usr/bin/aicsiy"
	if got := resolveLinuxExecutablePath(appImg, fallbackExe); got != appImg {
		t.Fatalf("expected AppImage path %q, got %q", appImg, got)
	}
	if got := resolveLinuxExecutablePath(dir, fallbackExe); got != fallbackExe {
		t.Fatalf("directory $APPIMAGE must fall back to exe, got %q", got)
	}
	if got := resolveLinuxExecutablePath("relative.AppImage", fallbackExe); got != fallbackExe {
		t.Fatalf("relative $APPIMAGE must fall back to exe, got %q", got)
	}
	if got := resolveLinuxExecutablePath(filepath.Join(dir, "missing.AppImage"), fallbackExe); got != fallbackExe {
		t.Fatalf("missing $APPIMAGE must fall back to exe, got %q", got)
	}
	if got := resolveLinuxExecutablePath("", fallbackExe); got != fallbackExe {
		t.Fatalf("empty $APPIMAGE must fall back to exe, got %q", got)
	}
}
