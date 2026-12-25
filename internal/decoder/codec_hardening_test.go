package decoder

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"io"
	"math"
	"strings"
	"testing"
	"time"

	"aicsiy/internal/radiance"

	"github.com/gen2brain/jxl"
	"golang.org/x/image/webp"
)

func TestGIFFrameBombRejected(t *testing.T) {
	// Construct a tiny GIF claiming 1024x1024 canvas with 300 minimal frames (300 MiB > 256 MiB cap).
	var buf bytes.Buffer
	buf.WriteString("GIF89a")
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1024))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1024))
	buf.Write([]byte{0x00, 0x00, 0x00}) // no GCT
	for i := 0; i < 300; i++ {
		buf.WriteByte(0x2C) // Image Descriptor
		_ = binary.Write(&buf, binary.LittleEndian, [4]uint16{0, 0, 1, 1})
		buf.WriteByte(0x00) // no LCT
		buf.WriteByte(0x02) // LZW min code size
		buf.WriteByte(0x00) // empty sub-block terminator
	}
	buf.WriteByte(0x3B) // Trailer

	if _, err := decodeAnimatedGIF("bomb.gif", buf.Bytes(), int64(buf.Len())); err == nil {
		t.Fatal("expected GIF frame bomb (>256 MiB) to be rejected")
	}
}

func TestPSDOOMBombAndZeroCopyRaw(t *testing.T) {
	// 1. OOM bomb: 12000x12000 16-bit 4ch = 1152 MiB > 384 MiB cap (within 128MP pixel cap: 11000x11000 = 121MP -> 968 MiB).
	bomb := make([]byte, 44)
	copy(bomb[0:4], "8BPS")
	binary.BigEndian.PutUint16(bomb[4:6], 1)
	binary.BigEndian.PutUint16(bomb[12:14], 4)
	binary.BigEndian.PutUint32(bomb[14:18], 11000)
	binary.BigEndian.PutUint32(bomb[18:22], 11000)
	binary.BigEndian.PutUint16(bomb[22:24], 16)
	binary.BigEndian.PutUint16(bomb[24:26], 3) // RGB
	// colorLen=0, resLen=0, layerLen=0, comp=1 (RLE)
	binary.BigEndian.PutUint16(bomb[38:40], 1)
	if _, err := parsePSDPlanes(context.Background(), bomb); err == nil {
		t.Fatal("expected PSD >384 MiB planar bomb to fail before allocation")
	}

	// 2. Raw comp==0 must alias input buffer zero-copy.
	rawPSD := buildTestPSD(1, 4, 3, 8, 3, 0, [][]byte{
		bytes.Repeat([]byte{200}, 12),
		bytes.Repeat([]byte{100}, 12),
		bytes.Repeat([]byte{50}, 12),
	})
	parsed, err := parsePSDPlanes(context.Background(), rawPSD)
	if err != nil {
		t.Fatalf("parsePSDPlanes raw failed: %v", err)
	}
	if &parsed.planes[0][0] != &rawPSD[40] {
		t.Fatal("expected Raw PSD comp==0 plane[0] to zero-copy alias input buffer")
	}
}

func TestSVGLimitsFuse(t *testing.T) {
	// 1. Nesting depth > 256
	deep := "<svg>" + strings.Repeat("<g>", 270) + strings.Repeat("</g>", 270) + "</svg>"
	if err := validateSVGLimits([]byte(deep)); err == nil {
		t.Fatal("expected SVG nesting depth > 256 to be rejected")
	}

	// 2. Node count > 200,000
	var huge strings.Builder
	huge.WriteString("<svg>")
	for i := 0; i < 200005; i++ {
		huge.WriteString("<r/>")
	}
	huge.WriteString("</svg>")
	if err := validateSVGLimits([]byte(huge.String())); err == nil {
		t.Fatal("expected SVG >200,000 nodes to be rejected")
	}

	// 3. Normal SVG passes
	if err := validateSVGLimits([]byte(`<svg viewBox="0 0 10 10"><rect width="10" height="10"/></svg>`)); err != nil {
		t.Fatalf("valid SVG rejected: %v", err)
	}
}

func TestWebPStudioRangeAndKeyframeSeekAndDelays(t *testing.T) {
	// 1. Studio-range BT.601 black/white accuracy (Y=16 -> RGB 0, Y=235 -> RGB 255).
	r0, g0, b0 := fastWebPYCbCrToRGB(16, 128, 128)
	if r0 != 0 || g0 != 0 || b0 != 0 {
		t.Fatalf("studio black (16,128,128) -> (%d,%d,%d), want (0,0,0)", r0, g0, b0)
	}
	r1, g1, b1 := fastWebPYCbCrToRGB(235, 128, 128)
	if r1 != 255 || g1 != 255 || b1 != 255 {
		t.Fatalf("studio white (235,128,128) -> (%d,%d,%d), want (255,255,255)", r1, g1, b1)
	}

	// 2. Build a 52-frame synthetic animated WebP using tiny VP8L frames (frame 0 dur=8ms, frame 1 dur=0->100ms).
	makeVP8LChunk := func(r, g, b uint8) []byte {
		// Minimal valid 2x2 VP8L bitstream (1-symbol simple codes for G/R/B/A/D, no transforms, no cache).
		// Encode a 2x2 solid color via simple bitwriter matching RFC 9649.
		var acc uint64
		var nbits uint
		var out []byte
		put := func(v uint64, n uint) {
			acc |= (v & ((1 << n) - 1)) << nbits
			nbits += n
			for nbits >= 8 {
				out = append(out, byte(acc))
				acc >>= 8
				nbits -= 8
			}
		}
		putSimple1 := func(sym uint8) {
			put(1, 1) // simple
			put(0, 1) // 1 symbol
			put(1, 1) // 8-bit symbol
			put(uint64(sym), 8)
		}
		put(0x2F, 8) // VP8L signature
		put(1, 14)   // w-1 = 1 (w=2)
		put(1, 14)   // h-1 = 1 (h=2)
		put(0, 1)    // alpha_is_used=0
		put(0, 3)    // version=0
		put(0, 1)    // no transforms
		put(0, 1)    // no color cache
		put(0, 1)    // no meta prefix
		putSimple1(g)
		putSimple1(r)
		putSimple1(b)
		putSimple1(255)
		putSimple1(0)
		// 4 pixels of 0-bit symbols -> no pixel bits needed!
		if nbits > 0 {
			out = append(out, byte(acc))
		}
		return out
	}

	// Verify our tiny VP8L frame decodes cleanly before building the animation container.
	testFrame := makeVP8LChunk(10, 20, 30)
	var testRIFF bytes.Buffer
	testRIFF.WriteString("RIFF")
	pad := len(testFrame) & 1
	_ = binary.Write(&testRIFF, binary.LittleEndian, uint32(4+8+len(testFrame)+pad))
	testRIFF.WriteString("WEBP")
	testRIFF.WriteString("VP8L")
	_ = binary.Write(&testRIFF, binary.LittleEndian, uint32(len(testFrame)))
	testRIFF.Write(testFrame)
	if pad == 1 {
		testRIFF.WriteByte(0)
	}
	if _, err := webp.Decode(bytes.NewReader(testRIFF.Bytes())); err != nil {
		t.Fatalf("synthetic VP8L frame invalid: %v", err)
	}

	var body bytes.Buffer
	writeChunk := func(tag string, payload []byte) {
		body.WriteString(tag)
		_ = binary.Write(&body, binary.LittleEndian, uint32(len(payload)))
		body.Write(payload)
		if len(payload)&1 == 1 {
			body.WriteByte(0)
		}
	}
	// VP8X: animation flag (0x02), 2x2 canvas
	vp8x := [10]byte{0x02, 0, 0, 0, 1, 0, 0, 1, 0, 0}
	writeChunk("VP8X", vp8x[:])
	// ANIM: bg=0, loopCount=2
	anim := [6]byte{0, 0, 0, 0, 2, 0}
	writeChunk("ANIM", anim[:])

	for i := 0; i < 52; i++ {
		durMs := 8
		if i == 1 {
			durMs = 0 // must fallback to 100ms
		} else if i > 1 {
			durMs = 16
		}
		var anmf bytes.Buffer
		anmf.Write([]byte{0, 0, 0, 0, 0, 0}) // x=0, y=0
		anmf.Write([]byte{1, 0, 0, 1, 0, 0}) // w-1=1, h-1=1
		anmf.Write([]byte{byte(durMs), byte(durMs >> 8), byte(durMs >> 16)})
		anmf.WriteByte(0x02) // noBlend (replace)
		vp8l := makeVP8LChunk(uint8(i*4), uint8(255-i*4), uint8(50+i))
		anmf.WriteString("VP8L")
		_ = binary.Write(&anmf, binary.LittleEndian, uint32(len(vp8l)))
		anmf.Write(vp8l)
		if len(vp8l)&1 == 1 {
			anmf.WriteByte(0)
		}
		writeChunk("ANMF", anmf.Bytes())
	}

	var riff bytes.Buffer
	riff.WriteString("RIFF")
	_ = binary.Write(&riff, binary.LittleEndian, uint32(4+body.Len()))
	riff.WriteString("WEBP")
	riff.Write(body.Bytes())

	cw, ch, loops, meta, err := parseWebPAnimIndex(riff.Bytes())
	if err != nil {
		t.Fatalf("parseWebPAnimIndex failed: %v", err)
	}
	dec, err := newStreamingWebPDecoder(cw, ch, loops, meta, nil)
	if err != nil {
		t.Fatalf("newStreamingWebPDecoder failed: %v", err)
	}
	if dec.FrameCount() != 52 || dec.LoopCount() != 2 {
		t.Fatalf("frames=%d loops=%d, want 52, 2", dec.FrameCount(), dec.LoopCount())
	}
	f0, err := dec.Next()
	if err != nil || f0.Duration != 8*time.Millisecond {
		t.Fatalf("frame 0 duration = %v (err=%v), want 8ms", f0.Duration, err)
	}
	f1, err := dec.Next()
	if err != nil || f1.Duration != 100*time.Millisecond {
		t.Fatalf("frame 1 (durMs=0) duration = %v (err=%v), want 100ms", f1.Duration, err)
	}
	// Advance to frame 50 so keyframe at 45 is cached, then seek back to frame 47.
	img50 := dec.FrameImageAt(50)
	if img50 == nil {
		t.Fatal("FrameImageAt(50) returned nil")
	}
	if len(dec.keyframes) == 0 {
		t.Fatal("expected periodic keyframe cache to be populated after frame 45")
	}
	img47 := dec.FrameImageAt(47)
	if img47 == nil {
		t.Fatal("FrameImageAt(47) returned nil")
	}
	c47 := color.RGBAModel.Convert(img47.At(0, 0)).(color.RGBA)
	if c47.R != uint8(47*4) || c47.G != uint8(255-47*4) || c47.B != uint8(50+47) {
		t.Fatalf("frame 47 color = %+v, want (%d,%d,%d)", c47, 47*4, 255-47*4, 50+47)
	}
}

func TestFiniteLoopDecoderCount(t *testing.T) {
	fr0 := image.NewRGBA(image.Rect(0, 0, 2, 2))
	fr1 := image.NewRGBA(image.Rect(0, 0, 2, 2))
	base := NewFrameSequenceDecoder([]image.Image{fr0, fr1}, []float64{0.008, 0.016}).SetLoopCount(3)
	wrapped := wrapFiniteLoopDecoder(base, base.LoopCount())

	count := 0
	for {
		fr, err := wrapped.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if count == 0 && fr.Duration != 8*time.Millisecond {
			t.Fatalf("expected 8ms delay preserved, got %v", fr.Duration)
		}
		count++
		if count > 20 {
			t.Fatal("finiteLoopDecoder looped infinitely")
		}
	}
	if count != 6 {
		t.Fatalf("played %d frames for 2 frames x 3 loops, want 6", count)
	}
}

func TestJXLStaticFastPathAnd4ChThumb(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 32, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 32; x++ {
			a := uint8(255)
			if x < 16 {
				a = 128
			}
			src.SetNRGBA(x, y, color.NRGBA{R: 220, G: 80, B: 40, A: a})
		}
	}
	var buf bytes.Buffer
	if err := jxl.Encode(&buf, src, jxl.EncodeOptions{Lossless: true}); err != nil {
		t.Fatalf("jxl.Encode failed: %v", err)
	}
	data := buf.Bytes()
	if !isJXLStaticDefaultHeader(data) {
		t.Fatal("expected static lossless RGBA JXL to pass isJXLStaticDefaultHeader fast path")
	}
	thumb, _, _, err := decodeNextGenThumb(FormatJXL, data, 16)
	if err != nil || thumb == nil {
		t.Fatalf("decodeNextGenThumb 4ch JXL failed: %v", err)
	}
	if thumb.Bounds().Dx() != 16 || thumb.Bounds().Dy() != 12 {
		t.Fatalf("thumb dims = %v, want 16x12", thumb.Bounds())
	}
	// Left half should preserve semi-transparency (~128), right half opaque (255).
	leftPx := thumb.NRGBAAt(2, 6)
	rightPx := thumb.NRGBAAt(13, 6)
	if leftPx.A < 100 || leftPx.A > 155 || rightPx.A != 255 {
		t.Fatalf("4ch JXL thumb alpha mismatch: left=%+v right=%+v", leftPx, rightPx)
	}
}

func buildTestPSD(version uint16, w, h, depth, colorMode, comp int, planes [][]byte) []byte {
	var buf bytes.Buffer
	buf.WriteString("8BPS")
	_ = binary.Write(&buf, binary.BigEndian, version)
	buf.Write(make([]byte, 6)) // reserved
	_ = binary.Write(&buf, binary.BigEndian, uint16(len(planes)))
	_ = binary.Write(&buf, binary.BigEndian, uint32(h))
	_ = binary.Write(&buf, binary.BigEndian, uint32(w))
	_ = binary.Write(&buf, binary.BigEndian, uint16(depth))
	_ = binary.Write(&buf, binary.BigEndian, uint16(colorMode))
	_ = binary.Write(&buf, binary.BigEndian, uint32(0)) // color mode data
	_ = binary.Write(&buf, binary.BigEndian, uint32(0)) // image resources
	if version == 2 {
		_ = binary.Write(&buf, binary.BigEndian, uint64(0)) // PSB 64-bit layer/mask len
	} else {
		_ = binary.Write(&buf, binary.BigEndian, uint32(0)) // PSD 32-bit layer/mask len
	}
	_ = binary.Write(&buf, binary.BigEndian, uint16(comp))

	switch comp {
	case 0:
		for _, pl := range planes {
			buf.Write(pl)
		}
	case 1: // RLE PackBits (literal runs per scanline)
		rowBytes := w * (depth / 8)
		var rows [][]byte
		for _, pl := range planes {
			for y := 0; y < h; y++ {
				row := pl[y*rowBytes : (y+1)*rowBytes]
				// PackBits literal packet: header = len-1
				pkt := make([]byte, 1+len(row))
				pkt[0] = byte(len(row) - 1)
				copy(pkt[1:], row)
				rows = append(rows, pkt)
			}
		}
		for _, r := range rows {
			if version == 2 {
				_ = binary.Write(&buf, binary.BigEndian, uint32(len(r)))
			} else {
				_ = binary.Write(&buf, binary.BigEndian, uint16(len(r)))
			}
		}
		for _, r := range rows {
			buf.Write(r)
		}
	case 2, 3:
		var zbuf bytes.Buffer
		zw := zlib.NewWriter(&zbuf)
		bps := depth / 8
		rowBytes := w * bps
		for _, pl := range planes {
			if comp == 2 {
				_, _ = zw.Write(pl)
				continue
			}
			// Forward PSD prediction
			enc := make([]byte, len(pl))
			copy(enc, pl)
			for y := 0; y < h; y++ {
				row := enc[y*rowBytes : (y+1)*rowBytes]
				if bps == 4 {
					// Byte-lane de-interleave + horizontal byte delta
					tmp := make([]byte, rowBytes)
					for x := 0; x < w; x++ {
						tmp[x] = row[x*4+0]
						tmp[w+x] = row[x*4+1]
						tmp[2*w+x] = row[x*4+2]
						tmp[3*w+x] = row[x*4+3]
					}
					row[0] = tmp[0]
					for i := 1; i < rowBytes; i++ {
						row[i] = tmp[i] - tmp[i-1]
					}
				}
			}
			_, _ = zw.Write(enc)
		}
		_ = zw.Close()
		buf.Write(zbuf.Bytes())
	}
	return buf.Bytes()
}

func TestPSDProFormatsPSBFloat32LabDuotoneCMYK16(t *testing.T) {
	ctx := context.Background()

	// 1. PSB v2 with 32-bit RLE scanline table
	psb := buildTestPSD(2, 4, 2, 8, 3, 1, [][]byte{
		bytes.Repeat([]byte{210}, 8),
		bytes.Repeat([]byte{90}, 8),
		bytes.Repeat([]byte{40}, 8),
	})
	asset, err := decodePSD(ctx, "big.psb", psb)
	if err != nil {
		t.Fatalf("decodePSD PSB v2 failed: %v", err)
	}
	if asset.FormatLabel != "PSB" || asset.Width != 4 || asset.Height != 2 {
		t.Fatalf("PSB asset mismatch: label=%q %dx%d", asset.FormatLabel, asset.Width, asset.Height)
	}

	// 2. 32-bit float HDR PSD with ZIP+Prediction (comp==3)
	fPlane := func(vals ...float32) []byte {
		b := make([]byte, len(vals)*4)
		for i, v := range vals {
			binary.BigEndian.PutUint32(b[i*4:], math.Float32bits(v))
		}
		return b
	}
	hdrPSD := buildTestPSD(1, 2, 2, 32, 3, 3, [][]byte{
		fPlane(2.5, 1.0, 0.5, 3.25),
		fPlane(0.5, 1.0, 0.25, 0.75),
		fPlane(0.1, 1.0, 0.0, 0.2),
	})
	srcImg, err := decodePSDSource(ctx, "hdr.psd", hdrPSD)
	if err != nil {
		t.Fatalf("decodePSDSource 32-bit float failed: %v", err)
	}
	rad, ok := srcImg.(*radiance.Image)
	if !ok {
		t.Fatalf("expected *radiance.Image for 32-bit PSD, got %T", srcImg)
	}
	if math.Abs(float64(rad.R[0]-2.5)) > 1e-4 || math.Abs(float64(rad.R[3]-3.25)) > 1e-4 {
		t.Fatalf("32-bit PSD ZIP+pred pixel mismatch: R=%v", rad.R)
	}

	// 3. Lab (colorMode 9, 8-bit): L*=100 (255), a*=0 (128), b*=0 (128) -> white (255,255,255)
	labPSD := buildTestPSD(1, 2, 2, 8, 9, 0, [][]byte{
		{255, 0, 128, 128},
		{128, 128, 128, 128},
		{128, 128, 128, 128},
	})
	labRGBA, _, _, _, err := decodePSDRGBA(ctx, labPSD)
	if err != nil {
		t.Fatalf("Lab PSD failed: %v", err)
	}
	if p := labRGBA.RGBAAt(0, 0); p.R < 252 || p.G < 252 || p.B < 252 {
		t.Fatalf("Lab white pixel = %+v, want ~255", p)
	}
	if p := labRGBA.RGBAAt(1, 0); p.R > 3 || p.G > 3 || p.B > 3 {
		t.Fatalf("Lab black pixel = %+v, want ~0", p)
	}

	// 4. Duotone (colorMode 8)
	duoPSD := buildTestPSD(1, 2, 2, 8, 8, 0, [][]byte{{10, 80, 160, 240}})
	duoRGBA, _, _, _, err := decodePSDRGBA(ctx, duoPSD)
	if err != nil {
		t.Fatalf("Duotone PSD failed: %v", err)
	}
	if p := duoRGBA.RGBAAt(1, 1); p.R != 240 || p.G != 240 || p.B != 240 {
		t.Fatalf("Duotone pixel = %+v, want 240 gray", p)
	}

	// 5. 16-bit CMYK (colorMode 4, depth 16) preserves *image.NRGBA64 in decodePSDSource
	u16Plane := func(v uint16) []byte {
		b := make([]byte, 4*2)
		for i := 0; i < 4; i++ {
			binary.BigEndian.PutUint16(b[i*2:], v)
		}
		return b
	}
	// PSD CMYK is inverted (65535 = 0% ink). C=65535, M=32768, Y=32768, K=65535 -> R=65535, G=32768, B=32768.
	cmyk16PSD := buildTestPSD(1, 2, 2, 16, 4, 0, [][]byte{
		u16Plane(65535), u16Plane(32768), u16Plane(32768), u16Plane(65535),
	})
	cmykSrc, err := decodePSDSource(ctx, "cmyk16.psd", cmyk16PSD)
	if err != nil {
		t.Fatalf("16-bit CMYK PSD failed: %v", err)
	}
	n64, ok := cmykSrc.(*image.NRGBA64)
	if !ok {
		t.Fatalf("expected *image.NRGBA64 for 16-bit CMYK PSD, got %T", cmykSrc)
	}
	px := n64.NRGBA64At(0, 0)
	if px.R != 65535 || px.G < 32760 || px.G > 32776 {
		t.Fatalf("16-bit CMYK pixel = %+v, want R=65535 G~32768", px)
	}
}

func float32ToHalfBits(f float32) uint16 {
	bits := math.Float32bits(f)
	sign := uint16((bits >> 16) & 0x8000)
	exp := int((bits>>23)&0xFF) - 127 + 15
	mant := (bits >> 13) & 0x03FF
	if exp <= 0 {
		return sign
	}
	if exp >= 31 {
		return sign | 0x7C00
	}
	return sign | uint16(exp<<10) | uint16(mant)
}

func writeEXRAttr(dst *bytes.Buffer, name, typ string, val []byte) {
	dst.WriteString(name)
	dst.WriteByte(0)
	dst.WriteString(typ)
	dst.WriteByte(0)
	_ = binary.Write(dst, binary.LittleEndian, uint32(len(val)))
	dst.Write(val)
}

func makeEXRChlist(chs []struct {
	name   string
	pt     uint32
	xs, ys int32
}) []byte {
	var b bytes.Buffer
	for _, c := range chs {
		b.WriteString(c.name)
		b.WriteByte(0)
		_ = binary.Write(&b, binary.LittleEndian, c.pt)
		b.Write([]byte{0, 0, 0, 0}) // pLinear + reserved
		_ = binary.Write(&b, binary.LittleEndian, c.xs)
		_ = binary.Write(&b, binary.LittleEndian, c.ys)
	}
	b.WriteByte(0)
	return b.Bytes()
}

func TestEXRMultiPartAndYCSubsampledAndPIZ(t *testing.T) {
	ctx := context.Background()

	// 1. Multi-part OpenEXR Part 0 (scanlineimage + second part skipped cleanly)
	{
		var buf bytes.Buffer
		buf.Write([]byte{0x76, 0x2F, 0x31, 0x01})
		_ = binary.Write(&buf, binary.LittleEndian, uint32(2|0x1000)) // v2 + multi-part
		box := make([]byte, 16)
		binary.LittleEndian.PutUint32(box[8:12], 1)  // maxX = 1 (w=2)
		binary.LittleEndian.PutUint32(box[12:16], 1) // maxY = 1 (h=2)

		// Part 0 header
		writeEXRAttr(&buf, "channels", "chlist", makeEXRChlist([]struct {
			name   string
			pt     uint32
			xs, ys int32
		}{{"B", 1, 1, 1}, {"G", 1, 1, 1}, {"R", 1, 1, 1}}))
		writeEXRAttr(&buf, "compression", "compression", []byte{exrCompNone})
		writeEXRAttr(&buf, "dataWindow", "box2i", box)
		writeEXRAttr(&buf, "displayWindow", "box2i", box)
		writeEXRAttr(&buf, "name", "string", []byte("beauty"))
		writeEXRAttr(&buf, "type", "string", []byte("scanlineimage"))
		buf.WriteByte(0) // end part 0 header

		// Part 1 header (ignored)
		writeEXRAttr(&buf, "name", "string", []byte("depth"))
		writeEXRAttr(&buf, "type", "string", []byte("scanlineimage"))
		buf.WriteByte(0) // end part 1 header
		buf.WriteByte(0) // end multi-part header list

		// Part 0 offset table (2 scanline chunks) + Part 1 dummy offset
		offTablePos := buf.Len()
		buf.Write(make([]byte, 2*8))
		chunk0Off := uint64(buf.Len())
		writeChunk := func(y int32, r, g, b float32) {
			_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // partNumber = 0
			_ = binary.Write(&buf, binary.LittleEndian, y)
			_ = binary.Write(&buf, binary.LittleEndian, uint32(2*3*2))
			for _, v := range []float32{b, b, g, g, r, r} {
				_ = binary.Write(&buf, binary.LittleEndian, float32ToHalfBits(v))
			}
		}
		writeChunk(0, 1.5, 0.5, 0.25)
		chunk1Off := uint64(buf.Len())
		writeChunk(1, 0.75, 0.25, 0.125)

		out := buf.Bytes()
		binary.LittleEndian.PutUint64(out[offTablePos:], chunk0Off)
		binary.LittleEndian.PutUint64(out[offTablePos+8:], chunk1Off)

		img, err := decodeEXRBytes(ctx, out)
		if err != nil {
			t.Fatalf("multi-part EXR failed: %v", err)
		}
		rad := img.(*radiance.Image)
		if math.Abs(float64(rad.R[0]-1.5)) > 0.01 || math.Abs(float64(rad.G[0]-0.5)) > 0.01 || math.Abs(float64(rad.B[0]-0.25)) > 0.01 {
			t.Fatalf("multi-part EXR pixel 0 = (%.3f,%.3f,%.3f), want (1.5,0.5,0.25)", rad.R[0], rad.G[0], rad.B[0])
		}
	}

	// 2. Y / RY / BY 2x2 chroma-subsampled EXR
	{
		var buf bytes.Buffer
		buf.Write([]byte{0x76, 0x2F, 0x31, 0x01})
		_ = binary.Write(&buf, binary.LittleEndian, uint32(2))
		box := make([]byte, 16)
		binary.LittleEndian.PutUint32(box[8:12], 3)  // w=4
		binary.LittleEndian.PutUint32(box[12:16], 3) // h=4

		writeEXRAttr(&buf, "channels", "chlist", makeEXRChlist([]struct {
			name   string
			pt     uint32
			xs, ys int32
		}{{"BY", 1, 2, 2}, {"RY", 1, 2, 2}, {"Y", 1, 1, 1}}))
		writeEXRAttr(&buf, "compression", "compression", []byte{exrCompNone})
		writeEXRAttr(&buf, "dataWindow", "box2i", box)
		writeEXRAttr(&buf, "displayWindow", "box2i", box)
		buf.WriteByte(0)

		// Target constant RGB = (0.8, 0.4, 0.2)
		wantR, wantG, wantB := float32(0.8), float32(0.4), float32(0.2)
		yv := 0.2126*wantR + 0.7152*wantG + 0.0722*wantB
		ry := (wantR - yv) / yv
		by := (wantB - yv) / yv

		offTablePos := buf.Len()
		buf.Write(make([]byte, 4*8))
		var chunkOffs [4]uint64
		for y := 0; y < 4; y++ {
			chunkOffs[y] = uint64(buf.Len())
			var payload bytes.Buffer
			if y%2 == 0 {
				for x := 0; x < 2; x++ {
					_ = binary.Write(&payload, binary.LittleEndian, float32ToHalfBits(by))
				}
				for x := 0; x < 2; x++ {
					_ = binary.Write(&payload, binary.LittleEndian, float32ToHalfBits(ry))
				}
			}
			for x := 0; x < 4; x++ {
				_ = binary.Write(&payload, binary.LittleEndian, float32ToHalfBits(yv))
			}
			_ = binary.Write(&buf, binary.LittleEndian, int32(y))
			_ = binary.Write(&buf, binary.LittleEndian, uint32(payload.Len()))
			buf.Write(payload.Bytes())
		}
		out := buf.Bytes()
		for y := 0; y < 4; y++ {
			binary.LittleEndian.PutUint64(out[offTablePos+y*8:], chunkOffs[y])
		}
		img, err := decodeEXRBytes(ctx, out)
		if err != nil {
			t.Fatalf("Y/RY/BY EXR failed: %v", err)
		}
		rad := img.(*radiance.Image)
		if math.Abs(float64(rad.R[5]-wantR)) > 0.01 || math.Abs(float64(rad.G[5]-wantG)) > 0.01 || math.Abs(float64(rad.B[5]-wantB)) > 0.01 {
			t.Fatalf("Y/RY/BY reconstructed = (%.3f,%.3f,%.3f), want (%.3f,%.3f,%.3f)", rad.R[5], rad.G[5], rad.B[5], wantR, wantG, wantB)
		}
	}

	// 3. PIZ Wavelet + Huffman + Reverse LUT round-trip (verify both w14 and w16 wav2Decode + full PIZ unpack)
	{
		// Build a 4x4 half RGB PIZ chunk using forward wavelet + canonical 1-bit/2-bit Huffman table!
		w, h := 4, 4
		rawHalfs := make([]uint16, w*h*3)
		for i := range rawHalfs {
			if i%2 == 0 {
				rawHalfs[i] = float32ToHalfBits(0.5) // 0x3800
			} else {
				rawHalfs[i] = float32ToHalfBits(1.0) // 0x3C00
			}
		}
		// Forward bitmap -> forward LUT (0->0, 0x3800->1, 0x3C00->2)
		var bitmap [8192]byte
		for _, v := range rawHalfs {
			if v != 0 {
				bitmap[v>>3] |= 1 << uint(v&7)
			}
		}
		var revLut [65536]uint16
		maxVal := pizReverseLutFromBitmap(&bitmap, &revLut)
		fwdLut := make(map[uint16]uint16)
		for k := uint16(0); k <= maxVal; k++ {
			fwdLut[revLut[k]] = k
		}
		mapped := make([]uint16, len(rawHalfs))
		for i, v := range rawHalfs {
			mapped[i] = fwdLut[v]
		}
		// Forward 2D Haar wavelet (wenc14 since maxVal == 2 < 16384) per channel
		wenc14 := func(a, b uint16) (uint16, uint16) {
			as, bs := int16(a), int16(b)
			ms := (int(as) + int(bs)) >> 1
			ds := int(as) - int(bs)
			return uint16(int16(ms)), uint16(int16(ds))
		}
		wav2Encode := func(in []uint16, nx, ny int) {
			n := min(nx, ny)
			p, p2 := 1, 2
			for p2 <= n {
				for py := 0; py <= nx*(ny-p2); py += nx * p2 {
					for px := py; px <= py+(nx-p2); px += p2 {
						p01, p10 := px+p, px+nx*p
						p11 := p10 + p
						i00, i01 := wenc14(in[px], in[p01])
						i10, i11 := wenc14(in[p10], in[p11])
						in[px], in[p10] = wenc14(i00, i10)
						in[p01], in[p11] = wenc14(i01, i11)
					}
				}
				p = p2
				p2 <<= 1
			}
		}
		for ch := 0; ch < 3; ch++ {
			wav2Encode(mapped[ch*w*h:(ch+1)*w*h], w, h)
		}
		// Assign uniform 16-bit fixed-length Huffman codes? Better: assign exact canonical lengths
		// for the few distinct symbols present in mapped!
		distinct := map[uint16]bool{}
		minSym, maxSym := 65536, 0
		for _, v := range mapped {
			distinct[v] = true
			if int(v) < minSym {
				minSym = int(v)
			}
			if int(v) > maxSym {
				maxSym = int(v)
			}
		}
		// Add RLE symbol at maxSym+1
		rlc := maxSym + 1
		var syms []int
		for s := minSym; s <= maxSym; s++ {
			if distinct[uint16(s)] {
				syms = append(syms, s)
			}
		}
		syms = append(syms, rlc)
		// Choose code length L such that 2^L >= len(syms), and pad dummy codes if needed for exact Kraft sum = 1!
		codeLen := 1
		for (1 << codeLen) < len(syms) {
			codeLen++
		}
		for len(syms) < (1 << codeLen) {
			rlc++
			syms = append(syms, rlc)
		}
		var hcode [hufEncSize]uint64
		for _, s := range syms {
			hcode[s] = uint64(codeLen)
		}
		// Pack code-length table (6 bits per symbol from minSym..rlc)
		var tblBits, dataBits []byte
		packMSB := func(dst *[]byte, vals []struct {
			v uint64
			n int
		}) int {
			var acc uint64
			lc := 0
			total := 0
			for _, it := range vals {
				acc = (acc << uint(it.n)) | (it.v & ((uint64(1) << uint(it.n)) - 1))
				lc += it.n
				total += it.n
				for lc >= 8 {
					lc -= 8
					*dst = append(*dst, byte(acc>>uint(lc)))
				}
			}
			if lc > 0 {
				*dst = append(*dst, byte(acc<<uint(8-lc)))
			}
			return total
		}
		var tblItems []struct {
			v uint64
			n int
		}
		for s := minSym; s <= rlc; s++ {
			tblItems = append(tblItems, struct {
				v uint64
				n int
			}{hcode[s], 6})
		}
		packMSB(&tblBits, tblItems)
		hufCanonicalCodeTable(&hcode)
		var dataItems []struct {
			v uint64
			n int
		}
		for _, v := range mapped {
			c := hcode[v]
			dataItems = append(dataItems, struct {
				v uint64
				n int
			}{c >> 6, int(c & 63)})
		}
		nDataBits := packMSB(&dataBits, dataItems)

		var hufBuf bytes.Buffer
		_ = binary.Write(&hufBuf, binary.LittleEndian, uint32(minSym))
		_ = binary.Write(&hufBuf, binary.LittleEndian, uint32(rlc))
		_ = binary.Write(&hufBuf, binary.LittleEndian, uint32(len(tblBits)))
		_ = binary.Write(&hufBuf, binary.LittleEndian, uint32(nDataBits))
		_ = binary.Write(&hufBuf, binary.LittleEndian, uint32(0))
		hufBuf.Write(tblBits)
		hufBuf.Write(dataBits)

		// Assemble PIZ chunk payload: minNonZero, maxNonZero, bitmap slice, hufLen, hufStream
		minNZ, maxNZ := 8192, 0
		for i, b := range bitmap {
			if b != 0 {
				if i < minNZ {
					minNZ = i
				}
				if i > maxNZ {
					maxNZ = i
				}
			}
		}
		var pizChunk bytes.Buffer
		_ = binary.Write(&pizChunk, binary.LittleEndian, uint16(minNZ))
		_ = binary.Write(&pizChunk, binary.LittleEndian, uint16(maxNZ))
		pizChunk.Write(bitmap[minNZ : maxNZ+1])
		_ = binary.Write(&pizChunk, binary.LittleEndian, uint32(hufBuf.Len()))
		pizChunk.Write(hufBuf.Bytes())

		// Assemble full PIZ OpenEXR file
		var exrBuf bytes.Buffer
		exrBuf.Write([]byte{0x76, 0x2F, 0x31, 0x01})
		_ = binary.Write(&exrBuf, binary.LittleEndian, uint32(2))
		box := make([]byte, 16)
		binary.LittleEndian.PutUint32(box[8:12], uint32(w-1))
		binary.LittleEndian.PutUint32(box[12:16], uint32(h-1))
		writeEXRAttr(&exrBuf, "channels", "chlist", makeEXRChlist([]struct {
			name   string
			pt     uint32
			xs, ys int32
		}{{"B", 1, 1, 1}, {"G", 1, 1, 1}, {"R", 1, 1, 1}}))
		writeEXRAttr(&exrBuf, "compression", "compression", []byte{exrCompPIZ})
		writeEXRAttr(&exrBuf, "dataWindow", "box2i", box)
		writeEXRAttr(&exrBuf, "displayWindow", "box2i", box)
		exrBuf.WriteByte(0)
		offPos := exrBuf.Len()
		exrBuf.Write(make([]byte, 8))
		chunkOff := uint64(exrBuf.Len())
		_ = binary.Write(&exrBuf, binary.LittleEndian, int32(0))
		_ = binary.Write(&exrBuf, binary.LittleEndian, uint32(pizChunk.Len()))
		exrBuf.Write(pizChunk.Bytes())
		out := exrBuf.Bytes()
		binary.LittleEndian.PutUint64(out[offPos:], chunkOff)

		img, err := decodeEXRBytes(ctx, out)
		if err != nil {
			t.Fatalf("PIZ EXR decode failed: %v", err)
		}
		rad := img.(*radiance.Image)
		if rad.B[0] != 0.5 || rad.B[1] != 1.0 || rad.R[0] != 0.5 || rad.R[1] != 1.0 {
			t.Fatalf("PIZ EXR pixel mismatch: R[0..1]=(%.2f,%.2f) B[0..1]=(%.2f,%.2f)", rad.R[0], rad.R[1], rad.B[0], rad.B[1])
		}
	}
}
