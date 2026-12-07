package resources

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func buildTestGroupIcon(entries []groupIconEntry) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, [3]uint16{0, 1, uint16(len(entries))})
	for _, e := range entries {
		w := byte(e.Width)
		if e.Width >= 256 {
			w = 0
		}
		h := byte(e.Height)
		if e.Height >= 256 {
			h = 0
		}
		buf.Write([]byte{w, h, 0, 0})
		_ = binary.Write(&buf, binary.LittleEndian, [2]uint16{1, 32})
		_ = binary.Write(&buf, binary.LittleEndian, e.BytesInRes)
		_ = binary.Write(&buf, binary.LittleEndian, e.ID)
	}
	return buf.Bytes()
}

func TestParseGroupIconEntries(t *testing.T) {
	raw := buildTestGroupIcon([]groupIconEntry{
		{Width: 16, Height: 16, BytesInRes: 800, ID: 1},
		{Width: 48, Height: 48, BytesInRes: 4200, ID: 4},
		{Width: 256, Height: 256, BytesInRes: 66000, ID: 7},
		{Width: 128, Height: 128, BytesInRes: 19000, ID: 6},
	})

	entries := parseGroupIconEntries(raw)
	if len(entries) != 4 {
		t.Fatalf("expected 4 entries, got %d", len(entries))
	}
	if entries[0].Width != 256 || entries[0].Height != 256 || entries[0].ID != 7 {
		t.Fatalf("expected 256x256 (ID 7) first, got %+v", entries[0])
	}
	if entries[1].Width != 128 || entries[1].ID != 6 {
		t.Fatalf("expected 128x128 (ID 6) second, got %+v", entries[1])
	}
	if entries[3].Width != 16 || entries[3].ID != 1 {
		t.Fatalf("expected 16x16 (ID 1) last, got %+v", entries[3])
	}
}

func TestParseGroupIconEntriesInvalid(t *testing.T) {
	if got := parseGroupIconEntries(nil); got != nil {
		t.Fatalf("expected nil on empty input, got %+v", got)
	}
	if got := parseGroupIconEntries([]byte{0, 0, 2, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}); got != nil {
		t.Fatalf("expected nil for cursor type (2), got %+v", got)
	}
	// Truncated second entry should still parse first complete entry safely.
	raw := buildTestGroupIcon([]groupIconEntry{
		{Width: 32, Height: 32, BytesInRes: 1000, ID: 2},
		{Width: 256, Height: 256, BytesInRes: 50000, ID: 7},
	})
	trunc := raw[:6+14+5]
	entries := parseGroupIconEntries(trunc)
	if len(entries) != 1 || entries[0].ID != 2 {
		t.Fatalf("expected 1 entry from truncated dir, got %+v", entries)
	}
}

func TestPickBestPNGIconSkipsNonPNG(t *testing.T) {
	raw := buildTestGroupIcon([]groupIconEntry{
		{Width: 256, Height: 256, BytesInRes: 70000, ID: 7},
		{Width: 128, Height: 128, BytesInRes: 20000, ID: 6},
	})
	pngPayload := append(append([]byte(nil), pngMagic...), []byte("payload")...)
	bmpHeader := []byte{0x28, 0x00, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00}

	got := pickBestPNGIcon(raw, func(id uint16) []byte {
		if id == 7 {
			return bmpHeader // DIB, not PNG
		}
		if id == 6 {
			return pngPayload
		}
		return nil
	})
	if !bytes.Equal(got, pngPayload) {
		t.Fatalf("expected fallback to ID 6 PNG payload, got %x", got)
	}
}

func TestWindowsIconPNGFromRsrcSyso(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows PE .rsrc icon test")
	}

	// Under plain `go test`, no .syso is linked, so IconPNG should safely be nil/empty.
	if len(IconPNG) != 0 {
		t.Logf("test binary had linked RT_ICON (%d bytes)", len(IconPNG))
	}

	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	sysoSrc := filepath.Join(repoRoot, "cmd", "aicsiy", "rsrc_windows_"+runtime.GOARCH+".syso")
	sysoBytes, err := os.ReadFile(sysoSrc)
	if err != nil {
		t.Fatalf("read %s: %v", sysoSrc, err)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rsrc_windows_"+runtime.GOARCH+".syso"), sysoBytes, 0644); err != nil {
		t.Fatal(err)
	}
	goVer := strings.TrimPrefix(runtime.Version(), "go")
	if idx := strings.IndexByte(goVer, ' '); idx > 0 {
		goVer = goVer[:idx]
	}
	goMod := "module testrsrcicon\n\ngo " + goVer + "\n\nrequire aicsiy v0.0.0\n\nreplace aicsiy => " + filepath.ToSlash(repoRoot) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0644); err != nil {
		t.Fatal(err)
	}
	mainSrc := `package main

import (
	"fmt"
	"os"

	"aicsiy/resources"
)

func main() {
	if len(resources.IconPNG) == 0 {
		fmt.Fprintln(os.Stderr, "resources.IconPNG is empty")
		os.Exit(2)
	}
	if err := os.WriteFile(os.Args[1], resources.IconPNG, 0644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(3)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(mainSrc), 0644); err != nil {
		t.Fatal(err)
	}

	exePath := filepath.Join(dir, "probe.exe")
	buildCmd := exec.Command("go", "build", "-buildvcs=false", "-mod=mod", "-o", exePath, ".")
	buildCmd.Dir = dir
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build probe.exe failed: %v\n%s", err, out)
	}

	outPNGPath := filepath.Join(dir, "loaded.png")
	runCmd := exec.Command(exePath, outPNGPath)
	if out, err := runCmd.CombinedOutput(); err != nil {
		t.Fatalf("probe.exe failed: %v\n%s", err, out)
	}

	loadedBytes, err := os.ReadFile(outPNGPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(loadedBytes, pngMagic) {
		t.Fatalf("loaded IconPNG does not start with PNG magic")
	}

	loadedImg, err := png.Decode(bytes.NewReader(loadedBytes))
	if err != nil {
		t.Fatalf("png.Decode(loaded): %v", err)
	}
	if loadedImg.Bounds() != image.Rect(0, 0, 256, 256) {
		t.Fatalf("expected 256x256 icon, got %v", loadedImg.Bounds())
	}

	refBytes, err := os.ReadFile("icon.png")
	if err != nil {
		t.Fatal(err)
	}
	refImg, err := png.Decode(bytes.NewReader(refBytes))
	if err != nil {
		t.Fatalf("png.Decode(icon.png): %v", err)
	}
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			lr, lg, lb, la := loadedImg.At(x, y).RGBA()
			rr, rg, rb, ra := refImg.At(x, y).RGBA()
			if lr != rr || lg != rg || lb != rb || la != ra {
				t.Fatalf("pixel mismatch at (%d,%d): loaded=(%d,%d,%d,%d) ref=(%d,%d,%d,%d)", x, y, lr, lg, lb, la, rr, rg, rb, ra)
			}
		}
	}
}
