package theme

import "github.com/egoist/mygo/ui"

// Crisp 16x16 Fluent System Icons (1.4px rounded strokes matching Windows 11 Segoe Fluent Icons).
func fluentIcon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round">` +
			paths +
			`</svg>`,
	))
}

func fluentFilledIcon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="currentColor">` +
			paths +
			`</svg>`,
	))
}

var (
	IconPlay         = fluentFilledIcon(`<path d="M4.5 3.2c0-.62.68-1 1.21-.68l7.4 4.48a.79.79 0 0 1 0 1.36l-7.4 4.48A.79.79 0 0 1 4.5 12.16V3.2Z"/>`)
	IconPause        = fluentFilledIcon(`<rect x="3.8" y="2.8" width="3.1" height="10.4" rx="1"/><rect x="9.1" y="2.8" width="3.1" height="10.4" rx="1"/>`)
	IconStepBack     = fluentIcon(`<path d="M4 3.5v9"/><path d="M12 3.8 6.8 8l5.2 4.2V3.8Z"/>`)
	IconStepForward  = fluentIcon(`<path d="M12 3.5v9"/><path d="M4 3.8 9.2 8 4 12.2V3.8Z"/>`)
	IconSearch       = fluentIcon(`<circle cx="7.2" cy="7.2" r="4.7"/><path d="m10.8 10.8 3 3"/>`)
	IconPin          = fluentIcon(`<path d="m9.8 2.5 3.7 3.7-1.3 1.3-1-.3-2.5 2.5.4 1.6-1.1 1.1-2.6-2.6-2.9 2.9-.7-.7 2.9-2.9L2.1 6.5l1.1-1.1 1.6.4 2.5-2.5-.3-1 1.3-1.3Z"/>`)
	IconExport       = fluentIcon(`<path d="M8 2.5v7.5"/><path d="M5.2 5.3 8 2.5l2.8 2.8"/><path d="M3 10.5v2a1 1 0 0 0 1 1h8a1 1 0 0 0 1-1v-2"/>`)
	IconZoomIn       = fluentIcon(`<circle cx="7.2" cy="7.2" r="4.7"/><path d="m10.8 10.8 3 3"/><path d="M5.2 7.2h4M7.2 5.2v4"/>`)
	IconZoomOut      = fluentIcon(`<circle cx="7.2" cy="7.2" r="4.7"/><path d="m10.8 10.8 3 3"/><path d="M5.2 7.2h4"/>`)
	IconPlus         = fluentIcon(`<path d="M8 3v10M3 8h10"/>`)
	IconRefresh      = fluentIcon(`<path d="M13 8a5 5 0 1 1-1.4-3.5"/><path d="M13 2.8v2.7h-2.7"/>`)
	IconWarning      = fluentIcon(`<path d="M8 2.2 14 13H2L8 2.2Z"/><path d="M8 6.2v3.3"/><circle cx="8" cy="11.3" r=".5" fill="currentColor"/>`)
	IconChevronDown  = fluentIcon(`<path d="m4.2 6.2 3.8 3.8 3.8-3.8"/>`)
	IconChevronRight = fluentIcon(`<path d="m6.2 4.2 3.8 3.8-3.8 3.8"/>`)
	IconChevronLeft  = fluentIcon(`<path d="m9.8 4.2-3.8 3.8 3.8 3.8"/>`)
	IconText         = fluentIcon(`<path d="M3.5 3.5h9M8 3.5v9M5.8 12.5h4.4"/>`)
	IconFolder       = fluentIcon(`<path d="M2.2 4.2a1 1 0 0 1 1-1h3.2l1.4 1.6h5a1 1 0 0 1 1 1v6a1 1 0 0 1-1 1H3.2a1 1 0 0 1-1-1V4.2Z"/>`)
	IconCircle       = fluentFilledIcon(`<circle cx="8" cy="8" r="5"/>`)
	IconRect         = fluentFilledIcon(`<rect x="2.5" y="4.5" width="11" height="7" rx="1"/>`)
	IconPen          = fluentIcon(`<path d="m11.5 2.5 2 2-6.5 6.5-3 .8.8-3 6.7-6.3Z"/><path d="m9.8 4.2 2 2"/>`)
	IconCamera       = fluentIcon(`<rect x="2" y="4.5" width="8.5" height="7" rx="1.2"/><path d="m10.5 6.8 3.5-2v6.4l-3.5-2V6.8Z"/>`)
	IconCube3D       = fluentIcon(`<path d="M8 2.2 13.2 5v6L8 13.8 2.8 11V5L8 2.2Z"/><path d="M2.8 5 8 8l5.2-3M8 8v5.8"/>`)
	IconClose        = fluentIcon(`<path d="m4 4 8 8M12 4l-8 8"/>`)
	IconMonitor      = fluentIcon(`<rect x="2" y="2.8" width="12" height="8.2" rx="1.4"/><path d="M5.5 13.5h5M8 11v2.5"/>`)
	IconTimeline     = fluentIcon(`<rect x="2" y="3" width="12" height="10" rx="1.4"/><path d="M5 6.5h4M7 9.5h5M6 3v10"/>`)
	IconNodes        = fluentIcon(`<rect x="2" y="3" width="4.2" height="3.5" rx=".9"/><rect x="9.8" y="9.5" width="4.2" height="3.5" rx=".9"/><path d="M6.2 4.8h1.8a1.5 1.5 0 0 1 1.5 1.5v3.5a1.5 1.5 0 0 0 1.5 1.5"/>`)
	IconSliders      = fluentIcon(`<path d="M2.5 4.5h11M2.5 8h11M2.5 11.5h11"/><circle cx="5.5" cy="4.5" r="1.4" fill="#202020"/><circle cx="10.5" cy="8" r="1.4" fill="#202020"/><circle cx="6.5" cy="11.5" r="1.4" fill="#202020"/>`)
	IconEye          = fluentIcon(`<path d="M1.8 8s2.4-4 6.2-4 6.2 4 6.2 4-2.4 4-6.2 4-6.2-4-6.2-4Z"/><circle cx="8" cy="8" r="1.8"/>`)
	IconEyeOff       = fluentIcon(`<path d="M2.2 2.2 13.8 13.8"/><path d="M6.3 4.3A6.5 6.5 0 0 1 8 4c3.8 0 6.2 4 6.2 4a11 11 0 0 1-2.1 2.5M4 5.7A11 11 0 0 0 1.8 8s2.4 4 6.2 4c.8 0 1.5-.1 2.1-.4"/>`)
	IconSolo         = fluentIcon(`<path d="M3 10.5V8a5 5 0 0 1 10 0v2.5"/><rect x="2.2" y="9.5" width="2.4" height="3.5" rx=".8"/><rect x="11.4" y="9.5" width="2.4" height="3.5" rx=".8"/>`)
	IconSparkle      = fluentIcon(`<path d="M8 2.2 9.4 6.6 13.8 8 9.4 9.4 8 13.8 6.6 9.4 2.2 8 6.6 6.6 8 2.2Z"/>`)
	IconLayers       = fluentIcon(`<path d="m8 2.4 5.6 3.1L8 8.6 2.4 5.5 8 2.4Z"/><path d="m2.4 8.5 5.6 3.1 5.6-3.1"/><path d="m2.4 11.2 5.6 3.1 5.6-3.1"/>`)
	IconPlug         = fluentIcon(`<path d="M6 2.5v3M10 2.5v3M4.5 5.5h7v2.2a3.5 3.5 0 0 1-7 0V5.5Z"/><path d="M8 11.2v2.3"/>`)
	IconLock         = fluentIcon(`<rect x="3.5" y="7" width="9" height="6.5" rx="1.2"/><path d="M5.5 7V5.2a2.5 2.5 0 0 1 5 0V7"/>`)
	IconUnlock       = fluentIcon(`<rect x="3.5" y="7" width="9" height="6.5" rx="1.2"/><path d="M5.5 7V5.2a2.5 2.5 0 0 1 4.6-1.3"/>`)
	IconStopwatch    = fluentIcon(`<circle cx="8" cy="9" r="4.8"/><path d="M8 9V6.5M6.2 2.2h3.6M8 2.2v2"/>`)
	IconDiamond      = fluentFilledIcon(`<path d="M8 3 13 8 8 13 3 8Z"/>`)
	IconSettings     = fluentIcon(`<circle cx="8" cy="8" r="2.2"/><path d="M8 2.2v1.6M8 12.2v1.6M2.2 8h1.6M12.2 8h1.6M3.9 3.9l1.1 1.1M11 11l1.1 1.1M12.1 3.9 11 5M5 11l-1.1 1.1"/>`)
	IconVolumeOn     = fluentIcon(`<path d="M2.5 6.2h2.6l3.3-2.8v9.2L5.1 9.8H2.5V6.2Z"/><path d="M10.8 5.5a3.5 3.5 0 0 1 0 5M12.6 3.7a6 6 0 0 1 0 8.6"/>`)
	IconVolumeMute   = fluentIcon(`<path d="M2.5 6.2h2.6l3.3-2.8v9.2L5.1 9.8H2.5V6.2Z"/><path d="m10.5 5.8 3.5 4.4M14 5.8l-3.5 4.4"/>`)
	IconTerminal     = fluentIcon(`<rect x="2" y="3" width="12" height="10" rx="1.5"/><path d="m4.8 6.3 2.2 1.7-2.2 1.7M8.2 9.7h3"/>`)
)
