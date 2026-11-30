package decoder

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"

	"github.com/evanoberholster/imagemeta"
)

func readEXIFOrientation(data []byte) int {
	if len(data) < 4 {
		return 0
	}
	if ex, err := imagemeta.Decode(bytes.NewReader(data)); err == nil {
		o := int(ex.IFD0.Orientation)
		if o >= 1 && o <= 8 {
			return o
		}
	}
	if data[0] == 0xFF && data[1] == 0xD8 {
		return parseJPEGEXIFOrientation(data)
	}
	return parseTIFFOrientation(data)
}

func parseJPEGEXIFOrientation(jpg []byte) int {
	for i := 2; i+4 <= len(jpg); {
		if jpg[i] != 0xFF {
			return 0
		}
		for i < len(jpg) && jpg[i] == 0xFF {
			i++
		}
		if i+3 > len(jpg) {
			return 0
		}
		marker := jpg[i]
		i++
		if marker == 0xDA || marker == 0xD9 {
			return 0
		}
		if marker == 0x00 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD8) {
			continue
		}
		size := int(binary.BigEndian.Uint16(jpg[i : i+2]))
		if size < 2 || i+size > len(jpg) {
			return 0
		}
		seg := jpg[i+2 : i+size]
		if marker == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return parseTIFFOrientation(seg[6:])
		}
		i += size
	}
	return 0
}

func parseTIFFOrientation(t []byte) int {
	if len(t) < 8 {
		return 0
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 0
	}
	ifd := int(bo.Uint32(t[4:8]))
	if ifd < 8 || ifd+2 > len(t) {
		return 0
	}
	n := int(bo.Uint16(t[ifd : ifd+2]))
	for e := ifd + 2; e+12 <= len(t) && n > 0; e, n = e+12, n-1 {
		if bo.Uint16(t[e:e+2]) == 0x0112 && bo.Uint16(t[e+2:e+4]) == 3 {
			o := int(bo.Uint16(t[e+8 : e+10]))
			if o >= 1 && o <= 8 {
				return o
			}
			return 0
		}
	}
	return 0
}

func applyEXIFOrientation(img image.Image, data []byte) image.Image {
	if img == nil {
		return nil
	}
	o := readEXIFOrientation(data)
	return orientImage(img, o)
}

func orientImage(img image.Image, o int) image.Image {
	if img == nil || o <= 1 || o > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return img
	}
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			var sx, sy int
			switch o {
			case 2:
				sx, sy = w-1-x, y
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sx, sy = x, h-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			c := color.NRGBAModel.Convert(img.At(b.Min.X+sx, b.Min.Y+sy)).(color.NRGBA)
			dst.SetNRGBA(x, y, c)
		}
	}
	return dst
}
