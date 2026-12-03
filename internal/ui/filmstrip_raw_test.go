package ui

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"

	myui "github.com/egoist/mygo/ui"
)

func TestFilmstripRAWStaysOnJPEGPreviewWithoutJumping(t *testing.T) {
	dir := t.TempDir()
	aPath, bPath := filepath.Join(dir, "a.orf"), filepath.Join(dir, "b.orf")
	blue := color.NRGBA{B: 255, A: 255}
	green := color.NRGBA{G: 255, A: 255}
	orange := color.NRGBA{R: 255, G: 128, A: 255}
	red := color.NRGBA{R: 255, A: 255}
	bluePreview := solidFilmstripImage(blue)
	writeFilmstripRAW(t, aPath, bluePreview)
	writeFilmstripRAW(t, bPath, solidFilmstripImage(green))

	previewA := decoder.AssetFromImage(aPath, decoder.FormatRAW, "ORF RAW", 0, bluePreview)
	previewA.PreviewOnly = true
	developedA := decoder.AssetFromImage(aPath, decoder.FormatRAW, "ORF RAW", 0, solidFilmstripImage(orange))
	developedB := decoder.AssetFromImage(bPath, decoder.FormatRAW, "ORF RAW", 0, solidFilmstripImage(red))
	releaseDevelopment := make(chan struct{})
	updates := make(chan string, 3)
	st := app.NewState(nil)
	st.Settings.ReduceTransparency = true
	st.Settings.ShowFilmstrip = false
	st.Cache = cache.NewRingCache(1, 1, func(ctx context.Context, path string) (*decoder.Asset, error) {
		select {
		case <-releaseDevelopment:
			if path == aPath {
				return developedA, nil
			}
			return developedB, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}, func(path string) { updates <- path }, func(_ context.Context, path string) (*decoder.Asset, error) {
		if path == aPath {
			return previewA, nil
		}
		return nil, nil
	})
	t.Cleanup(st.Cache.Clear)
	if !st.OpenPaths([]string{aPath, bPath}) || st.Playlist.Len() != 2 {
		t.Fatal("could not open the two RAW fixtures")
	}
	waitFilmstripRingUpdate(t, updates, aPath)
	if state, asset, _ := st.CurrentAsset(); state != cache.StateLoading || asset != previewA {
		t.Fatalf("expected the progressive RAW preview, got state %v and asset %p", state, asset)
	}

	uiApp := NewAppUI(st)
	t.Cleanup(uiApp.thumbStore.Clear)
	tester := myui.NewTester(uiApp.View, 640, 480)
	tester.Frame()
	if got := uiApp.thumbStore.Image(aPath); got != previewA.Thumb {
		t.Fatal("stage did not seed ThumbStore from its progressive preview with the filmstrip hidden")
	}
	assertFilmstripColor(t, "preview stage", pixelNRGBA(tester.Image(), 320, 240), blue)
	st.Settings.ShowFilmstrip = true
	tester.Frame()
	tester.Advance(150 * time.Millisecond)
	assertFilmstripSlot(t, tester, "Thumb 1", blue)

	close(releaseDevelopment)
	waitFilmstripRingUpdate(t, updates, aPath)
	waitFilmstripRingUpdate(t, updates, bPath)
	if state, asset, _ := st.Cache.Get(bPath); state != cache.StateReady || asset != developedB {
		t.Fatalf("expected the developed neighbor in RingCache, got state %v and asset %p", state, asset)
	}
	// Force a fresh disk thumbnail lookup with the developed neighbor already resident.
	uiApp.thumbStore.Invalidate(bPath)
	tester.Frame()
	assertFilmstripColor(t, "developed stage", pixelNRGBA(tester.Image(), 320, 240), orange)
	assertFilmstripSlot(t, tester, "Thumb 1", blue)
	if got := uiApp.thumbStore.Image(aPath); got != previewA.Thumb {
		t.Fatal("developed RAW replaced the embedded preview in ThumbStore")
	}

	deadline := time.Now().Add(3 * time.Second)
	for uiApp.thumbStore.Image(bPath) == nil {
		if uiApp.thumbStore.Failed(bPath) || time.Now().After(deadline) {
			t.Fatal("neighbor's embedded thumbnail did not load into ThumbStore")
		}
		time.Sleep(5 * time.Millisecond)
	}
	tester.Frame()
	assertFilmstripSlot(t, tester, "Thumb 2", green)

	st.Cache.SyncWindow([]string{bPath})
	if state, _, _ := st.Cache.Get(aPath); state != cache.StateEmpty {
		t.Fatalf("expected the active RAW to be evicted from RingCache, got state %v", state)
	}
	tester.Frame()
	assertFilmstripSlot(t, tester, "Thumb 1", blue)
}

func TestFilmstripNonRAWStillSeedsFromRingCache(t *testing.T) {
	dir := t.TempDir()
	aPath, bPath := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png")
	// Playlist opening needs files on disk, but the empty files cannot supply thumbnails.
	for _, path := range []string{aPath, bPath} {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	blue := color.NRGBA{B: 255, A: 255}
	green := color.NRGBA{G: 255, A: 255}
	a := decoder.AssetFromImage(aPath, decoder.FormatPNG, "PNG", 0, solidFilmstripImage(blue))
	b := decoder.AssetFromImage(bPath, decoder.FormatPNG, "PNG", 0, solidFilmstripImage(green))
	updates := make(chan string, 2)
	st := app.NewState(nil)
	st.Settings.ReduceTransparency = true
	st.Settings.ShowFilmstrip = true
	st.Cache = cache.NewRingCache(1, 1, func(_ context.Context, path string) (*decoder.Asset, error) {
		if path == aPath {
			return a, nil
		}
		return b, nil
	}, func(path string) { updates <- path })
	t.Cleanup(st.Cache.Clear)
	if !st.OpenPaths([]string{aPath, bPath}) || st.Playlist.Len() != 2 {
		t.Fatal("could not open the two PNG fixtures")
	}
	waitFilmstripRingUpdate(t, updates, aPath)
	waitFilmstripRingUpdate(t, updates, bPath)

	uiApp := NewAppUI(st)
	t.Cleanup(uiApp.thumbStore.Clear)
	tester := myui.NewTester(uiApp.View, 640, 480)
	tester.Frame()
	if got := uiApp.thumbStore.Image(bPath); got != b.Thumb {
		t.Fatal("filmstrip did not seed the neighbor PNG thumbnail from RingCache on the first frame")
	}
	tester.Advance(150 * time.Millisecond)
	assertFilmstripSlot(t, tester, "Thumb 2", green)
}

func solidFilmstripImage(c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 200, 160))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	return img
}

func writeFilmstripRAW(t *testing.T, path string, img image.Image) {
	t.Helper()
	var raw bytes.Buffer
	raw.WriteString("IIRO")
	raw.Write(make([]byte, 28))
	if err := jpeg.Encode(&raw, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func waitFilmstripRingUpdate(t *testing.T, updates <-chan string, path string) {
	t.Helper()
	select {
	case got := <-updates:
		if got != path {
			t.Fatalf("RingCache updated %q, want %q", got, path)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for RingCache to update %q", path)
	}
}

func assertFilmstripSlot(t *testing.T, tester *myui.Tester, label string, want color.NRGBA) {
	t.Helper()
	r, ok := tester.Find(label)
	if !ok {
		t.Fatalf("filmstrip slot %q is missing", label)
	}
	got := pixelNRGBA(tester.Image(), int(r.X+r.W/2), int(r.Y+r.H/2))
	assertFilmstripColor(t, label, got, want)
}

func assertFilmstripColor(t *testing.T, label string, got, want color.NRGBA) {
	t.Helper()
	// Allow minor differences from JPEG quantization and rendering.
	if got.A != want.A || math.Abs(float64(got.R)-float64(want.R)) > 3 ||
		math.Abs(float64(got.G)-float64(want.G)) > 3 || math.Abs(float64(got.B)-float64(want.B)) > 3 {
		t.Fatalf("%s center = %v, want %v", label, got, want)
	}
}
