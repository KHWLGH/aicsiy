package archive

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func buildTestTarBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for name, data := range files {
		hdr := &tar.Header{
			Name: name,
			Mode: 0o644,
			Size: int64(len(data)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestTarAndCompressedTarBackends(t *testing.T) {
	tmp := t.TempDir()
	img1 := []byte("PNG-IMAGE-ONE-PAYLOAD")
	img2 := []byte("PNG-IMAGE-TWO-PAYLOAD")
	tarBytes := buildTestTarBytes(t, map[string][]byte{
		"ch01/001.png": img1,
		"ch02/001.png": img2,
		"readme.txt":   []byte("ignore me"),
	})

	isPNG := func(p string) bool { return strings.HasSuffix(strings.ToLower(p), ".png") }

	// 1. Plain .tar (pure Go O(1) seek)
	tarPath := filepath.Join(tmp, "album.tar")
	if err := os.WriteFile(tarPath, tarBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	mgr := NewManager()
	defer mgr.CloseAll()

	sess, err := mgr.Open(context.Background(), tarPath, "", isPNG)
	if err != nil {
		t.Fatalf("Open .tar failed: %v", err)
	}
	if sess.Kind() != "tar" || sess.IsSolid() || len(sess.Entries()) != 2 {
		t.Fatalf("unexpected .tar session: kind=%q solid=%v entries=%d", sess.Kind(), sess.IsSolid(), len(sess.Entries()))
	}
	got1, err := mgr.ReadEntry(context.Background(), JoinVirtualPath(tarPath, "ch01/001.png"), 1<<20)
	if err != nil || !bytes.Equal(got1, img1) {
		t.Fatalf("ReadEntry .tar failed: got=%q err=%v", got1, err)
	}

	// 2. .tar.gz and .tgz (pure Go gzip + tar + SpillCache)
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	if _, err := gw.Write(tarBytes); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"album.tar.gz", "album.tgz"} {
		gzPath := filepath.Join(tmp, name)
		if err := os.WriteFile(gzPath, gzBuf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		s2, err := mgr.Open(context.Background(), gzPath, "", isPNG)
		if err != nil {
			t.Fatalf("Open %s failed: %v", name, err)
		}
		if !s2.IsSolid() || len(s2.Entries()) != 2 {
			t.Fatalf("unexpected %s session: solid=%v entries=%d", name, s2.IsSolid(), len(s2.Entries()))
		}
		got2, err := mgr.ReadEntry(context.Background(), JoinVirtualPath(gzPath, "ch02/001.png"), 1<<20)
		if err != nil || !bytes.Equal(got2, img2) {
			t.Fatalf("ReadEntry %s failed: got=%q err=%v", name, got2, err)
		}
		tb, ok := s2.Backend.(*tarBackend)
		if !ok || tb.spill == nil {
			t.Fatalf("expected tarBackend with spill cache for %s", name)
		}
		spillDir := tb.spill.Dir()
		mgr.CloseSession(gzPath)
		if _, err := os.Stat(spillDir); !os.IsNotExist(err) {
			t.Fatalf("expected spill dir %s removed after CloseSession", spillDir)
		}
	}

	// 3. .tar.xz via external 7-Zip/NanaZip CLI pipe (when installed)
	if cli, ok := DetectCLI(""); ok {
		txzPath := filepath.Join(tmp, "album.tar.xz")
		cmd := exec.Command(cli.Path, "a", "-txz", txzPath, tarPath)
		if out, err := cmd.CombinedOutput(); err == nil {
			s3, err := mgr.Open(context.Background(), txzPath, "", isPNG)
			if err != nil {
				t.Fatalf("Open .tar.xz failed: %v", err)
			}
			got3, err := mgr.ReadEntry(context.Background(), JoinVirtualPath(txzPath, "ch01/001.png"), 1<<20)
			if err != nil || !bytes.Equal(got3, img1) {
				t.Fatalf("ReadEntry .tar.xz failed: got=%q err=%v", got3, err)
			}
			_ = s3
		} else {
			t.Logf("skip .tar.xz creation (%v): %s", err, string(out))
		}
	}
}

func TestUnixPipeInLocalPathNotVirtual(t *testing.T) {
	if IsVirtualPath("/home/alice/a|b/photo.jpg") {
		t.Fatal("local Unix path containing '|' in directory must not be virtual")
	}
	if IsVirtualPath("/home/alice/photos/a|b.png") {
		t.Fatal("local Unix filename containing '|' must not be virtual")
	}
	if IsVirtualPath("/home/alice/a|b/book.cbz") {
		t.Fatal("archive inside '|' directory must not be classified as virtual")
	}
	if !IsArchiveExt("/home/alice/a|b/book.cbz") {
		t.Fatal("archive inside '|' directory must be recognized by IsArchiveExt")
	}
	vp := "/home/alice/a|b/book.cbz|ch1/01.jpg"
	arc, inner, ok := SplitVirtualPath(vp)
	if !ok || arc != "/home/alice/a|b/book.cbz" || inner != "ch1/01.jpg" {
		t.Fatalf("unexpected split: arc=%q inner=%q ok=%v", arc, inner, ok)
	}
}

func TestParseSLTPreservesWhitespaceAndHeaderEncrypted(t *testing.T) {
	raw := strings.Join([]string{
		"Type = 7z",
		"Solid = +",
		"Encrypted = +",
		"----------",
		"Path =   lead_and_trail .png ",
		"Size = 42",
		"Folder = -",
		"Encrypted = +",
		"",
	}, "\n")
	entries, solid, enc := parseSLTOutput(raw, func(string) bool { return true })
	if !solid || !enc || len(entries) != 1 {
		t.Fatalf("unexpected parse: solid=%v enc=%v entries=%+v", solid, enc, entries)
	}
	if entries[0].RawName != "  lead_and_trail .png " {
		t.Fatalf("RawName whitespace mutated: %q", entries[0].RawName)
	}
}

type mockPwdBackend struct {
	mu      sync.Mutex
	pwd     string
	correct string
	wiped   bool
}

func (m *mockPwdBackend) Kind() string      { return "mock" }
func (m *mockPwdBackend) Entries() []Entry  { return []Entry{{Path: "a.png", Encrypted: true, Size: 4}} }
func (m *mockPwdBackend) IsEncrypted() bool { return true }
func (m *mockPwdBackend) IsSolid() bool     { return false }
func (m *mockPwdBackend) Close() error      { return nil }
func (m *mockPwdBackend) Password() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pwd
}
func (m *mockPwdBackend) SetPassword(p string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pwd == m.correct && p == "" {
		m.wiped = true
	}
	m.pwd = p
}
func (m *mockPwdBackend) ReadEntry(ctx context.Context, inner string, maxBytes int64) ([]byte, error) {
	return m.ReadEntryWithPassword(ctx, inner, m.Password(), maxBytes)
}
func (m *mockPwdBackend) ReadEntryWithPassword(_ context.Context, _ string, p string, _ int64) ([]byte, error) {
	if p == "" {
		return nil, ErrPasswordRequired
	}
	if p != m.correct {
		return nil, ErrWrongPassword
	}
	return []byte("OK!!"), nil
}

func TestManagerReadEntryPasswordProbeNoWipe(t *testing.T) {
	mgr := NewManager()
	mgr.recordRecentPassword("wrong-1")
	mgr.recordRecentPassword("wrong-2")

	b := &mockPwdBackend{correct: "real-secret"}
	arcPath := filepath.Join(t.TempDir(), "secret.7z")
	sess := &Session{
		ArchivePath: arcPath,
		Backend:     b,
		entryByPath: map[string]Entry{"a.png": {Path: "a.png", Encrypted: true, Size: 4}},
	}
	mgr.Activate(sess)

	// Probing wrong recent passwords must fail with ErrPasswordRequired and never set a bad password on session.
	if _, err := mgr.ReadEntry(context.Background(), JoinVirtualPath(arcPath, "a.png"), 1024); !errors.Is(err, ErrPasswordRequired) {
		t.Fatalf("expected ErrPasswordRequired, got %v", err)
	}
	if b.Password() != "" {
		t.Fatalf("probe leaked password onto session: %q", b.Password())
	}

	// Concurrent probes while user unlocks must never wipe the valid password.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			if id == 3 {
				mgr.UpdatePassword(arcPath, "real-secret")
			}
			_, _ = mgr.ReadEntry(context.Background(), JoinVirtualPath(arcPath, "a.png"), 1024)
		}(i)
	}
	wg.Wait()
	if b.wiped || b.Password() != "real-secret" {
		t.Fatalf("concurrent probe wiped or corrupted password: wiped=%v pwd=%q", b.wiped, b.Password())
	}
}

func TestSpillCacheConcurrentGetPutCloseNoLeak(t *testing.T) {
	sc, err := NewSpillCache(true, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	dir := sc.Dir()
	payload := bytes.Repeat([]byte("SECRET-FRAME-"), 200)
	if err := sc.Put("01.png", payload); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				if got, ok := sc.Get("01.png"); ok && !bytes.Equal(got, payload) {
					t.Errorf("corrupt read from spill cache")
				}
				_ = sc.Put("01.png", payload)
			}
		}()
	}
	sc.Close()
	wg.Wait()

	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("expected spill cache dir %s cleanly deleted on Close", dir)
	}
}

func TestTarCompressedForwardCursorAndOpportunisticSpill(t *testing.T) {
	tmp := t.TempDir()
	// Build a .tar.gz with 6 entries of 4 KiB each (24 KiB total) and a tiny 10 KiB spill quota
	// so entries 3..5 miss initial prefill and exercise the persistent cursor + opportunistic spill.
	var tarBuf bytes.Buffer
	tw := tar.NewWriter(&tarBuf)
	want := make(map[string][]byte, 6)
	names := []string{"01.png", "02.png", "03.png", "04.png", "05.png", "06.png"}
	for i, name := range names {
		payload := bytes.Repeat([]byte{byte('A' + i)}, 4096)
		want[name] = payload
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(payload))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(payload); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	if _, err := gw.Write(tarBuf.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	gzPath := filepath.Join(tmp, "seq.tar.gz")
	if err := os.WriteFile(gzPath, gzBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	isPNG := func(p string) bool { return strings.HasSuffix(p, ".png") }
	b, err := openCompressedTar(context.Background(), gzPath, "gzip", CLIInfo{}, 10*1024, isPNG)
	if err != nil {
		t.Fatalf("openCompressedTar: %v", err)
	}
	tb := b.(*tarBackend)
	defer tb.Close()

	// Jump forward to 05.png: 04.png should be opportunistically spilled on the way!
	got5, err := tb.ReadEntry(context.Background(), "05.png", 1<<20)
	if err != nil || !bytes.Equal(got5, want["05.png"]) {
		t.Fatalf("ReadEntry(05.png) failed: err=%v len=%d", err, len(got5))
	}
	if !tb.spill.Has("04.png") {
		t.Fatal("expected 04.png to be opportunistically spilled while scanning to 05.png")
	}
	// Next sequential entry 06.png hits the warm forward cursor without rewinding!
	got6, err := tb.ReadEntry(context.Background(), "06.png", 1<<20)
	if err != nil || !bytes.Equal(got6, want["06.png"]) {
		t.Fatalf("ReadEntry(06.png) failed: err=%v len=%d", err, len(got6))
	}
	// Jumping backward to evicted 01.png rewinds cleanly and succeeds.
	got1, err := tb.ReadEntry(context.Background(), "01.png", 1<<20)
	if err != nil || !bytes.Equal(got1, want["01.png"]) {
		t.Fatalf("ReadEntry(01.png) after backward jump failed: err=%v len=%d", err, len(got1))
	}
	// Header prefix read returns exact requested leading bytes.
	hdr1, err := tb.ReadEntryHeader(context.Background(), "01.png", 32)
	if err != nil || len(hdr1) != 32 || !bytes.Equal(hdr1, want["01.png"][:32]) {
		t.Fatalf("ReadEntryHeader(01.png) failed: err=%v len=%d", err, len(hdr1))
	}
}
