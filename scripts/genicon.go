//go:build ignore

package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

func readAppVersion() (str string, parts [4]uint16) {
	str = "0.1.0"
	parts = [4]uint16{0, 1, 0, 0}
	data, err := os.ReadFile(filepath.Join("internal", "app", "state.go"))
	if err != nil {
		return str, parts
	}
	re := regexp.MustCompile(`Version\s*=\s*"([^"]+)"`)
	m := re.FindSubmatch(data)
	if len(m) < 2 {
		return str, parts
	}
	str = strings.TrimSpace(string(m[1]))
	clean := strings.SplitN(str, "-", 2)[0]
	segs := strings.Split(clean, ".")
	for i := 0; i < len(segs) && i < 4; i++ {
		if n, err := strconv.Atoi(segs[i]); err == nil && n >= 0 && n <= 65535 {
			parts[i] = uint16(n)
		}
	}
	return str, parts
}

const embedIconSize = 256

var winIconSizes = []int{16, 24, 32, 48, 64, 128, 256}

func loadNRGBA(path string) (*image.NRGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst, nil
}

// resizePremul shrinks (or copies) img to dstSize x dstSize with premultiplied box averaging so transparent edges stay clean.
func resizePremul(img *image.NRGBA, dstSize int) *image.NRGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == dstSize && h == dstSize {
		out := image.NewNRGBA(image.Rect(0, 0, dstSize, dstSize))
		copy(out.Pix, img.Pix)
		return out
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dstSize, dstSize))
	sx, sy := float64(w)/float64(dstSize), float64(h)/float64(dstSize)

	for y := 0; y < dstSize; y++ {
		y0 := int(float64(y) * sy)
		y1 := max(int(float64(y+1)*sy), y0+1)
		for x := 0; x < dstSize; x++ {
			x0 := int(float64(x) * sx)
			x1 := max(int(float64(x+1)*sx), x0+1)
			var pr, pg, pb, pa, count float64
			for yy := y0; yy < y1 && yy < h; yy++ {
				for xx := x0; xx < x1 && xx < w; xx++ {
					c := img.NRGBAAt(xx, yy)
					a := float64(c.A)
					pr += float64(c.R) * a
					pg += float64(c.G) * a
					pb += float64(c.B) * a
					pa += a
					count++
				}
			}
			if pa <= 0 || count <= 0 {
				continue
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: uint8(math.Min(255, pr/pa+0.5)),
				G: uint8(math.Min(255, pg/pa+0.5)),
				B: uint8(math.Min(255, pb/pa+0.5)),
				A: uint8(math.Min(255, pa/count+0.5)),
			})
		}
	}
	return dst
}

func encodeMultiPNGs(master *image.NRGBA) ([][]byte, error) {
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	frames := make([][]byte, len(winIconSizes))
	for i, s := range winIconSizes {
		var buf bytes.Buffer
		if err := enc.Encode(&buf, resizePremul(master, s)); err != nil {
			return nil, err
		}
		frames[i] = buf.Bytes()
	}
	return frames, nil
}

func buildICO(frames [][]byte) []byte {
	var out bytes.Buffer
	_ = binary.Write(&out, binary.LittleEndian, [3]uint16{0, 1, uint16(len(winIconSizes))})
	offset := 6 + 16*len(winIconSizes)
	for i, s := range winIconSizes {
		dim := byte(s)
		if s >= 256 {
			dim = 0
		}
		out.Write([]byte{dim, dim, 0, 0})
		_ = binary.Write(&out, binary.LittleEndian, [2]uint16{1, 32})
		_ = binary.Write(&out, binary.LittleEndian, [2]uint32{uint32(len(frames[i])), uint32(offset)})
		offset += len(frames[i])
	}
	for _, p := range frames {
		out.Write(p)
	}
	return out.Bytes()
}

type verNode struct {
	key      string
	text     bool
	value    []byte
	valueLen int
	children []verNode
}

func (n verNode) encode() []byte {
	b := make([]byte, 6)
	for _, u := range utf16.Encode([]rune(n.key + "\x00")) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	pad := func() {
		for len(b)%4 != 0 {
			b = append(b, 0)
		}
	}
	pad()
	b = append(b, n.value...)
	for _, child := range n.children {
		pad()
		b = append(b, child.encode()...)
	}
	binary.LittleEndian.PutUint16(b[0:], uint16(len(b)))
	binary.LittleEndian.PutUint16(b[2:], uint16(n.valueLen))
	if n.text {
		binary.LittleEndian.PutUint16(b[4:], 1)
	}
	return b
}

func buildVersionInfo() []byte {
	verStr, v := readAppVersion()
	ver4 := fmt.Sprintf("%d.%d.%d.%d", v[0], v[1], v[2], v[3])
	fixed := make([]byte, 52)
	le := binary.LittleEndian
	le.PutUint32(fixed[0:], 0xFEEF04BD)
	le.PutUint32(fixed[4:], 0x00010000)
	le.PutUint32(fixed[8:], uint32(v[0])<<16|uint32(v[1]))
	le.PutUint32(fixed[12:], uint32(v[2])<<16|uint32(v[3]))
	copy(fixed[16:24], fixed[8:16])
	le.PutUint32(fixed[24:], 0x3F)
	le.PutUint32(fixed[32:], 0x00040004) // VOS_NT_WINDOWS32
	le.PutUint32(fixed[36:], 1)          // VFT_APP

	type langEntry struct {
		id   uint16
		desc string
	}
	langs := []langEntry{
		{0x0804, "aicsiy — 纯 Go 原生 GPU 暗房看图与快编工作台"},
		{0x0409, "aicsiy — All I Can See Is You"},
	}

	var tables []verNode
	var translation []byte
	for _, l := range langs {
		var table []verNode
		for _, kv := range [][2]string{
			{"CompanyName", "aicsiy"},
			{"FileDescription", l.desc},
			{"FileVersion", ver4},
			{"InternalName", "aicsiy.exe"},
			{"LegalCopyright", "Copyright (c) 2026 KHWLGH and aicsiy contributors"},
			{"OriginalFilename", "aicsiy.exe"},
			{"ProductName", "aicsiy"},
			{"ProductVersion", verStr},
			{"MyGoIdentifier", "dev.aicsiy.app"},
		} {
			text := utf16.Encode([]rune(kv[1] + "\x00"))
			val := make([]byte, 2*len(text))
			for i, u := range text {
				le.PutUint16(val[2*i:], u)
			}
			table = append(table, verNode{key: kv[0], text: true, value: val, valueLen: len(text)})
		}
		tables = append(tables, verNode{key: fmt.Sprintf("%04x04b0", l.id), text: true, children: table})
		translation = append(translation, byte(l.id), byte(l.id>>8), 0xB0, 0x04)
	}

	root := verNode{
		key:      "VS_VERSION_INFO",
		value:    fixed,
		valueLen: len(fixed),
		children: []verNode{
			{key: "StringFileInfo", text: true, children: tables},
			{key: "VarFileInfo", text: true, children: []verNode{{key: "Translation", value: translation, valueLen: len(translation)}}},
		},
	}
	return root.encode()
}

func buildManifestXML() []byte {
	_, v := readAppVersion()
	ver4 := fmt.Sprintf("%d.%d.%d.%d", v[0], v[1], v[2], v[3])
	return []byte(fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="dev.aicsiy.app" version="%s" processorArchitecture="*"/>
  <dependency>
    <dependentAssembly>
      <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
    </dependentAssembly>
  </dependency>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
    </application>
  </compatibility>
  <application xmlns="urn:schemas-microsoft-com:asm.v3">
    <windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2</dpiAwareness>
      <longPathAware xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">true</longPathAware>
      <activeCodePage xmlns="http://schemas.microsoft.com/SMI/2019/WindowsSettings">UTF-8</activeCodePage>
    </windowsSettings>
  </application>
</assembly>
`, ver4))
}

// buildWinResSyso builds a PE/COFF .syso object containing RT_ICON, RT_GROUP_ICON, RT_VERSION, and RT_MANIFEST.
func buildWinResSyso(frames [][]byte, goarch string) ([]byte, error) {
	arch, ok := map[string]struct{ machine, relocation uint16 }{
		"amd64": {0x8664, 0x0003}, // IMAGE_REL_AMD64_ADDR32NB
		"arm64": {0xAA64, 0x0002}, // IMAGE_REL_ARM64_ADDR32NB
	}[goarch]
	if !ok {
		return nil, fmt.Errorf("unsupported arch: %s", goarch)
	}

	const (
		rtIcon      = 3
		rtGroupIcon = 14
		rtVersion   = 16
		rtManifest  = 24
	)

	res := map[uint16]map[uint16][]byte{
		rtIcon:     {},
		rtVersion:  {1: buildVersionInfo()},
		rtManifest: {1: buildManifestXML()},
	}

	var group bytes.Buffer
	_ = binary.Write(&group, binary.LittleEndian, [3]uint16{0, 1, uint16(len(frames))})
	for i, img := range frames {
		id := uint16(i + 1)
		res[rtIcon][id] = img
		dim := byte(winIconSizes[i])
		if winIconSizes[i] >= 256 {
			dim = 0
		}
		group.Write([]byte{dim, dim, 0, 0})
		_ = binary.Write(&group, binary.LittleEndian, [2]uint16{1, 32})
		_ = binary.Write(&group, binary.LittleEndian, uint32(len(img)))
		_ = binary.Write(&group, binary.LittleEndian, id)
	}
	res[rtGroupIcon] = map[uint16][]byte{1: group.Bytes()}

	sortedKeys := func(m map[uint16][]byte) []uint16 {
		ks := make([]uint16, 0, len(m))
		for k := range m {
			ks = append(ks, k)
		}
		slices.Sort(ks)
		return ks
	}
	types := make([]uint16, 0, len(res))
	for t := range res {
		types = append(types, t)
	}
	slices.Sort(types)

	dirSize := func(n int) int { return 16 + 8*n }
	secSize := dirSize(len(types))
	count := 0
	for _, t := range types {
		secSize += dirSize(len(res[t])) + len(res[t])*dirSize(1)
		count += len(res[t])
	}
	entriesAt := secSize
	dataAt := entriesAt + 16*count

	raw := make([]byte, dataAt)
	le := binary.LittleEndian
	setDirCount := func(at, n int) {
		le.PutUint16(raw[at+14:], uint16(n))
	}
	var relocs []uint32
	var data bytes.Buffer
	setDirCount(0, len(types))
	next := dirSize(len(types))
	entry := entriesAt

	for i, t := range types {
		le.PutUint32(raw[16+8*i:], uint32(t))
		le.PutUint32(raw[16+8*i+4:], uint32(next)|0x80000000)
		ids := sortedKeys(res[t])
		idDir := next
		setDirCount(idDir, len(ids))
		next += dirSize(len(ids))
		for j, id := range ids {
			le.PutUint32(raw[idDir+16+8*j:], uint32(id))
			le.PutUint32(raw[idDir+16+8*j+4:], uint32(next)|0x80000000)
			setDirCount(next, 1)
			le.PutUint32(raw[next+16:], 0x0409)
			le.PutUint32(raw[next+20:], uint32(entry))
			next += dirSize(1)

			for data.Len()%8 != 0 {
				data.WriteByte(0)
			}
			le.PutUint32(raw[entry:], uint32(dataAt+data.Len()))
			le.PutUint32(raw[entry+4:], uint32(len(res[t][id])))
			relocs = append(relocs, uint32(entry))
			entry += 16
			data.Write(res[t][id])
		}
	}

	raw = append(raw, data.Bytes()...)
	for len(raw)%4 != 0 {
		raw = append(raw, 0)
	}

	var out bytes.Buffer
	const headerSize, sectionHeaderSize = 20, 40
	rawAt := headerSize + sectionHeaderSize
	relocAt := rawAt + len(raw)
	symbolsAt := relocAt + 10*len(relocs)
	_ = binary.Write(&out, le, struct {
		Machine, Sections                   uint16
		Time, Symbols, SymbolCount          uint32
		OptionalHeaderSize, Characteristics uint16
	}{arch.machine, 1, 0, uint32(symbolsAt), 1, 0, 0})
	_ = binary.Write(&out, le, struct {
		Name                                        [8]byte
		VirtualSize, VirtualAddress, RawSize, RawAt uint32
		RelocAt, LineNumbersAt                      uint32
		Relocs, LineNumbers                         uint16
		Characteristics                             uint32
	}{[8]byte{'.', 'r', 's', 'r', 'c'}, 0, 0, uint32(len(raw)), uint32(rawAt), uint32(relocAt), 0, uint16(len(relocs)), 0, 0x40000040})
	out.Write(raw)
	for _, r := range relocs {
		_ = binary.Write(&out, le, r)
		_ = binary.Write(&out, le, uint32(0))
		_ = binary.Write(&out, le, arch.relocation)
	}
	out.Write([]byte{'.', 'r', 's', 'r', 'c', 0, 0, 0})
	_ = binary.Write(&out, le, uint32(0))
	_ = binary.Write(&out, le, uint16(1))
	_ = binary.Write(&out, le, uint16(0))
	out.Write([]byte{3, 0})
	_ = binary.Write(&out, le, uint32(4))
	return out.Bytes(), nil
}

func main() {
	srcFlag := flag.String("src", "", "Optional high-resolution PNG source icon; when provided, updates resources/icon.png as well")
	flag.Parse()

	pngPath := filepath.Join("resources", "icon.png")
	srcPath := pngPath
	if *srcFlag != "" {
		srcPath = *srcFlag
	}

	master, err := loadNRGBA(srcPath)
	if err != nil {
		log.Fatalf("load source icon %s: %v", srcPath, err)
	}

	if *srcFlag != "" {
		if err := os.MkdirAll(filepath.Dir(pngPath), 0o755); err != nil {
			log.Fatal(err)
		}
		var pngBuf bytes.Buffer
		enc := png.Encoder{CompressionLevel: png.BestCompression}
		if err := enc.Encode(&pngBuf, resizePremul(master, embedIconSize)); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(pngPath, pngBuf.Bytes(), 0o644); err != nil {
			log.Fatal(err)
		}
		log.Printf("Updated %s (%dx%d, %d bytes)", pngPath, embedIconSize, embedIconSize, pngBuf.Len())
	}

	frames, err := encodeMultiPNGs(master)
	if err != nil {
		log.Fatal(err)
	}

	icoPath := filepath.Join("resources", "icon.ico")
	icoBytes := buildICO(frames)
	if err := os.WriteFile(icoPath, icoBytes, 0o644); err != nil {
		log.Fatal(err)
	}
	log.Printf("Generated %s (%d sizes, %d bytes)", icoPath, len(frames), len(icoBytes))

	for _, arch := range []string{"amd64", "arm64"} {
		sysoBytes, err := buildWinResSyso(frames, arch)
		if err != nil {
			log.Fatal(err)
		}
		sysoPath := filepath.Join("cmd", "aicsiy", fmt.Sprintf("rsrc_windows_%s.syso", arch))
		if err := os.WriteFile(sysoPath, sysoBytes, 0o644); err != nil {
			log.Fatal(err)
		}
		log.Printf("Generated %s (%d bytes)", sysoPath, len(sysoBytes))
	}
}
