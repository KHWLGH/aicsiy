package ui

import (
	"time"

	myui "github.com/egoist/mygo/ui"
)

// Unified aicsiy Apple HIG Liquid Glass & Darkroom design tokens.
//
// Layering Principle (Apple Human Interface Guidelines):
//  1. Navigation & Transient Floating Layer -> glass.Glass (Regular / Clear, zero muddy drop shadows)
//  2. Content & Panel Interior Layer        -> Calm standard matte grouped surfaces (zero Glass-on-Glass)
var (
	ColorDarkroomBg         = myui.Hex("#18181A")             // Apple neutral darkroom graphite
	ColorPureCanvasBg       = myui.Hex("#0A0A0C")             // Deep cinema obsidian for Pure Canvas mode
	ColorMicaVeil           = myui.RGBA(16, 16, 17, 0.06)     // Gentle neutral darkroom tint over native OS Mica
	ColorAmbientBaseBg      = myui.Hex("#141415")             // Base neutral graphite under Ambient Glow aura
	ColorTextPrimary        = myui.Hex("#F5F5F7")             // Primary Apple label
	ColorTextSecondary      = myui.Hex("#D1D1D6")             // Secondary Apple label
	ColorTextMuted          = myui.Hex("#A1A1A8")             // Muted metadata label (legible on smoked glass)
	ColorAccentCyan         = myui.Hex("#38BDF8")             // Signature subtle ice-cyan accent
	ColorAccentBright       = myui.Hex("#7DD3FC")             // Highlighted accent text/icon
	ColorAccentSoft         = myui.RGBA(56, 189, 248, 0.16)   // Subtle luminous active tint
	ColorAccentBorder       = myui.RGBA(56, 189, 248, 0.40)   // Crisp active border
	ColorPillBorder         = myui.RGBA(255, 255, 255, 0.12)  // Restrained specular hairline rim
	ColorPillHover          = myui.RGBA(255, 255, 255, 0.085) // Soft frosted hover fill
	ColorPillActive         = myui.RGBA(255, 255, 255, 0.15)  // Calm active glass thumb fill
	ColorMatteCardBg        = myui.RGBA(255, 255, 255, 0.045) // Lightly raised matte surface
	ColorMatteCardHover     = myui.RGBA(255, 255, 255, 0.085) // Frosted card hover
	ColorMatteTrackBg       = myui.RGBA(0, 0, 0, 0.24)        // Gentle recessed segmented control track
	ColorMatteBorder        = myui.RGBA(255, 255, 255, 0.075) // Quiet card hairline
	ColorHairline           = myui.RGBA(255, 255, 255, 0.065) // Section divider
	ColorDrawerSep          = myui.RGBA(255, 255, 255, 0.08)  // Vertical sidebar separator
	ColorPhotoShadow        = myui.RGBA(0, 0, 0, 0.30)        // Soft Apple gallery contact shadow behind photo
	ColorModalShadow        = myui.RGBA(0, 0, 0, 0.54)        // Elevation shadow strictly for modal windows
	ColorModalBorder        = myui.RGBA(255, 255, 255, 0.12)  // Restrained frosted window perimeter hairline
	ColorSettingsSidebarBg  = myui.RGBA(20, 20, 22, 0.46)     // Translucent neutral smoked glass tint for Settings
	ColorSettingsContentBg  = myui.Hex("#1C1C1E")             // Calm neutral darkroom fallback
	ColorSettingsCardBg     = myui.RGBA(255, 255, 255, 0.05)  // Calm elevated card inside grounded Settings sheet
	ColorSettingsCardBorder = myui.RGBA(255, 255, 255, 0.08)  // Quiet card hairline inside Settings
	ColorSettingsDivider    = myui.RGBA(255, 255, 255, 0.065) // Soft inset row divider inside Settings
	ColorSettingsSplitSep   = myui.RGBA(255, 255, 255, 0.05)  // Subtle seam between left glass sidebar & right solid pane
	ColorKeyCapBg           = myui.RGBA(255, 255, 255, 0.07)  // Keyboard shortcut badge fill
	ColorKeyCapBorder       = myui.RGBA(255, 255, 255, 0.10)  // Keyboard shortcut badge border
	ColorDangerHover        = myui.RGBA(239, 68, 68, 0.82)    // Window close button hover fill
	ColorDangerSoft         = myui.RGBA(239, 68, 68, 0.16)    // Destructive action subtle fill
	ColorDangerText         = myui.Hex("#FCA5A5")             // Destructive action text
	ColorCropBorder         = myui.RGBA(255, 255, 255, 0.96)  // Crisp white crop bracket
	ColorCropMask           = myui.RGBA(8, 8, 10, 0.60)       // Dimmed neutral area outside crop frame
)

// Platform-tuned crisp UI & monospace font stacks:
//   - FontUI prioritizes Windows 11 Segoe UI Variable Text + Microsoft YaHei UI (and Apple SF/PingFang on macOS)
//   - FontMono pairs Cascadia Mono / SF Mono / Consolas with Microsoft YaHei UI / PingFang SC so CJK characters
//     inside paths, badges, or metadata values never fall back to blurry legacy SimSun / NSimSun.
const (
	FontUI   = "Segoe UI Variable Text, Segoe UI, -apple-system, BlinkMacSystemFont, PingFang SC, Microsoft YaHei UI, Noto Sans CJK SC, sans-serif"
	FontMono = "Cascadia Mono, SF Mono, Consolas, Menlo, PingFang SC, Microsoft YaHei UI, Noto Sans CJK SC, monospace"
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
	t.Radius = 10
	t.FontSize = 13
	t.Font = FontUI
	return t
}
