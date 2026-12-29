package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

const animCollapseDebounce = 320 * time.Millisecond

// slideshowIntervalMin / Max bound the inline HUD -/+ seconds stepper (matches Settings normalization).
const (
	slideshowIntervalMin = 2
	slideshowIntervalMax = 30
)

// playbackW2BState holds Wave 2B slideshow / animation extras outside the AppUI struct.
type playbackW2BState struct {
	enteredPure    bool   // slideshow auto-entered Pure Canvas (SlideshowPureCanvas) and must restore it
	bag            []int  // shuffle bag of remaining playlist indices (SlideshowShuffle)
	bagGen         uint64 // playlist generation the bag was built for
	animExportBusy bool
	cancelExport   context.CancelFunc
}

// beginSlideshowExtras applies SlideshowPureCanvas and resets the shuffle bag when a slideshow starts.
func (a *AppUI) beginSlideshowExtras() {
	st := a.State
	ps := &a.w2b().play
	ps.bag = nil
	if st.Settings.SlideshowPureCanvas && !st.PureCanvas {
		st.TogglePureCanvas()
		ps.enteredPure = true
	}
}

// endSlideshowExtras restores the chrome when the slideshow auto-entered Pure Canvas.
func (a *AppUI) endSlideshowExtras() {
	st := a.State
	ps := &a.w2b().play
	ps.bag = nil
	if ps.enteredPure {
		ps.enteredPure = false
		if st.PureCanvas {
			st.TogglePureCanvas()
		}
	}
}

// stopSlideshow ends the slideshow and restores Pure Canvas chrome when it was auto-entered.
func (a *AppUI) stopSlideshow() {
	st := a.State
	st.SlideshowActive = false
	st.SlideshowPaused = false
	a.endSlideshowExtras()
}

// adjustSlideshowInterval nudges the slideshow seconds per image by delta (clamped to [2, 30]) and persists it.
func (a *AppUI) adjustSlideshowInterval(delta int) int {
	st := a.State
	cur := st.Settings.SlideshowInterval
	if cur < slideshowIntervalMin || cur > slideshowIntervalMax {
		cur = 4
	}
	next := min(max(cur+delta, slideshowIntervalMin), slideshowIntervalMax)
	if next != st.Settings.SlideshowInterval {
		st.Settings.SlideshowInterval = next
		st.PersistSettings()
	}
	return next
}

// toggleSlideshowShuffle flips Settings.SlideshowShuffle (random playback order) and persists it.
func (a *AppUI) toggleSlideshowShuffle() bool {
	st := a.State
	st.Settings.SlideshowShuffle = !st.Settings.SlideshowShuffle
	a.w2b().play.bag = nil
	st.PersistSettings()
	return st.Settings.SlideshowShuffle
}

// nextSlideshowShuffleIndex draws the next index from a no-repeat shuffle bag (rebuilt per cycle / playlist change).
func (a *AppUI) nextSlideshowShuffleIndex() int {
	st := a.State
	ps := &a.w2b().play
	n := st.Playlist.Len()
	if n <= 1 {
		return -1
	}
	cur := st.Playlist.Index()
	if ps.bagGen != st.Playlist.Gen() {
		ps.bag = nil
	}
	for attempt := 0; attempt < 2; attempt++ {
		if len(ps.bag) == 0 {
			ps.bagGen = st.Playlist.Gen()
			perm := rand.Perm(n)
			ps.bag = ps.bag[:0]
			for _, i := range perm {
				if i != cur {
					ps.bag = append(ps.bag, i)
				}
			}
		}
		for len(ps.bag) > 0 {
			idx := ps.bag[len(ps.bag)-1]
			ps.bag = ps.bag[:len(ps.bag)-1]
			if idx != cur && idx >= 0 && idx < n {
				return idx
			}
		}
	}
	return -1
}

// advanceSlideshow moves to the next slide (random no-repeat order when SlideshowShuffle is on).
func (a *AppUI) advanceSlideshow() bool {
	st := a.State
	if st.Settings.SlideshowShuffle {
		idx := a.nextSlideshowShuffleIndex()
		if idx < 0 {
			return false
		}
		return st.JumpTo(idx)
	}
	return st.NextImage()
}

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
		slots := st.CompareActiveSlots()
		_, primary, _ := st.CompareAsset(st.Compare.Focus)
		if primary == nil || primary.AnimDecoder == nil {
			for _, sl := range slots {
				if _, aSl, _ := st.CompareAsset(sl); aSl != nil && aSl.AnimDecoder != nil {
					primary = aSl
					break
				}
			}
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
		if st.Compare.SyncLock {
			for _, sl := range slots {
				if _, other, _ := st.CompareAsset(sl); other != nil && other != primary && other.AnimDecoder != nil {
					if op := other.EnsurePlayer(); op != nil {
						if shouldPlay {
							op.Play()
						} else {
							op.Pause()
						}
					}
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
		slots := st.CompareActiveSlots()
		_, primary, _ := st.CompareAsset(st.Compare.Focus)
		if primary == nil || primary.AnimDecoder == nil {
			for _, sl := range slots {
				if _, aSl, _ := st.CompareAsset(sl); aSl != nil && aSl.AnimDecoder != nil {
					primary = aSl
					break
				}
			}
		}
		stepped := stepAnimAsset(primary, delta)
		if stepped && st.Compare.SyncLock {
			for _, sl := range slots {
				if _, other, _ := st.CompareAsset(sl); other != nil && other != primary && other.AnimDecoder != nil {
					stepAnimAsset(other, delta)
				}
			}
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
		a.stopSlideshow()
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
	a.beginSlideshowExtras()
	if c != nil {
		c.After(time.Duration(st.Settings.SlideshowInterval) * time.Second)
	}
}

func (a *AppUI) tickSlideshow(c *myui.Context) {
	st := a.State
	if !st.SlideshowActive {
		if a.w2b().play.enteredPure {
			a.endSlideshowExtras()
		}
		return
	}
	if !st.HasImage() || st.Playlist.Len() <= 1 || st.Mode != app.ModeInspect ||
		st.SettingsOpen || st.PaletteOpen || st.GalleryOpen ||
		a.renameOpen || a.archivePwdOpen || a.confirmDeleteOpen || a.ctxMenuOpen ||
		a.batchModalOpen() ||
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
		if !a.advanceSlideshow() {
			st.SlideshowPaused = true
			a.slideshowLastTick = now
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

			secTip := tr.SetSlideshowSecTitle
			secStep := func(key, sym string, delta int) {
				limit := (delta < 0 && st.Settings.SlideshowInterval <= slideshowIntervalMin) ||
					(delta > 0 && st.Settings.SlideshowInterval >= slideshowIntervalMax)
				b := myui.Box(c.Key(key)).Size(22, 22).Center().Shrink(0).
					Tooltip(secTip).Label(secTip + " " + sym)
				if limit {
					b.Opacity(0.35)
				} else {
					b.Cursor(myui.CursorPointer)
					StyleMattePill(b, RadiusControl, false, b.Hovered())
				}
				b.Children(func() {
					if delta < 0 {
						myui.Icon(c, IconMinus).Size(10, 10).TextColor(ColorTextPrimary)
					} else {
						myui.Icon(c, IconPlus).Size(10, 10).TextColor(ColorTextPrimary)
					}
				})
				if !limit && b.Clicked() {
					a.adjustSlideshowInterval(delta)
					c.After(time.Duration(max(st.Settings.SlideshowInterval, slideshowIntervalMin)) * time.Second)
				}
			}
			myui.Row(c.Key("ss-interval")).Gap(2).AlignItems(myui.Center).Shrink(0).Children(func() {
				secStep("ss-interval-dec", "-", -1)
				secStep("ss-interval-inc", "+", +1)
			})

			shuffleOn := st.Settings.SlideshowShuffle
			shBtn := myui.Box(c.Key("ss-shuffle")).Size(24, 24).Center().Cursor(myui.CursorPointer).
				Tooltip(tr.SetSlideshowShuffleTitle).Label(tr.SetSlideshowShuffleTitle)
			StyleMattePill(shBtn, RadiusControl, shuffleOn, shBtn.Hovered())
			shBtn.Children(func() {
				col := ColorTextSecondary
				if shuffleOn {
					col = ColorAccentBright
				}
				myui.Icon(c, IconReset).Size(11, 11).TextColor(col)
			})
			if shBtn.Clicked() {
				a.toggleSlideshowShuffle()
			}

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
				a.stopSlideshow()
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
	syncAnimPlayerRate(player, st.EffectiveAnimSpeed())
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

			if availW >= 170 {
				speed := st.EffectiveAnimSpeed()
				speedTxt := formatAnimSpeed(speed)
				spBtn := myui.Box(c.Key("anim-speed")).
					MinWidth(34).Height(iconSize).Padding(0, 6).Margin(0, 0, 0, 2).Center().Shrink(0).
					Radius(bottomDockBtnRadius).Cursor(myui.CursorPointer).
					Tooltip(tr.AnimSpeedTip).Label(tr.AnimSpeedLabel + " " + speedTxt)
				spHov := spBtn.Hovered()
				if math.Abs(speed-1) > 1e-6 {
					spBtn.Background(ColorActiveNeutralBg).Border(1, ColorActiveNeutralBorder)
				} else if spHov {
					spBtn.Background(ColorPillHover)
				}
				spBtn.Children(func() {
					fg := ColorTextSecondary
					if spHov || math.Abs(speed-1) > 1e-6 {
						fg = ColorTextPrimary
					}
					myui.Text(c, speedTxt).FontSize(11).Font(FontMono).FontWeight(600).FontFeatures("tnum").TextColor(fg).NoWrap()
				})
				if spBtn.Clicked() {
					a.cycleAnimSpeed(c)
					a.wakeChrome()
				}
			}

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
				scrubW := float32(96)
				if availW < 360 {
					scrubW = 78
				}
				const scrubGap = float32(8)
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

			// Frame extraction: export current frame / all frames as PNG (revealed with the expanded capsule).
			if availW >= 310 && expandT > 0.01 {
				expSlot := myui.Row(c.Key("anim-export-slot")).
					Width((iconSize*2 + 10) * expandT).Height(iconSize).
					Padding(0, 0, 0, 6).Gap(2).AlignItems(myui.Center).Clip().Shrink(0)
				if expandT < 0.999 {
					expSlot.Opacity(expandT)
				}
				if expandT < 0.5 {
					expSlot.IgnoreInput(true)
				}
				expSlot.Children(func() {
					if cancel := a.w2b().play.cancelExport; cancel != nil {
						if animStepBtn(c, "anim-export-cancel", IconWinClose, iconSize, tr.CancelFrameExport).Clicked() {
							cancel()
						}
						return
					}
					curTip := fmt.Sprintf(tr.AnimFrameFmt, curIdx+1, total) + " · " + tr.MenuSaveAs
					if animStepBtn(c, "anim-export-cur", IconSave, iconSize, curTip).Clicked() {
						a.exportCurrentAnimFrame()
					}
					if animStepBtn(c, "anim-export-all", IconDownload, iconSize, tr.AnimExportFramesTip).Clicked() {
						a.exportAllAnimFrames()
					}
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

// formatAnimSpeed renders a playback multiplier as a compact capsule label (0.25× / 0.5× / 1× / 1.5× / 2×).
func formatAnimSpeed(speed float64) string {
	return strconv.FormatFloat(speed, 'g', -1, 64) + "×"
}

// syncAnimPlayerRate keeps a player's rate in step with State.AnimSpeed so frame delays scale by the multiplier.
func syncAnimPlayerRate(player *myui.VideoPlayer, speed float64) {
	if player == nil || speed <= 0 {
		return
	}
	if math.Abs(player.Rate()-speed) > 1e-6 {
		player.SetRate(speed)
	}
}

// cycleAnimSpeed advances State.AnimSpeed through 0.25× → 0.5× → 1× → 1.5× → 2× and applies it
// to the active animation player(s), including both Compare slots.
func (a *AppUI) cycleAnimSpeed(c *myui.Context) float64 {
	st := a.State
	speed := st.CycleAnimSpeed()
	if st.Compare.Active {
		for _, slot := range st.CompareActiveSlots() {
			if _, asset, _ := st.CompareAsset(slot); asset != nil && asset.AnimDecoder != nil {
				syncAnimPlayerRate(asset.EnsurePlayer(), speed)
			}
		}
	} else if _, asset, _ := st.CurrentAsset(); asset != nil && asset.AnimDecoder != nil {
		syncAnimPlayerRate(asset.EnsurePlayer(), speed)
	}
	msg := fmt.Sprintf(a.tr().ToastAnimSpeedFmt, speed)
	if c != nil {
		a.notify(c, msg)
	} else {
		a.pushToast(msg)
	}
	return speed
}

// activeAnimAsset returns the animated asset in focus (Compare focus slot or the current image).
func (a *AppUI) activeAnimAsset() *decoder.Asset {
	st := a.State
	var asset *decoder.Asset
	if st.Compare.Active {
		_, asset, _ = st.CompareAsset(st.Compare.Focus)
	} else {
		_, asset, _ = st.CurrentAsset()
	}
	if asset == nil || asset.AnimDecoder == nil {
		return nil
	}
	return asset
}

// exportCurrentAnimFrame asks for a destination folder and exports the paused / current frame as PNG.
func (a *AppUI) exportCurrentAnimFrame() bool {
	return a.pickAnimExportDir(false)
}

// exportAllAnimFrames asks for a destination folder and exports every frame as a numbered PNG sequence.
func (a *AppUI) exportAllAnimFrames() bool {
	return a.pickAnimExportDir(true)
}

func (a *AppUI) pickAnimExportDir(all bool) bool {
	st := a.State
	if a.w2b().play.animExportBusy {
		return false
	}
	if st.Host == nil || a.activeAnimAsset() == nil {
		return false
	}
	st.Host.OpenFolderDialog(func(dir string) {
		if dir != "" {
			a.exportAnimFramesToDir(dir, all)
		}
	})
	return true
}

func animExportStem(path string) string {
	name := sanitizeExportFileName(archive.DisplayName(path))
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if stem == "" {
		stem = "frame"
	}
	return stem
}

func createAnimExportDir(parent, base string) (string, error) {
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", err
	}
	for i := 1; ; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s (%d)", base, i)
		}
		dir := filepath.Join(parent, name)
		if err := os.Mkdir(dir, 0o755); !os.IsExist(err) {
			return dir, err
		}
	}
}

// writeAnimFramePNG encodes img as PNG into dir/name (never overwriting existing files).
func writeAnimFramePNG(ctx context.Context, dir, name string, img image.Image) (string, error) {
	if img == nil {
		return "", errors.New("empty frame")
	}
	data, err := editor.EncodeWithOptions(img, ".png", editor.ExportOptions{})
	if err != nil {
		return "", err
	}
	return saveUniqueOutput(ctx, dir, name, data)
}

// exportAnimFrameSequence writes frames idxs of ins into dir as <stem>_0001.png … honoring ctx.
func exportAnimFrameSequence(ctx context.Context, ins decoder.AnimInspector, dir, stem string, idxs []int) (int, error) {
	if ins == nil {
		return 0, errors.New("no animation")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	width := max(len(strconv.Itoa(ins.FrameCount())), 4)
	written := 0
	var errs []error
	for _, idx := range idxs {
		if ctx.Err() != nil {
			errs = append(errs, ctx.Err())
			break
		}
		img := ins.FrameImageAt(idx)
		name := fmt.Sprintf("%s_%0*d.png", stem, width, idx+1)
		if _, err := writeAnimFramePNG(ctx, dir, name, img); err != nil {
			if errors.Is(err, context.Canceled) {
				errs = append(errs, ctx.Err())
				break
			}
			errs = append(errs, fmt.Errorf("frame %d: %w", idx+1, err))
			continue
		}
		written++
	}
	if len(errs) == 1 {
		return written, errs[0]
	}
	return written, errors.Join(errs...)
}

// exportAnimFramesToDir exports the current frame (all=false) or every frame into a "<name>_frames"
// sub-folder (all=true) of dir, asynchronously on desktop hosts, then posts a toast.
func (a *AppUI) exportAnimFramesToDir(dir string, all bool) bool {
	asset := a.activeAnimAsset()
	ps := &a.w2b().play
	if asset == nil || dir == "" || ps.animExportBusy {
		return false
	}
	ins := asset.AnimInfo()
	if ins == nil || ins.FrameCount() <= 0 {
		return false
	}
	tr := a.tr()
	stem := animExportStem(asset.Path)
	ctx, cancel := context.WithCancel(context.Background())
	ps.cancelExport = cancel
	var job func() (int, string, error)
	if all {
		n := ins.FrameCount()
		idxs := make([]int, n)
		for i := range idxs {
			idxs[i] = i
		}
		job = func() (int, string, error) {
			outDir, err := createAnimExportDir(dir, stem+"_frames")
			if err != nil {
				return 0, dir, err
			}
			written, err := exportAnimFrameSequence(ctx, ins, outDir, stem, idxs)
			if written == 0 && err != nil {
				_ = os.Remove(outDir)
			}
			return written, outDir, err
		}
	} else {
		var pos time.Duration
		if asset.Player != nil {
			pos = asset.Player.Position()
		}
		idx := ins.FrameIndexAt(pos)
		frame := asset.CurrentAnimFrame(pos)
		width := max(len(strconv.Itoa(ins.FrameCount())), 4)
		name := fmt.Sprintf("%s_frame_%0*d.png", stem, width, idx+1)
		job = func() (int, string, error) {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return 0, dir, err
			}
			if _, err := writeAnimFramePNG(ctx, dir, name, frame); err != nil {
				return 0, dir, err
			}
			return 1, dir, nil
		}
	}
	finish := func(n int, outDir string, err error) {
		cancel()
		ps.cancelExport = nil
		ps.animExportBusy = false
		if n > 0 {
			a.pushToast(fmt.Sprintf(tr.ToastAnimFramesExportedFmt, n, filepath.Base(outDir)))
		}
		if err != nil {
			if err == context.Canceled {
				a.pushToast(fmt.Sprintf(tr.FrameExportStoppedFmt, n))
			} else {
				a.pushToastError(tr.ToastAnimFramesFailed + err.Error())
			}
		}
	}
	ps.animExportBusy = true
	host := a.State.Host
	if host == nil || a.shellExtras() == nil {
		finish(job())
		return true
	}
	a.saveWG.Add(1)
	go func() {
		defer a.saveWG.Done()
		n, outDir, err := job()
		host.Update(func() { finish(n, outDir, err) })
	}()
	return true
}
