package ui

import (
	"time"

	myui "github.com/egoist/mygo/ui"
)

// Unified Fluent 2 / Cross-Platform Desktop corner radius scale:
//   - 6px crisp controls & settings cards
//   - 8px floating menus, popovers, filmstrip tray
//   - 10px interruptive dialogs
const (
	RadiusControl   = float32(6)  // Buttons, inputs, segmented items, thumbnails, settings rows
	RadiusInput     = float32(6)  // Unified control/input geometry
	RadiusContainer = float32(8)  // Menus, popovers, filmstrip tray, toasts, minimap
	RadiusModal     = float32(10) // Dialogs (Command Palette, Save Confirm, Rename, Delete)
)

// Unified aicsiy Windows 11 Fluent 2 & Darkroom Studio design tokens.
//
// Fluent 2 Dark Layering Hierarchy:
//  - Base Layer (Mica / Darkroom Stage)  -> #1B1B1D (calm neutral darkroom, or OS Mica / Oklab Ambient wash)
//  - Chrome & Docked Panes               -> #202022 (Fluent 2 SolidBackgroundFillBase / translucent Mica layer)
//  - Card & Control Fill                 -> rgba(255,255,255,0.05) with crisp top-lit Fluent elevation border
//  - Primary CTA                         -> Solid Accent Fill with automatic WCAG-contrasting ColorAccentText
var (
	ColorDarkroomBg          = myui.Hex("#1A1A1C")             // Calm Fluent darkroom stage floor
	ColorPureCanvasBg        = myui.Hex("#0A0A0C")             // Pure obsidian cinema floor
	ColorChromeShellBg       = myui.Hex("#202022")             // Fluent 2 base shell solid fallback
	ColorChromeHoverBg       = myui.RGBA(255, 255, 255, 0.065) // Fluent SubtleFillColorSecondary
	ColorActiveNeutralBg     = myui.RGBA(255, 255, 255, 0.095) // Fluent ControlFillColorSecondary
	ColorActiveNeutralBorder = myui.RGBA(255, 255, 255, 0.09)  // Quiet Fluent elevation rim
	ColorControlFillBg       = myui.RGBA(255, 255, 255, 0.052) // Fluent ControlFillColorDefault
	ColorAmbientBaseBg       = myui.Hex("#19191B")             // Base graphite under Ambient Glow aura
	ColorTextPrimary         = myui.Hex("#F5F5F6")             // Primary label (achromatic neutral)
	ColorTextSecondary       = myui.Hex("#CFCFD3")             // Secondary label (achromatic neutral)
	ColorTextMuted           = myui.Hex("#96969B")             // Quiet metadata label (achromatic neutral)
	ColorAccentCyan          = myui.Hex("#38BDF8")             // Active accent (Follow System or Custom)
	ColorAccentBright        = myui.Hex("#7DD3FC")             // Highlighted accent text/icon
	ColorAccentBtnBg         = myui.Hex("#1E7DB8")             // Calibrated velvety Fluent 2 primary button fill
	ColorAccentBtnHover      = myui.Hex("#268ECC")             // Calibrated Fluent 2 primary button hover
	ColorAccentBtnPressed    = myui.Hex("#196B9E")             // Calibrated Fluent 2 primary button pressed
	ColorAccentText          = myui.Hex("#FFFFFF")             // High-contrast crisp white text on calibrated primary CTA
	ColorAccentSoft          = myui.RGBA(56, 189, 248, 0.18)   // Subtle translucent accent tint
	ColorAccentHover         = myui.Hex("#56CCF9")             // Solid Fluent 2 primary button hover
	ColorAccentPressed       = myui.Hex("#28A9E0")             // Solid Fluent 2 primary button pressed
	ColorAccentBorder        = myui.RGBA(125, 211, 252, 0.44)  // Crisp focus/active border
	ColorAccentBorderStrong  = myui.RGBA(125, 211, 252, 0.74)  // Hover border
	ColorAccentSolidBg       = myui.Hex("#1A3548")             // Reduce-transparency soft accent fill
	ColorAccentSolidHover    = myui.Hex("#224861")             // Reduce-transparency soft accent hover
	ColorPillBorder          = myui.RGBA(255, 255, 255, 0.095) // Fluent elevation hairline
	ColorPillHover           = myui.RGBA(255, 255, 255, 0.068) // Soft hover fill
	ColorPillActive          = myui.RGBA(255, 255, 255, 0.115) // Calm active fill
	ColorPopoverSolidBg      = myui.Hex("#28282B")             // Opaque popover fallback
	ColorSheetBg             = myui.Hex("#242427")             // Fluent 2 Dialog surface fallback
	ColorMatteCardBg         = myui.RGBA(255, 255, 255, 0.042) // Fluent 2 SettingsCard / subtle card fill
	ColorMatteTrackBg        = myui.RGBA(0, 0, 0, 0.24)        // Recessed segmented track / input trough
	ColorMatteBorder         = myui.RGBA(255, 255, 255, 0.07)  // Quiet Fluent hairline
	ColorHairline            = myui.RGBA(255, 255, 255, 0.07)  // Architectural pane divider (1px)
	ColorDrawerSep           = myui.RGBA(255, 255, 255, 0.075) // Vertical sidebar seam
	ColorPhotoShadow         = myui.RGBA(0, 0, 0, 0.34)        // Crisp contact shadow beneath stage photo
	ColorModalBorder         = myui.RGBA(255, 255, 255, 0.10)  // Dialog perimeter hairline
	ColorSettingsCardBg      = myui.RGBA(255, 255, 255, 0.045) // Fluent 2 SettingsCard row fill
	ColorSettingsCardBorder  = myui.RGBA(255, 255, 255, 0.065) // Fluent 2 SettingsCard hairline
	ColorSettingsDivider     = myui.RGBA(255, 255, 255, 0.055) // Row divider
	ColorKeyCapBg            = myui.RGBA(255, 255, 255, 0.065) // Keyboard shortcut badge fill
	ColorKeyCapBorder        = myui.RGBA(255, 255, 255, 0.095) // Keyboard shortcut badge border
	ColorDangerHover         = myui.Hex("#C42B1C")             // Authentic Windows 11 close-button hover red
	ColorDangerSoft         = myui.RGBA(239, 68, 68, 0.16)    // Destructive action subtle fill
	ColorDangerText         = myui.Hex("#FCA5A5")             // Destructive action text
	ColorCropBorder         = myui.RGBA(255, 255, 255, 0.96)  // Crisp white crop bracket
	ColorCropMask           = myui.RGBA(8, 8, 10, 0.62)       // Dimmed neutral area outside crop frame
)

// Platform-tuned crisp UI & monospace font stacks (kept in sync with CurrentLookProfile).
var (
	FontUI   = CurrentLookProfile().FontUI
	FontMono = CurrentLookProfile().FontMono
)

// StyleMatteCard styles a Content-Layer grouped card with a calm darkroom surface.
func StyleMatteCard(elem myui.Element, radius float32) myui.Element {
	return elem.Radius(radius).Background(ColorMatteCardBg).Border(1, ColorMatteBorder)
}

// StyleSegmentedTrack styles a recessed segmented control container inside a sidebar or modal.
func StyleSegmentedTrack(elem myui.Element, radius float32) myui.Element {
	return elem.Radius(radius).Background(ColorMatteTrackBg).Border(1, ColorMatteBorder)
}

// StyleMattePill styles an interactive button or segmented item inside an acrylic bar or panel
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
	prof := CurrentLookProfile()
	FontUI = prof.FontUI
	FontMono = prof.FontMono
	t.Radius = RadiusInput
	t.FontSize = 13
	t.Font = prof.FontUI
	return t
}
