package decoder

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"

	"aicsiy/internal/radiance"

	"golang.org/x/image/webp"
)

// isAnimatedWebP reports whether a RIFF WEBP buffer declares the VP8X animation flag (bit 1).
func isAnimatedWebP(data []byte) bool {
	if len(data) < 30 || !bytes.Equal(data[:4], []byte("RIFF")) || !bytes.Equal(data[8:12], []byte("WEBP")) {
		return false
	}
	if string(data[12:16]) != "VP8X" {
		return false
	}
	return data[20]&0x02 != 0
}

// decodeAnimatedWebP parses an extended WebP (VP8X + ANIM + ANMF) container in pure Go,
// decoding each frame's VP8/VP8L/ALPH payload via golang.org/x/image/webp and compositing
// onto the full canvas according to the WebP specification.
func decodeAnimatedWebP(ctx context.Context, path string, data []byte, fileSize int64) (*Asset, error) {
	frames, delays, canvasW, canvasH, err := decodeWebPAnimationFrames(ctx, data, 0)
	if err != nil {
		return nil, err
	}
	if len(frames) == 0 {
		return nil, fmt.Errorf("animated WebP has no decodable frames")
	}
	if len(frames) == 1 {
		asset := AssetFromImage(path, FormatWebP, "WebP", fileSize, frames[0])
		if cp := radiance.ApplyImageICC(asset.base, data); cp != "" {
			asset.ColorProfile = cp
		}
		return asset, nil
	}

	iccBytes := radiance.ExtractICC(data)
	var colorProf string
	if len(iccBytes) > 0 {
		if p, ok := radiance.ParseICC(iccBytes); ok {
			colorProf = p.Description
			if radiance.ColorManagementEnabled() {
				xf := radiance.BuildColorTransform(p, radiance.EffectiveDisplayICCProfile())
				if !xf.IsNoop() {
					for _, fr := range frames {
						if rgba, ok := fr.(*image.RGBA); ok {
							xf.TransformRGBA(rgba)
						}
					}
				}
			}
		}
	}

	return &Asset{
		Path:         path,
		Format:       FormatWebPAnimated,
		FormatLabel:  "WebP (Anim)",
		FileSize:     fileSize,
		Width:        canvasW,
		Height:       canvasH,
		BitDepth:     8,
		HasAlpha:     true,
		Channels:     4,
		ColorProfile: colorProf,
		AnimDecoder:  NewFrameSequenceDecoder(frames, delays),
		Thumb:        MakeThumbnail(frames[0], 128),
		Preview:      MakePreview(frames[0], PreviewMaxSide),
	}, nil
}

func decodeWebPAnimationFrames(ctx context.Context, data []byte, limitFrames int) ([]image.Image, []float64, int, int, error) {
	if len(data) < 30 || string(data[12:16]) != "VP8X" {
		return nil, nil, 0, 0, fmt.Errorf("not an extended VP8X WebP")
	}
	canvasW := int(uint32(data[24])|uint32(data[25])<<8|uint32(data[26])<<16) + 1
	canvasH := int(uint32(data[27])|uint32(data[28])<<8|uint32(data[29])<<16) + 1
	if canvasW <= 0 || canvasH <= 0 || canvasW > 16384 || canvasH > 16384 {
		return nil, nil, 0, 0, fmt.Errorf("invalid WebP canvas %dx%d", canvasW, canvasH)
	}

	maxFrames := limitFrames
	if maxFrames <= 0 {
		maxFrames = frameBudget(image.Config{Width: canvasW, Height: canvasH})
		if maxFrames < 2 {
			maxFrames = 2
		}
	}

	canvas := image.NewRGBA(image.Rect(0, 0, canvasW, canvasH))
	var frames []image.Image
	var delays []float64

	pos := 12
	for pos+8 <= len(data) {
		if ctx != nil && ctx.Err() != nil {
			return nil, nil, 0, 0, ctx.Err()
		}
		fourCC := string(data[pos : pos+4])
		chunkSize := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		pos += 8
		if chunkSize < 0 || pos+chunkSize > len(data) {
			break
		}
		payload := data[pos : pos+chunkSize]
		pos += chunkSize
		if chunkSize&1 == 1 && pos < len(data) {
			pos++
		}

		switch fourCC {
		case "ANIM":
			// Per RFC 9649 / libwebp reference decoder, ANIM background color is ignored for frame disposal.
		case "ANMF":
			if len(frames) >= maxFrames {
				return frames, delays, canvasW, canvasH, nil
			}
			if len(payload) < 16 {
				continue
			}
			fx := int(uint32(payload[0])|uint32(payload[1])<<8|uint32(payload[2])<<16) * 2
			fy := int(uint32(payload[3])|uint32(payload[4])<<8|uint32(payload[5])<<16) * 2
			fw := int(uint32(payload[6])|uint32(payload[7])<<8|uint32(payload[8])<<16) + 1
			fh := int(uint32(payload[9])|uint32(payload[10])<<8|uint32(payload[11])<<16) + 1
			durMs := int(uint32(payload[12]) | uint32(payload[13])<<8 | uint32(payload[14])<<16)
			flags := payload[15]
			noBlend := flags&0x02 != 0
			disposeBg := flags&0x01 != 0

			subImg, err := decodeANMFFrame(payload[16:], fw, fh)
			if err != nil || subImg == nil {
				continue
			}
			subRect := image.Rect(fx, fy, fx+fw, fy+fh).Intersect(canvas.Bounds())
			if !subRect.Empty() {
				srcPt := image.Pt(subRect.Min.X-fx+subImg.Bounds().Min.X, subRect.Min.Y-fy+subImg.Bounds().Min.Y)
				op := draw.Over
				if noBlend {
					op = draw.Src
				}
				draw.Draw(canvas, subRect, subImg, srcPt, op)
			}

			snap := image.NewRGBA(canvas.Bounds())
			copy(snap.Pix, canvas.Pix)
			frames = append(frames, snap)
			sec := float64(durMs) / 1000.0
			if sec < 0.01 {
				sec = 0.1
			}
			delays = append(delays, sec)

			if disposeBg && !subRect.Empty() {
				// Dispose to transparent black (RFC 9649 / libwebp standard behavior).
				draw.Draw(canvas, subRect, image.Transparent, image.Point{}, draw.Src)
			}
		}
	}

	return frames, delays, canvasW, canvasH, nil
}

// decodeANMFFrame wraps the ALPH + VP8/VP8L sub-chunks inside an ANMF frame into a valid
// single-frame RIFF WEBP buffer so golang.org/x/image/webp can decode it directly.
func decodeANMFFrame(frameChunks []byte, fw, fh int) (image.Image, error) {
	var alphChunk, bitChunk []byte
	var bitTag string

	pos := 0
	for pos+8 <= len(frameChunks) {
		tag := string(frameChunks[pos : pos+4])
		sz := int(binary.LittleEndian.Uint32(frameChunks[pos+4 : pos+8]))
		pos += 8
		if sz < 0 || pos+sz > len(frameChunks) {
			break
		}
		payload := frameChunks[pos : pos+sz]
		pos += sz
		if sz&1 == 1 && pos < len(frameChunks) {
			pos++
		}
		switch tag {
		case "ALPH":
			alphChunk = payload
		case "VP8 ", "VP8L":
			bitTag = tag
			bitChunk = payload
		}
	}
	if len(bitChunk) == 0 {
		return nil, fmt.Errorf("ANMF missing VP8/VP8L payload")
	}

	var body bytes.Buffer
	writeChunk := func(tag string, p []byte) {
		body.WriteString(tag)
		var u32 [4]byte
		binary.LittleEndian.PutUint32(u32[:], uint32(len(p)))
		body.Write(u32[:])
		body.Write(p)
		if len(p)&1 == 1 {
			body.WriteByte(0)
		}
	}

	if len(alphChunk) > 0 {
		var vp8x [10]byte
		vp8x[0] = 1 << 4 // Alpha flag
		wm1, hm1 := uint32(fw-1), uint32(fh-1)
		vp8x[4], vp8x[5], vp8x[6] = byte(wm1), byte(wm1>>8), byte(wm1>>16)
		vp8x[7], vp8x[8], vp8x[9] = byte(hm1), byte(hm1>>8), byte(hm1>>16)
		writeChunk("VP8X", vp8x[:])
		writeChunk("ALPH", alphChunk)
	}
	writeChunk(bitTag, bitChunk)

	var riff bytes.Buffer
	riff.Grow(12 + body.Len())
	riff.WriteString("RIFF")
	var u32 [4]byte
	binary.LittleEndian.PutUint32(u32[:], uint32(4+body.Len()))
	riff.Write(u32[:])
	riff.WriteString("WEBP")
	riff.Write(body.Bytes())
	return webp.Decode(bytes.NewReader(riff.Bytes()))
}
