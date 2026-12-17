package ui

import (
	"time"

	myui "github.com/egoist/mygo/ui"
)

// Unified Windows 11 Fluent 2 Desktop corner radius scale:
//   - 4px nested inner items, small badges, keycaps (concentric inside 6px tracks with 2px pad)
//   - 6px crisp controls, buttons, inputs, cards, histograms, thumbnails
//   - 8px floating menus, popovers, toasts, minimap
//   - 10px interruptive modal dialogs & floating inspector/editor cards
const (
	RadiusSubControl = float32(4)  // Nested segmented thumbs, compact badges, keycaps
	RadiusControl    = float32(6)  // Buttons, inputs, segmented tracks, thumbnails, cards
	RadiusInput      = float32(6)  // Unified control/input geometry
	RadiusContainer  = float32(8)  // Menus, popovers, toasts, minimap, HUD bars
	RadiusModal      = float32(10) // Dialogs (Command Palette, Save Confirm, Rename, Delete) & floating cards
)

// IsDarkTheme reflects the currently applied theme polarity (synced every frame from State.EffectiveDark()).
var IsDarkTheme = true

// Unified semantic design tokens updated atomically by applyThemePalette(dark) and syncActiveAccent.
var (
	// Surfaces
	ColorDarkroomBg        = myui.Hex("#18181A")             // Unified window floor, titlebar, stage, bottom strip
	ColorPureCanvasBg      = myui.Hex("#121214")             // Pure Canvas backdrop (follows active Dark/Light theme)
	ColorChromeShellBg     = myui.Hex("#18181A")             // Seamless chrome shell floor
	ColorFloatingCardBg    = myui.Hex("#202023")             // Elevated right floating card (Info / Quick Edit)
	ColorFloatingCardBorder = myui.RGBA(255, 255, 255, 0.06) // Whisper-thin floating card perimeter hairline
	ColorDockedPaneBg      = myui.Hex("#202023")             // Elevated panel solid surface
	ColorFilmstripBg       = myui.Hex("#202023")             // Filmstrip fallback
	ColorSheetBg           = myui.Hex("#232326")             // Solid WinUI 3 ContentDialog modal surface
	ColorSheetFooterBg     = myui.Hex("#1C1C1F")             // Subtle recessed dialog footer strip
	ColorPopoverSolidBg    = myui.Hex("#262629")             // Solid matte popover fallback (ReduceTransparency)
	ColorMatteCardBg       = myui.Hex("#202023")             // Elevated matte card surface
	ColorSurfaceSubtle     = myui.RGBA(255, 255, 255, 0.032) // Quiet nested container surface (EXIF group, etc.)
	ColorSurfaceCardItem   = myui.RGBA(255, 255, 255, 0.045) // Gallery / swatch card resting surface
	ColorSurfaceCardHover  = myui.RGBA(255, 255, 255, 0.075) // Gallery / swatch card hover surface
	ColorPlotBg            = myui.RGBA(0, 0, 0, 0.28)        // Histogram / Curve recessed plot canvas
	ColorPlotGrid          = myui.RGBA(255, 255, 255, 0.065) // Histogram / Curve gridlines
	ColorPlotBorder        = myui.RGBA(255, 255, 255, 0.06)  // Histogram / Curve frame hairline
	ColorPlotAxis          = myui.RGBA(255, 255, 255, 0.12)  // Histogram / Curve baseline & diagonal
	ColorAdjustCardBg      = myui.RGBA(255, 255, 255, 0.036) // Semantic Adjust module card surface
	ColorAdjustCardBorder  = myui.RGBA(255, 255, 255, 0.06)  // Semantic Adjust module card rim
	ColorAdjustSwitchTrack = myui.RGBA(0, 0, 0, 0.28)        // Inline card mode switch track
	ColorAdjustSwitchThumb = myui.RGBA(255, 255, 255, 0.12)  // Inline card mode switch active thumb

	// Controls & interactive tracks
	ColorMatteTrackBg        = myui.RGBA(0, 0, 0, 0.30)        // Recessed segmented track / text input trough
	ColorMatteBorder         = myui.RGBA(255, 255, 255, 0.065) // Quiet Fluent hairline
	ColorControlFillBg       = myui.RGBA(255, 255, 255, 0.048) // Restrained control fill
	ColorControlHoverBg      = myui.RGBA(255, 255, 255, 0.095) // Control hover fill
	ColorControlBorder       = myui.RGBA(255, 255, 255, 0.075) // Quiet control hairline
	ColorControlHoverBorder  = myui.RGBA(255, 255, 255, 0.14)  // Control hover hairline
	ColorChromeHoverBg       = myui.RGBA(255, 255, 255, 0.062) // Fluent SubtleFillColorSecondary
	ColorActiveNeutralBg     = myui.RGBA(255, 255, 255, 0.095) // Calm neutral active pill
	ColorActiveNeutralBorder = myui.RGBA(255, 255, 255, 0.105) // Quiet active hairline
	ColorSegmentedThumbBg    = myui.RGBA(255, 255, 255, 0.11)  // Segmented active thumb surface
	ColorSegmentedThumbBorder = myui.RGBA(255, 255, 255, 0.10) // Segmented active thumb hairline
	ColorPillBorder          = myui.RGBA(255, 255, 255, 0.075) // Quiet hairline
	ColorPillHover           = myui.RGBA(255, 255, 255, 0.062) // Soft hover fill
	ColorPillActive          = myui.RGBA(255, 255, 255, 0.095) // Calm active fill
	ColorRowHoverBg          = myui.RGBA(255, 255, 255, 0.042) // Settings / list row subtle hover
	ColorMenuHoverBg         = myui.RGBA(255, 255, 255, 0.11)  // Context menu / command palette active row

	// Hairlines, cards, shadows & rings
	ColorHairline            = myui.RGBA(255, 255, 255, 0.065) // Subtle internal divider
	ColorDrawerSep           = myui.RGBA(255, 255, 255, 0.065) // Quiet separator
	ColorDividerPipe         = myui.RGBA(255, 255, 255, 0.095) // Toolbar vertical hairline separator
	ColorModalBorder         = myui.RGBA(255, 255, 255, 0.095) // Clean uniform dialog/menu perimeter hairline
	ColorHighContrastBorder  = myui.RGBA(255, 255, 255, 0.32)  // High-contrast accessibility border
	ColorModalScrim          = myui.RGBA(0, 0, 0, 0.36)        // Modal backdrop dimming veil
	ColorSettingsCardBg      = myui.Hex("#202023")             // WinUI 3 SettingsCard group surface
	ColorSettingsCardBorder  = myui.RGBA(255, 255, 255, 0.06)  // Subtle SettingsCard rim
	ColorSettingsDivider     = myui.RGBA(255, 255, 255, 0.055) // Quiet row divider
	ColorPhotoShadow         = myui.RGBA(0, 0, 0, 0.36)        // Crisp contact shadow beneath stage photo
	ColorFilmstripShadow     = myui.RGBA(0, 0, 0, 0.20)        // Tight contact shadow beneath active filmstrip thumbnail
	ColorPhotoRim            = myui.RGBA(255, 255, 255, 0.05)  // Delicate 1px photo edge definition
	ColorPopoverShadow       = myui.RGBA(0, 0, 0, 0.36)        // Popover/menu elevation shadow
	ColorSheetShadow         = myui.RGBA(0, 0, 0, 0.46)        // ContentDialog elevation shadow
	ColorSwatchRim           = myui.RGBA(255, 255, 255, 0.15)  // Unselected circular color swatch border
	ColorSwatchHoverRing     = myui.RGBA(255, 255, 255, 0.36)  // Hover circular color swatch outer ring

	// Typography & iconography
	ColorTextPrimary   = myui.Hex("#F3F3F3")             // Primary text
	ColorTextSecondary = myui.Hex("#C2C2C8")             // Secondary label
	ColorTextMuted     = myui.Hex("#8E8E95")             // Quiet metadata label
	ColorTextDisabled  = myui.RGBA(243, 243, 243, 0.28)  // Disabled text / icon
	ColorIconPrimary   = myui.RGBA(243, 243, 243, 0.84)  // Default toolbar icon
	ColorKeyCapBg      = myui.RGBA(255, 255, 255, 0.06)  // Keyboard shortcut badge fill
	ColorKeyCapBorder  = myui.RGBA(255, 255, 255, 0.10)  // Keyboard shortcut badge border

	// Sliders, toggles, checkboxes & filmstrip
	ColorSliderTrack          = myui.RGBA(255, 255, 255, 0.18) // Unfilled slider rail
	ColorSliderTick           = myui.RGBA(255, 255, 255, 0.34) // Slider zero / detent tick mark
	ColorSliderThumbShell     = myui.Hex("#3E3E42")            // Slider thumb outer cushion
	ColorSliderThumbRim       = myui.RGBA(255, 255, 255, 0.16) // Slider thumb cushion rim
	ColorSliderThumbRimHot    = myui.RGBA(255, 255, 255, 0.28) // Slider thumb cushion hover rim
	ColorToggleOffBg          = myui.RGBA(0, 0, 0, 0.16)       // Toggle switch off background
	ColorToggleOffHoverBg     = myui.RGBA(255, 255, 255, 0.06) // Toggle switch off hover background
	ColorToggleOffBorder      = myui.RGBA(255, 255, 255, 0.52) // Toggle switch off border
	ColorToggleOffHoverBorder = myui.RGBA(255, 255, 255, 0.72) // Toggle switch off hover border
	ColorToggleOffKnob        = myui.RGBA(230, 230, 234, 0.88) // Toggle switch off knob
	ColorCheckboxOffBg        = myui.RGBA(255, 255, 255, 0.06) // Unchecked checkbox fill
	ColorCheckboxOffBorder    = myui.RGBA(255, 255, 255, 0.26) // Unchecked checkbox border
	ColorFilmstripActiveBorder = myui.RGBA(255, 255, 255, 0.92) // Flush active filmstrip edge
	ColorFilmstripHoverBorder  = myui.RGBA(255, 255, 255, 0.48) // Hover filmstrip edge
	ColorFilmstripBorder       = myui.RGBA(255, 255, 255, 0.08) // Resting filmstrip edge

	// Accent tokens (updated dynamically by syncActiveAccent for both Dark and Light polarity)
	ColorAccentCyan         = myui.Hex("#58C8FA")
	ColorAccentBright       = myui.Hex("#7DD8FF")
	ColorAccentBtnBg        = myui.Hex("#58C8FA")
	ColorAccentBtnHover     = myui.Hex("#73D2FC")
	ColorAccentBtnPressed   = myui.Hex("#47B4E6")
	ColorAccentText         = myui.Hex("#0A0D10")
	ColorAccentSoft         = myui.RGBA(88, 200, 250, 0.12)
	ColorAccentHover        = myui.Hex("#73D2FC")
	ColorAccentPressed      = myui.Hex("#47B4E6")
	ColorAccentBorder       = myui.RGBA(96, 205, 255, 0.72)
	ColorAccentBorderStrong = myui.RGBA(96, 205, 255, 0.92)
	ColorAccentSolidBg      = myui.Hex("#1D3847")
	ColorAccentSolidHover   = myui.Hex("#264A5E")

	// Semantic status & photo overlays
	ColorDangerHover       = myui.Hex("#C42B1C")          // Windows 11 close-button hover red
	ColorDangerPressed     = myui.Hex("#B22417")          // Windows 11 close-button pressed red
	ColorDangerSoft        = myui.RGBA(239, 68, 68, 0.16) // Destructive subtle fill
	ColorDangerSoftHover   = myui.RGBA(239, 68, 68, 0.28) // Destructive hover fill
	ColorDangerBorder      = myui.RGBA(248, 113, 113, 0.45)
	ColorDangerText        = myui.Hex("#FCA5A5") // Destructive action text
	ColorDangerMenuFg      = myui.Hex("#FF6961") // Context menu destructive label
	ColorDangerMenuHoverFg = myui.Hex("#FFD6D4") // Context menu destructive hover label
	ColorWarningSoft       = myui.RGBA(251, 191, 36, 0.10)
	ColorWarningBorder     = myui.RGBA(251, 191, 36, 0.24)
	ColorWarningText       = myui.Hex("#FCD34D")
	ColorSuccessDot        = myui.Hex("#30D158")
	ColorCropBorder        = myui.RGBA(255, 255, 255, 0.96) // Crisp white crop bracket over photo
	ColorCropMask          = myui.RGBA(8, 8, 10, 0.62)      // Dimmed area outside crop frame
)

// Platform-tuned crisp UI & monospace font stacks (kept in sync with CurrentLookProfile).
var (
	FontUI   = CurrentLookProfile().FontUI
	FontMono = CurrentLookProfile().FontMono
)

var (
	baseDarkTheme  = *myui.DarkTheme()
	baseLightTheme = *myui.LightTheme()
	paletteInit    bool
	paletteIsDark  bool
)

// applyThemePalette switches every semantic UI surface, border, text, and control token
// cleanly between neutral Deep Charcoal Dark (#18181A) and Soft Daylight Light (#F3F3F5).
func applyThemePalette(dark bool) {
	if paletteInit && paletteIsDark == dark {
		return
	}
	paletteInit = true
	paletteIsDark = dark
	IsDarkTheme = dark
	if dark {
		ColorDarkroomBg = myui.Hex("#18181A")
		ColorPureCanvasBg = myui.Hex("#121214")
		ColorChromeShellBg = myui.Hex("#18181A")
		ColorFloatingCardBg = myui.Hex("#202023")
		ColorFloatingCardBorder = myui.RGBA(255, 255, 255, 0.06)
		ColorDockedPaneBg = myui.Hex("#202023")
		ColorFilmstripBg = myui.Hex("#202023")
		ColorSheetBg = myui.Hex("#232326")
		ColorSheetFooterBg = myui.Hex("#1C1C1F")
		ColorPopoverSolidBg = myui.Hex("#262629")
		ColorMatteCardBg = myui.Hex("#202023")
		ColorSurfaceSubtle = myui.RGBA(255, 255, 255, 0.032)
		ColorSurfaceCardItem = myui.RGBA(255, 255, 255, 0.045)
		ColorSurfaceCardHover = myui.RGBA(255, 255, 255, 0.075)
		ColorPlotBg = myui.RGBA(0, 0, 0, 0.28)
		ColorPlotGrid = myui.RGBA(255, 255, 255, 0.065)
		ColorPlotBorder = myui.RGBA(255, 255, 255, 0.06)
		ColorPlotAxis = myui.RGBA(255, 255, 255, 0.12)
		ColorAdjustCardBg = myui.RGBA(255, 255, 255, 0.036)
		ColorAdjustCardBorder = myui.RGBA(255, 255, 255, 0.06)
		ColorAdjustSwitchTrack = myui.RGBA(0, 0, 0, 0.28)
		ColorAdjustSwitchThumb = myui.RGBA(255, 255, 255, 0.12)

		ColorMatteTrackBg = myui.RGBA(0, 0, 0, 0.30)
		ColorMatteBorder = myui.RGBA(255, 255, 255, 0.065)
		ColorControlFillBg = myui.RGBA(255, 255, 255, 0.048)
		ColorControlHoverBg = myui.RGBA(255, 255, 255, 0.095)
		ColorControlBorder = myui.RGBA(255, 255, 255, 0.075)
		ColorControlHoverBorder = myui.RGBA(255, 255, 255, 0.14)
		ColorChromeHoverBg = myui.RGBA(255, 255, 255, 0.062)
		ColorActiveNeutralBg = myui.RGBA(255, 255, 255, 0.095)
		ColorActiveNeutralBorder = myui.RGBA(255, 255, 255, 0.105)
		ColorSegmentedThumbBg = myui.RGBA(255, 255, 255, 0.11)
		ColorSegmentedThumbBorder = myui.RGBA(255, 255, 255, 0.10)
		ColorPillBorder = myui.RGBA(255, 255, 255, 0.075)
		ColorPillHover = myui.RGBA(255, 255, 255, 0.062)
		ColorPillActive = myui.RGBA(255, 255, 255, 0.095)
		ColorRowHoverBg = myui.RGBA(255, 255, 255, 0.042)
		ColorMenuHoverBg = myui.RGBA(255, 255, 255, 0.11)

		ColorHairline = myui.RGBA(255, 255, 255, 0.065)
		ColorDrawerSep = myui.RGBA(255, 255, 255, 0.065)
		ColorDividerPipe = myui.RGBA(255, 255, 255, 0.095)
		ColorModalBorder = myui.RGBA(255, 255, 255, 0.095)
		ColorHighContrastBorder = myui.RGBA(255, 255, 255, 0.32)
		ColorModalScrim = myui.RGBA(0, 0, 0, 0.36)
		ColorSettingsCardBg = myui.Hex("#202023")
		ColorSettingsCardBorder = myui.RGBA(255, 255, 255, 0.06)
		ColorSettingsDivider = myui.RGBA(255, 255, 255, 0.055)
		ColorPhotoShadow = myui.RGBA(0, 0, 0, 0.36)
		ColorFilmstripShadow = myui.RGBA(0, 0, 0, 0.20)
		ColorPhotoRim = myui.RGBA(255, 255, 255, 0.05)
		ColorPopoverShadow = myui.RGBA(0, 0, 0, 0.36)
		ColorSheetShadow = myui.RGBA(0, 0, 0, 0.46)
		ColorSwatchRim = myui.RGBA(255, 255, 255, 0.15)
		ColorSwatchHoverRing = myui.RGBA(255, 255, 255, 0.36)

		ColorTextPrimary = myui.Hex("#F3F3F3")
		ColorTextSecondary = myui.Hex("#C2C2C8")
		ColorTextMuted = myui.Hex("#8E8E95")
		ColorTextDisabled = myui.RGBA(243, 243, 243, 0.28)
		ColorIconPrimary = myui.RGBA(243, 243, 243, 0.84)
		ColorKeyCapBg = myui.RGBA(255, 255, 255, 0.06)
		ColorKeyCapBorder = myui.RGBA(255, 255, 255, 0.10)

		ColorSliderTrack = myui.RGBA(255, 255, 255, 0.18)
		ColorSliderTick = myui.RGBA(255, 255, 255, 0.34)
		ColorSliderThumbShell = myui.Hex("#3E3E42")
		ColorSliderThumbRim = myui.RGBA(255, 255, 255, 0.16)
		ColorSliderThumbRimHot = myui.RGBA(255, 255, 255, 0.28)
		ColorToggleOffBg = myui.RGBA(0, 0, 0, 0.16)
		ColorToggleOffHoverBg = myui.RGBA(255, 255, 255, 0.06)
		ColorToggleOffBorder = myui.RGBA(255, 255, 255, 0.52)
		ColorToggleOffHoverBorder = myui.RGBA(255, 255, 255, 0.72)
		ColorToggleOffKnob = myui.RGBA(230, 230, 234, 0.88)
		ColorCheckboxOffBg = myui.RGBA(255, 255, 255, 0.06)
		ColorCheckboxOffBorder = myui.RGBA(255, 255, 255, 0.26)
		ColorFilmstripActiveBorder = myui.RGBA(255, 255, 255, 0.92)
		ColorFilmstripHoverBorder = myui.RGBA(255, 255, 255, 0.48)
		ColorFilmstripBorder = myui.RGBA(255, 255, 255, 0.08)

		ColorDangerSoft = myui.RGBA(239, 68, 68, 0.16)
		ColorDangerSoftHover = myui.RGBA(239, 68, 68, 0.28)
		ColorDangerBorder = myui.RGBA(248, 113, 113, 0.45)
		ColorDangerText = myui.Hex("#FCA5A5")
		ColorDangerMenuFg = myui.Hex("#FF6961")
		ColorDangerMenuHoverFg = myui.Hex("#FFD6D4")
		ColorWarningSoft = myui.RGBA(251, 191, 36, 0.10)
		ColorWarningBorder = myui.RGBA(251, 191, 36, 0.24)
		ColorWarningText = myui.Hex("#FCD34D")
		ColorSuccessDot = myui.Hex("#30D158")
		ColorCropMask = myui.RGBA(8, 8, 10, 0.62)
	} else {
		// Soft neutral daylight palette (#F3F3F5 floor + #FFFFFF crisp cards):
		// White screenshots/comics retain a clear boundary against the #F3F3F5 stage floor.
		ColorDarkroomBg = myui.Hex("#F3F3F5")
		ColorPureCanvasBg = myui.Hex("#EFEFF2")
		ColorChromeShellBg = myui.Hex("#F3F3F5")
		ColorFloatingCardBg = myui.Hex("#FFFFFF")
		ColorFloatingCardBorder = myui.RGBA(0, 0, 0, 0.08)
		ColorDockedPaneBg = myui.Hex("#FFFFFF")
		ColorFilmstripBg = myui.Hex("#FFFFFF")
		ColorSheetBg = myui.Hex("#FFFFFF")
		ColorSheetFooterBg = myui.Hex("#F4F4F6")
		ColorPopoverSolidBg = myui.Hex("#FCFCFD")
		ColorMatteCardBg = myui.Hex("#FFFFFF")
		ColorSurfaceSubtle = myui.RGBA(0, 0, 0, 0.028)
		ColorSurfaceCardItem = myui.Hex("#FFFFFF")
		ColorSurfaceCardHover = myui.RGBA(0, 0, 0, 0.045)
		ColorPlotBg = myui.RGBA(0, 0, 0, 0.042)
		ColorPlotGrid = myui.RGBA(0, 0, 0, 0.075)
		ColorPlotBorder = myui.RGBA(0, 0, 0, 0.09)
		ColorPlotAxis = myui.RGBA(0, 0, 0, 0.16)
		ColorAdjustCardBg = myui.Hex("#F6F6F8")
		ColorAdjustCardBorder = myui.RGBA(0, 0, 0, 0.065)
		ColorAdjustSwitchTrack = myui.RGBA(0, 0, 0, 0.055)
		ColorAdjustSwitchThumb = myui.Hex("#FFFFFF")

		ColorMatteTrackBg = myui.RGBA(0, 0, 0, 0.055)
		ColorMatteBorder = myui.RGBA(0, 0, 0, 0.09)
		ColorControlFillBg = myui.RGBA(0, 0, 0, 0.042)
		ColorControlHoverBg = myui.RGBA(0, 0, 0, 0.075)
		ColorControlBorder = myui.RGBA(0, 0, 0, 0.11)
		ColorControlHoverBorder = myui.RGBA(0, 0, 0, 0.17)
		ColorChromeHoverBg = myui.RGBA(0, 0, 0, 0.058)
		ColorActiveNeutralBg = myui.RGBA(0, 0, 0, 0.082)
		ColorActiveNeutralBorder = myui.RGBA(0, 0, 0, 0.11)
		ColorSegmentedThumbBg = myui.Hex("#FFFFFF")
		ColorSegmentedThumbBorder = myui.RGBA(0, 0, 0, 0.09)
		ColorPillBorder = myui.RGBA(0, 0, 0, 0.10)
		ColorPillHover = myui.RGBA(0, 0, 0, 0.058)
		ColorPillActive = myui.RGBA(0, 0, 0, 0.082)
		ColorRowHoverBg = myui.RGBA(0, 0, 0, 0.036)
		ColorMenuHoverBg = myui.RGBA(0, 0, 0, 0.068)

		ColorHairline = myui.RGBA(0, 0, 0, 0.075)
		ColorDrawerSep = myui.RGBA(0, 0, 0, 0.075)
		ColorDividerPipe = myui.RGBA(0, 0, 0, 0.12)
		ColorModalBorder = myui.RGBA(0, 0, 0, 0.11)
		ColorHighContrastBorder = myui.RGBA(0, 0, 0, 0.38)
		ColorModalScrim = myui.RGBA(0, 0, 0, 0.20)
		ColorSettingsCardBg = myui.Hex("#FFFFFF")
		ColorSettingsCardBorder = myui.RGBA(0, 0, 0, 0.08)
		ColorSettingsDivider = myui.RGBA(0, 0, 0, 0.065)
		ColorPhotoShadow = myui.RGBA(0, 0, 0, 0.14)
		ColorFilmstripShadow = myui.RGBA(0, 0, 0, 0.08)
		ColorPhotoRim = myui.RGBA(0, 0, 0, 0.085)
		ColorPopoverShadow = myui.RGBA(0, 0, 0, 0.12)
		ColorSheetShadow = myui.RGBA(0, 0, 0, 0.18)
		ColorSwatchRim = myui.RGBA(0, 0, 0, 0.18)
		ColorSwatchHoverRing = myui.RGBA(0, 0, 0, 0.34)

		ColorTextPrimary = myui.Hex("#18181B")
		ColorTextSecondary = myui.Hex("#52525B")
		ColorTextMuted = myui.Hex("#71717A")
		ColorTextDisabled = myui.RGBA(24, 24, 27, 0.32)
		ColorIconPrimary = myui.RGBA(24, 24, 27, 0.78)
		ColorKeyCapBg = myui.RGBA(0, 0, 0, 0.05)
		ColorKeyCapBorder = myui.RGBA(0, 0, 0, 0.12)

		ColorSliderTrack = myui.RGBA(0, 0, 0, 0.16)
		ColorSliderTick = myui.RGBA(0, 0, 0, 0.28)
		ColorSliderThumbShell = myui.Hex("#FFFFFF")
		ColorSliderThumbRim = myui.RGBA(0, 0, 0, 0.16)
		ColorSliderThumbRimHot = myui.RGBA(0, 0, 0, 0.28)
		ColorToggleOffBg = myui.RGBA(0, 0, 0, 0.04)
		ColorToggleOffHoverBg = myui.RGBA(0, 0, 0, 0.08)
		ColorToggleOffBorder = myui.RGBA(0, 0, 0, 0.44)
		ColorToggleOffHoverBorder = myui.RGBA(0, 0, 0, 0.62)
		ColorToggleOffKnob = myui.RGBA(24, 24, 27, 0.62)
		ColorCheckboxOffBg = myui.RGBA(0, 0, 0, 0.04)
		ColorCheckboxOffBorder = myui.RGBA(0, 0, 0, 0.28)
		ColorFilmstripActiveBorder = myui.RGBA(24, 24, 27, 0.86)
		ColorFilmstripHoverBorder = myui.RGBA(24, 24, 27, 0.42)
		ColorFilmstripBorder = myui.RGBA(0, 0, 0, 0.10)

		ColorDangerSoft = myui.RGBA(220, 38, 38, 0.10)
		ColorDangerSoftHover = myui.RGBA(220, 38, 38, 0.18)
		ColorDangerBorder = myui.RGBA(220, 38, 38, 0.34)
		ColorDangerText = myui.Hex("#DC2626")
		ColorDangerMenuFg = myui.Hex("#DC2626")
		ColorDangerMenuHoverFg = myui.Hex("#B91C1C")
		ColorWarningSoft = myui.RGBA(217, 119, 6, 0.10)
		ColorWarningBorder = myui.RGBA(217, 119, 6, 0.28)
		ColorWarningText = myui.Hex("#B45309")
		ColorSuccessDot = myui.Hex("#16A34A")
		ColorCropMask = myui.RGBA(12, 12, 16, 0.50)
	}
	// Keep inspector & topbar aliases synchronized automatically
	topBarControlFg = ColorIconPrimary
	topBarControlDisabled = ColorTextDisabled
	colorInspectorGroupFill = ColorSurfaceSubtle
	colorInspectorCellHover = ColorRowHoverBg
	colorInspectorDivider = ColorHairline
	colorInspectorSectionHeading = ColorTextMuted
	colorInspectorBadgeFill = ColorControlFillBg
	colorInspectorActionFill = ColorControlFillBg
	colorInspectorActionHover = ColorControlHoverBg
}

// StyleMatteCard styles a clean Win11 elevated card surface.
func StyleMatteCard(elem myui.Element, radius float32) myui.Element {
	return elem.Radius(radius).
		Background(ColorSurfaceSubtle).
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
		return elem.Background(ColorControlHoverBg).Border(1, ColorControlHoverBorder)
	}
	return elem.Background(ColorControlFillBg).Border(1, ColorControlBorder)
}

// drawFluentSliderThumb paints the authentic Windows 11 Photos slider thumb:
// a luminous accent core (~68% diameter) framed by a theme-aware cushion ring.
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
	shadowA := float32(0.42)
	if !IsDarkTheme {
		shadowA = 0.18
	}
	p.Shadow(shellRect, shellR, 0, 1.0, 3.0, 0, myui.RGBA(0, 0, 0, shadowA))
	p.Fill(shellRect, ColorSliderThumbShell, shellR)
	rimCol := ColorSliderThumbRim
	if hot || pressed {
		rimCol = ColorSliderThumbRimHot
	}
	p.Stroke(shellRect, rimCol, shellR, 0.9)

	coreCol := ColorAccentCyan
	if hot && !pressed {
		coreCol = ColorAccentBright
	}
	coreRect := myui.Rect{X: x - coreR, Y: y - coreR, W: coreR * 2, H: coreR * 2}
	p.Fill(coreRect, coreCol, coreR)
}

// DarkroomTheme builds the custom MyGo ui.Theme tailored for aicsiy (initialized dark; synced dynamically every frame).
func DarkroomTheme() *myui.Theme {
	t := myui.DarkTheme()
	syncMyGoTheme(t, true)
	return t
}

func syncMyGoTheme(t *myui.Theme, dark bool) {
	if t == nil {
		return
	}
	if dark {
		*t = baseDarkTheme
	} else {
		*t = baseLightTheme
	}
	t.Dark = dark
	t.Background = ColorDarkroomBg
	if dark {
		t.Surface = myui.Hex("#202023")
		t.SurfaceHover = myui.Hex("#2A2A2D")
		t.SurfacePressed = myui.Hex("#343438")
		t.Inverse = myui.Hex("#2C2C30")
		t.InverseText = myui.Hex("#F3F3F3")
	} else {
		t.Surface = myui.Hex("#FFFFFF")
		t.SurfaceHover = myui.Hex("#F0F0F3")
		t.SurfacePressed = myui.Hex("#E4E4E9")
		t.Inverse = myui.Hex("#FFFFFF")
		t.InverseText = myui.Hex("#18181B")
	}
	t.Border = ColorMatteBorder
	t.Text = ColorTextPrimary
	t.TextMuted = ColorTextSecondary
	t.Accent = ColorAccentCyan
	t.AccentHover = ColorAccentBtnHover
	t.AccentPressed = ColorAccentBtnPressed
	t.AccentText = ColorAccentText
	t.InactiveAccent = ColorAccentCyan
	t.Selection = ColorAccentCyan.Alpha(0.28)
	t.Focus = ColorAccentBright.Alpha(0.55)
	prof := CurrentLookProfile()
	FontUI = prof.FontUI
	FontMono = prof.FontMono
	t.Radius = RadiusInput
	t.FontSize = 13
	t.Font = prof.FontUI
}
