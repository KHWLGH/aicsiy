package app

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"

	"aicsiy/internal/platform"
)

func TestAll37SupportedExtensionsHaveRealFixtures(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", ".."))
	seen := make(map[string]string)
	for _, sub := range []string{filepath.Join("testdata", "samples"), filepath.Join("testdata", "compat")} {
		dir := filepath.Join(root, sub)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("missing fixture directory %s: %v", dir, err)
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext == ".md" || ext == ".txt" || ext == ".json" || ext == "" {
				continue
			}
			if _, ok := seen[ext]; !ok {
				seen[ext] = filepath.Join(sub, e.Name())
			}
		}
	}

	var missing []string
	total := 0
	for _, grp := range SupportedFormatGroups() {
		for _, ext := range grp.Exts {
			total++
			if _, ok := seen[strings.ToLower(ext)]; !ok {
				missing = append(missing, ext)
			}
		}
	}
	if len(missing) > 0 {
		t.Fatalf("missing real fixtures for %d/%d supported extensions: %v", len(missing), total, missing)
	}
	t.Logf("Verified real fixture coverage for %d/%d supported image extensions", total, total)
}

func Test37ExtensionsConsistentAcrossPlaylistWinAssocInnoAndWinget(t *testing.T) {
	want := SupportedExtensions() // sorted, without leading dot
	if len(want) != 37 {
		t.Fatalf("SupportedExtensions() len = %d, want 37", len(want))
	}

	root := filepath.Clean(filepath.Join("..", ".."))

	// 1. packaging/aicsiy.iss: #define Extensions "..."
	issRaw, err := os.ReadFile(filepath.Join(root, "packaging", "aicsiy.iss"))
	if err != nil {
		t.Fatalf("read packaging/aicsiy.iss: %v", err)
	}
	mIss := regexp.MustCompile(`(?m)^#define\s+Extensions\s+"([^"]+)"`).FindStringSubmatch(string(issRaw))
	if len(mIss) < 2 {
		t.Fatal("missing #define Extensions in packaging/aicsiy.iss")
	}
	issExts := strings.Fields(strings.ToLower(mIss[1]))
	sort.Strings(issExts)
	if !reflect.DeepEqual(issExts, want) {
		t.Fatalf("packaging/aicsiy.iss extensions mismatch:\ngot:  %v\nwant: %v", issExts, want)
	}

	// 2. packaging/winget/aicsiy.aicsiy.installer.yaml: FileExtensions list
	wgRaw, err := os.ReadFile(filepath.Join(root, "packaging", "winget", "aicsiy.aicsiy.installer.yaml"))
	if err != nil {
		t.Fatalf("read winget installer yaml: %v", err)
	}
	wgMatches := regexp.MustCompile(`(?m)^  - ([a-z0-9]+)\r?$`).FindAllStringSubmatch(string(wgRaw), -1)
	wgExts := make([]string, 0, len(wgMatches))
	for _, mm := range wgMatches {
		wgExts = append(wgExts, strings.ToLower(mm[1]))
	}
	sort.Strings(wgExts)
	if !reflect.DeepEqual(wgExts, want) {
		t.Fatalf("winget installer FileExtensions mismatch:\ngot:  %v\nwant: %v", wgExts, want)
	}

	// 3. internal/platform/winassoc_windows.go: supportedImageExtsWin
	if runtime.GOOS == "windows" {
		rawWin := platform.SupportedImageExtensionsWindows()
		winExts := make([]string, 0, len(rawWin))
		for _, e := range rawWin {
			winExts = append(winExts, strings.ToLower(strings.TrimPrefix(e, ".")))
		}
		sort.Strings(winExts)
		if !reflect.DeepEqual(winExts, want) {
			t.Fatalf("winassoc_windows.go extensions mismatch:\ngot:  %v\nwant: %v", winExts, want)
		}
	} else {
		// Cross-platform static check on winassoc_windows.go source so Linux/macOS CI catches drift too.
		waRaw, err := os.ReadFile(filepath.Join(root, "internal", "platform", "winassoc_windows.go"))
		if err != nil {
			t.Fatalf("read winassoc_windows.go: %v", err)
		}
		mWA := regexp.MustCompile(`(?s)supportedImageExtsWin\s*=\s*\[\]string\{([^}]+)\}`).FindStringSubmatch(string(waRaw))
		if len(mWA) < 2 {
			t.Fatal("missing supportedImageExtsWin in winassoc_windows.go")
		}
		extMatches := regexp.MustCompile(`"\.([a-z0-9]+)"`).FindAllStringSubmatch(mWA[1], -1)
		winExts := make([]string, 0, len(extMatches))
		for _, mm := range extMatches {
			winExts = append(winExts, strings.ToLower(mm[1]))
		}
		sort.Strings(winExts)
		if !reflect.DeepEqual(winExts, want) {
			t.Fatalf("winassoc_windows.go extensions mismatch:\ngot:  %v\nwant: %v", winExts, want)
		}
	}
}
