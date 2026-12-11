package ui

import (
	"time"

	myui "github.com/egoist/mygo/ui"
)

// Unified 3-tier Studio Desktop corner radius scale (strictly concentric: innerR = outerR - pad).
// Grounded in Capture One / Figma UI3 / Zed / macOS 27 architectural precision:
// razor-sharp across macOS squircles, Windows 11, and Linux without bloated pills.
const (
	RadiusControl   = float32(6)  // All buttons, tabs, chips, inputs, thumbnails, menu rows
	RadiusInput     = float32(6)  // Unified control/input geometry for zero corner-family clashes
	RadiusContainer = float32(8)  // Transient menus, popovers, toasts, minimap, welcome bar
	RadiusModal     = float32(10) // Interruptive dialogs (Command Palette, Save Confirm, Rename, Delete)
)

// Unified aicsiy Studio Darkroom & Frosted Chrome design tokens.
//
// 4-Level Architectural Tonal Hierarchy:
//  - Level 0 (Stage Floor)        -> #101012 (deepest neutral darkroom, or OS Mica / Oklab Ambient wash)
//  - Level 1 (Docked Shell)       -> #161619 (full-width top bar, bottom bar, filmstrip, right pane, settings rail)
//  - Level 2 (Controls & Inputs)  -> #222227 (crisp R=6 interactive surfaces)
//  - Level 3 (Transient Overlays) -> Frosted acrylic popovers/dialogs (the ONLY floating surfaces)
var (
	ColorDarkroomBg         = myui.Hex("#111113")             // Deep neutral studio stage floor
	ColorPureCanvasBg       = myui.Hex("#0A0A0C")             // Pure obsidian cinema floor
	ColorChromeShellBg       = myui.Hex("#161619")             // Docked shell solid fallback (top/bottom bars, rails)
	ColorChromeHoverBg       = myui.RGBA(255, 255, 255, 0.075) // Crisp button hover on docked bars
	ColorActiveNeutralBg     = myui.RGBA(255, 255, 255, 0.12)  // Calm tonal neutral active state (no loud neon boxes)
	ColorActiveNeutralBorder = myui.RGBA(255, 255, 255, 0.09)  // Quiet rim on tonal active state
	ColorFilmstripRecessedBg = myui.RGBA(11, 11, 13, 0.90)     // Deep recessed darkroom filmstrip trough
	ColorControlFillBg       = myui.RGBA(255, 255, 255, 0.05)  // Quiet resting control/chip fill
	ColorMicaVeil           = myui.RGBA(14, 14, 16, 0.06)     // Gentle darkroom tint over native OS Mica
	ColorAmbientBaseBg      = myui.Hex("#111113")             // Base graphite under Ambient Glow aura
	ColorTextPrimary        = myui.Hex("#F5F5F6")             // Primary studio label (achromatic neutral)
	ColorTextSecondary      = myui.Hex("#D0D0D4")             // Secondary studio label (achromatic neutral)
	ColorTextMuted          = myui.Hex("#96969B")             // Quiet metadata label (achromatic neutral)
	ColorAccentCyan         = myui.Hex("#38BDF8")             // Active accent (Follow System or Custom, default ice-cyan)
	ColorAccentBright       = myui.Hex("#7DD3FC")             // Highlighted accent text/icon
	ColorAccentSoft         = myui.RGBA(56, 189, 248, 0.18)   // Subtle luminous active tint
	ColorAccentHover        = myui.RGBA(56, 189, 248, 0.30)   // Hover fill for accent CTAs
	ColorAccentPressed      = myui.RGBA(56, 189, 248, 0.24)   // Pressed fill for accent CTAs
	ColorAccentBorder       = myui.RGBA(125, 211, 252, 0.44)  // Crisp active border
	ColorAccentBorderStrong = myui.RGBA(125, 211, 252, 0.74)  // Hover border for accent CTAs
	ColorAccentSolidBg      = myui.Hex("#1A3548")             // Reduce-transparency solid accent fill
	ColorAccentSolidHover   = myui.Hex("#224861")             // Reduce-transparency solid accent hover
	ColorPillBorder         = myui.RGBA(255, 255, 255, 0.11)  // Restrained perimeter hairline
	ColorPillHover          = myui.RGBA(255, 255, 255, 0.08)  // Soft hover fill
	ColorPillActive         = myui.RGBA(255, 255, 255, 0.14)  // Calm active fill
	ColorDockMatteBg        = myui.RGBA(22, 22, 26, 0.90)     // Dock fallback fill
	ColorDockMatteMicaBg    = myui.RGBA(20, 20, 24, 0.72)     // Dock fill over native OS Mica/vibrancy
	ColorDockMatteBorder    = myui.RGBA(255, 255, 255, 0.085) // Quiet architectural hairline
	ColorPopoverBg          = myui.RGBA(24, 24, 28, 0.88)     // Frosted popover/menu smoked fill
	ColorPopoverSolidBg     = myui.Hex("#1E1E22")             // Opaque popover fallback under Reduce Transparency
	ColorSheetBg            = myui.Hex("#161619")             // Opaque sheet fallback under Reduce Transparency
	ColorSheetSidebarBg     = myui.Hex("#141417")             // Opaque Settings sidebar fallback under Reduce Transparency
	ColorMatteCardBg        = myui.RGBA(255, 255, 255, 0.035) // Subtle recessed group surface
	ColorMatteCardHover     = myui.RGBA(255, 255, 255, 0.075) // Hover fill
	ColorMatteTrackBg       = myui.RGBA(0, 0, 0, 0.28)        // Crisp recessed segmented track / input trough
	ColorMatteBorder        = myui.RGBA(255, 255, 255, 0.075) // Quiet hairline
	ColorHairline           = myui.RGBA(255, 255, 255, 0.075) // Architectural pane divider (1px)
	ColorDrawerSep          = myui.RGBA(255, 255, 255, 0.08)  // Vertical sidebar seam
	ColorPhotoShadow        = myui.RGBA(0, 0, 0, 0.36)        // Crisp contact shadow beneath stage photo
	ColorModalShadow        = myui.RGBA(0, 0, 0, 0.56)        // Elevation shadow strictly for dialogs/popovers
	ColorModalBorder        = myui.RGBA(255, 255, 255, 0.11)  // Dialog perimeter hairline
	ColorSettingsSidebarBg  = myui.RGBA(20, 20, 24, 0.56)     // Translucent frosted Settings rail
	ColorSettingsContentBg  = myui.Hex("#121215")             // Full-window Settings body floor
	ColorSettingsCardBg     = myui.RGBA(255, 255, 255, 0.035) // Flat quiet Settings row surface
	ColorSettingsCardBorder = myui.RGBA(255, 255, 255, 0.075) // Quiet divider hairline
	ColorSettingsDivider    = myui.RGBA(255, 255, 255, 0.065) // Inset row divider
	ColorSettingsSplitSep   = myui.RGBA(255, 255, 255, 0.08)  // Vertical seam between Settings rail & body
	ColorKeyCapBg           = myui.RGBA(255, 255, 255, 0.065) // Keyboard shortcut badge fill
	ColorKeyCapBorder       = myui.RGBA(255, 255, 255, 0.10)  // Keyboard shortcut badge border
	ColorDangerHover        = myui.RGBA(239, 68, 68, 0.82)    // Window close button hover fill
	ColorDangerSoft         = myui.RGBA(239, 68, 68, 0.16)    // Destructive action subtle fill
	ColorDangerText         = myui.Hex("#FCA5A5")             // Destructive action text
	ColorCropBorder         = myui.RGBA(255, 255, 255, 0.96)  // Crisp white crop bracket
	ColorCropMask           = myui.RGBA(8, 8, 10, 0.62)       // Dimmed neutral area outside crop frame
)

// Platform-tuned crisp UI & monospace font stacks (overridden dynamically by CurrentLookProfile).
const (
	FontUI   = FontUIWindows
	FontMono = FontMonoWindows
)

// StyleMatteCard styles a Content-Layer grouped card with calm, non-reflective Apple HIG dark surface.
func StyleMatteCard(elem myui.Element, radius float32) myui.Element {
	return elem.Radius(radius).Background(ColorMatteCardBg).Border(1, ColorMatteBorder)
}

// StyleSettingsCard styles a calm elevated matte group card on the solid Settings content pane.
func StyleSettingsCard(elem myui.Element, radius float32) myui.Element {
	return elem.Radius(radius).Background(ColorSettingsCardBg).Border(1, ColorSettingsCardBorder)
}

// StyleSegmentedTrack styles a recessed segmented control container inside a sidebar or modal.
func StyleSegmentedTrack(elem myui.Element, radius float32) myui.Element {
	return elem.Radius(radius).Background(ColorMatteTrackBg).Border(1, ColorMatteBorder)
}

// StyleMattePill styles an interactive button or segmented item inside a Liquid Glass capsule or panel
// with crisp luminous frosted feedback on hover and selection.
func StyleMattePill(elem myui.Element, radius float32, active, hovered bool) myui.Element {
	elem.Radius(radius).Transition(myui.ElementTransition{Duration: 120 * time.Millisecond, Colors: true})
	if active {
		return elem.Background(ColorPillActive).Border(1, myui.RGBA(255, 255, 255, 0.12))
	}
	if hovered {
		return elem.Background(ColorPillHover)
	}
	return elem
}

// StyleSubtleBtn styles a standalone frosted acrylic/glass button inside a panel or modal.
func StyleSubtleBtn(elem myui.Element, radius float32, active, hovered bool) myui.Element {
	elem.Radius(radius).Transition(myui.ElementTransition{Duration: 120 * time.Millisecond, Colors: true})
	if active {
		return elem.Background(ColorAccentSoft).Border(1, ColorAccentBorder)
	}
	if hovered {
		return elem.Background(myui.RGBA(255, 255, 255, 0.10)).Border(1, myui.RGBA(255, 255, 255, 0.14))
	}
	return elem.Background(myui.RGBA(255, 255, 255, 0.05)).Border(1, myui.RGBA(255, 255, 255, 0.08))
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
	t.Radius = RadiusInput
	t.FontSize = 13
	t.Font = CurrentLookProfile().FontUI
	return t
}
