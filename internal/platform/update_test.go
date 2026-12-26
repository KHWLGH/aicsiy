package platform

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestCheckLatestReleaseWinHTTPAndEdgeCases(t *testing.T) {
	var gotUA, gotAccept string
	blockCh := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		gotAccept = r.Header.Get("Accept")
		switch r.URL.Path {
		case "/ok":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"tag_name":"v2.1.0","html_url":"https://github.com/KHWLGH/aicsiy/releases/tag/v2.1.0"}`))
		case "/non-https-url":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"tag_name":"v2.0.0","html_url":"http://insecure.example/rel"}`))
		case "/redirect":
			http.Redirect(w, r, "/ok", http.StatusFound)
		case "/bad-json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"tag_name":`))
		case "/missing-tag":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"tag_name":"   "}`))
		case "/403":
			w.WriteHeader(http.StatusForbidden)
		case "/500":
			w.WriteHeader(http.StatusInternalServerError)
		case "/404":
			w.WriteHeader(http.StatusNotFound)
		case "/oversized":
			w.Header().Set("Content-Type", "application/json")
			// Write >maxReleaseResponseBytes so the cap truncates the JSON before closing brace.
			_, _ = w.Write([]byte(`{"tag_name":"v9.9.9","name":"`))
			_, _ = w.Write(bytes.Repeat([]byte("a"), maxReleaseResponseBytes+64*1024))
			_, _ = w.Write([]byte(`"}`))
		case "/hang":
			select {
			case <-blockCh:
			case <-r.Context().Done():
			}
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	// Close blockCh before srv.Close() (LIFO) so canceled /hang WinHTTP goroutines finish promptly.
	defer close(blockCh)

	t.Run("200_ok_and_headers", func(t *testing.T) {
		info, err := checkLatestReleaseAt(context.Background(), srv.URL+"/ok", "v1.0.0")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !info.HasUpdate || info.CurrentVersion != "1.0.0" || info.LatestVersion != "2.1.0" || info.LatestTag != "v2.1.0" {
			t.Fatalf("unexpected UpdateInfo: %+v", info)
		}
		if info.ReleaseURL != "https://github.com/KHWLGH/aicsiy/releases/tag/v2.1.0" {
			t.Fatalf("unexpected ReleaseURL: %q", info.ReleaseURL)
		}
		if gotUA != "aicsiy/1.0.0" {
			t.Fatalf("User-Agent = %q, want %q", gotUA, "aicsiy/1.0.0")
		}
		if gotAccept != "application/vnd.github+json" {
			t.Fatalf("Accept = %q, want %q", gotAccept, "application/vnd.github+json")
		}
	})

	t.Run("non_https_release_url_sanitized", func(t *testing.T) {
		info, err := checkLatestReleaseAt(context.Background(), srv.URL+"/non-https-url", "1.0.0")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if info.ReleaseURL != ReleasesPageURL {
			t.Fatalf("expected fallback ReleaseURL %q, got %q", ReleasesPageURL, info.ReleaseURL)
		}
	})

	t.Run("redirect_followed", func(t *testing.T) {
		info, err := checkLatestReleaseAt(context.Background(), srv.URL+"/redirect", "1.0.0")
		if err != nil {
			t.Fatalf("redirect check failed: %v", err)
		}
		if !info.HasUpdate || info.LatestTag != "v2.1.0" {
			t.Fatalf("unexpected redirected UpdateInfo: %+v", info)
		}
	})

	t.Run("404_treated_up_to_date", func(t *testing.T) {
		info, err := checkLatestReleaseAt(context.Background(), srv.URL+"/404", "1.2.3")
		if err != nil {
			t.Fatalf("expected nil error on 404, got %v", err)
		}
		if info.HasUpdate || info.CurrentVersion != "1.2.3" || info.LatestTag != "v1.2.3" {
			t.Fatalf("unexpected 404 UpdateInfo: %+v", info)
		}
	})

	t.Run("non_200_errors", func(t *testing.T) {
		for _, tc := range []struct {
			path string
			want string
		}{
			{"/403", "HTTP 403"},
			{"/500", "HTTP 500"},
		} {
			_, err := checkLatestReleaseAt(context.Background(), srv.URL+tc.path, "1.0.0")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%s: expected error containing %q, got %v", tc.path, tc.want, err)
			}
		}
	})

	t.Run("malformed_json_and_missing_tag", func(t *testing.T) {
		if _, err := checkLatestReleaseAt(context.Background(), srv.URL+"/bad-json", "1.0.0"); err == nil {
			t.Fatal("expected error for malformed JSON")
		}
		if _, err := checkLatestReleaseAt(context.Background(), srv.URL+"/missing-tag", "1.0.0"); err == nil {
			t.Fatal("expected error for missing tag_name")
		}
	})

	t.Run("oversized_body_rejected_explicitly", func(t *testing.T) {
		_, _, err := httpGetUpdate(context.Background(), srv.URL+"/oversized", "aicsiy/1.0.0", "application/vnd.github+json", maxReleaseResponseBytes)
		if err == nil || !strings.Contains(err.Error(), "exceeds") {
			t.Fatalf("expected explicit byte-limit error from httpGetUpdate, got %v", err)
		}
		if _, err := checkLatestReleaseAt(context.Background(), srv.URL+"/oversized", "1.0.0"); err == nil || !strings.Contains(err.Error(), "exceeds") {
			t.Fatalf("expected explicit byte-limit error from checkLatestReleaseAt, got %v", err)
		}
	})

	t.Run("context_timeout", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err := checkLatestReleaseAt(ctx, srv.URL+"/hang", "1.0.0")
		elapsed := time.Since(start)
		if err == nil {
			t.Fatal("expected timeout error")
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected context.DeadlineExceeded, got %v", err)
		}
		if elapsed > 2*time.Second {
			t.Fatalf("timeout took too long: %v", elapsed)
		}
	})

	t.Run("context_cancel", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			time.Sleep(100 * time.Millisecond)
			cancel()
		}()
		start := time.Now()
		_, err := checkLatestReleaseAt(ctx, srv.URL+"/hang", "1.0.0")
		elapsed := time.Since(start)
		if err == nil {
			t.Fatal("expected cancel error")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if elapsed > 2*time.Second {
			t.Fatalf("cancel took too long: %v", elapsed)
		}
	})

	t.Run("already_canceled_context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := checkLatestReleaseAt(ctx, srv.URL+"/ok", "1.0.0")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	})

	t.Run("invalid_endpoints_rejected", func(t *testing.T) {
		for _, bad := range []string{
			"",
			"ftp://example.com/releases",
			"https://",
			"https://example.com:99999/ok",
			"https://user:pass@example.com/ok",
			"https://[::1/ok",
			"http://::1/ok",
		} {
			if _, err := checkLatestReleaseAt(context.Background(), bad, "1.0.0"); err == nil {
				t.Fatalf("expected error for invalid URL %q", bad)
			}
		}
	})

	t.Run("tls_untrusted_cert_rejected", func(t *testing.T) {
		tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"tag_name":"v2.0.0"}`))
		}))
		defer tlsSrv.Close()
		if _, err := checkLatestReleaseAt(context.Background(), tlsSrv.URL, "1.0.0"); err == nil {
			t.Fatal("expected TLS certificate verification error for self-signed server")
		}
	})
}

func TestReleasesListPrereleaseAssetSelectionAndDownload(t *testing.T) {
	payload := `[
		{"tag_name":"v2.0.0-draft","draft":true,"prerelease":true,"html_url":"https://github.com/KHWLGH/aicsiy/releases/tag/v2.0.0-draft"},
		{"tag_name":"v1.1.0","draft":false,"prerelease":false,"published_at":"2026-12-01T10:00:00Z","body":"Stable release","html_url":"https://github.com/KHWLGH/aicsiy/releases/tag/v1.1.0"},
		{"tag_name":"v1.2.0-beta.2","draft":false,"prerelease":true,"name":"aicsiy 1.2.0 Beta 2","published_at":"2026-12-10T10:00:00Z","body":"- Crisp icons\n- Better updater","html_url":"https://github.com/KHWLGH/aicsiy/releases/tag/v1.2.0-beta.2","assets":[
			{"name":"aicsiy.exe.sha256","size":64,"browser_download_url":"https://github.com/KHWLGH/aicsiy/releases/download/v1.2.0-beta.2/aicsiy.exe.sha256"},
			{"name":"aicsiy-windows-arm64.exe","size":16000000,"browser_download_url":"https://github.com/KHWLGH/aicsiy/releases/download/v1.2.0-beta.2/aicsiy-windows-arm64.exe"},
			{"name":"aicsiy.exe","size":17000000,"browser_download_url":"https://github.com/KHWLGH/aicsiy/releases/download/v1.2.0-beta.2/aicsiy.exe"}
		]}
	]`

	info, err := parseReleasesListJSON([]byte(payload), "1.0.0")
	if err != nil {
		t.Fatalf("parseReleasesListJSON failed: %v", err)
	}
	if !info.HasUpdate || info.LatestTag != "v1.2.0-beta.2" || !info.Prerelease || info.PublishedAt != "2026-12-10" {
		t.Fatalf("unexpected prerelease UpdateInfo: %+v", info)
	}
	if !strings.Contains(info.ReleaseNotes, "Crisp icons") {
		t.Fatalf("expected release notes parsed, got %q", info.ReleaseNotes)
	}

	// Explicit asset selection matrix
	var rels []githubReleasePayload
	if _, err := parseReleasesListJSON([]byte(payload), "1.0.0"); err != nil {
		t.Fatal(err)
	}
	_ = rels
	assets := []githubReleaseAsset{
		{Name: "update-windows-amd64.json", Size: 500, BrowserDownloadURL: "https://example.com/u.json"},
		{Name: "SHA256SUMS.txt", Size: 256, BrowserDownloadURL: "https://example.com/SHA256SUMS.txt"},
		{Name: "aicsiy-v1.2.0-windows-amd64-setup.exe", Size: 18000000, BrowserDownloadURL: "https://example.com/setup.exe"},
		{Name: "aicsiy.exe", Size: 17000000, BrowserDownloadURL: "https://example.com/aicsiy.exe"},
		{Name: "aicsiy-windows-arm64.exe", Size: 16000000, BrowserDownloadURL: "https://example.com/arm64.exe"},
		{Name: "aicsiy-http.exe", Size: 17000000, BrowserDownloadURL: "http://insecure.example.com/aicsiy.exe"},
	}
	name, url, size, portable := selectReleaseAssetForMode(assets, "windows", "amd64", true)
	if name != "aicsiy.exe" || url != "https://example.com/aicsiy.exe" || size != 17000000 || !portable {
		t.Fatalf("portable amd64 selection mismatch: name=%q url=%q size=%d portable=%v", name, url, size, portable)
	}
	instName, instURL, instSize, instPortable := selectReleaseAssetForMode(assets, "windows", "amd64", false)
	if instName != "aicsiy-v1.2.0-windows-amd64-setup.exe" || instURL != "https://example.com/setup.exe" || instSize != 18000000 || instPortable {
		t.Fatalf("installed amd64 selection mismatch: name=%q url=%q size=%d portable=%v", instName, instURL, instSize, instPortable)
	}
	nameArm, _, _, portableArm := selectReleaseAssetForMode(assets, "windows", "arm64", true)
	if nameArm != "aicsiy-windows-arm64.exe" || !portableArm {
		t.Fatalf("arm64 selection mismatch: name=%q portable=%v", nameArm, portableArm)
	}
	// Plain http:// asset URLs must be rejected.
	if n, _, _, _ := selectReleaseAssetForMode([]githubReleaseAsset{
		{Name: "aicsiy.exe", Size: 17000000, BrowserDownloadURL: "http://insecure.example.com/aicsiy.exe"},
	}, "windows", "amd64", true); n != "" {
		t.Fatalf("expected non-HTTPS asset URL to be rejected, got %q", n)
	}
	sumName, sumURL := selectChecksumAsset(assets, "aicsiy.exe")
	if sumName != "SHA256SUMS.txt" || sumURL != "https://example.com/SHA256SUMS.txt" {
		t.Fatalf("expected SHA256SUMS.txt checksum asset, got name=%q url=%q", sumName, sumURL)
	}

	// Streaming download with progress + redirect + SHA-256 verification + safe executable replacement
	fakePE := makeTestPEForArch(runtime.GOARCH)
	peHash := sha256.Sum256(fakePE)
	peHashHex := hex.EncodeToString(peHash[:])
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dl":
			http.Redirect(w, r, "/file", http.StatusFound)
		case "/file":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(fakePE)
		case "/truncated":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(fakePE[:512])
		case "/sums-ok":
			_, _ = fmt.Fprintf(w, "%s  aicsiy.exe\n", peHashHex)
		case "/sums-bad":
			_, _ = fmt.Fprintf(w, "%s  aicsiy.exe\n", strings.Repeat("0", 64))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	dst := filepath.Join(dir, "downloaded.exe")
	var lastDown, lastTotal int64
	if err := httpDownloadFile(context.Background(), srv.URL+"/dl", "aicsiy/1.0.0", dst, int64(len(fakePE)), 1024*1024, func(d, tot int64) {
		lastDown, lastTotal = d, tot
	}); err != nil {
		t.Fatalf("httpDownloadFile failed: %v", err)
	}
	if lastDown != int64(len(fakePE)) || lastTotal != int64(len(fakePE)) {
		t.Fatalf("expected final progress %d/%d, got %d/%d", len(fakePE), len(fakePE), lastDown, lastTotal)
	}

	// Truncated download against expected size must fail cleanly.
	if err := httpDownloadFile(context.Background(), srv.URL+"/truncated", "aicsiy/1.0.0", filepath.Join(dir, "trunc.exe"), int64(len(fakePE)), 1024*1024, nil); err == nil {
		t.Fatal("expected truncated download to fail completeness check")
	}

	// Production DownloadReleaseAsset refuses plain HTTP URLs.
	if _, err := DownloadReleaseAsset(context.Background(), UpdateInfo{AssetName: "aicsiy.exe", AssetURL: srv.URL + "/file"}, "1.0.0", nil); err == nil {
		t.Fatal("expected DownloadReleaseAsset to reject non-HTTPS URL")
	}

	// End-to-end SHA-256 verification succeeds on matching hash and rejects mismatch.
	dlDir := filepath.Join(dir, "updates")
	verifiedPath, err := downloadReleaseAssetToDir(context.Background(), dlDir, UpdateInfo{
		AssetName:   "aicsiy.exe",
		AssetURL:    srv.URL + "/dl",
		AssetSize:   int64(len(fakePE)),
		ChecksumURL: srv.URL + "/sums-ok",
	}, "1.0.0", true, nil)
	if err != nil {
		t.Fatalf("verified downloadReleaseAssetToDir failed: %v", err)
	}
	if _, err := downloadReleaseAssetToDir(context.Background(), dlDir, UpdateInfo{
		AssetName:   "aicsiy.exe",
		AssetURL:    srv.URL + "/dl",
		AssetSize:   int64(len(fakePE)),
		ChecksumURL: srv.URL + "/sums-bad",
	}, "1.0.0", true, nil); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected SHA-256 mismatch error, got %v", err)
	}

	curExe := filepath.Join(dir, "aicsiy.exe")
	if err := os.WriteFile(curExe, makeTestPEForArch(runtime.GOARCH), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := replaceExecutableAt(curExe, verifiedPath, true); err != nil {
		t.Fatalf("replaceExecutableAt failed: %v", err)
	}
	gotBytes, err := os.ReadFile(curExe)
	if err != nil || !bytes.Equal(gotBytes, fakePE) {
		t.Fatalf("expected replaced executable to match downloaded PE (err=%v len=%d)", err, len(gotBytes))
	}
	if _, err := os.Stat(curExe + ".old"); err != nil {
		t.Fatalf("expected .old backup executable alongside replaced binary: %v", err)
	}

	// Reject non-PE file and wrong-architecture PE cleanly without touching curExe.
	badFile := filepath.Join(dir, "not_pe.exe")
	_ = os.WriteFile(badFile, bytes.Repeat([]byte("<html>error</html>"), 100), 0o644)
	if err := replaceExecutableAt(curExe, badFile, true); err == nil {
		t.Fatal("expected non-PE file to be rejected before replacing executable")
	}
	otherArch := "arm64"
	if runtime.GOARCH == "arm64" {
		otherArch = "amd64"
	}
	wrongArchFile := filepath.Join(dir, "wrong_arch.exe")
	_ = os.WriteFile(wrongArchFile, makeTestPEForArch(otherArch), 0o755)
	if err := verifyWindowsPEHeaderForArch(wrongArchFile, runtime.GOARCH); err == nil || !strings.Contains(err.Error(), "architecture mismatch") {
		t.Fatalf("expected PE architecture mismatch error, got %v", err)
	}

	// OpenLocalFile rejects missing paths and directories.
	if err := OpenLocalFile(""); err == nil {
		t.Fatal("expected OpenLocalFile(\"\") to fail")
	}
	if err := OpenLocalFile(dir); err == nil {
		t.Fatal("expected OpenLocalFile(directory) to fail")
	}
	if err := OpenLocalFile(filepath.Join(dir, "does-not-exist.exe")); err == nil {
		t.Fatal("expected OpenLocalFile(missing) to fail")
	}
}

func makeTestPEForArch(goarch string) []byte {
	buf := make([]byte, 2048)
	buf[0] = 'M'
	buf[1] = 'Z'
	const peOff = 0x80
	binary.LittleEndian.PutUint32(buf[0x3C:0x40], peOff)
	copy(buf[peOff:peOff+4], []byte{'P', 'E', 0, 0})
	machine := uint16(0x8664)
	if goarch == "arm64" {
		machine = 0xAA64
	}
	binary.LittleEndian.PutUint16(buf[peOff+4:peOff+6], machine)
	return buf
}

func TestCompareSemverPrereleaseNumeric(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.2.0-beta.10", "1.2.0-beta.2", 1},
		{"1.2.0-beta.2", "1.2.0-beta.10", -1},
		{"1.2.0-alpha.1", "1.2.0-alpha.beta", -1},
		{"1.2.0-rc.1", "1.2.0-rc.1.1", -1},
		{"1.2.0", "1.2.0-rc.1", 1},
		{"v1.1.0", "1.1.0", 0},
	}
	for _, tc := range cases {
		if got := CompareSemver(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestCleanupStaleOldAndUpdateDownloads(t *testing.T) {
	dir := t.TempDir()

	// 1. Missing .old executable returns immediately without waiting for retry delays.
	missingOld := filepath.Join(dir, "missing.exe.old")
	start := time.Now()
	if !cleanupStaleFileWithRetry(missingOld, []time.Duration{2 * time.Second}) {
		t.Fatal("expected missing stale file to succeed immediately")
	}
	if time.Since(start) > 200*time.Millisecond {
		t.Fatalf("expected missing stale file fast path, took %v", time.Since(start))
	}

	// 2. Existing .old executable is deleted cleanly.
	oldExe := filepath.Join(dir, "aicsiy.exe.old")
	if err := os.WriteFile(oldExe, []byte("old-binary"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !cleanupStaleFileWithRetry(oldExe, []time.Duration{0, 10 * time.Millisecond}) {
		t.Fatal("expected existing stale file to be removed")
	}
	if _, err := os.Stat(oldExe); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be deleted, stat err=%v", oldExe, err)
	}

	// 3. cleanupStaleUpdateDir removes expired packages (>=7d) and stale temp files (>=1h), keeping fresh ones.
	dlDir := filepath.Join(dir, "updates")
	if err := os.MkdirAll(dlDir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	mkFile := func(name string, age time.Duration) string {
		p := filepath.Join(dlDir, name)
		if err := os.WriteFile(p, []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
		ts := now.Add(-age)
		if err := os.Chtimes(p, ts, ts); err != nil {
			t.Fatal(err)
		}
		return p
	}

	expiredPkg := mkFile("aicsiy-v1.0.0-setup.exe", 8*24*time.Hour)
	freshPkg := mkFile("aicsiy-v1.1.0-setup.exe", 24*time.Hour)
	stalePart := mkFile(".aicsiy-dl-12345.part", 2*time.Hour)
	staleStage := mkFile(".aicsiy-stage-67890", 2*time.Hour)
	freshPart := mkFile(".aicsiy-dl-active.part", 5*time.Minute)

	cleanupStaleUpdateDir(dlDir, 7*24*time.Hour, time.Hour, now)

	for _, gone := range []string{expiredPkg, stalePart, staleStage} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("expected stale file %s to be removed, err=%v", filepath.Base(gone), err)
		}
	}
	for _, kept := range []string{freshPkg, freshPart} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("expected fresh file %s to be kept, err=%v", filepath.Base(kept), err)
		}
	}
}

func TestParseUpdatePackageVersionAndInstallerDetection(t *testing.T) {
	cases := []struct {
		name    string
		wantVer string
		wantOK  bool
	}{
		{"aicsiy-v1.1.2-windows-amd64-setup.exe", "1.1.2", true},
		{"aicsiy-v1.1.2-windows-amd64-portable.zip", "1.1.2", true},
		{"aicsiy-v1.2.0-beta.2-windows-amd64-setup.exe", "1.2.0-beta.2", true},
		{"aicsiy-v1.2.0-rc.1-darwin-arm64.tar.gz", "1.2.0-rc.1", true},
		{"aicsiy-v1.0.0-setup.exe", "1.0.0", true},
		{"aicsiy-v1.1.2.exe", "1.1.2", true},
		{"aicsiy-v1.2.0-alpha-1-linux-amd64.tar.gz", "1.2.0-alpha-1", true},
		{"aicsiy.exe", "", false},
		{"aicsiy-windows-arm64.exe", "", false},
		{"setup.exe", "", false},
	}
	for _, tc := range cases {
		got, ok := parseUpdatePackageVersion(tc.name)
		if ok != tc.wantOK || got != tc.wantVer {
			t.Errorf("parseUpdatePackageVersion(%q) = (%q, %v), want (%q, %v)", tc.name, got, ok, tc.wantVer, tc.wantOK)
		}
	}

	instCases := []struct {
		path string
		want bool
	}{
		{`C:\Users\me\AppData\Roaming\aicsiy\updates\aicsiy-v1.1.2-windows-amd64-setup.exe`, true},
		{"aicsiy-installer.exe", true},
		{"aicsiy-v1.1.2.msi", true},
		{"aicsiy.exe", false},
		{"aicsiy-windows-arm64.exe", false},
		{"aicsiy-v1.1.2-windows-amd64-portable.zip", false},
		{"aicsiy-v1.1.2-darwin-arm64.tar.gz", false},
	}
	for _, tc := range instCases {
		if got := IsInstallerPackage(tc.path); got != tc.want {
			t.Errorf("IsInstallerPackage(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestCleanupUpdateDirVersionAwareAndEmptyDirRemoval(t *testing.T) {
	now := time.Now()

	t.Run("removes_installed_and_older_installers_immediately_and_prunes_empty_dir", func(t *testing.T) {
		dlDir := filepath.Join(t.TempDir(), "updates")
		if err := os.MkdirAll(dlDir, 0o755); err != nil {
			t.Fatal(err)
		}
		sameVer := filepath.Join(dlDir, "aicsiy-v1.1.2-windows-amd64-setup.exe")
		olderVer := filepath.Join(dlDir, "aicsiy-v1.1.1-windows-amd64-setup.exe")
		preVer := filepath.Join(dlDir, "aicsiy-v1.1.2-rc.1-windows-amd64-setup.exe")
		for _, p := range []string{sameVer, olderVer, preVer} {
			if err := os.WriteFile(p, []byte("installer"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		writeUpdateDownloadState(dlDir, updateDownloadState{
			FileName:      filepath.Base(sameVer),
			TargetVersion: "1.1.2",
		})

		// Running 1.1.2: all three packages are <= 1.1.2 and must be deleted immediately even though age is ~0s.
		cleanupUpdateDir(dlDir, "1.1.2", 7*24*time.Hour, time.Hour, now, []time.Duration{0})

		if _, err := os.Stat(dlDir); !os.IsNotExist(err) {
			entries, _ := os.ReadDir(dlDir)
			t.Fatalf("expected empty updates dir to be removed after cleaning installed packages, err=%v entries=%d", err, len(entries))
		}
	})

	t.Run("keeps_newer_pending_installer_until_installed_or_expired", func(t *testing.T) {
		dlDir := filepath.Join(t.TempDir(), "updates")
		if err := os.MkdirAll(dlDir, 0o755); err != nil {
			t.Fatal(err)
		}
		newerPkg := filepath.Join(dlDir, "aicsiy-v1.2.0-windows-amd64-setup.exe")
		olderPkg := filepath.Join(dlDir, "aicsiy-v1.1.2-windows-amd64-setup.exe")
		for _, p := range []string{newerPkg, olderPkg} {
			if err := os.WriteFile(p, []byte("installer"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		writeUpdateDownloadState(dlDir, updateDownloadState{
			FileName:      filepath.Base(newerPkg),
			TargetVersion: "1.2.0",
		})

		cleanupUpdateDir(dlDir, "1.1.2", 7*24*time.Hour, time.Hour, now, []time.Duration{0})

		if _, err := os.Stat(olderPkg); !os.IsNotExist(err) {
			t.Fatalf("expected installed 1.1.2 package to be removed, err=%v", err)
		}
		if _, err := os.Stat(newerPkg); err != nil {
			t.Fatalf("expected pending newer 1.2.0 package to be kept while on 1.1.2, err=%v", err)
		}
		if _, err := os.Stat(filepath.Join(dlDir, updateStateFilename)); err != nil {
			t.Fatalf("expected state file for kept package to remain, err=%v", err)
		}
	})

	t.Run("removes_unversioned_package_via_state_metadata", func(t *testing.T) {
		dlDir := filepath.Join(t.TempDir(), "updates")
		if err := os.MkdirAll(dlDir, 0o755); err != nil {
			t.Fatal(err)
		}
		unversioned := filepath.Join(dlDir, "aicsiy-setup.exe")
		if err := os.WriteFile(unversioned, []byte("installer"), 0o644); err != nil {
			t.Fatal(err)
		}
		markUpdatePackageLaunchedInDir(dlDir, "aicsiy-setup.exe", "v1.1.2", now)

		cleanupUpdateDir(dlDir, "1.1.2", 7*24*time.Hour, time.Hour, now, []time.Duration{0})

		if _, err := os.Stat(unversioned); !os.IsNotExist(err) {
			t.Fatalf("expected unversioned launched installer to be removed once on 1.1.2, err=%v", err)
		}
		if _, err := os.Stat(dlDir); !os.IsNotExist(err) {
			t.Fatalf("expected empty updates dir to be removed, err=%v", err)
		}
	})

	t.Run("download_prunes_older_packages_and_records_state", func(t *testing.T) {
		payload := makeTestPEForArch(runtime.GOARCH)
		sum := sha256.Sum256(payload)
		sumHex := hex.EncodeToString(sum[:])
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(payload)
		}))
		defer srv.Close()

		dlDir := filepath.Join(t.TempDir(), "updates")
		if err := os.MkdirAll(dlDir, 0o755); err != nil {
			t.Fatal(err)
		}
		staleInstaller := filepath.Join(dlDir, "aicsiy-v1.1.1-windows-amd64-setup.exe")
		if err := os.WriteFile(staleInstaller, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}

		// Fail-closed check: missing both AssetSHA256 and ChecksumURL must be refused.
		if _, err := downloadReleaseAssetToDir(context.Background(), dlDir, UpdateInfo{
			LatestVersion: "1.1.3",
			AssetName:     "aicsiy-v1.1.3-windows-amd64-setup.exe",
			AssetURL:      srv.URL + "/setup.exe",
			AssetSize:     int64(len(payload)),
		}, "1.1.2", true, nil); err == nil || !strings.Contains(err.Error(), "unverified") {
			t.Fatalf("expected fail-closed unverified error when digest & checksum missing, got %v", err)
		}

		dst, err := downloadReleaseAssetToDir(context.Background(), dlDir, UpdateInfo{
			LatestVersion: "1.1.3",
			AssetName:     "aicsiy-v1.1.3-windows-amd64-setup.exe",
			AssetURL:      srv.URL + "/setup.exe",
			AssetSize:     int64(len(payload)),
			AssetSHA256:   sumHex,
			TrustedDigest: true,
		}, "1.1.2", true, nil)
		if err != nil {
			t.Fatalf("downloadReleaseAssetToDir failed: %v", err)
		}
		if _, err := os.Stat(dst); err != nil {
			t.Fatalf("expected downloaded installer at %s: %v", dst, err)
		}
		if _, err := os.Stat(staleInstaller); !os.IsNotExist(err) {
			t.Fatalf("expected previous installer %s to be pruned on new download, err=%v", staleInstaller, err)
		}
		st, ok := readUpdateDownloadState(dlDir)
		if !ok || st.FileName != "aicsiy-v1.1.3-windows-amd64-setup.exe" || st.TargetVersion != "1.1.3" {
			t.Fatalf("unexpected update state metadata: ok=%v st=%+v", ok, st)
		}
	})
}

func TestUpdaterRangeResumePortableZipSwapAndHealthRollback(t *testing.T) {
	// 1. HTTP Range 206 resume completes interrupted download cleanly.
	full := bytes.Repeat([]byte("AICSIY-RANGE-DATA-"), 4096) // ~72 KiB
	split := len(full) / 2
	var sawRange bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1-test-etag"`)
		if rng := r.Header.Get("Range"); rng != "" {
			sawRange = true
			if rng != fmt.Sprintf("bytes=%d-", split) {
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
				return
			}
			if r.Header.Get("If-Range") != `"v1-test-etag"` {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(full)
				return
			}
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", split, len(full)-1, len(full)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(full[split:])
			return
		}
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(full)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(full)
	}))
	defer srv.Close()

	dir := t.TempDir()
	dst := filepath.Join(dir, "resumed.bin")
	// Seed interrupted .part + resume state at split offset.
	if err := os.WriteFile(downloadPartPath(dst), full[:split], 0o644); err != nil {
		t.Fatal(err)
	}
	writeDownloadResumeState(dst, downloadResumeState{
		URL:       srv.URL + "/asset",
		ETag:      `"v1-test-etag"`,
		TotalSize: int64(len(full)),
	})
	if err := httpDownloadFile(context.Background(), srv.URL+"/asset", "aicsiy/1.2.1", dst, int64(len(full)), 10<<20, nil); err != nil {
		t.Fatalf("resumed httpDownloadFile failed: %v", err)
	}
	if !sawRange {
		t.Fatal("expected HTTP Range header during resume")
	}
	got, err := os.ReadFile(dst)
	if err != nil || !bytes.Equal(got, full) {
		t.Fatalf("resumed payload mismatch: err=%v len=%d want=%d", err, len(got), len(full))
	}

	// 2. Portable and installed asset selection across Windows (amd64/arm64), macOS, and Linux.
	zipAssets := []githubReleaseAsset{
		{Name: "aicsiy.exe", Size: 16_000_000, BrowserDownloadURL: "https://example.com/aicsiy.exe"},
		{Name: "aicsiy-v1.3.0-windows-amd64-portable.zip", Size: 18_000_000, BrowserDownloadURL: "https://example.com/amd64-portable.zip"},
		{Name: "aicsiy-v1.3.0-windows-arm64-portable.zip", Size: 17_000_000, BrowserDownloadURL: "https://example.com/arm64-portable.zip"},
		{Name: "aicsiy-v1.3.0-windows-amd64-setup.exe", Size: 19_000_000, BrowserDownloadURL: "https://example.com/amd64-setup.exe"},
		{Name: "aicsiy-v1.3.0-windows-arm64-setup.exe", Size: 18_500_000, BrowserDownloadURL: "https://example.com/arm64-setup.exe"},
		{Name: "aicsiy-v1.3.0-darwin-universal.dmg", Size: 20_000_000, BrowserDownloadURL: "https://example.com/darwin-universal.dmg"},
		{Name: "aicsiy-v1.3.0-darwin-arm64.dmg", Size: 15_000_000, BrowserDownloadURL: "https://example.com/darwin-arm64.dmg"},
		{Name: "aicsiy-darwin-arm64.tar.gz", Size: 14_500_000, BrowserDownloadURL: "https://example.com/darwin-arm64.tar.gz"},
		{Name: "aicsiy-v1.3.0-darwin-x86_64.dmg", Size: 15_500_000, BrowserDownloadURL: "https://example.com/darwin-x86_64.dmg"},
		{Name: "aicsiy-v1.3.0-linux-amd64.AppImage", Size: 18_000_000, BrowserDownloadURL: "https://example.com/linux-amd64.AppImage"},
		{Name: "aicsiy-linux-amd64.tar.gz", Size: 15_000_000, BrowserDownloadURL: "https://example.com/linux-amd64.tar.gz"},
		{Name: "aicsiy-linux-arm64.tar.gz", Size: 14_800_000, BrowserDownloadURL: "https://example.com/linux-arm64.tar.gz"},
	}
	if n, _, _, p := selectReleaseAssetForMode(zipAssets, "windows", "amd64", true); n != "aicsiy-v1.3.0-windows-amd64-portable.zip" || !p {
		t.Fatalf("expected amd64 portable zip, got name=%q portable=%v", n, p)
	}
	if n, _, _, p := selectReleaseAssetForMode(zipAssets, "windows", "arm64", true); n != "aicsiy-v1.3.0-windows-arm64-portable.zip" || !p {
		t.Fatalf("expected arm64 portable zip, got name=%q portable=%v", n, p)
	}
	if n, _, _, p := selectReleaseAssetForMode(zipAssets, "windows", "amd64", false); n != "aicsiy-v1.3.0-windows-amd64-setup.exe" || p {
		t.Fatalf("expected amd64 installer, got name=%q portable=%v", n, p)
	}
	if n, _, _, p := selectReleaseAssetForMode(zipAssets, "windows", "arm64", false); n != "aicsiy-v1.3.0-windows-arm64-setup.exe" || p {
		t.Fatalf("expected arm64 installer, got name=%q portable=%v", n, p)
	}
	if n, _, _, _ := selectReleaseAssetForMode(zipAssets, "darwin", "arm64", false); n != "aicsiy-v1.3.0-darwin-arm64.dmg" {
		t.Fatalf("expected darwin arm64 dmg, got %q", n)
	}
	if n, _, _, _ := selectReleaseAssetForMode(zipAssets, "darwin", "amd64", false); n != "aicsiy-v1.3.0-darwin-x86_64.dmg" {
		t.Fatalf("expected darwin amd64 dmg, got %q", n)
	}
	if n, _, _, _ := selectReleaseAssetForMode(zipAssets, "linux", "amd64", false); n != "aicsiy-v1.3.0-linux-amd64.AppImage" {
		t.Fatalf("expected linux amd64 AppImage, got %q", n)
	}
	if n, _, _, _ := selectReleaseAssetForMode(zipAssets, "linux", "arm64", false); n != "aicsiy-linux-arm64.tar.gz" {
		t.Fatalf("expected linux arm64 tar.gz, got %q", n)
	}
	if n, _, _, _ := selectReleaseAssetForMode([]githubReleaseAsset{
		{Name: "aicsiy-v1.3.0-darwin-universal.dmg", Size: 20_000_000, BrowserDownloadURL: "https://example.com/uni.dmg"},
	}, "darwin", "arm64", false); n != "aicsiy-v1.3.0-darwin-universal.dmg" {
		t.Fatalf("expected darwin universal dmg fallback, got %q", n)
	}

	if runtime.GOOS == "windows" {
		// Verify Inno Setup scope preservation & path gating.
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

	// 3. Portable ZIP atomic swap updates aicsiy.exe + companion DLLs and rolls back all on health-check failure.
	portDir := t.TempDir()
	curExe := filepath.Join(portDir, "aicsiy.exe")
	curRaw := filepath.Join(portDir, "aicsiy-raw.dll")
	curThumb := filepath.Join(portDir, "aicsiy-thumb.dll")
	oldExeBytes := append(makeTestPEForArch(runtime.GOARCH), []byte("OLD-EXE")...)
	oldRawBytes := append(makeTestPEForArch(runtime.GOARCH), []byte("OLD-RAW")...)
	oldThumbBytes := append(makeTestPEForArch(runtime.GOARCH), []byte("OLD-THUMB")...)
	newExeBytes := append(makeTestPEForArch(runtime.GOARCH), []byte("NEW-EXE")...)
	newRawBytes := append(makeTestPEForArch(runtime.GOARCH), []byte("NEW-RAW")...)
	newThumbBytes := append(makeTestPEForArch(runtime.GOARCH), []byte("NEW-THUMB")...)

	_ = os.WriteFile(curExe, oldExeBytes, 0o755)
	_ = os.WriteFile(curRaw, oldRawBytes, 0o755)
	_ = os.WriteFile(curThumb, oldThumbBytes, 0o755)

	zipPath := filepath.Join(t.TempDir(), "portable.zip")
	writeZip := func(p string) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for name, content := range map[string][]byte{
			"aicsiy.exe":       newExeBytes,
			"aicsiy-raw.dll":   newRawBytes,
			"aicsiy-thumb.dll": newThumbBytes,
			"portable.txt":     []byte("keep"),
		} {
			w, _ := zw.Create(name)
			_, _ = w.Write(content)
		}
		_ = zw.Close()
		_ = os.WriteFile(p, buf.Bytes(), 0o644)
	}
	writeZip(zipPath)

	// Health-check failure MUST roll back exe + both DLLs to old versions!
	if err := replacePortableZipAt(curExe, zipPath, true, func(string) error {
		return errors.New("simulated startup crash")
	}); err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("expected rollback error on failed health check, got %v", err)
	}
	if b, _ := os.ReadFile(curExe); !bytes.Equal(b, oldExeBytes) {
		t.Fatal("curExe was not rolled back")
	}
	if b, _ := os.ReadFile(curRaw); !bytes.Equal(b, oldRawBytes) {
		t.Fatal("aicsiy-raw.dll was not rolled back")
	}
	if b, _ := os.ReadFile(curThumb); !bytes.Equal(b, oldThumbBytes) {
		t.Fatal("aicsiy-thumb.dll was not rolled back")
	}

	// Passing health check commits exe + both DLLs atomically!
	writeZip(zipPath)
	if err := replacePortableZipAt(curExe, zipPath, true, func(string) error { return nil }); err != nil {
		t.Fatalf("replacePortableZipAt failed: %v", err)
	}
	if b, _ := os.ReadFile(curExe); !bytes.Equal(b, newExeBytes) {
		t.Fatal("curExe was not updated")
	}
	if b, _ := os.ReadFile(curRaw); !bytes.Equal(b, newRawBytes) {
		t.Fatal("aicsiy-raw.dll was not updated")
	}
	if b, _ := os.ReadFile(curThumb); !bytes.Equal(b, newThumbBytes) {
		t.Fatal("aicsiy-thumb.dll was not updated")
	}
}
