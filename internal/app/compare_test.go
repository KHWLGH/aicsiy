package app

import (
	"archive/zip"
	"bytes"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestCompareStateLifecycleSwapAndStepping(t *testing.T) {
	dir := t.TempDir()
	mkFile := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte{0x89, 'P', 'N', 'G'}, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p0 := mkFile("00.png")
	p1 := mkFile("01.png")
	p2 := mkFile("02.png")
	ext := mkFile("ext.png")

	st := NewState(nil)
	defer st.CloseImage()

	if !st.OpenPaths([]string{p0, p1, p2}) {
		t.Fatal("OpenPaths failed")
	}
	// EnterCompare sets A = p0, B = p1, Focus = A, SyncLock = true, SideBySide.
	if !st.EnterCompare() {
		t.Fatal("EnterCompare failed")
	}
	if !st.Compare.Active || st.Compare.Layout != CompareSideBySide || st.Compare.Focus != CompareSlotA || !st.Compare.SyncLock {
		t.Fatalf("unexpected initial Compare state: %+v", st.Compare)
	}
	if st.Compare.SlotA.Path != p0 || st.Compare.SlotB.Path != p1 {
		t.Fatalf("unexpected initial slots: A=%q B=%q", st.Compare.SlotA.Path, st.Compare.SlotB.Path)
	}

	// Stepping focused slot B skips partner A (p0) when playlist has > 2 images.
	st.SetCompareFocus(CompareSlotB)
	if !st.StepCompareFocused(+1) || st.Compare.SlotB.Path != p2 {
		t.Fatalf("step B +1 from p1 got %q, want %q", st.Compare.SlotB.Path, p2)
	}
	if !st.StepCompareFocused(+1) || st.Compare.SlotB.Path != p1 {
		t.Fatalf("step B +1 from p2 should skip A(p0) and wrap to p1, got %q", st.Compare.SlotB.Path)
	}

	// Swap exchanges both paths and viewports.
	st.Compare.SlotA.Viewport.FitMode = false
	st.Compare.SlotA.Viewport.Scale = 2.0
	st.SwapCompareSlots()
	if st.Compare.SlotA.Path != p1 || st.Compare.SlotB.Path != p0 || st.Compare.SlotB.Viewport.Scale != 2.0 {
		t.Fatalf("SwapCompareSlots failed: A=(%q,%.1f) B=(%q,%.1f)",
			st.Compare.SlotA.Path, st.Compare.SlotA.Viewport.Scale,
			st.Compare.SlotB.Path, st.Compare.SlotB.Viewport.Scale)
	}

	// ExitCompare(true) commits the focused slot (SlotB = p0) back into Playlist.
	st.ExitCompare(true)
	if st.Compare.Active {
		t.Fatal("expected Compare inactive after ExitCompare")
	}
	if st.Playlist.Current() != p0 {
		t.Fatalf("expected ExitCompare to commit focused p0, got %q", st.Playlist.Current())
	}

	// EnterCompareWith focuses Slot B with the given path.
	if !st.EnterCompareWith(p2) {
		t.Fatal("EnterCompareWith failed")
	}
	if st.Compare.Focus != CompareSlotB || st.Compare.SlotA.Path != p0 || st.Compare.SlotB.Path != p2 {
		t.Fatalf("EnterCompareWith mismatch: %+v", st.Compare)
	}

	// External path in focused slot commits cleanly via OpenPath on ExitCompare(true).
	st.SetCompareSlotPath(CompareSlotB, ext)
	st.ExitCompare(true)
	if st.Playlist.Current() != ext {
		t.Fatalf("expected ExitCompare with external file to open %q, got %q", ext, st.Playlist.Current())
	}

	// Single-image explicit list enters Compare with empty Slot B.
	single := NewState(nil)
	defer single.Cache.Clear()
	if !single.OpenPaths([]string{p0}) {
		t.Fatal("single OpenPaths failed")
	}
	// Restrict to single file in its own dir.
	soloDir := t.TempDir()
	soloFile := filepath.Join(soloDir, "solo.png")
	if err := os.WriteFile(soloFile, []byte{0x89, 'P', 'N', 'G'}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := single.OpenPath(soloFile); err != nil {
		t.Fatal(err)
	}
	if !single.EnterCompare() {
		t.Fatal("single EnterCompare failed")
	}
	if single.Compare.SlotA.Path != soloFile || single.Compare.SlotB.Path != "" {
		t.Fatalf("expected solo compare A=%q B=\"\", got A=%q B=%q", soloFile, single.Compare.SlotA.Path, single.Compare.SlotB.Path)
	}
}

func TestSyncCompareViewportAndTransferLayout(t *testing.T) {
	insets := SafeInsets{Top: 52, Bottom: 52, Left: 14, Right: 14}
	const paneW, paneH = float32(640), float32(720)

	// 1. Identical 4000x3000 images stay matched in scale & offset.
	a := NewViewport()
	b := NewViewport()
	aFit := a.FitScale(paneW, paneH, 4000, 3000, insets)
	a.FitMode = false
	a.Scale = aFit * 2.5
	a.OffsetX = 120
	a.OffsetY = -80
	a.ClampPan(paneW, paneH, 4000, 3000, insets)

	SyncCompareViewport(&a, paneW, paneH, 4000, 3000, &b, paneW, paneH, 4000, 3000, insets)
	if math.Abs(float64(b.Scale-a.Scale)) > 1e-4 || math.Abs(float64(b.OffsetX-a.OffsetX)) > 0.25 || math.Abs(float64(b.OffsetY-a.OffsetY)) > 0.25 {
		t.Fatalf("identical sync mismatch: A=(%.4f,%.2f,%.2f) B=(%.4f,%.2f,%.2f)", a.Scale, a.OffsetX, a.OffsetY, b.Scale, b.OffsetX, b.OffsetY)
	}

	// 2. Mismatched 4000x3000 vs 2000x1500 match Fit-relative zoom (2.5x Fit) and normalized center offset.
	c := NewViewport()
	SyncCompareViewport(&a, paneW, paneH, 4000, 3000, &c, paneW, paneH, 2000, 1500, insets)
	cFit := c.FitScale(paneW, paneH, 2000, 1500, insets)
	gotRel := c.Scale / cFit
	if math.Abs(float64(gotRel-2.5)) > 0.01 {
		t.Fatalf("mismatched sync relZoom = %.4f, want 2.50", gotRel)
	}
	if math.Abs(float64(c.OffsetX-a.OffsetX)) > 0.5 || math.Abs(float64(c.OffsetY-a.OffsetY)) > 0.5 {
		t.Fatalf("same-aspect normalized offset mismatch: A=(%.2f,%.2f) C=(%.2f,%.2f)", a.OffsetX, a.OffsetY, c.OffsetX, c.OffsetY)
	}

	// 3. FitMode propagates cleanly.
	a.Fit()
	SyncCompareViewport(&a, paneW, paneH, 4000, 3000, &c, paneW, paneH, 2000, 1500, insets)
	if !c.FitMode {
		t.Fatal("expected dst FitMode=true when src is FitMode")
	}

	// 4. TransferCompareLayout preserves 2.5x relative zoom switching from SideBySide (640) to Split (1280).
	a.FitMode = false
	a.Scale = aFit * 2.5
	a.OffsetX = 90
	a.OffsetY = -45
	splitInsets := DefaultInspectInsets()
	TransferCompareLayout(&a, paneW, paneH, 1280, paneH, 4000, 3000, insets, splitInsets)
	newFit := a.FitScale(1280, paneH, 4000, 3000, splitInsets)
	if math.Abs(float64(a.Scale/newFit-2.5)) > 0.02 {
		t.Fatalf("TransferCompareLayout relZoom = %.4f, want ~2.50", a.Scale/newFit)
	}
}

func TestOpenArchiveClearsCompareState(t *testing.T) {
	dir := t.TempDir()
	p0 := filepath.Join(dir, "00.png")
	p1 := filepath.Join(dir, "01.png")
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	pngBytes := pngBuf.Bytes()
	if err := os.WriteFile(p0, pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p1, pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	cbzPath := filepath.Join(dir, "album.cbz")
	zf, err := os.Create(cbzPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	entry, err := zw.Create("page01.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write(pngBytes); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zf.Close(); err != nil {
		t.Fatal(err)
	}

	st := NewState(nil)
	defer st.CloseImage()
	if !st.OpenPaths([]string{p0, p1}) {
		t.Fatal("OpenPaths failed")
	}
	if !st.EnterCompare() || !st.Compare.Active {
		t.Fatal("EnterCompare failed")
	}
	if err := st.OpenArchive(cbzPath, ""); err != nil {
		t.Fatalf("OpenArchive failed: %v", err)
	}
	if st.Compare.Active {
		t.Fatal("expected OpenArchive to clear Compare.Active")
	}
	if !st.Playlist.IsArchive() {
		t.Fatal("expected Playlist.IsArchive() == true after OpenArchive")
	}
}
