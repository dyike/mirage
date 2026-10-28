package ui

import (
	"image"
	"reflect"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
	"github.com/dyike/mirage/internal/store"
)

func revealInputSwitchControl(t *testing.T, h *appHarness, container, name string, class semantic.ClassOp) {
	t.Helper()
	for range 12 {
		body := h.control(t, container, semantic.Unknown)
		if hasSessionControl(h, name) {
			if bounds := h.control(t, name, class); bounds.In(body) {
				return
			}
		}
		h.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse,
			Position: f32.Pt(float32(body.Max.X-8), float32(body.Min.Y+body.Dy()/2)), Scroll: f32.Pt(0, 120*h.metric.PxPerDp)})
		h.frame()
	}
	t.Fatalf("could not reveal %q", name)
}

func TestEditorCustomInputSwitchSavesDraftAndRestoresIt(t *testing.T) {
	for _, proto := range []string{connection.ProtocolMac, connection.ProtocolVNC, connection.ProtocolRDP} {
		t.Run(proto, func(t *testing.T) { testEditorCustomInputSwitch(t, proto) })
	}
}

func testEditorCustomInputSwitch(t *testing.T, proto string) {
	a := testApp(t)
	a.openEditor(connection.Profile{Proto: proto, Host: "unused.local", User: "tester"})
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 844), metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	h.frame()
	revealInputSwitchControl(t, h, "Connection form", "Input source switch: Custom…", semantic.Button)
	h.click(t, "Input source switch: Custom…", semantic.Button)
	revealInputSwitchControl(t, h, "Connection form", "Custom input source shortcut", semantic.Editor)
	h.click(t, "Custom input source shortcut", semantic.Editor)
	h.size.Y = 430
	h.frame()
	if field := h.control(t, "Custom input source shortcut", semantic.Editor); !field.In(h.control(t, "Connection form", semantic.Unknown)) {
		t.Fatal("keyboard resize hid the custom shortcut field", field)
	}
	h.router.Queue(key.EditEvent{Range: key.Range{End: len(a.editor.inputSwitchEdit.text)}, Text: "Ctrl+Alt+F12"})
	h.frame()
	h.click(t, "Save", semantic.Button)
	profiles := store.OpenAt(a.store.Directory()).List()
	if len(profiles) != 1 || profiles[0].InputSwitch != "custom:ctrl+alt+f12" {
		t.Fatalf("custom draft did not survive Save: %+v", profiles)
	}
	a.openEditor(profiles[0])
	h.frame()
	wantText := "Ctrl+Alt+F12"
	if proto == connection.ProtocolMac {
		wantText = "Ctrl+Option+F12"
	}
	if !a.editor.inputSwitchEdit.open || a.editor.inputSwitchEdit.text != wantText {
		t.Fatal("saved custom shortcut was not restored", a.editor.inputSwitchEdit)
	}
}

func TestInputSwitchShowsPlatformPresetsFirstOnPhone(t *testing.T) {
	for _, tc := range []struct {
		proto  string
		labels []string
	}{
		{connection.ProtocolMac, []string{"Ctrl+Space", "Ctrl+Option+Space", "Caps Lock"}},
		{connection.ProtocolVNC, []string{"Super+Space", "Ctrl+Space", "Alt+Shift"}},
		{connection.ProtocolRDP, []string{"Win+Space", "Alt+Shift", "Ctrl+Shift"}},
	} {
		t.Run(tc.proto, func(t *testing.T) { testInputSwitchPresetsOnPhone(t, tc.proto, tc.labels) })
	}
}

func testInputSwitchPresetsOnPhone(t *testing.T, proto string, labels []string) {
	s, h := toolbarHarness(t, 2)
	s.conn.Proto = proto
	h.size = image.Pt(390, 844).Mul(2)
	h.frame()
	if hasSessionControl(h, "Show toolbar") {
		tapToolbarControl(t, h, "Show toolbar")
	}
	tapToolbarControl(t, h, "Input mode")
	panel := h.control(t, "Input mode panel", semantic.Unknown)
	for _, label := range labels {
		bounds := h.control(t, label, semantic.Button)
		if !bounds.In(panel) || bounds.Dy() != sessionControlSize*2 {
			t.Fatalf("platform shortcut is clipped or oversized: %s %v", label, bounds)
		}
	}
}

func TestInvalidCustomInputSwitchCannotBeSaved(t *testing.T) {
	a := testApp(t)
	a.openEditor(connection.Profile{Proto: connection.ProtocolRDP, Host: "unused.local", User: "tester"})
	a.editor.inputSwitchEdit = inputSwitchEditor{open: true, text: "Ctrl+"}
	a.editor.save(false)
	if len(a.store.List()) != 0 || a.editor == nil || a.editor.inputSwitchEdit.err == "" {
		t.Fatal("invalid shortcut was silently saved")
	}
}

func TestSessionCustomInputSwitchKeepsConfigurationTextLocal(t *testing.T) {
	for _, proto := range []string{connection.ProtocolMac, connection.ProtocolVNC, connection.ProtocolRDP} {
		t.Run(proto, func(t *testing.T) { testSessionCustomInputSwitch(t, proto) })
	}
}

func testSessionCustomInputSwitch(t *testing.T, proto string) {
	s, h := retentionHarness(t, 1)
	s.conn.Proto, s.conn.ID = proto, "custom-input"
	if _, err := s.a.store.Put(s.conn); err != nil {
		t.Fatal(err)
	}
	h.size = image.Pt(1194, 834)
	h.frame()
	tapToolbarControl(t, h, "Input mode")
	revealInputSwitchControl(t, h, "Input mode panel", "Custom…", semantic.Button)
	tapToolbarControl(t, h, "Custom…")
	revealInputSwitchControl(t, h, "Input mode panel", "Custom input source shortcut", semantic.Editor)
	h.click(t, "Custom input source shortcut", semantic.Editor)
	input := s.screen.input.(*recordedInput)
	input.q = nil
	h.size.Y = 430
	h.frame()
	if field := h.control(t, "Custom input source shortcut", semantic.Editor); !field.In(h.control(t, "Input mode panel", semantic.Unknown)) {
		t.Fatal("keyboard resize hid the session shortcut field", field)
	}
	h.router.Queue(key.EditEvent{Range: key.Range{End: len(s.inputSwitchEdit.text)}, Text: "Ctrl+Alt+F12"})
	h.frame()
	if s.inputSwitchEdit.text != "Ctrl+Alt+F12" || len(input.q) != 0 || s.a.softwareKeyboardActive {
		t.Fatalf("configuration input reached the remote keyboard: draft=%q events=%+v", s.inputSwitchEdit.text, input.q)
	}
	revealInputSwitchControl(t, h, "Input mode panel", "Apply shortcut", semantic.Button)
	tapToolbarControl(t, h, "Apply shortcut")
	profile, ok := store.OpenAt(s.a.store.Directory()).Get(s.conn.ID)
	if !ok || profile.InputSwitch != "custom:ctrl+alt+f12" {
		t.Fatal("session custom shortcut was not saved", profile)
	}
	s.panel = ""
	h.frame()
	assertRemoteKeyboardOpen(t, s, h)
	input.q = nil
	tapToolbarControl(t, h, "Input source")
	want := []inputEvent{
		{isKey: true, sym: rfb.XKControlL, down: true}, {isKey: true, sym: rfb.XKAltL, down: true}, {isKey: true, sym: 0xffc9, down: true},
		{isKey: true, sym: 0xffc9}, {isKey: true, sym: rfb.XKAltL}, {isKey: true, sym: rfb.XKControlL},
	}
	if !reflect.DeepEqual(input.q, want) {
		t.Fatalf("custom shortcut sent %+v, want %+v", input.q, want)
	}
}
