package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/editor"
	"aicsiy/internal/i18n"
	"aicsiy/internal/platform"

	myui "github.com/egoist/mygo/ui"
)

type auditViolation struct {
	Lang     string
	Viewport string
	Screen   string
	Kind     string // TEXT_OVERFLOW, PAD_OVERFLOW, BOUNDS_OVERFLOW, OVERLAP, ZERO_OR_CLIPPED, PIXEL_BLEED
	Label    string
	Detail   string
}

func (v auditViolation) key() string {
	return fmt.Sprintf("%s|%s|%s|%s|%s", v.Lang, v.Viewport, v.Screen, v.Kind, v.Label)
}

func (v auditViolation) String() string {
	return fmt.Sprintf("[%s %s] %s :: %s %q — %s", v.Lang, v.Viewport, v.Screen, v.Kind, v.Label, v.Detail)
}

type textMeasureReq struct {
	text   string
	font   string
	size   float32
	weight int
}

type auditMeasureHarness struct {
	reqs      map[textMeasureReq][2]float32
	pending   []textMeasureReq
	postFrame func(*myui.Context)
}

func newAuditMeasureHarness() *auditMeasureHarness {
	return &auditMeasureHarness{reqs: make(map[textMeasureReq][2]float32, 256)}
}

func (h *auditMeasureHarness) wrap(view func(*myui.Context)) func(*myui.Context) {
	return func(c *myui.Context) {
		view(c)
		if h.postFrame != nil {
			fn := h.postFrame
			h.postFrame = nil
			fn(c)
		}
		if len(h.pending) == 0 {
			return
		}
		for _, r := range h.pending {
			w, ht := c.MeasureText(0, myui.Span{
				Text:   r.text,
				Font:   r.font,
				Size:   r.size,
				Weight: r.weight,
			})
			h.reqs[r] = [2]float32{w, ht}
		}
		h.pending = h.pending[:0]
	}
}

func (h *auditMeasureHarness) measureAll(tt *myui.Tester, reqs []textMeasureReq) {
	h.pending = h.pending[:0]
	seen := make(map[textMeasureReq]bool, len(reqs))
	for _, r := range reqs {
		if r.text == "" {
			continue
		}
		if _, ok := h.reqs[r]; ok || seen[r] {
			continue
		}
		seen[r] = true
		h.pending = append(h.pending, r)
	}
	if len(h.pending) > 0 {
		tt.Frame()
	}
}

func (h *auditMeasureHarness) widthOf(r textMeasureReq) (float32, bool) {
	sz, ok := h.reqs[r]
	return sz[0], ok
}

type controlTextSpec struct {
	size   float32
	weight int
	padX   float32
	font   string
	isSeg  bool
}

type auditCollector struct {
	langName string
	viewport string
	seen     map[string]bool
	list     []auditViolation
}

func newAuditCollector(langName, viewport string) *auditCollector {
	return &auditCollector{
		langName: langName,
		viewport: viewport,
		seen:     make(map[string]bool, 64),
	}
}

func (ac *auditCollector) add(screen, kind, label, detail string) {
	v := auditViolation{
		Lang:     ac.langName,
		Viewport: ac.viewport,
		Screen:   screen,
		Kind:     kind,
		Label:    label,
		Detail:   detail,
	}
	k := v.key()
	if ac.seen[k] {
		return
	}
	ac.seen[k] = true
	ac.list = append(ac.list, v)
}

func rectContainsApprox(outer, inner myui.Rect, tol float32) bool {
	return inner.X >= outer.X-tol &&
		inner.Y >= outer.Y-tol &&
		inner.X+inner.W <= outer.X+outer.W+tol &&
		inner.Y+inner.H <= outer.Y+outer.H+tol
}

func rectOverlap(a, b myui.Rect) (float32, float32) {
	ow := min(a.X+a.W, b.X+b.W) - max(a.X, b.X)
	oh := min(a.Y+a.H, b.Y+b.H) - max(a.Y, b.Y)
	return ow, oh
}

func isAuditInteractiveRole(r myui.Role) bool {
	switch r {
	case myui.RoleButton,
		myui.RoleTab,
		myui.RoleRadio,
		myui.RoleToggleButton,
		myui.RoleMenuItem,
		myui.RoleOption,
		myui.RoleCheckBox,
		myui.RoleSwitch,
		myui.RoleComboBox,
		myui.RolePopUpButton,
		myui.RoleTextField,
		myui.RoleSlider:
		return true
	}
	return false
}

// buildAriaOnlySkipSet lists accessible labels that describe icon-only buttons, tooltips,
// or compound aria-labels whose visible inside text is shorter than AccessInfo.Name.
func buildAriaOnlySkipSet(uiApp *AppUI, tr *i18n.Strings) map[string]bool {
	skip := map[string]bool{
		tr.WinMinimize: true,
		tr.WinMaximize: true,
		tr.WinClose:    true,
		tr.WinRestore:  true,
		"Straighten Dial": true,
		// Icon-only tooltips & shortcut-augmented accessible labels
		uiApp.tipSC(tr.NewWindowTip, app.ShortcutNewWindow):    true,
		uiApp.tipSC(tr.SettingsTip, app.ShortcutSettings):      true,
		uiApp.tipSC(tr.InspectorTip, app.ShortcutInspector):    true,
		uiApp.tipSC(tr.PrevImageTip, app.ShortcutPrevImage):    true,
		uiApp.tipSC(tr.NextImageTip, app.ShortcutNextImage):    true,
		uiApp.tipSC(tr.FilmstripTip, app.ShortcutFilmstrip):    true,
		uiApp.topPinTip(tr):                                    true,
		tr.NewWindowTip:                                        true,
		tr.SettingsTip:                                         true,
		tr.InspectorTip:                                        true,
		tr.PrevImageTip:                                        true,
		tr.NextImageTip:                                        true,
		tr.FilmstripTip:                                        true,
		tr.BackToHome:                                          true,
		tr.CompareSideBySideTip:                                true,
		tr.CompareSplitTip:                                     true,
		tr.CompareDiffHeatmapTip:                               true,
		tr.GPSOpenMapBtn:                                       true,
		tr.StepStartLabel + " -":                               true,
		tr.StepStartLabel + " +":                               true,
		tr.UIScaleDecreaseTip:                                  true,
		tr.UIScaleIncreaseTip:                                  true,
		tr.RotateCCW:                                           true,
		tr.RotateCW:                                            true,
		tr.FlipH:                                               true,
		tr.FlipV:                                               true,
		tr.SetLangTitle + ": " + tr.SetLangAuto:                true,
		tr.SetArchiveEncodingTitle + ": " + tr.SetLangAuto:     true,
		tr.SetLangTitle:                                        true,
		tr.SetArchiveEncodingTitle:                             true,
		tr.BatchConvertQualityLbl:                              true,
		tr.WatermarkOpacity:                                    true,
		tr.WatermarkPlaceholder:                                true,
		tr.SpotlightDimLabel:                                   true,
		tr.OpacityLabel:                                        true,
		tr.ScSearchHint:                                        true,
		tr.AboutRevealShort:                                    true,
		tr.AboutOpenDirShort:                                   true,
		tr.PixelInspectorTitle:                                 true,
		tr.EditTabAdjust:                                       true,
		tr.SetAutoHideChromeTitle:                              true,
		tr.SetMapProviderTitle:                                 true,
		tr.SetOpenTargetTitle:                                  true,
		tr.SetOpenViewTitle:                                    true,
		tr.SetDefZoomTitle:                                     true,
		tr.SetWheelTitle:                                       true,
		tr.SetAccentModeTitle:                                  true,
		tr.SetAlphaGridToneTitle:                               true,
		tr.SetUIScaleTitle:                                     true,
		tr.SetUIScaleCustomTitle:                               true,
		tr.SetArchiveQuotaTitle:                                true,
		tr.SetArchiveEngineTitle:                               true,
		tr.SetWinAssocTitle:                                    true,
		tr.SetShellThumbTitle:                                  true,
		tr.SetRAWEngineTitle:                                   true,
		tr.SetExportFmtTitle:                                   true,
		tr.SetJpegQualTitle:                                    true,
		tr.SetSlideshowSecTitle:                                true,
		tr.SetPreserveMetaTitle:                                true,
		tr.SetConfirmDelTitle:                                  true,
		tr.SetLowResourceModeTitle:                             true,
		tr.SetPinTitle:                                         true,
		tr.SetFilmstripTitle:                                   true,
		tr.SetMinimapTitle:                                     true,
		tr.SetFitNoUpscaleTitle:                                true,
		tr.SetLockZoomTitle:                                    true,
		tr.SetPixelTitle:                                       true,
		tr.SetColorMgmtTitle:                                   true,
		tr.SetLoopNavTitle:                                     true,
		tr.SetSlideshowShuffleTitle:                            true,
		tr.SetSlideshowPureCanvasTitle:                         true,
		tr.SetAlphaGridTitle:                                   true,
		tr.SetReduceTransTitle:                                 true,
		tr.SetIncContrastTitle:                                 true,
		tr.SetAccentColorTitle:                                 true,
		// Icon-only / shorter-drawn-text accessible labels verified in source:
		tr.HistModeParade:          true, // draws "P" inside 14.3px histogram header button
		tr.MenuStripMetadata:       true, // draws tr.StripPrivacyShort (audited separately)
		tr.MenuShowInFolder:        true, // icon-only 33x29 button in inspector.go:701
		tr.MenuShowArchiveInFolder: true, // icon-only 33x29 button in inspector.go:701
		tr.MenuCopyImage:           true, // icon button in qe-footer
	}
	for _, lang := range i18n.AllLangs() {
		skip[tr.SetLangTitle+": "+lang.DisplayName()] = true
	}
	for _, encLbl := range []string{
		tr.ArchiveEncAuto, tr.ArchiveEncUTF8, tr.ArchiveEncGB18030,
		tr.ArchiveEncShiftJIS, tr.ArchiveEncBig5, tr.ArchiveEncEUCKR, tr.ArchiveEncCP437,
	} {
		skip[tr.SetArchiveEncodingTitle+": "+encLbl] = true
	}
	for _, q := range []string{"70", "80", "90", "95", "100"} {
		skip[tr.BatchConvertQualityLbl+" "+q] = true // draws numeric q only
	}
	return skip
}

// buildSettingsSegSpecsForScreen maps exact settingsSegBar option labels for the active screen only.
func buildSettingsSegSpecsForScreen(screen string, tr *i18n.Strings, activeNames map[string]bool) map[string]controlTextSpec {
	type segItem struct {
		text string
		padX float32
	}
	var labels []segItem
	switch {
	case strings.HasPrefix(screen, "Settings:General"):
		labels = []segItem{
			{tr.OpenOptAsk, 8}, {tr.OpenOptReplace, 8}, {tr.OpenOptNewWin, 8},
			{"128M", 8}, {"256M", 8}, {"512M", 8},
		}
	case strings.HasPrefix(screen, "Settings:Appearance"):
		labels = []segItem{
			{tr.AccentOptSystem, 8}, {tr.AccentOptCustom, 8},
			{tr.AlphaToneDark, 8}, {tr.AlphaToneLight, 8},
			{tr.PhotoShadowOff, 8}, {tr.PhotoShadowSoft, 8}, {tr.PhotoShadowStandard, 8}, {tr.PhotoShadowStrong, 8},
		}
		for _, preset := range app.UIScalePresets {
			labels = append(labels, segItem{fmt.Sprintf("%d%%", preset), 6})
		}
	case strings.HasPrefix(screen, "Settings:Viewing"):
		labels = []segItem{
			{tr.OpenViewStandard, 8}, {tr.OpenViewPureCanvas, 8},
			{tr.DefZoomFit, 8}, {tr.DefZoomFitWidth, 8}, {tr.DefZoomActual, 8},
			{tr.WheelOptZoom, 8}, {tr.WheelOptNav, 8}, {tr.WheelOptPan, 8},
			{tr.MapProviderOSM, 8}, {tr.MapProviderGoogle, 8}, {tr.MapProviderAMap, 8},
		}
	case screen == "Modal:Wallpaper":
		labels = []segItem{
			{tr.WallpaperModeFill, 8}, {tr.WallpaperModeFit, 8}, {tr.WallpaperModeCenter, 8}, {tr.WallpaperModeStretch, 8},
		}
	default:
		return nil
	}
	out := make(map[string]controlTextSpec, len(labels))
	for _, item := range labels {
		if item.text == "" {
			continue
		}
		wt := 500
		if activeNames[item.text] {
			wt = 600
		}
		out[item.text] = controlTextSpec{
			size:   12,
			weight: wt,
			padX:   item.padX,
			isSeg:  true,
		}
	}
	return out
}

func isDynamicSkipLabel(s string) bool {
	if s == "" {
		return true
	}
	if strings.HasPrefix(s, "Thumb ") ||
		strings.HasPrefix(s, "Export Format ") ||
		strings.HasPrefix(s, "Frame ") ||
		strings.HasSuffix(s, " Shortcut") ||
		strings.HasSuffix(s, " Toggle") {
		return true
	}
	// Very long sentences / descriptions / tooltips with shortcut parens are excluded from
	// generic fallback width check; dedicated seg specs always run regardless.
	if strings.Contains(s, "\n") || len([]rune(s)) > 48 {
		return true
	}
	// Dropdown accessible names like "Language: Auto" combine title + value.
	if strings.Contains(s, ": ") {
		return true
	}
	return false
}

// checkSegTrackPixelBleed samples rendered RGBA pixels immediately outside the right edge
// of a segmented control track to catch real text glyphs bleeding past the border in tt.Image().
func checkSegTrackPixelBleed(img *image.RGBA, segRect, outerTrack, win myui.Rect) (bool, string) {
	if img == nil || segRect.W <= 0 || segRect.H <= 0 {
		return false, ""
	}
	b := img.Bounds()
	y0 := max(int(math.Round(float64(segRect.Y+6))), b.Min.Y)
	y1 := min(int(math.Round(float64(segRect.Y+segRect.H-6))), b.Max.Y)
	xStart := int(math.Round(float64(outerTrack.X + outerTrack.W + 3)))
	// Stay clear of window scrollbar / right card rim.
	xLimit := min(int(win.X+win.W)-24, b.Max.X)
	xEnd := min(xStart+26, xLimit)
	if xStart >= xEnd || y0 >= y1 {
		return false, ""
	}
	// Measure baseline card background luma just above the track right edge (avoiding scrollbar/card rim).
	refY := max(int(math.Round(float64(outerTrack.Y-4))), b.Min.Y)
	var bgSum float64
	var bgN int
	for x := xStart; x < xEnd; x++ {
		px := pixelNRGBA(img, x, refY)
		bgSum += 0.2126*float64(px.R) + 0.7152*float64(px.G) + 0.0722*float64(px.B)
		bgN++
	}
	bgLuma := 32.0
	if bgN > 0 {
		bgLuma = bgSum / float64(bgN)
	}
	brightCount := 0
	maxLuma := 0.0
	for y := y0; y < y1; y++ {
		for x := xStart; x < xEnd; x++ {
			px := pixelNRGBA(img, x, y)
			luma := 0.2126*float64(px.R) + 0.7152*float64(px.G) + 0.0722*float64(px.B)
			if luma > maxLuma {
				maxLuma = luma
			}
			// Ignore uniform subtle card border lines (check bright glyph contrast above card background).
			if luma > bgLuma+60 && luma > 110 {
				brightCount++
			}
		}
	}
	if brightCount >= 4 {
		return true, fmt.Sprintf("%d bright glyph pixels right of track edge x=%.1f (bgLuma=%.0f maxLuma=%.0f)", brightCount, outerTrack.X+outerTrack.W, bgLuma, maxLuma)
	}
	return false, ""
}

// findAccessBoxRect locates the real rendered container Box for a control label (e.g. a 28px-tall
// settingsSegBar segment Box rather than its inner 15px Text node or a 0-sized clipped label).
func findAccessBoxRect(items []myui.AccessInfo, label string, minH float32) (myui.AccessInfo, bool) {
	var best myui.AccessInfo
	found := false
	for _, info := range items {
		if info.Offscreen || strings.TrimSpace(info.Name) != label {
			continue
		}
		if info.Bounds.W <= 1 || info.Bounds.H < minH {
			continue
		}
		if !found || (isAuditInteractiveRole(info.Role) && !isAuditInteractiveRole(best.Role)) ||
			(info.Bounds.W > best.Bounds.W) {
			best = info
			found = true
		}
	}
	return best, found
}

func isAuditButtonLikeGroup(info myui.AccessInfo, skipSet map[string]bool) bool {
	if info.Role != myui.RoleGroup || info.Offscreen {
		return false
	}
	name := strings.TrimSpace(info.Name)
	if name == "" || skipSet[name] || isDynamicSkipLabel(name) {
		return false
	}
	// Custom clickable Box/Row controls in aicsiy typically have height 18..40px and lack Focusable,
	// so MyGo exposes them as RoleGroup instead of RoleButton.
	return info.Bounds.W > 1 && info.Bounds.H >= 18 && info.Bounds.H <= 40
}

func auditScreen(
	t *testing.T,
	tt *myui.Tester,
	mh *auditMeasureHarness,
	ac *auditCollector,
	uiApp *AppUI,
	tr *i18n.Strings,
	screen string,
	win myui.Rect,
	scope *myui.Rect,
	skipSet map[string]bool,
	exactSpecs map[string]controlTextSpec,
	required []string,
) int {
	t.Helper()
	items := tt.AccessAll()

	// Collect all measurement requests first so we only trigger at most 1 extra Frame() per screen.
	reqs := make([]textMeasureReq, 0, len(items))
	type itemEntry struct {
		info myui.AccessInfo
		req  textMeasureReq
		spec controlTextSpec
		has  bool
		ctrl bool
	}
	entries := make([]itemEntry, 0, len(items))

	for _, info := range items {
		r := info.Bounds
		if scope != nil && !rectContainsApprox(*scope, r, 4.0) {
			continue
		}
		if info.Offscreen {
			continue
		}
		ctrl := isAuditInteractiveRole(info.Role) || isAuditButtonLikeGroup(info, skipSet)
		en := itemEntry{info: info, ctrl: ctrl}
		name := strings.TrimSpace(info.Name)
		if name != "" {
			if sp, ok := exactSpecs[name]; ok && info.Bounds.H >= 24 && !info.Offscreen {
				en.spec = sp
				en.req = textMeasureReq{text: name, font: sp.font, size: sp.size, weight: sp.weight}
				en.has = true
				reqs = append(reqs, en.req)
			} else if !skipSet[name] && !isDynamicSkipLabel(name) {
				// Skip RoleTextField (Name is its aria label/placeholder, not drawn text value),
				// multi-line wrapped prose, and icon-only/long tooltip names.
				singleLine := info.Bounds.H <= 40 && info.Role != myui.RoleTextField && (info.Role != myui.RoleText || info.Bounds.H <= 24)
				if singleLine && (ctrl || info.Role == myui.RoleText || info.Role == myui.RoleHeading) {
					if info.Role == myui.RoleText || info.Role == myui.RoleHeading || !strings.Contains(name, " (") {
						en.spec = controlTextSpec{size: 11, weight: 500, padX: 0}
						en.req = textMeasureReq{text: name, size: 11, weight: 500}
						en.has = true
						reqs = append(reqs, en.req)
					}
				}
			}
		}
		entries = append(entries, en)
	}

	mh.measureAll(tt, reqs)

	// (c) Required visible controls check
	for _, want := range required {
		if want == "" {
			continue
		}
		r, ok := tt.Find(want)
		if !ok {
			ac.add(screen, "ZERO_OR_CLIPPED", want, "required element missing from frame")
			continue
		}
		if r.W <= 1.0 || r.H <= 1.0 {
			ac.add(screen, "ZERO_OR_CLIPPED", want, fmt.Sprintf("collapsed bounds %+v", r))
		}
	}

	// Collect visible RoleScroll containers so partially scrolled children clipped by their scroll
	// viewport are not falsely flagged as overlapping sibling docked footers/headers.
	var scrollRects []myui.Rect
	for _, info := range items {
		if info.Role == myui.RoleScroll && !info.Offscreen && info.Bounds.W > 1 && info.Bounds.H > 1 {
			scrollRects = append(scrollRects, info.Bounds)
		}
	}
	enclosingScroll := func(r myui.Rect) (myui.Rect, bool) {
		var best myui.Rect
		found := false
		for _, sr := range scrollRects {
			// Match horizontally contained elements that intersect sr vertically (MyGo emits
			// unclipped child Bounds when a row is partially scrolled past a sticky footer).
			if r.X >= sr.X-2 && r.X+r.W <= sr.X+sr.W+2 && r.Y < sr.Y+sr.H && r.Y+r.H > sr.Y {
				if !found || sr.W*sr.H < best.W*best.H {
					best = sr
					found = true
				}
			}
		}
		return best, found
	}
	clipToRect := func(a, b myui.Rect) (myui.Rect, bool) {
		x0 := max(a.X, b.X)
		y0 := max(a.Y, b.Y)
		x1 := min(a.X+a.W, b.X+b.W)
		y1 := min(a.Y+a.H, b.Y+b.H)
		if x1 <= x0 || y1 <= y0 {
			return myui.Rect{}, false
		}
		return myui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, true
	}

	// (a) Text intrinsic width vs rendered container width, (a) Bounds overflow, (c) Zero/clipped
	const tol = float32(1.0)
	checkBounds := win
	if scope != nil {
		checkBounds = *scope
	}
	interactives := make([]myui.AccessInfo, 0, len(entries))
	measuredCount := 0
	for _, en := range entries {
		info := en.info
		r := info.Bounds
		name := strings.TrimSpace(info.Name)

		if en.ctrl {
			if r.W <= 1.0 || r.H <= 1.0 {
				ac.add(screen, "ZERO_OR_CLIPPED", name, fmt.Sprintf("role=%v bounds=%+v", info.Role, r))
				continue
			}
			// Skip clipped edge slivers inside scroll viewports from overlap checks, but flag if named button is tiny.
			if r.H >= 14 && r.W < 12 && name != "" && len([]rune(name)) >= 2 && !skipSet[name] && !isDynamicSkipLabel(name) {
				ac.add(screen, "ZERO_OR_CLIPPED", name, fmt.Sprintf("narrow control w=%.1f h=%.1f", r.W, r.H))
			}
			if r.X < checkBounds.X-tol || r.Y < checkBounds.Y-tol ||
				r.X+r.W > checkBounds.X+checkBounds.W+tol || r.Y+r.H > checkBounds.Y+checkBounds.H+tol {
				horizOut := r.X < checkBounds.X-tol || r.X+r.W > checkBounds.X+checkBounds.W+tol
				if horizOut {
					ac.add(screen, "BOUNDS_OVERFLOW", name,
						fmt.Sprintf("x=%.1f..%.1f exceeds bounds %.1f..%.1f", r.X, r.X+r.W, checkBounds.X, checkBounds.X+checkBounds.W))
				}
			}
			interactives = append(interactives, info)
		}

		// MeasureText overflow check
		if en.has && r.W > 1.0 && r.H > 1.0 {
			tw, ok := mh.widthOf(en.req)
			if !ok {
				continue
			}
			measuredCount++
			if en.spec.isSeg {
				if tw > r.W+tol {
					ac.add(screen, "TEXT_OVERFLOW", name,
						fmt.Sprintf("textW=%.1fpx > segW=%.1fpx (overflow=+%.1fpx, font=%.0fpx w%d, role=%v)",
							tw, r.W, tw-r.W, en.spec.size, en.spec.weight, info.Role))
				} else if tw > r.W-2*en.spec.padX+tol {
					ac.add(screen, "PAD_OVERFLOW", name,
						fmt.Sprintf("textW=%.1fpx > innerW=%.1fpx (segW=%.1fpx padX=%.0fpx, excess=+%.1fpx, font=%.0fpx w%d, role=%v)",
							tw, r.W-2*en.spec.padX, r.W, en.spec.padX, tw-(r.W-2*en.spec.padX), en.spec.size, en.spec.weight, info.Role))
				}
			} else if tw > r.W+tol && r.H <= 40 {
				// Skip square icon-only buttons (<=34px tall/wide, |W-H|<=2) whose Label is a tooltip/aria-name
				// rather than rendered text inside the box.
				isSquareIconBtn := r.W <= 34 && r.H <= 34 && math.Abs(float64(r.W-r.H)) <= 2.5
				if en.ctrl && !isSquareIconBtn && !strings.Contains(name, ".png") && !strings.Contains(name, ".jpg") {
					ac.add(screen, "TEXT_OVERFLOW", name,
						fmt.Sprintf("textW=%.1fpx > boxW=%.1fpx (overflow=+%.1fpx, conservative font=%.0fpx w%d, role=%v)",
							tw, r.W, tw-r.W, en.spec.size, en.spec.weight, info.Role))
				}
			}
		}
	}

	// (b) Sibling interactive horizontal/vertical overlap on the same row
	for i := 0; i < len(interactives); i++ {
		a := interactives[i]
		for j := i + 1; j < len(interactives); j++ {
			b := interactives[j]
			if a.Bounds == b.Bounds {
				continue
			}
			// Ignore parent/child containment (e.g., slider inside card, button inside clickable row).
			if rectContainsApprox(a.Bounds, b.Bounds, 1.5) || rectContainsApprox(b.Bounds, a.Bounds, 1.5) {
				continue
			}
			// Clip each control to its enclosing RoleScroll viewport (if any) so elements scrolled
			// behind a sticky header/footer are not falsely flagged as overlapping that footer.
			ar, br := a.Bounds, b.Bounds
			if sr, ok := enclosingScroll(ar); ok && !rectContainsApprox(sr, br, 2.0) {
				if clipped, vis := clipToRect(ar, sr); vis {
					ar = clipped
				} else {
					continue
				}
			}
			if sr, ok := enclosingScroll(br); ok && !rectContainsApprox(sr, ar, 2.0) {
				if clipped, vis := clipToRect(br, sr); vis {
					br = clipped
				} else {
					continue
				}
			}
			ow, oh := rectOverlap(ar, br)
			if ow > tol && oh > tol {
				pairLabel := fmt.Sprintf("%s <-> %s", strings.TrimSpace(a.Name), strings.TrimSpace(b.Name))
				ac.add(screen, "OVERLAP", pairLabel,
					fmt.Sprintf("ow=%.1f oh=%.1f A=%+v(%v) B=%+v(%v)", ow, oh, ar, a.Role, br, b.Role))
			}
		}
	}
	return measuredCount
}

func auditSettingsSegBarDirect(
	t *testing.T,
	tt *myui.Tester,
	mh *auditMeasureHarness,
	ac *auditCollector,
	screen string,
	labels []string,
	activeLabel string,
	padX float32,
	trackPad float32,
	win myui.Rect,
	checkPixelBleed bool,
) bool {
	t.Helper()
	items := tt.AccessAll()
	type segMatch struct {
		label string
		rect  myui.Rect
		req   textMeasureReq
	}
	var matches []segMatch
	var reqs []textMeasureReq
	for _, lbl := range labels {
		if lbl == "" {
			continue
		}
		info, ok := findAccessBoxRect(items, lbl, 24)
		if !ok {
			continue
		}
		wt := 500
		if lbl == activeLabel {
			wt = 600
		}
		req := textMeasureReq{text: lbl, size: 12, weight: wt}
		matches = append(matches, segMatch{label: lbl, rect: info.Bounds, req: req})
		reqs = append(reqs, req)
	}
	if len(matches) == 0 {
		return false
	}
	mh.measureAll(tt, reqs)

	// Compute enclosing track rect across all visible option boxes found.
	minX, minY := matches[0].rect.X, matches[0].rect.Y
	maxX, maxY := matches[0].rect.X+matches[0].rect.W, matches[0].rect.Y+matches[0].rect.H
	for _, m := range matches[1:] {
		minX = min(minX, m.rect.X)
		minY = min(minY, m.rect.Y)
		maxX = max(maxX, m.rect.X+m.rect.W)
		maxY = max(maxY, m.rect.Y+m.rect.H)
	}
	track := myui.Rect{
		X: minX - trackPad,
		Y: minY - trackPad,
		W: (maxX - minX) + 2*trackPad,
		H: (maxY - minY) + 2*trackPad,
	}
	if track.X+track.W > win.X+win.W+1.0 || track.X < win.X-1.0 {
		ac.add(screen, "BOUNDS_OVERFLOW", strings.Join(labels, "/"),
			fmt.Sprintf("segTrack x=%.1f..%.1f exceeds window %.1f..%.1f", track.X, track.X+track.W, win.X, win.X+win.W))
	}

	// Track-specific text width & pixel bleed check
	for _, m := range matches {
		tw, ok := mh.widthOf(m.req)
		if !ok {
			continue
		}
		if tw > m.rect.W+1.0 {
			ac.add(screen, "TEXT_OVERFLOW", m.label,
				fmt.Sprintf("textW=%.1fpx > segW=%.1fpx (overflow=+%.1fpx, font=12px w%d)",
					tw, m.rect.W, tw-m.rect.W, m.req.weight))
		} else if tw > m.rect.W-2*padX+1.0 {
			ac.add(screen, "PAD_OVERFLOW", m.label,
				fmt.Sprintf("textW=%.1fpx > innerW=%.1fpx (segW=%.1fpx padX=%.0fpx, excess=+%.1fpx, font=12px w%d)",
					tw, m.rect.W-2*padX, m.rect.W, padX, tw-(m.rect.W-2*padX), m.req.weight))
		}
	}
	if checkPixelBleed && len(matches) > 0 {
		last := matches[len(matches)-1].rect
		if leaked, detail := checkSegTrackPixelBleed(tt.Image(), last, track, win); leaked {
			ac.add(screen, "PIXEL_BLEED", matches[len(matches)-1].label, detail)
		}
	}
	return len(matches) == len(labels)
}

func settleAudit(tt *myui.Tester) {
	tt.Frame()
	tt.Advance(240 * time.Millisecond)
	tt.Frame()
}

func TestI18nLayoutAudit(t *testing.T) {
	t.Setenv("AICSIY_LOOK", "windows")

	dir := t.TempDir()
	gpsPath := filepath.Join(dir, "audit_gps_photo.jpg")
	jpgBytes, _ := buildTestJPEGWithEXIFGPSAndICC(t, 640, 480, 35.6895, 139.6917, 42.5)
	if err := os.WriteFile(gpsPath, jpgBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	pngPath2 := filepath.Join(dir, "audit_second_frame.png")
	writeTestPNG(t, pngPath2, 600, 820, color.RGBA{R: 52, G: 98, B: 144, A: 255})
	pngPath3 := filepath.Join(dir, "audit_third_frame.png")
	writeTestPNG(t, pngPath3, 820, 540, color.RGBA{R: 196, G: 112, B: 48, A: 255})
	paths := []string{gpsPath, pngPath2, pngPath3}

	langs := []struct {
		name string
		lang i18n.Lang
	}{
		{"zh-Hans", i18n.LangZH},
		{"zh-Hant", i18n.LangZHTW},
		{"en", i18n.LangEN},
		{"ja", i18n.LangJA},
	}
	viewports := []struct {
		name string
		w, h int
	}{
		{"1280x800", 1280, 800},
		{"640x480", 640, 480},
	}

	var allViolations []auditViolation
	var gpsAMapReproduced bool

	for _, vp := range viewports {
		for _, loc := range langs {
			t.Run(vp.name+"/"+loc.name, func(t *testing.T) {
				host := &wallpaperTestHost{
					monitors: []platform.DisplayMonitor{
						{
							Index:      1,
							Width:      1920,
							Height:     1080,
							WorkLeft:   0,
							WorkTop:    0,
							WorkRight:  1920,
							WorkBottom: 1040,
							Primary:    true,
							Current:    true,
						},
					},
				}
				st := app.NewState(host)
				st.Lang = loc.lang
				st.SetThemeMode(app.ThemeDark)
				st.Settings.ReduceTransparency = true
				st.Settings.ShowFilmstrip = true
				st.Settings.ShowMinimap = true
				st.Settings.ShowAlphaGrid = true
				st.Settings.MapProvider = "amap"

				uiApp := NewAppUI(st)
				t.Cleanup(func() {
					uiApp.ReleaseResources()
					st.Cache.Clear()
				})

				mh := newAuditMeasureHarness()
				tt := myui.NewTester(mh.wrap(uiApp.View), vp.w, vp.h)
				tt.SetDark(true)
				win := myui.Rect{W: float32(vp.w), H: float32(vp.h)}
				tr := uiApp.tr()
				skipSet := buildAriaOnlySkipSet(uiApp, tr)
				activeSegNames := map[string]bool{
					tr.MapProviderAMap: true,
					tr.OpenOptAsk:      true,
				}
				specsFor := func(screen string) map[string]controlTextSpec {
					return buildSettingsSegSpecsForScreen(screen, tr, activeSegNames)
				}
				ac := newAuditCollector(loc.name, vp.name)
				totalMeasured := 0
				audit := func(screen string, required ...string) {
					totalMeasured += auditScreen(t, tt, mh, ac, uiApp, tr, screen, win, nil, skipSet, specsFor(screen), required)
				}

				// Scroll in the right padding. A slider under the pointer consumes
				// wheel events when font metrics or wrapped labels move it into view.
				scrollX, scrollY := win.W-24, win.H*0.55
				scrollSettings := func(dy float32) {
					tt.Scroll(scrollX, scrollY, 0, dy)
					settleAudit(tt)
				}
				resetSettingsScroll := func() {
					// In MyGo headless Tester, negative DY scrolls UP to the top of Scroll containers;
					// positive DY scrolls DOWN (matching settings_hig_test.go).
					for range 6 {
						tt.Scroll(scrollX, scrollY, 0, -2000)
					}
					settleAudit(tt)
				}

				// 1. Viewer Empty
				settleAudit(tt)
				audit("Viewer:Empty", "aicsiy")

				// Also audit named pill/segmented rows with exact font size/weight/padding (e.g. QuickEdit crop grid,
	// Annotate contextual inspector bars, Save modal frame/watermark chips, Inspector privacy pill).
	auditPillBar := func(screen string, labels []string, fontSize float32, weight int, padX float32, minH float32) bool {
		items := tt.AccessAll()
		type match struct {
			lbl  string
			rect myui.Rect
			req  textMeasureReq
		}
		var ms []match
		var reqs []textMeasureReq
		for _, lbl := range labels {
			if lbl == "" {
				continue
			}
			info, ok := findAccessBoxRect(items, lbl, minH)
			if !ok {
				continue
			}
			req := textMeasureReq{text: lbl, size: fontSize, weight: weight}
			ms = append(ms, match{lbl, info.Bounds, req})
			reqs = append(reqs, req)
		}
		if len(ms) == 0 {
			return false
		}
		mh.measureAll(tt, reqs)
		for _, m := range ms {
			tw, ok := mh.widthOf(m.req)
			if !ok {
				continue
			}
			if tw > m.rect.W+1.0 {
				ac.add(screen, "TEXT_OVERFLOW", m.lbl,
					fmt.Sprintf("textW=%.1fpx > pillW=%.1fpx (overflow=+%.1fpx, font=%.1fpx w%d)",
						tw, m.rect.W, tw-m.rect.W, fontSize, weight))
			} else if padX > 0 && tw > m.rect.W-2*padX+1.0 {
				ac.add(screen, "PAD_OVERFLOW", m.lbl,
					fmt.Sprintf("textW=%.1fpx > innerW=%.1fpx (pillW=%.1fpx padX=%.0fpx, excess=+%.1fpx, font=%.1fpx w%d)",
						tw, m.rect.W-2*padX, m.rect.W, padX, tw-(m.rect.W-2*padX), fontSize, weight))
			}
		}
		return len(ms) == len(labels)
	}

	// auditLabelOnly checks rendered text width of a control whose accessible Label differs from drawn text.
	auditLabelOnly := func(screen, accessLabel, drawnText string, fontSize float32, weight int, padX float32, iconReserve float32) {
		items := tt.AccessAll()
		info, ok := findAccessBoxRect(items, accessLabel, 14)
		if !ok {
			return
		}
		req := textMeasureReq{text: drawnText, size: fontSize, weight: weight}
		mh.measureAll(tt, []textMeasureReq{req})
		tw, ok := mh.widthOf(req)
		if !ok {
			return
		}
		avail := info.Bounds.W - 2*padX - iconReserve
		if tw > avail+1.0 {
			ac.add(screen, "TEXT_OVERFLOW", drawnText,
				fmt.Sprintf("textW=%.1fpx > avail=%.1fpx (boxW=%.1fpx icon=%.0fpx padX=%.0fpx, overflow=+%.1fpx, font=%.1fpx w%d)",
					tw, avail, info.Bounds.W, iconReserve, padX, tw-avail, fontSize, weight))
		}
	}

	// Helper to audit ONLY the items of an open floating popover/dropdown menu (ignoring background controls).
	auditPopoverItems := func(screen string, labels []string, fontSize float32, weight int, padX float32) {
		items := tt.AccessAll()
		type optRect struct {
			lbl  string
			rect myui.Rect
			req  textMeasureReq
		}
		var opts []optRect
		var reqs []textMeasureReq
		for _, lbl := range labels {
			info, ok := findAccessBoxRect(items, lbl, 18)
			if !ok {
				ac.add(screen, "ZERO_OR_CLIPPED", lbl, "popover option missing or offscreen")
				continue
			}
			req := textMeasureReq{text: lbl, size: fontSize, weight: weight}
			opts = append(opts, optRect{lbl, info.Bounds, req})
			reqs = append(reqs, req)
		}
		mh.measureAll(tt, reqs)
		for i, o := range opts {
			if o.rect.X < win.X-1.0 || o.rect.X+o.rect.W > win.X+win.W+1.0 ||
				o.rect.Y < win.Y-1.0 || o.rect.Y+o.rect.H > win.Y+win.H+1.0 {
				ac.add(screen, "BOUNDS_OVERFLOW", o.lbl,
					fmt.Sprintf("popover option %+v exceeds window %+v", o.rect, win))
			}
			if tw, ok := mh.widthOf(o.req); ok && tw > o.rect.W-2*padX+1.0 {
				ac.add(screen, "TEXT_OVERFLOW", o.lbl,
					fmt.Sprintf("textW=%.1fpx > avail=%.1fpx (optW=%.1fpx padX=%.0fpx, font=%.2gpx w%d)",
						tw, o.rect.W-2*padX, o.rect.W, padX, fontSize, weight))
			}
			for j := i + 1; j < len(opts); j++ {
				if ow, oh := rectOverlap(o.rect, opts[j].rect); ow > 1.0 && oh > 1.0 {
					ac.add(screen, "OVERLAP", o.lbl+" <-> "+opts[j].lbl,
						fmt.Sprintf("ow=%.1f oh=%.1f A=%+v B=%+v", ow, oh, o.rect, opts[j].rect))
				}
			}
		}
	}

				// Open images & wait for metadata/histogram readiness
				if !st.OpenPaths(paths) {
					t.Fatal("open paths failed")
				}
				waitReady(t, st)
				st.Viewport.Fit()
				settleAudit(tt)

				// 2. Viewer with image + topbar + bottom bar + filmstrip
				audit("Viewer:Image", tr.ModeGallery, tr.Edit)

				// 3. Zoom Popover
				pct := st.Viewport.Percent(st.StageW, win.H, 640, 480, st.ActiveInsets())
				if err := tt.Click(fmt.Sprintf("%d%%", pct)); err == nil {
					settleAudit(tt)
					audit("Popover:Zoom")
					tt.Key(0, myui.KeyEscape)
					settleAudit(tt)
				}

				// 4. Context Menu
				tt.RightClickAt(win.W*0.4, win.H*0.5)
				settleAudit(tt)
				if uiApp.ctxMenuOpen {
					audit("Menu:Context")
					tt.Key(0, myui.KeyEscape)
					settleAudit(tt)
				}

				// 5. Inspector with EXIF / GPS / Histogram / Palette
				st.SidebarOpen = true
				deadline := time.Now().Add(2 * time.Second)
				for time.Now().Before(deadline) {
					tt.Advance(40 * time.Millisecond)
					tt.Frame()
					if tt.HasText("Sony ILCE-7M4") && tt.HasText("42.5 m") {
						break
					}
					time.Sleep(10 * time.Millisecond)
				}
				settleAudit(tt)
				audit("Inspector:Top", tr.HistogramHeading)
				auditLabelOnly("Inspector:Top", tr.MenuStripMetadata, tr.StripPrivacyShort, 10, 500, 6, 15.5)
				// Scroll Inspector down to cover EXIF / GPS / Palette
				inspX := win.W - responsiveDrawerWidth(win.W)*0.5
				tt.Scroll(inspX, win.H*0.6, 0, 600)
				settleAudit(tt)
				audit("Inspector:Scrolled")
				st.SidebarOpen = false
				settleAudit(tt)

				// 6. QuickEdit: Adjust, Crop (incl. composition grid bar), Annotate (all contextual tools!)
				st.SetEditTab(app.EditTabAdjust)
				settleAudit(tt)
				audit("QuickEdit:Adjust", tr.AutoEnhanceBtn, tr.PasteRecipeBtn)
				st.SetEditTab(app.EditTabCrop)
				settleAudit(tt)
				audit("QuickEdit:Crop", tr.ApplyCropBtn)
				gridFont := float32(10.5)
				if responsiveDrawerWidth(win.W) >= 272 && len(tr.GridThirds) > 0 && tr.GridThirds[0] < 0x80 {
					gridFont = 9.75
				}
				gridLabels := []string{tr.GridThirds, tr.GridGolden, tr.GridSpiral, tr.GridDiag, tr.GridCenter, tr.GridNone}
				if !auditPillBar("QuickEdit:Crop", gridLabels, gridFont, 500, 2, 20) {
					tt.Scroll(win.W-responsiveDrawerWidth(win.W)*0.5, win.H*0.5, 0, 500)
					settleAudit(tt)
					auditPillBar("QuickEdit:Crop:Scrolled", gridLabels, gridFont, 500, 2, 20)
				}
				st.SetEditTab(app.EditTabAnnotate)
				settleAudit(tt)
				audit("QuickEdit:Annotate", tr.ToolSelect, tr.ToolArrow, tr.ToolText)
				for _, tc := range []struct {
					name   string
					tool   editor.AnnotateKind
					check  func()
				}{
					{"QuickEdit:Annotate:Rect", editor.AnnotateRect, func() {
						auditPillBar("QuickEdit:Annotate:Rect", []string{tr.FillOutline, tr.FillSoft, tr.FillSolid}, 11, 500, 2, 20)
					}},
					{"QuickEdit:Annotate:Mosaic", editor.AnnotateMosaic, func() {
						auditPillBar("QuickEdit:Annotate:Mosaic", []string{tr.MosaicShapeRect, tr.MosaicShapeEllipse, tr.MosaicShapeBrush}, 11, 500, 2, 20)
						auditPillBar("QuickEdit:Annotate:Mosaic", []string{tr.MosaicModePixel, tr.MosaicModeBlur, tr.MosaicModeCrystal}, 10.5, 500, 2, 20)
					}},
					{"QuickEdit:Annotate:Spotlight", editor.AnnotateSpotlight, func() {
						auditPillBar("QuickEdit:Annotate:Spotlight", []string{tr.SpotlightShapeRect, tr.SpotlightShapeEllipse}, 11, 500, 2, 20)
					}},
					{"QuickEdit:Annotate:Eraser", editor.AnnotateEraser, func() {
						auditPillBar("QuickEdit:Annotate:Eraser", []string{tr.EraserModePartial, tr.EraserModeObject}, 11, 500, 2, 20)
					}},
					{"QuickEdit:Annotate:Text", editor.AnnotateText, func() {
						auditPillBar("QuickEdit:Annotate:Text", []string{tr.StylePlain, tr.StyleBadge, tr.StyleSolid, tr.StyleOutline, tr.StyleHighlight}, 10.5, 500, 2, 20)
					}},
				} {
					uiApp.annotateUI.Tool = tc.tool
					settleAudit(tt)
					audit(tc.name)
					tc.check()
				}
				uiApp.annotateUI.Tool = editor.AnnotateSelect
				st.ExitQuickEdit()
				settleAudit(tt)

				// 7. Gallery
				st.GalleryOpen = true
				settleAudit(tt)
				audit("Gallery")
				st.GalleryOpen = false
				settleAudit(tt)

				// 8. Compare: Side-by-Side, Split, Diff
				st.EnterCompare()
				for _, cm := range []struct {
					name   string
					layout app.CompareLayout
				}{
					{"Compare:SideBySide", app.CompareSideBySide},
					{"Compare:Split", app.CompareSplit},
					{"Compare:Diff", app.CompareDiffHeatmap},
				} {
					st.SetCompareLayout(cm.layout)
					settleAudit(tt)
					audit(cm.name)
				}
				st.ExitCompare(true)
				settleAudit(tt)

				// 9. Settings: All 6 tabs + scrolled stops + open dropdowns
				st.SettingsOpen = true
				for _, tab := range []struct {
					name string
					cat  app.SettingsCat
				}{
					{"Settings:General", app.SettingsGeneral},
					{"Settings:Appearance", app.SettingsAppearance},
					{"Settings:Viewing", app.SettingsViewing},
					{"Settings:Export", app.SettingsExport},
					{"Settings:Shortcuts", app.SettingsShortcuts},
					{"Settings:About", app.SettingsAbout},
				} {
					st.SettingsCat = tab.cat
					settleAudit(tt)
					resetSettingsScroll()
					audit(tab.name+":Top", tr.CatGeneral, tr.CatAppearance, tr.CatViewing, tr.CatExport, tr.CatShortcuts, tr.CatAbout)

					// Track which segmented bars were actually seen at least once across Top+Scroll stops.
					seenSegs := map[string]bool{}
					recordSeg := func(key string, ok bool) {
						if ok {
							seenSegs[key] = true
						}
					}
					checkTabSegs := func(suffix string) {
						switch tab.cat {
						case app.SettingsGeneral:
							recordSeg("open-target", auditSettingsSegBarDirect(t, tt, mh, ac, tab.name+suffix,
								[]string{tr.OpenOptAsk, tr.OpenOptReplace, tr.OpenOptNewWin}, tr.OpenOptAsk, 8, settingsSegTrackPad, win, false))
							recordSeg("arc-quota", auditSettingsSegBarDirect(t, tt, mh, ac, tab.name+suffix,
								[]string{"128M", "256M", "512M"}, "256M", 8, settingsSegTrackPad, win, false))
						case app.SettingsAppearance:
							recordSeg("accent-mode", auditSettingsSegBarDirect(t, tt, mh, ac, tab.name+suffix,
								[]string{tr.AccentOptSystem, tr.AccentOptCustom}, tr.AccentOptSystem, 8, settingsSegTrackPad, win, false))
							recordSeg("alpha-tone", auditSettingsSegBarDirect(t, tt, mh, ac, tab.name+suffix,
								[]string{tr.AlphaToneDark, tr.AlphaToneLight}, tr.AlphaToneDark, 8, settingsSegTrackPad, win, false))
							uiScaleLabels := make([]string, len(app.UIScalePresets))
							for i, p := range app.UIScalePresets {
								uiScaleLabels[i] = fmt.Sprintf("%d%%", p)
							}
							recordSeg("ui-scale", auditSettingsSegBarDirect(t, tt, mh, ac, tab.name+suffix,
								uiScaleLabels, "100%", 6, settingsSegTrackPad, win, false))
							recordSeg("photo-shadow", auditSettingsSegBarDirect(t, tt, mh, ac, tab.name+suffix,
								[]string{tr.PhotoShadowOff, tr.PhotoShadowSoft, tr.PhotoShadowStandard, tr.PhotoShadowStrong}, tr.PhotoShadowStandard, 8, settingsSegTrackPad, win, false))
						case app.SettingsViewing:
							recordSeg("open-view", auditSettingsSegBarDirect(t, tt, mh, ac, tab.name+suffix,
								[]string{tr.OpenViewStandard, tr.OpenViewPureCanvas}, tr.OpenViewStandard, 8, settingsSegTrackPad, win, false))
							recordSeg("def-zoom", auditSettingsSegBarDirect(t, tt, mh, ac, tab.name+suffix,
								[]string{tr.DefZoomFit, tr.DefZoomFitWidth, tr.DefZoomActual}, tr.DefZoomFit, 8, settingsSegTrackPad, win, false))
							recordSeg("wheel", auditSettingsSegBarDirect(t, tt, mh, ac, tab.name+suffix,
								[]string{tr.WheelOptZoom, tr.WheelOptNav, tr.WheelOptPan}, tr.WheelOptZoom, 8, settingsSegTrackPad, win, false))
							okMap := auditSettingsSegBarDirect(t, tt, mh, ac, tab.name+suffix,
								[]string{tr.MapProviderOSM, tr.MapProviderGoogle, tr.MapProviderAMap}, tr.MapProviderAMap, 8, settingsSegTrackPad, win, true)
							if okMap && !seenSegs["map-provider"] {
								items := tt.AccessAll()
								var parts []string
								for _, lbl := range []string{tr.MapProviderOSM, tr.MapProviderGoogle, tr.MapProviderAMap} {
									if info, ok := findAccessBoxRect(items, lbl, 24); ok {
										req := textMeasureReq{text: lbl, size: 12, weight: 600}
										mh.measureAll(tt, []textMeasureReq{req})
										tw, _ := mh.widthOf(req)
										parts = append(parts, fmt.Sprintf("%q:text=%.1f/seg=%.1f@x=%.1f", lbl, tw, info.Bounds.W, info.Bounds.X))
									}
								}
								t.Logf("[map-provider %s %s %s] %s", loc.name, vp.name, suffix, strings.Join(parts, " | "))
							}
							recordSeg("map-provider", okMap)
						}
					}
					checkTabSegs(":Top")

					// Scroll down in steps to inspect every lower card (e.g. GPS Map Provider in Viewing!).
					for step := 1; step <= 8; step++ {
						scrollSettings(240)
						sfx := fmt.Sprintf(":Scroll%d", step)
						audit(tab.name + sfx)
						checkTabSegs(sfx)
					}
					var wantSegs []string
					switch tab.cat {
					case app.SettingsGeneral:
						wantSegs = []string{"open-target", "arc-quota"}
					case app.SettingsAppearance:
						wantSegs = []string{"accent-mode", "alpha-tone", "ui-scale", "photo-shadow"}
					case app.SettingsViewing:
						wantSegs = []string{"open-view", "def-zoom", "wheel", "map-provider"}
					}
					for _, key := range wantSegs {
						if !seenSegs[key] {
							ac.add(tab.name, "ZERO_OR_CLIPPED", key, "segmented bar never became visible across Top+Scroll1..8")
						}
					}

					// Open Language dropdown & Archive Encoding dropdown in General
					if tab.cat == app.SettingsGeneral {
						resetSettingsScroll()
						if err := tt.Click(tr.SetLangTitle + ": " + tr.SetLangAuto); err != nil {
							ac.add("Settings:LangDropdownOpen", "ZERO_OR_CLIPPED", "set-lang-btn", fmt.Sprintf("open failed: %v", err))
						} else {
							settleAudit(tt)
							langOpts := []string{tr.SetLangAuto}
							for _, l := range i18n.AllLangs() {
								langOpts = append(langOpts, l.DisplayName())
							}
							auditPopoverItems("Settings:LangDropdownOpen", langOpts, 12.5, 500, 10)
							tt.Key(0, myui.KeyEscape)
							settleAudit(tt)
						}
						for range 6 {
							scrollSettings(240)
						}
						if err := tt.Click(tr.SetArchiveEncodingTitle + ": " + tr.ArchiveEncAuto); err != nil {
							ac.add("Settings:ArcEncDropdownOpen", "ZERO_OR_CLIPPED", "set-arc-enc-btn", fmt.Sprintf("open failed: %v", err))
						} else {
							settleAudit(tt)
							encOpts := []string{
								tr.ArchiveEncAuto, tr.ArchiveEncUTF8, tr.ArchiveEncGB18030,
								tr.ArchiveEncShiftJIS, tr.ArchiveEncBig5, tr.ArchiveEncEUCKR, tr.ArchiveEncCP437,
							}
							auditPopoverItems("Settings:ArcEncDropdownOpen", encOpts, 12.5, 500, 10)
							tt.Key(0, myui.KeyEscape)
							settleAudit(tt)
						}
					}
				}
				st.SettingsOpen = false
				settleAudit(tt)

				// 10. Key Modals
				// 10a. Save Modal (including expanded Frame & Watermark controls)
				uiApp.openSaveChoiceModal(nil)
				settleAudit(tt)
				audit("Modal:Save")
				if err := tt.Click(tr.FrameWatermarkHeading); err == nil {
					settleAudit(tt)
					auditLabelOnly("Modal:Save:Frame", "Frame "+tr.GridNone, tr.GridNone, 10.5, 500, 2, 0)
					auditLabelOnly("Modal:Save:Frame", "Frame "+tr.FrameStyleWhite, tr.FrameStyleWhite, 10.5, 500, 2, 0)
					auditLabelOnly("Modal:Save:Frame", "Frame "+tr.FrameStyleDarkroom, tr.FrameStyleDarkroom, 10.5, 500, 2, 0)
					auditLabelOnly("Modal:Save:Frame", "Frame "+tr.FrameStyleMinimal, tr.FrameStyleMinimal, 10.5, 500, 2, 0)
					if err := tt.Click(tr.WatermarkToggle); err == nil {
						settleAudit(tt)
						auditPillBar("Modal:Save:Watermark", []string{
							tr.WatermarkPosBR, tr.WatermarkPosBL, tr.WatermarkPosTR, tr.WatermarkPosTL,
						}, 10.5, 500, 2, 18)
					}
				}
				tt.Key(0, myui.KeyEscape)
				settleAudit(tt)

				// 10b. Batch Convert Modal
				if uiApp.openBatchConvert(paths) {
					settleAudit(tt)
					audit("Modal:BatchConvert")
					tt.Key(0, myui.KeyEscape)
					settleAudit(tt)
				}

				// 10c. EXIF Edit Modal
				if uiApp.openEXIFEditModal(gpsPath) {
					settleAudit(tt)
					audit("Modal:EXIFEdit")
					tt.Key(0, myui.KeyEscape)
					settleAudit(tt)
				}

				// 10d. Wallpaper Modal
				uiApp.openWallpaperModal(nil)
				settleAudit(tt)
				audit("Modal:Wallpaper")
				if !auditSettingsSegBarDirect(t, tt, mh, ac, "Modal:Wallpaper",
					[]string{tr.WallpaperModeFill, tr.WallpaperModeFit, tr.WallpaperModeCenter, tr.WallpaperModeStretch},
					tr.WallpaperModeFill, 8, settingsSegTrackPad, win, false) {
					ac.add("Modal:Wallpaper", "ZERO_OR_CLIPPED", "wp-mode-seg", "wallpaper mode segmented bar not found")
				}
				tt.Key(0, myui.KeyEscape)
				settleAudit(tt)

				// 10e. Command Palette
				st.PaletteOpen = true
				settleAudit(tt)
				audit("Modal:CommandPalette")
				st.PaletteOpen = false
				settleAudit(tt)

				// 11. Fixed-width menu & popover row-budget audit (label + mono shortcut vs panel.Width)
				type menuRowBudget struct {
					screen   string
					panelW   float32
					overhead float32
					labelSz  float32
					labelWt  int
					label    string
					shortcut string
				}
				const ctxOH = float32(2*ctxMenuPanelPad + 2*9 + 15 + 9) // 50px; +9px gap if shortcut non-empty
				const zoomOH = float32(2*4 + 2*8 + 12 + 6)              // 42px; +6px gap if shortcut non-empty
				// Measure the exact dynamic submenu widths computed by ctxMenuFitWidth in context_menu.go.
				var copyPanelW, morePanelW, backdropPanelW float32
				copyRows := []ctxMenuMeasureRow{
					{label: tr.MenuCopyImage, shortcut: uiApp.scLabel(app.ShortcutCopyImage)},
					{label: tr.MenuCopyFile, shortcut: uiApp.scLabel(app.ShortcutCopyFile)},
					{label: tr.MenuCopyPath},
					{label: tr.CopyRecipeBtn, shortcut: uiApp.scLabel(app.ShortcutCopyRecipe)},
					{label: tr.PasteRecipeBtn, shortcut: uiApp.scLabel(app.ShortcutPasteRecipe)},
				}
				moreRows := []ctxMenuMeasureRow{
					{label: tr.MenuOpenImage, shortcut: uiApp.scLabel(app.ShortcutOpenImage)},
					{label: tr.MenuNewWindow, shortcut: uiApp.scLabel(app.ShortcutNewWindow)},
					{label: tr.MenuOpenInNewWin, shortcut: uiApp.scLabel(app.ShortcutOpenNewWin)},
					{label: tr.MenuOpenWith},
					{label: tr.MenuPrintImage, shortcut: uiApp.scLabel(app.ShortcutPrint)},
					{label: tr.MenuSetWallpaper},
					{label: tr.MenuRefreshFolder, shortcut: uiApp.scLabel(app.ShortcutRefresh)},
					{label: tr.MenuPermDelete, shortcut: uiApp.scLabel(app.ShortcutPermDelete)},
				}
				backdropRows := []ctxMenuMeasureRow{
					{label: tr.ThemeSystem},
					{label: tr.ThemeDark},
					{label: tr.ThemeLight},
					{label: tr.SetAlphaGridTitle},
					{label: tr.MenuAlphaGridLight, shortcut: uiApp.scLabel(app.ShortcutAlphaGridMode)},
				}
				mh.postFrame = func(c *myui.Context) {
					copyPanelW = ctxMenuFitWidth(c, 234, copyRows...)
					morePanelW = ctxMenuFitWidth(c, 234, moreRows...)
					backdropPanelW = ctxMenuFitWidth(c, 198, backdropRows...)
				}
				tt.Frame()

				budgets := []menuRowBudget{
					// Popover:Zoom (zoom_popover.go:468, panel.Width(172))
					{"Popover:Zoom", 172, zoomOH, 12, 500, tr.Fit, uiApp.scLabel(app.ShortcutFitStage)},
					{"Popover:Zoom", 172, zoomOH, 12, 500, tr.ZoomStopFitWidth, uiApp.scLabel(app.ShortcutFitWidth)},
					{"Popover:Zoom", 172, zoomOH, 12, 500, "100%", uiApp.scLabel(app.ShortcutActualSize)},
					// Menu:Context main panel (context_menu.go:44, panel.Width(240))
					{"Menu:Context", 240, ctxOH, 12.5, 500, tr.MenuOpenImage, uiApp.scLabel(app.ShortcutOpenImage)},
					{"Menu:Context", 240, ctxOH, 12.5, 500, tr.MenuOpenFolder, ""},
					{"Menu:Context", 240, ctxOH, 12.5, 500, tr.MenuNewWindow, uiApp.scLabel(app.ShortcutNewWindow)},
					{"Menu:Context", 240, ctxOH, 12.5, 500, tr.MenuPasteImage, uiApp.scLabel(app.ShortcutPasteImage)},
					{"Menu:Context", 240, ctxOH, 12.5, 500, tr.MenuPin, uiApp.scLabel(app.ShortcutPin)},
					{"Menu:Context", 240, ctxOH, 12.5, 500, tr.MenuSettings, uiApp.scLabel(app.ShortcutSettings)},
					{"Menu:Context", 240, ctxOH, 12.5, 500, tr.MenuCommandPalette, uiApp.scLabel(app.ShortcutCommandPalette)},
					{"Menu:Context", 240, ctxOH, 12.5, 500, tr.MenuDualCompare, uiApp.scLabel(app.ShortcutDualCompare)},
					{"Menu:Context", 240, ctxOH, 12.5, 500, tr.Edit, uiApp.scLabel(app.ShortcutQuickEdit)},
					{"Menu:Context", 240, ctxOH, 12.5, 500, tr.AnnotateTool, uiApp.scLabel(app.ShortcutAnnotateTab)},
					{"Menu:Context", 240, ctxOH, 12.5, 500, tr.MenuSaveAs, uiApp.scLabel(app.ShortcutSave)},
					{"Menu:Context", 240, ctxOH, 12.5, 500, tr.MenuExtractSaveAs, uiApp.scLabel(app.ShortcutSave)},
					{"Menu:Context", 240, ctxOH, 12.5, 500, exportOptionsMenuLabel(st.Lang), ""},
					{"Menu:Context", 240, ctxOH, 12.5, 500, tr.SaveToCurrentBtn, uiApp.scLabel(app.ShortcutSaveOverwrite)},
					{"Menu:Context", 240, ctxOH, 12.5, 500, tr.MenuShowInFolder, ""},
					{"Menu:Context", 240, ctxOH, 12.5, 500, tr.MenuRenameFile, uiApp.scLabel(app.ShortcutRenameFile)},
					{"Menu:Context", 240, ctxOH, 12.5, 500, tr.MenuMoveToTrash, uiApp.scLabel(app.ShortcutTrashFile)},
					// Submenu titles (chevron adds ~18px)
					{"Menu:Context", 240, ctxOH + 18, 12.5, 500, tr.MenuSwitchLang, ""},
					{"Menu:Context", 240, ctxOH + 18, 12.5, 500, tr.MenuTransformSub, ""},
					{"Menu:Context", 240, ctxOH + 18, 12.5, 500, tr.MenuToolsSubmenu, ""},
					{"Menu:Context", 240, ctxOH + 18, 12.5, 500, tr.MenuCopySub, ""},
					{"Menu:Context", 240, ctxOH + 18, 12.5, 500, tr.MenuMoreSub, ""},
					// Context menu submenus (dynamic ctxMenuFitWidth for Copy/More/Backdrop; fixed for Transform/View/Tools)
					{"Menu:Context:Transform", 214, ctxOH, 12.5, 500, tr.MenuRotateCW, uiApp.scLabel(app.ShortcutRotateCW)},
					{"Menu:Context:Transform", 214, ctxOH, 12.5, 500, tr.MenuRotateCCW, uiApp.scLabel(app.ShortcutRotateCCW)},
					{"Menu:Context:Transform", 214, ctxOH, 12.5, 500, tr.FlipH, uiApp.scLabel(app.ShortcutFlipH)},
					{"Menu:Context:Transform", 214, ctxOH, 12.5, 500, tr.FlipV, uiApp.scLabel(app.ShortcutFlipV)},
					{"Menu:Context:Copy", copyPanelW, ctxOH, 12.5, 500, tr.MenuCopyImage, uiApp.scLabel(app.ShortcutCopyImage)},
					{"Menu:Context:Copy", copyPanelW, ctxOH, 12.5, 500, tr.MenuCopyFile, uiApp.scLabel(app.ShortcutCopyFile)},
					{"Menu:Context:Copy", copyPanelW, ctxOH, 12.5, 500, tr.MenuCopyPath, ""},
					{"Menu:Context:Copy", copyPanelW, ctxOH, 12.5, 500, tr.CopyRecipeBtn, uiApp.scLabel(app.ShortcutCopyRecipe)},
					{"Menu:Context:Copy", copyPanelW, ctxOH, 12.5, 500, tr.PasteRecipeBtn, uiApp.scLabel(app.ShortcutPasteRecipe)},
					{"Menu:Context:More", morePanelW, ctxOH, 12.5, 500, tr.MenuOpenInNewWin, uiApp.scLabel(app.ShortcutOpenNewWin)},
					{"Menu:Context:More", morePanelW, ctxOH, 12.5, 500, tr.MenuOpenWith, ""},
					{"Menu:Context:More", morePanelW, ctxOH, 12.5, 500, tr.MenuPrintImage, uiApp.scLabel(app.ShortcutPrint)},
					{"Menu:Context:More", morePanelW, ctxOH, 12.5, 500, tr.MenuSetWallpaper, ""},
					{"Menu:Context:More", morePanelW, ctxOH, 12.5, 500, tr.MenuRefreshFolder, uiApp.scLabel(app.ShortcutRefresh)},
					{"Menu:Context:More", morePanelW, ctxOH, 12.5, 500, tr.MenuPermDelete, uiApp.scLabel(app.ShortcutPermDelete)},
					{"Menu:Context:View", 234, ctxOH, 12.5, 500, tr.MenuFit, uiApp.scLabel(app.ShortcutFitStage)},
					{"Menu:Context:View", 234, ctxOH, 12.5, 500, tr.MenuActual, uiApp.scLabel(app.ShortcutActualSize)},
					{"Menu:Context:View", 234, ctxOH, 12.5, 500, tr.MenuFitWidth, uiApp.scLabel(app.ShortcutFitWidth)},
					{"Menu:Context:View", 234, ctxOH, 12.5, 500, tr.MenuLockZoom, uiApp.scLabel(app.ShortcutLockZoom)},
					{"Menu:Context:View", 234, ctxOH, 12.5, 500, tr.MenuPixelZoom, uiApp.scLabel(app.ShortcutPixelZoom)},
					{"Menu:Context:View", 234, ctxOH, 12.5, 500, tr.MenuFullscreen, uiApp.scLabel(app.ShortcutFullscreen)},
					{"Menu:Context:View", 234, ctxOH, 12.5, 500, tr.MenuSlideshow, uiApp.scLabel(app.ShortcutSlideshow)},
					{"Menu:Context:Tools", 240, ctxOH, 12.5, 500, tr.MenuPixelInspector, uiApp.scLabel(app.ShortcutPixelInspector)},
					{"Menu:Context:Tools", 240, ctxOH, 12.5, 500, tr.MenuOCR, ""},
					{"Menu:Context:Tools", 240, ctxOH, 12.5, 500, tr.MenuScanQR, ""},
					{"Menu:Context:Tools", 240, ctxOH, 12.5, 500, tr.MenuExportAnimFrames, ""},
					{"Menu:Context:Tools", 240, ctxOH, 12.5, 500, tr.MenuStripMetadata, ""},
					{"Menu:Context:Backdrop", backdropPanelW, ctxOH, 12.5, 500, tr.SetAlphaGridTitle, ""},
					{"Menu:Context:Backdrop", backdropPanelW, ctxOH, 12.5, 500, tr.MenuAlphaGridLight, uiApp.scLabel(app.ShortcutAlphaGridMode)},
				}
				var breqs []textMeasureReq
				for _, b := range budgets {
					breqs = append(breqs, textMeasureReq{text: b.label, size: b.labelSz, weight: b.labelWt})
					if b.shortcut != "" {
						breqs = append(breqs, textMeasureReq{text: b.shortcut, font: FontMono, size: 10.5, weight: 400})
					}
				}
				mh.measureAll(tt, breqs)
				for _, b := range budgets {
					lw, okL := mh.widthOf(textMeasureReq{text: b.label, size: b.labelSz, weight: b.labelWt})
					if !okL {
						continue
					}
					sw := float32(0)
					gap := float32(0)
					if b.shortcut != "" {
						if w, okS := mh.widthOf(textMeasureReq{text: b.shortcut, font: FontMono, size: 10.5, weight: 400}); okS {
							sw = w
						}
						if b.screen == "Popover:Zoom" {
							gap = 6
						} else {
							gap = 9
						}
					}
					avail := b.panelW - b.overhead - gap
					need := lw + sw
					if need > avail+1.0 {
						lbl := b.label
						if b.shortcut != "" {
							lbl += " [" + b.shortcut + "]"
						}
						ac.add(b.screen, "TEXT_OVERFLOW", lbl,
							fmt.Sprintf("rowNeed=%.1fpx (lbl=%.1f + sc=%.1f) > avail=%.1fpx in panelW=%.0fpx (overflow=+%.1fpx)",
								need, lw, sw, avail, b.panelW, need-avail))
					}
				}

				// Summarize per subtest & accumulate
				t.Logf("[%s %s] measured=%d controls/texts across all screens, violations=%d", loc.name, vp.name, totalMeasured, len(ac.list))
				for _, v := range ac.list {
					if loc.lang == i18n.LangJA && strings.Contains(v.Screen, "Settings:Viewing") && v.Label == tr.MapProviderAMap {
						gpsAMapReproduced = true
					}
					allViolations = append(allViolations, v)
					t.Errorf("%s", v.String())
				}
			})
		}
	}

	sort.Slice(allViolations, func(i, j int) bool {
		return allViolations[i].String() < allViolations[j].String()
	})
	t.Logf("i18n_layout_audit: total=%d violations (ja_gps_amap_detected=%v)", len(allViolations), gpsAMapReproduced)
}
