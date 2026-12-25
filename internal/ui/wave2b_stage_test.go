package ui

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/i18n"
	"aicsiy/internal/platform"
	"aicsiy/internal/radiance"

	myui "github.com/egoist/mygo/ui"
)

func buildTestJPEGWithEXIFGPSAndICC(t *testing.T, w, h int, lat, lon, alt float64) ([]byte, []byte) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8((x * 3) % 256), G: uint8((y * 5) % 256), B: 140, A: 255})
		}
	}
	var raw bytes.Buffer
	if err := jpeg.Encode(&raw, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	jb := raw.Bytes()

	// Build minimal valid little-endian TIFF with IFD0 (Make, Model, GPSIFDPointer) + GPS IFD (Lat/Lon/Alt).
	makeStr := append([]byte("Sony"), 0)
	modelStr := append([]byte("ILCE-7M4"), 0)

	// Layout:
	// 0..8: TIFF header
	// 8..50: IFD0 (2 count + 3*12 entries + 4 nextIFD = 42 bytes -> ends at 50)
	// 50..55: makeStr (5) -> pad to 56
	// 56..65: modelStr (9) -> pad to 66
	// 66..144: GPS IFD (2 count + 6*12 entries + 4 nextIFD = 78 bytes -> ends at 144)
	// 144..168: Lat rationals (3*8 = 24 bytes)
	// 168..192: Lon rationals (3*8 = 24 bytes)
	// 192..200: Alt rational (8 bytes)
	var tiff bytes.Buffer
	tiff.Write([]byte{'I', 'I', 0x2A, 0x00})
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(8))

	// IFD0: 3 entries (Make 0x010F, Model 0x0110, GPSIFD 0x8825)
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(3))
	writeEntry := func(tag, typ uint16, cnt, val uint32) {
		_ = binary.Write(&tiff, binary.LittleEndian, tag)
		_ = binary.Write(&tiff, binary.LittleEndian, typ)
		_ = binary.Write(&tiff, binary.LittleEndian, cnt)
		_ = binary.Write(&tiff, binary.LittleEndian, val)
	}
	writeEntry(0x010F, 2, uint32(len(makeStr)), 50)
	writeEntry(0x0110, 2, uint32(len(modelStr)), 56)
	writeEntry(0x8825, 4, 1, 66)
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0)) // nextIFD

	tiff.Write(makeStr)
	tiff.WriteByte(0) // pad to 56
	tiff.Write(modelStr)
	tiff.WriteByte(0) // pad to 66

	// GPS IFD: 6 entries (LatRef, Lat, LonRef, Lon, AltRef, Alt)
	latRef := byte('N')
	if lat < 0 {
		latRef = 'S'
		lat = -lat
	}
	lonRef := byte('E')
	if lon < 0 {
		lonRef = 'W'
		lon = -lon
	}
	altRef := byte(0)
	if alt < 0 {
		altRef = 1
		alt = -alt
	}
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(6))
	writeEntry(0x0001, 2, 2, uint32(latRef))
	writeEntry(0x0002, 5, 3, 144)
	writeEntry(0x0003, 2, 2, uint32(lonRef))
	writeEntry(0x0004, 5, 3, 168)
	writeEntry(0x0005, 1, 1, uint32(altRef))
	writeEntry(0x0006, 5, 1, 192)
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0))

	writeDMS := func(deg float64) {
		d := math.Floor(deg)
		rem := (deg - d) * 60.0
		m := math.Floor(rem)
		s := (rem - m) * 60.0
		_ = binary.Write(&tiff, binary.LittleEndian, uint32(d))
		_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
		_ = binary.Write(&tiff, binary.LittleEndian, uint32(m))
		_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
		_ = binary.Write(&tiff, binary.LittleEndian, uint32(math.Round(s*10000)))
		_ = binary.Write(&tiff, binary.LittleEndian, uint32(10000))
	}
	writeDMS(lat)
	writeDMS(lon)
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(math.Round(alt*10)))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(10))

	// Synthetic valid-length 128-byte ICC profile marker payload
	fakeICC := make([]byte, 140)
	binary.BigEndian.PutUint32(fakeICC[0:4], uint32(len(fakeICC)))
	copy(fakeICC[16:20], "RGB ")
	copy(fakeICC[20:24], "XYZ ")
	copy(fakeICC[36:40], "acsp")

	var out bytes.Buffer
	out.Write(jb[:2]) // SOI
	// APP1 EXIF
	app1 := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	out.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(app1)+2))
	out.Write(app1)
	// APP2 ICC_PROFILE
	app2 := append([]byte("ICC_PROFILE\x00\x01\x01"), fakeICC...)
	out.Write([]byte{0xFF, 0xE2})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(app2)+2))
	out.Write(app2)
	// Remaining JPEG (DQT, SOF, DHT, SOS, entropy data, EOI)
	scanRest := jb[2:]
	out.Write(scanRest)
	return out.Bytes(), scanRest
}

// TestWave2BPixelInspectorLoupeCopyAndRuler verifies full-resolution pixel sampling (never thumbnail),
// Shift+I / top-bar / Esc toggle, single-click color copy, right-click HEX/RGB/HSL cycle,
// HDR linear nits readout, and drag-to-measure pixel ruler calculations.
func TestWave2BPixelInspectorLoupeCopyAndRuler(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "pattern_hi_res.png")
	// 400x200 image with unique 1px grid colors so full-res sampling is distinguishable from <=128px thumb.
	img := image.NewNRGBA(image.Rect(0, 0, 400, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 400; x++ {
			if x < 200 {
				img.SetNRGBA(x, y, color.NRGBA{R: 210, G: 45, B: 60, A: 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 20, G: 180, B: 240, A: 200})
			}
		}
	}
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	tt.Frame()

	// 1. Off by default (zero footprint, zero retained full-res source)
	if uiApp.pixelInsp.active || uiApp.pixelInsp.srcImg != nil {
		t.Fatal("expected Pixel Inspector inactive with zero retained source by default")
	}

	// 2. Toggle ON via Shift+I
	tt.Key(myui.Shift, myui.KeyI)
	tt.Frame()
	if !uiApp.pixelInsp.active {
		t.Fatal("expected Shift+I to activate Pixel Inspector")
	}

	_, asset, _ := st.CurrentAsset()
	iw, ih := uiApp.displayedBaseSize(float32(asset.Width), float32(asset.Height))
	disp := st.Viewport.DisplayRect(st.StageW, st.StageH, iw, ih, st.ActiveInsets())

	// 3. Hover left half (pure red-ish) -> verify full-res pixel & 9x9 patch center
	leftX := disp.X + disp.W*0.25
	midY := disp.Y + disp.H*0.50
	tt.Move(leftX, midY)
	tt.Frame()
	if !uiApp.pixelInsp.hoverValid || !uiApp.pixelInsp.patchValid {
		t.Fatal("expected Pixel Inspector hover & 9x9 patch valid over left half")
	}
	if uiApp.pixelInsp.r8 != 210 || uiApp.pixelInsp.g8 != 45 || uiApp.pixelInsp.b8 != 60 || uiApp.pixelInsp.a8 != 255 {
		t.Fatalf("expected full-res pixel (210,45,60,255), got (%d,%d,%d,%d)",
			uiApp.pixelInsp.r8, uiApp.pixelInsp.g8, uiApp.pixelInsp.b8, uiApp.pixelInsp.a8)
	}
	if center := uiApp.pixelInsp.patch[40]; center.R != 210 || center.G != 45 || center.B != 60 {
		t.Fatalf("expected 9x9 patch center (210,45,60), got %+v", center)
	}

	// 4. Right-click cycles HEX -> RGB -> HSL -> HEX without opening context menu
	if uiApp.pixelInsp.copyFormat != PixelCopyHEX {
		t.Fatalf("expected initial copy format HEX, got %v", uiApp.pixelInsp.copyFormat)
	}
	tt.RightClickAt(leftX, midY)
	tt.Frame()
	if uiApp.pixelInsp.copyFormat != PixelCopyRGB || uiApp.ctxMenuOpen {
		t.Fatalf("expected right-click to switch to RGB without opening ctx menu: fmt=%v ctxOpen=%v", uiApp.pixelInsp.copyFormat, uiApp.ctxMenuOpen)
	}
	tt.RightClickAt(leftX, midY)
	tt.Frame()
	if uiApp.pixelInsp.copyFormat != PixelCopyHSL {
		t.Fatalf("expected second right-click to switch to HSL, got %v", uiApp.pixelInsp.copyFormat)
	}
	tt.RightClickAt(leftX, midY)
	tt.Frame()
	if uiApp.pixelInsp.copyFormat != PixelCopyHEX {
		t.Fatalf("expected third right-click to wrap back to HEX, got %v", uiApp.pixelInsp.copyFormat)
	}

	// Format helpers verify HEX, RGB, HSL, and alpha
	if got := formatPixelCopyValue(PixelCopyHEX, 210, 45, 60, 255, false); got != "#D22D3C" {
		t.Fatalf("HEX format mismatch: got %q", got)
	}
	if got := formatPixelCopyValue(PixelCopyHEX, 20, 180, 240, 200, true); got != "#14B4F0C8" {
		t.Fatalf("HEX+Alpha format mismatch: got %q", got)
	}
	if got := formatPixelCopyValue(PixelCopyRGB, 210, 45, 60, 255, false); got != "rgb(210, 45, 60)" {
		t.Fatalf("RGB format mismatch: got %q", got)
	}
	if got := formatPixelCopyValue(PixelCopyHSL, 255, 0, 0, 255, false); got != "hsl(0, 100%, 50%)" {
		t.Fatalf("HSL format mismatch: got %q", got)
	}

	// 5. Drag-to-measure ruler across image
	rightX := disp.X + disp.W*0.75
	tt.Press(leftX, midY)
	tt.Move(rightX, midY+40)
	tt.Frame()
	if !uiApp.pixelInsp.dragging || !uiApp.pixelInsp.rulerActive {
		t.Fatalf("expected drag to activate ruler: dragging=%v rulerActive=%v", uiApp.pixelInsp.dragging, uiApp.pixelInsp.rulerActive)
	}
	tt.Release(rightX, midY+40)
	tt.Frame()
	if uiApp.pixelInsp.dragging || !uiApp.pixelInsp.rulerActive {
		t.Fatalf("expected ruler measurement to remain visible after release: dragging=%v rulerActive=%v", uiApp.pixelInsp.dragging, uiApp.pixelInsp.rulerActive)
	}
	rw, rh, dist, ang := pixelRulerMetrics(uiApp.pixelInsp.startImgX, uiApp.pixelInsp.startImgY, uiApp.pixelInsp.endImgX, uiApp.pixelInsp.endImgY)
	if rw < 150 || rh < 5 || dist < 150 || math.IsNaN(ang) {
		t.Fatalf("unexpected ruler metrics: w=%d h=%d dist=%.1f ang=%.1f", rw, rh, dist, ang)
	}

	// 6. HDR linear image nits estimation
	hdrImg := radiance.New(8, 8)
	for i := 0; i < 64; i++ {
		hdrImg.Set(i, 2.0, 2.0, 2.0, 1.0) // 2.0 linear = 2x SDR white nits
	}
	prevWhite := radiance.DisplaySDRWhiteNits()
	radiance.SetDisplaySDRWhiteNits(200.0)
	t.Cleanup(func() { radiance.SetDisplaySDRWhiteNits(prevWhite) })
	_, isHDR, nits := readImagePixelFast(hdrImg, 4, 4)
	if !isHDR || math.Abs(nits-400.0) > 2.0 {
		t.Fatalf("expected HDR linear 2.0 at 200 nits white -> ~400 nits, got isHDR=%v nits=%.1f", isHDR, nits)
	}

	// 7. Escape exits Pixel Inspector cleanly and drops full-res source buffer
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if uiApp.pixelInsp.active || uiApp.pixelInsp.srcImg != nil {
		t.Fatal("expected Esc to deactivate Pixel Inspector and release full-res source buffer")
	}

	// 8. Top-bar icon toggles Pixel Inspector on and off
	if err := tt.Click(uiApp.tr().PixelInspectorTitle); err != nil {
		t.Fatalf("click top-bar Pixel Inspector icon failed: %v", err)
	}
	tt.Frame()
	if !uiApp.pixelInsp.active {
		t.Fatal("expected top-bar Pixel Inspector icon to activate loupe")
	}
}

// TestWave2BDualPageLTRRTLWideSpreadAndHeadroom verifies Dual-Page LTR/RTL side-by-side rendering,
// automatic solo display of wide cross-page spreads (w > h), StepDualPage navigation,
// ShortcutToggleDualPage ('3'), and real DisplayHeadroom computation for SDR vs HDR displays.
func TestWave2BDualPageLTRRTLWideSpreadAndHeadroom(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "01_p1.png")
	p2 := filepath.Join(dir, "02_p2.png")
	p3 := filepath.Join(dir, "03_wide_spread.png")
	p4 := filepath.Join(dir, "04_p4.png")
	p5 := filepath.Join(dir, "05_p5.png")

	writeTestPNG(t, p1, 300, 500, color.RGBA{R: 220, G: 40, B: 40, A: 255})
	writeTestPNG(t, p2, 300, 500, color.RGBA{R: 40, G: 200, B: 60, A: 255})
	writeTestPNG(t, p3, 900, 500, color.RGBA{R: 40, G: 80, B: 220, A: 255}) // wide spread w > h
	writeTestPNG(t, p4, 300, 500, color.RGBA{R: 220, G: 180, B: 40, A: 255})
	writeTestPNG(t, p5, 300, 500, color.RGBA{R: 180, G: 40, B: 220, A: 255})

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	if !st.OpenPaths([]string{p1, p2, p3, p4, p5}) {
		t.Fatal("OpenPaths failed")
	}
	waitReady(t, st)
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})

	type drawnEntry struct {
		path string
		dst  myui.Rect
	}
	var drawn []drawnEntry
	uiApp.drawImageHook = func(_ *myui.Painter, dst myui.Rect, asset *decoder.Asset) {
		if asset != nil {
			drawn = append(drawn, drawnEntry{path: asset.Path, dst: dst})
		}
	}

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()

	// 1. Shortcut '3' toggles Dual-Page LTR
	tt.Key(0, myui.Key3)
	tt.Frame()
	if st.ReadingLayout != app.ReadingDualLTR {
		t.Fatalf("expected '3' shortcut to enter ReadingDualLTR, got %v", st.ReadingLayout)
	}
	// Wait for partner p2 to decode in cache
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if s, a, _ := st.Cache.Get(p2); s == cache.StateReady && a != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	drawn = nil
	tt.Frame()
	if len(drawn) != 2 {
		t.Fatalf("expected LTR dual-page to draw 2 pages side-by-side, got %d: %+v", len(drawn), drawn)
	}
	if drawn[0].path != p1 || drawn[1].path != p2 || drawn[0].dst.X >= drawn[1].dst.X {
		t.Fatalf("expected LTR order Left=p1 Right=p2, got %+v", drawn)
	}

	// 2. Switch to Manga RTL -> Left=p2, Right=p1
	st.SetReadingLayout(app.ReadingDualRTL)
	drawn = nil
	tt.Frame()
	if len(drawn) != 2 || drawn[0].path != p2 || drawn[1].path != p1 || drawn[0].dst.X >= drawn[1].dst.X {
		t.Fatalf("expected RTL order Left=p2 Right=p1, got %+v", drawn)
	}

	// 3. Pressing Right arrow steps by 2 pages (0 -> 2: wide spread p3)
	tt.Key(0, myui.KeyRight)
	waitReady(t, st)
	drawn = nil
	tt.Frame()
	if st.Playlist.Index() != 2 || st.Playlist.Current() != p3 {
		t.Fatalf("expected StepDualPage(+1) to jump from paired 0 -> 2 (wide spread), got idx=%d path=%q", st.Playlist.Index(), st.Playlist.Current())
	}
	if spread := st.DualPagePair(2); !spread.IsWideSolo || spread.IsPaired {
		t.Fatalf("expected wide spread 03 (900x500) to render solo, got %+v", spread)
	}
	if len(drawn) != 1 || drawn[0].path != p3 {
		t.Fatalf("expected wide spread to draw solo (1 asset), got %+v", drawn)
	}

	// 4. Pressing Right arrow from wide solo spread steps by 1 (2 -> 3, paired with 4)
	tt.Key(0, myui.KeyRight)
	waitReady(t, st)
	if st.Playlist.Index() != 3 || st.Playlist.Current() != p4 {
		t.Fatalf("expected StepDualPage(+1) from wide spread to land on idx=3, got %d", st.Playlist.Index())
	}

	// 5. Shortcut '3' again exits Dual-Page back to Single
	tt.Key(0, myui.Key3)
	tt.Frame()
	if st.ReadingLayout != app.ReadingSingle {
		t.Fatalf("expected second '3' shortcut to return to ReadingSingle, got %v", st.ReadingLayout)
	}

	// 6. Gain-Map DisplayHeadroom calculation: SDR fixed 1.0; HDR tracks system peak / white ratio
	if h := computeDisplayHeadroom(nil, false); h != 1.0 {
		t.Fatalf("expected SDR DisplayHeadroom == 1.0, got %.4f", h)
	}
	prevWhite := radiance.DisplaySDRWhiteNits()
	t.Cleanup(func() { radiance.SetDisplaySDRWhiteNits(prevWhite) })
	radiance.SetDisplaySDRWhiteNits(200.0)
	hHDR200 := computeDisplayHeadroom(nil, true)
	radiance.SetDisplaySDRWhiteNits(400.0)
	hHDR400 := computeDisplayHeadroom(nil, true)
	if hHDR200 <= 2.0 || hHDR400 <= 1.0 || hHDR200 <= hHDR400 {
		t.Fatalf("expected HDR DisplayHeadroom to scale inversely with SDR white nits (200->%.2f, 400->%.2f)", hHDR200, hHDR400)
	}
}

// TestWave2BInspectorGPSMapAndLosslessPrivacyStrip verifies GPS external map link provider routing,
// altitude display, and lossless zero-reencode privacy metadata stripping (retaining ICC & pixels).
func TestWave2BInspectorGPSMapAndLosslessPrivacyStrip(t *testing.T) {
	dir := t.TempDir()
	jpgPath := filepath.Join(dir, "gps_photo.jpg")
	jpgBytes, origScanRest := buildTestJPEGWithEXIFGPSAndICC(t, 160, 120, 35.6895, 139.6917, 42.5)
	if err := os.WriteFile(jpgPath, jpgBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// Hook external URL opener to capture clicked map link without launching a browser
	var openedURLs []string
	prevOpenURL := openExternalURL
	openExternalURL = func(raw string) error {
		openedURLs = append(openedURLs, raw)
		return nil
	}
	t.Cleanup(func() { openExternalURL = prevOpenURL })

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	st.Settings.MapProvider = "amap"
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	if err := st.OpenPath(jpgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 900)
	tt.SetDark(true)
	st.SidebarOpen = true
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(40 * time.Millisecond)
		tt.Frame()
		if tt.HasText("Sony ILCE-7M4") && tt.HasText("42.5 m") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	tt.Advance(240 * time.Millisecond)
	tt.Frame()

	tr := uiApp.tr()
	if !tt.HasText("Sony ILCE-7M4") || !tt.HasText("42.5 m") {
		t.Fatalf("expected Inspector EXIF camera & GPS altitude, texts=%v", tt.Texts())
	}

	// 1. Click GPS map link icon -> opens exact AMap URL
	if err := tt.Click(tr.GPSOpenMapBtn); err != nil {
		t.Fatalf("click GPS map link button failed: %v", err)
	}
	tt.Frame()
	if len(openedURLs) != 1 || !strings.HasPrefix(openedURLs[0], "https://uri.amap.com/marker?position=139.6917") {
		t.Fatalf("expected AMap URL with lon,lat, got %v", openedURLs)
	}

	// Switch provider to Google and click again
	st.Settings.MapProvider = "google"
	tt.Frame()
	if err := tt.Click(tr.GPSOpenMapBtn); err != nil {
		t.Fatalf("click GPS map link button (google) failed: %v", err)
	}
	if len(openedURLs) != 2 || !strings.Contains(openedURLs[1], "google.com/maps") {
		t.Fatalf("expected Google Maps URL, got %v", openedURLs)
	}

	// 2. Click EXIF header "Strip EXIF" button -> opens confirmation modal -> confirm lossless strip
	if err := tt.Click(tr.MenuStripMetadata); err != nil {
		t.Fatalf("click Strip Metadata button failed: %v", err)
	}
	tt.Frame()
	if !uiApp.confirmStripMetaOpen {
		t.Fatal("expected Strip Privacy Metadata confirmation modal to open")
	}
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if uiApp.confirmStripMetaOpen {
		t.Fatal("expected Enter to confirm and close Strip Privacy Metadata modal")
	}

	// Verify file on disk: zero EXIF/GPS, preserved ICC profile, bit-exact untouched scan stream!
	afterMeta := cache.ReadEXIF(jpgPath)
	if afterMeta.HasEXIF || afterMeta.HasGPS || afterMeta.Camera != "" {
		t.Fatalf("expected EXIF & GPS stripped cleanly, got %+v", afterMeta)
	}
	afterSrcMeta := editor.ExtractMetadataFile(jpgPath)
	if len(afterSrcMeta.ICC) < 128 {
		t.Fatalf("expected ICC profile preserved after privacy strip, got len=%d", len(afterSrcMeta.ICC))
	}
	afterRaw, err := os.ReadFile(jpgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasSuffix(afterRaw, origScanRest) {
		t.Fatal("expected JPEG scan stream (DQT/SOF/DHT/SOS/EOI) preserved bit-exact with zero pixel re-encoding")
	}

	// 3. Also verify lossless PNG container strip preserves iCCP + IDAT while dropping eXIf & tEXt
	var pngBuf bytes.Buffer
	srcPNG := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	if err := png.Encode(&pngBuf, srcPNG); err != nil {
		t.Fatal(err)
	}
	iccMeta := editor.SourceMetadata{
		EXIF: []byte{'I', 'I', 0x2A, 0x00, 0x08, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
		ICC:  make([]byte, 140),
	}
	copy(iccMeta.ICC[36:40], "acsp")
	withMetaPNG := editor.InjectMetadata(pngBuf.Bytes(), ".png", iccMeta)
	strippedPNG, ok := stripPrivacyMetadataBytes(withMetaPNG, ".png")
	if !ok {
		t.Fatal("expected lossless PNG privacy strip to succeed")
	}
	pngAfter := editor.ExtractMetadata(strippedPNG)
	if len(pngAfter.EXIF) != 0 || len(pngAfter.ICC) < 128 {
		t.Fatalf("expected PNG EXIF removed and ICC kept, got exif=%d icc=%d", len(pngAfter.EXIF), len(pngAfter.ICC))
	}
}

// TestWave2BHistogramHoverIndependentClipAndParade verifies Inspect-mode histogram clipping toggles
// (independent Shadow / Highlight), hover level 0..255 + % share readout, and compact RGB Parade mode.
func TestWave2BHistogramHoverIndependentClipAndParade(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "gradient.png")
	img := image.NewNRGBA(image.Rect(0, 0, 128, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 128; x++ {
			v := uint8(x * 2)
			img.SetNRGBA(x, y, color.NRGBA{R: v, G: 255 - v, B: 128, A: 255})
		}
	}
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, img)
	_ = f.Close()

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	st.SidebarOpen = true

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(40 * time.Millisecond)
		tt.Frame()
		if uiApp.metaStore.Get(imgPath, nil).Hist.Valid {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	tt.Advance(240 * time.Millisecond)
	tt.Frame()

	tr := uiApp.tr()

	// 1. Independent Shadow / Highlight clipping toggles open in Inspect mode
	if err := tt.Click(tr.ClipShadowOnly); err != nil {
		t.Fatalf("click Shadow Clip toggle in Inspect mode failed: %v", err)
	}
	tt.Frame()
	if !uiApp.grader.ShowShadowClip || uiApp.grader.ShowHighlightClip {
		t.Fatalf("expected independent ShowShadowClip=true ShowHighlightClip=false, got shadow=%v high=%v",
			uiApp.grader.ShowShadowClip, uiApp.grader.ShowHighlightClip)
	}

	if err := tt.Click(tr.ClipHighlightOnly); err != nil {
		t.Fatalf("click Highlight Clip toggle in Inspect mode failed: %v", err)
	}
	tt.Frame()
	if !uiApp.grader.ShowShadowClip || !uiApp.grader.ShowHighlightClip {
		t.Fatalf("expected both ShowShadowClip and ShowHighlightClip active, got shadow=%v high=%v",
			uiApp.grader.ShowShadowClip, uiApp.grader.ShowHighlightClip)
	}

	// Clicking Shadow again turns off ONLY Shadow
	if err := tt.Click(tr.ClipShadowOnly); err != nil {
		t.Fatalf("second click Shadow Clip failed: %v", err)
	}
	tt.Frame()
	if uiApp.grader.ShowShadowClip || !uiApp.grader.ShowHighlightClip {
		t.Fatalf("expected ShowShadowClip=false ShowHighlightClip=true, got shadow=%v high=%v",
			uiApp.grader.ShowShadowClip, uiApp.grader.ShowHighlightClip)
	}

	// 2. Hover histogram plot -> exact level 0..255 + % share readout
	shdR, ok1 := tt.Find(tr.ClipShadowOnly)
	hiR, ok2 := tt.Find(tr.ClipHighlightOnly)
	if !ok1 || !ok2 {
		t.Fatalf("missing clipping triangles in Inspector histogram: shd=%v hi=%v", ok1, ok2)
	}
	midPlotX := (shdR.X + hiR.X + hiR.W) * 0.5
	midPlotY := shdR.Y + 40
	tt.Move(midPlotX, midPlotY)
	tt.Frame()
	if !uiApp.histHoverValid || uiApp.histHoverLevel < 100 || uiApp.histHoverLevel > 160 {
		t.Fatalf("expected histogram hover near midtone (~128), got valid=%v level=%d", uiApp.histHoverValid, uiApp.histHoverLevel)
	}
	hist := uiApp.metaStore.Get(imgPath, nil).Hist
	sample, pct := histogramHoverPct(hist, uiApp.histChannel, uiApp.histHoverLevel)
	if sample.Level != uiApp.histHoverLevel || pct < 0 {
		t.Fatalf("unexpected histogram QueryLevel sample: %+v pct=%.3f", sample, pct)
	}

	// 3. Switch to compact RGB Parade mode
	if err := tt.Click(tr.HistModeParade); err != nil {
		t.Fatalf("click RGB Parade mode button failed: %v", err)
	}
	tt.Frame()
	if uiApp.histChannel != 5 || !uiApp.paradeCache.valid || !uiApp.paradeCache.parade.Valid {
		t.Fatalf("expected RGB Parade active and computed, ch=%d valid=%v", uiApp.histChannel, uiApp.paradeCache.parade.Valid)
	}
	if rendered := tt.Image(); rendered == nil {
		t.Fatal("failed to render RGB Parade frame")
	}
}

// TestWave2BCompareTopBottomAndDiffHeatmap verifies Top-Bottom split layout, GPU Diff Heatmap
// rendering (|A-B|*4 via DrawCompareDiff), bottom bar toggles, and Shift+D shortcut restore.
func TestWave2BCompareTopBottomAndDiffHeatmap(t *testing.T) {
	dir := t.TempDir()
	pA := filepath.Join(dir, "01_a.png")
	pB := filepath.Join(dir, "02_b.png")
	writeTestPNG(t, pA, 320, 200, color.RGBA{R: 220, G: 40, B: 40, A: 255})
	writeTestPNG(t, pB, 320, 200, color.RGBA{R: 40, G: 220, B: 40, A: 255})

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	if !st.OpenPaths([]string{pA, pB}) {
		t.Fatal("OpenPaths failed")
	}
	waitReady(t, st)
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	if !st.EnterCompare() {
		t.Fatal("EnterCompare failed")
	}
	waitCompareReady(t, st, app.CompareSlotA)
	waitCompareReady(t, st, app.CompareSlotB)

	tt := myui.NewTester(uiApp.View, 640, 480)
	tt.SetDark(true)
	tt.Frame()
	tr := uiApp.tr()

	// 1. Switch to Top-Bottom compare via bottom dock button
	if err := tt.Click(tr.CompareTopBottomTip); err != nil {
		t.Fatalf("click Top-Bottom compare button failed: %v", err)
	}
	tt.Frame()
	if st.Compare.Layout != app.CompareTopBottom {
		t.Fatalf("expected CompareTopBottom layout, got %v", st.Compare.Layout)
	}
	// Clicking bottom half focuses Slot B
	tt.ClickAt(320, 340)
	tt.Frame()
	if st.Compare.Focus != app.CompareSlotB {
		t.Fatalf("expected clicking bottom pane in Top-Bottom mode to focus Slot B, got %v", st.Compare.Focus)
	}

	// 2. Press Shift+D to toggle Diff Heatmap on -> renders legend and DrawCompareDiff heatmap
	tt.Key(myui.Shift, myui.KeyD)
	tt.Frame()
	if st.Compare.Layout != app.CompareDiffHeatmap {
		t.Fatalf("expected Shift+D to enable CompareDiffHeatmap, got %v", st.Compare.Layout)
	}
	if !tt.HasText("|A − B| × 4") {
		t.Fatalf("expected Diff Heatmap legend '|A − B| × 4', texts=%v", tt.Texts())
	}
	if img := tt.Image(); img == nil {
		t.Fatal("Diff Heatmap frame failed to render")
	}

	// 3. Press Shift+D again -> restores PrevLayout (CompareTopBottom)
	tt.Key(myui.Shift, myui.KeyD)
	tt.Frame()
	if st.Compare.Layout != app.CompareTopBottom {
		t.Fatalf("expected second Shift+D to restore CompareTopBottom, got %v", st.Compare.Layout)
	}
}

// TestWave2BOCRAndQRModal verifies async OCR & QR modal workflows, URL link launch button,
// clipboard copy, Escape dismissal, and graceful toast fallbacks when unsupported / not found.
func TestWave2BOCRAndQRModal(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "doc.png")
	writeTestPNG(t, imgPath, 160, 100, color.RGBA{R: 240, G: 240, B: 240, A: 255})

	prevOCR := ocrRecognizeFunc
	prevQR := qrDecodeInfoFunc
	prevOpen := openExternalURL
	t.Cleanup(func() {
		ocrRecognizeFunc = prevOCR
		qrDecodeInfoFunc = prevQR
		openExternalURL = prevOpen
	})

	var openedURL string
	openExternalURL = func(raw string) error {
		openedURL = raw
		return nil
	}

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	tt.Frame()
	tr := uiApp.tr()

	waitModal := func(wantOpen bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			uiApp.ocrQR.mu.Lock()
			loading := uiApp.ocrQR.loading
			open := uiApp.ocrQR.open
			uiApp.ocrQR.mu.Unlock()
			if !loading && open == wantOpen {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for OCR/QR modal open=%v", wantOpen)
	}

	// 1. OCR success opens Fluent 2 modal with recognized text
	ocrRecognizeFunc = func(_ context.Context, _ image.Image) (platform.OCRResult, error) {
		return platform.OCRResult{Text: "Hello Wave 2B\nSecond Line", Language: "en-US"}, nil
	}
	uiApp.startOCR(nil)
	waitModal(true)
	tt.Frame()
	if !tt.HasText(tr.OCRResultTitle) || !tt.HasText("Hello Wave 2B\nSecond Line") || !tt.HasText("en-US") {
		t.Fatalf("expected OCR modal title, text, and lang pill; texts=%v", tt.Texts())
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if uiApp.ocrQRModalOpen() {
		t.Fatal("expected Esc to close OCR modal")
	}

	// 2. OCR unsupported gracefully toasts without opening modal
	ocrRecognizeFunc = func(_ context.Context, _ image.Image) (platform.OCRResult, error) {
		return platform.OCRResult{}, platform.ErrOCRUnsupported
	}
	uiApp.startOCR(nil)
	waitModal(false)
	tt.Frame()
	if !tt.HasText(tr.OCRUnsupported) {
		t.Fatalf("expected graceful OCRUnsupported toast, texts=%v", tt.Texts())
	}

	// 3. QR URL result opens modal with Open Link button
	qrDecodeInfoFunc = func(_ image.Image) (platform.QRResult, error) {
		return platform.QRResult{Text: "https://example.com/aicsiy", Version: 2, ECLevel: "M"}, nil
	}
	uiApp.startQRScan(nil)
	waitModal(true)
	tt.Frame()
	if !tt.HasText(tr.QRResultTitle) || !tt.HasText(tr.QROpenURLBtn) || !tt.HasText("QR v2 · M") {
		t.Fatalf("expected QR modal with URL button & version badge, texts=%v", tt.Texts())
	}
	if err := tt.Click(tr.QROpenURLBtn); err != nil {
		t.Fatalf("click QR Open Link failed: %v", err)
	}
	if openedURL != "https://example.com/aicsiy" {
		t.Fatalf("expected openExternalURL called with QR URL, got %q", openedURL)
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	// 4. QR not found gracefully toasts without opening modal
	qrDecodeInfoFunc = func(_ image.Image) (platform.QRResult, error) {
		return platform.QRResult{}, platform.ErrQRNotFound
	}
	uiApp.startQRScan(nil)
	waitModal(false)
	tt.Frame()
	if !tt.HasText(tr.QRNotFound) {
		t.Fatalf("expected graceful QRNotFound toast, texts=%v", tt.Texts())
	}
}

type errPrintHost struct {
	fakeHost
	mu       sync.Mutex
	printErr error
}

func (h *errPrintHost) CopyFilesToClipboard([]string) error { return nil }
func (h *errPrintHost) SetWallpaper(string) error           { return nil }
func (h *errPrintHost) ShowOpenWith(string) error           { return nil }
func (h *errPrintHost) OpenDefaultApps() error              { return nil }
func (h *errPrintHost) PrintFile(string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.printErr
}
func (h *errPrintHost) SupportsOpenWith() bool    { return true }
func (h *errPrintHost) SupportsPrint() bool       { return true }
func (h *errPrintHost) SupportsWallpaper() bool   { return true }
func (h *errPrintHost) SupportsDefaultApps() bool { return false }

// TestWave2BRecentFilesAndPrintErrorToast verifies async Recent recording on open,
// Command Palette recent list + clear, empty-canvas recent submenu, and non-silent print error toasts.
func TestWave2BRecentFilesAndPrintErrorToast(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "recent_one.png")
	p2 := filepath.Join(dir, "recent_two.png")
	writeTestPNG(t, p1, 64, 64, color.RGBA{R: 100, G: 120, B: 140, A: 255})
	writeTestPNG(t, p2, 64, 64, color.RGBA{R: 140, G: 120, B: 100, A: 255})

	host := &errPrintHost{printErr: errors.New("printer offline")}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	uiApp.recentStorePath = filepath.Join(t.TempDir(), "recent.json")
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})

	if err := st.OpenPath(p1); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	st.JumpTo(1)
	waitReady(t, st)

	// Wait for async RecordRecent to persist both entries
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if items := platform.LoadRecentAt(uiApp.recentStorePath); len(items) >= 2 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	gotRecent := platform.LoadRecentAt(uiApp.recentStorePath)
	if len(gotRecent) < 2 {
		t.Fatalf("expected >=2 recorded recent items, got %d", len(gotRecent))
	}

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	tt.Frame()
	tr := uiApp.tr()

	// Command Palette (Ctrl+K, empty search) displays recent items & Clear Recent
	tt.Key(myui.Cmd, myui.KeyK)
	tt.Frame()
	if !tt.HasText("recent_two.png") || !tt.HasText(tr.RecentClearBtn) {
		t.Fatalf("expected Command Palette empty query to list recent files & clear button; texts=%v", tt.Texts())
	}
	if err := tt.Click(tr.RecentClearBtn); err != nil {
		t.Fatalf("click Clear Recent in palette failed: %v", err)
	}
	tt.Frame()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(platform.LoadRecentAt(uiApp.recentStorePath)) == 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if rem := platform.LoadRecentAt(uiApp.recentStorePath); len(rem) != 0 {
		t.Fatalf("expected Clear Recent to empty recent.json, got %d items", len(rem))
	}

	// Empty canvas right-click menu exposes Open Recent submenu
	st.CloseImage()
	tt.Frame()
	tt.RightClickAt(500, 400)
	tt.Frame()
	if !tt.HasText(tr.MenuOpenRecent) {
		t.Fatalf("expected empty-canvas context menu to include %q; texts=%v", tr.MenuOpenRecent, tt.Texts())
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()

	// Print error reporting: never silently swallowed
	if err := st.OpenPath(p1); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	uiApp.printCurrentImage(nil)
	deadline = time.Now().Add(2 * time.Second)
	foundPrintErr := false
	for time.Now().Before(deadline) {
		tt.Frame()
		for _, txt := range tt.Texts() {
			if strings.Contains(txt, "printer offline") {
				foundPrintErr = true
				break
			}
		}
		if foundPrintErr {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !foundPrintErr {
		t.Fatalf("expected print error toast containing 'printer offline'; texts=%v", tt.Texts())
	}
}

type folderPickerHost struct {
	fakeHost
	nextFolder string
}

func (h *folderPickerHost) OpenFolderDialog(cb func(dir string)) {
	if cb != nil && h.nextFolder != "" {
		cb(h.nextFolder)
	}
}

// TestWave2BSettingsAdditionsPersistence verifies all new Settings Center controls
// (Map Provider, Quick Triage folders 1..9 add/clear, Slideshow Shuffle & Pure Canvas, Archive Encoding)
// update State and persist cleanly to settings.json across reload.
func TestWave2BSettingsAdditionsPersistence(t *testing.T) {
	cfgDir := t.TempDir()
	cfgPath := filepath.Join(cfgDir, "settings.json")
	triageDir1 := filepath.Join(cfgDir, "Favorites")
	triageDir2 := filepath.Join(cfgDir, "Rejects")
	_ = os.MkdirAll(triageDir1, 0o755)
	_ = os.MkdirAll(triageDir2, 0o755)

	host := &folderPickerHost{nextFolder: triageDir1}
	st := app.NewState(host)
	st.SettingsPath = cfgPath
	st.Lang = i18n.LangEN
	st.SettingsOpen = true
	st.SettingsCat = app.SettingsViewing
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})

	tt := myui.NewTester(uiApp.View, 1280, 1500)
	tt.SetDark(true)
	tt.Frame()
	tr := uiApp.tr()

	// 1. Viewing pane: Slideshow Shuffle, Slideshow Pure Canvas, Map Provider = AMap
	if err := tt.Click(tr.SetSlideshowShuffleTitle); err != nil {
		t.Fatalf("click Slideshow Shuffle failed: %v", err)
	}
	if err := tt.Click(tr.SetSlideshowPureCanvasTitle); err != nil {
		t.Fatalf("click Slideshow Pure Canvas failed: %v", err)
	}
	if err := tt.Click(tr.MapProviderAMap); err != nil {
		t.Fatalf("click Map Provider AMap failed: %v", err)
	}
	tt.Frame()
	if !st.Settings.SlideshowShuffle || !st.Settings.SlideshowPureCanvas || st.Settings.MapProvider != "amap" {
		t.Fatalf("unexpected Viewing settings: shuffle=%v pure=%v map=%q",
			st.Settings.SlideshowShuffle, st.Settings.SlideshowPureCanvas, st.Settings.MapProvider)
	}

	// 2. General pane: Archive Encoding = shift-jis, Quick Triage add 2 folders & clear 1st
	st.SettingsCat = app.SettingsGeneral
	tt.Frame()
	if err := tt.Click(tr.ArchiveEncShiftJIS); err != nil {
		t.Fatalf("click Archive Encoding Shift-JIS failed: %v", err)
	}
	if err := tt.Click(tr.TriageAssignFolder); err != nil {
		t.Fatalf("click Triage Assign Folder #1 failed: %v", err)
	}
	host.nextFolder = triageDir2
	tt.Frame()
	if err := tt.Click(tr.TriageAssignFolder); err != nil {
		t.Fatalf("click Triage Assign Folder #2 failed: %v", err)
	}
	tt.Frame()
	if len(st.Settings.TriageFolders) != 2 {
		t.Fatalf("expected 2 triage folders configured, got %v", st.Settings.TriageFolders)
	}
	// Clear slot 1 -> only triageDir2 remains
	if err := tt.Click(tr.TriageClearSlot + " 1"); err != nil {
		t.Fatalf("click Triage Clear Slot 1 failed: %v", err)
	}
	tt.Frame()
	if len(st.Settings.TriageFolders) != 1 || st.Settings.TriageFolders[0] != triageDir2 {
		t.Fatalf("expected triage folder [%q] after clearing slot 1, got %v", triageDir2, st.Settings.TriageFolders)
	}

	// 3. Flush async settings save & reload from disk to prove full persistence
	app.FlushPendingSettings()
	loaded := app.LoadSettings(cfgPath)
	if !loaded.SlideshowShuffle || !loaded.SlideshowPureCanvas {
		t.Fatalf("Slideshow extras did not persist: shuffle=%v pure=%v", loaded.SlideshowShuffle, loaded.SlideshowPureCanvas)
	}
	if loaded.MapProvider != "amap" {
		t.Fatalf("MapProvider did not persist: got %q", loaded.MapProvider)
	}
	if loaded.ArchiveEncoding != "shift-jis" {
		t.Fatalf("ArchiveEncoding did not persist: got %q", loaded.ArchiveEncoding)
	}
	if len(loaded.TriageFolders) != 1 || loaded.TriageFolders[0] != triageDir2 {
		t.Fatalf("TriageFolders did not persist: got %v", loaded.TriageFolders)
	}
}
