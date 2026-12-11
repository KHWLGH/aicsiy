package ui

import (
	"time"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

const (
	topBarHeight          = float32(40) // Unified full-width desktop title/toolbar height (symmetric with 40px bottom bar)
	topBarBtnSize         = float32(28)
	topBarBtnRadius       = RadiusControl // 6
	topBarEdgeInset       = float32(12)
	topStripHeight        = topBarHeight
	windowControlsWidth   = float32(132) // Balanced Windows 11: 3 × 44px flush caption buttons
	chromeHideDelay       = 180 * time.Millisecond
	chromeIdleTimeout     = 2200 * time.Millisecond
	chromeLeaveTimeout    = 600 * time.Millisecond
	chromeFadeOutDuration = 260 * time.Millisecond
	chromeFadeInDuration  = 120 * time.Millisecond
	chromeWakeMoveThresh  = float32(3.0)
)

// showsCustomWindowControls reports whether aicsiy renders right-hand [ - | □ | × ] buttons
// (Windows, or Linux without native right-side CSD controls; never on macOS traffic lights).
func (a *AppUI) showsCustomWindowControls(c *myui.Context) bool {
	if CurrentLookProfile().NativeWindowChrome {
		return false
	}
	if tb := c.TitleBar(); tb.Right > 0 {
		return false
	}
	return true
}

// topBarLeftInset returns leading horizontal clearance inside the 44px top bar,
// automatically offsetting past macOS traffic lights or Linux left-aligned CSD buttons.
func (a *AppUI) topBarLeftInset(c *myui.Context) float32 {
	if tb := c.TitleBar(); tb.Left > 0 {
		return max(topBarEdgeInset, tb.Left+8)
	}
	return topBarEdgeInset
}

// topBarRightInset returns trailing horizontal clearance for the 44px top bar:
//   - 0px when rendering authentic Windows 11 flush caption buttons (46×44px to window corner)
//   - native tb.Right + 8 on Linux right-side CSD
//   - 12px on macOS where traffic lights live on the left
func (a *AppUI) topBarRightInset(c *myui.Context) float32 {
	if a.showsCustomWindowControls(c) {
		return 0
	}
	if tb := c.TitleBar(); tb.Right > 0 {
		return max(topBarEdgeInset, tb.Right+8)
	}
	return topBarEdgeInset
}

// ChromeState tracks Pure Canvas corner hover reveal and Inspect-mode idle auto-fade.
type ChromeState struct {
	lastHot time.Time
	hot     bool

	lastActivity      time.Time
	lastPtrX          float32
	lastPtrY          float32
	hasLastPtr        bool
	ptrInside         bool
	ptrLeftAt         time.Time
	idleHidden        bool
	wasInspectActive  bool
	wasBlocked        bool
	prevChromeHovered bool
	wakeRequested     bool
	alpha             float32
}

func (a *AppUI) wakeChrome() {
	a.chrome.wakeRequested = true
}

func (a *AppUI) inspectChromeAlpha() float32 {
	if !a.chrome.wasInspectActive {
		return 1.0
	}
	return a.chrome.alpha
}

func (a *AppUI) updateIdleChrome(c *myui.Context, root myui.Element) float32 {
	st := a.State
	cs := &a.chrome
	now := c.Now()

	inspectEligible := st.Mode == app.ModeInspect && st.HasImage() && !st.PureCanvas && st.Settings.AutoHideChrome
	if !inspectEligible {
		cs.wasInspectActive = false
		cs.wasBlocked = false
		cs.idleHidden = false
		cs.wakeRequested = false
		cs.ptrInside = false
		cs.hasLastPtr = false
		cs.ptrLeftAt = time.Time{}
		cs.lastActivity = now
		cs.alpha = root.AnimateTo("chrome-idle-alpha", 1.0, myui.Animation{
			Duration:  chromeFadeInDuration,
			Ease:      myui.EaseOut,
			NonMotion: true,
		})
		return cs.alpha
	}

	if !cs.wasInspectActive || cs.lastActivity.IsZero() {
		cs.wasInspectActive = true
		cs.wasBlocked = false
		cs.idleHidden = false
		cs.lastActivity = now
		cs.ptrLeftAt = time.Time{}
	}

	px, py, inside := root.PointerPosition()
	if inside {
		if !cs.ptrInside {
			if !cs.ptrLeftAt.IsZero() {
				cs.wakeRequested = true
			}
			cs.ptrInside = true
			cs.ptrLeftAt = time.Time{}
			cs.lastPtrX, cs.lastPtrY = px, py
			cs.hasLastPtr = true
		} else {
			dx := px - cs.lastPtrX
			dy := py - cs.lastPtrY
			if !cs.hasLastPtr || dx*dx+dy*dy > chromeWakeMoveThresh*chromeWakeMoveThresh {
				cs.lastPtrX, cs.lastPtrY = px, py
				cs.hasLastPtr = true
				cs.wakeRequested = true
			}
		}
	} else if cs.ptrInside {
		cs.ptrInside = false
		cs.ptrLeftAt = now
	}

	blocked := st.SidebarOpen ||
		cs.prevChromeHovered ||
		a.stage.panning ||
		a.zoom.scrubbing ||
		a.zoom.dialDragging ||
		a.scrubberDragging ||
		a.minimap.dragging ||
		st.SettingsOpen ||
		st.PaletteOpen ||
		st.GalleryOpen ||
		a.ctxMenuOpen ||
		a.zoom.anyOpen() ||
		a.renameOpen ||
		a.confirmDeleteOpen ||
		a.savePrompt != savePromptNone ||
		len(a.pendingOpenPaths) > 0

	if blocked || cs.wakeRequested || (cs.wasBlocked && !blocked) {
		cs.wakeRequested = false
		cs.idleHidden = false
		cs.lastActivity = now
		if (blocked || cs.wasBlocked) && !cs.ptrInside && !cs.ptrLeftAt.IsZero() {
			cs.ptrLeftAt = now
		}
	}
	cs.wasBlocked = blocked

	if !blocked && !cs.idleHidden {
		var rem time.Duration
		if !cs.ptrInside && !cs.ptrLeftAt.IsZero() {
			rem = chromeLeaveTimeout - now.Sub(cs.ptrLeftAt)
		} else {
			rem = chromeIdleTimeout - now.Sub(cs.lastActivity)
		}
		if rem <= 0 {
			cs.idleHidden = true
		} else {
			c.After(rem)
		}
	}

	target := float32(1.0)
	dur := chromeFadeInDuration
	if cs.idleHidden {
		target = 0.0
		dur = chromeFadeOutDuration
	}
	cs.alpha = root.AnimateTo("chrome-idle-alpha", target, myui.Animation{
		Duration:  dur,
		Ease:      myui.EaseOut,
		NonMotion: true,
	})
	return cs.alpha
}

func (a *AppUI) finishIdleChromeFrame(c *myui.Context, chromeHovered bool) {
	cs := &a.chrome
	wasHovered := cs.prevChromeHovered
	cs.prevChromeHovered = chromeHovered
	if !cs.wasInspectActive {
		return
	}
	if chromeHovered {
		cs.lastActivity = c.Now()
		if cs.idleHidden || cs.alpha < 0.999 {
			cs.idleHidden = false
			c.After(0)
		}
		return
	}
	if wasHovered && !cs.idleHidden {
		if !cs.ptrInside && !cs.ptrLeftAt.IsZero() {
			c.After(chromeLeaveTimeout)
		} else {
			c.After(chromeIdleTimeout)
		}
	}
	if cs.wakeRequested && (cs.idleHidden || cs.alpha < 0.999) {
		c.After(0)
	}
}

// buildInlineWindowControls renders authentic Windows 11 Fluent 2 flush caption buttons
// (3 × 44px wide, full 44px bar height, zero radius, #C42B1C close hover, native Win11 Snap Layouts).
func (a *AppUI) buildInlineWindowControls(c *myui.Context) {
	a.buildWindowControlsSized(c, 44, topBarHeight-1, 0, 12.5)
}

func (a *AppUI) buildWindowControlsSized(c *myui.Context, btnW, btnH, radius, iconSz float32) {
	if !a.showsCustomWindowControls(c) {
		return
	}
	st := a.State
	maximized := st.Host != nil && st.Host.IsMaximized()
	tr := st.Strings()

	myui.Row(c.Key("win-ctrl-inline")).Gap(0).AlignItems(myui.Stretch).Shrink(0).Children(func() {
		// Minimize
		minBtn := myui.Box(c.Key("win-btn-min")).
			Size(btnW, btnH).Center().Radius(radius).
			Cursor(myui.CursorPointer).
			Tooltip(tr.WinMinimize).
			Label(tr.WinMinimize)
		if minBtn.Hovered() {
			minBtn.Background(ColorChromeHoverBg)
		}
		minBtn.Children(func() {
			myui.Icon(c, IconWinMin).Size(iconSz, iconSz).TextColor(ColorTextPrimary)
		})
		if minBtn.Clicked() && st.Host != nil {
			st.Host.Minimize()
		}

		// Maximize / Restore (with native Windows 11 Snap Layouts via MaximizeButton!)
		maxIcon := IconWinMax
		maxTip := tr.WinMaximize
		if maximized {
			maxIcon = IconWinRestore
			maxTip = tr.WinRestore
		}
		maxBtn := myui.Box(c.Key("win-btn-max")).
			Size(btnW, btnH).Center().Radius(radius).
			Cursor(myui.CursorPointer).
			MaximizeButton().
			Tooltip(maxTip).
			Label(maxTip)
		if maxBtn.Hovered() {
			maxBtn.Background(ColorChromeHoverBg)
		}
		maxBtn.Children(func() {
			myui.Icon(c, maxIcon).Size(iconSz, iconSz).TextColor(ColorTextPrimary)
		})
		if maxBtn.Clicked() && st.Host != nil {
			st.Host.ToggleMaximize()
		}

		// Close (authentic Windows 11 #C42B1C hover)
		closeBtn := myui.Box(c.Key("win-btn-close")).
			Size(btnW, btnH).Center().Radius(radius).
			Cursor(myui.CursorPointer).
			Tooltip(tr.WinClose).
			Label(tr.WinClose)
		closeColor := ColorTextPrimary
		if closeBtn.Hovered() {
			closeBtn.Background(ColorDangerHover)
			closeColor = myui.RGB(255, 255, 255)
		}
		closeBtn.Children(func() {
			myui.Icon(c, IconCaptionX).Size(iconSz, iconSz).TextColor(closeColor)
		})
		if closeBtn.Clicked() && st.Host != nil {
			a.guardUnsavedBeforeSwitch(func() { st.Host.Close() })
		}
	})
}

// buildPureCanvasWindowControls renders the minimal hover-reveal corner window buttons
// strictly in Pure Canvas mode (where the 44px unified top bar is hidden).
func (a *AppUI) buildPureCanvasWindowControls(c *myui.Context, hot bool) {
	if !a.showsCustomWindowControls(c) || !a.State.PureCanvas {
		return
	}
	cs := &a.chrome
	now := c.Now()

	pill := myui.Row(c.Key("win-ctrl-pill")).
		Absolute().Top(10).Right(12).
		Height(36).Padding(4, 5).Gap(2).
		AlignItems(myui.Center).
		Radius(RadiusContainer)

	pillHovered := pill.Hovered()
	isHotNow := hot || pillHovered
	if isHotNow {
		cs.hot = true
		cs.lastHot = now
	} else if cs.hot {
		elapsed := now.Sub(cs.lastHot)
		if elapsed < chromeHideDelay {
			c.After(chromeHideDelay - elapsed)
		} else {
			cs.hot = false
		}
	}

	targetAlpha := float32(0.0)
	if cs.hot {
		targetAlpha = 1.0
	}
	alpha := pill.Animate("win-ctrl-alpha", targetAlpha, 140*time.Millisecond)
	if alpha < 0.999 {
		pill.Opacity(alpha)
	}
	if alpha < 0.04 {
		pill.IgnoreInput(true)
	}
	if alpha >= 0.01 {
		a.styleAcrylicDock(pill, RadiusContainer, false, false)
	}
	pill.Children(func() {
		a.buildWindowControlsSized(c, 36, 28, RadiusControl, 12)
	})
}
