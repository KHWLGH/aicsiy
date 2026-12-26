package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"time"

	"aicsiy/internal/editor"
)

func buildTestDisplayP3ICC() []byte {
	writeTagXYZ := func(xyz [3]float64) []byte {
		b := make([]byte, 20)
		copy(b[0:4], "XYZ ")
		binary.BigEndian.PutUint32(b[8:12], uint32(int32(math.Round(xyz[0]*65536))))
		binary.BigEndian.PutUint32(b[12:16], uint32(int32(math.Round(xyz[1]*65536))))
		binary.BigEndian.PutUint32(b[16:20], uint32(int32(math.Round(xyz[2]*65536))))
		return b
	}
	writeTagCurvGamma := func(g float64) []byte {
		b := make([]byte, 16)
		copy(b[0:4], "curv")
		binary.BigEndian.PutUint32(b[8:12], 1)
		binary.BigEndian.PutUint16(b[12:14], uint16(math.Round(g*256)))
		return b
	}
	writeTagDesc := func(s string) []byte {
		raw := append([]byte(s), 0)
		b := make([]byte, 12+len(raw))
		copy(b[0:4], "desc")
		binary.BigEndian.PutUint32(b[8:12], uint32(len(raw)))
		copy(b[12:], raw)
		for len(b)%4 != 0 {
			b = append(b, 0)
		}
		return b
	}
	type tagRec struct {
		sig  string
		data []byte
	}
	tags := []tagRec{
		{"desc", writeTagDesc("Display P3")},
		{"rXYZ", writeTagXYZ([3]float64{0.51512, 0.24120, -0.00105})},
		{"gXYZ", writeTagXYZ([3]float64{0.29198, 0.69225, 0.04189})},
		{"bXYZ", writeTagXYZ([3]float64{0.15710, 0.06657, 0.78407})},
		{"rTRC", writeTagCurvGamma(2.2)},
		{"gTRC", writeTagCurvGamma(2.2)},
		{"bTRC", writeTagCurvGamma(2.2)},
	}
	header := make([]byte, 128)
	copy(header[16:20], "RGB ")
	copy(header[20:24], "XYZ ")
	copy(header[36:40], "acsp")

	var out bytes.Buffer
	out.Write(header)
	var u32 [4]byte
	binary.BigEndian.PutUint32(u32[:], uint32(len(tags)))
	out.Write(u32[:])

	dataOff := 128 + 4 + len(tags)*12
	for _, tg := range tags {
		out.WriteString(tg.sig)
		binary.BigEndian.PutUint32(u32[:], uint32(dataOff))
		out.Write(u32[:])
		binary.BigEndian.PutUint32(u32[:], uint32(len(tg.data)))
		out.Write(u32[:])
		dataOff += len(tg.data)
	}
	for _, tg := range tags {
		out.Write(tg.data)
	}
	raw := out.Bytes()
	binary.BigEndian.PutUint32(raw[0:4], uint32(len(raw)))
	return raw
}

func TestMergeStartupPathsPreservesFirstImageAndHydration(t *testing.T) {
	// 1. Multi-select Explorer launch: proc 1 early-opened A, procs 2 & 3 forwarded B & C -> merged [A, B, C]!
	merged, open := mergeStartupPaths(true, []string{`C:\Pics\a.png`}, []string{`C:\Pics\b.png`, `C:\Pics\c.png`})
	want := []string{`C:\Pics\a.png`, `C:\Pics\b.png`, `C:\Pics\c.png`}
	if !open || !reflect.DeepEqual(merged, want) {
		t.Fatalf("multi-select merge = (%v, %v), want (%v, true)", merged, open, want)
	}

	// 2. Duplicate forward of already early-opened file preserves async sibling directory hydration.
	dup := `C:\Pics\a.png`
	if runtime.GOOS == "windows" {
		dup = `c:\pics\A.PNG`
	}
	if merged, open := mergeStartupPaths(true, []string{`C:\Pics\a.png`}, []string{dup}); open || merged != nil {
		t.Fatalf("duplicate forward should not re-open: got (%v, %v)", merged, open)
	}

	// 3. No forwarded paths -> no-op.
	if merged, open := mergeStartupPaths(true, []string{`C:\Pics\a.png`}, nil); open || merged != nil {
		t.Fatalf("empty forwarded should be no-op: got (%v, %v)", merged, open)
	}

	// 4. earlyOpened == false -> open all forwarded paths (deduplicated).
	merged, open = mergeStartupPaths(false, []string{`C:\Pics\ignored.png`}, []string{`C:\Pics\b.png`, `C:\Pics\c.png`, `C:\Pics\b.png`})
	want2 := []string{`C:\Pics\b.png`, `C:\Pics\c.png`}
	if !open || !reflect.DeepEqual(merged, want2) {
		t.Fatalf("earlyOpened=false merge = (%v, %v), want (%v, true)", merged, open, want2)
	}
}

func TestPreparePrintFileWideGamutAndNativeFastPath(t *testing.T) {
	dir := t.TempDir()

	// 1. Standard untagged sRGB PNG uses zero-temp direct print fast path.
	srgbImg := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			srgbImg.SetNRGBA(x, y, color.NRGBA{R: 255, G: 100, B: 100, A: 255})
		}
	}
	var srgbBuf bytes.Buffer
	if err := png.Encode(&srgbBuf, srgbImg); err != nil {
		t.Fatal(err)
	}
	srgbPath := filepath.Join(dir, "srgb.png")
	if err := os.WriteFile(srgbPath, srgbBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	gotPath, isTemp, err := preparePrintFile(srgbPath)
	if err != nil {
		t.Fatalf("preparePrintFile(srgb) failed: %v", err)
	}
	if isTemp || gotPath != srgbPath {
		t.Fatalf("expected untagged sRGB PNG native fast path, got path=%q isTemp=%v", gotPath, isTemp)
	}

	// 2. Wide-gamut Display P3 PNG must convert cleanly into an 8-bit sRGB temp PNG (not untagged raw P3!).
	p3Bytes, err := editor.EncodeWithOptions(srgbImg, ".png", editor.ExportOptions{
		PreserveMetadata: true,
		Metadata:         editor.SourceMetadata{ICC: buildTestDisplayP3ICC()},
	})
	if err != nil {
		t.Fatalf("encode Display P3 PNG: %v", err)
	}
	p3Path := filepath.Join(dir, "wide_p3.png")
	if err := os.WriteFile(p3Path, p3Bytes, 0o644); err != nil {
		t.Fatal(err)
	}
	tmpPath, isTemp, err := preparePrintFile(p3Path)
	if err != nil {
		t.Fatalf("preparePrintFile(Display P3) failed: %v", err)
	}
	if !isTemp || tmpPath == p3Path {
		t.Fatalf("expected wide-gamut Display P3 PNG to convert to sRGB temp PNG, got path=%q isTemp=%v", tmpPath, isTemp)
	}
	defer os.Remove(tmpPath)

	f, err := os.Open(tmpPath)
	if err != nil {
		t.Fatalf("open converted print PNG: %v", err)
	}
	defer f.Close()
	dec, err := png.Decode(f)
	if err != nil {
		t.Fatalf("decode converted print PNG: %v", err)
	}
	// Display P3 (255, 100, 100) converted to sRGB shifts green downward (more saturated red in sRGB space).
	c := color.NRGBAModel.Convert(dec.At(4, 4)).(color.NRGBA)
	if c.G >= 100 {
		t.Fatalf("expected Display P3 -> sRGB conversion to shift G < 100 for (255,100,100), got %+v", c)
	}

	// 3. Non-native WebP with Display P3 ICC also converts cleanly to sRGB 8-bit PNG.
	webpBytes, err := editor.EncodeWithOptions(srgbImg, ".webp", editor.ExportOptions{
		PreserveMetadata: true,
		Metadata:         editor.SourceMetadata{ICC: buildTestDisplayP3ICC()},
	})
	if err != nil {
		t.Fatalf("encode Display P3 WebP: %v", err)
	}
	webpPath := filepath.Join(dir, "wide_p3.webp")
	if err := os.WriteFile(webpPath, webpBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	tmpWebp, isTempWebp, err := preparePrintFile(webpPath)
	if err != nil {
		t.Fatalf("preparePrintFile(Display P3 WebP) failed: %v", err)
	}
	if !isTempWebp {
		t.Fatalf("expected WebP to produce temp PNG, got isTemp=false path=%q", tmpWebp)
	}
	defer os.Remove(tmpWebp)
	f2, err := os.Open(tmpWebp)
	if err != nil {
		t.Fatal(err)
	}
	defer f2.Close()
	dec2, err := png.Decode(f2)
	if err != nil {
		t.Fatal(err)
	}
	c2 := color.NRGBAModel.Convert(dec2.At(4, 4)).(color.NRGBA)
	if c2.G >= 100 {
		t.Fatalf("expected Display P3 WebP -> sRGB conversion to shift G < 100, got %+v", c2)
	}

	// 4. 16-bit Display P3 PNG (*image.NRGBA64) converts cleanly to an 8-bit sRGB PNG for Windows Print Wizard.
	img16 := image.NewNRGBA64(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img16.SetNRGBA64(x, y, color.NRGBA64{R: 65535, G: 25700, B: 25700, A: 65535})
		}
	}
	p3Bytes16, err := editor.EncodeWithOptions(img16, ".png", editor.ExportOptions{
		PreserveMetadata: true,
		Metadata:         editor.SourceMetadata{ICC: buildTestDisplayP3ICC()},
	})
	if err != nil {
		t.Fatalf("encode 16-bit Display P3 PNG: %v", err)
	}
	p3Path16 := filepath.Join(dir, "wide_p3_16bit.png")
	if err := os.WriteFile(p3Path16, p3Bytes16, 0o644); err != nil {
		t.Fatal(err)
	}
	tmp16, isTemp16, err := preparePrintFile(p3Path16)
	if err != nil {
		t.Fatalf("preparePrintFile(16-bit Display P3 PNG) failed: %v", err)
	}
	if !isTemp16 || tmp16 == p3Path16 {
		t.Fatalf("expected 16-bit Display P3 PNG to produce temp 8-bit sRGB PNG, got path=%q isTemp=%v", tmp16, isTemp16)
	}
	defer os.Remove(tmp16)
	f3, err := os.Open(tmp16)
	if err != nil {
		t.Fatal(err)
	}
	defer f3.Close()
	dec3, err := png.Decode(f3)
	if err != nil {
		t.Fatal(err)
	}
	if dec3.ColorModel() == color.NRGBA64Model || dec3.ColorModel() == color.RGBA64Model || dec3.ColorModel() == color.Gray16Model {
		t.Fatalf("expected 8-bit sRGB PNG from preparePrintFile on 16-bit wide-gamut input, got 16-bit %T", dec3)
	}
	c3 := color.NRGBAModel.Convert(dec3.At(4, 4)).(color.NRGBA)
	if c3.G >= 100 {
		t.Fatalf("expected 16-bit Display P3 -> sRGB conversion to shift G < 100, got %+v", c3)
	}
}

func TestRelaunchProcessNoopOnEmptyPath(t *testing.T) {
	if err := relaunchProcess("", ""); err != nil {
		t.Fatalf("expected empty relaunch path to be a no-op, got %v", err)
	}
	if err := relaunchProcess("   ", t.TempDir()); err != nil {
		t.Fatalf("expected whitespace relaunch path to be a no-op, got %v", err)
	}
}

func TestParseCLIArgsFullScopePrintToHealthAndCascade(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "sample.png")
	if err := os.WriteFile(img, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	pHealth := parseCLIArgsFull([]string{"--health-check"}, dir)
	if pHealth.action != "health-check" {
		t.Fatalf("expected health-check action, got %+v", pHealth)
	}

	pReg := parseCLIArgsFull([]string{"--register-shell-thumb", "--scope=machine"}, dir)
	if pReg.action != "register-shell-thumb" || pReg.scope != "machine" {
		t.Fatalf("unexpected register-shell-thumb parse: %+v", pReg)
	}

	pPrintTo := parseCLIArgsFull([]string{"--print-to", img, "Microsoft Print to PDF"}, dir)
	if pPrintTo.action != "print-to" || len(pPrintTo.paths) != 1 || pPrintTo.printerName != "Microsoft Print to PDF" {
		t.Fatalf("unexpected print-to parse: %+v", pPrintTo)
	}

	pWin := parseCLIArgsFull([]string{"--new-window", "--window-origin=128,156,1280,820", img}, dir)
	if !pWin.forceNewWin || !pWin.hasWinOrigin || pWin.winX != 128 || pWin.winY != 156 || pWin.winW != 1280 || pWin.winH != 820 {
		t.Fatalf("unexpected window-origin parse: %+v", pWin)
	}

	// Fallback cascade from saved window-state.json applies (+28, +28).
	stateDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(stateDir, "window-state.json"), []byte(`{"aicsiy-main":{"x":100,"y":200,"width":1100,"height":700}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cx, cy, cw, ch, ok := resolveCascadedWindowOrigin(parsedCLI{forceNewWin: true}, stateDir)
	if !ok || cx != 128 || cy != 228 || cw != 1100 || ch != 700 {
		t.Fatalf("resolveCascadedWindowOrigin = (%d,%d,%d,%d,%v), want (128,228,1100,700,true)", cx, cy, cw, ch, ok)
	}
}

func TestShouldPrecompileStartupShadersEagerly(t *testing.T) {
	if shouldPrecompileStartupShadersEagerly(nil, "") {
		t.Fatal("empty-window cold start must defer startup shader precompilation")
	}
	if !shouldPrecompileStartupShadersEagerly([]string{`C:\photo.jpg`}, "") {
		t.Fatal("CLI file launch should precompile startup shaders eagerly")
	}
	if !shouldPrecompileStartupShadersEagerly(nil, "open") {
		t.Fatal("CLI --open action should precompile startup shaders eagerly")
	}
}

func TestSupportsDesktopShellAndAppImageRelaunch(t *testing.T) {
	for _, osName := range []string{"windows", "darwin", "linux"} {
		if !supportsDesktopShell(osName) {
			t.Fatalf("expected supportsDesktopShell(%q) == true", osName)
		}
	}
	for _, osName := range []string{"", "js", "freebsd"} {
		if supportsDesktopShell(osName) {
			t.Fatalf("expected supportsDesktopShell(%q) == false", osName)
		}
	}

	dir := t.TempDir()
	fakeAppImage := filepath.Join(dir, "aicsiy.AppImage")
	if err := os.WriteFile(fakeAppImage, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := resolveRelaunchExecutable("linux", "/tmp/.mount_abc/usr/bin/aicsiy", fakeAppImage); got != fakeAppImage {
		t.Fatalf("linux APPIMAGE relaunch = %q, want %q", got, fakeAppImage)
	}
	if got := resolveRelaunchExecutable("linux", "/usr/bin/aicsiy", dir); got != "/usr/bin/aicsiy" {
		t.Fatalf("directory APPIMAGE should fall back to exe, got %q", got)
	}
	if got := resolveRelaunchExecutable("linux", "/usr/bin/aicsiy", filepath.Join(dir, "missing.AppImage")); got != "/usr/bin/aicsiy" {
		t.Fatalf("missing APPIMAGE should fall back to exe, got %q", got)
	}
	if got := resolveRelaunchExecutable("darwin", "/Applications/aicsiy.app/Contents/MacOS/aicsiy", fakeAppImage); got != "/Applications/aicsiy.app/Contents/MacOS/aicsiy" {
		t.Fatalf("non-linux must ignore APPIMAGE, got %q", got)
	}
}

func TestOpenFileCoalescerBatchesAndDedups(t *testing.T) {
	var mu sync.Mutex
	var batches [][]string
	done := make(chan struct{}, 2)
	c := newOpenFileCoalescer(25*time.Millisecond, func(paths []string) {
		mu.Lock()
		batches = append(batches, append([]string(nil), paths...))
		mu.Unlock()
		done <- struct{}{}
	})
	defer c.stop()

	c.enqueue("")
	c.enqueue("/tmp/a.jpg")
	c.enqueue("/tmp/b.png")
	c.enqueue("/tmp/a.jpg")
	c.enqueue("/tmp/c.webp")

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for coalesced batch")
	}

	mu.Lock()
	defer mu.Unlock()
	want := []string{"/tmp/a.jpg", "/tmp/b.png", "/tmp/c.webp"}
	if len(batches) != 1 || !reflect.DeepEqual(batches[0], want) {
		t.Fatalf("batches = %v, want [%v]", batches, want)
	}

	// Enqueue then stop must discard pending paths without firing, and post-stop enqueues must be ignored.
	c.enqueue("/tmp/never.jpg")
	c.stop()
	c.enqueue("/tmp/after_stop.jpg")
	time.Sleep(50 * time.Millisecond)
	if len(batches) != 1 {
		t.Fatalf("expected stopped coalescer not to dispatch, got %d batches", len(batches))
	}
	c.mu.Lock()
	timerNil := c.timer == nil
	pendingLen := len(c.pending)
	c.mu.Unlock()
	if !timerNil || pendingLen != 0 {
		t.Fatalf("expected stopped coalescer to have nil timer and empty queue, got timerNil=%v pendingLen=%d", timerNil, pendingLen)
	}
}
