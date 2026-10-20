package app

import (
	"image"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
)

func TestIOSHardwarePointerDragThroughRouter(t *testing.T) {
	var router input.Router
	var ops op.Ops
	target := new(int)
	filter := pointer.Filter{Target: target, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel}
	// Register both the hit area and its event filter before sending input.
	area := clip.Rect(image.Rect(0, 0, 100, 100)).Push(&ops)
	event.Op(&ops, target)
	area.Pop()
	router.Source().Event(filter)
	router.Frame(&ops)
	for {
		if _, ok := router.Source().Event(filter); !ok {
			break
		}
	}
	var held pointer.Buttons
	for _, test := range []struct {
		phase uintptr
		want  pointer.Kind
	}{
		{0, pointer.Press}, {1, pointer.Drag}, {3, pointer.Release},
		{0, pointer.Press}, {1, pointer.Drag}, {4, pointer.Cancel},
	} {
		kind, ok := iosHardwarePointerKind(test.phase)
		if !ok {
			t.Fatalf("phase %d was dropped", test.phase)
		}
		// The real iPad reports ButtonPrimary on both press and release.
		held = iosHardwarePointerButtons(held, pointer.ButtonPrimary, kind)
		router.Queue(pointer.Event{Kind: kind, Source: pointer.Mouse, PointerID: 0xffff, Position: f32.Pt(50, 50), Buttons: held})
		ev, ok := router.Source().Event(filter)
		if !ok || ev.(pointer.Event).Kind != test.want {
			t.Fatalf("phase %d: got %v, want %v", test.phase, ev, test.want)
		}
		if test.phase == 3 && ev.(pointer.Event).Buttons != 0 {
			t.Fatalf("mouse-up left a remote button held: %v", ev)
		}
	}
	if _, ok := iosHardwarePointerKind(2); ok {
		t.Fatal("stationary touch generated a pointer event")
	}
}

func TestIOSHardwarePointerButtonTransitions(t *testing.T) {
	var held pointer.Buttons
	for _, test := range []struct {
		kind       pointer.Kind
		mask, want pointer.Buttons
	}{
		{pointer.Press, pointer.ButtonPrimary, pointer.ButtonPrimary},
		{pointer.Move, pointer.ButtonPrimary, pointer.ButtonPrimary},
		{pointer.Release, pointer.ButtonPrimary, 0},
		{pointer.Press, pointer.ButtonSecondary, pointer.ButtonSecondary},
		{pointer.Release, pointer.ButtonSecondary, 0},
		{pointer.Press, pointer.ButtonTertiary, pointer.ButtonTertiary},
		{pointer.Release, pointer.ButtonTertiary, 0},
		{pointer.Press, pointer.ButtonPrimary, pointer.ButtonPrimary},
		{pointer.Press, pointer.ButtonSecondary, pointer.ButtonPrimary | pointer.ButtonSecondary},
		{pointer.Release, pointer.ButtonSecondary, pointer.ButtonPrimary},
		{pointer.Release, pointer.ButtonPrimary, 0},
		{pointer.Press, pointer.ButtonPrimary, pointer.ButtonPrimary},
		{pointer.Cancel, pointer.ButtonPrimary, 0},
	} {
		held = iosHardwarePointerButtons(held, test.mask, test.kind)
		if held != test.want {
			t.Fatalf("%v mask %v: held %v, want %v", test.kind, test.mask, held, test.want)
		}
	}
}
