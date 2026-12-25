package platform

import (
	"image"
	"image/color"
	"math"
	"strings"
	"testing"
)

// --- Minimal Self-Contained ISO/IEC 18004 QR Encoder (Test-Only Helper, Versions 1..10) ---

type testQRMode uint8

const (
	testQRNumeric testQRMode = iota
	testQRAlphanumeric
	testQRByte
)

var testQRVersionBits = [11]uint32{
	0, 0, 0, 0, 0, 0, 0,
	0x07C94, // V7
	0x085BC, // V8
	0x09A99, // V9
	0x0A4D3, // V10
}

type testBitBuf struct {
	bits []bool
}

func (b *testBitBuf) append(val, n int) {
	for i := n - 1; i >= 0; i-- {
		b.bits = append(b.bits, (val>>uint(i))&1 == 1)
	}
}

func (b *testBitBuf) bytes() []byte {
	out := make([]byte, (len(b.bits)+7)/8)
	for i, bit := range b.bits {
		if bit {
			out[i>>3] |= 1 << uint(7-(i&7))
		}
	}
	return out
}

func testRSGenerator(ecCount int) []byte {
	g := []byte{1}
	for i := 0; i < ecCount; i++ {
		next := make([]byte, len(g)+1)
		root := gfExp[i]
		for j, c := range g {
			next[j] ^= c
			next[j+1] ^= gfMul(c, root)
		}
		g = next
	}
	return g
}

func testRSEncode(data []byte, ecCount int) []byte {
	gen := testRSGenerator(ecCount)
	rem := make([]byte, len(data)+ecCount)
	copy(rem, data)
	for i := 0; i < len(data); i++ {
		coef := rem[i]
		if coef == 0 {
			continue
		}
		for j := 0; j < len(gen); j++ {
			rem[i+j] ^= gfMul(gen[j], coef)
		}
	}
	return rem[len(data):]
}

func buildTestQRMatrix(t *testing.T, payload string, ver, ecIdx, mask int, mode testQRMode) ([]bool, int) {
	t.Helper()
	spec := qrECTable[ver][ecIdx]
	totalDataCW := spec.g1Blocks*spec.g1DataCW + spec.g2Blocks*spec.g2DataCW

	var bb testBitBuf
	numBits, alphaBits, byteBits := 10, 9, 8
	if ver >= 10 {
		numBits, alphaBits, byteBits = 12, 11, 16
	}
	switch mode {
	case testQRNumeric:
		bb.append(0b0001, 4)
		bb.append(len(payload), numBits)
		i := 0
		for i+3 <= len(payload) {
			v := int(payload[i]-'0')*100 + int(payload[i+1]-'0')*10 + int(payload[i+2]-'0')
			bb.append(v, 10)
			i += 3
		}
		if len(payload)-i == 2 {
			v := int(payload[i]-'0')*10 + int(payload[i+1]-'0')
			bb.append(v, 7)
		} else if len(payload)-i == 1 {
			bb.append(int(payload[i]-'0'), 4)
		}
	case testQRAlphanumeric:
		bb.append(0b0010, 4)
		bb.append(len(payload), alphaBits)
		idx := func(c byte) int {
			p := strings.IndexByte(qrAlphaTable, c)
			if p < 0 {
				t.Fatalf("invalid alphanumeric char %q", c)
			}
			return p
		}
		i := 0
		for i+2 <= len(payload) {
			bb.append(idx(payload[i])*45+idx(payload[i+1]), 11)
			i += 2
		}
		if i < len(payload) {
			bb.append(idx(payload[i]), 6)
		}
	case testQRByte:
		raw := []byte(payload)
		bb.append(0b0100, 4)
		bb.append(len(raw), byteBits)
		for _, b := range raw {
			bb.append(int(b), 8)
		}
	}

	capBits := totalDataCW * 8
	if len(bb.bits) > capBits {
		t.Fatalf("payload too large for V%d EC=%d: %d > %d bits", ver, ecIdx, len(bb.bits), capBits)
	}
	term := min(4, capBits-len(bb.bits))
	bb.append(0, term)
	for len(bb.bits)%8 != 0 {
		bb.append(0, 1)
	}
	dataCW := bb.bytes()
	for pad := 0; len(dataCW) < totalDataCW; pad++ {
		if pad%2 == 0 {
			dataCW = append(dataCW, 0xEC)
		} else {
			dataCW = append(dataCW, 0x11)
		}
	}

	// Split into blocks, compute RS EC, and interleave.
	numBlocks := spec.g1Blocks + spec.g2Blocks
	dataBlocks := make([][]byte, numBlocks)
	ecBlocks := make([][]byte, numBlocks)
	pos := 0
	for i := 0; i < numBlocks; i++ {
		dLen := spec.g1DataCW
		if i >= spec.g1Blocks {
			dLen = spec.g2DataCW
		}
		dataBlocks[i] = dataCW[pos : pos+dLen]
		ecBlocks[i] = testRSEncode(dataBlocks[i], spec.ecPerBlock)
		pos += dLen
	}
	var interleaved []byte
	maxD := max(spec.g1DataCW, spec.g2DataCW)
	for col := 0; col < maxD; col++ {
		for b := 0; b < numBlocks; b++ {
			if col < len(dataBlocks[b]) {
				interleaved = append(interleaved, dataBlocks[b][col])
			}
		}
	}
	for col := 0; col < spec.ecPerBlock; col++ {
		for b := 0; b < numBlocks; b++ {
			interleaved = append(interleaved, ecBlocks[b][col])
		}
	}

	dim := 4*ver + 17
	mat := make([]bool, dim*dim)
	fm := buildFunctionMask(ver, dim)

	// Draw finder patterns.
	drawFinder := func(r0, c0 int) {
		for dr := 0; dr < 7; dr++ {
			for dc := 0; dc < 7; dc++ {
				dark := dr == 0 || dr == 6 || dc == 0 || dc == 6 || (dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4)
				mat[(r0+dr)*dim+(c0+dc)] = dark
			}
		}
	}
	drawFinder(0, 0)
	drawFinder(0, dim-7)
	drawFinder(dim-7, 0)

	// Timing patterns.
	for i := 8; i < dim-8; i++ {
		dark := i%2 == 0
		mat[6*dim+i] = dark
		mat[i*dim+6] = dark
	}
	// Dark module.
	mat[(dim-8)*dim+8] = true

	// Alignment patterns.
	coords := qrAlignCoords[ver]
	for _, r := range coords {
		for _, c := range coords {
			if (r == 6 && c == 6) || (r == 6 && c == dim-7) || (r == dim-7 && c == 6) {
				continue
			}
			for dr := -2; dr <= 2; dr++ {
				for dc := -2; dc <= 2; dc++ {
					dark := absInt(dr) == 2 || absInt(dc) == 2 || (dr == 0 && dc == 0)
					mat[(r+dr)*dim+(c+dc)] = dark
				}
			}
		}
	}

	// Version info (V7..V10).
	if ver >= 7 {
		vBits := testQRVersionBits[ver]
		for i := 0; i < 18; i++ {
			bit := (vBits>>uint(i))&1 == 1
			r := i / 3
			c := dim - 11 + (i % 3)
			mat[r*dim+c] = bit
			mat[c*dim+r] = bit
		}
	}

	// Format info.
	ecBits := [4]uint16{0b01, 0b00, 0b11, 0b10}[ecIdx]
	fmtVal := (ecBits << 3) | uint16(mask)
	var fmtCode uint16
	for _, ent := range qrFormatDecodeTable {
		if ent[1] == fmtVal {
			fmtCode = ent[0]
			break
		}
	}
	// Copy 1: bit 14 at (8,0) .. bit 0 at (0,8)
	copy1Coords := [15][2]int{
		{8, 0}, {8, 1}, {8, 2}, {8, 3}, {8, 4}, {8, 5}, {8, 7}, {8, 8},
		{7, 8}, {5, 8}, {4, 8}, {3, 8}, {2, 8}, {1, 8}, {0, 8},
	}
	for i, rc := range copy1Coords {
		mat[rc[0]*dim+rc[1]] = (fmtCode>>uint(14-i))&1 == 1
	}
	// Copy 2: bit 14..8 at (dim-1..dim-7, 8), bit 7..0 at (8, dim-8..dim-1)
	for i := 0; i < 7; i++ {
		mat[(dim-1-i)*dim+8] = (fmtCode>>uint(14-i))&1 == 1
	}
	for i := 0; i < 8; i++ {
		mat[8*dim+(dim-8+i)] = (fmtCode>>uint(7-i))&1 == 1
	}

	// Place masked data+EC bits.
	bitIdx := 0
	totalBits := len(interleaved) * 8
	up := true
	for col := dim - 1; col > 0; col -= 2 {
		if col == 6 {
			col--
		}
		for i := 0; i < dim; i++ {
			r := i
			if up {
				r = dim - 1 - i
			}
			for dx := 0; dx < 2; dx++ {
				c := col - dx
				if fm[r*dim+c] {
					continue
				}
				var bit bool
				if bitIdx < totalBits {
					bit = (interleaved[bitIdx>>3]>>uint(7-(bitIdx&7)))&1 == 1
					bitIdx++
				}
				if qrMaskBit(mask, r, c) {
					bit = !bit
				}
				mat[r*dim+c] = bit
			}
		}
		up = !up
	}
	return mat, dim
}

func renderQRImage(mat []bool, dim, modPx, quiet int, invert bool) *image.NRGBA {
	size := (dim + 2*quiet) * modPx
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	fg := color.NRGBA{R: 15, G: 15, B: 18, A: 255}
	bg := color.NRGBA{R: 250, G: 250, B: 252, A: 255}
	if invert {
		fg, bg = bg, fg
	}
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetNRGBA(x, y, bg)
		}
	}
	for r := 0; r < dim; r++ {
		for c := 0; c < dim; c++ {
			if !mat[r*dim+c] {
				continue
			}
			y0 := (r + quiet) * modPx
			x0 := (c + quiet) * modPx
			for dy := 0; dy < modPx; dy++ {
				for dx := 0; dx < modPx; dx++ {
					img.SetNRGBA(x0+dx, y0+dy, fg)
				}
			}
		}
	}
	return img
}

func rotateNRGBA90(src *image.NRGBA) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.SetNRGBA(h-1-y, x, src.NRGBAAt(x, y))
		}
	}
	return dst
}

func TestDecodeQRCodeModesVersionsAndErrorCorrection(t *testing.T) {
	cases := []struct {
		name    string
		payload string
		ver     int
		ecIdx   int
		mask    int
		mode    testQRMode
	}{
		{"V1-Numeric-L", "012345678901234567", 1, 0, 0, testQRNumeric},
		{"V2-Alphanumeric-M", "HTTPS://AICSIY.APP/QR-TEST", 2, 1, 2, testQRAlphanumeric},
		{"V3-Byte-URL-Q", "https://github.com/KHWLGH/aicsiy", 3, 2, 3, testQRByte},
		{"V4-Byte-UTF8-M", "你好世界 aicsiy 纯Go二维码识别", 4, 1, 5, testQRByte},
		{"V7-Byte-MultiBlock-Q", "https://example.com/gallery/photo?id=20261225&lang=zh-Hans&mode=dual-page", 7, 2, 4, testQRByte},
		{"V10-Byte-16BitLen-H", strings.Repeat("AICSIY-WAVE2-QR10-", 5) + "END", 10, 3, 7, testQRByte},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mat, dim := buildTestQRMatrix(t, tc.payload, tc.ver, tc.ecIdx, tc.mask, tc.mode)
			img := renderQRImage(mat, dim, 6, 4, false)
			res, err := DecodeQRCodeInfo(img)
			if err != nil {
				t.Fatalf("DecodeQRCodeInfo failed: %v", err)
			}
			if res.Text != tc.payload || res.Version != tc.ver {
				t.Fatalf("got (text=%q ver=%d ec=%s), want (text=%q ver=%d)", res.Text, res.Version, res.ECLevel, tc.payload, tc.ver)
			}
		})
	}
}

func TestDecodeQRCodeRotationsInvertedAndDamageRecovery(t *testing.T) {
	payload := "https://aicsiy.dev/wave2/qr-recovery"
	mat, dim := buildTestQRMatrix(t, payload, 5, 3, 1, testQRByte) // V5 EC=H (max recovery)

	// 1. Corrupt a 3x3 patch in the middle of the data region -> RS must still recover cleanly!
	corrupted := append([]bool(nil), mat...)
	for r := dim/2 - 1; r <= dim/2+1; r++ {
		for c := dim/2 - 1; c <= dim/2+1; c++ {
			corrupted[r*dim+c] = !corrupted[r*dim+c]
		}
	}
	imgDamaged := renderQRImage(corrupted, dim, 6, 4, false)
	if got, err := DecodeQRCode(imgDamaged); err != nil || got != payload {
		t.Fatalf("Reed-Solomon recovery failed: got=%q err=%v", got, err)
	}

	// 2. Rotations: 90, 180, 270 degrees.
	img := renderQRImage(mat, dim, 6, 4, false)
	for rot := 1; rot <= 3; rot++ {
		img = rotateNRGBA90(img)
		if got, err := DecodeQRCode(img); err != nil || got != payload {
			t.Fatalf("rotation %d° failed: got=%q err=%v", rot*90, got, err)
		}
	}

	// 3. Inverted white-on-black QR code.
	inv := renderQRImage(mat, dim, 6, 4, true)
	if got, err := DecodeQRCode(inv); err != nil || got != payload {
		t.Fatalf("inverted QR failed: got=%q err=%v", got, err)
	}

	// 4. Mild perspective / rotation tilt (12 degrees) with uneven gradient lighting.
	orig := renderQRImage(mat, dim, 8, 5, false)
	ob := orig.Bounds()
	w, h := ob.Dx()+120, ob.Dy()+120
	tilted := image.NewNRGBA(image.Rect(0, 0, w, h))
	angle := 12.0 * math.Pi / 180.0
	ca, sa := math.Cos(angle), math.Sin(angle)
	cx, cy := float64(w)/2, float64(h)/2
	ocx, ocy := float64(ob.Dx())/2, float64(ob.Dy())/2
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			sx := int(math.Round(dx*ca + dy*sa + ocx))
			sy := int(math.Round(-dx*sa + dy*ca + ocy))
			val := 235 - (x*55)/w // uneven lighting gradient across the frame
			if sx >= 0 && sx < ob.Dx() && sy >= 0 && sy < ob.Dy() {
				if orig.NRGBAAt(sx, sy).R < 128 {
					val = 25 + (x*35)/w
				}
			}
			tilted.SetNRGBA(x, y, color.NRGBA{R: uint8(val), G: uint8(val), B: uint8(val), A: 255})
		}
	}
	if got, err := DecodeQRCode(tilted); err != nil || got != payload {
		t.Fatalf("tilted + uneven lighting QR failed: got=%q err=%v", got, err)
	}

	// 5. Non-QR blank / noise image returns ErrQRNotFound.
	blank := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	if _, err := DecodeQRCode(blank); err != ErrQRNotFound {
		t.Fatalf("expected ErrQRNotFound for blank image, got %v", err)
	}
}
