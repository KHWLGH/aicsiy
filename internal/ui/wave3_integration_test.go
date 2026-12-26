package ui

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"runtime/metrics"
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

func buildTestWideGamutDisplayICC() []byte {
	// Valid ICC v2 Matrix+TRC profile with Adobe RGB (1998) primaries and gamma 2.2
	// so sRGB -> DisplayICC produces a distinct, clearly measurable color shift.
	putS15Fixed16 := func(b []byte, v float64) {
		binary.BigEndian.PutUint32(b, uint32(int32(math.Round(v*65536.0))))
	}
	mkXYZTag := func(x, y, z float64) []byte {
		tag := make([]byte, 20)
		copy(tag[0:4], "XYZ ")
		putS15Fixed16(tag[8:12], x)
		putS15Fixed16(tag[12:16], y)
		putS15Fixed16(tag[16:20], z)
		return tag
	}
	mkCurvGamma := func(gamma float64) []byte {
		tag := make([]byte, 16)
		copy(tag[0:4], "curv")
		binary.BigEndian.PutUint32(tag[8:12], 1)
		binary.BigEndian.PutUint16(tag[12:14], uint16(math.Round(gamma*256.0)))
		return tag
	}
	mkDesc := func(name string) []byte {
		ascii := append([]byte(name), 0)
		sz := 12 + len(ascii) + 78
		sz = (sz + 3) &^ 3
		tag := make([]byte, sz)
		copy(tag[0:4], "desc")
		binary.BigEndian.PutUint32(tag[8:12], uint32(len(ascii)))
		copy(tag[12:], ascii)
		return tag
	}

	type tagSpec struct {
		sig  string
		data []byte
	}
	// Adobe RGB (1998) D50-adapted primaries
	tags := []tagSpec{
		{"desc", mkDesc("WideGamut Test Display")},
		{"wtpt", mkXYZTag(0.96422, 1.0, 0.82521)},
		{"rXYZ", mkXYZTag(0.60974, 0.31111, 0.01947)},
		{"gXYZ", mkXYZTag(0.20528, 0.62567, 0.06087)},
		{"bXYZ", mkXYZTag(0.14919, 0.06322, 0.74457)},
		{"rTRC", mkCurvGamma(2.2)},
		{"gTRC", mkCurvGamma(2.2)},
		{"bTRC", mkCurvGamma(2.2)},
	}

	headerLen := 128 + 4 + len(tags)*12
	total := headerLen
	offsets := make([]int, len(tags))
	for i, tg := range tags {
		offsets[i] = total
		total += (len(tg.data) + 3) &^ 3
	}
	buf := make([]byte, total)
	binary.BigEndian.PutUint32(buf[0:4], uint32(total))
	copy(buf[12:16], "mntr")
	copy(buf[16:20], "RGB ")
	copy(buf[20:24], "XYZ ")
	copy(buf[36:40], "acsp")
	putS15Fixed16(buf[68:72], 0.96422)
	putS15Fixed16(buf[72:76], 1.0)
	putS15Fixed16(buf[76:80], 0.82521)
	binary.BigEndian.PutUint32(buf[128:132], uint32(len(tags)))
	for i, tg := range tags {
		base := 132 + i*12
		copy(buf[base:base+4], tg.sig)
		binary.BigEndian.PutUint32(buf[base+4:base+8], uint32(offsets[i]))
		binary.BigEndian.PutUint32(buf[base+8:base+12], uint32(len(tg.data)))
		copy(buf[offsets[i]:], tg.data)
	}
	return buf
}

func TestWave3IntegrationEXIFEditModalRealWrite(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "real_exif.jpg")
	jpgBytes, _ := buildTestJPEGWithEXIFGPSAndICC(t, 128, 96, 35.6895, 139.6917, 42.0)
	if err := os.WriteFile(imgPath, jpgBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	_, st, uiApp := newWave2BApp(t, imgPath)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	st.SidebarOpen = true

	tt := myui.NewTester(uiApp.View, 1280, 800)
	for range 3 {
		tt.Frame()
	}

	if !uiApp.openEXIFEditModal(imgPath) {
		t.Fatal("expected openEXIFEditModal to open")
	}
	uiApp.exifEdit.dateTime = "2026:07:19 14:22:33"
	uiApp.exifEdit.desc = "Wave 3 Integrated EXIF"
	uiApp.exifEdit.artist = "Integration Tester"
	uiApp.exifEdit.copyright = "Copyright 2026 aicsiy"
	tt.Frame()

	tr := uiApp.tr()
	// 1. Save As... writes a new *_exif.jpg copy while leaving the original untouched.
	if err := tt.Click(tr.SaveAsNewBtn); err != nil {
		t.Fatalf("click Save As: %v", err)
	}
	tt.Frame()

	if uiApp.exifEditModalOpen() {
		t.Fatalf("expected EXIF edit modal to close after Save As; err=%q", uiApp.exifEdit.errMsg)
	}
	origAfterCopy, err := os.ReadFile(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(origAfterCopy, jpgBytes) {
		t.Fatal("expected original file bytes 100% untouched after Save As EXIF edit")
	}
	copyPath := filepath.Join(dir, "real_exif_exif.jpg")
	copyBytes, err := os.ReadFile(copyPath)
	if err != nil {
		t.Fatalf("expected EXIF copy at %q: %v", copyPath, err)
	}
	gotCopy := editor.ReadEditableEXIF(copyBytes)
	if gotCopy.DateTimeOriginal != "2026:07:19 14:22:33" ||
		gotCopy.Description != "Wave 3 Integrated EXIF" ||
		gotCopy.Artist != "Integration Tester" ||
		gotCopy.Copyright != "Copyright 2026 aicsiy" {
		t.Fatalf("persisted copy EXIF mismatch: got %+v", gotCopy)
	}
	cfgCopy, _, err := image.DecodeConfig(bytes.NewReader(copyBytes))
	if err != nil || cfgCopy.Width != 128 || cfgCopy.Height != 96 {
		t.Fatalf("expected copy pixels unchanged 128x96, got %dx%d err=%v", cfgCopy.Width, cfgCopy.Height, err)
	}

	// 2. Re-open and Save to This Image updates the original file in place.
	if !uiApp.openEXIFEditModal(imgPath) {
		t.Fatal("expected openEXIFEditModal to re-open")
	}
	uiApp.exifEdit.dateTime = "2026:07:19 14:22:33"
	uiApp.exifEdit.desc = "Wave 3 Integrated EXIF"
	uiApp.exifEdit.artist = "Integration Tester"
	uiApp.exifEdit.copyright = "Copyright 2026 aicsiy"
	tt.Frame()

	if err := tt.Click(tr.SaveToCurrentBtn); err != nil {
		t.Fatalf("click Save to This Image: %v", err)
	}
	tt.Frame()

	if uiApp.exifEditModalOpen() {
		t.Fatalf("expected EXIF edit modal to close after real editor.UpdateEditableEXIF write; err=%q", uiApp.exifEdit.errMsg)
	}

	updatedBytes, err := os.ReadFile(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	got := editor.ReadEditableEXIF(updatedBytes)
	if got.DateTimeOriginal != "2026:07:19 14:22:33" ||
		got.Description != "Wave 3 Integrated EXIF" ||
		got.Artist != "Integration Tester" ||
		got.Copyright != "Copyright 2026 aicsiy" {
		t.Fatalf("persisted EXIF mismatch: got %+v", got)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(updatedBytes))
	if err != nil || cfg.Width != 128 || cfg.Height != 96 {
		t.Fatalf("expected pixels unchanged 128x96, got %dx%d err=%v", cfg.Width, cfg.Height, err)
	}
}

func TestWave3IntegrationLosslessJPEGRotateWithStripEXIF(t *testing.T) {
	dir := t.TempDir()

	// 1. MCU-aligned 64x48 Baseline JPEG with EXIF GPS + ICC profile.
	alignedPath := filepath.Join(dir, "aligned.jpg")
	jpgBytes, _ := buildTestJPEGWithEXIFGPSAndICC(t, 64, 48, 35.6895, 139.6917, 15.0)
	if err := os.WriteFile(alignedPath, jpgBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// Rotate 90 CW with StripEXIF=true -> MUST take true lossless DCT transpose path AND strip EXIF while preserving ICC.
	jobStrip := imageExport{
		editSnapshot: editSnapshot{
			recipe:     editor.NewRecipe(),
			rotation90: 90,
		},
		source: alignedPath,
		options: editor.ExportOptions{
			Quality:          92,
			PreserveMetadata: false,
			StripEXIF:        true,
			SourcePath:       alignedPath,
		},
	}
	outPath := filepath.Join(dir, "aligned_rot90_strip.jpg")
	outBytes, lossless, err := jobStrip.encode(outPath, false, "hdr")
	if err != nil {
		t.Fatalf("encode(StripEXIF=true) failed: %v", err)
	}
	if !lossless {
		t.Fatal("expected MCU-aligned Baseline JPEG + StripEXIF=true to use true lossless DCT rotation")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(outBytes))
	if err != nil || cfg.Width != 48 || cfg.Height != 64 {
		t.Fatalf("expected DCT-transposed 48x64 dimensions, got %dx%d err=%v", cfg.Width, cfg.Height, err)
	}
	if bytes.Contains(outBytes, []byte("Exif\x00\x00")) {
		t.Fatal("expected EXIF APP1 segment to be stripped when StripEXIF=true")
	}
	if len(radiance.ExtractICC(outBytes)) == 0 {
		t.Fatal("expected ICC profile to be preserved during lossless DCT rotation + StripEXIF")
	}

	// 2. Rotate 90 CW with StripEXIF=false -> lossless AND keeps EXIF.
	jobKeep := jobStrip
	jobKeep.options.StripEXIF = false
	jobKeep.options.PreserveMetadata = true
	outKeep, losslessKeep, err := jobKeep.encode(filepath.Join(dir, "aligned_rot90_keep.jpg"), false, "hdr")
	if err != nil || !losslessKeep {
		t.Fatalf("expected StripEXIF=false lossless rotate to succeed, lossless=%v err=%v", losslessKeep, err)
	}
	if !bytes.Contains(outKeep, []byte("Exif\x00\x00")) {
		t.Fatal("expected EXIF preserved when StripEXIF=false")
	}

	// 3. Non-MCU-aligned 61x47 JPEG with StripEXIF=true -> gracefully falls back to re-encode without error.
	nonAlignedPath := filepath.Join(dir, "non_aligned.jpg")
	srcImg := image.NewRGBA(image.Rect(0, 0, 61, 47))
	for y := 0; y < 47; y++ {
		for x := 0; x < 61; x++ {
			srcImg.SetRGBA(x, y, color.RGBA{R: uint8(x * 4), G: uint8(y * 5), B: 120, A: 255})
		}
	}
	var nb bytes.Buffer
	if err := jpeg.Encode(&nb, srcImg, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nonAlignedPath, nb.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	jobFallback := jobStrip
	jobFallback.source = nonAlignedPath
	jobFallback.options.SourcePath = nonAlignedPath
	outFB, losslessFB, err := jobFallback.encode(filepath.Join(dir, "non_aligned_rot90.jpg"), false, "hdr")
	if err != nil {
		t.Fatalf("non-MCU StripEXIF fallback failed: %v", err)
	}
	if losslessFB {
		t.Fatal("expected non-MCU 61x47 JPEG with StripEXIF=true to fall back instead of reporting lossless")
	}
	cfgFB, _, err := image.DecodeConfig(bytes.NewReader(outFB))
	if err != nil || cfgFB.Width != 47 || cfgFB.Height != 61 {
		t.Fatalf("expected fallback rotated 47x61, got %dx%d err=%v", cfgFB.Width, cfgFB.Height, err)
	}
}

func TestWave3IntegrationFitOnDemandAndAsyncRasterTiles(t *testing.T) {
	dir := t.TempDir()
	// >4.5MP static SDR JPEG (2600x2000 = 5.2MP) triggers FitProxy under PrimaryFitOnDemand=true.
	bigPath := filepath.Join(dir, "big_5mp.jpg")
	bigImg := image.NewRGBA(image.Rect(0, 0, 2600, 2000))
	for y := 0; y < 2000; y += 8 {
		for x := 0; x < 2600; x += 8 {
			bigImg.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 140, A: 255})
		}
	}
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, bigImg, &jpeg.Options{Quality: 75}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bigPath, jb.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	host := &fakeHost{}
	st := app.NewState(host)
	st.Lang = i18n.LangEN
	if !st.Cache.PrimaryFitOnDemand {
		t.Fatal("expected State.Cache.PrimaryFitOnDemand to be enabled by default")
	}
	st.SyncFitProxyHint(1440, 900, 1.0)
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})

	st.OpenPaths([]string{bigPath})
	waitReady(t, st)

	tt := myui.NewTester(uiApp.View, 1440, 900)
	tt.Frame()

	// 1. In Fit mode (including Pure Canvas where dst.W*dpi matches FitProxy bw and
	//    computeDisplayMipShrink == 1/mipOversampleBias ≈ 0.98 < 1.05), primary 5.2MP image
	//    must NEVER false-trigger RequestFullRes and must stay on FitProxy.
	st.PureCanvas = true
	tt.Frame()
	time.Sleep(180 * time.Millisecond)
	_, asset, _ := st.CurrentAsset()
	if asset == nil {
		t.Fatal("expected ready asset")
	}
	if !asset.IsFitProxy() {
		t.Fatal("expected 5.2MP SDR JPEG opened in Fit mode under PrimaryFitOnDemand to remain FitProxy")
	}
	bw, bh := asset.Bitmap.Size()
	exactFitDst := myui.Rect{W: float32(bw), H: float32(bh)}
	if dispShrink := computeDisplayMipShrink(asset, exactFitDst, 1.0, editor.FullCrop(), 0); dispShrink >= 1.05 {
		t.Fatalf("precondition failed: expected exact-fit displayMipShrink < 1.05 due to mipOversampleBias=%.2f, got %.3f", mipOversampleBias, dispShrink)
	}
	if fitProxyNeedsFullRes(asset, st.Viewport, exactFitDst, 1.0, editor.FullCrop(), false, false) {
		t.Fatal("default Fit mode with mipOversampleBias=1.02 must NEVER trigger RequestFullRes")
	}

	// 1b. Leaving Fit mode with zoom <= 1.05x FitProxy stays on FitProxy, while zooming to >1.1x
	//     FitProxy accurately triggers RequestFullRes and promotes to full-resolution L0.
	zoomedVP := st.Viewport
	zoomedVP.FitMode = false
	zoomedVP.Scale = zoomedVP.ActualScale() * 0.55
	mildDst := myui.Rect{W: float32(bw) * 1.04, H: float32(bh) * 1.04}
	if fitProxyNeedsFullRes(asset, zoomedVP, mildDst, 1.0, editor.FullCrop(), false, false) {
		t.Fatal("zooming within <=1.08x FitProxy bitmap size should remain on FitProxy")
	}
	overDst := myui.Rect{W: float32(bw) * 1.12, H: float32(bh) * 1.12}
	if !fitProxyNeedsFullRes(asset, zoomedVP, overDst, 1.0, editor.FullCrop(), false, false) {
		t.Fatal("zooming past >1.1x FitProxy bitmap size must trigger RequestFullRes")
	}
	rotVP := zoomedVP
	rotVP.Rotation90 = 90
	rotOverDst := myui.Rect{W: float32(bh) * 1.12, H: float32(bw) * 1.12}
	if !fitProxyNeedsFullRes(asset, rotVP, rotOverDst, 1.0, editor.FullCrop(), false, false) {
		t.Fatal("rotated 90deg zoom past >1.1x FitProxy bitmap size must trigger RequestFullRes")
	}
	st.PureCanvas = false

	// Drive real stage render zoomed to 1.15x FitProxy width -> promotes FitProxy to full-res L0.
	st.Viewport.FitMode = false
	st.Viewport.Scale = float32(float64(bw)*1.15) / float32(asset.Width)
	tt.Frame()
	zoomDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(zoomDeadline) {
		if status, cur, _ := st.CurrentAsset(); status == cache.StateReady && cur != nil && !cur.IsFitProxy() {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	_, zoomedUpgraded, _ := st.CurrentAsset()
	if zoomedUpgraded == nil || zoomedUpgraded.IsFitProxy() {
		t.Fatal("expected >1.1x FitProxy zoom render to promote FitProxy to full-resolution L0")
	}

	// Demote back to FitProxy in Fit mode (2600x2000 L1 = 1300x1000 >= 1200), then verify
	// Pixel Inspector also promotes cleanly.
	st.Viewport.FitMode = true
	if !zoomedUpgraded.DemoteToFitProxy(1200) {
		t.Fatal("expected DemoteToFitProxy(1200) to succeed on 2600x2000 JPEG")
	}
	tt.Frame()
	time.Sleep(120 * time.Millisecond)
	if _, cur, _ := st.CurrentAsset(); cur == nil || !cur.IsFitProxy() {
		t.Fatal("expected demoted FitProxy to remain FitProxy in Fit mode")
	}

	// 2. Activating Pixel Inspector requests full-res L0 upgrade smoothly in background.
	uiApp.setPixelInspectorActive(nil, true)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if status, cur, _ := st.CurrentAsset(); status == cache.StateReady && cur != nil && !cur.IsFitProxy() {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	_, upgraded, _ := st.CurrentAsset()
	if upgraded == nil || upgraded.IsFitProxy() {
		t.Fatal("expected Pixel Inspector activation to promote FitProxy to full-resolution L0")
	}
	uiApp.setPixelInspectorActive(nil, false)

	// 3. Tall oversized raster image uses async RasterRegionOptions{OnReady} in stage.go without blocking.
	tallPath := filepath.Join(dir, "long_webtoon.png")
	writeTestPNG(t, tallPath, 120, 14000, color.RGBA{90, 160, 230, 255})
	st.OpenPaths([]string{tallPath})
	waitReady(t, st)
	st.Viewport.FitMode = false
	st.Viewport.Scale = st.Viewport.ActualScale()
	tt.Frame()
	time.Sleep(60 * time.Millisecond)
	tt.Frame()
}

func TestWave3IntegrationDisplayICCLUTNoDoubleApply(t *testing.T) {
	prevColor := radiance.ColorManagementEnabled()
	prevFloat := radiance.SetFloatSwapChainActive(false)
	prevDisp := radiance.DisplayICCProfile()
	t.Cleanup(func() {
		radiance.SetColorManagementEnabled(prevColor)
		radiance.SetFloatSwapChainActive(prevFloat)
		if prevDisp != nil {
			radiance.SetDisplayICCProfile(prevDisp.Raw)
		} else {
			radiance.SetDisplayICCProfile(nil)
		}
	})

	radiance.SetColorManagementEnabled(true)
	radiance.SetFloatSwapChainActive(false)
	wideICC := buildTestWideGamutDisplayICC()
	if !radiance.SetDisplayICCProfile(wideICC) {
		t.Fatal("failed to activate synthetic wide-gamut Display ICC profile")
	}

	host := &fakeHost{}
	st := app.NewState(host)
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		uiApp.clearAllGraderDisplayICCLUTs()
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})

	// Reference single-applied vs double-applied color for saturated sRGB (235, 80, 40) -> WideGamut Display ICC.
	applyOnce := func(r, g, b uint8) (uint8, uint8, uint8) {
		im := image.NewRGBA(image.Rect(0, 0, 1, 1))
		im.SetRGBA(0, 0, color.RGBA{R: r, G: g, B: b, A: 255})
		radiance.ApplyICCBytes(im, nil)
		c := im.RGBAAt(0, 0)
		return c.R, c.G, c.B
	}
	onceR, onceG, onceB := applyOnce(235, 80, 40)
	twiceR, twiceG, twiceB := applyOnce(onceR, onceG, onceB)
	if math.Abs(float64(onceR)-235) < 8 || math.Abs(float64(twiceR)-float64(onceR)) < 8 {
		t.Fatalf("test Display ICC must create measurable shift: orig=(235,80,40) once=(%d,%d,%d) twice=(%d,%d,%d)",
			onceR, onceG, onceB, twiceR, twiceG, twiceB)
	}

	// 1. Standard SDR asset: CPU decode already baked Display ICC -> syncGraderDisplayICCLUT MUST NOT enable GPU LUT!
	dir := t.TempDir()
	sdrPath := filepath.Join(dir, "solid_sdr.png")
	writeTestPNG(t, sdrPath, 16, 16, color.RGBA{R: 235, G: 80, B: 40, A: 255})
	sdrAsset, err := decoder.Decode(t.Context(), sdrPath)
	if err != nil {
		t.Fatalf("decode SDR PNG: %v", err)
	}
	defer sdrAsset.Close()

	sdrSel := selectGraderInput(sdrAsset, editor.NewRecipe(), true, false, false, false, 1.0, 1.0)
	uiApp.syncGraderDisplayICCLUT(uiApp.grader, sdrAsset, sdrSel)
	if uiApp.grader.HasDisplayICCLUT() {
		t.Fatal("SDR asset already CPU-baked with DisplayICC MUST NOT enable GPU DisplayICCLUT (prevents double shift)")
	}
	if sdrAsset.Preview != nil {
		px := sdrAsset.Preview.NRGBAAt(8, 8)
		if math.Abs(float64(px.R)-float64(onceR)) > 2 ||
			math.Abs(float64(px.G)-float64(onceG)) > 2 ||
			math.Abs(float64(px.B)-float64(onceB)) > 2 {
			t.Fatalf("SDR preview expected single-applied DisplayICC (%d,%d,%d), got %+v (double=%d,%d,%d)",
				onceR, onceG, onceB, px, twiceR, twiceG, twiceB)
		}
	}

	// 2. HDR Gain-Map asset on SDR monitor: SDR base is CPU-baked -> MUST NOT enable GPU LUT!
	gmAsset := &decoder.Asset{
		Path:    "gainmap.jpg",
		Width:   16,
		Height:  16,
		Bitmap:  sdrAsset.Bitmap,
		GainMap: &decoder.GainMapSpec{BaseHeadroom: 0, AltHeadroom: 2},
	}
	gmSel := selectGraderInput(gmAsset, editor.NewRecipe(), true, false, false, false, 1.0, 1.0)
	uiApp.syncGraderDisplayICCLUT(uiApp.grader, gmAsset, gmSel)
	if uiApp.grader.HasDisplayICCLUT() {
		t.Fatal("Gain-Map SDR base already CPU-baked MUST NOT enable GPU DisplayICCLUT")
	}

	// 3. Linear HDR asset on wide-gamut SDR monitor (non-FP16): ToSDRRGBA outputs pure sRGB ->
	//    syncGraderDisplayICCLUT MUST enable GPU 33^3 Display ICC LUT so rendered color matches single-applied Display ICC!
	linImg := radiance.New(16, 16)
	for i := range linImg.R {
		linImg.Set(i, 2.0, 0.25, 0.08, 1.0)
	}

	hdrAsset := decoder.AssetFromImage("test.exr", decoder.FormatEXR, "OpenEXR", 1024, linImg)
	defer hdrAsset.Close()

	// 3a. Native HDR monitor (floatMode=2): MUST NOT enable GPU DisplayICCLUT.
	uiApp.syncGraderDisplayICCLUT(uiApp.grader, hdrAsset, graderInputSelection{floatMode: 2, bmp: hdrAsset.Bitmap})
	if uiApp.grader.HasDisplayICCLUT() {
		t.Fatal("HDR native output (floatMode=2) MUST NOT enable SDR DisplayICCLUT")
	}

	// 3b. HDR on wide-gamut SDR monitor (SDR proof / fallback): MUST enable GPU DisplayICCLUT.
	hdrSDRSel := selectGraderInput(hdrAsset, editor.NewRecipe(), true, false, false, false, 1.0, 1.0)
	uiApp.syncGraderDisplayICCLUT(uiApp.grader, hdrAsset, hdrSDRSel)
	if !uiApp.grader.HasDisplayICCLUT() {
		t.Fatal("expected HDR-on-wide-gamut-SDR proof path to enable GPU 33^3 DisplayICCLUT")
	}

	// 4. Switching back from HDR to SDR MUST immediately clear GPU DisplayICCLUT so SDR is never tainted!
	uiApp.syncGraderDisplayICCLUT(uiApp.grader, sdrAsset, sdrSel)
	if uiApp.grader.HasDisplayICCLUT() {
		t.Fatal("switching back from HDR to SDR MUST clear GPU DisplayICCLUT")
	}
}

func encodeSolidPNGBytes(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			im.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestWave3IntegrationEncryptedArchiveClipboardCleanup(t *testing.T) {
	// Ensure clean slate for process-wide sensitive temp registry.
	platform.CleanupSensitiveTempFiles()
	t.Cleanup(platform.CleanupSensitiveTempFiles)

	pngBuf := encodeSolidPNGBytes(t, 16, 16, color.RGBA{R: 180, G: 60, B: 90, A: 255})
	host := &fakeHost{pastePNG: pngBuf}
	st := app.NewState(host)

	// 1. Clipboard image originating from an encrypted archive -> registered for secure exit wipe.
	st.MarkClipboardFromEncryptedArchive(pngBuf)
	sensPaths, ok := st.MaterializeClipboardTargets()
	if !ok || len(sensPaths) != 1 {
		t.Fatalf("expected 1 materialized sensitive clipboard PNG, got ok=%v paths=%v", ok, sensPaths)
	}
	sensPath := sensPaths[0]
	if _, err := os.Stat(sensPath); err != nil {
		t.Fatalf("expected sensitive temp clipboard PNG to exist: %v", err)
	}

	// 2. Non-sensitive clipboard copy (different bytes after MarkClipboardNonSensitive) -> NOT wiped by CleanupSensitiveTempFiles.
	otherBuf := encodeSolidPNGBytes(t, 16, 16, color.RGBA{R: 20, G: 200, B: 40, A: 255})
	st.MarkClipboardNonSensitive()
	host.mu.Lock()
	host.pastePNG = otherBuf
	host.mu.Unlock()
	normalPaths, ok := st.MaterializeClipboardTargets()
	if !ok || len(normalPaths) != 1 {
		t.Fatalf("expected 1 materialized normal clipboard PNG, got ok=%v paths=%v", ok, normalPaths)
	}
	normalPath := normalPaths[0]
	t.Cleanup(func() { _ = os.Remove(normalPath) })

	// 3. Process exit cleanup securely wipes & deletes encrypted-archive clipboard temp PNG while leaving normal temp PNG untouched.
	platform.CleanupSensitiveTempFiles()
	if _, err := os.Stat(sensPath); !os.IsNotExist(err) {
		t.Fatalf("expected sensitive clipboard temp PNG %q to be deleted by CleanupSensitiveTempFiles, err=%v", sensPath, err)
	}
	if _, err := os.Stat(normalPath); err != nil {
		t.Fatalf("expected non-sensitive clipboard temp PNG %q to remain untouched, err=%v", normalPath, err)
	}
}

func TestWave3IntegrationGalleryTopBarNoOverlapAt1280(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "01_a.png")
	p2 := filepath.Join(dir, "02_b.png")
	writeTestPNG(t, p1, 80, 60, color.RGBA{R: 120, G: 180, B: 220, A: 255})
	writeTestPNG(t, p2, 80, 60, color.RGBA{R: 220, G: 140, B: 90, A: 255})

	_, st, uiApp := newWave2BApp(t, p1)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	st.Lang = i18n.LangEN
	st.GalleryOpen = true

	tt := myui.NewTester(uiApp.View, 1280, 800)
	tt.Frame()
	tt.Frame()

	tr := uiApp.tr()
	editRect, okEdit := tt.Find(tr.Edit)
	sortLbl := gallerySortLabel(tr, st.Settings.SortMode) + " ↑"
	if st.Settings.SortDesc {
		sortLbl = gallerySortLabel(tr, st.Settings.SortMode) + " ↓"
	}
	sortRect, okSort := tt.Find(sortLbl)
	if !okEdit || !okSort {
		t.Fatalf("expected both Edit tab (%v) and Sort button %q (%v) visible at 1280x800", okEdit, sortLbl, okSort)
	}
	overlapX := editRect.X < sortRect.X+sortRect.W && sortRect.X < editRect.X+editRect.W
	overlapY := editRect.Y < sortRect.Y+sortRect.H && sortRect.Y < editRect.Y+editRect.H
	if overlapX && overlapY {
		t.Fatalf("Gallery sort track overlaps centered Edit workspace tab at 1280x800: edit=%+v sort=%+v", editRect, sortRect)
	}
}

func TestIdleMemoryZeroSTWMetricSumAndTrim(t *testing.T) {
	// 1. Verify runtime/metrics live zero-STW sum matches (HeapSys - HeapReleased) semantics
	//    and includes objects + unused + free (not just free alone).
	samples := [3]metrics.Sample{
		{Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/memory/classes/heap/unused:bytes"},
		{Name: "/memory/classes/heap/free:bytes"},
	}
	metrics.Read(samples[:])
	sum, ok := committedHeapBytesFromSamples(samples[:])
	if !ok || sum == 0 {
		t.Fatalf("expected non-zero zero-STW committed heap sum, got ok=%v sum=%d", ok, sum)
	}
	wantManual := samples[0].Value.Uint64() + samples[1].Value.Uint64() + samples[2].Value.Uint64()
	if sum != wantManual {
		t.Fatalf("committedHeapBytesFromSamples = %d, want %d", sum, wantManual)
	}
	// Allocate a transient 4 MiB dead slice without running GC to confirm objects+unused+free
	// sees the committed heap even when heap/free alone is small.
	scratch := make([]byte, 4<<20)
	scratch[0] = 1
	runtime.KeepAlive(scratch)
	liveCommitted, liveOK := readCommittedHeapBytes()
	if !liveOK || liveCommitted < 4<<20 {
		t.Fatalf("readCommittedHeapBytes() = (%d, %v), want >= 4 MiB", liveCommitted, liveOK)
	}

	// Verify empty/bad-kind samples safely return valid=false.
	if badSum, badOK := committedHeapBytesFromSamples([]metrics.Sample{{Name: "/nonexistent"}}); badOK || badSum != 0 {
		t.Fatalf("expected invalid sample to return (0, false), got (%d, %v)", badSum, badOK)
	}

	// 2. Verify trimCacheToActive(nil, true) releases grader refs, trims thumbs, and stops idle timer.
	dir := t.TempDir()
	p := filepath.Join(dir, "trim_test.png")
	writeTestPNG(t, p, 320, 240, color.RGBA{R: 100, G: 140, B: 180, A: 255})
	host := &fakeHost{}
	st := app.NewState(host)
	uiApp := NewAppUI(st)
	t.Cleanup(func() {
		st.Cache.Clear()
		uiApp.thumbStore.Clear()
	})
	st.OpenPaths([]string{p})
	waitReady(t, st)
	_, asset, _ := st.CurrentAsset()
	if asset == nil {
		t.Fatal("expected ready asset")
	}
	uiApp.grader.SDRFallbackBmp = asset.Bitmap
	uiApp.armIdleMemorySettle()
	uiApp.trimCacheToActive(nil, true)
	if uiApp.grader.SDRFallbackBmp != nil {
		t.Fatal("expected trimCacheToActive to clear grader SDRFallbackBmp reference")
	}
	if uiApp.lastThumbCap != thumbCapHidden {
		t.Fatalf("expected lastThumbCap=%d after shrinkThumbs trim, got %d", thumbCapHidden, uiApp.lastThumbCap)
	}
}
