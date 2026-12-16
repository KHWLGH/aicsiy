package decoder

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aicsiy/internal/imgmeta"
)

func TestRepositoryHighResFormatSamplesCompatibility(t *testing.T) {
	samplesDir := filepath.Clean(filepath.Join("..", "..", "testdata", "samples"))
	entries, err := os.ReadDir(samplesDir)
	if err != nil {
		t.Fatalf("missing repository sample suite at %s: %v", samplesDir, err)
	}

	requiredExts := []string{
		".jpg", ".png", ".webp", ".bmp", ".tif", ".svg", ".gif", ".apng",
		".avif", ".heic", ".heif", ".jxl",
		".exr", ".dds", ".tga", ".ico", ".qoi", ".kra", ".jxr",
		".cr2", ".cr3", ".nef", ".arw", ".dng", ".raf", ".orf", ".rw2", ".pef",
	}
	seenExt := make(map[string]string, len(requiredExts))

	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if ext == ".md" || ext == ".txt" || ext == ".json" {
			continue
		}
		seenExt[ext] = name
		fullPath := filepath.Join(samplesDir, name)

		t.Run(name, func(t *testing.T) {
			st, err := os.Stat(fullPath)
			if err != nil {
				t.Fatal(err)
			}
			asset, err := Decode(context.Background(), fullPath)
			if err != nil {
				t.Fatalf("Decode(%s) failed: %v", name, err)
			}
			if asset == nil || asset.Width < 200 || asset.Height < 200 {
				t.Fatalf("unexpected dimensions for %s: %+v", name, asset)
			}
			if asset.Bitmap == nil && asset.SVG == nil && asset.AnimDecoder == nil {
				t.Fatalf("no visual representation decoded for %s: %+v", name, asset)
			}
			if ext == ".svg" {
				if asset.SVG == nil || asset.Bitmap == nil {
					t.Fatalf("expected both live vector SVG and fallback Bitmap for %s", name)
				}
				if len(asset.SVGUnsupported) > 0 {
					t.Fatalf("expected 0 unrendered SVG features for %s, got %v", name, asset.SVGUnsupported)
				}
			}
			if ext == ".gif" || ext == ".apng" {
				if asset.AnimDecoder == nil {
					t.Fatalf("expected multi-frame AnimDecoder for %s, got format=%s", name, asset.Format)
				}
			}
			if ext == ".exr" && asset.HasAlpha {
				t.Fatalf("expected unpopulated all-zero EXR alpha to normalize opaque for %s", name)
			}

			thumb, err := DecodeThumbnail(context.Background(), fullPath, 128)
			if err != nil || thumb == nil {
				t.Fatalf("DecodeThumbnail(%s) failed: err=%v thumb=%v", name, err, thumb)
			}
			visiblePx := 0
			for i := 0; i+3 < len(thumb.Pix); i += 4 {
				if thumb.Pix[i+3] > 0 && (thumb.Pix[i] > 0 || thumb.Pix[i+1] > 0 || thumb.Pix[i+2] > 0) {
					visiblePx++
				}
			}
			if visiblePx == 0 {
				t.Fatalf("DecodeThumbnail(%s) produced completely empty/transparent thumbnail (%dx%d)", name, thumb.Bounds().Dx(), thumb.Bounds().Dy())
			}

			var camInfo string
			if isRAWCandidateExt(fullPath) {
				if !asset.PreviewOnly && max(asset.Width, asset.Height) < 2000 {
					t.Fatalf("developed RAW should have full sensor resolution for %s, got %dx%d", name, asset.Width, asset.Height)
				}
				f, err := os.Open(fullPath)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if meta, ok := imgmeta.Read(f, st.Size()); !ok || (meta.Make == "" && meta.Model == "") {
					t.Fatalf("expected camera Make/Model EXIF metadata for RAW sample %s, got ok=%v meta=%+v", name, ok, meta)
				} else {
					camInfo = meta.Make + " / " + meta.Model
				}
			}
			t.Logf("%s: format=%s(%s) %dx%d %dbit size=%dKB anim=%v previewOnly=%v cam=%q",
				name, asset.Format, asset.FormatLabel, asset.Width, asset.Height, asset.BitDepth, st.Size()/1024, asset.AnimDecoder != nil, asset.PreviewOnly, camInfo)
		})
	}

	for _, req := range requiredExts {
		if _, ok := seenExt[req]; !ok {
			t.Errorf("sample suite missing required format extension %s", req)
		}
	}
}
