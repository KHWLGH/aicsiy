package editor

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	"aicsiy/internal/imgmeta"
	"aicsiy/internal/radiance"

	"github.com/egoist/mygo/ui"
)

// PhotoFrameStyle selects an optional minimalist photo border / EXIF darkroom frame on export.
type PhotoFrameStyle uint8

const (
	FrameNone     PhotoFrameStyle = iota // No border (default, zero overhead)
	FrameWhite                           // Minimal gallery white mat + crisp bottom EXIF caption bar
	FrameDarkroom                        // Matte obsidian darkroom frame + subtle silver EXIF caption bar
	FramePolaroid                        // Classic wider-bottom instant-film frame with centered EXIF metadata
)

// FrameOptions configures the minimalist EXIF photo frame rendered around exported photos.
type FrameOptions struct {
	Style       PhotoFrameStyle
	ShowEXIF    bool    // Auto-typeset Camera / Focal / Aperture / Shutter / ISO in the bottom bar
	BorderRatio float64 // Border thickness relative to min(W, H), default 0.045
	Camera      string  // Camera make/model override (auto-populated from EXIF when empty)
	Lens        string  // Lens model override
	FocalLength string  // e.g. "35mm"
	Aperture    string  // e.g. "f/1.8"
	Shutter     string  // e.g. "1/250s"
	ISO         string  // e.g. "ISO 100"
	DateTaken   string  // Optional formatted capture date
	CustomTitle string  // Optional primary caption override (replaces Camera)
	CustomSub   string  // Optional secondary specs override (replaces Focal · Aperture · Shutter · ISO)
}

// WatermarkCorner selects which corner receives the subtle corner text watermark.
type WatermarkCorner uint8

const (
	WatermarkBottomRight WatermarkCorner = iota
	WatermarkBottomLeft
	WatermarkTopRight
	WatermarkTopLeft
	WatermarkBottomCenter
)

// WatermarkOptions configures a crisp plain-text corner watermark composited on export.
type WatermarkOptions struct {
	Enabled bool
	Text    string          // Plain text watermark (e.g. "© Studio Name")
	Corner  WatermarkCorner // Default WatermarkBottomRight
	Opacity float64         // Opacity in [0.05..1.0], default 0.55
	Scale   float64         // Font height relative to min(W, H), default 0.026
	Color   color.NRGBA     // Zero defaults to pure white (255, 255, 255, 255) with subtle drop shadow
	Margin  float64         // Corner margin relative to min(W, H), default 0.032
}

// PopulateFrameEXIF parses raw EXIF (TIFF) bytes and fills any empty camera/exposure fields on opts.
func PopulateFrameEXIF(opts *FrameOptions, exifBytes []byte) {
	if opts == nil || len(exifBytes) < 8 {
		return
	}
	raw := exifBytes
	if bytes.HasPrefix(raw, []byte("Exif\x00\x00")) {
		raw = raw[6:]
	}
	f, ok := imgmeta.ReadBytes(raw)
	if !ok {
		return
	}
	if opts.Camera == "" {
		mk := strings.TrimSpace(f.Make)
		md := strings.TrimSpace(f.Model)
		switch {
		case mk != "" && md != "":
			if strings.HasPrefix(strings.ToLower(md), strings.ToLower(mk)) {
				opts.Camera = md
			} else {
				opts.Camera = mk + " " + md
			}
		case md != "":
			opts.Camera = md
		case mk != "":
			opts.Camera = mk
		}
	}
	if opts.Lens == "" {
		opts.Lens = strings.TrimSpace(f.LensModel)
	}
	if opts.FocalLength == "" && f.FocalLength > 0 {
		if math.Abs(f.FocalLength-math.Round(f.FocalLength)) < 0.05 {
			opts.FocalLength = fmt.Sprintf("%.0fmm", math.Round(f.FocalLength))
		} else {
			opts.FocalLength = fmt.Sprintf("%.1fmm", f.FocalLength)
		}
	}
	if opts.Aperture == "" && f.FNumber > 0 {
		if math.Abs(f.FNumber-math.Round(f.FNumber)) < 0.05 {
			opts.Aperture = fmt.Sprintf("f/%.0f", math.Round(f.FNumber))
		} else {
			opts.Aperture = fmt.Sprintf("f/%.1f", f.FNumber)
		}
	}
	if opts.Shutter == "" && strings.TrimSpace(f.ExposureTime) != "" {
		opts.Shutter = strings.TrimSpace(f.ExposureTime)
	}
	if opts.ISO == "" {
		iso := f.ISOSpeed
		if iso == 0 {
			iso = f.ISO
		}
		if iso == 0 {
			iso = f.REI
		}
		if iso > 0 {
			opts.ISO = fmt.Sprintf("ISO %d", iso)
		}
	}
	if opts.DateTaken == "" && !f.DateTime.IsZero() {
		opts.DateTaken = f.DateTime.Format("2006.01.02")
	}
}

// FormatFrameEXIFLines builds the primary (camera/title) and secondary (exposure specs) lines for a photo frame.
func FormatFrameEXIFLines(opts FrameOptions) (primary, secondary string) {
	primary = strings.TrimSpace(opts.CustomTitle)
	if primary == "" {
		primary = strings.TrimSpace(opts.Camera)
	}
	secondary = strings.TrimSpace(opts.CustomSub)
	if secondary == "" {
		var parts []string
		for _, p := range []string{opts.FocalLength, opts.Aperture, opts.Shutter, opts.ISO} {
			if s := strings.TrimSpace(p); s != "" {
				parts = append(parts, s)
			}
		}
		secondary = strings.Join(parts, "  ·  ")
	}
	return primary, secondary
}

// ApplyTextWatermark composites a crisp corner plain-text watermark onto src, returning a new *image.NRGBA.
func ApplyTextWatermark(src image.Image, opts WatermarkOptions) *image.NRGBA {
	if src == nil {
		return nil
	}
	base := toNRGBA(src)
	text := strings.TrimSpace(opts.Text)
	if !opts.Enabled || text == "" {
		return base
	}
	b := base.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return base
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	copy(out.Pix, base.Pix)

	compositePremulOverNRGBA(out, watermarkOverlay(w, h, opts))
	return out
}

func watermarkOverlay(w, h int, opts WatermarkOptions) *image.RGBA {
	text := strings.TrimSpace(opts.Text)
	minDim := float64(min(w, h))
	scale := opts.Scale
	if scale <= 0 {
		scale = 0.026
	}
	scale = clampF(scale, 0.012, 0.10)
	fontSize := float32(math.Max(minDim*scale, 11.0))

	marginRatio := opts.Margin
	if marginRatio <= 0 {
		marginRatio = 0.032
	}
	margin := float32(math.Max(minDim*clampF(marginRatio, 0.01, 0.12), 10.0))

	opacity := opts.Opacity
	if opacity <= 0 {
		opacity = 0.55
	}
	opacity = clampF(opacity, 0.05, 1.0)

	c := opts.Color
	if c.R == 0 && c.G == 0 && c.B == 0 && c.A == 0 {
		c = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	}
	effA := float32(opacity) * (float32(c.A) / 255.0)
	if c.A == 0 {
		effA = float32(opacity)
	}
	txtCol := ui.RGBA(c.R, c.G, c.B, effA)
	shCol := ui.RGBA(0, 0, 0, 0.45*effA)
	if !IsBrightColor(c) {
		shCol = ui.RGBA(255, 255, 255, 0.40*effA)
	}
	sp := ui.Span{
		Text:   text,
		Font:   "Segoe UI Variable Text, Segoe UI, -apple-system, BlinkMacSystemFont, PingFang SC, Microsoft YaHei UI, Noto Sans CJK SC, sans-serif",
		Size:   fontSize,
		Weight: 600,
		Color:  txtCol,
		Shadow: ui.NewTextShadow(0, max(fontSize*0.05, 1), max(fontSize*0.14, 2), shCol),
	}

	tt := ui.NewTester(func(ctx *ui.Context) {
		ctx.Root().Background(ui.Transparent)
		ui.Box(ctx).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			tw, th := p.MeasureText(0, sp)
			var x, y float32
			switch opts.Corner {
			case WatermarkTopLeft:
				x = margin
				y = margin
			case WatermarkTopRight:
				x = max(r.W-margin-tw, margin)
				y = margin
			case WatermarkBottomLeft:
				x = margin
				y = max(r.H-margin-th, margin)
			case WatermarkBottomCenter:
				x = max((r.W-tw)*0.5, margin)
				y = max(r.H-margin-th, margin)
			default: // WatermarkBottomRight
				x = max(r.W-margin-tw, margin)
				y = max(r.H-margin-th, margin)
			}
			p.RichText(x, y, 0, sp)
		})
	}, w, h)
	return tt.Image()
}

// ApplyPhotoFrame renders a minimalist gallery white, obsidian darkroom, or polaroid EXIF frame around src.
func ApplyPhotoFrame(src image.Image, opts FrameOptions) *image.NRGBA {
	if src == nil {
		return nil
	}
	photo := toNRGBA(src)
	if opts.Style == FrameNone {
		return photo
	}
	pb := photo.Bounds()
	pw, ph := pb.Dx(), pb.Dy()
	if pw <= 0 || ph <= 0 {
		return photo
	}

	out := photoFrameMat(pw, ph, opts)
	draw.Draw(out, photoRect(out, pw, ph), photo, pb.Min, draw.Over)
	return out
}

func photoRect(mat *image.NRGBA, w, h int) image.Rectangle {
	pad := (mat.Rect.Dx() - w) / 2
	return image.Rect(pad, pad, pad+w, pad+h)
}

// Keep the mat and caption separate from the original pixels.
func photoFrameMat(pw, ph int, opts FrameOptions) *image.NRGBA {
	minDim := float64(min(pw, ph))
	borderRatio := opts.BorderRatio
	if borderRatio <= 0 {
		borderRatio = 0.045
	}
	borderRatio = clampF(borderRatio, 0.015, 0.16)
	pad := max(int(math.Round(minDim*borderRatio)), 14)

	primary, secondary := "", ""
	hasManualEXIF := strings.TrimSpace(opts.Camera) != "" ||
		strings.TrimSpace(opts.FocalLength) != "" ||
		strings.TrimSpace(opts.Aperture) != "" ||
		strings.TrimSpace(opts.Shutter) != "" ||
		strings.TrimSpace(opts.ISO) != ""
	if opts.ShowEXIF || hasManualEXIF || strings.TrimSpace(opts.CustomTitle) != "" || strings.TrimSpace(opts.CustomSub) != "" {
		primary, secondary = FormatFrameEXIFLines(opts)
	}
	hasCaption := primary != "" || secondary != ""

	bottomPad := pad
	switch opts.Style {
	case FramePolaroid:
		bottomPad = max(int(math.Round(minDim*0.16)), pad*3)
	default:
		if hasCaption {
			bottomPad = max(int(math.Round(minDim*0.115)), max(pad*2, 42))
		}
	}

	outW := pw + pad*2
	outH := ph + pad + bottomPad
	out := image.NewNRGBA(image.Rect(0, 0, outW, outH))

	bg := color.NRGBA{R: 250, G: 250, B: 249, A: 255}
	rimCol := color.NRGBA{R: 224, G: 226, B: 230, A: 255}
	priCol := ui.RGB(22, 24, 28)
	secCol := ui.RGB(98, 104, 114)
	subCol := ui.RGB(134, 140, 150)
	if opts.Style == FrameDarkroom {
		bg = color.NRGBA{R: 20, G: 21, B: 24, A: 255}
		rimCol = color.NRGBA{R: 46, G: 49, B: 56, A: 255}
		priCol = ui.RGB(238, 240, 244)
		secCol = ui.RGB(168, 174, 184)
		subCol = ui.RGB(118, 124, 134)
	}

	// Fill mat background.
	for y := 0; y < outH; y++ {
		row := out.Pix[y*out.Stride : y*out.Stride+outW*4]
		for x := 0; x < outW; x++ {
			o := x * 4
			row[o+0], row[o+1], row[o+2], row[o+3] = bg.R, bg.G, bg.B, 255
		}
	}

	// Draw subtle 1px hairline border directly outside the photo bounds.
	setPx := func(x, y int, c color.NRGBA) {
		if x >= 0 && x < outW && y >= 0 && y < outH {
			o := y*out.Stride + x*4
			out.Pix[o+0], out.Pix[o+1], out.Pix[o+2], out.Pix[o+3] = c.R, c.G, c.B, c.A
		}
	}
	for x := pad - 1; x <= pad+pw; x++ {
		setPx(x, pad-1, rimCol)
		setPx(x, pad+ph, rimCol)
	}
	for y := pad - 1; y <= pad+ph; y++ {
		setPx(pad-1, y, rimCol)
		setPx(pad+pw, y, rimCol)
	}

	if !hasCaption {
		return out
	}

	// Render crisp bottom EXIF typography band only (height = bottomPad) and composite onto out.
	barH := bottomPad
	titleSize := float32(clampF(float64(barH)*0.27, 11, 56))
	specSize := float32(clampF(float64(barH)*0.22, 9.5, 44))
	subSize := float32(clampF(float64(barH)*0.18, 8.5, 34))
	sansFont := "Segoe UI Variable Text, Segoe UI, -apple-system, BlinkMacSystemFont, PingFang SC, Microsoft YaHei UI, Noto Sans CJK SC, sans-serif"
	monoFont := "Cascadia Mono, SF Mono, Consolas, Menlo, Segoe UI, sans-serif"

	lensSub := strings.TrimSpace(opts.Lens)
	if lensSub != "" && strings.TrimSpace(opts.DateTaken) != "" {
		lensSub = lensSub + "  ·  " + strings.TrimSpace(opts.DateTaken)
	} else if lensSub == "" {
		lensSub = strings.TrimSpace(opts.DateTaken)
	}

	tt := ui.NewTester(func(ctx *ui.Context) {
		ctx.Root().Background(ui.Transparent)
		ui.Box(ctx).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			leftX := float32(pad)
			rightX := float32(outW - pad)
			midY := r.H * 0.5

			priSp := ui.Span{Text: primary, Font: sansFont, Size: titleSize, Weight: 700, Color: priCol}
			secSp := ui.Span{Text: secondary, Font: monoFont, Size: specSize, Weight: 500, Color: secCol}
			subSp := ui.Span{Text: lensSub, Font: sansFont, Size: subSize, Weight: 400, Color: subCol}

			if opts.Style == FramePolaroid {
				// Centered stacked layout for classic Polaroid frame.
				var lines []ui.Span
				if primary != "" {
					lines = append(lines, priSp)
				}
				if secondary != "" {
					lines = append(lines, secSp)
				}
				var totalH float32
				widths := make([]float32, len(lines))
				heights := make([]float32, len(lines))
				for i, sp := range lines {
					widths[i], heights[i] = p.MeasureText(0, sp)
					totalH += heights[i]
				}
				gap := titleSize * 0.25
				if len(lines) > 1 {
					totalH += gap * float32(len(lines)-1)
				}
				cy := midY - totalH*0.5
				for i, sp := range lines {
					p.RichText((r.W-widths[i])*0.5, cy, 0, sp)
					cy += heights[i] + gap
				}
				return
			}

			// Classic gallery / darkroom split footer: Camera (+ Lens) on left, Exposure specs on right.
			if primary != "" {
				_, ph1 := p.MeasureText(0, priSp)
				if lensSub != "" {
					_, ph2 := p.MeasureText(0, subSp)
					gap := titleSize * 0.16
					topY := midY - (ph1+gap+ph2)*0.5
					p.RichText(leftX, topY, 0, priSp)
					p.RichText(leftX, topY+ph1+gap, 0, subSp)
				} else {
					p.RichText(leftX, midY-ph1*0.5, 0, priSp)
				}
			}
			if secondary != "" {
				sw, sh := p.MeasureText(0, secSp)
				sx := max(rightX-sw, leftX)
				if primary == "" {
					sx = (r.W - sw) * 0.5
				}
				p.RichText(sx, midY-sh*0.5, 0, secSp)
			}
		})
	}, outW, barH)

	barOverlay := tt.Image()
	barView := &image.NRGBA{
		Pix:    out.Pix[(pad+ph)*out.Stride:],
		Stride: out.Stride,
		Rect:   image.Rect(0, 0, outW, barH),
	}
	compositePremulOverNRGBA(barView, barOverlay)
	return out
}

// ApplyFrameAndWatermark applies optional corner watermark (inside the photo) and optional EXIF photo frame.
// Returns src untouched with zero allocation when both features are disabled.
func ApplyFrameAndWatermark(src image.Image, frame FrameOptions, wm WatermarkOptions, exifBytes []byte) image.Image {
	if src == nil {
		return nil
	}
	hasWM := wm.Enabled && strings.TrimSpace(wm.Text) != ""
	hasFrame := frame.Style != FrameNone
	if !hasWM && !hasFrame {
		return src
	}
	if hasFrame && frame.ShowEXIF && len(exifBytes) > 0 {
		PopulateFrameEXIF(&frame, exifBytes)
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if w == 0 || h == 0 {
		return src
	}
	switch photo := src.(type) {
	case *radiance.Image:
		if hasWM {
			// Only the glyphs are rasterized to 8-bit. Blend in scene-linear light.
			copyPhoto := radiance.New(w, h)
			copyPhoto.Depth, copyPhoto.SDRSource = photo.Depth, photo.SDRSource
			copy(copyPhoto.R, photo.R)
			copy(copyPhoto.G, photo.G)
			copy(copyPhoto.B, photo.B)
			if photo.A == nil {
				copyPhoto.A = nil
			} else {
				copy(copyPhoto.A, photo.A)
			}
			compositePremulOverRadiance(copyPhoto, watermarkOverlay(w, h, wm))
			photo = copyPhoto
		}
		if !hasFrame {
			return photo
		}
		return frameRadiance(photo, photoFrameMat(w, h, frame))
	case *image.NRGBA64:
		if hasWM {
			dst := image.NewNRGBA64(image.Rect(0, 0, w, h))
			draw.Draw(dst, dst.Rect, photo, photo.Rect.Min, draw.Src)
			compositePremulOverNRGBA64(dst, watermarkOverlay(w, h, wm))
			photo = dst
		}
		if !hasFrame {
			return photo
		}
		mat := photoFrameMat(w, h, frame)
		out := image.NewNRGBA64(mat.Rect)
		draw.Draw(out, out.Rect, mat, mat.Rect.Min, draw.Src)
		draw.Draw(out, photoRect(mat, w, h), photo, photo.Rect.Min, draw.Over)
		return out
	}
	cur := src
	if hasWM {
		cur = ApplyTextWatermark(cur, wm)
	}
	if hasFrame {
		cur = ApplyPhotoFrame(cur, frame)
	}
	return cur
}

// Both layers are premultiplied. The opaque mat contributes only through transparent pixels.
func frameRadiance(photo *radiance.Image, mat *image.NRGBA) *radiance.Image {
	rect := photoRect(mat, photo.W, photo.H)
	out := radiance.New(mat.Rect.Dx(), mat.Rect.Dy())
	out.Depth, out.SDRSource = photo.Depth, photo.SDRSource
	out.A = nil
	var linear [256]float32
	for i := range linear {
		linear[i] = float32(radiance.Linear(float64(i) / 255))
	}
	parallelExportRows(out.W, out.H, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			for x := 0; x < out.W; x++ {
				dst := y*out.W + x
				matte := float32(1)
				if image.Pt(x, y).In(rect) {
					src := (y-rect.Min.Y)*photo.W + x - rect.Min.X
					out.R[dst], out.G[dst], out.B[dst] = photo.R[src], photo.G[src], photo.B[src]
					matte -= float32(photo.Alpha(src))
					if matte == 0 {
						continue
					}
				}
				c := mat.NRGBAAt(x, y)
				out.R[dst] += linear[c.R] * matte
				out.G[dst] += linear[c.G] * matte
				out.B[dst] += linear[c.B] * matte
			}
		}
	})
	return out
}
