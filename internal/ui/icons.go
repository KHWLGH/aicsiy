package ui

import myui "github.com/egoist/mygo/ui"

func strokeIcon(shapes string) *myui.SVG {
	return myui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.45" stroke-linecap="round" stroke-linejoin="round">` +
			shapes + `</svg>`,
	))
}

var (
	// Window control icons
	IconWinMin     = strokeIcon(`<path d="M3.5 8.5h9"/>`)
	IconWinMax     = strokeIcon(`<rect x="3.5" y="3.5" width="9" height="9" rx="1.6"/>`)
	IconWinRestore = strokeIcon(`<rect x="3" y="5" width="7.5" height="7.5" rx="1.4"/><path d="M5.5 5V3.9A1.4 1.4 0 0 1 6.9 2.5h5.2a1.4 1.4 0 0 1 1.4 1.4v5.2a1.4 1.4 0 0 1-1.4 1.4H10.5"/>`)
	IconWinClose   = strokeIcon(`<path d="M4 4l8 8M12 4l-8 8"/>`)

	// Navigation & Zoom icons
	IconArrowLeft    = strokeIcon(`<path d="M12.5 8H3.8M7.5 4.2L3.5 8l4 3.8"/>`)
	IconChevronLeft  = strokeIcon(`<path d="M10 3.2L5.2 8 10 12.8"/>`)
	IconChevronRight = strokeIcon(`<path d="M6 3.2L10.8 8 6 12.8"/>`)
	IconMinus        = strokeIcon(`<path d="M3.5 8h9"/>`)
	IconPlus         = strokeIcon(`<path d="M8 3.5v9M3.5 8h9"/>`)
	IconInfo         = strokeIcon(`<circle cx="8" cy="8" r="6"/><path d="M8 7.2v3.6"/><circle cx="8" cy="5.1" r="0.6" fill="currentColor" stroke="none"/>`)
	IconGlobe        = strokeIcon(`<circle cx="8" cy="8" r="5.8"/><path d="M2.2 8h11.6M8 2.2c1.6 1.6 2.4 3.6 2.4 5.8s-.8 4.2-2.4 5.8c-1.6-1.6-2.4-3.6-2.4-5.8S6.4 3.8 8 2.2z"/>`)
	IconTrash        = strokeIcon(`<path d="M3 4.5h10M6 4.5V3.2A1 1 0 0 1 7 2.2h2a1 1 0 0 1 1 1v1.3M4.5 4.5l.6 8.3a1.2 1.2 0 0 0 1.2 1.1h3.4a1.2 1.2 0 0 0 1.2-1.1l.6-8.3"/>`)
	IconCheck        = strokeIcon(`<path d="M3.2 8.4L6.4 11.6L12.8 4.8"/>`)

	// Quick Edit & Tool icons
	IconCrop     = strokeIcon(`<path d="M4.5 2v9.5H14"/><path d="M2 4.5h9.5V14"/>`)
	IconRotate   = strokeIcon(`<path d="M12.8 7.5A5 5 0 1 0 11 11.8"/><path d="M12.8 3.5v4h-4"/>`)
	IconAnnotate = strokeIcon(`<path d="M11.3 2.7l2 2-7.8 7.8-2.8.8.8-2.8 7.8-7.8z"/>`)
	IconCompare  = strokeIcon(`<rect x="2.2" y="2.8" width="11.6" height="10.4" rx="1.6"/><path d="M8 2.8v10.4"/><path d="M8 5.2h3.2M8 8h3.2M8 10.8h3.2"/>`)
	IconFolder   = strokeIcon(`<path d="M2 4.2A1.2 1.2 0 0 1 3.2 3h3l1.4 1.5h5.2A1.2 1.2 0 0 1 14 5.7v6.1a1.2 1.2 0 0 1-1.2 1.2H3.2A1.2 1.2 0 0 1 2 11.8V4.2z"/>`)
	IconPin      = strokeIcon(`<path d="M9.8 2.5l3.7 3.7-2.2 2.2-.8 2.8-2.5-2.5-4.3 4.3-.7-.7 4.3-4.3-2.5-2.5 2.8-.8 2.2-2.2z"/>`)
	IconSearch   = strokeIcon(`<circle cx="7.2" cy="7.2" r="4.6"/><path d="M10.6 10.6L13.8 13.8"/>`)
	IconCopy     = strokeIcon(`<rect x="5.2" y="5.2" width="8.3" height="8.3" rx="1.5"/><path d="M3.5 10.5H3a1 1 0 0 1-1-1V3a1 1 0 0 1 1-1h6.5a1 1 0 0 1 1 1v.5"/>`)

	// Brand mark SVG echoing the blueprint app icon (tilted cyan backlight slide + smoked frosted lens)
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
