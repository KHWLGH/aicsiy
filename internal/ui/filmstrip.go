package ui

import (
	"path/filepath"
	"strconv"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"

	myui "github.com/egoist/mygo/ui"
)

// MinimapState tracks pointer dragging inside the corner zoom navigator minimap.
type MinimapState struct {
	dragging bool
}

func filmstripVisibleCount(stageW float32, total int) int {
	return min(total, max(int((stageW-48)/54), 1), 9)
}

// canSeedFilmstripThumb allows embedded RAW previews to seed the filmstrip alongside non-RAW assets.
func canSeedFilmstripThumb(asset *decoder.Asset) bool {
	return asset != nil && asset.Thumb != nil && (asset.Format != decoder.FormatRAW || asset.PreviewOnly)
}

// buildFilmstrip renders a sleek centered Liquid Glass thumbnail strip above the bottom dock
// when browsing a multi-image folder in Inspect mode and Settings.ShowFilmstrip is enabled.
func (a *AppUI) buildFilmstrip(c *myui.Context, stageW, imgW, imgH float32, insets app.SafeInsets) {
	st := a.State
	total := st.Playlist.Len()
	if !st.Settings.ShowFilmstrip || total <= 1 || st.PureCanvas || st.Mode != app.ModeInspect {
		return
	}

	curIdx := st.Playlist.Index()
	// Show up to 9 centered neighbor slots (adapts gracefully to narrower windows)
	maxVisible := filmstripVisibleCount(stageW, total)

	startIdx := curIdx - maxVisible/2
	if startIdx < 0 {
		startIdx = 0
	}
	if startIdx+maxVisible > total {
		startIdx = max(total-maxVisible, 0)
	}

	roaming := st.Viewport.IsRoaming(stageW, st.StageH, imgW, imgH, insets)

	wrap := myui.Row(c.Key("filmstrip-wrap")).
		Absolute().Bottom(62).Left(0).Right(0).
		Justify(myui.Center).
		PassThrough()

	wrap.Children(func() {
		strip := myui.Row(c.Key("filmstrip-bar")).
			Height(48).Padding(5, 8).Gap(6).
			AlignItems(myui.Center).
			Transition(myui.ElementTransition{
				Duration: 140 * time.Millisecond,
				Enter:    &myui.Motion{Y: 10},
			})
		a.styleStagePill(strip, 16, roaming, false, false)

		// Mouse wheel over the filmstrip scrubs through the folder: one image per notch, or one per
		// 60 DIPs of touchpad travel (instead of one per tiny touchpad event).
		strip.HandleInput(func(ev myui.InputEvent) bool {
			if ev.Kind == myui.InputScroll {
				ev = a.normalizeScroll(ev)
				steps := a.touchpad.filmstrip.Steps(ev, dominantScroll(ev, 1), 60)
				for ; steps > 0; steps-- {
					st.NextImage()
				}
				for ; steps < 0; steps++ {
					st.PrevImage()
				}
				return true
			}
			return false
		})

		curState, curAsset, _ := st.CurrentAsset()
		primaryLoading := curState == cache.StateLoading && curAsset == nil

		strip.Children(func() {
			for idx := startIdx; idx < startIdx+maxVisible; idx++ {
				idx := idx
				p := st.Playlist.At(idx)
				active := idx == curIdx
				name := filepath.Base(p)

				// Keep showing the cached embedded preview across RAW development and RingCache eviction.
				var bmp *myui.Bitmap
				_, cachedAsset, _ := st.Cache.Get(p)
				if canSeedFilmstripThumb(cachedAsset) {
					if a.thumbStore != nil {
						a.thumbStore.Seed(p, cachedAsset.Thumb)
						bmp = a.thumbStore.PeekBitmap(p)
					} else {
						bmp = cachedAsset.EnsureThumbBitmap()
					}
				} else if a.thumbStore != nil {
					if primaryLoading {
						bmp = a.thumbStore.PeekBitmap(p)
					} else {
						bmp = a.thumbStore.Bitmap(p)
					}
					if bmp == nil && cachedAsset != nil && cachedAsset.Thumb != nil && a.thumbStore.Failed(p) {
						bmp = cachedAsset.EnsureThumbBitmap()
					}
				}

				thumbW := float32(46)
				thumbH := float32(36)
				if active {
					thumbW = 52
					thumbH = 38
				}

				idxStr := strconv.Itoa(idx + 1)
				item := myui.Box(c.Key("fs-item-"+strconv.Itoa(idx))).
					Size(thumbW, thumbH).Radius(8).
					Cursor(myui.CursorPointer).
					Tooltip(idxStr + " / " + strconv.Itoa(total) + " · " + name).
					Label("Thumb " + idxStr)

				hovered := item.Hovered()
				item.Draw(func(painter *myui.Painter, r myui.Rect) {
					if bmp != nil {
						painter.Clip(r, 8, func() {
							painter.Image(bmp, r, myui.Cover)
						})
					} else {
						painter.Fill(r, myui.RGBA(255, 255, 255, 0.055), 8)
					}
					if active {
						in := myui.Rect{X: r.X + 1, Y: r.Y + 1, W: max(r.W-2, 1), H: max(r.H-2, 1)}
						painter.Stroke(in, ColorAccentCyan, 7, 2.0)
					} else if hovered {
						in := myui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: max(r.W-1, 1), H: max(r.H-1, 1)}
						painter.Stroke(in, myui.RGBA(255, 255, 255, 0.52), 7.5, 1.2)
					} else {
						in := myui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: max(r.W-1, 1), H: max(r.H-1, 1)}
						painter.Stroke(in, myui.RGBA(255, 255, 255, 0.10), 7.5, 1)
					}
				})

				if item.Clicked() && idx != curIdx {
					st.JumpTo(idx)
				}
			}
		})
	})
}

// buildZoomMinimap renders an interactive Liquid Glass corner viewport navigator in the
// bottom-right of the stage whenever zoomed beyond Fit (and Settings.ShowMinimap is true).
// Clicking or dragging inside the minimap pans the viewport instantaneously across large images.
func (a *AppUI) buildZoomMinimap(
	c *myui.Context,
	stageW, stageH, dispImgW, dispImgH float32,
	insets app.SafeInsets,
	dispRect myui.Rect,
	asset *decoder.Asset,
) {
	st := a.State
	if !st.Settings.ShowMinimap || st.PureCanvas || (st.Mode != app.ModeInspect && st.Mode != app.ModeAnnotate) || asset == nil {
		return
	}
	if stageW < 380 || stageH < 280 {
		return
	}
	if !st.Viewport.IsRoaming(stageW, stageH, dispImgW, dispImgH, insets) || dispImgW <= 0 || dispImgH <= 0 {
		return
	}

	// Antialiased <=512px overview (falls back to the 128px thumbnail) so the minimap stays crisp on HiDPI
	bmp := asset.EnsurePreviewBitmap()
	if bmp == nil {
		return
	}

	maxW, maxH := float32(132), float32(96)
	if stageW < 560 || stageH < 420 {
		maxW, maxH = 96, 72
	}
	ew, eh := st.Viewport.EffectiveSize(dispImgW, dispImgH)
	aspect := ew / max(eh, 1)
	mapW := maxW
	mapH := mapW / max(aspect, 0.1)
	if mapH > maxH {
		mapH = maxH
		mapW = mapH * aspect
	}
	mapW = max(mapW, 48)
	mapH = max(mapH, 36)

	botOff := float32(16)
	if st.Mode == app.ModeAnnotate {
		botOff = 64
	} else {
		dockW := float32(320)
		if stageW < 420 {
			dockW = 274
		}
		mapLeft := stageW - 16 - (mapW + 10)
		if mapLeft < (stageW+dockW)*0.5+10 {
			botOff = 64
		}
		if total := st.Playlist.Len(); st.Settings.ShowFilmstrip && total > 1 {
			stripW := 16 + 52*float32(filmstripVisibleCount(stageW, total))
			if mapLeft < (stageW+stripW)*0.5+10 {
				botOff = 120
			}
		}
	}
	nav := myui.Box(c.Key("zoom-minimap")).
		Absolute().Right(16).Bottom(botOff).
		Size(mapW+10, mapH+10).Padding(5).
		Radius(11).
		Shadow(0, 10, 24, 0, myui.RGBA(0, 0, 0, 0.30)).
		Cursor(myui.CursorPointer).
		Label(a.tr().SetMinimapTitle)

	panToNorm := func(localX, localY float32) {
		nx := clamp01F32((localX - 5) / mapW)
		ny := clamp01F32((localY - 5) / mapH)
		scale := st.Viewport.EffectiveScale(stageW, stageH, dispImgW, dispImgH, insets)
		fullW := ew * scale
		fullH := eh * scale
		// Center the chosen normalized image point (nx, ny) cleanly at AnchorCenter!
		st.Viewport.OffsetX = (0.5 - nx) * fullW
		st.Viewport.OffsetY = (0.5 - ny) * fullH
		st.Viewport.ClampPan(stageW, stageH, dispImgW, dispImgH, insets)
	}

	nav.HandleInput(func(ev myui.InputEvent) bool {
		switch ev.Kind {
		case myui.InputPointerDown:
			if ev.Button == 0 {
				a.minimap.dragging = true
				panToNorm(ev.X, ev.Y)
				return true
			}
		case myui.InputPointerMove:
			if a.minimap.dragging {
				if ev.Button < 0 {
					a.minimap.dragging = false
					return false
				}
				panToNorm(ev.X, ev.Y)
				return true
			}
		case myui.InputPointerUp:
			if a.minimap.dragging {
				a.minimap.dragging = false
				return true
			}
		}
		return false
	})

	rot90 := ((st.Viewport.Rotation90 % 360) + 360) % 360
	flipH := st.Viewport.FlipH
	flipV := st.Viewport.FlipV
	visCrop := a.Recipe.EffectiveCropBase()
	cropInMinimap := st.Mode == app.ModeAnnotate && !visCrop.IsFull()
	nav.Draw(func(p *myui.Painter, r myui.Rect) {
		a.drawFloatingGlassPanel(p, r, 11)
		inner := myui.Rect{X: r.X + 5, Y: r.Y + 5, W: mapW, H: mapH}
		p.Clip(inner, 6, func() {
			drawRect := inner
			if cropInMinimap {
				cw := float32(max(visCrop.Width(), 1e-4))
				ch := float32(max(visCrop.Height(), 1e-4))
				fullW := inner.W / cw
				fullH := inner.H / ch
				drawRect = myui.Rect{
					X: inner.X - float32(visCrop.Left)*fullW,
					Y: inner.Y - float32(visCrop.Top)*fullH,
					W: fullW,
					H: fullH,
				}
			}
			if rot90 != 0 || flipH || flipV {
				cx := drawRect.X + drawRect.W*0.5
				cy := drawRect.Y + drawRect.H*0.5
				unrotW, unrotH := drawRect.W, drawRect.H
				if rot90 == 90 || rot90 == 270 {
					unrotW, unrotH = drawRect.H, drawRect.W
				}
				unrotRect := myui.Rect{X: cx - unrotW*0.5, Y: cy - unrotH*0.5, W: unrotW, H: unrotH}
				sx, sy := float32(1), float32(1)
				if flipH {
					sx = -1
				}
				if flipV {
					sy = -1
				}
				var tr myui.Transform
				if rot90 != 0 && (flipH || flipV) {
					tr = myui.Rotation(float32(rot90)).Then(myui.Scaling(sx, sy))
				} else if rot90 != 0 {
					tr = myui.Rotation(float32(rot90))
				} else {
					tr = myui.Scaling(sx, sy)
				}
				p.Transform(tr, cx, cy, func() {
					p.Image(bmp, unrotRect, myui.FillBox)
				})
			} else {
				p.Image(bmp, drawRect, myui.FillBox)
			}

			// Compute visible stage viewport rectangle in normalized [0..1] image coords
			vx0 := clamp01F32((0 - dispRect.X) / max(dispRect.W, 1))
			vy0 := clamp01F32((0 - dispRect.Y) / max(dispRect.H, 1))
			vx1 := clamp01F32((stageW - dispRect.X) / max(dispRect.W, 1))
			vy1 := clamp01F32((stageH - dispRect.Y) / max(dispRect.H, 1))

			vr := myui.Rect{
				X: inner.X + vx0*inner.W,
				Y: inner.Y + vy0*inner.H,
				W: max((vx1-vx0)*inner.W, 6),
				H: max((vy1-vy0)*inner.H, 6),
			}
			p.Fill(vr, myui.RGBA(56, 189, 248, 0.18), 3)
			p.Stroke(vr, ColorAccentCyan, 3, 1.6)
		})
		rim := myui.Rect{X: inner.X + 0.5, Y: inner.Y + 0.5, W: max(inner.W-1, 1), H: max(inner.H-1, 1)}
		p.Stroke(rim, myui.RGBA(255, 255, 255, 0.18), 6, 1)
	})
}
