package decoder

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/tiff"
)

func Test16BitSDRDropsWideSourceWhileHDRRetainsIt(t *testing.T) {
	dir := t.TempDir()

	// 1. 16-bit SDR PNG must NOT retain wideSource (saves 8 B/px = 183 MiB at 24MP).
	src16 := image.NewNRGBA64(image.Rect(0, 0, 32, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 32; x++ {
			src16.SetNRGBA64(x, y, color.NRGBA64{R: uint16(x * 2000), G: uint16(y * 2500), B: 40000, A: 65535})
		}
	}
	pngPath := filepath.Join(dir, "sdr16.png")
	var buf bytes.Buffer
	if err := png.Encode(&buf, src16); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pngPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	pngAsset, err := Decode(context.Background(), pngPath)
	if err != nil {
		t.Fatalf("Decode 16-bit SDR PNG: %v", err)
	}
	if pngAsset.BitDepth != 16 {
		t.Fatalf("BitDepth = %d, want 16", pngAsset.BitDepth)
	}
	if pngAsset.HasPrecision() || pngAsset.wideSource != nil {
		t.Fatal("16-bit SDR PNG must not retain wideSource")
	}

	// 2. 16-bit SDR TIFF must NOT retain wideSource.
	tifPath := filepath.Join(dir, "sdr16.tif")
	buf.Reset()
	if err := tiff.Encode(&buf, src16, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tifPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	tifAsset, err := Decode(context.Background(), tifPath)
	if err != nil {
		t.Fatalf("Decode 16-bit SDR TIFF: %v", err)
	}
	if tifAsset.HasPrecision() || tifAsset.wideSource != nil {
		t.Fatal("16-bit SDR TIFF must not retain wideSource")
	}

	// 3. AssetFromImage with 16-bit SDR image must NOT retain wideSource.
	sdrImgAsset := AssetFromImage("mem.png", FormatPNG, "PNG", 0, src16)
	if sdrImgAsset.BitDepth != 16 || sdrImgAsset.HasPrecision() {
		t.Fatalf("AssetFromImage 16-bit SDR: BitDepth=%d HasPrecision=%v, want 16/false", sdrImgAsset.BitDepth, sdrImgAsset.HasPrecision())
	}

	// 4. HDR CICP (PQ transfer=16) MUST still retain wideSource.
	hdrCICP := AssetFromCICP("hdr.png", FormatPNG, "PNG", 0, src16, 9, 16)
	if !hdrCICP.IsHDR() || !hdrCICP.HasPrecision() || hdrCICP.wideSource == nil {
		t.Fatal("HDR CICP asset must retain wideSource for 16-bit GPU16 & proofing")
	}

	// 5. Linear OpenEXR MUST still retain Linear & wideSource.
	lin := radiance.New(16, 16)
	exrAsset := AssetFromImage("hdr.exr", FormatEXR, "OpenEXR", 0, lin)
	if !exrAsset.IsHDR() || !exrAsset.HasPrecision() || exrAsset.Linear == nil {
		t.Fatal("OpenEXR asset must retain Linear & wideSource")
	}
}

func TestAssetCloseReleasesPointersAndDisposesBitmaps(t *testing.T) {
	disposed := make(map[*ui.Bitmap]int)
	prevHook := testOnDispose
	testOnDispose = func(b *ui.Bitmap) {
		disposed[b]++
	}
	defer func() { testOnDispose = prevHook }()

	mkBmp := func(w, h int) *ui.Bitmap {
		return ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, w, h)))
	}

	baseImg := image.NewRGBA(image.Rect(0, 0, 64, 64))
	mainBmp := ui.NewBitmap(baseImg)
	thumbBmp := mkBmp(16, 16)
	prevBmp := mkBmp(32, 32)
	lvlBmp := mkBmp(32, 32)
	fltBmp := mkBmp(64, 64)
	tileBmp := mkBmp(32, 32)
	svgTileBmp := mkBmp(32, 32)
	svgTileEvictedBmp := mkBmp(32, 32)
	svgLvlBmp := mkBmp(64, 64)
	snapBmp := mkBmp(32, 32)
	gainBmp := mkBmp(32, 32)
	rawCICPBmp := mkBmp(32, 32)
	gradeProxyBmp := mkBmp(32, 32)

	a := &Asset{
		Width:         64,
		Height:        64,
		Bitmap:        mainBmp,
		Thumb:         image.NewNRGBA(image.Rect(0, 0, 16, 16)),
		ThumbBitmap:   thumbBmp,
		Preview:       image.NewNRGBA(image.Rect(0, 0, 32, 32)),
		PreviewBitmap: prevBmp,
		base:          baseImg,
		levels:        []*image.RGBA{image.NewRGBA(image.Rect(0, 0, 32, 32))},
		levelBitmaps:  []*ui.Bitmap{lvlBmp},
		floatLevels:   map[int]*ui.Bitmap{0: fltBmp},
		fullRaster:    image.NewRGBA(image.Rect(0, 0, 64, 64)),
		rasterTiles:    map[[2]int]*ui.Bitmap{{0, 0}: tileBmp},
		svgTiles:       map[[3]int]*ui.Bitmap{{0, 0, 0}: svgTileBmp},
		svgTileEvicted: []*ui.Bitmap{svgTileEvictedBmp},
		svgLevel:       svgLvlBmp,
		animSnapBmp:   snapBmp,
		GainMap:       &GainMapSpec{Image: image.NewRGBA(image.Rect(0, 0, 32, 32)), Bitmap: gainBmp},
		rawCICP:       &Asset{Width: 32, Height: 32, Bitmap: rawCICPBmp},
		GradeProxy:    &Asset{Width: 32, Height: 32, Bitmap: gradeProxyBmp},
	}

	a.Close()

	wantDisposed := []*ui.Bitmap{
		mainBmp, thumbBmp, prevBmp, lvlBmp, fltBmp,
		tileBmp, svgTileBmp, svgTileEvictedBmp, svgLvlBmp, snapBmp, gainBmp,
		rawCICPBmp, gradeProxyBmp,
	}
	for i, b := range wantDisposed {
		if disposed[b] != 1 {
			t.Fatalf("bitmap #%d dispose count = %d, want 1", i, disposed[b])
		}
	}

	if a.Bitmap != nil || a.ThumbBitmap != nil || a.Preview != nil || a.PreviewBitmap != nil ||
		a.base != nil || a.levels != nil || a.levelBitmaps != nil || a.floatLevels != nil ||
		a.fullRaster != nil || a.rasterTiles != nil || a.svgTiles != nil || a.svgTileEvicted != nil || a.svgLevel != nil ||
		a.animSnapBmp != nil || a.GainMap != nil || a.rawCICP != nil || a.GradeProxy != nil {
		t.Fatal("Asset.Close() left non-nil buffer or bitmap pointers")
	}
	if got := a.EstimatedBytes(); got != 0 {
		t.Fatalf("EstimatedBytes() after Close() = %d, want 0", got)
	}

	// Idempotent second Close().
	a.Close()
}

func TestPrepareDisplayLevelsPrebuildsTo256AndArmsDropOnUpload(t *testing.T) {
	armed := make(map[*ui.Bitmap]bool)
	prevHook := testOnDropOnUpload
	testOnDropOnUpload = func(b *ui.Bitmap) {
		armed[b] = true
	}
	defer func() { testOnDropOnUpload = prevHook }()

	src := image.NewRGBA(image.Rect(0, 0, 2048, 1024))
	for y := 0; y < 1024; y++ {
		for x := 0; x < 2048; x++ {
			src.SetRGBA(x, y, color.RGBA{R: 120, G: 180, B: 220, A: 255})
		}
	}
	a := AssetFromImage("large.png", FormatPNG, "PNG", 0, src)

	// 2048x1024 -> 1024x512 (0), 512x256 (1), 256x128 (2) => 3 prebuilt mip levels!
	if len(a.levelBitmaps) != 3 {
		t.Fatalf("len(levelBitmaps) = %d, want 3 (down to <=256px)", len(a.levelBitmaps))
	}
	// Preview must stay full PreviewMaxSide (512x256), NOT degraded to 256x128.
	if a.Preview == nil || a.Preview.Rect.Dx() != 512 || a.Preview.Rect.Dy() != 256 {
		t.Fatalf("Preview = %v, want 512x256", a.Preview)
	}
	// Intermediate CPU RGBA slices dropped; only tiny <=256px tail retained.
	if a.levels[0] != nil || a.levels[1] != nil {
		t.Fatal("expected intermediate CPU levels[0..1] to be nilled after PrepareDisplayLevels")
	}
	if a.levels[2] == nil || a.levels[2].Rect.Dx() != 256 || a.levels[2].Rect.Dy() != 128 {
		t.Fatalf("expected tiny tail levels[2] to be 256x128, got %v", a.levels[2])
	}
	// DropOnUpload must be armed on L0 and >256x256 mip bitmaps.
	if !armed[a.Bitmap] || !armed[a.levelBitmaps[0]] || !armed[a.levelBitmaps[1]] {
		t.Fatalf("expected DropOnUpload armed on L0 and large mip bitmaps: L0=%v M0=%v M1=%v",
			armed[a.Bitmap], armed[a.levelBitmaps[0]], armed[a.levelBitmaps[1]])
	}

	// Simulate a.base cleared after GPU upload (MarkDisplayed on patched mygo):
	// DisplayBitmap must still serve all prebuilt levels AND lazily halve deeper levels from tail!
	a.mu.Lock()
	a.base = nil
	a.mu.Unlock()

	if b1 := a.DisplayBitmap(1); b1 != a.Bitmap {
		t.Fatal("DisplayBitmap(1) did not return a.Bitmap")
	}
	if b2 := a.DisplayBitmap(2); b2 != a.levelBitmaps[0] {
		t.Fatal("DisplayBitmap(2) did not hit prebuilt level 0")
	}
	if b4 := a.DisplayBitmap(4); b4 != a.levelBitmaps[1] {
		t.Fatal("DisplayBitmap(4) did not hit prebuilt level 1")
	}
	if b8 := a.DisplayBitmap(8); b8 != a.levelBitmaps[2] {
		t.Fatal("DisplayBitmap(8) did not hit prebuilt level 2")
	}
	b16 := a.DisplayBitmap(16)
	if b16 == nil {
		t.Fatal("DisplayBitmap(16) returned nil with a.base == nil")
	}
	if w, h := b16.Size(); w != 128 || h != 64 {
		t.Fatalf("DisplayBitmap(16) size = %dx%d, want 128x64", w, h)
	}
}

func TestGPU16StubZeroAllocAndEstimatedBytesAccounting(t *testing.T) {
	// Zero-alloc GPU16 stub preserves exact dimensions for SetGPU16 while allocating 0 bytes of pixel payload.
	stub := gpu16StubRGBA(3000, 2000)
	if stub.Rect.Dx() != 3000 || stub.Rect.Dy() != 2000 || stub.Stride != 12000 {
		t.Fatalf("unexpected stub geometry: rect=%v stride=%d", stub.Rect, stub.Stride)
	}
	if len(stub.Pix) != 1 || &stub.Pix[0] != &gpu16StubPix[0] {
		t.Fatalf("expected shared 1-byte sentinel Pix, got len=%d", len(stub.Pix))
	}
	bmp := ui.NewBitmap(stub)
	if w, h := bmp.Size(); w != 3000 || h != 2000 {
		t.Fatalf("ui.NewBitmap(stub).Size() = %dx%d, want 3000x2000", w, h)
	}

	// EstimatedBytes must NOT double-count cicpTailBuf when floatLevels[cicpTailLevel] exists,
	// and MUST include PreviewBitmap and ThumbBitmap.
	tailBuf := make([]byte, 100*100*8)
	a := &Asset{
		Width:         100,
		Height:        100,
		floatLevels:   map[int]*ui.Bitmap{2: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 100, 100)))},
		cicpTailBuf:   tailBuf,
		cicpTailLevel: 2,
		Preview:       image.NewNRGBA(image.Rect(0, 0, 50, 50)),
		Thumb:         image.NewNRGBA(image.Rect(0, 0, 20, 20)),
	}
	beforeBmps := a.EstimatedBytes()
	wantWithoutDouble := int64(100*100*8 + 50*50*4 + 20*20*4)
	if beforeBmps != wantWithoutDouble {
		t.Fatalf("EstimatedBytes() = %d, want %d (cicpTailBuf must not double-count)", beforeBmps, wantWithoutDouble)
	}
	a.EnsurePreviewBitmap()
	a.EnsureThumbBitmap()
	afterBmps := a.EstimatedBytes()
	wantDelta := int64(50*50*4 + 20*20*4)
	if afterBmps != beforeBmps+wantDelta {
		t.Fatalf("EstimatedBytes() with PreviewBitmap+ThumbBitmap = %d, want %d", afterBmps, beforeBmps+wantDelta)
	}
}

func TestStreamingWebPDecoderReusesRingBuffers(t *testing.T) {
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
		var chunk bytes.Buffer
		chunk.WriteString("VP8L")
		var sz [4]byte
		binary.LittleEndian.PutUint32(sz[:], uint32(len(out)))
		chunk.Write(sz[:])
		chunk.Write(out)
		if len(out)&1 == 1 {
			chunk.WriteByte(0)
		}
		return chunk.Bytes()
	}

	colors := [][4]uint8{
		{255, 0, 0, 255},
		{0, 255, 0, 255},
		{0, 0, 255, 255},
		{255, 255, 0, 255},
	}
	meta := make([]webpFrameMeta, len(colors))
	for i, c := range colors {
		meta[i] = webpFrameMeta{
			fw:      8,
			fh:      8,
			dur:     50 * time.Millisecond,
			noBlend: true,
			chunks:  makeSolidVP8L(8, 8, c[0], c[1], c[2], c[3]),
		}
	}
	dec, err := newStreamingWebPDecoder(8, 8, 0, meta, nil)
	if err != nil {
		t.Fatal(err)
	}

	var imgs [4]*image.RGBA
	for i := range 4 {
		fr, err := dec.Next()
		if err != nil {
			t.Fatalf("frame %d Next(): %v", i, err)
		}
		rgba, ok := fr.Image.(*image.RGBA)
		if !ok {
			t.Fatalf("frame %d type = %T, want *image.RGBA", i, fr.Image)
		}
		imgs[i] = rgba
		got := rgba.RGBAAt(4, 4)
		want := color.RGBA{R: colors[i][0], G: colors[i][1], B: colors[i][2], A: colors[i][3]}
		if got != want {
			t.Fatalf("frame %d pixel = %+v, want %+v", i, got, want)
		}
	}
	// Adjacent frames must NOT alias (2-slot ring); alternating frames reuse exact same backing buffers!
	if imgs[0] == imgs[1] {
		t.Fatal("adjacent Next() frames aliased the same ring buffer")
	}
	if imgs[2] != imgs[0] || imgs[3] != imgs[1] {
		t.Fatal("expected StreamingWebPDecoder.Next() to reuse 2-slot ring buffers without per-frame allocation")
	}
}

type mockCountingStreamDecoder struct {
	totalFrames int
	cursor      int
	nextCalls   int
	rewinds     int
	w, h        int
}

func (m *mockCountingStreamDecoder) FrameCount() int { return m.totalFrames }
func (m *mockCountingStreamDecoder) Next() (ui.VideoFrame, error) {
	if m.cursor >= m.totalFrames {
		return ui.VideoFrame{}, io.EOF
	}
	m.nextCalls++
	m.cursor++
	return ui.VideoFrame{
		Image:    image.NewRGBA(image.Rect(0, 0, m.w, m.h)),
		Duration: 40 * time.Millisecond,
	}, nil
}
func (m *mockCountingStreamDecoder) Rewind() error {
	m.cursor = 0
	m.rewinds++
	return nil
}

func TestWrapStreamAnimDecoderSkipsWastefulProbeAndReportsGIFHiddenBytes(t *testing.T) {
	// 1. Streaming decoder with known frame count > maxFrames must only decode frame 0 (1 Next call).
	mock := &mockCountingStreamDecoder{totalFrames: 50, w: 32, h: 32}
	wrapped := WrapStreamAnimDecoder(mock, 4, 0)
	if _, ok := wrapped.(*trackingAnimDecoder); !ok {
		t.Fatalf("expected *trackingAnimDecoder, got %T", wrapped)
	}
	if mock.nextCalls != 1 || mock.rewinds != 1 {
		t.Fatalf("expected 1 Next() + 1 Rewind() without throwaway probe, got next=%d rewind=%d", mock.nextCalls, mock.rewinds)
	}

	// 2. countGIFFrames & hiddenBytes accounting.
	pal := color.Palette{color.Black, color.White}
	g := &gif.GIF{}
	for range 12 {
		g.Image = append(g.Image, image.NewPaletted(image.Rect(0, 0, 16, 12), pal))
		g.Delay = append(g.Delay, 5)
	}
	var gifBuf bytes.Buffer
	if err := gif.EncodeAll(&gifBuf, g); err != nil {
		t.Fatal(err)
	}
	if got := countGIFFrames(gifBuf.Bytes()); got != 12 {
		t.Fatalf("countGIFFrames = %d, want 12", got)
	}

	// 3. parseAPNGActl reads both num_frames and num_plays.
	var apngHdr bytes.Buffer
	apngHdr.WriteString("\x89PNG\r\n\x1a\n")
	var u32 [4]byte
	// 13-byte IHDR chunk before acTL (standard PNG layout, >=33 bytes total).
	binary.BigEndian.PutUint32(u32[:], 13)
	apngHdr.Write(u32[:])
	apngHdr.WriteString("IHDR")
	apngHdr.Write(make([]byte, 13))
	apngHdr.Write([]byte{0, 0, 0, 0}) // IHDR crc
	binary.BigEndian.PutUint32(u32[:], 8)
	apngHdr.Write(u32[:])
	apngHdr.WriteString("acTL")
	binary.BigEndian.PutUint32(u32[:], 42)
	apngHdr.Write(u32[:])
	binary.BigEndian.PutUint32(u32[:], 3)
	apngHdr.Write(u32[:])
	apngHdr.Write([]byte{0, 0, 0, 0}) // crc
	if nf, np := parseAPNGActl(apngHdr.Bytes()); nf != 42 || np != 3 {
		t.Fatalf("parseAPNGActl = (%d, %d), want (42, 3)", nf, np)
	}

	// 4. Hidden GIF paletted bytes must be reported in EstimatedBytes().
	tr := &trackingAnimDecoder{
		inner:       mock,
		first:       image.NewRGBA(image.Rect(0, 0, 1920, 1080)),
		hiddenBytes: 200 * 1920 * 1080,
	}
	gifAsset := &Asset{
		Width:       1920,
		Height:      1080,
		FileSize:    5 << 20,
		AnimDecoder: tr,
	}
	if est := gifAsset.EstimatedBytes(); est < 200*1920*1080 {
		t.Fatalf("GIF EstimatedBytes() = %d, expected >= %d (must include hidden gif.DecodeAll frames)", est, 200*1920*1080)
	}
}

func TestTiledOrientToRGBAParityAll8Orientations(t *testing.T) {
	// Non-square dimensions spanning multiple 32x32 tiles with odd remainders.
	const w, h = 73, 51
	srcRGBA := image.NewRGBA(image.Rect(0, 0, w, h))
	srcNRGBA := image.NewNRGBA(image.Rect(0, 0, w, h))
	srcGray := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{R: uint8((x*3 + y) & 255), G: uint8((y*5 + 17) & 255), B: uint8((x ^ y) & 255), A: 255}
			srcRGBA.SetRGBA(x, y, c)
			srcNRGBA.SetNRGBA(x, y, color.NRGBA(c))
			srcGray.SetGray(x, y, color.Gray{Y: c.R})
		}
	}

	for o := 1; o <= 8; o++ {
		wantW, wantH := w, h
		if o >= 5 {
			wantW, wantH = h, w
		}
		gotRGBA := orientToRGBA(srcRGBA, o)
		gotNRGBA := orientToRGBA(srcNRGBA, o)
		gotGray := orientToRGBA(srcGray, o)
		if gotRGBA.Rect.Dx() != wantW || gotRGBA.Rect.Dy() != wantH {
			t.Fatalf("o=%d dims=%dx%d want %dx%d", o, gotRGBA.Rect.Dx(), gotRGBA.Rect.Dy(), wantW, wantH)
		}
		for y := 0; y < wantH; y++ {
			for x := 0; x < wantW; x++ {
				sx, sy := mapOrientCoord(x, y, w, h, o)
				want := srcRGBA.RGBAAt(sx, sy)
				if got := gotRGBA.RGBAAt(x, y); got != want {
					t.Fatalf("RGBA o=%d at (%d,%d): got %+v want %+v", o, x, y, got, want)
				}
				if got := gotNRGBA.RGBAAt(x, y); got != want {
					t.Fatalf("NRGBA o=%d at (%d,%d): got %+v want %+v", o, x, y, got, want)
				}
				if got := gotGray.RGBAAt(x, y); got.R != want.R || got.G != want.R || got.B != want.R {
					t.Fatalf("Gray o=%d at (%d,%d): got %+v want gray %d", o, x, y, got, want.R)
				}
			}
		}
	}
}

func TestFitProxyDecodeAndDemoteToFitProxy(t *testing.T) {
	dir := t.TempDir()

	writeJPG := func(name string, w, h int) string {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			row := img.Pix[y*img.Stride : y*img.Stride+w*4]
			for x := 0; x < w; x++ {
				o := x * 4
				row[o+0] = uint8((x * 255) / max(w-1, 1))
				row[o+1] = uint8((y * 255) / max(h-1, 1))
				row[o+2] = 140
				row[o+3] = 255
			}
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	smallPath := writeJPG("small.jpg", 800, 600)
	largePath := writeJPG("large.jpg", 3200, 2400) // 7.68MP (> 4.5MP FitProxy threshold)

	// 1. Small images skip FitProxy and return (nil, nil) so callers decode full-res once.
	if proxy, err := DecodeFitProxy(context.Background(), smallPath, 1600); err != nil || proxy != nil {
		t.Fatalf("DecodeFitProxy(small) = (%v, %v), want (nil, nil)", proxy, err)
	}

	// 2. Large JPEG on Windows decodes directly to <=1600px while preserving true 3200x2400 metadata.
	fullAsset, err := Decode(context.Background(), largePath)
	if err != nil {
		t.Fatalf("Decode(large): %v", err)
	}
	defer fullAsset.Close()
	if fullAsset.IsFitProxy() {
		t.Fatal("Decode(large) must not mark full asset as FitProxy")
	}
	fullBytes := fullAsset.EstimatedBytes()

	proxyAsset, err := DecodeFitProxy(context.Background(), largePath, 1600)
	if err != nil {
		t.Fatalf("DecodeFitProxy(large): %v", err)
	}
	if proxyAsset != nil {
		defer proxyAsset.Close()
		if !proxyAsset.IsFitProxy() {
			t.Fatal("DecodeFitProxy asset must report IsFitProxy() == true")
		}
		if proxyAsset.Width != 3200 || proxyAsset.Height != 2400 {
			t.Fatalf("FitProxy logical dims = %dx%d, want 3200x2400", proxyAsset.Width, proxyAsset.Height)
		}
		bw, bh := proxyAsset.Bitmap.Size()
		if bw != 1600 || bh != 1200 {
			t.Fatalf("FitProxy bitmap dims = %dx%d, want 1600x1200", bw, bh)
		}
		if proxyAsset.EstimatedBytes() >= fullBytes/2 {
			t.Fatalf("FitProxy EstimatedBytes=%d not significantly smaller than full=%d", proxyAsset.EstimatedBytes(), fullBytes)
		}
	}

	// 3. DemoteToFitProxy drops L0 from a decoded full-res Asset and promotes exact Lanczos-3 L1.
	disposed := map[*ui.Bitmap]int{}
	prevHook := testOnDispose
	testOnDispose = func(b *ui.Bitmap) { disposed[b]++ }
	defer func() { testOnDispose = prevHook }()

	origL0 := fullAsset.Bitmap
	origL1 := fullAsset.levelBitmaps[0] // 1600x1200
	if !fullAsset.DemoteToFitProxy(1600) {
		t.Fatal("expected DemoteToFitProxy(1600) to demote 3200x2400 full asset")
	}
	if !fullAsset.IsFitProxy() {
		t.Fatal("expected IsFitProxy() == true after DemoteToFitProxy")
	}
	if disposed[origL0] != 1 {
		t.Fatalf("expected orig L0 disposed once, got %d", disposed[origL0])
	}
	if fullAsset.Bitmap != origL1 {
		t.Fatal("expected orig Lanczos-3 L1 promoted directly to Bitmap without re-decoding")
	}
	if fullAsset.Width != 3200 || fullAsset.Height != 2400 {
		t.Fatalf("logical dims mutated after demote: %dx%d", fullAsset.Width, fullAsset.Height)
	}
	if fullAsset.EstimatedBytes() >= fullBytes/2 {
		t.Fatalf("demoted EstimatedBytes=%d not significantly smaller than full=%d", fullAsset.EstimatedBytes(), fullBytes)
	}
	// Deeper DisplayBitmap(2) must shift cleanly to 800x600.
	if half := fullAsset.DisplayBitmap(2); half == nil {
		t.Fatal("DisplayBitmap(2) returned nil after DemoteToFitProxy")
	} else if hw, hh := half.Size(); hw != 800 || hh != 600 {
		t.Fatalf("DisplayBitmap(2) after demote = %dx%d, want 800x600", hw, hh)
	}
	// Second DemoteToFitProxy is an idempotent no-op.
	if fullAsset.DemoteToFitProxy(1600) {
		t.Fatal("expected second DemoteToFitProxy to be a no-op")
	}
}
