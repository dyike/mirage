package ui

import (
	"image"
	"testing"

	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/ui/core"
)

func TestLinuxTerminalEnablesIMEOnFocus(t *testing.T) {
	term := &terminalView{session: &sessionView{a: &App{desktop: true}}, terminal: newTerminalModel(t)}
	h := &appHarness{size: image.Pt(400, 240), root: core.Func(term.Layout)}
	h.frame()
	for range 2 {
		term.focusRequested = true
		h.frame()
		if got := h.router.TextInputState(); got != input.TextInputOpen || term.keyboard {
			t.Fatalf("text input = %v, on-screen keyboard = %v", got, term.keyboard)
		}
		h.router.Source().Execute(key.FocusCmd{})
		h.frame()
		if got := h.router.TextInputState(); got != input.TextInputClose {
			t.Fatalf("text input after blur = %v", got)
		}
	}
}
