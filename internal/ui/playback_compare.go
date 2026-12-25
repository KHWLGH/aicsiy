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

func stepAnimAsset(asset *decoder.Asset, delta int) bool {
	if asset == nil || asset.AnimDecoder == nil || delta == 0 {
		return false
	}
	player := asset.EnsurePlayer()
	ins := asset.AnimInfo()
	if player == nil || ins == nil || ins.FrameCount() <= 1 {
		return false
	}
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

// togglePlayPause toggles playback for the active animated image or running slideshow (Space).
func (a *AppUI) togglePlayPause() bool {
	st := a.State
	if st.SlideshowActive {
		st.SlideshowPaused = !st.SlideshowPaused
		a.slideshowLastTick = time.Now()
		return true
	}
	if st.Compare.Active {
		_, primary, _ := st.CompareAsset(st.Compare.Focus)
		otherSlot := app.CompareSlotB
		if st.Compare.Focus == app.CompareSlotB {
			otherSlot = app.CompareSlotA
		}
		_, other, _ := st.CompareAsset(otherSlot)
		if primary == nil || primary.AnimDecoder == nil {
			primary, other = other, primary
		}
		if primary == nil || primary.AnimDecoder == nil {
			return false
		}
		player := primary.EnsurePlayer()
		if player == nil {
			return false
		}
		shouldPlay := !player.Playing()
		if shouldPlay {
			player.Play()
		} else {
			player.Pause()
		}
		if st.Compare.SyncLock && other != nil && other.AnimDecoder != nil {
			if op := other.EnsurePlayer(); op != nil {
				if shouldPlay {
					op.Play()
				} else {
					op.Pause()
				}
			}
		}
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
	if delta == 0 {
		return false
	}
	if st.Compare.Active {
		_, primary, _ := st.CompareAsset(st.Compare.Focus)
		otherSlot := app.CompareSlotB
		if st.Compare.Focus == app.CompareSlotB {
			otherSlot = app.CompareSlotA
		}
		_, other, _ := st.CompareAsset(otherSlot)
		if primary == nil || primary.AnimDecoder == nil {
			primary, other = other, primary
		}
		stepped := stepAnimAsset(primary, delta)
		if stepped && st.Compare.SyncLock && other != nil && other.AnimDecoder != nil {
			stepAnimAsset(other, delta)
		}
		return stepped
	}
	_, asset, _ := st.CurrentAsset()
	if asset == nil {
		return false
	}
	if asset.HasPages() {
		return st.StepPage(delta)
	}
	return stepAnimAsset(asset, delta)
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
		a.renameOpen || a.archivePwdOpen || a.confirmDeleteOpen || a.ctxMenuOpen ||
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
		if !st.NextImage() {
			st.SlideshowPaused = true
			a.slideshowLastTick = now
			c.Toast(a.tr().ToastSlideshowFinished)
			return
		}
		a.slideshowLastTick = now
		c.After(interval)
	} else {
		c.After(interval - elapsed)
	}
}

// buildSlideshowHUD renders a subtle top-center Liquid Glass badge while Slideshow is active.
func (a *AppUI) buildSlideshowHUD(c *myui.Context) bool {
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
		Absolute().Top(topBarHeight+10).Left(0).Right(0).
		Justify(myui.Center).PassThrough()
	wrap.Children(func() {
		pill := myui.Row(c.Key("slideshow-hud-pill")).
			Height(32).Padding(0, 8, 0, 12).Gap(8).AlignItems(myui.Center)
		hovered = pill.Hovered()
		a.styleAcrylicDock(pill, RadiusContainer, false, false)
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
			StyleMattePill(ppBtn, RadiusControl, false, ppBtn.Hovered())
			ppBtn.Children(func() {
				myui.Text(c, playLbl).FontSize(10).TextColor(ColorTextPrimary)
			})
			if ppBtn.Clicked() {
				a.togglePlayPause()
			}

			stopBtn := myui.Box(c.Key("ss-stop")).Size(24, 24).Center().Cursor(myui.CursorPointer).Tooltip("Esc").Label(tr.SlideshowStop)
			StyleMattePill(stopBtn, RadiusControl, false, stopBtn.Hovered())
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

// buildAnimOrPageInlineControls renders compact animation / multi-page controls inside the
// left zone of the 40px Inspect bottom bar (expanding strictly to the right so the centered
// [<][>]|[↺][↻] navigation cluster never shifts horizontally across formats or hover states).
func (a *AppUI) buildAnimOrPageInlineControls(
	c *myui.Context,
	availW float32,
	asset *decoder.Asset,
	iconSize float32,
	showDivider bool,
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

	if showDivider {
		pillDivider(c, 3)
	}

	if isMultiPage {
		row := myui.Row(c.Key("anim-page-hud")).Gap(3).AlignItems(myui.Center).Shrink(0)
		hovered := row.Hovered()
		row.Children(func() {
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

	pill := myui.Row(c.Key("anim-page-hud")).
		Gap(3).AlignItems(myui.Center).Shrink(0)

	now := c.Now()
	hovered := pill.Hovered()
	isHot := hovered || a.scrubberDragging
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

	canExpandSteps := hasMultiFrames && availW >= 145
	canExpandScrubber := hasMultiFrames && availW >= 245
	target := float32(0.0)
	if a.animHUD.expanded && canExpandSteps {
		target = 1.0
	}
	expandT := pill.AnimateTo("anim-expand", target, myui.Animation{
		Duration: 180 * time.Millisecond,
		Ease:     myui.EaseOut,
	})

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
		ppBtn.Radius(bottomDockBtnRadius).Transition(myui.ElementTransition{Duration: 120 * time.Millisecond, Colors: true})
		ppCol := ColorIconPrimary
		if !playing {
			ppBtn.Background(ColorActiveNeutralBg).Border(1, ColorActiveNeutralBorder)
			ppCol = ColorTextPrimary
		} else if ppHov {
			ppBtn.Background(ColorPillHover)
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

		if hasMultiFrames {
			counterText := fmt.Sprintf("%d/%d", curIdx+1, total)
			counterBox := myui.Box(c.Key("anim-frame-counter")).
				MinWidth(counterMinW).Height(iconSize).Margin(0, 0, 0, 4).Center().Shrink(0).
				Tooltip(fmt.Sprintf(tr.AnimFrameFmt, curIdx+1, total))
			counterBox.Children(func() {
				myui.Text(c, counterText).
					FontSize(11.5).Font(FontMono).FontFeatures("tnum").
					TextColor(ColorTextSecondary).NoWrap().Shrink(0)
			})

			if expandT > 0.01 {
				prevSlot := myui.Row(c.Key("anim-prev-slot")).
					Width((iconSize + 2) * expandT).Height(iconSize).
					Padding(0, 0, 0, 2).AlignItems(myui.Center).Clip().Shrink(0)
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

			// Interactive Fluent timeline scrubber (revealed on hover/drag strictly within available left budget).
			if canExpandScrubber && expandT > 0.01 {
				scrubW := float32(108)
				if availW < 280 {
					scrubW = 92
				}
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
						trackX := r.X + 5.5
						trackW := max(r.W-11.0, 1)
						const trackH = float32(3.0)
						ty := midY - trackH*0.5
						p.Fill(myui.Rect{X: trackX, Y: ty, W: trackW, H: trackH}, ColorSliderTrack, trackH*0.5)
						fillW := trackW * frac
						if fillW > 0.5 {
							p.Fill(myui.Rect{X: trackX, Y: ty, W: fillW, H: trackH}, ColorAccentCyan, trackH*0.5)
						}
						kx := trackX + fillW
						drawFluentSliderThumb(p, kx, midY, 5.5, barHot, a.scrubberDragging)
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
	StyleMattePill(btn, bottomDockBtnRadius, false, hov)
	fg := ColorIconPrimary
	if hov {
		fg = ColorTextPrimary
	}
	btn.Children(func() {
		myui.Icon(c, ico).Size(12.5, 12.5).TextColor(fg)
	})
	return btn
}
