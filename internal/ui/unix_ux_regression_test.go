package ui

import (
	"encoding/binary"
	"image/color"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

func TestMacOSShortcutFormattingAndZoomAliases(t *testing.T) {
	t.Setenv("AICSIY_LOOK", "macos")
	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)

	if got := uiApp.scLabel(app.ShortcutSettings); got != "⌘," {
		t.Fatalf("scLabel(Settings) on LookMacOS = %q, want ⌘,", got)
	}
	if got := uiApp.scLabel(app.ShortcutCopyRecipe); got != "⇧⌘C" {
		t.Fatalf("scLabel(CopyRecipe) on LookMacOS = %q, want ⇧⌘C", got)
	}
	if got := formatPlatformShortcutText(uiApp.tr().CompareEmptyHint); !strings.Contains(got, "⌘V") || strings.Contains(got, "Ctrl+") {
		t.Fatalf("CompareEmptyHint on LookMacOS = %q, want ⌘V without Ctrl+", got)
	}
	if got := formatPlatformShortcutText(uiApp.tr().TriageHint); !strings.Contains(got, "⌘Z") || strings.Contains(got, "Ctrl+") {
		t.Fatalf("TriageHint on LookMacOS = %q, want ⌘Z without Ctrl+", got)
	}

	// Verify Zoom In/Out aliases include Mod+Equal, Mod+Shift+Equal, Shift+Equal, Mod+Minus with zero primary conflicts.
	zoomIn := app.ShortcutAliasesFor(app.ShortcutZoomIn)
	wantIn := map[string]bool{"Mod+Equal": false, "Mod+Shift+Equal": false, "Shift+Equal": false}
	for _, al := range zoomIn {
		if _, ok := wantIn[al.Spec]; ok {
			wantIn[al.Spec] = true
			if by := st.Settings.AliasShadowedBy(al); by != "" {
				t.Fatalf("zoom-in alias %s shadowed by primary shortcut %s", al.Spec, by)
			}
		}
	}
	for spec, seen := range wantIn {
		if !seen {
			t.Fatalf("missing zoom-in alias %s", spec)
		}
	}
	zoomOut := app.ShortcutAliasesFor(app.ShortcutZoomOut)
	foundOut := false
	for _, al := range zoomOut {
		if al.Spec == "Mod+Minus" {
			foundOut = true
			if by := st.Settings.AliasShadowedBy(al); by != "" {
				t.Fatalf("zoom-out alias Mod+Minus shadowed by primary shortcut %s", by)
			}
		}
	}
	if !foundOut {
		t.Fatal("missing zoom-out alias Mod+Minus")
	}
}

func TestRAWFallbackEngineNameAndLinuxChrome(t *testing.T) {
	if got := rawFallbackEngineName("windows"); got != "Windows WIC" {
		t.Fatalf("windows RAW fallback = %q, want Windows WIC", got)
	}
	for _, goos := range []string{"darwin", "linux"} {
		if got := rawFallbackEngineName(goos); got != "Built-in Fallback" {
			t.Fatalf("%s RAW fallback = %q, want Built-in Fallback", goos, got)
		}
	}

	t.Setenv("AICSIY_LOOK", "linux")
	st := app.NewState(&fakeHost{})
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1024, 720)
	tt.Frame()
	if _, found := tt.Find(uiApp.tr().WinClose); !found {
		t.Fatal("expected custom close button on Linux when TitleBar insets are zero")
	}
}

func TestGalleryMarqueeCancelClearsBaseMap(t *testing.T) {
	dir := t.TempDir()
	p0 := filepath.Join(dir, "a.png")
	p1 := filepath.Join(dir, "b.png")
	writeTestPNG(t, p0, 64, 64, color.RGBA{R: 120, G: 120, B: 200, A: 255})
	writeTestPNG(t, p1, 64, 64, color.RGBA{R: 200, G: 120, B: 120, A: 255})

	st := app.NewState(&fakeHost{})
	if !st.OpenPaths([]string{p0, p1}) {
		t.Fatal("OpenPaths failed")
	}
	waitReady(t, st)
	uiApp := NewAppUI(st)
	uiApp.gallerySetSelected(p0, true)

	geom := galleryGeom{padX: 20, topPad: 10, gap: 10, cardH: 120, rowStride: 130, cols: 2, startIdx: 0, count: 2}
	matches := st.Playlist.Filter("")
	// PointerDown in empty margin below cards with Shift (additive) snapshots s.marquee.base.
	if !uiApp.galleryContentInput(myui.InputEvent{Kind: myui.InputPointerDown, Button: 0, X: 25, Y: 220, Mods: myui.Shift}, geom, 600, matches) {
		t.Fatal("expected marquee PointerDown to be consumed")
	}
	if !uiApp.w2b().marquee.active || uiApp.w2b().marquee.base == nil {
		t.Fatal("expected active marquee with non-nil base map")
	}
	// Cancelled PointerMove (ev.Button < 0) must release both active and base map.
	uiApp.galleryContentInput(myui.InputEvent{Kind: myui.InputPointerMove, Button: -1, X: 100, Y: 240}, geom, 600, matches)
	if uiApp.w2b().marquee.active || uiApp.w2b().marquee.base != nil {
		t.Fatalf("expected cancelled marquee move to clear active & base, got %+v", uiApp.w2b().marquee)
	}
}

func TestIdleChromeBlockedBySecondaryModals(t *testing.T) {
	dir := t.TempDir()
	p0 := filepath.Join(dir, "img.png")
	writeTestPNG(t, p0, 128, 128, color.RGBA{R: 80, G: 120, B: 160, A: 255})

	st := app.NewState(&fakeHost{})
	st.Settings.AutoHideChrome = true
	if !st.OpenPaths([]string{p0}) {
		t.Fatal("OpenPaths failed")
	}
	waitReady(t, st)
	uiApp := NewAppUI(st)
	tt := myui.NewTester(uiApp.View, 1024, 720)
	tt.Frame()

	// Open Strip Metadata confirmation modal and advance well past chromeIdleTimeout.
	uiApp.confirmStripMetaOpen = true
	uiApp.confirmStripMetaPath = p0
	tt.Frame()
	tt.Advance(4 * time.Second)
	tt.Frame()
	if uiApp.chrome.idleHidden {
		t.Fatal("idle chrome must not auto-hide while Strip Metadata confirmation modal is open")
	}

	// Open OCR/QR modal and advance well past chromeIdleTimeout.
	uiApp.confirmStripMetaOpen = false
	uiApp.ocrQR.mu.Lock()
	uiApp.ocrQR.open = true
	uiApp.ocrQR.kind = ocrQRModeOCR
	uiApp.ocrQR.text = "hello"
	uiApp.ocrQR.mu.Unlock()
	tt.Frame()
	tt.Advance(4 * time.Second)
	tt.Frame()
	if uiApp.chrome.idleHidden {
		t.Fatal("idle chrome must not auto-hide while OCR/QR modal is open")
	}
}

func TestReadTIFFEditableStringsOverflowSafe(t *testing.T) {
	// Craft a minimal valid little-endian TIFF header with an ASCII tag whose offset+count
	// overflows uint32 on 32-bit int conversion. Must return empty cleanly without panicking.
	tiff := make([]byte, 26)
	copy(tiff[0:4], []byte{'I', 'I', 0x2A, 0x00})
	binary.LittleEndian.PutUint32(tiff[4:8], 8)
	binary.LittleEndian.PutUint16(tiff[8:10], 1)
	binary.LittleEndian.PutUint16(tiff[10:12], 0x010E) // ImageDescription
	binary.LittleEndian.PutUint16(tiff[12:14], 2)      // ASCII
	binary.LittleEndian.PutUint32(tiff[14:18], 100)
	binary.LittleEndian.PutUint32(tiff[18:22], 0xFFFFFFF0)

	desc, artist, copyrt := readTIFFEditableStrings(tiff)
	if desc != "" || artist != "" || copyrt != "" {
		t.Fatalf("expected empty fields on overflowing TIFF offset, got (%q, %q, %q)", desc, artist, copyrt)
	}
}

func TestPixelInspectorActiveSynchronized(t *testing.T) {
	dir := t.TempDir()
	p0 := filepath.Join(dir, "px.png")
	writeTestPNG(t, p0, 32, 32, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	st := app.NewState(&fakeHost{})
	if !st.OpenPaths([]string{p0}) {
		t.Fatal("OpenPaths failed")
	}
	waitReady(t, st)
	uiApp := NewAppUI(st)
	uiApp.setPixelInspectorActive(nil, true)
	uiApp.pixelInsp.mu.Lock()
	gotOn := uiApp.pixelInsp.active
	uiApp.pixelInsp.mu.Unlock()
	if !gotOn {
		t.Fatal("expected pixelInsp.active == true")
	}
	uiApp.setPixelInspectorActive(nil, false)
	uiApp.pixelInsp.mu.Lock()
	gotOff := uiApp.pixelInsp.active
	uiApp.pixelInsp.mu.Unlock()
	if gotOff {
		t.Fatal("expected pixelInsp.active == false")
	}
}
