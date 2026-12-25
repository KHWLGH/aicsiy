package ui

import (
	"fmt"
	"strconv"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

var (
	iconFlagPick   = strokeIcon(`<path d="M3.5 2.5v11"/><path d="M3.5 3h8.5l-1.8 3 1.8 3H3.5"/>`)
	iconFlagReject = strokeIcon(`<circle cx="8" cy="8" r="5.4"/><path d="M5.6 5.6l4.8 4.8M10.4 5.6l-4.8 4.8"/>`)
	iconQuadGrid   = strokeIcon(`<rect x="2.2" y="2.2" width="5" height="5" rx="1.1"/><rect x="8.8" y="2.2" width="5" height="5" rx="1.1"/><rect x="2.2" y="8.8" width="5" height="5" rx="1.1"/><rect x="8.8" y="8.8" width="5" height="5" rx="1.1"/>`)
)

var (
	colorCullPickBg    = myui.RGBA(22, 163, 74, 0.88)
	colorCullPickDot   = myui.Hex("#22C55E")
	colorCullRejectBg  = myui.RGBA(220, 38, 38, 0.86)
	colorCullRejectDot = myui.Hex("#EF4444")
	colorCullStarFg    = myui.Hex("#FBBF24")
	colorCullPillBg    = myui.RGBA(18, 18, 22, 0.78)
)

func (a *AppUI) toastCulling(c *myui.Context, msg string) {
	if msg == "" {
		return
	}
	t := myui.Toast{ID: "cull-mark", Title: msg}
	if c != nil {
		c.AddToast(t)
		return
	}
	a.toastMu.Lock()
	replaced := false
	for i := range a.pendingToasts {
		if a.pendingToasts[i].ID == "cull-mark" {
			a.pendingToasts[i] = t
			replaced = true
			break
		}
	}
	if !replaced {
		a.pendingToasts = append(a.pendingToasts, t)
	}
	a.toastMu.Unlock()
	if a.State != nil && a.State.Host != nil {
		a.State.Host.Update(func() {})
	}
}

func (a *AppUI) applyCullingFlag(c *myui.Context, paths []string, flag app.CullingFlag) bool {
	if len(paths) == 0 || a.State == nil {
		return false
	}
	anyValid := false
	for _, p := range paths {
		if p == "" {
			continue
		}
		anyValid = true
		a.State.SetCullingFlag(p, flag)
	}
	if !anyValid {
		return false
	}
	tr := a.tr()
	switch flag {
	case app.MarkPick:
		a.toastCulling(c, tr.ToastCullPicked)
	case app.MarkReject:
		a.toastCulling(c, tr.ToastCullRejected)
	default:
		a.toastCulling(c, tr.ToastCullCleared)
	}
	return true
}

func (a *AppUI) applyCullingRating(c *myui.Context, paths []string, rating int) bool {
	if len(paths) == 0 || a.State == nil {
		return false
	}
	if rating < 0 {
		rating = 0
	} else if rating > 5 {
		rating = 5
	}
	anyValid := false
	for _, p := range paths {
		if p == "" {
			continue
		}
		anyValid = true
		a.State.SetCullingRating(p, rating)
	}
	if !anyValid {
		return false
	}
	tr := a.tr()
	if rating == 0 {
		a.toastCulling(c, tr.ToastCullRatingCleared)
	} else {
		a.toastCulling(c, fmt.Sprintf(tr.ToastCullRatedFmt, rating))
	}
	return true
}

// clearCullingOnPaths clears the flag on targets (or clears rating when all targets are already unflagged),
// matching Lightroom's ergonomic U shortcut while also acting as a full mark clear on a second press.
func (a *AppUI) clearCullingOnPaths(c *myui.Context, paths []string) bool {
	if len(paths) == 0 || a.State == nil {
		return false
	}
	hasFlag := false
	hasRating := false
	for _, p := range paths {
		if p == "" {
			continue
		}
		m := a.State.CullingMark(p)
		if m.Flag != app.MarkNone {
			hasFlag = true
		}
		if m.Rating > 0 {
			hasRating = true
		}
	}
	if !hasFlag && !hasRating {
		return false
	}
	for _, p := range paths {
		if p == "" {
			continue
		}
		if hasFlag {
			a.State.SetCullingFlag(p, app.MarkNone)
		} else {
			a.State.SetCullingRating(p, 0)
		}
	}
	tr := a.tr()
	if hasFlag {
		a.toastCulling(c, tr.ToastCullCleared)
	} else {
		a.toastCulling(c, tr.ToastCullRatingCleared)
	}
	return true
}

func (a *AppUI) buildCullingSubmenu(c *myui.Context, menu myui.MenuParts, paths []string) {
	if len(paths) == 0 {
		return
	}
	st := a.State
	tr := a.tr()
	primaryMark := st.CullingMark(paths[0])

	sub := ctxSubmenuRow(c, menu, iconFlagPick, tr.CullingSubmenu)
	menu.Submenu(sub, func(subPanel myui.Element) {
		subPanel.Width(216).Padding(ctxMenuPanelPad).Gap(1)
		a.styleAcrylicPopover(subPanel, ctxMenuPanelRadius)

		pickSC := a.scLabel(app.ShortcutCullPick)
		rejectSC := a.scLabel(app.ShortcutCullReject)
		clearSC := a.scLabel(app.ShortcutCullClear)
		if st.GalleryOpen {
			pickSC = "P"
			rejectSC = "X"
			clearSC = "U"
		}
		if ctxMenuItem(c, menu.Item(), iconFlagPick, tr.CullPick, pickSC, primaryMark.Flag == app.MarkPick, false).Clicked() {
			a.applyCullingFlag(c, paths, app.MarkPick)
		}
		if ctxMenuItem(c, menu.Item(), iconFlagReject, tr.CullReject, rejectSC, primaryMark.Flag == app.MarkReject, false).Clicked() {
			a.applyCullingFlag(c, paths, app.MarkReject)
		}
		if ctxMenuItem(c, menu.Item(), IconWinClose, tr.CullClear, clearSC, false, false).Clicked() {
			for _, p := range paths {
				st.ClearCullingMark(p)
			}
			a.toastCulling(c, tr.ToastCullCleared)
		}
		ctxMenuSep(c)
		rateIDs := [6]app.ShortcutID{
			app.ShortcutCullRate0,
			app.ShortcutCullRate1,
			app.ShortcutCullRate2,
			app.ShortcutCullRate3,
			app.ShortcutCullRate4,
			app.ShortcutCullRate5,
		}
		for stars := 5; stars >= 1; stars-- {
			stars := stars
			sc := a.scLabel(rateIDs[stars])
			if st.GalleryOpen {
				sc = strconv.Itoa(stars)
			}
			label := stringsRepeatStar(stars) + "  " + fmt.Sprintf(tr.CullRateStarsFmt, stars)
			if ctxMenuCheckItem(c, menu.RadioItem(int(primaryMark.Rating) == stars), label, sc, int(primaryMark.Rating) == stars).Clicked() {
				a.applyCullingRating(c, paths, stars)
			}
		}
		zeroSC := a.scLabel(app.ShortcutCullRate0)
		if st.GalleryOpen {
			zeroSC = "0"
		}
		if ctxMenuItem(c, menu.Item(), nil, tr.CullRateClear, zeroSC, false, false).Clicked() {
			a.applyCullingRating(c, paths, 0)
		}
	})
}

func stringsRepeatStar(n int) string {
	switch n {
	case 1:
		return "★"
	case 2:
		return "★★"
	case 3:
		return "★★★"
	case 4:
		return "★★★★"
	case 5:
		return "★★★★★"
	default:
		return ""
	}
}

func (a *AppUI) buildInlineCullingBadge(c *myui.Context, key string, mark app.CullingMark) {
	if mark.IsZero() {
		return
	}
	myui.Row(c.Key(key)).Gap(3).AlignItems(myui.Center).Shrink(0).PassThrough().Children(func() {
		if mark.Flag == app.MarkPick {
			myui.Box(c).Size(15, 15).Radius(4).Background(colorCullPickBg).Center().Shrink(0).Children(func() {
				myui.Icon(c, IconCheck).Size(9.5, 9.5).TextColor(myui.Hex("#FFFFFF"))
			})
		} else if mark.Flag == app.MarkReject {
			myui.Box(c).Size(15, 15).Radius(4).Background(colorCullRejectBg).Center().Shrink(0).Children(func() {
				myui.Icon(c, IconWinClose).Size(8.5, 8.5).TextColor(myui.Hex("#FFFFFF"))
			})
		}
		if mark.Rating > 0 {
			myui.Box(c).Height(15).Padding(0, 4).Radius(4).Background(colorCullPillBg).Center().Shrink(0).Children(func() {
				myui.Text(c, "★"+strconv.Itoa(int(mark.Rating))).
					FontSize(9.5).Font(FontMono).FontWeight(700).TextColor(colorCullStarFg).NoWrap()
			})
		}
	})
}
