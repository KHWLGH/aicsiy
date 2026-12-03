package decoder

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"aicsiy/internal/imgmeta"
)

func TestDecodeThumbnailRAWPrefersEmbeddedJPEGOverFullDevelop(t *testing.T) {
	var raw bytes.Buffer
	raw.WriteString("IIRO")
	raw.Write(make([]byte, 28)) // No IFD entries point to the JPEG.
	src := image.NewNRGBA(image.Rect(0, 0, 200, 160))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.NRGBA{G: 255, A: 255}), image.Point{}, draw.Src)
	if err := jpeg.Encode(&raw, src, nil); err != nil {
		t.Fatal(err)
	}
	if jpg, err := imgmeta.ExtractRAWPreviewReader(bytes.NewReader(raw.Bytes()), int64(raw.Len()), maxRawPreviewBytes); err == nil || len(jpg) != 0 {
		t.Fatalf("fixture must require the full-file JPEG scan, reader returned %d bytes and %v", len(jpg), err)
	}
	path := filepath.Join(t.TempDir(), "scan-preview.orf")
	if err := os.WriteFile(path, raw.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	developCalls := 0
	replaceRAWSourceDecoder(t, func(context.Context, string, []byte) (image.Image, error) {
		developCalls++
		return nil, fmt.Errorf("unexpected RAW development for %s", path)
	})

	thumb, err := DecodeThumbnail(t.Context(), path, 128)
	if developCalls != 0 {
		t.Fatalf("RAW source decoder called %d times, want 0", developCalls)
	}
	if err != nil || thumb == nil {
		t.Fatalf("DecodeThumbnail returned %v, %v", thumb, err)
	}
	if want := image.Rect(0, 0, 128, 102); thumb.Bounds() != want {
		t.Fatalf("thumbnail bounds = %v, want %v", thumb.Bounds(), want)
	}
	if got := thumb.NRGBAAt(64, 51); got.G < 252 || got.R > 3 || got.B > 3 || got.A != 255 {
		t.Fatalf("thumbnail center = %v, want embedded JPEG green", got)
	}
}

func TestDecodeThumbnailRAWFallbackWhenNoEmbeddedJPEG(t *testing.T) {
	path := filepath.Join(t.TempDir(), "no-preview.orf")
	raw := make([]byte, 32)
	copy(raw, "IIRO")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	magenta := color.NRGBA{R: 255, B: 255, A: 255}
	src := image.NewNRGBA(image.Rect(0, 0, 160, 160))
	draw.Draw(src, src.Bounds(), image.NewUniform(magenta), image.Point{}, draw.Src)
	developCalls := 0
	replaceRAWSourceDecoder(t, func(context.Context, string, []byte) (image.Image, error) {
		developCalls++
		return src, nil
	})

	thumb, err := DecodeThumbnail(t.Context(), path, 128)
	if err != nil || thumb == nil {
		t.Fatalf("DecodeThumbnail returned %v, %v", thumb, err)
	}
	if developCalls != 1 {
		t.Fatalf("RAW source decoder called %d times, want 1", developCalls)
	}
	if want := image.Rect(0, 0, 128, 128); thumb.Bounds() != want {
		t.Fatalf("thumbnail bounds = %v, want %v", thumb.Bounds(), want)
	}
	if got := thumb.NRGBAAt(64, 64); got != magenta {
		t.Fatalf("thumbnail center = %v, want %v", got, magenta)
	}
}

func replaceRAWSourceDecoder(t *testing.T, handler SourceHandler) {
	t.Helper()
	registryMu.Lock()
	previous := sourceDecoders[FormatRAW]
	sourceDecoders[FormatRAW] = handler
	registryMu.Unlock()
	t.Cleanup(func() {
		registryMu.Lock()
		sourceDecoders[FormatRAW] = previous
		registryMu.Unlock()
	})
}
