package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
