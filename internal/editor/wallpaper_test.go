package editor

import (
	"image"
	"image/color"
	"math"
	"testing"
)

func makeQuadrantTestImage(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var c color.NRGBA
			switch {
			case x < w/2 && y < h/2:
				c = color.NRGBA{R: 220, G: 40, B: 40, A: 255} // Top-Left: Red
			case x >= w/2 && y < h/2:
				c = color.NRGBA{R: 40, G: 210, B: 60, A: 255} // Top-Right: Green
			case x < w/2 && y >= h/2:
				c = color.NRGBA{R: 40, G: 90, B: 230, A: 255} // Bottom-Left: Blue
			default:
				c = color.NRGBA{R: 240, G: 200, B: 40, A: 255} // Bottom-Right: Yellow
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func TestWallpaperGeometryAndClamping(t *testing.T) {
	// Portrait 1000x2000 image on 1920x1080 monitor
	fill := WallpaperBaseScale(1000, 2000, 1920, 1080, WallpaperFill)
	if math.Abs(fill-1.92) > 1e-6 {
		t.Fatalf("Fill scale = %v, want 1.92", fill)
	}
	fit := WallpaperBaseScale(1000, 2000, 1920, 1080, WallpaperFit)
	if math.Abs(fit-0.54) > 1e-6 {
		t.Fatalf("Fit scale = %v, want 0.54", fit)
	}
	center := WallpaperBaseScale(1000, 2000, 1920, 1080, WallpaperCenter)
	if center != 1.0 {
		t.Fatalf("Center scale = %v, want 1.0", center)
	}

	// In Fill mode on portrait photo, width matches screen exactly (maxOffX == 0)
	// while height overflows (3840 vs 1080 -> maxOffY == 1380).
	ox, oy := ClampWallpaperOffset(1000, 2000, 1920, 1080, fill, 500, 9999)
	if math.Abs(ox) > 1e-6 || math.Abs(oy-1380) > 1e-4 {
		t.Fatalf("ClampWallpaperOffset(Fill) = (%v, %v), want (0, 1380)", ox, oy)
	}

	// In Fit mode, width is 540 inside 1920 -> can slide freely in [-690, +690] with zero vertical drift.
	ox, oy = ClampWallpaperOffset(1000, 2000, 1920, 1080, fit, -999, 200)
	if math.Abs(ox-(-690)) > 1e-4 || math.Abs(oy) > 1e-6 {
		t.Fatalf("ClampWallpaperOffset(Fit) = (%v, %v), want (-690, 0)", ox, oy)
	}
}

func TestRenderWallpaperFrameModesAndPanZoom(t *testing.T) {
	src := makeQuadrantTestImage(200, 200)
	bg := color.RGBA{R: 18, G: 24, B: 36, A: 255}

	// 1. Fill mode on 320x160 widescreen -> scale = 1.6 -> img becomes 320x320.
	// Panning OffsetY = +80 shifts image down so the top half (Red / Green) fills the entire frame!
	topCrop := RenderWallpaperFrame(src, WallpaperSpec{
		TargetW:    320,
		TargetH:    160,
		Mode:       WallpaperFill,
		Scale:      1.6,
		OffsetX:    0,
		OffsetY:    80,
		Background: bg,
	})
	if topCrop.Bounds().Dx() != 320 || topCrop.Bounds().Dy() != 160 {
		t.Fatalf("unexpected bounds %v", topCrop.Bounds())
	}
	tl := topCrop.NRGBAAt(40, 80)
	tr := topCrop.NRGBAAt(280, 80)
	if tl.R < 200 || tl.G > 60 || tl.A != 255 {
		t.Fatalf("expected top-left red quadrant after panning to top, got %+v", tl)
	}
	if tr.G < 190 || tr.R > 60 || tr.A != 255 {
		t.Fatalf("expected top-right green quadrant after panning to top, got %+v", tr)
	}

	// Panning OffsetY = -80 shifts image up so the bottom half (Blue / Yellow) fills the frame!
	botCrop := RenderWallpaperFrame(src, WallpaperSpec{
		TargetW:    320,
		TargetH:    160,
		Mode:       WallpaperFill,
		Scale:      1.6,
		OffsetX:    0,
		OffsetY:    -80,
		Background: bg,
	})
	bl := botCrop.NRGBAAt(40, 80)
	br := botCrop.NRGBAAt(280, 80)
	if bl.B < 200 || bl.R > 60 {
		t.Fatalf("expected bottom-left blue quadrant after panning to bottom, got %+v", bl)
	}
	if br.R < 210 || br.G < 180 || br.B > 60 {
		t.Fatalf("expected bottom-right yellow quadrant after panning to bottom, got %+v", br)
	}

	// 2. Fit mode on 320x160 -> square 160x160 centered, left/right 80px bars show background color.
	fitImg := RenderWallpaperFrame(src, WallpaperSpec{
		TargetW:    320,
		TargetH:    160,
		Mode:       WallpaperFit,
		Scale:      0.8,
		Background: bg,
	})
	leftBar := fitImg.NRGBAAt(10, 80)
	if leftBar.R != bg.R || leftBar.G != bg.G || leftBar.B != bg.B || leftBar.A != 255 {
		t.Fatalf("expected background color %+v in Fit pillarbox, got %+v", bg, leftBar)
	}
	centerTL := fitImg.NRGBAAt(120, 40)
	if centerTL.R < 200 || centerTL.G > 60 {
		t.Fatalf("expected red quadrant inside Fit image area, got %+v", centerTL)
	}

	// 3. Stretch mode fills all 4 corners with the 4 quadrants regardless of aspect ratio.
	stretchImg := RenderWallpaperFrame(src, WallpaperSpec{
		TargetW:    320,
		TargetH:    160,
		Mode:       WallpaperStretch,
		Background: bg,
	})
	if c := stretchImg.NRGBAAt(10, 10); c.R < 200 || c.G > 60 {
		t.Fatalf("stretch TL want red, got %+v", c)
	}
	if c := stretchImg.NRGBAAt(310, 150); c.R < 210 || c.G < 180 || c.B > 60 {
		t.Fatalf("stretch BR want yellow, got %+v", c)
	}

	// 4. Exact 1:1 Center mode composites transparent pixels cleanly over bg.
	trans := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 40; x++ {
			trans.SetNRGBA(x, y, color.NRGBA{R: 200, G: 100, B: 50, A: 128})
		}
	}
	centerImg := RenderWallpaperFrame(trans, WallpaperSpec{
		TargetW:    100,
		TargetH:    100,
		Mode:       WallpaperCenter,
		Scale:      1.0,
		Background: color.RGBA{R: 0, G: 0, B: 0, A: 255},
	})
	mid := centerImg.NRGBAAt(50, 50)
	if mid.A != 255 || mid.R < 90 || mid.R > 110 {
		t.Fatalf("expected 50%% blended opaque pixel over black, got %+v", mid)
	}
}

func TestSampleEdgeBackgroundColor(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 30, G: 60, B: 120, A: 255})
		}
	}
	got := SampleEdgeBackgroundColor(img)
	if got.R != 30 || got.G != 60 || got.B != 120 || got.A != 255 {
		t.Fatalf("SampleEdgeBackgroundColor = %+v, want {30 60 120 255}", got)
	}
}
