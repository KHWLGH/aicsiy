package ui

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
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
	eyeBtnRect, okEye := tt.Find(uiApp.tr().PixelToolEyedropper)
	rulerBtnRect, okRuler := tt.Find(uiApp.tr().PixelToolRuler)
	if !okEye || !okRuler {
		t.Fatalf("expected Eyedropper & Ruler toolbar buttons visible: eye=%v ruler=%v texts=%v", okEye, okRuler, tt.Texts())
	}
	if eyeBtnRect.Y <= 400 || rulerBtnRect.Y <= 400 || eyeBtnRect.Y+eyeBtnRect.H >= 800-bottomBarHeight || rulerBtnRect.Y+rulerBtnRect.H >= 800-bottomBarHeight {
		t.Fatalf("expected Eyedropper/Ruler toolbar anchored bottom-center above bottom dock: eye=%+v ruler=%+v", eyeBtnRect, rulerBtnRect)
	}

	_, asset, _ := st.CurrentAsset()
	iw, ih := uiApp.displayedBaseSize(float32(asset.Width), float32(asset.Height))
	disp := st.Viewport.DisplayRect(st.StageW, st.StageH, iw, ih, st.ActiveInsets())

	// 3. Hover left half (pure red-ish) -> verify full-res pixel & 11x11 patch center
	leftX := disp.X + disp.W*0.25
	midY := disp.Y + disp.H*0.50
	tt.Move(leftX, midY)
	tt.Frame()
	if !uiApp.pixelInsp.hoverValid || !uiApp.pixelInsp.patchValid {
		t.Fatal("expected Pixel Inspector hover & 11x11 patch valid over left half")
	}
	if uiApp.pixelInsp.r8 != 210 || uiApp.pixelInsp.g8 != 45 || uiApp.pixelInsp.b8 != 60 || uiApp.pixelInsp.a8 != 255 {
		t.Fatalf("expected full-res pixel (210,45,60,255), got (%d,%d,%d,%d)",
			uiApp.pixelInsp.r8, uiApp.pixelInsp.g8, uiApp.pixelInsp.b8, uiApp.pixelInsp.a8)
	}
	if center := uiApp.pixelInsp.patch[60]; center.R != 210 || center.G != 45 || center.B != 60 {
		t.Fatalf("expected 11x11 patch center (210,45,60), got %+v", center)
	}

	// 4. Clickable HEX | RGB | HSL switcher in top-center pill changes format silently (zero toasts)
	if uiApp.pixelInsp.copyFormat != PixelCopyHEX {
		t.Fatalf("expected initial copy format HEX, got %v", uiApp.pixelInsp.copyFormat)
	}
	if err := tt.Click("RGB"); err != nil {
		t.Fatalf("click RGB pill button: %v", err)
	}
	tt.Frame()
	if uiApp.pixelInsp.copyFormat != PixelCopyRGB {
		t.Fatalf("expected RGB after clicking RGB pill button, got %v", uiApp.pixelInsp.copyFormat)
	}
	if err := tt.Click("HSL"); err != nil {
		t.Fatalf("click HSL pill button: %v", err)
	}
	tt.Frame()
	if uiApp.pixelInsp.copyFormat != PixelCopyHSL {
		t.Fatalf("expected HSL after clicking HSL pill button, got %v", uiApp.pixelInsp.copyFormat)
	}
	if err := tt.Click("HEX"); err != nil {
		t.Fatalf("click HEX pill button: %v", err)
	}
	tt.Frame()
	if uiApp.pixelInsp.copyFormat != PixelCopyHEX {
		t.Fatalf("expected HEX after clicking HEX pill button, got %v", uiApp.pixelInsp.copyFormat)
	}
	if tt.HasText(fmt.Sprintf(uiApp.tr().ToastCopiedFmt, "#D22D3C")) {
		t.Fatal("format switches must not emit toasts")
	}

	// 4b. Arrow-key 1px / 10px nudge + Enter copies color value
	x0, y0 := uiApp.pixelInsp.imgX, uiApp.pixelInsp.imgY
	tt.Key(0, myui.KeyRight)
	tt.Frame()
	if uiApp.pixelInsp.imgX != x0+1 || uiApp.pixelInsp.imgY != y0 {
		t.Fatalf("expected 1px right nudge (%d,%d) -> (%d,%d), got (%d,%d)", x0, y0, x0+1, y0, uiApp.pixelInsp.imgX, uiApp.pixelInsp.imgY)
	}
	tt.Key(myui.Shift, myui.KeyDown)
	tt.Frame()
	if uiApp.pixelInsp.imgX != x0+1 || uiApp.pixelInsp.imgY != y0+10 {
		t.Fatalf("expected 10px down nudge -> (%d,%d), got (%d,%d)", x0+1, y0+10, uiApp.pixelInsp.imgX, uiApp.pixelInsp.imgY)
	}
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if !tt.HasText(fmt.Sprintf(uiApp.tr().ToastCopiedFmt, "#D22D3C")) {
		t.Fatalf("expected Enter in Eyedropper to copy #D22D3C toast; texts=%v", tt.Texts())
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

	// 5. Switch to dedicated Ruler tool via top-center pill, test drag, snap helper, endpoint drag, badge copy, and clear
	if err := tt.Click(uiApp.tr().PixelToolRuler); err != nil {
		t.Fatalf("click Ruler tool button: %v", err)
	}
	tt.Frame()
	if uiApp.pixelInsp.tool != PixelToolRuler {
		t.Fatalf("expected PixelToolRuler active, got %v", uiApp.pixelInsp.tool)
	}
	if sx, sy := snapRulerPoint(100, 100, 200, 108, 400, 300); sx != 200 || sy != 100 {
		t.Fatalf("snapRulerPoint horizontal expected (200,100), got (%d,%d)", sx, sy)
	}
	if sx, sy := snapRulerPoint(100, 100, 106, 220, 400, 300); sx != 100 || sy != 220 {
		t.Fatalf("snapRulerPoint vertical expected (100,220), got (%d,%d)", sx, sy)
	}
	if sx, sy := snapRulerPoint(100, 100, 198, 204, 400, 300); sx != 201 || sy != 201 {
		t.Fatalf("snapRulerPoint +45deg expected (201,201), got (%d,%d)", sx, sy)
	}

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

	// Drag end handle downward
	topClip := topBarHeight
	_, _, ex0, ey0 := uiApp.rulerEndpointsOverlay(disp, topClip)
	prevEndY := uiApp.pixelInsp.endImgY
	tt.Press(ex0, ey0+topClip)
	tt.Move(ex0, ey0+topClip+30)
	tt.Release(ex0, ey0+topClip+30)
	tt.Frame()
	if uiApp.pixelInsp.endImgY <= prevEndY {
		t.Fatalf("expected dragging end handle to move endImgY down: %d -> %d", prevEndY, uiApp.pixelInsp.endImgY)
	}

	// Click measurement pill copies formatted measurement
	pr := uiApp.pixelInsp.rulerPillRect
	if pr.W <= 0 || pr.H <= 0 {
		t.Fatalf("expected rulerPillRect populated, got %+v", pr)
	}
	wantRulerCopy := formatPixelRulerCopy(uiApp.pixelInsp.startImgX, uiApp.pixelInsp.startImgY, uiApp.pixelInsp.endImgX, uiApp.pixelInsp.endImgY)
	tt.ClickAt(pr.X+pr.W*0.5, pr.Y+topClip+pr.H*0.5)
	tt.Frame()
	if !tt.HasText(fmt.Sprintf(uiApp.tr().ToastCopiedFmt, wantRulerCopy)) {
		t.Fatalf("expected clicking ruler pill to copy %q; texts=%v", wantRulerCopy, tt.Texts())
	}

	// Clear button removes measurement
	if err := tt.Click(uiApp.tr().RulerClearBtn); err != nil {
		t.Fatalf("click ruler Clear button: %v", err)
	}
	tt.Frame()
	if uiApp.pixelInsp.rulerActive {
		t.Fatal("expected Clear button to clear rulerActive")
	}

	// Draw again and clear via Backspace
	tt.Press(leftX, midY)
	tt.Move(rightX, midY+20)
	tt.Release(rightX, midY+20)
	tt.Frame()
	if !uiApp.pixelInsp.rulerActive {
		t.Fatal("expected second drag to reactivate ruler")
	}
	tt.Key(0, myui.KeyBackspace)
	tt.Frame()
	if uiApp.pixelInsp.rulerActive {
		t.Fatal("expected Backspace to clear rulerActive")
	}

	// Right-click exits Pixel Inspector cleanly without opening context menu
	tt.RightClickAt(leftX, midY)
	tt.Frame()
	if uiApp.pixelInsp.active || uiApp.ctxMenuOpen {
		t.Fatalf("expected right-click to exit Pixel Inspector without opening ctx menu: active=%v ctxOpen=%v", uiApp.pixelInsp.active, uiApp.ctxMenuOpen)
	}

	// Re-open with Shift+I for step 7 Escape verification
	tt.Key(myui.Shift, myui.KeyI)
	tt.Frame()
	if !uiApp.pixelInsp.active {
		t.Fatal("expected Shift+I to reactivate Pixel Inspector")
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

func TestPixelInspectorPerformanceFastPathsAndLoupeBitmap(t *testing.T) {
	// 1. Direct fast paths in readImagePixelFast
	ycbcr := image.NewYCbCr(image.Rect(0, 0, 4, 4), image.YCbCrSubsampleRatio444)
	yy, cb, cr := color.RGBToYCbCr(200, 100, 50)
	ycbcr.Y[0], ycbcr.Cb[0], ycbcr.Cr[0] = yy, cb, cr
	wantR, wantG, wantB := color.YCbCrToRGB(yy, cb, cr)
	if got, hdr, _ := readImagePixelFast(ycbcr, 0, 0); hdr || got.R != wantR || got.G != wantG || got.B != wantB || got.A != 255 {
		t.Fatalf("YCbCr fast path mismatch: got=%+v want=(%d,%d,%d,255)", got, wantR, wantG, wantB)
	}

	nrgba64 := image.NewNRGBA64(image.Rect(0, 0, 4, 4))
	nrgba64.SetNRGBA64(1, 2, color.NRGBA64{R: 0xAB12, G: 0x34CD, B: 0xEF56, A: 0xC078})
	if got, _, _ := readImagePixelFast(nrgba64, 1, 2); got != (color.NRGBA{R: 0xAB, G: 0x34, B: 0xEF, A: 0xC0}) {
		t.Fatalf("NRGBA64 fast path mismatch: got=%+v", got)
	}

	rgba64 := image.NewRGBA64(image.Rect(0, 0, 4, 4))
	rgba64.SetRGBA64(0, 0, color.RGBA64{R: 0x8000, G: 0x4000, B: 0x2000, A: 0xFFFF})
	if got, _, _ := readImagePixelFast(rgba64, 0, 0); got != (color.NRGBA{R: 0x80, G: 0x40, B: 0x20, A: 0xFF}) {
		t.Fatalf("RGBA64 opaque fast path mismatch: got=%+v", got)
	}
	rgba64.SetRGBA64(2, 1, color.RGBA64{R: 0x4000, G: 0x2000, B: 0x0000, A: 0x8000})
	if got, _, _ := readImagePixelFast(rgba64, 2, 1); got.R < 0x7E || got.R > 0x81 || got.G < 0x3E || got.G > 0x41 || got.B != 0 || got.A != 0x80 {
		t.Fatalf("RGBA64 translucent fast path mismatch: got=%+v", got)
	}

	gray16 := image.NewGray16(image.Rect(0, 0, 4, 4))
	gray16.SetGray16(3, 3, color.Gray16{Y: 0xD244})
	if got, _, _ := readImagePixelFast(gray16, 3, 3); got != (color.NRGBA{R: 0xD2, G: 0xD2, B: 0xD2, A: 0xFF}) {
		t.Fatalf("Gray16 fast path mismatch: got=%+v", got)
	}

	pal := image.NewPaletted(image.Rect(0, 0, 4, 4), color.Palette{
		color.NRGBA{R: 12, G: 34, B: 56, A: 255},
		color.NRGBA{R: 220, G: 110, B: 40, A: 180},
	})
	pal.SetColorIndex(1, 0, 1)
	if got, _, _ := readImagePixelFast(pal, 1, 0); got != (color.NRGBA{R: 220, G: 110, B: 40, A: 180}) {
		t.Fatalf("Paletted fast path mismatch: got=%+v", got)
	}

	// 2. Reusable 176x176 circular-masked loupe bitmap + same-pixel cache + Escape disposal
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "loupe_perf.png")
	writeTestPNG(t, imgPath, 100, 60, color.RGBA{R: 40, G: 160, B: 220, A: 255})

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		uiApp.disposeLoupeBitmap()
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	if err := st.OpenPath(imgPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()
	tt.Key(myui.Shift, myui.KeyI)
	tt.Frame()
	if !uiApp.pixelInsp.active {
		t.Fatal("expected Pixel Inspector active")
	}

	_, asset, _ := st.CurrentAsset()
	iw, ih := uiApp.displayedBaseSize(float32(asset.Width), float32(asset.Height))
	disp := st.Viewport.DisplayRect(st.StageW, st.StageH, iw, ih, st.ActiveInsets())
	mx := disp.X + disp.W*0.50
	my := disp.Y + disp.H*0.50
	tt.Move(mx, my)
	tt.Frame()

	pi := &uiApp.pixelInsp
	if pi.loupeBmp == nil || pi.loupeRGBA == nil {
		t.Fatal("expected reusable loupeBmp & loupeRGBA created on Eyedropper hover")
	}
	b := pi.loupeRGBA.Bounds()
	if b.Dx() != loupeTexSize || b.Dy() != loupeTexSize {
		t.Fatalf("expected loupe texture %dx%d, got %dx%d", loupeTexSize, loupeTexSize, b.Dx(), b.Dy())
	}
	center := pi.loupeRGBA.RGBAAt(loupeTexSize/2, loupeTexSize/2)
	corner := pi.loupeRGBA.RGBAAt(0, 0)
	if center.A != 255 || corner.A != 0 {
		t.Fatalf("expected opaque center (A=255) and transparent corner (A=0), got center=%+v corner=%+v", center, corner)
	}
	if pi.loupeDirty {
		t.Fatal("expected loupeDirty=false after rebuild")
	}

	// 3. Moving sub-pixel within the same image pixel updates cursorX/Y without dirtying loupe texture
	prevImgX, prevImgY := pi.imgX, pi.imgY
	prevCursorX := pi.cursorX
	if !uiApp.sampleFullResPixel(asset, disp, mx+0.5, my+0.5) {
		t.Fatal("expected same-pixel sampleFullResPixel to succeed")
	}
	if pi.imgX != prevImgX || pi.imgY != prevImgY {
		t.Fatalf("expected sub-pixel move to stay on (%d,%d), got (%d,%d)", prevImgX, prevImgY, pi.imgX, pi.imgY)
	}
	if pi.cursorX == prevCursorX {
		t.Fatal("expected sub-pixel move to update cursorX")
	}
	if pi.loupeDirty {
		t.Fatal("expected same-pixel move NOT to mark loupeDirty=true")
	}

	// 4. Cross-pixel sample marks loupeDirty=true, cleared after tt.Frame(), and tt.Move auto-schedules a frame
	if !uiApp.sampleFullResPixel(asset, disp, disp.X+disp.W*0.25, my) {
		t.Fatal("expected cross-pixel sampleFullResPixel to succeed")
	}
	if !pi.loupeDirty {
		t.Fatal("expected cross-pixel sample to mark loupeDirty=true")
	}
	tt.Frame()
	if pi.loupeDirty {
		t.Fatal("expected loupeDirty cleared after frame rebuild")
	}
	prevImgX = pi.imgX
	tt.Move(disp.X+disp.W*0.75, my) // t.send pumps a frame only when InputPointerMove returns true
	if pi.imgX == prevImgX || pi.loupeDirty {
		t.Fatalf("expected tt.Move to auto-schedule frame and update loupe immediately: imgX=%d->%d dirty=%v", prevImgX, pi.imgX, pi.loupeDirty)
	}

	// 5. Escape disposes loupeBmp cleanly
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if pi.active || pi.loupeBmp != nil || pi.loupeRGBA != nil {
		t.Fatalf("expected Escape to deactivate and dispose loupe bitmap: active=%v bmp=%v rgba=%v", pi.active, pi.loupeBmp != nil, pi.loupeRGBA != nil)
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

	host := &fakeHost{}
	st := app.NewState(host)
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

	// 2. Click EXIF header "Strip EXIF" button -> opens modal with both Save As... and Save to This Image
	if err := tt.Click(tr.MenuStripMetadata); err != nil {
		t.Fatalf("click Strip Metadata button failed: %v", err)
	}
	tt.Frame()
	if !uiApp.confirmStripMetaOpen {
		t.Fatal("expected Strip Privacy Metadata confirmation modal to open")
	}
	if !tt.HasText(tr.SaveAsNewBtn) || !tt.HasText(tr.SaveToCurrentBtn) {
		t.Fatalf("expected both Save As and Save to This Image buttons in Strip Metadata modal, texts=%v", tt.Texts())
	}

	// 2a. Canceling SaveFileDialog keeps modal open and clears saving flag.
	host.cancelSaveDialog = true
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if !uiApp.confirmStripMetaOpen || uiApp.confirmStripMetaSaving {
		t.Fatalf("expected canceled SaveFileDialog to leave modal open and saving=false (open=%v saving=%v)",
			uiApp.confirmStripMetaOpen, uiApp.confirmStripMetaSaving)
	}
	host.cancelSaveDialog = false

	// 2b. Confirming with Enter triggers Save As... (leaves original untouched, creates *_clean.jpg copy!).
	cleanPath := filepath.Join(dir, "gps_photo_clean.jpg")
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if uiApp.confirmStripMetaOpen {
		t.Fatal("expected Enter to save privacy-stripped copy and close Strip Privacy Metadata modal")
	}
	origMetaAfterCopy := cache.ReadEXIF(jpgPath)
	if !origMetaAfterCopy.HasEXIF || !origMetaAfterCopy.HasGPS {
		t.Fatalf("expected original file untouched after Save As strip, got %+v", origMetaAfterCopy)
	}
	origAfterCopyRaw, err := os.ReadFile(jpgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(origAfterCopyRaw, jpgBytes) {
		t.Fatal("expected original file bytes 100% identical after Save As privacy strip")
	}
	copyMeta := cache.ReadEXIF(cleanPath)
	if copyMeta.HasEXIF || copyMeta.HasGPS || copyMeta.Camera != "" {
		t.Fatalf("expected EXIF & GPS stripped cleanly in copy, got %+v", copyMeta)
	}
	copySrcMeta := editor.ExtractMetadataFile(cleanPath)
	if len(copySrcMeta.ICC) < 128 {
		t.Fatalf("expected ICC profile preserved in privacy-stripped copy, got len=%d", len(copySrcMeta.ICC))
	}
	copyRaw, err := os.ReadFile(cleanPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasSuffix(copyRaw, origScanRest) {
		t.Fatal("expected JPEG scan stream preserved bit-exact in privacy-stripped copy")
	}

	// 2c. Re-open Strip Metadata modal and click Save to This Image -> strips original in place.
	if err := tt.Click(tr.MenuStripMetadata); err != nil {
		t.Fatalf("re-open Strip Metadata modal failed: %v", err)
	}
	tt.Frame()
	if !uiApp.confirmStripMetaOpen {
		t.Fatal("expected Strip Privacy Metadata modal to re-open")
	}
	if err := tt.Click(tr.SaveToCurrentBtn); err != nil {
		t.Fatalf("click Save to This Image failed: %v", err)
	}
	tt.Frame()
	if uiApp.confirmStripMetaOpen {
		t.Fatal("expected Save to This Image to close Strip Privacy Metadata modal")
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

// TestWave2BSettingsAdditionsPersistence verifies remaining Settings Center controls
// (Map Provider, Slideshow Shuffle & Pure Canvas, Archive Encoding)
// update State and persist cleanly to settings.json across reload.
func TestWave2BSettingsAdditionsPersistence(t *testing.T) {
	cfgDir := t.TempDir()
	cfgPath := filepath.Join(cfgDir, "settings.json")

	host := &folderPickerHost{}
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

	// 2. General pane: Archive Encoding = shift-jis
	st.SettingsCat = app.SettingsGeneral
	tt.Frame()
	if err := tt.Click(tr.ArchiveEncShiftJIS); err != nil {
		t.Fatalf("click Archive Encoding Shift-JIS failed: %v", err)
	}
	tt.Frame()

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
}

func TestNonSavableFileRecognitionAcrossMetadataAndSave(t *testing.T) {
	dir := t.TempDir()

	// 1. SVG (viewable, non-encodable, non-EXIF-editable)
	svgPath := filepath.Join(dir, "vector.svg")
	svgBytes := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" fill="#336699"/></svg>`)
	if err := os.WriteFile(svgPath, svgBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	host, st, uiApp := newWave2BApp(t, svgPath)
	st.SidebarOpen = true
	tt := myui.NewTester(uiApp.View, 1280, 900)
	for range 3 {
		tt.Frame()
	}
	tr := uiApp.tr()

	if uiApp.canEditEXIFPath(svgPath) {
		t.Fatal("expected SVG canEditEXIFPath = false")
	}
	if tt.HasText(tr.ExifEditTitle) {
		t.Fatal("expected Inspector to hide Edit EXIF button on SVG")
	}
	if uiApp.openEXIFEditModal(svgPath) || uiApp.exifEditModalOpen() {
		t.Fatal("expected openEXIFEditModal to refuse SVG cleanly")
	}
	wantSVGExifErr := fmt.Sprintf(tr.ExifEditUnsupportedFmt, "SVG")
	tt.Frame()
	if !tt.HasText(wantSVGExifErr) {
		t.Fatalf("expected SVG EXIF refusal toast %q, texts=%v", wantSVGExifErr, tt.Texts())
	}

	if ok, reason := uiApp.canOverwriteStripMetadata(svgPath); ok || reason == "" {
		t.Fatalf("expected SVG canOverwriteStripMetadata = (false, reason), got (%v, %q)", ok, reason)
	}
	if got := filepath.Base(uiApp.suggestStripCopyPath(svgPath)); got != "vector_clean.png" {
		t.Fatalf("suggestStripCopyPath(svg) = %q, want vector_clean.png", got)
	}
	uiApp.requestStripMetadata(svgPath)
	tt.Frame()
	if !uiApp.confirmStripMetaOpen {
		t.Fatal("expected Strip Metadata modal to open in copy-only mode for SVG")
	}
	if tt.HasText(tr.SaveToCurrentBtn) {
		t.Fatal("expected Strip Metadata modal to hide Save to This Image for SVG")
	}
	wantCopyDesc := fmt.Sprintf(tr.StripMetaModalCopyOnlyDescFmt, "vector.svg")
	if !tt.HasText(wantCopyDesc) {
		t.Fatalf("expected copy-only desc %q, texts=%v", wantCopyDesc, tt.Texts())
	}

	// Forcing Save As to an unsupported .svg destination must fail with localized ToastUnsupportedExportFmt.
	host.saveDst = filepath.Join(dir, "bad_out.svg")
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if !uiApp.confirmStripMetaOpen {
		t.Fatal("expected Strip Metadata modal to stay open on unsupported export extension")
	}
	wantUnsup := fmt.Sprintf(tr.ToastUnsupportedExportFmt, "SVG")
	if !tt.HasText(wantUnsup) {
		t.Fatalf("expected unsupported export error %q, texts=%v", wantUnsup, tt.Texts())
	}

	// Default Save As (.png) succeeds cleanly without error.
	host.saveDst = ""
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if uiApp.confirmStripMetaOpen {
		t.Fatal("expected Strip Metadata modal to close after saving SVG copy as PNG")
	}
	svgCleanPath := filepath.Join(dir, "vector_clean.png")
	cleanData, err := os.ReadFile(svgCleanPath)
	if err != nil || len(cleanData) == 0 {
		t.Fatalf("expected clean PNG copy at %q, err=%v", svgCleanPath, err)
	}

	// 2. Read-only JPEG on disk (0o444)
	roPath := filepath.Join(dir, "readonly.jpg")
	roBytes, _ := buildTestJPEGWithEXIFGPSAndICC(t, 64, 48, 35.6895, 139.6917, 10.0)
	if err := os.WriteFile(roPath, roBytes, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(roPath, 0o644) })
	if err := st.OpenPath(roPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	if isFileReadOnlyOnDisk(roPath) {
		if ok, reason := uiApp.canOverwriteCurrent(); ok || reason != tr.SaveNoOverwriteReadOnly {
			t.Fatalf("canOverwriteCurrent(read-only) = (%v, %q), want (false, %q)", ok, reason, tr.SaveNoOverwriteReadOnly)
		}
		if ok, reason := uiApp.canOverwriteStripMetadata(roPath); ok || reason != tr.SaveNoOverwriteReadOnly {
			t.Fatalf("canOverwriteStripMetadata(read-only) = (%v, %q), want (false, %q)", ok, reason, tr.SaveNoOverwriteReadOnly)
		}
		if ok, reason := uiApp.canOverwriteEXIFEdit(roPath); ok || reason != tr.SaveNoOverwriteReadOnly {
			t.Fatalf("canOverwriteEXIFEdit(read-only) = (%v, %q), want (false, %q)", ok, reason, tr.SaveNoOverwriteReadOnly)
		}

		// Strip Metadata modal hides Save to This Image and Save As succeeds cleanly.
		uiApp.requestStripMetadata(roPath)
		tt.Frame()
		if tt.HasText(tr.SaveToCurrentBtn) || !tt.HasText(tr.SaveNoOverwriteReadOnly) {
			t.Fatalf("expected read-only Strip modal to hide overwrite & show reason, texts=%v", tt.Texts())
		}
		tt.Key(0, myui.KeyEnter)
		tt.Frame()
		if uiApp.confirmStripMetaOpen {
			t.Fatal("expected Save As strip to succeed on read-only JPEG")
		}
		if _, err := os.Stat(filepath.Join(dir, "readonly_clean.jpg")); err != nil {
			t.Fatalf("expected readonly_clean.jpg created: %v", err)
		}

		// EXIF Edit modal hides Save to This Image and Save As succeeds cleanly.
		if !uiApp.openEXIFEditModal(roPath) {
			t.Fatal("expected openEXIFEditModal to allow Save As on read-only JPEG")
		}
		tt.Frame()
		if tt.HasText(tr.SaveToCurrentBtn) || !tt.HasText(tr.SaveNoOverwriteReadOnly) {
			t.Fatalf("expected read-only EXIF modal to hide overwrite & show reason, texts=%v", tt.Texts())
		}
		uiApp.exifEdit.artist = "ReadOnly Copy Author"
		if err := tt.Click(tr.SaveAsNewBtn); err != nil {
			t.Fatalf("click Save As on read-only EXIF modal: %v", err)
		}
		tt.Frame()
		if uiApp.exifEditModalOpen() {
			t.Fatalf("expected Save As EXIF edit to close on read-only JPEG, err=%q", uiApp.exifEdit.errMsg)
		}
		roAfter, _ := os.ReadFile(roPath)
		if !bytes.Equal(roAfter, roBytes) {
			t.Fatal("read-only original file must remain untouched")
		}
	}

	// 3. Misnamed file (PNG bytes saved as .jpg)
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, image.NewNRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	misPath := filepath.Join(dir, "actually_png.jpg")
	if err := os.WriteFile(misPath, pngBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := st.OpenPath(misPath); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	if uiApp.isLosslessStripContainer(misPath, nil) {
		t.Fatal("expected isLosslessStripContainer = false for PNG bytes named .jpg")
	}
	if ok, _ := uiApp.canOverwriteStripMetadata(misPath); ok {
		t.Fatal("expected canOverwriteStripMetadata = false for misnamed PNG-as-JPG")
	}
	if uiApp.openEXIFEditModal(misPath) || uiApp.exifEditModalOpen() {
		t.Fatal("expected openEXIFEditModal to reject misnamed PNG-as-JPG")
	}

	// 4. Non-ready / corrupt file (StateError)
	badPath := filepath.Join(dir, "corrupt.jpg")
	if err := os.WriteFile(badPath, []byte("not-a-valid-image"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := st.OpenPath(badPath); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		status, _, _ := st.CurrentAsset()
		if status == cache.StateError {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if uiApp.canStripMetadataPath(badPath) {
		t.Fatal("expected canStripMetadataPath = false for StateError asset")
	}
	if uiApp.canEditEXIFPath(badPath) {
		t.Fatal("expected canEditEXIFPath = false for StateError asset")
	}
	uiApp.requestStripMetadata(badPath)
	if uiApp.confirmStripMetaOpen {
		t.Fatal("expected requestStripMetadata to refuse StateError asset")
	}
	if uiApp.openEXIFEditModal(badPath) {
		t.Fatal("expected openEXIFEditModal to refuse StateError asset")
	}

	// 5. Lossless aliases (.jpe, .jfif, .apng)
	jpgBytes, _ := buildTestJPEGWithEXIFGPSAndICC(t, 32, 24, 35.6895, 139.6917, 1.0)
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"alias.jpe", jpgBytes},
		{"alias.jfif", jpgBytes},
		{"alias.apng", pngBuf.Bytes()},
	} {
		p := filepath.Join(dir, tc.name)
		if err := os.WriteFile(p, tc.data, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, ok := stripPrivacyMetadataBytes(tc.data, filepath.Ext(p)); !ok {
			t.Fatalf("expected stripPrivacyMetadataBytes(%s) = ok", tc.name)
		}
		if ok, reason := uiApp.canOverwriteStripMetadata(p); !ok {
			t.Fatalf("expected canOverwriteStripMetadata(%s) = true, got false (%q)", tc.name, reason)
		}
	}
}

func TestPixelInspectorBottomPlacementKeepsTopBarOperable(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "01_first.png")
	p2 := filepath.Join(dir, "02_second.png")
	writeTestPNG(t, p1, 640, 480, color.RGBA{R: 60, G: 120, B: 180, A: 255})
	writeTestPNG(t, p2, 640, 480, color.RGBA{R: 180, G: 90, B: 60, A: 255})

	st := app.NewState(&fakeHost{})
	st.Lang = i18n.LangEN
	st.Settings.AutoHideChrome = true
	st.Settings.ShowFilmstrip = true
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	if !st.OpenPaths([]string{p1, p2}) {
		t.Fatal("OpenPaths failed")
	}
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(240 * time.Millisecond)
	tt.Frame()
	tr := uiApp.tr()

	// Activate Pixel Inspector (Shift+I) and advance well past chromeIdleTimeout.
	tt.Key(myui.Shift, myui.KeyI)
	tt.Frame()
	if !uiApp.pixelInsp.active {
		t.Fatal("expected Shift+I to activate Pixel Inspector")
	}
	tt.Advance(4 * time.Second)
	tt.Frame()

	// 1. AutoHideChrome must stay suppressed so top bar remains visible and operable.
	if uiApp.chrome.idleHidden || uiApp.inspectChromeAlpha() < 0.99 {
		t.Fatalf("expected top bar visible while Pixel Inspector is active: hidden=%v alpha=%.3f",
			uiApp.chrome.idleHidden, uiApp.inspectChromeAlpha())
	}

	// 2. Eyedropper/Ruler toolbar sits strictly away from top bar and cleanly above the filmstrip.
	barRect, okBar := tt.Find(tr.PixelToolEyedropper)
	thumbRect, okThumb := tt.Find("Thumb 1")
	if !okBar || !okThumb {
		t.Fatalf("missing expected toolbar or filmstrip thumb: bar=%v thumb=%v texts=%v", okBar, okThumb, tt.Texts())
	}
	if barRect.Y <= topBarHeight+100 {
		t.Fatalf("expected Pixel Inspector toolbar away from top bar (Y > %.1f), got %+v", topBarHeight+100, barRect)
	}
	if barRect.Y+barRect.H > thumbRect.Y+0.5 {
		t.Fatalf("expected Pixel Inspector toolbar above filmstrip thumb: bar=%+v thumb=%+v", barRect, thumbRect)
	}

	// 3. Top-bar controls remain immediately clickable while Pixel Inspector is active.
	if err := tt.Click(tr.ModeGallery); err != nil {
		t.Fatalf("click top-bar Gallery tab while Pixel Inspector active: %v", err)
	}
	tt.Frame()
	if !st.GalleryOpen {
		t.Fatal("expected clicking Gallery tab in top bar to open Gallery while Pixel Inspector was active")
	}
}

func TestPixelInspectorMiddleClickPanSmoothNoFlicker(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "pan_test.png")
	writeTestPNG(t, imgPath, 800, 600, color.RGBA{R: 60, G: 140, B: 200, A: 255})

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

	// Activate Eyedropper (Shift+I).
	tt.Key(myui.Shift, myui.KeyI)
	tt.Frame()
	if !uiApp.pixelInsp.active {
		t.Fatal("expected Shift+I to activate Pixel Inspector")
	}

	// 1. In Fit mode (unpannable), middle-click must not enter panning state.
	_, asset, _ := st.CurrentAsset()
	iw, ih := uiApp.displayedBaseSize(float32(asset.Width), float32(asset.Height))
	fitDisp := st.Viewport.DisplayRect(st.StageW, st.StageH, iw, ih, st.ActiveInsets())
	cx, cy := fitDisp.X+fitDisp.W*0.5, fitDisp.Y+fitDisp.H*0.5
	tt.PressButton(2, cx, cy)
	tt.Frame()
	if uiApp.pixelInsp.panning {
		t.Fatal("expected middle-click in unpannable Fit mode not to start panning")
	}
	tt.ReleaseButton(2, cx, cy)
	tt.Frame()

	// 2. Zoom to 2.5x (2000x1500 > 1280x800, non-1:1, pannable).
	st.Viewport.FitMode = false
	st.Viewport.Scale = 2.5
	tt.Frame()
	tt.Move(cx, cy)
	tt.Frame()
	if !uiApp.pixelInsp.hoverValid {
		t.Fatal("expected Eyedropper hoverValid over zoomed image")
	}

	// Start middle-click drag.
	tt.PressButton(2, cx, cy)
	tt.Move(cx+60, cy+40)
	tt.Frame()
	if !uiApp.pixelInsp.panning {
		t.Fatal("expected middle-click drag to set pixelInsp.panning=true")
	}
	if !uiApp.isContinuousDragActive() {
		t.Fatal("expected isContinuousDragActive=true during pixelInsp middle-click pan")
	}
	if uiApp.stage.snapDst {
		t.Fatal("expected stage.snapDst=false during non-1:1 pixelInsp middle-click pan")
	}
	if !tt.HasText(tr.PixelToolEyedropper) {
		t.Fatal("expected bottom Pixel Inspector toolbar to remain mounted during pan (zero unmount/remount flash)")
	}
	if st.Viewport.OffsetX == 0 || st.Viewport.OffsetY == 0 {
		t.Fatalf("expected viewport offset to move during middle-click drag, got (%.1f, %.1f)",
			st.Viewport.OffsetX, st.Viewport.OffsetY)
	}

	// Release middle-click drag at (cx+60, cy+40) -> loupe cursor immediately reflects release point.
	tt.ReleaseButton(2, cx+60, cy+40)
	tt.Frame()
	if uiApp.pixelInsp.panning {
		t.Fatal("expected pixelInsp.panning=false after release")
	}
	if math.Abs(float64(uiApp.pixelInsp.cursorX-(cx+60))) > 0.5 || math.Abs(float64(uiApp.pixelInsp.cursorY-(cy+40))) > 0.5 {
		t.Fatalf("expected cursor updated to release point (%.1f, %.1f), got (%.1f, %.1f)",
			cx+60, cy+40, uiApp.pixelInsp.cursorX, uiApp.pixelInsp.cursorY)
	}
}
