package archive

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func buildZipBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip Create(%s): %v", name, err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatalf("zip Write(%s): %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip Close: %v", err)
	}
	return buf.Bytes()
}

func buildTarBytes(t *testing.T, files map[string][]byte, gzipped bool) []byte {
	t.Helper()
	var tarBuf bytes.Buffer
	tw := tar.NewWriter(&tarBuf)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{
			Name:    name,
			Mode:    0o644,
			Size:    int64(len(body)),
			ModTime: time.Unix(1700000000, 0),
		}); err != nil {
			t.Fatalf("tar WriteHeader(%s): %v", name, err)
		}
		if _, err := tw.Write(body); err != nil {
			t.Fatalf("tar Write(%s): %v", name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar Close: %v", err)
	}
	if !gzipped {
		return tarBuf.Bytes()
	}
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	if _, err := gw.Write(tarBuf.Bytes()); err != nil {
		t.Fatalf("gzip Write: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("gzip Close: %v", err)
	}
	return gzBuf.Bytes()
}

func TestNestedPathHelpers(t *testing.T) {
	vp := JoinVirtualPath(`C:\comics\collection.zip`, "vol1.cbz|ch1/01.jpg")
	if !IsVirtualPath(vp) {
		t.Fatalf("expected virtual path: %s", vp)
	}
	arc, inner, ok := SplitVirtualPath(vp)
	if !ok || inner != "vol1.cbz|ch1/01.jpg" || !strings.HasSuffix(arc, "collection.zip") {
		t.Fatalf("SplitVirtualPath = (%q, %q, %v)", arc, inner, ok)
	}
	if got := ContainerPath(vp); got != arc {
		t.Fatalf("ContainerPath = %q, want %q", got, arc)
	}
	if got := DisplayName(vp); got != "01.jpg" {
		t.Fatalf("DisplayName = %q, want 01.jpg", got)
	}
	if got := InnerExt(vp); got != ".jpg" {
		t.Fatalf("InnerExt = %q, want .jpg", got)
	}
	if got := NestDepth(vp); got != 1 {
		t.Fatalf("NestDepth = %d, want 1", got)
	}
	chainArc, segs, ok := SplitVirtualChain(vp)
	if !ok || chainArc != arc || len(segs) != 2 || segs[0] != "vol1.cbz" || segs[1] != "ch1/01.jpg" {
		t.Fatalf("SplitVirtualChain = (%q, %v, %v)", chainArc, segs, ok)
	}

	// Unix path containing '|' in directory name must still work cleanly.
	unixLocal := "/home/user/a|b/photo.jpg"
	if IsVirtualPath(unixLocal) {
		t.Fatalf("Unix filename containing '|' was misclassified as virtual path")
	}
	unixNested := "/home/user/a|b/pack.zip|vol1.cbz|page.png"
	uArc, uInner, uOK := SplitVirtualPath(unixNested)
	if !uOK || uArc != "/home/user/a|b/pack.zip" || uInner != "vol1.cbz|page.png" {
		t.Fatalf("SplitVirtualPath(unixNested) = (%q, %q, %v)", uArc, uInner, uOK)
	}
}

func TestNestedZipWithCBZAndTarDepthTwo(t *testing.T) {
	isImg := func(p string) bool {
		ext := strings.ToLower(filepath.Ext(p))
		return ext == ".png" || ext == ".jpg"
	}

	vol1CBZ := buildZipBytes(t, map[string][]byte{
		"ch1/01.jpg": []byte("VOL1-CH1-IMG-01-HEADER-PAYLOAD"),
		"ch1/02.png": []byte("VOL1-CH1-IMG-02-PAYLOAD"),
		"notes.txt":  []byte("ignored"),
	})
	grandchildCBZ := buildZipBytes(t, map[string][]byte{
		"deep/03.png": []byte("DEPTH2-GRANDCHILD-PNG-DATA"),
	})
	part1Zip := buildZipBytes(t, map[string][]byte{
		"ep1.cbz":      grandchildCBZ,
		"ep0_cover.jpg": []byte("DEPTH1-PART1-COVER"),
	})
	tarPack := buildTarBytes(t, map[string][]byte{
		"art/04.jpg": []byte("NESTED-TARGZ-IMAGE-04"),
	}, true)

	outerBytes := buildZipBytes(t, map[string][]byte{
		"00_cover.png":      []byte("OUTER-TOP-LEVEL-COVER"),
		"vols/vol1.cbz":     vol1CBZ,
		"season1/part1.zip": part1Zip,
		"bonus/art.tar.gz":  tarPack,
		"readme.txt":        []byte("ignored"),
	})

	outerPath := filepath.Join(t.TempDir(), "collection.zip")
	if err := os.WriteFile(outerPath, outerBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager()
	defer mgr.CloseAll()

	sess, err := mgr.Open(context.Background(), outerPath, "", isImg)
	if err != nil {
		t.Fatalf("Open nested collection.zip: %v", err)
	}

	want := map[string]string{
		"00_cover.png":                         "OUTER-TOP-LEVEL-COVER",
		"vols/vol1.cbz|ch1/01.jpg":             "VOL1-CH1-IMG-01-HEADER-PAYLOAD",
		"vols/vol1.cbz|ch1/02.png":             "VOL1-CH1-IMG-02-PAYLOAD",
		"season1/part1.zip|ep0_cover.jpg":      "DEPTH1-PART1-COVER",
		"season1/part1.zip|ep1.cbz|deep/03.png": "DEPTH2-GRANDCHILD-PNG-DATA",
		"bonus/art.tar.gz|art/04.jpg":          "NESTED-TARGZ-IMAGE-04",
	}
	entries := sess.Entries()
	if len(entries) != len(want) {
		t.Fatalf("got %d entries, want %d: %+v", len(entries), len(want), entries)
	}

	for inner, wantBody := range want {
		vp := JoinVirtualPath(outerPath, inner)
		if info, ok := mgr.EntryInfo(vp); !ok || info.Size != int64(len(wantBody)) {
			t.Fatalf("EntryInfo(%s) = (%+v, %v), want size=%d", inner, info, ok, len(wantBody))
		}
		got, err := mgr.ReadEntry(context.Background(), vp, 1<<20)
		if err != nil || string(got) != wantBody {
			t.Fatalf("ReadEntry(%s) = %q err=%v, want %q", inner, string(got), err, wantBody)
		}
		hdr, err := mgr.ReadEntryHeader(context.Background(), vp, 8)
		if err != nil || string(hdr) != wantBody[:8] {
			t.Fatalf("ReadEntryHeader(%s) = %q err=%v, want %q", inner, string(hdr), err, wantBody[:8])
		}
		// Enforce maxBytes guard on nested reads too.
		if _, err := mgr.ReadEntry(context.Background(), vp, 4); !errors.Is(err, ErrEntryTooLarge) {
			t.Fatalf("ReadEntry(%s, max=4) expected ErrEntryTooLarge, got %v", inner, err)
		}
	}
}

func TestNestedArchiveDepthLimitAndBombGuards(t *testing.T) {
	isImg := func(p string) bool {
		return strings.HasSuffix(strings.ToLower(p), ".png")
	}

	// 1. Over-deep nesting (depth 3 must be strictly blocked by maxArchiveNestDepth = 2).
	if maxArchiveNestDepth != 2 {
		t.Fatalf("maxArchiveNestDepth = %d, want 2", maxArchiveNestDepth)
	}
	depth3 := buildZipBytes(t, map[string][]byte{"too_deep.png": []byte("BLOCKED-DEPTH-3")})
	depth2 := buildZipBytes(t, map[string][]byte{
		"ok_depth2.png": []byte("ALLOWED-DEPTH-2"),
		"d3.cbz":        depth3,
	})
	depth1 := buildZipBytes(t, map[string][]byte{
		"ok_depth1.png": []byte("ALLOWED-DEPTH-1"),
		"d2.zip":        depth2,
	})
	depth0 := buildZipBytes(t, map[string][]byte{
		"ok_depth0.png": []byte("ALLOWED-DEPTH-0"),
		"d1.zip":        depth1,
	})
	pDeep := filepath.Join(t.TempDir(), "deep.zip")
	if err := os.WriteFile(pDeep, depth0, 0o600); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager()
	defer mgr.CloseAll()
	sess, err := mgr.Open(context.Background(), pDeep, "", isImg)
	if err != nil {
		t.Fatalf("Open deep.zip: %v", err)
	}
	gotPaths := make(map[string]bool)
	for _, e := range sess.Entries() {
		gotPaths[e.Path] = true
	}
	for _, allowed := range []string{"ok_depth0.png", "d1.zip|ok_depth1.png", "d1.zip|d2.zip|ok_depth2.png"} {
		if !gotPaths[allowed] {
			t.Fatalf("expected %q to be expanded, got %+v", allowed, sess.Entries())
		}
	}
	for p := range gotPaths {
		if strings.Contains(p, "d3.cbz") || strings.Contains(p, "too_deep.png") {
			t.Fatalf("depth-3 entry %q bypassed maxArchiveNestDepth=%d!", p, maxArchiveNestDepth)
		}
	}

	// 2. Child archive size limit & decompression bomb guard (tight limit for fast test).
	prevMaxSub := maxNestedArchiveBytes
	prevMaxTotal := maxNestedTotalArchiveBytes
	prevMaxEntries := maxNestedTotalEntries
	t.Cleanup(func() {
		maxNestedArchiveBytes = prevMaxSub
		maxNestedTotalArchiveBytes = prevMaxTotal
		maxNestedTotalEntries = prevMaxEntries
	})
	maxNestedArchiveBytes = 16 << 10 // 16 KiB cap
	maxNestedTotalArchiveBytes = 32 << 10
	maxNestedTotalEntries = 10

	// Build:
	// - a compressed .tar.gz bomb (~500B compressed, 64 KiB decompressed > 16 KiB cap)
	// - a compressed .cbz zip bomb (~200B compressed, 32 KiB uncompressed > 16 KiB cap)
	// - a raw oversized .cbz (> 16 KiB stored incompressible bytes)
	// alongside a legitimate tiny .cbz containing 25 entries (capped at maxNestedTotalEntries = 10).
	bombTarGz := buildTarBytes(t, map[string][]byte{
		"bomb.png": bytes.Repeat([]byte("A"), 64<<10),
	}, true)
	zipBombCBZ := buildZipBytes(t, map[string][]byte{
		"big.png": bytes.Repeat([]byte{0x42}, 32<<10),
	})
	rawBig := make([]byte, 20<<10)
	for i := range rawBig {
		rawBig[i] = byte((i*73 + 19) ^ (i >> 3))
	}
	var rawBigBuf bytes.Buffer
	zwBig := zip.NewWriter(&rawBigBuf)
	wb, _ := zwBig.CreateHeader(&zip.FileHeader{Name: "raw.png", Method: zip.Store})
	_, _ = wb.Write(rawBig)
	_ = zwBig.Close()

	manyFiles := make(map[string][]byte, 25)
	for i := range 25 {
		manyFiles[fmt.Sprintf("p%02d.png", i)] = []byte("tiny")
	}
	tinyCBZ := buildZipBytes(t, manyFiles)

	outerBomb := buildZipBytes(t, map[string][]byte{
		"bomb.tar.gz":   bombTarGz,
		"zipbomb.cbz":   zipBombCBZ,
		"oversized.cbz": rawBigBuf.Bytes(),
		"ok.cbz":        tinyCBZ,
	})
	pBomb := filepath.Join(t.TempDir(), "bomb.zip")
	if err := os.WriteFile(pBomb, outerBomb, 0o600); err != nil {
		t.Fatal(err)
	}
	sessBomb, err := mgr.Open(context.Background(), pBomb, "", isImg)
	if err != nil {
		t.Fatalf("Open bomb.zip: %v", err)
	}
	if len(sessBomb.Entries()) == 0 || len(sessBomb.Entries()) > maxNestedTotalEntries {
		t.Fatalf("expected entries bounded in (0, %d], got %d", maxNestedTotalEntries, len(sessBomb.Entries()))
	}
	for _, e := range sessBomb.Entries() {
		if strings.Contains(e.Path, "bomb.tar.gz") || strings.Contains(e.Path, "zipbomb.cbz") || strings.Contains(e.Path, "oversized.cbz") {
			t.Fatalf("oversized/bomb sub-archive leaked into entries: %q", e.Path)
		}
	}
}

type mockEncryptedParentBackend struct {
	entries map[string][]byte
	list    []Entry
	closed  bool
}

func (m *mockEncryptedParentBackend) Kind() string      { return "mock7z" }
func (m *mockEncryptedParentBackend) IsEncrypted() bool { return true }
func (m *mockEncryptedParentBackend) IsSolid() bool     { return true }
func (m *mockEncryptedParentBackend) SetPassword(string) {}
func (m *mockEncryptedParentBackend) Entries() []Entry {
	out := make([]Entry, len(m.list))
	copy(out, m.list)
	return out
}
func (m *mockEncryptedParentBackend) ReadEntry(_ context.Context, innerPath string, maxBytes int64) ([]byte, error) {
	b, ok := m.entries[innerPath]
	if !ok {
		return nil, ErrEntryNotFound
	}
	if maxBytes > 0 && int64(len(b)) > maxBytes {
		return nil, ErrEntryTooLarge
	}
	cp := make([]byte, len(b))
	copy(cp, b)
	return cp, nil
}
func (m *mockEncryptedParentBackend) Close() error {
	m.closed = true
	return nil
}

func TestNestedEncryptedParentZeroPlaintextOnDisk(t *testing.T) {
	const secretMarker = "ENCRYPTED-NESTED-ZERO-PLAINTEXT-MARKER-987654321"
	innerCBZ := buildZipBytes(t, map[string][]byte{
		"secret/01.png": bytes.Repeat([]byte(secretMarker), 32),
	})

	parent := &mockEncryptedParentBackend{
		entries: map[string][]byte{"vault.cbz": innerCBZ},
		list: []Entry{{
			Path:      "vault.cbz",
			RawName:   "vault.cbz",
			Size:      int64(len(innerCBZ)),
			Encrypted: true,
		}},
	}
	isPNG := func(p string) bool { return strings.HasSuffix(strings.ToLower(p), ".png") }

	b, err := expandNestedBackend(context.Background(), parent, "", DefaultSpillQuotaBytes, isPNG)
	if err != nil {
		t.Fatalf("expandNestedBackend: %v", err)
	}
	nb, ok := b.(*nestedBackend)
	if !ok {
		t.Fatalf("expected *nestedBackend, got %T", b)
	}
	if !nb.IsEncrypted() {
		t.Fatal("expected nestedBackend.IsEncrypted()=true")
	}
	if nb.spill == nil || !nb.spill.Encrypted() {
		t.Fatal("expected AES-256-GCM encrypted SpillCache for encrypted parent")
	}
	spillDir := nb.spill.Dir()

	// Verify ZERO plaintext bytes from either the CBZ container ("secret/01.png" or PK header)
	// or the image payload appear on disk inside spillDir!
	files, err := os.ReadDir(spillDir)
	if err != nil || len(files) == 0 {
		t.Fatalf("expected encrypted spill file in %s, got %d (err=%v)", spillDir, len(files), err)
	}
	for _, f := range files {
		raw, rerr := os.ReadFile(filepath.Join(spillDir, f.Name()))
		if rerr != nil {
			t.Fatal(rerr)
		}
		if bytes.Contains(raw, []byte(secretMarker)) || bytes.Contains(raw, []byte("secret/01.png")) || bytes.Contains(raw, []byte("PK\x03\x04")) {
			t.Fatalf("encrypted nested SpillCache file %s leaked plaintext to disk!", f.Name())
		}
	}

	// Reading through nestedBackend decrypts in memory and returns exact image bytes.
	got, err := nb.ReadEntry(context.Background(), "vault.cbz|secret/01.png", 1<<20)
	if err != nil {
		t.Fatalf("ReadEntry encrypted nested: %v", err)
	}
	if !bytes.Equal(got, bytes.Repeat([]byte(secretMarker), 32)) {
		t.Fatalf("decrypted nested image mismatch: got len=%d", len(got))
	}

	// Close must wipe key, delete temp dir, and close parent.
	if err := nb.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !parent.closed {
		t.Fatal("expected parent backend to be closed")
	}
	if _, err := os.Stat(spillDir); !os.IsNotExist(err) {
		t.Fatalf("expected spill dir %s to be deleted on Close", spillDir)
	}
}
