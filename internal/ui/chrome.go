package ui

import (
	"time"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

const (
	topBarTop             = float32(12) // 12 + 36/2 = 30.0 unified top chrome centerline
	topBarHeight          = float32(36) // Richer 3D droplet curvature on Liquid Glass capsules
	topBarRadius          = topBarHeight * 0.5
	topBarEdgeInset       = float32(16) // Harmonized left outer window margin
	topBarStageGap        = float32(16) // Breathing gutter between stage capsules and seamless sidebar
	topStripHeight        = float32(54) // Unified top drag strip horizon
	windowControlsWidth   = float32(108)
	topControlsReserve    = float32(126) // windowControlsWidth(108) + rightInset(14) + gap
	chromeHideDelay       = 180 * time.Millisecond
	chromeIdleTimeout     = 2200 * time.Millisecond
	chromeLeaveTimeout    = 600 * time.Millisecond
	chromeFadeOutDuration = 260 * time.Millisecond
	chromeFadeInDuration  = 120 * time.Millisecond
	chromeWakeMoveThresh  = float32(3.0)
)

// ChromeState tracks Pure Canvas corner hover reveal and Inspect-mode idle auto-fade.
type ChromeState struct {
	// Pure Canvas corner hover reveal for [ - | □ | × ]
	lastHot time.Time
	hot     bool

	// Inspect-mode idle auto-fade (when Settings.AutoHideChrome is enabled)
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

// wakeChrome requests an immediate chrome wake-up on canvas click/scroll/zoom, image switch, or view action.
func (a *AppUI) wakeChrome() {
	a.chrome.wakeRequested = true
}

// inspectChromeAlpha returns the current Inspect-mode chrome opacity in [0..1] (always 1.0 outside Inspect idle fade).
func (a *AppUI) inspectChromeAlpha() float32 {
	if !a.chrome.wasInspectActive {
		return 1.0
	}
	return a.chrome.alpha
}

// updateIdleChrome updates the Inspect-mode idle auto-fade state machine at the top of each frame
// without ever altering SafeInsets or image DisplayRect.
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

// finishIdleChromeFrame records this frame's chrome hover state and schedules wake/idle timers cleanly.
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

func (a *AppUI) buildWindowControls(c *myui.Context, topBarHovered, roaming bool) bool {
	st := a.State
	cs := &a.chrome
	now := c.Now()

	pill := myui.Row(c.Key("win-ctrl-pill")).
		Absolute().Top(topBarTop).Right(14).
		Height(topBarHeight).Padding(4, 5).Gap(2).
		AlignItems(myui.Center).
		Radius(topBarRadius)

	pillHovered := pill.Hovered()
	isHotNow := topBarHovered || pillHovered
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

	var alpha float32
	if st.PureCanvas {
		// Pure Canvas keeps its dedicated corner-hover reveal logic untouched.
		targetAlpha := float32(0.0)
		if cs.hot {
			targetAlpha = 1.0
		}
		alpha = pill.Animate("win-ctrl-alpha", targetAlpha, 140*time.Millisecond)
	} else {
		_ = pill.Animate("win-ctrl-alpha", 1.0, 140*time.Millisecond)
		alpha = a.inspectChromeAlpha()
		if st.SidebarOpen {
			alpha = 1.0
		}
	}
	if alpha < 0.999 {
		pill.Opacity(alpha)
	}
	if (st.PureCanvas && alpha < 0.04) || (!st.PureCanvas && alpha < 0.05) {
		pill.IgnoreInput(true)
	}

	// Apple HIG Layering Rule:
	// - When floating over the stage (!st.SidebarOpen || st.PureCanvas), render as a translucent 3D Liquid Glass
	//   capsule over the open window backdrop.
	// - When docked inside the already-frosted right sidebar header (st.SidebarOpen && !st.PureCanvas),
	//   use a clean borderless matte container so we NEVER stack Glass-on-Glass.
	// - Skip Liquid Glass backdrop capture completely when faded below 0.01 opacity.
	if (!st.SidebarOpen || st.PureCanvas) && alpha >= 0.01 {
		a.styleStagePill(pill, topBarRadius, roaming, false, false)
	}

	maximized := st.Host != nil && st.Host.IsMaximized()
	tr := st.Strings()
	// Concentric inner button radius: outerRadius(18) - verticalPadding(4) = 14.
	const btnW = float32(30)
	const btnH = float32(28)
	const btnRadius = topBarRadius - 4

	pill.Children(func() {
		// Minimize
		minBtn := myui.Box(c.Key("win-btn-min")).
			Size(btnW, btnH).Radius(btnRadius).Center().
			Cursor(myui.CursorPointer).
			Tooltip(tr.WinMinimize).
			Label(tr.WinMinimize)
		if minBtn.Hovered() {
			minBtn.Background(ColorPillHover)
		}
		minBtn.Children(func() {
			myui.Icon(c, IconWinMin).Size(12.5, 12.5).TextColor(ColorTextPrimary)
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
			Size(btnW, btnH).Radius(btnRadius).Center().
			Cursor(myui.CursorPointer).
			MaximizeButton().
			Tooltip(maxTip).
			Label(maxTip)
		if maxBtn.Hovered() {
			maxBtn.Background(ColorPillHover)
		}
		maxBtn.Children(func() {
			myui.Icon(c, maxIcon).Size(12, 12).TextColor(ColorTextPrimary)
		})
		if maxBtn.Clicked() && st.Host != nil {
			st.Host.ToggleMaximize()
		}

		// Close
		closeBtn := myui.Box(c.Key("win-btn-close")).
			Size(btnW, btnH).Radius(btnRadius).Center().
			Cursor(myui.CursorPointer).
			Tooltip(tr.WinClose).
			Label(tr.WinClose)
		closeColor := ColorTextPrimary
		if closeBtn.Hovered() {
			closeBtn.Background(ColorDangerHover)
			closeColor = myui.RGB(255, 255, 255)
		}
		closeBtn.Children(func() {
			myui.Icon(c, IconWinClose).Size(12, 12).TextColor(closeColor)
		})
		if closeBtn.Clicked() && st.Host != nil {
			a.guardUnsavedBeforeSwitch(func() { st.Host.Close() })
		}
	})

	return pillHovered
}
