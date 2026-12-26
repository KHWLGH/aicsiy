package editor

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"aicsiy/internal/imgmeta"
	"aicsiy/internal/radiance"

	"github.com/gen2brain/gav1d/avif"
	"github.com/gen2brain/h265/heic"
	"golang.org/x/image/tiff"
	"golang.org/x/image/webp"
)

// encodeSyntheticBaselineJPEG crafts a spec-compliant Baseline SOF0 JPEG with arbitrary
// luma sampling factors (hY, vY in 1..2), optional DRI restart interval, asymmetric DQT
// tables (so DQT transposition is strictly verified!), and optional extra APP/COM segments.
func encodeSyntheticBaselineJPEG(t *testing.T, w, h, hY, vY, dri int) []byte {
	t.Helper()
	mcuW, mcuH := hY*8, vY*8
	if w%mcuW != 0 || h%mcuH != 0 {
		t.Fatalf("synthetic baseline jpeg requires MCU-aligned dims, got %dx%d for mcu %dx%d", w, h, mcuW, mcuH)
	}
	mcuCols, mcuRows := w/mcuW, h/mcuH
	totalMCUs := mcuCols * mcuRows

	// Deliberately asymmetric quantization tables so any missing DQT transpose fails pixel parity!
	var qY, qC [64]byte
	for v := 0; v < 8; v++ {
		for u := 0; u < 8; u++ {
			qY[v*8+u] = byte(4 + u*3 + v*7)
			qC[v*8+u] = byte(6 + u*5 + v*2)
		}
	}

	// Build asymmetric deterministic DCT blocks for Y, Cb, Cr.
	type comp struct {
		id     byte
		h, v   int
		tq     byte
		bw, bh int
		blocks [][64]int16
	}
	comps := []comp{
		{id: 1, h: hY, v: vY, tq: 0, bw: mcuCols * hY, bh: mcuRows * vY},
		{id: 2, h: 1, v: 1, tq: 1, bw: mcuCols, bh: mcuRows},
		{id: 3, h: 1, v: 1, tq: 1, bw: mcuCols, bh: mcuRows},
	}
	for ci := range comps {
		c := &comps[ci]
		c.blocks = make([][64]int16, c.bw*c.bh)
		for by := 0; by < c.bh; by++ {
			for bx := 0; bx < c.bw; bx++ {
				b := &c.blocks[by*c.bw+bx]
				// Vary DC and multiple asymmetric AC frequencies (odd u, odd v, mixed) across blocks
				b[0] = int16(((bx*17 + by*29 + ci*31) % 60) - 30)
				b[1] = int16(((bx*5 - by*3 + ci*7) % 15) - 7)   // (u=1,v=0) odd u
				b[8] = int16(((by*7 - bx*2 + ci*5) % 15) - 7)   // (u=0,v=1) odd v
				b[9] = int16(((bx*3 + by*11 + ci*2) % 11) - 5)  // (u=1,v=1) odd u+v even
				b[2] = int16(((bx + by*2 + ci) % 9) - 4)        // (u=2,v=0) even u
				b[16] = int16(((by*3 - bx + ci) % 9) - 4)       // (u=0,v=2) even v
				b[10] = int16(((bx*2 + by + ci*3) % 7) - 3)     // (u=2,v=1)
				b[17] = int16(((bx - by*4 + ci*2) % 7) - 3)     // (u=1,v=2)
				b[27] = int16(((bx + by + ci) % 5) - 2)         // (u=3,v=3)
			}
		}
	}

	// Count Huffman frequencies respecting DRI resets.
	var dcFreqs [2][256]int
	var acFreqs [2][256]int
	var prevDC [3]int16
	mcuDone := 0
	for my := 0; my < mcuRows; my++ {
		for mx := 0; mx < mcuCols; mx++ {
			for ci, c := range comps {
				cls := 0
				if ci > 0 {
					cls = 1
				}
				for vy := 0; vy < c.v; vy++ {
					for hx := 0; hx < c.h; hx++ {
						blk := &c.blocks[(my*c.v+vy)*c.bw+(mx*c.h+hx)]
						diff := int(blk[0]) - int(prevDC[ci])
						prevDC[ci] = blk[0]
						dcCat, _ := jpegEncodeCategory(diff)
						dcFreqs[cls][dcCat]++
						zeroRun := 0
						for k := 1; k < 64; k++ {
							v := int(blk[jpegUnzig[k]])
							if v == 0 {
								zeroRun++
								continue
							}
							for zeroRun >= 16 {
								acFreqs[cls][0xF0]++
								zeroRun -= 16
							}
							acCat, _ := jpegEncodeCategory(v)
							acFreqs[cls][byte(zeroRun<<4)|acCat]++
							zeroRun = 0
						}
						if zeroRun > 0 {
							acFreqs[cls][0x00]++
						}
					}
				}
			}
			mcuDone++
			if dri > 0 && mcuDone%dri == 0 && mcuDone < totalMCUs {
				prevDC = [3]int16{}
			}
		}
	}
	var encDC, encAC [2]jpegEncHuffTable
	for cls := 0; cls < 2; cls++ {
		encDC[cls] = buildJPEGEncHuffTable(dcFreqs[cls])
		encAC[cls] = buildJPEGEncHuffTable(acFreqs[cls])
	}

	var out bytes.Buffer
	out.Write([]byte{0xFF, 0xD8})
	writeSeg := func(m byte, p []byte) {
		l := uint16(2 + len(p))
		out.Write([]byte{0xFF, m, byte(l >> 8), byte(l)})
		out.Write(p)
	}
	// APP0 JFIF
	writeSeg(0xE0, []byte{'J', 'F', 'I', 'F', 0, 1, 1, 0, 0, 1, 0, 1, 0, 0})
	// DQT 0 and 1
	for tq, qt := range [2][64]byte{qY, qC} {
		var p [65]byte
		p[0] = byte(tq)
		for k := 0; k < 64; k++ {
			p[1+k] = qt[jpegUnzig[k]]
		}
		writeSeg(0xDB, p[:])
	}
	// SOF0
	sof := make([]byte, 6+len(comps)*3)
	sof[0] = 8
	binary.BigEndian.PutUint16(sof[1:3], uint16(h))
	binary.BigEndian.PutUint16(sof[3:5], uint16(w))
	sof[5] = byte(len(comps))
	for i, c := range comps {
		sof[6+i*3] = c.id
		sof[6+i*3+1] = byte(c.h<<4 | c.v)
		sof[6+i*3+2] = c.tq
	}
	writeSeg(0xC0, sof)
	// Optional DRI
	if dri > 0 {
		var d [2]byte
		binary.BigEndian.PutUint16(d[:], uint16(dri))
		writeSeg(0xDD, d[:])
	}
	// DHT
	for cls := 0; cls < 2; cls++ {
		pDC := append([]byte{byte(cls)}, encDC[cls].bits[:]...)
		pDC = append(pDC, encDC[cls].vals...)
		writeSeg(0xC4, pDC)
		pAC := append([]byte{0x10 | byte(cls)}, encAC[cls].bits[:]...)
		pAC = append(pAC, encAC[cls].vals...)
		writeSeg(0xC4, pAC)
	}
	// SOS
	sos := []byte{3, 1, 0x00, 2, 0x11, 3, 0x11, 0, 63, 0}
	writeSeg(0xDA, sos)

	var bw jpegBitWriter
	prevDC = [3]int16{}
	mcuDone = 0
	rstIdx := 0
	for my := 0; my < mcuRows; my++ {
		for mx := 0; mx < mcuCols; mx++ {
			for ci, c := range comps {
				cls := 0
				if ci > 0 {
					cls = 1
				}
				dcTab, acTab := &encDC[cls], &encAC[cls]
				for vy := 0; vy < c.v; vy++ {
					for hx := 0; hx < c.h; hx++ {
						blk := &c.blocks[(my*c.v+vy)*c.bw+(mx*c.h+hx)]
						diff := int(blk[0]) - int(prevDC[ci])
						prevDC[ci] = blk[0]
						dcCat, dcBits := jpegEncodeCategory(diff)
						bw.writeBits(uint32(dcTab.code[dcCat]), dcTab.codeLen[dcCat])
						if dcCat > 0 {
							bw.writeBits(dcBits, dcCat)
						}
						zeroRun := 0
						for k := 1; k < 64; k++ {
							v := int(blk[jpegUnzig[k]])
							if v == 0 {
								zeroRun++
								continue
							}
							for zeroRun >= 16 {
								bw.writeBits(uint32(acTab.code[0xF0]), acTab.codeLen[0xF0])
								zeroRun -= 16
							}
							acCat, acBits := jpegEncodeCategory(v)
							sym := byte(zeroRun<<4) | acCat
							bw.writeBits(uint32(acTab.code[sym]), acTab.codeLen[sym])
							bw.writeBits(acBits, acCat)
							zeroRun = 0
						}
						if zeroRun > 0 {
							bw.writeBits(uint32(acTab.code[0x00]), acTab.codeLen[0x00])
						}
					}
				}
			}
			mcuDone++
			if dri > 0 && mcuDone%dri == 0 && mcuDone < totalMCUs {
				bw.flush()
				bw.buf = append(bw.buf, 0xFF, byte(0xD0+(rstIdx&7)))
				rstIdx++
				prevDC = [3]int16{}
			}
		}
	}
	bw.flush()
	out.Write(bw.buf)
	out.Write([]byte{0xFF, 0xD9})
	return out.Bytes()
}

func applySpatialD4NRGBA(src *image.NRGBA, orient int) *image.NRGBA {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := sw, sh
	if orient >= 5 {
		dw, dh = sh, sw
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for dy := 0; dy < dh; dy++ {
		for dx := 0; dx < dw; dx++ {
			var sx, sy int
			switch orient {
			case 1:
				sx, sy = dx, dy
			case 2:
				sx, sy = sw-1-dx, dy
			case 3:
				sx, sy = sw-1-dx, sh-1-dy
			case 4:
				sx, sy = dx, sh-1-dy
			case 5:
				sx, sy = dy, dx
			case 6:
				sx, sy = dy, sh-1-dx
			case 7:
				sx, sy = sw-1-dy, sh-1-dx
			case 8:
				sx, sy = sw-1-dy, dx
			}
			dst.SetNRGBA(dx, dy, src.NRGBAAt(sx, sy))
		}
	}
	return dst
}

func assertImagesPixelEqual(t *testing.T, label string, gotImg, wantImg image.Image) {
	t.Helper()
	got := toNRGBA(gotImg)
	want := toNRGBA(wantImg)
	if got.Bounds() != want.Bounds() {
		t.Fatalf("%s: bounds mismatch got %v want %v", label, got.Bounds(), want.Bounds())
	}
	for y := 0; y < want.Bounds().Dy(); y++ {
		for x := 0; x < want.Bounds().Dx(); x++ {
			g := got.NRGBAAt(x, y)
			w := want.NRGBAAt(x, y)
			if g != w {
				t.Fatalf("%s: pixel mismatch at (%d,%d): got %+v want %+v", label, x, y, g, w)
			}
		}
	}
}

// assertJPEGIDCTEquivalent verifies decoded pixel equivalence after lossless DCT block D4 transform.
// Go's fixed-point 16-bit IDCT has ±1 LSB rounding asymmetry between row-first and col-first passes
// and sign flips, so Y/Cb/Cr/Gray planes match within <= 1 (<= 3 in RGB since ΔB = ΔY + 1.772·ΔCb),
// whereas applying the inverse DCT transform must recover 0-diff bit-identical pixels!
func assertJPEGIDCTEquivalent(t *testing.T, label string, gotImg, origImg image.Image, orient int) {
	t.Helper()
	absDiff := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	mapSrc := func(dx, dy, sw, sh int) (int, int) {
		switch orient {
		case 2:
			return sw - 1 - dx, dy
		case 3:
			return sw - 1 - dx, sh - 1 - dy
		case 4:
			return dx, sh - 1 - dy
		case 5:
			return dy, dx
		case 6:
			return dy, sh - 1 - dx
		case 7:
			return sw - 1 - dy, sh - 1 - dx
		case 8:
			return sw - 1 - dy, dx
		default:
			return dx, dy
		}
	}

	// Strict <= 1 check directly on native Y/Cb/Cr or Gray planes!
	switch g := gotImg.(type) {
	case *image.YCbCr:
		o, ok := origImg.(*image.YCbCr)
		if !ok {
			t.Fatalf("%s: expected *image.YCbCr, orig was %T", label, origImg)
		}
		sw, sh := o.Bounds().Dx(), o.Bounds().Dy()
		dw, dh := g.Bounds().Dx(), g.Bounds().Dy()
		for dy := 0; dy < dh; dy++ {
			for dx := 0; dx < dw; dx++ {
				sx, sy := mapSrc(dx, dy, sw, sh)
				giY := g.YOffset(dx, dy)
				oiY := o.YOffset(sx, sy)
				if d := absDiff(g.Y[giY], o.Y[oiY]); d > 1 {
					t.Fatalf("%s: Y diff=%d (>1) at (%d,%d): got %d want %d", label, d, dx, dy, g.Y[giY], o.Y[oiY])
				}
				giC := g.COffset(dx, dy)
				oiC := o.COffset(sx, sy)
				if d := absDiff(g.Cb[giC], o.Cb[oiC]); d > 1 {
					t.Fatalf("%s: Cb diff=%d (>1) at (%d,%d): got %d want %d", label, d, dx, dy, g.Cb[giC], o.Cb[oiC])
				}
				if d := absDiff(g.Cr[giC], o.Cr[oiC]); d > 1 {
					t.Fatalf("%s: Cr diff=%d (>1) at (%d,%d): got %d want %d", label, d, dx, dy, g.Cr[giC], o.Cr[oiC])
				}
			}
		}
	case *image.Gray:
		o, ok := origImg.(*image.Gray)
		if !ok {
			t.Fatalf("%s: expected *image.Gray, orig was %T", label, origImg)
		}
		sw, sh := o.Bounds().Dx(), o.Bounds().Dy()
		dw, dh := g.Bounds().Dx(), g.Bounds().Dy()
		for dy := 0; dy < dh; dy++ {
			for dx := 0; dx < dw; dx++ {
				sx, sy := mapSrc(dx, dy, sw, sh)
				gv := g.GrayAt(dx, dy).Y
				ov := o.GrayAt(sx, sy).Y
				if d := absDiff(gv, ov); d > 1 {
					t.Fatalf("%s: Gray diff=%d (>1) at (%d,%d): got %d want %d", label, d, dx, dy, gv, ov)
				}
			}
		}
	}

	got := toNRGBA(gotImg)
	want := applySpatialD4NRGBA(toNRGBA(origImg), orient)
	if got.Bounds() != want.Bounds() {
		t.Fatalf("%s: bounds mismatch got %v want %v", label, got.Bounds(), want.Bounds())
	}
	for y := 0; y < want.Bounds().Dy(); y++ {
		for x := 0; x < want.Bounds().Dx(); x++ {
			g := got.NRGBAAt(x, y)
			w := want.NRGBAAt(x, y)
			d := max(absDiff(g.R, w.R), max(absDiff(g.G, w.G), absDiff(g.B, w.B)))
			if d > 3 || g.A != w.A {
				t.Fatalf("%s: RGB diff=%d (>3) at (%d,%d): got %+v want %+v", label, d, x, y, g, w)
			}
		}
	}
}

func TestLosslessJPEGRotateDCTPixelExactAllModesAndD4(t *testing.T) {
	// 1. Standard Go 4:2:0 color JPEG (48x32, exact 16x16 MCU multiple)
	colorSrc := image.NewRGBA(image.Rect(0, 0, 48, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 48; x++ {
			colorSrc.SetRGBA(x, y, color.RGBA{
				R: uint8(30 + x*4),
				G: uint8(20 + y*6),
				B: uint8(220 - x*3 - y*2),
				A: 255,
			})
		}
	}
	var jpg420Buf bytes.Buffer
	if err := jpeg.Encode(&jpg420Buf, colorSrc, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}

	// 2. Standard Go Grayscale JPEG (24x16, exact 8x8 MCU multiple)
	graySrc := image.NewGray(image.Rect(0, 0, 24, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 24; x++ {
			graySrc.SetGray(x, y, color.Gray{Y: uint8((x*9 + y*13) & 0xFF)})
		}
	}
	var jpgGrayBuf bytes.Buffer
	if err := jpeg.Encode(&jpgGrayBuf, graySrc, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}

	// 3. Synthetic 4:4:4, 4:2:2, 4:4:0, and DRI=3 Baseline JPEGs with asymmetric DQT tables
	datasets := []struct {
		name string
		data []byte
	}{
		{"420_stdlib", jpg420Buf.Bytes()},
		{"gray_stdlib", jpgGrayBuf.Bytes()},
		{"444_asym_dqt", encodeSyntheticBaselineJPEG(t, 24, 16, 1, 1, 0)},
		{"422_asym_dqt", encodeSyntheticBaselineJPEG(t, 32, 16, 2, 1, 0)},
		{"440_asym_dqt", encodeSyntheticBaselineJPEG(t, 16, 32, 1, 2, 0)},
		{"420_dri_3", encodeSyntheticBaselineJPEG(t, 48, 32, 2, 2, 3)},
		{"422_dri_2", encodeSyntheticBaselineJPEG(t, 32, 24, 2, 1, 2)},
	}

	transforms := []struct {
		name           string
		rot            int
		fh, fv         bool
		invRot         int
		invFH, invFV   bool
	}{
		{"rot90", 90, false, false, 270, false, false},
		{"rot180", 180, false, false, 180, false, false},
		{"rot270", 270, false, false, 90, false, false},
		{"flipH", 0, true, false, 0, true, false},
		{"flipV", 0, false, true, 0, false, true},
		{"transpose", 90, true, false, 90, true, false},
		{"transverse", 270, true, false, 270, true, false},
	}

	for _, ds := range datasets {
		t.Run(ds.name, func(t *testing.T) {
			origDec, err := jpeg.Decode(bytes.NewReader(ds.data))
			if err != nil {
				t.Fatalf("orig jpeg.Decode failed: %v", err)
			}
			origNRGBA := toNRGBA(origDec)

			for _, tf := range transforms {
				t.Run(tf.name, func(t *testing.T) {
					rotBytes, ok := TryLosslessJPEGRotateDCT(ds.data, tf.rot, tf.fh, tf.fv, false)
					if !ok {
						t.Fatalf("TryLosslessJPEGRotateDCT(%s, %s) returned false", ds.name, tf.name)
					}
					gotDec, err := jpeg.Decode(bytes.NewReader(rotBytes))
					if err != nil {
						t.Fatalf("rotated jpeg.Decode failed: %v", err)
					}
					orient := composeEXIFOrientation(1, tf.rot, tf.fh, tf.fv)
					assertJPEGIDCTEquivalent(t, ds.name+"/"+tf.name, gotDec, origDec, orient)

					// Inverse DCT transform MUST recover 100% bit-identical 0-diff pixels (zero generation loss)!
					backBytes, ok := TryLosslessJPEGRotateDCT(rotBytes, tf.invRot, tf.invFH, tf.invFV, false)
					if !ok {
						t.Fatalf("inverse TryLosslessJPEGRotateDCT(%s, %s) returned false", ds.name, tf.name)
					}
					backDec, err := jpeg.Decode(bytes.NewReader(backBytes))
					if err != nil {
						t.Fatalf("inverse jpeg.Decode failed: %v", err)
					}
					assertImagesPixelEqual(t, ds.name+"/"+tf.name+"/inverse_exact", backDec, origNRGBA)
				})
			}

			// 4 consecutive 90° CW lossless DCT rotations must return 100% bit-identical 0-diff pixels!
			t.Run("rot90x4_zero_gen_loss", func(t *testing.T) {
				cur := ds.data
				for step := 0; step < 4; step++ {
					var ok bool
					cur, ok = TryLosslessJPEGRotateDCT(cur, 90, false, false, false)
					if !ok {
						t.Fatalf("step %d failed", step)
					}
				}
				dec4, err := jpeg.Decode(bytes.NewReader(cur))
				if err != nil {
					t.Fatalf("decode after 4x rot90 failed: %v", err)
				}
				assertImagesPixelEqual(t, ds.name+"/rot90x4", dec4, origNRGBA)
			})
		})
	}
}

func TestLosslessJPEGRotateDCTMetadataStripEXIFAndFallbacks(t *testing.T) {
	// Build a 32x16 4:2:0 JPEG with EXIF Orientation=6, XMP, IPTC, ICC, and COM.
	img := image.NewRGBA(image.Rect(0, 0, 32, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 32; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x * 7), G: uint8(y * 15), B: 180, A: 255})
		}
	}
	var rawBuf bytes.Buffer
	if err := jpeg.Encode(&rawBuf, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatal(err)
	}
	p3ICC := radiance.DisplayP3ICCBytes()
	iptc := append([]byte("Photoshop 3.0\x008BIM\x04\x04\x00\x00\x00\x00\x00\x04"), []byte("IPTC")...)
	xmp := []byte(`<x:xmpmeta><rdf:Description tiff:Orientation="6"/></x:xmpmeta>`)
	exif := makeRichTestEXIF("Nikon", 400, 6, 32, 16, 0)

	// Inject segments manually so Orientation=6 stays 6 in source JPEG (InjectMetadata resets it).
	var withMeta bytes.Buffer
	raw := rawBuf.Bytes()
	withMeta.Write(raw[:2])
	writeSeg := func(m byte, p []byte) {
		l := uint16(2 + len(p))
		withMeta.Write([]byte{0xFF, m, byte(l >> 8), byte(l)})
		withMeta.Write(p)
	}
	writeSeg(0xE1, append([]byte("Exif\x00\x00"), exif...))
	writeSeg(0xE1, append([]byte(jpegStdXMPHeader), xmp...))
	writeSeg(0xED, iptc)
	iccSeg := append([]byte("ICC_PROFILE\x00\x01\x01"), p3ICC...)
	writeSeg(0xE2, iccSeg)
	writeSeg(0xFE, []byte("comment-preserved"))
	withMeta.Write(raw[2:])
	srcJPG := withMeta.Bytes()

	// 1. TryLosslessJPEGRotate on MCU-aligned JPEG with origOrient=6 + rot90=90 -> total rot180 (orient 3),
	//    EXIF Orientation reset to 1, XMP orientation reset to 1, ICC/IPTC/COM preserved!
	rotKeep, ok := TryLosslessJPEGRotate(srcJPG, 90, false, false)
	if !ok {
		t.Fatal("TryLosslessJPEGRotate failed")
	}
	mKeep := ExtractMetadata(rotKeep)
	if gotO := readTIFFOrientationQuick(mKeep.EXIF); gotO != 1 {
		t.Fatalf("expected EXIF Orientation reset to 1 after DCT rotate, got %d", gotO)
	}
	if !bytes.Equal(mKeep.ICC, p3ICC) {
		t.Fatalf("ICC not preserved: got %d want %d", len(mKeep.ICC), len(p3ICC))
	}
	if !bytes.Equal(mKeep.IPTC, iptc) {
		t.Fatalf("IPTC not preserved")
	}
	if !bytes.Contains(mKeep.XMP, []byte(`tiff:Orientation="1"`)) {
		t.Fatalf("XMP orientation not reset: %q", mKeep.XMP)
	}
	if !bytes.Contains(rotKeep, []byte("comment-preserved")) {
		t.Fatal("COM segment not preserved when stripEXIF=false")
	}
	origDec, _ := jpeg.Decode(bytes.NewReader(srcJPG))
	gotDec, err := jpeg.Decode(bytes.NewReader(rotKeep))
	if err != nil {
		t.Fatalf("decode rotKeep failed: %v", err)
	}
	// origOrient=6 + rot90=90 -> orient 3 (180 deg) on stored pixels!
	assertJPEGIDCTEquivalent(t, "origOrient6+rot90", gotDec, origDec, 3)

	// 2. stripEXIF=true: strips EXIF/XMP/IPTC/COM, keeps ICC, pixel-exact DCT rotation!
	rotStrip, ok := TryLosslessJPEGRotateDCT(srcJPG, 90, false, false, true)
	if !ok {
		t.Fatal("TryLosslessJPEGRotateDCT(stripEXIF=true) failed")
	}
	mStrip := ExtractMetadata(rotStrip)
	if len(mStrip.EXIF) != 0 || len(mStrip.XMP) != 0 || len(mStrip.IPTC) != 0 {
		t.Fatalf("expected EXIF/XMP/IPTC stripped, got exif=%d xmp=%d iptc=%d", len(mStrip.EXIF), len(mStrip.XMP), len(mStrip.IPTC))
	}
	if !bytes.Equal(mStrip.ICC, p3ICC) {
		t.Fatalf("expected ICC retained with stripEXIF=true, got %d", len(mStrip.ICC))
	}
	if bytes.Contains(rotStrip, []byte("comment-preserved")) {
		t.Fatal("expected COM stripped when stripEXIF=true")
	}
	gotStripDec, err := jpeg.Decode(bytes.NewReader(rotStrip))
	if err != nil {
		t.Fatalf("decode rotStrip failed: %v", err)
	}
	assertJPEGIDCTEquivalent(t, "stripEXIF", gotStripDec, origDec, 3)

	// 3. Non-MCU-aligned 4:2:0 JPEG (40x30): DCT returns false, TryLosslessJPEGRotate safely falls back to EXIF!
	nonAligned := image.NewRGBA(image.Rect(0, 0, 40, 30))
	var naBuf bytes.Buffer
	_ = jpeg.Encode(&naBuf, nonAligned, &jpeg.Options{Quality: 88})
	if _, ok := TryLosslessJPEGRotateDCT(naBuf.Bytes(), 90, false, false, false); ok {
		t.Fatal("expected TryLosslessJPEGRotateDCT to reject non-MCU-aligned 40x30 4:2:0 JPEG")
	}
	if _, ok := TryLosslessJPEGRotateDCT(naBuf.Bytes(), 90, false, false, true); ok {
		t.Fatal("expected TryLosslessJPEGRotateDCT(stripEXIF=true) to return false on non-MCU-aligned JPEG")
	}
	fb, ok := TryLosslessJPEGRotate(naBuf.Bytes(), 90, false, false)
	if !ok {
		t.Fatal("expected TryLosslessJPEGRotate fallback to succeed on 40x30 JPEG")
	}
	if gotO := readTIFFOrientationQuick(ExtractMetadata(fb).EXIF); gotO != 6 {
		t.Fatalf("expected fallback EXIF Orientation=6, got %d", gotO)
	}

	// 4. Progressive JPEG (SOF2 = 0xFF 0xC2): DCT rejects, TryLosslessJPEGRotate falls back cleanly!
	prog := bytes.Clone(raw)
	sofIdx := bytes.Index(prog, []byte{0xFF, 0xC0})
	if sofIdx < 0 {
		t.Fatal("missing SOF0 in test JPEG")
	}
	prog[sofIdx+1] = 0xC2 // SOF2 progressive marker
	if _, ok := TryLosslessJPEGRotateDCT(prog, 90, false, false, false); ok {
		t.Fatal("expected TryLosslessJPEGRotateDCT to reject SOF2 progressive JPEG")
	}
	progFB, ok := TryLosslessJPEGRotate(prog, 90, false, false)
	if !ok || readTIFFOrientationQuick(ExtractMetadata(progFB).EXIF) != 6 {
		t.Fatalf("expected progressive JPEG fallback to set EXIF Orientation=6, ok=%v", ok)
	}
}

func TestUpdateEditableEXIFAllFormatsLossless(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 32; x++ {
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(40 + x*6),
				G: uint8(30 + y*8),
				B: uint8(200 - x*3),
				A: 255,
			})
		}
	}

	p3ICC := radiance.DisplayP3ICCBytes()
	xmp := []byte(`<x:xmpmeta xmlns:x="adobe:ns:meta/">keep-me-xmp</x:xmpmeta>`)
	iptc := append([]byte("Photoshop 3.0\x008BIM\x04\x04\x00\x00\x00\x00\x00\x04"), []byte("KEEP")...)
	richExif := makeRichTestEXIF("Sony", 1600, 1, 32, 24, 0)
	meta := SourceMetadata{EXIF: richExif, XMP: xmp, IPTC: iptc, ICC: p3ICC}

	edit1 := EditableEXIF{
		DateTimeOriginal: "2026:05:18 14:35:20",
		Description:      "Golden hour skyline over Tokyo Bay",
		Artist:           "Ada Lovelace",
		Copyright:        "(C) 2026 Ada Studios",
	}
	edit2 := EditableEXIF{
		DateTimeOriginal: "2027:01:02 09:00:00",
		Description:      "Updated caption",
		Artist:           "Grace Hopper",
		Copyright:        "", // clear copyright
	}

	findJPEGScan := func(b []byte) []byte {
		idx := bytes.Index(b, []byte{0xFF, 0xDA})
		if idx < 0 {
			return nil
		}
		return b[idx:]
	}
	findPNGIDAT := func(b []byte) []byte {
		pos := 8
		for pos+12 <= len(b) {
			l := int(binary.BigEndian.Uint32(b[pos : pos+4]))
			if string(b[pos+4:pos+8]) == "IDAT" {
				return b[pos : pos+12+l]
			}
			pos += 12 + l
		}
		return nil
	}
	findWebPImageChunk := func(b []byte) []byte {
		pos := 12
		for pos+8 <= len(b) {
			cc := string(b[pos : pos+4])
			sz := int(binary.LittleEndian.Uint32(b[pos+4 : pos+8]))
			if cc == "VP8 " || cc == "VP8L" {
				return b[pos+8 : pos+8+sz]
			}
			pos += 8 + sz + (sz & 1)
		}
		return nil
	}

	for _, tc := range []struct {
		name string
		ext  string
		opts ExportOptions
	}{
		{"jpeg_with_meta", ".jpg", ExportOptions{Quality: 92, PreserveMetadata: true, Metadata: meta}},
		{"jpeg_no_exif", ".jpg", ExportOptions{Quality: 92}},
		{"png_with_meta", ".png", ExportOptions{PreserveMetadata: true, Metadata: meta}},
		{"png_no_exif", ".png", ExportOptions{}},
		{"webp_lossless_with_meta", ".webp", ExportOptions{Quality: 100, PreserveMetadata: true, Metadata: meta}},
		{"webp_lossy_with_meta", ".webp", ExportOptions{Quality: 85, PreserveMetadata: true, Metadata: meta}},
		{"webp_no_exif", ".webp", ExportOptions{Quality: 85}},
		{"tiff_with_meta", ".tif", ExportOptions{PreserveMetadata: true, Metadata: meta}},
		{"tiff_no_exif", ".tif", ExportOptions{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			orig, err := EncodeWithOptions(img, tc.ext, tc.opts)
			if err != nil {
				t.Fatalf("encode %s failed: %v", tc.ext, err)
			}

			// Write to disk and test atomic UpdateEditableEXIF(path, edit1)
			dir := t.TempDir()
			p := filepath.Join(dir, "photo"+tc.ext)
			if err := os.WriteFile(p, orig, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := UpdateEditableEXIF(p, edit1); err != nil {
				t.Fatalf("UpdateEditableEXIF(%s) failed: %v", tc.name, err)
			}
			updated, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}

			// 1. Verify zero pixel re-encoding (encoded pixel chunk bytes are 100% identical!)
			switch tc.ext {
			case ".jpg":
				if !bytes.Equal(findJPEGScan(orig), findJPEGScan(updated)) {
					t.Fatal("JPEG SOS/entropy scan bytes changed!")
				}
				if _, err := jpeg.Decode(bytes.NewReader(updated)); err != nil {
					t.Fatalf("updated JPEG failed decode: %v", err)
				}
			case ".png":
				if !bytes.Equal(findPNGIDAT(orig), findPNGIDAT(updated)) {
					t.Fatal("PNG IDAT bytes changed!")
				}
				if _, err := png.Decode(bytes.NewReader(updated)); err != nil {
					t.Fatalf("updated PNG failed decode: %v", err)
				}
			case ".webp":
				if !bytes.Equal(findWebPImageChunk(orig), findWebPImageChunk(updated)) {
					t.Fatal("WebP VP8/VP8L pixel bytes changed!")
				}
				if _, err := webp.Decode(bytes.NewReader(updated)); err != nil {
					t.Fatalf("updated WebP failed decode: %v", err)
				}
			case ".tif":
				decOrig, err := tiff.Decode(bytes.NewReader(orig))
				if err != nil {
					t.Fatalf("orig TIFF decode failed: %v", err)
				}
				decUpd, err := tiff.Decode(bytes.NewReader(updated))
				if err != nil {
					t.Fatalf("updated TIFF decode failed: %v", err)
				}
				assertImagesPixelEqual(t, tc.name, decUpd, decOrig)
			}

			// 2. Verify all 4 editable fields read back cleanly!
			gotEdit := ReadEditableEXIF(updated)
			if gotEdit != edit1 {
				t.Fatalf("ReadEditableEXIF mismatch:\n got: %+v\nwant: %+v", gotEdit, edit1)
			}
			// Verify imgmeta also parses Artist, Copyright, DateTime, and preserved Make/ISO/GPS!
			fields, ok := imgmeta.ReadBytes(updated)
			if !ok {
				t.Fatalf("imgmeta.ReadBytes failed on updated %s", tc.name)
			}
			if fields.Artist != edit1.Artist || fields.Copyright != edit1.Copyright {
				t.Fatalf("imgmeta Artist/Copyright mismatch: got (%q,%q)", fields.Artist, fields.Copyright)
			}
			if fields.DateTime.Format("2006:01:02 15:04:05") != edit1.DateTimeOriginal {
				t.Fatalf("imgmeta DateTime = %q, want %q", fields.DateTime.Format("2006:01:02 15:04:05"), edit1.DateTimeOriginal)
			}
			if tc.opts.PreserveMetadata {
				if fields.Make != "Sony" || fields.ISO != 1600 || !fields.HasGPS {
					t.Fatalf("existing EXIF/GPS lost: %+v", fields)
				}
				gotMeta := ExtractMetadata(updated)
				if !bytes.Equal(gotMeta.ICC, p3ICC) {
					t.Fatalf("ICC profile lost: got %d want %d", len(gotMeta.ICC), len(p3ICC))
				}
				if !bytes.Contains(gotMeta.XMP, []byte("keep-me-xmp")) {
					t.Fatalf("XMP lost: %q", gotMeta.XMP)
				}
				if tc.ext == ".jpg" && !bytes.Equal(gotMeta.IPTC, iptc) {
					t.Fatalf("JPEG IPTC lost")
				}
			}

			// 3. Second edit (update + clear Copyright) and verify auto-detect with empty ext!
			updated2, err := UpdateEditableEXIFBytes(updated, "", edit2)
			if err != nil {
				t.Fatalf("second UpdateEditableEXIFBytes failed: %v", err)
			}
			gotEdit2 := ReadEditableEXIF(updated2)
			if gotEdit2 != edit2 {
				t.Fatalf("second edit mismatch:\n got: %+v\nwant: %+v", gotEdit2, edit2)
			}
		})
	}

	// Verify Big-Endian (MM) EXIF + non-1 Orientation preservation in JPEG!
	t.Run("jpeg_big_endian_exif_preserves_orient_and_makernote", func(t *testing.T) {
		var rawBuf bytes.Buffer
		_ = jpeg.Encode(&rawBuf, img, &jpeg.Options{Quality: 90})
		var be bytes.Buffer
		be.Write([]byte{'M', 'M', 0x00, 0x2A})
		_ = binary.Write(&be, binary.BigEndian, uint32(8))
		_ = binary.Write(&be, binary.BigEndian, uint16(3)) // Make, Orientation=6, MakerNote-like tag
		// Make (0x010F) "Canon\0" at offset 50
		_ = binary.Write(&be, binary.BigEndian, uint16(0x010F))
		_ = binary.Write(&be, binary.BigEndian, uint16(2))
		_ = binary.Write(&be, binary.BigEndian, uint32(6))
		_ = binary.Write(&be, binary.BigEndian, uint32(50))
		// Orientation (0x0112) = 6
		_ = binary.Write(&be, binary.BigEndian, uint16(0x0112))
		_ = binary.Write(&be, binary.BigEndian, uint16(3))
		_ = binary.Write(&be, binary.BigEndian, uint32(1))
		_ = binary.Write(&be, binary.BigEndian, uint16(6))
		_ = binary.Write(&be, binary.BigEndian, uint16(0))
		// Software (0x0131) "Firm\0" at offset 56
		_ = binary.Write(&be, binary.BigEndian, uint16(0x0131))
		_ = binary.Write(&be, binary.BigEndian, uint16(2))
		_ = binary.Write(&be, binary.BigEndian, uint32(5))
		_ = binary.Write(&be, binary.BigEndian, uint32(56))
		_ = binary.Write(&be, binary.BigEndian, uint32(0)) // nextIFD
		be.WriteString("Canon\x00Firm\x00\x00")

		var src bytes.Buffer
		raw := rawBuf.Bytes()
		src.Write(raw[:2])
		app1 := append([]byte("Exif\x00\x00"), be.Bytes()...)
		l := uint16(2 + len(app1))
		src.Write([]byte{0xFF, 0xE1, byte(l >> 8), byte(l)})
		src.Write(app1)
		src.Write(raw[2:])

		upd, err := UpdateEditableEXIFBytes(src.Bytes(), ".jpg", edit1)
		if err != nil {
			t.Fatalf("Big-Endian EXIF edit failed: %v", err)
		}
		if got := ReadEditableEXIF(upd); got != edit1 {
			t.Fatalf("Big-Endian ReadEditableEXIF mismatch: got %+v want %+v", got, edit1)
		}
		if orient := imgmeta.ReadOrientation(upd); orient != 6 {
			t.Fatalf("expected Orientation=6 preserved untouched, got %d", orient)
		}
		f, ok := imgmeta.ReadBytes(upd)
		if !ok || f.Make != "Canon" || f.Software != "Firm" {
			t.Fatalf("Big-Endian Make/Software lost: ok=%v fields=%+v", ok, f)
		}
	})
}

func TestJPEGExtendedXMPOver64KRoundtripAndSafety(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	img.SetNRGBA(0, 0, color.NRGBA{R: 120, G: 180, B: 240, A: 255})

	// Build a 150 KB XMP payload (> 2 JPEG APP1 segments!)
	var bigXMP bytes.Buffer
	bigXMP.WriteString(`<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description rdf:about="" tiff:Orientation="6">`)
	chunk := bytes.Repeat([]byte("AicsiyExtendedXMPPayloadBlock_0123456789_"), 100)
	for bigXMP.Len() < 150*1024 {
		bigXMP.WriteString("<dc:item>")
		bigXMP.Write(chunk)
		bigXMP.WriteString("</dc:item>")
	}
	bigXMP.WriteString(`</rdf:Description></rdf:RDF></x:xmpmeta>`)
	origBigXMP := bigXMP.Bytes()

	// 1. Pass >64KB XMP via meta.XMP -> automatically splits into Standard XMP (HasExtendedXMP) + multi-segment Extended XMP!
	jpg1, err := EncodeWithOptions(img, ".jpg", ExportOptions{
		Quality:          90,
		PreserveMetadata: true,
		Metadata:         SourceMetadata{XMP: origBigXMP},
	})
	if err != nil {
		t.Fatalf("EncodeWithOptions(>64KB XMP) failed: %v", err)
	}
	if _, err := jpeg.Decode(bytes.NewReader(jpg1)); err != nil {
		t.Fatalf("JPEG with Extended XMP failed decode: %v", err)
	}
	if cnt := bytes.Count(jpg1, []byte(jpegExtXMPHeader)); cnt < 3 {
		t.Fatalf("expected >=3 Extended XMP APP1 segments for 150KB payload, got %d", cnt)
	}
	extracted1 := ExtractMetadata(jpg1)
	if !bytes.Contains(extracted1.XMP, []byte("xmpNote:HasExtendedXMP=")) {
		t.Fatalf("expected standard XMP to reference xmpNote:HasExtendedXMP, got %q", extracted1.XMP)
	}
	wantExt := ResetXMPOrientation(origBigXMP)
	if !bytes.Equal(extracted1.ExtendedXMP, wantExt) {
		t.Fatalf("Extended XMP roundtrip mismatch: got len %d want len %d", len(extracted1.ExtendedXMP), len(wantExt))
	}

	// 2. Re-inject extracted (Standard XMP + ExtendedXMP) into a second JPEG -> lossless roundtrip!
	jpg2, err := EncodeWithOptions(img, ".jpg", ExportOptions{
		Quality:          90,
		PreserveMetadata: true,
		Metadata:         extracted1,
	})
	if err != nil {
		t.Fatalf("second roundtrip encode failed: %v", err)
	}
	extracted2 := ExtractMetadata(jpg2)
	if !bytes.Equal(extracted2.ExtendedXMP, wantExt) {
		t.Fatalf("second roundtrip Extended XMP mismatch: got len %d want %d", len(extracted2.ExtendedXMP), len(wantExt))
	}

	// 3. StripEXIF=true clears BOTH XMP and ExtendedXMP while retaining ICC.
	p3ICC := radiance.DisplayP3ICCBytes()
	stripped, err := EncodeWithOptions(img, ".jpg", ExportOptions{
		Quality:   90,
		StripEXIF: true,
		Metadata:  SourceMetadata{XMP: extracted1.XMP, ExtendedXMP: extracted1.ExtendedXMP, ICC: p3ICC},
	})
	if err != nil {
		t.Fatalf("StripEXIF with Extended XMP failed: %v", err)
	}
	ms := ExtractMetadata(stripped)
	if len(ms.XMP) != 0 || len(ms.ExtendedXMP) != 0 || !bytes.Equal(ms.ICC, p3ICC) {
		t.Fatalf("StripEXIF failed to clear ExtendedXMP or keep ICC: xmp=%d ext=%d icc=%d", len(ms.XMP), len(ms.ExtendedXMP), len(ms.ICC))
	}

	// 4. Malicious oversized totalLen (>16 MiB) in Extended XMP header must be safely rejected without OOM/panic!
	var bad bytes.Buffer
	bad.Write([]byte{0xFF, 0xD8})
	var payload bytes.Buffer
	payload.WriteString(jpegExtXMPHeader)
	payload.WriteString("0123456789ABCDEF0123456789ABCDEF")
	_ = binary.Write(&payload, binary.BigEndian, uint32(128<<20)) // 128 MiB malicious claim
	_ = binary.Write(&payload, binary.BigEndian, uint32(0))
	payload.WriteString("<x/>")
	segLen := uint16(2 + payload.Len())
	bad.Write([]byte{0xFF, 0xE1, byte(segLen >> 8), byte(segLen)})
	bad.Write(payload.Bytes())
	bad.Write([]byte{0xFF, 0xD9})
	if got := ExtractMetadata(bad.Bytes()); len(got.ExtendedXMP) != 0 {
		t.Fatalf("expected malicious >16MiB Extended XMP to be ignored, got %d bytes", len(got.ExtendedXMP))
	}
}

func TestHDRCLLIAndMDCVPassthroughPNGAVIFHEIC(t *testing.T) {
	hdr := radiance.New(16, 16)
	hdr.A = nil
	for i := range hdr.R {
		hdr.R[i], hdr.G[i], hdr.B[i] = 2.5, 1.5, 0.8
	}

	// PNG 3rd Ed cLLI (8 bytes: MaxCLL=1000 nits = 10,000,000; MaxFALL=400 nits = 4,000,000)
	pngCLLI := make([]byte, 8)
	binary.BigEndian.PutUint32(pngCLLI[0:4], 1000*10000)
	binary.BigEndian.PutUint32(pngCLLI[4:8], 400*10000)
	// ISOBMFF clli (4 bytes: MaxCLL=1000 nits, MaxFALL=400 nits)
	isoCLLI := make([]byte, 4)
	binary.BigEndian.PutUint16(isoCLLI[0:2], 1000)
	binary.BigEndian.PutUint16(isoCLLI[2:4], 400)
	// SMPTE ST 2086 mDCV (24 bytes: Display P3 mastering display, 1000 nits max, 0.005 nits min)
	mdcv := make([]byte, 24)
	binary.BigEndian.PutUint16(mdcv[0:2], 34000)  // R.x = 0.680
	binary.BigEndian.PutUint16(mdcv[2:4], 16000)  // R.y = 0.320
	binary.BigEndian.PutUint16(mdcv[4:6], 13250)  // G.x = 0.265
	binary.BigEndian.PutUint16(mdcv[6:8], 34500)  // G.y = 0.690
	binary.BigEndian.PutUint16(mdcv[8:10], 7500)  // B.x = 0.150
	binary.BigEndian.PutUint16(mdcv[10:12], 3000) // B.y = 0.060
	binary.BigEndian.PutUint16(mdcv[12:14], 15635) // WP.x = 0.3127
	binary.BigEndian.PutUint16(mdcv[14:16], 16450) // WP.y = 0.3290
	binary.BigEndian.PutUint32(mdcv[16:20], 1000*10000)
	binary.BigEndian.PutUint32(mdcv[20:24], 50)

	// 1. HDR PNG preserves 8-byte cLLI & 24-byte mDCV verbatim alongside cICP(9,16).
	hdrPNG, err := EncodeWithOptions(hdr, ".png", ExportOptions{
		PreserveMetadata: true,
		Metadata:         SourceMetadata{CLLI: pngCLLI, MDCV: mdcv},
	})
	if err != nil {
		t.Fatalf("HDR PNG encode failed: %v", err)
	}
	if _, err := png.Decode(bytes.NewReader(hdrPNG)); err != nil {
		t.Fatalf("HDR PNG decode failed: %v", err)
	}
	pngMeta := ExtractMetadata(hdrPNG)
	if pngMeta.CICPPrimaries != 9 || pngMeta.CICPTransfer != 16 {
		t.Fatalf("HDR PNG CICP = (%d,%d), want (9,16)", pngMeta.CICPPrimaries, pngMeta.CICPTransfer)
	}
	if !bytes.Equal(pngMeta.CLLI, pngCLLI) {
		t.Fatalf("HDR PNG cLLI mismatch: got %x want %x", pngMeta.CLLI, pngCLLI)
	}
	if !bytes.Equal(pngMeta.MDCV, mdcv) {
		t.Fatalf("HDR PNG mDCV mismatch: got %x want %x", pngMeta.MDCV, mdcv)
	}

	// 2. Cross-format PNG (8-byte cLLI) -> HDR AVIF (4-byte clli) converts units cleanly & decodes!
	hdrAVIF, err := EncodeWithOptions(hdr, ".avif", ExportOptions{
		Quality:          90,
		PreserveMetadata: true,
		Metadata:         pngMeta,
	})
	if err != nil {
		t.Fatalf("HDR AVIF encode failed: %v", err)
	}
	if _, ci, err := avif.DecodeColor(bytes.NewReader(hdrAVIF)); err != nil || ci.Primaries != 9 || ci.Transfer != 16 {
		t.Fatalf("HDR AVIF decode failed: err=%v ci=%+v", err, ci)
	}
	avifMeta := ExtractMetadata(hdrAVIF)
	if !bytes.Equal(avifMeta.CLLI, isoCLLI) {
		t.Fatalf("HDR AVIF clli unit conversion mismatch: got %x want %x", avifMeta.CLLI, isoCLLI)
	}
	if !bytes.Equal(avifMeta.MDCV, mdcv) {
		t.Fatalf("HDR AVIF mdcv mismatch: got %x want %x", avifMeta.MDCV, mdcv)
	}

	// 3. Cross-format AVIF (4-byte clli) -> HDR PNG (8-byte cLLI) converts units back cleanly!
	hdrPNG2, err := EncodeWithOptions(hdr, ".png", ExportOptions{
		PreserveMetadata: true,
		Metadata:         avifMeta,
	})
	if err != nil {
		t.Fatalf("HDR PNG from AVIF meta failed: %v", err)
	}
	pngMeta2 := ExtractMetadata(hdrPNG2)
	if !bytes.Equal(pngMeta2.CLLI, pngCLLI) || !bytes.Equal(pngMeta2.MDCV, mdcv) {
		t.Fatalf("AVIF->PNG cLLI/mDCV mismatch: clli=%x mdcv=%x", pngMeta2.CLLI, pngMeta2.MDCV)
	}

	// 4. HDR HEIC (10-bit) preserves clli & mdcv in ipco/ipma and decodes cleanly!
	hdrHEIC, err := EncodeWithOptions(hdr, ".heic", ExportOptions{
		Quality:          90,
		PreserveMetadata: true,
		Metadata:         pngMeta,
	})
	if err != nil {
		t.Fatalf("HDR HEIC encode failed: %v", err)
	}
	if _, ci, err := heic.DecodeColor(bytes.NewReader(hdrHEIC)); err != nil || ci.Primaries != 9 || ci.Transfer != 16 {
		t.Fatalf("HDR HEIC decode failed: err=%v ci=%+v", err, ci)
	}
	heicMeta := ExtractMetadata(hdrHEIC)
	if !bytes.Equal(heicMeta.CLLI, isoCLLI) || !bytes.Equal(heicMeta.MDCV, mdcv) {
		t.Fatalf("HDR HEIC clli/mdcv mismatch: clli=%x mdcv=%x", heicMeta.CLLI, heicMeta.MDCV)
	}

	// 5. StripEXIF=true retains HDR cLLI/mDCV while removing EXIF.
	strippedHDR, err := EncodeWithOptions(hdr, ".png", ExportOptions{
		StripEXIF: true,
		Metadata:  SourceMetadata{EXIF: makeMinimalTIFF(1, true), CLLI: pngCLLI, MDCV: mdcv},
	})
	if err != nil {
		t.Fatalf("StripEXIF HDR PNG failed: %v", err)
	}
	sm := ExtractMetadata(strippedHDR)
	if len(sm.EXIF) != 0 || !bytes.Equal(sm.CLLI, pngCLLI) || !bytes.Equal(sm.MDCV, mdcv) {
		t.Fatalf("StripEXIF HDR PNG mismatch: exif=%d clli=%x mdcv=%x", len(sm.EXIF), sm.CLLI, sm.MDCV)
	}
}

func TestTIFFMetadataOffsetOverflowSafety(t *testing.T) {
	le := binary.LittleEndian
	var tiff bytes.Buffer
	tiff.Write([]byte{'I', 'I', 0x2A, 0x00})
	_ = binary.Write(&tiff, le, uint32(8))
	// IFD0 with 1 entry: Artist (0x013B), ASCII, count=32, offset=0xFFFFFFF0 (overflows uint32/32-bit int)
	_ = binary.Write(&tiff, le, uint16(1))
	_ = binary.Write(&tiff, le, uint16(0x013B))
	_ = binary.Write(&tiff, le, uint16(2))
	_ = binary.Write(&tiff, le, uint32(32))
	_ = binary.Write(&tiff, le, uint32(0xFFFFFFF0))
	_ = binary.Write(&tiff, le, uint32(0))
	if got := ReadEditableEXIF(tiff.Bytes()); got.Artist != "" {
		t.Fatalf("expected empty Artist for overflowing offset, got %q", got.Artist)
	}
	if meta := extractTIFFMetadata(tiff.Bytes()); len(meta.ICC) != 0 || len(meta.XMP) != 0 {
		t.Fatalf("expected empty metadata for overflowing TIFF tag, got %+v", meta)
	}
	if got := StripEXIFThumbnail(tiff.Bytes()); len(got) != tiff.Len() {
		t.Fatalf("StripEXIFThumbnail changed length unexpectedly: %d != %d", len(got), tiff.Len())
	}
}

func TestSameFormatFamilyAndSuggestCopyPathWithSuffix(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{".jpg", ".jpeg", true},
		{".JPG", ".JPEG", true},
		{".tif", ".tiff", true},
		{".png", ".png", true},
		{".jpg", ".png", false},
		{".webp", ".jpg", false},
	}
	for _, tc := range cases {
		if got := SameFormatFamily(tc.a, tc.b); got != tc.want {
			t.Fatalf("SameFormatFamily(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}

	dir := t.TempDir()
	src := filepath.Join(dir, "photo.jpg")
	if err := os.WriteFile(src, []byte("src"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := SuggestCopyPathWithFormat(src, ""); filepath.Base(got) != "photo_edited.jpg" {
		t.Fatalf("SuggestCopyPathWithFormat got %q, want photo_edited.jpg", filepath.Base(got))
	}
	clean1 := SuggestCopyPathWithSuffix(src, "_clean", ".jpg")
	if filepath.Base(clean1) != "photo_clean.jpg" {
		t.Fatalf("SuggestCopyPathWithSuffix got %q, want photo_clean.jpg", filepath.Base(clean1))
	}
	if err := os.WriteFile(clean1, []byte("exists"), 0o644); err != nil {
		t.Fatal(err)
	}
	clean2 := SuggestCopyPathWithSuffix(src, "_clean", ".jpg")
	if filepath.Base(clean2) != "photo_clean_2.jpg" {
		t.Fatalf("SuggestCopyPathWithSuffix collision got %q, want photo_clean_2.jpg", filepath.Base(clean2))
	}
	if got := SuggestCopyPathWithSuffix(src, "", ".png"); filepath.Base(got) != "photo_edited.png" {
		t.Fatalf("SuggestCopyPathWithSuffix empty suffix got %q, want photo_edited.png", filepath.Base(got))
	}
}

func TestUpdateEditableEXIFCopy(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "orig.jpg")
	var buf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	origBytes := buf.Bytes()
	if err := os.WriteFile(src, origBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	edit := EditableEXIF{
		DateTimeOriginal: "2026:08:01 10:20:30",
		Description:      "Copy description",
		Artist:           "Copy Artist",
		Copyright:        "Copyright 2026",
	}

	// 1. Refuse format mismatch (e.g. .jpg -> .png).
	if _, err := UpdateEditableEXIFCopy(src, filepath.Join(dir, "wrong.png"), edit); err == nil {
		t.Fatal("expected format mismatch error for .jpg -> .png")
	}

	// 2. Allow same format family (.jpg -> .jpeg) and leave original untouched.
	dst := filepath.Join(dir, "copy.jpeg")
	saved, err := UpdateEditableEXIFCopy(src, dst, edit)
	if err != nil {
		t.Fatalf("UpdateEditableEXIFCopy(.jpeg) failed: %v", err)
	}
	if saved != dst {
		t.Fatalf("saved path = %q, want %q", saved, dst)
	}
	afterSrc, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(afterSrc, origBytes) {
		t.Fatal("expected source file bytes to stay 100% untouched after UpdateEditableEXIFCopy")
	}
	copyBytes, err := os.ReadFile(saved)
	if err != nil {
		t.Fatal(err)
	}
	if got := ReadEditableEXIF(copyBytes); got != edit {
		t.Fatalf("ReadEditableEXIF(copy) = %+v, want %+v", got, edit)
	}

	// 3. Protect against overwriting source when dst == src (auto-saves sibling copy).
	sibling, err := UpdateEditableEXIFCopy(src, src, edit)
	if err != nil {
		t.Fatalf("UpdateEditableEXIFCopy(same path) failed: %v", err)
	}
	if sibling == src {
		t.Fatalf("expected sibling copy path different from source %q", src)
	}
	afterSrc2, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(afterSrc2, origBytes) {
		t.Fatal("expected source file bytes untouched when dst == src")
	}
	sibBytes, err := os.ReadFile(sibling)
	if err != nil {
		t.Fatal(err)
	}
	if got := ReadEditableEXIF(sibBytes); got != edit {
		t.Fatalf("ReadEditableEXIF(sibling) = %+v, want %+v", got, edit)
	}
}

func TestSupportsEditableEXIFAndFormatAliases(t *testing.T) {
	// Format family & encode extension checks for .jpe, .jfif, .apng
	for _, ext := range []string{".jpg", ".jpeg", ".jpe", ".jfif"} {
		wantEncode := ext == ".jpg" || ext == ".jpeg"
		if SupportsEncodeExt(ext) != wantEncode {
			t.Fatalf("expected SupportsEncodeExt(%q) = %v", ext, wantEncode)
		}
		if !SameFormatFamily(ext, ".jpg") {
			t.Fatalf("expected SameFormatFamily(%q, .jpg) = true", ext)
		}
		if !SupportsEditableEXIFExt(ext) {
			t.Fatalf("expected SupportsEditableEXIFExt(%q) = true", ext)
		}
	}
	if SupportsEncodeExt(".apng") {
		t.Fatal("expected SupportsEncodeExt(.apng) = false so static re-encode never clobbers APNG")
	}
	if !SameFormatFamily(".apng", ".png") {
		t.Fatal("expected SameFormatFamily(.apng, .png) = true")
	}
	if !SupportsEditableEXIFExt(".apng") {
		t.Fatal("expected SupportsEditableEXIFExt(.apng) = true")
	}
	for _, unsupported := range []string{".cr2", ".nef", ".arw", ".dng", ".pef", ".heic", ".avif", ".svg", ".gif", ".bmp", ".exr"} {
		if SupportsEditableEXIFExt(unsupported) {
			t.Fatalf("expected SupportsEditableEXIFExt(%q) = false", unsupported)
		}
	}

	dir := t.TempDir()
	var jpgBuf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 12, 12))
	if err := jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	webpHeader := append([]byte("RIFF\x20\x00\x00\x00WEBP"), make([]byte, 16)...)
	tiffHeader := append([]byte{'I', 'I', 0x2A, 0x00, 0x08, 0x00, 0x00, 0x00}, make([]byte, 8)...)
	bigTIFFHeader := append([]byte{'I', 'I', 0x2B, 0x00, 0x08, 0x00, 0x00, 0x00}, make([]byte, 8)...)

	writeFile := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	validFiles := []struct {
		name string
		data []byte
	}{
		{"a.jpg", jpgBuf.Bytes()},
		{"b.jpeg", jpgBuf.Bytes()},
		{"c.jpe", jpgBuf.Bytes()},
		{"d.jfif", jpgBuf.Bytes()},
		{"e.png", pngBuf.Bytes()},
		{"f.apng", pngBuf.Bytes()},
		{"g.webp", webpHeader},
		{"h.tif", tiffHeader},
	}
	for _, tc := range validFiles {
		p := writeFile(tc.name, tc.data)
		ok, err := SupportsEditableEXIFFile(p)
		if err != nil || !ok {
			t.Fatalf("SupportsEditableEXIFFile(%s) = (%v, %v), want (true, nil)", tc.name, ok, err)
		}
	}

	invalidFiles := []struct {
		name string
		data []byte
	}{
		{"raw.cr2", tiffHeader},        // RAW with classic TIFF magic must be rejected!
		{"big.tif", bigTIFFHeader},     // BigTIFF must be rejected!
		{"misnamed.jpg", pngBuf.Bytes()}, // PNG bytes renamed to .jpg must be rejected!
		{"vec.svg", []byte("<svg></svg>")},
		{"anim.gif", []byte("GIF89a......")},
		{"h.heic", make([]byte, 16)},
		{"b.bmp", []byte("BM00000000000000")},
	}
	for _, tc := range invalidFiles {
		p := writeFile(tc.name, tc.data)
		ok, err := SupportsEditableEXIFFile(p)
		if err != nil || ok {
			t.Fatalf("SupportsEditableEXIFFile(%s) = (%v, %v), want (false, nil)", tc.name, ok, err)
		}
	}

	// Verify UpdateEditableEXIFBytes & UpdateEditableEXIFCopy work on .jpe, .jfif, .apng
	edit := EditableEXIF{
		DateTimeOriginal: "2026:09:10 11:12:13",
		Description:      "Alias test",
		Artist:           "Tester",
		Copyright:        "2026",
	}
	for _, tc := range []struct {
		src, dst string
		data     []byte
	}{
		{"s1.jpe", "d1.jpe", jpgBuf.Bytes()},
		{"s2.jfif", "d2.jfif", jpgBuf.Bytes()},
		{"s3.apng", "d3.apng", pngBuf.Bytes()},
	} {
		srcPath := writeFile(tc.src, tc.data)
		dstPath := filepath.Join(dir, tc.dst)
		updBytes, err := UpdateEditableEXIFBytes(tc.data, filepath.Ext(tc.src), edit)
		if err != nil {
			t.Fatalf("UpdateEditableEXIFBytes(%s) failed: %v", tc.src, err)
		}
		if got := ReadEditableEXIF(updBytes); got != edit {
			t.Fatalf("ReadEditableEXIF(%s) = %+v, want %+v", tc.src, got, edit)
		}
		saved, err := UpdateEditableEXIFCopy(srcPath, dstPath, edit)
		if err != nil {
			t.Fatalf("UpdateEditableEXIFCopy(%s -> %s) failed: %v", tc.src, tc.dst, err)
		}
		copyData, err := os.ReadFile(saved)
		if err != nil {
			t.Fatal(err)
		}
		if got := ReadEditableEXIF(copyData); got != edit {
			t.Fatalf("ReadEditableEXIF(%s copy) = %+v, want %+v", tc.dst, got, edit)
		}
	}
}
