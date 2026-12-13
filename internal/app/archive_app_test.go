package app

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"aicsiy/internal/archive"
	"aicsiy/internal/decoder"
)

func makeTestPNG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestStateArchiveBrowseAndReadOnlyGuard(t *testing.T) {
	tmpDir := t.TempDir()
	cbzPath := filepath.Join(tmpDir, "gallery.cbz")

	png1 := makeTestPNG(t, 64, 48, color.RGBA{R: 220, G: 40, B: 40, A: 255})
	png2 := makeTestPNG(t, 80, 60, color.RGBA{R: 40, G: 180, B: 80, A: 255})

	f, err := os.Create(cbzPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w1, _ := zw.Create("page_01.png")
	_, _ = w1.Write(png1)
	w2, _ := zw.Create("sub/page_02.png")
	_, _ = w2.Write(png2)
	w3, _ := zw.Create("notes.txt")
	_, _ = w3.Write([]byte("ignore me"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	st := NewState(nil)
	defer st.CloseImage()

	if !st.OpenPathsFast([]string{cbzPath}) {
		t.Fatalf("OpenPathsFast(%s) returned false", cbzPath)
	}
	if !st.Playlist.IsArchive() || !st.Playlist.IsReadOnly() {
		t.Fatal("expected playlist to be in read-only archive mode")
	}
	if st.Playlist.Len() != 2 {
		t.Fatalf("expected 2 images in archive playlist, got %d", st.Playlist.Len())
	}

	cur := st.Playlist.Current()
	if !archive.IsVirtualPath(cur) {
		t.Fatalf("expected virtual path, got %q", cur)
	}
	asset, err := decoder.Decode(context.Background(), cur)
	if err != nil || asset == nil {
		t.Fatalf("decoder.Decode(%q) failed: %v", cur, err)
	}
	if asset.Width != 64 || asset.Height != 48 {
		t.Fatalf("unexpected decoded dimensions %dx%d, want 64x48", asset.Width, asset.Height)
	}
	asset.Close()

	thumb, err := decoder.DecodeThumbnail(context.Background(), cur, 32)
	if err != nil || thumb == nil {
		t.Fatalf("decoder.DecodeThumbnail(%q) failed: %v", cur, err)
	}

	// Read-only guard: renaming inside an archive must fail cleanly.
	if _, err := st.RenameCurrent("hack.png"); err == nil {
		t.Fatal("expected RenameCurrent to fail inside an archive")
	}

	// Navigating to second image works cleanly.
	if !st.NextImage() {
		t.Fatal("expected NextImage to advance to page_02.png")
	}
	if got := archive.DisplayName(st.Playlist.Current()); got != "page_02.png" {
		t.Fatalf("expected page_02.png, got %q", got)
	}
	empty := t.TempDir()
	if err := st.OpenPath(empty); err != nil {
		t.Fatal(err)
	}
	if st.OpenPaths([]string{empty, filepath.Join(empty, "missing.jpg")}) {
		t.Fatal("empty selection reported success")
	}
	emptyZip := filepath.Join(empty, "empty.zip")
	var contents bytes.Buffer
	if err := zip.NewWriter(&contents).Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(emptyZip, contents.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	var openErr error
	st.OnArchiveOpenError = func(err error) { openErr = err }
	if st.OpenPathsFast([]string{emptyZip}) || !errors.Is(openErr, archive.ErrNoImages) {
		t.Fatalf("expected empty archive error, got %v", openErr)
	}
	if got, err := archive.ReadEntry(context.Background(), st.Playlist.Current(), 4096); err != nil || !bytes.Equal(got, png2) {
		t.Fatalf("failed switch lost current archive page: %v", err)
	}

	// Closing image tears down the active archive session.
	st.CloseImage()
	if archive.ActiveSession(cbzPath) != nil {
		t.Fatal("expected archive session to be closed on CloseImage")
	}
}

func TestStateEncryptedSolid7zFlow(t *testing.T) {
	cli, ok := archive.DetectActiveCLI()
	if !ok {
		t.Skip("7z/NanaZipC CLI not installed; skipping encrypted 7z state test")
	}
	tmpDir := t.TempDir()
	p1 := filepath.Join(tmpDir, "01.png")
	p2 := filepath.Join(tmpDir, "02.png")
	_ = os.WriteFile(p1, makeTestPNG(t, 40, 30, color.RGBA{R: 10, G: 120, B: 240, A: 255}), 0o600)
	_ = os.WriteFile(p2, makeTestPNG(t, 50, 35, color.RGBA{R: 240, G: 200, B: 20, A: 255}), 0o600)

	arc7z := filepath.Join(tmpDir, "locked.7z")
	cmd := exec.Command(cli.Path, "a", "-t7z", "-ms=on", "-mhe=on", "-pTopSecret42", arc7z, p1, p2)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create 7z failed: %v\n%s", err, string(out))
	}

	st := NewState(nil)
	defer st.CloseImage()

	pwdPrompts := 0
	lastWrong := false
	st.OnArchivePasswordRequired = func(_, _ string, wrong bool) {
		pwdPrompts++
		lastWrong = wrong
	}

	// 1. Opening without password triggers password callback.
	err := st.OpenArchive(arc7z, "")
	if !errors.Is(err, archive.ErrPasswordRequired) {
		t.Fatalf("expected ErrPasswordRequired, got %v", err)
	}
	if pwdPrompts != 1 || lastWrong {
		t.Fatalf("expected 1 prompt with wrong=false, got prompts=%d wrong=%v", pwdPrompts, lastWrong)
	}

	// 2. Submitting wrong password triggers wrong=true.
	err = st.SubmitArchivePassword(arc7z, "", "WrongPass")
	if !errors.Is(err, archive.ErrWrongPassword) {
		t.Fatalf("expected ErrWrongPassword, got %v", err)
	}
	if pwdPrompts != 2 || !lastWrong {
		t.Fatalf("expected 2 prompts with wrong=true, got prompts=%d wrong=%v", pwdPrompts, lastWrong)
	}

	// 3. Submitting right password opens archive and decodes real image.
	if err := st.SubmitArchivePassword(arc7z, "", "TopSecret42"); err != nil {
		t.Fatalf("SubmitArchivePassword with right password failed: %v", err)
	}
	if !st.Playlist.IsArchive() || !st.Playlist.IsArchiveEncrypted() || !st.Playlist.IsArchiveSolid() {
		t.Fatalf("expected encrypted solid archive state, got arc=%v enc=%v solid=%v",
			st.Playlist.IsArchive(), st.Playlist.IsArchiveEncrypted(), st.Playlist.IsArchiveSolid())
	}
	asset, err := decoder.Decode(context.Background(), st.Playlist.Current())
	if err != nil || asset == nil || asset.Width != 40 || asset.Height != 30 {
		t.Fatalf("failed to decode encrypted 7z entry: asset=%v err=%v", asset, err)
	}
	asset.Close()
}

func TestArchiveMultiChapterNaturalOrder(t *testing.T) {
	tmpDir := t.TempDir()
	cbzPath := filepath.Join(tmpDir, "manga.cbz")
	f, err := os.Create(cbzPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, name := range []string{
		"Ch10/001.png",
		"Ch2/002.png",
		"Ch2/001.png",
		"Ch1/002.png",
		"Ch1/001.png",
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(makeTestPNG(t, 16, 16, color.RGBA{R: 120, A: 255}))
	}
	_ = zw.Close()
	_ = f.Close()

	st := NewState(nil)
	defer st.CloseImage()
	if err := st.OpenArchive(cbzPath, ""); err != nil {
		t.Fatalf("OpenArchive failed: %v", err)
	}
	want := []string{"Ch1/001.png", "Ch1/002.png", "Ch2/001.png", "Ch2/002.png", "Ch10/001.png"}
	checkOrder := func(phase string) {
		t.Helper()
		files := st.Playlist.Files()
		if len(files) != len(want) {
			t.Fatalf("%s: got %d files, want %d", phase, len(files), len(want))
		}
		for i, vp := range files {
			_, inner, ok := archive.SplitVirtualPath(vp)
			if !ok || inner != want[i] {
				t.Fatalf("%s: index %d got %q, want %q (all=%v)", phase, i, inner, want[i], files)
			}
		}
	}
	checkOrder("initial open")
	st.SetSort(SortByName, false)
	checkOrder("after SetSort(SortByName)")
}
