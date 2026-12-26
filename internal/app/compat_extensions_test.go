package app

import (
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"

	"aicsiy/internal/archive"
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

func TestMacOSInfoPlistCoversAll37ImageAnd11ArchiveExtensions(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", ".."))
	raw, err := os.ReadFile(filepath.Join(root, "packaging", "macos", "Info.plist.tmpl"))
	if err != nil {
		t.Fatalf("read packaging/macos/Info.plist.tmpl: %v", err)
	}
	if !strings.Contains(string(raw), "__VERSION__") {
		t.Fatal("Info.plist.tmpl must contain __VERSION__ placeholder")
	}

	var parseNode func(dec *xml.Decoder, endName string) (any, error)
	parseNode = func(dec *xml.Decoder, endName string) (any, error) {
		switch endName {
		case "dict":
			m := make(map[string]any)
			var curKey string
			for {
				tok, err := dec.Token()
				if err != nil {
					return nil, err
				}
				switch tt := tok.(type) {
				case xml.StartElement:
					if tt.Name.Local == "key" {
						var k string
						if err := dec.DecodeElement(&k, &tt); err != nil {
							return nil, err
						}
						curKey = k
					} else {
						v, err := parseNode(dec, tt.Name.Local)
						if err != nil {
							return nil, err
						}
						m[curKey] = v
					}
				case xml.EndElement:
					if tt.Name.Local == "dict" {
						return m, nil
					}
				}
			}
		case "array":
			var arr []any
			for {
				tok, err := dec.Token()
				if err != nil {
					return nil, err
				}
				switch tt := tok.(type) {
				case xml.StartElement:
					v, err := parseNode(dec, tt.Name.Local)
					if err != nil {
						return nil, err
					}
					arr = append(arr, v)
				case xml.EndElement:
					if tt.Name.Local == "array" {
						return arr, nil
					}
				}
			}
		case "string":
			var s string
			if err := dec.DecodeElement(&s, &xml.StartElement{Name: xml.Name{Local: "string"}}); err != nil {
				return nil, err
			}
			return s, nil
		case "true":
			return true, dec.Skip()
		case "false":
			return false, dec.Skip()
		default:
			return nil, dec.Skip()
		}
	}

	dec := xml.NewDecoder(strings.NewReader(string(raw)))
	var rootDict map[string]any
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("parse Info.plist.tmpl XML: %v", err)
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "dict" {
			v, err := parseNode(dec, "dict")
			if err != nil {
				t.Fatalf("parse root plist dict: %v", err)
			}
			rootDict = v.(map[string]any)
			break
		}
	}
	if rootDict == nil {
		t.Fatal("missing root <dict> in Info.plist.tmpl")
	}
	if gotMin, _ := rootDict["LSMinimumSystemVersion"].(string); gotMin == "" {
		t.Fatal("missing LSMinimumSystemVersion in Info.plist.tmpl")
	}

	docTypes, _ := rootDict["CFBundleDocumentTypes"].([]any)
	seen := make(map[string]bool)
	var gotExts []string
	for _, entry := range docTypes {
		d, _ := entry.(map[string]any)
		exts, _ := d["CFBundleTypeExtensions"].([]any)
		for _, e := range exts {
			s := strings.ToLower(strings.TrimSpace(e.(string)))
			if s != "" && !seen[s] {
				seen[s] = true
				gotExts = append(gotExts, s)
			}
		}
	}
	sort.Strings(gotExts)

	wantSet := make(map[string]bool)
	var want []string
	for _, e := range SupportedExtensions() {
		if !wantSet[e] {
			wantSet[e] = true
			want = append(want, e)
		}
	}
	for _, e := range archive.ArchiveExtensions() {
		if !wantSet[e] {
			wantSet[e] = true
			want = append(want, e)
		}
	}
	sort.Strings(want)
	if !reflect.DeepEqual(gotExts, want) {
		t.Fatalf("Info.plist.tmpl CFBundleTypeExtensions mismatch:\ngot (%d):  %v\nwant (%d): %v", len(gotExts), gotExts, len(want), want)
	}

	utiDecls, _ := rootDict["UTImportedTypeDeclarations"].([]any)
	utiExts := make(map[string]bool)
	for _, entry := range utiDecls {
		d, _ := entry.(map[string]any)
		tags, _ := d["UTTypeTagSpecification"].(map[string]any)
		exts, _ := tags["public.filename-extension"].([]any)
		for _, e := range exts {
			utiExts[strings.ToLower(strings.TrimSpace(e.(string)))] = true
		}
	}
	for _, req := range []string{"jxl", "jxr", "wdp", "hdp", "dds", "qoi", "kra", "cr3", "cbz", "cb7", "cbr", "7z", "rar", "tzst"} {
		if !utiExts[req] {
			t.Fatalf("UTImportedTypeDeclarations missing extension %q", req)
		}
	}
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
