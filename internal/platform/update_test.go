package platform

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

	t.Run("oversized_body_capped", func(t *testing.T) {
		status, body, err := httpGetUpdate(context.Background(), srv.URL+"/oversized", "aicsiy/1.0.0", "application/vnd.github+json", maxReleaseResponseBytes)
		if err != nil {
			t.Fatalf("httpGetUpdate failed: %v", err)
		}
		if status != 200 || len(body) != maxReleaseResponseBytes {
			t.Fatalf("status=%d len(body)=%d, want 200 and %d", status, len(body), maxReleaseResponseBytes)
		}
		if _, err := checkLatestReleaseAt(context.Background(), srv.URL+"/oversized", "1.0.0"); err == nil {
			t.Fatal("expected JSON parse error for truncated oversized response")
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
		{Name: "aicsiy-setup-amd64.exe", Size: 18000000, BrowserDownloadURL: "https://example.com/setup.exe"},
		{Name: "aicsiy.exe", Size: 17000000, BrowserDownloadURL: "https://example.com/aicsiy.exe"},
		{Name: "aicsiy-windows-arm64.exe", Size: 16000000, BrowserDownloadURL: "https://example.com/arm64.exe"},
	}
	name, url, size, portable := selectReleaseAsset(assets, "windows", "amd64")
	if name != "aicsiy.exe" || url != "https://example.com/aicsiy.exe" || size != 17000000 || !portable {
		t.Fatalf("amd64 selection mismatch: name=%q url=%q size=%d portable=%v", name, url, size, portable)
	}
	nameArm, _, _, portableArm := selectReleaseAsset(assets, "windows", "arm64")
	if nameArm != "aicsiy-windows-arm64.exe" || !portableArm {
		t.Fatalf("arm64 selection mismatch: name=%q portable=%v", nameArm, portableArm)
	}

	// Streaming download with progress + redirect + safe executable replacement
	fakePE := append([]byte("MZ"), bytes.Repeat([]byte{0x90}, 2048)...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dl" {
			http.Redirect(w, r, "/file", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(fakePE)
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

	curExe := filepath.Join(dir, "aicsiy.exe")
	if err := os.WriteFile(curExe, append([]byte("MZ"), bytes.Repeat([]byte{0x11}, 2048)...), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := replaceExecutableAt(curExe, dst, true); err != nil {
		t.Fatalf("replaceExecutableAt failed: %v", err)
	}
	gotBytes, err := os.ReadFile(curExe)
	if err != nil || !bytes.Equal(gotBytes, fakePE) {
		t.Fatalf("expected replaced executable to match downloaded PE (err=%v len=%d)", err, len(gotBytes))
	}
	if _, err := os.Stat(curExe + ".old"); err != nil {
		t.Fatalf("expected .old backup executable alongside replaced binary: %v", err)
	}

	// Reject non-PE file cleanly without touching curExe
	badFile := filepath.Join(dir, "not_pe.exe")
	_ = os.WriteFile(badFile, bytes.Repeat([]byte("<html>error</html>"), 100), 0o644)
	if err := replaceExecutableAt(curExe, badFile, true); err == nil {
		t.Fatal("expected non-PE file to be rejected before replacing executable")
	}
}
