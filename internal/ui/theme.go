package ui

import (
	"time"

	myui "github.com/egoist/mygo/ui"
)

// Unified Windows 11 Fluent 2 Desktop corner radius scale:
//   - 4px nested inner items, small badges, keycaps (concentric inside 6px tracks with 2px pad)
//   - 6px crisp controls, buttons, inputs, cards, histograms, thumbnails
//   - 8px floating menus, popovers, toasts, minimap
//   - 10px interruptive modal dialogs
const (
	RadiusSubControl = float32(4)  // Nested segmented thumbs, compact badges, keycaps
	RadiusControl    = float32(6)  // Buttons, inputs, segmented tracks, thumbnails, cards
	RadiusInput      = float32(6)  // Unified control/input geometry
	RadiusContainer  = float32(8)  // Menus, popovers, toasts, minimap, HUD bars
	RadiusModal      = float32(10) // Dialogs (Command Palette, Save Confirm, Rename, Delete)
)

// Unified aicsiy Windows 11 Photos / Fluent 2 Darkroom design tokens.
//
// Windows 11 Darkroom Layering Hierarchy:
//  - Unified Window Canvas (Titlebar + Stage + Bottom Strip) -> #171719 (or native OS Mica Alt / Ambient wash), zero bar seams
//  - Deep Charcoal Floating Card (Info / Editor) -> #1E1E20 fallback / rgba(255,255,255,0.024) over Mica Alt with whisper-thin rim
//  - Quiet Controls -> Borderless by default, restrained dark fills (no stacked chalky white), accent strictly on primary CTAs & single active outlines
//  - Primary CTA & Slider Core -> Luminous Windows 11 Dark Accent (#60CDFF-calibrated) with high-contrast dark text
var (
	ColorDarkroomBg          = myui.Hex("#171719")             // Deep obsidian-charcoal unified dark floor
	ColorPureCanvasBg        = myui.Hex("#0A0A0C")             // Pure obsidian cinema floor
	ColorChromeShellBg       = myui.Hex("#171719")             // Matches window floor seamlessly (no hard bar seams)
	ColorFloatingCardBg      = myui.Hex("#1E1E20")             // Deep charcoal floating card fallback (Ambient / ReduceTransparency)
	ColorFloatingCardBorder  = myui.RGBA(255, 255, 255, 0.045) // Nearly invisible refined card hairline
	ColorMicaCardBg          = myui.RGBA(255, 255, 255, 0.024) // Ultra-restrained dark elevation over OS Mica Alt (never chalky gray)
	ColorDockedPaneBg        = myui.Hex("#1E1E20")             // Elevated panel solid fallback
	ColorFilmstripBg         = myui.Hex("#1E1E20")             // Solid fallback
	ColorMicaChromeBg        = myui.RGBA(23, 23, 25, 0.0)      // Fully seamless transparent bar over OS Mica Alt
	ColorMicaPaneBg          = myui.RGBA(255, 255, 255, 0.024) // Ultra-restrained dark elevation over OS Mica Alt
	ColorChromeHoverBg       = myui.RGBA(255, 255, 255, 0.055) // Fluent SubtleFillColorSecondary
	ColorActiveNeutralBg     = myui.RGBA(255, 255, 255, 0.078) // Calm neutral active pill
	ColorActiveNeutralBorder = myui.RGBA(255, 255, 255, 0.082) // Quiet elevation hairline
	ColorControlFillBg       = myui.RGBA(255, 255, 255, 0.042) // Restrained Win11 dark control fill
	ColorControlBorder       = myui.RGBA(255, 255, 255, 0.062) // Quiet control hairline
	ColorTopHighlight        = myui.RGBA(255, 255, 255, 0.04)  // Subtle highlight
	ColorAmbientBaseBg       = myui.Hex("#171719")             // Base charcoal under Ambient Glow aura
	ColorTextPrimary         = myui.Hex("#F3F3F3")             // Crisp Win11 primary text
	ColorTextSecondary       = myui.Hex("#C6C6CA")             // Secondary label
	ColorTextMuted           = myui.Hex("#909096")             // Quiet metadata label
	ColorAccentCyan          = myui.Hex("#58C8FA")             // Luminous Windows 11 dark-mode accent
	ColorAccentBright        = myui.Hex("#7DD8FF")             // Highlighted accent text/icon
	ColorAccentBtnBg         = myui.Hex("#58C8FA")             // Authentic Windows 11 Photos bright primary CTA fill
	ColorAccentBtnHover      = myui.Hex("#73D2FC")             // Primary CTA hover
	ColorAccentBtnPressed    = myui.Hex("#47B4E6")             // Primary CTA pressed
	ColorAccentText          = myui.Hex("#0A0D10")             // Crisp WCAG-contrasting dark text on luminous accent
	ColorAccentSoft          = myui.RGBA(88, 200, 250, 0.12)   // Restrained subtle accent tint (only for key selection)
	ColorAccentHover         = myui.Hex("#73D2FC")             // Solid Fluent 2 primary button hover
	ColorAccentPressed       = myui.Hex("#47B4E6")             // Solid Fluent 2 primary button pressed
	ColorAccentBorder        = myui.RGBA(96, 205, 255, 0.72)   // Clean crisp selection outline (Win11 Photos Freeform style)
	ColorAccentBorderStrong  = myui.RGBA(96, 205, 255, 0.92)   // Hover selection outline
	ColorAccentSolidBg       = myui.Hex("#1D3847")             // Reduce-transparency soft accent fill
	ColorAccentSolidHover    = myui.Hex("#264A5E")             // Reduce-transparency soft accent hover
	ColorPillBorder          = myui.RGBA(255, 255, 255, 0.070) // Quiet hairline
	ColorPillHover           = myui.RGBA(255, 255, 255, 0.055) // Soft hover fill
	ColorPillActive          = myui.RGBA(255, 255, 255, 0.085) // Calm active fill
	ColorPopoverSolidBg      = myui.Hex("#252528")             // Solid dark matte popover fallback
	ColorSheetBg             = myui.Hex("#222225")             // Solid WinUI 3 ContentDialog matte surface
	ColorMatteCardBg         = myui.Hex("#1E1E20")             // Deep dark elevated card surface
	ColorMatteTrackBg        = myui.RGBA(0, 0, 0, 0.30)        // Recessed input / segmented trough
	ColorMatteBorder         = myui.RGBA(255, 255, 255, 0.055) // Quiet Fluent hairline
	ColorHairline            = myui.RGBA(255, 255, 255, 0.055) // Subtle internal divider
	ColorDrawerSep           = myui.RGBA(255, 255, 255, 0.055) // Quiet separator
	ColorPhotoShadow         = myui.RGBA(0, 0, 0, 0.34)        // Crisp contact shadow beneath stage photo
	ColorModalBorder         = myui.RGBA(255, 255, 255, 0.082) // Clean uniform dialog perimeter hairline
	ColorSettingsCardBg      = myui.RGBA(255, 255, 255, 0.028) // Restrained dark WinUI 3 SettingsCard lift over Mica Alt
	ColorSettingsCardBorder  = myui.RGBA(255, 255, 255, 0.050) // Subtle SettingsCard rim
	ColorSettingsDivider     = myui.RGBA(255, 255, 255, 0.048) // Quiet row divider
	ColorKeyCapBg            = myui.RGBA(255, 255, 255, 0.055) // Keyboard shortcut badge fill
	ColorKeyCapBorder        = myui.RGBA(255, 255, 255, 0.085) // Keyboard shortcut badge border
	ColorDangerHover         = myui.Hex("#C42B1C")             // Authentic Windows 11 close-button hover red
	ColorDangerSoft          = myui.RGBA(239, 68, 68, 0.16)    // Destructive action subtle fill
	ColorDangerText          = myui.Hex("#FCA5A5")             // Destructive action text
	ColorCropBorder          = myui.RGBA(255, 255, 255, 0.96)  // Crisp white crop bracket
	ColorCropMask            = myui.RGBA(8, 8, 10, 0.62)       // Dimmed neutral area outside crop frame
)

// Platform-tuned crisp UI & monospace font stacks (kept in sync with CurrentLookProfile).
var (
	FontUI   = CurrentLookProfile().FontUI
	FontMono = CurrentLookProfile().FontMono
)

// StyleMatteCard styles a clean Win11 elevated card surface.
func StyleMatteCard(elem myui.Element, radius float32) myui.Element {
	return elem.Radius(radius).
		Background(myui.RGBA(255, 255, 255, 0.04)).
		Border(1, ColorMatteBorder)
}

// StyleSegmentedTrack styles a recessed segmented control container inside a sidebar or modal.
func StyleSegmentedTrack(elem myui.Element, radius float32) myui.Element {
	return elem.Radius(radius).Background(ColorMatteTrackBg).Border(1, ColorMatteBorder)
}

// StyleMattePill styles an interactive button or segmented item inside a bar or panel
// with calm neutral feedback on hover and selection.
func StyleMattePill(elem myui.Element, radius float32, active, hovered bool) myui.Element {
	elem.Radius(radius).Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true})
	if active {
		return elem.Background(ColorActiveNeutralBg).Border(1, ColorActiveNeutralBorder)
	}
	if hovered {
		return elem.Background(ColorChromeHoverBg)
	}
	return elem
}

// StyleSubtleBtn styles a standalone Win11 control button (e.g. Edit / Open with / Cancel).
func StyleSubtleBtn(elem myui.Element, radius float32, active, hovered bool) myui.Element {
	elem.Radius(radius).Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true})
	if active {
		return elem.Background(ColorActiveNeutralBg).Border(1, ColorAccentCyan)
	}
	if hovered {
		return elem.Background(myui.RGBA(255, 255, 255, 0.10)).Border(1, myui.RGBA(255, 255, 255, 0.14))
	}
	return elem.Background(ColorControlFillBg).Border(1, ColorControlBorder)
}

// drawFluentSliderThumb paints the authentic Windows 11 Photos slider thumb:
// a large luminous accent core (~70% diameter) framed by a sleek dark cushion ring.
func drawFluentSliderThumb(p *myui.Painter, x, y, outerR float32, hot, pressed bool) {
	shellR := outerR
	coreR := outerR * 0.68
	if pressed {
		coreR = outerR * 0.54
	} else if hot {
		shellR = outerR + 0.5
		coreR = outerR * 0.76
	}
	shellRect := myui.Rect{X: x - shellR, Y: y - shellR, W: shellR * 2, H: shellR * 2}
	p.Shadow(shellRect, shellR, 0, 1.0, 3.0, 0, myui.RGBA(0, 0, 0, 0.42))
	p.Fill(shellRect, myui.Hex("#3E3E42"), shellR)
	rimCol := myui.RGBA(255, 255, 255, 0.15)
	if hot || pressed {
		rimCol = myui.RGBA(255, 255, 255, 0.26)
	}
	p.Stroke(shellRect, rimCol, shellR, 0.9)

	coreCol := ColorAccentCyan
	if hot && !pressed {
		coreCol = ColorAccentBright
	}
	coreRect := myui.Rect{X: x - coreR, Y: y - coreR, W: coreR * 2, H: coreR * 2}
	p.Fill(coreRect, coreCol, coreR)
}

// DarkroomTheme builds the custom MyGo ui.Theme tailored for aicsiy.
func DarkroomTheme() *myui.Theme {
	t := myui.DarkTheme()
	t.Dark = true
	t.Background = ColorDarkroomBg
	t.Surface = myui.Hex("#202022")
	t.SurfaceHover = myui.Hex("#2A2A2D")
	t.SurfacePressed = myui.Hex("#343438")
	t.Border = ColorMatteBorder
	t.Text = ColorTextPrimary
	t.TextMuted = ColorTextSecondary
	t.Accent = ColorAccentCyan
	t.AccentHover = myui.Hex("#56CCF9")
	t.AccentPressed = myui.Hex("#0EA5E9")
	t.AccentText = myui.Hex("#0C0D0E")
	t.InactiveAccent = ColorAccentCyan
	prof := CurrentLookProfile()
	FontUI = prof.FontUI
	FontMono = prof.FontMono
	t.Radius = RadiusInput
	t.FontSize = 13
	t.Font = prof.FontUI
	return t
}
