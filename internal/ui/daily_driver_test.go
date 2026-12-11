package ui

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/editor"
	"aicsiy/internal/i18n"
	"aicsiy/internal/imgmeta"

	myui "github.com/egoist/mygo/ui"
)

func TestUnsavedMultiImageWindowCloseGuardAndJumpToNext(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "img1.png")
	p2 := filepath.Join(dir, "img2.png")
	writeTestPNG(t, p1, 160, 120, color.RGBA{220, 80, 60, 255})
	writeTestPNG(t, p2, 160, 120, color.RGBA{60, 160, 220, 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	st.OpenPaths([]string{p1})
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1200, 780)
	tt.Frame()

	// Temporary rotation in Inspect mode is view-only and must NOT mark the image dirty!
	uiApp.rotateCW()
	tt.Frame()
	if st.Viewport.Rotation90 != 90 || uiApp.UnsavedImageCount() != 0 {
		t.Fatalf("Inspect rotation must be view-only: rot=%d unsaved=%d", st.Viewport.Rotation90, uiApp.UnsavedImageCount())
	}

	// Entering Quick Edit resets view rotation cleanly and only Quick Edit rotation marks dirty.
	st.ToggleQuickEdit()
	tt.Frame()
	if st.Viewport.Rotation90 != 0 || uiApp.UnsavedImageCount() != 0 {
		t.Fatalf("EnterQuickEdit must not inherit Inspect temp rotation as dirty: rot=%d unsaved=%d", st.Viewport.Rotation90, uiApp.UnsavedImageCount())
	}
	uiApp.rotateCW()
	tt.Frame()
	if uiApp.UnsavedImageCount() != 1 {
		t.Fatalf("expected 1 unsaved image after QuickEdit rotate, got %d", uiApp.UnsavedImageCount())
	}

	// Switch to image 2 -> image 1 is saved into sessionEdits
	st.NextImage()
	waitReady(t, st)
	tt.Frame()
	if filepath.Base(st.Playlist.Current()) != "img2.png" {
		t.Fatalf("expected img2.png, got %s", st.Playlist.Current())
	}

	// Edit image 2 too -> now 2 total unsaved images across the session!
	uiApp.Recipe.Exposure = 0.5
	tt.Frame()
	if uiApp.UnsavedImageCount() != 2 {
		t.Fatalf("expected 2 unsaved images across session, got %d", uiApp.UnsavedImageCount())
	}

	// Simulate OS Alt+F4 / taskbar close via RequestWindowClose
	proceeded := false
	if uiApp.RequestWindowClose(func() { proceeded = true }) {
		t.Fatal("RequestWindowClose must block close when unsaved edits exist")
	}
	if proceeded {
		t.Fatal("proceed callback must not fire while blocked")
	}
	if uiApp.savePrompt != savePromptSwitch {
		t.Fatalf("expected savePromptSwitch, got %v", uiApp.savePrompt)
	}
	tt.Frame()
	if !tt.HasText(st.Strings().SaveJumpUnsavedBtn) {
		t.Fatalf("expected multi-unsaved modal to display %q", st.Strings().SaveJumpUnsavedBtn)
	}

	// Jump to next unsaved image (img1.png)
	if !uiApp.JumpToNextUnsaved() {
		t.Fatal("JumpToNextUnsaved should navigate to img1.png")
	}
	tt.Frame()
	if filepath.Base(st.Playlist.Current()) != "img1.png" {
		t.Fatalf("expected jump to img1.png, got %s", st.Playlist.Current())
	}

	// DiscardAllEdits clears both current and sessionEdits -> close can now proceed cleanly!
	uiApp.DiscardAllEdits()
	tt.Frame()
	if uiApp.HasAnyUnsavedEdits() {
		t.Fatalf("expected 0 unsaved edits after DiscardAllEdits, got %d", uiApp.UnsavedImageCount())
	}
	if !uiApp.RequestWindowClose(func() { proceeded = true }) {
		t.Fatal("RequestWindowClose should allow close once all edits are clean")
	}
}

func TestGalleryOverlayRenameConfirmDeleteSlideshow(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "01_sunset.png")
	p2 := filepath.Join(dir, "02_mountain.png")
	p3 := filepath.Join(dir, "03_ocean.png")
	writeTestPNG(t, p1, 140, 100, color.RGBA{240, 120, 60, 255})
	writeTestPNG(t, p2, 140, 100, color.RGBA{70, 160, 90, 255})
	writeTestPNG(t, p3, 140, 100, color.RGBA{50, 130, 230, 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	st.OpenPaths([]string{p1})
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1200, 780)
	tt.Frame()
	tr := st.Strings()

	// 1. Open Thumbnail Gallery Grid (G)
	uiApp.openGallery()
	tt.Frame()
	if _, ok := tt.Find(tr.GalleryTitle); !ok {
		t.Fatalf("expected Gallery overlay %q to render", tr.GalleryTitle)
	}
	// Close gallery cleanly via Escape
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if st.GalleryOpen {
		t.Fatal("expected Escape to close gallery overlay")
	}

	// 2. Rename Modal (F2) pre-fills stem only with fixed extension badge
	uiApp.openRenameModal()
	tt.Frame()
	if _, ok := tt.Find(tr.RenameTitle); !ok {
		t.Fatalf("expected Rename modal %q to render", tr.RenameTitle)
	}
	if uiApp.renameDraft != "01_sunset" || uiApp.renameExt != ".png" {
		t.Fatalf("expected stem-only rename draft '01_sunset' + ext '.png', got draft=%q ext=%q", uiApp.renameDraft, uiApp.renameExt)
	}
	uiApp.renameDraft = "01_golden_hour"
	uiApp.submitRename(nil)
	tt.Frame()
	if uiApp.renameOpen {
		t.Fatal("rename modal should close after successful rename")
	}
	if filepath.Base(st.Playlist.Current()) != "01_golden_hour.png" {
		t.Fatalf("expected active file renamed to 01_golden_hour.png, got %s", st.Playlist.Current())
	}

	// 3. ConfirmDelete modal protects against accidental Delete key (enabled by default)
	if !st.Settings.ConfirmDelete {
		t.Fatal("expected ConfirmDelete enabled by default")
	}
	uiApp.requestTrashCurrent(nil)
	tt.Frame()
	if !uiApp.confirmDeleteOpen {
		t.Fatal("expected confirmDeleteOpen when ConfirmDelete is enabled")
	}
	if _, ok := tt.Find(tr.ConfirmDeleteTitle); !ok {
		t.Fatalf("expected Confirm Delete dialog %q to render", tr.ConfirmDeleteTitle)
	}
	if host.trashCount != 0 {
		t.Fatal("file must not be trashed before confirmation")
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if uiApp.confirmDeleteOpen {
		t.Fatal("Escape should dismiss confirm-delete modal")
	}

	// 4. Slideshow toggle & Space pause/resume
	uiApp.toggleSlideshow(nil)
	tt.Frame()
	if !st.SlideshowActive || st.SlideshowPaused {
		t.Fatal("expected active unpaused slideshow")
	}
	if _, ok := tt.Find(uiApp.tr().SlideshowStop); !ok {
		t.Fatal("expected slideshow HUD Stop button to render")
	}
	uiApp.togglePlayPause(nil)
	tt.Frame()
	if !st.SlideshowPaused {
		t.Fatal("Space/togglePlayPause should pause slideshow")
	}
	st.SlideshowActive = false
	tt.Frame()
}

func TestSaveAsModalPerSaveEXIFStripToggle(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "camera.jpg")
	makeTestEXIFJPEG(t, srcPath, 80, 60)
	origBytes, err := os.ReadFile(srcPath)
	if err != nil {
		t.Fatal(err)
	}

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	st.OpenPaths([]string{srcPath})
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1200, 780)
	tt.Frame()
	tr := st.Strings()

	// 1. Open Save choice modal, toggle Strip EXIF, then cancel -> source MUST stay untouched!
	uiApp.openSaveChoiceModal(nil)
	tt.Frame()
	if uiApp.savePrompt != savePromptSidebar {
		t.Fatalf("expected savePromptSidebar, got %v", uiApp.savePrompt)
	}
	if uiApp.saveStripEXIF {
		t.Fatal("expected saveStripEXIF=false initially when Settings.PreserveMetadata=true")
	}
	if !tt.HasText(tr.SaveStripEXIFLabel) {
		t.Fatalf("expected EXIF strip toggle %q in Save modal", tr.SaveStripEXIFLabel)
	}
	if err := tt.Click(tr.SaveStripEXIFLabel); err != nil {
		t.Fatalf("click Strip EXIF toggle failed: %v", err)
	}
	tt.Frame()
	if !uiApp.saveStripEXIF {
		t.Fatal("clicking Strip EXIF toggle should set saveStripEXIF=true for this save")
	}
	// Cancel via Escape -> global setting & original file remain completely untouched!
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if uiApp.savePrompt != savePromptNone {
		t.Fatal("Escape should close Save modal")
	}
	if !st.Settings.PreserveMetadata {
		t.Fatal("toggling per-save Strip EXIF must NOT mutate Settings.PreserveMetadata")
	}
	afterCancel, _ := os.ReadFile(srcPath)
	if !bytes.Equal(afterCancel, origBytes) {
		t.Fatal("cancelling Save modal must never alter original file")
	}

	// 2. Open Save modal again, enable Strip EXIF, and Save As copy -> copy has NO EXIF, original still has EXIF!
	dstPath := filepath.Join(dir, "clean_copy.jpg")
	host.saveDst = dstPath
	uiApp.openSaveChoiceModal(nil)
	uiApp.saveStripEXIF = true
	uiApp.saveAsCopyAndFinish(nil)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(dstPath); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cleanBytes, err := os.ReadFile(dstPath)
	if err != nil {
		t.Fatalf("stripped copy missing: %v", err)
	}
	if meta := editor.ExtractMetadata(cleanBytes); len(meta.EXIF) != 0 {
		t.Fatalf("expected EXIF stripped from saved copy, got %d bytes", len(meta.EXIF))
	}
	origStill, _ := os.ReadFile(srcPath)
	if meta := editor.ExtractMetadata(origStill); len(meta.EXIF) == 0 {
		t.Fatal("original file EXIF must remain completely intact after Save As")
	}
}

func TestGalleryPaginationLargeDirectory(t *testing.T) {
	dir := t.TempDir()
	// Create 260 tiny PNGs (> galleryPageSize 120 and > legacy 240 hard cap)
	var first string
	for i := 0; i < 260; i++ {
		p := filepath.Join(dir, fmt.Sprintf("img_%03d.png", i))
		if i == 0 {
			first = p
		}
		writeTestPNG(t, p, 8, 8, color.RGBA{uint8(i), 100, 180, 255})
	}

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	st.OpenPaths([]string{first})
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1200, 780)
	tt.Frame()

	uiApp.openGallery()
	tt.Frame()
	if uiApp.galleryPage != 0 {
		t.Fatalf("expected galleryPage=0, got %d", uiApp.galleryPage)
	}
	if !tt.HasText("Page 1/3") {
		t.Fatalf("expected pagination indicator 'Page 1/3', texts=%v", tt.Texts())
	}
	// Click Next Page twice -> reaches Page 3/3 (items 240..259, previously unreachable!)
	if err := tt.Click("Next Page"); err != nil {
		t.Fatalf("click Next Page #1 failed: %v", err)
	}
	tt.Frame()
	if uiApp.galleryPage != 1 {
		t.Fatalf("expected galleryPage=1, got %d", uiApp.galleryPage)
	}
	if err := tt.Click("Next Page"); err != nil {
		t.Fatalf("click Next Page #2 failed: %v", err)
	}
	tt.Frame()
	if uiApp.galleryPage != 2 || !tt.HasText("Page 3/3") {
		t.Fatalf("expected galleryPage=2 (Page 3/3), got page=%d", uiApp.galleryPage)
	}
}

func makeTestEXIFJPEG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{uint8(x * 2), uint8(y * 2), 180, 255})
		}
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatal(err)
	}
	// Minimal TIFF/EXIF APP1 block with Make="AicsiyCam" and Orientation=1
	var tiff bytes.Buffer
	tiff.WriteString("MM")
	_ = binary.Write(&tiff, binary.BigEndian, uint16(42))
	_ = binary.Write(&tiff, binary.BigEndian, uint32(8))
	_ = binary.Write(&tiff, binary.BigEndian, uint16(2)) // 2 entries
	// Entry 1: Make (0x010F), ASCII (2), len 10, offset 8+2+24+4 = 38
	_ = binary.Write(&tiff, binary.BigEndian, uint16(0x010F))
	_ = binary.Write(&tiff, binary.BigEndian, uint16(2))
	_ = binary.Write(&tiff, binary.BigEndian, uint32(10))
	_ = binary.Write(&tiff, binary.BigEndian, uint32(38))
	// Entry 2: Orientation (0x0112), SHORT (3), count 1, value 1
	_ = binary.Write(&tiff, binary.BigEndian, uint16(0x0112))
	_ = binary.Write(&tiff, binary.BigEndian, uint16(3))
	_ = binary.Write(&tiff, binary.BigEndian, uint32(1))
	_ = binary.Write(&tiff, binary.BigEndian, uint16(1))
	_ = binary.Write(&tiff, binary.BigEndian, uint16(0))
	_ = binary.Write(&tiff, binary.BigEndian, uint32(0)) // next IFD
	tiff.WriteString("AicsiyCam\x00")

	out := editor.InjectMetadata(jpg.Bytes(), ".jpg", editor.SourceMetadata{EXIF: tiff.Bytes()})
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLosslessJPEGRotateOverwriteAndResizeExport(t *testing.T) {
	dir := t.TempDir()
	jpgPath := filepath.Join(dir, "shot.jpg")
	makeTestEXIFJPEG(t, jpgPath, 100, 60)

	rawBefore, err := os.ReadFile(jpgPath)
	if err != nil {
		t.Fatal(err)
	}

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	st.OpenPaths([]string{jpgPath})
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1200, 780)
	tt.Frame()

	// Enter Quick Edit and rotate 90° CW -> pure D4 rotation -> saveOverwrite performs bit-exact lossless EXIF orientation patch!
	st.ToggleQuickEdit()
	tt.Frame()
	uiApp.rotateCW()
	tt.Frame()
	uiApp.saveOverwriteAndFinish(nil)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		rawAfter, _ := os.ReadFile(jpgPath)
		if !bytes.Equal(rawAfter, rawBefore) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	rawAfter, err := os.ReadFile(jpgPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(rawAfter) != len(rawBefore) {
		t.Fatalf("expected lossless in-place JPEG rotate (same byte length %d), got %d", len(rawBefore), len(rawAfter))
	}
	meta, ok := imgmeta.ReadBytes(rawAfter)
	if !ok || !strings.Contains(meta.Make, "AicsiyCam") {
		t.Fatalf("expected preserved EXIF Make 'AicsiyCam', got ok=%v make=%q", ok, meta.Make)
	}
	if orient := imgmeta.ReadOrientation(rawAfter); orient != 6 {
		t.Fatalf("expected EXIF Orientation=6 after 90° CW lossless rotate, got %d", orient)
	}

	// Verify Output Resize export end-to-end via saveAsCopyAndFinish
	pngPath := filepath.Join(dir, "src.png")
	dstPath := filepath.Join(dir, "resized.png")
	writeTestPNG(t, pngPath, 200, 100, color.RGBA{90, 180, 240, 255})
	host.saveDst = dstPath
	st.OpenPaths([]string{pngPath})
	waitReady(t, st)
	tt.Frame()

	uiApp.Recipe.ResizeW = 80
	uiApp.Recipe.ResizeH = 40
	uiApp.saveAsCopyAndFinish(nil)
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(dstPath); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	f, err := os.Open(dstPath)
	if err != nil {
		t.Fatalf("resized export missing: %v", err)
	}
	defer f.Close()
	cfg, err := png.DecodeConfig(f)
	if err != nil {
		t.Fatalf("png.DecodeConfig failed: %v", err)
	}
	if cfg.Width != 80 || cfg.Height != 40 {
		t.Fatalf("expected resized export 80x40, got %dx%d", cfg.Width, cfg.Height)
	}
}

func makeAnimatedWebPForUI(t *testing.T, path string) {
	t.Helper()
	frame := func(c color.RGBA) []byte {
		img := image.NewRGBA(image.Rect(0, 0, 48, 32))
		for y := 0; y < 32; y++ {
			for x := 0; x < 48; x++ {
				img.SetRGBA(x, y, c)
			}
		}
		wp, err := editor.EncodeBytes(img, ".webp")
		if err != nil {
			t.Fatal(err)
		}
		return wp[12:] // VP8L chunk
	}
	writeChunk := func(b *bytes.Buffer, fourCC string, payload []byte) {
		b.WriteString(fourCC)
		_ = binary.Write(b, binary.LittleEndian, uint32(len(payload)))
		b.Write(payload)
		if len(payload)&1 == 1 {
			b.WriteByte(0)
		}
	}
	var body bytes.Buffer
	var vp8x [10]byte
	vp8x[0] = 0x02 | 0x10
	vp8x[4] = 47
	vp8x[7] = 31
	writeChunk(&body, "VP8X", vp8x[:])
	var anim [6]byte
	writeChunk(&body, "ANIM", anim[:])
	for _, c := range []color.RGBA{{230, 50, 50, 255}, {50, 210, 80, 255}} {
		var anmf bytes.Buffer
		var hdr [16]byte
		hdr[6] = 47
		hdr[9] = 31
		hdr[12] = 100 // 100ms
		anmf.Write(hdr[:])
		anmf.Write(frame(c))
		writeChunk(&body, "ANMF", anmf.Bytes())
	}
	var riff bytes.Buffer
	riff.WriteString("RIFF")
	_ = binary.Write(&riff, binary.LittleEndian, uint32(4+body.Len()))
	riff.WriteString("WEBP")
	riff.Write(body.Bytes())
	if err := os.WriteFile(path, riff.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAnimatedWebPPlaybackStepAndQuickEditBridge(t *testing.T) {
	dir := t.TempDir()
	wpPath := filepath.Join(dir, "loop.webp")
	makeAnimatedWebPForUI(t, wpPath)

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	st.OpenPaths([]string{wpPath})
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1200, 780)
	tt.Frame()

	_, asset, _ := st.CurrentAsset()
	if asset == nil || asset.AnimDecoder == nil {
		t.Fatal("expected animated WebP asset with AnimDecoder")
	}
	if asset.AnimInfo() == nil || asset.AnimInfo().FrameCount() != 2 {
		t.Fatalf("expected 2 animation frames, got %v", asset.AnimInfo())
	}
	if !tt.HasText("1/2") && !tt.HasText("2/2") {
		t.Fatal("expected animation HUD frame counter (1/2) to render")
	}

	// Step forward one frame -> should pause and advance cleanly
	if !uiApp.stepAnimOrPage(1) {
		t.Fatal("stepAnimOrPage(+1) failed")
	}
	tt.Frame()
	if asset.EnsurePlayer().Playing() {
		t.Fatal("stepping a frame should pause playback")
	}

	// Entering Quick Edit on a paused animation should bridge the current paused frame into a StaticBitmap cleanly!
	st.EnterQuickEdit(false)
	tt.Frame()
	if asset.EnsureAnimStaticBitmap(asset.EnsurePlayer().Position()) == nil {
		t.Fatal("expected EnsureAnimStaticBitmap to provide current paused frame for Quick Edit")
	}
}

func TestInspectStripsEditActionsAndKeepsSaveAsAndTempRotate(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "sample.png")
	writeTestPNG(t, imgPath, 120, 80, color.RGBA{90, 140, 210, 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	st.OpenPaths([]string{imgPath})
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1200, 780)
	tt.Frame()

	// 1. Inspect mode rotation & horizontal/vertical flip are temporary view-only: never mark dirty, never block close.
	tt.Key(0, myui.KeyR)
	tt.Key(0, myui.KeyH)
	tt.Key(0, myui.KeyV)
	tt.Frame()
	if st.Viewport.Rotation90 != 90 || !st.Viewport.FlipH || !st.Viewport.FlipV {
		t.Fatalf("expected temporary Viewport rot=90 flipH=true flipV=true in Inspect, got rot=%d flipH=%v flipV=%v", st.Viewport.Rotation90, st.Viewport.FlipH, st.Viewport.FlipV)
	}
	if uiApp.Recipe.FlipH || uiApp.Recipe.FlipV || uiApp.hasUnsavedEdits() || uiApp.UnsavedImageCount() != 0 {
		t.Fatalf("Inspect temp rotation/flip must never mutate Recipe or mark unsaved edits")
	}
	if !uiApp.RequestWindowClose(func() {}) {
		t.Fatalf("Inspect temp rotation/flip must not block window close")
	}

	// 2. Inspect mode Command Palette hides editing-only actions (Copy/Paste Recipe, Auto Enhance) while keeping Save As & Flip H/V.
	entries := uiApp.buildPaletteEntries()
	hasSaveAs, hasFlipH, hasFlipV := false, false, false
	for _, e := range entries {
		switch e.id {
		case "cmd-save-as":
			hasSaveAs = true
		case "cmd-flip-h":
			hasFlipH = true
		case "cmd-flip-v":
			hasFlipV = true
		case "cmd-copy-recipe", "cmd-paste-recipe", "cmd-auto-enhance":
			t.Fatalf("Inspect mode palette should not expose editing command %q", e.id)
		}
	}
	if !hasSaveAs || !hasFlipH || !hasFlipV {
		t.Fatalf("expected Save As and Flip H/V in Inspect mode palette, got saveAs=%v flipH=%v flipV=%v", hasSaveAs, hasFlipH, hasFlipV)
	}

	// 3. Ctrl+S in Inspect mode opens the OS native Save File Dialog directly (no redundant intermediate modal).
	host.saveDst = filepath.Join(dir, "inspect_direct_copy.png")
	tt.Key(myui.Cmd, myui.KeyS)
	tt.Frame()
	if uiApp.savePrompt != savePromptNone {
		t.Fatalf("expected Ctrl+S in Inspect to open native Save File Dialog directly without modal, got prompt=%d", uiApp.savePrompt)
	}
	if host.saveDialogCalls != 1 {
		t.Fatalf("expected Ctrl+S in Inspect to invoke native SaveFileDialog once, got %d", host.saveDialogCalls)
	}
	uiApp.WaitForPendingSaves(3 * time.Second)

	// 4. Entering Quick Edit does NOT inherit Inspect temp flip; flipping inside Quick Edit mutates Recipe and marks dirty.
	st.ToggleQuickEdit()
	tt.Frame()
	if st.Viewport.FlipH || st.Viewport.FlipV || uiApp.Recipe.FlipH || uiApp.Recipe.FlipV || uiApp.hasUnsavedEdits() {
		t.Fatalf("EnterQuickEdit must not inherit Inspect temp flip: vp=(%v,%v) rec=(%v,%v)", st.Viewport.FlipH, st.Viewport.FlipV, uiApp.Recipe.FlipH, uiApp.Recipe.FlipV)
	}
	tt.Key(0, myui.KeyH)
	tt.Frame()
	if !st.Viewport.FlipH || !uiApp.Recipe.FlipH || !uiApp.hasUnsavedEdits() {
		t.Fatalf("QuickEdit flip H must update both Viewport & Recipe and mark dirty: vp=%v rec=%v dirty=%v", st.Viewport.FlipH, uiApp.Recipe.FlipH, uiApp.hasUnsavedEdits())
	}
}

func TestTallOversizedImageRendersViaRasterTilesInStage(t *testing.T) {
	dir := t.TempDir()
	tallPath := filepath.Join(dir, "webtoon.png")
	writeTestPNG(t, tallPath, 120, 14000, color.RGBA{120, 180, 240, 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	st.OpenPaths([]string{tallPath})
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1200, 780)
	tt.Frame()

	_, asset, _ := st.CurrentAsset()
	if asset == nil || !asset.HasRasterTiles() {
		t.Fatal("expected tall 120x14000 PNG to enable raster tiling")
	}
	// Zoom to 100% (1:1) and render a frame -> exercises stage.go DrawRasterRegion path without panic.
	st.Viewport.FitMode = false
	st.Viewport.Scale = st.Viewport.ActualScale()
	tt.Frame()
	if st.Viewport.Scale <= 0 {
		t.Fatalf("unexpected viewport scale %v", st.Viewport.Scale)
	}
}

func TestSaveModalOrderOverwriteGuardsAndMultiDirtyChain(t *testing.T) {
	dir := t.TempDir()
	img1 := filepath.Join(dir, "01_a.png")
	img2 := filepath.Join(dir, "02_b.png")
	writeTestPNG(t, img1, 100, 80, color.RGBA{200, 80, 60, 255})
	writeTestPNG(t, img2, 100, 80, color.RGBA{60, 140, 220, 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	st.OpenPaths([]string{img1})
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1200, 780)
	tt.Frame()
	tr := st.Strings()

	// 1. Native 3-band desktop Save dialog places primary "Save As..." as the trailing rightmost CTA
	//    on the same horizontal footer row as "Save to This Image".
	st.EnterQuickEdit(false)
	tt.Frame()
	uiApp.Recipe.Exposure = 0.4
	uiApp.requestFinishEditing()
	tt.Frame()
	saveAsRect, ok1 := tt.Find(tr.SaveAsNewBtn)
	overwriteRect, ok2 := tt.Find(tr.SaveToCurrentBtn)
	if !ok1 || !ok2 {
		t.Fatalf("expected both Save As and Save to This Image in modal, got ok1=%v ok2=%v", ok1, ok2)
	}
	if math.Abs(float64(saveAsRect.Y-overwriteRect.Y)) > 1.0 || saveAsRect.X <= overwriteRect.X+overwriteRect.W {
		t.Fatalf("expected Save As (%+v) strictly right of Save to This Image (%+v) in horizontal footer", saveAsRect, overwriteRect)
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	// 2. Multi-image dirty close chain: edit img1 AND img2, request window close, save img2 ->
	//    proceed callback MUST NOT fire yet; app must jump to img1 and re-prompt until img1 is saved too!
	st.NextImage()
	waitReady(t, st)
	tt.Frame()
	uiApp.Recipe.Warmth = 18
	tt.Frame()
	if uiApp.UnsavedImageCount() != 2 {
		t.Fatalf("expected 2 dirty images, got %d", uiApp.UnsavedImageCount())
	}
	closed := false
	if uiApp.RequestWindowClose(func() { closed = true }) {
		t.Fatal("RequestWindowClose must block while 2 images are dirty")
	}
	tt.Frame()

	// Save img2 (current) -> must chain to img1 instead of closing!
	uiApp.saveOverwriteAndFinish(nil)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if filepath.Base(st.Playlist.Current()) == "01_a.png" && uiApp.savePrompt == savePromptSwitch {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	tt.Frame()
	if closed {
		t.Fatal("window close callback fired prematurely while img1 still had unsaved edits!")
	}
	if filepath.Base(st.Playlist.Current()) != "01_a.png" || uiApp.savePrompt != savePromptSwitch {
		t.Fatalf("expected chain to jump to 01_a.png with savePromptSwitch, got cur=%s prompt=%v", st.Playlist.Current(), uiApp.savePrompt)
	}

	// Now save img1 -> all edits clean -> close callback MUST fire!
	uiApp.saveOverwriteAndFinish(nil)
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if closed {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !closed {
		t.Fatal("expected close callback to fire once final dirty image finished saving")
	}

	// 3. Read-only / SVG / animated formats MUST disallow in-place overwrite!
	svgPath := filepath.Join(dir, "vector.svg")
	if err := os.WriteFile(svgPath, []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" fill="#38BDF8"/></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}
	st.OpenPaths([]string{svgPath})
	waitReady(t, st)
	tt.Frame()
	st.EnterQuickEdit(false)
	tt.Frame()
	uiApp.Recipe.Contrast = 12
	if ok, reason := uiApp.canOverwriteCurrent(); ok || reason == "" {
		t.Fatalf("expected SVG to disallow overwrite with clear reason, got ok=%v reason=%q", ok, reason)
	}
	uiApp.requestFinishEditing()
	tt.Frame()
	if _, hasOverwrite := tt.Find(tr.SaveToCurrentBtn); hasOverwrite {
		t.Fatal("Save modal must hide Save to This Image for non-overwritable SVG format")
	}
	if _, hasSaveAs := tt.Find(tr.SaveAsNewBtn); !hasSaveAs {
		t.Fatal("Save modal must keep Save As available for SVG format")
	}
}

func TestAnnotationFollowsRotateFlipAndResizeUndoSync(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "sample.png")
	writeTestPNG(t, imgPath, 200, 100, color.RGBA{120, 160, 200, 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	st.OpenPaths([]string{imgPath})
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1200, 780)
	tt.Frame()

	// 1. Place an annotation, then rotate CW & flip H inside QuickEdit -> annotation coordinates follow!
	st.EnterQuickEdit(false)
	tt.Frame()
	uiApp.Annotations.Items = append(uiApp.Annotations.Items, editor.Annotation{
		Kind:  editor.AnnotateRect,
		X0:    0.1,
		Y0:    0.2,
		X1:    0.3,
		Y1:    0.4,
		Width: 0.01,
	})
	uiApp.rotateCW()
	// (0.1, 0.2) -> (0.8, 0.1)
	if math.Abs(uiApp.Annotations.Items[0].X0-0.8) > 1e-6 || math.Abs(uiApp.Annotations.Items[0].Y0-0.1) > 1e-6 {
		t.Fatalf("expected annotation to rotate CW with image, got (%.3f, %.3f)", uiApp.Annotations.Items[0].X0, uiApp.Annotations.Items[0].Y0)
	}
	uiApp.toggleFlipH()
	// (0.8, 0.1) -> (0.2, 0.1)
	if math.Abs(uiApp.Annotations.Items[0].X0-0.2) > 1e-6 || math.Abs(uiApp.Annotations.Items[0].Y0-0.1) > 1e-6 {
		t.Fatalf("expected annotation to flip H with image, got (%.3f, %.3f)", uiApp.Annotations.Items[0].X0, uiApp.Annotations.Items[0].Y0)
	}

	// 2. Output Resize changes MUST be tracked in Undo/Redo snapshots and sync drafts on Undo!
	uiApp.recordEditSnapshot()
	uiApp.Recipe.ResizeW = 100
	uiApp.Recipe.ResizeH = 50
	uiApp.resizeWDraft = "100"
	uiApp.resizeHDraft = "50"
	if uiApp.snapshotsEqual(uiApp.editUndo[len(uiApp.editUndo)-1], uiApp.currentEditSnapshot()) {
		t.Fatal("snapshotsEqual must distinguish ResizeW/ResizeH changes")
	}
	uiApp.performUndo(nil)
	if uiApp.Recipe.ResizeW != 0 || uiApp.Recipe.ResizeH != 0 {
		t.Fatalf("Undo should restore ResizeW/H to 0, got %dx%d", uiApp.Recipe.ResizeW, uiApp.Recipe.ResizeH)
	}
	if uiApp.resizeWDraft != "" || uiApp.resizeHDraft != "" {
		t.Fatalf("Undo should clear stale resize drafts for resync, got %q x %q", uiApp.resizeWDraft, uiApp.resizeHDraft)
	}
}

func TestPureCanvasFullscreenEscLockZoomAndReduceTransparency(t *testing.T) {
	dir := t.TempDir()
	img1 := filepath.Join(dir, "01.png")
	img2 := filepath.Join(dir, "02.png")
	writeTestPNG(t, img1, 600, 400, color.RGBA{100, 150, 200, 255})
	writeTestPNG(t, img2, 600, 400, color.RGBA{200, 150, 100, 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	st.OpenPaths([]string{img1})
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1200, 780)
	tt.Frame()

	// 1. ReduceTransparency targets Liquid Glass surfaces/buttons only and must NOT disable OS window backdrops!
	st.SetBgStyle(app.BgMica)
	st.Settings.ReduceTransparency = true
	st.ApplySettings()
	if host.backdrop != app.BackdropMica {
		t.Fatal("ReduceTransparency=true must keep OS Mica window backdrop enabled")
	}

	// 2. TogglePin persists AlwaysOnTop into Settings and restores via ApplySettings!
	st.TogglePin()
	if !st.Pinned || !st.Settings.AlwaysOnTop {
		t.Fatalf("TogglePin must persist AlwaysOnTop: pinned=%v setting=%v", st.Pinned, st.Settings.AlwaysOnTop)
	}

	// 3. Pure Canvas hides Slideshow HUD!
	uiApp.toggleSlideshow(nil)
	tt.Frame()
	if _, ok := tt.Find(uiApp.tr().SlideshowStop); !ok {
		t.Fatal("expected Slideshow HUD Stop button in standard view")
	}
	st.PureCanvas = true
	tt.Frame()
	if _, ok := tt.Find(uiApp.tr().SlideshowStop); ok {
		t.Fatal("Pure Canvas must hide Slideshow HUD completely")
	}
	st.PureCanvas = false
	st.SlideshowActive = false
	tt.Frame()

	// 4. Esc exits Fullscreen cleanly!
	host.fullscreen = true
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if host.fullscreen {
		t.Fatal("expected Escape to exit fullscreen mode")
	}

	// 5. LockZoom preserves zoom scale across NextImage!
	st.Settings.LockZoom = true
	st.Viewport.FitMode = false
	st.Viewport.Scale = 2.0
	st.NextImage()
	waitReady(t, st)
	if st.Viewport.FitMode || math.Abs(float64(st.Viewport.Scale-2.0)) > 1e-4 {
		t.Fatalf("LockZoom must preserve Scale=2.0 across image switch, got fit=%v scale=%.3f", st.Viewport.FitMode, st.Viewport.Scale)
	}

	// 6. Shift+G toggles Light/Dark alpha checkerboard mode!
	if st.Settings.AlphaGridLight {
		t.Fatal("expected dark alpha grid by default")
	}
	tt.Key(myui.Shift, myui.KeyG)
	tt.Frame()
	if !st.Settings.AlphaGridLight {
		t.Fatal("expected Shift+G to toggle Light transparency checkerboard")
	}
}

func TestBatch5DesktopMuscleMemoryAndUIPolish(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "01.png")
	p2 := filepath.Join(dir, "02.png")
	p3 := filepath.Join(dir, "03.png")
	writeTestPNG(t, p1, 320, 240, color.RGBA{200, 60, 60, 255})
	writeTestPNG(t, p2, 320, 240, color.RGBA{60, 200, 60, 255})
	writeTestPNG(t, p3, 320, 240, color.RGBA{60, 60, 200, 255})

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangZH
	uiApp := NewAppUI(st)

	// 1. Welcome state Command Palette hides image-only commands & supports bilingual search.
	uiApp.paletteQuery = "rotate"
	if got := uiApp.buildPaletteEntries(); len(got) != 0 {
		t.Fatalf("expected image-only 'rotate' hidden on Welcome screen, got %d entries", len(got))
	}
	uiApp.paletteQuery = "settings"
	if got := uiApp.buildPaletteEntries(); len(got) == 0 || got[0].id != "cmd-settings" {
		t.Fatalf("expected bilingual keyword 'settings' to match cmd-settings in ZH UI, got %+v", got)
	}
	uiApp.paletteQuery = ""

	// Open images
	if err := st.OpenPath(p1); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()

	// 2. Bilingual keyword search in ZH UI finds image commands once an image is open.
	uiApp.paletteQuery = "rotate"
	foundRot := false
	for _, e := range uiApp.buildPaletteEntries() {
		if e.id == "cmd-rot-cw" {
			foundRot = true
			break
		}
	}
	if !foundRot {
		t.Fatal("expected bilingual keyword 'rotate' to match cmd-rot-cw in ZH UI")
	}
	uiApp.paletteQuery = ""

	// 3. Mouse side buttons (KeyForward / KeyBack) navigate Next / Prev image.
	tt.Key(0, myui.KeyForward)
	tt.Frame()
	if st.Playlist.Index() != 1 {
		t.Fatalf("KeyForward should advance to index 1, got %d", st.Playlist.Index())
	}
	tt.Key(0, myui.KeyBack)
	tt.Frame()
	if st.Playlist.Index() != 0 {
		t.Fatalf("KeyBack should return to index 0, got %d", st.Playlist.Index())
	}

	// 4. Horizontal two-finger touchpad swipe in Fit navigates Next image cleanly.
	for i := 0; i < 10; i++ {
		tt.Scroll(st.StageW*0.5, st.StageH*0.5, 10, 0)
	}
	tt.Frame()
	if st.Playlist.Index() != 1 {
		t.Fatalf("horizontal touchpad swipe should advance to index 1, got %d", st.Playlist.Index())
	}

	// 5. Open-target onboarding modal coalesces rapid burst multi-file forwards instead of overwriting!
	st.Settings.OpenTarget = app.OpenAskEveryTime
	uiApp.requestOpenTargets([]string{p1})
	uiApp.requestOpenTargets([]string{p2, p1})
	uiApp.requestOpenTargets([]string{p3})
	if len(uiApp.pendingOpenPaths) != 3 {
		t.Fatalf("expected burst requestOpenTargets to coalesce 3 unique paths, got %v", uiApp.pendingOpenPaths)
	}
	uiApp.pendingOpenPaths = nil

	// 6. Shift+Delete always opens Permanent Delete confirmation (even when ConfirmDelete=false) and deletes file on Enter!
	st.Settings.ConfirmDelete = false
	targetToDelete := st.Playlist.Current()
	tt.Key(myui.Shift, myui.KeyDelete)
	tt.Frame()
	if !uiApp.confirmDeleteOpen || !uiApp.confirmPermDelete {
		t.Fatalf("Shift+Delete must open permanent delete confirmation modal, got open=%v perm=%v", uiApp.confirmDeleteOpen, uiApp.confirmPermDelete)
	}
	if _, err := os.Stat(targetToDelete); err != nil {
		t.Fatal("file must not be deleted before confirming permanent delete")
	}
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if _, err := os.Stat(targetToDelete); !os.IsNotExist(err) {
		t.Fatalf("expected %q to be permanently deleted from disk, stat err=%v", targetToDelete, err)
	}
	if st.Playlist.Len() != 2 {
		t.Fatalf("expected playlist length 2 after permanent delete, got %d", st.Playlist.Len())
	}
}
