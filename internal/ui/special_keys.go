package ui

import (
	"fmt"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
)

// Hardware keyboards already provide text input. Show a one-shot action panel
// inside the session layout so both the remote content and its focus survive.
func (s *sessionView) specialKeyPanel(cx *el.Context, width float32, palette uiPalette) el.Element {
	_, row := keyboardDockMetrics(width)
	closePanel := func() {
		s.specialKeys, s.keyboardCollapsed = false, true
		s.focusDock()
	}
	button := func(name, face string, run func()) el.Element {
		return control().Name(name).MinW(el.Dp(44)).MinH(el.Dp(40)).Px(8).Rounded(8).Bg(palette.field).
			TextColor(palette.ink).Center().CursorPointer().OnClick(run).Child(el.Text(face).TextSize(14).Medium().MaxLines(1))
	}
	head := el.Div().H(el.Dp(row)).Row().Items(el.Center).Gap(6).Child(
		el.Text("Special keys").TextSize(15).Medium().Grow(),
		button("Open on-screen keyboard", "Keyboard", s.openSessionKeyboard),
		button("Close special keys", "Done", closePanel),
	)
	actions := el.Div().Row().Items(el.Center).Gap(5)
	shortcuts := pcShortcuts
	if s.terminalView != nil {
		shortcuts = sshShortcuts
	} else if s.conn.Proto == connection.ProtocolMac {
		shortcuts = macShortcuts
	}
	for _, sc := range shortcuts {
		var label string
		switch sc.id {
		case "cmd-tab", "alt-tab":
			label = "Switch remote app"
		case "cmd-space":
			label = "Remote search"
		case "ctrl-c":
			if s.terminalView != nil {
				label = "Interrupt · Ctrl+C"
			}
		case "ctrl-alt-del":
			label = sc.face
		}
		if label != "" {
			actions.Child(button(label, label, func() { s.sendDockShortcut(sc); closePanel() }))
		}
	}
	for _, id := range []string{"escape", "home", "end", "page-up", "page-down"} {
		item, _ := keyboardItemByID(id)
		actions.Child(button(item.key.name, item.key.face, func() { s.sendDockKey(item.key); closePanel() }))
	}
	fn := el.Div().Row().Items(el.Center).Gap(5)
	for i := 1; i <= 12; i++ {
		item, _ := keyboardItemByID(fmt.Sprintf("f%d", i))
		fn.Child(button(item.key.name, item.key.face, func() { s.sendDockKey(item.key); closePanel() }))
	}
	strip := func(id string, contents el.Element) el.Element {
		return el.Div().ID(id).H(el.Dp(row)).ScrollX().Scrollbars(el.ScrollbarHidden).Child(contents)
	}
	return el.Div().ID("special-keys-panel").Name("Special keys panel").H(el.Dp(s.keyboardDockHeight(cx))).Px(10).
		ScrollY().Child(head, strip("special-actions", actions), strip("special-functions", fn))
}
