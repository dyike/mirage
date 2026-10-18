package app

import (
	"reflect"
	"testing"
)

func TestKeyboardCaptureChangesOnlyOnFocusTransitions(t *testing.T) {
	var changes []bool
	capture := &keyboardCapture{update: func(active bool) { changes = append(changes, active) }}
	for _, active := range []bool{false, true, true, true, false, false, true, false} {
		capture.setActive(active)
	}
	if want := []bool{true, false, true, false}; !reflect.DeepEqual(changes, want) {
		t.Fatalf("input method policy changed between keystrokes: got %v want %v", changes, want)
	}
}
