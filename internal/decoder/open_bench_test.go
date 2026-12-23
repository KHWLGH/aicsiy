package decoder

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"aicsiy/internal/radiance"

	"github.com/gen2brain/h265/heic"
	"golang.org/x/image/tiff"
	"golang.org/x/image/webp"
)

func TestFastDecodeBreakdown(t *testing.T) {
	for _, tc := range []struct {
		name string
		fmt  Format
	}{
		{"01_polar_lights_5k.jpg", FormatJPEG},
		{"02_mountain_wilderness.png", FormatPNG},
		{"03_clouds_ocean_drone.webp", FormatWebP},
		{"05_lions_head_dusk.tif", FormatTIFF},
		{"10_ocean_shore_waves.heic", FormatHEIC},
		{"11_sunset_mountains.heif", FormatHEIC},
		{"19_ocean_city_pier_wic.jxr", FormatJXR},
	} {
		path := filepath.Join("..", "..", "testdata", "samples", tc.name)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		t0 := time.Now()
		native, hasA, ch := decodeFastNativeRGBA(data, tc.fmt)
		dNative := time.Since(t0)

		t1 := time.Now()
		var dStd time.Duration
		if tc.fmt != FormatJXR {
			_, _, _ = image.Decode(bytes.NewReader(data))
			dStd = time.Since(t1)
		}
		t2 := time.Now()
		asset, err := Decode(context.Background(), path)
		dFull := time.Since(t2)
		if err != nil {
			t.Fatal(err)
		}
		t3 := time.Now()
		_ = asset.DisplayBitmap(3)
		dDisp := time.Since(t3)

		t.Logf("%s: native=%v (ok=%v alpha=%v ch=%d) stdlib=%v fullDecode=%v uiDisplayBitmap(3)=%v",
			tc.name, dNative, native != nil, hasA, ch, dStd, dFull, dDisp)
	}
}

func TestWICParityAndThumbBreakdown(t *testing.T) {
	for _, tc := range []struct {
		name string
		fmt  Format
	}{
		{"01_polar_lights_5k.jpg", FormatJPEG},
		{"02_mountain_wilderness.png", FormatPNG},
		{"03_clouds_ocean_drone.webp", FormatWebP},
		{"05_lions_head_dusk.tif", FormatTIFF},
		{"10_ocean_shore_waves.heic", FormatHEIC},
		{"11_sunset_mountains.heif", FormatHEIC},
	} {
		path := filepath.Join("..", "..", "testdata", "samples", tc.name)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		tThumb := time.Now()
		th, err := DecodeThumbnail(context.Background(), path, 128)
		dThumb := time.Since(tThumb)
		if err != nil || th == nil {
			t.Fatalf("%s thumb failed: %v", tc.name, err)
		}
		native, _, _ := decodeFastNativeRGBA(data, tc.fmt)
		straight := decodeFastNativeNRGBA(data, tc.fmt)
		if native == nil && straight == nil {
			t.Logf("%s: WIC not available (skipped parity), thumb=%v", tc.name, dThumb)
			continue
		}
		var ref image.Image
		switch tc.fmt {
		case FormatWebP:
			ref, err = webp.Decode(bytes.NewReader(data))
		case FormatTIFF:
			ref, err = tiff.Decode(bytes.NewReader(data))
		case FormatHEIC:
			ref, _, err = heic.DecodeColor(bytes.NewReader(data), heic.Options{AutoRotate: true})
		default:
			ref, _, err = image.Decode(bytes.NewReader(data))
		}
		if err != nil {
			t.Fatalf("%s ref decode failed: %v", tc.name, err)
		}
		if straight != nil {
			checkWICStraightParity(t, tc.name, tc.fmt, straight, ref)
		} else if native != nil {
			t.Errorf("%s: WIC RGBA succeeded but NRGBA failed", tc.name)
		}
		if native == nil {
			continue
		}
		nb, rb := native.Bounds(), ref.Bounds()
		if nb.Dx() != rb.Dx() || nb.Dy() != rb.Dy() {
			t.Fatalf("%s bounds mismatch: WIC=%v ref=%v", tc.name, nb, rb)
		}
		var sumDiff float64
		const grid = 16
		for gy := 0; gy < grid; gy++ {
			y := (gy*nb.Dy() + nb.Dy()/2) / grid
			for gx := 0; gx < grid; gx++ {
				x := (gx*nb.Dx() + nb.Dx()/2) / grid
				c1 := native.RGBAAt(x, y)
				c2 := color.RGBAModel.Convert(ref.At(rb.Min.X+x, rb.Min.Y+y)).(color.RGBA)
				dr := float64(c1.R) - float64(c2.R)
				dg := float64(c1.G) - float64(c2.G)
				db := float64(c1.B) - float64(c2.B)
				if dr < 0 {
					dr = -dr
				}
				if dg < 0 {
					dg = -dg
				}
				if db < 0 {
					db = -db
				}
				sumDiff += (dr + dg + db) / 3.0
			}
		}
		meanDiff := sumDiff / float64(grid*grid)
		t.Logf("%s: WIC parity (%dx%d meanRGBDiff=%.2f/255), thumb=%v (%dx%d) sampleWIC=%v sampleRef=%v",
			tc.name, nb.Dx(), nb.Dy(), meanDiff, dThumb, th.Bounds().Dx(), th.Bounds().Dy(),
			native.RGBAAt(nb.Dx()/2, nb.Dy()/2), color.RGBAModel.Convert(ref.At(rb.Min.X+nb.Dx()/2, rb.Min.Y+nb.Dy()/2)))
		maxDiff := 8.0
		if tc.fmt == FormatWebP {
			// x/image/webp uses JPEG full-range YCbCr on VP8's BT.601 studio-range YUV (+15 lifted blacks),
			// whereas Windows WIC uses official libwebp studio-range YUV->RGB (more color-accurate).
			maxDiff = 12.0
		}
		if meanDiff > maxDiff {
			t.Errorf("%s WIC vs pure-Go meanRGBDiff=%.2f exceeds %.1f (possible orientation or channel swap!)", tc.name, meanDiff, maxDiff)
		}
	}
}

func checkWICStraightParity(t *testing.T, name string, format Format, got *image.NRGBA, ref image.Image) {
	t.Helper()
	b := ref.Bounds()
	if got.Rect.Size() != b.Size() {
		t.Fatalf("%s straight bounds: WIC=%v ref=%v", name, got.Rect, b)
	}
	const grid = 16
	var sumDiff float64
	for gy := range grid {
		for gx := range grid {
			x, y := (2*gx+1)*b.Dx()/(2*grid), (2*gy+1)*b.Dy()/(2*grid)
			a := got.NRGBAAt(x, y)
			want := color.NRGBAModel.Convert(ref.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			if a.A != want.A || ((format == FormatPNG || format == FormatTIFF) && a != want) {
				t.Fatalf("%s straight pixel (%d,%d): got %v, want %v", name, x, y, a, want)
			}
			sumDiff += math.Abs(float64(a.R)-float64(want.R)) + math.Abs(float64(a.G)-float64(want.G)) + math.Abs(float64(a.B)-float64(want.B))
		}
	}
	maxDiff := 8.0
	if format == FormatWebP {
		maxDiff = 12
	}
	if diff := sumDiff / (3 * grid * grid); diff > maxDiff {
		t.Errorf("%s WIC straight mean RGB difference %.2f exceeds %.1f", name, diff, maxDiff)
	}
}

func TestFastNativeNRGBAStraightAlpha(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires Windows WIC")
	}
	src := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	src.SetNRGBA(0, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 64})
	src.SetNRGBA(1, 0, color.NRGBA{R: 50, G: 100, B: 200, A: 0})
	src.SetNRGBA(2, 0, color.NRGBA{R: 30, G: 80, B: 250, A: 255})
	var data bytes.Buffer
	if err := png.Encode(&data, src); err != nil {
		t.Fatal(err)
	}
	got := decodeFastNativeNRGBA(data.Bytes(), FormatPNG)
	if got == nil || !bytes.Equal(got.Pix, src.Pix) {
		t.Fatalf("WIC must preserve straight PNG pixels %v, got %v", src.Pix, got)
	}

	wide := image.NewNRGBA64(image.Rect(0, 0, 2, 1))
	wide.SetNRGBA64(0, 0, color.NRGBA64{R: 0x1234, G: 0x5678, B: 0x9abc, A: 0xdef0})
	for _, format := range []Format{FormatPNG, FormatTIFF} {
		data.Reset()
		var err error
		if format == FormatPNG {
			err = png.Encode(&data, wide)
		} else {
			err = tiff.Encode(&data, wide, nil)
		}
		if err != nil {
			t.Fatal(err)
		}
		if got := decodeFastNativeNRGBA(data.Bytes(), format); got != nil {
			t.Errorf("WIC reduced 16-bit %s to 8 bits", format)
		}
	}
}

func TestHalveRGBABitExact(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for _, size := range []image.Point{{1, 1}, {1, 6}, {6, 1}, {6, 6}, {7, 6}, {6, 7}, {257, 129}} {
		parent := image.NewRGBA(image.Rect(-2, -3, size.X+2, size.Y+3))
		_, _ = rng.Read(parent.Pix)
		src := parent.SubImage(image.Rectangle{Max: size}).(*image.RGBA)
		got := halveRGBA(src)
		wantSize := image.Pt((size.X+1)/2, (size.Y+1)/2)
		if got.Rect.Size() != wantSize {
			t.Fatalf("size %v: got %v, want %v", size, got.Rect.Size(), wantSize)
		}
		for y := range wantSize.Y {
			for x := range wantSize.X {
				a := src.RGBAAt(2*x, 2*y)
				b := src.RGBAAt(min(2*x+1, size.X-1), 2*y)
				c := src.RGBAAt(2*x, min(2*y+1, size.Y-1))
				d := src.RGBAAt(min(2*x+1, size.X-1), min(2*y+1, size.Y-1))
				avg := func(a, b, c, d uint8) uint8 { return uint8((int(a) + int(b) + int(c) + int(d) + 2) / 4) }
				want := color.RGBA{R: avg(a.R, b.R, c.R, d.R), G: avg(a.G, b.G, c.G, d.G), B: avg(a.B, b.B, c.B, d.B), A: avg(a.A, b.A, c.A, d.A)}
				if got := got.RGBAAt(x, y); got != want {
					t.Fatalf("size %v pixel (%d,%d): got %v, want %v", size, x, y, got, want)
				}
			}
		}
	}
}

func TestMakePreviewNRGBAParity(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	parent := image.NewNRGBA(image.Rect(0, 0, 906, 695))
	_, _ = rng.Read(parent.Pix)
	src := parent.SubImage(image.Rect(3, 7, 903, 689)).(*image.NRGBA)
	src.SetNRGBA(3, 7, color.NRGBA{R: 255})
	for _, tc := range []struct{ side, w, h, k int }{{900, 900, 682, 1}, {512, 512, 388, 2}, {331, 331, 251, 3}, {128, 128, 97, 4}} {
		got := MakePreview(src, tc.side)
		if got.Rect.Size() != image.Pt(tc.w, tc.h) {
			t.Fatalf("side %d: got %v", tc.side, got.Rect.Size())
		}
		b := src.Rect
		fx, fy := float64(b.Dx())/float64(tc.w), float64(b.Dy())/float64(tc.h)
		for y := range tc.h {
			for x := range tc.w {
				var r, g, blue, a float64
				for sy := range tc.k {
					yy := b.Min.Y + int((float64(y)+(float64(sy)+0.5)/float64(tc.k))*fy)
					for sx := range tc.k {
						xx := b.Min.X + int((float64(x)+(float64(sx)+0.5)/float64(tc.k))*fx)
						p := src.NRGBAAt(xx, yy)
						r += float64(p.R) * float64(p.A)
						g += float64(p.G) * float64(p.A)
						blue += float64(p.B) * float64(p.A)
						a += float64(p.A)
					}
				}
				var want color.NRGBA
				if a > 0 {
					want = color.NRGBA{R: uint8(math.Round(r / a)), G: uint8(math.Round(g / a)), B: uint8(math.Round(blue / a)), A: uint8(math.Round(a / float64(tc.k*tc.k)))}
				}
				if got := got.NRGBAAt(x, y); got != want {
					t.Fatalf("side %d pixel (%d,%d): got %v, want %v", tc.side, x, y, got, want)
				}
			}
		}
	}
}

func TestEXRParallelChunksBitExact(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "samples", "13_hdr_carrots_aswf.exr"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	previous := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(previous)
	serial, err := decodeEXRBytes(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	runtime.GOMAXPROCS(max(previous, 2))
	parallel, err := decodeEXRBytes(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	a, b := serial.(*radiance.Image), parallel.(*radiance.Image)
	for i, pair := range [][2][]float32{{a.R, b.R}, {a.G, b.G}, {a.B, b.B}, {a.A, b.A}} {
		for j, v := range pair[0] {
			if math.Float32bits(v) != math.Float32bits(pair[1][j]) {
				t.Fatalf("plane %d sample %d: serial=%v parallel=%v", i, j, v, pair[1][j])
			}
		}
	}
}

func TestEXROverlappingChunksUseTableOrder(t *testing.T) {
	// Two 2-row scanline chunks overlap on row 1. The second chunk replaces it.
	data := make([]byte, 40)
	binary.LittleEndian.PutUint64(data[0:], 16)
	binary.LittleEndian.PutUint64(data[8:], 28)
	binary.LittleEndian.PutUint32(data[20:], 4)
	binary.LittleEndian.PutUint16(data[24:], 0x3c00) // 1
	binary.LittleEndian.PutUint16(data[26:], 0x4000) // 2
	binary.LittleEndian.PutUint32(data[28:], 1)
	binary.LittleEndian.PutUint32(data[32:], 4)
	binary.LittleEndian.PutUint16(data[36:], 0x4200) // 3
	binary.LittleEndian.PutUint16(data[38:], 0x4400) // 4

	ctx := context.Background()
	h := exrHeader{channels: []exrChannel{{name: "Y", typ: exrPixelHalf}}}
	chunks, overlap, err := readEXRChunks(ctx, data, 0, &h, 1, 3, 1, 2, 1, 2, 8)
	if err != nil || !overlap {
		t.Fatalf("expected overlapping chunks, overlap=%v, err=%v", overlap, err)
	}
	var plane [3]float32
	d := exrChunkDecoder{header: &h, width: 1, sampleBytes: 2, indices: [4]int{0, -1, -1, -1}, planes: [4][]float32{plane[:]}}
	if err := d.decodeChunks(ctx, data, chunks, overlap); err != nil {
		t.Fatal(err)
	}
	if want := [3]float32{1, 3, 4}; plane != want {
		t.Fatalf("got %v, want %v", plane, want)
	}
}

func BenchmarkHalveRGBA(b *testing.B) {
	src := image.NewRGBA(image.Rect(0, 0, 5278, 3519))
	_, _ = rand.New(rand.NewSource(3)).Read(src.Pix)
	for b.Loop() {
		halveRGBA(src)
	}
}

func BenchmarkHalveSharpRGBA(b *testing.B) {
	src := image.NewRGBA(image.Rect(0, 0, 5278, 3519))
	_, _ = rand.New(rand.NewSource(3)).Read(src.Pix)
	b.Run("opaque", func(b *testing.B) {
		for b.Loop() {
			halveSharpRGBAWithMode(src, true)
		}
	})
	b.Run("alpha", func(b *testing.B) {
		for b.Loop() {
			halveSharpRGBAWithMode(src, false)
		}
	})
}

func BenchmarkMakePreviewNRGBA(b *testing.B) {
	src := image.NewNRGBA(image.Rect(0, 0, 5278, 3519))
	_, _ = rand.New(rand.NewSource(4)).Read(src.Pix)
	for b.Loop() {
		MakePreview(src, PreviewMaxSide)
	}
}

func BenchmarkAnimationSnapshot(b *testing.B) {
	src := image.NewNRGBA(image.Rect(0, 0, 1920, 1080))
	_, _ = rand.New(rand.NewSource(5)).Read(src.Pix)
	dst := image.NewRGBA(src.Rect)
	for b.Loop() {
		copyIntoRGBA(dst, src)
	}
}

func BenchmarkFirstDrawable(b *testing.B) {
	for _, name := range []string{"24_apple_iphone_se.dng", "21_canon_eos_r6.cr3", "13_hdr_carrots_aswf.exr", "01_polar_lights_5k.jpg"} {
		b.Run(filepath.Ext(name), func(b *testing.B) {
			path := filepath.Join("..", "..", "testdata", "samples", name)
			for b.Loop() {
				asset, _ := OpenRAWPreview(context.Background(), path)
				var err error
				if asset == nil {
					asset, err = Decode(context.Background(), path)
				}
				if err != nil {
					b.Fatal(err)
				}
				asset.DisplayBitmap(3)
			}
		})
	}
}

func BenchmarkDecodeThumbnail(b *testing.B) {
	cases := []string{
		"01_polar_lights_5k.jpg",
		"02_mountain_wilderness.png",
		"03_clouds_ocean_drone.webp",
		"09_sea_of_clouds_peaks.avif",
		"10_ocean_shore_waves.heic",
		"12_forest_clearing_aerial.jxl",
		"13_hdr_carrots_aswf.exr",
		"14_beach_mountain.dds",
		"18_mailboxes_krita_doc.kra",
		"21_canon_eos_r6.cr3",
		"22_nikon_d3.nef",
		"24_apple_iphone_se.dng",
	}
	for _, name := range cases {
		p := filepath.Join("..", "..", "testdata", "samples", name)
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if _, err := DecodeThumbnail(context.Background(), p, 128); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	psdPath := filepath.Join("..", "..", "testdata", "compat", "01_layered_rgba.psd")
	if _, err := os.Stat(psdPath); err == nil {
		b.Run("01_layered_rgba.psd", func(b *testing.B) {
			for b.Loop() {
				if _, err := DecodeThumbnail(context.Background(), psdPath, 128); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkRAWDevelop(b *testing.B) {
	raws := []string{
		"20_canon_eos_1000d.cr2",
		"21_canon_eos_r6.cr3",
		"22_nikon_d3.nef",
		"23_sony_alpha_a200.arw",
		"24_apple_iphone_se.dng",
		"25_fujifilm_finepix_s5200.raf",
		"26_olympus_e510.orf",
		"27_panasonic_lumix_lx7.rw2",
		"28_pentax_k200d.pef",
	}
	for _, name := range raws {
		p := filepath.Join("..", "..", "testdata", "samples", name)
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				asset, err := Decode(context.Background(), p)
				if err != nil {
					b.Fatal(err)
				}
				asset.Close()
			}
		})
	}
}
