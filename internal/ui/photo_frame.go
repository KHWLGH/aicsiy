package ui

import (
	"sync"
	"time"

	"aicsiy/internal/app"
	"aicsiy/resources"

	myui "github.com/egoist/mygo/ui"
)

// photoFrame is applied to the displayed image, after scaling and orientation.
// All dimensions are in screen DIPs, independent of the image zoom.
type photoFrame struct {
	radius float32
	shadow app.PhotoShadowLevel
	alpha  float32
	rim    myui.Color
}

func (a *AppUI) photoFrame(dst myui.Rect, radius int, shadow app.PhotoShadowLevel, rim bool, alpha float32) photoFrame {
	if alpha <= 0 || dst.W <= 0 || dst.H <= 0 {
		return photoFrame{}
	}
	frame := photoFrame{
		radius: min(float32(radius), min(dst.W, dst.H)/3) * alpha,
		shadow: shadow,
		alpha:  alpha,
	}
	if rim {
		color := ColorPhotoRim
		if a.effectiveIncreaseContrast() {
			color = ColorHighContrastBorder
		}
		frame.rim = color.Alpha(alpha)
	}
	return frame
}

func (a *AppUI) stagePhotoFrame(canvas myui.Element, dst myui.Rect, roaming bool) photoFrame {
	st := a.State
	// Pixelated controls sampling independently of the frame. The inspector needs the full corners.
	if st.Mode != app.ModeInspect || st.PureCanvas || st.Compare.Active || st.ReadingLayout != app.ReadingSingle ||
		st.Viewport.FitWidthMode || st.Viewport.FitHeightMode || a.pixelInsp.active {
		return photoFrame{}
	}
	target := float32(1)
	if roaming {
		target = 0
	}
	alpha := canvas.Animate("photo-frame", target, 140*time.Millisecond)
	s := &st.Settings
	return a.photoFrame(dst, s.PhotoRadius, s.PhotoShadow, s.PhotoRim, alpha)
}

func (f photoFrame) drawShadow(p *myui.Painter, dst myui.Rect) {
	if f.shadow == app.PhotoShadowOff {
		return
	}
	color := ColorPhotoShadow.Alpha(f.alpha)
	// Keep the shadow inside the margins of small photos and preset previews.
	scale := min(1, min(dst.W, dst.H)/160)
	if f.radius == 0 && f.shadow == app.PhotoShadowStandard {
		// Keep the original square photo's single shadow.
		p.Shadow(dst, 1, 0, 6*scale, 22*scale, 0, color)
		return
	}
	// A narrow contact shadow and a wider ambient shadow share the theme tint.
	switch f.shadow {
	case app.PhotoShadowSoft:
		color = color.Alpha(0.62)
		scale *= 0.75
	case app.PhotoShadowStrong:
		color = color.Alpha(1.45)
		scale *= 1.25
	}
	p.Shadow(dst, f.radius, 0, 8*scale, 24*scale, 0, color.Alpha(0.8))
	p.Shadow(dst, f.radius, 0, 2*scale, 6*scale, 0, color.Alpha(0.55))
}

func (f photoFrame) drawContent(p *myui.Painter, dst myui.Rect, paint func()) {
	if f.radius > 0 {
		p.Clip(dst, f.radius, paint)
	} else {
		paint()
	}
	if f.rim.A > 0 {
		p.Stroke(dst, f.rim, f.radius, 1)
	}
}

var photoPreview = sync.OnceValue(func() *myui.Bitmap {
	bmp, _ := myui.DecodeBitmap(resources.PhotoPreviewJPEG)
	return bmp
})

func (a *AppUI) drawPhotoPreview(p *myui.Painter, dst myui.Rect, radius int, shadow app.PhotoShadowLevel, rim bool) {
	frame := a.photoFrame(dst, radius, shadow, rim, 1)
	frame.drawShadow(p, dst)
	frame.drawContent(p, dst, func() {
		if bmp := photoPreview(); bmp != nil {
			p.Image(bmp, dst, myui.Cover)
		}
	})
}
