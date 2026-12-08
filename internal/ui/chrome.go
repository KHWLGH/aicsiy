package ui

import (
	"time"

	myui "github.com/egoist/mygo/ui"
)

const (
	topBarTop           = float32(12) // 12 + 36/2 = 30.0 unified top chrome centerline
	topBarHeight        = float32(36) // Richer 3D droplet curvature on Liquid Glass capsules
	topBarRadius        = topBarHeight * 0.5
	topBarEdgeInset     = float32(16) // Harmonized left outer window margin
	topBarStageGap      = float32(16) // Breathing gutter between stage capsules and seamless sidebar
	topStripHeight      = float32(54) // Unified top drag strip horizon
	windowControlsWidth = float32(108)
	topControlsReserve  = float32(126) // windowControlsWidth(108) + rightInset(14) + gap
	chromeHideDelay     = 180 * time.Millisecond
)

// ChromeState tracks hover reveal strictly for Tab Pure Canvas mode.
// In all normal modes (Welcome, Inspect, Quick Edit, Annotate), the [ - | □ | × ] Liquid Glass
// window controls remain 100% visible at full optical fidelity.
type ChromeState struct {
	lastHot time.Time
	hot     bool
}

func (a *AppUI) buildWindowControls(c *myui.Context, topBarHovered, roaming bool) {
	st := a.State
	cs := &a.chrome
	now := c.Now()

	pill := myui.Row(c.Key("win-ctrl-pill")).
		Absolute().Top(topBarTop).Right(14).
		Height(topBarHeight).Padding(4, 5).Gap(2).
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

	// Apple HIG Layering Rule:
	// - When floating over the stage (!st.SidebarOpen || st.PureCanvas), render as a translucent 3D Liquid Glass
	//   capsule over the open window backdrop.
	// - When docked inside the already-frosted right sidebar header (st.SidebarOpen && !st.PureCanvas),
	//   use a clean borderless matte container so we NEVER stack Glass-on-Glass.
	// - Skip Liquid Glass backdrop capture completely when Pure Canvas has faded this pill to 0 opacity.
	if (!st.SidebarOpen || st.PureCanvas) && (!st.PureCanvas || alpha >= 0.01) {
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
}
