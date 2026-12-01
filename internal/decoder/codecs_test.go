package decoder

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/gen2brain/gav1d/avif"
	"github.com/gen2brain/h265/heic"
	"github.com/gen2brain/jxl"
)

func TestL2PureGoSIMDCodecsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	src := makeSampleImage(64, 48)

	// 1. AVIF via gen2brain/gav1d
	avifPath := filepath.Join(dir, "test.avif")
	var buf bytes.Buffer
	if err := avif.Encode(&buf, src, avif.EncodeOptions{Quality: 70, Speed: 8}); err != nil {
		t.Fatalf("avif.Encode failed: %v", err)
	}
	if err := os.WriteFile(avifPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	asset, err := Decode(context.Background(), avifPath)
	if err != nil {
		t.Fatalf("Decode AVIF failed: %v", err)
	}
	if asset.Format != FormatAVIF || asset.Width != 64 || asset.Height != 48 || asset.Bitmap == nil {
		t.Fatalf("Unexpected AVIF asset: %+v", asset)
	}

	// 2. HEIC via gen2brain/h265
	heicPath := filepath.Join(dir, "test.heic")
	buf.Reset()
	if err := heic.Encode(&buf, src, heic.EncodeOptions{Quality: 70}); err != nil {
		t.Fatalf("heic.Encode failed: %v", err)
	}
	if err := os.WriteFile(heicPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	asset, err = Decode(context.Background(), heicPath)
	if err != nil {
		t.Fatalf("Decode HEIC failed: %v", err)
	}
	if asset.Format != FormatHEIC || asset.Width != 64 || asset.Height != 48 || asset.Bitmap == nil {
		t.Fatalf("Unexpected HEIC asset: %+v", asset)
	}

	// 3. JPEG XL via gen2brain/jxl
	jxlPath := filepath.Join(dir, "test.jxl")
	buf.Reset()
	if err := jxl.Encode(&buf, src, jxl.EncodeOptions{Quality: 90}); err != nil {
		t.Fatalf("jxl.Encode failed: %v", err)
	}
	if err := os.WriteFile(jxlPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	asset, err = Decode(context.Background(), jxlPath)
	if err != nil {
		t.Fatalf("Decode JXL failed: %v", err)
	}
	if asset.Format != FormatJXL || asset.Width != 64 || asset.Height != 48 || asset.Bitmap == nil {
		t.Fatalf("Unexpected JXL asset: %+v", asset)
	}
}

func TestL3TGAAndL4FujifilmRAFPreview(t *testing.T) {
	dir := t.TempDir()

	// Synthetic uncompressed 24-bit TGA (16x16)
	tgaPath := filepath.Join(dir, "texture.tga")
	tga := make([]byte, 18+16*16*3)
	tga[2] = 2 // uncompressed true-color
	binary.LittleEndian.PutUint16(tga[12:14], 16)
	binary.LittleEndian.PutUint16(tga[14:16], 16)
	tga[16] = 24
	if err := os.WriteFile(tgaPath, tga, 0o644); err != nil {
		t.Fatal(err)
	}
	asset, err := Decode(context.Background(), tgaPath)
	if err != nil {
		t.Fatalf("Decode TGA failed: %v", err)
	}
	if asset.Format != FormatTGA || asset.Width != 16 || asset.Height != 16 {
		t.Fatalf("Unexpected TGA asset: %+v", asset)
	}

	// Synthetic Fujifilm .raf containing an embedded 320x240 JPEG preview at offset 0x100
	rafPath := filepath.Join(dir, "DSCF0001.raf")
	previewImg := image.NewRGBA(image.Rect(0, 0, 320, 240))
	for y := 0; y < 240; y++ {
		for x := 0; x < 320; x++ {
			previewImg.SetRGBA(x, y, color.RGBA{R: 30, G: 120, B: 200, A: 255})
		}
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, previewImg, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	jpgBytes := jpgBuf.Bytes()

	raf := make([]byte, 0x100+len(jpgBytes))
	copy(raf[:16], []byte("FUJIFILMCCD-RAW "))
	binary.BigEndian.PutUint32(raf[0x54:0x58], 0x100)
	binary.BigEndian.PutUint32(raf[0x58:0x5C], uint32(len(jpgBytes)))
	copy(raf[0x100:], jpgBytes)
	if err := os.WriteFile(rafPath, raf, 0o644); err != nil {
		t.Fatal(err)
	}

	asset, err = Decode(context.Background(), rafPath)
	if err != nil {
		t.Fatalf("Decode Fujifilm RAF failed: %v", err)
	}
	if asset.Format != FormatRAW || !asset.PreviewOnly || asset.Width != 320 || asset.Height != 240 || asset.FormatLabel != "RAF RAW" {
		t.Fatalf("Unexpected RAF asset: %+v", asset)
	}

	// Synthetic uncompressed HALF-float OpenEXR (4x2 RGB)
	exrPath := filepath.Join(dir, "render.exr")
	var exr bytes.Buffer
	exr.Write([]byte{0x76, 0x2F, 0x31, 0x01, 0x02, 0x00, 0x00, 0x00})
	writeAttr := func(name, typ string, val []byte) {
		exr.WriteString(name)
		exr.WriteByte(0)
		exr.WriteString(typ)
		exr.WriteByte(0)
		_ = binary.Write(&exr, binary.LittleEndian, uint32(len(val)))
		exr.Write(val)
	}
	var chVal bytes.Buffer
	for _, cn := range []string{"B", "G", "R"} {
		chVal.WriteString(cn)
		chVal.WriteByte(0)
		_ = binary.Write(&chVal, binary.LittleEndian, int32(1))  // HALF
		_ = binary.Write(&chVal, binary.LittleEndian, uint32(0)) // pLinear + reserved
		_ = binary.Write(&chVal, binary.LittleEndian, int32(1))  // xSampling
		_ = binary.Write(&chVal, binary.LittleEndian, int32(1))  // ySampling
	}
	chVal.WriteByte(0)
	writeAttr("channels", "chlist", chVal.Bytes())
	writeAttr("compression", "compression", []byte{0}) // NO_COMPRESSION
	var dw bytes.Buffer
	_ = binary.Write(&dw, binary.LittleEndian, [4]int32{0, 0, 3, 1}) // 4x2
	writeAttr("dataWindow", "box2i", dw.Bytes())
	writeAttr("displayWindow", "box2i", dw.Bytes())
	exr.WriteByte(0) // end of header

	tableStart := exr.Len()
	lineBytes := 4 * 3 * 2 // 4 pixels * 3 channels * 2 bytes
	off0 := uint64(tableStart + 16)
	off1 := off0 + uint64(8+lineBytes)
	_ = binary.Write(&exr, binary.LittleEndian, off0)
	_ = binary.Write(&exr, binary.LittleEndian, off1)
	for y := int32(0); y < 2; y++ {
		_ = binary.Write(&exr, binary.LittleEndian, y)
		_ = binary.Write(&exr, binary.LittleEndian, uint32(lineBytes))
		for c := 0; c < 3; c++ {
			for x := 0; x < 4; x++ {
				_ = binary.Write(&exr, binary.LittleEndian, uint16(0x3C00)) // 1.0 in IEEE binary16
			}
		}
	}
	if err := os.WriteFile(exrPath, exr.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	exrAsset, err := Decode(context.Background(), exrPath)
	if err != nil {
		t.Fatalf("Decode OpenEXR failed: %v", err)
	}
	if exrAsset.Format != FormatEXR || exrAsset.Width != 4 || exrAsset.Height != 2 || exrAsset.Bitmap == nil {
		t.Fatalf("Unexpected OpenEXR asset: %+v", exrAsset)
	}
}
