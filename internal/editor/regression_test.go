package editor

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"math"
	"testing"

	"aicsiy/internal/decoder"
	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"golang.org/x/image/webp"
)

func TestReadISOBMFFBoxesInt64OverflowSafety(t *testing.T) {
	// Valid 8-byte ftyp box followed by crafted sz=1 box with 64-bit size overflowing pos+sz.
	overflowSizes := []uint64{
		0x7FFFFFFFFFFFFFFF,
		0xFFFFFFFFFFFFFFFF,
		0x8000000000000000,
		0x7FFFFFFFFFFFFFF8,
	}
	for _, badSz := range overflowSizes {
		var buf bytes.Buffer
		_ = binary.Write(&buf, binary.BigEndian, uint32(8))
		buf.WriteString("ftyp")
		_ = binary.Write(&buf, binary.BigEndian, uint32(1)) // extended 64-bit size
		buf.WriteString("meta")
		_ = binary.Write(&buf, binary.BigEndian, badSz)
		data := buf.Bytes()

		boxes := readISOBMFFBoxes(bytes.NewReader(data), 0, int64(len(data)))
		if len(boxes) != 1 || boxes[0].typ != "ftyp" {
			t.Fatalf("badSz=%#x: got boxes %+v, want only valid ftyp", badSz, boxes)
		}
		// Must not panic in JXL / ISOBMFF extractors either.
		_ = extractJXLMetadata(data)
		_ = extractISOBMFFMetadataBytes(data)
	}
}

func TestCompactTIFFEXIFExcludesInteropPointer0xA005(t *testing.T) {
	// Build a minimal TIFF with IFD0 -> ExifIFD containing ExposureTime (0x829A), MakerNote (0x927C),
	// and InteroperabilityIFDPointer (0xA005).
	var buf bytes.Buffer
	buf.Write([]byte{'I', 'I', 0x2A, 0x00})
	_ = binary.Write(&buf, binary.LittleEndian, uint32(8)) // IFD0 offset = 8
	// IFD0: 2 entries (Make=0x010F, ExifIFD=0x8769) -> 8 + 2 + 24 + 4 = 38
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))
	// Make = "Cam\0" inline
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0x010F))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(4))
	buf.Write([]byte("Cam\x00"))
	// ExifIFDPointer = 38
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0x8769))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(4))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(38))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // nextIFD = 0

	// ExifIFD at offset 38: 3 entries (0x829A, 0x927C, 0xA005) -> 38 + 2 + 36 + 4 = 80
	_ = binary.Write(&buf, binary.LittleEndian, uint16(3))
	// 0x829A ExposureTime (RATIONAL at offset 80)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0x829A))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(5))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(80))
	// 0x927C MakerNote (4 bytes inline)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0x927C))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(7))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(4))
	buf.Write([]byte("MKNT"))
	// 0xA005 InteroperabilityIFDPointer (dangling LONG pointer)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0xA005))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(4))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(99999))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	// ExposureTime payload at offset 80: 1/250
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(250))

	raw := buf.Bytes()
	compact := extractCompactTIFFEXIF(bytes.NewReader(raw), int64(len(raw)))
	if len(compact) < 26 {
		t.Fatalf("extractCompactTIFFEXIF returned empty/short (%d bytes)", len(compact))
	}

	// Inspect rebuilt ExifIFD tags directly.
	ifd0Off := int(binary.LittleEndian.Uint32(compact[4:8]))
	n0 := int(binary.LittleEndian.Uint16(compact[ifd0Off : ifd0Off+2]))
	var exifOff int
	for i := 0; i < n0; i++ {
		e := compact[ifd0Off+2+i*12:]
		if binary.LittleEndian.Uint16(e[0:2]) == 0x8769 {
			exifOff = int(binary.LittleEndian.Uint32(e[8:12]))
		}
	}
	if exifOff <= 0 {
		t.Fatal("rebuilt EXIF missing ExifIFD pointer")
	}
	nExif := int(binary.LittleEndian.Uint16(compact[exifOff : exifOff+2]))
	hasExposure := false
	for i := 0; i < nExif; i++ {
		tag := binary.LittleEndian.Uint16(compact[exifOff+2+i*12:])
		if tag == 0x829A {
			hasExposure = true
		}
		if tag == 0x927C || tag == 0xA005 {
			t.Fatalf("rebuilt ExifIFD leaked forbidden pointer tag 0x%04X", tag)
		}
	}
	if !hasExposure {
		t.Fatal("rebuilt ExifIFD lost valid ExposureTime tag 0x829A")
	}
}

func TestRecipeD4ExhaustiveAlgebraAndPerspectiveSync(t *testing.T) {
	// Asymmetric 12x18 image with unique RGB per pixel so ANY coordinate error is immediately caught.
	const w, h = 12, 18
	src := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			src.SetNRGBA(x, y, color.NRGBA{
				R: uint8(10 + x*19),
				G: uint8(15 + y*13),
				B: uint8(40 + ((x*7 + y*11) % 200)),
				A: 255,
			})
		}
	}

	physTransform := func(img *image.NRGBA, op string) *image.NRGBA {
		sw, sh := img.Rect.Dx(), img.Rect.Dy()
		switch op {
		case "CW":
			out := image.NewNRGBA(image.Rect(0, 0, sh, sw))
			for y := 0; y < sh; y++ {
				for x := 0; x < sw; x++ {
					out.SetNRGBA(sh-1-y, x, img.NRGBAAt(x, y))
				}
			}
			return out
		case "CCW":
			out := image.NewNRGBA(image.Rect(0, 0, sh, sw))
			for y := 0; y < sh; y++ {
				for x := 0; x < sw; x++ {
					out.SetNRGBA(y, sw-1-x, img.NRGBAAt(x, y))
				}
			}
			return out
		case "FlipH":
			out := image.NewNRGBA(image.Rect(0, 0, sw, sh))
			for y := 0; y < sh; y++ {
				for x := 0; x < sw; x++ {
					out.SetNRGBA(sw-1-x, y, img.NRGBAAt(x, y))
				}
			}
			return out
		case "FlipV":
			out := image.NewNRGBA(image.Rect(0, 0, sw, sh))
			for y := 0; y < sh; y++ {
				for x := 0; x < sw; x++ {
					out.SetNRGBA(x, sh-1-y, img.NRGBAAt(x, y))
				}
			}
			return out
		}
		return img
	}

	// 1. Exhaustive check across all 16 (rot90 x flipH x flipV) combinations (covering all 8 D4 states twice)
	// x all 4 user operations (CW, CCW, FlipH, FlipV) with an asymmetric crop rect.
	for _, rot := range []int{0, 90, 180, 270} {
		for _, fh := range []bool{false, true} {
			for _, fv := range []bool{false, true} {
				for _, op := range []string{"CW", "CCW", "FlipH", "FlipV"} {
					recBefore := NewRecipe()
					recBefore.FlipH = fh
					recBefore.FlipV = fv
					recBefore.Crop = CropRect{Left: 0.1, Top: 0.15, Right: 0.85, Bottom: 0.9}

					recAfter := recBefore
					rotAfter := rot
					switch op {
					case "CW":
						rotAfter = (rot + 90) % 360
						recAfter.RotateCW90()
					case "CCW":
						rotAfter = (rot + 270) % 360
						recAfter.RotateCCW90()
					case "FlipH":
						recAfter.ToggleFlipH()
					case "FlipV":
						recAfter.ToggleFlipV()
					}

					imgBefore := RenderEdited(src, recBefore, rot, nil)
					want := physTransform(imgBefore, op)
					got := RenderEdited(src, recAfter, rotAfter, nil)
					if got.Bounds() != want.Bounds() {
						t.Fatalf("D4 (%d,fh=%v,fv=%v)+%s bounds mismatch: got %v want %v", rot, fh, fv, op, got.Bounds(), want.Bounds())
					}
					for y := 0; y < want.Rect.Dy(); y++ {
						for x := 0; x < want.Rect.Dx(); x++ {
							if got.NRGBAAt(x, y) != want.NRGBAAt(x, y) {
								t.Fatalf("D4 (%d,fh=%v,fv=%v)+%s pixel (%d,%d) mismatch: got %+v want %+v",
									rot, fh, fv, op, x, y, got.NRGBAAt(x, y), want.NRGBAAt(x, y))
							}
						}
					}
				}
			}
		}
	}

	// 2. Verify StraightenDeg, PerspectiveV, and PerspectiveH transform cleanly across CW, CCW, FlipH, FlipV.
	big := image.NewNRGBA(image.Rect(0, 0, 48, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 48; x++ {
			big.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 5), G: uint8(y * 5), B: uint8(240 - (x+y)*2), A: 255})
		}
	}
	warpCases := []struct {
		name       string
		roll, v, h float64
	}{
		{"roll", 9.0, 0, 0},
		{"perspV", 0, 16.0, 0},
		{"perspH", 0, 0, 16.0},
	}
	for _, wc := range warpCases {
		for _, op := range []string{"CW", "CCW", "FlipH", "FlipV"} {
			recBefore := NewRecipe()
			recBefore.StraightenDeg = wc.roll
			recBefore.PerspectiveV = wc.v
			recBefore.PerspectiveH = wc.h
			recAfter := recBefore
			rotAfter := 0
			switch op {
			case "CW":
				rotAfter = 90
				recAfter.RotateCW90()
			case "CCW":
				rotAfter = 270
				recAfter.RotateCCW90()
			case "FlipH":
				recAfter.ToggleFlipH()
			case "FlipV":
				recAfter.ToggleFlipV()
			}
			want := physTransform(RenderEdited(big, recBefore, 0, nil), op)
			got := RenderEdited(big, recAfter, rotAfter, nil)
			maxDiff := 0
			for y := 4; y < 44; y++ {
				for x := 4; x < 44; x++ {
					a, b := got.NRGBAAt(x, y), want.NRGBAAt(x, y)
					d := max(absInt(int(a.R)-int(b.R)), max(absInt(int(a.G)-int(b.G)), absInt(int(a.B)-int(b.B))))
					if d > maxDiff {
						maxDiff = d
					}
				}
			}
			if maxDiff > 2 {
				t.Fatalf("warp %s + %s mismatch: maxDiff=%d/255", wc.name, op, maxDiff)
			}
		}
	}
}

func TestWhitePreservationHDRPeakAndShowClipping(t *testing.T) {
	// 1. CPU EvalGradeSRGB must keep pure white (1,1,1) == 1.0 when no boost pushes > 1.0.
	recipes := []Recipe{
		NewRecipe(),
		func() Recipe { r := NewRecipe(); r.Saturation = 25; return r }(),
		func() Recipe { r := NewRecipe(); r.Vibrance = 30; return r }(),
		func() Recipe { r := NewRecipe(); r.Contrast = 20; return r }(),
		func() Recipe { r := NewRecipe(); r.Sharpness = 40; return r }(),
	}
	for i, rec := range recipes {
		r, g, b := EvalGradeSRGB(1, 1, 1, rec)
		if r < 0.9999 || g < 0.9999 || b < 0.9999 {
			t.Fatalf("recipe %d darkened pure white (1,1,1) -> (%v,%v,%v)", i, r, g, b)
		}
	}

	// 2. GPU grade.kage keeps pure white #FFFFFF at 255 with Saturation=20, and ShowClipping flags it red.
	whiteImg := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for i := 0; i < len(whiteImg.Pix); i += 4 {
		whiteImg.Pix[i+0], whiteImg.Pix[i+1], whiteImg.Pix[i+2], whiteImg.Pix[i+3] = 255, 255, 255, 255
	}
	bmp := ui.NewBitmap(whiteImg)
	rec := NewRecipe()
	rec.Saturation = 20
	grader := NewGPUGrader()
	sh, vals, imgs := grader.PopulateShaderInputs(bmp, 16, 16, rec, 0, false, false, FullCrop())
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) { sh.Draw(p, r, shader.Options{Values: vals, Images: imgs}) })
	}, 16, 16)
	px := tt.Image().RGBAAt(8, 8)
	if px.R != 255 || px.G != 255 || px.B != 255 {
		t.Fatalf("GPU grade.kage dropped #FFFFFF to %+v under Saturation=20", px)
	}

	grader.ShowClip = true
	sh2, vals2, imgs2 := grader.PopulateShaderInputs(bmp, 16, 16, rec, 0, false, false, FullCrop())
	ttClip := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) { sh2.Draw(p, r, shader.Options{Values: vals2, Images: imgs2}) })
	}, 16, 16)
	clipPx := ttClip.Image().RGBAAt(8, 8)
	if !(clipPx.R > 230 && clipPx.G < 180 && clipPx.B < 180) {
		t.Fatalf("ShowClipping failed to mark 255 white pixel with red warning: got %+v", clipPx)
	}

	// 3. HDR peak (4, 4, 4) with Saturation=15 retains full 4.0 linear peak in RenderOutput (zero 6% loss).
	hdr := radiance.New(8, 8)
	for i := range hdr.R {
		hdr.Set(i, 4.0, 4.0, 4.0, 1.0)
	}
	recSat := NewRecipe()
	recSat.Saturation = 15
	hdrOut := RenderOutput(hdr, recSat, 0, nil).(*radiance.Image)
	r, g, b, _ := hdrOut.Straight(4*8 + 4)
	if math.Abs(r-4.0) > 0.01 || math.Abs(g-4.0) > 0.01 || math.Abs(b-4.0) > 0.01 {
		t.Fatalf("HDR peak lost brightness under Saturation=15: got (%.4f,%.4f,%.4f), want 4.0", r, g, b)
	}

	// 4. SDR-proxy HDR mode (HDRInput=true, FloatMode=0) with Exposure-only edit matches CPU exposure exactly.
	hdrGrader := NewGPUGrader()
	hdrGrader.HDRInput = true
	recExp := NewRecipe()
	recExp.Exposure = -1.0
	pqBmp := ui.NewBitmap(hdr.PQProxy())
	shH, valsH, imgsH := hdrGrader.PopulateShaderInputs(pqBmp, 8, 8, recExp, 0, false, false, FullCrop())
	ttH := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) { shH.Draw(p, r, shader.Options{Values: valsH, Images: imgsH}) })
	}, 8, 8)
	gotH := ttH.Image().RGBAAt(4, 4)
	wantSDR, _, _ := radiance.SDR(2.0, 2.0, 2.0)
	if math.Abs(float64(gotH.R)-wantSDR*255) > 2 {
		t.Fatalf("SDR-proxy HDR Exposure-only mismatch: got %d want %.1f", gotH.R, wantSDR*255)
	}
}

func TestGainMapGPUShadersRespectBasePrimaries(t *testing.T) {
	// Pure primary red base image (255, 0, 0) + identity gain map (log2Gain = 0).
	base := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	gmImg := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for i := 0; i < len(base.Pix); i += 4 {
		base.Pix[i+0], base.Pix[i+1], base.Pix[i+2], base.Pix[i+3] = 255, 0, 0, 255
		gmImg.Pix[i+0], gmImg.Pix[i+1], gmImg.Pix[i+2], gmImg.Pix[i+3] = 128, 128, 128, 255
	}
	baseBmp := ui.NewBitmap(base)
	gmBmp := ui.NewBitmap(gmImg)

	renderBoth := func(basePrim, mathPrim uint16) (gradePx, presentPx color.RGBA) {
		spec := &decoder.GainMapSpec{
			Bitmap:        gmBmp,
			BasePrimaries: basePrim,
			MathPrimaries: mathPrim,
			GammaInv:      [3]float32{1, 1, 1},
		}
		g := NewGPUGrader()
		g.FloatMode = 3 // SDR proof of linear light
		g.GainMap = spec

		rec := NewRecipe()
		shG, valsG, imgsG := g.PopulateShaderInputs(baseBmp, 16, 16, rec, 0, false, false, FullCrop())
		ttG := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) { shG.Draw(p, r, shader.Options{Values: valsG, Images: imgsG}) })
		}, 16, 16)

		shP, valsP, imgsP := g.PopulateHDRPresentInputs(baseBmp, 0, false, false, false, false, FullCrop())
		ttP := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) { shP.Draw(p, r, shader.Options{Values: valsP, Images: imgsP}) })
		}, 16, 16)
		return ttG.Image().RGBAAt(8, 8), ttP.Image().RGBAAt(8, 8)
	}

	// Display P3 base (12) in Display P3 math space (12) -> red linear light is (1.2247, -0.042, -0.020) in sRGB!
	// Whereas sRGB base (1) in Display P3 math space (12) -> red linear light is (1.0, 0, 0) in sRGB.
	p3G, p3P := renderBoth(12, 12)
	srgbG, srgbP := renderBoth(1, 12)
	if absInt(int(p3G.R)-int(p3P.R)) > 1 || absInt(int(srgbG.R)-int(srgbP.R)) > 1 {
		t.Fatalf("grade vs hdr_present GainMap mismatch: P3=(%v,%v) sRGB=(%v,%v)", p3G, p3P, srgbG, srgbP)
	}
	// Under Reinhard proof: P3 red (1.2247/(1+0.2126*1.2247)=0.9717 -> sRGB ~252) > sRGB red (1/(1+0.2126)=0.8247 -> sRGB ~234).
	if int(p3G.R) <= int(srgbG.R)+10 {
		t.Fatalf("expected P3 BasePrimaries red (%d) > sRGB BasePrimaries red (%d) by >10", p3G.R, srgbG.R)
	}
}

func TestHDRToSDRExportStripsWideGamutAndPQICC(t *testing.T) {
	hdr := radiance.New(16, 16)
	for i := range hdr.R {
		hdr.Set(i, 2.0, 1.0, 0.5, 1.0)
	}
	fakeICC := make([]byte, 140)
	copy(fakeICC[16:20], "RGB ")
	copy(fakeICC[20:24], "XYZ ")
	copy(fakeICC[36:40], "acsp")
	binary.BigEndian.PutUint32(fakeICC[0:4], uint32(len(fakeICC)))
	meta := SourceMetadata{
		EXIF: makeMinimalTIFF(1, true),
		XMP:  []byte(`<x:xmpmeta>hdr-test</x:xmpmeta>`),
		ICC:  fakeICC,
	}

	for _, ext := range []string{".jpg", ".webp", ".tif", ".png"} {
		out, err := EncodeWithOptions(hdr, ext, ExportOptions{
			Quality:          92,
			PreserveMetadata: true,
			Metadata:         meta,
		})
		if err != nil {
			t.Fatalf("EncodeWithOptions(hdr, %s) failed: %v", ext, err)
		}
		got := ExtractMetadata(out)
		if len(got.ICC) != 0 {
			t.Fatalf("HDR export to %s leaked source ICC (%d bytes)", ext, len(got.ICC))
		}
		if ext == ".jpg" || ext == ".webp" || ext == ".png" {
			if len(got.EXIF) == 0 {
				t.Fatalf("HDR export to %s unexpectedly dropped EXIF", ext)
			}
		}
	}
}

func TestNegativeScRGBWideGamutPreservedInDownscaleAndGrading(t *testing.T) {
	hdr := radiance.New(32, 32)
	// Saturated Display P3 / BT.2020 green in linear scRGB (negative R and B).
	for i := range hdr.R {
		hdr.Set(i, -0.35, 1.10, -0.08, 1.0)
	}

	// 1. HDR grading (Saturation=+5) must preserve negative scRGB wide-gamut primaries.
	recGrade := NewRecipe()
	recGrade.Saturation = 5
	graded := RenderOutput(hdr, recGrade, 0, nil).(*radiance.Image)
	r, g, b, _ := graded.Straight(16*32 + 16)
	if r >= -0.15 || g < 1.0 || b >= -0.02 {
		t.Fatalf("HDR grading crushed negative scRGB primaries: got (%.4f, %.4f, %.4f)", r, g, b)
	}

	// 2. 2x and 4x HDR downscaling must preserve negative scRGB primaries.
	for _, target := range []int{16, 8} {
		recDown := NewRecipe()
		recDown.ResizeW = target
		recDown.ResizeH = target
		down := RenderOutput(hdr, recDown, 0, nil).(*radiance.Image)
		dr, dg, db, _ := down.Straight((target/2)*target + target/2)
		if dr >= -0.30 || dg < 1.05 || db >= -0.06 {
			t.Fatalf("HDR %dx%d downscale clipped negative scRGB: got (%.4f, %.4f, %.4f)", target, target, dr, dg, db)
		}
	}
}

func TestExportResamplingRotationSwapDownscaleAndSpatialDetail(t *testing.T) {
	// 1. Rotated 90 deg non-uniform downscale: 400x40 image with 2px alternating vertical stripes along X (400px axis).
	// Rotate 90 CW -> 40x400 (stripes become horizontal), then resize to 40x50 (8x downscale along oriented Y = source X!).
	// If scaleX/scaleY aren't swapped on 90 deg rotation, source X gets scale=1.0 -> severe aliasing (0 or 255 instead of ~128).
	src := image.NewNRGBA(image.Rect(0, 0, 400, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 400; x++ {
			v := uint8(0)
			if (x/2)%2 == 0 {
				v = 255
			}
			src.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}
	rec := NewRecipe()
	rec.ResizeW = 40
	rec.ResizeH = 50
	out := RenderEdited(src, rec, 90, nil)
	if out.Bounds().Dx() != 40 || out.Bounds().Dy() != 50 {
		t.Fatalf("unexpected rotated resize bounds %v", out.Bounds())
	}
	for y := 5; y < 45; y++ {
		px := out.NRGBAAt(20, y)
		if px.R < 90 || px.R > 165 {
			t.Fatalf("90-deg rotated downscale aliased at y=%d: got %d, want ~128", y, px.R)
		}
	}

	// 2. 16-bit 50% (2x) and 4x downscale of alternating 1px stripes averages cleanly instead of 2x2 bilinear aliasing.
	src16 := image.NewNRGBA64(image.Rect(0, 0, 64, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 64; x++ {
			v := uint16(0)
			if x%2 == 0 {
				v = 65535
			}
			src16.SetNRGBA64(x, y, color.NRGBA64{R: v, G: v, B: v, A: 65535})
		}
	}
	rec16 := NewRecipe()
	rec16.ResizeW = 16
	rec16.ResizeH = 4
	out16 := RenderOutput(src16, rec16, 0, nil).(*image.NRGBA64)
	px16 := out16.NRGBA64At(8, 2)
	if px16.R < 26000 || px16.R > 39500 {
		t.Fatalf("16-bit 4x downscale aliased: got %d, want ~32768", px16.R)
	}

	// 3. Downscale + Sharpness/Clarity on flat-average alternating 1px stripes must stay uniform gray (no scale-mismatch halo!).
	recSharp := NewRecipe()
	recSharp.ResizeW = 20
	recSharp.ResizeH = 20
	recSharp.Sharpness = 75
	recSharp.Clarity = 30
	checker := image.NewNRGBA(image.Rect(0, 0, 80, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 80; x++ {
			v := uint8(40)
			if (x+y)%2 == 0 {
				v = 200
			}
			checker.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}
	sharpDown := RenderEdited(checker, recSharp, 0, nil)
	for y := 3; y < 17; y++ {
		for x := 3; x < 17; x++ {
			v := sharpDown.NRGBAAt(x, y).R
			if v < 110 || v > 130 {
				t.Fatalf("downscale+sharpness produced scale-mismatch halo at (%d,%d): got %d, want ~120", x, y, v)
			}
		}
	}
}

func TestHDRMosaicCrystalAndBlurRadiusParity(t *testing.T) {
	makeHDRChecker := func() *radiance.Image {
		im := radiance.New(96, 96)
		for y := 0; y < 96; y++ {
			for x := 0; x < 96; x++ {
				if ((x/4)+(y/4))%2 == 0 {
					im.Set(y*96+x, 3.5, 0.5, 0.2, 1.0)
				} else {
					im.Set(y*96+x, 0.2, 0.8, 3.0, 1.0)
				}
			}
		}
		return im
	}

	// Crystal vs Pixelate on HDR must produce distinct outputs AND preserve >1.0 HDR headroom.
	crysAnn := Annotation{
		Kind: AnnotateMosaic, MosaicShape: MosaicShapeRect, MosaicMode: MosaicCrystal,
		X0: 0.1, Y0: 0.1, X1: 0.9, Y1: 0.9, Width: 0.014,
	}
	pixAnn := crysAnn
	pixAnn.MosaicMode = MosaicPixelate
	crysOut := RenderOutput(makeHDRChecker(), NewRecipe(), 0, []Annotation{crysAnn}).(*radiance.Image)
	pixOut := RenderOutput(makeHDRChecker(), NewRecipe(), 0, []Annotation{pixAnn}).(*radiance.Image)

	diffs := 0
	maxVal := 0.0
	for y := 20; y < 76; y++ {
		for x := 20; x < 76; x++ {
			r1, g1, b1, _ := crysOut.Straight(y*96 + x)
			r2, g2, b2, _ := pixOut.Straight(y*96 + x)
			maxVal = max(maxVal, max(r1, max(g1, b1)))
			if math.Abs(r1-r2)+math.Abs(g1-g2)+math.Abs(b1-b2) > 0.12 {
				diffs++
			}
		}
	}
	if diffs < 100 {
		t.Fatalf("HDR MosaicCrystal did not differ from MosaicPixelate (diffs=%d)", diffs)
	}
	if maxVal < 1.5 {
		t.Fatalf("HDR MosaicCrystal crushed >1.0 HDR headroom (maxVal=%.3f)", maxVal)
	}

	// Brush mosaic on HDR with many stroke points must only modify along the stroke.
	pts := make([][2]float64, 120)
	for i := range pts {
		t := float64(i) / float64(len(pts)-1)
		pts[i] = [2]float64{0.2 + 0.6*t, 0.5}
	}
	brushAnn := Annotation{
		Kind: AnnotateMosaic, MosaicShape: MosaicShapeBrush, MosaicMode: MosaicBlur,
		Width: 0.012, Points: pts,
	}
	origHDR := makeHDRChecker()
	brushOut := RenderOutput(origHDR, NewRecipe(), 0, []Annotation{brushAnn}).(*radiance.Image)
	r0, g0, b0, _ := origHDR.Straight(5*96 + 5)
	r1, g1, b1, _ := brushOut.Straight(5*96 + 5)
	if math.Abs(r0-r1) > 1e-6 || math.Abs(g0-g1) > 1e-6 || math.Abs(b0-b1) > 1e-6 {
		t.Fatalf("HDR brush mosaic leaked to untouched pixel (5,5)")
	}

	// Verify HDR MosaicBlur radius matches SDR (rPass = max(rad/2, 2), NOT full rad):
	// On a step edge at x=48 with Width=0.018 (rad ~ 30px, rPass=15px), pixel 20px away from the edge
	// is still visibly near-edge-blended while 45px away remains unblurred.
	stepHDR := radiance.New(96, 32)
	stepSDR := image.NewNRGBA(image.Rect(0, 0, 96, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 96; x++ {
			if x >= 48 {
				stepHDR.Set(y*96+x, 1.0, 1.0, 1.0, 1.0)
				stepSDR.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
			} else {
				stepHDR.Set(y*96+x, 0.0, 0.0, 0.0, 1.0)
				stepSDR.SetNRGBA(x, y, color.NRGBA{0, 0, 0, 255})
			}
		}
	}
	blurAnn := Annotation{
		Kind: AnnotateMosaic, MosaicShape: MosaicShapeRect, MosaicMode: MosaicBlur,
		X0: 0.0, Y0: 0.0, X1: 1.0, Y1: 1.0, Width: 0.025,
	}
	hdrBlurred := RenderOutput(stepHDR, NewRecipe(), 0, []Annotation{blurAnn}).(*radiance.Image)
	sdrBlurred := RenderEdited(stepSDR, NewRecipe(), 0, []Annotation{blurAnn})
	// Compare normalized brightness at x=48+5 vs SDR (in linear vs sRGB: HDR linear ~0.5+d matches SDR linear-approx).
	hr, _, _, _ := hdrBlurred.Straight(16*96 + 53)
	sr := float64(sdrBlurred.NRGBAAt(53, 16).R) / 255.0
	if math.Abs(hr-sr) > 0.08 {
		t.Fatalf("HDR blur radius drifted from SDR at x=53: HDR=%.3f SDR=%.3f", hr, sr)
	}
}

func TestGiantImageMipShrinkUsesBmpSize(t *testing.T) {
	// A 1080x35000 logical image backed by a 64x128 mipmap drawn into a 64x64 rect has
	// bmp shrink = 128/64 = 2.0 (<= 16.0), even though logical rawH/physH = 35000/64 = 546 (> 16.0).
	// Verify DrawBitmap renders cleanly without panicking and respects mip dimensions.
	mip := image.NewNRGBA(image.Rect(0, 0, 64, 128))
	for y := 0; y < 128; y++ {
		for x := 0; x < 64; x++ {
			v := uint8(30)
			if y >= 64 {
				v = 220
			}
			mip.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}
	bmp := ui.NewBitmap(mip)
	g := NewGPUGrader()
	PrecompilePresentShader()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			g.DrawBitmap(p, r, bmp, 1080, 35000, NewRecipe(), 0, false, false, false)
		})
	}, 64, 64)
	img := tt.Image()
	if img.RGBAAt(32, 10).R > 50 || img.RGBAAt(32, 54).R < 200 {
		t.Fatalf("unexpected giant-image mip draw result: top=%d bottom=%d", img.RGBAAt(32, 10).R, img.RGBAAt(32, 54).R)
	}
}

func TestSoftwareFallbackSharpnessClarityAndCroppedVignette(t *testing.T) {
	// Uniform mid-gray image: crop to left half [0..0.5] with strong negative vignette.
	// Crop center is at x = 16 (u=0.25 of full 64px), while crop right edge is at x = 31 (u=0.5 of full 64px).
	src := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 160, G: 160, B: 160, A: 255})
		}
	}
	g := NewGPUGrader()
	g.SoftwarePreviewSrc = src

	rec := NewRecipe()
	rec.Vignette = -45
	leftHalf := CropRect{Left: 0.0, Top: 0.0, Right: 0.5, Bottom: 1.0}
	bmpLeft := g.ensureSoftwareGradedBitmap(rec, leftHalf, 0)
	if bmpLeft == nil {
		t.Fatal("ensureSoftwareGradedBitmap returned nil")
	}

	// Render bmpLeft into Tester to read pixels and confirm crop center (x=16,y=32) is brighter than crop edge (x=31,y=2).
	ttLeft := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) { p.Image(bmpLeft, r, ui.FillBox) })
	}, 64, 64)
	imgLeft := ttLeft.Image()
	centerV := imgLeft.RGBAAt(16, 32).R
	cropCornerV := imgLeft.RGBAAt(31, 2).R
	if !(centerV > cropCornerV+25) {
		t.Fatalf("expected crop-space vignette center (%d) brighter than crop corner (%d)", centerV, cropCornerV)
	}

	// Changing crop must invalidate the software vignette cache contents (reusing GPU bitmap via Update is allowed).
	bmpFull := g.ensureSoftwareGradedBitmap(rec, FullCrop(), 0)
	if bmpFull == nil {
		t.Fatal("ensureSoftwareGradedBitmap(FullCrop) returned nil")
	}
	ttFull := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) { p.Image(bmpFull, r, ui.FillBox) })
	}, 64, 64)
	imgFull := ttFull.Image()
	if !(imgFull.RGBAAt(31, 2).R > cropCornerV+25) {
		t.Fatalf("expected FullCrop() top-mid (%d) much brighter than leftHalf crop edge (%d)", imgFull.RGBAAt(31, 2).R, cropCornerV)
	}

	// Sharpness & Clarity must visibly affect a high-contrast step edge in software fallback.
	edge := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			v := uint8(80)
			if x >= 16 {
				v = 180
			}
			edge.SetNRGBA(x, y, color.NRGBA{R: v, G: v, B: v, A: 255})
		}
	}
	g.SoftwarePreviewSrc = edge
	recEdge := NewRecipe()
	recEdge.Sharpness = 90
	recEdge.Clarity = 40
	bmpEdge := g.ensureSoftwareGradedBitmap(recEdge, FullCrop(), 0)
	ttE := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) { p.Image(bmpEdge, r, ui.FillBox) })
	}, 32, 32)
	edgeOut := ttE.Image()
	if edgeOut.RGBAAt(16, 16).R <= 185 || edgeOut.RGBAAt(15, 16).R >= 75 {
		t.Fatalf("software fallback Sharpness/Clarity did not enhance step edge: left=%d right=%d",
			edgeOut.RGBAAt(15, 16).R, edgeOut.RGBAAt(16, 16).R)
	}
}

func TestHighDepthAnnotationsUntouchedBitExactAndBatching(t *testing.T) {
	// 16-bit image with non-8-bit values and partial alpha: untouched pixels must remain 100% bit-exact!
	src := image.NewNRGBA64(image.Rect(0, 0, 64, 64))
	wantUntouched := color.NRGBA64{R: 12345, G: 23456, B: 34567, A: 45678}
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			src.SetNRGBA64(x, y, wantUntouched)
		}
	}
	anns := []Annotation{
		{Kind: AnnotateRect, X0: 0.05, Y0: 0.05, X1: 0.35, Y1: 0.35, Color: color.NRGBA{255, 0, 0, 255}, Width: 0.04, FillMode: ShapeFillSolid},
		{Kind: AnnotateArrow, X0: 0.10, Y0: 0.10, X1: 0.30, Y1: 0.30, Color: color.NRGBA{0, 255, 0, 255}, Width: 0.03},
	}
	out := RenderOutput(src, NewRecipe(), 0, anns).(*image.NRGBA64)
	if got := out.NRGBA64At(55, 55); got != wantUntouched {
		t.Fatalf("untouched 16-bit pixel lost precision: got %+v, want %+v", got, wantUntouched)
	}
	if drawn := out.NRGBA64At(12, 12); drawn == wantUntouched {
		t.Fatalf("expected batched annotation to paint pixel (12,12), still untouched %+v", drawn)
	}
}

func TestToNRGBAFastPathsAndWebPHuffmanLengthLimiter(t *testing.T) {
	// 1. toNRGBA fast paths for *radiance.Image, *image.NRGBA64, *image.RGBA64, *image.Gray16.
	n64 := image.NewNRGBA64(image.Rect(0, 0, 4, 2))
	n64.SetNRGBA64(1, 1, color.NRGBA64{R: 257 * 100, G: 257 * 150, B: 257 * 200, A: 257 * 250})
	if px := toNRGBA(n64).NRGBAAt(1, 1); px != (color.NRGBA{100, 150, 200, 250}) {
		t.Fatalf("toNRGBA(*NRGBA64) = %+v, want {100 150 200 250}", px)
	}
	r64 := image.NewRGBA64(image.Rect(0, 0, 4, 2))
	r64.SetRGBA64(1, 1, color.RGBA64{R: 16384, G: 32768, B: 8192, A: 32768})
	if px := toNRGBA(r64).NRGBAAt(1, 1); absInt(int(px.R)-128) > 1 || px.G != 255 || absInt(int(px.B)-64) > 1 || absInt(int(px.A)-128) > 1 {
		t.Fatalf("toNRGBA(*RGBA64) = %+v, want ~{128 255 64 128}", px)
	}
	g16 := image.NewGray16(image.Rect(0, 0, 2, 2))
	g16.SetGray16(0, 0, color.Gray16{Y: 257 * 77})
	if px := toNRGBA(g16).NRGBAAt(0, 0); px != (color.NRGBA{77, 77, 77, 255}) {
		t.Fatalf("toNRGBA(*Gray16) = %+v, want {77 77 77 255}", px)
	}

	// 2. Huffman length limiter on a Fibonacci distribution that overflows maxBits=7:
	// highest-frequency symbol MUST keep shortest code length (1 bit), and Kraft sum must be exact.
	freqs := make([]int, 16)
	a, b := 1, 1
	for i := 0; i < 16; i++ {
		freqs[i] = a
		a, b = b, a+b
	}
	const maxBits = 7
	lens := computeLengthLimitedHuffman(freqs, maxBits)
	var kraft uint64
	for sym, l := range lens {
		if l == 0 || l > maxBits {
			t.Fatalf("symbol %d got invalid length %d (max %d)", sym, l, maxBits)
		}
		kraft += uint64(1) << (maxBits - l)
	}
	if kraft != uint64(1)<<maxBits {
		t.Fatalf("Kraft sum = %d, want %d", kraft, uint64(1)<<maxBits)
	}
	if lens[15] != 1 {
		t.Fatalf("highest-frequency symbol got length %d, want 1 (inverted length-limiter regression!)", lens[15])
	}

	// 3. Large parallel WebP lossless round-trip (512x256 with alpha + gradients + flat stripes).
	big := image.NewNRGBA(image.Rect(0, 0, 512, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 512; x++ {
			if y < 64 {
				big.SetNRGBA(x, y, color.NRGBA{R: 40, G: 80, B: 120, A: 255})
			} else {
				big.SetNRGBA(x, y, color.NRGBA{
					R: uint8((x*3 + y*5) & 0xFF),
					G: uint8((x*7 ^ y*11) & 0xFF),
					B: uint8((x + y*2) & 0xFF),
					A: uint8(128 + (x+y)%128),
				})
			}
		}
	}
	enc, err := EncodeWebPLossless(big)
	if err != nil {
		t.Fatalf("EncodeWebPLossless(512x256) failed: %v", err)
	}
	dec, err := webp.Decode(bytes.NewReader(enc))
	if err != nil {
		t.Fatalf("webp.Decode(512x256) failed: %v", err)
	}
	got := toNRGBA(dec)
	if !bytes.Equal(got.Pix, big.Pix) {
		t.Fatal("512x256 parallel lossless WebP round-trip pixel mismatch")
	}
}
