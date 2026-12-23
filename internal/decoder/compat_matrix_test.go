package decoder

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aicsiy/internal/archive"
)

func TestCompatFixturesDecodeAndThumbParity(t *testing.T) {
	compatDir := filepath.Clean(filepath.Join("..", "..", "testdata", "compat"))
	entries, err := os.ReadDir(compatDir)
	if err != nil {
		t.Fatalf("missing testdata/compat directory: %v", err)
	}

	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if archive.IsArchiveExt(name) {
			continue
		}
		fullPath := filepath.Join(compatDir, name)
		t.Run(name, func(t *testing.T) {
			asset, err := Decode(context.Background(), fullPath)
			if err != nil {
				t.Fatalf("Decode(%s) failed: %v", name, err)
			}
			if asset == nil || asset.Width <= 0 || asset.Height <= 0 {
				t.Fatalf("unexpected asset for %s: %+v", name, asset)
			}
			if asset.Bitmap == nil && asset.SVG == nil && asset.AnimDecoder == nil {
				t.Fatalf("no visual data decoded for %s", name)
			}

			// Verify specific high-risk sub-format contracts.
			switch name {
			case "01_layered_rgba.psd":
				if !asset.HasAlpha {
					t.Fatal("expected layered RGBA PSD to preserve transparency")
				}
				raw, _ := os.ReadFile(fullPath)
				if jpg, ok := extractPSDThumbnailJPEG(raw); !ok || len(jpg) < 32 {
					t.Fatalf("expected PSD resource 1036 embedded JPEG thumbnail")
				}
			case "03_cursor_multi.cur":
				if asset.FormatLabel != "CUR" || !asset.HasPages() || asset.PageCount != 2 {
					t.Fatalf("expected 2-page CUR, got label=%q pages=%d", asset.FormatLabel, asset.PageCount)
				}
			case "05_exif_orient6_p3.jpeg":
				if asset.Width != 80 || asset.Height != 120 {
					t.Fatalf("expected EXIF orient 6 portrait 80x120, got %dx%d", asset.Width, asset.Height)
				}
			case "08_multipage_16bit.tiff":
				if !asset.HasPages() || asset.PageCount != 2 {
					t.Fatalf("expected 2-page TIFF, got pages=%d", asset.PageCount)
				}
				p1, err := asset.LoadPage(1)
				if err != nil || p1 == nil || p1.Width != 32 || p1.Height != 32 {
					t.Fatalf("expected TIFF page 1 32x32, got p1=%+v err=%v", p1, err)
				}
			case "11_animated_vp8x.webp":
				if asset.Format != FormatWebPAnimated || asset.AnimDecoder == nil {
					t.Fatalf("expected animated WebP, got %+v", asset)
				}
			case "13_hdr_pq_16bit.png":
				if asset.CICPTransfer != 16 {
					t.Fatalf("expected HDR PQ transfer=16, got %d", asset.CICPTransfer)
				}
			case "14_tall_webtoon_tile.png":
				if !asset.Oversized || asset.OrigHeight != 14000 {
					t.Fatalf("expected oversized 14000px tall PNG, got oversized=%v origH=%d", asset.Oversized, asset.OrigHeight)
				}
			case "17_exr_preview.exr":
				raw, _ := os.ReadFile(fullPath)
				if prev, ok := extractEXRPreview(raw); !ok || prev == nil || prev.Bounds().Dx() != 16 {
					t.Fatalf("expected OpenEXR preview attribute 16x12, got ok=%v prev=%v", ok, prev)
				}
			}

			for _, side := range []int{128, 256} {
				th, err := DecodeThumbnail(context.Background(), fullPath, side)
				if err != nil || th == nil {
					t.Fatalf("DecodeThumbnail(%s, %d) failed: err=%v thumb=%v", name, side, err, th)
				}
				tb := th.Bounds()
				if tb.Dx() <= 0 || tb.Dy() <= 0 || max(tb.Dx(), tb.Dy()) > side {
					t.Fatalf("unexpected thumb bounds for %s (side=%d): %v", name, side, tb)
				}
				visible := 0
				for i := 0; i+3 < len(th.Pix); i += 4 {
					if th.Pix[i+3] > 0 && (th.Pix[i] > 0 || th.Pix[i+1] > 0 || th.Pix[i+2] > 0) {
						visible++
					}
				}
				if visible == 0 {
					t.Fatalf("DecodeThumbnail(%s, %d) produced empty/blank thumbnail", name, side)
				}
				// Check aspect-ratio parity between asset and thumbnail (catches orientation bugs like EXIF 6!).
				if asset.OrigWidth > 0 && asset.OrigHeight > 0 && tb.Dx() >= 16 && tb.Dy() >= 16 {
					aRatio := float64(asset.OrigWidth) / float64(asset.OrigHeight)
					tRatio := float64(tb.Dx()) / float64(tb.Dy())
					if math.Abs(aRatio-tRatio)/max(aRatio, tRatio) > 0.15 {
						t.Fatalf("%s orientation/aspect mismatch: asset=%dx%d (%.2f) thumb=%dx%d (%.2f)",
							name, asset.OrigWidth, asset.OrigHeight, aRatio, tb.Dx(), tb.Dy(), tRatio)
					}
				}
			}
			_ = ext
		})
	}
}

func TestCompatArchiveEntryEmbeddedThumb(t *testing.T) {
	cbzPath, err := filepath.Abs(filepath.Join("..", "..", "testdata", "compat", "20_comic.cbz"))
	if err != nil {
		t.Fatal(err)
	}
	sess, err := archive.DefaultManager.Open(context.Background(), cbzPath, "", func(string) bool { return true })
	if err != nil {
		t.Fatalf("Open(%s) failed: %v", cbzPath, err)
	}
	defer archive.DefaultManager.CloseSession(cbzPath)
	var jpegEntry string
	for _, entry := range sess.Entries() {
		if strings.HasSuffix(strings.ToLower(entry.Path), ".jpeg") {
			jpegEntry = archive.JoinVirtualPath(cbzPath, entry.Path)
			break
		}
	}
	if jpegEntry == "" {
		t.Fatal("missing .jpeg entry inside 20_comic.cbz")
	}
	th, err := DecodeThumbnail(context.Background(), jpegEntry, 128)
	if err != nil || th == nil {
		t.Fatalf("DecodeThumbnail(%s) failed: %v", jpegEntry, err)
	}
	if th.Bounds().Dx() >= th.Bounds().Dy() {
		t.Fatalf("expected portrait thumbnail for EXIF-6 JPEG inside archive, got %v", th.Bounds())
	}
}

func TestCompatMalformedFixturesNoPanic(t *testing.T) {
	malDir := filepath.Clean(filepath.Join("..", "..", "testdata", "compat", "malformed"))
	entries, err := os.ReadDir(malDir)
	if err != nil {
		t.Fatalf("missing testdata/compat/malformed directory: %v", err)
	}
	for _, e := range entries {
		name := e.Name()
		fullPath := filepath.Join(malDir, name)
		t.Run(name, func(t *testing.T) {
			raw, _ := os.ReadFile(fullPath)
			sniffed := Sniff(raw, fullPath)
			if name == "png_disguised_as.jpg" {
				if sniffed != FormatPNG {
					t.Fatalf("expected magic-byte sniff FormatPNG for disguised file, got %q", sniffed)
				}
				asset, err := Decode(context.Background(), fullPath)
				if err != nil || asset == nil {
					t.Fatalf("expected disguised PNG to decode cleanly via magic bytes, got err=%v", err)
				}
				return
			}
			// All other malformed files must fail gracefully without panicking.
			_, _ = Decode(context.Background(), fullPath)
			_, _ = DecodeThumbnail(context.Background(), fullPath, 128)
			_ = bytes.Equal(raw, nil)
		})
	}
}
