package platform

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

func TestNormalizeAndApplyGitHubMirrorURL(t *testing.T) {
	validCases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"https://mirror.example.com", "https://mirror.example.com/"},
		{"https://mirror.example.com/", "https://mirror.example.com/"},
		{"https://mirror.example.com///", "https://mirror.example.com/"},
		{"mirror.example.com", "https://mirror.example.com/"},
		{"HTTPS://Mirror.Example.com/gh", "https://Mirror.Example.com/gh/"},
		{"https://proxy.example.com/?url={url}", "https://proxy.example.com/?url={url}"},
		{"https://proxy.example.com/?target=", "https://proxy.example.com/?target="},
		{"https://proxy.example.com:8443/gh#frag", "https://proxy.example.com:8443/gh/"},
	}
	for _, tc := range validCases {
		got, err := NormalizeGitHubMirrorURL(tc.in)
		if err != nil {
			t.Errorf("NormalizeGitHubMirrorURL(%q) unexpected err: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("NormalizeGitHubMirrorURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	invalidCases := []string{
		"http://mirror.example.com/",
		"ftp://mirror.example.com/",
		"https://user:pass@mirror.example.com/",
		"https://mirror.example.com:99999/",
		"https://mirror.example.com/bad space",
		"notahost",
		"https://",
		"https://[::1/bad",
	}
	for _, bad := range invalidCases {
		if got, err := NormalizeGitHubMirrorURL(bad); err == nil {
			t.Errorf("NormalizeGitHubMirrorURL(%q) expected error, got %q", bad, got)
		}
	}

	target := "https://github.com/KHWLGH/aicsiy/releases/download/v1.1.3/aicsiy.exe"
	if got := ApplyGitHubMirror("https://mirror.example.com", target); got != "https://mirror.example.com/"+target {
		t.Fatalf("prefix ApplyGitHubMirror = %q", got)
	}
	// Idempotent: never double-wraps an already mirrored URL.
	if got := ApplyGitHubMirror("https://mirror.example.com/", "https://mirror.example.com/"+target); got != "https://mirror.example.com/"+target {
		t.Fatalf("ApplyGitHubMirror double-wrapped URL: %q", got)
	}
	if got := ApplyGitHubMirror("https://proxy.example.com/?u={url}", target); got != "https://proxy.example.com/?u="+target {
		t.Fatalf("template ApplyGitHubMirror = %q", got)
	}
	if got := ApplyGitHubMirror("", target); got != target {
		t.Fatalf("empty mirror ApplyGitHubMirror = %q, want %q", got, target)
	}
}

func TestCheckForUpdatesWithMirrorFallbacksAndDigest(t *testing.T) {
	peHash := strings.Repeat("a", 64)
	apiPayload := fmt.Sprintf(`{
		"tag_name":"v1.2.0",
		"name":"aicsiy 1.2.0",
		"html_url":"https://github.com/KHWLGH/aicsiy/releases/tag/v1.2.0",
		"published_at":"2026-12-18T00:00:00Z",
		"body":"- Mirror support",
		"assets":[
			{"name":"aicsiy.exe","size":1234,"digest":"sha256:%s","browser_download_url":"https://github.com/KHWLGH/aicsiy/releases/download/v1.2.0/aicsiy.exe"},
			{"name":"aicsiy-v1.2.0-windows-amd64-setup.exe","size":2345,"digest":"sha256:%s","browser_download_url":"https://github.com/KHWLGH/aicsiy/releases/download/v1.2.0/aicsiy-v1.2.0-windows-amd64-setup.exe"},
			{"name":"aicsiy-linux-amd64.tar.gz","size":2345,"digest":"sha256:%s","browser_download_url":"https://github.com/KHWLGH/aicsiy/releases/download/v1.2.0/aicsiy-linux-amd64.tar.gz"},
			{"name":"aicsiy-darwin-arm64.tar.gz","size":2345,"digest":"sha256:%s","browser_download_url":"https://github.com/KHWLGH/aicsiy/releases/download/v1.2.0/aicsiy-darwin-arm64.tar.gz"},
			{"name":"aicsiy-darwin-amd64.tar.gz","size":2345,"digest":"sha256:%s","browser_download_url":"https://github.com/KHWLGH/aicsiy/releases/download/v1.2.0/aicsiy-darwin-amd64.tar.gz"},
			{"name":"aicsiy-linux-arm64.tar.gz","size":2345,"digest":"sha256:%s","browser_download_url":"https://github.com/KHWLGH/aicsiy/releases/download/v1.2.0/aicsiy-linux-arm64.tar.gz"},
			{"name":"aicsiy-windows-arm64.exe","size":2345,"digest":"sha256:%s","browser_download_url":"https://github.com/KHWLGH/aicsiy/releases/download/v1.2.0/aicsiy-windows-arm64.exe"},
			{"name":"SHA256SUMS.txt","size":128,"browser_download_url":"https://github.com/KHWLGH/aicsiy/releases/download/v1.2.0/SHA256SUMS.txt"}
		]
	}`, peHash, peHash, peHash, peHash, peHash, peHash, peHash)

	atomXML := `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>Release notes from aicsiy</title>
  <entry>
    <id>tag:github.com,2008:Repository/12345/v1.3.0-beta.1</id>
    <updated>2026-12-18T10:00:00Z</updated>
    <link rel="alternate" type="text/html" href="https://github.com/KHWLGH/aicsiy/releases/tag/v1.3.0-beta.1"/>
    <title>aicsiy v1.3.0-beta.1</title>
    <content type="html">&lt;p&gt;Beta preview&lt;/p&gt;</content>
  </entry>
  <entry>
    <id>tag:github.com,2008:Repository/12345/v1.2.0</id>
    <updated>2026-12-17T10:00:00Z</updated>
    <link rel="alternate" type="text/html" href="https://github.com/KHWLGH/aicsiy/releases/tag/v1.2.0"/>
    <title>aicsiy v1.2.0</title>
    <content type="html">&lt;ul&gt;&lt;li&gt;Wallpaper crop modal&lt;/li&gt;&lt;/ul&gt;</content>
  </entry>
</feed>`

	sumsBody := strings.Join([]string{
		peHash + "  aicsiy.exe",
		peHash + "  aicsiy-v1.2.0-windows-amd64-setup.exe",
		peHash + "  aicsiy-windows-arm64.exe",
		peHash + "  aicsiy-linux-amd64.tar.gz",
		peHash + "  aicsiy-linux-arm64.tar.gz",
		peHash + "  aicsiy-darwin-amd64.tar.gz",
		peHash + "  aicsiy-darwin-arm64.tar.gz",
	}, "\n") + "\n"

	// 1. Direct API works -> TrustedDigest == true & AssetSHA256 parsed from digest field.
	t.Run("direct_api_trusted_digest", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(apiPayload))
		}))
		defer srv.Close()

		info, err := checkForUpdatesWithMirrorAt(context.Background(), srv.URL+"/api", "", RepoURL, "1.1.3", false, srv.URL+"/mirror/", true)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !info.HasUpdate || info.LatestTag != "v1.2.0" || info.AssetSHA256 != peHash || !info.TrustedDigest {
			t.Fatalf("expected TrustedDigest=true and AssetSHA256=%s, got %+v", peHash, info)
		}
	})

	// 2. Direct API fails AND public mirror rejects api.github.com (HTTP 403),
	//    but mirror proxies github.com/releases.atom + SHA256SUMS.txt -> succeeds!
	t.Run("atom_and_sha256sums_fallback_on_github_only_mirror", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/direct-api":
				w.WriteHeader(http.StatusBadGateway)
			case strings.HasPrefix(r.URL.Path, "/mirror/http"):
				target := strings.TrimPrefix(r.URL.Path, "/mirror/")
				switch {
				case strings.Contains(target, "/direct-api"):
					w.WriteHeader(http.StatusForbidden) // Simulates a github.com-only mirror blocking api.github.com
				case strings.HasSuffix(target, "/releases.atom"):
					w.Header().Set("Content-Type", "application/atom+xml")
					_, _ = w.Write([]byte(atomXML))
				case strings.HasSuffix(target, "/releases/download/v1.2.0/SHA256SUMS.txt"):
					_, _ = w.Write([]byte(sumsBody))
				case strings.HasSuffix(target, "/releases/download/v1.3.0-beta.1/SHA256SUMS.txt"):
					_, _ = w.Write([]byte(sumsBody))
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		// Stable channel ignores v1.3.0-beta.1 and selects v1.2.0 with parsed assets & SHA-256.
		info, err := checkForUpdatesWithMirrorAt(
			context.Background(),
			srv.URL+"/direct-api",
			ReleasesAtomURL,
			RepoURL,
			"1.1.3",
			false,
			srv.URL+"/mirror/",
			true,
		)
		if err != nil {
			t.Fatalf("Atom fallback failed: %v", err)
		}
		if !info.HasUpdate || info.LatestTag != "v1.2.0" || info.Prerelease {
			t.Fatalf("unexpected stable Atom UpdateInfo: %+v", info)
		}
		if info.AssetName == "" || info.AssetSHA256 != peHash || info.TrustedDigest {
			t.Fatalf("expected asset from SHA256SUMS with TrustedDigest=false, got %+v", info)
		}
		if !strings.Contains(info.ReleaseNotes, "Wallpaper crop modal") {
			t.Fatalf("expected HTML stripped release notes, got %q", info.ReleaseNotes)
		}

		// Beta channel picks v1.3.0-beta.1.
		betaInfo, err := checkForUpdatesWithMirrorAt(
			context.Background(),
			srv.URL+"/direct-api",
			ReleasesAtomURL,
			RepoURL,
			"1.1.3",
			true,
			srv.URL+"/mirror/",
			true,
		)
		if err != nil {
			t.Fatalf("Beta Atom fallback failed: %v", err)
		}
		if !betaInfo.HasUpdate || betaInfo.LatestTag != "v1.3.0-beta.1" || !betaInfo.Prerelease {
			t.Fatalf("expected v1.3.0-beta.1 prerelease, got %+v", betaInfo)
		}
	})
}

func TestDownloadReleaseAssetWithMirrorFallbackAndTamperCheck(t *testing.T) {
	goodPE := makeTestPEForArch(runtime.GOARCH)
	goodSum := sha256.Sum256(goodPE)
	goodHex := hex.EncodeToString(goodSum[:])

	tamperedPE := append([]byte(nil), goodPE...)
	tamperedPE[len(tamperedPE)-1] ^= 0xFF

	var mirrorHits, directHits atomic.Int32
	var mirrorMode atomic.Int32 // 0=ok, 1=502 (trigger fallback), 2=tampered

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/mirror/"):
			mirrorHits.Add(1)
			switch mirrorMode.Load() {
			case 0:
				_, _ = w.Write(goodPE)
			case 1:
				w.WriteHeader(http.StatusBadGateway)
			case 2:
				_, _ = w.Write(tamperedPE)
			}
		case r.URL.Path == "/direct/aicsiy.exe":
			directHits.Add(1)
			_, _ = w.Write(goodPE)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	info := UpdateInfo{
		LatestVersion: "1.2.0",
		AssetName:     "aicsiy.exe",
		AssetURL:      srv.URL + "/direct/aicsiy.exe",
		AssetSize:     int64(len(goodPE)),
		AssetSHA256:   goodHex,
		TrustedDigest: true,
	}

	// 1. Mirror succeeds -> uses mirror, skips direct, verifies official TrustedDigest!
	mirrorMode.Store(0)
	mirrorHits.Store(0)
	directHits.Store(0)
	dst, err := downloadReleaseAssetToDirWithMirror(context.Background(), t.TempDir(), info, "1.1.3", srv.URL+"/mirror/", true, nil)
	if err != nil {
		t.Fatalf("mirrored download failed: %v", err)
	}
	if mirrorHits.Load() != 1 || directHits.Load() != 0 || dst == "" {
		t.Fatalf("expected mirror=1 direct=0, got mirror=%d direct=%d dst=%q", mirrorHits.Load(), directHits.Load(), dst)
	}

	// 2. Mirror returns 502 -> automatically falls back to direct GitHub and succeeds!
	mirrorMode.Store(1)
	mirrorHits.Store(0)
	directHits.Store(0)
	if _, err := downloadReleaseAssetToDirWithMirror(context.Background(), t.TempDir(), info, "1.1.3", srv.URL+"/mirror/", true, nil); err != nil {
		t.Fatalf("mirror-to-direct fallback failed: %v", err)
	}
	if mirrorHits.Load() != 1 || directHits.Load() != 1 {
		t.Fatalf("expected mirror=1 direct=1 fallback, got mirror=%d direct=%d", mirrorHits.Load(), directHits.Load())
	}

	// 3. Compromised mirror serves tampered bytes -> TrustedDigest catches and rejects!
	mirrorMode.Store(2)
	if _, err := downloadReleaseAssetToDirWithMirror(context.Background(), t.TempDir(), info, "1.1.3", srv.URL+"/mirror/", true, nil); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected SHA-256 mismatch on tampered mirror binary, got %v", err)
	}
}

func TestTestGitHubMirrorProbes(t *testing.T) {
	validAtom := `<?xml version="1.0" encoding="UTF-8"?><feed xmlns="http://www.w3.org/2005/Atom"><entry><id>tag:github.com,2008:Repository/1/v1.1.3</id><title>v1.1.3</title></entry></feed>`
	validAPI := `{"tag_name":"v1.1.3","html_url":"https://github.com/KHWLGH/aicsiy/releases/tag/v1.1.3"}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/direct-api":
			_, _ = w.Write([]byte(validAPI))
		case strings.HasPrefix(r.URL.Path, "/good-atom-mirror/"):
			if strings.HasSuffix(r.URL.Path, "/releases.atom") {
				_, _ = w.Write([]byte(validAtom))
			} else {
				w.WriteHeader(http.StatusForbidden)
			}
		case strings.HasPrefix(r.URL.Path, "/good-api-mirror/"):
			if strings.HasSuffix(r.URL.Path, "/direct-api") {
				_, _ = w.Write([]byte(validAPI))
			} else {
				w.WriteHeader(http.StatusNotFound)
			}
		case strings.HasPrefix(r.URL.Path, "/fake-html-mirror/"):
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html><body>Welcome to captive portal</body></html>"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Empty mirror -> probes direct API.
	resDirect := testGitHubMirrorAt(context.Background(), "", "1.1.3", srv.URL+"/direct-api", ReleasesAtomURL, true)
	if !resDirect.OK || resDirect.Kind != MirrorTestDirect {
		t.Fatalf("expected direct OK, got %+v", resDirect)
	}

	// Standard github.com-only mirror -> succeeds via Atom probe.
	resAtom := testGitHubMirrorAt(context.Background(), srv.URL+"/good-atom-mirror/", "1.1.3", srv.URL+"/direct-api", ReleasesAtomURL, true)
	if !resAtom.OK || resAtom.Kind != MirrorTestMirror {
		t.Fatalf("expected atom mirror OK, got %+v", resAtom)
	}

	// API-only custom reverse proxy -> falls back to API probe and succeeds.
	resAPI := testGitHubMirrorAt(context.Background(), srv.URL+"/good-api-mirror/", "1.1.3", srv.URL+"/direct-api", ReleasesAtomURL, true)
	if !resAPI.OK || resAPI.Kind != MirrorTestMirror {
		t.Fatalf("expected api mirror OK, got %+v", resAPI)
	}

	// Captive portal / HTML landing page returning HTTP 200 -> MUST fail validation!
	resFake := testGitHubMirrorAt(context.Background(), srv.URL+"/fake-html-mirror/", "1.1.3", srv.URL+"/direct-api", ReleasesAtomURL, true)
	if resFake.OK {
		t.Fatalf("expected fake HTML 200 mirror to fail validation, got %+v", resFake)
	}

	// Production non-HTTPS mirror rejected immediately.
	resHTTP := TestGitHubMirror(context.Background(), "http://insecure.example/", "1.1.3")
	if resHTTP.OK || resHTTP.Err == "" {
		t.Fatalf("expected plain http:// mirror rejected, got %+v", resHTTP)
	}
}
