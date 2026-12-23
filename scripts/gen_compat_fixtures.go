//go:build ignore && windows

package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"aicsiy/internal/editor"
	"aicsiy/internal/radiance"
	"aicsiy/internal/wincom"

	"github.com/gen2brain/gav1d/avif"
	"github.com/gen2brain/jxl"
	"golang.org/x/image/tiff"
)

var (
	ole32DLL        = wincom.DLL("ole32.dll")
	clsidWICFactory = syscall.GUID{Data1: 0xcacaf262, Data2: 0x9370, Data3: 0x4615, Data4: [8]byte{0xa1, 0x3b, 0x9f, 0x55, 0x39, 0xda, 0x4c, 0x0a}}
	iidWICFactory   = syscall.GUID{Data1: 0xec5ec8a9, Data2: 0xc395, Data3: 0x4314, Data4: [8]byte{0x9c, 0x77, 0x54, 0xd7, 0xa9, 0x35, 0xff, 0x70}}
	clsidWmpEnc     = syscall.GUID{Data1: 0x57a37caa, Data2: 0x367a, Data3: 0x4540, Data4: [8]byte{0x91, 0x6b, 0xf1, 0x83, 0xc5, 0x09, 0x3a, 0x4b}}
	clsidJpegEnc    = syscall.GUID{Data1: 0x19e4a5aa, Data2: 0x5662, Data3: 0x4fc5, Data4: [8]byte{0xa0, 0xc0, 0x17, 0x58, 0x02, 0x8e, 0x10, 0x57}}
	pf24bppBGR      = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x0c}}
	pf32bppCMYK     = syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x1c}}
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func writeFile(path string, data []byte) {
	must(os.MkdirAll(filepath.Dir(path), 0o755))
	must(os.WriteFile(path, data, 0o644))
	fmt.Printf("wrote %-44s %8d bytes\n", path, len(data))
}

func makeGradientNRGBA(w, h int, c0, c1 color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		ty := float64(y) / max(float64(h-1), 1)
		for x := 0; x < w; x++ {
			tx := float64(x) / max(float64(w-1), 1)
			t := 0.5*tx + 0.5*ty
			r := uint8(math.Round(float64(c0.R)*(1-t) + float64(c1.R)*t))
			g := uint8(math.Round(float64(c0.G)*(1-t) + float64(c1.G)*t))
			b := uint8(math.Round(float64(c0.B)*(1-t) + float64(c1.B)*t))
			a := uint8(math.Round(float64(c0.A)*(1-t) + float64(c1.A)*t))
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: a})
		}
	}
	return img
}

func makeAsymmetricPortraitNRGBA(w, h int) *image.NRGBA {
	// Distinct quadrants so orientation bugs (EXIF 6) are trivially detectable:
	// top-left=red, top-right=green, bottom-left=blue, bottom-right=yellow
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var c color.NRGBA
			switch {
			case y < h/2 && x < w/2:
				c = color.NRGBA{R: 230, G: 50, B: 50, A: 255}
			case y < h/2:
				c = color.NRGBA{R: 40, G: 210, B: 70, A: 255}
			case x < w/2:
				c = color.NRGBA{R: 40, G: 90, B: 235, A: 255}
			default:
				c = color.NRGBA{R: 240, G: 210, B: 40, A: 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func buildRGBICC(desc string, rXYZ, gXYZ, bXYZ [3]float64, gamma float64) []byte {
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
	type tag struct {
		sig  string
		data []byte
	}
	tags := []tag{
		{"desc", writeTagDesc(desc)},
		{"rXYZ", writeTagXYZ(rXYZ)},
		{"gXYZ", writeTagXYZ(gXYZ)},
		{"bXYZ", writeTagXYZ(bXYZ)},
		{"rTRC", writeTagCurvGamma(gamma)},
		{"gTRC", writeTagCurvGamma(gamma)},
		{"bTRC", writeTagCurvGamma(gamma)},
	}
	hdr := make([]byte, 128)
	copy(hdr[16:20], "RGB ")
	copy(hdr[20:24], "XYZ ")
	copy(hdr[36:40], "acsp")
	var out bytes.Buffer
	out.Write(hdr)
	_ = binary.Write(&out, binary.BigEndian, uint32(len(tags)))
	off := 128 + 4 + len(tags)*12
	for _, tg := range tags {
		out.WriteString(tg.sig)
		_ = binary.Write(&out, binary.BigEndian, uint32(off))
		_ = binary.Write(&out, binary.BigEndian, uint32(len(tg.data)))
		off += len(tg.data)
	}
	for _, tg := range tags {
		out.Write(tg.data)
	}
	raw := out.Bytes()
	binary.BigEndian.PutUint32(raw[0:4], uint32(len(raw)))
	return raw
}

func buildCMYKMFT1ICC(desc string, outXYZ [3]uint8) []byte {
	var lut bytes.Buffer
	lut.WriteString("mft1")
	lut.Write([]byte{0, 0, 0, 0})
	lut.Write([]byte{4, 3, 2, 0})
	for i := 0; i < 9; i++ {
		if i == 0 || i == 4 || i == 8 {
			_ = binary.Write(&lut, binary.BigEndian, int32(0x00010000))
		} else {
			_ = binary.Write(&lut, binary.BigEndian, int32(0))
		}
	}
	for c := 0; c < 4; c++ {
		for i := 0; i < 256; i++ {
			lut.WriteByte(byte(i))
		}
	}
	for i := 0; i < 16; i++ {
		lut.Write(outXYZ[:])
	}
	for c := 0; c < 3; c++ {
		for i := 0; i < 256; i++ {
			lut.WriteByte(byte(i))
		}
	}
	lutBytes := lut.Bytes()
	rawDesc := append([]byte(desc), 0)
	descTag := make([]byte, 12+len(rawDesc))
	copy(descTag[0:4], "desc")
	binary.BigEndian.PutUint32(descTag[8:12], uint32(len(rawDesc)))
	copy(descTag[12:], rawDesc)
	for len(descTag)%4 != 0 {
		descTag = append(descTag, 0)
	}
	var out bytes.Buffer
	hdr := make([]byte, 128)
	copy(hdr[16:20], "CMYK")
	copy(hdr[20:24], "XYZ ")
	copy(hdr[36:40], "acsp")
	out.Write(hdr)
	_ = binary.Write(&out, binary.BigEndian, uint32(2))
	descOff := 128 + 4 + 2*12
	a2bOff := descOff + len(descTag)
	out.WriteString("desc")
	_ = binary.Write(&out, binary.BigEndian, uint32(descOff))
	_ = binary.Write(&out, binary.BigEndian, uint32(len(descTag)))
	out.WriteString("A2B0")
	_ = binary.Write(&out, binary.BigEndian, uint32(a2bOff))
	_ = binary.Write(&out, binary.BigEndian, uint32(len(lutBytes)))
	out.Write(descTag)
	out.Write(lutBytes)
	raw := out.Bytes()
	binary.BigEndian.PutUint32(raw[0:4], uint32(len(raw)))
	return raw
}

func buildResource8BIM(id uint16, payload []byte) []byte {
	var buf bytes.Buffer
	buf.WriteString("8BIM")
	_ = binary.Write(&buf, binary.BigEndian, id)
	buf.Write([]byte{0, 0}) // empty Pascal string padded to even
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(payload)))
	buf.Write(payload)
	if len(payload)&1 == 1 {
		buf.WriteByte(0)
	}
	return buf.Bytes()
}

func encodeRLEPackBitsRow(row []byte) []byte {
	// Simple literal-run encoder for <= 128-byte chunks
	var out bytes.Buffer
	for i := 0; i < len(row); {
		n := min(128, len(row)-i)
		out.WriteByte(byte(n - 1))
		out.Write(row[i : i+n])
		i += n
	}
	return out.Bytes()
}

func buildLayeredRGBAPSDWith1036Thumb() []byte {
	const w, h = 96, 64
	img := makeAsymmetricPortraitNRGBA(w, h)
	// Make a semi-transparent gradient corner so alpha is exercised
	for y := 0; y < 24; y++ {
		for x := 0; x < 24; x++ {
			c := img.NRGBAAt(x, y)
			c.A = 160
			img.SetNRGBA(x, y, c)
		}
	}
	// Build JPEG matching the canvas (for 8BIM resource 1036)
	var thumbJPG bytes.Buffer
	must(jpeg.Encode(&thumbJPG, img, &jpeg.Options{Quality: 85}))
	// 28-byte Photoshop Thumbnail Resource Header
	var thumbRes bytes.Buffer
	_ = binary.Write(&thumbRes, binary.BigEndian, uint32(1))           // kJpegRGB
	_ = binary.Write(&thumbRes, binary.BigEndian, uint32(w))           // width
	_ = binary.Write(&thumbRes, binary.BigEndian, uint32(h))           // height
	_ = binary.Write(&thumbRes, binary.BigEndian, uint32(w*3))         // widthbytes
	_ = binary.Write(&thumbRes, binary.BigEndian, uint32(w*h*3))       // total size
	_ = binary.Write(&thumbRes, binary.BigEndian, uint32(thumbJPG.Len()))
	_ = binary.Write(&thumbRes, binary.BigEndian, uint16(24))          // bits/pixel
	_ = binary.Write(&thumbRes, binary.BigEndian, uint16(1))           // planes
	thumbRes.Write(thumbJPG.Bytes())
	res := buildResource8BIM(1036, thumbRes.Bytes())

	var buf bytes.Buffer
	buf.WriteString("8BPS")
	_ = binary.Write(&buf, binary.BigEndian, uint16(1))
	buf.Write(make([]byte, 6))
	_ = binary.Write(&buf, binary.BigEndian, uint16(4)) // RGBA
	_ = binary.Write(&buf, binary.BigEndian, uint32(h))
	_ = binary.Write(&buf, binary.BigEndian, uint32(w))
	_ = binary.Write(&buf, binary.BigEndian, uint16(8))
	_ = binary.Write(&buf, binary.BigEndian, uint16(3)) // RGB
	_ = binary.Write(&buf, binary.BigEndian, uint32(0)) // Color Mode Data
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(res)))
	buf.Write(res)
	// Layer & Mask Info: negative layerCount = -1 => merged composite has transparency (white-matted)
	_ = binary.Write(&buf, binary.BigEndian, uint32(6))
	_ = binary.Write(&buf, binary.BigEndian, uint32(2))
	_ = binary.Write(&buf, binary.BigEndian, int16(-1))
	// Compression = 1 (RLE PackBits)
	_ = binary.Write(&buf, binary.BigEndian, uint16(1))
	planes := [4][]byte{make([]byte, w*h), make([]byte, w*h), make([]byte, w*h), make([]byte, w*h)}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := img.NRGBAAt(x, y)
			a := uint32(c.A)
			// White-matte premultiplied storage per PSD spec
			wr := uint8((uint32(c.R)*a + 127) / 255 + (255 - a))
			wg := uint8((uint32(c.G)*a + 127) / 255 + (255 - a))
			wb := uint8((uint32(c.B)*a + 127) / 255 + (255 - a))
			i := y*w + x
			planes[0][i], planes[1][i], planes[2][i], planes[3][i] = wr, wg, wb, c.A
		}
	}
	var encodedRows [][]byte
	for c := 0; c < 4; c++ {
		for y := 0; y < h; y++ {
			encodedRows = append(encodedRows, encodeRLEPackBitsRow(planes[c][y*w:(y+1)*w]))
		}
	}
	for _, r := range encodedRows {
		_ = binary.Write(&buf, binary.BigEndian, uint16(len(r)))
	}
	for _, r := range encodedRows {
		buf.Write(r)
	}
	return buf.Bytes()
}

func buildCMYK16BitPSD() []byte {
	const w, h = 48, 32
	icc := buildCMYKMFT1ICC("CompatCMYK16", [3]uint8{40, 22, 10})
	res := buildResource8BIM(1039, icc)
	var buf bytes.Buffer
	buf.WriteString("8BPS")
	_ = binary.Write(&buf, binary.BigEndian, uint16(1))
	buf.Write(make([]byte, 6))
	_ = binary.Write(&buf, binary.BigEndian, uint16(4)) // CMYK
	_ = binary.Write(&buf, binary.BigEndian, uint32(h))
	_ = binary.Write(&buf, binary.BigEndian, uint32(w))
	_ = binary.Write(&buf, binary.BigEndian, uint16(16)) // 16-bit
	_ = binary.Write(&buf, binary.BigEndian, uint16(4))  // CMYK mode
	_ = binary.Write(&buf, binary.BigEndian, uint32(0))
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(res)))
	buf.Write(res)
	_ = binary.Write(&buf, binary.BigEndian, uint32(0)) // Layer/Mask
	_ = binary.Write(&buf, binary.BigEndian, uint16(0)) // Raw
	for c := 0; c < 4; c++ {
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				v := uint16(((c*8000 + x*600 + y*400) % 60000) + 2000)
				_ = binary.Write(&buf, binary.BigEndian, v)
			}
		}
	}
	return buf.Bytes()
}

func buildMultiCUR() []byte {
	makePNG := func(sz int, c0, c1 color.NRGBA) []byte {
		var b bytes.Buffer
		must(png.Encode(&b, makeGradientNRGBA(sz, sz, c0, c1)))
		return b.Bytes()
	}
	p32 := makePNG(32, color.NRGBA{R: 30, G: 180, B: 240, A: 255}, color.NRGBA{R: 255, G: 90, B: 160, A: 180})
	p64 := makePNG(64, color.NRGBA{R: 30, G: 180, B: 240, A: 255}, color.NRGBA{R: 255, G: 90, B: 160, A: 180})
	var buf bytes.Buffer
	buf.Write([]byte{0, 0, 2, 0, 2, 0}) // CUR type=2, count=2
	off0 := uint32(6 + 2*16)
	off1 := off0 + uint32(len(p32))
	writeEnt := func(sz byte, hx, hy uint16, length, off uint32) {
		var ent [16]byte
		ent[0], ent[1] = sz, sz
		binary.LittleEndian.PutUint16(ent[4:6], hx)
		binary.LittleEndian.PutUint16(ent[6:8], hy)
		binary.LittleEndian.PutUint32(ent[8:12], length)
		binary.LittleEndian.PutUint32(ent[12:16], off)
		buf.Write(ent[:])
	}
	writeEnt(32, 4, 4, uint32(len(p32)), off0)
	writeEnt(64, 8, 8, uint32(len(p64)), off1)
	buf.Write(p32)
	buf.Write(p64)
	return buf.Bytes()
}

func buildHeaderless32DIB() []byte {
	const w, h = 64, 48
	img := makeGradientNRGBA(w, h, color.NRGBA{R: 20, G: 120, B: 240, A: 255}, color.NRGBA{R: 240, G: 200, B: 50, A: 255})
	out := make([]byte, 40+w*h*4)
	binary.LittleEndian.PutUint32(out[0:4], 40)
	binary.LittleEndian.PutUint32(out[4:8], w)
	binary.LittleEndian.PutUint32(out[8:12], h) // bottom-up
	binary.LittleEndian.PutUint16(out[12:14], 1)
	binary.LittleEndian.PutUint16(out[14:16], 32)
	for y := 0; y < h; y++ {
		sy := h - 1 - y
		for x := 0; x < w; x++ {
			c := img.NRGBAAt(x, sy)
			off := 40 + (y*w+x)*4
			out[off+0], out[off+1], out[off+2], out[off+3] = c.B, c.G, c.R, 255
		}
	}
	return out
}

func buildJPEGWithExifOrient6AndP3() []byte {
	// Raw pixel buffer is 120x80 (landscape). With EXIF Orientation=6 (Rotate 90 CW),
	// displayed dimensions MUST be 80x120 (portrait).
	raw := makeAsymmetricPortraitNRGBA(120, 80)
	thumb := makeAsymmetricPortraitNRGBA(120, 80)
	var mainBuf, thumbBuf bytes.Buffer
	must(jpeg.Encode(&mainBuf, raw, &jpeg.Options{Quality: 90}))
	must(jpeg.Encode(&thumbBuf, thumb, &jpeg.Options{Quality: 85}))
	tb := thumbBuf.Bytes()

	var exif bytes.Buffer
	exif.Write([]byte{'I', 'I', 0x2A, 0x00})
	_ = binary.Write(&exif, binary.LittleEndian, uint32(8))
	// IFD0: Orientation = 6
	_ = binary.Write(&exif, binary.LittleEndian, uint16(1))
	_ = binary.Write(&exif, binary.LittleEndian, uint16(0x0112))
	_ = binary.Write(&exif, binary.LittleEndian, uint16(3))
	_ = binary.Write(&exif, binary.LittleEndian, uint32(1))
	_ = binary.Write(&exif, binary.LittleEndian, uint32(6))
	_ = binary.Write(&exif, binary.LittleEndian, uint32(26))
	// IFD1: JPEGInterchangeFormat & Length
	_ = binary.Write(&exif, binary.LittleEndian, uint16(2))
	_ = binary.Write(&exif, binary.LittleEndian, uint16(0x0201))
	_ = binary.Write(&exif, binary.LittleEndian, uint16(4))
	_ = binary.Write(&exif, binary.LittleEndian, uint32(1))
	_ = binary.Write(&exif, binary.LittleEndian, uint32(56))
	_ = binary.Write(&exif, binary.LittleEndian, uint16(0x0202))
	_ = binary.Write(&exif, binary.LittleEndian, uint16(4))
	_ = binary.Write(&exif, binary.LittleEndian, uint32(1))
	_ = binary.Write(&exif, binary.LittleEndian, uint32(len(tb)))
	_ = binary.Write(&exif, binary.LittleEndian, uint32(0))
	exif.Write(tb)

	p3ICC := buildRGBICC(
		"Display P3",
		[3]float64{0.51512, 0.24120, -0.00105},
		[3]float64{0.29198, 0.69225, 0.04189},
		[3]float64{0.15710, 0.06657, 0.78407},
		2.2,
	)
	app1 := append([]byte("Exif\x00\x00"), exif.Bytes()...)
	app2 := append([]byte("ICC_PROFILE\x00\x01\x01"), p3ICC...)
	var out bytes.Buffer
	out.Write(mainBuf.Bytes()[:2])
	out.Write([]byte{0xFF, 0xE1, byte((len(app1) + 2) >> 8), byte(len(app1) + 2)})
	out.Write(app1)
	out.Write([]byte{0xFF, 0xE2, byte((len(app2) + 2) >> 8), byte(len(app2) + 2)})
	out.Write(app2)
	out.Write(mainBuf.Bytes()[2:])
	return out.Bytes()
}

func buildPlainJFIF() []byte {
	var buf bytes.Buffer
	must(jpeg.Encode(&buf, makeGradientNRGBA(96, 64, color.NRGBA{R: 255, G: 140, B: 40, A: 255}, color.NRGBA{R: 40, G: 80, B: 200, A: 255}), &jpeg.Options{Quality: 88}))
	// Standard Go jpeg.Encode emits NO APP1 EXIF segment (clean JFIF/baseline JPEG).
	return buf.Bytes()
}

func encodeWICFile(path string, clsidEnc, pf syscall.GUID, w, h, stride int, pix []byte) []byte {
	p16, err := syscall.UTF16PtrFromString(path)
	must(err)
	var encErr string
	hr, _, _ := ole32DLL.NewProc("CoInitializeEx").Call(0, 0)
	_ = hr
	var factory uintptr
	r, _, _ := ole32DLL.NewProc("CoCreateInstance").Call(
		uintptr(unsafe.Pointer(&clsidWICFactory)), 0, 1,
		uintptr(unsafe.Pointer(&iidWICFactory)), uintptr(unsafe.Pointer(&factory)),
	)
	if wincom.Failed(r) || factory == 0 {
		panic(fmt.Sprintf("CoCreateInstance WIC factory failed: 0x%x", uint32(r)))
	}
	defer wincom.Release(factory)

	var stream, enc, frame uintptr
	defer func() {
		if frame != 0 {
			wincom.Release(frame)
		}
		if enc != 0 {
			wincom.Release(enc)
		}
		if stream != 0 {
			wincom.Release(stream)
		}
	}()
	if wincom.Failed(wincom.Call(factory, 14, uintptr(unsafe.Pointer(&stream)))) {
		panic("CreateStream failed")
	}
	const genericWrite = 0x40000000
	if wincom.Failed(wincom.Call(stream, 15, uintptr(unsafe.Pointer(p16)), genericWrite)) {
		panic("InitializeFromFilename failed")
	}
	if wincom.Failed(wincom.Call(factory, 8, uintptr(unsafe.Pointer(&clsidEnc)), 0, uintptr(unsafe.Pointer(&enc)))) {
		panic("CreateEncoder failed")
	}
	if wincom.Failed(wincom.Call(enc, 3, stream, 2)) {
		panic("Encoder.Initialize failed")
	}
	if wincom.Failed(wincom.Call(enc, 10, uintptr(unsafe.Pointer(&frame)), 0)) {
		panic("CreateNewFrame failed")
	}
	if wincom.Failed(wincom.Call(frame, 3, 0)) {
		panic("Frame.Initialize failed")
	}
	if wincom.Failed(wincom.Call(frame, 4, uintptr(w), uintptr(h))) {
		panic("Frame.SetSize failed")
	}
	reqPF := pf
	if wincom.Failed(wincom.Call(frame, 6, uintptr(unsafe.Pointer(&reqPF)))) || reqPF != pf {
		encErr = fmt.Sprintf("SetPixelFormat failed or mutated: req=%v got=%v", pf, reqPF)
	}
	if encErr != "" {
		panic(encErr)
	}
	if wincom.Failed(wincom.Call(frame, 10, uintptr(h), uintptr(stride), uintptr(len(pix)), uintptr(unsafe.Pointer(&pix[0])))) {
		panic("WritePixels failed")
	}
	if wincom.Failed(wincom.Call(frame, 12)) {
		panic("Frame.Commit failed")
	}
	if wincom.Failed(wincom.Call(enc, 11)) {
		panic("Encoder.Commit failed")
	}
	// Release all handles explicitly before reading back the file on disk.
	wincom.Release(frame)
	frame = 0
	wincom.Release(enc)
	enc = 0
	wincom.Release(stream)
	stream = 0
	data, err := os.ReadFile(path)
	must(err)
	return data
}

func buildCMYKJPEWithICC() []byte {
	const w, h = 64, 48
	pix := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			off := (y*w + x) * 4
			pix[off+0] = uint8(x * 3)
			pix[off+1] = uint8(y * 4)
			pix[off+2] = 160
			pix[off+3] = 20
		}
	}
	tmp := filepath.Join(os.TempDir(), "aicsiy_cmyk_tmp.jpe")
	defer os.Remove(tmp)
	raw := encodeWICFile(tmp, clsidJpegEnc, pf32bppCMYK, w, h, w*4, pix)
	// Inject CMYK ICC APP2 segment right after SOI so CMYK ICC path is covered.
	icc := buildCMYKMFT1ICC("CompatCMYKJPEG", [3]uint8{44, 24, 12})
	app2 := append([]byte("ICC_PROFILE\x00\x01\x01"), icc...)
	var out bytes.Buffer
	out.Write(raw[:2])
	out.Write([]byte{0xFF, 0xE2, byte((len(app2) + 2) >> 8), byte(len(app2) + 2)})
	out.Write(app2)
	out.Write(raw[2:])
	return out.Bytes()
}

func buildMultiPage16BitTIFF() []byte {
	const w, h = 48, 32
	var p0 bytes.Buffer
	img16 := image.NewNRGBA64(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img16.SetNRGBA64(x, y, color.NRGBA64{
				R: uint16(x * 1300), G: uint16(y * 1900), B: 45000, A: 65535,
			})
		}
	}
	must(tiff.Encode(&p0, img16, nil))
	var p1 bytes.Buffer
	img8 := makeGradientNRGBA(32, 32, color.NRGBA{R: 255, G: 60, B: 60, A: 255}, color.NRGBA{R: 60, G: 255, B: 140, A: 255})
	must(tiff.Encode(&p1, img8, nil))
	return mergeTwoTIFFPages(p0.Bytes(), p1.Bytes())
}

func mergeTwoTIFFPages(a, b []byte) []byte {
	// Both Go tiff.Encode outputs are little-endian II\x2A\x00 classic TIFFs.
	base := uint32(len(a))
	if base&1 == 1 {
		a = append(a, 0)
		base++
	}
	out := make([]byte, int(base)+len(b))
	copy(out, a)
	copy(out[base:], b)
	// Walk IFD0 in a to find its nextIFD slot and point it to b's relocated IFD.
	ifd0 := binary.LittleEndian.Uint32(out[4:8])
	cnt0 := int(binary.LittleEndian.Uint16(out[ifd0 : ifd0+2]))
	next0Pos := int(ifd0) + 2 + cnt0*12
	ifd1Rel := binary.LittleEndian.Uint32(b[4:8])
	ifd1Abs := base + ifd1Rel
	binary.LittleEndian.PutUint32(out[next0Pos:next0Pos+4], ifd1Abs)
	// Relocate pointer-valued tags in IFD1 (strip offsets, bitsPerSample, etc.).
	cnt1 := int(binary.LittleEndian.Uint16(out[ifd1Abs : ifd1Abs+2]))
	typeSize := func(t uint16) uint32 {
		switch t {
		case 1, 2, 6, 7:
			return 1
		case 3, 8:
			return 2
		case 4, 9, 11:
			return 4
		case 5, 10, 12:
			return 8
		default:
			return 1
		}
	}
	for i := 0; i < cnt1; i++ {
		e := int(ifd1Abs) + 2 + i*12
		typ := binary.LittleEndian.Uint16(out[e+2 : e+4])
		num := binary.LittleEndian.Uint32(out[e+4 : e+8])
		tag := binary.LittleEndian.Uint16(out[e : e+2])
		totalBytes := num * typeSize(typ)
		if totalBytes > 4 {
			oldOff := binary.LittleEndian.Uint32(out[e+8 : e+12])
			binary.LittleEndian.PutUint32(out[e+8:e+12], oldOff+base)
		} else if tag == 273 && num == 1 {
			oldOff := binary.LittleEndian.Uint32(out[e+8 : e+12])
			binary.LittleEndian.PutUint32(out[e+8:e+12], oldOff+base)
		}
	}
	return out
}

func buildSmallJXR(path string) []byte {
	const w, h = 96, 64
	stride := (w*3 + 3) &^ 3
	pix := make([]byte, stride*h)
	img := makeGradientNRGBA(w, h, color.NRGBA{R: 30, G: 210, B: 180, A: 255}, color.NRGBA{R: 255, G: 110, B: 40, A: 255})
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := img.NRGBAAt(x, y)
			pix[y*stride+x*3+0] = c.B
			pix[y*stride+x*3+1] = c.G
			pix[y*stride+x*3+2] = c.R
		}
	}
	return encodeWICFile(path, clsidWmpEnc, pf24bppBGR, w, h, stride, pix)
}

func buildAnimatedWebP() []byte {
	const w, h = 48, 48
	writeChunk := func(dst *bytes.Buffer, tag string, payload []byte) {
		dst.WriteString(tag)
		_ = binary.Write(dst, binary.LittleEndian, uint32(len(payload)))
		dst.Write(payload)
		if len(payload)&1 == 1 {
			dst.WriteByte(0)
		}
	}
	colors := [][2]color.NRGBA{
		{{R: 240, G: 60, B: 60, A: 255}, {R: 255, G: 200, B: 60, A: 255}},
		{{R: 40, G: 220, B: 110, A: 255}, {R: 40, G: 160, B: 240, A: 255}},
		{{R: 90, G: 80, B: 240, A: 255}, {R: 240, G: 80, B: 200, A: 255}},
	}
	var body bytes.Buffer
	var vp8x [10]byte
	vp8x[0] = 0x12 // Alpha + Animation
	vp8x[4] = w - 1
	vp8x[7] = h - 1
	writeChunk(&body, "VP8X", vp8x[:])
	writeChunk(&body, "ANIM", []byte{0, 0, 0, 0, 0, 0})
	for _, pair := range colors {
		fullWebP, err := editor.EncodeWebPLossless(makeGradientNRGBA(w, h, pair[0], pair[1]))
		must(err)
		// Strip RIFF(12) + VP8L(8) header to get raw VP8L payload.
		if string(fullWebP[12:16]) != "VP8L" {
			panic("unexpected lossless WebP chunk")
		}
		vp8lLen := binary.LittleEndian.Uint32(fullWebP[16:20])
		vp8l := fullWebP[20 : 20+vp8lLen]
		var anmf bytes.Buffer
		var hdr [16]byte
		hdr[6] = w - 1
		hdr[9] = h - 1
		hdr[12] = 120 // 120ms duration
		anmf.Write(hdr[:])
		writeChunk(&anmf, "VP8L", vp8l)
		writeChunk(&body, "ANMF", anmf.Bytes())
	}
	var out bytes.Buffer
	out.WriteString("RIFF")
	_ = binary.Write(&out, binary.LittleEndian, uint32(4+body.Len()))
	out.WriteString("WEBP")
	out.Write(body.Bytes())
	return out.Bytes()
}

func build10BitAlphaAVIF() []byte {
	const w, h = 64, 48
	img := image.NewNRGBA64(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			a := uint16(65535)
			if x < w/3 {
				a = uint16(32000)
			}
			img.SetNRGBA64(x, y, color.NRGBA64{
				R: uint16(x * 1000), G: uint16(y * 1300), B: 50000, A: a,
			})
		}
	}
	var buf bytes.Buffer
	must(avif.Encode(&buf, img, avif.EncodeOptions{Quality: 85, Speed: 8, Threads: 1}))
	return buf.Bytes()
}

func buildSmallJXL() []byte {
	var buf bytes.Buffer
	must(jxl.Encode(&buf, makeGradientNRGBA(64, 48, color.NRGBA{R: 50, G: 210, B: 180, A: 255}, color.NRGBA{R: 120, G: 60, B: 230, A: 255}), jxl.EncodeOptions{Quality: 90, Effort: 3, Threads: 1}))
	return buf.Bytes()
}

func buildHDRPQ16PNG() []byte {
	const w, h = 64, 48
	img := image.NewNRGBA64(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint16(radiance.ToPQ(float64(x)/float64(w-1)*3.0) * 65535)
			img.SetNRGBA64(x, y, color.NRGBA64{R: v, G: v / 2, B: 20000, A: 65535})
		}
	}
	var buf bytes.Buffer
	must(png.Encode(&buf, img))
	return radiance.TagPNG(buf.Bytes())
}

func buildTallWebtoonPNG() []byte {
	const w, h = 64, 14000
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		band := uint8((y / 100) % 255)
		r := band
		g := uint8(255 - band)
		b := uint8((y / 600) * 10)
		row := img.Pix[y*img.Stride : y*img.Stride+w*4]
		for x := 0; x < w*4; x += 4 {
			row[x+0], row[x+1], row[x+2], row[x+3] = r, g, b, 255
		}
	}
	var buf bytes.Buffer
	must(png.Encode(&buf, img))
	return buf.Bytes()
}

func floatToHalf(f float32) uint16 {
	bits := math.Float32bits(f)
	sign := (bits >> 16) & 0x8000
	exp := int((bits>>23)&0xFF) - 127 + 15
	mant := bits & 0x7FFFFF
	if exp <= 0 {
		return uint16(sign)
	}
	if exp >= 31 {
		return uint16(sign | 0x7C00)
	}
	return uint16(sign | uint32(exp<<10) | (mant >> 13))
}

func buildEXRWithPreview() []byte {
	const w, h = 32, 24
	const pw, ph = 16, 12
	var buf bytes.Buffer
	buf.Write([]byte{0x76, 0x2F, 0x31, 0x01})
	_ = binary.Write(&buf, binary.LittleEndian, uint32(2)) // version 2, scanline

	writeAttr := func(name, typ string, val []byte) {
		buf.WriteString(name)
		buf.WriteByte(0)
		buf.WriteString(typ)
		buf.WriteByte(0)
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(val)))
		buf.Write(val)
	}
	var ch bytes.Buffer
	for _, cname := range []string{"B", "G", "R"} {
		ch.WriteString(cname)
		ch.WriteByte(0)
		_ = binary.Write(&ch, binary.LittleEndian, int32(1)) // HALF
		ch.WriteByte(0)                                      // pLinear
		ch.Write([]byte{0, 0, 0})                            // reserved
		_ = binary.Write(&ch, binary.LittleEndian, int32(1)) // xSampling
		_ = binary.Write(&ch, binary.LittleEndian, int32(1)) // ySampling
	}
	ch.WriteByte(0)
	writeAttr("channels", "chlist", ch.Bytes())
	writeAttr("compression", "compression", []byte{0}) // NONE
	var win [16]byte
	binary.LittleEndian.PutUint32(win[8:12], w-1)
	binary.LittleEndian.PutUint32(win[12:16], h-1)
	writeAttr("dataWindow", "box2i", win[:])
	writeAttr("displayWindow", "box2i", win[:])
	writeAttr("lineOrder", "lineOrder", []byte{0})
	var par [4]byte
	binary.LittleEndian.PutUint32(par[:], math.Float32bits(1.0))
	writeAttr("pixelAspectRatio", "float", par[:])
	writeAttr("screenWindowCenter", "v2f", make([]byte, 8))
	writeAttr("screenWindowWidth", "float", par[:])

	// Standard OpenEXR preview attribute: width(u32), height(u32), RGBA8 pixels
	prev := make([]byte, 8+pw*ph*4)
	binary.LittleEndian.PutUint32(prev[0:4], pw)
	binary.LittleEndian.PutUint32(prev[4:8], ph)
	for y := 0; y < ph; y++ {
		for x := 0; x < pw; x++ {
			o := 8 + (y*pw+x)*4
			prev[o+0] = 240 // bright orange preview (matches scanlines below)
			prev[o+1] = 120
			prev[o+2] = 40
			prev[o+3] = 255
		}
	}
	writeAttr("preview", "preview", prev)
	buf.WriteByte(0) // end header

	// Offset table (h scanline chunks)
	tablePos := buf.Len()
	buf.Write(make([]byte, h*8))
	offsets := make([]uint64, h)
	rowBytes := w * 3 * 2
	for y := 0; y < h; y++ {
		offsets[y] = uint64(buf.Len())
		_ = binary.Write(&buf, binary.LittleEndian, int32(y))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(rowBytes))
		// B, G, R planes (linear equivalents of warm orange)
		for _, val := range []float32{0.02, 0.19, 0.87} {
			hv := floatToHalf(val)
			for x := 0; x < w; x++ {
				_ = binary.Write(&buf, binary.LittleEndian, hv)
			}
		}
	}
	raw := buf.Bytes()
	for y := 0; y < h; y++ {
		binary.LittleEndian.PutUint64(raw[tablePos+y*8:], offsets[y])
	}
	return raw
}

func buildZipArchive(files map[string][]byte) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		w, err := zw.Create(name)
		must(err)
		_, err = w.Write(data)
		must(err)
	}
	must(zw.Close())
	return buf.Bytes()
}

func buildTarArchive(files map[string][]byte) []byte {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for name, data := range files {
		must(tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data))}))
		_, err := tw.Write(data)
		must(err)
	}
	must(tw.Close())
	return buf.Bytes()
}

func gzipBytes(raw []byte) []byte {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	_, err := gw.Write(raw)
	must(err)
	must(gw.Close())
	return buf.Bytes()
}

func buildValidPNG(w, h int, c0, c1 color.NRGBA) []byte {
	var buf bytes.Buffer
	must(png.Encode(&buf, makeGradientNRGBA(w, h, c0, c1)))
	return buf.Bytes()
}

func bzip2EmptyOrCopy() {
	// Go stdlib has compress/bzip2 reader only; generate a valid minimal bzip2 file via pure-Go block?
	// We'll use tar_backend's bzip2 compatibility check with a tiny valid bz2 stream embedded below if needed.
}

func main() {
	outDir := filepath.Join("testdata", "compat")
	malDir := filepath.Join(outDir, "malformed")
	must(os.MkdirAll(malDir, 0o755))

	writeFile(filepath.Join(outDir, "01_layered_rgba.psd"), buildLayeredRGBAPSDWith1036Thumb())
	writeFile(filepath.Join(outDir, "02_cmyk_16bit.psd"), buildCMYK16BitPSD())
	writeFile(filepath.Join(outDir, "03_cursor_multi.cur"), buildMultiCUR())
	writeFile(filepath.Join(outDir, "04_headerless_32bpp.dib"), buildHeaderless32DIB())
	jpegOrient6 := buildJPEGWithExifOrient6AndP3()
	writeFile(filepath.Join(outDir, "05_exif_orient6_p3.jpeg"), jpegOrient6)
	writeFile(filepath.Join(outDir, "06_no_exif_thumb.jfif"), buildPlainJFIF())
	writeFile(filepath.Join(outDir, "07_cmyk_icc.jpe"), buildCMYKJPEWithICC())
	writeFile(filepath.Join(outDir, "08_multipage_16bit.tiff"), buildMultiPage16BitTIFF())
	writeFile(filepath.Join(outDir, "09_hdphoto.wdp"), buildSmallJXR(filepath.Join(outDir, "09_hdphoto.wdp")))
	writeFile(filepath.Join(outDir, "10_hdphoto.hdp"), buildSmallJXR(filepath.Join(outDir, "10_hdphoto.hdp")))
	writeFile(filepath.Join(outDir, "11_animated_vp8x.webp"), buildAnimatedWebP())
	writeFile(filepath.Join(outDir, "12_10bit_alpha.avif"), build10BitAlphaAVIF())
	writeFile(filepath.Join(outDir, "13_hdr_pq_16bit.png"), buildHDRPQ16PNG())
	writeFile(filepath.Join(outDir, "14_tall_webtoon_tile.png"), buildTallWebtoonPNG())
	alphaPNG := buildValidPNG(64, 48, color.NRGBA{R: 255, G: 80, B: 80, A: 255}, color.NRGBA{R: 40, G: 180, B: 255, A: 60})
	writeFile(filepath.Join(outDir, "15_alpha_transparent.png"), alphaPNG)
	alphaWebP, err := editor.EncodeWebPLossless(makeGradientNRGBA(64, 48, color.NRGBA{R: 60, G: 240, B: 120, A: 255}, color.NRGBA{R: 240, G: 80, B: 200, A: 80}))
	must(err)
	writeFile(filepath.Join(outDir, "16_alpha_transparent.webp"), alphaWebP)
	writeFile(filepath.Join(outDir, "17_exr_preview.exr"), buildEXRWithPreview())
	jxlBytes := buildSmallJXL()
	writeFile(filepath.Join(outDir, "18_small_vardct.jxl"), jxlBytes)

	arcFiles := map[string][]byte{
		"ch01/01_orient.jpeg": jpegOrient6,
		"ch01/02_alpha.png":   alphaPNG,
	}
	writeFile(filepath.Join(outDir, "19_album.zip"), buildZipArchive(arcFiles))
	writeFile(filepath.Join(outDir, "20_comic.cbz"), buildZipArchive(arcFiles))
	tarBytes := buildTarArchive(arcFiles)
	writeFile(filepath.Join(outDir, "21_bundle.tar"), tarBytes)
	gzTar := gzipBytes(tarBytes)
	writeFile(filepath.Join(outDir, "22_bundle.tar.gz"), gzTar)
	writeFile(filepath.Join(outDir, "23_bundle.tgz"), gzTar)

	// Malformed negative fixtures
	writeFile(filepath.Join(malDir, "zero_bytes.png"), nil)
	writeFile(filepath.Join(malDir, "truncated.jpg"), []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F'})
	writeFile(filepath.Join(malDir, "png_disguised_as.jpg"), alphaPNG)
	writeFile(filepath.Join(malDir, "corrupt_psd.psd"), []byte("8BPS\x00\x01\x00\x00\x00\x00\x00\x00\x00\x04\x00\x00\x00\x10\x00\x00\x00\x10\x00\x08\x00\x03\x00\x00\x00\x00"))
	writeFile(filepath.Join(malDir, "corrupt_exr.exr"), []byte{0x76, 0x2F, 0x31, 0x01, 0x02, 0x00, 0x00, 0x00, 'b', 'a', 'd'})
	writeFile(filepath.Join(malDir, "corrupt_zip.cbz"), []byte("PK\x03\x04corrupted"))

	// Suppress unused import warnings when zlib/crc32 are referenced for consistency.
	_, _ = zlib.NewReader, crc32.ChecksumIEEE
}
