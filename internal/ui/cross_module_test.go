package ui

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

func buildCrossModuleDisplayP3ICC() []byte {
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

func buildCrossModuleTwoPageTIFF(w, h int, c0, c1 color.RGBA) []byte {
	pixelBytes := w * h * 3
	// Layout:
	// [0..7]     TIFF header (II, 42, ifd0Off=8)
	// [8..157]   IFD 0 (12 entries * 12 + 2 + 4 = 150 bytes)
	// [158..163] BitsPerSample 0 (3*uint16 = 6 bytes)
	// [164..164+pixelBytes) Pixel strip 0
	// [ifd1Off..ifd1Off+149] IFD 1
	// [bps1Off..bps1Off+5]   BitsPerSample 1
	// [pix1Off..pix1Off+pixelBytes) Pixel strip 1
	const ifdSize = 2 + 12*12 + 4
	ifd0Off := uint32(8)
	bps0Off := ifd0Off + ifdSize
	pix0Off := bps0Off + 6
	ifd1Off := pix0Off + uint32(pixelBytes)
	bps1Off := ifd1Off + ifdSize
	pix1Off := bps1Off + 6

	var buf bytes.Buffer
	buf.Write([]byte{'I', 'I', 0x2A, 0x00})
	_ = binary.Write(&buf, binary.LittleEndian, ifd0Off)

	writePage := func(bpsOff, pixOff, nextIFD uint32, c color.RGBA) {
		entries := [][4]uint32{
			{256, 4, 1, uint32(w)},          // ImageWidth
			{257, 4, 1, uint32(h)},          // ImageLength
			{258, 3, 3, bpsOff},             // BitsPerSample (8,8,8)
			{259, 3, 1, 1},                  // Compression = None
			{262, 3, 1, 2},                  // Photometric = RGB
			{273, 4, 1, pixOff},             // StripOffsets
			{274, 3, 1, 1},                  // Orientation = 1
			{277, 3, 1, 3},                  // SamplesPerPixel = 3
			{278, 4, 1, uint32(h)},          // RowsPerStrip
			{279, 4, 1, uint32(pixelBytes)}, // StripByteCounts
			{282, 3, 1, 72},                 // XResolution placeholder (SHORT)
			{284, 3, 1, 1},                  // PlanarConfiguration = Chunky
		}
		_ = binary.Write(&buf, binary.LittleEndian, uint16(len(entries)))
		for _, e := range entries {
			_ = binary.Write(&buf, binary.LittleEndian, uint16(e[0]))
			_ = binary.Write(&buf, binary.LittleEndian, uint16(e[1]))
			_ = binary.Write(&buf, binary.LittleEndian, e[2])
			_ = binary.Write(&buf, binary.LittleEndian, e[3])
		}
		_ = binary.Write(&buf, binary.LittleEndian, nextIFD)
		_ = binary.Write(&buf, binary.LittleEndian, [3]uint16{8, 8, 8})
		for i := 0; i < w*h; i++ {
			buf.Write([]byte{c.R, c.G, c.B})
		}
	}
	writePage(bps0Off, pix0Off, ifd1Off, c0)
	writePage(bps1Off, pix1Off, 0, c1)
	return buf.Bytes()
}

// TestCrossModuleD4EndToEndAll8States verifies exact D4 dihedral composition across
// Viewport (platform-core), Recipe + RenderEdited + grade.kage (radiance-editor),
// and AppUI rotate/flip + Annotations + qe-reset-crop (ui-stage) on the combined tree.
func TestCrossModuleD4EndToEndAll8States(t *testing.T) {
	const sw, sh = 16, 12
	src := image.NewNRGBA(image.Rect(0, 0, sw, sh))
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			src.SetNRGBA(x, y, color.NRGBA{
				R: uint8(20 + x*14),
				G: uint8(20 + y*18),
				B: uint8(220 - x*6 - y*6),
				A: 255,
			})
		}
	}
	bmp := myui.NewBitmap(src)

	physTransform := func(in *image.NRGBA, op string) *image.NRGBA {
		b := in.Bounds()
		w, h := b.Dx(), b.Dy()
		switch op {
		case "CW":
			out := image.NewNRGBA(image.Rect(0, 0, h, w))
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					out.SetNRGBA(h-1-y, x, in.NRGBAAt(x, y))
				}
			}
			return out
		case "CCW":
			out := image.NewNRGBA(image.Rect(0, 0, h, w))
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					out.SetNRGBA(y, w-1-x, in.NRGBAAt(x, y))
				}
			}
			return out
		case "FlipH":
			out := image.NewNRGBA(image.Rect(0, 0, w, h))
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					out.SetNRGBA(w-1-x, y, in.NRGBAAt(x, y))
				}
			}
			return out
		case "FlipV":
			out := image.NewNRGBA(image.Rect(0, 0, w, h))
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					out.SetNRGBA(x, h-1-y, in.NRGBAAt(x, y))
				}
			}
			return out
		default:
			t.Fatalf("unknown op %q", op)
			return nil
		}
	}

	st, uiApp, tt, _, _ := newRaceTestHarness(t)
	st.Lang = i18n.LangEN
	st.SetEditTab(app.EditTabCrop)
	tt.Frame()

	grader := editor.NewGPUGrader()
	const ox, oy = 0.25, 0.35
	rotCW := func(x, y float64) (float64, float64) { return 1.0 - y, x }

	for _, rot := range []int{0, 90, 180, 270} {
		for _, fh := range []bool{false, true} {
			for _, fv := range []bool{false, true} {
				for _, op := range []string{"CW", "CCW", "FlipH", "FlipV"} {
					uiApp.Recipe = editor.NewRecipe()
					uiApp.Recipe.FlipH = fh
					uiApp.Recipe.FlipV = fv
					uiApp.editRotation90 = rot
					st.Viewport.Rotation90 = rot
					st.Viewport.FlipH = fh
					st.Viewport.FlipV = fv

					ax, ay := ox, oy
					for k := 0; k < rot/90; k++ {
						ax, ay = rotCW(ax, ay)
					}
					if fh {
						ax = 1.0 - ax
					}
					if fv {
						ay = 1.0 - ay
					}
					uiApp.Annotations.Items = []editor.Annotation{{Kind: editor.AnnotateArrow, X0: ax, Y0: ay, X1: ax, Y1: ay}}

					beforeCPU := editor.RenderEdited(src, uiApp.Recipe, uiApp.editRotation90, nil)
					want := physTransform(beforeCPU, op)

					switch op {
					case "CW":
						uiApp.rotateCW()
					case "CCW":
						uiApp.rotateCCW()
					case "FlipH":
						uiApp.toggleFlipH()
					case "FlipV":
						uiApp.toggleFlipV()
					}

					// 1. Viewport and Recipe must stay strictly synchronized (zero double-swap).
					if st.Viewport.Rotation90 != uiApp.editRotation90 ||
						st.Viewport.FlipH != uiApp.Recipe.FlipH ||
						st.Viewport.FlipV != uiApp.Recipe.FlipV {
						t.Fatalf("state desync after (%d,%v,%v)+%s: vp=(%d,%v,%v) rec=(%d,%v,%v)",
							rot, fh, fv, op,
							st.Viewport.Rotation90, st.Viewport.FlipH, st.Viewport.FlipV,
							uiApp.editRotation90, uiApp.Recipe.FlipH, uiApp.Recipe.FlipV)
					}

					// 2. CPU RenderEdited matches exact screen-space transform.
					gotCPU := editor.RenderEdited(src, uiApp.Recipe, uiApp.editRotation90, nil)
					if gotCPU.Bounds() != want.Bounds() {
						t.Fatalf("CPU bounds mismatch after (%d,%v,%v)+%s: got %v want %v", rot, fh, fv, op, gotCPU.Bounds(), want.Bounds())
					}
					for y := 0; y < want.Rect.Dy(); y++ {
						for x := 0; x < want.Rect.Dx(); x++ {
							if gotCPU.NRGBAAt(x, y) != want.NRGBAAt(x, y) {
								t.Fatalf("CPU pixel mismatch at (%d,%d) after (%d,%v,%v)+%s: got %+v want %+v",
									x, y, rot, fh, fv, op, gotCPU.NRGBAAt(x, y), want.NRGBAAt(x, y))
							}
						}
					}

					// 3. GPU grade.kage matches CPU RenderEdited pixel-for-pixel.
					shd, vals, imgs := grader.PopulateShaderInputs(bmp, sw, sh, uiApp.Recipe, uiApp.editRotation90, true, false, editor.FullCrop())
					gpuT := myui.NewTester(func(c *myui.Context) {
						myui.Box(c).Fill().Draw(func(p *myui.Painter, r myui.Rect) {
							shd.Draw(p, r, shader.Options{Values: vals, Images: imgs})
						})
					}, want.Rect.Dx(), want.Rect.Dy())
					gotGPU := gpuT.Image()
					for y := 0; y < want.Rect.Dy(); y++ {
						for x := 0; x < want.Rect.Dx(); x++ {
							g := gotGPU.RGBAAt(x, y)
							wpx := want.NRGBAAt(x, y)
							if g.R != wpx.R || g.G != wpx.G || g.B != wpx.B {
								t.Fatalf("GPU grade.kage pixel mismatch at (%d,%d) after (%d,%v,%v)+%s: got %+v want %+v",
									x, y, rot, fh, fv, op, g, wpx)
							}
						}
					}

					// 4. Inverse annotation transform returns exactly to (ox, oy).
					uiApp.inverseTransformAnnotations(uiApp.editRotation90, uiApp.Recipe.FlipH, uiApp.Recipe.FlipV)
					ann := uiApp.Annotations.Items[0]
					if math.Abs(ann.X0-ox) > 1e-9 || math.Abs(ann.Y0-oy) > 1e-9 {
						t.Fatalf("annotation inverse mismatch after (%d,%v,%v)+%s: got (%.6f,%.6f) want (%.6f,%.6f)",
							rot, fh, fv, op, ann.X0, ann.Y0, ox, oy)
					}
				}
			}
		}
	}

	// 5. Explicit non-commuting UI flow: FlipH -> RotateCW (swaps FlipH->FlipV) -> click qe-reset-crop.
	uiApp.Recipe = editor.NewRecipe()
	uiApp.editRotation90 = 0
	st.Viewport.Rotation90 = 0
	st.Viewport.FlipH = false
	st.Viewport.FlipV = false
	uiApp.Annotations.Items = []editor.Annotation{{
		Kind:        editor.AnnotateMosaic,
		MosaicShape: editor.MosaicShapeRect,
		MosaicMode:  editor.MosaicPixelate,
		X0:          0.2,
		Y0:          0.3,
		X1:          0.4,
		Y1:          0.5,
	}}
	uiApp.toggleFlipH()
	uiApp.rotateCW()
	if uiApp.editRotation90 != 90 || uiApp.Recipe.FlipH || !uiApp.Recipe.FlipV || st.Viewport.FlipH || !st.Viewport.FlipV {
		t.Fatalf("FlipH->RotateCW failed D4 swap: rot=%d rec=(%v,%v) vp=(%v,%v)",
			uiApp.editRotation90, uiApp.Recipe.FlipH, uiApp.Recipe.FlipV, st.Viewport.FlipH, st.Viewport.FlipV)
	}
	tt.Frame()
	if err := tt.Click(st.Strings().ResetCropBtn); err != nil {
		t.Fatalf("clicking ResetCropBtn after FlipH->RotateCW failed: %v", err)
	}
	tt.Frame()
	ann := uiApp.Annotations.Items[0]
	minX, maxX := math.Min(ann.X0, ann.X1), math.Max(ann.X0, ann.X1)
	minY, maxY := math.Min(ann.Y0, ann.Y1), math.Max(ann.Y0, ann.Y1)
	if math.Abs(minX-0.2) > 1e-6 || math.Abs(maxX-0.4) > 1e-6 || math.Abs(minY-0.3) > 1e-6 || math.Abs(maxY-0.5) > 1e-6 {
		t.Fatalf("qe-reset-crop after FlipH->RotateCW desynced mosaic: got [%.4f..%.4f, %.4f..%.4f]", minX, maxX, minY, maxY)
	}
}

// TestCrossModuleRenderDisplaySafeSRGBPNG16BitWideGamut verifies that 16-bit wide-gamut inputs
// (where radiance.ConvertImageToSRGB now preserves *image.NRGBA64) still produce an 8-bit sRGB PNG
// in renderDisplaySafeSRGBPNG for Windows Wallpaper and Print Wizard consumers.
func TestCrossModuleRenderDisplaySafeSRGBPNG16BitWideGamut(t *testing.T) {
	dir := t.TempDir()
	img16 := image.NewNRGBA64(image.Rect(0, 0, 12, 12))
	for y := 0; y < 12; y++ {
		for x := 0; x < 12; x++ {
			img16.SetNRGBA64(x, y, color.NRGBA64{R: 65535, G: 25700, B: 25700, A: 65535})
		}
	}
	p3Bytes, err := editor.EncodeWithOptions(img16, ".png", editor.ExportOptions{
		PreserveMetadata: true,
		Metadata:         editor.SourceMetadata{ICC: buildCrossModuleDisplayP3ICC()},
	})
	if err != nil {
		t.Fatalf("encode 16-bit Display P3 PNG: %v", err)
	}
	p := filepath.Join(dir, "p3_16bit.png")
	if err := os.WriteFile(p, p3Bytes, 0o644); err != nil {
		t.Fatal(err)
	}

	src, _, err := decoder.DecodeSource(context.Background(), p)
	if err != nil {
		t.Fatalf("DecodeSource(16-bit Display P3 PNG) failed: %v", err)
	}
	switch src.(type) {
	case *image.NRGBA64, *image.RGBA64:
	default:
		t.Fatalf("expected DecodeSource to return 16-bit *image.NRGBA64/*image.RGBA64 for 16-bit PNG, got %T", src)
	}

	outPNG, err := renderDisplaySafeSRGBPNG(src, p, editor.NewRecipe(), 0, nil)
	if err != nil {
		t.Fatalf("renderDisplaySafeSRGBPNG failed: %v", err)
	}
	dec, err := png.Decode(bytes.NewReader(outPNG))
	if err != nil {
		t.Fatalf("png.Decode output failed: %v", err)
	}
	if dec.ColorModel() == color.NRGBA64Model || dec.ColorModel() == color.RGBA64Model || dec.ColorModel() == color.Gray16Model {
		t.Fatalf("expected 8-bit sRGB PNG output, got 16-bit %T", dec)
	}
	px := color.NRGBAModel.Convert(dec.At(6, 6)).(color.NRGBA)
	if px.G >= 100 {
		t.Fatalf("expected Display P3 -> sRGB conversion to shift G < 100, got %+v", px)
	}
}

// TestCrossModuleMultiPageAssetConcurrency exercises Asset.mu concurrency (decoder)
// together with RingCache (cache) and async State.StepPage (app).
func TestCrossModuleMultiPageAssetConcurrency(t *testing.T) {
	dir := t.TempDir()
	tifPath := filepath.Join(dir, "multi.tif")
	tifData := buildCrossModuleTwoPageTIFF(16, 16, color.RGBA{220, 40, 40, 255}, color.RGBA{40, 40, 220, 255})
	if err := os.WriteFile(tifPath, tifData, 0o644); err != nil {
		t.Fatal(err)
	}

	updateCh := make(chan func(), 64)
	host := &asyncShellHost{updateCh: updateCh}
	st := app.NewState(host)
	t.Cleanup(func() { st.Cache.Clear() })
	if err := st.OpenPath(tifPath); err != nil {
		t.Fatalf("OpenPath multi-page TIFF failed: %v", err)
	}
	waitReady(t, st)

	_, ast, _ := st.CurrentAsset()
	if ast == nil || !ast.HasPages() || ast.PageCount != 2 {
		t.Fatalf("expected 2-page TIFF asset, got ast=%v pages=%d", ast, func() int {
			if ast == nil {
				return 0
			}
			return ast.PageCount
		}())
	}

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				_ = st.Cache.TotalBytes()
				if _, curAst, _ := st.CurrentAsset(); curAst != nil {
					_ = curAst.EstimatedBytes()
					_ = curAst.DisplayBitmap(2)
				}
			}
		}
	}()

	// Trigger multiple async StepPage flips and pump UI callbacks + DrainEvicted until each page arrives.
	for i := 0; i < 6; i++ {
		wantPage := (i + 1) % 2
		if !st.StepPage(1) {
			t.Fatalf("StepPage(1) returned false at iter %d", i)
		}
		deadline := time.Now().Add(3 * time.Second)
		reached := false
		for time.Now().Before(deadline) && !reached {
			select {
			case fn := <-updateCh:
				fn()
				st.Cache.DrainEvicted()
				if _, curAst, _ := st.CurrentAsset(); curAst != nil && curAst.PageIndex == wantPage {
					reached = true
				}
			case <-time.After(10 * time.Millisecond):
				if _, curAst, _ := st.CurrentAsset(); curAst != nil && curAst.PageIndex == wantPage {
					reached = true
				}
			}
		}
		if !reached {
			t.Fatalf("timed out waiting for async StepPage to reach page %d at iter %d", wantPage, i)
		}
	}

	close(stop)
	wg.Wait()
	st.Cache.DrainEvicted()

	_, finalAst, _ := st.CurrentAsset()
	if finalAst == nil || finalAst.PageCount != 2 {
		t.Fatalf("unexpected final multi-page asset state: %v", finalAst)
	}
	if finalAst.PageIndex != 0 {
		t.Fatalf("after 6 flips on 2-page TIFF expected PageIndex=0, got %d", finalAst.PageIndex)
	}
}
