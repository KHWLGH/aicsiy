package platform

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

func TestResolveAppDataDirPortableAndStandard(t *testing.T) {
	userCfg := t.TempDir()
	stdExeDir := t.TempDir()

	// Standard install: no portable.txt or settings.json beside executable -> <userCfg>/aicsiy
	dir, portable := resolveAppDataDir(stdExeDir, userCfg)
	if portable {
		t.Fatalf("expected portable=false for clean exe dir, got dir=%q", dir)
	}
	if !strings.HasSuffix(dir, "aicsiy") || !strings.HasPrefix(dir, userCfg) {
		t.Fatalf("expected standard dir under %q, got %q", userCfg, dir)
	}

	// Portable via portable.txt marker -> exe dir directly
	portDir1 := t.TempDir()
	if err := os.WriteFile(portDir1+string(os.PathSeparator)+"portable.txt", []byte("portable"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir, portable = resolveAppDataDir(portDir1, userCfg)
	if !portable || dir != portDir1 {
		t.Fatalf("expected portable dir %q, got portable=%v dir=%q", portDir1, portable, dir)
	}

	// Portable via existing local settings.json beside executable -> exe dir directly
	portDir2 := t.TempDir()
	if err := os.WriteFile(portDir2+string(os.PathSeparator)+"settings.json", []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir, portable = resolveAppDataDir(portDir2, userCfg)
	if !portable || dir != portDir2 {
		t.Fatalf("expected settings.json portable dir %q, got portable=%v dir=%q", portDir2, portable, dir)
	}
}

func TestCompareSemverAndUpdateCheck(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"v1.0.0", "1.0.0", 0},
		{"1.0.1", "1.0.0", 1},
		{"1.0.0", "1.0.1", -1},
		{"1.2.0", "1.10.0", -1},
		{"2.0.0", "1.9.9", 1},
		{"1.0.0", "1.0.0-rc.1", 1},
		{"1.0.0-beta.1", "1.0.0-rc.1", -1},
		{"0.1.0", "1.0.0", -1},
	}
	for _, tc := range cases {
		if got := CompareSemver(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}

	// Mock GitHub Releases endpoint returning a newer version
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/newer":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"tag_name":"v1.2.0","html_url":"https://github.com/KHWLGH/aicsiy/releases/tag/v1.2.0"}`))
		case "/same":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"tag_name":"v1.0.0","html_url":"https://github.com/KHWLGH/aicsiy/releases/tag/v1.0.0"}`))
		case "/empty":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	info, err := checkLatestReleaseAt(context.Background(), srv.URL+"/newer", "1.0.0")
	if err != nil {
		t.Fatalf("newer check failed: %v", err)
	}
	if !info.HasUpdate || info.LatestTag != "v1.2.0" || info.ReleaseURL != "https://github.com/KHWLGH/aicsiy/releases/tag/v1.2.0" {
		t.Fatalf("unexpected newer UpdateInfo: %+v", info)
	}

	info, err = checkLatestReleaseAt(context.Background(), srv.URL+"/same", "1.0.0")
	if err != nil || info.HasUpdate {
		t.Fatalf("same check expected HasUpdate=false, err=nil; got %+v err=%v", info, err)
	}

	info, err = checkLatestReleaseAt(context.Background(), srv.URL+"/empty", "1.0.0")
	if err != nil || info.HasUpdate {
		t.Fatalf("404 check expected graceful up-to-date, got %+v err=%v", info, err)
	}

	if err := OpenExternalURL("javascript:alert(1)"); err == nil {
		t.Fatal("expected OpenExternalURL to reject non-HTTPS scheme")
	}
}

func TestNoUnsafeNewLazyDLLInPlatformPackage(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(".", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "syscall.NewLazyDLL") {
			t.Fatalf("%s still uses unsafe syscall.NewLazyDLL (CWE-427); must use wincom.DLL", e.Name())
		}
	}
}
