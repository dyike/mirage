package ui

import (
	"fmt"
	"image/color"
	"log"
	"sync"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage/internal/connection"
)

// Colours of the design (light library, dark session chrome).
var (
	colGround    = theme.RGB(0xF3F2EE)
	colEditor    = theme.RGB(0xF7F6F3)
	colSidebar   = theme.RGB(0xE8E6E0)
	colSurface   = theme.RGB(0xFFFFFF)
	colInk       = theme.RGB(0x1A1B1E)
	colMuted     = theme.RGB(0x5E6168)
	colLine      = theme.RGB(0xDAD7CF)
	colField     = theme.RGB(0xDCD9D2)
	colAccent    = theme.RGB(0x1F5FBF)
	colOnline    = theme.RGB(0x2E7D4F)
	colOffline   = theme.RGB(0x9A9DA3)
	colChrome    = theme.RGB(0x1B1C1F) // session toolbar and panels
	colChromeHi  = theme.RGB(0x4A4E57) // pressed tool
	colChromeKey = theme.RGB(0x2C2E33)
	colOnChrome  = theme.RGB(0xF2F2F0)
	colChromeDim = theme.RGB(0xA3A6AD)
)

// Protocol badge colours: ink and background.
var protoBadge = map[string][2]uint32{
	connection.ProtocolMac: {0x1F4F99, 0xE2EAF6},
	connection.ProtocolSSH: {0x276058, 0xDDF1EC},
	connection.ProtocolRDP: {0x8A3F0E, 0xF7E7D9},
	connection.ProtocolVNC: {0x33373D, 0xE8E7E3},
}

var protoLabel = map[string]string{
	connection.ProtocolMac: "Screen Sharing",
	connection.ProtocolVNC: "VNC",
	connection.ProtocolRDP: "Remote Desktop",
	connection.ProtocolSSH: "SSH",
}

// Icons drawn as 24×24 strokes, like the design.
var iconPaths = map[string]string{
	"session-pointer":     `<path d="M8 5L18 12L8 19Z" fill="#000" stroke="none"/>`,
	"sessions":            `<rect x="8" y="8" width="13" height="12" rx="2"/><path d="M16 8V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h3"/>`,
	"copy":                `<rect x="8" y="8" width="12" height="13" rx="2"/><path d="M16 8V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h3"/>`,
	"paste":               `<rect x="8" y="3" width="8" height="4" rx="1"/><path d="M8 5H6a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7a2 2 0 0 0-2-2h-2M8 12h8M8 16h6"/>`,
	"terminal":            `<rect x="3" y="4" width="18" height="16" rx="2"/><path d="m6 8 4 4-4 4m7 0h5"/>`,
	"info":                `<circle cx="12" cy="12" r="9"/><path d="M12 11v6M12 7h.01"/>`,
	"help":                `<circle cx="12" cy="12" r="9"/><path d="M9.5 9a2.5 2.5 0 0 1 5 0c0 2-2.5 2-2.5 4M12 17h.01"/>`,
	"pin":                 `<path d="m16 3 5 5-4 1-4 4v4l-6-6h4l4-4zM9 15l-6 6"/>`,
	"zoom":                `<circle cx="10.5" cy="10.5" r="7"/><path d="m16 16 5 5M7 10.5h7M10.5 7v7"/>`,
	"grip":                `<circle cx="8" cy="5" r="1"/><circle cx="16" cy="5" r="1"/><circle cx="8" cy="12" r="1"/><circle cx="16" cy="12" r="1"/><circle cx="8" cy="19" r="1"/><circle cx="16" cy="19" r="1"/>`,
	"toolbar":             `<circle cx="8" cy="8" r="1.5"/><circle cx="16" cy="8" r="1.5"/><circle cx="8" cy="16" r="1.5"/><circle cx="16" cy="16" r="1.5"/>`,
	"hide-toolbar":        `<path d="m6 15 6-6 6 6"/>`,
	"hide-toolbar-right":  `<path d="m9 6 6 6-6 6"/>`,
	"hide-toolbar-left":   `<path d="m15 6-6 6 6 6"/>`,
	"hide-toolbar-bottom": `<path d="m6 9 6 6 6-6"/>`,
	"sidebar":             `<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M9 4v16M5.5 8h1M5.5 12h1M5.5 16h1"/>`,
	"monitor":             `<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/>`,
	"keyboard":            `<rect x="2.5" y="6" width="19" height="12" rx="2"/><path d="M6 10h.01M9 10h.01M12 10h.01M15 10h.01M18 10h.01M7 14h10"/>`,
	"key-enter":           `<path d="M20 4v8H4m5-5-5 5 5 5"/>`,
	"key-backspace":       `<path d="M9 5h12v14H9l-7-7 7-7Zm4 4 5 6m0-6-5 6"/>`,
	"key-shift":           `<path d="m12 3 9 9h-6v9H9v-9H3l9-9Z"/>`,
	"key-command":         `<path d="M8 8V5a3 3 0 1 0-3 3h14a3 3 0 1 0-3-3v14a3 3 0 1 0 3-3H5a3 3 0 1 0 3 3V8Z"/>`,
	"key-control":         `<path d="m5 15 7-7 7 7"/>`,
	"key-option":          `<path d="M3 6h6l6 12h6M15 6h6"/>`,
	"trackpad":            `<rect x="3" y="4" width="18" height="16" rx="3"/><path d="M3 15h18M12 15v5"/>`,
	"hand":                `<path d="M9 11V5a1.5 1.5 0 0 1 3 0v5M12 10V8.5a1.5 1.5 0 0 1 3 0V11M15 10.5a1.5 1.5 0 0 1 3 0V15a6 6 0 0 1-6 6h-.5a6 6 0 0 1-4.6-2.2L4.5 16a1.6 1.6 0 0 1 2.4-2L9 15.5"/>`,
	"grid":                `<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>`,
	"clock":               `<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>`,
	"mic":                 `<rect x="9" y="2" width="6" height="13" rx="3"/><path d="M5 10v2a7 7 0 0 0 14 0v-2M12 19v3M9 22h6"/>`,
	"hidekbd":             `<rect x="2.5" y="3" width="19" height="11" rx="2"/><path d="M6 7h.01M10 7h.01M14 7h.01M18 7h.01M8 10.5h8M9 18l3 3 3-3"/>`,
	"close":               `<path d="M6 6l12 12M18 6L6 18"/>`,
	"disconnect":          `<path d="M10 4H4v16h6M10 12h11m-4-4 4 4-4 4"/>`,
	"plus":                `<path d="M12 5v14M5 12h14"/>`,
	"more":                `<circle cx="5.5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="18.5" cy="12" r="1"/>`,
	"search":              `<circle cx="11" cy="11" r="7"/><path d="M20 20l-3.5-3.5"/>`,
	"refresh":             `<path d="M20 11a8 8 0 1 0-2.3 5.7M20 5v6h-6"/>`,
	"star":                `<path d="M12 3.5l2.6 5.3 5.9.9-4.3 4.1 1 5.8L12 16.9l-5.2 2.7 1-5.8-4.3-4.1 5.9-.9z"/>`,
	"folder":              `<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`,
	"nearby":              `<path d="M5 12a7 7 0 0 1 14 0M8.5 12a3.5 3.5 0 0 1 7 0M12 13v7"/><circle cx="12" cy="12" r="1"/>`,
	"list":                `<path d="M8 6h13M8 12h13M8 18h13M3.5 6h.01M3.5 12h.01M3.5 18h.01"/>`,
	"shield":              `<path d="M12 3 5 6v5c0 4.4 2.9 8.2 7 10 4.1-1.8 7-5.6 7-10V6z"/>`,
	"settings":            `<circle cx="12" cy="12" r="3"/><path d="m9 3 1-1h4l1 3 3 2 3-.5 1 4-2 2v3l1 2-3 3-3-1-3 1-1 2H7l-1-3-3-2 .5-3L1 13l1-4 3-1 2-3z"/>`,
}

var (
	iconMu    sync.Mutex
	iconCache = map[string]*kit.IconView{}
)

func noFocusOutline(style *el.Style) {
	style.BorderColor(color.NRGBA{})
}

func control() *el.DivEl {
	return el.Div().FocusStyle(noFocusOutline)
}

func choiceColors(selected, dark bool) (fill, ink, secondary color.NRGBA) {
	fill, ink, secondary = colField, colInk, colMuted
	if dark {
		fill, ink, secondary = colChromeKey, colOnChrome, colChromeDim
	}
	if selected {
		fill, ink, secondary = colInk, colSurface, theme.RGB(0xCFD1D6)
		if dark {
			fill, ink, secondary = colOnChrome, colInk, colMuted
		}
	}
	return
}

func choiceControl(selected, dark bool) *el.DivEl {
	fill, ink, _ := choiceColors(selected, dark)
	return control().Selected(selected).Bg(fill).TextColor(ink)
}

func quietButtonAppearance(appearance kit.ButtonAppearance) kit.ButtonAppearance {
	appearance.Focus = color.NRGBA{}
	return appearance
}

// icon renders a design icon at size dp in colour c. Each icon and colour
// has its own IconView, parsed once.
func icon(cx *el.Context, name string, size float32, c color.NRGBA) el.Element {
	key := fmt.Sprintf("%s/%x", name, c)
	iconMu.Lock()
	v := iconCache[key]
	if v == nil {
		src := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">%s</svg>`, iconPaths[name])
		var err error
		if v, err = kit.SVGIcon([]byte(src)); err != nil {
			log.Printf("icon %s: %v", name, err)
			v = kit.Icon(kit.IconNone)
		}
		v.Color(c)
		iconCache[key] = v
	}
	iconMu.Unlock()
	return v.Size(size).Render(cx)
}
