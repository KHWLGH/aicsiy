package ui

import (
	"time"

	myui "github.com/egoist/mygo/ui"
)

const (
	topBarTop           = float32(13) // 13 + 34/2 = 30.0 unified top chrome centerline
	topBarHeight        = float32(34) // Calm, compact macOS Tahoe floating capsule height
	topBarRadius        = topBarHeight * 0.5
	topBarEdgeInset     = float32(12) // Harmonized outer window margin (aligned with floating sidebar)
	topBarStageGap      = float32(14) // Clean breathing gutter between stage capsules and floating sidebar
	topStripHeight      = float32(56) // Unified top drag strip & floating sidebar top horizon
	windowControlsWidth = float32(102)
	topControlsReserve  = float32(122) // windowControlsWidth(102) + rightInset(12) + 8px gap
	chromeHideDelay     = 180 * time.Millisecond
)

// ChromeState tracks hover reveal strictly for Tab Pure Canvas mode.
// In all normal modes (Welcome, Inspect, Quick Edit, Annotate), the [ - | □ | × ] Liquid Glass
// window controls remain 100% visible and optically consistent across sidebar-open and sidebar-closed states.
type ChromeState struct {
	lastHot time.Time
	hot     bool
}

func (a *AppUI) buildWindowControls(c *myui.Context, topBarHovered, roaming bool) {
	st := a.State
	cs := &a.chrome
	now := c.Now()

	pill := myui.Row(c.Key("win-ctrl-pill")).
		Absolute().Top(topBarTop).Right(topBarEdgeInset).
		Height(topBarHeight).Padding(3, 5).Gap(2).
		AlignItems(myui.Center).
		Radius(topBarRadius)

	isHotNow := topBarHovered || pill.Hovered()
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

	// Normal mode: ALWAYS 1.0 (never washed out at 0.24!). Pure Canvas: 0.0 until hovered.
	targetAlpha := float32(1.0)
	if st.PureCanvas && !cs.hot {
		targetAlpha = 0.0
	}
	alpha := pill.Animate("win-ctrl-alpha", targetAlpha, 140*time.Millisecond)
	if alpha < 0.999 {
		pill.Opacity(alpha)
	}
	if st.PureCanvas && alpha < 0.04 {
		pill.IgnoreInput(true)
	}

	// Apple HIG Coherent Floating Chrome:
	// Because the right sidebar floats inset below the unified top strip (Top >= topStripHeight),
	// window controls ALWAYS float cleanly over the open window backdrop with zero Glass-on-Glass
	// stacking and zero jarring material drop when toggling the sidebar.
	// Skip Liquid Glass backdrop capture strictly when Pure Canvas has faded this pill to 0 opacity.
	if !st.PureCanvas || alpha >= 0.01 {
		a.styleStagePill(pill, topBarRadius, roaming && !st.SidebarOpen, false, false)
	}

	maximized := st.Host != nil && st.Host.IsMaximized()
	tr := st.Strings()
	// Concentric inner button radius: outerRadius(17) - verticalPadding(3) = 14.
	const btnSize = float32(28)
	const btnRadius = topBarRadius - 3

	pill.Children(func() {
		// Minimize
		minBtn := myui.Box(c.Key("win-btn-min")).
			Size(btnSize, btnSize).Radius(btnRadius).Center().
			Cursor(myui.CursorPointer).
			Tooltip(tr.WinMinimize).
			Label(tr.WinMinimize)
		minCol := ColorTextSecondary
		if minBtn.Hovered() {
			minBtn.Background(ColorPillHover)
			minCol = ColorTextPrimary
		}
		minBtn.Children(func() {
			myui.Icon(c, IconWinMin).Size(12, 12).TextColor(minCol)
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
			Size(btnSize, btnSize).Radius(btnRadius).Center().
			Cursor(myui.CursorPointer).
			MaximizeButton().
			Tooltip(maxTip).
			Label(maxTip)
		maxCol := ColorTextSecondary
		if maxBtn.Hovered() {
			maxBtn.Background(ColorPillHover)
			maxCol = ColorTextPrimary
		}
		maxBtn.Children(func() {
			myui.Icon(c, maxIcon).Size(11.5, 11.5).TextColor(maxCol)
		})
		if maxBtn.Clicked() && st.Host != nil {
			st.Host.ToggleMaximize()
		}

		// Close
		closeBtn := myui.Box(c.Key("win-btn-close")).
			Size(btnSize, btnSize).Radius(btnRadius).Center().
			Cursor(myui.CursorPointer).
			Tooltip(tr.WinClose).
			Label(tr.WinClose)
		closeColor := ColorTextSecondary
		if closeBtn.Hovered() {
			closeBtn.Background(ColorDangerHover)
			closeColor = myui.RGB(255, 255, 255)
		}
		closeBtn.Children(func() {
			myui.Icon(c, IconWinClose).Size(11.5, 11.5).TextColor(closeColor)
		})
		if closeBtn.Clicked() && st.Host != nil {
			a.guardUnsavedBeforeSwitch(func() { st.Host.Close() })
		}
	})
}
