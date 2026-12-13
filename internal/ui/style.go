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
	return sessionNavigationColors{
		bar: colEditor, sidebar: colSidebar, field: colSurface, selected: colField,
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
	if activeDarkTheme {
		return applyGlass(c, el.GlassRegular, color.NRGBA{R: 255, G: 255, B: 255, A: 36}).
			Border(1, color.NRGBA{R: 255, G: 255, B: 255, A: 54}).
			Shadow(theme.ElevationSm)
	}
	// Translucent white Liquid Glass with crisp specular rim and soft elevation
	// so circular navigation buttons read clearly over #F2F2F7 sheet surfaces.
	return applyGlass(c, el.GlassRegular, color.NRGBA{R: 255, G: 255, B: 255, A: 218}).
		Border(1, color.NRGBA{R: 255, G: 255, B: 255, A: 245}).
		Shadow(theme.ElevationSm)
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
	cacheName := name
	if stroke != "1.8" {
		cacheName = name + "@" + stroke
	}
	key := iconCacheKey{name: cacheName, color: c}
	iconMu.RLock()
	v := iconCache[key]
	iconMu.RUnlock()
	if v == nil {
		iconMu.Lock()
		v = iconCache[key]
		if v == nil {
			src := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="%s" stroke-linecap="round" stroke-linejoin="round">%s</svg>`, stroke, iconPaths[name])
			var err error
			if v, err = kit.SVGIcon([]byte(src)); err != nil {
				log.Printf("icon %s: %v", name, err)
				v = kit.Icon(kit.IconNone)
			}
			v.Color(c)
			iconCache[key] = v
		}
		iconMu.Unlock()
	}
	return v.Size(size).Render(cx)
}
