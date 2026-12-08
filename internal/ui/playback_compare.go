package ui

import (
	"fmt"
	"math"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/decoder"

	myui "github.com/egoist/mygo/ui"
)

const animCollapseDebounce = 320 * time.Millisecond

// AnimHUDState tracks hover-expansion and collapse debounce for the horizontal animation micro-capsule.
type AnimHUDState struct {
	expanded bool
	lastHot  time.Time
	lastPath string
}

// togglePlayPause toggles playback for the active animated image or running slideshow (Space).
func (a *AppUI) togglePlayPause(c *myui.Context) bool {
	st := a.State
	if st.SlideshowActive {
		st.SlideshowPaused = !st.SlideshowPaused
		a.slideshowLastTick = time.Now()
		return true
	}
	_, asset, _ := st.CurrentAsset()
	if asset != nil && asset.AnimDecoder != nil {
		if player := asset.EnsurePlayer(); player != nil {
			if player.Playing() {
				player.Pause()
			} else {
				player.Play()
			}
			return true
		}
	}
	return false
}

// stepAnimOrPage steps one frame forward/backward on an animated image, or one page on a multi-page TIFF/ICO.
func (a *AppUI) stepAnimOrPage(delta int) bool {
	st := a.State
	_, asset, _ := st.CurrentAsset()
	if asset == nil || delta == 0 {
		return false
	}
	if asset.HasPages() {
		return st.StepPage(delta)
	}
	if asset.AnimDecoder != nil {
		player := asset.EnsurePlayer()
		ins := asset.AnimInfo()
		if player != nil && ins != nil && ins.FrameCount() > 1 {
			player.Pause()
			cur := ins.FrameIndexAt(player.Position())
			n := ins.FrameCount()
			next := (cur + delta) % n
			if next < 0 {
				next += n
			}
			player.Seek(ins.FrameStartTime(next))
			return true
		}
	}
	return false
}

// toggleSlideshow starts or stops auto-advancing Slideshow mode cleanly.
func (a *AppUI) toggleSlideshow(c *myui.Context) {
	st := a.State
	if !st.HasImage() || st.Playlist.Len() <= 1 {
		return
	}
	if st.SlideshowActive {
		st.SlideshowActive = false
		st.SlideshowPaused = false
		return
	}
	if a.isEditingMode() {
		a.requestFinishEditing()
		return
	}
	st.GalleryOpen = false
	st.SlideshowActive = true
	st.SlideshowPaused = false
	a.slideshowLastTick = time.Now()
	if c != nil {
		c.After(time.Duration(st.Settings.SlideshowInterval) * time.Second)
	}
}

func (a *AppUI) tickSlideshow(c *myui.Context) {
	st := a.State
	if !st.SlideshowActive {
		return
	}
	if !st.HasImage() || st.Playlist.Len() <= 1 || st.Mode != app.ModeInspect ||
		st.SettingsOpen || st.PaletteOpen || st.GalleryOpen ||
		a.renameOpen || a.confirmDeleteOpen || a.ctxMenuOpen ||
		a.savePrompt != savePromptNone || len(a.pendingOpenPaths) > 0 {
		// Refresh timer anchor while obscured by a modal/menu so dismissing the overlay
		// never immediately jumps to the next image on the very first frame.
		a.slideshowLastTick = time.Now()
		return
	}
	if st.SlideshowPaused {
		a.slideshowLastTick = time.Now()
		return
	}
	interval := time.Duration(max(st.Settings.SlideshowInterval, 2)) * time.Second
	now := time.Now()
	if a.slideshowLastTick.IsZero() {
		a.slideshowLastTick = now
		c.After(interval)
		return
	}
	elapsed := now.Sub(a.slideshowLastTick)
	if elapsed >= interval {
		st.NextImage()
		a.slideshowLastTick = now
		c.After(interval)
	} else {
		c.After(interval - elapsed)
	}
}

// buildSlideshowHUD renders a subtle top-center Liquid Glass badge while Slideshow is active.
func (a *AppUI) buildSlideshowHUD(c *myui.Context, stageW float32) bool {
	st := a.State
	if !st.SlideshowActive || st.PureCanvas {
		return false
	}
	tr := a.tr()
	lbl := fmt.Sprintf(tr.SlideshowBadgeFmt, st.Settings.SlideshowInterval)
	if st.SlideshowPaused {
		lbl += " · " + tr.SlideshowPaused
	}

	hovered := false
	wrap := myui.Row(c.Key("slideshow-hud-wrap")).
		Absolute().Top(14).Left(0).Right(0).
		Justify(myui.Center).PassThrough()
	wrap.Children(func() {
		pill := myui.Row(c.Key("slideshow-hud-pill")).
			Height(32).Padding(0, 8, 0, 12).Gap(8).AlignItems(myui.Center)
		hovered = pill.Hovered()
		a.styleStagePill(pill, 16, true, false, false)
		pill.Children(func() {
			dotCol := ColorAccentCyan
			if st.SlideshowPaused {
				dotCol = ColorTextMuted
			}
			myui.Box(c).Size(6.5, 6.5).Radius(3.25).Background(dotCol).Shrink(0)
			myui.Text(c, lbl).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)

			playLbl := "⏸"
			if st.SlideshowPaused {
				playLbl = "▶"
			}
			ppBtn := myui.Box(c.Key("ss-play-pause")).Size(24, 24).Center().Cursor(myui.CursorPointer).Label(playLbl)
			StyleMattePill(ppBtn, 12, false, ppBtn.Hovered())
			ppBtn.Children(func() {
				myui.Text(c, playLbl).FontSize(10).TextColor(ColorTextPrimary)
			})
			if ppBtn.Clicked() {
				a.togglePlayPause(c)
			}

			stopBtn := myui.Box(c.Key("ss-stop")).Size(24, 24).Center().Cursor(myui.CursorPointer).Tooltip("Esc").Label(tr.SlideshowStop)
			StyleMattePill(stopBtn, 12, false, stopBtn.Hovered())
			stopBtn.Children(func() {
				myui.Icon(c, IconWinClose).Size(9.5, 9.5).TextColor(ColorTextSecondary)
			})
			if stopBtn.Clicked() {
				st.SlideshowActive = false
				st.SlideshowPaused = false
			}
		})
	})
	return hovered
}

// buildAnimOrPageSiblingPill renders the animation / multi-page Liquid Glass micro-capsule
// horizontally beside bottom-nav-pill inside bottom-dock-wrap at the exact same height and radius
// (eliminating vertical 3-tier chrome stacking).
//
// Animated images start compact ([ ⏸ 8/12 ]) and smoothly expand horizontally on hover or scrub
// (with 320ms collapse debounce) to reveal [ ⇤ ⏸ ⇥  8/12  ━━━━●── ].
func (a *AppUI) buildAnimOrPageSiblingPill(
	c *myui.Context,
	stageW float32,
	asset *decoder.Asset,
	roaming bool,
	pillH, pillR, pad, iconSize, alpha float32,
) bool {
	st := a.State
	if asset == nil || st.PureCanvas || st.Mode != app.ModeInspect {
		return false
	}
	isAnim := asset.AnimDecoder != nil
	isMultiPage := asset.HasPages()
	if !isAnim && !isMultiPage {
		return false
	}
	tr := a.tr()

	if isMultiPage {
		pill := myui.Row(c.Key("anim-page-hud")).
			Height(pillH).Padding(pad).Gap(4).AlignItems(myui.Center).
			Transition(myui.ElementTransition{
				Duration: 140 * time.Millisecond,
				Enter:    &myui.Motion{Y: 10},
			})
		if alpha < 0.05 {
			pill.IgnoreInput(true)
		}
		hovered := pill.Hovered()
		if alpha >= 0.01 {
			a.styleStagePill(pill, pillR, roaming, false, false)
		}
		pill.Children(func() {
			if animStepBtn(c, "page-prev", IconStepBack, iconSize, tr.PagePrevTip).Clicked() {
				a.stepAnimOrPage(-1)
				a.wakeChrome()
			}
			pageTip := fmt.Sprintf(tr.PageLabelFmt, asset.PageIndex+1, asset.PageCount)
			myui.Box(c.Key("page-counter")).Height(iconSize).Padding(0, 4).Center().Shrink(0).Tooltip(pageTip).Children(func() {
				myui.Text(c, fmt.Sprintf("%d/%d", asset.PageIndex+1, asset.PageCount)).
					FontSize(11.5).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextPrimary).NoWrap().Shrink(0)
			})
			if animStepBtn(c, "page-next", IconStepForward, iconSize, tr.PageNextTip).Clicked() {
				a.stepAnimOrPage(+1)
				a.wakeChrome()
			}
		})
		return hovered
	}

	// Animated image horizontal micro-capsule:
	//   - Compact at rest:  [ ⏸ 8/12 ]
	//   - Hover / drag:     [ ⇤ ⏸ ⇥  8/12  ━━━━●── ] (scrubber omitted when stageW < 640)
	player := asset.EnsurePlayer()
	if player == nil {
		return false
	}
	playing := player.Playing()
	ins := asset.AnimInfo()
	hasMultiFrames := ins != nil && ins.FrameCount() > 1

	if asset.Path != a.animHUD.lastPath {
		a.animHUD.lastPath = asset.Path
		a.animHUD.expanded = false
		a.animHUD.lastHot = time.Time{}
	}

	padRight := pad
	if hasMultiFrames {
		padRight = 11
	}

	pill := myui.Row(c.Key("anim-page-hud")).
		Height(pillH).Padding(pad, padRight, pad, pad).AlignItems(myui.Center).
		Transition(myui.ElementTransition{
			Duration: 140 * time.Millisecond,
			Enter:    &myui.Motion{Y: 10},
		})
	if alpha < 0.05 {
		pill.IgnoreInput(true)
	}

	now := c.Now()
	hovered := pill.Hovered()
	isHot := (hovered && alpha >= 0.05) || a.scrubberDragging
	if isHot {
		a.animHUD.expanded = true
		a.animHUD.lastHot = now
	} else if a.animHUD.expanded {
		elapsed := now.Sub(a.animHUD.lastHot)
		if elapsed < animCollapseDebounce {
			c.After(animCollapseDebounce - elapsed)
		} else {
			a.animHUD.expanded = false
		}
	}

	target := float32(0.0)
	if a.animHUD.expanded && hasMultiFrames {
		target = 1.0
	}
	expandT := pill.AnimateTo("anim-expand", target, myui.Animation{
		Duration: 180 * time.Millisecond,
		Ease:     myui.EaseOut,
	})

	if alpha >= 0.01 {
		a.styleStagePill(pill, pillR, roaming, false, false)
	}

	var curIdx, total int
	var counterMinW float32
	if hasMultiFrames {
		curIdx = ins.FrameIndexAt(player.Position())
		total = ins.FrameCount()
		maxFrameStr := fmt.Sprintf("%d/%d", total, total)
		w, _ := c.MeasureText(0, myui.Span{Text: maxFrameStr, Size: 11.5, Font: FontMono, Features: "tnum"})
		counterMinW = float32(math.Ceil(float64(w))) + 2
	}

	pill.Children(func() {
		if hasMultiFrames && expandT > 0.01 {
			prevSlot := myui.Row(c.Key("anim-prev-slot")).
				Width((iconSize + 2) * expandT).Height(iconSize).
				AlignItems(myui.Center).Clip().Shrink(0)
			if expandT < 0.999 {
				prevSlot.Opacity(expandT)
			}
			if expandT < 0.5 {
				prevSlot.IgnoreInput(true)
			}
			prevSlot.Children(func() {
				if animStepBtn(c, "anim-prev", IconStepBack, iconSize, tr.AnimPrevFrameTip).Clicked() {
					a.stepAnimOrPage(-1)
					a.wakeChrome()
				}
			})
		}

		playIcon := IconPlay
		playTip := tr.AnimPlayTip
		if playing {
			playIcon = IconPause
			playTip = tr.AnimPauseTip
		}
		ppBtn := myui.Box(c.Key("anim-play")).
			Size(iconSize, iconSize).Center().Shrink(0).
			Cursor(myui.CursorPointer).
			Tooltip(playTip).Label(playTip)
		ppHov := ppBtn.Hovered()
		StyleMattePill(ppBtn, iconSize/2, !playing, ppHov)
		ppCol := myui.RGBA(245, 245, 247, 0.92)
		if !playing {
			ppBtn.Background(myui.RGBA(255, 255, 255, 0.21)).Border(1, myui.RGBA(255, 255, 255, 0.22))
			ppCol = myui.Hex("#FFFFFF")
		} else if ppHov {
			ppCol = ColorTextPrimary
		}
		ppBtn.Children(func() {
			myui.Icon(c, playIcon).Size(13, 13).TextColor(ppCol)
		})
		if ppBtn.Clicked() {
			if player.Playing() {
				player.Pause()
			} else {
				player.Play()
			}
			a.wakeChrome()
		}

		if hasMultiFrames && expandT > 0.01 {
			nextSlot := myui.Row(c.Key("anim-next-slot")).
				Width((iconSize + 2) * expandT).Height(iconSize).
				Padding(0, 0, 0, 2).AlignItems(myui.Center).Clip().Shrink(0)
			if expandT < 0.999 {
				nextSlot.Opacity(expandT)
			}
			if expandT < 0.5 {
				nextSlot.IgnoreInput(true)
			}
			nextSlot.Children(func() {
				if animStepBtn(c, "anim-next", IconStepForward, iconSize, tr.AnimNextFrameTip).Clicked() {
					a.stepAnimOrPage(+1)
					a.wakeChrome()
				}
			})
		}

		if hasMultiFrames {
			counterText := fmt.Sprintf("%d/%d", curIdx+1, total)
			counterBox := myui.Box(c.Key("anim-frame-counter")).
				MinWidth(counterMinW).Height(iconSize).Margin(0, 0, 0, 6).Center().Shrink(0).
				Tooltip(fmt.Sprintf(tr.AnimFrameFmt, curIdx+1, total))
			counterBox.Children(func() {
				myui.Text(c, counterText).
					FontSize(11.5).Font(FontMono).FontFeatures("tnum").
					TextColor(ColorTextSecondary).NoWrap().Shrink(0)
			})

			// Interactive ceramic-knob timeline scrubber (revealed on hover/drag; omitted on narrow stages < 640px).
			if stageW >= 640 && expandT > 0.01 {
				const scrubW = float32(108)
				const scrubGap = float32(10)
				const knobR = float32(4.5)
				scrubSlot := myui.Row(c.Key("anim-scrubber-slot")).
					Width((scrubGap + scrubW) * expandT).Height(iconSize).
					Padding(0, 0, 0, scrubGap).AlignItems(myui.Center).Clip().Shrink(0)
				if expandT < 0.999 {
					scrubSlot.Opacity(expandT)
				}
				if expandT < 0.5 {
					scrubSlot.IgnoreInput(true)
				}
				scrubSlot.Children(func() {
					frac := float32(curIdx) / float32(max(total-1, 1))
					bar := myui.Box(c.Key("anim-scrubber")).
						Size(scrubW, 20).Shrink(0).
						Cursor(myui.CursorPointer).
						Label("Animation Scrubber")
					seekAt := func(localX float32) {
						t := clamp01F32((localX - knobR) / max(scrubW-2*knobR, 1))
						targetIdx := int(math.Round(float64(t) * float64(total-1)))
						player.Pause()
						player.Seek(ins.FrameStartTime(targetIdx))
					}
					bar.HandleInput(func(ev myui.InputEvent) bool {
						switch ev.Kind {
						case myui.InputPointerDown:
							if ev.Button != 0 {
								return false
							}
							a.scrubberDragging = true
							a.wakeChrome()
							seekAt(ev.X)
							return true
						case myui.InputPointerMove:
							if !a.scrubberDragging {
								return false
							}
							if ev.Button < 0 {
								a.scrubberDragging = false
								return false
							}
							seekAt(ev.X)
							return true
						case myui.InputPointerUp:
							if a.scrubberDragging {
								a.scrubberDragging = false
								return true
							}
						}
						return false
					})
					barHot := bar.Hovered() || a.scrubberDragging
					bar.Draw(func(p *myui.Painter, r myui.Rect) {
						midY := r.Y + r.H*0.5
						trackX := r.X + knobR
						trackW := max(r.W-2*knobR, 1)
						const trackH = float32(3.5)
						ty := midY - trackH*0.5
						p.Fill(myui.Rect{X: trackX, Y: ty, W: trackW, H: trackH}, myui.RGBA(255, 255, 255, 0.16), trackH*0.5)
						fillW := trackW * frac
						if fillW > 0.5 {
							p.Fill(myui.Rect{X: trackX, Y: ty, W: fillW, H: trackH}, myui.RGBA(255, 255, 255, 0.84), trackH*0.5)
						}
						kx := trackX + fillW
						if barHot {
							p.Fill(myui.Rect{X: kx - 6.5, Y: midY - 6.5, W: 13, H: 13}, myui.RGBA(255, 255, 255, 0.18), 6.5)
						}
						knobRect := myui.Rect{X: kx - knobR, Y: midY - knobR, W: knobR * 2, H: knobR * 2}
						p.Fill(knobRect, myui.Hex("#FFFFFF"), knobR)
						p.Stroke(knobRect, myui.RGBA(0, 0, 0, 0.30), knobR, 0.9)
					})
				})
			}
		}
	})

	return hovered || a.scrubberDragging
}

func animStepBtn(c *myui.Context, key string, ico *myui.SVG, size float32, tip string) myui.Element {
	btn := myui.Box(c.Key(key)).
		Size(size, size).Center().Shrink(0).
		Cursor(myui.CursorPointer).
		Tooltip(tip).Label(tip)
	hov := btn.Hovered()
	StyleMattePill(btn, size/2, false, hov)
	fg := myui.RGBA(245, 245, 247, 0.88)
	if hov {
		fg = ColorTextPrimary
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(12.5, 12.5).TextColor(fg)
	})
	return btn
}
