package archive

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestPathHelpers(t *testing.T) {
	if !IsArchiveExt("book.cbz") || !IsArchiveExt("photo.7Z") || !IsArchiveExt("pack.tar.zst") {
		t.Fatal("expected archive extensions to be recognized")
	}
	if IsArchiveExt("photo.jpg") || IsArchiveExt("book.cbz|01.jpg") {
		t.Fatal("non-archive or virtual path should not be IsArchiveExt")
	}

	vp := JoinVirtualPath(`C:\pics\book.cbz`, "ch1/01.jpg")
	if !IsVirtualPath(vp) {
		t.Fatalf("expected virtual path: %s", vp)
	}
	arc, inner, ok := SplitVirtualPath(vp)
	if !ok || inner != "ch1/01.jpg" || !strings.HasSuffix(arc, "book.cbz") {
		t.Fatalf("unexpected split: arc=%q inner=%q ok=%v", arc, inner, ok)
	}
	if got := DisplayName(vp); got != "01.jpg" {
		t.Fatalf("DisplayName = %q, want 01.jpg", got)
	}
	if got := InnerExt(vp); got != ".jpg" {
		t.Fatalf("InnerExt = %q, want .jpg", got)
	}

	badPaths := []string{
		"../secret.jpg",
		"a/../../b.png",
		"__MACOSX/01.jpg",
		"dir/._01.jpg",
		"dir/.DS_Store",
		"Thumbs.db",
		"dir/",
		"bad|name.jpg",
	}
	for _, bp := range badPaths {
		if clean, ok := SanitizeInnerPath(bp); ok {
			t.Fatalf("expected %q to be rejected, got %q", bp, clean)
		}
	}
	if clean, ok := SanitizeInnerPath(`\sub\01.png`); !ok || clean != "sub/01.png" {
		t.Fatalf("unexpected sanitize result: %q %v", clean, ok)
	}
}

func TestSpillCacheEncryptedZeroPlaintextAndQuota(t *testing.T) {
	sc, err := NewSpillCache(true, 1024)
	if err != nil {
		t.Fatalf("NewSpillCache: %v", err)
	}
	dir := sc.Dir()
	defer sc.Close()

	secretPayload := bytes.Repeat([]byte("PNG-SECRET-HEADER-1234567890"), 10) // 280 bytes
	if err := sc.Put("01.png", secretPayload); err != nil {
		t.Fatalf("Put 01.png: %v", err)
	}

	// Verify on-disk file does NOT contain plaintext bytes.
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 spill file in %s, got %d (err=%v)", dir, len(entries), err)
	}
	diskBytes, err := os.ReadFile(filepath.Join(dir, entries[0].Name()))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if bytes.Contains(diskBytes, []byte("PNG-SECRET-HEADER")) {
		t.Fatal("encrypted spill cache leaked plaintext to disk!")
	}

	got, ok := sc.Get("01.png")
	if !ok || !bytes.Equal(got, secretPayload) {
		t.Fatal("failed to decrypt spill entry")
	}

	// Fill beyond 1024-byte quota to trigger LRU eviction of 01.png.
	for _, name := range []string{"02.png", "03.png", "04.png", "05.png"} {
		if err := sc.Put(name, bytes.Repeat([]byte(name+"-data-"), 25)); err != nil {
			t.Fatalf("Put %s: %v", name, err)
		}
	}
	if sc.UsedBytes() > 1024 {
		t.Fatalf("spill cache exceeded quota: %d > 1024", sc.UsedBytes())
	}
	if _, hit := sc.Get("01.png"); hit {
		t.Fatal("expected oldest entry 01.png to be evicted")
	}

	// Close must delete temp dir completely.
	sc.Close()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("expected temp dir %s to be deleted on Close", dir)
	}
}

func TestZipBackendAndGBKAndSizeLimit(t *testing.T) {
	tmpDir := t.TempDir()
	zipPath := filepath.Join(tmpDir, "test.cbz")

	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)

	// 1. Regular UTF-8 image
	w1, _ := zw.Create("ch1/01.png")
	_, _ = w1.Write([]byte("fake-png-bytes-1"))

	// 2. Non-UTF8 GBK Chinese filename
	gbkName, err := simplifiedchinese.GB18030.NewEncoder().String("画集/封面.jpg")
	if err != nil {
		t.Fatal(err)
	}
	hdr := &zip.FileHeader{Name: gbkName, Method: zip.Deflate}
	// Flags bit 11 intentionally unset (legacy Windows zip)
	w2, _ := zw.CreateHeader(hdr)
	_, _ = w2.Write([]byte("fake-jpg-bytes-2"))

	// 3. Junk & non-image files
	w3, _ := zw.Create("__MACOSX/._01.png")
	_, _ = w3.Write([]byte("junk"))
	w4, _ := zw.Create("readme.txt")
	_, _ = w4.Write([]byte("ignore"))

	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	mgr := NewManager()
	defer mgr.CloseAll()

	isImg := func(p string) bool {
		ext := strings.ToLower(filepath.Ext(p))
		return ext == ".png" || ext == ".jpg"
	}
	sess, err := mgr.Open(context.Background(), zipPath, "", isImg)
	if err != nil {
		t.Fatalf("Open zip: %v", err)
	}
	if sess.Kind() != "zip" {
		t.Fatalf("expected built-in zip backend, got %q", sess.Kind())
	}
	entries := sess.Entries()
	if len(entries) != 2 {
		t.Fatalf("expected 2 image entries, got %d: %+v", len(entries), entries)
	}

	vp1 := JoinVirtualPath(zipPath, "ch1/01.png")
	data1, err := mgr.ReadEntry(context.Background(), vp1, 1024)
	if err != nil || string(data1) != "fake-png-bytes-1" {
		t.Fatalf("ReadEntry 01.png failed: %q err=%v", string(data1), err)
	}

	vp2 := JoinVirtualPath(zipPath, "画集/封面.jpg")
	data2, err := mgr.ReadEntry(context.Background(), vp2, 1024)
	if err != nil || string(data2) != "fake-jpg-bytes-2" {
		t.Fatalf("ReadEntry GBK failed: %q err=%v", string(data2), err)
	}

	// Enforce maxBytes limit
	if _, err := mgr.ReadEntry(context.Background(), vp1, 4); !errors.Is(err, ErrEntryTooLarge) {
		t.Fatalf("expected ErrEntryTooLarge, got %v", err)
	}

	// ReadEntryHeader returns bounded prefix without failing on entries larger than maxHeaderBytes.
	prefix, err := mgr.ReadEntryHeader(context.Background(), vp1, 8)
	if err != nil || string(prefix) != "fake-png" {
		t.Fatalf("ReadEntryHeader failed: got %q err=%v", string(prefix), err)
	}
}

func TestParseSLTOutput(t *testing.T) {
	sample := `
Path = demo.7z
Type = 7z
Solid = +
Blocks = 1

----------
Path = folder
Folder = +
Size = 0

Path = folder\01.png
Size = 1234
Modified = 2026-12-12 00:01:11.7660000
Encrypted = +
Block = 0

Path = folder\02.jpg
Size = 5678
Modified = 2026-12-12 00:01:12
Encrypted = +
Block = 0
`
	entries, solid, enc := parseSLTOutput(sample, func(p string) bool {
		return strings.HasSuffix(p, ".png") || strings.HasSuffix(p, ".jpg")
	})
	if !solid || !enc {
		t.Fatalf("expected solid=true enc=true, got solid=%v enc=%v", solid, enc)
	}
	if len(entries) != 2 || entries[0].Path != "folder/01.png" || entries[1].Size != 5678 {
		t.Fatalf("unexpected parsed entries: %+v", entries)
	}
}

func TestCLIIntegrationEncryptedAndSolid(t *testing.T) {
	cli, ok := DetectCLI("")
	if !ok {
		t.Skip("7z/NanaZipC CLI not installed; skipping integration test")
	}
	tmpDir := t.TempDir()
	img1 := filepath.Join(tmpDir, "01.png")
	img2 := filepath.Join(tmpDir, "02.png")
	p1 := bytes.Repeat([]byte("PNG-PAYLOAD-ONE-SUPER-SECRET-DATA-001"), 256)
	p2 := []byte("PNG-PAYLOAD-TWO-SUPER-SECRET-DATA-002")
	_ = os.WriteFile(img1, p1, 0o600)
	_ = os.WriteFile(img2, p2, 0o600)

	runCLI := func(args ...string) {
		t.Helper()
		cmd := exec.Command(cli.Path, args...)
		configureCommand(cmd)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s %v failed: %v\n%s", cli.Path, args, err, string(out))
		}
	}

	// 1. Header-encrypted solid 7z (-mhe=on -ms=on)
	headerEnc7z := filepath.Join(tmpDir, "header_enc.7z")
	runCLI("a", "-t7z", "-ms=on", "-mhe=on", "-pMyPass99", headerEnc7z, img1, img2)

	// 2. Content-encrypted 7z (filenames visible, data encrypted)
	contentEnc7z := filepath.Join(tmpDir, "content_enc.7z")
	runCLI("a", "-t7z", "-pContentPwd", contentEnc7z, img1, img2)

	// 3. Encrypted ZIP (should trigger zip->CLI fallback)
	encZip := filepath.Join(tmpDir, "enc.zip")
	runCLI("a", "-tzip", "-pZipSecret", encZip, img1)
	lzmaZip := filepath.Join(tmpDir, "lzma.cbz")
	runCLI("a", "-tzip", "-mm=LZMA", lzmaZip, img1)

	ctx := context.Background()
	isPNG := func(p string) bool { return strings.HasSuffix(strings.ToLower(p), ".png") }

	mgr := NewManager()
	defer mgr.CloseAll()

	lzmaSession, err := mgr.Open(ctx, lzmaZip, "", isPNG)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := lzmaSession.Backend.(*cliBackend); !ok {
		t.Fatalf("LZMA CBZ opened with %s, expected external decoder", lzmaSession.Kind())
	}
	if data, err := mgr.ReadEntry(ctx, JoinVirtualPath(lzmaZip, "01.png"), 1<<20); err != nil || !bytes.Equal(data, p1) {
		t.Fatalf("LZMA CBZ fallback failed: %v", err)
	}

	// Header-encrypted: empty password -> ErrPasswordRequired
	if _, err := mgr.Open(ctx, headerEnc7z, "", isPNG); !errors.Is(err, ErrPasswordRequired) {
		t.Fatalf("expected ErrPasswordRequired for header_enc.7z, got %v", err)
	}
	// Wrong password -> ErrWrongPassword
	if _, err := mgr.Open(ctx, headerEnc7z, "WrongPwd", isPNG); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("expected ErrWrongPassword, got %v", err)
	}
	// Correct password -> succeeds, solid + encrypted spill cache has ZERO plaintext on disk
	sess, err := mgr.Open(ctx, headerEnc7z, "MyPass99", isPNG)
	if err != nil {
		t.Fatalf("Open header_enc.7z with password: %v", err)
	}
	if !sess.IsEncrypted() || !sess.IsSolid() {
		t.Fatalf("expected encrypted=true solid=true, got enc=%v solid=%v", sess.IsEncrypted(), sess.IsSolid())
	}
	vp1 := JoinVirtualPath(headerEnc7z, "01.png")
	got1, err := mgr.ReadEntry(ctx, vp1, 1<<20)
	if err != nil || !bytes.Equal(got1, p1) {
		t.Fatalf("ReadEntry 01.png mismatch: err=%v got=%q", err, string(got1))
	}
	// Inspect spill directory on disk: must exist and contain zero plaintext.
	cb := sess.Backend.(*cliBackend)
	if cb.spill == nil || !cb.spill.Encrypted() {
		t.Fatal("expected encrypted spill cache for encrypted solid 7z")
	}
	spillDir := cb.spill.Dir()
	spillFiles, _ := os.ReadDir(spillDir)
	if len(spillFiles) == 0 {
		t.Fatal("expected encrypted spill file on disk after reading solid entry")
	}
	for _, sf := range spillFiles {
		raw, _ := os.ReadFile(filepath.Join(spillDir, sf.Name()))
		if bytes.Contains(raw, []byte("SUPER-SECRET-DATA")) {
			t.Fatal("encrypted solid 7z spill file leaked plaintext to disk!")
		}
	}
	// Second read hits encrypted spill cache cleanly.
	got1Again, err := mgr.ReadEntry(ctx, vp1, 1<<20)
	if err != nil || !bytes.Equal(got1Again, p1) {
		t.Fatalf("second ReadEntry from spill cache failed: err=%v", err)
	}

	// Recent password pool: closing session and re-opening with empty password should silently succeed!
	mgr.CloseSession(headerEnc7z)
	if _, err := os.Stat(spillDir); !os.IsNotExist(err) {
		t.Fatalf("expected spill dir %s removed on CloseSession", spillDir)
	}
	if _, err := mgr.Open(ctx, headerEnc7z, "", isPNG); err != nil {
		t.Fatalf("expected recent password pool to reopen header_enc.7z silently, got %v", err)
	}

	// Content-encrypted 7z: lists without password, ReadEntry returns ErrPasswordRequired, UpdatePassword unlocks.
	sess2, err := mgr.Open(ctx, contentEnc7z, "", isPNG)
	if err != nil || len(sess2.Entries()) != 2 {
		t.Fatalf("Open content_enc.7z failed: err=%v entries=%d", err, len(sess2.Entries()))
	}
	vpC := JoinVirtualPath(contentEnc7z, "01.png")
	if _, err := mgr.ReadEntry(ctx, vpC, 1<<20); !errors.Is(err, ErrPasswordRequired) {
		t.Fatalf("expected ErrPasswordRequired on content_enc read, got %v", err)
	}
	mgr.UpdatePassword(contentEnc7z, "ContentPwd")
	gotC, err := mgr.ReadEntry(ctx, vpC, 1<<20)
	if err != nil || !bytes.Equal(gotC, p1) {
		t.Fatalf("ReadEntry after UpdatePassword failed: err=%v", err)
	}

	// Encrypted ZIP: falls back from stdlib zip to CLI backend cleanly.
	if _, err := mgr.Open(ctx, encZip, "", isPNG); err != nil {
		t.Fatalf("Open encrypted zip (list): %v", err)
	}
	vpZ := JoinVirtualPath(encZip, "01.png")
	if _, err := mgr.ReadEntry(ctx, vpZ, 1<<20); !errors.Is(err, ErrPasswordRequired) {
		t.Fatalf("expected ErrPasswordRequired on enc.zip read, got %v", err)
	}
	mgr.UpdatePassword(encZip, "ZipSecret")
	gotZ, err := mgr.ReadEntry(ctx, vpZ, 1<<20)
	if err != nil || !bytes.Equal(gotZ, p1) {
		t.Fatalf("ReadEntry enc.zip failed: err=%v", err)
	}
}
