package platform

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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
			// Write >300 KiB so the 256 KiB cap truncates the JSON before closing brace.
			_, _ = w.Write([]byte(`{"tag_name":"v9.9.9","name":"`))
			_, _ = w.Write(bytes.Repeat([]byte("a"), 300*1024))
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
