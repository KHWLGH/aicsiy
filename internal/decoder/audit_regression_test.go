package decoder

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
)

func buildTestBombPNG(w, h uint32, withHDRCICP bool) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	writeChunk := func(typ string, payload []byte) {
		_ = binary.Write(&buf, binary.BigEndian, uint32(len(payload)))
		var body bytes.Buffer
		body.WriteString(typ)
		body.Write(payload)
		buf.Write(body.Bytes())
		_ = binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(body.Bytes()))
	}
	var ihdr [13]byte
	binary.BigEndian.PutUint32(ihdr[0:4], w)
	binary.BigEndian.PutUint32(ihdr[4:8], h)
	ihdr[8], ihdr[9] = 16, 6 // 16-bit RGBA
	writeChunk("IHDR", ihdr[:])
	if withHDRCICP {
		writeChunk("cICP", []byte{9, 16, 0, 1}) // BT.2020 + PQ
	}
	writeChunk("IEND", nil)
	return buf.Bytes()
}

func buildTestBombTIFF(w, h uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{'I', 'I', 0x2A, 0x00})
	_ = binary.Write(&buf, binary.LittleEndian, uint32(8))
	entries := [][4]uint32{
		{256, 4, 1, w},  // ImageWidth
		{257, 4, 1, h},  // ImageLength
		{258, 3, 1, 8},  // BitsPerSample
		{259, 3, 1, 1},  // Compression = None
		{262, 3, 1, 1},  // Photometric = BlackIsZero
		{273, 4, 1, 16}, // StripOffsets
		{277, 3, 1, 1},  // SamplesPerPixel
		{278, 4, 1, h},  // RowsPerStrip
		{279, 4, 1, 16}, // StripByteCounts
	}
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(entries)))
	for _, e := range entries {
		_ = binary.Write(&buf, binary.LittleEndian, uint16(e[0]))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(e[1]))
		_ = binary.Write(&buf, binary.LittleEndian, e[2])
		_ = binary.Write(&buf, binary.LittleEndian, e[3])
	}
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	return buf.Bytes()
}

func TestDecompressionBombGuardsAllEntryPoints(t *testing.T) {
	dir := t.TempDir()

	// 1. HDR PNG cICP bomb (40000x40000) must be rejected BEFORE image.Decode in Decode, DecodeThumbnail, and DecodeSource.
	hdrBombPath := filepath.Join(dir, "hdr_bomb.png")
	if err := os.WriteFile(hdrBombPath, buildTestBombPNG(40000, 40000, true), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(context.Background(), hdrBombPath); err == nil || !strings.Contains(err.Error(), "exceed safe decode limit") {
		t.Fatalf("Decode(HDR PNG bomb) expected bounds error, got %v", err)
	}
	if _, err := DecodeThumbnail(context.Background(), hdrBombPath, 128); err == nil || !strings.Contains(err.Error(), "exceed safe decode limit") {
		t.Fatalf("DecodeThumbnail(HDR PNG bomb) expected bounds error, got %v", err)
	}
	if _, _, err := DecodeSource(context.Background(), hdrBombPath); err == nil || !strings.Contains(err.Error(), "exceed safe decode limit") {
		t.Fatalf("DecodeSource(HDR PNG bomb) expected bounds error, got %v", err)
	}

	// 2. TIFF bomb (40000x40000) rejected by checkTIFFConfigBounds / decodeTIFFPage / DecodeThumbnail / DecodeSourcePage.
	tiffBomb := buildTestBombTIFF(40000, 40000)
	if err := checkTIFFConfigBounds(bytes.NewReader(tiffBomb)); err == nil {
		t.Fatal("checkTIFFConfigBounds must reject 40000x40000 TIFF")
	}
	tiffBombPath := filepath.Join(dir, "bomb.tif")
	if err := os.WriteFile(tiffBombPath, tiffBomb, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := decodeTIFFPage(tiffBombPath, tiffBomb, int64(len(tiffBomb)), 0); err == nil {
		t.Fatal("decodeTIFFPage must reject 40000x40000 TIFF")
	}
	if _, err := DecodeThumbnail(context.Background(), tiffBombPath, 128); err == nil {
		t.Fatal("DecodeThumbnail must reject 40000x40000 TIFF")
	}
	if _, _, err := DecodeSourcePage(context.Background(), tiffBombPath, 0); err == nil {
		t.Fatal("DecodeSourcePage must reject 40000x40000 TIFF")
	}

	// 3. OpenEXR excessive channel count (> exrMaxChannels) and excessive chunk size (> exrMaxChunkBytes).
	var chBuf bytes.Buffer
	for i := 0; i <= exrMaxChannels; i++ {
		chBuf.WriteString("C")
		chBuf.WriteByte(0)
		_ = binary.Write(&chBuf, binary.LittleEndian, int32(exrPixelFloat))
		chBuf.Write(make([]byte, 12))
	}
	chBuf.WriteByte(0)
	if _, err := parseEXRChannels(chBuf.Bytes()); err == nil {
		t.Fatal("parseEXRChannels must reject > exrMaxChannels channels")
	}

	// Chunk size overflow / > 64MiB per worker check inside decodeChunk.
	d := exrChunkDecoder{
		header:      &exrHeader{compression: exrCompZIP},
		width:       16384,
		sampleBytes: 1024 * 4, // 4096 B/px * 16384 * 16 = 1 GiB/chunk!
	}
	if err := d.decodeChunk(context.Background(), make([]byte, 32), exrChunk{x: 0, y: 0, w: 16384, h: 16, start: 0, end: 16}, getEXRScratch()); err == nil {
		t.Fatal("decodeChunk must reject >64MiB chunk payload before unpacking")
	}

	// 4. Animated WebP 16384x16384 pixel bomb (268MP > 128MP) and huge ANMF sub-frame bomb.
	makeWebPAnimHeader := func(cw, ch, fw, fh uint32) []byte {
		var body bytes.Buffer
		writeChunk := func(tag string, p []byte) {
			body.WriteString(tag)
			_ = binary.Write(&body, binary.LittleEndian, uint32(len(p)))
			body.Write(p)
			if len(p)&1 == 1 {
				body.WriteByte(0)
			}
		}
		var vp8x [10]byte
		vp8x[0] = 0x02 // Animation
		cw1, ch1 := cw-1, ch-1
		vp8x[4], vp8x[5], vp8x[6] = byte(cw1), byte(cw1>>8), byte(cw1>>16)
		vp8x[7], vp8x[8], vp8x[9] = byte(ch1), byte(ch1>>8), byte(ch1>>16)
		writeChunk("VP8X", vp8x[:])
		writeChunk("ANIM", []byte{0, 0, 0, 0, 0, 0})
		var anmf [24]byte
		fw1, fh1 := fw-1, fh-1
		anmf[6], anmf[7], anmf[8] = byte(fw1), byte(fw1>>8), byte(fw1>>16)
		anmf[9], anmf[10], anmf[11] = byte(fh1), byte(fh1>>8), byte(fh1>>16)
		anmf[12] = 100
		writeChunk("ANMF", anmf[:])

		var riff bytes.Buffer
		riff.WriteString("RIFF")
		_ = binary.Write(&riff, binary.LittleEndian, uint32(4+body.Len()))
		riff.WriteString("WEBP")
		riff.Write(body.Bytes())
		return riff.Bytes()
	}

	webpCanvasBomb := makeWebPAnimHeader(16384, 16384, 16, 16)
	if _, _, _, _, err := parseWebPAnimIndex(webpCanvasBomb); err == nil {
		t.Fatal("parseWebPAnimIndex must reject 16384x16384 animated WebP bomb")
	}
	if _, _, _, _, err := decodeWebPAnimationFrames(context.Background(), webpCanvasBomb, 1); err == nil {
		t.Fatal("decodeWebPAnimationFrames must reject 16384x16384 animated WebP bomb")
	}

	webpSubFrameBomb := makeWebPAnimHeader(16, 16, 16384, 16384)
	if _, _, _, _, err := parseWebPAnimIndex(webpSubFrameBomb); err == nil {
		t.Fatal("parseWebPAnimIndex must reject 16384x16384 ANMF sub-frame bomb")
	}
	if _, _, _, _, err := decodeWebPAnimationFrames(context.Background(), webpSubFrameBomb, 1); err == nil {
		t.Fatal("decodeWebPAnimationFrames must reject 16384x16384 ANMF sub-frame bomb")
	}
}

func TestAssetConcurrentAccessAndEstimatedBytesAccounting(t *testing.T) {
	// 1. Multi-frame animation with Thumb + Preview must still count all decoded frames in EstimatedBytes().
	const w, h, nFrames = 200, 150, 20
	frames := make([]image.Image, nFrames)
	delays := make([]float64, nFrames)
	for i := range frames {
		frames[i] = image.NewRGBA(image.Rect(0, 0, w, h))
		delays[i] = 0.05
	}
	animAsset := &Asset{
		Format:      FormatGIFAnimated,
		Width:       w,
		Height:      h,
		AnimDecoder: NewFrameSequenceDecoder(frames, delays),
		Thumb:       image.NewNRGBA(image.Rect(0, 0, 128, 96)),
		Preview:     image.NewNRGBA(image.Rect(0, 0, 200, 150)),
	}
	wantMinAnim := int64(nFrames) * w * h * 4
	if got := animAsset.EstimatedBytes(); got < wantMinAnim {
		t.Fatalf("animated Asset.EstimatedBytes() = %d, want >= %d (must not skip AnimDecoder when Thumb/Preview exist)", got, wantMinAnim)
	}
	animAsset.Close()
	if got := animAsset.EstimatedBytes(); got >= wantMinAnim {
		t.Fatalf("after Close(), EstimatedBytes() = %d, expected animation frames released", got)
	}

	// 2. Multi-page retained raw bytes + rasterTiles + floatLevels accounting.
	mpAsset := AssetFromImage("mp.tif", FormatTIFF, "TIFF", 1024, image.NewRGBA(image.Rect(0, 0, 32, 32)))
	mpAsset.PageCount = 2
	mpAsset.pageRawBytes = 10 << 20
	mpAsset.loadPage = func(page int) (*Asset, error) {
		return AssetFromImage("mp.tif", FormatTIFF, "TIFF", 1024, image.NewRGBA(image.Rect(0, 0, 32, 32))), nil
	}
	baseEst := mpAsset.EstimatedBytes()
	if baseEst < 10<<20 {
		t.Fatalf("multi-page Asset.EstimatedBytes() = %d, expected >= 10 MiB retained raw bytes", baseEst)
	}
	mpAsset.mu.Lock()
	mpAsset.rasterTiles = map[[2]int]*ui.Bitmap{{0, 0}: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 128, 128)))}
	mpAsset.floatLevels = map[int]*ui.Bitmap{0: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 64, 64)))}
	mpAsset.mu.Unlock()
	withExtra := mpAsset.EstimatedBytes()
	wantDelta := int64(128*128*4 + 64*64*8)
	if withExtra < baseEst+wantDelta {
		t.Fatalf("EstimatedBytes did not account for rasterTiles+floatLevels: before=%d after=%d wantDelta>=%d", baseEst, withExtra, wantDelta)
	}

	// 2b. StreamingWebPDecoder seek parity & O(1) EstimatedBytes accounting.
	makeSolidVP8L := func(w, h int, r, g, b, a uint8) []byte {
		var bits uint64
		var nb uint
		var out []byte
		put := func(v uint64, n uint) {
			bits |= (v & ((1 << n) - 1)) << nb
			nb += n
			for nb >= 8 {
				out = append(out, byte(bits))
				bits >>= 8
				nb -= 8
			}
		}
		put(0x2F, 8)
		put(uint64(w-1), 14)
		put(uint64(h-1), 14)
		put(1, 1)
		put(0, 3)
		put(0, 1)
		put(0, 1)
		put(0, 1)
		write1 := func(sym uint8) {
			put(1, 1)
			put(0, 1)
			put(1, 1)
			put(uint64(sym), 8)
		}
		write1(g)
		write1(r)
		write1(b)
		write1(a)
		write1(0)
		if nb > 0 {
			out = append(out, byte(bits))
		}
		return out
	}
	wrapVP8LChunk := func(vp8l []byte) []byte {
		var b bytes.Buffer
		b.WriteString("VP8L")
		_ = binary.Write(&b, binary.LittleEndian, uint32(len(vp8l)))
		b.Write(vp8l)
		if len(vp8l)&1 == 1 {
			b.WriteByte(0)
		}
		return b.Bytes()
	}
	streamMeta := []webpFrameMeta{
		{fx: 0, fy: 0, fw: 8, fh: 8, dur: 50 * time.Millisecond, noBlend: true, chunks: wrapVP8LChunk(makeSolidVP8L(8, 8, 255, 0, 0, 255))},
		{fx: 0, fy: 0, fw: 8, fh: 8, dur: 50 * time.Millisecond, noBlend: true, chunks: wrapVP8LChunk(makeSolidVP8L(8, 8, 0, 255, 0, 255))},
		{fx: 0, fy: 0, fw: 8, fh: 8, dur: 50 * time.Millisecond, noBlend: true, chunks: wrapVP8LChunk(makeSolidVP8L(8, 8, 0, 0, 255, 255))},
	}
	sdec, err := newStreamingWebPDecoder(8, 8, 0, streamMeta, nil)
	if err != nil {
		t.Fatalf("newStreamingWebPDecoder failed: %v", err)
	}
	if px2 := sdec.FrameImageAt(2).(*image.RGBA).RGBAAt(2, 2); px2.B != 255 || px2.R != 0 {
		t.Fatalf("StreamingWebPDecoder seek forward to frame 2 got %+v, want blue", px2)
	}
	if px1 := sdec.FrameImageAt(1).(*image.RGBA).RGBAAt(2, 2); px1.G != 255 || px1.B != 0 {
		t.Fatalf("StreamingWebPDecoder seek backward to frame 1 got %+v, want green", px1)
	}
	streamAsset := &Asset{
		Format:      FormatWebPAnimated,
		FileSize:    4096,
		Width:       8,
		Height:      8,
		AnimDecoder: sdec,
		Thumb:       image.NewNRGBA(image.Rect(0, 0, 8, 8)),
		Preview:     image.NewNRGBA(image.Rect(0, 0, 8, 8)),
	}
	if got := streamAsset.EstimatedBytes(); got < 4096+8*8*4*3 {
		t.Fatalf("StreamingWebPDecoder Asset.EstimatedBytes() = %d, want >= %d", got, 4096+8*8*4*3)
	}

	// 3. Concurrent DisplayBitmap / EstimatedBytes / LoadPage / Close stress test.
	baseImg := image.NewRGBA(image.Rect(0, 0, 256, 256))
	raceAsset := AssetFromImage("race.png", FormatPNG, "PNG", 4096, baseImg)
	raceAsset.PageCount = 2
	raceAsset.pageRawBytes = 4096
	raceAsset.loadPage = func(page int) (*Asset, error) {
		return AssetFromImage("race.png", FormatPNG, "PNG", 4096, image.NewRGBA(image.Rect(0, 0, 16, 16))), nil
	}
	var wg sync.WaitGroup
	wg.Add(4)
	go func() {
		defer wg.Done()
		for i := 0; i < 64; i++ {
			_ = raceAsset.DisplayBitmap(float64(uint(1) << (i % 5)))
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 64; i++ {
			_ = raceAsset.EstimatedBytes()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 32; i++ {
			if raceAsset.HasPages() {
				_, _ = raceAsset.LoadPage(1)
			}
		}
	}()
	go func() {
		defer wg.Done()
		time.Sleep(time.Millisecond)
		raceAsset.Close()
	}()
	wg.Wait()
}

func TestOversizedCICPAndEXRFloatBitmapsGPU16Parity(t *testing.T) {
	// 1. Oversized 13000x32 16-bit PQ CICP asset must clamp safely and downsample without cropping.
	const ow, oh = 13000, 32
	pq16 := image.NewNRGBA64(image.Rect(0, 0, ow, oh))
	for y := 0; y < oh; y++ {
		for x := 0; x < ow; x++ {
			// Left half dark, right half bright PQ white so cropping vs downsampling is unmistakable.
			if x >= ow/2 {
				pq16.SetNRGBA64(x, y, color.NRGBA64{R: 0xC000, G: 0xC000, B: 0xC000, A: 0xFFFF})
			} else {
				pq16.SetNRGBA64(x, y, color.NRGBA64{R: 0x1000, G: 0x1000, B: 0x1000, A: 0xFFFF})
			}
		}
	}
	cicpAsset := AssetFromCICP("wide_hdr.png", FormatPNG, "PNG", 1024, pq16, 9, 16)
	if !cicpAsset.Oversized || cicpAsset.OrigWidth != ow || cicpAsset.OrigHeight != oh {
		t.Fatalf("expected Oversized=true Orig=%dx%d, got Oversized=%v Orig=%dx%d", ow, oh, cicpAsset.Oversized, cicpAsset.OrigWidth, cicpAsset.OrigHeight)
	}
	if cicpAsset.Width > gpuSafeMaxDim || cicpAsset.Height > gpuSafeMaxDim {
		t.Fatalf("CICP display texture exceeded GPU cap: %dx%d", cicpAsset.Width, cicpAsset.Height)
	}
	// Verify packCICP16Level0 downsamples rather than cropping the left half!
	packed := packCICP16Level0(pq16, cicpAsset.Width, cicpAsset.Height)
	rightIdx := ((cicpAsset.Height/2)*cicpAsset.Width + (cicpAsset.Width - 2)) * 8
	rightR16 := binary.LittleEndian.Uint16(packed[rightIdx:])
	if rightR16 < 0xA000 {
		t.Fatalf("packCICP16Level0 cropped oversized CICP instead of downsampling: right edge R16=%#x, want >=0xA000", rightR16)
	}
	// Verify CICPBitmap cascade works across deep zoom-out levels and populates tail cache.
	if b8 := cicpAsset.CICPBitmap(8); b8 == nil {
		t.Fatal("CICPBitmap(8) returned nil")
	}

	// 2. Oversized 16384x32 OpenEXR (where AssetFromImage sets Width=16384 with fullRaster while base=12288x24!).
	const exrW, exrH = 16384, 32
	lin := radiance.New(exrW, exrH)
	for y := 0; y < exrH; y++ {
		for x := 0; x < exrW; x++ {
			i := y*exrW + x
			if x >= exrW/2 {
				lin.R[i], lin.G[i], lin.B[i], lin.A[i] = 4.0, 2.0, 1.0, 1.0
			} else {
				lin.R[i], lin.G[i], lin.B[i], lin.A[i] = 0.2, 0.2, 0.2, 1.0
			}
		}
	}
	exrAsset := AssetFromImage("hdri_16k.exr", FormatEXR, "OpenEXR", 4096, lin)
	if exrAsset.base.Rect.Dx() > gpuSafeMaxDim {
		t.Fatalf("EXR base exceeded GPU cap: %dx%d", exrAsset.base.Rect.Dx(), exrAsset.base.Rect.Dy())
	}
	// Even with Width=16384 != base.Rect.Dx()=12288, FloatBitmap must return GPU-safe matched dimensions!
	fb0 := exrAsset.FloatBitmap(1)
	if fb0 == nil {
		t.Fatal("FloatBitmap(1) returned nil")
	}
	fbw, fbh := fb0.Size()
	if fbw > gpuSafeMaxDim || fbh > gpuSafeMaxDim || fbw != exrAsset.base.Rect.Dx() || fbh != exrAsset.base.Rect.Dy() {
		t.Fatalf("FloatBitmap(1) size=%dx%d mismatched GPU-safe base=%dx%d", fbw, fbh, exrAsset.base.Rect.Dx(), exrAsset.base.Rect.Dy())
	}
	// Verify downsampleLinearFloat preserved the bright right half (not stride-scrambled or cropped).
	dr, _, _, _ := downsampleLinearFloat(lin.R, lin.G, lin.B, lin.A, exrW, exrH, fbw, fbh)
	if got := dr[(fbh/2)*fbw+(fbw-2)]; got < 3.5 || got > 4.5 {
		t.Fatalf("oversized EXR right-half radiance=%v, want ~4.0", got)
	}
	// Deep zoom-out FloatBitmap(16) cascades cleanly from floatTail.
	fb16 := exrAsset.FloatBitmap(16)
	if fb16 == nil {
		t.Fatal("FloatBitmap(16) returned nil")
	}
	if w16, _ := fb16.Size(); w16 <= 0 || w16 >= fbw {
		t.Fatalf("unexpected FloatBitmap(16) width %d (base %d)", w16, fbw)
	}
	if exrAsset.EstimatedBytes() <= 0 {
		t.Fatal("expected positive EstimatedBytes on EXR asset")
	}
}

func TestHalveLinearFloatAlphaHaloAndNegativeScRGB(t *testing.T) {
	// 1. Transparent HDR edge: opaque black (R=0, A=0.89) adjacent to semi-transparent white (R=0.1, A=0.1)
	// adjacent to transparent (R=0, A=0). Unfiltered max straight R is 1.0; old Catmull-Rom drove r/a -> 90.0!
	const w, h = 8, 8
	sr := make([]float32, w*h)
	sg := make([]float32, w*h)
	sb := make([]float32, w*h)
	sa := make([]float32, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			switch x {
			case 1:
				sr[i], sg[i], sb[i], sa[i] = 0, 0, 0, 0.89
			case 2:
				sr[i], sg[i], sb[i], sa[i] = 0.1, 0.1, 0.1, 0.1
			default:
				sr[i], sg[i], sb[i], sa[i] = 0, 0, 0, 0
			}
		}
	}
	dr, dg, db, da, dw, dh := halveLinearFloat(sr, sg, sb, sa, w, h)
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			i := y*dw + x
			if da[i] <= 1e-4 {
				if dr[i] != 0 || dg[i] != 0 || db[i] != 0 || da[i] != 0 {
					t.Fatalf("near-zero alpha pixel (%d,%d) not zeroed: rgba=(%v,%v,%v,%v)", x, y, dr[i], dg[i], db[i], da[i])
				}
				continue
			}
			straightR := dr[i] / da[i]
			if straightR > 1.001 || straightR < -0.001 {
				t.Fatalf("HDR alpha halo explosion at (%d,%d): r=%v a=%v straightR=%v (want <=1.0)", x, y, dr[i], da[i], straightR)
			}
		}
	}

	// 2. Wide-gamut negative scRGB (e.g. BT.2020/P3 saturated green with R=-0.25, G=1.15, B=-0.08) MUST NOT clip to 0!
	sr2 := make([]float32, w*h)
	sg2 := make([]float32, w*h)
	sb2 := make([]float32, w*h)
	for i := range sr2 {
		sr2[i], sg2[i], sb2[i] = -0.25, 1.15, -0.08
	}
	dr2, dg2, db2, _, dw2, dh2 := halveLinearFloat(sr2, sg2, sb2, nil, w, h)
	mid := (dh2/2)*dw2 + (dw2 / 2)
	if math.Abs(float64(dr2[mid]-(-0.25))) > 1e-4 || math.Abs(float64(dg2[mid]-1.15)) > 1e-4 || math.Abs(float64(db2[mid]-(-0.08))) > 1e-4 {
		t.Fatalf("negative scRGB clipped or drifted: got (%v, %v, %v), want (-0.25, 1.15, -0.08)", dr2[mid], dg2[mid], db2[mid])
	}

	// 3. Positive-only sharp step must still clamp negative Catmull-Rom ringing to 0.
	sr3 := make([]float32, w*h)
	sg3 := make([]float32, w*h)
	sb3 := make([]float32, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x >= 4 {
				sr3[y*w+x] = 50.0
			}
		}
	}
	dr3, _, _, _, _, _ := halveLinearFloat(sr3, sg3, sb3, nil, w, h)
	for i, v := range dr3 {
		if v < 0 {
			t.Fatalf("positive-only HDR image rang negative at idx %d: %v", i, v)
		}
	}
}

func TestCURThumbnailAndSourcePage0Export(t *testing.T) {
	var pngBuf bytes.Buffer
	icon := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for i := 0; i < len(icon.Pix); i += 4 {
		icon.Pix[i+0], icon.Pix[i+1], icon.Pix[i+2], icon.Pix[i+3] = 20, 210, 90, 255
	}
	if err := png.Encode(&pngBuf, icon); err != nil {
		t.Fatal(err)
	}
	cur := make([]byte, 6+16+pngBuf.Len())
	binary.LittleEndian.PutUint16(cur[0:2], 0)
	binary.LittleEndian.PutUint16(cur[2:4], 2) // CUR type = 2
	binary.LittleEndian.PutUint16(cur[4:6], 1)
	cur[6], cur[7] = 16, 16
	binary.LittleEndian.PutUint16(cur[10:12], 5) // hotspot X
	binary.LittleEndian.PutUint16(cur[12:14], 7) // hotspot Y
	binary.LittleEndian.PutUint32(cur[14:18], uint32(pngBuf.Len()))
	binary.LittleEndian.PutUint32(cur[18:22], 22)
	copy(cur[22:], pngBuf.Bytes())

	p := filepath.Join(t.TempDir(), "cursor.cur")
	if err := os.WriteFile(p, cur, 0o644); err != nil {
		t.Fatal(err)
	}
	thumb, err := DecodeThumbnail(context.Background(), p, 64)
	if err != nil || thumb == nil {
		t.Fatalf("DecodeThumbnail(.cur) failed: thumb=%v err=%v", thumb, err)
	}
	if got := thumb.NRGBAAt(8, 8); got.G < 180 || got.A != 255 {
		t.Fatalf("DecodeThumbnail(.cur) wrong pixel: %+v", got)
	}
	srcImg, fmtGot, err := DecodeSourcePage(context.Background(), p, 0)
	if err != nil || srcImg == nil || fmtGot != FormatICO {
		t.Fatalf("DecodeSourcePage(.cur, 0) failed: fmt=%v img=%v err=%v", fmtGot, srcImg, err)
	}
	if srcImg.Bounds().Dx() != 16 || srcImg.Bounds().Dy() != 16 {
		t.Fatalf("DecodeSourcePage(.cur, 0) bounds=%v, want 16x16", srcImg.Bounds())
	}
}

func TestSVGNormalizerPreservesStyleSheetTransformsAndLiftsInline(t *testing.T) {
	raw := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100">
		<style>.rot { fill: red; transform: rotate(45deg) translate(10px, 20px); } .reset { transform: none; }</style>
		<rect class="rot" width="20" height="20"/>
		<rect style="fill: blue; transform: translate(5px, 6px)" width="10" height="10"/>
	</svg>`)
	out := string(normalizeSVGData(raw))
	if !strings.Contains(out, "transform:rotate(45) translate(10, 20)") {
		t.Fatalf("expected <style> transform preserved and normalized, got:\n%s", out)
	}
	if !strings.Contains(out, "transform:none") {
		t.Fatalf("expected <style> transform:none preserved, got:\n%s", out)
	}
	if !strings.Contains(out, `transform="translate(5, 6)"`) {
		t.Fatalf("expected inline style transform lifted to SVG transform attribute, got:\n%s", out)
	}
}

func TestOversizedFullRasterICCParity(t *testing.T) {
	// Tall 8x13000 Display P3 image (>12288px, <64MP) keeps fullRaster for zoom tiles.
	// Both overview (asset.base) and zoom tiles (asset.fullRaster) must receive identical Display P3 -> sRGB color management!
	const w, h = 8, 13000
	src := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// Saturated Display P3 green (0, 255, 0) shifts R/B noticeably when mapped to sRGB,
			// or saturated P3 color (200, 100, 50) maps distinctly from sRGB.
			src.SetNRGBA(x, y, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}

	// Path A: single-pass assetFromImageColorManaged (zero double mipmap build)
	a1 := assetFromImageColorManaged("tall_p3.avif", FormatAVIF, "AVIF", 1024, src, nil, nil, 12, 13)
	if !a1.HasRasterTiles() || a1.base == nil || a1.fullRaster == nil {
		t.Fatalf("expected tall %dx%d asset to have both base and fullRaster", w, h)
	}
	if a1.ColorProfile != "Display P3" {
		t.Fatalf("expected ColorProfile=Display P3, got %q", a1.ColorProfile)
	}
	basePx1 := a1.base.RGBAAt(4, a1.base.Rect.Dy()/2)
	tilePx1 := a1.fullRaster.RGBAAt(4, h/2)
	if basePx1 != tilePx1 {
		t.Fatalf("assetFromImageColorManaged ICC mismatch between overview=%+v and fullRaster=%+v", basePx1, tilePx1)
	}
	if basePx1.R == 200 && basePx1.G == 100 && basePx1.B == 50 {
		t.Fatalf("expected Display P3 transform to modify (200,100,50), got unchanged %+v", basePx1)
	}

	// Path B: legacy AssetFromImage + applyAssetColorManagement must ALSO color-manage fullRaster!
	a2 := AssetFromImage("tall_p3_b.avif", FormatAVIF, "AVIF", 1024, src)
	applyAssetColorManagement(a2, nil, nil, 12, 13)
	basePx2 := a2.base.RGBAAt(4, a2.base.Rect.Dy()/2)
	tilePx2 := a2.fullRaster.RGBAAt(4, h/2)
	if basePx2 != tilePx2 || basePx2 != basePx1 {
		t.Fatalf("applyAssetColorManagement fullRaster parity failed: base=%+v full=%+v want=%+v", basePx2, tilePx2, basePx1)
	}
}

func buildTestRGBPSDWithLayers(w, h, depth int, layerCount int16, r, g, b, a uint16) []byte {
	var buf bytes.Buffer
	buf.WriteString("8BPS")
	_ = binary.Write(&buf, binary.BigEndian, uint16(1))
	buf.Write(make([]byte, 6))
	_ = binary.Write(&buf, binary.BigEndian, uint16(4)) // RGBA
	_ = binary.Write(&buf, binary.BigEndian, uint32(h))
	_ = binary.Write(&buf, binary.BigEndian, uint32(w))
	_ = binary.Write(&buf, binary.BigEndian, uint16(depth))
	_ = binary.Write(&buf, binary.BigEndian, uint16(3)) // RGB
	_ = binary.Write(&buf, binary.BigEndian, uint32(0)) // Color Mode Data
	_ = binary.Write(&buf, binary.BigEndian, uint32(0)) // Image Resources
	// Layer and Mask Info
	_ = binary.Write(&buf, binary.BigEndian, uint32(6))
	_ = binary.Write(&buf, binary.BigEndian, uint32(2))
	_ = binary.Write(&buf, binary.BigEndian, layerCount)
	// Raw composite data
	_ = binary.Write(&buf, binary.BigEndian, uint16(0))
	vals := [4]uint16{r, g, b, a}
	for _, v := range vals {
		for i := 0; i < w*h; i++ {
			if depth == 16 {
				_ = binary.Write(&buf, binary.BigEndian, v)
			} else {
				buf.WriteByte(byte(v))
			}
		}
	}
	return buf.Bytes()
}

func buildSyntheticCMYKMFT1ICC(desc string, outRGB [3]uint8) []byte {
	// Minimal valid ICC v2 CMYK->XYZ mft1 profile returning a constant Lab/XYZ target for deterministic verification.
	// Using PCS = "Lab " (L=outRGB[0], a=outRGB[1], b=outRGB[2] via 2x2x2x2 CLUT) so any CMYK maps deterministically.
	// Simpler: 2x2x2x2 mft1 CLUT in PCS="XYZ " (3-channel) with identity 3x3 matrix and linear tables.
	var lut bytes.Buffer
	lut.WriteString("mft1")
	lut.Write([]byte{0, 0, 0, 0})
	lut.Write([]byte{4, 3, 2, 0}) // 4 in (CMYK), 3 out (XYZ), grid=2
	// Identity 3x3 s15Fixed16 matrix
	for i := 0; i < 9; i++ {
		if i == 0 || i == 4 || i == 8 {
			_ = binary.Write(&lut, binary.BigEndian, int32(0x00010000))
		} else {
			_ = binary.Write(&lut, binary.BigEndian, int32(0))
		}
	}
	// 4 input tables (256 bytes each)
	for c := 0; c < 4; c++ {
		for i := 0; i < 256; i++ {
			lut.WriteByte(byte(i))
		}
	}
	// 2^4 = 16 CLUT entries * 3 bytes
	for i := 0; i < 16; i++ {
		lut.Write(outRGB[:])
	}
	// 3 output tables (256 bytes each)
	for c := 0; c < 3; c++ {
		for i := 0; i < 256; i++ {
			lut.WriteByte(byte(i))
		}
	}
	lutBytes := lut.Bytes()

	var descTag bytes.Buffer
	descTag.WriteString("desc")
	descTag.Write([]byte{0, 0, 0, 0})
	_ = binary.Write(&descTag, binary.BigEndian, uint32(len(desc)+1))
	descTag.WriteString(desc)
	descTag.WriteByte(0)
	for descTag.Len()%4 != 0 {
		descTag.WriteByte(0)
	}
	descBytes := descTag.Bytes()

	hdr := make([]byte, 128)
	copy(hdr[16:20], "CMYK")
	copy(hdr[20:24], "XYZ ")
	copy(hdr[36:40], "acsp")

	var out bytes.Buffer
	out.Write(hdr)
	_ = binary.Write(&out, binary.BigEndian, uint32(2)) // 2 tags
	descOff := uint32(128 + 4 + 2*12)
	lutOff := descOff + uint32(len(descBytes))
	out.WriteString("desc")
	_ = binary.Write(&out, binary.BigEndian, descOff)
	_ = binary.Write(&out, binary.BigEndian, uint32(len(descBytes)))
	out.WriteString("A2B0")
	_ = binary.Write(&out, binary.BigEndian, lutOff)
	_ = binary.Write(&out, binary.BigEndian, uint32(len(lutBytes)))
	out.Write(descBytes)
	out.Write(lutBytes)
	res := out.Bytes()
	binary.BigEndian.PutUint32(res[0:4], uint32(len(res)))
	return res
}

func buildSyntheticSwapDisplayICC() []byte {
	// RGB display profile that swaps Red and Green primaries so monitor-managed pixels differ unmistakably from sRGB!
	rXYZ := [3]float64{0.385147, 0.716873, 0.097076} // sRGB green column assigned to R
	gXYZ := [3]float64{0.436075, 0.222504, 0.013932} // sRGB red column assigned to G
	bXYZ := [3]float64{0.143066, 0.060608, 0.714172}

	makeXYZ := func(v [3]float64) []byte {
		b := make([]byte, 20)
		copy(b[0:4], "XYZ ")
		for i := 0; i < 3; i++ {
			binary.BigEndian.PutUint32(b[8+i*4:], uint32(int32(math.Round(v[i]*65536.0))))
		}
		return b
	}
	makeTRC := func() []byte {
		b := make([]byte, 16)
		copy(b[0:4], "curv")
		binary.BigEndian.PutUint32(b[8:12], 1)
		binary.BigEndian.PutUint16(b[12:14], uint16(math.Round(2.2*256.0)))
		return b
	}
	desc := "TestSwappedMonitor"
	var descTag bytes.Buffer
	descTag.WriteString("desc\x00\x00\x00\x00")
	_ = binary.Write(&descTag, binary.BigEndian, uint32(len(desc)+1))
	descTag.WriteString(desc)
	descTag.WriteByte(0)
	for descTag.Len()%4 != 0 {
		descTag.WriteByte(0)
	}

	tags := []struct {
		sig  string
		data []byte
	}{
		{"desc", descTag.Bytes()},
		{"rXYZ", makeXYZ(rXYZ)},
		{"gXYZ", makeXYZ(gXYZ)},
		{"bXYZ", makeXYZ(bXYZ)},
		{"rTRC", makeTRC()},
		{"gTRC", makeTRC()},
		{"bTRC", makeTRC()},
	}
	hdr := make([]byte, 128)
	copy(hdr[16:20], "RGB ")
	copy(hdr[20:24], "XYZ ")
	copy(hdr[36:40], "acsp")

	var out bytes.Buffer
	out.Write(hdr)
	_ = binary.Write(&out, binary.BigEndian, uint32(len(tags)))
	off := uint32(128 + 4 + len(tags)*12)
	for _, tg := range tags {
		out.WriteString(tg.sig)
		_ = binary.Write(&out, binary.BigEndian, off)
		_ = binary.Write(&out, binary.BigEndian, uint32(len(tg.data)))
		off += uint32(len(tg.data))
	}
	for _, tg := range tags {
		out.Write(tg.data)
	}
	res := out.Bytes()
	binary.BigEndian.PutUint32(res[0:4], uint32(len(res)))
	return res
}

func TestPSDTransparencyUnmatteCMYKExportAnd16BitPrecision(t *testing.T) {
	// 1. White-matted merged composite transparency (layerCount < 0):
	// 50% alpha pure BLACK is stored by Photoshop as (127, 127, 127, 128). Must unmatte to premul (0, 0, 0, 128)!
	psdBlack50 := buildTestRGBPSDWithLayers(4, 4, 8, -1, 127, 127, 127, 128)
	rgbaB, _, hasA, _, err := decodePSDRGBA(context.Background(), psdBlack50)
	if err != nil || !hasA {
		t.Fatalf("decodePSDRGBA(50%% black) failed: hasA=%v err=%v", hasA, err)
	}
	if px := rgbaB.RGBAAt(1, 1); px.R != 0 || px.G != 0 || px.B != 0 || px.A != 128 {
		t.Fatalf("50%% transparent black PSD had white halo: got %+v, want {0,0,0,128}", px)
	}
	srcB, err := decodePSDSource(context.Background(), "b.psd", psdBlack50)
	if err != nil {
		t.Fatal(err)
	}
	if px := srcB.(*image.NRGBA).NRGBAAt(1, 1); px.R != 0 || px.G != 0 || px.B != 0 || px.A != 128 {
		t.Fatalf("decodePSDSource(50%% black) got %+v, want {0,0,0,128}", px)
	}

	// 50% alpha pure RED is stored by Photoshop as (255, 127, 127, 128). Must unmatte to premul (128,0,0,128) & straight (255,0,0,128)!
	psdRed50 := buildTestRGBPSDWithLayers(4, 4, 8, -1, 255, 127, 127, 128)
	rgbaR, _, _, _, err := decodePSDRGBA(context.Background(), psdRed50)
	if err != nil {
		t.Fatal(err)
	}
	if px := rgbaR.RGBAAt(1, 1); px.R != 128 || px.G != 0 || px.B != 0 || px.A != 128 {
		t.Fatalf("50%% transparent red PSD got %+v, want {128,0,0,128}", px)
	}
	srcR, err := decodePSDSource(context.Background(), "r.psd", psdRed50)
	if err != nil {
		t.Fatal(err)
	}
	if px := srcR.(*image.NRGBA).NRGBAAt(1, 1); px.R != 255 || px.G != 0 || px.B != 0 || px.A != 128 {
		t.Fatalf("decodePSDSource(50%% red) got %+v, want {255,0,0,128}", px)
	}

	// 2. 16-bit PSD preserves full 16-bit precision in decodePSDSource (*image.NRGBA64).
	psd16 := buildTestRGBPSDWithLayers(4, 4, 16, 1, 0x8055, 0x40AA, 0x20FF, 0xFFFF)
	src16, err := decodePSDSource(context.Background(), "deep16.psd", psd16)
	if err != nil {
		t.Fatal(err)
	}
	n16, ok := src16.(*image.NRGBA64)
	if !ok {
		t.Fatalf("expected 16-bit PSD source to return *image.NRGBA64, got %T", src16)
	}
	if px := n16.NRGBA64At(1, 1); px.R != 0x8055 || px.G != 0x40AA || px.B != 0x20FF || px.A != 0xFFFF {
		t.Fatalf("16-bit PSD precision lost: got %#x %#x %#x %#x", px.R, px.G, px.B, px.A)
	}

	// 3. CMYK PSD export (decodePSDSource) converts to standard sRGB, NOT active monitor ICC!
	// Build a CMYK PSD with an embedded CMYK ICC profile targeting bright red XYZ (0.436, 0.222, 0.014 -> ~bytes 56, 28, 2 in u1Fixed15/255).
	cmykICC := buildSyntheticCMYKMFT1ICC("TestCMYK", [3]uint8{56, 28, 2})
	var cmykPSD bytes.Buffer
	cmykPSD.WriteString("8BPS")
	_ = binary.Write(&cmykPSD, binary.BigEndian, uint16(1))
	cmykPSD.Write(make([]byte, 6))
	_ = binary.Write(&cmykPSD, binary.BigEndian, uint16(4)) // CMYK
	_ = binary.Write(&cmykPSD, binary.BigEndian, uint32(4)) // H
	_ = binary.Write(&cmykPSD, binary.BigEndian, uint32(4)) // W
	_ = binary.Write(&cmykPSD, binary.BigEndian, uint16(8)) // depth
	_ = binary.Write(&cmykPSD, binary.BigEndian, uint16(4)) // CMYK mode
	_ = binary.Write(&cmykPSD, binary.BigEndian, uint32(0)) // Color Mode Data
	// Image Resources: 8BIM resource ID 1039 (0x040F) = ICC Profile
	var res bytes.Buffer
	res.WriteString("8BIM")
	_ = binary.Write(&res, binary.BigEndian, uint16(1039))
	res.Write([]byte{0, 0}) // empty pascal string padded to even
	_ = binary.Write(&res, binary.BigEndian, uint32(len(cmykICC)))
	res.Write(cmykICC)
	if len(cmykICC)%2 != 0 {
		res.WriteByte(0)
	}
	_ = binary.Write(&cmykPSD, binary.BigEndian, uint32(res.Len()))
	cmykPSD.Write(res.Bytes())
	_ = binary.Write(&cmykPSD, binary.BigEndian, uint32(0)) // Layer/Mask
	_ = binary.Write(&cmykPSD, binary.BigEndian, uint16(0)) // Raw composite
	cmykPSD.Write(bytes.Repeat([]byte{128}, 4*16))

	prevSwap := radiance.SetFloatSwapChainActive(false)
	defer radiance.SetFloatSwapChainActive(prevSwap)
	radiance.SetDisplayICCProfile(nil)
	srcNoMonitor, err := decodePSDSource(context.Background(), "cmyk.psd", cmykPSD.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	pxSRGB := srcNoMonitor.(*image.NRGBA).NRGBAAt(1, 1)

	if !radiance.SetDisplayICCProfile(buildSyntheticSwapDisplayICC()) {
		t.Fatal("failed to install synthetic swap display ICC")
	}
	defer radiance.SetDisplayICCProfile(nil)
	srcWithMonitor, err := decodePSDSource(context.Background(), "cmyk.psd", cmykPSD.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	pxExport := srcWithMonitor.(*image.NRGBA).NRGBAAt(1, 1)
	if pxExport != pxSRGB {
		t.Fatalf("decodePSDSource baked monitor ICC into CMYK export: withMonitor=%+v != sRGB=%+v", pxExport, pxSRGB)
	}
	// Meanwhile display decodePSD MUST target active monitor ICC (swapping R and G)!
	dispAsset, err := decodePSD(context.Background(), "cmyk.psd", cmykPSD.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	pxDisp := dispAsset.base.RGBAAt(1, 1)
	if pxDisp.G <= pxDisp.R || pxExport.R <= pxExport.G {
		t.Fatalf("expected export to stay reddish sRGB (%+v) and display to swap to greenish monitor (%+v)", pxExport, pxDisp)
	}
}

func TestCMYKTIFFAppliesCMYKICC(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("pure-Go x/image/tiff does not support CMYK TIFF; requires Windows WIC")
	}
	cmykICC := buildSyntheticCMYKMFT1ICC("TestCMYKTIFF", [3]uint8{56, 28, 2})
	// Build minimal valid uncompressed 2x2 CMYK TIFF (Photometric=5, SamplesPerPixel=4) with ICC tag 34675.
	var buf bytes.Buffer
	buf.Write([]byte{'I', 'I', 0x2A, 0x00})
	// Layout: 8B hdr + 16B pixels (off 8) + 8B BitsPerSample (off 24) + ICC (off 32) + IFD0 (off 32+len(icc))
	if len(cmykICC)%2 != 0 {
		cmykICC = append(cmykICC, 0)
	}
	ifdOff := uint32(32 + len(cmykICC))
	_ = binary.Write(&buf, binary.LittleEndian, ifdOff)
	buf.Write(bytes.Repeat([]byte{128, 128, 128, 0}, 4)) // 4 CMYK pixels
	_ = binary.Write(&buf, binary.LittleEndian, [4]uint16{8, 8, 8, 8})
	buf.Write(cmykICC)

	entries := [][4]uint32{
		{256, 4, 1, 2},                     // ImageWidth
		{257, 4, 1, 2},                     // ImageLength
		{258, 3, 4, 24},                    // BitsPerSample -> offset 24
		{259, 3, 1, 1},                     // Compression = None
		{262, 3, 1, 5},                     // Photometric = Separated (CMYK)
		{273, 4, 1, 8},                     // StripOffsets
		{277, 3, 1, 4},                     // SamplesPerPixel = 4
		{278, 4, 1, 2},                     // RowsPerStrip
		{279, 4, 1, 16},                    // StripByteCounts
		{34675, 7, uint32(len(cmykICC)), 32}, // ICC Profile
	}
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(entries)))
	for _, e := range entries {
		_ = binary.Write(&buf, binary.LittleEndian, uint16(e[0]))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(e[1]))
		_ = binary.Write(&buf, binary.LittleEndian, e[2])
		_ = binary.Write(&buf, binary.LittleEndian, e[3])
	}
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))

	prevSwap := radiance.SetFloatSwapChainActive(false)
	defer radiance.SetFloatSwapChainActive(prevSwap)
	radiance.SetDisplayICCProfile(nil)

	asset, err := decodeTIFFPage("cmyk.tif", buf.Bytes(), int64(buf.Len()), 0)
	if err != nil {
		t.Fatalf("decodeTIFFPage(CMYK) failed: %v", err)
	}
	if asset.ColorProfile != "TestCMYKTIFF" {
		t.Fatalf("expected CMYK TIFF ColorProfile=TestCMYKTIFF, got %q", asset.ColorProfile)
	}
	px := asset.base.RGBAAt(0, 0)
	// Without CMYK ICC, CMYK(128,128,128,0) gives gray (127,127,127); with our red XYZ ICC, R >> G!
	if px.R <= px.G+40 {
		t.Fatalf("CMYK TIFF did not apply embedded CMYK ICC: got %+v", px)
	}
}

func TestJPEGThumbnailInheritsMainHeaderICCAndISOBMFFColor(t *testing.T) {
	// 1. JPEG with swapped-channel RGB ICC on main image + untagged IFD1 embedded thumbnail.
	mainImg := image.NewNRGBA(image.Rect(0, 0, 320, 240))
	thumbImg := image.NewNRGBA(image.Rect(0, 0, 120, 90))
	red := color.NRGBA{R: 230, G: 20, B: 20, A: 255}
	for y := 0; y < 240; y++ {
		for x := 0; x < 320; x++ {
			mainImg.SetNRGBA(x, y, red)
		}
	}
	for y := 0; y < 90; y++ {
		for x := 0; x < 120; x++ {
			thumbImg.SetNRGBA(x, y, red)
		}
	}
	var mainBuf, thumbBuf bytes.Buffer
	_ = jpeg.Encode(&mainBuf, mainImg, &jpeg.Options{Quality: 90})
	_ = jpeg.Encode(&thumbBuf, thumbImg, &jpeg.Options{Quality: 90})
	thumbBytes := thumbBuf.Bytes()

	// Build minimal TIFF EXIF with IFD0 -> IFD1 pointing to thumbBytes.
	var exif bytes.Buffer
	exif.Write([]byte{'I', 'I', 0x2A, 0x00})
	_ = binary.Write(&exif, binary.LittleEndian, uint32(8))
	// IFD0 @ 8: 1 entry (Orientation=1), nextIFD = 26
	_ = binary.Write(&exif, binary.LittleEndian, uint16(1))
	_ = binary.Write(&exif, binary.LittleEndian, uint16(0x0112))
	_ = binary.Write(&exif, binary.LittleEndian, uint16(3))
	_ = binary.Write(&exif, binary.LittleEndian, uint32(1))
	_ = binary.Write(&exif, binary.LittleEndian, uint32(1))
	_ = binary.Write(&exif, binary.LittleEndian, uint32(26))
	// IFD1 @ 26: 2 entries (0x0201 offset=56, 0x0202 len=len(thumbBytes)), nextIFD = 0
	_ = binary.Write(&exif, binary.LittleEndian, uint16(2))
	_ = binary.Write(&exif, binary.LittleEndian, uint16(0x0201))
	_ = binary.Write(&exif, binary.LittleEndian, uint16(4))
	_ = binary.Write(&exif, binary.LittleEndian, uint32(1))
	_ = binary.Write(&exif, binary.LittleEndian, uint32(56))
	_ = binary.Write(&exif, binary.LittleEndian, uint16(0x0202))
	_ = binary.Write(&exif, binary.LittleEndian, uint16(4))
	_ = binary.Write(&exif, binary.LittleEndian, uint32(1))
	_ = binary.Write(&exif, binary.LittleEndian, uint32(len(thumbBytes)))
	_ = binary.Write(&exif, binary.LittleEndian, uint32(0))
	exif.Write(thumbBytes)

	app1Payload := append([]byte("Exif\x00\x00"), exif.Bytes()...)
	swapICC := buildSyntheticSwapDisplayICC()
	app2Payload := append([]byte("ICC_PROFILE\x00\x01\x01"), swapICC...)

	var fullJPG bytes.Buffer
	fullJPG.Write(mainBuf.Bytes()[:2])
	fullJPG.Write([]byte{0xFF, 0xE1, byte((len(app1Payload) + 2) >> 8), byte(len(app1Payload) + 2)})
	fullJPG.Write(app1Payload)
	fullJPG.Write([]byte{0xFF, 0xE2, byte((len(app2Payload) + 2) >> 8), byte(len(app2Payload) + 2)})
	fullJPG.Write(app2Payload)
	fullJPG.Write(mainBuf.Bytes()[2:])

	jpgPath := filepath.Join(t.TempDir(), "icc_thumb.jpg")
	if err := os.WriteFile(jpgPath, fullJPG.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	prevSwap := radiance.SetFloatSwapChainActive(false)
	defer radiance.SetFloatSwapChainActive(prevSwap)
	radiance.SetDisplayICCProfile(nil)

	gotThumb, err := DecodeThumbnail(context.Background(), jpgPath, 128)
	if err != nil || gotThumb == nil {
		t.Fatalf("DecodeThumbnail failed: %v", err)
	}
	px := gotThumb.NRGBAAt(gotThumb.Rect.Dx()/2, gotThumb.Rect.Dy()/2)
	// Swap profile maps source red (230,20,20) to green (G >> R)!
	if px.G <= px.R+50 {
		t.Fatalf("JPEG IFD1 thumbnail did not inherit main header ICC profile: got %+v", px)
	}

	// 2. ISOBMFF meta box helper extracts SDR nclx Display P3 and skips HDR PQ nclx.
	makeBox := func(typ string, payload []byte) []byte {
		var b bytes.Buffer
		_ = binary.Write(&b, binary.BigEndian, uint32(8+len(payload)))
		b.WriteString(typ)
		b.Write(payload)
		return b.Bytes()
	}
	nclxP3 := makeBox("colr", []byte{'n', 'c', 'l', 'x', 0, 12, 0, 13, 0, 6, 0x80})
	nclxPQ := makeBox("colr", []byte{'n', 'c', 'l', 'x', 0, 9, 0, 16, 0, 9, 0x80})
	ftyp := makeBox("ftyp", []byte("mif1\x00\x00\x00\x00mif1heic"))
	p3Container := append(append([]byte{}, ftyp...), makeBox("meta", append([]byte{0, 0, 0, 0}, nclxP3...))...)
	pqContainer := append(append([]byte{}, ftyp...), makeBox("meta", append([]byte{0, 0, 0, 0}, nclxPQ...))...)

	if _, prim := readISOBMFFColorHeader(bytes.NewReader(p3Container), int64(len(p3Container))); prim != 12 {
		t.Fatalf("expected SDR Display P3 primaries=12 from ISOBMFF meta box, got %d", prim)
	}
	if _, prim := readISOBMFFColorHeader(bytes.NewReader(pqContainer), int64(len(pqContainer))); prim != 0 {
		t.Fatalf("expected HDR PQ nclx not to be misclassified as SDR primaries, got %d", prim)
	}
}

func TestFastPathsNYCbCrAAndCMYKBitExact(t *testing.T) {
	// 1. NYCbCrA parity across all 8 EXIF orientations + MakePreview.
	const w, h = 12, 10
	ny := image.NewNYCbCrA(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio420)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			ny.Y[ny.YOffset(x, y)] = uint8(30 + x*15)
			ny.Cb[ny.COffset(x, y)] = uint8(80 + y*10)
			ny.Cr[ny.COffset(x, y)] = uint8(160 - x*6)
			if x == 0 {
				ny.A[ny.AOffset(x, y)] = 0
			} else if x == 1 {
				ny.A[ny.AOffset(x, y)] = 128
			} else {
				ny.A[ny.AOffset(x, y)] = 255
			}
		}
	}
	for o := 1; o <= 8; o++ {
		gotRGBA := orientToRGBA(ny, o)
		gotNRGBA := orientToNRGBA(ny, o)
		dw, dh := gotRGBA.Rect.Dx(), gotRGBA.Rect.Dy()
		for y := 0; y < dh; y++ {
			for x := 0; x < dw; x++ {
				sx, sy := mapOrientCoord(x, y, w, h, o)
				r, g, b := color.YCbCrToRGB(ny.Y[ny.YOffset(sx, sy)], ny.Cb[ny.COffset(sx, sy)], ny.Cr[ny.COffset(sx, sy)])
				a := ny.A[ny.AOffset(sx, sy)]
				wantN := color.NRGBA{R: r, G: g, B: b, A: a}
				if got := gotNRGBA.NRGBAAt(x, y); got != wantN {
					t.Fatalf("NYCbCrA orient=%d (%d,%d): NRGBA got %+v want %+v", o, x, y, got, wantN)
				}
				var wantR color.RGBA
				if a == 255 {
					wantR = color.RGBA{R: r, G: g, B: b, A: 255}
				} else if a > 0 {
					a32 := uint32(a)
					wantR = color.RGBA{
						R: uint8((uint32(r)*a32 + 127) / 255),
						G: uint8((uint32(g)*a32 + 127) / 255),
						B: uint8((uint32(b)*a32 + 127) / 255),
						A: a,
					}
				}
				if got := gotRGBA.RGBAAt(x, y); got != wantR {
					t.Fatalf("NYCbCrA orient=%d (%d,%d): RGBA got %+v want %+v", o, x, y, got, wantR)
				}
			}
		}
	}
	if prev := MakePreview(ny, 6); prev == nil || prev.Rect.Dx() != 6 {
		t.Fatalf("MakePreview(NYCbCrA) failed: %v", prev)
	}

	// 2. CMYK parity across all 8 EXIF orientations + MakePreview.
	cm := image.NewCMYK(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			cm.SetCMYK(x, y, color.CMYK{C: uint8(x * 20), M: uint8(y * 22), Y: uint8((x + y) * 10), K: uint8(x * 12)})
		}
	}
	for o := 1; o <= 8; o++ {
		gotRGBA := orientToRGBA(cm, o)
		gotNRGBA := orientToNRGBA(cm, o)
		dw, dh := gotRGBA.Rect.Dx(), gotRGBA.Rect.Dy()
		for y := 0; y < dh; y++ {
			for x := 0; x < dw; x++ {
				sx, sy := mapOrientCoord(x, y, w, h, o)
				c := cm.CMYKAt(sx, sy)
				r, g, b := color.CMYKToRGB(c.C, c.M, c.Y, c.K)
				if got := gotRGBA.RGBAAt(x, y); got != (color.RGBA{R: r, G: g, B: b, A: 255}) {
					t.Fatalf("CMYK orient=%d (%d,%d): RGBA got %+v want (%d,%d,%d,255)", o, x, y, got, r, g, b)
				}
				if got := gotNRGBA.NRGBAAt(x, y); got != (color.NRGBA{R: r, G: g, B: b, A: 255}) {
					t.Fatalf("CMYK orient=%d (%d,%d): NRGBA got %+v want (%d,%d,%d,255)", o, x, y, got, r, g, b)
				}
			}
		}
	}
	if prev := MakePreview(cm, 6); prev == nil || prev.Rect.Dx() != 6 {
		t.Fatalf("MakePreview(CMYK) failed: %v", prev)
	}
}

func TestRAWDecodeSourceSingleWICAttemptOnMiss(t *testing.T) {
	// Synthetic Fujifilm .raf with embedded 200x160 JPEG preview.
	previewImg := image.NewRGBA(image.Rect(0, 0, 200, 160))
	for y := 0; y < 160; y++ {
		for x := 0; x < 200; x++ {
			previewImg.SetRGBA(x, y, color.RGBA{R: 50, G: 180, B: 90, A: 255})
		}
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, previewImg, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	raf := make([]byte, 0x100+jpgBuf.Len())
	copy(raf[:16], []byte("FUJIFILMCCD-RAW "))
	binary.BigEndian.PutUint32(raf[0x54:0x58], 0x100)
	binary.BigEndian.PutUint32(raf[0x58:0x5C], uint32(jpgBuf.Len()))
	copy(raf[0x100:], jpgBuf.Bytes())

	rafPath := filepath.Join(t.TempDir(), "single_attempt.raf")
	if err := os.WriteFile(rafPath, raf, 0o644); err != nil {
		t.Fatal(err)
	}

	prevDev := developRAW
	calls := 0
	developRAW = func(_ context.Context, _ string, _ []byte) image.Image {
		calls++
		return nil
	}
	t.Cleanup(func() { developRAW = prevDev })

	img, fmtGot, err := DecodeSourcePage(context.Background(), rafPath, 0)
	if err != nil || img == nil || fmtGot != FormatRAW {
		t.Fatalf("DecodeSourcePage(.raf) failed: fmt=%v img=%v err=%v", fmtGot, img, err)
	}
	if calls != 1 {
		t.Fatalf("expected exactly 1 WIC developRAW attempt on miss, got %d", calls)
	}
	if img.Bounds().Dx() != 200 || img.Bounds().Dy() != 160 {
		t.Fatalf("unexpected RAF preview bounds: %v", img.Bounds())
	}
}
