package ui

import (
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
)

func TestThreeFingerEditing(t *testing.T) {
	for _, mode := range []pointerMode{modeTouch, modeTrackpad} {
		for _, tc := range []struct {
			name      string
			scale     float32
			shift     float32
			interrupt pointer.Kind
			key       uint32
			menu      bool
		}{
			{name: "copy", scale: .45, key: 'c'},
			{name: "paste", scale: 1.8, key: 'v'},
			{name: "tap", scale: 1, menu: true},
			{name: "tap drift", scale: 1.02, shift: 2, menu: true},
			{name: "parallel drag", scale: 1, shift: 45, menu: mode == modeTrackpad},
			{name: "fourth finger", scale: .45, interrupt: pointer.Press},
			{name: "cancel", scale: 1.8, interrupt: pointer.Cancel},
		} {
			t.Run(map[pointerMode]string{modeTouch: "touch/", modeTrackpad: "trackpad/"}[mode]+tc.name, func(t *testing.T) {
				s := touchScreen()
				s.setMode(mode)
				var edits []uint32
				s.onThreeFingerEdit = func(key uint32) { edits = append(edits, key) }
				offsets := []f32.Point{f32.Pt(-50, -30), f32.Pt(50, -30), f32.Pt(0, 60)}
				center := f32.Pt(350, 330)
				at := time.Second
				emit := func(kind pointer.Kind, i int, p f32.Point) {
					sendTouch(s, kind, pointer.ID(i), p.X, p.Y, at)
					at += time.Millisecond
				}
				for i, p := range offsets {
					emit(pointer.Press, i, center.Add(p))
				}
				position := func(i int, step float32) f32.Point {
					return center.Add(offsets[i].Mul(1 + (tc.scale-1)*step)).Add(f32.Pt(tc.shift*step, 0))
				}
				for step := 1; step <= 5; step++ {
					for i := range offsets {
						emit(pointer.Drag, i, position(i, float32(step)/5))
					}
				}
				if len(edits) != 0 {
					t.Fatal("edit fired before lift")
				}
				switch tc.interrupt {
				case pointer.Press:
					emit(pointer.Press, 3, center)
					emit(pointer.Release, 3, center)
				case pointer.Cancel:
					emit(pointer.Cancel, 0, position(0, 1))
				}
				for i := range offsets {
					emit(pointer.Release, i, position(i, 1))
				}
				if tc.key != 0 && (len(edits) != 1 || edits[0] != tc.key) || tc.key == 0 && len(edits) != 0 {
					t.Fatalf("edits %v, want key %d", edits, tc.key)
				}
				wantMenu := tc.menu || tc.name == "parallel drag"
				if (s.bubble != nil) != wantMenu {
					t.Fatalf("menu visible = %v", s.bubble != nil)
				}
				events := s.input.(*recordedInput).q
				if tc.name == "parallel drag" {
					if len(events) < 3 || events[1].buttons != 1 || events[len(events)-1].buttons != 0 {
						t.Fatalf("drag events %v", events)
					}
				} else if len(events) > 0 {
					t.Fatalf("unexpected remote input %v", events)
				}
			})
		}
	}
}
