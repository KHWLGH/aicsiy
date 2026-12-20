package ui

import myui "github.com/egoist/mygo/ui"

func strokeIcon(shapes string) *myui.SVG {
	return myui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round">` +
			shapes + `</svg>`,
	))
}

// strokeIcon24 uses a higher-precision 24×24 coordinate grid with balanced 1.85px stroke
// (equivalent to ~1.23px at 16px) so multi-detail icons stay razor-sharp in MyGo's alpha mask
// without subpixel crowding or muddy joins.
func strokeIcon24(shapes string) *myui.SVG {
	return myui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">` +
			shapes + `</svg>`,
	))
}

func captionStrokeIcon(shapes string) *myui.SVG {
	return myui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.22" stroke-linecap="round" stroke-linejoin="round">` +
			shapes + `</svg>`,
	))
}

var (
	// Window control icons (native Windows 11 Segoe Fluent proportions in 46×44px caption buttons)
	IconWinMin     = captionStrokeIcon(`<path d="M2.5 8h11"/>`)
	IconWinMax     = captionStrokeIcon(`<rect x="2.6" y="2.6" width="10.8" height="10.8" rx="1.6"/>`)
	IconWinRestore = captionStrokeIcon(`<rect x="2.4" y="4.8" width="8.6" height="8.6" rx="1.4"/><path d="M5 4.8V3.6A1.4 1.4 0 0 1 6.4 2.2h6a1.4 1.4 0 0 1 1.4 1.4v6a1.4 1.4 0 0 1-1.4 1.4H11"/>`)
	IconWinClose   = strokeIcon(`<path d="M4.2 4.2l7.6 7.6M11.8 4.2l-7.6 7.6"/>`)
	IconCaptionX   = captionStrokeIcon(`<path d="M3.1 3.1l9.8 9.8M12.9 3.1l-9.8 9.8"/>`)

	// Navigation & Zoom icons
	IconArrowLeft    = strokeIcon(`<path d="M12.5 8H3.8M7.5 4.2L3.5 8l4 3.8"/>`)
	IconChevronLeft  = strokeIcon(`<path d="M10 3.2L5.2 8 10 12.8"/>`)
	IconChevronRight = strokeIcon(`<path d="M6 3.2L10.8 8 6 12.8"/>`)
	IconChevronUp    = strokeIcon(`<path d="M3.2 10L8 5.2 12.8 10"/>`)
	IconChevronDown  = strokeIcon(`<path d="M3.2 6L8 10.8 12.8 6"/>`)
	IconStepBack     = strokeIcon(`<path d="M3.8 3.6v8.8"/><path d="M12.2 4.1L6.6 8l5.6 3.9V4.1z" fill="currentColor"/>`)
	IconStepForward  = strokeIcon(`<path d="M12.2 3.6v8.8"/><path d="M3.8 4.1L9.4 8l-5.6 3.9V4.1z" fill="currentColor"/>`)
	IconPlay         = strokeIcon(`<path d="M5.2 3.6L12.4 8l-7.2 4.4V3.6z" fill="currentColor"/>`)
	IconPause        = strokeIcon(`<rect x="4.3" y="3.5" width="2.5" height="9" rx="0.85" fill="currentColor" stroke="none"/><rect x="9.2" y="3.5" width="2.5" height="9" rx="0.85" fill="currentColor" stroke="none"/>`)
	IconBringFront   = strokeIcon(`<path d="M8 2.5v9M4.5 6L8 2.5 11.5 6"/><path d="M3.5 13.5h9"/>`)
	IconSendBack     = strokeIcon(`<path d="M8 13.5v-9M4.5 10L8 13.5 11.5 10"/><path d="M3.5 2.5h9"/>`)
	IconPlus         = strokeIcon(`<path d="M8 3.5v9M3.5 8h9"/>`)
	IconMinus        = strokeIcon(`<path d="M3.5 8h9"/>`)
	IconInfo         = strokeIcon(`<circle cx="8" cy="8" r="6"/><path d="M8 7.2v3.6"/><circle cx="8" cy="5.1" r="0.6" fill="currentColor" stroke="none"/>`)
	IconGlobe        = strokeIcon(`<circle cx="8" cy="8" r="5.8"/><path d="M2.2 8h11.6M8 2.2c1.6 1.6 2.4 3.6 2.4 5.8s-.8 4.2-2.4 5.8c-1.6-1.6-2.4-3.6-2.4-5.8S6.4 3.8 8 2.2z"/>`)
	IconTrash        = strokeIcon(`<path d="M3 4.5h10M6 4.5V3.2A1 1 0 0 1 7 2.2h2a1 1 0 0 1 1 1v1.3M4.5 4.5l.6 8.3a1.2 1.2 0 0 0 1.2 1.1h3.4a1.2 1.2 0 0 0 1.2-1.1l.6-8.3"/>`)
	IconCheck        = strokeIcon(`<path d="M3.2 8.4L6.4 11.6L12.8 4.8"/>`)
	IconStar         = strokeIcon24(`<path d="M12 2.8l2.85 5.77 6.37.93-4.61 4.49 1.09 6.34L12 17.34l-5.7 2.99 1.09-6.34-4.61-4.49 6.37-.93L12 2.8z"/>`)
	IconDownload     = strokeIcon24(`<path d="M12 3.5v11.5"/><path d="M7.5 10.8L12 15.3l4.5-4.5"/><path d="M4 19.5h16"/>`)
	IconExternalLink = strokeIcon24(`<path d="M14.5 4.5H19.5V9.5"/><path d="M10.5 13.5L19.2 4.8"/><path d="M18.5 13.5v4a2 2 0 0 1-2 2h-10a2 2 0 0 1-2-2v-10a2 2 0 0 1 2-2h4"/>`)

	// Rotate CW & CCW + Flip H & V + Eye & Aspect Swap
	IconRotate      = strokeIcon(`<path d="M13 7.5A5.1 5.1 0 1 0 11.4 11.7"/><path d="M13 3.4v4.1H8.9"/>`)
	IconRotateCCW   = strokeIcon(`<path d="M3 7.5A5.1 5.1 0 1 1 4.6 11.7"/><path d="M3 3.4v4.1h4.1"/>`)
	IconFlipH       = strokeIcon(`<path d="M8 2.2v11.6" stroke-dasharray="1.8 1.8"/><path d="M2.2 11.5L6 4.5v7z"/><path d="M13.8 11.5L10 4.5v7z"/>`)
	IconFlipV       = strokeIcon(`<path d="M2.2 8h11.6" stroke-dasharray="1.8 1.8"/><path d="M4.5 2.2L11.5 6h-7z"/><path d="M4.5 13.8L11.5 10h-7z"/>`)
	IconEye         = strokeIcon(`<path d="M1.8 8s2.3-4.2 6.2-4.2S14.2 8 14.2 8s-2.3 4.2-6.2 4.2S1.8 8 1.8 8z"/><circle cx="8" cy="8" r="2"/>`)
	IconSwapAspect  = strokeIcon(`<path d="M3.5 5.5h9M9.8 3L12.5 5.5 9.8 8M12.5 10.5h-9M6.2 8L3.5 10.5 6.2 13"/>`)
	IconAlignCenter = strokeIcon(`<rect x="4.2" y="4.2" width="7.6" height="7.6" rx="1.4"/><path d="M8 1.8v1.6M8 12.6v1.6M1.8 8h1.6M12.6 8h1.6"/>`)

	// Quick Edit Dock & Action Icons
	IconCrop       = strokeIcon24(`<path d="M6.5 3v14.5H21"/><path d="M3 6.5h14.5V21"/>`)
	IconSliders    = strokeIcon24(`<line x1="3" y1="5.5" x2="7.2" y2="5.5"/><line x1="12.2" y1="5.5" x2="21" y2="5.5"/><circle cx="9.7" cy="5.5" r="2.5"/><line x1="3" y1="12" x2="12.5" y2="12"/><line x1="17.5" y1="12" x2="21" y2="12"/><circle cx="15" cy="12" r="2.5"/><line x1="3" y1="18.5" x2="5.5" y2="18.5"/><line x1="10.5" y1="18.5" x2="21" y2="18.5"/><circle cx="8" cy="18.5" r="2.5"/>`)
	IconEditPen    = strokeIcon24(`<path d="M4 20l1.4-4.8L16.6 4a2.2 2.2 0 0 1 3.1 3.1L8.5 18.3 4 20z"/><path d="M14.2 6.4l3.4 3.4"/>`)
	IconAnnotate   = strokeIcon24(`<path d="M16.5 4l3.5 3.5L8.2 19.3l-4.2 1.2 1.2-4.2L16.5 4z"/>`)
	IconCompare      = strokeIcon24(`<rect x="3" y="4.5" width="18" height="15" rx="2.4"/><path d="M12 2.5v19"/><path d="M15 9.5h3M15 14.5h3"/>`)
	IconSideBySide   = strokeIcon(`<rect x="1.8" y="3" width="5.2" height="10" rx="1.2"/><rect x="9" y="3" width="5.2" height="10" rx="1.2"/>`)
	IconSplitCurtain = strokeIcon(`<rect x="2" y="3" width="12" height="10" rx="1.4"/><path d="M8 1.8v12.4M5.4 6.5L3.9 8l1.5 1.5M10.6 6.5L12.1 8l-1.5 1.5"/>`)
	IconFolder     = strokeIcon(`<path d="M2 4.2A1.2 1.2 0 0 1 3.2 3h3l1.4 1.5h5.2A1.2 1.2 0 0 1 14 5.7v6.1a1.2 1.2 0 0 1-1.2 1.2H3.2A1.2 1.2 0 0 1 2 11.8V4.2z"/>`)
	IconPaste      = strokeIcon(`<rect x="5.2" y="2" width="5.6" height="2.4" rx="0.8"/><path d="M5.2 3.2H4a1.2 1.2 0 0 0-1.2 1.2v8.4A1.2 1.2 0 0 0 4 14h8a1.2 1.2 0 0 0 1.2-1.2V4.4A1.2 1.2 0 0 0 12 3.2h-1.2"/>`)
	IconSearch     = strokeIcon(`<circle cx="7.2" cy="7.2" r="4.6"/><path d="M10.6 10.6L13.8 13.8"/>`)
	IconCopy       = strokeIcon(`<rect x="5.2" y="5.2" width="8.3" height="8.3" rx="1.5"/><path d="M3.5 10.5H3a1 1 0 0 1-1-1V3a1 1 0 0 1 1-1h6.5a1 1 0 0 1 1 1v.5"/>`)
	IconSave       = strokeIcon(`<path d="M3.2 2.5h7.8l2.5 2.5v7.8a1.2 1.2 0 0 1-1.2 1.2H3.2A1.2 1.2 0 0 1 2 12.8V3.7a1.2 1.2 0 0 1 1.2-1.2z"/><path d="M5.2 2.5v3.6h5.2V2.5"/><path d="M4.8 13.5V9.5h6.4v4"/>`)
	IconReset      = strokeIcon(`<path d="M3.2 8a4.8 4.8 0 1 0 1.4-3.4L3 6.2"/><path d="M3 3v3.2h3.2"/>`)
	IconHistory    = strokeIcon(`<path d="M3.1 8a4.9 4.9 0 1 0 1.3-3.4L2.9 6.1"/><path d="M2.8 3.2v3h3"/><path d="M8 5.2V8l2 1.2"/>`)
	IconUndo       = strokeIcon(`<path d="M3.2 6.2h6.2a3.6 3.6 0 1 1 0 7.2H6.5"/><path d="M5.8 3.6L3.2 6.2l2.6 2.6"/>`)
	IconRedo       = strokeIcon(`<path d="M12.8 6.2H6.6a3.6 3.6 0 1 0 0 7.2h2.9"/><path d="M10.2 3.6l2.6 2.6-2.6 2.6"/>`)
	IconFilmstrip  = strokeIcon(`<rect x="2" y="3.2" width="12" height="9.6" rx="1.6"/><path d="M5.5 3.2v9.6M10.5 3.2v9.6"/>`)
	IconGrid       = strokeIcon24(`<rect x="3.5" y="3.5" width="7" height="7" rx="1.5"/><rect x="13.5" y="3.5" width="7" height="7" rx="1.5"/><rect x="3.5" y="13.5" width="7" height="7" rx="1.5"/><rect x="13.5" y="13.5" width="7" height="7" rx="1.5"/>`)
	IconFullscreen = strokeIcon(`<path d="M2.5 5.8V3.2A.7.7 0 0 1 3.2 2.5h2.6M10.2 2.5h2.6a.7.7 0 0 1 .7.7v2.6M13.5 10.2v2.6a.7.7 0 0 1-.7.7h-2.6M5.8 13.5H3.2a.7.7 0 0 1-.7-.7v-2.6"/>`)
	IconImageFrame = strokeIcon24(`<rect x="3" y="4" width="18" height="16" rx="2.6"/><circle cx="8.5" cy="9" r="1.4" fill="currentColor" stroke="none"/><path d="M4.2 17.2l4.4-4.4a1.4 1.4 0 0 1 2 0l3.2 3.2 1.8-1.8a1.4 1.4 0 0 1 2 0l2.2 2.2"/>`)
	IconMonitor    = strokeIcon24(`<rect x="2.5" y="3.5" width="19" height="13" rx="2.2"/><path d="M8.5 20.5h7M12 16.5v4"/>`)
	IconTaskbar    = strokeIcon(`<rect x="2" y="2.8" width="12" height="10.4" rx="1.6"/><path d="M2.6 10.6h10.8"/><path d="M5.6 11.9h4.8"/>`)
	IconNewWindow  = strokeIcon(`<rect x="2" y="2.8" width="12" height="10.4" rx="1.8"/><path d="M2 5.8h12"/><path d="M8 7.6v3.6M6.2 9.4h3.6"/>`)
	IconWand       = strokeIcon24(`<path d="M4 20L15.2 8.8"/><path d="M17.5 3v4M15.5 5h4M19.8 11.2v2.6M18.5 12.5h2.6M9.5 3.5v2.6M8.2 4.8h2.6"/>`)
	IconEyedropper = strokeIcon(`<path d="M10.2 2.8a1.9 1.9 0 0 1 2.7 2.7l-1.5 1.5-2.7-2.7 1.5-1.5z"/><path d="M8.1 4.9l3 3"/><path d="M8.7 5.5L3.6 10.6l-.8 2.6 2.6-.8 5.1-5.1"/>`)
	IconClipWarn   = strokeIcon(`<path d="M8 2.6L13.6 12.6H2.4L8 2.6z"/><path d="M8 6.4v2.8"/><circle cx="8" cy="11.1" r="0.55" fill="currentColor" stroke="none"/>`)
	IconRuler      = strokeIcon(`<path d="M2.4 11.2L11.2 2.4l2.4 2.4-8.8 8.8-2.4-2.4z"/><path d="M5.2 8.4l1.2 1.2M7.4 6.2l1.2 1.2M9.6 4l1.2 1.2"/>`)
	IconStraighten = strokeIcon(`<circle cx="8" cy="8" r="5.6"/><path d="M2.6 8h10.8"/><path d="M8 2.4v2.2M8 11.4v2.2"/>`)
	IconPerspV     = strokeIcon(`<path d="M4.6 2.8h6.8l1.8 10.4H2.8L4.6 2.8z"/><path d="M8 2.8v10.4" stroke-dasharray="1.6 1.6"/>`)
	IconPerspH     = strokeIcon(`<path d="M2.8 4.6l10.4-1.8v10.4L2.8 11.4V4.6z"/><path d="M2.8 8h10.4" stroke-dasharray="1.6 1.6"/>`)
	IconLock       = strokeIcon(`<rect x="3.4" y="7.2" width="9.2" height="6.2" rx="1.4"/><path d="M5.4 7.2V5.2a2.6 2.6 0 0 1 5.2 0v2"/>`)
	IconUnlock     = strokeIcon(`<rect x="3.4" y="7.2" width="9.2" height="6.2" rx="1.4"/><path d="M5.4 7.2V5.2a2.6 2.6 0 0 1 4.9-1.1"/>`)
	IconPasteGrade = strokeIcon(`<rect x="5.2" y="2" width="5.6" height="2.2" rx="0.7"/><path d="M5.2 3.1H4a1.2 1.2 0 0 0-1.2 1.2v8.5A1.2 1.2 0 0 0 4 14h8a1.2 1.2 0 0 0 1.2-1.2V4.3A1.2 1.2 0 0 0 12 3.1h-1.2"/><path d="M5.6 8.2h4.8M5.6 10.8h3.2"/>`)
	IconSettings   = strokeIcon24(`<circle cx="12" cy="12" r="3.2"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33h.08a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82v.08a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/>`)
	IconPalette    = strokeIcon24(`<path d="M12 3a9 9 0 1 0 0 18h1.3a2.2 2.2 0 0 0 2.2-2.2c0-.6-.25-1.2-.6-1.65-.3-.45-.15-1.1.3-1.4.45-.3 1.05-.3 1.65-.3h.75A3.4 3.4 0 0 0 21 12 9 9 0 0 0 12 3z"/><circle cx="7.8" cy="10.8" r="1.3" fill="currentColor" stroke="none"/><circle cx="11.2" cy="7.6" r="1.3" fill="currentColor" stroke="none"/><circle cx="15.4" cy="9" r="1.3" fill="currentColor" stroke="none"/>`)
	IconKeyboard   = strokeIcon24(`<rect x="2.5" y="5.5" width="19" height="13" rx="2.4"/><path d="M6.5 10h1M10 10h1M13.5 10h1M17 10h.5M7.5 14.5h9"/>`)

	// 10 Quick Annotation Tool Icons (CleanShot X / Apple Markup inspired)
	IconToolSelect  = strokeIcon(`<path d="M3.5 2.4l8.8 6.4-4 .6 1.8 4-1.8.8-1.8-4-3 2.6V2.4z"/>`)
	IconToolArrow   = strokeIcon(`<path d="M3.2 12.8L12.8 3.2"/><path d="M6.8 3.2h6v6"/>`)
	IconToolLine    = strokeIcon(`<path d="M3.5 12.5L12.5 3.5"/><circle cx="3.2" cy="12.8" r="1.2" fill="currentColor"/><circle cx="12.8" cy="3.2" r="1.2" fill="currentColor"/>`)
	IconToolRect    = strokeIcon(`<rect x="2.6" y="3.4" width="10.8" height="9.2" rx="1.8"/>`)
	IconToolEllipse = strokeIcon(`<ellipse cx="8" cy="8" rx="5.6" ry="4.3"/>`)
	IconToolPen     = strokeIcon(`<path d="M2.6 12.4c2.2-4.8 4.2-6.8 6-4.2 1.6 2.3 3.2.8 4.8-3.8"/>`)
	IconToolMarker  = strokeIcon(`<path d="M9.8 2.6l3.6 3.6-6.2 6.2-3.8.4.4-3.8 6-6.4z"/><path d="M2.5 13.6h5.5"/>`)
	IconToolStep    = strokeIcon(`<circle cx="8" cy="8" r="5.6"/><path d="M7.1 6.2L8.3 5.2v5.6M6.8 10.8h2.8"/>`)
	IconToolText    = strokeIcon(`<path d="M3.2 3.5h9.6M8 3.5v9M5.8 12.5h4.4"/>`)
	IconToolMosaic  = myui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="currentColor"><rect x="2" y="2" width="4" height="4" rx="0.6"/><rect x="10" y="2" width="4" height="4" rx="0.6"/><rect x="6" y="6" width="4" height="4" rx="0.6"/><rect x="2" y="10" width="4" height="4" rx="0.6"/><rect x="10" y="10" width="4" height="4" rx="0.6"/><rect x="6" y="2" width="4" height="4" fill-opacity="0.3"/><rect x="2" y="6" width="4" height="4" fill-opacity="0.3"/><rect x="10" y="6" width="4" height="4" fill-opacity="0.3"/><rect x="6" y="10" width="4" height="4" fill-opacity="0.3"/></svg>`))
	IconToolEraser  = strokeIcon(`<path d="M9.6 2.8l3.6 3.6a1.4 1.4 0 0 1 0 2l-5.4 5.4H4.2l-1.6-1.6a1.4 1.4 0 0 1 0-2l5-5.4a1.4 1.4 0 0 1 2 0z"/><path d="M6.2 6.2l3.6 3.6"/><path d="M7.8 13.8h5.6"/>`)

	// Brand mark SVG echoing the blueprint app icon
	IconBrandMark = myui.MustParseSVG([]byte(`
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none">
  <defs>
    <linearGradient id="bg" x1="0" y1="0" x2="64" y2="64" gradientUnits="userSpaceOnUse">
      <stop offset="0%" stop-color="#1E232B"/>
      <stop offset="100%" stop-color="#0E1015"/>
    </linearGradient>
    <linearGradient id="glow" x1="14" y1="12" x2="50" y2="52" gradientUnits="userSpaceOnUse">
      <stop offset="0%" stop-color="#7DD3FC"/>
      <stop offset="50%" stop-color="#38BDF8"/>
      <stop offset="100%" stop-color="#0284C7"/>
    </linearGradient>
    <linearGradient id="glass" x1="18" y1="18" x2="52" y2="52" gradientUnits="userSpaceOnUse">
      <stop offset="0%" stop-color="#2A313C" stop-opacity="0.88"/>
      <stop offset="100%" stop-color="#14171D" stop-opacity="0.94"/>
    </linearGradient>
  </defs>
  <rect x="2" y="2" width="60" height="60" rx="15" fill="url(#bg)" stroke="#FFFFFF" stroke-opacity="0.14" stroke-width="1.5"/>
  <rect x="13" y="13" width="32" height="32" rx="7" transform="rotate(-7 29 29)" fill="url(#glow)" fill-opacity="0.92"/>
  <rect x="20" y="20" width="31" height="31" rx="8" fill="url(#glass)" stroke="#BAE6FD" stroke-opacity="0.45" stroke-width="1.4"/>
  <path d="M23 25C25 22.5 29 21.5 36 21.5" stroke="#E0F2FE" stroke-opacity="0.65" stroke-width="1.5" stroke-linecap="round"/>
</svg>`))
)
