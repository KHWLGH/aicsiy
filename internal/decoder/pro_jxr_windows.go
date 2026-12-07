//go:build windows

package decoder

import (
	"context"
	"fmt"
	"image"

	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
)

func decodeJXRAsset(_ context.Context, path string, data []byte) (*Asset, error) {
	res, err := decodeWICJXR(data, false)
	if err != nil {
		return nil, err
	}
	orient, ifdICC := readJXRIFDMetadata(data)
	icc := res.icc
	if len(icc) == 0 {
		icc = ifdICC
	}

	if res.fastRGBA != nil {
		colorProf := radiance.ApplyICCBytes(res.fastRGBA, icc)
		rgba := res.fastRGBA
		origW, origH := res.origW, res.origH
		if orient > 1 {
			rgba = orientToRGBA(rgba, orient)
			if orient >= 5 {
				origW, origH = origH, origW
			}
		}
		overview, fullRaster, w, h, oversized := attachTiledDisplayRGBA(rgba, origW, origH)
		bmp := ui.NewBitmap(overview)
		asset := &Asset{
			Path:         path,
			Format:       FormatJXR,
			FormatLabel:  "JPEG XR",
			FileSize:     int64(len(data)),
			Width:        w,
			Height:       h,
			OrigWidth:    origW,
			OrigHeight:   origH,
			Oversized:    oversized,
			BitDepth:     8,
			HasAlpha:     res.hasAlpha,
			Channels:     res.channels,
			ColorProfile: colorProf,
			Bitmap:       bmp,
			base:         overview,
			fullRaster:   fullRaster,
		}
		if oversized && fullRaster == nil {
			bw, bh := bmp.Size()
			asset.Warnings = append(asset.Warnings, fmt.Sprintf("GPU %dx%d", bw, bh))
		}
		previewSrc := asset.PrepareDisplayLevels()
		asset.Preview = MakePreview(previewSrc, PreviewMaxSide)
		asset.Thumb = MakePreview(asset.Preview, 128)
		return asset, nil
	}

	img := res.fullImg
	if cmyk, ok := img.(*image.CMYK); ok && radiance.ColorManagementEnabled() && len(icc) >= 132 && string(icc[16:20]) == "CMYK" {
		if converted, cp := applyCMYKTIFFICC(cmyk, nil, icc); converted != nil {
			if orient > 1 {
				converted = orientToRGBA(converted, orient)
			}
			asset := AssetFromImage(path, FormatJXR, "JPEG XR", int64(len(data)), converted)
			if cp != "" {
				asset.ColorProfile = cp
			}
			return asset, nil
		}
	}

	if orient > 1 {
		if rad, ok := img.(*radiance.Image); ok {
			img = orientRadianceImage(rad, orient)
		} else {
			img = orientImage(img, orient)
		}
	}
	if res.hdr10 {
		return AssetFromCICP(path, FormatJXR, "JPEG XR", int64(len(data)), img, 9, 16), nil
	}
	return assetFromImageColorManaged(path, FormatJXR, "JPEG XR", int64(len(data)), img, data, icc, 0, 0), nil
}

func decodeJXRSource(_ context.Context, _ string, data []byte) (image.Image, error) {
	res, err := decodeWICJXR(data, true)
	if err != nil {
		return nil, err
	}
	orient, _ := readJXRIFDMetadata(data)
	img := res.fullImg
	if orient > 1 {
		if rad, ok := img.(*radiance.Image); ok {
			img = orientRadianceImage(rad, orient)
		} else {
			img = orientImage(img, orient)
		}
	}
	return img, nil
}

func orientRadianceImage(src *radiance.Image, o int) *radiance.Image {
	if src == nil || o <= 1 || o > 8 {
		return src
	}
	w, h := src.W, src.H
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := radiance.New(dw, dh)
	dst.Depth = src.Depth
	dst.SDRSource = src.SDRSource
	if src.A == nil {
		dst.A = nil
	}
	runRowsRange(dh, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			dstBase := y * dw
			for x := 0; x < dw; x++ {
				sx, sy := mapOrientCoord(x, y, w, h, o)
				si := sy*w + sx
				di := dstBase + x
				dst.R[di] = src.R[si]
				dst.G[di] = src.G[si]
				dst.B[di] = src.B[si]
				if dst.A != nil {
					dst.A[di] = src.A[si]
				}
			}
		}
	})
	return dst
}
