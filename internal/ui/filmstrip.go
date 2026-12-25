package ui

import (
	"math"
	"strconv"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/platform"

	myui "github.com/egoist/mygo/ui"
)

// MinimapState tracks pointer dragging and quiet idle auto-fade on the corner zoom navigator.
type MinimapState struct {
	dragging     bool
	wasRoaming   bool
	lastScale    float32
	lastOffX     float32
	lastOffY     float32
	lastActiveAt time.Time
}

const (
	filmstripBarHeight      = float32(48) // Compact centered floating rounded tray hovering lightly above the seamless bottom strip
	filmstripOuterRadius    = RadiusContainer
	filmstripUniformPadding = float32(6)
	filmstripThumbRadius    = RadiusControl // 6: unified control radius
	filmstripThumbH         = float32(32)
	filmstripActiveThumbH   = float32(36) // Clean subtle optical pop inside 48px tray (exact 6px top/bottom margin)
	filmstripThumbW         = float32(44)
	filmstripActiveThumbW   = float32(52)
	filmstripThumbGap       = float32(5)
	filmstripActiveExtraGap = float32(5)

	minimapOuterRadius  = RadiusControl // 6: sleek thin-bezel Lightroom navigator
	minimapPadding      = float32(2)
	minimapInnerRadius  = minimapOuterRadius - minimapPadding // 4: strict concentricity
	minimapIdleFadeTime = 1800 * time.Millisecond
)

func filmstripVisibleCount(stageW float32, total int) int {
	return min(total, max(int((stageW-48)/56), 1), 13)
}

// canSeedFilmstripThumb allows embedded RAW previews to seed the filmstrip alongside non-RAW assets.
func canSeedFilmstripThumb(asset *decoder.Asset) bool {
	return asset != nil && asset.Thumb != nil && (asset.Format != decoder.FormatRAW || asset.PreviewOnly)
}

// buildDockedFilmstripBand renders a frameless, centered row of thumbnails directly on the
// continuous window floor above the bottom strip (zero outer box/border), and smoothly
// auto-collapses whenever the user zooms beyond Fit so the zoomed photo gets the full stage.
func (a *AppUI) buildDockedFilmstripBand(c *myui.Context, stageW float32, roaming bool) bool {
	st := a.State
	total := st.Playlist.Len()
	if total <= 1 || st.PureCanvas || st.Mode != app.ModeInspect {
		return false
	}

	const slotTotalH = filmstripBarHeight + 2 // 48px frameless strip + 2px breathing above bottom controls
	wrap := myui.Row(c.Key("filmstrip-slide-wrap")).
		FillWidth().Justify(myui.Center).AlignItems(myui.End).
		Padding(0, 12, 2, 12).PassThrough()
	targetH := float32(0)
	if st.Settings.ShowFilmstrip && !roaming {
		targetH = slotTotalH
	}
	animH := wrap.AnimateTo("filmstrip-height", targetH, myui.Animation{
		Duration: stageTransitionDuration,
		Ease:     myui.EaseOut,
	})
	if animH < 2 {
		return false
	}
	wrap.Height(float32(math.Round(float64(animH))))
	if animH < slotTotalH-0.5 {
		wrap.Opacity(clamp32F(animH/slotTotalH, 0, 1)).Clip()
	}

	curIdx := st.Playlist.Index()
	if st.Compare.Active {
		if fi := st.Playlist.IndexOf(st.CompareFocusedPath()); fi >= 0 {
			curIdx = fi
		}
	}
	maxVisible := filmstripVisibleCount(a.effectiveLayoutStageW(stageW), total)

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
			Padding(filmstripUniformPadding, 4).
			Gap(filmstripThumbGap).
			AlignItems(myui.Center)
		stripHovered = strip.Hovered()

		strip.HandleInput(func(ev myui.InputEvent) bool {
			if ev.Kind == myui.InputScroll {
				a.wakeChrome()
				ev = a.normalizeScroll(ev)
				steps := a.touchpad.filmstrip.Steps(ev, dominantScroll(ev, 1), 60)
				for ; steps > 0; steps-- {
					if st.Compare.Active {
						st.StepCompareFocused(+1)
					} else {
						st.NextImage()
					}
				}
				for ; steps < 0; steps++ {
					if st.Compare.Active {
						st.StepCompareFocused(-1)
					} else {
						st.PrevImage()
					}
				}
				return true
			}
			return false
		})

		var primaryLoading bool
		if st.Compare.Active {
			for _, sl := range st.CompareActiveSlots() {
				sSl, aSl, _ := st.CompareAsset(sl)
				if sSl == cache.StateLoading && aSl == nil {
					primaryLoading = true
					break
				}
			}
		} else {
			curState, curAsset, _ := st.CurrentAsset()
			primaryLoading = curState == cache.StateLoading && curAsset == nil
		}

		strip.Children(func() {
			lastIdx := startIdx + maxVisible - 1
			for idx := startIdx; idx <= lastIdx; idx++ {
				idx := idx
				p := st.Playlist.At(idx)
				var cmpBadges []string
				isCmpFocused := false
				if st.Compare.Active {
					for _, sl := range st.CompareActiveSlots() {
						if sp := st.CompareSlotRef(sl).Path; sp != "" && platform.EqualPath(p, sp) {
							cmpBadges = append(cmpBadges, compareSlotTag(sl))
							if st.Compare.Focus == sl {
								isCmpFocused = true
							}
						}
					}
				}
				isCmpSlot := len(cmpBadges) > 0
				active := idx == curIdx
				if st.Compare.Active {
					active = isCmpFocused
				}
				isCmpPartner := st.Compare.Active && isCmpSlot && !active
				cullMark := st.CullingMark(p)
				name := archive.DisplayName(p)

				var bmp *myui.Bitmap
				_, cachedAsset, _ := st.Cache.Get(p)
				if canSeedFilmstripThumb(cachedAsset) {
					if a.thumbStore != nil {
						bmp = a.thumbStore.PeekBitmap(p)
						// 云端缩略图在本地资源就绪后需要升级为本地高清缩略图；主舞台仍在加载时延后到下一帧升级，
						// 避免同帧释放主舞台 Draw 回调已捕获的旧云端位图。
						if bmp == nil || (a.thumbStore.IsCloudThumb(p) && !primaryLoading) {
							a.thumbStore.Seed(p, cachedAsset.Thumb)
							bmp = a.thumbStore.PeekBitmap(p)
						}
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
				item := myui.Box(c.Key("fs-item-" + strconv.Itoa(idx))).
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
					item.Shadow(0, 1, 4, 0, ColorFilmstripShadow)
				} else if !hovered && !isCmpPartner && !a.effectiveReduceTransparency() {
					item.Opacity(0.72)
				}

				item.Draw(func(painter *myui.Painter, r myui.Rect) {
					if bmp != nil {
						painter.Clip(r, filmstripThumbRadius, func() {
							painter.Image(bmp, r, myui.Cover)
						})
					} else {
						painter.Fill(r, ColorControlFillBg, filmstripThumbRadius)
					}
					if st.Compare.Active && active {
						frame := myui.Rect{X: r.X + 1.0, Y: r.Y + 1.0, W: max(r.W-2.0, 1), H: max(r.H-2.0, 1)}
						painter.Stroke(frame, ColorAccentCyan, max(filmstripThumbRadius-1.0, 1), 2.0)
					} else if st.Compare.Active && isCmpPartner {
						frame := myui.Rect{X: r.X + 0.75, Y: r.Y + 0.75, W: max(r.W-1.5, 1), H: max(r.H-1.5, 1)}
						painter.Stroke(frame, ColorFilmstripActiveBorder, max(filmstripThumbRadius-0.75, 1), 1.5)
					} else if active {
						// Clean flush neutral edge matching active Dark/Light polarity
						frame := myui.Rect{X: r.X + 0.75, Y: r.Y + 0.75, W: max(r.W-1.5, 1), H: max(r.H-1.5, 1)}
						painter.Stroke(frame, ColorFilmstripActiveBorder, max(filmstripThumbRadius-0.75, 1), 1.5)
					} else if hovered {
						in := myui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: max(r.W-1, 1), H: max(r.H-1, 1)}
						painter.Stroke(in, ColorFilmstripHoverBorder, max(filmstripThumbRadius-0.5, 1), 1.0)
					} else {
						in := myui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: max(r.W-1, 1), H: max(r.H-1, 1)}
						painter.Stroke(in, ColorFilmstripBorder, max(filmstripThumbRadius-0.5, 1), 1.0)
					}
				})

				if isCmpSlot || !cullMark.IsZero() {
					item.Children(func() {
						if isCmpSlot {
							badge := cmpBadges[0]
							badgeW := float32(16)
							if len(cmpBadges) >= 2 {
								badge = cmpBadges[0] + "·" + cmpBadges[1]
								badgeW = 26
							}
							var bg, fg, bdr myui.Color
							switch {
							case active:
								bg = ColorAccentCyan
								fg = ColorAccentText
								bdr = myui.RGBA(255, 255, 255, 0.28)
							case !IsDarkTheme:
								bg = myui.RGBA(24, 24, 27, 0.90)
								fg = myui.Hex("#FFFFFF")
								bdr = myui.RGBA(255, 255, 255, 0.22)
							default:
								bg = myui.RGBA(244, 244, 246, 0.92)
								fg = myui.Hex("#18181B")
								bdr = myui.RGBA(0, 0, 0, 0.16)
							}
							myui.Box(c.Key("fs-cmp-badge-"+strconv.Itoa(idx))).
								Absolute().Top(2).Left(2).Size(badgeW, 15).
								Radius(4).Background(bg).Border(1, bdr).
								Center().PassThrough().
								Children(func() {
									myui.Text(c, badge).Font(FontMono).FontSize(9.5).FontWeight(700).TextColor(fg).NoWrap()
								})
						}
						if cullMark.Flag == app.MarkPick {
							myui.Box(c.Key("fs-cull-flag-"+strconv.Itoa(idx))).
								Absolute().Top(2).Right(2).Size(7, 7).Radius(3.5).
								Background(colorCullPickDot).Border(1, myui.RGBA(0, 0, 0, 0.55)).
								PassThrough()
						} else if cullMark.Flag == app.MarkReject {
							myui.Box(c.Key("fs-cull-flag-"+strconv.Itoa(idx))).
								Absolute().Top(2).Right(2).Size(7, 7).Radius(3.5).
								Background(colorCullRejectDot).Border(1, myui.RGBA(0, 0, 0, 0.55)).
								PassThrough()
						}
						if cullMark.Rating > 0 {
							myui.Box(c.Key("fs-cull-star-"+strconv.Itoa(idx))).
								Absolute().Bottom(2).Right(2).Height(12).Padding(0, 3).
								Radius(3).Background(colorCullPillBg).Center().PassThrough().
								Children(func() {
									myui.Text(c, "★"+strconv.Itoa(int(cullMark.Rating))).
										Font(FontMono).FontSize(8).FontWeight(700).TextColor(colorCullStarFg).NoWrap()
								})
						}
					})
				}

				if item.Clicked() {
					if st.Compare.Active {
						st.SetCompareSlotPath(st.Compare.Focus, p)
					} else if idx != curIdx {
						if c.Modifiers()&(myui.Ctrl|myui.Cmd) != 0 {
							if st.EnterCompareWith(p) {
								c.Toast(a.tr().ToastCompareEntered)
							}
						} else {
							st.JumpTo(idx)
						}
					}
				}
				if !st.Compare.Active {
					fMenu := myui.ContextMenuBase(c, item, a.compareUI.itemCtxOpenPtr("fs:"+p))
					fMenu.Popup(func(panel myui.Element) {
						panel.Width(232).Padding(ctxMenuPanelPad).Gap(1)
						a.styleAcrylicPopover(panel, ctxMenuPanelRadius)
						a.buildItemQuickMenu(c, fMenu, p, false)
					})
				}
			}
		})
	})
	return stripHovered
}

// buildZoomMinimap renders a sleek, Lightroom-style corner viewport navigator that appears
// cleanly while zooming or panning beyond Fit and softly fades away once idle so it never
// lingers as an intrusive box over the photograph.
func (a *AppUI) buildZoomMinimap(
	c *myui.Context,
	stageW, stageH, dispImgW, dispImgH float32,
	insets app.SafeInsets,
	dispRect myui.Rect,
	topClip, botClip float32,
	asset *decoder.Asset,
) bool {
	st := a.State
	if !st.Settings.ShowMinimap || st.PureCanvas || (st.Mode != app.ModeInspect && st.Mode != app.ModeAnnotate) || asset == nil {
		a.minimap.wasRoaming = false
		return false
	}
	if stageW < 380 || stageH < 280 {
		a.minimap.wasRoaming = false
		return false
	}
	if !st.Viewport.IsRoaming(stageW, stageH, dispImgW, dispImgH, insets) || dispImgW <= 0 || dispImgH <= 0 {
		a.minimap.wasRoaming = false
		return false
	}

	// Antialiased <=512px overview (falls back to the 128px thumbnail) so the minimap stays crisp on HiDPI
	bmp := asset.EnsurePreviewBitmap()
	if bmp == nil {
		return false
	}

	maxW, maxH := float32(118), float32(84)
	if stageW < 560 || stageH < 420 {
		maxW, maxH = 88, 66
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
	}
	nav := myui.Box(c.Key("zoom-minimap")).
		Absolute().Right(14).Bottom(botOff).
		Size(mapW+2*minimapPadding, mapH+2*minimapPadding).Padding(minimapPadding).
		Radius(minimapOuterRadius).
		Shadow(0, 4, 14, 0, myui.RGBA(0, 0, 0, 0.24)).
		Cursor(myui.CursorPointer).
		Label(a.tr().SetMinimapTitle)

	now := c.Now()
	curScale := st.Viewport.EffectiveScale(stageW, stageH, dispImgW, dispImgH, insets)
	hovered := nav.Hovered()
	viewportMoved := !a.minimap.wasRoaming ||
		math.Abs(float64(curScale-a.minimap.lastScale)) > 1e-4 ||
		math.Abs(float64(st.Viewport.OffsetX-a.minimap.lastOffX)) > 0.5 ||
		math.Abs(float64(st.Viewport.OffsetY-a.minimap.lastOffY)) > 0.5
	a.minimap.wasRoaming = true
	a.minimap.lastScale = curScale
	a.minimap.lastOffX = st.Viewport.OffsetX
	a.minimap.lastOffY = st.Viewport.OffsetY
	if viewportMoved || a.stage.panning || a.zoom.scrubbing || a.zoom.dialDragging || a.minimap.dragging || hovered || a.minimap.lastActiveAt.IsZero() {
		a.minimap.lastActiveAt = now
	}
	elapsed := now.Sub(a.minimap.lastActiveAt)
	targetAlpha := float32(0.0)
	dur := 260 * time.Millisecond
	if elapsed < minimapIdleFadeTime {
		if hovered || a.minimap.dragging {
			targetAlpha = 1.0
		} else {
			targetAlpha = 0.88
		}
		dur = 130 * time.Millisecond
		if !hovered && !a.minimap.dragging && !a.stage.panning && !a.zoom.scrubbing && !a.zoom.dialDragging {
			c.After(minimapIdleFadeTime - elapsed)
		}
	}
	alpha := nav.AnimateTo("minimap-alpha", targetAlpha, myui.Animation{
		Duration:  dur,
		Ease:      myui.EaseOut,
		NonMotion: true,
	})
	if alpha < 0.999 {
		nav.Opacity(alpha)
	}
	if alpha < 0.04 {
		nav.IgnoreInput(true)
	}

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
		if alpha < 0.02 {
			return
		}
		// Sleek Lightroom-style minimal translucent carrier adapting cleanly to Dark / Light theme
		bg := myui.RGBA(18, 18, 20, 0.62)
		if !IsDarkTheme {
			bg = myui.RGBA(255, 255, 255, 0.86)
		}
		if a.effectiveReduceTransparency() {
			bg = ColorPopoverSolidBg
		}
		p.Fill(r, bg, minimapOuterRadius)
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

			// Compute visible clipped stage viewport rectangle in normalized [0..1] image coords
			vx0 := clamp01F32((0 - dispRect.X) / max(dispRect.W, 1))
			vy0 := clamp01F32((topClip - dispRect.Y) / max(dispRect.H, 1))
			vx1 := clamp01F32((stageW - dispRect.X) / max(dispRect.W, 1))
			vy1 := clamp01F32(((stageH - botClip) - dispRect.Y) / max(dispRect.H, 1))

			vr := myui.Rect{
				X: inner.X + vx0*inner.W,
				Y: inner.Y + vy0*inner.H,
				W: max((vx1-vx0)*inner.W, 6),
				H: max((vy1-vy0)*inner.H, 6),
			}
			// Dim regions outside the visible viewport (Photoshop / Lightroom Navigator aesthetic)
			dimCol := myui.RGBA(0, 0, 0, 0.44)
			if vr.Y > inner.Y {
				p.Fill(myui.Rect{X: inner.X, Y: inner.Y, W: inner.W, H: vr.Y - inner.Y}, dimCol, 0)
			}
			vrBot := vr.Y + vr.H
			inBot := inner.Y + inner.H
			if inBot > vrBot {
				p.Fill(myui.Rect{X: inner.X, Y: vrBot, W: inner.W, H: inBot - vrBot}, dimCol, 0)
			}
			if vr.X > inner.X {
				p.Fill(myui.Rect{X: inner.X, Y: vr.Y, W: vr.X - inner.X, H: vr.H}, dimCol, 0)
			}
			vrRight := vr.X + vr.W
			inRight := inner.X + inner.W
			if inRight > vrRight {
				p.Fill(myui.Rect{X: vrRight, Y: vr.Y, W: inRight - vrRight, H: vr.H}, dimCol, 0)
			}
			p.Stroke(vr, myui.RGBA(255, 255, 255, 0.92), 2, 1.25)
		})
		// Single whisper-thin outer hairline (zero double-wall bezel)
		rim := myui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: max(r.W-1, 1), H: max(r.H-1, 1)}
		rimCol := ColorModalBorder
		if a.effectiveIncreaseContrast() {
			rimCol = ColorHighContrastBorder
		}
		p.Stroke(rim, rimCol, max(minimapOuterRadius-0.5, 1), 1.0)
	})
	return hovered && alpha >= 0.04
}
