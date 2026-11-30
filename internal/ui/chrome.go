package ui

import (
	"time"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

const (
	windowControlsWidth = 108
	topStripHeight      = 54
	chromeHideDelay     = 180 * time.Millisecond
)

// ChromeState tracks hover reveal strictly for Tab Pure Canvas mode.
// In all normal modes (Welcome, Inspect, Quick Edit), the [ - | □ | × ] Liquid Glass
// window controls remain 100% visible at full optical fidelity.
type ChromeState struct {
	lastHot time.Time
	hot     bool
}

func (a *AppUI) buildWindowControls(c *myui.Context, topBarHovered, roaming bool) {
	st := a.State
	cs := &a.chrome
	now := c.Now()

	// Invisible top-right hover hotzone so Pure Canvas mode reveals controls smoothly on pointer approach.
	hotzone := myui.Box(c.Key("win-ctrl-hotzone")).
		Absolute().Top(0).Right(0).Width(148).Height(56).
		PassThrough()
	hotzoneHovered := hotzone.Hovered()

	pill := myui.Row(c.Key("win-ctrl-pill")).
		Absolute().Top(12).Right(14).
		Height(36).Padding(4, 5).Gap(2).
		AlignItems(myui.Center).
		Radius(18)

	// Apple HIG Layering Rule:
	// - When floating over the stage (!st.SidebarOpen), render as a genuine Liquid Glass capsule
	//   (switching to Clear optical glass when roaming over zoomed imagery, zero muddy drop shadow).
	// - When docked inside the already-frosted right sidebar header (st.SidebarOpen && !st.PureCanvas),
	//   use a clean borderless matte container so we NEVER stack Glass-on-Glass.
	if !st.SidebarOpen || st.PureCanvas {
		if roaming {
			pill.Material(a.clearStageGlass(false))
		} else {
			pill.Material(a.pillGlass(false))
		}
	}

	isHotNow := topBarHovered || hotzoneHovered || pill.Hovered()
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

	maximized := st.Host != nil && st.Host.IsMaximized()
	tr := st.Strings()

	pill.Children(func() {
		// Minimize
		minBtn := myui.Box(c.Key("win-btn-min")).
			Size(30, 28).Radius(14).Center().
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
			Size(30, 28).Radius(14).Center().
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
			Size(30, 28).Radius(14).Center().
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
			st.Host.Close()
		}
	})
}
