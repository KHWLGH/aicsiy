package archive

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

func TestNoUnsafeNewLazyDLLInArchivePackage(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		raw, err := os.ReadFile(e.Name())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "syscall.NewLazyDLL") {
			t.Fatalf("%s still uses unsafe syscall.NewLazyDLL (CWE-427); must use wincom.DLL", e.Name())
		}
	}
}

func TestTarCursorIdleTimeoutIs25Seconds(t *testing.T) {
	if tarCursorIdleTimeout != 25*time.Second {
		t.Fatalf("tarCursorIdleTimeout = %v, want 25s", tarCursorIdleTimeout)
	}
}

func encodeNames(t *testing.T, enc encoding.Encoding, names []string) []string {
	t.Helper()
	out := make([]string, len(names))
	e := enc.NewEncoder()
	for i, n := range names {
		s, err := e.String(n)
		if err != nil {
			t.Fatalf("encode %q: %v", n, err)
		}
		out[i] = s
	}
	return out
}

func TestArchiveLevelEncodingDetectionMatrix(t *testing.T) {
	cases := []struct {
		name     string
		enc      encoding.Encoding
		wantEnc  encoding.Encoding
		samples  []string
	}{
		{
			name:    "Shift-JIS manga with kana and kanji",
			enc:     japanese.ShiftJIS,
			wantEnc: japanese.ShiftJIS,
			samples: []string{
				"[サークル名] 魔法少女の休日/表紙_01.jpg",
				"[サークル名] 魔法少女の休日/ページ02.png",
				"[サークル名] 魔法少女の休日/おまけ漫画.jpg",
			},
		},
		{
			name:    "Shift-JIS kanji-only manga",
			enc:     japanese.ShiftJIS,
			wantEnc: japanese.ShiftJIS,
			samples: []string{
				"第01巻/表紙.jpg",
				"第01巻/単行本/挿絵01.png",
				"第01巻/裏表紙.jpg",
			},
		},
		{
			name:    "GB18030 simplified chinese album",
			enc:     simplifiedchinese.GB18030,
			wantEnc: simplifiedchinese.GB18030,
			samples: []string{
				"画集/封面.jpg",
				"画集/第01话/正文01.png",
				"壁纸合集/高清原图_风景.jpg",
			},
		},
		{
			name:    "GB18030 short single entry",
			enc:     simplifiedchinese.GB18030,
			wantEnc: simplifiedchinese.GB18030,
			samples: []string{
				"画集/封面.jpg",
			},
		},
		{
			name:    "Big5 traditional chinese comic",
			enc:     traditionalchinese.Big5,
			wantEnc: traditionalchinese.Big5,
			samples: []string{
				"畫集/封面.jpg",
				"漫畫/第01話/圖片_01.png",
				"繁體中文/繪師作品/彩頁.jpg",
			},
		},
		{
			name:    "EUC-KR korean webtoon",
			enc:     korean.EUCKR,
			wantEnc: korean.EUCKR,
			samples: []string{
				"만화/표지_01.jpg",
				"화보집/이미지_001.png",
				"한국어/사진_모음.jpg",
			},
		},
		{
			name:    "CP437 western european",
			enc:     charmap.CodePage437,
			wantEnc: charmap.CodePage437,
			samples: []string{
				"café/über_01.jpg",
				"España/niño_02.png",
				"résumé/naïve_03.jpg",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raws := encodeNames(t, tc.enc, tc.samples)
			got := detectArchiveEncoding(raws)
			if got != tc.wantEnc {
				t.Fatalf("detectArchiveEncoding picked %T (%v), want %T (%v) | scores: gb=%d sjis=%d big5=%d euckr=%d cp437=%d",
					got, got, tc.wantEnc, tc.wantEnc,
					scoreGB18030(raws), scoreShiftJIS(raws), scoreBig5(raws), scoreEUCKR(raws), scoreCP437(raws))
			}
			for i, raw := range raws {
				dec := decodeArchiveEntryName(raw, false, got, false, false)
				if dec != tc.samples[i] {
					t.Fatalf("decoded[%d] = %q, want %q", i, dec, tc.samples[i])
				}
			}
		})
	}
}

func TestZipAndTarMultiEncodingRoundTrip(t *testing.T) {
	type encCase struct {
		name  string
		enc   encoding.Encoding // nil for UTF-8
		files map[string]string
	}
	cases := []encCase{
		{
			name: "Shift-JIS",
			enc:  japanese.ShiftJIS,
			files: map[string]string{
				"漫画/表紙_ひらがな.png": "sjis-cover",
				"漫画/ページ01.jpg":   "sjis-page1",
			},
		},
		{
			name: "Big5",
			enc:  traditionalchinese.Big5,
			files: map[string]string{
				"畫集/封面.jpg":      "big5-cover",
				"漫畫/第01話/圖片.png": "big5-page1",
			},
		},
		{
			name: "EUC-KR",
			enc:  korean.EUCKR,
			files: map[string]string{
				"만화/표지_01.jpg":   "kr-cover",
				"화보집/이미지_02.png": "kr-page2",
			},
		},
		{
			name: "GB18030",
			enc:  simplifiedchinese.GB18030,
			files: map[string]string{
				"画集/封面.jpg":   "gb-cover",
				"图包/第01话.png": "gb-page1",
			},
		},
		{
			name: "CP437",
			enc:  charmap.CodePage437,
			files: map[string]string{
				"café/über_01.jpg":  "cp437-1",
				"España/niño_2.png": "cp437-2",
			},
		},
		{
			name: "UTF-8",
			enc:  nil,
			files: map[string]string{
				"日本語/畫集/만화_01.png": "utf8-1",
				"café/封面_02.jpg":   "utf8-2",
			},
		},
	}

	isImg := func(p string) bool {
		ext := strings.ToLower(filepath.Ext(p))
		return ext == ".png" || ext == ".jpg"
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tmp := t.TempDir()
			mgr := NewManager()
			defer mgr.CloseAll()

			encodeOne := func(s string) string {
				if tc.enc == nil {
					return s
				}
				raw, err := tc.enc.NewEncoder().String(s)
				if err != nil {
					t.Fatalf("encode %q: %v", s, err)
				}
				return raw
			}

			// 1. ZIP (.cbz)
			zipPath := filepath.Join(tmp, tc.name+".cbz")
			zf, err := os.Create(zipPath)
			if err != nil {
				t.Fatal(err)
			}
			zw := zip.NewWriter(zf)
			for wantName, body := range tc.files {
				hdr := &zip.FileHeader{Name: encodeOne(wantName), Method: zip.Deflate}
				if tc.enc == nil {
					hdr.Flags |= 0x800
				}
				w, err := zw.CreateHeader(hdr)
				if err != nil {
					t.Fatal(err)
				}
				_, _ = w.Write([]byte(body))
			}
			if err := zw.Close(); err != nil {
				t.Fatal(err)
			}
			_ = zf.Close()

			sessZ, err := mgr.Open(context.Background(), zipPath, "", isImg)
			if err != nil {
				t.Fatalf("Open %s zip: %v", tc.name, err)
			}
			if len(sessZ.Entries()) != len(tc.files) {
				t.Fatalf("zip entries = %+v, want %d", sessZ.Entries(), len(tc.files))
			}
			for wantName, wantBody := range tc.files {
				got, err := mgr.ReadEntry(context.Background(), JoinVirtualPath(zipPath, wantName), 1<<20)
				if err != nil || string(got) != wantBody {
					t.Fatalf("zip ReadEntry(%q) = %q, err=%v (entries=%+v)", wantName, string(got), err, sessZ.Entries())
				}
			}

			// 2. Plain .tar AND compressed .tar.gz
			var tarBuf bytes.Buffer
			tw := tar.NewWriter(&tarBuf)
			for wantName, body := range tc.files {
				rawName := encodeOne(wantName)
				hdr := &tar.Header{
					Name:   rawName,
					Mode:   0o644,
					Size:   int64(len(body)),
					Format: tar.FormatGNU, // GNU tar stores raw legacy bytes without PAX UTF-8 error
				}
				if err := tw.WriteHeader(hdr); err != nil {
					t.Fatal(err)
				}
				if _, err := tw.Write([]byte(body)); err != nil {
					t.Fatal(err)
				}
			}
			if err := tw.Close(); err != nil {
				t.Fatal(err)
			}

			tarPath := filepath.Join(tmp, tc.name+".tar")
			if err := os.WriteFile(tarPath, tarBuf.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
			sessT, err := mgr.Open(context.Background(), tarPath, "", isImg)
			if err != nil {
				t.Fatalf("Open %s tar: %v", tc.name, err)
			}
			for wantName, wantBody := range tc.files {
				got, err := mgr.ReadEntry(context.Background(), JoinVirtualPath(tarPath, wantName), 1<<20)
				if err != nil || string(got) != wantBody {
					t.Fatalf("tar ReadEntry(%q) = %q, err=%v (entries=%+v)", wantName, string(got), err, sessT.Entries())
				}
			}

			var gzBuf bytes.Buffer
			gw := gzip.NewWriter(&gzBuf)
			_, _ = gw.Write(tarBuf.Bytes())
			_ = gw.Close()
			tgzPath := filepath.Join(tmp, tc.name+".tar.gz")
			if err := os.WriteFile(tgzPath, gzBuf.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
			sessG, err := mgr.Open(context.Background(), tgzPath, "", isImg)
			if err != nil {
				t.Fatalf("Open %s tar.gz: %v", tc.name, err)
			}
			for wantName, wantBody := range tc.files {
				got, err := mgr.ReadEntry(context.Background(), JoinVirtualPath(tgzPath, wantName), 1<<20)
				if err != nil || string(got) != wantBody {
					t.Fatalf("tar.gz ReadEntry(%q) = %q, err=%v (entries=%+v)", wantName, string(got), err, sessG.Entries())
				}
			}
		})
	}
}

func TestEncodingOverrideExplicitCodePage(t *testing.T) {
	if _, _, cp := parseEncodingOverride("shift-jis"); cp != "932" {
		t.Fatalf("shift-jis cp = %q, want 932", cp)
	}
	if _, _, cp := parseEncodingOverride("gb18030"); cp != "936" {
		t.Fatalf("gb18030 cp = %q, want 936", cp)
	}
	if _, _, cp := parseEncodingOverride("big5"); cp != "950" {
		t.Fatalf("big5 cp = %q, want 950", cp)
	}
	if _, _, cp := parseEncodingOverride("euc-kr"); cp != "949" {
		t.Fatalf("euc-kr cp = %q, want 949", cp)
	}
	if _, _, cp := parseEncodingOverride("cp437"); cp != "437" {
		t.Fatalf("cp437 cp = %q, want 437", cp)
	}

	tmp := t.TempDir()
	zipPath := filepath.Join(tmp, "override.cbz")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	rawName, err := japanese.ShiftJIS.NewEncoder().String("表紙.png")
	if err != nil {
		t.Fatal(err)
	}
	w, _ := zw.CreateHeader(&zip.FileHeader{Name: rawName, Method: zip.Deflate})
	_, _ = w.Write([]byte("override-ok"))
	_ = zw.Close()
	_ = f.Close()

	mgr := NewManager()
	defer mgr.CloseAll()
	mgr.SetEncodingOverride("932")
	if got := mgr.EncodingOverride(); got != "932" {
		t.Fatalf("EncodingOverride = %q, want 932", got)
	}
	sess, err := mgr.Open(context.Background(), zipPath, "", func(string) bool { return true })
	if err != nil {
		t.Fatalf("Open with override 932: %v", err)
	}
	if len(sess.Entries()) != 1 || sess.Entries()[0].Path != "表紙.png" {
		t.Fatalf("unexpected override entries: %+v", sess.Entries())
	}
}

// buildFake7zBinary compiles a tiny Go test double for 7z/NanaZipC that logs every invocation's
// exact argv and stdin to a JSONL file, validates passwords from stdin ONLY (rejecting any -p<pwd>
// on argv!), parses -ir-! / -ir-@ listfiles, and outputs matched entries in archive storage order.
func buildFake7zBinary(t *testing.T) (binPath, logPath, cfgPath string) {
	t.Helper()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "main.go")
	binName := "fake7z"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath = filepath.Join(dir, binName)
	logPath = filepath.Join(dir, "invocations.jsonl")
	cfgPath = filepath.Join(dir, "archive.json")

	const src = `package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

type EntrySpec struct {
	RawName   string ` + "`json:\"raw_name\"`" + `
	Data      string ` + "`json:\"data\"`" + `
	Block     string ` + "`json:\"block\"`" + `
	Encrypted bool   ` + "`json:\"encrypted\"`" + `
}

type ArchiveSpec struct {
	Solid           bool        ` + "`json:\"solid\"`" + `
	HeaderEncrypted bool        ` + "`json:\"header_encrypted\"`" + `
	Password        string      ` + "`json:\"password\"`" + `
	ExtraJunkBytes  int         ` + "`json:\"extra_junk_bytes\"`" + `
	Entries         []EntrySpec ` + "`json:\"entries\"`" + `
}

type Invocation struct {
	Args  []string ` + "`json:\"args\"`" + `
	Stdin string   ` + "`json:\"stdin\"`" + `
}

func main() {
	cfgFile := os.Getenv("FAKE7Z_CFG")
	logFile := os.Getenv("FAKE7Z_LOG")

	stdinBytes, _ := io.ReadAll(os.Stdin)
	inv := Invocation{
		Args:  os.Args[1:],
		Stdin: string(stdinBytes),
	}
	if f, err := os.OpenFile(logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		enc, _ := json.Marshal(inv)
		_, _ = f.Write(append(enc, '\n'))
		_ = f.Close()
	}

	rawCfg, err := os.ReadFile(cfgFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ERROR: missing fake config:", err)
		os.Exit(2)
	}
	var spec ArchiveSpec
	if err := json.Unmarshal(rawCfg, &spec); err != nil {
		fmt.Fprintln(os.Stderr, "ERROR: bad fake config:", err)
		os.Exit(2)
	}

	args := os.Args[1:]
	if len(args) == 0 {
		os.Exit(2)
	}

	// Simulate real 7z: detect password from -p<secret> (if any) or from stdin line.
	hasEmptyP := false
	argPwd := ""
	var includeNames []string
	afterDashDash := false
	positionalCount := 0
	for _, a := range args[1:] {
		if afterDashDash {
			positionalCount++
			if positionalCount > 1 {
				// Simulate 7z @listfile ambiguity for bare positional entry arguments!
				if strings.HasPrefix(a, "@") {
					fmt.Fprintf(os.Stderr, "Command Line Error:\nThe file operation error for listfile\n%s\n", a[1:])
					os.Exit(7)
				}
				includeNames = append(includeNames, a)
			}
			continue
		}
		if a == "--" {
			afterDashDash = true
			continue
		}
		if a == "-p" {
			hasEmptyP = true
			continue
		}
		if strings.HasPrefix(a, "-p") {
			argPwd = a[2:]
			continue
		}
		if strings.HasPrefix(a, "-ir-!") {
			includeNames = append(includeNames, a[5:])
			continue
		}
		if strings.HasPrefix(a, "-i!") {
			includeNames = append(includeNames, a[3:])
			continue
		}
		if strings.HasPrefix(a, "-ir-@") || strings.HasPrefix(a, "-i@") {
			lf := a[5:]
			if strings.HasPrefix(a, "-i@") {
				lf = a[3:]
			}
			f, err := os.Open(lf)
			if err != nil {
				fmt.Fprintln(os.Stderr, "ERROR: cannot open listfile:", err)
				os.Exit(2)
			}
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				line := strings.TrimSpace(sc.Text())
				if len(line) >= 2 && line[0] == '"' && line[len(line)-1] == '"' {
					line = line[1 : len(line)-1]
				}
				if line != "" {
					includeNames = append(includeNames, line)
				}
			}
			_ = f.Close()
			continue
		}
	}

	pwd := argPwd
	if !hasEmptyP && pwd == "" {
		pwd = strings.TrimRight(string(stdinBytes), "\r\n")
	}

	switch args[0] {
	case "l":
		if spec.HeaderEncrypted {
			if pwd == "" || pwd != spec.Password {
				fmt.Fprintln(os.Stderr, "ERROR: Cannot open encrypted archive. Wrong password?")
				os.Exit(2)
			}
		}
		fmt.Println("Type = 7z")
		if spec.Solid {
			fmt.Println("Solid = +")
		} else {
			fmt.Println("Solid = -")
		}
		if spec.HeaderEncrypted {
			fmt.Println("Encrypted = +")
		}
		fmt.Println("----------")
		for _, e := range spec.Entries {
			fmt.Printf("Path = %s\n", e.RawName)
			fmt.Printf("Size = %d\n", len(e.Data))
			fmt.Println("Folder = -")
			if e.Encrypted {
				fmt.Println("Encrypted = +")
			} else {
				fmt.Println("Encrypted = -")
			}
			if e.Block != "" {
				fmt.Printf("Block = %s\n", e.Block)
			}
			fmt.Println()
		}
	case "e":
		want := make(map[string]bool, len(includeNames))
		for _, n := range includeNames {
			want[n] = true
		}
		// Emit matched entries in exact archive storage order (matching real 7z/NanaZipC).
		for _, e := range spec.Entries {
			if !want[e.RawName] {
				continue
			}
			if (e.Encrypted || spec.HeaderEncrypted) && pwd != spec.Password {
				fmt.Fprintf(os.Stderr, "ERROR: Data Error in encrypted file. Wrong password? : %s\n", e.RawName)
				os.Exit(2)
			}
			_, _ = os.Stdout.WriteString(e.Data)
		}
		if spec.ExtraJunkBytes > 0 && len(includeNames) > 1 {
			_, _ = os.Stdout.Write(make([]byte, spec.ExtraJunkBytes))
		}
	default:
		os.Exit(2)
	}
}
`
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-o", binPath, srcPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake7z: %v\n%s", err, string(out))
	}
	return binPath, logPath, cfgPath
}

type fakeCLIInvocation struct {
	Args  []string `json:"args"`
	Stdin string   `json:"stdin"`
}

func readFakeInvocations(t *testing.T, logPath string) []fakeCLIInvocation {
	t.Helper()
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	var out []fakeCLIInvocation
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var inv fakeCLIInvocation
		if err := json.Unmarshal([]byte(line), &inv); err != nil {
			t.Fatalf("unmarshal invocation %q: %v", line, err)
		}
		out = append(out, inv)
	}
	return out
}

func TestCLINoPlaintextPasswordOnArgvAndAtPrefixAndSolidBatchCoalescing(t *testing.T) {
	binPath, logPath, cfgPath := buildFake7zBinary(t)
	t.Setenv("FAKE7Z_CFG", cfgPath)
	t.Setenv("FAKE7Z_LOG", logPath)

	const secretPwd = "TopSecret#99!Pass"
	type entrySpec struct {
		RawName   string `json:"raw_name"`
		Data      string `json:"data"`
		Block     string `json:"block"`
		Encrypted bool   `json:"encrypted"`
	}
	type arcSpec struct {
		Solid           bool        `json:"solid"`
		HeaderEncrypted bool        `json:"header_encrypted"`
		Password        string      `json:"password"`
		ExtraJunkBytes  int         `json:"extra_junk_bytes"`
		Entries         []entrySpec `json:"entries"`
	}

	// Build a solid, header-encrypted 12-entry archive including @artist/01.jpg and @cover.png.
	names := []string{
		`@artist\01.jpg`,
		`@cover.png`,
		`-dash [1] !bang.png`,
		`ch1\04.png`,
		`ch1\05.png`,
		`ch1\06.png`,
		`ch1\07.png`,
		`ch1\08.png`,
		`ch1\09.png`,
		`ch1\10.png`,
		`ch1\11.png`,
		`ch1\12.png`,
	}
	spec := arcSpec{
		Solid:           true,
		HeaderEncrypted: true,
		Password:        secretPwd,
	}
	wantByClean := make(map[string]string, len(names))
	for i, rn := range names {
		payload := fmt.Sprintf("SECRET-IMG-%02d-%s", i+1, strings.Repeat("X", 200+i*17))
		spec.Entries = append(spec.Entries, entrySpec{
			RawName:   rn,
			Data:      payload,
			Block:     "0",
			Encrypted: true,
		})
		clean, _ := SanitizeInnerPath(rn)
		wantByClean[clean] = payload
	}
	rawSpec, _ := json.Marshal(spec)
	if err := os.WriteFile(cfgPath, rawSpec, 0o600); err != nil {
		t.Fatal(err)
	}

	fakeArc := filepath.Join(t.TempDir(), "comic.7z")
	_ = os.WriteFile(fakeArc, []byte("placeholder"), 0o600)

	mgr := NewManager()
	defer mgr.CloseAll()
	mgr.SetCustomCLI(binPath)

	sess, err := mgr.Open(context.Background(), fakeArc, secretPwd, func(string) bool { return true })
	if err != nil {
		t.Fatalf("Open fake solid encrypted 7z: %v", err)
	}
	if !sess.IsSolid() || !sess.IsEncrypted() {
		t.Fatalf("expected solid=true encrypted=true, got solid=%v enc=%v", sess.IsSolid(), sess.IsEncrypted())
	}

	// Fire 12 concurrent reads across the solid block (including @artist/01.jpg and @cover.png!).
	var wg sync.WaitGroup
	errs := make(chan error, len(wantByClean))
	for clean, wantData := range wantByClean {
		wg.Add(1)
		go func(inner, want string) {
			defer wg.Done()
			got, err := mgr.ReadEntry(context.Background(), JoinVirtualPath(fakeArc, inner), 1<<20)
			if err != nil {
				errs <- fmt.Errorf("ReadEntry(%s): %w", inner, err)
				return
			}
			if string(got) != want {
				errs <- fmt.Errorf("ReadEntry(%s) mismatch: got len=%d want len=%d", inner, len(got), len(want))
			}
		}(clean, wantData)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	// Verify encrypted spill cache contains ZERO plaintext on disk!
	cb := sess.Backend.(*cliBackend)
	if cb.spill == nil || !cb.spill.Encrypted() {
		t.Fatal("expected encrypted spill cache")
	}
	spillFiles, _ := os.ReadDir(cb.spill.Dir())
	if len(spillFiles) != len(names) {
		t.Fatalf("expected %d encrypted spill files, got %d", len(names), len(spillFiles))
	}
	for _, sf := range spillFiles {
		disk, _ := os.ReadFile(filepath.Join(cb.spill.Dir(), sf.Name()))
		if bytes.Contains(disk, []byte("SECRET-IMG-")) {
			t.Fatal("encrypted solid batch spill leaked plaintext to disk!")
		}
	}

	// Inspect ALL CLI invocations:
	// 1. ZERO arguments may contain secretPwd or "-p<secret>"!
	// 2. Password must arrive via stdin!
	// 3. Only ONE list ('l') + ONE extract ('e') invocation for all 12 solid entries (O(N^2) -> O(N))!
	invs := readFakeInvocations(t, logPath)
	listCount, extractCount := 0, 0
	for i, inv := range invs {
		for _, a := range inv.Args {
			if strings.Contains(a, secretPwd) {
				t.Fatalf("invocation #%d leaked plaintext password in argv: %q", i, a)
			}
			if strings.HasPrefix(a, "-p") && len(a) > 2 {
				t.Fatalf("invocation #%d passed non-empty -p flag on argv: %q", i, a)
			}
		}
		if strings.TrimRight(inv.Stdin, "\r\n") != secretPwd {
			t.Fatalf("invocation #%d expected password via stdin, got %q", i, inv.Stdin)
		}
		if len(inv.Args) > 0 {
			switch inv.Args[0] {
			case "l":
				listCount++
			case "e":
				extractCount++
			}
		}
	}
	if listCount != 1 {
		t.Fatalf("expected 1 list invocation, got %d", listCount)
	}
	if extractCount != 1 {
		t.Fatalf("expected 1 coalesced solid batch extract invocation for all 12 entries, got %d", extractCount)
	}
}

func TestCLISolidBatchMismatchFallsBackCleanly(t *testing.T) {
	binPath, logPath, cfgPath := buildFake7zBinary(t)
	t.Setenv("FAKE7Z_CFG", cfgPath)
	t.Setenv("FAKE7Z_LOG", logPath)

	rawSpec := []byte(`{
		"solid": true,
		"header_encrypted": false,
		"extra_junk_bytes": 5,
		"entries": [
			{"raw_name": "@artist\\01.jpg", "data": "DATA-ONE", "block": "0", "encrypted": false},
			{"raw_name": "@artist\\02.jpg", "data": "DATA-TWO", "block": "0", "encrypted": false}
		]
	}`)
	if err := os.WriteFile(cfgPath, rawSpec, 0o600); err != nil {
		t.Fatal(err)
	}

	fakeArc := filepath.Join(t.TempDir(), "quirky.7z")
	_ = os.WriteFile(fakeArc, []byte("x"), 0o600)

	mgr := NewManager()
	defer mgr.CloseAll()
	mgr.SetCustomCLI(binPath)

	if _, err := mgr.Open(context.Background(), fakeArc, "", func(string) bool { return true }); err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := mgr.ReadEntry(context.Background(), JoinVirtualPath(fakeArc, "@artist/01.jpg"), 1<<20)
	if err != nil || string(got) != "DATA-ONE" {
		t.Fatalf("expected clean fallback on batch mismatch, got %q err=%v", string(got), err)
	}
}

func TestCLICodePageFlagPassedOnlyForZip(t *testing.T) {
	binPath, logPath, cfgPath := buildFake7zBinary(t)
	t.Setenv("FAKE7Z_CFG", cfgPath)
	t.Setenv("FAKE7Z_LOG", logPath)

	rawSpec := []byte(`{
		"solid": false,
		"header_encrypted": false,
		"entries": [
			{"raw_name": "01.png", "data": "OK", "block": "0", "encrypted": false}
		]
	}`)
	if err := os.WriteFile(cfgPath, rawSpec, 0o600); err != nil {
		t.Fatal(err)
	}

	tmp := t.TempDir()
	fakeZip := filepath.Join(tmp, "shiftjis.cbz")
	fake7z := filepath.Join(tmp, "normal.7z")
	_ = os.WriteFile(fakeZip, []byte("not-a-stdlib-zip"), 0o600)
	_ = os.WriteFile(fake7z, []byte("not-a-real-7z"), 0o600)

	mgr := NewManager()
	defer mgr.CloseAll()
	mgr.SetCustomCLI(binPath)
	mgr.SetEncodingOverride("shift-jis")

	if _, err := mgr.Open(context.Background(), fakeZip, "", func(string) bool { return true }); err != nil {
		t.Fatalf("Open zip via CLI: %v", err)
	}
	if _, err := mgr.ReadEntry(context.Background(), JoinVirtualPath(fakeZip, "01.png"), 1<<20); err != nil {
		t.Fatalf("ReadEntry zip via CLI: %v", err)
	}
	if _, err := mgr.Open(context.Background(), fake7z, "", func(string) bool { return true }); err != nil {
		t.Fatalf("Open 7z via CLI: %v", err)
	}

	invs := readFakeInvocations(t, logPath)
	if len(invs) < 3 {
		t.Fatalf("expected at least 3 invocations, got %d", len(invs))
	}
	hasMCP := func(args []string, want string) bool {
		for _, a := range args {
			if a == want {
				return true
			}
		}
		return false
	}
	if !hasMCP(invs[0].Args, "-mcp=932") || !hasMCP(invs[1].Args, "-mcp=932") {
		t.Fatalf("expected -mcp=932 on zip list & extract, got %v / %v", invs[0].Args, invs[1].Args)
	}
	if hasMCP(invs[2].Args, "-mcp=932") {
		t.Fatalf("must NOT pass -mcp=932 to .7z container, got %v", invs[2].Args)
	}
}

func TestRealCLIAtPrefixAndSolidBatchIntegration(t *testing.T) {
	cli, ok := DetectCLI("")
	if !ok {
		t.Skip("7z/NanaZipC CLI not installed")
	}
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src")
	if err := os.MkdirAll(filepath.Join(src, "@artist"), 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		filepath.Join("@artist", "01.jpg"): []byte("AT-ARTIST-01-PAYLOAD-" + strings.Repeat("A", 128)),
		"@cover.png":                       []byte("AT-COVER-PAYLOAD-" + strings.Repeat("B", 192)),
		"-dash [1] !bang.png":              []byte("DASH-BANG-PAYLOAD-" + strings.Repeat("C", 96)),
		"normal_04.png":                    []byte("NORMAL-04-PAYLOAD-" + strings.Repeat("D", 160)),
	}
	for rel, data := range files {
		if err := os.WriteFile(filepath.Join(src, rel), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	arcPath := filepath.Join(tmp, "@solid_pack.7z")
	cmd := exec.Command(cli.Path, "a", "-t7z", "-ms=on", "-mhe=on", "-pAtSecret42", arcPath, "*")
	cmd.Dir = src
	configureCommand(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create test 7z: %v\n%s", err, string(out))
	}

	mgr := NewManager()
	defer mgr.CloseAll()

	sess, err := mgr.Open(context.Background(), arcPath, "AtSecret42", func(string) bool { return true })
	if err != nil {
		t.Fatalf("Open @solid_pack.7z: %v", err)
	}
	for rel, want := range files {
		clean, _ := SanitizeInnerPath(rel)
		got, err := mgr.ReadEntry(context.Background(), JoinVirtualPath(arcPath, clean), 1<<20)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("ReadEntry(%q) failed: err=%v len=%d want=%d", clean, err, len(got), len(want))
		}
	}
	// Verify all 4 entries landed in the encrypted spill cache after the first batch read.
	cb := sess.Backend.(*cliBackend)
	if cb.spill == nil || !cb.spill.Encrypted() {
		t.Fatal("expected encrypted spill cache")
	}
	for rel := range files {
		clean, _ := SanitizeInnerPath(rel)
		if !cb.spill.Has(clean) {
			t.Fatalf("expected %q to be cached in encrypted spill cache", clean)
		}
	}

	// Also verify UTF-8 listfile helper path directly against real 7z/NanaZipC!
	args := cb.baseExtractArgs()
	args, cleanLF, err := appendCLIIncludeArgs(args, []string{filepath.Join("@artist", "01.jpg"), "@cover.png"}, true)
	if err != nil {
		t.Fatalf("appendCLIIncludeArgs(forceListFile): %v", err)
	}
	var listFilePath string
	for _, a := range args {
		if strings.HasPrefix(a, "-ir-@") {
			listFilePath = a[5:]
		}
	}
	if listFilePath == "" {
		cleanLF()
		t.Fatalf("expected -ir-@ listfile arg, got %v", args)
	}
	args, stdin, wipe := applyCLIPassword(args, []byte("AtSecret42"))
	defer wipe()
	args = append(args, "--", safeCLIArchivePath(arcPath))
	c2 := exec.Command(cli.Path, args...)
	configureCommand(c2)
	c2.Stdin = stdin
	out, err := c2.Output()
	cleanLF()
	if err != nil {
		t.Fatalf("real CLI listfile extract failed: %v", err)
	}
	wantLen := len(files[filepath.Join("@artist", "01.jpg")]) + len(files["@cover.png"])
	if len(out) != wantLen {
		t.Fatalf("listfile extract len = %d, want %d", len(out), wantLen)
	}
	if _, err := os.Stat(listFilePath); !os.IsNotExist(err) {
		t.Fatalf("expected temp listfile %s to be cleaned up", listFilePath)
	}
}

func TestSpillPIDCreationTimeRecyclingGuard(t *testing.T) {
	sc, err := NewSpillCache(false, 4096)
	if err != nil {
		t.Fatal(err)
	}
	dirName := filepath.Base(sc.Dir())
	sc.Close()

	pid, startTok, ok := parseSpillDirOwner(dirName)
	if !ok || pid != os.Getpid() {
		t.Fatalf("parseSpillDirOwner(%q) = pid=%d start=%d ok=%v", dirName, pid, startTok, ok)
	}
	if runtime.GOOS == "windows" && startTok <= 0 {
		t.Fatalf("expected positive Windows process creation token in %q", dirName)
	}

	sandbox := t.TempDir()
	myPID := os.Getpid()
	myStart := currentProcessStartToken()

	keepOwn := filepath.Join(sandbox, fmt.Sprintf("%s%d-%d-aabbcc", tempDirPrefix, myPID, max(myStart, 1)))
	if myStart <= 0 {
		keepOwn = filepath.Join(sandbox, fmt.Sprintf("%s%d-aabbcc", tempDirPrefix, myPID))
	}
	recycledOwn := filepath.Join(sandbox, fmt.Sprintf("%s%d-%d-ddeeff", tempDirPrefix, myPID, myStart+1234567))
	deadNew := filepath.Join(sandbox, fmt.Sprintf("%s99999999-123456789-112233", tempDirPrefix))
	deadLegacy := filepath.Join(sandbox, fmt.Sprintf("%s99999998-445566", tempDirPrefix))
	unrelated := filepath.Join(sandbox, "other-user-dir")

	for _, d := range []string{keepOwn, deadNew, deadLegacy, unrelated} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if myStart > 0 {
		if err := os.MkdirAll(recycledOwn, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	cleanupStaleTempDirsIn(sandbox)

	if _, err := os.Stat(keepOwn); err != nil {
		t.Fatalf("live own spill dir %s was wrongly removed: %v", keepOwn, err)
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatalf("unrelated dir %s was wrongly removed: %v", unrelated, err)
	}
	if _, err := os.Stat(deadNew); !os.IsNotExist(err) {
		t.Fatalf("dead PID new-format dir %s was not cleaned", deadNew)
	}
	if _, err := os.Stat(deadLegacy); !os.IsNotExist(err) {
		t.Fatalf("dead PID legacy dir %s was not cleaned", deadLegacy)
	}
	if myStart > 0 {
		if _, err := os.Stat(recycledOwn); !os.IsNotExist(err) {
			t.Fatalf("PID-recycled dir %s (same PID, stale creation timestamp) was not cleaned", recycledOwn)
		}
	}
}

func TestRecentPasswordByteWipingEvictionTTLAndClear(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	mgr := NewManager()
	mgr.nowFunc = func() time.Time { return now }

	assertZeroed := func(label string, b []byte) {
		t.Helper()
		for i, v := range b {
			if v != 0 {
				t.Fatalf("%s: byte[%d] = %d, expected zeroed", label, i, v)
			}
		}
	}

	// 1. Eviction beyond maxRecentPasswords (3) must zero the evicted secret's backing bytes.
	mgr.recordRecentPassword("pwd-one")
	mgr.mu.Lock()
	bufOne := mgr.recentPasswords[0].secret
	mgr.mu.Unlock()

	mgr.recordRecentPassword("pwd-two")
	mgr.recordRecentPassword("pwd-three")
	mgr.recordRecentPassword("pwd-four") // evicts pwd-one

	assertZeroed("evicted pwd-one", bufOne)

	// 2. TTL expiry (15 min) must zero expired secret bytes on next access.
	mgr.mu.Lock()
	bufTwo := mgr.recentPasswords[len(mgr.recentPasswords)-1].secret
	mgr.mu.Unlock()

	now = now.Add(recentPasswordTTL + time.Second)
	if cands := mgr.snapshotRecentPasswords(); len(cands) != 0 {
		t.Fatalf("expected expired passwords pruned, got %d", len(cands))
	}
	assertZeroed("TTL-expired pwd", bufTwo)

	// 3. ClearPasswords() must zero all remaining secret bytes immediately.
	mgr.recordRecentPassword("pwd-live")
	mgr.mu.Lock()
	bufLive := mgr.recentPasswords[0].secret
	mgr.mu.Unlock()
	mgr.ClearPasswords()
	assertZeroed("ClearPasswords", bufLive)

	// 4. CloseAll() must also zero remaining secret bytes.
	mgr.recordRecentPassword("pwd-close")
	mgr.mu.Lock()
	bufClose := mgr.recentPasswords[0].secret
	mgr.mu.Unlock()
	mgr.CloseAll()
	assertZeroed("CloseAll", bufClose)

	// 5. cliBackend.SetPassword / Close must zero backing password bytes.
	cb := &cliBackend{password: cloneBytes([]byte("cli-secret-1"))}
	cliBuf1 := cb.password
	cb.SetPassword("cli-secret-2")
	assertZeroed("cliBackend.SetPassword old", cliBuf1)
	cliBuf2 := cb.password
	_ = cb.Close()
	assertZeroed("cliBackend.Close", cliBuf2)
}

func TestSafeCLIArchivePath(t *testing.T) {
	if got := safeCLIArchivePath("@comic.7z"); !strings.HasPrefix(got, ".") || !strings.HasSuffix(got, "@comic.7z") {
		t.Fatalf("safeCLIArchivePath(@comic.7z) = %q", got)
	}
	if got := safeCLIArchivePath("-comic.7z"); !strings.HasPrefix(got, ".") || !strings.HasSuffix(got, "-comic.7z") {
		t.Fatalf("safeCLIArchivePath(-comic.7z) = %q", got)
	}
	abs := filepath.Join(t.TempDir(), "@comic.7z")
	if got := safeCLIArchivePath(abs); got != abs {
		t.Fatalf("safeCLIArchivePath(abs) = %q, want %q", got, abs)
	}
}

func TestListTarBytesSizeOverflowCap(t *testing.T) {
	var raw bytes.Buffer
	tw := tar.NewWriter(&raw)
	if err := tw.WriteHeader(&tar.Header{Name: "a.png", Mode: 0o644, Size: 100}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(make([]byte, 100)); err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: "b.png", Mode: 0o644, Size: 100}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(make([]byte, 100)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := listTarBytesWithEncoding(context.Background(), raw.Bytes(), "", "", 150, nil); err == nil {
		t.Fatal("expected ErrEntryTooLarge when cumulative tar entry sizes exceed cap")
	}
	// Crafted single huge tar header (Size = 1<<62) must trip pre-addition cap cleanly.
	var hugeTar bytes.Buffer
	var hdr [512]byte
	copy(hdr[0:], "bomb.png")
	copy(hdr[100:], "0000644\x00")
	copy(hdr[108:], "0000000\x00")
	copy(hdr[116:], "0000000\x00")
	// Base-256 encoding for 1<<62 in tar size field (12 bytes starting at 124).
	hdr[124] = 0x80
	hdr[128] = 0x40
	copy(hdr[136:], "00000000000\x00")
	copy(hdr[148:], "        ")
	hdr[156] = '0'
	copy(hdr[257:], "ustar\x0000")
	var sum int
	for _, b := range hdr {
		sum += int(b)
	}
	copy(hdr[148:], fmt.Sprintf("%06o\x00 ", sum))
	hugeTar.Write(hdr[:])
	hugeTar.Write(make([]byte, 1024))
	if _, err := listTarBytesWithEncoding(context.Background(), hugeTar.Bytes(), "", "", 1<<20, nil); err == nil {
		t.Fatal("expected ErrEntryTooLarge for crafted huge tar header")
	}
}
