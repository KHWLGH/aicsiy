package ui

import (
	"fmt"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/decoder"

	myui "github.com/egoist/mygo/ui"
)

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
func (a *AppUI) buildSlideshowHUD(c *myui.Context, stageW float32) {
	st := a.State
	if !st.SlideshowActive || st.PureCanvas {
		return
	}
	tr := a.tr()
	lbl := fmt.Sprintf(tr.SlideshowBadgeFmt, st.Settings.SlideshowInterval)
	if st.SlideshowPaused {
		lbl += " · " + tr.SlideshowPaused
	}

	wrap := myui.Row(c.Key("slideshow-hud-wrap")).
		Absolute().Top(14).Left(0).Right(0).
		Justify(myui.Center).PassThrough()
	wrap.Children(func() {
		pill := myui.Row(c.Key("slideshow-hud-pill")).
			Height(32).Padding(0, 8, 0, 12).Gap(8).AlignItems(myui.Center)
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
}

// buildAnimOrPageHUD renders a compact floating playback/page-control capsule above the bottom dock
// whenever inspecting an animated image (GIF/APNG/WebP/AVIF/HEIC/JXL) or multi-page container (TIFF/ICO).
func (a *AppUI) buildAnimOrPageHUD(c *myui.Context, stageW float32, asset *decoder.Asset, roaming bool) {
	st := a.State
	if asset == nil || st.PureCanvas || st.Mode != app.ModeInspect {
		return
	}
	isAnim := asset.AnimDecoder != nil
	isMultiPage := asset.HasPages()
	if !isAnim && !isMultiPage {
		return
	}
	tr := a.tr()

	bottomOff := float32(62)
	if st.Settings.ShowFilmstrip && st.Playlist.Len() > 1 {
		bottomOff = 118
	}

	wrap := myui.Row(c.Key("anim-page-hud-wrap")).
		Absolute().Bottom(bottomOff).Left(0).Right(0).
		Justify(myui.Center).PassThrough()

	wrap.Children(func() {
		pill := myui.Row(c.Key("anim-page-hud")).
			Height(34).Padding(3, 8).Gap(5).AlignItems(myui.Center)
		a.styleStagePill(pill, 17, roaming, false, false)

		pill.Children(func() {
			if isMultiPage {
				if pillIconBtn(c, "page-prev", IconChevronLeft, 26, false, false, tr.PagePrevTip).Clicked() {
					a.stepAnimOrPage(-1)
				}
				myui.Text(c, fmt.Sprintf(tr.PageLabelFmt, asset.PageIndex+1, asset.PageCount)).
					FontSize(11.5).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextPrimary).NoWrap().Shrink(0)
				if pillIconBtn(c, "page-next", IconChevronRight, 26, false, false, tr.PageNextTip).Clicked() {
					a.stepAnimOrPage(+1)
				}
				return
			}

			// Animated image playback bar: [ ⏮ | ▶/⏸ | ⏭ | Frame i/N | Scrubber ]
			player := asset.EnsurePlayer()
			if player == nil {
				return
			}
			playing := player.Playing()
			ins := asset.AnimInfo()

			if ins != nil && ins.FrameCount() > 1 {
				prevBtn := myui.Box(c.Key("anim-prev")).Size(26, 26).Center().Cursor(myui.CursorPointer).Tooltip(tr.AnimPrevFrameTip).Label(tr.AnimPrevFrameTip)
				StyleMattePill(prevBtn, 13, false, prevBtn.Hovered())
				prevBtn.Children(func() { myui.Icon(c, IconChevronLeft).Size(12.5, 12.5).TextColor(ColorTextPrimary) })
				if prevBtn.Clicked() {
					a.stepAnimOrPage(-1)
				}
			}

			playTxt := "▶"
			playTip := tr.AnimPlayTip
			if playing {
				playTxt = "⏸"
				playTip = tr.AnimPauseTip
			}
			ppBtn := myui.Box(c.Key("anim-play")).Size(26, 26).Center().Cursor(myui.CursorPointer).Tooltip(playTip).Label(playTip)
			StyleMattePill(ppBtn, 13, !playing, ppBtn.Hovered())
			ppBtn.Children(func() {
				myui.Text(c, playTxt).FontSize(10.5).TextColor(ColorTextPrimary)
			})
			if ppBtn.Clicked() {
				if player.Playing() {
					player.Pause()
				} else {
					player.Play()
				}
			}

			if ins != nil && ins.FrameCount() > 1 {
				nextBtn := myui.Box(c.Key("anim-next")).Size(26, 26).Center().Cursor(myui.CursorPointer).Tooltip(tr.AnimNextFrameTip).Label(tr.AnimNextFrameTip)
				StyleMattePill(nextBtn, 13, false, nextBtn.Hovered())
				nextBtn.Children(func() { myui.Icon(c, IconChevronRight).Size(12.5, 12.5).TextColor(ColorTextPrimary) })
				if nextBtn.Clicked() {
					a.stepAnimOrPage(+1)
				}

				curIdx := ins.FrameIndexAt(player.Position())
				total := ins.FrameCount()
				myui.Text(c, fmt.Sprintf(tr.AnimFrameFmt, curIdx+1, total)).
					FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextSecondary).NoWrap().Shrink(0)

				// Interactive timeline scrubber bar
				if stageW >= 480 {
					scrubW := float32(108)
					frac := float32(curIdx) / float32(max(total-1, 1))
					bar := myui.Box(c.Key("anim-scrubber")).Size(scrubW, 20).Cursor(myui.CursorPointer)
					bar.HandleInput(func(ev myui.InputEvent) bool {
						switch ev.Kind {
						case myui.InputPointerDown:
							if ev.Button != 0 {
								return false
							}
							a.scrubberDragging = true
							t := clamp01F32(ev.X / scrubW)
							targetIdx := int(t * float32(total-1))
							player.Pause()
							player.Seek(ins.FrameStartTime(targetIdx))
							return true
						case myui.InputPointerMove:
							if !a.scrubberDragging {
								return false
							}
							if ev.Button < 0 {
								a.scrubberDragging = false
								return false
							}
							t := clamp01F32(ev.X / scrubW)
							targetIdx := int(t * float32(total-1))
							player.Pause()
							player.Seek(ins.FrameStartTime(targetIdx))
							return true
						case myui.InputPointerUp:
							if a.scrubberDragging {
								a.scrubberDragging = false
								return true
							}
						}
						return false
					})
					bar.Draw(func(p *myui.Painter, r myui.Rect) {
						ty := r.Y + r.H*0.5 - 2
						p.Fill(myui.Rect{X: r.X, Y: ty, W: r.W, H: 4}, myui.RGBA(255, 255, 255, 0.16), 2)
						p.Fill(myui.Rect{X: r.X, Y: ty, W: max(r.W*frac, 4), H: 4}, ColorAccentCyan, 2)
						kx := r.X + r.W*frac
						p.Fill(myui.Rect{X: kx - 4.5, Y: r.Y + r.H*0.5 - 4.5, W: 9, H: 9}, ColorTextPrimary, 4.5)
					})
				}
			}
		})
	})
}
