package ui

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
	"github.com/dyike/mirage/internal/store"
)

var inputSwitchCases = []struct {
	key  string
	want []inputEvent
}{
	{connection.InputSwitchCtrlSpace, []inputEvent{
		{isKey: true, sym: rfb.XKControlL, down: true}, {isKey: true, sym: ' ', down: true},
		{isKey: true, sym: ' '}, {isKey: true, sym: rfb.XKControlL},
	}},
	{connection.InputSwitchSuperSpace, []inputEvent{
		{isKey: true, sym: rfb.XKSuperL, down: true}, {isKey: true, sym: ' ', down: true},
		{isKey: true, sym: ' '}, {isKey: true, sym: rfb.XKSuperL},
	}},
	{connection.InputSwitchCapsLock, []inputEvent{{isKey: true, sym: rfb.XKCapsLock, down: true}, {isKey: true, sym: rfb.XKCapsLock}}},
	{connection.InputSwitchShift, []inputEvent{{isKey: true, sym: rfb.XKShiftL, down: true}, {isKey: true, sym: rfb.XKShiftL}}},
	{connection.InputSwitchAltShift, []inputEvent{
		{isKey: true, sym: rfb.XKAltL, down: true}, {isKey: true, sym: rfb.XKShiftL, down: true},
		{isKey: true, sym: rfb.XKShiftL}, {isKey: true, sym: rfb.XKAltL},
	}},
	{connection.InputSwitchCtrlShift, []inputEvent{
		{isKey: true, sym: rfb.XKControlL, down: true}, {isKey: true, sym: rfb.XKShiftL, down: true},
		{isKey: true, sym: rfb.XKShiftL}, {isKey: true, sym: rfb.XKControlL},
	}},
	{connection.InputSwitchCtrlAltSpace, []inputEvent{
		{isKey: true, sym: rfb.XKControlL, down: true}, {isKey: true, sym: rfb.XKAltL, down: true}, {isKey: true, sym: ' ', down: true},
		{isKey: true, sym: ' '}, {isKey: true, sym: rfb.XKAltL}, {isKey: true, sym: rfb.XKControlL},
	}},
	{connection.InputSwitchSuperShiftSpace, []inputEvent{
		{isKey: true, sym: rfb.XKSuperL, down: true}, {isKey: true, sym: rfb.XKShiftL, down: true}, {isKey: true, sym: ' ', down: true},
		{isKey: true, sym: ' '}, {isKey: true, sym: rfb.XKShiftL}, {isKey: true, sym: rfb.XKSuperL},
	}},
}

func TestSwitchInputReleasesLatchedModifiersBeforeShortcut(t *testing.T) {
	for _, tc := range inputSwitchCases {
		for _, latched := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/latched=%v", tc.key, latched), func(t *testing.T) {
				s := touchScreen()
				modifiers := []uint32{rfb.XKControlL, rfb.XKAltL, rfb.XKSuperL, rfb.XKShiftL}
				if latched {
					for _, sym := range modifiers {
						s.toggleLatch(sym)
					}
				}
				s.offerSelection(s.touch.cursor, s.touch.cursor)
				input := s.input.(*recordedInput)
				input.q = nil
				s.switchInput(tc.key)
				if s.bubble != nil || len(s.latch) != 0 {
					t.Fatal("switching input kept selection actions or latched modifiers")
				}
				keys := input.q
				if latched {
					if len(keys) != len(modifiers)+len(tc.want) {
						t.Fatalf("unexpected input sequence: %+v", keys)
					}
					released := map[uint32]bool{}
					for _, ev := range keys[:len(modifiers)] {
						if !ev.isKey || ev.down || released[ev.sym] {
							t.Fatalf("latched keys were not released first: %+v", keys)
						}
						released[ev.sym] = true
					}
					for _, sym := range modifiers {
						if !released[sym] {
							t.Fatalf("modifier %#x was not released", sym)
						}
					}
					keys = keys[len(modifiers):]
				}
				if !reflect.DeepEqual(keys, tc.want) {
					t.Fatalf("got %+v, want %+v", keys, tc.want)
				}
			})
		}
	}
}

func TestInputSourceButtonUsesDevicePreferenceAndKeepsKeyboard(t *testing.T) {
	for _, proto := range []string{connection.ProtocolMac, connection.ProtocolVNC, connection.ProtocolRDP} {
		t.Run(proto, func(t *testing.T) {
			s, h := retentionHarness(t, 1)
			s.conn.Proto = proto
			h.frame()
			input := s.screen.input.(*recordedInput)
			check := func(want []inputEvent) {
				t.Helper()
				input.q = nil
				tapToolbarControl(t, h, "Input source")
				if !reflect.DeepEqual(input.q, want) {
					t.Fatalf("button sent %+v, want %+v", input.q, want)
				}
				assertRemoteKeyboardOpen(t, s, h)
			}
			defaultIndex := 0
			if proto != connection.ProtocolMac {
				defaultIndex = 1
			}
			check(inputSwitchCases[defaultIndex].want)
			for _, tc := range inputSwitchCases {
				s.changeInputSwitch(tc.key)
				h.frame()
				check(tc.want)
				check(tc.want)
			}
		})
	}
}

func TestInputSourcePanelPersistsPerDeviceInTwoRows(t *testing.T) {
	for _, proto := range []string{connection.ProtocolMac, connection.ProtocolVNC} {
		for _, density := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s@%dx", proto, density), func(t *testing.T) {
				s, h := toolbarHarness(t, density)
				s.conn.Proto, s.conn.ID = proto, "current"
				// Preserve newer saved fields while changing just the input preference.
				saved := s.conn
				saved.Name, saved.Shortcut, saved.Favorite = "Updated name", connection.ShortcutControl, true
				if _, err := s.a.store.Put(saved); err != nil {
					t.Fatal(err)
				}
				other := connection.Profile{ID: "other", Proto: proto, InputSwitch: connection.InputSwitchShift}
				if _, err := s.a.store.Put(other); err != nil {
					t.Fatal(err)
				}
				h.size = image.Pt(390, 844).Mul(density)
				h.frame()
				if hasSessionControl(h, "Show toolbar") {
					tapToolbarControl(t, h, "Show toolbar")
				}
				tapToolbarControl(t, h, "Input mode")
				options := inputSwitchOptions(proto)[:4]
				var bounds []image.Rectangle
				for _, option := range options {
					label := option[1]
					b := h.control(t, label, semantic.Button)
					if b.Dx() < 36*density || b.Dy() != 36*density || !b.In(image.Rectangle{Max: h.size}) {
						t.Fatalf("input source choice is too small or clipped: %s %v", label, b)
					}
					bounds = append(bounds, b)
				}
				if bounds[0].Min.Y != bounds[1].Min.Y || bounds[2].Min.Y != bounds[3].Min.Y || bounds[2].Min.Y < bounds[0].Max.Y {
					t.Fatalf("expected two rows of choices: %v", bounds)
				}
				// Start with a non-default choice, then exercise every option.
				for _, i := range []int{2, 3, 1, 0} {
					tapToolbarControl(t, h, options[i][1])
					key := options[i][0]
					got, ok := store.OpenAt(s.a.store.Directory()).Get(s.conn.ID)
					if !ok || s.conn.InputSwitch != key || got.InputSwitch != key || got.Name != saved.Name || got.Shortcut != saved.Shortcut || !got.Favorite {
						t.Fatalf("device preference was not persisted independently: session=%+v saved=%+v", s.conn, got)
					}
					if got, ok := s.a.store.Get(other.ID); !ok || got != other {
						t.Fatalf("another device's preference changed: %+v", got)
					}
				}
				if q := s.screen.input.(*recordedInput).q; len(q) != 0 {
					t.Fatalf("settings sent remote input: %+v", q)
				}
			})
		}
	}
}

func TestChangeInputSwitchUnsavedAndSaveFailure(t *testing.T) {
	s, _ := toolbarHarness(t, 1)
	s.changeInputSwitch(connection.InputSwitchCapsLock)
	if s.conn.InputSwitch != connection.InputSwitchCapsLock || len(s.a.store.List()) != 0 {
		t.Fatal("unsaved connection did not keep a session-only preference")
	}
	var err error
	s.conn, err = s.a.store.Put(s.conn)
	if err != nil {
		t.Fatal(err)
	}
	// Block the store's temporary file to force a deterministic save error.
	if err := os.Mkdir(filepath.Join(s.a.store.Directory(), "connections.json.tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	s.changeInputSwitch(connection.InputSwitchShift)
	if s.conn.InputSwitch != connection.InputSwitchShift || !strings.Contains(s.notice, "Couldn't save your input source preference:") {
		t.Fatalf("save failure lost session preference or notice: %+v, %q", s.conn, s.notice)
	}
	if saved, _ := s.a.store.Get(s.conn.ID); saved.InputSwitch != connection.InputSwitchCapsLock {
		t.Fatal("failed save changed stored preference")
	}
}
