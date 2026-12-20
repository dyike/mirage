package ui

import (
	"fmt"
	"image/color"
	"log"
	"runtime"
	"sync"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage/internal/connection"
)

// Colours of the design (adaptive light/dark library, dark session chrome).
type uiPalette struct {
	ground, editor, sidebar, surface color.NRGBA
	ink, muted, line, divider, field color.NRGBA
	accent, online, offline          color.NRGBA
	viewTrack, statusBg, statusInk   color.NRGBA
	protoBadge                       map[string][2]uint32
}

var lightPalette = uiPalette{
	ground:    theme.RGB(0xFFFFFF),
	editor:    theme.RGB(0xF2F2F7),
	sidebar:   theme.RGB(0xF5F5F7),
	surface:   theme.RGB(0xFFFFFF),
	ink:       theme.RGB(0x1C1C1E),
	muted:     theme.RGB(0x636366),
	line:      theme.RGB(0xD1D1D6),
	divider:   theme.RGB(0xE5E5EA),
	field:     theme.RGB(0xE5E5EA),
	accent:    theme.RGB(0x007AFF),
	online:    theme.RGB(0x34C759),
	offline:   theme.RGB(0x8E8E93),
	viewTrack: theme.RGB(0xE5E5EA),
	statusBg:  theme.RGB(0xFBEDE7),
	statusInk: theme.RGB(0x8A2E12),
	protoBadge: map[string][2]uint32{
		connection.ProtocolMac: {0x1F4F99, 0xE2EAF6},
		connection.ProtocolSSH: {0x276058, 0xDDF1EC},
		connection.ProtocolRDP: {0x8A3F0E, 0xF7E7D9},
		connection.ProtocolVNC: {0x33373D, 0xE8E7E3},
	},
}

var darkPalette = uiPalette{
	ground:    theme.RGB(0x000000),
	editor:    theme.RGB(0x14161A),
	sidebar:   theme.RGB(0x16181D),
	surface:   theme.RGB(0x1C1E24),
	ink:       theme.RGB(0xF5F6F8),
	muted:     theme.RGB(0x9BA1AB),
	line:      theme.RGB(0x2E333B),
	divider:   theme.RGB(0x272B33),
	field:     theme.RGB(0x24272F),
	accent:    theme.RGB(0x0A84FF),
	online:    theme.RGB(0x3FB971),
	offline:   theme.RGB(0x6E747E),
	viewTrack: theme.RGB(0x23272E),
	statusBg:  theme.RGB(0x3A211B),
	statusInk: theme.RGB(0xF5B5A2),
	protoBadge: map[string][2]uint32{
		connection.ProtocolMac: {0x9EC5FF, 0x1D2D44},
		connection.ProtocolSSH: {0x8EE0CC, 0x19332D},
		connection.ProtocolRDP: {0xF7B88B, 0x3B2518},
		connection.ProtocolVNC: {0xD4D7DD, 0x2B2F36},
	},
}

var (
	activeDarkTheme bool
	colGround       = lightPalette.ground
	colEditor       = lightPalette.editor
	colSidebar      = lightPalette.sidebar
	colSurface      = lightPalette.surface
	colInk          = lightPalette.ink
	colMuted        = lightPalette.muted
	colLine         = lightPalette.line
	colDivider      = lightPalette.divider
	colField        = lightPalette.field
	colAccent       = lightPalette.accent
	colOnline       = lightPalette.online
	colOffline      = lightPalette.offline
	colViewTrack    = lightPalette.viewTrack
	colStatusBg     = lightPalette.statusBg
	colStatusInk    = lightPalette.statusInk
	colChrome       = theme.RGB(0x1B1C1F) // session toolbar and panels
	colChromeHi     = theme.RGB(0x4A4E57) // pressed tool
	colChromeKey    = theme.RGB(0x2C2E33)
	colOnChrome     = theme.RGB(0xF2F2F0)
	colChromeDim    = theme.RGB(0xA3A6AD)
	colWhite        = theme.RGB(0xFFFFFF)
)

// Window navigation follows the app appearance independently of the remote
// canvas and terminal palette. Overlay controls retain their dark surfaces.
type sessionNavigationColors struct {
	bar, sidebar, field, selected, ink, muted, divider color.NRGBA
}

func overlayNavigationColors() sessionNavigationColors {
	return sessionNavigationColors{
		bar: colChrome, sidebar: colChrome, field: colChromeKey, selected: colChromeHi,
		ink: colOnChrome, muted: colChromeDim, divider: colChromeKey,
	}
}

func (a *App) navigationColors() sessionNavigationColors {
	if !a.unifiedNavigation() {
		return overlayNavigationColors()
	}
	bar := colEditor
	if !activeDarkTheme {
		// Give light-mode titlebar chrome enough contrast so white capsule pills pop clearly.
		bar = theme.RGB(0xEAEAEF)
	}
	return sessionNavigationColors{
		bar: bar, sidebar: colSidebar, field: colSurface, selected: colField,
		ink: colInk, muted: colMuted, divider: colLine,
	}
}

// Protocol badge colours: ink and background.
var protoBadge = lightPalette.protoBadge

func applyTheme(dark bool) {
	if activeDarkTheme == dark {
		return
	}
	activeDarkTheme = dark
	p := lightPalette
	if dark {
		p = darkPalette
		theme.Apply(theme.Dark())
	} else {
		theme.Apply(theme.Light())
	}
	colGround = p.ground
	colEditor = p.editor
	colSidebar = p.sidebar
	colSurface = p.surface
	colInk = p.ink
	colMuted = p.muted
	colLine = p.line
	colDivider = p.divider
	colField = p.field
	colAccent = p.accent
	colOnline = p.online
	colOffline = p.offline
	colViewTrack = p.viewTrack
	colStatusBg = p.statusBg
	colStatusInk = p.statusInk
	protoBadge = p.protoBadge
}

var protoLabel = map[string]string{
	connection.ProtocolMac: "Screen Sharing",
	connection.ProtocolVNC: "VNC",
	connection.ProtocolRDP: "Remote Desktop",
	connection.ProtocolSSH: "SSH",
}

func protoIcon(proto string) string {
	switch proto {
	case connection.ProtocolMac:
		return "os-mac"
	case connection.ProtocolVNC:
		return "os-linux"
	case connection.ProtocolRDP:
		return "os-windows"
	case connection.ProtocolSSH:
		return "terminal"
	default:
		return "monitor"
	}
}

// Icons drawn as 24×24 strokes, like the design.
var iconPaths = map[string]string{
	"check":               `<path d="m4 12 5 5L20 6"/>`,
	"os-mac":              `<path d="M16.5 12.6c0-2.1 1.7-3.2 1.8-3.3-1-1.4-2.5-1.6-3-1.7-1.3-.1-2.5.8-3.2.8-.7 0-1.7-.8-2.8-.7-1.4 0-2.8.8-3.5 2.1-1.5 2.6-.4 6.5 1.1 8.6.7 1 1.6 2.2 2.7 2.1 1.1 0 1.5-.7 2.8-.7 1.3 0 1.7.7 2.8.7 1.2 0 1.9-1 2.6-2.1.8-1.2 1.2-2.4 1.2-2.4-.1 0-2.5-.9-2.5-3.4ZM14.4 6.2c.6-.7 1-1.7.9-2.7-.9 0-1.9.6-2.5 1.3-.5.6-1 1.6-.9 2.6 1 .1 2-.5 2.5-1.2Z" fill="#000" stroke="none"/>`,
	"os-linux":            `<path d="M12 3.5c-2.5 0-4 1.8-4 4.2 0 1.2-.2 2.2-.9 3.4-.9 1.5-1.6 3.1-1.6 4.7 0 2.5 1.8 4.2 4.1 4.5h4.8c2.3-.3 4.1-2 4.1-4.5 0-1.6-.7-3.2-1.6-4.7-.7-1.2-.9-2.2-.9-3.4 0-2.4-1.5-4.2-4-4.2Z"/><path d="M10.4 7.3h.01M13.6 7.3h.01"/><path d="M10.6 9.5c.8.6 2 .6 2.8 0"/><path d="M9.2 13.4c-.6 1.2-.6 3.2.5 4.4.7.7 1.5 1 2.3 1s1.6-.3 2.3-1c1.1-1.2 1.1-3.2.5-4.4"/><path d="M7.5 20.5h3M13.5 20.5h3"/>`,
	"os-windows":          `<rect x="3.5" y="3.5" width="7.6" height="7.6" rx="1" fill="#000" stroke="none"/><rect x="12.9" y="3.5" width="7.6" height="7.6" rx="1" fill="#000" stroke="none"/><rect x="3.5" y="12.9" width="7.6" height="7.6" rx="1" fill="#000" stroke="none"/><rect x="12.9" y="12.9" width="7.6" height="7.6" rx="1" fill="#000" stroke="none"/>`,
	"sessions":            `<rect x="8" y="8" width="13" height="12" rx="2"/><path d="M16 8V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h3"/>`,
	"copy":                `<rect x="8" y="8" width="12" height="13" rx="2"/><path d="M16 8V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h3"/>`,
	"paste":               `<rect x="8" y="3" width="8" height="4" rx="1"/><path d="M8 5H6a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7a2 2 0 0 0-2-2h-2M8 12h8M8 16h6"/>`,
	"terminal":            `<rect x="3" y="4" width="18" height="16" rx="2"/><path d="m6 8 4 4-4 4m7 0h5"/>`,
	"info":                `<circle cx="12" cy="12" r="9"/><path d="M12 11v6M12 7h.01"/>`,
	"help":                `<circle cx="12" cy="12" r="9"/><path d="M9.5 9a2.5 2.5 0 0 1 5 0c0 2-2.5 2-2.5 4M12 17h.01"/>`,
	"pin":                 `<path d="m16 3 5 5-4 1-4 4v4l-6-6h4l4-4zM9 15l-6 6"/>`,
	"pip":                 `<rect x="2.5" y="4" width="19" height="16" rx="2"/><rect x="11.5" y="11.5" width="7.5" height="5.5" rx="1" fill="#000" stroke="none"/>`,
	"zoom":                `<circle cx="10.5" cy="10.5" r="7"/><path d="m16 16 5 5M7 10.5h7M10.5 7v7"/>`,
	"reset-zoom":          `<path d="M4 10a8 8 0 1 1 .8 6M4 4v6h6"/>`,
	"sliders":             `<path d="M3 7h8m5 0h5M3 17h3m5 0h10"/><circle cx="13.5" cy="7" r="2.5"/><circle cx="8.5" cy="17" r="2.5"/>`,
	"toolbar":             `<circle cx="8" cy="8" r="1.5"/><circle cx="16" cy="8" r="1.5"/><circle cx="8" cy="16" r="1.5"/><circle cx="16" cy="16" r="1.5"/>`,
	"hide-toolbar":        `<path d="m6 15 6-6 6 6"/>`,
	"hide-toolbar-right":  `<path d="m9 6 6 6-6 6"/>`,
	"hide-toolbar-left":   `<path d="m15 6-6 6 6 6"/>`,
	"hide-toolbar-bottom": `<path d="m6 9 6 6 6-6"/>`,
	"sidebar":             `<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M9 4v16M5.5 8h1M5.5 12h1M5.5 16h1"/>`,
	"monitor":             `<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/>`,
	"keyboard-keys":       `<path d="M2.5 6.5h2m3.5 0h2m3.5 0h2m3.5 0h2M5.25 11.5h2m3.5 0h2m3.5 0h2M6 17h12"/>`,
	"keyboard":            `<rect x="2.5" y="6" width="19" height="12" rx="2"/><path d="M6 10h.01M9 10h.01M12 10h.01M15 10h.01M18 10h.01M7 14h10"/>`,
	"key-enter":           `<path d="M20 4v8H4m5-5-5 5 5 5"/>`,
	"key-backspace":       `<path d="M9 5h12v14H9l-7-7 7-7Zm4 4 5 6m0-6-5 6"/>`,
	"key-shift":           `<path d="m12 3 9 9h-6v9H9v-9H3l9-9Z"/>`,
	"key-command":         `<path d="M8 8V5a3 3 0 1 0-3 3h14a3 3 0 1 0-3-3v14a3 3 0 1 0 3-3H5a3 3 0 1 0 3 3V8Z"/>`,
	"key-control":         `<path d="m5 15 7-7 7 7"/>`,
	"key-option":          `<path d="M3 6h6l6 12h6M15 6h6"/>`,
	"trackpad":            `<rect x="3" y="4" width="18" height="16" rx="3"/><path d="M3 15h18M12 15v5"/>`,
	"hand":                `<path d="M9 11V5a1.5 1.5 0 0 1 3 0v5M12 10V8.5a1.5 1.5 0 0 1 3 0V11M15 10.5a1.5 1.5 0 0 1 3 0V15a6 6 0 0 1-6 6h-.5a6 6 0 0 1-4.6-2.2L4.5 16a1.6 1.6 0 0 1 2.4-2L9 15.5"/>`,
	"waveform":            `<path d="M2 10v4M7 6v12M12 2v20M17 7v10M22 10v4"/>`,
	"mic":                 `<rect x="9" y="2" width="6" height="13" rx="3"/><path d="M5 10v2a7 7 0 0 0 14 0v-2M12 19v3M9 22h6"/>`,
	"hidekbd":             `<rect x="2.5" y="3" width="19" height="11" rx="2"/><path d="M6 7h.01M10 7h.01M14 7h.01M18 7h.01M8 10.5h8M9 18l3 3 3-3"/>`,
	"close":               `<path d="M6 6l12 12M18 6L6 18"/>`,
	"trash":               `<path d="M3 6h18M8 6V4a1 1 0 0 1 1-1h6a1 1 0 0 1 1 1v2m-9 0h10l-1 14a1 1 0 0 1-1 1H9a1 1 0 0 1-1-1L7 6Z"/>`,
	"disconnect":          `<path d="M10 4H4v16h6M10 12h11m-4-4 4 4-4 4"/>`,
	"plus":                `<path d="M12 5v14M5 12h14"/>`,
	"more":                `<circle cx="5.5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="18.5" cy="12" r="1"/>`,
	"search":              `<circle cx="11" cy="11" r="7"/><path d="M20 20l-3.5-3.5"/>`,
	"refresh":             `<path d="M20 11a8 8 0 1 0-2.3 5.7M20 5v6h-6"/>`,
	"folder":              `<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`,
	"nearby":              `<path d="M5 12a7 7 0 0 1 14 0M8.5 12a3.5 3.5 0 0 1 7 0M12 13v7"/><circle cx="12" cy="12" r="1"/>`,
	"shield":              `<path d="M12 3 5 6v5c0 4.4 2.9 8.2 7 10 4.1-1.8 7-5.6 7-10V6z"/>`,
	"settings":            `<circle cx="12" cy="12" r="3"/><path d="m9 3 1-1h4l1 3 3 2 3-.5 1 4-2 2v3l1 2-3 3-3-1-3 1-1 2H7l-1-3-3-2 .5-3L1 13l1-4 3-1 2-3z"/>`,
	"globe":               `<circle cx="12" cy="12" r="9"/><path d="M3.6 9h16.8M3.6 15h16.8M12 3a13 13 0 0 1 0 18M12 3a13 13 0 0 0 0 18"/>`,
	"workspace":           `<rect x="4" y="7.5" width="16" height="12.5" rx="2.5"/><path d="M7.5 4.5h9"/>`,
	"agent-agy":           `<path d="M17.414 17.836Q16.523 16.523 15.844 15.305Q15.188 14.086 14.344 13.289Q13.477 12.492 12.07 12.469Q10.641 12.492 9.797 13.289Q8.953 14.086 8.297 15.305Q7.617 16.523 6.727 17.836Q5.836 19.148 4.312 20.227Q3.891 20.531 3.445 20.602Q3 20.672 2.695 20.531Q2.414 20.367 2.461 19.992Q2.508 19.617 3.094 19.031Q3.938 18.211 4.523 17.109Q5.133 16.008 5.602 14.719Q6.047 13.43 6.445 12.07Q6.82 10.711 7.195 9.398Q7.547 8.086 7.992 6.914Q8.414 5.766 8.977 4.875Q9.539 3.984 10.289 3.492Q11.039 2.977 12.07 2.977Q13.078 2.977 13.852 3.492Q14.602 3.984 15.164 4.875Q15.727 5.766 16.148 6.914Q16.57 8.086 16.945 9.398Q17.32 10.711 17.695 12.07Q18.07 13.43 18.539 14.719Q18.984 16.008 19.594 17.109Q20.203 18.211 21.023 19.031Q21.562 19.57 21.609 19.945Q21.656 20.32 21.375 20.484Q21.094 20.648 20.672 20.578Q20.25 20.531 19.828 20.227Q18.305 19.148 17.414 17.836Z" fill="#000" stroke="none"/>`,
	"agent-codex":         `<path d="M 22.2819 9.8211 C 22.8247763 8.1862353 22.6368537 6.396725 21.7662 4.9103 C 20.4570885 2.631633 17.8259794 1.4595208 15.2564 2.0103 C 13.808329 0.3995277 11.6111651 -0.3167557 9.4919809 0.1310784 C 7.3727967 0.5789124 5.6532786 2.122884 4.9807 4.1818 C 3.2928034 4.5279192 1.8359752 5.5847273 0.983 7.0818 C -0.3404341 9.3568411 -0.0400906 12.226664 1.7257 14.1784 C 1.1808155 15.8124986 1.3670487 17.6021959 2.2367 19.0891 C 3.5474532 21.3685811 6.180305 22.540646 8.7513 21.9892 C 9.8948383 23.2769626 11.5377157 24.009673 13.2599 24 C 15.8937384 24.0024236 18.2271138 22.3021377 19.0317 19.7942 C 20.7193622 19.4474844 22.1759797 18.3907928 23.0294 16.8941 C 24.3368029 14.6230652 24.0351465 11.7687699 22.2819 9.8212 L 22.2819 9.8211 Z M 13.2599 22.4292 C 12.2086176 22.430864 11.1903011 22.0623951 10.3835 21.3884 L 10.5254 21.308 L 15.3037 18.5498 C 15.5456463 18.4079018 15.6948865 18.1489832 15.6964 17.8685 L 15.6964 11.1316 L 17.7164 12.3002 C 17.7366519 12.310461 17.7507756 12.3297881 17.7544 12.3522 L 17.7544 17.9348 C 17.7491194 20.414837 15.7399371 22.4239746 13.2599 22.4292 Z M 3.5992 18.3038 C 3.0719725 17.3934203 2.882672 16.3262767 3.0646 15.2901 L 3.2066 15.3753 L 7.9896 18.1335 C 8.2305873 18.2749092 8.5292127 18.2749092 8.7702 18.1335 L 14.613 14.765 L 14.613 17.0974 C 14.611888 17.1218894 14.5996639 17.1445335 14.5798 17.1589 L 9.74 19.9502 C 7.589341 21.189138 4.8416181 20.4524504 3.5992 18.3038 Z M 2.3408 7.8956 C 2.8716834 6.979369 3.7096324 6.2805291 4.7063 5.9228 L 4.7063 11.6 C 4.7026368 11.8793443 4.8512652 12.1385531 5.0942 12.2765 L 10.9086 15.6308 L 8.8885 16.7993 C 8.8663009 16.8110869 8.8396991 16.8110869 8.8175 16.7993 L 3.9872 14.0128 C 1.8408159 12.7686447 1.1046934 10.0230294 2.3408 7.872 L 2.3408 7.8956 Z M 18.9371 11.7514 L 13.1038 8.364 L 15.1192 7.2 C 15.1413991 7.1882131 15.1680009 7.1882131 15.1902 7.2 L 20.0205 9.9913 C 21.5281238 10.8612194 22.3978992 12.5234354 22.2531057 14.2580028 C 22.1083123 15.9925702 20.974987 17.4875769 19.344 18.0955 L 19.344 12.4183 C 19.3354792 12.1397415 19.1808188 11.8862809 18.937 11.7513 L 18.9371 11.7514 Z M 20.9478 8.7283 L 20.8058 8.6431 L 16.0323 5.8613 C 15.7898333 5.7190123 15.4893667 5.7190123 15.2469 5.8613 L 9.409 9.2297 L 9.409 6.8974 C 9.4064669 6.8732422 9.4173674 6.8496372 9.4374 6.8359 L 14.2677 4.0493 C 15.7789777 3.1786744 17.6572772 3.2599171 19.0877365 4.2577824 C 20.5181958 5.2556478 21.243075 6.9903408 20.9479 8.7093 L 20.9478 8.7283 Z M 8.3065 12.863 L 6.2865 11.6992 C 6.2660412 11.6868815 6.2521173 11.6661056 6.2485 11.6425 L 6.2485 6.0742 C 6.2507696 4.3303879 7.2604882 2.7449295 8.8397409 2.0054384 C 10.4189935 1.2659473 12.2833348 1.5056159 13.6242 2.6205 L 13.4822 2.701 L 8.704 5.459 C 8.4620537 5.6008982 8.3128135 5.8598168 8.3113 6.1403 L 8.3065 12.863 Z M 9.4041 10.4976 L 12.0061 8.9978 L 14.613 10.4976 L 14.613 13.497 L 12.0156 14.9967 L 9.4089 13.497 L 9.4041 10.4976 Z" fill="#000" stroke="none"/>`,
	"agent-claude":        `<path d="m4.7144 15.9555 4.7174-2.6471.079-.2307-.079-.1275h-.2307l-.7893-.0486-2.6956-.0729-2.3375-.0971-2.2646-.1214-.5707-.1215-.5343-.7042.0546-.3522.4797-.3218.686.0608 1.5179.1032 2.2767.1578 1.6514.0972 2.4468.255h.3886l.0546-.1579-.1336-.0971-.1032-.0972L6.973 9.8356l-2.55-1.6879-1.3356-.9714-.7225-.4918-.3643-.4614-.1578-1.0078.6557-.7225.8803.0607.2246.0607.8925.686 1.9064 1.4754 2.4893 1.8336.3643.3035.1457-.1032.0182-.0728-.164-.2733-1.3539-2.4467-1.445-2.4893-.6435-1.032-.17-.6194c-.0607-.255-.1032-.4674-.1032-.7285L6.287.1335 6.6997 0l.9957.1336.419.3642.6192 1.4147 1.0018 2.2282 1.5543 3.0296.4553.8985.2429.8318.091.255h.1579v-.1457l.1275-1.706.2368-2.0947.2307-2.6957.0789-.7589.3764-.9107.7468-.4918.5828.2793.4797.686-.0668.4433-.2853 1.8517-.5586 2.9021-.3643 1.9429h.2125l.2429-.2429.9835-1.3053 1.6514-2.0643.7286-.8196.85-.9046.5464-.4311h1.0321l.759 1.1293-.34 1.1657-1.0625 1.3478-.8804 1.1414-1.2628 1.7-.7893 1.36.0729.1093.1882-.0183 2.8535-.607 1.5421-.2794 1.8396-.3157.8318.3886.091.3946-.3278.8075-1.967.4857-2.3072.4614-3.4364.8136-.0425.0304.0486.0607 1.5482.1457.6618.0364h1.621l3.0175.2247.7892.522.4736.6376-.079.4857-1.2142.6193-1.6393-.3886-3.825-.9107-1.3113-.3279h-.1822v.1093l1.0929 1.0686 2.0035 1.8092 2.5075 2.3314.1275.5768-.3218.4554-.34-.0486-2.2039-1.6575-.85-.7468-1.9246-1.621h-.1275v.17l.4432.6496 2.3436 3.5214.1214 1.0807-.17.3521-.6071.2125-.6679-.1214-1.3721-1.9246L14.38 17.959l-1.1414-1.9428-.1397.079-.674 7.2552-.3156.3703-.7286.2793-.6071-.4614-.3218-.7468.3218-1.4753.3886-1.9246.3157-1.53.2853-1.9004.17-.6314-.0121-.0425-.1397.0182-1.4328 1.9672-2.1796 2.9446-1.7243 1.8456-.4128.164-.7164-.3704.0667-.6618.4008-.5889 2.386-3.0357 1.4389-1.882.929-1.0868-.0062-.1579h-.0546l-6.3385 4.1164-1.1293.1457-.4857-.4554.0608-.7467.2307-.2429 1.9064-1.3114Z" fill="#000" stroke="none"/>`,
	"agent-pi":            `<path d="M1.5 1.5H17.25V12H12V17.25H6.75V22.5H1.5ZM6.75 6.75V12H12V6.75ZM17.25 12H22.5V22.5H17.25Z" fill="#000" fill-rule="evenodd" stroke="none"/>`,
	"agent-opencode":      `<path d="M16.195 5.695H7.805V18.305H16.195ZM20.391 22.5H3.609V1.5H20.391Z" fill="#000" fill-rule="evenodd" stroke="none"/>`,
	"agent-gemini":        `<path d="M12 2 C12.6 7.4 16.6 11.4 22 12 C16.6 12.6 12.6 16.6 12 22 C11.4 16.6 7.4 12.6 2 12 C7.4 11.4 11.4 7.4 12 2 Z" fill="#000" stroke="none"/>`,
	"lang-neovim":         `<path d="M2.214 4.954v13.615L7.655 24V10.314L3.312 3.845 2.214 4.954zm4.999 17.98l-4.557-4.548V5.136l.59-.596 3.967 5.908v12.485zm14.573-4.457l-.862.937-4.24-6.376V0l5.068 5.092.034 13.385zM7.431.001l12.998 19.835-3.637 3.637L3.787 3.683 7.43 0z" fill="#000" stroke="none"/>`,
	"lang-python":         `<path d="M14.25.18l.9.2.73.26.59.3.45.32.34.34.25.34.16.33.1.3.04.26.02.2-.01.13V8.5l-.05.63-.13.55-.21.46-.26.38-.3.31-.33.25-.35.19-.35.14-.33.1-.3.07-.26.04-.21.02H8.77l-.69.05-.59.14-.5.22-.41.27-.33.32-.27.35-.2.36-.15.37-.1.35-.07.32-.04.27-.02.21v3.06H3.17l-.21-.03-.28-.07-.32-.12-.35-.18-.36-.26-.36-.36-.35-.46-.32-.59-.28-.73-.21-.88-.14-1.05-.05-1.23.06-1.22.16-1.04.24-.87.32-.71.36-.57.4-.44.42-.33.42-.24.4-.16.36-.1.32-.05.24-.01h.16l.06.01h8.16v-.83H6.18l-.01-2.75-.02-.37.05-.34.11-.31.17-.28.25-.26.31-.23.38-.2.44-.18.51-.15.58-.12.64-.1.71-.06.77-.04.84-.02 1.27.05zm-6.3 1.98l-.23.33-.08.41.08.41.23.34.33.22.41.09.41-.09.33-.22.23-.34.08-.41-.08-.41-.23-.33-.33-.22-.41-.09-.41.09zm13.09 3.95l.28.06.32.12.35.18.36.27.36.35.35.47.32.59.28.73.21.88.14 1.04.05 1.23-.06 1.23-.16 1.04-.24.86-.32.71-.36.57-.4.45-.42.33-.42.24-.4.16-.36.09-.32.05-.24.02-.16-.01h-8.22v.82h5.84l.01 2.76.02.36-.05.34-.11.31-.17.29-.25.25-.31.24-.38.2-.44.17-.51.15-.58.13-.64.09-.71.07-.77.04-.84.01-1.27-.04-1.07-.14-.9-.2-.73-.25-.59-.3-.45-.33-.34-.34-.25-.34-.16-.33-.1-.3-.04-.25-.02-.2.01-.13v-5.34l.05-.64.13-.54.21-.46.26-.38.3-.32.33-.24.35-.2.35-.14.33-.1.3-.06.26-.04.21-.02.13-.01h5.84l.69-.05.59-.14.5-.21.41-.28.33-.32.27-.35.2-.36.15-.36.1-.35.07-.32.04-.28.02-.21V6.07h2.09l.14.01zm-6.47 14.25l-.23.33-.08.41.08.41.23.33.33.23.41.08.41-.08.33-.23.23-.33.08-.41-.08-.41-.23-.33-.33-.23-.41-.08-.41.08z" fill="#000" stroke="none"/>`,
	"lang-node":           `<path d="M11.998,24c-0.321,0-0.641-0.084-0.922-0.247l-2.936-1.737c-0.438-0.245-0.224-0.332-0.08-0.383 c0.585-0.203,0.703-0.25,1.328-0.604c0.065-0.037,0.151-0.023,0.218,0.017l2.256,1.339c0.082,0.045,0.197,0.045,0.272,0l8.795-5.076 c0.082-0.047,0.134-0.141,0.134-0.238V6.921c0-0.099-0.053-0.192-0.137-0.242l-8.791-5.072c-0.081-0.047-0.189-0.047-0.271,0 L3.075,6.68C2.99,6.729,2.936,6.825,2.936,6.921v10.15c0,0.097,0.054,0.189,0.139,0.235l2.409,1.392 c1.307,0.654,2.108-0.116,2.108-0.89V7.787c0-0.142,0.114-0.253,0.256-0.253h1.115c0.139,0,0.255,0.112,0.255,0.253v10.021 c0,1.745-0.95,2.745-2.604,2.745c-0.508,0-0.909,0-2.026-0.551L2.28,18.675c-0.57-0.329-0.922-0.945-0.922-1.604V6.921 c0-0.659,0.353-1.275,0.922-1.603l8.795-5.082c0.557-0.315,1.296-0.315,1.848,0l8.794,5.082c0.57,0.329,0.924,0.944,0.924,1.603 v10.15c0,0.659-0.354,1.273-0.924,1.604l-8.794,5.078C12.643,23.916,12.324,24,11.998,24z M19.099,13.993 c0-1.9-1.284-2.406-3.987-2.763c-2.731-0.361-3.009-0.548-3.009-1.187c0-0.528,0.235-1.233,2.258-1.233 c1.807,0,2.473,0.389,2.747,1.607c0.024,0.115,0.129,0.199,0.247,0.199h1.141c0.071,0,0.138-0.031,0.186-0.081 c0.048-0.054,0.074-0.123,0.067-0.196c-0.177-2.098-1.571-3.076-4.388-3.076c-2.508,0-4.004,1.058-4.004,2.833 c0,1.925,1.488,2.457,3.895,2.695c2.88,0.282,3.103,0.703,3.103,1.269c0,0.983-0.789,1.402-2.642,1.402 c-2.327,0-2.839-0.584-3.011-1.742c-0.02-0.124-0.126-0.215-0.253-0.215h-1.137c-0.141,0-0.254,0.112-0.254,0.253 c0,1.482,0.806,3.248,4.655,3.248C17.501,17.007,19.099,15.91,19.099,13.993z" fill="#000" stroke="none"/>`,
	"lang-bun":            `<path d="M12 22.596c6.628 0 12-4.338 12-9.688 0-3.318-2.057-6.248-5.219-7.986-1.286-.715-2.297-1.357-3.139-1.89C14.058 2.025 13.08 1.404 12 1.404c-1.097 0-2.334.785-3.966 1.821a49.92 49.92 0 0 1 -2.816 1.697C2.057 6.66 0 9.59 0 12.908c0 5.35 5.372 9.687 12 9.687v.001ZM10.599 4.715c.334-.759.503-1.58.498-2.409 0-.145.202-.187.23-.029.658 2.783-.902 4.162-2.057 4.624-.124.048-.199-.121-.103-.209a5.763 5.763 0 0 0 1.432 -1.977Zm2.058-.102a5.82 5.82 0 0 0 -.782 -2.306v-.016c-.069-.123.086-.263.185-.172 1.962 2.111 1.307 4.067.556 5.051-.082.103-.23-.003-.189-.126a5.85 5.85 0 0 0 .23 -2.431Zm1.776-.561a5.727 5.727 0 0 0 -1.612 -1.806v-.014c-.112-.085-.024-.274.114-.218 2.595 1.087 2.774 3.18 2.459 4.407a.116.116 0 0 1 -.049 .071.11.11 0 0 1 -.153 -.026.122.122 0 0 1 -.022 -.083 5.891 5.891 0 0 0 -.737 -2.331Zm-5.087.561c-.617.546-1.282.76-2.063 1-.117 0-.195-.078-.156-.181 1.752-.909 2.376-1.649 2.999-2.778 0 0 .155-.118.188.085 0 .304-.349 1.329-.968 1.874Zm4.945 11.237a2.957 2.957 0 0 1 -.937 1.553c-.346.346-.8.565-1.286.62a2.178 2.178 0 0 1 -1.327 -.62 2.955 2.955 0 0 1 -.925 -1.553.244.244 0 0 1 .064 -.198.234.234 0 0 1 .193 -.069h3.965a.226.226 0 0 1 .19 .07c.05.053.073.125.063.197Zm-5.458-2.176a1.862 1.862 0 0 1 -2.384 -.245 1.98 1.98 0 0 1 -.233 -2.447c.207-.319.503-.566.848-.713a1.84 1.84 0 0 1 1.092 -.11c.366.075.703.261.967.531a1.98 1.98 0 0 1 .408 2.114 1.931 1.931 0 0 1 -.698 .869v.001Zm8.495.005a1.86 1.86 0 0 1 -2.381 -.253 1.964 1.964 0 0 1 -.547 -1.366c0-.384.11-.76.32-1.079.207-.319.503-.567.849-.713a1.844 1.844 0 0 1 1.093 -.108c.367.076.704.262.968.534a1.98 1.98 0 0 1 .4 2.117 1.932 1.932 0 0 1 -.702 .868Z" fill="#000" stroke="none"/>`,
	"lang-go":             `<path d="M1.8 9.2h3.4M.9 11.8h3.4M2.4 14.4h2.5"/><path d="M10.4 11.8h3.4a3.8 3.8 0 1 1-1.1-2.8"/><circle cx="18.6" cy="12" r="3.6"/>`,
	"lang-rust":           `<circle cx="12" cy="12" r="4.5"/><path d="M12 3v3M12 18v3M3 12h3M18 12h3M5.6 5.6l2.1 2.1M16.3 16.3l2.1 2.1M18.4 5.6l-2.1 2.1M7.7 16.3l-2.1 2.1"/>`,
	"tool-git":            `<circle cx="6" cy="6" r="2.5"/><circle cx="18" cy="6" r="2.5"/><circle cx="6" cy="18" r="2.5"/><path d="M6 8.5v7M18 8.5a6.5 6.5 0 0 1-6.5 6.5H8.5"/>`,
	"agent-code":          `<path d="m8 7-5 5 5 5M16 7l5 5-5 5M13.5 5l-3 14"/>`,
}

var multiColorIcons = map[string]string{
	"agent-agy": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><defs><linearGradient id="agy" x1="0%" y1="0%" x2="100%" y2="100%"><stop offset="0%" stop-color="#EA4335"/><stop offset="33%" stop-color="#FBBC05"/><stop offset="66%" stop-color="#34A853"/><stop offset="100%" stop-color="#4285F4"/></linearGradient></defs><path d="M17.414 17.836Q16.523 16.523 15.844 15.305Q15.188 14.086 14.344 13.289Q13.477 12.492 12.07 12.469Q10.641 12.492 9.797 13.289Q8.953 14.086 8.297 15.305Q7.617 16.523 6.727 17.836Q5.836 19.148 4.312 20.227Q3.891 20.531 3.445 20.602Q3 20.672 2.695 20.531Q2.414 20.367 2.461 19.992Q2.508 19.617 3.094 19.031Q3.938 18.211 4.523 17.109Q5.133 16.008 5.602 14.719Q6.047 13.43 6.445 12.07Q6.82 10.711 7.195 9.398Q7.547 8.086 7.992 6.914Q8.414 5.766 8.977 4.875Q9.539 3.984 10.289 3.492Q11.039 2.977 12.07 2.977Q13.078 2.977 13.852 3.492Q14.602 3.984 15.164 4.875Q15.727 5.766 16.148 6.914Q16.57 8.086 16.945 9.398Q17.32 10.711 17.695 12.07Q18.07 13.43 18.539 14.719Q18.984 16.008 19.594 17.109Q20.203 18.211 21.023 19.031Q21.562 19.57 21.609 19.945Q21.656 20.32 21.375 20.484Q21.094 20.648 20.672 20.578Q20.25 20.531 19.828 20.227Q18.305 19.148 17.414 17.836Z" fill="url(#agy)" stroke="none"/></svg>`,
	"agent-pi": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><rect x="2" y="2" width="5" height="5" fill="#5D7FA3"/><rect x="7" y="2" width="10" height="5" fill="#E07A5F"/><rect x="12" y="7" width="5" height="5" fill="#E07A5F"/><rect x="2" y="7" width="5" height="15" fill="#6BA3D6"/><rect x="7" y="12" width="5" height="5" fill="#6BA3D6"/><rect x="17" y="12" width="5" height="10" fill="#F2B84B"/></svg>`,
	"agent-gemini": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><defs><linearGradient id="gem" x1="0%" y1="0%" x2="100%" y2="100%"><stop offset="0%" stop-color="#4E86F5"/><stop offset="65%" stop-color="#9B72CB"/><stop offset="100%" stop-color="#D96570"/></linearGradient></defs><path d="M12 2 C12.6 7.4 16.6 11.4 22 12 C16.6 12.6 12.6 16.6 12 22 C11.4 16.6 7.4 12.6 2 12 C7.4 11.4 11.4 7.4 12 2 Z" fill="url(#gem)" stroke="none"/></svg>`,
	"lang-neovim": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M2.214 4.954v13.615L7.655 24V10.314L3.312 3.845 2.214 4.954z" fill="#16B0ED"/><path d="M21.786 18.477l-.862.937-4.24-6.376V0l5.068 5.092.034 13.385z" fill="#57A143"/><path d="M7.431.001l12.998 19.835-3.637 3.637L3.787 3.683 7.43 0z" fill="#81B44C"/></svg>`,
	"lang-python": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M14.25.18l.9.2.73.26.59.3.45.32.34.34.25.34.16.33.1.3.04.26.02.2-.01.13V8.5l-.05.63-.13.55-.21.46-.26.38-.3.31-.33.25-.35.19-.35.14-.33.1-.3.07-.26.04-.21.02H8.77l-.69.05-.59.14-.5.22-.41.27-.33.32-.27.35-.2.36-.15.37-.1.35-.07.32-.04.27-.02.21v3.06H3.17l-.21-.03-.28-.07-.32-.12-.35-.18-.36-.26-.36-.36-.35-.46-.32-.59-.28-.73-.21-.88-.14-1.05-.05-1.23.06-1.22.16-1.04.24-.87.32-.71.36-.57.4-.44.42-.33.42-.24.4-.16.36-.1.32-.05.24-.01h.16l.06.01h8.16v-.83H6.18l-.01-2.75-.02-.37.05-.34.11-.31.17-.28.25-.26.31-.23.38-.2.44-.18.51-.15.58-.12.64-.1.71-.06.77-.04.84-.02 1.27.05zm-6.3 1.98l-.23.33-.08.41.08.41.23.34.33.22.41.09.41-.09.33-.22.23-.34.08-.41-.08-.41-.23-.33-.33-.22-.41-.09-.41.09z" fill="#3776AB" fill-rule="evenodd"/><path d="M21.04 6.11l.28.06.32.12.35.18.36.27.36.35.35.47.32.59.28.73.21.88.14 1.04.05 1.23-.06 1.23-.16 1.04-.24.86-.32.71-.36.57-.4.45-.42.33-.42.24-.4.16-.36.09-.32.05-.24.02-.16-.01h-8.22v.82h5.84l.01 2.76.02.36-.05.34-.11.31-.17.29-.25.25-.31.24-.38.2-.44.17-.51.15-.58.13-.64.09-.71.07-.77.04-.84.01-1.27-.04-1.07-.14-.9-.2-.73-.25-.59-.3-.45-.33-.34-.34-.25-.34-.16-.33-.1-.3-.04-.25-.02-.2.01-.13v-5.34l.05-.64.13-.54.21-.46.26-.38.3-.32.33-.24.35-.2.35-.14.33-.1.3-.06.26-.04.21-.02.13-.01h5.84l.69-.05.59-.14.5-.21.41-.28.33-.32.27-.35.2-.36.15-.36.1-.35.07-.32.04-.28.02-.21V6.07h2.09l.14.01zm-6.47 14.25l-.23.33-.08.41.08.41.23.33.33.23.41.08.41-.08.33-.23.23-.33.08-.41-.08-.41-.23-.33-.33-.23-.41-.08-.41.08z" fill="#FFD43B" fill-rule="evenodd"/></svg>`,
}

type iconCacheKey struct {
	name  string
	color color.NRGBA
}

var (
	iconMu    sync.RWMutex
	iconCache = map[iconCacheKey]*kit.IconView{}
)

func noFocusOutline(style *el.Style) {
	style.BorderColor(color.NRGBA{})
}

func nativeGlassActive() bool {
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		return true
	}
	w, ok := core.CurrentWindow().(core.NativeGlassControls)
	return ok && w.NativeGlassEnabled()
}

func control() *el.DivEl {
	return el.Div().FocusStyle(noFocusOutline)
}

func applyGlass(c *el.DivEl, style el.GlassStyle, tint color.NRGBA) *el.DivEl {
	c.GlassStyle(style).GlassMerge(12)
	if runtime.GOOS != "ios" && runtime.GOOS != "android" {
		c.Hover(func(s *el.Style) { s.GlassBoost(0.35) })
	}
	c.Active(func(s *el.Style) { s.GlassBoost(0.55) })
	if tint.A > 0 {
		c.GlassTint(tint)
	}
	return c
}

// surfaceGlass styles a non-interactive Liquid Glass container (such as the
// floating iPad sidebar) without hover/press growth.
func surfaceGlass(c *el.DivEl, tint color.NRGBA) *el.DivEl {
	c.GlassStyle(el.GlassRegular)
	if tint.A > 0 {
		c.GlassTint(tint)
	}
	return c
}

func prominentGlass(c *el.DivEl, tint color.NRGBA) *el.DivEl {
	return applyGlass(c, el.GlassProminent, tint)
}

func regularGlass(c *el.DivEl) *el.DivEl {
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		// The glass rim grows independently of a fixed border on hover.
		// Use one surface with a stable hit area for desktop controls.
		return c.Bg(colField).
			Hover(func(s *el.Style) { s.Bg(colLine) }).
			Active(func(s *el.Style) { s.Bg(colDivider) })
	}
	// The glass renderer expands its own rim on press. A separate border or
	// shadow would stay at the resting bounds and leave an inner ring.
	tint := color.NRGBA{R: 255, G: 255, B: 255, A: 218}
	if activeDarkTheme {
		tint.A = 36
	}
	return applyGlass(c, el.GlassRegular, tint)
}

func clearGlass(c *el.DivEl) *el.DivEl {
	return applyGlass(c, el.GlassClear, color.NRGBA{})
}

func darkGlass(c *el.DivEl) *el.DivEl {
	return applyGlass(c, el.GlassRegular, color.NRGBA{R: 30, G: 32, B: 38, A: 185})
}

func choiceColors(selected, dark bool) (fill, ink, secondary color.NRGBA) {
	if dark {
		fill, ink, secondary = colChromeKey, colOnChrome, colChromeDim
		if selected {
			fill, ink, secondary = colOnChrome, theme.RGB(0x1A1B1E), theme.RGB(0x5E6168)
		}
		return
	}
	fill, ink, secondary = colField, colInk, colMuted
	if selected {
		if activeDarkTheme {
			fill, ink, secondary = colInk, colGround, colMuted
		} else {
			fill, ink, secondary = colInk, colSurface, theme.RGB(0xCFD1D6)
		}
	}
	return
}

func formGroup(title string, rows ...el.Element) el.Element {
	box := el.Div().Rounded(18).Bg(colSurface)
	if activeDarkTheme {
		box.Border(1, colDivider)
	}
	for i, r := range rows {
		if i > 0 {
			box.Child(el.Div().H(el.Dp(1)).Ml(16).Bg(colDivider))
		}
		box.Child(r)
	}
	return el.Div().Gap(8).Child(el.Text(title).TextSize(14).Medium().TextColor(colMuted).Pl(16), box)
}

func formRow(label string, value el.Element) el.Element {
	return el.Div().Row().MinH(el.Dp(50)).Px(16).Child(el.Text(label).TextSize(16).Grow(), value)
}

func segmentedTrack() *el.DivEl {
	return el.Div().Row().P(3).Gap(2).Rounded(10).Bg(colViewTrack)
}

func segmentControl(selected bool) *el.DivEl {
	c := control().Selected(selected).H(el.Dp(30)).Px(12).Rounded(7).Center().CursorPointer()
	if selected {
		fill := colSurface
		if activeDarkTheme {
			fill = theme.RGB(0x323640)
		}
		return c.Bg(fill).TextColor(colInk).Shadow(theme.ElevationSm)
	}
	return c.TextColor(colMuted)
}

func nativeSelectionColors(selected, dark bool) (fill, border, ink, caption color.NRGBA) {
	if dark {
		fill, border, ink, caption = colChromeKey, color.NRGBA{}, colOnChrome, colChromeDim
		if selected {
			fill, border, ink, caption = theme.RGB(0x162C46), colAccent, colWhite, theme.RGB(0xA6CEFF)
		}
		return
	}
	if activeDarkTheme {
		fill, border, ink, caption = colField, color.NRGBA{}, colInk, colMuted
		if selected {
			fill, border, ink, caption = theme.RGB(0x162C46), colAccent, theme.RGB(0x64B5FF), theme.RGB(0x9BCBFF)
		}
		return
	}
	fill, border, ink, caption = colEditor, color.NRGBA{}, colInk, colMuted
	if selected {
		fill, border, ink, caption = theme.RGB(0xE8F2FF), colAccent, colAccent, theme.RGB(0x3A78C9)
	}
	return
}

func choiceControl(selected, dark bool) *el.DivEl {
	fill, ink, _ := choiceColors(selected, dark)
	return control().Selected(selected).Bg(fill).TextColor(ink)
}

func secondaryButton(c *el.DivEl) *el.DivEl {
	return c.Bg(colField).TextColor(colInk)
}

func primaryButton(c *el.DivEl) *el.DivEl {
	return c.Bg(colAccent).TextColor(colWhite)
}

func destructiveButton(c *el.DivEl) *el.DivEl {
	return c.Bg(theme.RGB(0xFF3B30)).TextColor(colWhite)
}

func quietButtonAppearance(appearance kit.ButtonAppearance) kit.ButtonAppearance {
	appearance.Focus = color.NRGBA{}
	return appearance
}

// icon renders a design icon at size dp in colour c. Each icon and colour
// has its own IconView, parsed once.
func icon(cx *el.Context, name string, size float32, c color.NRGBA) el.Element {
	return iconWithStroke(cx, name, size, c, "1.8")
}

// iconBold renders a heavier-stroke navigation icon (such as sheet close/back)
// so small glyphs stay crisp and legible inside Liquid Glass buttons.
func iconBold(cx *el.Context, name string, size float32, c color.NRGBA) el.Element {
	return iconWithStroke(cx, name, size, c, "2.4")
}

func iconWithStroke(cx *el.Context, name string, size float32, c color.NRGBA, stroke string) el.Element {
	multiSrc, isMulti := multiColorIcons[name]
	cacheName := name
	cacheColor := c
	if isMulti {
		cacheName = name + "@orig"
		cacheColor = color.NRGBA{}
	} else if stroke != "1.8" {
		cacheName = name + "@" + stroke
	}
	key := iconCacheKey{name: cacheName, color: cacheColor}
	iconMu.RLock()
	v := iconCache[key]
	iconMu.RUnlock()
	if v == nil {
		iconMu.Lock()
		v = iconCache[key]
		if v == nil {
			src := multiSrc
			if !isMulti {
				src = fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="%s" stroke-linecap="round" stroke-linejoin="round">%s</svg>`, stroke, iconPaths[name])
			}
			var err error
			if v, err = kit.SVGIcon([]byte(src)); err != nil {
				log.Printf("icon %s: %v", name, err)
				v = kit.Icon(kit.IconNone)
			}
			if isMulti {
				v.OriginalColors(true)
			} else {
				v.Color(c)
			}
			iconCache[key] = v
		}
		iconMu.Unlock()
	}
	return v.Size(size).Render(cx)
}

// connectionValue keeps addresses and live statistics in the system UI
// font. Terminal cells have their own fixed-width font and layout.
func connectionValue(value string) *el.TextEl {
	label := el.Text(value)
	if runtime.GOOS != "android" && runtime.GOOS != "ios" && runtime.GOOS != "linux" {
		label.Mono()
	}
	return label
}
