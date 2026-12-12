package ui

import (
	"strconv"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"

	myui "github.com/egoist/mygo/ui"
)

// MinimapState tracks pointer dragging inside the corner zoom navigator minimap.
type MinimapState struct {
	dragging bool
}

const (
	filmstripBarHeight      = float32(54) // Tactile Fluent 2 Acrylic filmstrip tray with popped hero active frame
	filmstripOuterRadius    = RadiusContainer
	filmstripUniformPadding = float32(6)
	filmstripThumbRadius    = RadiusControl // 6: unified control radius
	filmstripThumbH         = float32(34)
	filmstripActiveThumbH   = float32(42) // Active frame rises cleanly above neighbor thumbnails!
	filmstripThumbW         = float32(46)
	filmstripActiveThumbW   = float32(60)
	filmstripThumbGap       = float32(5)
	filmstripActiveExtraGap = float32(4)

	minimapOuterRadius = RadiusContainer // 8
	minimapPadding     = float32(4)
	minimapInnerRadius = minimapOuterRadius - minimapPadding // 4
)

func filmstripVisibleCount(stageW float32, total int) int {
	return min(total, max(int((stageW-48)/56), 1), 13)
}

// canSeedFilmstripThumb allows embedded RAW previews to seed the filmstrip alongside non-RAW assets.
func canSeedFilmstripThumb(asset *decoder.Asset) bool {
	return asset != nil && asset.Thumb != nil && (asset.Format != decoder.FormatRAW || asset.PreviewOnly)
}

// buildDockedFilmstripBand renders a tactile, centered Fluent 2 Acrylic filmstrip scrubber
// floating 8px above the 36px docked status bar with spring-animated active frame pop & hover lift.
func (a *AppUI) buildDockedFilmstripBand(c *myui.Context, stageW float32) bool {
	st := a.State
	total := st.Playlist.Len()
	if total <= 1 || st.PureCanvas || st.Mode != app.ModeInspect {
		return false
	}

	const slotTotalH = filmstripBarHeight + 10 // 54px tray + 8px bottom breathing + 2px shadow room
	wrap := myui.Row(c.Key("filmstrip-slide-wrap")).
		FillWidth().Justify(myui.Center).AlignItems(myui.End).
		Padding(0, 12, 8, 12).PassThrough()
	targetH := float32(0)
	if st.Settings.ShowFilmstrip {
		targetH = slotTotalH
	}
	animH := wrap.AnimateTo("filmstrip-height", targetH, myui.Animation{
		Duration: 170 * time.Millisecond,
		Ease:     myui.EaseOut,
	})
	if animH < 2 {
		return false
	}
	wrap.Height(animH)
	if animH < slotTotalH-0.5 {
		wrap.Opacity(clamp32F(animH/slotTotalH, 0, 1)).Clip()
	}

	curIdx := st.Playlist.Index()
	maxVisible := filmstripVisibleCount(stageW, total)

	startIdx := curIdx - maxVisible/2
	if startIdx < 0 {
		startIdx = 0
	}
	if startIdx+maxVisible > total {
		startIdx = max(total-maxVisible, 0)
	}

	stripHovered := false
	wrap.Children(func() {
		strip := myui.Row(c.Key("filmstrip-bar")).
			Height(filmstripBarHeight).
			Padding(filmstripUniformPadding, 8).
			Gap(filmstripThumbGap).
			AlignItems(myui.Center)
		a.styleAcrylicDock(strip, filmstripOuterRadius, false, false)
		stripHovered = strip.Hovered()

		strip.HandleInput(func(ev myui.InputEvent) bool {
			if ev.Kind == myui.InputScroll {
				a.wakeChrome()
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
			lastIdx := startIdx + maxVisible - 1
			for idx := startIdx; idx <= lastIdx; idx++ {
				idx := idx
				p := st.Playlist.At(idx)
				active := idx == curIdx
				name := archive.DisplayName(p)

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

				idxStr := strconv.Itoa(idx + 1)
				item := myui.Box(c.Key("fs-item-"+strconv.Itoa(idx))).
					Radius(filmstripThumbRadius).
					Cursor(myui.CursorPointer).
					Tooltip(idxStr + " / " + strconv.Itoa(total) + " · " + name).
					Label("Thumb " + idxStr)

				hovered := item.Hovered()
				targetW := filmstripThumbW
				targetThumbH := filmstripThumbH
				if active {
					targetW = filmstripActiveThumbW
					targetThumbH = filmstripActiveThumbH
				} else if hovered {
					targetW = filmstripThumbW + 4
					targetThumbH = filmstripThumbH + 4
				}
				animW := item.AnimateTo("fs-w", targetW, myui.Animation{Duration: 150 * time.Millisecond, Ease: myui.EaseOut})
				animThumbH := item.AnimateTo("fs-h", targetThumbH, myui.Animation{Duration: 150 * time.Millisecond, Ease: myui.EaseOut})
				item.Size(animW, animThumbH)

				if active {
					var ml, mr float32
					if idx > startIdx {
						ml = filmstripActiveExtraGap
					}
					if idx < lastIdx {
						mr = filmstripActiveExtraGap
					}
					if ml > 0 || mr > 0 {
						item.Margin(0, mr, 0, ml)
					}
					item.Shadow(0, 4, 12, 0, myui.RGBA(0, 0, 0, 0.50))
				} else if !hovered && !a.effectiveReduceTransparency() {
					item.Opacity(0.84)
				}

				item.Draw(func(painter *myui.Painter, r myui.Rect) {
					if bmp != nil {
						painter.Clip(r, filmstripThumbRadius, func() {
							painter.Image(bmp, r, myui.Cover)
						})
					} else {
						painter.Fill(r, myui.RGBA(255, 255, 255, 0.06), filmstripThumbRadius)
					}
					if active {
						// Crisp neutral white keyline + subtle dark inner contrast stroke
						keyline := myui.Rect{X: r.X + 2.25, Y: r.Y + 2.25, W: max(r.W-4.5, 1), H: max(r.H-4.5, 1)}
						painter.Stroke(keyline, myui.RGBA(0, 0, 0, 0.45), max(filmstripThumbRadius-2.25, 1), 1.0)
						frame := myui.Rect{X: r.X + 0.9, Y: r.Y + 0.9, W: max(r.W-1.8, 1), H: max(r.H-1.8, 1)}
						painter.Stroke(frame, myui.RGBA(255, 255, 255, 0.96), max(filmstripThumbRadius-0.9, 1), 1.8)
					} else if hovered {
						in := myui.Rect{X: r.X + 0.6, Y: r.Y + 0.6, W: max(r.W-1.2, 1), H: max(r.H-1.2, 1)}
						painter.Stroke(in, myui.RGBA(255, 255, 255, 0.65), max(filmstripThumbRadius-0.6, 1), 1.2)
					} else {
						in := myui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: max(r.W-1, 1), H: max(r.H-1, 1)}
						painter.Stroke(in, myui.RGBA(255, 255, 255, 0.10), max(filmstripThumbRadius-0.5, 1), 1.0)
					}
				})

				if item.Clicked() && idx != curIdx {
					st.JumpTo(idx)
				}
			}
		})
	})
	return stripHovered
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
) bool {
	st := a.State
	if !st.Settings.ShowMinimap || st.PureCanvas || (st.Mode != app.ModeInspect && st.Mode != app.ModeAnnotate) || asset == nil {
		return false
	}
	if stageW < 380 || stageH < 280 {
		return false
	}
	if !st.Viewport.IsRoaming(stageW, stageH, dispImgW, dispImgH, insets) || dispImgW <= 0 || dispImgH <= 0 {
		return false
	}

	// Antialiased <=512px overview (falls back to the 128px thumbnail) so the minimap stays crisp on HiDPI
	bmp := asset.EnsurePreviewBitmap()
	if bmp == nil {
		return false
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

	botOff := bottomBarHeight + 12
	if st.Mode == app.ModeAnnotate {
		botOff = editBottomBarHeight + 12
	} else if st.Settings.ShowFilmstrip && st.Playlist.Len() > 1 {
		botOff = bottomBarHeight + filmstripBarHeight + 12
	}
	nav := myui.Box(c.Key("zoom-minimap")).
		Absolute().Right(16).Bottom(botOff).
		Size(mapW+2*minimapPadding, mapH+2*minimapPadding).Padding(minimapPadding).
		Radius(minimapOuterRadius).
		Shadow(0, 10, 24, 0, myui.RGBA(0, 0, 0, 0.30)).
		Cursor(myui.CursorPointer).
		Label(a.tr().SetMinimapTitle)

	panToNorm := func(localX, localY float32) {
		nx := clamp01F32((localX - minimapPadding) / mapW)
		ny := clamp01F32((localY - minimapPadding) / mapH)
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
				a.wakeChrome()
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
		a.drawAcrylicBackdrop(p, r, minimapOuterRadius)
		inner := myui.Rect{X: r.X + minimapPadding, Y: r.Y + minimapPadding, W: mapW, H: mapH}
		p.Clip(inner, minimapInnerRadius, func() {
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
			p.Fill(vr, myui.RGBA(255, 255, 255, 0.14), 3)
			p.Stroke(vr, myui.RGBA(0, 0, 0, 0.36), 3, 2.4)
			p.Stroke(vr, myui.RGBA(255, 255, 255, 0.94), 3, 1.4)
		})
		rim := myui.Rect{X: inner.X + 0.5, Y: inner.Y + 0.5, W: max(inner.W-1, 1), H: max(inner.H-1, 1)}
		p.Stroke(rim, myui.RGBA(255, 255, 255, 0.16), minimapInnerRadius, 1)
	})
	return nav.Hovered()
}
