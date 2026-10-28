package ui

import (
	"fmt"
	"image"
	"reflect"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
)

func revealEditorInputSwitch(t *testing.T, h *appHarness) {
	t.Helper()
	revealInputSwitchControl(t, h, "Connection form", "Input source switch: Custom…", semantic.Button)
}

func assertControlSelected(t *testing.T, h *appHarness, label string, selected bool) {
	t.Helper()
	found, matched := false, false
	var visit func(input.SemanticNode)
	visit = func(node input.SemanticNode) {
		if node.Desc.Description == "el-inert" {
			return
		}
		if node.Desc.Label == label && node.Desc.Class == semantic.Button {
			found = true
			matched = matched || node.Desc.Selected == selected
		}
		for _, child := range node.Children {
			visit(child)
		}
	}
	for _, node := range h.router.AppendSemantics(nil) {
		visit(node)
	}
	if !found {
		t.Fatalf("missing choice %s", label)
	}
	if !matched {
		t.Fatalf("%s has no choice with selected=%v", label, selected)
	}
}

func TestEditorInputSwitchDefaultsAndLayout(t *testing.T) {
	for _, proto := range []string{connection.ProtocolMac, connection.ProtocolVNC, connection.ProtocolRDP} {
		for _, density := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s@%dx", proto, density), func(t *testing.T) {
				a := testApp(t)
				a.openEditor(connection.Profile{})
				h := &appHarness{root: el.Root(a), size: image.Pt(390, 844).Mul(density), metric: unit.Metric{PxPerDp: float32(density), PxPerSp: float32(density)}}
				h.frame()
				protocolName := map[string]string{connection.ProtocolMac: "Mac", connection.ProtocolVNC: "Linux", connection.ProtocolRDP: "Windows"}[proto]
				h.click(t, protocolName, semantic.Button)
				revealEditorInputSwitch(t, h)
				want := connection.InputSwitchSuperSpace
				if proto == connection.ProtocolMac {
					want = connection.InputSwitchCtrlSpace
				}
				body := h.control(t, "Connection form", semantic.Unknown)
				var bounds []image.Rectangle
				for _, option := range inputSwitchOptions(proto) {
					label := "Input source switch: " + option[1]
					b := h.control(t, label, semantic.Button)
					if b.Dx() < 44*density || b.Dy() < 44*density || !b.In(body) {
						t.Fatalf("choice clipped or too small: %s %v in %v", label, b, body)
					}
					assertControlSelected(t, h, label, option[0] == want)
					bounds = append(bounds, b)
				}
				if bounds[0].Min.Y != bounds[1].Min.Y || bounds[2].Min.Y != bounds[3].Min.Y || bounds[2].Min.Y < bounds[0].Max.Y {
					t.Fatalf("expected two rows of choices: %v", bounds)
				}
				a.editor.c.Host, a.editor.c.User = "unused.local", "tester"
				h.click(t, "Save", semantic.Button)
				profiles := a.store.List()
				if len(profiles) != 1 || profiles[0].InputSwitch != want {
					t.Fatalf("protocol default was not saved: %+v", profiles)
				}
			})
		}
	}
}

func TestEditorInputSwitchPersistsThroughReconnectAndSessionChanges(t *testing.T) {
	a := testApp(t)
	h := &appHarness{root: el.Root(a), metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	expected := map[string]string{}
	for i, tc := range inputSwitchCases {
		t.Run(tc.key, func(t *testing.T) {
			proto := connection.ProtocolMac
			if i%2 == 1 {
				proto = connection.ProtocolVNC
			}
			a.openEditor(connection.Profile{Proto: proto, Host: "unused.local", User: "tester", Name: tc.key})
			h.frame()
			revealEditorInputSwitch(t, h)
			options := inputSwitchOptions(proto)
			selected := -1
			for index, option := range options {
				if option[0] == tc.key {
					selected = index
				}
			}
			if selected < 0 {
				t.Fatal("missing preset", tc.key)
			}
			h.click(t, "Input source switch: "+options[selected][1], semantic.Button)
			assertControlSelected(t, h, "Input source switch: "+options[selected][1], true)
			h.click(t, "Save", semantic.Button)
			if a.editor != nil {
				t.Fatalf("could not save connection: %s", a.editor.err)
			}
			// Reopen the on-disk store before connecting to the saved device.
			a.store = store.OpenAt(a.store.Directory())
			var profile connection.Profile
			for _, saved := range a.store.List() {
				if saved.Name == tc.key {
					profile = saved
				}
			}
			if profile.ID == "" || profile.InputSwitch != tc.key {
				t.Fatalf("form choice did not survive store reload: %+v", profile)
			}
			a.openEditor(profile)
			h.frame()
			revealEditorInputSwitch(t, h)
			assertControlSelected(t, h, "Input source switch: "+options[selected][1], true)
			h.click(t, "Save", semantic.Button)
			a.connect(profile)
			if a.prompt == nil || a.prompt.c.InputSwitch != tc.key {
				t.Fatal("reconnecting did not use the saved input preference")
			}
			// Substitute the remote transport so the keyboard can be exercised
			// without credentials or a live computer.
			s := &sessionView{a: a, conn: a.prompt.c, screen: touchScreen(), rateAt: time.Now()}
			a.prompt, a.sess = nil, s
			s.screen.textEvents = true
			h.frame()
			tapToolbarControl(t, h, "Keyboard")
			input := s.screen.input.(*recordedInput)
			input.q = nil
			tapToolbarControl(t, h, "Input source")
			if !reflect.DeepEqual(input.q, tc.want) {
				t.Fatalf("saved device button sent %+v, want %+v", input.q, tc.want)
			}
			assertRemoteKeyboardOpen(t, s, h)
			tapToolbarControl(t, h, "Input mode")
			revealInputSwitchControl(t, h, "Input mode panel", options[selected][1], semantic.Button)
			assertControlSelected(t, h, options[selected][1], true)
			next := (selected + 1) % len(options)
			revealInputSwitchControl(t, h, "Input mode panel", options[next][1], semantic.Button)
			tapToolbarControl(t, h, options[next][1])
			expected[profile.ID] = options[next][0]
			tapToolbarControl(t, h, "Hide keyboard")
			a.sess = nil
			a.store = store.OpenAt(a.store.Directory())
			profile, _ = a.store.Get(profile.ID)
			a.openEditor(profile)
			h.frame()
			revealEditorInputSwitch(t, h)
			assertControlSelected(t, h, "Input source switch: "+options[next][1], true)
			h.click(t, "Save", semantic.Button)
			for id, want := range expected {
				if saved, ok := a.store.Get(id); !ok || saved.InputSwitch != want {
					t.Fatalf("device %s preference changed: %+v, want %s", id, saved, want)
				}
			}
		})
	}
}
