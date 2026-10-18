package ui

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/connection"
)

func TestEditorPasswordFirstFocusSurvivesKeyboardResize(t *testing.T) {
	for _, test := range []struct {
		name     string
		profile  connection.Profile
		labelTap bool
	}{
		{"edit Mac", connection.Profile{ID: "fixture", Host: "unused.local", User: "fixture", Proto: connection.ProtocolMac, Remember: true}, false},
		{"edit Mac label", connection.Profile{ID: "fixture", Host: "unused.local", User: "fixture", Proto: connection.ProtocolMac, Remember: true}, true},
		{"new Mac", connection.Profile{Proto: connection.ProtocolMac}, false},
		{"edit VNC", connection.Profile{ID: "fixture", Host: "unused.local", Proto: connection.ProtocolVNC}, false},
		{"edit RDP", connection.Profile{ID: "fixture", Host: "unused.local", Proto: connection.ProtocolRDP}, false},
	} {
		for _, density := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s@%dx", test.name, density), func(t *testing.T) {
				a := testApp(t)
				a.openEditor(test.profile)
				h := &appHarness{root: el.Root(a), size: image.Pt(1194, 834).Mul(density), metric: unit.Metric{PxPerDp: float32(density), PxPerSp: float32(density)}}
				h.frame()
				field := h.control(t, "Password", semantic.Editor)
				initialHeight := field.Dy()
				initialWidth := h.control(t, "Connection editor", semantic.Unknown).Dx()
				if test.labelTap {
					field = h.control(t, "Password", semantic.Unknown)
				}
				at := f32.Pt(float32(field.Min.X+field.Dx()/2), float32(field.Min.Y+field.Dy()/2))
				send := func(kind pointer.Kind) {
					h.router.Queue(pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: 1, Position: at, Time: time.Second})
					h.frame()
				}
				h.router.TextInputState()
				send(pointer.Press)
				send(pointer.Release)
				if state := h.router.TextInputState(); state != input.TextInputOpen {
					t.Fatalf("password-first focus did not request a keyboard: %v", state)
				}
				for _, height := range []int{720, 600, 500, 400, 430} {
					h.size = image.Pt(1194, height).Mul(density)
					h.frame()
					if state := h.router.TextInputState(); state == input.TextInputClose {
						t.Fatalf("resizing for the keyboard closed it: height=%d", height)
					}
					field = h.control(t, "Password", semantic.Editor)
					if !field.In(image.Rectangle{Max: h.size}) || field.Dy() != initialHeight {
						t.Fatalf("keyboard viewport clipped or distorted the password field: %v height=%d", field, initialHeight)
					}
					modal := h.control(t, "Connection editor", semantic.Unknown)
					if modal.Dx() != initialWidth || !modal.In(image.Rectangle{Max: h.size}) {
						t.Fatalf("keyboard viewport distorted the dialog: %v initialWidth=%v", modal, initialWidth)
					}
					for _, name := range []string{"Cancel", "Save", "Save & Connect"} {
						if button := h.control(t, name, semantic.Button); !button.In(modal) {
							t.Fatalf("keyboard viewport lost %q: %v modal=%v", name, button, modal)
						}
					}
				}
				h.router.Queue(key.EditEvent{Text: "synthetic-password"})
				h.frame()
				if a.editor == nil || a.editor.password != "synthetic-password" {
					t.Fatal("password-first focus did not retain text input across keyboard resize")
				}
				h.size = image.Pt(1194, 834).Mul(density)
				h.frame()
				if a.editor.password != "synthetic-password" {
					t.Fatal("keyboard dismissal lost the password draft")
				}
				if vault := a.vault.(memoryVault); len(vault) != 0 || len(a.store.List()) != 0 {
					t.Fatal("focusing a password field unexpectedly saved credentials")
				}
			})
		}
	}
}
