package ui

import myui "github.com/egoist/mygo/ui"

func strokeIcon(shapes string) *myui.SVG {
	return myui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round">` +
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
	IconInfo         = strokeIcon(`<circle cx="8" cy="8" r="6"/><path d="M8 7.2v3.6"/><circle cx="8" cy="5.1" r="0.6" fill="currentColor" stroke="none"/>`)
	IconGlobe        = strokeIcon(`<circle cx="8" cy="8" r="5.8"/><path d="M2.2 8h11.6M8 2.2c1.6 1.6 2.4 3.6 2.4 5.8s-.8 4.2-2.4 5.8c-1.6-1.6-2.4-3.6-2.4-5.8S6.4 3.8 8 2.2z"/>`)
	IconTrash        = strokeIcon(`<path d="M3 4.5h10M6 4.5V3.2A1 1 0 0 1 7 2.2h2a1 1 0 0 1 1 1v1.3M4.5 4.5l.6 8.3a1.2 1.2 0 0 0 1.2 1.1h3.4a1.2 1.2 0 0 0 1.2-1.1l.6-8.3"/>`)
	IconCheck        = strokeIcon(`<path d="M3.2 8.4L6.4 11.6L12.8 4.8"/>`)

	// Rotate CW & CCW + Flip H & V + Eye & Aspect Swap
	IconRotate      = strokeIcon(`<path d="M13 7.5A5.1 5.1 0 1 0 11.4 11.7"/><path d="M13 3.4v4.1H8.9"/>`)
	IconRotateCCW   = strokeIcon(`<path d="M3 7.5A5.1 5.1 0 1 1 4.6 11.7"/><path d="M3 3.4v4.1h4.1"/>`)
	IconFlipH       = strokeIcon(`<path d="M8 2.2v11.6" stroke-dasharray="1.8 1.8"/><path d="M2.2 11.5L6 4.5v7z"/><path d="M13.8 11.5L10 4.5v7z"/>`)
	IconFlipV       = strokeIcon(`<path d="M2.2 8h11.6" stroke-dasharray="1.8 1.8"/><path d="M4.5 2.2L11.5 6h-7z"/><path d="M4.5 13.8L11.5 10h-7z"/>`)
	IconEye         = strokeIcon(`<path d="M1.8 8s2.3-4.2 6.2-4.2S14.2 8 14.2 8s-2.3 4.2-6.2 4.2S1.8 8 1.8 8z"/><circle cx="8" cy="8" r="2"/>`)
	IconSwapAspect  = strokeIcon(`<path d="M3.5 5.5h9M9.8 3L12.5 5.5 9.8 8M12.5 10.5h-9M6.2 8L3.5 10.5 6.2 13"/>`)
	IconAlignCenter = strokeIcon(`<rect x="4.2" y="4.2" width="7.6" height="7.6" rx="1.4"/><path d="M8 1.8v1.6M8 12.6v1.6M1.8 8h1.6M12.6 8h1.6"/>`)

	// Quick Edit Dock & Action Icons
	IconCrop       = strokeIcon(`<path d="M4.5 2v9.5H14"/><path d="M2 4.5h9.5V14"/>`)
	IconSliders    = strokeIcon(`<path d="M2.5 4.5h11M2.5 8h11M2.5 11.5h11"/><circle cx="6" cy="4.5" r="1.5" fill="#161618"/><circle cx="10.5" cy="8" r="1.5" fill="#161618"/><circle cx="5" cy="11.5" r="1.5" fill="#161618"/>`)
	IconEditPen    = strokeIcon(`<path d="M2.5 13.4l.9-3.1L11.2 2.5a1.56 1.56 0 0 1 2.2 2.2l-7.8 7.8-3.1.9z"/><path d="M9.7 4l2.2 2.2"/>`)
	IconAnnotate   = strokeIcon(`<path d="M11.3 2.7l2 2-7.8 7.8-2.8.8.8-2.8 7.8-7.8z"/>`)
	IconCompare    = strokeIcon(`<rect x="2.2" y="2.8" width="11.6" height="10.4" rx="1.6"/><path d="M8 2.8v10.4"/><path d="M8 5.2h3.2M8 8h3.2M8 10.8h3.2"/>`)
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
	IconGrid       = strokeIcon(`<rect x="2.4" y="2.4" width="4.6" height="4.6" rx="1"/><rect x="9" y="2.4" width="4.6" height="4.6" rx="1"/><rect x="2.4" y="9" width="4.6" height="4.6" rx="1"/><rect x="9" y="9" width="4.6" height="4.6" rx="1"/>`)
	IconFullscreen = strokeIcon(`<path d="M2.5 5.8V3.2A.7.7 0 0 1 3.2 2.5h2.6M10.2 2.5h2.6a.7.7 0 0 1 .7.7v2.6M13.5 10.2v2.6a.7.7 0 0 1-.7.7h-2.6M5.8 13.5H3.2a.7.7 0 0 1-.7-.7v-2.6"/>`)
	IconImageFrame = strokeIcon(`<rect x="2" y="2.8" width="12" height="10.4" rx="2"/><circle cx="5.6" cy="6.2" r="1.05"/><path d="M2.8 11.1l2.9-2.9a1 1 0 0 1 1.4 0l2.1 2.1 1.2-1.2a1 1 0 0 1 1.4 0l1.4 1.4"/>`)
	IconNewWindow  = strokeIcon(`<rect x="2" y="2.8" width="12" height="10.4" rx="1.8"/><path d="M2 5.8h12"/><path d="M8 7.6v3.6M6.2 9.4h3.6"/>`)
	IconWand       = strokeIcon(`<path d="M2.6 13.4L10.4 5.6"/><path d="M11.6 2.2v2.4M10.4 3.4h2.4M13.2 7.2v1.8M12.3 8.1h1.8M6.8 2.4v1.8M5.9 3.3h1.8"/>`)
	IconEyedropper = strokeIcon(`<path d="M10.2 2.8a1.9 1.9 0 0 1 2.7 2.7l-1.5 1.5-2.7-2.7 1.5-1.5z"/><path d="M8.1 4.9l3 3"/><path d="M8.7 5.5L3.6 10.6l-.8 2.6 2.6-.8 5.1-5.1"/>`)
	IconClipWarn   = strokeIcon(`<path d="M8 2.6L13.6 12.6H2.4L8 2.6z"/><path d="M8 6.4v2.8"/><circle cx="8" cy="11.1" r="0.55" fill="currentColor" stroke="none"/>`)
	IconRuler      = strokeIcon(`<path d="M2.4 11.2L11.2 2.4l2.4 2.4-8.8 8.8-2.4-2.4z"/><path d="M5.2 8.4l1.2 1.2M7.4 6.2l1.2 1.2M9.6 4l1.2 1.2"/>`)
	IconStraighten = strokeIcon(`<circle cx="8" cy="8" r="5.6"/><path d="M2.6 8h10.8"/><path d="M8 2.4v2.2M8 11.4v2.2"/>`)
	IconPerspV     = strokeIcon(`<path d="M4.6 2.8h6.8l1.8 10.4H2.8L4.6 2.8z"/><path d="M8 2.8v10.4" stroke-dasharray="1.6 1.6"/>`)
	IconPerspH     = strokeIcon(`<path d="M2.8 4.6l10.4-1.8v10.4L2.8 11.4V4.6z"/><path d="M2.8 8h10.4" stroke-dasharray="1.6 1.6"/>`)
	IconLock       = strokeIcon(`<rect x="3.4" y="7.2" width="9.2" height="6.2" rx="1.4"/><path d="M5.4 7.2V5.2a2.6 2.6 0 0 1 5.2 0v2"/>`)
	IconUnlock     = strokeIcon(`<rect x="3.4" y="7.2" width="9.2" height="6.2" rx="1.4"/><path d="M5.4 7.2V5.2a2.6 2.6 0 0 1 4.9-1.1"/>`)
	IconPasteGrade = strokeIcon(`<rect x="5.2" y="2" width="5.6" height="2.2" rx="0.7"/><path d="M5.2 3.1H4a1.2 1.2 0 0 0-1.2 1.2v8.5A1.2 1.2 0 0 0 4 14h8a1.2 1.2 0 0 0 1.2-1.2V4.3A1.2 1.2 0 0 0 12 3.1h-1.2"/><path d="M5.6 8.2h4.8M5.6 10.8h3.2"/>`)
	IconSettings   = strokeIcon(`<circle cx="8" cy="8" r="2"/><path d="M12.93 10a1.1 1.1 0 0 0 .22 1.21l.04.04a1.33 1.33 0 1 1-1.89 1.89l-.04-.04a1.1 1.1 0 0 0-1.21-.22 1.1 1.1 0 0 0-.67 1.01V14a1.33 1.33 0 1 1-2.66 0v-.06a1.1 1.1 0 0 0-.72-1.01 1.1 1.1 0 0 0-1.21.22l-.04.04a1.33 1.33 0 1 1-1.89-1.89l.04-.04a1.1 1.1 0 0 0 .22-1.21 1.1 1.1 0 0 0-1.01-.67H2a1.33 1.33 0 1 1 0-2.66h.06a1.1 1.1 0 0 0 1.01-.72 1.1 1.1 0 0 0-.22-1.21l-.04-.04a1.33 1.33 0 1 1 1.89-1.89l.04.04a1.1 1.1 0 0 0 1.21.22H6a1.1 1.1 0 0 0 .67-1.01V2a1.33 1.33 0 1 1 2.66 0v.06a1.1 1.1 0 0 0 .67 1.01 1.1 1.1 0 0 0 1.21-.22l.04-.04a1.33 1.33 0 1 1 1.89 1.89l-.04.04a1.1 1.1 0 0 0-.22 1.21V6a1.1 1.1 0 0 0 1.01.67H14a1.33 1.33 0 1 1 0 2.66h-.06a1.1 1.1 0 0 0-1.01.67z"/>`)
	IconPalette    = strokeIcon(`<path d="M8 2.2a5.8 5.8 0 1 0 0 11.6h.8a1.4 1.4 0 0 0 1.4-1.4c0-.4-.2-.8-.4-1.1-.2-.3-.1-.7.2-.9.3-.2.7-.2 1.1-.2h.5a2.2 2.2 0 0 0 2.2-2.2A5.8 5.8 0 0 0 8 2.2z"/><circle cx="5.4" cy="7.2" r="0.7" fill="currentColor" stroke="none"/><circle cx="7.4" cy="5.2" r="0.7" fill="currentColor" stroke="none"/><circle cx="10.2" cy="5.8" r="0.7" fill="currentColor" stroke="none"/>`)
	IconKeyboard   = strokeIcon(`<rect x="1.8" y="3.8" width="12.4" height="8.4" rx="1.6"/><path d="M4.2 6.8h.8M6.6 6.8h.8M9 6.8h.8M11.4 6.8h.4M4.2 9.4h1.4M7.2 9.4h4.6"/>`)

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
