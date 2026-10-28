package connection

import (
	"encoding/json"
	"testing"
)

func TestInputSwitchKey(t *testing.T) {
	for _, proto := range []string{ProtocolMac, ProtocolVNC, ProtocolRDP, ""} {
		for _, key := range []string{"", "unknown", InputSwitchCtrlSpace, InputSwitchSuperSpace, InputSwitchCapsLock, InputSwitchShift, InputSwitchAltShift, InputSwitchCtrlShift, InputSwitchCtrlAltSpace, InputSwitchSuperShiftSpace, "custom:ctrl+alt+f12"} {
			want := key
			if key == "" || key == "unknown" {
				want = InputSwitchSuperSpace
				if proto == ProtocolMac {
					want = InputSwitchCtrlSpace
				}
			}
			if got := (Profile{Proto: proto, InputSwitch: key}).InputSwitchKey(); got != want {
				t.Errorf("%s/%q: got %q, want %q", proto, key, got, want)
			}
		}
	}
}

func TestInputSwitchStoredFormat(t *testing.T) {
	for _, key := range []string{"", InputSwitchCtrlSpace, InputSwitchSuperSpace, InputSwitchCapsLock, InputSwitchShift, InputSwitchAltShift, InputSwitchCtrlShift, InputSwitchCtrlAltSpace, InputSwitchSuperShiftSpace, "custom:ctrl+alt+f12"} {
		data, err := json.Marshal(Profile{Proto: ProtocolMac, InputSwitch: key})
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if _, ok := fields["input_switch"]; ok != (key != "") {
			t.Fatalf("input_switch omission changed: %s", data)
		}
		var restored Profile
		if err := json.Unmarshal(data, &restored); err != nil {
			t.Fatal(err)
		}
		if restored.InputSwitch != key || restored.InputSwitchKey() != (Profile{Proto: ProtocolMac, InputSwitch: key}).InputSwitchKey() {
			t.Fatalf("input switch did not round-trip: %+v", restored)
		}
	}
}

func TestCustomInputSwitchValidation(t *testing.T) {
	for text, want := range map[string]string{
		"Ctrl+Alt+Space": "custom:ctrl+alt+space", " Windows + Shift ": "custom:super+shift",
		"⌃+⌥+F12": "custom:ctrl+alt+f12", "Cmd+Caps Lock": "custom:super+caps_lock", "Alt+Shift": "custom:alt+shift",
	} {
		got, err := ParseInputSwitchShortcut(text)
		if err != nil || got != want || len(InputSwitchChord(got)) == 0 {
			t.Fatalf("%q = %q, %v; want %q", text, got, err, want)
		}
	}
	for _, text := range []string{"", "Ctrl+", "Ctrl+Control", "Space+Ctrl", "Alt+F13", "Ctrl+A+B", "Ctrl+Unknown"} {
		if _, err := ParseInputSwitchShortcut(text); err == nil {
			t.Fatalf("invalid custom shortcut accepted: %q", text)
		}
		profile := Profile{Proto: ProtocolRDP, InputSwitch: "custom:" + text}
		if profile.InputSwitchKey() != InputSwitchSuperSpace || len(InputSwitchChord(profile.InputSwitch)) != 0 {
			t.Fatalf("invalid stored shortcut became a partial chord: %+v", profile)
		}
	}
}
