package ui

import (
	"time"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

const (
	windowControlsWidth = 104
	topStripHeight      = 54
	chromeHideDelay     = 180 * time.Millisecond
)

// ChromeState tracks smooth hover fade-in/out for the explicit window control buttons.
type ChromeState struct {
	lastHot time.Time
	hot     bool
}

// buildWindowControls renders the explicit Minimize / Maximize(Restore) / Close
// Liquid Glass capsule fixed at the window's top-right corner.
// It stays subtly dimmed (or hidden in Pure Canvas mode) at rest and fades smoothly
// to full opacity when the pointer enters the top-right hotzone or top chrome strip.
func (cs *ChromeState) buildWindowControls(c *myui.Context, st *app.State, topBarHovered bool) {
	now := c.Now()

	// Invisible top-right hover hotzone (covers Pure Canvas mode too so the user is never trapped).
	hotzone := myui.Box(c.Key("win-ctrl-hotzone")).
		Absolute().Top(0).Right(0).Width(156).Height(56).
		PassThrough()
	hotzoneHovered := hotzone.Hovered()

	// Build the explicit [ - | □ | × ] Liquid Glass capsule.
	// We evaluate hovered state on the capsule as well so moving onto buttons keeps it lit.
	pill := myui.Row(c.Key("win-ctrl-pill")).
		Absolute().Top(12).Right(14).
		Height(34).Padding(3, 4).Gap(2).
		AlignItems(myui.Center).
		Radius(17).
		Material(PillGlass(false)).
		Shadow(0, 6, 20, 0, ColorPillShadow)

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

	targetAlpha := float32(0.24)
	if st.PureCanvas {
		targetAlpha = 0.0
	}
	if cs.hot {
		targetAlpha = 1.0
	}
	alpha := pill.Animate("win-ctrl-alpha", targetAlpha, 150*time.Millisecond)
	pill.Opacity(alpha)
	// When virtually invisible in Pure Canvas mode, keep clickable on hover-enter via hotzone above.
	if st.PureCanvas && alpha < 0.04 {
		pill.IgnoreInput(true)
	}

	maximized := st.Host != nil && st.Host.IsMaximized()

	tr := st.Strings()

	pill.Children(func() {
		// Minimize
		minBtn := myui.Box(c.Key("win-btn-min")).
			Size(30, 26).Radius(13).Center().
			Cursor(myui.CursorPointer).
			Tooltip(tr.WinMinimize).
			Label(tr.WinMinimize)
		if minBtn.Hovered() {
			minBtn.Background(ColorPillHover)
		}
		minBtn.Children(func() {
			myui.Icon(c, IconWinMin).Size(13, 13).TextColor(ColorTextPrimary)
		})
		if minBtn.Clicked() && st.Host != nil {
			st.Host.Minimize()
		}

		// Maximize / Restore (with Windows 11 Snap Layouts via MaximizeButton!)
		maxIcon := IconWinMax
		maxTip := tr.WinMaximize
		if maximized {
			maxIcon = IconWinRestore
			maxTip = tr.WinRestore
		}
		maxBtn := myui.Box(c.Key("win-btn-max")).
			Size(30, 26).Radius(13).Center().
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
			Size(30, 26).Radius(13).Center().
			Cursor(myui.CursorPointer).
			Tooltip(tr.WinClose).
			Label(tr.WinClose)
		closeColor := ColorTextPrimary
		if closeBtn.Hovered() {
			closeBtn.Background(ColorDangerHover)
			closeColor = ColorDangerText
		}
		closeBtn.Children(func() {
			myui.Icon(c, IconWinClose).Size(12, 12).TextColor(closeColor)
		})
		if closeBtn.Clicked() && st.Host != nil {
			st.Host.Close()
		}
	})
}
