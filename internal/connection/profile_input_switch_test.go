package connection

import (
	"encoding/json"
	"testing"
)

func TestInputSwitchKey(t *testing.T) {
	for _, proto := range []string{ProtocolMac, ProtocolVNC, ProtocolRDP, ""} {
		for _, key := range []string{"", "unknown", InputSwitchCtrlSpace, InputSwitchSuperSpace, InputSwitchCapsLock, InputSwitchShift} {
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
	for _, key := range []string{"", InputSwitchCtrlSpace, InputSwitchSuperSpace, InputSwitchCapsLock, InputSwitchShift} {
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
